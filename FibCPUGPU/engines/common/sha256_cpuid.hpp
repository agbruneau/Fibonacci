#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <cstring>

#if defined(__x86_64__) || defined(_M_X64)
#include <immintrin.h>
#endif

namespace fib::common {

// -----------------------------------------------------------------------------
// SHA-256 with runtime CPUID detection of SHA-NI (__builtin_cpu_supports("sha")).
// CRITICAL POLICY: Build flags MUST NOT pass global -msha or -mavx512*.
// Only the isolated SHA-NI helper carries __attribute__((target("sha,sse4.1,ssse3"))).
// -----------------------------------------------------------------------------

namespace detail {

inline constexpr uint32_t SHA256_K[64] = {
    0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U, 0x3956c25bU, 0x59f111f1U, 0x923f82a4U,
    0xab1c5ed5U, 0xd807aa98U, 0x12835b01U, 0x243185beU, 0x550c7dc3U, 0x72be5d74U, 0x80deb1feU,
    0x9bdc06a7U, 0xc19bf174U, 0xe49b69c1U, 0xefbe4786U, 0x0fc19dc6U, 0x240ca1ccU, 0x2de92c6fU,
    0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU, 0x983e5152U, 0xa831c66dU, 0xb00327c8U, 0xbf597fc7U,
    0xc6e00bf3U, 0xd5a79147U, 0x06ca6351U, 0x14292967U, 0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU,
    0x53380d13U, 0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U, 0xa2bfe8a1U, 0xa81a664bU,
    0xc24b8b70U, 0xc76c51a3U, 0xd192e819U, 0xd6990624U, 0xf40e3585U, 0x106aa070U, 0x19a4c116U,
    0x1e376c08U, 0x2748774cU, 0x34b0bcb5U, 0x391c0cb3U, 0x4ed8aa4aU, 0x5b9cca4fU, 0x682e6ff3U,
    0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U, 0x90befffaU, 0xa4506cebU, 0xbef9a3f7U,
    0xc67178f2U,
};

[[nodiscard]] constexpr uint32_t rotr32(uint32_t x, uint32_t n) noexcept {
    return (x >> n) | (x << (32U - n));
}

[[nodiscard]] inline uint32_t load_be32(const uint8_t* p) noexcept {
    return (static_cast<uint32_t>(p[0]) << 24) | (static_cast<uint32_t>(p[1]) << 16) |
           (static_cast<uint32_t>(p[2]) << 8) | static_cast<uint32_t>(p[3]);
}

inline void store_be32(uint8_t* p, uint32_t v) noexcept {
    p[0] = static_cast<uint8_t>(v >> 24);
    p[1] = static_cast<uint8_t>(v >> 16);
    p[2] = static_cast<uint8_t>(v >> 8);
    p[3] = static_cast<uint8_t>(v);
}

inline void sha256_transform_scalar(uint32_t state[8], const uint8_t* blocks, size_t nblocks) noexcept {
    uint32_t w[64];
    for (size_t blk = 0ULL; blk < nblocks; ++blk) {
        const uint8_t* data = blocks + blk * 64ULL;
        for (size_t i = 0ULL; i < 16ULL; ++i) {
            w[i] = load_be32(data + i * 4ULL);
        }
        for (size_t i = 16ULL; i < 64ULL; ++i) {
            uint32_t s0 = rotr32(w[i - 15], 7) ^ rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
            uint32_t s1 = rotr32(w[i - 2], 17) ^ rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16] + s0 + w[i - 7] + s1;
        }
        uint32_t a = state[0], b = state[1], c = state[2], d = state[3];
        uint32_t e = state[4], f = state[5], g = state[6], h = state[7];
        for (size_t i = 0ULL; i < 64ULL; ++i) {
            uint32_t S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
            uint32_t ch = (e & f) ^ ((~e) & g);
            uint32_t temp1 = h + S1 + ch + SHA256_K[i] + w[i];
            uint32_t S0 = rotr32(a, 2) ^ rotr32(a, 13) ^ rotr32(a, 22);
            uint32_t maj = (a & b) ^ (a & c) ^ (b & c);
            uint32_t temp2 = S0 + maj;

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

#if (defined(__x86_64__) || defined(_M_X64)) && (defined(__GNUC__) || defined(__clang__))
__attribute__((target("sha,sse4.1,ssse3"), always_inline)) inline void shani_round4(
    uint32_t k0, uint32_t k1, uint32_t k2, uint32_t k3, __m128i& state0, __m128i& state1,
    __m128i& m_cur, __m128i& m_prev1, __m128i& m_next) noexcept {
    __m128i msg = _mm_add_epi32(m_cur, _mm_set_epi32(k3, k2, k1, k0));
    state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
    __m128i tmp = _mm_alignr_epi8(m_cur, m_prev1, 4);
    m_next = _mm_add_epi32(m_next, tmp);
    m_next = _mm_sha256msg2_epu32(m_next, m_cur);
    msg = _mm_shuffle_epi32(msg, 0x0E);
    state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
    m_prev1 = _mm_sha256msg1_epu32(m_prev1, m_cur);
}

__attribute__((target("sha,sse4.1,ssse3"))) inline void sha256_transform_shani(uint32_t state[8],
                                                                                 const uint8_t* blocks,
                                                                                 size_t nblocks) noexcept {
    const __m128i MASK = _mm_set_epi64x(0x0c0d0e0f08090a0bLL, 0x0405060700010203LL);
    __m128i abcd = _mm_loadu_si128(reinterpret_cast<const __m128i*>(&state[0]));
    __m128i efgh = _mm_loadu_si128(reinterpret_cast<const __m128i*>(&state[4]));
    abcd = _mm_shuffle_epi32(abcd, 0x1B);
    efgh = _mm_shuffle_epi32(efgh, 0x1B);
    __m128i state0 = _mm_unpackhi_epi64(efgh, abcd);
    __m128i state1 = _mm_unpacklo_epi64(efgh, abcd);

    for (size_t blk = 0ULL; blk < nblocks; ++blk) {
        const uint8_t* data = blocks + blk * 64ULL;
        const __m128i abef_save = state0;
        const __m128i cdgh_save = state1;

        __m128i msg0 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(data + 0)), MASK);
        __m128i msg = _mm_add_epi32(msg0, _mm_set_epi32(SHA256_K[3], SHA256_K[2], SHA256_K[1], SHA256_K[0]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        __m128i msg1 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(data + 16)), MASK);
        msg = _mm_add_epi32(msg1, _mm_set_epi32(SHA256_K[7], SHA256_K[6], SHA256_K[5], SHA256_K[4]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg0 = _mm_sha256msg1_epu32(msg0, msg1);

        __m128i msg2 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(data + 32)), MASK);
        msg = _mm_add_epi32(msg2, _mm_set_epi32(SHA256_K[11], SHA256_K[10], SHA256_K[9], SHA256_K[8]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg1 = _mm_sha256msg1_epu32(msg1, msg2);

        __m128i msg3 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(data + 48)), MASK);
        msg = _mm_add_epi32(msg3, _mm_set_epi32(SHA256_K[15], SHA256_K[14], SHA256_K[13], SHA256_K[12]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        __m128i tmp = _mm_alignr_epi8(msg3, msg2, 4);
        msg0 = _mm_add_epi32(msg0, tmp);
        msg0 = _mm_sha256msg2_epu32(msg0, msg3);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg2 = _mm_sha256msg1_epu32(msg2, msg3);

        shani_round4(SHA256_K[16], SHA256_K[17], SHA256_K[18], SHA256_K[19], state0, state1, msg0, msg3, msg1);
        shani_round4(SHA256_K[20], SHA256_K[21], SHA256_K[22], SHA256_K[23], state0, state1, msg1, msg0, msg2);
        shani_round4(SHA256_K[24], SHA256_K[25], SHA256_K[26], SHA256_K[27], state0, state1, msg2, msg1, msg3);
        shani_round4(SHA256_K[28], SHA256_K[29], SHA256_K[30], SHA256_K[31], state0, state1, msg3, msg2, msg0);

        shani_round4(SHA256_K[32], SHA256_K[33], SHA256_K[34], SHA256_K[35], state0, state1, msg0, msg3, msg1);
        shani_round4(SHA256_K[36], SHA256_K[37], SHA256_K[38], SHA256_K[39], state0, state1, msg1, msg0, msg2);
        shani_round4(SHA256_K[40], SHA256_K[41], SHA256_K[42], SHA256_K[43], state0, state1, msg2, msg1, msg3);
        shani_round4(SHA256_K[44], SHA256_K[45], SHA256_K[46], SHA256_K[47], state0, state1, msg3, msg2, msg0);
        shani_round4(SHA256_K[48], SHA256_K[49], SHA256_K[50], SHA256_K[51], state0, state1, msg0, msg3, msg1);

        // Rounds 52..55
        msg = _mm_add_epi32(msg1, _mm_set_epi32(SHA256_K[55], SHA256_K[54], SHA256_K[53], SHA256_K[52]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        tmp = _mm_alignr_epi8(msg1, msg0, 4);
        msg2 = _mm_add_epi32(msg2, tmp);
        msg2 = _mm_sha256msg2_epu32(msg2, msg1);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        // Rounds 56..59
        msg = _mm_add_epi32(msg2, _mm_set_epi32(SHA256_K[59], SHA256_K[58], SHA256_K[57], SHA256_K[56]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        tmp = _mm_alignr_epi8(msg2, msg1, 4);
        msg3 = _mm_add_epi32(msg3, tmp);
        msg3 = _mm_sha256msg2_epu32(msg3, msg2);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        // Rounds 60..63
        msg = _mm_add_epi32(msg3, _mm_set_epi32(SHA256_K[63], SHA256_K[62], SHA256_K[61], SHA256_K[60]));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        state0 = _mm_add_epi32(state0, abef_save);
        state1 = _mm_add_epi32(state1, cdgh_save);
    }

    // Unpack back to [A, B, C, D, E, F, G, H]
    __m128i res0 = _mm_unpackhi_epi64(state1, state0); // [A, B, C, D] reversed? Check!
    __m128i res1 = _mm_unpacklo_epi64(state1, state0); // [E, F, G, H]
    // Wait: state0 = [A, B, E, F] (hi64 = [A, B], lo64 = [E, F]),
    //       state1 = [C, D, G, H] (hi64 = [C, D], lo64 = [G, H]).
    // _mm_unpackhi_epi64(state1, state0) => [state1.hi, state0.hi] = [C, D, A, B]? Wait:
    // In x86 SSE2: unpackhi_epi64(a, b) = {a[64..127], b[64..127]} where lane 0 is bits 0..63!
    // Wait: _mm_set_epi32(e3, e2, e1, e0) puts e0 at [0..31], e1 at [32..63], e2 at [64..95], e3 at [96..127].
    // Let's make the lane order crystal clear with shuffles:
    //   Initially: abcd = {A, B, C, D} in memory (lane0=A, lane1=B, lane2=C, lane3=D).
    //   _mm_shuffle_epi32(abcd, 0x1B) reverses lanes: lane0=D, lane1=C, lane2=B, lane3=A.
    //   _mm_unpackhi_epi64(efgh, abcd):
    //     lane[0..63]   = efgh[64..127] = {F, E}
    //     lane[64..127] = abcd[64..127] = {B, A} -> i.e. lane0=F, lane1=E, lane2=B, lane3=A -> ABEF!
    //   _mm_unpacklo_epi64(efgh, abcd):
    //     lane[0..63]   = efgh[0..63]   = {H, G}
    //     lane[64..127] = abcd[0..63]   = {D, C} -> i.e. lane0=H, lane1=G, lane2=D, lane3=C -> CDGH!
    // So reversing the unpack:
    //   res0 = _mm_unpackhi_epi64(state1, state0) -> lane0..1 = state1[64..127]={D,C}, lane2..3 = state0[64..127]={B,A} -> DCBA!
    //   _mm_shuffle_epi32(res0, 0x1B) -> {A, B, C, D} in memory!
    //   res1 = _mm_unpacklo_epi64(state1, state0) -> lane0..1 = {H,G}, lane2..3 = {F,E} -> HGFE!
    //   _mm_shuffle_epi32(res1, 0x1B) -> {E, F, G, H} in memory!
    res0 = _mm_shuffle_epi32(res0, 0x1B);
    res1 = _mm_shuffle_epi32(res1, 0x1B);
    _mm_storeu_si128(reinterpret_cast<__m128i*>(&state[0]), res0);
    _mm_storeu_si128(reinterpret_cast<__m128i*>(&state[4]), res1);
}
#endif

} // namespace detail

[[nodiscard]] inline bool cpu_supports_shani() noexcept {
#if (defined(__x86_64__) || defined(_M_X64)) && (defined(__GNUC__) || defined(__clang__))
    static const bool supported = []() noexcept {
        __builtin_cpu_init();
        return __builtin_cpu_supports("sha") != 0 && __builtin_cpu_supports("sse4.1") != 0 &&
               __builtin_cpu_supports("ssse3") != 0;
    }();
    return supported;
#else
    return false;
#endif
}

class Sha256 {
public:
    Sha256() noexcept { reset(); }

    void reset() noexcept {
        state_[0] = 0x6a09e667U;
        state_[1] = 0xbb67ae85U;
        state_[2] = 0x3c6ef372U;
        state_[3] = 0xa54ff53aU;
        state_[4] = 0x510e527fU;
        state_[5] = 0x9b05688cU;
        state_[6] = 0x1f83d9abU;
        state_[7] = 0x5be0cd19U;
        total_bytes_ = 0ULL;
        buf_len_ = 0ULL;
        use_shani_ = cpu_supports_shani();
    }

    void force_scalar_for_test(bool scalar_only) noexcept {
        use_shani_ = !scalar_only && cpu_supports_shani();
    }

    void update(const void* data, size_t len) noexcept {
        if (len == 0ULL) {
            return;
        }
        const auto* ptr = static_cast<const uint8_t*>(data);
        total_bytes_ += static_cast<uint64_t>(len);

        if (buf_len_ > 0ULL) {
            size_t need = 64ULL - buf_len_;
            if (len < need) {
                std::memcpy(buf_ + buf_len_, ptr, len);
                buf_len_ += len;
                return;
            }
            std::memcpy(buf_ + buf_len_, ptr, need);
            compress(buf_, 1ULL);
            ptr += need;
            len -= need;
            buf_len_ = 0ULL;
        }

        size_t full_blocks = len / 64ULL;
        if (full_blocks > 0ULL) {
            compress(ptr, full_blocks);
            ptr += full_blocks * 64ULL;
            len -= full_blocks * 64ULL;
        }

        if (len > 0ULL) {
            std::memcpy(buf_, ptr, len);
            buf_len_ = len;
        }
    }

    [[nodiscard]] std::array<uint8_t, 32> final() noexcept {
        uint64_t total_bits = total_bytes_ * 8ULL;
        uint8_t pad_one = 0x80U;
        update(&pad_one, 1ULL);
        uint8_t zeros[64]{};
        if (buf_len_ > 56ULL) {
            update(zeros, 64ULL - buf_len_);
        }
        if (buf_len_ < 56ULL) {
            update(zeros, 56ULL - buf_len_);
        }
        uint8_t len_be[8];
        detail::store_be32(len_be, static_cast<uint32_t>(total_bits >> 32));
        detail::store_be32(len_be + 4, static_cast<uint32_t>(total_bits));
        // Compress directly so total_bytes_ is not incremented.
        std::memcpy(buf_ + buf_len_, len_be, 8ULL);
        compress(buf_, 1ULL);
        buf_len_ = 0ULL;

        std::array<uint8_t, 32> out{};
        for (size_t i = 0ULL; i < 8ULL; ++i) {
            detail::store_be32(out.data() + i * 4ULL, state_[i]);
        }
        return out;
    }

    [[nodiscard]] static std::array<uint8_t, 32> hash(const void* data, size_t len) noexcept {
        Sha256 h;
        h.update(data, len);
        return h.final();
    }

    [[nodiscard]] static std::array<char, 65> to_hex(const std::array<uint8_t, 32>& digest) noexcept {
        static constexpr char HEX[] = "0123456789abcdef";
        std::array<char, 65> out{};
        for (size_t i = 0ULL; i < 32ULL; ++i) {
            out[2ULL * i] = HEX[(digest[i] >> 4) & 0x0fU];
            out[2ULL * i + 1ULL] = HEX[digest[i] & 0x0fU];
        }
        out[64] = '\0';
        return out;
    }

private:
    void compress(const uint8_t* blocks, size_t nblocks) noexcept {
#if (defined(__x86_64__) || defined(_M_X64)) && (defined(__GNUC__) || defined(__clang__))
        if (use_shani_) {
            detail::sha256_transform_shani(state_, blocks, nblocks);
            return;
        }
#endif
        detail::sha256_transform_scalar(state_, blocks, nblocks);
    }

    uint32_t state_[8]{};
    uint8_t buf_[64]{};
    uint64_t total_bytes_ = 0ULL;
    size_t buf_len_ = 0ULL;
    bool use_shani_ = false;
};

} // namespace fib::common
