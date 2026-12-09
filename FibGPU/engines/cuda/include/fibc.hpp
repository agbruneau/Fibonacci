#ifndef FIBCUDA_FIBC_HPP
#define FIBCUDA_FIBC_HPP

#include <zstd.h>

#include <algorithm>
#include <array>
#include <cinttypes>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <unistd.h>
#include <vector>

#if defined(__x86_64__) && (defined(__GNUC__) || defined(__clang__)) && !defined(__CUDA_ARCH__)
#include <cpuid.h>
#include <immintrin.h>
#define FIBCUDA_HAS_X86_SHANI_DISPATCH 1
#else
#define FIBCUDA_HAS_X86_SHANI_DISPATCH 0
#endif

namespace fibcuda {

constexpr int SCI_MIN_PRECISION = 1;
constexpr int SCI_MAX_PRECISION = 34;
constexpr int SCI_DEFAULT_PRECISION = 7;
constexpr size_t SCI_BUF_CAP = 64;

__extension__ typedef unsigned __int128 u128_t;

struct Sha256Ctx {
    uint32_t state[8];
    uint64_t count;
    uint8_t buffer[64];
};

inline uint32_t rotr32(uint32_t x, unsigned int n) {
    return (x >> n) | (x << (32u - n));
}

inline constexpr uint32_t SHA256_K[64] = {
    0x428a2f98u, 0x71374491u, 0xb5c0fbcfu, 0xe9b5dba5u,
    0x3956c25bu, 0x59f111f1u, 0x923f82a4u, 0xab1c5ed5u,
    0xd807aa98u, 0x12835b01u, 0x243185beu, 0x550c7dc3u,
    0x72be5d74u, 0x80deb1feu, 0x9bdc06a7u, 0xc19bf174u,
    0xe49b69c1u, 0xefbe4786u, 0x0fc19dc6u, 0x240ca1ccu,
    0x2de92c6fu, 0x4a7484aau, 0x5cb0a9dcu, 0x76f988dau,
    0x983e5152u, 0xa831c66du, 0xb00327c8u, 0xbf597fc7u,
    0xc6e00bf3u, 0xd5a79147u, 0x06ca6351u, 0x14292967u,
    0x27b70a85u, 0x2e1b2138u, 0x4d2c6dfcu, 0x53380d13u,
    0x650a7354u, 0x766a0abbu, 0x81c2c92eu, 0x92722c85u,
    0xa2bfe8a1u, 0xa81a664bu, 0xc24b8b70u, 0xc76c51a3u,
    0xd192e819u, 0xd6990624u, 0xf40e3585u, 0x106aa070u,
    0x19a4c116u, 0x1e376c08u, 0x2748774cu, 0x34b0bcb5u,
    0x391c0cb3u, 0x4ed8aa4au, 0x5b9cca4fu, 0x682e6ff3u,
    0x748f82eeu, 0x78a5636fu, 0x84c87814u, 0x8cc70208u,
    0x90befffau, 0xa4506cebu, 0xbef9a3f7u, 0xc67178f2u
};

inline void sha256_transform_scalar(uint32_t state[8], const uint8_t block[64]) {
    uint32_t w[64];
    for (int i = 0; i < 16; ++i) {
        w[i] = (static_cast<uint32_t>(block[4 * i]) << 24) |
               (static_cast<uint32_t>(block[4 * i + 1]) << 16) |
               (static_cast<uint32_t>(block[4 * i + 2]) << 8) |
               static_cast<uint32_t>(block[4 * i + 3]);
    }
    for (int i = 16; i < 64; ++i) {
        uint32_t s0 = rotr32(w[i - 15], 7) ^ rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
        uint32_t s1 = rotr32(w[i - 2], 17) ^ rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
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

#if FIBCUDA_HAS_X86_SHANI_DISPATCH
inline bool sha256_has_shani() {
    static const bool supported = []() -> bool {
        unsigned int eax = 0u, ebx = 0u, ecx = 0u, edx = 0u;
        if (!__get_cpuid(1u, &eax, &ebx, &ecx, &edx)) {
            return false;
        }
        const bool has_ssse3 = (ecx & (1u << 9)) != 0u;
        const bool has_sse41 = (ecx & (1u << 19)) != 0u;
        if (!has_ssse3 || !has_sse41) {
            return false;
        }
        if (!__get_cpuid_count(7u, 0u, &eax, &ebx, &ecx, &edx)) {
            return false;
        }
        return (ebx & (1u << 29)) != 0u;
    }();
    return supported;
}

__attribute__((target("sha,sse4.1,ssse3")))
inline void sha256_transform_blocks_shani(uint32_t state[8], const uint8_t* data, size_t num_blocks) {
    if (num_blocks == 0u) {
        return;
    }
    const __m128i shuf_mask = _mm_set_epi64x(
        static_cast<long long>(0x0c0d0e0f08090a0bULL),
        static_cast<long long>(0x0405060700010203ULL));

    __m128i tmp = _mm_loadu_si128(reinterpret_cast<const __m128i*>(state));
    __m128i state1 = _mm_loadu_si128(reinterpret_cast<const __m128i*>(state + 4));
    tmp = _mm_shuffle_epi32(tmp, 0xB1);
    state1 = _mm_shuffle_epi32(state1, 0x1B);
    __m128i state0 = _mm_alignr_epi8(tmp, state1, 8);
    state1 = _mm_blend_epi16(state1, tmp, 0xF0);

    for (size_t blk = 0u; blk < num_blocks; ++blk) {
        const uint8_t* p = data + blk * 64u;
        const __m128i abef_save = state0;
        const __m128i cdgh_save = state1;

        __m128i msg0 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 0)), shuf_mask);
        __m128i msg = _mm_add_epi32(msg0, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 0)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        __m128i msg1 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 16)), shuf_mask);
        msg = _mm_add_epi32(msg1, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 4)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg0 = _mm_sha256msg1_epu32(msg0, msg1);

        __m128i msg2 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 32)), shuf_mask);
        msg = _mm_add_epi32(msg2, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 8)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg1 = _mm_sha256msg1_epu32(msg1, msg2);

        __m128i msg3 = _mm_shuffle_epi8(_mm_loadu_si128(reinterpret_cast<const __m128i*>(p + 48)), shuf_mask);
        msg = _mm_add_epi32(msg3, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 12)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        tmp = _mm_alignr_epi8(msg3, msg2, 4);
        msg0 = _mm_add_epi32(msg0, tmp);
        msg0 = _mm_sha256msg2_epu32(msg0, msg3);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);
        msg2 = _mm_sha256msg1_epu32(msg2, msg3);

#define FIB_SHANI_MID_STEP(CUR, NEXT, PREV0, KOFF)                                                 \
        do {                                                                                       \
            __m128i mk__ = _mm_add_epi32(                                                          \
                (CUR), _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + (KOFF))));      \
            state1 = _mm_sha256rnds2_epu32(state1, state0, mk__);                                  \
            __m128i t__ = _mm_alignr_epi8((CUR), (PREV0), 4);                                      \
            (NEXT) = _mm_add_epi32((NEXT), t__);                                                   \
            (NEXT) = _mm_sha256msg2_epu32((NEXT), (CUR));                                          \
            mk__ = _mm_shuffle_epi32(mk__, 0x0E);                                                  \
            state0 = _mm_sha256rnds2_epu32(state0, state1, mk__);                                  \
            (PREV0) = _mm_sha256msg1_epu32((PREV0), (CUR));                                        \
        } while (0)

        FIB_SHANI_MID_STEP(msg0, msg1, msg3, 16);
        FIB_SHANI_MID_STEP(msg1, msg2, msg0, 20);
        FIB_SHANI_MID_STEP(msg2, msg3, msg1, 24);
        FIB_SHANI_MID_STEP(msg3, msg0, msg2, 28);
        FIB_SHANI_MID_STEP(msg0, msg1, msg3, 32);
        FIB_SHANI_MID_STEP(msg1, msg2, msg0, 36);
        FIB_SHANI_MID_STEP(msg2, msg3, msg1, 40);
        FIB_SHANI_MID_STEP(msg3, msg0, msg2, 44);
        FIB_SHANI_MID_STEP(msg0, msg1, msg3, 48);
#undef FIB_SHANI_MID_STEP

        // Rounds 52-55
        msg = _mm_add_epi32(msg1, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 52)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        tmp = _mm_alignr_epi8(msg1, msg0, 4);
        msg2 = _mm_add_epi32(msg2, tmp);
        msg2 = _mm_sha256msg2_epu32(msg2, msg1);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        // Rounds 56-59
        msg = _mm_add_epi32(msg2, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 56)));
        state1 = _mm_sha256rnds2_epu32(state1, state0, msg);
        tmp = _mm_alignr_epi8(msg2, msg1, 4);
        msg3 = _mm_add_epi32(msg3, tmp);
        msg3 = _mm_sha256msg2_epu32(msg3, msg2);
        msg = _mm_shuffle_epi32(msg, 0x0E);
        state0 = _mm_sha256rnds2_epu32(state0, state1, msg);

        // Rounds 60-63
        msg = _mm_add_epi32(msg3, _mm_loadu_si128(reinterpret_cast<const __m128i*>(SHA256_K + 60)));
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
#endif

inline void sha256_transform_blocks(Sha256Ctx* ctx, const uint8_t* blocks, size_t num_blocks) {
    if (num_blocks == 0u) {
        return;
    }
#if FIBCUDA_HAS_X86_SHANI_DISPATCH
    if (sha256_has_shani()) {
        sha256_transform_blocks_shani(ctx->state, blocks, num_blocks);
        return;
    }
#endif
    for (size_t i = 0u; i < num_blocks; ++i) {
        sha256_transform_scalar(ctx->state, blocks + i * 64u);
    }
}

inline void sha256_transform(Sha256Ctx* ctx, const uint8_t block[64]) {
    sha256_transform_blocks(ctx, block, 1u);
}

inline void sha256_init(Sha256Ctx* ctx) {
    ctx->state[0] = 0x6a09e667u;
    ctx->state[1] = 0xbb67ae85u;
    ctx->state[2] = 0x3c6ef372u;
    ctx->state[3] = 0xa54ff53au;
    ctx->state[4] = 0x510e527fu;
    ctx->state[5] = 0x9b05688cu;
    ctx->state[6] = 0x1f83d9abu;
    ctx->state[7] = 0x5be0cd19u;
    ctx->count = 0;
}

