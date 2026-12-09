#include "fib_internal.h"

#include <inttypes.h>
#include <math.h>
#include <string.h>

static const uint64_t forbidden_primes[36] = {
    UINT64_C(18446744069414584321), /* p1 = 2^64 - 2^32 + 1 */
    UINT64_C(18446744056529682433), /* p2 = 2^64 - 2^34 + 1 */
    UINT64_C(2305843009213693951),  /* p_int = 2^61 - 1 */
    UINT64_C(6597069766657),
    UINT64_C(39582418599937),
    UINT64_C(46179488366593),
    UINT64_C(50577534877697),
    UINT64_C(79164837199873),
    UINT64_C(96757023244289),
    UINT64_C(171523813933057),
    UINT64_C(215504279044097),
    UINT64_C(217703302299649),
    UINT64_C(255086697644033),
    UINT64_C(263882790666241),
    UINT64_C(310062279032833),
    UINT64_C(321057395310593),
    UINT64_C(340848604610561),
    UINT64_C(409018325532673),
    UINT64_C(420013441810433),
    UINT64_C(435406604599297),
    UINT64_C(448600744132609),
    UINT64_C(474989023199233),
    UINT64_C(505775348776961),
    UINT64_C(560750930165761),
    UINT64_C(600333348765697),
    UINT64_C(659706976665601),
    UINT64_C(699289395265537),
    UINT64_C(815837627809793),
    UINT64_C(837827860365313),
    UINT64_C(864216139431937),
    UINT64_C(868614185943041),
    UINT64_C(910395627798529),
    UINT64_C(1013749720809473),
    UINT64_C(1022545813831681),
    UINT64_C(1086317488242689),
    UINT64_C(1108307720798209)
};

int fib_is_forbidden_prime(uint64_t p) {
    for (size_t i = 0; i < sizeof(forbidden_primes) / sizeof(forbidden_primes[0]); i++) {
        if (forbidden_primes[i] == p) {
            return 1;
        }
    }
    return 0;
}

static inline uint64_t mulmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    return (uint64_t)(((fib_u128_t)a * (fib_u128_t)b) % mod);
}

static uint64_t powmod_u64(uint64_t base, uint64_t exp, uint64_t mod) {
    uint64_t res = 1ULL;
    base %= mod;
    while (exp > 0) {
        if (exp & 1ULL) {
            res = mulmod_u64(res, base, mod);
        }
        base = mulmod_u64(base, base, mod);
        exp >>= 1;
    }
    return res;
}

/* Deterministic Miller-Rabin over all uint64_t using Sinclair (2011) 7 bases. */
int fib_miller_rabin_is_prime_u64(uint64_t n) {
    static const uint64_t bases[7] = {
        UINT64_C(2),
        UINT64_C(325),
        UINT64_C(9375),
        UINT64_C(28178),
        UINT64_C(450775),
        UINT64_C(9780504),
        UINT64_C(1795265022)
    };

    if (n < 2ULL) {
        return 0;
    }
    if (n == 2ULL || n == 3ULL) {
        return 1;
    }
    if ((n & 1ULL) == 0ULL) {
        return 0;
    }

    uint64_t d = n - 1ULL;
    unsigned int s = 0;
    while ((d & 1ULL) == 0ULL) {
        d >>= 1;
        s++;
    }

    for (size_t i = 0; i < 7; i++) {
        uint64_t a = bases[i] % n;
        if (a == 0ULL) {
            continue;
        }
        uint64_t x = powmod_u64(a, d, n);
        if (x == 1ULL || x == n - 1ULL) {
            continue;
        }
        int composite = 1;
        for (unsigned int r = 1; r < s; r++) {
            x = mulmod_u64(x, x, n);
            if (x == n - 1ULL) {
                composite = 0;
                break;
            }
        }
        if (composite) {
            return 0;
        }
    }
    return 1;
}

