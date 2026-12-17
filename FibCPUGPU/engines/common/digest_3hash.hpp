#pragma once

#include "pow10_inv_tbl.hpp"
#include "primes_3p64.hpp"
#include "protocol_jsonl.hpp"

#include <algorithm>
#include <array>
#include <cstdint>
#include <string>
#include <utility>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Canonical Steele-Lea-Flood SplitMix64, 3-Hash Topological Digest, and
// carry-safe Modular Arithmetic (`2^64`, `10^9+7`, `2^61-1`, `crt2x32`, custom M>=2).
// -----------------------------------------------------------------------------

[[nodiscard]] FIB_HD constexpr u64 splitmix64(u64 x) noexcept {
    u64 z = x + 0x9e3779b97f4a7c15ULL;
    z = (z ^ (z >> 30U)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27U)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31U);
}

struct Digest3Hash {
    u64 xor64 = 0ULL;
    u64 sum64 = 0ULL;
    u64 indexed_mix_xor64 = 0ULL;

    void add_term(u64 k, u64 val) noexcept {
        xor64 ^= val;
        sum64 += val;
        indexed_mix_xor64 ^= splitmix64(k ^ splitmix64(val));
    }

    void merge(const Digest3Hash& other) noexcept {
        xor64 ^= other.xor64;
        sum64 += other.sum64;
        indexed_mix_xor64 ^= other.indexed_mix_xor64;
    }

    [[nodiscard]] static std::string hex16(u64 v) {
        static constexpr char HEX[] = "0123456789abcdef";
        char buf[17]{};
        for (int i = 15; i >= 0; --i) {
            buf[i] = HEX[v & 0x0fULL];
            v >>= 4U;
        }
        return std::string(buf, 16ULL);
    }

    [[nodiscard]] std::array<std::string, 3> hex_triplet() const {
        return {hex16(xor64), hex16(sum64), hex16(indexed_mix_xor64)};
    }
};

[[nodiscard]] inline u64 digest_val_from_limbs(u64 bitlen, const u64* limbs, size_t len) noexcept {
    if (bitlen == 0ULL) {
        return 0ULL;
    }
    u64 acc = splitmix64(bitlen);
    for (size_t i = 0ULL; i < len; ++i) {
        acc ^= splitmix64(static_cast<u64>(i) ^ splitmix64(limbs[i]));
    }
    return acc;
}

// Canonical sci-stream 64-bit projection (GM-STREAM-03):
//   P <= 18:      q_k ^ (e10_k * 0x9e3779b97f4a7c15ULL)
//   19 <= P <= 34: splitmix64(q_hi) ^ q_lo ^ (e10_k * 0x9e3779b97f4a7c15ULL)
[[nodiscard]] FIB_HD inline u64 digest_val_from_sci(detail::SciU128 q, u64 e10, int precision) noexcept {
    u64 salt = e10 * 0x9e3779b97f4a7c15ULL;
    if (precision <= 18) {
        return q.lo ^ salt;
    }
    return splitmix64(q.hi) ^ q.lo ^ salt;
}

// -----------------------------------------------------------------------------
// FIBM v1 Moduli & Carry-Safe Modular Arithmetic (handles custom M > 2^63)
// -----------------------------------------------------------------------------

enum class ModulusKind : uint8_t {
    Custom = 0,
    Pow2_64 = 1,
    Prime1e9p7 = 2,
    Mersenne61 = 3,
    CRT2x32 = 4,
};

inline constexpr u64 kMod1e9p7 = 1000000007ULL;
inline constexpr u64 kModCRTSecond = 998244353ULL;
inline constexpr u64 kModMers61 = (1ULL << 61U) - 1ULL;
inline constexpr u64 kModValCRT2x32 = 0x3b9aca073b800001ULL;

struct ModulusSpec {
    ModulusKind kind = ModulusKind::Pow2_64;
    u64 value = 0ULL; // 0 for 2^64, canonical value otherwise
    uint8_t word_bytes = 8U;
};

[[nodiscard]] inline bool parse_modulus_spec(const std::string& raw, ModulusSpec& out) noexcept {
    if (raw == "2^64") {
        out = {ModulusKind::Pow2_64, 0ULL, 8U};
        return true;
    }
    if (raw == "10^9+7") {
        out = {ModulusKind::Prime1e9p7, kMod1e9p7, 4U};
        return true;
    }
    if (raw == "2^61-1") {
        out = {ModulusKind::Mersenne61, kModMers61, 8U};
        return true;
    }
    if (raw == "crt2x32") {
        out = {ModulusKind::CRT2x32, kModValCRT2x32, 8U};
        return true;
    }
    u64 v = 0ULL;
    if (!parse_strict_u64(raw, v) || v < 2ULL) {
        return false;
    }
    if (v == kMod1e9p7) {
        out = {ModulusKind::Prime1e9p7, kMod1e9p7, 4U};
        return true;
    }
    if (v == kModMers61) {
        out = {ModulusKind::Mersenne61, kModMers61, 8U};
        return true;
    }
    uint8_t wb = (v <= 4294967296ULL) ? 4U : 8U;
    out = {ModulusKind::Custom, v, wb};
    return true;
}

