#include "cpu_ops.hpp"
#include "digest_3hash.hpp"
#include "fibc_io.hpp"
#include "sci_stream.hpp"
#include "stream_cuda_ops.hpp"
#include "stream_formats.hpp"

#include <cctype>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cuda_runtime.h>
#include <filesystem>
#include <iomanip>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

#define REQUIRE(cond)                                                                              \
    do {                                                                                           \
        if (!(cond)) {                                                                             \
            std::cerr << "FAIL at " << __FILE__ << ":" << __LINE__ << ": " #cond "\n";            \
            std::abort();                                                                          \
        }                                                                                          \
    } while (false)

namespace {

std::string extract_json_string(const std::string& json, const std::string& key) {
    std::string needle = "\"" + key + "\":\"";
    size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return {};
    }
    pos += needle.size();
    size_t end = json.find('"', pos);
    if (end == std::string::npos) {
        return {};
    }
    return json.substr(pos, end - pos);
}

uint64_t extract_json_u64(const std::string& json, const std::string& key) {
    std::string needle = "\"" + key + "\":";
    size_t pos = json.find(needle);
    if (pos == std::string::npos) {
        return UINT64_MAX;
    }
    pos += needle.size();
    return std::strtoull(json.c_str() + pos, nullptr, 10);
}

struct ParsedDone {
    fib::common::Digest3Hash digest{};
    uint64_t bf512_count = 0ULL;
    std::string last_sci;
    std::string sha256_file;
    std::string done_line;
};

ParsedDone run_cpu_digest(uint64_t start, uint64_t end, const std::string& modulus, bool mod_mode,
                          int precision, size_t threads) {
    fib::cpu::StreamJob job{};
    job.start = start;
    job.end = end;
    job.threads = threads;
    job.format = fib::cpu::StreamOutFormat::Digest;
    if (mod_mode) {
        job.modulus = modulus;
        job.modulus_set = true;
    } else {
        job.precision = precision;
        job.precision_set = true;
    }
    std::ostringstream out, err;
    int rc = fib::cpu::run_stream_worker(job, out, err);
    if (rc != 0) {
        std::cerr << "CPU worker failed rc=" << rc << " err=" << err.str() << "\n";
        std::abort();
    }
    std::string text = out.str();
    size_t nl = text.find('\n');
    std::string done = (nl == std::string::npos) ? text : text.substr(nl + 1ULL);
    if (!done.empty() && done.back() == '\n') {
        done.pop_back();
    }
    ParsedDone res{};
    res.done_line = done;
    res.digest.xor64 = std::strtoull(extract_json_string(done, "xor64").c_str(), nullptr, 16);
    res.digest.sum64 = std::strtoull(extract_json_string(done, "sum64").c_str(), nullptr, 16);
    res.digest.indexed_mix_xor64 =
        std::strtoull(extract_json_string(done, "indexed_mix_xor64").c_str(), nullptr, 16);
    res.bf512_count = extract_json_u64(done, "fallback_bf512_count");
    res.last_sci = extract_json_string(done, "last_sci");
    return res;
}

std::string sha256_of_file(const std::string& path) {
    FILE* f = std::fopen(path.c_str(), "rb");
    REQUIRE(f != nullptr);
    fib::common::Sha256 sha;
    std::vector<uint8_t> buf(65536ULL);
    for (;;) {
        size_t n = std::fread(buf.data(), 1ULL, buf.size(), f);
        if (n > 0ULL) {
            sha.update(buf.data(), n);
        }
        if (n < buf.size()) {
            break;
        }
    }
    std::fclose(f);
    auto hex = fib::common::Sha256::to_hex(sha.final());
    return std::string(hex.data(), 64ULL);
}

bool same_digest(const fib::common::Digest3Hash& a, const fib::common::Digest3Hash& b) {
    return a.xor64 == b.xor64 && a.sum64 == b.sum64 &&
           a.indexed_mix_xor64 == b.indexed_mix_xor64;
}

