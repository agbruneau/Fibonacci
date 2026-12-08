#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/primes_ntt.cuh"
#include "../include/protocol.hpp"

#include <cuda_runtime.h>

#include <algorithm>
#include <cinttypes>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

namespace {

using fibcuda::ntt_u128_t;

void assert_true(bool cond, const char* msg) {
    if (!cond) {
        std::fprintf(stderr, "FAIL: %s\n", msg);
        std::exit(1);
    }
}

uint64_t splitmix64(uint64_t& state) {
    state += 0x9e3779b97f4a7c15ULL;
    uint64_t z = state;
    z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31);
}

ntt_u128_t crt_optimized(uint64_t r1, uint64_t r2) {
    uint64_t diff = (r1 >= r2) ? (r1 - r2) : (r1 + (fibcuda::P1 - r2));
    uint64_t k = fibcuda::ntt_mulmod_p1(diff, fibcuda::P2_INV_MOD_P1);
    return static_cast<ntt_u128_t>(r2) + static_cast<ntt_u128_t>(k) * static_cast<ntt_u128_t>(fibcuda::P2);
}

ntt_u128_t crt_canonical(uint64_t r1, uint64_t r2) {
    uint64_t r1_m2 = (r1 >= fibcuda::P2) ? (r1 - fibcuda::P2) : r1;
    uint64_t diff = (r2 >= r1_m2) ? (r2 - r1_m2) : (r2 + (fibcuda::P2 - r1_m2));
    uint64_t k = fibcuda::ntt_mulmod_p2(diff, fibcuda::P1_INV_MOD_P2);
    return static_cast<ntt_u128_t>(r1) + static_cast<ntt_u128_t>(k) * static_cast<ntt_u128_t>(fibcuda::P1);
}

void test_crt_variants_equivalence() {
    const uint64_t r1_vals[] = {0ULL, 1ULL, fibcuda::P2 - 1ULL, fibcuda::P2, fibcuda::P2 + 1ULL, fibcuda::P1 - 1ULL};
    const uint64_t r2_vals[] = {0ULL, 1ULL, fibcuda::P2 - 2ULL, fibcuda::P2 - 1ULL};

    bool saw_r1_ge_p2 = false;
    for (uint64_t r1 : r1_vals) {
        if (r1 >= fibcuda::P2) {
            saw_r1_ge_p2 = true;
        }
        for (uint64_t r2 : r2_vals) {
            ntt_u128_t x_opt = crt_optimized(r1, r2);
            ntt_u128_t x_can = crt_canonical(r1, r2);
            assert_true(x_opt == x_can, "CRT optimized vs canonical mismatch");
            assert_true(x_opt < fibcuda::CRT_PRODUCT_P, "CRT result >= P1*P2");
            assert_true(static_cast<uint64_t>(x_opt % fibcuda::P1) == r1, "CRT x % P1 != r1");
            assert_true(static_cast<uint64_t>(x_opt % fibcuda::P2) == r2, "CRT x % P2 != r2");
        }
    }
    assert_true(saw_r1_ge_p2, "must exercise r1 >= P2 branch");

    const ntt_u128_t x_edges[] = {
        0,
        1,
        static_cast<ntt_u128_t>(fibcuda::P2) - 1,
        static_cast<ntt_u128_t>(fibcuda::P2),
        static_cast<ntt_u128_t>(fibcuda::P1) - 1,
        static_cast<ntt_u128_t>(fibcuda::P1),
        fibcuda::CRT_PRODUCT_P - 1
    };
    for (ntt_u128_t x : x_edges) {
        uint64_t r1 = static_cast<uint64_t>(x % fibcuda::P1);
        uint64_t r2 = static_cast<uint64_t>(x % fibcuda::P2);
        assert_true(crt_optimized(r1, r2) == x, "CRT edge opt != x");
        assert_true(crt_canonical(r1, r2) == x, "CRT edge can != x");
    }

    uint64_t rng = 0x9876543210fedcbaULL;
    for (int i = 0; i < 10000; ++i) {
        ntt_u128_t hi = splitmix64(rng);
        ntt_u128_t lo = splitmix64(rng);
        ntt_u128_t x = ((hi << 64) | lo) % fibcuda::CRT_PRODUCT_P;
        uint64_t r1 = static_cast<uint64_t>(x % fibcuda::P1);
        uint64_t r2 = static_cast<uint64_t>(x % fibcuda::P2);
        ntt_u128_t x_opt = crt_optimized(r1, r2);
        ntt_u128_t x_can = crt_canonical(r1, r2);
        assert_true(x_opt == x && x_can == x, "10k CRT roundtrip");
    }
}