int fib_validate_challenge_primes(const uint64_t primes[8]) {
    if (primes == NULL) {
        return -1;
    }
    const uint64_t min_p = UINT64_C(1) << 62;
    const uint64_t max_excl = UINT64_C(1) << 63;

    for (int i = 0; i < 8; i++) {
        uint64_t p = primes[i];
        if (p < min_p || p >= max_excl) {
            return -1;
        }
        if (fib_is_forbidden_prime(p)) {
            return -1;
        }
        for (int j = 0; j < i; j++) {
            if (primes[j] == p) {
                return -1;
            }
        }
        if (!fib_miller_rabin_is_prime_u64(p)) {
            return -1;
        }
    }
    return 0;
}

int fib_parse_strict_uint64(const char *s, size_t len, uint64_t *out) {
    if (s == NULL || len == 0 || out == NULL) {
        return -1;
    }
    uint64_t val = 0;
    for (size_t i = 0; i < len; i++) {
        unsigned char c = (unsigned char)s[i];
        if (c < '0' || c > '9') {
            return -1;
        }
        uint64_t digit = (uint64_t)(c - '0');
        if (val > (UINT64_MAX - digit) / 10ULL) {
            return -1;
        }
        val = val * 10ULL + digit;
    }
    *out = val;
    return 0;
}

int fib_read_bounded_line(FILE *in, char *buf, size_t buf_cap, size_t *out_len) {
    if (in == NULL || buf == NULL || buf_cap < 2 || out_len == NULL) {
        return -1;
    }
    size_t n = 0;
    while (n < buf_cap - 1) {
        int ch = fgetc(in);
        if (ch == EOF) {
            return -1;
        }
        if (ch == '\0') {
            return -1;
        }
        buf[n++] = (char)ch;
        if (ch == '\n') {
            buf[n] = '\0';
            *out_len = n;
            return 0;
        }
    }
    return -1;
}

static const char *skip_ws(const char *p, const char *end) {
    while (p < end && (*p == ' ' || *p == '\t' || *p == '\r')) {
        p++;
    }
    return p;
}

static const char *parse_json_plain_string(const char *p, const char *end, const char **str_start, size_t *str_len) {
    p = skip_ws(p, end);
    if (p >= end || *p != '"') {
        return NULL;
    }
    p++;
    const char *start = p;
    while (p < end && *p != '"') {
        unsigned char c = (unsigned char)*p;
        if (c < 0x20u || c == '\\') {
            return NULL;
        }
        p++;
    }
    if (p >= end || *p != '"') {
        return NULL;
    }
    *str_start = start;
    *str_len = (size_t)(p - start);
    return p + 1;
}

static const char *parse_json_uint(const char *p, const char *end, uint64_t *val_out) {
    p = skip_ws(p, end);
    if (p >= end || *p < '0' || *p > '9') {
        return NULL;
    }
    const char *start = p;
    while (p < end && *p >= '0' && *p <= '9') {
        p++;
    }
    if (p < end && (*p == '.' || *p == 'e' || *p == 'E')) {
        return NULL;
    }
    if ((size_t)(p - start) > 1 && *start == '0') {
        return NULL;
    }
    if (fib_parse_strict_uint64(start, (size_t)(p - start), val_out) != 0) {
        return NULL;
    }
    return p;
}

