#pragma once

#include <algorithm>
#include <atomic>
#include <cerrno>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <memory>
#include <mutex>
#include <stdexcept>
#include <string>
#include <utility>
#include <vector>

#include "parallel_pool.hpp"

#ifdef __linux__
#include <fcntl.h>
#include <linux/falloc.h>
#include <linux/io_uring.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/types.h>
#include <unistd.h>
#else
#include <fcntl.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>
#endif

namespace titan::common {

static_assert(sizeof(off_t) >= 8, "64-bit off_t required");

// Move-only 2 MiB-aligned THP-backed u64 buffer avoiding single-threaded std::vector zeroing
// page-fault stalls on multi-GiB operands (F(100B) / F(500B) buffers) and enabling zero-copy O_DIRECT.
class HugeU64Vec {
public:
    static constexpr size_t THP_THRESHOLD_LIMBS = 262144U;  // 2 MiB
    static constexpr size_t THP_ALIGN_BYTES = 2ULL << 20U;

    HugeU64Vec() noexcept = default;
    HugeU64Vec(const HugeU64Vec&) = delete;
    HugeU64Vec& operator=(const HugeU64Vec&) = delete;

    HugeU64Vec(HugeU64Vec&& o) noexcept
        : ptr_(o.ptr_), size_(o.size_), cap_(o.cap_), aligned_alloc_(o.aligned_alloc_) {
        o.ptr_ = nullptr;
        o.size_ = 0U;
        o.cap_ = 0U;
        o.aligned_alloc_ = false;
    }

    HugeU64Vec& operator=(HugeU64Vec&& o) noexcept {
        if (this != &o) {
            clear();
            ptr_ = o.ptr_;
            size_ = o.size_;
            cap_ = o.cap_;
            aligned_alloc_ = o.aligned_alloc_;
            o.ptr_ = nullptr;
            o.size_ = 0U;
            o.cap_ = 0U;
            o.aligned_alloc_ = false;
        }
        return *this;
    }

    ~HugeU64Vec() noexcept { clear(); }

    [[nodiscard]] static HugeU64Vec alloc_uninit(size_t n) {
        HugeU64Vec v;
        if (n == 0U) {
            return v;
        }
        const size_t bytes = n * sizeof(uint64_t);
        if (n >= THP_THRESHOLD_LIMBS) {
            void* p = nullptr;
            if (::posix_memalign(&p, THP_ALIGN_BYTES, bytes) != 0 || p == nullptr) {
                throw std::bad_alloc();
            }
#ifdef __linux__
            (void)::madvise(p, bytes, MADV_HUGEPAGE);
#endif
            v.ptr_ = static_cast<uint64_t*>(p);
            v.aligned_alloc_ = true;
        } else {
            v.ptr_ = new uint64_t[n];
            v.aligned_alloc_ = false;
        }
        v.size_ = n;
        v.cap_ = n;
        return v;
    }

    [[nodiscard]] static HugeU64Vec alloc_zero_par(size_t n, ThreadPool& pool) {
        HugeU64Vec v = alloc_uninit(n);
        if (n == 0U) {
            return v;
        }
        if (n >= 65536U && pool.thread_count() > 1U) {
            const size_t nb = std::min<size_t>(pool.thread_count(), n / 32768U);
            pool.parallel_for(nb, 1U, [&](size_t beg, size_t end) {
                for (size_t b = beg; b < end; ++b) {
                    const size_t lo = (b * n) / nb;
                    const size_t hi = ((b + 1U) * n) / nb;
                    std::memset(v.ptr_ + lo, 0, (hi - lo) * sizeof(uint64_t));
                }
            });
        } else {
            std::memset(v.ptr_, 0, n * sizeof(uint64_t));
        }
        return v;
    }

    void prefault_thp_par(ThreadPool& pool) noexcept {
        if (size_ < THP_THRESHOLD_LIMBS || pool.thread_count() <= 1U) {
            return;
        }
        const size_t num_pages = (size_ + THP_THRESHOLD_LIMBS - 1U) / THP_THRESHOLD_LIMBS;
        pool.parallel_for(num_pages, 1U, [&](size_t beg, size_t end) {
            for (size_t p = beg; p < end; ++p) {
                ptr_[p * THP_THRESHOLD_LIMBS] = 0ULL;
            }
        });
    }

    [[nodiscard]] static HugeU64Vec from_vector(const std::vector<uint64_t>& src) {
        HugeU64Vec v = alloc_uninit(src.size());
        if (!src.empty()) {
            std::memcpy(v.ptr_, src.data(), src.size() * sizeof(uint64_t));
        }
        return v;
    }

    [[nodiscard]] std::vector<uint64_t> to_vector() const {
        if (size_ == 0U) {
            return {};
        }
        return std::vector<uint64_t>(ptr_, ptr_ + size_);
    }

    void normalize() noexcept {
        while (size_ > 0U && ptr_[size_ - 1U] == 0ULL) {
            --size_;
        }
    }

    void resize_zero(size_t new_size) {
        if (new_size <= size_) {
            size_ = new_size;
            return;
        }
        if (new_size <= cap_) {
            std::memset(ptr_ + size_, 0, (new_size - size_) * sizeof(uint64_t));
            size_ = new_size;
            return;
        }
        HugeU64Vec grown = alloc_uninit(new_size);
        if (size_ > 0U) {
            std::memcpy(grown.ptr_, ptr_, size_ * sizeof(uint64_t));
        }
        std::memset(grown.ptr_ + size_, 0, (new_size - size_) * sizeof(uint64_t));
        *this = std::move(grown);
    }

    void push_back_carry(uint64_t w) {
        if (size_ < cap_) {
            ptr_[size_++] = w;
            return;
        }
        HugeU64Vec grown = alloc_uninit(size_ + 1U);
        if (size_ > 0U) {
            std::memcpy(grown.ptr_, ptr_, size_ * sizeof(uint64_t));
        }
        grown.ptr_[size_] = w;
        *this = std::move(grown);
    }

    void clear() noexcept {
        if (ptr_ != nullptr) {
            if (aligned_alloc_) {
                std::free(ptr_);
            } else {
                delete[] ptr_;
            }
            ptr_ = nullptr;
        }
        size_ = 0U;
        cap_ = 0U;
        aligned_alloc_ = false;
    }

    [[nodiscard]] uint64_t* data() noexcept { return ptr_; }
    [[nodiscard]] const uint64_t* data() const noexcept { return ptr_; }
    [[nodiscard]] size_t size() const noexcept { return size_; }
    [[nodiscard]] bool empty() const noexcept { return size_ == 0U; }
    [[nodiscard]] uint64_t& operator[](size_t i) noexcept { return ptr_[i]; }
    [[nodiscard]] uint64_t operator[](size_t i) const noexcept { return ptr_[i]; }
    [[nodiscard]] uint64_t& back() noexcept { return ptr_[size_ - 1U]; }
    [[nodiscard]] uint64_t back() const noexcept { return ptr_[size_ - 1U]; }

private:
    uint64_t* ptr_{nullptr};
    size_t size_{0U};
    size_t cap_{0U};
    bool aligned_alloc_{false};
};

enum class IoBackendMode : uint8_t {
    IoUringDirect = 0,
    PreadPoolDirect = 1,
    BufferedFadvise = 2,
};

[[nodiscard]] inline const char* io_backend_mode_name(IoBackendMode mode) noexcept {
    switch (mode) {
        case IoBackendMode::IoUringDirect:
            return "io_uring_direct";
        case IoBackendMode::PreadPoolDirect:
            return "pread_pool_direct";
        case IoBackendMode::BufferedFadvise:
            return "buffered_fadvise";
    }
    return "buffered_fadvise";
}

class SlabDiskTracker {
public:
    static constexpr size_t MAX_ACTIVE_SLABS = 1024;
    static constexpr size_t MAX_SLAB_PATH_LEN = 4096;

    uint64_t next_slab_id() noexcept {
        return next_id_.fetch_add(1, std::memory_order_relaxed);
    }

    void on_alloc(uint64_t bytes) noexcept {
        if (bytes == 0ULL) {
            return;
        }
        const uint64_t cur =
            live_bytes_.fetch_add(bytes, std::memory_order_relaxed) + bytes;
        uint64_t prev_peak = peak_bytes_.load(std::memory_order_relaxed);
        while (cur > prev_peak &&
               !peak_bytes_.compare_exchange_weak(
                   prev_peak, cur, std::memory_order_relaxed,
                   std::memory_order_relaxed)) {
        }
    }

