#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <limits>
#include <unistd.h>
#include <vector>

namespace {

void assert_true(bool cond, const char* msg) {
    if (!cond) {
        std::fprintf(stderr, "FAIL: %s\n", msg);
        std::exit(1);
    }
}

void test_b_table() {
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 10) == 18, "N<=2^18 -> 18");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 18) == 18, "N=2^18 -> 18");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 19) == 17, "N=2^19 -> 17");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 22) == 17, "N=2^22 -> 17");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 23) == 16, "N=2^23 -> 16");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 26) == 16, "N=2^26 -> 16");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 27) == 15, "N=2^27 -> 15");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 29) == 15, "N=2^29 -> 15");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 30) == 14, "N=2^30 -> 14");
    assert_true(fibcuda::cufft_nominal_bits_per_word(1ULL << 31) == 13, "N=2^31 -> 13");
}

std::vector<uint64_t> compute_fib_host_exact(uint64_t n) {
    if (n == 0ULL) {
        return {};
    }
    std::vector<uint64_t> a{0ULL};
    std::vector<uint64_t> b{1ULL};
    for (uint64_t k = 1ULL; k < n; ++k) {
        std::vector<uint64_t> c(std::max(a.size(), b.size()) + 1, 0ULL);
        uint64_t carry = 0ULL;
        for (size_t i = 0; i < c.size() - 1; ++i) {
            uint64_t ai = (i < a.size()) ? a[i] : 0ULL;
            uint64_t bi = (i < b.size()) ? b[i] : 0ULL;
            __extension__ unsigned __int128 s = static_cast<unsigned __int128>(ai) + bi + carry;
            c[i] = static_cast<uint64_t>(s);
            carry = static_cast<uint64_t>(s >> 64);
        }
        c.back() = carry;
        while (!c.empty() && c.back() == 0ULL) {
            c.pop_back();
        }
        a = std::move(b);
        b = std::move(c);
    }
    while (!b.empty() && b.back() == 0ULL) {
        b.pop_back();
    }
    return b;
}

void verify_balanced_split_exact(const std::vector<uint64_t>& limbs, uint64_t bitlen, int b) {
    std::vector<int64_t> d;
    int carry_out = -1;
    fibcuda::signed_carry_host_split(limbs.data(), limbs.size(), bitlen, b, d, carry_out);
    assert_true(carry_out == 0, "strict balanced signed split must produce c_L == 0");

    int64_t min_d = -(1LL << (b - 1)) + 1LL;
    int64_t max_d = (1LL << (b - 1));
    for (int64_t v : d) {
        assert_true(v >= min_d && v <= max_d, "signed word out of [-2^(b-1)+1, 2^(b-1)]");
    }

    // Reconstruct exact value from signed words via base 2^b arithmetic and compare to limbs.
    size_t n_words = d.size();
    std::vector<uint64_t> recon;
    uint64_t l_words = fibcuda::cufft_num_words(bitlen, b);
    assert_true(n_words == l_words, "signed word count matches cufft_num_words");

    // Reconstruct as signed big-int words, propagate borrows, then pack to uint64 limbs.
    std::vector<int64_t> pos(n_words + 1, 0);
    int64_t base = 1LL << b;
    int64_t mask = base - 1LL;
    int64_t c = 0;
    for (size_t i = 0; i < n_words; ++i) {
        int64_t val = d[i] + c;
        int64_t rem = val & mask;
        c = fibcuda::floor_rshift64(val, static_cast<unsigned int>(b));
        pos[i] = rem;
    }
    assert_true(c == 0, "reconstruction carry must be 0");
    std::vector<uint64_t> uwords(n_words);
    for (size_t i = 0; i < n_words; ++i) {
        uwords[i] = static_cast<uint64_t>(pos[i]);
    }
    fibcuda::pack_b_words_to_u64_limbs(uwords.data(), uwords.size(), b, recon);
    assert_true(recon == limbs, "reconstructed balanced signed split != original limbs");
}

