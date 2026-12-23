#pragma once

#include <algorithm>
#include <array>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <functional>
#include <memory>
#include <mutex>
#include <stdexcept>
#include <vector>

#include "garner_192.hpp"
#include "parallel_pool.hpp"
#include "primes_3p64.hpp"

namespace titan::common {

inline constexpr size_t SCHOOLBOOK_THRESHOLD_64 = 32;

// Unified leaf multiplication hook shared across CPU and CUDA engines (PLAN.md §3.3 T1.2).
// Writes na + nb limbs into out, zero-padded up to nout.
using LeafMulHook = std::function<void(const u64* a,
                                       size_t na,
                                       const u64* b,
                                       size_t nb,
                                       u64* out,
                                       size_t nout,
                                       bool is_square)>;

// Smallest 15-smooth length r0 * 2^k >= min_len with r0 in {1, 3, 5, 15} and 0 <= k <= 32.
[[nodiscard]] inline u64 next_15smooth_len(u64 min_len) {
    if (min_len <= 1ULL) {
        return 1ULL;
    }
    if (min_len > MAX_15SMOOTH_NTT_LEN) {
        throw std::overflow_error("requested NTT length exceeds MAX_15SMOOTH_NTT_LEN");
    }
    u64 best = MAX_15SMOOTH_NTT_LEN + 1ULL;
    constexpr std::array<u64, 4> radices = {1ULL, 3ULL, 5ULL, 15ULL};
    for (u64 r0 : radices) {
        const u64 q = (min_len + r0 - 1ULL) / r0;
        const u32 k = (q <= 1ULL) ? 0U : (64U - static_cast<u32>(std::countl_zero(q - 1ULL)));
        if (k <= 32U) {
            const u64 cand = r0 << k;
            if (cand < best) {
                best = cand;
            }
        }
    }
    return best;
}

namespace detail {

inline constexpr size_t L1_SUB_NTT_LEN = 4096;

template <int PrimeIdx>
struct WinogradHeadConstants {
    using T = PrimeTraits<PrimeIdx>;

    // Winograd-3 (2 muls, 6 adds/subs per triplet)
    u64 c3_1;  // -1/2 mod P (in domain)
    u64 c3_2;  // (w3 - w3^2) / 2 mod P (in domain)

    // Winograd-5 (5 muls, 17 adds/subs per quintuplet)
    u64 c5_1;  // -1/4 mod P (in domain)
    u64 c5_2;  // (w5 + w5^4 - w5^2 - w5^3) / 4 mod P (in domain)
    u64 c5_3;  // delta = (w5^2 - w5^3) / 2 mod P (in domain)
    u64 c5_4;  // gamma - delta (in domain)
    u64 c5_5;  // gamma + delta (in domain)