inline void sha256_update(Sha256Ctx* ctx, const void* data, size_t len) {
    const auto* p = static_cast<const uint8_t*>(data);
    size_t idx = static_cast<size_t>(ctx->count & 63u);
    ctx->count += static_cast<uint64_t>(len);

    if (idx > 0u && len >= (64u - idx)) {
        size_t take = 64u - idx;
        std::memcpy(ctx->buffer + idx, p, take);
        sha256_transform_blocks(ctx, ctx->buffer, 1u);
        p += take;
        len -= take;
        idx = 0u;
    }
    if (len >= 64u) {
        size_t nblocks = len >> 6;
        sha256_transform_blocks(ctx, p, nblocks);
        p += nblocks << 6;
        len &= 63u;
    }
    if (len > 0u) {
        std::memcpy(ctx->buffer + idx, p, len);
    }
}

inline void sha256_final(Sha256Ctx* ctx, uint8_t digest[32]) {
    uint64_t total_bits = ctx->count * 8u;
    size_t idx = static_cast<size_t>(ctx->count & 63u);
    ctx->buffer[idx++] = 0x80u;
    if (idx > 56u) {
        std::memset(ctx->buffer + idx, 0, 64u - idx);
        sha256_transform_blocks(ctx, ctx->buffer, 1u);
        idx = 0u;
    }
    std::memset(ctx->buffer + idx, 0, 56u - idx);
    for (int i = 0; i < 8; ++i) {
        ctx->buffer[56 + i] = static_cast<uint8_t>((total_bits >> ((7 - i) * 8)) & 0xffu);
    }
    sha256_transform_blocks(ctx, ctx->buffer, 1u);
    for (int i = 0; i < 8; ++i) {
        digest[4 * i + 0] = static_cast<uint8_t>((ctx->state[i] >> 24) & 0xffu);
        digest[4 * i + 1] = static_cast<uint8_t>((ctx->state[i] >> 16) & 0xffu);
        digest[4 * i + 2] = static_cast<uint8_t>((ctx->state[i] >> 8) & 0xffu);
        digest[4 * i + 3] = static_cast<uint8_t>(ctx->state[i] & 0xffu);
    }
}

inline void sha256_hex(const uint8_t digest[32], char hex_out[65]) {
    static constexpr char hex_chars[] = "0123456789abcdef";
    for (int i = 0; i < 32; ++i) {
        hex_out[2 * i] = hex_chars[(digest[i] >> 4) & 0x0fu];
        hex_out[2 * i + 1] = hex_chars[digest[i] & 0x0fu];
    }
    hex_out[64] = '\0';
}

inline void put_u32_le(uint8_t* dst, uint32_t v) {
    dst[0] = static_cast<uint8_t>(v & 0xffu);
    dst[1] = static_cast<uint8_t>((v >> 8) & 0xffu);
    dst[2] = static_cast<uint8_t>((v >> 16) & 0xffu);
    dst[3] = static_cast<uint8_t>((v >> 24) & 0xffu);
}

inline void put_u64_le(uint8_t* dst, uint64_t v) {
    for (int i = 0; i < 8; ++i) {
        dst[i] = static_cast<uint8_t>((v >> (8 * i)) & 0xffu);
    }
}

inline uint64_t u64_bitlen(uint64_t x) {
    return (x == 0ULL) ? 0ULL : static_cast<uint64_t>(64 - __builtin_clzll(x));
}

inline uint64_t limbs_bitlen(const uint64_t* limbs, size_t num_limbs) {
    if (num_limbs == 0) {
        return 0ULL;
    }
    return static_cast<uint64_t>(num_limbs - 1) * 64ULL + u64_bitlen(limbs[num_limbs - 1]);
}

inline bool validate_canonical_limbs(uint64_t n, uint64_t bitlen, const uint64_t* limbs, size_t num_limbs) {
    if ((n == 0ULL) != (bitlen == 0ULL)) {
        return false;
    }
    if (bitlen == 0ULL) {
        return num_limbs == 0;
    }
    size_t expected_limbs = static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
    if (num_limbs != expected_limbs || num_limbs == 0 || limbs == nullptr) {
        return false;
    }
    uint64_t top = limbs[num_limbs - 1];
    if (top == 0ULL) {
        return false;
    }
    return limbs_bitlen(limbs, num_limbs) == bitlen;
}

inline void encode_fibc_header(uint8_t hdr[24], uint64_t n, uint64_t bitlen) {
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    put_u32_le(hdr + 4, 1u);
    put_u64_le(hdr + 8, n);
    put_u64_le(hdr + 16, bitlen);
}

inline constexpr size_t NTT_HOST_STAGE_BYTES = 16ULL << 20; // 16 MiB fixed staging buffer
inline constexpr size_t NTT_HOST_STAGE_LIMBS = NTT_HOST_STAGE_BYTES / sizeof(uint64_t);
static_assert(NTT_HOST_STAGE_BYTES <= (64ULL << 20), "host staging buffer must remain <= 64 MiB");
static_assert(NTT_HOST_STAGE_LIMBS >= 1024u && (NTT_HOST_STAGE_BYTES % sizeof(uint64_t)) == 0u,
              "host staging limbs must be positive multiple of 8 bytes");

inline void sha256_update_limbs_le(Sha256Ctx* ctx, const uint64_t* limbs, size_t count) {
    if (count == 0u) {
        return;
    }
#if defined(__BYTE_ORDER__) && (__BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__)
    sha256_update(ctx, limbs, count * sizeof(uint64_t));
#else
    constexpr size_t kChunkLimbs = 4096;
    uint8_t chunk[kChunkLimbs * 8u];
    size_t off = 0u;
    while (off < count) {
        size_t batch = std::min(kChunkLimbs, count - off);
        for (size_t j = 0u; j < batch; ++j) {
            put_u64_le(chunk + j * 8u, limbs[off + j]);
        }
        sha256_update(ctx, chunk, batch * 8u);
        off += batch;
    }
#endif
}

template <typename ReadChunkFn>
inline bool compute_fibc_sha256_streamed(uint64_t n, uint64_t bitlen, size_t num_limbs,
                                         ReadChunkFn read_chunk, char hex_out[65],
                                         size_t max_stage_limbs = NTT_HOST_STAGE_LIMBS) {
    if ((n == 0ULL) != (bitlen == 0ULL)) {
        return false;
    }
    if (bitlen == 0ULL) {
        if (num_limbs != 0) {
            return false;
        }
        uint8_t hdr[24];
        encode_fibc_header(hdr, n, bitlen);
        Sha256Ctx ctx{};
        sha256_init(&ctx);
        sha256_update(&ctx, hdr, sizeof(hdr));
        uint8_t digest[32];
        sha256_final(&ctx, digest);
        sha256_hex(digest, hex_out);
        return true;
    }
    size_t expected_limbs = static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
    if (num_limbs != expected_limbs || num_limbs == 0) {
        return false;
    }
    if (max_stage_limbs == 0 || max_stage_limbs > NTT_HOST_STAGE_LIMBS) {
        max_stage_limbs = NTT_HOST_STAGE_LIMBS;
    }

    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);

    Sha256Ctx ctx{};
    sha256_init(&ctx);
    sha256_update(&ctx, hdr, sizeof(hdr));

    size_t stage_cap = std::min(num_limbs, max_stage_limbs);
    std::vector<uint64_t> stage(stage_cap);

    size_t idx = 0;
    uint64_t top_limb = 0ULL;
    while (idx < num_limbs) {
        size_t take = std::min(stage_cap, num_limbs - idx);
        if (!read_chunk(idx, take, stage.data())) {
            return false;
        }
        if (idx + take == num_limbs) {
            top_limb = stage[take - 1];
        }
        sha256_update_limbs_le(&ctx, stage.data(), take);
        idx += take;
    }

    if (top_limb == 0ULL) {
        return false;
    }
    uint64_t actual_bitlen = static_cast<uint64_t>(num_limbs - 1) * 64ULL + u64_bitlen(top_limb);
    if (actual_bitlen != bitlen) {
        return false;
    }

    uint8_t digest[32];
    sha256_final(&ctx, digest);
    sha256_hex(digest, hex_out);
    return true;
}

inline bool compute_fibc_sha256(uint64_t n, uint64_t bitlen, const uint64_t* limbs, size_t num_limbs, char hex_out[65]) {
    if (!validate_canonical_limbs(n, bitlen, limbs, num_limbs)) {
        return false;
    }
    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);
    Sha256Ctx ctx{};
    sha256_init(&ctx);
    sha256_update(&ctx, hdr, sizeof(hdr));
    sha256_update_limbs_le(&ctx, limbs, num_limbs);
    uint8_t digest[32];
    sha256_final(&ctx, digest);
    sha256_hex(digest, hex_out);
    return true;
}

inline bool zstd_write_chunk(ZSTD_CCtx* cctx, FILE* fp, const void* src, size_t len,
                             uint8_t* out_buf, size_t out_cap, ZSTD_EndDirective mode) {
    ZSTD_inBuffer in = { src, len, 0 };
    bool done = false;
    do {
        ZSTD_outBuffer out = { out_buf, out_cap, 0 };
        size_t rem = ZSTD_compressStream2(cctx, &out, &in, mode);
        if (ZSTD_isError(rem)) {
            return false;
        }
        if (out.pos > 0) {
            if (std::fwrite(out_buf, 1, out.pos, fp) != out.pos) {
                return false;
            }
        }
        if (mode == ZSTD_e_end) {
            done = (rem == 0);
        } else {
            done = (in.pos == in.size);
        }
    } while (!done);
    return true;
}

inline bool write_limbs_raw_le(FILE* fp, const uint64_t* limbs, size_t count) {
    if (count == 0u) {
        return true;
    }
#if defined(__BYTE_ORDER__) && (__BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__)
    size_t nbytes = count * sizeof(uint64_t);
    return std::fwrite(limbs, 1, nbytes, fp) == nbytes;
#else
    constexpr size_t kChunkLimbs = 4096;
    uint8_t chunk[kChunkLimbs * 8u];
    size_t off = 0u;
    while (off < count) {
        size_t batch = std::min(kChunkLimbs, count - off);
        for (size_t j = 0u; j < batch; ++j) {
            put_u64_le(chunk + j * 8u, limbs[off + j]);
        }
        size_t nbytes = batch * 8u;
        if (std::fwrite(chunk, 1, nbytes, fp) != nbytes) {
            return false;
        }
        off += batch;
    }
    return true;
#endif
}

