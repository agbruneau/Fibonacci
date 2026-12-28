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
#include "fast_mod63.hpp"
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

// Exact odd inverses mod 2^64 for mul_ram_toom (aliased from toom_ooc.hpp).
inline constexpr u64 INV_3_MOD_2_64 = INV_MOD64_3;
inline constexpr u64 INV_45_MOD_2_64 = INV_MOD64_45;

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
    std::string sequence = "fib";          // "fib" | "lucas" | "pair"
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
    bool simulate_io_uring_eperm = false;
    bool force_buffered_io = false;
    uint32_t direct_pool_threads = 2U;
};

struct TitanCommittedItem {
    int item_index = 0;
    u64 n = 0;
    std::string engine;
    std::string regime;
    std::string sequence;  // "" or "fib" (v1/v1.1), "lucas", "pair" (v1.2)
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
    u64 lucas_bitlen = 0;
    u64 lucas_limbs = 0;
    std::string lucc_sha256;
    std::string lucas_boundary_sha256;
    std::vector<u64> lucas_low_limbs;
    std::vector<u64> lucas_top_limbs;
    std::string lucas_sci;
    std::string lucas_merkle_root_sha256;
    bool lucas_identity_ok = false;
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
        clear_payload_only();
        sequence_ = "fib";
        limbs_ = std::move(limbs);
        committed_ = true;
    }

    void set_committed_fast_limbs(HugeU64Vec limbs) {
        if (limbs.size() < HugeU64Vec::THP_THRESHOLD_LIMBS) {
            set_committed_limbs(limbs.to_vector());
            return;
        }
        clear_payload_only();
        sequence_ = "fib";
        fast_limbs_ = std::move(limbs);
        has_fast_limbs_ = true;
        committed_ = true;
    }

    void set_committed_lucas_limbs(std::vector<u64> limbs) noexcept {
        clear_payload_only();
        sequence_ = "lucas";
        lucas_limbs_ = std::move(limbs);
        committed_ = true;
    }

    void set_committed_lucas_fast_limbs(HugeU64Vec limbs) {
        if (limbs.size() < HugeU64Vec::THP_THRESHOLD_LIMBS) {
            set_committed_lucas_limbs(limbs.to_vector());
            return;
        }
        clear_payload_only();
        sequence_ = "lucas";
        lucas_fast_limbs_ = std::move(limbs);
        has_lucas_fast_limbs_ = true;
        committed_ = true;
    }

    void set_committed_pair_limbs(std::vector<u64> fib_limbs,
                                  std::vector<u64> lucas_limbs) noexcept {
        clear_payload_only();
        sequence_ = "pair";
        limbs_ = std::move(fib_limbs);
        lucas_limbs_ = std::move(lucas_limbs);
        committed_ = true;
    }

    void set_committed_pair_fast_limbs(HugeU64Vec fib_limbs, HugeU64Vec lucas_limbs) {
        clear_payload_only();
        sequence_ = "pair";
        if (fib_limbs.size() < HugeU64Vec::THP_THRESHOLD_LIMBS) {
            limbs_ = fib_limbs.to_vector();
        } else {
            fast_limbs_ = std::move(fib_limbs);
            has_fast_limbs_ = true;
        }
        if (lucas_limbs.size() < HugeU64Vec::THP_THRESHOLD_LIMBS) {
            lucas_limbs_ = lucas_limbs.to_vector();
        } else {
            lucas_fast_limbs_ = std::move(lucas_limbs);
            has_lucas_fast_limbs_ = true;
        }
        committed_ = true;
    }

    void set_committed_ooc(SlabBigInt slab,
                           std::unique_ptr<SlabDiskTracker> tracker,
                           u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "fib";
        ooc_slab_ = std::move(slab);
        attach_tracker(std::move(tracker), peak_disk_bytes);
        has_ooc_slab_ = true;
        committed_ = true;
    }

    void set_committed_lucas_ooc(SlabBigInt slab,
                                 std::unique_ptr<SlabDiskTracker> tracker,
                                 u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "lucas";
        lucas_ooc_slab_ = std::move(slab);
        attach_tracker(std::move(tracker), peak_disk_bytes);
        has_lucas_ooc_slab_ = true;
        committed_ = true;
    }

    void set_committed_pair_ooc(SlabBigInt fib_slab,
                                SlabBigInt lucas_slab,
                                std::unique_ptr<SlabDiskTracker> tracker,
                                u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "pair";
        ooc_slab_ = std::move(fib_slab);
        lucas_ooc_slab_ = std::move(lucas_slab);
        attach_tracker(std::move(tracker), peak_disk_bytes);
        has_ooc_slab_ = true;
        has_lucas_ooc_slab_ = true;
        committed_ = true;
    }

    void set_committed_bin_file(std::string path,
                                u64 num_limbs,
                                std::unique_ptr<SlabDiskTracker> tracker,
                                u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "fib";
        attach_tracker(std::move(tracker), peak_disk_bytes);
        bin_tmp_path_ = std::move(path);
        bin_tmp_limbs_ = num_limbs;
        committed_ = true;
    }

    void set_committed_bin_lucas_file(std::string path,
                                      u64 lucas_limbs,
                                      std::unique_ptr<SlabDiskTracker> tracker,
                                      u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "lucas";
        attach_tracker(std::move(tracker), peak_disk_bytes);
        bin_tmp_path_ = std::move(path);
        bin_tmp_lucas_limbs_ = lucas_limbs;
        committed_ = true;
    }

    void set_committed_bin_pair_file(std::string path,
                                     u64 fib_limbs,
                                     u64 lucas_limbs,
                                     std::unique_ptr<SlabDiskTracker> tracker,
                                     u64 peak_disk_bytes) noexcept {
        clear_payload_only();
        sequence_ = "pair";
        attach_tracker(std::move(tracker), peak_disk_bytes);
        bin_tmp_path_ = std::move(path);
        bin_tmp_limbs_ = fib_limbs;
        bin_tmp_lucas_limbs_ = lucas_limbs;
        committed_ = true;
    }

    [[nodiscard]] const std::string& sequence() const noexcept { return sequence_; }
    [[nodiscard]] const std::vector<u64>& committed_limbs() const noexcept { return limbs_; }
    [[nodiscard]] std::vector<u64>& mutable_limbs_for_test() noexcept { return limbs_; }
    [[nodiscard]] bool has_fast_limbs() const noexcept { return has_fast_limbs_; }
    [[nodiscard]] const HugeU64Vec& fast_limbs() const noexcept { return fast_limbs_; }
    [[nodiscard]] const std::vector<u64>& lucas_committed_limbs() const noexcept {
        return lucas_limbs_;
    }
    [[nodiscard]] bool has_lucas_fast_limbs() const noexcept { return has_lucas_fast_limbs_; }
    [[nodiscard]] const HugeU64Vec& lucas_fast_limbs() const noexcept { return lucas_fast_limbs_; }
    [[nodiscard]] bool has_committed() const noexcept { return committed_; }
    [[nodiscard]] bool has_ooc_slab() const noexcept { return has_ooc_slab_; }
    [[nodiscard]] SlabBigInt& ooc_slab() noexcept { return ooc_slab_; }
    [[nodiscard]] bool has_lucas_ooc_slab() const noexcept { return has_lucas_ooc_slab_; }
    [[nodiscard]] SlabBigInt& lucas_ooc_slab() noexcept { return lucas_ooc_slab_; }
    [[nodiscard]] const std::string& bin_tmp_path() const noexcept { return bin_tmp_path_; }
    [[nodiscard]] u64 bin_tmp_limbs() const noexcept { return bin_tmp_limbs_; }
    [[nodiscard]] u64 bin_tmp_lucas_limbs() const noexcept { return bin_tmp_lucas_limbs_; }
    [[nodiscard]] SlabDiskTracker* ooc_tracker() const noexcept { return ooc_tracker_.get(); }
    [[nodiscard]] u64 peak_disk_bytes() const noexcept {
        if (ooc_tracker_) {
            return std::max(peak_disk_bytes_, ooc_tracker_->peak_bytes());
        }
        return peak_disk_bytes_;
    }

    [[nodiscard]] u64 total_read_bytes() const noexcept {
        if (ooc_tracker_) {
            return std::max(total_read_bytes_, ooc_tracker_->total_read_bytes());
        }
        return total_read_bytes_;
    }

    [[nodiscard]] u64 total_write_bytes() const noexcept {
        if (ooc_tracker_) {
            return std::max(total_write_bytes_, ooc_tracker_->total_write_bytes());
        }
        return total_write_bytes_;
    }

    [[nodiscard]] const std::string& io_backend_mode() const noexcept {
        return io_backend_mode_;
    }

    [[nodiscard]] size_t live_ram_bytes() const noexcept {
        return (limbs_.size() + fast_limbs_.size() + lucas_limbs_.size() +
                lucas_fast_limbs_.size()) *
               sizeof(u64);
    }

    void release() noexcept {
        clear_payload_only();
        if (ooc_tracker_) {
            peak_disk_bytes_ = std::max(peak_disk_bytes_, ooc_tracker_->peak_bytes());
            total_read_bytes_ = std::max(total_read_bytes_, ooc_tracker_->total_read_bytes());
            total_write_bytes_ = std::max(total_write_bytes_, ooc_tracker_->total_write_bytes());
            if (ooc_tracker_->has_io_backend()) {
                io_backend_mode_ = ooc_tracker_->io_backend_mode_str();
            }
            ooc_tracker_.reset();
        }
        sequence_ = "fib";
        committed_ = false;
    }

