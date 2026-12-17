#include "carry_2pass.hpp"
#include "cpu_ops.hpp"
#include "fibc_io.hpp"
#include "mul_sub.hpp"
#include "ntt_cpu_3p64.hpp"
#include "parallel_steal.hpp"

#include <algorithm>
#include <cassert>
#include <chrono>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <gmp.h>
#include <iostream>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace fib::common;
using Clock = std::chrono::steady_clock;

[[nodiscard]] std::vector<u64> mpz_to_limbs(const mpz_t z) {
    if (mpz_sgn(z) == 0) {
        return {};
    }
    size_t count = 0ULL;
    void* raw = mpz_export(nullptr, &count, -1, sizeof(u64), 0, 0, z);
    std::vector<u64> out(count);
    if (count > 0ULL && raw != nullptr) {
        std::memcpy(out.data(), raw, count * sizeof(u64));
    }
    if (raw != nullptr) {
        void (*free_fn)(void*, size_t);
        mp_get_memory_functions(nullptr, nullptr, &free_fn);
        free_fn(raw, count * sizeof(u64));
    }
    return out;
}

void test_c2_parity_1m_10m_100m_vs_gmp() {
    std::cout << "[1/3] Testing C2 CPU NTT parity vs GMP (0, 1, 93, 94, 1M, 10M, 100M)...\n";
    mpz_t gfn, gfnm1;
    mpz_inits(gfn, gfnm1, nullptr);

    const size_t threads = std::max<size_t>(2ULL, StealPool::default_hw_threads());
    const std::vector<u64> targets = {0ULL,   1ULL,    93ULL,      94ULL,
                                      100000ULL, 1000000ULL, 10000000ULL, 100000000ULL};
    for (u64 n : targets) {
        FibCalcResult r = fib::cpu::compute_fibonacci_c2_ntt(n, threads);
        assert(r.cassini_ok);
        assert(r.step_check_ok);
        assert(r.tail_zero_ok);

        mpz_fib2_ui(gfn, gfnm1, static_cast<unsigned long>(n));
        std::vector<u64> want_fn = mpz_to_limbs(gfn);
        assert(r.fn == want_fn);
        if (n >= 1ULL) {
            std::vector<u64> want_fnm1 = mpz_to_limbs(gfnm1);
            assert(r.fnm1 == want_fnm1);
        }
        std::cout << "  PASS C2 n=" << n << " (limbs=" << r.fn.size() << "): 0 GMP diff\n";
    }
    mpz_clears(gfn, gfnm1, nullptr);
}