inline bool write_limbs_zstd_le(ZSTD_CCtx* cctx, FILE* fp, const uint64_t* limbs, size_t count,
                                uint8_t* out_buf, size_t out_cap, bool is_final_chunk) {
    if (count == 0u) {
        return true;
    }
#if defined(__BYTE_ORDER__) && (__BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__)
    ZSTD_EndDirective dir = is_final_chunk ? ZSTD_e_end : ZSTD_e_continue;
    return zstd_write_chunk(cctx, fp, limbs, count * sizeof(uint64_t), out_buf, out_cap, dir);
#else
    constexpr size_t kChunkLimbs = 4096;
    uint8_t chunk[kChunkLimbs * 8u];
    size_t off = 0u;
    while (off < count) {
        size_t batch = std::min(kChunkLimbs, count - off);
        for (size_t j = 0u; j < batch; ++j) {
            put_u64_le(chunk + j * 8u, limbs[off + j]);
        }
        bool is_final = is_final_chunk && (off + batch == count);
        ZSTD_EndDirective dir = is_final ? ZSTD_e_end : ZSTD_e_continue;
        if (!zstd_write_chunk(cctx, fp, chunk, batch * 8u, out_buf, out_cap, dir)) {
            return false;
        }
        off += batch;
    }
    return true;
#endif
}

template <typename ReadChunkFn>
inline bool write_fibc_file_streamed(const char* path, uint64_t n, uint64_t bitlen,
                                     size_t num_limbs, ReadChunkFn read_chunk, bool use_zstd,
                                     size_t max_stage_limbs = NTT_HOST_STAGE_LIMBS) {
    if (path == nullptr || path[0] == '\0') {
        return false;
    }
    if ((n == 0ULL) != (bitlen == 0ULL)) {
        return false;
    }
    if (bitlen == 0ULL) {
        if (num_limbs != 0) {
            return false;
        }
    } else {
        size_t expected_limbs = static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
        if (num_limbs != expected_limbs || num_limbs == 0) {
            return false;
        }
    }
    if (max_stage_limbs == 0 || max_stage_limbs > NTT_HOST_STAGE_LIMBS) {
        max_stage_limbs = NTT_HOST_STAGE_LIMBS;
    }

    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);

    FILE* fp = std::fopen(path, "wb");
    if (fp == nullptr) {
        return false;
    }

    size_t stage_cap = (num_limbs == 0) ? 1u : std::min(num_limbs, max_stage_limbs);
    std::vector<uint64_t> stage(stage_cap);
    bool ok = true;
    uint64_t top_limb = 0ULL;

    if (!use_zstd) {
        if (std::fwrite(hdr, 1, sizeof(hdr), fp) != sizeof(hdr)) {
            ok = false;
        }
        size_t idx = 0;
        while (ok && idx < num_limbs) {
            size_t take = std::min(stage_cap, num_limbs - idx);
            if (!read_chunk(idx, take, stage.data())) {
                ok = false;
                break;
            }
            if (idx + take == num_limbs) {
                top_limb = stage[take - 1];
            }
            if (!write_limbs_raw_le(fp, stage.data(), take)) {
                ok = false;
                break;
            }
            idx += take;
        }
    } else {
        size_t out_cap = ZSTD_CStreamOutSize();
        std::vector<uint8_t> out_buf(out_cap);
        ZSTD_CCtx* cctx = ZSTD_createCCtx();
        if (cctx == nullptr) {
            ok = false;
        }
        if (ok && ZSTD_isError(ZSTD_CCtx_setParameter(cctx, ZSTD_c_checksumFlag, 1))) {
            ok = false;
        }
        if (ok && num_limbs == 0) {
            ok = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf.data(), out_cap, ZSTD_e_end);
        } else if (ok) {
            ok = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf.data(), out_cap, ZSTD_e_continue);
            size_t idx = 0;
            while (ok && idx < num_limbs) {
                size_t take = std::min(stage_cap, num_limbs - idx);
                if (!read_chunk(idx, take, stage.data())) {
                    ok = false;
                    break;
                }
                bool is_final = (idx + take == num_limbs);
                if (is_final) {
                    top_limb = stage[take - 1];
                }
                ok = write_limbs_zstd_le(cctx, fp, stage.data(), take, out_buf.data(), out_cap, is_final);
                idx += take;
            }
        }
        if (cctx != nullptr) {
            ZSTD_freeCCtx(cctx);
        }
    }

    if (ok && num_limbs > 0u) {
        if (top_limb == 0ULL) {
            ok = false;
        } else {
            uint64_t actual_bitlen = static_cast<uint64_t>(num_limbs - 1) * 64ULL + u64_bitlen(top_limb);
            if (actual_bitlen != bitlen) {
                ok = false;
            }
        }
    }

    if (std::ferror(fp) != 0) {
        ok = false;
    }
    if (std::fflush(fp) != 0) {
        ok = false;
    }
    if (std::fclose(fp) != 0) {
        ok = false;
    }
    if (!ok) {
        unlink(path);
    }
    return ok;
}

inline bool write_fibc_file(const char* path, uint64_t n, uint64_t bitlen,
                            const uint64_t* limbs, size_t num_limbs, bool use_zstd) {
    if (path == nullptr || path[0] == '\0') {
        return false;
    }
    if (!validate_canonical_limbs(n, bitlen, limbs, num_limbs)) {
        return false;
    }
    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);

    FILE* fp = std::fopen(path, "wb");
    if (fp == nullptr) {
        return false;
    }
    bool ok = true;
    if (!use_zstd) {
        if (std::fwrite(hdr, 1, sizeof(hdr), fp) != sizeof(hdr) ||
            !write_limbs_raw_le(fp, limbs, num_limbs)) {
            ok = false;
        }
    } else {
        size_t out_cap = ZSTD_CStreamOutSize();
        std::vector<uint8_t> out_buf(out_cap);
        ZSTD_CCtx* cctx = ZSTD_createCCtx();
        if (cctx == nullptr || ZSTD_isError(ZSTD_CCtx_setParameter(cctx, ZSTD_c_checksumFlag, 1))) {
            ok = false;
        }
        if (ok && num_limbs == 0u) {
            ok = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf.data(), out_cap, ZSTD_e_end);
        } else if (ok) {
            ok = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf.data(), out_cap, ZSTD_e_continue) &&
                 write_limbs_zstd_le(cctx, fp, limbs, num_limbs, out_buf.data(), out_cap, true);
        }
        if (cctx != nullptr) {
            ZSTD_freeCCtx(cctx);
        }
    }
    if (std::ferror(fp) != 0) {
        ok = false;
    }
    if (std::fflush(fp) != 0) {
        ok = false;
    }
    if (std::fclose(fp) != 0) {
        ok = false;
    }
    if (!ok) {
        unlink(path);
    }
    return ok;
}

inline bool write_fibc_frame_stream(FILE* fp, uint64_t n, uint64_t bitlen,
                                    const uint64_t* limbs, size_t num_limbs) {
    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);
    if (std::fwrite(hdr, 1, sizeof(hdr), fp) != sizeof(hdr)) {
        return false;
    }
    return write_limbs_raw_le(fp, limbs, num_limbs);
}