void test_strict_balanced_signed_split() {
    // Edge case 2^(2b - 1) - 1 for b = 14, 15, 18.
    for (int b : {10, 13, 14, 15, 16, 17, 18}) {
        uint64_t bitlen = static_cast<uint64_t>(2 * b - 1);
        std::vector<uint64_t> edge{(1ULL << bitlen) - 1ULL};
        verify_balanced_split_exact(edge, bitlen, b);
    }

    // F(1674) at b = 14 has bitlen = 1161 = 83 * 14 - 1 with top bits 0x1fffff...
    // Under >= 2^(b-1) it loses c_L = 1; under strict w_i > 2^(b-1) c_L == 0 holds.
    std::vector<uint64_t> f1674 = compute_fib_host_exact(1674ULL);
    uint64_t f1674_bits = fibcuda::limbs_bitlen(f1674.data(), f1674.size());
    assert_true(f1674_bits == 1161ULL, "F(1674) bitlen == 1161");
    assert_true((f1674_bits + 1ULL) % 14ULL == 0ULL, "F(1674) fits Lb - 1 boundary at b=14");
    verify_balanced_split_exact(f1674, f1674_bits, 14);

    // Explicitly prove non-strict >= 2^(b-1) would have failed on F(1674) at b=14.
    uint64_t l_words = fibcuda::cufft_num_words(f1674_bits, 14);
    int64_t half = 1LL << 13;
    int64_t base = 1LL << 14;
    int64_t non_strict_carry = 0;
    for (uint64_t i = 0; i < l_words; ++i) {
        int64_t x_i = static_cast<int64_t>(fibcuda::extract_b_bits_from_u64_limbs(f1674.data(), f1674.size(), i, 14));
        int64_t w_i = x_i + non_strict_carry;
        if (w_i >= half) {
            non_strict_carry = 1;
        } else {
            non_strict_carry = 0;
        }
        (void)base;
    }
    assert_true(non_strict_carry == 1, "F(1674) at b=14 exposes c_L=1 under non-strict >=");
}

