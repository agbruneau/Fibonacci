#pragma once

#include "l1_tiled.hpp"
#include "mul_sub.hpp"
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

[[nodiscard]] int run_range_worker(const RangeJob& job, std::ostream& out, std::ostream& err);

} // namespace fib::cpu
