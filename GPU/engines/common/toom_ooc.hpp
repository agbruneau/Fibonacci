#pragma once

#include <algorithm>
#include <array>
#include <cctype>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <functional>
#include <limits>
#include <stdexcept>
#include <string>
#include <utility>
#include <vector>

#include "ntt_15smooth_3p64.hpp"
#include "slab_file.hpp"

namespace titan::common {

inline constexpr size_t STREAM_WINDOW_LIMBS = 4194304U;  // 32 MiB (qd=16 x 2 MiB O_DIRECT)

// Exact odd inverses mod 2^64 for Toom-2..Toom-6 denominators (PLAN.md §1.3 & §4.3 T2.2).
inline constexpr uint64_t INV_MOD64_3 = 0xaaaaaaaaaaaaaaabULL;
inline constexpr uint64_t INV_MOD64_5 = 0xcccccccccccccccdULL;
inline constexpr uint64_t INV_MOD64_15 = 0xeeeeeeeeeeeeeeefULL;
inline constexpr uint64_t INV_MOD64_45 = 0x4fa4fa4fa4fa4fa5ULL;
inline constexpr uint64_t INV_MOD64_1575 = 0x6ffd663cca330997ULL;
inline constexpr uint64_t INV_MOD64_7875 = 0x499914728ed701ebULL;

static_assert(static_cast<uint64_t>(3ULL * INV_MOD64_3) == 1ULL);
static_assert(static_cast<uint64_t>(5ULL * INV_MOD64_5) == 1ULL);
static_assert(static_cast<uint64_t>(15ULL * INV_MOD64_15) == 1ULL);
static_assert(static_cast<uint64_t>(45ULL * INV_MOD64_45) == 1ULL);
static_assert(static_cast<uint64_t>(1575ULL * INV_MOD64_1575) == 1ULL);
static_assert(static_cast<uint64_t>(7875ULL * INV_MOD64_7875) == 1ULL);

struct SignedSlab {
    int sign{0};
    SlabBigInt mag;

    void normalize_zero() noexcept {
        if (mag.is_zero()) {
            sign = 0;
        }
    }

    void assert_positive_or_zero(const char* ctx) const {
        if (sign < 0 && !mag.is_zero()) {
            throw std::runtime_error(std::string("SignedSlab negative value rejected (E-22): ") +
                                     (ctx != nullptr ? ctx : "unknown"));
        }
    }
};

// ---------------------------------------------------------------------------
// T2.2: O(1)-RAM streaming magnitude primitives on SlabBigInt
// ---------------------------------------------------------------------------

[[nodiscard]] inline int cmp_mag(const SlabBigInt& a,
                                 const SlabBigInt& b,
                                 size_t win_limbs = STREAM_WINDOW_LIMBS) {
    const uint64_t n = std::max(a.size_limbs(), b.size_limbs());
    if (n == 0ULL) {
        return 0;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bb = HugeU64Vec::alloc_uninit(w);
    uint64_t rem = n;
    while (rem > 0ULL) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), rem));
        const uint64_t off = rem - batch;
        a.read_window(off, ba.data(), batch);
        b.read_window(off, bb.data(), batch);
        for (size_t i = batch; i > 0U; --i) {
            if (ba[i - 1U] != bb[i - 1U]) {
                return (ba[i - 1U] < bb[i - 1U]) ? -1 : 1;
            }
        }
        rem = off;
    }
    return 0;
}

inline void add_mag(const SlabBigInt& a,
                    const SlabBigInt& b,
                    SlabBigInt& out,
                    size_t win_limbs = STREAM_WINDOW_LIMBS) {
    const uint64_t n = std::max(a.size_limbs(), b.size_limbs());
    if (n == 0ULL) {
        out.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bb = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo = HugeU64Vec::alloc_uninit(w);
    __uint128_t carry = 0;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        b.read_window(off, bb.data(), batch);
        for (size_t i = 0; i < batch; ++i) {
            const __uint128_t s =
                static_cast<__uint128_t>(ba[i]) + static_cast<__uint128_t>(bb[i]) + carry;
            bo[i] = static_cast<uint64_t>(s);
            carry = s >> 64U;
        }
        out.write_window(off, bo.data(), batch);
    }
    uint64_t final_len = n;
    if (carry != 0) {
        const uint64_t c = static_cast<uint64_t>(carry);
        out.write_window(n, &c, 1);
        final_len = n + 1ULL;
    }
    out.set_logical_limbs(final_len);
    out.trim_trailing_zeros(w);
}

inline void sub_mag(const SlabBigInt& a,
                    const SlabBigInt& b,
                    SlabBigInt& out,
                    size_t win_limbs = STREAM_WINDOW_LIMBS) {
    const uint64_t n = std::max(a.size_limbs(), b.size_limbs());
    if (n == 0ULL) {
        out.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bb = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo = HugeU64Vec::alloc_uninit(w);
    uint64_t borrow = 0ULL;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        b.read_window(off, bb.data(), batch);
        for (size_t i = 0; i < batch; ++i) {
            const uint64_t av = ba[i];
            const uint64_t bv = bb[i];
            const uint64_t t = av - bv;
            const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
            const uint64_t r = t - borrow;
            const uint64_t b2 = (t < borrow) ? 1ULL : 0ULL;
            bo[i] = r;
            borrow = b1 + b2;
        }
        out.write_window(off, bo.data(), batch);
    }
    if (borrow != 0ULL) {
        throw std::runtime_error("sub_mag: underflow (a < b)");
    }
    out.set_logical_limbs(n);
    out.trim_trailing_zeros(w);
}

inline void shl_small_mag(const SlabBigInt& a,
                          unsigned shift,
                          SlabBigInt& out,
                          size_t win_limbs = STREAM_WINDOW_LIMBS) {
    if (shift == 0U || shift >= 64U) {
        throw std::invalid_argument("shl_small_mag: shift must be in [1, 63]");
    }
    const uint64_t n = a.size_limbs();
    if (n == 0ULL) {
        out.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo = HugeU64Vec::alloc_uninit(w);
    uint64_t carry = 0ULL;
    const unsigned rshift = 64U - shift;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        for (size_t i = 0; i < batch; ++i) {
            bo[i] = (ba[i] << shift) | carry;
            carry = ba[i] >> rshift;
        }
        out.write_window(off, bo.data(), batch);
    }
    uint64_t final_len = n;
    if (carry != 0ULL) {
        out.write_window(n, &carry, 1);
        final_len = n + 1ULL;
    }
    out.set_logical_limbs(final_len);
    out.trim_trailing_zeros(w);
}

inline void shr_small_mag(const SlabBigInt& a,
                          unsigned shift,
                          SlabBigInt& out,
                          size_t win_limbs = STREAM_WINDOW_LIMBS) {
    if (shift == 0U || shift >= 64U) {
        throw std::invalid_argument("shr_small_mag: shift must be in [1, 63]");
    }
    const uint64_t n = a.size_limbs();
    if (n == 0ULL) {
        out.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w + 1U);
    HugeU64Vec bo = HugeU64Vec::alloc_uninit(w);
    const unsigned lshift = 64U - shift;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        if (off + batch < n) {
            a.read_window(off + batch, &ba[batch], 1U);
        } else {
            ba[batch] = 0ULL;
        }
        for (size_t i = 0; i < batch; ++i) {
            bo[i] = (ba[i] >> shift) | (ba[i + 1U] << lshift);
        }
        out.write_window(off, bo.data(), batch);
    }
    out.set_logical_limbs(n);
    out.trim_trailing_zeros(w);
}

inline void mul_scalar_mag(const SlabBigInt& a,
                           uint64_t scalar,
                           SlabBigInt& out,
                           size_t win_limbs = STREAM_WINDOW_LIMBS) {
    const uint64_t n = a.size_limbs();
    if (n == 0ULL || scalar == 0ULL) {
        out.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo = HugeU64Vec::alloc_uninit(w);
    __uint128_t carry = 0;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        for (size_t i = 0; i < batch; ++i) {
            const __uint128_t p =
                static_cast<__uint128_t>(ba[i]) * static_cast<__uint128_t>(scalar) + carry;
            bo[i] = static_cast<uint64_t>(p);
            carry = p >> 64U;
        }
        out.write_window(off, bo.data(), batch);
    }
    uint64_t final_len = n;
    if (carry != 0) {
        const uint64_t c = static_cast<uint64_t>(carry);
        out.write_window(n, &c, 1);
        final_len = n + 1ULL;
    }
    out.set_logical_limbs(final_len);
    out.trim_trailing_zeros(w);
}

template <uint64_t D, uint64_t D_inv>
inline void div_exact_odd_mag(SlabBigInt& x,
                              bool punch_consumed = false,
                              size_t win_limbs = STREAM_WINDOW_LIMBS) {
    static_assert((D & 1ULL) == 1ULL && static_cast<uint64_t>(D * D_inv) == 1ULL,
                  "div_exact_odd_mag requires odd D with D * D_inv == 1 mod 2^64");
    const uint64_t n = x.size_limbs();
    if (n == 0ULL) {
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec buf = HugeU64Vec::alloc_uninit(w);
    uint64_t borrow = 0ULL;
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        x.read_window(off, buf.data(), batch);
        for (size_t i = 0; i < batch; ++i) {
            const uint64_t xi = buf[i];
            const uint64_t cur = xi - borrow;
            const uint64_t uf = (xi < borrow) ? 1ULL : 0ULL;
            const uint64_t qi = cur * D_inv;
            borrow = static_cast<uint64_t>(
                         (static_cast<__uint128_t>(qi) * static_cast<__uint128_t>(D)) >> 64U) +
                     uf;
            buf[i] = qi;
        }
        x.write_window(off, buf.data(), batch);
    }
    if (borrow != 0ULL) {
        throw std::runtime_error("div_exact_odd_mag: non-zero final borrow");
    }
    x.trim_trailing_zeros(w);
    if (punch_consumed && x.is_on_disk()) {
        const uint64_t live_end = x.size_limbs() * sizeof(uint64_t);
        const uint64_t total_end = n * sizeof(uint64_t);
        if (total_end > live_end) {
            x.punch_range(live_end, total_end - live_end);
        }
    }
}

// Single-pass 24T fused OOC Takahashi V3 linear combination:
// out_f2m1 = b + a, out_f2m = 2*b - 3*a + delta (eliminates two_b & three_a temp disk slabs).
inline void takahashi_v3_fused_ooc(SlabBigInt& a,
                                   SlabBigInt& b,
                                   SlabBigInt& out_f2m,
                                   SlabBigInt& out_f2m1,
                                   int64_t delta,
                                   bool punch_inputs,
                                   size_t win_limbs = STREAM_WINDOW_LIMBS,
                                   ThreadPool* pool = nullptr) {
    const uint64_t n = std::max(a.size_limbs(), b.size_limbs());
    if (n == 0ULL) {
        out_f2m.set_logical_limbs(0ULL);
        out_f2m1.set_logical_limbs(0ULL);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec ba = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bb = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo1 = HugeU64Vec::alloc_uninit(w);
    HugeU64Vec bo0 = HugeU64Vec::alloc_uninit(w);

    __uint128_t add_carry = 0;
    __int128 lc_carry = static_cast<__int128>(delta);

    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        a.read_window(off, ba.data(), batch);
        b.read_window(off, bb.data(), batch);

        if (punch_inputs) {
            if (a.is_on_disk()) {
                a.punch_consumed_prefix_limbs(off + batch);
            }
            if (b.is_on_disk()) {
                b.punch_consumed_prefix_limbs(off + batch);
            }
        }

        const size_t nb = (batch >= 65536U && pool != nullptr && pool->thread_count() > 1U)
                              ? std::min<size_t>(pool->thread_count(), batch / 32768U)
                              : 1U;
        if (nb == 1U) {
            for (size_t i = 0; i < batch; ++i) {
                const uint64_t av = ba[i];
                const uint64_t bv = bb[i];
                const __uint128_t s1 =
                    static_cast<__uint128_t>(bv) + static_cast<__uint128_t>(av) + add_carry;
                bo1[i] = static_cast<uint64_t>(s1);
                add_carry = s1 >> 64U;

                const __int128 s0 = 2 * static_cast<__int128>(bv) -
                                    3 * static_cast<__int128>(av) + lc_carry;
                bo0[i] = static_cast<uint64_t>(s0);
                lc_carry = s0 >> 64;
            }
        } else {
            std::vector<size_t> blo(nb);
            std::vector<size_t> bhi(nb);
            std::vector<uint64_t> c1(nb, 0ULL);
            std::vector<__int128> c0(nb, 0);
            for (size_t blk = 0; blk < nb; ++blk) {
                blo[blk] = (blk * batch) / nb;
                bhi[blk] = ((blk + 1U) * batch) / nb;
            }
            pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    __uint128_t ca = (blk == 0U) ? add_carry : 0;
                    __int128 cl = (blk == 0U) ? lc_carry : 0;
                    for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                        const uint64_t av = ba[i];
                        const uint64_t bv = bb[i];
                        const __uint128_t s1 =
                            static_cast<__uint128_t>(bv) + static_cast<__uint128_t>(av) + ca;
                        bo1[i] = static_cast<uint64_t>(s1);
                        ca = s1 >> 64U;

                        const __int128 s0 = 2 * static_cast<__int128>(bv) -
                                            3 * static_cast<__int128>(av) + cl;
                        bo0[i] = static_cast<uint64_t>(s0);
                        cl = s0 >> 64;
                    }
                    c1[blk] = static_cast<uint64_t>(ca);
                    c0[blk] = cl;
                }
            });
            uint64_t inc1 = c1[0];
            __int128 inc0 = c0[0];
            for (size_t blk = 1U; blk < nb; ++blk) {
                size_t i = blo[blk];
                const size_t hi = bhi[blk];
                while (i < hi && inc1 != 0ULL) {
                    const uint64_t v = bo1[i] + inc1;
                    inc1 = (v < bo1[i]) ? 1ULL : 0ULL;
                    bo1[i] = v;
                    ++i;
                }
                inc1 += c1[blk];

                i = blo[blk];
                while (i < hi && inc0 != 0) {
                    const __int128 s = static_cast<__int128>(bo0[i]) + inc0;
                    bo0[i] = static_cast<uint64_t>(s);
                    inc0 = s >> 64;
                    ++i;
                }
                inc0 += c0[blk];
            }
            add_carry = inc1;
            lc_carry = inc0;
        }

        out_f2m1.write_window(off, bo1.data(), batch);
        out_f2m.write_window(off, bo0.data(), batch);
    }

    if (lc_carry < 0) {
        throw std::runtime_error("takahashi_v3_fused_ooc: underflow in 2*b - 3*a + delta");
    }
    uint64_t len1 = n;
    if (add_carry != 0) {
        const uint64_t c = static_cast<uint64_t>(add_carry);
        out_f2m1.write_window(n, &c, 1U);
        len1 = n + 1ULL;
    }
    uint64_t len0 = n;
    if (lc_carry != 0) {
        const uint64_t c = static_cast<uint64_t>(lc_carry);
        out_f2m.write_window(n, &c, 1U);
        len0 = n + 1ULL;
    }
    out_f2m1.set_logical_limbs(len1);
    out_f2m1.trim_trailing_zeros(w);
    out_f2m.set_logical_limbs(len0);
    out_f2m.trim_trailing_zeros(w);
}

