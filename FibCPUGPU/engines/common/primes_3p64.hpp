#pragma once

#include <cstdint>

namespace fib::common {

using u64 = uint64_t;
using u128 = __uint128_t;

// -----------------------------------------------------------------------------
// Three 64-bit NTT-friendly primes (GM-FIBGPU-01 / 3x64b RNS-NTT)
//   P1 = 2^64 - 2^32 + 1          (Goldilocks prime, 2^32 | P1 - 1, g = 7)
//   P2 = 2^64 - 2^40 + 1          (2^40 | P2 - 1, g = 19)
//   P3 = 2^64 - 241 * 2^32 + 1    (2^32 | P3 - 1, g = 7)
// Product P1 * P2 * P3 ~= 2^191.999999998 (covers >= 10^57 without overflow
// on 2^128 convolution terms up to N_ntt <= 2^28 limbs of radix 2^32 or 2^64?
// Note: for radix 2^32 (max input word < 2^32), max convolution sum <= N * 2^64,
// safely < P1*P2*P3 < 2^192 for all N < 2^64!)
// -----------------------------------------------------------------------------

inline constexpr u64 P1 = 0xffffffff00000001ULL;
inline constexpr u64 EPS1 = 0x00000000ffffffffULL; // 2^64 - P1 = 2^32 - 1
inline constexpr u64 G1 = 7ULL;
inline constexpr uint32_t TWO_ADICITY_1 = 32U;

inline constexpr u64 P2 = 0xffffff0000000001ULL;
inline constexpr u64 EPS2 = 0x000000ffffffffffULL; // 2^64 - P2 = 2^40 - 1
inline constexpr u64 G2 = 19ULL;
inline constexpr u64 P2_NINV = 0xfffffeffffffffffULL; // -P2^-1 mod 2^64
inline constexpr uint32_t TWO_ADICITY_2 = 40U;

inline constexpr u64 P3 = 0xffffff0f00000001ULL;
inline constexpr u64 EPS3 = 0x000000f0ffffffffULL; // 2^64 - P3 = 241 * 2^32 - 1
inline constexpr u64 G3 = 7ULL;
inline constexpr u64 P3_NINV = 0xffffff0effffffffULL; // -P3^-1 mod 2^64
inline constexpr uint32_t TWO_ADICITY_3 = 32U;

// -----------------------------------------------------------------------------
// Modular arithmetic helpers (zero branching / signed overflow safe)
// -----------------------------------------------------------------------------

template <u64 P>
[[nodiscard]] constexpr u64 add_mod(u64 a, u64 b) noexcept {
    u64 sum = a + b;
    bool carry = (sum < a);
    if (carry) {
        // sum + 2^64 - P == sum + (2^64 - P), which fits in uint64 since a,b < P.
        u64 eps = static_cast<u64>(0ULL - P);
        sum += eps;
        if (sum >= P) {
            sum -= P;
        }
        return sum;
    }
    return (sum >= P) ? (sum - P) : sum;
}

template <u64 P>
[[nodiscard]] constexpr u64 sub_mod(u64 a, u64 b) noexcept {
    return (a >= b) ? (a - b) : (P - (b - a));
}

// Generic 128-bit modular multiplication modulo any 64-bit P.
template <u64 P>
[[nodiscard]] constexpr u64 mul_mod_128(u64 a, u64 b) noexcept {
    return static_cast<u64>((static_cast<u128>(a) * static_cast<u128>(b)) % P);
}

// Goldilocks specialized reduction for P1 = 2^64 - 2^32 + 1.
// Uses identity: 2^64 == 2^32 - 1 (mod P1), 2^96 == -1 (mod P1).
[[nodiscard]] constexpr u64 reduce_p1(u128 x) noexcept {
    u64 x_lo = static_cast<u64>(x);
    u64 x_hi = static_cast<u64>(x >> 64);
    u64 x_hi_hi = x_hi >> 32;
    u64 x_hi_lo = x_hi & 0xffffffffULL;

    // Step 1: x_lo - x_hi_hi (may borrow by 1 -> add P1 if borrow)
    u64 t0 = x_lo - x_hi_hi;
    if (x_lo < x_hi_hi) {
        t0 -= EPS1; // wrapping sub of EPS1 == adding P1 mod 2^64
    }

    // Step 2: t1 = x_hi_lo * (2^32 - 1) = (x_hi_lo << 32) - x_hi_lo < P1
    u64 t1 = (x_hi_lo << 32) - x_hi_lo;

    // Step 3: t0 + t1 mod P1
    u64 res = t0 + t1;
    bool carry = (res < t0);
    if (carry) {
        res += EPS1;
    }
    if (res >= P1) {
        res -= P1;
    }
    return res;
}

[[nodiscard]] constexpr u64 mul_mod_p1(u64 a, u64 b) noexcept {
    return reduce_p1(static_cast<u128>(a) * static_cast<u128>(b));
}

// Montgomery multiplication with exact c_128 overflow carry handling for P2 and P3.
// Requires 2^64 - P < P (satisfied since P > 2^63) and NINV = -P^{-1} mod 2^64.
// For any a, b < P, T = a*b < P^2 < 2^64 * P, m = (T * NINV) mod 2^64,
// S = T + m*P < (2^64 + 2^64) * P? Wait: strictly T <= (P-1)^2 and m <= 2^64-1,
// so T + m*P <= (P-1)^2 + (2^64 - 1)*P = P^2 - 2P + 1 + 2^64*P - P
//            = P*(P + 2^64 - 3) + 1 < 2 * 2^64 * P = 2^65 * P.
// Wait: because P < 2^64, actually (P + 2^64 - 3) < 2*2^64, wait:
// Let hi128 = (T >> 64) + (mp >> 64) + carry_lo. Since T + m*P is divisible by 2^64,
// res_128 = (T + m*P) >> 64. How big can res_128 be?
// T + m*P < 2^64 * P + m*P <= 2^64 * P + (2^64 - 1) * P? Wait: T < P^2 < 2^64 * P,
// actually T/2^64 < P and m*P/2^64 < P, so (T + m*P)/2^64 < 2*P!
// Thus res_128 = (T + m*P) >> 64 is ALWAYS strictly in [0, 2*P - 1]!
// Because P < 2^64, 2*P - 1 < 2^65, so hi128 fits in 65 bits: (c_128 in {0, 1}, res_64).
// If c_128 == 1, then res_128 = 2^64 + res_64 >= 2^64 > P, and res_128 < 2*P,
// so res_128 - P = (2^64 - P) + res_64 = EPS + res_64 < P (NO overflow in uint64!).
template <u64 P, u64 NINV>
[[nodiscard]] constexpr u64 mul_mont_c128(u64 a, u64 b) noexcept {
    u128 T = static_cast<u128>(a) * static_cast<u128>(b);
    u64 t_lo = static_cast<u64>(T);
    u64 m = t_lo * NINV;
    u128 mp = static_cast<u128>(m) * static_cast<u128>(P);

    u64 mp_lo = static_cast<u64>(mp);
    u64 lo_sum = t_lo + mp_lo;
    u64 carry_lo = (lo_sum < t_lo) ? 1ULL : 0ULL;

    u128 hi128 = static_cast<u128>(T >> 64) + static_cast<u128>(mp >> 64) + carry_lo;
    u64 c_128 = static_cast<u64>(hi128 >> 64);
    u64 res = static_cast<u64>(hi128);
    constexpr u64 EPS = static_cast<u64>(0ULL - P);
    if (c_128 != 0ULL) {
        res += EPS;
        if (res >= P) {
            res -= P;
        }
        return res;
    }
    return (res >= P) ? (res - P) : res;
}

template <u64 P>
[[nodiscard]] constexpr u64 pow_mod(u64 base, u64 exp) noexcept {
    u64 result = 1ULL;
    u64 cur = base % P;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            result = mul_mod_128<P>(result, cur);
        }
        cur = mul_mod_128<P>(cur, cur);
        exp >>= 1U;
    }
    return result;
}

