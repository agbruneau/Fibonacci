#ifndef FIB_INTERNAL_H
#define FIB_INTERNAL_H

#include <stddef.h>
#include <stdint.h>
#include <stdio.h>

#include <gmp.h>
#include <flint/flint.h>
#include <flint/mpn_extras.h>

__extension__ typedef unsigned __int128 fib_u128_t;

#define FIB_PROTOCOL_MAX_LINE 2048
#define FIB_PROTOCOL_VERSION 2
#define FIB_INTERNAL_CHECK_PRIME UINT64_C(2305843009213693951) /* 2^61 - 1 */

#define FIB_SCI_MIN_PRECISION 1
#define FIB_SCI_MAX_PRECISION 34
#define FIB_SCI_DEFAULT_PRECISION 7
#define FIB_SCI_BUF_CAP 64

typedef struct {
    mp_ptr fn;
    mp_size_t fn_len;
    mp_ptr fnm1;
    mp_size_t fnm1_len;
    uint64_t bitlen;
    int doubling_ok;
} fib_pair_t;

typedef enum {
    FIB_LIST_FMT_NONE = 0,
    FIB_LIST_FMT_BIN = 1,
    FIB_LIST_FMT_SCI = 2
} fib_list_format_t;

typedef struct {
    uint64_t count;
    uint64_t total_bits;
    uint64_t last_n;
    uint64_t last_bitlen;
    char last_sci[FIB_SCI_BUF_CAP];
    double compute_ms;
} fib_list_summary_t;

/* fib_flint.c helpers */
extern const uint64_t fib_small_table[94];

void fib_pair_free(fib_pair_t *pair);
int fib_compute_pair(uint64_t n, fib_pair_t *out_pair);

uint64_t fib_estimate_bitlen(uint64_t n);
int fib_select_auto_threads(long nproc, uint64_t final_half_limbs, uint64_t mem_avail_bytes, double *out_ram_factor);
int fib_read_mem_available(uint64_t *out_bytes);
int fib_check_ram_guard(uint64_t n, int requested_threads, long nproc, int *out_effective_threads, uint64_t *out_est_ram, uint64_t *out_avail_ram);

uint64_t fib_reduce_mod_u64(mp_srcptr limbs, mp_size_t num_limbs, uint64_t mod);
void fib_reduce_proof_residues(mp_srcptr fn, mp_size_t fn_len,
                               mp_srcptr fnm1, mp_size_t fnm1_len,
                               const uint64_t primes[8], int eff_threads,
                               uint64_t fn_mod_p[8], uint64_t fnm1_mod_p[8]);
int fib_compute_commit_fields(uint64_t n, const fib_pair_t *pair, int precision, int eff_threads,
                              char sha_hex[65], char sci_out[FIB_SCI_BUF_CAP]);
int fib_list_range(uint64_t start_n, uint64_t end_n, fib_list_format_t fmt, int precision,
                   FILE *bin_out, FILE *sci_out, fib_list_summary_t *out_summary);
int fib_list_stdin(FILE *in, fib_list_format_t fmt, int precision,
                   FILE *bin_out, FILE *sci_out, fib_list_summary_t *out_summary);

/* fib_sci.c */
int fib_format_sci(mp_srcptr limbs, mp_size_t num_limbs, uint64_t bitlen,
                   int precision, char *out, size_t cap);

/* fibc_io.c */
typedef struct {
    uint32_t state[8];
    uint64_t count;
    uint8_t buffer[64];
} fib_sha256_ctx_t;

int fib_sha256_cpu_has_shani(void);
void fib_sha256_init(fib_sha256_ctx_t *ctx);
void fib_sha256_update(fib_sha256_ctx_t *ctx, const void *data, size_t len);
void fib_sha256_update_scalar(fib_sha256_ctx_t *ctx, const void *data, size_t len);
void fib_sha256_final(fib_sha256_ctx_t *ctx, uint8_t digest[32]);
void fib_sha256_hex(const uint8_t digest[32], char hex_out[65]);

void fib_fibc_encode_header(uint8_t hdr[24], uint64_t n, uint64_t bitlen);
int fib_fibc_decode_header(const uint8_t hdr[24], uint64_t *out_n, uint64_t *out_bitlen, uint64_t *out_num_limbs);
uint64_t fib_fibc_payload_byte_offset(uint64_t limb_idx);
int fib_fibc_compute_sha256(uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, char hex_out[65]);
int fib_fibc_compute_sha256_scalar(uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, char hex_out[65]);
int fib_fibc_write_file(const char *path, uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, int use_zstd);
int fib_fibc_write_file_ex(const char *path, uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs, int use_zstd, int workers);
int fib_zstd_decompress_stream(FILE *in, FILE *out);
int fib_zstd_decompress_stream_bufsize(FILE *in, FILE *out, size_t in_cap, size_t out_cap);

/* protocol.c */
int fib_is_forbidden_prime(uint64_t p);
int fib_miller_rabin_is_prime_u64(uint64_t n);
int fib_validate_challenge_primes(const uint64_t primes[8]);
int fib_parse_strict_uint64(const char *s, size_t len, uint64_t *out);
int fib_parse_challenge_line(const char *line, size_t len, uint64_t primes_out[8]);
int fib_read_bounded_line(FILE *in, char *buf, size_t buf_cap, size_t *out_len);
int fib_emit_commit(FILE *out, uint64_t n, uint64_t bitlen, uint64_t num_limbs,
                    const char sha256_hex[65], const char *sci, double compute_ms);
int fib_emit_proof(FILE *out, const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8],
                   int cassini_ok, int doubling_ok, double verify_ms);
int fib_emit_list_result(FILE *out, const fib_list_summary_t *summary);
int fib_check_cassini_residues(uint64_t n, const uint64_t primes[8],
                               const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8]);

#endif