    void on_free(uint64_t bytes) noexcept {
        if (bytes == 0ULL) {
            return;
        }
        uint64_t cur = live_bytes_.load(std::memory_order_relaxed);
        while (true) {
            const uint64_t next = (cur > bytes) ? (cur - bytes) : 0ULL;
            if (live_bytes_.compare_exchange_weak(
                    cur, next, std::memory_order_relaxed,
                    std::memory_order_relaxed)) {
                break;
            }
        }
    }

    void on_read(uint64_t bytes) noexcept {
        total_read_bytes_.fetch_add(bytes, std::memory_order_relaxed);
    }

    void on_write(uint64_t bytes) noexcept {
        total_write_bytes_.fetch_add(bytes, std::memory_order_relaxed);
    }

    [[nodiscard]] uint64_t live_bytes() const noexcept {
        return live_bytes_.load(std::memory_order_relaxed);
    }

    [[nodiscard]] uint64_t peak_bytes() const noexcept {
        return peak_bytes_.load(std::memory_order_relaxed);
    }

    [[nodiscard]] uint64_t total_read_bytes() const noexcept {
        return total_read_bytes_.load(std::memory_order_relaxed);
    }

    [[nodiscard]] uint64_t total_write_bytes() const noexcept {
        return total_write_bytes_.load(std::memory_order_relaxed);
    }

    void record_io_backend(IoBackendMode mode) noexcept {
        last_io_backend_.store(static_cast<uint8_t>(mode), std::memory_order_relaxed);
        has_io_backend_.store(true, std::memory_order_release);
    }

    [[nodiscard]] bool has_io_backend() const noexcept {
        return has_io_backend_.load(std::memory_order_acquire);
    }

    [[nodiscard]] IoBackendMode io_backend_mode() const noexcept {
        return static_cast<IoBackendMode>(
            last_io_backend_.load(std::memory_order_relaxed));
    }

    [[nodiscard]] const char* io_backend_mode_str() const noexcept {
        return io_backend_mode_name(io_backend_mode());
    }

    static int register_active_path(const char* path) noexcept {
        if (path == nullptr || path[0] == '\0') {
            return -1;
        }
        const size_t len = std::strlen(path);
        if (len >= MAX_SLAB_PATH_LEN) {
            return -1;
        }
        auto& table = active_registry();
        for (size_t i = 0; i < MAX_ACTIVE_SLABS; ++i) {
            int expected = 0;
            if (table[i].state.compare_exchange_strong(
                    expected, 1, std::memory_order_acq_rel,
                    std::memory_order_relaxed)) {
                std::memcpy(table[i].path, path, len + 1);
                table[i].state.store(2, std::memory_order_release);
                return static_cast<int>(i);
            }
        }
        return -1;
    }

    static void unregister_active_path(int slot) noexcept {
        if (slot < 0 || static_cast<size_t>(slot) >= MAX_ACTIVE_SLABS) {
            return;
        }
        auto& entry = active_registry()[static_cast<size_t>(slot)];
        entry.state.store(1, std::memory_order_release);
        entry.path[0] = '\0';
        entry.state.store(0, std::memory_order_release);
    }

    static void emergency_cleanup_signal_safe() noexcept {
        auto& table = active_registry();
        for (size_t i = 0; i < MAX_ACTIVE_SLABS; ++i) {
            if (table[i].state.load(std::memory_order_acquire) == 2 &&
                table[i].path[0] != '\0') {
                (void)::unlink(table[i].path);
            }
        }
    }

private:
    struct ActiveSlot {
        std::atomic<int> state{0};
        char path[MAX_SLAB_PATH_LEN]{};
    };

    static ActiveSlot (&active_registry() noexcept)[MAX_ACTIVE_SLABS] {
        static ActiveSlot table[MAX_ACTIVE_SLABS];
        return table;
    }

    std::atomic<uint64_t> next_id_{1};
    std::atomic<uint64_t> live_bytes_{0};
    std::atomic<uint64_t> peak_bytes_{0};
    std::atomic<uint64_t> total_read_bytes_{0};
    std::atomic<uint64_t> total_write_bytes_{0};
    std::atomic<uint8_t> last_io_backend_{
        static_cast<uint8_t>(IoBackendMode::BufferedFadvise)};
    std::atomic<bool> has_io_backend_{false};
};

struct SlabIoConfig {
    std::string spill_dir;
    bool punch_hole{true};
    bool prefer_io_uring{true};
    bool force_buffered_fallback{false};
    bool simulate_io_uring_eperm{false};
    bool simulate_odirect_einval{false};
    uint64_t punch_granularity_bytes{4ULL << 20};
    uint64_t prealloc_window_bytes{64ULL << 20};
    uint64_t io_block_bytes{2ULL << 20};
    uint32_t queue_depth{16};
    uint32_t direct_pool_threads{2};
};

// Stage 2 O_DIRECT backend: dedicated 2..4-thread pread/pwrite worker pool over
// disjoint 2 MiB-aligned slices of the same fd_ (0 libaio, 0 liburing, TSan-clean).
// The worker pool is initialized lazily on the first multi-slice transfer (> io_block_bytes)
// so small slabs execute O_DIRECT inline with zero thread-spawn overhead.
class DirectPreadPoolEngine {
public:
    explicit DirectPreadPoolEngine(uint32_t num_threads = 2) noexcept
        : num_threads_(std::clamp<uint32_t>(num_threads, 2U, 4U)) {}

    DirectPreadPoolEngine(const DirectPreadPoolEngine&) = delete;
    DirectPreadPoolEngine& operator=(const DirectPreadPoolEngine&) = delete;
    DirectPreadPoolEngine(DirectPreadPoolEngine&&) noexcept = default;
    DirectPreadPoolEngine& operator=(DirectPreadPoolEngine&&) noexcept = default;
    ~DirectPreadPoolEngine() noexcept = default;

    [[nodiscard]] uint32_t thread_count() const noexcept { return num_threads_; }

    int pread_direct_rc(int fd, void* aligned_buf, size_t len, uint64_t off,
                        size_t io_block_bytes = (2ULL << 20)) noexcept {
        return submit_io_rc(fd, aligned_buf, len, off, false, io_block_bytes);
    }

    int pwrite_direct_rc(int fd, const void* aligned_buf, size_t len,
                         uint64_t off,
                         size_t io_block_bytes = (2ULL << 20)) noexcept {
        return submit_io_rc(fd, const_cast<void*>(aligned_buf), len, off, true,
                            io_block_bytes);
    }

private:
    int submit_io_rc(int fd, void* aligned_buf, size_t len, uint64_t off,
                     bool is_write, size_t io_block_bytes) noexcept {
        if (len == 0U) {
            return 0;
        }
        const size_t blk =
            std::max<size_t>(4096U, io_block_bytes & ~static_cast<size_t>(4095U));
        auto* raw = static_cast<uint8_t*>(aligned_buf);
        const size_t num_slices = (len + blk - 1U) / blk;
        std::atomic<int> first_err{0};

        auto exec_slice = [&](size_t s) noexcept {
            const size_t slice_off = s * blk;
            const size_t slice_len = std::min<size_t>(blk, len - slice_off);
            size_t done = 0U;
            while (done < slice_len) {
                if (first_err.load(std::memory_order_acquire) != 0) {
                    return;
                }
                const ssize_t rc =
                    is_write
                        ? ::pwrite(fd, raw + slice_off + done, slice_len - done,
                                   static_cast<off_t>(off + slice_off + done))
                        : ::pread(fd, raw + slice_off + done, slice_len - done,
                                  static_cast<off_t>(off + slice_off + done));
                if (rc < 0) {
                    if (errno == EINTR) {
                        continue;
                    }
                    int expected = 0;
                    (void)first_err.compare_exchange_strong(
                        expected, errno, std::memory_order_acq_rel,
                        std::memory_order_relaxed);
                    return;
                }
                if (rc == 0) {
                    if (is_write) {
                        int expected = 0;
                        (void)first_err.compare_exchange_strong(
                            expected, EIO, std::memory_order_acq_rel,
                            std::memory_order_relaxed);
                        return;
                    }
                    std::memset(raw + slice_off + done, 0, slice_len - done);
                    return;
                }
                done += static_cast<size_t>(rc);
            }
        };

        if (num_slices <= 1U) {
            exec_slice(0U);
        } else {
            if (!pool_) {
                try {
                    pool_ = std::make_unique<ThreadPool>(num_threads_);
                } catch (...) {
                    return ENOMEM;
                }
            }
            pool_->parallel_for(num_slices, 1U, [&](size_t beg, size_t end) {
                for (size_t s = beg; s < end; ++s) {
                    if (first_err.load(std::memory_order_acquire) != 0) {
                        return;
                    }
                    exec_slice(s);
                }
            });
        }
        return first_err.load(std::memory_order_acquire);
    }

