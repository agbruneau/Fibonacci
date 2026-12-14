#pragma once

#include "bump_arena.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include <algorithm>
#include <cassert>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <string>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Arbitrary-precision integer kernel for CPU Fibonacci calculation (T04 / PRD §4)
// Ladder: Schoolbook -> Karatsuba (32/48) -> Toom-3 (384/512) -> optional NTT hook
// Takahashi 2-squaring with 1-pass combine and external a^2 || c^2 strictly
// bounded to [512, 8192) limbs on > 16 cores. Zero 1-mul final shortcut.
// -----------------------------------------------------------------------------

inline constexpr size_t kKaMulThreshold = 32ULL;
inline constexpr size_t kKaSqrThreshold = 48ULL;
inline constexpr size_t kToom3MulThreshold = 384ULL;
inline constexpr size_t kToom3SqrThreshold = 512ULL;
inline constexpr size_t kParPairMinLimbs = 512ULL;
inline constexpr size_t kParPairMaxLimbs = 8192ULL; // exclusive: [512, 8192)
inline constexpr size_t kParPairMinThreads = 17ULL; // strictly > 16 cores

// Optional external NTT multiplication/squaring hook wired in T05 (returns true if handled).
using LargeMulHook = bool (*)(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                              size_t* out_len, size_t num_threads, void* user_ctx);

[[nodiscard]] inline size_t trim_limbs(const u64* a, size_t n) noexcept {
    while (n > 0ULL && a[n - 1ULL] == 0ULL) {
        --n;
    }
    return n;
}

[[nodiscard]] inline u64 limbs_bitlen(const u64* a, size_t n) noexcept {
    n = trim_limbs(a, n);
    if (n == 0ULL) {
        return 0ULL;
    }
    u64 top = a[n - 1ULL];
    uint32_t top_bits = 64U - static_cast<uint32_t>(__builtin_clzll(top));
    return static_cast<u64>(n - 1ULL) * 64ULL + static_cast<u64>(top_bits);
}

[[nodiscard]] inline int cmp_limbs(const u64* a, size_t na, const u64* b, size_t nb) noexcept {
    na = trim_limbs(a, na);
    nb = trim_limbs(b, nb);
    if (na != nb) {
        return (na < nb) ? -1 : 1;
    }
    for (size_t i = na; i > 0ULL; --i) {
        if (a[i - 1ULL] != b[i - 1ULL]) {
            return (a[i - 1ULL] < b[i - 1ULL]) ? -1 : 1;
        }
    }
    return 0;
}

// out = a + b, returns canonical length. `out` must have space >= max(na, nb) + 1.
inline size_t add_limbs(const u64* a, size_t na, const u64* b, size_t nb, u64* out) noexcept {
    if (na < nb) {
        std::swap(a, b);
        std::swap(na, nb);
    }
    u128 carry = 0U;
    for (size_t i = 0ULL; i < nb; ++i) {
        u128 s = static_cast<u128>(a[i]) + static_cast<u128>(b[i]) + carry;
        out[i] = static_cast<u64>(s);
        carry = s >> 64;
    }
    for (size_t i = nb; i < na; ++i) {
        u128 s = static_cast<u128>(a[i]) + carry;
        out[i] = static_cast<u64>(s);
        carry = s >> 64;
    }
    size_t out_n = na;
    if (carry != 0U) {
        out[out_n++] = static_cast<u64>(carry);
    }
    return trim_limbs(out, out_n);
}

// a += b in-place (`a` buffer must hold >= max(na, nb) + 1). Returns new canonical length.
inline size_t add_inplace(u64* a, size_t na, const u64* b, size_t nb) noexcept {
    if (na < nb) {
        std::fill(a + na, a + nb, 0ULL);
        na = nb;
    }
    u128 carry = 0U;
    size_t i = 0ULL;
    for (; i < nb; ++i) {
        u128 s = static_cast<u128>(a[i]) + static_cast<u128>(b[i]) + carry;
        a[i] = static_cast<u64>(s);
        carry = s >> 64;
    }
    while (carry != 0U && i < na) {
        u128 s = static_cast<u128>(a[i]) + carry;
        a[i] = static_cast<u64>(s);
        carry = s >> 64;
        ++i;
    }
    if (carry != 0U) {
        a[na++] = static_cast<u64>(carry);
    }
    return trim_limbs(a, na);
}

// out = a - b assuming a >= b. Returns canonical length.
inline size_t sub_limbs(const u64* a, size_t na, const u64* b, size_t nb, u64* out) noexcept {
    assert(cmp_limbs(a, na, b, nb) >= 0);
    na = trim_limbs(a, na);
    nb = trim_limbs(b, nb);
    u64 borrow = 0ULL;
    for (size_t i = 0ULL; i < nb; ++i) {
        u128 subtrahend = static_cast<u128>(b[i]) + borrow;
        if (static_cast<u128>(a[i]) >= subtrahend) {
            out[i] = static_cast<u64>(static_cast<u128>(a[i]) - subtrahend);
            borrow = 0ULL;
        } else {
            u128 diff = (static_cast<u128>(1ULL) << 64) + static_cast<u128>(a[i]) - subtrahend;
            out[i] = static_cast<u64>(diff);
            borrow = 1ULL;
        }
    }
    for (size_t i = nb; i < na; ++i) {
        if (a[i] >= borrow) {
            out[i] = a[i] - borrow;
            borrow = 0ULL;
        } else {
            u128 diff = (static_cast<u128>(1ULL) << 64) + static_cast<u128>(a[i]) - borrow;
            out[i] = static_cast<u64>(diff);
            borrow = 1ULL;
        }
    }
    assert(borrow == 0ULL);
    return trim_limbs(out, na);
}

