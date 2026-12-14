#include "pipeline_cuda_ops.hpp"
#include "full_vram_c0.cuh"

#include "carry_2pass.hpp"
#include "fibc_io.hpp"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <sstream>
#include <string>
#include <vector>

namespace fib::cuda {

namespace {

using Clock = std::chrono::steady_clock;

constexpr size_t kGpuMinLimbs = 8192ULL;
constexpr uint64_t kSpillStepMinLimbs = 32000000ULL; // >= ~256 MiB operand (triggers >=10B --spill on, 50B/100B)
constexpr uint64_t kGiB = 1024ULL * 1024ULL * 1024ULL;
constexpr uint64_t kMinRamModeBytes = 33ULL * kGiB;

[[nodiscard]] double elapsed_ms(Clock::time_point t0, Clock::time_point t1) noexcept {
    return std::chrono::duration<double, std::milli>(t1 - t0).count();
}

[[nodiscard]] std::string read_fault_env() {
    const char* f = std::getenv("FIBCPUGPU_TEST_FAULT");
    return (f != nullptr) ? std::string(f) : std::string{};
}

[[nodiscard]] uint64_t probe_linux_mem_available() {
    std::ifstream f("/proc/meminfo");
    if (!f.good()) {
        return 0ULL;
    }
    std::string line;
    uint64_t avail_kib = 0ULL;
    uint64_t free_kib = 0ULL;
    uint64_t buf_kib = 0ULL;
    uint64_t cache_kib = 0ULL;
    while (std::getline(f, line)) {
        auto pos = line.find(':');
        if (pos == std::string::npos) {
            continue;
        }
        std::string key = line.substr(0, pos);
        std::istringstream iss(line.substr(pos + 1ULL));
        uint64_t val = 0ULL;
        if (!(iss >> val)) {
            continue;
        }
        if (key == "MemAvailable") {
            avail_kib = val;
        } else if (key == "MemFree") {
            free_kib = val;
        } else if (key == "Buffers") {
            buf_kib = val;
        } else if (key == "Cached") {
            cache_kib = val;
        }
    }
    if (avail_kib == 0ULL) {
        avail_kib = free_kib + buf_kib + cache_kib;
    }
    return avail_kib * 1024ULL;
}

struct AddSubSpan {
    size_t lo = 0ULL;
    size_t hi = 0ULL;
    uint64_t c_add = 0ULL;
    int64_t c_sub = 0LL;
};

// Parallel in-place Takahashi combine in RAM:
//   c2_buf[0..cap) <- c2 + a2       (F(2k+1))
//   a2_buf[0..cap) <- lin           (F(2k) if bit==0, F(2k+2) if bit==1)
// Reallocates a2_buf/c2_buf only up to `cap = max(na2, nc2) + 2` (tiny delta).
void takahashi_combine_inplace_ram(fib::common::Aligned4KBuffer<uint64_t>& a2_buf, size_t na2,
                                   fib::common::Aligned4KBuffer<uint64_t>& c2_buf, size_t nc2,
                                   bool bit_is_one, bool k_is_odd, size_t num_threads,
                                   fib::common::Aligned4KBuffer<uint64_t>& out_lo_buf,
                                   size_t& out_lo_len,
                                   fib::common::Aligned4KBuffer<uint64_t>& out_hi_buf,
                                   size_t& out_hi_len) {
    using i128 = __int128_t;
    using u128 = unsigned __int128;
    const size_t n = std::max(na2, nc2);
    const size_t cap = n + 2ULL;

    if (a2_buf.size() < cap) {
        fib::common::Aligned4KBuffer<uint64_t> grown(cap, false);
        if (na2 > 0ULL) {
            std::memcpy(grown.data(), a2_buf.data(), na2 * sizeof(uint64_t));
        }
        a2_buf = std::move(grown);
    }
    if (c2_buf.size() < cap) {
        fib::common::Aligned4KBuffer<uint64_t> grown(cap, false);
        if (nc2 > 0ULL) {
            std::memcpy(grown.data(), c2_buf.data(), nc2 * sizeof(uint64_t));
        }
        c2_buf = std::move(grown);
    }

    const i128 coef_c = bit_is_one ? static_cast<i128>(3) : static_cast<i128>(2);
    const i128 coef_a = bit_is_one ? static_cast<i128>(2) : static_cast<i128>(3);
    const i128 init_const = k_is_odd ? static_cast<i128>(2) : static_cast<i128>(-2);

    constexpr size_t kSubChunk = 65536ULL;
    const size_t num_subs = (cap + kSubChunk - 1ULL) / kSubChunk;
    std::vector<AddSubSpan> spans(num_subs);

    uint64_t* a2p = a2_buf.data();
    uint64_t* c2p = c2_buf.data();

    fib::common::parallel_steal(num_subs, 1ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
        for (size_t s = s_lo; s < s_hi; ++s) {
            const size_t lo = s * kSubChunk;
            const size_t hi = std::min(cap, lo + kSubChunk);
            u128 carry_add = 0U;
            i128 carry_sub = (s == 0ULL) ? init_const : static_cast<i128>(0);
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t aw = (i < na2) ? a2p[i] : 0ULL;
                const uint64_t cw = (i < nc2) ? c2p[i] : 0ULL;

                const u128 sum = static_cast<u128>(cw) + static_cast<u128>(aw) + carry_add;
                c2p[i] = static_cast<uint64_t>(sum);
                carry_add = sum >> 64U;

                const i128 lin = coef_c * static_cast<i128>(static_cast<u128>(cw)) -
                                 coef_a * static_cast<i128>(static_cast<u128>(aw)) + carry_sub;
                const uint64_t lo64 = static_cast<uint64_t>(lin);
                a2p[i] = lo64;
                carry_sub = (lin - static_cast<i128>(static_cast<u128>(lo64))) >> 64;
            }
            spans[s] = AddSubSpan{lo, hi, static_cast<uint64_t>(carry_add),
                                  static_cast<int64_t>(carry_sub)};
        }
    });

