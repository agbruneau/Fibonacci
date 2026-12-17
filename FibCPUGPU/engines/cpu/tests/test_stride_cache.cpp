#include "cpu_ops.hpp"
#include "l1_tiled.hpp"
#include "ntt_cpu_3p64.hpp"
#include "parallel_steal.hpp"
#include "transform_cache.hpp"

#include <algorithm>
#include <cassert>
#include <chrono>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <gmp.h>
#include <iostream>
#include <random>
#include <sstream>
#include <string>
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

void test_ntt_cpu_3p64_vs_gmp() {
    mpz_t ga, gb, gwant, ggot;
    mpz_inits(ga, gb, gwant, ggot, nullptr);
    std::mt19937_64 rng(0xabcdef0123456789ULL);

    // Test both pseudorandom limbs and maximal saturated all-ones (0xffffffffffffffffULL) carry chains.
    for (int pat = 0; pat < 2; ++pat) {
        for (size_t nlimbs : {size_t{64}, size_t{500}, size_t{8192}, size_t{20000}}) {
            std::vector<u64> a(nlimbs), b(nlimbs);
            if (pat == 0) {
                for (size_t i = 0ULL; i < nlimbs; ++i) {
                    a[i] = rng();
                    b[i] = rng();
                }
                a.back() |= 1ULL;
                b.back() |= 1ULL;
            } else {
                std::fill(a.begin(), a.end(), ~0ULL);
                std::fill(b.begin(), b.end(), ~0ULL);
            }

            std::vector<u64> prod(2ULL * nlimbs + 4ULL, 0ULL);
            size_t np = ntt_mul_3p64(a.data(), a.size(), b.data(), b.size(), prod.data(), 8ULL);

            mpz_import(ga, a.size(), -1, sizeof(u64), 0, 0, a.data());
            mpz_import(gb, b.size(), -1, sizeof(u64), 0, 0, b.data());
            mpz_mul(gwant, ga, gb);
            mpz_import(ggot, np, -1, sizeof(u64), 0, 0, prod.data());
            assert(mpz_cmp(gwant, ggot) == 0);

            // Squaring path parity
            std::vector<u64> sq(2ULL * nlimbs + 4ULL, 0ULL);
            size_t nsq = ntt_mul_3p64(a.data(), a.size(), a.data(), a.size(), sq.data(), 8ULL);
            mpz_mul(gwant, ga, ga);
            mpz_import(ggot, nsq, -1, sizeof(u64), 0, 0, sq.data());
            assert(mpz_cmp(gwant, ggot) == 0);
        }
    }

    // Verify F(1000000) via Takahashi + 3x64b NTT hook matches GMP!
    auto f1m = compute_fibonacci_takahashi(1000000ULL, 8ULL, &cpu_ntt_mul_hook);
    mpz_fib_ui(gwant, 1000000UL);
    assert(f1m.fn == mpz_to_limbs(gwant));
    mpz_clears(ga, gb, gwant, ggot, nullptr);
}