    uint32_t num_threads_{2};
    std::unique_ptr<ThreadPool> pool_;
};

class IoUringEngine {
public:
    explicit IoUringEngine(uint32_t qd = 16) noexcept {
#ifdef __linux__
        const uint32_t clamped_qd = std::clamp<uint32_t>(qd, 1U, 64U);
        struct io_uring_params params {};
        const long fd = ::syscall(__NR_io_uring_setup, clamped_qd, &params);
        if (fd < 0) {
            available_ = false;
            return;
        }
        ring_fd_ = static_cast<int>(fd);
        sq_ring_sz_ = static_cast<size_t>(params.sq_off.array) +
                      static_cast<size_t>(params.sq_entries) * sizeof(uint32_t);
        cq_ring_sz_ = static_cast<size_t>(params.cq_off.cqes) +
                      static_cast<size_t>(params.cq_entries) *
                          sizeof(struct io_uring_cqe);
        if ((params.features & IORING_FEAT_SINGLE_MMAP) != 0U) {
            const size_t unified = std::max(sq_ring_sz_, cq_ring_sz_);
            sq_ring_sz_ = unified;
            cq_ring_sz_ = unified;
            single_mmap_ = true;
        }

        sq_ring_ptr_ = ::mmap(nullptr, sq_ring_sz_, PROT_READ | PROT_WRITE,
                              MAP_SHARED | MAP_POPULATE, ring_fd_,
                              IORING_OFF_SQ_RING);
        if (sq_ring_ptr_ == MAP_FAILED) {
            sq_ring_ptr_ = nullptr;
            cleanup();
            return;
        }

        if (single_mmap_) {
            cq_ring_ptr_ = sq_ring_ptr_;
        } else {
            cq_ring_ptr_ = ::mmap(nullptr, cq_ring_sz_, PROT_READ | PROT_WRITE,
                                  MAP_SHARED | MAP_POPULATE, ring_fd_,
                                  IORING_OFF_CQ_RING);
            if (cq_ring_ptr_ == MAP_FAILED) {
                cq_ring_ptr_ = nullptr;
                cleanup();
                return;
            }
        }

        sqes_sz_ = static_cast<size_t>(params.sq_entries) *
                   sizeof(struct io_uring_sqe);
        sqes_ = static_cast<struct io_uring_sqe*>(
            ::mmap(nullptr, sqes_sz_, PROT_READ | PROT_WRITE,
                   MAP_SHARED | MAP_POPULATE, ring_fd_, IORING_OFF_SQES));
        if (sqes_ == MAP_FAILED) {
            sqes_ = nullptr;
            cleanup();
            return;
        }

        auto* sq_base = static_cast<uint8_t*>(sq_ring_ptr_);
        auto* cq_base = static_cast<uint8_t*>(cq_ring_ptr_);
        sq_tail_ = reinterpret_cast<uint32_t*>(sq_base + params.sq_off.tail);
        sq_ring_mask_ =
            *reinterpret_cast<uint32_t*>(sq_base + params.sq_off.ring_mask);
        sq_ring_entries_ =
            *reinterpret_cast<uint32_t*>(sq_base + params.sq_off.ring_entries);
        sq_array_ = reinterpret_cast<uint32_t*>(sq_base + params.sq_off.array);

        cq_head_ = reinterpret_cast<uint32_t*>(cq_base + params.cq_off.head);
        cq_tail_ = reinterpret_cast<uint32_t*>(cq_base + params.cq_off.tail);
        cq_ring_mask_ =
            *reinterpret_cast<uint32_t*>(cq_base + params.cq_off.ring_mask);
        cqes_ = reinterpret_cast<struct io_uring_cqe*>(cq_base +
                                                       params.cq_off.cqes);

        qd_ = std::min<uint32_t>(clamped_qd, sq_ring_entries_);
        available_ = (qd_ > 0U);
#else
        (void)qd;
        available_ = false;
#endif
    }

    IoUringEngine(const IoUringEngine&) = delete;
    IoUringEngine& operator=(const IoUringEngine&) = delete;

    IoUringEngine(IoUringEngine&& other) noexcept {
        move_from(std::move(other));
    }

    IoUringEngine& operator=(IoUringEngine&& other) noexcept {
        if (this != &other) {
            cleanup();
            move_from(std::move(other));
        }
        return *this;
    }

    ~IoUringEngine() noexcept {
        cleanup();
    }

    [[nodiscard]] bool is_available() const noexcept {
        return available_;
    }

    int pread_direct_rc(int fd, void* aligned_buf, size_t len, uint64_t off,
                        size_t io_block_bytes = (2ULL << 20)) noexcept {
        return submit_io_rc(fd, aligned_buf, len, off, false, io_block_bytes);
    }

    int pwrite_direct_rc(int fd, const void* aligned_buf, size_t len,
                         uint64_t off,
                         size_t io_block_bytes = (2ULL << 20)) noexcept {
        return submit_io_rc(fd, const_cast<void*>(aligned_buf), len, off, true,
                            io_block_bytes);
    }

    void pread_direct(int fd, void* aligned_buf, size_t len, uint64_t off) {
        const int rc = pread_direct_rc(fd, aligned_buf, len, off);
        if (rc != 0) {
            throw std::runtime_error("IoUringEngine::pread_direct failed: errno=" +
                                     std::to_string(rc));
        }
    }

    void pwrite_direct(int fd, const void* aligned_buf, size_t len,
                       uint64_t off) {
        const int rc = pwrite_direct_rc(fd, aligned_buf, len, off);
        if (rc != 0) {
            throw std::runtime_error("IoUringEngine::pwrite_direct failed: errno=" +
                                     std::to_string(rc));
        }
    }

private:
#ifdef __linux__
    struct PendingOp {
        size_t buf_off{0};
        size_t expected{0};
        size_t done{0};
        uint64_t file_off{0};
    };

    int submit_io_rc(int fd, void* aligned_buf, size_t len, uint64_t off,
                     bool is_write, size_t io_block_bytes) noexcept {
        if (!available_) {
            return ENOSYS;
        }
        if (len == 0U) {
            return 0;
        }
        const size_t blk =
            std::max<size_t>(4096U, io_block_bytes & ~static_cast<size_t>(4095U));
        auto* raw = static_cast<uint8_t*>(aligned_buf);

        const size_t max_batch = std::min<size_t>(qd_, 64U);
        size_t cursor = 0;
        while (cursor < len) {
            std::array<PendingOp, 64> batch{};
            size_t batch_len = 0U;
            while (cursor < len && batch_len < max_batch) {
                const size_t chunk = std::min<size_t>(blk, len - cursor);
                batch[batch_len++] = PendingOp{cursor, chunk, 0U, off + cursor};
                cursor += chunk;
            }

            while (true) {
                uint32_t submitted = 0;
                uint32_t tail =
                    __atomic_load_n(sq_tail_, __ATOMIC_RELAXED);
                for (size_t i = 0; i < batch_len; ++i) {
                    const PendingOp& op = batch[i];
                    if (op.done >= op.expected) {
                        continue;
                    }
                    const uint32_t idx = (tail + submitted) & sq_ring_mask_;
                    struct io_uring_sqe& sqe = sqes_[idx];
                    std::memset(&sqe, 0, sizeof(sqe));
                    sqe.opcode = is_write ? IORING_OP_WRITE : IORING_OP_READ;
                    sqe.fd = fd;
                    sqe.off = op.file_off + op.done;
                    sqe.addr = static_cast<uint64_t>(
                        reinterpret_cast<uintptr_t>(raw + op.buf_off + op.done));
                    sqe.len = static_cast<uint32_t>(op.expected - op.done);
                    sqe.user_data = static_cast<uint64_t>(i);
                    sq_array_[idx] = idx;
                    ++submitted;
                }
                if (submitted == 0U) {
                    break;
                }

                __atomic_store_n(sq_tail_, tail + submitted, __ATOMIC_RELEASE);

                uint32_t reaped = 0;
                int first_err = 0;
                while (reaped < submitted) {
                    const uint32_t need = submitted - reaped;
                    const long ret = ::syscall(
                        __NR_io_uring_enter, ring_fd_,
                        (reaped == 0U) ? submitted : 0U, need,
                        IORING_ENTER_GETEVENTS, nullptr,
                        static_cast<size_t>(0));
                    if (ret < 0) {
                        if (errno == EINTR) {
                            continue;
                        }
                        return errno;
                    }

                    uint32_t c_head =
                        __atomic_load_n(cq_head_, __ATOMIC_RELAXED);
                    const uint32_t c_tail =
                        __atomic_load_n(cq_tail_, __ATOMIC_ACQUIRE);
                    while (c_head != c_tail && reaped < submitted) {
                        const struct io_uring_cqe& cqe =
                            cqes_[c_head & cq_ring_mask_];
                        const size_t idx = static_cast<size_t>(cqe.user_data);
                        const int32_t res = cqe.res;
                        if (res < 0) {
                            if (first_err == 0) {
                                first_err = -res;
                            }
                        } else if (res == 0) {
                            if (is_write) {
                                if (first_err == 0) {
                                    first_err = EIO;
                                }
                            } else if (idx < batch_len) {
                                PendingOp& op = batch[idx];
                                std::memset(raw + op.buf_off + op.done, 0,
                                            op.expected - op.done);
                                op.done = op.expected;
                            }
                        } else if (idx < batch_len) {
                            batch[idx].done += static_cast<size_t>(res);
                        }
                        ++c_head;
                        ++reaped;
                    }
                    __atomic_store_n(cq_head_, c_head, __ATOMIC_RELEASE);
                }

                if (first_err != 0) {
                    return first_err;
                }
            }
        }
        return 0;
    }
#else
    int submit_io_rc(int, void*, size_t, uint64_t, bool, size_t) noexcept {
        return ENOSYS;
    }
#endif