[[nodiscard]] FIB_HD inline u64 add_mod_u64(u64 a, u64 b, u64 m) noexcept {
    u128 s = static_cast<u128>(a) + static_cast<u128>(b);
    if (s >= static_cast<u128>(m)) {
        s -= static_cast<u128>(m);
    }
    return static_cast<u64>(s);
}

[[nodiscard]] FIB_HD inline u64 sub_mod_u64(u64 a, u64 b, u64 m) noexcept {
    return (a >= b) ? (a - b) : (a + (m - b));
}

[[nodiscard]] FIB_HD inline u64 mul_mod_u64(u64 a, u64 b, u64 m) noexcept {
#ifdef __CUDA_ARCH__
    if (m <= 0xffffffffULL) {
        return (a * b) % m;
    }
    u64 res = 0ULL;
    u64 x = a % m;
    u64 y = b;
    while (y > 0ULL) {
        if ((y & 1ULL) != 0ULL) {
            res = add_mod_u64(res, x, m);
        }
        x = add_mod_u64(x, x, m);
        y >>= 1U;
    }
    return res;
#else
    return static_cast<u64>((static_cast<u128>(a) * static_cast<u128>(b)) % static_cast<u128>(m));
#endif
}

[[nodiscard]] FIB_HD inline u64 add_mod_mers61(u64 a, u64 b) noexcept {
    u64 s = a + b;
    if (s >= kModMers61) {
        s -= kModMers61;
    }
    return s;
}

[[nodiscard]] FIB_HD inline u64 mul_mod_mers61(u64 a, u64 b) noexcept {
    u128 p = static_cast<u128>(a) * static_cast<u128>(b);
    u64 lo = static_cast<u64>(p) & kModMers61;
    u64 hi = static_cast<u64>(p >> 61U);
    u64 s = lo + hi;
    if (s >= kModMers61) {
        s -= kModMers61;
    }
    return s;
}

[[nodiscard]] FIB_HD inline u64 pack_crt2x32(u64 r1, u64 r2) noexcept {
    return ((r1 & 0xffffffffULL) << 32U) | (r2 & 0xffffffffULL);
}

[[nodiscard]] FIB_HD inline u64 add_crt2x32(u64 a, u64 b) noexcept {
    u64 a1 = a >> 32U;
    u64 b1 = b >> 32U;
    u64 s1 = a1 + b1;
    if (s1 >= kMod1e9p7) {
        s1 -= kMod1e9p7;
    }
    u64 a2 = a & 0xffffffffULL;
    u64 b2 = b & 0xffffffffULL;
    u64 s2 = a2 + b2;
    if (s2 >= kModCRTSecond) {
        s2 -= kModCRTSecond;
    }
    return (s1 << 32U) | s2;
}

FIB_HD inline void fib_pair_mod_custom_out(u64 n, u64 m, u64& out_fk, u64& out_fk1) noexcept {
    if (n == 0ULL) {
        out_fk = 0ULL;
        out_fk1 = 1ULL % m;
        return;
    }
    u64 fk = 0ULL;
    u64 fk1 = 1ULL % m;
    int top_bit = 63 - detail::clz64_hd(n);
    for (int bit = top_bit; bit >= 0; --bit) {
        u64 two_fk1 = add_mod_u64(fk1, fk1, m);
        u64 diff = sub_mod_u64(two_fk1, fk, m);
        u64 c = mul_mod_u64(fk, diff, m);
        u64 d = add_mod_u64(mul_mod_u64(fk, fk, m), mul_mod_u64(fk1, fk1, m), m);
        if (((n >> bit) & 1ULL) != 0ULL) {
            fk = d;
            fk1 = add_mod_u64(c, d, m);
        } else {
            fk = c;
            fk1 = d;
        }
    }
    out_fk = fk;
    out_fk1 = fk1;
}

[[nodiscard]] inline std::pair<u64, u64> fib_pair_mod_custom(u64 n, u64 m) noexcept {
    u64 fk = 0ULL, fk1 = 0ULL;
    fib_pair_mod_custom_out(n, m, fk, fk1);
    return {fk, fk1};
}

