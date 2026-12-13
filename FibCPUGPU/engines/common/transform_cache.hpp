#pragma once

#include <cstdint>
#include <cstring>
#include <list>
#include <memory>
#include <mutex>
#include <tuple>
#include <unordered_map>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// TransformCache REV-14 (PRD / Dossier 05 / T05)
//   - Strict memory cap <= 512 MiB with LRU eviction.
//   - Strict domain separation key: (domain_tag, prime_id, delta_or_node_id, ntt_len).
//   - Returns immutable std::shared_ptr<const std::vector<uint64_t>> handles under
//     mutex protection so concurrent readers remain TSAN-clean even during eviction.
// -----------------------------------------------------------------------------

inline constexpr uint64_t kDomainStrideQBundle = 0x53545231ULL; // "STR1"
inline constexpr uint64_t kDomainStrideQ0 = 0x53545130ULL;      // "STQ0"
inline constexpr uint64_t kDomainStrideQ1 = 0x53545131ULL;      // "STQ1"
inline constexpr uint64_t kDomainStrideQ2 = 0x53545132ULL;      // "STQ2"
inline constexpr uint64_t kDomainDagNode = 0x4441474eULL;       // "DAGN"
inline constexpr uint64_t kDomainTwiddleFwd = 0x54574644ULL;    // "TWFD"
inline constexpr uint64_t kDomainTwiddleInv = 0x5457494eULL;    // "TWIN"

inline constexpr size_t kDefaultTransformCacheBytes = 512ULL * 1024ULL * 1024ULL;

struct TransformCacheKey {
    uint64_t domain_tag = 0ULL;
    uint8_t prime_id = 0U;
    uint64_t delta_or_node_id = 0ULL;
    size_t ntt_len = 0ULL;

    [[nodiscard]] bool operator==(const TransformCacheKey& o) const noexcept {
        return domain_tag == o.domain_tag && prime_id == o.prime_id &&
               delta_or_node_id == o.delta_or_node_id && ntt_len == o.ntt_len;
    }
};

struct TransformCacheKeyHash {
    [[nodiscard]] size_t operator()(const TransformCacheKey& k) const noexcept {
        auto mix = [](uint64_t x) noexcept {
            x += 0x9e3779b97f4a7c15ULL;
            x = (x ^ (x >> 30U)) * 0xbf58476d1ce4e5b9ULL;
            x = (x ^ (x >> 27U)) * 0x94d049bb133111ebULL;
            return x ^ (x >> 31U);
        };
        uint64_t h = mix(k.domain_tag);
        h ^= mix(static_cast<uint64_t>(k.prime_id) + 0x517cc1b727220a95ULL);
        h ^= mix(k.delta_or_node_id);
        h ^= mix(static_cast<uint64_t>(k.ntt_len));
        return static_cast<size_t>(h);
    }
};

struct TransformCacheStats {
    uint64_t hits = 0ULL;
    uint64_t misses = 0ULL;
    size_t bytes_used = 0ULL;
    size_t max_bytes = 0ULL;
    size_t entries = 0ULL;
};

class TransformCache {
public:
    using EntryPtr = std::shared_ptr<const std::vector<uint64_t>>;

    explicit TransformCache(size_t max_bytes = kDefaultTransformCacheBytes) noexcept
        : max_bytes_(max_bytes > kDefaultTransformCacheBytes ? kDefaultTransformCacheBytes
                                                             : max_bytes) {}

    [[nodiscard]] EntryPtr get(const TransformCacheKey& key) {
        std::lock_guard<std::mutex> lk(mtx_);
        auto it = map_.find(key);
        if (it == map_.end()) {
            ++misses_;
            return nullptr;
        }
        ++hits_;
        lru_.splice(lru_.begin(), lru_, it->second);
        return it->second->val;
    }

    // Look up key; if missing, build vector via `compute_fn()` OUTSIDE the cache mutex
    // so parallel threads never block waiting on unrelated computations, then insert under mutex.
    template <typename ComputeFn>
    [[nodiscard]] EntryPtr get_or_compute(const TransformCacheKey& key, ComputeFn&& compute_fn) {
        {
            std::lock_guard<std::mutex> lk(mtx_);
            auto it = map_.find(key);
            if (it != map_.end()) {
                ++hits_;
                lru_.splice(lru_.begin(), lru_, it->second);
                return it->second->val;
            }
        }

        // Compute outside lock to maximize concurrency across threads/primes.
        auto fresh = std::make_shared<std::vector<uint64_t>>(compute_fn());
        size_t entry_bytes = fresh->size() * sizeof(uint64_t);

        std::lock_guard<std::mutex> lk(mtx_);
        // Re-check in case another thread raced on the exact same key.
        auto it = map_.find(key);
        if (it != map_.end()) {
            ++hits_;
            lru_.splice(lru_.begin(), lru_, it->second);
            return it->second->val;
        }
        ++misses_;
        if (entry_bytes > max_bytes_ || max_bytes_ == 0ULL) {
            // Entry itself exceeds cache budget: return without storing so cache cap <= 512 MiB holds strictly.
            return fresh;
        }
        while (bytes_used_ + entry_bytes > max_bytes_ && !lru_.empty()) {
            auto last = std::prev(lru_.end());
            bytes_used_ -= last->bytes;
            map_.erase(last->key);
            lru_.erase(last);
        }
        lru_.push_front(Node{key, fresh, entry_bytes});
        map_.emplace(key, lru_.begin());
        bytes_used_ += entry_bytes;
        return fresh;
    }

    // Pure lookup+insert variant incrementing misses strictly once per unique miss.
    template <typename ComputeFn>
    [[nodiscard]] EntryPtr lookup_or_insert(const TransformCacheKey& key, ComputeFn&& compute_fn) {
        return get_or_compute(key, std::forward<ComputeFn>(compute_fn));
    }

    void clear() {
        std::lock_guard<std::mutex> lk(mtx_);
        map_.clear();
        lru_.clear();
        bytes_used_ = 0ULL;
    }

    void reset_stats() noexcept {
        std::lock_guard<std::mutex> lk(mtx_);
        hits_ = 0ULL;
        misses_ = 0ULL;
    }

    [[nodiscard]] TransformCacheStats stats() const noexcept {
        std::lock_guard<std::mutex> lk(mtx_);
        return TransformCacheStats{hits_, misses_, bytes_used_, max_bytes_, lru_.size()};
    }

private:
    struct Node {
        TransformCacheKey key;
        EntryPtr val;
        size_t bytes = 0ULL;
    };

    size_t max_bytes_;
    size_t bytes_used_ = 0ULL;
    uint64_t hits_ = 0ULL;
    uint64_t misses_ = 0ULL;
    std::list<Node> lru_;
    std::unordered_map<TransformCacheKey, typename std::list<Node>::iterator, TransformCacheKeyHash>
        map_;
    mutable std::mutex mtx_;
};

} // namespace fib::common
