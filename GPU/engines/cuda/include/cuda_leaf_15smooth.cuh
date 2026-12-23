#pragma once

#include <algorithm>
#include <array>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <memory>
#include <stdexcept>
#include <string>
#include <vector>

#include "garner_192.hpp"
#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "primes_3p64.hpp"

namespace titan::cuda {

using titan::common::u128;
using titan::common::u32;
using titan::common::u64;
using titan::common::u8;

// Normative GPU leaf calibration constants (PRD.md §3.2, D-02).
inline constexpr u64 LEAF_LIMBS_LOCAL_16G = 3ULL << 26U;  // 201,326,592 limbs = 1.50 GiB
inline constexpr u64 LEAF_LIMBS_L4_24G = 5ULL << 26U;     // 335,544,320 limbs = 2.50 GiB
inline constexpr u64 LEAF_LIMBS_A100_40G = 1ULL << 29U;   // 536,870,912 limbs = 4.00 GiB
inline constexpr u64 LEAF_LIMBS_A100_80G = 1ULL << 30U;   // 1,073,741,824 limbs = 8.00 GiB
inline constexpr u64 LEAF_LIMBS_G4_96G = 5ULL << 28U;     // 1,342,177,280 limbs = 10.00 GiB

// Persistent double-buffered pinned staging chunk size (64 MiB per half = 128 MiB total).
inline constexpr size_t PINNED_STAGE_MAX_WORDS = 8ULL << 20U;  // 8,388,608 u64 = 64 MiB
inline constexpr u32 MAX_COL_STAGES = 4U;

// Calibrate B_leaf_GPU from total VRAM bytes (D-02: supports both IEC GiB and SI GB reports).
[[nodiscard]] inline constexpr u64 calibrate_gpu_leaf_limbs(u64 vram_total_bytes) noexcept {
    if (vram_total_bytes >= (88ULL << 30U)) {
        return LEAF_LIMBS_G4_96G;
    }
    if (vram_total_bytes >= (72ULL << 30U)) {
        return LEAF_LIMBS_A100_80G;
    }
    if (vram_total_bytes >= (36ULL << 30U)) {
        return LEAF_LIMBS_A100_40G;
    }
    if (vram_total_bytes >= (21ULL << 30U)) {
        return LEAF_LIMBS_L4_24G;
    }
    if (vram_total_bytes >= (14ULL << 30U)) {
        return LEAF_LIMBS_LOCAL_16G;
    }
    if (vram_total_bytes >= (8ULL << 30U)) {
        return 3ULL << 25U;  // 0.75 GiB (6.00 GiB VRAM for 4 buffers)
    }
    if (vram_total_bytes > 0ULL) {
        return 1ULL << 25U;  // 0.25 GiB (2.00 GiB VRAM for 4 buffers)
    }
    return LEAF_LIMBS_LOCAL_16G;
}

struct CudaLeafConfig {
    u64 max_leaf_limbs = LEAF_LIMBS_LOCAL_16G;  // 3 * 2^26 = 1.50 GiB
    u64 min_gpu_conv_limbs = 65536ULL;          // PCIe amortization threshold
    bool enable_gpu_garner = true;              // ~26 ms, VmHWM ~ 6.0 GiB, <= 12.0 GiB VRAM
    int device_id = 0;
    u64 vram_budget_bytes = 0;                  // 0 = auto (capped ~12.25 GiB WDDM on 16 GiB)
    u64 vram_presize_threshold_words = 20ULL << 20U;  // Jump to 2*max_leaf_limbs once m >= 20M
};

struct CudaLeafStats {
    u64 leaves_gpu{0};
    u64 leaves_cpu_fallback{0};
    u64 peak_vram_bytes{0};
    u64 peak_pinned_bytes{0};
    u64 last_ntt_len{0};
    bool gpu_garner_active{true};
};

using CudaStreamHandle = void*;
using CudaEventHandle = void*;

// 4-level radix-256 power tables for omega^e (0 <= e < 2^32) in prime working domain.
struct RootPowTables {
    u64 t0[256];
    u64 t1[256];
    u64 t2[256];
    u64 t3[256];
};

// Device-resident twiddle bundle for one (prime, direction) pair (~51 KiB).
struct PrimeTwiddlePack {
    RootPowTables head_pow;
    RootPowTables col_pow[MAX_COL_STAGES];
    RootPowTables bailey_pow;
    u64 col_tw_r[MAX_COL_STAGES][64];
    u64 row_tw[128];
    u64 wino[7];
};

// Complete decomposition plan for a 15-smooth NTT of length M = r0 * 2^log2_n2.
struct PrimeNttPlan {
    int prime_idx{0};
    u64 m{0};
    u64 r0{1};
    u64 n2{1};
    u32 log2_n2{0};
    u64 inv_m_std{0};
    u32 num_col_stages{0};
    std::array<u32, MAX_COL_STAGES> col_radices{};
    std::array<u32, MAX_COL_STAGES> col_log_radices{};
    std::array<u64, MAX_COL_STAGES> col_strides{};
    u32 bailey_side{0};
    u32 bailey_log_side{0};
    u32 row_len{0};
    u32 row_log_len{0};
};

template <int PrimeIdx>
inline void fill_root_pow_tables(u64 order, bool inverse, RootPowTables& tbl) {
    using T = titan::common::PrimeTraits<PrimeIdx>;
    const u64 w_std = (order <= 1ULL)
                          ? 1ULL
                          : titan::common::primitive_root_15smooth<PrimeIdx>(order, inverse);
    const u64 w0_dom = T::to_domain(w_std);
    const u64 w1_dom = T::to_domain(titan::common::pow_mod<T::P>(w_std, 256ULL));
    const u64 w2_dom = T::to_domain(titan::common::pow_mod<T::P>(w_std, 65536ULL));
    const u64 w3_dom = T::to_domain(titan::common::pow_mod<T::P>(w_std, 16777216ULL));

    u64 c0 = T::ONE;
    u64 c1 = T::ONE;
    u64 c2 = T::ONE;
    u64 c3 = T::ONE;
    for (size_t i = 0; i < 256; ++i) {
        tbl.t0[i] = c0;
        tbl.t1[i] = c1;
        tbl.t2[i] = c2;
        tbl.t3[i] = c3;
        c0 = T::mul(c0, w0_dom);
        c1 = T::mul(c1, w1_dom);
        c2 = T::mul(c2, w2_dom);
        c3 = T::mul(c3, w3_dom);
    }
}

template <int PrimeIdx>
inline void fill_small_twiddles(u64 len, bool inverse, u64* dst, size_t max_entries) {
    using T = titan::common::PrimeTraits<PrimeIdx>;
    const size_t half = static_cast<size_t>(len >> 1U);
    if (half == 0 || half > max_entries) {
        return;
    }
    const u64 w_std = titan::common::primitive_root_15smooth<PrimeIdx>(len, inverse);
    const u64 w_dom = T::to_domain(w_std);
    u64 cur = T::ONE;
    for (size_t i = 0; i < half; ++i) {
        dst[i] = cur;
        cur = T::mul(cur, w_dom);
    }
}

template <int PrimeIdx>
inline PrimeNttPlan build_prime_ntt_plan(u64 m) {
    using T = titan::common::PrimeTraits<PrimeIdx>;
    if (!titan::common::is_15smooth_ntt_len(m)) {
        throw std::invalid_argument("CUDA NTT length is not a valid 15-smooth length");
    }
    PrimeNttPlan plan{};
    plan.prime_idx = PrimeIdx;
    plan.m = m;
    plan.log2_n2 = static_cast<u32>(std::countr_zero(m));
    plan.n2 = 1ULL << plan.log2_n2;
    plan.r0 = m >> plan.log2_n2;
    plan.inv_m_std = titan::common::inv_mod<T::P>(m);

    const u32 k = plan.log2_n2;
    if (k <= 8U) {
        plan.num_col_stages = 0U;
        plan.bailey_side = 0U;
        plan.bailey_log_side = 0U;
        plan.row_len = static_cast<u32>(1ULL << k);
        plan.row_log_len = k;
        return plan;
    }

    if (k == 15U) {
        // 2^15 = 128 x 256: 2-pass direct col(128, stride=256) + row(256).
        plan.num_col_stages = 1U;
        plan.col_log_radices[0] = 7U;
        plan.col_radices[0] = 128U;
        plan.col_strides[0] = 256ULL;
        plan.bailey_side = 0U;
        plan.bailey_log_side = 0U;
        plan.row_len = 256U;
        plan.row_log_len = 8U;
        return plan;
    }

    if (k <= 16U) {
        if ((k & 1U) == 0U) {
            plan.num_col_stages = 0U;
            plan.bailey_log_side = k >> 1U;
            plan.bailey_side = 1U << plan.bailey_log_side;
            plan.row_len = plan.bailey_side;
            plan.row_log_len = plan.bailey_log_side;
            return plan;
        }
        // Odd k in {9, 11, 13}: peel 1 upper radix-2 column stage (stride >= 256).
        plan.num_col_stages = 1U;
        plan.col_log_radices[0] = 1U;
        plan.col_radices[0] = 2U;
        plan.col_strides[0] = plan.n2 >> 1U;
        const u32 rem = k - 1U;
        if (rem <= 8U) {
            plan.bailey_side = 0U;
            plan.bailey_log_side = 0U;
            plan.row_len = 1U << rem;
            plan.row_log_len = rem;
        } else {
            plan.bailey_log_side = rem >> 1U;
            plan.bailey_side = 1U << plan.bailey_log_side;
            plan.row_len = plan.bailey_side;
            plan.row_log_len = plan.bailey_log_side;
        }
        return plan;
    }

    // k >= 17: split upper = k - 8 into minimal balanced column stages of radix <= 128
    // (<= 7 bits, <= 17 KiB SMEM, 100% coalesced) followed by direct row(256) (enabling
    // fused SQ SMEM roundtrip and reducing 2^27 from 6 passes down to 4 passes).
    const u32 upper = k - 8U;
    const u32 stages = (upper + 6U) / 7U;
    plan.num_col_stages = stages;
    u64 cur_len = plan.n2;
    const u32 base_bits = upper / stages;
    const u32 extra_bits = upper % stages;
    for (u32 s = 0U; s < stages; ++s) {
        const u32 bits = base_bits + ((s < extra_bits) ? 1U : 0U);
        const u32 rad = 1U << bits;
        cur_len >>= bits;
        plan.col_log_radices[s] = bits;
        plan.col_radices[s] = rad;
        plan.col_strides[s] = cur_len;
    }
    plan.bailey_side = 0U;
    plan.bailey_log_side = 0U;
    plan.row_len = 256U;
    plan.row_log_len = 8U;
    return plan;
}

template <int PrimeIdx>
inline void build_twiddle_pack(const PrimeNttPlan& plan, bool inverse, PrimeTwiddlePack& pack) {
    std::memset(&pack, 0, sizeof(PrimeTwiddlePack));
    const auto k = titan::common::detail::WinogradHeadConstants<PrimeIdx>::make(inverse);
    pack.wino[0] = k.c3_1;
    pack.wino[1] = k.c3_2;
    pack.wino[2] = k.c5_1;
    pack.wino[3] = k.c5_2;
    pack.wino[4] = k.c5_3;
    pack.wino[5] = k.c5_4;
    pack.wino[6] = k.c5_5;

    if (plan.r0 > 1ULL) {
        fill_root_pow_tables<PrimeIdx>(plan.m, inverse, pack.head_pow);
    }
    for (u32 s = 0U; s < plan.num_col_stages; ++s) {
        const u64 sub_len = static_cast<u64>(plan.col_radices[s]) * plan.col_strides[s];
        fill_root_pow_tables<PrimeIdx>(sub_len, inverse, pack.col_pow[s]);
        fill_small_twiddles<PrimeIdx>(plan.col_radices[s], inverse, pack.col_tw_r[s], 64U);
    }
    if (plan.bailey_side > 0U) {
        const u64 sq_len = static_cast<u64>(plan.bailey_side) * static_cast<u64>(plan.bailey_side);
        fill_root_pow_tables<PrimeIdx>(sq_len, inverse, pack.bailey_pow);
    }
    if (plan.row_len >= 2U) {
        fill_small_twiddles<PrimeIdx>(plan.row_len, inverse, pack.row_tw, 128U);
    }
}

// Host-testable abstraction over CUDA runtime & kernel launches (PLAN.md §3.3 T1.7).
struct ICudaRuntimeOps {
    virtual ~ICudaRuntimeOps() = default;

