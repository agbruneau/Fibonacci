#pragma once

#include <cstdint>
#include <stdexcept>

#ifdef __CUDACC__
#define TITAN_HD __host__ __device__
#else
#define TITAN_HD
#endif

namespace titan::common {

using u8 = std::uint8_t;
using u32 = std::uint32_t;
using u64 = std::uint64_t;
using i64 = std::int64_t;
using u128 = unsigned __int128;
using i128 = __int128;

// Solinas-Montgomery 3x64-bit NTT prime triad (direct base 2^64).
inline constexpr u64 P1 = 0xffffffff00000001ULL;  // 2^64 - 2^32 + 1 (Goldilocks)
inline constexpr u64 EPS1 = 0x00000000ffffffffULL;
inline constexpr u64 G1 = 7ULL;
inline constexpr u32 TWO_ADICITY_1 = 32U;

inline constexpr u64 P2 = 0xffffff0000000001ULL;  // 2^64 - 2^40 + 1
inline constexpr u64 EPS2 = 0x000000ffffffffffULL;
inline constexpr u64 G2 = 19ULL;
inline constexpr u64 P2_NINV = 0xfffffeffffffffffULL;  // -P2^{-1} mod 2^64
inline constexpr u64 P2_R2 = 0x00fffdffffff0001ULL;    // (2^64)^2 mod P2
inline constexpr u32 TWO_ADICITY_2 = 40U;

inline constexpr u64 P3 = 0xffffff0f00000001ULL;  // 2^64 - 241 * 2^32 + 1
inline constexpr u64 EPS3 = 0x000000f0ffffffffULL;
inline constexpr u64 G3 = 7ULL;
inline constexpr u64 P3_NINV = 0xffffff0effffffffULL;  // -P3^{-1} mod 2^64
inline constexpr u64 P3_R2 = 0x00d593eeffff1d20ULL;    // (2^64)^2 mod P3
inline constexpr u32 TWO_ADICITY_3 = 32U;

inline constexpr u64 MAX_15SMOOTH_NTT_LEN = 15ULL << 32U;  // 64,424,509,440

// Compile-time algebraic invariants for the triad.
static_assert(static_cast<u64>(0ULL - P2 * P2_NINV) == 1ULL,
              "P2_NINV must satisfy -P2^{-1} mod 2^64");
static_assert(static_cast<u64>(0ULL - P3 * P3_NINV) == 1ULL,
              "P3_NINV must satisfy -P3^{-1} mod 2^64");
static_assert((P1 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL &&
                  (P2 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL &&
                  (P3 - 1ULL) % MAX_15SMOOTH_NTT_LEN == 0ULL,
              "All three primes must support 15-smooth NTT lengths up to 15 * 2^32");
static_assert(P1 > (1ULL << 63U) && P2 > (1ULL << 63U) && P3 > (1ULL << 63U),
              "All primes must exceed 2^63 so single subtraction reduces any u64");
static_assert(static_cast<u64>((static_cast<u128>(EPS2) * static_cast<u128>(EPS2)) %
                               static_cast<u128>(P2)) == P2_R2,
              "P2_R2 must equal (2^64)^2 mod P2");
static_assert(static_cast<u64>((static_cast<u128>(EPS3) * static_cast<u128>(EPS3)) %
                               static_cast<u128>(P3)) == P3_R2,
              "P3_R2 must equal (2^64)^2 mod P3");

template <u64 P>
TITAN_HD inline constexpr u64 reduce_u64(u64 x) noexcept {
    return (x >= P) ? (x - P) : x;
}

template <u64 P>
TITAN_HD inline constexpr u64 add_mod(u64 a, u64 b) noexcept {
    const u64 diff = P - b;
    return (a >= diff) ? (a - diff) : (a + b);
}

template <u64 P>
TITAN_HD inline constexpr u64 sub_mod(u64 a, u64 b) noexcept {
    return (a >= b) ? (a - b) : (a + (P - b));
}

// Exact division-free Goldilocks reduction for any u128 using
// 2^64 == 2^32 - 1 (mod P1) and 2^96 == -1 (mod P1).
TITAN_HD inline constexpr u64 reduce_p1(u128 x) noexcept {
    const u64 x_lo = static_cast<u64>(x);
    const u64 x_hi64 = static_cast<u64>(x >> 64U);
    const u64 x_mid = x_hi64 & 0xffffffffULL;
    const u64 x_hi = x_hi64 >> 32U;

    u64 d = x_lo - x_hi;
    if (x_lo < x_hi) {
        d -= EPS1;
    }

    const u64 t = (x_mid << 32U) - x_mid;
    u64 s = d + t;
    if (s < d) {
        // Wrap around 2^64; since s <= 2^64 - 2^33, s + EPS1 < P1 cannot wrap again.
        s += EPS1;
    } else if (s >= P1) {
        s -= P1;
    }
    return s;
}

TITAN_HD inline constexpr u64 mul_mod_p1(u64 a, u64 b) noexcept {
    return reduce_p1(static_cast<u128>(a) * static_cast<u128>(b));
}

// Exact division-free 64-bit Montgomery multiplication (a * b * 2^{-64} mod P).
// Requires a < P, b < P and -P * NINV == 1 (mod 2^64).
template <u64 P, u64 NINV>
TITAN_HD inline constexpr u64 mul_mont_c128(u64 a, u64 b) noexcept {
    const u128 t = static_cast<u128>(a) * static_cast<u128>(b);
    const u64 t_lo = static_cast<u64>(t);
    const u64 t_hi = static_cast<u64>(t >> 64U);
    const u64 m = t_lo * NINV;
    const u128 mp = static_cast<u128>(m) * static_cast<u128>(P);
    const u64 mp_hi = static_cast<u64>(mp >> 64U);
    // t_lo + mp_lo is divisible by 2^64, so low carry is 1 iff t_lo != 0.
    const u128 u = static_cast<u128>(t_hi) + static_cast<u128>(mp_hi) +
                   static_cast<u128>(t_lo != 0ULL ? 1ULL : 0ULL);
    return (u >= static_cast<u128>(P)) ? static_cast<u64>(u - static_cast<u128>(P))
                                       : static_cast<u64>(u);
}

template <u64 P, u64 NINV, u64 R2>
TITAN_HD inline constexpr u64 to_mont(u64 a) noexcept {
    return mul_mont_c128<P, NINV>(reduce_u64<P>(a), R2);
}

template <u64 P, u64 NINV>
TITAN_HD inline constexpr u64 from_mont(u64 a) noexcept {
    return mul_mont_c128<P, NINV>(a, 1ULL);
}

template <u64 P>
TITAN_HD inline constexpr u64 pow_mod(u64 base, u64 exp) noexcept {
    if constexpr (P == P1) {
        u64 res = 1ULL;
        u64 cur = reduce_u64<P1>(base);
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = mul_mod_p1(res, cur);
            }
            cur = mul_mod_p1(cur, cur);
            exp >>= 1U;
        }
        return res;
    } else if constexpr (P == P2) {
        u64 res = to_mont<P2, P2_NINV, P2_R2>(1ULL);
        u64 cur = to_mont<P2, P2_NINV, P2_R2>(base);
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = mul_mont_c128<P2, P2_NINV>(res, cur);
            }
            cur = mul_mont_c128<P2, P2_NINV>(cur, cur);
            exp >>= 1U;
        }
        return from_mont<P2, P2_NINV>(res);
    } else if constexpr (P == P3) {
        u64 res = to_mont<P3, P3_NINV, P3_R2>(1ULL);
        u64 cur = to_mont<P3, P3_NINV, P3_R2>(base);
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = mul_mont_c128<P3, P3_NINV>(res, cur);
            }
            cur = mul_mont_c128<P3, P3_NINV>(cur, cur);
            exp >>= 1U;
        }
        return from_mont<P3, P3_NINV>(res);
    } else {
        u64 res = 1ULL;
        u64 cur = base % P;
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = static_cast<u64>((static_cast<u128>(res) * static_cast<u128>(cur)) %
                                       static_cast<u128>(P));
            }
            cur = static_cast<u64>((static_cast<u128>(cur) * static_cast<u128>(cur)) %
                                   static_cast<u128>(P));
            exp >>= 1U;
        }
        return res;
    }
}

