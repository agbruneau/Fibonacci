#ifndef FIBCUDA_PROTOCOL_HPP
#define FIBCUDA_PROTOCOL_HPP

#include <cinttypes>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>

namespace fibcuda {

constexpr size_t PROTOCOL_MAX_LINE = 2048;
constexpr int PROTOCOL_VERSION = 2;
constexpr uint64_t INTERNAL_CHECK_PRIME = 2305843009213693951ULL; // 2^61 - 1

inline constexpr uint64_t FORBIDDEN_PRIMES[36] = {
    18446744069414584321ULL, // p1 = 2^64 - 2^32 + 1
    18446744056529682433ULL, // p2 = 2^64 - 2^34 + 1
    2305843009213693951ULL,  // p_int = 2^61 - 1
    6597069766657ULL,
    39582418599937ULL,
    46179488366593ULL,
    50577534877697ULL,
    79164837199873ULL,
    96757023244289ULL,
    171523813933057ULL,
    215504279044097ULL,
    217703302299649ULL,
    255086697644033ULL,
    263882790666241ULL,
    310062279032833ULL,
    321057395310593ULL,
    340848604610561ULL,
    409018325532673ULL,
    420013441810433ULL,
    435406604599297ULL,
    448600744132609ULL,
    474989023199233ULL,
    505775348776961ULL,
    560750930165761ULL,
    600333348765697ULL,
    659706976665601ULL,
    699289395265537ULL,
    815837627809793ULL,
    837827860365313ULL,
    864216139431937ULL,
    868614185943041ULL,
    910395627798529ULL,
    1013749720809473ULL,
    1022545813831681ULL,
    1086317488242689ULL,
    1108307720798209ULL
};

inline bool is_forbidden_prime(uint64_t p) {
    for (uint64_t fp : FORBIDDEN_PRIMES) {
        if (fp == p) {
            return true;
        }
    }
    return false;
}

inline uint64_t mulmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    __extension__ unsigned __int128 prod = static_cast<unsigned __int128>(a) * static_cast<unsigned __int128>(b);
    return static_cast<uint64_t>(prod % mod);
}

inline uint64_t powmod_u64(uint64_t base, uint64_t exp, uint64_t mod) {
    if (mod <= 1ULL) {
        return 0ULL;
    }
    uint64_t res = 1ULL;
    base %= mod;
    while (exp > 0ULL) {
        if (exp & 1ULL) {
            res = mulmod_u64(res, base, mod);
        }
        base = mulmod_u64(base, base, mod);
        exp >>= 1;
    }
    return res;
}

// Deterministic Miller-Rabin over all uint64_t using Sinclair (2011) 7 bases.
inline bool miller_rabin_is_prime_u64(uint64_t n) {
    static constexpr uint64_t bases[7] = {
        2ULL,
        325ULL,
        9375ULL,
        28178ULL,
        450775ULL,
        9780504ULL,
        1795265022ULL
    };

    if (n < 2ULL) {
        return false;
    }
    if (n == 2ULL || n == 3ULL) {
        return true;
    }
    if ((n & 1ULL) == 0ULL) {
        return false;
    }

    uint64_t d = n - 1ULL;
    unsigned int s = 0;
    while ((d & 1ULL) == 0ULL) {
        d >>= 1;
        ++s;
    }

    for (uint64_t base : bases) {
        uint64_t a = base % n;
        if (a == 0ULL) {
            continue;
        }
        uint64_t x = powmod_u64(a, d, n);
        if (x == 1ULL || x == n - 1ULL) {
            continue;
        }
        bool composite = true;
        for (unsigned int r = 1; r < s; ++r) {
            x = mulmod_u64(x, x, n);
            if (x == n - 1ULL) {
                composite = false;
                break;
            }
        }
        if (composite) {
            return false;
        }
    }
    return true;
}

