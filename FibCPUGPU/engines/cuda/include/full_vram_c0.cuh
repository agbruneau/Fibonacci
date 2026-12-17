#pragma once

#include "digest_3hash.hpp"
#include "ntt_3p64.cuh"

#include <cuda_runtime.h>

#include <array>
#include <cstddef>
#include <cstdint>
#include <ostream>
#include <stdexcept>
#include <string>
#include <vector>

namespace fib::cuda3p {

struct Carry192 {
    uint64_t c0;
    uint64_t c1;
    uint64_t c2;
};

struct C0FibResult {
    std::vector<uint64_t> fn;
    std::vector<uint64_t> fnm1;
    uint64_t bitlen = 0ULL;
    bool step_check_ok = true;
    bool tail_zero_ok = true;
    uint64_t r_a2_pint = 0ULL;
    uint64_t r_c2_pint = 0ULL;
    std::string step_op = "UINT64_PREFIX";
};

struct C0DeviceFibView {
    const uint64_t* d_fn = nullptr;
    uint64_t n_fn = 0ULL;
    const uint64_t* d_fnm1 = nullptr;
    uint64_t n_fnm1 = 0ULL;
    uint64_t bitlen = 0ULL;
    std::vector<uint64_t> top_limbs;
    bool cassini_ok = true;
    bool step_check_ok = true;
    bool tail_zero_ok = true;
    uint64_t r_a2_pint = 0ULL;
    uint64_t r_c2_pint = 0ULL;
    std::string step_op = "UINT64_PREFIX";
};

struct C0PrefixPairView {
    const uint64_t* d_a = nullptr;
    uint64_t na = 0ULL;
    const uint64_t* d_c = nullptr;
    uint64_t nc = 0ULL;
    uint64_t k_reached = 0ULL;
    bool tail_zero_ok = true;
};

struct C0DagPair {
    std::vector<uint64_t> f;
    std::vector<uint64_t> l;
};

class FullVramC0AbortError final : public std::runtime_error {
public:
    FullVramC0AbortError(int exit_code, const std::string& msg)
        : std::runtime_error(msg), exit_code_(exit_code) {}

    [[nodiscard]] int exit_code() const noexcept { return exit_code_; }

private:
    int exit_code_;
};

// Full-VRAM / resident-operand GPU executor covering sub-tiers:
//   - C(0-direct): 3x B_direct + resident operands, 100% GPU Garner/carry + Takahashi/DAG (0 inter-step PCIe)
//   - C(0-kara):   5x B_kara + resident operands, 100% GPU Karatsuba + Garner/carry
//   - C(i)-2buf:   2x B_direct + resident d_in + overlapped compute/DMA
//   - C(i)+:       1x B_direct + resident d_in
class FullVramC0Executor {
public:
    FullVramC0Executor() = default;
    ~FullVramC0Executor();

    FullVramC0Executor(const FullVramC0Executor&) = delete;
    FullVramC0Executor& operator=(const FullVramC0Executor&) = delete;

    void init(VRAMTier tier, uint64_t max_n, cudaStream_t stream = nullptr);
    void init_for_limbs(VRAMTier tier, uint64_t max_op_limbs, cudaStream_t stream = nullptr);
    void destroy() noexcept;

    [[nodiscard]] bool is_initialized() const noexcept { return initialized_; }
    [[nodiscard]] VRAMTier tier() const noexcept { return tier_; }
    [[nodiscard]] uint64_t max_op_limbs() const noexcept { return max_op_limbs_; }
    [[nodiscard]] uint64_t max_nfft() const noexcept { return max_nfft_; }
    [[nodiscard]] uint64_t pool_bytes() const noexcept { return pool_words_ * sizeof(uint64_t); }
    [[nodiscard]] bool last_tail_zero_ok() const noexcept { return last_tail_zero_ok_; }

    // Ordered Takahashi doubling milestones for `n` (post-u64-prefix up to `n`), and helper
    // choosing the highest milestone fitting inside `C(0-direct)` for `vram_budget_bytes`.
    [[nodiscard]] static std::vector<uint64_t> build_takahashi_milestones(uint64_t n);
    [[nodiscard]] static uint64_t max_supported_prefix_milestone(
        const std::vector<uint64_t>& milestones, uint64_t vram_budget_bytes) noexcept;

