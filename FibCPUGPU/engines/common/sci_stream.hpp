#pragma once

#include "digest_3hash.hpp"
#include "pow10_inv_tbl.hpp"

#include <algorithm>
#include <array>
#include <cstdint>
#include <cstring>
#include <string>
#include <utility>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Decimal-ready Fixed-Point `sci-stream` engine (PRD §3.5 / GM-STREAM-01..02)
//   - Pre-flight hard bound: N <= 5,260,000,000,000 (e10 < 2^40)
//   - Exact prefix u256 for n in [0..250]
//   - Fast Q64.64 (u128, E_BOUND = 2^22) for P <= 18
//   - High-precision Q116.76 (u192, E_BOUND = 2^24) for 19 <= P <= 34
//   - Anchor BigFloat<4> (256-bit) + INV_POW10_2J every L_anchor = 65536 steps
//   - Magic /10 multiplication (`0xcccccccccccccccdULL`) without hardware div
//   - Deterministic `__attribute__((noinline))` tiebreak_bf512 (`BigFloat<8>`, 512-bit)
// -----------------------------------------------------------------------------

inline constexpr uint64_t kMagicDiv10Recip67 = 0xcccccccccccccccdULL;
inline constexpr uint64_t kQ64EBound = 1ULL << 22U;
inline constexpr uint64_t kQ116EBound = 1ULL << 24U;