inline bool validate_challenge_primes(const uint64_t primes[8]) {
    constexpr uint64_t min_p = 1ULL << 62;
    constexpr uint64_t max_excl = 1ULL << 63;

    for (int i = 0; i < 8; ++i) {
        uint64_t p = primes[i];
        if (p < min_p || p >= max_excl) {
            return false;
        }
        if (is_forbidden_prime(p)) {
            return false;
        }
        for (int j = 0; j < i; ++j) {
            if (primes[j] == p) {
                return false;
            }
        }
        if (!miller_rabin_is_prime_u64(p)) {
            return false;
        }
    }
    return true;
}

inline bool parse_strict_uint64(const char* s, size_t len, uint64_t* out) {
    if (s == nullptr || len == 0 || out == nullptr) {
        return false;
    }
    uint64_t val = 0;
    for (size_t i = 0; i < len; ++i) {
        unsigned char c = static_cast<unsigned char>(s[i]);
        if (c < '0' || c > '9') {
            return false;
        }
        uint64_t digit = static_cast<uint64_t>(c - '0');
        if (val > (UINT64_MAX - digit) / 10ULL) {
            return false;
        }
        val = val * 10ULL + digit;
    }
    *out = val;
    return true;
}

inline bool read_bounded_line(FILE* in, char* buf, size_t buf_cap, size_t* out_len) {
    if (in == nullptr || buf == nullptr || buf_cap < 2 || out_len == nullptr) {
        return false;
    }
    size_t n = 0;
    while (n < buf_cap - 1) {
        int ch = std::fgetc(in);
        if (ch == EOF || ch == '\0') {
            return false;
        }
        buf[n++] = static_cast<char>(ch);
        if (ch == '\n') {
            buf[n] = '\0';
            *out_len = n;
            return true;
        }
    }
    return false;
}

namespace detail {

inline const char* skip_ws(const char* p, const char* end) {
    while (p < end && (*p == ' ' || *p == '\t' || *p == '\r')) {
        ++p;
    }
    return p;
}

inline const char* parse_json_plain_string(const char* p, const char* end, const char** str_start, size_t* str_len) {
    p = skip_ws(p, end);
    if (p >= end || *p != '"') {
        return nullptr;
    }
    ++p;
    const char* start = p;
    while (p < end && *p != '"') {
        unsigned char c = static_cast<unsigned char>(*p);
        if (c < 0x20u || c == '\\') {
            return nullptr;
        }
        ++p;
    }
    if (p >= end || *p != '"') {
        return nullptr;
    }
    *str_start = start;
    *str_len = static_cast<size_t>(p - start);
    return p + 1;
}

inline const char* parse_json_uint(const char* p, const char* end, uint64_t* val_out) {
    p = skip_ws(p, end);
    if (p >= end || *p < '0' || *p > '9') {
        return nullptr;
    }
    const char* start = p;
    while (p < end && *p >= '0' && *p <= '9') {
        ++p;
    }
    if (p < end && (*p == '.' || *p == 'e' || *p == 'E')) {
        return nullptr;
    }
    if (static_cast<size_t>(p - start) > 1 && *start == '0') {
        return nullptr;
    }
    if (!parse_strict_uint64(start, static_cast<size_t>(p - start), val_out)) {
        return nullptr;
    }
    return p;
}

} // namespace detail