    static WinogradHeadConstants make(bool inverse) {
        WinogradHeadConstants k{};
        constexpr u64 inv2 = inv_mod<T::P>(2ULL);
        constexpr u64 inv4 = inv_mod<T::P>(4ULL);

        const u64 w3 = primitive_root_15smooth<PrimeIdx>(3ULL, inverse);
        const u64 w3_2 = pow_mod<T::P>(w3, 2ULL);
        const u64 c3_1_std = T::P - inv2;
        const u64 c3_2_std = static_cast<u64>(
            (static_cast<u128>(sub_mod<T::P>(w3, w3_2)) * static_cast<u128>(inv2)) %
            static_cast<u128>(T::P));
        k.c3_1 = T::to_domain(c3_1_std);
        k.c3_2 = T::to_domain(c3_2_std);

        const u64 w5 = primitive_root_15smooth<PrimeIdx>(5ULL, inverse);
        const u64 w5_2 = pow_mod<T::P>(w5, 2ULL);
        const u64 w5_3 = pow_mod<T::P>(w5, 3ULL);
        const u64 w5_4 = pow_mod<T::P>(w5, 4ULL);

        const u64 c5_1_std = T::P - inv4;
        const u64 s14 = add_mod<T::P>(w5, w5_4);
        const u64 s23 = add_mod<T::P>(w5_2, w5_3);
        const u64 c5_2_std = static_cast<u64>(
            (static_cast<u128>(sub_mod<T::P>(s14, s23)) * static_cast<u128>(inv4)) %
            static_cast<u128>(T::P));
        const u64 gam = static_cast<u64>(
            (static_cast<u128>(sub_mod<T::P>(w5, w5_4)) * static_cast<u128>(inv2)) %
            static_cast<u128>(T::P));
        const u64 dlt = static_cast<u64>(
            (static_cast<u128>(sub_mod<T::P>(w5_2, w5_3)) * static_cast<u128>(inv2)) %
            static_cast<u128>(T::P));

        k.c5_1 = T::to_domain(c5_1_std);
        k.c5_2 = T::to_domain(c5_2_std);
        k.c5_3 = T::to_domain(dlt);
        k.c5_4 = T::to_domain(sub_mod<T::P>(gam, dlt));
        k.c5_5 = T::to_domain(add_mod<T::P>(gam, dlt));
        return k;
    }
};

// Winograd-3 DFT kernel: 2 modular muls + 6 adds/subs.
template <int PrimeIdx>
inline void dft3_winograd(u64 x0,
                          u64 x1,
                          u64 x2,
                          u64& y0,
                          u64& y1,
                          u64& y2,
                          const WinogradHeadConstants<PrimeIdx>& k) noexcept {
    using T = PrimeTraits<PrimeIdx>;
    const u64 t1 = T::add(x1, x2);
    const u64 t2 = T::sub(x1, x2);
    y0 = T::add(x0, t1);
    const u64 s = T::add(x0, T::mul(k.c3_1, t1));
    const u64 m2 = T::mul(k.c3_2, t2);
    y1 = T::add(s, m2);
    y2 = T::sub(s, m2);
}

// Winograd-5 DFT kernel: 5 modular muls + 17 adds/subs.
template <int PrimeIdx>
inline void dft5_winograd(u64 x0,
                          u64 x1,
                          u64 x2,
                          u64 x3,
                          u64 x4,
                          u64& y0,
                          u64& y1,
                          u64& y2,
                          u64& y3,
                          u64& y4,
                          const WinogradHeadConstants<PrimeIdx>& k) noexcept {
    using T = PrimeTraits<PrimeIdx>;
    const u64 t1 = T::add(x1, x4);
    const u64 t2 = T::add(x2, x3);
    const u64 t3 = T::sub(x1, x4);
    const u64 t4 = T::sub(x2, x3);
    const u64 t5 = T::add(t1, t2);
    const u64 t6 = T::sub(t1, t2);
    y0 = T::add(x0, t5);
    const u64 u0 = T::add(x0, T::mul(k.c5_1, t5));
    const u64 m2 = T::mul(k.c5_2, t6);
    const u64 s1 = T::add(u0, m2);
    const u64 s2 = T::sub(u0, m2);
    const u64 m3 = T::mul(k.c5_3, T::add(t3, t4));
    const u64 m4 = T::mul(k.c5_4, t3);
    const u64 m5 = T::mul(k.c5_5, t4);
    const u64 d1 = T::add(m3, m4);
    const u64 d2 = T::sub(m3, m5);
    y1 = T::add(s1, d1);
    y4 = T::sub(s1, d1);
    y2 = T::add(s2, d2);
    y3 = T::sub(s2, d2);
}

// Good-Thomas Prime Factor Algorithm (PFA) 3x5 DFT-15 kernel with Winograd-3 and Winograd-5:
// 5 * dft3 (10 muls, 30 adds) + 3 * dft5 (15 muls, 51 adds) = 25 muls + 81 adds/subs = 106 ops,
// zero inter-stage twiddles (n = (5a + 3b) mod 15, q = (10c + 6d) mod 15).
template <int PrimeIdx>
inline void dft15_winograd(const u64 x[15],
                           u64 y[15],
                           const WinogradHeadConstants<PrimeIdx>& k) noexcept {
    u64 mid[3][5];
    // Input index map (5*a + 3*b) % 15 for b = 0..4, a = 0..2
    constexpr int in_idx[5][3] = {
        {0, 5, 10},
        {3, 8, 13},
        {6, 11, 1},
        {9, 14, 4},
        {12, 2, 7},
    };
    for (int b = 0; b < 5; ++b) {
        dft3_winograd<PrimeIdx>(x[in_idx[b][0]], x[in_idx[b][1]], x[in_idx[b][2]],
                                mid[0][b], mid[1][b], mid[2][b], k);
    }
    // Output index map (10*c + 6*d) % 15 for c = 0..2, d = 0..4
    constexpr int out_idx[3][5] = {
        {0, 6, 12, 3, 9},
        {10, 1, 7, 13, 4},
        {5, 11, 2, 8, 14},
    };
    for (int c = 0; c < 3; ++c) {
        dft5_winograd<PrimeIdx>(mid[c][0], mid[c][1], mid[c][2], mid[c][3], mid[c][4],
                                y[out_idx[c][0]], y[out_idx[c][1]], y[out_idx[c][2]],
                                y[out_idx[c][3]], y[out_idx[c][4]], k);
    }
}

// Build sequential per-stage twiddle table of total size n2 - 1 for power-of-2 sub-NTT.
// Stage with half = 1 << s starts at offset (half - 1) and stores [1, w, w^2, ..., w^{half-1}]
// in the prime's working domain.
template <int PrimeIdx>
inline std::vector<u64> build_pow2_twiddles(size_t n2, bool inverse, ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;
    if (n2 <= 1) {
        return {};
    }
    std::vector<u64> tw(n2 - 1);
    const size_t max_half = n2 >> 1U;
    u64* top = tw.data() + (max_half - 1);

    const u64 w_std = primitive_root_15smooth<PrimeIdx>(static_cast<u64>(n2), inverse);
    const u64 w_dom = T::to_domain(w_std);

    if (max_half >= 4096 && pool.thread_count() > 1) {
        pool.parallel_for(max_half, 1024, [&](size_t begin, size_t end) {
            u64 cur = T::to_domain(pow_mod<T::P>(w_std, static_cast<u64>(begin)));
            for (size_t j = begin; j < end; ++j) {
                top[j] = cur;
                cur = T::mul(cur, w_dom);
            }
        });
    } else {
        u64 cur = T::ONE;
        for (size_t j = 0; j < max_half; ++j) {
            top[j] = cur;
            cur = T::mul(cur, w_dom);
        }
    }

    // Derive every smaller stage by decimation (stride-2 subsampling).
    for (size_t half = max_half >> 1U; half >= 1; half >>= 1U) {
        const u64* parent = tw.data() + ((half << 1U) - 1);
        u64* dst = tw.data() + (half - 1);
        for (size_t j = 0; j < half; ++j) {
            dst[j] = parent[j << 1U];
        }
    }
    return tw;
}

// Monotonic thread-safe cache of per-stage pow2 twiddle tables by (PrimeIdx, inverse).
// Any table built for N2 >= n2 has identical prefix [0 .. n2 - 2] because w_{2m}^2 == w_m.
template <int PrimeIdx>
inline std::shared_ptr<const std::vector<u64>> get_pow2_twiddles(size_t n2,
                                                                 bool inverse,
                                                                 ThreadPool& pool) {
    if (n2 <= 1) {
        static const auto empty = std::make_shared<const std::vector<u64>>();
        return empty;
    }
    struct CacheEntry {
        std::mutex mu;
        std::shared_ptr<const std::vector<u64>> table;
    };
    static std::array<CacheEntry, 2> cache{};
    CacheEntry& entry = cache[inverse ? 1U : 0U];
    {
        std::lock_guard<std::mutex> lk(entry.mu);
        if (entry.table && entry.table->size() >= n2 - 1) {
            return entry.table;
        }
    }
    auto built =
        std::make_shared<std::vector<u64>>(build_pow2_twiddles<PrimeIdx>(n2, inverse, pool));
    std::lock_guard<std::mutex> lk(entry.mu);
    if (!entry.table || entry.table->size() < built->size()) {
        entry.table = built;
    }
    return entry.table;
}

// Per-thread scratch cache for mul_15smooth_64 (zero lock contention, TSan/ASan-safe).
// Capped at 16M elements per buffer so huge one-off leaves return memory to the OS immediately.
inline constexpr size_t NTT_SCRATCH_CACHE_MAX_ELEMS = 16ULL << 20U;

struct NttThreadScratch {
    std::vector<u64> r1;
    std::vector<u64> r2;
    std::vector<u64> r3;
    std::vector<u64> tmp_b;
};

inline NttThreadScratch& ntt_thread_scratch() noexcept {
    thread_local NttThreadScratch scratch;
    return scratch;
}

template <int PrimeIdx>
inline void dif_small_block(u64* blk, size_t sub_len, const u64* tw_base) noexcept {
    using T = PrimeTraits<PrimeIdx>;
    for (size_t len = sub_len; len >= 2; len >>= 1U) {
        const size_t half = len >> 1U;
        const u64* tw = tw_base + (half - 1);
        for (size_t off = 0; off < sub_len; off += len) {
            u64* p = blk + off;
            for (size_t j = 0; j < half; ++j) {
                const u64 u = p[j];
                const u64 v = p[j + half];
                p[j] = T::add(u, v);
                p[j + half] = T::mul(T::sub(u, v), tw[j]);
            }
        }
    }
}

template <int PrimeIdx>
inline void dit_small_block(u64* blk, size_t sub_len, const u64* tw_base) noexcept {
    using T = PrimeTraits<PrimeIdx>;
    for (size_t len = 2; len <= sub_len; len <<= 1U) {
        const size_t half = len >> 1U;
        const u64* tw = tw_base + (half - 1);
        for (size_t off = 0; off < sub_len; off += len) {
            u64* p = blk + off;
            for (size_t j = 0; j < half; ++j) {
                const u64 u = p[j];
                const u64 v = T::mul(p[j + half], tw[j]);
                p[j] = T::add(u, v);
                p[j + half] = T::sub(u, v);
            }
        }
    }
}

template <int PrimeIdx>
inline void ntt_15smooth_head_fwd(u64* data,
                                  size_t m,
                                  size_t r0,
                                  size_t n2,
                                  ThreadPool& pool) {
    if (r0 <= 1) {
        return;
    }
    using T = PrimeTraits<PrimeIdx>;
    const auto k = WinogradHeadConstants<PrimeIdx>::make(false);
    const u64 wm_std = primitive_root_15smooth<PrimeIdx>(static_cast<u64>(m), false);
    const u64 wm_dom = T::to_domain(wm_std);

    pool.parallel_for(n2, 256, [&](size_t j_begin, size_t j_end) {
        u64 wj = T::to_domain(pow_mod<T::P>(wm_std, static_cast<u64>(j_begin)));
        if (r0 == 3) {
            for (size_t j = j_begin; j < j_end; ++j) {
                u64 y0, y1, y2;
                dft3_winograd<PrimeIdx>(data[j], data[n2 + j], data[2 * n2 + j], y0, y1, y2, k);
                const u64 w2 = T::mul(wj, wj);
                data[j] = y0;
                data[n2 + j] = T::mul(y1, wj);
                data[2 * n2 + j] = T::mul(y2, w2);
                wj = T::mul(wj, wm_dom);
            }
        } else if (r0 == 5) {
            for (size_t j = j_begin; j < j_end; ++j) {
                u64 y0, y1, y2, y3, y4;
                dft5_winograd<PrimeIdx>(data[j], data[n2 + j], data[2 * n2 + j], data[3 * n2 + j],
                                        data[4 * n2 + j], y0, y1, y2, y3, y4, k);
                const u64 w2 = T::mul(wj, wj);
                const u64 w3 = T::mul(w2, wj);
                const u64 w4 = T::mul(w2, w2);
                data[j] = y0;
                data[n2 + j] = T::mul(y1, wj);
                data[2 * n2 + j] = T::mul(y2, w2);
                data[3 * n2 + j] = T::mul(y3, w3);
                data[4 * n2 + j] = T::mul(y4, w4);
                wj = T::mul(wj, wm_dom);
            }
        } else {
            u64 x[15];
            u64 y[15];
            for (size_t j = j_begin; j < j_end; ++j) {
                for (size_t t = 0; t < 15; ++t) {
                    x[t] = data[t * n2 + j];
                }
                dft15_winograd<PrimeIdx>(x, y, k);
                data[j] = y[0];
                u64 ws = wj;
                for (size_t s = 1; s < 15; ++s) {
                    data[s * n2 + j] = T::mul(y[s], ws);
                    ws = T::mul(ws, wj);
                }
                wj = T::mul(wj, wm_dom);
            }
        }
    });
}

template <int PrimeIdx>
inline void ntt_pow2_dif_outer(u64* data,
                               size_t m,
                               size_t n2,
                               const u64* pow2_tw,
                               ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;
    const size_t total_bf = m >> 1U;
    for (size_t len = n2; len > L1_SUB_NTT_LEN; len >>= 1U) {
        const size_t half = len >> 1U;
        const u32 half_shift = static_cast<u32>(std::countr_zero(half));
        const size_t half_mask = half - 1;
        const u64* tw = pow2_tw + (half - 1);

        pool.parallel_for(total_bf, 512, [&](size_t begin, size_t end) {
            size_t idx = begin;
            while (idx < end) {
                const size_t blk_id = idx >> half_shift;
                const size_t j0 = idx & half_mask;
                const size_t chunk_len = std::min(end - idx, half - j0);
                u64* p = data + (blk_id * len);
                for (size_t j = j0; j < j0 + chunk_len; ++j) {
                    const u64 u = p[j];
                    const u64 v = p[j + half];
                    p[j] = T::add(u, v);
                    p[j + half] = T::mul(T::sub(u, v), tw[j]);
                }
                idx += chunk_len;
            }
        });
    }
}

template <int PrimeIdx>
inline void ntt_15smooth_fwd_with_tw(u64* data,
                                     size_t m,
                                     size_t r0,
                                     size_t n2,
                                     const u64* pow2_tw,
                                     ThreadPool& pool) {
    ntt_15smooth_head_fwd<PrimeIdx>(data, m, r0, n2, pool);
    if (n2 <= 1) {
        return;
    }
    ntt_pow2_dif_outer<PrimeIdx>(data, m, n2, pow2_tw, pool);

    const size_t sub_len = std::min(n2, L1_SUB_NTT_LEN);
    const size_t num_sub = m / sub_len;
    pool.parallel_for(num_sub, 1, [&](size_t b_begin, size_t b_end) {
        for (size_t b = b_begin; b < b_end; ++b) {
            dif_small_block<PrimeIdx>(data + b * sub_len, sub_len, pow2_tw);
        }
    });
}

template <int PrimeIdx>
inline void ntt_pow2_dit_outer(u64* data,
                               size_t m,
                               size_t r0,
                               size_t n2,
                               size_t sub_len,
                               const u64* pow2_inv_tw,
                               u64 inv_m_std,
                               ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;
    const size_t total_bf = m >> 1U;
    for (size_t len = sub_len << 1U; len <= n2; len <<= 1U) {
        const size_t half = len >> 1U;
        const u32 half_shift = static_cast<u32>(std::countr_zero(half));
        const size_t half_mask = half - 1;
        const u64* tw = pow2_inv_tw + (half - 1);

        const bool fuse_scale = (r0 == 1 && len == n2);
        pool.parallel_for(total_bf, 512, [&](size_t begin, size_t end) {
            size_t idx = begin;
            while (idx < end) {
                const size_t blk_id = idx >> half_shift;
                const size_t j0 = idx & half_mask;
                const size_t chunk_len = std::min(end - idx, half - j0);
                u64* p = data + (blk_id * len);
                if (fuse_scale) {
                    for (size_t j = j0; j < j0 + chunk_len; ++j) {
                        const u64 u = p[j];
                        const u64 v = T::mul(p[j + half], tw[j]);
                        // T::mul with standard inv_m_std fuses *M^{-1} and from_mont.
                        p[j] = T::mul(T::add(u, v), inv_m_std);
                        p[j + half] = T::mul(T::sub(u, v), inv_m_std);
                    }
                } else {
                    for (size_t j = j0; j < j0 + chunk_len; ++j) {
                        const u64 u = p[j];
                        const u64 v = T::mul(p[j + half], tw[j]);
                        p[j] = T::add(u, v);
                        p[j + half] = T::sub(u, v);
                    }
                }
                idx += chunk_len;
            }
        });
    }
}

template <int PrimeIdx>
inline void ntt_15smooth_head_inv_to_std(u64* data,
                                         size_t m,
                                         size_t r0,
                                         size_t n2,
                                         u64 inv_m_std,
                                         ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;
    const auto k = WinogradHeadConstants<PrimeIdx>::make(true);
    const u64 wm_inv_std = primitive_root_15smooth<PrimeIdx>(static_cast<u64>(m), true);
    const u64 wm_inv_dom = T::to_domain(wm_inv_std);

    pool.parallel_for(n2, 256, [&](size_t j_begin, size_t j_end) {
        u64 wj = T::to_domain(pow_mod<T::P>(wm_inv_std, static_cast<u64>(j_begin)));
        if (r0 == 3) {
            for (size_t j = j_begin; j < j_end; ++j) {
                const u64 w2 = T::mul(wj, wj);
                const u64 x0 = data[j];
                const u64 x1 = T::mul(data[n2 + j], wj);
                const u64 x2 = T::mul(data[2 * n2 + j], w2);
                u64 y0, y1, y2;
                dft3_winograd<PrimeIdx>(x0, x1, x2, y0, y1, y2, k);
                data[j] = T::mul(y0, inv_m_std);
                data[n2 + j] = T::mul(y1, inv_m_std);
                data[2 * n2 + j] = T::mul(y2, inv_m_std);
                wj = T::mul(wj, wm_inv_dom);
            }
        } else if (r0 == 5) {
            for (size_t j = j_begin; j < j_end; ++j) {
                const u64 w2 = T::mul(wj, wj);
                const u64 w3 = T::mul(w2, wj);
                const u64 w4 = T::mul(w2, w2);
                const u64 x0 = data[j];
                const u64 x1 = T::mul(data[n2 + j], wj);
                const u64 x2 = T::mul(data[2 * n2 + j], w2);
                const u64 x3 = T::mul(data[3 * n2 + j], w3);
                const u64 x4 = T::mul(data[4 * n2 + j], w4);
                u64 y0, y1, y2, y3, y4;
                dft5_winograd<PrimeIdx>(x0, x1, x2, x3, x4, y0, y1, y2, y3, y4, k);
                data[j] = T::mul(y0, inv_m_std);
                data[n2 + j] = T::mul(y1, inv_m_std);
                data[2 * n2 + j] = T::mul(y2, inv_m_std);
                data[3 * n2 + j] = T::mul(y3, inv_m_std);
                data[4 * n2 + j] = T::mul(y4, inv_m_std);
                wj = T::mul(wj, wm_inv_dom);
            }
        } else {
            u64 x[15];
            u64 y[15];
            for (size_t j = j_begin; j < j_end; ++j) {
                x[0] = data[j];
                u64 ws = wj;
                for (size_t s = 1; s < 15; ++s) {
                    x[s] = T::mul(data[s * n2 + j], ws);
                    ws = T::mul(ws, wj);
                }
                dft15_winograd<PrimeIdx>(x, y, k);
                for (size_t t = 0; t < 15; ++t) {
                    data[t * n2 + j] = T::mul(y[t], inv_m_std);
                }
                wj = T::mul(wj, wm_inv_dom);
            }
        }
    });
}

template <int PrimeIdx>
inline void ntt_15smooth_inv_to_std_with_tw(u64* data,
                                            size_t m,
                                            size_t r0,
                                            size_t n2,
                                            const u64* pow2_inv_tw,
                                            ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;
    const u64 inv_m_std = inv_mod<T::P>(static_cast<u64>(m));

    if (m == 1) {
        data[0] = T::from_domain(data[0]);
        return;
    }

    if (n2 >= 2) {
        const size_t sub_len = std::min(n2, L1_SUB_NTT_LEN);
        const size_t num_sub = m / sub_len;
        pool.parallel_for(num_sub, 1, [&](size_t b_begin, size_t b_end) {
            for (size_t b = b_begin; b < b_end; ++b) {
                dit_small_block<PrimeIdx>(data + b * sub_len, sub_len, pow2_inv_tw);
            }
        });
        ntt_pow2_dit_outer<PrimeIdx>(data, m, r0, n2, sub_len, pow2_inv_tw, inv_m_std, pool);
    }

    if (r0 == 1) {
        if (n2 <= L1_SUB_NTT_LEN) {
            pool.parallel_for(m, 512, [&](size_t begin, size_t end) {
                for (size_t i = begin; i < end; ++i) {
                    data[i] = T::mul(data[i], inv_m_std);
                }
            });
        }
        return;
    }

    ntt_15smooth_head_inv_to_std<PrimeIdx>(data, m, r0, n2, inv_m_std, pool);
}

inline void decompose_15smooth(size_t m, size_t& r0, size_t& n2) {
    if (!is_15smooth_ntt_len(static_cast<u64>(m))) {
        throw std::invalid_argument("NTT length m is not a valid 15-smooth length");
    }
    const u32 twos = static_cast<u32>(std::countr_zero(static_cast<u64>(m)));
    n2 = size_t{1} << twos;
    r0 = m >> twos;
}

inline void mul_schoolbook_64(const u64* a,
                              size_t na,
                              const u64* b,
                              size_t nb,
                              u64* out,
                              size_t nout) {
    std::fill(out, out + nout, 0ULL);
    for (size_t i = 0; i < na; ++i) {
        const u128 ai = static_cast<u128>(a[i]);
        if (ai == 0) {
            continue;
        }
        u128 carry = 0;
        for (size_t j = 0; j < nb; ++j) {
            const size_t idx = i + j;
            const u128 prod = ai * static_cast<u128>(b[j]) + carry;
            if (idx < nout) {
                const u128 sum = static_cast<u128>(out[idx]) + prod;
                out[idx] = static_cast<u64>(sum);
                carry = sum >> 64U;
            } else {
                if (prod != 0) {
                    throw std::overflow_error("schoolbook product exceeds nout");
                }
                carry = 0;
            }
        }
        size_t k = i + nb;
        while (carry != 0) {
            if (k >= nout) {
                throw std::overflow_error("schoolbook carry exceeds nout");
            }
            const u128 sum = static_cast<u128>(out[k]) + carry;
            out[k] = static_cast<u64>(sum);
            carry = sum >> 64U;
            ++k;
        }
    }
}

template <int PrimeIdx>
inline void convolve_prime(const u64* a,
                           size_t na,
                           const u64* b,
                           size_t nb,
                           bool is_square,
                           size_t m,
                           size_t r0,
                           size_t n2,
                           u64* r_out,
                           u64* tmp_b,
                           ThreadPool& pool) {
    using T = PrimeTraits<PrimeIdx>;

    // Parallel input reduction into working domain + zero padding (E-23).
    pool.parallel_for(m, 1024, [&](size_t begin, size_t end) {
        const size_t a_end = std::min(end, na);
        for (size_t i = begin; i < a_end; ++i) {
            r_out[i] = T::to_domain(a[i]);
        }
        if (end > na) {
            std::fill(r_out + std::max(begin, na), r_out + end, 0ULL);
        }
    });

    const auto fwd_tw = get_pow2_twiddles<PrimeIdx>(n2, false, pool);
    const auto inv_tw = get_pow2_twiddles<PrimeIdx>(n2, true, pool);

    if (is_square && n2 >= 2) {
        // L1-fused roundtrip: outer DIF -> [L1 dif_small + sqr + dit_small] -> outer DIT.
        // Eliminates two full RAM passes per prime (six RAM passes across the 3-prime triad).
        ntt_15smooth_head_fwd<PrimeIdx>(r_out, m, r0, n2, pool);
        ntt_pow2_dif_outer<PrimeIdx>(r_out, m, n2, fwd_tw->data(), pool);

        const size_t sub_len = std::min(n2, L1_SUB_NTT_LEN);
        const size_t num_sub = m / sub_len;
        const u64 inv_m_std = inv_mod<T::P>(static_cast<u64>(m));
        const bool fuse_scale_l1 = (r0 == 1 && n2 <= L1_SUB_NTT_LEN);
        const u64* fwd_ptr = fwd_tw->data();
        const u64* inv_ptr = inv_tw->data();

        pool.parallel_for(num_sub, 1, [&](size_t b_begin, size_t b_end) {
            for (size_t b = b_begin; b < b_end; ++b) {
                u64* blk = r_out + b * sub_len;
                dif_small_block<PrimeIdx>(blk, sub_len, fwd_ptr);
                for (size_t i = 0; i < sub_len; ++i) {
                    const u64 v = blk[i];
                    blk[i] = T::mul(v, v);
                }
                dit_small_block<PrimeIdx>(blk, sub_len, inv_ptr);
                if (fuse_scale_l1) {
                    for (size_t i = 0; i < sub_len; ++i) {
                        blk[i] = T::mul(blk[i], inv_m_std);
                    }
                }
            }
        });

        ntt_pow2_dit_outer<PrimeIdx>(r_out, m, r0, n2, sub_len, inv_ptr, inv_m_std, pool);
        if (r0 > 1) {
            ntt_15smooth_head_inv_to_std<PrimeIdx>(r_out, m, r0, n2, inv_m_std, pool);
        }
        return;
    }

    ntt_15smooth_fwd_with_tw<PrimeIdx>(r_out, m, r0, n2, fwd_tw->data(), pool);

    if (is_square) {
        pool.parallel_for(m, 1024, [&](size_t begin, size_t end) {
            for (size_t i = begin; i < end; ++i) {
                const u64 v = r_out[i];
                r_out[i] = T::mul(v, v);
            }
        });
    } else {
        pool.parallel_for(m, 1024, [&](size_t begin, size_t end) {
            const size_t b_end = std::min(end, nb);
            for (size_t i = begin; i < b_end; ++i) {
                tmp_b[i] = T::to_domain(b[i]);
            }
            if (end > nb) {
                std::fill(tmp_b + std::max(begin, nb), tmp_b + end, 0ULL);
            }
        });

        ntt_15smooth_fwd_with_tw<PrimeIdx>(tmp_b, m, r0, n2, fwd_tw->data(), pool);

        pool.parallel_for(m, 1024, [&](size_t begin, size_t end) {
            for (size_t i = begin; i < end; ++i) {
                r_out[i] = T::mul(r_out[i], tmp_b[i]);
            }
        });
    }

    ntt_15smooth_inv_to_std_with_tw<PrimeIdx>(r_out, m, r0, n2, inv_tw->data(), pool);
}

}  // namespace detail

template <int PrimeIdx>
inline void ntt_15smooth_fwd(u64* data, size_t m, ThreadPool& pool) {
    size_t r0 = 1;
    size_t n2 = 1;
    detail::decompose_15smooth(m, r0, n2);
    const auto fwd_tw = detail::get_pow2_twiddles<PrimeIdx>(n2, false, pool);
    detail::ntt_15smooth_fwd_with_tw<PrimeIdx>(data, m, r0, n2, fwd_tw->data(), pool);
}

template <int PrimeIdx>
inline void ntt_15smooth_inv_to_std(u64* data, size_t m, ThreadPool& pool) {
    size_t r0 = 1;
    size_t n2 = 1;
    detail::decompose_15smooth(m, r0, n2);
    const auto inv_tw = detail::get_pow2_twiddles<PrimeIdx>(n2, true, pool);
    detail::ntt_15smooth_inv_to_std_with_tw<PrimeIdx>(data, m, r0, n2, inv_tw->data(), pool);
}

inline void mul_15smooth_64(const u64* a,
                            size_t na,
                            const u64* b,
                            size_t nb,
                            u64* out,
                            size_t nout,
                            bool is_square,
                            ThreadPool& pool) {
    if (na == 0 || nb == 0) {
        std::fill(out, out + nout, 0ULL);
        return;
    }
    if (std::min(na, nb) <= SCHOOLBOOK_THRESHOLD_64) {
        detail::mul_schoolbook_64(a, na, is_square ? a : b, is_square ? na : nb, out, nout);
        return;
    }

    const size_t min_conv = na + nb;
    const size_t m = static_cast<size_t>(next_15smooth_len(static_cast<u64>(min_conv)));
    size_t r0 = 1;
    size_t n2 = 1;
    detail::decompose_15smooth(m, r0, n2);

    u64* r1_ptr = nullptr;
    u64* r2_ptr = nullptr;
    u64* r3_ptr = nullptr;
    u64* tmp_b_ptr = nullptr;

    std::vector<u64> local_r1;
    std::vector<u64> local_r2;
    std::vector<u64> local_r3;
    std::vector<u64> local_tmp_b;

    if (m <= detail::NTT_SCRATCH_CACHE_MAX_ELEMS) {
        auto& sc = detail::ntt_thread_scratch();
        if (sc.r1.size() < m) {
            sc.r1.resize(m);
            sc.r2.resize(m);
            sc.r3.resize(m);
        }
        r1_ptr = sc.r1.data();
        r2_ptr = sc.r2.data();
        r3_ptr = sc.r3.data();
        if (!is_square) {
            if (sc.tmp_b.size() < m) {
                sc.tmp_b.resize(m);
            }
            tmp_b_ptr = sc.tmp_b.data();
        }
    } else {
        local_r1.resize(m);
        local_r2.resize(m);
        local_r3.resize(m);
        r1_ptr = local_r1.data();
        r2_ptr = local_r2.data();
        r3_ptr = local_r3.data();
        if (!is_square) {
            local_tmp_b.resize(m);
            tmp_b_ptr = local_tmp_b.data();
        }
    }

    detail::convolve_prime<0>(a, na, b, nb, is_square, m, r0, n2, r1_ptr, tmp_b_ptr, pool);
    detail::convolve_prime<1>(a, na, b, nb, is_square, m, r0, n2, r2_ptr, tmp_b_ptr, pool);
    detail::convolve_prime<2>(a, na, b, nb, is_square, m, r0, n2, r3_ptr, tmp_b_ptr, pool);

    reconstruct_and_carry_64(
        r1_ptr, r2_ptr, r3_ptr, m, out, nout,
        [&pool](size_t count, const std::function<void(size_t, size_t)>& fn) {
            pool.parallel_for(count, 1, fn);
        });
}

[[nodiscard]] inline LeafMulHook make_cpu_leaf_mul_hook(ThreadPool& pool) {
    return [&pool](const u64* a, size_t na, const u64* b, size_t nb, u64* out, size_t nout,
                   bool is_square) {
        mul_15smooth_64(a, na, b, nb, out, nout, is_square, pool);
    };
}

}  // namespace titan::common
