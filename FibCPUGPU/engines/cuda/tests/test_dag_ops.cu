#include "dag_executor.hpp"
#include "pipeline_cuda_ops.hpp"

#include <gmp.h>

#include <cassert>
#include <cstdlib>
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
        std::cerr << "CUDA MISMATCH " << label << " at n=" << idx << " (got_limbs=" << got.size()
                  << " want_limbs=" << want.size() << ")\n";
        std::abort();
    }
}

void test_cuda_triple_quintuple_and_local_fft_cache() {
    fib::cuda::Pipeline3Stage pipe;
    pipe.init(2000000ULL, 4ULL, std::cerr);
    pipe.enable_dag_cache_buffers();
    auto backend = fib::cuda::make_cuda_dag_backend(pipe);

    // 1. Small/medium parity & borrow check (hits both GPU NTT >= 64 limbs via forced k=60000..60015 and small dispatch).
    bool seen[2][2] = {{false, false}, {false, false}};
    for (uint64_t k : {32ULL, 33ULL, 64ULL, 65ULL, 60000ULL, 60001ULL, 60002ULL, 60003ULL, 60004ULL, 60005ULL}) {
        std::vector<uint64_t> fk, lk;
        gmp_fib_lucas(k, fk, lk);
        const fib::common::DagPairState p{fk, lk};

        // DOUBLE
        fib::common::DagNode n2{};
        n2.n = 2ULL * k;
        n2.op = fib::common::DagOp::Double;
        fib::common::DagPairState out2;
        fib::common::LocalFFTCacheStats s2;
        fib::common::compute_dag_transition(*backend, n2, &p, k, true, out2, &s2);
        std::vector<uint64_t> wf2, wl2;
        gmp_fib_lucas(2ULL * k, wf2, wl2);
        assert_eq_vec("CUDA_DOUBLE_F", 2ULL * k, out2.f, wf2);
        assert_eq_vec("CUDA_DOUBLE_L", 2ULL * k, out2.l, wl2);
        if (k >= 60000ULL) {
            assert(s2.cache_hits == 3ULL);
            assert(s2.forward_transforms == 6ULL);
            assert(s2.inverse_transforms == 6ULL);
        }

        // DOUBLE_ADD1
        fib::common::DagNode n2p1{};
        n2p1.n = 2ULL * k + 1ULL;
        n2p1.op = fib::common::DagOp::DoubleAdd1;
        fib::common::DagPairState out2p1;
        fib::common::compute_dag_transition(*backend, n2p1, &p, k, true, out2p1);
        std::vector<uint64_t> wf21, wl21;
        gmp_fib_lucas(2ULL * k + 1ULL, wf21, wl21);
        assert_eq_vec("CUDA_DOUBLE_ADD1_F", 2ULL * k + 1ULL, out2p1.f, wf21);
        assert_eq_vec("CUDA_DOUBLE_ADD1_L", 2ULL * k + 1ULL, out2p1.l, wl21);

        // TRIPLE(3k)
        fib::common::DagNode n3{};
        n3.n = 3ULL * k;
        n3.op = fib::common::DagOp::Triple;
        fib::common::DagPairState out3;
        fib::common::LocalFFTCacheStats s3;
        fib::common::compute_dag_transition(*backend, n3, &p, k, true, out3, &s3);
        std::vector<uint64_t> wf3, wl3;
        gmp_fib_lucas(3ULL * k, wf3, wl3);
        assert_eq_vec("CUDA_TRIPLE_F", 3ULL * k, out3.f, wf3);
        assert_eq_vec("CUDA_TRIPLE_L", 3ULL * k, out3.l, wl3);
        if (k >= 60000ULL) {
            assert(s3.cache_hits >= 3ULL);
            assert(s3.forward_transforms <= 12ULL);
        }

        // QUINTUPLE(5k, Phi) shared P_hi
        fib::common::DagNode n5{};
        n5.n = 5ULL * k;
        n5.op = fib::common::DagOp::Quintuple;
        fib::common::DagPairState out5;
        fib::common::LocalFFTCacheStats s5;
        int borrow = 0;
        fib::common::compute_dag_transition(*backend, n5, &p, k, true, out5, &s5, &borrow);
        std::vector<uint64_t> wf5, wl5;
        gmp_fib_lucas(5ULL * k, wf5, wl5);
        assert_eq_vec("CUDA_QUINTUPLE_F", 5ULL * k, out5.f, wf5);
        assert_eq_vec("CUDA_QUINTUPLE_L", 5ULL * k, out5.l, wl5);
        seen[k % 2ULL][borrow ? 1 : 0] = true;
        if (k >= 60000ULL) {
            assert(s5.cache_hits >= 9ULL);
            assert(s5.forward_transforms <= 21ULL);
        }
    }
    assert(seen[0][0] || seen[0][1]);
    assert(seen[1][0] || seen[1][1]);
    std::cout << "[PASS] CUDA DOUBLE/TRIPLE/QUINTUPLE(Phi shared) + localFFTCache verified vs GMP\n";
}