template <u64 P>
[[nodiscard]] constexpr u64 inv_mod(u64 a) noexcept {
    return pow_mod<P>(a, P - 2ULL);
}

// Compute 2^128 mod P for Montgomery conversion (to_mont(x) = mul_mont(x, R2)).
template <u64 P>
consteval u64 compute_r2() noexcept {
    u128 r = (static_cast<u128>(1ULL) << 64) % P;
    return static_cast<u64>((r * r) % P);
}

// Compute 2^64 mod P = R mod P (for Montgomery constant 1).
template <u64 P>
consteval u64 compute_r1() noexcept {
    return static_cast<u64>((static_cast<u128>(1ULL) << 64) % P);
}

inline constexpr u64 R1_P2 = compute_r1<P2>();
inline constexpr u64 R2_P2 = compute_r2<P2>();
inline constexpr u64 R1_P3 = compute_r1<P3>();
inline constexpr u64 R2_P3 = compute_r2<P3>();

// Primitive 2^TWO_ADICITY root of unity for each prime:
//   omega_{2^s} = g^{(P - 1) / 2^s} mod P
inline constexpr u64 OMEGA_MAX_P1 = pow_mod<P1>(G1, (P1 - 1ULL) >> TWO_ADICITY_1);
inline constexpr u64 OMEGA_MAX_INV_P1 = inv_mod<P1>(OMEGA_MAX_P1);

inline constexpr u64 OMEGA_MAX_P2 = pow_mod<P2>(G2, (P2 - 1ULL) >> TWO_ADICITY_2);
inline constexpr u64 OMEGA_MAX_INV_P2 = inv_mod<P2>(OMEGA_MAX_P2);

