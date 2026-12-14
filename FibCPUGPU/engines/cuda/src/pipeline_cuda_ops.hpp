#pragma once

#include "bailey_4step.cuh"
#include "ntt_3p64.cuh"
#include "odirect_spill.hpp"

#include <cstddef>
#include <cstdint>
#include <cuda_runtime.h>
#include <functional>
#include <iostream>
#include <memory>
#include <stdexcept>
#include <string>
#include <vector>

namespace fib::common {
class IDagBackend;
struct LocalFFTCacheStats;
} // namespace fib::common

namespace fib::cuda {

struct CudaCalcJob {
    uint64_t n = 0ULL;
    size_t threads = 0ULL;
    int precision = 7;
    std::string format = "none"; // "none", "bin", "sci"
    std::string out_path;
    std::string spill_mode = "auto"; // "auto", "off", "on"
    std::string spill_dir;           // empty -> "/tmp" on Linux/WSL2
};

// Structured runtime abort mapped cleanly to CLI normative exit codes:
//   3 = verification / sentinel failure
//   4 = infrastructure / VRAM / RAM / disk / I/O failure
class PipelineAbortError : public std::runtime_error {
public:
    PipelineAbortError(int exit_code, std::string msg)
        : std::runtime_error(std::move(msg)), exit_code_(exit_code) {}

    [[nodiscard]] int exit_code() const noexcept { return exit_code_; }

private:
    int exit_code_;
};

// 3-stage vertical GPU<->CPU NTT squaring pipeline:
//   Stage 1: CUDA StreamCompute (NTT forward, square, inverse, sentinel)
//   Stage 2: CUDA StreamDMA     (4x64 MiB = 256 MiB pinned ring + cudaEventSynchronize)
//   Stage 3: 24T CPU Garner 192b in-place + carry ripple + Takahashi combine + O_DIRECT
class Pipeline3Stage {
public:
    static constexpr size_t kRingSlots = 4ULL;
    static constexpr size_t kMaxSlotBytes = 64ULL * 1024ULL * 1024ULL;
    static constexpr size_t kMaxSlotWords = kMaxSlotBytes / sizeof(uint64_t);

    Pipeline3Stage() = default;
    ~Pipeline3Stage();

    Pipeline3Stage(const Pipeline3Stage&) = delete;
    Pipeline3Stage& operator=(const Pipeline3Stage&) = delete;

    // Initializes device context, enforces parametric req_tier_guard(max_n) under
    // 0.60 GiB overhead (honoring FIBCPUGPU_MAX_VRAM_MIB if present), allocates
    // VRAM working buffers (or C(iii) Bailey 4-step tiled executor when V_budget < req_Ci_guard).
    // Throws PipelineAbortError(4, ...) if VRAM < req_Ciii_guard(max_n).
    void init(uint64_t max_n, size_t num_threads, std::ostream& err_out);
    void destroy() noexcept;
    void set_spill_dir(std::string spill_dir) { spill_dir_ = std::move(spill_dir); }
    void set_tier_override(fib::cuda3p::VRAMTier tier) noexcept {
        has_tier_override_ = true;
        tier_override_ = tier;
    }

    [[nodiscard]] fib::cuda3p::VRAMTier tier() const noexcept { return tier_; }
    [[nodiscard]] size_t num_threads() const noexcept { return num_threads_; }
    [[nodiscard]] uint64_t vram_free_bytes() const noexcept { return vram_free_bytes_; }
    [[nodiscard]] uint64_t vram_budget_bytes() const noexcept { return vram_budget_bytes_; }
    [[nodiscard]] size_t ring_bytes() const noexcept { return ring_slots_ * slot_words_ * sizeof(uint64_t); }
    void reset_tail_zero_ok() noexcept { last_tail_zero_ok_ = true; }
    [[nodiscard]] bool last_tail_zero_ok() const noexcept { return last_tail_zero_ok_; }
    void mark_tail_zero_status(bool ok) noexcept { last_tail_zero_ok_ = last_tail_zero_ok_ && ok; }

    // Squares canonical big integer `a[0..l_limbs)` using 3x64b RNS-NTT + 2-pass base-2^64 Garner.
    // Populates `out_buf` (reallocated to >= 2*l_limbs) and returns trimmed canonical limb length.
    // If `on_input_consumed` is set, invokes it on prime p3 right after H2D completes so `"spill-odirect"`
    // can munmap `a` (-4.04 GiB) before Garner completes (peak RSS <= 21.0 GiB).
    [[nodiscard]] size_t square_bigint(const uint64_t* a, uint64_t l_limbs,
                                       fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                       const std::function<void()>& on_input_consumed = nullptr,
                                       bool inject_tail_fault = false);

    [[nodiscard]] size_t mul_bigint(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                                    fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                    const std::function<void()>& on_input_consumed = nullptr,
                                    bool inject_tail_fault = false);

    void mul_bigint_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                           std::vector<uint64_t>& out);