inline bool parse_challenge_line(const char* line, size_t len, uint64_t primes_out[8]) {
    if (line == nullptr || len == 0 || len > PROTOCOL_MAX_LINE || line[len - 1] != '\n') {
        return false;
    }
    if (std::memchr(line, '\0', len) != nullptr) {
        return false;
    }
    const char* p = line;
    const char* end = line + len - 1;

    p = detail::skip_ws(p, end);
    if (p >= end || *p != '{') {
        return false;
    }
    ++p;

    bool seen_type = false;
    bool seen_ver = false;
    bool seen_primes = false;
    bool first = true;

    for (;;) {
        p = detail::skip_ws(p, end);
        if (p >= end) {
            return false;
        }
        if (*p == '}') {
            ++p;
            break;
        }
        if (!first) {
            if (*p != ',') {
                return false;
            }
            ++p;
        }
        first = false;

        const char* key = nullptr;
        size_t key_len = 0;
        p = detail::parse_json_plain_string(p, end, &key, &key_len);
        if (p == nullptr) {
            return false;
        }
        p = detail::skip_ws(p, end);
        if (p >= end || *p != ':') {
            return false;
        }
        ++p;

        if (key_len == 4 && std::memcmp(key, "type", 4) == 0) {
            if (seen_type) {
                return false;
            }
            const char* val = nullptr;
            size_t val_len = 0;
            p = detail::parse_json_plain_string(p, end, &val, &val_len);
            if (p == nullptr || val_len != 9 || std::memcmp(val, "CHALLENGE", 9) != 0) {
                return false;
            }
            seen_type = true;
        } else if (key_len == 16 && std::memcmp(key, "protocol_version", 16) == 0) {
            if (seen_ver) {
                return false;
            }
            uint64_t ver = 0;
            p = detail::parse_json_uint(p, end, &ver);
            if (p == nullptr || ver != static_cast<uint64_t>(PROTOCOL_VERSION)) {
                return false;
            }
            seen_ver = true;
        } else if (key_len == 6 && std::memcmp(key, "primes", 6) == 0) {
            if (seen_primes) {
                return false;
            }
            p = detail::skip_ws(p, end);
            if (p >= end || *p != '[') {
                return false;
            }
            ++p;
            for (int idx = 0; idx < 8; ++idx) {
                if (idx > 0) {
                    p = detail::skip_ws(p, end);
                    if (p >= end || *p != ',') {
                        return false;
                    }
                    ++p;
                }
                const char* ps = nullptr;
                size_t ps_len = 0;
                p = detail::parse_json_plain_string(p, end, &ps, &ps_len);
                if (p == nullptr || (ps_len > 1 && ps[0] == '0') ||
                    !parse_strict_uint64(ps, ps_len, &primes_out[idx])) {
                    return false;
                }
            }
            p = detail::skip_ws(p, end);
            if (p >= end || *p != ']') {
                return false;
            }
            ++p;
            seen_primes = true;
        } else {
            return false;
        }
    }

    p = detail::skip_ws(p, end);
    if (p != end || !seen_type || !seen_ver || !seen_primes) {
        return false;
    }
    return validate_challenge_primes(primes_out);
}

inline uint64_t reduce_limbs_mod_u64(const uint64_t* limbs, size_t num_limbs, uint64_t mod) {
    if (num_limbs == 0 || limbs == nullptr || mod <= 1ULL) {
        return 0ULL;
    }
    if (mod == INTERNAL_CHECK_PRIME) {
        // Fast Mersenne reduction mod 2^61 - 1: 2^64 == 8 (mod 2^61 - 1).
        constexpr uint64_t P = INTERNAL_CHECK_PRIME;
        uint64_t acc = 0ULL;
        for (size_t i = num_limbs; i > 0; --i) {
            uint64_t x = limbs[i - 1];
            uint64_t term = (x & P) + (x >> 61);
            if (term >= P) {
                term -= P;
            }
            uint64_t acc8 = ((acc << 3) & P) | (acc >> 58);
            uint64_t sum = acc8 + term;
            if (sum >= P) {
                sum -= P;
            }
            acc = sum;
        }
        return acc;
    }
    // 2^64 mod p = ((2^64 - p) mod p) when p in [2^62, 2^63), or exact uint128 mod.
    __extension__ unsigned __int128 two64 = static_cast<unsigned __int128>(1) << 64;
    uint64_t r64 = static_cast<uint64_t>(two64 % mod);
    uint64_t acc = 0ULL;
    if (mod < (1ULL << 63)) {
        // acc * r64 <= (mod-1)^2 < 2^126, so acc * r64 + limbs[i-1] < 2^128 without pre-mod.
        for (size_t i = num_limbs; i > 0; --i) {
            __extension__ unsigned __int128 cur = static_cast<unsigned __int128>(acc) * r64 + limbs[i - 1];
            acc = static_cast<uint64_t>(cur % mod);
        }
    } else {
        for (size_t i = num_limbs; i > 0; --i) {
            uint64_t term = limbs[i - 1] % mod;
            __extension__ unsigned __int128 cur = static_cast<unsigned __int128>(acc) * r64 + term;
            acc = static_cast<uint64_t>(cur % mod);
        }
    }
    return acc;
}

