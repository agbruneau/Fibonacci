#include "bailey_4step.cuh"
#include "ntt_3p64.cuh"
#include "pipeline_cuda_ops.hpp"

#include <algorithm>
#include <cassert>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <gmp.h>
#include <iostream>
#include <limits>
#include <sstream>
#include <utility>
#include <vector>

namespace {

using fib::cuda::Pipeline3Stage;
using fib::cuda::PipelineAbortError;
using fib::cuda3p::Bailey4StepExecutor;
using fib::cuda3p::BaileyAbortError;
using fib::cuda3p::BaileyPlanInfo;
using fib::cuda3p::VRAMTier;

void test_parametric_trigger_and_geometry() {
    constexpr uint64_t k50B = 50'000'000'000ULL;
    constexpr uint64_t k100B = 100'000'000'000ULL;
    constexpr uint64_t k250B = 250'000'000'000ULL;

    const uint64_t ns[] = {10'000'000'000ULL, k50B, k100B, k250B};
    for (uint64_t n : ns) {
        const uint64_t ci_req = fib::cuda3p::req_tier_guard_bytes(VRAMTier::Ci, n);
        // Construct vram_free such that v_budget_bytes(vram_free) lies strictly below ci_req,
        // and another where v_budget_bytes >= ci_req.
        const uint64_t below_free = ci_req + fib::cuda3p::kGiB - 1ULL;
        const uint64_t b_below = fib::cuda3p::v_budget_bytes(below_free);
        if (!(b_below < ci_req)) {
            std::cerr << "expected v_budget < ci_req at n=" << n << "\n";
            std::exit(1);
        }
        const VRAMTier t_below = fib::cuda3p::select_vram_tier(below_free, n);
        if (t_below != VRAMTier::Ciii) {
            std::cerr << "expected VRAMTier::Ciii when V_budget < req_Ci_guard(N), got "
                      << fib::cuda3p::vram_tier_name(t_below) << "\n";
            std::exit(1);
        }

        // With +2 GiB above ci_req (covering 0.92/minus1g margin), in-VRAM tier must be selected.
        const uint64_t above_free = ci_req + (ci_req / 8ULL) + (2ULL * fib::cuda3p::kGiB);
        const VRAMTier t_above = fib::cuda3p::select_vram_tier(above_free, n);
        if (t_above == VRAMTier::Ciii) {
            std::cerr << "expected in-VRAM tier when V_budget >= req_Ci_guard(N) at n=" << n << "\n";
            std::exit(1);
        }
    }

    constexpr uint64_t k2560MiB = 2560ULL * fib::cuda3p::kMiB;
    if (fib::cuda3p::select_vram_tier(k2560MiB, k50B) != VRAMTier::Ciii ||
        fib::cuda3p::select_vram_tier(k2560MiB, k100B) != VRAMTier::Ciii ||
        fib::cuda3p::select_vram_tier(k2560MiB, k250B) != VRAMTier::Ciii) {
        std::cerr << "expected 2560 MiB to select C(iii) at 50B/100B/250B\n";
        std::exit(1);
    }

    const BaileyPlanInfo info100 = Bailey4StepExecutor::inspect_geometry(5ULL << 28);
    if (info100.nfft != (5ULL << 28) || info100.c1 > 256ULL || info100.c2 > 256ULL ||
        info100.col_smem_bytes > Bailey4StepExecutor::kColMaxSmemBytes ||
        info100.pinned_bytes_total > fib::cuda3p::kGiB ||
        info100.pass2_roundtrips_per_prime != 1U) {
        std::cerr << "invalid Bailey 100B geometry\n";
        std::exit(1);
    }

    const BaileyPlanInfo info250 = Bailey4StepExecutor::inspect_geometry(3ULL << 30);
    if (info250.nfft != (3ULL << 30) || info250.tw_m_bytes != 131072ULL ||
        info250.c1 > 256ULL || info250.c2 > 256ULL ||
        info250.col_smem_bytes > Bailey4StepExecutor::kColMaxSmemBytes ||
        info250.crt_headroom_bits < 32.0 || info250.crt_headroom_bits > 33.0 ||
        info250.pinned_bytes_total > fib::cuda3p::kGiB ||
        (info250.device_tile_bytes_total + info250.device_twiddle_bytes) >
            Bailey4StepExecutor::kMaxCiiiVramBytes) {
        std::cerr << "invalid Bailey 250B (3*2^30) geometry: tw_m=" << info250.tw_m_bytes
                  << " c1=" << info250.c1 << " c2=" << info250.c2
                  << " crt_bits=" << info250.crt_headroom_bits << "\n";
        std::exit(1);
    }
    std::cout << "[PASS] V_budget < req_Ci_guard(N) + 5*2^28(100B) & 3*2^30(250B) geometry "
              << "(d_tw_m=" << info250.tw_m_bytes << " B, c1=" << info250.c1
              << ", smem=" << info250.col_smem_bytes << " B, crt_headroom="
              << info250.crt_headroom_bits << " b)\n";

    // Regression test for N_fft = 2^32 (n1=n2=65536): blk_w must adapt dynamically to 256 so tile_bcs >= 1.
    const BaileyPlanInfo info4g = Bailey4StepExecutor::inspect_geometry(1ULL << 32U);
    if (info4g.nfft != (1ULL << 32U) || info4g.n1 != 65536ULL || info4g.n2 != 65536ULL ||
        info4g.spill_blk_w != 256ULL || info4g.tile_cols < info4g.spill_blk_w ||
        (info4g.tile_cols / info4g.spill_blk_w) < 1ULL) {
        std::cerr << "invalid Bailey N_fft=2^32 dynamic blk_w geometry: spill_blk_w="
                  << info4g.spill_blk_w << " tile_cols=" << info4g.tile_cols << "\n";
        std::exit(1);
    }
    std::cout << "[PASS] Bailey N_fft=2^32 dynamic spill_blk_w=" << info4g.spill_blk_w
              << " tile_cols=" << info4g.tile_cols << " tile_bcs="
              << (info4g.tile_cols / info4g.spill_blk_w) << "\n";
}

size_t gmp_square_u64(const uint64_t* a, size_t la, std::vector<uint64_t>& out) {
    static_assert(sizeof(mp_limb_t) == sizeof(uint64_t), "64-bit limbs required");
    if (la == 0ULL) {
        out.clear();
        return 0ULL;
    }
    out.assign(2ULL * la, 0ULL);
    mpn_sqr(reinterpret_cast<mp_limb_t*>(out.data()),
            reinterpret_cast<const mp_limb_t*>(a), static_cast<mp_size_t>(la));
    size_t len = out.size();
    while (len > 0ULL && out[len - 1ULL] == 0ULL) {
        --len;
    }
    out.resize(len);
    return len;
}

size_t gmp_mul_u64(const uint64_t* a, size_t la, const uint64_t* b, size_t lb,
                   std::vector<uint64_t>& out) {
    if (la == 0ULL || lb == 0ULL) {
        out.clear();
        return 0ULL;
    }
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
    size_t len = out.size();
    while (len > 0ULL && out[len - 1ULL] == 0ULL) {
        --len;
    }
    out.resize(len);
    return len;
}

void assert_equal_limbs(const char* label, const uint64_t* got, size_t got_len,
                        const uint64_t* want, size_t want_len) {
    if (got_len != want_len) {
        std::cerr << label << ": length mismatch got=" << got_len << " want=" << want_len << "\n";
        std::exit(1);
    }
    for (size_t i = 0ULL; i < got_len; ++i) {
        if (got[i] != want[i]) {
            std::cerr << label << ": limb[" << i << "] mismatch got=" << got[i]
                      << " want=" << want[i] << "\n";
            std::exit(1);
        }
    }
}

void test_gmp_and_invram_parity() {
    unsetenv("FIBCPUGPU_MAX_VRAM_MIB");
    std::ostringstream dummy_err;
    Pipeline3Stage invram_pipe;
    // 3B limbs (~1.5B-half = 16.3M limbs) size C(ii-b)/C(i) cleanly for up to 10M-limb inputs.
    invram_pipe.init(3'000'000'000ULL, 0ULL, dummy_err);
    if (invram_pipe.tier() == VRAMTier::Ciii) {
        std::cerr << "expected active in-VRAM tier for 250M test parity baseline\n";
        std::exit(1);
    }

    Bailey4StepExecutor bailey;
    bailey.init(0ULL, "/tmp");

    // 1. Saturated 0xffffffffffffffff squares across r0=1 (2^18), r0=3 (3*2^20), and r0=5 multi-tile (5*2^22).
    const size_t las[] = {100000ULL, 1400000ULL, 10000000ULL};
    for (size_t la : las) {
        fib::common::Aligned4KBuffer<uint64_t> input(la, false);
        for (size_t i = 0ULL; i < la; ++i) {
            input[i] = std::numeric_limits<uint64_t>::max();
        }
        if (la >= 1400000ULL) {
            input[la / 3ULL] = 0xfeedfacecafebeefULL;
        }

        fib::common::Aligned4KBuffer<uint64_t> bailey_out;
        const size_t b_len =
            bailey.square_bigint(input.data(), la, bailey_out, 0ULL, {}, false);

        fib::common::Aligned4KBuffer<uint64_t> invram_out;
        const size_t v_len =
            invram_pipe.square_bigint(input.data(), la, invram_out, nullptr, false);

        std::vector<uint64_t> gmp_out;
        const size_t g_len = gmp_square_u64(input.data(), la, gmp_out);

        assert_equal_limbs("Bailey vs GMP square (0xffffffffffffffff)", bailey_out.data(), b_len,
                           gmp_out.data(), g_len);
        assert_equal_limbs("Bailey vs in-VRAM square (0xffffffffffffffff)", bailey_out.data(),
                           b_len, invram_out.data(), v_len);
    }

    // 2. Saturated 0xffffffffffffffff asymmetric multiplication across multi-tile boundary.
    {
        const size_t la = 900000ULL;
        const size_t lb = 750000ULL;
        fib::common::Aligned4KBuffer<uint64_t> a(la, false);
        fib::common::Aligned4KBuffer<uint64_t> b(lb, false);
        for (size_t i = 0ULL; i < la; ++i) {
            a[i] = std::numeric_limits<uint64_t>::max();
        }
        for (size_t i = 0ULL; i < lb; ++i) {
            b[i] = (i % 5ULL == 0ULL) ? 0x123456789abcdef0ULL
                                      : std::numeric_limits<uint64_t>::max();
        }

        fib::common::Aligned4KBuffer<uint64_t> bailey_out;
        const size_t b_len =
            bailey.mul_bigint(a.data(), la, b.data(), lb, bailey_out, 0ULL, {}, false);

        fib::common::Aligned4KBuffer<uint64_t> invram_out;
        const size_t v_len =
            invram_pipe.mul_bigint(a.data(), la, b.data(), lb, invram_out, nullptr, false);

        std::vector<uint64_t> gmp_out;
        const size_t g_len = gmp_mul_u64(a.data(), la, b.data(), lb, gmp_out);

        assert_equal_limbs("Bailey vs GMP mul (0xffffffffffffffff)", bailey_out.data(), b_len,
                           gmp_out.data(), g_len);
        assert_equal_limbs("Bailey vs in-VRAM mul (0xffffffffffffffff)", bailey_out.data(), b_len,
                           invram_out.data(), v_len);
    }

    // 3. 1-bit tail sentinel tests (k_check_tail_zero -> exit 3).
    {
        fib::common::Aligned4KBuffer<uint64_t> a(100000ULL, false);
        for (size_t i = 0ULL; i < a.size(); ++i) {
            a[i] = 0xa5a5a5a5a5a5a5a5ULL;
        }
        fib::common::Aligned4KBuffer<uint64_t> out;
        bool sq_caught = false;
        try {
            (void)bailey.square_bigint(a.data(), a.size(), out, 0ULL, {}, true);
        } catch (const BaileyAbortError& ex) {
            sq_caught = (ex.exit_code() == 3);
        }
        if (!sq_caught) {
            std::cerr << "square sentinel injection failed to throw exit 3\n";
            std::exit(1);
        }

        fib::common::Aligned4KBuffer<uint64_t> b(90000ULL, false);
        for (size_t i = 0ULL; i < b.size(); ++i) {
            b[i] = 0x5a5a5a5a5a5a5a5aULL;
        }
        bool mul_caught = false;
        try {
            (void)bailey.mul_bigint(a.data(), a.size(), b.data(), b.size(), out, 0ULL, {}, true);
        } catch (const BaileyAbortError& ex) {
            mul_caught = (ex.exit_code() == 3);
        }
        if (!mul_caught) {
            std::cerr << "mul sentinel injection failed to throw exit 3\n";
            std::exit(1);
        }
    }

    bailey.destroy();
    invram_pipe.destroy();
    std::cout << "[PASS] Bailey vs GMP mpn_sqr/mpn_mul & active in-VRAM tier (0 diff on 0xffffffffffffffff + 1-bit sentinel exit 3)\n";
}

void test_vram_ceiling_50b_100b_under_2560_mib() {
    constexpr uint64_t k50B = 50'000'000'000ULL;
    constexpr uint64_t k100B = 100'000'000'000ULL;

    // 1024 MiB (< 2.20 GiB) must still reject with exit 4.
    setenv("FIBCPUGPU_MAX_VRAM_MIB", "1024", 1);
    {
        std::ostringstream err_out;
        Pipeline3Stage p_low;
        bool rejected = false;
        try {
            p_low.init(k50B, 0ULL, err_out);
        } catch (const PipelineAbortError& ex) {
            rejected = (ex.exit_code() == 4);
        }
        if (!rejected) {
            std::cerr << "expected 1024 MiB (< 2.20 GiB) to fail with exit 4\n";
            std::exit(1);
        }
    }

    // 2560 MiB must select C(iii) cleanly on both 50B and 100B.
    setenv("FIBCPUGPU_MAX_VRAM_MIB", "2560", 1);
    const uint64_t ciii_ns[] = {k50B, k100B};
    for (uint64_t n : ciii_ns) {
        std::ostringstream err_out;
        Pipeline3Stage p_ciii;
        p_ciii.init(n, 0ULL, err_out);
        if (p_ciii.tier() != VRAMTier::Ciii) {
            std::cerr << "expected Pipeline3Stage to select C(iii) at n=" << n
                      << " under 2560 MiB\n";
            std::exit(1);
        }
        p_ciii.destroy();
    }

    // Measure actual cudaMemGetInfo peak VRAM delta at real 50B (5*2^27) and 100B (5*2^28) transforms.
    Bailey4StepExecutor bailey;
    bailey.init(0ULL, "/tmp");

    const std::pair<uint64_t, uint64_t> cases[] = {
        {5ULL << 27, 271'188'249ULL},
        {5ULL << 28, 542'376'498ULL},
    };
    for (const auto& tc : cases) {
        const uint64_t nfft = tc.first;
        const uint64_t la = tc.second;
        fib::common::Aligned4KBuffer<uint64_t> a(static_cast<size_t>(la), false);
        for (size_t i = 0ULL; i < a.size(); ++i) {
            a[i] = static_cast<uint64_t>(i) * 6364136223846793005ULL + 1ULL;
        }
        uint64_t peak_vram_delta = 0ULL;
        BaileyPlanInfo info{};
        bailey.run_single_prime_square(0, a.data(), la, nfft, 2ULL * la, nullptr, 0ULL, false,
                                       &peak_vram_delta, &info);
        const uint64_t accounted_vram = info.device_tile_bytes_total + info.device_twiddle_bytes;
        const double peak_gib = static_cast<double>(peak_vram_delta) / static_cast<double>(fib::cuda3p::kGiB);
        const double acct_gib = static_cast<double>(accounted_vram) / static_cast<double>(fib::cuda3p::kGiB);
        if (peak_vram_delta > Bailey4StepExecutor::kMaxCiiiVramBytes ||
            accounted_vram > Bailey4StepExecutor::kMaxCiiiVramBytes ||
            info.pinned_bytes_total > fib::cuda3p::kGiB) {
            std::cerr << "Bailey VRAM budget exceeded for nfft=" << nfft
                      << ": peak_delta=" << peak_gib << " GiB accounted=" << acct_gib << " GiB\n";
            std::exit(1);
        }
        std::cout << "[PASS] nfft=" << nfft << " cudaMemGetInfo peak_delta=" << peak_gib
                  << " GiB (accounted=" << acct_gib << " GiB <= 2.20 GiB, pinned="
                  << (static_cast<double>(info.pinned_bytes_total) /
                      static_cast<double>(fib::cuda3p::kMiB))
                  << " MiB)\n";
    }
    bailey.destroy();
    unsetenv("FIBCPUGPU_MAX_VRAM_MIB");
}

} // namespace

int main() {
    test_parametric_trigger_and_geometry();
    test_gmp_and_invram_parity();
    test_vram_ceiling_50b_100b_under_2560_mib();
    std::cout << "ALL_BAILEY_4STEP_TESTS_PASS\n";
    return 0;
}
