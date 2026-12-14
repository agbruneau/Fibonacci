#include "cpu_ops.hpp"

#include "carry_2pass.hpp"
#include "dag_executor.hpp"
#include "fibc_io.hpp"
#include "mul_sub.hpp"
#include "ntt_cpu_3p64.hpp"
#include "odirect_spill.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "protocol_jsonl.hpp"

#include <algorithm>
#include <array>
#include <bit>
#include <chrono>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <sstream>
#include <string>
#include <vector>

namespace fib::cpu {

namespace {

using Clock = std::chrono::steady_clock;

constexpr size_t kC2NttMinLimbs = 8192ULL;
constexpr uint64_t kSpillStepMinLimbs = 64000000ULL;
constexpr uint64_t kMinRamModeBytes = 33ULL * 1024ULL * 1024ULL * 1024ULL;

[[nodiscard]] double elapsed_ms(Clock::time_point t0, Clock::time_point t1) noexcept {
    return std::chrono::duration<double, std::milli>(t1 - t0).count();
}

[[nodiscard]] std::string read_fault_env() {
    const char* f = std::getenv("FIBCPUGPU_TEST_FAULT");
    return (f != nullptr) ? std::string(f) : std::string{};
}

[[nodiscard]] uint64_t probe_linux_mem_available_cpu() {
#ifdef _WIN32
    return 0ULL;
#else
    std::ifstream f("/proc/meminfo");
    if (!f.good()) {
        return 0ULL;
    }
    std::string line;
    uint64_t avail_kib = 0ULL;
    while (std::getline(f, line)) {
        if (line.rfind("MemAvailable:", 0) == 0) {
            std::istringstream iss(line.substr(13));
            if (iss >> avail_kib) {
                return avail_kib * 1024ULL;
            }
        }
    }
    return 0ULL;
#endif
}

template <int Idx>
void pack_limbs_u64_mod(const uint64_t* __restrict a, size_t na, uint64_t* __restrict dst,
                        size_t n_ntt, size_t num_threads) {
    using Ops = common::detail::PrimeOps<Idx>;
    constexpr uint64_t P = Ops::P;
    const size_t copy_n = std::min(na, n_ntt);
    if (num_threads > 1ULL && copy_n >= 8192ULL) {
        common::parallel_steal(copy_n, 2048ULL, num_threads, [&](size_t lo, size_t hi) {
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t v = a[i];
                dst[i] = (v >= P) ? (v - P) : v;
            }
        });
    } else {
        for (size_t i = 0ULL; i < copy_n; ++i) {
            const uint64_t v = a[i];
            dst[i] = (v >= P) ? (v - P) : v;
        }
    }
    if (copy_n < n_ntt) {
        std::memset(dst + copy_n, 0, (n_ntt - copy_n) * sizeof(uint64_t));
    }
}

template <int Idx>
void convolve_sqr_64_prime(const uint64_t* a, size_t na, size_t n_ntt, size_t num_threads,
                           std::vector<uint64_t>& out, std::vector<uint64_t>& tmp) {
    out.resize(n_ntt);
    pack_limbs_u64_mod<Idx>(a, na, out.data(), n_ntt, num_threads);
    common::detail::ntt_forward_4step<Idx>(out.data(), n_ntt, num_threads, tmp);
    common::detail::pointwise_sqr_internal<Idx>(out.data(), out.data(), n_ntt, num_threads);
    common::detail::ntt_inverse_4step<Idx>(out.data(), n_ntt, num_threads, tmp);
}

// Base-2^64 3x64b CPU RNS-NTT squaring using `parallel_steal` and 2-pass base-2^64 Garner.
size_t sqr_c2_ntt64(const uint64_t* a, size_t na, common::Aligned4KBuffer<uint64_t>& out_buf,
                    size_t num_threads, std::vector<uint64_t>& tmp_scratch) {
    na = common::trim_limbs(a, na);
    if (na == 0ULL) {
        out_buf.reset();
        return 0ULL;
    }
    const size_t coeff_len = 2ULL * na;
    const size_t n_ntt = std::bit_ceil(coeff_len);

    std::vector<uint64_t> r1;
    std::vector<uint64_t> r2;
    std::vector<uint64_t> r3;
    convolve_sqr_64_prime<0>(a, na, n_ntt, num_threads, r1, tmp_scratch);
    convolve_sqr_64_prime<1>(a, na, n_ntt, num_threads, r2, tmp_scratch);
    convolve_sqr_64_prime<2>(a, na, n_ntt, num_threads, r3, tmp_scratch);
    std::vector<uint64_t>().swap(tmp_scratch);

    out_buf.allocate(coeff_len, false);
    common::garner_carry_2pass_64to64(r1.data(), r2.data(), r3.data(), coeff_len, out_buf.data(),
                                      coeff_len, num_threads);

    std::vector<uint64_t>().swap(r1);
    std::vector<uint64_t>().swap(r2);
    std::vector<uint64_t>().swap(r3);

    return common::trim_limbs(out_buf.data(), coeff_len);
}

struct AddSubSpanC2 {
    size_t lo = 0ULL;
    size_t hi = 0ULL;
    uint64_t c_add = 0ULL;
    int64_t c_sub = 0LL;
};

void takahashi_combine_c2_inplace(common::Aligned4KBuffer<uint64_t>& a2_buf, size_t na2,
                                  common::Aligned4KBuffer<uint64_t>& c2_buf, size_t nc2,
                                  bool bit_is_one, bool k_is_odd, size_t num_threads,
                                  common::Aligned4KBuffer<uint64_t>& out_lo, size_t& out_lo_len,
                                  common::Aligned4KBuffer<uint64_t>& out_hi, size_t& out_hi_len) {
    using i128 = __int128_t;
    using u128 = unsigned __int128;
    const size_t n = std::max(na2, nc2);
    const size_t cap = n + 2ULL;

    if (a2_buf.size() < cap) {
        common::Aligned4KBuffer<uint64_t> grown(cap, false);
        if (na2 > 0ULL) {
            std::memcpy(grown.data(), a2_buf.data(), na2 * sizeof(uint64_t));
        }
        a2_buf = std::move(grown);
    }
    if (c2_buf.size() < cap) {
        common::Aligned4KBuffer<uint64_t> grown(cap, false);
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
    std::vector<AddSubSpanC2> spans(num_subs);

    uint64_t* a2p = a2_buf.data();
    uint64_t* c2p = c2_buf.data();

    common::parallel_steal(num_subs, 1ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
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
            spans[s] = AddSubSpanC2{lo, hi, static_cast<uint64_t>(carry_add),
                                    static_cast<int64_t>(carry_sub)};
        }
    });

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

