#include <algorithm>
#include <atomic>
#include <chrono>
#include <cstdint>
#include <csignal>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <functional>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

#ifdef __linux__
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

#include "checkpoint.hpp"
#include "garner_192.hpp"
#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "primes_3p64.hpp"
#include "sha256_sci61.hpp"
#include "slab_file.hpp"
#include "takahashi_titan.hpp"
#include "toom_ooc.hpp"
#ifdef FIBTITAN_CPU_NO_MAIN
#include "main.cpp"
#endif

namespace {

using titan::common::u128;
using titan::common::u64;

struct TestFailure : public std::runtime_error {
    using std::runtime_error::runtime_error;
};

#define TITAN_REQUIRE(...)                                                           \
    do {                                                                             \
        if (!(__VA_ARGS__)) {                                                        \
            throw TestFailure(std::string("Assertion failed: ") + #__VA_ARGS__ +     \
                              " at " + __FILE__ + ":" + std::to_string(__LINE__));   \
        }                                                                            \
    } while (false)

u64 ref_mul_mod(u64 a, u64 b, u64 p) {
    return static_cast<u64>((static_cast<u128>(a) * static_cast<u128>(b)) % static_cast<u128>(p));
}

u64 ref_pow_mod(u64 base, u64 exp, u64 p) {
    u64 res = 1ULL;
    u64 cur = base % p;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            res = ref_mul_mod(res, cur, p);
        }
        cur = ref_mul_mod(cur, cur, p);
        exp >>= 1U;
    }
    return res;
}

void test_primes_3p64_identities() {
    using namespace titan::common;

    const std::vector<u64> p1_vals = {
        0ULL, 1ULL, 2ULL, 7ULL, 0xffffffffULL, 0x100000000ULL,
        P1 - 2ULL, P1 - 1ULL, 0xfffffffffffffffeULL, 0xffffffffffffffffULL
    };
    for (u64 a : p1_vals) {
        const u64 ar = reduce_u64<P1>(a);
        TITAN_REQUIRE(ar == a % P1);
        for (u64 b : p1_vals) {
            const u64 br = reduce_u64<P1>(b);
            const u128 prod = static_cast<u128>(a) * static_cast<u128>(b);
            TITAN_REQUIRE(reduce_p1(prod) == static_cast<u64>(prod % static_cast<u128>(P1)));
            TITAN_REQUIRE(mul_mod_p1(ar, br) == ref_mul_mod(ar, br, P1));
            TITAN_REQUIRE(add_mod<P1>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + br) % P1));
            TITAN_REQUIRE(sub_mod<P1>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + P1 - br) % P1));
        }
    }
    // Full u128 boundary checks for reduce_p1
    TITAN_REQUIRE(reduce_p1(static_cast<u128>(0)) == 0ULL);
    TITAN_REQUIRE(reduce_p1(static_cast<u128>(P1)) == 0ULL);
    TITAN_REQUIRE(reduce_p1(~static_cast<u128>(0)) ==
                  static_cast<u64>((~static_cast<u128>(0)) % static_cast<u128>(P1)));

    // P2 Montgomery checks
    const std::vector<u64> p2_vals = {
        0ULL, 1ULL, 2ULL, 19ULL, 0xffffffffffULL,
        P2 - 2ULL, P2 - 1ULL, 0xfffffffffffffffeULL, 0xffffffffffffffffULL
    };
    for (u64 a : p2_vals) {
        const u64 ar = reduce_u64<P2>(a);
        const u64 am = to_mont<P2, P2_NINV, P2_R2>(a);
        TITAN_REQUIRE(from_mont<P2, P2_NINV>(am) == ar);
        for (u64 b : p2_vals) {
            const u64 br = reduce_u64<P2>(b);
            const u64 bm = to_mont<P2, P2_NINV, P2_R2>(b);
            const u64 pm = mul_mont_c128<P2, P2_NINV>(am, bm);
            TITAN_REQUIRE(from_mont<P2, P2_NINV>(pm) == ref_mul_mod(ar, br, P2));
            TITAN_REQUIRE(add_mod<P2>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + br) % P2));
            TITAN_REQUIRE(sub_mod<P2>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + P2 - br) % P2));
        }
    }

    // P3 Montgomery checks
    const std::vector<u64> p3_vals = {
        0ULL, 1ULL, 2ULL, 7ULL, 0xf0ffffffffULL,
        P3 - 2ULL, P3 - 1ULL, 0xfffffffffffffffeULL, 0xffffffffffffffffULL
    };
    for (u64 a : p3_vals) {
        const u64 ar = reduce_u64<P3>(a);
        const u64 am = to_mont<P3, P3_NINV, P3_R2>(a);
        TITAN_REQUIRE(from_mont<P3, P3_NINV>(am) == ar);
        for (u64 b : p3_vals) {
            const u64 br = reduce_u64<P3>(b);
            const u64 bm = to_mont<P3, P3_NINV, P3_R2>(b);
            const u64 pm = mul_mont_c128<P3, P3_NINV>(am, bm);
            TITAN_REQUIRE(from_mont<P3, P3_NINV>(pm) == ref_mul_mod(ar, br, P3));
            TITAN_REQUIRE(add_mod<P3>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + br) % P3));
            TITAN_REQUIRE(sub_mod<P3>(ar, br) == static_cast<u64>((static_cast<u128>(ar) + P3 - br) % P3));
        }
    }

    // pow_mod & inv_mod checks
    TITAN_REQUIRE(mul_mod_p1(123456789ULL, inv_mod<P1>(123456789ULL)) == 1ULL);
    TITAN_REQUIRE(ref_mul_mod(123456789ULL, inv_mod<P2>(123456789ULL), P2) == 1ULL);
    TITAN_REQUIRE(ref_mul_mod(123456789ULL, inv_mod<P3>(123456789ULL), P3) == 1ULL);

    // Exact 15-smooth primitive root order checks for all 3 primes
    const std::vector<u64> test_lens = {
        1ULL, 2ULL, 3ULL, 5ULL, 15ULL,
        3ULL << 10U, 5ULL << 10U, 15ULL << 10U, MAX_15SMOOTH_NTT_LEN
    };
    for (u64 m : test_lens) {
        const u64 w1 = primitive_root_15smooth<0>(m, false);
        const u64 w1_inv = primitive_root_15smooth<0>(m, true);
        TITAN_REQUIRE(ref_pow_mod(w1, m, P1) == 1ULL);
        TITAN_REQUIRE(ref_mul_mod(w1, w1_inv, P1) == 1ULL);
        if ((m & 1ULL) == 0ULL) {
            TITAN_REQUIRE(ref_pow_mod(w1, m >> 1U, P1) == P1 - 1ULL);
        }

        const u64 w2 = primitive_root_15smooth<1>(m, false);
        const u64 w2_inv = primitive_root_15smooth<1>(m, true);
        TITAN_REQUIRE(ref_pow_mod(w2, m, P2) == 1ULL);
        TITAN_REQUIRE(ref_mul_mod(w2, w2_inv, P2) == 1ULL);
        if ((m & 1ULL) == 0ULL) {
            TITAN_REQUIRE(ref_pow_mod(w2, m >> 1U, P2) == P2 - 1ULL);
        }

        const u64 w3 = primitive_root_15smooth<2>(m, false);
        const u64 w3_inv = primitive_root_15smooth<2>(m, true);
        TITAN_REQUIRE(ref_pow_mod(w3, m, P3) == 1ULL);
        TITAN_REQUIRE(ref_mul_mod(w3, w3_inv, P3) == 1ULL);
        if ((m & 1ULL) == 0ULL) {
            TITAN_REQUIRE(ref_pow_mod(w3, m >> 1U, P3) == P3 - 1ULL);
        }
    }

    // Invalid length must throw
    bool threw = false;
    try {
        (void)primitive_root_15smooth<0>(7ULL, false);
    } catch (const std::invalid_argument&) {
        threw = true;
    }
    TITAN_REQUIRE(threw);
}

void test_garner_192_exact_and_margin() {
    using namespace titan::common;

    auto check_u192 = [](u64 hi, u64 mid, u64 lo) {
        auto mod_u192 = [&](u64 p) -> u64 {
            const u128 p128 = static_cast<u128>(p);
            u128 rem = static_cast<u128>(hi) % p128;
            rem = ((rem << 64U) | static_cast<u128>(mid)) % p128;
            const u128 r_lo = (rem << 64U) / p128;
            (void)r_lo;
            // Exact 128-bit shift-and-mod: (rem * 2^64 + lo) % p
            // Since rem < p < 2^64, use (rem * (2^64 % p) + (lo % p)) % p
            const u64 pow64_mod_p = static_cast<u64>((~static_cast<u64>(0) - p + 1ULL) % p);
            return static_cast<u64>(
                (rem * static_cast<u128>(pow64_mod_p) + static_cast<u128>(lo % p)) % p128);
        };
        const u64 r1 = mod_u192(P1);
        const u64 r2 = mod_u192(P2);
        const u64 r3 = mod_u192(P3);
        const u192 got = garner_192_fast(r1, r2, r3);
        TITAN_REQUIRE(got.lo == lo);
        TITAN_REQUIRE(got.mid == mid);
        TITAN_REQUIRE(got.hi == hi);
    };

    check_u192(0ULL, 0ULL, 0ULL);
    check_u192(0ULL, 0ULL, 1ULL);
    check_u192(0ULL, 0ULL, P1 - 1ULL);
    check_u192(0ULL, 0ULL, P1);
    check_u192(0ULL, 0ULL, P2 - 1ULL);
    check_u192(0ULL, 0ULL, P2);
    check_u192(0ULL, 0ULL, P3 - 1ULL);
    check_u192(0ULL, 0ULL, P3);
    check_u192(0ULL, 0ULL, 0xffffffffffffffffULL);
    check_u192(0ULL, P1P2_HI, P1P2_LO - 1ULL);
    check_u192(0ULL, P1P2_HI, P1P2_LO);
    check_u192(0ULL, P1P2_HI, P1P2_LO + 1ULL);

    // Max convolution coefficient: MAX_15SMOOTH_NTT_LEN * (2^64 - 1)^2 (~2^163.91)
    // (2^64 - 1)^2 = (2^64 - 2) * 2^64 + 1
    // Multiply by MAX_15SMOOTH_NTT_LEN = 15 * 2^32
    {
        const u128 sq_hi_part = static_cast<u128>(MAX_15SMOOTH_NTT_LEN) *
                                static_cast<u128>(0xfffffffffffffffeULL);
        const u64 lo = MAX_15SMOOTH_NTT_LEN;
        const u64 mid = static_cast<u64>(sq_hi_part);
        const u64 hi = static_cast<u64>(sq_hi_part >> 64U);
        check_u192(hi, mid, lo);
    }

    // Deterministic sweep across 192-bit domain below P1*P2*P3
    u64 state = 0x9e3779b97f4a7c15ULL;
    auto next_u64 = [&]() -> u64 {
        state ^= state >> 12U;
        state ^= state << 25U;
        state ^= state >> 27U;
        return state * 0x2545f4914f6cdd1dULL;
    };
    for (int i = 0; i < 2000; ++i) {
        const u64 lo = next_u64();
        const u64 mid = next_u64();
        // Keep hi < 0xffffff0000000000ULL so value < P1*P2*P3
        const u64 hi = next_u64() % 0xffffff0000000000ULL;
        check_u192(hi, mid, lo);
    }
}

void test_garner_carry_chain_overflow_guard() {
    using namespace titan::common;

    const size_t chain_len = 4096;
    std::vector<u64> r1(chain_len), r2(chain_len), r3(chain_len);
    // Construct integer: (sum_{i=0..4095} (2^64 - 1) * 2^{64*i}) + 1 = 2^{64*4096}
    // Coefficient 0 = 2^64, coefficients 1..4095 = 2^64 - 1
    const u64 max_u64 = 0xffffffffffffffffULL;
    r1[0] = static_cast<u64>((static_cast<u128>(max_u64) + 1U) % static_cast<u128>(P1));
    r2[0] = static_cast<u64>((static_cast<u128>(max_u64) + 1U) % static_cast<u128>(P2));
    r3[0] = static_cast<u64>((static_cast<u128>(max_u64) + 1U) % static_cast<u128>(P3));
    for (size_t i = 1; i < chain_len; ++i) {
        r1[i] = reduce_u64<P1>(max_u64);
        r2[i] = reduce_u64<P2>(max_u64);
        r3[i] = reduce_u64<P3>(max_u64);
    }

    auto chunk_runner = [](size_t count, const std::function<void(size_t, size_t)>& fn) {
        const size_t step = (count >= 4) ? (count / 4) : 1;
        for (size_t begin = 0; begin < count; begin += step) {
            const size_t end = std::min(count, begin + step);
            fn(begin, end);
        }
    };

    // With out_cap = chain_len + 1: exact 2^{64*4096}
    std::vector<u64> out_ok(chain_len + 1, 0xdeadbeefULL);
    reconstruct_and_carry_64(r1.data(), r2.data(), r3.data(), chain_len,
                             out_ok.data(), out_ok.size(), chunk_runner);
    for (size_t i = 0; i < chain_len; ++i) {
        TITAN_REQUIRE(out_ok[i] == 0ULL);
    }
    TITAN_REQUIRE(out_ok[chain_len] == 1ULL);

    // Also verify sequential mode (no parallel_chunks callback) matches bit-for-bit
    std::vector<u64> out_seq(chain_len + 1, 0xdeadbeefULL);
    reconstruct_and_carry_64(r1.data(), r2.data(), r3.data(), chain_len,
                             out_seq.data(), out_seq.size(), nullptr);
    TITAN_REQUIRE(out_seq == out_ok);

    // With out_cap = chain_len (1 limb too short): must throw std::overflow_error (E-17b)
    std::vector<u64> out_short(chain_len, 0ULL);
    bool threw_overflow = false;
    try {
        reconstruct_and_carry_64(r1.data(), r2.data(), r3.data(), chain_len,
                                 out_short.data(), out_short.size(), chunk_runner);
    } catch (const std::overflow_error&) {
        threw_overflow = true;
    }
    TITAN_REQUIRE(threw_overflow);

    // Non-zero residue beyond out_cap must also throw std::overflow_error
    std::vector<u64> out_tiny(2, 0ULL);
    bool threw_tail = false;
    try {
        reconstruct_and_carry_64(r1.data(), r2.data(), r3.data(), 4,
                                 out_tiny.data(), out_tiny.size(), nullptr);
    } catch (const std::overflow_error&) {
        threw_tail = true;
    }
    TITAN_REQUIRE(threw_tail);
}

std::vector<u64> mul_schoolbook_ref(const std::vector<u64>& a, const std::vector<u64>& b) {
    std::vector<u64> out(a.size() + b.size(), 0ULL);
    for (size_t i = 0; i < a.size(); ++i) {
        u128 carry = 0;
        for (size_t j = 0; j < b.size(); ++j) {
            const u128 cur = static_cast<u128>(out[i + j]) +
                             static_cast<u128>(a[i]) * static_cast<u128>(b[j]) + carry;
            out[i + j] = static_cast<u64>(cur);
            carry = cur >> 64U;
        }
        size_t k = i + b.size();
        while (carry != 0) {
            const u128 cur = static_cast<u128>(out[k]) + carry;
            out[k] = static_cast<u64>(cur);
            carry = cur >> 64U;
            ++k;
        }
    }
    return out;
}

void test_threadpool_exception_propagation() {
    using namespace titan::common;

    ThreadPool pool(8);
    TITAN_REQUIRE(pool.thread_count() == 8);

    std::atomic<size_t> visited{0};
    bool caught = false;
    std::string msg;
    try {
        pool.parallel_for(256, 1, [&](size_t begin, size_t end) {
            for (size_t i = begin; i < end; ++i) {
                if (i == 42) {
                    throw std::runtime_error("injected");
                }
                visited.fetch_add(1, std::memory_order_relaxed);
            }
        });
    } catch (const std::runtime_error& ex) {
        caught = true;
        msg = ex.what();
    }
    TITAN_REQUIRE(caught);
    TITAN_REQUIRE(msg == "injected");

    // Pool must remain healthy and deadlock-free after an exception (E-17b)
    std::vector<u64> buf(1024, 0ULL);
    pool.parallel_for(buf.size(), 16, [&](size_t begin, size_t end) {
        for (size_t i = begin; i < end; ++i) {
            buf[i] = static_cast<u64>(i * 3 + 7);
        }
    });
    for (size_t i = 0; i < buf.size(); ++i) {
        TITAN_REQUIRE(buf[i] == static_cast<u64>(i * 3 + 7));
    }
}

void test_next_15smooth_len_boundaries() {
    using namespace titan::common;

    TITAN_REQUIRE(next_15smooth_len(0ULL) == 1ULL);
    TITAN_REQUIRE(next_15smooth_len(1ULL) == 1ULL);
    TITAN_REQUIRE(next_15smooth_len(2ULL) == 2ULL);
    TITAN_REQUIRE(next_15smooth_len(33ULL) == 40ULL);
    TITAN_REQUIRE(next_15smooth_len(65ULL) == 80ULL);
    TITAN_REQUIRE(next_15smooth_len(97ULL) == 120ULL);
    TITAN_REQUIRE(next_15smooth_len(MAX_15SMOOTH_NTT_LEN) == MAX_15SMOOTH_NTT_LEN);

    bool threw = false;
    try {
        (void)next_15smooth_len(MAX_15SMOOTH_NTT_LEN + 1ULL);
    } catch (const std::overflow_error&) {
        threw = true;
    }
    TITAN_REQUIRE(threw);
}

void test_ntt_15smooth_all_radices_parity() {
    using namespace titan::common;

    ThreadPool pool(4);
    auto hook = make_cpu_leaf_mul_hook(pool);

    u64 state = 0x123456789abcdef1ULL;
    auto next_u64 = [&]() -> u64 {
        state ^= state >> 12U;
        state ^= state << 25U;
        state ^= state >> 27U;
        return state * 0x2545f4914f6cdd1dULL;
    };

    // Sizes covering schoolbook (<=32) and all 15-smooth radices r0 in {1, 3, 5, 15}
    // 32 -> schoolbook; 33+33=66 -> 80 (r0=5); 49+49=98 -> 120 (r0=15);
    // 96+96=192 -> 192 (r0=3); 128+128=256 -> 256 (r0=1);
    // 160+160=320 -> 320 (r0=5); 240+240=480 -> 480 (r0=15); 480+480=960 -> 960 (r0=15);
    // 1920+1920=3840 -> 3840 (r0=15); 2048+2048=4096 -> 4096 (r0=1).
    const std::vector<size_t> sizes = {1, 16, 32, 33, 49, 96, 128, 160, 240, 480, 1920};
    for (size_t sz : sizes) {
        std::vector<u64> a(sz), b(sz);
        for (size_t i = 0; i < sz; ++i) {
            a[i] = next_u64();
            b[i] = next_u64();
        }
        const std::vector<u64> ref_mul = mul_schoolbook_ref(a, b);
        const std::vector<u64> ref_sq = mul_schoolbook_ref(a, a);

        std::vector<u64> got_mul(sz * 2 + 2, 0xdeadULL);
        hook(a.data(), a.size(), b.data(), b.size(), got_mul.data(), got_mul.size(), false);
        for (size_t i = 0; i < ref_mul.size(); ++i) {
            TITAN_REQUIRE(got_mul[i] == ref_mul[i]);
        }
        TITAN_REQUIRE(got_mul[ref_mul.size()] == 0ULL);
        TITAN_REQUIRE(got_mul[ref_mul.size() + 1] == 0ULL);

        std::vector<u64> got_sq(sz * 2, 0xbeefULL);
        hook(a.data(), a.size(), a.data(), a.size(), got_sq.data(), got_sq.size(), true);
        TITAN_REQUIRE(got_sq == ref_sq);

        // Saturated all-ones limbs stress carry propagation
        if (sz <= 480) {
            std::vector<u64> ones(sz, 0xffffffffffffffffULL);
            const std::vector<u64> ref_ones = mul_schoolbook_ref(ones, ones);
            std::vector<u64> got_ones(sz * 2, 0ULL);
            mul_15smooth_64(ones.data(), ones.size(), ones.data(), ones.size(),
                            got_ones.data(), got_ones.size(), true, pool);
            TITAN_REQUIRE(got_ones == ref_ones);
        }
    }

    // Empty operand produces zeros
    std::vector<u64> z_out(4, 99ULL);
    mul_15smooth_64(nullptr, 0, nullptr, 0, z_out.data(), z_out.size(), false, pool);
    for (u64 v : z_out) {
        TITAN_REQUIRE(v == 0ULL);
    }
}

void test_ntt_24t_scaling_and_determinism() {
    using namespace titan::common;

#ifdef FIBTITAN_COVERAGE_BUILD
    // Keeps coverage runs fast at -O0 while still exceeding L1_SUB_NTT_LEN (4096) for all paths.
    const std::vector<size_t> test_n = {
        (3ULL << 12U) - 10ULL,  // M = 3 * 2^13 (r0 = 3, > 4096)
        (15ULL << 10U) - 10ULL  // M = 15 * 2^11 (r0 = 15, > 4096)
    };
#else
    const std::vector<size_t> test_n = {
        (3ULL << 16U) - 10ULL,  // M = 3 * 2^17 (r0 = 3)
        (15ULL << 14U) - 10ULL  // M = 15 * 2^15 (r0 = 15)
    };
#endif
    for (size_t n : test_n) {
        std::vector<u64> a(n), b(n);
        for (size_t i = 0; i < n; ++i) {
            a[i] = (static_cast<u64>(i) * 0x9e3779b97f4a7c15ULL) ^ 0xa5a5a5a55a5a5a5aULL;
            b[i] = (static_cast<u64>(i) * 0xbf58476d1ce4e5b9ULL) ^ 0x5a5a5a5aa5a5a5a5ULL;
        }

        std::vector<u64> out1(2 * n), out4(2 * n), out12(2 * n), out24(2 * n);
        {
            ThreadPool p1(1);
            mul_15smooth_64(a.data(), n, b.data(), n, out1.data(), out1.size(), false, p1);
        }
        {
            ThreadPool p4(4);
            mul_15smooth_64(a.data(), n, b.data(), n, out4.data(), out4.size(), false, p4);
        }
        TITAN_REQUIRE(out4 == out1);
        {
            ThreadPool p12(12);
            mul_15smooth_64(a.data(), n, b.data(), n, out12.data(), out12.size(), false, p12);
        }
        TITAN_REQUIRE(out12 == out1);
        {
            ThreadPool p24(24);
            mul_15smooth_64(a.data(), n, b.data(), n, out24.data(), out24.size(), false, p24);
        }
        TITAN_REQUIRE(out24 == out1);
    }

#if !defined(__SANITIZE_ADDRESS__) && !defined(__SANITIZE_THREAD__) && !defined(FIBTITAN_COVERAGE_BUILD)
    // Verify multi-thread speedup >= 4.0x on >= 8 core host in optimized -O3 build (E-23)
    const size_t hw = std::thread::hardware_concurrency();
    if (hw >= 8) {
        const size_t n = (3ULL << 19U) - 10ULL;  // M = 3 * 2^20 (3,145,728 elements)
        std::vector<u64> a(n);
        for (size_t i = 0; i < n; ++i) {
            a[i] = static_cast<u64>(i) * 0x9e3779b97f4a7c15ULL + 1ULL;
        }
        std::vector<u64> out_1t(2 * n), out_mt(2 * n);
        ThreadPool p1(1);
        ThreadPool pmt(hw);
        // Warmup
        mul_15smooth_64(a.data(), n, a.data(), n, out_mt.data(), out_mt.size(), true, pmt);

        const auto t0 = std::chrono::steady_clock::now();
        mul_15smooth_64(a.data(), n, a.data(), n, out_1t.data(), out_1t.size(), true, p1);
        const auto t1 = std::chrono::steady_clock::now();
        mul_15smooth_64(a.data(), n, a.data(), n, out_mt.data(), out_mt.size(), true, pmt);
        const auto t2 = std::chrono::steady_clock::now();

        TITAN_REQUIRE(out_1t == out_mt);
        const double ms_1t = std::chrono::duration<double, std::milli>(t1 - t0).count();
        const double ms_mt = std::chrono::duration<double, std::milli>(t2 - t1).count();
        const double speedup = ms_1t / std::max(ms_mt, 1e-6);
        std::cout << "[BENCH] M=3*2^20 1T=" << ms_1t << "ms " << hw << "T=" << ms_mt
                  << "ms speedup=" << speedup << "x\n";
        TITAN_REQUIRE(speedup >= 4.0);
    }
#endif
}

std::string fibc_frame_sha256_hex(u64 n, u64 bitlen, const std::vector<u64>& limbs) {
    titan::common::Sha256 h;
    const uint8_t magic[4] = {'F', 'I', 'B', 'C'};
    h.update(magic, 4);
    h.update_u32_le(1U);
    h.update_u64_le(n);
    h.update_u64_le(bitlen);
    for (u64 limb : limbs) {
        h.update_u64_le(limb);
    }
    return titan::common::Sha256::to_hex(h.finalize());
}

