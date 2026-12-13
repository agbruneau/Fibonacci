#pragma once

#include "garner_192.hpp"
#include "parallel_steal.hpp"
#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Two-pass parallel carry propagation for 192-bit NTT/RNS convolution coefficients.
//
// Each output position i receives a 192-bit sum X[i] = w0 + w1*2^64 + w2*2^128
// from Garner CRT over (r1[i], r2[i], r3[i]).
// The true big-integer product sum_i X[i] * (2^64)^i (for 64-bit limbs? Wait:
// in 32-bit radix NTT, limbs are 32-bit so stride is 2^32 per position!
// We support BOTH 32-bit radix packing into 64-bit canonical limbs AND
// direct 64-bit radix carry propagation).
//
// Radix 2^32 mode (used with 3x64b RNS-NTT so up to 2^32 convolution length
// stays strictly < P1*P2*P3 < 2^192 without overflow!):
//   Every pair of 32-bit convolution coefficients (2*j, 2*j+1) maps to one
//   64-bit canonical limb out[j] (low 32 bits + high 32 bits), and the carry
//   from position k into position k+1 shifts right by 32 bits!
//   Because X[k] < 2^192, after adding incoming carry C < 2^160,
//   total S = X[k] + C < 2^193, limb_32 = S & 0xffffffff, next carry = S >> 32 < 2^161.
// -----------------------------------------------------------------------------

struct Carry160 {
    u64 c0;
    u64 c1;
    u64 c2; // < 2^33
};