namespace detail {

// floor(log10(2) * 2^64) = 0x4d104d427de7fbcc
inline constexpr uint64_t SCI_LOG10_TWO_FRAC64 = 0x4d104d427de7fbccULL;

inline u128_t pow10_u128_val(int k) {
    u128_t r = 1;
    for (int i = 0; i < k; ++i) {
        r *= 10;
    }
    return r;
}

inline bool format_sci_mantissa(u128_t mant, uint64_t exp10, int precision, char* out, size_t cap) {
    if (precision < SCI_MIN_PRECISION || precision > SCI_MAX_PRECISION) {
        return false;
    }
    char digits[40];
    for (int i = precision - 1; i >= 0; --i) {
        digits[i] = static_cast<char>('0' + static_cast<int>(mant % 10));
        mant /= 10;
    }
    digits[precision] = '\0';

    int written = (precision == 1)
        ? std::snprintf(out, cap, "%ce+%02" PRIu64, digits[0], exp10)
        : std::snprintf(out, cap, "%c.%se+%02" PRIu64, digits[0], digits + 1, exp10);
    return written > 0 && static_cast<size_t>(written) < cap;
}

inline bool format_sci_u128(u128_t val, int precision, char* out, size_t cap) {
    if (val == 0) {
        if (cap < 2u) {
            return false;
        }
        out[0] = '0';
        out[1] = '\0';
        return true;
    }
    int e = 0;
    u128_t p10 = 1;
    while (e < 38 && p10 <= val / 10) {
        p10 *= 10;
        ++e;
    }
    uint64_t exp10 = static_cast<uint64_t>(e);
    if (e + 1 <= precision) {
        return format_sci_mantissa(val * pow10_u128_val(precision - 1 - e), exp10, precision, out, cap);
    }
    u128_t div = pow10_u128_val(e + 1 - precision);
    u128_t q = val / div;
    u128_t r = val % div;
    u128_t twice_r = r << 1;
    if (twice_r > div || (twice_r == div && (q & 1) != 0)) {
        q += 1;
    }
    if (q == pow10_u128_val(precision)) {
        q = pow10_u128_val(precision - 1);
        ++exp10;
    }
    return format_sci_mantissa(q, exp10, precision, out, cap);
}

struct Pow10TableEntry {
    uint64_t mant[10]; // 640-bit normalized mantissa (floor)
    int64_t exp2;
    bool exact;
};

// Static 10^(2^j) table for j in [0, 39] at 640-bit normalized precision.
inline constexpr Pow10TableEntry POW10_2J_TABLE[40] = {
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0xa000000000000000ULL}, 4LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0xc800000000000000ULL}, 7LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x9c40000000000000ULL}, 14LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0xbebc200000000000ULL}, 27LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x8e1bc9bf04000000ULL}, 54LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0xf020000000000000ULL, 0x9dc5ada82b70b59dULL}, 107LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x50f8080000000000ULL, 0x3cbf6b71c76b25fbULL, 0xc2781f49ffcfa6d5ULL}, 213LL, true},
    {{0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x0000000000000000ULL, 0x424ba54f80400000ULL, 0x0bc3c54e3f40f7e6ULL, 0x0234f3fd7b08dd39ULL, 0xc66f336c36b10137ULL, 0x93ba47c980e98cdfULL}, 426LL, true},
    {{0xcf80200000000000ULL, 0x33ee57da70eb7305ULL, 0xca18c242a5f0fb1bULL, 0xbb01f9e94dce0d7bULL, 0xccd604d64e2ddab2ULL, 0x5a6b43a2a6c495b8ULL, 0xae780c7fea81c788ULL, 0x851e4cbf3de2f98aULL, 0xddbb901b98feeab7ULL, 0xaa7eebfb9df9de8dULL}, 851LL, true},
    {{0x9994e2bd75fd1f6dULL, 0x261fe034af3fe38aULL, 0x07cafb1af42d48c9ULL, 0x549d5d6f25948477ULL, 0x74a24bbae09b3399ULL, 0x0b9a1d7d634df2d8ULL, 0x422d38ea3584cde4ULL, 0x9c6583981d134cbaULL, 0xcc655c54bc5058f8ULL, 0xe319a0aea60e91c6ULL}, 1701LL, false},
    {{0x5480643ee80d7eaaULL, 0x52a22f1246e7f13bULL, 0xd78016e010459004ULL, 0x8187a351927d3cc8ULL, 0x4a9cf154d24daa37ULL, 0x253069a5c329f9afULL, 0xd6f4b6d27bd1c61cULL, 0x526b988275249b0fULL, 0x650d3d28f18b50ceULL, 0xc976758681750c17ULL}, 3402LL, false},
    {{0x53b7d77cd8c6be71ULL, 0x836230af908b40a7ULL, 0x22771e50f30278c9ULL, 0x928e61d08e2d6942ULL, 0x1b93cf2ee5ca6f7eULL, 0x8b21c11eb962b1b6ULL, 0x77154ce2bcba1964ULL, 0x6a3197bbebe3034fULL, 0xa74d28ce329ace52ULL, 0x9e8b3b5dc53d5de4ULL}, 6804LL, false},
    {{0x50376d8dc86bf968ULL, 0x427aba16a9ee9d72ULL, 0x8092c808df0f983aULL, 0x2db0d164ea315c84ULL, 0xea38aac7e917a569ULL, 0xfff0d1d2e18469b1ULL, 0xdd5cf7c945f22a3fULL, 0x65761fb2444e2267ULL, 0xc94c153f804a4a92ULL, 0xc46052028a20979aULL}, 13607LL, false},
    {{0x479adb9c174df73fULL, 0x441cd8b0460d2abfULL, 0x35fbdab262df61c0ULL, 0xd54759925092b445ULL, 0x0c3f77471b93102aULL, 0x98ab274a132284c8ULL, 0x412e0901a7bb6c7dULL, 0x072b211aceb5055eULL, 0x0c7c2892305f4e12ULL, 0x96a3a1d17faf211aULL}, 27214LL, false},
    {{0x9c5cbbb6d014e5bcULL, 0xdf384b6dad804ce9ULL, 0xbf9b9037ac0f1c00ULL, 0x9984733ae85f4836ULL, 0x2b5b0598d235b819ULL, 0xa23cb61d4e761864ULL, 0x7c4f561e933c14d4ULL, 0xeea4a43b2888144aULL, 0x6226e1134dc6c888ULL, 0xb1485471f16603b5ULL}, 54427LL, false},
    {{0x963c29b9655554e3ULL, 0xa48e089a8b707cbcULL, 0x4b807ea36d1934f3ULL, 0x3dd8ece4f5b52fd5ULL, 0x962356cdefe0ea0fULL, 0x26ff6a4c606cf3f9ULL, 0x00ba376f07afc6c5ULL, 0xa3a3210f13afdf93ULL, 0xb3c1068fdbaa558bULL, 0xf58a326a5783a749ULL}, 108853LL, false},
    {{0xb0062e3592d64529ULL, 0x6756a3ee7e4e2d09ULL, 0xb97d115cc45c39a9ULL, 0x0b783161dd0b904dULL, 0x3113f680b5b060fbULL, 0x50d4a3d75514e6a8ULL, 0x0c03d8b3134c5b9eULL, 0x4ba19289c718ebe1ULL, 0x71cf55536ae2e412ULL, 0xeb81cf19f0160e7fULL}, 217706LL, false},
    {{0xf334f95124a39f9fULL, 0xe369ffacc898cdbbULL, 0x9410500921eeea49ULL, 0x32d368da6306f6a1ULL, 0x4f411a904733b27cULL, 0xbd165810b2181f41ULL, 0x741442da159de9aaULL, 0x1cd54215cfa3bc72ULL, 0x084da5a21ee8580dULL, 0xd8a7940bfe7769bdULL}, 435412LL, false},
    {{0x5598677b58137885ULL, 0x5fb0ea88970c18dcULL, 0xc8822f58eefba841ULL, 0x9143c3d1af4579caULL, 0xa5943f6f1d015a17ULL, 0x2ec9e02d62d75239ULL, 0xd391e3b3292701d8ULL, 0xf662839762ea5dc8ULL, 0xe01ab22ec1c080a6ULL, 0xb75b3786baad6104ULL}, 870824LL, false},
    {{0xc71d6a88c7b858e2ULL, 0xcf1a37e0a1f03a55ULL, 0xe34e191a63b1e4bbULL, 0x3e81dd8c2758db81ULL, 0x68bc4862ab1856edULL, 0x11aa6e24412496d1ULL, 0x75dd3ccda6e2ff6cULL, 0x7c8bc2d930803234ULL, 0x672f8d86f5c3f7eaULL, 0x835389e324b7c316ULL}, 1741648LL, false},
    {{0xa666d1a03de9f3c0ULL, 0x9df15f751bc80ea0ULL, 0x0074c8e46b9db55bULL, 0xe40df3c2526cae95ULL, 0x6767b837c3c3e5d9ULL, 0x0e41438b846cf140ULL, 0x7e8105a1f75b0e54ULL, 0xf3b04ad448277f26ULL, 0x802f75412922cc45ULL, 0x86bd34c256458f50ULL}, 3483295LL, false},
    {{0xdc079f00ed6f386bULL, 0x7f38acc7078dc70cULL, 0x59f471f1ad14d2e6ULL, 0xe19d87267c4b7a13ULL, 0x88fcb770db846df6ULL, 0x47f429b123707f60ULL, 0xb3b65c47342a13acULL, 0x6b770ccd9d7b65fcULL, 0x078f5c33212ebf2bULL, 0x8dd53e24c84776a2ULL}, 6966589LL, false},
    {{0x409d6f0c3198123dULL, 0xc387033a3c293cc5ULL, 0x588079f28d0af0cbULL, 0xfa386d0af11d0c68ULL, 0xf4ff9d2c44c50ee1ULL, 0x9b001e726b550358ULL, 0x1fc7f1037c41ec5aULL, 0x5e7e637731b66934ULL, 0xe8682d57028ebfddULL, 0x9d293029f9d3abcaULL}, 13933177LL, false},
    {{0x87b8e6579b639eacULL, 0xea49e7fde88e5325ULL, 0x1a89ca24d4786d41ULL, 0x0c571ef435334429ULL, 0x684028b47ee0c458ULL, 0x52a08399ffad5af9ULL, 0x9d7096c7f5931eebULL, 0x31b4e55be541c7d7ULL, 0x842994ac3a7f0e40ULL, 0xc0f71767e5ded62aULL}, 27866353LL, false},
    {{0x621e00b449f49d44ULL, 0xffe7d944047e47e1ULL, 0xb30c4444502715faULL, 0x8a40a3d6044483fcULL, 0xc045f4d8fa7ff98cULL, 0x364b6bd006db10e5ULL, 0xa1d21c01ca6076f8ULL, 0xd308a9f0af9b56fcULL, 0xde7dce55439ec3c6ULL, 0x9173919a056faab9ULL}, 55732706LL, false},
    {{0x01807898445f265eULL, 0x9de9c078f1d4ff54ULL, 0xba7ef850a72b6da7ULL, 0x804f9e0c5a42624eULL, 0x1da16fe506a7306cULL, 0xd2ecae6514bb34f6ULL, 0xc422ed863a96818bULL, 0x0099d93c6a2fe470ULL, 0xf5cbd79dd8115a6aULL, 0xa5483e393ab27119ULL}, 111465411LL, false},
    {{0x857f7551cd9c6bbaULL, 0xb647780de1259d42ULL, 0x279cc021258cb477ULL, 0x8badea86647ba39fULL, 0xd1561913fe3da96dULL, 0x5839ce368db52090ULL, 0xd5f4fe90080dd45dULL, 0xbefbb783ddfb4c63ULL, 0x6a4e9db45ff0f81aULL, 0xd56c6931a9f59ec9ULL}, 222930821LL, false},
    {{0xcdd2b02550554ed9ULL, 0xe778184da04488c5ULL, 0x0adfcd7af0ea60e6ULL, 0x561f60b04588f306ULL, 0x768f949e024fb446ULL, 0x629cf4999c039dd5ULL, 0xa6043f2e7ba187d1ULL, 0x665437e408132aa3ULL, 0x21f6be61a5acca51ULL, 0xb1ed94f591f3e887ULL}, 445861642LL, false},
    {{0x445bc4a83dd2412fULL, 0xd64a76c9e1c5aa86ULL, 0xeb737589d14fc36cULL, 0xddd67f3b8b6a9e60ULL, 0x44a1bfeb8bbb0175ULL, 0xcbd754569def6812ULL, 0x4014370b697ce650ULL, 0x577dc17bc51d745eULL, 0x38333bb05d10664cULL, 0xf754c8f17260c2f4ULL}, 891723283LL, false},
    {{0x7f3cdc0a7ec76939ULL, 0x307cb60debde2e42ULL, 0x10e7b8ae6f1df364ULL, 0x75ac979fb35e7454ULL, 0x7e0f09378e275e77ULL, 0xa909d876599eccaaULL, 0xee5e8ee9e9083227ULL, 0xf745eb5a01133b5dULL, 0xf29eb8a3aabb8161ULL, 0xeef4b7d666e3ee22ULL}, 1783446566LL, false},
    {{0x2a027a8d4499af15ULL, 0x88ef1a23dc57c310ULL, 0x4e3ac7f911bcdd16ULL, 0x2b928810220c2dadULL, 0x8f050dca66b87e49ULL, 0xb11195d542fcd1c1ULL, 0x3b036dc9b508146aULL, 0xa4b3c640be17a887ULL, 0xfaa023e0df9e8a3cULL, 0xdf0befc19c082bf0ULL}, 3566893132LL, false},
    {{0x842a29db3b2acb1fULL, 0xfd1bd3cc10a75193ULL, 0xa9c1487d8f25d0a7ULL, 0x56e82c1fe3ebe9d3ULL, 0xd69a36e4ce2c1ca5ULL, 0x095c6a4f21ac4773ULL, 0x123eede42db37f11ULL, 0xb79633350314c2f0ULL, 0x80d0b3663b6b13d5ULL, 0xc255cc41c904b905ULL}, 7133786264LL, false},
    {{0xe80b033d47653ba7ULL, 0x9deec78bf4f0267bULL, 0x3090da2ec6883fbcULL, 0x0dfcec761fd1a105ULL, 0x1d7dd8d61578d1a5ULL, 0xc6cb4a5d7680bcc1ULL, 0x286826df3befabd3ULL, 0xfaea606082d7059eULL, 0x6e02ff370e047c4fULL, 0x93862654fb538ed6ULL}, 14267572528LL, false},
    {{0x4dbcbb563ffb45afULL, 0xd52a0a3c566e5fddULL, 0x5cd6190e28acee47ULL, 0x7369cb023324bd86ULL, 0xe675fac7806d1d26ULL, 0x53cb087ae5b71fc1ULL, 0x37cba19f3dcd3f8fULL, 0xd0aec95040b6f2e2ULL, 0xfd99edf7cfdee79eULL, 0xaa06aca37eacd0acULL}, 28535145055LL, false},
    {{0x83d739325cc78c3eULL, 0x1d16500bbb6a37ebULL, 0x1529a3487842cf52ULL, 0xe2ecab0862d71d05ULL, 0xae1f9744c98edb4aULL, 0xb4a19b9161eb0265ULL, 0x9f64f70c03a2a10aULL, 0x402a36e7c3aba9c8ULL, 0xa02a2cd2db5b621fULL, 0xe1d9baeb60a71fc4ULL}, 57070290109LL, false},
    {{0xe229a4f14dfaef5eULL, 0xbf7f9f790ee8eb27ULL, 0x08ada01b858f26a6ULL, 0xdb4706cace863685ULL, 0x2400239d481f8ba0ULL, 0xb20e2691dc715fcbULL, 0x6754354658c39fe5ULL, 0x4763b87d69f99eacULL, 0xee5d7af3e83903bbULL, 0xc74073c02b6a8208ULL}, 114140580218LL, false},
    {{0xb19da2284ed52ba8ULL, 0x2766990254703a30ULL, 0xf907ee7adef1785cULL, 0x4b81f81ecc20687aULL, 0xeb2f7a4126aacbd4ULL, 0xd291017b2e2cbb22ULL, 0x3628446407c1dffdULL, 0x0c29660e6747a7afULL, 0xbf008b7127322fedULL, 0x9b15442ed7eb82adULL}, 228281160436LL, false},
    {{0xf5d15784adee98e0ULL, 0x325badaaad1f9ae9ULL, 0xcd18d9e5797e5042ULL, 0x77cbab3e23265d37ULL, 0xd67fdd8a11046019ULL, 0xf7a43ecb03986bfbULL, 0x825eb7dfca54ac19ULL, 0xfb1d7af79634ca39ULL, 0x83f16207b1a3ddc3ULL, 0xbbe584a9f69f1052ULL}, 456562320871LL, false},
    {{0x387023e77d844e58ULL, 0xe24c4d2d6fde6870ULL, 0xd1989aa233e02346ULL, 0x55ca8e1f347114dfULL, 0xbf60f739ed5e7540ULL, 0xc5fc3b3ba931fbe8ULL, 0x7a16d7f4a44d954cULL, 0x1e6384eda8b4bf4aULL, 0x54d16e479e32cbd6ULL, 0x89e91d96eb1f5197ULL}, 913124641742LL, false},
    {{0x9ba14c014719983aULL, 0xa7ce2b1fb042c1f2ULL, 0xeeea2f874ffb6697ULL, 0x8677c3b9a8785032ULL, 0x2a931758c40accc6ULL, 0x1e593719101bf9f5ULL, 0x19c0c41f39fdef90ULL, 0x0578a023fd7ef250ULL, 0xeec5eee5e0f3e972ULL, 0x9496abe4cf961d27ULL}, 1826249283483LL, false}
};