void test_7way_parity_fm12() {
    std::cout << "[TestCudaStream7WayParity] 0..10^8 across 7 moduli (7-way)...\n";
    const char* moduli[] = {"2^64", "10^9+7", "2^61-1", "crt2x32", "65537", "4294967296",
                            "18446744073709551557"};
    constexpr uint64_t kStart = 0ULL;
    constexpr uint64_t kEnd = 100000000ULL;
    constexpr uint64_t kCount = kEnd - kStart + 1ULL;

    for (const char* mod_str : moduli) {
        fib::common::ModulusSpec spec{};
        REQUIRE(fib::common::parse_modulus_spec(mod_str, spec));

        ParsedDone c1 = run_cpu_digest(kStart, kEnd, mod_str, true, 7, 1);
        ParsedDone c4 = run_cpu_digest(kStart, kEnd, mod_str, true, 7, 4);
        ParsedDone c12 = run_cpu_digest(kStart, kEnd, mod_str, true, 7, 12);
        ParsedDone c24 = run_cpu_digest(kStart, kEnd, mod_str, true, 7, 24);
        REQUIRE(same_digest(c1.digest, c4.digest));
        REQUIRE(same_digest(c1.digest, c12.digest));
        REQUIRE(same_digest(c1.digest, c24.digest));

        fib::cuda::CudaDigestResult g_ba_128{};
        fib::cuda::CudaDigestResult g_ba_256{};
        fib::cuda::CudaDigestResult g_lf_256{};
        std::ostringstream err;
        REQUIRE(fib::cuda::run_cuda_mod_blockadd_digest(kStart, kCount, spec, 256, 128, false,
                                                        g_ba_128, err));
        REQUIRE(fib::cuda::run_cuda_mod_blockadd_digest(kStart, kCount, spec, 1024, 256, false,
                                                        g_ba_256, err));
        REQUIRE(fib::cuda::run_cuda_mod_leapfrog32_digest(kStart, kCount, spec, 1024, 256, g_lf_256,
                                                          err));

        if (!same_digest(c1.digest, g_ba_128.digest) || !same_digest(c1.digest, g_ba_256.digest) ||
            !same_digest(c1.digest, g_lf_256.digest)) {
            auto c_hex = c1.digest.hex_triplet();
            auto g1 = g_ba_128.digest.hex_triplet();
            auto g2 = g_ba_256.digest.hex_triplet();
            auto g3 = g_lf_256.digest.hex_triplet();
            std::cerr << "FAIL mod=" << mod_str << " cpu=" << c_hex[0] << "/" << c_hex[1] << "/"
                      << c_hex[2] << " ba128=" << g1[0] << "/" << g1[1] << "/" << g1[2]
                      << " ba256=" << g2[0] << "/" << g2[1] << "/" << g2[2] << " lf256=" << g3[0]
                      << "/" << g3[1] << "/" << g3[2] << "\n";
            std::abort();
        }
        if (std::string(mod_str) == "2^64") {
            auto hex = g_ba_256.digest.hex_triplet();
            REQUIRE(hex[0] == "5e63c8710f048701");
            REQUIRE(hex[1] == "ac5626fcced45757");
            REQUIRE(hex[2] == "bcd2c465d15cc36b");
        }
        std::cout << "  mod=" << std::setw(20) << mod_str << " ba_128=" << std::fixed
                  << std::setprecision(3) << g_ba_128.kernel_ms << "ms ba_256=" << g_ba_256.kernel_ms
                  << "ms lf_256=" << g_lf_256.kernel_ms << "ms PASS\n";
    }
}

