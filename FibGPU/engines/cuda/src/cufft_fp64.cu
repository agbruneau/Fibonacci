#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/protocol.hpp"

#include <cub/cub.cuh>
#include <cuda_runtime.h>
#include <cufft.h>

#include <algorithm>
#include <cinttypes>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <vector>

namespace fibcuda {

namespace {

constexpr int kBlockSize = 256;

#define CUDA_CHECK_RET(expr, code)                                                                 \
    do {                                                                                           \
        cudaError_t err__ = (expr);                                                                \
        if (err__ != cudaSuccess) {                                                                \
            std::fprintf(stderr, "fib_cuda: CUDA error at %s:%d: %s\n",                            \
                         __FILE__, __LINE__, cudaGetErrorString(err__));                           \
            return (code);                                                                         \
        }                                                                                          \
    } while (0)

#define CUFFT_CHECK_RET(expr, code)                                                                \
    do {                                                                                           \
        cufftResult res__ = (expr);                                                                \
        if (res__ != CUFFT_SUCCESS) {                                                              \
            std::fprintf(stderr, "fib_cuda: cuFFT error at %s:%d: code %d\n",                      \
                         __FILE__, __LINE__, static_cast<int>(res__));                             \
            return (code);                                                                         \
        }                                                                                          \
    } while (0)

__device__ __forceinline__ uint64_t dev_extract_b_bits(const uint64_t* limbs, size_t num_limbs,
                                                       uint64_t word_idx, int b, uint64_t mask) {
    uint64_t bit_pos = word_idx * static_cast<uint64_t>(b);
    size_t limb_idx = static_cast<size_t>(bit_pos / 64ULL);
    unsigned int bit_off = static_cast<unsigned int>(bit_pos % 64ULL);
    if (limb_idx >= num_limbs) {
        return 0ULL;
    }
    uint64_t val = limbs[limb_idx] >> bit_off;
    if (bit_off + static_cast<unsigned int>(b) > 64u && (limb_idx + 1) < num_limbs) {
        val |= (limbs[limb_idx + 1] << (64u - bit_off));
    }
    return val & mask;
}

__global__ void k_extract_carry_flags(const uint64_t* limbs, size_t num_limbs,
                                      uint64_t l_words, int b, uint64_t mask,
                                      uint64_t half, uint8_t* scan_in) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= l_words) {
        return;
    }
    uint64_t x_i = dev_extract_b_bits(limbs, num_limbs, i, b, mask);
    uint8_t flag = (x_i < half) ? 0u : ((x_i == half) ? 1u : 2u);
    scan_in[i] = flag;
}

__global__ void k_apply_signed_split(const uint64_t* limbs, size_t num_limbs,
                                     uint64_t l_words, uint64_t n_fft,
                                     int b, uint64_t mask, int64_t half, int64_t base,
                                     const uint8_t* scan_out, double* fft_real, int* guard_fail) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= n_fft) {
        return;
    }
    if (i < l_words) {
        int64_t x_i = static_cast<int64_t>(dev_extract_b_bits(limbs, num_limbs, i, b, mask));
        int64_t c_in = static_cast<int64_t>((scan_out[i] >> 1) & 1u);
        int64_t w_i = x_i + c_in;
        int64_t d_i = (w_i > half) ? (w_i - base) : w_i;
        fft_real[i] = static_cast<double>(d_i);
        if (i + 1ULL == l_words && w_i > half) {
            atomicExch(guard_fail, 1);
        }
    } else {
        fft_real[i] = 0.0;
    }
}

__global__ void k_pointwise_sqr_norm(cufftDoubleComplex* spec, uint64_t n_freq, double inv_n) {
    uint64_t k = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (k >= n_freq) {
        return;
    }
    cufftDoubleComplex z = spec[k];
    double x = z.x;
    double y = z.y;
    cufftDoubleComplex out;
    out.x = (x * x - y * y) * inv_n;
    out.y = (2.0 * x * y) * inv_n;
    spec[k] = out;
}

__global__ void k_roe_and_round(const double* fft_real, int64_t* out_r, uint64_t n_fft,
                                unsigned long long* d_max_roe_bits,
                                unsigned long long* d_max_abs_bits,
                                int* d_nonfinite) {
    __shared__ double s_err[kBlockSize];
    __shared__ double s_abs[kBlockSize];

    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    double local_err = 0.0;
    double local_abs = 0.0;

    if (i < n_fft) {
        double val = fft_real[i];
        if (!isfinite(val)) {
            atomicExch(d_nonfinite, 1);
        } else {
            double av = fabs(val);
            long long rounded = llrint(val);
            double err = fabs(val - static_cast<double>(rounded));
            out_r[i] = static_cast<int64_t>(rounded);
            local_err = err;
            local_abs = av;
        }
    }

    s_err[threadIdx.x] = local_err;
    s_abs[threadIdx.x] = local_abs;
    __syncthreads();

    for (unsigned int stride = kBlockSize / 2u; stride > 0u; stride >>= 1u) {
        if (threadIdx.x < stride) {
            s_err[threadIdx.x] = fmax(s_err[threadIdx.x], s_err[threadIdx.x + stride]);
            s_abs[threadIdx.x] = fmax(s_abs[threadIdx.x], s_abs[threadIdx.x + stride]);
        }
        __syncthreads();
    }

    if (threadIdx.x == 0) {
        unsigned long long err_bits = static_cast<unsigned long long>(__double_as_longlong(s_err[0]));
        unsigned long long abs_bits = static_cast<unsigned long long>(__double_as_longlong(s_abs[0]));
        atomicMax(d_max_roe_bits, err_bits);
        atomicMax(d_max_abs_bits, abs_bits);
    }
}

