#pragma once

#include <algorithm>
#include <array>
#include <atomic>
#include <bit>
#include <cctype>
#include <chrono>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#ifdef __linux__
#include <sys/mman.h>
#endif
#include <fstream>
#include <functional>
#include <istream>
#include <limits>
#include <map>
#include <memory>
#include <ostream>
#include <set>
#include <sstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <thread>
#include <unordered_map>
#include <utility>
#include <variant>
#include <vector>

#include "checkpoint.hpp"
#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "primes_3p64.hpp"
#include "sha256_sci61.hpp"
#include "slab_file.hpp"
#include "toom_ooc.hpp"

namespace titan::common {

inline constexpr u64 MAX_SUPPORTED_INDEX = 2500000000000000000ULL;   // 2.5e18
inline constexpr u64 SMALL_FIB_THRESHOLD = 93ULL;
inline constexpr u64 MAX_DAG_ADD_DELTA = 64ULL;
inline constexpr size_t MAX_DAG_TARGETS = 100000;
inline constexpr size_t MAX_JSONL_LINE_BYTES = 4096;
inline constexpr size_t MIN_CHALLENGE_PRIMES = 16;
inline constexpr size_t MAX_CHALLENGE_PRIMES = 32;
inline constexpr u64 MIN_CHALLENGE_PRIME = 1ULL << 62U;
inline constexpr u64 MAX_CHALLENGE_PRIME_EXCL = 1ULL << 63U;

// Exact odd inverses mod 2^64 for mul_ram_toom (PLAN.md §1.3).
inline constexpr u64 INV_3_MOD_2_64 = 0xaaaaaaaaaaaaaaabULL;
inline constexpr u64 INV_45_MOD_2_64 = 0x4fa4fa4fa4fa4fa5ULL;

static_assert(static_cast<u64>(3ULL * INV_3_MOD_2_64) == 1ULL);
static_assert(static_cast<u64>(45ULL * INV_45_MOD_2_64) == 1ULL);

// Process-wide cooperative stop flag set by SIGINT/SIGTERM handlers (D-08).
inline std::atomic<bool>& worker_stop_flag() noexcept {
    static std::atomic<bool> flag{false};
    return flag;
}

using OocMulHook = std::function<void(const std::vector<u64>& a,
                                      const std::vector<u64>& b,
                                      bool is_square,
                                      std::vector<u64>& out)>;

struct TitanEvalOptions {
    u64 leaf_limbs = 3ULL << 26U;          // Default GPU 1.50 GiB, resolved by INIT (E-09)
    u64 ram_budget_bytes = 45ULL << 30U;   // Budget RAM <= 45 GiB WSL2 (E-05/E-09)
    std::string regime = "R2";             // "R2" | "R3"
    std::string engine_name = "cpu";       // "cpu" | "cuda"
    std::string format = "sci";            // "sci" | "bin" | "none"
    std::string compact_mode = "auto";     // "auto" | "off" | "sb2" | "sb3"
    int sci_precision = 7;                 // [1, 34]
    bool punch_hole = true;                // Used in M2, propagated in M1
    u64 merkle_chunk_bytes = 0;            // 0 (v1) or 2^k in [1M, 64M] (v1.1)
    std::string output_tmp_path;           // Required non-empty if format == "bin"
    std::string spill_dir;                 // Used in M2, purged D-08
    std::string checkpoint_dir;            // Reserved M2
    std::string checkpoint_policy = "auto";
    std::string resume_path;               // Reserved M2
    bool keep_checkpoints = false;         // Default false (D-08)
    int threads = 0;
    LeafMulHook leaf_mul_hook;             // CPU or CUDA
    OocMulHook ooc_mul_hook;               // Optional M2 (null => mul_ram_toom in M1)
    std::function<void(const std::string&, u64, u64, u64)> progress_cb;
    std::function<void(u64)> test_interrupt_after_checkpoint_cb;
    size_t ooc_stream_window_limbs = STREAM_WINDOW_LIMBS;
    u64 ooc_punch_granularity_bytes = 4ULL << 20U;
};

struct TitanCommittedItem {
    int item_index = 0;
    u64 n = 0;
    std::string engine;
    std::string regime;
    u64 bitlen = 0;
    u64 limbs = 0;
    std::string fibc_sha256;
    std::string boundary_sha256;
    std::vector<u64> low_limbs;
    std::vector<u64> top_limbs;
    std::string sci;
    bool parent_cassini_ok = false;
    bool step_mod_ok = false;
    u64 merkle_chunk_bytes = 0;
    std::string merkle_root_sha256;
};

enum class DagOp { SMALL, ADD_DELTA, TRIPLE, DOUBLE, DOUBLE_ADD1 };

struct TitanDagNode {
    int id = 0;
    u64 n = 0;
    DagOp op = DagOp::SMALL;
    int parent_a = -1;
    int parent_b = -1;
    u64 delta = 0;
    int ref_count = 0;
    std::vector<int> free_parents;
};

struct TitanDagPlan {
    std::vector<TitanDagNode> nodes;
    std::vector<int> target_node_ids;
};

// Move-only RAII session state ensuring immediate memory release on destruction (D-08).
class TitanSessionState {
public:
    TitanSessionState() = default;
    TitanSessionState(const TitanSessionState&) = delete;
    TitanSessionState& operator=(const TitanSessionState&) = delete;
    TitanSessionState(TitanSessionState&& other) noexcept = default;
    TitanSessionState& operator=(TitanSessionState&& other) noexcept = default;

    ~TitanSessionState() noexcept { release(); }

    void set_committed_limbs(std::vector<u64> limbs) noexcept {
        fast_limbs_.clear();
        has_fast_limbs_ = false;
        ooc_slab_.clear();
        ooc_tracker_.reset();
        bin_tmp_path_.clear();
        bin_tmp_limbs_ = 0ULL;
        has_ooc_slab_ = false;
        limbs_ = std::move(limbs);
        committed_ = true;
    }

    void set_committed_fast_limbs(HugeU64Vec limbs) {
        if (limbs.size() < HugeU64Vec::THP_THRESHOLD_LIMBS) {
            set_committed_limbs(limbs.to_vector());
            return;
        }
        limbs_.clear();
        limbs_.shrink_to_fit();
        ooc_slab_.clear();
        ooc_tracker_.reset();
        bin_tmp_path_.clear();
        bin_tmp_limbs_ = 0ULL;
        has_ooc_slab_ = false;
        fast_limbs_ = std::move(limbs);
        has_fast_limbs_ = true;
        committed_ = true;
    }

    void set_committed_ooc(SlabBigInt slab,
                           std::unique_ptr<SlabDiskTracker> tracker,
                           u64 peak_disk_bytes) noexcept {
        limbs_.clear();
        limbs_.shrink_to_fit();
        fast_limbs_.clear();
        has_fast_limbs_ = false;
        bin_tmp_path_.clear();
        bin_tmp_limbs_ = 0ULL;
        ooc_slab_ = std::move(slab);
        ooc_tracker_ = std::move(tracker);
        peak_disk_bytes_ = peak_disk_bytes;
        has_ooc_slab_ = true;
        committed_ = true;
    }

    void set_committed_bin_file(std::string path,
                                u64 num_limbs,
                                std::unique_ptr<SlabDiskTracker> tracker,
                                u64 peak_disk_bytes) noexcept {
        limbs_.clear();
        limbs_.shrink_to_fit();
        fast_limbs_.clear();
        has_fast_limbs_ = false;
        ooc_slab_.clear();
        has_ooc_slab_ = false;
        ooc_tracker_ = std::move(tracker);
        bin_tmp_path_ = std::move(path);
        bin_tmp_limbs_ = num_limbs;
        peak_disk_bytes_ = peak_disk_bytes;
        committed_ = true;
    }

    [[nodiscard]] const std::vector<u64>& committed_limbs() const noexcept { return limbs_; }
    [[nodiscard]] std::vector<u64>& mutable_limbs_for_test() noexcept { return limbs_; }
    [[nodiscard]] bool has_fast_limbs() const noexcept { return has_fast_limbs_; }
    [[nodiscard]] const HugeU64Vec& fast_limbs() const noexcept { return fast_limbs_; }
    [[nodiscard]] bool has_committed() const noexcept { return committed_; }
    [[nodiscard]] bool has_ooc_slab() const noexcept { return has_ooc_slab_; }
    [[nodiscard]] SlabBigInt& ooc_slab() noexcept { return ooc_slab_; }
    [[nodiscard]] const std::string& bin_tmp_path() const noexcept { return bin_tmp_path_; }
    [[nodiscard]] u64 bin_tmp_limbs() const noexcept { return bin_tmp_limbs_; }
    [[nodiscard]] SlabDiskTracker* ooc_tracker() const noexcept { return ooc_tracker_.get(); }
    [[nodiscard]] u64 peak_disk_bytes() const noexcept {
        if (ooc_tracker_) {
            return std::max(peak_disk_bytes_, ooc_tracker_->peak_bytes());
        }
        return peak_disk_bytes_;
    }

    [[nodiscard]] size_t live_ram_bytes() const noexcept {
        return (limbs_.size() + fast_limbs_.size()) * sizeof(u64);
    }

    void release() noexcept {
        limbs_.clear();
        limbs_.shrink_to_fit();
        fast_limbs_.clear();
        has_fast_limbs_ = false;
        ooc_slab_.clear();
        has_ooc_slab_ = false;
        bin_tmp_path_.clear();
        bin_tmp_limbs_ = 0ULL;
        if (ooc_tracker_) {
            peak_disk_bytes_ = std::max(peak_disk_bytes_, ooc_tracker_->peak_bytes());
            ooc_tracker_.reset();
        }
        committed_ = false;
    }

private:
    std::vector<u64> limbs_;
    HugeU64Vec fast_limbs_;
    SlabBigInt ooc_slab_;
    std::unique_ptr<SlabDiskTracker> ooc_tracker_;
    std::string bin_tmp_path_;
    u64 bin_tmp_limbs_{0ULL};
    u64 peak_disk_bytes_{0ULL};
    bool has_fast_limbs_{false};
    bool has_ooc_slab_{false};
    bool committed_{false};
};

namespace detail {

inline void check_not_stopped() {
    if (worker_stop_flag().load(std::memory_order_relaxed)) {
        throw std::runtime_error("worker interrupted by signal");
    }
}

inline void normalize(std::vector<u64>& v) noexcept {
    while (!v.empty() && v.back() == 0ULL) {
        v.pop_back();
    }
}

[[nodiscard]] inline u64 bitlen_of(const u64* v, size_t n) noexcept {
    if (n == 0U) {
        return 0ULL;
    }
    return 64ULL * static_cast<u64>(n - 1U) +
           static_cast<u64>(64U - static_cast<u32>(std::countl_zero(v[n - 1U])));
}

[[nodiscard]] inline u64 bitlen_of(const std::vector<u64>& v) noexcept {
    return bitlen_of(v.data(), v.size());
}

[[nodiscard]] inline int cmp_big(const std::vector<u64>& a, const std::vector<u64>& b) noexcept {
    if (a.size() != b.size()) {
        return (a.size() < b.size()) ? -1 : 1;
    }
    for (size_t i = a.size(); i > 0; --i) {
        if (a[i - 1] != b[i - 1]) {
            return (a[i - 1] < b[i - 1]) ? -1 : 1;
        }
    }
    return 0;
}

[[nodiscard]] inline std::vector<u64> add_big(const std::vector<u64>& a,
                                              const std::vector<u64>& b) {
    const size_t n = std::max(a.size(), b.size());
    std::vector<u64> out(n + 1, 0ULL);
    u128 carry = 0;
    for (size_t i = 0; i < n; ++i) {
        const u64 av = (i < a.size()) ? a[i] : 0ULL;
        const u64 bv = (i < b.size()) ? b[i] : 0ULL;
        const u128 s = static_cast<u128>(av) + static_cast<u128>(bv) + carry;
        out[i] = static_cast<u64>(s);
        carry = s >> 64U;
    }
    out[n] = static_cast<u64>(carry);
    normalize(out);
    return out;
}

[[nodiscard]] inline std::vector<u64> sub_big(const std::vector<u64>& a,
                                              const std::vector<u64>& b) {
    if (cmp_big(a, b) < 0) {
        throw std::underflow_error("unsigned big integer subtraction underflow");
    }
    std::vector<u64> out(a.size(), 0ULL);
    u64 borrow = 0ULL;
    for (size_t i = 0; i < a.size(); ++i) {
        const u64 av = a[i];
        const u64 bv = (i < b.size()) ? b[i] : 0ULL;
        const u64 t = av - bv;
        const u64 b1 = (av < bv) ? 1ULL : 0ULL;
        const u64 r = t - borrow;
        const u64 b2 = (t < borrow) ? 1ULL : 0ULL;
        out[i] = r;
        borrow = b1 + b2;
    }
    normalize(out);
    return out;
}

inline void add_u64_inplace(std::vector<u64>& a, u64 imm) {
    if (imm == 0ULL) {
        return;
    }
    u128 carry = imm;
    for (size_t i = 0; i < a.size() && carry != 0; ++i) {
        const u128 s = static_cast<u128>(a[i]) + carry;
        a[i] = static_cast<u64>(s);
        carry = s >> 64U;
    }
    if (carry != 0) {
        a.push_back(static_cast<u64>(carry));
    }
}

inline void sub_u64_inplace(std::vector<u64>& a, u64 imm) {
    if (imm == 0ULL) {
        return;
    }
    if (a.empty()) {
        throw std::underflow_error("sub_u64_inplace underflow on zero");
    }
    u64 borrow = imm;
    for (size_t i = 0; i < a.size() && borrow != 0ULL; ++i) {
        const u64 av = a[i];
        a[i] = av - borrow;
        borrow = (av < borrow) ? 1ULL : 0ULL;
    }
    if (borrow != 0ULL) {
        throw std::underflow_error("sub_u64_inplace underflow");
    }
    normalize(a);
}

[[nodiscard]] inline std::vector<u64> shl1_big(const std::vector<u64>& a) {
    if (a.empty()) {
        return {};
    }
    std::vector<u64> out(a.size() + 1, 0ULL);
    u64 carry = 0ULL;
    for (size_t i = 0; i < a.size(); ++i) {
        out[i] = (a[i] << 1U) | carry;
        carry = a[i] >> 63U;
    }
    out[a.size()] = carry;
    normalize(out);
    return out;
}

[[nodiscard]] inline std::vector<u64> mul_u64_big(const std::vector<u64>& a, u64 k) {
    if (a.empty() || k == 0ULL) {
        return {};
    }
    std::vector<u64> out(a.size() + 1, 0ULL);
    u128 carry = 0;
    for (size_t i = 0; i < a.size(); ++i) {
        const u128 p = static_cast<u128>(a[i]) * static_cast<u128>(k) + carry;
        out[i] = static_cast<u64>(p);
        carry = p >> 64U;
    }
    out[a.size()] = static_cast<u64>(carry);
    normalize(out);
    return out;
}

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
                // Big-endian fallback path
                uint8_t tmp[8];
                u64 pos = start;
                while (pos < stop) {
                    if (pos < 24ULL) {
                        const size_t take = static_cast<size_t>(std::min<u64>(24ULL - pos, stop - pos));
                        lh.update(hdr + pos, take);
                        pos += take;
                    } else {
                        const u64 off = pos - 24ULL;
                        const size_t lidx = static_cast<size_t>(off / 8ULL);
                        const size_t boff = static_cast<size_t>(off % 8ULL);
                        ckpt_detail::put_u64_le(tmp, limbs[lidx]);
                        const size_t take = static_cast<size_t>(std::min<u64>(8ULL - boff, stop - pos));
                        lh.update(tmp + boff, take);
                        pos += take;
                    }
                }
            }
            leaves[c] = lh.finalize();
        }
    });

    // Fold leaves with exact RFC 6962 right-promotion stack (immune to CVE-2012-2459)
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

// Parallel 2-pass big integer addition into THP-backed HugeU64Vec (uninit parallel first-touch).
[[nodiscard]] inline HugeU64Vec add_big_par_huge(const u64* a,
                                                 size_t na,
                                                 const u64* b,
                                                 size_t nb_len,
                                                 ThreadPool& pool) {
    const size_t n = std::max(na, nb_len);
    if (n == 0U) {
        return {};
    }
    HugeU64Vec out = HugeU64Vec::alloc_uninit(n + 1U);
    if (n < 65536U || pool.thread_count() <= 1U) {
        u128 carry = 0;
        for (size_t i = 0; i < n; ++i) {
            const u64 av = (i < na) ? a[i] : 0ULL;
            const u64 bv = (i < nb_len) ? b[i] : 0ULL;
            const u128 s = static_cast<u128>(av) + static_cast<u128>(bv) + carry;
            out[i] = static_cast<u64>(s);
            carry = s >> 64U;
        }
        out[n] = static_cast<u64>(carry);
        out.normalize();
        return out;
    }
    const size_t nb = std::min<size_t>(pool.thread_count(), n / 32768U);
    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<u64> bcarry(nb, 0ULL);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = (blk * n) / nb;
        bhi[blk] = ((blk + 1U) * n) / nb;
    }
    pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            u128 c = 0;
            for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                const u64 av = (i < na) ? a[i] : 0ULL;
                const u64 bv = (i < nb_len) ? b[i] : 0ULL;
                const u128 s = static_cast<u128>(av) + static_cast<u128>(bv) + c;
                out[i] = static_cast<u64>(s);
                c = s >> 64U;
            }
            bcarry[blk] = static_cast<u64>(c);
        }
    });
    u64 incoming = bcarry[0];
    for (size_t blk = 1U; blk < nb; ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && incoming != 0ULL) {
            const u64 v = out[i] + incoming;
            incoming = (v < out[i]) ? 1ULL : 0ULL;
            out[i] = v;
            ++i;
        }
        incoming += bcarry[blk];
    }
    out[n] = incoming;
    out.normalize();
    return out;
}