    void enable_dag_cache_buffers();

    void sqr_and_mul_cached(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                            std::vector<uint64_t>& out_aa, std::vector<uint64_t>& out_ab,
                            fib::common::LocalFFTCacheStats* stats = nullptr);

    void mul_pair_const_shift_cached(const uint64_t* a1, uint64_t na1, const uint64_t* a2,
                                     uint64_t na2, const uint64_t* base_b, uint64_t nbase,
                                     uint64_t shift_c, bool second_gets_shift,
                                     std::vector<uint64_t>& out1, std::vector<uint64_t>& out2,
                                     fib::common::LocalFFTCacheStats* stats = nullptr);

    void quintuple_batch_4muls_cached(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                                      const uint64_t* p_lo_f, size_t np_lo_f, const uint64_t* p_hi_f,
                                      size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
                                      std::vector<uint64_t>& out_f_plo,
                                      std::vector<uint64_t>& out_f_phi,
                                      std::vector<uint64_t>& out_l_plo,
                                      std::vector<uint64_t>& out_l_phi,
                                      fib::common::LocalFFTCacheStats* stats = nullptr);

private:
    [[nodiscard]] uint64_t max_two_buffer_words() const noexcept;
    [[nodiscard]] bool acquire_two_buffers(uint64_t nfft, uint64_t*& out_b0,
                                           uint64_t*& out_b1) const noexcept;
    size_t mul_direct(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                      fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                      const std::function<void()>& on_input_consumed, bool inject_tail_fault);
    void mul_karatsuba_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                              std::vector<uint64_t>& out);
    size_t mul_karatsuba_ciib(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                              fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                              const std::function<void()>& on_input_consumed, bool inject_tail_fault);
    void mul_direct_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                           std::vector<uint64_t>& out);
    void d2h_p3_garner_ripple(const uint64_t* d_p3, uint64_t out_words,
                              fib::common::Aligned4KBuffer<uint64_t>& r1,
                              fib::common::Aligned4KBuffer<uint64_t>& r2);
    size_t square_direct(const uint64_t* a, uint64_t l_limbs,
                         fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                         const std::function<void()>& on_input_consumed,
                         bool inject_tail_fault);
    size_t square_karatsuba_ciib(const uint64_t* a, uint64_t l_limbs,
                                 fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                 const std::function<void()>& on_input_consumed,
                                 bool inject_tail_fault);

    void h2d_staged(const uint64_t* host_src, uint64_t words, uint64_t* d_dst,
                    cudaStream_t stream);
    void d2h_to_buffer_staged(const uint64_t* d_src, uint64_t words, uint64_t* host_dst,
                              cudaStream_t stream);

    fib::cuda3p::NttContext ctx_{};
    std::unique_ptr<fib::cuda3p::Bailey4StepExecutor> bailey_;
    std::string spill_dir_;
    fib::cuda3p::VRAMTier tier_ = fib::cuda3p::VRAMTier::Ciii;
    size_t num_threads_ = 1ULL;
    uint64_t vram_free_bytes_ = 0ULL;
    uint64_t vram_budget_bytes_ = 0ULL;
    uint64_t max_buf_words_ = 0ULL;
    uint64_t max_half_words_ = 0ULL;

    uint64_t* d_buf_a_ = nullptr;
    uint64_t* d_buf_b_ = nullptr;
    uint64_t* d_half_ = nullptr;
    uint32_t* d_flag_ = nullptr;
    uint32_t* h_flag_ = nullptr;

    cudaStream_t stream_compute_ = nullptr;
    cudaStream_t stream_dma_ = nullptr;
    cudaEvent_t ev_dma_to_compute_ = nullptr;
    cudaEvent_t ev_compute_to_dma_ = nullptr;

    uint64_t* ring_host_ = nullptr;
    size_t ring_slots_ = kRingSlots;
    size_t slot_words_ = 0ULL;
    cudaEvent_t ring_events_[kRingSlots]{};
    bool initialized_ = false;
    bool last_tail_zero_ok_ = true;
    bool has_tier_override_ = false;
    fib::cuda3p::VRAMTier tier_override_ = fib::cuda3p::VRAMTier::CiiB;
};

[[nodiscard]] int run_cuda_calc_worker(const CudaCalcJob& job, std::istream& in, std::ostream& out,
                                       std::ostream& err);

struct CudaDagListJob {
    std::string plan_path;
    std::string out_path;
    std::string ipc_out_path;
    std::string format = "json";
    int precision = 7;
    size_t threads = 0ULL;
    std::string spill_dir;
};

[[nodiscard]] int run_cuda_dag_list_worker(const CudaDagListJob& job, std::istream& in,
                                           std::ostream& out, std::ostream& err);

[[nodiscard]] std::unique_ptr<fib::common::IDagBackend> make_cuda_dag_backend(Pipeline3Stage& pipe);

} // namespace fib::cuda