__device__ __forceinline__ int64_t compute_s_at(const int64_t* r, uint64_t n_fft,
                                                uint64_t idx, int b, int64_t mask) {
    int64_t s = 0;
    for (int k = 0; k < 6; ++k) {
        if (idx >= static_cast<uint64_t>(k)) {
            uint64_t src = idx - static_cast<uint64_t>(k);
            if (src < n_fft) {
                int64_t rv = r[src];
                int64_t rk = (k < 5)
                    ? (floor_rshift64(rv, static_cast<unsigned int>(k * b)) & mask)
                    : floor_rshift64(rv, static_cast<unsigned int>(5 * b));
                s += rk;
            }
        }
    }
    return s;
}

__global__ void k_signed_carry_local_sum(const int64_t* r, uint64_t n_fft, uint64_t n_ext,
                                         int b, int64_t mask, int64_t* d_e, uint8_t* d_scan_in) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= n_ext) {
        return;
    }
    int64_t s_i = compute_s_at(r, n_fft, i, b, mask);
    int64_t lo_i = s_i & mask;
    int64_t hi_prev = (i > 0ULL) ? floor_rshift64(compute_s_at(r, n_fft, i - 1ULL, b, mask), static_cast<unsigned int>(b)) : 0LL;
    int64_t e_i = lo_i + hi_prev;
    d_e[i] = e_i;
    d_scan_in[i] = encode_signed_carry_op(e_i, b);
}

__global__ void k_signed_carry_apply(int64_t* d_e, const uint8_t* d_scan_in, const uint8_t* d_scan_out,
                                     uint64_t n_fft, uint64_t n_ext, int64_t mask, int* d_guard_fail) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= n_ext) {
        return;
    }
    int64_t e_i = d_e[i];
    int c_in = static_cast<int>((d_scan_out[i] >> 2) & 3u) - 1;
    uint64_t out_i = static_cast<uint64_t>(e_i + static_cast<int64_t>(c_in)) & static_cast<uint64_t>(mask);
    reinterpret_cast<uint64_t*>(d_e)[i] = out_i;

    if (i >= n_fft && out_i != 0ULL) {
        atomicExch(d_guard_fail, 1);
    }
    if (i + 1ULL == n_ext) {
        uint8_t total = SignedCarryOp{}(d_scan_out[n_ext - 1ULL], d_scan_in[n_ext - 1ULL]);
        int final_carry = static_cast<int>((total >> 2) & 3u) - 1;
        if (final_carry != 0) {
            atomicExch(d_guard_fail, 1);
        }
    }
}

__global__ void k_pack_b_to_u64(const uint64_t* words, uint64_t n_words, int b,
                                uint64_t* out_limbs, uint64_t n_limbs) {
    uint64_t j = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (j >= n_limbs) {
        return;
    }
    uint64_t bit_lo = j * 64ULL;
    uint64_t bit_hi = bit_lo + 63ULL;
    uint64_t w_start = bit_lo / static_cast<uint64_t>(b);
    uint64_t w_end = bit_hi / static_cast<uint64_t>(b);
    if (w_end >= n_words) {
        w_end = n_words - 1ULL;
    }
    uint64_t acc = 0ULL;
    for (uint64_t w = w_start; w <= w_end; ++w) {
        uint64_t w_bit = w * static_cast<uint64_t>(b);
        if (w_bit >= bit_lo) {
            unsigned int sh = static_cast<unsigned int>(w_bit - bit_lo);
            if (sh < 64u) {
                acc |= (words[w] << sh);
            }
        } else {
            unsigned int sh = static_cast<unsigned int>(bit_lo - w_bit);
            if (sh < 64u) {
                acc |= (words[w] >> sh);
            }
        }
    }
    out_limbs[j] = acc;
}

__global__ void k_find_max_nonzero_idx(const uint64_t* limbs, uint64_t len, unsigned long long* d_max_len) {
    __shared__ unsigned long long s_max[kBlockSize];
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    unsigned long long local_v = (i < len && limbs[i] != 0ULL) ? static_cast<unsigned long long>(i + 1ULL) : 0ULL;
    s_max[threadIdx.x] = local_v;
    __syncthreads();
    for (unsigned int stride = kBlockSize / 2u; stride > 0u; stride >>= 1u) {
        if (threadIdx.x < stride) {
            if (s_max[threadIdx.x + stride] > s_max[threadIdx.x]) {
                s_max[threadIdx.x] = s_max[threadIdx.x + stride];
            }
        }
        __syncthreads();
    }
    if (threadIdx.x == 0 && s_max[0] > 0ULL) {
        atomicMax(d_max_len, s_max[0]);
    }
}

__global__ void k_add_prep(const uint64_t* a, uint64_t an,
                           const uint64_t* b, uint64_t bn,
                           uint64_t* out, uint8_t* scan_in, uint64_t m_len) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= m_len) {
        return;
    }
    uint64_t ai = (i < an) ? a[i] : 0ULL;
    uint64_t bi = (i < bn) ? b[i] : 0ULL;
    uint64_t sum = ai + bi;
    out[i] = sum;
    uint8_t g = (sum < ai) ? 1u : 0u;
    uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
    scan_in[i] = static_cast<uint8_t>((g << 1) | p);
}

__global__ void k_takahashi_odd_prep(const uint64_t* sa, uint64_t san,
                                     const uint64_t* sc, uint64_t scn,
                                     int s_even,
                                     uint64_t* out, uint8_t* scan_in, uint64_t m_len) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= m_len) {
        return;
    }
    uint64_t sa_cur = (i < san) ? sa[i] : 0ULL;
    uint64_t sa_prev = (i > 0ULL && (i - 1ULL) < san) ? sa[i - 1ULL] : 0ULL;
    uint64_t ai = (sa_cur << 2) | (sa_prev >> 62);
    uint64_t sc_cur = (i < scn) ? sc[i] : 0ULL;
    uint64_t bi = ~sc_cur;
    if (i == 0ULL) {
        if (s_even) {
            ai |= 2ULL;
        } else {
            bi -= 1ULL;
        }
    }
    uint64_t sum = ai + bi;
    out[i] = sum;
    uint8_t g = (sum < ai) ? 1u : 0u;
    uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
    scan_in[i] = static_cast<uint8_t>((g << 1) | p);
}