// a -= b in-place assuming a >= b. Returns new canonical length.
inline size_t sub_inplace(u64* a, size_t na, const u64* b, size_t nb) noexcept {
    return sub_limbs(a, na, b, nb, a);
}

// out = a << bits (0 <= bits < 64). `out` needs na + 1 limbs.
inline size_t shl_small(const u64* a, size_t na, unsigned int bits, u64* out) noexcept {
    na = trim_limbs(a, na);
    if (na == 0ULL) {
        return 0ULL;
    }
    if (bits == 0U) {
        std::copy_n(a, na, out);
        return na;
    }
    u64 carry = 0ULL;
    unsigned int rshift = 64U - bits;
    for (size_t i = 0ULL; i < na; ++i) {
        u64 w = a[i];
        out[i] = (w << bits) | carry;
        carry = w >> rshift;
    }
    size_t len = na;
    if (carry != 0ULL) {
        out[len++] = carry;
    }
    return len;
}

// a >>= 1 in-place. Returns new canonical length.
inline size_t shr1_inplace(u64* a, size_t na) noexcept {
    if (na == 0ULL) {
        return 0ULL;
    }
    u64 carry = 0ULL;
    for (size_t i = na; i > 0ULL; --i) {
        u64 w = a[i - 1ULL];
        a[i - 1ULL] = (w >> 1U) | (carry << 63U);
        carry = w & 1ULL;
    }
    return trim_limbs(a, na);
}

// Exact division by 3 in-place (`a` must be divisible by 3). Returns new canonical length.
// Uses 3^{-1} mod 2^64 = 0xaaaaaaaaaaaaaaabULL.
inline size_t div3_exact_inplace(u64* a, size_t na) noexcept {
    constexpr u64 kInv3 = 0xaaaaaaaaaaaaaaabULL;
    na = trim_limbs(a, na);
    u64 borrow = 0ULL;
    for (size_t i = 0ULL; i < na; ++i) {
        u64 cur = a[i];
        u64 diff = cur - borrow;
        u64 b1 = (cur < borrow) ? 1ULL : 0ULL;
        u64 q = diff * kInv3;
        a[i] = q;
        u128 prod = static_cast<u128>(q) * 3ULL;
        // True equation: q * 3 + borrow - cur = next_borrow * 2^64
        // Note: prod = diff + k * 2^64 (where diff = cur - borrow + b1*2^64),
        // so (prod >> 64) + b1? Wait:
        // cur - borrow - 3*q = cur - borrow - (diff + next_b*2^64)? Let's verify exact borrow!
        // Since cur - borrow = diff - b1*2^64,
        // 3*q = (prod & (2^64-1)) + (prod >> 64)*2^64 = diff + (prod >> 64)*2^64.
        // Thus next_borrow = (3*q + borrow - cur) >> 64 = (prod >> 64) + b1!
        borrow = static_cast<u64>(prod >> 64) + b1;
    }
    assert(borrow == 0ULL);
    return trim_limbs(a, na);
}

// Schoolbook multiply: out[0 .. na+nb-1] = a * b. `out` must NOT alias a or b.
inline size_t sb_mul(const u64* a, size_t na, const u64* b, size_t nb, u64* out) noexcept {
    na = trim_limbs(a, na);
    nb = trim_limbs(b, nb);
    if (na == 0ULL || nb == 0ULL) {
        return 0ULL;
    }
    std::fill_n(out, na + nb, 0ULL);
    for (size_t i = 0ULL; i < na; ++i) {
        u128 carry = 0U;
        u64 ai = a[i];
        for (size_t j = 0ULL; j < nb; ++j) {
            u128 prod = static_cast<u128>(ai) * static_cast<u128>(b[j]) +
                        static_cast<u128>(out[i + j]) + carry;
            out[i + j] = static_cast<u64>(prod);
            carry = prod >> 64;
        }
        out[i + nb] += static_cast<u64>(carry);
    }
    return trim_limbs(out, na + nb);
}

// Schoolbook squaring: out[0 .. 2*n-1] = a^2 using off-diagonal symmetry.
inline size_t sb_sqr(const u64* a, size_t na, u64* out) noexcept {
    na = trim_limbs(a, na);
    if (na == 0ULL) {
        return 0ULL;
    }
    std::fill_n(out, 2ULL * na, 0ULL);
    // 1. Off-diagonal cross products: sum_{0 <= i < j < na} a[i] * a[j] * 2^{64*(i+j)}
    for (size_t i = 0ULL; i < na; ++i) {
        u128 carry = 0U;
        u64 ai = a[i];
        for (size_t j = i + 1ULL; j < na; ++j) {
            u128 prod = static_cast<u128>(ai) * static_cast<u128>(a[j]) +
                        static_cast<u128>(out[i + j]) + carry;
            out[i + j] = static_cast<u64>(prod);
            carry = prod >> 64;
        }
        out[i + na] += static_cast<u64>(carry);
    }
    // 2. Double off-diagonals + add diagonal squares a[i]^2 at 2*i
    u128 carry = 0U;
    u64 shift_carry = 0ULL;
    for (size_t i = 0ULL; i < na; ++i) {
        // Double out[2*i] and out[2*i + 1] while injecting a[i]^2
        u64 w0 = out[2ULL * i];
        u64 w1 = out[2ULL * i + 1ULL];
        u64 d0 = (w0 << 1U) | shift_carry;
        u64 sc1 = w0 >> 63U;
        u64 d1 = (w1 << 1U) | sc1;
        shift_carry = w1 >> 63U;

        u128 sq = static_cast<u128>(a[i]) * static_cast<u128>(a[i]);
        u128 s0 = static_cast<u128>(d0) + static_cast<u64>(sq) + carry;
        out[2ULL * i] = static_cast<u64>(s0);
        u128 s1 = static_cast<u128>(d1) + static_cast<u64>(sq >> 64) + static_cast<u64>(s0 >> 64);
        out[2ULL * i + 1ULL] = static_cast<u64>(s1);
        carry = s1 >> 64;
    }
    // Note: top word out[2*na - 1] cannot overflow because a < 2^{64*na} => a^2 < 2^{128*na}.
    (void)carry;
    (void)shift_carry;
    return trim_limbs(out, 2ULL * na);
}

