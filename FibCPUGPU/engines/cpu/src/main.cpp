#include "cpu_ops.hpp"
#include "protocol_jsonl.hpp"

#include <cstdlib>
#include <iostream>
#include <string>
#include <vector>

#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

namespace {

bool next_arg(int& i, int argc, char** argv, std::string& val) {
    if (i + 1 >= argc) {
        return false;
    }
    val = argv[++i];
    return true;
}

int parse_cpu_threshold_flag(int& i, int argc, char** argv, const std::string& flag,
                             size_t& toom3_limbs, size_t& ntt_limbs, bool& handled) {
    handled = false;
    std::string val;
    if (flag == "--toom3-limbs") {
        handled = true;
        uint64_t t = 0ULL;
        if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t) || t < 64ULL) {
            std::cerr << "fibcpugpu-cpu: invalid --toom3-limbs\n";
            return 2;
        }
        toom3_limbs = static_cast<size_t>(t);
        return 0;
    }
    if (flag == "--ntt-limbs") {
        handled = true;
        uint64_t t = 0ULL;
        if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t) || t < 16ULL) {
            std::cerr << "fibcpugpu-cpu: invalid --ntt-limbs\n";
            return 2;
        }
        ntt_limbs = static_cast<size_t>(t);
        return 0;
    }
    return 0;
}

int dispatch_calc(int argc, char** argv) {
    fib::cpu::CalcJob job;
    bool has_n = false;
    for (int i = 2; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--n") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.n)) {
                std::cerr << "fibcpugpu-cpu: invalid --n\n";
                return 2;
            }
            has_n = true;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cpu: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p)) {
                std::cerr << "fibcpugpu-cpu: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, job.format)) {
                std::cerr << "fibcpugpu-cpu: missing --format\n";
                return 2;
            }
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, job.out_path)) {
                std::cerr << "fibcpugpu-cpu: missing --out\n";
                return 2;
            }
        } else if (flag == "--spill") {
            if (!next_arg(i, argc, argv, job.spill_mode)) {
                std::cerr << "fibcpugpu-cpu: missing --spill\n";
                return 2;
            }
        } else if (flag == "--spill-dir") {
            if (!next_arg(i, argc, argv, job.spill_dir)) {
                std::cerr << "fibcpugpu-cpu: missing --spill-dir\n";
                return 2;
            }
        } else {
            bool thresh_handled = false;
            const int rc = parse_cpu_threshold_flag(i, argc, argv, flag, job.toom3_limbs,
                                                    job.ntt_limbs, thresh_handled);
            if (rc != 0) {
                return rc;
            }
            if (!thresh_handled) {
                std::cerr << "fibcpugpu-cpu: unknown calc flag " << flag << "\n";
                return 2;
            }
        }
    }
    if (!has_n) {
        std::cerr << "fibcpugpu-cpu: calc requires --n\n";
        return 2;
    }
    return fib::cpu::run_calc_c2_worker(job, std::cin, std::cout, std::cerr);
}