void test_sci_stream_parity_and_forced_bf512() {
    std::cout << "[TestCudaSciStreamParityAndForcedBF512] 10^8 at 1B (P=7, P=34) + forced BF512...\n";
    struct GoldenCase {
        int precision;
        const char* xor64;
        const char* sum64;
        const char* mix64;
    };
    const GoldenCase cases[] = {
        {7, "d91e3d981f40006f", "94410f90baf4a4c5", "50190513c57b2f3f"},
        {34, "abdedab181ce2e7e", "1b05e54e251cd318", "6cafd36409d07196"},
    };
    constexpr uint64_t kStart = 1000000000ULL;
    constexpr uint64_t kEnd = 1099999999ULL;

    for (const auto& tc : cases) {
        ParsedDone cpu = run_cpu_digest(kStart, kEnd, "", false, tc.precision, 24);
        REQUIRE(cpu.bf512_count == 0ULL);

        fib::cuda::CudaDigestResult g128{}, g256{};
        std::ostringstream err;
        REQUIRE(fib::cuda::run_cuda_sci_digest(kStart, kEnd, tc.precision, 256, 128, 0ULL,
                                               UINT64_MAX, g128, err));
        REQUIRE(fib::cuda::run_cuda_sci_digest(kStart, kEnd, tc.precision, 1024, 256, 0ULL,
                                               UINT64_MAX, g256, err));
        REQUIRE(g128.bf512_count == 0ULL);
        REQUIRE(g256.bf512_count == 0ULL);
        REQUIRE(same_digest(cpu.digest, g128.digest));
        REQUIRE(same_digest(cpu.digest, g256.digest));
        auto hex = g256.digest.hex_triplet();
        REQUIRE(hex[0] == tc.xor64);
        REQUIRE(hex[1] == tc.sum64);
        REQUIRE(hex[2] == tc.mix64);
        std::string g_last = fib::common::format_sci_from_qe(g256.last_q, g256.last_e10, tc.precision);
        REQUIRE(g_last == cpu.last_sci);
        std::cout << "  1B..1B+10^8 P=" << tc.precision << " gpu128=" << std::fixed
                  << std::setprecision(3) << g128.kernel_ms << "ms gpu256=" << g256.kernel_ms
                  << "ms mix=" << hex[2] << " bf512=0 PASS\n";
    }

    for (int p : {7, 34}) {
        fib::common::SciStreamStats cpu_mod{};
        REQUIRE(fib::common::run_sci_stream_slice(
            251ULL, 14560ULL, p, cpu_mod,
            [](uint64_t, fib::common::detail::SciU128, uint64_t) -> bool { return true; }, 70ULL));
        fib::cuda::CudaDigestResult g_mod{};
        std::ostringstream err;
        REQUIRE(fib::cuda::run_cuda_sci_digest(251ULL, 14560ULL, p, 32, 128, 70ULL, UINT64_MAX,
                                               g_mod, err));
        REQUIRE(g_mod.bf512_count == cpu_mod.bf512_fallbacks);
        REQUIRE(g_mod.bf512_count == 205ULL);
        REQUIRE(same_digest(cpu_mod.digest, g_mod.digest));

        constexpr uint64_t kRolloverN = 86974243384ULL;
        fib::common::SciStreamStats cpu_ro{};
        std::string cpu_ro_term;
        REQUIRE(fib::common::run_sci_stream_slice(
            kRolloverN, kRolloverN, p, cpu_ro,
            [&](uint64_t, fib::common::detail::SciU128 q, uint64_t e_out) -> bool {
                cpu_ro_term = fib::common::format_sci_from_qe(q, e_out, p);
                return true;
            },
            1ULL));
        REQUIRE(cpu_ro.bf512_fallbacks == 1ULL);

        fib::cuda::CudaDigestResult g_ro{};
        REQUIRE(fib::cuda::run_cuda_sci_digest(kRolloverN - 4ULL, kRolloverN + 4ULL, p, 4, 32,
                                               0ULL, kRolloverN, g_ro, err));
        REQUIRE(g_ro.bf512_count == 1ULL);
        fib::common::SciStreamStats cpu_ro_win{};
        REQUIRE(fib::common::run_sci_stream_slice(
            kRolloverN - 4ULL, kRolloverN + 4ULL, p, cpu_ro_win,
            [](uint64_t, fib::common::detail::SciU128, uint64_t) -> bool { return true; },
            0ULL));
        REQUIRE(same_digest(cpu_ro_win.digest, g_ro.digest));

        fib::cuda::CudaDigestResult g_ro_single{};
        REQUIRE(fib::cuda::run_cuda_sci_digest(kRolloverN, kRolloverN, p, 1, 32, 1ULL, kRolloverN,
                                               g_ro_single, err));
        REQUIRE(g_ro_single.bf512_count == 1ULL);
        std::string gpu_ro_term =
            fib::common::format_sci_from_qe(g_ro_single.last_q, g_ro_single.last_e10, p);
        REQUIRE(gpu_ro_term == cpu_ro_term);
        std::cout << "  forced tiebreak_bf512 P=" << p << " mod70=205/205 rollover=" << gpu_ro_term
                  << " PASS\n";
    }

    for (int p : {7, 34}) {
        constexpr uint64_t kS = 251ULL;
        constexpr uint64_t kCount = 70000ULL;
        const bool use_u192 = (p >= 19);
        uint64_t *d_lo = nullptr, *d_hi = nullptr, *d_e = nullptr;
        REQUIRE(cudaMalloc(&d_lo, kCount * sizeof(uint64_t)) == cudaSuccess);
        REQUIRE(cudaMalloc(&d_e, kCount * sizeof(uint64_t)) == cudaSuccess);
        if (use_u192) {
            REQUIRE(cudaMalloc(&d_hi, kCount * sizeof(uint64_t)) == cudaSuccess);
        }
        uint64_t bf = 0ULL;
        double ms = 0.0;
        std::ostringstream err;
        REQUIRE(fib::cuda::run_cuda_sci_smem_transpose_vram(kS, kCount, p, d_lo, d_hi, d_e, &bf, 64,
                                                            0ULL, ms, err));
        std::vector<uint64_t> h_lo(kCount), h_e(kCount), h_hi(use_u192 ? kCount : 0ULL);
        REQUIRE(cudaMemcpy(h_lo.data(), d_lo, kCount * sizeof(uint64_t), cudaMemcpyDeviceToHost) ==
                cudaSuccess);
        REQUIRE(cudaMemcpy(h_e.data(), d_e, kCount * sizeof(uint64_t), cudaMemcpyDeviceToHost) ==
                cudaSuccess);
        if (use_u192) {
            REQUIRE(cudaMemcpy(h_hi.data(), d_hi, kCount * sizeof(uint64_t),
                               cudaMemcpyDeviceToHost) == cudaSuccess);
        }
        (void)cudaFree(d_lo);
        (void)cudaFree(d_e);
        if (d_hi != nullptr) {
            (void)cudaFree(d_hi);
        }
        fib::common::SciStreamStats st{};
        std::vector<fib::common::detail::SciU128> ref_q;
        std::vector<uint64_t> ref_e;
        ref_q.reserve(kCount);
        ref_e.reserve(kCount);
        REQUIRE(fib::common::run_sci_stream_slice(
            kS, kS + kCount - 1ULL, p, st,
            [&](uint64_t, fib::common::detail::SciU128 q, uint64_t e_out) -> bool {
                ref_q.push_back(q);
                ref_e.push_back(e_out);
                return true;
            }));
        REQUIRE(bf == st.bf512_fallbacks);
        for (uint64_t i = 0ULL; i < kCount; ++i) {
            REQUIRE(h_lo[i] == ref_q[i].lo);
            if (use_u192) {
                REQUIRE(h_hi[i] == ref_q[i].hi);
            }
            REQUIRE(h_e[i] == ref_e[i]);
        }
        std::cout << "  smem_transpose P=" << p << " 70000 terms parity PASS\n";
    }
}

