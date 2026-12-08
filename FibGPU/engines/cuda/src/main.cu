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

} // namespace

int main(int argc, char** argv) {
    const char* mode = nullptr;
    bool has_n = false;
    uint64_t n = 0ULL;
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
        return fibcuda::run_takahashi_ntt_streaming(n, export_bin, use_zstd, false, t_start);
    }
    return fibcuda::run_takahashi_cufft_streaming(n, allow_slow_fp64, export_bin, use_zstd, t_start);
}