int dispatch_range_or_stride(int argc, char** argv, bool is_stride) {
    fib::cpu::RangeJob job;
    job.is_stride = is_stride;
    bool has_start = false;
    bool has_end = false;
    bool has_step = false;
    for (int i = 2; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--start") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.start)) {
                std::cerr << "fibcpugpu-cpu: invalid --start\n";
                return 2;
            }
            has_start = true;
        } else if (flag == "--end") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.end)) {
                std::cerr << "fibcpugpu-cpu: invalid --end\n";
                return 2;
            }
            has_end = true;
        } else if (flag == "--step" && is_stride) {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.step)) {
                std::cerr << "fibcpugpu-cpu: invalid --step\n";
                return 2;
            }
            has_step = true;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cpu: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--tile-s") {
            uint64_t s = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, s)) {
                std::cerr << "fibcpugpu-cpu: invalid --tile-s\n";
                return 2;
            }
            job.tile_s = static_cast<size_t>(s);
        } else if (flag == "--tile-k") {
            uint64_t k = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, k)) {
                std::cerr << "fibcpugpu-cpu: invalid --tile-k\n";
                return 2;
            }
            job.tile_k = static_cast<size_t>(k);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p)) {
                std::cerr << "fibcpugpu-cpu: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --format\n";
                return 2;
            }
            if (val == "none") {
                job.format = fib::common::RangeOutFormat::None;
            } else if (val == "digest") {
                job.format = fib::common::RangeOutFormat::Digest;
            } else if (val == "bin") {
                job.format = fib::common::RangeOutFormat::Bin;
            } else if (val == "sci") {
                job.format = fib::common::RangeOutFormat::Sci;
            } else {
                std::cerr << "fibcpugpu-cpu: invalid --format " << val << "\n";
                return 2;
            }
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, job.out_path)) {
                std::cerr << "fibcpugpu-cpu: missing --out\n";
                return 2;
            }
        } else if (flag == "--ipc-out") {
            if (!next_arg(i, argc, argv, job.ipc_out_path)) {
                std::cerr << "fibcpugpu-cpu: missing --ipc-out\n";
                return 2;
            }
        } else {
            std::cerr << "fibcpugpu-cpu: unknown range/stride flag " << flag << "\n";
            return 2;
        }
    }
    if (!has_start || !has_end) {
        std::cerr << "fibcpugpu-cpu: missing --start or --end\n";
        return 2;
    }
    if (is_stride) {
        if (!has_step || job.step == 0ULL) {
            std::cerr << "fibcpugpu-cpu: stride requires --step >= 1\n";
            return 2;
        }
        return fib::cpu::run_stride_worker(job, std::cout, std::cerr);
    }
    return fib::cpu::run_range_worker(job, std::cout, std::cerr);
}

int dispatch_stream(int argc, char** argv) {
    fib::cpu::StreamJob job;
    bool has_start = false;
    bool has_end = false;
    for (int i = 2; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--start") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.start)) {
                std::cerr << "fibcpugpu-cpu: invalid --start\n";
                return 2;
            }
            has_start = true;
        } else if (flag == "--end") {
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, job.end)) {
                std::cerr << "fibcpugpu-cpu: invalid --end\n";
                return 2;
            }
            has_end = true;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cpu: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p)) {
                std::cerr << "fibcpugpu-cpu: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
            job.precision_set = true;
        } else if (flag == "--modulus") {
            if (!next_arg(i, argc, argv, job.modulus)) {
                std::cerr << "fibcpugpu-cpu: missing --modulus\n";
                return 2;
            }
            job.modulus_set = true;
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --format\n";
                return 2;
            }
            if (val == "digest") {
                job.format = fib::cpu::StreamOutFormat::Digest;
            } else if (val == "sci") {
                job.format = fib::cpu::StreamOutFormat::Sci;
            } else if (val == "sci-bin") {
                job.format = fib::cpu::StreamOutFormat::SciBin;
            } else if (val == "mod") {
                job.format = fib::cpu::StreamOutFormat::Mod;
            } else {
                std::cerr << "fibcpugpu-cpu: invalid stream --format " << val << "\n";
                return 2;
            }
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, job.out_path)) {
                std::cerr << "fibcpugpu-cpu: missing --out\n";
                return 2;
            }
        } else if (flag == "--ipc-out") {
            if (!next_arg(i, argc, argv, job.ipc_out_path)) {
                std::cerr << "fibcpugpu-cpu: missing --ipc-out\n";
                return 2;
            }
        } else {
            std::cerr << "fibcpugpu-cpu: unknown stream flag " << flag << "\n";
            return 2;
        }
    }
    if (!has_start || !has_end) {
        std::cerr << "fibcpugpu-cpu: stream requires --start and --end\n";
        return 2;
    }
    return fib::cpu::run_stream_worker(job, std::cout, std::cerr);
}

} // namespace