// ---------------------------------------------------------------------------
// T2.3: Exact Toom-2..Toom-6 homogeneous Vandermonde inverse specs M^(k)
// ---------------------------------------------------------------------------

struct ToomPoint {
    int64_t p{0};
    int64_t q{0};
};

struct ToomSpec {
    int k{0};
    int m{0};
    int64_t denom{1};
    unsigned shift_bits{0};
    uint64_t denom_odd{1};
    uint64_t denom_odd_inv{1};
    std::array<ToomPoint, 11> pts{};
    std::array<std::array<int64_t, 11>, 11> M{};
};

[[nodiscard]] inline const ToomSpec& toom_spec(int k) {
    static constexpr ToomSpec SPEC_2 = {
        2, 3, 1, 0U, 1ULL, 1ULL,
        {{{0, 1}, {1, 1}, {1, 0}}},
        {{
            {1, 0, 0},
            {-1, 1, -1},
            {0, 0, 1},
        }},
    };
    static constexpr ToomSpec SPEC_3 = {
        3, 5, 6, 1U, 3ULL, INV_MOD64_3,
        {{{0, 1}, {1, 1}, {-1, 1}, {-2, 1}, {1, 0}}},
        {{
            {6, 0, 0, 0, 0},
            {3, 2, -6, 1, -12},
            {-6, 3, 3, 0, -6},
            {-3, 1, 3, -1, 12},
            {0, 0, 0, 0, 6},
        }},
    };
    static constexpr ToomSpec SPEC_4 = {
        4, 7, 360, 3U, 45ULL, INV_MOD64_45,
        {{{0, 1}, {1, 1}, {-1, 1}, {2, 1}, {-2, 1}, {1, 2}, {1, 0}}},
        {{
            {360, 0, 0, 0, 0, 0, 0},
            {-720, -240, -80, 10, 6, 16, -720},
            {-450, 240, 240, -15, -15, 0, 1440},
            {900, 540, -140, -20, 0, -20, 900},
            {90, -60, -60, 15, 15, 0, -1800},
            {-180, -120, 40, 10, -6, 4, -180},
            {0, 0, 0, 0, 0, 0, 360},
        }},
    };
    static constexpr ToomSpec SPEC_5 = {
        5, 9, 12600, 3U, 1575ULL, INV_MOD64_1575,
        {{{0, 1}, {1, 1}, {-1, 1}, {2, 1}, {-2, 1}, {1, 2}, {-1, 2}, {3, 1}, {1, 0}}},
        {{
            {12600, 0, 0, 0, 0, 0, 0, 0, 0},
            {-4200, -4200, 2100, 210, -42, 84, -60, -12, 37800},
            {-66150, -2800, -2800, 35, 35, 140, 140, 0, -12600},
            {22050, 19250, -8225, -1085, 203, -161, 35, 63, -198450},
            {66150, 11900, 11900, -175, -175, -175, -175, 0, 66150},
            {-22050, -10150, -875, 1015, -133, 91, 35, -63, 198450},
            {-12600, -2800, -2800, 140, 140, 35, 35, 0, -66150},
            {4200, 1400, 700, -140, -28, -14, -10, 12, -37800},
            {0, 0, 0, 0, 0, 0, 0, 0, 12600},
        }},
    };
    static constexpr ToomSpec SPEC_6 = {
        6, 11, 1008000, 7U, 7875ULL, INV_MOD64_7875,
        {{{0, 1}, {1, 1}, {-1, 1}, {2, 1}, {-2, 1}, {1, 2}, {-1, 2}, {3, 1}, {-3, 1}, {1, 3}, {1, 0}}},
        {{
            {1008000, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
            {-3024000, 126000, 63000, -2016, -1440, -2880, -576, 60, 48, 108, -3024000},
            {-5404000, -252000, -252000, 5040, 5040, 2880, 2880, -160, -160, 0, 9072000},
            {16212000, -927500, -85750, 13328, 5200, 21200, -2672, -375, -204, -579, 16212000},
            {5880000, 1099000, 1099000, -25760, -25760, -3920, -3920, 840, 840, 0, -48636000},
            {-17640000, 1834000, -731500, -24640, 4480, -24640, 4480, 630, 0, 630, -17640000},
            {-1596000, -371000, -371000, 22960, 22960, 1120, 1120, -840, -840, 0, 52920000},
            {4788000, -570500, 271250, 14672, -9200, 6800, -1328, -375, 204, -171, 4788000},
            {112000, 28000, 28000, -2240, -2240, -80, -80, 160, 160, 0, -14364000},
            {-336000, 42000, -21000, -1344, 960, -480, 96, 60, -48, 12, -336000},
            {0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1008000},
        }},
    };

    switch (k) {
        case 2: return SPEC_2;
        case 3: return SPEC_3;
        case 4: return SPEC_4;
        case 5: return SPEC_5;
        case 6: return SPEC_6;
        default: throw std::invalid_argument("toom_spec: arity k must be in [2, 6]");
    }
}

struct FinalStreamSink {
    std::function<void(const uint64_t* limbs, size_t count)> on_limbs;
};

struct OocContext {
    SlabIoConfig io;
    SlabDiskTracker* tracker{nullptr};
    LeafMulHook leaf_hook;
    uint64_t leaf_limbs{0};
    uint64_t ram_cache_bytes{0};
    size_t stream_window_limbs{STREAM_WINDOW_LIMBS};
    ThreadPool* pool{nullptr};
};

namespace ooc_detail {

struct SlabView {
    const SlabBigInt* slab{nullptr};
    uint64_t limb_off{0};
    uint64_t limb_len{0};

    [[nodiscard]] static SlabView from_slab(const SlabBigInt& s) noexcept {
        return SlabView{&s, 0ULL, s.size_limbs()};
    }

    [[nodiscard]] static SlabView slice(const SlabBigInt& s,
                                        uint64_t start,
                                        uint64_t max_len) noexcept {
        const uint64_t total = s.size_limbs();
        if (start >= total) {
            return SlabView{&s, total, 0ULL};
        }
        return SlabView{&s, start, std::min<uint64_t>(max_len, total - start)};
    }

    [[nodiscard]] bool is_on_disk() const noexcept {
        return slab != nullptr && slab->is_on_disk();
    }

    void read_window(uint64_t off, uint64_t* dst, size_t count) const {
        if (count == 0U) {
            return;
        }
        if (slab == nullptr || off >= limb_len) {
            std::memset(dst, 0, count * sizeof(uint64_t));
            return;
        }
        const size_t take = static_cast<size_t>(
            std::min<uint64_t>(static_cast<uint64_t>(count), limb_len - off));
        slab->read_window(limb_off + off, dst, take);
        if (take < count) {
            std::memset(dst + take, 0, (count - take) * sizeof(uint64_t));
        }
    }

    void load_to_huge(HugeU64Vec& dst) const {
        dst = HugeU64Vec::alloc_uninit(static_cast<size_t>(limb_len));
        if (limb_len == 0ULL) {
            return;
        }
        constexpr size_t CHUNK_LIMBS = 4194304U;
        for (uint64_t off = 0; off < limb_len; off += CHUNK_LIMBS) {
            const size_t take = static_cast<size_t>(
                std::min<uint64_t>(static_cast<uint64_t>(CHUNK_LIMBS), limb_len - off));
            read_window(off, dst.data() + off, take);
        }
        dst.normalize();
    }
};

// Streaming emitter holding back potential trailing zeros in O(1) RAM so FinalStreamSink
// and SlabBigInt receive the exact normalized limb stream without an extra disk pass.
class NormalizedStreamEmitter {
public:
    NormalizedStreamEmitter(SlabBigInt* out_slab,
                            FinalStreamSink* sink,
                            size_t win_limbs)
        : out_slab_(out_slab),
          sink_(sink),
          win_limbs_(std::max<size_t>(64U, win_limbs)) {}

    void emit(const uint64_t* data, size_t count) {
        if (count == 0U) {
            return;
        }
        // Find last non-zero limb in this chunk
        size_t last_nz = count;
        while (last_nz > 0U && data[last_nz - 1U] == 0ULL) {
            --last_nz;
        }
        if (last_nz == 0U) {
            pending_zeros_ += static_cast<uint64_t>(count);
            return;
        }
        if (pending_zeros_ > 0ULL) {
            flush_zeros(pending_zeros_);
            pending_zeros_ = 0ULL;
        }
        write_raw(data, last_nz);
        pending_zeros_ += static_cast<uint64_t>(count - last_nz);
    }

    void finish() {
        pending_zeros_ = 0ULL;
        if (out_slab_ != nullptr && sink_ == nullptr) {
            out_slab_->set_logical_limbs(written_limbs_);
        }
    }

private:
    void flush_zeros(uint64_t count) {
        if (zero_buf_.size() < win_limbs_) {
            zero_buf_.assign(win_limbs_, 0ULL);
        }
        uint64_t rem = count;
        while (rem > 0ULL) {
            const size_t take = static_cast<size_t>(
                std::min<uint64_t>(static_cast<uint64_t>(zero_buf_.size()), rem));
            write_raw(zero_buf_.data(), take);
            rem -= take;
        }
    }

    void write_raw(const uint64_t* data, size_t count) {
        if (count == 0U) {
            return;
        }
        if (sink_ != nullptr && sink_->on_limbs) {
            sink_->on_limbs(data, count);
        } else if (out_slab_ != nullptr) {
            out_slab_->write_window(written_limbs_, data, count);
        }
        written_limbs_ += static_cast<uint64_t>(count);
    }

    SlabBigInt* out_slab_{nullptr};
    FinalStreamSink* sink_{nullptr};
    size_t win_limbs_{STREAM_WINDOW_LIMBS};
    uint64_t written_limbs_{0ULL};
    uint64_t pending_zeros_{0ULL};
    std::vector<uint64_t> zero_buf_;
};

template <uint64_t D_odd, size_t Period>
consteval std::array<uint64_t, Period> build_pow64_mod_table() noexcept {
    constexpr uint64_t pow64_d =
        static_cast<uint64_t>((static_cast<__uint128_t>(1) << 64U) % D_odd);
    std::array<uint64_t, Period> tbl{};
    tbl[0] = 1ULL;
    for (size_t i = 1U; i < Period; ++i) {
        tbl[i] = (tbl[i - 1U] * pow64_d) % D_odd;
    }
    return tbl;
}

// Shared 24T parallel exact right shift by shift_bits in [1, 63] on a raw limb buffer.
inline void shr_exact_small_buf_par(uint64_t* data,
                                    size_t n,
                                    unsigned shift_bits,
                                    ThreadPool* pool) {
    if (shift_bits == 0U || n == 0U) {
        return;
    }
    const uint64_t shift_mask = (1ULL << shift_bits) - 1ULL;
    if ((data[0] & shift_mask) != 0ULL) {
        throw std::runtime_error("shr_exact_small_buf_par: non-zero shift remainder");
    }
    const unsigned lshift = 64U - shift_bits;
    if (n >= 65536U && pool != nullptr && pool->thread_count() > 1U) {
        const size_t nb = std::min<size_t>(pool->thread_count(), n / 32768U);
        std::vector<size_t> blo(nb);
        std::vector<size_t> bhi(nb);
        std::vector<uint64_t> guard_next(nb, 0ULL);
        for (size_t blk = 0; blk < nb; ++blk) {
            blo[blk] = (blk * n) / nb;
            bhi[blk] = ((blk + 1U) * n) / nb;
            guard_next[blk] = (bhi[blk] < n) ? data[bhi[blk]] : 0ULL;
        }
        pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
            for (size_t blk = beg; blk < end; ++blk) {
                const size_t lo = blo[blk];
                const size_t hi = bhi[blk];
                for (size_t i = lo; i + 1U < hi; ++i) {
                    data[i] = (data[i] >> shift_bits) | (data[i + 1U] << lshift);
                }
                if (hi > lo) {
                    data[hi - 1U] = (data[hi - 1U] >> shift_bits) | (guard_next[blk] << lshift);
                }
            }
        });
    } else {
        for (size_t i = 0; i + 1U < n; ++i) {
            data[i] = (data[i] >> shift_bits) | (data[i + 1U] << lshift);
        }
        data[n - 1U] >>= shift_bits;
    }
}

