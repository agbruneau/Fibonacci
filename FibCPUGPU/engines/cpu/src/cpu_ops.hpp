#pragma once

#include "l1_tiled.hpp"
#include "mul_sub.hpp"
#include "transform_cache.hpp"
#include <cstddef>
#include <cstdint>
#include <iostream>
#include <string>

namespace fib::cpu {

struct CalcJob {
    uint64_t n = 0ULL;
    size_t threads = 0ULL;
    int precision = 7;
    std::string format = "none"; // "none", "bin", "sci"
    std::string out_path;
    std::string spill_mode = "auto"; // "auto", "off", "on"
    std::string spill_dir;
    size_t toom3_limbs = 384ULL;
    size_t ntt_limbs = 4096ULL;
    common::LargeMulHook ntt_hook = nullptr;
    void* ntt_ctx = nullptr;
};

struct RangeJob {
    uint64_t start = 0ULL;
    uint64_t end = 0ULL;
    uint64_t step = 1ULL;
    bool is_stride = false;
    size_t threads = 0ULL;
    size_t tile_s = 1024ULL;
    size_t tile_k = 256ULL;
    int precision = 7;
    common::RangeOutFormat format = common::RangeOutFormat::None;
    std::string out_path;
    std::string ipc_out_path;
    common::LargeMulHook ntt_hook = nullptr;
    void* ntt_ctx = nullptr;
};

[[nodiscard]] int run_calc_worker(const CalcJob& job, std::istream& in, std::ostream& out,
                                  std::ostream& err);

[[nodiscard]] common::FibCalcResult compute_fibonacci_c2_ntt(uint64_t n, size_t num_threads);

[[nodiscard]] int run_calc_c2_worker(const CalcJob& job, std::istream& in, std::ostream& out,
                                     std::ostream& err);

[[nodiscard]] int run_range_worker(const RangeJob& job, std::ostream& out, std::ostream& err);

[[nodiscard]] int run_stride_worker(const RangeJob& job, std::ostream& out, std::ostream& err);

// Direct Regime-3 Q^Delta 5-NTT chain driver (for T05 unit & cache benchmarks).
struct StrideRegime3Result {
    std::vector<uint64_t> last_fn;
    common::Digest3Hash digest{};
    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
};

[[nodiscard]] StrideRegime3Result run_stride_regime3_ntt_chain(
    uint64_t start_k, uint64_t step_delta, uint64_t count, size_t n_ntt,
    common::TransformCache& cache, bool use_cache, size_t ntt_threads);

enum class StreamOutFormat : uint8_t {
    Digest = 0,
    Sci = 1,
    SciBin = 2,
    Mod = 3,
};

struct StreamJob {
    uint64_t start = 0ULL;
    uint64_t end = 0ULL;
    size_t threads = 0ULL;
    int precision = 7;
    bool precision_set = false;
    std::string modulus = "2^64";
    bool modulus_set = false;
    StreamOutFormat format = StreamOutFormat::Digest;
    std::string out_path;
    std::string ipc_out_path;
};

[[nodiscard]] int run_stream_worker(const StreamJob& job, std::ostream& out, std::ostream& err);

struct DagListJob {
    std::string plan_path;
    std::string out_path;
    std::string ipc_out_path;
    std::string format = "json";
    int precision = 7;
    size_t threads = 0ULL;
    size_t toom3_limbs = 384ULL;
    size_t ntt_limbs = 4096ULL;
};

[[nodiscard]] int run_cpu_dag_list_worker(const DagListJob& job, std::istream& in, std::ostream& out,
                                          std::ostream& err);

} // namespace fib::cpu