    void move_from(IoUringEngine&& other) noexcept {
        ring_fd_ = other.ring_fd_;
        available_ = other.available_;
        single_mmap_ = other.single_mmap_;
        qd_ = other.qd_;
        sq_ring_ptr_ = other.sq_ring_ptr_;
        cq_ring_ptr_ = other.cq_ring_ptr_;
        sq_ring_sz_ = other.sq_ring_sz_;
        cq_ring_sz_ = other.cq_ring_sz_;
        sqes_ = other.sqes_;
        sqes_sz_ = other.sqes_sz_;
        sq_tail_ = other.sq_tail_;
        sq_ring_mask_ = other.sq_ring_mask_;
        sq_ring_entries_ = other.sq_ring_entries_;
        sq_array_ = other.sq_array_;
        cq_head_ = other.cq_head_;
        cq_tail_ = other.cq_tail_;
        cq_ring_mask_ = other.cq_ring_mask_;
        cqes_ = other.cqes_;

        other.ring_fd_ = -1;
        other.available_ = false;
        other.single_mmap_ = false;
        other.sq_ring_ptr_ = nullptr;
        other.cq_ring_ptr_ = nullptr;
        other.sqes_ = nullptr;
    }

    void cleanup() noexcept {
#ifdef __linux__
        if (sqes_ != nullptr) {
            (void)::munmap(sqes_, sqes_sz_);
            sqes_ = nullptr;
        }
        if (cq_ring_ptr_ != nullptr && !single_mmap_) {
            (void)::munmap(cq_ring_ptr_, cq_ring_sz_);
        }
        cq_ring_ptr_ = nullptr;
        if (sq_ring_ptr_ != nullptr) {
            (void)::munmap(sq_ring_ptr_, sq_ring_sz_);
            sq_ring_ptr_ = nullptr;
        }
        if (ring_fd_ >= 0) {
            (void)::close(ring_fd_);
            ring_fd_ = -1;
        }
#endif
        available_ = false;
    }

    int ring_fd_{-1};
    bool available_{false};
    bool single_mmap_{false};
    uint32_t qd_{0};
    void* sq_ring_ptr_{nullptr};
    void* cq_ring_ptr_{nullptr};
    size_t sq_ring_sz_{0};
    size_t cq_ring_sz_{0};
#ifdef __linux__
    struct io_uring_sqe* sqes_{nullptr};
    struct io_uring_cqe* cqes_{nullptr};
#else
    void* sqes_{nullptr};
    void* cqes_{nullptr};
#endif
    size_t sqes_sz_{0};
    uint32_t* sq_tail_{nullptr};
    uint32_t sq_ring_mask_{0};
    uint32_t sq_ring_entries_{0};
    uint32_t* sq_array_{nullptr};
    uint32_t* cq_head_{nullptr};
    uint32_t* cq_tail_{nullptr};
    uint32_t cq_ring_mask_{0};
};

class SlabFile {
public:
    static constexpr uint64_t SECTOR_ALIGN = 4096ULL;

    SlabFile(const SlabIoConfig& cfg, SlabDiskTracker* tracker,
             uint64_t initial_limbs = 0)
        : cfg_(cfg), tracker_(tracker) {
        if (cfg_.spill_dir.empty()) {
            throw std::invalid_argument("SlabFile: spill_dir must not be empty");
        }
        punch_gran_ = std::clamp<uint64_t>(
            (cfg_.punch_granularity_bytes / SECTOR_ALIGN) * SECTOR_ALIGN,
            SECTOR_ALIGN, 16ULL << 20);
        prealloc_window_ = std::clamp<uint64_t>(
            (cfg_.prealloc_window_bytes / SECTOR_ALIGN) * SECTOR_ALIGN,
            4ULL << 20, 256ULL << 20);
        io_block_bytes_ = std::clamp<uint64_t>(
            (cfg_.io_block_bytes / SECTOR_ALIGN) * SECTOR_ALIGN,
            SECTOR_ALIGN, 16ULL << 20);

        const uint64_t id =
            (tracker_ != nullptr)
                ? tracker_->next_slab_id()
                : fallback_id_counter().fetch_add(1, std::memory_order_relaxed);
        path_ = cfg_.spill_dir + "/.fibtitan_slab_" +
                std::to_string(::getpid()) + "_" + std::to_string(id) + ".bin";

        const int base_flags = O_RDWR | O_CREAT | O_EXCL | O_CLOEXEC;
        bool opened = false;
#ifdef __linux__
        if (!cfg_.force_buffered_fallback && !cfg_.simulate_odirect_einval) {
            fd_ = ::open(path_.c_str(), base_flags | O_DIRECT, 0600);
            if (fd_ >= 0) {
                use_direct_ = true;
                opened = true;
                if (cfg_.prefer_io_uring && !cfg_.simulate_io_uring_eperm) {
                    auto candidate =
                        std::make_unique<IoUringEngine>(cfg_.queue_depth);
                    if (candidate->is_available()) {
                        uring_ = std::move(candidate);
                        use_uring_ = true;
                        backend_mode_ = IoBackendMode::IoUringDirect;
                    }
                }
                if (!uring_) {
                    pread_pool_ = std::make_unique<DirectPreadPoolEngine>(
                        cfg_.direct_pool_threads);
                    use_uring_ = false;
                    backend_mode_ = IoBackendMode::PreadPoolDirect;
                }
            } else if (errno == EINVAL || errno == EOPNOTSUPP) {
                use_direct_ = false;
                use_uring_ = false;
            } else {
                throw std::runtime_error("SlabFile: open(O_DIRECT) failed for " +
                                         path_ + ": errno=" +
                                         std::to_string(errno));
            }
        }
#endif
        if (!opened) {
            uring_.reset();
            pread_pool_.reset();
            use_direct_ = false;
            use_uring_ = false;
            backend_mode_ = IoBackendMode::BufferedFadvise;
            fd_ = ::open(path_.c_str(), base_flags, 0600);
            if (fd_ < 0) {
                throw std::runtime_error("SlabFile: open failed for " + path_ +
                                         ": errno=" + std::to_string(errno));
            }
        }

        if (tracker_ != nullptr) {
            tracker_->record_io_backend(backend_mode_);
        }

        active_slot_ = SlabDiskTracker::register_active_path(path_.c_str());

        if (initial_limbs > 0ULL) {
            size_limbs_ = initial_limbs;
            file_size_bytes_ = initial_limbs * sizeof(uint64_t);
            live_bytes_ = file_size_bytes_;
            if (tracker_ != nullptr) {
                tracker_->on_alloc(live_bytes_);
            }
        }
    }

    SlabFile(const SlabFile&) = delete;
    SlabFile& operator=(const SlabFile&) = delete;

    SlabFile(SlabFile&& other) noexcept {
        move_from(std::move(other));
    }

    SlabFile& operator=(SlabFile&& other) noexcept {
        if (this != &other) {
            destroy();
            move_from(std::move(other));
        }
        return *this;
    }

    ~SlabFile() noexcept {
        destroy();
    }

    void read_limbs(uint64_t limb_offset, uint64_t* dst, size_t count) const {
        if (count == 0U) {
            return;
        }
        const uint64_t byte_off = limb_offset * sizeof(uint64_t);
        const uint64_t byte_len =
            static_cast<uint64_t>(count) * sizeof(uint64_t);
        if (byte_off >= file_size_bytes_) {
            std::memset(dst, 0, static_cast<size_t>(byte_len));
            return;
        }
        const uint64_t readable =
            std::min<uint64_t>(byte_len, file_size_bytes_ - byte_off);
        std::lock_guard<std::mutex> lock(io_mu_);
        read_bytes_locked(byte_off, reinterpret_cast<uint8_t*>(dst),
                          static_cast<size_t>(readable));
        if (readable < byte_len) {
            std::memset(reinterpret_cast<uint8_t*>(dst) + readable, 0,
                        static_cast<size_t>(byte_len - readable));
        }
        if (tracker_ != nullptr) {
            tracker_->on_read(readable);
        }
    }