namespace detail {

struct U256 {
    uint64_t w[4]{};
};

[[nodiscard]] FIB_HD constexpr bool u256_is_zero(const U256& a) noexcept {
    return (a.w[0] | a.w[1] | a.w[2] | a.w[3]) == 0ULL;
}

[[nodiscard]] FIB_HD constexpr int u256_cmp(const U256& a, const U256& b) noexcept {
    for (int i = 3; i >= 0; --i) {
        if (a.w[i] != b.w[i]) {
            return (a.w[i] < b.w[i]) ? -1 : 1;
        }
    }
    return 0;
}

[[nodiscard]] FIB_HD constexpr U256 u256_add(const U256& a, const U256& b) noexcept {
    U256 r{};
    __uint128_t c = 0U;
    for (int i = 0; i < 4; ++i) {
        __uint128_t s = static_cast<__uint128_t>(a.w[i]) + b.w[i] + c;
        r.w[i] = static_cast<uint64_t>(s);
        c = s >> 64;
    }
    return r;
}

[[nodiscard]] FIB_HD constexpr U256 u256_sub(const U256& a, const U256& b) noexcept {
    U256 r{};
    uint64_t borrow = 0ULL;
    for (int i = 0; i < 4; ++i) {
        __uint128_t sub = static_cast<__uint128_t>(b.w[i]) + borrow;
        if (static_cast<__uint128_t>(a.w[i]) >= sub) {
            r.w[i] = static_cast<uint64_t>(static_cast<__uint128_t>(a.w[i]) - sub);
            borrow = 0ULL;
        } else {
            r.w[i] =
                static_cast<uint64_t>((static_cast<__uint128_t>(1ULL) << 64) + a.w[i] - sub);
            borrow = 1ULL;
        }
    }
    return r;
}

[[nodiscard]] FIB_HD constexpr U256 u256_mul64(const U256& a, uint64_t k) noexcept {
    U256 r{};
    uint64_t carry = 0ULL;
    for (int i = 0; i < 4; ++i) {
        __uint128_t p = static_cast<__uint128_t>(a.w[i]) * k + carry;
        r.w[i] = static_cast<uint64_t>(p);
        carry = static_cast<uint64_t>(p >> 64);
    }
    return r;
}

[[nodiscard]] FIB_HD inline uint32_t u256_bitlen(const U256& a) noexcept {
    for (int i = 3; i >= 0; --i) {
        if (a.w[i] != 0ULL) {
            return static_cast<uint32_t>(i * 64) +
                   static_cast<uint32_t>(64U - static_cast<uint32_t>(clz64_hd(a.w[i])));
        }
    }
    return 0U;
}

[[nodiscard]] FIB_HD inline U256 u256_pow10(uint64_t exp) noexcept {
    U256 r{};
    r.w[0] = 1ULL;
    for (uint64_t i = 0ULL; i < exp; ++i) {
        r = u256_mul64(r, 10ULL);
    }
    return r;
}

FIB_HD inline void u256_divmod_out(const U256& a, const U256& d, U256& q, U256& r) noexcept {
    q = U256{};
    r = U256{};
    uint32_t bl = u256_bitlen(a);
    for (int bit = static_cast<int>(bl) - 1; bit >= 0; --bit) {
        uint64_t carry = (a.w[bit / 64] >> (bit % 64)) & 1ULL;
        for (int i = 0; i < 4; ++i) {
            uint64_t nc = r.w[i] >> 63U;
            r.w[i] = (r.w[i] << 1U) | carry;
            carry = nc;
        }
        if (u256_cmp(r, d) >= 0) {
            r = u256_sub(r, d);
            q.w[bit / 64] |= (1ULL << (bit % 64));
        }
    }
}

[[nodiscard]] inline std::pair<U256, U256> u256_divmod(const U256& a, const U256& d) noexcept {
    U256 q{}, r{};
    u256_divmod_out(a, d, q, r);
    return {q, r};
}

// Convert exact U256 F(n) (for n <= 250) into canonical decimal mantissa q_k and post-rounding e_out.
FIB_HD inline void u256_to_sci_qe(const U256& x, int precision, SciU128& out_q,
                                  uint64_t& out_e) noexcept {
    if (u256_is_zero(x)) {
        out_q = {0ULL, 0ULL};
        out_e = 0ULL;
        return;
    }
    uint32_t bl = u256_bitlen(x);
    uint64_t e = mulhi64(static_cast<uint64_t>(bl - 1U), kLog10TwoFrac64);
    U256 p_e = u256_pow10(e);
    U256 p_ep1 = u256_mul64(p_e, 10ULL);
    while (u256_cmp(x, p_ep1) >= 0) {
        ++e;
        p_e = p_ep1;
        p_ep1 = u256_mul64(p_e, 10ULL);
    }
    while (e > 0ULL && u256_cmp(x, p_e) < 0) {
        --e;
        p_e = u256_pow10(e);
    }

    const SciU128* p10_u128 = pow10_u128_table();
    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    SciU128 mant{};
    if (e <= p_minus1) {
        // Since e <= p_minus1 <= 33, x < 10^34 < 2^114 fits cleanly in SciU128.
        SciU128 xu128{x.w[1], x.w[0]};
        mant = sci_u128_mul(xu128, p10_u128[p_minus1 - e]);
    } else {
        U256 d = u256_pow10(e - p_minus1);
        U256 q{}, r{};
        u256_divmod_out(x, d, q, r);
        U256 two_r = u256_mul64(r, 2ULL);
        int cmp = u256_cmp(two_r, d);
        mant = {q.w[1], q.w[0]};
        if (cmp > 0 || (cmp == 0 && (mant.lo & 1ULL) == 1ULL)) {
            mant = sci_u128_add(mant, {0ULL, 1ULL});
        }
        if (sci_u128_cmp(mant, p10_u128[static_cast<size_t>(precision)]) == 0) {
            mant = p10_u128[static_cast<size_t>(precision - 1)];
            ++e;
        }
    }
    out_q = mant;
    out_e = e;
}

[[nodiscard]] FIB_HD inline uint64_t div10_step56(uint64_t rem, uint64_t chunk,
                                                  uint64_t& q_out) noexcept {
    uint64_t cur = (rem << 56U) | chunk; // < 10 * 2^56 < 2^60 < 2^63
    uint64_t q = static_cast<uint64_t>(
        (static_cast<__uint128_t>(cur) * kMagicDiv10Recip67) >> 67U);
    q_out = q;
    return cur - 10ULL * q;
}

// Fast hardware-div-free magic `/ 10` on u128 (Q64.64) using 56-bit chunks + round-to-nearest.
[[nodiscard]] FIB_HD inline __uint128_t div10_round_u128(__uint128_t v) noexcept {
    // Add 5 for nearest rounding without overflow (y_cur, y_next <= 10^19 * 2^64 << 2^128).
    __uint128_t a = v + 5U;
    uint64_t c2 = static_cast<uint64_t>(a >> 112U);
    uint64_t c1 = static_cast<uint64_t>((a >> 56U) & 0x00ffffffffffffffULL);
    uint64_t c0 = static_cast<uint64_t>(a & 0x00ffffffffffffffULL);

    uint64_t q2 = 0ULL, q1 = 0ULL, q0 = 0ULL;
    uint64_t r = div10_step56(0ULL, c2, q2);
    r = div10_step56(r, c1, q1);
    (void)div10_step56(r, c0, q0);
    return (static_cast<__uint128_t>(q2) << 112U) | (static_cast<__uint128_t>(q1) << 56U) |
           static_cast<__uint128_t>(q0);
}

// Fast 2-step magic `/ 10` on u128 when P <= 14 (y_cur, y_nxt < 2.62e14 * 2^64 < 2^112 => c2 == 0).
[[nodiscard]] FIB_HD inline __uint128_t div10_round_u128_p14(__uint128_t v) noexcept {
    __uint128_t a = v + 5U;
    uint64_t c1 = static_cast<uint64_t>(a >> 56U);
    uint64_t c0 = static_cast<uint64_t>(a & 0x00ffffffffffffffULL);

    uint64_t q1 = 0ULL, q0 = 0ULL;
    uint64_t r = div10_step56(0ULL, c1, q1);
    (void)div10_step56(r, c0, q0);
    return (static_cast<__uint128_t>(q1) << 56U) | static_cast<__uint128_t>(q0);
}

[[nodiscard]] FIB_HD constexpr bool near_half_q64(uint64_t frac) noexcept {
    return (frac - ((1ULL << 63U) - kQ64EBound)) <= (2ULL * kQ64EBound);
}

struct Q192 {
    uint64_t w[3]{}; // little-endian 192 bits: 76 fractional bits, 116 integer bits
};

[[nodiscard]] FIB_HD inline Q192 q192_add(const Q192& a, const Q192& b) noexcept {
    Q192 r{};
    __uint128_t c = 0U;
    for (int i = 0; i < 3; ++i) {
        __uint128_t s = static_cast<__uint128_t>(a.w[i]) + b.w[i] + c;
        r.w[i] = static_cast<uint64_t>(s);
        c = s >> 64;
    }
    return r;
}

[[nodiscard]] FIB_HD inline SciU128 q192_int_part(const Q192& a) noexcept {
    // 76 fractional bits = 64 (w[0]) + 12 (w[1] & 0xfff)
    return {a.w[2] >> 12U, (a.w[1] >> 12U) | (a.w[2] << 52U)};
}

// Fast hardware-div-free magic `/ 10` on u192 (Q116.76) using 4 x 48-bit chunks + round-to-nearest.
[[nodiscard]] FIB_HD inline Q192 div10_round_q192(const Q192& v) noexcept {
    Q192 a = v;
    __uint128_t s0 = static_cast<__uint128_t>(a.w[0]) + 5U;
    a.w[0] = static_cast<uint64_t>(s0);
    __uint128_t s1 = static_cast<__uint128_t>(a.w[1]) + static_cast<uint64_t>(s0 >> 64);
    a.w[1] = static_cast<uint64_t>(s1);
    a.w[2] += static_cast<uint64_t>(s1 >> 64);

    uint64_t c[4] = {
        a.w[0] & 0x0000ffffffffffffULL,
        ((a.w[1] & 0xffffffffULL) << 16U) | (a.w[0] >> 48U),
        ((a.w[2] & 0xffffULL) << 32U) | (a.w[1] >> 32U),
        a.w[2] >> 16U,
    };

    uint64_t q[4]{};
    uint64_t r = 0ULL;
    for (int i = 3; i >= 0; --i) {
        uint64_t cur = (r << 48U) | c[i]; // < 10 * 2^48 < 2^52 < 2^63
        uint64_t qi = static_cast<uint64_t>(
            (static_cast<__uint128_t>(cur) * kMagicDiv10Recip67) >> 67U);
        q[i] = qi;
        r = cur - 10ULL * qi;
    }

    Q192 out{};
    out.w[0] = q[0] | (q[1] << 48U);
    out.w[1] = (q[1] >> 16U) | (q[2] << 32U);
    out.w[2] = (q[2] >> 32U) | (q[3] << 16U);
    return out;
}

[[nodiscard]] FIB_HD inline uint64_t extract_scifloat_word_shifted(const SciFloat& f, int rsh,
                                                                   int total_bits,
                                                                   int word_idx) noexcept {
    int bit_base = rsh + word_idx * 64;
    if (bit_base >= total_bits || bit_base + 64 <= 0) {
        return 0ULL;
    }
    int w_lo = (bit_base >= 0) ? (bit_base / 64) : -1;
    unsigned int boff = (bit_base >= 0) ? static_cast<unsigned int>(bit_base % 64)
                                        : static_cast<unsigned int>(64 + (bit_base % 64));
    if (bit_base < 0) {
        w_lo = (bit_base - 63) / 64;
        if (boff == 64U) {
            boff = 0U;
        }
    }
    uint64_t lo = (w_lo >= 0 && w_lo < f.w) ? f.mant[w_lo] : 0ULL;
    uint64_t hi = (w_lo + 1 >= 0 && w_lo + 1 < f.w) ? f.mant[w_lo + 1] : 0ULL;
    if (boff == 0U) {
        return lo;
    }
    return (lo >> boff) | (hi << (64U - boff));
}

// Convert normalized SciFloat (`w` words) into fixed-point integer array (`3` words = 192 bits)
// scaled by `2^frac_bits` with round-to-nearest.
FIB_HD inline void scifloat_to_fixed_words(const SciFloat& f, int frac_bits,
                                           uint64_t out[3]) noexcept {
    out[0] = out[1] = out[2] = 0ULL;
    if (f.is_zero()) {
        return;
    }
    int total_bits = f.w * 64;
    int target_msb_pos = static_cast<int>(f.exp2) + frac_bits;
    int rsh = total_bits - target_msb_pos;
    if (rsh >= total_bits) {
        return;
    }

    out[0] = extract_scifloat_word_shifted(f, rsh, total_bits, 0);
    out[1] = extract_scifloat_word_shifted(f, rsh, total_bits, 1);
    out[2] = extract_scifloat_word_shifted(f, rsh, total_bits, 2);

    if (rsh >= 1 && rsh - 1 < total_bits) {
        int rb_w = (rsh - 1) / 64;
        int rb_b = (rsh - 1) % 64;
        if (((f.mant[rb_w] >> rb_b) & 1ULL) != 0ULL) {
            __uint128_t s0 = static_cast<__uint128_t>(out[0]) + 1U;
            out[0] = static_cast<uint64_t>(s0);
            __uint128_t s1 = static_cast<__uint128_t>(out[1]) + static_cast<uint64_t>(s0 >> 64);
            out[1] = static_cast<uint64_t>(s1);
            out[2] += static_cast<uint64_t>(s1 >> 64);
        }
    }
}

// Compute exact exponent e10 and anchor scaled values in fixed-point using BigFloat<W>.
// For n > 250, e10 >= 52 > P - 1 so `e10 >= precision - 1` always holds.
FIB_HD inline void resolve_bigfloat_scaled(const SciFloat& fk, const SciFloat& fk1, int w,
                                           int precision, uint64_t& out_e10,
                                           SciFloat& out_scaled_fk,
                                           SciFloat& out_scaled_fk1) noexcept {
    const Pow10Entry* p10_tbl = pow10_table_2j();
    const Pow10Entry* inv_tbl = inv_pow10_table_2j();
    uint64_t e = mulhi64(static_cast<uint64_t>(fk.exp2 - 1), kLog10TwoFrac64);
    for (int iter = 0; iter < 4; ++iter) {
        SciFloat pe_lo{}, pe_hi{}, pep1_lo{}, pep1_hi{};
        pow10_interval_out(p10_tbl, e, w, pe_lo, pe_hi);
        pow10_interval_out(p10_tbl, e + 1ULL, w, pep1_lo, pep1_hi);
        (void)pe_hi;
        (void)pep1_hi;
        if (sci_float_cmp(fk, pe_lo) < 0 && e > 0ULL) {
            --e;
            continue;
        }
        if (sci_float_cmp(fk, pep1_lo) >= 0) {
            ++e;
            continue;
        }
        break;
    }
    uint64_t scale_exp = e - static_cast<uint64_t>(precision - 1);
    SciFloat inv_lo{}, inv_hi{};
    pow10_interval_out(inv_tbl, scale_exp, w, inv_lo, inv_hi);
    (void)inv_hi;
    out_scaled_fk = sci_float_mul(fk, inv_lo, false);
    out_scaled_fk1 = sci_float_mul(fk1, inv_lo, false);
    out_e10 = e;
}

struct FixedWords3 {
    uint64_t w[3]{};
};

template <int W>
[[nodiscard]] FIB_HD inline uint64_t sfw_extract_word_shifted(const SciFloatW<W>& f, int rsh,
                                                              int total_bits,
                                                              int word_idx) noexcept {
    int bit_base = rsh + word_idx * 64;
    if (bit_base >= total_bits || bit_base + 64 <= 0) {
        return 0ULL;
    }
    int w_lo = (bit_base >= 0) ? (bit_base / 64) : -1;
    unsigned int boff = (bit_base >= 0) ? static_cast<unsigned int>(bit_base % 64)
                                        : static_cast<unsigned int>(64 + (bit_base % 64));
    if (bit_base < 0) {
        w_lo = (bit_base - 63) / 64;
        if (boff == 64U) {
            boff = 0U;
        }
    }
    uint64_t lo = (w_lo >= 0 && w_lo < W) ? sfw_get_word(f, w_lo) : 0ULL;
    uint64_t hi = (w_lo + 1 >= 0 && w_lo + 1 < W) ? sfw_get_word(f, w_lo + 1) : 0ULL;
    if (boff == 0U) {
        return lo;
    }
    return (lo >> boff) | (hi << (64U - boff));
}

template <int W>
[[nodiscard]] FIB_HD inline FixedWords3 sfw_to_fixed_words(const SciFloatW<W>& f,
                                                           int frac_bits) noexcept {
    FixedWords3 out{};
    if (f.is_zero()) {
        return out;
    }
    constexpr int kTotalBits = W * 64;
    int target_msb_pos = static_cast<int>(f.exp2) + frac_bits;
    int rsh = kTotalBits - target_msb_pos;
    if (rsh >= kTotalBits) {
        return out;
    }
    out.w[0] = sfw_extract_word_shifted(f, rsh, kTotalBits, 0);
    out.w[1] = sfw_extract_word_shifted(f, rsh, kTotalBits, 1);
    out.w[2] = sfw_extract_word_shifted(f, rsh, kTotalBits, 2);

    if (rsh >= 1 && rsh - 1 < kTotalBits) {
        int rb_w = (rsh - 1) / 64;
        int rb_b = (rsh - 1) % 64;
        if (((sfw_get_word(f, rb_w) >> rb_b) & 1ULL) != 0ULL) {
            __uint128_t s0 = static_cast<__uint128_t>(out.w[0]) + 1U;
            out.w[0] = static_cast<uint64_t>(s0);
            __uint128_t s1 = static_cast<__uint128_t>(out.w[1]) + static_cast<uint64_t>(s0 >> 64);
            out.w[1] = static_cast<uint64_t>(s1);
            out.w[2] += static_cast<uint64_t>(s1 >> 64);
        }
    }
    return out;
}

template <int W>
struct ScaledAnchorW {
    SciFloatW<W> fk{};
    SciFloatW<W> fk1{};
    uint64_t e10 = 0ULL;
};

template <int W>
[[nodiscard]] FIB_HD inline ScaledAnchorW<W> resolve_bigfloat_scaled_w(uint64_t k,
                                                                       int precision) noexcept {
    SciFloatPairW<W> fp = sfw_fib_pair<W>(k);
    const Pow10Entry* p10_tbl = pow10_table_2j();
    const Pow10Entry* inv_tbl = inv_pow10_table_2j();
    uint64_t e = mulhi64(static_cast<uint64_t>(fp.fk.exp2 - 1), kLog10TwoFrac64);
    for (int iter = 0; iter < 4; ++iter) {
        SciFloatW<W> pe_lo = sfw_pow10_bound<W>(p10_tbl, e, false);
        if (sfw_cmp(fp.fk, pe_lo) < 0 && e > 0ULL) {
            --e;
            continue;
        }
        SciFloatW<W> pep1_est = sfw_mul<W>(pe_lo, sfw_from_table<W>(p10_tbl, 0, false), false);
        if (fp.fk.exp2 == pep1_est.exp2 &&
            ((fp.fk.mant[W - 1] ^ pep1_est.mant[W - 1]) >> 32U) == 0ULL) {
            SciFloatW<W> pep1_lo = sfw_pow10_bound<W>(p10_tbl, e + 1ULL, false);
            if (sfw_cmp(fp.fk, pep1_lo) >= 0) {
                ++e;
                continue;
            }
        } else if (sfw_cmp(fp.fk, pep1_est) >= 0) {
            ++e;
            continue;
        }
        break;
    }
    uint64_t scale_exp = e - static_cast<uint64_t>(precision - 1);
    SciFloatW<W> inv_lo = sfw_pow10_bound<W>(inv_tbl, scale_exp, false);
    return {sfw_mul(fp.fk, inv_lo, false), sfw_mul(fp.fk1, inv_lo, false), e};
}

} // namespace detail