void test_sha256_nist_and_fibc_golden() {
    using namespace titan::common;

    // NIST FIPS 180-4 vectors
    {
        Sha256 h;
        TITAN_REQUIRE(Sha256::to_hex(h.finalize()) ==
                      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    }
    {
        Sha256 h;
        const uint8_t abc[3] = {'a', 'b', 'c'};
        h.update(abc, 3);
        TITAN_REQUIRE(Sha256::to_hex(h.finalize()) ==
                      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    }
    {
        const std::string long_msg = "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq";
        Sha256 h;
        h.update(reinterpret_cast<const uint8_t*>(long_msg.data()), long_msg.size());
        TITAN_REQUIRE(Sha256::to_hex(h.finalize()) ==
                      "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1");
    }

    // 6/6 FIBC v1 golden SHA-256 vectors (PLAN.md §1.3)
    TITAN_REQUIRE(fibc_frame_sha256_hex(0ULL, 0ULL, {}) ==
                  "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a");
    TITAN_REQUIRE(fibc_frame_sha256_hex(1ULL, 1ULL, {1ULL}) ==
                  "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9");
    TITAN_REQUIRE(fibc_frame_sha256_hex(2ULL, 1ULL, {1ULL}) ==
                  "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e");
    TITAN_REQUIRE(fibc_frame_sha256_hex(10ULL, 6ULL, {55ULL}) ==
                  "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b");
    TITAN_REQUIRE(fibc_frame_sha256_hex(93ULL, 64ULL, {12200160415121876738ULL}) ==
                  "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c");
    TITAN_REQUIRE(fibc_frame_sha256_hex(94ULL, 65ULL, {1293530146158671551ULL, 1ULL}) ==
                  "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc");

    // Canonical BoundarySHA256 for F(94) (PLAN.md §1.2)
    const std::vector<u64> f94 = {1293530146158671551ULL, 1ULL};
    TITAN_REQUIRE(Sha256::to_hex(compute_boundary_sha256(94ULL, 65ULL, 2ULL, f94, f94)) ==
                  "ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e");
}

void test_sci61_guards_and_decade_boundary() {
    using namespace titan::common;

    // Golden values at default precision P=7 and P in {1, 15, 34}
    TITAN_REQUIRE(format_scientific_61(0ULL, {}, 0ULL, 7) == "0");
    TITAN_REQUIRE(format_scientific_61(1ULL, {1ULL}, 0ULL, 7) == "1.000000e+00");
    TITAN_REQUIRE(format_scientific_61(6ULL, {55ULL}, 0ULL, 7) == "5.500000e+01");
    TITAN_REQUIRE(format_scientific_61(6ULL, {55ULL}, 0ULL, 1) == "6e+01");
    TITAN_REQUIRE(format_scientific_61(6ULL, {50ULL}, 0ULL, 1) == "5e+01");
    TITAN_REQUIRE(format_scientific_61(64ULL, {12200160415121876738ULL}, 0ULL, 7) ==
                  "1.220016e+19");
    TITAN_REQUIRE(format_scientific_61(64ULL, {12200160415121876738ULL}, 0ULL, 34) ==
                  "1.220016041512187673800000000000000e+19");
    TITAN_REQUIRE(format_scientific_61(65ULL, {1293530146158671551ULL, 1ULL}, 0ULL, 7) ==
                  "1.974027e+19");
    TITAN_REQUIRE(format_scientific_61(65ULL, {1293530146158671551ULL, 1ULL}, 0ULL, 15) ==
                  "1.97402742198682e+19");

    // Decade boundary carry: 99,999,995 at P=7 rounds to 1.000000e+08
    TITAN_REQUIRE(format_scientific_61(27ULL, {99999995ULL}, 0ULL, 7) == "1.000000e+08");
    // Exact half-to-even ties: 125 -> 1.2e+02, 135 -> 1.4e+02 (P=2)
    TITAN_REQUIRE(format_scientific_61(7ULL, {125ULL}, 0ULL, 2) == "1.2e+02");
    TITAN_REQUIRE(format_scientific_61(8ULL, {135ULL}, 0ULL, 2) == "1.4e+02");

    // Difference between exact_in (skipped_limbs==0) and truncated (skipped_limbs>0):
    // Compute exact 125 * 10^64 (divisible by 2^64 since 10^64 = 2^64 * 5^64).
    std::vector<u64> exact_tie = {125ULL};
    for (int i = 0; i < 64; ++i) {
        u128 carry = 0;
        for (u64& limb : exact_tie) {
            const u128 cur = static_cast<u128>(limb) * 10U + carry;
            limb = static_cast<u64>(cur);
            carry = cur >> 64U;
        }
        if (carry != 0) {
            exact_tie.push_back(static_cast<u64>(carry));
        }
    }
    TITAN_REQUIRE(exact_tie.size() == 4);
    TITAN_REQUIRE(exact_tie[0] == 0ULL);
    const u64 tie_bitlen =
        64ULL * (exact_tie.size() - 1) + (64U - static_cast<u32>(std::countl_zero(exact_tie.back())));
    // Exact input (skipped_limbs == 0): 1.25e+66 rounds half-to-even -> 1.2e+66
    TITAN_REQUIRE(format_scientific_61(tie_bitlen, exact_tie, 0ULL, 2) == "1.2e+66");
    // Truncated input (skipped_limbs == 1, top 3 limbs): tie breaks strictly above midpoint -> 1.3e+66
    const std::vector<u64> trunc_tie(exact_tie.begin() + 1, exact_tie.end());
    TITAN_REQUIRE(format_scientific_61(tie_bitlen, trunc_tie, 1ULL, 2) == "1.3e+66");

    // Extreme scale bitlen = 2^61 (must not overflow round_bf_to_u128, E-22)
    const std::vector<u64> extreme_top(8, 0xffffffffffffffffULL);
    const std::string ext_sci =
        format_scientific_61(MAX_BITLEN, extreme_top, (MAX_BITLEN / 64ULL) - 8ULL, 7);
    TITAN_REQUIRE(ext_sci.find("e+694127911065419641") != std::string::npos ||
                  ext_sci.find("e+694127911065419642") != std::string::npos);

    // 4 mandatory input guards rejecting with std::invalid_argument (E-17b, E-22)
    auto expect_invalid = [](const std::function<void()>& fn) {
        bool threw = false;
        try {
            fn();
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    };
    expect_invalid([&]() { (void)format_scientific_61(6ULL, {55ULL}, 0ULL, 0); });
    expect_invalid([&]() { (void)format_scientific_61(6ULL, {55ULL}, 0ULL, 35); });
    expect_invalid([&]() { (void)format_scientific_61(MAX_BITLEN + 1ULL, {1ULL}, 0ULL, 7); });
    expect_invalid([&]() { (void)format_scientific_61(6ULL, {}, 0ULL, 7); });
    expect_invalid([&]() { (void)format_scientific_61(65ULL, {0ULL, 3ULL}, 0ULL, 7); });
    expect_invalid([&]() { (void)format_scientific_61(65ULL, {1ULL, 0ULL}, 0ULL, 7); });
    expect_invalid([&]() { (void)format_scientific_61(0ULL, {1ULL}, 0ULL, 7); });
    // Decade-straddle regression pin (Go FuzzFormatScientific61):
    // [54*2^64, 55*2^64) = [9.961e20, 1.014e21): unambiguous "1.0e+21" at P=2, ambiguous at P=3.
    TITAN_REQUIRE(format_scientific_61(70ULL, {54ULL}, 1ULL, 2) == "1.0e+21");
    expect_invalid([&]() { (void)format_scientific_61(70ULL, {54ULL}, 1ULL, 3); });

    // Straddling rounding midpoint regressions (cross-checked with Go sci61_test.go):
    // 1. bitlen=70, top={46}, skipped=1: [46*2^64, 47*2^64-1] = [8.4855e20, 8.6699e20] straddles 8.5e20 at P=1.
    expect_invalid([&]() { (void)format_scientific_61(70ULL, {46ULL}, 1ULL, 1); });
    // 2. M = 125 * 10^40 (140 bits, not divisible by 2^64): top 2 limbs straddle 1.25e42 at P=2.
    std::vector<u64> mid40 = {125ULL};
    for (int i = 0; i < 40; ++i) {
        u128 carry = 0;
        for (u64& limb : mid40) {
            const u128 cur = static_cast<u128>(limb) * 10U + carry;
            limb = static_cast<u64>(cur);
            carry = cur >> 64U;
        }
        if (carry != 0) {
            mid40.push_back(static_cast<u64>(carry));
        }
    }
    TITAN_REQUIRE(mid40.size() == 3 && mid40[0] != 0ULL);
    const u64 mid40_bitlen =
        64ULL * (mid40.size() - 1) + (64U - static_cast<u32>(std::countl_zero(mid40.back())));
    const std::vector<u64> mid40_top2(mid40.begin() + 1, mid40.end());
    expect_invalid([&]() { (void)format_scientific_61(mid40_bitlen, mid40_top2, 1ULL, 2); });
    TITAN_REQUIRE(format_scientific_61(mid40_bitlen, mid40, 0ULL, 2) == "1.2e+42");
    std::vector<u64> mid40_plus1 = mid40;
    ++mid40_plus1[0];
    TITAN_REQUIRE(format_scientific_61(mid40_bitlen, mid40_plus1, 0ULL, 2) == "1.3e+42");
    std::vector<u64> mid40_minus1 = mid40;
    --mid40_minus1[0];
    TITAN_REQUIRE(format_scientific_61(mid40_bitlen, mid40_minus1, 0ULL, 2) == "1.2e+42");
    // 3. Large scale shift10 > 512: bitlen=2000 (32 limbs, 31 skipped), top={48518} straddles 8.5e601 at P=1.
    expect_invalid([&]() { (void)format_scientific_61(2000ULL, {48518ULL}, 31ULL, 1); });
    // 4. Upper bound strictly below midpoint: trunc_tie with limb[0]-1 => X_hi_max = 125*10^64 - 1 < M.
    std::vector<u64> trunc_below = trunc_tie;
    --trunc_below[0];
    TITAN_REQUIRE(format_scientific_61(tie_bitlen, trunc_below, 1ULL, 2) == "1.2e+66");
    // 5. Odd exact midpoint 135 * 10^64: exact and truncated both round to 1.4e+66.
    std::vector<u64> odd_tie = {135ULL};
    for (int i = 0; i < 64; ++i) {
        u128 carry = 0;
        for (u64& limb : odd_tie) {
            const u128 cur = static_cast<u128>(limb) * 10U + carry;
            limb = static_cast<u64>(cur);
            carry = cur >> 64U;
        }
        if (carry != 0) {
            odd_tie.push_back(static_cast<u64>(carry));
        }
    }
    const u64 odd_bitlen =
        64ULL * (odd_tie.size() - 1) + (64U - static_cast<u32>(std::countl_zero(odd_tie.back())));
    const std::vector<u64> odd_trunc(odd_tie.begin() + 1, odd_tie.end());
    TITAN_REQUIRE(format_scientific_61(odd_bitlen, odd_tie, 0ULL, 2) == "1.4e+66");
    TITAN_REQUIRE(format_scientific_61(odd_bitlen, odd_trunc, 1ULL, 2) == "1.4e+66");
}

void test_merkle_rfc6962_right_promotion() {
    using namespace titan::common;

    // Chunk size validation
    TITAN_REQUIRE(is_valid_merkle_chunk_bytes(1ULL << 20U));
    TITAN_REQUIRE(is_valid_merkle_chunk_bytes(16ULL << 20U));
    TITAN_REQUIRE(is_valid_merkle_chunk_bytes(64ULL << 20U));
    TITAN_REQUIRE(!is_valid_merkle_chunk_bytes(0ULL));
    TITAN_REQUIRE(!is_valid_merkle_chunk_bytes(512ULL << 10U));
    TITAN_REQUIRE(!is_valid_merkle_chunk_bytes(3ULL << 20U));
    TITAN_REQUIRE(!is_valid_merkle_chunk_bytes(128ULL << 20U));

    for (u64 bad : {0ULL, 512ULL << 10U, 3ULL << 20U, 128ULL << 20U}) {
        bool threw = false;
        try {
            MerkleTreeBuilder b(bad);
            (void)b;
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    }

    auto ref_leaf = [](u64 idx, const uint8_t* data, size_t len) -> std::array<uint8_t, 32> {
        Sha256 h;
        const std::string dom = "FIBTITAN-MERKLE-LEAF-V1";
        h.update(reinterpret_cast<const uint8_t*>(dom.data()), dom.size());
        h.update_u64_le(idx);
        h.update_u64_le(static_cast<u64>(len));
        if (len > 0) {
            h.update(data, len);
        }
        return h.finalize();
    };
    auto ref_node = [](const std::array<uint8_t, 32>& l,
                       const std::array<uint8_t, 32>& r) -> std::array<uint8_t, 32> {
        Sha256 h;
        const std::string dom = "FIBTITAN-MERKLE-NODE-V1";
        h.update(reinterpret_cast<const uint8_t*>(dom.data()), dom.size());
        h.update(l.data(), 32);
        h.update(r.data(), 32);
        return h.finalize();
    };
    std::function<std::array<uint8_t, 32>(const std::vector<std::array<uint8_t, 32>>&, size_t,
                                          size_t)>
        ref_mth = [&](const std::vector<std::array<uint8_t, 32>>& leaves, size_t lo,
                      size_t hi) -> std::array<uint8_t, 32> {
        const size_t n = hi - lo;
        if (n == 0) {
            Sha256 h;
            return h.finalize();
        }
        if (n == 1) {
            return leaves[lo];
        }
        size_t k = 1;
        while ((k << 1U) < n) {
            k <<= 1U;
        }
        return ref_node(ref_mth(leaves, lo, lo + k), ref_mth(leaves, lo + k, hi));
    };

    // Test 0, 1, 2, 3, 5, 7 chunks (with both irregular write splits and full chunks)
    const u64 small_chunk = 32;
    for (size_t num_chunks : {size_t{0}, size_t{1}, size_t{2}, size_t{3}, size_t{5}, size_t{7}}) {
        const size_t total_len = (num_chunks == 0) ? 0 : (num_chunks * small_chunk - 7);
        std::vector<uint8_t> payload(total_len);
        for (size_t i = 0; i < total_len; ++i) {
            payload[i] = static_cast<uint8_t>((i * 73 + 19) & 0xffU);
        }

        auto builder = MerkleTreeBuilder::make_for_test_chunk_size(small_chunk);
        size_t pos = 0;
        size_t step = 5;
        while (pos < payload.size()) {
            const size_t take = std::min(step, payload.size() - pos);
            builder.update(payload.data() + pos, take);
            pos += take;
            step = (step == 5) ? 13 : ((step == 13) ? 41 : 5);
        }
        const auto got_root = builder.finalize();
        TITAN_REQUIRE(builder.total_chunks() == num_chunks);

        std::vector<std::array<uint8_t, 32>> leaves;
        for (size_t c = 0; c < num_chunks; ++c) {
            const size_t off = c * small_chunk;
            const size_t clen = std::min<size_t>(small_chunk, payload.size() - off);
            leaves.push_back(ref_leaf(c, payload.data() + off, clen));
        }
        const auto expected_root = ref_mth(leaves, 0, leaves.size());
        TITAN_REQUIRE(got_root == expected_root);
    }

    // CVE-2012-2459 immunity: hash(3 chunks) != hash(4 chunks with chunk 2 duplicated)
    {
        std::vector<uint8_t> c3(3 * small_chunk, 0x42U);
        for (size_t i = 0; i < c3.size(); ++i) {
            c3[i] = static_cast<uint8_t>((i * 31) & 0xffU);
        }
        std::vector<uint8_t> c4 = c3;
        c4.insert(c4.end(), c3.begin() + 2 * small_chunk, c3.end());
        auto b3 = MerkleTreeBuilder::make_for_test_chunk_size(small_chunk);
        b3.update(c3.data(), c3.size());
        auto b4 = MerkleTreeBuilder::make_for_test_chunk_size(small_chunk);
        b4.update(c4.data(), c4.size());
        TITAN_REQUIRE(b3.finalize() != b4.finalize());
    }

    // Real 1 MiB chunk builder over 3 chunks (2.5 MiB)
    {
        const u64 chunk1m = MIN_MERKLE_CHUNK_BYTES;
        std::vector<uint8_t> buf(static_cast<size_t>(2 * chunk1m + 12345), 0xabu);
        MerkleTreeBuilder b(chunk1m);
        TITAN_REQUIRE(b.chunk_bytes() == chunk1m);
        b.update(buf.data(), buf.size());
        const auto got = b.finalize();
        TITAN_REQUIRE(b.total_chunks() == 3ULL);
        const std::vector<std::array<uint8_t, 32>> leaves = {
            ref_leaf(0, buf.data(), chunk1m),
            ref_leaf(1, buf.data() + chunk1m, chunk1m),
            ref_leaf(2, buf.data() + 2 * chunk1m, 12345),
        };
        TITAN_REQUIRE(got == ref_mth(leaves, 0, 3));
    }
}

// 16 deterministic valid 63-bit primes in [2^62, 2^63) outside ForbiddenPrimes.
std::vector<u64> make_test_16_primes() {
    return {
        4611686018427387917ULL, 4611686018427387947ULL, 4611686018427387971ULL,
        4611686018427388007ULL, 4611686018427388031ULL, 4611686018427388037ULL,
        4611686018427388099ULL, 4611686018427388111ULL, 4611686018427388133ULL,
        4611686018427388157ULL, 4611686018427388171ULL, 4611686018427388193ULL,
        4611686018427388201ULL, 4611686018427388229ULL, 4611686018427388259ULL,
        4611686018427388267ULL,
    };
}

void test_takahashi_v3_no_underflow_m1_to_1024() {
    using namespace titan::common;

    ThreadPool pool(4);
    TitanEvalOptions opts;
    opts.leaf_limbs = 1024;
    opts.format = "sci";
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    std::vector<u64> prev2;         // F(0) = 0
    std::vector<u64> prev1 = {1U};  // F(1) = 1
    for (u64 n = 0; n <= 1024; ++n) {
        std::vector<u64> expected;
        if (n == 0) {
            expected = prev2;
        } else if (n == 1) {
            expected = prev1;
        } else {
            expected = detail::add_big(prev2, prev1);
            prev2 = prev1;
            prev1 = expected;
        }

        TitanSessionState state;
        const TitanCommittedItem item = compute_target_pre_challenge(n, 0, opts, pool, state);
        TITAN_REQUIRE(item.n == n);
        TITAN_REQUIRE(item.parent_cassini_ok);
        TITAN_REQUIRE(item.step_mod_ok);
        TITAN_REQUIRE(state.committed_limbs() == expected);
        state.release();
        TITAN_REQUIRE(state.live_ram_bytes() == 0);
    }
}

void test_takahashi_7_golden_sha256_and_challenge() {
    using namespace titan::common;

    struct Golden {
        u64 n;
        u64 bitlen;
        u64 limbs;
        const char* sci;
        const char* sha256;
    };
    const std::vector<Golden> goldens = {
        {0ULL, 0ULL, 0ULL, "0",
         "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
        {1ULL, 1ULL, 1ULL, "1.000000e+00",
         "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
        {2ULL, 1ULL, 1ULL, "1.000000e+00",
         "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
        {10ULL, 6ULL, 1ULL, "5.500000e+01",
         "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
        {93ULL, 64ULL, 1ULL, "1.220016e+19",
         "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
        {94ULL, 65ULL, 2ULL, "1.974027e+19",
         "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
        {1000000ULL, 694241ULL, 10848ULL, "1.953282e+208987",
         "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"},
    };

    ThreadPool pool(8);
    TitanEvalOptions opts;
    opts.leaf_limbs = 1ULL << 20U;
    opts.format = "sci";
    opts.sci_precision = 7;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    const std::vector<u64> primes = make_test_16_primes();
    for (const auto& g : goldens) {
        TitanSessionState state;
        const TitanCommittedItem item = compute_target_pre_challenge(g.n, 0, opts, pool, state);
        TITAN_REQUIRE(item.bitlen == g.bitlen);
        TITAN_REQUIRE(item.limbs == g.limbs);
        TITAN_REQUIRE(item.sci == g.sci);
        TITAN_REQUIRE(item.fibc_sha256 == g.sha256);
        TITAN_REQUIRE(item.parent_cassini_ok);
        TITAN_REQUIRE(item.step_mod_ok);
        if (g.n == 94ULL) {
            TITAN_REQUIRE(item.boundary_sha256 ==
                          "ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e");
        }
        const std::vector<u64> residues = evaluate_challenge_residues_and_release(primes, state);
        TITAN_REQUIRE(residues.size() == primes.size());
        for (size_t j = 0; j < primes.size(); ++j) {
            TITAN_REQUIRE(residues[j] == fast_doubling_mod_u64(g.n, primes[j]));
        }
        TITAN_REQUIRE(state.live_ram_bytes() == 0);
    }
}

void test_mul_ram_toom_f1m_small_leaf() {
    using namespace titan::common;

    ThreadPool pool(4);
    TitanEvalOptions opts;
    opts.leaf_limbs = 64;  // Forces recursive Toom-4 -> Toom-3 -> Karatsuba-2 in RAM
    opts.format = "sci";
    opts.sci_precision = 7;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    TitanSessionState state;
    const TitanCommittedItem item =
        compute_target_pre_challenge(1000000ULL, 0, opts, pool, state);
    TITAN_REQUIRE(item.bitlen == 694241ULL);
    TITAN_REQUIRE(item.limbs == 10848ULL);
    TITAN_REQUIRE(item.sci == "1.953282e+208987");
    TITAN_REQUIRE(item.fibc_sha256 ==
                  "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
    TITAN_REQUIRE(item.parent_cassini_ok);
    TITAN_REQUIRE(item.step_mod_ok);

    const std::vector<u64> primes = make_test_16_primes();
    const std::vector<u64> residues = evaluate_challenge_residues_and_release(primes, state);
    for (size_t j = 0; j < primes.size(); ++j) {
        TITAN_REQUIRE(residues[j] == fast_doubling_mod_u64(1000000ULL, primes[j]));
    }
    TITAN_REQUIRE(state.live_ram_bytes() == 0);
}

void test_dag_execution_list_e10() {
    using namespace titan::common;

    const std::vector<u64> targets = {10ULL, 93ULL, 94ULL, 100000ULL, 100005ULL, 300000ULL, 94ULL};
    const TitanDagPlan plan = build_deterministic_dag(targets);
    TITAN_REQUIRE(plan.target_node_ids.size() == targets.size());
    TITAN_REQUIRE(plan.target_node_ids[2] == plan.target_node_ids[6]);

    bool saw_add_delta = false;
    bool saw_triple = false;
    for (const auto& node : plan.nodes) {
        if (node.n == 100005ULL && node.op == DagOp::ADD_DELTA && node.delta == 5ULL) {
            saw_add_delta = true;
        }
        if (node.n == 300000ULL && node.op == DagOp::TRIPLE) {
            saw_triple = true;
        }
    }
    TITAN_REQUIRE(saw_add_delta);
    TITAN_REQUIRE(saw_triple);

    ThreadPool pool(4);
    TitanEvalOptions opts;
    opts.leaf_limbs = 4096;
    opts.format = "sci";
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    const std::vector<u64> primes = make_test_16_primes();
    std::vector<TitanCommittedItem> commits;
    std::vector<std::vector<u64>> proofs;
    execute_dag_session(
        targets, &plan, opts, pool,
        [&](const TitanCommittedItem& item) -> std::vector<u64> {
            commits.push_back(item);
            return primes;
        },
        [&](int idx, const std::vector<u64>& res) {
            TITAN_REQUIRE(idx == static_cast<int>(proofs.size()));
            proofs.push_back(res);
        });

    TITAN_REQUIRE(commits.size() == targets.size());
    TITAN_REQUIRE(proofs.size() == targets.size());

    // Compare each DAG result bit-for-bit with isolated computation
    for (size_t i = 0; i < targets.size(); ++i) {
        TITAN_REQUIRE(commits[i].item_index == static_cast<int>(i));
        TITAN_REQUIRE(commits[i].n == targets[i]);
        TitanSessionState single_state;
        const TitanCommittedItem ref =
            compute_target_pre_challenge(targets[i], 0, opts, pool, single_state);
        TITAN_REQUIRE(commits[i].fibc_sha256 == ref.fibc_sha256);
        TITAN_REQUIRE(commits[i].boundary_sha256 == ref.boundary_sha256);
        TITAN_REQUIRE(commits[i].sci == ref.sci);
        TITAN_REQUIRE(commits[i].parent_cassini_ok);
        TITAN_REQUIRE(commits[i].step_mod_ok);
        const auto ref_res = evaluate_challenge_residues_and_release(primes, single_state);
        TITAN_REQUIRE(proofs[i] == ref_res);
    }

    // Exercise TRIPLE node used as parent (300 -> 305 via ADD_DELTA, need_pair=true)
    // and DOUBLE_ADD1 node (201 = 2*100 + 1) + custom OocMulHook path.
    {
        const std::vector<u64> t2 = {100ULL, 201ULL, 300ULL, 305ULL};
        bool ooc_called = false;
        TitanEvalOptions ooc_opts = opts;
        ooc_opts.leaf_limbs = 32;
        ooc_opts.ooc_mul_hook = [&](const std::vector<u64>& a, const std::vector<u64>& b,
                                    bool is_sq, std::vector<u64>& out) {
            ooc_called = true;
            out.assign(a.size() + b.size(), 0ULL);
            mul_15smooth_64(a.data(), a.size(), b.data(), b.size(), out.data(), out.size(), is_sq,
                            pool);
        };
        std::vector<TitanCommittedItem> c2;
        execute_dag_session(
            t2, nullptr, ooc_opts, pool,
            [&](const TitanCommittedItem& it) {
                c2.push_back(it);
                return primes;
            },
            [](int, const std::vector<u64>&) {});
        TITAN_REQUIRE(c2.size() == t2.size());
        for (size_t i = 0; i < t2.size(); ++i) {
            TitanSessionState st;
            const auto ref = compute_target_pre_challenge(t2[i], 0, opts, pool, st);
            TITAN_REQUIRE(c2[i].fibc_sha256 == ref.fibc_sha256);
        }
        // Trigger OocMulHook on a >32-limb target (F(10000) has ~109 limbs)
        TitanSessionState st_ooc;
        const auto ooc_item = compute_target_pre_challenge(10000ULL, 0, ooc_opts, pool, st_ooc);
        const auto ref_item = compute_target_pre_challenge(10000ULL, 0, opts, pool, st_ooc);
        TITAN_REQUIRE(ooc_called);
        TITAN_REQUIRE(ooc_item.fibc_sha256 == ref_item.fibc_sha256);
    }
}

void test_single_pass_e02_and_fault_detection() {
    using namespace titan::common;

    const std::string tmp_path = "/tmp/fibtitan_test_t1_4_e02.fibc.tmp";
    struct FileGuard {
        std::string p;
        ~FileGuard() noexcept { std::remove(p.c_str()); }
    } guard{tmp_path};

    ThreadPool pool(4);
    TitanEvalOptions opts;
    opts.leaf_limbs = 4096;
    opts.format = "bin";
    opts.output_tmp_path = tmp_path;
    opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    TitanSessionState state;
    const TitanCommittedItem item =
        compute_target_pre_challenge(10000ULL, 0, opts, pool, state);
    TITAN_REQUIRE(item.merkle_chunk_bytes == MIN_MERKLE_CHUNK_BYTES);
    TITAN_REQUIRE(item.merkle_root_sha256.size() == 64);

    // Read written .fibc.tmp file back and verify SHA-256 and Merkle root match single-pass output
    std::ifstream ifs(tmp_path, std::ios::binary);
    TITAN_REQUIRE(ifs.good());
    std::vector<uint8_t> raw((std::istreambuf_iterator<char>(ifs)),
                             std::istreambuf_iterator<char>());
    TITAN_REQUIRE(raw.size() == 24 + item.limbs * 8);

    Sha256 h;
    h.update(raw.data(), raw.size());
    TITAN_REQUIRE(Sha256::to_hex(h.finalize()) == item.fibc_sha256);

    MerkleTreeBuilder mb(MIN_MERKLE_CHUNK_BYTES);
    mb.update(raw.data(), raw.size());
    TITAN_REQUIRE(Sha256::to_hex(mb.finalize()) == item.merkle_root_sha256);

    // Inject 1-bit fault into committed result before challenge -> must fail 16-prime challenge
    TITAN_REQUIRE(!state.mutable_limbs_for_test().empty());
    state.mutable_limbs_for_test()[0] ^= 1ULL;
    const std::vector<u64> primes = make_test_16_primes();
    const std::vector<u64> bad_res = evaluate_challenge_residues_and_release(primes, state);
    size_t mismatches = 0;
    for (size_t j = 0; j < primes.size(); ++j) {
        if (bad_res[j] != fast_doubling_mod_u64(10000ULL, primes[j])) {
            ++mismatches;
        }
    }
    TITAN_REQUIRE(mismatches == primes.size());
    TITAN_REQUIRE(state.live_ram_bytes() == 0);
}

std::string build_challenge_line(int item_index, const std::vector<u64>& primes) {
    std::ostringstream oss;
    oss << "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":4,\"item_index\":" << item_index
        << ",\"primes\":[";
    for (size_t i = 0; i < primes.size(); ++i) {
        if (i > 0) {
            oss << ',';
        }
        oss << primes[i];
    }
    oss << "]}\n";
    return oss.str();
}

void test_cpu_worker_ipc_v4_calc_and_list() {
    using namespace titan::common;

    const std::vector<u64> primes = make_test_16_primes();
    auto cpu_factory = [](const TitanEvalOptions&, ThreadPool& pool) {
        return make_cpu_leaf_mul_hook(pool);
    };

    // 1. calc 1M (format=sci, merkle_chunk_bytes=16M)
    {
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000000],"
            "\"format\":\"sci\",\"sci_precision\":7,\"punch_hole\":true,\"leaf_limbs\":1048576,"
            "\"regime\":\"R2\",\"ram_budget_bytes\":48318382080,\"compact_mode\":\"auto\","
            "\"merkle_chunk_bytes\":16777216,\"threads\":4}\n" +
            build_challenge_line(0, primes));
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc == 0);

        const std::string out_s = out.str();
        TITAN_REQUIRE(out_s.find("\"type\":\"PROGRESS\"") != std::string::npos);
        TITAN_REQUIRE(out_s.find("\"type\":\"COMMIT_ITEM\"") != std::string::npos);
        TITAN_REQUIRE(
            out_s.find("465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab") !=
            std::string::npos);
        TITAN_REQUIRE(out_s.find("\"merkle_chunk_bytes\":16777216") != std::string::npos);
        TITAN_REQUIRE(out_s.find("\"merkle_root_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(out_s.find("\"type\":\"PROOF_ITEM\"") != std::string::npos);
        TITAN_REQUIRE(out_s.find("\"type\":\"DONE\",\"protocol_version\":4,\"items_completed\":1") !=
                      std::string::npos);
        TITAN_REQUIRE(err_log.str().find("[worker] phase=") != std::string::npos);

        // Verify DONE ram_peak_bytes > 0 and peak_disk_bytes == 0
        std::istringstream lines(out_s);
        std::string line;
        bool saw_done = false;
        while (std::getline(lines, line)) {
            const auto v = jsonl::Parser(line).parse_root();
            const auto& obj = v.as_object();
            if (obj.at("type").as_string() == "DONE") {
                TITAN_REQUIRE(obj.at("peak_disk_bytes").as_u64() == 0ULL);
                TITAN_REQUIRE(obj.at("ram_peak_bytes").as_u64() > 0ULL);
                saw_done = true;
            }
        }
        TITAN_REQUIRE(saw_done);
    }

    // 2. calc 94 (format=bin, temporary output_tmp_path)
    {
        const std::string tmp_path = "/tmp/fibtitan_test_t1_5_f94.fibc.tmp";
        struct Guard {
            std::string p;
            ~Guard() noexcept { std::remove(p.c_str()); }
        } guard{tmp_path};

        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[94],"
            "\"format\":\"bin\",\"sci_precision\":7,\"output_tmp_path\":\"" +
            tmp_path + "\",\"threads\":2}\n" + build_challenge_line(0, primes));
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc == 0);
        TITAN_REQUIRE(
            out.str().find("4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc") !=
            std::string::npos);
        TITAN_REQUIRE(
            out.str().find("ab46655dbe63bcb73df470067b61107791c811f9a5ffd4938db51cdb1eed7b6e") !=
            std::string::npos);

        std::ifstream ifs(tmp_path, std::ios::binary);
        TITAN_REQUIRE(ifs.good());
        std::vector<uint8_t> raw((std::istreambuf_iterator<char>(ifs)),
                                 std::istreambuf_iterator<char>());
        TITAN_REQUIRE(raw.size() == 40);
    }

    // 3. list [10, 93, 94, 1000, 1005, 3000] without explicit DAG and with explicit DAG in INIT
    {
        std::string ch_all;
        for (int i = 0; i < 6; ++i) {
            ch_all += build_challenge_line(i, primes);
        }
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"list\","
            "\"targets\":[10,93,94,1000,1005,3000],\"format\":\"sci\",\"sci_precision\":7,"
            "\"leaf_limbs\":1024,\"threads\":4}\n" +
            ch_all);
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc == 0);
        TITAN_REQUIRE(out.str().find("\"items_completed\":6") != std::string::npos);

        // Explicit INIT.dag payload for [10, 93, 94, 100, 105, 300]
        const std::string dag_init =
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"list\","
            "\"targets\":[10,93,94,100,105,300],\"format\":\"none\",\"sci_precision\":7,"
            "\"spill_dir\":\"/tmp\",\"checkpoint_dir\":\"\",\"checkpoint_policy\":\"auto\","
            "\"resume_path\":\"\",\"keep_checkpoints\":false,\"dag\":{\"nodes\":["
            "{\"id\":0,\"n\":10,\"op\":\"SMALL\",\"parent_a\":-1,\"parent_b\":-1,\"delta\":0,"
            "\"ref_count\":1,\"free_parents\":[]},"
            "{\"id\":1,\"n\":50,\"op\":\"SMALL\",\"parent_a\":-1,\"parent_b\":-1,\"delta\":0,"
            "\"ref_count\":1,\"free_parents\":[]},"
            "{\"id\":2,\"n\":93,\"op\":\"SMALL\",\"parent_a\":-1,\"parent_b\":-1,\"delta\":0,"
            "\"ref_count\":2,\"free_parents\":[]},"
            "{\"id\":3,\"n\":94,\"op\":\"ADD_DELTA\",\"parent_a\":2,\"parent_b\":-1,\"delta\":1,"
            "\"ref_count\":1,\"free_parents\":[]},"
            "{\"id\":4,\"n\":100,\"op\":\"DOUBLE\",\"parent_a\":1,\"parent_b\":-1,\"delta\":0,"
            "\"ref_count\":3,\"free_parents\":[1]},"
            "{\"id\":5,\"n\":105,\"op\":\"ADD_DELTA\",\"parent_a\":4,\"parent_b\":-1,\"delta\":5,"
            "\"ref_count\":1,\"free_parents\":[]},"
            "{\"id\":6,\"n\":300,\"op\":\"TRIPLE\",\"parent_a\":4,\"parent_b\":-1,\"delta\":0,"
            "\"ref_count\":1,\"free_parents\":[]}"
            "],\"target_node_ids\":[0,2,3,4,5,6]}}\n";
        std::istringstream in2(dag_init + ch_all);
        std::ostringstream out2;
        std::ostringstream err2;
        TITAN_REQUIRE(run_worker_stdio_v4(in2, out2, err2, "cpu", cpu_factory) == 0);
        TITAN_REQUIRE(out2.str().find("\"items_completed\":6") != std::string::npos);
    }

#ifdef FIBTITAN_CPU_NO_MAIN
    // Test run_cpu_cli entrypoint directly (valid --stdio-v4 and invalid usage exit 2)
    {
        char arg0[] = "fibtitan-cpu";
        char arg1[] = "--stdio-v4";
        char* argv_ok[] = {arg0, arg1};
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
            "\"format\":\"sci\",\"sci_precision\":7}\n" +
            build_challenge_line(0, primes));
        std::ostringstream out;
        std::ostringstream err_log;
        TITAN_REQUIRE(run_cpu_cli(2, argv_ok, in, out, err_log) == 0);
        TITAN_REQUIRE(
            out.str().find("f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b") !=
            std::string::npos);

        char bad_arg[] = "--unknown";
        char* argv_bad[] = {arg0, bad_arg};
        std::ostringstream out_bad;
        std::ostringstream err_bad;
        TITAN_REQUIRE(run_cpu_cli(2, argv_bad, in, out_bad, err_bad) == 2);
        TITAN_REQUIRE(err_bad.str().find("--stdio-v4") != std::string::npos);
    }
#endif
}

void test_cpu_worker_ipc_v4_rejects_malformed_and_oversized() {
    using namespace titan::common;

    auto cpu_factory = [](const TitanEvalOptions&, ThreadPool& pool) {
        return make_cpu_leaf_mul_hook(pool);
    };
    const std::vector<u64> primes = make_test_16_primes();

    auto expect_error = [&](const std::string& input) {
        std::istringstream in(input);
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc != 0);
        TITAN_REQUIRE(out.str().find("\"type\":\"ERROR\",\"protocol_version\":4") !=
                      std::string::npos);
    };

    // Empty stdin
    expect_error("");
    // protocol_version = 3
    expect_error("{\"type\":\"INIT\",\"protocol_version\":3,\"mode\":\"calc\",\"targets\":[10]}\n");
    // Wrong first message type
    expect_error("{\"type\":\"DONE\",\"protocol_version\":4}\n");
    // Line > 4096 bytes
    expect_error(std::string(4100, ' ') + "\n");
    // Truncated JSON
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"targets\":[10\n");
    // Floating-point number rejected
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1.5]}\n");
    // Invalid mode
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"bogus\",\"targets\":[10]}\n");
    // Empty targets
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[]}\n");
    // format == bin without output_tmp_path
    expect_error(
        "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
        "\"format\":\"bin\"}\n");
    // Invalid merkle_chunk_bytes = 3,000,000 (not power of 2)
    expect_error(
        "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
        "\"merkle_chunk_bytes\":3000000}\n");
    // Invalid leaf_limbs in 1..31
    expect_error(
        "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
        "\"leaf_limbs\":16}\n");
    // Invalid sci_precision
    expect_error(
        "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
        "\"sci_precision\":35}\n");

    const std::string valid_init =
        "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
        "\"format\":\"sci\",\"sci_precision\":7}\n";
    // EOF waiting for CHALLENGE_ITEM
    expect_error(valid_init);
    // CHALLENGE_ITEM with 15 primes (< 16, D-04)
    {
        std::vector<u64> p15(primes.begin(), primes.begin() + 15);
        expect_error(valid_init + build_challenge_line(0, p15));
    }
    // CHALLENGE_ITEM with 33 primes (> 32)
    {
        std::vector<u64> p33 = primes;
        p33.insert(p33.end(), primes.begin(), primes.end());
        p33.push_back(primes[0]);
        expect_error(valid_init + build_challenge_line(0, p33));
    }
    // CHALLENGE_ITEM with wrong item_index
    expect_error(valid_init + build_challenge_line(1, primes));
    // CHALLENGE_ITEM oversized (> 4096 bytes)
    expect_error(valid_init + std::string(4100, 'x') + "\n");
    // CHALLENGE_ITEM with prime below 2^62
    {
        std::vector<u64> bad_p = primes;
        bad_p[0] = 17ULL;
        expect_error(valid_init + build_challenge_line(0, bad_p));
    }
    // JSON parser edge cases: escapes, trailing garbage, leading zero, bad escape, non-object
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10]} trailing\n");
    expect_error("{\"type\":\"INIT\",\"protocol_version\":04,\"mode\":\"calc\",\"targets\":[10]}\n");
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"spill_dir\":\"a\\xb\",\"targets\":[10]}\n");
    expect_error("[1,2,3]\n");
    expect_error("{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[10],"
                 "\"dag\":{\"nodes\":[{\"id\":0,\"n\":10,\"op\":\"INVALID\"}],\"target_node_ids\":[0]}}\n");
    // Escaped characters in JSON string + escape_json_string round-trip
    {
        const std::string escaped = jsonl::escape_json_string("a\"b\\c\nd\re\tf");
        TITAN_REQUIRE(escaped == "\"a\\\"b\\\\c\\nd\\re\\tf\"");
        const auto parsed = jsonl::Parser(escaped).parse_root();
        TITAN_REQUIRE(parsed.as_string() == "a\"b\\c\nd\re\tf");
    }
}