    virtual void set_device(int device_id) = 0;
    virtual void mem_get_info(u64& free_bytes, u64& total_bytes) = 0;
    virtual void* device_malloc(size_t bytes) = 0;
    virtual void device_free(void* ptr) noexcept = 0;
    virtual void* host_alloc_pinned(size_t bytes) = 0;
    virtual void host_free_pinned(void* ptr) noexcept = 0;

    virtual CudaStreamHandle stream_create() = 0;
    virtual void stream_destroy(CudaStreamHandle s) noexcept = 0;
    virtual void stream_synchronize(CudaStreamHandle s) = 0;

    virtual CudaEventHandle event_create() = 0;
    virtual void event_destroy(CudaEventHandle e) noexcept = 0;
    virtual void event_record(CudaEventHandle e, CudaStreamHandle s) = 0;
    virtual void event_synchronize(CudaEventHandle e) = 0;
    virtual void stream_wait_event(CudaStreamHandle s, CudaEventHandle e) = 0;

    virtual void memcpy_h2d_async(void* dst,
                                  const void* src,
                                  size_t bytes,
                                  CudaStreamHandle s) = 0;
    virtual void memcpy_d2h_async(void* dst,
                                  const void* src,
                                  size_t bytes,
                                  CudaStreamHandle s) = 0;
    virtual void memset_async(void* dst, int val, size_t bytes, CudaStreamHandle s) = 0;