// Forward declarations for recursive dispatch
inline size_t mul_dispatch(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                           BumpArena& arena, size_t num_threads = 1ULL,
                           LargeMulHook ntt_hook = nullptr, void* hook_ctx = nullptr,
                           size_t toom3_thresh = 0ULL);

inline size_t sqr_dispatch(const u64* a, size_t na, u64* out, BumpArena& arena,
                           size_t num_threads = 1ULL, LargeMulHook ntt_hook = nullptr,
                           void* hook_ctx = nullptr, size_t toom3_thresh = 0ULL);

namespace detail {

inline size_t ka_mul(const u64* a, size_t na, const u64* b, size_t nb, u64* out, BumpArena& arena,
                     size_t num_threads, LargeMulHook ntt_hook, void* hook_ctx) {
    assert(na >= nb && na <= (3ULL * nb) / 2ULL);
    size_t m = na / 2ULL;
    assert(m > 0ULL && m < nb);

    const u64* a0 = a;
    size_t na0 = trim_limbs(a0, m);
    const u64* a1 = a + m;
    size_t na1 = trim_limbs(a1, na - m);
    const u64* b0 = b;
    size_t nb0 = trim_limbs(b0, m);
    const u64* b1 = b + m;
    size_t nb1 = trim_limbs(b1, nb - m);

    BumpArena::Scope scope(arena);
    size_t s_cap = std::max(na0, na1) + 1ULL;
    size_t t_cap = std::max(nb0, nb1) + 1ULL;
    u64* sa = arena.alloc(s_cap);
    u64* sb = arena.alloc(t_cap);
    size_t nsa = add_limbs(a0, na0, a1, na1, sa);
    size_t nsb = add_limbs(b0, nb0, b1, nb1, sb);

    size_t z1_cap = nsa + nsb + 1ULL;
    u64* z1 = arena.alloc(z1_cap);
    size_t nz1 = mul_dispatch(sa, nsa, sb, nsb, z1, arena, num_threads, ntt_hook, hook_ctx);

    size_t z0_cap = na0 + nb0;
    u64* z0 = arena.alloc(z0_cap);
    size_t nz0 = mul_dispatch(a0, na0, b0, nb0, z0, arena, num_threads, ntt_hook, hook_ctx);

    size_t z2_cap = na1 + nb1;
    u64* z2 = arena.alloc(z2_cap);
    size_t nz2 = mul_dispatch(a1, na1, b1, nb1, z2, arena, num_threads, ntt_hook, hook_ctx);

    // z1 = z1 - z0 - z2 (guaranteed non-negative)
    nz1 = sub_inplace(z1, nz1, z0, nz0);
    nz1 = sub_inplace(z1, nz1, z2, nz2);

    // Assemble out = z0 + (z1 << 64m) + (z2 << 128m)
    size_t out_cap = na + nb;
    std::fill_n(out, out_cap, 0ULL);
    if (nz0 > 0ULL) {
        std::copy_n(z0, nz0, out);
    }
    if (nz1 > 0ULL) {
        add_inplace(out + m, out_cap - m, z1, nz1);
    }
    if (nz2 > 0ULL) {
        add_inplace(out + 2ULL * m, out_cap - 2ULL * m, z2, nz2);
    }
    return trim_limbs(out, out_cap);
}

inline size_t ka_sqr(const u64* a, size_t na, u64* out, BumpArena& arena, size_t num_threads,
                     LargeMulHook ntt_hook, void* hook_ctx) {
    size_t m = na / 2ULL;
    const u64* a0 = a;
    size_t na0 = trim_limbs(a0, m);
    const u64* a1 = a + m;
    size_t na1 = trim_limbs(a1, na - m);

    BumpArena::Scope scope(arena);
    u64* sa = arena.alloc(std::max(na0, na1) + 1ULL);
    size_t nsa = add_limbs(a0, na0, a1, na1, sa);

    u64* z1 = arena.alloc(2ULL * nsa + 1ULL);
    size_t nz1 = sqr_dispatch(sa, nsa, z1, arena, num_threads, ntt_hook, hook_ctx);

    u64* z0 = arena.alloc(2ULL * na0);
    size_t nz0 = sqr_dispatch(a0, na0, z0, arena, num_threads, ntt_hook, hook_ctx);

    u64* z2 = arena.alloc(2ULL * na1);
    size_t nz2 = sqr_dispatch(a1, na1, z2, arena, num_threads, ntt_hook, hook_ctx);

    nz1 = sub_inplace(z1, nz1, z0, nz0);
    nz1 = sub_inplace(z1, nz1, z2, nz2);

    size_t out_cap = 2ULL * na;
    std::fill_n(out, out_cap, 0ULL);
    if (nz0 > 0ULL) {
        std::copy_n(z0, nz0, out);
    }
    if (nz1 > 0ULL) {
        add_inplace(out + m, out_cap - m, z1, nz1);
    }
    if (nz2 > 0ULL) {
        add_inplace(out + 2ULL * m, out_cap - 2ULL * m, z2, nz2);
    }
    return trim_limbs(out, out_cap);
}

// Signed helper struct pointing into arena memory.
struct SignedLimbs {
    u64* ptr;
    size_t len;
    bool neg;
};

// Evaluates Toom-3 points {0, +1, -1, +2, inf} for A = a0 + a1*B + a2*B^2
inline void toom3_eval_poly(const u64* a, size_t na, size_t k, BumpArena& arena, u64*& p1,
                            size_t& np1, u64*& pm1, size_t& npm1, bool& pm1_neg, u64*& p2,
                            size_t& np2, const u64*& a0, size_t& na0, const u64*& a2,
                            size_t& na2) {
    a0 = a;
    na0 = trim_limbs(a0, k);
    const u64* a1 = a + k;
    size_t na1 = trim_limbs(a1, k);
    a2 = a + 2ULL * k;
    na2 = trim_limbs(a2, na - 2ULL * k);

    size_t cap = k + 2ULL;
    u64* tmp = arena.alloc(cap);
    size_t ntmp = add_limbs(a0, na0, a2, na2, tmp);

    // P(1) = (a0 + a2) + a1
    p1 = arena.alloc(cap);
    np1 = add_limbs(tmp, ntmp, a1, na1, p1);

    // P(-1) = (a0 + a2) - a1
    pm1 = arena.alloc(cap);
    if (cmp_limbs(tmp, ntmp, a1, na1) >= 0) {
        pm1_neg = false;
        npm1 = sub_limbs(tmp, ntmp, a1, na1, pm1);
    } else {
        pm1_neg = true;
        npm1 = sub_limbs(a1, na1, tmp, ntmp, pm1);
    }

    // P(2) = a0 + 2*a1 + 4*a2
    u64* t2 = arena.alloc(cap);
    size_t nt2 = shl_small(a2, na2, 2U, t2);
    u64* t1 = arena.alloc(cap);
    size_t nt1 = shl_small(a1, na1, 1U, t1);
    p2 = arena.alloc(cap);
    np2 = add_limbs(a0, na0, t1, nt1, p2);
    np2 = add_inplace(p2, np2, t2, nt2);
}

// Guaranteed non-negative Bodrato/exact 5-point interpolation for C = r0 + r1*x + ... + r4*x^4
inline size_t toom3_interpolate(size_t k, size_t na_nb, u64* v0, size_t nv0, u64* vinf,
                                size_t nvinf, u64* v1, size_t nv1, const u64* vm1, size_t nvm1,
                                bool vm1_neg, u64* v2, size_t nv2, u64* out, BumpArena& arena) {
    // Workspace bounds: all sub-products <= 2*k + 4 limbs
    size_t wcap = std::max({nv0, nvinf, nv1, nvm1, nv2}) + 8ULL;

    // t1 = (v1 + vm1_signed) / 2 = r0 + r2 + r4 >= 0
    u64* t1 = arena.alloc(wcap);
    size_t nt1 = 0ULL;
    if (!vm1_neg) {
        nt1 = add_limbs(v1, nv1, vm1, nvm1, t1);
    } else {
        nt1 = sub_limbs(v1, nv1, vm1, nvm1, t1);
    }
    nt1 = shr1_inplace(t1, nt1);

    // r2 = t1 - r0 - r4 >= 0
    u64* r2 = arena.alloc(wcap);
    std::copy_n(t1, nt1, r2);
    size_t nr2 = sub_inplace(r2, nt1, v0, nv0);
    nr2 = sub_inplace(r2, nr2, vinf, nvinf);

    // d1 = v1 - t1 = r1 + r3 >= 0
    u64* d1 = arena.alloc(wcap);
    size_t nd1 = sub_limbs(v1, nv1, t1, nt1, d1);

    // d2 = (v2 - r0 - 4*r2 - 16*r4) / 2 = r1 + 4*r3 >= 0
    u64* r2_x4 = arena.alloc(nr2 + 1ULL);
    size_t nr2_x4 = shl_small(r2, nr2, 2U, r2_x4);
    u64* r4_x16 = arena.alloc(nvinf + 1ULL);
    size_t nr4_x16 = shl_small(vinf, nvinf, 4U, r4_x16);

    u64* d2 = arena.alloc(wcap);
    size_t nd2 = sub_limbs(v2, nv2, v0, nv0, d2);
    nd2 = sub_inplace(d2, nd2, r2_x4, nr2_x4);
    nd2 = sub_inplace(d2, nd2, r4_x16, nr4_x16);
    nd2 = shr1_inplace(d2, nd2);

    // r3 = (d2 - d1) / 3 >= 0
    u64* r3 = arena.alloc(wcap);
    size_t nr3 = sub_limbs(d2, nd2, d1, nd1, r3);
    nr3 = div3_exact_inplace(r3, nr3);

    // r1 = d1 - r3 >= 0
    u64* r1 = arena.alloc(wcap);
    size_t nr1 = sub_limbs(d1, nd1, r3, nr3, r1);

    // Assemble out = r0 + (r1 << 64k) + (r2 << 128k) + (r3 << 192k) + (r4 << 256k)
    std::fill_n(out, na_nb, 0ULL);
    if (nv0 > 0ULL) {
        add_inplace(out, na_nb, v0, nv0);
    }
    if (nr1 > 0ULL && k < na_nb) {
        add_inplace(out + k, na_nb - k, r1, nr1);
    }
    if (nr2 > 0ULL && 2ULL * k < na_nb) {
        add_inplace(out + 2ULL * k, na_nb - 2ULL * k, r2, nr2);
    }
    if (nr3 > 0ULL && 3ULL * k < na_nb) {
        add_inplace(out + 3ULL * k, na_nb - 3ULL * k, r3, nr3);
    }
    if (nvinf > 0ULL && 4ULL * k < na_nb) {
        add_inplace(out + 4ULL * k, na_nb - 4ULL * k, vinf, nvinf);
    }
    return trim_limbs(out, na_nb);
}

inline size_t toom3_mul(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                        BumpArena& arena, size_t num_threads, LargeMulHook ntt_hook,
                        void* hook_ctx) {
    assert(na >= nb && na <= (5ULL * nb) / 4ULL);
    size_t k = (na + 2ULL) / 3ULL;
    assert(2ULL * k < nb);

    BumpArena::Scope scope(arena);
    const u64 *a0 = nullptr, *a2 = nullptr, *b0 = nullptr, *b2 = nullptr;
    size_t na0 = 0, na2 = 0, nb0 = 0, nb2 = 0;
    u64 *pa1 = nullptr, *pam1 = nullptr, *pa2 = nullptr;
    u64 *pb1 = nullptr, *pbm1 = nullptr, *pb2 = nullptr;
    size_t npa1 = 0, npam1 = 0, npa2 = 0, npb1 = 0, npbm1 = 0, npb2 = 0;
    bool pa_m1_neg = false, pb_m1_neg = false;

    toom3_eval_poly(a, na, k, arena, pa1, npa1, pam1, npam1, pa_m1_neg, pa2, npa2, a0, na0, a2,
                    na2);
    toom3_eval_poly(b, nb, k, arena, pb1, npb1, pbm1, npbm1, pb_m1_neg, pb2, npb2, b0, nb0, b2,
                    nb2);

    u64* v0 = arena.alloc(na0 + nb0);
    size_t nv0 = mul_dispatch(a0, na0, b0, nb0, v0, arena, num_threads, ntt_hook, hook_ctx);

    u64* vinf = arena.alloc(na2 + nb2);
    size_t nvinf = mul_dispatch(a2, na2, b2, nb2, vinf, arena, num_threads, ntt_hook, hook_ctx);

    u64* v1 = arena.alloc(npa1 + npb1 + 1ULL);
    size_t nv1 = mul_dispatch(pa1, npa1, pb1, npb1, v1, arena, num_threads, ntt_hook, hook_ctx);

    u64* vm1 = arena.alloc(npam1 + npbm1 + 1ULL);
    size_t nvm1 =
        mul_dispatch(pam1, npam1, pbm1, npbm1, vm1, arena, num_threads, ntt_hook, hook_ctx);

    u64* v2 = arena.alloc(npa2 + npb2 + 1ULL);
    size_t nv2 = mul_dispatch(pa2, npa2, pb2, npb2, v2, arena, num_threads, ntt_hook, hook_ctx);

    return toom3_interpolate(k, na + nb, v0, nv0, vinf, nvinf, v1, nv1, vm1, nvm1,
                             pa_m1_neg ^ pb_m1_neg, v2, nv2, out, arena);
}

inline size_t toom3_sqr(const u64* a, size_t na, u64* out, BumpArena& arena, size_t num_threads,
                        LargeMulHook ntt_hook, void* hook_ctx) {
    size_t k = (na + 2ULL) / 3ULL;
    assert(2ULL * k < na);

    BumpArena::Scope scope(arena);
    const u64 *a0 = nullptr, *a2 = nullptr;
    size_t na0 = 0, na2 = 0;
    u64 *pa1 = nullptr, *pam1 = nullptr, *pa2 = nullptr;
    size_t npa1 = 0, npam1 = 0, npa2 = 0;
    bool unused_neg = false;

    toom3_eval_poly(a, na, k, arena, pa1, npa1, pam1, npam1, unused_neg, pa2, npa2, a0, na0, a2,
                    na2);

    u64* v0 = arena.alloc(2ULL * na0);
    size_t nv0 = sqr_dispatch(a0, na0, v0, arena, num_threads, ntt_hook, hook_ctx);

    u64* vinf = arena.alloc(2ULL * na2);
    size_t nvinf = sqr_dispatch(a2, na2, vinf, arena, num_threads, ntt_hook, hook_ctx);

    u64* v1 = arena.alloc(2ULL * npa1 + 1ULL);
    size_t nv1 = sqr_dispatch(pa1, npa1, v1, arena, num_threads, ntt_hook, hook_ctx);

    u64* vm1 = arena.alloc(2ULL * npam1 + 1ULL);
    size_t nvm1 = sqr_dispatch(pam1, npam1, vm1, arena, num_threads, ntt_hook, hook_ctx);

    u64* v2 = arena.alloc(2ULL * npa2 + 1ULL);
    size_t nv2 = sqr_dispatch(pa2, npa2, v2, arena, num_threads, ntt_hook, hook_ctx);

    return toom3_interpolate(k, 2ULL * na, v0, nv0, vinf, nvinf, v1, nv1, vm1, nvm1, false, v2,
                             nv2, out, arena);
}

inline size_t mul_unbalanced(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                             BumpArena& arena, size_t num_threads, LargeMulHook ntt_hook,
                             void* hook_ctx) {
    size_t total_cap = na + nb;
    std::fill_n(out, total_cap, 0ULL);
    BumpArena::Scope scope(arena);
    u64* prod = arena.alloc(2ULL * nb + 4ULL);
    for (size_t off = 0ULL; off < na; off += nb) {
        size_t chunk = std::min(nb, na - off);
        size_t np = mul_dispatch(b, nb, a + off, chunk, prod, arena, num_threads, ntt_hook,
                                 hook_ctx);
        u128 carry = 0U;
        size_t i = 0ULL;
        for (; i < np; ++i) {
            u128 s = static_cast<u128>(out[off + i]) + static_cast<u128>(prod[i]) + carry;
            out[off + i] = static_cast<u64>(s);
            carry = s >> 64;
        }
        for (size_t idx = off + i; carry != 0U && idx < total_cap; ++idx) {
            u128 s = static_cast<u128>(out[idx]) + carry;
            out[idx] = static_cast<u64>(s);
            carry = s >> 64;
        }
    }
    return trim_limbs(out, total_cap);
}

} // namespace detail

