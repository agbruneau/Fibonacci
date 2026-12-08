#ifndef FIBCUDA_PRIMES_NTT_CUH
#define FIBCUDA_PRIMES_NTT_CUH

#include <cstddef>
#include <cstdint>
#include <vector>

#ifdef __CUDACC__
#define FIB_NTT_HD_INLINE __host__ __device__ __forceinline__
#else
#define FIB_NTT_HD_INLINE inline
#endif

namespace fibcuda {

__extension__ typedef unsigned __int128 ntt_u128_t;

// Exact 64-bit NTT primes, primitive roots, roots of unity, and CRT inverses (PRD 3.4).
// p1 = 2^64 - 2^32 + 1 = 18446744069414584321, p1 - 1 = 2^32 * 3 * 5 * 17 * 257 * 65537.
inline constexpr uint64_t P1 = 0xffffffff00000001ULL;
inline constexpr uint64_t EPS1 = 0x00000000ffffffffULL; // 2^32 - 1
inline constexpr uint64_t G1 = 7ULL;
inline constexpr uint64_t OMEGA1_2_31 = 0x400a7f755588e659ULL;
inline constexpr uint64_t OMEGA1_2_32 = 0x185629dcda58878cULL;
inline constexpr uint64_t OMEGA1_3 = 0xfffffffe00000001ULL;
inline constexpr uint64_t OMEGA1_3_INV = 0x00000000ffffffffULL;

// p2 = 2^64 - 2^34 + 1 = 18446744056529682433, p2 - 1 = 2^34 * 3^2 * 7 * 11 * 31 * 151 * 331.
inline constexpr uint64_t P2 = 0xfffffffc00000001ULL;
inline constexpr uint64_t EPS2 = 0x00000003ffffffffULL; // 2^34 - 1
inline constexpr uint64_t G2 = 10ULL;
inline constexpr uint64_t OMEGA2_2_31 = 0x109a4b1be22afbb7ULL;
inline constexpr uint64_t OMEGA2_2_32 = 0x805ff23193e9a2a6ULL;
inline constexpr uint64_t OMEGA2_2_34 = 0x7d8837688c46c287ULL;
inline constexpr uint64_t OMEGA2_3 = 0x4420a908d0b378d9ULL;
inline constexpr uint64_t OMEGA2_3_INV = 0xbbdf56f32f4c8727ULL;

// Exact CRT inverses mod p1 and p2.
inline constexpr uint64_t P2_INV_MOD_P1 = 0x0000000055555555ULL; // 1431655765
inline constexpr uint64_t P1_INV_MOD_P2 = 0xfffffffbaaaaaaadULL; // 18446744055098026669

inline constexpr int NTT_WORD_BITS = 48;
inline constexpr uint64_t NTT_WORD_MASK = (1ULL << 48) - 1ULL;
inline constexpr uint64_t NTT_MAX_N = 1ULL << 31;
inline constexpr uint64_t NTT_MAX_L = 1ULL << 30;
inline constexpr uint64_t NTT_J3_MAX_N = 3ULL << 30;
inline constexpr uint64_t NTT_J3_MAX_L = 3ULL << 29;

inline constexpr ntt_u128_t CRT_PRODUCT_P =
    static_cast<ntt_u128_t>(P1) * static_cast<ntt_u128_t>(P2);

// Compile-time constant verification helpers (for static_assert checks).
constexpr uint64_t ct_mulmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b)) % mod);
}

constexpr uint64_t ct_powmod_u64(uint64_t base, uint64_t exp, uint64_t mod) {
    uint64_t res = 1ULL;
    uint64_t cur = base % mod;
    while (exp > 0ULL) {
        if (exp & 1ULL) {
            res = ct_mulmod_u64(res, cur, mod);
        }
        cur = ct_mulmod_u64(cur, cur, mod);
        exp >>= 1;
    }
    return res;
}