    virtual size_t required_garner_aux_bytes(size_t m) const noexcept = 0;

    virtual void launch_reduce_pad(int prime_idx,
                                   const u64* d_src,
                                   size_t n_src,
                                   u64* d_dst,
                                   size_t m,
                                   CudaStreamHandle s) = 0;
    virtual void launch_reduce_from_tail(int prime_idx,
                                         u64* d_buf,
                                         size_t nb,
                                         size_t m,
                                         CudaStreamHandle s) = 0;
    virtual void launch_ntt_forward(const PrimeNttPlan& plan,
                                    u64* d_buf,
                                    const PrimeTwiddlePack* d_pack,
                                    CudaStreamHandle s) = 0;
    virtual void launch_ntt_inverse(const PrimeNttPlan& plan,
                                    u64* d_buf,
                                    const PrimeTwiddlePack* d_pack,
                                    CudaStreamHandle s) = 0;
    virtual void launch_ntt_sqr_roundtrip(const PrimeNttPlan& plan,
                                          u64* d_buf,
                                          const PrimeTwiddlePack* d_pack_fwd,
                                          const PrimeTwiddlePack* d_pack_inv,
                                          CudaStreamHandle s) = 0;
    virtual void launch_pointwise_sqr_mul(int prime_idx,
                                          u64* d_a,
                                          const u64* d_b,
                                          size_t m,
                                          bool is_square,
                                          CudaStreamHandle s) = 0;
    virtual void launch_gpu_garner_carry(const u64* d_r1,
                                         const u64* d_r2,
                                         const u64* d_r3,
                                         size_t m,
                                         u64* d_out,
                                         size_t nout,
                                         void* d_garner_aux,
                                         size_t aux_bytes,
                                         u32* d_overflow_flag,
                                         u64* d_final_carry,
                                         CudaStreamHandle s) = 0;
};

// Factory implemented in src/cuda_leaf_15smooth.cu for the real CUDA 13.0 runtime.
[[nodiscard]] std::unique_ptr<ICudaRuntimeOps> make_real_cuda_runtime();

class CudaLeafEngine {
public:
    // Real CUDA runtime constructor (defined in src/cuda_leaf_15smooth.cu).
    CudaLeafEngine(const CudaLeafConfig& cfg, titan::common::ThreadPool& fallback_pool);