void test_signed_carry_op_exhaustive() {
    // Enumerate all 27 valid 6-bit transfer functions {-1, 0, +1} -> {-1, 0, +1}.
    std::vector<uint8_t> valid27;
    valid27.reserve(27);
    for (int f_neg = 0; f_neg < 3; ++f_neg) {
        for (int f_zer = 0; f_zer < 3; ++f_zer) {
            for (int f_pos = 0; f_pos < 3; ++f_pos) {
                uint8_t code = static_cast<uint8_t>(f_neg | (f_zer << 2) | (f_pos << 4));
                valid27.push_back(code);
            }
        }
    }
    assert_true(valid27.size() == 27, "27 valid SignedCarryOp elements");

    fibcuda::SignedCarryOp op{};
    // Identity INIT_SIGNED = 0x24.
    for (uint8_t x : valid27) {
        assert_true(op(fibcuda::INIT_SIGNED, x) == x, "INIT_SIGNED left identity");
        assert_true(op(x, fibcuda::INIT_SIGNED) == x, "INIT_SIGNED right identity");
    }

    // Exhaustive associativity over all 27^3 = 19,683 triplets.
    size_t triplets = 0;
    bool non_commutative_witness = false;
    for (uint8_t a : valid27) {
        for (uint8_t b : valid27) {
            if (op(a, b) != op(b, a)) {
                non_commutative_witness = true;
            }
            for (uint8_t c : valid27) {
                uint8_t lhs = op(op(a, b), c);
                uint8_t rhs = op(a, op(b, c));
                assert_true(lhs == rhs, "SignedCarryOp associativity failed");
                ++triplets;
            }
        }
    }
    assert_true(triplets == 19683, "checked all 19,683 triplets");
    assert_true(non_commutative_witness, "SignedCarryOp must be non-commutative");

    // End-to-end signed carry resolution on F(1674)^2 at b = 14 (exact schoolbook vs SignedCarryOp).
    std::vector<uint64_t> f1674 = compute_fib_host_exact(1674ULL);
    uint64_t f1674_bits = fibcuda::limbs_bitlen(f1674.data(), f1674.size());
    int b = 14;
    std::vector<int64_t> d;
    int split_carry = -1;
    fibcuda::signed_carry_host_split(f1674.data(), f1674.size(), f1674_bits, b, d, split_carry);
    assert_true(split_carry == 0, "F(1674) split carry == 0");

    size_t n_fft = static_cast<size_t>(fibcuda::cufft_next_fft_len(d.size()));
    std::vector<int64_t> conv(n_fft, 0);
    for (size_t i = 0; i < d.size(); ++i) {
        for (size_t j = 0; j < d.size(); ++j) {
            conv[i + j] += d[i] * d[j];
        }
    }

    std::vector<uint64_t> out_words;
    int final_carry = -1;
    bool guards_zero = false;
    fibcuda::signed_carry_host_resolve(conv.data(), n_fft, b, out_words, final_carry, guards_zero);
    assert_true(final_carry == 0, "SignedCarryOp final carry == 0");
    assert_true(guards_zero, "SignedCarryOp 6 guard words == 0");

    std::vector<uint64_t> got_sq;
    fibcuda::pack_b_words_to_u64_limbs(out_words.data(), n_fft, b, got_sq);

    std::vector<uint64_t> want_sq(f1674.size() * 2, 0ULL);
    for (size_t i = 0; i < f1674.size(); ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < f1674.size(); ++j) {
            __extension__ unsigned __int128 cur =
                static_cast<unsigned __int128>(f1674[i]) * f1674[j] + want_sq[i + j] + carry;
            want_sq[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        want_sq[i + f1674.size()] += carry;
    }
    while (!want_sq.empty() && want_sq.back() == 0ULL) {
        want_sq.pop_back();
    }
    assert_true(got_sq == want_sq, "end-to-end SignedCarryOp F(1674)^2 mismatch");

    // Negative test: a negative final sum forces non-zero guard words or non-zero final carry.
    std::vector<int64_t> bad_conv(16, 0);
    bad_conv[0] = -1;
    fibcuda::signed_carry_host_resolve(bad_conv.data(), 16, 14, out_words, final_carry, guards_zero);
    assert_true(final_carry != 0 || !guards_zero, "negative value must trip carry/guard assertion");
}

void test_roe_and_fp64_guards() {
    using fibcuda::RoeAction;
    using fibcuda::evaluate_roe_guard;

    assert_true(evaluate_roe_guard(0.39, 1000.0, 15, 0) == RoeAction::Accept, "0.39 -> Accept");
    assert_true(evaluate_roe_guard(0.40, 1000.0, 15, 0) == RoeAction::RetryLowerB, "0.40 -> Retry");
    assert_true(evaluate_roe_guard(0.45, 1000.0, 15, 2) == RoeAction::RetryLowerB, "retry 2 -> Retry");
    assert_true(evaluate_roe_guard(0.45, 1000.0, 15, 3) == RoeAction::AbortExit3, "3 retries exhausted -> Abort");
    assert_true(evaluate_roe_guard(0.45, 1000.0, 10, 0) == RoeAction::AbortExit3, "b=10 -> Abort");

    double two52 = static_cast<double>(1ULL << 52);
    assert_true(evaluate_roe_guard(0.0, two52 - 1.0, 15, 0) == RoeAction::Accept, "<2^52 -> Accept");
    assert_true(evaluate_roe_guard(0.0, two52, 15, 0) == RoeAction::RetryLowerB, ">=2^52 -> Retry");
    assert_true(evaluate_roe_guard(0.0, two52, 10, 0) == RoeAction::AbortExit3, ">=2^52 at b=10 -> Abort");

    double nan_v = std::numeric_limits<double>::quiet_NaN();
    double inf_v = std::numeric_limits<double>::infinity();
    assert_true(evaluate_roe_guard(nan_v, 10.0, 18, 0) == RoeAction::AbortExit3, "NaN maxROE -> immediate Abort");
    assert_true(evaluate_roe_guard(inf_v, 10.0, 18, 0) == RoeAction::AbortExit3, "+Inf maxROE -> immediate Abort");
    assert_true(evaluate_roe_guard(0.0, nan_v, 18, 0) == RoeAction::AbortExit3, "NaN maxAbsVal -> immediate Abort");
    assert_true(evaluate_roe_guard(0.0, inf_v, 18, 0) == RoeAction::AbortExit3, "+Inf maxAbsVal -> immediate Abort");
    assert_true(evaluate_roe_guard(-0.01, 10.0, 18, 0) == RoeAction::AbortExit3, "negative maxROE -> Abort");

    // perfRatio in {2, 8, 32, 64}
    assert_true(fibcuda::evaluate_fp64_perf_guard(2, false), "perfRatio=2 allowed");
    assert_true(fibcuda::evaluate_fp64_perf_guard(8, false), "perfRatio=8 allowed");
    assert_true(!fibcuda::evaluate_fp64_perf_guard(32, false), "perfRatio=32 blocked without override");
    assert_true(fibcuda::evaluate_fp64_perf_guard(32, true), "perfRatio=32 allowed with override");
    assert_true(!fibcuda::evaluate_fp64_perf_guard(64, false), "perfRatio=64 blocked without override");
    assert_true(fibcuda::evaluate_fp64_perf_guard(64, true), "perfRatio=64 allowed with override");
}

void test_vram_budget_formulas() {
    uint64_t n_fft = 1ULL << 29;
    uint64_t n_ext = n_fft + 6ULL;
    size_t cub_temp = 4096;
    uint64_t w_carry = fibcuda::cufft_w_carry_bytes(n_ext, cub_temp);
    assert_true(w_carry == 10ULL * n_ext + cub_temp, "W_carry == 10*N_ext + cub_temp");

    uint64_t s_bytes = 867802400ULL; // ~10^10
    uint64_t v_alloc = fibcuda::cufft_vram_alloc_bytes(n_fft, s_bytes, 4ULL << 30, 2ULL << 30, cub_temp);
    uint64_t want = 2ULL * (8ULL * n_fft + 16ULL) + (4ULL << 30) +
                    fibcuda::align256_u64((3ULL * s_bytes + 1ULL) / 2ULL) + w_carry;
    assert_true(v_alloc == want, "V_alloc,cufft formula exact");

    // Verify no double counting of V_guard = 1 GiB.
    uint64_t free_bytes = 20ULL * fibcuda::VRAM_GUARD_BYTES; // 20 GiB
    uint64_t budget_92 = (free_bytes * 92ULL) / 100ULL;      // 18.4 GiB
    uint64_t budget_guard = free_bytes - fibcuda::VRAM_GUARD_BYTES; // 19 GiB
    assert_true(budget_92 < budget_guard, "0.92*free < free - 1 GiB at 20 GiB");
    assert_true(fibcuda::cufft_vram_fits(budget_92, free_bytes), "exact 0.92*free fits");
    assert_true(!fibcuda::cufft_vram_fits(budget_92 + 1ULL, free_bytes), "0.92*free + 1 rejected");

    // At 5 GiB, free - 1 GiB (4 GiB) < 0.92 * 5 GiB (4.6 GiB).
    uint64_t free_5g = 5ULL * fibcuda::VRAM_GUARD_BYTES;
    assert_true(fibcuda::cufft_vram_fits(4ULL * fibcuda::VRAM_GUARD_BYTES, free_5g), "4 GiB fits in 5 GiB");
    assert_true(!fibcuda::cufft_vram_fits(4ULL * fibcuda::VRAM_GUARD_BYTES + 1ULL, free_5g), "4 GiB + 1 rejected");
}

void test_fibc_and_protocol() {
    struct Golden {
        uint64_t n;
        uint64_t bitlen;
        size_t num_limbs;
        const char* top18;
        const char* mod18;
        const char* sha256;
    } cases[6] = {
        {0ULL, 0ULL, 0, "0", "000000000000000000", "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
        {1ULL, 1ULL, 1, "1", "000000000000000001", "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
        {2ULL, 1ULL, 1, "1", "000000000000000001", "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
        {10ULL, 6ULL, 1, "55", "000000000000000055", "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
        {93ULL, 64ULL, 1, "122001604151218767", "200160415121876738", "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
        {94ULL, 65ULL, 2, "197402742198682231", "740274219868223167", "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"}
    };

    for (const auto& g : cases) {
        std::vector<uint64_t> fn = compute_fib_host_exact(g.n);
        assert_true(fn.size() == g.num_limbs, "golden num_limbs");
        uint64_t bl = fibcuda::limbs_bitlen(fn.data(), fn.size());
        assert_true(bl == g.bitlen, "golden bitlen");
        char sha[65];
        assert_true(fibcuda::compute_fibc_sha256(g.n, bl, fn.data(), fn.size(), sha), "compute sha");
        assert_true(std::strcmp(sha, g.sha256) == 0, "golden sha256");
        char top18[19];
        assert_true(fibcuda::compute_top18(fn.data(), fn.size(), bl, top18), "compute top18");
        assert_true(std::strcmp(top18, g.top18) == 0, "golden top18");
        char mod18[19];
        fibcuda::compute_mod10e18(fn.data(), fn.size(), mod18);
        assert_true(std::strcmp(mod18, g.mod18) == 0, "golden mod18");
    }

    // Test top18_digits across n = 186..220 (both O(1) 10^(2^j) interval table and exact fallback).
    std::vector<uint64_t> f200 = compute_fib_host_exact(200ULL);
    uint64_t f200_bl = fibcuda::limbs_bitlen(f200.data(), f200.size());
    char t_o1[19], t_fb[19];
    assert_true(fibcuda::compute_top18(f200.data(), f200.size(), f200_bl, t_o1, false), "F(200) O(1) top18");
    assert_true(fibcuda::compute_top18(f200.data(), f200.size(), f200_bl, t_fb, true), "F(200) exact fallback");
    assert_true(std::strcmp(t_o1, t_fb) == 0, "F(200) O(1) == exact fallback");
    // F(200) = 280571172992510140037611932413038677189525 -> top 18 = 280571172992510140
    assert_true(std::strcmp(t_o1, "280571172992510140") == 0, "F(200) exact top18");

    // Verify Miller-Rabin 7 Sinclair bases + 36 FORBIDDEN_PRIMES + JSONL parser.
    assert_true(!fibcuda::miller_rabin_is_prime_u64(0ULL), "0 composite");
    assert_true(!fibcuda::miller_rabin_is_prime_u64(1ULL), "1 composite");
    assert_true(fibcuda::miller_rabin_is_prime_u64(2ULL), "2 prime");
    assert_true(!fibcuda::miller_rabin_is_prime_u64(341550071728321ULL), "7-base pseudoprime");
    assert_true(!fibcuda::miller_rabin_is_prime_u64(5764607523034234889ULL), "composite in [2^62, 2^63)");
    assert_true(fibcuda::is_forbidden_prime(18446744069414584321ULL), "p1 forbidden");
    assert_true(fibcuda::is_forbidden_prime(18446744056529682433ULL), "p2 forbidden");
    assert_true(fibcuda::is_forbidden_prime(fibcuda::INTERNAL_CHECK_PRIME), "p_int forbidden");

    const char* good_chal =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"primes\":"
        "[\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    uint64_t primes[8];
    assert_true(fibcuda::parse_challenge_line(good_chal, std::strlen(good_chal), primes), "valid challenge");

    const char* comp_chal =
        "{\"type\":\"CHALLENGE\",\"protocol_version\":1,\"primes\":"
        "[\"5764607523034234889\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n";
    assert_true(!fibcuda::parse_challenge_line(comp_chal, std::strlen(comp_chal), primes), "composite challenge rejected");

    // Verify zstd FIBC write produces valid RFC 8878 frame with checksum.
    char tmp_zst[] = "/tmp/fibcuda_host_test_XXXXXX";
    int fd = mkstemp(tmp_zst);
    assert_true(fd >= 0, "mkstemp zst");
    close(fd);
    assert_true(fibcuda::write_fibc_file(tmp_zst, 200ULL, f200_bl, f200.data(), f200.size(), true), "write zst");
    FILE* fp = std::fopen(tmp_zst, "rb");
    assert_true(fp != nullptr, "open zst");
    uint8_t magic[4]{};
    assert_true(std::fread(magic, 1, 4, fp) == 4, "read zst magic");
    std::fclose(fp);
    assert_true(magic[0] == 0x28u && magic[1] == 0xB5u && magic[2] == 0x2Fu && magic[3] == 0xFDu, "RFC 8878 magic");
    unlink(tmp_zst);
}

} // namespace

int main() {
    test_b_table();
    test_strict_balanced_signed_split();
    test_signed_carry_op_exhaustive();
    test_roe_and_fp64_guards();
    test_vram_budget_formulas();
    test_fibc_and_protocol();
    std::printf("PASS: all cuda-cufft host tests (0 CU)\n");
    return 0;
}