[[nodiscard]] inline std::vector<u64> add_big_par(const std::vector<u64>& a,
                                                  const std::vector<u64>& b,
                                                  ThreadPool& pool) {
    return add_big_par_huge(a.data(), a.size(), b.data(), b.size(), pool).to_vector();
}

// Parallel 2-pass fused linear combination: out = 2*b - 3*a + delta (Takahashi V3) or 2*fk1 - fk (Lucas).
[[nodiscard]] inline HugeU64Vec linear_comb_nonneg_par_huge(const u64* x,
                                                            size_t nx,
                                                            i64 cx,
                                                            const u64* y,
                                                            size_t ny,
                                                            i64 cy,
                                                            i64 delta,
                                                            ThreadPool& pool) {
    const size_t n = std::max(nx, ny);
    HugeU64Vec out = HugeU64Vec::alloc_uninit(n + 1U);
    const size_t nb = (n >= 65536U && pool.thread_count() > 1U)
                          ? std::min<size_t>(pool.thread_count(), n / 32768U)
                          : 1U;
    if (nb == 1U) {
        __int128 carry = delta;
        for (size_t i = 0; i < n; ++i) {
            const u64 xv = (i < nx) ? x[i] : 0ULL;
            const u64 yv = (i < ny) ? y[i] : 0ULL;
            const __int128 s = static_cast<__int128>(cx) * static_cast<__int128>(xv) +
                               static_cast<__int128>(cy) * static_cast<__int128>(yv) + carry;
            out[i] = static_cast<u64>(s);
            carry = s >> 64;
        }
        if (carry < 0) {
            throw std::underflow_error("linear_comb_nonneg_par underflow");
        }
        out[n] = static_cast<u64>(carry);
        out.normalize();
        return out;
    }

    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<__int128> bcarry(nb, 0);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = (blk * n) / nb;
        bhi[blk] = ((blk + 1U) * n) / nb;
    }
    pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            __int128 c = (blk == 0U) ? delta : 0;
            for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                const u64 xv = (i < nx) ? x[i] : 0ULL;
                const u64 yv = (i < ny) ? y[i] : 0ULL;
                const __int128 s = static_cast<__int128>(cx) * static_cast<__int128>(xv) +
                                   static_cast<__int128>(cy) * static_cast<__int128>(yv) + c;
                out[i] = static_cast<u64>(s);
                c = s >> 64;
            }
            bcarry[blk] = c;
        }
    });
    __int128 incoming = bcarry[0];
    for (size_t blk = 1U; blk < nb; ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && incoming != 0) {
            const __int128 s = static_cast<__int128>(out[i]) + incoming;
            out[i] = static_cast<u64>(s);
            incoming = s >> 64;
            ++i;
        }
        incoming += bcarry[blk];
    }
    if (incoming < 0) {
        throw std::underflow_error("linear_comb_nonneg_par underflow");
    }
    out[n] = static_cast<u64>(incoming);
    out.normalize();
    return out;
}

[[nodiscard]] inline std::vector<u64> linear_comb_nonneg_par(const std::vector<u64>& x,
                                                             i64 cx,
                                                             const std::vector<u64>& y,
                                                             i64 cy,
                                                             i64 delta,
                                                             ThreadPool& pool) {
    return linear_comb_nonneg_par_huge(x.data(), x.size(), cx, y.data(), y.size(), cy, delta, pool)
        .to_vector();
}

// Parallel 2-pass in-place non-negative linear combination: x = cx*x + cy*y + delta
// Used for Takahashi V3 F(2m) = 2*b - 3*a +/- 2 (where F(2m) <= b always), saving 10.1 GiB RAM on F(125B).
inline void linear_comb_inplace_huge(HugeU64Vec& x,
                                     i64 cx,
                                     const u64* y,
                                     size_t ny,
                                     i64 cy,
                                     i64 delta,
                                     ThreadPool& pool) {
    const size_t n = std::max(x.size(), ny);
    if (x.size() < n) {
        x.resize_zero(n);
    }
    const size_t nb = (n >= 65536U && pool.thread_count() > 1U)
                          ? std::min<size_t>(pool.thread_count(), n / 32768U)
                          : 1U;
    if (nb == 1U) {
        __int128 carry = delta;
        for (size_t i = 0; i < n; ++i) {
            const u64 xv = x[i];
            const u64 yv = (i < ny) ? y[i] : 0ULL;
            const __int128 s = static_cast<__int128>(cx) * static_cast<__int128>(xv) +
                               static_cast<__int128>(cy) * static_cast<__int128>(yv) + carry;
            x[i] = static_cast<u64>(s);
            carry = s >> 64;
        }
        if (carry < 0) {
            throw std::underflow_error("linear_comb_inplace_huge underflow");
        }
        if (carry > 0) {
            x.push_back_carry(static_cast<u64>(carry));
        }
        x.normalize();
        return;
    }

    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<__int128> bcarry(nb, 0);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = (blk * n) / nb;
        bhi[blk] = ((blk + 1U) * n) / nb;
    }
    pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            __int128 c = (blk == 0U) ? delta : 0;
            for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                const u64 xv = x[i];
                const u64 yv = (i < ny) ? y[i] : 0ULL;
                const __int128 s = static_cast<__int128>(cx) * static_cast<__int128>(xv) +
                                   static_cast<__int128>(cy) * static_cast<__int128>(yv) + c;
                x[i] = static_cast<u64>(s);
                c = s >> 64;
            }
            bcarry[blk] = c;
        }
    });
    __int128 incoming = bcarry[0];
    for (size_t blk = 1U; blk < nb; ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && incoming != 0) {
            const __int128 s = static_cast<__int128>(x[i]) + incoming;
            x[i] = static_cast<u64>(s);
            incoming = s >> 64;
            ++i;
        }
        incoming += bcarry[blk];
    }
    if (incoming < 0) {
        throw std::underflow_error("linear_comb_inplace_huge underflow");
    }
    if (incoming > 0) {
        x.push_back_carry(static_cast<u64>(incoming));
    }
    x.normalize();
}

inline void add_u64_huge_inplace(HugeU64Vec& a, u64 imm) {
    if (imm == 0ULL) {
        return;
    }
    u128 carry = imm;
    for (size_t i = 0; i < a.size() && carry != 0; ++i) {
        const u128 s = static_cast<u128>(a[i]) + carry;
        a[i] = static_cast<u64>(s);
        carry = s >> 64U;
    }
    if (carry != 0) {
        a.push_back_carry(static_cast<u64>(carry));
    }
}

inline void sub_u64_huge_inplace(HugeU64Vec& a, u64 imm) {
    if (imm == 0ULL) {
        return;
    }
    if (a.empty()) {
        throw std::underflow_error("sub_u64_huge_inplace underflow on zero");
    }
    u64 borrow = imm;
    for (size_t i = 0; i < a.size() && borrow != 0ULL; ++i) {
        const u64 av = a[i];
        a[i] = av - borrow;
        borrow = (av < borrow) ? 1ULL : 0ULL;
    }
    if (borrow != 0ULL) {
        throw std::underflow_error("sub_u64_huge_inplace underflow");
    }
    a.normalize();
}

// Parallel 2-pass Toom homogeneous point evaluation directly into a raw u64 buffer (zero extra copies).
inline void eval_ram_toom_point_par(const u64* x,
                                    size_t nx,
                                    int k,
                                    size_t B,
                                    ToomPoint pt,
                                    u64* dst,
                                    size_t& out_len,
                                    int& out_sign,
                                    ThreadPool& pool) {
    std::array<int, 4> nz_j{};
    std::array<i64, 4> nz_w{};
    int nz_cnt = 0;
    for (int j = 0; j < k; ++j) {
        i64 pp = 1;
        for (int e = 0; e < j; ++e) {
            pp *= pt.p;
        }
        i64 qp = 1;
        for (int e = 0; e < (k - 1 - j); ++e) {
            qp *= pt.q;
        }
        const i64 w = pp * qp;
        if (w != 0) {
            nz_j[static_cast<size_t>(nz_cnt)] = j;
            nz_w[static_cast<size_t>(nz_cnt)] = w;
            ++nz_cnt;
        }
    }

    const size_t eval_len = B + 1U;
    const size_t nb = (eval_len >= 65536U && pool.thread_count() > 1U)
                          ? std::min<size_t>(pool.thread_count(), eval_len / 32768U)
                          : 1U;

    auto eval_slice = [&](size_t lo, size_t hi) noexcept -> __int128 {
        __int128 c = 0;
        for (size_t i = lo; i < hi; ++i) {
            __int128 s = c;
            if (i < B) {
                for (int t = 0; t < nz_cnt; ++t) {
                    const size_t idx = static_cast<size_t>(nz_j[static_cast<size_t>(t)]) * B + i;
                    if (idx < nx) {
                        s += static_cast<__int128>(nz_w[static_cast<size_t>(t)]) *
                             static_cast<__int128>(x[idx]);
                    }
                }
            }
            dst[i] = static_cast<u64>(s);
            c = s >> 64;
        }
        return c;
    };

    if (nb == 1U) {
        (void)eval_slice(0U, eval_len);
    } else {
        std::vector<size_t> blo(nb);
        std::vector<size_t> bhi(nb);
        std::vector<__int128> bcarry(nb, 0);
        for (size_t blk = 0; blk < nb; ++blk) {
            blo[blk] = (blk * eval_len) / nb;
            bhi[blk] = ((blk + 1U) * eval_len) / nb;
        }
        pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
            for (size_t blk = beg; blk < end; ++blk) {
                bcarry[blk] = eval_slice(blo[blk], bhi[blk]);
            }
        });
        __int128 incoming = bcarry[0];
        for (size_t blk = 1U; blk < nb; ++blk) {
            size_t i = blo[blk];
            const size_t hi = bhi[blk];
            while (i < hi && incoming != 0) {
                const __int128 s = static_cast<__int128>(dst[i]) + incoming;
                dst[i] = static_cast<u64>(s);
                incoming = s >> 64;
                ++i;
            }
            incoming += bcarry[blk];
        }
    }

    if ((dst[B] >> 63U) != 0ULL) {
        out_sign = -1;
        if (nb == 1U) {
            u64 c = 1ULL;
            for (size_t i = 0; i < eval_len; ++i) {
                const u64 inv = ~dst[i];
                const u64 s = inv + c;
                c = (s < inv) ? 1ULL : 0ULL;
                dst[i] = s;
            }
        } else {
            std::vector<size_t> blo(nb);
            std::vector<size_t> bhi(nb);
            std::vector<u64> bcarry(nb, 0ULL);
            for (size_t blk = 0; blk < nb; ++blk) {
                blo[blk] = (blk * eval_len) / nb;
                bhi[blk] = ((blk + 1U) * eval_len) / nb;
            }
            pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t blk = beg; blk < end; ++blk) {
                    u64 c = (blk == 0U) ? 1ULL : 0ULL;
                    for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                        const u64 inv = ~dst[i];
                        const u64 s = inv + c;
                        c = (s < inv) ? 1ULL : 0ULL;
                        dst[i] = s;
                    }
                    bcarry[blk] = c;
                }
            });
            u64 incoming = bcarry[0];
            for (size_t blk = 1U; blk < nb; ++blk) {
                size_t i = blo[blk];
                const size_t hi = bhi[blk];
                while (i < hi && incoming != 0ULL) {
                    const u64 s = dst[i] + incoming;
                    incoming = (s < dst[i]) ? 1ULL : 0ULL;
                    dst[i] = s;
                    ++i;
                }
                incoming += bcarry[blk];
            }
        }
    } else {
        out_sign = 1;
    }

    size_t len = eval_len;
    while (len > 0U && dst[len - 1U] == 0ULL) {
        --len;
    }
    out_len = len;
    if (len == 0U) {
        out_sign = 1;
    }
}

// Parallel 2-pass branch-free sub-interval two's-complement accumulation for one point product vi.
inline void accumulate_toom_point_par(u64* acc,
                                      size_t n_acc,
                                      size_t B,
                                      int m,
                                      const std::array<i64, 7>& coeffs,
                                      const u64* vi,
                                      size_t vi_len,
                                      ThreadPool& pool) {
    if (vi_len == 0U || n_acc == 0U) {
        return;
    }
    struct Term {
        size_t base;
        size_t stop;
        i64 coeff;
    };
    std::array<Term, 7> terms{};
    int n_terms = 0;
    size_t active_lo = n_acc;
    for (int j = 0; j < m; ++j) {
        const i64 cj = coeffs[static_cast<size_t>(j)];
        if (cj == 0) {
            continue;
        }
        const size_t base = static_cast<size_t>(j) * B;
        if (base >= n_acc) {
            continue;
        }
        const size_t stop = std::min(n_acc, base + vi_len);
        terms[static_cast<size_t>(n_terms++)] = Term{base, stop, cj};
        if (base < active_lo) {
            active_lo = base;
        }
    }
    if (n_terms == 0 || active_lo >= n_acc) {
        return;
    }

    std::array<size_t, 16> raw_pts{};
    size_t n_pts = 0;
    raw_pts[n_pts++] = active_lo;
    raw_pts[n_pts++] = n_acc;
    for (int t = 0; t < n_terms; ++t) {
        raw_pts[n_pts++] = terms[static_cast<size_t>(t)].base;
        raw_pts[n_pts++] = terms[static_cast<size_t>(t)].stop;
    }
    std::sort(raw_pts.begin(), raw_pts.begin() + static_cast<std::ptrdiff_t>(n_pts));
    n_pts = static_cast<size_t>(
        std::unique(raw_pts.begin(), raw_pts.begin() + static_cast<std::ptrdiff_t>(n_pts)) -
        raw_pts.begin());

    auto accum_slice = [&](size_t lo, size_t hi) noexcept -> __int128 {
        __int128 c = 0;
        for (size_t p = 0; p + 1U < n_pts; ++p) {
            const size_t s0 = std::max(lo, raw_pts[p]);
            const size_t s1 = std::min(hi, raw_pts[p + 1U]);
            if (s0 >= s1) {
                continue;
            }
            const u64* ptrs[7];
            i64 cs[7];
            int nt = 0;
            for (int t = 0; t < n_terms; ++t) {
                if (s0 >= terms[static_cast<size_t>(t)].base &&
                    s0 < terms[static_cast<size_t>(t)].stop) {
                    ptrs[nt] = vi + (s0 - terms[static_cast<size_t>(t)].base);
                    cs[nt] = terms[static_cast<size_t>(t)].coeff;
                    ++nt;
                }
            }
            const size_t len = s1 - s0;
            u64* dst = acc + s0;
            if (nt == 0) {
                for (size_t k = 0; k < len && c != 0; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) + c;
                    dst[k] = static_cast<u64>(s);
                    c = s >> 64;
                }
            } else if (nt == 1) {
                const u64* p0 = ptrs[0];
                const __int128 c0 = static_cast<__int128>(cs[0]);
                for (size_t k = 0; k < len; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) +
                                       c0 * static_cast<__int128>(p0[k]) + c;
                    dst[k] = static_cast<u64>(s);
                    c = s >> 64;
                }
            } else if (nt == 2) {
                const u64* p0 = ptrs[0];
                const u64* p1 = ptrs[1];
                const __int128 c0 = static_cast<__int128>(cs[0]);
                const __int128 c1 = static_cast<__int128>(cs[1]);
                for (size_t k = 0; k < len; ++k) {
                    const __int128 s = static_cast<__int128>(dst[k]) +
                                       c0 * static_cast<__int128>(p0[k]) +
                                       c1 * static_cast<__int128>(p1[k]) + c;
                    dst[k] = static_cast<u64>(s);
                    c = s >> 64;
                }
            } else {
                for (size_t k = 0; k < len; ++k) {
                    __int128 s = static_cast<__int128>(dst[k]) + c;
                    for (int t = 0; t < nt; ++t) {
                        s += static_cast<__int128>(cs[t]) * static_cast<__int128>(ptrs[t][k]);
                    }
                    dst[k] = static_cast<u64>(s);
                    c = s >> 64;
                }
            }
        }
        return c;
    };

    const size_t active_span = n_acc - active_lo;
    const size_t nb = (active_span >= 65536U && pool.thread_count() > 1U)
                          ? std::min<size_t>(pool.thread_count(), active_span / 32768U)
                          : 1U;
    if (nb == 1U) {
        (void)accum_slice(active_lo, n_acc);
        return;
    }

    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<__int128> bcarry(nb, 0);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = active_lo + (blk * active_span) / nb;
        bhi[blk] = active_lo + ((blk + 1U) * active_span) / nb;
    }
    pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            bcarry[blk] = accum_slice(blo[blk], bhi[blk]);
        }
    });
    __int128 incoming = bcarry[0];
    for (size_t blk = 1U; blk < nb; ++blk) {
        size_t i = blo[blk];
        const size_t hi = bhi[blk];
        while (i < hi && incoming != 0) {
            const __int128 s = static_cast<__int128>(acc[i]) + incoming;
            acc[i] = static_cast<u64>(s);
            incoming = s >> 64;
            ++i;
        }
        incoming += bcarry[blk];
    }
}

inline void shr_exact_small_par(HugeU64Vec& v, u32 shift, ThreadPool& pool) {
    if (shift == 0U || v.empty()) {
        return;
    }
    const u64 mask = (1ULL << shift) - 1ULL;
    if ((v[0] & mask) != 0ULL) {
        throw std::runtime_error("exact power-of-2 division remainder non-zero");
    }
    const size_t n = v.size();
    const u32 lshift = 64U - shift;
    if (n < 65536U || pool.thread_count() <= 1U) {
        for (size_t i = 0; i + 1U < n; ++i) {
            v[i] = (v[i] >> shift) | (v[i + 1U] << lshift);
        }
        v.back() >>= shift;
        v.normalize();
        return;
    }
    const size_t nb = std::min<size_t>(pool.thread_count(), n / 32768U);
    std::vector<size_t> blo(nb);
    std::vector<size_t> bhi(nb);
    std::vector<u64> guard_next(nb, 0ULL);
    for (size_t blk = 0; blk < nb; ++blk) {
        blo[blk] = (blk * n) / nb;
        bhi[blk] = ((blk + 1U) * n) / nb;
        guard_next[blk] = (bhi[blk] < n) ? v[bhi[blk]] : 0ULL;
    }
    pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
        for (size_t blk = beg; blk < end; ++blk) {
            const size_t lo = blo[blk];
            const size_t hi = bhi[blk];
            for (size_t i = lo; i + 1U < hi; ++i) {
                v[i] = (v[i] >> shift) | (v[i + 1U] << lshift);
            }
            if (hi > lo) {
                v[hi - 1U] = (v[hi - 1U] >> shift) | (guard_next[blk] << lshift);
            }
        }
    });
    v.normalize();
}

