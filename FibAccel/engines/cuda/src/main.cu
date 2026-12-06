#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <cinttypes>
#include <cstdio>
#include <cstring>
#include <ctime>

namespace {

double elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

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

    const bool is_ntt = (std::strcmp(mode, "ntt") == 0);
    struct timespec t_start{}, t_compute_end{}, t_verify_start{}, t_verify_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_start);

    std::vector<uint64_t> fn;
    std::vector<uint64_t> fnm1;
    uint64_t bitlen = 0ULL;
    double max_roe = 0.0;
    bool doubling_ok = false;

    if (is_ntt) {
        fibcuda::NttComputeResult ntt_res = fibcuda::run_takahashi_ntt(n);
        if (ntt_res.exit_code != 0) {
            return ntt_res.exit_code;
        }
        fn = std::move(ntt_res.fn);
        fnm1 = std::move(ntt_res.fnm1);
        bitlen = ntt_res.bitlen;
        doubling_ok = ntt_res.doubling_ok;
    } else {
        fibcuda::CufftComputeResult cufft_res = fibcuda::run_takahashi_cufft(n, allow_slow_fp64);
        if (cufft_res.exit_code != 0) {
            return cufft_res.exit_code;
        }
        fn = std::move(cufft_res.fn);
        fnm1 = std::move(cufft_res.fnm1);
        bitlen = cufft_res.bitlen;
        max_roe = cufft_res.max_roe;
        doubling_ok = cufft_res.doubling_ok;
    }
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = elapsed_ms(t_start, t_compute_end);

    char sha_hex[65];
    if (!fibcuda::compute_fibc_sha256(n, bitlen, fn.data(), fn.size(), sha_hex)) {
        std::fprintf(stderr, "fib_cuda: failed to hash FIBC v1 stream\n");
        return 4;
    }

    char top18[19];
    if (!fibcuda::compute_top18(fn.data(), fn.size(), bitlen, top18)) {
        std::fprintf(stderr, "fib_cuda: failed to compute top18_digits\n");
        return 4;
    }

    char mod18[19];
    fibcuda::compute_mod10e18(fn.data(), fn.size(), mod18);

    const char* engine_name = is_ntt ? "cuda-ntt" : "cuda-cufft";
    if (!fibcuda::emit_commit(stdout, engine_name, n, bitlen,
                              static_cast<uint64_t>(fn.size()),
                              sha_hex, top18, mod18, compute_ms, max_roe, !is_ntt)) {
        std::fprintf(stderr, "fib_cuda: failed to write COMMIT\n");
        return 4;
    }

    char challenge_line[fibcuda::PROTOCOL_MAX_LINE + 1];
    size_t challenge_len = 0;
    if (!fibcuda::read_bounded_line(stdin, challenge_line, sizeof(challenge_line), &challenge_len)) {
        std::fprintf(stderr, "fib_cuda: missing or oversized CHALLENGE line\n");
        return 2;
    }

    uint64_t primes[8];
    if (!fibcuda::parse_challenge_line(challenge_line, challenge_len, primes)) {
        std::fprintf(stderr, "fib_cuda: invalid or composite CHALLENGE primes\n");
        return 2;
    }

    clock_gettime(CLOCK_MONOTONIC, &t_verify_start);
    uint64_t fn_mod_p[8];
    uint64_t fnm1_mod_p[8];
    for (int i = 0; i < 8; ++i) {
        fn_mod_p[i] = fibcuda::reduce_limbs_mod_u64(fn.data(), fn.size(), primes[i]);
        fnm1_mod_p[i] = fibcuda::reduce_limbs_mod_u64(fnm1.data(), fnm1.size(), primes[i]);
    }
    bool cassini_ok = fibcuda::check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);
    clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
    double verify_ms = elapsed_ms(t_verify_start, t_verify_end);

    if (!fibcuda::emit_proof(stdout, fn_mod_p, fnm1_mod_p, cassini_ok, doubling_ok, verify_ms)) {
        std::fprintf(stderr, "fib_cuda: failed to write PROOF\n");
        return 4;
    }

    if (!cassini_ok || !doubling_ok) {
        std::fprintf(stderr, "fib_cuda: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                     cassini_ok ? 1 : 0, doubling_ok ? 1 : 0);
        return 3;
    }

    if (export_bin != nullptr) {
        if (!fibcuda::write_fibc_file(export_bin, n, bitlen, fn.data(), fn.size(), use_zstd)) {
            std::fprintf(stderr, "fib_cuda: failed to write FIBC export %s\n", export_bin);
            return 4;
        }
    }

    return 0;
}