    // Device-to-device zero-PCIe (for C0Direct / C0Kara) squaring & multiplication.
    // For Ci2Buf / CiPlus, keeps d_in resident on GPU and stages residues cleanly.
    void square_device(const uint64_t* d_in, uint64_t l_in, uint64_t* d_out, uint64_t& out_limbs,
                       bool inject_tail_fault = false, cudaStream_t stream = nullptr);

    void mul_device(const uint64_t* d_a, uint64_t la, const uint64_t* d_b, uint64_t lb,
                    uint64_t* d_out, uint64_t& out_limbs, bool inject_tail_fault = false,
                    cudaStream_t stream = nullptr);

    // Host convenience wrappers uploading once, executing on GPU, and returning trimmed limbs.
    void square_host(const uint64_t* a, size_t la, std::vector<uint64_t>& out,
                     bool inject_tail_fault = false);

    void mul_host(const uint64_t* a, size_t la, const uint64_t* b, size_t lb,
                  std::vector<uint64_t>& out, bool inject_tail_fault = false);

    // Full-GPU Takahashi doubling chain for F(n), F(n-1) with ZERO inter-step PCIe transfers
    // when tier is C0Direct or C0Kara (for Ci2Buf/CiPlus uses resident operands).
    [[nodiscard]] C0FibResult compute_fibonacci(uint64_t n, const std::string& fault = "");

    // Device-resident variant keeping F(n) and F(n-1) in VRAM for streaming SHA-256 / .fibc
    // and GPU CHALLENGE reduction without allocating full host limb vectors.
    [[nodiscard]] C0DeviceFibView compute_fibonacci_device(uint64_t n,
                                                           const std::string& fault = "");

    // Execute the Takahashi doubling prefix of `target_n` up to `stop_milestone` 100% in VRAM,
    // returning device views of (F(stop_milestone), F(stop_milestone+1)) for relay to Pipeline3Stage.
    [[nodiscard]] C0PrefixPairView run_doubling_prefix_device(uint64_t target_n,
                                                              uint64_t stop_milestone);

    // Double-buffered pinned D2H export of `n_limbs` words into `h_dst`.
    void export_device_limbs_d2h(const uint64_t* d_src, uint64_t n_limbs, uint64_t* h_dst);

    // Double-buffered pinned streaming D2H (2 x 16 MiB) feeding SHA-NI (and optional .fibc file)
    // directly from device memory without allocating full host limb arrays.
    [[nodiscard]] std::string stream_sha256_and_fibc_from_device(
        uint64_t n, const uint64_t* d_fn, uint64_t n_fn, uint64_t bitlen,
        const std::string& bin_output_path = "");

    // Parallel GPU reduction modulo kPInt = 2^61 - 1 for a device limb pair (d_a, d_b).
    void reduce_pair_mersenne61_gpu(const uint64_t* d_a, uint64_t na, const uint64_t* d_b,
                                    uint64_t nb, uint64_t& out_ra, uint64_t& out_rb,
                                    cudaStream_t stream = nullptr);

    // Parallel GPU Montgomery 64-bit reduction modulo 8 odd CHALLENGE primes for (d_a, d_b).
    void reduce_pair_challenge8_gpu(const uint64_t* d_a, uint64_t na, const uint64_t* d_b,
                                    uint64_t nb, const std::array<uint64_t, 8>& mods,
                                    std::array<uint64_t, 8>& out_a,
                                    std::array<uint64_t, 8>& out_b,
                                    cudaStream_t stream = nullptr);

    // Full-GPU TRIPLE(3k) and QUINTUPLE(5k) DAG step parity kernels.
    void dag_triple_device(const uint64_t* d_fk, uint64_t nf, const uint64_t* d_lk, uint64_t nl,
                           bool k_even, bool need_lucas, uint64_t* d_f3k, uint64_t& out_nf,
                           uint64_t* d_l3k, uint64_t& out_nl, cudaStream_t stream = nullptr);