// Parallel 24T 2-pass exact division by D_odd in {3, 45} delegating to ooc_detail::div_exact_odd_chunk_par.
template <u64 D_odd, u64 D_odd_inv>
inline void div_exact_odd_mag_par(HugeU64Vec& v, ThreadPool& pool) {
    if (v.empty()) {
        return;
    }
    const u64 rem_borrow =
        ooc_detail::div_exact_odd_chunk_par<D_odd, D_odd_inv>(v.data(), v.size(), 0ULL, &pool);
    if (rem_borrow != 0ULL) {
        throw std::runtime_error("div_exact_odd_mag_par non-zero borrow (exact division failed)");
    }
    v.normalize();
}

[[nodiscard]] inline HugeU64Vec mul_big_huge(const u64* a,
                                             size_t na,
                                             const u64* b,
                                             size_t nb,
                                             bool is_square,
                                             const TitanEvalOptions& opts,
                                             ThreadPool& pool);

// Parallel 24T 100%-RAM Karatsuba-2 / Toom-3 (D3=6) / Toom-4 (D4=360) decomposition in two's
// complement with THP HugeU64Vec buffers, zero-copy 0/inf slices, and 24T odd division.
[[nodiscard]] inline HugeU64Vec mul_ram_toom_huge(const u64* a,
                                                  size_t na,
                                                  const u64* b,
                                                  size_t nb,
                                                  bool is_square,
                                                  const TitanEvalOptions& opts,
                                                  ThreadPool& pool) {
    check_not_stopped();
    const size_t n_max = std::max(na, nb);
    const size_t leaf = static_cast<size_t>(std::max<u64>(opts.leaf_limbs, 32ULL));
    const size_t chunk_cap = (leaf > 4U) ? (leaf - 2U) : leaf;
    const size_t ratio = (n_max + chunk_cap - 1U) / chunk_cap;

    const int k = (ratio <= 2U || n_max < 6U) ? 2 : ((ratio <= 3U) ? 3 : 4);
    const ToomSpec& spec = toom_spec(k);
    const size_t B = (n_max + static_cast<size_t>(k) - 1U) / static_cast<size_t>(k);
    const int m = spec.m;

    const bool direct_leaf = (B + 1U <= leaf);
    HugeU64Vec ea_buf = HugeU64Vec::alloc_uninit(B + 1U);
    HugeU64Vec eb_buf;
    HugeU64Vec vi_buf;
    if (!is_square) {
        eb_buf = HugeU64Vec::alloc_uninit(B + 1U);
    }
    if (direct_leaf) {
        vi_buf = HugeU64Vec::alloc_uninit(2U * (B + 1U));
        if (opts.leaf_mul_hook) {
            vi_buf.prefault_thp_par(pool);
        }
    }

    HugeU64Vec acc = HugeU64Vec::alloc_zero_par(2U * static_cast<size_t>(k) * B + 1U, pool);

    auto eval_or_slice = [&](const u64* src, size_t nsrc, ToomPoint pt, u64* scratch,
                             const u64*& out_ptr, size_t& out_len, int& out_sign) {
        if (pt.p == 0 && pt.q == 1) {
            out_ptr = src;
            size_t len = std::min(nsrc, B);
            while (len > 0U && src[len - 1U] == 0ULL) {
                --len;
            }
            out_len = len;
            out_sign = 1;
            return;
        }
        if (pt.p == 1 && pt.q == 0) {
            const size_t off = static_cast<size_t>(k - 1) * B;
            if (nsrc <= off) {
                out_ptr = src;
                out_len = 0U;
                out_sign = 1;
                return;
            }
            out_ptr = src + off;
            size_t len = nsrc - off;
            while (len > 0U && out_ptr[len - 1U] == 0ULL) {
                --len;
            }
            out_len = len;
            out_sign = 1;
            return;
        }
        eval_ram_toom_point_par(src, nsrc, k, B, pt, scratch, out_len, out_sign, pool);
        out_ptr = scratch;
    };

    for (int i = 0; i < m; ++i) {
        check_not_stopped();
        const ToomPoint pt = spec.pts[static_cast<size_t>(i)];
        const u64* ea_ptr = nullptr;
        size_t ea_len = 0U;
        int ea_sign = 1;
        eval_or_slice(a, na, pt, ea_buf.data(), ea_ptr, ea_len, ea_sign);
        if (ea_len == 0U) {
            continue;
        }

        const u64* eb_ptr = ea_ptr;
        size_t eb_len = ea_len;
        int eb_sign = ea_sign;
        if (!is_square) {
            eval_or_slice(b, nb, pt, eb_buf.data(), eb_ptr, eb_len, eb_sign);
            if (eb_len == 0U) {
                continue;
            }
        }

        const i64 vi_sign = static_cast<i64>(ea_sign * eb_sign);
        std::array<i64, 7> coeffs{};
        for (int j = 0; j < m; ++j) {
            coeffs[static_cast<size_t>(j)] =
                vi_sign * spec.M[static_cast<size_t>(j)][static_cast<size_t>(i)];
        }

        if (direct_leaf) {
            const size_t vcap = ea_len + eb_len;
            if (opts.leaf_mul_hook) {
                opts.leaf_mul_hook(ea_ptr, ea_len, eb_ptr, eb_len, vi_buf.data(), vcap, is_square);
            } else {
                mul_15smooth_64(ea_ptr, ea_len, eb_ptr, eb_len, vi_buf.data(), vcap, is_square,
                                pool);
            }
            size_t vlen = vcap;
            while (vlen > 0U && vi_buf[vlen - 1U] == 0ULL) {
                --vlen;
            }
            accumulate_toom_point_par(acc.data(), acc.size(), B, m, coeffs, vi_buf.data(), vlen,
                                      pool);
        } else {
            const HugeU64Vec vi_vec =
                mul_big_huge(ea_ptr, ea_len, eb_ptr, eb_len, is_square, opts, pool);
            accumulate_toom_point_par(acc.data(), acc.size(), B, m, coeffs, vi_vec.data(),
                                      vi_vec.size(), pool);
        }
    }

    if ((acc.back() >> 63U) != 0ULL) {
        throw std::runtime_error("mul_ram_toom two's-complement sign negative (E-22)");
    }
    shr_exact_small_par(acc, spec.shift_bits, pool);
    if (k == 3) {
        div_exact_odd_mag_par<3ULL, INV_3_MOD_2_64>(acc, pool);
    } else if (k == 4) {
        div_exact_odd_mag_par<45ULL, INV_45_MOD_2_64>(acc, pool);
    } else {
        acc.normalize();
    }
    return acc;
}

[[nodiscard]] inline std::vector<u64> mul_ram_toom(const std::vector<u64>& a,
                                                   const std::vector<u64>& b,
                                                   bool is_square,
                                                   const TitanEvalOptions& opts,
                                                   ThreadPool& pool) {
    return mul_ram_toom_huge(a.data(), a.size(), b.data(), b.size(), is_square, opts, pool)
        .to_vector();
}

[[nodiscard]] inline HugeU64Vec mul_big_huge(const u64* a,
                                             size_t na,
                                             const u64* b,
                                             size_t nb,
                                             bool is_square,
                                             const TitanEvalOptions& opts,
                                             ThreadPool& pool) {
    if (na == 0U || nb == 0U) {
        return {};
    }
    const size_t n_max = std::max(na, nb);
    const u64 leaf_limit = (opts.leaf_limbs > 0ULL) ? opts.leaf_limbs : (3ULL << 26U);
    if (static_cast<u64>(n_max) <= leaf_limit) {
        HugeU64Vec out = HugeU64Vec::alloc_uninit(na + nb);
        if (opts.leaf_mul_hook) {
            out.prefault_thp_par(pool);
            opts.leaf_mul_hook(a, na, b, nb, out.data(), out.size(), is_square);
        } else {
            mul_15smooth_64(a, na, b, nb, out.data(), out.size(), is_square, pool);
        }
        out.normalize();
        return out;
    }
    if (opts.ooc_mul_hook) {
        std::vector<u64> av(a, a + na);
        std::vector<u64> bv(b, b + nb);
        std::vector<u64> out;
        opts.ooc_mul_hook(av, bv, is_square, out);
        normalize(out);
        return HugeU64Vec::from_vector(out);
    }
    return mul_ram_toom_huge(a, na, b, nb, is_square, opts, pool);
}