constexpr uint64_t ct_mulmod_p2_3pass(uint64_t a, uint64_t b) {
    ntt_u128_t z0 = static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b);
    uint64_t lo0 = static_cast<uint64_t>(z0);
    uint64_t hi0 = static_cast<uint64_t>(z0 >> 64);

    ntt_u128_t z1 = static_cast<ntt_u128_t>(lo0) + static_cast<ntt_u128_t>(hi0) * EPS2;
    uint64_t lo1 = static_cast<uint64_t>(z1);
    uint64_t hi1 = static_cast<uint64_t>(z1 >> 64);

    ntt_u128_t z2 = static_cast<ntt_u128_t>(lo1) + static_cast<ntt_u128_t>(hi1) * EPS2;
    uint64_t lo2 = static_cast<uint64_t>(z2);
    uint64_t hi2 = static_cast<uint64_t>(z2 >> 64);

    ntt_u128_t z3 = static_cast<ntt_u128_t>(lo2) + static_cast<ntt_u128_t>(hi2) * EPS2;
    uint64_t lo3 = static_cast<uint64_t>(z3);
    uint64_t hi3 = static_cast<uint64_t>(z3 >> 64);

    uint64_t res = lo3 + (hi3 ? EPS2 : 0ULL);
    if (res >= P2) {
        res -= P2;
    }
    return res;
}

constexpr uint64_t isqrt_ceil_u64(uint64_t n) {
    if (n == 0ULL) {
        return 0ULL;
    }
    uint64_t lo = 1ULL;
    uint64_t hi = (n < (1ULL << 32)) ? n : (1ULL << 32);
    while (lo < hi) {
        uint64_t mid = lo + (hi - lo) / 2ULL;
        ntt_u128_t sq = static_cast<ntt_u128_t>(mid) * static_cast<ntt_u128_t>(mid);
        if (sq >= static_cast<ntt_u128_t>(n)) {
            hi = mid;
        } else {
            lo = mid + 1ULL;
        }
    }
    return lo;
}

constexpr bool ntt_is_power_of_two(uint64_t n) {
    return n != 0ULL && (n & (n - 1ULL)) == 0ULL;
}

constexpr unsigned int ntt_ctz_u64(uint64_t x) {
    if (x == 0ULL) {
        return 64u;
    }
    unsigned int c = 0u;
    while ((x & 1ULL) == 0ULL) {
        x >>= 1;
        ++c;
    }
    return c;
}

// Factors N = 2^k into N1 <= N2 with N1 | N2, and N = 3 * 2^k into N1 = 2^floor(k/2), N2 = 3 * 2^ceil(k/2) with N1 | N2.
constexpr void ntt_4step_dims(uint64_t n, uint64_t& n1, uint64_t& n2) {
    if (ntt_is_power_of_two(n)) {
        unsigned int k = ntt_ctz_u64(n);
        unsigned int k1 = k / 2u;
        unsigned int k2 = k - k1;
        n1 = 1ULL << k1;
        n2 = 1ULL << k2;
        return;
    }
    if ((n % 3ULL) == 0ULL && ntt_is_power_of_two(n / 3ULL)) {
        unsigned int k = ntt_ctz_u64(n / 3ULL);
        unsigned int k1 = k / 2u;
        unsigned int k2 = k - k1;
        n1 = 1ULL << k1;
        n2 = 3ULL * (1ULL << k2);
        return;
    }
    n1 = 0ULL;
    n2 = 0ULL;
}

constexpr bool ntt_is_valid_len(uint64_t n) {
    if (n < 8ULL || n > NTT_J3_MAX_N) {
        return false;
    }
    if (ntt_is_power_of_two(n)) {
        return true;
    }
    return (n % 3ULL) == 0ULL && ntt_is_power_of_two(n / 3ULL) && (n / 3ULL) >= 4ULL;
}

constexpr uint64_t ntt_twiddle_budget_bytes(uint64_t n) {
    return 32ULL * isqrt_ceil_u64(n);
}

