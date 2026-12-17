#pragma once

#include <atomic>
#include <algorithm>
#include <condition_variable>
#include <cstddef>
#include <cstdint>
#include <exception>
#include <mutex>
#include <thread>
#include <type_traits>
#include <vector>

namespace fib::common {

// Lock-free atomic work-stealing pool adapted for heterogeneous CPUs (e.g. 8P + 16E).
// Main thread participates as worker 0; background workers steal fixed-size blocks
// sequentially from an atomic index, eliminating straggler tails on P/E cores.

class StealPool {
public:
    static StealPool& instance() {
        static StealPool pool(default_hw_threads());
        return pool;
    }

    static size_t default_hw_threads() noexcept {
        unsigned int hw = std::thread::hardware_concurrency();
        return (hw == 0U) ? 1ULL : static_cast<size_t>(hw);
    }

    size_t max_threads() const noexcept {
        return 1ULL + workers_.size();
    }

    // Execute task(worker_id, block_lo, block_hi) across [0, total) using up to `num_threads`
    // threads (including the caller as worker 0). Safe against nested calls (nested runs inline).
    template <typename Fn>
    void parallel_for_blocks(size_t total, size_t block_size, size_t num_threads, Fn&& fn) {
        if (total == 0ULL) {
            return;
        }
        size_t eff_threads = std::min(std::max<size_t>(1ULL, num_threads), max_threads());
        if (block_size == 0ULL) {
            block_size = 1ULL;
        }
        size_t num_blocks = (total + block_size - 1ULL) / block_size;
        if (eff_threads <= 1ULL || num_blocks <= 1ULL || in_worker_tls()) {
            for (size_t b = 0ULL; b < num_blocks; ++b) {
                size_t lo = b * block_size;
                size_t hi = std::min(total, lo + block_size);
                fn(static_cast<size_t>(0ULL), lo, hi);
            }
            return;
        }

        size_t active_workers = std::min(eff_threads, num_blocks);
        // Reserve single active dispatch at a time so nested callers stay inline
        // and external callers serialize cleanly without deadlocking.
        std::unique_lock<std::mutex> dispatch_lock(dispatch_mtx_);

        std::exception_ptr first_exc = nullptr;
        {
            std::atomic<size_t> next_block{0ULL};
            std::atomic<size_t> remaining_workers{active_workers - 1ULL};
            std::atomic<bool> failed{false};
            std::mutex exc_mtx;

            auto run_worker_loop = [&](size_t worker_id) noexcept {
                try {
                    for (;;) {
                        if (failed.load(std::memory_order_acquire)) {
                            break;
                        }
                        size_t b = next_block.fetch_add(1ULL, std::memory_order_relaxed);
                        if (b >= num_blocks) {
                            break;
                        }
                        size_t lo = b * block_size;
                        size_t hi = std::min(total, lo + block_size);
                        fn(worker_id, lo, hi);
                    }
                } catch (...) {
                    record_exception(failed, exc_mtx, first_exc);
                }
            };

            auto trampoline = +[](void* ctx, size_t worker_id) noexcept {
                auto* self = static_cast<JobState<Fn>*>(ctx);
                try {
                    for (;;) {
                        if (self->failed->load(std::memory_order_acquire)) {
                            break;
                        }
                        size_t b = self->next_block->fetch_add(1ULL, std::memory_order_relaxed);
                        if (b >= self->num_blocks) {
                            break;
                        }
                        size_t lo = b * self->block_size;
                        size_t hi = std::min(self->total, lo + self->block_size);
                        (*(self->fn))(worker_id, lo, hi);
                    }
                } catch (...) {
                    record_exception(*(self->failed), *(self->exc_mtx), *(self->first_exc));
                }
            };

            JobState<Fn> state{
                &fn, &next_block, total, block_size, num_blocks, &failed, &exc_mtx, &first_exc,
            };

            DispatchGuard guard{this, &remaining_workers, false};
            {
                std::lock_guard<std::mutex> lk(work_mtx_);
                current_fn_ = trampoline;
                current_ctx_ = &state;
                current_active_ = active_workers;
                remaining_ptr_ = &remaining_workers;
                ++generation_;
                guard.armed = true;
            }
            work_cv_.notify_all();

            // Caller participates as worker 0 immediately.
            run_worker_loop(0ULL);
            // DispatchGuard joins all background workers and clears shared pointers before
            // stack-allocated state, atomics, and mutex leave scope.
        }
        if (first_exc) {
            std::rethrow_exception(first_exc);
        }
    }

private:
    template <typename Fn>
    struct JobState {
        std::remove_reference_t<Fn>* fn;
        std::atomic<size_t>* next_block;
        size_t total;
        size_t block_size;
        size_t num_blocks;
        std::atomic<bool>* failed;
        std::mutex* exc_mtx;
        std::exception_ptr* first_exc;
    };

    struct DispatchGuard {
        StealPool* pool;
        std::atomic<size_t>* rem;
        bool armed = false;