// Generalized 24T 2-pass exact division by D_odd in {3, 45, 1575, 7875} with incoming borrow_in.
// Uses division-free periodic __uint128_t lane sums and exact inverse-power borrow propagation.
// Returns exact outgoing borrow at index n (works both for full RAM buffers and 32 MiB disk windows).
template <uint64_t D_odd, uint64_t D_odd_inv>
[[nodiscard]] inline uint64_t div_exact_odd_chunk_par(uint64_t* data,
                                                      size_t n,
                                                      uint64_t borrow_in,
                                                      ThreadPool* pool) {
    static_assert(D_odd == 3ULL || D_odd == 45ULL || D_odd == 1575ULL || D_odd == 7875ULL);
    static_assert(static_cast<uint64_t>(D_odd * D_odd_inv) == 1ULL);
    constexpr size_t PERIOD =
        (D_odd == 3ULL) ? 1U : ((D_odd == 45ULL) ? 3U : ((D_odd == 1575ULL) ? 15U : 75U));
    constexpr uint64_t POW64_D =
        static_cast<uint64_t>((static_cast<__uint128_t>(1) << 64U) % D_odd);
    constexpr auto POW_TBL = build_pow64_mod_table<D_odd, PERIOD>();
    static_assert((POW_TBL[PERIOD - 1U] * POW64_D) % D_odd == 1ULL,
                  "2^(64*PERIOD) must be congruent to 1 mod D_odd");

    if (n == 0U) {
        return borrow_in;
    }
    auto div_range = [&](size_t lo, size_t hi, uint64_t borrow) noexcept -> uint64_t {
        for (size_t i = lo; i < hi; ++i) {
            const uint64_t x = data[i];
            const uint64_t cur = x - borrow;
            const uint64_t b1 = (x < borrow) ? 1ULL : 0ULL;
            const uint64_t q = cur * D_odd_inv;
            data[i] = q;
            borrow = static_cast<uint64_t>(
                         (static_cast<__uint128_t>(q) * static_cast<__uint128_t>(D_odd)) >> 64U) +
                     b1;
        }
        return borrow;
    };

    if (n < 65536U || pool == nullptr || pool->thread_count() <= 1U) {
        return div_range(0U, n, borrow_in);
    }

    const size_t nb = std::min<size_t>(pool->thread_count(), n / 32768U);
    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    blo[0] = 0U;
    for (size_t b = 1U; b < nb; ++b) {
        size_t lo = (b * n) / nb;
        lo -= lo % PERIOD;
        blo[b] = lo;
    }
    for (size_t b = 0U; b < nb; ++b) {
        bhi[b] = (b + 1U < nb) ? blo[b + 1U] : n;
    }

    std::vector<uint64_t> block_mod(nb, 0ULL);
    pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t b = beg; b < end; ++b) {
            const size_t lo = blo[b];
            const size_t hi = bhi[b];
            if constexpr (D_odd == 3ULL) {
                __uint128_t s = 0;
                for (size_t i = lo; i < hi; ++i) {
                    s += data[i];
                }
                block_mod[b] = static_cast<uint64_t>(s % 3U);
            } else if constexpr (D_odd == 45ULL) {
                __uint128_t s0 = 0;
                __uint128_t s1 = 0;
                __uint128_t s2 = 0;
                size_t i = lo;
                for (; i + 3U <= hi; i += 3U) {
                    s0 += data[i + 0U];
                    s1 += data[i + 1U];
                    s2 += data[i + 2U];
                }
                if (i < hi) {
                    s0 += data[i++];
                }
                if (i < hi) {
                    s1 += data[i++];
                }
                const uint64_t m0 = static_cast<uint64_t>(s0 % 45U);
                const uint64_t m1 = static_cast<uint64_t>(s1 % 45U);
                const uint64_t m2 = static_cast<uint64_t>(s2 % 45U);
                block_mod[b] = (m0 + 16ULL * m1 + 31ULL * m2) % 45ULL;
            } else {
                std::array<__uint128_t, PERIOD> lanes{};
                size_t i = lo;
                for (; i + PERIOD <= hi; i += PERIOD) {
                    for (size_t r = 0; r < PERIOD; ++r) {
                        lanes[r] += data[i + r];
                    }
                }
                for (size_t r = 0; i < hi; ++i, ++r) {
                    lanes[r] += data[i];
                }
                uint64_t acc = 0ULL;
                for (size_t r = 0; r < PERIOD; ++r) {
                    acc = (acc + static_cast<uint64_t>(lanes[r] % D_odd) * POW_TBL[r]) % D_odd;
                }
                block_mod[b] = acc;
            }
        }
    });

    std::vector<uint64_t> b_in(nb + 1U, 0ULL);
    uint64_t cur_b = borrow_in % D_odd;
    b_in[0] = borrow_in;
    for (size_t b = 0U; b < nb; ++b) {
        const uint64_t diff =
            (cur_b >= block_mod[b]) ? (cur_b - block_mod[b]) : (cur_b + D_odd - block_mod[b]);
        const size_t blen = bhi[b] - blo[b];
        const size_t inv_idx = (PERIOD - (blen % PERIOD)) % PERIOD;
        cur_b = (diff * POW_TBL[inv_idx]) % D_odd;
        b_in[b + 1U] = cur_b;
    }

    std::atomic<bool> mismatch{false};
    uint64_t last_borrow = 0ULL;
    pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t b = beg; b < end; ++b) {
            const uint64_t out_b = div_range(blo[b], bhi[b], b_in[b]);
            if (b + 1U < nb) {
                if (out_b != b_in[b + 1U]) {
                    mismatch.store(true, std::memory_order_relaxed);
                }
            } else {
                last_borrow = out_b;
            }
        }
    });
    if (mismatch.load(std::memory_order_relaxed)) {
        throw std::runtime_error("div_exact_odd_chunk_par: boundary borrow mismatch");
    }
    return last_borrow;
}

// Shared Pass-2 carry propagation helper for parallel 2-pass signed limb loops.
[[nodiscard]] inline __int128 propagate_signed_block_carries(
    uint64_t* dst,
    const std::vector<size_t>& blo,
    const std::vector<size_t>& bhi,
    const std::vector<__int128>& bcarry) noexcept {
    __int128 inc = bcarry[0];
    for (size_t blk = 1U; blk < blo.size(); ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && inc != 0) {
            const __int128 s = static_cast<__int128>(dst[i]) + inc;
            dst[i] = static_cast<uint64_t>(s);
            inc = s >> 64;
            ++i;
        }
        inc += bcarry[blk];
    }
    return inc;
}

inline void negate_twos_comp_buf_par(uint64_t* dst,
                                     size_t n,
                                     uint64_t& carry,
                                     ThreadPool* pool) noexcept {
    if (n == 0U) {
        return;
    }
    const size_t nb = (n >= 65536U && pool != nullptr && pool->thread_count() > 1U)
                          ? std::min<size_t>(pool->thread_count(), n / 32768U)
                          : 1U;
    if (nb == 1U) {
        uint64_t c = carry;
        for (size_t i = 0; i < n; ++i) {
            const uint64_t inv = ~dst[i];
            const uint64_t sum = inv + c;
            c = (sum < inv) ? 1ULL : 0ULL;
            dst[i] = sum;
        }
        carry = c;
        return;
    }
    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<uint64_t> bcarry(nb, 0ULL);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = (blk * n) / nb;
        bhi[blk] = ((blk + 1U) * n) / nb;
    }
    pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            uint64_t c = (blk == 0U) ? carry : 0ULL;
            for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                const uint64_t inv = ~dst[i];
                const uint64_t sum = inv + c;
                c = (sum < inv) ? 1ULL : 0ULL;
                dst[i] = sum;
            }
            bcarry[blk] = c;
        }
    });
    uint64_t inc = bcarry[0];
    for (size_t blk = 1U; blk < nb; ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && inc != 0ULL) {
            const uint64_t s = dst[i] + inc;
            inc = (s < dst[i]) ? 1ULL : 0ULL;
            dst[i] = s;
            ++i;
        }
        inc += bcarry[blk];
    }
    carry = inc;
}

inline void negate_twos_comp_inplace(SlabBigInt& s, size_t win_limbs, ThreadPool* pool = nullptr) {
    const uint64_t n = s.size_limbs();
    if (n == 0ULL) {
        return;
    }
    uint64_t carry = 1ULL;
    if (!s.is_on_disk()) {
        negate_twos_comp_buf_par(s.ram_data(), static_cast<size_t>(n), carry, pool);
        return;
    }
    const size_t w = static_cast<size_t>(
        std::min<uint64_t>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec buf = HugeU64Vec::alloc_uninit(w);
    for (uint64_t off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n - off));
        s.read_window(off, buf.data(), batch);
        negate_twos_comp_buf_par(buf.data(), batch, carry, pool);
        s.write_window(off, buf.data(), batch);
    }
}

