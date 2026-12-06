#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/primes_ntt.cuh"
#include "../include/protocol.hpp"

#include <cuda_runtime.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <unistd.h>
#include <vector>

namespace {

static_assert(fibcuda::NTT_HOST_STAGE_BYTES <= (64ULL << 20),
              "host staging buffer must remain <= 64 MiB");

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

std::vector<uint64_t> host_ref_mul(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
    if (a.empty() || b.empty()) {
        return {};
    }
    std::vector<uint64_t> res(a.size() + b.size(), 0ULL);
    for (size_t i = 0; i < a.size(); ++i) {
        uint64_t carry = 0ULL;
        for (size_t j = 0; j < b.size(); ++j) {
            __extension__ unsigned __int128 cur =
                static_cast<unsigned __int128>(a[i]) * static_cast<unsigned __int128>(b[j]) +
                static_cast<unsigned __int128>(res[i + j]) +
                static_cast<unsigned __int128>(carry);
            res[i + j] = static_cast<uint64_t>(cur);
            carry = static_cast<uint64_t>(cur >> 64);
        }
        res[i + b.size()] += carry;
    }
    while (!res.empty() && res.back() == 0ULL) {
        res.pop_back();
    }
    return res;
}

std::vector<uint64_t> square_host_via_ntt_len(const std::vector<uint64_t>& limbs, uint64_t n_fft) {
    uint64_t bitlen = fibcuda::limbs_bitlen(limbs.data(), limbs.size());
    std::vector<uint64_t> r1(static_cast<size_t>(n_fft), 0ULL);
    std::vector<uint64_t> r2(static_cast<size_t>(n_fft), 0ULL);
    fibcuda::ntt_unpack_64to48_host(limbs.data(), limbs.size(), bitlen, n_fft, r1.data());
    std::memcpy(r2.data(), r1.data(), static_cast<size_t>(n_fft) * sizeof(uint64_t));

    fibcuda::ntt_4step_forward_host(r1.data(), n_fft, 0, true);
    fibcuda::ntt_4step_inverse_host(r1.data(), n_fft, 0, false);

    fibcuda::ntt_4step_forward_host(r2.data(), n_fft, 1, true);
    fibcuda::ntt_4step_inverse_host(r2.data(), n_fft, 1, false);

    std::vector<uint64_t> words;
    int final_carry = 0;
    fibcuda::ntt_crt_carry_host_resolve(r1.data(), r2.data(), static_cast<size_t>(n_fft), words, final_carry);
    assert_true(final_carry == 0, "square_host_via_ntt_len c_out == 0");

    std::vector<uint64_t> out;
    fibcuda::ntt_pack_48to64_host(words.data(), words.size(), out);
    return out;
}

void test_cube_roots_and_4step_dims() {
    assert_true(fibcuda::OMEGA1_3 != 1ULL, "OMEGA1_3 != 1");
    assert_true(fibcuda::ntt_powmod(fibcuda::OMEGA1_3, 3ULL, 0) == 1ULL, "OMEGA1_3^3 == 1");
    assert_true(fibcuda::ntt_mulmod_p1(fibcuda::OMEGA1_3, fibcuda::OMEGA1_3_INV) == 1ULL, "OMEGA1_3*inv==1");
    uint64_t sum1 = fibcuda::ntt_addmod(1ULL, fibcuda::ntt_addmod(fibcuda::OMEGA1_3, fibcuda::OMEGA1_3_INV, fibcuda::P1), fibcuda::P1);
    assert_true(sum1 == 0ULL, "1 + OMEGA1_3 + OMEGA1_3^2 == 0 mod P1");

    assert_true(fibcuda::OMEGA2_3 != 1ULL, "OMEGA2_3 != 1");
    assert_true(fibcuda::ntt_powmod(fibcuda::OMEGA2_3, 3ULL, 1) == 1ULL, "OMEGA2_3^3 == 1");
    assert_true(fibcuda::ntt_mulmod_p2(fibcuda::OMEGA2_3, fibcuda::OMEGA2_3_INV) == 1ULL, "OMEGA2_3*inv==1");
    uint64_t sum2 = fibcuda::ntt_addmod(1ULL, fibcuda::ntt_addmod(fibcuda::OMEGA2_3, fibcuda::OMEGA2_3_INV, fibcuda::P2), fibcuda::P2);
    assert_true(sum2 == 0ULL, "1 + OMEGA2_3 + OMEGA2_3^2 == 0 mod P2");

    for (unsigned int k = 2u; k <= 30u; ++k) {
        uint64_t n = 3ULL << k;
        assert_true(fibcuda::ntt_is_valid_len(n), "3*2^k must be valid NTT len");
        uint64_t n1 = 0ULL, n2 = 0ULL;
        fibcuda::ntt_4step_dims(n, n1, n2);
        assert_true(n1 > 0ULL && n2 > 0ULL && n1 * n2 == n, "n1*n2 == n");
        assert_true((n2 % n1) == 0ULL, "n1 must divide n2");
        assert_true(fibcuda::ntt_twiddle_bytes(n) <= fibcuda::ntt_twiddle_budget_bytes(n), "twiddle budget");
    }
    assert_true(!fibcuda::ntt_is_valid_len(3ULL << 31), "3*2^31 exceeds J3 cap");
    assert_true(!fibcuda::ntt_is_valid_len(5ULL << 10), "5*2^10 invalid");
}

void test_mixed_radix_roundtrip_and_square_equiv() {
    uint64_t rng = 0x3141592653589793ULL;
    for (int p = 0; p < 2; ++p) {
        uint64_t mod = fibcuda::ntt_prime_of(p);
        for (unsigned int k : {2u, 3u, 4u, 5u, 7u, 10u, 15u}) {
            uint64_t n = 3ULL << k;
            std::vector<uint64_t> orig(static_cast<size_t>(n));
            for (size_t i = 0; i < orig.size(); ++i) {
                orig[i] = splitmix64(rng) % mod;
            }
            std::vector<uint64_t> buf = orig;
            fibcuda::ntt_4step_forward_host(buf.data(), n, p, false);
            fibcuda::ntt_4step_inverse_host(buf.data(), n, p, true);
            assert_true(buf == orig, "INTT(NTT(a)) == a for N = 3*2^k");
        }
    }

    // Squaring via N_mixed = 3*2^9 = 1536 must match N_pow2 = 2^11 = 2048 bit-for-bit and schoolbook.
    for (size_t num_limbs : {size_t{420}, size_t{500}}) {
        std::vector<uint64_t> a(num_limbs);
        for (size_t i = 0; i < num_limbs; ++i) {
            a[i] = splitmix64(rng);
        }
        uint64_t l_words = fibcuda::ntt_num_words_48(fibcuda::limbs_bitlen(a.data(), a.size()));
        uint64_t n_mixed = fibcuda::ntt_next_mixed_len(l_words);
        uint64_t n_pow2 = fibcuda::ntt_next_pow2_len(l_words);
        assert_true((n_mixed % 3ULL) == 0ULL && n_mixed < n_pow2, "expected mixed-radix size < pow2 size");

        std::vector<uint64_t> sq_mixed = square_host_via_ntt_len(a, n_mixed);
        std::vector<uint64_t> sq_pow2 = square_host_via_ntt_len(a, n_pow2);
        std::vector<uint64_t> sq_ref = host_ref_mul(a, a);
        assert_true(sq_mixed == sq_pow2, "squaring via 3*2^k must match 2^(k+2) bit-for-bit");
        assert_true(sq_mixed == sq_ref, "squaring via 3*2^k must match schoolbook");
    }
}

void test_vram_scale_2227e11_and_caps() {
    constexpr size_t kCubTemp = 262144;
    auto check_scale_n = [&](uint64_t n) {
        uint64_t bits = fibcuda::estimate_fib_bitlen(n);
        uint64_t limbs = (bits - 1ULL) / 64ULL + 1ULL;
        uint64_t s_bytes = limbs * 8ULL;
        uint64_t l_words = fibcuda::ntt_num_words_48((bits / 2ULL) + 64ULL);
        uint64_t n_fft = fibcuda::ntt_next_mixed_len(l_words);
        uint64_t req = fibcuda::ntt_vram_alloc_bytes(n_fft, s_bytes, fibcuda::ntt_twiddle_bytes(n_fft), kCubTemp);
        return std::pair<uint64_t, uint64_t>{n_fft, req};
    };

    // 1. L4 24 GiB fits n=5.5e10 with mixed-radix 3*2^28.
    auto r_55e9 = check_scale_n(55000000000ULL);
    assert_true(r_55e9.first == (3ULL << 28), "n=5.5e10 selects 3*2^28");
    assert_true(fibcuda::ntt_vram_fits(r_55e9.second, 23ULL << 30), "5.5e10 fits L4 23 GiB free");

    // 2. n=1.9e11 selects 3*2^30 (~76.50 GB) and fits both 80 GiB and G4 96 GiB.
    auto r_19e10 = check_scale_n(190000000000ULL);
    assert_true(r_19e10.first == (3ULL << 30), "n=1.9e11 selects 3*2^30");
    assert_true(r_19e10.second > 76000000000ULL && r_19e10.second < 77000000000ULL, "1.9e11 V_alloc ~76.5 GB");
    assert_true(fibcuda::ntt_vram_fits(r_19e10.second, 79ULL << 30), "1.9e11 fits 79 GiB free");
    assert_true(fibcuda::ntt_vram_fits(r_19e10.second, 95ULL << 30), "1.9e11 fits G4 95 GiB free");

    // 3. n=2.227e11 selects 3*2^30 (~80.76 GB = 75.21 GiB): passes G4 96 GiB, refuses 80 GiB.
    auto r_2227 = check_scale_n(222700000000ULL);
    assert_true(r_2227.first == (3ULL << 30), "n=2.227e11 selects 3*2^30");
    assert_true(r_2227.second > 80000000000ULL && r_2227.second < 81500000000ULL, "2.227e11 V_alloc ~80.76 GB");
    assert_true(fibcuda::ntt_vram_fits(r_2227.second, 95ULL << 30), "2.227e11 passes G4 95 GiB free");
    assert_true(!fibcuda::ntt_vram_fits(r_2227.second, 80ULL << 30), "2.227e11 refuses 80 GiB free (OOM exit 4)");

    uint64_t max_g4 = fibcuda::ntt_max_supported_n_for_vram(95ULL << 30, kCubTemp);
    uint64_t max_a100 = fibcuda::ntt_max_supported_n_for_vram(79ULL << 30, kCubTemp);
    assert_true(max_g4 >= 222700000000ULL, "G4 96 GiB max_supported_n >= 2.227e11");
    assert_true(max_a100 >= 190000000000ULL && max_a100 < 222700000000ULL, "80 GiB max_supported_n in [1.9e11, 2.227e11)");
}

void test_streamed_host_staging_under_64mib() {
    fibcuda::NttComputeResult res = fibcuda::run_takahashi_host_only_for_test(10000ULL, false);
    assert_true(res.exit_code == 0 && res.doubling_ok, "host F(10000) ok");
    assert_true(!res.fn.empty(), "F(10000) non-empty");

    auto reader = [&](size_t start, size_t count, uint64_t* dst) -> bool {
        if (start + count > res.fn.size()) {
            return false;
        }
        if (count > 0) {
            std::memcpy(dst, res.fn.data() + start, count * sizeof(uint64_t));
        }
        return true;
    };

    char sha_mono[65], sha_stream[65];
    assert_true(fibcuda::compute_fibc_sha256(10000ULL, res.bitlen, res.fn.data(), res.fn.size(), sha_mono), "sha mono");
    // Force multi-chunk streaming with small 17-limb staging cap.
    assert_true(fibcuda::compute_fibc_sha256_streamed(10000ULL, res.bitlen, res.fn.size(), reader, sha_stream, 17u),
                "sha streamed");
    assert_true(std::strcmp(sha_mono, sha_stream) == 0, "streamed sha256 matches monolithic");

    char mod_mono[19], mod_stream[19];
    fibcuda::compute_mod10e18(res.fn.data(), res.fn.size(), mod_mono);
    assert_true(fibcuda::compute_mod10e18_streamed(res.fn.size(), reader, mod_stream, 17u), "mod18 streamed");
    assert_true(std::strcmp(mod_mono, mod_stream) == 0, "streamed mod10e18 matches monolithic");

    char top_mono[19], top_win[19];
    assert_true(fibcuda::compute_top18(res.fn.data(), res.fn.size(), res.bitlen, top_mono), "top18 mono");
    size_t win_cnt = std::min(res.fn.size(), size_t{10});
    assert_true(fibcuda::compute_top18_from_top_window(
        res.fn.data() + (res.fn.size() - win_cnt), win_cnt, res.fn.size(), res.bitlen, top_win), "top18 window");
    assert_true(std::strcmp(top_mono, top_win) == 0, "window top18 matches monolithic");

    char raw_a[] = "/tmp/fibaccel_scale_mono_XXXXXX";
    char raw_b[] = "/tmp/fibaccel_scale_strm_XXXXXX";
    int fd_a = mkstemp(raw_a);
    int fd_b = mkstemp(raw_b);
    assert_true(fd_a >= 0 && fd_b >= 0, "mkstemp");
    close(fd_a);
    close(fd_b);

    assert_true(fibcuda::write_fibc_file(raw_a, 10000ULL, res.bitlen, res.fn.data(), res.fn.size(), false), "write mono");
    assert_true(fibcuda::write_fibc_file_streamed(raw_b, 10000ULL, res.bitlen, res.fn.size(), reader, false, 17u),
                "write streamed");

    auto read_all = [](const char* path) -> std::vector<uint8_t> {
        FILE* fp = std::fopen(path, "rb");
        assert_true(fp != nullptr, "open written fibc");
        std::fseek(fp, 0, SEEK_END);
        long sz = std::ftell(fp);
        std::fseek(fp, 0, SEEK_SET);
        std::vector<uint8_t> buf(static_cast<size_t>(sz));
        assert_true(sz > 0 && std::fread(buf.data(), 1, static_cast<size_t>(sz), fp) == static_cast<size_t>(sz), "read fibc");
        std::fclose(fp);
        return buf;
    };
    assert_true(read_all(raw_a) == read_all(raw_b), "streamed raw FIBC matches monolithic byte-for-byte");

    assert_true(fibcuda::write_fibc_file(raw_a, 10000ULL, res.bitlen, res.fn.data(), res.fn.size(), true), "write zstd mono");
    assert_true(fibcuda::write_fibc_file_streamed(raw_b, 10000ULL, res.bitlen, res.fn.size(), reader, true, 17u),
                "write zstd streamed");
    assert_true(read_all(raw_a) == read_all(raw_b), "streamed zstd FIBC matches monolithic byte-for-byte");

    unlink(raw_a);
    unlink(raw_b);
}

int run_gpu_scale_tests() {
    int dev_count = 0;
    cudaError_t err = cudaGetDeviceCount(&dev_count);
    if (err != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr, "test_vram_scale: no CUDA GPU available (%s)\n",
                     (err != cudaSuccess) ? cudaGetErrorString(err) : "device count = 0");
        return 4;
    }

