#include <algorithm>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <memory>
#include <sstream>
#include <stdexcept>
#include <string>
#include <unordered_set>
#include <vector>

#include "cuda_leaf_15smooth.cuh"
#include "cuda_worker_host.hpp"
#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "takahashi_titan.hpp"

namespace {

using titan::common::u128;
using titan::common::u32;
using titan::common::u64;
using titan::common::u8;

u64 splitmix64(u64& state) noexcept {
    u64 z = (state += 0x9e3779b97f4a7c15ULL);
    z = (z ^ (z >> 30U)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27U)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31U);
}

// Faithful host-memory mock of ICudaRuntimeOps executing exact 3x64b RNS NTT & Garner
// while tracking every resource allocation and supporting deterministic fault injection.
class MockCudaRuntimeOps final : public titan::cuda::ICudaRuntimeOps {
public:
    u64 mock_free_vram = 14ULL << 30U;
    u64 mock_total_vram = 16ULL << 30U;

    int fail_device_malloc_at = -1;
    int fail_host_alloc_at = -1;
    bool inject_final_carry_nonzero = false;
    u64 injected_fc_lo = 0ULL;
    u64 injected_fc_hi = 0ULL;

    int device_malloc_calls = 0;
    int host_alloc_calls = 0;
    int stream_create_calls = 0;
    int event_record_calls = 0;
    int stream_wait_event_calls = 0;
    int h2d_calls = 0;
    int d2h_calls = 0;
    int garner_calls = 0;

    std::unordered_set<void*> live_dev;
    std::unordered_set<void*> live_pinned;
    std::unordered_set<void*> live_streams;
    std::unordered_set<void*> live_events;

    titan::common::ThreadPool mock_pool{2};

    bool has_no_leaks() const noexcept {
        return live_dev.empty() && live_pinned.empty() && live_streams.empty() &&
               live_events.empty();
    }

    void set_device(int device_id) override {
        if (device_id < 0) {
            throw std::runtime_error("invalid CUDA device id");
        }
    }

    void mem_get_info(u64& free_bytes, u64& total_bytes) override {
        free_bytes = mock_free_vram;
        total_bytes = mock_total_vram;
    }

    void* device_malloc(size_t bytes) override {
        ++device_malloc_calls;
        if (fail_device_malloc_at == device_malloc_calls) {
            throw std::runtime_error("CUDA error: cudaErrorMemoryAllocation (injected)");
        }
        void* p = std::calloc(1U, std::max<size_t>(bytes, 1U));
        if (p == nullptr) {
            throw std::bad_alloc();
        }
        live_dev.insert(p);
        return p;
    }

    void device_free(void* ptr) noexcept override {
        if (ptr != nullptr) {
            live_dev.erase(ptr);
            std::free(ptr);
        }
    }

    void* host_alloc_pinned(size_t bytes) override {
        ++host_alloc_calls;
        if (fail_host_alloc_at == host_alloc_calls) {
            throw std::runtime_error("CUDA error: host pinned alloc failed (injected)");
        }
        void* p = std::calloc(1U, std::max<size_t>(bytes, 1U));
        if (p == nullptr) {
            throw std::bad_alloc();
        }
        live_pinned.insert(p);
        return p;
    }

    void host_free_pinned(void* ptr) noexcept override {
        if (ptr != nullptr) {
            live_pinned.erase(ptr);
            std::free(ptr);
        }
    }

    titan::cuda::CudaStreamHandle stream_create() override {
        ++stream_create_calls;
        auto* p = new int(stream_create_calls);
        live_streams.insert(p);
        return p;
    }

    void stream_destroy(titan::cuda::CudaStreamHandle s) noexcept override {
        if (s != nullptr) {
            live_streams.erase(s);
            delete static_cast<int*>(s);
        }
    }

    void stream_synchronize(titan::cuda::CudaStreamHandle) override {}

    titan::cuda::CudaEventHandle event_create() override {
        auto* p = new int(1);
        live_events.insert(p);
        return p;
    }

    void event_destroy(titan::cuda::CudaEventHandle e) noexcept override {
        if (e != nullptr) {
            live_events.erase(e);
            delete static_cast<int*>(e);
        }
    }

    void event_record(titan::cuda::CudaEventHandle, titan::cuda::CudaStreamHandle) override {
        ++event_record_calls;
    }

    void event_synchronize(titan::cuda::CudaEventHandle) override {}

    void stream_wait_event(titan::cuda::CudaStreamHandle, titan::cuda::CudaEventHandle) override {
        ++stream_wait_event_calls;
    }

