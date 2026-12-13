#pragma once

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

inline void encode_fibc_header(uint8_t hdr[kFibcHeaderSize], uint64_t n, uint64_t bitlen) noexcept {
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    write_le32(hdr + 4, kFibcVersion);
    write_le64(hdr + 8, n);
    write_le64(hdr + 16, bitlen);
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

struct SciU128 {
    uint64_t hi = 0ULL;
    uint64_t lo = 0ULL;
};

[[nodiscard]] constexpr int sci_u128_cmp(SciU128 a, SciU128 b) noexcept {
    if (a.hi != b.hi) {
        return (a.hi < b.hi) ? -1 : 1;
    }
    if (a.lo != b.lo) {
        return (a.lo < b.lo) ? -1 : 1;
    }
    return 0;
}

[[nodiscard]] constexpr SciU128 sci_u128_add(SciU128 a, SciU128 b) noexcept {
    __uint128_t v = (static_cast<__uint128_t>(a.hi) << 64) | a.lo;
    v += (static_cast<__uint128_t>(b.hi) << 64) | b.lo;
    return {static_cast<uint64_t>(v >> 64), static_cast<uint64_t>(v)};
}

[[nodiscard]] constexpr SciU128 sci_u128_sub(SciU128 a, SciU128 b) noexcept {
    __uint128_t va = (static_cast<__uint128_t>(a.hi) << 64) | a.lo;
    __uint128_t vb = (static_cast<__uint128_t>(b.hi) << 64) | b.lo;
    __uint128_t d = va - vb;
    return {static_cast<uint64_t>(d >> 64), static_cast<uint64_t>(d)};
}

[[nodiscard]] constexpr SciU128 sci_u128_mul(SciU128 a, SciU128 b) noexcept {
    __uint128_t va = (static_cast<__uint128_t>(a.hi) << 64) | a.lo;
    __uint128_t vb = (static_cast<__uint128_t>(b.hi) << 64) | b.lo;
    __uint128_t p = va * vb;
    return {static_cast<uint64_t>(p >> 64), static_cast<uint64_t>(p)};
}

[[nodiscard]] constexpr SciU128 sci_u128_lsh1(SciU128 a) noexcept {
    return {(a.hi << 1) | (a.lo >> 63), a.lo << 1};
}

[[nodiscard]] constexpr SciU128 sci_u128_rsh1(SciU128 a) noexcept {
    return {a.hi >> 1, (a.hi << 63) | (a.lo >> 1)};
}

[[nodiscard]] constexpr std::pair<SciU128, uint64_t> sci_u128_div10(SciU128 a) noexcept {
    __uint128_t v = (static_cast<__uint128_t>(a.hi) << 64) | a.lo;
    __uint128_t q = v / 10U;
    uint64_t r = static_cast<uint64_t>(v % 10U);
    return {{static_cast<uint64_t>(q >> 64), static_cast<uint64_t>(q)}, r};
}

[[nodiscard]] constexpr std::pair<SciU128, SciU128> sci_u128_divmod(SciU128 a, SciU128 d) noexcept {
    __uint128_t va = (static_cast<__uint128_t>(a.hi) << 64) | a.lo;
    __uint128_t vd = (static_cast<__uint128_t>(d.hi) << 64) | d.lo;
    __uint128_t q = va / vd;
    __uint128_t r = va % vd;
    return {{static_cast<uint64_t>(q >> 64), static_cast<uint64_t>(q)},
            {static_cast<uint64_t>(r >> 64), static_cast<uint64_t>(r)}};
}

[[nodiscard]] inline std::array<SciU128, 39> make_pow10_u128() noexcept {
    std::array<SciU128, 39> t{};
    t[0] = {0ULL, 1ULL};
    for (size_t i = 1ULL; i < t.size(); ++i) {
        t[i] = sci_u128_mul(t[i - 1ULL], {0ULL, 10ULL});
    }
    return t;
}

inline const std::array<SciU128, 39> kPow10U128 = make_pow10_u128();
inline constexpr uint64_t kLog10TwoFrac64 = 0x4d104d427de7fbccULL;

[[nodiscard]] inline uint64_t mulhi64(uint64_t a, uint64_t b) noexcept {
    return static_cast<uint64_t>((static_cast<__uint128_t>(a) * static_cast<__uint128_t>(b)) >>
                                 64);
}

[[nodiscard]] inline std::string format_sci_mantissa(SciU128 mant, uint64_t exp, int precision) {
    char digits[40]{};
    SciU128 cur = mant;
    for (int i = precision - 1; i >= 0; --i) {
        auto [q, rem] = sci_u128_div10(cur);
        digits[i] = static_cast<char>('0' + rem);
        cur = q;
    }
    std::string out;
    out.reserve(static_cast<size_t>(precision) + 32ULL);
    out.push_back(digits[0]);
    if (precision > 1) {
        out.push_back('.');
        out.append(digits + 1, static_cast<size_t>(precision - 1));
    }
    out.push_back('e');
    out.push_back('+');
    if (exp < 10ULL) {
        out.push_back('0');
        out.push_back(static_cast<char>('0' + exp));
    } else {
        out.append(std::to_string(exp));
    }
    return out;
}

[[nodiscard]] inline std::string format_sci_u128(SciU128 x, int precision) {
    if (x.hi == 0ULL && x.lo == 0ULL) {
        return "0";
    }
    uint32_t bl = (x.hi != 0ULL) ? (128U - static_cast<uint32_t>(__builtin_clzll(x.hi)))
                                 : (64U - static_cast<uint32_t>(__builtin_clzll(x.lo)));
    uint64_t e = mulhi64(static_cast<uint64_t>(bl - 1U), kLog10TwoFrac64);
    while (e + 1ULL < kPow10U128.size() && sci_u128_cmp(x, kPow10U128[e + 1ULL]) >= 0) {
        ++e;
    }
    while (e > 0ULL && sci_u128_cmp(x, kPow10U128[e]) < 0) {
        --e;
    }
    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    SciU128 mant{};
    if (e < p_minus1) {
        mant = sci_u128_mul(x, kPow10U128[p_minus1 - e]);
    } else if (e == p_minus1) {
        mant = x;
    } else {
        SciU128 d = kPow10U128[e - p_minus1];
        auto [q, r] = sci_u128_divmod(x, d);
        int cmp = sci_u128_cmp(sci_u128_lsh1(r), d);
        if (cmp > 0 || (cmp == 0 && (q.lo & 1ULL) == 1ULL)) {
            q = sci_u128_add(q, {0ULL, 1ULL});
        }
        if (sci_u128_cmp(q, kPow10U128[static_cast<size_t>(precision)]) == 0) {
            q = kPow10U128[static_cast<size_t>(precision - 1)];
            ++e;
        }
        mant = q;
    }
    return format_sci_mantissa(mant, e, precision);
}

struct Pow10Entry {
    uint64_t mant[10];
    int64_t exp2;
    bool exact;
};

inline constexpr Pow10Entry kPow10Table2J[40] = {
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0xa000000000000000ULL}, 4, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0xc800000000000000ULL}, 7, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0x9c40000000000000ULL}, 14, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0xbebc200000000000ULL}, 27, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0x8e1bc9bf04000000ULL}, 54, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0xf020000000000000ULL, 0x9dc5ada82b70b59dULL}, 107, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0x50f8080000000000ULL, 0x3cbf6b71c76b25fbULL, 0xc2781f49ffcfa6d5ULL}, 213, true},
    {{0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0x424ba54f80400000ULL, 0x0bc3c54e3f40f7e6ULL, 0x0234f3fd7b08dd39ULL, 0xc66f336c36b10137ULL, 0x93ba47c980e98cdfULL}, 426, true},
    {{0xcf80200000000000ULL, 0x33ee57da70eb7305ULL, 0xca18c242a5f0fb1bULL, 0xbb01f9e94dce0d7bULL, 0xccd604d64e2ddab2ULL, 0x5a6b43a2a6c495b8ULL, 0xae780c7fea81c788ULL, 0x851e4cbf3de2f98aULL, 0xddbb901b98feeab7ULL, 0xaa7eebfb9df9de8dULL}, 851, true},
    {{0x9994e2bd75fd1f6dULL, 0x261fe034af3fe38aULL, 0x07cafb1af42d48c9ULL, 0x549d5d6f25948477ULL, 0x74a24bbae09b3399ULL, 0x0b9a1d7d634df2d8ULL, 0x422d38ea3584cde4ULL, 0x9c6583981d134cbaULL, 0xcc655c54bc5058f8ULL, 0xe319a0aea60e91c6ULL}, 1701, false},
    {{0x5480643ee80d7eaaULL, 0x52a22f1246e7f13bULL, 0xd78016e010459004ULL, 0x8187a351927d3cc8ULL, 0x4a9cf154d24daa37ULL, 0x253069a5c329f9afULL, 0xd6f4b6d27bd1c61cULL, 0x526b988275249b0fULL, 0x650d3d28f18b50ceULL, 0xc976758681750c17ULL}, 3402, false},
    {{0x53b7d77cd8c6be71ULL, 0x836230af908b40a7ULL, 0x22771e50f30278c9ULL, 0x928e61d08e2d6942ULL, 0x1b93cf2ee5ca6f7eULL, 0x8b21c11eb962b1b6ULL, 0x77154ce2bcba1964ULL, 0x6a3197bbebe3034fULL, 0xa74d28ce329ace52ULL, 0x9e8b3b5dc53d5de4ULL}, 6804, false},
    {{0x50376d8dc86bf968ULL, 0x427aba16a9ee9d72ULL, 0x8092c808df0f983aULL, 0x2db0d164ea315c84ULL, 0xea38aac7e917a569ULL, 0xfff0d1d2e18469b1ULL, 0xdd5cf7c945f22a3fULL, 0x65761fb2444e2267ULL, 0xc94c153f804a4a92ULL, 0xc46052028a20979aULL}, 13607, false},
    {{0x479adb9c174df73fULL, 0x441cd8b0460d2abfULL, 0x35fbdab262df61c0ULL, 0xd54759925092b445ULL, 0x0c3f77471b93102aULL, 0x98ab274a132284c8ULL, 0x412e0901a7bb6c7dULL, 0x072b211aceb5055eULL, 0x0c7c2892305f4e12ULL, 0x96a3a1d17faf211aULL}, 27214, false},
    {{0x9c5cbbb6d014e5bcULL, 0xdf384b6dad804ce9ULL, 0xbf9b9037ac0f1c00ULL, 0x9984733ae85f4836ULL, 0x2b5b0598d235b819ULL, 0xa23cb61d4e761864ULL, 0x7c4f561e933c14d4ULL, 0xeea4a43b2888144aULL, 0x6226e1134dc6c888ULL, 0xb1485471f16603b5ULL}, 54427, false},
    {{0x963c29b9655554e3ULL, 0xa48e089a8b707cbcULL, 0x4b807ea36d1934f3ULL, 0x3dd8ece4f5b52fd5ULL, 0x962356cdefe0ea0fULL, 0x26ff6a4c606cf3f9ULL, 0x00ba376f07afc6c5ULL, 0xa3a3210f13afdf93ULL, 0xb3c1068fdbaa558bULL, 0xf58a326a5783a749ULL}, 108853, false},
    {{0xb0062e3592d64529ULL, 0x6756a3ee7e4e2d09ULL, 0xb97d115cc45c39a9ULL, 0x0b783161dd0b904dULL, 0x3113f680b5b060fbULL, 0x50d4a3d75514e6a8ULL, 0x0c03d8b3134c5b9eULL, 0x4ba19289c718ebe1ULL, 0x71cf55536ae2e412ULL, 0xeb81cf19f0160e7fULL}, 217706, false},
    {{0xf334f95124a39f9fULL, 0xe369ffacc898cdbbULL, 0x9410500921eeea49ULL, 0x32d368da6306f6a1ULL, 0x4f411a904733b27cULL, 0xbd165810b2181f41ULL, 0x741442da159de9aaULL, 0x1cd54215cfa3bc72ULL, 0x084da5a21ee8580dULL, 0xd8a7940bfe7769bdULL}, 435412, false},
    {{0x5598677b58137885ULL, 0x5fb0ea88970c18dcULL, 0xc8822f58eefba841ULL, 0x9143c3d1af4579caULL, 0xa5943f6f1d015a17ULL, 0x2ec9e02d62d75239ULL, 0xd391e3b3292701d8ULL, 0xf662839762ea5dc8ULL, 0xe01ab22ec1c080a6ULL, 0xb75b3786baad6104ULL}, 870824, false},
    {{0xc71d6a88c7b858e2ULL, 0xcf1a37e0a1f03a55ULL, 0xe34e191a63b1e4bbULL, 0x3e81dd8c2758db81ULL, 0x68bc4862ab1856edULL, 0x11aa6e24412496d1ULL, 0x75dd3ccda6e2ff6cULL, 0x7c8bc2d930803234ULL, 0x672f8d86f5c3f7eaULL, 0x835389e324b7c316ULL}, 1741648, false},
    {{0xa666d1a03de9f3c0ULL, 0x9df15f751bc80ea0ULL, 0x0074c8e46b9db55bULL, 0xe40df3c2526cae95ULL, 0x6767b837c3c3e5d9ULL, 0x0e41438b846cf140ULL, 0x7e8105a1f75b0e54ULL, 0xf3b04ad448277f26ULL, 0x802f75412922cc45ULL, 0x86bd34c256458f50ULL}, 3483295, false},
    {{0xdc079f00ed6f386bULL, 0x7f38acc7078dc70cULL, 0x59f471f1ad14d2e6ULL, 0xe19d87267c4b7a13ULL, 0x88fcb770db846df6ULL, 0x47f429b123707f60ULL, 0xb3b65c47342a13acULL, 0x6b770ccd9d7b65fcULL, 0x078f5c33212ebf2bULL, 0x8dd53e24c84776a2ULL}, 6966589, false},
    {{0x409d6f0c3198123dULL, 0xc387033a3c293cc5ULL, 0x588079f28d0af0cbULL, 0xfa386d0af11d0c68ULL, 0xf4ff9d2c44c50ee1ULL, 0x9b001e726b550358ULL, 0x1fc7f1037c41ec5aULL, 0x5e7e637731b66934ULL, 0xe8682d57028ebfddULL, 0x9d293029f9d3abcaULL}, 13933177, false},
    {{0x87b8e6579b639eacULL, 0xea49e7fde88e5325ULL, 0x1a89ca24d4786d41ULL, 0x0c571ef435334429ULL, 0x684028b47ee0c458ULL, 0x52a08399ffad5af9ULL, 0x9d7096c7f5931eebULL, 0x31b4e55be541c7d7ULL, 0x842994ac3a7f0e40ULL, 0xc0f71767e5ded62aULL}, 27866353, false},
    {{0x621e00b449f49d44ULL, 0xffe7d944047e47e1ULL, 0xb30c4444502715faULL, 0x8a40a3d6044483fcULL, 0xc045f4d8fa7ff98cULL, 0x364b6bd006db10e5ULL, 0xa1d21c01ca6076f8ULL, 0xd308a9f0af9b56fcULL, 0xde7dce55439ec3c6ULL, 0x9173919a056faab9ULL}, 55732706, false},
    {{0x01807898445f265eULL, 0x9de9c078f1d4ff54ULL, 0xba7ef850a72b6da7ULL, 0x804f9e0c5a42624eULL, 0x1da16fe506a7306cULL, 0xd2ecae6514bb34f6ULL, 0xc422ed863a96818bULL, 0x0099d93c6a2fe470ULL, 0xf5cbd79dd8115a6aULL, 0xa5483e393ab27119ULL}, 111465411, false},
    {{0x857f7551cd9c6bbaULL, 0xb647780de1259d42ULL, 0x279cc021258cb477ULL, 0x8badea86647ba39fULL, 0xd1561913fe3da96dULL, 0x5839ce368db52090ULL, 0xd5f4fe90080dd45dULL, 0xbefbb783ddfb4c63ULL, 0x6a4e9db45ff0f81aULL, 0xd56c6931a9f59ec9ULL}, 222930821, false},
    {{0xcdd2b02550554ed9ULL, 0xe778184da04488c5ULL, 0x0adfcd7af0ea60e6ULL, 0x561f60b04588f306ULL, 0x768f949e024fb446ULL, 0x629cf4999c039dd5ULL, 0xa6043f2e7ba187d1ULL, 0x665437e408132aa3ULL, 0x21f6be61a5acca51ULL, 0xb1ed94f591f3e887ULL}, 445861642, false},
    {{0x445bc4a83dd2412fULL, 0xd64a76c9e1c5aa86ULL, 0xeb737589d14fc36cULL, 0xddd67f3b8b6a9e60ULL, 0x44a1bfeb8bbb0175ULL, 0xcbd754569def6812ULL, 0x4014370b697ce650ULL, 0x577dc17bc51d745eULL, 0x38333bb05d10664cULL, 0xf754c8f17260c2f4ULL}, 891723283, false},
    {{0x7f3cdc0a7ec76939ULL, 0x307cb60debde2e42ULL, 0x10e7b8ae6f1df364ULL, 0x75ac979fb35e7454ULL, 0x7e0f09378e275e77ULL, 0xa909d876599eccaaULL, 0xee5e8ee9e9083227ULL, 0xf745eb5a01133b5dULL, 0xf29eb8a3aabb8161ULL, 0xeef4b7d666e3ee22ULL}, 1783446566, false},
    {{0x2a027a8d4499af15ULL, 0x88ef1a23dc57c310ULL, 0x4e3ac7f911bcdd16ULL, 0x2b928810220c2dadULL, 0x8f050dca66b87e49ULL, 0xb11195d542fcd1c1ULL, 0x3b036dc9b508146aULL, 0xa4b3c640be17a887ULL, 0xfaa023e0df9e8a3cULL, 0xdf0befc19c082bf0ULL}, 3566893132, false},
    {{0x842a29db3b2acb1fULL, 0xfd1bd3cc10a75193ULL, 0xa9c1487d8f25d0a7ULL, 0x56e82c1fe3ebe9d3ULL, 0xd69a36e4ce2c1ca5ULL, 0x095c6a4f21ac4773ULL, 0x123eede42db37f11ULL, 0xb79633350314c2f0ULL, 0x80d0b3663b6b13d5ULL, 0xc255cc41c904b905ULL}, 7133786264, false},
    {{0xe80b033d47653ba7ULL, 0x9deec78bf4f0267bULL, 0x3090da2ec6883fbcULL, 0x0dfcec761fd1a105ULL, 0x1d7dd8d61578d1a5ULL, 0xc6cb4a5d7680bcc1ULL, 0x286826df3befabd3ULL, 0xfaea606082d7059eULL, 0x6e02ff370e047c4fULL, 0x93862654fb538ed6ULL}, 14267572528LL, false},
    {{0x4dbcbb563ffb45afULL, 0xd52a0a3c566e5fddULL, 0x5cd6190e28acee47ULL, 0x7369cb023324bd86ULL, 0xe675fac7806d1d26ULL, 0x53cb087ae5b71fc1ULL, 0x37cba19f3dcd3f8fULL, 0xd0aec95040b6f2e2ULL, 0xfd99edf7cfdee79eULL, 0xaa06aca37eacd0acULL}, 28535145055LL, false},
    {{0x83d739325cc78c3eULL, 0x1d16500bbb6a37ebULL, 0x1529a3487842cf52ULL, 0xe2ecab0862d71d05ULL, 0xae1f9744c98edb4aULL, 0xb4a19b9161eb0265ULL, 0x9f64f70c03a2a10aULL, 0x402a36e7c3aba9c8ULL, 0xa02a2cd2db5b621fULL, 0xe1d9baeb60a71fc4ULL}, 57070290109LL, false},
    {{0xe229a4f14dfaef5eULL, 0xbf7f9f790ee8eb27ULL, 0x08ada01b858f26a6ULL, 0xdb4706cace863685ULL, 0x2400239d481f8ba0ULL, 0xb20e2691dc715fcbULL, 0x6754354658c39fe5ULL, 0x4763b87d69f99eacULL, 0xee5d7af3e83903bbULL, 0xc74073c02b6a8208ULL}, 114140580218LL, false},
    {{0xb19da2284ed52ba8ULL, 0x2766990254703a30ULL, 0xf907ee7adef1785cULL, 0x4b81f81ecc20687aULL, 0xeb2f7a4126aacbd4ULL, 0xd291017b2e2cbb22ULL, 0x3628446407c1dffdULL, 0x0c29660e6747a7afULL, 0xbf008b7127322fedULL, 0x9b15442ed7eb82adULL}, 228281160436LL, false},
    {{0xf5d15784adee98e0ULL, 0x325badaaad1f9ae9ULL, 0xcd18d9e5797e5042ULL, 0x77cbab3e23265d37ULL, 0xd67fdd8a11046019ULL, 0xf7a43ecb03986bfbULL, 0x825eb7dfca54ac19ULL, 0xfb1d7af79634ca39ULL, 0x83f16207b1a3ddc3ULL, 0xbbe584a9f69f1052ULL}, 456562320871LL, false},
    {{0x387023e77d844e58ULL, 0xe24c4d2d6fde6870ULL, 0xd1989aa233e02346ULL, 0x55ca8e1f347114dfULL, 0xbf60f739ed5e7540ULL, 0xc5fc3b3ba931fbe8ULL, 0x7a16d7f4a44d954cULL, 0x1e6384eda8b4bf4aULL, 0x54d16e479e32cbd6ULL, 0x89e91d96eb1f5197ULL}, 913124641742LL, false},
    {{0x9ba14c014719983aULL, 0xa7ce2b1fb042c1f2ULL, 0xeeea2f874ffb6697ULL, 0x8677c3b9a8785032ULL, 0x2a931758c40accc6ULL, 0x1e593719101bf9f5ULL, 0x19c0c41f39fdef90ULL, 0x0578a023fd7ef250ULL, 0xeec5eee5e0f3e972ULL, 0x9496abe4cf961d27ULL}, 1826249283483LL, false},
};

