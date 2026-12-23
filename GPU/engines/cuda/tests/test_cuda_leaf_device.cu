#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <iostream>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

#include "cuda_leaf_15smooth.cuh"
#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "primes_3p64.hpp"
#include "takahashi_titan.hpp"
#include <filesystem>
#include <unistd.h>

namespace {

using titan::common::u128;
using titan::common::u64;

u64 splitmix64(u64& state) noexcept {
    u64 z = (state += 0x9e3779b97f4a7c15ULL);
    z = (z ^ (z >> 30U)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27U)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31U);
}

void fill_random_limbs(std::vector<u64>& v, u64 seed) {
    u64 st = seed;
    for (u64& x : v) {
        x = splitmix64(st);
    }
}

u64 eval_limbs_mod(const u64* limbs, size_t n, u64 mod) noexcept {
    const u64 base = static_cast<u64>((static_cast<u128>(1) << 64U) % static_cast<u128>(mod));
    u64 acc = 0ULL;
    for (size_t i = n; i-- > 0;) {
        const u128 t = static_cast<u128>(acc) * static_cast<u128>(base) +
                       static_cast<u128>(limbs[i] % mod);
        acc = static_cast<u64>(t % static_cast<u128>(mod));
    }
    return acc;
}

u64 read_vmhwm_bytes() {
    std::ifstream f("/proc/self/status");
    std::string line;
    while (std::getline(f, line)) {
        if (line.rfind("VmHWM:", 0) == 0) {
            std::istringstream iss(line.substr(6));
            u64 kb = 0;
            iss >> kb;
            return kb * 1024ULL;
        }
    }
    return 0ULL;
}

void check_eq(const std::vector<u64>& got,
              const std::vector<u64>& want,
              const std::string& label) {
    if (got.size() != want.size()) {
        std::ostringstream oss;
        oss << label << ": size mismatch got=" << got.size() << " want=" << want.size();
        throw std::runtime_error(oss.str());
    }
    for (size_t i = 0; i < got.size(); ++i) {
        if (got[i] != want[i]) {
            std::ostringstream oss;
            oss << label << ": mismatch at limb " << i << " got=0x" << std::hex << got[i]
                << " want=0x" << want[i];
            throw std::runtime_error(oss.str());
        }
    }
}

struct CaseSpec {
    size_t na;
    size_t nb;
    size_t extra_out;
    bool is_square;
    u64 expected_m;
    const char* name;
};

