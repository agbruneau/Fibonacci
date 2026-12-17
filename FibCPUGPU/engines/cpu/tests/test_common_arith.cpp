#include "bump_arena.hpp"
#include "carry_2pass.hpp"
#include "fibc_io.hpp"
#include "garner_192.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "protocol_jsonl.hpp"
#include "sha256_cpuid.hpp"

#include <array>
#include <atomic>
#include <cassert>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <iostream>
#include <new>
#include <random>
#include <stdexcept>
#include <string>
#include <thread>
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
    // Real challenge primes (ADR-0001 / protocol_version=3) + composites/edge values
    assert(is_prime_u64_sinclair(5764607523034235009ULL));
    assert(is_prime_u64_sinclair(9123456789012345697ULL));
    assert(is_prime_u64_sinclair(18446744073709551557ULL)); // largest u64 prime 2^64-59
    assert(!is_prime_u64_sinclair(0ULL));
    assert(!is_prime_u64_sinclair(1ULL));
    assert(!is_prime_u64_sinclair(5764607523034235009ULL + 2ULL));
    assert(!is_prime_u64_sinclair(341550071728321ULL)); // strong pseudoprime to small bases
}

void test_montmod64_and_mersenne61() {
    std::mt19937_64 rng(0xdecafbadc0ffee01ULL);

    // 1. MontMod64 unit verification across small and 62-bit odd primes.
    const std::array<u64, 8> odd_primes = {
        3ULL,
        1000000007ULL,
        2305843009213693951ULL, // 2^61 - 1
        4611686018427387847ULL,
        5764607523034235009ULL,
        6917529027641081857ULL,
        8070450532247928833ULL,
        9223372036854775783ULL, // largest prime < 2^63
    };
    for (u64 m : odd_primes) {
        assert(MontMod64::is_supported(m));
        const MontMod64 mm(m);
        for (int i = 0; i < 500; ++i) {
            const u64 a = rng() % m;
            const u64 b = rng() % m;
            const u64 got = mm.from_mont(mm.mul(mm.to_mont(a), mm.to_mont(b)));
            const u64 ref = static_cast<u64>((static_cast<u128>(a) * b) % m);
            assert(got == ref);
        }
        const u64 base = rng() % m;
        const u64 got_p = mm.pow_std(base, 12345ULL);
        const u64 ref_p = powmod64(base, 12345ULL, m);
        assert(got_p == ref_p);
    }
    assert(!MontMod64::is_supported(2ULL));
    assert(!MontMod64::is_supported(1000000008ULL));
    assert(!MontMod64::is_supported(18446744073709551557ULL)); // > 2^63 -> fallback path

    // 2. Multi-limb reduction parity (1T vs 8T vs exact Horner) for odd < 2^63, > 2^63, and even.
    auto horner_exact = [](const u64* limbs, size_t n, u64 m) -> u64 {
        u128 acc = 0U;
        for (size_t i = n; i > 0ULL; --i) {
            acc = ((acc << 64U) | static_cast<u128>(limbs[i - 1ULL])) % m;
        }
        return static_cast<u64>(acc);
    };

    const size_t n_a = 150000ULL;
    const size_t n_b = 149999ULL;
    std::vector<u64> a(n_a), b(n_b);
    for (size_t i = 0ULL; i < n_a; ++i) {
        a[i] = (i % 7 == 0) ? ~0ULL : rng();
    }
    for (size_t i = 0ULL; i < n_b; ++i) {
        b[i] = (i % 5 == 0) ? 0ULL : rng();
    }

    std::array<u64, 8> ra1{}, ra8{}, rb8{}, pa8{}, pb8{};
    reduce_limbs_mod_parallel<8>(a.data(), a.size(), odd_primes, ra1, 1ULL);
    reduce_limbs_mod_parallel<8>(a.data(), a.size(), odd_primes, ra8, 8ULL);
    reduce_limbs_mod_parallel<8>(b.data(), b.size(), odd_primes, rb8, 8ULL);
    reduce_pair_limbs_mod_parallel<8>(a.data(), a.size(), b.data(), b.size(), odd_primes, pa8, pb8,
                                      8ULL);
    for (size_t k = 0ULL; k < 8ULL; ++k) {
        const u64 ref_a = horner_exact(a.data(), a.size(), odd_primes[k]);
        const u64 ref_b = horner_exact(b.data(), b.size(), odd_primes[k]);
        assert(ra1[k] == ref_a);
        assert(ra8[k] == ref_a);
        assert(pa8[k] == ref_a);
        assert(rb8[k] == ref_b);
        assert(pb8[k] == ref_b);
    }

    // Fallback test with > 2^63 prime + even modulus mixed in.
    const std::array<u64, 4> mixed_mods = {
        18446744073709551557ULL,
        1000000008ULL,
        5764607523034235009ULL,
        2ULL,
    };
    std::array<u64, 4> m_a{}, m_b{};
    reduce_pair_limbs_mod_parallel<4>(a.data(), a.size(), b.data(), b.size(), mixed_mods, m_a, m_b,
                                      8ULL);
    for (size_t k = 0ULL; k < 4ULL; ++k) {
        assert(m_a[k] == horner_exact(a.data(), a.size(), mixed_mods[k]));
        assert(m_b[k] == horner_exact(b.data(), b.size(), mixed_mods[k]));
    }

    // 3. Mersenne 2^61 - 1 division-free parallel reduction parity (1T vs 8T vs exact Horner).
    constexpr u64 kM61 = (1ULL << 61U) - 1ULL;
    const u64 m61_1 = reduce_limbs_mersenne61_parallel(a.data(), a.size(), 1ULL);
    const u64 m61_8 = reduce_limbs_mersenne61_parallel(a.data(), a.size(), 8ULL);
    const u64 m61_ref = horner_exact(a.data(), a.size(), kM61);
    assert(m61_1 == m61_ref);
    assert(m61_8 == m61_ref);
    assert(reduce_limbs_mersenne61_parallel(nullptr, 0ULL, 8ULL) == 0ULL);
    const std::vector<u64> all_ones(2048ULL, ~0ULL);
    assert(reduce_limbs_mersenne61_parallel(all_ones.data(), all_ones.size(), 8ULL) ==
           horner_exact(all_ones.data(), all_ones.size(), kM61));
}

