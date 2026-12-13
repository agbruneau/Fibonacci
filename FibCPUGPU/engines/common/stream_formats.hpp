#pragma once

#include "digest_3hash.hpp"
#include "fibc_io.hpp"
#include "pow10_inv_tbl.hpp"
#include "sha256_cpuid.hpp"

#include <array>
#include <cstdint>
#include <cstring>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// Streaming Binary Encoders with Incremental Pre-Padding SHA-256 Footer
// ("FIBS" v1 for sci-bin, "FIBM" v1 for mod) matching internal/fibc/{fibs,fibm}.go.
// Strictly Little-Endian without __attribute__((packed)).
// -----------------------------------------------------------------------------

inline constexpr uint16_t kFibsVersion = 1U;
inline constexpr size_t kFibsHeaderSize = 32ULL;
inline constexpr uint8_t kFibsBlockTerms = 64U;
inline constexpr uint8_t kFibsFlagU128 = 0x01U;
inline constexpr uint8_t kFibsFlagSHA256Footer = 0x02U;
inline constexpr uint8_t kFibsFlagDeltaBlocks = 0x04U;

inline constexpr uint16_t kFibmVersion = 1U;
inline constexpr size_t kFibmHeaderSize = 32ULL;

inline void encode_fibs_header(uint8_t dst[kFibsHeaderSize], uint8_t precision, uint64_t start,
                               uint64_t end, uint64_t start_exp10) noexcept {
    dst[0] = 'F';
    dst[1] = 'I';
    dst[2] = 'B';
    dst[3] = 'S';
    dst[4] = static_cast<uint8_t>(kFibsVersion & 0xffU);
    dst[5] = static_cast<uint8_t>((kFibsVersion >> 8U) & 0xffU);
    dst[6] = precision;
    uint8_t flags = static_cast<uint8_t>(kFibsFlagSHA256Footer | kFibsFlagDeltaBlocks);
    if (precision >= 19U) {
        flags = static_cast<uint8_t>(flags | kFibsFlagU128);
    }
    dst[7] = flags;
    for (int i = 0; i < 8; ++i) {
        dst[8 + i] = static_cast<uint8_t>((start >> (i * 8)) & 0xffU);
        dst[16 + i] = static_cast<uint8_t>((end >> (i * 8)) & 0xffU);
    }
    dst[24] = (precision >= 19U) ? 16U : 8U;
    dst[25] = kFibsBlockTerms;
    for (int i = 0; i < 6; ++i) {
        dst[26 + i] = static_cast<uint8_t>((start_exp10 >> (i * 8)) & 0xffU);
    }
}

inline void encode_fibm_header(uint8_t dst[kFibmHeaderSize], const ModulusSpec& spec,
                               uint64_t start, uint64_t end) noexcept {
    dst[0] = 'F';
    dst[1] = 'I';
    dst[2] = 'B';
    dst[3] = 'M';
    dst[4] = static_cast<uint8_t>(kFibmVersion & 0xffU);
    dst[5] = static_cast<uint8_t>((kFibmVersion >> 8U) & 0xffU);
    dst[6] = spec.word_bytes;
    dst[7] = static_cast<uint8_t>(spec.kind);
    for (int i = 0; i < 8; ++i) {
        dst[8 + i] = static_cast<uint8_t>((start >> (i * 8)) & 0xffU);
        dst[16 + i] = static_cast<uint8_t>((end >> (i * 8)) & 0xffU);
        dst[24 + i] = static_cast<uint8_t>((spec.value >> (i * 8)) & 0xffU);
    }
}

// Buffered FIBS-v1 block serializer accumulating SHA-256 strictly over pre-padding payload.
template <typename SinkFn>
class FibsStreamWriter {
public:
    FibsStreamWriter(uint8_t precision, uint64_t start, uint64_t end, SinkFn& sink)
        : precision_(precision),
          mant_bytes_((precision >= 19U) ? 16ULL : 8ULL),
          start_(start),
          end_(end),
          sink_(sink) {
        mant_buf_.resize(static_cast<size_t>(kFibsBlockTerms) * mant_bytes_);
    }