inline size_t mul_dispatch(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                           BumpArena& arena, size_t num_threads, LargeMulHook ntt_hook,
                           void* hook_ctx, size_t toom3_thresh) {
    na = trim_limbs(a, na);
    nb = trim_limbs(b, nb);
    if (na == 0ULL || nb == 0ULL) {
        return 0ULL;
    }
    if (na < nb) {
        std::swap(a, b);
        std::swap(na, nb);
    }
    if (nb == 1ULL) {
        u64 scalar = b[0];
        u128 carry = 0U;
        for (size_t i = 0ULL; i < na; ++i) {
            u128 p = static_cast<u128>(a[i]) * static_cast<u128>(scalar) + carry;
            out[i] = static_cast<u64>(p);
            carry = p >> 64;
        }
        size_t len = na;
        if (carry != 0U) {
            out[len++] = static_cast<u64>(carry);
        }
        return trim_limbs(out, len);
    }
    if (nb < kKaMulThreshold) {
        return sb_mul(a, na, b, nb, out);
    }

    size_t ntt_threshold = (num_threads > 1ULL) ? 8192ULL : 32768ULL;
    if (ntt_hook != nullptr && nb >= ntt_threshold && na <= 2ULL * nb) {
        size_t out_len = 0ULL;
        if (ntt_hook(a, na, b, nb, out, &out_len, num_threads, hook_ctx)) {
            return trim_limbs(out, out_len);
        }
    }

    const size_t eff_toom3 = (toom3_thresh != 0ULL) ? toom3_thresh : kToom3MulThreshold;
    if (nb < eff_toom3) {
        if (na > (3ULL * nb) / 2ULL) {
            return detail::mul_unbalanced(a, na, b, nb, out, arena, num_threads, ntt_hook,
                                          hook_ctx);
        }
        return detail::ka_mul(a, na, b, nb, out, arena, num_threads, ntt_hook, hook_ctx);
    }

    if (na > (5ULL * nb) / 4ULL) {
        return detail::mul_unbalanced(a, na, b, nb, out, arena, num_threads, ntt_hook, hook_ctx);
    }
    return detail::toom3_mul(a, na, b, nb, out, arena, num_threads, ntt_hook, hook_ctx);
}