__global__ void k_sub_prep(const uint64_t* a, uint64_t an,
                           const uint64_t* b, uint64_t bn,
                           uint64_t* out, uint8_t* scan_in, uint64_t m_len) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= m_len) {
        return;
    }
    uint64_t ai = (i < an) ? a[i] : 0ULL;
    uint64_t bi = ~((i < bn) ? b[i] : 0ULL);
    uint64_t sum = ai + bi;
    out[i] = sum;
    uint8_t g = (sum < ai) ? 1u : 0u;
    uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
    scan_in[i] = static_cast<uint8_t>((g << 1) | p);
}

__global__ void k_carry_apply_u64(uint64_t* out, const uint8_t* scan_in, const uint8_t* scan_out,
                                  uint64_t m_len, int expect_cout, int* guard_fail) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= m_len) {
        return;
    }
    uint64_t c_in = static_cast<uint64_t>((scan_out[i] >> 1) & 1u);
    out[i] += c_in;
    if (expect_cout >= 0 && i + 1ULL == m_len) {
        uint8_t total = CarryOp{}(scan_out[m_len - 1ULL], scan_in[m_len - 1ULL]);
        int c_out = static_cast<int>((total >> 1) & 1u);
        if (c_out != expect_cout) {
            atomicExch(guard_fail, 1);
        }
    }
}

__device__ __forceinline__ uint64_t dev_mulmod_pint(uint64_t a, uint64_t b) {
    constexpr uint64_t P = INTERNAL_CHECK_PRIME; // 2^61 - 1
    __extension__ unsigned __int128 prod = static_cast<unsigned __int128>(a) * static_cast<unsigned __int128>(b);
    uint64_t lo = static_cast<uint64_t>(prod) & P;
    uint64_t hi = static_cast<uint64_t>(prod >> 61);
    uint64_t sum = lo + hi;
    sum = (sum & P) + (sum >> 61);
    if (sum >= P) {
        sum -= P;
    }
    return sum;
}

__global__ void k_reduce_mod_pint_blocks(const uint64_t* limbs, uint64_t num_limbs,
                                         uint64_t* block_mods) {
    uint64_t bid = blockIdx.x;
    uint64_t start = bid * kBlockSize;
    if (start >= num_limbs) {
        return;
    }
    uint64_t end = start + kBlockSize;
    if (end > num_limbs) {
        end = num_limbs;
    }
    if (threadIdx.x == 0) {
        constexpr uint64_t P = INTERNAL_CHECK_PRIME;
        uint64_t acc = 0ULL;
        for (uint64_t idx = end; idx > start; --idx) {
            uint64_t term = limbs[idx - 1ULL] % P;
            acc = dev_mulmod_pint(acc, 8ULL) + term;
            if (acc >= P) {
                acc -= P;
            }
        }
        block_mods[bid] = acc;
    }
}

uint64_t grid_for(uint64_t n) {
    return (n + kBlockSize - 1ULL) / kBlockSize;
}

struct CufftWorkspace {
    cufftHandle plan_fwd = 0;
    cufftHandle plan_inv = 0;
    bool has_plans = false;
    uint64_t planned_n_fft = 0ULL;
    size_t work_size_fwd = 0;
    size_t work_size_inv = 0;
    size_t cub_temp_bytes = 0;

    double* d_fft_real = nullptr;
    cufftDoubleComplex* d_fft_spec = nullptr;
    void* d_work = nullptr;
    int64_t* d_e = nullptr;
    uint8_t* d_scan_in = nullptr;
    uint8_t* d_scan_out = nullptr;
    void* d_cub_temp = nullptr;

    unsigned long long* d_u64_scalar = nullptr;
    unsigned long long* d_abs_scalar = nullptr;
    int* d_int_scalar = nullptr;

    uint64_t initial_free_bytes = 0ULL;
    uint64_t total_bytes = 0ULL;
    uint64_t s_final_bytes = 0ULL;

    ~CufftWorkspace() {
        release_fft_and_carry();
        if (d_u64_scalar != nullptr) {
            cudaFree(d_u64_scalar);
        }
        if (d_abs_scalar != nullptr) {
            cudaFree(d_abs_scalar);
        }
        if (d_int_scalar != nullptr) {
            cudaFree(d_int_scalar);
        }
    }

    void release_plans() {
        if (has_plans) {
            cufftDestroy(plan_fwd);
            cufftDestroy(plan_inv);
            plan_fwd = 0;
            plan_inv = 0;
            has_plans = false;
            planned_n_fft = 0ULL;
        }
    }

    void release_fft_and_carry() {
        release_plans();
        if (d_fft_real != nullptr) { cudaFree(d_fft_real); d_fft_real = nullptr; }
        if (d_fft_spec != nullptr) { cudaFree(d_fft_spec); d_fft_spec = nullptr; }
        if (d_work != nullptr) { cudaFree(d_work); d_work = nullptr; }
        if (d_e != nullptr) { cudaFree(d_e); d_e = nullptr; }
        if (d_scan_in != nullptr) { cudaFree(d_scan_in); d_scan_in = nullptr; }
        if (d_scan_out != nullptr) { cudaFree(d_scan_out); d_scan_out = nullptr; }
        if (d_cub_temp != nullptr) { cudaFree(d_cub_temp); d_cub_temp = nullptr; }
        work_size_fwd = 0;
        work_size_inv = 0;
        cub_temp_bytes = 0;
    }

    int init_scalars() {
        size_t fb = 0, tb = 0;
        CUDA_CHECK_RET(cudaMemGetInfo(&fb, &tb), 4);
        initial_free_bytes = static_cast<uint64_t>(fb);
        total_bytes = static_cast<uint64_t>(tb);
        CUDA_CHECK_RET(cudaMalloc(&d_u64_scalar, sizeof(unsigned long long)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_abs_scalar, sizeof(unsigned long long)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_int_scalar, sizeof(int)), 4);
        return 0;
    }