FIB_HD inline void fib_pair_mod_2p64_out(u64 n, u64& out_fk, u64& out_fk1) noexcept {
    if (n == 0ULL) {
        out_fk = 0ULL;
        out_fk1 = 1ULL;
        return;
    }
    u64 fk = 0ULL;
    u64 fk1 = 1ULL;
    int top_bit = 63 - detail::clz64_hd(n);
    for (int bit = top_bit; bit >= 0; --bit) {
        u64 c = fk * (2ULL * fk1 - fk);
        u64 d = fk * fk + fk1 * fk1;
        if (((n >> bit) & 1ULL) != 0ULL) {
            fk = d;
            fk1 = c + d;
        } else {
            fk = c;
            fk1 = d;
        }
    }
    out_fk = fk;
    out_fk1 = fk1;
}

[[nodiscard]] inline std::pair<u64, u64> fib_pair_mod_2p64(u64 n) noexcept {
    u64 fk = 0ULL, fk1 = 0ULL;
    fib_pair_mod_2p64_out(n, fk, fk1);
    return {fk, fk1};
}

FIB_HD inline void fib_pair_mod_mers61_out(u64 n, u64& out_fk, u64& out_fk1) noexcept {
    if (n == 0ULL) {
        out_fk = 0ULL;
        out_fk1 = 1ULL;
        return;
    }
    u64 fk = 0ULL;
    u64 fk1 = 1ULL;
    int top_bit = 63 - detail::clz64_hd(n);
    for (int bit = top_bit; bit >= 0; --bit) {
        u64 two_fk1 = add_mod_mers61(fk1, fk1);
        u64 diff = sub_mod_u64(two_fk1, fk, kModMers61);
        u64 c = mul_mod_mers61(fk, diff);
        u64 d = add_mod_mers61(mul_mod_mers61(fk, fk), mul_mod_mers61(fk1, fk1));
        if (((n >> bit) & 1ULL) != 0ULL) {
            fk = d;
            fk1 = add_mod_mers61(c, d);
        } else {
            fk = c;
            fk1 = d;
        }
    }
    out_fk = fk;
    out_fk1 = fk1;
}

[[nodiscard]] inline std::pair<u64, u64> fib_pair_mod_mers61(u64 n) noexcept {
    u64 fk = 0ULL, fk1 = 0ULL;
    fib_pair_mod_mers61_out(n, fk, fk1);
    return {fk, fk1};
}

FIB_HD inline void fib_pair_mod_spec_out(u64 n, const ModulusSpec& spec, u64& out_fk,
                                         u64& out_fk1) noexcept {
    switch (spec.kind) {
    case ModulusKind::Pow2_64:
        fib_pair_mod_2p64_out(n, out_fk, out_fk1);
        return;
    case ModulusKind::Prime1e9p7:
        fib_pair_mod_custom_out(n, kMod1e9p7, out_fk, out_fk1);
        return;
    case ModulusKind::Mersenne61:
        fib_pair_mod_mers61_out(n, out_fk, out_fk1);
        return;
    case ModulusKind::CRT2x32: {
        u64 a1 = 0ULL, b1 = 0ULL, a2 = 0ULL, b2 = 0ULL;
        fib_pair_mod_custom_out(n, kMod1e9p7, a1, b1);
        fib_pair_mod_custom_out(n, kModCRTSecond, a2, b2);
        out_fk = pack_crt2x32(a1, a2);
        out_fk1 = pack_crt2x32(b1, b2);
        return;
    }
    case ModulusKind::Custom:
    default:
        fib_pair_mod_custom_out(n, spec.value, out_fk, out_fk1);
        return;
    }
}

[[nodiscard]] inline std::pair<u64, u64> fib_pair_mod_spec(u64 n, const ModulusSpec& spec) noexcept {
    u64 fk = 0ULL, fk1 = 0ULL;
    fib_pair_mod_spec_out(n, spec, fk, fk1);
    return {fk, fk1};
}

[[nodiscard]] FIB_HD inline u64 mod_add_step(u64 a, u64 b, const ModulusSpec& spec) noexcept {
    switch (spec.kind) {
    case ModulusKind::Pow2_64:
        return a + b;
    case ModulusKind::Prime1e9p7: {
        u64 s = a + b;
        if (s >= kMod1e9p7) {
            s -= kMod1e9p7;
        }
        return s;
    }
    case ModulusKind::Mersenne61:
        return add_mod_mers61(a, b);
    case ModulusKind::CRT2x32:
        return add_crt2x32(a, b);
    case ModulusKind::Custom:
    default:
        return add_mod_u64(a, b, spec.value);
    }
}

} // namespace fib::common
