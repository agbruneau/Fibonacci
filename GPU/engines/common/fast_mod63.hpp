#pragma once

#include <algorithm>
#include <array>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <stdexcept>
#include <vector>

#include "parallel_pool.hpp"
#include "primes_3p64.hpp"
#include "sha256_sci61.hpp"

namespace titan::common::detail {

// Fast 64-bit Montgomery modular arithmetic for odd primes p in [2^62 - 57, 2^63).
// Eliminates hardware DIVQ and software __udivti3 completely in hot reduction loops.
struct FastMod63 {
    u64 p{0ULL};
    u64 p2{0ULL};
    u64 ninv{0ULL};  // -p^(-1) mod 2^64
    u64 r1{0ULL};    // 2^64 mod p
    u64 r2{0ULL};    // 2^128 mod p
    bool fast_limb_reduce{false};

    explicit FastMod63(u64 mod) noexcept : p(mod), p2(mod << 1U) {
        u64 inv = 1ULL;
        for (int i = 0; i < 6; ++i) {
            inv *= 2ULL - p * inv;
        }
        ninv = 0ULL - inv;
        const u128 p128 = static_cast<u128>(p);
        r1 = static_cast<u64>((static_cast<u128>(1) << 64U) % p128);
        r2 = static_cast<u64>((static_cast<u128>(r1) * static_cast<u128>(r1)) % p128);
        // Safe for p in [2^62 - 57, 2^63): 2*p2 + p = 5*p >= 2^64
        fast_limb_reduce = (p >= (1ULL << 61U)) && (p < (1ULL << 63U));
    }

    [[nodiscard]] u64 mont_mul(u64 a, u64 b) const noexcept {
        const u128 t = static_cast<u128>(a) * static_cast<u128>(b);
        const u64 m = static_cast<u64>(t) * ninv;
        const u64 u = static_cast<u64>((t + static_cast<u128>(m) * static_cast<u128>(p)) >> 64U);
        return (u >= p) ? (u - p) : u;
    }

    [[nodiscard]] u64 mul(u64 a, u64 b) const noexcept {
        return mont_mul(mont_mul(a, r2), b);
    }

    [[nodiscard]] u64 pow(u64 base, u64 exp) const noexcept {
        u64 res_m = r1;               // 1 * R mod p
        u64 b_m = mont_mul(base, r2); // base * R mod p
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res_m = mont_mul(res_m, b_m);
            }
            b_m = mont_mul(b_m, b_m);
            exp >>= 1U;
        }
        return mont_mul(res_m, 1ULL);
    }

    [[nodiscard]] u64 reduce_limb(u64 w) const noexcept {
        if (fast_limb_reduce) {
            if (w >= p2) {
                w -= p2;
            }
            if (w >= p2) {
                w -= p2;
            }
            if (w >= p) {
                w -= p;
            }
            return w;
        }
        return w % p;
    }
};

