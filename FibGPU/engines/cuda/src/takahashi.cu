#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <unistd.h>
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
    constexpr long double LOG2_PHI = 0.694241913630617301739L;
    constexpr long double HALF_LOG2_5 = 1.160964047443681173935L;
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

size_t host_norm_len(const uint64_t* a, size_t n) {
    while (n > 0u && a[n - 1u] == 0ULL) {
        --n;
    }
    return n;
}

int host_cmp_raw(const uint64_t* a, size_t an, const uint64_t* b, size_t bn) {
    an = host_norm_len(a, an);
    bn = host_norm_len(b, bn);
    if (an != bn) {
        return (an < bn) ? -1 : 1;
    }
    for (size_t i = an; i > 0u; --i) {
        if (a[i - 1u] != b[i - 1u]) {
            return (a[i - 1u] < b[i - 1u]) ? -1 : 1;
        }
    }
    return 0;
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

// Symmetric schoolbook squaring writing exact 2*n limbs into out[0..2*n-1] (0 allocations).
void host_sqr_schoolbook_into(const uint64_t* a, size_t n, uint64_t* out) {
    std::memset(out, 0, 2u * n * sizeof(uint64_t));
    if (n == 0u) {
        return;
    }
    // 1. Off-diagonal cross terms a[i] * a[j] for i < j.
    for (size_t i = 0u; i < n; ++i) {
        uint64_t ai = a[i];
        if (ai == 0ULL) {
            continue;
        }
        uint64_t carry = 0ULL;
        for (size_t j = i + 1u; j < n; ++j) {
            __extension__ unsigned __int128 cur =
                static_cast<unsigned __int128>(ai) * a[j] + out[i + j] + carry;
            out[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        out[i + n] += carry;
    }
    // 2. Double off-diagonal terms (shift left by 1) and add diagonal a[i]^2.
    uint64_t sh_carry = 0ULL;
    for (size_t k = 0u; k < 2u * n; ++k) {
        uint64_t v = out[k];
        out[k] = (v << 1) | sh_carry;
        sh_carry = v >> 63;
    }
    uint64_t diag_carry = 0ULL;
    for (size_t i = 0u; i < n; ++i) {
        __extension__ unsigned __int128 sq = static_cast<unsigned __int128>(a[i]) * a[i];
        __extension__ unsigned __int128 s0 = static_cast<unsigned __int128>(out[2u * i]) +
                                             static_cast<uint64_t>(sq) + diag_carry;
        out[2u * i] = static_cast<uint64_t>(s0);
        __extension__ unsigned __int128 s1 = static_cast<unsigned __int128>(out[2u * i + 1u]) +
                                             static_cast<uint64_t>(sq >> 64) +
                                             static_cast<uint64_t>(s0 >> 64);
        out[2u * i + 1u] = static_cast<uint64_t>(s1);
        diag_carry = static_cast<uint64_t>(s1 >> 64);
    }
}

// Flat-scratch symmetric Karatsuba squaring:
// (a_lo + a_hi * B)^2 = z0 + (z0 + z2 - |a_hi - a_lo|^2) * B + z2 * B^2.
// Zero heap allocations inside recursion!
size_t host_sqr_kara_scratch_need(size_t n) {
    if (n <= 32u) {
        return 0u;
    }
    size_t lo_n = n / 2u;
    size_t hi_n = n - lo_n;
    size_t local = hi_n + 2u * hi_n + (2u * hi_n + 2u);
    return local + host_sqr_kara_scratch_need(hi_n);
}

void host_sqr_kara_into(const uint64_t* a, size_t n, uint64_t* out, uint64_t* scratch) {
    if (n == 0u) {
        return;
    }
    if (n <= 32u) {
        host_sqr_schoolbook_into(a, n, out);
        return;
    }

    const size_t lo_n = n / 2u;
    const size_t hi_n = n - lo_n; // hi_n in {lo_n, lo_n + 1}
    const uint64_t* a_lo = a;
    const uint64_t* a_hi = a + lo_n;

    uint64_t* d_buf = scratch;                       // hi_n limbs
    uint64_t* zd_buf = d_buf + hi_n;                 // 2 * hi_n limbs
    uint64_t* mid_buf = zd_buf + 2u * hi_n;          // 2 * hi_n + 2 limbs
    uint64_t* rec_scratch = mid_buf + 2u * hi_n + 2u;

    // z0 -> out[0 .. 2*lo_n - 1], z2 -> out[2*lo_n .. 2*n - 1].
    host_sqr_kara_into(a_lo, lo_n, out, rec_scratch);
    host_sqr_kara_into(a_hi, hi_n, out + 2u * lo_n, rec_scratch);

    // d = |a_hi - a_lo| (at most hi_n limbs, zero carry overflow).
    const uint64_t* big = a_hi;
    size_t big_n = hi_n;
    const uint64_t* sml = a_lo;
    size_t sml_n = lo_n;
    if (host_cmp_raw(a_hi, hi_n, a_lo, lo_n) < 0) {
        big = a_lo;
        big_n = lo_n;
        sml = a_hi;
        sml_n = hi_n;
    }
    uint64_t borrow = 0ULL;
    for (size_t i = 0u; i < hi_n; ++i) {
        uint64_t bv = (i < big_n) ? big[i] : 0ULL;
        uint64_t sv = (i < sml_n) ? sml[i] : 0ULL;
        uint64_t diff = bv - sv - borrow;
        borrow = (bv < sv + borrow || (borrow && sv == UINT64_MAX)) ? 1ULL : 0ULL;
        d_buf[i] = diff;
    }
    size_t d_len = host_norm_len(d_buf, hi_n);

    // zd = d^2 in zd_buf[0 .. 2*hi_n - 1].
    std::memset(zd_buf, 0, 2u * hi_n * sizeof(uint64_t));
    if (d_len > 0u) {
        host_sqr_kara_into(d_buf, d_len, zd_buf, rec_scratch);
    }

    // mid = z0 + z2 - zd (guaranteed >= 0 because z0 + z2 - (a_hi - a_lo)^2 = 2 * a_lo * a_hi).
    const size_t z0_n = 2u * lo_n;
    const size_t z2_n = 2u * hi_n;
    const size_t mid_n = z2_n + 1u;
    uint64_t carry = 0ULL;
    for (size_t i = 0u; i < mid_n; ++i) {
        uint64_t v0 = (i < z0_n) ? out[i] : 0ULL;
        uint64_t v2 = (i < z2_n) ? out[2u * lo_n + i] : 0ULL;
        __extension__ unsigned __int128 s = static_cast<unsigned __int128>(v0) + v2 + carry;
        mid_buf[i] = static_cast<uint64_t>(s);
        carry = static_cast<uint64_t>(s >> 64);
    }
    borrow = 0ULL;
    for (size_t i = 0u; i < mid_n; ++i) {
        uint64_t zv = (i < 2u * hi_n) ? zd_buf[i] : 0ULL;
        uint64_t cur = mid_buf[i];
        uint64_t diff = cur - zv - borrow;
        borrow = (cur < zv + borrow || (borrow && zv == UINT64_MAX)) ? 1ULL : 0ULL;
        mid_buf[i] = diff;
    }

    // out += mid * B^lo_n.
    size_t mid_eff = host_norm_len(mid_buf, mid_n);
    carry = 0ULL;
    for (size_t i = 0u; (i < mid_eff || carry != 0ULL) && (lo_n + i) < 2u * n; ++i) {
        uint64_t mv = (i < mid_eff) ? mid_buf[i] : 0ULL;
        __extension__ unsigned __int128 cur =
            static_cast<unsigned __int128>(out[lo_n + i]) + mv + carry;
        out[lo_n + i] = static_cast<uint64_t>(cur);
        carry = static_cast<uint64_t>(cur >> 64);
    }
}

std::vector<uint64_t> host_sqr_ws(const std::vector<uint64_t>& a, std::vector<uint64_t>& scratch) {
    if (a.empty()) {
        return {};
    }
    size_t need = host_sqr_kara_scratch_need(a.size());
    if (scratch.size() < need) {
        scratch.resize(need);
    }
    std::vector<uint64_t> out(2u * a.size(), 0ULL);
    host_sqr_kara_into(a.data(), a.size(), out.data(), scratch.data());
    host_norm(out);
    return out;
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
    std::vector<uint64_t> kara_scratch;

    while (i >= 0 && limbs_bitlen(a.data(), a.size()) < kHostWarmupBitLimit) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        if (i == 0) {
            last_a_mod = reduce_limbs_mod_u64(a.data(), a.size(), INTERNAL_CHECK_PRIME);
            last_c_mod = reduce_limbs_mod_u64(c.data(), c.size(), INTERNAL_CHECK_PRIME);
            last_s_in = s;
        }

        std::vector<uint64_t> sa = host_sqr_ws(a, kara_scratch);
        if (i == 0 && inject_fault_on_last && !sa.empty()) {
            sa[0] ^= 1ULL;
        }
        std::vector<uint64_t> sc = host_sqr_ws(c, kara_scratch);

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

double tak_elapsed_ms(const struct timespec& t0, const struct timespec& t1) {
    double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

int finish_host_protocol_stream(const char* engine_name,
                                uint64_t n,
                                int precision,
                                const std::vector<uint64_t>& fn,
                                const std::vector<uint64_t>& fnm1,
                                bool doubling_ok,
                                bool has_max_roe,
                                double max_roe,
                                const char* export_bin,
                                bool use_zstd,
                                const struct timespec& t_start) {
    uint64_t bitlen = limbs_bitlen(fn.data(), fn.size());
    struct timespec t_compute_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = tak_elapsed_ms(t_start, t_compute_end);

    char sha_hex[65];
    if (!compute_fibc_sha256(n, bitlen, fn.data(), fn.size(), sha_hex)) {
        std::fprintf(stderr, "fib_cuda: failed to hash FIBC v1 stream\n");
        return 4;
    }
    char sci[SCI_BUF_CAP];
    if (!format_sci(fn.data(), fn.size(), bitlen, precision, sci, sizeof(sci))) {
        std::fprintf(stderr, "fib_cuda: failed to compute sci\n");
        return 4;
    }

    if (!emit_commit(stdout, engine_name, n, bitlen,
                     static_cast<uint64_t>(fn.size()),
                     sha_hex, sci, compute_ms, max_roe, has_max_roe)) {
        std::fprintf(stderr, "fib_cuda: failed to write COMMIT\n");
        return 4;
    }

    uint64_t primes[8];
    int chal_rc = read_and_parse_challenge(stdin, primes);
    if (chal_rc != 0) {
        return chal_rc;
    }

    struct timespec t_verify_start{}, t_verify_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_verify_start);
    uint64_t fn_mod_p[8];
    uint64_t fnm1_mod_p[8];
    for (int i = 0; i < 8; ++i) {
        fn_mod_p[i] = reduce_limbs_mod_u64(fn.data(), fn.size(), primes[i]);
        fnm1_mod_p[i] = reduce_limbs_mod_u64(fnm1.data(), fnm1.size(), primes[i]);
    }
    bool cassini_ok = check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);
    clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
    double verify_ms = tak_elapsed_ms(t_verify_start, t_verify_end);

    if (!emit_proof(stdout, fn_mod_p, fnm1_mod_p, cassini_ok, doubling_ok, verify_ms)) {
        std::fprintf(stderr, "fib_cuda: failed to write PROOF\n");
        return 4;
    }
    if (!cassini_ok || !doubling_ok) {
        std::fprintf(stderr, "fib_cuda: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                     cassini_ok ? 1 : 0, doubling_ok ? 1 : 0);
        return 3;
    }
    if (export_bin != nullptr) {
        if (!write_fibc_file(export_bin, n, bitlen, fn.data(), fn.size(), use_zstd)) {
            std::fprintf(stderr, "fib_cuda: failed to write FIBC export %s\n", export_bin);
            return 4;
        }
    }
    return 0;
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

int run_takahashi_cufft_streaming(uint64_t n,
                                  bool allow_slow_fp64,
                                  int precision,
                                  const char* export_bin,
                                  bool use_zstd,
                                  const struct timespec& t_start) {
    if (check_cufft_device_preflight(allow_slow_fp64) != 0) {
        return 4;
    }

    HostWarmupState st = takahashi_host_warmup(n, false);
    if (st.finished_on_host) {
        return finish_host_protocol_stream(
            "cuda-cufft", n, precision, st.a, st.c, st.doubling_ok, true, 0.0, export_bin, use_zstd, t_start);
    }

    return cufft_run_gpu_takahashi_streaming(
        n, st.next_bit, st.s, st.a, st.c, precision, export_bin, use_zstd, t_start);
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
                                int precision,
                                const char* export_bin,
                                bool use_zstd,
                                bool inject_fault,
                                const struct timespec& t_start) {
    if (check_ntt_device_preflight() != 0) {
        return 4;
    }

    HostWarmupState st = takahashi_host_warmup(n, inject_fault);
    if (st.finished_on_host) {
        return finish_host_protocol_stream(
            "cuda-ntt", n, precision, st.a, st.c, st.doubling_ok, false, 0.0, export_bin, use_zstd, t_start);
    }

    return ntt_run_gpu_takahashi_streaming(
        n, st.next_bit, st.s, st.a, st.c, inject_fault, precision, export_bin, use_zstd, t_start);
}

namespace {

int compute_cuda_pair_for_list(const char* mode,
                               uint64_t n,
                               bool allow_slow_fp64,
                               std::vector<uint64_t>& out_fn,
                               std::vector<uint64_t>& out_fnm1) {
    HostWarmupState st = takahashi_host_warmup(n, false);
    if (st.finished_on_host) {
        out_fn = std::move(st.a);
        out_fnm1 = std::move(st.c);
        return st.doubling_ok ? 0 : 3;
    }
    if (std::strcmp(mode, "ntt") == 0) {
        NttComputeResult res{};
        int rc = ntt_run_gpu_takahashi(n, st.next_bit, st.s, st.a, st.c, false, res);
        if (rc != 0 || res.exit_code != 0) {
            return (rc != 0) ? rc : res.exit_code;
        }
        out_fn = std::move(res.fn);
        out_fnm1 = std::move(res.fnm1);
        return 0;
    }
    (void)allow_slow_fp64;
    CufftComputeResult res{};
    int rc = cufft_run_gpu_takahashi(n, st.next_bit, st.s, st.a, st.c, res);
    if (rc != 0 || res.exit_code != 0) {
        return (rc != 0) ? rc : res.exit_code;
    }
    out_fn = std::move(res.fn);
    out_fnm1 = std::move(res.fnm1);
    return 0;
}

// In-place binary limb addition: dst[0..dst_len-1] += add[0..add_len-1].
// Caller guarantees dst capacity >= std::max(dst_len, add_len) + 1. Zero reallocations per term.
size_t add_limbs_inplace(uint64_t* dst, size_t dst_len, const uint64_t* add, size_t add_len) {
    size_t common = std::min(dst_len, add_len);
    uint64_t carry = 0ULL;
    for (size_t i = 0u; i < common; ++i) {
        __extension__ unsigned __int128 s = static_cast<unsigned __int128>(dst[i]) + add[i] + carry;
        dst[i] = static_cast<uint64_t>(s);
        carry = static_cast<uint64_t>(s >> 64);
    }
    if (add_len > dst_len) {
        for (size_t i = common; i < add_len; ++i) {
            __extension__ unsigned __int128 s = static_cast<unsigned __int128>(add[i]) + carry;
            dst[i] = static_cast<uint64_t>(s);
            carry = static_cast<uint64_t>(s >> 64);
        }
        dst_len = add_len;
    } else {
        for (size_t i = common; i < dst_len && carry != 0ULL; ++i) {
            __extension__ unsigned __int128 s = static_cast<unsigned __int128>(dst[i]) + carry;
            dst[i] = static_cast<uint64_t>(s);
            carry = static_cast<uint64_t>(s >> 64);
        }
    }
    if (carry != 0ULL) {
        dst[dst_len] = carry;
        ++dst_len;
    }
    return dst_len;
}

} // namespace

int run_cuda_list_range(const char* mode,
                        uint64_t start_n,
                        uint64_t end_n,
                        int list_fmt,
                        int precision,
                        const char* export_bin,
                        bool allow_slow_fp64) {
    if (start_n > end_n) {
        return 2;
    }
    const char* engine_name = (std::strcmp(mode, "ntt") == 0) ? "cuda-ntt" : "cuda-cufft";
    if (std::strcmp(mode, "ntt") == 0) {
        if (check_ntt_device_preflight() != 0) {
            return 4;
        }
    } else {
        if (check_cufft_device_preflight(allow_slow_fp64) != 0) {
            return 4;
        }
    }

    struct timespec t0{}, t1{};
    clock_gettime(CLOCK_MONOTONIC, &t0);

    const size_t io_buf_sz = 262144u;
    std::vector<char> io_buf(io_buf_sz);
    FILE* bin_fp = nullptr;
    FILE* sci_fp = nullptr;
    bool stdout_rebuffered = false;
    bool emit_summary = (list_fmt == 0 || export_bin != nullptr);

    if (list_fmt == 1) {
        if (export_bin != nullptr) {
            bin_fp = std::fopen(export_bin, "wb");
            if (bin_fp == nullptr) {
                std::fprintf(stderr, "fib_cuda: failed to open %s\n", export_bin);
                return 4;
            }
            (void)std::setvbuf(bin_fp, io_buf.data(), _IOFBF, io_buf_sz);
        } else {
            bin_fp = stdout;
            (void)std::setvbuf(stdout, io_buf.data(), _IOFBF, io_buf_sz);
            stdout_rebuffered = true;
        }
    } else if (list_fmt == 2) {
        sci_fp = stdout;
        (void)std::setvbuf(stdout, io_buf.data(), _IOFBF, io_buf_sz);
        stdout_rebuffered = true;
    }

    uint64_t max_bits = estimate_fib_bitlen(end_n + 1ULL);
    size_t cap_limbs = static_cast<size_t>((max_bits + 63ULL) / 64ULL) + 4u;
    std::vector<uint64_t> buf0(cap_limbs, 0ULL);
    std::vector<uint64_t> buf1(cap_limbs, 0ULL);
    uint64_t* cur = buf0.data();
    uint64_t* nxt = buf1.data();
    size_t cur_len = 0u;
    size_t nxt_len = 0u;

    int rc = 0;
    if (start_n == 0ULL) {
        cur_len = 0u;
        nxt[0] = 1ULL;
        nxt_len = 1u;
    } else {
        std::vector<uint64_t> fn_a, fnm1_a;
        rc = compute_cuda_pair_for_list(mode, start_n, allow_slow_fp64, fn_a, fnm1_a);
        if (rc == 0) {
            if (fn_a.size() > cap_limbs || fnm1_a.size() + 1u > cap_limbs) {
                cap_limbs = std::max(fn_a.size(), fnm1_a.size()) + 4u;
                buf0.resize(cap_limbs, 0ULL);
                buf1.resize(cap_limbs, 0ULL);
                cur = buf0.data();
                nxt = buf1.data();
            }
            cur_len = fn_a.size();
            if (cur_len > 0u) {
                std::memcpy(cur, fn_a.data(), cur_len * sizeof(uint64_t));
            }
            if (start_n < end_n) {
                nxt_len = fnm1_a.size();
                if (nxt_len > 0u) {
                    std::memcpy(nxt, fnm1_a.data(), nxt_len * sizeof(uint64_t));
                }
                nxt_len = add_limbs_inplace(nxt, nxt_len, cur, cur_len);
            }
        }
    }

    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_n = start_n;
    uint64_t last_bitlen = 0ULL;
    char last_sci[SCI_BUF_CAP];
    last_sci[0] = '0';
    last_sci[1] = '\0';

    if (rc == 0) {
        for (uint64_t k = start_n;; ++k) {
            uint64_t bitlen = limbs_bitlen(cur, cur_len);
            ++count;
            total_bits += bitlen;
            last_n = k;
            last_bitlen = bitlen;

            if (list_fmt == 1 && bin_fp != nullptr) {
                if (!write_fibc_frame_stream(bin_fp, k, bitlen, cur, cur_len)) {
                    rc = 4;
                    break;
                }
            } else if (list_fmt == 2 && sci_fp != nullptr) {
                char line[SCI_BUF_CAP + 2];
                if (!format_sci(cur, cur_len, bitlen, precision, line, SCI_BUF_CAP)) {
                    rc = 4;
                    break;
                }
                size_t slen = std::strlen(line);
                if (k == end_n) {
                    std::memcpy(last_sci, line, slen + 1u);
                }
                line[slen] = '\n';
                if (std::fwrite(line, 1u, slen + 1u, sci_fp) != slen + 1u) {
                    rc = 4;
                    break;
                }
            }

            if (k == end_n) {
                if (emit_summary && list_fmt != 2) {
                    if (!format_sci(cur, cur_len, bitlen, precision, last_sci, sizeof(last_sci))) {
                        rc = 4;
                    }
                }
                break;
            }

            cur_len = add_limbs_inplace(cur, cur_len, nxt, nxt_len);
            std::swap(cur, nxt);
            std::swap(cur_len, nxt_len);
        }
    }

    if (export_bin != nullptr && bin_fp != nullptr) {
        if (std::fflush(bin_fp) != 0 || std::fclose(bin_fp) != 0) {
            rc = 4;
        }
        if (rc != 0) {
            unlink(export_bin);
        }
    } else {
        if (std::fflush(stdout) != 0) {
            rc = 4;
        }
        if (stdout_rebuffered) {
            (void)std::setvbuf(stdout, nullptr, _IOLBF, 0u);
        }
    }

    if (rc != 0) {
        std::fprintf(stderr, "fib_cuda: list range computation failed\n");
        return rc;
    }

    clock_gettime(CLOCK_MONOTONIC, &t1);
    if (emit_summary) {
        if (!emit_list_result(stdout, engine_name, count, total_bits, last_n, last_bitlen,
                              last_sci, tak_elapsed_ms(t0, t1))) {
            std::fprintf(stderr, "fib_cuda: failed to emit LIST_RESULT\n");
            return 4;
        }
    }
    return 0;
}

int run_cuda_list_stdin(const char* mode,
                        int list_fmt,
                        int precision,
                        const char* export_bin,
                        bool allow_slow_fp64) {
    const char* engine_name = (std::strcmp(mode, "ntt") == 0) ? "cuda-ntt" : "cuda-cufft";
    if (std::strcmp(mode, "ntt") == 0) {
        if (check_ntt_device_preflight() != 0) {
            return 4;
        }
    } else {
        if (check_cufft_device_preflight(allow_slow_fp64) != 0) {
            return 4;
        }
    }

    struct timespec t0{}, t1{};
    clock_gettime(CLOCK_MONOTONIC, &t0);

    const size_t io_buf_sz = 262144u;
    std::vector<char> io_buf(io_buf_sz);
    FILE* bin_fp = nullptr;
    FILE* sci_fp = nullptr;
    bool stdout_rebuffered = false;
    bool emit_summary = (list_fmt == 0 || export_bin != nullptr);

    if (list_fmt == 1) {
        if (export_bin != nullptr) {
            bin_fp = std::fopen(export_bin, "wb");
            if (bin_fp == nullptr) {
                std::fprintf(stderr, "fib_cuda: failed to open %s\n", export_bin);
                return 4;
            }
            (void)std::setvbuf(bin_fp, io_buf.data(), _IOFBF, io_buf_sz);
        } else {
            bin_fp = stdout;
            (void)std::setvbuf(stdout, io_buf.data(), _IOFBF, io_buf_sz);
            stdout_rebuffered = true;
        }
    } else if (list_fmt == 2) {
        sci_fp = stdout;
        (void)std::setvbuf(stdout, io_buf.data(), _IOFBF, io_buf_sz);
        stdout_rebuffered = true;
    }

    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_n = 0ULL;
    uint64_t last_bitlen = 0ULL;
    char last_sci[SCI_BUF_CAP];
    last_sci[0] = '0';
    last_sci[1] = '\0';

    int rc = 0;
    char line[128];
    while (std::fgets(line, sizeof(line), stdin) != nullptr) {
        size_t len = std::strlen(line);
        while (len > 0u && (line[len - 1u] == '\n' || line[len - 1u] == '\r' ||
                            line[len - 1u] == ' ' || line[len - 1u] == '\t')) {
            --len;
        }
        size_t start = 0u;
        while (start < len && (line[start] == ' ' || line[start] == '\t')) {
            ++start;
        }
        if (start == len) {
            continue;
        }
        uint64_t n = 0ULL;
        if (!parse_strict_uint64(line + start, len - start, &n)) {
            rc = 2;
            break;
        }
        std::vector<uint64_t> fn, fnm1;
        rc = compute_cuda_pair_for_list(mode, n, allow_slow_fp64, fn, fnm1);
        if (rc != 0) {
            break;
        }
        uint64_t bitlen = limbs_bitlen(fn.data(), fn.size());
        ++count;
        total_bits += bitlen;
        last_n = n;
        last_bitlen = bitlen;

        if (list_fmt == 1 && bin_fp != nullptr) {
            if (!write_fibc_frame_stream(bin_fp, n, bitlen, fn.data(), fn.size())) {
                rc = 4;
                break;
            }
        } else if (list_fmt == 2 && sci_fp != nullptr) {
            char sci_line[SCI_BUF_CAP + 2];
            if (!format_sci(fn.data(), fn.size(), bitlen, precision, sci_line, SCI_BUF_CAP)) {
                rc = 4;
                break;
            }
            size_t slen = std::strlen(sci_line);
            std::memcpy(last_sci, sci_line, slen + 1u);
            sci_line[slen] = '\n';
            if (std::fwrite(sci_line, 1u, slen + 1u, sci_fp) != slen + 1u) {
                rc = 4;
                break;
            }
        }
        if (emit_summary && list_fmt != 2) {
            if (!format_sci(fn.data(), fn.size(), bitlen, precision, last_sci, sizeof(last_sci))) {
                rc = 4;
                break;
            }
        }
    }
    if (rc == 0 && (std::ferror(stdin) || count == 0ULL)) {
        rc = 4;
    }

    if (export_bin != nullptr && bin_fp != nullptr) {
        if (std::fflush(bin_fp) != 0 || std::fclose(bin_fp) != 0) {
            rc = 4;
        }
        if (rc != 0) {
            unlink(export_bin);
        }
    } else {
        if (std::fflush(stdout) != 0) {
            rc = 4;
        }
        if (stdout_rebuffered) {
            (void)std::setvbuf(stdout, nullptr, _IOLBF, 0u);
        }
    }

    if (rc != 0) {
        std::fprintf(stderr, "fib_cuda: list stdin computation failed\n");
        return rc;
    }

    clock_gettime(CLOCK_MONOTONIC, &t1);
    if (emit_summary) {
        if (!emit_list_result(stdout, engine_name, count, total_bits, last_n, last_bitlen,
                              last_sci, tak_elapsed_ms(t0, t1))) {
            std::fprintf(stderr, "fib_cuda: failed to emit LIST_RESULT\n");
            return 4;
        }
    }
    return 0;
}

} // namespace fibcuda