int fib_parse_challenge_line(const char *line, size_t len, uint64_t primes_out[8]) {
    if (line == NULL || primes_out == NULL || len == 0 || len > FIB_PROTOCOL_MAX_LINE || line[len - 1] != '\n') {
        return -1;
    }
    if (memchr(line, '\0', len) != NULL) {
        return -1;
    }
    const char *p = line;
    const char *end = line + len - 1;

    p = skip_ws(p, end);
    if (p >= end || *p != '{') {
        return -1;
    }
    p++;

    int seen_type = 0;
    int seen_ver = 0;
    int seen_primes = 0;
    int first = 1;

    for (;;) {
        p = skip_ws(p, end);
        if (p >= end) {
            return -1;
        }
        if (*p == '}') {
            p++;
            break;
        }
        if (!first) {
            if (*p != ',') {
                return -1;
            }
            p++;
        }
        first = 0;

        const char *key = NULL;
        size_t key_len = 0;
        p = parse_json_plain_string(p, end, &key, &key_len);
        if (p == NULL) {
            return -1;
        }
        p = skip_ws(p, end);
        if (p >= end || *p != ':') {
            return -1;
        }
        p++;

        if (key_len == 4 && memcmp(key, "type", 4) == 0) {
            if (seen_type) {
                return -1;
            }
            const char *val = NULL;
            size_t val_len = 0;
            p = parse_json_plain_string(p, end, &val, &val_len);
            if (p == NULL || val_len != 9 || memcmp(val, "CHALLENGE", 9) != 0) {
                return -1;
            }
            seen_type = 1;
        } else if (key_len == 16 && memcmp(key, "protocol_version", 16) == 0) {
            if (seen_ver) {
                return -1;
            }
            uint64_t ver = 0;
            p = parse_json_uint(p, end, &ver);
            if (p == NULL || ver != FIB_PROTOCOL_VERSION) {
                return -1;
            }
            seen_ver = 1;
        } else if (key_len == 6 && memcmp(key, "primes", 6) == 0) {
            if (seen_primes) {
                return -1;
            }
            p = skip_ws(p, end);
            if (p >= end || *p != '[') {
                return -1;
            }
            p++;
            for (int idx = 0; idx < 8; idx++) {
                if (idx > 0) {
                    p = skip_ws(p, end);
                    if (p >= end || *p != ',') {
                        return -1;
                    }
                    p++;
                }
                const char *ps = NULL;
                size_t ps_len = 0;
                p = parse_json_plain_string(p, end, &ps, &ps_len);
                if (p == NULL || (ps_len > 1 && ps[0] == '0') ||
                    fib_parse_strict_uint64(ps, ps_len, &primes_out[idx]) != 0) {
                    return -1;
                }
            }
            p = skip_ws(p, end);
            if (p >= end || *p != ']') {
                return -1;
            }
            p++;
            seen_primes = 1;
        } else {
            return -1;
        }
    }

    p = skip_ws(p, end);
    if (p != end || !seen_type || !seen_ver || !seen_primes) {
        return -1;
    }
    return fib_validate_challenge_primes(primes_out);
}

int fib_emit_commit(FILE *out, uint64_t n, uint64_t bitlen, uint64_t num_limbs,
                    const char sha256_hex[65], const char *sci, double compute_ms) {
    if (out == NULL || sha256_hex == NULL || sci == NULL) {
        return -1;
    }
    char line[FIB_PROTOCOL_MAX_LINE + 1];
    if (!isfinite(compute_ms) || compute_ms < 0.0) {
        compute_ms = 0.0;
    }
    int written = snprintf(
        line, sizeof(line),
        "{\"type\":\"COMMIT\",\"protocol_version\":%d,\"engine\":\"cpu-flint\","
        "\"n\":%" PRIu64 ",\"bitlen\":%" PRIu64 ",\"num_limbs\":%" PRIu64 ","
        "\"sha256\":\"%s\",\"sci\":\"%s\","
        "\"compute_ms\":%.3f,\"max_roe\":null}\n",
        FIB_PROTOCOL_VERSION, n, bitlen, num_limbs, sha256_hex, sci, compute_ms);
    if (written <= 0 || (size_t)written > FIB_PROTOCOL_MAX_LINE) {
        return -1;
    }
    if (fwrite(line, 1, (size_t)written, out) != (size_t)written) {
        return -1;
    }
    if (fflush(out) != 0) {
        return -1;
    }
    return 0;
}

