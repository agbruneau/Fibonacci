#pragma once

#include <algorithm>
#include <array>
#include <atomic>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

#if defined(__x86_64__) && (defined(__GNUC__) || defined(__clang__)) && !defined(__CUDACC__)
#include <immintrin.h>
#define TITAN_HAS_X86_SHANI_TARGET 1
#define TITAN_HAS_ARM_SHA2_TARGET 0
#elif defined(__aarch64__) && (defined(__GNUC__) || defined(__clang__)) && !defined(__CUDACC__)
#include <arm_neon.h>
#ifdef __linux__
#include <asm/hwcap.h>
#include <sys/auxv.h>
#endif
#define TITAN_HAS_X86_SHANI_TARGET 0
#define TITAN_HAS_ARM_SHA2_TARGET 1
#else
#define TITAN_HAS_X86_SHANI_TARGET 0
#define TITAN_HAS_ARM_SHA2_TARGET 0
#endif

#include "primes_3p64.hpp"

namespace titan::common {

inline constexpr u64 MAX_BITLEN = 1ULL << 61U;
inline constexpr int MIN_SCI_PRECISION = 1;
inline constexpr int MAX_SCI_PRECISION = 34;
inline constexpr int DEFAULT_SCI_PRECISION = 7;

inline constexpr u64 MIN_MERKLE_CHUNK_BYTES = 1ULL << 20U;      // 1 MiB
inline constexpr u64 DEFAULT_MERKLE_CHUNK_BYTES = 16ULL << 20U;  // 16 MiB
inline constexpr u64 MAX_MERKLE_CHUNK_BYTES = 64ULL << 20U;      // 64 MiB

// Streaming FIPS 180-4 SHA-256 with isolated compress_blocks hook for M2 SHA-NI dispatch.
class Sha256 {
public:
    Sha256() noexcept { reset(); }

    void reset() noexcept {
        state_ = {0x6a09e667U, 0xbb67ae85U, 0x3c6ef372U, 0xa54ff53aU,
                  0x510e527fU, 0x9b05688cU, 0x1f83d9abU, 0x5be0cd19U};
        buf_len_ = 0;
        total_bytes_ = 0ULL;
    }

    void update(const uint8_t* data, size_t len) noexcept {
        if (len == 0 || data == nullptr) {
            return;
        }
        total_bytes_ += static_cast<u64>(len);

        if (len < 64) {
            const size_t take = std::min(len, size_t{64} - buf_len_);
            std::memcpy(buf_.data() + buf_len_, data, take);
            buf_len_ += take;
            if (buf_len_ == 64) {
                compress_blocks(state_.data(), buf_.data(), 1);
                buf_len_ = 0;
                const size_t rem = len - take;
                if (rem > 0) {
                    std::memcpy(buf_.data(), data + take, rem);
                    buf_len_ = rem;
                }
            }
            return;
        }

        if (buf_len_ > 0) {
            const size_t take = size_t{64} - buf_len_;
            std::memcpy(buf_.data() + buf_len_, data, take);
            compress_blocks(state_.data(), buf_.data(), 1);
            buf_len_ = 0;
            data += take;
            len -= take;
        }

        if (len >= 64) {
            const size_t full_blocks = len / 64;
            compress_blocks(state_.data(), data, full_blocks);
            const size_t consumed = full_blocks * 64;
            data += consumed;
            len -= consumed;
        }

        if (len > 0) {
            std::memcpy(buf_.data(), data, len);
            buf_len_ = len;
        }
    }

    void update(std::string_view sv) noexcept {
        update(reinterpret_cast<const uint8_t*>(sv.data()), sv.size());
    }

    void update_u32_le(uint32_t v) noexcept {
        const uint8_t bytes[4] = {
            static_cast<uint8_t>(v & 0xffU),
            static_cast<uint8_t>((v >> 8U) & 0xffU),
            static_cast<uint8_t>((v >> 16U) & 0xffU),
            static_cast<uint8_t>((v >> 24U) & 0xffU),
        };
        update(bytes, 4);
    }

    void update_u64_le(u64 v) noexcept {
        const uint8_t bytes[8] = {
            static_cast<uint8_t>(v & 0xffULL),
            static_cast<uint8_t>((v >> 8U) & 0xffULL),
            static_cast<uint8_t>((v >> 16U) & 0xffULL),
            static_cast<uint8_t>((v >> 24U) & 0xffULL),
            static_cast<uint8_t>((v >> 32U) & 0xffULL),
            static_cast<uint8_t>((v >> 40U) & 0xffULL),
            static_cast<uint8_t>((v >> 48U) & 0xffULL),
            static_cast<uint8_t>((v >> 56U) & 0xffULL),
        };
        update(bytes, 8);
    }

    [[nodiscard]] std::array<uint8_t, 32> finalize() noexcept {
        uint32_t st[8];
        std::memcpy(st, state_.data(), sizeof(st));
        uint8_t pad[128];
        std::memset(pad, 0, sizeof(pad));
        if (buf_len_ > 0) {
            std::memcpy(pad, buf_.data(), buf_len_);
        }
        pad[buf_len_] = 0x80U;
        const size_t blocks = (buf_len_ < 56) ? 1 : 2;
        const size_t len_off = blocks * 64 - 8;
        const u64 bit_len = total_bytes_ * 8ULL;
        for (int i = 0; i < 8; ++i) {
            pad[len_off + static_cast<size_t>(i)] =
                static_cast<uint8_t>((bit_len >> static_cast<u32>(56 - i * 8)) & 0xffULL);
        }
        compress_blocks(st, pad, blocks);

        std::array<uint8_t, 32> digest{};
        for (size_t i = 0; i < 8; ++i) {
            digest[i * 4 + 0] = static_cast<uint8_t>((st[i] >> 24U) & 0xffU);
            digest[i * 4 + 1] = static_cast<uint8_t>((st[i] >> 16U) & 0xffU);
            digest[i * 4 + 2] = static_cast<uint8_t>((st[i] >> 8U) & 0xffU);
            digest[i * 4 + 3] = static_cast<uint8_t>(st[i] & 0xffU);
        }
        return digest;
    }

    [[nodiscard]] static std::string to_hex(const std::array<uint8_t, 32>& d) {
        static constexpr char HEX[] = "0123456789abcdef";
        std::string out(64, '0');
        for (size_t i = 0; i < 32; ++i) {
            out[i * 2 + 0] = HEX[(d[i] >> 4U) & 0x0fU];
            out[i * 2 + 1] = HEX[d[i] & 0x0fU];
        }
        return out;
    }

    [[nodiscard]] static bool shani_supported() noexcept {
#if TITAN_HAS_X86_SHANI_TARGET
        static const bool supported = (__builtin_cpu_supports("sha") != 0) &&
                                      (__builtin_cpu_supports("ssse3") != 0) &&
                                      (__builtin_cpu_supports("sse4.1") != 0);
        return supported;
#elif TITAN_HAS_ARM_SHA2_TARGET && defined(__linux__)
        static const bool supported = []() noexcept -> bool {
#ifdef HWCAP_SHA2
            return (::getauxval(AT_HWCAP) & HWCAP_SHA2) != 0UL;
#else
            return false;
#endif
        }();
        return supported;
#else
        return false;
#endif
    }

    static void set_force_scalar_for_test(bool force) noexcept {
        force_scalar_flag().store(force, std::memory_order_relaxed);
    }

    // Runtime-dispatched block compression (x86 SHA-NI / ARMv8.2 SHA2 + bit-exact scalar fallback, E-24).
    static void compress_blocks(uint32_t state[8],
                                const uint8_t* blocks,
                                size_t num_blocks) noexcept {
#if TITAN_HAS_X86_SHANI_TARGET
        if (shani_supported() && !force_scalar_flag().load(std::memory_order_relaxed)) {
            compress_blocks_shani(state, blocks, num_blocks);
            return;
        }
#elif TITAN_HAS_ARM_SHA2_TARGET
        if (shani_supported() && !force_scalar_flag().load(std::memory_order_relaxed)) {
            compress_blocks_arm_sha2(state, blocks, num_blocks);
            return;
        }
#endif
        compress_blocks_scalar(state, blocks, num_blocks);
    }

#if TITAN_HAS_X86_SHANI_TARGET
    [[gnu::target("sha,ssse3,sse4.1")]] static void compress_blocks_shani(
        uint32_t state[8],
        const uint8_t* data,
        size_t num_blocks) noexcept {
        if (num_blocks == 0U) {
            return;
        }
        const __m128i shuf_mask =
            _mm_set_epi64x(0x0c0d0e0f08090a0bLL, 0x0405060700010203LL);

        __m128i tmp = _mm_loadu_si128(reinterpret_cast<const __m128i*>(state));
        __m128i state1 = _mm_loadu_si128(reinterpret_cast<const __m128i*>(state + 4));
        tmp = _mm_shuffle_epi32(tmp, 0xB1);
        state1 = _mm_shuffle_epi32(state1, 0x1B);
        __m128i state0 = _mm_alignr_epi8(tmp, state1, 8);
        state1 = _mm_blend_epi16(state1, tmp, 0xF0);

        auto k4 = [](uint32_t k0, uint32_t k1, uint32_t k2, uint32_t k3) noexcept -> __m128i {
            return _mm_set_epi32(static_cast<int>(k3), static_cast<int>(k2),
                                 static_cast<int>(k1), static_cast<int>(k0));
        };

        for (size_t blk = 0; blk < num_blocks; ++blk) {
            const uint8_t* p = data + blk * 64U;
            const __m128i abef_save = state0;
            const __m128i cdgh_save = state1;

            // Rounds 0..3
            __m128i msg0 = _mm_shuffle_epi8(
                _mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 0)), shuf_mask);
            __m128i msg = _mm_add_epi32(msg0, k4(0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

            // Rounds 4..7
            __m128i msg1 = _mm_shuffle_epi8(
                _mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 16)), shuf_mask);
            msg = _mm_add_epi32(msg1, k4(0x3956c25bU, 0x59f111f1U, 0x923f82a4U, 0xab1c5ed5U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg0 = _mm_sha256msg1_epu32(msg0, msg1);

            // Rounds 8..11
            __m128i msg2 = _mm_shuffle_epi8(
                _mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 32)), shuf_mask);
            msg = _mm_add_epi32(msg2, k4(0xd807aa98U, 0x12835b01U, 0x243185beU, 0x550c7dc3U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg1 = _mm_sha256msg1_epu32(msg1, msg2);

            // Rounds 12..15
            __m128i msg3 = _mm_shuffle_epi8(
                _mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 48)), shuf_mask);
            msg = _mm_add_epi32(msg3, k4(0x72be5d74U, 0x80deb1feU, 0x9bdc06a7U, 0xc19bf174U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg3, msg2, 4);
            msg0 = _mm_add_epi32(msg0, tmp);
            msg0 = _mm_sha256msg2_epu32(msg0, msg3);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg2 = _mm_sha256msg1_epu32(msg2, msg3);

            // Rounds 16..19
            msg = _mm_add_epi32(msg0, k4(0xe49b69c1U, 0xefbe4786U, 0x0fc19dc6U, 0x240ca1ccU));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg0, msg3, 4);
            msg1 = _mm_add_epi32(msg1, tmp);
            msg1 = _mm_sha256msg2_epu32(msg1, msg0);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg3 = _mm_sha256msg1_epu32(msg3, msg0);

