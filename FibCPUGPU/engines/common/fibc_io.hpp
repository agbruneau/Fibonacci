#pragma once

#include "pow10_inv_tbl.hpp"
#include "sha256_cpuid.hpp"
#include <algorithm>
#include <array>
#include <cassert>
#include <condition_variable>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <mutex>
#include <new>
#include <stdexcept>
#include <string>
#include <vector>

#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#include <sys/stat.h>
#else
#include <cerrno>
#include <fcntl.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

namespace fib::common {

// -----------------------------------------------------------------------------
// FIBC v1 Binary Writer + Ordered Ring Buffer (O_DIRECT + ftruncate on Linux)
// + Exact O(1) Bracketed Scientific Notation Formatter (matching Go fibc/sci.go).
// -----------------------------------------------------------------------------

inline constexpr uint32_t kFibcVersion = 1U;
inline constexpr size_t kFibcHeaderSize = 24ULL;
inline constexpr uint64_t kFibcMaxBitlen = 1ULL << 61U;
inline constexpr size_t kDirectAlignBytes = 4096ULL;

[[nodiscard]] inline uint64_t fibc_bitlen(const uint64_t* limbs, size_t nlimbs) noexcept {
    while (nlimbs > 0ULL && limbs[nlimbs - 1ULL] == 0ULL) {
        --nlimbs;
    }
    if (nlimbs == 0ULL) {
        return 0ULL;
    }
    uint32_t top_bits = 64U - static_cast<uint32_t>(__builtin_clzll(limbs[nlimbs - 1ULL]));
    return static_cast<uint64_t>(nlimbs - 1ULL) * 64ULL + static_cast<uint64_t>(top_bits);
}

inline void write_le32(uint8_t* dst, uint32_t v) noexcept {
    dst[0] = static_cast<uint8_t>(v);
    dst[1] = static_cast<uint8_t>(v >> 8U);
    dst[2] = static_cast<uint8_t>(v >> 16U);
    dst[3] = static_cast<uint8_t>(v >> 24U);
}

inline void write_le64(uint8_t* dst, uint64_t v) noexcept {
    for (int i = 0; i < 8; ++i) {
        dst[i] = static_cast<uint8_t>(v >> (8 * i));
    }
}

[[nodiscard]] inline uint32_t read_le32(const uint8_t* src) noexcept {
    return static_cast<uint32_t>(src[0]) | (static_cast<uint32_t>(src[1]) << 8U) |
           (static_cast<uint32_t>(src[2]) << 16U) | (static_cast<uint32_t>(src[3]) << 24U);
}

[[nodiscard]] inline uint64_t read_le64(const uint8_t* src) noexcept {
    uint64_t v = 0ULL;
    for (int i = 0; i < 8; ++i) {
        v |= static_cast<uint64_t>(src[i]) << (8U * static_cast<unsigned int>(i));
    }
    return v;
}

[[nodiscard]] inline bool validate_fibc_header_fields(uint64_t n, uint64_t bitlen) noexcept {
    if ((bitlen == 0ULL) != (n == 0ULL)) {
        return false;
    }
    return bitlen <= kFibcMaxBitlen;
}

[[nodiscard]] inline bool try_encode_fibc_header(uint8_t hdr[kFibcHeaderSize], uint64_t n,
                                                 uint64_t bitlen) noexcept {
    if (!validate_fibc_header_fields(n, bitlen)) {
        return false;
    }
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    write_le32(hdr + 4, kFibcVersion);
    write_le64(hdr + 8, n);
    write_le64(hdr + 16, bitlen);
    return true;
}

[[nodiscard]] inline bool validate_fibc_header(const uint8_t hdr[kFibcHeaderSize], uint64_t& n_out,
                                               uint64_t& bitlen_out) noexcept {
    if (hdr[0] != 'F' || hdr[1] != 'I' || hdr[2] != 'B' || hdr[3] != 'C') {
        return false;
    }
    if (read_le32(hdr + 4) != kFibcVersion) {
        return false;
    }
    const uint64_t n = read_le64(hdr + 8);
    const uint64_t bitlen = read_le64(hdr + 16);
    if (!validate_fibc_header_fields(n, bitlen)) {
        return false;
    }
    n_out = n;
    bitlen_out = bitlen;
    return true;
}

inline void encode_fibc_header(uint8_t hdr[kFibcHeaderSize], uint64_t n, uint64_t bitlen) {
    if (!try_encode_fibc_header(hdr, n, bitlen)) {
        throw std::invalid_argument("invalid FIBC v1 header (bitlen==0 iff n==0 and bitlen<=2^61)");
    }
}

[[nodiscard]] inline std::string sha256_fibc_frame_hex(uint64_t n, const uint64_t* limbs,
                                                         size_t nlimbs, uint64_t bitlen) {
    uint8_t hdr[kFibcHeaderSize];
    encode_fibc_header(hdr, n, bitlen);
    Sha256 h;
    h.update(hdr, kFibcHeaderSize);
    if (nlimbs > 0ULL) {
        // Host is little-endian (x86_64) matching FIBC LE layout directly.
        h.update(limbs, nlimbs * sizeof(uint64_t));
    }
    auto d = h.final();
    auto hex = Sha256::to_hex(d);
    return std::string(hex.data(), 64ULL);
}

// -----------------------------------------------------------------------------
// DirectFileWriter:
//   - Linux/WSL: O_WRONLY | O_CREAT | (excl ? O_EXCL : O_TRUNC) | O_DIRECT (0600),
//     falling back to buffered open ONLY on EINVAL (e.g. tmpfs / unsupported FS).
//     Aligns writes to 4096 bytes and executes ftruncate(exact_bytes) + fsync + close.
//   - Windows: standard _open + buffered writes + _commit + _close (#ifdef _WIN32).
// -----------------------------------------------------------------------------
class DirectFileWriter {
public:
    explicit DirectFileWriter(size_t stage_bytes = 256ULL * 1024ULL)
        : stage_cap_(((stage_bytes + kDirectAlignBytes - 1ULL) / kDirectAlignBytes) *
                     kDirectAlignBytes) {
        stage_buf_ = static_cast<uint8_t*>(
            ::operator new(stage_cap_, std::align_val_t(kDirectAlignBytes)));
    }

