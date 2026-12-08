#include "../include/primes_ntt.cuh"

#include <cuda_runtime.h>

#include <algorithm>
#include <cinttypes>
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

// Independent __uint128_t reference oracles (non-tautological).
uint64_t oracle_mulmod(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b)) % mod);
}

uint64_t oracle_addmod(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) + static_cast<ntt_u128_t>(b)) % mod);
}

uint64_t oracle_submod(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) + mod - b) % mod);
}

uint64_t oracle_powmod(uint64_t base, uint64_t exp, uint64_t mod) {
    uint64_t res = 1ULL;
    uint64_t cur = base % mod;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            res = oracle_mulmod(res, cur, mod);
        }
        cur = oracle_mulmod(cur, cur, mod);
        exp >>= 1;
    }
    return res;
}

uint64_t crt_reconstruct_optimized(uint64_t r1, uint64_t r2, ntt_u128_t& out_x) {
    uint64_t diff = (r1 >= r2) ? (r1 - r2) : (r1 + fibcuda::P1 - r2);
    uint64_t k = fibcuda::ntt_mulmod_p1(diff, fibcuda::P2_INV_MOD_P1);
    out_x = static_cast<ntt_u128_t>(r2) + static_cast<ntt_u128_t>(k) * fibcuda::P2;
    return k;
}

void test_arithmetic_and_boundaries() {
    for (int prime_idx = 0; prime_idx < 2; ++prime_idx) {
        uint64_t mod = fibcuda::ntt_prime_of(prime_idx);
        const uint64_t bounds[] = {
            0ULL,
            1ULL,
            2ULL,
            (1ULL << 32) - 1ULL,
            1ULL << 32,
            (1ULL << 32) + 1ULL,
            (1ULL << 34) - 1ULL,
            1ULL << 34,
            (1ULL << 34) + 1ULL,
            (1ULL << 63) - 1ULL,
            1ULL << 63,
            mod - (1ULL << 35),
            mod - 2ULL,
            mod - 1ULL
        };

        for (uint64_t a : bounds) {
            assert_true(a < mod, "boundary value < mod");
            for (uint64_t b : bounds) {
                uint64_t got_mul = fibcuda::ntt_mulmod(a, b, prime_idx);
                uint64_t want_mul = oracle_mulmod(a, b, mod);
                assert_true(got_mul < mod && got_mul == want_mul, "boundary mulmod mismatch");

                uint64_t got_add = fibcuda::ntt_addmod(a, b, mod);
                uint64_t want_add = oracle_addmod(a, b, mod);
                assert_true(got_add < mod && got_add == want_add, "boundary addmod mismatch");

                uint64_t got_sub = fibcuda::ntt_submod(a, b, mod);
                uint64_t want_sub = oracle_submod(a, b, mod);
                assert_true(got_sub < mod && got_sub == want_sub, "boundary submod mismatch");
            }
        }

        // Verify explicit p2 3-pass folding witnesses that exercise hi2 > 0, hi3 == 1, and res >= P2.
        if (prime_idx == 1) {
            struct P2Witness {
                uint64_t a;
                uint64_t b;
                bool expect_hi3;
                bool expect_sub;
            };
            const P2Witness witnesses[] = {
                {0xfffffffc00000000ULL, 0xfffffff7fffffffdULL, true, false},   // hi2=15, hi3=1
                {0xfffffffc00000000ULL, 0xffffffc00000000bULL, true, false},   // hi2=15, hi3=1
                {0xfffffffbffffffffULL, 0xfffffffc00000000ULL, false, true},   // hi2=15, hi3=0, res>=P2
                {0xfffffffc00000000ULL, 0xfffffffc00000000ULL, false, true}    // (P2-1)^2 -> P2 + 1 -> 1
            };
            bool saw_hi2 = false;
            bool saw_hi3 = false;
            bool saw_sub = false;
            for (const auto& w : witnesses) {
                ntt_u128_t z0 = static_cast<ntt_u128_t>(w.a) * w.b;
                ntt_u128_t z1 = static_cast<uint64_t>(z0) + static_cast<ntt_u128_t>(static_cast<uint64_t>(z0 >> 64)) * fibcuda::EPS2;
                ntt_u128_t z2 = static_cast<uint64_t>(z1) + static_cast<ntt_u128_t>(static_cast<uint64_t>(z1 >> 64)) * fibcuda::EPS2;
                uint64_t hi2 = static_cast<uint64_t>(z2 >> 64);
                ntt_u128_t z3 = static_cast<uint64_t>(z2) + static_cast<ntt_u128_t>(hi2) * fibcuda::EPS2;
                uint64_t lo3 = static_cast<uint64_t>(z3);
                uint64_t hi3 = static_cast<uint64_t>(z3 >> 64);
                assert_true(hi2 > 0ULL, "p2 witness must exercise hi2 > 0");
                saw_hi2 = true;
                assert_true((hi3 == 1ULL) == w.expect_hi3, "p2 witness hi3 expectation mismatch");
                if (hi3 == 1ULL) {
                    saw_hi3 = true;
                }
                uint64_t pre_sub = lo3 + (hi3 ? fibcuda::EPS2 : 0ULL);
                assert_true((pre_sub >= fibcuda::P2) == w.expect_sub, "p2 witness final-sub expectation mismatch");
                if (pre_sub >= fibcuda::P2) {
                    saw_sub = true;
                }
                assert_true(fibcuda::ntt_mulmod_p2(w.a, w.b) == oracle_mulmod(w.a, w.b, fibcuda::P2),
                            "p2 high-value 3-pass fold mismatch");
            }
            assert_true(saw_hi2 && saw_hi3 && saw_sub, "must exercise pass 2, pass 3 carry, and final subtraction for p2");
        }

        // 100,000 deterministic pseudo-random pairs per prime.
        uint64_t rng = 0xdeadbeefcafebabeULL ^ static_cast<uint64_t>(prime_idx);
        for (int i = 0; i < 100000; ++i) {
            uint64_t a = splitmix64(rng) % mod;
            uint64_t b = splitmix64(rng) % mod;
            assert_true(fibcuda::ntt_mulmod(a, b, prime_idx) == oracle_mulmod(a, b, mod), "100k mulmod");
            assert_true(fibcuda::ntt_addmod(a, b, mod) == oracle_addmod(a, b, mod), "100k addmod");
            assert_true(fibcuda::ntt_submod(a, b, mod) == oracle_submod(a, b, mod), "100k submod");
        }
    }
}