            // Rounds 20..23
            msg = _mm_add_epi32(msg1, k4(0x2de92c6fU, 0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg1, msg0, 4);
            msg2 = _mm_add_epi32(msg2, tmp);
            msg2 = _mm_sha256msg2_epu32(msg2, msg1);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg0 = _mm_sha256msg1_epu32(msg0, msg1);

            // Rounds 24..27
            msg = _mm_add_epi32(msg2, k4(0x983e5152U, 0xa831c66dU, 0xb00327c8U, 0xbf597fc7U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg2, msg1, 4);
            msg3 = _mm_add_epi32(msg3, tmp);
            msg3 = _mm_sha256msg2_epu32(msg3, msg2);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg1 = _mm_sha256msg1_epu32(msg1, msg2);

            // Rounds 28..31
            msg = _mm_add_epi32(msg3, k4(0xc6e00bf3U, 0xd5a79147U, 0x06ca6351U, 0x14292967U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg3, msg2, 4);
            msg0 = _mm_add_epi32(msg0, tmp);
            msg0 = _mm_sha256msg2_epu32(msg0, msg3);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg2 = _mm_sha256msg1_epu32(msg2, msg3);

            // Rounds 32..35
            msg = _mm_add_epi32(msg0, k4(0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU, 0x53380d13U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg0, msg3, 4);
            msg1 = _mm_add_epi32(msg1, tmp);
            msg1 = _mm_sha256msg2_epu32(msg1, msg0);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg3 = _mm_sha256msg1_epu32(msg3, msg0);

            // Rounds 36..39
            msg = _mm_add_epi32(msg1, k4(0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg1, msg0, 4);
            msg2 = _mm_add_epi32(msg2, tmp);
            msg2 = _mm_sha256msg2_epu32(msg2, msg1);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg0 = _mm_sha256msg1_epu32(msg0, msg1);

            // Rounds 40..43
            msg = _mm_add_epi32(msg2, k4(0xa2bfe8a1U, 0xa81a664bU, 0xc24b8b70U, 0xc76c51a3U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg2, msg1, 4);
            msg3 = _mm_add_epi32(msg3, tmp);
            msg3 = _mm_sha256msg2_epu32(msg3, msg2);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg1 = _mm_sha256msg1_epu32(msg1, msg2);

            // Rounds 44..47
            msg = _mm_add_epi32(msg3, k4(0xd192e819U, 0xd6990624U, 0xf40e3585U, 0x106aa070U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg3, msg2, 4);
            msg0 = _mm_add_epi32(msg0, tmp);
            msg0 = _mm_sha256msg2_epu32(msg0, msg3);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg2 = _mm_sha256msg1_epu32(msg2, msg3);

            // Rounds 48..51
            msg = _mm_add_epi32(msg0, k4(0x19a4c116U, 0x1e376c08U, 0x2748774cU, 0x34b0bcb5U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg0, msg3, 4);
            msg1 = _mm_add_epi32(msg1, tmp);
            msg1 = _mm_sha256msg2_epu32(msg1, msg0);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
            msg3 = _mm_sha256msg1_epu32(msg3, msg0);

            // Rounds 52..55
            msg = _mm_add_epi32(msg1, k4(0x391c0cb3U, 0x4ed8aa4aU, 0x5b9cca4fU, 0x682e6ff3U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg1, msg0, 4);
            msg2 = _mm_add_epi32(msg2, tmp);
            msg2 = _mm_sha256msg2_epu32(msg2, msg1);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

            // Rounds 56..59
            msg = _mm_add_epi32(msg2, k4(0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            tmp = _mm_alignr_epi8(msg2, msg1, 4);
            msg3 = _mm_add_epi32(msg3, tmp);
            msg3 = _mm_sha256msg2_epu32(msg3, msg2);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

            // Rounds 60..63
            msg = _mm_add_epi32(msg3, k4(0x90befffaU, 0xa4506cebU, 0xbef9a3f7U, 0xc67178f2U));
            state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
            msg = _mm_shuffle_epi32(msg, 0x0E);
            state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

            state0 = _mm_add_epi32(state0, abef_save);
            state1 = _mm_add_epi32(state1, cdgh_save);
        }

        tmp = _mm_shuffle_epi32(state0, 0x1B);
        state1 = _mm_shuffle_epi32(state1, 0xB1);
        state0 = _mm_blend_epi16(tmp, state1, 0xF0);
        state1 = _mm_alignr_epi8(state1, tmp, 8);
        _mm_storeu_si128(reinterpret_cast<__m128i*>(state), state0);
        _mm_storeu_si128(reinterpret_cast<__m128i*>(state + 4), state1);
    }
#elif TITAN_HAS_ARM_SHA2_TARGET
    [[gnu::target("+crypto")]] static void compress_blocks_arm_sha2(
        uint32_t state[8],
        const uint8_t* data,
        size_t num_blocks) noexcept {
        if (num_blocks == 0U) {
            return;
        }
        static constexpr uint32_t K[64] = {
            0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U, 0x3956c25bU, 0x59f111f1U,
            0x923f82a4U, 0xab1c5ed5U, 0xd807aa98U, 0x12835b01U, 0x243185beU, 0x550c7dc3U,
            0x72be5d74U, 0x80deb1feU, 0x9bdc06a7U, 0xc19bf174U, 0xe49b69c1U, 0xefbe4786U,
            0x0fc19dc6U, 0x240ca1ccU, 0x2de92c6fU, 0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU,
            0x983e5152U, 0xa831c66dU, 0xb00327c8U, 0xbf597fc7U, 0xc6e00bf3U, 0xd5a79147U,
            0x06ca6351U, 0x14292967U, 0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU, 0x53380d13U,
            0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U, 0xa2bfe8a1U, 0xa81a664bU,
            0xc24b8b70U, 0xc76c51a3U, 0xd192e819U, 0xd6990624U, 0xf40e3585U, 0x106aa070U,
            0x19a4c116U, 0x1e376c08U, 0x2748774cU, 0x34b0bcb5U, 0x391c0cb3U, 0x4ed8aa4aU,
            0x5b9cca4fU, 0x682e6ff3U, 0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U,
            0x90befffaU, 0xa4506cebU, 0xbef9a3f7U, 0xc67178f2U,
        };

        uint32x4_t abcd = vld1q_u32(state);
        uint32x4_t efgh = vld1q_u32(state + 4);

        auto round4 = [&](uint32x4_t msg, int k_off) noexcept {
            const uint32x4_t wk = vaddq_u32(msg, vld1q_u32(K + k_off));
            const uint32x4_t prev_abcd = abcd;
            abcd = vsha256hq_u32(abcd, efgh, wk);
            efgh = vsha256h2q_u32(efgh, prev_abcd, wk);
        };

        for (size_t blk = 0; blk < num_blocks; ++blk) {
            const uint8_t* p = data + blk * 64U;
            const uint32x4_t abcd_save = abcd;
            const uint32x4_t efgh_save = efgh;

            uint32x4_t m0 = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 0)));
            uint32x4_t m1 = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 16)));
            uint32x4_t m2 = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 32)));
            uint32x4_t m3 = vreinterpretq_u32_u8(vrev32q_u8(vld1q_u8(p + 48)));

            round4(m0, 0);
            round4(m1, 4);
            round4(m2, 8);
            round4(m3, 12);

            for (int r = 16; r < 64; r += 16) {
                m0 = vsha256su1q_u32(vsha256su0q_u32(m0, m1), m2, m3);
                round4(m0, r);
                m1 = vsha256su1q_u32(vsha256su0q_u32(m1, m2), m3, m0);
                round4(m1, r + 4);
                m2 = vsha256su1q_u32(vsha256su0q_u32(m2, m3), m0, m1);
                round4(m2, r + 8);
                m3 = vsha256su1q_u32(vsha256su0q_u32(m3, m0), m1, m2);
                round4(m3, r + 12);
            }

            abcd = vaddq_u32(abcd, abcd_save);
            efgh = vaddq_u32(efgh, efgh_save);
        }

        vst1q_u32(state, abcd);
        vst1q_u32(state + 4, efgh);
    }
#endif

    static void compress_blocks_scalar(uint32_t state[8],
                                       const uint8_t* blocks,
                                       size_t num_blocks) noexcept {
        static constexpr uint32_t K[64] = {
            0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U, 0x3956c25bU, 0x59f111f1U,
            0x923f82a4U, 0xab1c5ed5U, 0xd807aa98U, 0x12835b01U, 0x243185beU, 0x550c7dc3U,
            0x72be5d74U, 0x80deb1feU, 0x9bdc06a7U, 0xc19bf174U, 0xe49b69c1U, 0xefbe4786U,
            0x0fc19dc6U, 0x240ca1ccU, 0x2de92c6fU, 0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU,
            0x983e5152U, 0xa831c66dU, 0xb00327c8U, 0xbf597fc7U, 0xc6e00bf3U, 0xd5a79147U,
            0x06ca6351U, 0x14292967U, 0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU, 0x53380d13U,
            0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U, 0xa2bfe8a1U, 0xa81a664bU,
            0xc24b8b70U, 0xc76c51a3U, 0xd192e819U, 0xd6990624U, 0xf40e3585U, 0x106aa070U,
            0x19a4c116U, 0x1e376c08U, 0x2748774cU, 0x34b0bcb5U, 0x391c0cb3U, 0x4ed8aa4aU,
            0x5b9cca4fU, 0x682e6ff3U, 0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U,
            0x90befffaU, 0xa4506cebU, 0xbef9a3f7U, 0xc67178f2U,
        };

        auto rotr = [](uint32_t x, uint32_t n) noexcept -> uint32_t {
            return (x >> n) | (x << (32U - n));
        };

        for (size_t blk = 0; blk < num_blocks; ++blk) {
            const uint8_t* p = blocks + blk * 64;
            uint32_t w[64];
            for (int i = 0; i < 16; ++i) {
                w[i] = (static_cast<uint32_t>(p[i * 4 + 0]) << 24U) |
                       (static_cast<uint32_t>(p[i * 4 + 1]) << 16U) |
                       (static_cast<uint32_t>(p[i * 4 + 2]) << 8U) |
                       static_cast<uint32_t>(p[i * 4 + 3]);
            }
            for (int i = 16; i < 64; ++i) {
                const uint32_t s0 = rotr(w[i - 15], 7U) ^ rotr(w[i - 15], 18U) ^ (w[i - 15] >> 3U);
                const uint32_t s1 = rotr(w[i - 2], 17U) ^ rotr(w[i - 2], 19U) ^ (w[i - 2] >> 10U);
                w[i] = w[i - 16] + s0 + w[i - 7] + s1;
            }

            uint32_t a = state[0];
            uint32_t b = state[1];
            uint32_t c = state[2];
            uint32_t d = state[3];
            uint32_t e = state[4];
            uint32_t f = state[5];
            uint32_t g = state[6];
            uint32_t h = state[7];

            for (int i = 0; i < 64; ++i) {
                const uint32_t S1 = rotr(e, 6U) ^ rotr(e, 11U) ^ rotr(e, 25U);
                const uint32_t ch = (e & f) ^ ((~e) & g);
                const uint32_t temp1 = h + S1 + ch + K[i] + w[i];
                const uint32_t S0 = rotr(a, 2U) ^ rotr(a, 13U) ^ rotr(a, 22U);
                const uint32_t maj = (a & b) ^ (a & c) ^ (b & c);
                const uint32_t temp2 = S0 + maj;

                h = g;
                g = f;
                f = e;
                e = d + temp1;
                d = c;
                c = b;
                b = a;
                a = temp1 + temp2;
            }

            state[0] += a;
            state[1] += b;
            state[2] += c;
            state[3] += d;
            state[4] += e;
            state[5] += f;
            state[6] += g;
            state[7] += h;
        }
    }

private:
    static std::atomic<bool>& force_scalar_flag() noexcept {
        static std::atomic<bool> flag{false};
        return flag;
    }