struct SciTermResult {
    detail::SciU128 q{};
    uint64_t e10 = 0ULL;
};

// Deterministic non-inlined 512-bit BigFloat<8> tie-break fallback for borderline
// half-way decimal fractions (`|frac(y_k) - 0.5| <= E_BOUND`).
// Returning by value avoids caller stack-frame allocations in CUDA kernels.
FIB_HD FIB_NOINLINE inline SciTermResult tiebreak_bf512(uint64_t k, int precision) noexcept {
    SciTermResult res{};
#ifndef __CUDA_ARCH__
    if (k <= 250ULL) {
        detail::U256 a{}, b{1ULL, 0ULL, 0ULL, 0ULL};
        for (uint64_t i = 0ULL; i < k; ++i) {
            detail::U256 nxt = detail::u256_add(a, b);
            a = b;
            b = nxt;
        }
        detail::u256_to_sci_qe(a, precision, res.q, res.e10);
        return res;
    }
#endif

    detail::SciFloatPairW<8> fp = detail::sfw_fib_pair<8>(k);
    const detail::Pow10Entry* p10_tbl = detail::pow10_table_2j();
    const detail::Pow10Entry* inv_tbl = detail::inv_pow10_table_2j();
    uint64_t e = detail::mulhi64(static_cast<uint64_t>(fp.fk.exp2 - 1), kLog10TwoFrac64);
    for (int iter = 0; iter < 4; ++iter) {
        detail::SciFloatW<8> pe_lo = detail::sfw_pow10_bound<8>(p10_tbl, e, false);
        if (detail::sfw_cmp(fp.fk, pe_lo) < 0 && e > 0ULL) {
            --e;
            continue;
        }
        detail::SciFloatW<8> pep1_lo = detail::sfw_pow10_bound<8>(p10_tbl, e + 1ULL, false);
        if (detail::sfw_cmp(fp.fk, pep1_lo) >= 0) {
            ++e;
            continue;
        }
        break;
    }
    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    detail::SciFloatW<8> inv_lo = detail::sfw_pow10_bound<8>(inv_tbl, e - p_minus1, false);
    detail::SciFloatW<8> y = detail::sfw_mul(fp.fk, inv_lo, false);

    // Extract rounded integer q from 512-bit scaled float y (1 <= y < 10^34 < 2^114).
    // sfw_to_fixed_words(y, 0) performs exact round-to-nearest-integer using bit 2^{-1}.
    detail::FixedWords3 fw = detail::sfw_to_fixed_words(y, 0);
    detail::SciU128 q{fw.w[1], fw.w[0]};
    const detail::SciU128* p10_u128 = detail::pow10_u128_table();
    if (detail::sci_u128_cmp(q, p10_u128[static_cast<size_t>(precision)]) >= 0) {
        q = p10_u128[static_cast<size_t>(precision - 1)];
        ++e;
    }
    res.q = q;
    res.e10 = e;
    return res;
}

