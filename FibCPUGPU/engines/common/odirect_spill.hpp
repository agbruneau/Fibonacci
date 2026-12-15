#pragma once

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <new>
#include <string>

#ifdef _WIN32
#include <malloc.h>
#else
#include <cerrno>
#include <csignal>
#include <fcntl.h>
#include <mutex>
#include <random>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/vfs.h>
#include <unistd.h>
#endif

namespace fib::common {

inline constexpr size_t kSpillAlignBytes = 4096ULL;
inline constexpr size_t kSpillBlockBytes = 64ULL * 1024ULL * 1024ULL; // 64 MiB blocks

// Page-aligned RAII memory buffer backed by mmap/munmap on Linux/WSL so
// multi-GiB intermediate buffers return pages to the OS immediately on reset().
template <typename T>
class Aligned4KBuffer {
public:
    Aligned4KBuffer() noexcept = default;

    explicit Aligned4KBuffer(size_t count, bool zero_init = false) {
        allocate(count, zero_init);
    }

    ~Aligned4KBuffer() { reset(); }

    Aligned4KBuffer(const Aligned4KBuffer&) = delete;
    Aligned4KBuffer& operator=(const Aligned4KBuffer&) = delete;

    Aligned4KBuffer(Aligned4KBuffer&& other) noexcept
        : ptr_(other.ptr_), count_(other.count_), mapped_bytes_(other.mapped_bytes_) {
        other.ptr_ = nullptr;
        other.count_ = 0ULL;
        other.mapped_bytes_ = 0ULL;
    }

    Aligned4KBuffer& operator=(Aligned4KBuffer&& other) noexcept {
        if (this != &other) {
            reset();
            ptr_ = other.ptr_;
            count_ = other.count_;
            mapped_bytes_ = other.mapped_bytes_;
            other.ptr_ = nullptr;
            other.count_ = 0ULL;
            other.mapped_bytes_ = 0ULL;
        }
        return *this;
    }