void test_steal_pool_exception_safety() {
    const size_t threads = std::min<size_t>(StealPool::instance().max_threads(), 8ULL);
    // 1. Exception thrown on worker 0 while background workers are still active inside trampoline.
    {
        std::atomic<size_t> bg_entered{0ULL};
        bool caught = false;
        try {
            StealPool::instance().parallel_for_blocks(
                64ULL, 1ULL, threads, [&](size_t worker_id, size_t lo, size_t /*hi*/) {
                    if (worker_id == 0ULL) {
                        if (threads > 1ULL && lo == 0ULL) {
                            auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(200);
                            while (bg_entered.load(std::memory_order_acquire) == 0ULL &&
                                   std::chrono::steady_clock::now() < deadline) {
                                std::this_thread::yield();
                            }
                        }
                        throw std::runtime_error("worker0-boom");
                    }
                    bg_entered.fetch_add(1ULL, std::memory_order_release);
                    std::this_thread::sleep_for(std::chrono::milliseconds(5));
                });
        } catch (const std::runtime_error& e) {
            caught = (std::string(e.what()) == "worker0-boom");
        }
        assert(caught);
    }

    // 2. Exception thrown on a background worker (> 0) must be captured and rethrown (never terminate).
    if (threads > 1ULL) {
        std::atomic<bool> bg_threw{false};
        bool caught = false;
        try {
            StealPool::instance().parallel_for_blocks(
                128ULL, 1ULL, threads, [&](size_t worker_id, size_t /*lo*/, size_t /*hi*/) {
                    if (worker_id > 0ULL) {
                        bg_threw.store(true, std::memory_order_release);
                        throw std::runtime_error("bg-worker-boom");
                    }
                    auto deadline = std::chrono::steady_clock::now() + std::chrono::milliseconds(200);
                    while (!bg_threw.load(std::memory_order_acquire) &&
                           std::chrono::steady_clock::now() < deadline) {
                        std::this_thread::yield();
                    }
                });
        } catch (const std::runtime_error& e) {
            caught = (std::string(e.what()) == "bg-worker-boom");
        }
        assert(caught);
    }

    // 3. Simultaneous exceptions across worker 0 and background workers must serialize cleanly.
    {
        bool caught = false;
        try {
            StealPool::instance().parallel_for_blocks(
                64ULL, 1ULL, threads, [&](size_t /*worker_id*/, size_t /*lo*/, size_t /*hi*/) {
                    throw std::runtime_error("multi-worker-boom");
                });
        } catch (const std::runtime_error& e) {
            caught = (std::string(e.what()) == "multi-worker-boom");
        }
        assert(caught);
    }

    // 4. Pool must remain completely healthy for subsequent dispatches.
    std::vector<u64> vals(4096ULL, 0ULL);
    parallel_steal(vals.size(), 64ULL, threads, [&](size_t lo, size_t hi) {
        for (size_t i = lo; i < hi; ++i) {
            vals[i] = static_cast<u64>(i) + 1ULL;
        }
    });
    u64 sum = 0ULL;
    for (u64 v : vals) {
        sum += v;
    }
    assert(sum == 4096ULL * 4097ULL / 2ULL);
}