void test_vram_coalescing_and_file_parity() {
    std::cout << "[TestCudaVramCoalescingAndFileParity] Raw 100B, GDDR7 coalescing (>=750 Go/s), 10K files...\n";
    std::ostringstream err;
    REQUIRE(fib::cuda::init_cuda_device(err));

    fib::common::ModulusSpec mod264{};
    REQUIRE(fib::common::parse_modulus_spec("2^64", mod264));
    fib::cuda::CudaDigestResult raw_res{};
    REQUIRE(fib::cuda::run_cuda_mod_blockadd_digest(0ULL, 100000000001ULL, mod264, 240, 256,
                                                    true, raw_res, err));
    std::cout << "  raw xor64 0..100B kernel_ms=" << std::fixed << std::setprecision(3)
              << raw_res.kernel_ms << " ms (<50 ms) xor=" << raw_res.digest.hex_triplet()[0]
              << "\n";
    REQUIRE(raw_res.kernel_ms < 50.0);

    constexpr uint64_t kVramCount = 1000000000ULL;
    const size_t vram_bytes = static_cast<size_t>(kVramCount) * sizeof(uint64_t);
    uint64_t* d_vram = nullptr;
    REQUIRE(cudaMalloc(&d_vram, vram_bytes) == cudaSuccess);

    double warm_ms = 0.0;
    double lf_ms = 0.0;
    REQUIRE(fib::cuda::run_cuda_mod_leapfrog32_vram(0ULL, kVramCount, mod264, d_vram, 120, 128,
                                                    warm_ms, err));
    REQUIRE(fib::cuda::run_cuda_mod_leapfrog32_vram(0ULL, kVramCount, mod264, d_vram, 120, 128,
                                                    lf_ms, err));
    double lf_gbps = 8000.0 / lf_ms;
    for (uint64_t idx : {0ULL, 1ULL, 31ULL, 32ULL, 1234567ULL, kVramCount - 1ULL}) {
        uint64_t gpu_val = 0ULL;
        REQUIRE(cudaMemcpy(&gpu_val, d_vram + idx, sizeof(uint64_t), cudaMemcpyDeviceToHost) ==
                cudaSuccess);
        auto [fa, fb] = fib::common::fib_pair_mod_spec(idx, mod264);
        REQUIRE(gpu_val == fa);
    }
    (void)cudaFree(d_vram);
    d_vram = nullptr;
    std::cout << "  GDDR7 Leapfrog Q^32 (0B smem, 8.00 Go): " << std::fixed << std::setprecision(3)
              << lf_ms << " ms => " << std::setprecision(2) << lf_gbps << " Go/s (>=750 Go/s)\n";
    REQUIRE(lf_gbps >= 750.0);

    REQUIRE(cudaMalloc(&d_vram, vram_bytes) == cudaSuccess);
    double smem_warm_ms = 0.0;
    double smem_ms = 0.0;
    REQUIRE(fib::cuda::run_cuda_sci_smem_transpose_vram(251ULL, kVramCount, 7, d_vram, nullptr,
                                                        nullptr, nullptr, 240, 0ULL, smem_warm_ms,
                                                        err));
    REQUIRE(fib::cuda::run_cuda_sci_smem_transpose_vram(251ULL, kVramCount, 7, d_vram, nullptr,
                                                        nullptr, nullptr, 240, 0ULL, smem_ms,
                                                        err));
    double smem_gbps = 8000.0 / smem_ms;
    for (uint64_t idx : {0ULL, 1ULL, 31ULL, 511ULL, 512ULL, 1023ULL, 1024ULL, 16384ULL,
                         131072ULL, kVramCount - 1ULL}) {
        uint64_t gpu_q = 0ULL;
        REQUIRE(cudaMemcpy(&gpu_q, d_vram + idx, sizeof(uint64_t), cudaMemcpyDeviceToHost) ==
                cudaSuccess);
        fib::common::SciStreamStats ref_st{};
        fib::common::detail::SciU128 ref_q{};
        REQUIRE(fib::common::run_sci_stream_slice(
            251ULL + idx, 251ULL + idx, 7, ref_st,
            [&](uint64_t, fib::common::detail::SciU128 q, uint64_t) -> bool {
                ref_q = q;
                return true;
            }));
        REQUIRE(gpu_q == ref_q.lo);
    }
    (void)cudaFree(d_vram);
    d_vram = nullptr;
    std::cout << "  GDDR7 smem 32x33 transpose (8.00 Go): " << std::fixed << std::setprecision(3)
              << smem_ms << " ms => " << std::setprecision(2) << smem_gbps << " Go/s (>=750 Go/s)\n";
    REQUIRE(smem_gbps >= 750.0);

    namespace fs = std::filesystem;
    fs::path tmp_dir = fs::temp_directory_path() / "fibcpugpu_cuda_file_parity";
    fs::create_directories(tmp_dir);

    for (int p : {7, 34}) {
        std::string p_cpu = (tmp_dir / ("cpu_p" + std::to_string(p) + ".fibs")).string();
        std::string p_gpu = (tmp_dir / ("gpu_p" + std::to_string(p) + ".fibs")).string();
        std::string p_ipc = (tmp_dir / ("gpu_p" + std::to_string(p) + ".ipc")).string();
        std::string p_gpu_b = (tmp_dir / ("gpu_b_p" + std::to_string(p) + ".fibs")).string();

        fib::cpu::StreamJob cjob{};
        cjob.start = 0ULL;
        cjob.end = 10000ULL;
        cjob.precision = p;
        cjob.precision_set = true;
        cjob.format = fib::cpu::StreamOutFormat::SciBin;
        cjob.out_path = p_cpu;
        std::ostringstream cout_s, cerr_s;
        REQUIRE(fib::cpu::run_stream_worker(cjob, cout_s, cerr_s) == 0);

        fib::cuda::CudaStreamJob gjob{};
        gjob.start = 0ULL;
        gjob.end = 10000ULL;
        gjob.precision = p;
        gjob.precision_set = true;
        gjob.format = fib::cuda::StreamOutFormat::SciBin;
        gjob.out_path = p_gpu;
        std::ostringstream gout_s, gerr_s;
        REQUIRE(fib::cuda::run_stream_cuda_worker(gjob, gout_s, gerr_s) == 0);

        std::string sha_cpu = sha256_of_file(p_cpu);
        std::string sha_gpu = sha256_of_file(p_gpu);
        REQUIRE(sha_cpu == sha_gpu);

        fib::cuda::CudaStreamJob gjob_b = gjob;
        gjob_b.out_path.clear();
        gjob_b.ipc_out_path = p_ipc;
        std::ostringstream bin_out(std::ios::binary);
        gerr_s.str("");
        REQUIRE(fib::cuda::run_stream_cuda_worker(gjob_b, bin_out, gerr_s) == 0);
        {
            std::string raw_b = bin_out.str();
            FILE* fb = std::fopen(p_gpu_b.c_str(), "wb");
            REQUIRE(fb != nullptr);
            REQUIRE(std::fwrite(raw_b.data(), 1ULL, raw_b.size(), fb) == raw_b.size());
            std::fclose(fb);
        }
        REQUIRE(sha256_of_file(p_gpu_b) == sha_cpu);
    }

    for (const char* m : {"2^64", "10^9+7", "2^61-1"}) {
        std::string tag = m;
        for (char& ch : tag) {
            if (!std::isalnum(static_cast<unsigned char>(ch))) {
                ch = '_';
            }
        }
        std::string p_cpu = (tmp_dir / ("cpu_mod_" + tag + ".fibm")).string();
        std::string p_gpu = (tmp_dir / ("gpu_mod_" + tag + ".fibm")).string();

        fib::cpu::StreamJob cjob{};
        cjob.start = 0ULL;
        cjob.end = 10000ULL;
        cjob.modulus = m;
        cjob.modulus_set = true;
        cjob.format = fib::cpu::StreamOutFormat::Mod;
        cjob.out_path = p_cpu;
        std::ostringstream cout_s, cerr_s;
        REQUIRE(fib::cpu::run_stream_worker(cjob, cout_s, cerr_s) == 0);

        fib::cuda::CudaStreamJob gjob{};
        gjob.start = 0ULL;
        gjob.end = 10000ULL;
        gjob.modulus = m;
        gjob.modulus_set = true;
        gjob.format = fib::cuda::StreamOutFormat::Mod;
        gjob.out_path = p_gpu;
        std::ostringstream gout_s, gerr_s;
        REQUIRE(fib::cuda::run_stream_cuda_worker(gjob, gout_s, gerr_s) == 0);

        REQUIRE(sha256_of_file(p_cpu) == sha256_of_file(p_gpu));
    }
    fs::remove_all(tmp_dir);
    std::cout << "  0..10K sci-bin|mod CPU==GPU SHA-256 & Mode B parity PASS\n";
}

