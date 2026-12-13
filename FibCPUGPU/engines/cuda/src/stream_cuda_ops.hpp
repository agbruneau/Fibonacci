#pragma once

#include "digest_3hash.hpp"
#include "pow10_inv_tbl.hpp"
#include "sci_stream.hpp"

#include <cstdint>
#include <ostream>
#include <string>

namespace fib::cuda {

enum class StreamOutFormat : uint8_t {
    Digest = 0,
    Sci = 1,
    SciBin = 2,
    Mod = 3,
};

struct CudaStreamJob {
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

struct CudaDigestResult {
    common::Digest3Hash digest{};
    uint64_t bf512_count = 0ULL;
    common::detail::SciU128 last_q{};
    uint64_t last_e10 = 0ULL;
    double kernel_ms = 0.0;
};

[[nodiscard]] bool init_cuda_device(std::ostream& err);

[[nodiscard]] bool run_cuda_mod_blockadd_digest(uint64_t start, uint64_t count,
                                                const common::ModulusSpec& spec, int grid,
                                                int block, bool raw_xor_only,
                                                CudaDigestResult& out, std::ostream& err);

[[nodiscard]] bool run_cuda_mod_leapfrog32_digest(uint64_t start, uint64_t count,
                                                  const common::ModulusSpec& spec, int grid,
                                                  int block, CudaDigestResult& out,
                                                  std::ostream& err);

[[nodiscard]] bool run_cuda_mod_leapfrog32_vram(uint64_t start, uint64_t count,
                                                const common::ModulusSpec& spec, void* d_out,
                                                int grid, int block, double& out_kernel_ms,
                                                std::ostream& err);

[[nodiscard]] bool run_cuda_sci_digest(uint64_t start, uint64_t end, int precision, int grid,
                                       int block, uint64_t forced_bf512_modulus,
                                       uint64_t forced_bf512_target, CudaDigestResult& out,
                                       std::ostream& err);

[[nodiscard]] bool run_cuda_sci_smem_transpose_vram(
    uint64_t start, uint64_t count, int precision, uint64_t* d_q_lo, uint64_t* d_q_hi,
    uint64_t* d_e_out, uint64_t* d_bf512_count, int grid, uint64_t forced_bf512_modulus,
    double& out_kernel_ms, std::ostream& err);

[[nodiscard]] int run_stream_cuda_worker(const CudaStreamJob& job, std::ostream& out,
                                         std::ostream& err);

} // namespace fib::cuda