    void dag_quintuple_device(const uint64_t* d_fk, uint64_t nf, const uint64_t* d_lk, uint64_t nl,
                              bool k_even, bool need_lucas, uint64_t* d_f5k, uint64_t& out_nf,
                              uint64_t* d_l5k, uint64_t& out_nl, cudaStream_t stream = nullptr);

    [[nodiscard]] C0DagPair dag_triple_host(const uint64_t* fk, size_t nf, const uint64_t* lk,
                                            size_t nl, uint64_t k, bool need_lucas);

    [[nodiscard]] C0DagPair dag_quintuple_host(const uint64_t* fk, size_t nf, const uint64_t* lk,
                                               size_t nl, uint64_t k, bool need_lucas);

private:
    bool initialized_ = false;
    VRAMTier tier_ = VRAMTier::C0Direct;
    uint64_t max_op_limbs_ = 0ULL;
    uint64_t max_out_limbs_ = 0ULL;
    uint64_t max_nfft_ = 0ULL;
    bool last_tail_zero_ok_ = true;

    cudaStream_t stream_comp_ = nullptr;
    cudaStream_t stream_dma_ = nullptr;
    bool owns_streams_ = false;

    NttContext ctx_;

    // Contiguous VRAM pool for compacted C(0-direct):
    //   3 * align32(max_nfft_) + 2 * align32(max_op_limbs_ + 64) words.
    uint64_t* d_pool_ = nullptr;
    uint64_t pool_words_ = 0ULL;
    uint64_t* d_state_ = nullptr;
    uint64_t state_half_stride_ = 0ULL;
    uint64_t* d_mul_scratch_ = nullptr;
    uint64_t mul_scratch_words_ = 0ULL;

    // Device NTT residue/scratch buffers:
    //   C0Direct: d_ntt_[0..2] sliced from d_pool_ (d_mul_scratch_ lazy for mul only)
    //   C0Kara:   5x max_nfft_ (half-size)
    //   Ci2Buf:   2x max_nfft_ + resident d_in_ + pinned h_r_
    //   CiPlus:   1x max_nfft_ + resident d_in_ + pinned h_r_
    uint64_t* d_ntt_[5] = {nullptr, nullptr, nullptr, nullptr, nullptr};
    size_t num_ntt_slots_ = 0ULL;
    uint64_t ntt_slot_elems_ = 0ULL;

    // Resident device big-int scratch buffers (non-C0Direct tiers only).
    uint64_t* d_work_[6] = {nullptr, nullptr, nullptr, nullptr, nullptr, nullptr};
    uint64_t work_cap_limbs_ = 0ULL;

    // Pinned host staging (used only for Ci2Buf / CiPlus).
    uint64_t* h_pin_r_[3] = {nullptr, nullptr, nullptr};
    uint64_t pin_cap_limbs_ = 0ULL;

    // Lazy double-buffered pinned staging (2 x 16 MiB) for streaming D2H SHA-256 / export.
    uint64_t* h_stream_pin_[2] = {nullptr, nullptr};
    uint64_t stream_pin_words_ = 0ULL;
    cudaEvent_t ev_stream_pin_[2] = {nullptr, nullptr};

    // Lazy device buffers for GPU Mersenne61 / Challenge8 reductions.
    uint64_t* d_reduce_partials_ = nullptr;
    uint64_t reduce_partials_cap_ = 0ULL;
    uint64_t* d_mont_meta_ = nullptr;

    // GPU Garner carry & (G, P) / S3 hierarchical prefix scan scratch buffers.
    Carry192* d_carries_ = nullptr;
    uint64_t max_chunks_ = 0ULL;
    uint8_t* d_gp_g_[4] = {nullptr, nullptr, nullptr, nullptr};
    uint8_t* d_gp_p_[4] = {nullptr, nullptr, nullptr, nullptr};
    uint8_t* d_gp_cin_[4] = {nullptr, nullptr, nullptr, nullptr};
    uint64_t gp_cap_chunks_ = 0ULL;
    uint32_t* d_tail_flag_ = nullptr;
    int64_t* d_signed_carries_ = nullptr;