void test_carry_op_exhaustive_and_long_chain() {
    fibcuda::CarryOp op{};
    const uint8_t states[3] = {0x00u, 0x01u, 0x02u}; // Kill, Propagate, Generate

    for (uint8_t a : states) {
        for (uint8_t b : states) {
            for (uint8_t c : states) {
                uint8_t lhs = op(op(a, b), c);
                uint8_t rhs = op(a, op(b, c));
                assert_true(lhs == rhs, "CarryOp 27-triplet associativity failed");
            }
        }
    }
    assert_true(op(0x02u, 0x00u) == 0x00u, "CarryOp(G, K) must be K");
    assert_true(op(0x00u, 0x02u) == 0x02u, "CarryOp(K, G) must be G");
    assert_true(op(0x02u, 0x00u) != op(0x00u, 0x02u), "CarryOp must be non-commutative");

    // Multi-tile (> 3 * B_tile = 768) carry ripple across 850 words of 0xFFFFFFFFFFFFULL:
    // Construct operand A such that A^2 produces a long carry chain across 4 tiles (N = 1024).
    // Also test ntt_crt_carry_host_resolve directly with 850 consecutive propagate words (2^48 - 1)
    // triggered by a single Generate at word 0 across 4 x 256-word tiles (N = 1024).
    constexpr size_t kN = 1024;
    std::vector<uint64_t> r1(kN, 0ULL), r2(kN, 0ULL);
    // Word 0: x_0 = 2^48 (triggers carry +1 into word 1 via hi_0 = 1).
    r1[0] = (1ULL << 48);
    r2[0] = (1ULL << 48);
    // Words 1..850: x_i = 2^48 - 1 (all propagate across tiles 0, 1, 2, 3).
    for (size_t i = 1; i <= 850; ++i) {
        r1[i] = fibcuda::NTT_WORD_MASK;
        r2[i] = fibcuda::NTT_WORD_MASK;
    }
    std::vector<uint64_t> words;
    int final_carry = -1;
    fibcuda::ntt_crt_carry_host_resolve(r1.data(), r2.data(), kN, words, final_carry);
    assert_true(final_carry == 0, "multi-tile carry chain final_carry == 0");
    for (size_t i = 0; i <= 850; ++i) {
        assert_true(words[i] == 0ULL, "multi-tile carry ripple zeroed word");
    }
    assert_true(words[851] == 1ULL, "multi-tile carry ripple terminated at word 851");
    for (size_t i = 852; i < kN; ++i) {
        assert_true(words[i] == 0ULL, "tail must stay zero");
    }

    // End-to-end host NTT squaring + CRT + CarryOp + 48->64 pack on > 800 48-bit words (N = 2048).
    constexpr uint64_t kWords = 820ULL;
    constexpr uint64_t kBitlen = kWords * 48ULL - 5ULL;
    size_t n_limbs = static_cast<size_t>((kBitlen - 1ULL) / 64ULL + 1ULL);
    std::vector<uint64_t> in_limbs(n_limbs);
    uint64_t rng = 0x3141592653589793ULL;
    for (size_t i = 0; i < n_limbs; ++i) {
        in_limbs[i] = splitmix64(rng);
    }
    in_limbs.back() &= ((kBitlen % 64ULL == 0ULL) ? ~0ULL : ((1ULL << (kBitlen % 64ULL)) - 1ULL));
    if (in_limbs.back() == 0ULL) {
        in_limbs.back() = 1ULL;
    }

    uint64_t n_fft = fibcuda::ntt_next_pow2_len(fibcuda::ntt_num_words_48(kBitlen));
    assert_true(n_fft == 2048ULL, "820 48-bit words require N_fft = 2048");
    std::vector<uint64_t> buf1(static_cast<size_t>(n_fft), 0ULL);
    std::vector<uint64_t> buf2(static_cast<size_t>(n_fft), 0ULL);
    fibcuda::ntt_unpack_64to48_host(in_limbs.data(), in_limbs.size(), kBitlen, n_fft, buf1.data());
    std::copy(buf1.begin(), buf1.end(), buf2.begin());

    fibcuda::ntt_4step_forward_host(buf1.data(), n_fft, 0, true);
    fibcuda::ntt_4step_inverse_host(buf1.data(), n_fft, 0, false);
    fibcuda::ntt_4step_forward_host(buf2.data(), n_fft, 1, true);
    fibcuda::ntt_4step_inverse_host(buf2.data(), n_fft, 1, false);

    std::vector<uint64_t> sq_words;
    int fc = -1;
    fibcuda::ntt_crt_carry_host_resolve(buf1.data(), buf2.data(), static_cast<size_t>(n_fft), sq_words, fc);
    assert_true(fc == 0, "multi-tile NTT squaring final carry == 0");

    std::vector<uint64_t> sq_limbs;
    fibcuda::ntt_pack_48to64_host(sq_words.data(), sq_words.size(), sq_limbs);

    // Compare against independent schoolbook squaring.
    std::vector<uint64_t> want_sq(2 * in_limbs.size(), 0ULL);
    for (size_t i = 0; i < in_limbs.size(); ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < in_limbs.size(); ++j) {
            ntt_u128_t cur = static_cast<ntt_u128_t>(in_limbs[i]) * in_limbs[j] + want_sq[i + j] + carry;
            want_sq[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        want_sq[i + in_limbs.size()] += carry;
    }
    while (!want_sq.empty() && want_sq.back() == 0ULL) {
        want_sq.pop_back();
    }
    assert_true(sq_limbs == want_sq, "820-word NTT+CRT+CarryOp squaring vs schoolbook");
}

std::vector<uint64_t> host_ref_mul(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
    if (a.empty() || b.empty()) {
        return {};
    }
    std::vector<uint64_t> r(a.size() + b.size(), 0ULL);
    for (size_t i = 0; i < a.size(); ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < b.size(); ++j) {
            ntt_u128_t cur = static_cast<ntt_u128_t>(a[i]) * b[j] + r[i + j] + carry;
            r[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        r[i + b.size()] += carry;
    }
    while (!r.empty() && r.back() == 0ULL) {
        r.pop_back();
    }
    return r;
}

void test_takahashi_linear_pm2_and_sc0() {
    // 1) Test c=0 (k=2 -> F(2)=1, F(1)=1 -> a=1, c=0? Wait: a=F(k), c=F(k-1) -> at k=1, a=1, c=0!)
    // k = 1 (odd -> -2): F(1)=1, F(0)=0 -> S_a=1, S_c=0: F(1)=1, F(3)=4*1 - 0 - 2 = 2, F(2)=1.
    std::vector<uint64_t> a1{1ULL}, c1{};
    std::vector<uint64_t> sa1 = host_ref_mul(a1, a1), sc1 = host_ref_mul(c1, c1);
    std::vector<uint64_t> an, cn;
    assert_true(fibcuda::ntt_takahashi_linear_host(sa1, sc1, 1, 0, an, cn) == 0, "tak k=1 bit=0");
    assert_true(an.size() == 1 && an[0] == 1ULL && cn.size() == 1 && cn[0] == 1ULL, "tak k=1 -> F(2)=1,F(1)=1");
    assert_true(fibcuda::ntt_takahashi_linear_host(sa1, sc1, 1, 1, an, cn) == 0, "tak k=1 bit=1");
    assert_true(an.size() == 1 && an[0] == 2ULL && cn.size() == 1 && cn[0] == 1ULL, "tak k=1 -> F(3)=2,F(2)=1");

    // 2) Test c=1, even k (k=2 -> F(2)=1, F(1)=1 -> a=1, c=1, s=0 -> +2):
    // S_a=1, S_c=1 -> F(3)=2, F(5)=4*1 - 1 + 2 = 5, F(4)=3.
    std::vector<uint64_t> sa2{1ULL}, sc2{1ULL};
    assert_true(fibcuda::ntt_takahashi_linear_host(sa2, sc2, 0, 0, an, cn) == 0, "tak k=2 bit=0");
    assert_true(an.size() == 1 && an[0] == 3ULL && cn.size() == 1 && cn[0] == 2ULL, "tak k=2 -> F(4)=3,F(3)=2");
    assert_true(fibcuda::ntt_takahashi_linear_host(sa2, sc2, 0, 1, an, cn) == 0, "tak k=2 bit=1");
    assert_true(an.size() == 1 && an[0] == 5ULL && cn.size() == 1 && cn[0] == 3ULL, "tak k=2 -> F(5)=5,F(4)=3");

    // 3) Test exact odd-k (-2) case with S_c[0] = 0xFFFFFFFFFFFFFFF9ULL (~S_c[0] = 6):
    // sqrt mod 2^64 of 0xFFFFFFFFFFFFFFF9ULL is c = 0x19b4bb639c98c0b5ULL.
    const std::vector<uint64_t> c_f9{0x19b4bb639c98c0b5ULL};
    const std::vector<uint64_t> a_f9{0x19b4bb639c98c0b6ULL, 0x0000000100000000ULL};
    std::vector<uint64_t> sc_f9 = host_ref_mul(c_f9, c_f9);
    std::vector<uint64_t> sa_f9 = host_ref_mul(a_f9, a_f9);
    assert_true(!sc_f9.empty() && sc_f9[0] == 0xFFFFFFFFFFFFFFF9ULL, "S_c[0] must equal 0xFFFFFFFFFFFFFFF9ULL");
    assert_true((~sc_f9[0]) == 6ULL, "~S_c[0] must equal 6");
    assert_true(fibcuda::ntt_takahashi_linear_host(sa_f9, sc_f9, 1, 1, an, cn) == 0, "tak S_c[0]=0x...F9 odd k");

    // Independent verification: F(2k+1) = 4*S_a - S_c - 2, F(2k-1) = S_a + S_c, F(2k) = F(2k+1) - F(2k-1).
    // Check mod 2^64 and mod INTERNAL_CHECK_PRIME:
    uint64_t p = fibcuda::INTERNAL_CHECK_PRIME;
    uint64_t sa_m = fibcuda::reduce_limbs_mod_u64(sa_f9.data(), sa_f9.size(), p);
    uint64_t sc_m = fibcuda::reduce_limbs_mod_u64(sc_f9.data(), sc_f9.size(), p);
    uint64_t want_f2kp1_m = ((4ULL * sa_m) % p + p - sc_m + p - 2ULL) % p;
    uint64_t want_f2km1_m = (sa_m + sc_m) % p;
    uint64_t want_f2k_m = (want_f2kp1_m + p - want_f2km1_m) % p;
    assert_true(fibcuda::reduce_limbs_mod_u64(an.data(), an.size(), p) == want_f2kp1_m, "S_c[0]=0x...F9 F(2k+1) mod p");
    assert_true(fibcuda::reduce_limbs_mod_u64(cn.data(), cn.size(), p) == want_f2k_m, "S_c[0]=0x...F9 F(2k) mod p");
}

void test_fault_injection_doubling_ok() {
    // Normal multi-limb Takahashi host run -> doubling_ok == true, exit_code == 0.
    fibcuda::NttComputeResult ok_res = fibcuda::run_takahashi_host_only_for_test(1000ULL, false);
    assert_true(ok_res.exit_code == 0 && ok_res.doubling_ok, "F(1000) normal run must pass doubling_ok");
    char top18[19];
    assert_true(fibcuda::compute_top18(ok_res.fn.data(), ok_res.fn.size(), ok_res.bitlen, top18), "F(1000) top18");
    assert_true(std::strcmp(top18, "434665576869374564") == 0, "F(1000) top18 check");
    char mod18[19];
    fibcuda::compute_mod10e18(ok_res.fn.data(), ok_res.fn.size(), mod18);
    assert_true(std::strcmp(mod18, "137795166849228875") == 0, "F(1000) mod10e18 check");

    // Injected fault in final S_a -> doubling_ok == false -> exit_code == 3.
    fibcuda::NttComputeResult bad_res = fibcuda::run_takahashi_host_only_for_test(1000ULL, true);
    assert_true(!bad_res.doubling_ok && bad_res.exit_code == 3, "injected fault must yield doubling_ok=false and exit 3");
}

void test_vram_table_and_oom_refusal() {
    // Verify V_alloc,ntt formula against all 6 rows of PRD 3.4 table.
    struct PrdRow {
        uint64_t n;
        uint64_t n_fft;
        double expected_gb;
    };
    const PrdRow rows[] = {
        {10000000000ULL,  1ULL << 28, 5.62},
        {70000000000ULL,  1ULL << 30, 26.37},
        {100000000000ULL, 1ULL << 31, 47.53},
        {148000000000ULL, 1ULL << 31, 53.78},
        {190000000000ULL, 3ULL << 30, 76.50},
        {222700000000ULL, 3ULL << 30, 80.76}
    };

    constexpr size_t kStubCubTemp = 262144;
    for (const auto& r : rows) {
        uint64_t bits = fibcuda::estimate_fib_bitlen(r.n);
        uint64_t limbs = (bits - 1ULL) / 64ULL + 1ULL;
        uint64_t s_bytes = limbs * 8ULL;
        uint64_t tw_bytes = fibcuda::ntt_twiddle_bytes(r.n_fft);
        uint64_t v_alloc = fibcuda::ntt_vram_alloc_bytes(r.n_fft, s_bytes, tw_bytes, kStubCubTemp);
        double got_gb = static_cast<double>(v_alloc) / 1e9;
        assert_true(std::fabs(got_gb - r.expected_gb) < 0.10, "V_alloc,ntt vs PRD 3.4 table");
    }

    // Budget checks (no double-counting V_guard = 1 GiB):
    uint64_t v_1e10 = fibcuda::ntt_vram_alloc_bytes(
        1ULL << 28, ((fibcuda::estimate_fib_bitlen(10000000000ULL) - 1ULL) / 64ULL + 1ULL) * 8ULL,
        fibcuda::ntt_twiddle_bytes(1ULL << 28), kStubCubTemp);
    uint64_t v_7e10 = fibcuda::ntt_vram_alloc_bytes(
        1ULL << 30, ((fibcuda::estimate_fib_bitlen(70000000000ULL) - 1ULL) / 64ULL + 1ULL) * 8ULL,
        fibcuda::ntt_twiddle_bytes(1ULL << 30), kStubCubTemp);
    uint64_t v_2227e11 = fibcuda::ntt_vram_alloc_bytes(
        3ULL << 30, ((fibcuda::estimate_fib_bitlen(222700000000ULL) - 1ULL) / 64ULL + 1ULL) * 8ULL,
        fibcuda::ntt_twiddle_bytes(3ULL << 30), kStubCubTemp);

    const uint64_t t4_free = 15ULL * (1ULL << 30);
    const uint64_t a100_80_free = 79ULL * (1ULL << 30);
    const uint64_t g4_96_free = 95ULL * (1ULL << 30);

    assert_true(fibcuda::ntt_vram_fits(v_1e10, t4_free), "10^10 fits T4 15 GiB");
    assert_true(!fibcuda::ntt_vram_fits(v_7e10, t4_free), "7e10 must fail OOM on T4 15 GiB");
    assert_true(!fibcuda::ntt_vram_fits(v_2227e11, a100_80_free), "2.227e11 must fail OOM on 80 GB");
    assert_true(fibcuda::ntt_vram_fits(v_2227e11, g4_96_free), "2.227e11 fits G4 96 GB");
    assert_true(!fibcuda::ntt_vram_fits(1ULL, fibcuda::VRAM_GUARD_BYTES), "V_guard boundary refusal");

    uint64_t max_t4 = fibcuda::ntt_max_supported_n_for_vram(t4_free, kStubCubTemp);
    assert_true(max_t4 >= 10000000000ULL && max_t4 < 70000000000ULL, "max_supported_n on T4 in [1e10, 7e10)");
}

void test_noncommutative_tile_reduce_256() {
    // Tile pattern [P, G, K, P*253] (e.g. m_len % 256 == 3 with INIT_CARRY tail padding).
    uint8_t ops[256];
    ops[0] = 0x01u; // P
    ops[1] = 0x02u; // G
    ops[2] = 0x00u; // K
    for (uint32_t i = 3u; i < 256u; ++i) {
        ops[i] = 0x01u; // P
    }

    fibcuda::CarryOp op{};
    uint8_t want = fibcuda::INIT_CARRY;
    for (uint32_t i = 0u; i < 256u; ++i) {
        want = op(want, ops[i]);
    }
    assert_true(want == 0x00u, "sequential [P,G,K,P*253] must equal K (0x00)");

    for (uint32_t s = fibcuda::carry_reduce_first_stride();
         !fibcuda::carry_reduce_done(s);
         s = fibcuda::carry_reduce_next_stride(s)) {
        for (uint32_t tid = 0u; tid < 256u; ++tid) {
            fibcuda::carry_reduce_combine_at(ops, tid, s);
        }
    }
    assert_true(ops[0] == want, "shared 256-elem tile CarryOp reduction must preserve non-commutative order (K=0x00)");
}

void test_reduce_mod_pint_multiwrap() {
    uint64_t rng = 0x4242424242424242ULL;
    // Exhaustive check of 2^(3*tid) rotation mod (2^61 - 1) across all tid in [0, 255].
    for (uint32_t tid = 0u; tid < 256u; ++tid) {
        uint64_t p8 = fibcuda::powmod_u64(8ULL, tid, fibcuda::P_INT_MOD);
        const uint64_t samples[4] = {0ULL, 1ULL, fibcuda::P_INT_MOD - 1ULL, splitmix64(rng)};
        for (uint64_t raw : samples) {
            uint64_t v = raw % fibcuda::P_INT_MOD;
            uint64_t want_rot = fibcuda::mulmod_u64(v, p8, fibcuda::P_INT_MOD);
            uint64_t got_rot = fibcuda::ntt_pint_mul_pow8(v, tid);
            assert_true(got_rot == want_rot && got_rot < fibcuda::P_INT_MOD, "ntt_pint_mul_pow8 mismatch");
        }
    }
    for (size_t len : {size_t{64}, size_t{5424}}) {
        std::vector<uint64_t> limbs(len);
        for (size_t i = 0; i < len; ++i) {
            limbs[i] = splitmix64(rng);
        }
        uint64_t want = fibcuda::reduce_limbs_mod_u64(limbs.data(), limbs.size(), fibcuda::P_INT_MOD);
        uint64_t got = fibcuda::ntt_reduce_mod_pint_host_impl(limbs.data(), limbs.size());
        assert_true(got == want, "multi-wrap mod (2^61 - 1) reduction mismatch vs sequential Horner");
    }
}

void test_midloop_vram_no_double_15x() {
    // Regression: n = 3.7e10 on T4 15 GiB during c^2 when n_fft_c <= n_fft_a and active operands ~= 1.5*S.
    constexpr uint64_t n = 37000000000ULL;
    constexpr size_t kCubTemp = 262144;
    uint64_t bits = fibcuda::estimate_fib_bitlen(n);
    uint64_t s_final = ((bits - 1ULL) / 64ULL + 1ULL) * 8ULL;
    uint64_t n_fft = fibcuda::ntt_next_pow2_len(fibcuda::ntt_num_words_48((bits / 2ULL) + 64ULL));
    uint64_t tw_bytes = fibcuda::ntt_twiddle_bytes(n_fft);
    uint64_t active_c2_pool = (3ULL * s_final + 1ULL) / 2ULL; // S_a (~S) + c (~0.5*S)
    constexpr uint64_t t4_free = 15ULL * (1ULL << 30);

    uint64_t req = fibcuda::ntt_midloop_vram_req_bytes(n_fft, s_final, active_c2_pool, tw_bytes, kCubTemp);
    assert_true(fibcuda::ntt_vram_fits(req, t4_free),
                "n=3.7e10 on T4 15 GiB mid-loop c^2 check must fit without 1.5x double counting");
}

int run_gpu_crt_tests() {
    int dev_count = 0;
    cudaError_t err = cudaGetDeviceCount(&dev_count);
    if (err != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr, "test_crt_carry: no CUDA GPU available (%s)\n",
                     (err != cudaSuccess) ? cudaGetErrorString(err) : "device count = 0");
        return 4;
    }

    // 1. Multi-tile GPU CRT squaring parity on > 800 48-bit words.
    std::vector<uint64_t> a(650, 0x0123456789abcdefULL);
    std::vector<uint64_t> got_sq;
    assert_true(fibcuda::ntt_square_limbs_gpu(a, got_sq) == 0, "ntt_square_limbs_gpu");
    std::vector<uint64_t> want_sq = host_ref_mul(a, a);
    assert_true(got_sq == want_sq, "GPU multi-tile CRT+CarryOp squaring vs schoolbook");

    // 2. Full GPU Takahashi run on F(1,000,000) (exits 100k-bit host warmup onto GPU!).
    fibcuda::NttComputeResult res = fibcuda::run_takahashi_ntt(1000000ULL);
    assert_true(res.exit_code == 0 && res.doubling_ok, "GPU F(1000000) ok");
    assert_true(res.bitlen == 694241ULL && res.fn.size() == 10848u, "F(1000000) dimensions");
    char top18[19];
    assert_true(fibcuda::compute_top18(res.fn.data(), res.fn.size(), res.bitlen, top18), "F(1000000) top18");
    assert_true(std::strcmp(top18, "195328212870775773") == 0, "F(1000000) top18_digits");

    // 3. GPU fault injection -> doubling_ok == false -> exit_code == 3.
    fibcuda::NttComputeResult bad_res = fibcuda::run_takahashi_ntt_ex(1000000ULL, true);
    assert_true(!bad_res.doubling_ok && bad_res.exit_code == 3, "GPU fault injection -> exit 3");

    // 4. GPU batched 8-prime reduction, MOD18 reduction, P_INT reduction, norm-len tail + fallback,
    //    and double-buffered pinned SHA-256 + FIBC export parity (exercising >65536 limbs!).
    {
        constexpr size_t kBigLimbs = 70000u;
        std::vector<uint64_t> big(kBigLimbs + 128u, 0ULL); // 128 trailing zeros force fallback GPU scan!
        uint64_t rng = 0xfeedbeef12345678ULL;
        for (size_t i = 0; i < kBigLimbs; ++i) {
            big[i] = splitmix64(rng);
        }
        big[kBigLimbs - 1u] |= (1ULL << 60); // ensure non-zero top limb at index kBigLimbs - 1

        uint64_t* d_big = nullptr;
        uint64_t* d_scratch = nullptr;
        unsigned long long* d_scalar = nullptr;
        assert_true(cudaMalloc(&d_big, big.size() * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_big");
        assert_true(cudaMalloc(&d_scratch, 4096u * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_scratch");
        assert_true(cudaMalloc(&d_scalar, sizeof(unsigned long long)) == cudaSuccess, "cudaMalloc d_scalar");
        assert_true(cudaMemcpy(d_big, big.data(), big.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D d_big");

        // Fallback GPU scan (> 64 trailing zeros).
        uint64_t got_len = 0ULL, got_top = 0ULL;
        assert_true(fibcuda::gpu_find_norm_len_and_top(d_big, big.size(), d_scalar, got_len, got_top) == 0,
                    "gpu_find_norm_len_and_top fallback");
        assert_true(got_len == kBigLimbs && got_top == big[kBigLimbs - 1u], "fallback norm_len & top_limb exact");

        // Tail short-circuit scan (<= 64 trailing zeros).
        uint64_t got_len2 = 0ULL, got_top2 = 0ULL;
        assert_true(fibcuda::gpu_find_norm_len_and_top(d_big, kBigLimbs + 10u, d_scalar, got_len2, got_top2) == 0,
                    "gpu_find_norm_len_and_top tail fast path");
        assert_true(got_len2 == kBigLimbs && got_top2 == big[kBigLimbs - 1u], "tail norm_len & top_limb exact");

        // Batched 8-prime GPU reduction vs host reduce_limbs_mod_u64.
        static constexpr uint64_t test_primes[8] = {
            5764607523034235009ULL, 6123456789012345773ULL, 6891234567890123467ULL, 7234567890123456823ULL,
            7789012345678901279ULL, 8123456789012345743ULL, 8567890123456789067ULL, 9123456789012345697ULL
        };
        uint64_t gpu_batch[8]{};
        assert_true(fibcuda::gpu_reduce_mod_u64_batch8_dev(d_big, kBigLimbs, test_primes, d_scratch, 4096ULL, gpu_batch) == 0,
                    "gpu_reduce_mod_u64_batch8_dev");
        for (int p = 0; p < 8; ++p) {
            uint64_t want = fibcuda::reduce_limbs_mod_u64(big.data(), kBigLimbs, test_primes[p]);
            assert_true(gpu_batch[p] == want, "GPU batch8 mod p == host");
        }

        // GPU MOD18 reduction vs host compute_mod10e18.
        uint64_t gpu_mod18 = 0ULL;
        assert_true(fibcuda::gpu_reduce_mod_u64_dev(d_big, kBigLimbs, fibcuda::MOD18, d_scratch, 4096ULL, gpu_mod18) == 0,
                    "gpu_reduce_mod_u64_dev MOD18");
        char gpu_m18_str[19], host_m18_str[19];
        std::snprintf(gpu_m18_str, sizeof(gpu_m18_str), "%018" PRIu64, gpu_mod18);
        fibcuda::compute_mod10e18(big.data(), kBigLimbs, host_m18_str);
        assert_true(std::strcmp(gpu_m18_str, host_m18_str) == 0, "GPU MOD18 == host compute_mod10e18");

        // GPU P_INT reduction vs host reduce_limbs_mod_u64.
        uint64_t gpu_pint = 0ULL;
        assert_true(fibcuda::gpu_reduce_mod_pint_dev(d_big, kBigLimbs, d_scratch, 4096ULL, gpu_pint) == 0,
                    "gpu_reduce_mod_pint_dev");
        uint64_t host_pint = fibcuda::reduce_limbs_mod_u64(big.data(), kBigLimbs, fibcuda::P_INT_MOD);
        assert_true(gpu_pint == host_pint, "GPU P_INT == host");

        // Double-buffered pinned SHA-256 parity vs host compute_fibc_sha256.
        uint64_t big_bl = fibcuda::limbs_bitlen(big.data(), kBigLimbs);
        char sha_gpu[65], sha_host[65];
        assert_true(fibcuda::gpu_stream_sha256_pinned(d_big, 7000000ULL, big_bl, kBigLimbs, sha_gpu),
                    "gpu_stream_sha256_pinned");
        assert_true(fibcuda::compute_fibc_sha256(7000000ULL, big_bl, big.data(), kBigLimbs, sha_host),
                    "compute_fibc_sha256 host");
        assert_true(std::strcmp(sha_gpu, sha_host) == 0, "pinned async SHA-256 == host SHA-256");

        // Double-buffered pinned FIBC export parity (raw & zstd) vs host write_fibc_file.
        char p_gpu[] = "/tmp/fibcuda_pinned_gpu_XXXXXX";
        char p_host[] = "/tmp/fibcuda_pinned_host_XXXXXX";
        int fd1 = mkstemp(p_gpu);
        int fd2 = mkstemp(p_host);
        assert_true(fd1 >= 0 && fd2 >= 0, "mkstemp pinned export");
        close(fd1);
        close(fd2);
        auto read_bytes = [](const char* path) -> std::vector<uint8_t> {
            FILE* fp = std::fopen(path, "rb");
            assert_true(fp != nullptr, "open export");
            std::fseek(fp, 0, SEEK_END);
            long sz = std::ftell(fp);
            std::fseek(fp, 0, SEEK_SET);
            std::vector<uint8_t> out(static_cast<size_t>(sz));
            assert_true(sz > 0 && std::fread(out.data(), 1, static_cast<size_t>(sz), fp) == static_cast<size_t>(sz), "read export");
            std::fclose(fp);
            return out;
        };
        assert_true(fibcuda::gpu_stream_write_fibc_pinned(p_gpu, d_big, 7000000ULL, big_bl, kBigLimbs, false),
                    "pinned raw export");
        assert_true(fibcuda::write_fibc_file(p_host, 7000000ULL, big_bl, big.data(), kBigLimbs, false),
                    "host raw export");
        assert_true(read_bytes(p_gpu) == read_bytes(p_host), "pinned raw export == host raw export");
        assert_true(fibcuda::gpu_stream_write_fibc_pinned(p_gpu, d_big, 7000000ULL, big_bl, kBigLimbs, true),
                    "pinned zstd export");
        assert_true(fibcuda::write_fibc_file(p_host, 7000000ULL, big_bl, big.data(), kBigLimbs, true),
                    "host zstd export");
        assert_true(read_bytes(p_gpu) == read_bytes(p_host), "pinned zstd export == host zstd export");
        unlink(p_gpu);
        unlink(p_host);

        cudaFree(d_big);
        cudaFree(d_scratch);
        cudaFree(d_scalar);
    }

    std::printf("PASS: all cuda-ntt CRT/Carry GPU tests\n");
    return 0;
}

} // namespace

int main(int argc, char** argv) {
    if (argc > 1 && std::strcmp(argv[1], "--gpu") == 0) {
        return run_gpu_crt_tests();
    }

    test_crt_variants_equivalence();
    test_carry_op_exhaustive_and_long_chain();
    test_takahashi_linear_pm2_and_sc0();
    test_fault_injection_doubling_ok();
    test_vram_table_and_oom_refusal();
    test_noncommutative_tile_reduce_256();
    test_reduce_mod_pint_multiwrap();
    test_midloop_vram_no_double_15x();
    std::printf("PASS: all cuda-ntt CRT/Carry host tests (0 CU)\n");
    return 0;
}
