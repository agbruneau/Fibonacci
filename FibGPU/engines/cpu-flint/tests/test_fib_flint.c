#include "../src/fib_internal.h"

#include <assert.h>
#include <math.h>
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
        const char *sci7;
        const char *sha256;
    } cases[6] = {
        {0ULL, 0ULL, 0, "0", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
        {1ULL, 1ULL, 1, "1.000000e+00", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
        {2ULL, 1ULL, 1, "1.000000e+00", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
        {10ULL, 6ULL, 1, "5.500000e+01", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
        {93ULL, 64ULL, 1, "1.220016e+19", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
        {94ULL, 65ULL, 2, "1.974027e+19", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"}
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

        char sci[FIB_SCI_BUF_CAP];
        assert_true(fib_format_sci(pair.fn, pair.fn_len, pair.bitlen, 7, sci, sizeof(sci)) == 0, "sci");
        assert_true(strcmp(sci, cases[i].sci7) == 0, "golden sci7 mismatch");

        fib_pair_free(&pair);
    }
}

static void test_sci_and_list_modes(void) {
    /* Verify half-to-even rounding, rollover, P=1..34, and 0..200 structural bounds. */
    char sci[FIB_SCI_BUF_CAP];
    mp_limb_t v9995 = 9995;
    assert_true(fib_format_sci(&v9995, 1, 14, 3, sci, sizeof(sci)) == 0, "rollover 9995");
    assert_true(strcmp(sci, "1.00e+04") == 0, "9995 -> 1.00e+04");

    mp_limb_t v125 = 125;
    assert_true(fib_format_sci(&v125, 1, 7, 2, sci, sizeof(sci)) == 0, "half-to-even 125");
    assert_true(strcmp(sci, "1.2e+02") == 0, "125 -> 1.2e+02");

    mp_limb_t v135 = 135;
    assert_true(fib_format_sci(&v135, 1, 8, 2, sci, sizeof(sci)) == 0, "half-to-even 135");
    assert_true(strcmp(sci, "1.4e+02") == 0, "135 -> 1.4e+02");

    mp_limb_t v55 = 55;
    assert_true(fib_format_sci(&v55, 1, 6, 1, sci, sizeof(sci)) == 0, "P=1 55");
    assert_true(strcmp(sci, "6e+01") == 0, "55 P=1 -> 6e+01");

    for (uint64_t n = 0; n <= 200; n++) {
        fib_pair_t pair;
        assert_true(fib_compute_pair(n, &pair) == 0, "compute 0..200");
        assert_true(pair.doubling_ok == 1, "doubling_ok 0..200");
        assert_true(fib_format_sci(pair.fn, pair.fn_len, pair.bitlen, 7, sci, sizeof(sci)) == 0, "sci7 0..200");
        assert_true(fib_format_sci(pair.fn, pair.fn_len, pair.bitlen, 34, sci, sizeof(sci)) == 0, "sci34 0..200");

        if (n == 186) {
            assert_true(pair.bitlen == 128ULL && pair.fn_len == 2, "F(186) is 128 bits");
        } else if (n == 187) {
            assert_true(pair.bitlen == 129ULL && pair.fn_len == 3, "F(187) is 129 bits");
        }
        fib_pair_free(&pair);
    }

    fib_pair_t p10k;
    assert_true(fib_compute_pair(10000ULL, &p10k) == 0, "compute 10000");
    assert_true(fib_format_sci(p10k.fn, p10k.fn_len, p10k.bitlen, 7, sci, sizeof(sci)) == 0, "10k sci7");
    assert_true(strcmp(sci, "3.364476e+2089") == 0, "F(10000) sci7");
    assert_true(fib_format_sci(p10k.fn, p10k.fn_len, p10k.bitlen, 18, sci, sizeof(sci)) == 0, "10k sci18");
    assert_true(strcmp(sci, "3.36447648764317833e+2089") == 0, "F(10000) sci18");
    fib_pair_free(&p10k);

    /* Test fib_list_range 0..200 in none, bin, and sci formats. */
    fib_list_summary_t sum_none, sum_sub;
    assert_true(fib_list_range(0ULL, 200ULL, FIB_LIST_FMT_NONE, 7, NULL, NULL, &sum_none) == 0, "list_range none");
    assert_true(sum_none.count == 201ULL && sum_none.last_n == 200ULL && sum_none.last_bitlen == 138ULL, "list_range 0..200 summary");

    FILE *bf = tmpfile();
    assert_true(bf != NULL, "tmpfile bin list");
    assert_true(fib_list_range(90ULL, 100ULL, FIB_LIST_FMT_BIN, 7, bf, NULL, &sum_sub) == 0, "list_range 90..100 bin");
    assert_true(sum_sub.count == 11ULL && sum_sub.last_n == 100ULL && strcmp(sum_sub.last_sci, "3.542248e+20") == 0, "list_range 90..100 summary");
    rewind(bf);
    for (uint64_t k = 90ULL; k <= 100ULL; k++) {
        uint8_t hdr[24];
        assert_true(fread(hdr, 1, 24, bf) == 24, "read FIBC frame hdr");
        uint64_t dec_n = 0, dec_bl = 0, dec_limbs = 0;
        assert_true(fib_fibc_decode_header(hdr, &dec_n, &dec_bl, &dec_limbs) == 0, "decode FIBC frame hdr");
        assert_true(dec_n == k, "frame n match");
        mp_limb_t buf[4];
        assert_true(dec_limbs <= 4 && fread(buf, sizeof(mp_limb_t), (size_t)dec_limbs, bf) == (size_t)dec_limbs, "read frame payload");
    }
    fclose(bf);

    /* Test fib_list_stdin persistent worker loop. */
    FILE *in_f = tmpfile();
    FILE *sci_f = tmpfile();
    assert_true(in_f != NULL && sci_f != NULL, "tmpfile list_stdin");
    fputs("0\n1\n10\n94\n", in_f);
    rewind(in_f);
    fib_list_summary_t sum_in;
    assert_true(fib_list_stdin(in_f, FIB_LIST_FMT_SCI, 7, NULL, sci_f, &sum_in) == 0, "list_stdin sci");
    assert_true(sum_in.count == 4ULL && sum_in.last_n == 94ULL && strcmp(sum_in.last_sci, "1.974027e+19") == 0, "list_stdin summary");
    rewind(sci_f);
    char all_sci[256];
    size_t nr = fread(all_sci, 1, sizeof(all_sci) - 1, sci_f);
    all_sci[nr] = '\0';
    assert_true(strcmp(all_sci, "0\n1.000000e+00\n5.500000e+01\n1.974027e+19\n") == 0, "list_stdin sci output");
    fclose(in_f);
    fclose(sci_f);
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
        "{\"type\":\"CHALLENGE\",\"protocol_version\":2,\"primes\":"
        "[\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    uint64_t parsed[8];
    assert_true(fib_parse_challenge_line(good_line, strlen(good_line), parsed) == 0, "parse valid challenge");

    const char *dup_prime_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":2,\"primes\":"
        "[\"5764607523034235009\",\"5764607523034235009\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(dup_prime_line, strlen(dup_prime_line), parsed) != 0, "reject duplicate prime");

    const char *comp_prime_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":2,\"primes\":"
        "[\"5764607523034234889\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(comp_prime_line, strlen(comp_prime_line), parsed) != 0, "reject composite prime");

    const char *extra_field_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":2,\"extra\":1,\"primes\":"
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

    /* Test FIBGPU_TEST_MEM_AVAIL_BYTES rejection */
    setenv("FIBGPU_TEST_MEM_AVAIL_BYTES", "100000000000", 1);
    int eff_t = 0;
    uint64_t est = 0, avail = 0;
    assert_true(fib_check_ram_guard(UINT64_C(200000000000), 0, 8, &eff_t, &est, &avail) != 0, "reject 2e11 on 100GB");
    assert_true(avail == UINT64_C(100000000000), "env avail override honored");
    unsetenv("FIBGPU_TEST_MEM_AVAIL_BYTES");
}

static void test_mod_reduction_and_zstd_roundtrip(void) {
    fib_pair_t p1e6;
    assert_true(fib_compute_pair(1000000ULL, &p1e6) == 0, "compute 1e6");
    assert_true(p1e6.bitlen == UINT64_C(694241), "F(1e6) bitlen == 694241");
    assert_true(p1e6.fn_len == 10848, "F(1e6) num_limbs == 10848");
    assert_true(p1e6.doubling_ok == 1, "F(1e6) doubling_ok");

    char sci[FIB_SCI_BUF_CAP];
    assert_true(fib_format_sci(p1e6.fn, p1e6.fn_len, p1e6.bitlen, 7, sci, sizeof(sci)) == 0, "F(1e6) sci");
    assert_true(strcmp(sci, "1.953282e+208987") == 0, "F(1e6) sci match");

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

static void test_shani_vs_scalar_parity(void) {
    int has_shani = fib_sha256_cpu_has_shani();
    assert_true(has_shani == 0 || has_shani == 1, "cpu_has_shani boolean");

    /* FIPS 180-4 empty and "abc" known answers plus all block-padding boundaries. */
    {
        fib_sha256_ctx_t c_abc_fast, c_abc_scalar;
        uint8_t d_fast[32], d_scalar[32];
        char h_fast[65], h_scalar[65];

        fib_sha256_init(&c_abc_fast);
        fib_sha256_update(&c_abc_fast, "abc", 3u);
        fib_sha256_final(&c_abc_fast, d_fast);
        fib_sha256_hex(d_fast, h_fast);

        fib_sha256_init(&c_abc_scalar);
        fib_sha256_update_scalar(&c_abc_scalar, "abc", 3u);
        static const uint8_t abc_pad[53] = { 0x80u };
        static const uint8_t abc_len[8] = { 0, 0, 0, 0, 0, 0, 0, 24u };
        fib_sha256_update_scalar(&c_abc_scalar, abc_pad, sizeof(abc_pad));
        fib_sha256_update_scalar(&c_abc_scalar, abc_len, sizeof(abc_len));
        for (int w = 0; w < 8; w++) {
            d_scalar[4 * w + 0] = (uint8_t)((c_abc_scalar.state[w] >> 24) & 0xffu);
            d_scalar[4 * w + 1] = (uint8_t)((c_abc_scalar.state[w] >> 16) & 0xffu);
            d_scalar[4 * w + 2] = (uint8_t)((c_abc_scalar.state[w] >> 8) & 0xffu);
            d_scalar[4 * w + 3] = (uint8_t)(c_abc_scalar.state[w] & 0xffu);
        }
        fib_sha256_hex(d_scalar, h_scalar);

        const char *want_abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";
        assert_true(strcmp(h_fast, want_abc) == 0, "SHA-256 \"abc\" vector fast");
        assert_true(strcmp(h_scalar, want_abc) == 0, "SHA-256 \"abc\" vector scalar");
    }

    static const size_t lengths[] = { 0u, 1u, 3u, 55u, 56u, 57u, 63u, 64u, 65u, 119u, 120u, 128u, 4096u };
    uint8_t data[4096];
    for (size_t i = 0; i < sizeof(data); i++) {
        data[i] = (uint8_t)((i * 131u + 17u) & 0xffu);
    }

    for (size_t k = 0; k < sizeof(lengths) / sizeof(lengths[0]); k++) {
        size_t len = lengths[k];
        fib_sha256_ctx_t c_fast, c_scalar;
        uint8_t d_fast[32], d_scalar[32];
        char h_fast[65], h_scalar[65];

        fib_sha256_init(&c_fast);
        fib_sha256_update(&c_fast, data, len);
        fib_sha256_final(&c_fast, d_fast);
        fib_sha256_hex(d_fast, h_fast);

        fib_sha256_init(&c_scalar);
        fib_sha256_update_scalar(&c_scalar, data, len);
        /* Finalize scalar via direct zero padding + length using scalar update. */
        uint64_t total_bits = c_scalar.count * 8u;
        static const uint8_t pad[64] = { 0x80u };
        size_t idx = (size_t)(c_scalar.count & 63u);
        size_t pad_len = (idx < 56u) ? (56u - idx) : (120u - idx);
        fib_sha256_update_scalar(&c_scalar, pad, pad_len);
        uint8_t len_be[8];
        for (int b = 0; b < 8; b++) {
            len_be[b] = (uint8_t)((total_bits >> ((7 - b) * 8)) & 0xffu);
        }
        fib_sha256_update_scalar(&c_scalar, len_be, sizeof(len_be));
        for (int w = 0; w < 8; w++) {
            d_scalar[4 * w + 0] = (uint8_t)((c_scalar.state[w] >> 24) & 0xffu);
            d_scalar[4 * w + 1] = (uint8_t)((c_scalar.state[w] >> 16) & 0xffu);
            d_scalar[4 * w + 2] = (uint8_t)((c_scalar.state[w] >> 8) & 0xffu);
            d_scalar[4 * w + 3] = (uint8_t)(c_scalar.state[w] & 0xffu);
        }
        fib_sha256_hex(d_scalar, h_scalar);

        assert_true(strcmp(h_fast, h_scalar) == 0, "SHA-NI vs scalar parity mismatch");
        if (len == 0u) {
            assert_true(strcmp(h_fast, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855") == 0,
                        "SHA-256 empty vector");
        }
    }

    /* Compare fib_fibc_compute_sha256 vs fib_fibc_compute_sha256_scalar on multi-limb F(1e6). */
    fib_pair_t p;
    assert_true(fib_compute_pair(1000000ULL, &p) == 0, "compute F(1e6) for SHA parity");
    char sha_fast[65], sha_scalar[65];
    assert_true(fib_fibc_compute_sha256(1000000ULL, p.bitlen, p.fn, p.fn_len, sha_fast) == 0, "sha fast");
    assert_true(fib_fibc_compute_sha256_scalar(1000000ULL, p.bitlen, p.fn, p.fn_len, sha_scalar) == 0, "sha scalar");
    assert_true(strcmp(sha_fast, sha_scalar) == 0, "FIBC SHA-NI == scalar");
    assert_true(strcmp(sha_fast, "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab") == 0,
                "F(1e6) exact sha256");

    /* Defensive NULL checks (FLINT-ANOM-06 / REV-FLINT-02). */
    fib_sha256_init(NULL);
    fib_fibc_encode_header(NULL, 0ULL, 0ULL);
    assert_true(fib_fibc_compute_sha256(10ULL, 6ULL, NULL, 1, sha_fast) != 0, "reject NULL limbs");
    assert_true(fib_fibc_compute_sha256(10ULL, 6ULL, p.fn, p.fn_len, NULL) != 0, "reject NULL hex_out");
    fib_pair_free(&p);
}

static void test_zstd_boundary_flush_and_ex(void) {
    fib_pair_t p;
    assert_true(fib_compute_pair(1000000ULL, &p) == 0, "compute F(1e6) for zstd boundary");

    char raw_path[] = "/tmp/fib_flint_braw_XXXXXX";
    char zst_path[] = "/tmp/fib_flint_bzst_XXXXXX";
    char dec_path[] = "/tmp/fib_flint_bdec_XXXXXX";
    int fd1 = mkstemp(raw_path);
    int fd2 = mkstemp(zst_path);
    int fd3 = mkstemp(dec_path);
    assert_true(fd1 >= 0 && fd2 >= 0 && fd3 >= 0, "mkstemp boundary");
    close(fd1);
    close(fd2);
    close(fd3);

    assert_true(fib_fibc_write_file_ex(raw_path, 1000000ULL, p.bitlen, p.fn, p.fn_len, 0, 4) == 0, "write raw ex");
    assert_true(fib_fibc_write_file_ex(zst_path, 1000000ULL, p.bitlen, p.fn, p.fn_len, 1, 4) == 0, "write zst ex");

    /*
     * Total FIBC bytes for F(1e6) = 24 + 10848*8 = 86808 (divisible by 8, 24, 72, 86808).
     * Decompress with small output capacities dividing 86808 and large input capacity so the
     * last input chunk consumes input.pos == input.size while output.pos == out_cap && ret > 0 (FLINT-ANOM-02).
     */
    static const size_t out_caps[] = { 8u, 24u, 72u, 1024u, 86808u };
    for (size_t k = 0; k < sizeof(out_caps) / sizeof(out_caps[0]); k++) {
        FILE *zin = fopen(zst_path, "rb");
        FILE *dout = fopen(dec_path, "wb");
        assert_true(zin != NULL && dout != NULL, "fopen boundary");
        assert_true(fib_zstd_decompress_stream_bufsize(zin, dout, 131072u, out_caps[k]) == 0,
                    "decompress exact output boundary must succeed");
        fclose(zin);
        fclose(dout);

        FILE *fraw = fopen(raw_path, "rb");
        FILE *fdec = fopen(dec_path, "rb");
        assert_true(fraw != NULL && fdec != NULL, "fopen compare boundary");
        int c1, c2;
        do {
            c1 = fgetc(fraw);
            c2 = fgetc(fdec);
            assert_true(c1 == c2, "boundary decompressed != raw");
        } while (c1 != EOF);
        fclose(fraw);
        fclose(fdec);
    }

    FILE *zin = fopen(zst_path, "rb");
    assert_true(zin != NULL, "fopen null check");
    assert_true(fib_zstd_decompress_stream(NULL, zin) == 4, "decompress NULL in -> 4");
    assert_true(fib_zstd_decompress_stream(zin, NULL) == 4, "decompress NULL out -> 4");
    assert_true(fib_zstd_decompress_stream_bufsize(zin, zin, 0u, 64u) == 4, "decompress 0 in_cap -> 4");
    fclose(zin);

    unlink(raw_path);
    unlink(zst_path);
    unlink(dec_path);
    fib_pair_free(&p);

    /* Exercise ZSTD_c_nbWorkers path (> FIBC_DIRECT_SLICE_LIMBS = 131072 limbs) on F(13,000,000). */
    fib_pair_t p13m;
    assert_true(fib_compute_pair(13000000ULL, &p13m) == 0, "compute F(13e6) for MT zstd");
    assert_true(p13m.fn_len > 131072, "F(13e6) exceeds 131072 limbs for ZSTD_c_nbWorkers");
    char mt_zst[] = "/tmp/fib_flint_mtzst_XXXXXX";
    char mt_dec[] = "/tmp/fib_flint_mtdec_XXXXXX";
    int fd4 = mkstemp(mt_zst);
    int fd5 = mkstemp(mt_dec);
    assert_true(fd4 >= 0 && fd5 >= 0, "mkstemp mt zstd");
    close(fd4);
    close(fd5);

    assert_true(fib_fibc_write_file_ex(mt_zst, 13000000ULL, p13m.bitlen, p13m.fn, p13m.fn_len, 1, 4) == 0,
                "write MT zst F(13e6)");
    FILE *mzin = fopen(mt_zst, "rb");
    FILE *mdout = fopen(mt_dec, "wb");
    assert_true(mzin != NULL && mdout != NULL, "fopen MT zst roundtrip");
    assert_true(fib_zstd_decompress_stream(mzin, mdout) == 0, "decompress MT zst F(13e6)");
    fclose(mzin);
    fclose(mdout);

    /* Hash decompressed MT file and compare against fib_fibc_compute_sha256(F(13e6)). */
    char want_sha[65], got_sha[65];
    assert_true(fib_fibc_compute_sha256(13000000ULL, p13m.bitlen, p13m.fn, p13m.fn_len, want_sha) == 0,
                "sha256 F(13e6)");
    FILE *fchk = fopen(mt_dec, "rb");
    assert_true(fchk != NULL, "fopen MT dec check");
    fib_sha256_ctx_t hctx;
    fib_sha256_init(&hctx);
    uint8_t rbuf[65536];
    size_t nr;
    while ((nr = fread(rbuf, 1, sizeof(rbuf), fchk)) > 0u) {
        fib_sha256_update(&hctx, rbuf, nr);
    }
    assert_true(!ferror(fchk), "fread MT dec check");
    fclose(fchk);
    uint8_t dig[32];
    fib_sha256_final(&hctx, dig);
    fib_sha256_hex(dig, got_sha);
    assert_true(strcmp(want_sha, got_sha) == 0, "MT zstd roundtrip SHA-256 mismatch");

    unlink(mt_zst);
    unlink(mt_dec);
    fib_pair_free(&p13m);
}

static void test_parallel_proof_and_commit_fields(void) {
    /* N = 7,000,000 => ~75,933 limbs (> 65536 threshold for 2-thread COMMIT and pair reduction). */
    fib_pair_t p;
    assert_true(fib_compute_pair(7000000ULL, &p) == 0, "compute F(7e6)");
    assert_true(p.doubling_ok == 1, "F(7e6) doubling_ok");
    assert_true(p.fn_len > 65536, "F(7e6) exercises >65536 parallel thresholds");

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

    uint64_t ref_fn[8], ref_fnm1[8];
    fib_reduce_proof_residues(p.fn, p.fn_len, p.fnm1, p.fnm1_len, primes, 1, ref_fn, ref_fnm1);
    assert_true(fib_check_cassini_residues(7000000ULL, primes, ref_fn, ref_fnm1) == 1, "F(7e6) Cassini seq");

    static const int thread_counts[] = { 2, 4, 8, 16 };
    for (size_t k = 0; k < sizeof(thread_counts) / sizeof(thread_counts[0]); k++) {
        uint64_t got_fn[8], got_fnm1[8];
        memset(got_fn, 0, sizeof(got_fn));
        memset(got_fnm1, 0, sizeof(got_fnm1));
        fib_reduce_proof_residues(p.fn, p.fn_len, p.fnm1, p.fnm1_len, primes, thread_counts[k], got_fn, got_fnm1);
        assert_true(memcmp(ref_fn, got_fn, sizeof(ref_fn)) == 0, "parallel PROOF fn mismatch");
        assert_true(memcmp(ref_fnm1, got_fnm1, sizeof(ref_fnm1)) == 0, "parallel PROOF fnm1 mismatch");
    }

    /* Verify fib_compute_commit_fields seq vs parallel (eff_threads=1 vs 8). */
    char sha1[65], sci1[FIB_SCI_BUF_CAP];
    char sha8[65], sci8[FIB_SCI_BUF_CAP];
    assert_true(fib_compute_commit_fields(7000000ULL, &p, 7, 1, sha1, sci1) == 0, "commit fields t=1");
    assert_true(fib_compute_commit_fields(7000000ULL, &p, 7, 8, sha8, sci8) == 0, "commit fields t=8");
    assert_true(strcmp(sha1, sha8) == 0 && strcmp(sci1, sci8) == 0,
                "commit fields seq == parallel");

    fib_pair_free(&p);
}

static void test_anomalies_and_defensive_guards(void) {
    /* Defensive guards on fib_format_sci. */
    fib_pair_t p1e6;
    assert_true(fib_compute_pair(1000000ULL, &p1e6) == 0, "compute 1e6 for guards");
    char out_sci[FIB_SCI_BUF_CAP];
    assert_true(fib_format_sci(p1e6.fn, p1e6.fn_len, p1e6.bitlen, 0, out_sci, sizeof(out_sci)) != 0, "reject precision=0");
    assert_true(fib_format_sci(p1e6.fn, p1e6.fn_len, p1e6.bitlen, 35, out_sci, sizeof(out_sci)) != 0, "reject precision=35");
    assert_true(fib_format_sci(p1e6.fn, p1e6.fn_len, p1e6.bitlen, 7, NULL, sizeof(out_sci)) != 0, "reject NULL out");
    assert_true(fib_format_sci(NULL, p1e6.fn_len, p1e6.bitlen, 7, out_sci, sizeof(out_sci)) != 0, "reject NULL limbs");
    assert_true(fib_format_sci(p1e6.fn, p1e6.fn_len, p1e6.bitlen, 18, out_sci, sizeof(out_sci)) == 0, "F(1e6) sci18");
    assert_true(strcmp(out_sci, "1.95328212870775773e+208987") == 0, "F(1e6) sci18 match");

    /* FLINT-ANOM-04: negative requested_threads and invalid env RAM override. */
    assert_true(fib_read_mem_available(NULL) != 0, "read_mem NULL");
    int eff = 99;
    uint64_t est = 99ULL, avail = 99ULL;
    assert_true(fib_check_ram_guard(1000ULL, -1, 8L, &eff, &est, &avail) != 0, "reject requested_threads < 0");
    assert_true(est == 0ULL && avail == 0ULL, "zeroed out params on invalid threads");

    setenv("FIBGPU_TEST_MEM_AVAIL_BYTES", "not_a_number", 1);
    est = 99ULL;
    avail = 99ULL;
    assert_true(fib_check_ram_guard(1000ULL, 0, 8L, &eff, &est, &avail) != 0, "reject invalid env mem");
    assert_true(est == 0ULL && avail == 0ULL, "zeroed out params on invalid env mem");
    unsetenv("FIBGPU_TEST_MEM_AVAIL_BYTES");

    /* FLINT-ANOM-05: leading zeros in CHALLENGE, NaN/Inf in JSON emission, Cassini p >= 2^63, NULL guards. */
    uint64_t parsed[8];
    const char *lead_zero_line =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":2,\"primes\":"
        "[\"05764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(fib_parse_challenge_line(lead_zero_line, strlen(lead_zero_line), parsed) != 0,
                "reject leading zero in challenge prime");
    assert_true(fib_validate_challenge_primes(NULL) != 0, "validate NULL primes");
    assert_true(fib_parse_challenge_line(lead_zero_line, strlen(lead_zero_line), NULL) != 0, "parse NULL out");

    FILE *tf = tmpfile();
    assert_true(tf != NULL, "tmpfile for JSON NaN/Inf");
    char zero_sha[65];
    memset(zero_sha, 'a', 64);
    zero_sha[64] = '\0';
    assert_true(fib_emit_commit(tf, 10ULL, 6ULL, 1ULL, zero_sha, "5.500000e+01", (double)NAN) == 0,
                "emit commit NaN sanitized");
    uint64_t z8[8] = {0};
    assert_true(fib_emit_proof(tf, z8, z8, 1, 1, (double)INFINITY) == 0, "emit proof Inf sanitized");
    rewind(tf);
    char line1[FIB_PROTOCOL_MAX_LINE + 1];
    char line2[FIB_PROTOCOL_MAX_LINE + 1];
    assert_true(fgets(line1, sizeof(line1), tf) != NULL, "read commit line");
    assert_true(fgets(line2, sizeof(line2), tf) != NULL, "read proof line");
    fclose(tf);
    assert_true(strstr(line1, "\"compute_ms\":0.000") != NULL, "NaN sanitized to 0.000");
    assert_true(strstr(line2, "\"verify_ms\":0.000") != NULL, "Inf sanitized to 0.000");
    assert_true(fib_emit_commit(NULL, 0ULL, 0ULL, 0ULL, zero_sha, "0", 0.0) != 0, "commit NULL");
    assert_true(fib_emit_proof(NULL, z8, z8, 1, 1, 0.0) != 0, "proof NULL");

    /* Cassini with 64-bit primes > 2^63 (must not overflow uint64_t). */
    const uint64_t big_p = UINT64_C(18446744073709551557); /* 2^64 - 59, prime */
    uint64_t big_primes[8], big_fn[8], big_fnm1[8];
    for (int i = 0; i < 8; i++) {
        big_primes[i] = big_p;
        big_fn[i] = fib_reduce_mod_u64(p1e6.fn, p1e6.fn_len, big_p);
        big_fnm1[i] = fib_reduce_mod_u64(p1e6.fnm1, p1e6.fnm1_len, big_p);
    }
    assert_true(fib_check_cassini_residues(1000000ULL, big_primes, big_fn, big_fnm1) == 1,
                "Cassini overflow-free for p > 2^63");
    assert_true(fib_check_cassini_residues(1000000ULL, NULL, big_fn, big_fnm1) == 0, "Cassini NULL guard");

    /* NULL guard on fib_compute_pair. */
    assert_true(fib_compute_pair(10ULL, NULL) != 0, "fib_compute_pair NULL");

    fib_pair_free(&p1e6);
}

int main(void) {
    flint_set_num_threads(2);
    test_golden_vectors();
    test_sci_and_list_modes();
    test_primes_and_challenge_protocol();
    test_threads_and_ram_guard();
    test_mod_reduction_and_zstd_roundtrip();
    test_shani_vs_scalar_parity();
    test_zstd_boundary_flush_and_ex();
    test_parallel_proof_and_commit_fields();
    test_anomalies_and_defensive_guards();
    flint_cleanup_master();
    printf("PASS: all cpu-flint unit tests\n");
    return 0;
}