    void memcpy_h2d_async(void* dst,
                          const void* src,
                          size_t bytes,
                          titan::cuda::CudaStreamHandle) override {
        ++h2d_calls;
        if (bytes > 0) {
            std::memcpy(dst, src, bytes);
        }
    }

    void memcpy_d2h_async(void* dst,
                          const void* src,
                          size_t bytes,
                          titan::cuda::CudaStreamHandle) override {
        ++d2h_calls;
        if (bytes > 0) {
            std::memcpy(dst, src, bytes);
        }
    }

    void memset_async(void* dst, int val, size_t bytes, titan::cuda::CudaStreamHandle) override {
        if (bytes > 0) {
            std::memset(dst, val, bytes);
        }
    }

    size_t required_garner_aux_bytes(size_t m) const noexcept override {
        const size_t num_blocks = (m + 1023U) >> 10U;
        return std::max<size_t>(256U, num_blocks * 32U);
    }

    void launch_reduce_pad(int prime_idx,
                           const u64* d_src,
                           size_t n_src,
                           u64* d_dst,
                           size_t m,
                           titan::cuda::CudaStreamHandle) override {
        for (size_t i = 0; i < m; ++i) {
            if (i < n_src) {
                if (prime_idx == 0) {
                    d_dst[i] = titan::common::PrimeTraits<0>::to_domain(d_src[i]);
                } else if (prime_idx == 1) {
                    d_dst[i] = titan::common::PrimeTraits<1>::to_domain(d_src[i]);
                } else {
                    d_dst[i] = titan::common::PrimeTraits<2>::to_domain(d_src[i]);
                }
            } else {
                d_dst[i] = 0ULL;
            }
        }
    }

    void launch_reduce_from_tail(int prime_idx,
                                 u64* d_buf,
                                 size_t nb,
                                 size_t m,
                                 titan::cuda::CudaStreamHandle) override {
        const size_t off = m - nb;
        for (size_t i = 0; i < nb; ++i) {
            const u64 x = d_buf[off + i];
            if (prime_idx == 0) {
                d_buf[i] = titan::common::PrimeTraits<0>::to_domain(x);
            } else if (prime_idx == 1) {
                d_buf[i] = titan::common::PrimeTraits<1>::to_domain(x);
            } else {
                d_buf[i] = titan::common::PrimeTraits<2>::to_domain(x);
            }
        }
        std::fill(d_buf + nb, d_buf + m, 0ULL);
    }

    void launch_ntt_forward(const titan::cuda::PrimeNttPlan& plan,
                            u64* d_buf,
                            const titan::cuda::PrimeTwiddlePack*,
                            titan::cuda::CudaStreamHandle) override {
        if (plan.prime_idx == 0) {
            titan::common::ntt_15smooth_fwd<0>(d_buf, static_cast<size_t>(plan.m), mock_pool);
        } else if (plan.prime_idx == 1) {
            titan::common::ntt_15smooth_fwd<1>(d_buf, static_cast<size_t>(plan.m), mock_pool);
        } else {
            titan::common::ntt_15smooth_fwd<2>(d_buf, static_cast<size_t>(plan.m), mock_pool);
        }
    }

    void launch_ntt_inverse(const titan::cuda::PrimeNttPlan& plan,
                            u64* d_buf,
                            const titan::cuda::PrimeTwiddlePack*,
                            titan::cuda::CudaStreamHandle) override {
        if (plan.prime_idx == 0) {
            titan::common::ntt_15smooth_inv_to_std<0>(d_buf, static_cast<size_t>(plan.m),
                                                      mock_pool);
        } else if (plan.prime_idx == 1) {
            titan::common::ntt_15smooth_inv_to_std<1>(d_buf, static_cast<size_t>(plan.m),
                                                      mock_pool);
        } else {
            titan::common::ntt_15smooth_inv_to_std<2>(d_buf, static_cast<size_t>(plan.m),
                                                      mock_pool);
        }
    }

    void launch_ntt_sqr_roundtrip(const titan::cuda::PrimeNttPlan& plan,
                                  u64* d_buf,
                                  const titan::cuda::PrimeTwiddlePack* d_fwd,
                                  const titan::cuda::PrimeTwiddlePack* d_inv,
                                  titan::cuda::CudaStreamHandle s) override {
        launch_ntt_forward(plan, d_buf, d_fwd, s);
        launch_pointwise_sqr_mul(plan.prime_idx, d_buf, d_buf, static_cast<size_t>(plan.m), true,
                                 s);
        launch_ntt_inverse(plan, d_buf, d_inv, s);
    }