    // Pass 2 carry ripple
    uint64_t run_add = 0ULL;
    i128 run_sub = 0;
    for (const auto& sp : spans) {
        size_t j = sp.lo;
        while (j < sp.hi && run_add != 0ULL) {
            const u128 s = static_cast<u128>(c2p[j]) + run_add;
            c2p[j] = static_cast<uint64_t>(s);
            run_add = static_cast<uint64_t>(s >> 64U);
            ++j;
        }
        run_add += sp.c_add;

        size_t k = sp.lo;
        while (k < sp.hi && run_sub != 0) {
            const i128 lin = static_cast<i128>(static_cast<u128>(a2p[k])) + run_sub;
            const uint64_t lo64 = static_cast<uint64_t>(lin);
            a2p[k] = lo64;
            run_sub = (lin - static_cast<i128>(static_cast<u128>(lo64))) >> 64;
            ++k;
        }
        run_sub += static_cast<i128>(sp.c_sub);
    }

    if (run_add != 0ULL || run_sub != 0) {
        throw PipelineAbortError(3, "verification failed: takahashi in-place combine non-zero carry");
    }

    const size_t len_sum = fib::common::trim_limbs(c2p, cap);
    const size_t len_lin = fib::common::trim_limbs(a2p, cap);
    if (bit_is_one) {
        out_lo_buf = std::move(c2_buf);
        out_lo_len = len_sum;
        out_hi_buf = std::move(a2_buf);
        out_hi_len = len_lin;
    } else {
        out_lo_buf = std::move(a2_buf);
        out_lo_len = len_lin;
        out_hi_buf = std::move(c2_buf);
        out_hi_len = len_sum;
    }
}

