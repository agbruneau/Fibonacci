#include "dag_executor.hpp"

#include <gmp.h>

#include <cassert>
#include <cstdio>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

namespace {

fib::common::DagVec mpz_to_limbs(const mpz_t z) {
    if (mpz_sgn(z) == 0) {
        return {};
    }
    const size_t count = (mpz_sizeinbase(z, 2) + 63ULL) / 64ULL;
    fib::common::DagVec out(count, 0ULL);
    size_t written = 0ULL;
    mpz_export(out.data(), &written, -1, sizeof(uint64_t), -1, 0, z);
    out.resize(written);
    fib::common::trim_vec(out);
    return out;
}

void gmp_fib_lucas(uint64_t k, fib::common::DagVec& out_f, fib::common::DagVec& out_l) {
    mpz_t f, f_prev, l;
    mpz_init(f);
    mpz_init(f_prev);
    mpz_init(l);
    if (k == 0ULL) {
        out_f.clear();
        out_l = {2ULL};
    } else {
        mpz_fib2_ui(f, f_prev, static_cast<unsigned long>(k));
        // L(k) = F(k) + 2 * F(k-1)
        mpz_mul_ui(l, f_prev, 2UL);
        mpz_add(l, l, f);
        out_f = mpz_to_limbs(f);
        out_l = mpz_to_limbs(l);
    }
    mpz_clear(f);
    mpz_clear(f_prev);
    mpz_clear(l);
}

void assert_eq_vec(const char* label, uint64_t idx, const fib::common::DagVec& got,
                   const fib::common::DagVec& want) {
    if (got != want) {
        std::cerr << "MISMATCH " << label << " at n=" << idx << " (got_limbs=" << got.size()
                  << " want_limbs=" << want.size() << ")\n";
        std::abort();
    }
}

void test_small_93_two_limb_lucas() {
    for (uint64_t n = 0ULL; n <= 93ULL; ++n) {
        fib::common::DagPairState state;
        fib::common::small_fib_lucas(n, state);
        fib::common::DagVec want_f, want_l;
        gmp_fib_lucas(n, want_f, want_l);
        assert_eq_vec("SMALL_F", n, state.f, want_f);
        assert_eq_vec("SMALL_L", n, state.l, want_l);
    }
    fib::common::DagPairState st93;
    fib::common::small_fib_lucas(93ULL, st93);
    assert(st93.f.size() == 1ULL);
    assert(st93.l.size() == 2ULL);
    std::cout << "[PASS] SMALL(0..93) & L(93) 2-limb check (0 F(94) u64)\n";
}

void test_triple_quintuple_parity_borrows_and_cache() {
    // Low NTT threshold to force 3p64 TransformCache execution on mid sizes, plus true 4096-limb test.
    fib::common::CpuDagBackend cached_mid(2ULL, 64ULL, 16ULL);

    bool seen[2][2] = {{false, false}, {false, false}};
    for (uint64_t k = 32ULL; k <= 95ULL; ++k) {
        fib::common::DagVec fk, lk;
        gmp_fib_lucas(k, fk, lk);
        const fib::common::DagPairState p{fk, lk};

        // Test TRIPLE(3k)
        fib::common::DagNode n3{};
        n3.n = 3ULL * k;
        n3.op = fib::common::DagOp::Triple;
        fib::common::DagPairState out3;
        fib::common::LocalFFTCacheStats stats3;
        fib::common::compute_dag_transition(cached_mid, n3, &p, k, true, out3, &stats3);
        fib::common::DagVec wf3, wl3;
        gmp_fib_lucas(3ULL * k, wf3, wl3);
        assert_eq_vec("TRIPLE_F", 3ULL * k, out3.f, wf3);
        assert_eq_vec("TRIPLE_L", 3ULL * k, out3.l, wl3);

        // Test QUINTUPLE(5k, Phi) with shared P_hi
        fib::common::DagNode n5{};
        n5.n = 5ULL * k;
        n5.op = fib::common::DagOp::Quintuple;
        fib::common::DagPairState out5;
        fib::common::LocalFFTCacheStats stats5;
        int borrow = 0;
        fib::common::compute_dag_transition(cached_mid, n5, &p, k, true, out5, &stats5, &borrow);
        fib::common::DagVec wf5, wl5;
        gmp_fib_lucas(5ULL * k, wf5, wl5);
        assert_eq_vec("QUINTUPLE_F", 5ULL * k, out5.f, wf5);
        assert_eq_vec("QUINTUPLE_L", 5ULL * k, out5.l, wl5);
        seen[k % 2ULL][borrow ? 1 : 0] = true;
    }
    assert(seen[0][0] || seen[0][1]);
    assert(seen[1][0] || seen[1][1]);

    // Large NTT verification (L_F > 4096 limbs -> k = 400,000 -> 3k=1.2M, 5k=2.0M)
    fib::common::CpuDagBackend full_ntt(4ULL, 384ULL, 4096ULL);
    for (uint64_t k : {400000ULL, 400001ULL}) {
        fib::common::DagVec fk, lk;
        gmp_fib_lucas(k, fk, lk);
        const fib::common::DagPairState p{fk, lk};

        // DOUBLE(2k): 2*L_F >= 8192 -> 1 cache hit per prime (3 total)
        fib::common::DagNode n2{};
        n2.n = 2ULL * k;
        n2.op = fib::common::DagOp::Double;
        fib::common::DagPairState out2;
        fib::common::LocalFFTCacheStats stats2;
        fib::common::compute_dag_transition(full_ntt, n2, &p, k, true, out2, &stats2);
        fib::common::DagVec wf2, wl2;
        gmp_fib_lucas(2ULL * k, wf2, wl2);
        assert_eq_vec("DOUBLE_NTT_F", 2ULL * k, out2.f, wf2);
        assert_eq_vec("DOUBLE_NTT_L", 2ULL * k, out2.l, wl2);
        assert(stats2.forward_transforms == 6ULL);
        assert(stats2.inverse_transforms == 6ULL);
        assert(stats2.cache_hits == 3ULL);

        // TRIPLE(3k): N2 avoids 2nd fwd via scalar spectrum shift (+3 cache hits across 3 primes)
        fib::common::DagNode n3{};
        n3.n = 3ULL * k;
        n3.op = fib::common::DagOp::Triple;
        fib::common::DagPairState out3;
        fib::common::LocalFFTCacheStats stats3;
        fib::common::compute_dag_transition(full_ntt, n3, &p, k, true, out3, &stats3);
        fib::common::DagVec wf3, wl3;
        gmp_fib_lucas(3ULL * k, wf3, wl3);
        assert_eq_vec("TRIPLE_NTT_F", 3ULL * k, out3.f, wf3);
        assert_eq_vec("TRIPLE_NTT_L", 3ULL * k, out3.l, wl3);
        assert(stats3.cache_hits >= 3ULL);
        assert(stats3.forward_transforms <= 12ULL);

        // QUINTUPLE(5k, Phi): N3 avoids 3 fwd per prime -> 9 cache hits across 3 primes!
        fib::common::DagNode n5{};
        n5.n = 5ULL * k;
        n5.op = fib::common::DagOp::Quintuple;
        fib::common::DagPairState out5;
        fib::common::LocalFFTCacheStats stats5;
        int borrow = 0;
        fib::common::compute_dag_transition(full_ntt, n5, &p, k, true, out5, &stats5, &borrow);
        fib::common::DagVec wf5, wl5;
        gmp_fib_lucas(5ULL * k, wf5, wl5);
        assert_eq_vec("QUINTUPLE_NTT_F", 5ULL * k, out5.f, wf5);
        assert_eq_vec("QUINTUPLE_NTT_L", 5ULL * k, out5.l, wl5);
        assert(stats5.cache_hits >= 9ULL);
        assert(stats5.forward_transforms <= 21ULL);
    }

    std::cout << "[PASS] TRIPLE, QUINTUPLE(P_hi shared, even/odd), localFFTCache verified vs GMP\n";
}

void test_bitlen_mismatch_aborts_before_pwrite() {
    const std::string plan_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_test_dag_mismatch_plan.json").string();
    const std::string out_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_test_dag_mismatch_out.fibc").string();
    std::filesystem::remove(plan_path);
    std::filesystem::remove(out_path);

    {
        std::ofstream pf(plan_path, std::ios::binary);
        // F(10)=55 has actual bitlen 6; tamper expected_bitlen=99 to force exit 3 before pwrite.
        pf << R"({"schema_version":1,"preserve_order":true,"requested_count":1,"total_bytes":32,"total_bits":6,"max_live_nodes":1,"nodes":[{"id":0,"n":10,"op":"SMALL","parent":-1,"delta":0,"ref_count":1,"expected_bitlen":99,"is_target":true,"target_slots":[0],"out_offsets":[0]}]})";
    }

    fib::common::CpuDagBackend backend(2ULL);
    fib::common::DagListRunOptions opts;
    opts.plan_path = plan_path;
    opts.out_path = out_path;
    opts.format = "bin";

    std::istringstream ipc_in("");
    std::ostringstream ipc_out, err_out;
    const int rc = fib::common::run_dag_list_worker(backend, opts, ipc_in, ipc_out, err_out);
    assert(rc == 3);
    assert(!std::filesystem::exists(out_path));

    std::filesystem::remove(plan_path);
    std::filesystem::remove(out_path);
    std::cout << "[PASS] predicted_bitlen mismatch exits 3 strictly BEFORE pwrite\n";
}

void test_intermediate_target_step_check_and_tail_zero_propagation() {
    const std::string plan_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_test_dag_step_tail_plan.json").string();
    std::filesystem::remove(plan_path);

    fib::common::DagVec wf93, wl93, wf186, wl186, wf372, wl372;
    gmp_fib_lucas(93ULL, wf93, wl93);
    gmp_fib_lucas(186ULL, wf186, wl186);
    gmp_fib_lucas(372ULL, wf372, wl372);
    const uint64_t bl93 = fib::common::fibc_bitlen(wf93.data(), wf93.size());
    const uint64_t bl186 = fib::common::fibc_bitlen(wf186.data(), wf186.size());
    const uint64_t bl372 = fib::common::fibc_bitlen(wf372.data(), wf372.size());

    // Intermediate target id=1 (n=186, parent=0 SMALL 93) has is_target=true AND ref_count=2
    // (out_deg=1 > 0) AND parent=0 >= 0 => !state.l.empty().
    {
        std::ofstream pf(plan_path, std::ios::binary);
        pf << "{\"schema_version\":1,\"preserve_order\":true,\"requested_count\":2,"
           << "\"total_bytes\":128,\"total_bits\":" << (bl186 + bl372) << ",\"max_live_nodes\":2,"
           << "\"nodes\":[{\"id\":0,\"n\":93,\"op\":\"SMALL\",\"parent\":-1,\"delta\":0,"
           << "\"ref_count\":1,\"expected_bitlen\":" << bl93 << ",\"is_target\":false},"
           << "{\"id\":1,\"n\":186,\"op\":\"DOUBLE\",\"parent\":0,\"delta\":0,"
           << "\"ref_count\":2,\"expected_bitlen\":" << bl186
           << ",\"is_target\":true,\"target_slots\":[0],\"out_offsets\":[0]},"
           << "{\"id\":2,\"n\":372,\"op\":\"DOUBLE\",\"parent\":1,\"delta\":0,"
           << "\"ref_count\":1,\"expected_bitlen\":" << bl372
           << ",\"is_target\":true,\"target_slots\":[1],\"out_offsets\":[0]}]}";
    }

    std::vector<uint64_t> primes;
    for (uint64_t p = 1000000007ULL; primes.size() < 8ULL; p += 2ULL) {
        if (fib::common::is_prime_u64_sinclair(p)) {
            primes.push_back(p);
        }
    }
    auto make_challenges = [&]() {
        std::ostringstream cs;
        for (int idx = 0; idx < 2; ++idx) {
            cs << "{\"type\":\"CHALLENGE_ITEM\",\"item_index\":" << idx << ",\"primes\":[";
            for (size_t k = 0ULL; k < 8ULL; ++k) {
                if (k > 0ULL) cs << ',';
                cs << '"' << primes[k] << '"';
            }
            cs << "]}\n";
        }
        return cs.str();
    };

    // 1. Healthy run: intermediate target n=186 must emit step_check_ok:true & tail_zero_ok:true.
    {
        fib::common::CpuDagBackend healthy(2ULL);
        fib::common::DagListRunOptions opts;
        opts.plan_path = plan_path;
        opts.format = "json";
        std::istringstream ipc_in(make_challenges());
        std::ostringstream ipc_out, err_out;
        const int rc = fib::common::run_dag_list_worker(healthy, opts, ipc_in, ipc_out, err_out);
        assert(rc == 0);
        const std::string out_s = ipc_out.str();
        assert(out_s.find("\"step_check_ok\":true") != std::string::npos);
        assert(out_s.find("\"step_check_ok\":false") == std::string::npos);
        assert(out_s.find("\"tail_zero_ok\":true") != std::string::npos);
        assert(out_s.find("\"tail_zero_ok\":false") == std::string::npos);
    }

    // 2. Corrupt intermediate target F(186) by 1 low bit + signal tail_zero_ok=false from backend:
    // even though node 1 has non-empty L and out_deg > 0, step_pair_mod MUST detect step_check_ok:false
    // and tail_zero_ok:false MUST propagate from the backend!
    class FaultingDagBackend final : public fib::common::IDagBackend {
    public:
        explicit FaultingDagBackend(fib::common::CpuDagBackend& inner) : inner_(inner) {}
        [[nodiscard]] const char* engine_name() const noexcept override { return inner_.engine_name(); }
        void reset_tail_zero_status() noexcept override { tail_ok_ = true; }
        [[nodiscard]] bool last_tail_zero_ok() const noexcept override { return tail_ok_; }
        void mul_bigint(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                        fib::common::DagVec& out,
                        fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.mul_bigint(a, na, b, nb, out, stats);
        }
        void sqr_bigint(const uint64_t* a, size_t na, fib::common::DagVec& out,
                        fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.sqr_bigint(a, na, out, stats);
        }
        void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                                fib::common::DagVec& out_aa, fib::common::DagVec& out_ab,
                                fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.sqr_and_mul_shared(a, na, b, nb, out_aa, out_ab, stats);
            if (!faulted_once_ && !out_ab.empty()) {
                faulted_once_ = true;
                out_ab[0] ^= 1ULL;
                tail_ok_ = false;
            }
        }
    private:
        fib::common::CpuDagBackend& inner_;
        bool faulted_once_ = false;
        bool tail_ok_ = true;
    };

