#include "sci_stream.hpp"
#include "../src/cpu_ops.hpp"

#include <cassert>
#include <cstdint>
#include <gmp.h>
#include <iostream>
#include <sstream>
#include <vector>

namespace {

using fib::common::detail::SciU128;

// Exact GMP base-10 integer oracle via mpz_tdiv_qr (round-half-to-even, zero string conversion).
void mpz_to_exact_sci_qe(const mpz_t val, int precision, SciU128& out_q, uint64_t& out_e) {
    if (mpz_sgn(val) == 0) {
        out_q = {0ULL, 0ULL};
        out_e = 0ULL;
        return;
    }
    size_t bl = mpz_sizeinbase(val, 2);
    uint64_t e = fib::common::detail::mulhi64(static_cast<uint64_t>(bl - 1ULL),
                                              fib::common::kLog10TwoFrac64);
    mpz_t p10, p10_next, d, q, r, two_r;
    mpz_inits(p10, p10_next, d, q, r, two_r, nullptr);
    mpz_ui_pow_ui(p10, 10UL, static_cast<unsigned long>(e));
    mpz_mul_ui(p10_next, p10, 10UL);
    while (mpz_cmp(val, p10_next) >= 0) {
        ++e;
        mpz_set(p10, p10_next);
        mpz_mul_ui(p10_next, p10, 10UL);
    }
    while (e > 0ULL && mpz_cmp(val, p10) < 0) {
        --e;
        mpz_ui_pow_ui(p10, 10UL, static_cast<unsigned long>(e));
    }

    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    auto mpz_to_sciu128 = [](const mpz_t z) -> SciU128 {
        size_t n = mpz_size(z);
        uint64_t lo = (n >= 1ULL) ? static_cast<uint64_t>(mpz_getlimbn(z, 0)) : 0ULL;
        uint64_t hi = (n >= 2ULL) ? static_cast<uint64_t>(mpz_getlimbn(z, 1)) : 0ULL;
        return {hi, lo};
    };

    if (e <= p_minus1) {
        mpz_ui_pow_ui(d, 10UL, static_cast<unsigned long>(p_minus1 - e));
        mpz_mul(q, val, d);
        out_q = mpz_to_sciu128(q);
    } else {
        mpz_ui_pow_ui(d, 10UL, static_cast<unsigned long>(e - p_minus1));
        mpz_tdiv_qr(q, r, val, d);
        mpz_mul_2exp(two_r, r, 1UL);
        int cmp = mpz_cmp(two_r, d);
        SciU128 mant = mpz_to_sciu128(q);
        if (cmp > 0 || (cmp == 0 && (mant.lo & 1ULL) == 1ULL)) {
            mant = fib::common::detail::sci_u128_add(mant, {0ULL, 1ULL});
        }
        if (fib::common::detail::sci_u128_cmp(
                mant, fib::common::detail::kPow10U128[static_cast<size_t>(precision)]) == 0) {
            mant = fib::common::detail::kPow10U128[static_cast<size_t>(precision - 1)];
            ++e;
        }
        out_q = mant;
    }
    out_e = e;
    mpz_clears(p10, p10_next, d, q, r, two_r, nullptr);
}

void test_gmp_parity_15k_terms() {
    constexpr uint64_t kEnd = 3000ULL;
    const int precs[] = {1, 2, 7, 15, 18, 19, 34};

    // Precompute exact F(0..3000) via GMP
    std::vector<mpz_t> fibs(kEnd + 1ULL);
    for (uint64_t i = 0ULL; i <= kEnd; ++i) {
        mpz_init(fibs[i]);
    }
    mpz_set_ui(fibs[0], 0UL);
    mpz_set_ui(fibs[1], 1UL);
    for (uint64_t i = 2ULL; i <= kEnd; ++i) {
        mpz_add(fibs[i], fibs[i - 1ULL], fibs[i - 2ULL]);
    }

    uint64_t total_checked = 0ULL;
    for (int P : precs) {
        fib::common::SciStreamStats st{};
        bool ok = fib::common::run_sci_stream_slice(
            0ULL, kEnd, P, st, [&](uint64_t k, SciU128 q, uint64_t e_out) -> bool {
                SciU128 want_q{};
                uint64_t want_e = 0ULL;
                mpz_to_exact_sci_qe(fibs[k], P, want_q, want_e);
                assert(q.hi == want_q.hi && q.lo == want_q.lo);
                assert(e_out == want_e);
                ++total_checked;
                return true;
            });
        assert(ok);
    }
    assert(total_checked == 7ULL * (kEnd + 1ULL));
    assert(total_checked >= 14240ULL);

    // Cross-anchor L_anchor = 65536 boundary parity vs GMP
    mpz_t f_anch;
    mpz_init(f_anch);
    for (int P : {7, 18, 19, 34}) {
        fib::common::SciStreamStats st{};
        bool ok = fib::common::run_sci_stream_slice(
            65530ULL, 65810ULL, P, st, [&](uint64_t k, SciU128 q, uint64_t e_out) -> bool {
                mpz_fib_ui(f_anch, static_cast<unsigned long>(k));
                SciU128 want_q{};
                uint64_t want_e = 0ULL;
                mpz_to_exact_sci_qe(f_anch, P, want_q, want_e);
                assert(q.hi == want_q.hi && q.lo == want_q.lo);
                assert(e_out == want_e);
                return true;
            });
        assert(ok);
    }
    mpz_clear(f_anch);

    for (uint64_t i = 0ULL; i <= kEnd; ++i) {
        mpz_clear(fibs[i]);
    }
    std::cout << "test_sci_stream: 0/" << total_checked
              << " exact GMP parity + L_anchor boundary OK\n";
}

void test_205_forced_bf512_fallbacks() {
    // 205 forced tiebreak_bf512 evaluations across 251..14600 (every 70 terms -> 205 triggers!)
    // Verified bit-for-bit against exact GMP for both P=7 (Q64.64) and P=34 (Q116.76).
    mpz_t ga, gb, gsum;
    mpz_inits(ga, gb, gsum, nullptr);
    mpz_fib_ui(ga, 251UL);
    mpz_fib_ui(gb, 252UL);

    constexpr uint64_t kStart = 251ULL;
    constexpr uint64_t kEnd = 14560ULL; // 205 multiples of 70 in [280 .. 14560]
    std::vector<SciU128> want_q7(kEnd - kStart + 1ULL), want_q34(kEnd - kStart + 1ULL);
    std::vector<uint64_t> want_e7(kEnd - kStart + 1ULL), want_e34(kEnd - kStart + 1ULL);

    for (uint64_t k = kStart; k <= kEnd; ++k) {
        if ((k % 70ULL) == 0ULL) {
            mpz_to_exact_sci_qe(ga, 7, want_q7[k - kStart], want_e7[k - kStart]);
            mpz_to_exact_sci_qe(ga, 34, want_q34[k - kStart], want_e34[k - kStart]);
        }
        mpz_add(gsum, ga, gb);
        mpz_set(ga, gb);
        mpz_set(gb, gsum);
    }
    mpz_clears(ga, gb, gsum, nullptr);

    fib::common::SciStreamStats st7{}, st34{};
    uint64_t checked7 = 0ULL, checked34 = 0ULL;
    bool ok7 = fib::common::run_sci_stream_slice(
        kStart, kEnd, 7, st7,
        [&](uint64_t k, SciU128 q, uint64_t e_out) -> bool {
            if ((k % 70ULL) == 0ULL) {
                assert(q.hi == want_q7[k - kStart].hi && q.lo == want_q7[k - kStart].lo);
                assert(e_out == want_e7[k - kStart]);
                ++checked7;
            }
            return true;
        },
        /*forced_bf512_modulus=*/70ULL);
    assert(ok7);
    assert(st7.bf512_fallbacks >= 205ULL && checked7 == 205ULL);

    bool ok34 = fib::common::run_sci_stream_slice(
        kStart, kEnd, 34, st34,
        [&](uint64_t k, SciU128 q, uint64_t e_out) -> bool {
            if ((k % 70ULL) == 0ULL) {
                assert(q.hi == want_q34[k - kStart].hi && q.lo == want_q34[k - kStart].lo);
                assert(e_out == want_e34[k - kStart]);
                ++checked34;
            }
            return true;
        },
        /*forced_bf512_modulus=*/70ULL);
    assert(ok34);
    assert(st34.bf512_fallbacks >= 205ULL && checked34 == 205ULL);

    std::cout << "test_sci_stream: 205/205 forced BF512 PASS (P=7 & P=34)\n";
}

void test_rollover_86974243384_and_preflight() {
    // Decimal rollover test vector: n = 86974243384, P = 7 (GM-STREAM-05)
    // 86974243383..385 -> e_out = 18176541886, 18176541887, 18176541887 (post-rounding!)
    fib::common::SciStreamStats st{};
    std::vector<std::pair<SciU128, uint64_t>> got;
    bool ok = fib::common::run_sci_stream_slice(
        86974243383ULL, 86974243385ULL, 7, st,
        [&](uint64_t /*k*/, SciU128 q, uint64_t e_out) -> bool {
            got.emplace_back(q, e_out);
            return true;
        });
    assert(ok && got.size() == 3ULL);
    assert(got[0].second == 18176541886ULL);
    assert(got[1].second == 18176541887ULL);
    assert(got[2].second == 18176541887ULL);
    assert(got[1].first.lo == 1000000ULL);

    // Pre-flight N > 5.26T rejection -> exit 4
    fib::cpu::StreamJob over;
    over.start = fib::common::kMaxSciStreamN + 1ULL;
    over.end = fib::common::kMaxSciStreamN + 10ULL;
    over.format = fib::cpu::StreamOutFormat::Sci;
    over.out_path = "should_never_be_created.sci";
    std::ostringstream out, err;
    assert(fib::cpu::run_stream_worker(over, out, err) == 4);

    // Formatting sanity checks (n=0 -> "0", F(10)=55 P=1 -> "6e+01")
    fib::common::SciStreamStats st_fmt{};
    std::vector<std::string> fmt_got;
    assert(fib::common::run_sci_stream_slice(
        0ULL, 10ULL, 1, st_fmt, [&](uint64_t /*k*/, SciU128 q, uint64_t e_out) -> bool {
            fmt_got.push_back(fib::common::format_sci_from_qe(q, e_out, 1));
            return true;
        }));
    assert(fmt_got.size() == 11ULL && fmt_got[0] == "0" && fmt_got[10] == "6e+01");
}

void mpf_binet_to_sci_qe(const mpf_t x, int precision, SciU128& out_q, uint64_t& out_e) {
    mp_exp_t exp2 = 0;
    (void)mpf_get_d_2exp(&exp2, x);
    uint64_t e = (exp2 > 1)
                     ? fib::common::detail::mulhi64(static_cast<uint64_t>(exp2 - 1),
                                                    fib::common::kLog10TwoFrac64)
                     : 0ULL;

    mpf_t ten, p10, p10_next, scale, scaled, floored, frac;
    mpf_inits(ten, p10, p10_next, scale, scaled, floored, frac, nullptr);
    mpf_set_ui(ten, 10UL);
    mpf_pow_ui(p10, ten, static_cast<unsigned long>(e));
    mpf_mul_ui(p10_next, p10, 10UL);
    while (mpf_cmp(x, p10_next) >= 0) {
        ++e;
        mpf_set(p10, p10_next);
        mpf_mul_ui(p10_next, p10, 10UL);
    }
    while (e > 0ULL && mpf_cmp(x, p10) < 0) {
        --e;
        mpf_pow_ui(p10, ten, static_cast<unsigned long>(e));
    }

    uint64_t p_minus1 = static_cast<uint64_t>(precision - 1);
    mpf_pow_ui(scale, ten, static_cast<unsigned long>(e - p_minus1));
    mpf_div(scaled, x, scale);
    mpf_floor(floored, scaled);
    mpf_sub(frac, scaled, floored);

    mpz_t qz;
    mpz_init(qz);
    mpz_set_f(qz, floored);
    size_t nlimbs = mpz_size(qz);
    SciU128 mant{
        (nlimbs >= 2ULL) ? static_cast<uint64_t>(mpz_getlimbn(qz, 1)) : 0ULL,
        (nlimbs >= 1ULL) ? static_cast<uint64_t>(mpz_getlimbn(qz, 0)) : 0ULL,
    };
    mpz_clear(qz);

    int cmp_half = mpf_cmp_d(frac, 0.5);
    if (cmp_half > 0 || (cmp_half == 0 && (mant.lo & 1ULL) == 1ULL)) {
        mant = fib::common::detail::sci_u128_add(mant, {0ULL, 1ULL});
    }
    if (fib::common::detail::sci_u128_cmp(
            mant, fib::common::detail::kPow10U128[static_cast<size_t>(precision)]) == 0) {
        mant = fib::common::detail::kPow10U128[static_cast<size_t>(precision - 1)];
        ++e;
    }
    out_q = mant;
    out_e = e;
    mpf_clears(ten, p10, p10_next, scale, scaled, floored, frac, nullptr);
}

void test_binet_250_digit_1m_to_100b_and_special_points() {
    // 1280-bit (~385 decimal digits > 250 digits) independent Binet oracle over [1M..100B]
    // covering decimal rollovers (86974243384, 100000119047) and quasi-half-points
    // (100000012426, 87082381724, 86529681780).
    const mp_bitcnt_t prev_prec = mpf_get_default_prec();
    mpf_set_default_prec(1280);

    mpf_t sqrt5, phi, one;
    mpf_inits(sqrt5, phi, one, nullptr);
    mpf_set_ui(one, 1UL);
    mpf_sqrt_ui(sqrt5, 5UL);
    mpf_add(phi, one, sqrt5);
    mpf_div_ui(phi, phi, 2UL);

    struct Slice {
        uint64_t start;
        uint64_t end;
    };
    const Slice slices[] = {
        {1000000ULL, 1000500ULL},
        {1000000000ULL, 1000000500ULL},
        {10000000000ULL, 10000000500ULL},
        {50000000000ULL, 50000000500ULL},
        {86529681700ULL, 86529681900ULL},
        {86974243300ULL, 86974243500ULL},
        {87082381650ULL, 87082381850ULL},
        {99999999500ULL, 100000000500ULL},
        {100000012350ULL, 100000012550ULL},
        {100000118950ULL, 100000119150ULL},
    };
    const int precs[] = {1, 7, 18, 34};

    uint64_t checked = 0ULL;
    mpf_t fa, fb, fnxt;
    mpf_inits(fa, fb, fnxt, nullptr);
    for (const auto& sl : slices) {
        size_t len = static_cast<size_t>((sl.end - sl.start) + 1ULL);
        mpf_pow_ui(fa, phi, static_cast<unsigned long>(sl.start));
        mpf_div(fa, fa, sqrt5);
        mpf_mul(fb, fa, phi);

        // Precompute Binet reference values along the slice
        std::vector<mpf_t> vals(len);
        for (size_t i = 0ULL; i < len; ++i) {
            mpf_init_set(vals[i], fa);
            mpf_add(fnxt, fa, fb);
            mpf_set(fa, fb);
            mpf_set(fb, fnxt);
        }

        for (int P : precs) {
            fib::common::SciStreamStats st{};
            bool ok = fib::common::run_sci_stream_slice(
                sl.start, sl.end, P, st, [&](uint64_t k, SciU128 q, uint64_t e_out) -> bool {
                    SciU128 want_q{};
                    uint64_t want_e = 0ULL;
                    mpf_binet_to_sci_qe(vals[static_cast<size_t>(k - sl.start)], P, want_q, want_e);
                    assert(q.hi == want_q.hi && q.lo == want_q.lo);
                    assert(e_out == want_e);
                    ++checked;
                    return true;
                });
            assert(ok);
        }
        for (size_t i = 0ULL; i < len; ++i) {
            mpf_clear(vals[i]);
        }
    }
    assert(checked >= 14240ULL);

    mpf_clears(fa, fb, fnxt, sqrt5, phi, one, nullptr);
    mpf_set_default_prec(prev_prec);
    std::cout << "test_sci_stream: 0/" << checked << " 250+ digit Binet 1M..100B parity OK\n";
}

} // namespace

int main() {
    test_gmp_parity_15k_terms();
    test_205_forced_bf512_fallbacks();
    test_rollover_86974243384_and_preflight();
    test_binet_250_digit_1m_to_100b_and_special_points();
    std::cout << "test_sci_stream: PASS\n";
    return 0;
}