// Reconstruct Garner CRT + 2-pass parallel carry propagation from 32-bit radix NTT
// residues (r1, r2, r3) of length `coeff_len` into `out_limbs` (64-bit canonical limbs).
// `out_limbs` must have size >= `(coeff_len + 1) / 2` (extra limbs zeroed).
inline void garner_carry_2pass_32to64(const u64* r1, const u64* r2, const u64* r3,
                                      size_t coeff_len, u64* out_limbs, size_t out_len,
                                      size_t num_threads = 1ULL) {
    if (out_len == 0ULL) {
        return;
    }
    std::fill_n(out_limbs, out_len, 0ULL);
    if (coeff_len == 0ULL) {
        return;
    }

    // Single-threaded fast path (avoids temporary 32-bit scratch).
    constexpr size_t kParallelThreshold = 4096ULL;
    if (num_threads <= 1ULL || coeff_len < kParallelThreshold) {
        u128 c_lo_hi = 0U; // bits [0..127] of carry
        u64 c_top = 0ULL;  // bits [128..191] of carry
        size_t pairs = std::min<size_t>(out_len, (coeff_len + 1ULL) / 2ULL);

        auto step_pos = [&](size_t idx) -> uint32_t {
            U192 x = (idx < coeff_len) ? garner_192_fast(r1[idx], r2[idx], r3[idx]) : U192{0ULL, 0ULL, 0ULL};
            // total = x + carry (up to 192 + 160 bits, never >= 2^193)
            u128 s01 = static_cast<u128>(x.w0) + static_cast<u64>(c_lo_hi);
            uint32_t limb32 = static_cast<uint32_t>(s01 & 0xffffffffULL);

            // Add carry[64..127] + x.w1 shifted appropriately before shifting by 32
            u64 s0_hi32 = static_cast<u64>(s01 >> 32); // includes carry from w0 + c0
            // Wait: simpler 32-bit shift on 3x64 words!
            u128 acc0 = static_cast<u128>(x.w0) + static_cast<u64>(c_lo_hi);
            u64 w0 = static_cast<u64>(acc0);
            u128 acc1 = static_cast<u128>(x.w1) + static_cast<u64>(c_lo_hi >> 64) + static_cast<u64>(acc0 >> 64);
            u64 w1 = static_cast<u64>(acc1);
            u128 acc2 = static_cast<u128>(x.w2) + c_top + static_cast<u64>(acc1 >> 64);
            u64 w2 = static_cast<u64>(acc2);
            (void)s0_hi32;

            limb32 = static_cast<uint32_t>(w0 & 0xffffffffULL);
            u64 nw0 = (w0 >> 32) | (w1 << 32);
            u64 nw1 = (w1 >> 32) | (w2 << 32);
            u64 nw2 = (w2 >> 32) | (static_cast<u64>(acc2 >> 64) << 32);
            c_lo_hi = static_cast<u128>(nw0) | (static_cast<u128>(nw1) << 64);
            c_top = nw2;
            return limb32;
        };

        for (size_t j = 0ULL; j < pairs; ++j) {
            uint32_t lo32 = step_pos(2ULL * j);
            uint32_t hi32 = step_pos(2ULL * j + 1ULL);
            out_limbs[j] = static_cast<u64>(lo32) | (static_cast<u64>(hi32) << 32);
        }
        // Flush any remaining carry words past pairs up to out_len.
        size_t j = pairs;
        while (j < out_len && (c_lo_hi != 0U || c_top != 0ULL)) {
            u64 limb64 = static_cast<u64>(c_lo_hi);
            out_limbs[j++] = limb64;
            u64 nw0 = static_cast<u64>(c_lo_hi >> 64);
            c_lo_hi = static_cast<u128>(nw0) | (static_cast<u128>(c_top) << 64);
            c_top = 0ULL;
        }
        return;
    }

    // Parallel 2-pass carry propagation:
    // Partition in pairs of 32-bit coefficients so each chunk maps cleanly to whole
    // 64-bit limbs [limb_lo, limb_hi) in out_limbs!
    size_t max_pairs = std::min<size_t>(out_len, (coeff_len + 1ULL) / 2ULL);
    constexpr size_t kMinChunkPairs = 1024ULL; // 2048 coeff pairs = 16 KiB output per chunk
    size_t chunk_pairs = std::max<size_t>(
        kMinChunkPairs, (max_pairs + (num_threads * 4ULL) - 1ULL) / (num_threads * 4ULL));
    size_t num_chunks = (max_pairs + chunk_pairs - 1ULL) / chunk_pairs;

    std::vector<Carry160> chunk_carries(num_chunks, Carry160{0ULL, 0ULL, 0ULL});

    // Pass 1: Local Garner + local carry within each chunk of 64-bit limb pairs.
    parallel_steal(num_chunks, 1ULL, num_threads, [&](size_t c_lo_idx, size_t c_hi_idx) {
        for (size_t c = c_lo_idx; c < c_hi_idx; ++c) {
            size_t j_begin = c * chunk_pairs;
            size_t j_end = std::min(max_pairs, j_begin + chunk_pairs);

            u64 c0 = 0ULL;
            u64 c1 = 0ULL;
            u64 c2 = 0ULL;

            auto step = [&](size_t idx) -> uint32_t {
                U192 x = (idx < coeff_len) ? garner_192_fast(r1[idx], r2[idx], r3[idx]) : U192{0ULL, 0ULL, 0ULL};
                u128 acc0 = static_cast<u128>(x.w0) + c0;
                u64 w0 = static_cast<u64>(acc0);
                u128 acc1 = static_cast<u128>(x.w1) + c1 + static_cast<u64>(acc0 >> 64);
                u64 w1 = static_cast<u64>(acc1);
                u128 acc2 = static_cast<u128>(x.w2) + c2 + static_cast<u64>(acc1 >> 64);
                u64 w2 = static_cast<u64>(acc2);

                uint32_t limb32 = static_cast<uint32_t>(w0 & 0xffffffffULL);
                c0 = (w0 >> 32) | (w1 << 32);
                c1 = (w1 >> 32) | (w2 << 32);
                c2 = (w2 >> 32) | (static_cast<u64>(acc2 >> 64) << 32);
                return limb32;
            };

            for (size_t j = j_begin; j < j_end; ++j) {
                uint32_t lo32 = step(2ULL * j);
                uint32_t hi32 = step(2ULL * j + 1ULL);
                out_limbs[j] = static_cast<u64>(lo32) | (static_cast<u64>(hi32) << 32);
            }
            chunk_carries[c] = Carry160{c0, c1, c2};
        }
    });

    // Pass 2: Sequentially ripple carries across chunk boundaries!
    // Each chunk carry is < 2^160 (< 3 limbs of 64 bits), so ripple stops almost immediately!
    u64 carry0 = 0ULL;
    u64 carry1 = 0ULL;
    u64 carry2 = 0ULL;
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        size_t j_begin = c * chunk_pairs;
        size_t j_end = std::min(max_pairs, j_begin + chunk_pairs);

        size_t j = j_begin;
        while (j < j_end && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
            u128 s = static_cast<u128>(out_limbs[j]) + carry0;
            out_limbs[j] = static_cast<u64>(s);
            u64 cin = static_cast<u64>(s >> 64);
            u128 s1 = static_cast<u128>(carry1) + cin;
            carry0 = static_cast<u64>(s1);
            carry1 = carry2 + static_cast<u64>(s1 >> 64);
            carry2 = 0ULL;
            ++j;
        }

        // Add chunk c's outgoing carry into running carry for chunk c+1.
        Carry160 out_c = chunk_carries[c];
        u128 t0 = static_cast<u128>(carry0) + out_c.c0;
        carry0 = static_cast<u64>(t0);
        u128 t1 = static_cast<u128>(carry1) + out_c.c1 + static_cast<u64>(t0 >> 64);
        carry1 = static_cast<u64>(t1);
        carry2 = carry2 + out_c.c2 + static_cast<u64>(t1 >> 64);
    }

    size_t tail = max_pairs;
    while (tail < out_len && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
        out_limbs[tail++] = carry0;
        carry0 = carry1;
        carry1 = carry2;
        carry2 = 0ULL;
    }
}