// Parallel L1-tiled Montgomery Horner multi-prime residue reduction (zero DIVQ / __udivti3).
[[nodiscard]] inline std::vector<u64> mod_limbs_multi_fast(const u64* limbs,
                                                           size_t len,
                                                           const std::vector<u64>& primes,
                                                           ThreadPool* pool) {
    const size_t k = primes.size();
    std::vector<u64> out(k, 0ULL);
    if (len == 0U || k == 0U) {
        return out;
    }
    std::vector<FastMod63> mods;
    mods.reserve(k);
    for (u64 p : primes) {
        mods.emplace_back(p);
    }

    auto eval_range = [&](size_t begin, size_t end, u64* dst_res) noexcept {
        for (size_t j = 0; j < k; ++j) {
            dst_res[j] = 0ULL;
        }
        // Process MSW -> LSW in 512-limb (4 KiB) L1-resident tiles, unrolled 4 primes at a time
        // to saturate out-of-order MULQ ILP across 4 independent accumulator chains.
        constexpr size_t TILE = 512U;
        size_t pos = end;
        while (pos > begin) {
            const size_t t_start = (pos - begin > TILE) ? (pos - TILE) : begin;
            size_t j = 0;
            for (; j + 4U <= k; j += 4U) {
                const FastMod63 fm0 = mods[j + 0U];
                const FastMod63 fm1 = mods[j + 1U];
                const FastMod63 fm2 = mods[j + 2U];
                const FastMod63 fm3 = mods[j + 3U];
                u64 a0 = dst_res[j + 0U];
                u64 a1 = dst_res[j + 1U];
                u64 a2 = dst_res[j + 2U];
                u64 a3 = dst_res[j + 3U];
                for (size_t i = pos; i > t_start; --i) {
                    const u64 w = limbs[i - 1U];
                    u64 s0 = fm0.mont_mul(a0, fm0.r2) + fm0.reduce_limb(w);
                    if (s0 >= fm0.p) {
                        s0 -= fm0.p;
                    }
                    a0 = s0;
                    u64 s1 = fm1.mont_mul(a1, fm1.r2) + fm1.reduce_limb(w);
                    if (s1 >= fm1.p) {
                        s1 -= fm1.p;
                    }
                    a1 = s1;
                    u64 s2 = fm2.mont_mul(a2, fm2.r2) + fm2.reduce_limb(w);
                    if (s2 >= fm2.p) {
                        s2 -= fm2.p;
                    }
                    a2 = s2;
                    u64 s3 = fm3.mont_mul(a3, fm3.r2) + fm3.reduce_limb(w);
                    if (s3 >= fm3.p) {
                        s3 -= fm3.p;
                    }
                    a3 = s3;
                }
                dst_res[j + 0U] = a0;
                dst_res[j + 1U] = a1;
                dst_res[j + 2U] = a2;
                dst_res[j + 3U] = a3;
            }
            for (; j < k; ++j) {
                const FastMod63 fm = mods[j];
                u64 acc = dst_res[j];
                for (size_t i = pos; i > t_start; --i) {
                    const u64 shifted = fm.mont_mul(acc, fm.r2);
                    const u64 lm = fm.reduce_limb(limbs[i - 1U]);
                    u64 s = shifted + lm;
                    if (s >= fm.p) {
                        s -= fm.p;
                    }
                    acc = s;
                }
                dst_res[j] = acc;
            }
            pos = t_start;
        }
    };

    const size_t nthreads = (pool != nullptr) ? pool->thread_count() : 1U;
    if (nthreads <= 1U || len < 32768U) {
        eval_range(0U, len, out.data());
        return out;
    }

    const size_t num_blocks = std::min<size_t>(nthreads * 8U, len / 16384U);
    if (num_blocks <= 1U) {
        eval_range(0U, len, out.data());
        return out;
    }

    std::vector<size_t> b_lo(num_blocks);
    std::vector<size_t> b_hi(num_blocks);
    for (size_t b = 0; b < num_blocks; ++b) {
        b_lo[b] = (b * len) / num_blocks;
        b_hi[b] = ((b + 1U) * len) / num_blocks;
    }
    std::vector<u64> block_res(num_blocks * k, 0ULL);
    pool->parallel_for(num_blocks, 1U, [&](size_t beg, size_t end) {
        for (size_t b = beg; b < end; ++b) {
            eval_range(b_lo[b], b_hi[b], block_res.data() + b * k);
        }
    });

    for (size_t j = 0; j < k; ++j) {
        const FastMod63 fm = mods[j];
        u64 total = 0ULL;
        for (size_t b = num_blocks; b > 0U; --b) {
            const size_t idx = b - 1U;
            const size_t blen = b_hi[idx] - b_lo[idx];
            if (blen == 0U) {
                continue;
            }
            if (total != 0ULL) {
                const u64 shift_pow = fm.pow(fm.r1, static_cast<u64>(blen));
                total = fm.mul(total, shift_pow);
            }
            total += block_res[idx * k + j];
            if (total >= fm.p) {
                total -= fm.p;
            }
        }
        out[j] = total;
    }
    return out;
}

[[nodiscard]] inline u64 mod_limbs_lsw(const u64* limbs,
                                       size_t len,
                                       u64 p,
                                       ThreadPool* pool = nullptr) noexcept {
    if (len == 0U) {
        return 0ULL;
    }
    if ((p & 1ULL) == 1ULL && p < (1ULL << 63U)) {
        const auto res = mod_limbs_multi_fast(limbs, len, {p}, pool);
        return res[0];
    }
    const u128 p128 = static_cast<u128>(p);
    const u64 pow64_mod = static_cast<u64>((static_cast<u128>(1) << 64U) % p128);
    u64 base = 1ULL;
    u64 acc = 0ULL;
    for (size_t i = 0; i < len; ++i) {
        const u64 lm = limbs[i] % p;
        acc = static_cast<u64>(
            (static_cast<u128>(acc) + static_cast<u128>(lm) * static_cast<u128>(base)) % p128);
        base = static_cast<u64>((static_cast<u128>(base) * static_cast<u128>(pow64_mod)) % p128);
    }
    return acc;
}