    // Injectable runtime constructor for host unit testing and gcov instrumentation.
    CudaLeafEngine(const CudaLeafConfig& cfg,
                   titan::common::ThreadPool& fallback_pool,
                   std::unique_ptr<ICudaRuntimeOps> runtime)
        : cfg_(cfg), fallback_pool_(fallback_pool), rt_(std::move(runtime)) {
        init_resources_();
    }

    CudaLeafEngine(const CudaLeafEngine&) = delete;
    CudaLeafEngine& operator=(const CudaLeafEngine&) = delete;
    CudaLeafEngine(CudaLeafEngine&&) = delete;
    CudaLeafEngine& operator=(CudaLeafEngine&&) = delete;

    ~CudaLeafEngine() noexcept { release_resources_(); }

    void multiply_leaf(const u64* a,
                       size_t na,
                       const u64* b,
                       size_t nb,
                       u64* out,
                       size_t nout,
                       bool is_square) {
        if (na == 0 || nb == 0) {
            std::fill(out, out + nout, 0ULL);
            return;
        }
        const u64* b_eff = is_square ? a : b;
        const size_t nb_eff = is_square ? na : nb;

        // Route small leaves to CPU to amortize PCIe latency.
        if (std::min(na, nb_eff) < cfg_.min_gpu_conv_limbs ||
            na + nb_eff <= 2 * titan::common::SCHOOLBOOK_THRESHOLD_64) {
            titan::common::mul_15smooth_64(a, na, b_eff, nb_eff, out, nout, is_square,
                                           fallback_pool_);
            ++stats_.leaves_cpu_fallback;
            return;
        }

        // Canonicalize na >= nb_eff for commutative MUL so nb_eff <= M/2 always holds.
        const u64* a_use = a;
        size_t na_use = na;
        const u64* b_use = b_eff;
        size_t nb_use = nb_eff;
        if (!is_square && nb_use > na_use) {
            std::swap(a_use, b_use);
            std::swap(na_use, nb_use);
        }

        const u64 min_conv = static_cast<u64>(na_use) + static_cast<u64>(nb_use);
        const u64 m_u64 = titan::common::next_15smooth_len(min_conv);
        const size_t m = static_cast<size_t>(m_u64);
        if (m_u64 > 2ULL * cfg_.max_leaf_limbs) {
            throw std::overflow_error("leaf convolution length exceeds configured max_leaf_limbs");
        }

        ensure_vram_capacity_(m);
        ensure_twiddles_for_m_(m_u64);

        // Stream raw_a into d_out[0..na_use) on stream_h2d_ using double-buffered pinned pool.
        stream_h2d_chunked_(d_out_, a_use, na_use);
        rt_->event_record(ev_h2d_a_done_, stream_h2d_);

        // Start Prime 0 immediately while raw_b transfers over PCIe on stream_h2d_.
        rt_->stream_wait_event(stream_compute_, ev_h2d_a_done_);
        rt_->launch_reduce_pad(0, d_out_, na_use, d_r1_, m, stream_compute_);

        if (is_square) {
            rt_->launch_ntt_sqr_roundtrip(plans_[0], d_r1_, d_tw_packs_ + 0, d_tw_packs_ + 1,
                                          stream_compute_);

            rt_->launch_reduce_pad(1, d_out_, na_use, d_r2_, m, stream_compute_);
            rt_->launch_ntt_sqr_roundtrip(plans_[1], d_r2_, d_tw_packs_ + 2, d_tw_packs_ + 3,
                                          stream_compute_);

            rt_->launch_reduce_pad(2, d_out_, na_use, d_r3_, m, stream_compute_);
            rt_->launch_ntt_sqr_roundtrip(plans_[2], d_r3_, d_tw_packs_ + 4, d_tw_packs_ + 5,
                                          stream_compute_);
        } else {
            rt_->launch_ntt_forward(plans_[0], d_r1_, d_tw_packs_ + 0, stream_compute_);

            // Pack raw_b into upper tail d_out[m - nb_use .. m) (disjoint from [0..na_use)).
            stream_h2d_chunked_(d_out_ + (m - nb_use), b_use, nb_use);
            rt_->event_record(ev_h2d_b_done_, stream_h2d_);
            rt_->stream_wait_event(stream_compute_, ev_h2d_b_done_);

            // Prime 0 (P1): B -> d_r2_, NTT(B), pointwise d_r1_ *= d_r2_, INTT(d_r1_).
            rt_->launch_reduce_pad(0, d_out_ + (m - nb_use), nb_use, d_r2_, m, stream_compute_);
            rt_->launch_ntt_forward(plans_[0], d_r2_, d_tw_packs_ + 0, stream_compute_);
            rt_->launch_pointwise_sqr_mul(0, d_r1_, d_r2_, m, false, stream_compute_);
            rt_->launch_ntt_inverse(plans_[0], d_r1_, d_tw_packs_ + 1, stream_compute_);

            // Prime 1 (P2): A -> d_r2_, B -> d_r3_, pointwise, INTT(d_r2_).
            rt_->launch_reduce_pad(1, d_out_, na_use, d_r2_, m, stream_compute_);
            rt_->launch_ntt_forward(plans_[1], d_r2_, d_tw_packs_ + 2, stream_compute_);
            rt_->launch_reduce_pad(1, d_out_ + (m - nb_use), nb_use, d_r3_, m, stream_compute_);
            rt_->launch_ntt_forward(plans_[1], d_r3_, d_tw_packs_ + 2, stream_compute_);
            rt_->launch_pointwise_sqr_mul(1, d_r2_, d_r3_, m, false, stream_compute_);
            rt_->launch_ntt_inverse(plans_[1], d_r2_, d_tw_packs_ + 3, stream_compute_);

            // Prime 2 (P3): A -> d_r3_; reduce raw_b from tail d_out[m - nb_use .. m) in-place.
            rt_->launch_reduce_pad(2, d_out_, na_use, d_r3_, m, stream_compute_);
            rt_->launch_ntt_forward(plans_[2], d_r3_, d_tw_packs_ + 4, stream_compute_);
            rt_->launch_reduce_from_tail(2, d_out_, nb_use, m, stream_compute_);
            rt_->launch_ntt_forward(plans_[2], d_out_, d_tw_packs_ + 4, stream_compute_);
            rt_->launch_pointwise_sqr_mul(2, d_r3_, d_out_, m, false, stream_compute_);
            rt_->launch_ntt_inverse(plans_[2], d_r3_, d_tw_packs_ + 5, stream_compute_);
        }

        // Ensure H2D staging buffers are idle before reusing them for D2H.
        rt_->stream_synchronize(stream_h2d_);
        h2d_slot_in_flight_[0] = false;
        h2d_slot_in_flight_[1] = false;

        if (cfg_.enable_gpu_garner) {
            run_gpu_garner_and_d2h_(m, out, nout);
        } else {
            run_cpu_crt_fallback_(m, out, nout);
        }

        stats_.last_ntt_len = m_u64;
        ++stats_.leaves_gpu;
    }

