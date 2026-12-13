#pragma once

#include "primes_3p64.hpp"
#include <cstdint>

namespace fib::common {

// -----------------------------------------------------------------------------
// Garner 192-bit CRT reconstruction for RNS base (P1, P2, P3).
// Reconstructs the unique integer X in [0, P1*P2*P3) satisfying:
//   X == r1 (mod P1)
//   X == r2 (mod P2)
//   X == r3 (mod P3)
// returned as little-endian 3x64-bit limbs {w0, w1, w2} (X = w0 + w1*2^64 + w2*2^128).
// -----------------------------------------------------------------------------

inline constexpr u64 P1_INV_P2 = inv_mod<P2>(P1);
inline constexpr u64 P1_MOD_P3 = P1 % P3;
inline constexpr u64 P2_MOD_P3 = P2 % P3;
inline constexpr u64 P12_MOD_P3 = mul_mod_128<P3>(P1_MOD_P3, P2_MOD_P3);
inline constexpr u64 P12_INV_P3 = inv_mod<P3>(P12_MOD_P3);

// Dossier 08 / FibGPU reference constants verification:
static_assert(mul_mod_128<P2>(P1 % P2, P1_INV_P2) == 1ULL, "P1_INV_P2 mismatch");
static_assert(mul_mod_128<P3>(P12_MOD_P3, P12_INV_P3) == 1ULL, "P12_INV_P3 mismatch");
static_assert(P1_INV_P2 == 0xfffffefffefeff01ULL, "P1_INV_P2 constant check");

struct U192 {
    u64 w0;
    u64 w1;
    u64 w2;
};

// Reconstruct exact value X < P1*P2*P3 < 2^192 from residues (r1 < P1, r2 < P2, r3 < P3).
[[nodiscard]] constexpr U192 garner_192(u64 r1, u64 r2, u64 r3) noexcept {
    // 1. x1 = r1
    // 2. x2 = (r2 - (r1 mod P2)) * P1^{-1} mod P2
    u64 r1_mod_p2 = (r1 >= P2) ? (r1 - P2) : r1;
    u64 diff2 = sub_mod<P2>(r2, r1_mod_p2);
    u64 x2 = mul_mod_128<P2>(diff2, P1_INV_P2);

    // 3. u = (r1 + P1 * x2) mod P3
    u64 r1_mod_p3 = (r1 >= P3) ? (r1 - P3) : r1;
    u64 p1_x2_mod_p3 = mul_mod_128<P3>(P1_MOD_P3, x2 % P3);
    u64 u = add_mod<P3>(r1_mod_p3, p1_x2_mod_p3);
    u64 diff3 = sub_mod<P3>(r3, u);
    u64 x3 = mul_mod_128<P3>(diff3, P12_INV_P3);

    // 4. Combine exact 192-bit sum:
    //    X = r1 + P1 * x2 + P12 * x3
    // where P12 = P1 * P2 = (128-bit value {p12_0, p12_1}), note P1*P2 < 2^128.
    constexpr u128 P12_128 = static_cast<u128>(P1) * static_cast<u128>(P2);
    constexpr u64 P12_LO = static_cast<u64>(P12_128);
    constexpr u64 P12_HI = static_cast<u64>(P12_128 >> 64);

    // Base: r1 + P1 * x2 (guaranteed < P1 * P2 < 2^128)
    u128 lo128 = static_cast<u128>(r1) + static_cast<u128>(P1) * static_cast<u128>(x2);
    u64 acc0 = static_cast<u64>(lo128);
    u64 acc1 = static_cast<u64>(lo128 >> 64);
    u64 acc2 = 0ULL;

    // Add P12 * x3 = (P12_LO + P12_HI * 2^64) * x3
    // Strictly X < P1*P2*P3 < 2^192, so acc2 never overflows uint64.
    u128 t_lo = static_cast<u128>(P12_LO) * static_cast<u128>(x3);
    u128 sum0 = static_cast<u128>(acc0) + static_cast<u64>(t_lo);
    acc0 = static_cast<u64>(sum0);
    u64 c0 = static_cast<u64>(sum0 >> 64);

    u128 t_hi = static_cast<u128>(P12_HI) * static_cast<u128>(x3);
    u128 sum1 = static_cast<u128>(acc1) + static_cast<u64>(t_lo >> 64) + static_cast<u64>(t_hi) + c0;
    acc1 = static_cast<u64>(sum1);
    u64 c1 = static_cast<u64>(sum1 >> 64);

    acc2 = static_cast<u64>(t_hi >> 64) + c1;
    return U192{acc0, acc1, acc2};
}

// Garner reconstruction using Montgomery multiplication for P2 and P3 (fast hot loop).
[[nodiscard]] constexpr U192 garner_192_fast(u64 r1, u64 r2, u64 r3) noexcept {
    constexpr u64 P1_INV_P2_M = to_mont<P2, P2_NINV, R2_P2>(P1_INV_P2);
    constexpr u64 P1_MOD_P3_M = to_mont<P3, P3_NINV, R2_P3>(P1_MOD_P3);
    constexpr u64 P12_INV_P3_M = to_mont<P3, P3_NINV, R2_P3>(P12_INV_P3);

    u64 r1_mod_p2 = (r1 >= P2) ? (r1 - P2) : r1;
    u64 diff2 = sub_mod<P2>(r2, r1_mod_p2);
    u64 x2 = mul_mont_c128<P2, P2_NINV>(diff2, P1_INV_P2_M);

    u64 r1_mod_p3 = (r1 >= P3) ? (r1 - P3) : r1;
    u64 x2_mod_p3 = (x2 >= P3) ? (x2 - P3) : x2;
    u64 p1_x2_mod_p3 = mul_mont_c128<P3, P3_NINV>(P1_MOD_P3_M, x2_mod_p3);
    u64 u = add_mod<P3>(r1_mod_p3, p1_x2_mod_p3);
    u64 diff3 = sub_mod<P3>(r3, u);
    u64 x3 = mul_mont_c128<P3, P3_NINV>(diff3, P12_INV_P3_M);

    constexpr u128 P12_128 = static_cast<u128>(P1) * static_cast<u128>(P2);
    constexpr u64 P12_LO = static_cast<u64>(P12_128);
    constexpr u64 P12_HI = static_cast<u64>(P12_128 >> 64);

    u128 lo128 = static_cast<u128>(r1) + static_cast<u128>(P1) * static_cast<u128>(x2);
    u64 acc0 = static_cast<u64>(lo128);
    u64 acc1 = static_cast<u64>(lo128 >> 64);

    u128 t_lo = static_cast<u128>(P12_LO) * static_cast<u128>(x3);
    u128 sum0 = static_cast<u128>(acc0) + static_cast<u64>(t_lo);
    acc0 = static_cast<u64>(sum0);
    u64 c0 = static_cast<u64>(sum0 >> 64);

    u128 t_hi = static_cast<u128>(P12_HI) * static_cast<u128>(x3);
    u128 sum1 = static_cast<u128>(acc1) + static_cast<u64>(t_lo >> 64) + static_cast<u64>(t_hi) + c0;
    acc1 = static_cast<u64>(sum1);
    u64 c1 = static_cast<u64>(sum1 >> 64);

    u64 acc2 = static_cast<u64>(t_hi >> 64) + c1;
    return U192{acc0, acc1, acc2};
}

// Compile-time tests on boundary values: 0, 1, P1*P2*P3 - 1, and large 191-bit numbers.
static_assert(garner_192_fast(0ULL, 0ULL, 0ULL).w0 == 0ULL &&
                  garner_192_fast(0ULL, 0ULL, 0ULL).w1 == 0ULL &&
                  garner_192_fast(0ULL, 0ULL, 0ULL).w2 == 0ULL,
              "garner zero failed");
static_assert(garner_192_fast(1ULL, 1ULL, 1ULL).w0 == 1ULL &&
                  garner_192_fast(1ULL, 1ULL, 1ULL).w1 == 0ULL &&
                  garner_192_fast(1ULL, 1ULL, 1ULL).w2 == 0ULL,
              "garner one failed");
static_assert(garner_192_fast(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w0 ==
                      garner_192(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w0 &&
                  garner_192_fast(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w1 ==
                      garner_192(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w1 &&
                  garner_192_fast(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w2 ==
                      garner_192(P1 - 1ULL, P2 - 1ULL, P3 - 1ULL).w2,
              "garner fast vs reference mismatch on P-1");

} // namespace fib::common