// Storage for N2/2 uint64_t twiddles per prime (2 * (N2 / 2) * 8 = 8 * N2 bytes total).
constexpr uint64_t ntt_twiddle_bytes(uint64_t n) {
    uint64_t n1 = 0ULL;
    uint64_t n2 = 0ULL;
    ntt_4step_dims(n, n1, n2);
    return (n1 == 0ULL || n2 == 0ULL) ? 0ULL : (8ULL * n2);
}

// Worst-case twiddle buffer reservation to reuse a single device pair across all valid n <= max_n:
// any mixed-radix n = 3*2^(k-2) < max_n = 2^k has n2 = 1.5 * n2(max_n), still <= ntt_twiddle_budget_bytes(max_n).
constexpr uint64_t ntt_twiddle_reserved_bytes(uint64_t max_n) {
    uint64_t max_n1 = 0ULL;
    uint64_t max_n2 = 0ULL;
    ntt_4step_dims(max_n, max_n1, max_n2);
    if (max_n1 == 0ULL || max_n2 == 0ULL) {
        return 0ULL;
    }
    uint64_t worst_n2 = max_n2;
    if (ntt_is_power_of_two(max_n)) {
        unsigned int k = ntt_ctz_u64(max_n);
        if (k >= 4u) {
            uint64_t m_n1 = 0ULL;
            uint64_t m_n2 = 0ULL;
            ntt_4step_dims(3ULL << (k - 2u), m_n1, m_n2);
            if (m_n2 > worst_n2) {
                worst_n2 = m_n2;
            }
        }
    }
    return 8ULL * worst_n2;
}

// Compile-time invariants (IA-R5).
static_assert(P1 == (0ULL - (1ULL << 32) + 1ULL), "P1 constant mismatch");
static_assert(P2 == (0ULL - (1ULL << 34) + 1ULL), "P2 constant mismatch");
static_assert(P1 > P2, "P1 must exceed P2");
static_assert(ct_mulmod_u64(P2 % P1, P2_INV_MOD_P1, P1) == 1ULL, "P2_INV_MOD_P1 invalid");
static_assert(ct_mulmod_u64(P1 % P2, P1_INV_MOD_P2, P2) == 1ULL, "P1_INV_MOD_P2 invalid");
static_assert(ct_mulmod_u64(OMEGA1_2_32, OMEGA1_2_32, P1) == OMEGA1_2_31, "OMEGA1_2_32^2 != OMEGA1_2_31");
static_assert(ct_powmod_u64(OMEGA1_2_31, 1ULL << 30, P1) == P1 - 1ULL, "OMEGA1_2_31 order != 2^31");
static_assert(ct_powmod_u64(OMEGA1_2_31, 1ULL << 31, P1) == 1ULL, "OMEGA1_2_31^(2^31) != 1");
static_assert(ct_powmod_u64(G1, (P1 - 1ULL) >> 32, P1) == OMEGA1_2_32, "OMEGA1_2_32 mismatch vs G1");
static_assert(OMEGA1_3 != 1ULL, "OMEGA1_3 must not equal 1");
static_assert(ct_powmod_u64(OMEGA1_3, 3ULL, P1) == 1ULL, "OMEGA1_3^3 != 1");
static_assert(ct_mulmod_u64(OMEGA1_3, OMEGA1_3_INV, P1) == 1ULL, "OMEGA1_3 * OMEGA1_3_INV != 1");
static_assert(ct_mulmod_u64(OMEGA2_2_32, OMEGA2_2_32, P2) == OMEGA2_2_31, "OMEGA2_2_32^2 != OMEGA2_2_31");
static_assert(ct_powmod_u64(OMEGA2_2_34, 4ULL, P2) == OMEGA2_2_32, "OMEGA2_2_34^4 != OMEGA2_2_32");
static_assert(ct_powmod_u64(OMEGA2_2_31, 1ULL << 30, P2) == P2 - 1ULL, "OMEGA2_2_31 order != 2^31");
static_assert(ct_powmod_u64(OMEGA2_2_31, 1ULL << 31, P2) == 1ULL, "OMEGA2_2_31^(2^31) != 1");
static_assert(ct_powmod_u64(G2, (P2 - 1ULL) >> 34, P2) == OMEGA2_2_34, "OMEGA2_2_34 mismatch vs G2");
static_assert(OMEGA2_3 != 1ULL, "OMEGA2_3 must not equal 1");
static_assert(ct_powmod_u64(OMEGA2_3, 3ULL, P2) == 1ULL, "OMEGA2_3^3 != 1");
static_assert(ct_mulmod_u64(OMEGA2_3, OMEGA2_3_INV, P2) == 1ULL, "OMEGA2_3 * OMEGA2_3_INV != 1");
static_assert(ct_mulmod_p2_3pass(P2 - 1ULL, P2 - 1ULL) == 1ULL, "P2 3-pass fold failed on (P2-1)^2");
static_assert(static_cast<ntt_u128_t>(NTT_MAX_L) *
                  static_cast<ntt_u128_t>(NTT_WORD_MASK) *
                  static_cast<ntt_u128_t>(NTT_WORD_MASK) < CRT_PRODUCT_P,
              "Acyclic product at N=2^31 must be < P1*P2");