void test_fibc_header_max_bitlen() {
    uint8_t hdr[kFibcHeaderSize]{};
    uint64_t n_out = 99ULL;
    uint64_t bl_out = 99ULL;

    assert(try_encode_fibc_header(hdr, 0ULL, 0ULL));
    assert(validate_fibc_header(hdr, n_out, bl_out) && n_out == 0ULL && bl_out == 0ULL);

    assert(try_encode_fibc_header(hdr, 1ULL, kFibcMaxBitlen));
    assert(validate_fibc_header(hdr, n_out, bl_out) && n_out == 1ULL && bl_out == kFibcMaxBitlen);

    // Reject bitlen == 0 iff n == 0 violations and bitlen > 2^61 (ARC-03).
    assert(!try_encode_fibc_header(hdr, 0ULL, 1ULL));
    assert(!try_encode_fibc_header(hdr, 1ULL, 0ULL));
    assert(!try_encode_fibc_header(hdr, 1ULL, kFibcMaxBitlen + 1ULL));
    assert(!try_encode_fibc_header(hdr, 1ULL, UINT64_MAX));

    // Craft raw header exceeding kFibcMaxBitlen and assert decoder rejects it.
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    write_le32(hdr + 4, kFibcVersion);
    write_le64(hdr + 8, 1ULL);
    write_le64(hdr + 16, kFibcMaxBitlen + 1ULL);
    assert(!validate_fibc_header(hdr, n_out, bl_out));

    bool threw = false;
    try {
        encode_fibc_header(hdr, 1ULL, kFibcMaxBitlen + 1ULL);
    } catch (const std::invalid_argument&) {
        threw = true;
    }
    assert(threw);
}

} // namespace

int main() {
    test_primes_and_garner();
    test_carry_2pass();
    test_arena_and_steal();
    test_steal_pool_exception_safety();
    test_fibc_header_max_bitlen();
    test_sha256_shani_vs_scalar();
    test_sinclair_miller_rabin();
    test_montmod64_and_mersenne61();
    std::cout << "test_common_arith: PASS (shani=" << (cpu_supports_shani() ? "true" : "false")
              << ")\n";
    return 0;
}