// Two-pass addition of two `uint64_t` arrays (for large big integers in parallel):
//   dst[0..n-1] = a[0..n-1] + b[0..n-1], returns final carry (0 or 1).
// Used when limbs >= 8192 and threads > 1.
inline u64 add_limbs_parallel(u64* dst, const u64* a, const u64* b, size_t n, size_t num_threads) {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (num_threads <= 1ULL || n < 8192ULL) {
        u128 c = 0U;
        for (size_t i = 0ULL; i < n; ++i) {
            c = static_cast<u128>(a[i]) + static_cast<u128>(b[i]) + c;
            dst[i] = static_cast<u64>(c);
            c >>= 64;
        }
        return static_cast<u64>(c);
    }

    constexpr size_t kMinChunk = 2048ULL;
    size_t chunk_sz = std::max<size_t>(kMinChunk, (n + (num_threads * 4ULL) - 1ULL) / (num_threads * 4ULL));
    size_t num_chunks = (n + chunk_sz - 1ULL) / chunk_sz;
    std::vector<uint8_t> gen_carry(num_chunks, 0U);
    std::vector<uint8_t> all_ones(num_chunks, 0U);

    parallel_steal(num_chunks, 1ULL, num_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            size_t lo = c * chunk_sz;
            size_t hi = std::min(n, lo + chunk_sz);
            u128 carry = 0U;
            bool ones = true;
            for (size_t i = lo; i < hi; ++i) {
                carry = static_cast<u128>(a[i]) + static_cast<u128>(b[i]) + carry;
                u64 w = static_cast<u64>(carry);
                dst[i] = w;
                ones = ones && (w == ~0ULL);
                carry >>= 64;
            }
            gen_carry[c] = static_cast<uint8_t>(carry);
            all_ones[c] = ones ? 1U : 0U;
        }
    });

    // Prefix carry propagation across chunks
    std::vector<uint8_t> in_carry(num_chunks, 0U);
    uint8_t c_run = 0U;
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        in_carry[c] = c_run;
        c_run = static_cast<uint8_t>(gen_carry[c] | (all_ones[c] & c_run));
    }

    parallel_steal(num_chunks, 1ULL, num_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            if (in_carry[c] == 0U) {
                continue;
            }
            size_t lo = c * chunk_sz;
            size_t hi = std::min(n, lo + chunk_sz);
            for (size_t i = lo; i < hi; ++i) {
                u64 w = dst[i] + 1ULL;
                dst[i] = w;
                if (w != 0ULL) {
                    break;
                }
            }
        }
    });

    return static_cast<u64>(c_run);
}

// -----------------------------------------------------------------------------
// Base-2^64 parallel 2-pass Garner CRT + carry propagation (64-bit limbs in,
// 64-bit canonical limbs out). Used by CUDA 3x64b NTT and chunked spill pipeline.
// Since P1*P2*P3 < 2^192 - 2^168, any intermediate carry within a chunk stays
// strictly < 2^128. Pass 2 allows a 192-bit Carry128Plus for cross-chunk ripple.
// -----------------------------------------------------------------------------

struct Carry128Plus {
    u64 c0 = 0ULL;
    u64 c1 = 0ULL;
    u64 c2 = 0ULL;
};

struct ChunkCarrySpan {
    size_t lo = 0ULL;
    size_t hi = 0ULL;
    Carry128Plus carry{};
};

