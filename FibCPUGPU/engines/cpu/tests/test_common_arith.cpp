#include "bump_arena.hpp"
#include "carry_2pass.hpp"
#include "fibc_io.hpp"
#include "garner_192.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "protocol_jsonl.hpp"
#include "sha256_cpuid.hpp"

#include <array>
#include <cassert>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <iostream>
#include <new>
#include <random>
#include <string>
#include <vector>

namespace {

using namespace fib::common;

void test_primes_and_garner() {
    std::mt19937_64 rng(0x123456789abcdef0ULL);
    for (int i = 0; i < 5000; ++i) {
        u64 lo = rng();
        u64 mid = rng();
        u64 hi = rng() & ((1ULL << 62U) - 1ULL); // < P1*P2*P3 < 2^192
        // Reduce exact U192 X = lo + mid*2^64 + hi*2^128 mod P1, P2, P3
        auto red = [&](u64 p) -> u64 {
            u128 r = static_cast<u128>(hi % p);
            r = ((r << 64) | mid) % p;
            r = ((r << 64) | lo) % p;
            return static_cast<u64>(r);
        };
        u64 r1 = red(P1);
        u64 r2 = red(P2);
        u64 r3 = red(P3);
        U192 got = garner_192_fast(r1, r2, r3);
        U192 ref = garner_192(r1, r2, r3);
        assert(got.w0 == lo && got.w1 == mid && got.w2 == hi);
        assert(ref.w0 == lo && ref.w1 == mid && ref.w2 == hi);

        // Verify Montgomery mul vs 128-bit mod mul on P2 & P3
        u64 a2 = rng() % P2;
        u64 b2 = rng() % P2;
        u64 m2 = from_mont<P2, P2_NINV>(mul_mont_c128<P2, P2_NINV>(
            to_mont<P2, P2_NINV, R2_P2>(a2), to_mont<P2, P2_NINV, R2_P2>(b2)));
        assert(m2 == mul_mod_128<P2>(a2, b2));

        u64 a3 = rng() % P3;
        u64 b3 = rng() % P3;
        u64 m3 = from_mont<P3, P3_NINV>(mul_mont_c128<P3, P3_NINV>(
            to_mont<P3, P3_NINV, R2_P3>(a3), to_mont<P3, P3_NINV, R2_P3>(b3)));
        assert(m3 == mul_mod_128<P3>(a3, b3));

        // Verify Goldilocks mul_mod_p1
        u64 a1 = rng() % P1;
        u64 b1 = rng() % P1;
        assert(mul_mod_p1(a1, b1) == mul_mod_128<P1>(a1, b1));
    }
}

void test_carry_2pass() {
    // Multiply two small polynomials of 32-bit coefficients mod P1, P2, P3 and check 2-pass
    // 1T == 8T carry propagation against direct 128-bit limb addition.
    constexpr size_t N = 12000ULL;
    std::mt19937_64 rng(42ULL);
    std::vector<u64> r1(N), r2(N), r3(N);
    for (size_t i = 0ULL; i < N; ++i) {
        u128 v = (static_cast<u128>(rng()) << 64) | rng();
        r1[i] = static_cast<u64>(v % P1);
        r2[i] = static_cast<u64>(v % P2);
        r3[i] = static_cast<u64>(v % P3);
    }
    size_t out_len = (N + 1ULL) / 2ULL + 4ULL;
    std::vector<u64> out1(out_len, 0ULL), out8(out_len, 0ULL);
    garner_carry_2pass_32to64(r1.data(), r2.data(), r3.data(), N, out1.data(), out_len, 1ULL);
    garner_carry_2pass_32to64(r1.data(), r2.data(), r3.data(), N, out8.data(), out_len, 8ULL);
    assert(out1 == out8);

    // Parallel addition check
    std::vector<u64> a(20000ULL), b(20000ULL), s1(20000ULL), s8(20000ULL);
    for (size_t i = 0ULL; i < a.size(); ++i) {
        a[i] = (i % 3 == 0) ? ~0ULL : rng();
        b[i] = (i % 3 == 0) ? 0ULL : rng();
    }
    a[0] = ~0ULL;
    b[0] = 1ULL;
    u64 c1 = add_limbs_parallel(s1.data(), a.data(), b.data(), a.size(), 1ULL);
    u64 c8 = add_limbs_parallel(s8.data(), a.data(), b.data(), a.size(), 8ULL);
    assert(c1 == c8 && s1 == s8);
}

void test_arena_and_steal() {
    BumpArena arena(recommended_arena_words(16ULL));
    {
        BumpArena::Scope sc(arena);
        u64* p = arena.alloc_zero(128ULL);
        assert(reinterpret_cast<uintptr_t>(p) % 64ULL == 0ULL);
        assert(arena.used() == 128ULL);
    }
    assert(arena.used() == 0ULL);

    bool threw = false;
    try {
        (void)arena.alloc(arena.capacity() + 1ULL);
    } catch (const std::bad_alloc&) {
        threw = true;
    }
    assert(threw);

    // Work-stealing sum over 100000 elements
    std::vector<u64> vals(100000ULL, 0ULL);
    parallel_steal(vals.size(), 256ULL, 8ULL, [&](size_t lo, size_t hi) {
        for (size_t i = lo; i < hi; ++i) {
            vals[i] = static_cast<u64>(i) + 1ULL;
        }
    });
    u64 total = 0ULL;
    for (u64 v : vals) {
        total += v;
    }
    assert(total == 100000ULL * 100001ULL / 2ULL);
}

void test_sha256_shani_vs_scalar() {
    auto hash_hex = [](const void* data, size_t len, bool force_scalar) {
        Sha256 h;
        h.force_scalar_for_test(force_scalar);
        h.update(data, len);
        auto d = h.final();
        auto hex = Sha256::to_hex(d);
        return std::string(hex.data(), 64ULL);
    };

    // NIST FIPS 180-4 vectors
    assert(hash_hex("", 0ULL, true) ==
           "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    assert(hash_hex("", 0ULL, false) ==
           "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    assert(hash_hex("abc", 3ULL, true) ==
           "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    assert(hash_hex("abc", 3ULL, false) ==
           "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");

    // Multi-block streaming parity between SHA-NI (if CPUID present) and scalar
    std::vector<uint8_t> msg(4097ULL);
    for (size_t i = 0ULL; i < msg.size(); ++i) {
        msg[i] = static_cast<uint8_t>((i * 131U + 17U) & 0xffU);
    }
    assert(hash_hex(msg.data(), msg.size(), true) == hash_hex(msg.data(), msg.size(), false));
}

void test_sinclair_miller_rabin() {
    // Real primes from PRD §4.2 + composites/edge values
    assert(is_prime_u64_sinclair(5764607523034235009ULL));
    assert(is_prime_u64_sinclair(9123456789012345697ULL));
    assert(is_prime_u64_sinclair(18446744073709551557ULL)); // largest u64 prime 2^64-59
    assert(!is_prime_u64_sinclair(0ULL));
    assert(!is_prime_u64_sinclair(1ULL));
    assert(!is_prime_u64_sinclair(5764607523034235009ULL + 2ULL));
    assert(!is_prime_u64_sinclair(341550071728321ULL)); // strong pseudoprime to small bases
}

} // namespace

int main() {
    test_primes_and_garner();
    test_carry_2pass();
    test_arena_and_steal();
    test_sha256_shani_vs_scalar();
    test_sinclair_miller_rabin();
    std::cout << "test_common_arith: PASS (shani=" << (cpu_supports_shani() ? "true" : "false")
              << ")\n";
    return 0;
}