static_assert(static_cast<ntt_u128_t>(NTT_J3_MAX_L) *
                  static_cast<ntt_u128_t>(NTT_WORD_MASK) *
                  static_cast<ntt_u128_t>(NTT_WORD_MASK) < CRT_PRODUCT_P,
              "Acyclic product at N=3*2^30 must be < P1*P2");
static_assert(ntt_twiddle_bytes(1ULL << 3) <= ntt_twiddle_budget_bytes(1ULL << 3), "twiddles budget N=8");
static_assert(ntt_twiddle_bytes(3ULL << 2) <= ntt_twiddle_budget_bytes(3ULL << 2), "twiddles budget N=12");
static_assert(ntt_twiddle_bytes(3ULL << 3) <= ntt_twiddle_budget_bytes(3ULL << 3), "twiddles budget N=24");
static_assert(ntt_twiddle_bytes(1ULL << 16) <= ntt_twiddle_budget_bytes(1ULL << 16), "twiddles budget N=2^16");
static_assert(ntt_twiddle_bytes(1ULL << 30) <= ntt_twiddle_budget_bytes(1ULL << 30), "twiddles budget N=2^30");
static_assert(ntt_twiddle_bytes(1ULL << 31) <= ntt_twiddle_budget_bytes(1ULL << 31), "twiddles budget N=2^31");
static_assert(ntt_twiddle_bytes(1ULL << 31) < (2ULL << 20), "twiddles at N=2^31 must be < 2 MiB");
static_assert(ntt_twiddle_bytes(3ULL << 29) <= ntt_twiddle_budget_bytes(3ULL << 29), "twiddles budget N=3*2^29");
static_assert(ntt_twiddle_bytes(3ULL << 30) <= ntt_twiddle_budget_bytes(3ULL << 30), "twiddles budget N=3*2^30");
static_assert(ntt_twiddle_reserved_bytes(1ULL << 30) <= ntt_twiddle_budget_bytes(1ULL << 30), "reserved twiddles budget N=2^30");
static_assert(ntt_twiddle_reserved_bytes(1ULL << 31) <= ntt_twiddle_budget_bytes(1ULL << 31), "reserved twiddles budget N=2^31");
static_assert(ntt_twiddle_reserved_bytes(3ULL << 30) == ntt_twiddle_bytes(3ULL << 30), "reserved twiddles exact at N=3*2^30");

FIB_NTT_HD_INLINE uint64_t ntt_addmod(uint64_t a, uint64_t b, uint64_t mod) {
    uint64_t s = a + b;
    if (s < a || s >= mod) {
        s -= mod;
    }
    return s;
}

FIB_NTT_HD_INLINE uint64_t ntt_submod(uint64_t a, uint64_t b, uint64_t mod) {
    return (a >= b) ? (a - b) : (a + (mod - b));
}