    void allocate(size_t count, bool zero_init = false) {
        reset();
        if (count == 0ULL) {
            return;
        }
        const size_t raw_bytes = count * sizeof(T);
        const size_t aligned_bytes =
            ((raw_bytes + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) * kSpillAlignBytes;
#ifdef _WIN32
        void* p = _aligned_malloc(aligned_bytes, kSpillAlignBytes);
        if (p == nullptr) {
            throw std::bad_alloc();
        }
        if (zero_init) {
            std::memset(p, 0, aligned_bytes);
        }
#else
        void* p = ::mmap(nullptr, aligned_bytes, PROT_READ | PROT_WRITE,
                         MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (p == MAP_FAILED) {
            throw std::bad_alloc();
        }
#if defined(__linux__) && defined(MADV_HUGEPAGE)
        if (aligned_bytes >= 2ULL * 1024ULL * 1024ULL) {
            (void)::madvise(p, aligned_bytes, MADV_HUGEPAGE);
        }
#endif
        if (zero_init) {
            std::memset(p, 0, raw_bytes);
        }
#endif
        ptr_ = static_cast<T*>(p);
        count_ = count;
        mapped_bytes_ = aligned_bytes;
    }

    void reset() noexcept {
        if (ptr_ != nullptr) {
#ifdef _WIN32
            _aligned_free(ptr_);
#else
            ::munmap(ptr_, mapped_bytes_);
#endif
            ptr_ = nullptr;
            count_ = 0ULL;
            mapped_bytes_ = 0ULL;
        }
    }

    [[nodiscard]] T* data() noexcept { return ptr_; }
    [[nodiscard]] const T* data() const noexcept { return ptr_; }
    [[nodiscard]] size_t size() const noexcept { return count_; }
    [[nodiscard]] size_t bytes() const noexcept { return count_ * sizeof(T); }
    [[nodiscard]] size_t mapped_bytes() const noexcept { return mapped_bytes_; }
    [[nodiscard]] bool empty() const noexcept { return count_ == 0ULL; }

    T& operator[](size_t idx) noexcept { return ptr_[idx]; }
    const T& operator[](size_t idx) const noexcept { return ptr_[idx]; }

private:
    T* ptr_ = nullptr;
    size_t count_ = 0ULL;
    size_t mapped_bytes_ = 0ULL;
};

#ifndef _WIN32

namespace detail {

struct SpillCleanupRegistry {
    static constexpr size_t kMaxSlots = 32ULL;
    static constexpr size_t kPathCap = 512ULL;

    std::atomic<uint8_t> state[kMaxSlots]{}; // 0=free, 1=init, 2=active
    char paths[kMaxSlots][kPathCap]{};
    std::atomic<bool> handlers_installed{false};

    static SpillCleanupRegistry& instance() noexcept {
        static SpillCleanupRegistry reg;
        return reg;
    }

    int register_path(const std::string& path) noexcept {
        if (path.empty() || path.size() >= kPathCap) {
            return -1;
        }
        for (size_t i = 0ULL; i < kMaxSlots; ++i) {
            uint8_t expected = 0U;
            if (state[i].compare_exchange_strong(expected, 1U, std::memory_order_acq_rel)) {
                std::memcpy(paths[i], path.data(), path.size());
                paths[i][path.size()] = '\0';
                state[i].store(2U, std::memory_order_release);
                return static_cast<int>(i);
            }
        }
        return -1;
    }

    void unregister_path(int slot) noexcept {
        if (slot < 0 || static_cast<size_t>(slot) >= kMaxSlots) {
            return;
        }
        state[slot].store(0U, std::memory_order_release);
    }

    void unlink_all_signal_safe() noexcept {
        for (size_t i = 0ULL; i < kMaxSlots; ++i) {
            if (state[i].load(std::memory_order_acquire) == 2U) {
                ::unlink(paths[i]);
                state[i].store(0U, std::memory_order_release);
            }
        }
    }
};

inline void spill_termination_handler(int sig) noexcept {
    SpillCleanupRegistry::instance().unlink_all_signal_safe();
    struct sigaction sa{};
    sa.sa_handler = SIG_DFL;
    sigemptyset(&sa.sa_mask);
    ::sigaction(sig, &sa, nullptr);
    ::raise(sig);
}

inline void spill_atexit_cleanup() noexcept {
    SpillCleanupRegistry::instance().unlink_all_signal_safe();
}

inline void install_spill_signal_handlers_once() noexcept {
    auto& reg = SpillCleanupRegistry::instance();
    bool expected = false;
    if (!reg.handlers_installed.compare_exchange_strong(expected, true, std::memory_order_acq_rel)) {
        return;
    }
    ::atexit(spill_atexit_cleanup);
    struct sigaction sa{};
    sa.sa_handler = spill_termination_handler;
    sigemptyset(&sa.sa_mask);
    sa.sa_flags = 0;
    ::sigaction(SIGINT, &sa, nullptr);
    ::sigaction(SIGTERM, &sa, nullptr);
    struct sigaction sa_pipe{};
    sa_pipe.sa_handler = SIG_IGN;
    sigemptyset(&sa_pipe.sa_mask);
    ::sigaction(SIGPIPE, &sa_pipe, nullptr);
}

[[nodiscard]] inline bool starts_with_ci(const std::string& s, const char* prefix) noexcept {
    const size_t n = std::strlen(prefix);
    if (s.size() < n) {
        return false;
    }
    for (size_t i = 0ULL; i < n; ++i) {
        char a = s[i];
        char b = prefix[i];
        if (a >= 'A' && a <= 'Z') {
            a = static_cast<char>(a - 'A' + 'a');
        }
        if (b >= 'A' && b <= 'Z') {
            b = static_cast<char>(b - 'A' + 'a');
        }
        if (a != b) {
            return false;
        }
    }
    return true;
}

[[nodiscard]] inline bool is_forbidden_g_path(const std::string& p) noexcept {
    if (starts_with_ci(p, "g:")) {
        return true;
    }
    if (starts_with_ci(p, "/mnt/g")) {
        return p.size() == 6ULL || p[6] == '/';
    }
    return false;
}

} // namespace detail

inline int register_ephemeral_cleanup_path(const std::string& path) noexcept {
    detail::install_spill_signal_handlers_once();
    return detail::SpillCleanupRegistry::instance().register_path(path);
}

inline void unregister_ephemeral_cleanup_path(int slot) noexcept {
    detail::SpillCleanupRegistry::instance().unregister_path(slot);
}

// Linux/WSL2 O_DIRECT block spill file with mandatory posix_fallocate and
// signal-safe unlink cleanup. Rejects FAT32/MSDOS and /mnt/g paths.
class ODirectSpillFile {
public:
    static constexpr uint64_t kMsdosSuperMagic = 0x4d44ULL;

    ODirectSpillFile() noexcept = default;

    ~ODirectSpillFile() { unlink_and_close(); }

    ODirectSpillFile(const ODirectSpillFile&) = delete;
    ODirectSpillFile& operator=(const ODirectSpillFile&) = delete;

    [[nodiscard]] static bool check_spill_directory(const std::string& dir, uint64_t req_bytes,
                                                    uint64_t* out_free_bytes,
                                                    std::string& err_out) {
        if (dir.empty()) {
            err_out = "empty spill directory";
            return false;
        }
        if (detail::is_forbidden_g_path(dir)) {
            err_out = "FAT32/G: path is forbidden (disk_required_bytes=" +
                      std::to_string(req_bytes) + ", disk_free_bytes=0, requested_bytes=" +
                      std::to_string(req_bytes) + ", free_bytes=0)";
            return false;
        }
        struct statfs st{};
        if (::statfs(dir.c_str(), &st) != 0) {
            err_out = "statfs failed on spill dir " + dir + ": " + std::strerror(errno) +
                      " (disk_required_bytes=" + std::to_string(req_bytes) +
                      ", disk_free_bytes=0, requested_bytes=" + std::to_string(req_bytes) +
                      ", free_bytes=0)";
            return false;
        }
        const uint64_t avail = static_cast<uint64_t>(st.f_bavail) *
                               static_cast<uint64_t>(st.f_bsize > 0 ? st.f_bsize : 4096);
        if (out_free_bytes != nullptr) {
            *out_free_bytes = avail;
        }
        if (static_cast<uint64_t>(st.f_type) == kMsdosSuperMagic) {
            err_out = "FAT32/MSDOS filesystem rejected at " + dir + " (disk_required_bytes=" +
                      std::to_string(req_bytes) + ", disk_free_bytes=" + std::to_string(avail) +
                      ", requested_bytes=" + std::to_string(req_bytes) +
                      ", free_bytes=" + std::to_string(avail) + ")";
            return false;
        }
        if (avail < req_bytes) {
            err_out = "insufficient spill space at " + dir + " (disk_required_bytes=" +
                      std::to_string(req_bytes) + ", disk_free_bytes=" + std::to_string(avail) +
                      ", requested_bytes=" + std::to_string(req_bytes) +
                      ", free_bytes=" + std::to_string(avail) + ")";
            return false;
        }
        return true;
    }

    [[nodiscard]] bool create_and_preallocate(const std::string& dir, const std::string& tag,
                                              uint64_t logical_bytes, std::string& err_out,
                                              bool require_direct = true) {
        unlink_and_close();
        detail::install_spill_signal_handlers_once();

        const uint64_t aligned_bytes =
            (logical_bytes == 0ULL)
                ? kSpillAlignBytes
                : (((logical_bytes + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) *
                   kSpillAlignBytes);

        uint64_t free_bytes = 0ULL;
        if (!check_spill_directory(dir, aligned_bytes, &free_bytes, err_out)) {
            return false;
        }

        std::random_device rd;
        const uint64_t rval =
            (static_cast<uint64_t>(rd()) << 32U) ^ static_cast<uint64_t>(rd());
        char hex[17]{};
        std::snprintf(hex, sizeof(hex), "%016llx", static_cast<unsigned long long>(rval));

        std::string sep = (!dir.empty() && dir.back() == '/') ? "" : "/";
        path_ = dir + sep + ".fibcpugpu-" + tag + "-" + std::to_string(::getpid()) + "-" + hex +
                ".spill";

        int flags = O_RDWR | O_CREAT | O_EXCL | O_DIRECT;
        fd_ = ::open(path_.c_str(), flags, 0600);
        if (fd_ >= 0) {
            direct_active_ = true;
        } else if (!require_direct && (errno == EINVAL || errno == EOPNOTSUPP)) {
            fd_ = ::open(path_.c_str(), O_RDWR | O_CREAT | O_EXCL, 0600);
            direct_active_ = false;
        } else {
            err_out = "open O_DIRECT spill failed for " + path_ + ": " + std::strerror(errno);
            path_.clear();
            return false;
        }

        cleanup_slot_ = register_ephemeral_cleanup_path(path_);
        logical_bytes_ = logical_bytes;
        allocated_bytes_ = aligned_bytes;

        int falloc_rc = 0;
        do {
            falloc_rc = ::posix_fallocate(fd_, 0, static_cast<off_t>(allocated_bytes_));
        } while (falloc_rc == EINTR);
        if (falloc_rc != 0) {
            err_out = "posix_fallocate failed for " + path_ + ": " + std::strerror(falloc_rc);
            unlink_and_close();
            return false;
        }
        return true;
    }

    [[nodiscard]] bool write_range(uint64_t file_offset, const void* src, size_t bytes,
                                   std::string& err_out) {
        if (fd_ < 0) {
            err_out = "spill file not open";
            return false;
        }
        if ((file_offset % kSpillAlignBytes) != 0ULL) {
            err_out = "spill write offset not 4KiB aligned";
            return false;
        }
        if (file_offset + static_cast<uint64_t>(bytes) > allocated_bytes_) {
            err_out = "spill write past preallocated size";
            return false;
        }
        const auto* ptr = static_cast<const uint8_t*>(src);
        size_t done = 0ULL;
        while (done < bytes) {
            size_t rem = bytes - done;
            size_t blk = (rem > kSpillBlockBytes) ? kSpillBlockBytes : rem;
            const uintptr_t addr = reinterpret_cast<uintptr_t>(ptr + done);
            if (((addr % kSpillAlignBytes) == 0U) && ((blk % kSpillAlignBytes) == 0ULL)) {
                if (!pwrite_exact(ptr + done, blk, static_cast<off_t>(file_offset + done),
                                  err_out)) {
                    return false;
                }
                done += blk;
                continue;
            }
            // Page-aligned fallback for unaligned pointer or sub-page tail
            const size_t aligned_blk =
                ((blk + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) * kSpillAlignBytes;
            const size_t stage_sz = (aligned_blk > kSpillBlockBytes) ? kSpillBlockBytes : aligned_blk;
            ensure_stage(stage_sz);
            const size_t copy_n = (blk > stage_sz) ? stage_sz : blk;
            std::memcpy(stage_.data(), ptr + done, copy_n);
            if (copy_n < stage_sz) {
                std::memset(stage_.data() + copy_n, 0, stage_sz - copy_n);
            }
            size_t write_sz =
                ((copy_n + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) * kSpillAlignBytes;
            if (!pwrite_exact(stage_.data(), write_sz, static_cast<off_t>(file_offset + done),
                              err_out)) {
                return false;
            }
            done += copy_n;
        }
        return true;
    }

    [[nodiscard]] bool read_range(uint64_t file_offset, void* dst, size_t bytes,
                                  std::string& err_out) {
        if (fd_ < 0) {
            err_out = "spill file not open";
            return false;
        }
        if ((file_offset % kSpillAlignBytes) != 0ULL) {
            err_out = "spill read offset not 4KiB aligned";
            return false;
        }
        if (file_offset + static_cast<uint64_t>(bytes) > allocated_bytes_) {
            err_out = "spill read past preallocated size";
            return false;
        }
        auto* ptr = static_cast<uint8_t*>(dst);
        size_t done = 0ULL;
        while (done < bytes) {
            size_t rem = bytes - done;
            size_t blk = (rem > kSpillBlockBytes) ? kSpillBlockBytes : rem;
            const uintptr_t addr = reinterpret_cast<uintptr_t>(ptr + done);
            if (((addr % kSpillAlignBytes) == 0U) && ((blk % kSpillAlignBytes) == 0ULL)) {
                if (!pread_exact(ptr + done, blk, static_cast<off_t>(file_offset + done),
                                 err_out)) {
                    return false;
                }
                done += blk;
                continue;
            }
            const size_t aligned_blk =
                ((blk + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) * kSpillAlignBytes;
            const size_t stage_sz = (aligned_blk > kSpillBlockBytes) ? kSpillBlockBytes : aligned_blk;
            ensure_stage(stage_sz);
            const size_t copy_n = (blk > stage_sz) ? stage_sz : blk;
            const size_t read_sz =
                ((copy_n + kSpillAlignBytes - 1ULL) / kSpillAlignBytes) * kSpillAlignBytes;
            if (!pread_exact(stage_.data(), read_sz, static_cast<off_t>(file_offset + done),
                             err_out)) {
                return false;
            }
            std::memcpy(ptr + done, stage_.data(), copy_n);
            done += copy_n;
        }
        return true;
    }

    void unlink_and_close() noexcept {
        if (!path_.empty()) {
            ::unlink(path_.c_str());
        }
        if (cleanup_slot_ >= 0) {
            unregister_ephemeral_cleanup_path(cleanup_slot_);
            cleanup_slot_ = -1;
        }
        if (fd_ >= 0) {
            ::close(fd_);
            fd_ = -1;
        }
        path_.clear();
        logical_bytes_ = 0ULL;
        allocated_bytes_ = 0ULL;
        direct_active_ = false;
        stage_.reset();
    }

    [[nodiscard]] bool is_open() const noexcept { return fd_ >= 0; }
    [[nodiscard]] bool direct_active() const noexcept { return direct_active_; }
    [[nodiscard]] const std::string& path() const noexcept { return path_; }
    [[nodiscard]] uint64_t logical_bytes() const noexcept { return logical_bytes_; }
    [[nodiscard]] uint64_t allocated_bytes() const noexcept { return allocated_bytes_; }

private:
    void ensure_stage(size_t bytes) {
        if (stage_.size() < bytes) {
            stage_.allocate(bytes, false);
        }
    }

    [[nodiscard]] bool pwrite_exact(const uint8_t* src, size_t len, off_t off,
                                    std::string& err_out) noexcept {
        size_t off_buf = 0ULL;
        while (off_buf < len) {
            ssize_t n = ::pwrite(fd_, src + off_buf, len - off_buf, off + static_cast<off_t>(off_buf));
            if (n < 0) {
                if (errno == EINTR) {
                    continue;
                }
                err_out = "pwrite spill failed: " + std::string(std::strerror(errno));
                return false;
            }
            if (n == 0) {
                err_out = "pwrite spill wrote 0 bytes";
                return false;
            }
            off_buf += static_cast<size_t>(n);
        }
        return true;
    }

    [[nodiscard]] bool pread_exact(uint8_t* dst, size_t len, off_t off,
                                   std::string& err_out) noexcept {
        size_t off_buf = 0ULL;
        while (off_buf < len) {
            ssize_t n = ::pread(fd_, dst + off_buf, len - off_buf, off + static_cast<off_t>(off_buf));
            if (n < 0) {
                if (errno == EINTR) {
                    continue;
                }
                err_out = "pread spill failed: " + std::string(std::strerror(errno));
                return false;
            }
            if (n == 0) {
                err_out = "pread spill hit unexpected EOF";
                return false;
            }
            off_buf += static_cast<size_t>(n);
        }
        return true;
    }

    int fd_ = -1;
    int cleanup_slot_ = -1;
    bool direct_active_ = false;
    uint64_t logical_bytes_ = 0ULL;
    uint64_t allocated_bytes_ = 0ULL;
    std::string path_;
    Aligned4KBuffer<uint8_t> stage_;
};

#else

class ODirectSpillFile {
public:
    [[nodiscard]] static bool check_spill_directory(const std::string&, uint64_t, uint64_t*,
                                                    std::string& err_out) {
        err_out = "O_DIRECT spill is supported only on Linux/WSL2";
        return false;
    }
    [[nodiscard]] bool create_and_preallocate(const std::string&, const std::string&, uint64_t,
                                              std::string& err_out, bool = true) {
        err_out = "O_DIRECT spill is supported only on Linux/WSL2";
        return false;
    }
    [[nodiscard]] bool write_range(uint64_t, const void*, size_t, std::string& err_out) {
        err_out = "O_DIRECT spill unsupported on Windows";
        return false;
    }
    [[nodiscard]] bool read_range(uint64_t, void*, size_t, std::string& err_out) {
        err_out = "O_DIRECT spill unsupported on Windows";
        return false;
    }
    void unlink_and_close() noexcept {}
    [[nodiscard]] bool is_open() const noexcept { return false; }
    [[nodiscard]] bool direct_active() const noexcept { return false; }
    [[nodiscard]] const std::string& path() const noexcept { return empty_; }
    [[nodiscard]] uint64_t logical_bytes() const noexcept { return 0ULL; }
    [[nodiscard]] uint64_t allocated_bytes() const noexcept { return 0ULL; }

private:
    std::string empty_;
};

#endif

} // namespace fib::common