void test_primitive_roots_and_crt() {
    // Check primitive root orders by complete factorization of p1 - 1 and p2 - 1.
    const uint64_t p1_factors[] = {2ULL, 3ULL, 5ULL, 17ULL, 257ULL, 65537ULL};
    assert_true(oracle_powmod(fibcuda::G1, fibcuda::P1 - 1ULL, fibcuda::P1) == 1ULL, "G1^(P1-1)==1");
    for (uint64_t q : p1_factors) {
        assert_true(oracle_powmod(fibcuda::G1, (fibcuda::P1 - 1ULL) / q, fibcuda::P1) != 1ULL, "G1 primitive root");
    }

    const uint64_t p2_factors[] = {2ULL, 3ULL, 7ULL, 11ULL, 31ULL, 151ULL, 331ULL};
    assert_true(oracle_powmod(fibcuda::G2, fibcuda::P2 - 1ULL, fibcuda::P2) == 1ULL, "G2^(P2-1)==1");
    for (uint64_t q : p2_factors) {
        assert_true(oracle_powmod(fibcuda::G2, (fibcuda::P2 - 1ULL) / q, fibcuda::P2) != 1ULL, "G2 primitive root");
    }

    assert_true(oracle_powmod(fibcuda::OMEGA1_2_31, 1ULL << 30, fibcuda::P1) == fibcuda::P1 - 1ULL, "w1_2^31 half");
    assert_true(oracle_powmod(fibcuda::OMEGA1_2_31, 1ULL << 31, fibcuda::P1) == 1ULL, "w1_2^31 full");
    assert_true(oracle_powmod(fibcuda::OMEGA1_2_32, 1ULL << 31, fibcuda::P1) == fibcuda::P1 - 1ULL, "w1_2^32 half");
    assert_true(oracle_powmod(fibcuda::OMEGA2_2_31, 1ULL << 30, fibcuda::P2) == fibcuda::P2 - 1ULL, "w2_2^31 half");
    assert_true(oracle_powmod(fibcuda::OMEGA2_2_32, 1ULL << 31, fibcuda::P2) == fibcuda::P2 - 1ULL, "w2_2^32 half");
    assert_true(oracle_powmod(fibcuda::OMEGA2_2_34, 1ULL << 33, fibcuda::P2) == fibcuda::P2 - 1ULL, "w2_2^34 half");

    for (unsigned int k = 3u; k <= 31u; ++k) {
        uint64_t n = 1ULL << k;
        assert_true(fibcuda::ntt_twiddle_bytes(n) <= fibcuda::ntt_twiddle_budget_bytes(n), "twiddle budget 2^k");
        for (int p = 0; p < 2; ++p) {
            uint64_t mod = fibcuda::ntt_prime_of(p);
            uint64_t w = fibcuda::ntt_root_for_size(n, p, false);
            uint64_t winv = fibcuda::ntt_root_for_size(n, p, true);
            assert_true(oracle_powmod(w, n >> 1, mod) == mod - 1ULL, "w^(N/2) == -1");
            assert_true(oracle_powmod(w, n, mod) == 1ULL, "w^N == 1");
            assert_true(oracle_mulmod(w, winv, mod) == 1ULL, "w * w^-1 == 1");
        }
    }

    // Verify 3 * 2^k roots for T11 modular readiness.
    for (unsigned int k = 3u; k <= 30u; ++k) {
        uint64_t n = 3ULL << k;
        assert_true(fibcuda::ntt_twiddle_bytes(n) <= fibcuda::ntt_twiddle_budget_bytes(n), "twiddle budget 3*2^k");
        for (int p = 0; p < 2; ++p) {
            uint64_t mod = fibcuda::ntt_prime_of(p);
            uint64_t w = fibcuda::ntt_root_for_size(n, p, false);
            uint64_t winv = fibcuda::ntt_root_for_size(n, p, true);
            assert_true(oracle_powmod(w, n, mod) == 1ULL, "w_3*2^k^N == 1");
            assert_true(oracle_powmod(w, n / 2ULL, mod) == mod - 1ULL, "w_3*2^k^(N/2) == -1");
            assert_true(oracle_powmod(w, n / 3ULL, mod) != 1ULL, "w_3*2^k^(N/3) != 1");
            assert_true(oracle_mulmod(w, winv, mod) == 1ULL, "w_3*2^k * w^-1 == 1");
        }
    }
}