    std::array<uint32_t, 8> state_{};
    std::array<uint8_t, 64> buf_{};
    size_t buf_len_{0};
    u64 total_bytes_{0};
};

// Canonical BoundarySHA256 aligned byte-for-byte with internal/fibc.BoundarySHA256 (PLAN.md §1.2).
[[nodiscard]] inline std::array<uint8_t, 32> compute_boundary_sha256_with_domain(
    std::string_view domain,
    u64 n,
    u64 bitlen,
    u64 limbs,
    const std::vector<u64>& low_limbs,
    const std::vector<u64>& top_limbs) {
    Sha256 h;
    h.update(domain);
    h.update_u64_le(n);
    h.update_u64_le(bitlen);
    h.update_u64_le(limbs);
    h.update_u64_le(static_cast<u64>(low_limbs.size()));
    for (u64 v : low_limbs) {
        h.update_u64_le(v);
    }
    h.update_u64_le(static_cast<u64>(top_limbs.size()));
    for (u64 v : top_limbs) {
        h.update_u64_le(v);
    }
    return h.finalize();
}

[[nodiscard]] inline std::array<uint8_t, 32> compute_boundary_sha256(
    u64 n,
    u64 bitlen,
    u64 limbs,
    const std::vector<u64>& low_limbs,
    const std::vector<u64>& top_limbs) {
    return compute_boundary_sha256_with_domain("FIBTITAN-BOUNDARY-V1", n, bitlen, limbs, low_limbs,
                                               top_limbs);
}

// Canonical LucasBoundarySHA256 aligned byte-for-byte with internal/fibc.LucasBoundarySHA256.
[[nodiscard]] inline std::array<uint8_t, 32> compute_lucas_boundary_sha256(
    u64 n,
    u64 bitlen,
    u64 limbs,
    const std::vector<u64>& low_limbs,
    const std::vector<u64>& top_limbs) {
    return compute_boundary_sha256_with_domain("FIBTITAN-LUCAS-BOUNDARY-V1", n, bitlen, limbs,
                                               low_limbs, top_limbs);
}

namespace sci61_detail {

// Normalized 768-bit positive floating-point value: mant * 2^(exp - 767), bit 767 always 1.
struct BF768 {
    std::array<u64, 12> mant;
    i64 exp;
};

inline constexpr BF768 BF768_ONE = {
    {0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0x8000000000000000ULL},
    0LL};

inline constexpr BF768 BF768_TEN = {
    {0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0xa000000000000000ULL},
    3LL};

// Proven directed 768-bit lower/upper enclosures of 10^(-2^j) for j = 0..60 (0 float64).
inline constexpr std::array<BF768, 61> INV_POW10_LO = {{
    BF768{{0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL}, -4LL},
    BF768{{0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL}, -7LL},
    BF768{{0x81d7dbf487fcb923ULL, 0x4c985f06f6944673ULL, 0x36113404ea4a8c15ULL, 0x71758e219652bd3cULL, 0x31f8a0902de00d1bULL, 0xaacd9e83e425aee6ULL, 0x0f27bb2fec56d5cfULL, 0x923a29c779a6b50bULL, 0x67381d7dbf487fcbULL, 0xc154c985f06f6944ULL, 0xd3c36113404ea4a8ULL, 0xd1b71758e219652bULL}, -14LL},
    BF768{{0x50901058e8a46eb4ULL, 0xa79ab92956e66bafULL, 0xf289cac489dd3900ULL, 0xb5d437d025f2addcULL, 0x94406951a83e4d17ULL, 0x55091bdd8125039aULL, 0x8dd947039f9cbde6ULL, 0x5705755fd37a3b04ULL, 0x7068f3b46d2f8350ULL, 0x3d4d3d758161697cULL, 0xfdc20d2b36ba7c3dULL, 0xabcc77118461cefcULL}, -27LL},
    BF768{{0xba291c248474ad16ULL, 0xde4236e8be229fa6ULL, 0x04093289cd450e52ULL, 0x56f524448ae28440ULL, 0x9c549671fcf03cb3ULL, 0xb82b4f8baffdb8f6ULL, 0x858294ca267ae62dULL, 0xd6e012cf7fa7cf42ULL, 0x23ccd3484db670aaULL, 0xbf716c1add27f085ULL, 0x4c2ebe687989a9b3ULL, 0xe69594bec44de15bULL}, -54LL},
    BF768{{0x4ae22624eed89eacULL, 0xdbab57f7be604814ULL, 0xab3728ce177e120fULL, 0xf7c25fc97727ac4eULL, 0xd94d6dd8a0d48efcULL, 0xd185e627c28efd14ULL, 0x3c7ede8038a3b843ULL, 0x56760892162196afULL, 0x59e338e387ad8e28ULL, 0x0b5b1aa028ccd99eULL, 0x67de18eda5814af2ULL, 0xcfb11ead453994baULL}, -107LL},
    BF768{{0x34f056f119b7ccc7ULL, 0xed90e0ac3c51e6c5ULL, 0x0e64ecddac3e5db4ULL, 0x952506ec10215c1fULL, 0x20a045fea510b02aULL, 0xeeb11beaf4823361ULL, 0xe4926e2d6669a035ULL, 0x6f203147025d1129ULL, 0x0e128b5d938cfb3fULL, 0x2a1fee40d90aab31ULL, 0x3f2398d747b36224ULL, 0xa87fea27a539e9a5ULL}, -213LL},
    BF768{{0xe64e338fbe3efb85ULL, 0xaa32e712a86433deULL, 0xb55b1c645bbecab3ULL, 0x0390e18dd2e30f0bULL, 0x484db2c791d9d77aULL, 0x30eacfefed54ddebULL, 0xee49e1c12e611caaULL, 0xf2f3a45f9009f3c9ULL, 0x4ed775fc49f27952ULL, 0xe26ca6063461fffaULL, 0xac7cb3f6d05ddbdeULL, 0xddd0467c64bce4a0ULL}, -426LL},
    BF768{{0x1e2d5fed8c3744fbULL, 0x5f6ac417402b20c6ULL, 0x231bb409bd2f7b29ULL, 0x4e21885de07dff83ULL, 0x46e7e44227c7792aULL, 0x996c8440ac86a8a5ULL, 0x55f3dff45e1bdf17ULL, 0x7a730e52e6e74360ULL, 0x9b03537708b1648fULL, 0xa23e2ed27766e8ccULL, 0xfa911155fefb5308ULL, 0xc0314325637a1939ULL}, -851LL},
    BF768{{0x5143d3ba9eb1af78ULL, 0x3018e3ee7319560bULL, 0x0e42132539a47d37ULL, 0x0c1ec3eb3e8e0a80ULL, 0xe83184600e906d64ULL, 0x47d7c1375d35bafbULL, 0xe0e47572dfadea99ULL, 0xfefde89b01e51068ULL, 0xd4c94a9da0693e0cULL, 0xe7317d62209b6a93ULL, 0x7132d332e3f204d4ULL, 0x9049ee32db23d21cULL}, -1701LL},
    BF768{{0xca5c14669be6d311ULL, 0xf7cb29560ffa753eULL, 0x790c0220e8f0ea8aULL, 0xf904a16e256d8390ULL, 0x64822d873d4584f7ULL, 0x791d963cf9e43fbcULL, 0x62702807d10d8cfaULL, 0x5191a70f9e339aa9ULL, 0xc0eaff3755a2ddcdULL, 0xf53e94d1b2357c32ULL, 0x87a601586bd3f698ULL, 0xa2a682a5da57c0bdULL}, -3402LL},
    BF768{{0x8ee6a01d1b5f928aULL, 0xa00847a857e4aca5ULL, 0x3b2d324c69a75d44ULL, 0xf05788d4fd98d935ULL, 0x9c8c0d9077ecce4dULL, 0x2cba0316ecf72da5ULL, 0x0583c8fe05b57dc3ULL, 0xddddc0dfbb0d6f2cULL, 0x71aad59046c74249ULL, 0x8263ca5cbc774bd9ULL, 0x492512d4f2ead2cbULL, 0xceae534f34362de4ULL}, -6804LL},
    BF768{{0x1605890879e0f480ULL, 0x2ced8c027d6d7749ULL, 0xbc5f7fd87ac90addULL, 0x9a57c17fb08da860ULL, 0xf22c3f4705668d3eULL, 0xb1e18621d364461aULL, 0x9834265791e1cf28ULL, 0x04e663ac16d51215ULL, 0x5e2d7403972f6f2bULL, 0x20305d0244e091baULL, 0x2de38123a1c3cffcULL, 0xa6dd04c8d2ce9fdeULL}, -13607LL},
    BF768{{0x1aa3e35decf66558ULL, 0xeeebc7a0ca08b3d2ULL, 0xeddff5c3600498dbULL, 0xee8cf7290ce77a0cULL, 0xfd7b1c7700eddd40ULL, 0xdc43411943b307d5ULL, 0x4628bee7c8b0d71aULL, 0x354824302cb9572cULL, 0x6e7ad89a55416d56ULL, 0xeef183849aee88f7ULL, 0x5d1d4fd85b05f4c2ULL, 0xd986c20b686da869ULL}, -27214LL},
    BF768{{0x69de4d9f4d1347e6ULL, 0x5ffc377c2dd5735eULL, 0x02e314479a9d1b52ULL, 0x0703e028bb4d7845ULL, 0xbb9e5f8ec9886ef0ULL, 0xffe9c27e143dc2a9ULL, 0x1876005af6efa18bULL, 0x1a29f86c2138b9fdULL, 0xed3491e867b318b7ULL, 0x538a30f4bfe56662ULL, 0x456e9e094283bb25ULL, 0xb8d5bbe70e108517ULL}, -54427LL},
    BF768{{0x2fcb8e9de03f02b8ULL, 0xaa173774648268a8ULL, 0x3a1ebe90abcd9538ULL, 0x832cf07567d339d4ULL, 0x6ad0b829e2c1238eULL, 0xb64206fe2d649b78ULL, 0x197a57c855637174ULL, 0x74a104cf5e82cd5bULL, 0xd31f7cb6ffc3e1d3ULL, 0xd2b17e716f5893a0ULL, 0x718e8c4ea73abf7cULL, 0x8573f08e5ca085e5ULL}, -108853LL},
    BF768{{0xe33fa8b186966ac4ULL, 0xa8f53cd13d9e116aULL, 0x67c01003531aa40aULL, 0xc2063b0ebd412f05ULL, 0x4b96bed6302e70b4ULL, 0x5d8179ee450f3086ULL, 0x1509a10228680295ULL, 0xcaac64f8d86be15aULL, 0x0947fbefe1b7e2e9ULL, 0x99f6b65165d787bfULL, 0x2591506b30320e73ULL, 0x8b2358ebdc628061ULL}, -217706LL},
    BF768{{0x758eba53c22ede3eULL, 0x44d55f830a398cc9ULL, 0x663d0c8fbb3343afULL, 0x93d7eb61a9bdf612ULL, 0x19fba1dfefcc545cULL, 0x3219388138d6228fULL, 0x2090f8357dc75bc3ULL, 0x6c03ed24bfa41e54ULL, 0xfec838f9b5d01eacULL, 0xfb30d3b4168e9301ULL, 0x586003998e195e6dULL, 0x973ecee321687655ULL}, -435412LL},
    BF768{{0x9ad84a59515c2afdULL, 0xa2ff6a5fd929471cULL, 0x68cf27fc33dff257ULL, 0xf54bbb4f65fe5cedULL, 0x6c81d64a73ddb6d3ULL, 0x6c131d936cdca200ULL, 0x3d261d335adec36eULL, 0xbdc54d6b86351fd6ULL, 0xee9191606531f7d5ULL, 0x4b17aa38482448caULL, 0xc34ec2f101cf3b1eULL, 0xb2b64ef19d3f7af4ULL}, -870824LL},
    BF768{{0xe766f0337677107cULL, 0x66f7b1624a3cb290ULL, 0x3c84d0cf7c85e4a5ULL, 0xf7a0053213a0fe96ULL, 0x33863168eabec522ULL, 0x78b4d5bcb998065fULL, 0x49060d93847ca8b3ULL, 0x1bcd350a0533757bULL, 0xa6559d3232f33a4dULL, 0xc6f9d80bb630b0f5ULL, 0xa9519efc0abb2f92ULL, 0xf9840f38ad1ffa36ULL}, -1741648LL},
    BF768{{0xcd4b13fc33767b7cULL, 0x652b5e69c8f7a851ULL, 0xe402e85ad8bca996ULL, 0xb00bd9b2571b5616ULL, 0x108ee75133467f7eULL, 0x890d9ff6b5e4a9aeULL, 0xbdbc5d0932326ed8ULL, 0x2cabe219b421307dULL, 0xecac054fb6919961ULL, 0xa8630850b3e120a3ULL, 0x50237f6053c66c1fULL, 0xf33229bbf4226e8eULL}, -3483295LL},
    BF768{{0x208a1fff767fb153ULL, 0xdc0efbd96f5fef67ULL, 0x7fd0f0e55d91c7ccULL, 0xd9d3095330f00e5fULL, 0xebcbfbf06736315dULL, 0x0aef8cad038138f9ULL, 0x94c965ac8eaae3c7ULL, 0x2069391c2fe8b64dULL, 0xf9716db3aa167f96ULL, 0x3fc4acdcfcdff49bULL, 0xf64372a3e9a3ec8fULL, 0xe708450f25b27986ULL}, -6966589LL},
    BF768{{0xb1b0b15e7e7f39bfULL, 0x8a6befdca0ddca78ULL, 0x8d146fe938295d74ULL, 0x2914f37a66b30f0fULL, 0x4f5bbfe970ab06acULL, 0xa3b527dcef21ef55ULL, 0xcba67b06db7ef117ULL, 0x6ae3227f422decc1ULL, 0x8fef4a4e92797fc0ULL, 0x581ed04f436faed8ULL, 0xced72f3a6e270b32ULL, 0xd07fece5b99b9db0ULL}, -13933177LL},
    BF768{{0x57e42c71aec4c8c4ULL, 0x8b41b4d35578f8bfULL, 0x1bc85226fc602726ULL, 0x34ff8aae8356271eULL, 0xde59e2473c6bafb8ULL, 0x2883cc92bd99caa6ULL, 0x65a9adc4b5997bc7ULL, 0x031d84abe93601e0ULL, 0xfdd93864ed0ff5cdULL, 0x9c87cd6a054df827ULL, 0x47434a707b36c936ULL, 0xa9d020e234c36502ULL}, -27866353LL},
    BF768{{0x9470fab3f4d2b854ULL, 0x08286b8e32cdebedULL, 0xd2d5431607aaea0dULL, 0x0fcff2f5545df32bULL, 0x0f454f47d6872623ULL, 0xa3d8719a90c8a1c0ULL, 0x3fadf2ec1033edb3ULL, 0xdf524c73fba6c61fULL, 0xb56952aa2eabca3dULL, 0x6af9b938d7657503ULL, 0x65d30b482a519e33ULL, 0xe148e9403af21be6ULL}, -55732706LL},
    BF768{{0xad8f74a842e834c9ULL, 0xe6820b2ee7823cdaULL, 0x702d8fe779842f4bULL, 0x712f25a8dcf7eb74ULL, 0x00e40cbe77a6be66ULL, 0x14ea5d3c3dbdc811ULL, 0x7648075c735dae1aULL, 0xc4da26d7bad66e8fULL, 0xc33c22e59a8e6eefULL, 0xc57687f85d2f8ba3ULL, 0xee0032b56fd0d410ULL, 0xc6413ec6f044b8a4ULL}, -111465411LL},
    BF768{{0xbee3f34c8fc57d27ULL, 0x639410d992afd6baULL, 0xcd9fd8a25da88352ULL, 0x001ad7a0b468f2f6ULL, 0x649886e7d08769daULL, 0xde9a1f300ed6f194ULL, 0x4f520c84dffd7b99ULL, 0xb2d4fdbe908e8223ULL, 0xc678f5942a77f1bbULL, 0xf82ce6290efe214eULL, 0xb927999a85047278ULL, 0x9988fdbcac15477eULL}, -222930821LL},
    BF768{{0xe52d0b047c1990f2ULL, 0xd1ae6e975f7ae632ULL, 0x4bfe38b647399d42ULL, 0xce7283d01eba21dcULL, 0xc77951d7c264bd06ULL, 0xac85e875571eec71ULL, 0x68a675b3992e358fULL, 0x858c4560b65cbccbULL, 0xb33ba591b74fb61fULL, 0xf0531f32363d806eULL, 0x64684b3a6d019783ULL, 0xb82a1134334d7a81ULL}, -445861642LL},
    BF768{{0xc9a589f885177fdfULL, 0xde26de1d5650c531ULL, 0xf577e6082ce8b3d2ULL, 0x0da0c57da9f3add7ULL, 0xad630cd80a4e4b46ULL, 0xf259704da4f2a0dcULL, 0xd31ae12af1e85499ULL, 0x9ea89e16c3d386c3ULL, 0x5e34625e3e6b214fULL, 0x284cc701083cc9bcULL, 0x5ed1c885cab1ea5aULL, 0x847c7fa4b0082efbULL}, -891723283LL},
    BF768{{0xd9eb5085474890e0ULL, 0xa3750fce33685f55ULL, 0xbf4fdd91a421bd69ULL, 0x52b47e5daee27d6eULL, 0x8b1e089876b66749ULL, 0x20eac8cee2bc7227ULL, 0x829f942dc107a869ULL, 0x79115b52ecfcbf14ULL, 0x3ef259a0f94c0325ULL, 0x61fe85a5efaf4abcULL, 0xbee21a0cee2e5c96ULL, 0x8921405b796f91f5ULL}, -1783446566LL},
    BF768{{0xaf802c1bafdfb052ULL, 0x02bddc1587eddfa5ULL, 0xf6036fd0b4cc96fbULL, 0x4bdeb19623c6c565ULL, 0xcd64b26dd8da01fdULL, 0xfd4f42f813aeb705ULL, 0xeb543cce64a77a01ULL, 0x0c275267917cc954ULL, 0x855903ab3fc0affaULL, 0x67c7f67619951275ULL, 0xff2105db099b2c56ULL, 0x92e936671f792cc7ULL}, -3566893132LL},
    BF768{{0x2e0eb110ea462103ULL, 0x2e265508e621c1faULL, 0xab525d2a433f322eULL, 0x0c6a7c72e89d6a85ULL, 0x51d205f4fd67b80eULL, 0x6c3841d7f5525f5cULL, 0x3524df672bc8485eULL, 0xb1f33faf5b08e4d5ULL, 0xb7a2c4e58fc650a9ULL, 0x1075fb3a682ba22bULL, 0x32aa1f1f0ecc43daULL, 0xa89dad03665a58f2ULL}, -7133786264LL},
    BF768{{0xf5fb8777bcd8ea15ULL, 0x3152504a1607b4fdULL, 0xeca78ef2e0b2a7e6ULL, 0xe1375443ca985086ULL, 0x2195910cdcf6de31ULL, 0xb925105fd90d90f6ULL, 0x3b58c37dc05d945dULL, 0xbc2308718fdaefe5ULL, 0xf7062a90048ccb3cULL, 0x8c833f34098b48d8ULL, 0x4da5f4db6e47196eULL, 0xde1ea86442df6fe1ULL}, -14267572528LL},
    BF768{{0x901ce73438638e62ULL, 0x1bcc35d805931129ULL, 0x21a2b3fc0f19a96bULL, 0x5df8ea6ba42d4165ULL, 0x96974dffb00a4de1ULL, 0xbcc944c49c6cb3e0ULL, 0xbfb35405c670202bULL, 0x070f3af0370cd13dULL, 0x137872c2ae283528ULL, 0x654c446177b87ad8ULL, 0x8e591e34b92c75f2ULL, 0xc0b92fb9ca3ef172ULL}, -28535145055LL},
    BF768{{0x6932f9747451a784ULL, 0x8ba252a4eeb714f9ULL, 0x3b29c5b51ec483e1ULL, 0xd7e7eb868acf2a66ULL, 0xde8a001146f1d226ULL, 0x72b80cb7ba543634ULL, 0x925601f7396f71a2ULL, 0x0b744646045366b6ULL, 0x46a04c68837c2915ULL, 0xbd034c243e61b536ULL, 0xd87fd675d3b5d17cULL, 0x91164d8cb2ca783dULL}, -57070290109LL},
    BF768{{0x7a4cf631df1e5100ULL, 0xe4a2cab2892726b3ULL, 0x9eb48f8ea7add6e0ULL, 0xde3e1a29a6883982ULL, 0xf38344829a3d4a7fULL, 0x3e9fbbfe89e1dd12ULL, 0x49869208a755d21bULL, 0xf2c1c347acbec895ULL, 0xc8b3084cfee7ccaaULL, 0x8fbbf3272dc06e21ULL, 0x2111dc48081e8d5aULL, 0xa4748b959c6c0fc9ULL}, -114140580218LL},
    BF768{{0xb08c10fa862390e9ULL, 0x44e0def5a583a18dULL, 0x898ad2a1db50d154ULL, 0x60bd5e26e7c40217ULL, 0x2984cd47aebab54aULL, 0xa4a9478109ce988fULL, 0xd2f443e33d5e03d2ULL, 0x3491ff4d9e8e8938ULL, 0x5294ab7c2dc3a973ULL, 0xe834030f0496bafaULL, 0x9e4f0aa0855401caULL, 0xd34b0fccf8380ae9ULL}, -228281160436LL},
    BF768{{0xd48a27675ae9aab7ULL, 0x20dff5c0a3d98741ULL, 0x2aa5cfa832e1b08bULL, 0x003d7eec0d272b34ULL, 0xfb06f10dfa2cabdeULL, 0xaffb37917883060dULL, 0xbb7833759f0d69b9ULL, 0xcfaca78805591d9fULL, 0x6bc39569e65ed391ULL, 0x40eb1279996e3051ULL, 0x9b1e741fd073d65dULL, 0xae64d20e243f7c06ULL}, -456562320871LL},
    BF768{{0xb069d6d049e517e7ULL, 0x2499966568100fe9ULL, 0x11d63cb4224816e2ULL, 0x61055aa9c35d337cULL, 0x1530a74d87c58be7ULL, 0x72351b688f1ff2cdULL, 0x2db7e35e30c8f253ULL, 0xfe991a729fa36c47ULL, 0xafbdaed44709288cULL, 0xa75414e456cb3514ULL, 0x0729cefa12110eecULL, 0xed9a6a80015ba4e4ULL}, -913124641742LL},
    BF768{{0x4ac21043d65b2df7ULL, 0xf8828265bd7879baULL, 0x24e893a982cb380cULL, 0x3d28649f72f0fa10ULL, 0xaf72f8155c3b9514ULL, 0xbbb15131f7622bf6ULL, 0xb687848a4e92beb0ULL, 0x32e31c57996e2762ULL, 0x209089c6a5008244ULL, 0xc1bf460b004c347cULL, 0xd7cf99963fe7c2d1ULL, 0xdc87465550d392b1ULL}, -1826249283483LL},
    BF768{{0x9d9c6ab8f6ba2f01ULL, 0x82d3e2f4711ec9a3ULL, 0x09c8b88c7e35b8a8ULL, 0x6b8c088e1f88f31aULL, 0xd63bb79e0f246cdaULL, 0x820ad910ef6412fdULL, 0x3b5d761e54ab969fULL, 0x1325985bee6f5236ULL, 0x5bf88d88aaf94b90ULL, 0x307b7e291f76f8c8ULL, 0xdcbc03975e42bbebULL, 0xbdf8c85de439a7e8ULL}, -3652498566965LL},
    BF768{{0x6eb3bf85db70b487ULL, 0xbf85c6648b462fdbULL, 0x85592a073f4ee50cULL, 0x420f554baef89edaULL, 0xe78196a07cd6ff4dULL, 0xecd99070666b4e32ULL, 0xc40a95c5bd7edbf2ULL, 0xb83df6070199a36fULL, 0x2c8cffbf5a2f5fc5ULL, 0x7878d4394e979adbULL, 0xdccfe1bd99af1ff5ULL, 0x8cf9499f75ba28acULL}, -7304997133929LL},
    BF768{{0xdc419ec342ed93c6ULL, 0xf6b16088e1bfbbc3ULL, 0xbbf55aa953413816ULL, 0xcf79002b25c9e6e8ULL, 0x9b3bb8fa36fdd026ULL, 0x45da1acd87cf5b0cULL, 0xddfe369ec38abec1ULL, 0xf47491395c35259aULL, 0x59282af20409154eULL, 0x62c44c2db5091026ULL, 0xa0bb7104fec4d1e2ULL, 0x9b43368d6c45ea2fULL}, -14609994267858LL},
    BF768{{0x860b12b921758d25ULL, 0x8acadf25a335d156ULL, 0x94acad8c3abfedd0ULL, 0xeddbf0ba889fa12cULL, 0x2f3c602ec06597b4ULL, 0x604dad63eb625c17ULL, 0xb576f33dbda9d011ULL, 0x4b93eedd430c0744ULL, 0x697a8e6dcfb67b68ULL, 0xcaedf6a9cd04bb6aULL, 0x66587bdf359c6687ULL, 0xbc54eb69b5869bf8ULL}, -29219988535716LL},
    BF768{{0x23172da2dbf4cd4fULL, 0xb73a723056293167ULL, 0x794ac3a8623b0075ULL, 0x70b22bd46d2a544aULL, 0x89414e3c8112ef46ULL, 0x5d2f6d35527a5b3aULL, 0xca4893f5dc032db8ULL, 0x5418a4d9755505e6ULL, 0x416f91885c24715eULL, 0xc38a4dce8107582dULL, 0xbcd2bd0071054f82ULL, 0x8a8cd5ee98781456ULL}, -58439977071431LL},
    BF768{{0x939607981b81491fULL, 0xd64a0113af5a3a45ULL, 0x3d71f5224e989470ULL, 0xea6cc22a73ba015eULL, 0x8c6f2c9051a637d5ULL, 0x34125ab911ed45e2ULL, 0x3f92e95045329561ULL, 0x932a2df6b660489cULL, 0x22bc1d5d2525a54eULL, 0xf617e03aa94f453eULL, 0xdcbd647617b0e2a5ULL, 0x95f8483fd83e42b6ULL}, -116879954142862LL},
    BF768{{0x6d4195ca8228530fULL, 0x0385b7a97821d4ccULL, 0xd2af6d558f0a589fULL, 0xe8482ecab75bc98eULL, 0xf75bb4854168f8afULL, 0x9a64830f73757792ULL, 0x459523b52c15998aULL, 0x6cdf468e3c8c8365ULL, 0x5da8db27d3a89954ULL, 0x5e5a8ce4f65cf5acULL, 0x9429ef908121ff67ULL, 0xafb5e9ccc39ed7b2ULL}, -233759908285724LL},
    BF768{{0x9daf4c35b3405b53ULL, 0x42843b78ba386ecbULL, 0x14a21c0a6f1420cdULL, 0xa76996304f30a3c8ULL, 0x7118ef4ef17ac80fULL, 0x499007ae346b4a44ULL, 0x1d2c060445e78143ULL, 0x960fabd0fee0db3fULL, 0x904ac23d5d9d612dULL, 0xafa803e52d8ba476ULL, 0x50ba1c9b9f644d95ULL, 0xf1346dd4c90c52c5ULL}, -467519816571448LL},
    BF768{{0x5a573a6081b8bd27ULL, 0xa9a9f3c6a706c561ULL, 0xbc2d466b0e1438e6ULL, 0x10f0ec5f6a590befULL, 0x2350a1d59011f806ULL, 0xfc4e16c0c80f92c0ULL, 0xf65913aa56d79fb4ULL, 0x72567b41b2a027feULL, 0x423bcc8540d7f1aeULL, 0x62d6b121d5595b3bULL, 0x3af0ad9687f6547aULL, 0xe343c1877019c4ebULL}, -935039633142895LL},
    BF768{{0xf4403218990578b3ULL, 0x9417dc617af65eefULL, 0xeb0bd9a6731f0f22ULL, 0x20b8af73a0562d2eULL, 0x1407004c2ca7b69aULL, 0x106e38e6dfd6338cULL, 0x0f4893253a5553c2ULL, 0xa22ef77637ddbcffULL, 0x6647e66693e9c87dULL, 0x802358233922fb53ULL, 0x84d69bb0c27b37d1ULL, 0xc9c13b250fffdf64ULL}, -1870079266285789LL},
    BF768{{0xb13483ee9d763091ULL, 0x776bd19d39f7ebbaULL, 0xcfc18394d2b3b7f6ULL, 0x6b302bc7e6ca65dbULL, 0xc4582d605e4c0ee3ULL, 0x63ad1c7b2258d9d3ULL, 0x128a6f26f3520dfaULL, 0x26e0fb7fa6204586ULL, 0x858478ca1c13b017ULL, 0xf936e4b6d8548cb2ULL, 0x40183048387946dcULL, 0x9f0100ba6eac0758ULL}, -3740158532571577LL},
    BF768{{0xd4de3237a458506eULL, 0xca76d5f795f5fddeULL, 0x1ab4f3f573d88d01ULL, 0xd327640b5e551a1fULL, 0x809a29be09164014ULL, 0xd5e57878d332e161ULL, 0x0cb74b72efc49318ULL, 0x051c591516ea578eULL, 0x2a81a6d35412632dULL, 0x00d8ed55aa50a16eULL, 0x604304a1df7c37afULL, 0xc5847dd12dde2c79ULL}, -7480317065143154LL},
    BF768{{0xeb83cfb4253bac4eULL, 0x4dd3f6cae397204aULL, 0xb9b0ddcd37b91104ULL, 0x60e845e28313f337ULL, 0x3633817ecebc23fbULL, 0x32e8c5359d6af3c7ULL, 0x87ab090efe9d847cULL, 0x936ee09e7e94dfadULL, 0x1ec060f3efa1c701ULL, 0x1970316eb7410b51ULL, 0x8fbd6ce25eebc0dbULL, 0x98652e35ee252f47ULL}, -14960634130286307LL},
    BF768{{0xf9c4771617c0f84bULL, 0xee262cc2b29ebfa3ULL, 0x7514d67faa8adec0ULL, 0x1e944c39c74413c4ULL, 0xf50067acc7a66facULL, 0x01a5b209048a78bbULL, 0x8936e5d3addea9b1ULL, 0x6c6e38b7918ab2f5ULL, 0x51819818f5442c04ULL, 0xbb68c01d14099b00ULL, 0x3e29a2bc2b2cd1c2ULL, 0xb5709dbb1362fcdcULL}, -29921268260572614LL},
    BF768{{0x1041875b6282043aULL, 0xb14a8b3b592960a1ULL, 0x60db3fa284a9e8e4ULL, 0xff8ce1551fdc8587ULL, 0xe25f0ed3601f5dc2ULL, 0xea024698badaf655ULL, 0x7f5ab6479d12640bULL, 0xe6b6d5180c2cbe0dULL, 0x8ced04d22057b0e6ULL, 0x59ad77241dfe9deeULL, 0x6ed8aa5d9fbdd196ULL, 0x80987094ee49eea9ULL}, -59842536521145227LL},
    BF768{{0xdd1d6c2261b392aeULL, 0xec84805637302d33ULL, 0x438449980fbe6f6eULL, 0xe0ee8c59be978a41ULL, 0x9aae8791085fb7a4ULL, 0xb14afb725a247626ULL, 0xd4c3da8b6bb17635ULL, 0x0e6483faf33db04dULL, 0x18e8d090c00ebf80ULL, 0x58aba7a0ce5171acULL, 0xd8541b55677bf337ULL, 0x813196b5a14f1b33ULL}, -119685073042290454LL},
    BF768{{0xbb770372a2c15ec7ULL, 0x945854dd06834e83ULL, 0x013e16e17263c549ULL, 0x5597e390de8df480ULL, 0x3cb09b1d775d22a2ULL, 0xdd28c6701ec148d2ULL, 0x68b39ced8556ad6cULL, 0xa97ded745780796aULL, 0xe28a2ed0ca7087ebULL, 0xd398e1b7e543ed14ULL, 0xba7eca7405e11a0cULL, 0x826606fc2da5a731ULL}, -239370146084580908LL},
    BF768{{0x963e501f08e056c7ULL, 0x6c37d2a172ad194eULL, 0xaac95ee24a9b3c0dULL, 0xdd665c3d726107cfULL, 0xee4a264a8b5e3b58ULL, 0xb1b4495cec95a6caULL, 0x901f1a95b02863f4ULL, 0xedc3354e05426882ULL, 0x3b2a6da1d903b6d8ULL, 0x0b5bb549d9cc30d3ULL, 0xce49128968cc7040ULL, 0x84d78f835f02d0baULL}, -478740292169161816LL},
    BF768{{0xbd6e01ef4707de74ULL, 0x0e1ade260ddf8f62ULL, 0xb08e225431da165fULL, 0x8e1c6124c300c7aaULL, 0xf561644499b8f311ULL, 0x3b6ad3b8fea2e9a5ULL, 0xc323dc6872a04396ULL, 0xa393cc555f6f3037ULL, 0x6c9ae3e2873fe440ULL, 0x54c2b8ca80a48af2ULL, 0x87ae84e45529c693ULL, 0x89de0303b2310b15ULL}, -957480584338323632LL},
    BF768{{0xf99418b193217dbbULL, 0x9383729045c7166fULL, 0xef29a68b81edc687ULL, 0x4d1ca6f1981ddb61ULL, 0x45d2cfc0a16d97b1ULL, 0xf3f6af51fd528a85ULL, 0x3b373256a44ec3ceULL, 0xa842135a4558435aULL, 0x0e7fbec612869af3ULL, 0x035e59fbfa5dbd11ULL, 0x28023ad2a78cbed8ULL, 0x947ebf865e55424eULL}, -1914961168676647264LL},
    BF768{{0x868d2308fa0ef9dbULL, 0x014a39290129e223ULL, 0x20f946b46a9882c4ULL, 0xff0b4bf71026bbd9ULL, 0xa8a27b95d6081f1bULL, 0x321aeef2f7e8bce4ULL, 0x429b53a005cf7e2fULL, 0x927194341479a07eULL, 0xc8bd56e6481f8177ULL, 0xbb0ca1ba2ba9f2f1ULL, 0x804d71a25b505dd8ULL, 0xac459868e9426fc3ULL}, -3829922337353294528LL},
}};

inline constexpr std::array<BF768, 61> INV_POW10_HI = {{
    BF768{{0xcccccccccccccccdULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL}, -4LL},
    BF768{{0x3d70a3d70a3d70a4ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL}, -7LL},
    BF768{{0x81d7dbf487fcb924ULL, 0x4c985f06f6944673ULL, 0x36113404ea4a8c15ULL, 0x71758e219652bd3cULL, 0x31f8a0902de00d1bULL, 0xaacd9e83e425aee6ULL, 0x0f27bb2fec56d5cfULL, 0x923a29c779a6b50bULL, 0x67381d7dbf487fcbULL, 0xc154c985f06f6944ULL, 0xd3c36113404ea4a8ULL, 0xd1b71758e219652bULL}, -14LL},
    BF768{{0x50901058e8a46eb5ULL, 0xa79ab92956e66bafULL, 0xf289cac489dd3900ULL, 0xb5d437d025f2addcULL, 0x94406951a83e4d17ULL, 0x55091bdd8125039aULL, 0x8dd947039f9cbde6ULL, 0x5705755fd37a3b04ULL, 0x7068f3b46d2f8350ULL, 0x3d4d3d758161697cULL, 0xfdc20d2b36ba7c3dULL, 0xabcc77118461cefcULL}, -27LL},
    BF768{{0xba291c248474ad17ULL, 0xde4236e8be229fa6ULL, 0x04093289cd450e52ULL, 0x56f524448ae28440ULL, 0x9c549671fcf03cb3ULL, 0xb82b4f8baffdb8f6ULL, 0x858294ca267ae62dULL, 0xd6e012cf7fa7cf42ULL, 0x23ccd3484db670aaULL, 0xbf716c1add27f085ULL, 0x4c2ebe687989a9b3ULL, 0xe69594bec44de15bULL}, -54LL},
    BF768{{0x4ae22624eed89eadULL, 0xdbab57f7be604814ULL, 0xab3728ce177e120fULL, 0xf7c25fc97727ac4eULL, 0xd94d6dd8a0d48efcULL, 0xd185e627c28efd14ULL, 0x3c7ede8038a3b843ULL, 0x56760892162196afULL, 0x59e338e387ad8e28ULL, 0x0b5b1aa028ccd99eULL, 0x67de18eda5814af2ULL, 0xcfb11ead453994baULL}, -107LL},
    BF768{{0x34f056f119b7ccc8ULL, 0xed90e0ac3c51e6c5ULL, 0x0e64ecddac3e5db4ULL, 0x952506ec10215c1fULL, 0x20a045fea510b02aULL, 0xeeb11beaf4823361ULL, 0xe4926e2d6669a035ULL, 0x6f203147025d1129ULL, 0x0e128b5d938cfb3fULL, 0x2a1fee40d90aab31ULL, 0x3f2398d747b36224ULL, 0xa87fea27a539e9a5ULL}, -213LL},
    BF768{{0xe64e338fbe3efb86ULL, 0xaa32e712a86433deULL, 0xb55b1c645bbecab3ULL, 0x0390e18dd2e30f0bULL, 0x484db2c791d9d77aULL, 0x30eacfefed54ddebULL, 0xee49e1c12e611caaULL, 0xf2f3a45f9009f3c9ULL, 0x4ed775fc49f27952ULL, 0xe26ca6063461fffaULL, 0xac7cb3f6d05ddbdeULL, 0xddd0467c64bce4a0ULL}, -426LL},
    BF768{{0x1e2d5fed8c3744fcULL, 0x5f6ac417402b20c6ULL, 0x231bb409bd2f7b29ULL, 0x4e21885de07dff83ULL, 0x46e7e44227c7792aULL, 0x996c8440ac86a8a5ULL, 0x55f3dff45e1bdf17ULL, 0x7a730e52e6e74360ULL, 0x9b03537708b1648fULL, 0xa23e2ed27766e8ccULL, 0xfa911155fefb5308ULL, 0xc0314325637a1939ULL}, -851LL},
    BF768{{0x5143d3ba9eb1af79ULL, 0x3018e3ee7319560bULL, 0x0e42132539a47d37ULL, 0x0c1ec3eb3e8e0a80ULL, 0xe83184600e906d64ULL, 0x47d7c1375d35bafbULL, 0xe0e47572dfadea99ULL, 0xfefde89b01e51068ULL, 0xd4c94a9da0693e0cULL, 0xe7317d62209b6a93ULL, 0x7132d332e3f204d4ULL, 0x9049ee32db23d21cULL}, -1701LL},
    BF768{{0xca5c14669be6d312ULL, 0xf7cb29560ffa753eULL, 0x790c0220e8f0ea8aULL, 0xf904a16e256d8390ULL, 0x64822d873d4584f7ULL, 0x791d963cf9e43fbcULL, 0x62702807d10d8cfaULL, 0x5191a70f9e339aa9ULL, 0xc0eaff3755a2ddcdULL, 0xf53e94d1b2357c32ULL, 0x87a601586bd3f698ULL, 0xa2a682a5da57c0bdULL}, -3402LL},
    BF768{{0x8ee6a01d1b5f928bULL, 0xa00847a857e4aca5ULL, 0x3b2d324c69a75d44ULL, 0xf05788d4fd98d935ULL, 0x9c8c0d9077ecce4dULL, 0x2cba0316ecf72da5ULL, 0x0583c8fe05b57dc3ULL, 0xddddc0dfbb0d6f2cULL, 0x71aad59046c74249ULL, 0x8263ca5cbc774bd9ULL, 0x492512d4f2ead2cbULL, 0xceae534f34362de4ULL}, -6804LL},
    BF768{{0x1605890879e0f481ULL, 0x2ced8c027d6d7749ULL, 0xbc5f7fd87ac90addULL, 0x9a57c17fb08da860ULL, 0xf22c3f4705668d3eULL, 0xb1e18621d364461aULL, 0x9834265791e1cf28ULL, 0x04e663ac16d51215ULL, 0x5e2d7403972f6f2bULL, 0x20305d0244e091baULL, 0x2de38123a1c3cffcULL, 0xa6dd04c8d2ce9fdeULL}, -13607LL},
    BF768{{0x1aa3e35decf66559ULL, 0xeeebc7a0ca08b3d2ULL, 0xeddff5c3600498dbULL, 0xee8cf7290ce77a0cULL, 0xfd7b1c7700eddd40ULL, 0xdc43411943b307d5ULL, 0x4628bee7c8b0d71aULL, 0x354824302cb9572cULL, 0x6e7ad89a55416d56ULL, 0xeef183849aee88f7ULL, 0x5d1d4fd85b05f4c2ULL, 0xd986c20b686da869ULL}, -27214LL},
    BF768{{0x69de4d9f4d1347e7ULL, 0x5ffc377c2dd5735eULL, 0x02e314479a9d1b52ULL, 0x0703e028bb4d7845ULL, 0xbb9e5f8ec9886ef0ULL, 0xffe9c27e143dc2a9ULL, 0x1876005af6efa18bULL, 0x1a29f86c2138b9fdULL, 0xed3491e867b318b7ULL, 0x538a30f4bfe56662ULL, 0x456e9e094283bb25ULL, 0xb8d5bbe70e108517ULL}, -54427LL},
    BF768{{0x2fcb8e9de03f02b9ULL, 0xaa173774648268a8ULL, 0x3a1ebe90abcd9538ULL, 0x832cf07567d339d4ULL, 0x6ad0b829e2c1238eULL, 0xb64206fe2d649b78ULL, 0x197a57c855637174ULL, 0x74a104cf5e82cd5bULL, 0xd31f7cb6ffc3e1d3ULL, 0xd2b17e716f5893a0ULL, 0x718e8c4ea73abf7cULL, 0x8573f08e5ca085e5ULL}, -108853LL},
    BF768{{0xe33fa8b186966ac5ULL, 0xa8f53cd13d9e116aULL, 0x67c01003531aa40aULL, 0xc2063b0ebd412f05ULL, 0x4b96bed6302e70b4ULL, 0x5d8179ee450f3086ULL, 0x1509a10228680295ULL, 0xcaac64f8d86be15aULL, 0x0947fbefe1b7e2e9ULL, 0x99f6b65165d787bfULL, 0x2591506b30320e73ULL, 0x8b2358ebdc628061ULL}, -217706LL},
    BF768{{0x758eba53c22ede3fULL, 0x44d55f830a398cc9ULL, 0x663d0c8fbb3343afULL, 0x93d7eb61a9bdf612ULL, 0x19fba1dfefcc545cULL, 0x3219388138d6228fULL, 0x2090f8357dc75bc3ULL, 0x6c03ed24bfa41e54ULL, 0xfec838f9b5d01eacULL, 0xfb30d3b4168e9301ULL, 0x586003998e195e6dULL, 0x973ecee321687655ULL}, -435412LL},
    BF768{{0x9ad84a59515c2afeULL, 0xa2ff6a5fd929471cULL, 0x68cf27fc33dff257ULL, 0xf54bbb4f65fe5cedULL, 0x6c81d64a73ddb6d3ULL, 0x6c131d936cdca200ULL, 0x3d261d335adec36eULL, 0xbdc54d6b86351fd6ULL, 0xee9191606531f7d5ULL, 0x4b17aa38482448caULL, 0xc34ec2f101cf3b1eULL, 0xb2b64ef19d3f7af4ULL}, -870824LL},
    BF768{{0xe766f0337677107dULL, 0x66f7b1624a3cb290ULL, 0x3c84d0cf7c85e4a5ULL, 0xf7a0053213a0fe96ULL, 0x33863168eabec522ULL, 0x78b4d5bcb998065fULL, 0x49060d93847ca8b3ULL, 0x1bcd350a0533757bULL, 0xa6559d3232f33a4dULL, 0xc6f9d80bb630b0f5ULL, 0xa9519efc0abb2f92ULL, 0xf9840f38ad1ffa36ULL}, -1741648LL},
    BF768{{0xcd4b13fc33767b7dULL, 0x652b5e69c8f7a851ULL, 0xe402e85ad8bca996ULL, 0xb00bd9b2571b5616ULL, 0x108ee75133467f7eULL, 0x890d9ff6b5e4a9aeULL, 0xbdbc5d0932326ed8ULL, 0x2cabe219b421307dULL, 0xecac054fb6919961ULL, 0xa8630850b3e120a3ULL, 0x50237f6053c66c1fULL, 0xf33229bbf4226e8eULL}, -3483295LL},
    BF768{{0x208a1fff767fb154ULL, 0xdc0efbd96f5fef67ULL, 0x7fd0f0e55d91c7ccULL, 0xd9d3095330f00e5fULL, 0xebcbfbf06736315dULL, 0x0aef8cad038138f9ULL, 0x94c965ac8eaae3c7ULL, 0x2069391c2fe8b64dULL, 0xf9716db3aa167f96ULL, 0x3fc4acdcfcdff49bULL, 0xf64372a3e9a3ec8fULL, 0xe708450f25b27986ULL}, -6966589LL},
    BF768{{0xb1b0b15e7e7f39c0ULL, 0x8a6befdca0ddca78ULL, 0x8d146fe938295d74ULL, 0x2914f37a66b30f0fULL, 0x4f5bbfe970ab06acULL, 0xa3b527dcef21ef55ULL, 0xcba67b06db7ef117ULL, 0x6ae3227f422decc1ULL, 0x8fef4a4e92797fc0ULL, 0x581ed04f436faed8ULL, 0xced72f3a6e270b32ULL, 0xd07fece5b99b9db0ULL}, -13933177LL},
    BF768{{0x57e42c71aec4c8c5ULL, 0x8b41b4d35578f8bfULL, 0x1bc85226fc602726ULL, 0x34ff8aae8356271eULL, 0xde59e2473c6bafb8ULL, 0x2883cc92bd99caa6ULL, 0x65a9adc4b5997bc7ULL, 0x031d84abe93601e0ULL, 0xfdd93864ed0ff5cdULL, 0x9c87cd6a054df827ULL, 0x47434a707b36c936ULL, 0xa9d020e234c36502ULL}, -27866353LL},
    BF768{{0x9470fab3f4d2b855ULL, 0x08286b8e32cdebedULL, 0xd2d5431607aaea0dULL, 0x0fcff2f5545df32bULL, 0x0f454f47d6872623ULL, 0xa3d8719a90c8a1c0ULL, 0x3fadf2ec1033edb3ULL, 0xdf524c73fba6c61fULL, 0xb56952aa2eabca3dULL, 0x6af9b938d7657503ULL, 0x65d30b482a519e33ULL, 0xe148e9403af21be6ULL}, -55732706LL},
    BF768{{0xad8f74a842e834caULL, 0xe6820b2ee7823cdaULL, 0x702d8fe779842f4bULL, 0x712f25a8dcf7eb74ULL, 0x00e40cbe77a6be66ULL, 0x14ea5d3c3dbdc811ULL, 0x7648075c735dae1aULL, 0xc4da26d7bad66e8fULL, 0xc33c22e59a8e6eefULL, 0xc57687f85d2f8ba3ULL, 0xee0032b56fd0d410ULL, 0xc6413ec6f044b8a4ULL}, -111465411LL},
    BF768{{0xbee3f34c8fc57d28ULL, 0x639410d992afd6baULL, 0xcd9fd8a25da88352ULL, 0x001ad7a0b468f2f6ULL, 0x649886e7d08769daULL, 0xde9a1f300ed6f194ULL, 0x4f520c84dffd7b99ULL, 0xb2d4fdbe908e8223ULL, 0xc678f5942a77f1bbULL, 0xf82ce6290efe214eULL, 0xb927999a85047278ULL, 0x9988fdbcac15477eULL}, -222930821LL},
    BF768{{0xe52d0b047c1990f3ULL, 0xd1ae6e975f7ae632ULL, 0x4bfe38b647399d42ULL, 0xce7283d01eba21dcULL, 0xc77951d7c264bd06ULL, 0xac85e875571eec71ULL, 0x68a675b3992e358fULL, 0x858c4560b65cbccbULL, 0xb33ba591b74fb61fULL, 0xf0531f32363d806eULL, 0x64684b3a6d019783ULL, 0xb82a1134334d7a81ULL}, -445861642LL},
    BF768{{0xc9a589f885177fe0ULL, 0xde26de1d5650c531ULL, 0xf577e6082ce8b3d2ULL, 0x0da0c57da9f3add7ULL, 0xad630cd80a4e4b46ULL, 0xf259704da4f2a0dcULL, 0xd31ae12af1e85499ULL, 0x9ea89e16c3d386c3ULL, 0x5e34625e3e6b214fULL, 0x284cc701083cc9bcULL, 0x5ed1c885cab1ea5aULL, 0x847c7fa4b0082efbULL}, -891723283LL},
    BF768{{0xd9eb5085474890e1ULL, 0xa3750fce33685f55ULL, 0xbf4fdd91a421bd69ULL, 0x52b47e5daee27d6eULL, 0x8b1e089876b66749ULL, 0x20eac8cee2bc7227ULL, 0x829f942dc107a869ULL, 0x79115b52ecfcbf14ULL, 0x3ef259a0f94c0325ULL, 0x61fe85a5efaf4abcULL, 0xbee21a0cee2e5c96ULL, 0x8921405b796f91f5ULL}, -1783446566LL},
    BF768{{0xaf802c1bafdfb053ULL, 0x02bddc1587eddfa5ULL, 0xf6036fd0b4cc96fbULL, 0x4bdeb19623c6c565ULL, 0xcd64b26dd8da01fdULL, 0xfd4f42f813aeb705ULL, 0xeb543cce64a77a01ULL, 0x0c275267917cc954ULL, 0x855903ab3fc0affaULL, 0x67c7f67619951275ULL, 0xff2105db099b2c56ULL, 0x92e936671f792cc7ULL}, -3566893132LL},
    BF768{{0x2e0eb110ea462104ULL, 0x2e265508e621c1faULL, 0xab525d2a433f322eULL, 0x0c6a7c72e89d6a85ULL, 0x51d205f4fd67b80eULL, 0x6c3841d7f5525f5cULL, 0x3524df672bc8485eULL, 0xb1f33faf5b08e4d5ULL, 0xb7a2c4e58fc650a9ULL, 0x1075fb3a682ba22bULL, 0x32aa1f1f0ecc43daULL, 0xa89dad03665a58f2ULL}, -7133786264LL},
    BF768{{0xf5fb8777bcd8ea16ULL, 0x3152504a1607b4fdULL, 0xeca78ef2e0b2a7e6ULL, 0xe1375443ca985086ULL, 0x2195910cdcf6de31ULL, 0xb925105fd90d90f6ULL, 0x3b58c37dc05d945dULL, 0xbc2308718fdaefe5ULL, 0xf7062a90048ccb3cULL, 0x8c833f34098b48d8ULL, 0x4da5f4db6e47196eULL, 0xde1ea86442df6fe1ULL}, -14267572528LL},
    BF768{{0x901ce73438638e63ULL, 0x1bcc35d805931129ULL, 0x21a2b3fc0f19a96bULL, 0x5df8ea6ba42d4165ULL, 0x96974dffb00a4de1ULL, 0xbcc944c49c6cb3e0ULL, 0xbfb35405c670202bULL, 0x070f3af0370cd13dULL, 0x137872c2ae283528ULL, 0x654c446177b87ad8ULL, 0x8e591e34b92c75f2ULL, 0xc0b92fb9ca3ef172ULL}, -28535145055LL},
    BF768{{0x6932f9747451a785ULL, 0x8ba252a4eeb714f9ULL, 0x3b29c5b51ec483e1ULL, 0xd7e7eb868acf2a66ULL, 0xde8a001146f1d226ULL, 0x72b80cb7ba543634ULL, 0x925601f7396f71a2ULL, 0x0b744646045366b6ULL, 0x46a04c68837c2915ULL, 0xbd034c243e61b536ULL, 0xd87fd675d3b5d17cULL, 0x91164d8cb2ca783dULL}, -57070290109LL},
    BF768{{0x7a4cf631df1e5101ULL, 0xe4a2cab2892726b3ULL, 0x9eb48f8ea7add6e0ULL, 0xde3e1a29a6883982ULL, 0xf38344829a3d4a7fULL, 0x3e9fbbfe89e1dd12ULL, 0x49869208a755d21bULL, 0xf2c1c347acbec895ULL, 0xc8b3084cfee7ccaaULL, 0x8fbbf3272dc06e21ULL, 0x2111dc48081e8d5aULL, 0xa4748b959c6c0fc9ULL}, -114140580218LL},
    BF768{{0xb08c10fa862390eaULL, 0x44e0def5a583a18dULL, 0x898ad2a1db50d154ULL, 0x60bd5e26e7c40217ULL, 0x2984cd47aebab54aULL, 0xa4a9478109ce988fULL, 0xd2f443e33d5e03d2ULL, 0x3491ff4d9e8e8938ULL, 0x5294ab7c2dc3a973ULL, 0xe834030f0496bafaULL, 0x9e4f0aa0855401caULL, 0xd34b0fccf8380ae9ULL}, -228281160436LL},
    BF768{{0xd48a27675ae9aab8ULL, 0x20dff5c0a3d98741ULL, 0x2aa5cfa832e1b08bULL, 0x003d7eec0d272b34ULL, 0xfb06f10dfa2cabdeULL, 0xaffb37917883060dULL, 0xbb7833759f0d69b9ULL, 0xcfaca78805591d9fULL, 0x6bc39569e65ed391ULL, 0x40eb1279996e3051ULL, 0x9b1e741fd073d65dULL, 0xae64d20e243f7c06ULL}, -456562320871LL},
    BF768{{0xb069d6d049e517e8ULL, 0x2499966568100fe9ULL, 0x11d63cb4224816e2ULL, 0x61055aa9c35d337cULL, 0x1530a74d87c58be7ULL, 0x72351b688f1ff2cdULL, 0x2db7e35e30c8f253ULL, 0xfe991a729fa36c47ULL, 0xafbdaed44709288cULL, 0xa75414e456cb3514ULL, 0x0729cefa12110eecULL, 0xed9a6a80015ba4e4ULL}, -913124641742LL},
    BF768{{0x4ac21043d65b2df8ULL, 0xf8828265bd7879baULL, 0x24e893a982cb380cULL, 0x3d28649f72f0fa10ULL, 0xaf72f8155c3b9514ULL, 0xbbb15131f7622bf6ULL, 0xb687848a4e92beb0ULL, 0x32e31c57996e2762ULL, 0x209089c6a5008244ULL, 0xc1bf460b004c347cULL, 0xd7cf99963fe7c2d1ULL, 0xdc87465550d392b1ULL}, -1826249283483LL},
    BF768{{0x9d9c6ab8f6ba2f02ULL, 0x82d3e2f4711ec9a3ULL, 0x09c8b88c7e35b8a8ULL, 0x6b8c088e1f88f31aULL, 0xd63bb79e0f246cdaULL, 0x820ad910ef6412fdULL, 0x3b5d761e54ab969fULL, 0x1325985bee6f5236ULL, 0x5bf88d88aaf94b90ULL, 0x307b7e291f76f8c8ULL, 0xdcbc03975e42bbebULL, 0xbdf8c85de439a7e8ULL}, -3652498566965LL},
    BF768{{0x6eb3bf85db70b488ULL, 0xbf85c6648b462fdbULL, 0x85592a073f4ee50cULL, 0x420f554baef89edaULL, 0xe78196a07cd6ff4dULL, 0xecd99070666b4e32ULL, 0xc40a95c5bd7edbf2ULL, 0xb83df6070199a36fULL, 0x2c8cffbf5a2f5fc5ULL, 0x7878d4394e979adbULL, 0xdccfe1bd99af1ff5ULL, 0x8cf9499f75ba28acULL}, -7304997133929LL},
    BF768{{0xdc419ec342ed93c7ULL, 0xf6b16088e1bfbbc3ULL, 0xbbf55aa953413816ULL, 0xcf79002b25c9e6e8ULL, 0x9b3bb8fa36fdd026ULL, 0x45da1acd87cf5b0cULL, 0xddfe369ec38abec1ULL, 0xf47491395c35259aULL, 0x59282af20409154eULL, 0x62c44c2db5091026ULL, 0xa0bb7104fec4d1e2ULL, 0x9b43368d6c45ea2fULL}, -14609994267858LL},
    BF768{{0x860b12b921758d26ULL, 0x8acadf25a335d156ULL, 0x94acad8c3abfedd0ULL, 0xeddbf0ba889fa12cULL, 0x2f3c602ec06597b4ULL, 0x604dad63eb625c17ULL, 0xb576f33dbda9d011ULL, 0x4b93eedd430c0744ULL, 0x697a8e6dcfb67b68ULL, 0xcaedf6a9cd04bb6aULL, 0x66587bdf359c6687ULL, 0xbc54eb69b5869bf8ULL}, -29219988535716LL},
    BF768{{0x23172da2dbf4cd50ULL, 0xb73a723056293167ULL, 0x794ac3a8623b0075ULL, 0x70b22bd46d2a544aULL, 0x89414e3c8112ef46ULL, 0x5d2f6d35527a5b3aULL, 0xca4893f5dc032db8ULL, 0x5418a4d9755505e6ULL, 0x416f91885c24715eULL, 0xc38a4dce8107582dULL, 0xbcd2bd0071054f82ULL, 0x8a8cd5ee98781456ULL}, -58439977071431LL},
    BF768{{0x939607981b814920ULL, 0xd64a0113af5a3a45ULL, 0x3d71f5224e989470ULL, 0xea6cc22a73ba015eULL, 0x8c6f2c9051a637d5ULL, 0x34125ab911ed45e2ULL, 0x3f92e95045329561ULL, 0x932a2df6b660489cULL, 0x22bc1d5d2525a54eULL, 0xf617e03aa94f453eULL, 0xdcbd647617b0e2a5ULL, 0x95f8483fd83e42b6ULL}, -116879954142862LL},
    BF768{{0x6d4195ca82285310ULL, 0x0385b7a97821d4ccULL, 0xd2af6d558f0a589fULL, 0xe8482ecab75bc98eULL, 0xf75bb4854168f8afULL, 0x9a64830f73757792ULL, 0x459523b52c15998aULL, 0x6cdf468e3c8c8365ULL, 0x5da8db27d3a89954ULL, 0x5e5a8ce4f65cf5acULL, 0x9429ef908121ff67ULL, 0xafb5e9ccc39ed7b2ULL}, -233759908285724LL},
    BF768{{0x9daf4c35b3405b54ULL, 0x42843b78ba386ecbULL, 0x14a21c0a6f1420cdULL, 0xa76996304f30a3c8ULL, 0x7118ef4ef17ac80fULL, 0x499007ae346b4a44ULL, 0x1d2c060445e78143ULL, 0x960fabd0fee0db3fULL, 0x904ac23d5d9d612dULL, 0xafa803e52d8ba476ULL, 0x50ba1c9b9f644d95ULL, 0xf1346dd4c90c52c5ULL}, -467519816571448LL},
    BF768{{0x5a573a6081b8bd28ULL, 0xa9a9f3c6a706c561ULL, 0xbc2d466b0e1438e6ULL, 0x10f0ec5f6a590befULL, 0x2350a1d59011f806ULL, 0xfc4e16c0c80f92c0ULL, 0xf65913aa56d79fb4ULL, 0x72567b41b2a027feULL, 0x423bcc8540d7f1aeULL, 0x62d6b121d5595b3bULL, 0x3af0ad9687f6547aULL, 0xe343c1877019c4ebULL}, -935039633142895LL},
    BF768{{0xf4403218990578b4ULL, 0x9417dc617af65eefULL, 0xeb0bd9a6731f0f22ULL, 0x20b8af73a0562d2eULL, 0x1407004c2ca7b69aULL, 0x106e38e6dfd6338cULL, 0x0f4893253a5553c2ULL, 0xa22ef77637ddbcffULL, 0x6647e66693e9c87dULL, 0x802358233922fb53ULL, 0x84d69bb0c27b37d1ULL, 0xc9c13b250fffdf64ULL}, -1870079266285789LL},
    BF768{{0xb13483ee9d763092ULL, 0x776bd19d39f7ebbaULL, 0xcfc18394d2b3b7f6ULL, 0x6b302bc7e6ca65dbULL, 0xc4582d605e4c0ee3ULL, 0x63ad1c7b2258d9d3ULL, 0x128a6f26f3520dfaULL, 0x26e0fb7fa6204586ULL, 0x858478ca1c13b017ULL, 0xf936e4b6d8548cb2ULL, 0x40183048387946dcULL, 0x9f0100ba6eac0758ULL}, -3740158532571577LL},
    BF768{{0xd4de3237a458506fULL, 0xca76d5f795f5fddeULL, 0x1ab4f3f573d88d01ULL, 0xd327640b5e551a1fULL, 0x809a29be09164014ULL, 0xd5e57878d332e161ULL, 0x0cb74b72efc49318ULL, 0x051c591516ea578eULL, 0x2a81a6d35412632dULL, 0x00d8ed55aa50a16eULL, 0x604304a1df7c37afULL, 0xc5847dd12dde2c79ULL}, -7480317065143154LL},
    BF768{{0xeb83cfb4253bac4fULL, 0x4dd3f6cae397204aULL, 0xb9b0ddcd37b91104ULL, 0x60e845e28313f337ULL, 0x3633817ecebc23fbULL, 0x32e8c5359d6af3c7ULL, 0x87ab090efe9d847cULL, 0x936ee09e7e94dfadULL, 0x1ec060f3efa1c701ULL, 0x1970316eb7410b51ULL, 0x8fbd6ce25eebc0dbULL, 0x98652e35ee252f47ULL}, -14960634130286307LL},
    BF768{{0xf9c4771617c0f84cULL, 0xee262cc2b29ebfa3ULL, 0x7514d67faa8adec0ULL, 0x1e944c39c74413c4ULL, 0xf50067acc7a66facULL, 0x01a5b209048a78bbULL, 0x8936e5d3addea9b1ULL, 0x6c6e38b7918ab2f5ULL, 0x51819818f5442c04ULL, 0xbb68c01d14099b00ULL, 0x3e29a2bc2b2cd1c2ULL, 0xb5709dbb1362fcdcULL}, -29921268260572614LL},
    BF768{{0x1041875b6282043bULL, 0xb14a8b3b592960a1ULL, 0x60db3fa284a9e8e4ULL, 0xff8ce1551fdc8587ULL, 0xe25f0ed3601f5dc2ULL, 0xea024698badaf655ULL, 0x7f5ab6479d12640bULL, 0xe6b6d5180c2cbe0dULL, 0x8ced04d22057b0e6ULL, 0x59ad77241dfe9deeULL, 0x6ed8aa5d9fbdd196ULL, 0x80987094ee49eea9ULL}, -59842536521145227LL},
    BF768{{0xdd1d6c2261b392afULL, 0xec84805637302d33ULL, 0x438449980fbe6f6eULL, 0xe0ee8c59be978a41ULL, 0x9aae8791085fb7a4ULL, 0xb14afb725a247626ULL, 0xd4c3da8b6bb17635ULL, 0x0e6483faf33db04dULL, 0x18e8d090c00ebf80ULL, 0x58aba7a0ce5171acULL, 0xd8541b55677bf337ULL, 0x813196b5a14f1b33ULL}, -119685073042290454LL},
    BF768{{0xbb770372a2c15ec8ULL, 0x945854dd06834e83ULL, 0x013e16e17263c549ULL, 0x5597e390de8df480ULL, 0x3cb09b1d775d22a2ULL, 0xdd28c6701ec148d2ULL, 0x68b39ced8556ad6cULL, 0xa97ded745780796aULL, 0xe28a2ed0ca7087ebULL, 0xd398e1b7e543ed14ULL, 0xba7eca7405e11a0cULL, 0x826606fc2da5a731ULL}, -239370146084580908LL},
    BF768{{0x963e501f08e056c8ULL, 0x6c37d2a172ad194eULL, 0xaac95ee24a9b3c0dULL, 0xdd665c3d726107cfULL, 0xee4a264a8b5e3b58ULL, 0xb1b4495cec95a6caULL, 0x901f1a95b02863f4ULL, 0xedc3354e05426882ULL, 0x3b2a6da1d903b6d8ULL, 0x0b5bb549d9cc30d3ULL, 0xce49128968cc7040ULL, 0x84d78f835f02d0baULL}, -478740292169161816LL},
    BF768{{0xbd6e01ef4707de75ULL, 0x0e1ade260ddf8f62ULL, 0xb08e225431da165fULL, 0x8e1c6124c300c7aaULL, 0xf561644499b8f311ULL, 0x3b6ad3b8fea2e9a5ULL, 0xc323dc6872a04396ULL, 0xa393cc555f6f3037ULL, 0x6c9ae3e2873fe440ULL, 0x54c2b8ca80a48af2ULL, 0x87ae84e45529c693ULL, 0x89de0303b2310b15ULL}, -957480584338323632LL},
    BF768{{0xf99418b193217dbcULL, 0x9383729045c7166fULL, 0xef29a68b81edc687ULL, 0x4d1ca6f1981ddb61ULL, 0x45d2cfc0a16d97b1ULL, 0xf3f6af51fd528a85ULL, 0x3b373256a44ec3ceULL, 0xa842135a4558435aULL, 0x0e7fbec612869af3ULL, 0x035e59fbfa5dbd11ULL, 0x28023ad2a78cbed8ULL, 0x947ebf865e55424eULL}, -1914961168676647264LL},
    BF768{{0x868d2308fa0ef9dcULL, 0x014a39290129e223ULL, 0x20f946b46a9882c4ULL, 0xff0b4bf71026bbd9ULL, 0xa8a27b95d6081f1bULL, 0x321aeef2f7e8bce4ULL, 0x429b53a005cf7e2fULL, 0x927194341479a07eULL, 0xc8bd56e6481f8177ULL, 0xbb0ca1ba2ba9f2f1ULL, 0x804d71a25b505dd8ULL, 0xac459868e9426fc3ULL}, -3829922337353294528LL},
}};

inline int cmp_bf768(const BF768& a, const BF768& b) noexcept {
    if (a.exp != b.exp) {
        return (a.exp < b.exp) ? -1 : 1;
    }
    for (int i = 11; i >= 0; --i) {
        if (a.mant[static_cast<size_t>(i)] != b.mant[static_cast<size_t>(i)]) {
            return (a.mant[static_cast<size_t>(i)] < b.mant[static_cast<size_t>(i)]) ? -1 : 1;
        }
    }
    return 0;
}

inline void add_ulp_at_bit(BF768& x, u32 bit_pos) noexcept {
    const u32 word = bit_pos / 64U;
    const u32 bit = bit_pos % 64U;
    u64 carry = 1ULL << bit;
    for (u32 i = word; i < 12U && carry != 0ULL; ++i) {
        const u128 s = static_cast<u128>(x.mant[i]) + static_cast<u128>(carry);
        x.mant[i] = static_cast<u64>(s);
        carry = static_cast<u64>(s >> 64U);
    }
    if (carry != 0ULL) {
        // Carry out of bit 767: shift right by 1 and increment exponent.
        for (u32 i = 0; i < 11U; ++i) {
            x.mant[i] = (x.mant[i] >> 1U) | (x.mant[i + 1] << 63U);
        }
        x.mant[11] = (x.mant[11] >> 1U) | 0x8000000000000000ULL;
        ++x.exp;
    }
}

template <bool RoundUp>
inline BF768 mul_bf768(const BF768& a, const BF768& b) noexcept {
    std::array<u64, 24> prod{};
    for (size_t i = 0; i < 12; ++i) {
        const u128 ai = static_cast<u128>(a.mant[i]);
        u128 carry = 0;
        for (size_t j = 0; j < 12; ++j) {
            const u128 cur = static_cast<u128>(prod[i + j]) +
                             ai * static_cast<u128>(b.mant[j]) + carry;
            prod[i + j] = static_cast<u64>(cur);
            carry = cur >> 64U;
        }
        prod[i + 12] += static_cast<u64>(carry);
    }

    BF768 out{};
    bool sticky = false;
    if ((prod[23] >> 63U) != 0ULL) {
        out.exp = a.exp + b.exp + 1LL;
        for (size_t i = 0; i < 12; ++i) {
            out.mant[i] = prod[12 + i];
        }
        if constexpr (RoundUp) {
            for (size_t i = 0; i < 12; ++i) {
                if (prod[i] != 0ULL) {
                    sticky = true;
                    break;
                }
            }
        }
    } else {
        out.exp = a.exp + b.exp;
        for (size_t i = 0; i < 12; ++i) {
            out.mant[i] = (prod[12 + i] << 1U) | (prod[11 + i] >> 63U);
        }
        if constexpr (RoundUp) {
            if ((prod[11] & 0x7fffffffffffffffULL) != 0ULL) {
                sticky = true;
            } else {
                for (size_t i = 0; i < 11; ++i) {
                    if (prod[i] != 0ULL) {
                        sticky = true;
                        break;
                    }
                }
            }
        }
    }

    if constexpr (RoundUp) {
        if (sticky) {
            add_ulp_at_bit(out, 0U);
        }
    }
    return out;
}

inline BF768 bf768_from_u128(u128 v) noexcept {
    BF768 out{};
    const u64 hi = static_cast<u64>(v >> 64U);
    const u64 lo = static_cast<u64>(v);
    if (hi != 0ULL) {
        const u32 lz = static_cast<u32>(std::countl_zero(hi));
        out.exp = static_cast<i64>(127U - lz);
        if (lz == 0U) {
            out.mant[11] = hi;
            out.mant[10] = lo;
        } else {
            out.mant[11] = (hi << lz) | (lo >> (64U - lz));
            out.mant[10] = lo << lz;
        }
    } else {
        const u32 lz = static_cast<u32>(std::countl_zero(lo));
        out.exp = static_cast<i64>(63U - lz);
        out.mant[11] = lo << lz;
    }
    return out;
}

inline u128 round_bf_to_u128(const BF768& bf) {
    if (bf.exp < -1LL || bf.exp > 125LL) {
        throw std::logic_error("sci61 scaled exponent out of valid u128 rounding range");
    }
    if (bf.exp == -1LL) {
        bool sticky = (bf.mant[11] & 0x7fffffffffffffffULL) != 0ULL;
        for (size_t i = 0; i < 11 && !sticky; ++i) {
            if (bf.mant[i] != 0ULL) {
                sticky = true;
            }
        }
        // int_part == 0 (even), half_bit == 1 -> rounds up iff strictly > 0.5
        return sticky ? u128(1) : u128(0);
    }

    const u32 shift = static_cast<u32>(767LL - bf.exp);  // in [642, 767]
    const u32 word_idx = shift / 64U;                    // 10 or 11
    const u32 bit_idx = shift % 64U;

    u128 int_part = 0;
    if (word_idx == 11U) {
        int_part = static_cast<u128>(bf.mant[11] >> bit_idx);
    } else {
        if (bit_idx == 0U) {
            int_part = (static_cast<u128>(bf.mant[11]) << 64U) | static_cast<u128>(bf.mant[10]);
        } else {
            int_part = (static_cast<u128>(bf.mant[11]) << (64U - bit_idx)) |
                       static_cast<u128>(bf.mant[10] >> bit_idx);
        }
    }

    const u32 half_pos = shift - 1U;
    const u32 hw = half_pos / 64U;
    const u32 hb = half_pos % 64U;
    const bool half_bit = ((bf.mant[hw] >> hb) & 1ULL) != 0ULL;

    bool sticky = false;
    if (hb > 0U && (bf.mant[hw] & ((1ULL << hb) - 1ULL)) != 0ULL) {
        sticky = true;
    }
    for (u32 i = 0; i < hw && !sticky; ++i) {
        if (bf.mant[i] != 0ULL) {
            sticky = true;
        }
    }

    const bool round_up = half_bit && (sticky || ((int_part & u128(1)) != 0));
    return int_part + (round_up ? u128(1) : u128(0));
}

inline constexpr u64 MAX_EXACT_MIDPOINT_SHIFT10 = 512ULL;
inline constexpr size_t EXACT_MIDPOINT_STACK_WORDS = 32U;

inline int cmp_bf768_to_half_int(const BF768& x, u128 m) noexcept {
    BF768 half_int = bf768_from_u128((m << 1U) | u128(1));
    --half_int.exp;
    return cmp_bf768(x, half_int);
}

inline int compare_exact_midpoint(const u64* top_limbs,
                                  size_t top_len,
                                  u64 skipped_limbs,
                                  u128 m,
                                  u64 shift10,
                                  bool add_max_skipped) noexcept {
    // Compare 2 * X_cand against (2 * m + 1) * 10^shift10 using fixed stack storage.
    std::array<u64, EXACT_MIDPOINT_STACK_WORDS> lhs{};
    u64 carry = 0ULL;
    if (add_max_skipped && skipped_limbs > 0ULL) {
        lhs[0] = ~1ULL;
        for (u64 i = 1ULL; i < skipped_limbs; ++i) {
            lhs[static_cast<size_t>(i)] = ~0ULL;
        }
        carry = 1ULL;
    }
    for (size_t i = 0; i < top_len; ++i) {
        lhs[static_cast<size_t>(skipped_limbs) + i] = (top_limbs[i] << 1U) | carry;
        carry = top_limbs[i] >> 63U;
    }
    size_t lhs_len = static_cast<size_t>(skipped_limbs) + top_len;
    if (carry != 0ULL) {
        lhs[lhs_len++] = carry;
    }
    while (lhs_len > 0 && lhs[lhs_len - 1] == 0ULL) {
        --lhs_len;
    }

    const u128 two_m_plus_1 = (m << 1U) | u128(1);
    std::array<u64, EXACT_MIDPOINT_STACK_WORDS> rhs{};
    rhs[0] = static_cast<u64>(two_m_plus_1);
    size_t rhs_len = 1U;
    if (static_cast<u64>(two_m_plus_1 >> 64U) != 0ULL) {
        rhs[1] = static_cast<u64>(two_m_plus_1 >> 64U);
        rhs_len = 2U;
    }
    // Multiply rhs by 10^shift10 in chunks of 10^18 (< 2^60).
    u64 rem = shift10;
    while (rem > 0ULL) {
        u64 mult = 1ULL;
        const u64 step = std::min<u64>(rem, 18ULL);
        for (u64 k = 0; k < step; ++k) {
            mult *= 10ULL;
        }
        u128 c = 0;
        for (size_t i = 0; i < rhs_len; ++i) {
            const u128 cur = static_cast<u128>(rhs[i]) * static_cast<u128>(mult) + c;
            rhs[i] = static_cast<u64>(cur);
            c = cur >> 64U;
        }
        if (c != 0) {
            rhs[rhs_len++] = static_cast<u64>(c);
        }
        rem -= step;
    }
    while (rhs_len > 0 && rhs[rhs_len - 1] == 0ULL) {
        --rhs_len;
    }

    if (lhs_len != rhs_len) {
        return (lhs_len < rhs_len) ? -1 : 1;
    }
    for (size_t i = lhs_len; i > 0; --i) {
        if (lhs[i - 1] != rhs[i - 1]) {
            return (lhs[i - 1] < rhs[i - 1]) ? -1 : 1;
        }
    }
    return 0;
}

inline std::string u128_to_dec(u128 v, int min_width) {
    std::string rev;
    rev.reserve(40);
    while (v > 0) {
        rev.push_back(static_cast<char>('0' + static_cast<unsigned>(v % 10U)));
        v /= 10U;
    }
    while (static_cast<int>(rev.size()) < min_width) {
        rev.push_back('0');
    }
    std::reverse(rev.begin(), rev.end());
    return rev;
}

}  // namespace sci61_detail

// O(1) zero-float64 61-level 768-bit scientific formatter supporting bitlen <= 2^61 and P in [1,34].
[[nodiscard]] inline std::string format_scientific_61(u64 bitlen,
                                                      const std::vector<u64>& top_limbs,
                                                      u64 skipped_limbs,
                                                      int precision) {
    if (precision < MIN_SCI_PRECISION || precision > MAX_SCI_PRECISION) {
        throw std::invalid_argument("sci61 precision must be in [1, 34]");
    }
    if (bitlen > MAX_BITLEN) {
        throw std::invalid_argument("sci61 bitlen exceeds MAX_BITLEN (2^61)");
    }
    if (bitlen == 0ULL) {
        if (!top_limbs.empty() || skipped_limbs != 0ULL) {
            throw std::invalid_argument("sci61 bitlen == 0 requires empty top_limbs");
        }
        return "0";
    }
    if (top_limbs.empty()) {
        throw std::invalid_argument("sci61 top_limbs cannot be empty when bitlen > 0");
    }

    const u64 total_limbs = (bitlen - 1ULL) / 64ULL + 1ULL;
    if (static_cast<u64>(top_limbs.size()) > total_limbs) {
        throw std::invalid_argument("sci61 top_limbs length exceeds total limbs");
    }
    const u32 expected_top_bits = static_cast<u32>(((bitlen - 1ULL) % 64ULL) + 1ULL);
    const u64 top_word = top_limbs.back();
    const u32 actual_top_bits =
        (top_word == 0ULL) ? 0U : (64U - static_cast<u32>(std::countl_zero(top_word)));
    if (actual_top_bits != expected_top_bits) {
        throw std::invalid_argument("sci61 top limb bit length does not match bitlen");
    }

    const size_t keep = std::min<size_t>(top_limbs.size(), 8);
    const size_t start = top_limbs.size() - keep;

    bool exact_in = (skipped_limbs == 0ULL) && (top_limbs.size() == total_limbs);
    if (exact_in && start > 0) {
        for (size_t i = 0; i < start; ++i) {
            if (top_limbs[i] != 0ULL) {
                exact_in = false;
                break;
            }
        }
    }

    using namespace sci61_detail;

    // Pack top <= 8 limbs into normalized BF768 enclosure [x_lo, x_hi].
    BF768 x_lo{};
    x_lo.exp = static_cast<i64>(bitlen - 1ULL);
    const u32 lshift = 64U - actual_top_bits;  // in [0, 63]
    for (size_t i = 0; i < keep; ++i) {
        x_lo.mant[12 - keep + i] = top_limbs[start + i];
    }
    if (lshift > 0U) {
        for (size_t i = 11; i > 0; --i) {
            x_lo.mant[i] = (x_lo.mant[i] << lshift) | (x_lo.mant[i - 1] >> (64U - lshift));
        }
        x_lo.mant[0] <<= lshift;
    }

    BF768 x_hi = x_lo;
    if (!exact_in) {
        const u32 ulp_bit = static_cast<u32>((12 - keep) * 64 + lshift);
        add_ulp_at_bit(x_hi, ulp_bit);
    }

    // Integer estimate e10 = floor((bitlen - 1) * log10(2)) using Q64 constant (0 float64).
    constexpr u64 LOG10_2_Q64 = 0x4d104d427de7fbccULL;
    u64 e10 = static_cast<u64>(
        (static_cast<u128>(bitlen - 1ULL) * static_cast<u128>(LOG10_2_Q64)) >> 64U);

    BF768 lo = x_lo;
    BF768 hi = x_hi;
    for (u32 j = 0; j < 61U; ++j) {
        if (((e10 >> j) & 1ULL) != 0ULL) {
            lo = mul_bf768<false>(lo, INV_POW10_LO[j]);
            hi = mul_bf768<true>(hi, INV_POW10_HI[j]);
        }
    }

    u128 pow10_pm1 = 1;
    for (int i = 1; i < precision; ++i) {
        pow10_pm1 *= 10U;
    }
    const u128 pow10_p = pow10_pm1 * 10U;
    const BF768 scale = bf768_from_u128(pow10_pm1);

    auto format_out = [&](u128 digits_val, u64 exp_val) -> std::string {
        const std::string dec = u128_to_dec(digits_val, precision);
        std::string exp_str = std::to_string(exp_val);
        if (exp_str.size() < 2) {
            exp_str.insert(exp_str.begin(), '0');
        }
        if (precision == 1) {
            return dec + "e+" + exp_str;
        }
        return dec.substr(0, 1) + "." + dec.substr(1) + "e+" + exp_str;
    };

    if (cmp_bf768(lo, BF768_TEN) >= 0) {
        lo = mul_bf768<false>(lo, INV_POW10_LO[0]);
        hi = mul_bf768<true>(hi, INV_POW10_HI[0]);
        ++e10;
    } else if (cmp_bf768(hi, BF768_TEN) >= 0) {
        // Decade straddle: lo < 10 <= hi. Valid only if both sides round identically to 1.0...e+(e10+1).
        const u128 r_lo_dec = round_bf_to_u128(mul_bf768<false>(lo, scale));
        const BF768 hi_next = mul_bf768<true>(hi, INV_POW10_HI[0]);
        const u128 r_hi_next = round_bf_to_u128(mul_bf768<true>(hi_next, scale));
        if (r_lo_dec == pow10_p && r_hi_next == pow10_pm1) {
            return format_out(pow10_pm1, e10 + 1ULL);
        }
        throw std::invalid_argument("sci61 insufficient top limbs across decade boundary");
    }

    const BF768 s_lo = mul_bf768<false>(lo, scale);
    const BF768 s_hi = mul_bf768<true>(hi, scale);

    const u128 r_lo = round_bf_to_u128(s_lo);
    const u128 r_hi = round_bf_to_u128(s_hi);
    u128 digits = r_lo;

    if (r_lo != r_hi) {
        if (r_hi < r_lo || (r_hi - r_lo) > u128(1) || e10 < static_cast<u64>(precision - 1)) {
            throw std::invalid_argument("sci61 insufficient top limbs for requested precision");
        }
        const u64 shift10 = e10 - static_cast<u64>(precision - 1);
        const u64 effective_skipped = total_limbs - static_cast<u64>(keep);
        if (shift10 > MAX_EXACT_MIDPOINT_SHIFT10 ||
            effective_skipped + static_cast<u64>(keep) + 1ULL > EXACT_MIDPOINT_STACK_WORDS) {
            if (!exact_in && e10 > 0ULL && cmp_bf768_to_half_int(s_lo, r_lo) >= 0) {
                digits = r_hi;
            } else {
                throw std::invalid_argument("sci61 interval straddles midpoint");
            }
        } else {
            const int cmp_lo = compare_exact_midpoint(
                top_limbs.data() + start, keep, effective_skipped, r_lo, shift10, false);
            if (exact_in) {
                if (cmp_lo < 0) {
                    digits = r_lo;
                } else if (cmp_lo > 0) {
                    digits = r_hi;
                } else {
                    digits = ((r_lo & u128(1)) == 0) ? r_lo : r_hi;
                }
            } else if (cmp_lo >= 0) {
                // Lower bound is >= exact midpoint; non-zero truncated lower bits break ties upward.
                digits = r_hi;
            } else {
                if (effective_skipped > 0ULL) {
                    const int cmp_hi = compare_exact_midpoint(
                        top_limbs.data() + start, keep, effective_skipped, r_lo, shift10, true);
                    if (cmp_hi < 0 || (cmp_hi == 0 && (r_lo & u128(1)) == 0)) {
                        digits = r_lo;
                    } else {
                        throw std::invalid_argument("sci61 interval straddles rounding midpoint");
                    }
                } else {
                    throw std::invalid_argument("sci61 interval straddles rounding midpoint");
                }
            }
        }
    }

    if (digits >= pow10_p) {
        digits /= 10U;
        ++e10;
    }

    return format_out(digits, e10);
}

[[nodiscard]] inline constexpr bool is_valid_merkle_chunk_bytes(u64 chunk_bytes) noexcept {
    return chunk_bytes >= MIN_MERKLE_CHUNK_BYTES && chunk_bytes <= MAX_MERKLE_CHUNK_BYTES &&
           (chunk_bytes & (chunk_bytes - 1ULL)) == 0ULL;
}

// Streaming RFC 6962 chunked Merkle tree builder with right promotion (CVE-2012-2459 immune).
class MerkleTreeBuilder {
public:
    explicit MerkleTreeBuilder(u64 chunk_bytes = DEFAULT_MERKLE_CHUNK_BYTES)
        : chunk_bytes_(chunk_bytes) {
        if (!is_valid_merkle_chunk_bytes(chunk_bytes)) {
            throw std::invalid_argument(
                "merkle_chunk_bytes must be a power of 2 in [1 MiB, 64 MiB]");
        }
    }

