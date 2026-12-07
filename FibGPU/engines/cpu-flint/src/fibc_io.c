#include "fib_internal.h"

#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <zstd.h>

static const uint32_t sha256_k[64] = {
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

static inline uint32_t rotr32(uint32_t x, unsigned int n) {
    return (x >> n) | (x << (32u - n));
}

static void sha256_transform(fib_sha256_ctx_t *ctx, const uint8_t block[64]) {
    uint32_t w[64];
    for (int i = 0; i < 16; i++) {
        w[i] = ((uint32_t)block[4 * i] << 24) |
               ((uint32_t)block[4 * i + 1] << 16) |
               ((uint32_t)block[4 * i + 2] << 8) |
               ((uint32_t)block[4 * i + 3]);
    }
    for (int i = 16; i < 64; i++) {
        uint32_t s0 = rotr32(w[i - 15], 7) ^ rotr32(w[i - 15], 18) ^ (w[i - 15] >> 3);
        uint32_t s1 = rotr32(w[i - 2], 17) ^ rotr32(w[i - 2], 19) ^ (w[i - 2] >> 10);
        w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }

    uint32_t a = ctx->state[0];
    uint32_t b = ctx->state[1];
    uint32_t c = ctx->state[2];
    uint32_t d = ctx->state[3];
    uint32_t e = ctx->state[4];
    uint32_t f = ctx->state[5];
    uint32_t g = ctx->state[6];
    uint32_t h = ctx->state[7];

    for (int i = 0; i < 64; i++) {
        uint32_t S1 = rotr32(e, 6) ^ rotr32(e, 11) ^ rotr32(e, 25);
        uint32_t ch = (e & f) ^ ((~e) & g);
        uint32_t temp1 = h + S1 + ch + sha256_k[i] + w[i];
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

    ctx->state[0] += a;
    ctx->state[1] += b;
    ctx->state[2] += c;
    ctx->state[3] += d;
    ctx->state[4] += e;
    ctx->state[5] += f;
    ctx->state[6] += g;
    ctx->state[7] += h;
}

void fib_sha256_init(fib_sha256_ctx_t *ctx) {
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

void fib_sha256_update(fib_sha256_ctx_t *ctx, const void *data, size_t len) {
    const uint8_t *p = (const uint8_t *)data;
    size_t idx = (size_t)(ctx->count & 63u);
    ctx->count += (uint64_t)len;

    if (idx > 0 && idx + len >= 64u) {
        size_t take = 64u - idx;
        memcpy(ctx->buffer + idx, p, take);
        sha256_transform(ctx, ctx->buffer);
        p += take;
        len -= take;
        idx = 0;
    }
    while (len >= 64u) {
        sha256_transform(ctx, p);
        p += 64u;
        len -= 64u;
    }
    if (len > 0) {
        memcpy(ctx->buffer + idx, p, len);
    }
}

void fib_sha256_final(fib_sha256_ctx_t *ctx, uint8_t digest[32]) {
    uint64_t total_bits = ctx->count * 8u;
    uint8_t pad = 0x80u;
    fib_sha256_update(ctx, &pad, 1);
    uint8_t zero = 0x00u;
    while ((ctx->count & 63u) != 56u) {
        fib_sha256_update(ctx, &zero, 1);
    }
    uint8_t len_be[8];
    for (int i = 0; i < 8; i++) {
        len_be[i] = (uint8_t)((total_bits >> ((7 - i) * 8)) & 0xffu);
    }
    fib_sha256_update(ctx, len_be, 8);
    for (int i = 0; i < 8; i++) {
        digest[4 * i + 0] = (uint8_t)((ctx->state[i] >> 24) & 0xffu);
        digest[4 * i + 1] = (uint8_t)((ctx->state[i] >> 16) & 0xffu);
        digest[4 * i + 2] = (uint8_t)((ctx->state[i] >> 8) & 0xffu);
        digest[4 * i + 3] = (uint8_t)(ctx->state[i] & 0xffu);
    }
}

void fib_sha256_hex(const uint8_t digest[32], char hex_out[65]) {
    static const char hex_chars[] = "0123456789abcdef";
    for (int i = 0; i < 32; i++) {
        hex_out[2 * i] = hex_chars[(digest[i] >> 4) & 0x0fu];
        hex_out[2 * i + 1] = hex_chars[digest[i] & 0x0fu];
    }
    hex_out[64] = '\0';
}

static inline void put_u32_le(uint8_t *dst, uint32_t v) {
    dst[0] = (uint8_t)(v & 0xffu);
    dst[1] = (uint8_t)((v >> 8) & 0xffu);
    dst[2] = (uint8_t)((v >> 16) & 0xffu);
    dst[3] = (uint8_t)((v >> 24) & 0xffu);
}

static inline void put_u64_le(uint8_t *dst, uint64_t v) {
    for (int i = 0; i < 8; i++) {
        dst[i] = (uint8_t)((v >> (8 * i)) & 0xffu);
    }
}

static inline uint32_t get_u32_le(const uint8_t *src) {
    return (uint32_t)src[0] |
           ((uint32_t)src[1] << 8) |
           ((uint32_t)src[2] << 16) |
           ((uint32_t)src[3] << 24);
}

static inline uint64_t get_u64_le(const uint8_t *src) {
    uint64_t v = 0ULL;
    for (int i = 0; i < 8; i++) {
        v |= ((uint64_t)src[i] << (8 * i));
    }
    return v;
}

static int validate_canonical_limbs(uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs) {
    if ((n == 0) != (bitlen == 0)) {
        return -1;
    }
    if (bitlen == 0) {
        return (num_limbs == 0) ? 0 : -1;
    }
    mp_size_t expected_limbs = (mp_size_t)((bitlen - 1ULL) / 64ULL + 1ULL);
    if (num_limbs != expected_limbs || num_limbs <= 0) {
        return -1;
    }
    uint64_t top = limbs[num_limbs - 1];
    if (top == 0) {
        return -1;
    }
    uint64_t actual_bitlen = (uint64_t)(num_limbs - 1) * 64ULL + (uint64_t)(64 - __builtin_clzll(top));
    return (actual_bitlen == bitlen) ? 0 : -1;
}

void fib_fibc_encode_header(uint8_t hdr[24], uint64_t n, uint64_t bitlen) {
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    put_u32_le(hdr + 4, 1u);
    put_u64_le(hdr + 8, n);
    put_u64_le(hdr + 16, bitlen);
}

int fib_fibc_decode_header(const uint8_t hdr[24], uint64_t *out_n, uint64_t *out_bitlen, uint64_t *out_num_limbs) {
    if (hdr == NULL || hdr[0] != 'F' || hdr[1] != 'I' || hdr[2] != 'B' || hdr[3] != 'C') {
        return -1;
    }
    if (get_u32_le(hdr + 4) != 1u) {
        return -1;
    }
    uint64_t n = get_u64_le(hdr + 8);
    uint64_t bitlen = get_u64_le(hdr + 16);
    if ((n == 0ULL) != (bitlen == 0ULL)) {
        return -1;
    }
    uint64_t num_limbs = (bitlen == 0ULL) ? 0ULL : ((bitlen - 1ULL) / 64ULL + 1ULL);
    if (out_n != NULL) {
        *out_n = n;
    }
    if (out_bitlen != NULL) {
        *out_bitlen = bitlen;
    }
    if (out_num_limbs != NULL) {
        *out_num_limbs = num_limbs;
    }
    return 0;
}

uint64_t fib_fibc_payload_byte_offset(uint64_t limb_idx) {
    if (limb_idx > (UINT64_MAX - UINT64_C(24)) / UINT64_C(8)) {
        return 0ULL;
    }
    return UINT64_C(24) + limb_idx * UINT64_C(8);
}

#define FIBC_CHUNK_LIMBS 4096

int fib_fibc_compute_sha256(uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, char hex_out[65]) {
    if (validate_canonical_limbs(n, bitlen, limbs, num_limbs) != 0) {
        return -1;
    }
    uint8_t hdr[24];
    fib_fibc_encode_header(hdr, n, bitlen);

    fib_sha256_ctx_t ctx;
    fib_sha256_init(&ctx);
    fib_sha256_update(&ctx, hdr, sizeof(hdr));

    uint8_t *chunk = (uint8_t *)malloc(FIBC_CHUNK_LIMBS * 8u);
    if (chunk == NULL) {
        return -1;
    }
    mp_size_t idx = 0;
    while (idx < num_limbs) {
        mp_size_t batch = num_limbs - idx;
        if (batch > FIBC_CHUNK_LIMBS) {
            batch = FIBC_CHUNK_LIMBS;
        }
        for (mp_size_t j = 0; j < batch; j++) {
            put_u64_le(chunk + (size_t)j * 8u, limbs[idx + j]);
        }
        fib_sha256_update(&ctx, chunk, (size_t)batch * 8u);
        idx += batch;
    }
    free(chunk);

    uint8_t digest[32];
    fib_sha256_final(&ctx, digest);
    fib_sha256_hex(digest, hex_out);
    return 0;
}

static int zstd_write_chunk(ZSTD_CCtx *cctx, FILE *fp, const void *src, size_t len,
                            uint8_t *out_buf, size_t out_cap, ZSTD_EndDirective mode) {
    ZSTD_inBuffer in = { src, len, 0 };
    int done = 0;
    do {
        ZSTD_outBuffer out = { out_buf, out_cap, 0 };
        size_t rem = ZSTD_compressStream2(cctx, &out, &in, mode);
        if (ZSTD_isError(rem)) {
            return -1;
        }
        if (out.pos > 0) {
            if (fwrite(out_buf, 1, out.pos, fp) != out.pos) {
                return -1;
            }
        }
        if (mode == ZSTD_e_end) {
            done = (rem == 0);
        } else {
            done = (in.pos == in.size);
        }
    } while (!done);
    return 0;
}

int fib_fibc_write_file(const char *path, uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, int use_zstd) {
    if (path == NULL || path[0] == '\0') {
        return -1;
    }
    if (validate_canonical_limbs(n, bitlen, limbs, num_limbs) != 0) {
        return -1;
    }

    uint8_t hdr[24];
    fib_fibc_encode_header(hdr, n, bitlen);

    FILE *fp = fopen(path, "wb");
    if (fp == NULL) {
        return -1;
    }

    uint8_t *chunk = (uint8_t *)malloc(FIBC_CHUNK_LIMBS * 8u);
    if (chunk == NULL) {
        fclose(fp);
        unlink(path);
        return -1;
    }

    int rc = 0;
    if (!use_zstd) {
        if (fwrite(hdr, 1, sizeof(hdr), fp) != sizeof(hdr)) {
            rc = -1;
        }
        mp_size_t idx = 0;
        while (rc == 0 && idx < num_limbs) {
            mp_size_t batch = num_limbs - idx;
            if (batch > FIBC_CHUNK_LIMBS) {
                batch = FIBC_CHUNK_LIMBS;
            }
            for (mp_size_t j = 0; j < batch; j++) {
                put_u64_le(chunk + (size_t)j * 8u, limbs[idx + j]);
            }
            size_t nbytes = (size_t)batch * 8u;
            if (fwrite(chunk, 1, nbytes, fp) != nbytes) {
                rc = -1;
            }
            idx += batch;
        }
    } else {
        size_t out_cap = ZSTD_CStreamOutSize();
        uint8_t *out_buf = (uint8_t *)malloc(out_cap);
        ZSTD_CCtx *cctx = ZSTD_createCCtx();
        if (out_buf == NULL || cctx == NULL) {
            rc = -1;
        }
        if (rc == 0 && ZSTD_isError(ZSTD_CCtx_setParameter(cctx, ZSTD_c_checksumFlag, 1))) {
            rc = -1;
        }
        if (rc == 0 && num_limbs == 0) {
            rc = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf, out_cap, ZSTD_e_end);
        } else if (rc == 0) {
            rc = zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf, out_cap, ZSTD_e_continue);
            mp_size_t idx = 0;
            while (rc == 0 && idx < num_limbs) {
                mp_size_t batch = num_limbs - idx;
                if (batch > FIBC_CHUNK_LIMBS) {
                    batch = FIBC_CHUNK_LIMBS;
                }
                for (mp_size_t j = 0; j < batch; j++) {
                    put_u64_le(chunk + (size_t)j * 8u, limbs[idx + j]);
                }
                size_t nbytes = (size_t)batch * 8u;
                ZSTD_EndDirective dir = (idx + batch == num_limbs) ? ZSTD_e_end : ZSTD_e_continue;
                rc = zstd_write_chunk(cctx, fp, chunk, nbytes, out_buf, out_cap, dir);
                idx += batch;
            }
        }
        if (cctx != NULL) {
            ZSTD_freeCCtx(cctx);
        }
        free(out_buf);
    }

    free(chunk);
    if (fflush(fp) != 0) {
        rc = -1;
    }
    if (fclose(fp) != 0) {
        rc = -1;
    }
    if (rc != 0) {
        unlink(path);
    }
    return rc;
}

int fib_zstd_decompress_stream(FILE *in, FILE *out) {
    size_t in_cap = ZSTD_DStreamInSize();
    size_t out_cap = ZSTD_DStreamOutSize();
    uint8_t *in_buf = (uint8_t *)malloc(in_cap);
    uint8_t *out_buf = (uint8_t *)malloc(out_cap);
    ZSTD_DStream *dstream = ZSTD_createDStream();

    if (in_buf == NULL || out_buf == NULL || dstream == NULL) {
        if (dstream != NULL) {
            ZSTD_freeDStream(dstream);
        }
        free(out_buf);
        free(in_buf);
        return 4;
    }

    size_t last_ret = 1;
    uint64_t frames_done = 0;
    int exit_code = 0;

    for (;;) {
        size_t nread = fread(in_buf, 1, in_cap, in);
        if (nread == 0) {
            if (ferror(in)) {
                exit_code = 4;
            }
            break;
        }
        ZSTD_inBuffer input = { in_buf, nread, 0 };
        while (input.pos < input.size) {
            ZSTD_outBuffer output = { out_buf, out_cap, 0 };
            size_t ret = ZSTD_decompressStream(dstream, &output, &input);
            if (ZSTD_isError(ret)) {
                fprintf(stderr, "fib_flint: zstd decompression failed: %s\n", ZSTD_getErrorName(ret));
                exit_code = 3;
                goto done;
            }
            if (output.pos > 0) {
                if (fwrite(out_buf, 1, output.pos, out) != output.pos) {
                    exit_code = 4;
                    goto done;
                }
            }
            last_ret = ret;
            if (ret == 0) {
                frames_done++;
            }
        }
    }

    if (exit_code == 0 && (frames_done == 0 || last_ret != 0)) {
        fprintf(stderr, "fib_flint: truncated or empty zstd stream\n");
        exit_code = 3;
    }
    if (exit_code == 0 && fflush(out) != 0) {
        exit_code = 4;
    }

done:
    ZSTD_freeDStream(dstream);
    free(out_buf);
    free(in_buf);
    return exit_code;
}