inline size_t sqr_dispatch(const u64* a, size_t na, u64* out, BumpArena& arena,
                           size_t num_threads, LargeMulHook ntt_hook, void* hook_ctx,
                           size_t toom3_thresh) {
    na = trim_limbs(a, na);
    if (na == 0ULL) {
        return 0ULL;
    }
    if (na < kKaSqrThreshold) {
        return sb_sqr(a, na, out);
    }
    size_t ntt_threshold = (num_threads > 1ULL) ? 8192ULL : 32768ULL;
    if (ntt_hook != nullptr && na >= ntt_threshold) {
        size_t out_len = 0ULL;
        if (ntt_hook(a, na, a, na, out, &out_len, num_threads, hook_ctx)) {
            return trim_limbs(out, out_len);
        }
    }
    const size_t eff_toom3 = (toom3_thresh != 0ULL) ? toom3_thresh : kToom3SqrThreshold;
    if (na < eff_toom3) {
        return detail::ka_sqr(a, na, out, arena, num_threads, ntt_hook, hook_ctx);
    }
    return detail::toom3_sqr(a, na, out, arena, num_threads, ntt_hook, hook_ctx);
}

// -----------------------------------------------------------------------------
// Takahashi 1-pass combine using 2 squarings (a2 = F(k)^2, c2 = F(k+1)^2):
//   F(2k+1) = c2 + a2
//   bit == 0 -> (F(2k),   F(2k+1)) where F(2k)   = 2*c2 - 3*a2 - 2*(-1)^k
//   bit == 1 -> (F(2k+1), F(2k+2)) where F(2k+2) = 3*c2 - 2*a2 - 2*(-1)^k
// Strictly 0 intermediate 1-mul shortcut and exact O(1) +/-2 carry sweep.
// -----------------------------------------------------------------------------
inline void takahashi_combine_onepass(const u64* a2, size_t na2, const u64* c2, size_t nc2,
                                      bool bit_is_one, bool k_is_odd, u64* out_lo,
                                      size_t& out_lo_len, u64* out_hi, size_t& out_hi_len) noexcept {
    using i128 = __int128_t;
    size_t n = std::max(na2, nc2);
    size_t cap = n + 2ULL;

    // Constant term: -2 * (-1)^k = +2 if k_is_odd, -2 if k is even.
    i128 carry_sub = k_is_odd ? static_cast<i128>(2) : static_cast<i128>(-2);
    u128 carry_add = 0U;

    const i128 coef_c = bit_is_one ? static_cast<i128>(3) : static_cast<i128>(2);
    const i128 coef_a = bit_is_one ? static_cast<i128>(2) : static_cast<i128>(3);

    u64* out_sum = bit_is_one ? out_lo : out_hi;
    u64* out_lin = bit_is_one ? out_hi : out_lo;

    for (size_t i = 0ULL; i < cap; ++i) {
        u64 aw = (i < na2) ? a2[i] : 0ULL;
        u64 cw = (i < nc2) ? c2[i] : 0ULL;

        // c2 + a2
        u128 sum = static_cast<u128>(cw) + static_cast<u128>(aw) + carry_add;
        out_sum[i] = static_cast<u64>(sum);
        carry_add = sum >> 64;

        // coef_c * c2 - coef_a * a2 - 2*(-1)^k
        i128 lin = coef_c * static_cast<i128>(static_cast<u128>(cw)) -
                   coef_a * static_cast<i128>(static_cast<u128>(aw)) + carry_sub;
        u64 lo = static_cast<u64>(lin);
        out_lin[i] = lo;
        carry_sub = (lin - static_cast<i128>(static_cast<u128>(lo))) >> 64;
    }
    assert(carry_add == 0U);
    assert(carry_sub == 0);

    out_lo_len = trim_limbs(out_lo, cap);
    out_hi_len = trim_limbs(out_hi, cap);
}