inline bool check_cassini_residues(uint64_t n, const uint64_t primes[8],
                                   const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8]) {
    for (int i = 0; i < 8; ++i) {
        uint64_t p = primes[i];
        uint64_t rn = fn_mod_p[i];
        uint64_t rnm1 = fnm1_mod_p[i];
        if (p < 2ULL || rn >= p || rnm1 >= p) {
            return false;
        }
        uint64_t rnp1 = (rn >= p - rnm1) ? (rn - (p - rnm1)) : (rn + rnm1);
        uint64_t lhs = mulmod_u64(rnp1, rnm1, p);
        uint64_t rn2 = mulmod_u64(rn, rn, p);
        uint64_t diff = (lhs >= rn2) ? (lhs - rn2) : (p - (rn2 - lhs));
        uint64_t expected = (n & 1ULL) ? (p - 1ULL) : 1ULL;
        if (diff != expected) {
            return false;
        }
    }
    return true;
}

inline int read_and_parse_challenge(FILE* in, uint64_t primes_out[8]) {
    char challenge_line[PROTOCOL_MAX_LINE + 1];
    size_t challenge_len = 0;
    if (!read_bounded_line(in, challenge_line, sizeof(challenge_line), &challenge_len)) {
        std::fprintf(stderr, "fib_cuda: missing or oversized CHALLENGE line\n");
        return 2;
    }
    if (!parse_challenge_line(challenge_line, challenge_len, primes_out)) {
        std::fprintf(stderr, "fib_cuda: invalid or composite CHALLENGE primes\n");
        return 2;
    }
    return 0;
}

inline bool verify_last_doubling_step(uint64_t a_m, uint64_t c_m, int s_in, int bit0,
                                      uint64_t fn_m, uint64_t fnm1_m) {
    constexpr uint64_t p = INTERNAL_CHECK_PRIME;
    uint64_t sa_m = mulmod_u64(a_m, a_m, p);
    uint64_t sc_m = mulmod_u64(c_m, c_m, p);
    uint64_t f2km1_m = (sa_m + sc_m) % p;
    uint64_t four_sa_m = mulmod_u64(4ULL, sa_m, p);
    uint64_t diff_m = (four_sa_m >= sc_m) ? (four_sa_m - sc_m) : (four_sa_m + p - sc_m);
    uint64_t f2kp1_m = ((s_in & 1) == 0)
        ? ((diff_m + 2ULL) % p)
        : ((diff_m >= 2ULL) ? (diff_m - 2ULL) : (diff_m + p - 2ULL));
    uint64_t f2k_m = (f2kp1_m >= f2km1_m) ? (f2kp1_m - f2km1_m) : (f2kp1_m + p - f2km1_m);

    if (bit0 == 0) {
        return fn_m == f2k_m && fnm1_m == f2km1_m;
    }
    return fn_m == f2kp1_m && fnm1_m == f2k_m;
}

inline bool emit_commit(FILE* out, const char* engine, uint64_t n, uint64_t bitlen, uint64_t num_limbs,
                        const char sha256_hex[65], const char* sci,
                        double compute_ms, double max_roe, bool has_max_roe) {
    if (out == nullptr || engine == nullptr || sha256_hex == nullptr || sci == nullptr) {
        return false;
    }
    if (compute_ms < 0.0 || !std::isfinite(compute_ms)) {
        compute_ms = 0.0;
    }
    char roe_buf[64];
    if (has_max_roe) {
        if (!std::isfinite(max_roe) || max_roe < 0.0 || max_roe >= 0.40) {
            return false;
        }
        std::snprintf(roe_buf, sizeof(roe_buf), "%.17g", max_roe);
    } else {
        std::snprintf(roe_buf, sizeof(roe_buf), "null");
    }

    char line[PROTOCOL_MAX_LINE + 1];
    int written = std::snprintf(
        line, sizeof(line),
        "{\"type\":\"COMMIT\",\"protocol_version\":%d,\"engine\":\"%s\","
        "\"n\":%" PRIu64 ",\"bitlen\":%" PRIu64 ",\"num_limbs\":%" PRIu64 ","
        "\"sha256\":\"%s\",\"sci\":\"%s\","
        "\"compute_ms\":%.3f,\"max_roe\":%s}\n",
        PROTOCOL_VERSION, engine, n, bitlen, num_limbs,
        sha256_hex, sci, compute_ms, roe_buf);
    if (written <= 0 || static_cast<size_t>(written) > PROTOCOL_MAX_LINE) {
        return false;
    }
    if (std::fwrite(line, 1, static_cast<size_t>(written), out) != static_cast<size_t>(written)) {
        return false;
    }
    return std::fflush(out) == 0;
}

