#include "fibc_io.hpp"
#include "l1_tiled.hpp"
#include "mul_sub.hpp"

#include <cassert>
#include <cstdint>
#include <fstream>
#include <gmp.h>
#include <iostream>
#include <random>
#include <string>
#include <vector>

namespace {

using namespace fib::common;

[[nodiscard]] std::vector<u64> mpz_to_limbs(const mpz_t z) {
    if (mpz_sgn(z) == 0) {
        return {};
    }
    size_t count = 0ULL;
    void* raw = mpz_export(nullptr, &count, -1, sizeof(u64), 0, 0, z);
    std::vector<u64> out(count);
    if (count > 0ULL && raw != nullptr) {
        std::memcpy(out.data(), raw, count * sizeof(u64));
    }
    if (raw != nullptr) {
        void (*free_fn)(void*, size_t);
        mp_get_memory_functions(nullptr, nullptr, &free_fn);
        free_fn(raw, count * sizeof(u64));
    }
    return out;
}

void limbs_to_mpz(const u64* limbs, size_t n, mpz_t out) {
    mpz_import(out, n, -1, sizeof(u64), 0, 0, limbs);
}

void test_mul_ladder_vs_gmp() {
    BumpArena arena(recommended_arena_words(4096ULL));
    std::mt19937_64 rng(0xfeedfaceULL);
    mpz_t ga, gb, gwant, ggot;
    mpz_inits(ga, gb, gwant, ggot, nullptr);

    // Cover Schoolbook (<32), Karatsuba (32..383), Toom-3 (384..2500), plus unbalanced shapes.
    const std::vector<std::pair<size_t, size_t>> shapes = {
        {1, 1},     {7, 3},      {31, 31},    {32, 32},     {47, 47},    {48, 48},
        {95, 64},   {200, 120},  {383, 383},  {384, 384},   {511, 511},  {512, 512},
        {600, 400}, {1200, 384}, {1500, 1500}};

    // Test both pseudorandom limbs and maximal saturated all-ones (0xffffffffffffffffULL) carry chains.
    for (int pat = 0; pat < 2; ++pat) {
        for (auto [na, nb] : shapes) {
            std::vector<u64> a(na), b(nb);
            if (pat == 0) {
                for (u64& v : a) {
                    v = rng();
                }
                for (u64& v : b) {
                    v = rng();
                }
                a.back() |= 1ULL;
                b.back() |= 1ULL;
            } else {
                std::fill(a.begin(), a.end(), ~0ULL);
                std::fill(b.begin(), b.end(), ~0ULL);
            }

            std::vector<u64> prod(na + nb + 2ULL, 0ULL);
            size_t np = mul_dispatch(a.data(), na, b.data(), nb, prod.data(), arena);
            limbs_to_mpz(a.data(), na, ga);
            limbs_to_mpz(b.data(), nb, gb);
            mpz_mul(gwant, ga, gb);
            limbs_to_mpz(prod.data(), np, ggot);
            assert(mpz_cmp(gwant, ggot) == 0);

            std::vector<u64> sq(2ULL * na + 2ULL, 0ULL);
            size_t nsq = sqr_dispatch(a.data(), na, sq.data(), arena);
            mpz_mul(gwant, ga, ga);
            limbs_to_mpz(sq.data(), nsq, ggot);
            assert(mpz_cmp(gwant, ggot) == 0);
        }
    }
    mpz_clears(ga, gb, gwant, ggot, nullptr);
}

void test_takahashi_fib_vs_gmp_and_vectors() {
    // Structural rules verification
    assert(!should_parallel_a2_c2(16ULL, 512ULL));
    assert(!should_parallel_a2_c2(24ULL, 511ULL));
    assert(should_parallel_a2_c2(24ULL, 512ULL));
    assert(should_parallel_a2_c2(24ULL, 8191ULL));
    assert(!should_parallel_a2_c2(24ULL, 8192ULL));
    assert(advance_uint64_prefix_split(93ULL).prefix == 46ULL);
    assert(advance_uint64_prefix_split(94ULL).prefix == 47ULL);

    const std::vector<u64> targets = {0ULL,   1ULL,    2ULL,     3ULL,      5ULL,     10ULL,
                                      92ULL,  93ULL,   94ULL,    95ULL,     186ULL,   187ULL,
                                      200ULL, 1000ULL, 10000ULL, 100000ULL, 1000000ULL};
    mpz_t gfn, gfnm1;
    mpz_inits(gfn, gfnm1, nullptr);

    for (u64 n : targets) {
        FibCalcResult r1 = compute_fibonacci_takahashi(n, 1ULL);
        FibCalcResult r24 = compute_fibonacci_takahashi(n, 24ULL);
        assert(r1.fn == r24.fn);
        assert(r1.fnm1 == r24.fnm1);
        assert(r1.cassini_ok && r1.step_check_ok && r1.tail_zero_ok);

        mpz_fib2_ui(gfn, gfnm1, static_cast<unsigned long>(n));
        std::vector<u64> want_fn = mpz_to_limbs(gfn);
        assert(r1.fn == want_fn);
        if (n >= 1ULL) {
            std::vector<u64> want_fnm1 = mpz_to_limbs(gfnm1);
            assert(r1.fnm1 == want_fnm1);
        }
    }
    mpz_clears(gfn, gfnm1, nullptr);

    // Normative digest_val golden vectors (GM-STREAM-03)
    auto digest_of = [](u64 n) {
        FibCalcResult r = compute_fibonacci_takahashi(n, 1ULL);
        return digest_val_from_limbs(r.bitlen, r.fn.data(), r.fn.size());
    };
    assert(digest_of(0ULL) == 0ULL);
    assert(digest_of(93ULL) == 0x95e791a654567b8fULL);
    assert(digest_of(94ULL) == 0x27eb0a3c1fb1bac5ULL);
    assert(digest_of(200ULL) == 0xb48a27683ce87c81ULL);

    // Flip bit 64 of F(200) -> 0x8ab435a353a8733e
    FibCalcResult f200 = compute_fibonacci_takahashi(200ULL, 1ULL);
    f200.fn[1] ^= 1ULL;
    assert(digest_val_from_limbs(f200.bitlen, f200.fn.data(), f200.fn.size()) ==
           0x8ab435a353a8733eULL);

    // Byte-for-byte SHA-256 check against J0 golden vectors in ../../contracts/
    auto check_golden = [](u64 n, const char* path, const char* want_sha) {
        std::ifstream f(path, std::ios::binary);
        if (!f.good()) {
            return; // relative path check when invoked from engines/cpu
        }
        f.seekg(0, std::ios::end);
        size_t sz = static_cast<size_t>(f.tellg());
        f.seekg(0, std::ios::beg);
        std::vector<uint8_t> raw(sz);
        f.read(reinterpret_cast<char*>(raw.data()), static_cast<std::streamsize>(sz));

        FibCalcResult r = compute_fibonacci_takahashi(n, 4ULL);
        std::string got_sha = sha256_fibc_frame_hex(n, r.fn.data(), r.fn.size(), r.bitlen);
        assert(got_sha == want_sha);
        assert(sz == kFibcHeaderSize + r.fn.size() * sizeof(u64));
        if (!r.fn.empty()) {
            assert(std::memcmp(raw.data() + kFibcHeaderSize, r.fn.data(), r.fn.size() * 8ULL) == 0);
        }
    };
    check_golden(0ULL, "../../contracts/fib_0.fibc",
                 "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a");
    check_golden(1ULL, "../../contracts/fib_1.fibc",
                 "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9");
    check_golden(2ULL, "../../contracts/fib_2.fibc",
                 "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e");
    check_golden(10ULL, "../../contracts/fib_10.fibc",
                 "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b");
    check_golden(93ULL, "../../contracts/fib_93.fibc",
                 "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c");
    check_golden(94ULL, "../../contracts/fib_94.fibc",
                 "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc");
}

} // namespace

int main() {
    test_mul_ladder_vs_gmp();
    test_takahashi_fib_vs_gmp_and_vectors();
    std::cout << "test_mul_sub_gmp: PASS (0 GMP diff)\n";
    return 0;
}