    ~DirectFileWriter() {
        close_abort();
        if (stage_buf_ != nullptr) {
            ::operator delete(stage_buf_, std::align_val_t(kDirectAlignBytes));
            stage_buf_ = nullptr;
        }
    }

    DirectFileWriter(const DirectFileWriter&) = delete;
    DirectFileWriter& operator=(const DirectFileWriter&) = delete;

    [[nodiscard]] bool open(const std::string& path, bool excl = true,
                            bool allow_direct = true) noexcept {
        close_abort();
        total_bytes_ = 0ULL;
        stage_len_ = 0ULL;
        direct_active_ = false;

#ifdef _WIN32
        (void)allow_direct;
        int flags = _O_WRONLY | _O_CREAT | _O_BINARY | (excl ? _O_EXCL : _O_TRUNC);
        fd_ = _open(path.c_str(), flags, _S_IREAD | _S_IWRITE);
        if (fd_ < 0) {
            return false;
        }
        return true;
#else
        int base_flags = O_WRONLY | O_CREAT | (excl ? O_EXCL : O_TRUNC);
        if (allow_direct) {
            fd_ = ::open(path.c_str(), base_flags | O_DIRECT, 0600);
            if (fd_ >= 0) {
                direct_active_ = true;
                return true;
            }
            if (errno != EINVAL && errno != EOPNOTSUPP) {
                return false;
            }
        }
        fd_ = ::open(path.c_str(), base_flags, 0600);
        return fd_ >= 0;
#endif
    }