[[nodiscard]] inline std::vector<u64> mul_big(const std::vector<u64>& a,
                                              const std::vector<u64>& b,
                                              bool is_square,
                                              const TitanEvalOptions& opts,
                                              ThreadPool& pool) {
    return mul_big_huge(a.data(), a.size(), b.data(), b.size(), is_square, opts, pool).to_vector();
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

[[nodiscard]] inline u64 fib_small_u64(u64 n) noexcept {
    if (n == 0ULL) {
        return 0ULL;
    }
    u64 a = 0ULL;
    u64 b = 1ULL;
    for (u64 i = 1ULL; i < n; ++i) {
        const u64 c = a + b;
        a = b;
        b = c;
    }
    return b;
}

[[nodiscard]] inline std::pair<std::vector<u64>, std::vector<u64>> fib_pair_small(u64 n) {
    if (n == 0ULL) {
        return {{}, {1ULL}};
    }
    if (n < 93ULL) {
        const u64 fn = fib_small_u64(n);
        const u64 fn1 = fib_small_u64(n + 1ULL);
        return {{fn}, {fn1}};
    }
    // n == 93: F(93) fits in u64, F(94) = F(93) + F(92) needs 2 limbs.
    const u64 f92 = fib_small_u64(92ULL);
    const u64 f93 = fib_small_u64(93ULL);
    const u128 f94 = static_cast<u128>(f92) + static_cast<u128>(f93);
    std::vector<u64> v94 = {static_cast<u64>(f94), static_cast<u64>(f94 >> 64U)};
    normalize(v94);
    return {{f93}, std::move(v94)};
}

// Takahashi-GMP 2-squares V3 doubling step on (F(m), F(m+1)) -> (F(2m), F(2m+1)).
// Unsigned underflow-free for every m >= 1; in-place 2*b - 3*a +/- 2 saves 10.1 GiB peak RAM on F(125B).
inline void takahashi_v3_double_pair_huge(u64 m,
                                          const u64* fm,
                                          size_t nfm,
                                          const u64* fm1,
                                          size_t nfm1,
                                          HugeU64Vec& out_f2m,
                                          HugeU64Vec& out_f2m1,
                                          const TitanEvalOptions& opts,
                                          ThreadPool& pool) {
    check_not_stopped();
    HugeU64Vec a = mul_big_huge(fm, nfm, fm, nfm, true, opts, pool);
    HugeU64Vec b = mul_big_huge(fm1, nfm1, fm1, nfm1, true, opts, pool);
    out_f2m1 = add_big_par_huge(b.data(), b.size(), a.data(), a.size(), pool);
    const i64 delta = ((m & 1ULL) != 0ULL) ? 2LL : -2LL;
    linear_comb_inplace_huge(b, 2LL, a.data(), a.size(), -3LL, delta, pool);
    a.clear();
    out_f2m = std::move(b);
}

// Consuming variant freeing fm right after a=fm^2 and fm1 right after b=fm1^2 (peak RAM = 3.0 * out).
inline void takahashi_v3_double_pair_huge_consume(u64 m,
                                                  HugeU64Vec&& fm,
                                                  HugeU64Vec&& fm1,
                                                  HugeU64Vec& out_f2m,
                                                  HugeU64Vec& out_f2m1,
                                                  const TitanEvalOptions& opts,
                                                  ThreadPool& pool) {
    check_not_stopped();
    HugeU64Vec a = mul_big_huge(fm.data(), fm.size(), fm.data(), fm.size(), true, opts, pool);
    fm.clear();
    HugeU64Vec b = mul_big_huge(fm1.data(), fm1.size(), fm1.data(), fm1.size(), true, opts, pool);
    fm1.clear();
    out_f2m1 = add_big_par_huge(b.data(), b.size(), a.data(), a.size(), pool);
    const i64 delta = ((m & 1ULL) != 0ULL) ? 2LL : -2LL;
    linear_comb_inplace_huge(b, 2LL, a.data(), a.size(), -3LL, delta, pool);
    a.clear();
    out_f2m = std::move(b);
}

// Compute pair (F(k), F(k+1)) using greedy u64 prefix <= 93 + Takahashi-GMP 2-squares V3 (THP).
[[nodiscard]] inline std::pair<HugeU64Vec, HugeU64Vec> compute_fib_pair_v3_huge(
    u64 k,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    std::chrono::steady_clock::time_point t_start) {
    if (k <= SMALL_FIB_THRESHOLD) {
        auto [p0, p1] = fib_pair_small(k);
        return {HugeU64Vec::from_vector(p0), HugeU64Vec::from_vector(p1)};
    }

    const u32 total_bits = 64U - static_cast<u32>(std::countl_zero(k));
    u64 pref = 0ULL;
    u32 bit_idx = total_bits;
    while (bit_idx > 0U) {
        const u64 cand = (pref << 1U) | ((k >> (bit_idx - 1U)) & 1ULL);
        if (cand > SMALL_FIB_THRESHOLD) {
            break;
        }
        pref = cand;
        --bit_idx;
    }

    auto [p0, p1] = fib_pair_small(pref);
    HugeU64Vec fm = HugeU64Vec::from_vector(p0);
    HugeU64Vec fm1 = HugeU64Vec::from_vector(p1);
    u64 cur_m = pref;
    const u64 total_steps = static_cast<u64>(bit_idx) + 1ULL;
    u64 step = 0ULL;

    while (bit_idx > 0U) {
        --bit_idx;
        ++step;
        if (opts.progress_cb) {
            const auto now = std::chrono::steady_clock::now();
            const u64 ms = static_cast<u64>(
                std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
            opts.progress_cb("doubling", step, total_steps, ms);
        }

        HugeU64Vec f2m;
        HugeU64Vec f2m1;
        takahashi_v3_double_pair_huge_consume(cur_m, std::move(fm), std::move(fm1), f2m, f2m1, opts,
                                              pool);

        if (((k >> bit_idx) & 1ULL) != 0ULL) {
            HugeU64Vec f2m2 =
                add_big_par_huge(f2m1.data(), f2m1.size(), f2m.data(), f2m.size(), pool);
            fm = std::move(f2m1);
            fm1 = std::move(f2m2);
            cur_m = (cur_m << 1U) | 1ULL;
        } else {
            fm = std::move(f2m);
            fm1 = std::move(f2m1);
            cur_m = cur_m << 1U;
        }
    }
    return {std::move(fm), std::move(fm1)};
}

[[nodiscard]] inline bool check_parent_cassini_m1_raw(u64 k,
                                                      const u64* fk,
                                                      size_t nfk,
                                                      const u64* fk1,
                                                      size_t nfk1,
                                                      ThreadPool* pool = nullptr) noexcept {
    const u64 a = mod_limbs_lsw(fk, nfk, STEP_WITNESS_PRIME_M1, pool);
    const u64 b = mod_limbs_lsw(fk1, nfk1, STEP_WITNESS_PRIME_M1, pool);
    const u64 b_minus_a = (b >= a) ? (b - a) : (b + (STEP_WITNESS_PRIME_M1 - a));
    const u64 p1 = static_cast<u64>(
        (static_cast<u128>(b) * static_cast<u128>(b_minus_a)) %
        static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 p2 = static_cast<u64>(
        (static_cast<u128>(a) * static_cast<u128>(a)) % static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 lhs = (p1 >= p2) ? (p1 - p2) : (p1 + (STEP_WITNESS_PRIME_M1 - p2));
    const u64 rhs = ((k & 1ULL) == 0ULL) ? 1ULL : (STEP_WITNESS_PRIME_M1 - 1ULL);
    return lhs == rhs;
}

[[nodiscard]] inline bool check_parent_cassini_m1(u64 k,
                                                  const std::vector<u64>& fk,
                                                  const std::vector<u64>& fk1,
                                                  ThreadPool* pool = nullptr) noexcept {
    return check_parent_cassini_m1_raw(k, fk.data(), fk.size(), fk1.data(), fk1.size(), pool);
}

// Unified 1-product Lucas final step from (F(k), F(k+1)) to F(n) where k = n / 2.
// Releases the unused parent half before multiplying to cut F(100B) peak RAM by 4.34 GiB.
[[nodiscard]] inline HugeU64Vec lucas_final_one_product_huge(u64 n,
                                                             HugeU64Vec fk,
                                                             HugeU64Vec fk1,
                                                             const TitanEvalOptions& opts,
                                                             ThreadPool& pool) {
    check_not_stopped();
    const u64 k = n >> 1U;
    const HugeU64Vec lk =
        linear_comb_nonneg_par_huge(fk1.data(), fk1.size(), 2LL, fk.data(), fk.size(), -1LL, 0LL,
                                    pool);
    if ((n & 1ULL) == 0ULL) {
        fk1.clear();
        return mul_big_huge(fk.data(), fk.size(), lk.data(), lk.size(), false, opts, pool);
    }
    fk.clear();
    HugeU64Vec prod =
        mul_big_huge(fk1.data(), fk1.size(), lk.data(), lk.size(), false, opts, pool);
    if ((k & 1ULL) == 0ULL) {
        sub_u64_huge_inplace(prod, 1ULL);
    } else {
        add_u64_huge_inplace(prod, 1ULL);
    }
    return prod;
}

// Single-pass LSW->MSW commitment feeding SHA-256 (SHA-NI), optional parallel Merkle (24T SHA-NI),
// parallel Montgomery step witnesses (M1, M2), boundary windows, sci61 and optional .fibc.tmp (E-02).
[[nodiscard]] inline TitanCommittedItem commit_limbs_single_pass(
    u64 n,
    int item_index,
    bool parent_cassini_ok,
    const u64* limbs_ptr,
    size_t num_limbs_sz,
    const TitanEvalOptions& opts,
    std::ofstream* bin_stream,
    u64* bytes_written_counter,
    ThreadPool* pool = nullptr) {
    const u64 bitlen = bitlen_of(limbs_ptr, num_limbs_sz);
    const u64 num_limbs = static_cast<u64>(num_limbs_sz);

    // Build canonical 24-byte FIBC v1 header.
    uint8_t hdr[24];
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    auto put_u32 = [](uint8_t* p, u32 v) {
        p[0] = static_cast<uint8_t>(v & 0xffU);
        p[1] = static_cast<uint8_t>((v >> 8U) & 0xffU);
        p[2] = static_cast<uint8_t>((v >> 16U) & 0xffU);
        p[3] = static_cast<uint8_t>((v >> 24U) & 0xffU);
    };
    auto put_u64 = [](uint8_t* p, u64 v) {
        for (int b = 0; b < 8; ++b) {
            p[b] = static_cast<uint8_t>((v >> static_cast<u32>(b * 8)) & 0xffULL);
        }
    };
    put_u32(hdr + 4, 1U);
    put_u64(hdr + 8, n);
    put_u64(hdr + 16, bitlen);

    std::array<uint8_t, 32> fibc_digest{};
    std::array<uint8_t, 32> merkle_root{};
    bool has_merkle = (opts.merkle_chunk_bytes > 0ULL);
    u64 acc1 = 0ULL;
    u64 acc2 = 0ULL;

    if (bin_stream == nullptr && pool != nullptr && num_limbs_sz >= 65536U &&
        std::endian::native == std::endian::little) {
        // Overlap linear FIBC SHA-NI on 1 thread with 24T parallel SHA-NI Merkle + 24T Montgomery M1/M2!
        std::exception_ptr hash_exc;
        std::thread hash_thread([&]() {
            try {
                Sha256 h;
                h.update(hdr, 24U);
                constexpr size_t CHUNK_BYTES = 16ULL << 20U;
                const uint8_t* raw = reinterpret_cast<const uint8_t*>(limbs_ptr);
                const size_t total = num_limbs_sz * sizeof(u64);
                for (size_t off = 0; off < total; off += CHUNK_BYTES) {
                    check_not_stopped();
                    h.update(raw + off, std::min(CHUNK_BYTES, total - off));
                }
                fibc_digest = h.finalize();
            } catch (...) {
                hash_exc = std::current_exception();
            }
        });

        try {
            if (has_merkle) {
                merkle_root = compute_merkle_root_parallel(
                    hdr, limbs_ptr, num_limbs_sz, opts.merkle_chunk_bytes, *pool);
            }
            const auto witnesses = mod_limbs_multi_fast(
                limbs_ptr, num_limbs_sz, {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2}, pool);
            acc1 = witnesses[0];
            acc2 = witnesses[1];
        } catch (...) {
            if (hash_thread.joinable()) {
                hash_thread.join();
            }
            throw;
        }
        hash_thread.join();
        if (hash_exc) {
            std::rethrow_exception(hash_exc);
        }
    } else {
        Sha256 fibc_hasher;
        fibc_hasher.update(hdr, 24);

        std::unique_ptr<MerkleTreeBuilder> merkle;
        if (has_merkle) {
            merkle = std::make_unique<MerkleTreeBuilder>(opts.merkle_chunk_bytes);
            merkle->update(hdr, 24);
        }

        if (bin_stream != nullptr) {
            bin_stream->write(reinterpret_cast<const char*>(hdr), 24);
            if (!bin_stream->good()) {
                throw std::runtime_error("failed writing FIBC header to output_tmp_path");
            }
            if (bytes_written_counter != nullptr) {
                *bytes_written_counter += 24ULL;
            }
        }

        const FastMod63 fm1(STEP_WITNESS_PRIME_M1);
        const FastMod63 fm2(STEP_WITNESS_PRIME_M2);
        u64 base1_m = fm1.r1;
        u64 base2_m = fm2.r1;

        std::vector<uint8_t> io_buf;
        constexpr size_t IO_CHUNK_LIMBS = 8192;  // 64 KiB
        io_buf.resize(IO_CHUNK_LIMBS * 8);

        size_t pos = 0;
        while (pos < num_limbs_sz) {
            check_not_stopped();
            const size_t batch = std::min(IO_CHUNK_LIMBS, num_limbs_sz - pos);
            for (size_t i = 0; i < batch; ++i) {
                const u64 w = limbs_ptr[pos + i];
                put_u64(io_buf.data() + i * 8, w);

                const u64 lm1 = fm1.reduce_limb(w);
                acc1 += fm1.mont_mul(lm1, base1_m);
                if (acc1 >= fm1.p) {
                    acc1 -= fm1.p;
                }
                base1_m = fm1.mont_mul(base1_m, fm1.r2);

                const u64 lm2 = fm2.reduce_limb(w);
                acc2 += fm2.mont_mul(lm2, base2_m);
                if (acc2 >= fm2.p) {
                    acc2 -= fm2.p;
                }
                base2_m = fm2.mont_mul(base2_m, fm2.r2);
            }
            const size_t nbytes = batch * 8;
            fibc_hasher.update(io_buf.data(), nbytes);
            if (merkle) {
                merkle->update(io_buf.data(), nbytes);
            }
            if (bin_stream != nullptr) {
                bin_stream->write(reinterpret_cast<const char*>(io_buf.data()),
                                  static_cast<std::streamsize>(nbytes));
                if (!bin_stream->good()) {
                    throw std::runtime_error("failed writing FIBC limbs to output_tmp_path");
                }
                if (bytes_written_counter != nullptr) {
                    *bytes_written_counter += static_cast<u64>(nbytes);
                }
            }
            pos += batch;
        }

        if (bin_stream != nullptr) {
            bin_stream->flush();
            if (!bin_stream->good()) {
                throw std::runtime_error("failed flushing output_tmp_path");
            }
        }
        fibc_digest = fibc_hasher.finalize();
        if (merkle) {
            merkle_root = merkle->finalize();
        }
    }

    const u64 exp_m1 = fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M1);
    const u64 exp_m2 = fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M2);
    const bool step_mod_ok = (acc1 == exp_m1) && (acc2 == exp_m2);

    const size_t low_cnt = std::min<size_t>(num_limbs_sz, 8U);
    const size_t top_cnt = std::min<size_t>(num_limbs_sz, 8U);
    std::vector<u64> low_limbs;
    std::vector<u64> top_limbs;
    if (low_cnt > 0U) {
        low_limbs.assign(limbs_ptr, limbs_ptr + low_cnt);
        top_limbs.assign(limbs_ptr + (num_limbs_sz - top_cnt), limbs_ptr + num_limbs_sz);
    }

    const u64 skipped = num_limbs - static_cast<u64>(top_cnt);

    TitanCommittedItem item;
    item.item_index = item_index;
    item.n = n;
    item.engine = opts.engine_name;
    item.regime = opts.regime;
    item.bitlen = bitlen;
    item.limbs = num_limbs;
    item.fibc_sha256 = Sha256::to_hex(fibc_digest);
    item.boundary_sha256 =
        Sha256::to_hex(compute_boundary_sha256(n, bitlen, num_limbs, low_limbs, top_limbs));
    item.low_limbs = std::move(low_limbs);
    item.top_limbs = std::move(top_limbs);
    item.sci = format_scientific_61(bitlen, item.top_limbs, skipped, opts.sci_precision);
    item.parent_cassini_ok = parent_cassini_ok;
    item.step_mod_ok = step_mod_ok;
    if (has_merkle) {
        item.merkle_chunk_bytes = opts.merkle_chunk_bytes;
        item.merkle_root_sha256 = Sha256::to_hex(merkle_root);
    }
    return item;
}

[[nodiscard]] inline TitanCommittedItem commit_limbs_single_pass(
    u64 n,
    int item_index,
    bool parent_cassini_ok,
    const std::vector<u64>& limbs,
    const TitanEvalOptions& opts,
    std::ofstream* bin_stream,
    u64* bytes_written_counter,
    ThreadPool* pool = nullptr) {
    return commit_limbs_single_pass(n, item_index, parent_cassini_ok, limbs.data(), limbs.size(),
                                    opts, bin_stream, bytes_written_counter, pool);
}

[[nodiscard]] inline u64 read_vm_hwm_bytes() noexcept {
    std::ifstream status("/proc/self/status");
    std::string line;
    while (std::getline(status, line)) {
        if (line.rfind("VmHWM:", 0) == 0) {
            size_t i = 6;
            while (i < line.size() && std::isspace(static_cast<unsigned char>(line[i]))) {
                ++i;
            }
            u64 kib = 0ULL;
            while (i < line.size() && std::isdigit(static_cast<unsigned char>(line[i]))) {
                kib = kib * 10ULL + static_cast<u64>(line[i] - '0');
                ++i;
            }
            return kib * 1024ULL;
        }
    }
    return 0ULL;
}

// ---------------------------------------------------------------------------
// M2 Out-of-Core R3 Takahashi-GMP V3 + Lucas Final Stream + Checkpointing
// ---------------------------------------------------------------------------

// Zero-DIVQ 24T parallel Montgomery reduction across a SlabBigInt (32 MiB THP zero-copy O_DIRECT).
[[nodiscard]] inline std::vector<u64> mod_slab_multi_fast(const SlabBigInt& s,
                                                          const std::vector<u64>& primes,
                                                          size_t win_limbs,
                                                          ThreadPool* pool = nullptr) {
    const size_t k = primes.size();
    std::vector<u64> acc(k, 0ULL);
    const u64 n = s.size_limbs();
    if (n == 0ULL || k == 0U) {
        return acc;
    }
    if (!s.is_on_disk()) {
        return mod_limbs_multi_fast(s.ram_data(), static_cast<size_t>(n), primes, pool);
    }
    std::vector<FastMod63> mods;
    mods.reserve(k);
    std::vector<u64> pow_off(k, 1ULL);
    for (u64 p : primes) {
        mods.emplace_back(p);
    }
    const size_t w = static_cast<size_t>(
        std::min<u64>(std::max<size_t>(1U, win_limbs), n));
    HugeU64Vec buf = HugeU64Vec::alloc_uninit(w);
    for (u64 off = 0; off < n; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<u64>(static_cast<u64>(w), n - off));
        s.read_window(off, buf.data(), batch);
        const auto chunk_res = mod_limbs_multi_fast(buf.data(), batch, primes, pool);
        for (size_t j = 0; j < k; ++j) {
            const FastMod63& fm = mods[j];
            acc[j] += fm.mul(chunk_res[j], pow_off[j]);
            if (acc[j] >= fm.p) {
                acc[j] -= fm.p;
            }
            if (off + batch < n) {
                pow_off[j] = fm.mul(pow_off[j], fm.pow(fm.r1, static_cast<u64>(batch)));
            }
        }
    }
    return acc;
}

[[nodiscard]] inline bool check_cassini_residues_m1(u64 k, u64 a, u64 b) noexcept {
    const u64 b_minus_a = (b >= a) ? (b - a) : (b + (STEP_WITNESS_PRIME_M1 - a));
    const u64 p1 = static_cast<u64>(
        (static_cast<u128>(b) * static_cast<u128>(b_minus_a)) %
        static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 p2 = static_cast<u64>(
        (static_cast<u128>(a) * static_cast<u128>(a)) %
        static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 lhs = (p1 >= p2) ? (p1 - p2) : (p1 + (STEP_WITNESS_PRIME_M1 - p2));
    const u64 rhs = ((k & 1ULL) == 0ULL) ? 1ULL : (STEP_WITNESS_PRIME_M1 - 1ULL);
    return lhs == rhs;
}

[[nodiscard]] inline bool check_parent_cassini_slab_m1(u64 k,
                                                       const SlabBigInt& fk,
                                                       const SlabBigInt& fk1,
                                                       size_t win_limbs,
                                                       ThreadPool* pool = nullptr) {
    const u64 a = mod_slab_multi_fast(fk, {STEP_WITNESS_PRIME_M1}, win_limbs, pool)[0];
    const u64 b = mod_slab_multi_fast(fk1, {STEP_WITNESS_PRIME_M1}, win_limbs, pool)[0];
    return check_cassini_residues_m1(k, a, b);
}

inline void resolve_ooc_chain_for_op(u64 n_max,
                                     bool is_square,
                                     const TitanEvalOptions& opts,
                                     int& out_compact_root,
                                     std::vector<int>& out_chain) {
    out_compact_root = 0;
    out_chain.clear();
    const u64 leaf = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
    if (n_max <= leaf) {
        return;
    }

    ToomPlanRequest req;
    req.operand_limbs = n_max;
    req.leaf_limbs = leaf;
    req.ram_avail_bytes =
        std::max<u64>(opts.ram_budget_bytes + OOC_OS_RAM_MARGIN_BYTES, 64ULL << 30U);
    req.phys_free_bytes = 2048ULL << 30U;
    req.compact_mode = opts.compact_mode.empty() ? "auto" : opts.compact_mode;
    req.is_square = is_square;
    req.gpu_garner = (opts.engine_name == "cuda");

    try {
        const ToomPlan plan = solve_optimal_toom_chain(req);
        out_compact_root = plan.compact_root;
        out_chain = plan.chain;
        return;
    } catch (const std::exception&) {
        // Fallback for extreme synthetic operand/leaf ratios (> 6^4)
    }

    if (req.compact_mode == "sb2") {
        out_compact_root = 2;
    } else if (req.compact_mode == "sb3") {
        out_compact_root = 3;
    }
    u64 rem = (out_compact_root > 0) ? ((n_max + static_cast<u64>(out_compact_root) - 1ULL) /
                                        static_cast<u64>(out_compact_root))
                                     : n_max;
    while (rem > leaf) {
        out_chain.push_back(6);
        rem = (rem + 5ULL) / 6ULL;
    }
}

inline void ooc_mul_slab(SlabBigInt& a,
                         SlabBigInt& b,
                         SlabBigInt& out,
                         bool is_square,
                         bool allow_punch_inputs,
                         const TitanEvalOptions& opts,
                         const OocContext& ctx,
                         FinalStreamSink* root_sink = nullptr) {
    check_not_stopped();
    const u64 na = a.size_limbs();
    const u64 nb = is_square ? na : b.size_limbs();
    const u64 n_max = std::max(na, nb);
    if (na == 0ULL || nb == 0ULL) {
        if (root_sink == nullptr) {
            out.set_logical_limbs(0ULL);
        }
        return;
    }

    const u64 leaf = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
    const bool use_disk = !ctx.io.spill_dir.empty() && n_max > leaf;
    if (use_disk) {
        if (!a.is_on_disk()) {
            a.switch_to_disk(ctx.io, ctx.tracker);
        }
        if (!is_square && !b.is_on_disk()) {
            b.switch_to_disk(ctx.io, ctx.tracker);
        }
        if (root_sink == nullptr && !out.is_on_disk()) {
            out.init_disk(ctx.io, ctx.tracker, 0);
        }
    }

    int compact_root = 0;
    std::vector<int> chain;
    resolve_ooc_chain_for_op(n_max, is_square, opts, compact_root, chain);

    if (compact_root == 2 || compact_root == 3) {
        mul_ooc_sb_compact(a, is_square ? a : b, out, compact_root, chain, is_square,
                           allow_punch_inputs, ctx, root_sink);
    } else {
        mul_ooc_toom(a, is_square ? a : b, out, chain, 0U, is_square, ctx, root_sink);
    }
}

inline void ooc_takahashi_v3_double_pair(u64 m,
                                         SlabBigInt& fm,
                                         SlabBigInt& fm1,
                                         SlabBigInt& out_f2m,
                                         SlabBigInt& out_f2m1,
                                         const TitanEvalOptions& opts,
                                         const OocContext& ctx) {
    check_not_stopped();
    const size_t w = ctx.stream_window_limbs;
    const u64 leaf = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
    const bool spill_temps = !ctx.io.spill_dir.empty() && std::max(fm.size_limbs(), fm1.size_limbs()) > leaf;

    SlabBigInt a;
    SlabBigInt b;
    ooc_mul_slab(fm, fm, a, true, false, opts, ctx, nullptr);
    fm.clear();
    ooc_mul_slab(fm1, fm1, b, true, false, opts, ctx, nullptr);
    fm1.clear();

    if (spill_temps) {
        out_f2m1.init_disk(ctx.io, ctx.tracker, 0);
        out_f2m.init_disk(ctx.io, ctx.tracker, 0);
    }
    const i64 delta = ((m & 1ULL) != 0ULL) ? 2LL : -2LL;
    takahashi_v3_fused_ooc(a, b, out_f2m, out_f2m1, delta, /*punch_inputs=*/true, w, ctx.pool);
    a.clear();
    b.clear();
}

[[nodiscard]] inline TitanCommittedItem compute_target_ooc_pre_challenge(
    u64 target_n,
    int item_index,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    TitanSessionState& state) {
    if (!opts.spill_dir.empty() && is_unsafe_spill_or_ckpt_path(opts.spill_dir)) {
        throw std::runtime_error("unsafe spill_dir rejected (EF-11)");
    }
    if (!opts.checkpoint_dir.empty() && is_unsafe_spill_or_ckpt_path(opts.checkpoint_dir)) {
        throw std::runtime_error("unsafe checkpoint_dir rejected (EF-11)");
    }

    state.release();
    const auto t_start = std::chrono::steady_clock::now();

    auto tracker = std::make_unique<SlabDiskTracker>();
    OocContext ctx;
    ctx.io.spill_dir = opts.spill_dir;
    ctx.io.punch_hole = opts.punch_hole;
    ctx.io.punch_granularity_bytes = opts.ooc_punch_granularity_bytes;
    ctx.tracker = tracker.get();
    ctx.leaf_limbs = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
    ctx.leaf_hook = opts.leaf_mul_hook ? opts.leaf_mul_hook : make_cpu_leaf_mul_hook(pool);
    ctx.stream_window_limbs = std::max<size_t>(64U, opts.ooc_stream_window_limbs);
    ctx.pool = &pool;
    // For explicit small test leaf overrides with spill_dir, force disk OOC path (0 cache).
    const bool force_small_test_ooc = !opts.spill_dir.empty() && ctx.leaf_limbs <= 4096ULL;
    ctx.ram_cache_bytes =
        force_small_test_ooc
            ? 0ULL
            : ((opts.ram_budget_bytes > (6ULL << 30U)) ? (opts.ram_budget_bytes - (6ULL << 30U)) : 0ULL);

    // Acquire exclusive lock on checkpoint_dir when configured
    std::unique_ptr<CheckpointDirLock> ckpt_lock;
    if (!opts.checkpoint_dir.empty()) {
        ckpt_lock = std::make_unique<CheckpointDirLock>(opts.checkpoint_dir);
    }

    const u64 k = target_n >> 1U;
    const u64 quarter_m = target_n >> 2U;
    const std::string& pol = opts.checkpoint_policy;
    const bool ckpt_enabled = !opts.checkpoint_dir.empty() && pol != "off" && !pol.empty();
    const bool want_quarter_ckpt =
        ckpt_enabled && (pol == "quarter" || pol == "all") && quarter_m > SMALL_FIB_THRESHOLD;
    const bool want_half_ckpt =
        ckpt_enabled && (pol == "half" || pol == "auto" || pol == "all") && k > SMALL_FIB_THRESHOLD;

    SlabBigInt fm;
    SlabBigInt fm1;
    u64 cur_m = 0ULL;
    u32 bit_idx = 0U;

    const u32 total_k_bits = (k == 0ULL) ? 0U : (64U - static_cast<u32>(std::countl_zero(k)));
    bool resumed = false;
    if (!opts.resume_path.empty()) {
        CheckpointManifest loaded;
        load_and_verify_checkpoint(
            opts.resume_path, target_n, fm, fm1, loaded,
            opts.spill_dir.empty() ? nullptr : &ctx.io, tracker.get(), ctx.stream_window_limbs);
        cur_m = loaded.step_m;
        bit_idx = static_cast<u32>(loaded.bit_index - 1ULL);
        resumed = true;
    }

    if (!resumed) {
        if (k <= SMALL_FIB_THRESHOLD) {
            auto [p0, p1] = fib_pair_small(k);
            fm.set_ram(std::move(p0));
            fm1.set_ram(std::move(p1));
            cur_m = k;
            bit_idx = 0U;
        } else {
            u64 pref = 0ULL;
            bit_idx = total_k_bits;
            while (bit_idx > 0U) {
                const u64 cand = (pref << 1U) | ((k >> (bit_idx - 1U)) & 1ULL);
                if (cand > SMALL_FIB_THRESHOLD) {
                    break;
                }
                pref = cand;
                --bit_idx;
            }
            auto [p0, p1] = fib_pair_small(pref);
            fm.set_ram(std::move(p0));
            fm1.set_ram(std::move(p1));
            cur_m = pref;
        }
    }

    auto maybe_emit_checkpoint = [&](u64 step_m, u64 bit_index_n) {
        const bool cassini_ok =
            check_parent_cassini_slab_m1(step_m, fm, fm1, ctx.stream_window_limbs, &pool);
        if (!cassini_ok) {
            throw std::runtime_error("checkpoint aborted: parent Cassini witness failed mod M1");
        }
        (void)write_checkpoint_atomic(opts.checkpoint_dir, target_n, step_m, bit_index_n, fm, fm1,
                                      cassini_ok, ctx.stream_window_limbs);
        if (opts.test_interrupt_after_checkpoint_cb) {
            opts.test_interrupt_after_checkpoint_cb(step_m);
        }
    };

    const u64 total_steps = static_cast<u64>(bit_idx) + 1ULL;
    u64 step = 0ULL;
    while (bit_idx > 0U) {
        --bit_idx;
        ++step;
        if (opts.progress_cb) {
            const auto now = std::chrono::steady_clock::now();
            const u64 ms = static_cast<u64>(
                std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
            opts.progress_cb("doubling", step, total_steps, ms);
        }

        // Keep early doubling steps (e.g. steps 1..31 up to F(125B) on 50 GiB RAM) on the
        // 100%-RAM THP HugeU64Vec 24T path until the step's working set exceeds ram_budget_bytes!
        const u64 n_in = std::max(fm.size_limbs(), fm1.size_limbs());
        const u64 n_out = 2ULL * n_in + 2ULL;
        const u64 est_ram_step =
            3ULL * n_out * sizeof(u64) + 2ULL * std::min<u64>(n_in, ctx.leaf_limbs) * sizeof(u64) +
            (2ULL << 30U);
        const bool can_ram_fast_step = !force_small_test_ooc && !fm.is_on_disk() &&
                                       !fm1.is_on_disk() && est_ram_step <= opts.ram_budget_bytes;

        if (can_ram_fast_step) {
            HugeU64Vec h_fm = fm.take_fast_ram();
            HugeU64Vec h_fm1 = fm1.take_fast_ram();
            HugeU64Vec f2m_h;
            HugeU64Vec f2m1_h;
            takahashi_v3_double_pair_huge_consume(cur_m, std::move(h_fm), std::move(h_fm1), f2m_h,
                                                  f2m1_h, opts, pool);
            if (((k >> bit_idx) & 1ULL) != 0ULL) {
                HugeU64Vec f2m2_h =
                    add_big_par_huge(f2m1_h.data(), f2m1_h.size(), f2m_h.data(), f2m_h.size(), pool);
                f2m_h.clear();
                fm.set_fast_ram(std::move(f2m1_h));
                fm1.set_fast_ram(std::move(f2m2_h));
                cur_m = (cur_m << 1U) | 1ULL;
            } else {
                fm.set_fast_ram(std::move(f2m_h));
                fm1.set_fast_ram(std::move(f2m1_h));
                cur_m = cur_m << 1U;
            }
        } else {
            SlabBigInt f2m;
            SlabBigInt f2m1;
            ooc_takahashi_v3_double_pair(cur_m, fm, fm1, f2m, f2m1, opts, ctx);
            fm.clear();
            fm1.clear();

            if (((k >> bit_idx) & 1ULL) != 0ULL) {
                SlabBigInt f2m2;
                if (!ctx.io.spill_dir.empty() && f2m1.size_limbs() > ctx.leaf_limbs) {
                    f2m2.init_disk(ctx.io, ctx.tracker, 0);
                }
                add_mag(f2m1, f2m, f2m2, ctx.stream_window_limbs);
                f2m.clear();
                fm = std::move(f2m1);
                fm1 = std::move(f2m2);
                cur_m = (cur_m << 1U) | 1ULL;
            } else {
                fm = std::move(f2m);
                fm1 = std::move(f2m1);
                cur_m = cur_m << 1U;
            }
        }

        if (want_quarter_ckpt && cur_m == quarter_m && bit_idx == 1U) {
            maybe_emit_checkpoint(cur_m, 2ULL);
        }
    }

    if (want_half_ckpt && (!resumed || cur_m == k) && opts.resume_path.empty()) {
        maybe_emit_checkpoint(k, 1ULL);
    }

    if (opts.progress_cb) {
        const auto now = std::chrono::steady_clock::now();
        const u64 ms = static_cast<u64>(
            std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
        opts.progress_cb("final_lucas", 1ULL, 1ULL, ms);
    }

    // Fused single-pass OOC Lucas prep: simultaneously compute L(k) = 2*F(k+1) - F(k) (eliminating
    // the 20.2 GiB two_fk1 temp slab) AND parent Cassini M1 residues (zero-DIVQ 24T FastMod63)!
    const bool is_odd_n = ((target_n & 1ULL) != 0ULL);
    const int final_delta = is_odd_n ? (((k & 1ULL) == 0ULL) ? -1 : 1) : 0;
    SlabBigInt lk;
    bool parent_cassini_ok = true;
    {
        const u64 n_lk = std::max(fm.size_limbs(), fm1.size_limbs());
        const bool lk_on_disk = !ctx.io.spill_dir.empty() && fm1.size_limbs() > ctx.leaf_limbs;
        if (lk_on_disk) {
            lk.init_disk(ctx.io, ctx.tracker, 0);
        } else {
            lk.init_ram_uninit(n_lk + 1ULL);
        }
        const size_t w = static_cast<size_t>(
            std::min<u64>(std::max<size_t>(1U, ctx.stream_window_limbs), std::max<u64>(n_lk, 1ULL)));
        HugeU64Vec b_fm = HugeU64Vec::alloc_uninit(w);
        HugeU64Vec b_fm1 = HugeU64Vec::alloc_uninit(w);
        HugeU64Vec b_lk;
        if (lk_on_disk) {
            b_lk = HugeU64Vec::alloc_uninit(w);
        }
        const FastMod63 fm_m1(STEP_WITNESS_PRIME_M1);
        u64 a_m1 = 0ULL;
        u64 b_m1 = 0ULL;
        u64 pow_m1 = 1ULL;
        __int128 carry = 0;

        for (u64 off = 0; off < n_lk; off += w) {
            const size_t batch =
                static_cast<size_t>(std::min<u64>(static_cast<u64>(w), n_lk - off));
            fm.read_window(off, b_fm.data(), batch);
            fm1.read_window(off, b_fm1.data(), batch);

            // Punch dead parent half on-the-fly during Lucas prep (cuts peak disk by 20.2 GiB!)
            if (is_odd_n && fm.is_on_disk()) {
                fm.punch_consumed_prefix_limbs(off + batch);
            } else if (!is_odd_n && fm1.is_on_disk()) {
                fm1.punch_consumed_prefix_limbs(off + batch);
            }

            const u64 ca = mod_limbs_multi_fast(b_fm.data(), batch, {STEP_WITNESS_PRIME_M1}, &pool)[0];
            const u64 cb = mod_limbs_multi_fast(b_fm1.data(), batch, {STEP_WITNESS_PRIME_M1}, &pool)[0];
            a_m1 += fm_m1.mul(ca, pow_m1);
            if (a_m1 >= fm_m1.p) {
                a_m1 -= fm_m1.p;
            }
            b_m1 += fm_m1.mul(cb, pow_m1);
            if (b_m1 >= fm_m1.p) {
                b_m1 -= fm_m1.p;
            }
            if (off + batch < n_lk) {
                pow_m1 = fm_m1.mul(pow_m1, fm_m1.pow(fm_m1.r1, static_cast<u64>(batch)));
            }

            u64* dst = lk_on_disk ? b_lk.data() : (lk.ram_data() + off);
            const size_t nb = (batch >= 65536U && pool.thread_count() > 1U)
                                  ? std::min<size_t>(pool.thread_count(), batch / 32768U)
                                  : 1U;
            if (nb == 1U) {
                for (size_t i = 0; i < batch; ++i) {
                    const __int128 s = 2 * static_cast<__int128>(b_fm1[i]) -
                                       static_cast<__int128>(b_fm[i]) + carry;
                    dst[i] = static_cast<u64>(s);
                    carry = s >> 64;
                }
            } else {
                std::vector<size_t> blo(nb);
                std::vector<size_t> bhi(nb);
                std::vector<__int128> bcarry(nb, 0);
                for (size_t blk = 0; blk < nb; ++blk) {
                    blo[blk] = (blk * batch) / nb;
                    bhi[blk] = ((blk + 1U) * batch) / nb;
                }
                pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                    for (size_t blk = beg; blk < end; ++blk) {
                        __int128 c = (blk == 0U) ? carry : 0;
                        for (size_t i = blo[blk]; i < bhi[blk]; ++i) {
                            const __int128 s = 2 * static_cast<__int128>(b_fm1[i]) -
                                               static_cast<__int128>(b_fm[i]) + c;
                            dst[i] = static_cast<u64>(s);
                            c = s >> 64;
                        }
                        bcarry[blk] = c;
                    }
                });
                __int128 inc = bcarry[0];
                for (size_t blk = 1U; blk < nb; ++blk) {
                    size_t i = blo[blk];
                    const size_t hi = bhi[blk];
                    while (i < hi && inc != 0) {
                        const __int128 s = static_cast<__int128>(dst[i]) + inc;
                        dst[i] = static_cast<u64>(s);
                        inc = s >> 64;
                        ++i;
                    }
                    inc += bcarry[blk];
                }
                carry = inc;
            }
            if (lk_on_disk) {
                lk.write_window(off, b_lk.data(), batch);
            }
        }
        if (carry < 0) {
            throw std::runtime_error("OOC Lucas prep underflow in 2*F(k+1) - F(k)");
        }
        u64 lk_len = n_lk;
        if (carry > 0) {
            const u64 c = static_cast<u64>(carry);
            lk.write_window(n_lk, &c, 1U);
            lk_len = n_lk + 1ULL;
        }
        lk.set_logical_limbs(lk_len);
        lk.trim_trailing_zeros(w);
        parent_cassini_ok = check_cassini_residues_m1(k, a_m1, b_m1);
    }

    if (is_odd_n) {
        fm.clear();
    } else {
        fm1.clear();
    }
    SlabBigInt& lhs_op = is_odd_n ? fm1 : fm;

    const u64 expected_bitlen = estimate_fib_bitlen_exact(target_n);
    const u64 expected_limbs =
        (expected_bitlen == 0ULL) ? 0ULL : ((expected_bitlen - 1ULL) / 64ULL + 1ULL);

    uint8_t hdr[24];
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    ckpt_detail::put_u32_le(hdr + 4, 1U);
    ckpt_detail::put_u64_le(hdr + 8, target_n);
    ckpt_detail::put_u64_le(hdr + 16, expected_bitlen);

    Sha256 fibc_hasher;
    fibc_hasher.update(hdr, 24U);

    std::unique_ptr<StreamingParallelMerkle> merkle;
    if (opts.merkle_chunk_bytes > 0ULL) {
        merkle = std::make_unique<StreamingParallelMerkle>(opts.merkle_chunk_bytes);
        merkle->update(hdr, 24U, &pool);
    }

    std::unique_ptr<std::ofstream> bin_out;
    u64 bin_bytes_written = 0ULL;
    if (opts.format == "bin") {
        if (opts.output_tmp_path.empty()) {
            throw std::invalid_argument("format == bin requires non-empty output_tmp_path");
        }
        bin_out = std::make_unique<std::ofstream>(opts.output_tmp_path,
                                                  std::ios::binary | std::ios::trunc);
        if (!bin_out->good()) {
            throw std::runtime_error("unable to open output_tmp_path for writing");
        }
        bin_out->write(reinterpret_cast<const char*>(hdr), 24);
        if (!bin_out->good()) {
            throw std::runtime_error("failed writing FIBC header to output_tmp_path");
        }
        bin_bytes_written = 24ULL;
    }

    SlabBigInt result_slab;
    if (opts.format != "bin" && !ctx.io.spill_dir.empty() && expected_limbs > ctx.leaf_limbs) {
        result_slab.init_disk(ctx.io, ctx.tracker, 0);
    }

    const FastMod63 fm1_w(STEP_WITNESS_PRIME_M1);
    const FastMod63 fm2_w(STEP_WITNESS_PRIME_M2);
    u64 pow1_w = 1ULL;
    u64 acc1 = 0ULL;
    u64 pow2_w = 1ULL;
    u64 acc2 = 0ULL;

    std::vector<u64> low_limbs;
    low_limbs.reserve(8U);
    std::array<u64, 8> top_ring{};
    u64 streamed_limbs = 0ULL;
    u64 combined_peak = 0ULL;

    u64 adj_carry = (final_delta == 1) ? 1ULL : 0ULL;
    u64 adj_borrow = (final_delta == -1) ? 1ULL : 0ULL;
    std::vector<u64> adj_buf;
    std::vector<uint8_t> byte_buf;

    auto consume_final_limbs = [&](const u64* ptr, size_t cnt) {
        if (cnt == 0U) {
            return;
        }
        const u64 write_off = streamed_limbs;
        const size_t nbytes = cnt * sizeof(u64);
        for (size_t i = 0; i < cnt && low_limbs.size() < 8U; ++i) {
            low_limbs.push_back(ptr[i]);
        }
        const size_t tail_start = (cnt > 8U) ? (cnt - 8U) : 0U;
        for (size_t i = tail_start; i < cnt; ++i) {
            top_ring[static_cast<size_t>((streamed_limbs + i) & 7ULL)] = ptr[i];
        }
        streamed_limbs += static_cast<u64>(cnt);

        const uint8_t* raw_bytes = nullptr;
        if constexpr (std::endian::native == std::endian::little) {
            raw_bytes = reinterpret_cast<const uint8_t*>(ptr);
        } else {
            if (byte_buf.size() < nbytes) {
                byte_buf.resize(nbytes);
            }
            for (size_t i = 0; i < cnt; ++i) {
                ckpt_detail::put_u64_le(byte_buf.data() + i * 8U, ptr[i]);
            }
            raw_bytes = byte_buf.data();
        }

        std::vector<u64> w_mods;
        if (cnt >= 65536U && pool.thread_count() > 1U) {
            // Overlap linear FIBC SHA-NI (Thread 1) + disk write (Thread 2) + 24T Merkle & M1/M2!
            std::exception_ptr hash_exc;
            std::exception_ptr io_exc;
            std::thread hash_thread([&]() {
                try {
                    fibc_hasher.update(raw_bytes, nbytes);
                } catch (...) {
                    hash_exc = std::current_exception();
                }
            });
            std::thread io_thread([&]() {
                try {
                    if (bin_out) {
                        bin_out->write(reinterpret_cast<const char*>(raw_bytes),
                                       static_cast<std::streamsize>(nbytes));
                        if (!bin_out->good()) {
                            throw std::runtime_error(
                                "failed writing OOC FIBC limbs to output_tmp_path");
                        }
                    } else {
                        result_slab.write_window(write_off, ptr, cnt);
                    }
                } catch (...) {
                    io_exc = std::current_exception();
                }
            });
            std::exception_ptr main_exc;
            try {
                if (merkle) {
                    merkle->update(raw_bytes, nbytes, &pool);
                }
                w_mods = mod_limbs_multi_fast(
                    ptr, cnt, {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2}, &pool);
            } catch (...) {
                main_exc = std::current_exception();
            }
            hash_thread.join();
            io_thread.join();
            if (main_exc) {
                std::rethrow_exception(main_exc);
            }
            if (hash_exc) {
                std::rethrow_exception(hash_exc);
            }
            if (io_exc) {
                std::rethrow_exception(io_exc);
            }
            if (bin_out) {
                bin_bytes_written += static_cast<u64>(nbytes);
            }
        } else {
            fibc_hasher.update(raw_bytes, nbytes);
            if (merkle) {
                merkle->update(raw_bytes, nbytes, &pool);
            }
            w_mods = mod_limbs_multi_fast(
                ptr, cnt, {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2}, nullptr);
            if (bin_out) {
                bin_out->write(reinterpret_cast<const char*>(raw_bytes),
                               static_cast<std::streamsize>(nbytes));
                if (!bin_out->good()) {
                    throw std::runtime_error("failed writing OOC FIBC limbs to output_tmp_path");
                }
                bin_bytes_written += static_cast<u64>(nbytes);
            } else {
                result_slab.write_window(write_off, ptr, cnt);
            }
        }

        acc1 += fm1_w.mul(w_mods[0], pow1_w);
        if (acc1 >= fm1_w.p) {
            acc1 -= fm1_w.p;
        }
        pow1_w = fm1_w.mul(pow1_w, fm1_w.pow(fm1_w.r1, static_cast<u64>(cnt)));

        acc2 += fm2_w.mul(w_mods[1], pow2_w);
        if (acc2 >= fm2_w.p) {
            acc2 -= fm2_w.p;
        }
        pow2_w = fm2_w.mul(pow2_w, fm2_w.pow(fm2_w.r1, static_cast<u64>(cnt)));

        combined_peak = std::max(combined_peak, tracker->live_bytes() + bin_bytes_written);
    };

    FinalStreamSink lucas_sink;
    lucas_sink.on_limbs = [&](const u64* ptr, size_t cnt) {
        check_not_stopped();
        if (adj_carry == 0ULL && adj_borrow == 0ULL) {
            consume_final_limbs(ptr, cnt);
            return;
        }
        adj_buf.assign(ptr, ptr + cnt);
        if (adj_carry != 0ULL) {
            for (size_t i = 0; i < cnt && adj_carry != 0ULL; ++i) {
                const u64 v = adj_buf[i] + adj_carry;
                adj_carry = (v < adj_buf[i]) ? 1ULL : 0ULL;
                adj_buf[i] = v;
            }
        } else if (adj_borrow != 0ULL) {
            for (size_t i = 0; i < cnt && adj_borrow != 0ULL; ++i) {
                const u64 orig = adj_buf[i];
                adj_buf[i] = orig - adj_borrow;
                adj_borrow = (orig < adj_borrow) ? 1ULL : 0ULL;
            }
        }
        consume_final_limbs(adj_buf.data(), cnt);
    };

    SlabBigInt unused_out;
    const bool can_punch_inputs = opts.resume_path.empty();
    ooc_mul_slab(lhs_op, lk, unused_out, false, can_punch_inputs, opts, ctx, &lucas_sink);
    lhs_op.clear();
    lk.clear();

    if (adj_carry != 0ULL) {
        consume_final_limbs(&adj_carry, 1U);
        adj_carry = 0ULL;
    }
    if (adj_borrow != 0ULL) {
        throw std::underflow_error("OOC Lucas final step borrow underflow");
    }

    if (bin_out) {
        bin_out->flush();
        if (!bin_out->good()) {
            throw std::runtime_error("failed flushing OOC output_tmp_path");
        }
        bin_out->close();
    } else {
        result_slab.set_logical_limbs(streamed_limbs);
    }

    if (streamed_limbs != expected_limbs) {
        throw std::runtime_error("OOC Lucas final limb count mismatch against ExactBitlen");
    }

    const size_t top_cnt = static_cast<size_t>(std::min<u64>(streamed_limbs, 8ULL));
    std::vector<u64> top_limbs(top_cnt);
    for (size_t i = 0; i < top_cnt; ++i) {
        const u64 limb_idx = streamed_limbs - top_cnt + i;
        top_limbs[i] = top_ring[static_cast<size_t>(limb_idx & 7ULL)];
    }

    u64 actual_bitlen = 0ULL;
    if (!top_limbs.empty() && top_limbs.back() != 0ULL) {
        actual_bitlen = 64ULL * (streamed_limbs - 1ULL) +
                        static_cast<u64>(64U - static_cast<u32>(std::countl_zero(top_limbs.back())));
    }
    if (actual_bitlen != expected_bitlen) {
        throw std::runtime_error("OOC Lucas final bitlen mismatch against ExactBitlen");
    }

    const u64 exp_m1 = fast_doubling_mod_u64(target_n, STEP_WITNESS_PRIME_M1);
    const u64 exp_m2 = fast_doubling_mod_u64(target_n, STEP_WITNESS_PRIME_M2);
    const bool step_mod_ok = (acc1 == exp_m1) && (acc2 == exp_m2);
    const u64 skipped = streamed_limbs - static_cast<u64>(top_cnt);

    TitanCommittedItem item;
    item.item_index = item_index;
    item.n = target_n;
    item.engine = opts.engine_name;
    item.regime = opts.regime;
    item.bitlen = actual_bitlen;
    item.limbs = streamed_limbs;
    item.fibc_sha256 = Sha256::to_hex(fibc_hasher.finalize());
    item.boundary_sha256 = Sha256::to_hex(
        compute_boundary_sha256(target_n, actual_bitlen, streamed_limbs, low_limbs, top_limbs));
    item.low_limbs = std::move(low_limbs);
    item.top_limbs = std::move(top_limbs);
    item.sci = format_scientific_61(actual_bitlen, item.top_limbs, skipped, opts.sci_precision);
    item.parent_cassini_ok = parent_cassini_ok;
    item.step_mod_ok = step_mod_ok;
    if (merkle) {
        item.merkle_chunk_bytes = opts.merkle_chunk_bytes;
        item.merkle_root_sha256 = Sha256::to_hex(merkle->finalize());
    }

    combined_peak = std::max(combined_peak, tracker->peak_bytes());
    if (opts.format == "bin") {
        state.set_committed_bin_file(opts.output_tmp_path, streamed_limbs, std::move(tracker),
                                     combined_peak);
    } else {
        state.set_committed_ooc(std::move(result_slab), std::move(tracker), combined_peak);
    }
    return item;
}

}  // namespace detail

// Deterministic Milestone DAG builder mirroring internal/dag/planner.go priorities:
// 1. SMALL (<= 93), 2. ADD_DELTA (1..64), 3. TRIPLE (n%3==0 & n/3 planned), 4. DOUBLE/DOUBLE_ADD1.
[[nodiscard]] inline TitanDagPlan build_deterministic_dag(const std::vector<u64>& targets) {
    if (targets.empty()) {
        throw std::invalid_argument("DAG targets cannot be empty");
    }
    if (targets.size() > MAX_DAG_TARGETS) {
        throw std::invalid_argument("DAG target count exceeds MAX_DAG_TARGETS");
    }
    for (u64 t : targets) {
        if (t > MAX_SUPPORTED_INDEX) {
            throw std::invalid_argument("DAG target exceeds MAX_SUPPORTED_INDEX");
        }
    }

    std::set<u64> unique_sorted(targets.begin(), targets.end());
    struct RawNode {
        u64 n = 0;
        DagOp op = DagOp::SMALL;
        u64 parent_n = 0;
        bool has_parent = false;
        u64 delta = 0;
    };
    std::map<u64, RawNode> planned;

    std::function<void(u64)> ensure_node = [&](u64 n) {
        if (planned.contains(n)) {
            return;
        }
        if (n <= SMALL_FIB_THRESHOLD) {
            planned[n] = RawNode{n, DagOp::SMALL, 0ULL, false, 0ULL};
            return;
        }
        // Priority 2: closest already-planned predecessor p with 1 <= n - p <= 64.
        auto it = planned.lower_bound(n);
        if (it != planned.begin()) {
            --it;
            const u64 p = it->first;
            if (n > p && (n - p) <= MAX_DAG_ADD_DELTA) {
                planned[n] = RawNode{n, DagOp::ADD_DELTA, p, true, n - p};
                return;
            }
        }
        // Priority 3: TRIPLE if n % 3 == 0 and n/3 is already planned or in unique_sorted.
        if (n % 3ULL == 0ULL) {
            const u64 third = n / 3ULL;
            if (planned.contains(third) || unique_sorted.contains(third)) {
                ensure_node(third);
                planned[n] = RawNode{n, DagOp::TRIPLE, third, true, 0ULL};
                return;
            }
        }
        // Priority 4: DOUBLE / DOUBLE_ADD1 from k = n / 2.
        const u64 half = n >> 1U;
        ensure_node(half);
        planned[n] =
            RawNode{n, ((n & 1ULL) == 0ULL) ? DagOp::DOUBLE : DagOp::DOUBLE_ADD1, half, true, 0ULL};
    };

    for (u64 t : unique_sorted) {
        ensure_node(t);
    }

    // Topological order equals ascending n since every parent satisfies parent_n < n.
    TitanDagPlan plan;
    plan.nodes.reserve(planned.size());
    std::unordered_map<u64, int> n_to_id;
    n_to_id.reserve(planned.size());

    int next_id = 0;
    for (const auto& [n, rn] : planned) {
        TitanDagNode node;
        node.id = next_id;
        node.n = n;
        node.op = rn.op;
        node.parent_a = rn.has_parent ? n_to_id.at(rn.parent_n) : -1;
        node.parent_b = -1;
        node.delta = rn.delta;
        node.ref_count = 0;
        plan.nodes.push_back(std::move(node));
        n_to_id[n] = next_id;
        ++next_id;
    }

    std::vector<int> last_use(plan.nodes.size(), -1);
    for (const auto& node : plan.nodes) {
        if (node.parent_a >= 0) {
            ++plan.nodes[static_cast<size_t>(node.parent_a)].ref_count;
            last_use[static_cast<size_t>(node.parent_a)] = node.id;
        }
    }

    std::vector<bool> is_target(plan.nodes.size(), false);
    plan.target_node_ids.reserve(targets.size());
    for (u64 t : targets) {
        const int id = n_to_id.at(t);
        plan.target_node_ids.push_back(id);
        ++plan.nodes[static_cast<size_t>(id)].ref_count;
        is_target[static_cast<size_t>(id)] = true;
    }

    for (size_t id = 0; id < plan.nodes.size(); ++id) {
        if (!is_target[id] && last_use[id] >= 0) {
            plan.nodes[static_cast<size_t>(last_use[id])].free_parents.push_back(
                static_cast<int>(id));
        }
    }

    return plan;
}

[[nodiscard]] inline TitanCommittedItem compute_target_pre_challenge(
    u64 target_n,
    int item_index,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    TitanSessionState& state) {
    if (target_n > MAX_SUPPORTED_INDEX) {
        throw std::invalid_argument("target_n exceeds MAX_SUPPORTED_INDEX");
    }
    if (target_n > SMALL_FIB_THRESHOLD &&
        (opts.regime == "R3" || !opts.checkpoint_dir.empty() || !opts.resume_path.empty())) {
        // Keep 100%_RAM R3 plans (e.g., F(100B) with B_leaf=1.50 GiB <= 45 GiB RAM, no checkpoint)
        // on the 24T parallel 100%-RAM path with zero disk spill (PeakDiskBytes == 0).
        bool force_ooc_disk = !opts.checkpoint_dir.empty() || !opts.resume_path.empty() ||
                              (!opts.spill_dir.empty() && opts.leaf_limbs <= 4096ULL);
        if (!force_ooc_disk && opts.regime == "R3") {
            const u64 bl = estimate_fib_bitlen_exact(target_n);
            const u64 full_limbs = (bl == 0ULL) ? 0ULL : ((bl - 1ULL) / 64ULL + 1ULL);
            const u64 parent_limbs = full_limbs / 2ULL + 2ULL;
            ToomPlanRequest req;
            req.operand_limbs = parent_limbs;
            req.leaf_limbs = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
            req.ram_avail_bytes =
                std::max<u64>(opts.ram_budget_bytes + OOC_OS_RAM_MARGIN_BYTES, 16ULL << 30U);
            req.phys_free_bytes = 2048ULL << 30U;
            req.compact_mode = opts.compact_mode.empty() ? "auto" : opts.compact_mode;
            req.gpu_garner = (opts.engine_name == "cuda");
            try {
                const ToomPlan plan = solve_optimal_toom_chain(req);
                force_ooc_disk = (plan.ram_mode != "100%_RAM");
            } catch (const std::exception&) {
                force_ooc_disk = true;
            }
        }
        if (force_ooc_disk) {
            return detail::compute_target_ooc_pre_challenge(target_n, item_index, opts, pool, state);
        }
    }
    state.release();
    const auto t_start = std::chrono::steady_clock::now();

    HugeU64Vec result;
    bool parent_cassini_ok = true;

    if (target_n == 0ULL) {
        result.clear();
    } else if (target_n <= SMALL_FIB_THRESHOLD) {
        result = HugeU64Vec::alloc_uninit(1U);
        result[0] = detail::fib_small_u64(target_n);
    } else {
        const u64 k = target_n >> 1U;
        auto [fk, fk1] = detail::compute_fib_pair_v3_huge(k, opts, pool, t_start);
        parent_cassini_ok = detail::check_parent_cassini_m1_raw(
            k, fk.data(), fk.size(), fk1.data(), fk1.size(), &pool);
        if (opts.progress_cb) {
            const auto now = std::chrono::steady_clock::now();
            const u64 ms = static_cast<u64>(
                std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
            opts.progress_cb("final_lucas", 1ULL, 1ULL, ms);
        }
        result = detail::lucas_final_one_product_huge(target_n, std::move(fk), std::move(fk1), opts,
                                                      pool);
    }

    std::unique_ptr<std::ofstream> bin_out;
    if (opts.format == "bin") {
        if (opts.output_tmp_path.empty()) {
            throw std::invalid_argument("format == bin requires non-empty output_tmp_path");
        }
        bin_out = std::make_unique<std::ofstream>(opts.output_tmp_path,
                                                  std::ios::binary | std::ios::trunc);
        if (!bin_out->good()) {
            throw std::runtime_error("unable to open output_tmp_path for writing");
        }
    }

    TitanCommittedItem item = detail::commit_limbs_single_pass(
        target_n, item_index, parent_cassini_ok, result.data(), result.size(), opts, bin_out.get(),
        nullptr, &pool);
    state.set_committed_fast_limbs(std::move(result));
    return item;
}

[[nodiscard]] inline std::vector<u64> evaluate_challenge_residues_and_release(
    const std::vector<u64>& challenge_primes,
    TitanSessionState& state,
    ThreadPool* pool = nullptr) {
    if (challenge_primes.size() < MIN_CHALLENGE_PRIMES ||
        challenge_primes.size() > MAX_CHALLENGE_PRIMES) {
        state.release();
        throw std::invalid_argument("challenge_primes count must be in [16, 32]");
    }
    for (u64 p : challenge_primes) {
        if (p < MIN_CHALLENGE_PRIME || p >= MAX_CHALLENGE_PRIME_EXCL) {
            state.release();
            throw std::invalid_argument("challenge prime must be in [2^62, 2^63)");
        }
    }

    const size_t k = challenge_primes.size();
    std::vector<u64> residues(k, 0ULL);

    if (!state.has_ooc_slab() && state.bin_tmp_path().empty()) {
        if (state.has_fast_limbs()) {
            const auto& fl = state.fast_limbs();
            residues = detail::mod_limbs_multi_fast(fl.data(), fl.size(), challenge_primes, pool);
        } else {
            const auto& limbs = state.committed_limbs();
            residues = detail::mod_limbs_multi_fast(limbs.data(), limbs.size(), challenge_primes,
                                                    pool);
        }
        state.release();
        return residues;
    }

    std::vector<detail::FastMod63> mods;
    mods.reserve(k);
    std::vector<u64> pow_off(k, 1ULL);
    for (size_t j = 0; j < k; ++j) {
        mods.emplace_back(challenge_primes[j]);
    }

    // Zero-DIVQ 24T streaming LSW->MSW Montgomery reduction for OOC slab / .fibc.tmp paths.
    auto reduce_chunk_par = [&](const u64* ptr, size_t cnt, bool has_more) {
        const auto chunk_res = detail::mod_limbs_multi_fast(ptr, cnt, challenge_primes, pool);
        for (size_t j = 0; j < k; ++j) {
            const detail::FastMod63& fm = mods[j];
            residues[j] += fm.mul(chunk_res[j], pow_off[j]);
            if (residues[j] >= fm.p) {
                residues[j] -= fm.p;
            }
            if (has_more) {
                pow_off[j] = fm.mul(pow_off[j], fm.pow(fm.r1, static_cast<u64>(cnt)));
            }
        }
    };

    if (state.has_ooc_slab()) {
        SlabBigInt& slab = state.ooc_slab();
        const u64 total = slab.size_limbs();
        if (total > 0ULL) {
            const size_t w = static_cast<size_t>(
                std::min<u64>(static_cast<u64>(STREAM_WINDOW_LIMBS), total));
            HugeU64Vec buf = HugeU64Vec::alloc_uninit(w);
            for (u64 off = 0; off < total; off += w) {
                const size_t batch =
                    static_cast<size_t>(std::min<u64>(static_cast<u64>(w), total - off));
                slab.read_window(off, buf.data(), batch);
                reduce_chunk_par(buf.data(), batch, off + batch < total);
                slab.punch_consumed_prefix_limbs(off + batch);
            }
        }
        slab.clear();
        if (state.ooc_tracker() != nullptr && state.ooc_tracker()->live_bytes() != 0ULL) {
            state.release();
            throw std::runtime_error("D-08 violation: non-zero live slab bytes after challenge");
        }
    } else {
        std::ifstream ifs(state.bin_tmp_path(), std::ios::binary);
        if (!ifs.good()) {
            state.release();
            throw std::runtime_error("unable to re-read committed .fibc.tmp for challenge");
        }
        ifs.seekg(24);
        const u64 total = state.bin_tmp_limbs();
        if (total > 0ULL) {
            const size_t chunk_limbs = static_cast<size_t>(
                std::min<u64>(static_cast<u64>(STREAM_WINDOW_LIMBS), total));
            HugeU64Vec buf = HugeU64Vec::alloc_uninit(chunk_limbs);
            std::vector<uint8_t> raw;
            if constexpr (std::endian::native != std::endian::little) {
                raw.resize(chunk_limbs * 8U);
            }
            for (u64 off = 0; off < total; off += chunk_limbs) {
                const size_t batch =
                    static_cast<size_t>(std::min<u64>(static_cast<u64>(chunk_limbs), total - off));
                if constexpr (std::endian::native == std::endian::little) {
                    ifs.read(reinterpret_cast<char*>(buf.data()),
                             static_cast<std::streamsize>(batch * 8U));
                } else {
                    ifs.read(reinterpret_cast<char*>(raw.data()),
                             static_cast<std::streamsize>(batch * 8U));
                }
                if (!ifs.good()) {
                    state.release();
                    throw std::runtime_error("truncated read on .fibc.tmp during challenge");
                }
                if constexpr (std::endian::native != std::endian::little) {
                    for (size_t i = 0; i < batch; ++i) {
                        buf[i] = ckpt_detail::get_u64_le(raw.data() + i * 8U);
                    }
                }
                reduce_chunk_par(buf.data(), batch, off + batch < total);
            }
        }
        if (state.ooc_tracker() != nullptr && state.ooc_tracker()->live_bytes() != 0ULL) {
            state.release();
            throw std::runtime_error("D-08 violation: non-zero live slab bytes in bin mode");
        }
    }

    state.release();
    return residues;
}

inline void execute_dag_session(
    const std::vector<u64>& targets,
    const TitanDagPlan* optional_dag,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    const std::function<std::vector<u64>(const TitanCommittedItem&)>& on_commit_get_challenge,
    const std::function<void(int, const std::vector<u64>&)>& on_proof,
    u64* out_peak_disk_bytes = nullptr) {
    if (targets.empty()) {
        throw std::invalid_argument("targets cannot be empty");
    }

    u64 total_bin_bytes = 0ULL;

    // Single-target fast path avoids storing pairs in DAG table (minimal RAM for F(100B) & full R3 OOC).
    if (targets.size() == 1 && optional_dag == nullptr) {
        TitanSessionState state;
        const TitanCommittedItem item =
            compute_target_pre_challenge(targets[0], 0, opts, pool, state);
        if (opts.format == "bin") {
            total_bin_bytes = 24ULL + item.limbs * 8ULL;
        }
        const std::vector<u64> primes = on_commit_get_challenge(item);
        const std::vector<u64> residues =
            evaluate_challenge_residues_and_release(primes, state, &pool);
        on_proof(0, residues);

        // D-08 auto-purge checkpoint directories on complete success unless keep_checkpoints opt-in
        if (!opts.keep_checkpoints) {
            if (!opts.checkpoint_dir.empty()) {
                purge_checkpoint_dir(opts.checkpoint_dir);
            }
            if (!opts.resume_path.empty() && opts.resume_path != opts.checkpoint_dir) {
                purge_checkpoint_dir(opts.resume_path);
            }
        }
        if (out_peak_disk_bytes != nullptr) {
            *out_peak_disk_bytes = std::max(total_bin_bytes, state.peak_disk_bytes());
        }
        return;
    }

    TitanDagPlan local_plan;
    const TitanDagPlan* plan = optional_dag;
    if (plan == nullptr) {
        local_plan = build_deterministic_dag(targets);
        plan = &local_plan;
    }

    if (plan->target_node_ids.size() != targets.size()) {
        throw std::invalid_argument("DAG target_node_ids length mismatch");
    }

    // Determine which nodes are needed as parents (requiring the pair (F(n), F(n+1))).
    std::vector<bool> needed_as_parent(plan->nodes.size(), false);
    for (const auto& node : plan->nodes) {
        if (node.parent_a >= 0) {
            if (node.parent_a >= node.id ||
                static_cast<size_t>(node.parent_a) >= plan->nodes.size()) {
                throw std::invalid_argument("DAG parent_a out of topological bounds");
            }
            needed_as_parent[static_cast<size_t>(node.parent_a)] = true;
        }
    }

    struct NodeVal {
        std::vector<u64> fn;
        std::vector<u64> fn1;
        bool has_pair = false;
        bool parent_cassini_ok = true;
    };
    std::vector<NodeVal> vals(plan->nodes.size());

    const auto t_start = std::chrono::steady_clock::now();
    const u64 total_nodes = static_cast<u64>(plan->nodes.size());

    for (size_t idx = 0; idx < plan->nodes.size(); ++idx) {
        detail::check_not_stopped();
        const TitanDagNode& node = plan->nodes[idx];
        if (opts.progress_cb) {
            const auto now = std::chrono::steady_clock::now();
            const u64 ms = static_cast<u64>(
                std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
            opts.progress_cb("dag_node", static_cast<u64>(idx + 1), total_nodes, ms);
        }

        NodeVal& dst = vals[idx];
        const bool need_pair = needed_as_parent[idx];

        if (node.op == DagOp::SMALL) {
            auto [f0, f1] = detail::fib_pair_small(node.n);
            dst.fn = std::move(f0);
            if (need_pair) {
                dst.fn1 = std::move(f1);
                dst.has_pair = true;
            }
            dst.parent_cassini_ok = true;
        } else if (node.op == DagOp::ADD_DELTA) {
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            std::vector<u64> a = p.fn;
            std::vector<u64> b = p.fn1;
            for (u64 d = 0; d < node.delta; ++d) {
                std::vector<u64> c = detail::add_big(a, b);
                a = std::move(b);
                b = std::move(c);
            }
            dst.fn = std::move(a);
            if (need_pair) {
                dst.fn1 = std::move(b);
                dst.has_pair = true;
            }
            dst.parent_cassini_ok = p.parent_cassini_ok;
        } else if (node.op == DagOp::TRIPLE) {
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            const u64 k = plan->nodes[static_cast<size_t>(node.parent_a)].n;
            dst.parent_cassini_ok = detail::check_parent_cassini_m1(k, p.fn, p.fn1);
            // F(3k) = F(k) * (5 * F(k)^2 + 3 * (-1)^k)
            const std::vector<u64> a = detail::mul_big(p.fn, p.fn, true, opts, pool);
            std::vector<u64> five_a = detail::mul_u64_big(a, 5ULL);
            if ((k & 1ULL) == 0ULL) {
                detail::add_u64_inplace(five_a, 3ULL);
            } else {
                detail::sub_u64_inplace(five_a, 3ULL);
            }
            dst.fn = detail::mul_big(p.fn, five_a, false, opts, pool);
            if (need_pair) {
                // F(3k+1) = F(2k+1)*F(k+1) + F(2k)*F(k)
                const std::vector<u64> b = detail::mul_big(p.fn1, p.fn1, true, opts, pool);
                const std::vector<u64> f2k1 = detail::add_big(b, a);
                std::vector<u64> two_b = detail::shl1_big(b);
                std::vector<u64> three_a = detail::mul_u64_big(a, 3ULL);
                std::vector<u64> f2k;
                if ((k & 1ULL) != 0ULL) {
                    detail::add_u64_inplace(two_b, 2ULL);
                    f2k = detail::sub_big(two_b, three_a);
                } else {
                    detail::add_u64_inplace(three_a, 2ULL);
                    f2k = detail::sub_big(two_b, three_a);
                }
                const std::vector<u64> t1 = detail::mul_big(f2k1, p.fn1, false, opts, pool);
                const std::vector<u64> t2 = detail::mul_big(f2k, p.fn, false, opts, pool);
                dst.fn1 = detail::add_big(t1, t2);
                dst.has_pair = true;
            }
        } else {
            // DagOp::DOUBLE or DagOp::DOUBLE_ADD1
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            const u64 k = plan->nodes[static_cast<size_t>(node.parent_a)].n;
            dst.parent_cassini_ok = detail::check_parent_cassini_m1(k, p.fn, p.fn1);
            if (!need_pair) {
                dst.fn = detail::lucas_final_one_product_huge(
                             node.n, HugeU64Vec::from_vector(p.fn), HugeU64Vec::from_vector(p.fn1),
                             opts, pool)
                             .to_vector();
            } else {
                HugeU64Vec f2k_h;
                HugeU64Vec f2k1_h;
                detail::takahashi_v3_double_pair_huge(k, p.fn.data(), p.fn.size(), p.fn1.data(),
                                                      p.fn1.size(), f2k_h, f2k1_h, opts, pool);
                std::vector<u64> f2k = f2k_h.to_vector();
                std::vector<u64> f2k1 = f2k1_h.to_vector();
                if (node.op == DagOp::DOUBLE) {
                    dst.fn = std::move(f2k);
                    dst.fn1 = std::move(f2k1);
                } else {
                    std::vector<u64> f2k2 = detail::add_big(f2k1, f2k);
                    dst.fn = std::move(f2k1);
                    dst.fn1 = std::move(f2k2);
                }
                dst.has_pair = true;
            }
        }

        // Release dead non-target parents immediately.
        for (int dead_id : node.free_parents) {
            if (dead_id >= 0 && static_cast<size_t>(dead_id) < vals.size()) {
                vals[static_cast<size_t>(dead_id)].fn.clear();
                vals[static_cast<size_t>(dead_id)].fn.shrink_to_fit();
                vals[static_cast<size_t>(dead_id)].fn1.clear();
                vals[static_cast<size_t>(dead_id)].fn1.shrink_to_fit();
                vals[static_cast<size_t>(dead_id)].has_pair = false;
            }
        }
    }

    // Track remaining target references per node so target memory is freed as soon as last used.
    std::vector<int> remaining_target_uses(plan->nodes.size(), 0);
    for (int nid : plan->target_node_ids) {
        if (nid < 0 || static_cast<size_t>(nid) >= plan->nodes.size()) {
            throw std::invalid_argument("DAG target_node_id out of bounds");
        }
        ++remaining_target_uses[static_cast<size_t>(nid)];
    }

    std::unique_ptr<std::ofstream> bin_out;
    if (opts.format == "bin") {
        if (opts.output_tmp_path.empty()) {
            throw std::invalid_argument("format == bin requires non-empty output_tmp_path");
        }
        bin_out = std::make_unique<std::ofstream>(opts.output_tmp_path,
                                                  std::ios::binary | std::ios::trunc);
        if (!bin_out->good()) {
            throw std::runtime_error("unable to open output_tmp_path for writing");
        }
    }

    for (size_t item_idx = 0; item_idx < targets.size(); ++item_idx) {
        const int nid = plan->target_node_ids[item_idx];
        NodeVal& nv = vals[static_cast<size_t>(nid)];
        --remaining_target_uses[static_cast<size_t>(nid)];
        const bool last_use = (remaining_target_uses[static_cast<size_t>(nid)] == 0);

        TitanCommittedItem item = detail::commit_limbs_single_pass(
            targets[item_idx], static_cast<int>(item_idx), nv.parent_cassini_ok, nv.fn, opts,
            bin_out.get(), &total_bin_bytes, &pool);

        TitanSessionState item_state;
        if (last_use) {
            item_state.set_committed_limbs(std::move(nv.fn));
            nv.fn.clear();
            nv.fn.shrink_to_fit();
            nv.fn1.clear();
            nv.fn1.shrink_to_fit();
        } else {
            item_state.set_committed_limbs(nv.fn);
        }

        const std::vector<u64> primes = on_commit_get_challenge(item);
        const std::vector<u64> residues =
            evaluate_challenge_residues_and_release(primes, item_state, &pool);
        on_proof(static_cast<int>(item_idx), residues);
    }

    if (out_peak_disk_bytes != nullptr) {
        *out_peak_disk_bytes = total_bin_bytes;
    }
}

// ---------------------------------------------------------------------------
// Zero-dependency JSONL v4 parser/serializer & shared stdio-v4 worker runner
// Shared identically by fibtitan-cpu (T1.5) and fibtitan-cuda (T1.7).
// ---------------------------------------------------------------------------
namespace jsonl {

struct Value;
using Object = std::map<std::string, Value>;
using Array = std::vector<Value>;

struct Value {
    std::variant<std::nullptr_t, bool, i64, u64, std::string, Array, Object> data{nullptr};

    [[nodiscard]] bool is_object() const noexcept { return std::holds_alternative<Object>(data); }
    [[nodiscard]] bool is_array() const noexcept { return std::holds_alternative<Array>(data); }
    [[nodiscard]] bool is_string() const noexcept {
        return std::holds_alternative<std::string>(data);
    }
    [[nodiscard]] bool is_bool() const noexcept { return std::holds_alternative<bool>(data); }
    [[nodiscard]] bool is_u64() const noexcept { return std::holds_alternative<u64>(data); }
    [[nodiscard]] bool is_i64() const noexcept { return std::holds_alternative<i64>(data); }

    [[nodiscard]] const Object& as_object() const { return std::get<Object>(data); }
    [[nodiscard]] const Array& as_array() const { return std::get<Array>(data); }
    [[nodiscard]] const std::string& as_string() const { return std::get<std::string>(data); }
    [[nodiscard]] bool as_bool() const { return std::get<bool>(data); }

    [[nodiscard]] u64 as_u64() const {
        if (is_u64()) {
            return std::get<u64>(data);
        }
        if (is_i64() && std::get<i64>(data) >= 0) {
            return static_cast<u64>(std::get<i64>(data));
        }
        throw std::invalid_argument("expected non-negative JSON integer");
    }

    [[nodiscard]] i64 as_i64() const {
        if (is_i64()) {
            return std::get<i64>(data);
        }
        if (is_u64() && std::get<u64>(data) <= static_cast<u64>(std::numeric_limits<i64>::max())) {
            return static_cast<i64>(std::get<u64>(data));
        }
        throw std::invalid_argument("expected signed JSON integer");
    }
};

class Parser {
public:
    explicit Parser(std::string_view src) noexcept : src_(src) {}

    [[nodiscard]] Value parse_root() {
        skip_ws();
        Value v = parse_value(0);
        skip_ws();
        if (pos_ != src_.size()) {
            throw std::invalid_argument("unexpected trailing characters in JSON line");
        }
        return v;
    }

private:
    static constexpr int MAX_DEPTH = 16;

    void skip_ws() noexcept {
        while (pos_ < src_.size()) {
            const char c = src_[pos_];
            if (c == ' ' || c == '\t' || c == '\r' || c == '\n') {
                ++pos_;
            } else {
                break;
            }
        }
    }

    Value parse_value(int depth) {
        if (depth > MAX_DEPTH) {
            throw std::invalid_argument("JSON nesting depth exceeded");
        }
        skip_ws();
        if (pos_ >= src_.size()) {
            throw std::invalid_argument("unexpected end of JSON input");
        }
        const char c = src_[pos_];
        if (c == '{') {
            return parse_object(depth + 1);
        }
        if (c == '[') {
            return parse_array(depth + 1);
        }
        if (c == '"') {
            return Value{parse_string()};
        }
        if (c == 't') {
            expect_literal("true");
            return Value{true};
        }
        if (c == 'f') {
            expect_literal("false");
            return Value{false};
        }
        if (c == 'n') {
            expect_literal("null");
            return Value{nullptr};
        }
        if (c == '-' || (c >= '0' && c <= '9')) {
            return parse_number();
        }
        throw std::invalid_argument("invalid JSON token");
    }

    void expect_literal(std::string_view lit) {
        if (src_.substr(pos_, lit.size()) != lit) {
            throw std::invalid_argument("malformed JSON literal");
        }
        pos_ += lit.size();
    }

    std::string parse_string() {
        if (pos_ >= src_.size() || src_[pos_] != '"') {
            throw std::invalid_argument("expected JSON string");
        }
        ++pos_;
        std::string out;
        while (pos_ < src_.size()) {
            const char c = src_[pos_++];
            if (c == '"') {
                return out;
            }
            if (c == '\\') {
                if (pos_ >= src_.size()) {
                    throw std::invalid_argument("unterminated JSON escape");
                }
                const char esc = src_[pos_++];
                switch (esc) {
                    case '"': out.push_back('"'); break;
                    case '\\': out.push_back('\\'); break;
                    case '/': out.push_back('/'); break;
                    case 'b': out.push_back('\b'); break;
                    case 'f': out.push_back('\f'); break;
                    case 'n': out.push_back('\n'); break;
                    case 'r': out.push_back('\r'); break;
                    case 't': out.push_back('\t'); break;
                    default: throw std::invalid_argument("unsupported JSON escape sequence");
                }
            } else if (static_cast<unsigned char>(c) < 0x20U) {
                throw std::invalid_argument("unescaped control character in JSON string");
            } else {
                out.push_back(c);
            }
        }
        throw std::invalid_argument("unterminated JSON string");
    }

    Value parse_number() {
        bool neg = false;
        if (src_[pos_] == '-') {
            neg = true;
            ++pos_;
        }
        if (pos_ >= src_.size() || src_[pos_] < '0' || src_[pos_] > '9') {
            throw std::invalid_argument("malformed JSON number");
        }
        u64 val = 0ULL;
        const size_t start = pos_;
        while (pos_ < src_.size() && src_[pos_] >= '0' && src_[pos_] <= '9') {
            const u64 digit = static_cast<u64>(src_[pos_++] - '0');
            if (val > (std::numeric_limits<u64>::max() - digit) / 10ULL) {
                throw std::invalid_argument("JSON integer overflow");
            }
            val = val * 10ULL + digit;
        }
        if (pos_ - start > 1 && src_[start] == '0') {
            throw std::invalid_argument("leading zero in JSON number");
        }
        if (pos_ < src_.size() && (src_[pos_] == '.' || src_[pos_] == 'e' || src_[pos_] == 'E')) {
            throw std::invalid_argument("floating-point numbers not permitted in IPC v4");
        }
        if (neg) {
            if (val > static_cast<u64>(std::numeric_limits<i64>::max()) + 1ULL) {
                throw std::invalid_argument("negative JSON integer underflow");
            }
            return Value{static_cast<i64>(-static_cast<i128>(val))};
        }
        return Value{val};
    }

    Value parse_array(int depth) {
        ++pos_;  // '['
        Array arr;
        skip_ws();
        if (pos_ < src_.size() && src_[pos_] == ']') {
            ++pos_;
            return Value{std::move(arr)};
        }
        while (true) {
            arr.push_back(parse_value(depth));
            skip_ws();
            if (pos_ >= src_.size()) {
                throw std::invalid_argument("unterminated JSON array");
            }
            if (src_[pos_] == ']') {
                ++pos_;
                return Value{std::move(arr)};
            }
            if (src_[pos_] != ',') {
                throw std::invalid_argument("expected ',' or ']' in JSON array");
            }
            ++pos_;
        }
    }

    Value parse_object(int depth) {
        ++pos_;  // '{'
        Object obj;
        skip_ws();
        if (pos_ < src_.size() && src_[pos_] == '}') {
            ++pos_;
            return Value{std::move(obj)};
        }
        while (true) {
            skip_ws();
            std::string key = parse_string();
            skip_ws();
            if (pos_ >= src_.size() || src_[pos_] != ':') {
                throw std::invalid_argument("expected ':' after JSON object key");
            }
            ++pos_;
            Value val = parse_value(depth);
            obj.insert_or_assign(std::move(key), std::move(val));
            skip_ws();
            if (pos_ >= src_.size()) {
                throw std::invalid_argument("unterminated JSON object");
            }
            if (src_[pos_] == '}') {
                ++pos_;
                return Value{std::move(obj)};
            }
            if (src_[pos_] != ',') {
                throw std::invalid_argument("expected ',' or '}' in JSON object");
            }
            ++pos_;
        }
    }

    std::string_view src_;
    size_t pos_{0};
};

[[nodiscard]] inline std::string escape_json_string(std::string_view s) {
    std::string out;
    out.reserve(s.size() + 2);
    out.push_back('"');
    for (char c : s) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (static_cast<unsigned char>(c) < 0x20U) {
                    out.push_back(' ');
                } else {
                    out.push_back(c);
                }
                break;
        }
    }
    out.push_back('"');
    return out;
}

inline void write_u64_array(std::ostream& os, const std::vector<u64>& xs) {
    os << '[';
    for (size_t i = 0; i < xs.size(); ++i) {
        if (i > 0) {
            os << ',';
        }
        os << xs[i];
    }
    os << ']';
}

enum class ReadStatus { OK, END_OF_STREAM, TOO_LONG };

[[nodiscard]] inline ReadStatus read_bounded_line(std::istream& in,
                                                  std::string& out,
                                                  size_t max_bytes = MAX_JSONL_LINE_BYTES) {
    out.clear();
    char ch = '\0';
    bool got_any = false;
    while (in.get(ch)) {
        got_any = true;
        if (ch == '\n') {
            if (!out.empty() && out.back() == '\r') {
                out.pop_back();
            }
            return ReadStatus::OK;
        }
        if (out.size() >= max_bytes) {
            return ReadStatus::TOO_LONG;
        }
        out.push_back(ch);
    }
    if (!got_any) {
        return ReadStatus::END_OF_STREAM;
    }
    if (!out.empty() && out.back() == '\r') {
        out.pop_back();
    }
    return ReadStatus::OK;
}

inline void emit_error(std::ostream& out, std::string_view msg) {
    out << "{\"type\":\"ERROR\",\"protocol_version\":4,\"message\":" << escape_json_string(msg)
        << "}\n"
        << std::flush;
}

inline void emit_progress(std::ostream& out,
                          std::ostream& err_log,
                          const std::string& phase,
                          u64 step,
                          u64 total_steps,
                          u64 elapsed_ms) {
    out << "{\"type\":\"PROGRESS\",\"protocol_version\":4,\"phase\":"
        << escape_json_string(phase) << ",\"step\":" << step << ",\"total_steps\":" << total_steps
        << ",\"elapsed_ms\":" << elapsed_ms << "}\n"
        << std::flush;
    err_log << "[worker] phase=" << phase << " step=" << step << "/" << total_steps
            << " elapsed=" << elapsed_ms << "ms\n"
            << std::flush;
}

inline void emit_commit_item(std::ostream& out, const TitanCommittedItem& item) {
    out << "{\"type\":\"COMMIT_ITEM\",\"protocol_version\":4"
        << ",\"item_index\":" << item.item_index << ",\"n\":" << item.n
        << ",\"engine\":" << escape_json_string(item.engine)
        << ",\"regime\":" << escape_json_string(item.regime) << ",\"bitlen\":" << item.bitlen
        << ",\"limbs\":" << item.limbs
        << ",\"fibc_sha256\":" << escape_json_string(item.fibc_sha256)
        << ",\"boundary_sha256\":" << escape_json_string(item.boundary_sha256)
        << ",\"low_limbs\":";
    write_u64_array(out, item.low_limbs);
    out << ",\"top_limbs\":";
    write_u64_array(out, item.top_limbs);
    out << ",\"sci\":" << escape_json_string(item.sci)
        << ",\"parent_cassini_ok\":" << (item.parent_cassini_ok ? "true" : "false")
        << ",\"step_mod_ok\":" << (item.step_mod_ok ? "true" : "false");
    if (item.merkle_chunk_bytes > 0ULL && !item.merkle_root_sha256.empty()) {
        out << ",\"merkle_chunk_bytes\":" << item.merkle_chunk_bytes
            << ",\"merkle_root_sha256\":" << escape_json_string(item.merkle_root_sha256);
    }
    out << "}\n" << std::flush;
}

inline void emit_proof_item(std::ostream& out, int item_index, const std::vector<u64>& residues) {
    out << "{\"type\":\"PROOF_ITEM\",\"protocol_version\":4,\"item_index\":" << item_index
        << ",\"residues\":";
    write_u64_array(out, residues);
    out << "}\n" << std::flush;
}

inline void emit_done(std::ostream& out,
                      size_t items_completed,
                      u64 peak_disk_bytes,
                      u64 ram_peak_bytes) {
    out << "{\"type\":\"DONE\",\"protocol_version\":4,\"items_completed\":" << items_completed
        << ",\"peak_disk_bytes\":" << peak_disk_bytes << ",\"ram_peak_bytes\":" << ram_peak_bytes
        << "}\n"
        << std::flush;
}

[[nodiscard]] inline DagOp parse_dag_op(const std::string& s) {
    if (s == "SMALL") {
        return DagOp::SMALL;
    }
    if (s == "ADD_DELTA") {
        return DagOp::ADD_DELTA;
    }
    if (s == "TRIPLE") {
        return DagOp::TRIPLE;
    }
    if (s == "DOUBLE") {
        return DagOp::DOUBLE;
    }
    if (s == "DOUBLE_ADD1") {
        return DagOp::DOUBLE_ADD1;
    }
    throw std::invalid_argument("unknown DAG op: " + s);
}

[[nodiscard]] inline TitanDagPlan parse_dag_payload(const Object& obj) {
    TitanDagPlan plan;
    const auto it_nodes = obj.find("nodes");
    const auto it_tids = obj.find("target_node_ids");
    if (it_nodes == obj.end() || !it_nodes->second.is_array() || it_tids == obj.end() ||
        !it_tids->second.is_array()) {
        throw std::invalid_argument("INIT.dag requires nodes and target_node_ids arrays");
    }
    for (const auto& nv : it_nodes->second.as_array()) {
        if (!nv.is_object()) {
            throw std::invalid_argument("INIT.dag node must be an object");
        }
        const auto& no = nv.as_object();
        TitanDagNode node;
        node.id = static_cast<int>(no.at("id").as_i64());
        node.n = no.at("n").as_u64();
        node.op = parse_dag_op(no.at("op").as_string());
        if (const auto it = no.find("parent_a"); it != no.end()) {
            node.parent_a = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("parent_b"); it != no.end()) {
            node.parent_b = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("delta"); it != no.end()) {
            node.delta = it->second.as_u64();
        }
        if (const auto it = no.find("ref_count"); it != no.end()) {
            node.ref_count = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("free_parents"); it != no.end() && it->second.is_array()) {
            for (const auto& fp : it->second.as_array()) {
                node.free_parents.push_back(static_cast<int>(fp.as_i64()));
            }
        }
        plan.nodes.push_back(std::move(node));
    }
    for (const auto& tid : it_tids->second.as_array()) {
        plan.target_node_ids.push_back(static_cast<int>(tid.as_i64()));
    }
    return plan;
}

}  // namespace jsonl

// Generic IPC JSONL v4 worker loop shared identically by fibtitan-cpu and fibtitan-cuda.
inline int run_worker_stdio_v4(
    std::istream& in,
    std::ostream& out,
    std::ostream& err_log,
    const std::string& engine_name,
    const std::function<LeafMulHook(const TitanEvalOptions&, ThreadPool&)>& hook_factory) {
    std::string bin_cleanup_path;
    struct TmpCleanupGuard {
        std::string* path;
        bool armed = true;
        ~TmpCleanupGuard() noexcept {
            if (armed && path != nullptr && !path->empty()) {
                std::remove(path->c_str());
            }
        }
    } tmp_guard{&bin_cleanup_path, true};

    try {
        std::string line;
        const auto init_status = jsonl::read_bounded_line(in, line);
        if (init_status == jsonl::ReadStatus::END_OF_STREAM) {
            jsonl::emit_error(out, "empty stdin: expected INIT message");
            return 1;
        }
        if (init_status == jsonl::ReadStatus::TOO_LONG) {
            jsonl::emit_error(out, "INIT line exceeds MaxLineBytes (4096)");
            return 1;
        }

        const jsonl::Value init_val = jsonl::Parser(line).parse_root();
        if (!init_val.is_object()) {
            jsonl::emit_error(out, "INIT message must be a JSON object");
            return 1;
        }
        const auto& init_obj = init_val.as_object();

        const auto it_type = init_obj.find("type");
        const auto it_ver = init_obj.find("protocol_version");
        if (it_type == init_obj.end() || !it_type->second.is_string() ||
            it_type->second.as_string() != "INIT") {
            jsonl::emit_error(out, "first message must have type == INIT");
            return 1;
        }
        if (it_ver == init_obj.end() || it_ver->second.as_u64() != 4ULL) {
            jsonl::emit_error(out, "protocol_version must be 4");
            return 1;
        }

        TitanEvalOptions opts;
        opts.engine_name = engine_name;

        if (const auto it = init_obj.find("mode"); it != init_obj.end()) {
            const std::string& m = it->second.as_string();
            if (m != "calc" && m != "list") {
                throw std::invalid_argument("INIT.mode must be calc or list");
            }
        }

        const auto it_targets = init_obj.find("targets");
        if (it_targets == init_obj.end() || !it_targets->second.is_array() ||
            it_targets->second.as_array().empty()) {
            throw std::invalid_argument("INIT.targets must be a non-empty array");
        }
        std::vector<u64> targets;
        targets.reserve(it_targets->second.as_array().size());
        for (const auto& tv : it_targets->second.as_array()) {
            const u64 t = tv.as_u64();
            if (t > MAX_SUPPORTED_INDEX) {
                throw std::invalid_argument("INIT target exceeds MAX_SUPPORTED_INDEX");
            }
            targets.push_back(t);
        }

        if (const auto it = init_obj.find("format"); it != init_obj.end()) {
            opts.format = it->second.as_string();
            if (opts.format != "sci" && opts.format != "bin" && opts.format != "none") {
                throw std::invalid_argument("INIT.format must be sci, bin, or none");
            }
        }
        if (const auto it = init_obj.find("sci_precision"); it != init_obj.end()) {
            opts.sci_precision = static_cast<int>(it->second.as_u64());
            if (opts.sci_precision < MIN_SCI_PRECISION || opts.sci_precision > MAX_SCI_PRECISION) {
                throw std::invalid_argument("INIT.sci_precision must be in [1, 34]");
            }
        }
        if (const auto it = init_obj.find("punch_hole"); it != init_obj.end()) {
            opts.punch_hole = it->second.as_bool();
        }
        if (const auto it = init_obj.find("leaf_limbs"); it != init_obj.end()) {
            const u64 ll = it->second.as_u64();
            if (ll > 0ULL && ll < 32ULL) {
                throw std::invalid_argument("INIT.leaf_limbs must be 0 or >= 32");
            }
            if (ll >= 32ULL) {
                opts.leaf_limbs = ll;
            }
        }
        if (const auto it = init_obj.find("regime"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.regime = it->second.as_string();
        }
        if (const auto it = init_obj.find("ram_budget_bytes"); it != init_obj.end()) {
            const u64 rb = it->second.as_u64();
            if (rb > 0ULL) {
                opts.ram_budget_bytes = rb;
            }
        }
        if (const auto it = init_obj.find("compact_mode"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.compact_mode = it->second.as_string();
        }
        if (const auto it = init_obj.find("output_tmp_path"); it != init_obj.end()) {
            opts.output_tmp_path = it->second.as_string();
        }
        if (opts.format == "bin") {
            if (opts.output_tmp_path.empty()) {
                throw std::invalid_argument("INIT.format == bin requires non-empty output_tmp_path");
            }
            bin_cleanup_path = opts.output_tmp_path;
        }
        if (const auto it = init_obj.find("spill_dir"); it != init_obj.end()) {
            opts.spill_dir = it->second.as_string();
        }
        if (const auto it = init_obj.find("threads"); it != init_obj.end()) {
            opts.threads = static_cast<int>(it->second.as_u64());
        }
        if (const auto it = init_obj.find("merkle_chunk_bytes"); it != init_obj.end()) {
            opts.merkle_chunk_bytes = it->second.as_u64();
            if (opts.merkle_chunk_bytes != 0ULL &&
                !is_valid_merkle_chunk_bytes(opts.merkle_chunk_bytes)) {
                throw std::invalid_argument(
                    "INIT.merkle_chunk_bytes must be 0 or power of 2 in [1 MiB, 64 MiB]");
            }
        }
        if (const auto it = init_obj.find("checkpoint_dir"); it != init_obj.end()) {
            opts.checkpoint_dir = it->second.as_string();
        }
        if (const auto it = init_obj.find("checkpoint_policy"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.checkpoint_policy = it->second.as_string();
        }
        if (const auto it = init_obj.find("resume_path"); it != init_obj.end()) {
            opts.resume_path = it->second.as_string();
        }
        if (const auto it = init_obj.find("keep_checkpoints"); it != init_obj.end()) {
            opts.keep_checkpoints = it->second.as_bool();
        }

        std::unique_ptr<TitanDagPlan> parsed_dag;
        if (const auto it = init_obj.find("dag"); it != init_obj.end() && it->second.is_object()) {
            parsed_dag = std::make_unique<TitanDagPlan>(jsonl::parse_dag_payload(it->second.as_object()));
        }

        ThreadPool pool(static_cast<size_t>(std::max(0, opts.threads)));
        opts.leaf_mul_hook = hook_factory(opts, pool);
        opts.progress_cb = [&](const std::string& phase, u64 step, u64 total, u64 elapsed_ms) {
            jsonl::emit_progress(out, err_log, phase, step, total, elapsed_ms);
        };

        u64 peak_disk_bytes = 0ULL;
        execute_dag_session(
            targets, parsed_dag.get(), opts, pool,
            [&](const TitanCommittedItem& item) -> std::vector<u64> {
                jsonl::emit_commit_item(out, item);

                std::string ch_line;
                const auto st = jsonl::read_bounded_line(in, ch_line);
                if (st == jsonl::ReadStatus::END_OF_STREAM) {
                    throw std::runtime_error("unexpected EOF waiting for CHALLENGE_ITEM");
                }
                if (st == jsonl::ReadStatus::TOO_LONG) {
                    throw std::invalid_argument("CHALLENGE_ITEM exceeds MaxLineBytes (4096)");
                }
                const jsonl::Value ch_val = jsonl::Parser(ch_line).parse_root();
                if (!ch_val.is_object()) {
                    throw std::invalid_argument("CHALLENGE_ITEM must be a JSON object");
                }
                const auto& ch_obj = ch_val.as_object();
                if (ch_obj.at("type").as_string() != "CHALLENGE_ITEM" ||
                    ch_obj.at("protocol_version").as_u64() != 4ULL) {
                    throw std::invalid_argument("expected CHALLENGE_ITEM with protocol_version 4");
                }
                const int got_idx = static_cast<int>(ch_obj.at("item_index").as_i64());
                if (got_idx != item.item_index) {
                    throw std::invalid_argument("CHALLENGE_ITEM item_index mismatch");
                }
                const auto& p_arr = ch_obj.at("primes").as_array();
                if (p_arr.size() < MIN_CHALLENGE_PRIMES || p_arr.size() > MAX_CHALLENGE_PRIMES) {
                    throw std::invalid_argument("CHALLENGE_ITEM primes count must be in [16, 32]");
                }
                std::vector<u64> primes;
                primes.reserve(p_arr.size());
                for (const auto& pv : p_arr) {
                    primes.push_back(pv.as_u64());
                }
                return primes;
            },
            [&](int idx, const std::vector<u64>& residues) {
                jsonl::emit_proof_item(out, idx, residues);
            },
            &peak_disk_bytes);

        tmp_guard.armed = false;  // Hand off committed .fibc.tmp to Go verifier for atomic rename.
        jsonl::emit_done(out, targets.size(), peak_disk_bytes, detail::read_vm_hwm_bytes());
        return 0;
    } catch (const std::exception& ex) {
        jsonl::emit_error(out, ex.what());
        return 1;
    }
}

}  // namespace titan::common