void test_cuda_bailey_smem_256_all_radices(bool quick_mode) {
    titan::common::ThreadPool pool(4);

    // Cases covering all r0 in {1, 3, 5, 15} and all Bailey decomposition paths:
    // - N2 <= 256 (direct row SMEM NTT)
    // - Square Bailey S in {32, 64, 128, 256} (32x33 transpose + row SMEM NTT)
    // - Odd exponent / multi-level upper col NTT + Bailey (col + transpose + row)
    std::vector<CaseSpec> cases = {
        {64, 64, 0, true, 128ULL, "r0=1_n2=128_sq"},
        {64, 64, 4, false, 128ULL, "r0=1_n2=128_mul_pad"},
        {128, 128, 0, true, 256ULL, "r0=1_n2=256_sq"},
        {90, 90, 0, true, 192ULL, "r0=3_n2=64_sq"},
        {90, 80, 0, false, 192ULL, "r0=3_n2=64_mul_asym"},
        {150, 150, 0, true, 320ULL, "r0=5_n2=64_sq"},
        {150, 140, 2, false, 320ULL, "r0=5_n2=64_mul"},
        {230, 230, 0, true, 480ULL, "r0=15_n2=32_sq"},
        {200, 240, 0, false, 480ULL, "r0=15_n2=32_mul_swap"},
        {256, 256, 0, true, 512ULL, "r0=1_n2=512_col_row_sq"},
        {512, 512, 0, true, 1024ULL, "r0=1_n2=1024_bailey32_sq"},
        {1024, 1024, 0, false, 2048ULL, "r0=1_n2=2048_col_bailey32_mul"},
        {2048, 2048, 0, true, 4096ULL, "r0=1_n2=4096_bailey64_sq"},
        {3072, 3072, 0, false, 6144ULL, "r0=3_n2=2048_col_bailey32_mul"},
        {3800, 3800, 0, true, 7680ULL, "r0=15_n2=512_non1024_sq"},
        {32768, 32768, 0, true, 65536ULL, "r0=1_n2=65536_bailey256_sq"},
        {32768, 32768, 8, false, 65536ULL, "r0=1_n2=65536_bailey256_mul"},
        {49152, 49152, 0, true, 98304ULL, "r0=3_n2=32768_sq"},
        {49152, 40000, 0, false, 98304ULL, "r0=3_n2=32768_mul"},
        {81920, 81920, 0, true, 163840ULL, "r0=5_n2=32768_sq"},
        {81920, 70000, 0, false, 163840ULL, "r0=5_n2=32768_mul"},
        {122880, 122880, 0, true, 245760ULL, "r0=15_n2=16384_sq"},
        {122880, 100000, 0, false, 245760ULL, "r0=15_n2=16384_mul"},
    };
    if (!quick_mode) {
        cases.push_back({393216, 393216, 0, true, 786432ULL, "r0=3_n2=262144_multilevel_sq"});
        cases.push_back({393216, 350000, 0, false, 786432ULL, "r0=3_n2=262144_multilevel_mul"});
    }

    for (bool gpu_garner : {true, false}) {
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 1ULL << 20U;
        cfg.min_gpu_conv_limbs = 1ULL;
        cfg.enable_gpu_garner = gpu_garner;
        titan::cuda::CudaLeafEngine engine(cfg, pool);

        u64 seed = gpu_garner ? 0x1111222233334444ULL : 0x5555666677778888ULL;
        for (const auto& c : cases) {
            std::vector<u64> a(c.na);
            std::vector<u64> b(c.is_square ? 0 : c.nb);
            fill_random_limbs(a, seed++);
            if (!c.is_square) {
                fill_random_limbs(b, seed++);
            }
            const size_t nout = c.na + c.nb + c.extra_out;
            std::vector<u64> gpu_out(nout, 0xdeadbeefcafebabeULL);
            std::vector<u64> cpu_out(nout, 0ULL);

            const u64* b_ptr = c.is_square ? a.data() : b.data();
            const size_t b_len = c.is_square ? c.na : c.nb;
            engine.multiply_leaf(a.data(), c.na, b_ptr, b_len, gpu_out.data(), nout, c.is_square);
            titan::common::mul_15smooth_64(a.data(), c.na, b_ptr, b_len, cpu_out.data(), nout,
                                           c.is_square, pool);

            const std::string tag =
                std::string(c.name) + (gpu_garner ? "_gpu_garner" : "_cpu_crt");
            if (engine.stats().last_ntt_len != c.expected_m) {
                std::ostringstream oss;
                oss << tag << ": expected M=" << c.expected_m
                    << " got=" << engine.stats().last_ntt_len;
                throw std::runtime_error(oss.str());
            }
            check_eq(gpu_out, cpu_out, tag);
        }

        // Verify empty input and CPU fallback paths via LeafMulHook.
        auto hook = engine.make_hook();
        std::vector<u64> z(8, 0x55ULL);
        hook(nullptr, 0, nullptr, 0, z.data(), z.size(), false);
        for (u64 v : z) {
            if (v != 0ULL) {
                throw std::runtime_error("zero input must zero-fill output");
            }
        }
        if (engine.stats().leaves_gpu < cases.size()) {
            throw std::runtime_error("leaves_gpu counter did not increment");
        }
    }

    // Verify min_gpu_conv_limbs CPU fallback routing.
    {
        titan::cuda::CudaLeafConfig cfg{};
        cfg.max_leaf_limbs = 1ULL << 18U;
        cfg.min_gpu_conv_limbs = 4096ULL;
        cfg.enable_gpu_garner = true;
        titan::cuda::CudaLeafEngine engine(cfg, pool);

        std::vector<u64> a(64, 0x123456789abcdef0ULL);
        std::vector<u64> out_gpu(128, 0ULL);
        std::vector<u64> out_cpu(128, 0ULL);
        engine.multiply_leaf(a.data(), a.size(), a.data(), a.size(), out_gpu.data(),
                             out_gpu.size(), true);
        titan::common::mul_15smooth_64(a.data(), a.size(), a.data(), a.size(), out_cpu.data(),
                                       out_cpu.size(), true, pool);
        check_eq(out_gpu, out_cpu, "cpu_fallback_small");
        if (engine.stats().leaves_cpu_fallback != 1ULL || engine.stats().leaves_gpu != 0ULL) {
            throw std::runtime_error("expected CPU fallback stats mismatch");
        }
    }

    std::cout << "[PASS] test_cuda_bailey_smem_256_all_radices\n";
}