void test_transform_cache_rev14_concurrency_and_eviction() {
    // 1. Domain separation & 512 MiB cap verification
    TransformCache cap_cache(1024ULL); // 1 KiB tight test cap
    auto e1 = cap_cache.get_or_compute({kDomainStrideQ0, 0U, 93ULL, 64ULL},
                                       []() { return std::vector<u64>(64ULL, 11ULL); });
    auto e2 = cap_cache.get_or_compute({kDomainStrideQ1, 0U, 93ULL, 64ULL},
                                       []() { return std::vector<u64>(64ULL, 22ULL); });
    auto e3 = cap_cache.get_or_compute({kDomainStrideQ2, 0U, 93ULL, 64ULL},
                                       []() { return std::vector<u64>(64ULL, 33ULL); });
    assert((*e1)[0] == 11ULL && (*e2)[0] == 22ULL && (*e3)[0] == 33ULL);
    assert(cap_cache.stats().bytes_used <= 1024ULL);
    assert(kDefaultTransformCacheBytes == 512ULL * 1024ULL * 1024ULL);

    // 2. Concurrent multithread TSAN stress
    TransformCache mt_cache(512ULL * 1024ULL * 1024ULL);
    parallel_steal(256ULL, 1ULL, 8ULL, [&](size_t lo, size_t hi) {
        for (size_t iter = lo; iter < hi; ++iter) {
            uint8_t pid = static_cast<uint8_t>(iter % 3ULL);
            uint64_t delta = 93ULL + (iter % 5ULL);
            auto handle = mt_cache.get_or_compute({kDomainStrideQBundle, pid, delta, 128ULL}, [&]() {
                return std::vector<u64>(128ULL, delta * 10ULL + pid);
            });
            assert((*handle)[0] == delta * 10ULL + pid);
        }
    });

    // 3. Exact hits=27 / misses=3 + ABBA median speedup on 10-step (11 terms) Regime 3 Q^Delta NTT chain.
    // Use start=25000, delta=93, count=11 at n_ntt=4096 (single block per step, fast seed).
    // Deterministic cache counters and parity are always asserted; wall-clock speedup (>= +15%)
    // is enforced under FIBCPUGPU_PERF_GATE=1 (TST-05).
    TransformCache c_on(kDefaultTransformCacheBytes);
    auto r_cached =
        fib::cpu::run_stride_regime3_ntt_chain(25000ULL, 93ULL, 11ULL, 4096ULL, c_on, true, 1ULL);
    auto st = c_on.stats();
    assert(st.misses == 3ULL);
    assert(st.hits == 27ULL);

    TransformCache c_off(kDefaultTransformCacheBytes);
    auto r_uncached =
        fib::cpu::run_stride_regime3_ntt_chain(25000ULL, 93ULL, 11ULL, 4096ULL, c_off, false, 1ULL);
    assert(r_cached.last_fn == r_uncached.last_fn);
    assert(r_cached.digest.xor64 == r_uncached.digest.xor64);

    auto measure = [](bool use_cache) -> double {
        TransformCache c(kDefaultTransformCacheBytes);
        auto t0 = Clock::now();
        auto r =
            fib::cpu::run_stride_regime3_ntt_chain(25000ULL, 93ULL, 11ULL, 4096ULL, c, use_cache, 1ULL);
        auto t1 = Clock::now();
        assert(!r.last_fn.empty());
        return std::chrono::duration<double, std::milli>(t1 - t0).count();
    };
    std::vector<double> t_on, t_off;
    for (int trial = 0; trial < 3; ++trial) {
        if ((trial & 1) == 0) {
            t_on.push_back(measure(true));
            t_off.push_back(measure(false));
        } else {
            t_off.push_back(measure(false));
            t_on.push_back(measure(true));
        }
    }
    std::sort(t_on.begin(), t_on.end());
    std::sort(t_off.begin(), t_off.end());
    double ms_cached = t_on[1];
    double ms_uncached = t_off[1];
    double speedup_pct = ((ms_uncached - ms_cached) / ms_uncached) * 100.0;
    std::cout << "test_stride_cache: hits=" << st.hits << " misses=" << st.misses
              << " ms_cached=" << ms_cached << "\n";
    std::cout << "test_stride_cache: ms_uncached=" << ms_uncached << " speedup=" << speedup_pct
              << "%\n";
    const char* perf_gate = std::getenv("FIBCPUGPU_PERF_GATE");
    const bool strict_perf = (perf_gate != nullptr && std::strcmp(perf_gate, "1") == 0);
    if (strict_perf) {
        assert(ms_cached <= ms_uncached / 1.15);
    } else if (ms_cached > ms_uncached / 1.15) {
        std::cout << "test_stride_cache: NOTE speedup " << speedup_pct
                  << "% < 15% under host contention (set FIBCPUGPU_PERF_GATE=1 to enforce)\n";
    }
}