void test_unpack_64to48_and_pack() {
    uint64_t rng = 0x55aa33cc11224488ULL;
    for (uint64_t bitlen : {0ULL, 1ULL, 47ULL, 48ULL, 49ULL, 64ULL, 96ULL, 128ULL, 191ULL, 192ULL, 193ULL, 500ULL, 1674ULL}) {
        size_t n_limbs = (bitlen == 0ULL) ? 0 : static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
        std::vector<uint64_t> limbs(n_limbs, 0ULL);
        for (size_t i = 0; i < n_limbs; ++i) {
            limbs[i] = splitmix64(rng);
        }
        if (n_limbs > 0) {
            unsigned int rem = static_cast<unsigned int>(bitlen % 64ULL);
            if (rem != 0u) {
                limbs.back() &= ((1ULL << rem) - 1ULL);
                limbs.back() |= (1ULL << (rem - 1u));
            } else {
                limbs.back() |= (1ULL << 63);
            }
        }

        uint64_t l_words = fibcuda::ntt_num_words_48(bitlen);
        uint64_t n_fft = fibcuda::ntt_next_pow2_len(l_words);
        std::vector<uint64_t> words(static_cast<size_t>(n_fft), 999ULL);
        fibcuda::ntt_unpack_64to48_host(limbs.data(), limbs.size(), bitlen, n_fft, words.data());

        for (uint64_t i = 0ULL; i < l_words; ++i) {
            assert_true((words[static_cast<size_t>(i)] & ~fibcuda::NTT_WORD_MASK) == 0ULL, "48-bit word mask");
        }
        for (uint64_t i = l_words; i < n_fft; ++i) {
            assert_true(words[static_cast<size_t>(i)] == 0ULL, "zero-padded tail must be 0");
        }

        std::vector<uint64_t> recon;
        fibcuda::ntt_pack_48to64_host(words.data(), static_cast<size_t>(l_words), recon);
        assert_true(recon == limbs, "64->48->64 pack roundtrip mismatch");
    }
}

