#pragma once

#include <array>
#include <cstdint>
#include <cstring>
#include <sstream>
#include <string>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// IPC JSONL protocol_version = 3 helpers + deterministic 7-base Miller-Rabin
// (Sinclair 2011) matching protocol_version=3 and internal/protocol/messages.go.
// -----------------------------------------------------------------------------

inline constexpr int kProtocolVersion = 3;
inline constexpr size_t kMaxJSONLLineBytes = 2048ULL;
inline constexpr size_t kChallengePrimeCount = 8ULL;

[[nodiscard]] inline uint64_t mulmod64(uint64_t a, uint64_t b, uint64_t m) noexcept {
    return static_cast<uint64_t>((static_cast<__uint128_t>(a) * static_cast<__uint128_t>(b)) % m);
}

[[nodiscard]] inline uint64_t powmod64(uint64_t base, uint64_t exp, uint64_t mod) noexcept {
    uint64_t res = 1ULL;
    base %= mod;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            res = mulmod64(res, base, mod);
        }
        base = mulmod64(base, base, mod);
        exp >>= 1U;
    }
    return res;
}

// Deterministic Miller-Rabin for all 64-bit unsigned integers (Sinclair 2011 bases).
[[nodiscard]] inline bool is_prime_u64_sinclair(uint64_t n) noexcept {
    if (n < 2ULL) {
        return false;
    }
    static constexpr uint64_t small_primes[] = {2ULL, 3ULL, 5ULL, 7ULL, 11ULL, 13ULL, 17ULL, 19ULL,
                                                23ULL, 29ULL, 31ULL, 37ULL};
    for (uint64_t p : small_primes) {
        if (n == p) {
            return true;
        }
        if ((n % p) == 0ULL) {
            return false;
        }
    }
    uint64_t d = n - 1ULL;
    unsigned int s = 0U;
    while ((d & 1ULL) == 0ULL) {
        d >>= 1U;
        ++s;
    }
    static constexpr uint64_t bases[7] = {2ULL,      325ULL,     9375ULL,      28178ULL,
                                          450775ULL, 9780504ULL, 1795265022ULL};
    for (uint64_t a : bases) {
        if ((a % n) == 0ULL) {
            continue;
        }
        uint64_t x = powmod64(a, d, n);
        if (x == 1ULL || x == n - 1ULL) {
            continue;
        }
        bool composite = true;
        for (unsigned int r = 1U; r < s; ++r) {
            x = mulmod64(x, x, n);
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

// Strict uint64 decimal parser (`^[0-9]+$`).
[[nodiscard]] inline bool parse_strict_u64(const std::string& s, uint64_t& out) noexcept {
    if (s.empty()) {
        return false;
    }
    uint64_t v = 0ULL;
    for (char ch : s) {
        if (ch < '0' || ch > '9') {
            return false;
        }
        uint64_t d = static_cast<uint64_t>(ch - '0');
        if (v > (UINT64_MAX - d) / 10ULL) {
            return false;
        }
        v = v * 10ULL + d;
    }
    out = v;
    return true;
}

// Parse CHALLENGE_ITEM line from Go orchestrator and extract 8 Sinclair-validated primes.
[[nodiscard]] inline bool parse_challenge_item_line(const std::string& line, int expected_idx,
                                                    std::array<uint64_t, 8>& out_primes) noexcept {
    if (line.size() > kMaxJSONLLineBytes) {
        return false;
    }
    if (line.find("\"CHALLENGE_ITEM\"") == std::string::npos) {
        return false;
    }
    // Check item_index matches expected_idx
    auto idx_pos = line.find("\"item_index\":");
    if (idx_pos == std::string::npos) {
        return false;
    }
    idx_pos += 13ULL;
    while (idx_pos < line.size() && line[idx_pos] == ' ') {
        ++idx_pos;
    }
    size_t idx_end = idx_pos;
    while (idx_end < line.size() && line[idx_end] >= '0' && line[idx_end] <= '9') {
        ++idx_end;
    }
    uint64_t parsed_idx = 0ULL;
    if (!parse_strict_u64(line.substr(idx_pos, idx_end - idx_pos), parsed_idx) ||
        parsed_idx != static_cast<uint64_t>(expected_idx)) {
        return false;
    }
    // Extract "primes":[...] array of 8 string elements
    auto p_pos = line.find("\"primes\":");
    if (p_pos == std::string::npos) {
        return false;
    }
    auto br_open = line.find('[', p_pos);
    auto br_close = line.find(']', br_open);
    if (br_open == std::string::npos || br_close == std::string::npos) {
        return false;
    }
    size_t cur = br_open + 1ULL;
    for (size_t i = 0ULL; i < kChallengePrimeCount; ++i) {
        auto q1 = line.find('"', cur);
        if (q1 == std::string::npos || q1 >= br_close) {
            return false;
        }
        auto q2 = line.find('"', q1 + 1ULL);
        if (q2 == std::string::npos || q2 >= br_close) {
            return false;
        }
        uint64_t val = 0ULL;
        if (!parse_strict_u64(line.substr(q1 + 1ULL, q2 - q1 - 1ULL), val)) {
            return false;
        }
        if (val < 2ULL || !is_prime_u64_sinclair(val)) {
            return false;
        }
        out_primes[i] = val;
        cur = q2 + 1ULL;
    }
    // Reject extra items
    if (line.find('"', cur) < br_close) {
        return false;
    }
    return true;
}

[[nodiscard]] inline std::string format_init_calc_line(const std::string& engine,
                                                       uint64_t target_n) {
    std::ostringstream os;
    os << "{\"type\":\"INIT\",\"protocol_version\":" << kProtocolVersion << ",\"engine\":\""
       << engine << "\",\"mode\":\"calc\",\"item_count\":1,\"targets\":[" << target_n << "]}";
    return os.str();
}

[[nodiscard]] inline std::string format_init_stream_line(const std::string& engine,
                                                         const std::string& mode, uint64_t start,
                                                         uint64_t end, uint64_t step,
                                                         bool has_step) {
    std::ostringstream os;
    os << "{\"type\":\"INIT\",\"protocol_version\":" << kProtocolVersion << ",\"engine\":\""
       << engine << "\",\"mode\":\"" << mode << "\",\"start\":" << start << ",\"end\":" << end;
    if (has_step) {
        os << ",\"step\":" << step;
    }
    os << "}";
    return os.str();
}

[[nodiscard]] inline std::string format_commit_item_line(int idx, uint64_t n, uint64_t bitlen,
                                                         uint64_t num_limbs,
                                                         const std::string& step_op,
                                                         const std::string& sha256_hex,
                                                         const std::string& sci,
                                                         double compute_ms) {
    std::ostringstream os;
    os.setf(std::ios::fixed);
    os.precision(3);
    os << "{\"type\":\"COMMIT_ITEM\",\"protocol_version\":" << kProtocolVersion
       << ",\"item_index\":" << idx << ",\"n\":" << n << ",\"bitlen\":" << bitlen
       << ",\"num_limbs\":" << num_limbs << ",\"step_op\":\"" << step_op << "\",\"sha256\":\""
       << sha256_hex << "\",\"sci\":\"" << sci << "\",\"compute_ms\":" << compute_ms << "}";
    return os.str();
}

[[nodiscard]] inline std::string format_proof_item_line(
    int idx, const std::array<uint64_t, 8>& fn_mod_p, const std::array<uint64_t, 8>& fnm1_mod_p,
    bool cassini_ok, bool step_check_ok, bool tail_zero_ok, double verify_ms) {
    std::ostringstream os;
    os.setf(std::ios::fixed);
    os.precision(3);
    os << "{\"type\":\"PROOF_ITEM\",\"protocol_version\":" << kProtocolVersion
       << ",\"item_index\":" << idx << ",\"fn_mod_p\":[";
    for (size_t i = 0ULL; i < 8ULL; ++i) {
        if (i > 0ULL) {
            os << ',';
        }
        os << '"' << fn_mod_p[i] << '"';
    }
    os << "],\"fnm1_mod_p\":[";
    for (size_t i = 0ULL; i < 8ULL; ++i) {
        if (i > 0ULL) {
            os << ',';
        }
        os << '"' << fnm1_mod_p[i] << '"';
    }
    os << "],\"cassini_ok\":" << (cassini_ok ? "true" : "false")
       << ",\"step_check_ok\":" << (step_check_ok ? "true" : "false")
       << ",\"tail_zero_ok\":" << (tail_zero_ok ? "true" : "false")
       << ",\"verify_ms\":" << verify_ms << "}";
    return os.str();
}

[[nodiscard]] inline std::string format_done_calc_line(int items_verified, double compute_ms,
                                                       double verify_ms) {
    std::ostringstream os;
    os.setf(std::ios::fixed);
    os.precision(3);
    os << "{\"type\":\"DONE\",\"protocol_version\":" << kProtocolVersion
       << ",\"items_verified\":" << items_verified << ",\"total_compute_ms\":" << compute_ms
       << ",\"total_verify_ms\":" << verify_ms << "}";
    return os.str();
}

[[nodiscard]] inline std::string format_done_range_line(
    uint64_t count, double seed_ms, double step_ms, uint64_t last_bitlen,
    const std::string& last_sci, uint64_t total_bits, bool include_digest,
    const std::array<std::string, 3>& digest_hex) {
    std::ostringstream os;
    os.setf(std::ios::fixed);
    os.precision(3);
    double total_ms = seed_ms + step_ms;
    os << "{\"type\":\"DONE\",\"protocol_version\":" << kProtocolVersion << ",\"count\":" << count
       << ",\"total_compute_ms\":" << total_ms << ",\"seed_ms\":" << seed_ms
       << ",\"step_ms\":" << step_ms << ",\"last_bitlen\":" << last_bitlen
       << ",\"last_sci\":\"" << last_sci << "\",\"total_bits\":" << total_bits;
    if (include_digest) {
        os << ",\"digest\":{\"xor64\":\"" << digest_hex[0] << "\",\"sum64\":\"" << digest_hex[1]
           << "\",\"indexed_mix_xor64\":\"" << digest_hex[2] << "\"}";
    }
    os << "}";
    return os.str();
}

[[nodiscard]] inline std::string format_done_stream_line(
    uint64_t count, double total_compute_ms, const std::string& last_sci, bool include_digest,
    const std::array<std::string, 3>& digest_hex, bool include_bf512, uint64_t bf512_count,
    const std::string& sha256_file) {
    std::ostringstream os;
    os.setf(std::ios::fixed);
    os.precision(3);
    os << "{\"type\":\"DONE\",\"protocol_version\":" << kProtocolVersion << ",\"count\":" << count
       << ",\"total_compute_ms\":" << total_compute_ms;
    if (!last_sci.empty()) {
        os << ",\"last_sci\":\"" << last_sci << "\"";
    }
    if (include_digest) {
        os << ",\"digest\":{\"xor64\":\"" << digest_hex[0] << "\",\"sum64\":\"" << digest_hex[1]
           << "\",\"indexed_mix_xor64\":\"" << digest_hex[2] << "\"}";
    }
    if (include_bf512) {
        os << ",\"fallback_bf512_count\":" << bf512_count;
    }
    if (!sha256_file.empty()) {
        os << ",\"sha256_file\":\"" << sha256_file << "\"";
    }
    os << "}";
    return os.str();
}

} // namespace fib::common
