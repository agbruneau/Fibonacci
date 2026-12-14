#include "carry_2pass.hpp"
#include "mul_sub.hpp"
#include "odirect_spill.hpp"
#include "pipeline_cuda_ops.hpp"
#include "protocol_jsonl.hpp"

#include <cuda_runtime.h>
#include <gmp.h>

#include <cassert>
#include <chrono>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <dirent.h>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

namespace {

constexpr uint64_t kMiB = 1024ULL * 1024ULL;
constexpr uint64_t kGiB = 1024ULL * kMiB;

[[nodiscard]] int64_t read_cached_bytes() {
    std::ifstream f("/proc/meminfo");
    std::string line;
    int64_t cached = 0;
    while (std::getline(f, line)) {
        if (line.rfind("Cached:", 0) == 0) {
            std::istringstream iss(line.substr(7));
            uint64_t kib = 0ULL;
            if (iss >> kib) {
                cached = static_cast<int64_t>(kib * 1024ULL);
            }
            break;
        }
    }
    return cached;
}

[[nodiscard]] size_t count_spill_files(const std::string& dir) {
    DIR* d = ::opendir(dir.c_str());
    if (d == nullptr) {
        return 0ULL;
    }
    size_t count = 0ULL;
    while (struct dirent* ent = ::readdir(d)) {
        std::string name(ent->d_name);
        if (name.find(".spill") != std::string::npos) {
            ++count;
        }
    }
    ::closedir(d);
    return count;
}

void gmp_sqr(const uint64_t* in, size_t len, std::vector<uint64_t>& out) {
    out.assign(len * 2ULL, 0ULL);
    if (len == 0ULL) {
        return;
    }
    mpn_sqr(reinterpret_cast<mp_limb_t*>(out.data()), reinterpret_cast<const mp_limb_t*>(in),
            static_cast<mp_size_t>(len));
    while (!out.empty() && out.back() == 0ULL) {
        out.pop_back();
    }
}

void test_fat32_and_guard_rejections() {
    std::cout << "[1/4] Testing FAT32 /mnt/g rejection in ODirectSpillFile...\n";
    std::string err;
    assert(!fib::common::ODirectSpillFile::check_spill_directory("/mnt/g", 64ULL * kMiB, nullptr,
                                                                 err));
    assert(err.find("disk_required_bytes=") != std::string::npos);

    err.clear();
    assert(!fib::common::ODirectSpillFile::check_spill_directory("/mnt/g/spill_sub", 64ULL * kMiB,
                                                                 nullptr, err));
    assert(err.find("forbidden") != std::string::npos);
    std::cout << "  PASS: FAT32 /mnt/g rejected with disk_required_bytes=\n";
}

void test_1gib_odirect_concurrent_with_cuda_dma() {
    std::cout << "[2/4] Testing 1 GiB O_DIRECT + posix_fallocate concurrent with CUDA DMA...\n";
    const std::string spill_dir = "/tmp";
    const size_t initial_spills = count_spill_files(spill_dir);

    constexpr uint64_t kBytes = 1ULL * kGiB;
    constexpr size_t kWords = kBytes / sizeof(uint64_t);

    fib::common::Aligned4KBuffer<uint64_t> src(kWords, false);
    fib::common::Aligned4KBuffer<uint64_t> dst(kWords, false);
    for (size_t i = 0ULL; i < kWords; i += 64ULL) {
        const uint64_t v = 0x9e3779b97f4a7c15ULL ^ (static_cast<uint64_t>(i) * 0xbf58476d1ce4e5b9ULL);
        src[i] = v;
        if (i + 1ULL < kWords) {
            src[i + 1ULL] = ~v;
        }
    }
    // Keep non-strided interior initialized deterministically
    for (size_t i = 2ULL; i < kWords; ++i) {
        if ((i & 63ULL) >= 2ULL) {
            src[i] = static_cast<uint64_t>(i) * 6364136223846793005ULL + 1442695040888963407ULL;
        }
    }

    // Prepare concurrent CUDA DMA stream transfer (256 MiB host->dev->host loop)
    constexpr size_t kDmaBytes = 64ULL * kMiB;
    uint64_t* h_dma = nullptr;
    uint64_t* d_dma = nullptr;
    cudaStream_t dma_stream = nullptr;
    assert(cudaHostAlloc(&h_dma, kDmaBytes, cudaHostAllocDefault) == cudaSuccess);
    assert(cudaMalloc(&d_dma, kDmaBytes) == cudaSuccess);
    assert(cudaStreamCreateWithFlags(&dma_stream, cudaStreamNonBlocking) == cudaSuccess);
    std::memset(h_dma, 0x5a, kDmaBytes);

    std::atomic<bool> stop_dma{false};
    std::thread gpu_thread([&]() {
        while (!stop_dma.load(std::memory_order_acquire)) {
            assert(cudaMemcpyAsync(d_dma, h_dma, kDmaBytes, cudaMemcpyHostToDevice, dma_stream) ==
                   cudaSuccess);
            assert(cudaMemcpyAsync(h_dma, d_dma, kDmaBytes, cudaMemcpyDeviceToHost, dma_stream) ==
                   cudaSuccess);
            assert(cudaStreamSynchronize(dma_stream) == cudaSuccess);
        }
    });

    const int64_t cached_before = read_cached_bytes();

    fib::common::ODirectSpillFile sf;
    std::string io_err;
    assert(sf.create_and_preallocate(spill_dir, "test1g", kBytes, io_err, /*require_direct=*/true));
    assert(sf.direct_active());
    assert(sf.write_range(0ULL, src.data(), kBytes, io_err));
    assert(sf.read_range(0ULL, dst.data(), kBytes, io_err));

    const int64_t cached_after = read_cached_bytes();
    stop_dma.store(true, std::memory_order_release);
    gpu_thread.join();

    sf.unlink_and_close();

    assert(std::memcmp(src.data(), dst.data(), kBytes) == 0);
    const size_t final_spills = count_spill_files(spill_dir);
    assert(final_spills == initial_spills);

    const int64_t delta_cached = cached_after - cached_before;
    const double delta_mib = static_cast<double>(delta_cached) / static_cast<double>(kMiB);
    std::cout << "  Delta Cached = " << delta_mib << " MiB (limit <= 32 MiB), memcmp=0, spills=0\n";
    assert(delta_cached <= static_cast<int64_t>(32ULL * kMiB));

    cudaStreamDestroy(dma_stream);
    cudaFree(d_dma);
    cudaFreeHost(h_dma);
    std::cout << "  PASS: 1 GiB O_DIRECT concurrent with CUDA DMA\n";
}

void test_pipeline_3stage_direct_and_karatsuba_gmp_parity() {
    std::cout << "[3/4] Testing Pipeline3Stage C(ii-b) Karatsuba + direct parity vs GMP...\n";
    // At max_n = 16,000,000 -> max_a_limbs ~ 173,560 -> max_h ~ 86,780 -> max_buf_words_ = 262,144?
    // Wait: let's choose max_n = 15,000,000 (max_a ~ 162,713, max_h ~ 81,357 -> 2*max_h=162,714 -> n_k=2^18=262,144;
    // then l_limbs = 140,000 has n_direct = 3*2^17=393,216 > 262,144 -> forces square_karatsuba_ciib!).
    fib::cuda::Pipeline3Stage pipe;
    pipe.set_tier_override(fib::cuda3p::VRAMTier::CiiB);
    pipe.init(15000000ULL, 8ULL, std::cerr);
    assert(pipe.tier() == fib::cuda3p::VRAMTier::CiiB);

    // 1) At max_n=15M, max_a_limbs=81357, max_half=40679, max_buf=81920.
    //    l_limbs = 75,000 has h=37,500 <= max_half and n_direct=163,840 > 81,920 -> forces C(ii-b) Karatsuba!
    {
        const uint64_t l_limbs = 75000ULL;
        fib::common::Aligned4KBuffer<uint64_t> a(l_limbs, false);
        for (uint64_t i = 0ULL; i < l_limbs; ++i) {
            a[i] = 0xffffffffffffffffULL ^ ((i % 73ULL == 0ULL) ? (i * 0x12345ULL) : 0ULL);
        }
        fib::common::Aligned4KBuffer<uint64_t> gpu_out;
        const size_t got_len = pipe.square_bigint(a.data(), l_limbs, gpu_out);
        std::vector<uint64_t> ref;
        gmp_sqr(a.data(), l_limbs, ref);
        assert(got_len == ref.size());
        assert(std::memcmp(gpu_out.data(), ref.data(), got_len * sizeof(uint64_t)) == 0);
        std::cout << "  PASS C(ii-b) Karatsuba sqr (l=" << l_limbs << "): 0 GMP diff\n" << std::flush;
    }

    // 2) l_limbs = 35,000 has n_direct=81,920 <= max_buf -> executes direct 1-buf path
    {
        const uint64_t l_limbs = 35000ULL;
        fib::common::Aligned4KBuffer<uint64_t> a(l_limbs, false);
        for (uint64_t i = 0ULL; i < l_limbs; ++i) {
            a[i] = 0xffffffffffffffffULL;
        }
        fib::common::Aligned4KBuffer<uint64_t> gpu_out;
        const size_t got_len = pipe.square_bigint(a.data(), l_limbs, gpu_out);
        std::vector<uint64_t> ref;
        gmp_sqr(a.data(), l_limbs, ref);
        assert(got_len == ref.size());
        assert(std::memcmp(gpu_out.data(), ref.data(), got_len * sizeof(uint64_t)) == 0);
        std::cout << "  PASS direct sqr (l=" << l_limbs << "): 0 GMP diff\n";
    }

    // 3) Verify parallel multi-modulus reduction matches sequential reduce_limbs_mod64
    {
        constexpr size_t kLen = 150000ULL;
        std::vector<uint64_t> limbs(kLen);
        for (size_t i = 0ULL; i < kLen; ++i) {
            limbs[i] = (static_cast<uint64_t>(i) * 0x9e3779b97f4a7c15ULL) ^ 0xabcdef0123456789ULL;
        }
        const std::array<uint64_t, 8> mods = {
            5764607523034235009ULL, 6123456789012345773ULL, 6891234567890123467ULL,
            7234567890123456823ULL, 7789012345678901279ULL, 8123456789012345743ULL,
            8567890123456789067ULL, 9123456789012345697ULL};
        std::array<uint64_t, 8> got{};
        fib::common::reduce_limbs_mod_parallel<8>(limbs.data(), limbs.size(), mods, got, 8ULL);
        for (size_t m = 0ULL; m < 8ULL; ++m) {
            const uint64_t want = fib::common::reduce_limbs_mod64(limbs.data(), limbs.size(), mods[m]);
            assert(got[m] == want);
        }
        std::cout << "  PASS reduce_limbs_mod_parallel<8> exact match vs Horner\n";
    }
}

void test_cuda_calc_worker_ipc_v3_and_fault_exit3() {
    std::cout << "[4/4] Testing run_cuda_calc_worker IPC v3 F(2M) + tail fault injection...\n";
    fib::cuda::CudaCalcJob job;
    job.n = 2000000ULL;
    job.threads = 8ULL;
    job.precision = 7;
    job.format = "none";
    job.spill_mode = "auto";

    std::istringstream in(
        "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":3,\"item_index\":0,\"primes\":["
        "\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n");
    std::ostringstream out, err;
    const int rc = fib::cuda::run_cuda_calc_worker(job, in, out, err);
    if (rc != 0) {
        std::cerr << "FAIL run_cuda_calc_worker rc=" << rc << " err=" << err.str() << "\n";
        std::exit(1);
    }
    const std::string s = out.str();
    assert(s.find("\"INIT\"") != std::string::npos);
    assert(s.find("\"cuda-3p64\"") != std::string::npos);
    assert(s.find("\"COMMIT_ITEM\"") != std::string::npos);
    assert(s.find("\"PROOF_ITEM\"") != std::string::npos);
    assert(s.find("\"cassini_ok\":true") != std::string::npos);
    assert(s.find("\"step_check_ok\":true") != std::string::npos);
    assert(s.find("\"tail_zero_ok\":true") != std::string::npos);
    assert(s.find("\"DONE\"") != std::string::npos);

    // Fault injection red->green: tail_zero_bit triggers sentinel exit 3!
    ::setenv("FIBCPUGPU_TEST_FAULT", "tail_zero_bit", 1);
    std::istringstream in_f;
    std::ostringstream out_f, err_f;
    const int rc_fault = fib::cuda::run_cuda_calc_worker(job, in_f, out_f, err_f);
    ::unsetenv("FIBCPUGPU_TEST_FAULT");
    assert(rc_fault == 3);
    assert(err_f.str().find("verification failed") != std::string::npos);
    std::cout << "  PASS: F(2M) IPC v3 PASS + tail_zero_bit fault -> exit 3\n";
}

} // namespace

int main() {
    try {
        test_fat32_and_guard_rejections();
        test_1gib_odirect_concurrent_with_cuda_dma();
        test_pipeline_3stage_direct_and_karatsuba_gmp_parity();
        test_cuda_calc_worker_ipc_v3_and_fault_exit3();
        std::cout << "ALL test_pipeline_spill CHECKS PASSED\n";
        return 0;
    } catch (const std::exception& ex) {
        std::cerr << "FAIL uncaught exception: " << ex.what() << "\n";
        return 1;
    }
}