    [[nodiscard]] titan::common::LeafMulHook make_hook() {
        return [this](const u64* a, size_t na, const u64* b, size_t nb, u64* out, size_t nout,
                      bool is_square) {
            this->multiply_leaf(a, na, b, nb, out, nout, is_square);
        };
    }

    [[nodiscard]] const CudaLeafStats& stats() const noexcept { return stats_; }

private:
    void parallel_copy_u64_(u64* dst, const u64* src, size_t count) {
        if (count < (1ULL << 17U) || fallback_pool_.thread_count() <= 1U) {
            std::memcpy(dst, src, count * sizeof(u64));
            return;
        }
        fallback_pool_.parallel_for(count, 1ULL << 16U, [&](size_t begin, size_t end) {
            std::memcpy(dst + begin, src + begin, (end - begin) * sizeof(u64));
        });
    }

    void init_resources_() {
        if (!rt_) {
            throw std::invalid_argument("ICudaRuntimeOps must not be null");
        }
        if (cfg_.max_leaf_limbs == 0ULL) {
            throw std::invalid_argument("max_leaf_limbs must be > 0");
        }
        stats_.gpu_garner_active = cfg_.enable_gpu_garner;

        try {
            rt_->set_device(cfg_.device_id);
            u64 free_b = 0ULL;
            u64 total_b = 0ULL;
            rt_->mem_get_info(free_b, total_b);

            if (cfg_.vram_budget_bytes > 0ULL) {
                vram_budget_bytes_ = cfg_.vram_budget_bytes;
            } else if (total_b <= (20ULL << 30U)) {
                // Local 16 GiB WDDM safe ceiling: 12.00 GiB buffers + 256 MiB aux/twiddles.
                vram_budget_bytes_ = (12ULL << 30U) + (256ULL << 20U);
            } else {
                const u64 margin = 2ULL << 30U;
                vram_budget_bytes_ = (total_b > margin) ? (total_b - margin) : total_b;
            }

            stream_h2d_ = rt_->stream_create();
            stream_compute_ = rt_->stream_create();
            stream_d2h_ = rt_->stream_create();
            ev_h2d_a_done_ = rt_->event_create();
            ev_h2d_b_done_ = rt_->event_create();
            ev_compute_done_ = rt_->event_create();
            ev_stage_done_[0] = rt_->event_create();
            ev_stage_done_[1] = rt_->event_create();

            // Persistent double-buffered pinned host staging pool (allocated once).
            const u64 max_needed_words = std::max<u64>(1024ULL, cfg_.max_leaf_limbs);
            stage_words_ = static_cast<size_t>(
                std::min<u64>(max_needed_words, static_cast<u64>(PINNED_STAGE_MAX_WORDS)));
            const size_t stage_bytes = stage_words_ * sizeof(u64);
            const size_t tw_bytes = 6U * sizeof(PrimeTwiddlePack);

            h_stage_[0] = static_cast<u64*>(rt_->host_alloc_pinned(stage_bytes));
            h_stage_[1] = static_cast<u64*>(rt_->host_alloc_pinned(stage_bytes));
            h_tw_packs_ = static_cast<PrimeTwiddlePack*>(rt_->host_alloc_pinned(tw_bytes));
            h_meta_pinned_ = static_cast<u64*>(rt_->host_alloc_pinned(32U));
            stats_.peak_pinned_bytes = 2U * stage_bytes + tw_bytes + 32U;

            d_tw_packs_ = static_cast<PrimeTwiddlePack*>(rt_->device_malloc(tw_bytes));
            d_meta_ = static_cast<u64*>(rt_->device_malloc(32U));
            tw_packs_bytes_ = tw_bytes;
            stats_.peak_vram_bytes = tw_bytes + 32U;
        } catch (...) {
            release_resources_();
            throw;
        }
    }