void test_cuda_gpu_garner_max_carry_chain(bool quick_mode) {
    titan::common::ThreadPool pool(4);
    titan::cuda::CudaLeafConfig cfg{};
    cfg.max_leaf_limbs = 1ULL << 20U;
    cfg.min_gpu_conv_limbs = 1ULL;
    cfg.enable_gpu_garner = true;
    titan::cuda::CudaLeafEngine engine(cfg, pool);

    // 1. Saturated 0xFFFF... operands across 256 GPU-Garner blocks (PLAN.md T1.6).
    const size_t na = quick_mode ? 8192 : 65536;
    const size_t nb = quick_mode ? 24576 : 196608;
    std::vector<u64> a(na, 0xffffffffffffffffULL);
    std::vector<u64> b(nb, 0xffffffffffffffffULL);
    std::vector<u64> gpu_out(na + nb, 0ULL);
    std::vector<u64> cpu_out(na + nb, 0ULL);

    engine.multiply_leaf(a.data(), na, b.data(), nb, gpu_out.data(), gpu_out.size(), false);
    titan::common::mul_15smooth_64(a.data(), na, b.data(), nb, cpu_out.data(), cpu_out.size(),
                                   false, pool);
    check_eq(gpu_out, cpu_out, "gpu_garner_max_carry_chain");

    // 2. Non-multiple-of-1024 saturated carry chain (M = 7680 = 7*1024 + 512).
    {
        const size_t n1 = 3800;
        const size_t n2 = 3800;
        std::vector<u64> s1(n1, 0xffffffffffffffffULL);
        std::vector<u64> s2(n2, 0xffffffffffffffffULL);
        std::vector<u64> go(n1 + n2, 0ULL);
        std::vector<u64> co(n1 + n2, 0ULL);
        engine.multiply_leaf(s1.data(), n1, s2.data(), n2, go.data(), go.size(), false);
        titan::common::mul_15smooth_64(s1.data(), n1, s2.data(), n2, co.data(), co.size(), false,
                                       pool);
        check_eq(go, co, "gpu_garner_non1024_carry_chain");
    }

    // 3. 2-level super-block carry chain (M = 5 * 2^19 = 2,621,440 => 2,560 blocks => 2 super-blocks).
    // Verifies carry propagation across super-block boundary 2047 -> 2048 against closed form:
    // (2^(64*s) - 1)^2 = [1, 0, ..., 0, 2^64-2, 2^64-1, ..., 2^64-1].
    if (!quick_mode) {
        const size_t s = 1100000;
        titan::cuda::CudaLeafConfig cfg2{};
        cfg2.max_leaf_limbs = 1ULL << 21U;
        cfg2.min_gpu_conv_limbs = 1ULL;
        cfg2.enable_gpu_garner = true;
        titan::cuda::CudaLeafEngine engine2(cfg2, pool);

        std::vector<u64> sat(s, 0xffffffffffffffffULL);
        std::vector<u64> out(2 * s, 0ULL);
        engine2.multiply_leaf(sat.data(), s, sat.data(), s, out.data(), out.size(), true);
        if (engine2.stats().last_ntt_len != (5ULL << 19U)) {
            throw std::runtime_error("2-level super-block test expected M = 5 << 19");
        }
        if (out[0] != 1ULL) {
            throw std::runtime_error("2-level super-block out[0] != 1");
        }
        for (size_t i = 1; i < s; ++i) {
            if (out[i] != 0ULL) {
                throw std::runtime_error("2-level super-block low zero limb mismatch");
            }
        }
        if (out[s] != 0xfffffffffffffffeULL) {
            throw std::runtime_error("2-level super-block out[s] != 2^64-2");
        }
        for (size_t i = s + 1; i < 2 * s; ++i) {
            if (out[i] != 0xffffffffffffffffULL) {
                throw std::runtime_error("2-level super-block high all-ones limb mismatch");
            }
        }
    }

    // 4. Overflow guard: nout < na + nb must set overflow_flag != 0 and throw std::overflow_error.
    {
        std::vector<u64> short_out(na + nb - 1, 0ULL);
        bool threw = false;
        try {
            engine.multiply_leaf(a.data(), na, b.data(), nb, short_out.data(), short_out.size(),
                                 false);
        } catch (const std::overflow_error&) {
            threw = true;
        }
        if (!threw) {
            throw std::runtime_error("expected std::overflow_error when nout < na + nb");
        }
    }

    std::cout << "[PASS] test_cuda_gpu_garner_max_carry_chain\n";
}