void test_cuda_bitlen_mismatch_aborts_before_pwrite() {
    const std::string plan_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_cuda_test_mismatch_plan.json").string();
    const std::string out_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_cuda_test_mismatch_out.fibc").string();
    std::filesystem::remove(plan_path);
    std::filesystem::remove(out_path);
    {
        std::ofstream pf(plan_path, std::ios::binary);
        pf << R"({"schema_version":1,"preserve_order":true,"requested_count":1,"total_bytes":32,"total_bits":6,"max_live_nodes":1,"nodes":[{"id":0,"n":10,"op":"SMALL","parent":-1,"delta":0,"ref_count":1,"expected_bitlen":99,"is_target":true,"target_slots":[0],"out_offsets":[0]}]})";
    }
    fib::cuda::CudaDagListJob job;
    job.plan_path = plan_path;
    job.out_path = out_path;
    job.format = "bin";
    job.threads = 4ULL;
    std::istringstream ipc_in("");
    std::ostringstream ipc_out, err_out;
    const int rc = fib::cuda::run_cuda_dag_list_worker(job, ipc_in, ipc_out, err_out);
    assert(rc == 3);
    assert(!std::filesystem::exists(out_path));
    std::filesystem::remove(plan_path);
    std::filesystem::remove(out_path);
    std::cout << "[PASS] CUDA predicted_bitlen mismatch exits 3 strictly BEFORE pwrite\n";
}

void test_cuda_intermediate_target_step_check_and_tail_zero_propagation() {
    const std::string plan_path =
        (std::filesystem::temp_directory_path() / "fibcpugpu_cuda_test_step_tail_plan.json").string();
    std::filesystem::remove(plan_path);

    std::vector<uint64_t> wf93, wl93, wf186, wl186, wf372, wl372;
    gmp_fib_lucas(93ULL, wf93, wl93);
    gmp_fib_lucas(186ULL, wf186, wl186);
    gmp_fib_lucas(372ULL, wf372, wl372);
    const uint64_t bl93 = fib::common::fibc_bitlen(wf93.data(), wf93.size());
    const uint64_t bl186 = fib::common::fibc_bitlen(wf186.data(), wf186.size());
    const uint64_t bl372 = fib::common::fibc_bitlen(wf372.data(), wf372.size());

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
    std::ostringstream cs;
    for (int idx = 0; idx < 2; ++idx) {
        cs << "{\"type\":\"CHALLENGE_ITEM\",\"item_index\":" << idx << ",\"primes\":[";
        for (size_t k = 0ULL; k < 8ULL; ++k) {
            if (k > 0ULL) cs << ',';
            cs << '"' << primes[k] << '"';
        }
        cs << "]}\n";
    }
    const std::string challenges = cs.str();

    fib::cuda::Pipeline3Stage pipe;
    std::ostringstream init_err;
    pipe.init(372ULL, 4ULL, init_err);
    auto real_backend = fib::cuda::make_cuda_dag_backend(pipe);

    class FaultingCudaBackend final : public fib::common::IDagBackend {
    public:
        explicit FaultingCudaBackend(fib::common::IDagBackend& inner) : inner_(inner) {}
        [[nodiscard]] const char* engine_name() const noexcept override { return inner_.engine_name(); }
        void reset_tail_zero_status() noexcept override {
            tail_ok_ = true;
            inner_.reset_tail_zero_status();
        }
        [[nodiscard]] bool last_tail_zero_ok() const noexcept override {
            return tail_ok_ && inner_.last_tail_zero_ok();
        }
        void mul_bigint(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                        std::vector<uint64_t>& out,
                        fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.mul_bigint(a, na, b, nb, out, stats);
        }
        void sqr_bigint(const uint64_t* a, size_t na, std::vector<uint64_t>& out,
                        fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.sqr_bigint(a, na, out, stats);
        }
        void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                                std::vector<uint64_t>& out_aa, std::vector<uint64_t>& out_ab,
                                fib::common::LocalFFTCacheStats* stats = nullptr) override {
            inner_.sqr_and_mul_shared(a, na, b, nb, out_aa, out_ab, stats);
            if (!faulted_once_ && !out_ab.empty()) {
                faulted_once_ = true;
                out_ab[0] ^= 1ULL;
                tail_ok_ = false;
            }
        }
    private:
        fib::common::IDagBackend& inner_;
        bool faulted_once_ = false;
        bool tail_ok_ = true;
    };

    fib::common::DagListRunOptions opts;
    opts.plan_path = plan_path;
    opts.format = "json";
    opts.num_threads = 4ULL;

    FaultingCudaBackend faulty(*real_backend);
    std::istringstream ipc_in(challenges);
    std::ostringstream ipc_out, err_out;
    const int rc = fib::common::run_dag_list_worker(faulty, opts, ipc_in, ipc_out, err_out);
    assert(rc == 0);
    const std::string out_s = ipc_out.str();
    assert(out_s.find("\"step_check_ok\":false") != std::string::npos);
    assert(out_s.find("\"tail_zero_ok\":false") != std::string::npos);

    std::filesystem::remove(plan_path);
    std::cout << "[PASS] CUDA intermediate target step_pair_mod + tail_zero_ok propagation verified\n";
}

} // namespace

int main() {
    test_cuda_triple_quintuple_and_local_fft_cache();
    test_cuda_bitlen_mismatch_aborts_before_pwrite();
    test_cuda_intermediate_target_step_check_and_tail_zero_propagation();
    std::cout << "ALL_CUDA_DAG_OPS_TESTS_PASS\n";
    return 0;
}