    void write_limbs_at(uint64_t limb_offset, const uint64_t* src,
                        size_t count) {
        if (count == 0U) {
            return;
        }
        const uint64_t byte_off = limb_offset * sizeof(uint64_t);
        const uint64_t byte_len =
            static_cast<uint64_t>(count) * sizeof(uint64_t);
        const uint64_t byte_end = byte_off + byte_len;

        std::lock_guard<std::mutex> lock(io_mu_);
        maybe_rolling_prealloc_locked(byte_end);
        write_bytes_locked(byte_off, reinterpret_cast<const uint8_t*>(src),
                           static_cast<size_t>(byte_len));

        if (byte_end > file_size_bytes_) {
            const uint64_t growth = byte_end - file_size_bytes_;
            file_size_bytes_ = byte_end;
            live_bytes_ += growth;
            if (tracker_ != nullptr) {
                tracker_->on_alloc(growth);
            }
        }
        if (limb_offset + count > size_limbs_) {
            size_limbs_ = limb_offset + count;
        }
        if (tracker_ != nullptr) {
            tracker_->on_write(byte_len);
        }
    }

    void punch_range(uint64_t byte_off, uint64_t byte_len) {
        if (!cfg_.punch_hole || byte_len == 0ULL || fd_ < 0) {
            return;
        }
        std::lock_guard<std::mutex> lock(io_mu_);
        punch_range_locked(byte_off, byte_len);
    }

    void punch_consumed_prefix(uint64_t consumed_bytes) {
        if (!cfg_.punch_hole || fd_ < 0) {
            return;
        }
        std::lock_guard<std::mutex> lock(io_mu_);
        const uint64_t clamped = std::min(consumed_bytes, file_size_bytes_);
        if (clamped <= punched_prefix_bytes_) {
            return;
        }
        const uint64_t avail = clamped - punched_prefix_bytes_;
        if (avail < punch_gran_ && clamped < file_size_bytes_) {
            return;
        }
        const uint64_t chunk = (clamped == file_size_bytes_)
                                   ? avail
                                   : (avail / punch_gran_) * punch_gran_;
        if (chunk == 0ULL) {
            return;
        }
        const uint64_t target_end = punched_prefix_bytes_ + chunk;
        punch_range_locked(punched_prefix_bytes_, chunk);
        punched_prefix_bytes_ = target_end;
        if (clamped == file_size_bytes_ && prealloc_end_ > file_size_bytes_) {
#ifdef __linux__
            (void)::fallocate(fd_, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE,
                              static_cast<off_t>(file_size_bytes_),
                              static_cast<off_t>(prealloc_end_ - file_size_bytes_));
#endif
        }
    }

    [[nodiscard]] uint64_t live_bytes() const noexcept {
        return live_bytes_;
    }

    [[nodiscard]] uint64_t size_limbs() const noexcept {
        return size_limbs_;
    }

    [[nodiscard]] bool using_io_uring() const noexcept {
        return use_uring_;
    }

    [[nodiscard]] bool using_direct_io() const noexcept {
        return use_direct_;
    }

    [[nodiscard]] IoBackendMode io_backend_enum() const noexcept {
        return backend_mode_;
    }

    [[nodiscard]] const char* io_backend_mode() const noexcept {
        return io_backend_mode_name(backend_mode_);
    }

    [[nodiscard]] const std::string& path() const noexcept {
        return path_;
    }

    [[nodiscard]] int fd() const noexcept {
        return fd_;
    }

private:
    struct AlignedBuffer {
        uint8_t* ptr{nullptr};
        size_t size{0};

        AlignedBuffer() = default;
        AlignedBuffer(const AlignedBuffer&) = delete;
        AlignedBuffer& operator=(const AlignedBuffer&) = delete;

        AlignedBuffer(AlignedBuffer&& other) noexcept
            : ptr(other.ptr), size(other.size) {
            other.ptr = nullptr;
            other.size = 0;
        }

        AlignedBuffer& operator=(AlignedBuffer&& other) noexcept {
            if (this != &other) {
                reset();
                ptr = other.ptr;
                size = other.size;
                other.ptr = nullptr;
                other.size = 0;
            }
            return *this;
        }

        ~AlignedBuffer() noexcept {
            reset();
        }

        void ensure(size_t needed) {
            if (size >= needed && ptr != nullptr) {
                return;
            }
            reset();
            const size_t align = (needed >= (2ULL << 20)) ? (2ULL << 20) : SECTOR_ALIGN;
            void* mem = nullptr;
            const int rc = ::posix_memalign(&mem, align, needed);
            if (rc != 0 || mem == nullptr) {
                throw std::bad_alloc();
            }
#ifdef __linux__
            if (needed >= (2ULL << 20)) {
                (void)::madvise(mem, needed, MADV_HUGEPAGE);
            }
#endif
            ptr = static_cast<uint8_t*>(mem);
            size = needed;
        }

        void reset() noexcept {
            if (ptr != nullptr) {
                std::free(ptr);
                ptr = nullptr;
                size = 0;
            }
        }
    };

    static std::atomic<uint64_t>& fallback_id_counter() noexcept {
        static std::atomic<uint64_t> counter{1};
        return counter;
    }

    void downgrade_uring_to_pread_pool_locked() const {
        uring_.reset();
        use_uring_ = false;
        if (!pread_pool_) {
            pread_pool_ = std::make_unique<DirectPreadPoolEngine>(
                cfg_.direct_pool_threads);
        }
        backend_mode_ = IoBackendMode::PreadPoolDirect;
        if (tracker_ != nullptr) {
            tracker_->record_io_backend(backend_mode_);
        }
    }

    void downgrade_to_buffered_locked() const noexcept {
#ifdef __linux__
        if (fd_ >= 0) {
            const int flags = ::fcntl(fd_, F_GETFL, 0);
            if (flags >= 0) {
                (void)::fcntl(fd_, F_SETFL, flags & ~O_DIRECT);
            }
        }
#endif
        use_direct_ = false;
        use_uring_ = false;
        backend_mode_ = IoBackendMode::BufferedFadvise;
        uring_.reset();
        pread_pool_.reset();
        if (tracker_ != nullptr) {
            tracker_->record_io_backend(backend_mode_);
        }
    }

    void maybe_rolling_prealloc_locked(uint64_t byte_end) {
#ifdef __linux__
        if (byte_end < prealloc_window_) {
            return;
        }
        while (prealloc_end_ < byte_end) {
            const off_t start = static_cast<off_t>(prealloc_end_);
            const off_t len = static_cast<off_t>(prealloc_window_);
            if (::fallocate(fd_, FALLOC_FL_KEEP_SIZE, start, len) != 0) {
                break;
            }
            prealloc_end_ += prealloc_window_;
        }
#else
        (void)byte_end;
#endif
    }

    void read_bytes_buffered_locked(uint64_t byte_off, uint8_t* dst,
                                    size_t len) const {
        size_t done = 0;
        while (done < len) {
            const ssize_t r = ::pread(fd_, dst + done, len - done,
                                      static_cast<off_t>(byte_off + done));
            if (r < 0) {
                if (errno == EINTR) {
                    continue;
                }
                throw std::runtime_error("SlabFile: pread failed: errno=" +
                                         std::to_string(errno));
            }
            if (r == 0) {
                std::memset(dst + done, 0, len - done);
                break;
            }
            done += static_cast<size_t>(r);
        }
#ifdef __linux__
        (void)::posix_fadvise(fd_, static_cast<off_t>(byte_off),
                              static_cast<off_t>(len), POSIX_FADV_DONTNEED);
#endif
    }

    void write_bytes_buffered_locked(uint64_t byte_off, const uint8_t* src,
                                     size_t len) const {
        size_t done = 0;
        while (done < len) {
            const ssize_t w = ::pwrite(fd_, src + done, len - done,
                                       static_cast<off_t>(byte_off + done));
            if (w < 0) {
                if (errno == EINTR) {
                    continue;
                }
                throw std::runtime_error("SlabFile: pwrite failed: errno=" +
                                         std::to_string(errno));
            }
            if (w == 0) {
                throw std::runtime_error(
                    "SlabFile: pwrite returned 0 bytes (E-17b)");
            }
            done += static_cast<size_t>(w);
        }
#ifdef __linux__
        (void)::posix_fadvise(fd_, static_cast<off_t>(byte_off),
                              static_cast<off_t>(len), POSIX_FADV_DONTNEED);
#endif
    }

