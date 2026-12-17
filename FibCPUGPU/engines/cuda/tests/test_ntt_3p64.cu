#include "garner_192.hpp"
#include "ntt_3p64.cuh"
#include "primes_device.cuh"

#include <cuda_runtime.h>
#include <gmp.h>

#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <iomanip>
#include <iostream>
#include <vector>

namespace {

inline void ck(cudaError_t err, const char* msg) {
    if (err != cudaSuccess) {
        std::cerr << "CUDA ERROR (" << msg << "): " << cudaGetErrorString(err) << "\n";
        std::exit(1);
    }
}

__global__ void k_test_mulmod_all(const uint64_t* __restrict__ a, const uint64_t* __restrict__ b,
                                  uint64_t* out_p1, uint64_t* out_p2, uint64_t* out_p3,
                                  size_t count) {
    const size_t idx = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                       static_cast<size_t>(threadIdx.x);
    if (idx >= count) {
        return;
    }
    const uint64_t av = a[idx];
    const uint64_t bv = b[idx];
    out_p1[idx] = fib::cuda::d_mul_domain<0>(av, bv);
    out_p2[idx] = fib::cuda::d_mul_domain<1>(av, bv);
    out_p3[idx] = fib::cuda::d_mul_domain<2>(av, bv);
}

__global__ void k_set_bit(uint64_t* buf, uint64_t idx, uint64_t mask) {
    if (threadIdx.x == 0 && blockIdx.x == 0) {
        buf[idx] |= mask;
    }
}

void garner_reconstruct_2pass(const uint64_t* r0, const uint64_t* r1, const uint64_t* r2,
                              size_t len, std::vector<uint64_t>& out) {
    out.resize(len);
    unsigned __int128 carry = 0U;
    for (size_t i = 0; i < len; ++i) {
        const fib::common::U192 c = fib::common::garner_192(r0[i], r1[i], r2[i]);
        const unsigned __int128 lo = static_cast<unsigned __int128>(c.w0) +
                                     static_cast<unsigned __int128>(static_cast<uint64_t>(carry));
        out[i] = static_cast<uint64_t>(lo);
        const unsigned __int128 mid = static_cast<unsigned __int128>(c.w1) +
                                      (lo >> 64U) + (carry >> 64U);
        const unsigned __int128 hi = static_cast<unsigned __int128>(c.w2) + (mid >> 64U);
        carry = (hi << 64U) | static_cast<uint64_t>(mid);
    }
    if (carry != 0U) {
        std::cerr << "FAIL: unexpected non-zero Garner trailing carry="
                  << static_cast<uint64_t>(carry) << "\n";
        std::exit(1);
    }
}

void gmp_sqr_limbs(const uint64_t* in, size_t l_limbs, std::vector<uint64_t>& out) {
    static_assert(sizeof(mp_limb_t) == sizeof(uint64_t), "GMP 64-bit limbs required");
    out.assign(l_limbs * 2ULL, 0ULL);
    mpn_sqr(reinterpret_cast<mp_limb_t*>(out.data()),
            reinterpret_cast<const mp_limb_t*>(in), static_cast<mp_size_t>(l_limbs));
}

void gmp_mul_limbs(const uint64_t* a, size_t la, const uint64_t* b, size_t lb,
                   std::vector<uint64_t>& out) {
    out.assign(la + lb, 0ULL);
    if (la >= lb) {
        mpn_mul(reinterpret_cast<mp_limb_t*>(out.data()),
                reinterpret_cast<const mp_limb_t*>(a), static_cast<mp_size_t>(la),
                reinterpret_cast<const mp_limb_t*>(b), static_cast<mp_size_t>(lb));
    } else {
        mpn_mul(reinterpret_cast<mp_limb_t*>(out.data()),
                reinterpret_cast<const mp_limb_t*>(b), static_cast<mp_size_t>(lb),
                reinterpret_cast<const mp_limb_t*>(a), static_cast<mp_size_t>(la));
    }
}

void test_100k_mulmod() {
    std::cout << "[1/5] Testing 100k mulmod (p1 Goldilocks PTX + p2/p3 Mont c128-safe)...\n";
    constexpr size_t kCount = 100000;
    std::vector<uint64_t> ha(kCount), hb(kCount);

    const std::vector<uint64_t> edges = {
        0ULL,
        1ULL,
        2ULL,
        fib::common::P1 - 1ULL,
        fib::common::P1,
        fib::common::P1 + 1ULL,
        fib::common::P2 - 1ULL,
        fib::common::P2,
        fib::common::P2 + 1ULL,
        fib::common::P3 - 1ULL,
        fib::common::P3,
        fib::common::P3 + 1ULL,
        (1ULL << 63U) - 1ULL,
        (1ULL << 63U),
        (1ULL << 63U) + 1ULL,
        0xfffffffffffffffeULL,
        0xffffffffffffffffULL,
    };

    size_t idx = 0;
    for (uint64_t ea : edges) {
        for (uint64_t eb : edges) {
            if (idx < kCount) {
                ha[idx] = ea;
                hb[idx] = eb;
                ++idx;
            }
        }
    }
    uint64_t rng = 0x9e3779b97f4a7c15ULL;
    auto next_u64 = [&]() {
        rng += 0x9e3779b97f4a7c15ULL;
        uint64_t z = rng;
        z = (z ^ (z >> 30U)) * 0xbf58476d1ce4e5b9ULL;
        z = (z ^ (z >> 27U)) * 0x94d049bb133111ebULL;
        return z ^ (z >> 31U);
    };
    while (idx < kCount) {
        ha[idx] = next_u64();
        hb[idx] = next_u64();
        ++idx;
    }

    uint64_t *da = nullptr, *db = nullptr, *d1 = nullptr, *d2 = nullptr, *d3 = nullptr;
    ck(cudaMalloc(&da, kCount * sizeof(uint64_t)), "da");
    ck(cudaMalloc(&db, kCount * sizeof(uint64_t)), "db");
    ck(cudaMalloc(&d1, kCount * sizeof(uint64_t)), "d1");
    ck(cudaMalloc(&d2, kCount * sizeof(uint64_t)), "d2");
    ck(cudaMalloc(&d3, kCount * sizeof(uint64_t)), "d3");
    ck(cudaMemcpy(da, ha.data(), kCount * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D da");
    ck(cudaMemcpy(db, hb.data(), kCount * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D db");

    const uint32_t blocks = static_cast<uint32_t>((kCount + 255) / 256);
    k_test_mulmod_all<<<blocks, 256>>>(da, db, d1, d2, d3, kCount);
    ck(cudaDeviceSynchronize(), "k_test_mulmod_all");

    std::vector<uint64_t> h1(kCount), h2(kCount), h3(kCount);
    ck(cudaMemcpy(h1.data(), d1, kCount * sizeof(uint64_t), cudaMemcpyDeviceToHost), "D2H d1");
    ck(cudaMemcpy(h2.data(), d2, kCount * sizeof(uint64_t), cudaMemcpyDeviceToHost), "D2H d2");
    ck(cudaMemcpy(h3.data(), d3, kCount * sizeof(uint64_t), cudaMemcpyDeviceToHost), "D2H d3");

    // 2^64 mod p_j == eps_j.
    const uint64_t rinv_2 = fib::cuda::h_inv_mod_u64(fib::common::EPS2, fib::common::P2);
    const uint64_t rinv_3 = fib::cuda::h_inv_mod_u64(fib::common::EPS3, fib::common::P3);

    for (size_t i = 0; i < kCount; ++i) {
        const unsigned __int128 prod =
            static_cast<unsigned __int128>(ha[i]) * static_cast<unsigned __int128>(hb[i]);
        const uint64_t ref1 = static_cast<uint64_t>(prod % fib::common::P1);
        const uint64_t ref2 = fib::cuda::h_mul_mod_u64(
            static_cast<uint64_t>(prod % fib::common::P2), rinv_2, fib::common::P2);
        const uint64_t ref3 = fib::cuda::h_mul_mod_u64(
            static_cast<uint64_t>(prod % fib::common::P3), rinv_3, fib::common::P3);
        if (h1[i] != ref1 || h2[i] != ref2 || h3[i] != ref3) {
            std::cerr << "FAIL mulmod at i=" << i << " a=" << ha[i] << " b=" << hb[i]
                      << " got=(" << h1[i] << "," << h2[i] << "," << h3[i] << ") ref=("
                      << ref1 << "," << ref2 << "," << ref3 << ")\n";
            std::exit(1);
        }
    }

    cudaFree(da);
    cudaFree(db);
    cudaFree(d1);
    cudaFree(d2);
    cudaFree(d3);
    std::cout << "  PASS: 100000 mulmod x 3 primes (0 diff vs __uint128_t)\n";
}

void test_gmp_parity_sizes() {
    std::cout << "[2/5] Testing NTT sqr + mul GMP parity (saturated ~0ULL + random)...\n";
    fib::cuda3p::NttContext ctx;
    const std::vector<uint64_t> sizes = {
        1ULL << 20U,
        3ULL * (1ULL << 20U),
        5ULL * (1ULL << 20U),
        5ULL * (1ULL << 22U),
    };

    for (uint64_t n : sizes) {
        const uint64_t l_limbs = n / 2ULL - 137ULL;
        ctx.configure(n);

        std::vector<uint64_t> ha(l_limbs, 0xffffffffffffffffULL);
        std::vector<uint64_t> hb(l_limbs, 0xffffffffffffffffULL);
        for (size_t i = 0; i < l_limbs; i += 97) {
            ha[i] ^= 0x123456789abcdef0ULL + i;
            hb[i] ^= 0xfedcba9876543210ULL - i;
        }

        uint64_t *d_in_a = nullptr, *d_in_b = nullptr, *d_buf_a = nullptr, *d_buf_b = nullptr;
        ck(cudaMalloc(&d_in_a, l_limbs * sizeof(uint64_t)), "d_in_a");
        ck(cudaMalloc(&d_in_b, l_limbs * sizeof(uint64_t)), "d_in_b");
        ck(cudaMalloc(&d_buf_a, n * sizeof(uint64_t)), "d_buf_a");
        ck(cudaMalloc(&d_buf_b, n * sizeof(uint64_t)), "d_buf_b");
        ck(cudaMemcpy(d_in_a, ha.data(), l_limbs * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D a");
        ck(cudaMemcpy(d_in_b, hb.data(), l_limbs * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D b");

        // Test 1: Sqr saturated Motif 0xffffffffffffffff x L
        std::vector<uint64_t> h_sat(l_limbs, 0xffffffffffffffffULL);
        uint64_t* d_sat = nullptr;
        ck(cudaMalloc(&d_sat, l_limbs * sizeof(uint64_t)), "d_sat");
        ck(cudaMemcpy(d_sat, h_sat.data(), l_limbs * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D sat");

        std::vector<uint64_t> res[3];
        for (int j = 0; j < 3; ++j) {
            ctx.full_square(j, d_sat, l_limbs, d_buf_a);
            if (!ctx.check_tail_zero(d_buf_a, 2ULL * l_limbs, n)) {
                std::cerr << "FAIL: non-zero tail after saturated sqr n=" << n << " prime=" << j << "\n";
                std::exit(1);
            }
            res[j].resize(2ULL * l_limbs);
            ck(cudaMemcpy(res[j].data(), d_buf_a, (2ULL * l_limbs) * sizeof(uint64_t), cudaMemcpyDeviceToHost),
               "D2H sqr");
        }
        std::vector<uint64_t> gpu_sqr, gmp_sqr;
        garner_reconstruct_2pass(res[0].data(), res[1].data(), res[2].data(), 2ULL * l_limbs, gpu_sqr);
        gmp_sqr_limbs(h_sat.data(), l_limbs, gmp_sqr);
        if (gpu_sqr != gmp_sqr) {
            std::cerr << "FAIL: saturated sqr GMP mismatch at n=" << n << "\n";
            std::exit(1);
        }

        // Test 2: Full Mul (a * b)
        for (int j = 0; j < 3; ++j) {
            ctx.full_mul(j, d_in_a, l_limbs, d_in_b, l_limbs, d_buf_a, d_buf_b);
            if (!ctx.check_tail_zero(d_buf_a, 2ULL * l_limbs, n)) {
                std::cerr << "FAIL: non-zero tail after mul n=" << n << " prime=" << j << "\n";
                std::exit(1);
            }
            ck(cudaMemcpy(res[j].data(), d_buf_a, (2ULL * l_limbs) * sizeof(uint64_t), cudaMemcpyDeviceToHost),
               "D2H mul");
        }
        std::vector<uint64_t> gpu_mul, gmp_mul;
        garner_reconstruct_2pass(res[0].data(), res[1].data(), res[2].data(), 2ULL * l_limbs, gpu_mul);
        gmp_mul_limbs(ha.data(), l_limbs, hb.data(), l_limbs, gmp_mul);
        if (gpu_mul != gmp_mul) {
            std::cerr << "FAIL: full_mul GMP mismatch at n=" << n << "\n";
            std::exit(1);
        }

        cudaFree(d_sat);
        cudaFree(d_in_a);
        cudaFree(d_in_b);
        cudaFree(d_buf_a);
        cudaFree(d_buf_b);
        std::cout << "  PASS N=" << n << " (L=" << l_limbs << "): saturated sqr + mul = 0 GMP diff\n";
    }
}

void test_sentinel_red_green() {
    std::cout << "[3/5] Testing sentinel k_check_tail_zero red->green (1-bit at d_buf[N-13])...\n";
    constexpr uint64_t kN = 1ULL << 20U;
    constexpr uint64_t kL = (kN / 2ULL) - 200ULL;

    fib::cuda3p::NttContext ctx;
    ctx.configure(kN);

    uint64_t* d_buf = nullptr;
    uint32_t* d_flag = nullptr;
    ck(cudaMalloc(&d_buf, kN * sizeof(uint64_t)), "d_buf");
    ck(cudaMalloc(&d_flag, sizeof(uint32_t)), "d_flag");

    std::vector<uint64_t> h_in(kL, 0xffffffffffffffffULL);
    ck(cudaMemcpy(d_buf, h_in.data(), kL * sizeof(uint64_t), cudaMemcpyHostToDevice), "H2D");
    ctx.full_square(0, d_buf, kL, d_buf);

    uint32_t h_flag = 99U;
    fib::cuda3p::launch_k_check_tail_zero(d_buf, 2ULL * kL, kN, d_flag);
    ck(cudaMemcpy(&h_flag, d_flag, sizeof(uint32_t), cudaMemcpyDeviceToHost), "D2H flag clean");
    assert(h_flag == 0U);

    // Inject 1-bit at d_buf[kN - 13].
    k_set_bit<<<1, 1>>>(d_buf, kN - 13ULL, 1ULL << 37U);
    ck(cudaDeviceSynchronize(), "k_set_bit");
    fib::cuda3p::launch_k_check_tail_zero(d_buf, 2ULL * kL, kN, d_flag);
    ck(cudaMemcpy(&h_flag, d_flag, sizeof(uint32_t), cudaMemcpyDeviceToHost), "D2H flag dirty");
    assert(h_flag == 1U);

    cudaFree(d_buf);
    cudaFree(d_flag);
    std::cout << "  PASS: clean flag=0, injected 1-bit at d_buf[N-13] flag=1\n";
}

void test_tier_guard_thresholds() {
    std::cout << "[4/5] Testing parametric req_tier_guard(maxN) thresholds...\n";
    using namespace fib::cuda3p;
    auto check_close = [](uint64_t got, double target_gib) {
        const double got_gib = static_cast<double>(got) / static_cast<double>(kGiB);
        if (got_gib < target_gib - 0.15 || got_gib > target_gib + 0.15) {
            std::cerr << "FAIL tier guard: got " << got_gib << " GiB expected ~" << target_gib << "\n";
            std::exit(1);
        }
    };
    check_close(req_tier_guard_bytes(VRAMTier::CiiB, 10000000000ULL), 1.90);
    check_close(req_tier_guard_bytes(VRAMTier::CiiB, 50000000000ULL), 6.85);
    check_close(req_tier_guard_bytes(VRAMTier::CiiB, 100000000000ULL), 13.00);
    check_close(req_tier_guard_bytes(VRAMTier::Ci, 10000000000ULL), 1.70);
    check_close(req_tier_guard_bytes(VRAMTier::Ci, 50000000000ULL), 5.80);
    check_close(req_tier_guard_bytes(VRAMTier::Ci, 100000000000ULL), 11.00);

    uint64_t budget = 0ULL, req = 0ULL;
    assert(select_vram_tier(13900ULL * kMiB, 100000000000ULL, &budget, &req) == VRAMTier::Ci);
    assert(select_vram_tier(14600ULL * kMiB, 100000000000ULL, &budget, &req) == VRAMTier::Ci);
    assert(select_vram_tier(10000ULL * kMiB, 100000000000ULL, &budget, &req) == VRAMTier::Ciii);
    std::cout << "  PASS: C(ii-b) 1.90/6.85/13.0 GiB & C(i) 1.70/5.80/11.0 GiB (Ci ahead of CiiB) verified\n";
}

void test_rtx5080_throughput() {
    std::cout << "[5/5] Benchmarking RTX 5080 3x64b NTT throughput up to N=5*2^28 (10.00 GiB)...\n";
    size_t vram_free = 0, vram_total = 0;
    ck(cudaMemGetInfo(&vram_free, &vram_total), "cudaMemGetInfo");

    fib::cuda3p::NttContext ctx;
    const std::vector<uint64_t> bench_sizes = {
        5ULL * (1ULL << 20U),
        5ULL * (1ULL << 22U),
        5ULL * (1ULL << 26U),
        5ULL * (1ULL << 28U),
    };

    for (uint64_t n : bench_sizes) {
        const size_t bytes = static_cast<size_t>(n) * sizeof(uint64_t);
        if (bytes + 64ULL * 1024ULL * 1024ULL > vram_free) {
            std::cerr << "FAIL: insufficient VRAM for bench N=" << n << " need=" << bytes
                      << " free=" << vram_free << "\n";
            std::exit(1);
        }
        ctx.configure(n);
        uint64_t* d_buf = nullptr;
        ck(cudaMalloc(&d_buf, bytes), "cudaMalloc bench d_buf");
        ck(cudaMemset(d_buf, 0x11, bytes), "cudaMemset bench");

        // Warmup GPU clocks to steady P0 (14001 MHz mem, ~1.8s ramp) & preload constant symbols before timing.
        const int warmups = (n >= (5ULL * (1ULL << 28U))) ? 8
                            : (n >= (5ULL * (1ULL << 26U))) ? 6
                                                            : 5;
        for (int w = 0; w < warmups; ++w) {
            ctx.square_in_place(0, d_buf);
        }
        ck(cudaDeviceSynchronize(), "warmup");

        cudaEvent_t ev_start, ev_stop;
        ck(cudaEventCreate(&ev_start), "ev_start");
        ck(cudaEventCreate(&ev_stop), "ev_stop");

        const int iters = (n >= (5ULL * (1ULL << 28U))) ? 3
                          : (n >= (5ULL * (1ULL << 26U))) ? 4
                                                          : 10;
        ck(cudaEventRecord(ev_start), "record start");
        for (int it = 0; it < iters; ++it) {
            ctx.square_in_place(0, d_buf);
        }
        ck(cudaEventRecord(ev_stop), "record stop");
        ck(cudaEventSynchronize(ev_stop), "sync stop");

        float ms = 0.0f;
        ck(cudaEventElapsedTime(&ms, ev_start, ev_stop), "elapsed");
        const double avg_sec_per_prime = (static_cast<double>(ms) / 1000.0) / static_cast<double>(iters);
        // Roundtrip squaring executes 2 full NTT passes (fwd + inv): N * log2(N) radix-2 butterflies.
        const double log2n = std::log2(static_cast<double>(n));
        const double g_bf_per_s = (static_cast<double>(n) * log2n / avg_sec_per_prime) / 1e9;

        std::cout << "  N=" << n << " (" << std::fixed << std::setprecision(2)
                  << (static_cast<double>(bytes) / (1024.0 * 1024.0 * 1024.0)) << " GiB): "
                  << (avg_sec_per_prime * 1000.0) << " ms/prime => "
                  << g_bf_per_s << " G-butterflies/s\n";

        cudaEventDestroy(ev_start);
        cudaEventDestroy(ev_stop);
        cudaFree(d_buf);

        if (n == (5ULL * (1ULL << 28U))) {
            const char* perf_gate = std::getenv("FIBCPUGPU_PERF_GATE");
            const bool strict_perf = (perf_gate != nullptr && std::strcmp(perf_gate, "1") == 0);
            if (g_bf_per_s < 50.0) {
                std::cerr << "FAIL: throughput " << g_bf_per_s
                          << " < 50.0 G-butterflies/s floor at N=" << n << "\n";
                std::exit(1);
            }
            if (strict_perf && g_bf_per_s < 150.0) {
                std::cerr << "FAIL: throughput " << g_bf_per_s
                          << " < 150.0 G-butterflies/s at N=" << n
                          << " (FIBCPUGPU_PERF_GATE=1)\n";
                std::exit(1);
            }
            if (g_bf_per_s < 150.0) {
                std::cout << "  NOTE: throughput " << g_bf_per_s
                          << " < 150.0 G-butterflies/s (set FIBCPUGPU_PERF_GATE=1 on an unloaded GPU to enforce peak boost)\n";
            }
        }
    }
    std::cout << "  PASS: RTX 5080 3x64b NTT 10.00 GiB benchmark completed!\n";
}

} // namespace

int main() {
    test_100k_mulmod();
    test_gmp_parity_sizes();
    test_sentinel_red_green();
    test_tier_guard_thresholds();
    test_rtx5080_throughput();
    std::cout << "ALL test_ntt_3p64 CHECKS PASSED\n";
    return 0;
}