    // Internal test factory allowing small chunk sizes without multi-MiB allocations.
    [[nodiscard]] static MerkleTreeBuilder make_for_test_chunk_size(u64 chunk_bytes) {
        if (chunk_bytes == 0ULL) {
            throw std::invalid_argument("test chunk_bytes must be > 0");
        }
        MerkleTreeBuilder b(PrivateTag{});
        b.chunk_bytes_ = chunk_bytes;
        return b;
    }

    void update(const uint8_t* data, size_t len) {
        if (finalized_) {
            throw std::logic_error("cannot update MerkleTreeBuilder after finalize()");
        }
        if (len == 0 || data == nullptr) {
            return;
        }
        const size_t csz = static_cast<size_t>(chunk_bytes_);
        if (!buf_.empty()) {
            const size_t need = csz - buf_.size();
            const size_t take = std::min(len, need);
            buf_.insert(buf_.end(), data, data + take);
            data += take;
            len -= take;
            if (buf_.size() == csz) {
                push_leaf(hash_leaf(count_, buf_.data(), buf_.size()));
                buf_.clear();
            }
        }

        while (len >= csz) {
            push_leaf(hash_leaf(count_, data, csz));
            data += csz;
            len -= csz;
        }

        if (len > 0) {
            buf_.insert(buf_.end(), data, data + len);
        }
    }