// Evaluates A_homog(p, q) = sum_{j=0}^{k-1} a_j * p^j * q^{k-1-j} in 24T parallel + THP zero-copy.
inline void eval_toom_point_view(const SlabView& v,
                                 int k,
                                 uint64_t B,
                                 ToomPoint pt,
                                 SignedSlab& out,
                                 bool keep_in_ram,
                                 const OocContext& ctx) {
    out.mag.clear();
    out.sign = 0;
    const size_t w = std::max<size_t>(1U, ctx.stream_window_limbs);
    const uint64_t eval_limbs = B + 1ULL;

    // Fast path for point 0 ({0,1} -> slice 0) and point inf ({1,0} -> slice k-1)
    if ((pt.p == 0 && pt.q == 1) || (pt.p == 1 && pt.q == 0)) {
        const uint64_t slice_off = (pt.p == 0) ? 0ULL : (static_cast<uint64_t>(k - 1) * B);
        if (slice_off >= v.limb_len) {
            return;
        }
        const uint64_t copy_len = std::min<uint64_t>(B, v.limb_len - slice_off);
        if (keep_in_ram || !v.is_on_disk()) {
            out.mag.init_ram_uninit(copy_len);
            if (!v.is_on_disk()) {
                const uint64_t* src = v.slab->ram_data() + v.limb_off + slice_off;
                uint64_t* dst = out.mag.ram_data();
                if (copy_len >= 65536ULL && ctx.pool != nullptr && ctx.pool->thread_count() > 1U) {
                    const size_t nb = std::min<size_t>(ctx.pool->thread_count(),
                                                       static_cast<size_t>(copy_len) / 32768U);
                    ctx.pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                        for (size_t blk = beg; blk < end; ++blk) {
                            const size_t lo = (blk * static_cast<size_t>(copy_len)) / nb;
                            const size_t hi = ((blk + 1U) * static_cast<size_t>(copy_len)) / nb;
                            std::memcpy(dst + lo, src + lo, (hi - lo) * sizeof(uint64_t));
                        }
                    });
                } else {
                    std::memcpy(dst, src, static_cast<size_t>(copy_len) * sizeof(uint64_t));
                }
            } else {
                const size_t cw = static_cast<size_t>(std::min<uint64_t>(w, copy_len));
                for (uint64_t off = 0; off < copy_len; off += cw) {
                    const size_t take = static_cast<size_t>(
                        std::min<uint64_t>(static_cast<uint64_t>(cw), copy_len - off));
                    v.read_window(slice_off + off, out.mag.ram_data() + off, take);
                }
            }
            out.mag.trim_trailing_zeros(w);
        } else {
            out.mag.init_disk(ctx.io, ctx.tracker, 0);
            const size_t cw = static_cast<size_t>(std::min<uint64_t>(w, copy_len));
            HugeU64Vec tmp = HugeU64Vec::alloc_uninit(cw);
            for (uint64_t off = 0; off < copy_len; off += cw) {
                const size_t take = static_cast<size_t>(
                    std::min<uint64_t>(static_cast<uint64_t>(cw), copy_len - off));
                v.read_window(slice_off + off, tmp.data(), take);
                out.mag.write_window(off, tmp.data(), take);
            }
            out.mag.set_logical_limbs(copy_len);
            out.mag.trim_trailing_zeros(w);
        }
        out.sign = out.mag.is_zero() ? 0 : 1;
        return;
    }

    std::array<int, 6> nz_j{};
    std::array<int64_t, 6> nz_w{};
    int nz_cnt = 0;
    for (int j = 0; j < k; ++j) {
        int64_t p_pow = 1;
        for (int e = 0; e < j; ++e) {
            p_pow *= pt.p;
        }
        int64_t q_pow = 1;
        for (int e = 0; e < (k - 1 - j); ++e) {
            q_pow *= pt.q;
        }
        const int64_t wj = p_pow * q_pow;
        if (wj != 0) {
            nz_j[static_cast<size_t>(nz_cnt)] = j;
            nz_w[static_cast<size_t>(nz_cnt)] = wj;
            ++nz_cnt;
        }
    }

    // Fast all-RAM 24T path (zero intermediate slice_bufs or out_buf copies)
    if (!v.is_on_disk() && keep_in_ram) {
        out.mag.init_ram_uninit(eval_limbs);
        const uint64_t* src = v.slab->ram_data() + v.limb_off;
        const size_t nsrc = static_cast<size_t>(v.limb_len);
        uint64_t* dst = out.mag.ram_data();
        const size_t n_eval = static_cast<size_t>(eval_limbs);
        const size_t nb = (n_eval >= 65536U && ctx.pool != nullptr && ctx.pool->thread_count() > 1U)
                              ? std::min<size_t>(ctx.pool->thread_count(), n_eval / 32768U)
                              : 1U;
        auto eval_ram_slice = [&](size_t lo, size_t hi) noexcept -> __int128 {
            __int128 c = 0;
            for (size_t i = lo; i < hi; ++i) {
                __int128 s = c;
                if (i < static_cast<size_t>(B)) {
                    for (int t = 0; t < nz_cnt; ++t) {
                        const size_t idx =
                            static_cast<size_t>(nz_j[static_cast<size_t>(t)]) * static_cast<size_t>(B) +
                            i;
                        if (idx < nsrc) {
                            s += static_cast<__int128>(nz_w[static_cast<size_t>(t)]) *
                                 static_cast<__int128>(src[idx]);
                        }
                    }
                }
                dst[i] = static_cast<uint64_t>(s);
                c = s >> 64;
            }
            return c;
        };
        if (nb == 1U) {
            (void)eval_ram_slice(0U, n_eval);
        } else {
            std::vector<size_t> blo(nb);
            std::vector<size_t> bhi(nb);
            std::vector<__int128> bcarry(nb, 0);
            for (size_t blk = 0; blk < nb; ++blk) {
                blo[blk] = (blk * n_eval) / nb;
                bhi[blk] = ((blk + 1U) * n_eval) / nb;
            }
            ctx.pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    bcarry[blk] = eval_ram_slice(blo[blk], bhi[blk]);
                }
            });
            (void)propagate_signed_block_carries(dst, blo, bhi, bcarry);
        }
        if ((dst[n_eval - 1U] >> 63U) != 0ULL) {
            uint64_t c = 1ULL;
            negate_twos_comp_buf_par(dst, n_eval, c, ctx.pool);
            out.sign = -1;
        } else {
            out.sign = 1;
        }
        out.mag.trim_trailing_zeros(w);
        out.normalize_zero();
        return;
    }

    const bool out_in_ram = keep_in_ram || !v.is_on_disk();
    if (out_in_ram) {
        out.mag.init_ram_uninit(eval_limbs);
    } else {
        out.mag.init_disk(ctx.io, ctx.tracker, 0);
    }

    const size_t cw = static_cast<size_t>(std::min<uint64_t>(w, eval_limbs));
    std::array<HugeU64Vec, 6> slice_bufs;
    for (int t = 0; t < nz_cnt; ++t) {
        slice_bufs[static_cast<size_t>(t)] = HugeU64Vec::alloc_uninit(cw);
    }
    HugeU64Vec out_buf;
    if (!out_in_ram) {
        out_buf = HugeU64Vec::alloc_uninit(cw);
    }

    __int128 carry = 0;
    uint64_t top_limb = 0ULL;
    for (uint64_t off = 0; off < eval_limbs; off += cw) {
        const size_t batch = static_cast<size_t>(
            std::min<uint64_t>(static_cast<uint64_t>(cw), eval_limbs - off));
        const size_t slice_batch =
            (off < B) ? static_cast<size_t>(std::min<uint64_t>(batch, B - off)) : 0U;

        for (int t = 0; t < nz_cnt; ++t) {
            if (slice_batch == 0U) {
                continue;
            }
            const uint64_t slice_start = static_cast<uint64_t>(nz_j[static_cast<size_t>(t)]) * B;
            const uint64_t slice_end = slice_start + B;
            const uint64_t read_off = slice_start + off;
            if (read_off < slice_end) {
                const size_t take = static_cast<size_t>(
                    std::min<uint64_t>(slice_batch, slice_end - read_off));
                v.read_window(read_off, slice_bufs[static_cast<size_t>(t)].data(), take);
                if (take < slice_batch) {
                    std::memset(slice_bufs[static_cast<size_t>(t)].data() + take, 0,
                                (slice_batch - take) * sizeof(uint64_t));
                }
            } else {
                std::memset(slice_bufs[static_cast<size_t>(t)].data(), 0,
                            slice_batch * sizeof(uint64_t));
            }
        }

        uint64_t* dst = out_in_ram ? (out.mag.ram_data() + off) : out_buf.data();
        const size_t nb = (batch >= 65536U && ctx.pool != nullptr && ctx.pool->thread_count() > 1U)
                              ? std::min<size_t>(ctx.pool->thread_count(), batch / 32768U)
                              : 1U;
        if (nb == 1U) {
            for (size_t i = 0; i < batch; ++i) {
                __int128 sum = carry;
                if (i < slice_batch) {
                    for (int t = 0; t < nz_cnt; ++t) {
                        sum += static_cast<__int128>(nz_w[static_cast<size_t>(t)]) *
                               static_cast<__int128>(slice_bufs[static_cast<size_t>(t)][i]);
                    }
                }
                dst[i] = static_cast<uint64_t>(sum);
                carry = sum >> 64;
            }
        } else {
            std::vector<size_t> blo(nb);
            std::vector<size_t> bhi(nb);
            std::vector<__int128> bcarry(nb, 0);
            for (size_t blk = 0; blk < nb; ++blk) {
                blo[blk] = (blk * batch) / nb;
                bhi[blk] = ((blk + 1U) * batch) / nb;
            }
            ctx.pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    __int128 c = (blk == 0U) ? carry : 0;
                    for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                        __int128 sum = c;
                        if (i < slice_batch) {
                            for (int t = 0; t < nz_cnt; ++t) {
                                sum += static_cast<__int128>(nz_w[static_cast<size_t>(t)]) *
                                       static_cast<__int128>(slice_bufs[static_cast<size_t>(t)][i]);
                            }
                        }
                        dst[i] = static_cast<uint64_t>(sum);
                        c = sum >> 64;
                    }
                    bcarry[blk] = c;
                }
            });
            carry = propagate_signed_block_carries(dst, blo, bhi, bcarry);
        }

        if (!out_in_ram) {
            out.mag.write_window(off, out_buf.data(), batch);
        }
        if (off + batch == eval_limbs) {
            top_limb = dst[batch - 1U];
        }
    }
    if (!out_in_ram) {
        out.mag.set_logical_limbs(eval_limbs);
    }

    if ((top_limb >> 63U) != 0ULL) {
        negate_twos_comp_inplace(out.mag, w, ctx.pool);
        out.sign = -1;
    } else {
        out.sign = 1;
    }
    out.mag.trim_trailing_zeros(w);
    out.normalize_zero();
}

// Single-pass 24T branch-free sub-interval accumulation of a RAM product vi into acc (RAM or disk).
inline void accumulate_ram_product_into_acc(SlabBigInt& acc,
                                            uint64_t B,
                                            int m,
                                            const std::array<int64_t, 11>& coeffs,
                                            const uint64_t* vi,
                                            uint64_t vi_len,
                                            size_t win_limbs,
                                            ThreadPool* pool,
                                            bool& acc_initialized) {
    if (vi_len == 0ULL) {
        return;
    }
    const uint64_t n_acc = acc.size_limbs();
    if (n_acc == 0ULL) {
        return;
    }

    struct Term {
        uint64_t base;
        uint64_t stop;
        int64_t coeff;
    };
    std::array<Term, 11> terms{};
    int n_terms = 0;
    uint64_t active_lo = n_acc;
    for (int j = 0; j < m; ++j) {
        const int64_t cj = coeffs[static_cast<size_t>(j)];
        if (cj == 0) {
            continue;
        }
        const uint64_t base = static_cast<uint64_t>(j) * B;
        if (base >= n_acc) {
            continue;
        }
        const uint64_t stop = std::min<uint64_t>(n_acc, base + vi_len);
        terms[static_cast<size_t>(n_terms++)] = Term{base, stop, cj};
        if (base < active_lo) {
            active_lo = base;
        }
    }
    if (n_terms == 0 || active_lo >= n_acc) {
        return;
    }

    std::array<uint64_t, 24> raw_pts{};
    size_t n_pts = 0;
    raw_pts[n_pts++] = 0ULL;
    raw_pts[n_pts++] = n_acc;
    for (int t = 0; t < n_terms; ++t) {
        raw_pts[n_pts++] = terms[static_cast<size_t>(t)].base;
        raw_pts[n_pts++] = terms[static_cast<size_t>(t)].stop;
    }
    std::sort(raw_pts.begin(), raw_pts.begin() + static_cast<std::ptrdiff_t>(n_pts));
    n_pts = static_cast<size_t>(
        std::unique(raw_pts.begin(), raw_pts.begin() + static_cast<std::ptrdiff_t>(n_pts)) -
        raw_pts.begin());

    auto accum_subrange = [&](uint64_t* buf, uint64_t buf_base, size_t lo, size_t hi,
                              __int128 c) noexcept -> __int128 {
        const uint64_t g_lo = buf_base + lo;
        const uint64_t g_hi = buf_base + hi;
        for (size_t p = 0; p + 1U < n_pts; ++p) {
            const uint64_t s0 = std::max(g_lo, raw_pts[p]);
            const uint64_t s1 = std::min(g_hi, raw_pts[p + 1U]);
            if (s0 >= s1) {
                continue;
            }
            const uint64_t* ptrs[11];
            int64_t cs[11];
            int nt = 0;
            for (int t = 0; t < n_terms; ++t) {
                if (s0 >= terms[static_cast<size_t>(t)].base &&
                    s0 < terms[static_cast<size_t>(t)].stop) {
                    ptrs[nt] = vi + (s0 - terms[static_cast<size_t>(t)].base);
                    cs[nt] = terms[static_cast<size_t>(t)].coeff;
                    ++nt;
                }
            }
            const size_t len = static_cast<size_t>(s1 - s0);
            uint64_t* dst = buf + static_cast<size_t>(s0 - buf_base);
            if (nt == 0) {
                for (size_t k = 0; k < len && c != 0; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) + c;
                    dst[k] = static_cast<uint64_t>(s);
                    c = s >> 64;
                }
            } else if (nt == 1) {
                const uint64_t* p0 = ptrs[0];
                const __int128 c0 = static_cast<__int128>(cs[0]);
                for (size_t k = 0; k < len; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) +
                                       c0 * static_cast<__int128>(p0[k]) + c;
                    dst[k] = static_cast<uint64_t>(s);
                    c = s >> 64;
                }
            } else if (nt == 2) {
                const uint64_t* p0 = ptrs[0];
                const uint64_t* p1 = ptrs[1];
                const __int128 c0 = static_cast<__int128>(cs[0]);
                const __int128 c1 = static_cast<__int128>(cs[1]);
                for (size_t k = 0; k < len; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) +
                                       c0 * static_cast<__int128>(p0[k]) +
                                       c1 * static_cast<__int128>(p1[k]) + c;
                    dst[k] = static_cast<uint64_t>(s);
                    c = s >> 64;
                }
            } else {
                for (size_t k = 0; k < len; ++k) {
                    __int128 s = static_cast<__int128>(dst[k]) + c;
                    for (int t = 0; t < nt; ++t) {
                        s += static_cast<__int128>(cs[t]) * static_cast<__int128>(ptrs[t][k]);
                    }
                    dst[k] = static_cast<uint64_t>(s);
                    c = s >> 64;
                }
            }
        }
        return c;
    };

    auto accum_window_par = [&](uint64_t* buf, uint64_t buf_base, size_t batch,
                                __int128& carry) {
        const size_t nb = (batch >= 65536U && pool != nullptr && pool->thread_count() > 1U)
                              ? std::min<size_t>(pool->thread_count(), batch / 32768U)
                              : 1U;
        if (nb == 1U) {
            carry = accum_subrange(buf, buf_base, 0U, batch, carry);
            return;
        }
        std::vector<size_t> blo(nb);
        std::vector<size_t> bhi(nb);
        std::vector<__int128> bcarry(nb, 0);
        for (size_t blk = 0; blk < nb; ++blk) {
            blo[blk] = (blk * batch) / nb;
            bhi[blk] = ((blk + 1U) * batch) / nb;
        }
        pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
            for (size_t blk = beg; blk < end; ++blk) {
                bcarry[blk] = accum_subrange(buf, buf_base, blo[blk], bhi[blk],
                                             (blk == 0U) ? carry : static_cast<__int128>(0));
            }
        });
        carry = propagate_signed_block_carries(buf, blo, bhi, bcarry);
    };

    if (!acc.is_on_disk()) {
        uint64_t* dst = acc.ram_data();
        const size_t span = static_cast<size_t>(n_acc - active_lo);
        __int128 carry = 0;
        accum_window_par(dst + static_cast<size_t>(active_lo), active_lo, span, carry);
        acc_initialized = true;
        return;
    }

    // Disk acc: align start to 512 limbs (4096 B) for zero-copy O_DIRECT qd=16;
    // on first point (!acc_initialized), skip reading zeros from disk completely!
    const uint64_t start_off = acc_initialized ? (active_lo & ~511ULL) : 0ULL;
    const size_t w_raw = std::max<size_t>(1U, win_limbs);
    const size_t w_aligned = (w_raw >= 512U) ? ((w_raw / 512U) * 512U) : w_raw;
    const size_t w_eff = static_cast<size_t>(
        std::min<uint64_t>(static_cast<uint64_t>(w_aligned), n_acc - start_off));
    HugeU64Vec buf = HugeU64Vec::alloc_uninit(w_eff);

    __int128 carry = 0;
    for (uint64_t off = start_off; off < n_acc; off += w_eff) {
        const size_t batch = static_cast<size_t>(
            std::min<uint64_t>(static_cast<uint64_t>(w_eff), n_acc - off));
        if (acc_initialized) {
            acc.read_window(off, buf.data(), batch);
        } else if (batch >= 65536U && pool != nullptr && pool->thread_count() > 1U) {
            const size_t nb = std::min<size_t>(pool->thread_count(), batch / 32768U);
            pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    const size_t lo = (blk * batch) / nb;
                    const size_t hi = ((blk + 1U) * batch) / nb;
                    std::memset(buf.data() + lo, 0, (hi - lo) * sizeof(uint64_t));
                }
            });
        } else {
            std::memset(buf.data(), 0, batch * sizeof(uint64_t));
        }
        accum_window_par(buf.data(), off, batch, carry);
        acc.write_window(off, buf.data(), batch);
    }
    acc_initialized = true;
}