// Static 10^(-2^j) table for j in [0, 39] at 640-bit normalized floor precision.
inline constexpr Pow10TableEntry INV_POW10_2J_TABLE[40] = {
    {{0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL, 0xccccccccccccccccULL}, -3LL, false},
    {{0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL, 0x0a3d70a3d70a3d70ULL, 0x70a3d70a3d70a3d7ULL, 0xd70a3d70a3d70a3dULL, 0x3d70a3d70a3d70a3ULL, 0xa3d70a3d70a3d70aULL}, -6LL, false},
    {{0x36113404ea4a8c15ULL, 0x71758e219652bd3cULL, 0x31f8a0902de00d1bULL, 0xaacd9e83e425aee6ULL, 0x0f27bb2fec56d5cfULL, 0x923a29c779a6b50bULL, 0x67381d7dbf487fcbULL, 0xc154c985f06f6944ULL, 0xd3c36113404ea4a8ULL, 0xd1b71758e219652bULL}, -13LL, false},
    {{0xf289cac489dd3900ULL, 0xb5d437d025f2addcULL, 0x94406951a83e4d17ULL, 0x55091bdd8125039aULL, 0x8dd947039f9cbde6ULL, 0x5705755fd37a3b04ULL, 0x7068f3b46d2f8350ULL, 0x3d4d3d758161697cULL, 0xfdc20d2b36ba7c3dULL, 0xabcc77118461cefcULL}, -26LL, false},
    {{0x04093289cd450e52ULL, 0x56f524448ae28440ULL, 0x9c549671fcf03cb3ULL, 0xb82b4f8baffdb8f6ULL, 0x858294ca267ae62dULL, 0xd6e012cf7fa7cf42ULL, 0x23ccd3484db670aaULL, 0xbf716c1add27f085ULL, 0x4c2ebe687989a9b3ULL, 0xe69594bec44de15bULL}, -53LL, false},
    {{0xab3728ce177e120fULL, 0xf7c25fc97727ac4eULL, 0xd94d6dd8a0d48efcULL, 0xd185e627c28efd14ULL, 0x3c7ede8038a3b843ULL, 0x56760892162196afULL, 0x59e338e387ad8e28ULL, 0x0b5b1aa028ccd99eULL, 0x67de18eda5814af2ULL, 0xcfb11ead453994baULL}, -106LL, false},
    {{0x0e64ecddac3e5db4ULL, 0x952506ec10215c1fULL, 0x20a045fea510b02aULL, 0xeeb11beaf4823361ULL, 0xe4926e2d6669a035ULL, 0x6f203147025d1129ULL, 0x0e128b5d938cfb3fULL, 0x2a1fee40d90aab31ULL, 0x3f2398d747b36224ULL, 0xa87fea27a539e9a5ULL}, -212LL, false},
    {{0xb55b1c645bbecab3ULL, 0x0390e18dd2e30f0bULL, 0x484db2c791d9d77aULL, 0x30eacfefed54ddebULL, 0xee49e1c12e611caaULL, 0xf2f3a45f9009f3c9ULL, 0x4ed775fc49f27952ULL, 0xe26ca6063461fffaULL, 0xac7cb3f6d05ddbdeULL, 0xddd0467c64bce4a0ULL}, -425LL, false},
    {{0x231bb409bd2f7b29ULL, 0x4e21885de07dff83ULL, 0x46e7e44227c7792aULL, 0x996c8440ac86a8a5ULL, 0x55f3dff45e1bdf17ULL, 0x7a730e52e6e74360ULL, 0x9b03537708b1648fULL, 0xa23e2ed27766e8ccULL, 0xfa911155fefb5308ULL, 0xc0314325637a1939ULL}, -850LL, false},
    {{0x0e42132539a47d37ULL, 0x0c1ec3eb3e8e0a80ULL, 0xe83184600e906d64ULL, 0x47d7c1375d35bafbULL, 0xe0e47572dfadea99ULL, 0xfefde89b01e51068ULL, 0xd4c94a9da0693e0cULL, 0xe7317d62209b6a93ULL, 0x7132d332e3f204d4ULL, 0x9049ee32db23d21cULL}, -1700LL, false},
    {{0x790c0220e8f0ea8aULL, 0xf904a16e256d8390ULL, 0x64822d873d4584f7ULL, 0x791d963cf9e43fbcULL, 0x62702807d10d8cfaULL, 0x5191a70f9e339aa9ULL, 0xc0eaff3755a2ddcdULL, 0xf53e94d1b2357c32ULL, 0x87a601586bd3f698ULL, 0xa2a682a5da57c0bdULL}, -3401LL, false},
    {{0x3b2d324c69a75d44ULL, 0xf05788d4fd98d935ULL, 0x9c8c0d9077ecce4dULL, 0x2cba0316ecf72da5ULL, 0x0583c8fe05b57dc3ULL, 0xddddc0dfbb0d6f2cULL, 0x71aad59046c74249ULL, 0x8263ca5cbc774bd9ULL, 0x492512d4f2ead2cbULL, 0xceae534f34362de4ULL}, -6803LL, false},
    {{0xbc5f7fd87ac90addULL, 0x9a57c17fb08da860ULL, 0xf22c3f4705668d3eULL, 0xb1e18621d364461aULL, 0x9834265791e1cf28ULL, 0x04e663ac16d51215ULL, 0x5e2d7403972f6f2bULL, 0x20305d0244e091baULL, 0x2de38123a1c3cffcULL, 0xa6dd04c8d2ce9fdeULL}, -13606LL, false},
    {{0xeddff5c3600498dbULL, 0xee8cf7290ce77a0cULL, 0xfd7b1c7700eddd40ULL, 0xdc43411943b307d5ULL, 0x4628bee7c8b0d71aULL, 0x354824302cb9572cULL, 0x6e7ad89a55416d56ULL, 0xeef183849aee88f7ULL, 0x5d1d4fd85b05f4c2ULL, 0xd986c20b686da869ULL}, -27213LL, false},
    {{0x02e314479a9d1b52ULL, 0x0703e028bb4d7845ULL, 0xbb9e5f8ec9886ef0ULL, 0xffe9c27e143dc2a9ULL, 0x1876005af6efa18bULL, 0x1a29f86c2138b9fdULL, 0xed3491e867b318b7ULL, 0x538a30f4bfe56662ULL, 0x456e9e094283bb25ULL, 0xb8d5bbe70e108517ULL}, -54426LL, false},
    {{0x3a1ebe90abcd9538ULL, 0x832cf07567d339d4ULL, 0x6ad0b829e2c1238eULL, 0xb64206fe2d649b78ULL, 0x197a57c855637174ULL, 0x74a104cf5e82cd5bULL, 0xd31f7cb6ffc3e1d3ULL, 0xd2b17e716f5893a0ULL, 0x718e8c4ea73abf7cULL, 0x8573f08e5ca085e5ULL}, -108852LL, false},
    {{0x67c01003531aa40aULL, 0xc2063b0ebd412f05ULL, 0x4b96bed6302e70b4ULL, 0x5d8179ee450f3086ULL, 0x1509a10228680295ULL, 0xcaac64f8d86be15aULL, 0x0947fbefe1b7e2e9ULL, 0x99f6b65165d787bfULL, 0x2591506b30320e73ULL, 0x8b2358ebdc628061ULL}, -217705LL, false},
    {{0x663d0c8fbb3343afULL, 0x93d7eb61a9bdf612ULL, 0x19fba1dfefcc545cULL, 0x3219388138d6228fULL, 0x2090f8357dc75bc3ULL, 0x6c03ed24bfa41e54ULL, 0xfec838f9b5d01eacULL, 0xfb30d3b4168e9301ULL, 0x586003998e195e6dULL, 0x973ecee321687655ULL}, -435411LL, false},
    {{0x68cf27fc33dff257ULL, 0xf54bbb4f65fe5cedULL, 0x6c81d64a73ddb6d3ULL, 0x6c131d936cdca200ULL, 0x3d261d335adec36eULL, 0xbdc54d6b86351fd6ULL, 0xee9191606531f7d5ULL, 0x4b17aa38482448caULL, 0xc34ec2f101cf3b1eULL, 0xb2b64ef19d3f7af4ULL}, -870823LL, false},
    {{0x3c84d0cf7c85e4a5ULL, 0xf7a0053213a0fe96ULL, 0x33863168eabec522ULL, 0x78b4d5bcb998065fULL, 0x49060d93847ca8b3ULL, 0x1bcd350a0533757bULL, 0xa6559d3232f33a4dULL, 0xc6f9d80bb630b0f5ULL, 0xa9519efc0abb2f92ULL, 0xf9840f38ad1ffa36ULL}, -1741647LL, false},
    {{0xe402e85ad8bca996ULL, 0xb00bd9b2571b5616ULL, 0x108ee75133467f7eULL, 0x890d9ff6b5e4a9aeULL, 0xbdbc5d0932326ed8ULL, 0x2cabe219b421307dULL, 0xecac054fb6919961ULL, 0xa8630850b3e120a3ULL, 0x50237f6053c66c1fULL, 0xf33229bbf4226e8eULL}, -3483294LL, false},
    {{0x7fd0f0e55d91c7ccULL, 0xd9d3095330f00e5fULL, 0xebcbfbf06736315dULL, 0x0aef8cad038138f9ULL, 0x94c965ac8eaae3c7ULL, 0x2069391c2fe8b64dULL, 0xf9716db3aa167f96ULL, 0x3fc4acdcfcdff49bULL, 0xf64372a3e9a3ec8fULL, 0xe708450f25b27986ULL}, -6966588LL, false},
    {{0x8d146fe938295d74ULL, 0x2914f37a66b30f0fULL, 0x4f5bbfe970ab06acULL, 0xa3b527dcef21ef55ULL, 0xcba67b06db7ef117ULL, 0x6ae3227f422decc1ULL, 0x8fef4a4e92797fc0ULL, 0x581ed04f436faed8ULL, 0xced72f3a6e270b32ULL, 0xd07fece5b99b9db0ULL}, -13933176LL, false},
    {{0x1bc85226fc602726ULL, 0x34ff8aae8356271eULL, 0xde59e2473c6bafb8ULL, 0x2883cc92bd99caa6ULL, 0x65a9adc4b5997bc7ULL, 0x031d84abe93601e0ULL, 0xfdd93864ed0ff5cdULL, 0x9c87cd6a054df827ULL, 0x47434a707b36c936ULL, 0xa9d020e234c36502ULL}, -27866352LL, false},
    {{0xd2d5431607aaea0dULL, 0x0fcff2f5545df32bULL, 0x0f454f47d6872623ULL, 0xa3d8719a90c8a1c0ULL, 0x3fadf2ec1033edb3ULL, 0xdf524c73fba6c61fULL, 0xb56952aa2eabca3dULL, 0x6af9b938d7657503ULL, 0x65d30b482a519e33ULL, 0xe148e9403af21be6ULL}, -55732705LL, false},
    {{0x702d8fe779842f4bULL, 0x712f25a8dcf7eb74ULL, 0x00e40cbe77a6be66ULL, 0x14ea5d3c3dbdc811ULL, 0x7648075c735dae1aULL, 0xc4da26d7bad66e8fULL, 0xc33c22e59a8e6eefULL, 0xc57687f85d2f8ba3ULL, 0xee0032b56fd0d410ULL, 0xc6413ec6f044b8a4ULL}, -111465410LL, false},
    {{0xcd9fd8a25da88352ULL, 0x001ad7a0b468f2f6ULL, 0x649886e7d08769daULL, 0xde9a1f300ed6f194ULL, 0x4f520c84dffd7b99ULL, 0xb2d4fdbe908e8223ULL, 0xc678f5942a77f1bbULL, 0xf82ce6290efe214eULL, 0xb927999a85047278ULL, 0x9988fdbcac15477eULL}, -222930820LL, false},
    {{0x4bfe38b647399d42ULL, 0xce7283d01eba21dcULL, 0xc77951d7c264bd06ULL, 0xac85e875571eec71ULL, 0x68a675b3992e358fULL, 0x858c4560b65cbccbULL, 0xb33ba591b74fb61fULL, 0xf0531f32363d806eULL, 0x64684b3a6d019783ULL, 0xb82a1134334d7a81ULL}, -445861641LL, false},
    {{0xf577e6082ce8b3d2ULL, 0x0da0c57da9f3add7ULL, 0xad630cd80a4e4b46ULL, 0xf259704da4f2a0dcULL, 0xd31ae12af1e85499ULL, 0x9ea89e16c3d386c3ULL, 0x5e34625e3e6b214fULL, 0x284cc701083cc9bcULL, 0x5ed1c885cab1ea5aULL, 0x847c7fa4b0082efbULL}, -891723282LL, false},
    {{0xbf4fdd91a421bd69ULL, 0x52b47e5daee27d6eULL, 0x8b1e089876b66749ULL, 0x20eac8cee2bc7227ULL, 0x829f942dc107a869ULL, 0x79115b52ecfcbf14ULL, 0x3ef259a0f94c0325ULL, 0x61fe85a5efaf4abcULL, 0xbee21a0cee2e5c96ULL, 0x8921405b796f91f5ULL}, -1783446565LL, false},
    {{0xf6036fd0b4cc96fbULL, 0x4bdeb19623c6c565ULL, 0xcd64b26dd8da01fdULL, 0xfd4f42f813aeb705ULL, 0xeb543cce64a77a01ULL, 0x0c275267917cc954ULL, 0x855903ab3fc0affaULL, 0x67c7f67619951275ULL, 0xff2105db099b2c56ULL, 0x92e936671f792cc7ULL}, -3566893131LL, false},
    {{0xab525d2a433f322eULL, 0x0c6a7c72e89d6a85ULL, 0x51d205f4fd67b80eULL, 0x6c3841d7f5525f5cULL, 0x3524df672bc8485eULL, 0xb1f33faf5b08e4d5ULL, 0xb7a2c4e58fc650a9ULL, 0x1075fb3a682ba22bULL, 0x32aa1f1f0ecc43daULL, 0xa89dad03665a58f2ULL}, -7133786263LL, false},
    {{0xeca78ef2e0b2a7e6ULL, 0xe1375443ca985086ULL, 0x2195910cdcf6de31ULL, 0xb925105fd90d90f6ULL, 0x3b58c37dc05d945dULL, 0xbc2308718fdaefe5ULL, 0xf7062a90048ccb3cULL, 0x8c833f34098b48d8ULL, 0x4da5f4db6e47196eULL, 0xde1ea86442df6fe1ULL}, -14267572527LL, false},
    {{0x21a2b3fc0f19a96bULL, 0x5df8ea6ba42d4165ULL, 0x96974dffb00a4de1ULL, 0xbcc944c49c6cb3e0ULL, 0xbfb35405c670202bULL, 0x070f3af0370cd13dULL, 0x137872c2ae283528ULL, 0x654c446177b87ad8ULL, 0x8e591e34b92c75f2ULL, 0xc0b92fb9ca3ef172ULL}, -28535145054LL, false},
    {{0x3b29c5b51ec483e1ULL, 0xd7e7eb868acf2a66ULL, 0xde8a001146f1d226ULL, 0x72b80cb7ba543634ULL, 0x925601f7396f71a2ULL, 0x0b744646045366b6ULL, 0x46a04c68837c2915ULL, 0xbd034c243e61b536ULL, 0xd87fd675d3b5d17cULL, 0x91164d8cb2ca783dULL}, -57070290108LL, false},
    {{0x9eb48f8ea7add6e0ULL, 0xde3e1a29a6883982ULL, 0xf38344829a3d4a7fULL, 0x3e9fbbfe89e1dd12ULL, 0x49869208a755d21bULL, 0xf2c1c347acbec895ULL, 0xc8b3084cfee7ccaaULL, 0x8fbbf3272dc06e21ULL, 0x2111dc48081e8d5aULL, 0xa4748b959c6c0fc9ULL}, -114140580217LL, false},
    {{0x898ad2a1db50d154ULL, 0x60bd5e26e7c40217ULL, 0x2984cd47aebab54aULL, 0xa4a9478109ce988fULL, 0xd2f443e33d5e03d2ULL, 0x3491ff4d9e8e8938ULL, 0x5294ab7c2dc3a973ULL, 0xe834030f0496bafaULL, 0x9e4f0aa0855401caULL, 0xd34b0fccf8380ae9ULL}, -228281160435LL, false},
    {{0x2aa5cfa832e1b08bULL, 0x003d7eec0d272b34ULL, 0xfb06f10dfa2cabdeULL, 0xaffb37917883060dULL, 0xbb7833759f0d69b9ULL, 0xcfaca78805591d9fULL, 0x6bc39569e65ed391ULL, 0x40eb1279996e3051ULL, 0x9b1e741fd073d65dULL, 0xae64d20e243f7c06ULL}, -456562320870LL, false},
    {{0x11d63cb4224816e2ULL, 0x61055aa9c35d337cULL, 0x1530a74d87c58be7ULL, 0x72351b688f1ff2cdULL, 0x2db7e35e30c8f253ULL, 0xfe991a729fa36c47ULL, 0xafbdaed44709288cULL, 0xa75414e456cb3514ULL, 0x0729cefa12110eecULL, 0xed9a6a80015ba4e4ULL}, -913124641741LL, false},
    {{0x24e893a982cb380cULL, 0x3d28649f72f0fa10ULL, 0xaf72f8155c3b9514ULL, 0xbbb15131f7622bf6ULL, 0xb687848a4e92beb0ULL, 0x32e31c57996e2762ULL, 0x209089c6a5008244ULL, 0xc1bf460b004c347cULL, 0xd7cf99963fe7c2d1ULL, 0xdc87465550d392b1ULL}, -1826249283482LL, false}
};