template <u64 P>
TITAN_HD inline constexpr u64 inv_mod(u64 a) noexcept {
    return pow_mod<P>(a, P - 2ULL);
}

template <int PrimeIdx>
struct PrimeTraits;

template <>
struct PrimeTraits<0> {
    static constexpr u64 P = P1;
    static constexpr u64 G = G1;
    static constexpr bool IS_MONT = false;
    static constexpr u64 ONE = 1ULL;

    TITAN_HD static constexpr u64 to_domain(u64 x) noexcept { return reduce_u64<P1>(x); }
    TITAN_HD static constexpr u64 from_domain(u64 x) noexcept { return x; }
    TITAN_HD static constexpr u64 mul(u64 a, u64 b) noexcept { return mul_mod_p1(a, b); }
    TITAN_HD static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P1>(a, b); }
    TITAN_HD static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P1>(a, b); }
};

template <>
struct PrimeTraits<1> {
    static constexpr u64 P = P2;
    static constexpr u64 G = G2;
    static constexpr u64 NINV = P2_NINV;
    static constexpr u64 R2 = P2_R2;
    static constexpr bool IS_MONT = true;
    static constexpr u64 ONE = to_mont<P2, P2_NINV, P2_R2>(1ULL);

    TITAN_HD static constexpr u64 to_domain(u64 x) noexcept {
        return to_mont<P2, P2_NINV, P2_R2>(x);
    }
    TITAN_HD static constexpr u64 from_domain(u64 x) noexcept {
        return from_mont<P2, P2_NINV>(x);
    }
    TITAN_HD static constexpr u64 mul(u64 a, u64 b) noexcept {
        return mul_mont_c128<P2, P2_NINV>(a, b);
    }
    TITAN_HD static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P2>(a, b); }
    TITAN_HD static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P2>(a, b); }
};