    const size_t len_sum = common::trim_limbs(c2p, cap);
    const size_t len_lin = common::trim_limbs(a2p, cap);
    if (bit_is_one) {
        out_lo = std::move(c2_buf);
        out_lo_len = len_sum;
        out_hi = std::move(a2_buf);
        out_hi_len = len_lin;
    } else {
        out_lo = std::move(a2_buf);
        out_lo_len = len_lin;
        out_hi = std::move(c2_buf);
        out_hi_len = len_sum;
    }
}

struct C2State {
    common::Aligned4KBuffer<uint64_t> fn_buf;
    common::Aligned4KBuffer<uint64_t> fnm1_buf;
    size_t na = 0ULL;
    size_t nc = 0ULL;
    uint64_t bitlen = 0ULL;
    std::string step_op = "UINT64_PREFIX";
    bool cassini_ok = false;
    bool step_check_ok = false;
    bool tail_zero_ok = false;
};

[[nodiscard]] bool compute_c2_core(uint64_t n, size_t eff_threads, bool use_spill,
                                   const std::string& spill_dir, size_t toom3_limbs,
                                   size_t ntt_limbs, C2State& out, std::string& err_msg) {
    if (n <= 93ULL) {
        common::FibCalcResult sm = common::compute_fibonacci_takahashi(n, 1ULL);
        out.na = sm.fn.size();
        out.nc = sm.fnm1.size();
        out.fn_buf.allocate(out.na, false);
        out.fnm1_buf.allocate(out.nc, false);
        if (out.na > 0ULL) {
            std::memcpy(out.fn_buf.data(), sm.fn.data(), out.na * sizeof(uint64_t));
        }
        if (out.nc > 0ULL) {
            std::memcpy(out.fnm1_buf.data(), sm.fnm1.data(), out.nc * sizeof(uint64_t));
        }
        out.bitlen = sm.bitlen;
        out.step_op = sm.step_op;
        out.cassini_ok = sm.cassini_ok;
        out.step_check_ok = sm.step_check_ok;
        out.tail_zero_ok = sm.tail_zero_ok;
        return true;
    }

    const common::PrefixSplit ps = common::advance_uint64_prefix_split(n);
    const common::U64FibPair init_pair = common::fib_pair_u64_strict(ps.prefix);

    common::BumpArena small_arena(common::recommended_arena_words(kC2NttMinLimbs + 256ULL));
    common::Aligned4KBuffer<uint64_t> a_buf(kC2NttMinLimbs + 16ULL, false);
    common::Aligned4KBuffer<uint64_t> c_buf(kC2NttMinLimbs + 16ULL, false);
    a_buf[0] = init_pair.fk;
    c_buf[0] = init_pair.fk1;
    size_t na = (init_pair.fk == 0ULL) ? 0ULL : 1ULL;
    size_t nc = (init_pair.fk1 == 0ULL) ? 0ULL : 1ULL;
    uint64_t k_cur = ps.prefix;

    constexpr uint64_t kPInt = (1ULL << 61U) - 1ULL;
    bool last_bit = false;
    uint64_t r_a2_pint = 0ULL;
    uint64_t r_c2_pint = 0ULL;
    bool have_last_sq = false;
    std::vector<uint64_t> tmp_scratch;

    for (uint32_t s = ps.remaining_bits; s > 0U; --s) {
        const uint32_t bit_idx = s - 1U;
        const bool bit = ((n >> bit_idx) & 1ULL) != 0ULL;
        const bool k_is_odd = (k_cur & 1ULL) != 0ULL;
        const bool is_final = (s == 1U);
        last_bit = bit;
        out.step_op = bit ? "DOUBLE_ADD1(2k+1)" : "DOUBLE(2k)";

        const size_t max_len = std::max(na, nc);
        const size_t ntt_base = (ntt_limbs >= 16ULL) ? ntt_limbs : kC2NttMinLimbs;
        const size_t ntt_thresh = (eff_threads > 1ULL) ? ntt_base : std::max<size_t>(ntt_base, 32768ULL);
        common::Aligned4KBuffer<uint64_t> a2_buf;
        common::Aligned4KBuffer<uint64_t> c2_buf;
        size_t na2 = 0ULL;
        size_t nc2 = 0ULL;

        if (max_len < ntt_thresh) {
            const size_t sq_cap = 2ULL * std::max<size_t>(max_len, 4ULL) + 8ULL;
            a2_buf.allocate(sq_cap, false);
            c2_buf.allocate(sq_cap, false);
            na2 = common::sqr_dispatch(a_buf.data(), na, a2_buf.data(), small_arena, eff_threads,
                                       nullptr, nullptr, toom3_limbs);
            nc2 = common::sqr_dispatch(c_buf.data(), nc, c2_buf.data(), small_arena, eff_threads,
                                       nullptr, nullptr, toom3_limbs);
            if (is_final) {
                std::array<uint64_t, 1> m{kPInt}, ra{}, rc{};
                common::reduce_limbs_mod_parallel<1>(a2_buf.data(), na2, m, ra, eff_threads);
                common::reduce_limbs_mod_parallel<1>(c2_buf.data(), nc2, m, rc, eff_threads);
                r_a2_pint = ra[0];
                r_c2_pint = rc[0];
                have_last_sq = true;
            }
            a_buf.reset();
            c_buf.reset();
            takahashi_combine_c2_inplace(a2_buf, na2, c2_buf, nc2, bit, k_is_odd, eff_threads,
                                         a_buf, na, c_buf, nc);
        } else {
#ifndef _WIN32
            if (use_spill && max_len >= kSpillStepMinLimbs) {
                common::ODirectSpillFile spill_c;
                std::string io_err;
                const uint64_t c_bytes = static_cast<uint64_t>(nc) * sizeof(uint64_t);
                if (!spill_c.create_and_preallocate(spill_dir, "c2c", c_bytes, io_err)) {
                    err_msg = "C2 spill preallocate failed: " + io_err;
                    return false;
                }
                if (c_bytes > 0ULL && !spill_c.write_range(0ULL, c_buf.data(), c_bytes, io_err)) {
                    err_msg = "C2 spill write failed: " + io_err;
                    return false;
                }
                c_buf.reset();
                na2 = sqr_c2_ntt64(a_buf.data(), na, a2_buf, eff_threads, tmp_scratch);
                a_buf.reset();
                c_buf.allocate(nc, false);
                if (c_bytes > 0ULL && !spill_c.read_range(0ULL, c_buf.data(), c_bytes, io_err)) {
                    err_msg = "C2 spill read failed: " + io_err;
                    return false;
                }
                spill_c.unlink_and_close();
                nc2 = sqr_c2_ntt64(c_buf.data(), nc, c2_buf, eff_threads, tmp_scratch);
                c_buf.reset();
            } else
#else
            if (use_spill) {
                err_msg = "O_DIRECT spill is unsupported on native Windows";
                return false;
            }
            (void)spill_dir;
#endif
            {
                na2 = sqr_c2_ntt64(a_buf.data(), na, a2_buf, eff_threads, tmp_scratch);
                a_buf.reset();
                nc2 = sqr_c2_ntt64(c_buf.data(), nc, c2_buf, eff_threads, tmp_scratch);
                c_buf.reset();
            }
            if (is_final) {
                std::array<uint64_t, 1> m{kPInt}, ra{}, rc{};
                common::reduce_limbs_mod_parallel<1>(a2_buf.data(), na2, m, ra, eff_threads);
                common::reduce_limbs_mod_parallel<1>(c2_buf.data(), nc2, m, rc, eff_threads);
                r_a2_pint = ra[0];
                r_c2_pint = rc[0];
                have_last_sq = true;
            }
            takahashi_combine_c2_inplace(a2_buf, na2, c2_buf, nc2, bit, k_is_odd, eff_threads,
                                         a_buf, na, c_buf, nc);
        }
        k_cur = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
    }

    const size_t n_fnm1 = common::sub_limbs(c_buf.data(), nc, a_buf.data(), na, c_buf.data());
    out.fn_buf = std::move(a_buf);
    out.na = na;
    out.fnm1_buf = std::move(c_buf);
    out.nc = n_fnm1;
    out.bitlen = common::limbs_bitlen(out.fn_buf.data(), out.na);

    const bool top_ok = (out.na == 0ULL && n == 0ULL) ||
                        (out.na > 0ULL && out.fn_buf[out.na - 1ULL] != 0ULL);
    out.tail_zero_ok = top_ok;

    std::array<uint64_t, 1> m_int{kPInt}, rf{}, rfm1{};
    common::reduce_limbs_mod_parallel<1>(out.fn_buf.data(), out.na, m_int, rf, eff_threads);
    common::reduce_limbs_mod_parallel<1>(out.fnm1_buf.data(), out.nc, m_int, rfm1, eff_threads);
    const uint64_t r_fn = rf[0];
    const uint64_t r_fnm1 = rfm1[0];
    uint64_t r_fnp1 = r_fn + r_fnm1;
    if (r_fnp1 >= kPInt) {
        r_fnp1 -= kPInt;
    }
    const uint64_t fn_sq = static_cast<uint64_t>((static_cast<unsigned __int128>(r_fn) * r_fn) % kPInt);
    const uint64_t prod =
        static_cast<uint64_t>((static_cast<unsigned __int128>(r_fnp1) * r_fnm1) % kPInt);
    const uint64_t cassini_lhs =
        (fn_sq >= prod) ? (fn_sq - prod) : (kPInt - (prod - fn_sq));
    const uint64_t want_cassini = ((n & 1ULL) == 0ULL) ? (kPInt - 1ULL) : 1ULL;
    out.cassini_ok = (cassini_lhs == want_cassini);
    out.step_check_ok = out.cassini_ok;
    if (have_last_sq) {
        const uint64_t r_f2kp1 = (r_a2_pint + r_c2_pint) % kPInt;
        const uint64_t want_f2kp1 = last_bit ? r_fn : r_fnp1;
        out.step_check_ok = out.cassini_ok && (r_f2kp1 == want_f2kp1);
    }
    return true;
}

} // namespace