    int direct_read_aligned_locked(uint64_t aligned_off, uint8_t* aligned_buf,
                                   size_t aligned_len) const {
        if (uring_) {
            const int rc = uring_->pread_direct_rc(
                fd_, aligned_buf, aligned_len, aligned_off,
                static_cast<size_t>(io_block_bytes_));
            if (rc == 0) {
                return 0;
            }
            if (rc == EINVAL || rc == ENOSYS || rc == EPERM) {
                downgrade_uring_to_pread_pool_locked();
                return pread_pool_->pread_direct_rc(
                    fd_, aligned_buf, aligned_len, aligned_off,
                    static_cast<size_t>(io_block_bytes_));
            }
            return rc;
        }
        if (pread_pool_) {
            return pread_pool_->pread_direct_rc(
                fd_, aligned_buf, aligned_len, aligned_off,
                static_cast<size_t>(io_block_bytes_));
        }
        return EINVAL;
    }

    int direct_write_aligned_locked(uint64_t aligned_off,
                                    const uint8_t* aligned_buf,
                                    size_t aligned_len) const {
        if (uring_) {
            const int rc = uring_->pwrite_direct_rc(
                fd_, aligned_buf, aligned_len, aligned_off,
                static_cast<size_t>(io_block_bytes_));
            if (rc == 0) {
                return 0;
            }
            if (rc == EINVAL || rc == ENOSYS || rc == EPERM) {
                downgrade_uring_to_pread_pool_locked();
                return pread_pool_->pwrite_direct_rc(
                    fd_, aligned_buf, aligned_len, aligned_off,
                    static_cast<size_t>(io_block_bytes_));
            }
            return rc;
        }
        if (pread_pool_) {
            return pread_pool_->pwrite_direct_rc(
                fd_, aligned_buf, aligned_len, aligned_off,
                static_cast<size_t>(io_block_bytes_));
        }
        return EINVAL;
    }

    void read_bytes_locked(uint64_t byte_off, uint8_t* dst, size_t len) const {
        if (!use_direct_ || (!uring_ && !pread_pool_)) {
            read_bytes_buffered_locked(byte_off, dst, len);
            return;
        }
        const bool direct_aligned =
            ((reinterpret_cast<uintptr_t>(dst) & (SECTOR_ALIGN - 1U)) == 0U) &&
            ((byte_off & (SECTOR_ALIGN - 1ULL)) == 0ULL) &&
            ((len & (SECTOR_ALIGN - 1U)) == 0U);
        if (direct_aligned) {
            const int rc = direct_read_aligned_locked(byte_off, dst, len);
            if (rc == 0) {
                return;
            }
            if (rc == EINVAL || rc == EOPNOTSUPP) {
                downgrade_to_buffered_locked();
                read_bytes_buffered_locked(byte_off, dst, len);
                return;
            }
            throw std::runtime_error(
                "SlabFile: direct read failed: errno=" + std::to_string(rc));
        }

        const uint64_t aligned_start = byte_off & ~(SECTOR_ALIGN - 1ULL);
        const uint64_t aligned_end =
            (byte_off + len + SECTOR_ALIGN - 1ULL) & ~(SECTOR_ALIGN - 1ULL);
        const size_t max_bounce =
            std::max<size_t>(static_cast<size_t>(io_block_bytes_), 32ULL << 20);
        const size_t bounce_cap = static_cast<size_t>(
            std::min<uint64_t>(aligned_end - aligned_start, max_bounce));
        bounce_.ensure(bounce_cap);

        uint64_t cur_aligned = aligned_start;
        while (cur_aligned < aligned_end) {
            const size_t chunk = static_cast<size_t>(
                std::min<uint64_t>(bounce_cap, aligned_end - cur_aligned));
            const int rc =
                direct_read_aligned_locked(cur_aligned, bounce_.ptr, chunk);
            if (rc == EINVAL || rc == EOPNOTSUPP) {
                downgrade_to_buffered_locked();
                read_bytes_buffered_locked(byte_off, dst, len);
                return;
            }
            if (rc != 0) {
                throw std::runtime_error(
                    "SlabFile: direct read failed: errno=" +
                    std::to_string(rc));
            }
            const uint64_t copy_start = std::max(cur_aligned, byte_off);
            const uint64_t copy_end =
                std::min(cur_aligned + chunk, byte_off + len);
            if (copy_end > copy_start) {
                std::memcpy(dst + (copy_start - byte_off),
                            bounce_.ptr + (copy_start - cur_aligned),
                            static_cast<size_t>(copy_end - copy_start));
            }
            cur_aligned += chunk;
        }
    }

    void write_bytes_locked(uint64_t byte_off, const uint8_t* src, size_t len) {
        if (!use_direct_ || (!uring_ && !pread_pool_)) {
            write_bytes_buffered_locked(byte_off, src, len);
            return;
        }
        const bool direct_aligned =
            ((reinterpret_cast<uintptr_t>(src) & (SECTOR_ALIGN - 1U)) == 0U) &&
            ((byte_off & (SECTOR_ALIGN - 1ULL)) == 0ULL) &&
            ((len & (SECTOR_ALIGN - 1U)) == 0U);
        if (direct_aligned) {
            const int rc = direct_write_aligned_locked(byte_off, src, len);
            if (rc == 0) {
                physical_written_bytes_ =
                    std::max(physical_written_bytes_, byte_off + len);
                return;
            }
            if (rc == EINVAL || rc == EOPNOTSUPP) {
                downgrade_to_buffered_locked();
                write_bytes_buffered_locked(byte_off, src, len);
                return;
            }
            throw std::runtime_error(
                "SlabFile: direct write failed: errno=" + std::to_string(rc));
        }

        const uint64_t byte_end = byte_off + len;
        const uint64_t aligned_start = byte_off & ~(SECTOR_ALIGN - 1ULL);
        const uint64_t aligned_end =
            (byte_end + SECTOR_ALIGN - 1ULL) & ~(SECTOR_ALIGN - 1ULL);
        const size_t max_bounce =
            std::max<size_t>(static_cast<size_t>(io_block_bytes_), 32ULL << 20);
        const size_t bounce_cap = static_cast<size_t>(
            std::min<uint64_t>(aligned_end - aligned_start, max_bounce));
        bounce_.ensure(bounce_cap);

        uint64_t cur_aligned = aligned_start;
        while (cur_aligned < aligned_end) {
            const size_t chunk = static_cast<size_t>(
                std::min<uint64_t>(bounce_cap, aligned_end - cur_aligned));
            const uint64_t chunk_end = cur_aligned + chunk;

            // Preserve unaligned head sector bytes if needed
            if (cur_aligned < byte_off) {
                if (cur_aligned < physical_written_bytes_) {
                    const int rc = direct_read_aligned_locked(
                        cur_aligned, bounce_.ptr, SECTOR_ALIGN);
                    if (rc == EINVAL || rc == EOPNOTSUPP) {
                        downgrade_to_buffered_locked();
                        write_bytes_buffered_locked(byte_off, src, len);
                        return;
                    }
                    if (rc != 0) {
                        throw std::runtime_error(
                            "SlabFile: head RMW read failed: errno=" +
                            std::to_string(rc));
                    }
                } else {
                    std::memset(bounce_.ptr, 0, SECTOR_ALIGN);
                }
            }

            // Preserve unaligned tail sector bytes if needed
            if (chunk_end > byte_end) {
                const uint64_t tail_sec = chunk_end - SECTOR_ALIGN;
                const size_t tail_off_in_buf =
                    static_cast<size_t>(tail_sec - cur_aligned);
                if (tail_sec != cur_aligned || cur_aligned >= byte_off) {
                    if (byte_end < file_size_bytes_ &&
                        tail_sec < physical_written_bytes_) {
                        const int rc = direct_read_aligned_locked(
                            tail_sec, bounce_.ptr + tail_off_in_buf,
                            SECTOR_ALIGN);
                        if (rc == EINVAL || rc == EOPNOTSUPP) {
                            downgrade_to_buffered_locked();
                            write_bytes_buffered_locked(byte_off, src, len);
                            return;
                        }
                        if (rc != 0) {
                            throw std::runtime_error(
                                "SlabFile: tail RMW read failed: errno=" +
                                std::to_string(rc));
                        }
                    } else {
                        std::memset(bounce_.ptr + tail_off_in_buf, 0,
                                    SECTOR_ALIGN);
                    }
                }
            }

            const uint64_t copy_start = std::max(cur_aligned, byte_off);
            const uint64_t copy_end = std::min(chunk_end, byte_end);
            std::memcpy(bounce_.ptr + (copy_start - cur_aligned),
                        src + (copy_start - byte_off),
                        static_cast<size_t>(copy_end - copy_start));

            const int rc =
                direct_write_aligned_locked(cur_aligned, bounce_.ptr, chunk);
            if (rc == EINVAL || rc == EOPNOTSUPP) {
                downgrade_to_buffered_locked();
                write_bytes_buffered_locked(byte_off, src, len);
                return;
            }
            if (rc != 0) {
                throw std::runtime_error(
                    "SlabFile: direct write failed: errno=" +
                    std::to_string(rc));
            }
            physical_written_bytes_ =
                std::max(physical_written_bytes_, chunk_end);
            cur_aligned += chunk;
        }
    }