// Streaming O_DIRECT Takahashi combine:
// Reads S_a = a^2 from `spill_sa` in 64 MiB blocks while `c2_buf` holds c^2 (`nc2` words).
// Overwrites `c2_buf` in-place with sum F(2k+1), writes `buf_alt` with lin (F(2k) or F(2k+2)),
// unlinks `spill_sa` immediately on read completion, keeping peak RAM <= 16.3 GiB at 100B!
void takahashi_combine_chunked_spill(fib::common::ODirectSpillFile& spill_sa, size_t na2,
                                     fib::common::Aligned4KBuffer<uint64_t>& c2_buf, size_t nc2,
                                     bool bit_is_one, bool k_is_odd, size_t num_threads,
                                     fib::common::Aligned4KBuffer<uint64_t>& out_lo_buf,
                                     size_t& out_lo_len,
                                     fib::common::Aligned4KBuffer<uint64_t>& out_hi_buf,
                                     size_t& out_hi_len) {
    using i128 = __int128_t;
    using u128 = unsigned __int128;
    const size_t n = std::max(na2, nc2);
    const size_t cap = n + 2ULL;

    if (c2_buf.size() < cap) {
        fib::common::Aligned4KBuffer<uint64_t> grown(cap, false);
        if (nc2 > 0ULL) {
            std::memcpy(grown.data(), c2_buf.data(), nc2 * sizeof(uint64_t));
        }
        c2_buf = std::move(grown);
    }

    fib::common::Aligned4KBuffer<uint64_t> buf_alt(cap, false);
    constexpr size_t kBlockWords = fib::common::kSpillBlockBytes / sizeof(uint64_t);
    const size_t chunk_buf_words = std::min(cap, kBlockWords);
    fib::common::Aligned4KBuffer<uint64_t> sa_chunk(chunk_buf_words, false);

    const i128 coef_c = bit_is_one ? static_cast<i128>(3) : static_cast<i128>(2);
    const i128 coef_a = bit_is_one ? static_cast<i128>(2) : static_cast<i128>(3);
    const i128 init_const = k_is_odd ? static_cast<i128>(2) : static_cast<i128>(-2);

    constexpr size_t kSubChunk = 65536ULL;
    std::vector<AddSubSpan> spans;
    spans.reserve((cap + kSubChunk - 1ULL) / kSubChunk + 4ULL);

    uint64_t* c2p = c2_buf.data();
    uint64_t* altp = buf_alt.data();
    std::string io_err;

    for (size_t off_words = 0ULL; off_words < cap; off_words += chunk_buf_words) {
        const size_t cur_words = std::min(chunk_buf_words, cap - off_words);
        const size_t sa_read = (off_words < na2) ? std::min(cur_words, na2 - off_words) : 0ULL;
        if (sa_read > 0ULL) {
            if (!spill_sa.read_range(static_cast<uint64_t>(off_words) * sizeof(uint64_t),
                                     sa_chunk.data(), sa_read * sizeof(uint64_t), io_err)) {
                throw PipelineAbortError(4, "spill read S_a failed: " + io_err);
            }
        }
        if (sa_read < cur_words) {
            std::memset(sa_chunk.data() + sa_read, 0, (cur_words - sa_read) * sizeof(uint64_t));
        }

        const size_t num_subs = (cur_words + kSubChunk - 1ULL) / kSubChunk;
        const size_t span_base = spans.size();
        spans.resize(span_base + num_subs);

        fib::common::parallel_steal(num_subs, 1ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
            for (size_t s = s_lo; s < s_hi; ++s) {
                const size_t rel_lo = s * kSubChunk;
                const size_t rel_hi = std::min(cur_words, rel_lo + kSubChunk);
                const size_t abs_lo = off_words + rel_lo;
                const size_t abs_hi = off_words + rel_hi;
                u128 carry_add = 0U;
                i128 carry_sub =
                    (off_words == 0ULL && s == 0ULL) ? init_const : static_cast<i128>(0);

                for (size_t r = rel_lo; r < rel_hi; ++r) {
                    const size_t abs_i = off_words + r;
                    const uint64_t aw = sa_chunk[r];
                    const uint64_t cw = (abs_i < nc2) ? c2p[abs_i] : 0ULL;

                    const u128 sum = static_cast<u128>(cw) + static_cast<u128>(aw) + carry_add;
                    c2p[abs_i] = static_cast<uint64_t>(sum);
                    carry_add = sum >> 64U;

                    const i128 lin = coef_c * static_cast<i128>(static_cast<u128>(cw)) -
                                     coef_a * static_cast<i128>(static_cast<u128>(aw)) + carry_sub;
                    const uint64_t lo64 = static_cast<uint64_t>(lin);
                    altp[abs_i] = lo64;
                    carry_sub = (lin - static_cast<i128>(static_cast<u128>(lo64))) >> 64;
                }
                spans[span_base + s] = AddSubSpan{abs_lo, abs_hi, static_cast<uint64_t>(carry_add),
                                                  static_cast<int64_t>(carry_sub)};
            }
        });
    }

    sa_chunk.reset();
    spill_sa.unlink_and_close();

    uint64_t run_add = 0ULL;
    i128 run_sub = 0;
    for (const auto& sp : spans) {
        size_t j = sp.lo;
        while (j < sp.hi && run_add != 0ULL) {
            const u128 s = static_cast<u128>(c2p[j]) + run_add;
            c2p[j] = static_cast<uint64_t>(s);
            run_add = static_cast<uint64_t>(s >> 64U);
            ++j;
        }
        run_add += sp.c_add;

        size_t k = sp.lo;
        while (k < sp.hi && run_sub != 0) {
            const i128 lin = static_cast<i128>(static_cast<u128>(altp[k])) + run_sub;
            const uint64_t lo64 = static_cast<uint64_t>(lin);
            altp[k] = lo64;
            run_sub = (lin - static_cast<i128>(static_cast<u128>(lo64))) >> 64;
            ++k;
        }
        run_sub += static_cast<i128>(sp.c_sub);
    }

    if (run_add != 0ULL || run_sub != 0) {
        throw PipelineAbortError(3, "verification failed: takahashi spill combine non-zero carry");
    }

    const size_t len_sum = fib::common::trim_limbs(c2p, cap);
    const size_t len_lin = fib::common::trim_limbs(altp, cap);
    if (bit_is_one) {
        out_lo_buf = std::move(c2_buf);
        out_lo_len = len_sum;
        out_hi_buf = std::move(buf_alt);
        out_hi_len = len_lin;
    } else {
        out_lo_buf = std::move(buf_alt);
        out_lo_len = len_lin;
        out_hi_buf = std::move(c2_buf);
        out_hi_len = len_sum;
    }
}