void test_cuda_ooc_leaf_r3_zero_residual() {
    titan::common::ThreadPool pool(4);
    titan::cuda::CudaLeafConfig cfg{};
    cfg.max_leaf_limbs = 1ULL << 16U;
    cfg.min_gpu_conv_limbs = 1ULL;  // Force GPU execution even for small OOC leaves (T2.9)
    cfg.enable_gpu_garner = true;
    titan::cuda::CudaLeafEngine engine(cfg, pool);

    const std::string spill_dir =
        "/tmp/fibtitan_cuda_ooc_test_" + std::to_string(static_cast<u64>(::getpid()));
    std::filesystem::remove_all(spill_dir);
    std::filesystem::create_directories(spill_dir);

    try {
        titan::common::TitanEvalOptions opts{};
        opts.engine_name = "cuda";
        opts.regime = "R3";
        opts.format = "sci";
        opts.compact_mode = "auto";
        opts.leaf_limbs = 64ULL;
        opts.ram_budget_bytes = 64ULL * 1024ULL;  // Force real SlabFile spill on F(20000)
        opts.spill_dir = spill_dir;
        opts.punch_hole = true;
        opts.leaf_mul_hook = engine.make_hook();

        titan::common::TitanSessionState st_gpu;
        const auto item_gpu =
            titan::common::compute_target_pre_challenge(20000ULL, 0, opts, pool, st_gpu);
        const std::vector<u64> primes = {
            9223372036854775783ULL, 9223372036854775643ULL, 9223372036854775549ULL,
            9223372036854775507ULL, 9223372036854775433ULL, 9223372036854775421ULL,
            9223372036854775417ULL, 9223372036854775399ULL, 9223372036854775351ULL,
            9223372036854775337ULL, 9223372036854775291ULL, 9223372036854775279ULL,
            9223372036854775259ULL, 9223372036854775147ULL, 9223372036854775097ULL,
            9223372036854775067ULL,
        };
        const auto res_gpu =
            titan::common::evaluate_challenge_residues_and_release(primes, st_gpu);

        // Compare bit-for-bit against CPU R2 reference.
        titan::common::TitanEvalOptions ref_opts{};
        ref_opts.engine_name = "cpu";
        ref_opts.regime = "R2";
        ref_opts.format = "sci";
        ref_opts.leaf_limbs = 1ULL << 20U;
        ref_opts.leaf_mul_hook = titan::common::make_cpu_leaf_mul_hook(pool);
        titan::common::TitanSessionState st_cpu;
        const auto item_cpu =
            titan::common::compute_target_pre_challenge(20000ULL, 0, ref_opts, pool, st_cpu);
        const auto res_cpu =
            titan::common::evaluate_challenge_residues_and_release(primes, st_cpu);

        if (item_gpu.fibc_sha256 != item_cpu.fibc_sha256 || res_gpu != res_cpu) {
            throw std::runtime_error("OOC R3 CUDA leaf parity mismatch on F(20000)");
        }
        if (engine.stats().leaves_gpu == 0ULL) {
            throw std::runtime_error("OOC R3 test did not invoke CUDA leaf kernel");
        }
        // Verify 0 residual bytes in spill_dir (D-08).
        for (const auto& entry : std::filesystem::directory_iterator(spill_dir)) {
            throw std::runtime_error("residual file in spill_dir (D-08 violation): " +
                                     entry.path().string());
        }
    } catch (...) {
        std::filesystem::remove_all(spill_dir);
        throw;
    }
    std::filesystem::remove_all(spill_dir);
    std::cout << "[PASS] test_cuda_ooc_leaf_r3_zero_residual\n";
}