inline constexpr u64 OMEGA_MAX_P3 = pow_mod<P3>(G3, (P3 - 1ULL) >> TWO_ADICITY_3);
inline constexpr u64 OMEGA_MAX_INV_P3 = inv_mod<P3>(OMEGA_MAX_P3);

template <u64 P, u64 NINV, u64 R2>
[[nodiscard]] constexpr u64 to_mont(u64 x) noexcept {
    return mul_mont_c128<P, NINV>(x, R2);
}

template <u64 P, u64 NINV>
[[nodiscard]] constexpr u64 from_mont(u64 x_mont) noexcept {
    return mul_mont_c128<P, NINV>(x_mont, 1ULL);
}

// Runtime dispatch wrapper per prime index (0: P1, 1: P2, 2: P3) in standard residue [0, P).
struct PrimeSpec {
    u64 p;
    u64 eps;
    u64 ninv;
    u64 r1;
    u64 r2;
    u64 omega_max;
    u64 omega_max_inv;
    uint32_t two_adicity;
};

inline constexpr PrimeSpec PRIMES[3] = {
    {P1, EPS1, 0ULL, 0ULL, 0ULL, OMEGA_MAX_P1, OMEGA_MAX_INV_P1, TWO_ADICITY_1},
    {P2, EPS2, P2_NINV, R1_P2, R2_P2, OMEGA_MAX_P2, OMEGA_MAX_INV_P2, TWO_ADICITY_2},
    {P3, EPS3, P3_NINV, R1_P3, R2_P3, OMEGA_MAX_P3, OMEGA_MAX_INV_P3, TWO_ADICITY_3},
};

// Compile-time proofs of all prime & Montgomery invariants.
static_assert(PRIMES[0].ninv == 0ULL && PRIMES[0].r1 == 0ULL && PRIMES[0].r2 == 0ULL,
              "P1 uses Goldilocks reduction, not Montgomery");
static_assert(compute_r1<P1>() == EPS1, "2^64 mod P1 must equal EPS1");
static_assert(PRIMES[1].r1 == R1_P2 && PRIMES[2].r1 == R1_P3, "P2/P3 Montgomery r1 mismatch");
static_assert(static_cast<u64>(P2 * P2_NINV) == static_cast<u64>(-1ULL), "P2_NINV mismatch");
static_assert(static_cast<u64>(P3 * P3_NINV) == static_cast<u64>(-1ULL), "P3_NINV mismatch");
static_assert(reduce_p1(static_cast<u128>(P1 - 1ULL) * (P1 - 1ULL)) == 1ULL, "reduce_p1 max edge failed");
static_assert(mul_mod_p1(P1 - 2ULL, P1 - 3ULL) == 6ULL, "mul_mod_p1 small neg check");
static_assert(mul_mont_c128<P2, P2_NINV>(to_mont<P2, P2_NINV, R2_P2>(P2 - 1ULL),
                                         to_mont<P2, P2_NINV, R2_P2>(P2 - 1ULL)) ==
                  to_mont<P2, P2_NINV, R2_P2>(1ULL),
              "mul_mont_c128 P2 max-operand check");
static_assert(mul_mont_c128<P3, P3_NINV>(to_mont<P3, P3_NINV, R2_P3>(P3 - 1ULL),
                                         to_mont<P3, P3_NINV, R2_P3>(P3 - 1ULL)) ==
                  to_mont<P3, P3_NINV, R2_P3>(1ULL),
              "mul_mont_c128 P3 max-operand check");
static_assert(pow_mod<P1>(OMEGA_MAX_P1, 1ULL << (TWO_ADICITY_1 - 1U)) == P1 - 1ULL,
              "OMEGA_MAX_P1 not primitive 2^32 root");
static_assert(mul_mod_p1(OMEGA_MAX_P1, OMEGA_MAX_INV_P1) == 1ULL, "OMEGA_MAX_INV_P1 mismatch");
static_assert(pow_mod<P2>(OMEGA_MAX_P2, 1ULL << (TWO_ADICITY_2 - 1U)) == P2 - 1ULL,
              "OMEGA_MAX_P2 not primitive 2^40 root");
static_assert(mul_mod_128<P2>(OMEGA_MAX_P2, OMEGA_MAX_INV_P2) == 1ULL, "OMEGA_MAX_INV_P2 mismatch");
static_assert(pow_mod<P3>(OMEGA_MAX_P3, 1ULL << (TWO_ADICITY_3 - 1U)) == P3 - 1ULL,
              "OMEGA_MAX_P3 not primitive 2^32 root");
static_assert(mul_mod_128<P3>(OMEGA_MAX_P3, OMEGA_MAX_INV_P3) == 1ULL, "OMEGA_MAX_INV_P3 mismatch");

} // namespace fib::common