inline constexpr Pow10Entry kInvPow10Table2J[40] = {
    {{0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL}, -3, false},
    {{0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL}, -6, false},
    {{0x36113404ea4a8c15ULL, 0x71758e219652bd3cULL, 0x31f8a0902de00d1bULL, 0xaacd9e83e425aee6ULL, 0x0f27bb2fec56d5cfULL, 0x923a29c779a6b50bULL, 0x67381d7dbf487fcbULL, 0xc154c985f06f6944ULL, 0xd3c36113404ea4a8ULL, 0xd1b71758e219652bULL}, -13, false},
    {{0xf289cac489dd3900ULL, 0xb5d437d025f2addcULL, 0x94406951a83e4d17ULL, 0x55091bdd8125039aULL, 0x8dd947039f9cbde6ULL, 0x5705755fd37a3b04ULL, 0x7068f3b46d2f8350ULL, 0x3d4d3d758161697cULL, 0xfdc20d2b36ba7c3dULL, 0xabcc77118461cefcULL}, -26, false},
    {{0x04093289cd450e52ULL, 0x56f524448ae28440ULL, 0x9c549671fcf03cb3ULL, 0xb82b4f8baffdb8f6ULL, 0x858294ca267ae62dULL, 0xd6e012cf7fa7cf42ULL, 0x23ccd3484db670aaULL, 0xbf716c1add27f085ULL, 0x4c2ebe687989a9b3ULL, 0xe69594bec44de15bULL}, -53, false},
    {{0xab3728ce177e120fULL, 0xf7c25fc97727ac4eULL, 0xd94d6dd8a0d48efcULL, 0xd185e627c28efd14ULL, 0x3c7ede8038a3b843ULL, 0x56760892162196afULL, 0x59e338e387ad8e28ULL, 0x0b5b1aa028ccd99eULL, 0x67de18eda5814af2ULL, 0xcfb11ead453994baULL}, -106, false},
    {{0x0e64ecddac3e5db4ULL, 0x952506ec10215c1fULL, 0x20a045fea510b02aULL, 0xeeb11beaf4823361ULL, 0xe4926e2d6669a035ULL, 0x6f203147025d1129ULL, 0x0e128b5d938cfb3fULL, 0x2a1fee40d90aab31ULL, 0x3f2398d747b36224ULL, 0xa87fea27a539e9a5ULL}, -212, false},
    {{0xb55b1c645bbecab3ULL, 0x0390e18dd2e30f0bULL, 0x484db2c791d9d77aULL, 0x30eacfefed54ddebULL, 0xee49e1c12e611caaULL, 0xf2f3a45f9009f3c9ULL, 0x4ed775fc49f27952ULL, 0xe26ca6063461fffaULL, 0xac7cb3f6d05ddbdeULL, 0xddd0467c64bce4a0ULL}, -425, false},
    {{0x231bb409bd2f7b29ULL, 0x4e21885de07dff83ULL, 0x46e7e44227c7792aULL, 0x996c8440ac86a8a5ULL, 0x55f3dff45e1bdf17ULL, 0x7a730e52e6e74360ULL, 0x9b03537708b1648fULL, 0xa23e2ed27766e8ccULL, 0xfa911155fefb5308ULL, 0xc0314325637a1939ULL}, -850, false},
    {{0x0e42132539a47d37ULL, 0x0c1ec3eb3e8e0a80ULL, 0xe83184600e906d64ULL, 0x47d7c1375d35bafbULL, 0xe0e47572dfadea99ULL, 0xfefde89b01e51068ULL, 0xd4c94a9da0693e0cULL, 0xe7317d62209b6a93ULL, 0x7132d332e3f204d4ULL, 0x9049ee32db23d21cULL}, -1700, false},
    {{0x790c0220e8f0ea8aULL, 0xf904a16e256d8390ULL, 0x64822d873d4584f7ULL, 0x791d963cf9e43fbcULL, 0x62702807d10d8cfaULL, 0x5191a70f9e339aa9ULL, 0xc0eaff3755a2ddcdULL, 0xf53e94d1b2357c32ULL, 0x87a601586bd3f698ULL, 0xa2a682a5da57c0bdULL}, -3401, false},
    {{0x3b2d324c69a75d44ULL, 0xf05788d4fd98d935ULL, 0x9c8c0d9077ecce4dULL, 0x2cba0316ecf72da5ULL, 0x0583c8fe05b57dc3ULL, 0xddddc0dfbb0d6f2cULL, 0x71aad59046c74249ULL, 0x8263ca5cbc774bd9ULL, 0x492512d4f2ead2cbULL, 0xceae534f34362de4ULL}, -6803, false},
    {{0xbc5f7fd87ac90addULL, 0x9a57c17fb08da860ULL, 0xf22c3f4705668d3eULL, 0xb1e18621d364461aULL, 0x9834265791e1cf28ULL, 0x04e663ac16d51215ULL, 0x5e2d7403972f6f2bULL, 0x20305d0244e091baULL, 0x2de38123a1c3cffcULL, 0xa6dd04c8d2ce9fdeULL}, -13606, false},
    {{0xeddff5c3600498dbULL, 0xee8cf7290ce77a0cULL, 0xfd7b1c7700eddd40ULL, 0xdc43411943b307d5ULL, 0x4628bee7c8b0d71aULL, 0x354824302cb9572cULL, 0x6e7ad89a55416d56ULL, 0xeef183849aee88f7ULL, 0x5d1d4fd85b05f4c2ULL, 0xd986c20b686da869ULL}, -27213, false},
    {{0x02e314479a9d1b52ULL, 0x0703e028bb4d7845ULL, 0xbb9e5f8ec9886ef0ULL, 0xffe9c27e143dc2a9ULL, 0x1876005af6efa18bULL, 0x1a29f86c2138b9fdULL, 0xed3491e867b318b7ULL, 0x538a30f4bfe56662ULL, 0x456e9e094283bb25ULL, 0xb8d5bbe70e108517ULL}, -54426, false},
    {{0x3a1ebe90abcd9538ULL, 0x832cf07567d339d4ULL, 0x6ad0b829e2c1238eULL, 0xb64206fe2d649b78ULL, 0x197a57c855637174ULL, 0x74a104cf5e82cd5bULL, 0xd31f7cb6ffc3e1d3ULL, 0xd2b17e716f5893a0ULL, 0x718e8c4ea73abf7cULL, 0x8573f08e5ca085e5ULL}, -108852, false},
    {{0x67c01003531aa40aULL, 0xc2063b0ebd412f05ULL, 0x4b96bed6302e70b4ULL, 0x5d8179ee450f3086ULL, 0x1509a10228680295ULL, 0xcaac64f8d86be15aULL, 0x0947fbefe1b7e2e9ULL, 0x99f6b65165d787bfULL, 0x2591506b30320e73ULL, 0x8b2358ebdc628061ULL}, -217705, false},
    {{0x663d0c8fbb3343afULL, 0x93d7eb61a9bdf612ULL, 0x19fba1dfefcc545cULL, 0x3219388138d6228fULL, 0x2090f8357dc75bc3ULL, 0x6c03ed24bfa41e54ULL, 0xfec838f9b5d01eacULL, 0xfb30d3b4168e9301ULL, 0x586003998e195e6dULL, 0x973ecee321687655ULL}, -435411, false},
    {{0x68cf27fc33dff257ULL, 0xf54bbb4f65fe5cedULL, 0x6c81d64a73ddb6d3ULL, 0x6c131d936cdca200ULL, 0x3d261d335adec36eULL, 0xbdc54d6b86351fd6ULL, 0xee9191606531f7d5ULL, 0x4b17aa38482448caULL, 0xc34ec2f101cf3b1eULL, 0xb2b64ef19d3f7af4ULL}, -870823, false},
    {{0x3c84d0cf7c85e4a5ULL, 0xf7a0053213a0fe96ULL, 0x33863168eabec522ULL, 0x78b4d5bcb998065fULL, 0x49060d93847ca8b3ULL, 0x1bcd350a0533757bULL, 0xa6559d3232f33a4dULL, 0xc6f9d80bb630b0f5ULL, 0xa9519efc0abb2f92ULL, 0xf9840f38ad1ffa36ULL}, -1741647, false},
    {{0xe402e85ad8bca996ULL, 0xb00bd9b2571b5616ULL, 0x108ee75133467f7eULL, 0x890d9ff6b5e4a9aeULL, 0xbdbc5d0932326ed8ULL, 0x2cabe219b421307dULL, 0xecac054fb6919961ULL, 0xa8630850b3e120a3ULL, 0x50237f6053c66c1fULL, 0xf33229bbf4226e8eULL}, -3483294, false},
    {{0x7fd0f0e55d91c7ccULL, 0xd9d3095330f00e5fULL, 0xebcbfbf06736315dULL, 0x0aef8cad038138f9ULL, 0x94c965ac8eaae3c7ULL, 0x2069391c2fe8b64dULL, 0xf9716db3aa167f96ULL, 0x3fc4acdcfcdff49bULL, 0xf64372a3e9a3ec8fULL, 0xe708450f25b27986ULL}, -6966588, false},
    {{0x8d146fe938295d74ULL, 0x2914f37a66b30f0fULL, 0x4f5bbfe970ab06acULL, 0xa3b527dcef21ef55ULL, 0xcba67b06db7ef117ULL, 0x6ae3227f422decc1ULL, 0x8fef4a4e92797fc0ULL, 0x581ed04f436faed8ULL, 0xced72f3a6e270b32ULL, 0xd07fece5b99b9db0ULL}, -13933176, false},
    {{0x1bc85226fc602726ULL, 0x34ff8aae8356271eULL, 0xde59e2473c6bafb8ULL, 0x2883cc92bd99caa6ULL, 0x65a9adc4b5997bc7ULL, 0x031d84abe93601e0ULL, 0xfdd93864ed0ff5cdULL, 0x9c87cd6a054df827ULL, 0x47434a707b36c936ULL, 0xa9d020e234c36502ULL}, -27866352, false},
    {{0xd2d5431607aaea0dULL, 0x0fcff2f5545df32bULL, 0x0f454f47d6872623ULL, 0xa3d8719a90c8a1c0ULL, 0x3fadf2ec1033edb3ULL, 0xdf524c73fba6c61fULL, 0xb56952aa2eabca3dULL, 0x6af9b938d7657503ULL, 0x65d30b482a519e33ULL, 0xe148e9403af21be6ULL}, -55732705, false},
    {{0x702d8fe779842f4bULL, 0x712f25a8dcf7eb74ULL, 0x00e40cbe77a6be66ULL, 0x14ea5d3c3dbdc811ULL, 0x7648075c735dae1aULL, 0xc4da26d7bad66e8fULL, 0xc33c22e59a8e6eefULL, 0xc57687f85d2f8ba3ULL, 0xee0032b56fd0d410ULL, 0xc6413ec6f044b8a4ULL}, -111465410, false},
    {{0xcd9fd8a25da88352ULL, 0x001ad7a0b468f2f6ULL, 0x649886e7d08769daULL, 0xde9a1f300ed6f194ULL, 0x4f520c84dffd7b99ULL, 0xb2d4fdbe908e8223ULL, 0xc678f5942a77f1bbULL, 0xf82ce6290efe214eULL, 0xb927999a85047278ULL, 0x9988fdbcac15477eULL}, -222930820, false},
    {{0x4bfe38b647399d42ULL, 0xce7283d01eba21dcULL, 0xc77951d7c264bd06ULL, 0xac85e875571eec71ULL, 0x68a675b3992e358fULL, 0x858c4560b65cbccbULL, 0xb33ba591b74fb61fULL, 0xf0531f32363d806eULL, 0x64684b3a6d019783ULL, 0xb82a1134334d7a81ULL}, -445861641, false},
    {{0xf577e6082ce8b3d2ULL, 0x0da0c57da9f3add7ULL, 0xad630cd80a4e4b46ULL, 0xf259704da4f2a0dcULL, 0xd31ae12af1e85499ULL, 0x9ea89e16c3d386c3ULL, 0x5e34625e3e6b214fULL, 0x284cc701083cc9bcULL, 0x5ed1c885cab1ea5aULL, 0x847c7fa4b0082efbULL}, -891723282, false},
    {{0xbf4fdd91a421bd69ULL, 0x52b47e5daee27d6eULL, 0x8b1e089876b66749ULL, 0x20eac8cee2bc7227ULL, 0x829f942dc107a869ULL, 0x79115b52ecfcbf14ULL, 0x3ef259a0f94c0325ULL, 0x61fe85a5efaf4abcULL, 0xbee21a0cee2e5c96ULL, 0x8921405b796f91f5ULL}, -1783446565, false},
    {{0xf6036fd0b4cc96fbULL, 0x4bdeb19623c6c565ULL, 0xcd64b26dd8da01fdULL, 0xfd4f42f813aeb705ULL, 0xeb543cce64a77a01ULL, 0x0c275267917cc954ULL, 0x855903ab3fc0affaULL, 0x67c7f67619951275ULL, 0xff2105db099b2c56ULL, 0x92e936671f792cc7ULL}, -3566893131LL, false},
    {{0xab525d2a433f322eULL, 0x0c6a7c72e89d6a85ULL, 0x51d205f4fd67b80eULL, 0x6c3841d7f5525f5cULL, 0x3524df672bc8485eULL, 0xb1f33faf5b08e4d5ULL, 0xb7a2c4e58fc650a9ULL, 0x1075fb3a682ba22bULL, 0x32aa1f1f0ecc43daULL, 0xa89dad03665a58f2ULL}, -7133786263LL, false},
    {{0xeca78ef2e0b2a7e6ULL, 0xe1375443ca985086ULL, 0x2195910cdcf6de31ULL, 0xb925105fd90d90f6ULL, 0x3b58c37dc05d945dULL, 0xbc2308718fdaefe5ULL, 0xf7062a90048ccb3cULL, 0x8c833f34098b48d8ULL, 0x4da5f4db6e47196eULL, 0xde1ea86442df6fe1ULL}, -14267572527LL, false},
    {{0x21a2b3fc0f19a96bULL, 0x5df8ea6ba42d4165ULL, 0x96974dffb00a4de1ULL, 0xbcc944c49c6cb3e0ULL, 0xbfb35405c670202bULL, 0x070f3af0370cd13dULL, 0x137872c2ae283528ULL, 0x654c446177b87ad8ULL, 0x8e591e34b92c75f2ULL, 0xc0b92fb9ca3ef172ULL}, -28535145054LL, false},
    {{0x3b29c5b51ec483e1ULL, 0xd7e7eb868acf2a66ULL, 0xde8a001146f1d226ULL, 0x72b80cb7ba543634ULL, 0x925601f7396f71a2ULL, 0x0b744646045366b6ULL, 0x46a04c68837c2915ULL, 0xbd034c243e61b536ULL, 0xd87fd675d3b5d17cULL, 0x91164d8cb2ca783dULL}, -57070290108LL, false},
    {{0x9eb48f8ea7add6e0ULL, 0xde3e1a29a6883982ULL, 0xf38344829a3d4a7fULL, 0x3e9fbbfe89e1dd12ULL, 0x49869208a755d21bULL, 0xf2c1c347acbec895ULL, 0xc8b3084cfee7ccaaULL, 0x8fbbf3272dc06e21ULL, 0x2111dc48081e8d5aULL, 0xa4748b959c6c0fc9ULL}, -114140580217LL, false},
    {{0x898ad2a1db50d154ULL, 0x60bd5e26e7c40217ULL, 0x2984cd47aebab54aULL, 0xa4a9478109ce988fULL, 0xd2f443e33d5e03d2ULL, 0x3491ff4d9e8e8938ULL, 0x5294ab7c2dc3a973ULL, 0xe834030f0496bafaULL, 0x9e4f0aa0855401caULL, 0xd34b0fccf8380ae9ULL}, -228281160435LL, false},
    {{0x2aa5cfa832e1b08bULL, 0x003d7eec0d272b34ULL, 0xfb06f10dfa2cabdeULL, 0xaffb37917883060dULL, 0xbb7833759f0d69b9ULL, 0xcfaca78805591d9fULL, 0x6bc39569e65ed391ULL, 0x40eb1279996e3051ULL, 0x9b1e741fd073d65dULL, 0xae64d20e243f7c06ULL}, -456562320870LL, false},
    {{0x11d63cb4224816e2ULL, 0x61055aa9c35d337cULL, 0x1530a74d87c58be7ULL, 0x72351b688f1ff2cdULL, 0x2db7e35e30c8f253ULL, 0xfe991a729fa36c47ULL, 0xafbdaed44709288cULL, 0xa75414e456cb3514ULL, 0x0729cefa12110eecULL, 0xed9a6a80015ba4e4ULL}, -913124641741LL, false},
    {{0x24e893a982cb380cULL, 0x3d28649f72f0fa10ULL, 0xaf72f8155c3b9514ULL, 0xbbb15131f7622bf6ULL, 0xb687848a4e92beb0ULL, 0x32e31c57996e2762ULL, 0x209089c6a5008244ULL, 0xc1bf460b004c347cULL, 0xd7cf99963fe7c2d1ULL, 0xdc87465550d392b1ULL}, -1826249283482LL, false},
};

