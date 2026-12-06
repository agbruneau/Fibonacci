#include "../src/fib_internal.h"

#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static void assert_true(int cond, const char *msg) {
    if (!cond) {
        fprintf(stderr, "FAIL: %s\n", msg);
        exit(1);
    }
}

static uint64_t horner_mod_u64(mp_srcptr limbs, mp_size_t len, uint64_t p) {
    fib_u128_t r64 = (((fib_u128_t)1 << 64)) % p;
    uint64_t acc = 0ULL;
    for (mp_size_t i = len - 1; i >= 0; i--) {
        acc = (uint64_t)(((fib_u128_t)acc * (uint64_t)r64 + (limbs[i] % p)) % p);
    }
    return acc;
}

static void test_golden_vectors(void) {
    struct {
        uint64_t n;
        uint64_t bitlen;
        mp_size_t limbs;
        const char *top18;
        const char *mod18;
        const char *sha256;
    } cases[6] = {
        {0ULL, 0ULL, 0, "0", "000000000000000000", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
        {1ULL, 1ULL, 1, "1", "000000000000000001", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
        {2ULL, 1ULL, 1, "1", "000000000000000001", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
        {10ULL, 6ULL, 1, "55", "000000000000000055", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
        {93ULL, 64ULL, 1, "122001604151218767", "200160415121876738", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
        {94ULL, 65ULL, 2, "197402742198682231", "740274219868223167", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"}
    };

    for (size_t i = 0; i < 6; i++) {
        fib_pair_t pair;
        assert_true(fib_compute_pair(cases[i].n, &pair) == 0, "fib_compute_pair golden");
        assert_true(pair.bitlen == cases[i].bitlen, "golden bitlen mismatch");
        assert_true(pair.fn_len == cases[i].limbs, "golden limbs mismatch");
        assert_true(pair.doubling_ok == 1, "golden doubling_ok");

        char sha[65];
        assert_true(fib_fibc_compute_sha256(cases[i].n, pair.bitlen, pair.fn, pair.fn_len, sha) == 0, "sha256");
        assert_true(strcmp(sha, cases[i].sha256) == 0, "golden sha256 mismatch");

        char top18[19];
        assert_true(fib_compute_top18(pair.fn, pair.fn_len, pair.bitlen, top18, 0) == 0, "top18");
        assert_true(strcmp(top18, cases[i].top18) == 0, "golden top18 mismatch");

        char mod18[19];
        fib_compute_mod10e18(pair.fn, pair.fn_len, mod18);
        assert_true(strcmp(mod18, cases[i].mod18) == 0, "golden mod18 mismatch");

        fib_pair_free(&pair);
    }
}

static void test_top18_and_radix_0_to_200(void) {
    char tmp_path[] = "/tmp/fib_flint_test_dec_XXXXXX";
    int fd = mkstemp(tmp_path);
    assert_true(fd >= 0, "mkstemp dec");
    close(fd);

    for (uint64_t n = 0; n <= 200; n++) {
        fib_pair_t pair;
        assert_true(fib_compute_pair(n, &pair) == 0, "compute 0..200");
        assert_true(pair.doubling_ok == 1, "doubling_ok 0..200");

        char top18_fast[19];
        assert_true(fib_compute_top18(pair.fn, pair.fn_len, pair.bitlen, top18_fast, 0) == 0, "top18 fast");

        assert_true(fib_export_decimal_file(tmp_path, pair.fn, pair.fn_len) == 0, "export dec");
        FILE *fp = fopen(tmp_path, "rb");
        assert_true(fp != NULL, "fopen dec");
        char dec[256];
        assert_true(fgets(dec, sizeof(dec), fp) != NULL, "fgets dec");
        fclose(fp);
        size_t len = strlen(dec);
        if (len > 0 && dec[len - 1] == '\n') {
            dec[--len] = '\0';
        }
        if (len > 18) {
            dec[18] = '\0';
        }
        assert_true(strcmp(top18_fast, dec) == 0, "top18 fast vs radix decimal mismatch");

        if (n >= 187) {
            char top18_exact[19];
            assert_true(fib_compute_top18(pair.fn, pair.fn_len, pair.bitlen, top18_exact, 1) == 0, "top18 exact fallback");
            assert_true(strcmp(top18_exact, dec) == 0, "top18 exact fallback vs radix mismatch");
        }

        if (n == 87) {
            assert_true(strlen(dec) == 18, "F(87) has 18 digits");
        } else if (n == 88) {
            assert_true(strcmp(top18_fast, "110008777836610193") == 0, "F(88) truncated to 18 digits");
        } else if (n == 186) {
            assert_true(pair.bitlen == 128ULL && pair.fn_len == 2, "F(186) is 128 bits");
        } else if (n == 187) {
            assert_true(pair.bitlen == 129ULL && pair.fn_len == 3, "F(187) is 129 bits");
        }

        fib_pair_free(&pair);
    }

    /* Also test exact fallback on F(10000) */
    fib_pair_t p10k;
    assert_true(fib_compute_pair(10000ULL, &p10k) == 0, "compute 10000");
    char t10k_fast[19], t10k_exact[19];
    assert_true(fib_compute_top18(p10k.fn, p10k.fn_len, p10k.bitlen, t10k_fast, 0) == 0, "10k fast");
    assert_true(fib_compute_top18(p10k.fn, p10k.fn_len, p10k.bitlen, t10k_exact, 1) == 0, "10k exact");
    assert_true(strcmp(t10k_fast, t10k_exact) == 0, "10k fast == exact fallback");
    assert_true(strcmp(t10k_fast, "336447648764317832") == 0, "F(10000) top18");
    fib_pair_free(&p10k);

    unlink(tmp_path);
}

static void test_primes_and_challenge_protocol(void) {
    assert_true(!fib_miller_rabin_is_prime_u64(0ULL), "0 composite");
    assert_true(!fib_miller_rabin_is_prime_u64(1ULL), "1 composite");
    assert_true(fib_miller_rabin_is_prime_u64(2ULL), "2 prime");
    assert_true(fib_miller_rabin_is_prime_u64(3ULL), "3 prime");
    assert_true(!fib_miller_rabin_is_prime_u64(561ULL), "Carmichael 561");
    assert_true(!fib_miller_rabin_is_prime_u64(1729ULL), "Carmichael 1729");
    assert_true(!fib_miller_rabin_is_prime_u64(UINT64_C(341550071728321)), "7-base pseudoprime 341550071728321");
    assert_true(!fib_miller_rabin_is_prime_u64(UINT64_C(5764607523034234889)), "composite in [2^62,2^63)");

    static const uint64_t valid_8[8] = {
        UINT64_C(5764607523034235009),
        UINT64_C(6123456789012345773),
        UINT64_C(6891234567890123467),
        UINT64_C(7234567890123456823),
        UINT64_C(7789012345678901279),
        UINT64_C(8123456789012345743),
        UINT64_C(8567890123456789067),
        UINT64_C(9123456789012345697)
    };
    assert_true(fib_validate_challenge_primes(valid_8) == 0, "valid 8 primes");

    for (size_t i = 0; i < 8; i++) {
        assert_true(fib_miller_rabin_is_prime_u64(valid_8[i]) == 1, "PRD example prime");
    }

    assert_true(fib_is_forbidden_prime(UINT64_C(18446744069414584321)) == 1, "p1 forbidden");
    assert_true(fib_is_forbidden_prime(UINT64_C(18446744056529682433)) == 1, "p2 forbidden");
    assert_true(fib_is_forbidden_prime(FIB_INTERNAL_CHECK_PRIME) == 1, "p_int forbidden");
    assert_true(fib_is_forbidden_prime(UINT64_C(1108307720798209)) == 1, "DEFAULT_PRIME forbidden");
    assert_true(fib_is_forbidden_prime(UINT64_C(6597069766657)) == 1, "k=3 forbidden");

    const char *good_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"primes\":"
        "[\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    uint64_t parsed[8];
    assert_true(fib_parse_challenge_line(good_line, strlen(good_line), parsed) == 0, "parse valid challenge");

    const char *dup_prime_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"primes\":"
        "[\"5764607523034235009\",\"5764607523034235009\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(dup_prime_line, strlen(dup_prime_line), parsed) != 0, "reject duplicate prime");

    const char *comp_prime_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"primes\":"
        "[\"5764607523034234889\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(comp_prime_line, strlen(comp_prime_line), parsed) != 0, "reject composite prime");

    const char *extra_field_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"extra\":1,\"primes\":"
        "[\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(extra_field_line, strlen(extra_field_line), parsed) != 0, "reject unknown field");

    const char *missing_field_line =
        "{\"type\":\"CHALLENGE\",\"primes\":"
        "[\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(missing_field_line, strlen(missing_field_line), parsed) != 0, "reject missing field");
}

static void test_threads_and_ram_guard(void) {
    double factor = 0.0;
    assert_true(fib_select_auto_threads(1, 1000, UINT64_C(100000000000), &factor) == 1, "nproc=1 -> 1");
    assert_true(fib_select_auto_threads(3, 1000, UINT64_C(100000000000), &factor) == 2, "nproc=3 -> 2");
    assert_true(fib_select_auto_threads(6, 1000, UINT64_C(100000000000), &factor) == 4, "nproc=6 -> 4");
    assert_true(fib_select_auto_threads(8, 1000, UINT64_C(100000000000), &factor) == 8, "nproc=8 -> 8");
    assert_true(fib_select_auto_threads(16, 1000, UINT64_C(100000000000), &factor) == 8, "nproc=16 -> 8");

    /* Window bn in (144789875, 613493872], e.g., n = 10^11 => final_half_limbs ~ 542M */
    uint64_t bn_1e11 = UINT64_C(542376495);
    uint64_t approx_s = bn_1e11 * 16ULL; /* ~ 8.678 GB */
    /* Abundant RAM -> T = 8 */
    assert_true(fib_select_auto_threads(8, bn_1e11, UINT64_C(200000000000), &factor) == 8, "abundant RAM -> 8");
    /* RAM fits np=7 (9.1875*S / 0.90) but not np=8 (10.5*S / 0.90) -> T = 7 */
    uint64_t constrained_avail = (uint64_t)(9.6 * (double)approx_s / 0.90);
    assert_true(fib_select_auto_threads(8, bn_1e11, constrained_avail, &factor) == 7, "constrained RAM -> 7");

    /* Test FIBACCEL_TEST_MEM_AVAIL_BYTES rejection */
    setenv("FIBACCEL_TEST_MEM_AVAIL_BYTES", "100000000000", 1);
    int eff_t = 0;
    uint64_t est = 0, avail = 0;
    assert_true(fib_check_ram_guard(UINT64_C(200000000000), 0, 8, &eff_t, &est, &avail) != 0, "reject 2e11 on 100GB");
    assert_true(avail == UINT64_C(100000000000), "env avail override honored");
    unsetenv("FIBACCEL_TEST_MEM_AVAIL_BYTES");
}

static void test_mod_reduction_and_zstd_roundtrip(void) {
    fib_pair_t p1e6;
    assert_true(fib_compute_pair(1000000ULL, &p1e6) == 0, "compute 1e6");
    assert_true(p1e6.bitlen == UINT64_C(694241), "F(1e6) bitlen == 694241");
    assert_true(p1e6.fn_len == 10848, "F(1e6) num_limbs == 10848");
    assert_true(p1e6.doubling_ok == 1, "F(1e6) doubling_ok");

    char top18[19];
    assert_true(fib_compute_top18(p1e6.fn, p1e6.fn_len, p1e6.bitlen, top18, 0) == 0, "F(1e6) top18");
    assert_true(strcmp(top18, "195328212870775773") == 0, "F(1e6) top18 match");

    static const uint64_t primes[8] = {
        UINT64_C(5764607523034235009),
        UINT64_C(6123456789012345773),
        UINT64_C(6891234567890123467),
        UINT64_C(7234567890123456823),
        UINT64_C(7789012345678901279),
        UINT64_C(8123456789012345743),
        UINT64_C(8567890123456789067),
        UINT64_C(9123456789012345697)
    };
    uint64_t fn_mod[8], fnm1_mod[8];
    for (int i = 0; i < 8; i++) {
        fn_mod[i] = fib_reduce_mod_u64(p1e6.fn, p1e6.fn_len, primes[i]);
        fnm1_mod[i] = fib_reduce_mod_u64(p1e6.fnm1, p1e6.fnm1_len, primes[i]);
        assert_true(fn_mod[i] == horner_mod_u64(p1e6.fn, p1e6.fn_len, primes[i]), "mpn_mod_1 == horner fn");
        assert_true(fnm1_mod[i] == horner_mod_u64(p1e6.fnm1, p1e6.fnm1_len, primes[i]), "mpn_mod_1 == horner fnm1");
    }
    assert_true(fib_check_cassini_residues(1000000ULL, primes, fn_mod, fnm1_mod) == 1, "Cassini F(1e6)");
    fn_mod[0] ^= 1ULL;
    assert_true(fib_check_cassini_residues(1000000ULL, primes, fn_mod, fnm1_mod) == 0, "Cassini detects corruption");

    char raw_path[] = "/tmp/fib_flint_raw_XXXXXX";
    char zst_path[] = "/tmp/fib_flint_zst_XXXXXX";
    char dec_path[] = "/tmp/fib_flint_out_XXXXXX";
    int fd1 = mkstemp(raw_path);
    int fd2 = mkstemp(zst_path);
    int fd3 = mkstemp(dec_path);
    assert_true(fd1 >= 0 && fd2 >= 0 && fd3 >= 0, "mkstemp zstd");
    close(fd1);
    close(fd2);
    close(fd3);

    assert_true(fib_fibc_write_file(raw_path, 1000000ULL, p1e6.bitlen, p1e6.fn, p1e6.fn_len, 0) == 0, "write raw");
    assert_true(fib_fibc_write_file(zst_path, 1000000ULL, p1e6.bitlen, p1e6.fn, p1e6.fn_len, 1) == 0, "write zst");

    FILE *zin = fopen(zst_path, "rb");
    FILE *dout = fopen(dec_path, "wb");
    assert_true(zin != NULL && dout != NULL, "fopen roundtrip");
    assert_true(fib_zstd_decompress_stream(zin, dout) == 0, "decompress valid zst");
    fclose(zin);
    fclose(dout);

    /* Compare raw_path and dec_path byte-for-byte */
    FILE *fraw = fopen(raw_path, "rb");
    FILE *fdec = fopen(dec_path, "rb");
    assert_true(fraw != NULL && fdec != NULL, "open compare");
    int c1, c2;
    do {
        c1 = fgetc(fraw);
        c2 = fgetc(fdec);
        assert_true(c1 == c2, "zstd decompressed != raw FIBC");
    } while (c1 != EOF);
    fclose(fraw);
    fclose(fdec);

    /* Truncate zst_path by 4 bytes and verify exit code 3 */
    FILE *fz = fopen(zst_path, "rb");
    assert_true(fz != NULL, "open zst for size");
    fseek(fz, 0, SEEK_END);
    long sz = ftell(fz);
    fclose(fz);
    assert_true(sz > 10, "zst non-trivial size");
    assert_true(truncate(zst_path, sz - 4) == 0, "truncate zst");

    zin = fopen(zst_path, "rb");
    dout = fopen(dec_path, "wb");
    assert_true(fib_zstd_decompress_stream(zin, dout) == 3, "truncated zst must exit 3");
    fclose(zin);
    fclose(dout);

    /* Empty stream must exit 3 */
    assert_true(truncate(zst_path, 0) == 0, "truncate empty");
    zin = fopen(zst_path, "rb");
    dout = fopen(dec_path, "wb");
    assert_true(fib_zstd_decompress_stream(zin, dout) == 3, "empty zst must exit 3");
    fclose(zin);
    fclose(dout);

    unlink(raw_path);
    unlink(zst_path);
    unlink(dec_path);
    fib_pair_free(&p1e6);
}

int main(void) {
    flint_set_num_threads(2);
    test_golden_vectors();
    test_top18_and_radix_0_to_200();
    test_primes_and_challenge_protocol();
    test_threads_and_ram_guard();
    test_mod_reduction_and_zstd_roundtrip();
    flint_cleanup_master();
    printf("PASS: all cpu-flint unit tests\n");
    return 0;
}