common::FibCalcResult compute_fibonacci_c2_ntt(uint64_t n, size_t num_threads) {
    C2State st;
    std::string err;
    const size_t eff = (num_threads == 0ULL) ? common::StealPool::default_hw_threads() : num_threads;
    if (!compute_c2_core(n, eff, false, "", 384ULL, kC2NttMinLimbs, st, err)) {
        throw std::runtime_error(err);
    }
    common::FibCalcResult res;
    if (st.na > 0ULL) {
        res.fn.assign(st.fn_buf.data(), st.fn_buf.data() + st.na);
    }
    if (st.nc > 0ULL) {
        res.fnm1.assign(st.fnm1_buf.data(), st.fnm1_buf.data() + st.nc);
    }
    res.bitlen = st.bitlen;
    res.step_op = st.step_op;
    res.cassini_ok = st.cassini_ok;
    res.step_check_ok = st.step_check_ok;
    res.tail_zero_ok = st.tail_zero_ok;
    return res;
}

int run_calc_c2_worker(const CalcJob& job, std::istream& in, std::ostream& out, std::ostream& err) {
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cpu: invalid precision " << job.precision << "\n";
        return 2;
    }
    if (job.format != "none" && job.format != "bin" && job.format != "sci") {
        err << "fibcpugpu-cpu: invalid format " << job.format << "\n";
        return 2;
    }
    if (!job.spill_mode.empty() && job.spill_mode != "auto" && job.spill_mode != "off" &&
        job.spill_mode != "on") {
        err << "fibcpugpu-cpu: invalid spill mode " << job.spill_mode << "\n";
        return 2;
    }

    const size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    const std::string spill_dir = job.spill_dir.empty() ? "/tmp" : job.spill_dir;
    bool use_spill = false;
    if (job.spill_mode == "on") {
        use_spill = true;
    } else if (job.spill_mode == "auto") {
        const uint64_t avail = probe_linux_mem_available_cpu();
        use_spill = (avail > 0ULL && avail < kMinRamModeBytes);
    }