// Fixed-width normalized positive float: value = (mant / 2^(64*W)) * 2^exp2, top bit mant[W-1] == 1.
template <size_t W>
struct BigFloat {
    std::array<uint64_t, W> mant{};
    int64_t exp2 = 0;

    static BigFloat one() {
        BigFloat r;
        r.mant.fill(0);
        r.mant[W - 1] = 1ULL << 63;
        r.exp2 = 1;
        return r;
    }

    static BigFloat from_table(const Pow10TableEntry (&tbl)[40], int j, bool round_up) {
        const Pow10TableEntry& e = tbl[j];
        BigFloat r;
        constexpr size_t offset = 10 - W;
        for (size_t i = 0; i < W; ++i) {
            r.mant[i] = e.mant[offset + i];
        }
        r.exp2 = e.exp2;
        if (round_up) {
            bool truncated_nonzero = !e.exact;
            if constexpr (offset > 0) {
                for (size_t i = 0; i < offset; ++i) {
                    if (e.mant[i] != 0ULL) {
                        truncated_nonzero = true;
                        break;
                    }
                }
            }
            if (truncated_nonzero) {
                r.inc_ulp();
            }
        }
        return r;
    }

    void inc_ulp() {
        uint64_t carry = 1ULL;
        for (size_t i = 0; i < W && carry; ++i) {
            uint64_t next = mant[i] + carry;
            carry = (next < mant[i]) ? 1ULL : 0ULL;
            mant[i] = next;
        }
        if (carry) {
            for (size_t i = 0; i + 1 < W; ++i) {
                mant[i] = (mant[i] >> 1) | (mant[i + 1] << 63);
            }
            mant[W - 1] = (mant[W - 1] >> 1) | (1ULL << 63);
            exp2 += 1;
        }
    }