    // Verify GPU mixed-radix 3*2^k roundtrip + squaring equivalence vs 2^(k+2).
    uint64_t rng = 0xfeedfacecafebeefULL;
    for (size_t num_limbs : {size_t{420}, size_t{500}}) {
        std::vector<uint64_t> a(num_limbs);
        for (size_t i = 0; i < num_limbs; ++i) {
            a[i] = splitmix64(rng);
        }
        std::vector<uint64_t> gpu_sq;
        assert_true(fibcuda::ntt_square_limbs_gpu(a, gpu_sq) == 0, "ntt_square_limbs_gpu mixed-radix");
        std::vector<uint64_t> want_sq = host_ref_mul(a, a);
        assert_true(gpu_sq == want_sq, "GPU mixed-radix squaring matches schoolbook");
    }

    std::printf("PASS: all cuda-ntt mixed-radix & VRAM scale GPU tests\n");
    return 0;
}

} // namespace

int main(int argc, char** argv) {
    if (argc > 1 && std::strcmp(argv[1], "--gpu") == 0) {
        return run_gpu_scale_tests();
    }

    test_cube_roots_and_4step_dims();
    test_mixed_radix_roundtrip_and_square_equiv();
    test_vram_scale_2227e11_and_caps();
    test_streamed_host_staging_under_64mib();
    std::printf("PASS: all cuda-ntt mixed-radix & VRAM scale host tests (0 CU)\n");
    return 0;
}