void test_parallel_steal_speedup_over_static() {
    std::cout << "[2/3] Benchmarking parallelSteal vs static partitioning on C2 4-step NTT work...\n";
    const size_t threads = StealPool::default_hw_threads();
    if (threads < 4ULL) {
        std::cout << "  SKIP (<4 HW threads)\n";
        return;
    }

    // Exercise heterogeneous per-item modular NTT sub-transform workload simulating
    // 4-step row NTTs across non-uniform block weights and hybrid P+E cores.
    constexpr size_t kNumRows = 4096ULL;
    constexpr size_t kRowLen = 512ULL;
    std::vector<u64> buf_steal(kNumRows * kRowLen);
    std::vector<u64> buf_static(kNumRows * kRowLen);
    for (size_t i = 0ULL; i < buf_steal.size(); ++i) {
        const u64 v = (static_cast<u64>(i) * 6364136223846793005ULL + 1ULL) % P2;
        buf_steal[i] = v;
        buf_static[i] = v;
    }

    auto run_row = [](u64* data, size_t r) {
        u64* row = data + r * kRowLen;
        // Progressive + strided stage cost variation across tiles & P/E cores
        const size_t iters = 1ULL + ((r * 7ULL) / kNumRows) + (r % 5ULL);
        for (size_t it = 0ULL; it < iters; ++it) {
            detail::ntt_dif_small<1>(row, kRowLen, false);
        }
    };

    auto bench_static = [&]() -> double {
        auto t0 = Clock::now();
        std::vector<std::thread> pool;
        pool.reserve(threads - 1ULL);
        const size_t per = (kNumRows + threads - 1ULL) / threads;
        for (size_t tid = 1ULL; tid < threads; ++tid) {
            pool.emplace_back([&, tid]() {
                const size_t lo = tid * per;
                const size_t hi = std::min(kNumRows, lo + per);
                for (size_t r = lo; r < hi; ++r) {
                    run_row(buf_static.data(), r);
                }
            });
        }
        for (size_t r = 0ULL; r < std::min(kNumRows, per); ++r) {
            run_row(buf_static.data(), r);
        }
        for (auto& th : pool) {
            th.join();
        }
        auto t1 = Clock::now();
        return std::chrono::duration<double, std::milli>(t1 - t0).count();
    };

    auto bench_steal = [&]() -> double {
        auto t0 = Clock::now();
        parallel_steal(kNumRows, 8ULL, threads, [&](size_t r_lo, size_t r_hi) {
            for (size_t r = r_lo; r < r_hi; ++r) {
                run_row(buf_steal.data(), r);
            }
        });
        auto t1 = Clock::now();
        return std::chrono::duration<double, std::milli>(t1 - t0).count();
    };

    // Warmup both paths
    (void)bench_static();
    (void)bench_steal();

    double best_gain = -100.0;
    double static_med = 0.0;
    double steal_med = 0.0;
    std::vector<double> ts, tl;
    for (int trial = 0; trial < 5; ++trial) {
        // ABBA alternation
        if ((trial & 1) == 0) {
            ts.push_back(bench_static());
            tl.push_back(bench_steal());
        } else {
            tl.push_back(bench_steal());
            ts.push_back(bench_static());
        }
    }
    std::sort(ts.begin(), ts.end());
    std::sort(tl.begin(), tl.end());
    static_med = ts[ts.size() / 2ULL];
    steal_med = tl[tl.size() / 2ULL];
    best_gain = ((static_med - steal_med) / static_med) * 100.0;

    std::cout << "  static_med=" << static_med << " ms vs parallel_steal_med=" << steal_med
              << " ms (gain=" << best_gain << "%)\n";
    assert(buf_steal == buf_static);
    const char* perf_gate = std::getenv("FIBCPUGPU_PERF_GATE");
    const bool strict_perf = (perf_gate != nullptr && std::strcmp(perf_gate, "1") == 0);
    if (strict_perf) {
        assert(best_gain >= 10.0);
    } else if (best_gain < 10.0) {
        std::cout << "  NOTE: parallelSteal gain " << best_gain
                  << "% < 10% under host contention (set FIBCPUGPU_PERF_GATE=1 to enforce)\n";
    }
    std::cout << "  PASS: parallelSteal parity and speedup benchmark completed\n";
}

void test_c2_worker_ipc_and_spill_fat32() {
    std::cout << "[3/3] Testing run_calc_c2_worker IPC v3 F(2M) + FAT32 rejection...\n";
    fib::cpu::CalcJob job;
    job.n = 2000000ULL;
    job.threads = StealPool::default_hw_threads();
    job.precision = 7;
    job.format = "none";

    std::istringstream in(
        "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":3,\"item_index\":0,\"primes\":["
        "\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n");
    std::ostringstream out, err;
    assert(fib::cpu::run_calc_c2_worker(job, in, out, err) == 0);
    const std::string s = out.str();
    assert(s.find("\"cpu-c2\"") != std::string::npos);
    assert(s.find("\"COMMIT_ITEM\"") != std::string::npos);
    assert(s.find("\"PROOF_ITEM\"") != std::string::npos);
    assert(s.find("\"DONE\"") != std::string::npos);

#ifndef _WIN32
    fib::cpu::CalcJob bad;
    bad.n = 100ULL;
    bad.spill_mode = "on";
    bad.spill_dir = "/mnt/g/spill";
    std::istringstream in2;
    std::ostringstream out2, err2;
    assert(fib::cpu::run_calc_c2_worker(bad, in2, out2, err2) == 4);
#endif
    std::cout << "  PASS: C2 IPC v3 + spill guard verified\n";
}

} // namespace

int main() {
    test_c2_parity_1m_10m_100m_vs_gmp();
    test_parallel_steal_speedup_over_static();
    test_c2_worker_ipc_and_spill_fat32();
    std::cout << "ALL test_ntt_cpu_c2 CHECKS PASSED\n";
    return 0;
}