// Parallel RFC 6962 Merkle root computation bit-identical to MerkleTreeBuilder (24T SHA-NI).
[[nodiscard]] inline std::array<uint8_t, 32> compute_merkle_root_parallel(
    const uint8_t hdr[24],
    const u64* limbs,
    size_t num_limbs,
    u64 chunk_bytes,
    ThreadPool& pool) {
    if (!is_valid_merkle_chunk_bytes(chunk_bytes)) {
        throw std::invalid_argument("merkle_chunk_bytes must be a power of 2 in [1 MiB, 64 MiB]");
    }
    const u64 total_bytes = 24ULL + static_cast<u64>(num_limbs) * 8ULL;
    const u64 num_chunks = (total_bytes + chunk_bytes - 1ULL) / chunk_bytes;
    std::vector<std::array<uint8_t, 32>> leaves(static_cast<size_t>(num_chunks));

    const uint8_t* limb_bytes = reinterpret_cast<const uint8_t*>(limbs);
    pool.parallel_for(static_cast<size_t>(num_chunks), 1U, [&](size_t beg, size_t end) {
        for (size_t c = beg; c < end; ++c) {
            const u64 start = static_cast<u64>(c) * chunk_bytes;
            const u64 stop = std::min<u64>(total_bytes, start + chunk_bytes);
            const u64 clen = stop - start;
            Sha256 lh;
            lh.update("FIBTITAN-MERKLE-LEAF-V1");
            lh.update_u64_le(static_cast<u64>(c));
            lh.update_u64_le(clen);
            if constexpr (std::endian::native == std::endian::little) {
                if (start < 24ULL) {
                    const size_t h_take = static_cast<size_t>(std::min<u64>(24ULL - start, clen));
                    lh.update(hdr + start, h_take);
                    const u64 rem = clen - h_take;
                    if (rem > 0ULL) {
                        lh.update(limb_bytes, static_cast<size_t>(rem));
                    }
                } else {
                    lh.update(limb_bytes + (start - 24ULL), static_cast<size_t>(clen));
                }
            } else {
                uint8_t tmp[8];
                u64 pos = start;
                while (pos < stop) {
                    if (pos < 24ULL) {
                        const size_t take =
                            static_cast<size_t>(std::min<u64>(24ULL - pos, stop - pos));
                        lh.update(hdr + pos, take);
                        pos += take;
                    } else {
                        const u64 off = pos - 24ULL;
                        const size_t lidx = static_cast<size_t>(off / 8ULL);
                        const size_t boff = static_cast<size_t>(off % 8ULL);
                        const u64 val = limbs[lidx];
                        for (int b = 0; b < 8; ++b) {
                            tmp[b] = static_cast<uint8_t>((val >> static_cast<u32>(b * 8)) & 0xffULL);
                        }
                        const size_t take =
                            static_cast<size_t>(std::min<u64>(8ULL - boff, stop - pos));
                        lh.update(tmp + boff, take);
                        pos += take;
                    }
                }
            }
            leaves[c] = lh.finalize();
        }
    });

    auto hash_node = [](const std::array<uint8_t, 32>& left,
                        const std::array<uint8_t, 32>& right) noexcept {
        Sha256 h;
        h.update("FIBTITAN-MERKLE-NODE-V1");
        h.update(left.data(), 32U);
        h.update(right.data(), 32U);
        return h.finalize();
    };

    std::array<std::array<uint8_t, 32>, 64> stack{};
    u64 mask = 0ULL;
    for (size_t c = 0; c < leaves.size(); ++c) {
        std::array<uint8_t, 32> node = leaves[c];
        u32 level = 0U;
        while (((mask >> level) & 1ULL) != 0ULL) {
            node = hash_node(stack[level], node);
            mask &= ~(1ULL << level);
            ++level;
        }
        stack[level] = node;
        mask |= (1ULL << level);
    }

    bool has_acc = false;
    std::array<uint8_t, 32> acc{};
    for (u32 level = 0U; level < 64U; ++level) {
        if (((mask >> level) & 1ULL) != 0ULL) {
            if (!has_acc) {
                acc = stack[level];
                has_acc = true;
            } else {
                acc = hash_node(stack[level], acc);
            }
        }
    }
    return acc;
}

// Streaming O(chunk_bytes)-RAM RFC 6962 Merkle builder hashing >= 2 complete chunks in parallel
// via ThreadPool (24T SHA-NI), 100% bit-identical to MerkleTreeBuilder.
class StreamingParallelMerkle {
public:
    explicit StreamingParallelMerkle(u64 chunk_bytes) : chunk_bytes_(chunk_bytes) {
        if (!is_valid_merkle_chunk_bytes(chunk_bytes)) {
            throw std::invalid_argument("merkle_chunk_bytes must be a power of 2 in [1 MiB, 64 MiB]");
        }
        pending_.reserve(static_cast<size_t>(chunk_bytes_));
    }