void test_worker_d08_cleanup_on_error_and_sigterm() {
    using namespace titan::common;

    auto cpu_factory = [](const TitanEvalOptions&, ThreadPool& pool) {
        return make_cpu_leaf_mul_hook(pool);
    };

    // 1. Mid-stream error in format=bin removes .fibc.tmp (D-08 zero residual)
    {
        const std::string tmp_path = "/tmp/fibtitan_test_t1_5_err.fibc.tmp";
        std::remove(tmp_path.c_str());
        // Missing CHALLENGE_ITEM causes failure after .fibc.tmp was written
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[94],"
            "\"format\":\"bin\",\"output_tmp_path\":\"" +
            tmp_path + "\"}\n");
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc != 0);
        std::ifstream check_gone(tmp_path);
        TITAN_REQUIRE(!check_gone.good());
    }

    // 2. Cooperative SIGTERM stop flag aborts cleanly and cleans up .fibc.tmp (D-08)
    {
        const std::string tmp_path = "/tmp/fibtitan_test_t1_5_sig.fibc.tmp";
        std::remove(tmp_path.c_str());
#ifdef FIBTITAN_CPU_NO_MAIN
        handle_cpu_termination_signal(SIGTERM);
#else
        worker_stop_flag().store(true, std::memory_order_relaxed);
#endif
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[100000],"
            "\"format\":\"bin\",\"output_tmp_path\":\"" +
            tmp_path + "\"}\n");
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        worker_stop_flag().store(false, std::memory_order_relaxed);
        TITAN_REQUIRE(rc != 0);
        TITAN_REQUIRE(out.str().find("interrupted") != std::string::npos);
        std::ifstream check_gone(tmp_path);
        TITAN_REQUIRE(!check_gone.good());
    }
}

struct ScopedTempDir {
    std::string path;
    explicit ScopedTempDir(const std::string& prefix) {
        static std::atomic<u64> seq{1};
        path = "/tmp/" + prefix + "_" + std::to_string(::getpid()) + "_" +
               std::to_string(seq.fetch_add(1, std::memory_order_relaxed));
        std::filesystem::create_directories(path);
    }
    ~ScopedTempDir() noexcept {
        std::error_code ec;
        std::filesystem::remove_all(path, ec);
    }
    [[nodiscard]] bool is_empty() const {
        return std::filesystem::is_empty(path);
    }
};

void test_slab_io_uring_and_buffered_fallback_parity() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_1_io");
    const size_t nlimbs = 1ULL << 20U;  // 8 MiB
    std::vector<u64> payload(nlimbs);
    for (size_t i = 0; i < nlimbs; ++i) {
        payload[i] = (static_cast<u64>(i) * 0x9e3779b97f4a7c15ULL) ^ 0x55aa55aa12345678ULL;
    }

    auto verify_mode = [&](bool force_buffered) {
        SlabDiskTracker tracker;
        SlabIoConfig cfg;
        cfg.spill_dir = dir.path;
        cfg.punch_hole = true;
        cfg.prefer_io_uring = !force_buffered;
        cfg.force_buffered_fallback = force_buffered;

        {
            SlabFile sf(cfg, &tracker, 0);
            if (force_buffered) {
                TITAN_REQUIRE(!sf.using_io_uring());
            }
            // Write in unaligned chunks (13,337 limbs)
            size_t pos = 0;
            while (pos < nlimbs) {
                const size_t chunk = std::min<size_t>(13337, nlimbs - pos);
                sf.write_limbs_at(pos, payload.data() + pos, chunk);
                pos += chunk;
            }
            TITAN_REQUIRE(sf.size_limbs() == nlimbs);
            TITAN_REQUIRE(tracker.total_write_bytes() >= nlimbs * 8ULL);

            // Read back in unaligned chunks (13,337 limbs) and compare bit-for-bit
            std::vector<u64> got(nlimbs, 0ULL);
            pos = 0;
            while (pos < nlimbs) {
                const size_t chunk = std::min<size_t>(13337, nlimbs - pos);
                sf.read_limbs(pos, got.data() + pos, chunk);
                pos += chunk;
            }
            TITAN_REQUIRE(got == payload);
            TITAN_REQUIRE(tracker.total_read_bytes() >= nlimbs * 8ULL);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
    };

    verify_mode(false);
    verify_mode(true);
}

void test_slab_direct_pread_pool_o_direct_and_tsan() {
    using namespace titan::common;

    // Verify enum name mapping across all 3 stages
    TITAN_REQUIRE(std::string(io_backend_mode_name(IoBackendMode::IoUringDirect)) ==
                  "io_uring_direct");
    TITAN_REQUIRE(std::string(io_backend_mode_name(IoBackendMode::PreadPoolDirect)) ==
                  "pread_pool_direct");
    TITAN_REQUIRE(std::string(io_backend_mode_name(IoBackendMode::BufferedFadvise)) ==
                  "buffered_fadvise");

    // Verify DirectPreadPoolEngine thread clamping [2..4], zero-length no-op, and bad-fd error
    {
        DirectPreadPoolEngine eng_lo(1);
        TITAN_REQUIRE(eng_lo.thread_count() == 2U);
        DirectPreadPoolEngine eng_hi(16);
        TITAN_REQUIRE(eng_hi.thread_count() == 4U);
        uint64_t dummy = 0ULL;
        TITAN_REQUIRE(eng_lo.pread_direct_rc(-1, &dummy, 0U, 0ULL) == 0);
        TITAN_REQUIRE(eng_lo.pwrite_direct_rc(-1, &dummy, 0U, 0ULL) == 0);
        TITAN_REQUIRE(eng_lo.pread_direct_rc(-1, &dummy, 4096U, 0ULL) != 0);
        TITAN_REQUIRE(eng_lo.pwrite_direct_rc(-1, &dummy, 4096U, 0ULL) != 0);
    }

    // PROTO-04 negative witness: simulate_io_uring_eperm=true activates Stage 2 pread_pool_direct
    // keeping O_DIRECT active over disjoint 2 MiB-aligned slices under 4 threads (0 TSan races).
    ScopedTempDir dir("fibtitan_t2_1_pread_pool");
    {
        SlabDiskTracker tracker;
        SlabIoConfig cfg;
        cfg.spill_dir = dir.path;
        cfg.punch_hole = true;
        cfg.prefer_io_uring = true;
        cfg.simulate_io_uring_eperm = true;
        cfg.direct_pool_threads = 4U;
        cfg.io_block_bytes = 2ULL << 20U;
        cfg.prealloc_window_bytes = 4ULL << 20U;

        // 12 MiB (6 x 2 MiB slices) THP-aligned HugeU64Vec for true zero-copy O_DIRECT fan-out
        const size_t nlimbs = 3ULL << 19U;  // 12 MiB = 1,572,864 limbs
        HugeU64Vec payload = HugeU64Vec::alloc_uninit(nlimbs);
        for (size_t i = 0; i < nlimbs; ++i) {
            payload[i] = (static_cast<u64>(i) * 0x9e3779b97f4a7c15ULL) ^ 0xcafebabe01234567ULL;
        }

        SlabFile sf(cfg, &tracker, 0);
        TITAN_REQUIRE(!sf.using_io_uring());
        TITAN_REQUIRE(tracker.has_io_backend());
#ifdef __linux__
        if (sf.using_direct_io()) {
            TITAN_REQUIRE(sf.io_backend_enum() == IoBackendMode::PreadPoolDirect);
            TITAN_REQUIRE(std::string(sf.io_backend_mode()) == "pread_pool_direct");
            TITAN_REQUIRE(std::string(tracker.io_backend_mode_str()) == "pread_pool_direct");
        }
#endif
        // Aligned 12 MiB write + read (multi-slice parallel fan-out + rolling fallocate under io_mu_)
        sf.write_limbs_at(0, payload.data(), nlimbs);
        TITAN_REQUIRE(sf.size_limbs() == nlimbs);
        HugeU64Vec got_aligned = HugeU64Vec::alloc_uninit(nlimbs);
        sf.read_limbs(0, got_aligned.data(), nlimbs);
        TITAN_REQUIRE(std::memcmp(got_aligned.data(), payload.data(), nlimbs * sizeof(u64)) == 0);

        // Unaligned head/tail RMW write + read + EOF zero-fill via Stage 2 bounce path
        std::vector<u64> small_patch(13337U, 0xfeedface11223344ULL);
        sf.write_limbs_at(513U, small_patch.data(), small_patch.size());
        std::vector<u64> got_patch(small_patch.size(), 0ULL);
        sf.read_limbs(513U, got_patch.data(), got_patch.size());
        TITAN_REQUIRE(got_patch == small_patch);

        // Move constructor & move assignment preserve backend_mode_ and pread_pool_
        SlabFile moved(std::move(sf));
        std::vector<u64> eof_read(1024U, 1ULL);
        moved.read_limbs(nlimbs - 512U, eof_read.data(), eof_read.size());
        for (size_t i = 512U; i < eof_read.size(); ++i) {
            TITAN_REQUIRE(eof_read[i] == 0ULL);
        }
    }
    TITAN_REQUIRE(dir.is_empty());
}

void test_r3_ooc_f1m_three_io_backends_and_jsonl_done() {
    using namespace titan::common;

    const std::string want_sha =
        "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab";
    const std::string want_sci = "1.953282e+208987";
    const auto primes = make_test_16_primes();
    ThreadPool pool(4);

    struct BackendCase {
        const char* label;
        bool sim_eperm;
        bool force_buf;
    };
    const std::vector<BackendCase> backend_cases = {
        {"default", false, false},
        {"pread_pool_direct", true, false},
        {"buffered_fadvise", false, true},
    };

    for (const auto& bc : backend_cases) {
        for (const std::string& cm : std::vector<std::string>{"off", "sb2"}) {
            ScopedTempDir spill("fibtitan_t2_8_3mode");
            TitanEvalOptions opts;
            opts.regime = "R3";
            opts.leaf_limbs = 64ULL;
            opts.format = "sci";
            opts.sci_precision = 7;
            opts.compact_mode = cm;
            opts.spill_dir = spill.path;
            opts.punch_hole = true;
            opts.simulate_io_uring_eperm = bc.sim_eperm;
            opts.force_buffered_io = bc.force_buf;
            opts.direct_pool_threads = 3U;
            opts.ooc_punch_granularity_bytes = 4096ULL;
            opts.ooc_stream_window_limbs = 128U;
            opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

            u64 peak_disk = 0ULL;
            u64 total_read = 0ULL;
            u64 total_write = 0ULL;
            std::string reported_backend;
            TitanCommittedItem committed;
            std::vector<u64> proof_res;
            execute_dag_session(
                {1000000ULL}, nullptr, opts, pool,
                [&](const TitanCommittedItem& item) {
                    committed = item;
                    return primes;
                },
                [&](int, const std::vector<u64>& res) { proof_res = res; },
                &peak_disk, &reported_backend, &total_read, &total_write);

            TITAN_REQUIRE(committed.fibc_sha256 == want_sha);
            TITAN_REQUIRE(committed.sci == want_sci);
            TITAN_REQUIRE(peak_disk > 0ULL);
            TITAN_REQUIRE(total_read > 0ULL);
            TITAN_REQUIRE(total_write > 0ULL);
            TITAN_REQUIRE(!reported_backend.empty());
            if (bc.force_buf) {
                TITAN_REQUIRE(reported_backend == "buffered_fadvise");
            } else if (bc.sim_eperm) {
                TITAN_REQUIRE(reported_backend == "pread_pool_direct" ||
                              reported_backend == "buffered_fadvise");
            } else {
                TITAN_REQUIRE(reported_backend == "io_uring_direct" ||
                              reported_backend == "pread_pool_direct" ||
                              reported_backend == "buffered_fadvise");
            }
            TITAN_REQUIRE(proof_res.size() == primes.size());
            for (size_t i = 0; i < primes.size(); ++i) {
                TITAN_REQUIRE(proof_res[i] == fast_doubling_mod_u64(1000000ULL, primes[i]));
            }
            TITAN_REQUIRE(spill.is_empty());
        }
    }

    // Verify JSONL v4 DONE includes "io_backend_mode" on R3 OOC and omits it on pure RAM R2.
    {
        ScopedTempDir spill("fibtitan_t2_8_jsonl_io");
        std::ostringstream in_ss;
        in_ss << "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000000],"
                 "\"format\":\"sci\",\"sci_precision\":7,\"regime\":\"R3\",\"leaf_limbs\":64,"
                 "\"compact_mode\":\"off\",\"spill_dir\":"
              << jsonl::escape_json_string(spill.path) << ",\"punch_hole\":true,\"threads\":2}\n";
        in_ss << "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":4,\"item_index\":0,\"primes\":";
        jsonl::write_u64_array(in_ss, primes);
        in_ss << "}\n";

        std::istringstream in(in_ss.str());
        std::ostringstream out;
        std::ostringstream err_log;
        char arg0[] = "fibtitan-cpu";
        char arg1[] = "--stdio-v4";
        char* argv[] = {arg0, arg1};
        const int rc = run_cpu_cli(2, argv, in, out, err_log);
        TITAN_REQUIRE(rc == 0);
        TITAN_REQUIRE(spill.is_empty());

        std::istringstream out_lines(out.str());
        std::string line;
        bool saw_done_with_backend = false;
        while (std::getline(out_lines, line)) {
            if (line.empty()) {
                continue;
            }
            const auto val = jsonl::Parser(line).parse_root();
            const auto& obj = val.as_object();
            if (obj.at("type").as_string() == "DONE") {
                const auto it = obj.find("io_backend_mode");
                TITAN_REQUIRE(it != obj.end());
                const std::string& mode = it->second.as_string();
                TITAN_REQUIRE(mode == "io_uring_direct" || mode == "pread_pool_direct" ||
                              mode == "buffered_fadvise");
                const auto it_r = obj.find("total_read_bytes");
                const auto it_w = obj.find("total_write_bytes");
                TITAN_REQUIRE(it_r != obj.end() && it_r->second.as_u64() > 0ULL);
                TITAN_REQUIRE(it_w != obj.end() && it_w->second.as_u64() > 0ULL);
                saw_done_with_backend = true;
            }
        }
        TITAN_REQUIRE(saw_done_with_backend);
    }
}

void test_slab_o_direct_einval_fallback() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_1_einval");
    const size_t nlimbs = 512ULL << 10U;  // 4 MiB
    std::vector<u64> payload(nlimbs);
    for (size_t i = 0; i < nlimbs; ++i) {
        payload[i] = static_cast<u64>(i) * 0xbf58476d1ce4e5b9ULL + 17ULL;
    }

    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.prefer_io_uring = true;
    cfg.simulate_odirect_einval = true;

    {
        SlabFile sf(cfg, &tracker);
        TITAN_REQUIRE(!sf.using_io_uring());
        TITAN_REQUIRE(!sf.using_direct_io());
        TITAN_REQUIRE(std::string(sf.io_backend_mode()) == "buffered_fadvise");
        sf.write_limbs_at(0, payload.data(), payload.size());
        std::vector<u64> got(nlimbs, 0ULL);
        sf.read_limbs(0, got.data(), got.size());
        TITAN_REQUIRE(got == payload);
    }
    TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    TITAN_REQUIRE(dir.is_empty());
}

void test_slab_punch_hole_4mib_zero_blocks() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_1_punch");
    const size_t nlimbs = 2ULL << 20U;  // 16 MiB
    std::vector<u64> payload(nlimbs, 0xa5a5a5a5a5a5a5a5ULL);

    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.punch_hole = true;
    cfg.punch_granularity_bytes = 4ULL << 20U;

    {
        SlabFile sf(cfg, &tracker);
        sf.write_limbs_at(0, payload.data(), payload.size());
        TITAN_REQUIRE(sf.live_bytes() == (16ULL << 20U));

        // Steps 1, 2, 3 MiB must NOT punch yet (< 4 MiB granularity)
        for (u64 mib = 1; mib <= 3; ++mib) {
            sf.punch_consumed_prefix(mib << 20U);
            TITAN_REQUIRE(sf.live_bytes() == (16ULL << 20U));
        }

        // At 4 MiB, first 4 MiB hole is punched
        sf.punch_consumed_prefix(4ULL << 20U);
        TITAN_REQUIRE(sf.live_bytes() == (12ULL << 20U));

        // Advance to full 16 MiB
        for (u64 mib = 5; mib <= 16; ++mib) {
            sf.punch_consumed_prefix(mib << 20U);
        }
        TITAN_REQUIRE(sf.live_bytes() == 0ULL);
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);

#ifdef __linux__
        struct stat st{};
        TITAN_REQUIRE(::fstat(sf.fd(), &st) == 0);
        TITAN_REQUIRE(st.st_blocks == 0);
#endif
    }
    TITAN_REQUIRE(dir.is_empty());
}

void test_slab_null_tracker_distinct_ids() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_1_nulltrk");
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.force_buffered_fallback = true;

    {
        SlabFile s1(cfg, nullptr);
        SlabFile s2(cfg, nullptr);
        TITAN_REQUIRE(s1.path() != s2.path());
        const u64 v1 = 111ULL;
        const u64 v2 = 222ULL;
        s1.write_limbs_at(0, &v1, 1);
        s2.write_limbs_at(0, &v2, 1);
        u64 r1 = 0ULL;
        u64 r2 = 0ULL;
        s1.read_limbs(0, &r1, 1);
        s2.read_limbs(0, &r2, 1);
        TITAN_REQUIRE(r1 == v1 && r2 == v2);
    }
    TITAN_REQUIRE(dir.is_empty());
}

void test_slab_raii_and_sigterm_zero_residual() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_1_raii");
    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.force_buffered_fallback = true;

    // 1. Normal RAII destruction of SlabBigInt on disk leaves 0 residual bytes
    {
        SlabBigInt sbi;
        sbi.set_ram(std::vector<u64>(1024, 0x123456789abcdef0ULL));
        sbi.switch_to_disk(cfg, &tracker);
        TITAN_REQUIRE(sbi.is_on_disk());
        TITAN_REQUIRE(sbi.size_limbs() == 1024);
        TITAN_REQUIRE(!dir.is_empty());
        sbi.clear();
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
    }

#ifdef __linux__
    // 2. Async-signal-safe SIGTERM handler cleans up active SlabFiles (D-08)
    int pipefd[2];
    TITAN_REQUIRE(::pipe(pipefd) == 0);
    const pid_t pid = ::fork();
    TITAN_REQUIRE(pid >= 0);
    if (pid == 0) {
        ::close(pipefd[0]);
        struct sigaction sa{};
        sa.sa_handler = [](int sig) noexcept {
            titan::common::SlabDiskTracker::emergency_cleanup_signal_safe();
            ::_exit(128 + sig);
        };
        sa.sa_flags = SA_RESETHAND;
        ::sigemptyset(&sa.sa_mask);
        ::sigaction(SIGTERM, &sa, nullptr);

        SlabDiskTracker child_tracker;
        SlabFile sf(cfg, &child_tracker);
        std::vector<u64> buf(512ULL << 10U, 0xfeedfaceULL);  // 4 MiB
        sf.write_limbs_at(0, buf.data(), buf.size());
        const char ready = 'R';
        const ssize_t wr = ::write(pipefd[1], &ready, 1);
        ::close(pipefd[1]);
        if (wr != 1) {
            ::_exit(2);
        }
        ::pause();
        ::_exit(0);
    }
    ::close(pipefd[1]);
    char ch = '\0';
    TITAN_REQUIRE(::read(pipefd[0], &ch, 1) == 1 && ch == 'R');
    ::close(pipefd[0]);
    TITAN_REQUIRE(!dir.is_empty());
    TITAN_REQUIRE(::kill(pid, SIGTERM) == 0);
    int status = 0;
    TITAN_REQUIRE(::waitpid(pid, &status, 0) == pid);
    TITAN_REQUIRE(WIFEXITED(status) && WEXITSTATUS(status) == 128 + SIGTERM);
    TITAN_REQUIRE(dir.is_empty());
#endif
}

std::vector<u64> make_det_limbs(size_t n, u64 seed) {
    std::vector<u64> out(n);
    u64 s = seed ^ 0x9e3779b97f4a7c15ULL;
    for (size_t i = 0; i < n; ++i) {
        s ^= s >> 12U;
        s ^= s << 25U;
        s ^= s >> 27U;
        out[i] = s * 0x2545f4914f6cdd1dULL;
    }
    if (!out.empty() && out.back() == 0ULL) {
        out.back() = 1ULL;
    }
    return out;
}