    static int cmp(const BigFloat& a, const BigFloat& b) {
        if (a.exp2 != b.exp2) {
            return (a.exp2 < b.exp2) ? -1 : 1;
        }
        for (size_t i = W; i > 0; --i) {
            if (a.mant[i - 1] != b.mant[i - 1]) {
                return (a.mant[i - 1] < b.mant[i - 1]) ? -1 : 1;
            }
        }
        return 0;
    }

    static BigFloat mul(const BigFloat& a, const BigFloat& b, bool round_up) {
        std::array<uint64_t, 2 * W> prod{};
        for (size_t i = 0; i < W; ++i) {
            uint64_t carry = 0ULL;
            for (size_t j = 0; j < W; ++j) {
                u128_t cur = static_cast<u128_t>(a.mant[i]) * b.mant[j] + prod[i + j] + carry;
                prod[i + j] = static_cast<uint64_t>(cur);
                carry = static_cast<uint64_t>(cur >> 64);
            }
            prod[i + W] += carry;
        }

        bool top_bit = (prod[2 * W - 1] >> 63) != 0ULL;
        BigFloat res;
        res.exp2 = a.exp2 + b.exp2 - (top_bit ? 0 : 1);

        bool discarded_nonzero = false;
        if (top_bit) {
            for (size_t i = 0; i < W; ++i) {
                if (prod[i] != 0ULL) {
                    discarded_nonzero = true;
                    break;
                }
            }
            for (size_t i = 0; i < W; ++i) {
                res.mant[i] = prod[W + i];
            }
        } else {
            for (size_t i = 0; i < W - 1; ++i) {
                if (prod[i] != 0ULL) {
                    discarded_nonzero = true;
                    break;
                }
            }
            if ((prod[W - 1] & ((1ULL << 63) - 1ULL)) != 0ULL) {
                discarded_nonzero = true;
            }
            for (size_t i = 0; i < W; ++i) {
                uint64_t hi = prod[W + i] << 1;
                uint64_t lo = prod[W + i - 1] >> 63;
                res.mant[i] = hi | lo;
            }
        }
        if (round_up && discarded_nonzero) {
            res.inc_ulp();
        }
        return res;
    }

    static BigFloat mul_small(const BigFloat& f, uint64_t m, bool round_up) {
        BigFloat mf{};
        mf.mant.fill(0);
        unsigned int bl = static_cast<unsigned int>(u64_bitlen(m));
        mf.mant[W - 1] = m << (64u - bl);
        mf.exp2 = static_cast<int64_t>(bl);
        return mul(f, mf, round_up);
    }

    bool floor_u128_with_frac(u128_t& out_floor, bool& out_has_frac) const {
        out_has_frac = false;
        if (exp2 <= 0) {
            out_floor = 0;
            out_has_frac = true;
            return true;
        }
        if (exp2 > 128) {
            return false;
        }
        uint64_t top0 = mant[W - 1];
        uint64_t top1 = mant[W - 2];
        if (exp2 <= 64) {
            unsigned int sh = static_cast<unsigned int>(64 - exp2);
            out_floor = static_cast<u128_t>(top0 >> sh);
            if (sh > 0u && (top0 & ((1ULL << sh) - 1ULL)) != 0ULL) {
                out_has_frac = true;
            }
            for (size_t i = 0; i + 1 < W && !out_has_frac; ++i) {
                if (mant[i] != 0ULL) {
                    out_has_frac = true;
                }
            }
            return true;
        }
        unsigned int sh = static_cast<unsigned int>(128 - exp2);
        if (sh == 0u) {
            out_floor = (static_cast<u128_t>(top0) << 64) | static_cast<u128_t>(top1);
        } else {
            uint64_t hi = top0 >> sh;
            uint64_t lo = (top0 << (64u - sh)) | (top1 >> sh);
            out_floor = (static_cast<u128_t>(hi) << 64) | static_cast<u128_t>(lo);
            if ((top1 & ((1ULL << sh) - 1ULL)) != 0ULL) {
                out_has_frac = true;
            }
        }
        for (size_t i = 0; i + 2 < W && !out_has_frac; ++i) {
            if (mant[i] != 0ULL) {
                out_has_frac = true;
            }
        }
        return true;
    }
};

template <size_t W>
struct BigInterval {
    BigFloat<W> lo;
    BigFloat<W> hi;
};

template <size_t W>
inline BigInterval<W> pow10_interval_tbl(const Pow10TableEntry (&tbl)[40], uint64_t exp10) {
    BigInterval<W> acc{BigFloat<W>::one(), BigFloat<W>::one()};
    for (int j = 0; j < 40 && exp10 > 0ULL; ++j) {
        if ((exp10 >> j) & 1ULL) {
            BigFloat<W> fj_lo = BigFloat<W>::from_table(tbl, j, false);
            BigFloat<W> fj_hi = BigFloat<W>::from_table(tbl, j, true);
            acc.lo = BigFloat<W>::mul(acc.lo, fj_lo, false);
            acc.hi = BigFloat<W>::mul(acc.hi, fj_hi, true);
        }
    }
    return acc;
}

template <size_t W>
inline bool resolve_normal_sci(const BigFloat<W>& x_lo, const BigFloat<W>& x_hi,
                               uint64_t e, int precision, char* out, size_t cap) {
    uint64_t p_minus_1 = static_cast<uint64_t>(precision - 1);
    if (e < p_minus_1) {
        return false;
    }
    BigInterval<W> inv = pow10_interval_tbl<W>(INV_POW10_2J_TABLE, e - p_minus_1);
    BigFloat<W> m_lo = BigFloat<W>::mul(x_lo, inv.lo, false);
    BigFloat<W> m_hi = BigFloat<W>::mul(x_hi, inv.hi, true);

    BigFloat<W> two_m_lo = m_lo;
    two_m_lo.exp2 += 1;
    BigFloat<W> two_m_hi = m_hi;
    two_m_hi.exp2 += 1;

    u128_t f_lo = 0, f_hi = 0;
    bool frac_lo = false, frac_hi = false;
    if (!two_m_lo.floor_u128_with_frac(f_lo, frac_lo) ||
        !two_m_hi.floor_u128_with_frac(f_hi, frac_hi)) {
        return false;
    }

    u128_t cand = (f_lo + 1) >> 1;
    u128_t two_cand = cand << 1;
    u128_t two_cand_m1 = two_cand - 1;
    bool gt_lower = (f_lo > two_cand_m1) || (f_lo == two_cand_m1 && frac_lo);
    bool lt_upper = (f_hi <= two_cand);
    if (!gt_lower || !lt_upper) {
        return false;
    }

    u128_t p10 = pow10_u128_val(precision);
    u128_t p10_m1 = pow10_u128_val(precision - 1);
    if (cand == p10) {
        cand = p10_m1;
        ++e;
    }
    if (cand < p10_m1 || cand >= p10) {
        return false;
    }
    return format_sci_mantissa(cand, e, precision, out, cap);
}

template <size_t W>
inline bool resolve_rollover_sci(const BigFloat<W>& x_lo, const BigFloat<W>& x_hi,
                                 uint64_t e_next, int precision, char* out, size_t cap) {
    uint64_t p_minus_1 = static_cast<uint64_t>(precision - 1);
    if (e_next < p_minus_1) {
        return false;
    }
    BigInterval<W> inv = pow10_interval_tbl<W>(INV_POW10_2J_TABLE, e_next - p_minus_1);
    BigFloat<W> m_lo = BigFloat<W>::mul(x_lo, inv.lo, false);
    BigFloat<W> m_hi = BigFloat<W>::mul(x_hi, inv.hi, true);

    BigFloat<W> twenty_m_lo = BigFloat<W>::mul_small(m_lo, 5ULL, false);
    twenty_m_lo.exp2 += 2;
    BigFloat<W> two_m_hi = m_hi;
    two_m_hi.exp2 += 1;

    u128_t f_lo20 = 0, f_hi2 = 0;
    bool frac_lo20 = false, frac_hi2 = false;
    if (!twenty_m_lo.floor_u128_with_frac(f_lo20, frac_lo20) ||
        !two_m_hi.floor_u128_with_frac(f_hi2, frac_hi2)) {
        return false;
    }

    u128_t base = pow10_u128_val(precision - 1);
    u128_t lower = base * 20 - 1;
    u128_t upper = base << 1;
    bool gt_lower = (f_lo20 > lower) || (f_lo20 == lower && frac_lo20);
    bool lt_upper = (f_hi2 <= upper);
    if (!gt_lower || !lt_upper) {
        return false;
    }
    return format_sci_mantissa(base, e_next, precision, out, cap);
}