struct SciFloat {
    uint64_t mant[10]{};
    int64_t exp2 = 0;
    int w = 0;

    void inc_ulp() noexcept {
        uint64_t carry = 1ULL;
        for (int i = 0; i < w && carry != 0ULL; ++i) {
            __uint128_t s = static_cast<__uint128_t>(mant[i]) + carry;
            mant[i] = static_cast<uint64_t>(s);
            carry = static_cast<uint64_t>(s >> 64);
        }
        if (carry != 0ULL) {
            for (int i = 0; i + 1 < w; ++i) {
                mant[i] = (mant[i] >> 1U) | (mant[i + 1] << 63U);
            }
            mant[w - 1] = (mant[w - 1] >> 1U) | (1ULL << 63U);
            ++exp2;
        }
    }
};

[[nodiscard]] inline SciFloat sci_float_one(int w) noexcept {
    SciFloat r{};
    r.w = w;
    r.mant[w - 1] = 1ULL << 63U;
    r.exp2 = 1;
    return r;
}

[[nodiscard]] inline SciFloat sci_float_from_table(const Pow10Entry* tbl, size_t j, int w,
                                                   bool round_up) noexcept {
    const Pow10Entry& e = tbl[j];
    SciFloat r{};
    r.w = w;
    r.exp2 = e.exp2;
    int offset = 10 - w;
    for (int i = 0; i < w; ++i) {
        r.mant[i] = e.mant[offset + i];
    }
    if (round_up) {
        bool truncated = !e.exact;
        for (int i = 0; i < offset && !truncated; ++i) {
            if (e.mant[i] != 0ULL) {
                truncated = true;
            }
        }
        if (truncated) {
            r.inc_ulp();
        }
    }
    return r;
}