    [[nodiscard]] bool write_all(const void* data, size_t len) noexcept {
        if (fd_ < 0) {
            return false;
        }
        const auto* ptr = static_cast<const uint8_t*>(data);
        while (len > 0ULL) {
            size_t avail = stage_cap_ - stage_len_;
            size_t chunk = std::min(len, avail);
            std::memcpy(stage_buf_ + stage_len_, ptr, chunk);
            stage_len_ += chunk;
            total_bytes_ += static_cast<uint64_t>(chunk);
            ptr += chunk;
            len -= chunk;
            if (stage_len_ == stage_cap_) {
                if (!flush_stage_full()) {
                    return false;
                }
            }
        }
        return true;
    }

    [[nodiscard]] bool finish_and_close() noexcept {
        if (fd_ < 0) {
            return false;
        }
        bool ok = true;
        if (stage_len_ > 0ULL) {
            if (direct_active_) {
                size_t padded =
                    ((stage_len_ + kDirectAlignBytes - 1ULL) / kDirectAlignBytes) *
                    kDirectAlignBytes;
                if (padded > stage_len_) {
                    std::memset(stage_buf_ + stage_len_, 0, padded - stage_len_);
                }
                ok = write_fd_exact(stage_buf_, padded);
                stage_len_ = 0ULL;
#ifndef _WIN32
                if (ok && ::ftruncate(fd_, static_cast<off_t>(total_bytes_)) != 0) {
                    ok = false;
                }
#endif
            } else {
                ok = write_fd_exact(stage_buf_, stage_len_);
                stage_len_ = 0ULL;
            }
        }
#ifdef _WIN32
        if (ok && _commit(fd_) != 0) {
            ok = false;
        }
        if (_close(fd_) != 0) {
            ok = false;
        }
#else
        if (ok && ::fsync(fd_) != 0) {
            ok = false;
        }
        if (::close(fd_) != 0) {
            ok = false;
        }
#endif
        fd_ = -1;
        return ok;
    }

    void close_abort() noexcept {
        if (fd_ >= 0) {
#ifdef _WIN32
            _close(fd_);
#else
            ::close(fd_);
#endif
            fd_ = -1;
        }
        stage_len_ = 0ULL;
    }

    [[nodiscard]] uint64_t bytes_written() const noexcept { return total_bytes_; }
    [[nodiscard]] bool is_direct() const noexcept { return direct_active_; }

private:
    [[nodiscard]] bool flush_stage_full() noexcept {
        if (stage_len_ == 0ULL) {
            return true;
        }
        bool ok = write_fd_exact(stage_buf_, stage_len_);
        stage_len_ = 0ULL;
        return ok;
    }

    [[nodiscard]] bool write_fd_exact(const uint8_t* buf, size_t nbytes) noexcept {
        size_t off = 0ULL;
        while (off < nbytes) {
#ifdef _WIN32
            unsigned int chunk = static_cast<unsigned int>(
                std::min<size_t>(nbytes - off, static_cast<size_t>(1U << 30)));
            int w = _write(fd_, buf + off, chunk);
            if (w <= 0) {
                return false;
            }
            off += static_cast<size_t>(w);
#else
            ssize_t w = ::write(fd_, buf + off, nbytes - off);
            if (w < 0) {
                if (errno == EINTR) {
                    continue;
                }
                return false;
            }
            if (w == 0) {
                return false;
            }
            off += static_cast<size_t>(w);
#endif
        }
        return true;
    }

    int fd_ = -1;
    uint8_t* stage_buf_ = nullptr;
    size_t stage_cap_ = 0ULL;
    size_t stage_len_ = 0ULL;
    uint64_t total_bytes_ = 0ULL;
    bool direct_active_ = false;
};

// Bounded ordered ring buffer decoupling parallel chunk generation from strict in-order
// sequential writes (`seq_id = 0, 1, 2, ...`) into DirectFileWriter or stdout FILE*.
template <typename SinkFn>
class OrderedRingBuffer {
public:
    explicit OrderedRingBuffer(size_t num_slots, SinkFn sink)
        : num_slots_(std::max<size_t>(2ULL, num_slots)),
          slots_(num_slots_),
          ready_(num_slots_, false),
          sink_(std::move(sink)) {}