// Pass 1 on an arbitrary subrange [base_lo, base_lo + len), reading r3[0..len)
// and updating r1[base_lo..base_lo+len) in-place. Appends exact subchunk spans to `spans_out`.
inline void garner_64to64_pass1_span(u64* __restrict r1_full, const u64* __restrict r2_full,
                                     const u64* __restrict r3_slice, size_t base_lo, size_t len,
                                     size_t sub_sz, std::vector<ChunkCarrySpan>& spans_out,
                                     size_t num_threads = 1ULL) {
    if (len == 0ULL) {
        return;
    }
    if (sub_sz == 0ULL) {
        sub_sz = 65536ULL;
    }
    const size_t num_subs = (len + sub_sz - 1ULL) / sub_sz;
    const size_t out_offset = spans_out.size();
    spans_out.resize(out_offset + num_subs);

    auto run_range = [&](size_t s_lo, size_t s_hi) {
        for (size_t s = s_lo; s < s_hi; ++s) {
            const size_t rel_lo = s * sub_sz;
            const size_t rel_hi = std::min(len, rel_lo + sub_sz);
            const size_t abs_lo = base_lo + rel_lo;
            const size_t abs_hi = base_lo + rel_hi;
            u128 carry = 0U;
            for (size_t idx = rel_lo; idx < rel_hi; ++idx) {
                const size_t abs_i = base_lo + idx;
                const U192 x = garner_192_fast(r1_full[abs_i], r2_full[abs_i], r3_slice[idx]);
                const u128 s0 = static_cast<u128>(x.w0) + static_cast<u64>(carry);
                r1_full[abs_i] = static_cast<u64>(s0);
                const u128 s1 =
                    static_cast<u128>(x.w1) + (s0 >> 64U) + static_cast<u64>(carry >> 64U);
                const u128 s2 = static_cast<u128>(x.w2) + (s1 >> 64U);
                carry = (s2 << 64U) | static_cast<u64>(s1);
            }
            spans_out[out_offset + s] = ChunkCarrySpan{
                abs_lo, abs_hi, Carry128Plus{static_cast<u64>(carry), static_cast<u64>(carry >> 64U), 0ULL}};
        }
    };
    if (num_threads <= 1ULL || num_subs <= 1ULL) {
        run_range(0ULL, num_subs);
    } else {
        parallel_steal(num_subs, 1ULL, num_threads, run_range);
    }
}

// Pass 2 over sorted contiguous ChunkCarrySpan entries covering [0, min(out_len, total_len)).
inline void ripple_spans_carries_64(u64* out_limbs, size_t out_len,
                                    const std::vector<ChunkCarrySpan>& spans) noexcept {
    if (out_len == 0ULL || spans.empty()) {
        return;
    }
    u64 carry0 = 0ULL;
    u64 carry1 = 0ULL;
    u64 carry2 = 0ULL;
    size_t max_hi = 0ULL;
    for (const auto& sp : spans) {
        const size_t hi = std::min(out_len, sp.hi);
        if (hi > max_hi) {
            max_hi = hi;
        }
        size_t j = sp.lo;
        while (j < hi && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
            const u128 sum0 = static_cast<u128>(out_limbs[j]) + carry0;
            out_limbs[j] = static_cast<u64>(sum0);
            const u128 sum1 = static_cast<u128>(carry1) + static_cast<u64>(sum0 >> 64U);
            carry0 = static_cast<u64>(sum1);
            carry1 = carry2 + static_cast<u64>(sum1 >> 64U);
            carry2 = 0ULL;
            ++j;
        }
        const u128 t0 = static_cast<u128>(carry0) + sp.carry.c0;
        carry0 = static_cast<u64>(t0);
        const u128 t1 = static_cast<u128>(carry1) + sp.carry.c1 + static_cast<u64>(t0 >> 64U);
        carry1 = static_cast<u64>(t1);
        carry2 = carry2 + sp.carry.c2 + static_cast<u64>(t1 >> 64U);
    }
    size_t tail = max_hi;
    while (tail < out_len && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
        const u128 sum0 = static_cast<u128>(out_limbs[tail]) + carry0;
        out_limbs[tail] = static_cast<u64>(sum0);
        const u128 sum1 = static_cast<u128>(carry1) + static_cast<u64>(sum0 >> 64U);
        carry0 = static_cast<u64>(sum1);
        carry1 = carry2 + static_cast<u64>(sum1 >> 64U);
        carry2 = 0ULL;
        ++tail;
    }
}