    void launch_pointwise_sqr_mul(int prime_idx,
                                  u64* d_a,
                                  const u64* d_b,
                                  size_t m,
                                  bool is_square,
                                  titan::cuda::CudaStreamHandle) override {
        for (size_t i = 0; i < m; ++i) {
            const u64 rhs = is_square ? d_a[i] : d_b[i];
            if (prime_idx == 0) {
                d_a[i] = titan::common::PrimeTraits<0>::mul(d_a[i], rhs);
            } else if (prime_idx == 1) {
                d_a[i] = titan::common::PrimeTraits<1>::mul(d_a[i], rhs);
            } else {
                d_a[i] = titan::common::PrimeTraits<2>::mul(d_a[i], rhs);
            }
        }
    }

    void launch_gpu_garner_carry(const u64* d_r1,
                                 const u64* d_r2,
                                 const u64* d_r3,
                                 size_t m,
                                 u64* d_out,
                                 size_t nout,
                                 void*,
                                 size_t,
                                 u32* d_overflow_flag,
                                 u64* d_final_carry,
                                 titan::cuda::CudaStreamHandle) override {
        ++garner_calls;
        try {
            std::vector<u64> tmp(std::max(m, nout), 0ULL);
            titan::common::reconstruct_and_carry_64(d_r1, d_r2, d_r3, m, tmp.data(), nout);
            const size_t copy_n = std::min(m, nout);
            std::memcpy(d_out, tmp.data(), copy_n * sizeof(u64));
            *d_overflow_flag = 0U;
            if (inject_final_carry_nonzero) {
                d_final_carry[0] = injected_fc_lo;
                d_final_carry[1] = injected_fc_hi;
            } else {
                d_final_carry[0] = (m < nout) ? tmp[m] : 0ULL;
                d_final_carry[1] = (m + 1U < nout) ? tmp[m + 1U] : 0ULL;
            }
        } catch (const std::overflow_error&) {
            *d_overflow_flag = 1U;
            d_final_carry[0] = 0ULL;
            d_final_carry[1] = 0ULL;
        }
    }
};

void require(bool cond, const char* msg) {
    if (!cond) {
        throw std::runtime_error(msg);
    }
}

