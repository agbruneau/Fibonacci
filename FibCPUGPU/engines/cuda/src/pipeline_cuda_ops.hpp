#pragma once

#include "bailey_4step.cuh"
#include "dag_executor.hpp"
#include "ntt_3p64.cuh"
#include "odirect_spill.hpp"

#include <array>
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
    static constexpr size_t kH2DPinSlots = 2ULL;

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
    void set_reuse_ram_workspace(bool enable) noexcept {
        reuse_ram_workspace_ = enable;
        if (!enable) {
            ws_r2_.reset();
            ws_r2_faulted_ = false;
        }
    }
    void adopt_r2_workspace(fib::common::Aligned4KBuffer<uint64_t>&& buf) noexcept {
        ws_r2_ = std::move(buf);
        ws_r2_faulted_ = (ws_r2_.size() > 0ULL);
    }
    void release_r2_workspace() noexcept {
        ws_r2_.reset();
        ws_r2_faulted_ = false;
    }

    [[nodiscard]] fib::cuda3p::VRAMTier tier() const noexcept { return tier_; }
    [[nodiscard]] size_t num_threads() const noexcept { return num_threads_; }
    [[nodiscard]] uint64_t vram_free_bytes() const noexcept { return vram_free_bytes_; }
    [[nodiscard]] uint64_t vram_budget_bytes() const noexcept { return vram_budget_bytes_; }
    [[nodiscard]] uint64_t operand_cache_words() const noexcept { return cache_words_; }
    [[nodiscard]] size_t ring_bytes() const noexcept { return ring_slots_ * slot_words_ * sizeof(uint64_t); }
    void reset_tail_zero_ok() noexcept { last_tail_zero_ok_ = true; }
    [[nodiscard]] bool last_tail_zero_ok() const noexcept { return last_tail_zero_ok_; }
    void mark_tail_zero_status(bool ok) noexcept { last_tail_zero_ok_ = last_tail_zero_ok_ && ok; }

    // Squares canonical big integer `a[0..l_limbs)` using 3x64b RNS-NTT + 2-pass base-2^64 Garner.
    // Populates `out_buf` (reallocated to >= 2*l_limbs + 8, zeroing guard tail) and returns
    // trimmed canonical limb length. If `next_prefetch` is provided (RAM mode), overlaps
    // full-duplex H2D of `next_prefetch` into `d_in_cache_` with D2H(p3) + 24T Garner.
    [[nodiscard]] size_t square_bigint(const uint64_t* a, uint64_t l_limbs,
                                       fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                       const std::function<void()>& on_input_consumed = nullptr,
                                       bool inject_tail_fault = false,
                                       const uint64_t* next_prefetch = nullptr,
                                       uint64_t next_prefetch_words = 0ULL);

    [[nodiscard]] size_t mul_bigint(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                                    fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                    const std::function<void()>& on_input_consumed = nullptr,
                                    bool inject_tail_fault = false);

    void square_bigint_to_vec(const uint64_t* a, uint64_t na, fib::common::DagVec& out);

    void mul_bigint_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                           fib::common::DagVec& out, uint64_t target_n = 0ULL,
                           uint64_t expected_bitlen = 0ULL, std::string* out_sha256 = nullptr);

    void enable_dag_cache_buffers();

    void sqr_and_mul_cached(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                            fib::common::DagVec& out_aa, fib::common::DagVec& out_ab,
                            fib::common::LocalFFTCacheStats* stats = nullptr);

    void mul_pair_const_shift_cached(const uint64_t* a1, uint64_t na1, const uint64_t* a2,
                                     uint64_t na2, const uint64_t* base_b, uint64_t nbase,
                                     uint64_t shift_c, bool second_gets_shift,
                                     fib::common::DagVec& out1, fib::common::DagVec& out2,
                                     fib::common::LocalFFTCacheStats* stats = nullptr);

    void quintuple_batch_4muls_cached(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                                      const uint64_t* p_lo_f, size_t np_lo_f, const uint64_t* p_hi_f,
                                      size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
                                      fib::common::DagVec& out_f_plo,
                                      fib::common::DagVec& out_f_phi,
                                      fib::common::DagVec& out_l_plo,
                                      fib::common::DagVec& out_l_phi,
                                      fib::common::LocalFFTCacheStats* stats = nullptr);

    [[nodiscard]] bool quintuple_assemble_direct_cuda(
        const uint64_t* f, size_t nf, const uint64_t* l, size_t nl, const uint64_t* p_lo_f,
        size_t np_lo_f, const uint64_t* p_hi_f, size_t np_hi_f, const uint64_t* p_lo_l,
        size_t np_lo_l, size_t m_limbs, int borrow, bool k_even, fib::common::DagVec& out_f,
        fib::common::DagVec& out_l, uint64_t target_n, uint64_t expected_bitlen,
        std::string* out_sha256, fib::common::LocalFFTCacheStats* stats = nullptr);

    [[nodiscard]] bool reduce_pair_mod8_gpu(const uint64_t* a, size_t na, const uint64_t* b,
                                            size_t nb, const std::array<uint64_t, 8>& primes,
                                            std::array<uint64_t, 8>& out_a,
                                            std::array<uint64_t, 8>& out_b);