    void punch_range_locked(uint64_t byte_off, uint64_t byte_len) {
        if (byte_off >= file_size_bytes_) {
            return;
        }
        const uint64_t end = std::min(byte_off + byte_len, file_size_bytes_);
        const bool reaches_eof = (end >= file_size_bytes_);

        const uint64_t aligned_start =
            (byte_off + SECTOR_ALIGN - 1ULL) & ~(SECTOR_ALIGN - 1ULL);
        const uint64_t aligned_end =
            reaches_eof ? ((end + SECTOR_ALIGN - 1ULL) & ~(SECTOR_ALIGN - 1ULL))
                        : (end & ~(SECTOR_ALIGN - 1ULL));

        if (aligned_end > aligned_start) {
#ifdef __linux__
            (void)::fallocate(
                fd_, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE,
                static_cast<off_t>(aligned_start),
                static_cast<off_t>(aligned_end - aligned_start));
#endif
        }

        // Exact logical accounting over disjoint punched ranges [s, e)
        const uint64_t acct_start = aligned_start;
        const uint64_t acct_end = reaches_eof ? end : aligned_end;
        if (acct_end <= acct_start) {
            return;
        }
        const uint64_t newly_freed = record_punched_interval(acct_start, acct_end);
        if (newly_freed > 0ULL) {
            live_bytes_ =
                (live_bytes_ > newly_freed) ? (live_bytes_ - newly_freed) : 0ULL;
            if (tracker_ != nullptr) {
                tracker_->on_free(newly_freed);
            }
        }
    }

    uint64_t record_punched_interval(uint64_t start, uint64_t end) {
        uint64_t newly_covered = 0ULL;
        uint64_t cur_s = start;
        for (const auto& iv : punched_intervals_) {
            if (iv.second <= cur_s) {
                continue;
            }
            if (iv.first >= end) {
                break;
            }
            if (iv.first > cur_s) {
                newly_covered += iv.first - cur_s;
            }
            cur_s = std::max(cur_s, iv.second);
            if (cur_s >= end) {
                break;
            }
        }
        if (cur_s < end) {
            newly_covered += end - cur_s;
        }
        if (newly_covered == 0ULL) {
            return 0ULL;
        }

        punched_intervals_.push_back({start, end});
        std::sort(punched_intervals_.begin(), punched_intervals_.end());
        std::vector<std::pair<uint64_t, uint64_t>> merged;
        merged.reserve(punched_intervals_.size());
        for (const auto& iv : punched_intervals_) {
            if (merged.empty() || iv.first > merged.back().second) {
                merged.push_back(iv);
            } else {
                merged.back().second = std::max(merged.back().second, iv.second);
            }
        }
        punched_intervals_.swap(merged);
        return newly_covered;
    }

    void move_from(SlabFile&& other) noexcept {
        cfg_ = std::move(other.cfg_);
        tracker_ = other.tracker_;
        path_ = std::move(other.path_);
        fd_ = other.fd_;
        active_slot_ = other.active_slot_;
        use_direct_ = other.use_direct_;
        use_uring_ = other.use_uring_;
        backend_mode_ = other.backend_mode_;
        uring_ = std::move(other.uring_);
        pread_pool_ = std::move(other.pread_pool_);
        bounce_ = std::move(other.bounce_);
        punch_gran_ = other.punch_gran_;
        prealloc_window_ = other.prealloc_window_;
        io_block_bytes_ = other.io_block_bytes_;
        size_limbs_ = other.size_limbs_;
        file_size_bytes_ = other.file_size_bytes_;
        physical_written_bytes_ = other.physical_written_bytes_;
        prealloc_end_ = other.prealloc_end_;
        live_bytes_ = other.live_bytes_;
        punched_prefix_bytes_ = other.punched_prefix_bytes_;
        punched_intervals_ = std::move(other.punched_intervals_);

        other.tracker_ = nullptr;
        other.fd_ = -1;
        other.active_slot_ = -1;
        other.use_direct_ = false;
        other.use_uring_ = false;
        other.backend_mode_ = IoBackendMode::BufferedFadvise;
        other.size_limbs_ = 0;
        other.file_size_bytes_ = 0;
        other.physical_written_bytes_ = 0;
        other.prealloc_end_ = 0;
        other.live_bytes_ = 0;
        other.punched_prefix_bytes_ = 0;
    }

    void destroy() noexcept {
        if (fd_ >= 0) {
#ifdef __linux__
            if (cfg_.punch_hole) {
                const uint64_t total_end =
                    std::max(std::max(file_size_bytes_, physical_written_bytes_),
                             prealloc_end_);
                if (total_end > 0ULL) {
                    (void)::fallocate(
                        fd_, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE, 0,
                        static_cast<off_t>(total_end));
                }
            }
#endif
            (void)::close(fd_);
            fd_ = -1;
        }
        if (!path_.empty()) {
            (void)::unlink(path_.c_str());
            path_.clear();
        }
        if (active_slot_ >= 0) {
            SlabDiskTracker::unregister_active_path(active_slot_);
            active_slot_ = -1;
        }
        if (tracker_ != nullptr && live_bytes_ > 0ULL) {
            tracker_->on_free(live_bytes_);
        }
        live_bytes_ = 0;
        uring_.reset();
        pread_pool_.reset();
        bounce_.reset();
    }

    SlabIoConfig cfg_;
    SlabDiskTracker* tracker_{nullptr};
    std::string path_;
    int fd_{-1};
    int active_slot_{-1};
    mutable bool use_direct_{false};
    mutable bool use_uring_{false};
    mutable IoBackendMode backend_mode_{IoBackendMode::BufferedFadvise};
    mutable std::unique_ptr<IoUringEngine> uring_;
    mutable std::unique_ptr<DirectPreadPoolEngine> pread_pool_;
    mutable AlignedBuffer bounce_;
    mutable std::mutex io_mu_;
    uint64_t punch_gran_{4ULL << 20};
    uint64_t prealloc_window_{64ULL << 20};
    uint64_t io_block_bytes_{2ULL << 20};
    uint64_t size_limbs_{0};
    uint64_t file_size_bytes_{0};
    uint64_t physical_written_bytes_{0};
    uint64_t prealloc_end_{0};
    uint64_t live_bytes_{0};
    uint64_t punched_prefix_bytes_{0};
    std::vector<std::pair<uint64_t, uint64_t>> punched_intervals_;
};

class SlabBigInt {
public:
    SlabBigInt() = default;

    explicit SlabBigInt(std::vector<uint64_t> ram_limbs) {
        set_ram(std::move(ram_limbs));
    }

    SlabBigInt(const SlabBigInt&) = delete;
    SlabBigInt& operator=(const SlabBigInt&) = delete;
    SlabBigInt(SlabBigInt&&) noexcept = default;
    SlabBigInt& operator=(SlabBigInt&&) noexcept = default;
    ~SlabBigInt() noexcept = default;

    void set_ram(std::vector<uint64_t> limbs) {
        disk_.reset();
        disk_logical_limbs_ = 0;
        fast_ram_.clear();
        use_fast_ram_ = false;
        ram_ = std::move(limbs);
        trim_ram_zeros();
    }

    void set_fast_ram(HugeU64Vec limbs) noexcept {
        disk_.reset();
        disk_logical_limbs_ = 0;
        ram_.clear();
        ram_.shrink_to_fit();
        fast_ram_ = std::move(limbs);
        fast_ram_.normalize();
        use_fast_ram_ = true;
    }

    void init_ram_uninit(uint64_t nlimbs) {
        disk_.reset();
        disk_logical_limbs_ = 0;
        ram_.clear();
        ram_.shrink_to_fit();
        fast_ram_ = HugeU64Vec::alloc_uninit(static_cast<size_t>(nlimbs));
        use_fast_ram_ = true;
    }