void test_cuda_calibrate_leaf_limbs_d02() {
    using titan::cuda::calibrate_gpu_leaf_limbs;
    require(calibrate_gpu_leaf_limbs(16ULL << 30U) == titan::cuda::LEAF_LIMBS_LOCAL_16G,
            "16 GiB calibration mismatch");
    require(calibrate_gpu_leaf_limbs(24ULL << 30U) == titan::cuda::LEAF_LIMBS_L4_24G,
            "24 GiB calibration mismatch");
    require(calibrate_gpu_leaf_limbs(40ULL << 30U) == titan::cuda::LEAF_LIMBS_A100_40G,
            "40 GiB calibration mismatch");
    require(calibrate_gpu_leaf_limbs(80ULL << 30U) == titan::cuda::LEAF_LIMBS_A100_80G,
            "80 GiB calibration mismatch");
    require(calibrate_gpu_leaf_limbs(96ULL << 30U) == titan::cuda::LEAF_LIMBS_G4_96G,
            "96 GiB calibration mismatch");
    require(calibrate_gpu_leaf_limbs(12ULL << 30U) == (3ULL << 25U),
            "12 GiB fallback calibration mismatch");
    require(calibrate_gpu_leaf_limbs(4ULL << 30U) == (1ULL << 25U),
            "4 GiB fallback calibration mismatch");
    require(calibrate_gpu_leaf_limbs(0ULL) == titan::cuda::LEAF_LIMBS_LOCAL_16G,
            "0 GiB default calibration mismatch");

    // Verify resolve_cuda_leaf_config respects INIT.leaf_limbs and calibrates when 0.
    MockCudaRuntimeOps mock;
    mock.mock_total_vram = 80ULL << 30U;
    titan::common::TitanEvalOptions eval_opts{};
    eval_opts.leaf_limbs = 0ULL;
    const auto cfg_auto = titan::cuda::resolve_cuda_leaf_config(eval_opts, mock);
    require(cfg_auto.max_leaf_limbs == titan::cuda::LEAF_LIMBS_A100_80G,
            "resolve_cuda_leaf_config auto 80G mismatch");

    eval_opts.leaf_limbs = 131072ULL;
    const auto cfg_init = titan::cuda::resolve_cuda_leaf_config(eval_opts, mock);
    require(cfg_init.max_leaf_limbs == 131072ULL,
            "resolve_cuda_leaf_config must honor INIT.leaf_limbs (E-09)");

    // Verify PrimeNttPlan decomposition across all exponent regimes.
    const auto p_small = titan::cuda::build_prime_ntt_plan<0>(128ULL);
    require(p_small.num_col_stages == 0U && p_small.bailey_side == 0U && p_small.row_len == 128U,
            "plan k=7 mismatch");
    const auto p_odd9 = titan::cuda::build_prime_ntt_plan<0>(512ULL);
    require(p_odd9.num_col_stages == 1U && p_odd9.bailey_side == 0U && p_odd9.row_len == 256U,
            "plan k=9 mismatch");
    const auto p_even12 = titan::cuda::build_prime_ntt_plan<1>(4096ULL);
    require(p_even12.num_col_stages == 0U && p_even12.bailey_side == 64U, "plan k=12 mismatch");
    const auto p_odd11 = titan::cuda::build_prime_ntt_plan<2>(6144ULL);  // 3 * 2^11
    require(p_odd11.r0 == 3ULL && p_odd11.num_col_stages == 1U && p_odd11.bailey_side == 32U,
            "plan 3*2^11 mismatch");
    const auto p_odd15 = titan::cuda::build_prime_ntt_plan<2>(98304ULL);  // 3 * 2^15
    require(p_odd15.r0 == 3ULL && p_odd15.num_col_stages == 1U && p_odd15.col_radices[0] == 128U &&
                p_odd15.bailey_side == 0U && p_odd15.row_len == 256U,
            "plan 3*2^15 mismatch");
    const auto p_big = titan::cuda::build_prime_ntt_plan<0>(3ULL << 27U);
    require(p_big.r0 == 3ULL && p_big.num_col_stages == 3U && p_big.col_radices[0] == 128U &&
                p_big.bailey_side == 0U && p_big.row_len == 256U,
            "plan 3*2^27 mismatch");

    bool threw_invalid = false;
    try {
        (void)titan::cuda::build_prime_ntt_plan<0>(7ULL);
    } catch (const std::invalid_argument&) {
        threw_invalid = true;
    }
    require(threw_invalid, "build_prime_ntt_plan must reject non-15-smooth length");

    // Verify fill_root_pow_tables / fill_small_twiddles edge cases.
    titan::cuda::RootPowTables tbl{};
    titan::cuda::fill_root_pow_tables<0>(1ULL, false, tbl);
    require(tbl.t0[0] == 1ULL && tbl.t0[1] == 1ULL, "order=1 root table mismatch");
    u64 dummy_tw[4] = {};
    titan::cuda::fill_small_twiddles<0>(0ULL, false, dummy_tw, 4U);
    titan::cuda::fill_small_twiddles<0>(64ULL, false, dummy_tw, 4U);

    std::cout << "[PASS] test_cuda_calibrate_leaf_limbs_d02\n";
}