    int ensure_plan_and_buffers(uint64_t n_fft, uint64_t current_operand_bytes) {
        if (has_plans && planned_n_fft == n_fft) {
            return 0;
        }

        // Release previous plans and buffers first when N_fft changes (PRD 3.3).
        release_fft_and_carry();

        CUFFT_CHECK_RET(cufftCreate(&plan_fwd), 4);
        CUFFT_CHECK_RET(cufftCreate(&plan_inv), 4);
        has_plans = true;
        CUFFT_CHECK_RET(cufftSetAutoAllocation(plan_fwd, 0), 4);
        CUFFT_CHECK_RET(cufftSetAutoAllocation(plan_inv, 0), 4);

        long long int n_arr[1] = { static_cast<long long int>(n_fft) };
        size_t ws_fwd = 0;
        size_t ws_inv = 0;
        CUFFT_CHECK_RET(cufftGetSizeMany64(plan_fwd, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0,
                                           CUFFT_D2Z, 1, &ws_fwd), 4);
        CUFFT_CHECK_RET(cufftGetSizeMany64(plan_inv, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0,
                                           CUFFT_Z2D, 1, &ws_inv), 4);

        uint64_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;
        size_t temp_signed = 0;
        size_t temp_carry = 0;
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            nullptr, temp_signed, static_cast<const uint8_t*>(nullptr),
            static_cast<uint8_t*>(nullptr), SignedCarryOp{}, INIT_SIGNED, n_ext), 4);
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            nullptr, temp_carry, static_cast<const uint8_t*>(nullptr),
            static_cast<uint8_t*>(nullptr), CarryOp{}, INIT_CARRY, n_ext), 4);
        size_t req_cub_temp = std::max(temp_signed, temp_carry);
        if (req_cub_temp == 0) {
            req_cub_temp = 256;
        }

        uint64_t s_budget = std::max(s_final_bytes, current_operand_bytes);
        uint64_t v_alloc = cufft_vram_alloc_bytes(n_fft, s_budget, ws_fwd, ws_inv, req_cub_temp);

        size_t now_free = 0, now_total = 0;
        CUDA_CHECK_RET(cudaMemGetInfo(&now_free, &now_total), 4);

        if (!cufft_vram_fits(v_alloc, initial_free_bytes)) {
            std::fprintf(stderr,
                         "fib_cuda: VRAM pre-allocation guard exceeded (N_fft=%" PRIu64
                         ", requested_bytes=%" PRIu64 ", free_bytes=%" PRIu64
                         ", total_bytes=%" PRIu64 ")\n",
                         n_fft, v_alloc, initial_free_bytes, total_bytes);
            release_plans();
            return 4;
        }
        uint64_t non_operand_bytes = v_alloc - align256_u64((3ULL * s_budget + 1ULL) / 2ULL);
        if (non_operand_bytes + VRAM_GUARD_BYTES > static_cast<uint64_t>(now_free)) {
            std::fprintf(stderr,
                         "fib_cuda: VRAM live free_bytes insufficient (needed=%" PRIu64
                         ", now_free=%zu, guard=%" PRIu64 ")\n",
                         non_operand_bytes, now_free, VRAM_GUARD_BYTES);
            release_plans();
            return 4;
        }

        size_t fft_bytes = static_cast<size_t>(8ULL * n_fft + 16ULL);
        size_t max_ws = std::max(ws_fwd, ws_inv);
        if (max_ws == 0) {
            max_ws = 256;
        }

        CUDA_CHECK_RET(cudaMalloc(&d_fft_real, fft_bytes), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_fft_spec, fft_bytes), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_work, max_ws), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_e, static_cast<size_t>(n_ext) * sizeof(int64_t)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_scan_in, static_cast<size_t>(n_ext)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_scan_out, static_cast<size_t>(n_ext)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_cub_temp, req_cub_temp), 4);

        CUFFT_CHECK_RET(cufftMakePlanMany64(plan_fwd, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0,
                                            CUFFT_D2Z, 1, &ws_fwd), 4);
        CUFFT_CHECK_RET(cufftMakePlanMany64(plan_inv, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0,
                                            CUFFT_Z2D, 1, &ws_inv), 4);
        CUFFT_CHECK_RET(cufftSetWorkArea(plan_fwd, d_work), 4);
        CUFFT_CHECK_RET(cufftSetWorkArea(plan_inv, d_work), 4);

        planned_n_fft = n_fft;
        work_size_fwd = ws_fwd;
        work_size_inv = ws_inv;
        cub_temp_bytes = req_cub_temp;
        return 0;
    }

    int find_norm_len(const uint64_t* d_limbs, uint64_t max_len, uint64_t& out_len) {
        if (max_len == 0ULL) {
            out_len = 0ULL;
            return 0;
        }
        CUDA_CHECK_RET(cudaMemset(d_u64_scalar, 0, sizeof(unsigned long long)), 4);
        k_find_max_nonzero_idx<<<grid_for(max_len), kBlockSize>>>(d_limbs, max_len, d_u64_scalar);
        CUDA_CHECK_RET(cudaGetLastError(), 4);
        unsigned long long h_len = 0ULL;
        CUDA_CHECK_RET(cudaMemcpy(&h_len, d_u64_scalar, sizeof(unsigned long long), cudaMemcpyDeviceToHost), 4);
        out_len = static_cast<uint64_t>(h_len);
        return 0;
    }

    int reduce_mod_pint(const uint64_t* d_limbs, uint64_t num_limbs, uint64_t& out_mod) {
        if (num_limbs == 0ULL) {
            out_mod = 0ULL;
            return 0;
        }
        uint64_t num_blocks = grid_for(num_limbs);
        // Use d_fft_spec (dead after square_to_words) rather than d_e, which holds squared words
        // needed by k_pack_b_to_u64 right after reduce_mod_pint on the final Takahashi iteration.
        uint64_t* d_block_mods = reinterpret_cast<uint64_t*>(d_fft_spec);
        k_reduce_mod_pint_blocks<<<num_blocks, kBlockSize>>>(d_limbs, num_limbs, d_block_mods);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        std::vector<uint64_t> h_mods(static_cast<size_t>(num_blocks));
        CUDA_CHECK_RET(cudaMemcpy(h_mods.data(), d_block_mods,
                                  static_cast<size_t>(num_blocks) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost), 4);

        uint64_t r_block = powmod_u64(8ULL, static_cast<uint64_t>(kBlockSize), INTERNAL_CHECK_PRIME);
        uint64_t acc = 0ULL;
        for (size_t b = static_cast<size_t>(num_blocks); b > 0; --b) {
            uint64_t factor = (b == static_cast<size_t>(num_blocks))
                ? powmod_u64(8ULL, num_limbs - (b - 1ULL) * kBlockSize, INTERNAL_CHECK_PRIME)
                : r_block;
            acc = (mulmod_u64(acc, factor, INTERNAL_CHECK_PRIME) + h_mods[b - 1]) % INTERNAL_CHECK_PRIME;
        }
        out_mod = acc;
        return 0;
    }

    // Squares d_in[0..in_len-1] leaving out_len canonical limbs in d_e (packed) and updating max_roe.
    int square_to_words(const uint64_t* d_in, uint64_t in_len, uint64_t in_bitlen,
                        uint64_t current_operand_bytes, int& out_b, uint64_t& out_n_fft,
                        double& out_step_roe) {
        if (in_len == 0ULL || in_bitlen == 0ULL) {
            out_n_fft = 0ULL;
            out_step_roe = 0.0;
            return 0;
        }

        uint64_t l_init = cufft_num_words(in_bitlen, 15);
        uint64_t n_fft_init = cufft_next_fft_len(l_init);
        int b = cufft_nominal_bits_per_word(n_fft_init);

        for (int retry = 0; ; ++retry) {
            uint64_t l_words = cufft_num_words(in_bitlen, b);
            uint64_t n_fft = cufft_next_fft_len(l_words);
            uint64_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;
            b = std::min(b, cufft_nominal_bits_per_word(n_fft));
            l_words = cufft_num_words(in_bitlen, b);
            n_fft = cufft_next_fft_len(l_words);
            n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;

            int plan_rc = ensure_plan_and_buffers(n_fft, current_operand_bytes);
            if (plan_rc != 0) {
                return plan_rc;
            }

            uint64_t mask = (1ULL << b) - 1ULL;
            uint64_t half_u = 1ULL << (b - 1);
            int64_t base_i = 1LL << b;

            k_extract_carry_flags<<<grid_for(l_words), kBlockSize>>>(
                d_in, in_len, l_words, b, mask, half_u, d_scan_in);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            size_t scan_bytes = cub_temp_bytes;
            CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
                d_cub_temp, scan_bytes, d_scan_in, d_scan_out, CarryOp{}, INIT_CARRY, l_words), 4);

            CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);
            k_apply_signed_split<<<grid_for(n_fft), kBlockSize>>>(
                d_in, in_len, l_words, n_fft, b, mask, static_cast<int64_t>(half_u), base_i,
                d_scan_out, d_fft_real, d_int_scalar);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            int split_fail = 0;
            CUDA_CHECK_RET(cudaMemcpy(&split_fail, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);
            if (split_fail != 0) {
                std::fprintf(stderr, "fib_cuda: balanced signed split guard failed (c_L != 0)\n");
                return 3;
            }

            CUFFT_CHECK_RET(cufftExecD2Z(plan_fwd, d_fft_real, d_fft_spec), 4);

            uint64_t n_freq = n_fft / 2ULL + 1ULL;
            k_pointwise_sqr_norm<<<grid_for(n_freq), kBlockSize>>>(
                d_fft_spec, n_freq, 1.0 / static_cast<double>(n_fft));
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            CUFFT_CHECK_RET(cufftExecZ2D(plan_inv, d_fft_spec, d_fft_real), 4);

            CUDA_CHECK_RET(cudaMemset(d_u64_scalar, 0, sizeof(unsigned long long)), 4);
            CUDA_CHECK_RET(cudaMemset(d_abs_scalar, 0, sizeof(unsigned long long)), 4);
            CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);

            int64_t* d_r = reinterpret_cast<int64_t*>(d_fft_spec);
            k_roe_and_round<<<grid_for(n_fft), kBlockSize>>>(
                d_fft_real, d_r, n_fft, d_u64_scalar, d_abs_scalar, d_int_scalar);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            unsigned long long roe_bits = 0ULL;
            unsigned long long abs_bits = 0ULL;
            int nonfinite_flag = 0;
            CUDA_CHECK_RET(cudaMemcpy(&roe_bits, d_u64_scalar, sizeof(unsigned long long), cudaMemcpyDeviceToHost), 4);
            CUDA_CHECK_RET(cudaMemcpy(&abs_bits, d_abs_scalar, sizeof(unsigned long long), cudaMemcpyDeviceToHost), 4);
            CUDA_CHECK_RET(cudaMemcpy(&nonfinite_flag, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);

            double max_roe = 0.0;
            double max_abs = 0.0;
            std::memcpy(&max_roe, &roe_bits, sizeof(double));
            std::memcpy(&max_abs, &abs_bits, sizeof(double));
            if (nonfinite_flag != 0) {
                max_roe = NAN;
                max_abs = NAN;
            }

            RoeAction action = evaluate_roe_guard(max_roe, max_abs, b, retry);
            if (action == RoeAction::AbortExit3) {
                std::fprintf(stderr,
                             "fib_cuda: maxROE guard aborted (max_roe=%g, max_abs=%g, b=%d, retries=%d)\n",
                             max_roe, max_abs, b, retry);
                return 3;
            }
            if (action == RoeAction::RetryLowerB) {
                std::fprintf(stderr,
                             "fib_cuda: retrying squaring with b=%d after max_roe=%g max_abs=%g\n",
                             b - 1, max_roe, max_abs);
                b -= 1;
                continue;
            }

            k_signed_carry_local_sum<<<grid_for(n_ext), kBlockSize>>>(
                d_r, n_fft, n_ext, b, static_cast<int64_t>(mask), d_e, d_scan_in);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            scan_bytes = cub_temp_bytes;
            CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
                d_cub_temp, scan_bytes, d_scan_in, d_scan_out, SignedCarryOp{}, INIT_SIGNED, n_ext), 4);

            CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);
            k_signed_carry_apply<<<grid_for(n_ext), kBlockSize>>>(
                d_e, d_scan_in, d_scan_out, n_fft, n_ext, static_cast<int64_t>(mask), d_int_scalar);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            int carry_fail = 0;
            CUDA_CHECK_RET(cudaMemcpy(&carry_fail, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);
            if (carry_fail != 0) {
                std::fprintf(stderr, "fib_cuda: SignedCarryOp guard words or final carry non-zero\n");
                return 3;
            }

            out_b = b;
            out_n_fft = n_fft;
            out_step_roe = max_roe;
            return 0;
        }
    }

    int run_u64_add(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, uint64_t m_len, bool init_carry, int expect_cout) {
        k_add_prep<<<grid_for(m_len), kBlockSize>>>(a, an, b, bn, out, d_scan_in, m_len);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        size_t scan_bytes = cub_temp_bytes;
        uint8_t init_op = init_carry ? 0x02u : INIT_CARRY;
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_scan_in, d_scan_out, CarryOp{}, init_op, m_len), 4);

        CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);
        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, expect_cout, d_int_scalar);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        int fail = 0;
        CUDA_CHECK_RET(cudaMemcpy(&fail, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);
        if (fail != 0) {
            std::fprintf(stderr, "fib_cuda: u64 carry assertion failed\n");
            return 3;
        }
        return 0;
    }

    int run_takahashi_odd(const uint64_t* sa, uint64_t san, const uint64_t* sc, uint64_t scn,
                          int s_even, uint64_t* out, uint64_t m_len) {
        k_takahashi_odd_prep<<<grid_for(m_len), kBlockSize>>>(
            sa, san, sc, scn, s_even, out, d_scan_in, m_len);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        size_t scan_bytes = cub_temp_bytes;
        uint8_t init_op = s_even ? 0x02u : INIT_CARRY;
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_scan_in, d_scan_out, CarryOp{}, init_op, m_len), 4);

        CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);
        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, 1, d_int_scalar);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        int fail = 0;
        CUDA_CHECK_RET(cudaMemcpy(&fail, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);
        if (fail != 0) {
            std::fprintf(stderr, "fib_cuda: Takahashi odd linear combination carry != 1\n");
            return 3;
        }
        return 0;
    }

    int run_u64_sub(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, uint64_t m_len) {
        k_sub_prep<<<grid_for(m_len), kBlockSize>>>(a, an, b, bn, out, d_scan_in, m_len);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        size_t scan_bytes = cub_temp_bytes;
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_scan_in, d_scan_out, CarryOp{}, 0x02u, m_len), 4);

        CUDA_CHECK_RET(cudaMemset(d_int_scalar, 0, sizeof(int)), 4);
        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, 1, d_int_scalar);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        int fail = 0;
        CUDA_CHECK_RET(cudaMemcpy(&fail, d_int_scalar, sizeof(int), cudaMemcpyDeviceToHost), 4);
        if (fail != 0) {
            std::fprintf(stderr, "fib_cuda: Takahashi subtraction carry != 1\n");
            return 3;
        }
        return 0;
    }
};

} // namespace