    void update(const uint8_t* data, size_t len, ThreadPool* pool) {
        size_t pos = 0;
        bool has_pending_full = false;
        if (!pending_.empty()) {
            const size_t need = static_cast<size_t>(chunk_bytes_) - pending_.size();
            const size_t take = std::min(need, len);
            pending_.insert(pending_.end(), data, data + take);
            pos += take;
            has_pending_full = (pending_.size() == static_cast<size_t>(chunk_bytes_));
        }
        const size_t rem = len - pos;
        const size_t full_chunks = rem / static_cast<size_t>(chunk_bytes_);
        const size_t total_chunks = (has_pending_full ? 1U : 0U) + full_chunks;
        if (total_chunks >= 2U && pool != nullptr && pool->thread_count() > 1U) {
            std::vector<std::array<uint8_t, 32>> hashes(total_chunks);
            const u64 base_idx = chunk_idx_;
            const uint8_t* base_ptr = data + pos;
            pool->parallel_for(total_chunks, 1U, [&](size_t beg, size_t end) {
                for (size_t c = beg; c < end; ++c) {
                    if (has_pending_full && c == 0U) {
                        hashes[0] = hash_leaf(base_idx, pending_.data(), pending_.size());
                    } else {
                        const size_t fc = has_pending_full ? (c - 1U) : c;
                        hashes[c] = hash_leaf(base_idx + static_cast<u64>(c),
                                              base_ptr + fc * static_cast<size_t>(chunk_bytes_),
                                              static_cast<size_t>(chunk_bytes_));
                    }
                }
            });
            for (size_t c = 0; c < total_chunks; ++c) {
                push_leaf(hashes[c]);
            }
            chunk_idx_ += static_cast<u64>(total_chunks);
            if (has_pending_full) {
                pending_.clear();
            }
            pos += full_chunks * static_cast<size_t>(chunk_bytes_);
        } else {
            if (has_pending_full) {
                push_leaf(hash_leaf(chunk_idx_++, pending_.data(), pending_.size()));
                pending_.clear();
            }
            for (size_t c = 0; c < full_chunks; ++c) {
                push_leaf(hash_leaf(chunk_idx_++, data + pos, static_cast<size_t>(chunk_bytes_)));
                pos += static_cast<size_t>(chunk_bytes_);
            }
        }
        if (pos < len) {
            pending_.insert(pending_.end(), data + pos, data + len);
        }
    }

    [[nodiscard]] std::array<uint8_t, 32> finalize() {
        if (!pending_.empty()) {
            push_leaf(hash_leaf(chunk_idx_++, pending_.data(), pending_.size()));
            pending_.clear();
        }
        bool has_acc = false;
        std::array<uint8_t, 32> acc{};
        for (u32 level = 0U; level < 64U; ++level) {
            if (((mask_ >> level) & 1ULL) != 0ULL) {
                if (!has_acc) {
                    acc = stack_[level];
                    has_acc = true;
                } else {
                    acc = hash_node(stack_[level], acc);
                }
            }
        }
        return acc;
    }

private:
    static std::array<uint8_t, 32> hash_leaf(u64 idx, const uint8_t* ptr, size_t len) noexcept {
        Sha256 lh;
        lh.update("FIBTITAN-MERKLE-LEAF-V1");
        lh.update_u64_le(idx);
        lh.update_u64_le(static_cast<u64>(len));
        lh.update(ptr, len);
        return lh.finalize();
    }

    static std::array<uint8_t, 32> hash_node(const std::array<uint8_t, 32>& left,
                                             const std::array<uint8_t, 32>& right) noexcept {
        Sha256 h;
        h.update("FIBTITAN-MERKLE-NODE-V1");
        h.update(left.data(), 32U);
        h.update(right.data(), 32U);
        return h.finalize();
    }

    void push_leaf(std::array<uint8_t, 32> node) noexcept {
        u32 level = 0U;
        while (((mask_ >> level) & 1ULL) != 0ULL) {
            node = hash_node(stack_[level], node);
            mask_ &= ~(1ULL << level);
            ++level;
        }
        stack_[level] = node;
        mask_ |= (1ULL << level);
    }

    u64 chunk_bytes_{0ULL};
    u64 chunk_idx_{0ULL};
    std::vector<uint8_t> pending_;
    std::array<std::array<uint8_t, 32>, 64> stack_{};
    u64 mask_{0ULL};
};

}  // namespace titan::common::detail