        ~DispatchGuard() noexcept {
            if (!armed) {
                return;
            }
            if (rem->load(std::memory_order_acquire) != 0ULL) {
                std::unique_lock<std::mutex> lk(pool->done_mtx_);
                pool->done_cv_.wait(lk, [&]() {
                    return rem->load(std::memory_order_acquire) == 0ULL;
                });
            }
            std::lock_guard<std::mutex> lk(pool->work_mtx_);
            pool->current_fn_ = nullptr;
            pool->current_ctx_ = nullptr;
            pool->current_active_ = 0ULL;
            pool->remaining_ptr_ = nullptr;
        }
    };

    static void record_exception(std::atomic<bool>& failed, std::mutex& exc_mtx,
                                 std::exception_ptr& first_exc) noexcept {
        failed.store(true, std::memory_order_release);
        std::lock_guard<std::mutex> lk(exc_mtx);
        if (!first_exc) {
            first_exc = std::current_exception();
        }
    }

    static bool& in_worker_tls() noexcept {
        thread_local bool in_worker = false;
        return in_worker;
    }

    explicit StealPool(size_t total_threads) {
        size_t bg = (total_threads > 1ULL) ? (total_threads - 1ULL) : 0ULL;
        workers_.reserve(bg);
        for (size_t i = 0ULL; i < bg; ++i) {
            workers_.emplace_back(&StealPool::worker_main, this, i + 1ULL);
        }
    }

    ~StealPool() {
        {
            std::lock_guard<std::mutex> lk(work_mtx_);
            stop_ = true;
            ++generation_;
        }
        work_cv_.notify_all();
        for (std::thread& t : workers_) {
            if (t.joinable()) {
                t.join();
            }
        }
    }

    StealPool(const StealPool&) = delete;
    StealPool& operator=(const StealPool&) = delete;

    void worker_main(size_t worker_id) {
        in_worker_tls() = true;
        uint64_t seen_gen = 0ULL;
        for (;;) {
            void (*fn_ptr)(void*, size_t) noexcept = nullptr;
            void* ctx = nullptr;
            std::atomic<size_t>* rem = nullptr;
            bool participate = false;
            {
                std::unique_lock<std::mutex> lk(work_mtx_);
                work_cv_.wait(lk, [&]() { return stop_ || generation_ != seen_gen; });
                if (stop_) {
                    return;
                }
                seen_gen = generation_;
                if (worker_id < current_active_ && current_fn_ != nullptr) {
                    fn_ptr = current_fn_;
                    ctx = current_ctx_;
                    rem = remaining_ptr_;
                    participate = true;
                }
            }
            if (participate) {
                fn_ptr(ctx, worker_id);
                if (rem->fetch_sub(1ULL, std::memory_order_acq_rel) == 1ULL) {
                    std::lock_guard<std::mutex> dlk(done_mtx_);
                    done_cv_.notify_one();
                }
            }
        }
    }

    std::mutex dispatch_mtx_;
    std::mutex work_mtx_;
    std::condition_variable work_cv_;
    std::mutex done_mtx_;
    std::condition_variable done_cv_;

    void (*current_fn_)(void*, size_t) noexcept = nullptr;
    void* current_ctx_ = nullptr;
    size_t current_active_ = 0ULL;
    std::atomic<size_t>* remaining_ptr_ = nullptr;
    uint64_t generation_ = 0ULL;
    bool stop_ = false;
    std::vector<std::thread> workers_;
};

// Choose dynamic block size for heterogeneous cores (approx. 5 blocks per worker).
[[nodiscard]] inline size_t compute_steal_block(size_t total, size_t num_threads,
                                                size_t min_block = 64ULL) noexcept {
    if (num_threads <= 1ULL || total <= min_block) {
        return total;
    }
    size_t target_blocks = num_threads * 5ULL;
    size_t blk = total / target_blocks;
    return std::max(min_block, blk);
}

// Run fn(lo, hi) over [0, total) using lock-free atomic work stealing across `num_threads`.
template <typename Fn>
inline void parallel_steal(size_t total, size_t min_block, size_t num_threads, Fn&& fn) {
    if (total == 0ULL) {
        return;
    }
    size_t blk = compute_steal_block(total, num_threads, min_block);
    StealPool::instance().parallel_for_blocks(
        total, blk, num_threads, [&](size_t /*worker_id*/, size_t lo, size_t hi) { fn(lo, hi); });
}

// Run fn(worker_id, lo, hi) when per-worker scratch buffers are needed.
template <typename Fn>
inline void parallel_steal_indexed(size_t total, size_t min_block, size_t num_threads, Fn&& fn) {
    if (total == 0ULL) {
        return;
    }
    size_t blk = compute_steal_block(total, num_threads, min_block);
    StealPool::instance().parallel_for_blocks(total, blk, num_threads, std::forward<Fn>(fn));
}

// Invoke `fn_a()` and `fn_b()` concurrently across 2 threads when parallel execution is enabled.
template <typename FnA, typename FnB>
inline void parallel_invoke_pair(bool allow_parallel, FnA&& fn_a, FnB&& fn_b) {
    if (!allow_parallel || StealPool::instance().max_threads() <= 1ULL) {
        fn_a();
        fn_b();
        return;
    }
    StealPool::instance().parallel_for_blocks(
        2ULL, 1ULL, 2ULL, [&](size_t /*worker_id*/, size_t lo, size_t /*hi*/) {
            if (lo == 0ULL) {
                fn_a();
            } else {
                fn_b();
            }
        });
}

} // namespace fib::common