// Compute (F(n), F(n+1)) in uint64 strictly bounded:
//   - Allows up to n == 93 for final result (F(93) < 2^64), NEVER evaluates F(94) in uint64.
//   - For prefix extraction inside Fast Doubling loop, callers MUST pass prefix_max = 92
//     so F(prefix + 1) <= F(93) < 2^64!
struct U64FibPair {
    u64 fk;
    u64 fk1;
};

[[nodiscard]] inline U64FibPair fib_pair_u64_strict(u64 n) noexcept {
    assert(n <= 92ULL);
    if (n == 0ULL) {
        return {0ULL, 1ULL};
    }
    u64 a = 0ULL;
    u64 b = 1ULL;
    for (u64 i = 0ULL; i < n; ++i) {
        u64 next = a + b;
        a = b;
        b = next;
    }
    return {a, b};
}

// Extract maximum prefix <= 92 from n so both F(prefix) and F(prefix+1) fit in uint64
// (never touching F(94) in uint64!), returning {prefix, remaining_shift}.
struct PrefixSplit {
    u64 prefix;
    uint32_t remaining_bits;
};

[[nodiscard]] inline PrefixSplit advance_uint64_prefix_split(u64 n) noexcept {
    if (n <= 92ULL) {
        return {n, 0U};
    }
    uint32_t shift = 0U;
    u64 p = n;
    while (p > 92ULL) {
        p >>= 1U;
        ++shift;
    }
    return {p, shift};
}

