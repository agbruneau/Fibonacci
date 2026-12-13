#include "cpu_ops.hpp"
#include "fibc_io.hpp"
#include "mul_sub.hpp"
#include "ntt_cpu_3p64.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"

#include <array>
#include <chrono>
#include <cstdio>
#include <istream>
#include <ostream>
#include <string>

namespace fib::cpu {

// External optional hook defined in T05 (nullptr in T04).
common::LargeMulHook default_cpu_ntt_hook() noexcept;

namespace {

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point start, Clock::time_point end) noexcept {
    return std::chrono::duration<double, std::milli>(end - start).count();
}

} // namespace

int run_calc_worker(const CalcJob& job, std::istream& in, std::ostream& out, std::ostream& err) {
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cpu: invalid precision " << job.precision << "\n";
        return 2;
    }
    if (job.format != "none" && job.format != "bin" && job.format != "sci") {
        err << "fibcpugpu-cpu: invalid format " << job.format << "\n";
        return 2;
    }

    size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    common::LargeMulHook hook = (job.ntt_hook != nullptr) ? job.ntt_hook : default_cpu_ntt_hook();

    // Emit INIT (protocol_version = 3)
    out << common::format_init_calc_line("cpu-c2", job.n) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write INIT\n";
        return 4;
    }

    // Compute F(n) and F(n-1)
    auto t0 = Clock::now();
    common::FibCalcResult calc =
        common::compute_fibonacci_takahashi(job.n, eff_threads, hook, job.ntt_ctx);
    auto t1 = Clock::now();
    double compute_ms = elapsed_ms(t0, t1);

    if (!calc.tail_zero_ok) {
        err << "fibcpugpu-cpu: internal invariant failure (top_limb/tail_zero)\n";
        return 3;
    }

    std::string sha256_hex =
        common::sha256_fibc_frame_hex(job.n, calc.fn.data(), calc.fn.size(), calc.bitlen);
    std::string sci =
        common::format_scientific_limbs(calc.fn.data(), calc.fn.size(), calc.bitlen, job.precision);

    // If --format bin with --out: stream FIBC frame to temp path BEFORE DONE commit
    if (job.format == "bin" && !job.out_path.empty()) {
        common::DirectFileWriter writer;
        if (!writer.open(job.out_path, /*excl=*/false, /*allow_direct=*/true)) {
            err << "fibcpugpu-cpu: failed to open output file " << job.out_path << "\n";
            return 4;
        }
        uint8_t hdr[common::kFibcHeaderSize];
        common::encode_fibc_header(hdr, job.n, calc.bitlen);
        bool write_ok = writer.write_all(hdr, sizeof(hdr));
        if (write_ok && !calc.fn.empty()) {
            write_ok = writer.write_all(calc.fn.data(), calc.fn.size() * sizeof(uint64_t));
        }
        if (!write_ok || !writer.finish_and_close()) {
            writer.close_abort();
            err << "fibcpugpu-cpu: failed to write FIBC output\n";
            return 4;
        }
    }

    // Emit COMMIT_ITEM strictly before reading CHALLENGE_ITEM
    std::string commit_line = common::format_commit_item_line(
        0, job.n, calc.bitlen, static_cast<uint64_t>(calc.fn.size()), calc.step_op, sha256_hex, sci,
        compute_ms);
    if (commit_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: COMMIT_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << commit_line << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write COMMIT_ITEM\n";
        return 4;
    }

    // Read CHALLENGE_ITEM from Go orchestrator on stdin
    std::string challenge_line;
    if (!std::getline(in, challenge_line)) {
        err << "fibcpugpu-cpu: unexpected EOF waiting for CHALLENGE_ITEM\n";
        return 3;
    }
    if (!challenge_line.empty() && challenge_line.back() == '\r') {
        challenge_line.pop_back();
    }
    std::array<uint64_t, 8> primes{};
    if (!common::parse_challenge_item_line(challenge_line, 0, primes)) {
        err << "fibcpugpu-cpu: invalid or non-prime CHALLENGE_ITEM\n";
        return 2;
    }

    // Non-tautological reduction directly from the same F(n), F(n-1) limb vectors
    auto tv0 = Clock::now();
    std::array<uint64_t, 8> fn_mod{};
    std::array<uint64_t, 8> fnm1_mod{};
    for (size_t i = 0ULL; i < 8ULL; ++i) {
        fn_mod[i] = common::reduce_limbs_mod64(calc.fn.data(), calc.fn.size(), primes[i]);
        fnm1_mod[i] = common::reduce_limbs_mod64(calc.fnm1.data(), calc.fnm1.size(), primes[i]);
    }
    auto tv1 = Clock::now();
    double verify_ms = elapsed_ms(tv0, tv1);

    std::string proof_line = common::format_proof_item_line(
        0, fn_mod, fnm1_mod, calc.cassini_ok, calc.step_check_ok, calc.tail_zero_ok, verify_ms);
    if (proof_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: PROOF_ITEM exceeds 2048 bytes\n";
        return 3;
    }
    out << proof_line << '\n';
    out << common::format_done_calc_line(1, compute_ms, verify_ms) << '\n';
    out.flush();
    if (!out.good()) {
        err << "fibcpugpu-cpu: failed to write DONE\n";
        return 4;
    }
    return 0;
}

} // namespace fib::cpu

namespace fib::cpu {
common::LargeMulHook default_cpu_ntt_hook() noexcept {
    return &common::cpu_ntt_mul_hook;
}
} // namespace fib::cpu