void test_ooc_primitives_multi_window_boundaries() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_2_prim");
    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.force_buffered_fallback = true;
    constexpr size_t W = 16U;

    const std::vector<size_t> lengths = {15, 16, 17, 31, 32, 33, 65};
    for (size_t len : lengths) {
        const auto a_ref = make_det_limbs(len, 0x100ULL + len);
        const auto b_ref = make_det_limbs(len > 1 ? len - 1 : 1, 0x200ULL + len);

        SlabBigInt sa;
        SlabBigInt sb;
        sa.set_ram(a_ref);
        sb.set_ram(b_ref);
        sa.switch_to_disk(cfg, &tracker);
        sb.switch_to_disk(cfg, &tracker);

        // cmp_mag
        TITAN_REQUIRE(cmp_mag(sa, sa, W) == 0);
        TITAN_REQUIRE(cmp_mag(sa, sb, W) == detail::cmp_big(a_ref, b_ref));
        TITAN_REQUIRE(cmp_mag(sb, sa, W) == detail::cmp_big(b_ref, a_ref));

        // add_mag
        {
            SlabBigInt out;
            out.init_disk(cfg, &tracker);
            add_mag(sa, sb, out, W);
            std::vector<u64> got;
            out.load_to_ram(got);
            TITAN_REQUIRE(got == detail::add_big(a_ref, b_ref));
        }

        // sub_mag (valid and underflow rejection)
        {
            const bool a_ge = detail::cmp_big(a_ref, b_ref) >= 0;
            SlabBigInt out;
            out.init_disk(cfg, &tracker);
            if (a_ge) {
                sub_mag(sa, sb, out, W);
                std::vector<u64> got;
                out.load_to_ram(got);
                TITAN_REQUIRE(got == detail::sub_big(a_ref, b_ref));
            }
            if (detail::cmp_big(a_ref, b_ref) > 0) {
                bool threw = false;
                try {
                    sub_mag(sb, sa, out, W);
                } catch (const std::runtime_error&) {
                    threw = true;
                }
                TITAN_REQUIRE(threw);
            }
        }

        // shl_small_mag and shr_small_mag (guard limb batch+1 across W=16 boundaries)
        for (unsigned sh : {1U, 7U, 31U, 63U}) {
            SlabBigInt shifted;
            shifted.init_disk(cfg, &tracker);
            shl_small_mag(sa, sh, shifted, W);

            // Reference shl
            std::vector<u64> ref_shl(a_ref.size() + 1, 0ULL);
            u64 carry = 0ULL;
            for (size_t i = 0; i < a_ref.size(); ++i) {
                ref_shl[i] = (a_ref[i] << sh) | carry;
                carry = a_ref[i] >> (64U - sh);
            }
            ref_shl[a_ref.size()] = carry;
            detail::normalize(ref_shl);

            std::vector<u64> got_shl;
            shifted.load_to_ram(got_shl);
            TITAN_REQUIRE(got_shl == ref_shl);

            // Round-trip via shr_small_mag
            SlabBigInt unshifted;
            unshifted.init_disk(cfg, &tracker);
            shr_small_mag(shifted, sh, unshifted, W);
            std::vector<u64> got_shr;
            unshifted.load_to_ram(got_shr);
            TITAN_REQUIRE(got_shr == a_ref);
        }

        // mul_scalar_mag
        {
            const u64 scalar = 0x123456789abcdef1ULL;
            SlabBigInt prod;
            prod.init_disk(cfg, &tracker);
            mul_scalar_mag(sa, scalar, prod, W);
            std::vector<u64> got;
            prod.load_to_ram(got);
            TITAN_REQUIRE(got == detail::mul_u64_big(a_ref, scalar));
        }
    }

    TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    TITAN_REQUIRE(dir.is_empty());
}

void test_div_exact_odd_mag_all_six_divisors() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_2_div6");
    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.force_buffered_fallback = true;
    constexpr size_t W = 16U;

    const auto orig = make_det_limbs(137, 0xabcdef1234ULL);

    auto check_div = [&]<u64 D, u64 D_inv>() {
        SlabBigInt s;
        s.set_ram(orig);
        s.switch_to_disk(cfg, &tracker);
        SlabBigInt prod;
        prod.init_disk(cfg, &tracker);
        mul_scalar_mag(s, D, prod, W);
        div_exact_odd_mag<D, D_inv>(prod, false, W);
        std::vector<u64> got;
        prod.load_to_ram(got);
        TITAN_REQUIRE(got == orig);
    };

    check_div.operator()<3ULL, INV_MOD64_3>();
    check_div.operator()<5ULL, INV_MOD64_5>();
    check_div.operator()<15ULL, INV_MOD64_15>();
    check_div.operator()<45ULL, INV_MOD64_45>();
    check_div.operator()<1575ULL, INV_MOD64_1575>();
    check_div.operator()<7875ULL, INV_MOD64_7875>();

    TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    TITAN_REQUIRE(dir.is_empty());
}

void test_div_exact_odd_fault_injection_rejected() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_2_fault");
    SlabDiskTracker tracker;
    SlabIoConfig cfg;
    cfg.spill_dir = dir.path;
    cfg.force_buffered_fallback = true;
    constexpr size_t W = 16U;

    const auto orig = make_det_limbs(137, 0x7777ULL);
    SlabBigInt s;
    s.set_ram(orig);
    s.switch_to_disk(cfg, &tracker);
    SlabBigInt prod;
    prod.init_disk(cfg, &tracker);
    mul_scalar_mag(s, 7875ULL, prod, W);

    // Flip 1 bit in the middle limb (simulated NVMe bit-flip fault)
    u64 mid = 0ULL;
    prod.read_window(68, &mid, 1);
    mid ^= 1ULL;
    prod.write_window(68, &mid, 1);

    bool threw = false;
    try {
        div_exact_odd_mag<7875ULL, INV_MOD64_7875>(prod, false, W);
    } catch (const std::runtime_error&) {
        threw = true;
    }
    TITAN_REQUIRE(threw);
    s.clear();
    prod.clear();
    TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    TITAN_REQUIRE(dir.is_empty());
}

void test_signed_slab_negative_rejected() {
    using namespace titan::common;

    SignedSlab neg;
    neg.sign = -1;
    neg.mag.set_ram({42ULL});
    bool threw = false;
    try {
        neg.assert_positive_or_zero("unit-test");
    } catch (const std::runtime_error&) {
        threw = true;
    }
    TITAN_REQUIRE(threw);

    // Zero with sign = -1 normalizes without error
    SignedSlab neg_zero;
    neg_zero.sign = -1;
    neg_zero.assert_positive_or_zero("unit-test-zero");
    neg_zero.normalize_zero();
    TITAN_REQUIRE(neg_zero.sign == 0);
}

void test_toom_matrices_vandermonde_exact() {
    using namespace titan::common;

    auto verify_k = [](int k, i64 expected_D, i64 expected_max_abs) {
        const auto& spec = toom_spec(k);
        TITAN_REQUIRE(spec.k == k);
        TITAN_REQUIRE(spec.denom == expected_D);
        const int m = 2 * k - 1;
        const int deg = m - 1;

        i64 max_abs = 0;
        for (int r = 0; r < m; ++r) {
            for (int c = 0; c < m; ++c) {
                const i64 val = spec.M[r][c];
                max_abs = std::max<i64>(max_abs, val < 0 ? -val : val);
            }
        }
        TITAN_REQUIRE(max_abs == expected_max_abs);

        // Verify M * V == D * I_m using exact 128-bit signed arithmetic
        for (int r = 0; r < m; ++r) {
            for (int col = 0; col < m; ++col) {
                __int128 sum = 0;
                for (int idx = 0; idx < m; ++idx) {
                    const i64 p = spec.pts[idx].p;
                    const i64 q = spec.pts[idx].q;
                    __int128 p_pow = 1;
                    for (int e = 0; e < col; ++e) {
                        p_pow *= p;
                    }
                    __int128 q_pow = 1;
                    for (int e = 0; e < deg - col; ++e) {
                        q_pow *= q;
                    }
                    sum += static_cast<__int128>(spec.M[r][idx]) * (p_pow * q_pow);
                }
                const __int128 want = (r == col) ? static_cast<__int128>(expected_D) : 0;
                TITAN_REQUIRE(sum == want);
            }
        }
    };

    verify_k(2, 1, 1);
    verify_k(3, 6, 12);
    verify_k(4, 360, 1800);
    verify_k(5, 12600, 198450);
    verify_k(6, 1008000, 52920000);
}

void test_ooc_toom_m2a_bitexact_all_arities() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_3_m2a");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const std::vector<std::vector<int>> chains = {
        {2}, {3}, {4}, {5}, {6}, {4, 2}, {6, 5},
    };
    const std::vector<u64> leaves = {64, 128, 256, 512};

    for (size_t ci = 0; ci < chains.size(); ++ci) {
        const auto& chain = chains[ci];
        const u64 leaf = leaves[ci % leaves.size()];
        const size_t n_op = (chain.size() == 1) ? 700 : 1200;

        const auto a_ref = make_det_limbs(n_op, 0x3000ULL + ci);
        const auto b_ref = make_det_limbs(n_op - 13, 0x4000ULL + ci);

        // Reference RAM product & square
        std::vector<u64> ref_mul(a_ref.size() + b_ref.size(), 0ULL);
        mul_15smooth_64(a_ref.data(), a_ref.size(), b_ref.data(), b_ref.size(),
                        ref_mul.data(), ref_mul.size(), false, pool);
        detail::normalize(ref_mul);

        std::vector<u64> ref_sq(2 * a_ref.size(), 0ULL);
        mul_15smooth_64(a_ref.data(), a_ref.size(), a_ref.data(), a_ref.size(),
                        ref_sq.data(), ref_sq.size(), true, pool);
        detail::normalize(ref_sq);

        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = leaf;
        ctx.ram_cache_bytes = 0;
        ctx.stream_window_limbs = 128U;

        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);

            SlabBigInt out_mul;
            out_mul.init_disk(ctx.io, &tracker);
            mul_ooc_toom(sa, sb, out_mul, chain, 0, false, ctx, nullptr);
            std::vector<u64> got_mul;
            out_mul.load_to_ram(got_mul);
            TITAN_REQUIRE(got_mul == ref_mul);

            SlabBigInt out_sq;
            out_sq.init_disk(ctx.io, &tracker);
            mul_ooc_toom(sa, sa, out_sq, chain, 0, true, ctx, nullptr);
            std::vector<u64> got_sq;
            out_sq.load_to_ram(got_sq);
            TITAN_REQUIRE(got_sq == ref_sq);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
    }
}

void test_ooc_toom_peak_disk_bounds() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_3_peak");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const size_t n_op = 16384U;
    const double result_bytes = static_cast<double>(2ULL * n_op * sizeof(u64));
    const auto a_ref = make_det_limbs(n_op, 0x9001ULL);
    const auto b_ref = make_det_limbs(n_op, 0x9002ULL);

    auto measure_ratio = [&](const std::vector<int>& chain, bool is_square) -> double {
        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = 512ULL;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 512U;

        {
            SlabBigInt sa;
            sa.set_ram(a_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            SlabBigInt sb;
            if (!is_square) {
                sb.set_ram(b_ref);
                sb.switch_to_disk(ctx.io, &tracker);
            }
            SlabBigInt out;
            out.init_disk(ctx.io, &tracker);
            mul_ooc_toom(sa, is_square ? sa : sb, out, chain, 0, is_square, ctx, nullptr);
            TITAN_REQUIRE(out.size_limbs() >= 2 * n_op - 1);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
        return static_cast<double>(tracker.peak_bytes()) / result_bytes;
    };

    const double r_4_sq = measure_ratio({4}, true);
    const double r_4_mul = measure_ratio({4}, false);
    const double r_6_mul = measure_ratio({6}, false);
    const double r_65_mul = measure_ratio({6, 5}, false);

    TITAN_REQUIRE(r_4_sq <= 1.55);
    TITAN_REQUIRE(r_4_mul <= 2.05);
    TITAN_REQUIRE(r_6_mul <= 2.05);
    TITAN_REQUIRE(r_65_mul <= 2.35);
}

void test_toom_descending_arity_beats_ascending() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_3_desc");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const size_t n_op = 8192U;
    const auto a_ref = make_det_limbs(n_op, 0x5501ULL);
    const auto b_ref = make_det_limbs(n_op, 0x5502ULL);

    auto measure = [&](const std::vector<int>& chain) -> u64 {
        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = 512ULL;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 512U;

        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);
            SlabBigInt out;
            out.init_disk(ctx.io, &tracker);
            mul_ooc_toom(sa, sb, out, chain, 0, false, ctx, nullptr);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        return tracker.peak_bytes();
    };

    const u64 peak_42 = measure({4, 2});
    const u64 peak_24 = measure({2, 4});
    TITAN_REQUIRE(peak_42 < peak_24);
    TITAN_REQUIRE(dir.is_empty());
}

void test_ooc_bin_equals_sci_peak() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_3_binsci");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const size_t n_op = 8192U;
    const auto a_ref = make_det_limbs(n_op, 0x8101ULL);
    const auto b_ref = make_det_limbs(n_op, 0x8102ULL);

    auto run_sink = [&](bool write_bin, std::array<uint8_t, 32>& out_hash) -> u64 {
        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = 512ULL;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 512U;

        const std::string bin_path = dir.path + "/out.fibc.tmp";
        std::ofstream bin_out;
        if (write_bin) {
            bin_out.open(bin_path, std::ios::binary | std::ios::trunc);
            TITAN_REQUIRE(bin_out.good());
        }

        Sha256 h;
        u64 bin_bytes = 0ULL;
        u64 combined_peak = 0ULL;
        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);
            SlabBigInt unused_out;
            FinalStreamSink sink;
            sink.on_limbs = [&](const u64* limbs, size_t count) {
                h.update(reinterpret_cast<const uint8_t*>(limbs), count * sizeof(u64));
                if (write_bin) {
                    bin_out.write(reinterpret_cast<const char*>(limbs),
                                  static_cast<std::streamsize>(count * sizeof(u64)));
                    bin_bytes += count * sizeof(u64);
                }
                const u64 cur_total = tracker.live_bytes() + bin_bytes;
                if (cur_total > combined_peak) {
                    combined_peak = cur_total;
                }
            };
            mul_ooc_toom(sa, sb, unused_out, {4}, 0, false, ctx, &sink);
            combined_peak = std::max(combined_peak, tracker.peak_bytes());
        }
        if (write_bin) {
            bin_out.close();
            std::remove(bin_path.c_str());
        }
        out_hash = h.finalize();
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
        return combined_peak;
    };

    std::array<uint8_t, 32> h_sci{};
    std::array<uint8_t, 32> h_bin{};
    const u64 peak_sci = run_sink(false, h_sci);
    const u64 peak_bin = run_sink(true, h_bin);
    TITAN_REQUIRE(h_sci == h_bin);
    // bin == sci within 1 punch granularity (4096 B)
    const u64 diff = (peak_bin > peak_sci) ? (peak_bin - peak_sci) : (peak_sci - peak_bin);
    TITAN_REQUIRE(diff <= 4096ULL);
}

void test_ooc_sb2x2_and_sb3x3_bitexact() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_4_sb");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    struct Case {
        int m;
        std::vector<int> sub_chain;
        u64 leaf;
        size_t n_op;
    };
    const std::vector<Case> cases = {
        {2, {4}, 64, 1024},
        {2, {4, 4}, 64, 1536},
        {3, {4}, 256, 1536},
    };

    for (size_t ci = 0; ci < cases.size(); ++ci) {
        const auto& tc = cases[ci];
        const auto a_ref = make_det_limbs(tc.n_op, 0x6000ULL + ci);
        const auto b_ref = make_det_limbs(tc.n_op - 17, 0x7000ULL + ci);

        std::vector<u64> ref_mul(a_ref.size() + b_ref.size(), 0ULL);
        mul_15smooth_64(a_ref.data(), a_ref.size(), b_ref.data(), b_ref.size(),
                        ref_mul.data(), ref_mul.size(), false, pool);
        detail::normalize(ref_mul);

        std::vector<u64> ref_sq(2 * a_ref.size(), 0ULL);
        mul_15smooth_64(a_ref.data(), a_ref.size(), a_ref.data(), a_ref.size(),
                        ref_sq.data(), ref_sq.size(), true, pool);
        detail::normalize(ref_sq);

        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = tc.leaf;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 128U;

        // MUL with allow_punch_inputs = true
        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);

            SlabBigInt out;
            out.init_disk(ctx.io, &tracker);
            mul_ooc_sb_compact(sa, sb, out, tc.m, tc.sub_chain, false, true, ctx, nullptr);
            std::vector<u64> got;
            out.load_to_ram(got);
            TITAN_REQUIRE(got == ref_mul);
        }

        // SQ with allow_punch_inputs = true
        {
            SlabBigInt sa;
            sa.set_ram(a_ref);
            sa.switch_to_disk(ctx.io, &tracker);

            SlabBigInt out;
            out.init_disk(ctx.io, &tracker);
            mul_ooc_sb_compact(sa, sa, out, tc.m, tc.sub_chain, true, true, ctx, nullptr);
            std::vector<u64> got;
            out.load_to_ram(got);
            TITAN_REQUIRE(got == ref_sq);
        }

        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
    }

    // Invalid radix_m rejected
    {
        SlabBigInt sa;
        SlabBigInt sb;
        SlabBigInt out;
        OocContext ctx;
        bool threw = false;
        try {
            mul_ooc_sb_compact(sa, sb, out, 4, {4}, false, false, ctx, nullptr);
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    }
}

void test_ooc_sb2x2_compact_peak() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_4_peak");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const size_t n_op = 16384U;
    const double result_bytes = static_cast<double>(2ULL * n_op * sizeof(u64));
    const auto a_ref = make_det_limbs(n_op, 0xa101ULL);
    const auto b_ref = make_det_limbs(n_op, 0xa102ULL);

    auto measure_sb = [&](int m, const std::vector<int>& sub_chain) -> double {
        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = 512ULL;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 512U;

        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);
            SlabBigInt out;
            out.init_disk(ctx.io, &tracker);
            mul_ooc_sb_compact(sa, sb, out, m, sub_chain, false, true, ctx, nullptr);
            TITAN_REQUIRE(out.size_limbs() >= 2 * n_op - 1);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        TITAN_REQUIRE(dir.is_empty());
        return static_cast<double>(tracker.peak_bytes()) / result_bytes;
    };

    const double r_sb2_4 = measure_sb(2, {4});
    const double r_sb2_44 = measure_sb(2, {4, 4});
    const double r_sb3_4 = measure_sb(3, {4});

    TITAN_REQUIRE(r_sb2_4 <= 1.80);
    TITAN_REQUIRE(r_sb2_44 <= 2.05);
    TITAN_REQUIRE(r_sb3_4 <= 1.70);

    // Verify bin == sci peak on SB2x2+[4] via root_sink
    auto run_sb_sink = [&](bool write_bin, std::array<uint8_t, 32>& h_out) -> u64 {
        SlabDiskTracker tracker;
        OocContext ctx;
        ctx.io.spill_dir = dir.path;
        ctx.io.force_buffered_fallback = true;
        ctx.io.punch_hole = true;
        ctx.io.punch_granularity_bytes = 4096ULL;
        ctx.tracker = &tracker;
        ctx.leaf_hook = leaf_hook;
        ctx.leaf_limbs = 512ULL;
        ctx.ram_cache_bytes = 0ULL;
        ctx.stream_window_limbs = 512U;

        const std::string bin_path = dir.path + "/sb_out.fibc.tmp";
        std::ofstream bin_out;
        if (write_bin) {
            bin_out.open(bin_path, std::ios::binary | std::ios::trunc);
        }
        Sha256 h;
        u64 bin_bytes = 0ULL;
        u64 combined_peak = 0ULL;
        {
            SlabBigInt sa;
            SlabBigInt sb;
            sa.set_ram(a_ref);
            sb.set_ram(b_ref);
            sa.switch_to_disk(ctx.io, &tracker);
            sb.switch_to_disk(ctx.io, &tracker);
            SlabBigInt unused_out;
            FinalStreamSink sink;
            sink.on_limbs = [&](const u64* limbs, size_t count) {
                h.update(reinterpret_cast<const uint8_t*>(limbs), count * sizeof(u64));
                if (write_bin) {
                    bin_out.write(reinterpret_cast<const char*>(limbs),
                                  static_cast<std::streamsize>(count * sizeof(u64)));
                    bin_bytes += count * sizeof(u64);
                }
                combined_peak = std::max(combined_peak, tracker.live_bytes() + bin_bytes);
            };
            mul_ooc_sb_compact(sa, sb, unused_out, 2, {4}, false, true, ctx, &sink);
            combined_peak = std::max(combined_peak, tracker.peak_bytes());
        }
        if (write_bin) {
            bin_out.close();
            std::remove(bin_path.c_str());
        }
        h_out = h.finalize();
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
        return combined_peak;
    };

    std::array<uint8_t, 32> h_sci{};
    std::array<uint8_t, 32> h_bin{};
    const u64 p_sci = run_sb_sink(false, h_sci);
    const u64 p_bin = run_sb_sink(true, h_bin);
    TITAN_REQUIRE(h_sci == h_bin);
    const u64 d = (p_bin > p_sci) ? (p_bin - p_sci) : (p_sci - p_bin);
    TITAN_REQUIRE(d <= 4096ULL);
}

void test_sb2x2_readonly_inputs_preserved() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_t2_4_ro");
    ThreadPool pool(4);
    auto leaf_hook = make_cpu_leaf_mul_hook(pool);

    const size_t n_op = 16384U;
    const double result_bytes = static_cast<double>(2ULL * n_op * sizeof(u64));
    const auto a_ref = make_det_limbs(n_op, 0xb201ULL);
    const auto b_ref = make_det_limbs(n_op, 0xb202ULL);

    auto hash_slab = [](const SlabBigInt& s) -> std::array<uint8_t, 32> {
        std::vector<u64> v;
        s.load_to_ram(v);
        Sha256 h;
        h.update(reinterpret_cast<const uint8_t*>(v.data()), v.size() * sizeof(u64));
        return h.finalize();
    };

    SlabDiskTracker tracker;
    OocContext ctx;
    ctx.io.spill_dir = dir.path;
    ctx.io.force_buffered_fallback = true;
    ctx.io.punch_hole = true;
    ctx.io.punch_granularity_bytes = 4096ULL;
    ctx.tracker = &tracker;
    ctx.leaf_hook = leaf_hook;
    ctx.leaf_limbs = 512ULL;
    ctx.ram_cache_bytes = 0ULL;
    ctx.stream_window_limbs = 512U;

    {
        SlabBigInt sa;
        SlabBigInt sb;
        sa.set_ram(a_ref);
        sb.set_ram(b_ref);
        sa.switch_to_disk(ctx.io, &tracker);
        sb.switch_to_disk(ctx.io, &tracker);

        const auto ha_before = hash_slab(sa);
        const auto hb_before = hash_slab(sb);

        SlabBigInt out;
        out.init_disk(ctx.io, &tracker);
        mul_ooc_sb_compact(sa, sb, out, 2, {4}, false, false, ctx, nullptr);

        TITAN_REQUIRE(hash_slab(sa) == ha_before);
        TITAN_REQUIRE(hash_slab(sb) == hb_before);
    }

    const double ratio = static_cast<double>(tracker.peak_bytes()) / result_bytes;
    TITAN_REQUIRE(ratio <= 2.05);
    TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    TITAN_REQUIRE(dir.is_empty());
}