void test_100b_perf_gate_fm13() {
    std::cout << "[TestCudaStream100BPerfGate] 0..100B FM-13 latency gates...\n";
    std::ostringstream err;
    fib::common::ModulusSpec mod264{};
    REQUIRE(fib::common::parse_modulus_spec("2^64", mod264));

    fib::cuda::CudaDigestResult mod_res{};
    REQUIRE(fib::cuda::run_cuda_mod_blockadd_digest(0ULL, 100000000001ULL, mod264, 240, 256,
                                                    false, mod_res, err));
    std::cout << "  0..100B mod 2^64 3-hash: " << std::fixed << std::setprecision(3)
              << mod_res.kernel_ms << " ms (<450 ms) digest=" << mod_res.digest.hex_triplet()[0]
              << "/" << mod_res.digest.hex_triplet()[1] << "/" << mod_res.digest.hex_triplet()[2]
              << "\n";
    REQUIRE(mod_res.kernel_ms < 450.0);

    fib::cuda::CudaDigestResult p7_res{};
    REQUIRE(fib::cuda::run_cuda_sci_digest(0ULL, 100000000000ULL, 7, 180, 128, 0ULL, UINT64_MAX,
                                           p7_res, err));
    std::cout << "  0..100B sci P=7: " << std::fixed << std::setprecision(3) << p7_res.kernel_ms
              << " ms (<2000 ms) bf512=" << p7_res.bf512_count
              << " mix=" << p7_res.digest.hex_triplet()[2] << "\n";
    REQUIRE(p7_res.bf512_count == 0ULL);
    REQUIRE(p7_res.kernel_ms < 2000.0);

    fib::cuda::CudaDigestResult p34_res{};
    REQUIRE(fib::cuda::run_cuda_sci_digest(0ULL, 100000000000ULL, 34, 360, 128, 0ULL, UINT64_MAX,
                                           p34_res, err));
    std::cout << "  0..100B sci P=34: " << std::fixed << std::setprecision(3) << p34_res.kernel_ms
              << " ms (<3500 ms) bf512=" << p34_res.bf512_count
              << " mix=" << p34_res.digest.hex_triplet()[2] << "\n";
    REQUIRE(p34_res.bf512_count == 0ULL);
    REQUIRE(p34_res.kernel_ms < 3500.0);
}

} // namespace

int main() {
    test_7way_parity_fm12();
    test_sci_stream_parity_and_forced_bf512();
    test_vram_coalescing_and_file_parity();
    test_100b_perf_gate_fm13();
    std::cout << "ALL test_stream_cuda CHECKS PASSED\n";
    return 0;
}