    void ensure_twiddles_for_m_(u64 m) {
        if (m == cached_tw_m_) {
            return;
        }
        plans_[0] = build_prime_ntt_plan<0>(m);
        plans_[1] = build_prime_ntt_plan<1>(m);
        plans_[2] = build_prime_ntt_plan<2>(m);

        build_twiddle_pack<0>(plans_[0], false, h_tw_packs_[0]);
        build_twiddle_pack<0>(plans_[0], true, h_tw_packs_[1]);
        build_twiddle_pack<1>(plans_[1], false, h_tw_packs_[2]);
        build_twiddle_pack<1>(plans_[1], true, h_tw_packs_[3]);
        build_twiddle_pack<2>(plans_[2], false, h_tw_packs_[4]);
        build_twiddle_pack<2>(plans_[2], true, h_tw_packs_[5]);

        rt_->memcpy_h2d_async(d_tw_packs_, h_tw_packs_, tw_packs_bytes_, stream_compute_);
        cached_tw_m_ = m;
    }

    void ensure_vram_capacity_(size_t m) {
        if (m <= vram_cap_words_) {
            return;
        }

        auto calc_needed = [&](size_t words, size_t& buf_b, size_t& aux_b) -> u64 {
            buf_b = words * sizeof(u64);
            aux_b = cfg_.enable_gpu_garner ? rt_->required_garner_aux_bytes(words) : 0U;
            return 4ULL * static_cast<u64>(buf_b) + static_cast<u64>(aux_b) +
                   static_cast<u64>(tw_packs_bytes_) + 32ULL;
        };

        size_t alloc_m = m;
        size_t buf_bytes = 0U;
        size_t aux_bytes = 0U;
        u64 needed_vram = calc_needed(alloc_m, buf_bytes, aux_bytes);
        if (needed_vram > vram_budget_bytes_) {
            throw std::runtime_error("requested CUDA VRAM exceeds configured budget");
        }

        // Once a run reaches multi-billion-index scale, pre-size straight to 2*max_leaf_limbs
        // (when it fits the VRAM budget) to eliminate repeated WDDM cudaFree/cudaMalloc churn.
        if (cfg_.vram_presize_threshold_words > 0ULL &&
            static_cast<u64>(m) >= cfg_.vram_presize_threshold_words) {
            const size_t full_m = static_cast<size_t>(2ULL * cfg_.max_leaf_limbs);
            if (full_m > alloc_m) {
                size_t full_buf = 0U;
                size_t full_aux = 0U;
                const u64 full_needed = calc_needed(full_m, full_buf, full_aux);
                if (full_needed <= vram_budget_bytes_) {
                    alloc_m = full_m;
                    buf_bytes = full_buf;
                    aux_bytes = full_aux;
                    needed_vram = full_needed;
                }
            }
        }

        // Release previous buffers before reallocating so peak VRAM stays bounded.
        free_vram_buffers_();

        try {
            d_r1_ = static_cast<u64*>(rt_->device_malloc(buf_bytes));
            d_r2_ = static_cast<u64*>(rt_->device_malloc(buf_bytes));
            d_r3_ = static_cast<u64*>(rt_->device_malloc(buf_bytes));
            d_out_ = static_cast<u64*>(rt_->device_malloc(buf_bytes));
            if (aux_bytes > 0U) {
                d_garner_aux_ = rt_->device_malloc(aux_bytes);
                garner_aux_bytes_ = aux_bytes;
            }
            vram_cap_words_ = alloc_m;
            stats_.peak_vram_bytes = std::max(stats_.peak_vram_bytes, needed_vram);
        } catch (...) {
            free_vram_buffers_();
            throw;
        }
    }