inline void accumulate_chunk_row(SlabBigInt& acc,
                                 uint64_t start_idx,
                                 const uint64_t* chunk,
                                 size_t count,
                                 int64_t coeff,
                                 __int128& row_carry,
                                 std::vector<uint64_t>& scratch) {
    const uint64_t n_acc = acc.size_limbs();
    if (start_idx >= n_acc || count == 0U || coeff == 0) {
        return;
    }
    const size_t take = static_cast<size_t>(
        std::min<uint64_t>(static_cast<uint64_t>(count), n_acc - start_idx));
    if (scratch.size() < take) {
        scratch.resize(take);
    }
    acc.read_window(start_idx, scratch.data(), take);
    for (size_t i = 0; i < take; ++i) {
        const __int128 sum = static_cast<__int128>(scratch[i]) +
                             static_cast<__int128>(coeff) * static_cast<__int128>(chunk[i]) +
                             row_carry;
        scratch[i] = static_cast<uint64_t>(sum);
        row_carry = sum >> 64;
    }
    acc.write_window(start_idx, scratch.data(), take);
}

inline void propagate_carry_row(SlabBigInt& acc,
                                uint64_t start_idx,
                                __int128 carry,
                                size_t win_limbs) {
    const uint64_t n_acc = acc.size_limbs();
    if (carry == 0 || start_idx >= n_acc) {
        return;
    }
    const size_t w = std::max<size_t>(1U, win_limbs);
    std::vector<uint64_t> buf(w);
    uint64_t off = start_idx;
    while (off < n_acc && carry != 0) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(w), n_acc - off));
        acc.read_window(off, buf.data(), batch);
        size_t touched = 0;
        for (size_t i = 0; i < batch && carry != 0; ++i) {
            const __int128 sum = static_cast<__int128>(buf[i]) + carry;
            buf[i] = static_cast<uint64_t>(sum);
            carry = sum >> 64;
            touched = i + 1U;
        }
        acc.write_window(off, buf.data(), touched);
        off += touched;
    }
}

// Fused single-pass finalization: sign-bit E-22 guard + 24T shr(shift_bits) + 24T div_exact_odd
// + PUNCH_HOLE BEFORE writing destination so live(acc) + live(dst) stays strictly <= 1.00 S(N).
inline void finalize_acc_fused(SlabBigInt& acc,
                               unsigned shift_bits,
                               uint64_t denom_odd,
                               uint64_t denom_odd_inv,
                               NormalizedStreamEmitter& emitter,
                               bool punch_acc,
                               size_t win_limbs,
                               ThreadPool* pool = nullptr,
                               uint64_t emit_limit_limbs = std::numeric_limits<uint64_t>::max(),
                               SlabBigInt* carry_out = nullptr,
                               SlabBigInt* direct_ram_out = nullptr) {
    (void)denom_odd_inv;
    const uint64_t n_acc = acc.size_limbs();
    if (n_acc == 0ULL) {
        acc.clear();
        return;
    }

    // E-22 guard: two's-complement accumulator must be non-negative before exact division
    uint64_t ms_limb = 0ULL;
    acc.read_window(n_acc - 1ULL, &ms_limb, 1U);
    if ((ms_limb >> 63U) != 0ULL) {
        throw std::runtime_error(
            "finalize_acc_fused: negative two's-complement accumulator (E-22)");
    }

    const uint64_t shift_mask = (shift_bits > 0U) ? ((1ULL << shift_bits) - 1ULL) : 0ULL;
    const unsigned lshift = (shift_bits > 0U) ? (64U - shift_bits) : 0U;

    // Fast in-place 24T RAM finalization when acc is in RAM and no SB carry split is needed.
    if (!acc.is_on_disk() && emit_limit_limbs == std::numeric_limits<uint64_t>::max() &&
        carry_out == nullptr) {
        uint64_t* data = acc.ram_data();
        const size_t n = static_cast<size_t>(n_acc);
        shr_exact_small_buf_par(data, n, shift_bits, pool);
        uint64_t final_borrow = 0ULL;
        if (denom_odd == 3ULL) {
            final_borrow = div_exact_odd_chunk_par<3ULL, INV_MOD64_3>(data, n, 0ULL, pool);
        } else if (denom_odd == 45ULL) {
            final_borrow = div_exact_odd_chunk_par<45ULL, INV_MOD64_45>(data, n, 0ULL, pool);
        } else if (denom_odd == 1575ULL) {
            final_borrow = div_exact_odd_chunk_par<1575ULL, INV_MOD64_1575>(data, n, 0ULL, pool);
        } else if (denom_odd == 7875ULL) {
            final_borrow = div_exact_odd_chunk_par<7875ULL, INV_MOD64_7875>(data, n, 0ULL, pool);
        } else if (denom_odd != 1ULL) {
            throw std::invalid_argument("finalize_acc_fused: unsupported odd divisor");
        }
        if (final_borrow != 0ULL) {
            throw std::runtime_error("finalize_acc_fused: non-zero final borrow in div_exact_odd");
        }
        acc.trim_trailing_zeros(win_limbs);
        if (direct_ram_out != nullptr) {
            *direct_ram_out = std::move(acc);
            return;
        }
        const size_t step = (win_limbs >= 512U) ? ((win_limbs / 512U) * 512U)
                                                : std::max<size_t>(1U, win_limbs);
        const uint64_t out_len = acc.size_limbs();
        const uint64_t* src = acc.ram_data();
        for (uint64_t off = 0; off < out_len; off += step) {
            const size_t batch = static_cast<size_t>(
                std::min<uint64_t>(static_cast<uint64_t>(step), out_len - off));
            emitter.emit(src + off, batch);
        }
        acc.clear();
        return;
    }

    // Align streaming step to 512 limbs (4096 B) when possible so O_DIRECT & PUNCH_HOLE align cleanly.
    const size_t step_raw = (win_limbs >= 512U) ? ((win_limbs / 512U) * 512U)
                                                : std::max<size_t>(1U, win_limbs);
    const size_t step = static_cast<size_t>(
        std::min<uint64_t>(static_cast<uint64_t>(step_raw), n_acc));
    HugeU64Vec in_buf = HugeU64Vec::alloc_uninit(step + 1U);
    HugeU64Vec out_buf = HugeU64Vec::alloc_uninit(step);

    uint64_t borrow = 0ULL;
    uint64_t carry_written = 0ULL;

    for (uint64_t off = 0; off < n_acc; off += step) {
        const size_t batch =
            static_cast<size_t>(std::min<uint64_t>(static_cast<uint64_t>(step), n_acc - off));
        acc.read_window(off, in_buf.data(), batch);
        if (shift_bits > 0U && off + batch < n_acc) {
            acc.read_window(off + batch, &in_buf[batch], 1U);
        } else {
            in_buf[batch] = 0ULL;
        }
        if (off == 0ULL && shift_bits > 0U && (in_buf[0] & shift_mask) != 0ULL) {
            throw std::runtime_error("finalize_acc_fused: non-zero shift remainder");
        }

        if (shift_bits == 0U) {
            if (batch >= 65536U && pool != nullptr && pool->thread_count() > 1U) {
                const size_t nb = std::min<size_t>(pool->thread_count(), batch / 32768U);
                pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                    for (size_t blk = beg; blk < end; ++blk) {
                        const size_t lo = (blk * batch) / nb;
                        const size_t hi = ((blk + 1U) * batch) / nb;
                        std::memcpy(out_buf.data() + lo, in_buf.data() + lo,
                                    (hi - lo) * sizeof(uint64_t));
                    }
                });
            } else {
                std::memcpy(out_buf.data(), in_buf.data(), batch * sizeof(uint64_t));
            }
        } else if (batch >= 65536U && pool != nullptr && pool->thread_count() > 1U) {
            const size_t nb = std::min<size_t>(pool->thread_count(), batch / 32768U);
            pool->parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    const size_t lo = (blk * batch) / nb;
                    const size_t hi = ((blk + 1U) * batch) / nb;
                    for (size_t i = lo; i < hi; ++i) {
                        out_buf[i] = (in_buf[i] >> shift_bits) | (in_buf[i + 1U] << lshift);
                    }
                }
            });
        } else {
            for (size_t i = 0; i < batch; ++i) {
                out_buf[i] = (in_buf[i] >> shift_bits) | (in_buf[i + 1U] << lshift);
            }
        }

        if (denom_odd == 3ULL) {
            borrow = div_exact_odd_chunk_par<3ULL, INV_MOD64_3>(out_buf.data(), batch, borrow, pool);
        } else if (denom_odd == 45ULL) {
            borrow =
                div_exact_odd_chunk_par<45ULL, INV_MOD64_45>(out_buf.data(), batch, borrow, pool);
        } else if (denom_odd == 1575ULL) {
            borrow = div_exact_odd_chunk_par<1575ULL, INV_MOD64_1575>(out_buf.data(), batch, borrow,
                                                                      pool);
        } else if (denom_odd == 7875ULL) {
            borrow = div_exact_odd_chunk_par<7875ULL, INV_MOD64_7875>(out_buf.data(), batch, borrow,
                                                                      pool);
        } else if (denom_odd != 1ULL) {
            throw std::invalid_argument("finalize_acc_fused: unsupported odd divisor");
        }

        // Punch consumed prefix of acc BEFORE writing destination to keep peak disk flat (+0.00x).
        if (punch_acc && acc.is_on_disk()) {
            acc.punch_consumed_prefix_limbs(off + batch);
        }

        if (off + batch <= emit_limit_limbs) {
            emitter.emit(out_buf.data(), batch);
        } else if (off >= emit_limit_limbs) {
            if (carry_out != nullptr) {
                carry_out->write_window(off - emit_limit_limbs, out_buf.data(), batch);
                carry_written = (off - emit_limit_limbs) + batch;
            }
        } else {
            const size_t low_part = static_cast<size_t>(emit_limit_limbs - off);
            emitter.emit(out_buf.data(), low_part);
            if (carry_out != nullptr && batch > low_part) {
                carry_out->write_window(0ULL, out_buf.data() + low_part, batch - low_part);
                carry_written = batch - low_part;
            }
        }
    }

    if (borrow != 0ULL) {
        throw std::runtime_error("finalize_acc_fused: non-zero final borrow in div_exact_odd");
    }

    acc.clear();

    if (carry_out != nullptr) {
        carry_out->set_logical_limbs(carry_written);
        carry_out->trim_trailing_zeros(step);
    }
}

inline void ensure_disk_acc_zeroed(SlabBigInt& acc, size_t w, bool& acc_initialized) {
    if (acc_initialized || !acc.is_on_disk()) {
        return;
    }
    const uint64_t n_acc = acc.size_limbs();
    const size_t cw = static_cast<size_t>(std::min<uint64_t>(w, std::max<uint64_t>(n_acc, 1ULL)));
    HugeU64Vec zeros = HugeU64Vec::alloc_uninit(cw);
    std::memset(zeros.data(), 0, cw * sizeof(uint64_t));
    for (uint64_t off = 0; off < n_acc; off += cw) {
        const size_t take = static_cast<size_t>(
            std::min<uint64_t>(static_cast<uint64_t>(cw), n_acc - off));
        acc.write_window(off, zeros.data(), take);
    }
    acc_initialized = true;
}

// Estimates peak RAM bytes required by the recursive subtree strictly below acc at `depth`
// assuming all inner levels L >= depth + 1 remain in RAM (matching SolveOptimalToomChain FULL_RAM(L>=1)).
[[nodiscard]] inline uint64_t estimate_toom_inner_ram_bytes(uint64_t n_max,
                                                            const std::vector<int>& chain,
                                                            size_t depth,
                                                            bool is_square,
                                                            uint64_t leaf_limbs) noexcept {
    if (depth >= chain.size() || (leaf_limbs > 0ULL && n_max <= leaf_limbs)) {
        return (is_square ? 3ULL : 4ULL) * n_max * sizeof(uint64_t);
    }
    const int k = chain[depth];
    const uint64_t B = (n_max + static_cast<uint64_t>(k) - 1ULL) / static_cast<uint64_t>(k);
    const uint64_t eval_limbs = B + 1ULL;
    const uint64_t eval_pair_bytes =
        (is_square ? 1ULL : 2ULL) * eval_limbs * sizeof(uint64_t);
    if (depth + 1U >= chain.size() || (leaf_limbs > 0ULL && eval_limbs <= leaf_limbs)) {
        return eval_pair_bytes + 2ULL * eval_limbs * sizeof(uint64_t);
    }
    const int k_next = chain[depth + 1U];
    const uint64_t B_next =
        (eval_limbs + static_cast<uint64_t>(k_next) - 1ULL) / static_cast<uint64_t>(k_next);
    const uint64_t sub_acc_bytes =
        (2ULL * static_cast<uint64_t>(k_next) * B_next + 1ULL) * sizeof(uint64_t);
    return eval_pair_bytes + sub_acc_bytes +
           estimate_toom_inner_ram_bytes(eval_limbs, chain, depth + 1U, is_square, leaf_limbs);
}

inline void mul_ooc_toom_views(const SlabView& va,
                               const SlabView& vb,
                               SlabBigInt* out_slab,
                               const std::vector<int>& chain,
                               size_t depth,
                               bool is_square,
                               const OocContext& ctx,
                               FinalStreamSink* root_sink,
                               uint64_t rem_ram_cache);

