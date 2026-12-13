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

std::vector<uint64_t> mpz_to_limbs(const mpz_t z) {
    if (mpz_sgn(z) == 0) {
        return {};
    }
    const size_t count = (mpz_sizeinbase(z, 2) + 63ULL) / 64ULL;
    std::vector<uint64_t> out(count, 0ULL);
    size_t written = 0ULL;
    mpz_export(out.data(), &written, -1, sizeof(uint64_t), -1, 0, z);
    out.resize(written);
    fib::common::trim_vec(out);
    return out;
}

void gmp_fib_lucas(uint64_t k, std::vector<uint64_t>& out_f, std::vector<uint64_t>& out_l) {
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

void assert_eq_vec(const char* label, uint64_t idx, const std::vector<uint64_t>& got,
                   const std::vector<uint64_t>& want) {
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
        std::vector<uint64_t> want_f, want_l;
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
        std::vector<uint64_t> fk, lk;
        gmp_fib_lucas(k, fk, lk);
        const fib::common::DagPairState p{fk, lk};

        // Test TRIPLE(3k)
        fib::common::DagNode n3{};
        n3.n = 3ULL * k;
        n3.op = fib::common::DagOp::Triple;
        fib::common::DagPairState out3;
        fib::common::LocalFFTCacheStats stats3;
        fib::common::compute_dag_transition(cached_mid, n3, &p, k, true, out3, &stats3);
        std::vector<uint64_t> wf3, wl3;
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
        std::vector<uint64_t> wf5, wl5;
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
        std::vector<uint64_t> fk, lk;
        gmp_fib_lucas(k, fk, lk);
        const fib::common::DagPairState p{fk, lk};

        // DOUBLE(2k): 2*L_F >= 8192 -> 1 cache hit per prime (3 total)
        fib::common::DagNode n2{};
        n2.n = 2ULL * k;
        n2.op = fib::common::DagOp::Double;
        fib::common::DagPairState out2;
        fib::common::LocalFFTCacheStats stats2;
        fib::common::compute_dag_transition(full_ntt, n2, &p, k, true, out2, &stats2);
        std::vector<uint64_t> wf2, wl2;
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
        std::vector<uint64_t> wf3, wl3;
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
        std::vector<uint64_t> wf5, wl5;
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

} // namespace

int main() {
    test_small_93_two_limb_lucas();
    test_triple_quintuple_parity_borrows_and_cache();
    test_bitlen_mismatch_aborts_before_pwrite();
    std::cout << "ALL_CPU_DAG_OPS_TESTS_PASS\n";
    return 0;
}
