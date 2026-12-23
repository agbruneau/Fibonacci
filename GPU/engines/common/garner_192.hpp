#pragma once

#include <algorithm>
#include <atomic>
#include <cstddef>
#include <cstdint>
#include <functional>
#include <stdexcept>
#include <vector>

#include "primes_3p64.hpp"

namespace titan::common {

// CRT Garner 192-bit constants (PLAN.md §1.3).
inline constexpr u64 P1_INV_MOD_P2 = 0xfffffefffefeff01ULL;
inline constexpr u64 P1P2_INV_MOD_P3 = 0x0fedcb9a99abcde0ULL;
inline constexpr u64 P1P2_HI = 0xfffffeff00000101ULL;
inline constexpr u64 P1P2_LO = 0xfffffeff00000001ULL;

// Montgomery-encoded constants for division-free Garner reconstruction.
inline constexpr u64 P1_INV_MOD_P2_MONT = to_mont<P2, P2_NINV, P2_R2>(P1_INV_MOD_P2);
inline constexpr u64 P1_MOD_P3_MONT = to_mont<P3, P3_NINV, P3_R2>(P1 - P3);
inline constexpr u64 P1P2_INV_MOD_P3_MONT = to_mont<P3, P3_NINV, P3_R2>(P1P2_INV_MOD_P3);

// Compile-time verification of all CRT constants and 28.09-bit dynamic margin.
static_assert(static_cast<u64>((static_cast<u128>(P1) * static_cast<u128>(P1_INV_MOD_P2)) %
                               static_cast<u128>(P2)) == 1ULL,
              "P1_INV_MOD_P2 must equal P1^{-1} mod P2");
static_assert((static_cast<u128>(P1) * static_cast<u128>(P2)) ==
                  ((static_cast<u128>(P1P2_HI) << 64U) | static_cast<u128>(P1P2_LO)),
              "P1P2_HI:P1P2_LO must equal exact 128-bit product P1 * P2");
static_assert(
    static_cast<u64>(
        ((((static_cast<u128>(P1) % static_cast<u128>(P3)) *
           (static_cast<u128>(P2) % static_cast<u128>(P3))) %
          static_cast<u128>(P3)) *
         static_cast<u128>(P1P2_INV_MOD_P3)) %
        static_cast<u128>(P3)) == 1ULL,
    "P1P2_INV_MOD_P3 must equal (P1 * P2)^{-1} mod P3");
static_assert((MAX_15SMOOTH_NTT_LEN >> 36U) == 0ULL,
              "Max convolution coefficient MAX_15SMOOTH_NTT_LEN*(2^64-1)^2 < 2^164 << P1*P2*P3");

struct u192 {
    u64 lo;
    u64 mid;
    u64 hi;
};

// Division-free 192-bit CRT Garner reconstruction from standard residues
// (0 <= r1 < P1, 0 <= r2 < P2, 0 <= r3 < P3).
TITAN_HD inline constexpr u192 garner_192_fast(u64 r1, u64 r2, u64 r3) noexcept {
    // Note: P1 > P3 > P2, so r1 may exceed P2 or P3 and requires single-sub reduction.
    const u64 r1_mod_p2 = reduce_u64<P2>(r1);
    const u64 diff2 = sub_mod<P2>(r2, r1_mod_p2);
    const u64 x2 = mul_mont_c128<P2, P2_NINV>(diff2, P1_INV_MOD_P2_MONT);

    const u64 r1_mod_p3 = reduce_u64<P3>(r1);
    // x2 < P2 < P3 so x2 is already reduced modulo P3.
    const u64 p1_x2_mod_p3 = mul_mont_c128<P3, P3_NINV>(x2, P1_MOD_P3_MONT);
    const u64 t_mod_p3 = add_mod<P3>(r1_mod_p3, p1_x2_mod_p3);
    const u64 diff3 = sub_mod<P3>(r3, t_mod_p3);
    const u64 x3 = mul_mont_c128<P3, P3_NINV>(diff3, P1P2_INV_MOD_P3_MONT);

    // v12 = r1 + P1 * x2 <= P1 * P2 - 1 < 2^128.
    const u128 v12 = static_cast<u128>(r1) + static_cast<u128>(P1) * static_cast<u128>(x2);
    const u64 v12_lo = static_cast<u64>(v12);
    const u64 v12_hi = static_cast<u64>(v12 >> 64U);

    // v = v12 + (P1P2_LO + 2^64 * P1P2_HI) * x3 < P1 * P2 * P3 < 2^192.
    const u128 prod_lo = static_cast<u128>(P1P2_LO) * static_cast<u128>(x3);
    const u128 prod_hi = static_cast<u128>(P1P2_HI) * static_cast<u128>(x3);

    const u128 s0 = static_cast<u128>(v12_lo) + static_cast<u128>(static_cast<u64>(prod_lo));
    const u64 out_lo = static_cast<u64>(s0);
    const u64 c0 = static_cast<u64>(s0 >> 64U);

    const u128 s1 = static_cast<u128>(v12_hi) +
                    static_cast<u128>(static_cast<u64>(prod_lo >> 64U)) +
                    static_cast<u128>(static_cast<u64>(prod_hi)) +
                    static_cast<u128>(c0);
    const u64 out_mid = static_cast<u64>(s1);
    const u64 c1 = static_cast<u64>(s1 >> 64U);

    const u64 out_hi = static_cast<u64>(prod_hi >> 64U) + c1;
    return u192{out_lo, out_mid, out_hi};
}

// Two-pass parallel Garner 192-bit reconstruction and base-2^64 carry propagation.
// Throws std::overflow_error if any non-zero limb or outgoing carry exceeds out_cap.
inline void reconstruct_and_carry_64(
    const u64* r1,
    const u64* r2,
    const u64* r3,
    size_t n,
    u64* out,
    size_t out_cap,
    const std::function<void(size_t, const std::function<void(size_t, size_t)>&)>&
        parallel_chunks = nullptr) {
    if (n == 0) {
        std::fill(out, out + out_cap, 0ULL);
        return;
    }

    const size_t m = std::min(n, out_cap);

    // Any non-zero coefficient at index >= out_cap overflows out_cap immediately.
    if (parallel_chunks && n > m && (n - m) >= 65536U) {
        const size_t tail_len = n - m;
        const size_t num_blocks = std::min<size_t>(64U, tail_len / 16384U);
        std::atomic<bool> overflowed{false};
        parallel_chunks(num_blocks, [&](size_t first_b, size_t last_b) {
            for (size_t b = first_b; b < last_b; ++b) {
                if (overflowed.load(std::memory_order_relaxed)) {
                    return;
                }
                const size_t lo = m + (b * tail_len) / num_blocks;
                const size_t hi = m + ((b + 1U) * tail_len) / num_blocks;
                for (size_t i = lo; i < hi; ++i) {
                    if ((r1[i] | r2[i] | r3[i]) != 0ULL) {
                        overflowed.store(true, std::memory_order_relaxed);
                        return;
                    }
                }
            }
        });
        if (overflowed.load(std::memory_order_relaxed)) {
            throw std::overflow_error("garner carry overflow beyond out_cap");
        }
    } else {
        for (size_t i = m; i < n; ++i) {
            if ((r1[i] | r2[i] | r3[i]) != 0ULL) {
                throw std::overflow_error("garner carry overflow beyond out_cap");
            }
        }
    }

    if (m == 0) {
        return;
    }

    auto accumulate_block = [&](size_t b_lo, size_t b_hi, u128& out_carry,
                                bool& tail2_all_ones) {
        u128 carry = 0;
        bool all_ones = true;
        for (size_t i = b_lo; i < b_hi; ++i) {
            const u192 v = garner_192_fast(r1[i], r2[i], r3[i]);
            const u128 s0 = static_cast<u128>(v.lo) + static_cast<u128>(static_cast<u64>(carry));
            const u64 limb = static_cast<u64>(s0);
            out[i] = limb;
            if (i >= b_lo + 2 && limb != 0xffffffffffffffffULL) {
                all_ones = false;
            }
            const u128 s1 = static_cast<u128>(v.mid) + (carry >> 64U) + (s0 >> 64U);
            const u64 next_lo = static_cast<u64>(s1);
            const u64 next_hi = v.hi + static_cast<u64>(s1 >> 64U);
            carry = (static_cast<u128>(next_hi) << 64U) | static_cast<u128>(next_lo);
        }
        out_carry = carry;
        tail2_all_ones = all_ones;
    };

    u128 final_carry = 0;

    const size_t block_size = (m <= 65536) ? 512 : 4096;
    if (!parallel_chunks || m < block_size * 2) {
        bool unused_all_ones = false;
        accumulate_block(0, m, final_carry, unused_all_ones);
    } else {
        size_t num_blocks = m / block_size;
        const size_t rem = m % block_size;
        if (rem >= 4) {
            ++num_blocks;
        }

        std::vector<size_t> b_lo(num_blocks);
        std::vector<size_t> b_hi(num_blocks);
        for (size_t b = 0; b < num_blocks; ++b) {
            b_lo[b] = b * block_size;
            b_hi[b] = (b + 1 == num_blocks) ? m : ((b + 1) * block_size);
        }

        std::vector<u128> block_carry(num_blocks, 0);
        std::vector<u8> tail2_all_ones(num_blocks, 0);

        // Pass 1: independent Garner + local 128-bit carry propagation per block.
        parallel_chunks(num_blocks, [&](size_t first_b, size_t last_b) {
            for (size_t b = first_b; b < last_b; ++b) {
                bool all_ones = false;
                accumulate_block(b_lo[b], b_hi[b], block_carry[b], all_ones);
                tail2_all_ones[b] = all_ones ? 1U : 0U;
            }
        });

        // Pass 2A: exact O(num_blocks) sequential carry prefix across blocks.
        std::vector<u128> incoming(num_blocks, 0);
        u128 carry_in = 0;
        for (size_t b = 0; b < num_blocks; ++b) {
            incoming[b] = carry_in;
            if (carry_in == 0) {
                carry_in = block_carry[b];
            } else {
                const size_t lo = b_lo[b];
                const u128 s0 =
                    static_cast<u128>(out[lo]) + static_cast<u128>(static_cast<u64>(carry_in));
                const u128 s1 =
                    static_cast<u128>(out[lo + 1]) + (carry_in >> 64U) + (s0 >> 64U);
                const u64 c2 = static_cast<u64>(s1 >> 64U);
                const u128 extra = (c2 != 0ULL && tail2_all_ones[b] != 0U) ? u128(1) : u128(0);
                carry_in = block_carry[b] + extra;
            }
        }
        final_carry = carry_in;

        // Pass 2B: parallel ripple of incoming carries within each block.
        parallel_chunks(num_blocks, [&](size_t first_b, size_t last_b) {
            for (size_t b = first_b; b < last_b; ++b) {
                const u128 inc = incoming[b];
                if (inc == 0) {
                    continue;
                }
                const size_t lo = b_lo[b];
                const size_t hi = b_hi[b];
                const u128 s0 =
                    static_cast<u128>(out[lo]) + static_cast<u128>(static_cast<u64>(inc));
                out[lo] = static_cast<u64>(s0);
                const u128 s1 =
                    static_cast<u128>(out[lo + 1]) + (inc >> 64U) + (s0 >> 64U);
                out[lo + 1] = static_cast<u64>(s1);
                u64 c = static_cast<u64>(s1 >> 64U);
                for (size_t i = lo + 2; i < hi && c != 0ULL; ++i) {
                    const u128 si = static_cast<u128>(out[i]) + static_cast<u128>(c);
                    out[i] = static_cast<u64>(si);
                    c = static_cast<u64>(si >> 64U);
                }
            }
        });
    }

    // Spill final carry into remaining out[m..out_cap-1], then guard against overflow.
    size_t pos = m;
    while (pos < out_cap && final_carry != 0) {
        out[pos++] = static_cast<u64>(final_carry);
        final_carry >>= 64U;
    }
    while (pos < out_cap) {
        out[pos++] = 0ULL;
    }
    if (final_carry != 0) {
        throw std::overflow_error("garner carry overflow beyond out_cap");
    }
}

}  // namespace titan::common