#ifdef _WIN32
    use_spill = false;
#else
    if (use_spill) {
        std::string dir_err;
        if (!common::ODirectSpillFile::check_spill_directory(spill_dir, 4096ULL, nullptr,
                                                            dir_err)) {
            err << "fibcpugpu-cpu: " << dir_err << "\n";
            return 4;
        }
    }
#endif

    const std::string fault = read_fault_env();

    out << common::format_init_calc_line("cpu-c2", job.n) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write INIT\n";
        return 4;
    }

    auto t0 = Clock::now();
    C2State st;
    std::string core_err;
    if (!compute_c2_core(job.n, eff_threads, use_spill, spill_dir, job.toom3_limbs,
                         job.ntt_limbs, st, core_err)) {
        err << "fibcpugpu-cpu: " << core_err << "\n";
        return 4;
    }
    auto t1 = Clock::now();
    const double compute_ms = elapsed_ms(t0, t1);

    if (!st.tail_zero_ok || fault == "top_limb") {
        err << "fibcpugpu-cpu: verification failed: top_limb/tail_zero check failed\n";
        return 3;
    }

    const std::string sha256_hex =
        common::sha256_fibc_frame_hex(job.n, st.fn_buf.data(), st.na, st.bitlen);
    const std::string sci =
        common::format_scientific_limbs(st.fn_buf.data(), st.na, st.bitlen, job.precision);

    if (job.format == "bin" && !job.out_path.empty()) {
        common::DirectFileWriter writer;
        if (!writer.open(job.out_path, /*excl=*/false, /*allow_direct=*/true)) {
            err << "fibcpugpu-cpu: failed to open output file " << job.out_path << "\n";
            return 4;
        }
        uint8_t hdr[common::kFibcHeaderSize];
        common::encode_fibc_header(hdr, job.n, st.bitlen);
        bool write_ok = writer.write_all(hdr, sizeof(hdr));
        if (write_ok && st.na > 0ULL) {
            write_ok = writer.write_all(st.fn_buf.data(), st.na * sizeof(uint64_t));
        }
        if (!write_ok || !writer.finish_and_close()) {
            writer.close_abort();
            err << "fibcpugpu-cpu: failed to write FIBC output\n";
            return 4;
        }
    }

    const uint64_t commit_bl = (fault == "commit_bitlen") ? (st.bitlen + 1ULL) : st.bitlen;
    const std::string commit_line = common::format_commit_item_line(
        0, job.n, commit_bl, static_cast<uint64_t>(st.na), st.step_op, sha256_hex, sci,
        compute_ms);
    if (commit_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: COMMIT_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << commit_line << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write COMMIT_ITEM\n";
        return 4;
    }

    std::string challenge_line;
    if (!std::getline(in, challenge_line)) {
        err << "fibcpugpu-cpu: unexpected EOF waiting for CHALLENGE_ITEM\n";
        return 3;
    }
    if (!challenge_line.empty() && challenge_line.back() == '\r') {
        challenge_line.pop_back();
    }
    std::array<uint64_t, 8> primes{};
    if (!common::parse_challenge_item_line(challenge_line, 0, primes)) {
        err << "fibcpugpu-cpu: invalid or non-prime CHALLENGE_ITEM\n";
        return 2;
    }

    auto tv0 = Clock::now();
    std::array<uint64_t, 8> fn_mod{};
    std::array<uint64_t, 8> fnm1_mod{};
    common::reduce_limbs_mod_parallel<8>(st.fn_buf.data(), st.na, primes, fn_mod, eff_threads);
    common::reduce_limbs_mod_parallel<8>(st.fnm1_buf.data(), st.nc, primes, fnm1_mod, eff_threads);
    if (fault == "proof_residue") {
        fn_mod[0] ^= 1ULL;
    }
    auto tv1 = Clock::now();
    const double verify_ms = elapsed_ms(tv0, tv1);

    const bool tail_ok = st.tail_zero_ok && (fault != "tail_zero_flag");
    const std::string proof_line = common::format_proof_item_line(
        0, fn_mod, fnm1_mod, st.cassini_ok, st.step_check_ok, tail_ok, verify_ms);
    if (proof_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: PROOF_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << proof_line << '\n';
    out << common::format_done_calc_line(1, compute_ms, verify_ms) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write DONE\n";
        return 4;
    }
    return 0;
}

int run_cpu_dag_list_worker(const DagListJob& job, std::istream& in, std::ostream& out, std::ostream& err) {
    common::CpuDagBackend backend(job.threads, job.toom3_limbs, job.ntt_limbs);
    common::DagListRunOptions opts;
    opts.plan_path = job.plan_path;
    opts.out_path = job.out_path;
    opts.ipc_out_path = job.ipc_out_path;
    opts.format = job.format;
    opts.precision = job.precision;
    opts.num_threads = job.threads;
    return common::run_dag_list_worker(backend, opts, in, out, err);
}

} // namespace fib::cpu