struct FibCalcResult {
    std::vector<u64> fn;
    std::vector<u64> fnm1; // For n==0, F(-1) = 1
    u64 bitlen = 0ULL;
    std::string step_op;
    bool cassini_ok = false;
    bool step_check_ok = false;
    bool tail_zero_ok = false;
};

// Check if (threads > 16) and [512, 8192) limbs allows parallel a^2 || c^2 execution.
[[nodiscard]] inline bool should_parallel_a2_c2(size_t num_threads, size_t max_limb_len) noexcept {
    return num_threads >= kParPairMinThreads && max_limb_len >= kParPairMinLimbs &&
           max_limb_len < kParPairMaxLimbs;
}

// Compute (F(n), F(n-1)) via Takahashi 2-squaring with zero malloc inside recursion.
// `oracle_bitlen_est`: expected max limbs (`~ n * 0.69424 / 64 + 16`), used for arena sizing.
inline FibCalcResult compute_fibonacci_takahashi(u64 n, size_t num_threads = 1ULL,
                                                 LargeMulHook ntt_hook = nullptr,
                                                 void* hook_ctx = nullptr) {
    FibCalcResult res;
    if (n <= 93ULL) {
        if (n == 0ULL) {
            res.fn = {};
            res.fnm1 = {1ULL};
            res.bitlen = 0ULL;
            res.step_op = "UINT64_PREFIX";
        } else if (n == 93ULL) {
            U64FibPair p92 = fib_pair_u64_strict(92ULL); // F(92), F(93)
            res.fn = {p92.fk1};
            res.fnm1 = {p92.fk};
            res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());
            res.step_op = "UINT64_PREFIX";
        } else {
            U64FibPair p = fib_pair_u64_strict(n);
            res.fn = {p.fk};
            u64 fnm1 = (n == 1ULL) ? 0ULL : (p.fk1 - p.fk);
            if (fnm1 == 0ULL) {
                res.fnm1 = {};
            } else {
                res.fnm1 = {fnm1};
            }
            res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());
            res.step_op = "UINT64_PREFIX";
        }
        res.cassini_ok = true;
        res.step_check_ok = true;
        res.tail_zero_ok = true;
        return res;
    }

    // Upper-bound limbs of F(n+2): floor(n * 0.694242 / 64) + 16
    size_t est_max_limbs =
        static_cast<size_t>((static_cast<double>(n) * 0.694242) / 64.0) + 32ULL;

    // Arena sizing: PRD §3.1 >= 32 * n + 4096 uint64 words.
    // Split cleanly when threads > 16 so c^2 gets an independent scratch arena during [512, 8192).
    size_t arena_words = recommended_arena_words(est_max_limbs);
    BumpArena arena_a(arena_words);
    BumpArena arena_c((num_threads >= kParPairMinThreads) ? arena_words : 0ULL);

    // Pre-allocated state buffers for (a, c) = (F(k), F(k+1)) plus next buffers + a2, c2.
    size_t state_cap = est_max_limbs + 16ULL;
    size_t sq_cap = 2ULL * state_cap + 16ULL;
    std::vector<u64> a_buf(state_cap, 0ULL);
    std::vector<u64> c_buf(state_cap, 0ULL);
    std::vector<u64> next_a_buf(state_cap, 0ULL);
    std::vector<u64> next_c_buf(state_cap, 0ULL);
    std::vector<u64> a2_buf(sq_cap, 0ULL);
    std::vector<u64> c2_buf(sq_cap, 0ULL);

    PrefixSplit ps = advance_uint64_prefix_split(n);
    U64FibPair init_pair = fib_pair_u64_strict(ps.prefix);
    a_buf[0] = init_pair.fk;
    c_buf[0] = init_pair.fk1;
    size_t na = (init_pair.fk == 0ULL) ? 0ULL : 1ULL;
    size_t nc = (init_pair.fk1 == 0ULL) ? 0ULL : 1ULL;
    u64 k_cur = ps.prefix;

    bool last_bit = false;
    u64 prev_k = k_cur;
    std::string last_op = "DOUBLE(2k)";
    size_t last_max_len = 1ULL;
    size_t last_na2 = 0ULL;
    size_t last_nc2 = 0ULL;
    size_t last_combine_cap = 0ULL;

    for (uint32_t s = ps.remaining_bits; s > 0U; --s) {
        uint32_t bit_idx = s - 1U;
        bool bit = ((n >> bit_idx) & 1ULL) != 0ULL;
        last_bit = bit;
        prev_k = k_cur;
        last_max_len = std::max(na, nc);

        size_t na2 = 0ULL;
        size_t nc2 = 0ULL;
        bool par_pair = should_parallel_a2_c2(num_threads, last_max_len);
        if (par_pair) {
            parallel_invoke_pair(
                true,
                [&]() { na2 = sqr_dispatch(a_buf.data(), na, a2_buf.data(), arena_a, 1ULL, ntt_hook, hook_ctx); },
                [&]() { nc2 = sqr_dispatch(c_buf.data(), nc, c2_buf.data(), arena_c, 1ULL, ntt_hook, hook_ctx); });
        } else {
            na2 = sqr_dispatch(a_buf.data(), na, a2_buf.data(), arena_a, num_threads, ntt_hook,
                               hook_ctx);
            nc2 = sqr_dispatch(c_buf.data(), nc, c2_buf.data(), arena_a, num_threads, ntt_hook,
                               hook_ctx);
        }

        last_na2 = na2;
        last_nc2 = nc2;
        last_combine_cap = std::max(na2, nc2) + 2ULL;

        size_t n_next_a = 0ULL;
        size_t n_next_c = 0ULL;
        takahashi_combine_onepass(a2_buf.data(), na2, c2_buf.data(), nc2, bit, (k_cur & 1ULL) != 0ULL,
                                  next_a_buf.data(), n_next_a, next_c_buf.data(), n_next_c);

        std::swap(a_buf, next_a_buf);
        std::swap(c_buf, next_c_buf);
        na = n_next_a;
        nc = n_next_c;
        k_cur = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
        last_op = bit ? "DOUBLE_ADD1(2k+1)" : "DOUBLE(2k)";
    }

    assert(k_cur == n);
    res.step_op = last_op;
    res.fn.assign(a_buf.begin(), a_buf.begin() + na);
    // Compute F(n-1) = F(n+1) - F(n) = c - a directly from final limb buffers
    std::vector<u64> fnm1_buf(std::max(nc, na), 0ULL);
    size_t n_fnm1 = sub_limbs(c_buf.data(), nc, a_buf.data(), na, fnm1_buf.data());
    res.fnm1.assign(fnm1_buf.begin(), fnm1_buf.begin() + n_fnm1);
    res.bitlen = limbs_bitlen(res.fn.data(), res.fn.size());

    // tail_zero_ok check: verify canonical top limb != 0 and zeroed high words in [na .. last_combine_cap)
    bool top_ok = (res.fn.empty() && n == 0ULL) || (!res.fn.empty() && res.fn.back() != 0ULL);
    bool tail_zero = true;
    for (size_t i = na; i < std::min(state_cap, last_combine_cap); ++i) {
        if (a_buf[i] != 0ULL) {
            tail_zero = false;
            break;
        }
    }
    res.tail_zero_ok = top_ok && tail_zero;

    // Non-tautological self-checks mod p_int = 2^61 - 1 reduced directly from final limb buffers!
    constexpr u64 P_INT = (1ULL << 61) - 1ULL;
    auto reduce_p_int = [](const u64* ptr, size_t len) -> u64 {
        u128 acc = 0U;
        for (size_t i = len; i > 0ULL; --i) {
            // 2^64 == 8 (mod 2^61 - 1)
            acc = (acc * 8U + static_cast<u128>(ptr[i - 1ULL])) % P_INT;
        }
        return static_cast<u64>(acc);
    };
    u64 r_fn = reduce_p_int(res.fn.data(), res.fn.size());
    u64 r_fnm1 = reduce_p_int(res.fnm1.data(), res.fnm1.size());
    u64 r_fnp1 = r_fn + r_fnm1;
    if (r_fnp1 >= P_INT) {
        r_fnp1 -= P_INT;
    }
    // Cassini: F(n)^2 - F(n+1)*F(n-1) == (-1)^(n-1) mod P_INT
    u64 fn_sq = static_cast<u64>((static_cast<u128>(r_fn) * r_fn) % P_INT);
    u64 prod = static_cast<u64>((static_cast<u128>(r_fnp1) * r_fnm1) % P_INT);
    u64 cassini_lhs = (fn_sq >= prod) ? (fn_sq - prod) : (P_INT - (prod - fn_sq));
    u64 want_cassini = ((n & 1ULL) == 0ULL) ? (P_INT - 1ULL) : 1ULL;
    res.cassini_ok = (cassini_lhs == want_cassini);

    // Step check: verify last Takahashi combine F(2k+1) = c^2 + a^2 mod P_INT directly from buffers.
    u64 r_a2 = reduce_p_int(a2_buf.data(), last_na2);
    u64 r_c2 = reduce_p_int(c2_buf.data(), last_nc2);
    (void)prev_k;
    (void)last_max_len;
    u64 r_f2kp1 = (r_c2 + r_a2) % P_INT;
    u64 want_f2kp1 = last_bit ? r_fn : r_fnp1;
    res.step_check_ok = res.cassini_ok && (r_f2kp1 == want_f2kp1);

    return res;
}

// Compute challenge residue F(n) mod p directly from big-int limb buffer via Horner uint128.
// Non-tautological: reduces actual computed limbs rather than separate modular recurrence.
[[nodiscard]] inline u64 reduce_limbs_mod64(const u64* limbs, size_t n, u64 mod) noexcept {
    if (mod <= 1ULL || n == 0ULL) {
        return 0ULL;
    }
    u128 rem = 0U;
    for (size_t i = n; i > 0ULL; --i) {
        rem = ((rem << 64) | static_cast<u128>(limbs[i - 1ULL])) % mod;
    }
    return static_cast<u64>(rem);
}

} // namespace fib::common