int check_cufft_device_preflight(bool allow_slow_fp64) {
    int dev_count = 0;
    cudaError_t err = cudaGetDeviceCount(&dev_count);
    if (err != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr,
                     "fib_cuda: no CUDA GPU device available (%s)\n",
                     (err != cudaSuccess) ? cudaGetErrorString(err) : "device count = 0");
        return 4;
    }
    int dev = 0;
    if (cudaGetDevice(&dev) != cudaSuccess) {
        dev = 0;
    }
    cudaDeviceProp prop{};
    if (cudaGetDeviceProperties(&prop, dev) != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: failed to query CUDA device properties\n");
        return 4;
    }
    int perf_ratio = 0;
    if (cudaDeviceGetAttribute(&perf_ratio, cudaDevAttrSingleToDoublePrecisionPerfRatio, dev) != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: failed to query cudaDevAttrSingleToDoublePrecisionPerfRatio\n");
        return 4;
    }
    if (!evaluate_fp64_perf_guard(perf_ratio, allow_slow_fp64)) {
        std::fprintf(stderr,
                     "fib_cuda: GPU '%s' has slow FP64 ratio (FP32/FP64=%d > 8); "
                     "use --engine cuda-ntt or pass --allow-slow-fp64\n",
                     prop.name, perf_ratio);
        return 4;
    }
    return 0;
}

