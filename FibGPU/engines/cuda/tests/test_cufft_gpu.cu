#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

namespace {

void assert_true(bool cond, const char* msg) {
    if (!cond) {
        std::fprintf(stderr, "FAIL: %s\n", msg);
        std::exit(1);
    }
}

std::vector<uint64_t> host_fib_exact(uint64_t n) {
    if (n == 0ULL) {
        return {};
    }
    std::vector<uint64_t> a{0ULL}, b{1ULL};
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

} // namespace

int main() {
    // Allow slow FP64 in GPU unit suite so T4/L4/G4 can also run functional parity tests.
    if (fibcuda::check_cufft_device_preflight(true) != 0) {
        std::fprintf(stderr, "test_cufft_gpu: no CUDA GPU available\n");
        return 4;
    }

    // Direct GPU cuFFT squaring parity on F(1674) and F(200000).
    for (uint64_t n : {1674ULL, 5000ULL, 10000ULL}) {
        std::vector<uint64_t> x = host_fib_exact(n);
        std::vector<uint64_t> gpu_sq;
        double step_roe = 0.0;
        assert_true(fibcuda::cufft_square_limbs_gpu(x, gpu_sq, step_roe) == 0, "cufft_square_limbs_gpu");
        assert_true(step_roe < fibcuda::MAX_ACCEPTED_ROE, "cufft_square maxROE < 0.40");

        std::vector<uint64_t> cpu_sq(x.size() * 2, 0ULL);
        for (size_t i = 0; i < x.size(); ++i) {
            uint64_t carry = 0ULL;
            for (size_t j = 0; j < x.size(); ++j) {
                __extension__ unsigned __int128 cur =
                    static_cast<unsigned __int128>(x[i]) * x[j] + cpu_sq[i + j] + carry;
                cpu_sq[i + j] = static_cast<uint64_t>(cur);
                carry = static_cast<uint64_t>(cur >> 64);
            }
            cpu_sq[i + x.size()] += carry;
        }
        while (!cpu_sq.empty() && cpu_sq.back() == 0ULL) {
            cpu_sq.pop_back();
        }
        assert_true(gpu_sq == cpu_sq, "GPU cuFFT squaring == exact CPU squaring");
    }

    // 26 golden indices from fibonacci_golden.json + 10^6, 10^7, 10^8.
    static constexpr uint64_t golden_ns[26] = {
        0ULL, 1ULL, 2ULL, 3ULL, 4ULL, 5ULL, 10ULL, 20ULL, 50ULL, 92ULL, 93ULL, 94ULL, 100ULL,
        128ULL, 256ULL, 512ULL, 1000ULL, 1024ULL, 2000ULL, 2048ULL, 5000ULL, 8192ULL, 10000ULL,
        50000ULL, 100000ULL, 200000ULL
    };

    static constexpr uint64_t primes[8] = {
        5764607523034235009ULL,
        6123456789012345773ULL,
        6891234567890123467ULL,
        7234567890123456823ULL,
        7789012345678901279ULL,
        8123456789012345743ULL,
        8567890123456789067ULL,
        9123456789012345697ULL
    };

    for (uint64_t gn : golden_ns) {
        fibcuda::CufftComputeResult res = fibcuda::run_takahashi_cufft(gn, true);
        assert_true(res.exit_code == 0, "golden GPU run exit_code == 0");
        assert_true(res.doubling_ok, "golden GPU doubling_ok");
        assert_true(res.max_roe < fibcuda::MAX_ACCEPTED_ROE, "golden max_roe < 0.40");

        if (gn <= 10000ULL) {
            std::vector<uint64_t> exact = host_fib_exact(gn);
            assert_true(res.fn == exact, "golden GPU exact limb match");
        }

        uint64_t fn_mod[8], fnm1_mod[8];
        for (int i = 0; i < 8; ++i) {
            fn_mod[i] = fibcuda::reduce_limbs_mod_u64(res.fn.data(), res.fn.size(), primes[i]);
            fnm1_mod[i] = fibcuda::reduce_limbs_mod_u64(res.fnm1.data(), res.fnm1.size(), primes[i]);
        }
        assert_true(fibcuda::check_cassini_residues(gn, primes, fn_mod, fnm1_mod), "golden GPU Cassini");
    }

    struct ScaleSpec {
        uint64_t n;
        uint64_t bitlen;
        size_t limbs;
        const char* sci;
    } scales[3] = {
        {1000000ULL, 694241ULL, 10848, "1.953282e+208987"},
        {10000000ULL, 6942418ULL, 108476, "1.129834e+2089876"},
        {100000000ULL, 69424191ULL, 1084753, "4.737103e+20898763"}
    };

    for (const auto& sc : scales) {
        fibcuda::CufftComputeResult res = fibcuda::run_takahashi_cufft(sc.n, true);
        assert_true(res.exit_code == 0, "scale GPU exit_code == 0");
        assert_true(res.bitlen == sc.bitlen, "scale GPU bitlen");
        assert_true(res.fn.size() == sc.limbs, "scale GPU num_limbs");
        assert_true(res.doubling_ok, "scale GPU doubling_ok");
        assert_true(res.max_roe < fibcuda::MAX_ACCEPTED_ROE, "scale GPU max_roe < 0.40");

        char sci[fibcuda::SCI_BUF_CAP];
        assert_true(fibcuda::format_sci(res.fn.data(), res.fn.size(), res.bitlen, 7, sci, sizeof(sci)), "scale sci");
        assert_true(std::strcmp(sci, sc.sci) == 0, "scale GPU sci match");

        uint64_t fn_mod[8], fnm1_mod[8];
        for (int i = 0; i < 8; ++i) {
            fn_mod[i] = fibcuda::reduce_limbs_mod_u64(res.fn.data(), res.fn.size(), primes[i]);
            fnm1_mod[i] = fibcuda::reduce_limbs_mod_u64(res.fnm1.data(), res.fnm1.size(), primes[i]);
        }
        assert_true(fibcuda::check_cassini_residues(sc.n, primes, fn_mod, fnm1_mod), "scale GPU Cassini");
    }

    // CUDA-ANOM-06: start_bit < 0 must fail cleanly with exit code 4.
    {
        fibcuda::CufftComputeResult bad{};
        std::vector<uint64_t> a{1ULL}, c{1ULL};
        assert_true(fibcuda::cufft_run_gpu_takahashi(100ULL, -1, 0, a, c, bad) == 4,
                    "cufft_run_gpu_takahashi start_bit < 0 -> 4");
        assert_true(bad.exit_code == 4, "cufft_run_gpu_takahashi start_bit < 0 exit_code == 4");
    }

    std::printf("PASS: all cuda-cufft GPU tests\n");
    return 0;
}