inline void accumulate_toom_into_acc(const SlabView& va,
                                     const SlabView& vb,
                                     SlabBigInt& acc,
                                     uint64_t B,
                                     const std::vector<int>& chain,
                                     size_t depth,
                                     bool is_square,
                                     int64_t scale_mult,
                                     const OocContext& ctx,
                                     uint64_t rem_ram_cache,
                                     bool& acc_initialized) {
    const int k = chain[depth];
    const ToomSpec& spec = toom_spec(k);
    const int m = spec.m;
    const size_t w = std::max<size_t>(1U, ctx.stream_window_limbs);

    const bool next_is_ram_leaf =
        (depth + 1U >= chain.size()) || (B + 1ULL <= ctx.leaf_limbs);
    const uint64_t eval_pair_bytes =
        (is_square ? 1ULL : 2ULL) * (B + 1ULL) * sizeof(uint64_t);
    const bool eval_in_ram = next_is_ram_leaf || (eval_pair_bytes <= rem_ram_cache);
    const uint64_t sub_rem_ram =
        eval_in_ram ? ((rem_ram_cache > eval_pair_bytes) ? (rem_ram_cache - eval_pair_bytes) : 0ULL)
                    : rem_ram_cache;

    HugeU64Vec vi_buf;
    if (next_is_ram_leaf) {
        vi_buf = HugeU64Vec::alloc_uninit(static_cast<size_t>(2ULL * (B + 1ULL)));
        if (ctx.pool != nullptr) {
            vi_buf.prefault_thp_par(*ctx.pool);
        }
    }

    for (int i = 0; i < m; ++i) {
        SignedSlab ea;
        SignedSlab eb;
        eval_toom_point_view(va, k, B, spec.pts[static_cast<size_t>(i)], ea, eval_in_ram, ctx);
        if (ea.sign == 0) {
            continue;
        }
        if (!is_square) {
            eval_toom_point_view(vb, k, B, spec.pts[static_cast<size_t>(i)], eb, eval_in_ram, ctx);
            if (eb.sign == 0) {
                ea.mag.clear();
                continue;
            }
        }

        const int64_t prod_sign =
            static_cast<int64_t>(ea.sign) *
            static_cast<int64_t>(is_square ? ea.sign : eb.sign) * scale_mult;
        std::array<int64_t, 11> coeffs{};
        for (int j = 0; j < m; ++j) {
            coeffs[static_cast<size_t>(j)] =
                prod_sign * spec.M[static_cast<size_t>(j)][static_cast<size_t>(i)];
        }

        if (next_is_ram_leaf) {
            HugeU64Vec a_ram = ea.mag.is_on_disk() ? HugeU64Vec{} : ea.mag.take_fast_ram();
            if (ea.mag.is_on_disk()) {
                ea.mag.load_to_huge(a_ram);
                ea.mag.clear();
            }
            HugeU64Vec b_ram;
            if (!is_square) {
                if (eb.mag.is_on_disk()) {
                    eb.mag.load_to_huge(b_ram);
                    eb.mag.clear();
                } else {
                    b_ram = eb.mag.take_fast_ram();
                }
            }
            const size_t na = a_ram.size();
            const size_t nb = is_square ? na : b_ram.size();
            if (na > 0U && nb > 0U) {
                const size_t vcap = na + nb;
                if (vi_buf.size() < vcap) {
                    vi_buf = HugeU64Vec::alloc_uninit(vcap);
                    if (ctx.pool != nullptr) {
                        vi_buf.prefault_thp_par(*ctx.pool);
                    }
                }
                if (!ctx.leaf_hook) {
                    throw std::invalid_argument("mul_ooc_toom: leaf_hook must be set");
                }
                ctx.leaf_hook(a_ram.data(), na, is_square ? a_ram.data() : b_ram.data(), nb,
                              vi_buf.data(), vcap, is_square);
                size_t vlen = vcap;
                while (vlen > 0U && vi_buf[vlen - 1U] == 0ULL) {
                    --vlen;
                }
                a_ram.clear();
                b_ram.clear();
                accumulate_ram_product_into_acc(acc, B, m, coeffs, vi_buf.data(), vlen, w,
                                                ctx.pool, acc_initialized);
            }
        } else {
            const uint64_t sub_prod_bytes = (2ULL * (B + 1ULL) + 2ULL) * sizeof(uint64_t);
            const uint64_t sub_inner_bytes =
                estimate_toom_inner_ram_bytes(B + 1ULL, chain, depth + 1U, is_square, ctx.leaf_limbs);
            const bool sub_fits_ram = eval_in_ram && (sub_prod_bytes <= sub_rem_ram) &&
                                      (sub_inner_bytes <= sub_rem_ram - sub_prod_bytes);
            if (sub_fits_ram) {
                // Compute sub-product completely in RAM (in-place THP finalize), release ea/eb,
                // then accumulate ALL m rows in ONE sequential 4096B-aligned pass over acc!
                SlabBigInt vi_ram;
                const SlabView sub_va = SlabView::from_slab(ea.mag);
                const SlabView sub_vb = is_square ? sub_va : SlabView::from_slab(eb.mag);
                mul_ooc_toom_views(sub_va, sub_vb, &vi_ram, chain, depth + 1U, is_square, ctx,
                                   nullptr, sub_rem_ram);
                ea.mag.clear();
                eb.mag.clear();
                accumulate_ram_product_into_acc(acc, B, m, coeffs, vi_ram.ram_data(),
                                                vi_ram.size_limbs(), w, ctx.pool, acc_initialized);
                vi_ram.clear();
            } else {
                // Pure-disk O(1)-RAM fallback: stream sub-level result directly into acc rows.
                ensure_disk_acc_zeroed(acc, w, acc_initialized);
                std::array<__int128, 11> row_carry{};
                uint64_t v_off = 0ULL;
                std::vector<uint64_t> scratch;
                FinalStreamSink acc_sink;
                acc_sink.on_limbs = [&](const uint64_t* ptr, size_t cnt) {
                    for (int j = 0; j < m; ++j) {
                        const int64_t cj = coeffs[static_cast<size_t>(j)];
                        if (cj != 0) {
                            accumulate_chunk_row(acc, static_cast<uint64_t>(j) * B + v_off, ptr,
                                                 cnt, cj, row_carry[static_cast<size_t>(j)],
                                                 scratch);
                        }
                    }
                    v_off += static_cast<uint64_t>(cnt);
                };
                const SlabView sub_va = SlabView::from_slab(ea.mag);
                const SlabView sub_vb = is_square ? sub_va : SlabView::from_slab(eb.mag);
                mul_ooc_toom_views(sub_va, sub_vb, nullptr, chain, depth + 1U, is_square, ctx,
                                   &acc_sink, sub_rem_ram);
                ea.mag.clear();
                eb.mag.clear();
                for (int j = 0; j < m; ++j) {
                    if (row_carry[static_cast<size_t>(j)] != 0) {
                        propagate_carry_row(acc, static_cast<uint64_t>(j) * B + v_off,
                                            row_carry[static_cast<size_t>(j)], w);
                    }
                }
            }
        }
    }
}

inline void mul_ooc_toom_views(const SlabView& va,
                               const SlabView& vb,
                               SlabBigInt* out_slab,
                               const std::vector<int>& chain,
                               size_t depth,
                               bool is_square,
                               const OocContext& ctx,
                               FinalStreamSink* root_sink,
                               uint64_t rem_ram_cache) {
    const uint64_t n_max = std::max(va.limb_len, vb.limb_len);
    const size_t w = std::max<size_t>(1U, ctx.stream_window_limbs);

    if (va.limb_len == 0ULL || vb.limb_len == 0ULL) {
        if (out_slab != nullptr && root_sink == nullptr) {
            out_slab->set_logical_limbs(0ULL);
        }
        return;
    }

    // Invariant ram_leaf: at bottom of chain or <= leaf_limbs, multiply directly in RAM (THP).
    if (depth >= chain.size() || (ctx.leaf_limbs > 0ULL && n_max <= ctx.leaf_limbs)) {
        HugeU64Vec a_ram;
        HugeU64Vec b_ram;
        va.load_to_huge(a_ram);
        if (!is_square) {
            vb.load_to_huge(b_ram);
        }
        const size_t na = a_ram.size();
        const size_t nb = is_square ? na : b_ram.size();
        if (na == 0U || nb == 0U) {
            if (out_slab != nullptr && root_sink == nullptr) {
                out_slab->set_logical_limbs(0ULL);
            }
            return;
        }
        HugeU64Vec prod = HugeU64Vec::alloc_uninit(na + nb);
        if (ctx.pool != nullptr) {
            prod.prefault_thp_par(*ctx.pool);
        }
        if (!ctx.leaf_hook) {
            throw std::invalid_argument("mul_ooc_toom: leaf_hook must be set");
        }
        ctx.leaf_hook(a_ram.data(), na, is_square ? a_ram.data() : b_ram.data(), nb, prod.data(),
                      prod.size(), is_square);
        prod.normalize();
        if (root_sink == nullptr && out_slab != nullptr && !out_slab->is_on_disk()) {
            out_slab->set_fast_ram(std::move(prod));
            return;
        }
        NormalizedStreamEmitter emitter(out_slab, root_sink, w);
        const size_t cw = (w >= 512U) ? ((w / 512U) * 512U) : w;
        for (size_t off = 0; off < prod.size(); off += cw) {
            const size_t take = std::min(cw, prod.size() - off);
            emitter.emit(prod.data() + off, take);
        }
        emitter.finish();
        return;
    }

    const int k = chain[depth];
    const ToomSpec& spec = toom_spec(k);
    const uint64_t B = (n_max + static_cast<uint64_t>(k) - 1ULL) / static_cast<uint64_t>(k);
    const uint64_t n_acc = 2ULL * static_cast<uint64_t>(k) * B + 1ULL;
    const uint64_t acc_bytes = n_acc * sizeof(uint64_t);

    const uint64_t inner_ram =
        estimate_toom_inner_ram_bytes(n_max, chain, depth, is_square, ctx.leaf_limbs);
    const bool any_disk = va.is_on_disk() || vb.is_on_disk() ||
                          (out_slab != nullptr && out_slab->is_on_disk());
    // FULL_RAM(L>=1) policy: only pin acc in RAM when BOTH acc AND its recursive inner working set
    // fit inside rem_ram_cache (prevents pinning a 40.4 GiB outer acc that starves L=1 to disk).
    const bool acc_in_ram =
        !any_disk || (acc_bytes <= rem_ram_cache && inner_ram <= rem_ram_cache - acc_bytes);
    const uint64_t sub_rem_ram =
        acc_in_ram ? ((rem_ram_cache > acc_bytes) ? (rem_ram_cache - acc_bytes) : 0ULL)
                   : rem_ram_cache;

    SlabBigInt acc;
    bool acc_initialized = acc_in_ram;
    if (acc_in_ram) {
        acc.init_ram_zero_par(n_acc, ctx.pool);
    } else {
        acc.init_disk(ctx.io, ctx.tracker, 0);
        acc.set_logical_limbs(n_acc);
    }

    accumulate_toom_into_acc(va, vb, acc, B, chain, depth, is_square, 1, ctx, sub_rem_ram,
                             acc_initialized);

    if (!acc_initialized) {
        acc.clear();
        if (out_slab != nullptr && root_sink == nullptr) {
            out_slab->set_logical_limbs(0ULL);
        }
        return;
    }

    SlabBigInt* direct_ram_out =
        (root_sink == nullptr && out_slab != nullptr && !out_slab->is_on_disk()) ? out_slab
                                                                                 : nullptr;
    NormalizedStreamEmitter emitter(out_slab, root_sink, w);
    finalize_acc_fused(acc, spec.shift_bits, spec.denom_odd, spec.denom_odd_inv, emitter,
                       !acc_in_ram, w, ctx.pool, std::numeric_limits<uint64_t>::max(), nullptr,
                       direct_ram_out);
    if (direct_ram_out == nullptr) {
        emitter.finish();
    }
}

}  // namespace ooc_detail

inline void mul_ooc_toom(const SlabBigInt& a,
                         const SlabBigInt& b,
                         SlabBigInt& out,
                         const std::vector<int>& chain,
                         size_t depth,
                         bool is_square,
                         const OocContext& ctx,
                         FinalStreamSink* root_sink = nullptr) {
    const auto va = ooc_detail::SlabView::from_slab(a);
    const auto vb = is_square ? va : ooc_detail::SlabView::from_slab(b);
    ooc_detail::mul_ooc_toom_views(va, vb, &out, chain, depth, is_square, ctx, root_sink,
                                   ctx.ram_cache_bytes);
}

// ---------------------------------------------------------------------------
// T2.4: Mode Compact M2-C (SB2x2 / SB3x3) fused diagonal-by-diagonal into diag_acc
// ---------------------------------------------------------------------------