template <size_t W, unsigned int WindowBits>
inline bool try_sci_window(const uint64_t* limbs, size_t window_count, uint64_t bitlen,
                           int precision, char* out, size_t cap, size_t base_limb_offset = 0) {
    static_assert(WindowBits % 64u == 0u && WindowBits / 64u <= W, "window must fit in BigFloat");
    constexpr unsigned int nw = WindowBits / 64u;
    uint64_t shift = (bitlen > WindowBits) ? (bitlen - WindowBits) : 0ULL;
    size_t skip_limbs = static_cast<size_t>(shift / 64ULL);
    unsigned int rem_bits = static_cast<unsigned int>(shift % 64ULL);
    size_t total_limbs = base_limb_offset + window_count;

    if (skip_limbs < base_limb_offset) {
        return false;
    }

    std::array<uint64_t, nw> top{};
    for (unsigned int j = 0; j < nw; ++j) {
        size_t idx = skip_limbs + j;
        uint64_t word = 0ULL;
        if (idx < total_limbs) {
            size_t rel = idx - base_limb_offset;
            if (rem_bits == 0u) {
                word = limbs[rel];
            } else {
                uint64_t lo_part = limbs[rel] >> rem_bits;
                uint64_t hi_part = (idx + 1 < total_limbs) ? (limbs[rel + 1] << (64u - rem_bits)) : 0ULL;
                word = lo_part | hi_part;
            }
        }
        top[j] = word;
    }

    unsigned int hi_w = nw;
    while (hi_w > 0u && top[hi_w - 1u] == 0ULL) {
        --hi_w;
    }
    if (hi_w == 0u) {
        return false;
    }
    unsigned int top_bl = static_cast<unsigned int>(u64_bitlen(top[hi_w - 1u]));
    unsigned int norm_sh = 64u - top_bl;

    BigFloat<W> x_lo{};
    x_lo.mant.fill(0);
    for (unsigned int j = 0u; j < hi_w; ++j) {
        uint64_t hi_part = top[j] << norm_sh;
        uint64_t lo_part = (j > 0u && norm_sh > 0u) ? (top[j - 1u] >> (64u - norm_sh)) : 0ULL;
        x_lo.mant[W - hi_w + j] = hi_part | lo_part;
    }
    x_lo.exp2 = static_cast<int64_t>(shift) + static_cast<int64_t>((hi_w - 1u) * 64u + top_bl);

    BigFloat<W> x_hi = x_lo;
    if (shift > 0ULL) {
        uint64_t carry = 1ULL << norm_sh;
        for (size_t idx = W - hi_w; idx < W && carry; ++idx) {
            uint64_t next = x_hi.mant[idx] + carry;
            carry = (next < x_hi.mant[idx]) ? 1ULL : 0ULL;
            x_hi.mant[idx] = next;
        }
        if (carry) {
            for (size_t idx = 0; idx + 1 < W; ++idx) {
                x_hi.mant[idx] = (x_hi.mant[idx] >> 1) | (x_hi.mant[idx + 1] << 63);
            }
            x_hi.mant[W - 1] = (x_hi.mant[W - 1] >> 1) | (1ULL << 63);
            x_hi.exp2 += 1;
        }
    }

    uint64_t e = static_cast<uint64_t>((static_cast<u128_t>(bitlen - 1ULL) * SCI_LOG10_TWO_FRAC64) >> 64);
    for (int iter = 0; iter < 4; ++iter) {
        if (e + 1ULL >= (1ULL << 40)) {
            return false;
        }
        BigInterval<W> p_e = pow10_interval_tbl<W>(POW10_2J_TABLE, e);
        BigInterval<W> p_ep1 = pow10_interval_tbl<W>(POW10_2J_TABLE, e + 1ULL);
        if (BigFloat<W>::cmp(x_hi, p_e.lo) <= 0) {
            if (e == 0ULL) {
                return false;
            }
            --e;
            continue;
        }
        if (BigFloat<W>::cmp(x_lo, p_ep1.hi) >= 0) {
            ++e;
            continue;
        }
        if (BigFloat<W>::cmp(x_lo, p_e.hi) >= 0 && BigFloat<W>::cmp(x_hi, p_ep1.lo) <= 0) {
            return resolve_normal_sci<W>(x_lo, x_hi, e, precision, out, cap);
        }
        if (BigFloat<W>::cmp(x_lo, p_e.hi) >= 0 && BigFloat<W>::cmp(x_hi, p_ep1.lo) > 0) {
            return resolve_rollover_sci<W>(x_lo, x_hi, e + 1ULL, precision, out, cap);
        }
        return false;
    }
    return false;
}

// Constant-time O(1) exact tie-breaker for <= 512-bit values (<= 8 limbs) on stack arrays.
inline bool format_sci_exact_small(const uint64_t* limbs, size_t num_limbs, uint64_t bitlen,
                                   int precision, char* out, size_t cap) {
    if (num_limbs == 0u || num_limbs > 8u || bitlen > 512ULL) {
        return false;
    }
    auto mul10_small = [](uint64_t a[10], size_t& len) {
        uint64_t carry = 0ULL;
        for (size_t i = 0; i < len; ++i) {
            u128_t cur = static_cast<u128_t>(a[i]) * 10u + carry;
            a[i] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        if (carry != 0ULL) {
            a[len++] = carry;
        }
    };
    auto cmp_small = [](const uint64_t* a, size_t an, const uint64_t* b, size_t bn) -> int {
        while (an > 0 && a[an - 1] == 0ULL) --an;
        while (bn > 0 && b[bn - 1] == 0ULL) --bn;
        if (an != bn) return (an < bn) ? -1 : 1;
        for (size_t i = an; i > 0; --i) {
            if (a[i - 1] != b[i - 1]) return (a[i - 1] < b[i - 1]) ? -1 : 1;
        }
        return 0;
    };

    uint64_t e = static_cast<uint64_t>((static_cast<u128_t>(bitlen - 1ULL) * SCI_LOG10_TWO_FRAC64) >> 64);
    uint64_t p10[10]{};
    p10[0] = 1ULL;
    size_t p10_len = 1u;
    for (uint64_t k = 0; k < e; ++k) {
        mul10_small(p10, p10_len);
    }
    for (;;) {
        uint64_t nxt[10]{};
        std::memcpy(nxt, p10, p10_len * sizeof(uint64_t));
        size_t nxt_len = p10_len;
        mul10_small(nxt, nxt_len);
        if (cmp_small(limbs, num_limbs, nxt, nxt_len) >= 0) {
            std::memcpy(p10, nxt, nxt_len * sizeof(uint64_t));
            p10_len = nxt_len;
            ++e;
        } else {
            break;
        }
    }
    uint64_t p_minus_1 = static_cast<uint64_t>(precision - 1);
    if (e <= p_minus_1) {
        return false;
    }
    uint64_t div10[10]{};
    div10[0] = 1ULL;
    size_t div_len = 1u;
    for (uint64_t k = 0; k < e - p_minus_1; ++k) {
        mul10_small(div10, div_len);
    }

    // Constant-time bitwise long division on <= 512 bits.
    uint64_t rem[11]{};
    size_t rem_len = 0u;
    u128_t q = 0;
    for (uint64_t bit = bitlen; bit > 0ULL; --bit) {
        uint64_t idx = bit - 1ULL;
        uint64_t carry = (limbs[idx / 64ULL] >> (idx % 64ULL)) & 1ULL;
        for (size_t i = 0; i < rem_len; ++i) {
            uint64_t nc = rem[i] >> 63;
            rem[i] = (rem[i] << 1) | carry;
            carry = nc;
        }
        if (carry != 0ULL) {
            rem[rem_len++] = carry;
        }
        q <<= 1;
        if (cmp_small(rem, rem_len, div10, div_len) >= 0) {
            uint64_t borrow = 0ULL;
            for (size_t i = 0; i < rem_len; ++i) {
                uint64_t bi = (i < div_len) ? div10[i] : 0ULL;
                uint64_t diff = rem[i] - bi - borrow;
                borrow = (rem[i] < bi + borrow || (borrow && bi == UINT64_MAX)) ? 1ULL : 0ULL;
                rem[i] = diff;
            }
            while (rem_len > 0 && rem[rem_len - 1] == 0ULL) --rem_len;
            q |= 1;
        }
    }

    // Double remainder to compare 2*rem vs div10 for exact half-to-even rounding.
    uint64_t carry = 0ULL;
    for (size_t i = 0; i < rem_len; ++i) {
        uint64_t nc = rem[i] >> 63;
        rem[i] = (rem[i] << 1) | carry;
        carry = nc;
    }
    if (carry != 0ULL) {
        rem[rem_len++] = carry;
    }
    int c = cmp_small(rem, rem_len, div10, div_len);
    if (c > 0 || (c == 0 && (q & 1) != 0)) {
        q += 1;
    }
    if (q == pow10_u128_val(precision)) {
        q = pow10_u128_val(precision - 1);
        ++e;
    }
    return format_sci_mantissa(q, e, precision, out, cap);
}

} // namespace detail

inline bool format_sci(const uint64_t* limbs, size_t num_limbs, uint64_t bitlen,
                       int precision, char* out, size_t cap) {
    if (out == nullptr || cap < 8u || precision < SCI_MIN_PRECISION || precision > SCI_MAX_PRECISION) {
        return false;
    }
    if (bitlen == 0ULL || num_limbs == 0u) {
        out[0] = '0';
        out[1] = '\0';
        return true;
    }
    if (limbs == nullptr) {
        return false;
    }
    if (bitlen <= 128ULL) {
        u128_t val = (num_limbs >= 2u)
            ? ((static_cast<u128_t>(limbs[1]) << 64) | static_cast<u128_t>(limbs[0]))
            : static_cast<u128_t>(limbs[0]);
        return detail::format_sci_u128(val, precision, out, cap);
    }
    if (detail::try_sci_window<4, 128>(limbs, num_limbs, bitlen, precision, out, cap)) {
        return true;
    }
    if (detail::try_sci_window<6, 256>(limbs, num_limbs, bitlen, precision, out, cap)) {
        return true;
    }
    if (detail::try_sci_window<10, 512>(limbs, num_limbs, bitlen, precision, out, cap)) {
        return true;
    }
    if (bitlen <= 512ULL) {
        return detail::format_sci_exact_small(limbs, num_limbs, bitlen, precision, out, cap);
    }
    return false;
}

inline bool format_sci_from_top_window(const uint64_t* top_limbs, size_t window_count,
                                       size_t total_limbs, uint64_t bitlen,
                                       int precision, char* out, size_t cap) {
    if (out == nullptr || cap < 8u || precision < SCI_MIN_PRECISION || precision > SCI_MAX_PRECISION) {
        return false;
    }
    if (bitlen == 0ULL || total_limbs == 0u) {
        out[0] = '0';
        out[1] = '\0';
        return true;
    }
    if (window_count == 0u || window_count > total_limbs || top_limbs == nullptr) {
        return false;
    }
    size_t base_offset = total_limbs - window_count;
    if (base_offset == 0u && bitlen <= 128ULL) {
        return format_sci(top_limbs, window_count, bitlen, precision, out, cap);
    }
    if (detail::try_sci_window<4, 128>(top_limbs, window_count, bitlen, precision, out, cap, base_offset)) {
        return true;
    }
    if (detail::try_sci_window<6, 256>(top_limbs, window_count, bitlen, precision, out, cap, base_offset)) {
        return true;
    }
    if (detail::try_sci_window<10, 512>(top_limbs, window_count, bitlen, precision, out, cap, base_offset)) {
        return true;
    }
    if (base_offset == 0u && bitlen <= 512ULL) {
        return detail::format_sci_exact_small(top_limbs, window_count, bitlen, precision, out, cap);
    }
    return false;
}

} // namespace fibcuda

#endif // FIBCUDA_FIBC_HPP