[[nodiscard]] inline int sci_float_cmp(const SciFloat& a, const SciFloat& b) noexcept {
    if (a.exp2 != b.exp2) {
        return (a.exp2 < b.exp2) ? -1 : 1;
    }
    for (int i = a.w - 1; i >= 0; --i) {
        if (a.mant[i] != b.mant[i]) {
            return (a.mant[i] < b.mant[i]) ? -1 : 1;
        }
    }
    return 0;
}

[[nodiscard]] inline SciFloat sci_float_mul(const SciFloat& a, const SciFloat& b,
                                            bool round_up) noexcept {
    int w = a.w;
    uint64_t prod[20]{};
    for (int i = 0; i < w; ++i) {
        uint64_t carry = 0ULL;
        for (int j = 0; j < w; ++j) {
            __uint128_t p = static_cast<__uint128_t>(a.mant[i]) * static_cast<__uint128_t>(b.mant[j]) +
                            static_cast<__uint128_t>(prod[i + j]) + static_cast<__uint128_t>(carry);
            prod[i + j] = static_cast<uint64_t>(p);
            carry = static_cast<uint64_t>(p >> 64);
        }
        prod[i + w] += carry;
    }
    bool top_bit = (prod[2 * w - 1] >> 63U) != 0ULL;
    SciFloat res{};
    res.w = w;
    bool discarded = false;
    if (top_bit) {
        res.exp2 = a.exp2 + b.exp2;
        for (int i = 0; i < w; ++i) {
            if (prod[i] != 0ULL) {
                discarded = true;
            }
            res.mant[i] = prod[w + i];
        }
    } else {
        res.exp2 = a.exp2 + b.exp2 - 1;
        for (int i = 0; i < w - 1; ++i) {
            if (prod[i] != 0ULL) {
                discarded = true;
            }
        }
        if ((prod[w - 1] & ((1ULL << 63U) - 1ULL)) != 0ULL) {
            discarded = true;
        }
        for (int i = 0; i < w; ++i) {
            res.mant[i] = (prod[w + i] << 1U) | (prod[w + i - 1] >> 63U);
        }
    }
    if (round_up && discarded) {
        res.inc_ulp();
    }
    return res;
}

[[nodiscard]] inline SciFloat sci_float_mul_small(const SciFloat& f, uint64_t m,
                                                  bool round_up) noexcept {
    SciFloat mf{};
    mf.w = f.w;
    int bl = 64 - __builtin_clzll(m);
    mf.mant[f.w - 1] = m << static_cast<unsigned int>(64 - bl);
    mf.exp2 = static_cast<int64_t>(bl);
    return sci_float_mul(f, mf, round_up);
}

[[nodiscard]] inline std::pair<SciFloat, SciFloat> pow10_interval(const Pow10Entry* tbl,
                                                                  uint64_t exp10, int w) noexcept {
    SciFloat lo = sci_float_one(w);
    SciFloat hi = sci_float_one(w);
    for (size_t j = 0ULL; j < 40ULL && exp10 > 0ULL; ++j) {
        if (((exp10 >> j) & 1ULL) != 0ULL) {
            lo = sci_float_mul(lo, sci_float_from_table(tbl, j, w, false), false);
            hi = sci_float_mul(hi, sci_float_from_table(tbl, j, w, true), true);
        }
    }
    return {lo, hi};
}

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