// Fast Goldilocks reduction mod p1 = 2^64 - 2^32 + 1:
// 2^64 == 2^32 - 1 (mod p1), 2^96 == -1 (mod p1).
FIB_NTT_HD_INLINE uint64_t ntt_mulmod_p1(uint64_t a, uint64_t b) {
#ifdef __CUDA_ARCH__
    uint64_t lo;
    uint64_t hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(lo), "=&l"(hi)
        : "l"(a), "l"(b));

    uint64_t h0 = hi & 0xffffffffULL;
    uint64_t h1 = hi >> 32;
    uint64_t t1 = (h0 << 32) - h0;

    uint64_t s1;
    uint64_t carry;
    asm("add.cc.u64 %0, %2, %3;\n\t"
        "addc.u64 %1, 0, 0;\n\t"
        : "=&l"(s1), "=&l"(carry)
        : "l"(lo), "l"(t1));
    if (carry != 0ULL) {
        s1 += EPS1;
    }

    uint64_t res;
    uint64_t borrow;
    asm("sub.cc.u64 %0, %2, %3;\n\t"
        "subc.u64 %1, 0, 0;\n\t"
        : "=&l"(res), "=&l"(borrow)
        : "l"(s1), "l"(h1));
    if (borrow != 0ULL) {
        res += P1;
    }
    if (res >= P1) {
        res -= P1;
    }
    return res;
#else
    ntt_u128_t z = static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b);
    uint64_t lo = static_cast<uint64_t>(z);
    uint64_t hi = static_cast<uint64_t>(z >> 64);
    uint64_t h0 = hi & 0xffffffffULL;
    uint64_t h1 = hi >> 32;
    uint64_t t1 = (h0 << 32) - h0;

    ntt_u128_t sum = static_cast<ntt_u128_t>(lo) + static_cast<ntt_u128_t>(t1);
    uint64_t s1 = static_cast<uint64_t>(sum);
    if ((sum >> 64) != 0) {
        s1 += EPS1;
    }
    uint64_t res = (s1 >= h1) ? (s1 - h1) : (s1 - h1 + P1);
    if (res >= P1) {
        res -= P1;
    }
    return res;
#endif
}

// Exact 3-pass folding mod p2 = 2^64 - 2^34 + 1 with eps2 = 2^34 - 1:
// 128 -> 98 -> 69 -> 64 bits + carry hi3 in {0, 1}, then + hi3*eps2 and conditional - p2.
FIB_NTT_HD_INLINE uint64_t ntt_mulmod_p2(uint64_t a, uint64_t b) {
#ifdef __CUDA_ARCH__
    uint64_t lo0;
    uint64_t hi0;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(lo0), "=&l"(hi0)
        : "l"(a), "l"(b));

    uint64_t p1_lo;
    uint64_t p1_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(p1_lo), "=&l"(p1_hi)
        : "l"(hi0), "l"(EPS2));

    uint64_t lo1;
    uint64_t hi1;
    asm("add.cc.u64 %0, %2, %3;\n\t"
        "addc.u64 %1, %4, 0;\n\t"
        : "=&l"(lo1), "=&l"(hi1)
        : "l"(lo0), "l"(p1_lo), "l"(p1_hi));

    uint64_t p2_lo;
    uint64_t p2_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(p2_lo), "=&l"(p2_hi)
        : "l"(hi1), "l"(EPS2));

    uint64_t lo2;
    uint64_t hi2;
    asm("add.cc.u64 %0, %2, %3;\n\t"
        "addc.u64 %1, %4, 0;\n\t"
        : "=&l"(lo2), "=&l"(hi2)
        : "l"(lo1), "l"(p2_lo), "l"(p2_hi));

    uint64_t p3_lo = hi2 * EPS2;
    uint64_t lo3;
    uint64_t hi3;
    asm("add.cc.u64 %0, %2, %3;\n\t"
        "addc.u64 %1, 0, 0;\n\t"
        : "=&l"(lo3), "=&l"(hi3)
        : "l"(lo2), "l"(p3_lo));

    uint64_t res = lo3 + ((hi3 != 0ULL) ? EPS2 : 0ULL);
    if (res >= P2) {
        res -= P2;
    }
    return res;