template <>
struct PrimeTraits<2> {
    static constexpr u64 P = P3;
    static constexpr u64 G = G3;
    static constexpr u64 NINV = P3_NINV;
    static constexpr u64 R2 = P3_R2;
    static constexpr bool IS_MONT = true;
    static constexpr u64 ONE = to_mont<P3, P3_NINV, P3_R2>(1ULL);

    TITAN_HD static constexpr u64 to_domain(u64 x) noexcept {
        return to_mont<P3, P3_NINV, P3_R2>(x);
    }
    TITAN_HD static constexpr u64 from_domain(u64 x) noexcept {
        return from_mont<P3, P3_NINV>(x);
    }
    TITAN_HD static constexpr u64 mul(u64 a, u64 b) noexcept {
        return mul_mont_c128<P3, P3_NINV>(a, b);
    }
    TITAN_HD static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P3>(a, b); }
    TITAN_HD static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P3>(a, b); }
};

TITAN_HD inline constexpr bool is_15smooth_ntt_len(u64 m) noexcept {
    if (m == 0ULL || m > MAX_15SMOOTH_NTT_LEN) {
        return false;
    }
    u64 r = m;
    u32 twos = 0U;
    while ((r & 1ULL) == 0ULL) {
        r >>= 1U;
        ++twos;
    }
    return twos <= 32U && (r == 1ULL || r == 3ULL || r == 5ULL || r == 15ULL);
}

template <int PrimeIdx>
inline u64 primitive_root_15smooth(u64 m, bool inverse) {
    using T = PrimeTraits<PrimeIdx>;
    if (!is_15smooth_ntt_len(m)) {
        throw std::invalid_argument("NTT length is not a valid 15-smooth length <= 15*2^32");
    }
    if (m == 1ULL) {
        return 1ULL;
    }
    const u64 w = pow_mod<T::P>(T::G, (T::P - 1ULL) / m);
    return inverse ? inv_mod<T::P>(w) : w;
}

}  // namespace titan::common