private:
    void clear_payload_only() noexcept {
        limbs_.clear();
        limbs_.shrink_to_fit();
        fast_limbs_.clear();
        has_fast_limbs_ = false;
        lucas_limbs_.clear();
        lucas_limbs_.shrink_to_fit();
        lucas_fast_limbs_.clear();
        has_lucas_fast_limbs_ = false;
        ooc_slab_.clear();
        has_ooc_slab_ = false;
        lucas_ooc_slab_.clear();
        has_lucas_ooc_slab_ = false;
        bin_tmp_path_.clear();
        bin_tmp_limbs_ = 0ULL;
        bin_tmp_lucas_limbs_ = 0ULL;
    }

    void attach_tracker(std::unique_ptr<SlabDiskTracker> tracker, u64 peak_disk_bytes) noexcept {
        ooc_tracker_ = std::move(tracker);
        if (ooc_tracker_) {
            total_read_bytes_ = std::max(total_read_bytes_, ooc_tracker_->total_read_bytes());
            total_write_bytes_ = std::max(total_write_bytes_, ooc_tracker_->total_write_bytes());
            if (ooc_tracker_->has_io_backend()) {
                io_backend_mode_ = ooc_tracker_->io_backend_mode_str();
            }
        }
        peak_disk_bytes_ = peak_disk_bytes;
    }

    std::string sequence_{"fib"};
    std::vector<u64> limbs_;
    HugeU64Vec fast_limbs_;
    std::vector<u64> lucas_limbs_;
    HugeU64Vec lucas_fast_limbs_;
    SlabBigInt ooc_slab_;
    SlabBigInt lucas_ooc_slab_;
    std::unique_ptr<SlabDiskTracker> ooc_tracker_;
    std::string bin_tmp_path_;
    std::string io_backend_mode_;
    u64 bin_tmp_limbs_{0ULL};
    u64 bin_tmp_lucas_limbs_{0ULL};
    u64 peak_disk_bytes_{0ULL};
    u64 total_read_bytes_{0ULL};
    u64 total_write_bytes_{0ULL};
    bool has_fast_limbs_{false};
    bool has_lucas_fast_limbs_{false};
    bool has_ooc_slab_{false};
    bool has_lucas_ooc_slab_{false};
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
    const __int128 incoming =
        ooc_detail::propagate_signed_block_carries(out.data(), blo, bhi, bcarry);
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
    const __int128 incoming =
        ooc_detail::propagate_signed_block_carries(x.data(), blo, bhi, bcarry);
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
        (void)ooc_detail::propagate_signed_block_carries(dst, blo, bhi, bcarry);
    }

    if ((dst[B] >> 63U) != 0ULL) {
        out_sign = -1;
        u64 neg_carry = 1ULL;
        ooc_detail::negate_twos_comp_buf_par(dst, eval_len, neg_carry, &pool);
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
    (void)ooc_detail::propagate_signed_block_carries(acc, blo, bhi, bcarry);
}

