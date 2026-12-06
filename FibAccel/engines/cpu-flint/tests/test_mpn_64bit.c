#include "../src/fib_internal.h"

#include <inttypes.h>
#include <limits.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

_Static_assert(sizeof(mp_size_t) == 8, "mp_size_t must be 64-bit");
_Static_assert(sizeof(mp_limb_t) == 8, "mp_limb_t must be 64-bit");
_Static_assert(sizeof(size_t) == 8, "size_t must be 64-bit");
_Static_assert(sizeof(unsigned long) == 8, "unsigned long must be 64-bit");

static void assert_true(int cond, const char *msg) {
    if (!cond) {
        fprintf(stderr, "FAIL: %s\n", msg);
        exit(1);
    }
}

static void test_fibc_v1_offsets_above_int32_max(void) {
    const uint64_t ns[3] = {
        UINT64_C(198000000000),
        UINT64_C(200000000000),
        UINT64_C(222700000000)
    };
    for (size_t i = 0; i < 3; i++) {
        uint64_t n = ns[i];
        uint64_t est_bits = fib_estimate_bitlen(n);
        uint64_t est_limbs_u64 = (est_bits - 1ULL) / 64ULL + 1ULL;
        assert_true(est_limbs_u64 > (uint64_t)INT32_MAX,
                    "estimated num_limbs for n >= 1.98e11 must exceed INT32_MAX");

        mp_size_t num_limbs = (mp_size_t)est_limbs_u64;
        assert_true(num_limbs > (mp_size_t)INT32_MAX && num_limbs > 0,
                    "mp_size_t must stay positive above INT32_MAX");

        uint8_t hdr[24];
        fib_fibc_encode_header(hdr, n, est_bits);

        uint64_t dec_n = 0ULL;
        uint64_t dec_bitlen = 0ULL;
        uint64_t dec_limbs = 0ULL;
        assert_true(fib_fibc_decode_header(hdr, &dec_n, &dec_bitlen, &dec_limbs) == 0,
                    "fib_fibc_decode_header");
        assert_true(dec_n == n && dec_bitlen == est_bits && dec_limbs == est_limbs_u64,
                    "FIBC header roundtrip > INT32_MAX limbs");

        uint64_t top_offset = fib_fibc_payload_byte_offset(est_limbs_u64 - 1ULL);
        uint64_t total_bytes = fib_fibc_payload_byte_offset(est_limbs_u64);
        assert_true(top_offset > UINT64_C(17179869184), "top limb offset must exceed 16 GiB");
        assert_true(total_bytes == UINT64_C(24) + est_limbs_u64 * UINT64_C(8),
                    "total FIBC payload byte size must not truncate");
    }

    assert_true(fib_fibc_payload_byte_offset(UINT64_MAX) == 0ULL,
                "byte offset overflow guard must return 0");
}

static void test_ram_guard_200b_bounds(void) {
    const char *prev_env = getenv("FIBACCEL_TEST_MEM_AVAIL_BYTES");
    char *saved = (prev_env != NULL) ? strdup(prev_env) : NULL;

    /* 160 GB available < ~182.2 GB required for n = 2e11 -> must refuse (-1 / exit 4). */
    assert_true(setenv("FIBACCEL_TEST_MEM_AVAIL_BYTES", "160000000000", 1) == 0, "setenv 160G");
    int eff = 0;
    uint64_t est = 0ULL;
    uint64_t avail = 0ULL;
    int rc_low = fib_check_ram_guard(UINT64_C(200000000000), 0, 8L, &eff, &est, &avail);
    assert_true(rc_low == -1 && avail == UINT64_C(160000000000) && est > UINT64_C(170000000000),
                "n=2e11 must refuse when avail < 200 GB");

    /* 210 GB available (> 202.5 GB threshold at 90%) -> must fit cleanly with 64-bit math. */
    assert_true(setenv("FIBACCEL_TEST_MEM_AVAIL_BYTES", "210000000000", 1) == 0, "setenv 210G");
    int rc_hi = fib_check_ram_guard(UINT64_C(200000000000), 0, 8L, &eff, &est, &avail);
    assert_true(rc_hi == 0 && avail == UINT64_C(210000000000),
                "n=2e11 must pass 64-bit RAM guard when avail = 210 GB");

    if (saved != NULL) {
        setenv("FIBACCEL_TEST_MEM_AVAIL_BYTES", saved, 1);
        free(saved);
    } else {
        unsetenv("FIBACCEL_TEST_MEM_AVAIL_BYTES");
    }
}

static void test_mpn_compute_pair_smoke(void) {
    fib_pair_t pair;
    assert_true(fib_compute_pair(UINT64_C(10000), &pair) == 0, "fib_compute_pair(10000)");
    assert_true(pair.doubling_ok == 1 && pair.bitlen == UINT64_C(6942), "F(10000) bitlen=6942");
    char sha[65];
    assert_true(fib_fibc_compute_sha256(UINT64_C(10000), pair.bitlen, pair.fn, pair.fn_len, sha) == 0,
                "F(10000) sha256");
    fib_pair_free(&pair);
}

int main(void) {
    test_fibc_v1_offsets_above_int32_max();
    test_ram_guard_200b_bounds();
    test_mpn_compute_pair_smoke();
    printf("PASS: all cpu-flint 64-bit mpn/FIBC scale tests\n");
    return 0;
}
