#pragma once

#include <cuda_runtime.h>

#include <cstddef>
#include <cstdint>

namespace fib::cuda3p {

inline constexpr uint64_t kKiB = 1024ULL;
inline constexpr uint64_t kMiB = 1024ULL * kKiB;
inline constexpr uint64_t kGiB = 1024ULL * kMiB;
inline constexpr uint64_t kCudaOverheadBytes = 60ULL * kGiB / 100ULL;

enum class VRAMTier : int {
    C0Direct = 0, // Full-VRAM 3x B_direct + 2x B_op + ovh (40.0/20.5/~95 GiB)
    C0Kara = 1,   // Full-VRAM 5x B_kara + 2x B_op + ovh   (35.0/18.0/~82.5 GiB)
    Ci2Buf = 2,   // 2x B_direct + B_op + ovh             (60.5 GiB @ 250B 3*2^30)
    CiPlus = 3,   // 1x B_direct + B_op + ovh             (15.5 GiB @ 100B)
    CiiB = 4,     // 2x B_kara + B_half + 0.60 GiB (12.62 GiB raw @ 100B, guard 13.0 GiB)
    Ci = 5,       // 1x B_direct + 0.60 GiB          (10.60 GiB raw @ 100B, guard 11.0 GiB; 50.0 GiB @ 500B 3*2^31)
    Ciii = 6,     // Bailey fallback for V_budget < req_Ci_guard(max_n)
};

const char* vram_tier_name(VRAMTier tier) noexcept;
uint64_t limbs_for_fib(uint64_t n) noexcept;
uint64_t next_5smooth(uint64_t target) noexcept;
uint64_t v_budget_bytes(uint64_t vram_free_bytes) noexcept;
uint64_t req_tier_guard_bytes(VRAMTier tier, uint64_t max_n) noexcept;
VRAMTier select_vram_tier(uint64_t vram_free_bytes, uint64_t max_n, uint64_t* out_budget = nullptr,
                          uint64_t* out_req = nullptr) noexcept;

struct NttGeometry {
    uint64_t n = 0ULL;
    uint64_t n1 = 0ULL;
    uint64_t n2 = 0ULL;
    uint64_t r0 = 0ULL;
    uint64_t m_row = 0ULL;
    uint64_t c1 = 0ULL;
    uint64_t c2 = 0ULL;
    uint64_t r1 = 0ULL;
    uint64_t r2 = 0ULL;
    uint32_t k = 0U;
    uint32_t k1 = 0U;
    uint32_t k2 = 0U;
    uint32_t log2_c1 = 0U;
    uint32_t log2_c2 = 0U;
    uint32_t log2_r1 = 0U;
    uint32_t log2_r2 = 0U;
};

NttGeometry compute_ntt_geometry(uint64_t n);

void launch_k_check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                              uint32_t* d_flag, cudaStream_t stream = nullptr);
void launch_k_or_tail_nonzero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                              uint32_t* d_flag, cudaStream_t stream = nullptr);

class NttContext {
public:
    NttContext() = default;
    ~NttContext();

    NttContext(const NttContext&) = delete;
    NttContext& operator=(const NttContext&) = delete;

    void configure(uint64_t n, cudaStream_t stream = nullptr);
    void destroy() noexcept;

    const NttGeometry& geometry() const noexcept { return geom_; }
    size_t twiddle_m_bytes() const noexcept {
        return static_cast<size_t>((geom_.m_row / 2ULL) * sizeof(uint64_t));
    }

    void reduce_and_zero(int prime_idx, const uint64_t* d_src, uint64_t l_limbs, uint64_t* d_buf,
                         cudaStream_t stream = nullptr);
    void reduce_sum_and_zero(int prime_idx, const uint64_t* d_a0, uint64_t l0,
                             const uint64_t* d_a1, uint64_t l1, uint64_t* d_buf,
                             cudaStream_t stream = nullptr);

    void forward(int prime_idx, uint64_t* d_buf, bool skip_contig_1024 = false,
                 cudaStream_t stream = nullptr);
    void square_in_place(int prime_idx, uint64_t* d_buf, cudaStream_t stream = nullptr);
    void mul_pointwise(int prime_idx, uint64_t* d_dst, const uint64_t* d_src,
                       cudaStream_t stream = nullptr);
    void inverse(int prime_idx, uint64_t* d_buf, bool skip_contig_1024 = false,
                 cudaStream_t stream = nullptr);

    void full_square(int prime_idx, const uint64_t* d_in, uint64_t l_limbs, uint64_t* d_buf,
                     cudaStream_t stream = nullptr);
    void full_mul(int prime_idx, const uint64_t* d_a, uint64_t la, const uint64_t* d_b,
                  uint64_t lb, uint64_t* d_buf_a, uint64_t* d_buf_b,
                  cudaStream_t stream = nullptr);

    void col_forward_tile(int prime_idx, uint64_t* d_tile, uint64_t tile_cols,
                          cudaStream_t stream = nullptr);
    void col_inverse_tile(int prime_idx, uint64_t* d_tile, uint64_t tile_cols,
                          cudaStream_t stream = nullptr);
    void row_forward_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                          uint64_t tile_rows, bool skip_contig_1024 = false,
                          cudaStream_t stream = nullptr);
    void row_inverse_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                          uint64_t tile_rows, bool skip_contig_1024 = false,
                          cudaStream_t stream = nullptr);
    void row_square_roundtrip_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                                   uint64_t tile_rows, cudaStream_t stream = nullptr);
    void row_mul_roundtrip_tile(int prime_idx, uint64_t* d_tile_a, uint64_t* d_tile_b,
                                uint64_t row_offset, uint64_t tile_rows,
                                cudaStream_t stream = nullptr);

    [[nodiscard]] uint32_t* sentinel_flag_device() const noexcept { return d_flag_; }
    [[nodiscard]] uint64_t device_twiddle_bytes() const noexcept;

    void launch_check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                                uint32_t* d_flag_dev, cudaStream_t stream = nullptr) const;
    bool check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                         cudaStream_t stream = nullptr);

private:
    void ensure_prime_constants(int prime_idx, cudaStream_t stream);

    NttGeometry geom_{};
    uint64_t* d_tw_m_[3] = {nullptr, nullptr, nullptr};
    uint64_t* d_tw_n1_[3] = {nullptr, nullptr, nullptr};
    uint64_t* d_tw_r2_fwd_[3] = {nullptr, nullptr, nullptr};
    uint64_t* d_tw_r2_inv_[3] = {nullptr, nullptr, nullptr};
    uint64_t* d_tw_r2_inv_scaled_[3] = {nullptr, nullptr, nullptr};
    uint64_t* d_omega_pow_[3] = {nullptr, nullptr, nullptr};
    uint64_t tw_m_cap_elems_ = 0ULL;
    uint32_t* d_flag_ = nullptr;

    uint64_t h_omega_pow_[3][2][4][256]{};
    uint64_t h_omega32_[3][2]{};
    uint64_t h_r5_[3][5]{};
    uint64_t h_r3_[3][2]{};
    uint64_t h_inv_n_domain_[3]{};
    uint64_t h_w4_fwd_[3]{};
    uint64_t h_one_[3]{};

    int active_prime_ = -1;
    uint64_t active_n_ = 0ULL;
};

} // namespace fib::cuda3p
