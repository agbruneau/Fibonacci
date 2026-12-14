#include "full_vram_c0.cuh"
#include "pipeline_cuda_ops.hpp"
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

int dispatch_calc(int argc, char** argv) {
    fib::cuda::CudaCalcJob job;
    bool has_n = false;
    for (int i = 2; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--n") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.n)) {
                std::cerr << "fibcpugpu-cuda: invalid --n\n";
                return 2;
            }
            has_n = true;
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
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, job.format)) {
                std::cerr << "fibcpugpu-cuda: missing --format\n";
                return 2;
            }
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, job.out_path)) {
                std::cerr << "fibcpugpu-cuda: missing --out\n";
                return 2;
            }
        } else if (flag == "--spill") {
            if (!next_arg(i, argc, argv, job.spill_mode)) {
                std::cerr << "fibcpugpu-cuda: missing --spill\n";
                return 2;
            }
        } else if (flag == "--spill-dir") {
            if (!next_arg(i, argc, argv, job.spill_dir)) {
                std::cerr << "fibcpugpu-cuda: missing --spill-dir\n";
                return 2;
            }
        } else {
            std::cerr << "fibcpugpu-cuda: unknown calc flag " << flag << "\n";
            return 2;
        }
    }
    if (!has_n) {
        std::cerr << "fibcpugpu-cuda: calc requires --n\n";
        return 2;
    }
    return fib::cuda::run_cuda_calc_worker(job, std::cin, std::cout, std::cerr);
}

int dispatch_dag_list(int argc, char** argv, int start_idx) {
    fib::cuda::CudaDagListJob job;
    for (int i = start_idx; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--plan") {
            if (!next_arg(i, argc, argv, val) || val.empty()) {
                std::cerr << "fibcpugpu-cuda: missing --plan\n";
                return 2;
            }
            job.plan_path = val;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cuda: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p) || p < 1ULL ||
                p > 34ULL) {
                std::cerr << "fibcpugpu-cuda: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cuda: missing --format\n";
                return 2;
            }
            if (val != "json" && val != "txt" && val != "bin") {
                std::cerr << "fibcpugpu-cuda: invalid dag-list --format " << val << "\n";
                return 2;
            }
            job.format = val;
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cuda: missing --out\n";
                return 2;
            }
            job.out_path = val;
        } else if (flag == "--ipc-out") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cuda: missing --ipc-out\n";
                return 2;
            }
            job.ipc_out_path = val;
        } else if (flag == "--spill-dir") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cuda: missing --spill-dir\n";
                return 2;
            }
            job.spill_dir = val;
        } else if (flag == "--quiet" || flag == "--verbose") {
            // Optional compatibility flags consumed cleanly.
        } else {
            std::cerr << "fibcpugpu-cuda: unknown dag-list flag " << flag << "\n";
            return 2;
        }
    }
    if (job.plan_path.empty()) {
        std::cerr << "fibcpugpu-cuda: --mode dag-list requires --plan <path>\n";
        return 2;
    }
    return fib::cuda::run_cuda_dag_list_worker(job, std::cin, std::cout, std::cerr);
}

int dispatch_range(int argc, char** argv) {
    fib::cuda::RangeCudaJob job;
    bool has_start = false;
    bool has_end = false;
    for (int i = 2; i < argc; ++i) {
        const std::string flag = argv[i];
        auto need_val = [&](std::string& out_val) -> bool {
            if (i + 1 >= argc) {
                return false;
            }
            out_val = argv[++i];
            return true;
        };
        std::string val;
        if (flag == "--start") {
            if (!need_val(val) || !fib::common::parse_strict_u64(val, job.start)) {
                std::cerr << "fibcpugpu-cuda: invalid range --start\n";
                return 2;
            }
            has_start = true;
        } else if (flag == "--end") {
            if (!need_val(val) || !fib::common::parse_strict_u64(val, job.end)) {
                std::cerr << "fibcpugpu-cuda: invalid range --end\n";
                return 2;
            }
            has_end = true;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!need_val(val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cuda: invalid range --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--tiles") {
            uint64_t tl = 0ULL;
            if (!need_val(val) || !fib::common::parse_strict_u64(val, tl)) {
                std::cerr << "fibcpugpu-cuda: invalid range --tiles\n";
                return 2;
            }
            job.tiles = static_cast<size_t>(tl);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!need_val(val) || !fib::common::parse_strict_u64(val, p)) {
                std::cerr << "fibcpugpu-cuda: invalid range --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
        } else if (flag == "--format") {
            if (!need_val(job.format)) {
                std::cerr << "fibcpugpu-cuda: missing range --format\n";
                return 2;
            }
        } else {
            std::cerr << "fibcpugpu-cuda: unknown range flag " << flag << "\n";
            return 2;
        }
    }
    if (!has_start || !has_end) {
        std::cerr << "fibcpugpu-cuda: range requires --start and --end\n";
        return 2;
    }
    return fib::cuda::run_range_cuda_worker(job, std::cout, std::cerr);
}

} // namespace

int main(int argc, char** argv) {
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    if (argc < 2) {
        std::cerr << "fibcpugpu-cuda: missing mode (calc|dag-list|range|stream)\n";
        return 2;
    }
    std::string mode = argv[1];
    if (mode == "--mode") {
        if (argc < 3) {
            std::cerr << "fibcpugpu-cuda: missing argument after --mode\n";
            return 2;
        }
        std::string m = argv[2];
        if (m == "dag-list") {
            return dispatch_dag_list(argc, argv, 3);
        }
        std::cerr << "fibcpugpu-cuda: unsupported --mode " << m << "\n";
        return 2;
    }
    if (mode == "calc") {
        return dispatch_calc(argc, argv);
    }
    if (mode == "dag-list") {
        return dispatch_dag_list(argc, argv, 2);
    }
    if (mode == "range") {
        return dispatch_range(argc, argv);
    }
    if (mode == "stream") {
        return dispatch_stream(argc, argv);
    }
    std::cerr << "fibcpugpu-cuda: mode not implemented (" << mode << ")\n";
    return 4;
}