inline bool emit_list_result(FILE* out, const char* engine, uint64_t count, uint64_t total_bits,
                             uint64_t last_n, uint64_t last_bitlen, const char* last_sci, double compute_ms) {
    if (out == nullptr || engine == nullptr || last_sci == nullptr) {
        return false;
    }
    if (compute_ms < 0.0 || !std::isfinite(compute_ms)) {
        compute_ms = 0.0;
    }
    char line[PROTOCOL_MAX_LINE + 1];
    int written = std::snprintf(
        line, sizeof(line),
        "{\"type\":\"LIST_RESULT\",\"protocol_version\":%d,\"engine\":\"%s\","
        "\"count\":%" PRIu64 ",\"total_bits\":%" PRIu64 ",\"last_n\":%" PRIu64 ","
        "\"last_bitlen\":%" PRIu64 ",\"last_sci\":\"%s\",\"compute_ms\":%.3f}\n",
        PROTOCOL_VERSION, engine, count, total_bits, last_n, last_bitlen, last_sci, compute_ms);
    if (written <= 0 || static_cast<size_t>(written) > PROTOCOL_MAX_LINE) {
        return false;
    }
    if (std::fwrite(line, 1, static_cast<size_t>(written), out) != static_cast<size_t>(written)) {
        return false;
    }
    return std::fflush(out) == 0;
}

inline bool emit_proof(FILE* out, const uint64_t fn_mod_p[8], const uint64_t fnm1_mod_p[8],
                       bool cassini_ok, bool doubling_ok, double verify_ms) {
    if (out == nullptr) {
        return false;
    }
    if (verify_ms < 0.0 || !std::isfinite(verify_ms)) {
        verify_ms = 0.0;
    }
    char line[PROTOCOL_MAX_LINE + 1];
    int written = std::snprintf(
        line, sizeof(line),
        "{\"type\":\"PROOF\",\"protocol_version\":%d,"
        "\"fn_mod_p\":[\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\","
        "\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\"],"
        "\"fnm1_mod_p\":[\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\","
        "\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\",\"%" PRIu64 "\"],"
        "\"cassini_ok\":%s,\"doubling_ok\":%s,\"verify_ms\":%.3f}\n",
        PROTOCOL_VERSION,
        fn_mod_p[0], fn_mod_p[1], fn_mod_p[2], fn_mod_p[3],
        fn_mod_p[4], fn_mod_p[5], fn_mod_p[6], fn_mod_p[7],
        fnm1_mod_p[0], fnm1_mod_p[1], fnm1_mod_p[2], fnm1_mod_p[3],
        fnm1_mod_p[4], fnm1_mod_p[5], fnm1_mod_p[6], fnm1_mod_p[7],
        cassini_ok ? "true" : "false",
        doubling_ok ? "true" : "false",
        verify_ms);
    if (written <= 0 || static_cast<size_t>(written) > PROTOCOL_MAX_LINE) {
        return false;
    }
    if (std::fwrite(line, 1, static_cast<size_t>(written), out) != static_cast<size_t>(written)) {
        return false;
    }
    return std::fflush(out) == 0;
}

} // namespace fibcuda

#endif // FIBCUDA_PROTOCOL_HPP