inline void mul_ooc_sb_compact(SlabBigInt& a,
                               SlabBigInt& b,
                               SlabBigInt& out,
                               int radix_m,
                               const std::vector<int>& sub_chain,
                               bool is_square,
                               bool allow_punch_inputs,
                               const OocContext& ctx,
                               FinalStreamSink* root_sink = nullptr) {
    if (radix_m != 2 && radix_m != 3) {
        throw std::invalid_argument("mul_ooc_sb_compact: radix_m must be 2 or 3");
    }
    const uint64_t na = a.size_limbs();
    const uint64_t nb = is_square ? na : b.size_limbs();
    if (na == 0ULL || nb == 0ULL) {
        if (root_sink == nullptr) {
            out.set_logical_limbs(0ULL);
        }
        return;
    }

    const size_t w = std::max<size_t>(1U, ctx.stream_window_limbs);
    const uint64_t n_max = std::max(na, nb);
    const uint64_t T =
        (n_max + static_cast<uint64_t>(radix_m) - 1ULL) / static_cast<uint64_t>(radix_m);

    const bool has_sub = !sub_chain.empty();
    const int k_sub = has_sub ? sub_chain[0] : 0;
    const uint64_t B_sub =
        has_sub ? ((T + static_cast<uint64_t>(k_sub) - 1ULL) / static_cast<uint64_t>(k_sub)) : T;
    const uint64_t n_diag =
        has_sub
            ? std::max<uint64_t>(2ULL * T + 1ULL,
                                 2ULL * static_cast<uint64_t>(k_sub) * B_sub + 1ULL)
            : (2ULL * T + 1ULL);

    const unsigned shift_bits = has_sub ? toom_spec(k_sub).shift_bits : 0U;
    const uint64_t denom_odd = has_sub ? toom_spec(k_sub).denom_odd : 1ULL;
    const uint64_t denom_odd_inv = has_sub ? toom_spec(k_sub).denom_odd_inv : 1ULL;
    const uint64_t denom_full =
        has_sub ? static_cast<uint64_t>(toom_spec(k_sub).denom) : 1ULL;

    const bool any_disk = a.is_on_disk() || (!is_square && b.is_on_disk()) || out.is_on_disk();
    const uint64_t diag_bytes = n_diag * sizeof(uint64_t);
    const uint64_t diag_inner_ram =
        has_sub ? ooc_detail::estimate_toom_inner_ram_bytes(T, sub_chain, 0U, is_square,
                                                            ctx.leaf_limbs)
                : ((is_square ? 3ULL : 4ULL) * T * sizeof(uint64_t));
    const bool diag_in_ram =
        !any_disk ||
        (diag_bytes <= ctx.ram_cache_bytes && diag_inner_ram <= ctx.ram_cache_bytes - diag_bytes);
    const uint64_t sub_rem_ram =
        diag_in_ram ? ((ctx.ram_cache_bytes > diag_bytes) ? (ctx.ram_cache_bytes - diag_bytes) : 0ULL)
                    : ctx.ram_cache_bytes;

    ooc_detail::NormalizedStreamEmitter emitter(&out, root_sink, w);
    SlabBigInt carry;

    const int num_diags = 2 * radix_m - 1;
    for (int d = 0; d < num_diags; ++d) {
        SlabBigInt diag_acc;
        bool diag_initialized = diag_in_ram;
        if (diag_in_ram) {
            diag_acc.init_ram_zero_par(n_diag, ctx.pool);
        } else {
            diag_acc.init_disk(ctx.io, ctx.tracker, 0);
        }

        // Seed diag_acc with denom_full * carry and immediately release carry before expanding diag_acc.
        uint64_t seeded_limbs = 0ULL;
        if (!carry.is_zero()) {
            mul_scalar_mag(carry, denom_full, diag_acc, w);
            seeded_limbs = diag_acc.size_limbs();
            carry.clear();
            if (!diag_in_ram) {
                if (seeded_limbs < n_diag) {
                    const size_t zw = static_cast<size_t>(
                        std::min<uint64_t>(w, n_diag - seeded_limbs));
                    HugeU64Vec zeros = HugeU64Vec::alloc_uninit(zw);
                    std::memset(zeros.data(), 0, zw * sizeof(uint64_t));
                    for (uint64_t off = seeded_limbs; off < n_diag; off += zw) {
                        const size_t take = static_cast<size_t>(
                            std::min<uint64_t>(static_cast<uint64_t>(zw), n_diag - off));
                        diag_acc.write_window(off, zeros.data(), take);
                    }
                }
                diag_initialized = true;
            }
        }
        diag_acc.set_logical_limbs(n_diag);

        for (int p = 0; p < radix_m; ++p) {
            const int q = d - p;
            if (q < 0 || q >= radix_m) {
                continue;
            }
            if (is_square && p > q) {
                continue;
            }
            const int64_t mult = (is_square && p < q) ? 2 : 1;
            const auto vp = ooc_detail::SlabView::slice(a, static_cast<uint64_t>(p) * T, T);
            const auto vq = ooc_detail::SlabView::slice(
                is_square ? a : b, static_cast<uint64_t>(q) * T, T);
            if (vp.limb_len == 0ULL || vq.limb_len == 0ULL) {
                continue;
            }

            if (has_sub) {
                ooc_detail::accumulate_toom_into_acc(vp, vq, diag_acc, B_sub, sub_chain, 0U,
                                                     is_square && (p == q), mult, ctx, sub_rem_ram,
                                                     diag_initialized);
            } else {
                HugeU64Vec a_ram;
                HugeU64Vec b_ram;
                vp.load_to_huge(a_ram);
                if (!(is_square && p == q)) {
                    vq.load_to_huge(b_ram);
                }
                const size_t la = a_ram.size();
                const size_t lb = (is_square && p == q) ? la : b_ram.size();
                if (la > 0U && lb > 0U) {
                    HugeU64Vec prod = HugeU64Vec::alloc_uninit(la + lb);
                    if (ctx.pool != nullptr) {
                        prod.prefault_thp_par(*ctx.pool);
                    }
                    if (!ctx.leaf_hook) {
                        throw std::invalid_argument("mul_ooc_sb_compact: leaf_hook must be set");
                    }
                    ctx.leaf_hook(a_ram.data(), la,
                                  (is_square && p == q) ? a_ram.data() : b_ram.data(), lb,
                                  prod.data(), prod.size(), is_square && p == q);
                    prod.normalize();
                    std::array<int64_t, 11> c{};
                    c[0] = mult;
                    ooc_detail::accumulate_ram_product_into_acc(
                        diag_acc, 0ULL, 1, c, prod.data(), prod.size(), w, ctx.pool,
                        diag_initialized);
                }
            }
        }

        // Early PUNCH_HOLE of dead input slices for d >= m - 1 (when inputs are not read-only).
        if (allow_punch_inputs && d >= radix_m - 1) {
            const uint64_t dead = static_cast<uint64_t>(d - (radix_m - 1));
            const uint64_t byte_off = dead * T * sizeof(uint64_t);
            const uint64_t byte_len = T * sizeof(uint64_t);
            a.punch_range(byte_off, byte_len);
            if (!is_square) {
                b.punch_range(byte_off, byte_len);
            }
        }

        if (!diag_initialized) {
            ooc_detail::ensure_disk_acc_zeroed(diag_acc, w, diag_initialized);
        }

        const bool is_last = (d == num_diags - 1);
        if (!is_last) {
            SlabBigInt next_carry;
            if (!diag_in_ram) {
                next_carry.init_disk(ctx.io, ctx.tracker, 0);
            }
            ooc_detail::finalize_acc_fused(diag_acc, shift_bits, denom_odd, denom_odd_inv, emitter,
                                           !diag_in_ram, w, ctx.pool, T, &next_carry);
            carry = std::move(next_carry);
        } else {
            ooc_detail::finalize_acc_fused(diag_acc, shift_bits, denom_odd, denom_odd_inv, emitter,
                                           !diag_in_ram, w, ctx.pool, n_diag, nullptr);
        }
    }

    emitter.finish();
}

// ---------------------------------------------------------------------------
// T2.5: Total-cost RAM-aware SolveOptimalToomChain (100% Go sysinfo/probe.go parity)
// ---------------------------------------------------------------------------

inline constexpr uint64_t OOC_OS_RAM_MARGIN_BYTES = 6ULL << 30U;
inline constexpr uint64_t OOC_DISK_SAFETY_MARGIN_BYTES = 35ULL << 30U;
inline constexpr uint64_t OOC_MIN_CONFIGURABLE_LEAF_LIMBS = 32ULL;

struct ToomPlanRequest {
    uint64_t operand_limbs{0};
    uint64_t leaf_limbs{0};
    uint64_t ram_avail_bytes{0};
    uint64_t phys_free_bytes{0};
    std::string compact_mode{"auto"};
    std::string checkpoint_policy;
    bool is_square{false};
    bool gpu_garner{true};
    double leaf_sec_sq{0.0};
    double leaf_sec_mul{0.0};
    double nvme_agg_gbs{0.0};
};

struct ToomPlan {
    int compact_root{0};
    std::vector<int> chain;
    std::string ram_mode;
    uint64_t peak_ram_bytes{0};
    uint64_t peak_disk_bytes{0};
    uint64_t checkpoint_bytes{0};
    uint64_t estimated_leaves{0};
    double estimated_rw_factor{0.0};
    double estimated_cost_sec{0.0};
};

// Exact 128-bit Fibonacci bit-length matching internal/sysinfo.estimateBitlenExact (0 float64).
[[nodiscard]] inline uint64_t estimate_fib_bitlen_exact(uint64_t n) noexcept {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (n <= 2ULL) {
        return 1ULL;
    }
    if (n == 3ULL) {
        return 2ULL;
    }
    constexpr uint64_t LOG2_PHI_HI = 0xb1b9d68a8e53425dULL;
    constexpr uint64_t LOG2_PHI_LO = 0xe48fc7426f0c4428ULL;
    constexpr uint64_t FRAC_HALF_LOG2_FIVE_HI = 0x2934f0979a3715fcULL;
    constexpr uint64_t FRAC_HALF_LOG2_FIVE_LO = 0x9257edfe9b5fb69aULL;

    const __uint128_t p = static_cast<__uint128_t>(n) * static_cast<__uint128_t>(LOG2_PHI_HI);
    const __uint128_t q = static_cast<__uint128_t>(n) * static_cast<__uint128_t>(LOG2_PHI_LO);
    const uint64_t p2 = static_cast<uint64_t>(p >> 64U);
    const uint64_t p1 = static_cast<uint64_t>(p);
    const uint64_t q1 = static_cast<uint64_t>(q >> 64U);
    const uint64_t q0 = static_cast<uint64_t>(q);

    const __uint128_t w1_full = static_cast<__uint128_t>(p1) + static_cast<__uint128_t>(q1);
    const uint64_t w1 = static_cast<uint64_t>(w1_full);
    const uint64_t w2 = p2 + static_cast<uint64_t>(w1_full >> 64U);

    const uint64_t b0 = (q0 < FRAC_HALF_LOG2_FIVE_LO) ? 1ULL : 0ULL;
    const __uint128_t sub_hi = static_cast<__uint128_t>(FRAC_HALF_LOG2_FIVE_HI) + b0;
    const uint64_t b1 = (static_cast<__uint128_t>(w1) < sub_hi) ? 1ULL : 0ULL;
    return w2 - b1;
}

// Exact 128-bit Lucas bit-length matching internal/oracle.ExactBitlenLucas (0 float64).
[[nodiscard]] inline uint64_t estimate_lucas_bitlen_exact(uint64_t n) noexcept {
    if (n == 0ULL) {
        return 2ULL;  // L(0) = 2 = 0b10
    }
    if (n == 1ULL) {
        return 1ULL;  // L(1) = 1
    }
    constexpr uint64_t LOG2_PHI_HI = 0xb1b9d68a8e53425dULL;
    constexpr uint64_t LOG2_PHI_LO = 0xe48fc7426f0c4428ULL;

    const __uint128_t p = static_cast<__uint128_t>(n) * static_cast<__uint128_t>(LOG2_PHI_HI);
    const __uint128_t q = static_cast<__uint128_t>(n) * static_cast<__uint128_t>(LOG2_PHI_LO);
    const uint64_t p2 = static_cast<uint64_t>(p >> 64U);
    const uint64_t p1 = static_cast<uint64_t>(p);
    const uint64_t q1 = static_cast<uint64_t>(q >> 64U);

    const __uint128_t w1_full = static_cast<__uint128_t>(p1) + static_cast<__uint128_t>(q1);
    const uint64_t w2 = p2 + static_cast<uint64_t>(w1_full >> 64U);
    return w2 + 1ULL;
}