    void update_u32_le(uint32_t v) {
        const uint8_t bytes[4] = {
            static_cast<uint8_t>(v & 0xffU),
            static_cast<uint8_t>((v >> 8U) & 0xffU),
            static_cast<uint8_t>((v >> 16U) & 0xffU),
            static_cast<uint8_t>((v >> 24U) & 0xffU),
        };
        update(bytes, 4);
    }

    void update_u64_le(u64 v) {
        const uint8_t bytes[8] = {
            static_cast<uint8_t>(v & 0xffULL),
            static_cast<uint8_t>((v >> 8U) & 0xffULL),
            static_cast<uint8_t>((v >> 16U) & 0xffULL),
            static_cast<uint8_t>((v >> 24U) & 0xffULL),
            static_cast<uint8_t>((v >> 32U) & 0xffULL),
            static_cast<uint8_t>((v >> 40U) & 0xffULL),
            static_cast<uint8_t>((v >> 48U) & 0xffULL),
            static_cast<uint8_t>((v >> 56U) & 0xffULL),
        };
        update(bytes, 8);
    }

    [[nodiscard]] std::array<uint8_t, 32> finalize() {
        if (finalized_) {
            return cached_root_;
        }
        if (!buf_.empty()) {
            push_leaf(hash_leaf(count_, buf_.data(), buf_.size()));
            buf_.clear();
            buf_.shrink_to_fit();
        }
        finalized_ = true;

        if (count_ == 0ULL) {
            Sha256 empty_h;
            cached_root_ = empty_h.finalize();
            return cached_root_;
        }

        // Fold occupied stack levels from lowest (rightmost) to highest (leftmost):
        // strict RFC 6962 right promotion without leaf duplication.
        bool has_acc = false;
        std::array<uint8_t, 32> acc{};
        for (u32 level = 0; level < 64U; ++level) {
            if (((count_ >> level) & 1ULL) == 0ULL) {
                continue;
            }
            if (!has_acc) {
                acc = stack_[level];
                has_acc = true;
            } else {
                acc = hash_node(stack_[level], acc);
            }
        }
        cached_root_ = acc;
        return cached_root_;
    }