void test_cuda_host_pool_3streams_and_fallback() {
    titan::common::ThreadPool pool(2);

    // 1. Constructor validation errors.
    {
        titan::cuda::CudaLeafConfig cfg{};
        bool threw = false;
        try {
            titan::cuda::CudaLeafEngine eng(cfg, pool, nullptr);
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        require(threw, "null runtime must throw");
    }
    {
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 0ULL;
        auto mock = std::make_unique<MockCudaRuntimeOps>();
        bool threw = false;
        try {
            titan::cuda::CudaLeafEngine eng(cfg, pool, std::move(mock));
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        require(threw, "max_leaf_limbs == 0 must throw");
    }

    // 2. Constructor allocation failure RAII cleanup (0 leaks).
    {
        MockCudaRuntimeOps mock;
        mock.fail_host_alloc_at = 2;  // Fail on second pinned stage allocation
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 4096ULL;
        bool threw = false;
        try {
            titan::cuda::CudaLeafEngine eng(
                cfg, pool, std::make_unique<titan::cuda::BorrowingCudaRuntimeOps>(mock));
        } catch (const std::runtime_error&) {
            threw = true;
        }
        require(threw, "injected pinned alloc failure must throw");
        require(mock.has_no_leaks(), "RAII must leak 0 resources on ctor host alloc error");
    }

    // 3. Persistent pinned pool reused across 5 leaves, multi-chunk H2D/D2H, SQ/MUL, swap,
    //    VRAM reallocation, GPU-Garner vs CPU-CRT, CPU fallback, and 0 leaks.
    for (bool use_gpu_garner : {true, false}) {
        MockCudaRuntimeOps mock;
        mock.mock_total_vram = use_gpu_garner ? (16ULL << 30U) : (80ULL << 30U);

        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 1024ULL;  // Forces stage_words_ == 1024 -> multi-chunk for M=2048!
        cfg.min_gpu_conv_limbs = 64ULL;
        cfg.enable_gpu_garner = use_gpu_garner;

        {
            titan::cuda::CudaLeafEngine engine(
                cfg, pool, std::make_unique<titan::cuda::BorrowingCudaRuntimeOps>(mock));
            const int initial_pinned_allocs = mock.host_alloc_calls;
            require(initial_pinned_allocs == 4, "expected 4 persistent pinned allocations once");
            require(mock.stream_create_calls == 3, "expected 3 CUDA streams");

            // Empty input -> zero-fill
            std::vector<u64> z(8, 0xaaULL);
            engine.multiply_leaf(nullptr, 0, nullptr, 0, z.data(), z.size(), false);
            for (u64 v : z) {
                require(v == 0ULL, "empty input must zero-fill");
            }

            // Small input -> CPU fallback
            std::vector<u64> sm(40, 0x12345ULL);
            std::vector<u64> sm_out(80, 0ULL);
            std::vector<u64> sm_ref(80, 0ULL);
            engine.multiply_leaf(sm.data(), sm.size(), sm.data(), sm.size(), sm_out.data(),
                                 sm_out.size(), true);
            titan::common::mul_15smooth_64(sm.data(), sm.size(), sm.data(), sm.size(),
                                           sm_ref.data(), sm_ref.size(), true, pool);
            require(sm_out == sm_ref, "small CPU fallback parity mismatch");
            require(engine.stats().leaves_cpu_fallback == 1ULL, "expected 1 CPU fallback");

            // 5 consecutive GPU leaves: SQ (M=192), MUL with nb > na swap (M=192),
            // SQ (M=2048, triggers VRAM growth + multi-chunk D2H), MUL (M=2048, multi-chunk H2D+D2H),
            // and repeated MUL (M=2048, hits twiddle & VRAM cache).
            struct LeafCase {
                size_t na;
                size_t nb;
                size_t extra;
                bool sq;
            };
            const LeafCase seq[5] = {
                {80, 80, 0, true},
                {70, 100, 4, false},     // nb > na -> triggers swap
                {1024, 1024, 0, true},   // M=2048 -> VRAM grow + 2-chunk D2H
                {1024, 1024, 2, false},  // M=2048 -> cached VRAM & twiddles, MUL
                {1024, 1024, 0, true},   // M=2048 -> cached SQ
            };
            u64 seed = use_gpu_garner ? 101ULL : 202ULL;
            auto hook = engine.make_hook();
            for (const auto& lc : seq) {
                std::vector<u64> a(lc.na);
                std::vector<u64> b(lc.sq ? 0 : lc.nb);
                for (u64& x : a) {
                    x = splitmix64(seed);
                }
                for (u64& x : b) {
                    x = splitmix64(seed);
                }
                const size_t nout = lc.na + lc.nb + lc.extra;
                std::vector<u64> got(nout, 0ULL);
                std::vector<u64> want(nout, 0ULL);
                const u64* bp = lc.sq ? a.data() : b.data();
                const size_t bl = lc.sq ? lc.na : lc.nb;
                hook(a.data(), lc.na, bp, bl, got.data(), nout, lc.sq);
                titan::common::mul_15smooth_64(a.data(), lc.na, bp, bl, want.data(), nout, lc.sq,
                                               pool);
                require(got == want, "mock GPU leaf parity mismatch");
            }
            require(mock.host_alloc_calls == initial_pinned_allocs,
                    "pinned pool must not reallocate across 5 consecutive leaves");
            require(engine.stats().leaves_gpu == 5ULL, "expected 5 GPU leaves");
            require(mock.event_record_calls > 0 && mock.stream_wait_event_calls > 0,
                    "expected 3-stream event synchronization calls");

            // Exceeding max_leaf_limbs throws std::overflow_error.
            std::vector<u64> big(1100, 1ULL);
            std::vector<u64> big_out(2200, 0ULL);
            bool threw_max = false;
            try {
                engine.multiply_leaf(big.data(), big.size(), big.data(), big.size(),
                                     big_out.data(), big_out.size(), true);
            } catch (const std::overflow_error&) {
                threw_max = true;
            }
            require(threw_max, "exceeding 2*max_leaf_limbs must throw overflow_error");

            if (use_gpu_garner) {
                // Overflow via overflow_flag != 0.
                std::vector<u64> sat(80, 0xffffffffffffffffULL);
                std::vector<u64> short_out(100, 0ULL);
                bool threw_ov = false;
                try {
                    engine.multiply_leaf(sat.data(), sat.size(), sat.data(), sat.size(),
                                         short_out.data(), short_out.size(), true);
                } catch (const std::overflow_error&) {
                    threw_ov = true;
                }
                require(threw_ov, "GPU-Garner overflow_flag must throw overflow_error");

                // Final carry spill into out[M] when M < nout, and overflow if fc doesn't fit.
                // na=80, nb=80 => na+nb=160 => M = 160 (5 * 32).
                mock.inject_final_carry_nonzero = true;
                mock.injected_fc_lo = 7ULL;
                mock.injected_fc_hi = 0ULL;
                std::vector<u64> spill_out(170, 0ULL);  // M=160 < 170
                engine.multiply_leaf(sat.data(), sat.size(), sat.data(), sat.size(),
                                     spill_out.data(), spill_out.size(), true);
                require(spill_out[160] == 7ULL, "final carry spill into out[M] mismatch");

                mock.injected_fc_lo = 1ULL;
                mock.injected_fc_hi = 2ULL;
                std::vector<u64> tight_spill(161, 0ULL);  // M=160, only 1 slot for 2-limb carry
                bool threw_fc = false;
                try {
                    engine.multiply_leaf(sat.data(), sat.size(), sat.data(), sat.size(),
                                         tight_spill.data(), tight_spill.size(), true);
                } catch (const std::overflow_error&) {
                    threw_fc = true;
                }
                require(threw_fc, "residual final carry beyond nout must throw overflow_error");
                mock.inject_final_carry_nonzero = false;
            }
        }
        // Engine destroyed: verify 0 leaked resources.
        require(mock.has_no_leaks(), "mock runtime detected resource leak after engine destroy");
    }

    // 5. VRAM pre-sizing threshold eliminates subsequent device_malloc churn on growing leaves.
    {
        MockCudaRuntimeOps mock;
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 1024ULL;
        cfg.min_gpu_conv_limbs = 64ULL;
        cfg.vram_presize_threshold_words = 128ULL;
        {
            titan::cuda::CudaLeafEngine engine(
                cfg, pool, std::make_unique<titan::cuda::BorrowingCudaRuntimeOps>(mock));
            std::vector<u64> a1(80, 3ULL);
            std::vector<u64> o1(160, 0ULL);
            engine.multiply_leaf(a1.data(), a1.size(), a1.data(), a1.size(), o1.data(), o1.size(),
                                 true);
            const auto allocs_after_first = mock.device_malloc_calls;

            std::vector<u64> a2(1024, 5ULL);
            std::vector<u64> o2(2048, 0ULL);
            engine.multiply_leaf(a2.data(), a2.size(), a2.data(), a2.size(), o2.data(), o2.size(),
                                 true);
            require(mock.device_malloc_calls == allocs_after_first,
                    "pre-sized VRAM must not reallocate on subsequent growth up to 2*max_leaf_limbs");
        }
        require(mock.has_no_leaks(), "VRAM pre-size test must not leak resources");
    }

    // 4. VRAM budget exceeded and mid-ensure_vram_capacity_ cudaErrorMemoryAllocation cleanup.
    {
        MockCudaRuntimeOps mock;
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 4096ULL;
        cfg.min_gpu_conv_limbs = 64ULL;
        cfg.vram_budget_bytes = 64ULL * 1024ULL;  // Tight budget rejecting 4*M + twiddles
        {
            titan::cuda::CudaLeafEngine engine(
                cfg, pool, std::make_unique<titan::cuda::BorrowingCudaRuntimeOps>(mock));
            std::vector<u64> a(2048, 1ULL);
            std::vector<u64> out(4096, 0ULL);
            bool threw = false;
            try {
                engine.multiply_leaf(a.data(), a.size(), a.data(), a.size(), out.data(),
                                     out.size(), true);
            } catch (const std::runtime_error&) {
                threw = true;
            }
            require(threw, "VRAM budget overflow must throw runtime_error");
        }
        require(mock.has_no_leaks(), "VRAM budget error must not leak resources");
    }
    {
        MockCudaRuntimeOps mock;
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 4096ULL;
        cfg.min_gpu_conv_limbs = 64ULL;
        {
            titan::cuda::CudaLeafEngine engine(
                cfg, pool, std::make_unique<titan::cuda::BorrowingCudaRuntimeOps>(mock));
            // 2 device_malloc calls already done in ctor (d_tw_packs_, d_meta_).
            // Fail on the 4th total call (d_r2_ inside ensure_vram_capacity_).
            mock.fail_device_malloc_at = mock.device_malloc_calls + 2;
            std::vector<u64> a(128, 1ULL);
            std::vector<u64> out(256, 0ULL);
            bool threw = false;
            try {
                engine.multiply_leaf(a.data(), a.size(), a.data(), a.size(), out.data(),
                                     out.size(), true);
            } catch (const std::runtime_error&) {
                threw = true;
            }
            require(threw, "cudaErrorMemoryAllocation must propagate");
        }
        require(mock.has_no_leaks(), "cudaErrorMemoryAllocation must release partial allocations");
    }

    std::cout << "[PASS] test_cuda_host_pool_3streams_and_fallback\n";
}

std::string build_challenge_line(int item_idx) {
    // 16 valid 63-bit primes in [2^62, 2^63).
    constexpr u64 primes[16] = {
        9223372036854775783ULL, 9223372036854775643ULL, 9223372036854775549ULL,
        9223372036854775507ULL, 9223372036854775433ULL, 9223372036854775421ULL,
        9223372036854775417ULL, 9223372036854775399ULL, 9223372036854775351ULL,
        9223372036854775337ULL, 9223372036854775291ULL, 9223372036854775279ULL,
        9223372036854775259ULL, 9223372036854775147ULL, 9223372036854775097ULL,
        9223372036854775067ULL,
    };
    std::ostringstream oss;
    oss << "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":4,\"item_index\":" << item_idx
        << ",\"primes\":[";
    for (int i = 0; i < 16; ++i) {
        if (i > 0) {
            oss << ",";
        }
        oss << primes[i];
    }
    oss << "]}\n";
    return oss.str();
}

void test_cuda_worker_stdio_v4_e2e_host() {
    // 1. calc 1M with Merkle 16M via BorrowingCudaRuntimeOps + MockCudaRuntimeOps (low threshold
    //    so GPU hook executes real leaves during F(1M)!).
    {
        MockCudaRuntimeOps mock;
        titan::cuda::CudaWorkerOptions wopts{};
        wopts.min_gpu_conv_limbs = 2000ULL;  // Exercise mock GPU path on final F(1M) steps

        std::ostringstream input;
        input << "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000000],"
                 "\"format\":\"sci\",\"sci_precision\":7,\"leaf_limbs\":65536,\"regime\":\"R2\","
                 "\"merkle_chunk_bytes\":16777216,\"threads\":2}\n";
        input << build_challenge_line(0);

        std::istringstream in(input.str());
        std::ostringstream out;
        std::ostringstream err;
        const int rc = titan::cuda::run_cuda_worker_stdio_v4(in, out, err, mock, wopts);
        require(rc == 0, "calc 1M worker exited non-zero");
        const std::string out_str = out.str();
        require(out_str.find("\"engine\":\"cuda\"") != std::string::npos,
                "COMMIT_ITEM missing engine=cuda");
        require(out_str.find("465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab") !=
                    std::string::npos,
                "F(1M) canonical SHA-256 mismatch");
        require(out_str.find("\"merkle_chunk_bytes\":16777216") != std::string::npos,
                "COMMIT_ITEM missing merkle_chunk_bytes");
        require(out_str.find("\"type\":\"PROOF_ITEM\"") != std::string::npos,
                "missing PROOF_ITEM");
        require(out_str.find("\"type\":\"DONE\"") != std::string::npos &&
                    out_str.find("\"peak_disk_bytes\":0") != std::string::npos,
                "missing DONE or non-zero peak_disk_bytes");
        require(mock.garner_calls > 0, "expected mock GPU-Garner calls during F(1M)");
        require(mock.has_no_leaks(), "calc 1M leaked mock CUDA resources");
    }

    // 2. list DAG [10, 93, 94, 1000, 1005, 3000] via run_cuda_cli("--stdio-v4").
    {
        MockCudaRuntimeOps mock;
        std::ostringstream input;
        input << "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"list\","
                 "\"targets\":[10,93,94,1000,1005,3000],\"format\":\"sci\",\"sci_precision\":7,"
                 "\"leaf_limbs\":65536,\"threads\":2}\n";
        for (int i = 0; i < 6; ++i) {
            input << build_challenge_line(i);
        }

        std::istringstream in(input.str());
        std::ostringstream out;
        std::ostringstream err;
        char arg0[] = "fibtitan-cuda";
        char arg1[] = "--stdio-v4";
        char* argv[] = {arg0, arg1};
        const int rc = titan::cuda::run_cuda_cli(2, argv, in, out, err, mock);
        require(rc == 0, "list DAG worker exited non-zero");
        require(out.str().find("\"items_completed\":6") != std::string::npos,
                "list DAG items_completed != 6");
        require(mock.has_no_leaks(), "list DAG leaked mock CUDA resources");
    }

    // 3. CLI argument errors & CUDA allocation failure emitted as JSONL ERROR with 0 leaks.
    {
        MockCudaRuntimeOps mock;
        std::istringstream in;
        std::ostringstream out;
        std::ostringstream err;
        char arg0[] = "fibtitan-cuda";
        char arg1[] = "--bad-flag";
        char* argv_bad[] = {arg0, arg1};
        require(titan::cuda::run_cuda_cli(1, argv_bad, in, out, err, mock) == 2,
                "missing --stdio-v4 must return exit code 2");
        require(titan::cuda::run_cuda_cli(2, argv_bad, in, out, err, mock) == 2,
                "unknown flag must return exit code 2");
    }
    {
        MockCudaRuntimeOps mock;
        mock.fail_device_malloc_at = 1;  // Fail immediately during CudaLeafEngine init
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000],"
            "\"format\":\"sci\",\"leaf_limbs\":65536}\n");
        std::ostringstream out;
        std::ostringstream err;
        const int rc = titan::cuda::run_cuda_worker_stdio_v4(in, out, err, mock);
        require(rc == 1, "CUDA OOM must return exit code 1");
        require(out.str().find("\"type\":\"ERROR\"") != std::string::npos &&
                    out.str().find("cudaErrorMemoryAllocation") != std::string::npos,
                "CUDA OOM must emit JSONL ERROR");
        require(mock.has_no_leaks(), "CUDA OOM during worker INIT must leak 0 resources");
    }

    // 4. Lucas & pair JSONL v4 worker E2E through CUDA runtime mock
    for (const std::string& seq : {std::string("lucas"), std::string("pair")}) {
        MockCudaRuntimeOps mock;
        std::ostringstream in_ss;
        in_ss << "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[2000],"
              << "\"format\":\"sci\",\"sequence\":\"" << seq << "\",\"leaf_limbs\":65536}\n"
              << "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":4,\"item_index\":0,\"primes\":["
              << "4611686018427388039,4611686018427388081,4611686018427388111,4611686018427388121,"
              << "4611686018427388139,4611686018427388147,4611686018427388153,4611686018427388177,"
              << "4611686018427388201,4611686018427388213,4611686018427388249,4611686018427388279,"
              << "4611686018427388303,4611686018427388333,4611686018427388339,4611686018427388347]}\n";
        std::istringstream in(in_ss.str());
        std::ostringstream out;
        std::ostringstream err;
        const int rc = titan::cuda::run_cuda_worker_stdio_v4(in, out, err, mock);
        require(rc == 0, "CUDA worker lucas/pair E2E must exit 0");
        const std::string s = out.str();
        require(s.find("\"sequence\":\"" + seq + "\"") != std::string::npos,
                "CUDA worker must echo sequence in COMMIT_ITEM");
        require(s.find("\"lucas_identity_ok\":true") != std::string::npos,
                "CUDA worker must attest lucas_identity_ok=true");
        require(s.find("\"lucas_residues\":[") != std::string::npos,
                "CUDA worker must emit lucas_residues in PROOF_ITEM");
        require(mock.has_no_leaks(), "CUDA worker lucas/pair must leak 0 resources");
    }

    std::cout << "[PASS] test_cuda_worker_stdio_v4_e2e_host\n";
}

}  // namespace

int main() {
    try {
        test_cuda_calibrate_leaf_limbs_d02();
        test_cuda_host_pool_3streams_and_fallback();
        test_cuda_worker_stdio_v4_e2e_host();
    } catch (const std::exception& ex) {
        std::cerr << "[FAIL] " << ex.what() << "\n";
        return 1;
    }
    std::cout << "ALL CUDA HOST TESTS PASS\n";
    return 0;
}
