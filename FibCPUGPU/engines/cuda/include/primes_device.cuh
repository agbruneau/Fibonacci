#pragma once

#include <cstdint>
#include <stdexcept>
#include <string>

#include "primes_3p64.hpp"

namespace fib::cuda {

template <int PrimeIdx>
struct PrimeTraits;

template <>
struct PrimeTraits<0> {
    static constexpr uint64_t P = common::P1;
    static constexpr uint64_t EPS = common::EPS1;
    static constexpr uint64_t NINV = 0ULL;
    static constexpr bool IS_GOLDILOCKS = true;
    static constexpr uint64_t R1 = 1ULL;
    static constexpr uint64_t R2 = 1ULL;
    static constexpr uint64_t G = common::G1;
    static constexpr uint64_t OMEGA_MAX = common::OMEGA_MAX_P1;
    static constexpr uint64_t OMEGA_MAX_INV = common::OMEGA_MAX_INV_P1;
};

template <>
struct PrimeTraits<1> {
    static constexpr uint64_t P = common::P2;
    static constexpr uint64_t EPS = common::EPS2;
    static constexpr uint64_t NINV = common::P2_NINV;
    static constexpr bool IS_GOLDILOCKS = false;
    static constexpr uint64_t R1 = common::R1_P2;
    static constexpr uint64_t R2 = common::R2_P2;
    static constexpr uint64_t G = common::G2;
    static constexpr uint64_t OMEGA_MAX = common::OMEGA_MAX_P2;
    static constexpr uint64_t OMEGA_MAX_INV = common::OMEGA_MAX_INV_P2;
};

template <>
struct PrimeTraits<2> {
    static constexpr uint64_t P = common::P3;
    static constexpr uint64_t EPS = common::EPS3;
    static constexpr uint64_t NINV = common::P3_NINV;
    static constexpr bool IS_GOLDILOCKS = false;
    static constexpr uint64_t R1 = common::R1_P3;
    static constexpr uint64_t R2 = common::R2_P3;
    static constexpr uint64_t G = common::G3;
    static constexpr uint64_t OMEGA_MAX = common::OMEGA_MAX_P3;
    static constexpr uint64_t OMEGA_MAX_INV = common::OMEGA_MAX_INV_P3;
};

inline constexpr uint64_t kPrimeP[3] = {common::P1, common::P2, common::P3};
inline constexpr uint64_t kPrimeEps[3] = {common::EPS1, common::EPS2, common::EPS3};
inline constexpr uint64_t kPrimeNinv[3] = {0ULL, common::P2_NINV, common::P3_NINV};
inline constexpr uint64_t kPrimeR1[3] = {1ULL, common::R1_P2, common::R1_P3};
inline constexpr uint64_t kPrimeR2[3] = {1ULL, common::R2_P2, common::R2_P3};
inline constexpr uint64_t kPrimeGen[3] = {common::G1, common::G2, common::G3};

inline uint64_t h_mul_mod_u64(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const unsigned __int128 prod = static_cast<unsigned __int128>(a) * static_cast<unsigned __int128>(b);
    return static_cast<uint64_t>(prod % static_cast<unsigned __int128>(p));
}

inline uint64_t h_add_mod_u64(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const uint64_t ar = (a >= p) ? (a % p) : a;
    const uint64_t br = (b >= p) ? (b % p) : b;
    const uint64_t rem = p - br;
    return (ar >= rem) ? (ar - rem) : (ar + br);
}

inline uint64_t h_sub_mod_u64(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const uint64_t ar = (a >= p) ? (a % p) : a;
    const uint64_t br = (b >= p) ? (b % p) : b;
    return (ar >= br) ? (ar - br) : (p - br + ar);
}

inline uint64_t h_pow_mod_u64(uint64_t base, uint64_t exp, uint64_t p) noexcept {
    uint64_t res = 1ULL;
    uint64_t cur = base % p;
    uint64_t e = exp;
    while (e > 0ULL) {
        if (e & 1ULL) {
            res = h_mul_mod_u64(res, cur, p);
        }
        cur = h_mul_mod_u64(cur, cur, p);
        e >>= 1U;
    }
    return res;
}

inline uint64_t h_inv_mod_u64(uint64_t a, uint64_t p) noexcept {
    return h_pow_mod_u64(a, p - 2ULL, p);
}

inline uint64_t h_to_domain(int prime_idx, uint64_t a) noexcept {
    const uint64_t p = kPrimeP[prime_idx];
    const uint64_t ar = a % p;
    if (prime_idx == 0) {
        return ar;
    }
    return h_mul_mod_u64(ar, kPrimeR1[prime_idx], p);
}

inline uint64_t h_to_r2_domain(int prime_idx, uint64_t a) noexcept {
    const uint64_t p = kPrimeP[prime_idx];
    const uint64_t ar = a % p;
    if (prime_idx == 0) {
        return ar;
    }
    return h_mul_mod_u64(ar, kPrimeR2[prime_idx], p);
}

inline uint64_t h_find_primitive_root(int prime_idx, uint64_t n) {
    if (n == 0ULL) {
        throw std::invalid_argument("ntt root order cannot be 0");
    }
    const uint64_t p = kPrimeP[prime_idx];
    const uint64_t phi = p - 1ULL;
    if ((phi % n) != 0ULL) {
        throw std::invalid_argument("ntt length does not divide p - 1");
    }
    const uint64_t w = h_pow_mod_u64(kPrimeGen[prime_idx], phi / n, p);
    // Verify exact order n against prime factors of {2, 3, 5}.
    if (h_pow_mod_u64(w, n, p) != 1ULL) {
        throw std::runtime_error("primitive root verification failed: w^n != 1");
    }
    for (uint64_t q : {2ULL, 3ULL, 5ULL}) {
        if ((n % q) == 0ULL && h_pow_mod_u64(w, n / q, p) == 1ULL) {
            throw std::runtime_error("primitive root verification failed: non-primitive root");
        }
    }
    return w;
}

inline void fill_winograd5_constants(int prime_idx, uint64_t out_r5[5]) {
    const uint64_t p = kPrimeP[prime_idx];
    const uint64_t w5 = h_find_primitive_root(prime_idx, 5ULL);
    const uint64_t w5_2 = h_mul_mod_u64(w5, w5, p);
    const uint64_t w5_3 = h_mul_mod_u64(w5_2, w5, p);
    const uint64_t w5_4 = h_mul_mod_u64(w5_3, w5, p);

    const uint64_t inv2 = h_inv_mod_u64(2ULL, p);
    const uint64_t inv4 = h_inv_mod_u64(4ULL, p);

    // c0 = -5/4 mod p
    const uint64_t c0 = h_mul_mod_u64(p - 5ULL, inv4, p);
    // c1 = ((w5 + w5^4) - (w5^2 + w5^3)) / 4 mod p
    const uint64_t u = h_add_mod_u64(w5, w5_4, p);
    const uint64_t v = h_add_mod_u64(w5_2, w5_3, p);
    const uint64_t c1 = h_mul_mod_u64(h_sub_mod_u64(u, v, p), inv4, p);

    // A = (w5 - w5^4)/2, B = (w5^2 - w5^3)/2
    // d0 = B, d1 = A - B, d2 = -(A + B)
    const uint64_t big_a = h_mul_mod_u64(h_sub_mod_u64(w5, w5_4, p), inv2, p);
    const uint64_t big_b = h_mul_mod_u64(h_sub_mod_u64(w5_2, w5_3, p), inv2, p);
    const uint64_t d0 = big_b;
    const uint64_t d1 = h_sub_mod_u64(big_a, big_b, p);
    const uint64_t sum_ab = h_add_mod_u64(big_a, big_b, p);
    const uint64_t d2 = (sum_ab == 0ULL) ? 0ULL : (p - sum_ab);

    out_r5[0] = h_to_domain(prime_idx, c0);
    out_r5[1] = h_to_domain(prime_idx, c1);
    out_r5[2] = h_to_domain(prime_idx, d0);
    out_r5[3] = h_to_domain(prime_idx, d1);
    out_r5[4] = h_to_domain(prime_idx, d2);
}

inline void fill_radix3_constants(int prime_idx, uint64_t out_r3[2]) {
    const uint64_t p = kPrimeP[prime_idx];
    const uint64_t w3 = h_find_primitive_root(prime_idx, 3ULL);
    const uint64_t w3_2 = h_mul_mod_u64(w3, w3, p);
    const uint64_t inv2 = h_inv_mod_u64(2ULL, p);

    // c0_r3 = -3/2 mod p, c1_r3 = (w3 - w3^2) / 2 mod p
    const uint64_t c0 = h_mul_mod_u64(p - 3ULL, inv2, p);
    const uint64_t c1 = h_mul_mod_u64(h_sub_mod_u64(w3, w3_2, p), inv2, p);

    out_r3[0] = h_to_domain(prime_idx, c0);
    out_r3[1] = h_to_domain(prime_idx, c1);
}

#ifdef __CUDACC__

template <uint64_t P>
__device__ __forceinline__ uint64_t d_reduce_u64(uint64_t x) {
    return (x >= P) ? (x - P) : x;
}

template <uint64_t P>
__device__ __forceinline__ uint64_t d_add_mod(uint64_t a, uint64_t b) {
    constexpr uint64_t EPS = 0ULL - P;
    uint64_t s, d;
    uint32_t c;
    asm("add.cc.u64  %0, %3, %4;\n\t"
        "addc.u32    %2, 0, 0;\n\t"
        "add.cc.u64  %1, %0, %5;\n\t"
        "addc.u32    %2, %2, 0;"
        : "=l"(s), "=l"(d), "=r"(c)
        : "l"(a), "l"(b), "l"(EPS));
    return (c != 0U) ? d : s;
}

template <uint64_t P>
__device__ __forceinline__ uint64_t d_sub_mod(uint64_t a, uint64_t b) {
    constexpr uint64_t EPS = 0ULL - P;
    uint64_t d;
    uint32_t brw;
    asm("sub.cc.u64  %0, %2, %3;\n\t"
        "subc.u32    %1, 0, 0;"
        : "=l"(d), "=r"(brw)
        : "l"(a), "l"(b));
    if constexpr (P == common::P1) {
        return d - static_cast<uint64_t>(brw);
    } else {
        return (brw != 0U) ? (d - EPS) : d;
    }
}

// Goldilocks PTX multiplication modulo p1 = 2^64 - 2^32 + 1 (exact over all [0, 2^64-1]^2).
__device__ __forceinline__ uint64_t d_mul_mod_p1(uint64_t a, uint64_t b) {
    uint64_t lo, hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(lo), "=l"(hi)
        : "l"(a), "l"(b));

