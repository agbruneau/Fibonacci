#pragma once

#include "ntt_3p64.cuh"
#include "odirect_spill.hpp"

#include <cstddef>
#include <cstdint>
#include <functional>
#include <stdexcept>
#include <string>

namespace fib::cuda3p {

// Structured error thrown by Bailey4StepExecutor:
//   exit_code == 3: sentinel k_check_tail_zero verification failure
//   exit_code == 4: VRAM / RAM / disk / CUDA infrastructure failure
class BaileyAbortError : public std::runtime_error {
public:
    BaileyAbortError(int exit_code, std::string msg)
        : std::runtime_error(std::move(msg)), exit_code_(exit_code) {}

    [[nodiscard]] int exit_code() const noexcept { return exit_code_; }

private:
    int exit_code_;
};

// Geometric and memory footprint summary for a Bailey 4-step NTT transform.
struct BaileyPlanInfo {
    uint64_t nfft = 0ULL;
    uint64_t n1 = 0ULL;
    uint64_t n2 = 0ULL;
    uint64_t c1 = 0ULL;
    uint64_t c2 = 0ULL;
    uint64_t r1 = 0ULL;
    uint64_t r2 = 0ULL;
    uint64_t m_row = 0ULL;
    uint64_t tw_m_bytes = 0ULL;
    uint64_t col_smem_bytes = 0ULL;
    uint64_t tile_buf_bytes = 0ULL;
    uint64_t pinned_bytes_total = 0ULL;
    uint64_t device_tile_bytes_total = 0ULL;
    uint64_t device_twiddle_bytes = 0ULL;
    uint64_t tile_cols = 0ULL;
    uint64_t tile_rows_sq = 0ULL;
    uint64_t tile_rows_mul = 0ULL;
    uint64_t spill_blk_w = 0ULL;
    double crt_headroom_bits = 0.0;
    uint32_t pass2_roundtrips_per_prime = 1U;
};

// Out-of-VRAM tiled 4-step Bailey RNS-NTT executor for tier C(iii).
// Streams column/row tiles <= 1.0 GiB pinned (double-buffered <= 2.20 GiB total VRAM),
// fuses Pass 2 (row-fwd + pointwise + row-inv) into 1 PCIe roundtrip per prime,
// and verifies tail zeroing on GPU via k_check_tail_zero (exit 3 on non-zero tail).
class Bailey4StepExecutor {
public:
    static constexpr uint64_t kMaxSlotBytes = 128ULL * 1024ULL * 1024ULL; // 2 slots = 256 MiB device + 256 MiB pinned
    static constexpr uint64_t kMaxSlotWords = kMaxSlotBytes / sizeof(uint64_t);
    static constexpr uint64_t kMaxCiiiVramBytes = (220ULL * kGiB) / 100ULL; // 2.20 GiB hard ceiling
    static constexpr uint64_t kColMaxSmemBytes = 34ULL * 1024ULL;         // 34.0 KiB smem guard (c1,c2 <= 256)

    Bailey4StepExecutor() = default;
    ~Bailey4StepExecutor();

    Bailey4StepExecutor(const Bailey4StepExecutor&) = delete;
    Bailey4StepExecutor& operator=(const Bailey4StepExecutor&) = delete;

    // Inspects 4-step geometry, shared memory, twiddle size, and CRT headroom without allocating VRAM.
    [[nodiscard]] static BaileyPlanInfo inspect_geometry(uint64_t nfft,
                                                         uint64_t slot_words = kMaxSlotWords);

    // Initializes streams, events, and double-buffered tile pools (<= 256 MiB device + <= 256 MiB pinned).
    void init(uint64_t max_nfft = 0ULL, const std::string& spill_dir = "");
    void destroy() noexcept;

    void set_spill_dir(std::string spill_dir) { spill_dir_ = std::move(spill_dir); }

    [[nodiscard]] bool initialized() const noexcept { return initialized_; }
    [[nodiscard]] uint64_t device_tile_bytes_total() const noexcept { return 2ULL * slot_words_ * sizeof(uint64_t); }
    [[nodiscard]] uint64_t pinned_tile_bytes_total() const noexcept { return 2ULL * slot_words_ * sizeof(uint64_t); }
    [[nodiscard]] uint64_t device_twiddle_bytes() const noexcept { return ctx_.device_twiddle_bytes(); }

    // Squares canonical bigint `a[0..la)` using 3-prime 64-bit RNS-NTT + 192-bit Garner.
    [[nodiscard]] size_t square_bigint(const uint64_t* a, uint64_t la,
                                       fib::common::Aligned4KBuffer<uint64_t>& out,
                                       size_t num_threads,
                                       const std::function<void()>& on_input_consumed = {},
                                       bool inject_tail_fault = false,
                                       uint64_t* out_peak_vram_delta = nullptr,
                                       BaileyPlanInfo* out_info = nullptr);

    // Multiplies canonical bigints `a[0..la)` and `b[0..lb)` using 3-prime 64-bit RNS-NTT + 192-bit Garner.
    [[nodiscard]] size_t mul_bigint(const uint64_t* a, uint64_t la, const uint64_t* b, uint64_t lb,
                                    fib::common::Aligned4KBuffer<uint64_t>& out,
                                    size_t num_threads,
                                    const std::function<void()>& on_input_consumed = {},
                                    bool inject_tail_fault = false,
                                    uint64_t* out_peak_vram_delta = nullptr,
                                    BaileyPlanInfo* out_info = nullptr);

    // Executes a single prime (`prime_idx` in 0..2) tiled 4-step square mod P_j into `out_residue[0..out_words)`.
    // Used by test_bailey_4step for direct per-prime parity & 100B VRAM ceiling checks.
    void run_single_prime_square(int prime_idx, const uint64_t* a, uint64_t la, uint64_t nfft,
                                 uint64_t out_words, uint64_t* out_residue, size_t num_threads,
                                 bool inject_tail_fault = false,
                                 uint64_t* out_peak_vram_delta = nullptr,
                                 BaileyPlanInfo* out_info = nullptr);

private:
    void ensure_configured(uint64_t nfft);
    uint64_t sample_vram_delta(uint64_t baseline_free, uint64_t& peak_delta) const;

    NttContext ctx_{};
    cudaStream_t stream_dma_ = nullptr;
    cudaStream_t stream_compute_ = nullptr;
    cudaEvent_t ev_h2d_[2]{};
    cudaEvent_t ev_comp_[2]{};
    cudaEvent_t ev_d2h_[2]{};
    uint64_t* d_tile_[2] = {nullptr, nullptr};
    uint64_t* h_pin_[2] = {nullptr, nullptr};
    uint32_t* d_tail_flags_ = nullptr; // 4 uint32_t: [slot*2 + kind]
    uint32_t* h_tail_flags_ = nullptr; // 4 pinned uint32_t
    uint64_t slot_words_ = 0ULL;
    uint64_t configured_nfft_ = 0ULL;
    uint64_t baseline_free_vram_ = 0ULL;
    std::string spill_dir_;
    bool initialized_ = false;
};

} // namespace fib::cuda3p
