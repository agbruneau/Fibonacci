#pragma once

#include "fibc_io.hpp"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#if defined(__x86_64__) || defined(_M_X64)
#include <immintrin.h>
#endif
#include <algorithm>
#include <atomic>
#include <cassert>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <functional>
#include <new>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Topological 3-hash accumulator matching internal/oracle/digest.go bit-for-bit.
// -----------------------------------------------------------------------------
[[nodiscard]] constexpr u64 splitmix64(u64 x) noexcept {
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

// -----------------------------------------------------------------------------
// L1-Tiled Streamer for consecutive / strided Fibonacci additions in L1d cache
// PRD §3.1 / §3.5 / T04:
//   - Defaults S = 1024 uint64 limbs (16 KiB for ta[S] + tb[S], 64B aligned),
//     K = 256 consecutive terms per tile, carries[K] in L1d.
//   - Zero trailing zero-limb folding: folds splitmix64(i ^ splitmix64(limb)) for
//     guaranteed common indices i < L_min_tile on the fly, captures small top slice
//     [L_min_tile .. L_work) to determine exact L_t and bitlen_t cleanly.
//   - Optionally emits binary "FIBC" chunks or text sci lines in strict order.
// -----------------------------------------------------------------------------
enum class RangeOutFormat : uint8_t {
    None = 0,
    Digest = 1,
    Bin = 2,
    Sci = 3,
};

struct L1TiledConfig {
    size_t tile_s = 1024ULL;
    size_t tile_k = 256ULL;
    size_t num_threads = 1ULL;
    size_t emit_step = 1ULL; // 1 for range, delta in [1..12] for Regime 1 stride
    RangeOutFormat format = RangeOutFormat::None;
    int precision = 7;
};

struct L1TiledResult {
    u64 count = 0ULL;
    u64 total_bits = 0ULL;
    u64 last_bitlen = 0ULL;
    std::string last_sci = "0";
    Digest3Hash digest{};
};

namespace detail {

// Pure L1-d in-place stripe addition without hashing (used in --format none for maximum BW).
inline uint8_t add_stripe_in_l1_fast(const u64* __restrict src, u64* __restrict dst, size_t len,
                                     uint8_t cin) noexcept {
#if defined(__x86_64__) || defined(_M_X64)
    unsigned char c = cin;
    size_t i = 0ULL;
    auto* d = reinterpret_cast<unsigned long long*>(dst);
    const auto* s = reinterpret_cast<const unsigned long long*>(src);
    for (; i + 8ULL <= len; i += 8ULL) {
        c = _addcarry_u64(c, d[i + 0ULL], s[i + 0ULL], &d[i + 0ULL]);
        c = _addcarry_u64(c, d[i + 1ULL], s[i + 1ULL], &d[i + 1ULL]);
        c = _addcarry_u64(c, d[i + 2ULL], s[i + 2ULL], &d[i + 2ULL]);
        c = _addcarry_u64(c, d[i + 3ULL], s[i + 3ULL], &d[i + 3ULL]);
        c = _addcarry_u64(c, d[i + 4ULL], s[i + 4ULL], &d[i + 4ULL]);
        c = _addcarry_u64(c, d[i + 5ULL], s[i + 5ULL], &d[i + 5ULL]);
        c = _addcarry_u64(c, d[i + 6ULL], s[i + 6ULL], &d[i + 6ULL]);
        c = _addcarry_u64(c, d[i + 7ULL], s[i + 7ULL], &d[i + 7ULL]);
    }
    for (; i < len; ++i) {
        c = _addcarry_u64(c, d[i], s[i], &d[i]);
    }
    return static_cast<uint8_t>(c);
#else
    u128 carry = static_cast<u128>(cin);
    size_t i = 0ULL;
    for (; i + 4ULL <= len; i += 4ULL) {
        u128 s0 = static_cast<u128>(dst[i]) + src[i] + carry;
        dst[i] = static_cast<u64>(s0);
        u128 s1 = static_cast<u128>(dst[i + 1ULL]) + src[i + 1ULL] + (s0 >> 64);
        dst[i + 1ULL] = static_cast<u64>(s1);
        u128 s2 = static_cast<u128>(dst[i + 2ULL]) + src[i + 2ULL] + (s1 >> 64);
        dst[i + 2ULL] = static_cast<u64>(s2);
        u128 s3 = static_cast<u128>(dst[i + 3ULL]) + src[i + 3ULL] + (s2 >> 64);
        dst[i + 3ULL] = static_cast<u64>(s3);
        carry = s3 >> 64;
    }
    for (; i < len; ++i) {
        u128 s = static_cast<u128>(dst[i]) + src[i] + carry;
        dst[i] = static_cast<u64>(s);
        carry = s >> 64;
    }
    return static_cast<uint8_t>(carry);
#endif
}

inline uint8_t add_stripe_hash(const u64* __restrict src, u64* __restrict dst, size_t len,
                               size_t base_off, size_t common_limbs, uint8_t cin,
                               u64& xor_acc) noexcept {
    u128 carry = static_cast<u128>(cin);
    size_t hash_end = (base_off < common_limbs) ? std::min(len, common_limbs - base_off) : 0ULL;
    u64 acc = xor_acc;
    size_t i = 0ULL;
    for (; i < hash_end; ++i) {
        u128 s = static_cast<u128>(dst[i]) + src[i] + carry;
        u64 w = static_cast<u64>(s);
        dst[i] = w;
        carry = s >> 64;
        acc ^= splitmix64(static_cast<u64>(base_off + i) ^ splitmix64(w));
    }
    for (; i < len; ++i) {
        u128 s = static_cast<u128>(dst[i]) + src[i] + carry;
        dst[i] = static_cast<u64>(s);
        carry = s >> 64;
    }
    xor_acc = acc;
    return static_cast<uint8_t>(carry);
}

inline void fold_array_prefix(const u64* src, size_t len, size_t base_off, size_t common_limbs,
                              u64& xor_acc) noexcept {
    size_t hash_end = (base_off < common_limbs) ? std::min(len, common_limbs - base_off) : 0ULL;
    u64 acc = xor_acc;
    for (size_t i = 0ULL; i < hash_end; ++i) {
        acc ^= splitmix64(static_cast<u64>(base_off + i) ^ splitmix64(src[i]));
    }
    xor_acc = acc;
}

} // namespace detail

// Stream one contiguous shard [start_k, start_k + shard_terms - 1] seeded by (a_init, b_init)
// where a_init = F(start_k) and b_init = F(start_k + 1).
// Modifies working vectors a_cur / b_cur in-place or allocates one pair of rolling buffers if
// emitting --format bin (single-term frame buffer only for small/medium ranges; L1-Tiled
// never holds K full terms simultaneously in RAM unless emitting bin!).
// `on_output_chunk`: optional callback `(size_t local_tile_idx, const uint8_t* bytes, size_t len) -> bool`.
// Stream one contiguous shard [start_k, start_k + shard_terms - 1] seeded by (a_vec, b_vec)
// where caller provides pre-allocated rolling buffers `a_vec, b_vec` (eliminates multi-GiB page faults
// inside step_ms when shard_terms > K; read-only callers can use the const overload below).
inline L1TiledResult run_l1_tiled_shard_inplace(
    u64 start_k, u64 shard_terms, std::vector<u64>& a_vec, size_t na_init,
    std::vector<u64>& b_vec, size_t nb_init, const L1TiledConfig& cfg, u64 global_start_k,
    const std::function<bool(const u64* k_vals, size_t num_emitted,
                             const std::vector<std::vector<u64>>& frames,
                             const std::vector<u64>& bitlens)>& bin_emitter = nullptr,
    const std::function<bool(const std::vector<std::string>& scis)>& sci_emitter = nullptr) {
    L1TiledResult out{};
    if (shard_terms == 0ULL) {
        return out;
    }

    const size_t S = std::max<size_t>(64ULL, cfg.tile_s);
    const size_t K = std::max<size_t>(2ULL, cfg.tile_k);
    const size_t step = std::max<size_t>(1ULL, cfg.emit_step);
    const bool need_digest = (cfg.format == RangeOutFormat::Digest);
    const bool need_bin = (cfg.format == RangeOutFormat::Bin);
    const bool need_sci = (cfg.format == RangeOutFormat::Sci);

    // Ensure rolling buffers accommodate growth if multiple tiles run sequentially in this shard.
    size_t min_tile_grow = std::min<size_t>(static_cast<size_t>(shard_terms), K) / 85ULL + 16ULL;
    size_t work_cap = std::max(na_init, nb_init) +
                      ((shard_terms > K) ? (static_cast<size_t>(shard_terms / 85ULL) + 32ULL) : min_tile_grow);
    if (a_vec.size() < work_cap) {
        a_vec.resize(work_cap, 0ULL);
    }
    if (b_vec.size() < work_cap) {
        b_vec.resize(work_cap, 0ULL);
    }
    size_t la = trim_limbs(a_vec.data(), na_init);
    size_t lb = trim_limbs(b_vec.data(), nb_init);

    // Aligned L1d scratch arrays ta[S] + tb[S] (16 KiB at S=1024)
    u64* ta = static_cast<u64*>(::operator new(S * sizeof(u64), std::align_val_t(64)));
    u64* tb = static_cast<u64*>(::operator new(S * sizeof(u64), std::align_val_t(64)));

    std::vector<uint8_t> carries(K, 0U);
    std::vector<u64> term_xor(K, 0ULL);
    std::vector<u64> top_buf; // flattened K * tail_cap top words beyond common_limbs

    std::vector<std::vector<u64>> tile_frames;
    std::vector<u64> tile_bitlens;
    std::vector<u64> tile_ks;
    if (need_bin) {
        tile_frames.resize(K);
        tile_bitlens.resize(K);
        tile_ks.resize(K);
    }
    std::vector<std::string> tile_scis;
    if (need_sci) {
        tile_scis.reserve(K);
    }

    u64 processed = 0ULL;
    while (processed < shard_terms) {
        size_t kt = static_cast<size_t>(std::min<u64>(K, shard_terms - processed));
        // Even kt keeps parity clean between (a_vec, b_vec) -> final (ta, tb), except possibly last
        // partial tile where tracking parity fixes final writeback cleanly.
        u64 tile_k0 = start_k + processed;

        // Every term t in [0..kt-1] has length <= lb + ceil(kt/90) + 4, and >= common_limbs.
        // Note: if tile_k0 == 0, F(0) has 0 limbs whereas F(1) has 1 limb; setting common_limbs =
        // (tile_k0 == 0 ? 0 : la) makes all indices i < common_limbs guaranteed valid for every
        // term t in this tile!
        size_t common_limbs = (tile_k0 == 0ULL) ? 0ULL : la;
        size_t tile_work_limbs = std::max(la, lb) + (kt / 90ULL) + 6ULL;
        tile_work_limbs = std::min(tile_work_limbs, work_cap);
        // Reserve space for top words [common_limbs .. tile_work_limbs) per term to compute exact
        // bitlen, top_limb, tail hash, and O(1) sci without touching full DRAM arrays!
        size_t top_keep_extra = (need_sci || processed + kt == shard_terms) ? 10ULL : 1ULL;
        size_t top_start = (common_limbs > top_keep_extra) ? (common_limbs - top_keep_extra) : 0ULL;
        if (!need_digest && !need_sci && !need_bin && (processed + kt < shard_terms)) {
            // Fast path (`--format none`, interior tile): only need enough top limbs to find bitlen!
            // `common_limbs` can be `la` (`top_start = la`), avoiding reading lower limbs into top_buf.
            top_start = (la > 0ULL) ? (la - 1ULL) : 0ULL;
        }
        size_t tail_cap = tile_work_limbs - top_start;
        if (top_buf.size() < kt * tail_cap) {
            top_buf.resize(kt * tail_cap);
        }

        std::fill_n(carries.data(), kt, uint8_t{0});
        std::fill_n(term_xor.data(), kt, 0ULL);

        if (need_bin) {
            for (size_t t = 0ULL; t < kt; ++t) {
                tile_frames[t].assign(tile_work_limbs, 0ULL);
            }
        }

        // Stripe sweep LSW -> MSW strictly in L1d!
        for (size_t off = 0ULL; off < tile_work_limbs; off += S) {
            size_t slen = std::min(S, tile_work_limbs - off);
            std::copy_n(a_vec.data() + off, slen, ta);
            std::copy_n(b_vec.data() + off, slen, tb);
            const bool in_top_stripe = (off + slen > top_start);
            const bool rolling_next = (processed + kt < shard_terms);

            if (!need_digest && !need_bin && !in_top_stripe) {
                // Fast branch-free interior L1d loop (--format none / --format sci below top stripe).
                for (size_t t = 2ULL; t + 1ULL < kt; t += 2ULL) {
                    carries[t] = detail::add_stripe_in_l1_fast(tb, ta, slen, carries[t]);
                    carries[t + 1ULL] =
                        detail::add_stripe_in_l1_fast(ta, tb, slen, carries[t + 1ULL]);
                }
                if ((kt & 1ULL) == 1ULL && kt >= 3ULL) {
                    size_t t = kt - 1ULL;
                    carries[t] = detail::add_stripe_in_l1_fast(tb, ta, slen, carries[t]);
                }
            } else {
                auto capture_term = [&](size_t t, const u64* buf) noexcept {
                    if (need_bin && (((tile_k0 + t - global_start_k) % step) == 0ULL)) {
                        std::copy_n(buf, slen, tile_frames[t].data() + off);
                    }
                    if (in_top_stripe) {
                        size_t c_lo = (top_start > off) ? (top_start - off) : 0ULL;
                        for (size_t i = c_lo; i < slen; ++i) {
                            top_buf[t * tail_cap + (off + i - top_start)] = buf[i];
                        }
                    }
                };

                // Term 0 = ta
                if (need_digest && (((tile_k0 - global_start_k) % step) == 0ULL)) {
                    detail::fold_array_prefix(ta, slen, off, common_limbs, term_xor[0]);
                }
                capture_term(0ULL, ta);

                // Term 1 = tb (if kt >= 2)
                if (kt >= 2ULL) {
                    if (need_digest && (((tile_k0 + 1ULL - global_start_k) % step) == 0ULL)) {
                        detail::fold_array_prefix(tb, slen, off, common_limbs, term_xor[1]);
                    }
                    capture_term(1ULL, tb);
                }

                // Terms 2 .. kt-1
                for (size_t t = 2ULL; t < kt; ++t) {
                    bool emit_this = (((tile_k0 + t - global_start_k) % step) == 0ULL);
                    if ((t & 1ULL) == 0ULL) {
                        if (need_digest && emit_this) {
                            carries[t] = detail::add_stripe_hash(tb, ta, slen, off, common_limbs,
                                                                 carries[t], term_xor[t]);
                        } else {
                            carries[t] = detail::add_stripe_in_l1_fast(tb, ta, slen, carries[t]);
                        }
                        capture_term(t, ta);
                    } else {
                        if (need_digest && emit_this) {
                            carries[t] = detail::add_stripe_hash(ta, tb, slen, off, common_limbs,
                                                                 carries[t], term_xor[t]);
                        } else {
                            carries[t] = detail::add_stripe_in_l1_fast(ta, tb, slen, carries[t]);
                        }
                        capture_term(t, tb);
                    }
                }
            }

            // Roll state for next tile if needed
            if (rolling_next) {
                // Next step t = kt produces F(k0 + kt), t = kt+1 produces F(k0 + kt + 1)
                // Wait: if kt == 1, only ta = F(k0), tb = F(k0+1) are valid -> next tile already has
                // F(k0+1) in tb and F(k0)+F(k0+1) in ta!
                uint8_t c_extra0 = (off == 0ULL) ? 0U : carries[0]; // reuse carries[0], carries[1] safely
                uint8_t c_extra1 = (off == 0ULL) ? 0U : carries[1];
                if (kt == 1ULL) {
                    // Advance (ta, tb) by 1: new a = tb, new b = ta + tb
                    carries[0] = detail::add_stripe_in_l1_fast(tb, ta, slen, c_extra0);
                    std::copy_n(tb, slen, a_vec.data() + off);
                    std::copy_n(ta, slen, b_vec.data() + off);
                } else {
                    if ((kt & 1ULL) == 0ULL) {
                        // Even kt: last term (kt-1) is odd -> tb holds F(k0+kt-1), ta holds F(k0+kt-2).
                        // Step kt (even): ta = ta + tb = F(k0+kt)
                        // Step kt+1 (odd): tb = tb + ta = F(k0+kt+1)
                        carries[0] = detail::add_stripe_in_l1_fast(tb, ta, slen, c_extra0);
                        carries[1] = detail::add_stripe_in_l1_fast(ta, tb, slen, c_extra1);
                        std::copy_n(ta, slen, a_vec.data() + off);
                        std::copy_n(tb, slen, b_vec.data() + off);
                    } else {
                        // Odd kt >= 3: last term (kt-1) is even -> ta holds F(k0+kt-1), tb holds F(k0+kt-2).
                        // Step kt (odd): tb = tb + ta = F(k0+kt)
                        // Step kt+1 (even): ta = ta + tb = F(k0+kt+1)
                        carries[0] = detail::add_stripe_in_l1_fast(ta, tb, slen, c_extra0);
                        carries[1] = detail::add_stripe_in_l1_fast(tb, ta, slen, c_extra1);
                        std::copy_n(tb, slen, a_vec.data() + off);
                        std::copy_n(ta, slen, b_vec.data() + off);
                    }
                }
            }
        } // end stripe loop

        if (processed + kt < shard_terms) {
            la = trim_limbs(a_vec.data(), std::min<size_t>(work_cap, tile_work_limbs + 2ULL));
            lb = trim_limbs(b_vec.data(), std::min<size_t>(work_cap, tile_work_limbs + 2ULL));
        }

        // Post-process terms in this tile (exact bitlen, top tail hash, sci, bin emit)
        if (need_sci) {
            tile_scis.clear();
        }
        size_t emitted_in_tile = 0ULL;

        for (size_t t = 0ULL; t < kt; ++t) {
            u64 k_abs = tile_k0 + t;
            bool emit_this = (((k_abs - global_start_k) % step) == 0ULL);
            if (!emit_this) {
                continue;
            }
            const u64* tail_ptr = top_buf.data() + t * tail_cap;
            size_t len_t = 0ULL;
            if (k_abs == 0ULL) {
                len_t = 0ULL;
            } else {
                size_t nz = tail_cap;
                while (nz > 0ULL && tail_ptr[nz - 1ULL] == 0ULL) {
                    --nz;
                }
                if (nz > 0ULL) {
                    len_t = top_start + nz;
                } else {
                    len_t = common_limbs;
                }
            }

            u64 bl = 0ULL;
            if (len_t > 0ULL) {
                // Guarantee top limb lookup even if top_start == len_t - 1
                u64 top_limb = 0ULL;
                if (len_t > top_start) {
                    top_limb = tail_ptr[len_t - 1ULL - top_start];
                } else {
                    // Fallback ONLY if top_start > 0 & top_buf zero (impossible for k>=1 unless common_limbs was exact)
                    top_limb = (t == 0ULL) ? a_vec[len_t - 1ULL] : 0ULL;
                }
                assert(top_limb != 0ULL);
                bl = static_cast<u64>(len_t - 1ULL) * 64ULL +
                     static_cast<u64>(64U - static_cast<uint32_t>(__builtin_clzll(top_limb)));
            }

            ++out.count;
            out.total_bits += bl;

            if (need_digest) {
                u64 val_k = 0ULL;
                if (bl != 0ULL) {
                    u64 h = splitmix64(bl) ^ term_xor[t];
                    for (size_t i = common_limbs; i < len_t; ++i) {
                        u64 w = (i >= top_start) ? tail_ptr[i - top_start] : 0ULL;
                        h ^= splitmix64(static_cast<u64>(i) ^ splitmix64(w));
                    }
                    val_k = h;
                }
                out.digest.add_term(k_abs, val_k);
            }

            if (need_bin) {
                tile_ks[emitted_in_tile] = k_abs;
                tile_bitlens[emitted_in_tile] = bl;
                if (emitted_in_tile != t) {
                    tile_frames[emitted_in_tile] = std::move(tile_frames[t]);
                }
                tile_frames[emitted_in_tile].resize(len_t);
            }
            if (need_sci) {
                if (bl == 0ULL) {
                    tile_scis.emplace_back("0");
                } else {
                    size_t avail = len_t - top_start;
                    size_t keep = std::min<size_t>(avail, 10ULL);
                    tile_scis.push_back(format_scientific_from_top_limbs(
                        bl, tail_ptr + (avail - keep), keep, len_t, cfg.precision));
                }
            }
            ++emitted_in_tile;

            // Update last term metadata
            out.last_bitlen = bl;
            if (processed + t + step >= shard_terms && (processed + t + 1ULL <= shard_terms)) {
                if (bl == 0ULL) {
                    out.last_sci = "0";
                } else if (need_sci && !tile_scis.empty()) {
                    out.last_sci = tile_scis.back();
                } else {
                    size_t avail = len_t - top_start;
                    size_t keep = std::min<size_t>(avail, 10ULL);
                    out.last_sci = format_scientific_from_top_limbs(
                        bl, tail_ptr + (avail - keep), keep, len_t, cfg.precision);
                }
            }
        }

        if (need_bin && bin_emitter) {
            if (!bin_emitter(tile_ks.data(), emitted_in_tile, tile_frames, tile_bitlens)) {
                break;
            }
        }
        if (need_sci && sci_emitter) {
            if (!sci_emitter(tile_scis)) {
                break;
            }
        }

        processed += kt;
    }

    ::operator delete(ta, std::align_val_t(64));
    ::operator delete(tb, std::align_val_t(64));
    return out;
}

inline L1TiledResult run_l1_tiled_shard(
    u64 start_k, u64 shard_terms, const u64* a_init, size_t na_init, const u64* b_init,
    size_t nb_init, const L1TiledConfig& cfg, u64 global_start_k,
    const std::function<bool(const u64* k_vals, size_t num_emitted,
                             const std::vector<std::vector<u64>>& frames,
                             const std::vector<u64>& bitlens)>& bin_emitter = nullptr,
    const std::function<bool(const std::vector<std::string>& scis)>& sci_emitter = nullptr) {
    if (shard_terms == 0ULL) {
        return L1TiledResult{};
    }
    const size_t K = std::max<size_t>(2ULL, cfg.tile_k);
    size_t min_tile_grow = std::min<size_t>(static_cast<size_t>(shard_terms), K) / 85ULL + 16ULL;
    size_t work_cap = std::max(na_init, nb_init) +
                      ((shard_terms > K) ? (static_cast<size_t>(shard_terms / 85ULL) + 32ULL) : min_tile_grow);
    std::vector<u64> a_vec(work_cap, 0ULL);
    std::vector<u64> b_vec(work_cap, 0ULL);
    if (na_init > 0ULL) {
        std::copy_n(a_init, na_init, a_vec.data());
    }
    if (nb_init > 0ULL) {
        std::copy_n(b_init, nb_init, b_vec.data());
    }
    return run_l1_tiled_shard_inplace(start_k, shard_terms, a_vec, na_init, b_vec, nb_init, cfg,
                                      global_start_k, bin_emitter, sci_emitter);
}

} // namespace fib::common