    const uint64_t hi_hi = hi >> 32U;

    uint64_t r1;
    uint32_t brw;
    asm("sub.cc.u64  %0, %2, %3;\n\t"
        "subc.u32    %1, 0, 0;"
        : "=l"(r1), "=r"(brw)
        : "l"(lo), "l"(hi_hi));
    r1 -= static_cast<uint64_t>(brw);

    uint64_t t1;
    asm("mul.wide.u32 %0, %1, 0xffffffff;" : "=l"(t1) : "r"(static_cast<uint32_t>(hi)));
    uint64_t sum, sum_eps;
    uint32_t c;
    asm("add.cc.u64  %0, %3, %4;\n\t"
        "addc.u32    %2, 0, 0;\n\t"
        "add.cc.u64  %1, %0, %5;\n\t"
        "addc.u32    %2, %2, 0;"
        : "=l"(sum), "=l"(sum_eps), "=r"(c)
        : "l"(r1), "l"(t1), "l"(common::EPS1));
    return (c != 0U) ? sum_eps : sum;
}

// Montgomery c_128-safe PTX multiplication modulo p2 / p3 > 2^63 (exact over all [0, 2^64-1]^2).
template <uint64_t P, uint64_t EPS, uint64_t NINV>
__device__ __forceinline__ uint64_t d_mul_mont_p23(uint64_t a, uint64_t b) {
    uint64_t t_lo, t_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(t_lo), "=l"(t_hi)
        : "l"(a), "l"(b));

    const uint64_t m = t_lo * NINV;
    uint64_t u_lo, u_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(u_lo), "=l"(u_hi)
        : "l"(m), "l"(P));

    uint64_t z_lo;
    uint32_t c_128;
    asm("add.cc.u64  %2, %2, %3;\n\t"
        "addc.cc.u64 %0, %4, %5;\n\t"
        "addc.u32    %1, 0, 0;"
        : "=l"(z_lo), "=r"(c_128), "+l"(t_lo)
        : "l"(u_lo), "l"(t_hi), "l"(u_hi));

    if (c_128 != 0U) {
        z_lo += EPS;
    }
    return (z_lo >= P) ? (z_lo - P) : z_lo;
}