void test_cuda_1_5gio_leaf_vram_vmhwm() {
    titan::common::ThreadPool pool(8);
    titan::cuda::CudaLeafConfig cfg{};
    cfg.max_leaf_limbs = titan::cuda::LEAF_LIMBS_LOCAL_16G;  // 3ULL << 26 = 1.50 GiB
    cfg.min_gpu_conv_limbs = 65536ULL;
    cfg.enable_gpu_garner = true;

    titan::cuda::CudaLeafEngine engine(cfg, pool);

    const size_t n_leaf = static_cast<size_t>(titan::cuda::LEAF_LIMBS_LOCAL_16G);
    const size_t n_out = 2 * n_leaf;  // 3ULL << 27 = 3.00 GiB
    std::vector<u64> a(n_leaf);
    std::vector<u64> b(n_leaf);
    std::vector<u64> out(n_out);

    fill_random_limbs(a, 0xabcdef0123456789ULL);
    fill_random_limbs(b, 0x9876543210fedcbaULL);

    constexpr u64 mods[5] = {
        titan::common::P1,
        titan::common::P2,
        titan::common::P3,
        0x7fffffffffffffe7ULL,  // StepWitnessPrimeM1
        0x3fffffffffffffc7ULL,  // StepWitnessPrimeM2
    };

    // 1. SQ at B_leaf_GPU = 1.50 GiB (M = 3ULL << 27)
    engine.multiply_leaf(a.data(), n_leaf, a.data(), n_leaf, out.data(), n_out, true);
    if (engine.stats().last_ntt_len != (3ULL << 27U)) {
        throw std::runtime_error("SQ 1.50 GiB expected M = 3ULL << 27");
    }
    for (u64 mod : mods) {
        const u64 ma = eval_limbs_mod(a.data(), n_leaf, mod);
        const u64 want = static_cast<u64>((static_cast<u128>(ma) * static_cast<u128>(ma)) %
                                          static_cast<u128>(mod));
        const u64 got = eval_limbs_mod(out.data(), n_out, mod);
        if (got != want) {
            throw std::runtime_error("SQ 1.50 GiB modular residue mismatch");
        }
    }

    // 2. MUL at B_leaf_GPU = 1.50 GiB (M = 3ULL << 27)
    engine.multiply_leaf(a.data(), n_leaf, b.data(), n_leaf, out.data(), n_out, false);
    if (engine.stats().last_ntt_len != (3ULL << 27U)) {
        throw std::runtime_error("MUL 1.50 GiB expected M = 3ULL << 27");
    }
    for (u64 mod : mods) {
        const u64 ma = eval_limbs_mod(a.data(), n_leaf, mod);
        const u64 mb = eval_limbs_mod(b.data(), n_leaf, mod);
        const u64 want = static_cast<u64>((static_cast<u128>(ma) * static_cast<u128>(mb)) %
                                          static_cast<u128>(mod));
        const u64 got = eval_limbs_mod(out.data(), n_out, mod);
        if (got != want) {
            throw std::runtime_error("MUL 1.50 GiB modular residue mismatch");
        }
    }

    const u64 max_vram = (12ULL << 30U) + (512ULL << 20U);  // 12.5 GiB
    if (engine.stats().peak_vram_bytes > max_vram) {
        std::ostringstream oss;
        oss << "peak_vram_bytes=" << engine.stats().peak_vram_bytes
            << " exceeds 12.5 GiB ceiling";
        throw std::runtime_error(oss.str());
    }

    const u64 vmhwm = read_vmhwm_bytes();
    const u64 max_vmhwm = 8ULL << 30U;  // 8.0 GiB ceiling (target ~6.0 GiB)
    std::cout << "[INFO] 1.50 GiB leaf: M=" << engine.stats().last_ntt_len
              << " peak_vram_MiB=" << (engine.stats().peak_vram_bytes >> 20U)
              << " peak_pinned_MiB=" << (engine.stats().peak_pinned_bytes >> 20U)
              << " VmHWM_MiB=" << (vmhwm >> 20U) << "\n";
    if (vmhwm > max_vmhwm) {
        std::ostringstream oss;
        oss << "VmHWM=" << (vmhwm >> 20U) << " MiB exceeds 8192 MiB ceiling";
        throw std::runtime_error(oss.str());
    }

    std::cout << "[PASS] test_cuda_1_5gio_leaf_vram_vmhwm\n";
}

}  // namespace

int main(int argc, char** argv) {
    bool run_full_leaf = false;
    bool quick_mode = false;
    for (int i = 1; i < argc; ++i) {
        if (std::strcmp(argv[i], "--full-leaf") == 0) {
            run_full_leaf = true;
        } else if (std::strcmp(argv[i], "--quick") == 0) {
            quick_mode = true;
        }
    }

    try {
        test_cuda_bailey_smem_256_all_radices(quick_mode);
        test_cuda_gpu_garner_max_carry_chain(quick_mode);
        test_cuda_ooc_leaf_r3_zero_residual();
        if (run_full_leaf) {
            test_cuda_1_5gio_leaf_vram_vmhwm();
        }
    } catch (const std::exception& ex) {
        std::cerr << "[FAIL] " << ex.what() << "\n";
        return 1;
    }
    std::cout << "ALL CUDA DEVICE TESTS PASS\n";
    return 0;
}