void test_solve_optimal_toom_chain_matches_go_and_prd() {
    using namespace titan::common;

    constexpr u64 GiB = 1ULL << 30U;
    constexpr u64 DEFAULT_GPU_LEAF = 3ULL << 26U;  // 1.50 GiB
    const u64 ram5098 = (5098ULL * GiB) / 100ULL;
    const u64 disk447 = 447ULL * GiB;
    const u64 disk412 = 412ULL * GiB;
    const u64 disk1000 = 1000ULL * GiB;
    const u64 ram45 = 45ULL * GiB;

    auto parent_limbs = [](u64 n) -> u64 {
        const u64 bl = estimate_fib_bitlen_exact(n);
        const u64 limbs = (bl == 0ULL) ? 0ULL : ((bl - 1ULL) / 64ULL + 1ULL);
        return limbs / 2ULL + 2ULL;
    };

    // 1. F(100B): 100%_RAM, PeakDiskBytes == 0
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(100000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.ram_mode == "100%_RAM");
        TITAN_REQUIRE(p.peak_disk_bytes == 0ULL);
        TITAN_REQUIRE(p.peak_ram_bytes <= ram45);
    }

    // 2. F(250B): [4, 2], FULL_RAM(L>=1), <= 41 GiB
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(250000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE(p.ram_mode == "FULL_RAM(L>=1)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 41ULL * GiB);
        TITAN_REQUIRE(p.peak_ram_bytes <= ram45);
    }

    // 3. F(500B): [5, 3], FULL_RAM(L>=1), <= 82 GiB
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(500000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE(p.ram_mode == "FULL_RAM(L>=1)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 82ULL * GiB);
        TITAN_REQUIRE(p.peak_ram_bytes <= ram45);
    }

    // 4. F(1T): [6, 5], FULL_RAM(L>=1), <= 165 GiB, checkpoint "half" == 0
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(1000000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.checkpoint_policy = "half";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE((p.chain == std::vector<int>{6, 5}));
        TITAN_REQUIRE(p.ram_mode == "FULL_RAM(L>=1)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 165ULL * GiB);
        TITAN_REQUIRE(p.checkpoint_bytes == 0ULL);
    }

    // 5. F(1.5T): HALF_RAM(acc_L1+L>=2), <= 268 GiB (matching Go sysinfo/probe.go & T2.10)
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(1500000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE((p.chain == std::vector<int>{5, 4, 3}));
        TITAN_REQUIRE(p.ram_mode == "HALF_RAM(acc_L1+L>=2)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 268ULL * GiB);
        TITAN_REQUIRE(p.peak_ram_bytes <= ram45);
    }

    // 6. F(2T): [6, 5, 2], HALF_RAM(acc_L1+L>=2), <= 355 GiB; --compact sb2 -> SB2+[6, 5], <= 285 GiB
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(2000000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE((p.chain == std::vector<int>{6, 5, 2}));
        TITAN_REQUIRE(p.ram_mode == "HALF_RAM(acc_L1+L>=2)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 355ULL * GiB);

        req.compact_mode = "sb2";
        const auto psb = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(psb.compact_root == 2);
        TITAN_REQUIRE((psb.chain == std::vector<int>{6, 5}));
        TITAN_REQUIRE(psb.peak_disk_bytes <= 285ULL * GiB);
    }

    // 7. F(2.42T): auto -> SB2+[6, 6] <= 350 GiB (half ckpt <= 412 GiB), off -> error
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(2420000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 2);
        TITAN_REQUIRE(p.ram_mode == "SB2+FULL_RAM(L>=2)");
        TITAN_REQUIRE(p.peak_disk_bytes <= 350ULL * GiB);

        req.checkpoint_policy = "half";
        const auto ph = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(ph.peak_disk_bytes + ph.checkpoint_bytes <= disk412);
        TITAN_REQUIRE(ph.checkpoint_bytes > 0ULL);

        req.compact_mode = "off";
        req.checkpoint_policy.clear();
        bool threw = false;
        try {
            (void)solve_optimal_toom_chain(req);
        } catch (const std::runtime_error&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    }

    // 8. F(4T) under Profil B (1000 GiB free): selects minimum total-cost chain matching Go probe.go
    //    (strictly cheaper than naive leaf-minimal [6, 6, 3])
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(4000000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk1000;
        req.compact_mode = "off";
        req.gpu_garner = true;
        const auto p = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p.compact_root == 0);
        TITAN_REQUIRE((p.chain != std::vector<int>{6, 6, 3}));
        TITAN_REQUIRE((p.chain == std::vector<int>{5, 5, 5}));
        TITAN_REQUIRE(p.peak_ram_bytes <= ram45);
        // Must fail under Profil A (447 GiB free)
        req.phys_free_bytes = disk447;
        req.compact_mode = "auto";
        bool threw = false;
        try {
            (void)solve_optimal_toom_chain(req);
        } catch (const std::runtime_error&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    }

    // 9. GPUGarner = false (VmHWM = 15 GiB): F(1T) stays FULL_RAM(L>=1), F(2T) switches to FULL_RAM(L>=2)
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(1000000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk447;
        req.compact_mode = "off";
        req.gpu_garner = false;
        const auto p1 = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p1.ram_mode == "FULL_RAM(L>=1)");
        TITAN_REQUIRE(p1.peak_ram_bytes <= ram45);

        req.operand_limbs = parent_limbs(2000000000000ULL);
        const auto p2 = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(p2.ram_mode == "FULL_RAM(L>=2)");
        TITAN_REQUIRE(p2.peak_ram_bytes <= ram45);
    }

    // 10. Edge cases: sb3, is_square, direct leaf, checkpoint policies, invalid parameters
    {
        ToomPlanRequest req;
        req.operand_limbs = parent_limbs(1000000000000ULL);
        req.leaf_limbs = DEFAULT_GPU_LEAF;
        req.ram_avail_bytes = ram5098;
        req.phys_free_bytes = disk1000;
        req.compact_mode = "sb3";
        req.checkpoint_policy = "auto";
        req.is_square = true;
        const auto psb3 = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(psb3.compact_root == 3);

        req.checkpoint_policy = "quarter";
        const auto pq = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(pq.checkpoint_bytes > 0ULL);

        req.checkpoint_policy = "all";
        const auto pall = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(pall.checkpoint_bytes > pq.checkpoint_bytes);

        // Direct leaf (operand_limbs <= leaf_limbs)
        req.operand_limbs = 100ULL;
        req.checkpoint_policy.clear();
        const auto pdirect = solve_optimal_toom_chain(req);
        TITAN_REQUIRE(pdirect.chain.empty() && pdirect.estimated_leaves == 1ULL);

        // Invalid leaf_limbs, zero RAM, invalid compact_mode, invalid checkpoint_policy
        auto expect_throw = [](const ToomPlanRequest& bad) {
            bool threw = false;
            try {
                (void)solve_optimal_toom_chain(bad);
            } catch (const std::exception&) {
                threw = true;
            }
            TITAN_REQUIRE(threw);
        };
        ToomPlanRequest bad = req;
        bad.leaf_limbs = 16ULL;
        expect_throw(bad);
        bad = req;
        bad.ram_avail_bytes = 0ULL;
        expect_throw(bad);
        bad = req;
        bad.compact_mode = "bogus";
        expect_throw(bad);
        bad = req;
        bad.checkpoint_policy = "bogus";
        expect_throw(bad);
    }
}

void test_sha256_shani_scalar_parity_and_vectors() {
    using namespace titan::common;

    struct ScalarGuard {
        ~ScalarGuard() noexcept { Sha256::set_force_scalar_for_test(false); }
    } guard;

    auto hash_bytes_hex = [](const uint8_t* data, size_t len, bool force_scalar,
                             const std::vector<size_t>& splits) -> std::string {
        Sha256::set_force_scalar_for_test(force_scalar);
        Sha256 h;
        if (splits.empty()) {
            h.update(data, len);
        } else {
            size_t pos = 0;
            size_t si = 0;
            while (pos < len) {
                const size_t chunk = std::min(splits[si % splits.size()], len - pos);
                h.update(data + pos, chunk);
                pos += chunk;
                ++si;
            }
        }
        return Sha256::to_hex(h.finalize());
    };

    // 1. Standard NIST FIPS 180-4 vectors in both SHA-NI and forced-scalar modes
    const std::string empty_s;
    const std::string abc_s = "abc";
    const std::string msg448 =
        "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq";
    const std::string million_a(1000000U, 'a');

    for (bool force_scalar : {false, true}) {
        TITAN_REQUIRE(hash_bytes_hex(nullptr, 0, force_scalar, {}) ==
                      "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
        TITAN_REQUIRE(hash_bytes_hex(reinterpret_cast<const uint8_t*>(abc_s.data()), abc_s.size(),
                                     force_scalar, {}) ==
                      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
        TITAN_REQUIRE(hash_bytes_hex(reinterpret_cast<const uint8_t*>(msg448.data()), msg448.size(),
                                     force_scalar, {7, 13, 19}) ==
                      "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1");
        TITAN_REQUIRE(hash_bytes_hex(reinterpret_cast<const uint8_t*>(million_a.data()),
                                     million_a.size(), force_scalar, {1000, 64, 63, 65, 4096}) ==
                      "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0");
    }

    // 2. Random split parity over lengths 0..4099 bytes (stepped across all block boundaries)
    std::vector<uint8_t> buf(4100U);
    u64 st = 0x123456789abcdef0ULL;
    for (size_t i = 0; i < buf.size(); ++i) {
        st = st * 6364136223846793005ULL + 1442695040888963407ULL;
        buf[i] = static_cast<uint8_t>(st >> 56U);
    }
    const std::vector<size_t> test_lens = {
        0, 1, 55, 56, 57, 63, 64, 65, 127, 128, 129, 255, 256, 511, 512, 1023, 1024, 4095, 4096,
        4099};
    const std::vector<size_t> splits = {1, 3, 7, 15, 31, 63, 64, 65, 127, 131};
    for (size_t len : test_lens) {
        const std::string h_fast = hash_bytes_hex(buf.data(), len, false, splits);
        const std::string h_scalar = hash_bytes_hex(buf.data(), len, true, splits);
        TITAN_REQUIRE(h_fast == h_scalar);
    }

    // 3. 7/7 Golden FIBC frames parity (including F(1M)) under both paths
    ThreadPool pool(4);
    TitanEvalOptions opts;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
    const std::vector<std::pair<u64, std::string>> golden = {
        {0ULL, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"},
        {1ULL, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"},
        {2ULL, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"},
        {10ULL, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"},
        {93ULL, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"},
        {94ULL, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"},
        {1000000ULL, "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"},
    };
    for (bool force_scalar : {false, true}) {
        Sha256::set_force_scalar_for_test(force_scalar);
        for (const auto& [n, want] : golden) {
            TitanSessionState s;
            const auto item = compute_target_pre_challenge(n, 0, opts, pool, s);
            TITAN_REQUIRE(item.fibc_sha256 == want);
        }
    }
    Sha256::set_force_scalar_for_test(false);
}

void test_sha256_shani_throughput_sanity() {
    using namespace titan::common;

#if !defined(__SANITIZE_ADDRESS__) && !defined(__SANITIZE_THREAD__) && \
    !defined(FIBTITAN_COVERAGE_BUILD)
    if (!Sha256::shani_supported()) {
        std::cout << "  [INFO] SHA-NI not supported on this CPU; skipping throughput gate\n";
        return;
    }
    constexpr size_t TOTAL_BYTES = 256ULL << 20U;  // 256 MiB
    std::vector<uint8_t> data(TOTAL_BYTES, 0x5aU);
    Sha256::set_force_scalar_for_test(false);

    // Warmup
    {
        Sha256 hw;
        hw.update(data.data(), 4ULL << 20U);
        (void)hw.finalize();
    }

    const auto t0 = std::chrono::steady_clock::now();
    Sha256 h;
    h.update(data.data(), data.size());
    const auto digest = h.finalize();
    const auto t1 = std::chrono::steady_clock::now();

    const double secs = std::chrono::duration<double>(t1 - t0).count();
    const double gb_per_s = (static_cast<double>(TOTAL_BYTES) / 1e9) / secs;
    std::cout << "  [BENCH] SHA-NI 256 MiB: " << gb_per_s << " GB/s (" << (secs * 1000.0)
              << " ms, digest=" << Sha256::to_hex(digest).substr(0, 16) << "...)\n";
    TITAN_REQUIRE(gb_per_s >= 1.80);
#else
    // Under ASan/TSan/coverage, verify shani_supported() executes cleanly and returns consistent result
    const bool sup = Sha256::shani_supported();
    TITAN_REQUIRE(sup == Sha256::shani_supported());
#endif
}

void test_checkpoint_write_interrupt_resume_and_autopurge() {
    using namespace titan::common;

    ScopedTempDir spill_dir("fibtitan_t2_7_spill");
    ScopedTempDir ckpt_dir("fibtitan_t2_7_ckpt");
    ThreadPool pool(4);

    // 1. Run F(1M) in R3 (leaf_limbs=64) with checkpoint_policy=half and interrupt right after commit
    TitanEvalOptions opts;
    opts.regime = "R3";
    opts.leaf_limbs = 64ULL;
    opts.format = "sci";
    opts.sci_precision = 7;
    opts.compact_mode = "off";
    opts.spill_dir = spill_dir.path;
    opts.checkpoint_dir = ckpt_dir.path;
    opts.checkpoint_policy = "half";
    opts.keep_checkpoints = false;
    opts.ooc_punch_granularity_bytes = 4096ULL;
    opts.ooc_stream_window_limbs = 128U;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    u64 interrupted_step = 0ULL;
    opts.test_interrupt_after_checkpoint_cb = [&](u64 step_m) {
        interrupted_step = step_m;
        throw std::runtime_error("injected_interrupt_after_checkpoint");
    };

    bool interrupted = false;
    try {
        TitanSessionState st;
        (void)compute_target_pre_challenge(1000000ULL, 0, opts, pool, st);
    } catch (const std::runtime_error& ex) {
        interrupted = (std::string(ex.what()).find("injected_interrupt") != std::string::npos);
    }
    TITAN_REQUIRE(interrupted);
    TITAN_REQUIRE(interrupted_step == 500000ULL);
    // Spill dir must be strictly empty (0 residual bytes, D-08)
    TITAN_REQUIRE(spill_dir.is_empty());
    // Committed checkpoint files must exist with zero .tmp or .fibtitan.lock leftover
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/state_a.fibc"));
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/state_b.fibc"));
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/checkpoint.json"));
    TITAN_REQUIRE(!std::filesystem::exists(ckpt_dir.path + "/state_a.fibc.tmp"));
    TITAN_REQUIRE(!std::filesystem::exists(ckpt_dir.path + "/state_b.fibc.tmp"));
    TITAN_REQUIRE(!std::filesystem::exists(ckpt_dir.path + "/checkpoint.json.tmp"));
    TITAN_REQUIRE(!std::filesystem::exists(ckpt_dir.path + "/.fibtitan.lock"));

    // 2. Resume from committed checkpoint -> exact F(1M) SHA-256 + D-08 auto-purge of ckpt & spill
    TitanEvalOptions resume_opts = opts;
    resume_opts.resume_path = ckpt_dir.path;
    resume_opts.test_interrupt_after_checkpoint_cb = nullptr;

    const auto primes = make_test_16_primes();
    u64 peak_disk = 0ULL;
    TitanCommittedItem committed;
    std::vector<u64> proof_res;
    execute_dag_session(
        {1000000ULL}, nullptr, resume_opts, pool,
        [&](const TitanCommittedItem& item) {
            committed = item;
            return primes;
        },
        [&](int, const std::vector<u64>& res) { proof_res = res; }, &peak_disk);

    TITAN_REQUIRE(committed.fibc_sha256 ==
                  "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
    TITAN_REQUIRE(committed.sci == "1.953282e+208987");
    TITAN_REQUIRE(committed.parent_cassini_ok);
    TITAN_REQUIRE(committed.step_mod_ok);
    TITAN_REQUIRE(proof_res.size() == primes.size());
    for (size_t i = 0; i < primes.size(); ++i) {
        TITAN_REQUIRE(proof_res[i] == fast_doubling_mod_u64(1000000ULL, primes[i]));
    }
    // Both checkpoint_dir and spill_dir strictly empty after successful resume (D-08)
    TITAN_REQUIRE(ckpt_dir.is_empty());
    TITAN_REQUIRE(spill_dir.is_empty());
}

void test_checkpoint_keep_checkpoints_optin() {
    using namespace titan::common;

    ScopedTempDir spill_dir("fibtitan_t2_7_keep_sp");
    ScopedTempDir ckpt_dir("fibtitan_t2_7_keep_ck");
    ThreadPool pool(4);

    TitanEvalOptions opts;
    opts.regime = "R3";
    opts.leaf_limbs = 64ULL;
    opts.format = "sci";
    opts.compact_mode = "off";
    opts.spill_dir = spill_dir.path;
    opts.checkpoint_dir = ckpt_dir.path;
    opts.checkpoint_policy = "half";
    opts.keep_checkpoints = true;
    opts.ooc_punch_granularity_bytes = 4096ULL;
    opts.ooc_stream_window_limbs = 128U;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

    const auto primes = make_test_16_primes();
    TitanCommittedItem committed;
    execute_dag_session(
        {1000000ULL}, nullptr, opts, pool,
        [&](const TitanCommittedItem& item) {
            committed = item;
            return primes;
        },
        [](int, const std::vector<u64>&) {});

    TITAN_REQUIRE(committed.fibc_sha256 ==
                  "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
    TITAN_REQUIRE(spill_dir.is_empty());
    // Checkpoint files preserved when keep_checkpoints == true (no .tmp, no .fibtitan.lock)
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/state_a.fibc"));
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/state_b.fibc"));
    TITAN_REQUIRE(std::filesystem::exists(ckpt_dir.path + "/checkpoint.json"));
    TITAN_REQUIRE(!std::filesystem::exists(ckpt_dir.path + "/.fibtitan.lock"));
}

void test_checkpoint_policies_quarter_all_and_lock() {
    using namespace titan::common;

    ScopedTempDir spill_dir("fibtitan_t2_7_pol_sp");
    ScopedTempDir ckpt_q("fibtitan_t2_7_pol_q");
    ScopedTempDir ckpt_all("fibtitan_t2_7_pol_all");
    ThreadPool pool(4);

    // 1. Policy "quarter": writes checkpoint at step_m = 250,000 and resumes cleanly
    {
        TitanEvalOptions opts;
        opts.regime = "R3";
        opts.leaf_limbs = 64ULL;
        opts.spill_dir = spill_dir.path;
        opts.checkpoint_dir = ckpt_q.path;
        opts.checkpoint_policy = "quarter";
        opts.keep_checkpoints = true;
        opts.ooc_punch_granularity_bytes = 4096ULL;
        opts.ooc_stream_window_limbs = 128U;
        opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

        std::vector<u64> steps;
        opts.test_interrupt_after_checkpoint_cb = [&](u64 step_m) {
            steps.push_back(step_m);
        };

        const auto primes = make_test_16_primes();
        TitanCommittedItem committed;
        execute_dag_session(
            {1000000ULL}, nullptr, opts, pool,
            [&](const TitanCommittedItem& item) {
                committed = item;
                return primes;
            },
            [](int, const std::vector<u64>&) {});
        TITAN_REQUIRE((steps == std::vector<u64>{250000ULL}));
        TITAN_REQUIRE(committed.fibc_sha256 ==
                      "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");

        // Resume from quarter checkpoint (step_m = 250,000, bit_index = 2) with auto-purge
        opts.resume_path = ckpt_q.path;
        opts.keep_checkpoints = false;
        opts.test_interrupt_after_checkpoint_cb = nullptr;
        execute_dag_session(
            {1000000ULL}, nullptr, opts, pool,
            [&](const TitanCommittedItem& item) {
                committed = item;
                return primes;
            },
            [](int, const std::vector<u64>&) {});
        TITAN_REQUIRE(committed.fibc_sha256 ==
                      "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
        TITAN_REQUIRE(ckpt_q.is_empty());
    }

    // 2. Policy "all": atomic replacement 250,000 -> 500,000
    {
        TitanEvalOptions opts;
        opts.regime = "R3";
        opts.leaf_limbs = 64ULL;
        opts.spill_dir = spill_dir.path;
        opts.checkpoint_dir = ckpt_all.path;
        opts.checkpoint_policy = "all";
        opts.keep_checkpoints = false;
        opts.ooc_punch_granularity_bytes = 4096ULL;
        opts.ooc_stream_window_limbs = 128U;
        opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

        std::vector<u64> steps;
        opts.test_interrupt_after_checkpoint_cb = [&](u64 step_m) {
            steps.push_back(step_m);
        };
        const auto primes = make_test_16_primes();
        execute_dag_session(
            {1000000ULL}, nullptr, opts, pool,
            [&](const TitanCommittedItem&) { return primes; },
            [](int, const std::vector<u64>&) {});
        TITAN_REQUIRE((steps == std::vector<u64>{250000ULL, 500000ULL}));
        TITAN_REQUIRE(ckpt_all.is_empty());
    }

    // 3. Exclusive flock on .fibtitan.lock rejects concurrent acquisition immediately
    {
        CheckpointDirLock lock1(ckpt_all.path);
        bool locked_out = false;
        try {
            CheckpointDirLock lock2(ckpt_all.path);
        } catch (const CheckpointLockError&) {
            locked_out = true;
        }
        TITAN_REQUIRE(locked_out);
    }
    purge_checkpoint_dir(ckpt_all.path);
    TITAN_REQUIRE(ckpt_all.is_empty());
    TITAN_REQUIRE(spill_dir.is_empty());
}

void test_checkpoint_resume_rejects_corrupt_and_symlink() {
    using namespace titan::common;

    ScopedTempDir base_dir("fibtitan_t2_7_mut_base");
    ScopedTempDir spill_dir("fibtitan_t2_7_mut_sp");
    ThreadPool pool(4);

    // Produce a valid checkpoint at F(1M), m=500,000
    TitanEvalOptions opts;
    opts.regime = "R3";
    opts.leaf_limbs = 64ULL;
    opts.spill_dir = spill_dir.path;
    opts.checkpoint_dir = base_dir.path;
    opts.checkpoint_policy = "half";
    opts.keep_checkpoints = true;
    opts.ooc_punch_granularity_bytes = 4096ULL;
    opts.ooc_stream_window_limbs = 128U;
    opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
    const auto primes = make_test_16_primes();
    execute_dag_session(
        {1000000ULL}, nullptr, opts, pool,
        [&](const TitanCommittedItem&) { return primes; },
        [](int, const std::vector<u64>&) {});

    auto clone_ckpt = [&](const std::string& dst) {
        std::filesystem::copy_file(base_dir.path + "/state_a.fibc", dst + "/state_a.fibc");
        std::filesystem::copy_file(base_dir.path + "/state_b.fibc", dst + "/state_b.fibc");
        std::filesystem::copy_file(base_dir.path + "/checkpoint.json", dst + "/checkpoint.json");
    };

    auto expect_verify_reject = [&](const std::string& dir_path, u64 target_n) {
        SlabBigInt sa;
        SlabBigInt sb;
        CheckpointManifest m;
        bool threw = false;
        try {
            load_and_verify_checkpoint(dir_path, target_n, sa, sb, m, nullptr, nullptr, 128U);
        } catch (const CheckpointVerifyError&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    };

    // (a) 1-bit flip in state_a.fibc
    {
        ScopedTempDir d("fibtitan_t2_7_mut_a");
        clone_ckpt(d.path);
        std::fstream f(d.path + "/state_a.fibc", std::ios::in | std::ios::out | std::ios::binary);
        f.seekg(32);
        char b = 0;
        f.get(b);
        b ^= 1;
        f.seekp(32);
        f.put(b);
        f.close();
        expect_verify_reject(d.path, 1000000ULL);
    }

    // (b) Tampered manifest_sha256
    {
        ScopedTempDir d("fibtitan_t2_7_mut_b");
        clone_ckpt(d.path);
        std::ifstream ifs(d.path + "/checkpoint.json");
        std::string txt((std::istreambuf_iterator<char>(ifs)), std::istreambuf_iterator<char>());
        ifs.close();
        const size_t pos = txt.find("\"manifest_sha256\": \"");
        TITAN_REQUIRE(pos != std::string::npos);
        txt[pos + 20] = (txt[pos + 20] == 'a') ? 'b' : 'a';
        std::ofstream ofs(d.path + "/checkpoint.json", std::ios::trunc);
        ofs << txt;
        ofs.close();
        expect_verify_reject(d.path, 1000000ULL);
    }

    // (c) Wrong target_n (1,000,001)
    expect_verify_reject(base_dir.path, 1000001ULL);

    // (d) state_a.fibc replaced by symlink (O_NOFOLLOW)
    {
        ScopedTempDir d("fibtitan_t2_7_mut_d");
        clone_ckpt(d.path);
        std::filesystem::remove(d.path + "/state_a.fibc");
        std::filesystem::create_symlink(base_dir.path + "/state_a.fibc", d.path + "/state_a.fibc");
        expect_verify_reject(d.path, 1000000ULL);
    }

    // (e) Tampered state_a_mod_m1 (re-signed manifest_sha256 to isolate witness check)
    {
        ScopedTempDir d("fibtitan_t2_7_mut_e");
        clone_ckpt(d.path);
        CheckpointManifest m = parse_checkpoint_json_file(d.path + "/checkpoint.json");
        m.state_a_mod_m1 ^= 1ULL;
        m.manifest_sha256 = compute_checkpoint_manifest_sha256(m);
        std::ofstream ofs(d.path + "/checkpoint.json", std::ios::trunc);
        ofs << serialize_checkpoint_json(m);
        ofs.close();
        expect_verify_reject(d.path, 1000000ULL);
    }

    // (f) Partial Ed25519 pair (pubkey without sig, and sig without pubkey)
    {
        ScopedTempDir d("fibtitan_t2_7_mut_f");
        clone_ckpt(d.path);
        CheckpointManifest m = parse_checkpoint_json_file(d.path + "/checkpoint.json");
        m.ed25519_pubkey = std::string(64, 'a');
        m.ed25519_sig.clear();
        std::ofstream ofs(d.path + "/checkpoint.json", std::ios::trunc);
        ofs << serialize_checkpoint_json(m);
        ofs.close();
        expect_verify_reject(d.path, 1000000ULL);

        m.ed25519_pubkey.clear();
        m.ed25519_sig = std::string(128, 'b');
        std::ofstream ofs2(d.path + "/checkpoint.json", std::ios::trunc);
        ofs2 << serialize_checkpoint_json(m);
        ofs2.close();
        expect_verify_reject(d.path, 1000000ULL);
    }

    // (g) Unsafe path rejected (EF-11: /mnt/g/ckpt, G:\ckpt)
    TITAN_REQUIRE(is_unsafe_spill_or_ckpt_path("/mnt/g/ckpt"));
    TITAN_REQUIRE(is_unsafe_spill_or_ckpt_path("G:\\ckpt"));
    TITAN_REQUIRE(!is_unsafe_spill_or_ckpt_path("/tmp/ckpt"));
}

void test_r3_ooc_f1m_all_compact_modes_bin_and_ipc() {
    using namespace titan::common;

    ScopedTempDir spill_dir("fibtitan_t2_8_spill");
    ScopedTempDir out_dir("fibtitan_t2_8_out");
    const auto primes = make_test_16_primes();
    auto cpu_factory = [](const TitanEvalOptions&, ThreadPool& pool) {
        return make_cpu_leaf_mul_hook(pool);
    };

    // Test F(1M) and F(1M+1) (both even and odd Lucas final step!) via run_worker_stdio_v4
    // in R3 with leaf_limbs=64 across compact modes off, sb2, sb3, auto in sci and bin formats
    const std::vector<std::string> modes = {"off", "sb2", "sb3", "auto"};
    for (const std::string& mode : modes) {
        const bool is_bin = (mode == "off" || mode == "sb2");
        const std::string bin_tmp = out_dir.path + "/f1m_" + mode + ".fibc.tmp";
        std::remove(bin_tmp.c_str());

        std::ostringstream init;
        init << "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000000],"
             << "\"regime\":\"R3\",\"leaf_limbs\":64,\"compact_mode\":\"" << mode << "\","
             << "\"spill_dir\":\"" << spill_dir.path << "\",\"punch_hole\":true,"
             << "\"format\":\"" << (is_bin ? "bin" : "sci") << "\",\"sci_precision\":7";
        if (is_bin) {
            init << ",\"output_tmp_path\":\"" << bin_tmp << "\",\"merkle_chunk_bytes\":1048576";
        }
        init << "}\n" << build_challenge_line(0, primes);

        std::istringstream in(init.str());
        std::ostringstream out;
        std::ostringstream err_log;
        const int rc = run_worker_stdio_v4(in, out, err_log, "cpu", cpu_factory);
        TITAN_REQUIRE(rc == 0);
        const std::string stdout_s = out.str();
        TITAN_REQUIRE(
            stdout_s.find("465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab") !=
            std::string::npos);
        TITAN_REQUIRE(stdout_s.find("\"type\":\"DONE\"") != std::string::npos);
        TITAN_REQUIRE(spill_dir.is_empty());

        if (is_bin) {
            // Verify written .fibc.tmp hashes identically to F(1M) canonical SHA-256
            std::ifstream f(bin_tmp, std::ios::binary);
            TITAN_REQUIRE(f.good());
            std::vector<uint8_t> bytes((std::istreambuf_iterator<char>(f)),
                                       std::istreambuf_iterator<char>());
            f.close();
            TITAN_REQUIRE(bytes.size() == 24ULL + 10848ULL * 8ULL);
            Sha256 h;
            h.update(bytes.data(), bytes.size());
            TITAN_REQUIRE(Sha256::to_hex(h.finalize()) ==
                          "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
            std::remove(bin_tmp.c_str());
        }
    }

    // Odd target F(100001) in R3 (leaf_limbs=64, sb2) matches RAM reference bit-for-bit
    {
        ThreadPool pool(4);
        TitanEvalOptions ram_opts;
        ram_opts.leaf_limbs = 1ULL << 20U;
        ram_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
        TitanSessionState ram_st;
        const auto ref_item = compute_target_pre_challenge(100001ULL, 0, ram_opts, pool, ram_st);

        TitanEvalOptions ooc_opts;
        ooc_opts.regime = "R3";
        ooc_opts.leaf_limbs = 64ULL;
        ooc_opts.compact_mode = "sb2";
        ooc_opts.spill_dir = spill_dir.path;
        ooc_opts.ooc_punch_granularity_bytes = 4096ULL;
        ooc_opts.ooc_stream_window_limbs = 128U;
        ooc_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

        TitanCommittedItem ooc_item;
        execute_dag_session(
            {100001ULL}, nullptr, ooc_opts, pool,
            [&](const TitanCommittedItem& item) {
                ooc_item = item;
                return primes;
            },
            [](int, const std::vector<u64>&) {});
        TITAN_REQUIRE(ooc_item.fibc_sha256 == ref_item.fibc_sha256);
        TITAN_REQUIRE(ooc_item.boundary_sha256 == ref_item.boundary_sha256);
        TITAN_REQUIRE(ooc_item.sci == ref_item.sci);
        TITAN_REQUIRE(ooc_item.parent_cassini_ok && ooc_item.step_mod_ok);
        TITAN_REQUIRE(spill_dir.is_empty());
    }
}

void test_parallel_fastmod_merkle_and_toom_perf_parity() {
    using namespace titan::common;

    ThreadPool pool(8);
    const auto primes = make_test_16_primes();

    // 1. Parallel FastMod63 multi-prime reduction on > 65536 limbs (incl. M1, M2, 16 primes, 0xFFFF...)
    {
        std::vector<u64> big = make_det_limbs(150000U, 0xdeadbeefULL);
        for (size_t i = 50000U; i < 90000U; ++i) {
            big[i] = 0xffffffffffffffffULL;
        }
        std::vector<u64> all_primes = primes;
        all_primes.push_back(STEP_WITNESS_PRIME_M1);
        all_primes.push_back(STEP_WITNESS_PRIME_M2);

        const auto par_res = detail::mod_limbs_multi_fast(big.data(), big.size(), all_primes, &pool);
        const auto ser_res = detail::mod_limbs_multi_fast(big.data(), big.size(), all_primes, nullptr);
        TITAN_REQUIRE(par_res == ser_res);

        // Verify against textbook u128 LSW reduction for 3 primes (M1, M2, primes[0])
        for (size_t j : {size_t{0}, all_primes.size() - 2U, all_primes.size() - 1U}) {
            const u64 p = all_primes[j];
            const u128 p128 = static_cast<u128>(p);
            const u64 pow64 = static_cast<u64>((static_cast<u128>(1) << 64U) % p128);
            u64 base = 1ULL;
            u64 acc = 0ULL;
            for (u64 w : big) {
                acc = static_cast<u64>(
                    (static_cast<u128>(acc) + static_cast<u128>(w % p) * static_cast<u128>(base)) %
                    p128);
                base = static_cast<u64>((static_cast<u128>(base) * static_cast<u128>(pow64)) % p128);
            }
            TITAN_REQUIRE(par_res[j] == acc);
        }
    }

    // 2. Parallel Merkle root + overlapped SHA-NI commit parity vs sequential MerkleTreeBuilder
    {
        const size_t n_limbs = 320000U;  // 2.56 MiB => 3 chunks at 1 MiB
        const std::vector<u64> limbs = make_det_limbs(n_limbs, 0xcafe0001ULL);
        uint8_t hdr[24]{};
        hdr[0] = 'F';
        hdr[1] = 'I';
        hdr[2] = 'B';
        hdr[3] = 'C';
        ckpt_detail::put_u32_le(hdr + 4, 1U);
        ckpt_detail::put_u64_le(hdr + 8, 999999ULL);
        ckpt_detail::put_u64_le(hdr + 16, detail::bitlen_of(limbs));

        const auto par_root = detail::compute_merkle_root_parallel(
            hdr, limbs.data(), limbs.size(), MIN_MERKLE_CHUNK_BYTES, pool);

        MerkleTreeBuilder seq(MIN_MERKLE_CHUNK_BYTES);
        seq.update(hdr, 24U);
        seq.update(reinterpret_cast<const uint8_t*>(limbs.data()), limbs.size() * sizeof(u64));
        TITAN_REQUIRE(par_root == seq.finalize());

        // Also test commit_limbs_single_pass parallel path vs serial path (pool=nullptr)
        TitanEvalOptions opts;
        opts.format = "sci";
        opts.sci_precision = 7;
        opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;
        const auto item_par =
            detail::commit_limbs_single_pass(1000000ULL, 0, true, limbs, opts, nullptr, nullptr, &pool);
        const auto item_ser =
            detail::commit_limbs_single_pass(1000000ULL, 0, true, limbs, opts, nullptr, nullptr, nullptr);
        TITAN_REQUIRE(item_par.fibc_sha256 == item_ser.fibc_sha256);
        TITAN_REQUIRE(item_par.merkle_root_sha256 == item_ser.merkle_root_sha256);
        TITAN_REQUIRE(item_par.boundary_sha256 == item_ser.boundary_sha256);
        TITAN_REQUIRE(item_par.step_mod_ok == item_ser.step_mod_ok);
    }

    // 3. Parallel 2-pass add_big_par, linear_comb_nonneg_par, and mul_ram_toom on >= 70000 limbs
    {
        std::vector<u64> a = make_det_limbs(70000U, 0x1111ULL);
        std::vector<u64> b = make_det_limbs(70000U, 0x2222ULL);
        // Inject cross-block carry propagation chain
        for (size_t i = 20000U; i < 45000U; ++i) {
            a[i] = 0xffffffffffffffffULL;
            b[i] = 0ULL;
        }
        b[20000U] = 1ULL;

        TITAN_REQUIRE(detail::add_big_par(a, b, pool) == detail::add_big(a, b));

        // linear_comb_nonneg_par: 2*x - y (with x > y)
        std::vector<u64> x = make_det_limbs(70000U, 0x3333ULL);
        x.back() |= (1ULL << 62U);
        std::vector<u64> y = make_det_limbs(69999U, 0x4444ULL);
        const auto lc_got = detail::linear_comb_nonneg_par(x, 2LL, y, -1LL, 0LL, pool);
        const auto lc_ref = detail::sub_big(detail::shl1_big(x), y);
        TITAN_REQUIRE(lc_got == lc_ref);

        // Parallel mul_ram_toom (Toom-3 with leaf_limbs = 30000 on 70000-limb operands -> B=23334 <= leaf)
        // Plus negative eval point test (b_high > b_low to trigger parallel 2-pass negation!)
        std::vector<u64> m1 = make_det_limbs(70002U, 0x5555ULL);
        std::vector<u64> m2 = make_det_limbs(70002U, 0x6666ULL);
        // Force slice 1 > slice 0 + slice 2 so A(-1) = a0 - a1 + a2 < 0
        for (size_t i = 0; i < 23334U; ++i) {
            m1[i] = 1ULL;
            m1[23334U + i] = 0xffffffffffffffffULL;
            m1[46668U + i] = 1ULL;
        }
        TitanEvalOptions toom_opts;
        toom_opts.leaf_limbs = 30000ULL;
        toom_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
        const auto got_toom3 = detail::mul_ram_toom(m1, m2, false, toom_opts, pool);
        std::vector<u64> ref_prod(m1.size() + m2.size(), 0ULL);
        mul_15smooth_64(m1.data(), m1.size(), m2.data(), m2.size(), ref_prod.data(), ref_prod.size(),
                        false, pool);
        detail::normalize(ref_prod);
        TITAN_REQUIRE(got_toom3 == ref_prod);

        // Exercise parallel 2-pass eval_ram_toom_point_par (B >= 65536) including negative negation!
        std::vector<u64> big3(210000U, 1ULL);
        for (size_t i = 70000U; i < 140000U; ++i) {
            big3[i] = 0xffffffffffffffffULL;
        }
        std::unique_ptr<u64[]> dst_par(new u64[70001U]);
        std::unique_ptr<u64[]> dst_ser(new u64[70001U]);
        size_t len_par = 0, len_ser = 0;
        int sign_par = 0, sign_ser = 0;
        ThreadPool pool1(1);
        detail::eval_ram_toom_point_par(big3.data(), big3.size(), 3, 70000U, ToomPoint{-1, 1},
                                        dst_par.get(), len_par, sign_par, pool);
        detail::eval_ram_toom_point_par(big3.data(), big3.size(), 3, 70000U, ToomPoint{-1, 1},
                                        dst_ser.get(), len_ser, sign_ser, pool1);
        TITAN_REQUIRE(sign_par == -1 && sign_ser == -1);
        TITAN_REQUIRE(len_par == len_ser);
        TITAN_REQUIRE(std::memcmp(dst_par.get(), dst_ser.get(), len_par * sizeof(u64)) == 0);

        // Parallel mul_ram_toom_huge on Toom-4 (ratio = 4, exercising div_exact_odd_mag_par<45> & >= 65536 limbs)
        {
            std::vector<u64> t4a = make_det_limbs(40004U, 0x7777ULL);
            std::vector<u64> t4b = make_det_limbs(40004U, 0x8888ULL);
            TitanEvalOptions t4_opts;
            t4_opts.leaf_limbs = 12000ULL;
            t4_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
            const auto got_t4 =
                detail::mul_ram_toom_huge(t4a.data(), t4a.size(), t4b.data(), t4b.size(), false,
                                          t4_opts, pool)
                    .to_vector();
            std::vector<u64> ref_t4(t4a.size() + t4b.size(), 0ULL);
            mul_15smooth_64(t4a.data(), t4a.size(), t4b.data(), t4b.size(), ref_t4.data(),
                            ref_t4.size(), false, pool);
            detail::normalize(ref_t4);
            TITAN_REQUIRE(got_t4 == ref_t4);
        }
    }

    // 4. HugeU64Vec THP (>= 262144 limbs) + parallel alloc_zero_par + prefault + move + TitanSessionState fast path
    {
        const size_t n_thp = HugeU64Vec::THP_THRESHOLD_LIMBS + 1024U;
        HugeU64Vec z = HugeU64Vec::alloc_zero_par(n_thp, pool);
        TITAN_REQUIRE(z.size() == n_thp && !z.empty());
        TITAN_REQUIRE(z[0] == 0ULL && z[n_thp - 1U] == 0ULL);
        z.prefault_thp_par(pool);

        // Move constructor & move assignment + push_back_carry (both in-cap and grow)
        HugeU64Vec moved_ctor(std::move(z));
        TITAN_REQUIRE(z.empty() && moved_ctor.size() == n_thp);
        HugeU64Vec moved_assign;
        moved_assign = std::move(moved_ctor);
        TITAN_REQUIRE(moved_ctor.empty() && moved_assign.size() == n_thp);

        const std::vector<u64> src_thp = make_det_limbs(n_thp, 0x99887766ULL);
        HugeU64Vec hv = HugeU64Vec::from_vector(src_thp);
        hv.push_back_carry(0x1234ULL);  // triggers grow
        TITAN_REQUIRE(hv.size() == n_thp + 1U && hv.back() == 0x1234ULL);
        hv[n_thp] = 0ULL;
        hv.normalize();
        TITAN_REQUIRE(hv.size() == n_thp);
        hv.push_back_carry(0ULL);  // fits in existing capacity
        hv.normalize();
        TITAN_REQUIRE(hv.size() == n_thp);

        const auto expected_res =
            detail::mod_limbs_multi_fast(hv.data(), hv.size(), primes, &pool);
        TitanSessionState fast_st;
        fast_st.set_committed_fast_limbs(std::move(hv));
        TITAN_REQUIRE(fast_st.has_committed() && fast_st.has_fast_limbs());
        TITAN_REQUIRE(fast_st.live_ram_bytes() == n_thp * sizeof(u64));
        const auto got_res = evaluate_challenge_residues_and_release(primes, fast_st, &pool);
        TITAN_REQUIRE(got_res == expected_res);
        TITAN_REQUIRE(!fast_st.has_committed() && !fast_st.has_fast_limbs());
        TITAN_REQUIRE(fast_st.live_ram_bytes() == 0U);
    }

    // 5. Parallel 24T 2-pass div_exact_odd_mag_par<3> and <45> (incl. non-multiple-of-3 len + fault rejection)
    {
        auto check_par_div = [&]<u64 D, u64 D_inv>(size_t q_len, u64 seed) {
            std::vector<u64> q_ref = make_det_limbs(q_len, seed);
            std::vector<u64> prod_vec = detail::mul_u64_big(q_ref, D);
            HugeU64Vec hv = HugeU64Vec::from_vector(prod_vec);
            detail::div_exact_odd_mag_par<D, D_inv>(hv, pool);
            TITAN_REQUIRE(hv.to_vector() == q_ref);

            // Corrupt 1 bit => must throw non-zero residue / borrow error
            HugeU64Vec bad = HugeU64Vec::from_vector(prod_vec);
            bad[q_len / 2U] ^= 1ULL;
            bool threw = false;
            try {
                detail::div_exact_odd_mag_par<D, D_inv>(bad, pool);
            } catch (const std::runtime_error&) {
                threw = true;
            }
            TITAN_REQUIRE(threw);
        };
        check_par_div.template operator()<3ULL, INV_3_MOD_2_64>(100001U, 0xaa01ULL);
        check_par_div.template operator()<3ULL, INV_3_MOD_2_64>(100000U, 0xaa02ULL);
        check_par_div.template operator()<45ULL, INV_45_MOD_2_64>(100001U, 0xbb01ULL);
        check_par_div.template operator()<45ULL, INV_45_MOD_2_64>(100000U, 0xbb02ULL);
        check_par_div.template operator()<45ULL, INV_45_MOD_2_64>(99999U, 0xbb03ULL);
    }

    // 6. Verify R3 100%_RAM routing (F(100B)-style large leaf_limbs + spill_dir -> 0 disk spill)
    {
        ScopedTempDir sp("fibtitan_t2_8_ramroute");
        TitanEvalOptions opts;
        opts.regime = "R3";
        opts.leaf_limbs = 3ULL << 26U;
        opts.ram_budget_bytes = 45ULL << 30U;
        opts.spill_dir = sp.path;
        opts.format = "sci";
        opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
        u64 peak_disk = 999ULL;
        TitanCommittedItem item;
        execute_dag_session(
            {1000000ULL}, nullptr, opts, pool,
            [&](const TitanCommittedItem& it) {
                item = it;
                return primes;
            },
            [](int, const std::vector<u64>&) {}, &peak_disk);
        TITAN_REQUIRE(item.fibc_sha256 ==
                      "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab");
        TITAN_REQUIRE(peak_disk == 0ULL);
        TITAN_REQUIRE(sp.is_empty());
    }

    // 7. Phase 3 F(500B) OOC fast-path parity: zero-copy O_DIRECT SlabBigInt, fused Takahashi V3 OOC,
    //    RAM-cached single-pass disk acc Toom [4,4] (24T finalize + div<45>), StreamingParallelMerkle,
    //    and overlapped OOC final_lucas + 24T OOC challenge on F(7M) (>= 65536 limbs).
    {
        ScopedTempDir sp("fibtitan_ooc_fast500b");
        SlabDiskTracker tracker;
        SlabIoConfig io;
        io.spill_dir = sp.path;
        io.punch_hole = true;

        // 7a. Zero-copy 2 MiB-aligned O_DIRECT switch_to_disk + load_to_huge + takahashi_v3_fused_ooc
        {
            const size_t n = 262144U;  // Exact 2 MiB THP + 4096B aligned zero-copy O_DIRECT path
            std::vector<u64> av = make_det_limbs(n, 0x1001ULL);
            std::vector<u64> bv = make_det_limbs(n, 0x2002ULL);
            // Guarantee 2*b - 3*a - 2 >= 0 by making b top limb large and a top limb smaller
            av[n - 1U] = 0x1000000000000000ULL;
            bv[n - 1U] = 0x4000000000000000ULL;

            SlabBigInt sa, sb, f2m_disk, f2m1_disk;
            sa.set_fast_ram(HugeU64Vec::from_vector(av));
            sb.set_fast_ram(HugeU64Vec::from_vector(bv));
            sa.switch_to_disk(io, &tracker);
            sb.switch_to_disk(io, &tracker);
            HugeU64Vec reload;
            sa.load_to_huge(reload);
            TITAN_REQUIRE(reload.to_vector() == av);

            f2m_disk.init_disk(io, &tracker, 0);
            f2m1_disk.init_disk(io, &tracker, 0);
            takahashi_v3_fused_ooc(sa, sb, f2m_disk, f2m1_disk, -2LL, true, 131072U, &pool);

            const auto ref_f2m1 = detail::add_big_par(bv, av, pool);
            const auto ref_f2m = detail::linear_comb_nonneg_par(bv, 2LL, av, -3LL, -2LL, pool);
            std::vector<u64> got_f2m1, got_f2m;
            f2m1_disk.load_to_ram(got_f2m1);
            f2m_disk.load_to_ram(got_f2m);
            TITAN_REQUIRE(got_f2m1 == ref_f2m1);
            TITAN_REQUIRE(got_f2m == ref_f2m);

            // Also exercise SlabBigInt resize_zero, init_ram_zero_par(nullptr), take_fast_ram(ram_), load_to_huge(ram)
            SlabBigInt s_ram;
            s_ram.init_ram_zero_par(64U, nullptr);
            s_ram.set_logical_limbs(128U);
            s_ram.set_logical_limbs(32U);
            s_ram.write_window(0ULL, av.data(), 16U);
            HugeU64Vec h_ram;
            s_ram.load_to_huge(h_ram);
            TITAN_REQUIRE(h_ram.size() == 32U && h_ram[0] == av[0]);
            SlabBigInt s_vec(std::vector<u64>{11ULL, 22ULL});
            HugeU64Vec taken_vec = s_vec.take_fast_ram();
            TITAN_REQUIRE(taken_vec.size() == 2U && taken_vec[1] == 22ULL);

            // Also verify linear_comb_inplace_huge on both small (< 65536) and large (>= 70000) limbs
            HugeU64Vec bx = HugeU64Vec::from_vector(bv);
            detail::linear_comb_inplace_huge(bx, 2LL, av.data(), av.size(), -3LL, -2LL, pool);
            TITAN_REQUIRE(bx.to_vector() == ref_f2m);
            HugeU64Vec sx = HugeU64Vec::from_vector(std::vector<u64>{100ULL});
            std::vector<u64> sy = {20ULL};
            detail::linear_comb_inplace_huge(sx, 2LL, sy.data(), sy.size(), -3LL, 2LL, pool);
            TITAN_REQUIRE(sx.size() == 1U && sx[0] == 142ULL);
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);

        // 7b. RAM-cached single-pass disk acc Toom [4, 4] & [3] on >= 70000-limb windows (mirrors F(500B)
        //     outer disk acc + 24T parallel eval/negate/accum/finalize_acc_fused + div<3> & div<45>)!
        {
            // Toom-3 on 210,000-limb disk operands (B = 70,000 >= 65536!) with disk acc (ram_cache=0
            // for outer acc while ea/eb fit in RAM) -> exercises ALL 24T parallel branches in toom_ooc.hpp!
            const size_t n3 = 210000U;
            std::vector<u64> av3 = make_det_limbs(n3, 0x3101ULL);
            std::vector<u64> bv3 = make_det_limbs(n3, 0x4102ULL);
            // Force slice 1 > slice 0 + slice 2 so A(-1) < 0 -> triggers 24T parallel negate_twos_comp_buf_par!
            for (size_t i = 0; i < 70000U; ++i) {
                av3[i] = 1ULL;
                av3[70000U + i] = 0xffffffffffffffffULL;
                av3[140000U + i] = 1ULL;
            }
            SlabBigInt sa3, sb3, out3_disk;
            sa3.set_fast_ram(HugeU64Vec::from_vector(av3));
            sb3.set_fast_ram(HugeU64Vec::from_vector(bv3));
            sa3.switch_to_disk(io, &tracker);
            sb3.switch_to_disk(io, &tracker);
            out3_disk.init_disk(io, &tracker, 0);

            OocContext ctx3;
            ctx3.io = io;
            ctx3.tracker = &tracker;
            ctx3.leaf_limbs = 80000ULL;
            ctx3.leaf_hook = make_cpu_leaf_mul_hook(pool);
            ctx3.ram_cache_bytes = 2500ULL * 1024ULL;  // outer acc (~3.36 MiB) on disk, ea/eb (~1.12 MiB) in RAM!
            ctx3.stream_window_limbs = 131072U;        // >= 65536 => parallel 24T eval/accum/finalize!
            ctx3.pool = &pool;

            mul_ooc_toom(sa3, sb3, out3_disk, {3}, 0U, false, ctx3, nullptr);
            std::vector<u64> got3;
            out3_disk.load_to_ram(got3);
            std::vector<u64> ref3(av3.size() + bv3.size(), 0ULL);
            mul_15smooth_64(av3.data(), av3.size(), bv3.data(), bv3.size(), ref3.data(),
                            ref3.size(), false, pool);
            detail::normalize(ref3);
            TITAN_REQUIRE(got3 == ref3);

            // Also run Toom-3 all-in-RAM on 210,000 limbs -> covers 24T parallel RAM eval_toom_point_view + copy!
            SlabBigInt sa3_ram, sb3_ram, out3_ram;
            sa3_ram.set_fast_ram(HugeU64Vec::from_vector(av3));
            sb3_ram.set_fast_ram(HugeU64Vec::from_vector(bv3));
            mul_ooc_toom(sa3_ram, sb3_ram, out3_ram, {3}, 0U, false, ctx3, nullptr);
            std::vector<u64> got3_ram;
            out3_ram.load_to_ram(got3_ram);
            TITAN_REQUIRE(got3_ram == ref3);

            // Also test 2-level Toom [4, 4] on disk acc with sub_fits_ram == true (exact F(500B) topology!)
            const size_t n4 = 270000U;  // B1=67500 >= 65536! outer acc = 540001 limbs (~4.32 MiB) > 3.5 MiB cache,
                                        // while ea+eb (1.08 MiB) + sub_acc (1.08 MiB) fit in RAM (24T in-place div<45>)!
            const std::vector<u64> av4 = make_det_limbs(n4, 0x3003ULL);
            const std::vector<u64> bv4 = make_det_limbs(n4, 0x4004ULL);
            SlabBigInt sa4, sb4, out4_disk;
            sa4.set_fast_ram(HugeU64Vec::from_vector(av4));
            sb4.set_fast_ram(HugeU64Vec::from_vector(bv4));
            sa4.switch_to_disk(io, &tracker);
            sb4.switch_to_disk(io, &tracker);
            out4_disk.init_disk(io, &tracker, 0);

            OocContext ctx4;
            ctx4.io = io;
            ctx4.tracker = &tracker;
            ctx4.leaf_limbs = 20000ULL;
            ctx4.leaf_hook = make_cpu_leaf_mul_hook(pool);
            ctx4.ram_cache_bytes = 3500ULL * 1024ULL;
            ctx4.stream_window_limbs = 131072U;
            ctx4.pool = &pool;

            mul_ooc_toom(sa4, sb4, out4_disk, {4, 4}, 0U, false, ctx4, nullptr);
            std::vector<u64> got4;
            out4_disk.load_to_ram(got4);
            std::vector<u64> ref4(av4.size() + bv4.size(), 0ULL);
            mul_15smooth_64(av4.data(), av4.size(), bv4.data(), bv4.size(), ref4.data(),
                            ref4.size(), false, pool);
            detail::normalize(ref4);
            TITAN_REQUIRE(got4 == ref4);

            // 7b-bis: Verify FULL_RAM(L>=1) policy (#123): when acc_bytes <= ram_cache_bytes BUT
            // acc_bytes + inner_ram > ram_cache_bytes (F(500B)/F(1T) starvation scenario), outer acc
            // MUST spill to disk (exactly 1 temp slab) so L=1 stays 100% in RAM (0 inner disk slabs)!
            {
                ScopedTempDir sp_pol("fibtitan_ooc_fullram_pol");
                SlabIoConfig io_pol = io;
                io_pol.spill_dir = sp_pol.path;
                const size_t ns = 4096U;  // B=1024, acc=65544 B, inner_ram([4,4])=41184 B, sum=106728 B
                const std::vector<u64> as = make_det_limbs(ns, 0x5101ULL);
                const std::vector<u64> bs = make_det_limbs(ns, 0x6102ULL);
                SlabDiskTracker t_pol;
                SlabBigInt sas, sbs, outs;
                sas.set_fast_ram(HugeU64Vec::from_vector(as));
                sbs.set_fast_ram(HugeU64Vec::from_vector(bs));
                sas.switch_to_disk(io_pol, &t_pol);
                sbs.switch_to_disk(io_pol, &t_pol);
                outs.init_disk(io_pol, &t_pol, 0);

                OocContext ctx_pol;
                ctx_pol.io = io_pol;
                ctx_pol.tracker = &t_pol;
                ctx_pol.leaf_limbs = 300ULL;
                ctx_pol.leaf_hook = make_cpu_leaf_mul_hook(pool);
                ctx_pol.ram_cache_bytes = 80000ULL;  // > 65544 B (acc), < 106728 B (acc + inner)!
                ctx_pol.stream_window_limbs = 1024U;
                ctx_pol.pool = &pool;

                const u64 slabs_before = t_pol.next_slab_id();
                mul_ooc_toom(sas, sbs, outs, {4, 4}, 0U, false, ctx_pol, nullptr);
                const u64 slabs_after = t_pol.next_slab_id();
                // Exactly 1 temp slab allocated (outer acc on disk), 0 inner slabs (L=1 100% RAM)!
                TITAN_REQUIRE(slabs_after - slabs_before == 1ULL + 1ULL);

                std::vector<u64> got_s;
                outs.load_to_ram(got_s);
                std::vector<u64> ref_s(as.size() + bs.size(), 0ULL);
                mul_15smooth_64(as.data(), as.size(), bs.data(), bs.size(), ref_s.data(),
                                ref_s.size(), false, pool);
                detail::normalize(ref_s);
                TITAN_REQUIRE(got_s == ref_s);
            }
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);

        // 7c. StreamingParallelMerkle parity vs MerkleTreeBuilder across >= 3 x 1 MiB chunks
        {
            const size_t total = 3U * MIN_MERKLE_CHUNK_BYTES + 12345U;
            std::vector<uint8_t> payload(total);
            for (size_t i = 0; i < total; ++i) {
                payload[i] = static_cast<uint8_t>((i * 131U + 7U) & 0xffU);
            }
            detail::StreamingParallelMerkle spm(MIN_MERKLE_CHUNK_BYTES);
            MerkleTreeBuilder seq(MIN_MERKLE_CHUNK_BYTES);
            // Feed a 24-byte header then one big multi-chunk buffer (> 2 full chunks => parallel_for!)
            spm.update(payload.data(), 24U, &pool);
            seq.update(payload.data(), 24U);
            spm.update(payload.data() + 24U, total - 24U, &pool);
            seq.update(payload.data() + 24U, total - 24U);
            TITAN_REQUIRE(spm.finalize() == seq.finalize());
        }

        // 7d. End-to-end R3 OOC F(13,000,000) (141,019 limbs, k=6.5M => n_lk=70,510 >= 65536 limbs!)
        //     exercises RAM fast doubling, 24T parallel fused Lucas prep + Cassini M1, overlapped
        //     final_lucas (SHA-NI + StreamingParallelMerkle + M1/M2 + slab), and 24T OOC challenge!
        {
            ScopedTempDir ckpt("fibtitan_ooc_fast13m_ckpt");
            const u64 target = 13000000ULL;
            TitanEvalOptions ram_opts;
            ram_opts.regime = "R2";
            ram_opts.leaf_limbs = 1ULL << 20U;
            ram_opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;
            ram_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
            TitanCommittedItem ref_item;
            std::vector<u64> ref_res;
            execute_dag_session(
                {target}, nullptr, ram_opts, pool,
                [&](const TitanCommittedItem& it) {
                    ref_item = it;
                    return primes;
                },
                [&](int, const std::vector<u64>& r) { ref_res = r; });

            TitanEvalOptions ooc_opts;
            ooc_opts.regime = "R3";
            ooc_opts.leaf_limbs = 16384ULL;  // > 4096 => exercises can_ram_fast_step + OOC final_lucas!
            ooc_opts.ram_budget_bytes = 45ULL << 30U;
            ooc_opts.spill_dir = sp.path;
            ooc_opts.checkpoint_dir = ckpt.path;
            ooc_opts.checkpoint_policy = "half";
            ooc_opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;
            ooc_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

            TitanCommittedItem ooc_item;
            std::vector<u64> ooc_res;
            execute_dag_session(
                {target}, nullptr, ooc_opts, pool,
                [&](const TitanCommittedItem& it) {
                    ooc_item = it;
                    return primes;
                },
                [&](int, const std::vector<u64>& r) { ooc_res = r; });

            TITAN_REQUIRE(ooc_item.fibc_sha256 == ref_item.fibc_sha256);
            TITAN_REQUIRE(ooc_item.merkle_root_sha256 == ref_item.merkle_root_sha256);
            TITAN_REQUIRE(ooc_item.boundary_sha256 == ref_item.boundary_sha256);
            TITAN_REQUIRE(ooc_item.sci == ref_item.sci);
            TITAN_REQUIRE(ooc_item.parent_cassini_ok && ooc_item.step_mod_ok);
            TITAN_REQUIRE(ooc_res == ref_res);
            TITAN_REQUIRE(sp.is_empty());
            TITAN_REQUIRE(ckpt.is_empty());
        }
    }
}

void test_p1_parallel_div_and_edge_coverage() {
    using namespace titan::common;
    ThreadPool pool(4);
    const std::vector<u64> primes = {
        9223372036854775783ULL, 9223372036854775643ULL, 9223372036854775549ULL,
        9223372036854775507ULL, 9223372036854775433ULL, 9223372036854775421ULL,
        9223372036854775417ULL, 9223372036854775399ULL, 9223372036854775351ULL,
        9223372036854775337ULL, 9223372036854775291ULL, 9223372036854775279ULL,
        9223372036854775259ULL, 9223372036854775147ULL, 9223372036854775097ULL,
        9223372036854775067ULL,
    };

    auto expect_throws_impl = [](auto&& fn, const char* expr, int line) {
        bool threw = false;
        try {
            fn();
        } catch (const std::exception&) {
            threw = true;
        }
        if (!threw) {
            throw TestFailure(std::string("Expected throw did not happen at line ") +
                              std::to_string(line) + ": " + expr);
        }
    };
#define expect_throws(fn) expect_throws_impl((fn), #fn, __LINE__)

    // 1. Generalized 24T parallel div_exact_odd_chunk_par for Toom-5 (1575) and Toom-6 (7875)
    {
        auto check_div_par = [&]<u64 D, u64 D_inv>(size_t q_len, u64 seed) {
            TITAN_REQUIRE((ooc_detail::div_exact_odd_chunk_par<D, D_inv>(nullptr, 0U, 7ULL, &pool) ==
                           7ULL));
            std::vector<u64> q_ref = make_det_limbs(q_len, seed);
            std::vector<u64> prod_vec = detail::mul_u64_big(q_ref, D);

            std::vector<u64> par_buf = prod_vec;
            const u64 b_par =
                ooc_detail::div_exact_odd_chunk_par<D, D_inv>(par_buf.data(), par_buf.size(), 0ULL, &pool);
            TITAN_REQUIRE(b_par == 0ULL);
            detail::normalize(par_buf);
            TITAN_REQUIRE(par_buf == q_ref);

            // Multi-chunk streaming parity with non-zero incoming borrow across split boundary
            std::vector<u64> seq_buf = prod_vec;
            const size_t split = 70003U;
            const u64 mid_b = ooc_detail::div_exact_odd_chunk_par<D, D_inv>(
                seq_buf.data(), split, 0ULL, &pool);
            const u64 end_b = ooc_detail::div_exact_odd_chunk_par<D, D_inv>(
                seq_buf.data() + split, seq_buf.size() - split, mid_b, &pool);
            TITAN_REQUIRE(end_b == 0ULL);
            detail::normalize(seq_buf);
            TITAN_REQUIRE(seq_buf == q_ref);

            // Fault injection on corrupted limb triggers boundary borrow mismatch or non-zero final borrow
            std::vector<u64> bad = prod_vec;
            bad[q_len / 2U] ^= 1ULL;
            bool caught_or_nonzero = false;
            try {
                const u64 rem_b = ooc_detail::div_exact_odd_chunk_par<D, D_inv>(
                    bad.data(), bad.size(), 0ULL, &pool);
                caught_or_nonzero = (rem_b != 0ULL);
            } catch (const std::runtime_error&) {
                caught_or_nonzero = true;
            }
            TITAN_REQUIRE(caught_or_nonzero);
        };
        check_div_par.template operator()<1575ULL, INV_MOD64_1575>(140003U, 0xc501ULL);
        check_div_par.template operator()<1575ULL, INV_MOD64_1575>(140010U, 0xc502ULL);
        check_div_par.template operator()<7875ULL, INV_MOD64_7875>(140003U, 0xd601ULL);
        check_div_par.template operator()<7875ULL, INV_MOD64_7875>(140025U, 0xd602ULL);
    }

    // 2. Toom-5 & Toom-6 RAM/OOC finalize + SB direct-leaf + streaming zero flush + OOC primitives edges
    {
        ScopedTempDir sp("fibtitan_p1_toom_edges");
        SlabDiskTracker tracker;
        SlabIoConfig io;
        io.spill_dir = sp.path;
        io.punch_hole = true;

        OocContext ctx;
        ctx.io = io;
        ctx.tracker = &tracker;
        ctx.leaf_limbs = 16384ULL;
        ctx.leaf_hook = make_cpu_leaf_mul_hook(pool);
        ctx.ram_cache_bytes = 64ULL << 20U;
        ctx.stream_window_limbs = 131072U;
        ctx.pool = &pool;

        // Toom-5 and Toom-6 in RAM (>= 65536 acc limbs => parallel div<1575> and div<7875> in finalize_acc_fused)
        for (int k : {5, 6}) {
            const size_t n = 40000U;
            const std::vector<u64> av = make_det_limbs(n, 0x5600ULL + static_cast<u64>(k));
            const std::vector<u64> bv = make_det_limbs(n, 0x6700ULL + static_cast<u64>(k));
            SlabBigInt sa(av), sb(bv), out_ram;
            mul_ooc_toom(sa, sb, out_ram, {k}, 0U, false, ctx, nullptr);
            std::vector<u64> got;
            out_ram.load_to_ram(got);
            std::vector<u64> ref(av.size() + bv.size(), 0ULL);
            mul_15smooth_64(av.data(), av.size(), bv.data(), bv.size(), ref.data(), ref.size(),
                            false, pool);
            detail::normalize(ref);
            TITAN_REQUIRE(got == ref);
        }

        // Direct-leaf mul_ooc_sb_compact (chain.empty()) for SB2 and SB3 + direct-leaf mul_ooc_toom root_sink
        {
            const std::vector<u64> av = make_det_limbs(256U, 0x7701ULL);
            const std::vector<u64> bv = make_det_limbs(256U, 0x7702ULL);
            std::vector<u64> ref(av.size() + bv.size(), 0ULL);
            mul_15smooth_64(av.data(), av.size(), bv.data(), bv.size(), ref.data(), ref.size(),
                            false, pool);
            detail::normalize(ref);

            for (int r : {2, 3}) {
                SlabBigInt sa(av), sb(bv), out_sb;
                OocContext sb_ctx = ctx;
                sb_ctx.leaf_limbs = 1024ULL;
                mul_ooc_sb_compact(sa, sb, out_sb, r, {}, false, false, sb_ctx, nullptr);
                std::vector<u64> got;
                out_sb.load_to_ram(got);
                TITAN_REQUIRE(got == ref);
            }

            // Direct-leaf mul_ooc_toom emitting into root_sink (empty chain) + empty operand paths
            SlabBigInt sa(av), sb(bv), zero_slab, out_dummy;
            std::vector<u64> sink_got;
            FinalStreamSink sink;
            sink.on_limbs = [&](const u64* ptr, size_t cnt) {
                sink_got.insert(sink_got.end(), ptr, ptr + cnt);
            };
            mul_ooc_toom(sa, sb, out_dummy, {}, 0U, false, ctx, &sink);
            TITAN_REQUIRE(sink_got == ref);

            mul_ooc_toom(zero_slab, sb, out_dummy, {3}, 0U, false, ctx, nullptr);
            TITAN_REQUIRE(out_dummy.is_zero());
            mul_ooc_sb_compact(zero_slab, sb, out_dummy, 2, {3}, false, false, ctx, nullptr);
            TITAN_REQUIRE(out_dummy.is_zero());

            // NormalizedStreamEmitter with internal zero limbs triggers flush_zeros
            SlabBigInt emit_slab;
            ooc_detail::NormalizedStreamEmitter emitter(&emit_slab, nullptr, 4U);
            const std::vector<u64> zeros(10U, 0ULL);
            const u64 hi_limb = 42ULL;
            emitter.emit(zeros.data(), zeros.size());
            emitter.emit(&hi_limb, 1U);
            emitter.finish();
            TITAN_REQUIRE(emit_slab.size_limbs() == 11ULL);
            std::vector<u64> emit_got;
            emit_slab.load_to_ram(emit_got);
            TITAN_REQUIRE(emit_got.back() == 42ULL && emit_got[0] == 0ULL);

            // OOC primitive zero / carry / invalid shift guards
            SlabBigInt z1, z2, zout;
            TITAN_REQUIRE(cmp_mag(z1, z2, 64U) == 0);
            add_mag(z1, z2, zout, 64U);
            TITAN_REQUIRE(zout.is_zero());
            sub_mag(z1, z2, zout, 64U);
            TITAN_REQUIRE(zout.is_zero());
            shl_small_mag(z1, 1U, zout, 64U);
            TITAN_REQUIRE(zout.is_zero());
            shr_small_mag(z1, 1U, zout, 64U);
            TITAN_REQUIRE(zout.is_zero());
            mul_scalar_mag(z1, 5ULL, zout, 64U);
            TITAN_REQUIRE(zout.is_zero());
            SlabBigInt max1({0xffffffffffffffffULL}), one1({1ULL});
            add_mag(max1, one1, zout, 64U);
            TITAN_REQUIRE(zout.size_limbs() == 2ULL);
            expect_throws([&]() { shl_small_mag(one1, 0U, zout, 64U); });
            expect_throws([&]() { shr_small_mag(one1, 64U, zout, 64U); });
            expect_throws([&]() { (void)toom_spec(7); });
            u64 odd_word = 3ULL;
            expect_throws([&]() { ooc_detail::shr_exact_small_buf_par(&odd_word, 1U, 1U, &pool); });
            ooc_detail::shr_exact_small_buf_par(&odd_word, 0U, 1U, &pool);

            // takahashi_v3_fused_ooc zero, carry, and underflow
            SlabBigInt f0, f1;
            takahashi_v3_fused_ooc(z1, z2, f0, f1, 0LL, false, 64U, &pool);
            TITAN_REQUIRE(f0.is_zero() && f1.is_zero());
            SlabBigInt big_b({0xffffffffffffffffULL}), small_a({0x4000000000000000ULL});
            takahashi_v3_fused_ooc(small_a, big_b, f0, f1, 2LL, false, 64U, &pool);
            TITAN_REQUIRE(f0.size_limbs() == 2ULL && f1.size_limbs() == 2ULL);
            expect_throws([&]() { takahashi_v3_fused_ooc(big_b, one1, f0, f1, -2LL, false, 64U, &pool); });

            // solve_optimal_toom_chain edge policies & RAM failure
            ToomPlanRequest req;
            req.operand_limbs = 1ULL << 22U;
            req.leaf_limbs = 1ULL << 20U;
            req.ram_avail_bytes = 32ULL << 30U;
            req.phys_free_bytes = 512ULL << 30U;
            req.compact_mode = "";
            req.checkpoint_policy = "quarter";
            const ToomPlan qp = solve_optimal_toom_chain(req);
            TITAN_REQUIRE(!qp.chain.empty());
            req.ram_avail_bytes = 16ULL << 20U;
            expect_throws([&]() { (void)solve_optimal_toom_chain(req); });
        }
        TITAN_REQUIRE(tracker.live_bytes() == 0ULL);
    }

    // 3. Garner parallel tail overflow & zero-length edges
    {
        std::vector<u64> out(8U, 99ULL);
        reconstruct_and_carry_64(nullptr, nullptr, nullptr, 0U, out.data(), out.size(), nullptr);
        TITAN_REQUIRE(out[0] == 0ULL);

        const size_t n = 131072U;
        const size_t out_cap = 32768U;
        std::vector<u64> r1(n, 0ULL), r2(n, 0ULL), r3(n, 0ULL), dst(out_cap, 0ULL);
        r1[90000U] = 1ULL;
        expect_throws([&]() {
            reconstruct_and_carry_64(
                r1.data(), r2.data(), r3.data(), n, dst.data(), out_cap,
                [&pool](size_t count, const std::function<void(size_t, size_t)>& fn) {
                    pool.parallel_for(count, 1U, fn);
                });
        });
        reconstruct_and_carry_64(r1.data(), r2.data(), r3.data(), 1U, dst.data(), 0U, nullptr);
    }

    // 4. fast_mod63.hpp edges + parallel commit_limbs_single_pass(bin_stream != nullptr) + OOC F(13M) bin
    {
        detail::FastMod63 fm_small(1000000007ULL);
        TITAN_REQUIRE(fm_small.reduce_limb(0xffffffffffffffffULL) ==
                      (0xffffffffffffffffULL % 1000000007ULL));
        const std::vector<u64> sample = {0x123456789abcdef0ULL, 0xfedcba9876543210ULL};
        TITAN_REQUIRE(detail::mod_limbs_lsw(nullptr, 0U, 1000000000ULL) == 0ULL);
        TITAN_REQUIRE(detail::mod_limbs_lsw(sample.data(), sample.size(), 1000000000ULL) ==
                      static_cast<u64>((static_cast<u128>(sample[0]) +
                                        (static_cast<u128>(sample[1]) << 64U)) %
                                       1000000000ULL));

        uint8_t dummy_hdr[24]{};
        expect_throws([&]() {
            (void)detail::compute_merkle_root_parallel(dummy_hdr, sample.data(), sample.size(), 123ULL,
                                                       pool);
        });
        expect_throws([&]() { (void)detail::StreamingParallelMerkle(123ULL); });

        // Single-chunk sequential StreamingParallelMerkle + odd chunk count (3 leaves => right-promotion)
        {
            std::vector<uint8_t> one_chunk(MIN_MERKLE_CHUNK_BYTES, 0x3cU);
            detail::StreamingParallelMerkle spm(MIN_MERKLE_CHUNK_BYTES);
            MerkleTreeBuilder seq(MIN_MERKLE_CHUNK_BYTES);
            for (int c = 0; c < 3; ++c) {
                one_chunk[0] = static_cast<uint8_t>(c);
                spm.update(one_chunk.data(), one_chunk.size(), &pool);
                seq.update(one_chunk.data(), one_chunk.size());
            }
            TITAN_REQUIRE(spm.finalize() == seq.finalize());
        }

        // Parallel commit_limbs_single_pass with bin_stream != nullptr on >= 65536 limbs
        {
            ScopedTempDir tmp("fibtitan_p1_par_bin");
            const std::vector<u64> big_limbs = make_det_limbs(70000U, 0x9090ULL);
            TitanEvalOptions opts;
            opts.format = "bin";
            opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;

            const std::string p_par = tmp.path + "/par.fibc.tmp";
            const std::string p_seq = tmp.path + "/seq.fibc.tmp";
            u64 bw_par = 0ULL;
            u64 bw_seq = 0ULL;
            std::ofstream ofs_par(p_par, std::ios::binary | std::ios::trunc);
            std::ofstream ofs_seq(p_seq, std::ios::binary | std::ios::trunc);
            const auto it_par = detail::commit_limbs_single_pass(
                1000000ULL, 0, true, big_limbs.data(), big_limbs.size(), opts, &ofs_par, &bw_par,
                &pool);
            const auto it_seq = detail::commit_limbs_single_pass(
                1000000ULL, 0, true, big_limbs.data(), big_limbs.size(), opts, &ofs_seq, &bw_seq,
                nullptr);
            ofs_par.close();
            ofs_seq.close();
            TITAN_REQUIRE(bw_par == 24ULL + 70000ULL * 8ULL && bw_par == bw_seq);
            TITAN_REQUIRE(it_par.fibc_sha256 == it_seq.fibc_sha256);
            TITAN_REQUIRE(it_par.merkle_root_sha256 == it_seq.merkle_root_sha256);
            TITAN_REQUIRE(it_par.boundary_sha256 == it_seq.boundary_sha256);
            TITAN_REQUIRE(it_par.sci == it_seq.sci);
            TITAN_REQUIRE(std::filesystem::file_size(p_par) == bw_par);
        }

        // OOC F(6,500,000) (70,510 limbs >= 65536) in format=="bin" (exercises overlapped io_thread + hash_thread)
        {
            ScopedTempDir sp("fibtitan_p1_ooc6m5_bin");
            const std::string bin_path = sp.path + "/f6m5.fibc.tmp";
            TitanEvalOptions ooc_opts;
            ooc_opts.regime = "R3";
            ooc_opts.format = "bin";
            ooc_opts.output_tmp_path = bin_path;
            ooc_opts.leaf_limbs = 16384ULL;
            ooc_opts.ram_budget_bytes = 45ULL << 30U;
            ooc_opts.spill_dir = sp.path;
            ooc_opts.merkle_chunk_bytes = MIN_MERKLE_CHUNK_BYTES;
            ooc_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

            TitanCommittedItem item;
            std::vector<u64> res;
            execute_dag_session(
                {6500000ULL}, nullptr, ooc_opts, pool,
                [&](const TitanCommittedItem& it) {
                    item = it;
                    return primes;
                },
                [&](int, const std::vector<u64>& r) { res = r; });
            TITAN_REQUIRE(item.parent_cassini_ok && item.step_mod_ok);
            TITAN_REQUIRE(std::filesystem::file_size(bin_path) == 24ULL + item.limbs * 8ULL);
            TITAN_REQUIRE(res.size() == primes.size());
        }

        // takahashi_titan.hpp arithmetic & validation edge cases
        {
            std::vector<u64> a = {0xffffffffffffffffULL};
            detail::add_u64_inplace(a, 0ULL);
            detail::add_u64_inplace(a, 1ULL);
            TITAN_REQUIRE(a.size() == 2U && a[0] == 0ULL && a[1] == 1ULL);
            detail::sub_u64_inplace(a, 0ULL);
            detail::sub_u64_inplace(a, 1ULL);
            TITAN_REQUIRE(a.size() == 1U && a[0] == 0xffffffffffffffffULL);
            std::vector<u64> empty_v;
            expect_throws([&]() { detail::sub_u64_inplace(empty_v, 1ULL); });
            std::vector<u64> small_v = {5ULL};
            expect_throws([&]() { detail::sub_u64_inplace(small_v, 6ULL); });
            const std::vector<u64> five_v = {5ULL};
            expect_throws([&]() { (void)detail::sub_big(five_v, a); });
            TITAN_REQUIRE(detail::cmp_big(five_v, five_v) == 0);
            TITAN_REQUIRE(detail::mul_u64_big(five_v, 0ULL).empty());
            TITAN_REQUIRE(detail::shl1_big(empty_v).empty());

            HugeU64Vec hv = HugeU64Vec::from_vector(std::vector<u64>{0xffffffffffffffffULL});
            detail::add_u64_huge_inplace(hv, 0ULL);
            detail::add_u64_huge_inplace(hv, 1ULL);
            TITAN_REQUIRE(hv.size() == 2U && hv[1] == 1ULL);
            detail::sub_u64_huge_inplace(hv, 0ULL);
            HugeU64Vec empty_h;
            expect_throws([&]() { detail::sub_u64_huge_inplace(empty_h, 1ULL); });
            HugeU64Vec tiny_h = HugeU64Vec::from_vector(std::vector<u64>{2ULL});
            expect_throws([&]() { detail::sub_u64_huge_inplace(tiny_h, 5ULL); });

            // linear_comb_inplace_huge resize + carry + underflow (small & parallel)
            HugeU64Vec lcx = HugeU64Vec::from_vector(std::vector<u64>{0xffffffffffffffffULL});
            std::vector<u64> lcy = {0xffffffffffffffffULL, 1ULL};
            detail::linear_comb_inplace_huge(lcx, 2LL, lcy.data(), lcy.size(), 1LL, 2LL, pool);
            TITAN_REQUIRE(lcx.size() >= 2U);
            HugeU64Vec lcu = HugeU64Vec::from_vector(std::vector<u64>{1ULL});
            expect_throws([&]() {
                detail::linear_comb_inplace_huge(lcu, 1LL, lcy.data(), lcy.size(), -5LL, 0LL, pool);
            });
            HugeU64Vec big_u = HugeU64Vec::from_vector(std::vector<u64>(70000U, 1ULL));
            const std::vector<u64> big_x(70000U, 1ULL);
            const std::vector<u64> big_y(70000U, 5ULL);
            expect_throws([&]() {
                detail::linear_comb_inplace_huge(big_u, 1LL, big_y.data(), big_y.size(), -5LL, 0LL,
                                                 pool);
            });
            expect_throws([&]() {
                (void)detail::linear_comb_nonneg_par_huge(big_x.data(), big_x.size(), 1LL,
                                                          big_y.data(), big_y.size(), -5LL, 0LL,
                                                          pool);
            });

            // mul_big_huge with null leaf_mul_hook and empty input
            TitanEvalOptions def_opts;
            def_opts.leaf_limbs = 1024ULL;
            TITAN_REQUIRE(detail::mul_big_huge(nullptr, 0U, nullptr, 0U, true, def_opts, pool).empty());
            const std::vector<u64> mvec = make_det_limbs(200U, 0x1122ULL);
            const auto prod_h =
                detail::mul_big_huge(mvec.data(), mvec.size(), mvec.data(), mvec.size(), true,
                                     def_opts, pool);
            TITAN_REQUIRE(!prod_h.empty());

            TitanSessionState st;
            expect_throws([&]() {
                (void)compute_target_pre_challenge(MAX_SUPPORTED_INDEX + 1ULL, 0, def_opts, pool, st);
            });
            expect_throws([&]() {
                (void)evaluate_challenge_residues_and_release({primes[0]}, st, &pool);
            });
            TitanEvalOptions unsafe_opts = def_opts;
            unsafe_opts.regime = "R3";
            unsafe_opts.spill_dir = "/mnt/g/unsafe_spill";
            expect_throws([&]() {
                (void)compute_target_pre_challenge(1000ULL, 0, unsafe_opts, pool, st);
            });
            unsafe_opts.spill_dir.clear();
            unsafe_opts.checkpoint_dir = "/mnt/g/unsafe_ckpt";
            expect_throws([&]() {
                (void)compute_target_pre_challenge(1000ULL, 0, unsafe_opts, pool, st);
            });
        }
    }

    // 5. checkpoint.hpp validation & FlatJsonReader negative guards
    {
        expect_throws([&]() { (void)fast_doubling_mod_u64(10ULL, 1ULL); });
        expect_throws([&]() { (void)fast_doubling_mod_u64(10ULL, 1ULL << 63U); });
        TITAN_REQUIRE(is_unsafe_spill_or_ckpt_path(" /mnt/g/test "));
        purge_checkpoint_dir("");

        ScopedTempDir td("fibtitan_p1_ckpt_guards");
        const std::string reg_file = td.path + "/regular.txt";
        {
            std::ofstream ofs(reg_file);
            ofs << "hi";
        }
        expect_throws([&]() { (void)ckpt_detail::open_dir_nofollow("", false); });
        expect_throws([&]() { (void)ckpt_detail::open_dir_nofollow("/mnt/g/unsafe", false); });
        expect_throws([&]() { (void)ckpt_detail::open_dir_nofollow(reg_file, false); });
        expect_throws([&]() {
            (void)ckpt_detail::open_dir_nofollow(td.path + "/nonexistent_dir", false);
        });
        const std::string created_dir = td.path + "/new_sub";
        const int dfd = ckpt_detail::open_dir_nofollow(created_dir, true);
        TITAN_REQUIRE(dfd >= 0);
        (void)::close(dfd);

        // FlatJsonReader syntax & validation errors
        TITAN_REQUIRE(ckpt_detail::FlatJsonReader("{}").parse_manifest().target_n == 0ULL);
        const std::vector<std::string> bad_jsons = {
            "{\"unknown\":1}",
            "{\"target_n\":1",
            "{\"target_n\":1} trailing",
            "[]",
            "{\"state_repr\":\"abc\\",
            "{\"state_repr\":\"\\x\"}",
            "{\"state_repr\":\"unterminated}",
            "{\"target_n\":\"notnum\"}",
            "{\"target_n\":9999999999999999999999999}",
            "{\"target_n\":01}",
            "{\"parent_cassini_ok\":maybe}",
        };
        for (const auto& bj : bad_jsons) {
            expect_throws([&]() { (void)ckpt_detail::FlatJsonReader(bj).parse_manifest(); });
        }
        // Valid escaped string + boolean false
        const auto m_esc = ckpt_detail::FlatJsonReader(
                               "{\"state_repr\":\"a\\\"\\\\\\/b\",\"parent_cassini_ok\":false}")
                               .parse_manifest();
        TITAN_REQUIRE(m_esc.state_repr == "a\"\\/b" && !m_esc.parent_cassini_ok);

        // stream_verify_and_load_fibc malformed FIBC headers & witness mismatch
        auto write_raw = [](const std::string& p, const std::vector<uint8_t>& b) {
            std::ofstream ofs(p, std::ios::binary | std::ios::trunc);
            ofs.write(reinterpret_cast<const char*>(b.data()), static_cast<std::streamsize>(b.size()));
        };
        SlabBigInt out_s;
        const std::string f_trunc = td.path + "/trunc.fibc";
        write_raw(f_trunc, {1, 2, 3});
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_trunc, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        std::vector<uint8_t> hdr(32U, 0U);
        hdr[0] = 'X';
        const std::string f_bad = td.path + "/bad.fibc";
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        hdr[0] = 'F'; hdr[1] = 'I'; hdr[2] = 'B'; hdr[3] = 'C';
        ckpt_detail::put_u32_le(hdr.data() + 4, 2U);  // bad version
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        ckpt_detail::put_u32_le(hdr.data() + 4, 1U);
        ckpt_detail::put_u64_le(hdr.data() + 8, 11ULL);  // wrong n
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        ckpt_detail::put_u64_le(hdr.data() + 8, 10ULL);
        ckpt_detail::put_u64_le(hdr.data() + 16, 99ULL);  // wrong bitlen
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        ckpt_detail::put_u64_le(hdr.data() + 16, estimate_fib_bitlen_exact(10ULL));
        hdr.resize(40U, 0U);  // wrong size
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        hdr.resize(32U, 0U);  // top limb == 0 -> top limb bitlen mismatch
        write_raw(f_bad, hdr);
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, std::string(64, '0'), 0, 0,
                                                     out_s, nullptr, nullptr, 64U, &pool);
        });
        // Valid SHA-256 + valid bitlen (F(10)=55 has 6 bits) but wrong witness residue
        ckpt_detail::put_u64_le(hdr.data() + 24, 55ULL);
        write_raw(f_bad, hdr);
        Sha256 hh;
        hh.update(hdr.data(), hdr.size());
        const std::string sha_ok = Sha256::to_hex(hh.finalize());
        expect_throws([&]() {
            ckpt_detail::stream_verify_and_load_fibc(f_bad, 10ULL, sha_ok, 999ULL, 55ULL, out_s,
                                                     nullptr, nullptr, 64U, &pool);
        });

        // load_and_verify_checkpoint manifest field validation branches
        const std::string ck_dir = td.path + "/ck_bad";
        std::filesystem::create_directories(ck_dir);
        auto write_manifest_and_expect_fail = [&](const CheckpointManifest& bm) {
            CheckpointManifest cm = bm;
            cm.manifest_sha256 = compute_checkpoint_manifest_sha256(cm);
            std::ofstream ofs(ck_dir + "/checkpoint.json", std::ios::trunc);
            ofs << serialize_checkpoint_json(cm);
            ofs.close();
            SlabBigInt sa, sb;
            CheckpointManifest out_m;
            expect_throws([&]() { load_and_verify_checkpoint(ck_dir, 1000ULL, sa, sb, out_m); });
        };
        CheckpointManifest base;
        base.checkpoint_version = "fibtitan-ckpt-v1";
        base.target_n = 1000ULL;
        base.step_m = 500ULL;
        base.bit_index = 1ULL;
        base.state_repr = "pair_F_Fp1";
        base.state_a_sha256 = std::string(64, 'a');
        base.state_b_sha256 = std::string(64, 'b');
        base.parent_cassini_ok = true;
        base.state_a_mod_m1 = fast_doubling_mod_u64(500ULL, STEP_WITNESS_PRIME_M1);
        base.state_a_mod_m2 = fast_doubling_mod_u64(500ULL, STEP_WITNESS_PRIME_M2);
        base.state_b_mod_m1 = fast_doubling_mod_u64(501ULL, STEP_WITNESS_PRIME_M1);
        base.state_b_mod_m2 = fast_doubling_mod_u64(501ULL, STEP_WITNESS_PRIME_M2);

        { auto m = base; m.checkpoint_version = "v0"; write_manifest_and_expect_fail(m); }
        { auto m = base; m.step_m = 499ULL; write_manifest_and_expect_fail(m); }
        { auto m = base; m.state_repr = "bogus"; write_manifest_and_expect_fail(m); }
        { auto m = base; m.state_repr = "pair_F_L"; write_manifest_and_expect_fail(m); }
        { auto m = base; m.parent_cassini_ok = false; write_manifest_and_expect_fail(m); }
        { auto m = base; m.state_a_sha256 = "NOTHEX"; write_manifest_and_expect_fail(m); }
        { auto m = base; m.ed25519_pubkey = "ZZ"; m.ed25519_sig = "ZZ"; write_manifest_and_expect_fail(m); }
    }

    // 6. slab_file.hpp edge & error paths
    {
        TITAN_REQUIRE(HugeU64Vec::alloc_uninit(0U).empty());
        TITAN_REQUIRE(HugeU64Vec::alloc_zero_par(0U, pool).empty());
        HugeU64Vec hv = HugeU64Vec::alloc_uninit(16U);
        hv.resize_zero(8U);
        hv.resize_zero(12U);  // grows within existing capacity
        TITAN_REQUIRE(hv.size() == 12U && hv[11] == 0ULL);

        SlabDiskTracker::unregister_active_path(-1);
        TITAN_REQUIRE(SlabDiskTracker::register_active_path("") == -1);

        ScopedTempDir sd("fibtitan_p1_slab_edges");
        SlabIoConfig empty_cfg;
        expect_throws([&]() { (void)SlabFile(empty_cfg, nullptr, 0ULL); });

        SlabDiskTracker tr;
        SlabIoConfig cfg;
        cfg.spill_dir = sd.path;
        cfg.punch_hole = true;
        {
            SlabFile sf(cfg, &tr, 1024ULL);
            std::vector<u64> buf(16U, 0x55ULL);
            sf.read_limbs(0ULL, buf.data(), 0U);
            sf.write_limbs_at(0ULL, buf.data(), 0U);
            sf.read_limbs(2000ULL, buf.data(), buf.size());  // past EOF -> zero-filled
            TITAN_REQUIRE(buf[0] == 0ULL);
            sf.read_limbs(1020ULL, buf.data(), buf.size());  // partial EOF
            sf.punch_range(8192ULL, 0ULL);
            sf.punch_range(0ULL, 4096ULL);
            sf.punch_range(0ULL, 4096ULL);      // duplicate punch -> newly_covered == 0
            sf.punch_range(2048ULL, 4096ULL);   // overlapping punch
            sf.punch_range(100000ULL, 4096ULL); // past EOF
        }
        TITAN_REQUIRE(tr.live_bytes() == 0ULL);

        SlabBigInt sb_disk;
        sb_disk.init_disk(cfg, &tr, 0ULL);
        std::vector<u64> zeros(2048U, 0ULL);
        sb_disk.write_window(0ULL, zeros.data(), zeros.size());
        sb_disk.trim_trailing_zeros(256U);  // all-zero disk slab -> logical_limbs = 0
        TITAN_REQUIRE(sb_disk.is_zero());
        expect_throws([&]() { (void)sb_disk.take_fast_ram(); });
        sb_disk.clear();

        SlabBigInt sb_empty;
        std::vector<u64> r_out;
        HugeU64Vec h_out;
        sb_empty.load_to_ram(r_out);
        sb_empty.load_to_huge(h_out);
        TITAN_REQUIRE(r_out.empty() && h_out.empty());
        sb_empty.read_window(0ULL, zeros.data(), 0U);
        sb_empty.write_window(0ULL, zeros.data(), 0U);
        sb_empty.init_ram_uninit(4U);
        sb_empty.write_window(4ULL, zeros.data(), 4U);  // grows fast_ram_
        TITAN_REQUIRE(sb_empty.size_limbs() == 8ULL);
    }

    // 7. dag_eval.hpp & jsonl_v4.hpp edge paths (odd-k TRIPLE, multi-target bin, parser edges)
    {
        expect_throws([&]() { (void)build_deterministic_dag({}); });
        expect_throws([&]() { (void)build_deterministic_dag({MAX_SUPPORTED_INDEX + 1ULL}); });

        // Odd-k TRIPLE (k=101 -> 303 -> 606) in multi-target format=="bin"
        ScopedTempDir dt("fibtitan_p1_dag_bin");
        TitanEvalOptions dopts;
        dopts.format = "bin";
        dopts.output_tmp_path = dt.path + "/dag.fibc.tmp";
        dopts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
        size_t proof_cnt = 0;
        execute_dag_session(
            {101ULL, 303ULL, 606ULL}, nullptr, dopts, pool,
            [&](const TitanCommittedItem& it) {
                TITAN_REQUIRE(it.parent_cassini_ok && it.step_mod_ok);
                return primes;
            },
            [&](int, const std::vector<u64>&) { ++proof_cnt; });
        TITAN_REQUIRE(proof_cnt == 3U);

        expect_throws([&]() {
            execute_dag_session(
                {}, nullptr, dopts, pool, [&](const TitanCommittedItem&) { return primes; },
                [](int, const std::vector<u64>&) {});
        });

        // jsonl::Parser edge cases
        TITAN_REQUIRE(jsonl::Parser("null").parse_root().data.index() == 0U);
        TITAN_REQUIRE(jsonl::Parser("{}").parse_root().as_object().empty());
        TITAN_REQUIRE(jsonl::Parser("\"\\/\\b\\f\"").parse_root().as_string() == "/\b\f");
        TITAN_REQUIRE(jsonl::escape_json_string("\b\f\x01") == "\"\\b\\f \"");
        TITAN_REQUIRE(jsonl::parse_dag_op("DOUBLE_ADD1") == DagOp::DOUBLE_ADD1);
        std::istringstream crlf_in("hello\r\nworld\r");
        std::string line;
        TITAN_REQUIRE(jsonl::read_bounded_line(crlf_in, line) == jsonl::ReadStatus::OK &&
                      line == "hello");
        TITAN_REQUIRE(jsonl::read_bounded_line(crlf_in, line) == jsonl::ReadStatus::OK &&
                      line == "world");
        const std::vector<std::string> bad_jsonl = {
            "",
            "[[[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]]]",
            "tru",
            "\"abc\\",
            "\"abc\x01\"",
            "\"unterminated",
            "-x",
            "99999999999999999999999999",
            "-99999999999999999999999999",
            "[1 2]",
            "{\"a\" 1}",
            "{\"a\":1",
            "{\"a\":1 \"b\":2}",
        };
        for (const auto& s : bad_jsonl) {
            expect_throws([&]() { (void)jsonl::Parser(s).parse_root(); });
        }
        expect_throws([&]() { (void)jsonl::Value{static_cast<i64>(-1)}.as_u64(); });
        expect_throws([&]() { (void)jsonl::Value{0xffffffffffffffffULL}.as_i64(); });
    }
#undef expect_throws
}

void test_lucas_bitlen_mod_pell_and_small_limbs() {
    using namespace titan::common;

    TITAN_REQUIRE(estimate_lucas_bitlen_exact(0ULL) == 2ULL);
    TITAN_REQUIRE(estimate_lucas_bitlen_exact(1ULL) == 1ULL);
    TITAN_REQUIRE(estimate_lucas_bitlen_exact(2ULL) == 2ULL);
    TITAN_REQUIRE(estimate_lucas_bitlen_exact(10ULL) == 7ULL);
    TITAN_REQUIRE(estimate_lucas_bitlen_exact(92ULL) == 64ULL);
    TITAN_REQUIRE(estimate_lucas_bitlen_exact(93ULL) == 65ULL);

    const auto l0 = detail::lucas_small_limbs(0ULL);
    const auto l1 = detail::lucas_small_limbs(1ULL);
    const auto l2 = detail::lucas_small_limbs(2ULL);
    const auto l10 = detail::lucas_small_limbs(10ULL);
    const auto l92 = detail::lucas_small_limbs(92ULL);
    const auto l93 = detail::lucas_small_limbs(93ULL);
    TITAN_REQUIRE(l0.size() == 1U && l0[0] == 2ULL);
    TITAN_REQUIRE(l1.size() == 1U && l1[0] == 1ULL);
    TITAN_REQUIRE(l2.size() == 1U && l2[0] == 3ULL);
    TITAN_REQUIRE(l10.size() == 1U && l10[0] == 123ULL);
    TITAN_REQUIRE(l92.size() == 1U && l92[0] == 16860207025497407047ULL);
    TITAN_REQUIRE(l93.size() == 2U && l93[0] == 8833643950905017980ULL && l93[1] == 1ULL);

    const std::vector<u64> ns = {0ULL, 1ULL, 2ULL, 10ULL, 92ULL, 93ULL, 1000ULL, 1001ULL, 100001ULL};
    for (u64 n : ns) {
        const u64 fn1 = fast_doubling_mod_u64(n, STEP_WITNESS_PRIME_M1);
        const u64 ln1 = fast_doubling_lucas_mod_u64(n, STEP_WITNESS_PRIME_M1);
        TITAN_REQUIRE(check_pell_identity_mod_u64(n, fn1, ln1, STEP_WITNESS_PRIME_M1));
        TITAN_REQUIRE(!check_pell_identity_mod_u64(n, fn1, (ln1 + 1ULL) % STEP_WITNESS_PRIME_M1,
                                                   STEP_WITNESS_PRIME_M1));
    }

    // Domain separation between FIBC boundary and LUCC boundary
    const auto b_fib = compute_boundary_sha256(10ULL, 7ULL, 1ULL, {123ULL}, {123ULL});
    const auto b_luc = compute_lucas_boundary_sha256(10ULL, 7ULL, 1ULL, {123ULL}, {123ULL});
    TITAN_REQUIRE(b_fib != b_luc);

    bool threw = false;
    try {
        (void)check_pell_identity_mod_u64(10ULL, 0ULL, 0ULL, 1ULL);
    } catch (const std::invalid_argument&) {
        threw = true;
    }
    TITAN_REQUIRE(threw);
}

void test_lucas_and_pair_r2_and_dag() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_j6_r2");
    ThreadPool pool(4);
    const std::vector<u64> primes = {
        4611686018427388039ULL, 4611686018427388081ULL, 4611686018427388111ULL,
        4611686018427388121ULL, 4611686018427388139ULL, 4611686018427388147ULL,
        4611686018427388153ULL, 4611686018427388177ULL, 4611686018427388201ULL,
        4611686018427388213ULL, 4611686018427388249ULL, 4611686018427388279ULL,
        4611686018427388303ULL, 4611686018427388333ULL, 4611686018427388339ULL,
        4611686018427388347ULL};

    // Cover small (0, 1, 2, 10, 92, 93) + all 4 parity combos of (n%2, (n/2)%2): 1000, 1001, 1002, 1003
    const std::vector<u64> test_ns = {0ULL, 1ULL, 2ULL, 10ULL, 92ULL, 93ULL,
                                      1000ULL, 1001ULL, 1002ULL, 1003ULL};
    for (u64 n : test_ns) {
        for (const std::string& seq : {std::string("lucas"), std::string("pair")}) {
            TitanEvalOptions opts;
            opts.engine_name = "cpu";
            opts.regime = "R2";
            opts.sequence = seq;
            opts.format = (n == 93ULL || n == 1000ULL || n == 1001ULL) ? "bin" : "sci";
            opts.merkle_chunk_bytes = (n == 1000ULL) ? (1ULL << 20U) : 0ULL;
            if (opts.format == "bin") {
                opts.output_tmp_path = dir.path + "/r2_" + seq + "_" + std::to_string(n) + ".bin";
            }
            opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

            TitanSessionState st;
            const TitanCommittedItem item = compute_target_pre_challenge(n, 0, opts, pool, st);
            TITAN_REQUIRE(item.sequence == seq);
            TITAN_REQUIRE(item.step_mod_ok);
            TITAN_REQUIRE(item.lucas_identity_ok);
            TITAN_REQUIRE(item.lucas_bitlen == estimate_lucas_bitlen_exact(n));
            TITAN_REQUIRE(!item.lucc_sha256.empty());
            TITAN_REQUIRE(!item.lucas_boundary_sha256.empty());
            if (seq == "lucas") {
                TITAN_REQUIRE(item.fibc_sha256.empty());
                TITAN_REQUIRE(item.bitlen == 0ULL);
            } else {
                TITAN_REQUIRE(!item.fibc_sha256.empty());
                TITAN_REQUIRE(item.bitlen == estimate_fib_bitlen_exact(n));
            }
            if (opts.merkle_chunk_bytes > 0ULL) {
                TITAN_REQUIRE(!item.lucas_merkle_root_sha256.empty());
                if (seq == "pair") {
                    TITAN_REQUIRE(!item.merkle_root_sha256.empty());
                }
            }

            const auto [fib_res, lucas_res] = evaluate_challenge_pair_and_release(primes, st, &pool);
            TITAN_REQUIRE(st.live_ram_bytes() == 0U);
            TITAN_REQUIRE(lucas_res.size() == primes.size());
            if (seq == "lucas") {
                TITAN_REQUIRE(fib_res.empty());
            } else {
                TITAN_REQUIRE(fib_res.size() == primes.size());
            }
            for (size_t i = 0; i < primes.size(); ++i) {
                const u64 exp_l = fast_doubling_lucas_mod_u64(n, primes[i]);
                TITAN_REQUIRE(lucas_res[i] == exp_l);
                const u64 exp_f = fast_doubling_mod_u64(n, primes[i]);
                if (seq == "pair") {
                    TITAN_REQUIRE(fib_res[i] == exp_f);
                }
                TITAN_REQUIRE(check_pell_identity_mod_u64(n, exp_f, lucas_res[i], primes[i]));
            }
            if (opts.format == "bin") {
                std::ifstream ifs(opts.output_tmp_path, std::ios::binary);
                TITAN_REQUIRE(ifs.good());
                char magic[4] = {};
                ifs.read(magic, 4);
                if (seq == "lucas") {
                    TITAN_REQUIRE(std::string(magic, 4) == "LUCC");
                } else {
                    TITAN_REQUIRE(std::string(magic, 4) == "FIBC");
                    ifs.seekg(static_cast<std::streamoff>(24ULL + item.limbs * 8ULL));
                    char magic2[4] = {};
                    ifs.read(magic2, 4);
                    TITAN_REQUIRE(std::string(magic2, 4) == "LUCC");
                }
                ifs.close();
                std::remove(opts.output_tmp_path.c_str());
            }
        }
    }

    // Multi-target DAG in lucas & pair modes (including duplicate targets for last_use=false branch)
    for (const std::string& seq : {std::string("lucas"), std::string("pair")}) {
        TitanEvalOptions opts;
        opts.engine_name = "cpu";
        opts.regime = "R2";
        opts.sequence = seq;
        opts.format = "bin";
        opts.output_tmp_path = dir.path + "/dag_" + seq + ".bin";
        opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

        const std::vector<u64> targets = {0ULL, 10ULL, 92ULL, 93ULL, 200ULL, 201ULL, 200ULL};
        size_t proof_count = 0;
        u64 peak_disk = 0ULL;
        execute_dag_session_pair(
            targets, nullptr, opts, pool,
            [&](const TitanCommittedItem& it) -> std::vector<u64> {
                TITAN_REQUIRE(it.sequence == seq);
                TITAN_REQUIRE(it.step_mod_ok);
                TITAN_REQUIRE(it.lucas_identity_ok);
                return primes;
            },
            [&](int idx, const std::vector<u64>& fres, const std::vector<u64>& lres) {
                const u64 n = targets[static_cast<size_t>(idx)];
                TITAN_REQUIRE(lres.size() == primes.size());
                TITAN_REQUIRE(lres[0] == fast_doubling_lucas_mod_u64(n, primes[0]));
                if (seq == "pair") {
                    TITAN_REQUIRE(fres.size() == primes.size());
                    TITAN_REQUIRE(fres[0] == fast_doubling_mod_u64(n, primes[0]));
                } else {
                    TITAN_REQUIRE(fres.empty());
                }
                ++proof_count;
            },
            &peak_disk);
        TITAN_REQUIRE(proof_count == targets.size());
        TITAN_REQUIRE(peak_disk > 0ULL);
        std::remove(opts.output_tmp_path.c_str());
    }
}

void test_lucas_and_pair_r3_ooc_and_ipc_v4() {
    using namespace titan::common;

    ScopedTempDir dir("fibtitan_j6_r3");
    ThreadPool pool(4);
    const std::vector<u64> primes = {
        4611686018427388039ULL, 4611686018427388081ULL, 4611686018427388111ULL,
        4611686018427388121ULL, 4611686018427388139ULL, 4611686018427388147ULL,
        4611686018427388153ULL, 4611686018427388177ULL, 4611686018427388201ULL,
        4611686018427388213ULL, 4611686018427388249ULL, 4611686018427388279ULL,
        4611686018427388303ULL, 4611686018427388333ULL, 4611686018427388339ULL,
        4611686018427388347ULL};

    // Test R3 OOC across all 4 parity combinations (even/odd n x even/odd k) for lucas & pair, sci & bin
    const std::vector<u64> ooc_ns = {10000ULL, 10001ULL, 10002ULL, 10003ULL};
    for (u64 n : ooc_ns) {
        // Compute R2 pair reference hashes
        TitanEvalOptions r2_opts;
        r2_opts.engine_name = "cpu";
        r2_opts.regime = "R2";
        r2_opts.sequence = "pair";
        r2_opts.format = "sci";
        r2_opts.merkle_chunk_bytes = 1ULL << 20U;
        r2_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);
        TitanSessionState r2_st;
        const TitanCommittedItem r2_ref = compute_target_pre_challenge(n, 0, r2_opts, pool, r2_st);
        r2_st.release();

        for (const std::string& seq : {std::string("lucas"), std::string("pair")}) {
            for (const std::string& fmt : {std::string("sci"), std::string("bin")}) {
                TitanEvalOptions ooc_opts;
                ooc_opts.engine_name = "cpu";
                ooc_opts.regime = "R3";
                ooc_opts.sequence = seq;
                ooc_opts.format = fmt;
                ooc_opts.leaf_limbs = 64ULL;
                ooc_opts.spill_dir = dir.path;
                ooc_opts.ooc_stream_window_limbs = 64U;
                ooc_opts.ooc_punch_granularity_bytes = 4096ULL;
                ooc_opts.force_buffered_io = true;
                ooc_opts.merkle_chunk_bytes = (n == 10000ULL) ? (1ULL << 20U) : 0ULL;
                if (fmt == "bin") {
                    ooc_opts.output_tmp_path =
                        dir.path + "/ooc_" + seq + "_" + std::to_string(n) + ".bin.tmp";
                }
                ooc_opts.leaf_mul_hook = make_cpu_leaf_mul_hook(pool);

                TitanSessionState st;
                const TitanCommittedItem it = compute_target_pre_challenge(n, 0, ooc_opts, pool, st);
                TITAN_REQUIRE(it.step_mod_ok);
                TITAN_REQUIRE(it.lucas_identity_ok);
                TITAN_REQUIRE(it.lucc_sha256 == r2_ref.lucc_sha256);
                TITAN_REQUIRE(it.lucas_boundary_sha256 == r2_ref.lucas_boundary_sha256);
                if (seq == "pair") {
                    TITAN_REQUIRE(it.fibc_sha256 == r2_ref.fibc_sha256);
                    TITAN_REQUIRE(it.boundary_sha256 == r2_ref.boundary_sha256);
                }
                if (ooc_opts.merkle_chunk_bytes > 0ULL) {
                    TITAN_REQUIRE(it.lucas_merkle_root_sha256 == r2_ref.lucas_merkle_root_sha256);
                    if (seq == "pair") {
                        TITAN_REQUIRE(it.merkle_root_sha256 == r2_ref.merkle_root_sha256);
                    }
                }

                const auto [fres, lres] = evaluate_challenge_pair_and_release(primes, st, &pool);
                TITAN_REQUIRE(lres.size() == primes.size());
                for (size_t i = 0; i < primes.size(); ++i) {
                    TITAN_REQUIRE(lres[i] == fast_doubling_lucas_mod_u64(n, primes[i]));
                    if (seq == "pair") {
                        TITAN_REQUIRE(fres[i] == fast_doubling_mod_u64(n, primes[i]));
                    }
                }
                if (fmt == "bin") {
                    std::remove(ooc_opts.output_tmp_path.c_str());
                }
                TITAN_REQUIRE(dir.is_empty());
            }
        }
    }

    // IPC JSONL v4 worker tests: lucas, pair (with Merkle + bin), and PROTO-04 invalid sequence
    auto build_challenge_line = [&](int item_idx) {
        std::ostringstream oss;
        oss << "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":4,\"item_index\":" << item_idx
            << ",\"primes\":[";
        for (size_t i = 0; i < primes.size(); ++i) {
            if (i > 0U) {
                oss << ",";
            }
            oss << primes[i];
        }
        oss << "]}\n";
        return oss.str();
    };

    // 1. lucas calc
    {
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1000],"
            "\"format\":\"sci\",\"sequence\":\"lucas\",\"merkle_chunk_bytes\":1048576}\n" +
            build_challenge_line(0));
        std::ostringstream out;
        std::ostringstream err;
        const int rc = run_worker_stdio_v4(
            in, out, err, "cpu",
            [](const TitanEvalOptions&, ThreadPool& p) { return make_cpu_leaf_mul_hook(p); });
        TITAN_REQUIRE(rc == 0);
        const std::string s = out.str();
        TITAN_REQUIRE(s.find("\"sequence\":\"lucas\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucc_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucas_merkle_root_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucas_identity_ok\":true") != std::string::npos);
        TITAN_REQUIRE(s.find("\"fibc_sha256\"") == std::string::npos);
        TITAN_REQUIRE(s.find("\"lucas_residues\":[") != std::string::npos);
        TITAN_REQUIRE(s.find("\"residues\":") == std::string::npos);
        // Every JSONL line <= 4096 bytes
        std::istringstream lines(s);
        std::string ln;
        while (std::getline(lines, ln)) {
            TITAN_REQUIRE(ln.size() <= 4096U);
        }
    }

    // 2. pair calc (bin + Merkle)
    {
        const std::string out_bin = dir.path + "/ipc_pair.bin.tmp";
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[1001],"
            "\"format\":\"bin\",\"sequence\":\"pair\",\"merkle_chunk_bytes\":1048576,"
            "\"output_tmp_path\":\"" +
            out_bin + "\"}\n" + build_challenge_line(0));
        std::ostringstream out;
        std::ostringstream err;
        const int rc = run_worker_stdio_v4(
            in, out, err, "cpu",
            [](const TitanEvalOptions&, ThreadPool& p) { return make_cpu_leaf_mul_hook(p); });
        TITAN_REQUIRE(rc == 0);
        const std::string s = out.str();
        TITAN_REQUIRE(s.find("\"sequence\":\"pair\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"fibc_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucc_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"merkle_root_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucas_merkle_root_sha256\":\"") != std::string::npos);
        TITAN_REQUIRE(s.find("\"residues\":[") != std::string::npos);
        TITAN_REQUIRE(s.find("\"lucas_residues\":[") != std::string::npos);
        std::istringstream lines(s);
        std::string ln;
        while (std::getline(lines, ln)) {
            TITAN_REQUIRE(ln.size() <= 4096U);
        }
        std::remove(out_bin.c_str());
    }

    // 3. PROTO-04: invalid sequence rejected by IPC & direct API
    {
        std::istringstream in(
            "{\"type\":\"INIT\",\"protocol_version\":4,\"mode\":\"calc\",\"targets\":[100],"
            "\"format\":\"sci\",\"sequence\":\"tribonacci\"}\n");
        std::ostringstream out;
        std::ostringstream err;
        const int rc = run_worker_stdio_v4(
            in, out, err, "cpu",
            [](const TitanEvalOptions&, ThreadPool& p) { return make_cpu_leaf_mul_hook(p); });
        TITAN_REQUIRE(rc == 1);
        TITAN_REQUIRE(out.str().find("\"type\":\"ERROR\"") != std::string::npos);

        TitanEvalOptions bad_opts;
        bad_opts.sequence = "bad";
        TitanSessionState st;
        bool threw = false;
        try {
            (void)compute_target_pre_challenge(100ULL, 0, bad_opts, pool, st);
        } catch (const std::invalid_argument&) {
            threw = true;
        }
        TITAN_REQUIRE(threw);
    }
}

struct TestCase {
    std::string group;
    std::string name;
    std::function<void()> fn;
};

}  // namespace

int main(int argc, char** argv) {
    std::string filter;
    for (int i = 1; i < argc; ++i) {
        const std::string arg(argv[i]);
        const std::string prefix = "--filter=";
        if (arg.rfind(prefix, 0) == 0) {
            filter = arg.substr(prefix.size());
        }
    }

    const std::vector<TestCase> cases = {
        {"t1_1", "test_primes_3p64_identities", test_primes_3p64_identities},
        {"t1_1", "test_garner_192_exact_and_margin", test_garner_192_exact_and_margin},
        {"t1_1", "test_garner_carry_chain_overflow_guard", test_garner_carry_chain_overflow_guard},
        {"t1_2", "test_threadpool_exception_propagation", test_threadpool_exception_propagation},
        {"t1_2", "test_next_15smooth_len_boundaries", test_next_15smooth_len_boundaries},
        {"t1_2", "test_ntt_15smooth_all_radices_parity", test_ntt_15smooth_all_radices_parity},
        {"t1_2", "test_ntt_24t_scaling_and_determinism", test_ntt_24t_scaling_and_determinism},
        {"t1_3", "test_sha256_nist_and_fibc_golden", test_sha256_nist_and_fibc_golden},
        {"t1_3", "test_sci61_guards_and_decade_boundary", test_sci61_guards_and_decade_boundary},
        {"t1_3", "test_merkle_rfc6962_right_promotion", test_merkle_rfc6962_right_promotion},
        {"t1_4", "test_takahashi_v3_no_underflow_m1_to_1024", test_takahashi_v3_no_underflow_m1_to_1024},
        {"t1_4", "test_takahashi_7_golden_sha256_and_challenge", test_takahashi_7_golden_sha256_and_challenge},
        {"t1_4", "test_mul_ram_toom_f1m_small_leaf", test_mul_ram_toom_f1m_small_leaf},
        {"t1_4", "test_dag_execution_list_e10", test_dag_execution_list_e10},
        {"t1_4", "test_single_pass_e02_and_fault_detection", test_single_pass_e02_and_fault_detection},
        {"t1_5", "test_cpu_worker_ipc_v4_calc_and_list", test_cpu_worker_ipc_v4_calc_and_list},
        {"t1_5", "test_cpu_worker_ipc_v4_rejects_malformed_and_oversized", test_cpu_worker_ipc_v4_rejects_malformed_and_oversized},
        {"t1_5", "test_worker_d08_cleanup_on_error_and_sigterm", test_worker_d08_cleanup_on_error_and_sigterm},
        {"t2_1", "test_slab_io_uring_and_buffered_fallback_parity", test_slab_io_uring_and_buffered_fallback_parity},
        {"t2_1", "test_slab_direct_pread_pool_o_direct_and_tsan", test_slab_direct_pread_pool_o_direct_and_tsan},
        {"t2_1", "test_slab_o_direct_einval_fallback", test_slab_o_direct_einval_fallback},
        {"t2_1", "test_slab_punch_hole_4mib_zero_blocks", test_slab_punch_hole_4mib_zero_blocks},
        {"t2_1", "test_slab_null_tracker_distinct_ids", test_slab_null_tracker_distinct_ids},
        {"t2_1", "test_slab_raii_and_sigterm_zero_residual", test_slab_raii_and_sigterm_zero_residual},
        {"t2_2", "test_ooc_primitives_multi_window_boundaries", test_ooc_primitives_multi_window_boundaries},
        {"t2_2", "test_div_exact_odd_mag_all_six_divisors", test_div_exact_odd_mag_all_six_divisors},
        {"t2_2", "test_div_exact_odd_fault_injection_rejected", test_div_exact_odd_fault_injection_rejected},
        {"t2_2", "test_signed_slab_negative_rejected", test_signed_slab_negative_rejected},
        {"t2_3", "test_toom_matrices_vandermonde_exact", test_toom_matrices_vandermonde_exact},
        {"t2_3", "test_ooc_toom_m2a_bitexact_all_arities", test_ooc_toom_m2a_bitexact_all_arities},
        {"t2_3", "test_ooc_toom_peak_disk_bounds", test_ooc_toom_peak_disk_bounds},
        {"t2_3", "test_toom_descending_arity_beats_ascending", test_toom_descending_arity_beats_ascending},
        {"t2_3", "test_ooc_bin_equals_sci_peak", test_ooc_bin_equals_sci_peak},
        {"t2_4", "test_ooc_sb2x2_and_sb3x3_bitexact", test_ooc_sb2x2_and_sb3x3_bitexact},
        {"t2_4", "test_ooc_sb2x2_compact_peak", test_ooc_sb2x2_compact_peak},
        {"t2_4", "test_sb2x2_readonly_inputs_preserved", test_sb2x2_readonly_inputs_preserved},
        {"t2_5", "test_solve_optimal_toom_chain_matches_go_and_prd", test_solve_optimal_toom_chain_matches_go_and_prd},
        {"t2_6", "test_sha256_shani_scalar_parity_and_vectors", test_sha256_shani_scalar_parity_and_vectors},
        {"t2_6", "test_sha256_shani_throughput_sanity", test_sha256_shani_throughput_sanity},
        {"t2_7", "test_checkpoint_write_interrupt_resume_and_autopurge", test_checkpoint_write_interrupt_resume_and_autopurge},
        {"t2_7", "test_checkpoint_keep_checkpoints_optin", test_checkpoint_keep_checkpoints_optin},
        {"t2_7", "test_checkpoint_policies_quarter_all_and_lock", test_checkpoint_policies_quarter_all_and_lock},
        {"t2_7", "test_checkpoint_resume_rejects_corrupt_and_symlink", test_checkpoint_resume_rejects_corrupt_and_symlink},
        {"t2_8", "test_r3_ooc_f1m_all_compact_modes_bin_and_ipc", test_r3_ooc_f1m_all_compact_modes_bin_and_ipc},
        {"t2_8", "test_r3_ooc_f1m_three_io_backends_and_jsonl_done", test_r3_ooc_f1m_three_io_backends_and_jsonl_done},
        {"t2_8", "test_parallel_fastmod_merkle_and_toom_perf_parity", test_parallel_fastmod_merkle_and_toom_perf_parity},
        {"t2_8", "test_p1_parallel_div_and_edge_coverage", test_p1_parallel_div_and_edge_coverage},
        {"j6_lucas", "test_lucas_bitlen_mod_pell_and_small_limbs", test_lucas_bitlen_mod_pell_and_small_limbs},
        {"j6_lucas", "test_lucas_and_pair_r2_and_dag", test_lucas_and_pair_r2_and_dag},
        {"j6_lucas", "test_lucas_and_pair_r3_ooc_and_ipc_v4", test_lucas_and_pair_r3_ooc_and_ipc_v4},
    };

    size_t ran = 0;
    try {
        for (const auto& tc : cases) {
            if (!filter.empty() && tc.group != filter && tc.name.find(filter) == std::string::npos) {
                continue;
            }
            tc.fn();
            std::cout << "[PASS] " << tc.group << "/" << tc.name << "\n";
            ++ran;
        }
    } catch (const std::exception& ex) {
        std::cerr << "[FAIL] " << ex.what() << "\n";
        return 1;
    }

    if (ran == 0) {
        std::cerr << "[FAIL] no test matched filter='" << filter << "'\n";
        return 1;
    }
    std::cout << "ALL " << (filter.empty() ? "tests" : filter) << " PASS (" << ran << " cases)\n";
    return 0;
}
