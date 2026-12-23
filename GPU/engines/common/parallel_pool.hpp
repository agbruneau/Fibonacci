#pragma once

#include <algorithm>
#include <atomic>
#include <condition_variable>
#include <cstddef>
#include <exception>
#include <functional>
#include <mutex>
#include <thread>
#include <vector>

namespace titan::common {

// Persistent RAII thread pool with cache-line-isolated work stealing index
// (prevents false sharing, E-23) and deadlock-free exception propagation (E-17b).
class ThreadPool {
public:
    explicit ThreadPool(size_t num_threads = 0) {
        size_t target = num_threads;
        if (target == 0) {
            const unsigned int hw = std::thread::hardware_concurrency();
            target = (hw == 0U) ? 1U : static_cast<size_t>(hw);
        }
        num_threads_ = target;
        if (num_threads_ > 1) {
            workers_.reserve(num_threads_ - 1);
            for (size_t i = 0; i < num_threads_ - 1; ++i) {
                workers_.emplace_back([this]() { worker_loop(); });
            }
        }
    }

    ThreadPool(const ThreadPool&) = delete;
    ThreadPool& operator=(const ThreadPool&) = delete;
    ThreadPool(ThreadPool&&) = delete;
    ThreadPool& operator=(ThreadPool&&) = delete;

    ~ThreadPool() noexcept {
        {
            std::lock_guard<std::mutex> lock(mtx_);
            stop_ = true;
        }
        cv_start_.notify_all();
        for (std::thread& t : workers_) {
            if (t.joinable()) {
                t.join();
            }
        }
    }

    [[nodiscard]] size_t thread_count() const noexcept { return num_threads_; }

    void parallel_for(size_t total_items,
                      size_t min_chunk,
                      const std::function<void(size_t begin, size_t end)>& fn) {
        if (total_items == 0) {
            return;
        }
        const size_t effective_min = (min_chunk == 0) ? 1 : min_chunk;
        if (num_threads_ <= 1 || total_items <= effective_min || in_worker_context()) {
            fn(0, total_items);
            return;
        }

        // Serialize external callers of parallel_for on the same pool instance.
        std::lock_guard<std::mutex> call_lock(caller_mtx_);

        {
            std::lock_guard<std::mutex> lock(mtx_);
            job_fn_ = &fn;
            job_total_ = total_items;
            job_min_chunk_ = effective_min;
            first_exception_ = nullptr;
            next_idx_.store(0, std::memory_order_relaxed);
            stop_on_error_.store(false, std::memory_order_relaxed);
            active_workers_ = workers_.size();
            ++generation_;
        }
        cv_start_.notify_all();

        // Calling thread participates in work execution.
        run_slice();

        {
            std::unique_lock<std::mutex> lock(mtx_);
            cv_done_.wait(lock, [this]() { return active_workers_ == 0; });
            job_fn_ = nullptr;
        }

        if (first_exception_) {
            std::exception_ptr ex = first_exception_;
            first_exception_ = nullptr;
            std::rethrow_exception(ex);
        }
    }

private:
    static bool& in_worker_context() noexcept {
        thread_local bool active = false;
        return active;
    }

    void worker_loop() noexcept {
        size_t seen_gen = 0;
        while (true) {
            {
                std::unique_lock<std::mutex> lock(mtx_);
                cv_start_.wait(lock, [this, seen_gen]() {
                    return stop_ || generation_ != seen_gen;
                });
                if (stop_) {
                    return;
                }
                seen_gen = generation_;
            }

            run_slice();

            {
                std::lock_guard<std::mutex> lock(mtx_);
                if (--active_workers_ == 0) {
                    cv_done_.notify_one();
                }
            }
        }
    }

    void run_slice() noexcept {
        const size_t total = job_total_;
        const size_t min_chunk = job_min_chunk_;
        const size_t nthreads = num_threads_;
        const auto* fn = job_fn_;

        struct ContextGuard {
            bool prev;
            ContextGuard() noexcept : prev(in_worker_context()) { in_worker_context() = true; }
            ~ContextGuard() noexcept { in_worker_context() = prev; }
        } guard;

        try {
            while (!stop_on_error_.load(std::memory_order_relaxed)) {
                const size_t cur = next_idx_.load(std::memory_order_relaxed);
                if (cur >= total) {
                    break;
                }
                const size_t rem = total - cur;
                const size_t guided = rem / (4 * nthreads);
                const size_t chunk = std::max(min_chunk, guided);
                const size_t begin = next_idx_.fetch_add(chunk, std::memory_order_relaxed);
                if (begin >= total) {
                    break;
                }
                const size_t end = std::min(total, begin + chunk);
                (*fn)(begin, end);
            }
        } catch (...) {
            stop_on_error_.store(true, std::memory_order_relaxed);
            std::lock_guard<std::mutex> ex_lock(ex_mtx_);
            if (!first_exception_) {
                first_exception_ = std::current_exception();
            }
        }
    }

    size_t num_threads_{1};
    std::vector<std::thread> workers_;

    alignas(64) std::atomic<size_t> next_idx_{0};
    alignas(64) std::atomic<bool> stop_on_error_{false};

    alignas(64) std::mutex caller_mtx_;
    alignas(64) std::mutex mtx_;
    std::condition_variable cv_start_;
    std::condition_variable cv_done_;
    std::mutex ex_mtx_;

    size_t generation_{0};
    size_t active_workers_{0};
    bool stop_{false};

    const std::function<void(size_t, size_t)>* job_fn_{nullptr};
    size_t job_total_{0};
    size_t job_min_chunk_{1};
    std::exception_ptr first_exception_{nullptr};
};

}  // namespace titan::common