    [[nodiscard]] bool push_term(detail::SciU128 q, uint64_t e_out) noexcept {
        if (!header_written_) {
            uint8_t hdr[kFibsHeaderSize];
            encode_fibs_header(hdr, precision_, start_, end_, e_out);
            sha_.update(hdr, sizeof(hdr));
            if (!sink_(hdr, sizeof(hdr))) {
                return false;
            }
            header_written_ = true;
            prev_e_out_ = e_out;
        } else {
            uint64_t delta = e_out - prev_e_out_;
            if (delta != 0ULL) {
                block_mask_ |= (1ULL << block_pos_);
            }
            prev_e_out_ = e_out;
        }

        uint8_t* dst = mant_buf_.data() + block_pos_ * mant_bytes_;
        for (int i = 0; i < 8; ++i) {
            dst[i] = static_cast<uint8_t>((q.lo >> (i * 8)) & 0xffU);
        }
        if (mant_bytes_ == 16ULL) {
            for (int i = 0; i < 8; ++i) {
                dst[8 + i] = static_cast<uint8_t>((q.hi >> (i * 8)) & 0xffU);
            }
        }
        ++block_pos_;
        if (block_pos_ == kFibsBlockTerms) {
            return flush_block();
        }
        return true;
    }

    [[nodiscard]] bool finish(std::string& out_sha256_hex) noexcept {
        if (!header_written_) {
            return false;
        }
        if (block_pos_ > 0ULL && !flush_block()) {
            return false;
        }
        std::array<uint8_t, 32> digest = sha_.final();
        if (!sink_(digest.data(), digest.size())) {
            return false;
        }
        auto hex = Sha256::to_hex(digest);
        out_sha256_hex.assign(hex.data(), 64ULL);
        return true;
    }

private:
    [[nodiscard]] bool flush_block() noexcept {
        uint8_t mask_le[8];
        for (int i = 0; i < 8; ++i) {
            mask_le[i] = static_cast<uint8_t>((block_mask_ >> (i * 8)) & 0xffU);
        }
        size_t payload_bytes = block_pos_ * mant_bytes_;
        sha_.update(mask_le, 8ULL);
        sha_.update(mant_buf_.data(), payload_bytes);
        if (!sink_(mask_le, 8ULL) || !sink_(mant_buf_.data(), payload_bytes)) {
            return false;
        }
        block_mask_ = 0ULL;
        block_pos_ = 0ULL;
        return true;
    }

    uint8_t precision_;
    size_t mant_bytes_;
    uint64_t start_;
    uint64_t end_;
    SinkFn& sink_;
    Sha256 sha_;
    std::vector<uint8_t> mant_buf_;
    uint64_t prev_e_out_ = 0ULL;
    uint64_t block_mask_ = 0ULL;
    size_t block_pos_ = 0ULL;
    bool header_written_ = false;
};

// Buffered FIBM-v1 serializer accumulating SHA-256 strictly over pre-padding payload.
template <typename SinkFn>
class FibmStreamWriter {
public:
    FibmStreamWriter(const ModulusSpec& spec, uint64_t start, uint64_t end, SinkFn& sink)
        : spec_(spec), start_(start), end_(end), sink_(sink) {
        buf_.resize(65536ULL);
    }

    [[nodiscard]] bool begin() noexcept {
        uint8_t hdr[kFibmHeaderSize];
        encode_fibm_header(hdr, spec_, start_, end_);
        sha_.update(hdr, sizeof(hdr));
        return sink_(hdr, sizeof(hdr));
    }

    [[nodiscard]] bool push_residue(uint64_t val) noexcept {
        if (buf_pos_ + spec_.word_bytes > buf_.size()) {
            if (!flush_buf()) {
                return false;
            }
        }
        for (uint8_t i = 0U; i < spec_.word_bytes; ++i) {
            buf_[buf_pos_++] = static_cast<uint8_t>((val >> (i * 8U)) & 0xffU);
        }
        return true;
    }

    [[nodiscard]] bool push_raw_bytes(const void* data, size_t nbytes) noexcept {
        if (nbytes == 0ULL) {
            return true;
        }
        if (!flush_buf()) {
            return false;
        }
        sha_.update(data, nbytes);
        return sink_(static_cast<const uint8_t*>(data), nbytes);
    }

    [[nodiscard]] bool finish(std::string& out_sha256_hex) noexcept {
        if (!flush_buf()) {
            return false;
        }
        std::array<uint8_t, 32> digest = sha_.final();
        if (!sink_(digest.data(), digest.size())) {
            return false;
        }
        auto hex = Sha256::to_hex(digest);
        out_sha256_hex.assign(hex.data(), 64ULL);
        return true;
    }

private:
    [[nodiscard]] bool flush_buf() noexcept {
        if (buf_pos_ == 0ULL) {
            return true;
        }
        sha_.update(buf_.data(), buf_pos_);
        bool ok = sink_(buf_.data(), buf_pos_);
        buf_pos_ = 0ULL;
        return ok;
    }

    ModulusSpec spec_;
    uint64_t start_;
    uint64_t end_;
    SinkFn& sink_;
    Sha256 sha_;
    std::vector<uint8_t> buf_;
    size_t buf_pos_ = 0ULL;
};

} // namespace fib::common
