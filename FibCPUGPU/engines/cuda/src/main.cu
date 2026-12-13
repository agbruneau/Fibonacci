#include "protocol_jsonl.hpp"
#include "stream_cuda_ops.hpp"

#include <iostream>
#include <string>

namespace {

[[nodiscard]] bool next_arg(int& i, int argc, char** argv, std::string& out) {
    if (i + 1 >= argc) {
        return false;
    }
    out = argv[++i];
    return true;
}

int dispatch_stream(int argc, char** argv) {
    fib::cuda::CudaStreamJob job;
    bool has_start = false;
    bool has_end = false;
    for (int i = 2; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--start") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.start)) {
                std::cerr << "fibcpugpu-cuda: invalid --start\n";
                return 2;
            }
            has_start = true;
        } else if (flag == "--end") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.end)) {
                std::cerr << "fibcpugpu-cuda: invalid --end\n";
                return 2;
            }
            has_end = true;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cuda: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p)) {
                std::cerr << "fibcpugpu-cuda: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
            job.precision_set = true;
        } else if (flag == "--modulus") {
            if (!next_arg(i, argc, argv, job.modulus)) {
                std::cerr << "fibcpugpu-cuda: missing --modulus\n";
                return 2;
            }
            job.modulus_set = true;
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cuda: missing --format\n";
                return 2;
            }
            if (val == "digest") {
                job.format = fib::cuda::StreamOutFormat::Digest;
            } else if (val == "sci") {
                job.format = fib::cuda::StreamOutFormat::Sci;
            } else if (val == "sci-bin") {
                job.format = fib::cuda::StreamOutFormat::SciBin;
            } else if (val == "mod") {
                job.format = fib::cuda::StreamOutFormat::Mod;
            } else {
                std::cerr << "fibcpugpu-cuda: invalid stream --format " << val << "\n";
                return 2;
            }
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, job.out_path)) {
                std::cerr << "fibcpugpu-cuda: missing --out\n";
                return 2;
            }
        } else if (flag == "--ipc-out") {
            if (!next_arg(i, argc, argv, job.ipc_out_path)) {
                std::cerr << "fibcpugpu-cuda: missing --ipc-out\n";
                return 2;
            }
        } else {
            std::cerr << "fibcpugpu-cuda: unknown stream flag " << flag << "\n";
            return 2;
        }
    }
    if (!has_start || !has_end) {
        std::cerr << "fibcpugpu-cuda: stream requires --start and --end\n";
        return 2;
    }
    return fib::cuda::run_stream_cuda_worker(job, std::cout, std::cerr);
}

} // namespace

int main(int argc, char** argv) {
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    if (argc < 2) {
        std::cerr << "fibcpugpu-cuda: missing mode (stream)\n";
        return 2;
    }
    std::string mode = argv[1];
    if (mode == "stream") {
        return dispatch_stream(argc, argv);
    }
    std::cerr << "fibcpugpu-cuda: mode not implemented in J1 (" << mode << ")\n";
    return 4;
}