void test_4step_ntt_intt_identity_host() {
    const uint64_t sizes[] = {1ULL << 4, 1ULL << 10, 1ULL << 16, 1ULL << 20, 1ULL << 22};
    uint64_t rng = 0xabcdef0123456789ULL;

    for (uint64_t n : sizes) {
        for (int p = 0; p < 2; ++p) {
            uint64_t mod = fibcuda::ntt_prime_of(p);
            std::vector<uint64_t> orig(static_cast<size_t>(n));
            for (uint64_t i = 0ULL; i < n; ++i) {
                orig[static_cast<size_t>(i)] = splitmix64(rng) % mod;
            }
            std::vector<uint64_t> work = orig;
            fibcuda::ntt_4step_forward_host(work.data(), n, p, false);
            assert_true(work != orig, "NTT forward must transform non-trivial vector");
            fibcuda::ntt_4step_inverse_host(work.data(), n, p, true);
            assert_true(work == orig, "host INTT(NTT(a)) == a failed");
        }
    }
}

void test_saturated_convolution_host() {
    struct ConvCase {
        uint64_t l_words;
        uint64_t n_fft;
        bool saturated;
    };
    const ConvCase cases[] = {
        {4ULL, 8ULL, true},
        {128ULL, 256ULL, true},
        {512ULL, 1024ULL, true},
        {256ULL, 512ULL, false},
        {512ULL, 1024ULL, false}
    };

    uint64_t rng = 0x778899aabbccddeeULL;
    for (const auto& tc : cases) {
        std::vector<uint64_t> a(static_cast<size_t>(tc.l_words));
        for (size_t i = 0; i < tc.l_words; ++i) {
            a[i] = tc.saturated ? fibcuda::NTT_WORD_MASK : (splitmix64(rng) & fibcuda::NTT_WORD_MASK);
        }

        // Naive O(L^2) exact uint128 convolution oracle.
        std::vector<ntt_u128_t> naive(static_cast<size_t>(tc.n_fft), 0);
        for (size_t i = 0; i < tc.l_words; ++i) {
            for (size_t j = 0; j < tc.l_words; ++j) {
                naive[i + j] += static_cast<ntt_u128_t>(a[i]) * static_cast<ntt_u128_t>(a[j]);
            }
        }

        std::vector<uint64_t> buf1(static_cast<size_t>(tc.n_fft), 0ULL);
        std::vector<uint64_t> buf2(static_cast<size_t>(tc.n_fft), 0ULL);
        std::copy(a.begin(), a.end(), buf1.begin());
        std::copy(a.begin(), a.end(), buf2.begin());

        fibcuda::ntt_4step_forward_host(buf1.data(), tc.n_fft, 0, true);
        fibcuda::ntt_4step_inverse_host(buf1.data(), tc.n_fft, 0, false);

        fibcuda::ntt_4step_forward_host(buf2.data(), tc.n_fft, 1, true);
        fibcuda::ntt_4step_inverse_host(buf2.data(), tc.n_fft, 1, false);

        for (size_t i = 0; i < tc.n_fft; ++i) {
            assert_true(buf1[i] == static_cast<uint64_t>(naive[i] % fibcuda::P1), "saturated conv P1");
            assert_true(buf2[i] == static_cast<uint64_t>(naive[i] % fibcuda::P2), "saturated conv P2");
            ntt_u128_t x_crt = 0;
            crt_reconstruct_optimized(buf1[i], buf2[i], x_crt);
            assert_true(x_crt == naive[i], "CRT acyclic convolution vs naive O(L^2)");
        }
    }
}