FIB_NOINLINE inline void tiebreak_bf512(uint64_t k, int precision, detail::SciU128& out_q,
                                        uint64_t& out_e10) noexcept {
    SciTermResult res = tiebreak_bf512(k, precision);
    out_q = res.q;
    out_e10 = res.e10;
}

struct SciStreamStats {
    uint64_t count = 0ULL;
    uint64_t bf512_fallbacks = 0ULL;
    detail::SciU128 last_q{};
    uint64_t last_e10 = 0ULL;
    Digest3Hash digest{};
};

// Stream contiguous slice [slice_start .. slice_end] with P in [1..34].
// Calls `on_term(uint64_t k, detail::SciU128 q, uint64_t e_out) -> bool` on every term.
// Note: `e_out` is strictly the post-rounding canonical decimal exponent!
template <typename OnTerm>
inline bool run_sci_stream_slice(uint64_t slice_start, uint64_t slice_end, int precision,
                                 SciStreamStats& stats, OnTerm&& on_term,
                                 uint64_t forced_bf512_modulus = 0ULL) {
    if (slice_start > slice_end || precision < 1 || precision > 34 || slice_end > kMaxSciStreamN) {
        return false;
    }

    const detail::SciU128 p10_hi = detail::kPow10U128[static_cast<size_t>(precision)];
    const detail::SciU128 p10_lo = detail::kPow10U128[static_cast<size_t>(precision - 1)];

    auto emit_term = [&](uint64_t k, detail::SciU128 q, uint64_t e_out) -> bool {
        ++stats.count;
        stats.last_q = q;
        stats.last_e10 = e_out;
        stats.digest.add_term(k, digest_val_from_sci(q, e_out, precision));
        return on_term(k, q, e_out);
    };

    uint64_t k = slice_start;

    // 1. Exact u256 prefix for n in [0 .. 250]
    if (k <= 250ULL) {
        detail::U256 a{}, b{1ULL, 0ULL, 0ULL, 0ULL};
        for (uint64_t i = 0ULL; i < k; ++i) {
            detail::U256 nxt = detail::u256_add(a, b);
            a = b;
            b = nxt;
        }
        uint64_t prefix_end = std::min<uint64_t>(slice_end, 250ULL);
        for (; k <= prefix_end; ++k) {
            detail::SciU128 q{};
            uint64_t e_out = 0ULL;
            detail::u256_to_sci_qe(a, precision, q, e_out);
            if (!emit_term(k, q, e_out)) {
                return false;
            }
            detail::U256 nxt = detail::u256_add(a, b);
            a = b;
            b = nxt;
        }
    }

    // 2. Decimal-ready anchored recurrence (`L_anchor = 65536`)
    while (k <= slice_end) {
        uint64_t chunk_end = std::min<uint64_t>(slice_end, k + kSciAnchorInterval - 1ULL);
        auto [fk, fk1] = detail::sci_bigfloat_fib_pair(k, 4);
        uint64_t e_base = 0ULL;
        detail::SciFloat sfk{}, sfk1{};
        detail::resolve_bigfloat_scaled(fk, fk1, 4, precision, e_base, sfk, sfk1);

        if (precision <= 18) {
            // Q64.64 path (`__uint128_t`)
            uint64_t w_cur[3]{}, w_nxt[3]{};
            detail::scifloat_to_fixed_words(sfk, 64, w_cur);
            detail::scifloat_to_fixed_words(sfk1, 64, w_nxt);
            __uint128_t y_cur = (static_cast<__uint128_t>(w_cur[1]) << 64U) | w_cur[0];
            __uint128_t y_nxt = (static_cast<__uint128_t>(w_nxt[1]) << 64U) | w_nxt[0];

            const uint64_t p10 = p10_hi.lo;
            const uint64_t p10m1 = p10_lo.lo;
            while (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                y_cur = detail::div10_round_u128(y_cur);
                y_nxt = detail::div10_round_u128(y_nxt);
                ++e_base;
            }

            for (; k <= chunk_end; ++k) {
                uint64_t int_part = static_cast<uint64_t>(y_cur >> 64);
                uint64_t frac = static_cast<uint64_t>(y_cur);
                uint64_t dist = (frac >= (1ULL << 63U)) ? (frac - (1ULL << 63U))
                                                        : ((1ULL << 63U) - frac);
                bool force_tb = (forced_bf512_modulus != 0ULL) && ((k % forced_bf512_modulus) == 0ULL);

                detail::SciU128 q_out{};
                uint64_t e_out = e_base;
                if (dist <= kQ64EBound || force_tb) {
                    ++stats.bf512_fallbacks;
                    tiebreak_bf512(k, precision, q_out, e_out);
                } else {
                    uint64_t q = int_part + ((frac >> 63U) & 1ULL);
                    if (q >= p10) {
                        q = p10m1;
                        ++e_out;
                    }
                    q_out = {0ULL, q};
                }

                if (!emit_term(k, q_out, e_out)) {
                    return false;
                }

                __uint128_t y_sum = y_cur + y_nxt;
                y_cur = y_nxt;
                y_nxt = y_sum;
                while (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                    y_cur = detail::div10_round_u128(y_cur);
                    y_nxt = detail::div10_round_u128(y_nxt);
                    ++e_base;
                }
            }
        } else {
            // Q116.76 path (`Q192`)
            detail::Q192 y_cur{}, y_nxt{};
            detail::scifloat_to_fixed_words(sfk, 76, y_cur.w);
            detail::scifloat_to_fixed_words(sfk1, 76, y_nxt.w);

            while (detail::sci_u128_cmp(detail::q192_int_part(y_cur), p10_hi) >= 0) {
                y_cur = detail::div10_round_q192(y_cur);
                y_nxt = detail::div10_round_q192(y_nxt);
                ++e_base;
            }

            for (; k <= chunk_end; ++k) {
                detail::SciU128 int_part = detail::q192_int_part(y_cur);
                uint64_t f_hi = y_cur.w[1] & 0x0fffULL;
                uint64_t f_lo = y_cur.w[0];
                bool near_half = false;
                if (f_hi == 0x800ULL) {
                    near_half = (f_lo <= kQ116EBound);
                } else if (f_hi == 0x7ffULL) {
                    near_half = (f_lo >= (UINT64_MAX - kQ116EBound + 1ULL));
                }
                bool force_tb = (forced_bf512_modulus != 0ULL) && ((k % forced_bf512_modulus) == 0ULL);

                detail::SciU128 q_out{};
                uint64_t e_out = e_base;
                if (near_half || force_tb) {
                    ++stats.bf512_fallbacks;
                    tiebreak_bf512(k, precision, q_out, e_out);
                } else {
                    bool round_up = (f_hi >= 0x800ULL);
                    q_out = round_up ? detail::sci_u128_add(int_part, {0ULL, 1ULL}) : int_part;
                    if (detail::sci_u128_cmp(q_out, p10_hi) >= 0) {
                        q_out = p10_lo;
                        ++e_out;
                    }
                }

                if (!emit_term(k, q_out, e_out)) {
                    return false;
                }

                detail::Q192 y_sum = detail::q192_add(y_cur, y_nxt);
                y_cur = y_nxt;
                y_nxt = y_sum;
                while (detail::sci_u128_cmp(detail::q192_int_part(y_cur), p10_hi) >= 0) {
                    y_cur = detail::div10_round_q192(y_cur);
                    y_nxt = detail::div10_round_q192(y_nxt);
                    ++e_base;
                }
            }
        }
    }
    return true;
}

[[nodiscard]] inline std::string format_sci_from_qe(detail::SciU128 q, uint64_t e_out,
                                                    int precision) {
    if (q.hi == 0ULL && q.lo == 0ULL) {
        return "0";
    }
    return detail::format_sci_mantissa(q, e_out, precision);
}

} // namespace fib::common