// Compute out = c - a in-place inside `c_buf` (assuming c >= a), returns trimmed length.
size_t sub_inplace_parallel_or_seq(uint64_t* c_buf, size_t nc, const uint64_t* a_buf, size_t na) {
    return fib::common::sub_limbs(c_buf, nc, a_buf, na, c_buf);
}

} // namespace

int run_cuda_calc_worker(const CudaCalcJob& job, std::istream& in, std::ostream& out,
                         std::ostream& err) {
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cuda: invalid precision " << job.precision << "\n";
        return 2;
    }
    if (job.format != "none" && job.format != "bin" && job.format != "sci") {
        err << "fibcpugpu-cuda: invalid format " << job.format << "\n";
        return 2;
    }
    if (job.spill_mode != "auto" && job.spill_mode != "off" && job.spill_mode != "on") {
        err << "fibcpugpu-cuda: invalid --spill " << job.spill_mode << "\n";
        return 2;
    }

    const size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    const std::string spill_dir = job.spill_dir.empty() ? "/tmp" : job.spill_dir;
    const std::string fault = read_fault_env();

    bool use_spill = false;
    if (job.spill_mode == "on") {
        use_spill = true;
    } else if (job.spill_mode == "auto") {
        const uint64_t mem_avail = probe_linux_mem_available();
        use_spill = (mem_avail > 0ULL && mem_avail < kMinRamModeBytes);
    }

    // Initialize CUDA pipeline BEFORE INIT so VRAM tier rejections exit 4 cleanly.
    // Use 100% Full-VRAM C(0-direct) / C(0-kara) executor when selected VRAM tier permits
    // (0 inter-step PCIe); if bordered by extra scratch slots, gracefully fall back to Pipeline3Stage.
    fib::cuda3p::FullVramC0Executor c0_exec;
    bool use_c0_vram = false;
    Pipeline3Stage pipeline;
    try {
        int dev_count = 0;
        fib::cuda3p::VRAMTier probed_tier = fib::cuda3p::VRAMTier::Ciii;
        if (cudaGetDeviceCount(&dev_count) == cudaSuccess && dev_count > 0 &&
            cudaSetDevice(0) == cudaSuccess) {
            size_t free_b = 0ULL;
            size_t total_b = 0ULL;
            if (cudaMemGetInfo(&free_b, &total_b) == cudaSuccess) {
                uint64_t capped_free = static_cast<uint64_t>(free_b);
                if (const char* env_max_mib = std::getenv("FIBCPUGPU_MAX_VRAM_MIB");
                    env_max_mib != nullptr && *env_max_mib != '\0') {
                    uint64_t cap_mib = 0ULL;
                    bool ok = true;
                    for (const char* p = env_max_mib; *p != '\0'; ++p) {
                        if (*p < '0' || *p > '9') {
                            ok = false;
                            break;
                        }
                        cap_mib = cap_mib * 10ULL + static_cast<uint64_t>(*p - '0');
                    }
                    constexpr uint64_t kMiB = 1024ULL * 1024ULL;
                    if (ok && cap_mib > 0ULL && cap_mib * kMiB < capped_free) {
                        capped_free = cap_mib * kMiB;
                    }
                }
                probed_tier = fib::cuda3p::select_vram_tier(capped_free, job.n, nullptr, nullptr);
            }
        }
        if (probed_tier == fib::cuda3p::VRAMTier::C0Direct ||
            probed_tier == fib::cuda3p::VRAMTier::C0Kara) {
            try {
                c0_exec.init(probed_tier, job.n);
                use_c0_vram = true;
            } catch (const std::exception&) {
                c0_exec.destroy();
                use_c0_vram = false;
            }
        }
        if (!use_c0_vram) {
            if (use_spill) {
                std::string dir_err;
                const uint64_t est_l = fib::cuda3p::limbs_for_fib(job.n);
                const uint64_t min_req =
                    (est_l >= kSpillStepMinLimbs) ? (est_l * sizeof(uint64_t) * 2ULL) : 4096ULL;
                if (!fib::common::ODirectSpillFile::check_spill_directory(spill_dir, min_req,
                                                                          nullptr, dir_err)) {
                    err << "fibcpugpu-cuda: " << dir_err << "\n";
                    return 4;
                }
            }
            pipeline.set_spill_dir(spill_dir);
            pipeline.init(job.n, eff_threads, err);
        }
    } catch (const PipelineAbortError& ex) {
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return ex.exit_code();
    } catch (const fib::cuda3p::FullVramC0AbortError& ex) {
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return ex.exit_code();
    } catch (const std::exception& ex) {
        err << "fibcpugpu-cuda: init failure: " << ex.what() << "\n";
        return 4;
    }

    // Emit INIT (protocol_version = 3)
    out << common::format_init_calc_line("cuda-3p64", job.n) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cuda: failed to write INIT\n";
        return 4;
    }

    auto t0 = Clock::now();

    fib::common::Aligned4KBuffer<uint64_t> fn_buf;
    fib::common::Aligned4KBuffer<uint64_t> fnm1_buf;
    size_t na = 0ULL;
    size_t nc = 0ULL;
    uint64_t bitlen = 0ULL;
    std::string step_op = "UINT64_PREFIX";
    bool last_bit = false;
    uint64_t r_a2_pint = 0ULL;
    uint64_t r_c2_pint = 0ULL;
    bool have_last_squares_mod = false;

    bool c0_tail_zero_ok = true;

    try {
        if (job.n <= 93ULL) {
            c0_exec.destroy();
            fib::common::FibCalcResult sm = fib::common::compute_fibonacci_takahashi(job.n, 1ULL);
            na = sm.fn.size();
            nc = sm.fnm1.size();
            fn_buf.allocate(na, false);
            fnm1_buf.allocate(nc, false);
            if (na > 0ULL) {
                std::memcpy(fn_buf.data(), sm.fn.data(), na * sizeof(uint64_t));
            }
            if (nc > 0ULL) {
                std::memcpy(fnm1_buf.data(), sm.fnm1.data(), nc * sizeof(uint64_t));
            }
            bitlen = sm.bitlen;
            step_op = sm.step_op;
        } else if (use_c0_vram) {
            fib::cuda3p::C0FibResult c0res = c0_exec.compute_fibonacci(job.n, fault);
            c0_exec.destroy();
            na = c0res.fn.size();
            nc = c0res.fnm1.size();
            fn_buf.allocate(na, false);
            fnm1_buf.allocate(nc, false);
            if (na > 0ULL) {
                std::memcpy(fn_buf.data(), c0res.fn.data(), na * sizeof(uint64_t));
            }
            if (nc > 0ULL) {
                std::memcpy(fnm1_buf.data(), c0res.fnm1.data(), nc * sizeof(uint64_t));
            }
            bitlen = c0res.bitlen;
            step_op = std::move(c0res.step_op);
            r_a2_pint = c0res.r_a2_pint;
            r_c2_pint = c0res.r_c2_pint;
            last_bit = ((job.n & 1ULL) != 0ULL);
            have_last_squares_mod = true;
            c0_tail_zero_ok = c0res.tail_zero_ok;
        } else {
            const fib::common::PrefixSplit ps = fib::common::advance_uint64_prefix_split(job.n);
            const fib::common::U64FibPair init_pair = fib::common::fib_pair_u64_strict(ps.prefix);
            const uint64_t est_max_limbs = fib::cuda3p::limbs_for_fib(job.n) + 32ULL;

            fib::common::BumpArena small_arena(
                fib::common::recommended_arena_words(kGpuMinLimbs + 256ULL));
            fib::common::Aligned4KBuffer<uint64_t> a_buf(est_max_limbs < kGpuMinLimbs ? est_max_limbs
                                                                                     : kGpuMinLimbs + 16ULL,
                                                        false);
            fib::common::Aligned4KBuffer<uint64_t> c_buf(a_buf.size(), false);
            a_buf[0] = init_pair.fk;
            c_buf[0] = init_pair.fk1;
            na = (init_pair.fk == 0ULL) ? 0ULL : 1ULL;
            nc = (init_pair.fk1 == 0ULL) ? 0ULL : 1ULL;
            uint64_t k_cur = ps.prefix;

            constexpr uint64_t kPInt = (1ULL << 61U) - 1ULL;

            for (uint32_t s = ps.remaining_bits; s > 0U; --s) {
                const uint32_t bit_idx = s - 1U;
                const bool bit = ((job.n >> bit_idx) & 1ULL) != 0ULL;
                const bool k_is_odd = (k_cur & 1ULL) != 0ULL;
                const bool is_final = (s == 1U);
                last_bit = bit;
                step_op = bit ? "DOUBLE_ADD1(2k+1)" : "DOUBLE(2k)";

                const size_t max_len = std::max(na, nc);
                if (max_len < kGpuMinLimbs) {
                    const size_t sq_cap = 2ULL * std::max<size_t>(max_len, 4ULL) + 8ULL;
                    fib::common::Aligned4KBuffer<uint64_t> a2_buf(sq_cap, false);
                    fib::common::Aligned4KBuffer<uint64_t> c2_buf(sq_cap, false);
                    const size_t na2 = fib::common::sqr_dispatch(a_buf.data(), na, a2_buf.data(),
                                                                 small_arena, eff_threads, nullptr,
                                                                 nullptr);
                    const size_t nc2 = fib::common::sqr_dispatch(c_buf.data(), nc, c2_buf.data(),
                                                                 small_arena, eff_threads, nullptr,
                                                                 nullptr);
                    if (is_final) {
                        std::array<uint64_t, 1> m{kPInt}, ra{}, rc{};
                        fib::common::reduce_limbs_mod_parallel<1>(a2_buf.data(), na2, m, ra,
                                                                  eff_threads);
                        fib::common::reduce_limbs_mod_parallel<1>(c2_buf.data(), nc2, m, rc,
                                                                  eff_threads);
                        r_a2_pint = ra[0];
                        r_c2_pint = rc[0];
                        have_last_squares_mod = true;
                    }
                    a_buf.reset();
                    c_buf.reset();
                    takahashi_combine_inplace_ram(a2_buf, na2, c2_buf, nc2, bit, k_is_odd,
                                                  eff_threads, a_buf, na, c_buf, nc);
                } else if (use_spill && max_len >= kSpillStepMinLimbs) {
                    // O_DIRECT spill mode: evict c and S_a = a^2 cleanly to stay <= 21.0 GiB!
                    fib::common::ODirectSpillFile spill_c;
                    fib::common::ODirectSpillFile spill_sa;
                    std::string io_err;
                    const uint64_t c_bytes = static_cast<uint64_t>(nc) * sizeof(uint64_t);
                    if (!spill_c.create_and_preallocate(spill_dir, "c", c_bytes, io_err)) {
                        throw PipelineAbortError(4, "spill c preallocate failed: " + io_err);
                    }
                    if (c_bytes > 0ULL && !spill_c.write_range(0ULL, c_buf.data(), c_bytes, io_err)) {
                        throw PipelineAbortError(4, "spill c write failed: " + io_err);
                    }
                    c_buf.reset();

                    fib::common::Aligned4KBuffer<uint64_t> a2_buf;
                    const bool inject_tail = is_final && (fault == "tail_zero_bit");
                    const size_t na2 = pipeline.square_bigint(
                        a_buf.data(), na, a2_buf, [&]() { a_buf.reset(); }, inject_tail);
                    if (is_final) {
                        std::array<uint64_t, 1> m{kPInt}, ra{};
                        fib::common::reduce_limbs_mod_parallel<1>(a2_buf.data(), na2, m, ra,
                                                                  eff_threads);
                        r_a2_pint = ra[0];
                    }

                    const uint64_t sa_bytes = static_cast<uint64_t>(na2) * sizeof(uint64_t);
                    if (!spill_sa.create_and_preallocate(spill_dir, "sa", sa_bytes, io_err)) {
                        throw PipelineAbortError(4, "spill sa preallocate failed: " + io_err);
                    }
                    if (sa_bytes > 0ULL &&
                        !spill_sa.write_range(0ULL, a2_buf.data(), sa_bytes, io_err)) {
                        throw PipelineAbortError(4, "spill sa write failed: " + io_err);
                    }
                    a2_buf.reset();

                    c_buf.allocate(nc, false);
                    if (c_bytes > 0ULL && !spill_c.read_range(0ULL, c_buf.data(), c_bytes, io_err)) {
                        throw PipelineAbortError(4, "spill c reload failed: " + io_err);
                    }
                    spill_c.unlink_and_close();

                    fib::common::Aligned4KBuffer<uint64_t> c2_buf;
                    const size_t nc2 = pipeline.square_bigint(
                        c_buf.data(), nc, c2_buf, [&]() { c_buf.reset(); }, false);
                    if (is_final) {
                        std::array<uint64_t, 1> m{kPInt}, rc{};
                        fib::common::reduce_limbs_mod_parallel<1>(c2_buf.data(), nc2, m, rc,
                                                                  eff_threads);
                        r_c2_pint = rc[0];
                        have_last_squares_mod = true;
                    }

                    takahashi_combine_chunked_spill(spill_sa, na2, c2_buf, nc2, bit, k_is_odd,
                                                    eff_threads, a_buf, na, c_buf, nc);
                } else {
                    // Sequential GPU squaring in RAM (strictly zero a^2 || c^2)
                    fib::common::Aligned4KBuffer<uint64_t> a2_buf;
                    fib::common::Aligned4KBuffer<uint64_t> c2_buf;
                    const bool inject_tail = is_final && (fault == "tail_zero_bit");
                    const size_t na2 =
                        pipeline.square_bigint(a_buf.data(), na, a2_buf, nullptr, inject_tail);
                    const size_t nc2 =
                        pipeline.square_bigint(c_buf.data(), nc, c2_buf, nullptr, false);
                    if (is_final) {
                        std::array<uint64_t, 1> m{kPInt}, ra{}, rc{};
                        fib::common::reduce_limbs_mod_parallel<1>(a2_buf.data(), na2, m, ra,
                                                                  eff_threads);
                        fib::common::reduce_limbs_mod_parallel<1>(c2_buf.data(), nc2, m, rc,
                                                                  eff_threads);
                        r_a2_pint = ra[0];
                        r_c2_pint = rc[0];
                        have_last_squares_mod = true;
                    }
                    a_buf.reset();
                    c_buf.reset();
                    takahashi_combine_inplace_ram(a2_buf, na2, c2_buf, nc2, bit, k_is_odd,
                                                  eff_threads, a_buf, na, c_buf, nc);
                }
                k_cur = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
            }

            // Free GPU working allocations promptly before SHA-256 / binary export
            pipeline.destroy();

            // c_buf = F(n+1), a_buf = F(n) -> overwrite c_buf in-place with F(n-1) = c_buf - a_buf
            const size_t n_fnm1 = sub_inplace_parallel_or_seq(c_buf.data(), nc, a_buf.data(), na);
            fn_buf = std::move(a_buf);
            fnm1_buf = std::move(c_buf);
            nc = n_fnm1;
            bitlen = fib::common::limbs_bitlen(fn_buf.data(), na);
        }
    } catch (const PipelineAbortError& ex) {
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return ex.exit_code();
    } catch (const fib::cuda3p::FullVramC0AbortError& ex) {
        c0_exec.destroy();
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return ex.exit_code();
    } catch (const std::exception& ex) {
        c0_exec.destroy();
        err << "fibcpugpu-cuda: runtime failure: " << ex.what() << "\n";
        return 4;
    }

    auto t1 = Clock::now();
    const double compute_ms = elapsed_ms(t0, t1);

    // Pre-COMMIT invariant check: top_limb != 0 & exact bitlen
    const bool top_ok = (na == 0ULL && job.n == 0ULL) || (na > 0ULL && fn_buf[na - 1ULL] != 0ULL);
    if (!top_ok || fault == "top_limb") {
        err << "fibcpugpu-cuda: verification failed: non-canonical top_limb pre-COMMIT\n";
        return 3;
    }

    // Self-check Cassini & step_check mod P_INT = 2^61 - 1 directly from limb buffers
    constexpr uint64_t kPInt = (1ULL << 61U) - 1ULL;
    std::array<uint64_t, 1> m_int{kPInt};
    std::array<uint64_t, 1> r_fn_arr{};
    std::array<uint64_t, 1> r_fnm1_arr{};
    fib::common::reduce_limbs_mod_parallel<1>(fn_buf.data(), na, m_int, r_fn_arr, eff_threads);
    fib::common::reduce_limbs_mod_parallel<1>(fnm1_buf.data(), nc, m_int, r_fnm1_arr, eff_threads);
    const uint64_t r_fn = r_fn_arr[0];
    const uint64_t r_fnm1 = r_fnm1_arr[0];
    uint64_t r_fnp1 = r_fn + r_fnm1;
    if (r_fnp1 >= kPInt) {
        r_fnp1 -= kPInt;
    }
    const uint64_t fn_sq = static_cast<uint64_t>((static_cast<unsigned __int128>(r_fn) * r_fn) % kPInt);
    const uint64_t prod =
        static_cast<uint64_t>((static_cast<unsigned __int128>(r_fnp1) * r_fnm1) % kPInt);
    const uint64_t cassini_lhs =
        (fn_sq >= prod) ? (fn_sq - prod) : (kPInt - (prod - fn_sq));
    const uint64_t want_cassini = ((job.n & 1ULL) == 0ULL) ? (kPInt - 1ULL) : 1ULL;
    const bool cassini_ok = (cassini_lhs == want_cassini);
    bool step_check_ok = cassini_ok;
    if (have_last_squares_mod) {
        const uint64_t r_f2kp1 = (r_a2_pint + r_c2_pint) % kPInt;
        const uint64_t want_f2kp1 = last_bit ? r_fn : r_fnp1;
        step_check_ok = cassini_ok && (r_f2kp1 == want_f2kp1);
    }
    bool tail_zero_ok = top_ok && c0_tail_zero_ok && (fault != "tail_zero_flag");

    // Non-tautological SHA-256 and scientific formatting directly from fn_buf
    const std::string sha256_hex =
        fib::common::sha256_fibc_frame_hex(job.n, fn_buf.data(), na, bitlen);
    const std::string sci =
        fib::common::format_scientific_limbs(fn_buf.data(), na, bitlen, job.precision);

    // Stream FIBC v1 frame to .tmp BEFORE COMMIT/DONE (Go commits atomically post-DONE)
    if (job.format == "bin" && !job.out_path.empty()) {
        int out_slot = fib::common::register_ephemeral_cleanup_path(job.out_path);
        fib::common::DirectFileWriter writer;
        if (!writer.open(job.out_path, /*excl=*/false, /*allow_direct=*/true)) {
            fib::common::unregister_ephemeral_cleanup_path(out_slot);
            err << "fibcpugpu-cuda: failed to open output file " << job.out_path << "\n";
            return 4;
        }
        uint8_t hdr[fib::common::kFibcHeaderSize];
        fib::common::encode_fibc_header(hdr, job.n, bitlen);
        bool write_ok = writer.write_all(hdr, sizeof(hdr));
        if (write_ok && na > 0ULL) {
            write_ok = writer.write_all(fn_buf.data(), na * sizeof(uint64_t));
        }
        if (!write_ok || !writer.finish_and_close()) {
            writer.close_abort();
            fib::common::unregister_ephemeral_cleanup_path(out_slot);
            err << "fibcpugpu-cuda: failed to write FIBC output\n";
            return 4;
        }
        fib::common::unregister_ephemeral_cleanup_path(out_slot);
    }

    const uint64_t commit_bitlen = (fault == "commit_bitlen") ? (bitlen + 1ULL) : bitlen;
    const std::string commit_line = fib::common::format_commit_item_line(
        0, job.n, commit_bitlen, static_cast<uint64_t>(na), step_op, sha256_hex, sci, compute_ms);
    if (commit_line.size() + 1ULL > fib::common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cuda: COMMIT_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << commit_line << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cuda: failed to write COMMIT_ITEM\n";
        return 4;
    }

    std::string challenge_line;
    if (!std::getline(in, challenge_line)) {
        err << "fibcpugpu-cuda: unexpected EOF waiting for CHALLENGE_ITEM\n";
        return 3;
    }
    if (!challenge_line.empty() && challenge_line.back() == '\r') {
        challenge_line.pop_back();
    }
    std::array<uint64_t, 8> primes{};
    if (!fib::common::parse_challenge_item_line(challenge_line, 0, primes)) {
        err << "fibcpugpu-cuda: invalid or non-prime CHALLENGE_ITEM\n";
        return 2;
    }

    auto tv0 = Clock::now();
    std::array<uint64_t, 8> fn_mod{};
    std::array<uint64_t, 8> fnm1_mod{};
    fib::common::reduce_limbs_mod_parallel<8>(fn_buf.data(), na, primes, fn_mod, eff_threads);
    fib::common::reduce_limbs_mod_parallel<8>(fnm1_buf.data(), nc, primes, fnm1_mod, eff_threads);
    if (fault == "proof_residue") {
        fn_mod[0] ^= 1ULL;
    }
    auto tv1 = Clock::now();
    const double verify_ms = elapsed_ms(tv0, tv1);

    const std::string proof_line = fib::common::format_proof_item_line(
        0, fn_mod, fnm1_mod, cassini_ok, step_check_ok, tail_zero_ok, verify_ms);
    if (proof_line.size() + 1ULL > fib::common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cuda: PROOF_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << proof_line << '\n';
    out << fib::common::format_done_calc_line(1, compute_ms, verify_ms) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cuda: failed to write DONE\n";
        return 4;
    }
    return 0;
}

} // namespace fib::cuda