#else
    return ct_mulmod_p2_3pass(a, b);
#endif
}

template <int PrimeIdx>
FIB_NTT_HD_INLINE constexpr uint64_t ntt_prime_t() {
    return (PrimeIdx == 0) ? P1 : P2;
}

template <int PrimeIdx, bool Inverse>
FIB_NTT_HD_INLINE constexpr uint64_t ntt_cube_root_t() {
    if constexpr (PrimeIdx == 0) {
        return Inverse ? OMEGA1_3_INV : OMEGA1_3;
    } else {
        return Inverse ? OMEGA2_3_INV : OMEGA2_3;
    }
}

template <int PrimeIdx>
FIB_NTT_HD_INLINE uint64_t ntt_addmod_t(uint64_t a, uint64_t b) {
    constexpr uint64_t Mod = ntt_prime_t<PrimeIdx>();
    uint64_t s = a + b;
    bool sub = (s < a) || (s >= Mod);
    return sub ? (s - Mod) : s;
}

template <int PrimeIdx>
FIB_NTT_HD_INLINE uint64_t ntt_submod_t(uint64_t a, uint64_t b) {
    constexpr uint64_t Mod = ntt_prime_t<PrimeIdx>();
    return (a >= b) ? (a - b) : (a + (Mod - b));
}

template <int PrimeIdx>
FIB_NTT_HD_INLINE uint64_t ntt_mulmod_t(uint64_t a, uint64_t b) {
    if constexpr (PrimeIdx == 0) {
        return ntt_mulmod_p1(a, b);
    } else {
        return ntt_mulmod_p2(a, b);
    }
}

FIB_NTT_HD_INLINE uint64_t ntt_prime_of(int prime_idx) {
    return (prime_idx == 0) ? P1 : P2;
}

FIB_NTT_HD_INLINE uint64_t ntt_mulmod(uint64_t a, uint64_t b, int prime_idx) {
    return (prime_idx == 0) ? ntt_mulmod_p1(a, b) : ntt_mulmod_p2(a, b);
}

FIB_NTT_HD_INLINE uint64_t ntt_powmod(uint64_t base, uint64_t exp, int prime_idx) {
    uint64_t mod = ntt_prime_of(prime_idx);
    uint64_t res = 1ULL;
    uint64_t cur = (base >= mod) ? (base % mod) : base;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            res = ntt_mulmod(res, cur, prime_idx);
        }
        cur = ntt_mulmod(cur, cur, prime_idx);
        exp >>= 1;
    }
    return res;
}

inline uint64_t ntt_root_for_size(uint64_t n, int prime_idx, bool inverse) {
    if (n == 0ULL) {
        return 0ULL;
    }
    uint64_t w = 1ULL;
    if (prime_idx == 0) {
        if (ntt_is_power_of_two(n)) {
            unsigned int k = ntt_ctz_u64(n);
            w = OMEGA1_2_32;
            for (unsigned int s = k; s < 32u; ++s) {
                w = ntt_mulmod_p1(w, w);
            }
        } else {
            w = ntt_powmod(G1, (P1 - 1ULL) / n, 0);
        }
        return inverse ? ntt_powmod(w, n - 1ULL, 0) : w;
    }
    if (ntt_is_power_of_two(n)) {
        unsigned int k = ntt_ctz_u64(n);
        w = OMEGA2_2_34;
        for (unsigned int s = k; s < 34u; ++s) {
            w = ntt_mulmod_p2(w, w);
        }
    } else {
        w = ntt_powmod(G2, (P2 - 1ULL) / n, 1);
    }
    return inverse ? ntt_powmod(w, n - 1ULL, 1) : w;
}

