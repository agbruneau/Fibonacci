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
#include <ctime>
#include <vector>

namespace fibcuda {

namespace {

constexpr int kBlockSize = 256;

struct RoeMetrics {
    unsigned long long max_roe_bits;
    unsigned long long max_abs_bits;
    int nonfinite;
    int pad;
};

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
    size_t limb_idx = static_cast<size_t>(bit_pos >> 6);
    unsigned int bit_off = static_cast<unsigned int>(bit_pos & 63ULL);
    if (limb_idx >= num_limbs) {
        return 0ULL;
    }
    uint64_t val = limbs[limb_idx] >> bit_off;
    if (bit_off + static_cast<unsigned int>(b) > 64u && (limb_idx + 1u) < num_limbs) {
        val |= (limbs[limb_idx + 1u] << (64u - bit_off));
    }
    return val & mask;
}

__global__ void k_extract_carry_flags(const uint64_t* __restrict__ limbs, size_t num_limbs,
                                      uint64_t l_words, int b, uint64_t mask,
                                      uint64_t half, uint8_t* __restrict__ scan_in) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= l_words) {
        return;
    }
    uint64_t x_i = dev_extract_b_bits(limbs, num_limbs, i, b, mask);
    uint8_t flag = (x_i < half) ? 0u : ((x_i == half) ? 1u : 2u);
    scan_in[i] = flag;
}