void test_stride_4regimes_vs_gmp() {
    // Verify 100% GMP parity across 0..100K for all specified deltas across the 4 regimes + edge Δ=0!
    const std::vector<u64> deltas = {1ULL,  2ULL,   12ULL,  13ULL,   47ULL,    92ULL,
                                     93ULL, 94ULL,  250ULL, 1000ULL, 2000ULL, 20000ULL};
    constexpr u64 kEnd = 100000ULL;
    mpz_t gfn;
    mpz_init(gfn);

    // Golden check for stride 0..100 --step 7 (GM-STREAM-03)
    {
        fib::cpu::RangeJob j7;
        j7.start = 0ULL;
        j7.end = 100ULL;
        j7.step = 7ULL;
        j7.is_stride = true;
        j7.format = RangeOutFormat::Digest;
        j7.threads = 1ULL;
        std::ostringstream out, err;
        assert(fib::cpu::run_stride_worker(j7, out, err) == 0);
        std::string s = out.str();
        assert(s.find("\"xor64\":\"1f4fd5945b70f992\"") != std::string::npos);
        assert(s.find("\"sum64\":\"a8c6583a35e87936\"") != std::string::npos);
        assert(s.find("\"indexed_mix_xor64\":\"faebb807e0da4a4c\"") != std::string::npos);
    }

    // Delta=0 rejection -> exit 2
    {
        fib::cpu::RangeJob j0;
        j0.start = 0ULL;
        j0.end = 100ULL;
        j0.step = 0ULL;
        j0.is_stride = true;
        std::ostringstream out, err;
        assert(fib::cpu::run_stride_worker(j0, out, err) == 2);
    }

    // Full 100% GMP parity over 0..100K across every delta (Bin stream check!)
    for (u64 delta : deltas) {
        std::ostringstream ipc_out, bin_out, err_out;
        std::string ipc_path = ".test_stride_ipc.tmp";
        std::remove(ipc_path.c_str());

        fib::cpu::RangeJob job;
        job.start = 0ULL;
        job.end = kEnd;
        job.step = delta;
        job.is_stride = true;
        job.threads = 8ULL;
        job.format = RangeOutFormat::Bin;
        job.ipc_out_path = ipc_path;

        int rc = fib::cpu::run_stride_worker(job, bin_out, err_out);
        assert(rc == 0);
        std::remove(ipc_path.c_str());

        // Parse every FIBC frame from bin_out and compare against mpz_fib_ui!
        std::string raw = bin_out.str();
        size_t pos = 0ULL;
        u64 expected_k = 0ULL;
        while (pos < raw.size()) {
            assert(pos + kFibcHeaderSize <= raw.size());
            const auto* hdr = reinterpret_cast<const uint8_t*>(raw.data() + pos);
            assert(hdr[0] == 'F' && hdr[1] == 'I' && hdr[2] == 'B' && hdr[3] == 'C');
            u64 frame_k = 0ULL;
            u64 frame_bl = 0ULL;
            std::memcpy(&frame_k, hdr + 8, 8ULL);
            std::memcpy(&frame_bl, hdr + 16, 8ULL);
            assert(frame_k == expected_k);
            size_t nlimbs = (frame_bl == 0ULL) ? 0ULL : static_cast<size_t>((frame_bl - 1ULL) / 64ULL + 1ULL);
            size_t frame_bytes = kFibcHeaderSize + nlimbs * 8ULL;
            assert(pos + frame_bytes <= raw.size());

            std::vector<u64> got_limbs(nlimbs);
            if (nlimbs > 0ULL) {
                std::memcpy(got_limbs.data(), raw.data() + pos + kFibcHeaderSize, nlimbs * 8ULL);
            }
            mpz_fib_ui(gfn, static_cast<unsigned long>(frame_k));
            assert(got_limbs == mpz_to_limbs(gfn));

            pos += frame_bytes;
            expected_k += delta;
        }
        assert(expected_k - delta == (kEnd / delta) * delta);
    }
    mpz_clear(gfn);
}

} // namespace

int main() {
    test_ntt_cpu_3p64_vs_gmp();
    test_transform_cache_rev14_concurrency_and_eviction();
    test_stride_4regimes_vs_gmp();
    std::cout << "test_stride_cache: PASS (0 GMP diff across 12 deltas)\n";
    return 0;
}