int dispatch_dag_list(int argc, char** argv, int start_idx) {
    fib::cpu::DagListJob job;
    for (int i = start_idx; i < argc; ++i) {
        std::string flag = argv[i];
        std::string val;
        if (flag == "--plan") {
            if (!next_arg(i, argc, argv, val) || val.empty()) {
                std::cerr << "fibcpugpu-cpu: missing --plan\n";
                return 2;
            }
            job.plan_path = val;
        } else if (flag == "--threads") {
            uint64_t t = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, t)) {
                std::cerr << "fibcpugpu-cpu: invalid --threads\n";
                return 2;
            }
            job.threads = static_cast<size_t>(t);
        } else if (flag == "--toom3-limbs" || flag == "--ntt-limbs") {
            bool thresh_handled = false;
            const int rc = parse_cpu_threshold_flag(i, argc, argv, flag, job.toom3_limbs,
                                                    job.ntt_limbs, thresh_handled);
            if (rc != 0) {
                return rc;
            }
        } else if (flag == "--precision") {
            uint64_t p = 0ULL;
            if (!next_arg(i, argc, argv, val) || !fib::common::parse_strict_u64(val, p) || p < 1ULL || p > 34ULL) {
                std::cerr << "fibcpugpu-cpu: invalid --precision\n";
                return 2;
            }
            job.precision = static_cast<int>(p);
        } else if (flag == "--format") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --format\n";
                return 2;
            }
            if (val != "json" && val != "txt" && val != "bin") {
                std::cerr << "fibcpugpu-cpu: invalid dag-list --format " << val << "\n";
                return 2;
            }
            job.format = val;
        } else if (flag == "--out") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --out\n";
                return 2;
            }
            job.out_path = val;
        } else if (flag == "--ipc-out") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --ipc-out\n";
                return 2;
            }
            job.ipc_out_path = val;
        } else if (flag == "--spill-dir") {
            if (!next_arg(i, argc, argv, val)) {
                std::cerr << "fibcpugpu-cpu: missing --spill-dir\n";
                return 2;
            }
        } else if (flag == "--quiet" || flag == "--verbose") {
            // Optional compatibility flags consumed cleanly.
        } else {
            std::cerr << "fibcpugpu-cpu: unknown dag-list flag " << flag << "\n";
            return 2;
        }
    }
    if (job.plan_path.empty()) {
        std::cerr << "fibcpugpu-cpu: --mode dag-list requires --plan <path>\n";
        return 2;
    }
    return fib::cpu::run_cpu_dag_list_worker(job, std::cin, std::cout, std::cerr);
}

int main(int argc, char** argv) {
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
#endif
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    if (argc < 2) {
        std::cerr << "fibcpugpu-cpu: missing mode (calc|dag-list|range|stride|stream)\n";
        return 2;
    }
    std::string mode = argv[1];
    if (mode == "--mode") {
        if (argc < 3) {
            std::cerr << "fibcpugpu-cpu: missing argument after --mode\n";
            return 2;
        }
        std::string m = argv[2];
        if (m == "dag-list") {
            return dispatch_dag_list(argc, argv, 3);
        }
        std::cerr << "fibcpugpu-cpu: unsupported --mode " << m << "\n";
        return 2;
    }
    if (mode == "calc") {
        return dispatch_calc(argc, argv);
    }
    if (mode == "dag-list") {
        return dispatch_dag_list(argc, argv, 2);
    }
    if (mode == "range") {
        return dispatch_range_or_stride(argc, argv, false);
    }
    if (mode == "stride") {
        return dispatch_range_or_stride(argc, argv, true);
    }
    if (mode == "stream") {
        return dispatch_stream(argc, argv);
    }
    std::cerr << "fibcpugpu-cpu: mode not yet wired (" << mode << ")\n";
    return 4;
}
