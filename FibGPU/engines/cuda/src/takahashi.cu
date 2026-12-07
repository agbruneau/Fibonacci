#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <ctime>
#include <vector>

namespace fibcuda {

inline constexpr uint64_t SMALL_FIB[94] = {
    0ULL,
    1ULL,
    1ULL,
    2ULL,
    3ULL,
    5ULL,
    8ULL,
    13ULL,
    21ULL,
    34ULL,
    55ULL,
    89ULL,
    144ULL,
    233ULL,
    377ULL,
    610ULL,
    987ULL,
    1597ULL,
    2584ULL,
    4181ULL,
    6765ULL,
    10946ULL,
    17711ULL,
    28657ULL,
    46368ULL,
    75025ULL,
    121393ULL,
    196418ULL,
    317811ULL,
    514229ULL,
    832040ULL,
    1346269ULL,
    2178309ULL,
    3524578ULL,
    5702887ULL,
    9227465ULL,
    14930352ULL,
    24157817ULL,
    39088169ULL,
    63245986ULL,
    102334155ULL,
    165580141ULL,
    267914296ULL,
    433494437ULL,
    701408733ULL,
    1134903170ULL,
    1836311903ULL,
    2971215073ULL,
    4807526976ULL,
    7778742049ULL,
    12586269025ULL,
    20365011074ULL,
    32951280099ULL,
    53316291173ULL,
    86267571272ULL,
    139583862445ULL,
    225851433717ULL,
    365435296162ULL,
    591286729879ULL,
    956722026041ULL,
    1548008755920ULL,
    2504730781961ULL,
    4052739537881ULL,
    6557470319842ULL,
    10610209857723ULL,
    17167680177565ULL,
    27777890035288ULL,
    44945570212853ULL,
    72723460248141ULL,
    117669030460994ULL,
    190392490709135ULL,
    308061521170129ULL,
    498454011879264ULL,
    806515533049393ULL,
    1304969544928657ULL,
    2111485077978050ULL,
    3416454622906707ULL,
    5527939700884757ULL,
    8944394323791464ULL,
    14472334024676221ULL,
    23416728348467685ULL,
    37889062373143906ULL,
    61305790721611591ULL,
    99194853094755497ULL,
    160500643816367088ULL,
    259695496911122585ULL,
    420196140727489673ULL,
    679891637638612258ULL,
    1100087778366101931ULL,
    1779979416004714189ULL,
    2880067194370816120ULL,
    4660046610375530309ULL,
    7540113804746346429ULL,
    12200160415121876738ULL
};

uint64_t estimate_fib_bitlen(uint64_t n) {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (n <= 93ULL) {
        return u64_bitlen(SMALL_FIB[n]);
    }
    constexpr long double LOG2_PHI = 0.69424191363061730982L;
    constexpr long double HALF_LOG2_5 = 1.16096404744368117393L;
    long double bits = static_cast<long double>(n) * LOG2_PHI - HALF_LOG2_5;
    if (bits < 1.0L) {
        return 1ULL;
    }
    return static_cast<uint64_t>(bits) + 2ULL;
}

namespace {

constexpr uint64_t kHostWarmupBitLimit = 100000ULL;

void host_norm(std::vector<uint64_t>& v) {
    while (!v.empty() && v.back() == 0ULL) {
        v.pop_back();
    }
}

std::vector<uint64_t> host_add(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
    size_t n = std::max(a.size(), b.size());
    std::vector<uint64_t> r(n + 1, 0ULL);
    uint64_t carry = 0ULL;
    for (size_t i = 0; i < n; ++i) {
        uint64_t ai = (i < a.size()) ? a[i] : 0ULL;
        uint64_t bi = (i < b.size()) ? b[i] : 0ULL;
        __extension__ unsigned __int128 s = static_cast<unsigned __int128>(ai) + bi + carry;
        r[i] = static_cast<uint64_t>(s);
        carry = static_cast<uint64_t>(s >> 64);
    }
    r[n] = carry;
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_sub(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
    std::vector<uint64_t> r(a.size(), 0ULL);
    uint64_t borrow = 0ULL;
    for (size_t i = 0; i < a.size(); ++i) {
        uint64_t bi = (i < b.size()) ? b[i] : 0ULL;
        uint64_t diff = a[i] - bi - borrow;
        borrow = (a[i] < bi + borrow || (borrow && bi == UINT64_MAX)) ? 1ULL : 0ULL;
        r[i] = diff;
    }
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_add_u64(const std::vector<uint64_t>& a, uint64_t v) {
    std::vector<uint64_t> r = a;
    if (r.empty()) {
        if (v != 0ULL) {
            r.push_back(v);
        }
        return r;
    }
    __extension__ unsigned __int128 s = static_cast<unsigned __int128>(r[0]) + v;
    r[0] = static_cast<uint64_t>(s);
    uint64_t carry = static_cast<uint64_t>(s >> 64);
    for (size_t i = 1; i < r.size() && carry; ++i) {
        s = static_cast<unsigned __int128>(r[i]) + carry;
        r[i] = static_cast<uint64_t>(s);
        carry = static_cast<uint64_t>(s >> 64);
    }
    if (carry) {
        r.push_back(carry);
    }
    return r;
}

std::vector<uint64_t> host_sub_u64(const std::vector<uint64_t>& a, uint64_t v) {
    std::vector<uint64_t> r = a;
    uint64_t borrow = v;
    for (size_t i = 0; i < r.size() && borrow; ++i) {
        uint64_t prev = r[i];
        r[i] = prev - borrow;
        borrow = (prev < borrow) ? 1ULL : 0ULL;
    }
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_shl2(const std::vector<uint64_t>& a) {
    if (a.empty()) {
        return {};
    }
    std::vector<uint64_t> r(a.size() + 1, 0ULL);
    uint64_t carry = 0ULL;
    for (size_t i = 0; i < a.size(); ++i) {
        r[i] = (a[i] << 2) | carry;
        carry = a[i] >> 62;
    }
    r[a.size()] = carry;
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_sqr_schoolbook(const uint64_t* a, size_t n) {
    if (n == 0) {
        return {};
    }
    std::vector<uint64_t> r(2 * n, 0ULL);
    for (size_t i = 0; i < n; ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < n; ++j) {
            __extension__ unsigned __int128 cur =
                static_cast<unsigned __int128>(a[i]) * a[j] + r[i + j] + carry;
            r[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        r[i + n] += carry;
    }
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_mul_schoolbook(const uint64_t* a, size_t an, const uint64_t* b, size_t bn) {
    if (an == 0 || bn == 0) {
        return {};
    }
    std::vector<uint64_t> r(an + bn, 0ULL);
    for (size_t i = 0; i < an; ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < bn; ++j) {
            __extension__ unsigned __int128 cur =
                static_cast<unsigned __int128>(a[i]) * b[j] + r[i + j] + carry;
            r[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        r[i + bn] += carry;
    }
    host_norm(r);
    return r;
}

std::vector<uint64_t> host_mul_kara(const uint64_t* a, size_t an, const uint64_t* b, size_t bn) {
    if (an == 0 || bn == 0) {
        return {};
    }
    if (std::min(an, bn) <= 32) {
        return host_mul_schoolbook(a, an, b, bn);
    }
    size_t m = std::max(an, bn) / 2;
    size_t a_lo_n = std::min(an, m);
    size_t b_lo_n = std::min(bn, m);
    const uint64_t* a_hi = (an > m) ? (a + m) : nullptr;
    size_t a_hi_n = (an > m) ? (an - m) : 0;
    const uint64_t* b_hi = (bn > m) ? (b + m) : nullptr;
    size_t b_hi_n = (bn > m) ? (bn - m) : 0;

    std::vector<uint64_t> z0 = host_mul_kara(a, a_lo_n, b, b_lo_n);
    std::vector<uint64_t> z2 = host_mul_kara(a_hi, a_hi_n, b_hi, b_hi_n);

    std::vector<uint64_t> a_sum = host_add(
        std::vector<uint64_t>(a, a + a_lo_n),
        std::vector<uint64_t>(a_hi, a_hi + a_hi_n));
    std::vector<uint64_t> b_sum = host_add(
        std::vector<uint64_t>(b, b + b_lo_n),
        std::vector<uint64_t>(b_hi, b_hi + b_hi_n));
    std::vector<uint64_t> z1 = host_mul_kara(a_sum.data(), a_sum.size(), b_sum.data(), b_sum.size());
    z1 = host_sub(z1, z0);
    z1 = host_sub(z1, z2);

    std::vector<uint64_t> res(std::max({z0.size(), z1.size() + m, z2.size() + 2 * m}) + 2, 0ULL);
    for (size_t i = 0; i < z0.size(); ++i) {
        res[i] = z0[i];
    }
    auto add_shifted = [&](const std::vector<uint64_t>& src, size_t offset) {
        uint64_t carry = 0ULL;
        for (size_t i = 0; i < src.size() || carry; ++i) {
            uint64_t sv = (i < src.size()) ? src[i] : 0ULL;
            __extension__ unsigned __int128 cur = static_cast<unsigned __int128>(res[offset + i]) + sv + carry;
            res[offset + i] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
    };
    add_shifted(z1, m);
    add_shifted(z2, 2 * m);
    host_norm(res);
    return res;
}

std::vector<uint64_t> host_sqr(const std::vector<uint64_t>& a) {
    if (a.size() <= 32) {
        return host_sqr_schoolbook(a.data(), a.size());
    }
    return host_mul_kara(a.data(), a.size(), a.data(), a.size());
}

struct HostWarmupState {
    bool finished_on_host = false;
    int next_bit = -1;
    int s = 0;
    std::vector<uint64_t> a;
    std::vector<uint64_t> c;
    bool doubling_ok = false;
};

HostWarmupState takahashi_host_warmup(uint64_t n, bool inject_fault_on_last) {
    HostWarmupState st{};
    if (n <= 93ULL) {
        uint64_t fn_val = SMALL_FIB[n];
        uint64_t fnm1_val = (n == 0ULL) ? 1ULL : SMALL_FIB[n - 1ULL];
        if (fn_val != 0ULL) {
            st.a.push_back(fn_val);
        }
        if (fnm1_val != 0ULL) {
            st.c.push_back(fnm1_val);
        }
        st.finished_on_host = true;
        st.doubling_ok = !inject_fault_on_last;
        return st;
    }

    int top_bit = 63 - __builtin_clzll(n);
    uint64_t k = 1ULL;
    uint64_t fk = 1ULL;
    uint64_t fkp1 = 1ULL;
    int i = top_bit - 1;

    while (i >= 0) {
        uint64_t bit = (n >> i) & 1ULL;
        uint64_t next_idx = (k << 1) | bit;
        if (next_idx > 92ULL) {
            break;
        }
        uint64_t two_fkp1_minus_fk = (fkp1 << 1) - fk;
        uint64_t f2k = fk * two_fkp1_minus_fk;
        uint64_t f2kp1 = fk * fk + fkp1 * fkp1;
        if (bit == 0ULL) {
            fk = f2k;
            fkp1 = f2kp1;
        } else {
            fk = f2kp1;
            fkp1 = f2k + f2kp1;
        }
        k = next_idx;
        --i;
    }

    std::vector<uint64_t> a{fk};
    std::vector<uint64_t> c{fkp1 - fk};
    host_norm(c);
    int s = static_cast<int>(k & 1ULL);

    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s;

    while (i >= 0 && limbs_bitlen(a.data(), a.size()) < kHostWarmupBitLimit) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        if (i == 0) {
            last_a_mod = reduce_limbs_mod_u64(a.data(), a.size(), INTERNAL_CHECK_PRIME);
            last_c_mod = reduce_limbs_mod_u64(c.data(), c.size(), INTERNAL_CHECK_PRIME);
            last_s_in = s;
        }

        std::vector<uint64_t> sa = host_sqr(a);
        if (i == 0 && inject_fault_on_last && !sa.empty()) {
            sa[0] ^= 1ULL;
        }
        std::vector<uint64_t> sc = host_sqr(c);

        std::vector<uint64_t> f2km1 = host_add(sa, sc);
        std::vector<uint64_t> sa4 = host_shl2(sa);
        std::vector<uint64_t> diff = host_sub(sa4, sc);
        std::vector<uint64_t> f2kp1 = ((s & 1) == 0) ? host_add_u64(diff, 2ULL) : host_sub_u64(diff, 2ULL);
        std::vector<uint64_t> f2k = host_sub(f2kp1, f2km1);

        if (bit_i == 0) {
            a = std::move(f2k);
            c = std::move(f2km1);
            s = 0;
        } else {
            a = std::move(f2kp1);
            c = std::move(f2k);
            s = 1;
        }
        --i;
    }

    st.a = std::move(a);
    st.c = std::move(c);
    st.s = s;
    st.next_bit = i;
    if (i < 0) {
        st.finished_on_host = true;
        uint64_t fn_mod_pint = reduce_limbs_mod_u64(st.a.data(), st.a.size(), INTERNAL_CHECK_PRIME);
        uint64_t fnm1_mod_pint = reduce_limbs_mod_u64(st.c.data(), st.c.size(), INTERNAL_CHECK_PRIME);
        st.doubling_ok = verify_last_doubling_step(
            last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);
    }
    return st;
}

} // namespace

CufftComputeResult run_takahashi_cufft(uint64_t n, bool allow_slow_fp64) {
    CufftComputeResult res{};

    // Mandatory FP64 device guard before any cudaMalloc (PRD 3.3).
    if (check_cufft_device_preflight(allow_slow_fp64) != 0) {
        res.exit_code = 4;
        return res;
    }

    HostWarmupState st = takahashi_host_warmup(n, false);
    if (st.finished_on_host) {
        res.fn = std::move(st.a);
        res.fnm1 = std::move(st.c);
        res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());
        res.max_roe = 0.0;
        res.doubling_ok = st.doubling_ok;
        res.exit_code = st.doubling_ok ? 0 : 3;
        return res;
    }

    int gpu_rc = cufft_run_gpu_takahashi(n, st.next_bit, st.s, st.a, st.c, res);
    if (gpu_rc != 0) {
        res.exit_code = gpu_rc;
    }
    return res;
}

NttComputeResult run_takahashi_ntt_ex(uint64_t n, bool inject_fault) {
    NttComputeResult res{};

    if (check_ntt_device_preflight() != 0) {
        res.exit_code = 4;
        return res;
    }

    HostWarmupState st = takahashi_host_warmup(n, inject_fault);
    if (st.finished_on_host) {
        res.fn = std::move(st.a);
        res.fnm1 = std::move(st.c);
        res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());
        res.doubling_ok = st.doubling_ok;
        res.exit_code = st.doubling_ok ? 0 : 3;
        return res;
    }

    int gpu_rc = ntt_run_gpu_takahashi(n, st.next_bit, st.s, st.a, st.c, inject_fault, res);
    if (gpu_rc != 0) {
        res.exit_code = gpu_rc;
    }
    return res;
}

NttComputeResult run_takahashi_ntt(uint64_t n) {
    return run_takahashi_ntt_ex(n, false);
}

NttComputeResult run_takahashi_host_only_for_test(uint64_t n, bool inject_fault) {
    NttComputeResult res{};
    HostWarmupState st = takahashi_host_warmup(n, inject_fault);
    if (!st.finished_on_host) {
        res.exit_code = 4;
        return res;
    }
    res.fn = std::move(st.a);
    res.fnm1 = std::move(st.c);
    res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());
    res.doubling_ok = st.doubling_ok;
    res.exit_code = st.doubling_ok ? 0 : 3;
    return res;
}

int run_takahashi_ntt_streaming(uint64_t n,
                                const char* export_bin,
                                bool use_zstd,
                                bool inject_fault,
                                const struct timespec& t_start) {
    if (check_ntt_device_preflight() != 0) {
        return 4;
    }

    auto tak_elapsed_ms = [](const struct timespec& t0, const struct timespec& t1) -> double {
        double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
        double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
        double d = sec + nsec;
        return (d < 0.0) ? 0.0 : d;
    };

    HostWarmupState st = takahashi_host_warmup(n, inject_fault);
    if (st.finished_on_host) {
        uint64_t bitlen = limbs_bitlen(st.a.data(), st.a.size());
        struct timespec t_compute_end{};
        clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
        double compute_ms = tak_elapsed_ms(t_start, t_compute_end);

        char sha_hex[65];
        if (!compute_fibc_sha256(n, bitlen, st.a.data(), st.a.size(), sha_hex)) {
            std::fprintf(stderr, "fib_cuda: failed to hash FIBC v1 stream\n");
            return 4;
        }
        char top18[19];
        if (!compute_top18(st.a.data(), st.a.size(), bitlen, top18)) {
            std::fprintf(stderr, "fib_cuda: failed to compute top18_digits\n");
            return 4;
        }
        char mod18[19];
        compute_mod10e18(st.a.data(), st.a.size(), mod18);

        if (!emit_commit(stdout, "cuda-ntt", n, bitlen,
                         static_cast<uint64_t>(st.a.size()),
                         sha_hex, top18, mod18, compute_ms, 0.0, false)) {
            std::fprintf(stderr, "fib_cuda: failed to write COMMIT\n");
            return 4;
        }

        char challenge_line[PROTOCOL_MAX_LINE + 1];
        size_t challenge_len = 0;
        if (!read_bounded_line(stdin, challenge_line, sizeof(challenge_line), &challenge_len)) {
            std::fprintf(stderr, "fib_cuda: missing or oversized CHALLENGE line\n");
            return 2;
        }
        uint64_t primes[8];
        if (!parse_challenge_line(challenge_line, challenge_len, primes)) {
            std::fprintf(stderr, "fib_cuda: invalid or composite CHALLENGE primes\n");
            return 2;
        }

        struct timespec t_verify_start{}, t_verify_end{};
        clock_gettime(CLOCK_MONOTONIC, &t_verify_start);
        uint64_t fn_mod_p[8];
        uint64_t fnm1_mod_p[8];
        for (int i = 0; i < 8; ++i) {
            fn_mod_p[i] = reduce_limbs_mod_u64(st.a.data(), st.a.size(), primes[i]);
            fnm1_mod_p[i] = reduce_limbs_mod_u64(st.c.data(), st.c.size(), primes[i]);
        }
        bool cassini_ok = check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);
        clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
        double verify_ms = tak_elapsed_ms(t_verify_start, t_verify_end);

        if (!emit_proof(stdout, fn_mod_p, fnm1_mod_p, cassini_ok, st.doubling_ok, verify_ms)) {
            std::fprintf(stderr, "fib_cuda: failed to write PROOF\n");
            return 4;
        }
        if (!cassini_ok || !st.doubling_ok) {
            std::fprintf(stderr, "fib_cuda: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                         cassini_ok ? 1 : 0, st.doubling_ok ? 1 : 0);
            return 3;
        }
        if (export_bin != nullptr) {
            if (!write_fibc_file(export_bin, n, bitlen, st.a.data(), st.a.size(), use_zstd)) {
                std::fprintf(stderr, "fib_cuda: failed to write FIBC export %s\n", export_bin);
                return 4;
            }
        }
        return 0;
    }

    return ntt_run_gpu_takahashi_streaming(
        n, st.next_bit, st.s, st.a, st.c, inject_fault, export_bin, use_zstd, t_start);
}

} // namespace fibcuda