namespace planner_detail {

[[nodiscard]] inline uint64_t sat_add64(uint64_t a, uint64_t b) noexcept {
    return (a > std::numeric_limits<uint64_t>::max() - b) ? std::numeric_limits<uint64_t>::max()
                                                          : (a + b);
}

[[nodiscard]] inline uint64_t sat_mul64(uint64_t a, uint64_t b) noexcept {
    if (a == 0ULL || b == 0ULL) {
        return 0ULL;
    }
    if (a > std::numeric_limits<uint64_t>::max() / b) {
        return std::numeric_limits<uint64_t>::max();
    }
    return a * b;
}

[[nodiscard]] inline uint64_t ceil_div(uint64_t a, uint64_t b) noexcept {
    if (a == 0ULL || b == 0ULL) {
        return 0ULL;
    }
    return (a - 1ULL) / b + 1ULL;
}

[[nodiscard]] inline uint64_t scale_ratio_ceil(uint64_t val, uint64_t num, uint64_t den) noexcept {
    if (val == 0ULL || num == 0ULL || den == 0ULL) {
        return 0ULL;
    }
    const __uint128_t prod = static_cast<__uint128_t>(val) * static_cast<__uint128_t>(num);
    const __uint128_t res = (prod + static_cast<__uint128_t>(den) - 1U) / static_cast<__uint128_t>(den);
    if (res > static_cast<__uint128_t>(std::numeric_limits<uint64_t>::max())) {
        return std::numeric_limits<uint64_t>::max();
    }
    return static_cast<uint64_t>(res);
}

[[nodiscard]] inline uint64_t small_pos(int v) noexcept {
    return (v >= 2 && v <= 6) ? static_cast<uint64_t>(v) : 1ULL;
}

[[nodiscard]] inline uint64_t toom_leaf_factor(int k) noexcept {
    return (k >= 2 && k <= 6) ? static_cast<uint64_t>(2 * k - 1) : 1ULL;
}

[[nodiscard]] inline double toom_level_rw_full(int k, bool is_square) noexcept {
    double base = 29.9;
    switch (k) {
        case 2: base = 7.0; break;
        case 3: base = 12.6; break;
        case 4: base = 18.3; break;
        case 5: base = 24.0; break;
        case 6: base = 29.9; break;
        default: base = 29.9; break;
    }
    return is_square ? (base * 0.85) : base;
}

[[nodiscard]] inline double toom_level_rw_half(int k) noexcept {
    switch (k) {
        case 2: return 2.5;
        case 3: return 4.4;
        case 4: return 6.3;
        case 5: return 8.2;
        case 6: return 10.1;
        default: return 10.1;
    }
}

[[nodiscard]] inline uint64_t sum_ram_cache(uint64_t product_bytes,
                                            uint64_t initial_div,
                                            const std::vector<int>& chain,
                                            size_t start_idx) noexcept {
    uint64_t div = initial_div;
    for (size_t i = 0; i < start_idx && i < chain.size(); ++i) {
        div = sat_mul64(div, small_pos(chain[i]));
    }
    uint64_t sum = 0ULL;
    for (size_t i = start_idx; i < chain.size(); ++i) {
        sum = sat_add64(sum, scale_ratio_ceil(product_bytes, 2ULL, div));
        div = sat_mul64(div, small_pos(chain[i]));
    }
    return sum;
}

[[nodiscard]] inline std::pair<uint64_t, bool> compute_checkpoint_overhead(
    const std::string& policy,
    int compact_root,
    uint64_t product_bytes,
    uint64_t peak_disk,
    uint64_t usable_disk) noexcept {
    if (policy.empty() || policy == "off") {
        return {0ULL, true};
    }
    uint64_t half_extra = 0ULL;
    if (compact_root == 2) {
        half_extra = ceil_div(product_bytes, 4ULL);
    } else if (compact_root == 3) {
        half_extra = ceil_div(product_bytes, 3ULL);
    }
    const uint64_t quarter_extra = ceil_div(product_bytes, 2ULL);

    if (policy == "half") {
        return {half_extra, sat_add64(peak_disk, half_extra) <= usable_disk};
    }
    if (policy == "quarter") {
        return {quarter_extra, sat_add64(peak_disk, quarter_extra) <= usable_disk};
    }
    if (policy == "all") {
        const uint64_t both = sat_add64(half_extra, quarter_extra);
        return {both, sat_add64(peak_disk, both) <= usable_disk};
    }
    if (policy == "auto") {
        if (sat_add64(peak_disk, half_extra) <= usable_disk) {
            return {half_extra, true};
        }
        if (sat_add64(peak_disk, quarter_extra) <= usable_disk) {
            return {quarter_extra, true};
        }
        return {0ULL, false};
    }
    return {0ULL, false};
}

[[nodiscard]] inline bool is_better_plan(const ToomPlan& a, const ToomPlan& b) noexcept {
    constexpr double EPS = 1e-6;
    if (std::fabs(a.estimated_cost_sec - b.estimated_cost_sec) > EPS) {
        return a.estimated_cost_sec < b.estimated_cost_sec;
    }
    if (a.peak_disk_bytes != b.peak_disk_bytes) {
        return a.peak_disk_bytes < b.peak_disk_bytes;
    }
    if (a.estimated_leaves != b.estimated_leaves) {
        return a.estimated_leaves < b.estimated_leaves;
    }
    return a.peak_ram_bytes < b.peak_ram_bytes;
}

[[nodiscard]] inline std::string trim_lower(const std::string& s) {
    size_t start = 0;
    while (start < s.size() && std::isspace(static_cast<unsigned char>(s[start])) != 0) {
        ++start;
    }
    size_t end = s.size();
    while (end > start && std::isspace(static_cast<unsigned char>(s[end - 1U])) != 0) {
        --end;
    }
    std::string out;
    out.reserve(end - start);
    for (size_t i = start; i < end; ++i) {
        out.push_back(static_cast<char>(std::tolower(static_cast<unsigned char>(s[i]))));
    }
    return out;
}

struct ModeOption {
    std::string name;
    uint64_t peak_ram{0};
    uint64_t peak_disk{0};
    double rw_factor{0.0};
};

[[nodiscard]] inline std::vector<ModeOption> candidate_modes(int compact_root,
                                                             const std::vector<int>& chain,
                                                             uint64_t product_bytes,
                                                             uint64_t base_ram,
                                                             bool is_square) {
    std::vector<ModeOption> out;
    if (compact_root == 0) {
        const int k0 = chain[0];
        const double rw0 = toom_level_rw_full(k0, is_square);
        const uint64_t kappa0_num = is_square ? 3ULL : 2ULL;
        const uint64_t kappa0_den = is_square ? 2ULL : 1ULL;

        out.push_back(ModeOption{"100%_RAM", sat_add64(base_ram, sat_mul64(product_bytes, 2ULL)),
                                 0ULL, 0.0});
        const uint64_t ram_l1 = sat_add64(base_ram, sum_ram_cache(product_bytes, 1ULL, chain, 1U));
        const uint64_t disk_l1 = scale_ratio_ceil(product_bytes, kappa0_num, kappa0_den);
        out.push_back(ModeOption{"FULL_RAM(L>=1)", ram_l1, disk_l1, rw0});

        if (chain.size() >= 2U) {
            const int k1 = chain[1];
            const uint64_t uk0 = small_pos(k0);
            const uint64_t acc_l1 = ceil_div(product_bytes, uk0);
            const uint64_t ram_half = sat_add64(
                sat_add64(base_ram, acc_l1), sum_ram_cache(product_bytes, 1ULL, chain, 2U));
            const uint64_t disk_half = sat_add64(disk_l1, ceil_div(product_bytes, uk0));
            const double rw_half =
                rw0 + (static_cast<double>(2 * k0 - 1) / static_cast<double>(k0)) *
                          toom_level_rw_half(k1);
            out.push_back(ModeOption{"HALF_RAM(acc_L1+L>=2)", ram_half, disk_half, rw_half});

            const uint64_t ram_l2 =
                sat_add64(base_ram, sum_ram_cache(product_bytes, 1ULL, chain, 2U));
            const uint64_t disk_l2 =
                sat_add64(disk_l1, scale_ratio_ceil(product_bytes, 2ULL, uk0));
            const double rw_l2 =
                rw0 + (static_cast<double>(2 * k0 - 1) / static_cast<double>(k0)) *
                          (toom_level_rw_full(k1, false) + 7.6);
            out.push_back(ModeOption{"FULL_RAM(L>=2)", ram_l2, disk_l2, rw_l2});
        }
        return out;
    }

    const uint64_t um = small_pos(compact_root);
    const int k1 = chain[0];
    const uint64_t uk1 = small_pos(k1);
    const double sb_factor =
        is_square ? (static_cast<double>(compact_root * (compact_root + 1)) / 2.0)
                  : static_cast<double>(compact_root * compact_root);
    const double diag_overhead = (compact_root == 3) ? 5.1 : 4.4;

    const uint64_t ram_full = sat_add64(base_ram, sum_ram_cache(product_bytes, um, chain, 1U));
    const uint64_t disk_full = scale_ratio_ceil(product_bytes, 3ULL * um + 1ULL, 2ULL * um);
    const double rw_full =
        (sb_factor / static_cast<double>(compact_root)) * toom_level_rw_full(k1, false) +
        diag_overhead;
    out.push_back(ModeOption{"SB" + std::to_string(compact_root) + "+FULL_RAM(L>=2)", ram_full,
                             disk_full, rw_full});

    if (compact_root == 2 && chain.size() >= 2U) {
        const int k2 = chain[1];
        const uint64_t acc_l2 = ceil_div(product_bytes, sat_mul64(um, uk1));
        const uint64_t ram_half = sat_add64(
            sat_add64(base_ram, acc_l2), sum_ram_cache(product_bytes, um, chain, 2U));
        const uint64_t disk_half =
            sat_add64(disk_full, ceil_div(product_bytes, sat_mul64(um, uk1)));
        const double rw_half =
            rw_full + (sb_factor / static_cast<double>(compact_root)) *
                          (static_cast<double>(2 * k1 - 1) / static_cast<double>(k1)) *
                          toom_level_rw_half(k2);
        out.push_back(ModeOption{"SB2+HALF_RAM(acc_L2)", ram_half, disk_half, rw_half});
    }
    return out;
}

inline void generate_descending_chains(int target_depth,
                                       size_t start_idx,
                                       std::vector<int>& cur,
                                       std::vector<std::vector<int>>& out) {
    static constexpr std::array<int, 5> ARITIES = {6, 5, 4, 3, 2};
    if (static_cast<int>(cur.size()) == target_depth) {
        out.push_back(cur);
        return;
    }
    for (size_t i = start_idx; i < ARITIES.size(); ++i) {
        cur.push_back(ARITIES[i]);
        generate_descending_chains(target_depth, i, cur, out);
        cur.pop_back();
    }
}

}  // namespace planner_detail

[[nodiscard]] inline ToomPlan solve_optimal_toom_chain(ToomPlanRequest req) {
    using namespace planner_detail;

    if (req.leaf_limbs < OOC_MIN_CONFIGURABLE_LEAF_LIMBS ||
        req.leaf_limbs > MAX_15SMOOTH_NTT_LEN / 2ULL) {
        throw std::invalid_argument("solve_optimal_toom_chain: invalid leaf_limbs");
    }
    if (req.ram_avail_bytes == 0ULL) {
        throw std::runtime_error("solve_optimal_toom_chain: available RAM is 0");
    }

    if (req.leaf_sec_sq <= 0.0) {
        req.leaf_sec_sq = req.gpu_garner ? 0.59 : 0.988;
    }
    if (req.leaf_sec_mul <= 0.0) {
        req.leaf_sec_mul = req.gpu_garner ? 1.05 : 1.515;
    }
    if (req.nvme_agg_gbs <= 0.0) {
        req.nvme_agg_gbs = 3.0;
    }

    std::string cm = trim_lower(req.compact_mode);
    if (cm.empty()) {
        cm = "auto";
    }
    req.compact_mode = cm;
    std::vector<int> roots;
    if (cm == "auto") {
        roots = {0, 2, 3};
    } else if (cm == "off") {
        roots = {0};
    } else if (cm == "sb2") {
        roots = {2};
    } else if (cm == "sb3") {
        roots = {3};
    } else {
        throw std::invalid_argument("solve_optimal_toom_chain: invalid compact_mode");
    }

    const std::string cp = trim_lower(req.checkpoint_policy);
    if (!cp.empty() && cp != "off" && cp != "auto" && cp != "half" && cp != "quarter" &&
        cp != "all") {
        throw std::invalid_argument("solve_optimal_toom_chain: invalid checkpoint_policy");
    }
    req.checkpoint_policy = cp;

    const uint64_t leaf_bytes = sat_mul64(req.leaf_limbs, 8ULL);
    const uint64_t base_ram = sat_mul64(leaf_bytes, req.gpu_garner ? 4ULL : 10ULL);
    const uint64_t ram_budget = (req.ram_avail_bytes > OOC_OS_RAM_MARGIN_BYTES)
                                    ? (req.ram_avail_bytes - OOC_OS_RAM_MARGIN_BYTES)
                                    : req.ram_avail_bytes;
    const uint64_t usable_disk = (req.phys_free_bytes > OOC_DISK_SAFETY_MARGIN_BYTES)
                                     ? (req.phys_free_bytes - OOC_DISK_SAFETY_MARGIN_BYTES)
                                     : 0ULL;
    const double leaf_sec = req.is_square ? req.leaf_sec_sq : req.leaf_sec_mul;

    if (base_ram > ram_budget) {
        throw std::runtime_error("solve_optimal_toom_chain: leaf VmHWM exceeds RAM budget");
    }
    if (req.operand_limbs == 0ULL || req.operand_limbs <= req.leaf_limbs) {
        ToomPlan direct;
        direct.compact_root = 0;
        direct.ram_mode = "100%_RAM";
        direct.peak_ram_bytes = base_ram;
        direct.estimated_leaves = 1ULL;
        direct.estimated_cost_sec = leaf_sec;
        return direct;
    }

    const uint64_t product_bytes = sat_mul64(req.operand_limbs, 16ULL);
    const double s_gb = static_cast<double>(product_bytes) / 1e9;

    ToomPlan best;
    bool found = false;
    bool any_ram_feasible = false;

    for (int root : roots) {
        bool root_found = false;
        for (int depth = 1; depth <= 4; ++depth) {
            std::vector<std::vector<int>> chains;
            std::vector<int> cur;
            generate_descending_chains(depth, 0U, cur, chains);

            for (const auto& chain : chains) {
                uint64_t div = small_pos(root);
                for (int k : chain) {
                    div = sat_mul64(div, small_pos(k));
                }
                if (ceil_div(req.operand_limbs, div) > req.leaf_limbs) {
                    continue;
                }

                uint64_t leaves = 1ULL;
                if (root == 2) {
                    leaves = req.is_square ? 3ULL : 4ULL;
                } else if (root == 3) {
                    leaves = req.is_square ? 6ULL : 9ULL;
                }
                for (int k : chain) {
                    leaves = sat_mul64(leaves, toom_leaf_factor(k));
                }
                const double t_gpu = static_cast<double>(leaves) * leaf_sec;

                const auto modes = candidate_modes(root, chain, product_bytes, base_ram, req.is_square);
                for (const auto& m : modes) {
                    if (m.peak_ram > ram_budget) {
                        continue;
                    }
                    any_ram_feasible = true;
                    const auto [ckpt_bytes, ckpt_ok] = compute_checkpoint_overhead(
                        req.checkpoint_policy, root, product_bytes, m.peak_disk, usable_disk);
                    if (!ckpt_ok || sat_add64(m.peak_disk, ckpt_bytes) > usable_disk) {
                        continue;
                    }
                    const double t_nvme = (m.rw_factor * s_gb) / req.nvme_agg_gbs;
                    ToomPlan cand;
                    cand.compact_root = root;
                    cand.chain = chain;
                    cand.ram_mode = m.name;
                    cand.peak_ram_bytes = m.peak_ram;
                    cand.peak_disk_bytes = m.peak_disk;
                    cand.checkpoint_bytes = ckpt_bytes;
                    cand.estimated_leaves = leaves;
                    cand.estimated_rw_factor = m.rw_factor;
                    cand.estimated_cost_sec = t_gpu + t_nvme;

                    root_found = true;
                    if (!found || is_better_plan(cand, best)) {
                        best = std::move(cand);
                        found = true;
                    }
                }
            }
            if (root_found) {
                break;
            }
        }
    }

    if (!found) {
        if (!any_ram_feasible) {
            throw std::runtime_error(
                "solve_optimal_toom_chain: no Toom chain fits within RAM budget");
        }
        throw std::runtime_error(
            "solve_optimal_toom_chain: no Toom chain fits within usable physical disk budget");
    }
    return best;
}

}  // namespace titan::common