// Pass 1 on one contiguous span [0, len): writes base-2^64 chunk-local sums into
// out_limbs (may alias r1 for zero-extra-RAM in-place Garner) and outputs per-subchunk carries.
// Each subchunk `s` spans [s*sub_sz, min(len, (s+1)*sub_sz)).
inline void garner_64to64_pass1_inplace(u64* __restrict r1_or_out, const u64* __restrict r2,
                                        const u64* __restrict r3, size_t len, size_t sub_sz,
                                        Carry128Plus* __restrict sub_carries,
                                        size_t num_threads = 1ULL) {
    if (len == 0ULL) {
        return;
    }
    if (sub_sz == 0ULL) {
        sub_sz = 65536ULL;
    }
    const size_t num_subs = (len + sub_sz - 1ULL) / sub_sz;
    auto run_range = [&](size_t s_lo, size_t s_hi) {
        for (size_t s = s_lo; s < s_hi; ++s) {
            const size_t lo = s * sub_sz;
            const size_t hi = std::min(len, lo + sub_sz);
            u128 carry = 0U;
            for (size_t i = lo; i < hi; ++i) {
                const U192 x = garner_192_fast(r1_or_out[i], r2[i], r3[i]);
                const u128 s0 = static_cast<u128>(x.w0) + static_cast<u64>(carry);
                r1_or_out[i] = static_cast<u64>(s0);
                const u128 s1 =
                    static_cast<u128>(x.w1) + (s0 >> 64U) + static_cast<u64>(carry >> 64U);
                const u128 s2 = static_cast<u128>(x.w2) + (s1 >> 64U);
                carry = (s2 << 64U) | static_cast<u64>(s1);
            }
            sub_carries[s] = Carry128Plus{static_cast<u64>(carry), static_cast<u64>(carry >> 64U),
                                          0ULL};
        }
    };
    if (num_threads <= 1ULL || num_subs <= 1ULL) {
        run_range(0ULL, num_subs);
    } else {
        parallel_steal(num_subs, 1ULL, num_threads, run_range);
    }
}

// Pass 2: sequentially ripples subchunk carries across out_limbs[0..out_len) in-place.
inline void ripple_subchunk_carries_64(u64* out_limbs, size_t out_len, size_t len, size_t sub_sz,
                                       const Carry128Plus* sub_carries) noexcept {
    if (out_len == 0ULL || len == 0ULL) {
        return;
    }
    if (sub_sz == 0ULL) {
        sub_sz = 65536ULL;
    }
    const size_t num_subs = (len + sub_sz - 1ULL) / sub_sz;
    u64 carry0 = 0ULL;
    u64 carry1 = 0ULL;
    u64 carry2 = 0ULL;
    for (size_t s = 0ULL; s < num_subs; ++s) {
        const size_t lo = s * sub_sz;
        const size_t hi = std::min(out_len, std::min(len, lo + sub_sz));
        size_t j = lo;
        while (j < hi && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
            const u128 sum0 = static_cast<u128>(out_limbs[j]) + carry0;
            out_limbs[j] = static_cast<u64>(sum0);
            const u128 sum1 = static_cast<u128>(carry1) + static_cast<u64>(sum0 >> 64U);
            carry0 = static_cast<u64>(sum1);
            carry1 = carry2 + static_cast<u64>(sum1 >> 64U);
            carry2 = 0ULL;
            ++j;
        }
        const Carry128Plus out_c = sub_carries[s];
        const u128 t0 = static_cast<u128>(carry0) + out_c.c0;
        carry0 = static_cast<u64>(t0);
        const u128 t1 = static_cast<u128>(carry1) + out_c.c1 + static_cast<u64>(t0 >> 64U);
        carry1 = static_cast<u64>(t1);
        carry2 = carry2 + out_c.c2 + static_cast<u64>(t1 >> 64U);
    }
    size_t tail = std::min(out_len, len);
    while (tail < out_len && (carry0 != 0ULL || carry1 != 0ULL || carry2 != 0ULL)) {
        const u128 sum0 = static_cast<u128>(out_limbs[tail]) + carry0;
        out_limbs[tail] = static_cast<u64>(sum0);
        const u128 sum1 = static_cast<u128>(carry1) + static_cast<u64>(sum0 >> 64U);
        carry0 = static_cast<u64>(sum1);
        carry1 = carry2 + static_cast<u64>(sum1 >> 64U);
        carry2 = 0ULL;
        ++tail;
    }
}