    {
        fib::common::CpuDagBackend base(2ULL);
        FaultingDagBackend faulty(base);
        fib::common::DagListRunOptions opts;
        opts.plan_path = plan_path;
        opts.format = "json";
        std::istringstream ipc_in(make_challenges());
        std::ostringstream ipc_out, err_out;
        const int rc = fib::common::run_dag_list_worker(faulty, opts, ipc_in, ipc_out, err_out);
        assert(rc == 0);
        const std::string out_s = ipc_out.str();
        assert(out_s.find("\"step_check_ok\":false") != std::string::npos);
        assert(out_s.find("\"tail_zero_ok\":false") != std::string::npos);
    }

    std::filesystem::remove(plan_path);
    std::cout << "[PASS] intermediate target step_pair_mod + tail_zero_ok propagation verified\n";
}

void test_parallel_mod_and_scaled_inplace_edges() {
    auto limbs_to_mpz = [](const fib::common::DagVec& v, mpz_t out) {
        if (v.empty()) {
            mpz_set_ui(out, 0UL);
            return;
        }
        mpz_import(out, v.size(), -1, sizeof(uint64_t), -1, 0, v.data());
    };

    // Exercise > 2*kBlock (kBlock = 65536) multi-block carry/borrow ripples across all-zero and all-ones blocks.
    constexpr size_t kM = 150000ULL;
    mpz_t ma, mb, mbase, mwant;
    mpz_inits(ma, mb, mbase, mwant, nullptr);
    mpz_set_ui(mbase, 1UL);
    mpz_mul_2exp(mbase, mbase, static_cast<mp_bitcnt_t>(kM * 64ULL));

    // 1. sub_mod_limbs_inplace_parallel with borrow=1 propagating through an entire zero block.
    {
        fib::common::DagVec a(kM, 0ULL);
        a[0] = 5ULL;
        a[kM - 1ULL] = 1ULL;
        fib::common::DagVec dst(kM, 0ULL);
        dst[0] = 12ULL;
        dst[kM - 1ULL] = 1ULL;
        limbs_to_mpz(a, ma);
        limbs_to_mpz(dst, mb);
        mpz_add(mwant, mbase, ma);
        mpz_sub(mwant, mwant, mb);
        const int bw = fib::common::sub_mod_limbs_inplace_parallel(a.data(), a.size(), dst, kM, 4ULL);
        assert(bw == 1);
        assert_eq_vec("SUB_MOD_BORROW_ZERO_BLK", kM, dst, mpz_to_limbs(mwant));
    }

    // 2. sub_mod_limbs_inplace_parallel with a == dst (exact zero, borrow=0).
    {
        fib::common::DagVec a(kM, 0xA5A5A5A5A5A5A5A5ULL);
        fib::common::DagVec dst = a;
        const int bw = fib::common::sub_mod_limbs_inplace_parallel(a.data(), a.size(), dst, kM, 4ULL);
        assert(bw == 0);
        assert(dst.empty());
    }

    // 3. add_mod_limbs_inplace_parallel with carry=1 rippling through all-0xFFFF... blocks.
    {
        fib::common::DagVec a(kM, ~uint64_t{0});
        fib::common::DagVec dst(kM, 0ULL);
        dst[0] = 7ULL;
        limbs_to_mpz(a, ma);
        limbs_to_mpz(dst, mb);
        mpz_add(mwant, ma, mb);
        mpz_sub(mwant, mwant, mbase);
        const int cy = fib::common::add_mod_limbs_inplace_parallel(a.data(), a.size(), dst, kM, 4ULL);
        assert(cy == 1);
        assert_eq_vec("ADD_MOD_CARRY_ONES_BLK", kM, dst, mpz_to_limbs(mwant));
    }

    // 4. add_or_sub_scaled_inplace_parallel with src.size() < dst.size() and ripple into upper limbs.
    {
        constexpr size_t kSrc = 70000ULL;
        constexpr size_t kDst = 160000ULL;
        fib::common::DagVec dst_add(kDst, 0ULL);
        for (size_t i = 0ULL; i < kSrc + 100ULL; ++i) {
            dst_add[i] = ~uint64_t{0};
        }
        dst_add[kDst - 1ULL] = 42ULL;
        fib::common::DagVec src(kSrc, 0ULL);
        src[0] = 0x123456789ABCDEF0ULL;
        src[kSrc - 1ULL] = 0xFEDCBA9876543210ULL;

        limbs_to_mpz(dst_add, ma);
        limbs_to_mpz(src, mb);
        mpz_addmul_ui(ma, mb, 25UL);
        fib::common::add_or_sub_scaled_inplace_parallel(dst_add, src, 25ULL, true, 4ULL);
        assert_eq_vec("ADD_SCALED_RIPPLE", kDst, dst_add, mpz_to_limbs(ma));

        // Now subtract 25*src back and check exact borrow ripple across zero gap into high limb.
        fib::common::DagVec dst_sub(kDst, 0ULL);
        dst_sub[kDst - 1ULL] = 1ULL;
        limbs_to_mpz(dst_sub, ma);
        mpz_submul_ui(ma, mb, 25UL);
        fib::common::add_or_sub_scaled_inplace_parallel(dst_sub, src, 25ULL, false, 4ULL);
        assert_eq_vec("SUB_SCALED_RIPPLE", kDst, dst_sub, mpz_to_limbs(ma));
    }

    mpz_clears(ma, mb, mbase, mwant, nullptr);
    std::cout << "[PASS] parallel mod add/sub & scaled inplace multi-block ripples verified vs GMP\n";
}

} // namespace

int main() {
    test_small_93_two_limb_lucas();
    test_triple_quintuple_parity_borrows_and_cache();
    test_bitlen_mismatch_aborts_before_pwrite();
    test_intermediate_target_step_check_and_tail_zero_propagation();
    test_parallel_mod_and_scaled_inplace_edges();
    std::cout << "ALL_CPU_DAG_OPS_TESTS_PASS\n";
    return 0;
}