    void ensure_gp_capacity(uint64_t num_chunks);
    void ensure_stream_pin_buffers();
    void ensure_reduce_partials(uint64_t elems);
    void ensure_mul_scratch(uint64_t nfft);
    void takahashi_combine_gpu(const uint64_t* d_sa, uint64_t nsa, const uint64_t* d_sc,
                               uint64_t nsc, bool bit, bool k_is_odd, uint64_t out_len,
                               uint64_t* d_out_a, uint64_t* d_out_c, cudaStream_t stream);
    void garner_carry_2pass_gpu(const uint64_t* d_r0, const uint64_t* d_r1, const uint64_t* d_r2,
                                uint64_t out_len, uint64_t* d_out, cudaStream_t stream);
    void square_or_mul_direct_gpu(const uint64_t* d_a, uint64_t la, const uint64_t* d_b,
                                  uint64_t lb, bool is_square, uint64_t* d_out,
                                  uint64_t& out_limbs, bool inject_tail_fault,
                                  cudaStream_t stream);
    void square_or_mul_kara_gpu(const uint64_t* d_a, uint64_t la, const uint64_t* d_b, uint64_t lb,
                                bool is_square, uint64_t* d_out, uint64_t& out_limbs,
                                bool inject_tail_fault, cudaStream_t stream);
    void square_or_mul_staged_gpu(const uint64_t* d_a, uint64_t la, const uint64_t* d_b,
                                  uint64_t lb, bool is_square, uint64_t* d_out,
                                  uint64_t& out_limbs, bool inject_tail_fault,
                                  cudaStream_t stream);
};

struct RangeHbmResult {
    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_bitlen = 0ULL;
    std::string last_sci = "0";
    common::Digest3Hash digest{};
    size_t tiles_used = 1ULL;
    double seed_ms = 0.0;
    double step_ms = 0.0;
};

// GPU HBM consecutive range executor using 1 tile (L4) up to 4 tiles (A100/H100),
// projecting each term `val_k` via warp `__shfl_xor_sync` + `atomicXor` into Digest3Hash.
class RangeHbmExecutor {
public:
    [[nodiscard]] static size_t recommended_tiles(uint64_t vram_free_bytes) noexcept;

    [[nodiscard]] RangeHbmResult compute_digest_range(uint64_t start, uint64_t end,
                                                      size_t requested_tiles = 0ULL,
                                                      int sci_precision = 7,
                                                      size_t cpu_seed_threads = 4ULL);
};

// Reusable GPU 3-prime Garner + hierarchical carry ripple using caller-owned VRAM scratch.
// `d_out` may alias `d_r0` (or `d_r1`/`d_r2`).
[[nodiscard]] size_t gpu_garner_scratch_bytes(uint64_t out_len) noexcept;
void launch_gpu_garner_64to64(const uint64_t* d_r0, const uint64_t* d_r1, const uint64_t* d_r2,
                              uint64_t out_len, uint64_t* d_out, void* d_scratch,
                              size_t scratch_bytes, cudaStream_t stream);

// Reusable GPU Montgomery 64-bit challenge8 reduction helpers (zero extra kernels).
inline constexpr uint64_t kChallenge8ChunkElems = 65536ULL;
inline constexpr uint64_t kChallenge8MetaWords = 8ULL * 260ULL;
void build_challenge8_mont_meta(const std::array<uint64_t, 8>& mods, uint64_t* h_meta_out,
                                std::array<uint64_t, 8>& out_chunk_mul);
void launch_reduce_challenge8_mont_pair_raw(const uint64_t* d_a, uint64_t na, const uint64_t* d_b,
                                            uint64_t nb, const uint64_t* d_meta,
                                            uint64_t num_chunks, uint64_t* d_partials,
                                            cudaStream_t stream);

} // namespace fib::cuda3p

namespace fib::cuda {

struct RangeCudaJob {
    uint64_t start = 0ULL;
    uint64_t end = 0ULL;
    size_t threads = 0ULL;
    size_t tiles = 0ULL;
    int precision = 7;
    std::string format = "digest";
};

[[nodiscard]] int run_range_cuda_worker(const RangeCudaJob& job, std::ostream& out,
                                        std::ostream& err);

} // namespace fib::cuda