inline void shr_exact_small_par(HugeU64Vec& v, u32 shift, ThreadPool& pool) {
    if (shift == 0U || v.empty()) {
        return;
    }
    ooc_detail::shr_exact_small_buf_par(v.data(), v.size(), shift, &pool);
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

[[nodiscard]] inline bool is_valid_sequence(std::string_view seq) noexcept {
    return seq.empty() || seq == "fib" || seq == "lucas" || seq == "pair";
}

[[nodiscard]] inline std::string_view normalized_sequence(std::string_view seq) noexcept {
    return seq.empty() ? std::string_view("fib") : seq;
}

// Exact Lucas L(n) limbs for n <= SMALL_FIB_THRESHOLD (93): 1 limb for n <= 92, 2 limbs for n == 93.
[[nodiscard]] inline std::vector<u64> lucas_small_limbs(u64 n) {
    if (n == 0ULL) {
        return {2ULL};
    }
    if (n == 1ULL) {
        return {1ULL};
    }
    u128 a = 2U;
    u128 b = 1U;
    for (u64 i = 2ULL; i <= n; ++i) {
        const u128 c = a + b;
        a = b;
        b = c;
    }
    std::vector<u64> out = {static_cast<u64>(b)};
    if ((b >> 64U) != 0U) {
        out.push_back(static_cast<u64>(b >> 64U));
    }
    return out;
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

// Unified 1-product Lucas target final step from (F(k), F(k+1)) to L(n) where k = n / 2.
// Even n=2k: L(2k) = L(k)^2 - 2*(-1)^k (1 square, frees fk & fk1 before multiplying).
// Odd n=2k+1: L(2k+1) = L(k)*L(k+1) - (-1)^k with L(k+1) = 2*F(k) + F(k+1) (1 product).
[[nodiscard]] inline HugeU64Vec lucas_target_final_one_product_huge(u64 n,
                                                                    HugeU64Vec fk,
                                                                    HugeU64Vec fk1,
                                                                    const TitanEvalOptions& opts,
                                                                    ThreadPool& pool) {
    check_not_stopped();
    const u64 k = n >> 1U;
    HugeU64Vec lk =
        linear_comb_nonneg_par_huge(fk1.data(), fk1.size(), 2LL, fk.data(), fk.size(), -1LL, 0LL,
                                    pool);
    if ((n & 1ULL) == 0ULL) {
        fk.clear();
        fk1.clear();
        HugeU64Vec prod =
            mul_big_huge(lk.data(), lk.size(), lk.data(), lk.size(), true, opts, pool);
        lk.clear();
        if ((k & 1ULL) == 0ULL) {
            sub_u64_huge_inplace(prod, 2ULL);
        } else {
            add_u64_huge_inplace(prod, 2ULL);
        }
        return prod;
    }
    HugeU64Vec lk1 =
        linear_comb_nonneg_par_huge(fk.data(), fk.size(), 2LL, fk1.data(), fk1.size(), 1LL, 0LL,
                                    pool);
    fk.clear();
    fk1.clear();
    HugeU64Vec prod =
        mul_big_huge(lk.data(), lk.size(), lk1.data(), lk1.size(), false, opts, pool);
    lk.clear();
    lk1.clear();
    if ((k & 1ULL) == 0ULL) {
        sub_u64_huge_inplace(prod, 1ULL);
    } else {
        add_u64_huge_inplace(prod, 1ULL);
    }
    return prod;
}

// Pair target final step from (F(k), F(k+1)) to (F(n), L(n)) in 2 products total (k = n / 2).
[[nodiscard]] inline std::pair<HugeU64Vec, HugeU64Vec> pair_target_final_huge(
    u64 n,
    HugeU64Vec fk,
    HugeU64Vec fk1,
    const TitanEvalOptions& opts,
    ThreadPool& pool) {
    check_not_stopped();
    const u64 k = n >> 1U;
    HugeU64Vec lk =
        linear_comb_nonneg_par_huge(fk1.data(), fk1.size(), 2LL, fk.data(), fk.size(), -1LL, 0LL,
                                    pool);
    if ((n & 1ULL) == 0ULL) {
        fk1.clear();
        HugeU64Vec fn =
            mul_big_huge(fk.data(), fk.size(), lk.data(), lk.size(), false, opts, pool);
        fk.clear();
        HugeU64Vec ln =
            mul_big_huge(lk.data(), lk.size(), lk.data(), lk.size(), true, opts, pool);
        lk.clear();
        if ((k & 1ULL) == 0ULL) {
            sub_u64_huge_inplace(ln, 2ULL);
        } else {
            add_u64_huge_inplace(ln, 2ULL);
        }
        return {std::move(fn), std::move(ln)};
    }
    HugeU64Vec lk1 =
        linear_comb_nonneg_par_huge(fk.data(), fk.size(), 2LL, fk1.data(), fk1.size(), 1LL, 0LL,
                                    pool);
    fk.clear();
    HugeU64Vec fn =
        mul_big_huge(fk1.data(), fk1.size(), lk.data(), lk.size(), false, opts, pool);
    fk1.clear();
    if ((k & 1ULL) == 0ULL) {
        sub_u64_huge_inplace(fn, 1ULL);
    } else {
        add_u64_huge_inplace(fn, 1ULL);
    }
    HugeU64Vec ln =
        mul_big_huge(lk.data(), lk.size(), lk1.data(), lk1.size(), false, opts, pool);
    lk.clear();
    lk1.clear();
    if ((k & 1ULL) == 0ULL) {
        sub_u64_huge_inplace(ln, 1ULL);
    } else {
        add_u64_huge_inplace(ln, 1ULL);
    }
    return {std::move(fn), std::move(ln)};
}

struct FrameCommitResult {
    u64 bitlen = 0;
    u64 limbs = 0;
    std::string frame_sha256;
    std::string boundary_sha256;
    std::vector<u64> low_limbs;
    std::vector<u64> top_limbs;
    std::string sci;
    bool step_mod_ok = false;
    u64 mod_m1 = 0;
    u64 mod_m2 = 0;
    u64 merkle_chunk_bytes = 0;
    std::string merkle_root_sha256;
};

// Single-pass LSW->MSW commitment for either FIBC v1 (is_lucas == false) or LUCC v1 (is_lucas == true).
[[nodiscard]] inline FrameCommitResult commit_frame_single_pass(
    u64 n,
    bool is_lucas,
    const u64* limbs_ptr,
    size_t num_limbs_sz,
    const TitanEvalOptions& opts,
    std::ofstream* bin_stream,
    u64* bytes_written_counter,
    ThreadPool* pool = nullptr) {
    const u64 bitlen = bitlen_of(limbs_ptr, num_limbs_sz);
    const u64 num_limbs = static_cast<u64>(num_limbs_sz);

    // Build canonical 24-byte FIBC v1 or LUCC v1 header.
    uint8_t hdr[24];
    if (is_lucas) {
        hdr[0] = 'L';
        hdr[1] = 'U';
        hdr[2] = 'C';
        hdr[3] = 'C';
    } else {
        hdr[0] = 'F';
        hdr[1] = 'I';
        hdr[2] = 'B';
        hdr[3] = 'C';
    }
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

    std::array<uint8_t, 32> frame_digest{};
    std::array<uint8_t, 32> merkle_root{};
    bool has_merkle = (opts.merkle_chunk_bytes > 0ULL);
    u64 acc1 = 0ULL;
    u64 acc2 = 0ULL;

    if (pool != nullptr && num_limbs_sz >= 65536U &&
        std::endian::native == std::endian::little) {
        std::exception_ptr hash_exc;
        std::thread hash_thread([&]() {
            try {
                Sha256 h;
                h.update(hdr, 24U);
                if (bin_stream != nullptr) {
                    bin_stream->write(reinterpret_cast<const char*>(hdr), 24);
                    if (!bin_stream->good()) {
                        throw std::runtime_error("failed writing frame header to output_tmp_path");
                    }
                    if (bytes_written_counter != nullptr) {
                        *bytes_written_counter += 24ULL;
                    }
                }
                constexpr size_t CHUNK_BYTES = 16ULL << 20U;
                const uint8_t* raw = reinterpret_cast<const uint8_t*>(limbs_ptr);
                const size_t total = num_limbs_sz * sizeof(u64);
                for (size_t off = 0; off < total; off += CHUNK_BYTES) {
                    check_not_stopped();
                    const size_t take = std::min(CHUNK_BYTES, total - off);
                    h.update(raw + off, take);
                    if (bin_stream != nullptr) {
                        bin_stream->write(reinterpret_cast<const char*>(raw + off),
                                          static_cast<std::streamsize>(take));
                        if (!bin_stream->good()) {
                            throw std::runtime_error(
                                "failed writing frame limbs to output_tmp_path");
                        }
                        if (bytes_written_counter != nullptr) {
                            *bytes_written_counter += static_cast<u64>(take);
                        }
                    }
                }
                if (bin_stream != nullptr) {
                    bin_stream->flush();
                    if (!bin_stream->good()) {
                        throw std::runtime_error("failed flushing output_tmp_path");
                    }
                }
                frame_digest = h.finalize();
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
        Sha256 frame_hasher;
        frame_hasher.update(hdr, 24);

        std::unique_ptr<MerkleTreeBuilder> merkle;
        if (has_merkle) {
            merkle = std::make_unique<MerkleTreeBuilder>(opts.merkle_chunk_bytes);
            merkle->update(hdr, 24);
        }

        if (bin_stream != nullptr) {
            bin_stream->write(reinterpret_cast<const char*>(hdr), 24);
            if (!bin_stream->good()) {
                throw std::runtime_error("failed writing frame header to output_tmp_path");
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
            frame_hasher.update(io_buf.data(), nbytes);
            if (merkle) {
                merkle->update(io_buf.data(), nbytes);
            }
            if (bin_stream != nullptr) {
                bin_stream->write(reinterpret_cast<const char*>(io_buf.data()),
                                  static_cast<std::streamsize>(nbytes));
                if (!bin_stream->good()) {
                    throw std::runtime_error("failed writing frame limbs to output_tmp_path");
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
        frame_digest = frame_hasher.finalize();
        if (merkle) {
            merkle_root = merkle->finalize();
        }
    }

    const u64 exp_m1 = is_lucas ? fast_doubling_lucas_mod_u64(n, STEP_WITNESS_PRIME_M1)
                                : fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M1);
    const u64 exp_m2 = is_lucas ? fast_doubling_lucas_mod_u64(n, STEP_WITNESS_PRIME_M2)
                                : fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M2);

    const size_t low_cnt = std::min<size_t>(num_limbs_sz, 8U);
    const size_t top_cnt = std::min<size_t>(num_limbs_sz, 8U);
    std::vector<u64> low_limbs;
    std::vector<u64> top_limbs;
    if (low_cnt > 0U) {
        low_limbs.assign(limbs_ptr, limbs_ptr + low_cnt);
        top_limbs.assign(limbs_ptr + (num_limbs_sz - top_cnt), limbs_ptr + num_limbs_sz);
    }

    const u64 skipped = num_limbs - static_cast<u64>(top_cnt);

    FrameCommitResult res;
    res.bitlen = bitlen;
    res.limbs = num_limbs;
    res.frame_sha256 = Sha256::to_hex(frame_digest);
    res.boundary_sha256 = Sha256::to_hex(
        is_lucas ? compute_lucas_boundary_sha256(n, bitlen, num_limbs, low_limbs, top_limbs)
                 : compute_boundary_sha256(n, bitlen, num_limbs, low_limbs, top_limbs));
    res.low_limbs = std::move(low_limbs);
    res.top_limbs = std::move(top_limbs);
    res.sci = format_scientific_61(bitlen, res.top_limbs, skipped, opts.sci_precision);
    res.step_mod_ok = (acc1 == exp_m1) && (acc2 == exp_m2);
    res.mod_m1 = acc1;
    res.mod_m2 = acc2;
    if (has_merkle) {
        res.merkle_chunk_bytes = opts.merkle_chunk_bytes;
        res.merkle_root_sha256 = Sha256::to_hex(merkle_root);
    }
    return res;
}

[[nodiscard]] inline TitanCommittedItem build_committed_item_from_frames(
    u64 n,
    int item_index,
    bool parent_cassini_ok,
    std::string_view seq,
    const TitanEvalOptions& opts,
    const FrameCommitResult* fib_res,
    const FrameCommitResult* lucas_res) {
    TitanCommittedItem item;
    item.item_index = item_index;
    item.n = n;
    item.engine = opts.engine_name;
    item.regime = opts.regime;
    item.parent_cassini_ok = parent_cassini_ok;

    if (seq == "fib") {
        item.bitlen = fib_res->bitlen;
        item.limbs = fib_res->limbs;
        item.fibc_sha256 = fib_res->frame_sha256;
        item.boundary_sha256 = fib_res->boundary_sha256;
        item.low_limbs = fib_res->low_limbs;
        item.top_limbs = fib_res->top_limbs;
        item.sci = fib_res->sci;
        item.step_mod_ok = fib_res->step_mod_ok;
        item.merkle_chunk_bytes = fib_res->merkle_chunk_bytes;
        item.merkle_root_sha256 = fib_res->merkle_root_sha256;
        return item;
    }

    item.sequence = std::string(seq);
    if (seq == "lucas") {
        const u64 fn_m1 = fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M1);
        const u64 fn_m2 = fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M2);
        const bool pell_ok =
            check_pell_identity_mod_u64(n, fn_m1, lucas_res->mod_m1, STEP_WITNESS_PRIME_M1) &&
            check_pell_identity_mod_u64(n, fn_m2, lucas_res->mod_m2, STEP_WITNESS_PRIME_M2);
        item.lucas_bitlen = lucas_res->bitlen;
        item.lucas_limbs = lucas_res->limbs;
        item.lucc_sha256 = lucas_res->frame_sha256;
        item.lucas_boundary_sha256 = lucas_res->boundary_sha256;
        item.lucas_low_limbs = lucas_res->low_limbs;
        item.lucas_top_limbs = lucas_res->top_limbs;
        item.lucas_sci = lucas_res->sci;
        item.merkle_chunk_bytes = lucas_res->merkle_chunk_bytes;
        item.lucas_merkle_root_sha256 = lucas_res->merkle_root_sha256;
        item.step_mod_ok = lucas_res->step_mod_ok && pell_ok;
        item.lucas_identity_ok = item.step_mod_ok;
        return item;
    }

    // seq == "pair"
    const bool pell_ok =
        check_pell_identity_mod_u64(n, fib_res->mod_m1, lucas_res->mod_m1, STEP_WITNESS_PRIME_M1) &&
        check_pell_identity_mod_u64(n, fib_res->mod_m2, lucas_res->mod_m2, STEP_WITNESS_PRIME_M2);
    item.bitlen = fib_res->bitlen;
    item.limbs = fib_res->limbs;
    item.fibc_sha256 = fib_res->frame_sha256;
    item.boundary_sha256 = fib_res->boundary_sha256;
    item.low_limbs = fib_res->low_limbs;
    item.top_limbs = fib_res->top_limbs;
    item.sci = fib_res->sci;
    item.merkle_chunk_bytes = fib_res->merkle_chunk_bytes;
    item.merkle_root_sha256 = fib_res->merkle_root_sha256;

    item.lucas_bitlen = lucas_res->bitlen;
    item.lucas_limbs = lucas_res->limbs;
    item.lucc_sha256 = lucas_res->frame_sha256;
    item.lucas_boundary_sha256 = lucas_res->boundary_sha256;
    item.lucas_low_limbs = lucas_res->low_limbs;
    item.lucas_top_limbs = lucas_res->top_limbs;
    item.lucas_sci = lucas_res->sci;
    item.lucas_merkle_root_sha256 = lucas_res->merkle_root_sha256;
    item.lucas_identity_ok = lucas_res->step_mod_ok && pell_ok;
    item.step_mod_ok = fib_res->step_mod_ok && item.lucas_identity_ok;
    return item;
}

// Legacy wrapper committing Fibonacci FIBC v1 single-pass.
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
    const FrameCommitResult fib_res = commit_frame_single_pass(
        n, false, limbs_ptr, num_limbs_sz, opts, bin_stream, bytes_written_counter, pool);
    return build_committed_item_from_frames(n, item_index, parent_cassini_ok, "fib", opts,
                                            &fib_res, nullptr);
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
    ctx.io.simulate_io_uring_eperm = opts.simulate_io_uring_eperm;
    ctx.io.force_buffered_fallback = opts.force_buffered_io;
    ctx.io.direct_pool_threads = opts.direct_pool_threads;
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
            opts.spill_dir.empty() ? nullptr : &ctx.io, tracker.get(), ctx.stream_window_limbs,
            &pool);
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
                                      cassini_ok, ctx.stream_window_limbs, &pool);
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
    if (!is_valid_sequence(opts.sequence)) {
        throw std::invalid_argument("sequence must be fib, lucas, or pair");
    }
    const std::string_view seq = normalized_sequence(opts.sequence);
    const bool need_lucas = (seq == "lucas" || seq == "pair");
    const bool need_lk1 = is_odd_n && need_lucas;

    SlabBigInt lk;
    SlabBigInt lk1;
    bool parent_cassini_ok = true;
    {
        const u64 n_lk = std::max(fm.size_limbs(), fm1.size_limbs());
        const bool lk_on_disk = !ctx.io.spill_dir.empty() && fm1.size_limbs() > ctx.leaf_limbs;
        if (lk_on_disk) {
            lk.init_disk(ctx.io, ctx.tracker, 0);
            if (need_lk1) {
                lk1.init_disk(ctx.io, ctx.tracker, 0);
            }
        } else {
            lk.init_ram_uninit(n_lk + 1ULL);
            if (need_lk1) {
                lk1.init_ram_uninit(n_lk + 1ULL);
            }
        }
        const size_t w = static_cast<size_t>(
            std::min<u64>(std::max<size_t>(1U, ctx.stream_window_limbs), std::max<u64>(n_lk, 1ULL)));
        HugeU64Vec b_fm = HugeU64Vec::alloc_uninit(w);
        HugeU64Vec b_fm1 = HugeU64Vec::alloc_uninit(w);
        HugeU64Vec b_lk;
        HugeU64Vec b_lk1;
        if (lk_on_disk) {
            b_lk = HugeU64Vec::alloc_uninit(w);
            if (need_lk1) {
                b_lk1 = HugeU64Vec::alloc_uninit(w);
            }
        }
        const FastMod63 fm_m1(STEP_WITNESS_PRIME_M1);
        u64 a_m1 = 0ULL;
        u64 b_m1 = 0ULL;
        u64 pow_m1 = 1ULL;
        __int128 carry = 0;
        u128 carry_lk1 = 0;

        for (u64 off = 0; off < n_lk; off += w) {
            const size_t batch =
                static_cast<size_t>(std::min<u64>(static_cast<u64>(w), n_lk - off));
            fm.read_window(off, b_fm.data(), batch);
            fm1.read_window(off, b_fm1.data(), batch);

            // Punch dead parent half(ves) on-the-fly during Lucas prep.
            if (seq == "lucas") {
                if (fm.is_on_disk()) {
                    fm.punch_consumed_prefix_limbs(off + batch);
                }
                if (fm1.is_on_disk()) {
                    fm1.punch_consumed_prefix_limbs(off + batch);
                }
            } else if (is_odd_n && fm.is_on_disk()) {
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

            if (need_lk1) {
                u64* dst1 = lk_on_disk ? b_lk1.data() : (lk1.ram_data() + off);
                for (size_t i = 0; i < batch; ++i) {
                    const u128 s = 2U * static_cast<u128>(b_fm[i]) +
                                   static_cast<u128>(b_fm1[i]) + carry_lk1;
                    dst1[i] = static_cast<u64>(s);
                    carry_lk1 = s >> 64U;
                }
                if (lk_on_disk) {
                    lk1.write_window(off, b_lk1.data(), batch);
                }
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

        if (need_lk1) {
            u64 lk1_len = n_lk;
            if (carry_lk1 > 0U) {
                const u64 c1 = static_cast<u64>(carry_lk1);
                lk1.write_window(n_lk, &c1, 1U);
                lk1_len = n_lk + 1ULL;
            }
            lk1.set_logical_limbs(lk1_len);
            lk1.trim_trailing_zeros(w);
        }
        parent_cassini_ok = check_cassini_residues_m1(k, a_m1, b_m1);
    }

    if (seq == "lucas") {
        fm.clear();
        fm1.clear();
    } else if (is_odd_n) {
        fm.clear();
    } else {
        fm1.clear();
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
    }

    u64 combined_peak = 0ULL;

    auto stream_final_frame = [&](bool is_lucas_frame,
                                  int final_delta,
                                  SlabBigInt& op_a,
                                  SlabBigInt& op_b,
                                  bool is_square_op,
                                  bool allow_punch_inputs,
                                  SlabBigInt& out_slab) -> FrameCommitResult {
        const u64 expected_bitlen = is_lucas_frame ? estimate_lucas_bitlen_exact(target_n)
                                                   : estimate_fib_bitlen_exact(target_n);
        const u64 expected_limbs =
            (expected_bitlen == 0ULL) ? 0ULL : ((expected_bitlen - 1ULL) / 64ULL + 1ULL);

        uint8_t hdr[24];
        if (is_lucas_frame) {
            hdr[0] = 'L';
            hdr[1] = 'U';
            hdr[2] = 'C';
            hdr[3] = 'C';
        } else {
            hdr[0] = 'F';
            hdr[1] = 'I';
            hdr[2] = 'B';
            hdr[3] = 'C';
        }
        ckpt_detail::put_u32_le(hdr + 4, 1U);
        ckpt_detail::put_u64_le(hdr + 8, target_n);
        ckpt_detail::put_u64_le(hdr + 16, expected_bitlen);

        Sha256 frame_hasher;
        frame_hasher.update(hdr, 24U);

        std::unique_ptr<StreamingParallelMerkle> merkle;
        if (opts.merkle_chunk_bytes > 0ULL) {
            merkle = std::make_unique<StreamingParallelMerkle>(opts.merkle_chunk_bytes);
            merkle->update(hdr, 24U, &pool);
        }

        if (bin_out) {
            bin_out->write(reinterpret_cast<const char*>(hdr), 24);
            if (!bin_out->good()) {
                throw std::runtime_error("failed writing OOC frame header to output_tmp_path");
            }
            bin_bytes_written += 24ULL;
        } else if (!ctx.io.spill_dir.empty() && expected_limbs > ctx.leaf_limbs) {
            out_slab.init_disk(ctx.io, ctx.tracker, 0);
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

        u64 adj_carry = (final_delta > 0) ? static_cast<u64>(final_delta) : 0ULL;
        u64 adj_borrow = (final_delta < 0) ? static_cast<u64>(-final_delta) : 0ULL;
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
                std::exception_ptr hash_exc;
                std::exception_ptr io_exc;
                std::thread hash_thread([&]() {
                    try {
                        frame_hasher.update(raw_bytes, nbytes);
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
                                    "failed writing OOC frame limbs to output_tmp_path");
                            }
                        } else {
                            out_slab.write_window(write_off, ptr, cnt);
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
                frame_hasher.update(raw_bytes, nbytes);
                if (merkle) {
                    merkle->update(raw_bytes, nbytes, &pool);
                }
                w_mods = mod_limbs_multi_fast(
                    ptr, cnt, {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2}, nullptr);
                if (bin_out) {
                    bin_out->write(reinterpret_cast<const char*>(raw_bytes),
                                   static_cast<std::streamsize>(nbytes));
                    if (!bin_out->good()) {
                        throw std::runtime_error(
                            "failed writing OOC frame limbs to output_tmp_path");
                    }
                    bin_bytes_written += static_cast<u64>(nbytes);
                } else {
                    out_slab.write_window(write_off, ptr, cnt);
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

        FinalStreamSink sink;
        sink.on_limbs = [&](const u64* ptr, size_t cnt) {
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
        ooc_mul_slab(op_a, op_b, unused_out, is_square_op, allow_punch_inputs, opts, ctx, &sink);

        if (adj_carry != 0ULL) {
            consume_final_limbs(&adj_carry, 1U);
            adj_carry = 0ULL;
        }
        if (adj_borrow != 0ULL) {
            throw std::underflow_error("OOC final step borrow underflow");
        }

        if (!bin_out) {
            out_slab.set_logical_limbs(streamed_limbs);
        }

        if (streamed_limbs != expected_limbs) {
            throw std::runtime_error("OOC final limb count mismatch against ExactBitlen");
        }

        const size_t top_cnt = static_cast<size_t>(std::min<u64>(streamed_limbs, 8ULL));
        std::vector<u64> top_limbs(top_cnt);
        for (size_t i = 0; i < top_cnt; ++i) {
            const u64 limb_idx = streamed_limbs - top_cnt + i;
            top_limbs[i] = top_ring[static_cast<size_t>(limb_idx & 7ULL)];
        }

        u64 actual_bitlen = 0ULL;
        if (!top_limbs.empty() && top_limbs.back() != 0ULL) {
            actual_bitlen =
                64ULL * (streamed_limbs - 1ULL) +
                static_cast<u64>(64U - static_cast<u32>(std::countl_zero(top_limbs.back())));
        }
        if (actual_bitlen != expected_bitlen) {
            throw std::runtime_error("OOC final bitlen mismatch against ExactBitlen");
        }

        const u64 exp_m1 = is_lucas_frame ? fast_doubling_lucas_mod_u64(target_n, STEP_WITNESS_PRIME_M1)
                                          : fast_doubling_mod_u64(target_n, STEP_WITNESS_PRIME_M1);
        const u64 exp_m2 = is_lucas_frame ? fast_doubling_lucas_mod_u64(target_n, STEP_WITNESS_PRIME_M2)
                                          : fast_doubling_mod_u64(target_n, STEP_WITNESS_PRIME_M2);
        const u64 skipped = streamed_limbs - static_cast<u64>(top_cnt);

        FrameCommitResult res;
        res.bitlen = actual_bitlen;
        res.limbs = streamed_limbs;
        res.frame_sha256 = Sha256::to_hex(frame_hasher.finalize());
        res.boundary_sha256 = Sha256::to_hex(
            is_lucas_frame
                ? compute_lucas_boundary_sha256(target_n, actual_bitlen, streamed_limbs, low_limbs,
                                                top_limbs)
                : compute_boundary_sha256(target_n, actual_bitlen, streamed_limbs, low_limbs,
                                          top_limbs));
        res.low_limbs = std::move(low_limbs);
        res.top_limbs = std::move(top_limbs);
        res.sci = format_scientific_61(actual_bitlen, res.top_limbs, skipped, opts.sci_precision);
        res.step_mod_ok = (acc1 == exp_m1) && (acc2 == exp_m2);
        res.mod_m1 = acc1;
        res.mod_m2 = acc2;
        if (merkle) {
            res.merkle_chunk_bytes = opts.merkle_chunk_bytes;
            res.merkle_root_sha256 = Sha256::to_hex(merkle->finalize());
        }
        return res;
    };

    const bool can_punch_inputs = opts.resume_path.empty();
    const int fib_delta = is_odd_n ? (((k & 1ULL) == 0ULL) ? -1 : 1) : 0;
    const int lucas_delta = is_odd_n ? (((k & 1ULL) == 0ULL) ? -1 : 1)
                                     : (((k & 1ULL) == 0ULL) ? -2 : 2);

    FrameCommitResult fib_res;
    FrameCommitResult lucas_res;
    SlabBigInt fib_result_slab;
    SlabBigInt lucas_result_slab;

    if (seq == "fib") {
        SlabBigInt& lhs_op = is_odd_n ? fm1 : fm;
        fib_res = stream_final_frame(false, fib_delta, lhs_op, lk, false, can_punch_inputs,
                                     fib_result_slab);
        lhs_op.clear();
        lk.clear();
    } else if (seq == "lucas") {
        if (is_odd_n) {
            lucas_res = stream_final_frame(true, lucas_delta, lk, lk1, false, can_punch_inputs,
                                           lucas_result_slab);
            lk.clear();
            lk1.clear();
        } else {
            lucas_res = stream_final_frame(true, lucas_delta, lk, lk, true, can_punch_inputs,
                                           lucas_result_slab);
            lk.clear();
        }
    } else {
        // seq == "pair": Frame 1 = FIBC (keep lk alive), Frame 2 = LUCC (can punch inputs).
        SlabBigInt& lhs_op = is_odd_n ? fm1 : fm;
        fib_res = stream_final_frame(false, fib_delta, lhs_op, lk, false, false, fib_result_slab);
        lhs_op.clear();
        if (is_odd_n) {
            lucas_res = stream_final_frame(true, lucas_delta, lk, lk1, false, can_punch_inputs,
                                           lucas_result_slab);
            lk.clear();
            lk1.clear();
        } else {
            lucas_res = stream_final_frame(true, lucas_delta, lk, lk, true, can_punch_inputs,
                                           lucas_result_slab);
            lk.clear();
        }
    }

    if (bin_out) {
        bin_out->flush();
        if (!bin_out->good()) {
            throw std::runtime_error("failed flushing OOC output_tmp_path");
        }
        bin_out->close();
    }

    TitanCommittedItem item = build_committed_item_from_frames(
        target_n, item_index, parent_cassini_ok, seq, opts,
        (seq == "lucas") ? nullptr : &fib_res,
        (seq == "fib") ? nullptr : &lucas_res);

    combined_peak = std::max(combined_peak, tracker->peak_bytes());
    if (opts.format == "bin") {
        if (seq == "fib") {
            state.set_committed_bin_file(opts.output_tmp_path, fib_res.limbs, std::move(tracker),
                                         combined_peak);
        } else if (seq == "lucas") {
            state.set_committed_bin_lucas_file(opts.output_tmp_path, lucas_res.limbs,
                                               std::move(tracker), combined_peak);
        } else {
            state.set_committed_bin_pair_file(opts.output_tmp_path, fib_res.limbs, lucas_res.limbs,
                                              std::move(tracker), combined_peak);
        }
    } else {
        if (seq == "fib") {
            state.set_committed_ooc(std::move(fib_result_slab), std::move(tracker), combined_peak);
        } else if (seq == "lucas") {
            state.set_committed_lucas_ooc(std::move(lucas_result_slab), std::move(tracker),
                                          combined_peak);
        } else {
            state.set_committed_pair_ooc(std::move(fib_result_slab), std::move(lucas_result_slab),
                                         std::move(tracker), combined_peak);
        }
    }
    return item;
}

}  // namespace detail

[[nodiscard]] inline TitanCommittedItem compute_target_pre_challenge(
    u64 target_n,
    int item_index,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    TitanSessionState& state) {
    if (target_n > MAX_SUPPORTED_INDEX) {
        throw std::invalid_argument("target_n exceeds MAX_SUPPORTED_INDEX");
    }
    if (!detail::is_valid_sequence(opts.sequence)) {
        throw std::invalid_argument("sequence must be fib, lucas, or pair");
    }
    const std::string_view seq = detail::normalized_sequence(opts.sequence);

    if (target_n > SMALL_FIB_THRESHOLD &&
        (opts.regime == "R3" || !opts.checkpoint_dir.empty() || !opts.resume_path.empty())) {
        // Keep 100%_RAM R3 plans on the 24T parallel 100%-RAM path with zero disk spill.
        bool force_ooc_disk = !opts.checkpoint_dir.empty() || !opts.resume_path.empty() ||
                              (!opts.spill_dir.empty() && opts.leaf_limbs <= 4096ULL);
        if (!force_ooc_disk && opts.regime == "R3") {
            const u64 bl = (seq == "fib") ? estimate_fib_bitlen_exact(target_n)
                                          : estimate_lucas_bitlen_exact(target_n);
            const u64 full_limbs = (bl == 0ULL) ? 0ULL : ((bl - 1ULL) / 64ULL + 1ULL);
            const u64 parent_limbs = full_limbs / 2ULL + 2ULL;
            u64 eff_ram_budget = opts.ram_budget_bytes;
            if (seq == "pair") {
                const u64 extra_pair_bytes = full_limbs * sizeof(u64);
                eff_ram_budget = (eff_ram_budget > extra_pair_bytes)
                                     ? (eff_ram_budget - extra_pair_bytes)
                                     : 0ULL;
            }
            ToomPlanRequest req;
            req.operand_limbs = parent_limbs;
            req.leaf_limbs = std::max<u64>(opts.leaf_limbs, OOC_MIN_CONFIGURABLE_LEAF_LIMBS);
            req.ram_avail_bytes =
                std::max<u64>(eff_ram_budget + OOC_OS_RAM_MARGIN_BYTES, 16ULL << 30U);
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

    HugeU64Vec fib_result;
    HugeU64Vec lucas_result;
    bool parent_cassini_ok = true;

    if (target_n <= SMALL_FIB_THRESHOLD) {
        if (seq != "lucas") {
            if (target_n > 0ULL) {
                fib_result = HugeU64Vec::alloc_uninit(1U);
                fib_result[0] = detail::fib_small_u64(target_n);
            }
        }
        if (seq != "fib") {
            lucas_result = HugeU64Vec::from_vector(detail::lucas_small_limbs(target_n));
        }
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
        if (seq == "fib") {
            fib_result = detail::lucas_final_one_product_huge(target_n, std::move(fk),
                                                              std::move(fk1), opts, pool);
        } else if (seq == "lucas") {
            lucas_result = detail::lucas_target_final_one_product_huge(target_n, std::move(fk),
                                                                       std::move(fk1), opts, pool);
        } else {
            auto [fn_h, ln_h] = detail::pair_target_final_huge(target_n, std::move(fk),
                                                               std::move(fk1), opts, pool);
            fib_result = std::move(fn_h);
            lucas_result = std::move(ln_h);
        }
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

    detail::FrameCommitResult fib_res;
    detail::FrameCommitResult lucas_res;
    if (seq != "lucas") {
        fib_res = detail::commit_frame_single_pass(target_n, false, fib_result.data(),
                                                   fib_result.size(), opts, bin_out.get(), nullptr,
                                                   &pool);
    }
    if (seq != "fib") {
        lucas_res = detail::commit_frame_single_pass(target_n, true, lucas_result.data(),
                                                     lucas_result.size(), opts, bin_out.get(),
                                                     nullptr, &pool);
    }
    if (bin_out) {
        bin_out->flush();
        if (!bin_out->good()) {
            throw std::runtime_error("failed flushing output_tmp_path");
        }
        bin_out->close();
    }

    TitanCommittedItem item = detail::build_committed_item_from_frames(
        target_n, item_index, parent_cassini_ok, seq, opts,
        (seq == "lucas") ? nullptr : &fib_res,
        (seq == "fib") ? nullptr : &lucas_res);

    if (seq == "fib") {
        state.set_committed_fast_limbs(std::move(fib_result));
    } else if (seq == "lucas") {
        state.set_committed_lucas_fast_limbs(std::move(lucas_result));
    } else {
        state.set_committed_pair_fast_limbs(std::move(fib_result), std::move(lucas_result));
    }
    return item;
}

[[nodiscard]] inline std::pair<std::vector<u64>, std::vector<u64>>
evaluate_challenge_pair_and_release(const std::vector<u64>& challenge_primes,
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

    const std::string seq = state.sequence();
    const bool want_fib = (seq != "lucas");
    const bool want_lucas = (seq != "fib");
    const size_t k = challenge_primes.size();

    if (!state.has_ooc_slab() && !state.has_lucas_ooc_slab() && state.bin_tmp_path().empty()) {
        std::vector<u64> fib_res;
        std::vector<u64> lucas_res;
        if (want_fib) {
            if (state.has_fast_limbs()) {
                const auto& fl = state.fast_limbs();
                fib_res = detail::mod_limbs_multi_fast(fl.data(), fl.size(), challenge_primes, pool);
            } else {
                const auto& limbs = state.committed_limbs();
                fib_res =
                    detail::mod_limbs_multi_fast(limbs.data(), limbs.size(), challenge_primes, pool);
            }
        }
        if (want_lucas) {
            if (state.has_lucas_fast_limbs()) {
                const auto& fl = state.lucas_fast_limbs();
                lucas_res =
                    detail::mod_limbs_multi_fast(fl.data(), fl.size(), challenge_primes, pool);
            } else {
                const auto& limbs = state.lucas_committed_limbs();
                lucas_res =
                    detail::mod_limbs_multi_fast(limbs.data(), limbs.size(), challenge_primes, pool);
            }
        }
        state.release();
        return {std::move(fib_res), std::move(lucas_res)};
    }

    std::vector<detail::FastMod63> mods;
    mods.reserve(k);
    for (size_t j = 0; j < k; ++j) {
        mods.emplace_back(challenge_primes[j]);
    }

    auto reduce_ooc_slab = [&](SlabBigInt& slab) -> std::vector<u64> {
        std::vector<u64> residues(k, 0ULL);
        std::vector<u64> pow_off(k, 1ULL);
        const u64 total = slab.size_limbs();
        if (total > 0ULL) {
            const size_t w = static_cast<size_t>(
                std::min<u64>(static_cast<u64>(STREAM_WINDOW_LIMBS), total));
            HugeU64Vec buf = HugeU64Vec::alloc_uninit(w);
            for (u64 off = 0; off < total; off += w) {
                const size_t batch =
                    static_cast<size_t>(std::min<u64>(static_cast<u64>(w), total - off));
                slab.read_window(off, buf.data(), batch);
                const auto chunk_res =
                    detail::mod_limbs_multi_fast(buf.data(), batch, challenge_primes, pool);
                const bool has_more = (off + batch < total);
                for (size_t j = 0; j < k; ++j) {
                    const detail::FastMod63& fm = mods[j];
                    residues[j] += fm.mul(chunk_res[j], pow_off[j]);
                    if (residues[j] >= fm.p) {
                        residues[j] -= fm.p;
                    }
                    if (has_more) {
                        pow_off[j] = fm.mul(pow_off[j], fm.pow(fm.r1, static_cast<u64>(batch)));
                    }
                }
                slab.punch_consumed_prefix_limbs(off + batch);
            }
        }
        slab.clear();
        return residues;
    };

    auto reduce_bin_frame = [&](std::ifstream& ifs, u64 byte_offset, u64 total) -> std::vector<u64> {
        std::vector<u64> residues(k, 0ULL);
        std::vector<u64> pow_off(k, 1ULL);
        ifs.seekg(static_cast<std::streamoff>(byte_offset));
        if (!ifs.good()) {
            state.release();
            throw std::runtime_error("unable to seek committed binary frame for challenge");
        }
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
                    throw std::runtime_error("truncated read on committed binary file during challenge");
                }
                if constexpr (std::endian::native != std::endian::little) {
                    for (size_t i = 0; i < batch; ++i) {
                        buf[i] = ckpt_detail::get_u64_le(raw.data() + i * 8U);
                    }
                }
                const auto chunk_res =
                    detail::mod_limbs_multi_fast(buf.data(), batch, challenge_primes, pool);
                const bool has_more = (off + batch < total);
                for (size_t j = 0; j < k; ++j) {
                    const detail::FastMod63& fm = mods[j];
                    residues[j] += fm.mul(chunk_res[j], pow_off[j]);
                    if (residues[j] >= fm.p) {
                        residues[j] -= fm.p;
                    }
                    if (has_more) {
                        pow_off[j] = fm.mul(pow_off[j], fm.pow(fm.r1, static_cast<u64>(batch)));
                    }
                }
            }
        }
        return residues;
    };

    std::vector<u64> fib_res;
    std::vector<u64> lucas_res;

    if (state.has_ooc_slab() || state.has_lucas_ooc_slab()) {
        if (state.has_ooc_slab()) {
            fib_res = reduce_ooc_slab(state.ooc_slab());
        }
        if (state.has_lucas_ooc_slab()) {
            lucas_res = reduce_ooc_slab(state.lucas_ooc_slab());
        }
        if (state.ooc_tracker() != nullptr && state.ooc_tracker()->live_bytes() != 0ULL) {
            state.release();
            throw std::runtime_error("D-08 violation: non-zero live slab bytes after challenge");
        }
    } else {
        std::ifstream ifs(state.bin_tmp_path(), std::ios::binary);
        if (!ifs.good()) {
            state.release();
            throw std::runtime_error("unable to re-read committed binary file for challenge");
        }
        if (seq == "fib") {
            fib_res = reduce_bin_frame(ifs, 24ULL, state.bin_tmp_limbs());
        } else if (seq == "lucas") {
            lucas_res = reduce_bin_frame(ifs, 24ULL, state.bin_tmp_lucas_limbs());
        } else {
            fib_res = reduce_bin_frame(ifs, 24ULL, state.bin_tmp_limbs());
            const u64 lucas_off = 24ULL + state.bin_tmp_limbs() * 8ULL + 24ULL;
            lucas_res = reduce_bin_frame(ifs, lucas_off, state.bin_tmp_lucas_limbs());
        }
        if (state.ooc_tracker() != nullptr && state.ooc_tracker()->live_bytes() != 0ULL) {
            state.release();
            throw std::runtime_error("D-08 violation: non-zero live slab bytes in bin mode");
        }
    }

    state.release();
    return {std::move(fib_res), std::move(lucas_res)};
}

[[nodiscard]] inline std::vector<u64> evaluate_challenge_residues_and_release(
    const std::vector<u64>& challenge_primes,
    TitanSessionState& state,
    ThreadPool* pool = nullptr) {
    auto [fib_res, lucas_res] = evaluate_challenge_pair_and_release(challenge_primes, state, pool);
    if (!fib_res.empty()) {
        return std::move(fib_res);
    }
    return std::move(lucas_res);
}

}  // namespace titan::common

#define TITAN_TAKAHASHI_CORE_INCLUDED 1
#ifndef TITAN_DAG_EVAL_STANDALONE
#include "dag_eval.hpp"
#include "jsonl_v4.hpp"
#endif