__global__ void k_test_gpu_arith(const uint64_t* a, const uint64_t* b,
                                 uint64_t* out_mul1, uint64_t* out_mul2,
                                 uint64_t* out_add1, uint64_t* out_sub1,
                                 size_t count) {
    size_t i = static_cast<size_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= count) {
        return;
    }
    uint64_t av1 = a[i] % fibcuda::P1;
    uint64_t bv1 = b[i] % fibcuda::P1;
    uint64_t av2 = a[i] % fibcuda::P2;
    uint64_t bv2 = b[i] % fibcuda::P2;
    out_mul1[i] = fibcuda::ntt_mulmod_p1(av1, bv1);
    out_mul2[i] = fibcuda::ntt_mulmod_p2(av2, bv2);
    out_add1[i] = fibcuda::ntt_addmod(av1, bv1, fibcuda::P1);
    out_sub1[i] = fibcuda::ntt_submod(av1, bv1, fibcuda::P1);
}

int run_gpu_ntt_tests() {
    int dev_count = 0;
    cudaError_t err = cudaGetDeviceCount(&dev_count);
    if (err != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr, "test_ntt_2p64: no CUDA GPU available (%s)\n",
                     (err != cudaSuccess) ? cudaGetErrorString(err) : "device count = 0");
        return 4;
    }

    // 1. PTX device arithmetic check on 100,000 pairs.
    constexpr size_t kPairs = 100000;
    std::vector<uint64_t> ha(kPairs), hb(kPairs);
    uint64_t rng = 0x1122334455667788ULL;
    for (size_t i = 0; i < kPairs; ++i) {
        ha[i] = splitmix64(rng);
        hb[i] = splitmix64(rng);
    }
    ha[0] = fibcuda::P2 - 1ULL;
    hb[0] = fibcuda::P2 - 1ULL;
    ha[1] = 0xfffffffc00000000ULL;
    hb[1] = 0xfffffff7fffffffdULL;
    ha[2] = 0xfffffffbffffffffULL;
    hb[2] = 0xfffffffc00000000ULL;
    ha[3] = fibcuda::P1 - 1ULL;
    hb[3] = fibcuda::P1 - 1ULL;

    uint64_t *da = nullptr, *db = nullptr, *dm1 = nullptr, *dm2 = nullptr, *da1 = nullptr, *ds1 = nullptr;
    assert_true(cudaMalloc(&da, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc da");
    assert_true(cudaMalloc(&db, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc db");
    assert_true(cudaMalloc(&dm1, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc dm1");
    assert_true(cudaMalloc(&dm2, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc dm2");
    assert_true(cudaMalloc(&da1, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc da1");
    assert_true(cudaMalloc(&ds1, kPairs * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc ds1");
    assert_true(cudaMemcpy(da, ha.data(), kPairs * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D da");
    assert_true(cudaMemcpy(db, hb.data(), kPairs * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D db");

    k_test_gpu_arith<<<(kPairs + 255) / 256, 256>>>(da, db, dm1, dm2, da1, ds1, kPairs);
    assert_true(cudaGetLastError() == cudaSuccess && cudaDeviceSynchronize() == cudaSuccess, "k_test_gpu_arith");

    std::vector<uint64_t> hm1(kPairs), hm2(kPairs), ha1(kPairs), hs1(kPairs);
    assert_true(cudaMemcpy(hm1.data(), dm1, kPairs * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H dm1");
    assert_true(cudaMemcpy(hm2.data(), dm2, kPairs * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H dm2");
    assert_true(cudaMemcpy(ha1.data(), da1, kPairs * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H da1");
    assert_true(cudaMemcpy(hs1.data(), ds1, kPairs * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H ds1");
    cudaFree(da); cudaFree(db); cudaFree(dm1); cudaFree(dm2); cudaFree(da1); cudaFree(ds1);

    for (size_t i = 0; i < kPairs; ++i) {
        uint64_t av1 = ha[i] % fibcuda::P1, bv1 = hb[i] % fibcuda::P1;
        uint64_t av2 = ha[i] % fibcuda::P2, bv2 = hb[i] % fibcuda::P2;
        assert_true(hm1[i] == oracle_mulmod(av1, bv1, fibcuda::P1), "GPU PTX mulmod_p1");
        assert_true(hm2[i] == oracle_mulmod(av2, bv2, fibcuda::P2), "GPU PTX mulmod_p2");
        assert_true(ha1[i] == oracle_addmod(av1, bv1, fibcuda::P1), "GPU addmod");
        assert_true(hs1[i] == oracle_submod(av1, bv1, fibcuda::P1), "GPU submod");
    }

    // 2. GPU INTT(NTT(a)) == a for N in {2^4, 2^10, 2^16, 2^20, 2^22}.
    const uint64_t sizes[] = {1ULL << 4, 1ULL << 10, 1ULL << 16, 1ULL << 20, 1ULL << 22};
    for (uint64_t n : sizes) {
        fibcuda::NttPlan plan{};
        assert_true(fibcuda::ntt_plan_init(plan, n) == 0, "ntt_plan_init");
        uint64_t* d_buf = nullptr;
        assert_true(cudaMalloc(&d_buf, static_cast<size_t>(n) * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_buf");
        for (int p = 0; p < 2; ++p) {
            uint64_t mod = fibcuda::ntt_prime_of(p);
            std::vector<uint64_t> orig(static_cast<size_t>(n));
            for (uint64_t i = 0ULL; i < n; ++i) {
                orig[static_cast<size_t>(i)] = splitmix64(rng) % mod;
            }
            assert_true(cudaMemcpy(d_buf, orig.data(), static_cast<size_t>(n) * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D ntt");
            assert_true(fibcuda::ntt_4step_forward_gpu(plan, d_buf, p, false) == 0, "ntt_4step_forward_gpu");
            assert_true(fibcuda::ntt_4step_inverse_gpu(plan, d_buf, p, true) == 0, "ntt_4step_inverse_gpu");
            std::vector<uint64_t> got(static_cast<size_t>(n));
            assert_true(cudaMemcpy(got.data(), d_buf, static_cast<size_t>(n) * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H ntt");
            assert_true(got == orig, "GPU INTT(NTT(a)) == a");
        }
        cudaFree(d_buf);
        fibcuda::ntt_plan_destroy(plan);
    }

    // 3. GPU 64->48 unpack parity + GPU saturated convolution vs naive O(L^2).
    const std::vector<uint64_t> raw_limbs{0x0123456789abcdefULL, 0xfedcba9876543210ULL, 0x0000112233445566ULL};
    const uint64_t raw_bitlen = 173ULL;
    const uint64_t raw_n = 16ULL;
    uint64_t *d_limbs = nullptr, *d_unpacked = nullptr;
    assert_true(cudaMalloc(&d_limbs, raw_limbs.size() * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_limbs");
    assert_true(cudaMalloc(&d_unpacked, raw_n * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_unpacked");
    assert_true(cudaMemcpy(d_limbs, raw_limbs.data(), raw_limbs.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D d_limbs");
    assert_true(fibcuda::ntt_unpack_64to48_gpu(d_limbs, raw_limbs.size(), raw_bitlen, raw_n, d_unpacked) == 0, "ntt_unpack_64to48_gpu");
    std::vector<uint64_t> got_unpack(raw_n), want_unpack(raw_n);
    assert_true(cudaMemcpy(got_unpack.data(), d_unpacked, raw_n * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H d_unpacked");
    fibcuda::ntt_unpack_64to48_host(raw_limbs.data(), raw_limbs.size(), raw_bitlen, raw_n, want_unpack.data());
    assert_true(got_unpack == want_unpack, "GPU 64->48 unpack == host");
    cudaFree(d_limbs);
    cudaFree(d_unpacked);

    constexpr uint64_t kL = 512ULL;
    constexpr uint64_t kN = 1024ULL;
    std::vector<uint64_t> sat(kL, fibcuda::NTT_WORD_MASK);
    std::vector<ntt_u128_t> naive(kN, 0);
    for (size_t i = 0; i < kL; ++i) {
        for (size_t j = 0; j < kL; ++j) {
            naive[i + j] += static_cast<ntt_u128_t>(sat[i]) * static_cast<ntt_u128_t>(sat[j]);
        }
    }
    fibcuda::NttPlan conv_plan{};
    assert_true(fibcuda::ntt_plan_init(conv_plan, kN) == 0, "conv_plan init");
    uint64_t* d_conv = nullptr;
    assert_true(cudaMalloc(&d_conv, kN * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc d_conv");
    std::vector<uint64_t> padded(kN, 0ULL);
    std::copy(sat.begin(), sat.end(), padded.begin());
    std::vector<uint64_t> r1(kN), r2(kN);
    for (int p = 0; p < 2; ++p) {
        assert_true(cudaMemcpy(d_conv, padded.data(), kN * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D conv");
        assert_true(fibcuda::ntt_4step_forward_gpu(conv_plan, d_conv, p, true) == 0, "conv fwd sq");
        assert_true(fibcuda::ntt_4step_inverse_gpu(conv_plan, d_conv, p, false) == 0, "conv inv");
        std::vector<uint64_t>& dst = (p == 0) ? r1 : r2;
        assert_true(cudaMemcpy(dst.data(), d_conv, kN * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H conv");
    }
    cudaFree(d_conv);
    fibcuda::ntt_plan_destroy(conv_plan);

    for (size_t i = 0; i < kN; ++i) {
        ntt_u128_t x_crt = 0;
        crt_reconstruct_optimized(r1[i], r2[i], x_crt);
        assert_true(x_crt == naive[i], "GPU CRT saturated convolution vs naive O(L^2)");
    }

    // 4. CUDA-ANOM-09 & 10 guards + fused DIF/DIT ntt_4step_square_gpu parity + in-place plan reuse.
    assert_true(fibcuda::ntt_ctz_u64(0ULL) == 64u, "ntt_ctz_u64(0) == 64");
    assert_true(fibcuda::ntt_root_for_size(0ULL, 0, false) == 0ULL, "ntt_root_for_size(0) == 0");
    assert_true(fibcuda::ntt_next_pow2_len(1ULL << 62) == (1ULL << 63), "ntt_next_pow2_len bounded");

    // Test fused ntt_4step_square_gpu vs forward(fuse_square=true)+inverse on both 2^k and 3*2^k,
    // using a single ntt_plan_reserve_max(1<<16) + ntt_plan_configure_inplace across mixed-radix sizes
    // (including 3*2^14 whose n2 = 3*2^7 > 2^8 = n2(2^16)!) and dual unpack.
    {
        fibcuda::NttPlan reuse_plan{};
        assert_true(fibcuda::ntt_plan_reserve_max(reuse_plan, 1ULL << 16) == 0, "ntt_plan_reserve_max 2^16");
        const uint64_t sq_sizes[] = {16ULL, 24ULL, 1024ULL, 1536ULL, 3ULL << 14, 1ULL << 16};
        uint64_t* d_a = nullptr;
        uint64_t* d_b = nullptr;
        assert_true(cudaMalloc(&d_a, (1ULL << 16) * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc sq d_a");
        assert_true(cudaMalloc(&d_b, (1ULL << 16) * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc sq d_b");
        assert_true(fibcuda::ntt_unpack_64to48_gpu(nullptr, 1u, 64ULL, 8ULL, d_a) == 4,
                    "ntt_unpack_64to48_gpu rejects null d_limbs with num_limbs > 0");

        for (uint64_t n_sz : sq_sizes) {
            assert_true(fibcuda::ntt_plan_configure_inplace(reuse_plan, n_sz) == 0, "ntt_plan_configure_inplace");
            for (int p = 0; p < 2; ++p) {
                uint64_t mod = fibcuda::ntt_prime_of(p);
                std::vector<uint64_t> inp(static_cast<size_t>(n_sz), 0ULL);
                for (size_t i = 0; i < static_cast<size_t>(n_sz / 2ULL); ++i) {
                    inp[i] = splitmix64(rng) % mod;
                }
                assert_true(cudaMemcpy(d_a, inp.data(), inp.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D d_a");
                assert_true(cudaMemcpy(d_b, inp.data(), inp.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D d_b");

                assert_true(fibcuda::ntt_4step_forward_gpu(reuse_plan, d_a, p, true) == 0, "ref fwd sq");
                assert_true(fibcuda::ntt_4step_inverse_gpu(reuse_plan, d_a, p, false) == 0, "ref inv");
                assert_true(fibcuda::ntt_4step_square_gpu(reuse_plan, d_b, p) == 0, "fused ntt_4step_square_gpu");

                std::vector<uint64_t> ref_out(inp.size()), fused_out(inp.size());
                assert_true(cudaMemcpy(ref_out.data(), d_a, inp.size() * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H ref");
                assert_true(cudaMemcpy(fused_out.data(), d_b, inp.size() * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H fused");
                assert_true(ref_out == fused_out, "fused DIF/DIT ntt_4step_square_gpu == ref forward+inverse");
            }
        }

        // Verify dual unpack parity.
        uint64_t* d_raw = nullptr;
        assert_true(cudaMalloc(&d_raw, raw_limbs.size() * sizeof(uint64_t)) == cudaSuccess, "cudaMalloc dual raw");
        assert_true(cudaMemcpy(d_raw, raw_limbs.data(), raw_limbs.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) == cudaSuccess, "H2D dual raw");
        assert_true(fibcuda::ntt_unpack_64to48_dual_gpu(d_raw, raw_limbs.size(), raw_bitlen, raw_n, d_a, d_b) == 0,
                    "ntt_unpack_64to48_dual_gpu");
        std::vector<uint64_t> got1(raw_n), got2(raw_n);
        assert_true(cudaMemcpy(got1.data(), d_a, raw_n * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H dual 1");
        assert_true(cudaMemcpy(got2.data(), d_b, raw_n * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess, "D2H dual 2");
        assert_true(got1 == want_unpack && got2 == want_unpack, "dual unpack == host");
        cudaFree(d_raw);
        cudaFree(d_a);
        cudaFree(d_b);
        fibcuda::ntt_plan_destroy(reuse_plan);
    }

    std::printf("PASS: all cuda-ntt GPU tests\n");
    return 0;
}

} // namespace

int main(int argc, char** argv) {
    if (argc > 1 && std::strcmp(argv[1], "--gpu") == 0) {
        return run_gpu_ntt_tests();
    }

    test_arithmetic_and_boundaries();
    test_primitive_roots_and_crt();
    test_unpack_64to48_and_pack();
    test_4step_ntt_intt_identity_host();
    test_saturated_convolution_host();
    std::printf("PASS: all cuda-ntt host tests (0 CU)\n");
    return 0;
}