    void stream_h2d_chunked_(u64* d_dst, const u64* h_src, size_t n_words) {
        size_t off = 0;
        while (off < n_words) {
            if (h2d_slot_in_flight_[h2d_slot_]) {
                rt_->event_synchronize(ev_stage_done_[h2d_slot_]);
                h2d_slot_in_flight_[h2d_slot_] = false;
            }
            const size_t chunk = std::min(stage_words_, n_words - off);
            parallel_copy_u64_(h_stage_[h2d_slot_], h_src + off, chunk);
            rt_->memcpy_h2d_async(d_dst + off, h_stage_[h2d_slot_], chunk * sizeof(u64),
                                  stream_h2d_);
            rt_->event_record(ev_stage_done_[h2d_slot_], stream_h2d_);
            h2d_slot_in_flight_[h2d_slot_] = true;
            off += chunk;
            h2d_slot_ ^= 1;
        }
    }

    void stream_d2h_chunked_(u64* h_dst, const u64* d_src, size_t n_words) {
        size_t off = 0;
        int slot = 0;
        size_t prev_off = 0;
        size_t prev_chunk = 0;
        int prev_slot = -1;

        while (off < n_words) {
            const size_t chunk = std::min(stage_words_, n_words - off);
            rt_->memcpy_d2h_async(h_stage_[slot], d_src + off, chunk * sizeof(u64), stream_d2h_);
            rt_->event_record(ev_stage_done_[slot], stream_d2h_);

            if (prev_slot >= 0) {
                rt_->event_synchronize(ev_stage_done_[prev_slot]);
                parallel_copy_u64_(h_dst + prev_off, h_stage_[prev_slot], prev_chunk);
            }
            prev_off = off;
            prev_chunk = chunk;
            prev_slot = slot;
            off += chunk;
            slot ^= 1;
        }
        if (prev_slot >= 0) {
            rt_->event_synchronize(ev_stage_done_[prev_slot]);
            parallel_copy_u64_(h_dst + prev_off, h_stage_[prev_slot], prev_chunk);
        }
    }

    void run_gpu_garner_and_d2h_(size_t m, u64* out, size_t nout) {
        u32* d_overflow = reinterpret_cast<u32*>(d_meta_);
        u64* d_final_carry = d_meta_ + 1;
        rt_->memset_async(d_meta_, 0, 32U, stream_compute_);

        rt_->launch_gpu_garner_carry(d_r1_, d_r2_, d_r3_, m, d_out_, nout, d_garner_aux_,
                                     garner_aux_bytes_, d_overflow, d_final_carry,
                                     stream_compute_);
        rt_->event_record(ev_compute_done_, stream_compute_);

        // Transfer metadata first on stream_d2h_ and check overflow before copying limbs.
        rt_->stream_wait_event(stream_d2h_, ev_compute_done_);
        rt_->memcpy_d2h_async(h_meta_pinned_, d_meta_, 32U, stream_d2h_);
        rt_->stream_synchronize(stream_d2h_);

        const u32 overflow_flag = static_cast<u32>(h_meta_pinned_[0] & 0xffffffffULL);
        const u64 fc_lo = h_meta_pinned_[1];
        const u64 fc_hi = h_meta_pinned_[2];
        if (overflow_flag != 0U) {
            throw std::overflow_error("GPU-Garner carry overflow beyond nout");
        }

        const size_t copy_limbs = std::min(m, nout);
        if (copy_limbs > 0) {
            stream_d2h_chunked_(out, d_out_, copy_limbs);
        }

        // Spill any final carry when M < nout and zero-fill remaining tail.
        size_t pos = copy_limbs;
        u128 fc = (static_cast<u128>(fc_hi) << 64U) | static_cast<u128>(fc_lo);
        while (pos < nout && fc != 0) {
            out[pos++] = static_cast<u64>(fc);
            fc >>= 64U;
        }
        while (pos < nout) {
            out[pos++] = 0ULL;
        }
        if (fc != 0) {
            throw std::overflow_error("GPU-Garner final carry overflow beyond nout");
        }
    }