int cufft_run_gpu_takahashi(uint64_t n,
                            int start_bit,
                            int s_init,
                            const std::vector<uint64_t>& a_init,
                            const std::vector<uint64_t>& c_init,
                            CufftComputeResult& out_res) {
    CufftWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t est_final_bits = estimate_fib_bitlen(n);
    uint64_t est_final_limbs = (est_final_bits == 0ULL) ? 0ULL : ((est_final_bits - 1ULL) / 64ULL + 1ULL);
    ws.s_final_bytes = est_final_limbs * 8ULL;

    // Upfront VRAM budget check for worst-case final N_fft before operand allocations.
    uint64_t final_half_bits = (est_final_bits / 2ULL) + 64ULL;
    uint64_t l_worst = cufft_num_words(final_half_bits, 15);
    uint64_t n_fft_worst = cufft_next_fft_len(l_worst);
    int b_worst = cufft_nominal_bits_per_word(n_fft_worst);
    l_worst = cufft_num_words(final_half_bits, b_worst);
    n_fft_worst = cufft_next_fft_len(l_worst);
    if (ws.ensure_plan_and_buffers(n_fft_worst, 0ULL) != 0) {
        return 4;
    }
    ws.release_fft_and_carry();

    uint64_t* d_a = nullptr;
    uint64_t* d_c = nullptr;
    uint64_t an = static_cast<uint64_t>(a_init.size());
    uint64_t cn = static_cast<uint64_t>(c_init.size());

    auto cleanup_ac = [&]() {
        if (d_a != nullptr) { cudaFree(d_a); d_a = nullptr; }
        if (d_c != nullptr) { cudaFree(d_c); d_c = nullptr; }
    };

    if (an > 0ULL) {
        if (cudaMalloc(&d_a, static_cast<size_t>(an) * sizeof(uint64_t)) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
        if (cudaMemcpy(d_a, a_init.data(), static_cast<size_t>(an) * sizeof(uint64_t),
                       cudaMemcpyHostToDevice) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
    }
    if (cn > 0ULL) {
        if (cudaMalloc(&d_c, static_cast<size_t>(cn) * sizeof(uint64_t)) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
        if (cudaMemcpy(d_c, c_init.data(), static_cast<size_t>(cn) * sizeof(uint64_t),
                       cudaMemcpyHostToDevice) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
    }

    int s = s_init;
    double max_roe_global = 0.0;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;

    for (int i = start_bit; i >= 0; --i) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        bool is_last = (i == 0);

        uint64_t a_top = 0ULL;
        if (an > 0ULL) {
            if (cudaMemcpy(&a_top, d_a + (an - 1ULL), sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
                cleanup_ac();
                return 4;
            }
        }
        uint64_t a_bitlen = (an == 0ULL) ? 0ULL : ((an - 1ULL) * 64ULL + u64_bitlen(a_top));

        int b_a = 15;
        uint64_t n_fft_a = 0ULL;
        double roe_a = 0.0;
        uint64_t op_bytes_a = (an + cn) * sizeof(uint64_t);
        int rc = ws.square_to_words(d_a, an, a_bitlen, op_bytes_a, b_a, n_fft_a, roe_a);
        if (rc != 0) {
            cleanup_ac();
            return rc;
        }
        max_roe_global = std::max(max_roe_global, roe_a);

        if (is_last) {
            if (ws.reduce_mod_pint(d_a, an, last_a_mod) != 0) {
                cleanup_ac();
                return 4;
            }
            last_s_in = s;
        }

        // Free a before allocating S_a to hold operand pool <= 1.5 * S.
        if (d_a != nullptr) {
            cudaFree(d_a);
            d_a = nullptr;
        }

        uint64_t san_cap = (n_fft_a > 0ULL) ? ((n_fft_a * static_cast<uint64_t>(b_a) + 63ULL) / 64ULL) : 0ULL;
        uint64_t* d_sa = nullptr;
        uint64_t san = 0ULL;
        if (san_cap > 0ULL) {
            if (cudaMalloc(&d_sa, static_cast<size_t>(san_cap) * sizeof(uint64_t)) != cudaSuccess) {
                cleanup_ac();
                return 4;
            }
            k_pack_b_to_u64<<<grid_for(san_cap), kBlockSize>>>(
                reinterpret_cast<const uint64_t*>(ws.d_e), n_fft_a, b_a, d_sa, san_cap);
            if (cudaGetLastError() != cudaSuccess || ws.find_norm_len(d_sa, san_cap, san) != 0) {
                cudaFree(d_sa);
                cleanup_ac();
                return 4;
            }
        }

        uint64_t c_top = 0ULL;
        if (cn > 0ULL) {
            if (cudaMemcpy(&c_top, d_c + (cn - 1ULL), sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
                cudaFree(d_sa);
                cleanup_ac();
                return 4;
            }
        }
        uint64_t c_bitlen = (cn == 0ULL) ? 0ULL : ((cn - 1ULL) * 64ULL + u64_bitlen(c_top));

        int b_c = 15;
        uint64_t n_fft_c = 0ULL;
        double roe_c = 0.0;
        uint64_t op_bytes_c = (san_cap + cn) * sizeof(uint64_t);
        rc = ws.square_to_words(d_c, cn, c_bitlen, op_bytes_c, b_c, n_fft_c, roe_c);
        if (rc != 0) {
            cudaFree(d_sa);
            cleanup_ac();
            return rc;
        }
        max_roe_global = std::max(max_roe_global, roe_c);

        if (is_last) {
            if (ws.reduce_mod_pint(d_c, cn, last_c_mod) != 0) {
                cudaFree(d_sa);
                cleanup_ac();
                return 4;
            }
        }

        if (d_c != nullptr) {
            cudaFree(d_c);
            d_c = nullptr;
        }

        uint64_t scn_cap = (n_fft_c > 0ULL) ? ((n_fft_c * static_cast<uint64_t>(b_c) + 63ULL) / 64ULL) : 0ULL;
        uint64_t* d_sc = reinterpret_cast<uint64_t*>(ws.d_fft_real);
        uint64_t scn = 0ULL;
        if (scn_cap > 0ULL) {
            k_pack_b_to_u64<<<grid_for(scn_cap), kBlockSize>>>(
                reinterpret_cast<const uint64_t*>(ws.d_e), n_fft_c, b_c, d_sc, scn_cap);
            if (cudaGetLastError() != cudaSuccess || ws.find_norm_len(d_sc, scn_cap, scn) != 0) {
                cudaFree(d_sa);
                return 4;
            }
        }

        // Reuse d_e for F(2k - 1) and d_fft_spec for F(2k + 1) (each >= 3.5 * S).
        uint64_t m_len = san + 1ULL;
        uint64_t* d_f2km1 = reinterpret_cast<uint64_t*>(ws.d_e);
        uint64_t* d_f2kp1 = reinterpret_cast<uint64_t*>(ws.d_fft_spec);

        rc = ws.run_u64_add(d_sa, san, d_sc, scn, d_f2km1, m_len, false, 0);
        if (rc != 0) {
            cudaFree(d_sa);
            return rc;
        }
        uint64_t f2km1_len = 0ULL;
        if (ws.find_norm_len(d_f2km1, m_len, f2km1_len) != 0) {
            cudaFree(d_sa);
            return 4;
        }

        rc = ws.run_takahashi_odd(d_sa, san, d_sc, scn, ((s & 1) == 0) ? 1 : 0, d_f2kp1, m_len);
        cudaFree(d_sa);
        d_sa = nullptr;
        if (rc != 0) {
            return rc;
        }
        uint64_t f2kp1_len = 0ULL;
        if (ws.find_norm_len(d_f2kp1, m_len, f2kp1_len) != 0) {
            return 4;
        }

        // Compute F(2k) = F(2k + 1) - F(2k - 1) into d_fft_real.
        uint64_t* d_f2k = reinterpret_cast<uint64_t*>(ws.d_fft_real);
        rc = ws.run_u64_sub(d_f2kp1, f2kp1_len, d_f2km1, f2km1_len, d_f2k, m_len);
        if (rc != 0) {
            return rc;
        }
        uint64_t f2k_len = 0ULL;
        if (ws.find_norm_len(d_f2k, m_len, f2k_len) != 0) {
            return 4;
        }

        if (bit_i == 0) {
            an = f2k_len;
            cn = f2km1_len;
            if (an > 0ULL) {
                if (cudaMalloc(&d_a, static_cast<size_t>(an) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_a, d_f2k, static_cast<size_t>(an) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
            if (cn > 0ULL) {
                if (cudaMalloc(&d_c, static_cast<size_t>(cn) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_c, d_f2km1, static_cast<size_t>(cn) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
            s = 0;
        } else {
            an = f2kp1_len;
            cn = f2k_len;
            if (an > 0ULL) {
                if (cudaMalloc(&d_a, static_cast<size_t>(an) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_a, d_f2kp1, static_cast<size_t>(an) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
            if (cn > 0ULL) {
                if (cudaMalloc(&d_c, static_cast<size_t>(cn) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_c, d_f2k, static_cast<size_t>(cn) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
            s = 1;
        }
    }

    // Single D2H copy at the end of Takahashi.
    out_res.fn.resize(static_cast<size_t>(an));
    out_res.fnm1.resize(static_cast<size_t>(cn));
    if (an > 0ULL && cudaMemcpy(out_res.fn.data(), d_a, static_cast<size_t>(an) * sizeof(uint64_t),
                                cudaMemcpyDeviceToHost) != cudaSuccess) {
        cleanup_ac();
        return 4;
    }
    if (cn > 0ULL && cudaMemcpy(out_res.fnm1.data(), d_c, static_cast<size_t>(cn) * sizeof(uint64_t),
                                cudaMemcpyDeviceToHost) != cudaSuccess) {
        cleanup_ac();
        return 4;
    }
    cleanup_ac();

    while (!out_res.fn.empty() && out_res.fn.back() == 0ULL) {
        out_res.fn.pop_back();
    }
    while (!out_res.fnm1.empty() && out_res.fnm1.back() == 0ULL) {
        out_res.fnm1.pop_back();
    }

    out_res.bitlen = limbs_bitlen(out_res.fn.data(), out_res.fn.size());
    out_res.max_roe = max_roe_global;

    uint64_t fn_mod_pint = reduce_limbs_mod_u64(out_res.fn.data(), out_res.fn.size(), INTERNAL_CHECK_PRIME);
    uint64_t fnm1_mod_pint = reduce_limbs_mod_u64(out_res.fnm1.data(), out_res.fnm1.size(), INTERNAL_CHECK_PRIME);
    out_res.doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);
    out_res.exit_code = 0;
    return 0;
}

int cufft_square_limbs_gpu(const std::vector<uint64_t>& in_limbs,
                           std::vector<uint64_t>& out_limbs,
                           double& out_max_roe) {
    if (in_limbs.empty()) {
        out_limbs.clear();
        out_max_roe = 0.0;
        return 0;
    }
    CufftWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }
    uint64_t bitlen = limbs_bitlen(in_limbs.data(), in_limbs.size());
    ws.s_final_bytes = ((bitlen * 2ULL + 63ULL) / 64ULL) * 8ULL;

    uint64_t* d_in = nullptr;
    CUDA_CHECK_RET(cudaMalloc(&d_in, in_limbs.size() * sizeof(uint64_t)), 4);
    if (cudaMemcpy(d_in, in_limbs.data(), in_limbs.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) != cudaSuccess) {
        cudaFree(d_in);
        return 4;
    }

    int b_used = 15;
    uint64_t n_fft = 0ULL;
    int rc = ws.square_to_words(d_in, in_limbs.size(), bitlen, in_limbs.size() * sizeof(uint64_t),
                                b_used, n_fft, out_max_roe);
    cudaFree(d_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t out_cap = (n_fft * static_cast<uint64_t>(b_used) + 63ULL) / 64ULL;
    uint64_t* d_out = reinterpret_cast<uint64_t*>(ws.d_fft_real);
    k_pack_b_to_u64<<<grid_for(out_cap), kBlockSize>>>(
        reinterpret_cast<const uint64_t*>(ws.d_e), n_fft, b_used, d_out, out_cap);
    CUDA_CHECK_RET(cudaGetLastError(), 4);

    uint64_t norm_len = 0ULL;
    if (ws.find_norm_len(d_out, out_cap, norm_len) != 0) {
        return 4;
    }
    out_limbs.resize(static_cast<size_t>(norm_len));
    if (norm_len > 0ULL) {
        CUDA_CHECK_RET(cudaMemcpy(out_limbs.data(), d_out,
                                  static_cast<size_t>(norm_len) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost), 4);
    }
    return 0;
}

} // namespace fibcuda
