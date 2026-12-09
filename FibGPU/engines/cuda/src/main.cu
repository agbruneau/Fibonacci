#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <cinttypes>
#include <cstdio>
#include <cstring>
#include <ctime>

namespace {

int parse_flag_value(const char* arg, const char* flag, int argc, char** argv, int* idx, const char** out_val) {
    size_t flen = std::strlen(flag);
    if (std::strcmp(arg, flag) == 0) {
        if (*idx + 1 >= argc) {
            return -1;
        }
        *idx += 1;
        *out_val = argv[*idx];
        return 1;
    }
    if (std::strncmp(arg, flag, flen) == 0 && arg[flen] == '=') {
        *out_val = arg + flen + 1;
        return 1;
    }
    return 0;
}

bool parse_range_spec(const char* raw, uint64_t& start_out, uint64_t& end_out) {
    const char* dots = std::strstr(raw, "..");
    if (dots == nullptr || std::strstr(dots + 2, "..") != nullptr) {
        return false;
    }
    size_t s_len = static_cast<size_t>(dots - raw);
    const char* e_str = dots + 2;
    size_t e_len = std::strlen(e_str);
    uint64_t s = 0ULL, e = 0ULL;
    if (!fibcuda::parse_strict_uint64(raw, s_len, &s) ||
        !fibcuda::parse_strict_uint64(e_str, e_len, &e) ||
        s > e) {
        return false;
    }
    start_out = s;
    end_out = e;
    return true;
}

} // namespace

int main(int argc, char** argv) {
    const char* mode = nullptr;
    bool has_n = false;
    uint64_t n = 0ULL;
    bool has_list_range = false;
    uint64_t range_start = 0ULL;
    uint64_t range_end = 0ULL;
    bool list_stdin = false;
    int list_fmt = 0; // 0=none, 1=bin, 2=sci
    int precision = fibcuda::SCI_DEFAULT_PRECISION;
    bool allow_slow_fp64 = false;
    const char* export_bin = nullptr;
    bool use_zstd = false;

    for (int i = 1; i < argc; ++i) {
        const char* arg = argv[i];
        const char* val = nullptr;
        int matched = 0;

        if (std::strcmp(arg, "--allow-slow-fp64") == 0) {
            allow_slow_fp64 = true;
            continue;
        }
        if (std::strcmp(arg, "--zstd") == 0) {
            use_zstd = true;
            continue;
        }
        if (std::strcmp(arg, "--list-stdin") == 0) {
            list_stdin = true;
            continue;
        }

        matched = parse_flag_value(arg, "--mode", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --mode requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (std::strcmp(val, "cufft") != 0 && std::strcmp(val, "ntt") != 0) {
                std::fprintf(stderr, "fib_cuda: invalid --mode '%s'\n", val);
                return 2;
            }
            mode = val;
            continue;
        }

        matched = parse_flag_value(arg, "--n", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --n requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (!fibcuda::parse_strict_uint64(val, std::strlen(val), &n)) {
                std::fprintf(stderr, "fib_cuda: invalid --n '%s'\n", val);
                return 2;
            }
            has_n = true;
            continue;
        }

        matched = parse_flag_value(arg, "--list-range", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --list-range requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (!parse_range_spec(val, range_start, range_end)) {
                std::fprintf(stderr, "fib_cuda: invalid --list-range '%s'\n", val);
                return 2;
            }
            has_list_range = true;
            continue;
        }

        matched = parse_flag_value(arg, "--format", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --format requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (std::strcmp(val, "none") == 0) {
                list_fmt = 0;
            } else if (std::strcmp(val, "bin") == 0) {
                list_fmt = 1;
            } else if (std::strcmp(val, "sci") == 0) {
                list_fmt = 2;
            } else {
                std::fprintf(stderr, "fib_cuda: invalid --format '%s'\n", val);
                return 2;
            }
            continue;
        }

        matched = parse_flag_value(arg, "--precision", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --precision requires a value\n");
            return 2;
        }
        if (matched > 0) {
            uint64_t pval = 0ULL;
            if (!fibcuda::parse_strict_uint64(val, std::strlen(val), &pval) ||
                pval < static_cast<uint64_t>(fibcuda::SCI_MIN_PRECISION) ||
                pval > static_cast<uint64_t>(fibcuda::SCI_MAX_PRECISION)) {
                std::fprintf(stderr, "fib_cuda: invalid --precision '%s'\n", val);
                return 2;
            }
            precision = static_cast<int>(pval);
            continue;
        }

        matched = parse_flag_value(arg, "--export-bin", argc, argv, &i, &val);
        if (matched < 0) {
            std::fprintf(stderr, "fib_cuda: --export-bin requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (val[0] == '\0') {
                std::fprintf(stderr, "fib_cuda: --export-bin must not be empty\n");
                return 2;
            }
            export_bin = val;
            continue;
        }

        std::fprintf(stderr, "fib_cuda: unknown or unexpected argument %s\n", arg);
        return 2;
    }

    if (mode == nullptr) {
        std::fprintf(stderr, "fib_cuda: missing required --mode <cufft|ntt>\n");
        return 2;
    }

    if (has_list_range || list_stdin) {
        if (has_n || (has_list_range && list_stdin) || use_zstd) {
            std::fprintf(stderr, "fib_cuda: invalid flag combination for list mode\n");
            return 2;
        }
        if (export_bin != nullptr) {
            list_fmt = 1;
        }
        if (has_list_range) {
            return fibcuda::run_cuda_list_range(mode, range_start, range_end, list_fmt, precision, export_bin, allow_slow_fp64);
        }
        return fibcuda::run_cuda_list_stdin(mode, list_fmt, precision, export_bin, allow_slow_fp64);
    }

    if (!has_n) {
        std::fprintf(stderr, "fib_cuda: missing required --n <N>\n");
        return 2;
    }
    if (use_zstd && export_bin == nullptr) {
        std::fprintf(stderr, "fib_cuda: --zstd requires --export-bin\n");
        return 2;
    }

    struct timespec t_start{};
    clock_gettime(CLOCK_MONOTONIC, &t_start);

    if (std::strcmp(mode, "ntt") == 0) {
        return fibcuda::run_takahashi_ntt_streaming(n, precision, export_bin, use_zstd, false, t_start);
    }
    return fibcuda::run_takahashi_cufft_streaming(n, allow_slow_fp64, precision, export_bin, use_zstd, t_start);
}