int fib_emit_list_result(FILE *out, const fib_list_summary_t *summary) {
    if (out == NULL || summary == NULL) {
        return -1;
    }
    char line[FIB_PROTOCOL_MAX_LINE + 1];
    double ms = summary->compute_ms;
    if (!isfinite(ms) || ms < 0.0) {
        ms = 0.0;
    }
    int written = snprintf(
        line, sizeof(line),
        "{\"type\":\"LIST_RESULT\",\"protocol_version\":%d,\"engine\":\"cpu-flint\","
        "\"count\":%" PRIu64 ",\"total_bits\":%" PRIu64 ",\"last_n\":%" PRIu64 ","
        "\"last_bitlen\":%" PRIu64 ",\"last_sci\":\"%s\",\"compute_ms\":%.3f}\n",
        FIB_PROTOCOL_VERSION,
        summary->count,
        summary->total_bits,
        summary->last_n,
        summary->last_bitlen,
        summary->last_sci,
        ms);
    if (written <= 0 || (size_t)written > FIB_PROTOCOL_MAX_LINE) {
        return -1;
    }
    if (fwrite(line, 1, (size_t)written, out) != (size_t)written) {
        return -1;
    }
    if (fflush(out) != 0) {
        return -1;
    }
    return 0;
}

int fib_emit_proof(FILE *out, const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8],
                   int cassini_ok, int doubling_ok, double verify_ms) {
    if (out == NULL || fn_mod_p == NULL || fnm1_mod_p == NULL) {
        return -1;
    }
    char line[FIB_PROTOCOL_MAX_LINE + 1];
    if (!isfinite(verify_ms) || verify_ms < 0.0) {
        verify_ms = 0.0;
    }
    int written = snprintf(
        line, sizeof(line),
        "{\"type\":\"PROOF\",\"protocol_version\":%d,"
        "\"fn_mod_p\":[\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\","
        "\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\"],"
        "\"fnm1_mod_p\":[\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\","
        "\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\"],"
        "\"cassini_ok\":%s,\"doubling_ok\":%s,\"verify_ms\":%.3f}\n",
        FIB_PROTOCOL_VERSION,
        fn_mod_p[0], fn_mod_p[1], fn_mod_p[2], fn_mod_p[3],
        fn_mod_p[4], fn_mod_p[5], fn_mod_p[6], fn_mod_p[7],
        fnm1_mod_p[0], fnm1_mod_p[1], fnm1_mod_p[2], fnm1_mod_p[3],
        fnm1_mod_p[4], fnm1_mod_p[5], fnm1_mod_p[6], fnm1_mod_p[7],
        cassini_ok ? "true" : "false",
        doubling_ok ? "true" : "false",
        verify_ms);
    if (written <= 0 || (size_t)written > FIB_PROTOCOL_MAX_LINE) {
        return -1;
    }
    if (fwrite(line, 1, (size_t)written, out) != (size_t)written) {
        return -1;
    }
    if (fflush(out) != 0) {
        return -1;
    }
    return 0;
}

int fib_check_cassini_residues(uint64_t n, const uint64_t primes[8],
                               const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8]) {
    if (primes == NULL || fn_mod_p == NULL || fnm1_mod_p == NULL) {
        return 0;
    }
    for (int i = 0; i < 8; i++) {
        uint64_t p = primes[i];
        uint64_t rn = fn_mod_p[i];
        uint64_t rnm1 = fnm1_mod_p[i];
        if (p < 2ULL || rn >= p || rnm1 >= p) {
            return 0;
        }
        uint64_t rnp1 = (rn >= p - rnm1) ? (rn - (p - rnm1)) : (rn + rnm1);
        uint64_t lhs = mulmod_u64(rnp1, rnm1, p);
        uint64_t rn2 = mulmod_u64(rn, rn, p);
        uint64_t diff = (lhs >= rn2) ? (lhs - rn2) : (p - (rn2 - lhs));
        uint64_t expected = (n & 1ULL) ? (p - 1ULL) : 1ULL;
        if (diff != expected) {
            return 0;
        }
    }
    return 1;
}