// Reconstruct base-2^64 Garner CRT + 2-pass parallel carry from (r1, r2, r3) of length
// `coeff_len` into `out_limbs[0..out_len)`. `out_limbs` may alias `r1` for in-place mode.
inline void garner_carry_2pass_64to64(const u64* r1, const u64* r2, const u64* r3,
                                      size_t coeff_len, u64* out_limbs, size_t out_len,
                                      size_t num_threads = 1ULL) {
    if (out_len == 0ULL) {
        return;
    }
    if (coeff_len == 0ULL) {
        std::fill_n(out_limbs, out_len, 0ULL);
        return;
    }
    const size_t active_len = std::min(out_len, coeff_len);
    if (out_limbs != r1) {
        std::copy_n(r1, active_len, out_limbs);
    }
    if (active_len < out_len) {
        std::fill_n(out_limbs + active_len, out_len - active_len, 0ULL);
    }

    constexpr size_t kSubChunk = 65536ULL;
    if (num_threads <= 1ULL || active_len < kSubChunk * 2ULL) {
        Carry128Plus c{};
        garner_64to64_pass1_inplace(out_limbs, r2, r3, active_len, active_len, &c, 1ULL);
        size_t tail = active_len;
        while (tail < out_len && (c.c0 != 0ULL || c.c1 != 0ULL)) {
            out_limbs[tail++] = c.c0;
            c.c0 = c.c1;
            c.c1 = 0ULL;
        }
        return;
    }

    const size_t num_subs = (active_len + kSubChunk - 1ULL) / kSubChunk;
    std::vector<Carry128Plus> carries(num_subs);
    garner_64to64_pass1_inplace(out_limbs, r2, r3, active_len, kSubChunk, carries.data(),
                                num_threads);
    ripple_subchunk_carries_64(out_limbs, out_len, active_len, kSubChunk, carries.data());
}

// Parallel multi-modulus reduction of canonical limbs[0..n) mod mods[0..k_mods).
// Identical mathematically to Horner `reduce_limbs_mod64`.
template <size_t KMods>
inline void reduce_limbs_mod_parallel(const u64* limbs, size_t n,
                                      const std::array<u64, KMods>& mods,
                                      std::array<u64, KMods>& out_rems,
                                      size_t num_threads = 1ULL) {
    out_rems.fill(0ULL);
    if (n == 0ULL) {
        return;
    }
    constexpr size_t kChunkWords = 32768ULL;
    if (num_threads <= 1ULL || n < kChunkWords * 2ULL) {
        for (size_t m = 0ULL; m < KMods; ++m) {
            const u64 mod = mods[m];
            if (mod <= 1ULL) {
                continue;
            }
            u128 rem = 0U;
            for (size_t i = n; i > 0ULL; --i) {
                rem = ((rem << 64U) | static_cast<u128>(limbs[i - 1ULL])) % mod;
            }
            out_rems[m] = static_cast<u64>(rem);
        }
        return;
    }

    const size_t num_chunks = (n + kChunkWords - 1ULL) / kChunkWords;
    std::vector<u64> chunk_rems(num_chunks * KMods, 0ULL);
    parallel_steal(num_chunks, 1ULL, num_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            const size_t lo = c * kChunkWords;
            const size_t hi = std::min(n, lo + kChunkWords);
            for (size_t m = 0ULL; m < KMods; ++m) {
                const u64 mod = mods[m];
                if (mod <= 1ULL) {
                    continue;
                }
                u128 rem = 0U;
                for (size_t i = hi; i > lo; --i) {
                    rem = ((rem << 64U) | static_cast<u128>(limbs[i - 1ULL])) % mod;
                }
                chunk_rems[c * KMods + m] = static_cast<u64>(rem);
            }
        }
    });

    auto powmod64_fn = [](u64 base, size_t exp, u64 mod) -> u64 {
        u64 res = 1ULL;
        base %= mod;
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = static_cast<u64>((static_cast<u128>(res) * base) % mod);
            }
            base = static_cast<u64>((static_cast<u128>(base) * base) % mod);
            exp >>= 1U;
        }
        return res;
    };

    for (size_t m = 0ULL; m < KMods; ++m) {
        const u64 mod = mods[m];
        if (mod <= 1ULL) {
            continue;
        }
        const u64 word_base = static_cast<u64>((static_cast<u128>(1ULL) << 64U) % mod);
        const u64 pow_full = powmod64_fn(word_base, kChunkWords, mod);
        u64 acc = chunk_rems[(num_chunks - 1ULL) * KMods + m];
        for (size_t c = num_chunks - 1ULL; c > 0ULL; --c) {
            const size_t idx = c - 1ULL;
            acc = static_cast<u64>(
                (static_cast<u128>(acc) * pow_full + chunk_rems[idx * KMods + m]) % mod);
        }
        out_rems[m] = acc;
    }
}

} // namespace fib::common