    // Push chunk for `seq_id`. Blocks only when the ring window `[next_seq_, next_seq_ + num_slots_)`
    // is saturated by slower later sequences. Flushes strictly in order under serialization.
    bool push(size_t seq_id, std::vector<uint8_t> data) {
        std::unique_lock<std::mutex> lk(mtx_);
        cv_.wait(lk, [&]() { return failed_ || (seq_id - next_seq_ < num_slots_); });
        if (failed_) {
            return false;
        }
        size_t slot = seq_id % num_slots_;
        slots_[slot] = std::move(data);
        ready_[slot] = true;

        // Only one thread flushes at a time (if idle, flush contiguous ready slots).
        if (!flushing_) {
            flushing_ = true;
            while (true) {
                size_t cur_slot = next_seq_ % num_slots_;
                if (!ready_[cur_slot] || failed_) {
                    break;
                }
                std::vector<uint8_t> chunk = std::move(slots_[cur_slot]);
                ready_[cur_slot] = false;
                lk.unlock();
                bool ok = sink_(chunk.data(), chunk.size());
                lk.lock();
                if (!ok) {
                    failed_ = true;
                    break;
                }
                ++next_seq_;
                cv_.notify_all();
            }
            flushing_ = false;
            cv_.notify_all();
        }
        return !failed_;
    }

    bool ok() const noexcept {
        std::lock_guard<std::mutex> lk(mtx_);
        return !failed_;
    }