__global__ void k_apply_signed_split(const uint64_t* __restrict__ limbs, size_t num_limbs,
                                     uint64_t l_words, uint64_t n_fft,
                                     int b, uint64_t mask, int64_t half, int64_t base,
                                     const uint8_t* __restrict__ scan_out,
                                     double* __restrict__ fft_real, int* __restrict__ guard_fail) {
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

__global__ void k_pointwise_sqr_norm(cufftDoubleComplex* __restrict__ spec, uint64_t n_freq, double inv_n) {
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

__global__ void k_roe_and_round(const double* __restrict__ fft_real, int64_t* __restrict__ out_r,
                                uint64_t n_fft, RoeMetrics* __restrict__ d_metrics) {
    __shared__ double s_err[kBlockSize];
    __shared__ double s_abs[kBlockSize];

    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    double local_err = 0.0;
    double local_abs = 0.0;

    if (i < n_fft) {
        double val = fft_real[i];
        if (!isfinite(val)) {
            atomicExch(&d_metrics->nonfinite, 1);
        } else {
            double av = fabs(val);
            local_abs = av;
            if (av >= MAX_ACCEPTED_ABS_VAL) {
                // Avoid llrint overflow/unspecified result for huge finite values (>= 2^52).
                out_r[i] = 0LL;
                local_err = 0.5;
            } else {
                long long rounded = llrint(val);
                double err = fabs(val - static_cast<double>(rounded));
                out_r[i] = static_cast<int64_t>(rounded);
                local_err = err;
            }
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
        if (err_bits > d_metrics->max_roe_bits) {
            atomicMax(&d_metrics->max_roe_bits, err_bits);
        }
        if (abs_bits > d_metrics->max_abs_bits) {
            atomicMax(&d_metrics->max_abs_bits, abs_bits);
        }
    }
}

__device__ __forceinline__ int64_t compute_s_from_smem(const int64_t* s_r, int center_idx, int b, int64_t mask) {
    int64_t s = 0;
#pragma unroll
    for (int k = 0; k < 6; ++k) {
        int64_t rv = s_r[center_idx - k];
        int64_t rk = (k < 5)
            ? (floor_rshift64(rv, static_cast<unsigned int>(k * b)) & mask)
            : floor_rshift64(rv, static_cast<unsigned int>(5 * b));
        s += rk;
    }
    return s;
}

// Shared-memory halo version: 1.02 global reads/thread (down from 12) and 1 compute_s per thread (down from 2).
__global__ void k_signed_carry_local_sum(const int64_t* __restrict__ r, uint64_t n_fft, uint64_t n_ext,
                                         int b, int64_t mask, int64_t* __restrict__ d_e,
                                         uint8_t* __restrict__ d_scan_in) {
    __shared__ int64_t s_r[kBlockSize + 6];
    __shared__ int64_t s_hi[kBlockSize];
    __shared__ int64_t sh_hi_m1;

    const uint64_t base = static_cast<uint64_t>(blockIdx.x) * kBlockSize;
    const uint32_t tid = threadIdx.x;
    const uint64_t i = base + tid;

    s_r[6u + tid] = (i < n_fft) ? r[i] : 0LL;
    if (tid < 6u) {
        if (base + tid >= 6ULL) {
            uint64_t src = base + tid - 6ULL;
            s_r[tid] = (src < n_fft) ? r[src] : 0LL;
        } else {
            s_r[tid] = 0LL;
        }
    }
    __syncthreads();

    int64_t lo_i = 0LL;
    if (i < n_ext) {
        int64_t s_i = compute_s_from_smem(s_r, static_cast<int>(6u + tid), b, mask);
        lo_i = s_i & mask;
        s_hi[tid] = floor_rshift64(s_i, static_cast<unsigned int>(b));
    } else {
        s_hi[tid] = 0LL;
    }
    if (tid == 0u) {
        if (base > 0ULL) {
            int64_t s_m1 = compute_s_from_smem(s_r, 5, b, mask);
            sh_hi_m1 = floor_rshift64(s_m1, static_cast<unsigned int>(b));
        } else {
            sh_hi_m1 = 0LL;
        }
    }
    __syncthreads();

    if (i < n_ext) {
        int64_t hi_prev = (tid > 0u) ? s_hi[tid - 1u] : sh_hi_m1;
        int64_t e_i = lo_i + hi_prev;
        d_e[i] = e_i;
        d_scan_in[i] = encode_signed_carry_op(e_i, b);
    }
}

__global__ void k_signed_carry_apply(int64_t* __restrict__ d_e,
                                     const uint8_t* __restrict__ d_scan_in,
                                     const uint8_t* __restrict__ d_scan_out,
                                     uint64_t n_fft, uint64_t n_ext, int64_t mask,
                                     int* __restrict__ d_guard_fail) {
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

// Compile-time B specialization turns bit_lo / B and bit_hi / B into constant mulhi + shift (zero 64-bit div).
template <int B>
__global__ void k_pack_b_to_u64_t(const uint64_t* __restrict__ words, uint64_t n_words,
                                  uint64_t* __restrict__ out_limbs, uint64_t n_limbs) {
    uint64_t j = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (j >= n_limbs) {
        return;
    }
    constexpr uint64_t UB = static_cast<uint64_t>(B);
    uint64_t bit_lo = j << 6;
    uint64_t bit_hi = bit_lo + 63ULL;
    uint64_t w_start = bit_lo / UB;
    uint64_t w_end = bit_hi / UB;
    if (w_end >= n_words) {
        w_end = n_words - 1ULL;
    }
    uint64_t acc = 0ULL;
    for (uint64_t w = w_start; w <= w_end; ++w) {
        uint64_t w_bit = w * UB;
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

__global__ void k_pack_b_to_u64_generic(const uint64_t* __restrict__ words, uint64_t n_words, int b,
                                        uint64_t* __restrict__ out_limbs, uint64_t n_limbs) {
    uint64_t j = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (j >= n_limbs) {
        return;
    }
    uint64_t ub = static_cast<uint64_t>(b);
    uint64_t bit_lo = j << 6;
    uint64_t bit_hi = bit_lo + 63ULL;
    uint64_t w_start = bit_lo / ub;
    uint64_t w_end = bit_hi / ub;
    if (w_end >= n_words) {
        w_end = n_words - 1ULL;
    }
    uint64_t acc = 0ULL;
    for (uint64_t w = w_start; w <= w_end; ++w) {
        uint64_t w_bit = w * ub;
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

__global__ void k_add_prep(const uint64_t* __restrict__ a, uint64_t an,
                           const uint64_t* __restrict__ b, uint64_t bn,
                           uint64_t* __restrict__ out, uint8_t* __restrict__ scan_in, uint64_t m_len) {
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

__global__ void k_takahashi_odd_prep(const uint64_t* __restrict__ sa, uint64_t san,
                                     const uint64_t* __restrict__ sc, uint64_t scn,
                                     int s_even,
                                     uint64_t* __restrict__ out, uint8_t* __restrict__ scan_in, uint64_t m_len) {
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

__global__ void k_sub_prep(const uint64_t* __restrict__ a, uint64_t an,
                           const uint64_t* __restrict__ b, uint64_t bn,
                           uint64_t* __restrict__ out, uint8_t* __restrict__ scan_in, uint64_t m_len) {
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

__global__ void k_carry_apply_u64(uint64_t* __restrict__ out,
                                  const uint8_t* __restrict__ scan_in,
                                  const uint8_t* __restrict__ scan_out,
                                  uint64_t m_len, int expect_cout, int* __restrict__ guard_fail) {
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

uint64_t grid_for(uint64_t n) {
    return (n + kBlockSize - 1ULL) / kBlockSize;
}

void launch_pack_b_to_u64(const uint64_t* words, uint64_t n_words, int b,
                          uint64_t* out_limbs, uint64_t n_limbs) {
    uint64_t g = grid_for(n_limbs);
    switch (b) {
    case 10: k_pack_b_to_u64_t<10><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 11: k_pack_b_to_u64_t<11><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 12: k_pack_b_to_u64_t<12><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 13: k_pack_b_to_u64_t<13><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 14: k_pack_b_to_u64_t<14><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 15: k_pack_b_to_u64_t<15><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 16: k_pack_b_to_u64_t<16><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 17: k_pack_b_to_u64_t<17><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    case 18: k_pack_b_to_u64_t<18><<<g, kBlockSize>>>(words, n_words, out_limbs, n_limbs); break;
    default: k_pack_b_to_u64_generic<<<g, kBlockSize>>>(words, n_words, b, out_limbs, n_limbs); break;
    }
}

// Fixed-point stabilization of (b, n_fft) against cufft_nominal_bits_per_word(n_fft).
void stabilize_cufft_b_and_len(uint64_t bitlen, int& b, uint64_t& l_words, uint64_t& n_fft) {
    while (true) {
        l_words = cufft_num_words(bitlen, b);
        n_fft = cufft_next_fft_len(l_words);
        int b_nom = std::min(b, cufft_nominal_bits_per_word(n_fft));
        if (b_nom == b) {
            break;
        }
        b = b_nom;
    }
}

double cufft_elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

struct CufftWorkspace {
    cufftHandle plan_fwd = 0;
    cufftHandle plan_inv = 0;
    bool has_plan_fwd = false;
    bool has_plan_inv = false;
    uint64_t planned_n_fft = 0ULL;

    uint64_t n_fft_cap = 0ULL;
    size_t work_cap_bytes = 0;
    size_t cub_temp_bytes = 0;

    double* d_fft_real = nullptr;
    cufftDoubleComplex* d_fft_spec = nullptr;
    void* d_work = nullptr;
    int64_t* d_e = nullptr;
    uint8_t* d_scan_in = nullptr;
    uint8_t* d_scan_out = nullptr;
    void* d_cub_temp = nullptr;

    uint64_t* d_pool = nullptr;
    uint64_t pool_limbs = 0ULL;

    unsigned long long* d_u64_scalar = nullptr;
    RoeMetrics* d_roe_metrics = nullptr;
    int* d_split_fail = nullptr;
    int* d_carry_fail = nullptr;

    uint64_t initial_free_bytes = 0ULL;
    uint64_t total_bytes = 0ULL;
    uint64_t s_final_bytes = 0ULL;

    ~CufftWorkspace() {
        release_fft_and_carry();
        if (d_pool != nullptr) { cudaFree(d_pool); d_pool = nullptr; }
        if (d_u64_scalar != nullptr) { cudaFree(d_u64_scalar); d_u64_scalar = nullptr; }
        if (d_roe_metrics != nullptr) { cudaFree(d_roe_metrics); d_roe_metrics = nullptr; }
        if (d_split_fail != nullptr) { cudaFree(d_split_fail); d_split_fail = nullptr; }
        if (d_carry_fail != nullptr) { cudaFree(d_carry_fail); d_carry_fail = nullptr; }
    }

    void release_plans() {
        if (has_plan_fwd) {
            cufftDestroy(plan_fwd);
            plan_fwd = 0;
            has_plan_fwd = false;
        }
        if (has_plan_inv) {
            cufftDestroy(plan_inv);
            plan_inv = 0;
            has_plan_inv = false;
        }
        planned_n_fft = 0ULL;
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
        n_fft_cap = 0ULL;
        work_cap_bytes = 0;
        cub_temp_bytes = 0;
    }

    int init_scalars() {
        size_t fb = 0, tb = 0;
        CUDA_CHECK_RET(cudaMemGetInfo(&fb, &tb), 4);
        initial_free_bytes = static_cast<uint64_t>(fb);
        total_bytes = static_cast<uint64_t>(tb);
        CUDA_CHECK_RET(cudaMalloc(&d_u64_scalar, sizeof(unsigned long long)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_roe_metrics, sizeof(RoeMetrics)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_split_fail, sizeof(int)), 4);
        CUDA_CHECK_RET(cudaMalloc(&d_carry_fail, sizeof(int)), 4);
        CUDA_CHECK_RET(cudaMemset(d_carry_fail, 0, sizeof(int)), 4);
        return 0;
    }

    int alloc_buf(void** ptr, size_t bytes, const char* label) {
        cudaError_t err = cudaMalloc(ptr, bytes);
        if (err != cudaSuccess) {
            std::fprintf(stderr, "fib_cuda: cudaMalloc failed for %s (%zu bytes): %s\n",
                         label, bytes, cudaGetErrorString(err));
            return 4;
        }
        return 0;
    }

    // Reuses pre-allocated worst-case buffers when n_fft <= n_fft_cap and work size fits;
    // only reallocates buffers if a retry grows n_fft beyond n_fft_cap.
    int ensure_plan_and_buffers(uint64_t n_fft, uint64_t min_pool_bytes = 0ULL) {
        if (has_plan_fwd && has_plan_inv && planned_n_fft == n_fft) {
            return 0;
        }

        // Release old plans first (buffers are kept if they already fit n_fft).
        release_plans();

        cufftResult cres = cufftCreate(&plan_fwd);
        if (cres != CUFFT_SUCCESS) {
            std::fprintf(stderr, "fib_cuda: cuFFT create fwd failed: code %d\n", static_cast<int>(cres));
            return 4;
        }
        has_plan_fwd = true;

        cres = cufftCreate(&plan_inv);
        if (cres != CUFFT_SUCCESS) {
            std::fprintf(stderr, "fib_cuda: cuFFT create inv failed: code %d\n", static_cast<int>(cres));
            release_plans();
            return 4;
        }
        has_plan_inv = true;

        if (cufftSetAutoAllocation(plan_fwd, 0) != CUFFT_SUCCESS ||
            cufftSetAutoAllocation(plan_inv, 0) != CUFFT_SUCCESS) {
            release_plans();
            return 4;
        }

        long long int n_arr[1] = { static_cast<long long int>(n_fft) };
        size_t ws_fwd = 0;
        size_t ws_inv = 0;
        if (cufftGetSizeMany64(plan_fwd, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0, CUFFT_D2Z, 1, &ws_fwd) != CUFFT_SUCCESS ||
            cufftGetSizeMany64(plan_inv, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0, CUFFT_Z2D, 1, &ws_inv) != CUFFT_SUCCESS) {
            release_plans();
            return 4;
        }
        size_t max_ws = std::max(ws_fwd, ws_inv);
        if (max_ws == 0) {
            max_ws = 256;
        }

        uint64_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;
        size_t temp_signed = 0;
        size_t temp_carry = 0;
        if (cub::DeviceScan::ExclusiveScan(nullptr, temp_signed, static_cast<const uint8_t*>(nullptr),
                                           static_cast<uint8_t*>(nullptr), SignedCarryOp{}, INIT_SIGNED, n_ext) != cudaSuccess ||
            cub::DeviceScan::ExclusiveScan(nullptr, temp_carry, static_cast<const uint8_t*>(nullptr),
                                           static_cast<uint8_t*>(nullptr), CarryOp{}, INIT_CARRY, n_ext) != cudaSuccess) {
            release_plans();
            return 4;
        }
        size_t req_cub_temp = std::max(temp_signed, temp_carry);
        if (req_cub_temp == 0) {
            req_cub_temp = 256;
        }

        bool need_realloc = (n_fft > n_fft_cap) || (max_ws > work_cap_bytes) ||
                            (req_cub_temp > cub_temp_bytes) || (d_fft_real == nullptr);

        if (need_realloc) {
            // Keep plan_fwd/plan_inv handles only after verifying VRAM budget; release old buffers first.
            if (d_fft_real != nullptr) { cudaFree(d_fft_real); d_fft_real = nullptr; }
            if (d_fft_spec != nullptr) { cudaFree(d_fft_spec); d_fft_spec = nullptr; }
            if (d_work != nullptr) { cudaFree(d_work); d_work = nullptr; }
            if (d_e != nullptr) { cudaFree(d_e); d_e = nullptr; }
            if (d_scan_in != nullptr) { cudaFree(d_scan_in); d_scan_in = nullptr; }
            if (d_scan_out != nullptr) { cudaFree(d_scan_out); d_scan_out = nullptr; }
            if (d_cub_temp != nullptr) { cudaFree(d_cub_temp); d_cub_temp = nullptr; }
            n_fft_cap = 0ULL;
            work_cap_bytes = 0;
            cub_temp_bytes = 0;

            uint64_t v_alloc = cufft_vram_alloc_bytes(n_fft, s_final_bytes, ws_fwd, ws_inv, req_cub_temp);
            uint64_t pool_bytes = std::max(align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL),
                                           align256_u64(min_pool_bytes));
            if (pool_bytes > align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL)) {
                v_alloc += (pool_bytes - align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL));
            }

            if (!cufft_vram_fits(v_alloc, initial_free_bytes)) {
                std::fprintf(stderr,
                             "fib_cuda: VRAM pre-allocation guard exceeded (N_fft=%" PRIu64
                             ", requested_bytes=%" PRIu64 ", free_bytes=%" PRIu64
                             ", total_bytes=%" PRIu64 ")\n",
                             n_fft, v_alloc, initial_free_bytes, total_bytes);
                release_fft_and_carry();
                return 4;
            }

            size_t now_free = 0, now_total = 0;
            if (cudaMemGetInfo(&now_free, &now_total) != cudaSuccess) {
                release_fft_and_carry();
                return 4;
            }
            uint64_t already_pool = (d_pool != nullptr) ? (pool_limbs * sizeof(uint64_t)) : 0ULL;
            uint64_t need_now = (v_alloc > already_pool) ? (v_alloc - already_pool) : 0ULL;
            if (static_cast<uint64_t>(now_free) < VRAM_GUARD_BYTES ||
                need_now > static_cast<uint64_t>(now_free) - VRAM_GUARD_BYTES) {
                std::fprintf(stderr,
                             "fib_cuda: VRAM live free_bytes insufficient (needed=%" PRIu64
                             ", now_free=%zu, guard=%" PRIu64 ")\n",
                             need_now, now_free, VRAM_GUARD_BYTES);
                release_fft_and_carry();
                return 4;
            }

            size_t fft_bytes = static_cast<size_t>(8ULL * n_fft + 16ULL);
            if (alloc_buf(reinterpret_cast<void**>(&d_fft_real), fft_bytes, "d_fft_real") != 0 ||
                alloc_buf(reinterpret_cast<void**>(&d_fft_spec), fft_bytes, "d_fft_spec") != 0 ||
                alloc_buf(&d_work, max_ws, "d_work") != 0 ||
                alloc_buf(reinterpret_cast<void**>(&d_e), static_cast<size_t>(n_ext) * sizeof(int64_t), "d_e") != 0 ||
                alloc_buf(reinterpret_cast<void**>(&d_scan_in), static_cast<size_t>(n_ext), "d_scan_in") != 0 ||
                alloc_buf(reinterpret_cast<void**>(&d_scan_out), static_cast<size_t>(n_ext), "d_scan_out") != 0 ||
                alloc_buf(&d_cub_temp, req_cub_temp, "d_cub_temp") != 0) {
                release_fft_and_carry();
                return 4;
            }
            if (d_pool == nullptr && pool_bytes > 0ULL) {
                if (alloc_buf(reinterpret_cast<void**>(&d_pool), static_cast<size_t>(pool_bytes), "d_pool") != 0) {
                    release_fft_and_carry();
                    return 4;
                }
                pool_limbs = pool_bytes / sizeof(uint64_t);
            }

            n_fft_cap = n_fft;
            work_cap_bytes = max_ws;
            cub_temp_bytes = req_cub_temp;
        }

        if (cufftMakePlanMany64(plan_fwd, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0, CUFFT_D2Z, 1, &ws_fwd) != CUFFT_SUCCESS ||
            cufftMakePlanMany64(plan_inv, 1, n_arr, nullptr, 1, 0, nullptr, 1, 0, CUFFT_Z2D, 1, &ws_inv) != CUFFT_SUCCESS ||
            cufftSetWorkArea(plan_fwd, d_work) != CUFFT_SUCCESS ||
            cufftSetWorkArea(plan_inv, d_work) != CUFFT_SUCCESS) {
            release_fft_and_carry();
            return 4;
        }

        planned_n_fft = n_fft;
        return 0;
    }

    int check_sticky_carry_error() {
        int fail = 0;
        CUDA_CHECK_RET(cudaMemcpy(&fail, d_carry_fail, sizeof(int), cudaMemcpyDeviceToHost), 4);
        if (fail != 0) {
            std::fprintf(stderr, "fib_cuda: SignedCarryOp or u64 carry guard failed on GPU\n");
            return 3;
        }
        return 0;
    }

    int reduce_mod_pint(const uint64_t* d_limbs, uint64_t num_limbs, uint64_t& out_mod) {
        // d_fft_spec is dead after square_to_words (8*n_fft_cap + 16 bytes >= n_fft_cap uint64s).
        return gpu_reduce_mod_pint_dev(
            d_limbs, num_limbs, reinterpret_cast<uint64_t*>(d_fft_spec), n_fft_cap + 2ULL, out_mod);
    }

    // Squares d_in[0..in_len-1] leaving out_len b-bit words in d_e and updating max_roe.
    int square_to_words(const uint64_t* d_in, uint64_t in_len, uint64_t in_bitlen,
                        int& out_b, uint64_t& out_n_fft, double& out_step_roe) {
        if (in_len == 0ULL || in_bitlen == 0ULL) {
            out_n_fft = 0ULL;
            out_step_roe = 0.0;
            return 0;
        }

        int b = 18;
        uint64_t l_words = 0ULL;
        uint64_t n_fft = 0ULL;
        stabilize_cufft_b_and_len(in_bitlen, b, l_words, n_fft);

        for (int retry = 0; ; ++retry) {
            stabilize_cufft_b_and_len(in_bitlen, b, l_words, n_fft);
            uint64_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;

            int plan_rc = ensure_plan_and_buffers(n_fft);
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

            CUDA_CHECK_RET(cudaMemsetAsync(d_split_fail, 0, sizeof(int), nullptr), 4);
            k_apply_signed_split<<<grid_for(n_fft), kBlockSize>>>(
                d_in, in_len, l_words, n_fft, b, mask, static_cast<int64_t>(half_u), base_i,
                d_scan_out, d_fft_real, d_split_fail);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            CUFFT_CHECK_RET(cufftExecD2Z(plan_fwd, d_fft_real, d_fft_spec), 4);

            uint64_t n_freq = n_fft / 2ULL + 1ULL;
            k_pointwise_sqr_norm<<<grid_for(n_freq), kBlockSize>>>(
                d_fft_spec, n_freq, 1.0 / static_cast<double>(n_fft));
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            CUFFT_CHECK_RET(cufftExecZ2D(plan_inv, d_fft_spec, d_fft_real), 4);

            CUDA_CHECK_RET(cudaMemsetAsync(d_roe_metrics, 0, sizeof(RoeMetrics), nullptr), 4);

            int64_t* d_r = reinterpret_cast<int64_t*>(d_fft_spec);
            k_roe_and_round<<<grid_for(n_fft), kBlockSize>>>(d_fft_real, d_r, n_fft, d_roe_metrics);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

            RoeMetrics h_metrics{};
            int split_fail = 0;
            CUDA_CHECK_RET(cudaMemcpy(&h_metrics, d_roe_metrics, sizeof(RoeMetrics), cudaMemcpyDeviceToHost), 4);
            CUDA_CHECK_RET(cudaMemcpy(&split_fail, d_split_fail, sizeof(int), cudaMemcpyDeviceToHost), 4);
            if (split_fail != 0) {
                std::fprintf(stderr, "fib_cuda: balanced signed split guard failed (c_L != 0)\n");
                return 3;
            }

            double max_roe = 0.0;
            double max_abs = 0.0;
            std::memcpy(&max_roe, &h_metrics.max_roe_bits, sizeof(double));
            std::memcpy(&max_abs, &h_metrics.max_abs_bits, sizeof(double));
            if (h_metrics.nonfinite != 0) {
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

            k_signed_carry_apply<<<grid_for(n_ext), kBlockSize>>>(
                d_e, d_scan_in, d_scan_out, n_fft, n_ext, static_cast<int64_t>(mask), d_carry_fail);
            CUDA_CHECK_RET(cudaGetLastError(), 4);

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

        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, expect_cout, d_carry_fail);
        CUDA_CHECK_RET(cudaGetLastError(), 4);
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

        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, 1, d_carry_fail);
        CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }

    int run_u64_sub(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, uint64_t m_len) {
        k_sub_prep<<<grid_for(m_len), kBlockSize>>>(a, an, b, bn, out, d_scan_in, m_len);
        CUDA_CHECK_RET(cudaGetLastError(), 4);

        size_t scan_bytes = cub_temp_bytes;
        CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_scan_in, d_scan_out, CarryOp{}, 0x02u, m_len), 4);

        k_carry_apply_u64<<<grid_for(m_len), kBlockSize>>>(
            out, d_scan_in, d_scan_out, m_len, 1, d_carry_fail);
        CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }
};

// Executes Takahashi steps i = start_bit..0 in VRAM without per-iteration cudaMalloc/cudaFree.
// Leaves final F(n) at out_d_fn, F(n-1) at out_d_fnm1, and a free scratch buffer at out_d_scratch.
int cufft_exec_gpu_loop(CufftWorkspace& ws,
                        uint64_t n,
                        int start_bit,
                        int s_init,
                        const std::vector<uint64_t>& a_init,
                        const std::vector<uint64_t>& c_init,
                        uint64_t*& out_d_fn,
                        uint64_t& out_fn_len,
                        uint64_t& out_fn_top,
                        uint64_t*& out_d_fnm1,
                        uint64_t& out_fnm1_len,
                        uint64_t*& out_d_scratch,
                        uint64_t& out_scratch_cap,
                        double& out_max_roe,
                        uint64_t& out_last_a_mod,
                        uint64_t& out_last_c_mod,
                        int& out_last_s_in) {
    if (start_bit < 0) {
        return 4;
    }

    uint64_t est_final_bits = estimate_fib_bitlen(n);
    uint64_t est_final_limbs = (est_final_bits == 0ULL) ? 0ULL : ((est_final_bits - 1ULL) / 64ULL + 1ULL);
    ws.s_final_bytes = est_final_limbs * 8ULL;

    // Upfront worst-case buffer + operand pool allocation (kept and reused across all steps!).
    uint64_t final_half_bits = (est_final_bits / 2ULL) + 64ULL;
    int b_worst = 18;
    uint64_t l_worst = 0ULL;
    uint64_t n_fft_worst = 0ULL;
    stabilize_cufft_b_and_len(final_half_bits, b_worst, l_worst, n_fft_worst);
    uint64_t init_bytes = (a_init.size() + c_init.size()) * sizeof(uint64_t);
    if (ws.ensure_plan_and_buffers(n_fft_worst, init_bytes) != 0) {
        return 4;
    }

    uint64_t an = static_cast<uint64_t>(a_init.size());
    uint64_t cn = static_cast<uint64_t>(c_init.size());
    if (an + cn > ws.pool_limbs) {
        return 4;
    }

    uint64_t* d_a = ws.d_pool;
    uint64_t* d_c = ws.d_pool + (ws.pool_limbs - cn);
    uint64_t a_top = (an > 0ULL) ? a_init[static_cast<size_t>(an - 1ULL)] : 0ULL;
    uint64_t c_top = (cn > 0ULL) ? c_init[static_cast<size_t>(cn - 1ULL)] : 0ULL;

    if (an > 0ULL) {
        CUDA_CHECK_RET(cudaMemcpy(d_a, a_init.data(), static_cast<size_t>(an) * sizeof(uint64_t),
                                  cudaMemcpyHostToDevice), 4);
    }
    if (cn > 0ULL) {
        CUDA_CHECK_RET(cudaMemcpy(d_c, c_init.data(), static_cast<size_t>(cn) * sizeof(uint64_t),
                                  cudaMemcpyHostToDevice), 4);
    }

    int s = s_init;
    out_max_roe = 0.0;
    out_last_a_mod = 0ULL;
    out_last_c_mod = 0ULL;
    out_last_s_in = s_init;

    for (int i = start_bit; i >= 0; --i) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        bool is_last = (i == 0);

        uint64_t a_bitlen = (an == 0ULL) ? 0ULL : ((an - 1ULL) * 64ULL + u64_bitlen(a_top));
        int b_a = 15;
        uint64_t n_fft_a = 0ULL;
        double roe_a = 0.0;
        int rc = ws.square_to_words(d_a, an, a_bitlen, b_a, n_fft_a, roe_a);
        if (rc != 0) {
            return rc;
        }
        out_max_roe = std::max(out_max_roe, roe_a);

        if (is_last) {
            if (ws.reduce_mod_pint(d_a, an, out_last_a_mod) != 0) {
                return 4;
            }
            out_last_s_in = s;
        }

        // d_a (at d_pool + 0) is dead now; pack d_sa directly into d_pool + 0 while d_c sits at top of d_pool.
        uint64_t san_cap = (n_fft_a > 0ULL)
            ? std::min((n_fft_a * static_cast<uint64_t>(b_a) + 63ULL) / 64ULL, (2ULL * a_bitlen + 63ULL) / 64ULL)
            : 0ULL;
        if (cn >= ws.pool_limbs || san_cap > ws.pool_limbs - cn) {
            std::fprintf(stderr,
                         "fib_cuda: cuFFT operand pool overflow (san_cap=%" PRIu64
                         ", cn=%" PRIu64 ", pool_limbs=%" PRIu64 ")\n",
                         san_cap, cn, ws.pool_limbs);
            return 4;
        }
        uint64_t* d_sa = ws.d_pool;
        uint64_t san = 0ULL;
        uint64_t sa_top = 0ULL;
        if (san_cap > 0ULL) {
            launch_pack_b_to_u64(reinterpret_cast<const uint64_t*>(ws.d_e), n_fft_a, b_a, d_sa, san_cap);
            CUDA_CHECK_RET(cudaGetLastError(), 4);
            if (gpu_find_norm_len_and_top(d_sa, san_cap, ws.d_u64_scalar, san, sa_top) != 0) {
                return 4;
            }
        }

        uint64_t c_bitlen = (cn == 0ULL) ? 0ULL : ((cn - 1ULL) * 64ULL + u64_bitlen(c_top));
        int b_c = 15;
        uint64_t n_fft_c = 0ULL;
        double roe_c = 0.0;
        rc = ws.square_to_words(d_c, cn, c_bitlen, b_c, n_fft_c, roe_c);
        if (rc != 0) {
            return rc;
        }
        out_max_roe = std::max(out_max_roe, roe_c);

        if (is_last) {
            if (ws.reduce_mod_pint(d_c, cn, out_last_c_mod) != 0) {
                return 4;
            }
        }

        uint64_t scn_cap = (n_fft_c > 0ULL)
            ? std::min((n_fft_c * static_cast<uint64_t>(b_c) + 63ULL) / 64ULL, (2ULL * c_bitlen + 63ULL) / 64ULL)
            : 0ULL;
        uint64_t* d_sc = reinterpret_cast<uint64_t*>(ws.d_fft_real);
        uint64_t scn = 0ULL;
        uint64_t sc_top = 0ULL;
        if (scn_cap > 0ULL) {
            launch_pack_b_to_u64(reinterpret_cast<const uint64_t*>(ws.d_e), n_fft_c, b_c, d_sc, scn_cap);
            CUDA_CHECK_RET(cudaGetLastError(), 4);
            if (gpu_find_norm_len_and_top(d_sc, scn_cap, ws.d_u64_scalar, scn, sc_top) != 0) {
                return 4;
            }
        }

        // Reuse d_e for F(2k - 1), d_fft_spec for F(2k + 1), d_fft_real for F(2k).
        uint64_t m_len = san + 1ULL;
        uint64_t* d_f2km1 = reinterpret_cast<uint64_t*>(ws.d_e);
        uint64_t* d_f2kp1 = reinterpret_cast<uint64_t*>(ws.d_fft_spec);
        uint64_t* d_f2k = reinterpret_cast<uint64_t*>(ws.d_fft_real);

        rc = ws.run_u64_add(d_sa, san, d_sc, scn, d_f2km1, m_len, false, 0);
        if (rc != 0) {
            return rc;
        }

        rc = ws.run_takahashi_odd(d_sa, san, d_sc, scn, ((s & 1) == 0) ? 1 : 0, d_f2kp1, m_len);
        if (rc != 0) {
            return rc;
        }

        rc = ws.run_u64_sub(d_f2kp1, m_len, d_f2km1, m_len, d_f2k, m_len);
        if (rc != 0) {
            return rc;
        }

        uint64_t* next_a_src = (bit_i == 0) ? d_f2k : d_f2kp1;
        uint64_t* next_c_src = (bit_i == 0) ? d_f2km1 : d_f2k;
        s = bit_i;

        if (gpu_find_norm_len_and_top(next_a_src, m_len, ws.d_u64_scalar, an, a_top) != 0 ||
            gpu_find_norm_len_and_top(next_c_src, m_len, ws.d_u64_scalar, cn, c_top) != 0) {
            return 4;
        }

        if (is_last) {
            out_d_fn = next_a_src;
            out_fn_len = an;
            out_fn_top = a_top;
            out_d_fnm1 = next_c_src;
            out_fnm1_len = cn;
            out_d_scratch = (bit_i == 0) ? d_f2kp1 : d_f2km1;
            out_scratch_cap = ws.n_fft_cap;
        } else {
            if (an + cn > ws.pool_limbs) {
                return 4;
            }
            d_a = ws.d_pool;
            d_c = ws.d_pool + (ws.pool_limbs - cn);
            if (an > 0ULL) {
                CUDA_CHECK_RET(cudaMemcpyAsync(d_a, next_a_src, static_cast<size_t>(an) * sizeof(uint64_t),
                                               cudaMemcpyDeviceToDevice, nullptr), 4);
            }
            if (cn > 0ULL) {
                CUDA_CHECK_RET(cudaMemcpyAsync(d_c, next_c_src, static_cast<size_t>(cn) * sizeof(uint64_t),
                                               cudaMemcpyDeviceToDevice, nullptr), 4);
            }
        }
    }

    return ws.check_sticky_carry_error();
}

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
    if (start_bit < 0) {
        out_res.exit_code = 4;
        return 4;
    }
    CufftWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t* d_fn = nullptr;
    uint64_t* d_fnm1 = nullptr;
    uint64_t* d_scratch = nullptr;
    uint64_t fn_len = 0ULL;
    uint64_t fn_top = 0ULL;
    uint64_t fnm1_len = 0ULL;
    uint64_t scratch_cap = 0ULL;
    double max_roe_global = 0.0;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;

    int rc = cufft_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init,
                                 d_fn, fn_len, fn_top, d_fnm1, fnm1_len,
                                 d_scratch, scratch_cap, max_roe_global,
                                 last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t fn_mod_pint = 0ULL;
    uint64_t fnm1_mod_pint = 0ULL;
    if (gpu_reduce_mod_pint_dev(d_fn, fn_len, d_scratch, scratch_cap, fn_mod_pint) != 0 ||
        gpu_reduce_mod_pint_dev(d_fnm1, fnm1_len, d_scratch, scratch_cap, fnm1_mod_pint) != 0) {
        return 4;
    }

    // Single D2H copy at the end of Takahashi.
    out_res.fn.resize(static_cast<size_t>(fn_len));
    out_res.fnm1.resize(static_cast<size_t>(fnm1_len));
    if (fn_len > 0ULL && cudaMemcpy(out_res.fn.data(), d_fn, static_cast<size_t>(fn_len) * sizeof(uint64_t),
                                    cudaMemcpyDeviceToHost) != cudaSuccess) {
        return 4;
    }
    if (fnm1_len > 0ULL && cudaMemcpy(out_res.fnm1.data(), d_fnm1, static_cast<size_t>(fnm1_len) * sizeof(uint64_t),
                                      cudaMemcpyDeviceToHost) != cudaSuccess) {
        return 4;
    }

    while (!out_res.fn.empty() && out_res.fn.back() == 0ULL) {
        out_res.fn.pop_back();
    }
    while (!out_res.fnm1.empty() && out_res.fnm1.back() == 0ULL) {
        out_res.fnm1.pop_back();
    }

    out_res.bitlen = limbs_bitlen(out_res.fn.data(), out_res.fn.size());
    out_res.max_roe = max_roe_global;
    out_res.doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);
    out_res.exit_code = out_res.doubling_ok ? 0 : 3;
    return out_res.exit_code;
}

int cufft_run_gpu_takahashi_streaming(uint64_t n,
                                      int start_bit,
                                      int s_init,
                                      const std::vector<uint64_t>& a_init,
                                      const std::vector<uint64_t>& c_init,
                                      const char* export_bin,
                                      bool use_zstd,
                                      const struct timespec& t_start) {
    if (start_bit < 0) {
        return 4;
    }
    CufftWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t* d_fn = nullptr;
    uint64_t* d_fnm1 = nullptr;
    uint64_t* d_scratch = nullptr;
    uint64_t fn_len = 0ULL;
    uint64_t fn_top = 0ULL;
    uint64_t fnm1_len = 0ULL;
    uint64_t scratch_cap = 0ULL;
    double max_roe_global = 0.0;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;

    int rc = cufft_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init,
                                 d_fn, fn_len, fn_top, d_fnm1, fnm1_len,
                                 d_scratch, scratch_cap, max_roe_global,
                                 last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t bitlen = (fn_len == 0ULL) ? 0ULL : ((fn_len - 1ULL) * 64ULL + u64_bitlen(fn_top));

    struct timespec t_compute_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = cufft_elapsed_ms(t_start, t_compute_end);

    char top18[19];
    size_t win_count = static_cast<size_t>(std::min(fn_len, uint64_t{10}));
    std::vector<uint64_t> top_win(win_count, 0ULL);
    if (win_count > 0u &&
        cudaMemcpy(top_win.data(), d_fn + (fn_len - win_count),
                   win_count * sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: failed to copy top window from VRAM\n");
        return 4;
    }
    if (!compute_top18_from_top_window(top_win.data(), win_count, static_cast<size_t>(fn_len), bitlen, top18)) {
        std::fprintf(stderr, "fib_cuda: failed to compute top18_digits from VRAM window\n");
        return 4;
    }

    uint64_t mod18_val = 0ULL;
    if (gpu_reduce_mod_u64_dev(d_fn, fn_len, MOD18, d_scratch, scratch_cap, mod18_val) != 0) {
        std::fprintf(stderr, "fib_cuda: failed to compute GPU mod10e18\n");
        return 4;
    }
    char mod18[19];
    std::snprintf(mod18, sizeof(mod18), "%018" PRIu64, mod18_val);

    char sha_hex[65];
    if (!gpu_stream_sha256_pinned(d_fn, n, bitlen, static_cast<size_t>(fn_len), sha_hex)) {
        std::fprintf(stderr, "fib_cuda: failed to stream FIBC v1 SHA-256\n");
        return 4;
    }

    if (!emit_commit(stdout, "cuda-cufft", n, bitlen, fn_len,
                     sha_hex, top18, mod18, compute_ms, max_roe_global, true)) {
        std::fprintf(stderr, "fib_cuda: failed to write COMMIT\n");
        return 4;
    }

    uint64_t primes[8];
    int chal_rc = read_and_parse_challenge(stdin, primes);
    if (chal_rc != 0) {
        return chal_rc;
    }

    struct timespec t_verify_start{}, t_verify_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_verify_start);

    uint64_t fn_mod_p[8];
    uint64_t fnm1_mod_p[8];
    if (gpu_reduce_mod_u64_batch8_dev(d_fn, fn_len, primes, d_scratch, scratch_cap, fn_mod_p) != 0 ||
        gpu_reduce_mod_u64_batch8_dev(d_fnm1, fnm1_len, primes, d_scratch, scratch_cap, fnm1_mod_p) != 0) {
        return 4;
    }
    bool cassini_ok = check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);

    uint64_t fn_mod_pint = 0ULL;
    uint64_t fnm1_mod_pint = 0ULL;
    if (gpu_reduce_mod_pint_dev(d_fn, fn_len, d_scratch, scratch_cap, fn_mod_pint) != 0 ||
        gpu_reduce_mod_pint_dev(d_fnm1, fnm1_len, d_scratch, scratch_cap, fnm1_mod_pint) != 0) {
        return 4;
    }
    bool doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);

    clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
    double verify_ms = cufft_elapsed_ms(t_verify_start, t_verify_end);

    if (!emit_proof(stdout, fn_mod_p, fnm1_mod_p, cassini_ok, doubling_ok, verify_ms)) {
        std::fprintf(stderr, "fib_cuda: failed to write PROOF\n");
        return 4;
    }

    if (!cassini_ok || !doubling_ok) {
        std::fprintf(stderr, "fib_cuda: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                     cassini_ok ? 1 : 0, doubling_ok ? 1 : 0);
        return 3;
    }

    if (export_bin != nullptr) {
        if (!gpu_stream_write_fibc_pinned(export_bin, d_fn, n, bitlen,
                                          static_cast<size_t>(fn_len), use_zstd)) {
            std::fprintf(stderr, "fib_cuda: failed to write FIBC export %s\n", export_bin);
            return 4;
        }
    }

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
    uint64_t bitlen = limbs_bitlen(in_limbs.data(), in_limbs.size());
    if (bitlen == 0ULL) {
        out_limbs.clear();
        out_max_roe = 0.0;
        return 0;
    }

    CufftWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }
    ws.s_final_bytes = ((bitlen * 2ULL + 63ULL) / 64ULL) * 8ULL;

    int b_init = 18;
    uint64_t l_init = 0ULL;
    uint64_t n_fft_init = 0ULL;
    stabilize_cufft_b_and_len(bitlen, b_init, l_init, n_fft_init);
    size_t in_bytes = in_limbs.size() * sizeof(uint64_t);
    if (ws.ensure_plan_and_buffers(n_fft_init, in_bytes) != 0) {
        return 4;
    }

    CUDA_CHECK_RET(cudaMemcpy(ws.d_pool, in_limbs.data(), in_bytes, cudaMemcpyHostToDevice), 4);

    int b_used = 15;
    uint64_t n_fft = 0ULL;
    int rc = ws.square_to_words(ws.d_pool, in_limbs.size(), bitlen, b_used, n_fft, out_max_roe);
    if (rc != 0) {
        return rc;
    }
    rc = ws.check_sticky_carry_error();
    if (rc != 0) {
        return rc;
    }

    uint64_t out_cap = (n_fft * static_cast<uint64_t>(b_used) + 63ULL) / 64ULL;
    uint64_t* d_out = reinterpret_cast<uint64_t*>(ws.d_fft_real);
    launch_pack_b_to_u64(reinterpret_cast<const uint64_t*>(ws.d_e), n_fft, b_used, d_out, out_cap);
    CUDA_CHECK_RET(cudaGetLastError(), 4);

    uint64_t norm_len = 0ULL;
    uint64_t top_limb = 0ULL;
    if (gpu_find_norm_len_and_top(d_out, out_cap, ws.d_u64_scalar, norm_len, top_limb) != 0) {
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