    void run_cpu_crt_fallback_(size_t m, u64* out, size_t nout) {
        rt_->event_record(ev_compute_done_, stream_compute_);
        rt_->stream_wait_event(stream_d2h_, ev_compute_done_);

        std::vector<u64> h_r1(m);
        std::vector<u64> h_r2(m);
        std::vector<u64> h_r3(m);
        stream_d2h_chunked_(h_r1.data(), d_r1_, m);
        stream_d2h_chunked_(h_r2.data(), d_r2_, m);
        stream_d2h_chunked_(h_r3.data(), d_r3_, m);

        titan::common::reconstruct_and_carry_64(
            h_r1.data(), h_r2.data(), h_r3.data(), m, out, nout,
            [this](size_t count, const std::function<void(size_t, size_t)>& fn) {
                fallback_pool_.parallel_for(count, 1, fn);
            });
    }

    void free_vram_buffers_() noexcept {
        if (!rt_) {
            return;
        }
        if (d_r1_ != nullptr) {
            rt_->device_free(d_r1_);
            d_r1_ = nullptr;
        }
        if (d_r2_ != nullptr) {
            rt_->device_free(d_r2_);
            d_r2_ = nullptr;
        }
        if (d_r3_ != nullptr) {
            rt_->device_free(d_r3_);
            d_r3_ = nullptr;
        }
        if (d_out_ != nullptr) {
            rt_->device_free(d_out_);
            d_out_ = nullptr;
        }
        if (d_garner_aux_ != nullptr) {
            rt_->device_free(d_garner_aux_);
            d_garner_aux_ = nullptr;
        }
        garner_aux_bytes_ = 0U;
        vram_cap_words_ = 0U;
    }

    void release_resources_() noexcept {
        if (!rt_) {
            return;
        }
        free_vram_buffers_();
        if (d_tw_packs_ != nullptr) {
            rt_->device_free(d_tw_packs_);
            d_tw_packs_ = nullptr;
        }
        if (d_meta_ != nullptr) {
            rt_->device_free(d_meta_);
            d_meta_ = nullptr;
        }
        for (int i = 0; i < 2; ++i) {
            if (h_stage_[i] != nullptr) {
                rt_->host_free_pinned(h_stage_[i]);
                h_stage_[i] = nullptr;
            }
            if (ev_stage_done_[i] != nullptr) {
                rt_->event_destroy(ev_stage_done_[i]);
                ev_stage_done_[i] = nullptr;
            }
        }
        if (h_tw_packs_ != nullptr) {
            rt_->host_free_pinned(h_tw_packs_);
            h_tw_packs_ = nullptr;
        }
        if (h_meta_pinned_ != nullptr) {
            rt_->host_free_pinned(h_meta_pinned_);
            h_meta_pinned_ = nullptr;
        }
        if (ev_h2d_a_done_ != nullptr) {
            rt_->event_destroy(ev_h2d_a_done_);
            ev_h2d_a_done_ = nullptr;
        }
        if (ev_h2d_b_done_ != nullptr) {
            rt_->event_destroy(ev_h2d_b_done_);
            ev_h2d_b_done_ = nullptr;
        }
        if (ev_compute_done_ != nullptr) {
            rt_->event_destroy(ev_compute_done_);
            ev_compute_done_ = nullptr;
        }
        if (stream_h2d_ != nullptr) {
            rt_->stream_destroy(stream_h2d_);
            stream_h2d_ = nullptr;
        }
        if (stream_compute_ != nullptr) {
            rt_->stream_destroy(stream_compute_);
            stream_compute_ = nullptr;
        }
        if (stream_d2h_ != nullptr) {
            rt_->stream_destroy(stream_d2h_);
            stream_d2h_ = nullptr;
        }
    }

    CudaLeafConfig cfg_{};
    titan::common::ThreadPool& fallback_pool_;
    std::unique_ptr<ICudaRuntimeOps> rt_;
    CudaLeafStats stats_{};

    u64 vram_budget_bytes_{0};
    size_t vram_cap_words_{0};
    size_t tw_packs_bytes_{0};
    size_t garner_aux_bytes_{0};
    size_t stage_words_{0};
    u64 cached_tw_m_{0};
    PrimeNttPlan plans_[3]{};

    u64* d_r1_{nullptr};
    u64* d_r2_{nullptr};
    u64* d_r3_{nullptr};
    u64* d_out_{nullptr};
    PrimeTwiddlePack* d_tw_packs_{nullptr};
    void* d_garner_aux_{nullptr};
    u64* d_meta_{nullptr};

    u64* h_stage_[2]{nullptr, nullptr};
    PrimeTwiddlePack* h_tw_packs_{nullptr};
    u64* h_meta_pinned_{nullptr};

    CudaStreamHandle stream_h2d_{nullptr};
    CudaStreamHandle stream_compute_{nullptr};
    CudaStreamHandle stream_d2h_{nullptr};

    CudaEventHandle ev_h2d_a_done_{nullptr};
    CudaEventHandle ev_h2d_b_done_{nullptr};
    CudaEventHandle ev_compute_done_{nullptr};
    CudaEventHandle ev_stage_done_[2]{nullptr, nullptr};
    int h2d_slot_{0};
    bool h2d_slot_in_flight_[2]{false, false};
};

}  // namespace titan::cuda