private:
    struct SubShr2HashCtx {
        uint64_t* target_out = nullptr;
        size_t n_sq_sum = 0ULL;
        uint64_t target_n = 0ULL;
        uint64_t expected_bitlen = 0ULL;
        std::string* out_sha256 = nullptr;
        size_t result_len = 0ULL;
    };

    [[nodiscard]] uint64_t max_two_buffer_words() const noexcept;
    [[nodiscard]] bool acquire_two_buffers(uint64_t nfft, uint64_t*& out_b0,
                                           uint64_t*& out_b1) const noexcept;
    size_t mul_direct(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                      fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                      const std::function<void()>& on_input_consumed, bool inject_tail_fault);
    void mul_karatsuba_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                              fib::common::DagVec& out);
    size_t mul_karatsuba_ciib(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                              fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                              const std::function<void()>& on_input_consumed, bool inject_tail_fault);
    void mul_direct_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                           fib::common::DagVec& out);
    void d2h_p3_garner_ripple_raw(const uint64_t* d_p3, uint64_t out_words, uint64_t* r1_ptr,
                                  uint64_t* r2_ptr, const uint64_t* next_prefetch = nullptr,
                                  uint64_t next_prefetch_words = 0ULL,
                                  bool wait_cache_free_ev = false,
                                  cudaEvent_t ready_ev = nullptr);
    void d2h_p3_garner_sub_shr2_hashed(const uint64_t* d_p3, uint64_t out_words, uint64_t* r1_ptr,
                                       uint64_t* r2_ptr, SubShr2HashCtx& hash_ctx,
                                       cudaEvent_t ready_ev = nullptr);
    void d2h_with_h2d_overlap(const uint64_t* d_src, uint64_t d2h_words, uint64_t* host_dst,
                              const uint64_t* h2d_src, uint64_t h2d_words, uint64_t* d_h2d_dst);
    void d2h_consume_with_h2d_overlap(
        const uint64_t* d_src, uint64_t d2h_words,
        const std::function<void(const uint64_t*, uint64_t, size_t)>& consume_chunk,
        const uint64_t* h2d_src, uint64_t h2d_words, uint64_t* d_h2d_dst);
    void d2h_p3_garner_ripple(const uint64_t* d_p3, uint64_t out_words,
                              fib::common::Aligned4KBuffer<uint64_t>& r1,
                              fib::common::Aligned4KBuffer<uint64_t>& r2,
                              bool release_r2 = true,
                              const uint64_t* next_prefetch = nullptr,
                              uint64_t next_prefetch_words = 0ULL,
                              bool wait_cache_free_ev = false);
    size_t square_direct_raw(
        const uint64_t* a, uint64_t l_limbs, uint64_t* ext_r1,
        const std::function<void()>& on_input_consumed, bool inject_tail_fault,
        const uint64_t* next_prefetch, uint64_t next_prefetch_words,
        const std::function<uint64_t*()>& materialize_r1 = nullptr,
        SubShr2HashCtx* sub_hash_ctx = nullptr, bool touch_r1_during_ntt = false,
        const std::function<void(const uint64_t*&, uint64_t&)>& prepare_next_prefetch = nullptr);
    size_t square_direct(const uint64_t* a, uint64_t l_limbs,
                         fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                         const std::function<void()>& on_input_consumed,
                         bool inject_tail_fault,
                         const uint64_t* next_prefetch,
                         uint64_t next_prefetch_words);
    uint64_t* ensure_ws_r2_words(uint64_t words, fib::common::Aligned4KBuffer<uint64_t>& fallback);
    size_t square_karatsuba_ciib(const uint64_t* a, uint64_t l_limbs,
                                 fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                 const std::function<void()>& on_input_consumed,
                                 bool inject_tail_fault);
    void cancel_prefetch() noexcept;
    void allocate_adaptive_in_cache(uint64_t max_a_limbs);

    void h2d_staged(const uint64_t* host_src, uint64_t words, uint64_t* d_dst,
                    cudaStream_t stream);
    void h2d_staged_on_h2d_stream(const uint64_t* host_src, uint64_t words, uint64_t* d_dst,
                                  bool wait_cache_free);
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
    uint64_t max_a_limbs_ = 0ULL;

    uint64_t* d_buf_a_ = nullptr;
    uint64_t* d_buf_b_ = nullptr;
    uint64_t* d_half_ = nullptr;
    uint64_t* d_in_cache_ = nullptr;
    uint64_t cache_words_ = 0ULL;
    uint32_t* d_flag_ = nullptr;
    uint32_t* h_flag_ = nullptr;

    cudaStream_t stream_compute_ = nullptr;
    cudaStream_t stream_dma_ = nullptr;
    cudaStream_t stream_h2d_ = nullptr;
    cudaEvent_t ev_dma_to_compute_ = nullptr;
    cudaEvent_t ev_compute_to_dma_ = nullptr;
    cudaEvent_t ev_cache_free_ = nullptr;
    cudaEvent_t ev_prefetch_done_ = nullptr;
    cudaEvent_t ev_slot_comp_done_[2]{};
    cudaEvent_t ev_slot_d2h_done_[2]{};

    uint64_t* ring_host_ = nullptr;
    size_t ring_slots_ = kRingSlots;
    size_t slot_words_ = 0ULL;
    cudaEvent_t ring_events_[kRingSlots]{};

    uint64_t* pinned_h2d_ = nullptr;
    size_t h2d_slot_words_ = 0ULL;
    cudaEvent_t h2d_events_[kH2DPinSlots]{};
    const uint64_t* prefetched_host_ptr_ = nullptr;
    uint64_t prefetched_words_ = 0ULL;
    bool prefetch_active_ = false;

    bool reuse_ram_workspace_ = false;
    bool dag_cache_initialized_ = false;
    bool ws_r2_faulted_ = false;
    fib::common::Aligned4KBuffer<uint64_t> ws_r2_;

    bool initialized_ = false;
    bool last_tail_zero_ok_ = true;
    bool has_tier_override_ = false;
    fib::cuda3p::VRAMTier tier_override_ = fib::cuda3p::VRAMTier::CiiB;
};

[[nodiscard]] size_t parallel_sub_limbs_inplace(uint64_t* a, size_t na, const uint64_t* b,
                                                size_t nb, size_t num_threads);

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