    void abort() noexcept {
        std::lock_guard<std::mutex> lk(mtx_);
        failed_ = true;
        cv_.notify_all();
    }

private:
    size_t num_slots_;
    std::vector<std::vector<uint8_t>> slots_;
    std::vector<bool> ready_;
    SinkFn sink_;
    mutable std::mutex mtx_;
    std::condition_variable cv_;
    size_t next_seq_ = 0ULL;
    bool flushing_ = false;
    bool failed_ = false;
};

// -----------------------------------------------------------------------------
// Exact O(1) Bracketed Scientific Notation Formatter (matching Go fibc/sci.go)
// -----------------------------------------------------------------------------
namespace detail {

[[nodiscard]] inline bool sci_floor_u128_with_frac(const SciFloat& f, SciU128& floor_val,
                                                   bool& has_frac) noexcept {
    if (f.exp2 <= 0) {
        floor_val = {0ULL, 0ULL};
        has_frac = true;
        return true;
    }
    if (f.exp2 > 128) {
        return false;
    }
    uint64_t top0 = f.mant[f.w - 1];
    uint64_t top1 = f.mant[f.w - 2];
    auto any_prefix = [&](int end) noexcept {
        for (int i = 0; i < end; ++i) {
            if (f.mant[i] != 0ULL) {
                return true;
            }
        }
        return false;
    };
    if (f.exp2 <= 64) {
        unsigned int sh = static_cast<unsigned int>(64 - f.exp2);
        floor_val = {0ULL, top0 >> sh};
        has_frac = (sh > 0U && (top0 & ((1ULL << sh) - 1ULL)) != 0ULL) || any_prefix(f.w - 1);
        return true;
    }
    unsigned int sh = static_cast<unsigned int>(128 - f.exp2);
    if (sh == 0U) {
        floor_val = {top0, top1};
        has_frac = any_prefix(f.w - 2);
    } else {
        floor_val = {top0 >> sh, (top0 << (64U - sh)) | (top1 >> sh)};
        has_frac = ((top1 & ((1ULL << sh) - 1ULL)) != 0ULL) || any_prefix(f.w - 2);
    }
    return true;
}

[[nodiscard]] inline bool build_window_bounds(const uint64_t* top_limbs, size_t win_len,
                                              uint64_t skipped_limbs, uint64_t bitlen,
                                              unsigned int window_bits, int w, SciFloat& x_lo,
                                              SciFloat& x_hi) noexcept {
    int nw = static_cast<int>(window_bits / 64U);
    uint64_t shift = (bitlen > window_bits) ? (bitlen - window_bits) : 0ULL;
    uint64_t skip_limbs = shift / 64ULL;
    unsigned int rem_bits = static_cast<unsigned int>(shift % 64ULL);
    if (skip_limbs < skipped_limbs) {
        return false;
    }
    uint64_t top[8]{};
    uint64_t total_limbs = skipped_limbs + static_cast<uint64_t>(win_len);
    for (int j = 0; j < nw && j < 8; ++j) {
        uint64_t idx = skip_limbs + static_cast<uint64_t>(j);
        if (idx >= total_limbs) {
            continue;
        }
        uint64_t rel = idx - skipped_limbs;
        if (rem_bits == 0U) {
            top[j] = top_limbs[rel];
            continue;
        }
        uint64_t lo_part = top_limbs[rel] >> rem_bits;
        uint64_t hi_part = 0ULL;
        if (idx + 1ULL < total_limbs) {
            hi_part = top_limbs[rel + 1ULL] << (64U - rem_bits);
        }
        top[j] = lo_part | hi_part;
    }
    int hi_w = std::min(nw, 8);
    while (hi_w > 0 && top[hi_w - 1] == 0ULL) {
        --hi_w;
    }
    if (hi_w == 0) {
        return false;
    }
    unsigned int top_bl = 64U - static_cast<unsigned int>(__builtin_clzll(top[hi_w - 1]));
    unsigned int norm_sh = 64U - top_bl;
    x_lo = SciFloat{};
    x_lo.w = w;
    uint64_t prev = 0ULL;
    for (int j = 0; j < hi_w && j < 8; ++j) {
        uint64_t cur = top[j];
        uint64_t lo_part = (j > 0 && norm_sh > 0U) ? (prev >> (64U - norm_sh)) : 0ULL;
        x_lo.mant[w - hi_w + j] = (cur << norm_sh) | lo_part;
        prev = cur;
    }
    x_lo.exp2 =
        static_cast<int64_t>(shift) + static_cast<int64_t>(static_cast<uint64_t>(hi_w - 1) * 64ULL + top_bl);
    x_hi = x_lo;
    if (shift != 0ULL) {
        uint64_t add_carry = 1ULL << norm_sh;
        for (int idx = w - hi_w; idx < w && add_carry != 0ULL; ++idx) {
            __uint128_t s = static_cast<__uint128_t>(x_hi.mant[idx]) + add_carry;
            x_hi.mant[idx] = static_cast<uint64_t>(s);
            add_carry = static_cast<uint64_t>(s >> 64);
        }
        if (add_carry != 0ULL) {
            for (int idx = 0; idx + 1 < w; ++idx) {
                x_hi.mant[idx] = (x_hi.mant[idx] >> 1U) | (x_hi.mant[idx + 1] << 63U);
            }
            x_hi.mant[w - 1] = (x_hi.mant[w - 1] >> 1U) | (1ULL << 63U);
            ++x_hi.exp2;
        }
    }
    return true;
}

[[nodiscard]] inline bool try_sci_window(const uint64_t* top_limbs, size_t win_len,
                                         uint64_t skipped_limbs, uint64_t bitlen,
                                         unsigned int window_bits, int w, int precision,
                                         std::string& out) {
    SciFloat x_lo{}, x_hi{};
    if (!build_window_bounds(top_limbs, win_len, skipped_limbs, bitlen, window_bits, w, x_lo,
                             x_hi)) {
        return false;
    }
    uint64_t e = mulhi64(bitlen - 1ULL, kLog10TwoFrac64);
    for (int iter = 0; iter < 4; ++iter) {
        if (e + 1ULL >= (1ULL << 40U)) {
            return false;
        }
        auto [pe_lo, pe_hi] = pow10_interval(kPow10Table2J, e, w);
        auto [pep1_lo, pep1_hi] = pow10_interval(kPow10Table2J, e + 1ULL, w);
        if (sci_float_cmp(x_hi, pe_lo) <= 0) {
            if (e == 0ULL) {
                return false;
            }
            --e;
            continue;
        }
        if (sci_float_cmp(x_lo, pep1_hi) >= 0) {
            ++e;
            continue;
        }
        uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
        if (sci_float_cmp(x_lo, pe_hi) >= 0 && sci_float_cmp(x_hi, pep1_lo) <= 0) {
            if (e < p_minus1) {
                return false;
            }
            auto [inv_lo, inv_hi] = pow10_interval(kInvPow10Table2J, e - p_minus1, w);
            SciFloat two_m_lo = sci_float_mul(x_lo, inv_lo, false);
            ++two_m_lo.exp2;
            SciFloat two_m_hi = sci_float_mul(x_hi, inv_hi, true);
            ++two_m_hi.exp2;
            SciU128 f_lo{}, f_hi{};
            bool frac_lo = false, unused_frac = false;
            if (!sci_floor_u128_with_frac(two_m_lo, f_lo, frac_lo) ||
                !sci_floor_u128_with_frac(two_m_hi, f_hi, unused_frac)) {
                return false;
            }
            SciU128 cand = sci_u128_rsh1(sci_u128_add(f_lo, {0ULL, 1ULL}));
            SciU128 two_cand = sci_u128_lsh1(cand);
            SciU128 two_cand_m1 = sci_u128_sub(two_cand, {0ULL, 1ULL});
            bool gt_lower =
                sci_u128_cmp(f_lo, two_cand_m1) > 0 || (sci_u128_cmp(f_lo, two_cand_m1) == 0 && frac_lo);
            bool lt_upper = sci_u128_cmp(f_hi, two_cand) <= 0;
            if (!gt_lower || !lt_upper) {
                return false;
            }
            if (sci_u128_cmp(cand, kPow10U128[static_cast<size_t>(precision)]) == 0) {
                cand = kPow10U128[static_cast<size_t>(precision - 1)];
                ++e;
            }
            if (sci_u128_cmp(cand, kPow10U128[static_cast<size_t>(precision - 1)]) < 0 ||
                sci_u128_cmp(cand, kPow10U128[static_cast<size_t>(precision)]) >= 0) {
                return false;
            }
            out = format_sci_mantissa(cand, e, precision);
            return true;
        }
        if (sci_float_cmp(x_lo, pe_hi) >= 0 && sci_float_cmp(x_hi, pep1_lo) > 0) {
            uint64_t e_next = e + 1ULL;
            if (e_next < p_minus1) {
                return false;
            }
            auto [inv_lo, inv_hi] = pow10_interval(kInvPow10Table2J, e_next - p_minus1, w);
            SciFloat m_lo = sci_float_mul(x_lo, inv_lo, false);
            SciFloat m_hi = sci_float_mul(x_hi, inv_hi, true);
            SciFloat twenty_m_lo = sci_float_mul_small(m_lo, 5ULL, false);
            twenty_m_lo.exp2 += 2;
            SciFloat two_m_hi = m_hi;
            ++two_m_hi.exp2;
            SciU128 f_lo20{}, f_hi2{};
            bool frac_lo20 = false, unused_frac = false;
            if (!sci_floor_u128_with_frac(twenty_m_lo, f_lo20, frac_lo20) ||
                !sci_floor_u128_with_frac(two_m_hi, f_hi2, unused_frac)) {
                return false;
            }
            SciU128 base = kPow10U128[static_cast<size_t>(precision - 1)];
            SciU128 lower_bound = sci_u128_sub(sci_u128_mul(base, {0ULL, 20ULL}), {0ULL, 1ULL});
            SciU128 upper_bound = sci_u128_lsh1(base);
            bool gt_lower = sci_u128_cmp(f_lo20, lower_bound) > 0 ||
                            (sci_u128_cmp(f_lo20, lower_bound) == 0 && frac_lo20);
            bool lt_upper = sci_u128_cmp(f_hi2, upper_bound) <= 0;
            if (!gt_lower || !lt_upper) {
                return false;
            }
            out = format_sci_mantissa(base, e_next, precision);
            return true;
        }
        return false;
    }
    return false;
}

// Exact small integer fallback up to 512 bits (8 limbs) when skipped_limbs == 0.
struct SmallU512 {
    uint64_t w[8]{};
};

[[nodiscard]] inline int u512_cmp(const SmallU512& a, const SmallU512& b) noexcept {
    for (int i = 7; i >= 0; --i) {
        if (a.w[i] != b.w[i]) {
            return (a.w[i] < b.w[i]) ? -1 : 1;
        }
    }
    return 0;
}

[[nodiscard]] inline SmallU512 u512_sub(const SmallU512& a, const SmallU512& b) noexcept {
    SmallU512 r{};
    uint64_t borrow = 0ULL;
    for (int i = 0; i < 8; ++i) {
        __uint128_t sub = static_cast<__uint128_t>(b.w[i]) + borrow;
        if (static_cast<__uint128_t>(a.w[i]) >= sub) {
            r.w[i] = static_cast<uint64_t>(static_cast<__uint128_t>(a.w[i]) - sub);
            borrow = 0ULL;
        } else {
            r.w[i] = static_cast<uint64_t>((static_cast<__uint128_t>(1ULL) << 64) + a.w[i] - sub);
            borrow = 1ULL;
        }
    }
    return r;
}

[[nodiscard]] inline SmallU512 u512_mul64(const SmallU512& a, uint64_t k) noexcept {
    SmallU512 r{};
    uint64_t carry = 0ULL;
    for (int i = 0; i < 8; ++i) {
        __uint128_t p = static_cast<__uint128_t>(a.w[i]) * k + carry;
        r.w[i] = static_cast<uint64_t>(p);
        carry = static_cast<uint64_t>(p >> 64);
    }
    return r;
}

[[nodiscard]] inline SmallU512 u512_pow10(uint64_t exp) noexcept {
    SmallU512 r{};
    r.w[0] = 1ULL;
    for (uint64_t i = 0ULL; i < exp; ++i) {
        r = u512_mul64(r, 10ULL);
    }
    return r;
}

[[nodiscard]] inline std::pair<SmallU512, SmallU512> u512_divmod(const SmallU512& a,
                                                                 const SmallU512& d) noexcept {
    SmallU512 q{}, r{};
    for (int bit = 511; bit >= 0; --bit) {
        // r <<= 1
        uint64_t carry = (a.w[bit / 64] >> (bit % 64)) & 1ULL;
        for (int i = 0; i < 8; ++i) {
            uint64_t next_c = r.w[i] >> 63U;
            r.w[i] = (r.w[i] << 1U) | carry;
            carry = next_c;
        }
        if (u512_cmp(r, d) >= 0) {
            r = u512_sub(r, d);
            q.w[bit / 64] |= (1ULL << (bit % 64));
        }
    }
    return {q, r};
}

[[nodiscard]] inline std::string format_sci_exact_small512(const uint64_t* limbs, size_t nlimbs,
                                                           uint64_t bitlen, int precision) {
    SmallU512 x{};
    for (size_t i = 0ULL; i < std::min<size_t>(nlimbs, 8ULL); ++i) {
        x.w[i] = limbs[i];
    }
    uint64_t e = mulhi64(bitlen - 1ULL, kLog10TwoFrac64);
    SmallU512 p_e = u512_pow10(e);
    SmallU512 p_ep1 = u512_mul64(p_e, 10ULL);
    while (u512_cmp(x, p_ep1) >= 0) {
        ++e;
        p_e = p_ep1;
        p_ep1 = u512_mul64(p_e, 10ULL);
    }
    while (e > 0ULL && u512_cmp(x, p_e) < 0) {
        --e;
        p_e = u512_pow10(e);
    }
    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    if (e <= p_minus1) {
        SmallU512 scaled = u512_mul64(x, kPow10U128[p_minus1 - e].lo);
        return format_sci_mantissa({scaled.w[1], scaled.w[0]}, e, precision);
    }
    SmallU512 d = u512_pow10(e - p_minus1);
    auto [q, r] = u512_divmod(x, d);
    SmallU512 two_r = u512_mul64(r, 2ULL);
    int cmp = u512_cmp(two_r, d);
    SciU128 mant{q.w[1], q.w[0]};
    if (cmp > 0 || (cmp == 0 && (mant.lo & 1ULL) == 1ULL)) {
        mant = sci_u128_add(mant, {0ULL, 1ULL});
    }
    if (sci_u128_cmp(mant, kPow10U128[static_cast<size_t>(precision)]) == 0) {
        mant = kPow10U128[static_cast<size_t>(precision - 1)];
        ++e;
    }
    return format_sci_mantissa(mant, e, precision);
}

} // namespace detail

// Format F(n) in canonical O(1) scientific notation from bitlen and the top limbs window.
// Guaranteed character-for-character parity with Go fibc.FormatScientificFromTopLimbs.
[[nodiscard]] inline std::string format_scientific_from_top_limbs(uint64_t bitlen,
                                                                  const uint64_t* top_limbs,
                                                                  size_t win_len,
                                                                  size_t total_limbs,
                                                                  int precision) {
    if (precision < 1 || precision > 34) {
        throw std::invalid_argument("precision out of [1, 34]");
    }
    if (bitlen == 0ULL) {
        return "0";
    }
    if (win_len == 0ULL || win_len > total_limbs) {
        throw std::invalid_argument("invalid top_limbs window");
    }
    uint64_t skipped_limbs = static_cast<uint64_t>(total_limbs - win_len);
    if (skipped_limbs == 0ULL && bitlen <= 128ULL) {
        uint64_t lo = top_limbs[0];
        uint64_t hi = (win_len >= 2ULL) ? top_limbs[1] : 0ULL;
        return detail::format_sci_u128({hi, lo}, precision);
    }
    std::string out;
    if (detail::try_sci_window(top_limbs, win_len, skipped_limbs, bitlen, 128U, 4, precision, out)) {
        return out;
    }
    if (detail::try_sci_window(top_limbs, win_len, skipped_limbs, bitlen, 256U, 6, precision, out)) {
        return out;
    }
    if (detail::try_sci_window(top_limbs, win_len, skipped_limbs, bitlen, 512U, 10, precision, out)) {
        return out;
    }
    if (skipped_limbs == 0ULL && bitlen <= 512ULL) {
        return detail::format_sci_exact_small512(top_limbs, win_len, bitlen, precision);
    }
    throw std::runtime_error("sci interval ambiguous across 128/256/512 windows");
}

[[nodiscard]] inline std::string format_scientific_limbs(const uint64_t* limbs, size_t nlimbs,
                                                         uint64_t bitlen, int precision) {
    if (bitlen == 0ULL) {
        return "0";
    }
    size_t keep = std::min<size_t>(nlimbs, 10ULL);
    return format_scientific_from_top_limbs(bitlen, limbs + (nlimbs - keep), keep, nlimbs,
                                            precision);
}

} // namespace fib::common
