#include "full_vram_c0.cuh"

#include "carry_2pass.hpp"
#include "digest_3hash.hpp"
#include "fibc_io.hpp"
#include "l1_tiled.hpp"
#include "ntt_3p64.cuh"
#include "pipeline_cuda_ops.hpp"

#include <gmp.h>

#include <algorithm>
#include <array>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

namespace {

void require(bool cond, const char* msg) {
    if (!cond) {
        std::fprintf(stderr, "FAIL: %s\n", msg);
        std::exit(1);
    }
}

void gmp_sqr_vec(const std::vector<uint64_t>& a, std::vector<uint64_t>& out) {
    if (a.empty()) {
        out.clear();
        return;
    }
    out.assign(2ULL * a.size(), 0ULL);
    mpn_sqr(reinterpret_cast<mp_limb_t*>(out.data()),
            reinterpret_cast<const mp_limb_t*>(a.data()), static_cast<mp_size_t>(a.size()));
    while (!out.empty() && out.back() == 0ULL) {
        out.pop_back();
    }
}

void gmp_mul_vec(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b,
                 std::vector<uint64_t>& out) {
    if (a.empty() || b.empty()) {
        out.clear();
        return;
    }
    std::vector<uint64_t> tmp(a.size() + b.size(), 0ULL);
    if (a.size() >= b.size()) {
        mpn_mul(reinterpret_cast<mp_limb_t*>(tmp.data()),
                reinterpret_cast<const mp_limb_t*>(a.data()), static_cast<mp_size_t>(a.size()),
                reinterpret_cast<const mp_limb_t*>(b.data()), static_cast<mp_size_t>(b.size()));
    } else {
        mpn_mul(reinterpret_cast<mp_limb_t*>(tmp.data()),
                reinterpret_cast<const mp_limb_t*>(b.data()), static_cast<mp_size_t>(b.size()),
                reinterpret_cast<const mp_limb_t*>(a.data()), static_cast<mp_size_t>(a.size()));
    }
    while (!tmp.empty() && tmp.back() == 0ULL) {
        tmp.pop_back();
    }
    out = std::move(tmp);
}

std::vector<uint64_t> mpz_to_limbs(const mpz_t z) {
    if (mpz_sgn(z) == 0) {
        return {};
    }
    size_t count = 0;
    std::vector<uint64_t> out(mpz_size(z) + 1ULL, 0ULL);
    mpz_export(out.data(), &count, -1, sizeof(uint64_t), 0, 0, z);
    out.resize(count);
    while (!out.empty() && out.back() == 0ULL) {
        out.pop_back();
    }
    return out;
}

void limbs_to_mpz(const std::vector<uint64_t>& limbs, mpz_t out) {
    if (limbs.empty()) {
        mpz_set_ui(out, 0);
        return;
    }
    mpz_import(out, limbs.size(), -1, sizeof(uint64_t), 0, 0, limbs.data());
}

std::vector<uint64_t> make_pattern(size_t n, uint64_t seed) {
    std::vector<uint64_t> v(n, 0ULL);
    uint64_t x = seed + 0x9e3779b97f4a7c15ULL;
    for (size_t i = 0; i < n; ++i) {
        x ^= x >> 12U;
        x ^= x << 25U;
        x ^= x >> 27U;
        v[i] = x * 0x2545F4914F6CDD1DULL;
    }
    if (!v.empty() && v.back() == 0ULL) {
        v.back() = 1ULL;
    }
    return v;
}

double to_gib(uint64_t bytes) {
    return static_cast<double>(bytes) / static_cast<double>(1024ULL * 1024ULL * 1024ULL);
}

void test_seven_vram_tiers_parametric() {
    using namespace fib::cuda3p;
    constexpr uint64_t kGiB = 1024ULL * 1024ULL * 1024ULL;
    constexpr uint64_t k100B = 100000000000ULL;
    constexpr uint64_t k50B = 50000000000ULL;
    constexpr uint64_t k250B = 250000000000ULL;
    constexpr uint64_t k500B = 500000000000ULL;

    const uint64_t g_c0d_100b = req_tier_guard_bytes(VRAMTier::C0Direct, k100B);
    const uint64_t g_c0k_100b = req_tier_guard_bytes(VRAMTier::C0Kara, k100B);
    const uint64_t g_ci2b_100b = req_tier_guard_bytes(VRAMTier::Ci2Buf, k100B);
    const uint64_t g_cip_100b = req_tier_guard_bytes(VRAMTier::CiPlus, k100B);
    const uint64_t g_ciib_100b = req_tier_guard_bytes(VRAMTier::CiiB, k100B);
    const uint64_t g_ci_100b = req_tier_guard_bytes(VRAMTier::Ci, k100B);
    const uint64_t g_ciii_100b = req_tier_guard_bytes(VRAMTier::Ciii, k100B);

    const uint64_t g_c0d_50b = req_tier_guard_bytes(VRAMTier::C0Direct, k50B);
    const uint64_t g_c0d_250b = req_tier_guard_bytes(VRAMTier::C0Direct, k250B);
    const uint64_t g_c0k_50b = req_tier_guard_bytes(VRAMTier::C0Kara, k50B);
    const uint64_t g_c0k_250b = req_tier_guard_bytes(VRAMTier::C0Kara, k250B);
    const uint64_t g_ci2b_250b = req_tier_guard_bytes(VRAMTier::Ci2Buf, k250B);
    const uint64_t g_ci_500b = req_tier_guard_bytes(VRAMTier::Ci, k500B);

    std::printf(
        "[tiers@100B] C0Direct=%.2f GiB, C0Kara=%.2f GiB, Ci2Buf=%.2f GiB, CiPlus=%.2f GiB, "
        "CiiB=%.2f GiB, Ci=%.2f GiB, Ciii=%.2f GiB\n",
        to_gib(g_c0d_100b), to_gib(g_c0k_100b), to_gib(g_ci2b_100b), to_gib(g_cip_100b),
        to_gib(g_ciib_100b), to_gib(g_ci_100b), to_gib(g_ciii_100b));
    std::printf(
        "[tiers@scales] C0D(50B)=%.2f, C0D(250B)=%.2f, C0K(50B)=%.2f, C0K(250B)=%.2f, "
        "Ci2Buf(250B)=%.2f, Ci(500B)=%.2f GiB\n",
        to_gib(g_c0d_50b), to_gib(g_c0d_250b), to_gib(g_c0k_50b), to_gib(g_c0k_250b),
        to_gib(g_ci2b_250b), to_gib(g_ci_500b));

    // Strict monotonicity of all 7 sub-tiers on 100B.
    require(g_c0d_100b > g_c0k_100b, "C0Direct > C0Kara");
    require(g_c0k_100b > g_ci2b_100b, "C0Kara > Ci2Buf");
    require(g_ci2b_100b > g_cip_100b, "Ci2Buf > CiPlus");
    require(g_cip_100b > g_ciib_100b, "CiPlus > CiiB");
    require(g_ciib_100b > g_ci_100b, "CiiB > Ci");
    require(g_ci_100b > g_ciii_100b, "Ci > Ciii");

    // Nominal VRAM/RAM envelopes (ADR-0001 / Dossier 05):
    require(g_c0d_100b >= 38ULL * kGiB && g_c0d_100b <= 43ULL * kGiB, "C0Direct@100B ~40 GiB");
    require(g_c0k_100b >= 33ULL * kGiB && g_c0k_100b <= 38ULL * kGiB, "C0Kara@100B ~35 GiB");
    require(g_ci2b_250b >= 56ULL * kGiB && g_ci2b_250b <= 66ULL * kGiB, "Ci2Buf@250B ~60.5 GiB");
    require(g_cip_100b >= 14ULL * kGiB && g_cip_100b <= 17ULL * kGiB, "CiPlus@100B ~15.5 GiB");
    require(g_ciib_100b >= 12ULL * kGiB && g_ciib_100b <= 14ULL * kGiB, "CiiB@100B ~13.0 GiB");
    require(g_ci_100b >= 10ULL * kGiB && g_ci_100b <= 12ULL * kGiB, "Ci@100B ~11.0 GiB");
    require(g_ci_500b >= 46ULL * kGiB && g_ci_500b <= 55ULL * kGiB, "Ci@500B ~50.0 GiB");

    // Verify simulated V_budget selection lands cleanly in each of the 7 sub-tiers on 100B.
    uint64_t out_budget = 0ULL;
    uint64_t out_req = 0ULL;
    require(select_vram_tier(48ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::C0Direct,
            "select C0Direct (48 GiB)");
    require(select_vram_tier(41ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::C0Kara,
            "select C0Kara (41 GiB)");
    require(select_vram_tier(30ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::Ci2Buf,
            "select Ci2Buf (30 GiB)");
    require(select_vram_tier(18ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::CiPlus,
            "select CiPlus (18 GiB)");
    require(select_vram_tier(15ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::Ci,
            "select Ci ahead of CiiB (15 GiB)");
    require(select_vram_tier((125ULL * kGiB) / 10ULL, k100B, &out_budget, &out_req) == VRAMTier::Ci,
            "select Ci (12.5 GiB)");
    require(select_vram_tier(4ULL * kGiB, k100B, &out_budget, &out_req) == VRAMTier::Ciii,
            "select Ciii (4 GiB)");

    // 250B C(i)-2buf fits 80G H100 (V_budget ~73.6 GiB); 500B fits C(i) at 60 GiB and C(i)+/C(i) (not C(iii)) on 80G.
    const VRAMTier t_80g_500b = select_vram_tier(80ULL * kGiB, k500B, &out_budget, &out_req);
    std::printf("[tiers@80G-500B] selected=%s budget=%.2f req=%.2f GiB\n",
                vram_tier_name(t_80g_500b), to_gib(out_budget), to_gib(out_req));
    require(select_vram_tier(80ULL * kGiB, k250B, &out_budget, &out_req) == VRAMTier::Ci2Buf,
            "80G H100 selects Ci2Buf at 250B");
    require(select_vram_tier(60ULL * kGiB, k500B, &out_budget, &out_req) == VRAMTier::Ci,
            "60 GiB selects Ci at 500B");
    require(t_80g_500b == VRAMTier::CiPlus || t_80g_500b == VRAMTier::Ci,
            "80G H100 selects CiPlus or Ci at 500B");

    // Verify Takahashi milestone planner picks 25B under RTX 5080 (15 GiB) for both 50B and 100B!
    const auto m100 = FullVramC0Executor::build_takahashi_milestones(k100B);
    const auto m50 = FullVramC0Executor::build_takahashi_milestones(k50B);
    const uint64_t rtx_budget = v_budget_bytes(15ULL * kGiB);
    const uint64_t pref100 = FullVramC0Executor::max_supported_prefix_milestone(m100, rtx_budget);
    const uint64_t pref50 = FullVramC0Executor::max_supported_prefix_milestone(m50, rtx_budget);
    require(pref100 == 25'000'000'000ULL, "100B prefix milestone under 15 GiB must be 25B");
    require(pref50 == 25'000'000'000ULL, "50B prefix milestone under 15 GiB must be 25B");
}

void test_all_four_executors_parity_and_fault() {
    using namespace fib::cuda3p;
    const VRAMTier tiers[] = {
        VRAMTier::C0Direct,
        VRAMTier::C0Kara,
        VRAMTier::Ci2Buf,
        VRAMTier::CiPlus,
    };
    const size_t sizes[] = {64ULL, 511ULL, 512ULL, 1024ULL, 4097ULL, 16385ULL};

    for (VRAMTier tier : tiers) {
        FullVramC0Executor exec;
        exec.init_for_limbs(tier, 17000ULL);
        for (size_t sz : sizes) {
            std::vector<uint64_t> a = make_pattern(sz, 101ULL + sz);
            std::vector<uint64_t> b = make_pattern(sz > 700ULL ? (sz - 333ULL) : sz, 997ULL + sz);
            if (sz == 16385ULL) {
                std::fill(a.begin(), a.end(), ~0ULL);
            }

            std::vector<uint64_t> gpu_sq, gmp_sq;
            exec.square_host(a.data(), a.size(), gpu_sq, false);
            gmp_sqr_vec(a, gmp_sq);
            require(gpu_sq == gmp_sq, "square_host parity vs GMP mpn_sqr");

            std::vector<uint64_t> gpu_mul, gmp_mul;
            exec.mul_host(a.data(), a.size(), b.data(), b.size(), gpu_mul, false);
            gmp_mul_vec(a, b, gmp_mul);
            require(gpu_mul == gmp_mul, "mul_host parity vs GMP mpn_mul");
        }

        // Verify parity against Pipeline3Stage (CiiB/Ci).
        {
            std::vector<uint64_t> a = make_pattern(4097ULL, 7777ULL);
            std::vector<uint64_t> gpu_sq;
            exec.square_host(a.data(), a.size(), gpu_sq, false);

            std::ostringstream dummy_err;
            fib::cuda::Pipeline3Stage pipe;
            pipe.init(5000000ULL, 2ULL, dummy_err);
            fib::common::Aligned4KBuffer<uint64_t> pipe_out;
            const size_t n_pipe = pipe.square_bigint(a.data(), a.size(), pipe_out, nullptr, false);
            pipe.destroy();
            require(n_pipe == gpu_sq.size(), "pipeline square length mismatch");
            for (size_t i = 0; i < n_pipe; ++i) {
                require(pipe_out[i] == gpu_sq[i], "pipeline square limb mismatch vs C(0)");
            }
        }

        // Verify k_check_tail_zero fault detection -> FullVramC0AbortError(3).
        {
            std::vector<uint64_t> a = make_pattern(400ULL, 31415ULL);
            std::vector<uint64_t> gpu_sq;
            bool threw3 = false;
            try {
                exec.square_host(a.data(), a.size(), gpu_sq, true);
            } catch (const FullVramC0AbortError& ex) {
                threw3 = (ex.exit_code() == 3);
            }
            require(threw3, "k_check_tail_zero injected fault must exit 3");
            require(!exec.last_tail_zero_ok(), "last_tail_zero_ok must be false after fault");
        }

        exec.destroy();
    }
    std::printf("[parity] C0Direct, C0Kara, Ci2Buf, CiPlus vs GMP & Pipeline3Stage PASS\n");
}

void test_c0_fibonacci_and_dag_saturated() {
    using namespace fib::cuda3p;
    const VRAMTier c0_tiers[] = {VRAMTier::C0Direct, VRAMTier::C0Kara};
    const uint64_t fib_ns[] = {0ULL, 1ULL, 2ULL, 93ULL, 94ULL, 1000ULL, 100000ULL, 1000000ULL};

    for (VRAMTier tier : c0_tiers) {
        FullVramC0Executor exec;
        exec.init(tier, 1000000ULL);
        for (uint64_t n : fib_ns) {
            const C0FibResult r = exec.compute_fibonacci(n);
            if (!r.step_check_ok || !r.tail_zero_ok) {
                std::fprintf(stderr,
                             "compute_fibonacci check failed tier=%s n=%llu step_ok=%d tail_ok=%d "
                             "fn_len=%zu fnm1_len=%zu ra2=%llu rc2=%llu\n",
                             vram_tier_name(tier), static_cast<unsigned long long>(n),
                             r.step_check_ok ? 1 : 0, r.tail_zero_ok ? 1 : 0, r.fn.size(),
                             r.fnm1.size(), static_cast<unsigned long long>(r.r_a2_pint),
                             static_cast<unsigned long long>(r.r_c2_pint));
            }
            require(r.step_check_ok && r.tail_zero_ok, "compute_fibonacci self-check flags");

            mpz_t zfn, zfnm1;
            mpz_init(zfn);
            mpz_init(zfnm1);
            mpz_fib_ui(zfn, static_cast<unsigned long>(n));
            if (n == 0ULL) {
                mpz_set_ui(zfnm1, 1);
            } else {
                mpz_fib_ui(zfnm1, static_cast<unsigned long>(n - 1ULL));
            }
            const std::vector<uint64_t> exp_fn = mpz_to_limbs(zfn);
            const std::vector<uint64_t> exp_fnm1 = mpz_to_limbs(zfnm1);
            mpz_clear(zfn);
            mpz_clear(zfnm1);

            require(r.fn == exp_fn, "C0 compute_fibonacci F(n) parity vs GMP");
            require(r.fnm1 == exp_fnm1, "C0 compute_fibonacci F(n-1) parity vs GMP");
        }
        exec.destroy();
    }

    // DAG TRIPLE / QUINTUPLE parity vs exact algebraic GMP on small/medium AND saturated ~0ULL up to 5*2^22 NFFT!
    auto gmp_triple = [](const std::vector<uint64_t>& fk, const std::vector<uint64_t>& lk,
                         bool k_even, bool need_lucas) -> C0DagPair {
        mpz_t f, l, s, five_s, mf, ml, out_f, out_l;
        mpz_init(f);
        mpz_init(l);
        mpz_init(s);
        mpz_init(five_s);
        mpz_init(mf);
        mpz_init(ml);
        mpz_init(out_f);
        mpz_init(out_l);
        limbs_to_mpz(fk, f);
        limbs_to_mpz(lk, l);
        mpz_mul(s, f, f);
        mpz_mul_ui(five_s, s, 5UL);
        if (k_even) {
            mpz_add_ui(mf, five_s, 3UL);
            mpz_add_ui(ml, five_s, 1UL);
        } else {
            mpz_sub_ui(mf, five_s, 3UL);
            mpz_sub_ui(ml, five_s, 1UL);
        }
        mpz_mul(out_f, f, mf);
        if (need_lucas) {
            mpz_mul(out_l, l, ml);
        }
        C0DagPair p{mpz_to_limbs(out_f), need_lucas ? mpz_to_limbs(out_l) : std::vector<uint64_t>{}};
        mpz_clear(f);
        mpz_clear(l);
        mpz_clear(s);
        mpz_clear(five_s);
        mpz_clear(mf);
        mpz_clear(ml);
        mpz_clear(out_f);
        mpz_clear(out_l);
        return p;
    };

    auto gmp_quintuple = [](const std::vector<uint64_t>& fk, const std::vector<uint64_t>& lk,
                            bool k_even, bool need_lucas) -> C0DagPair {
        mpz_t f, l, s, q, pf, pl, t, out_f, out_l;
        mpz_init(f);
        mpz_init(l);
        mpz_init(s);
        mpz_init(q);
        mpz_init(pf);
        mpz_init(pl);
        mpz_init(t);
        mpz_init(out_f);
        mpz_init(out_l);
        limbs_to_mpz(fk, f);
        limbs_to_mpz(lk, l);
        mpz_mul(s, f, f);
        mpz_mul(q, s, s);
        mpz_mul_ui(pf, q, 25UL);
        mpz_mul_ui(t, s, 25UL);
        if (k_even) {
            mpz_add(pf, pf, t);
        } else {
            mpz_sub(pf, pf, t);
        }
        mpz_add_ui(pf, pf, 5UL);
        mpz_mul(out_f, f, pf);
        if (need_lucas) {
            mpz_mul_ui(t, s, 10UL);
            if (k_even) {
                mpz_add_ui(t, t, 4UL);
                mpz_sub(pl, pf, t);
            } else {
                mpz_sub_ui(t, t, 4UL);
                mpz_add(pl, pf, t);
            }
            mpz_mul(out_l, l, pl);
        }
        C0DagPair p{mpz_to_limbs(out_f), need_lucas ? mpz_to_limbs(out_l) : std::vector<uint64_t>{}};
        mpz_clear(f);
        mpz_clear(l);
        mpz_clear(s);
        mpz_clear(q);
        mpz_clear(pf);
        mpz_clear(pl);
        mpz_clear(t);
        mpz_clear(out_f);
        mpz_clear(out_l);
        return p;
    };

    // Exact Lucas/Fibonacci verification across k_even={false,true} and need_lucas={false,true}.
    {
        FullVramC0Executor exec;
        exec.init_for_limbs(VRAMTier::C0Direct, 4096ULL);
        for (uint64_t k : {300ULL, 301ULL}) {
            mpz_t zfk, zfnm1, zfnp1, zlk;
            mpz_init(zfk);
            mpz_init(zfnm1);
            mpz_init(zfnp1);
            mpz_init(zlk);
            mpz_fib_ui(zfk, static_cast<unsigned long>(k));
            mpz_fib_ui(zfnm1, static_cast<unsigned long>(k - 1ULL));
            mpz_fib_ui(zfnp1, static_cast<unsigned long>(k + 1ULL));
            mpz_add(zlk, zfnm1, zfnp1);
            const std::vector<uint64_t> fk = mpz_to_limbs(zfk);
            const std::vector<uint64_t> lk = mpz_to_limbs(zlk);
            mpz_clear(zfk);
            mpz_clear(zfnm1);
            mpz_clear(zfnp1);
            mpz_clear(zlk);

            for (bool need_lucas : {false, true}) {
                const C0DagPair got3 =
                    exec.dag_triple_host(fk.data(), fk.size(), lk.data(), lk.size(), k, need_lucas);
                const C0DagPair exp3 = gmp_triple(fk, lk, (k & 1ULL) == 0ULL, need_lucas);
                require(got3.f == exp3.f && got3.l == exp3.l, "dag_triple exact fib mismatch");

                const C0DagPair got5 = exec.dag_quintuple_host(fk.data(), fk.size(), lk.data(),
                                                               lk.size(), k, need_lucas);
                const C0DagPair exp5 = gmp_quintuple(fk, lk, (k & 1ULL) == 0ULL, need_lucas);
                require(got5.f == exp5.f && got5.l == exp5.l, "dag_quintuple exact fib mismatch");
            }
        }
        exec.destroy();
    }

    // Large saturated ~0ULL stress up to 5*2^22 NTT scale (and saturated square up to 5*2^22/2 operands -> NFFT=5*2^22) on RTX 5080!
    {
        constexpr size_t kSatLimbs = 1ULL << 20U; // 1,048,576 limbs -> Q reaches 4M, NFFT reaches 5*2^20 / 5*2^22.
        std::vector<uint64_t> fk_sat(kSatLimbs, ~0ULL);
        std::vector<uint64_t> lk_sat(kSatLimbs, ~0ULL);
        lk_sat.back() = 0x7FFFFFFFFFFFFFFFULL;

        FullVramC0Executor exec;
        exec.init_for_limbs(VRAMTier::C0Direct, 2ULL * kSatLimbs + 64ULL);

        const C0DagPair got3 =
            exec.dag_triple_host(fk_sat.data(), fk_sat.size(), lk_sat.data(), lk_sat.size(), 2ULL, true);
        const C0DagPair exp3 = gmp_triple(fk_sat, lk_sat, true, true);
        require(got3.f == exp3.f && got3.l == exp3.l, "dag_triple saturated ~0ULL parity");

        const C0DagPair got5 =
            exec.dag_quintuple_host(fk_sat.data(), fk_sat.size(), lk_sat.data(), lk_sat.size(), 3ULL, true);
        const C0DagPair exp5 = gmp_quintuple(fk_sat, lk_sat, false, true);
        require(got5.f == exp5.f && got5.l == exp5.l, "dag_quintuple saturated ~0ULL parity");

        // Saturated square directly exercising exact NFFT = 5*2^22 = 20,971,520 on RTX 5080.
        constexpr size_t kMaxSatHalf = (5ULL << 21U) - 4ULL; // product <= 5*2^22 - 8 -> NFFT = 5*2^22 exact
        std::vector<uint64_t> sat_big(kMaxSatHalf, ~0ULL);
        std::vector<uint64_t> gpu_sq, gmp_sq;
        exec.square_host(sat_big.data(), sat_big.size(), gpu_sq, false);
        gmp_sqr_vec(sat_big, gmp_sq);
        require(gpu_sq == gmp_sq, "saturated ~0ULL NFFT=5*2^22 square parity");
        exec.destroy();
    }

    std::printf("[c0-fib+dag] compute_fibonacci & TRIPLE/QUINTUPLE ~0ULL PASS\n");
}

void test_range_hbm_parity() {
    using namespace fib::cuda3p;
    RangeHbmExecutor range_exec;

    struct Case {
        uint64_t start;
        uint64_t end;
        size_t tiles;
    };
    const Case cases[] = {
        {0ULL, 1000ULL, 1ULL},
        {1000000ULL, 1002000ULL, 1ULL},
        {1000000ULL, 1002000ULL, 4ULL},
    };

    for (const Case& c : cases) {
        const RangeHbmResult gpu = range_exec.compute_digest_range(c.start, c.end, c.tiles, 7, 4);
        mpz_t za, zb;
        mpz_init(za);
        mpz_init(zb);
        mpz_fib_ui(za, static_cast<unsigned long>(c.start));
        mpz_fib_ui(zb, static_cast<unsigned long>(c.start + 1ULL));
        const std::vector<uint64_t> a0 = mpz_to_limbs(za);
        const std::vector<uint64_t> b0 = mpz_to_limbs(zb);
        mpz_clear(za);
        mpz_clear(zb);

        fib::common::L1TiledConfig l1cfg{};
        l1cfg.format = fib::common::RangeOutFormat::Digest;
        l1cfg.precision = 7;
        const fib::common::L1TiledResult cpu = fib::common::run_l1_tiled_shard(
            c.start, (c.end - c.start) + 1ULL, a0.data(), a0.size(), b0.data(), b0.size(), l1cfg,
            c.start);
        require(gpu.count == cpu.count, "range_hbm count mismatch vs L1-Tiled CPU");
        require(gpu.total_bits == cpu.total_bits, "range_hbm total_bits mismatch vs L1-Tiled CPU");
        require(gpu.last_bitlen == cpu.last_bitlen, "range_hbm last_bitlen mismatch vs L1-Tiled CPU");
        require(gpu.last_sci == cpu.last_sci, "range_hbm last_sci mismatch vs L1-Tiled CPU");
        require(gpu.digest.xor64 == cpu.digest.xor64, "range_hbm xor64 mismatch vs L1-Tiled CPU");
        require(gpu.digest.sum64 == cpu.digest.sum64, "range_hbm sum64 mismatch vs L1-Tiled CPU");
        require(gpu.digest.indexed_mix_xor64 == cpu.digest.indexed_mix_xor64,
                "range_hbm indexed_mix_xor64 mismatch vs L1-Tiled CPU");
    }
    std::printf("[range-hbm] TestRangeHbmParity (0..1000 & 1000000..1002000, 1/4 tiles) PASS\n");
}

void test_c0_compact_streaming_gpu_reduce_and_relay() {
    using namespace fib::cuda3p;
    constexpr uint64_t kTargetN = 8'000'000ULL;
    const auto milestones = FullVramC0Executor::build_takahashi_milestones(kTargetN);
    require(!milestones.empty() && milestones.back() == kTargetN, "milestones ends at target");
    // Choose k = 2,000,000 as intermediate prefix milestone (2 doubling steps left to 8,000,000).
    const uint64_t mid_k = 2'000'000ULL;

    FullVramC0Executor exec;
    exec.init(VRAMTier::C0Direct, kTargetN);
    require(exec.pool_bytes() > 0ULL, "compact C0Direct pool_bytes must be non-zero");

    const C0DeviceFibView dev_view = exec.compute_fibonacci_device(kTargetN, "");
    require(dev_view.cassini_ok && dev_view.step_check_ok && dev_view.tail_zero_ok,
            "compute_fibonacci_device self-checks must pass");

    // 1. Streaming SHA-256 directly from device memory must match host sha256_fibc_frame_hex bit-for-bit.
    std::vector<uint64_t> h_fn(static_cast<size_t>(dev_view.n_fn));
    std::vector<uint64_t> h_fnm1(static_cast<size_t>(dev_view.n_fnm1));
    exec.export_device_limbs_d2h(dev_view.d_fn, dev_view.n_fn, h_fn.data());
    exec.export_device_limbs_d2h(dev_view.d_fnm1, dev_view.n_fnm1, h_fnm1.data());
    const std::string gpu_sha =
        exec.stream_sha256_and_fibc_from_device(kTargetN, dev_view.d_fn, dev_view.n_fn, dev_view.bitlen);
    const std::string host_sha =
        fib::common::sha256_fibc_frame_hex(kTargetN, h_fn.data(), h_fn.size(), dev_view.bitlen);
    require(gpu_sha == host_sha, "stream_sha256_and_fibc_from_device mismatch vs host SHA-256");

    // 2. GPU Mersenne61 and Challenge8 Montgomery reductions must match host parallel reductions bit-for-bit.
    uint64_t gpu_m61_a = 0ULL, gpu_m61_b = 0ULL;
    exec.reduce_pair_mersenne61_gpu(dev_view.d_fn, dev_view.n_fn, dev_view.d_fnm1, dev_view.n_fnm1,
                                    gpu_m61_a, gpu_m61_b);
    const uint64_t host_m61_a =
        fib::common::reduce_limbs_mersenne61_parallel(h_fn.data(), h_fn.size(), 4ULL);
    const uint64_t host_m61_b =
        fib::common::reduce_limbs_mersenne61_parallel(h_fnm1.data(), h_fnm1.size(), 4ULL);
    require(gpu_m61_a == host_m61_a && gpu_m61_b == host_m61_b,
            "reduce_pair_mersenne61_gpu mismatch vs host");

    const std::array<uint64_t, 8> ch_primes = {
        5764607523034235009ULL,
        6917529027641081857ULL,
        8070450532247928833ULL,
        9223372036854775783ULL,
        10376293541461622793ULL, // > 2^63 odd prime!
        12682136550675316737ULL, // > 2^63 odd prime!
        15000000000000000017ULL,
        18446744073709551557ULL, // 2^64 - 59
    };
    std::array<uint64_t, 8> g_fa{}, g_fb{}, h_fa{}, h_fb{};
    exec.reduce_pair_challenge8_gpu(dev_view.d_fn, dev_view.n_fn, dev_view.d_fnm1, dev_view.n_fnm1,
                                    ch_primes, g_fa, g_fb);
    fib::common::reduce_pair_limbs_mod_parallel<8>(h_fn.data(), h_fn.size(), h_fnm1.data(),
                                                   h_fnm1.size(), ch_primes, h_fa, h_fb, 4ULL);
    require(g_fa == h_fa && g_fb == h_fb, "reduce_pair_challenge8_gpu mismatch vs host");
    exec.destroy();

    // 3. Prefix relay 0 -> mid_k in C(0-compact) must match exact GMP F(mid_k), F(mid_k+1),
    // and feed Pipeline3Stage cleanly for the remaining doubling steps up to kTargetN!
    exec.init(VRAMTier::C0Direct, mid_k);
    const C0PrefixPairView pv = exec.run_doubling_prefix_device(kTargetN, mid_k);
    require(pv.k_reached == mid_k && pv.tail_zero_ok, "prefix relay failed to reach mid_k");
    fib::common::Aligned4KBuffer<uint64_t> a_buf(pv.na + 8ULL, false);
    fib::common::Aligned4KBuffer<uint64_t> c_buf(pv.nc + 8ULL, false);
    exec.export_device_limbs_d2h(pv.d_a, pv.na, a_buf.data());
    exec.export_device_limbs_d2h(pv.d_c, pv.nc, c_buf.data());
    exec.destroy();

    mpz_t zfk, zfk1;
    mpz_init(zfk);
    mpz_init(zfk1);
    mpz_fib2_ui(zfk1, zfk, static_cast<unsigned long>(mid_k + 1ULL));
    const std::vector<uint64_t> exp_fk = mpz_to_limbs(zfk);
    const std::vector<uint64_t> exp_fk1 = mpz_to_limbs(zfk1);
    mpz_clear(zfk);
    mpz_clear(zfk1);
    require(pv.na == exp_fk.size() && std::memcmp(a_buf.data(), exp_fk.data(), pv.na * 8ULL) == 0,
            "prefix relay F(mid_k) mismatch vs GMP");
    require(pv.nc == exp_fk1.size() && std::memcmp(c_buf.data(), exp_fk1.data(), pv.nc * 8ULL) == 0,
            "prefix relay F(mid_k+1) mismatch vs GMP");

    // Verify Pipeline3Stage full-duplex prefetch + cap+8 output matches exact square!
    std::ostringstream dummy_err;
    fib::cuda::Pipeline3Stage pipe;
    pipe.init(kTargetN, 4ULL, dummy_err);
    pipe.set_reuse_ram_workspace(true);
    fib::common::Aligned4KBuffer<uint64_t> a2_buf;
    fib::common::Aligned4KBuffer<uint64_t> c2_buf;
    const size_t na2 =
        pipe.square_bigint(a_buf.data(), pv.na, a2_buf, nullptr, false, c_buf.data(), pv.nc);
    const size_t nc2 = pipe.square_bigint(c_buf.data(), pv.nc, c2_buf, nullptr, false);
    pipe.destroy();
    require(a2_buf.size() >= na2 + 8ULL && c2_buf.size() >= nc2 + 8ULL,
            "square_bigint must allocate cap + 8 guard tail");
    std::vector<uint64_t> gmp_a2, gmp_c2;
    gmp_sqr_vec(exp_fk, gmp_a2);
    gmp_sqr_vec(exp_fk1, gmp_c2);
    require(na2 == gmp_a2.size() && std::memcmp(a2_buf.data(), gmp_a2.data(), na2 * 8ULL) == 0,
            "Pipeline3Stage full-duplex a^2 mismatch vs GMP");
    require(nc2 == gmp_c2.size() && std::memcmp(c2_buf.data(), gmp_c2.data(), nc2 * 8ULL) == 0,
            "Pipeline3Stage prefetched c^2 mismatch vs GMP");

    std::printf("[c0-compact+relay] streaming SHA-256, GPU M61/Challenge8, prefix relay & full-duplex PASS\n");
}

} // namespace

int main() {
    int dev_count = 0;
    if (cudaGetDeviceCount(&dev_count) != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr, "No CUDA device available for test_full_vram_c0\n");
        return 4;
    }
    test_seven_vram_tiers_parametric();
    test_all_four_executors_parity_and_fault();
    test_c0_fibonacci_and_dag_saturated();
    test_c0_compact_streaming_gpu_reduce_and_relay();
    test_range_hbm_parity();
    std::printf("ALL test_full_vram_c0 CHECKS PASSED\n");
    return 0;
}