    void init_ram_zero_par(uint64_t nlimbs, ThreadPool* pool) {
        disk_.reset();
        disk_logical_limbs_ = 0;
        ram_.clear();
        ram_.shrink_to_fit();
        if (pool != nullptr) {
            fast_ram_ = HugeU64Vec::alloc_zero_par(static_cast<size_t>(nlimbs), *pool);
        } else {
            fast_ram_ = HugeU64Vec::alloc_uninit(static_cast<size_t>(nlimbs));
            if (nlimbs > 0ULL) {
                std::memset(fast_ram_.data(), 0, static_cast<size_t>(nlimbs) * sizeof(uint64_t));
            }
        }
        use_fast_ram_ = true;
    }

    [[nodiscard]] HugeU64Vec take_fast_ram() {
        if (disk_) {
            throw std::logic_error("SlabBigInt::take_fast_ram called on disk-backed slab");
        }
        if (use_fast_ram_) {
            HugeU64Vec out = std::move(fast_ram_);
            use_fast_ram_ = false;
            return out;
        }
        HugeU64Vec out = HugeU64Vec::from_vector(ram_);
        ram_.clear();
        ram_.shrink_to_fit();
        return out;
    }

    void assign_ram_copy(const uint64_t* src, size_t count) {
        disk_.reset();
        disk_logical_limbs_ = 0;
        fast_ram_.clear();
        use_fast_ram_ = false;
        ram_.assign(src, src + count);
        trim_ram_zeros();
    }

    void init_disk(const SlabIoConfig& cfg, SlabDiskTracker* tracker,
                   uint64_t initial_limbs = 0) {
        clear();
        disk_ = std::make_unique<SlabFile>(cfg, tracker, initial_limbs);
        disk_logical_limbs_ = initial_limbs;
    }

    void switch_to_disk(const SlabIoConfig& cfg, SlabDiskTracker* tracker) {
        if (disk_) {
            return;
        }
        auto sf = std::make_unique<SlabFile>(cfg, tracker, 0);
        const uint64_t* src = ram_data();
        const size_t n = static_cast<size_t>(size_limbs());
        constexpr size_t CHUNK_LIMBS = 4194304U;  // 32 MiB aligned
        for (size_t off = 0; off < n; off += CHUNK_LIMBS) {
            const size_t take = std::min(CHUNK_LIMBS, n - off);
            sf->write_limbs_at(off, src + off, take);
        }
        disk_logical_limbs_ = n;
        ram_.clear();
        ram_.shrink_to_fit();
        fast_ram_.clear();
        use_fast_ram_ = false;
        disk_ = std::move(sf);
    }

    void load_to_ram(std::vector<uint64_t>& out) const {
        const uint64_t n = size_limbs();
        out.resize(static_cast<size_t>(n));
        if (n == 0ULL) {
            return;
        }
        if (!disk_) {
            std::memcpy(out.data(), ram_data(),
                        static_cast<size_t>(n) * sizeof(uint64_t));
            return;
        }
        disk_->read_limbs(0, out.data(), static_cast<size_t>(n));
    }

    void load_to_huge(HugeU64Vec& out) const {
        const uint64_t n = size_limbs();
        out = HugeU64Vec::alloc_uninit(static_cast<size_t>(n));
        if (n == 0ULL) {
            return;
        }
        if (!disk_) {
            std::memcpy(out.data(), ram_data(),
                        static_cast<size_t>(n) * sizeof(uint64_t));
            return;
        }
        constexpr size_t CHUNK_LIMBS = 4194304U;  // 32 MiB aligned
        for (uint64_t off = 0; off < n; off += CHUNK_LIMBS) {
            const size_t take = static_cast<size_t>(
                std::min<uint64_t>(static_cast<uint64_t>(CHUNK_LIMBS), n - off));
            disk_->read_limbs(off, out.data() + off, take);
        }
    }

    void read_window(uint64_t limb_off, uint64_t* dst, size_t count) const {
        if (count == 0U) {
            return;
        }
        const uint64_t n = size_limbs();
        if (limb_off >= n) {
            std::memset(dst, 0, count * sizeof(uint64_t));
            return;
        }
        const size_t avail = static_cast<size_t>(
            std::min<uint64_t>(static_cast<uint64_t>(count), n - limb_off));
        if (!disk_) {
            std::memcpy(dst, ram_data() + limb_off, avail * sizeof(uint64_t));
        } else {
            disk_->read_limbs(limb_off, dst, avail);
        }
        if (avail < count) {
            std::memset(dst + avail, 0, (count - avail) * sizeof(uint64_t));
        }
    }

    void write_window(uint64_t limb_off, const uint64_t* src, size_t count) {
        if (count == 0U) {
            return;
        }
        if (!disk_) {
            const uint64_t end = limb_off + count;
            if (use_fast_ram_) {
                if (fast_ram_.size() < end) {
                    fast_ram_.resize_zero(static_cast<size_t>(end));
                }
                std::memcpy(fast_ram_.data() + limb_off, src, count * sizeof(uint64_t));
                return;
            }
            if (ram_.size() < end) {
                ram_.resize(static_cast<size_t>(end), 0ULL);
            }
            std::memcpy(ram_.data() + limb_off, src, count * sizeof(uint64_t));
            return;
        }
        disk_->write_limbs_at(limb_off, src, count);
        if (limb_off + count > disk_logical_limbs_) {
            disk_logical_limbs_ = limb_off + count;
        }
    }

    void set_logical_limbs(uint64_t nlimbs) {
        if (!disk_) {
            if (use_fast_ram_) {
                fast_ram_.resize_zero(static_cast<size_t>(nlimbs));
            } else {
                ram_.resize(static_cast<size_t>(nlimbs), 0ULL);
            }
        } else {
            disk_logical_limbs_ = nlimbs;
        }
    }

    void trim_trailing_zeros(size_t win_limbs = 262144U) {
        if (!disk_) {
            if (use_fast_ram_) {
                fast_ram_.normalize();
            } else {
                trim_ram_zeros();
            }
            return;
        }
        const size_t chunk_cap = static_cast<size_t>(
            std::min<uint64_t>(std::max<size_t>(1U, win_limbs),
                               std::max<uint64_t>(disk_logical_limbs_, 1ULL)));
        HugeU64Vec buf = HugeU64Vec::alloc_uninit(chunk_cap);
        uint64_t rem = disk_logical_limbs_;
        while (rem > 0ULL) {
            const size_t take = static_cast<size_t>(
                std::min<uint64_t>(static_cast<uint64_t>(chunk_cap), rem));
            const uint64_t start = rem - take;
            disk_->read_limbs(start, buf.data(), take);
            size_t idx = take;
            while (idx > 0U && buf[idx - 1U] == 0ULL) {
                --idx;
            }
            if (idx > 0U) {
                disk_logical_limbs_ = start + idx;
                return;
            }
            rem = start;
        }
        disk_logical_limbs_ = 0;
    }

    void punch_range(uint64_t byte_off, uint64_t byte_len) {
        if (disk_) {
            disk_->punch_range(byte_off, byte_len);
        }
    }

    void punch_consumed_prefix_limbs(uint64_t consumed_limbs) {
        if (disk_) {
            disk_->punch_consumed_prefix(consumed_limbs * sizeof(uint64_t));
        }
    }

    void clear() noexcept {
        disk_.reset();
        disk_logical_limbs_ = 0;
        ram_.clear();
        ram_.shrink_to_fit();
        fast_ram_.clear();
        use_fast_ram_ = false;
    }

    [[nodiscard]] bool is_on_disk() const noexcept {
        return disk_ != nullptr;
    }

    [[nodiscard]] uint64_t size_limbs() const noexcept {
        if (disk_) {
            return disk_logical_limbs_;
        }
        return use_fast_ram_ ? static_cast<uint64_t>(fast_ram_.size())
                             : static_cast<uint64_t>(ram_.size());
    }

    [[nodiscard]] bool is_zero() const noexcept {
        return size_limbs() == 0ULL;
    }

    [[nodiscard]] const uint64_t* ram_data() const noexcept {
        return use_fast_ram_ ? fast_ram_.data() : ram_.data();
    }

    [[nodiscard]] uint64_t* ram_data() noexcept {
        return use_fast_ram_ ? fast_ram_.data() : ram_.data();
    }

    [[nodiscard]] SlabFile* disk_file() noexcept {
        return disk_.get();
    }

    [[nodiscard]] const SlabFile* disk_file() const noexcept {
        return disk_.get();
    }

private:
    void trim_ram_zeros() noexcept {
        while (!ram_.empty() && ram_.back() == 0ULL) {
            ram_.pop_back();
        }
    }

    std::vector<uint64_t> ram_;
    HugeU64Vec fast_ram_;
    bool use_fast_ram_{false};
    std::unique_ptr<SlabFile> disk_;
    uint64_t disk_logical_limbs_{0};
};

}  // namespace titan::common