    [[nodiscard]] u64 total_chunks() const noexcept { return count_; }
    [[nodiscard]] u64 chunk_bytes() const noexcept { return chunk_bytes_; }

    [[nodiscard]] static std::array<uint8_t, 32> hash_leaf(u64 idx,
                                                           const uint8_t* data,
                                                           size_t len) noexcept {
        Sha256 h;
        h.update("FIBTITAN-MERKLE-LEAF-V1");
        h.update_u64_le(idx);
        h.update_u64_le(static_cast<u64>(len));
        if (len > 0) {
            h.update(data, len);
        }
        return h.finalize();
    }

    [[nodiscard]] static std::array<uint8_t, 32> hash_node(
        const std::array<uint8_t, 32>& left,
        const std::array<uint8_t, 32>& right) noexcept {
        Sha256 h;
        h.update("FIBTITAN-MERKLE-NODE-V1");
        h.update(left.data(), 32);
        h.update(right.data(), 32);
        return h.finalize();
    }

private:
    struct PrivateTag {};
    explicit MerkleTreeBuilder(PrivateTag) noexcept {}

    void push_leaf(std::array<uint8_t, 32> cur) noexcept {
        u64 idx = count_;
        u32 level = 0;
        while ((idx & 1ULL) != 0ULL) {
            cur = hash_node(stack_[level], cur);
            idx >>= 1U;
            ++level;
        }
        stack_[level] = cur;
        ++count_;
    }

    u64 chunk_bytes_{DEFAULT_MERKLE_CHUNK_BYTES};
    std::array<std::array<uint8_t, 32>, 64> stack_{};
    u64 count_{0};
    std::vector<uint8_t> buf_;
    bool finalized_{false};
    std::array<uint8_t, 32> cached_root_{};
};

}  // namespace titan::common