FIB_NTT_HD_INLINE uint64_t ntt_cube_root_of(int prime_idx, bool inverse) {
    if (prime_idx == 0) {
        return inverse ? OMEGA1_3_INV : OMEGA1_3;
    }
    return inverse ? OMEGA2_3_INV : OMEGA2_3;
}

inline uint64_t ntt_num_words_48(uint64_t bitlen) {
    if (bitlen == 0ULL) {
        return 1ULL;
    }
    return (bitlen + 47ULL) / 48ULL;
}

inline uint64_t ntt_next_pow2_len(uint64_t l_words) {
    uint64_t need = (l_words == 0ULL) ? 2ULL : (l_words * 2ULL);
    uint64_t n = 8ULL;
    while (n < need && n < (1ULL << 63)) {
        n <<= 1;
    }
    return n;
}

inline uint64_t ntt_next_mixed_len(uint64_t l_words) {
    uint64_t need = (l_words == 0ULL) ? 2ULL : (l_words * 2ULL);
    if (need <= 8ULL) {
        return 8ULL;
    }
    uint64_t pow2 = 8ULL;
    while (pow2 < need && pow2 < NTT_MAX_N) {
        pow2 <<= 1;
    }
    uint64_t best = (pow2 >= need) ? pow2 : (NTT_J3_MAX_N + 1ULL);
    for (unsigned int k = 2u; k <= 30u; ++k) {
        uint64_t cand = 3ULL << k;
        if (cand >= need && cand < best) {
            best = cand;
        }
    }
    return best;
}

// Twiddle memory plan and 4-step (plus radix-3 mixed-radix) NTT decomposition implemented in src/ntt_2p64.cu.
struct NttPlan {
    uint64_t n = 0ULL;
    uint64_t n1 = 0ULL;
    uint64_t n2 = 0ULL;
    uint64_t c1 = 1ULL;
    uint64_t c2 = 0ULL;
    uint64_t r0 = 1ULL;
    uint64_t m_row = 0ULL;
    uint64_t r1 = 1ULL;
    uint64_t r2 = 0ULL;
    uint64_t omega_n[2]{1ULL, 1ULL};
    uint64_t omega_n_inv[2]{1ULL, 1ULL};
    uint64_t n_inv[2]{1ULL, 1ULL};
    uint64_t* d_twiddles[2]{nullptr, nullptr};
    uint64_t twiddle_bytes = 0ULL;
    uint64_t twiddle_cap_elems = 0ULL;
};

int ntt_plan_init(NttPlan& plan, uint64_t n);
int ntt_plan_reserve_max(NttPlan& plan, uint64_t max_n);
int ntt_plan_configure_inplace(NttPlan& plan, uint64_t n);
void ntt_plan_destroy(NttPlan& plan);

int ntt_unpack_64to48_gpu(const uint64_t* d_limbs, size_t num_limbs,
                          uint64_t bitlen, uint64_t n_fft, uint64_t* d_buf);
int ntt_unpack_64to48_dual_gpu(const uint64_t* d_limbs, size_t num_limbs,
                               uint64_t bitlen, uint64_t n_fft,
                               uint64_t* d_buf1, uint64_t* d_buf2,
                               void* stream = nullptr);
int ntt_4step_forward_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool fuse_square);
int ntt_4step_inverse_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool scale_by_n_inv);
int ntt_4step_square_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, void* stream = nullptr);

void ntt_unpack_64to48_host(const uint64_t* limbs, size_t num_limbs,
                            uint64_t bitlen, uint64_t n_fft, uint64_t* out_words);
void ntt_pack_48to64_host(const uint64_t* words, size_t n_words, std::vector<uint64_t>& limbs);
void ntt_4step_forward_host(uint64_t* buf, uint64_t n, int prime_idx, bool fuse_square);
void ntt_4step_inverse_host(uint64_t* buf, uint64_t n, int prime_idx, bool scale_by_n_inv);

} // namespace fibcuda

#endif // FIBCUDA_PRIMES_NTT_CUH