// Branchless multiply by +2^48 mod P1 (2^48 is primitive 4th root of unity mod P1).
__device__ __forceinline__ uint64_t d_mul_w4_p1_pos(uint64_t x) {
    const uint64_t lo = x << 48U;
    const uint64_t hi = x >> 16U;
    const uint64_t hi_hi = hi >> 32U;

    uint64_t r1;
    uint32_t brw;
    asm("sub.cc.u64  %0, %2, %3;\n\t"
        "subc.u32    %1, 0, 0;"
        : "=l"(r1), "=r"(brw)
        : "l"(lo), "l"(hi_hi));
    r1 -= static_cast<uint64_t>(brw);

    uint64_t t1;
    asm("mul.wide.u32 %0, %1, 0xffffffff;" : "=l"(t1) : "r"(static_cast<uint32_t>(hi)));
    uint64_t sum, sum_eps;
    uint32_t c;
    asm("add.cc.u64  %0, %3, %4;\n\t"
        "addc.u32    %2, 0, 0;\n\t"
        "add.cc.u64  %1, %0, %5;\n\t"
        "addc.u32    %2, %2, 0;"
        : "=l"(sum), "=l"(sum_eps), "=r"(c)
        : "l"(r1), "l"(t1), "l"(common::EPS1));
    return (c != 0U) ? sum_eps : sum;
}

template <int PrimeIdx>
__device__ __forceinline__ uint64_t d_mul_domain(uint64_t a, uint64_t b) {
    if constexpr (PrimeIdx == 0) {
        return d_mul_mod_p1(a, b);
    } else {
        using Traits = PrimeTraits<PrimeIdx>;
        return d_mul_mont_p23<Traits::P, Traits::EPS, Traits::NINV>(a, b);
    }
}

template <int PrimeIdx, bool Fwd>
__device__ __forceinline__ uint64_t d_sub_mul_w4_domain(uint64_t a1, uint64_t a3, uint64_t w4_fwd) {
    constexpr uint64_t P = PrimeTraits<PrimeIdx>::P;
    const uint64_t diff = Fwd ? d_sub_mod<P>(a1, a3) : d_sub_mod<P>(a3, a1);
    if constexpr (PrimeIdx == 0) {
        (void)w4_fwd;
        return d_mul_w4_p1_pos(diff);
    } else {
        using Traits = PrimeTraits<PrimeIdx>;
        return d_mul_mont_p23<Traits::P, Traits::EPS, Traits::NINV>(diff, w4_fwd);
    }
}

#endif // __CUDACC__

} // namespace fib::cuda
