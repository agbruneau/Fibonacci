#include "../include/primes_ntt.cuh"

#include <cuda_runtime.h>

#include <algorithm>
#include <cinttypes>
#include <cstdio>
#include <cstring>
#include <vector>

namespace fibcuda {

namespace {

constexpr int kUnpackBlockSize = 256;
constexpr uint64_t kColTileWidth = 16ULL;
constexpr uint32_t kColBlockRows = 16u;
constexpr uint32_t kColSmemStride = 17u;
constexpr uint32_t kRowColTileX = 32u;
constexpr uint32_t kRowColTileY = 8u;
constexpr uint32_t kRowColSmemStride = 33u;
constexpr uint32_t kRowContigThreads = 256u;

#define NTT_CUDA_CHECK_RET(expr, code)                                                             \
    do {                                                                                           \
        cudaError_t err__ = (expr);                                                                \
        if (err__ != cudaSuccess) {                                                                \
            std::fprintf(stderr, "fib_cuda: CUDA error at %s:%d: %s\n",                            \
                         __FILE__, __LINE__, cudaGetErrorString(err__));                           \
            return (code);                                                                         \
        }                                                                                          \
    } while (0)

__host__ __device__ __forceinline__ uint32_t bitrev_u32(uint32_t x, unsigned int bits) {
    if (bits == 0u) {
        return 0u;
    }
#ifdef __CUDA_ARCH__
    return __brev(x) >> (32u - bits);
#else
    uint32_t r = 0u;
    for (unsigned int i = 0u; i < bits; ++i) {
        r = (r << 1u) | (x & 1u);
        x >>= 1u;
    }
    return r;
#endif
}

__host__ __device__ __forceinline__ uint64_t tw_lookup(
    const uint64_t* tw, uint64_t half_n2, uint64_t exp_mod_n2, uint64_t mod, bool inverse) {
    if (exp_mod_n2 == 0ULL) {
        return 1ULL;
    }
    uint64_t n2 = half_n2 << 1;
    uint64_t e = exp_mod_n2 % n2;
    if (e == 0ULL) {
        return 1ULL;
    }
    if (inverse) {
        e = n2 - e;
    }
    if (e < half_n2) {
        return tw[e];
    }
    uint64_t v = tw[e - half_n2];
    return (v == 0ULL) ? 0ULL : (mod - v);
}

__host__ __device__ __forceinline__ uint64_t extract_word48(
    const uint64_t* limbs, size_t num_limbs, uint64_t word_idx) {
    auto limb_at = [&](size_t idx) -> uint64_t {
        return (idx < num_limbs) ? limbs[idx] : 0ULL;
    };
    uint64_t q = word_idx >> 2;
    uint64_t r = word_idx & 3ULL;
    size_t j = static_cast<size_t>(q * 3ULL);
    switch (r) {
    case 0ULL:
        return limb_at(j) & NTT_WORD_MASK;
    case 1ULL:
        return ((limb_at(j) >> 48) | (limb_at(j + 1) << 16)) & NTT_WORD_MASK;
    case 2ULL:
        return ((limb_at(j + 1) >> 32) | (limb_at(j + 2) << 32)) & NTT_WORD_MASK;
    default:
        return (limb_at(j + 2) >> 16) & NTT_WORD_MASK;
    }
}

__global__ void k_unpack_64to48(const uint64_t* d_limbs, size_t num_limbs,
                                uint64_t l_words, uint64_t n_fft, uint64_t* d_out) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= n_fft) {
        return;
    }
    if (i >= l_words) {
        d_out[i] = 0ULL;
        return;
    }
    d_out[i] = extract_word48(d_limbs, num_limbs, i);
}

__device__ __forceinline__ void dev_smem_dit_1d(
    uint64_t* lane_base, uint32_t smem_stride,
    uint32_t len_m, uint32_t tid, uint32_t nthreads,
    const uint64_t* tw, uint64_t half_n2, uint64_t n2,
    int prime_idx, uint64_t mod, bool inverse) {
    const uint32_t num_pairs = len_m >> 1u;
    for (uint32_t stage_len = 2u; stage_len <= len_m; stage_len <<= 1u) {
        const uint32_t half = stage_len >> 1u;
        const uint64_t tw_step = n2 / static_cast<uint64_t>(stage_len);
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t j = b & (half - 1u);
            uint32_t base = (b - j) << 1u;
            uint32_t i0 = base + j;
            uint32_t i1 = i0 + half;
            uint64_t w = tw_lookup(tw, half_n2, static_cast<uint64_t>(j) * tw_step, mod, inverse);
            uint64_t u = lane_base[i0 * smem_stride];
            uint64_t v = ntt_mulmod(lane_base[i1 * smem_stride], w, prime_idx);
            lane_base[i0 * smem_stride] = ntt_addmod(u, v, mod);
            lane_base[i1 * smem_stride] = ntt_submod(u, v, mod);
        }
        __syncthreads();
    }
}

__global__ void k_ntt_col_sub(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint32_t len_m, unsigned int log2_m, uint64_t elem_stride,
    uint64_t group_stride, uint64_t num_col_tiles,
    bool apply_col_twiddle, uint64_t col_tw_ratio,
    bool apply_scale, uint64_t scale_val,
    int prime_idx, uint64_t mod, bool inverse) {
    __shared__ uint64_t smem[256u * kColSmemStride];

    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint64_t tile_idx = bid % num_col_tiles;
    const uint64_t group_idx = bid / num_col_tiles;
    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;

    const uint64_t col = tile_idx * kColTileWidth + tx;
    const bool active_col = (col < n2);
    const uint64_t base_offset = group_idx * group_stride + col;

    for (uint32_t r = ty; r < len_m; r += kColBlockRows) {
        uint64_t val = active_col ? buf[base_offset + static_cast<uint64_t>(r) * elem_stride] : 0ULL;
        if (!inverse && apply_col_twiddle && active_col) {
            uint64_t exp = (group_idx * static_cast<uint64_t>(r)) * col_tw_ratio;
            uint64_t w = tw_lookup(tw, half_n2, exp, mod, false);
            val = ntt_mulmod(val, w, prime_idx);
        }
        smem[bitrev_u32(r, log2_m) * kColSmemStride + tx] = val;
    }
    __syncthreads();

    dev_smem_dit_1d(&smem[tx], kColSmemStride, len_m, ty, kColBlockRows,
                    tw, half_n2, n2, prime_idx, mod, inverse);

    if (active_col) {
        for (uint32_t r = ty; r < len_m; r += kColBlockRows) {
            uint64_t val = smem[r * kColSmemStride + tx];
            if (inverse && apply_col_twiddle) {
                uint64_t exp = (group_idx * static_cast<uint64_t>(r)) * col_tw_ratio;
                uint64_t w = tw_lookup(tw, half_n2, exp, mod, true);
                val = ntt_mulmod(val, w, prime_idx);
            }
            if (apply_scale) {
                val = ntt_mulmod(val, scale_val, prime_idx);
            }
            buf[base_offset + static_cast<uint64_t>(r) * elem_stride] = val;
        }
    }
}

__host__ __device__ __forceinline__ void radix3_head_elem(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t m_row,
    uint64_t row, uint64_t j1,
    uint64_t omega_n, uint64_t omega_3, uint64_t omega_3_inv,
    int prime_idx, uint64_t mod) {
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = row * n2;

    uint64_t x0 = buf[row_base + j1];
    uint64_t x1 = buf[row_base + m_row + j1];
    uint64_t x2 = buf[row_base + 2ULL * m_row + j1];

    uint64_t w0 = ntt_powmod(omega_n, k1 * j1, prime_idx);
    uint64_t w_step = ntt_powmod(omega_n, k1 * m_row, prime_idx);
    uint64_t w1 = ntt_mulmod(w0, w_step, prime_idx);
    uint64_t w2 = ntt_mulmod(w1, w_step, prime_idx);
    x0 = ntt_mulmod(x0, w0, prime_idx);
    x1 = ntt_mulmod(x1, w1, prime_idx);
    x2 = ntt_mulmod(x2, w2, prime_idx);

    uint64_t y0 = ntt_addmod(x0, ntt_addmod(x1, x2, mod), mod);
    uint64_t y1 = ntt_addmod(x0, ntt_addmod(ntt_mulmod(x1, omega_3, prime_idx),
                                            ntt_mulmod(x2, omega_3_inv, prime_idx), mod), mod);
    uint64_t y2 = ntt_addmod(x0, ntt_addmod(ntt_mulmod(x1, omega_3_inv, prime_idx),
                                            ntt_mulmod(x2, omega_3, prime_idx), mod), mod);

    y1 = ntt_mulmod(y1, tw_lookup(tw, half_n2, j1, mod, false), prime_idx);
    y2 = ntt_mulmod(y2, tw_lookup(tw, half_n2, 2ULL * j1, mod, false), prime_idx);

    buf[row_base + j1] = y0;
    buf[row_base + m_row + j1] = y1;
    buf[row_base + 2ULL * m_row + j1] = y2;
}

__host__ __device__ __forceinline__ void radix3_tail_elem(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t m_row,
    uint64_t row, uint64_t j1,
    uint64_t omega_n_inv, uint64_t omega_3, uint64_t omega_3_inv,
    int prime_idx, uint64_t mod) {
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = row * n2;

    uint64_t y0 = buf[row_base + j1];
    uint64_t y1 = ntt_mulmod(buf[row_base + m_row + j1],
                             tw_lookup(tw, half_n2, j1, mod, true), prime_idx);
    uint64_t y2 = ntt_mulmod(buf[row_base + 2ULL * m_row + j1],
                             tw_lookup(tw, half_n2, 2ULL * j1, mod, true), prime_idx);

    uint64_t x0 = ntt_addmod(y0, ntt_addmod(y1, y2, mod), mod);
    uint64_t x1 = ntt_addmod(y0, ntt_addmod(ntt_mulmod(y1, omega_3_inv, prime_idx),
                                            ntt_mulmod(y2, omega_3, prime_idx), mod), mod);
    uint64_t x2 = ntt_addmod(y0, ntt_addmod(ntt_mulmod(y1, omega_3, prime_idx),
                                            ntt_mulmod(y2, omega_3_inv, prime_idx), mod), mod);

    uint64_t w0 = ntt_powmod(omega_n_inv, k1 * j1, prime_idx);
    uint64_t w_step = ntt_powmod(omega_n_inv, k1 * m_row, prime_idx);
    uint64_t w1 = ntt_mulmod(w0, w_step, prime_idx);
    uint64_t w2 = ntt_mulmod(w1, w_step, prime_idx);

    buf[row_base + j1] = ntt_mulmod(x0, w0, prime_idx);
    buf[row_base + m_row + j1] = ntt_mulmod(x1, w1, prime_idx);
    buf[row_base + 2ULL * m_row + j1] = ntt_mulmod(x2, w2, prime_idx);
}

__global__ void k_ntt_row_radix3_head(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t n1, uint64_t m_row,
    uint64_t omega_n, int prime_idx, uint64_t mod) {
    uint64_t tid = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    uint64_t total = n1 * m_row;
    if (tid >= total) {
        return;
    }
    uint64_t row = tid / m_row;
    uint64_t j1 = tid % m_row;
    radix3_head_elem(buf, tw, n2, half_n2, c1, c2, m_row, row, j1,
                     omega_n, ntt_cube_root_of(prime_idx, false),
                     ntt_cube_root_of(prime_idx, true), prime_idx, mod);
}

__global__ void k_ntt_row_radix3_tail(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t n1, uint64_t m_row,
    uint64_t omega_n_inv, int prime_idx, uint64_t mod) {
    uint64_t tid = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    uint64_t total = n1 * m_row;
    if (tid >= total) {
        return;
    }
    uint64_t row = tid / m_row;
    uint64_t j1 = tid % m_row;
    radix3_tail_elem(buf, tw, n2, half_n2, c1, c2, m_row, row, j1,
                     omega_n_inv, ntt_cube_root_of(prime_idx, false),
                     ntt_cube_root_of(prime_idx, true), prime_idx, mod);
}

__global__ void k_ntt_row_col(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t r0, uint64_t m_row,
    uint32_t r1, unsigned int log2_r1, uint64_t r2,
    uint64_t omega_n, uint64_t omega_n_inv,
    int prime_idx, uint64_t mod, bool inverse) {
    __shared__ uint64_t smem[64u * kRowColSmemStride];

    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint64_t num_x_tiles = r2 / kRowColTileX;
    const uint64_t tile_x = bid % num_x_tiles;
    const uint64_t sub_row = bid / num_x_tiles;
    const uint64_t row = sub_row / r0;
    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;

    const uint64_t j2 = tile_x * kRowColTileX + tx;
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = sub_row * m_row;
    const bool apply_step2 = (r0 == 1ULL);

    uint64_t w = 1ULL;
    uint64_t w_step = 1ULL;
    if (!inverse && apply_step2) {
        w = ntt_powmod(omega_n, k1 * (static_cast<uint64_t>(ty) * r2 + j2), prime_idx);
        w_step = ntt_powmod(omega_n, k1 * (static_cast<uint64_t>(kRowColTileY) * r2), prime_idx);
    }

    for (uint32_t j1 = ty; j1 < r1; j1 += kRowColTileY) {
        uint64_t val = buf[row_base + static_cast<uint64_t>(j1) * r2 + j2];
        if (!inverse && apply_step2) {
            val = ntt_mulmod(val, w, prime_idx);
            w = ntt_mulmod(w, w_step, prime_idx);
        }
        smem[bitrev_u32(j1, log2_r1) * kRowColSmemStride + tx] = val;
    }
    __syncthreads();

    dev_smem_dit_1d(&smem[tx], kRowColSmemStride, r1, ty, kRowColTileY,
                    tw, half_n2, n2, prime_idx, mod, inverse);

    if (inverse && apply_step2) {
        w = ntt_powmod(omega_n_inv, k1 * (static_cast<uint64_t>(ty) * r2 + j2), prime_idx);
        w_step = ntt_powmod(omega_n_inv, k1 * (static_cast<uint64_t>(kRowColTileY) * r2), prime_idx);
    }
    for (uint32_t j1 = ty; j1 < r1; j1 += kRowColTileY) {
        uint64_t val = smem[j1 * kRowColSmemStride + tx];
        if (inverse && apply_step2) {
            val = ntt_mulmod(val, w, prime_idx);
            w = ntt_mulmod(w, w_step, prime_idx);
        }
        buf[row_base + static_cast<uint64_t>(j1) * r2 + j2] = val;
    }
}

__global__ void k_ntt_row_contig(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t r0, uint64_t m_row,
    uint64_t r1, uint32_t r2, unsigned int log2_r2,
    uint64_t omega_n, uint64_t omega_n_inv,
    bool fuse_square, uint64_t n_inv,
    int prime_idx, uint64_t mod, bool inverse) {
    __shared__ uint64_t smem[1024];

    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint64_t sub_row = bid / r1;
    const uint64_t row = sub_row / r0;
    const uint64_t k2a = bid % r1;
    const uint32_t tx = threadIdx.x;
    uint64_t* base_ptr = buf + sub_row * m_row + k2a * static_cast<uint64_t>(r2);

    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));

    for (uint32_t j2 = tx; j2 < r2; j2 += kRowContigThreads) {
        uint64_t val = base_ptr[j2];
        if (!inverse) {
            if (r1 == 1ULL) {
                if (r0 == 1ULL) {
                    uint64_t w = ntt_powmod(omega_n, k1 * static_cast<uint64_t>(j2), prime_idx);
                    val = ntt_mulmod(val, w, prime_idx);
                }
            } else {
                uint64_t w = tw_lookup(tw, half_n2, r0 * k2a * static_cast<uint64_t>(j2), mod, false);
                val = ntt_mulmod(val, w, prime_idx);
            }
        }
        smem[bitrev_u32(j2, log2_r2)] = val;
    }
    __syncthreads();

    dev_smem_dit_1d(smem, 1u, r2, tx, kRowContigThreads,
                    tw, half_n2, n2, prime_idx, mod, inverse);

    for (uint32_t j2 = tx; j2 < r2; j2 += kRowContigThreads) {
        uint64_t val = smem[j2];
        if (!inverse && fuse_square) {
            val = ntt_mulmod(val, val, prime_idx);
            val = ntt_mulmod(val, n_inv, prime_idx);
        }
        if (inverse) {
            if (r1 == 1ULL) {
                if (r0 == 1ULL) {
                    uint64_t w = ntt_powmod(omega_n_inv, k1 * static_cast<uint64_t>(j2), prime_idx);
                    val = ntt_mulmod(val, w, prime_idx);
                }
            } else {
                uint64_t w = tw_lookup(tw, half_n2, r0 * k2a * static_cast<uint64_t>(j2), mod, true);
                val = ntt_mulmod(val, w, prime_idx);
            }
        }
        base_ptr[j2] = val;
    }
}

void host_dit_1d(uint64_t* x, uint64_t stride, uint64_t len_m,
                 const uint64_t* tw, uint64_t half_n2, uint64_t n2,
                 int prime_idx, uint64_t mod, bool inverse) {
    unsigned int log2_m = ntt_ctz_u64(len_m);
    for (uint32_t i = 0u; i < static_cast<uint32_t>(len_m); ++i) {
        uint32_t j = bitrev_u32(i, log2_m);
        if (i < j) {
            std::swap(x[static_cast<uint64_t>(i) * stride], x[static_cast<uint64_t>(j) * stride]);
        }
    }
    for (uint64_t stage_len = 2ULL; stage_len <= len_m; stage_len <<= 1) {
        uint64_t half = stage_len >> 1;
        uint64_t tw_step = n2 / stage_len;
        for (uint64_t base = 0ULL; base < len_m; base += stage_len) {
            for (uint64_t j = 0ULL; j < half; ++j) {
                uint64_t w = tw_lookup(tw, half_n2, j * tw_step, mod, inverse);
                uint64_t u = x[(base + j) * stride];
                uint64_t v = ntt_mulmod(x[(base + j + half) * stride], w, prime_idx);
                x[(base + j) * stride] = ntt_addmod(u, v, mod);
                x[(base + j + half) * stride] = ntt_submod(u, v, mod);
            }
        }
    }
}

void build_host_twiddles(uint64_t n2, int prime_idx, std::vector<uint64_t>& tw) {
    uint64_t half = n2 >> 1;
    tw.resize(static_cast<size_t>(half));
    uint64_t w = ntt_root_for_size(n2, prime_idx, false);
    tw[0] = 1ULL;
    for (uint64_t i = 1ULL; i < half; ++i) {
        tw[static_cast<size_t>(i)] = ntt_mulmod(tw[static_cast<size_t>(i - 1ULL)], w, prime_idx);
    }
}

void decompose_plan_axes(uint64_t n, uint64_t& n1, uint64_t& n2,
                         uint64_t& c1, uint64_t& c2,
                         uint64_t& r0, uint64_t& m_row,
                         uint64_t& r1, uint64_t& r2) {
    ntt_4step_dims(n, n1, n2);
    if (n1 <= 256ULL) {
        c1 = 1ULL;
        c2 = n1;
    } else {
        c2 = 256ULL;
        c1 = n1 / c2;
    }
    r0 = ((n % 3ULL) == 0ULL) ? 3ULL : 1ULL;
    m_row = n2 / r0;
    if (m_row <= 1024ULL) {
        r1 = 1ULL;
        r2 = m_row;
    } else {
        r2 = 1024ULL;
        r1 = m_row / r2;
    }
}

} // namespace

int ntt_plan_init(NttPlan& plan, uint64_t n) {
    ntt_plan_destroy(plan);
    if (!ntt_is_valid_len(n)) {
        std::fprintf(stderr, "fib_cuda: unsupported NTT transform length %" PRIu64 "\n", n);
        return 4;
    }
    plan.n = n;
    decompose_plan_axes(n, plan.n1, plan.n2, plan.c1, plan.c2, plan.r0, plan.m_row, plan.r1, plan.r2);

    for (int p = 0; p < 2; ++p) {
        uint64_t mod = ntt_prime_of(p);
        plan.omega_n[p] = ntt_root_for_size(n, p, false);
        plan.omega_n_inv[p] = ntt_root_for_size(n, p, true);
        plan.n_inv[p] = ntt_powmod(n, mod - 2ULL, p);

        std::vector<uint64_t> tw;
        build_host_twiddles(plan.n2, p, tw);
        size_t bytes = tw.size() * sizeof(uint64_t);
        if (cudaMalloc(&plan.d_twiddles[p], bytes) != cudaSuccess) {
            ntt_plan_destroy(plan);
            std::fprintf(stderr, "fib_cuda: failed to allocate NTT twiddle buffer (%zu bytes)\n", bytes);
            return 4;
        }
        if (cudaMemcpy(plan.d_twiddles[p], tw.data(), bytes, cudaMemcpyHostToDevice) != cudaSuccess) {
            ntt_plan_destroy(plan);
            std::fprintf(stderr, "fib_cuda: failed to upload NTT twiddle buffer\n");
            return 4;
        }
    }
    plan.twiddle_bytes = ntt_twiddle_bytes(n);
    return 0;
}

void ntt_plan_destroy(NttPlan& plan) {
    for (int p = 0; p < 2; ++p) {
        if (plan.d_twiddles[p] != nullptr) {
            cudaFree(plan.d_twiddles[p]);
            plan.d_twiddles[p] = nullptr;
        }
    }
    plan.n = 0ULL;
    plan.n1 = 0ULL;
    plan.n2 = 0ULL;
    plan.c1 = 1ULL;
    plan.c2 = 0ULL;
    plan.r0 = 1ULL;
    plan.m_row = 0ULL;
    plan.r1 = 1ULL;
    plan.r2 = 0ULL;
    plan.twiddle_bytes = 0ULL;
}

int ntt_unpack_64to48_gpu(const uint64_t* d_limbs, size_t num_limbs,
                          uint64_t bitlen, uint64_t n_fft, uint64_t* d_buf) {
    if (n_fft == 0ULL || d_buf == nullptr) {
        return 4;
    }
    uint64_t l_words = ntt_num_words_48(bitlen);
    if (l_words > n_fft) {
        return 4;
    }
    uint64_t grid = (n_fft + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                    static_cast<uint64_t>(kUnpackBlockSize);
    k_unpack_64to48<<<grid, kUnpackBlockSize>>>(d_limbs, num_limbs, l_words, n_fft, d_buf);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    return 0;
}

int ntt_4step_forward_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool fuse_square) {
    if (plan.n == 0ULL || d_buf == nullptr || (prime_idx != 0 && prime_idx != 1) ||
        plan.d_twiddles[prime_idx] == nullptr) {
        return 4;
    }
    const uint64_t mod = ntt_prime_of(prime_idx);
    const uint64_t* d_tw = plan.d_twiddles[prime_idx];
    const uint64_t half_n2 = plan.n2 >> 1;
    const uint64_t num_col_tiles = (plan.n2 + kColTileWidth - 1ULL) / kColTileWidth;
    const dim3 col_block(static_cast<unsigned int>(kColTileWidth), kColBlockRows);

    // Step 1: Column NTTs (N1 along stride N2).
    if (plan.c1 > 1ULL) {
        uint64_t grid_1a = plan.c2 * num_col_tiles;
        k_ntt_col_sub<<<grid_1a, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
            plan.c2 * plan.n2, plan.n2, num_col_tiles,
            false, 1ULL, false, 1ULL,
            prime_idx, mod, false);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        uint64_t grid_1b = plan.c1 * num_col_tiles;
        k_ntt_col_sub<<<grid_1b, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, num_col_tiles,
            true, plan.n2 / plan.n1, false, 1ULL,
            prime_idx, mod, false);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        k_ntt_col_sub<<<num_col_tiles, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, 0ULL, num_col_tiles,
            false, 1ULL, false, 1ULL,
            prime_idx, mod, false);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Step 2 + 3: Optional radix-3 head + inter-axis twiddles + Row NTTs + optional fused squaring.
    if (plan.r0 == 3ULL) {
        uint64_t total_r3 = plan.n1 * plan.m_row;
        uint64_t grid_r3 = (total_r3 + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        k_ntt_row_radix3_head<<<grid_r3, kUnpackBlockSize>>>(
            d_buf, d_tw, plan.n2, half_n2,
            plan.c1, plan.c2, plan.n1, plan.m_row,
            plan.omega_n[prime_idx], prime_idx, mod);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r1 > 1ULL) {
        uint64_t grid_3a = plan.n1 * plan.r0 * (plan.r2 / kRowColTileX);
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        k_ntt_row_col<<<grid_3a, rowcol_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            plan.c1, plan.c2, plan.r0, plan.m_row,
            static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2,
            plan.omega_n[prime_idx], plan.omega_n_inv[prime_idx],
            prime_idx, mod, false);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    uint64_t grid_3b = plan.n1 * plan.r0 * plan.r1;
    k_ntt_row_contig<<<grid_3b, kRowContigThreads>>>(
        d_buf, d_tw, plan.n2, half_n2,
        plan.c1, plan.c2, plan.r0, plan.m_row,
        plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2),
        plan.omega_n[prime_idx], plan.omega_n_inv[prime_idx],
        fuse_square, plan.n_inv[prime_idx],
        prime_idx, mod, false);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    return 0;
}

int ntt_4step_inverse_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool scale_by_n_inv) {
    if (plan.n == 0ULL || d_buf == nullptr || (prime_idx != 0 && prime_idx != 1) ||
        plan.d_twiddles[prime_idx] == nullptr) {
        return 4;
    }
    const uint64_t mod = ntt_prime_of(prime_idx);
    const uint64_t* d_tw = plan.d_twiddles[prime_idx];
    const uint64_t half_n2 = plan.n2 >> 1;
    const uint64_t num_col_tiles = (plan.n2 + kColTileWidth - 1ULL) / kColTileWidth;
    const dim3 col_block(static_cast<unsigned int>(kColTileWidth), kColBlockRows);

    // Step 3^-1 + 2^-1: Inverse Row NTTs + inverse inter-axis twiddles + optional radix-3 tail.
    uint64_t grid_3b = plan.n1 * plan.r0 * plan.r1;
    k_ntt_row_contig<<<grid_3b, kRowContigThreads>>>(
        d_buf, d_tw, plan.n2, half_n2,
        plan.c1, plan.c2, plan.r0, plan.m_row,
        plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2),
        plan.omega_n[prime_idx], plan.omega_n_inv[prime_idx],
        false, plan.n_inv[prime_idx],
        prime_idx, mod, true);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

    if (plan.r1 > 1ULL) {
        uint64_t grid_3a = plan.n1 * plan.r0 * (plan.r2 / kRowColTileX);
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        k_ntt_row_col<<<grid_3a, rowcol_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            plan.c1, plan.c2, plan.r0, plan.m_row,
            static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2,
            plan.omega_n[prime_idx], plan.omega_n_inv[prime_idx],
            prime_idx, mod, true);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r0 == 3ULL) {
        uint64_t total_r3 = plan.n1 * plan.m_row;
        uint64_t grid_r3 = (total_r3 + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        k_ntt_row_radix3_tail<<<grid_r3, kUnpackBlockSize>>>(
            d_buf, d_tw, plan.n2, half_n2,
            plan.c1, plan.c2, plan.n1, plan.m_row,
            plan.omega_n_inv[prime_idx], prime_idx, mod);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Step 1^-1: Inverse Column NTTs (+ optional 1/N scaling).
    if (plan.c1 > 1ULL) {
        uint64_t grid_1b = plan.c1 * num_col_tiles;
        k_ntt_col_sub<<<grid_1b, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, num_col_tiles,
            true, plan.n2 / plan.n1, false, 1ULL,
            prime_idx, mod, true);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        uint64_t grid_1a = plan.c2 * num_col_tiles;
        k_ntt_col_sub<<<grid_1a, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
            plan.c2 * plan.n2, plan.n2, num_col_tiles,
            false, 1ULL, scale_by_n_inv, plan.n_inv[prime_idx],
            prime_idx, mod, true);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        k_ntt_col_sub<<<num_col_tiles, col_block>>>(
            d_buf, d_tw, plan.n2, half_n2,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, 0ULL, num_col_tiles,
            false, 1ULL, scale_by_n_inv, plan.n_inv[prime_idx],
            prime_idx, mod, true);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }
    return 0;
}

void ntt_unpack_64to48_host(const uint64_t* limbs, size_t num_limbs,
                            uint64_t bitlen, uint64_t n_fft, uint64_t* out_words) {
    uint64_t l_words = ntt_num_words_48(bitlen);
    for (uint64_t i = 0ULL; i < n_fft; ++i) {
        out_words[i] = (i < l_words) ? extract_word48(limbs, num_limbs, i) : 0ULL;
    }
}

void ntt_pack_48to64_host(const uint64_t* words, size_t n_words, std::vector<uint64_t>& limbs) {
    if (n_words == 0) {
        limbs.clear();
        return;
    }
    uint64_t total_bits = static_cast<uint64_t>(n_words) * static_cast<uint64_t>(NTT_WORD_BITS);
    size_t n_limbs = static_cast<size_t>((total_bits - 1ULL) / 64ULL + 1ULL);
    limbs.assign(n_limbs, 0ULL);

    auto word_at = [&](size_t idx) -> uint64_t {
        return (idx < n_words) ? (words[idx] & NTT_WORD_MASK) : 0ULL;
    };
    for (size_t m = 0; m < n_limbs; ++m) {
        size_t q = m / 3;
        size_t s = m % 3;
        size_t w = q * 4;
        uint64_t val = 0ULL;
        if (s == 0) {
            val = word_at(w) | (word_at(w + 1) << 48);
        } else if (s == 1) {
            val = (word_at(w + 1) >> 16) | (word_at(w + 2) << 32);
        } else {
            val = (word_at(w + 2) >> 32) | (word_at(w + 3) << 16);
        }
        limbs[m] = val;
    }
    while (!limbs.empty() && limbs.back() == 0ULL) {
        limbs.pop_back();
    }
}

void ntt_4step_forward_host(uint64_t* buf, uint64_t n, int prime_idx, bool fuse_square) {
    uint64_t n1 = 0ULL, n2 = 0ULL, c1 = 1ULL, c2 = 0ULL, r0 = 1ULL, m_row = 0ULL, r1 = 1ULL, r2 = 0ULL;
    decompose_plan_axes(n, n1, n2, c1, c2, r0, m_row, r1, r2);
    const uint64_t mod = ntt_prime_of(prime_idx);
    const uint64_t half_n2 = n2 >> 1;
    const uint64_t omega_n = ntt_root_for_size(n, prime_idx, false);
    const uint64_t omega_3 = ntt_cube_root_of(prime_idx, false);
    const uint64_t omega_3_inv = ntt_cube_root_of(prime_idx, true);
    const uint64_t n_inv = ntt_powmod(n, mod - 2ULL, prime_idx);
    std::vector<uint64_t> tw;
    build_host_twiddles(n2, prime_idx, tw);

    // Step 1: Column NTTs.
    if (c1 > 1ULL) {
        uint64_t col_tw_ratio = n2 / n1;
        for (uint64_t r2_idx = 0ULL; r2_idx < c2; ++r2_idx) {
            for (uint64_t col = 0ULL; col < n2; ++col) {
                host_dit_1d(buf + r2_idx * n2 + col, c2 * n2, c1,
                            tw.data(), half_n2, n2, prime_idx, mod, false);
            }
        }
        for (uint64_t k1a = 0ULL; k1a < c1; ++k1a) {
            for (uint64_t col = 0ULL; col < n2; ++col) {
                uint64_t base = k1a * c2 * n2 + col;
                for (uint64_t r2_idx = 0ULL; r2_idx < c2; ++r2_idx) {
                    uint64_t w = tw_lookup(tw.data(), half_n2, (k1a * r2_idx) * col_tw_ratio, mod, false);
                    buf[base + r2_idx * n2] = ntt_mulmod(buf[base + r2_idx * n2], w, prime_idx);
                }
                host_dit_1d(buf + base, n2, c2, tw.data(), half_n2, n2, prime_idx, mod, false);
            }
        }
    } else {
        for (uint64_t col = 0ULL; col < n2; ++col) {
            host_dit_1d(buf + col, n2, c2, tw.data(), half_n2, n2, prime_idx, mod, false);
        }
    }

    // Step 2 + 3: Optional radix-3 head + inter-axis twiddles + Row NTTs + optional fused squaring.
    for (uint64_t row = 0ULL; row < n1; ++row) {
        uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
        uint64_t* row_ptr = buf + row * n2;
        if (r0 == 3ULL) {
            for (uint64_t j1 = 0ULL; j1 < m_row; ++j1) {
                radix3_head_elem(buf, tw.data(), n2, half_n2, c1, c2, m_row, row, j1,
                                 omega_n, omega_3, omega_3_inv, prime_idx, mod);
            }
        } else {
            uint64_t w_row = 1ULL;
            uint64_t w_step = ntt_powmod(omega_n, k1, prime_idx);
            for (uint64_t j = 0ULL; j < n2; ++j) {
                row_ptr[j] = ntt_mulmod(row_ptr[j], w_row, prime_idx);
                w_row = ntt_mulmod(w_row, w_step, prime_idx);
            }
        }

        for (uint64_t k0 = 0ULL; k0 < r0; ++k0) {
            uint64_t* sub_ptr = row_ptr + k0 * m_row;
            if (r1 > 1ULL) {
                for (uint64_t j2 = 0ULL; j2 < r2; ++j2) {
                    host_dit_1d(sub_ptr + j2, r2, r1, tw.data(), half_n2, n2, prime_idx, mod, false);
                }
                for (uint64_t k2a = 0ULL; k2a < r1; ++k2a) {
                    uint64_t* seg = sub_ptr + k2a * r2;
                    for (uint64_t j2 = 0ULL; j2 < r2; ++j2) {
                        uint64_t w = tw_lookup(tw.data(), half_n2, r0 * k2a * j2, mod, false);
                        seg[j2] = ntt_mulmod(seg[j2], w, prime_idx);
                    }
                    host_dit_1d(seg, 1ULL, r2, tw.data(), half_n2, n2, prime_idx, mod, false);
                }
            } else {
                host_dit_1d(sub_ptr, 1ULL, r2, tw.data(), half_n2, n2, prime_idx, mod, false);
            }
        }

        if (fuse_square) {
            for (uint64_t j = 0ULL; j < n2; ++j) {
                uint64_t v = ntt_mulmod(row_ptr[j], row_ptr[j], prime_idx);
                row_ptr[j] = ntt_mulmod(v, n_inv, prime_idx);
            }
        }
    }
}

void ntt_4step_inverse_host(uint64_t* buf, uint64_t n, int prime_idx, bool scale_by_n_inv) {
    uint64_t n1 = 0ULL, n2 = 0ULL, c1 = 1ULL, c2 = 0ULL, r0 = 1ULL, m_row = 0ULL, r1 = 1ULL, r2 = 0ULL;
    decompose_plan_axes(n, n1, n2, c1, c2, r0, m_row, r1, r2);
    const uint64_t mod = ntt_prime_of(prime_idx);
    const uint64_t half_n2 = n2 >> 1;
    const uint64_t omega_n_inv = ntt_root_for_size(n, prime_idx, true);
    const uint64_t omega_3 = ntt_cube_root_of(prime_idx, false);
    const uint64_t omega_3_inv = ntt_cube_root_of(prime_idx, true);
    const uint64_t n_inv = ntt_powmod(n, mod - 2ULL, prime_idx);
    std::vector<uint64_t> tw;
    build_host_twiddles(n2, prime_idx, tw);

    // Step 3^-1 + 2^-1: Inverse Row NTTs + inverse inter-axis twiddles + optional radix-3 tail.
    for (uint64_t row = 0ULL; row < n1; ++row) {
        uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
        uint64_t* row_ptr = buf + row * n2;
        for (uint64_t k0 = 0ULL; k0 < r0; ++k0) {
            uint64_t* sub_ptr = row_ptr + k0 * m_row;
            if (r1 > 1ULL) {
                for (uint64_t k2a = 0ULL; k2a < r1; ++k2a) {
                    uint64_t* seg = sub_ptr + k2a * r2;
                    host_dit_1d(seg, 1ULL, r2, tw.data(), half_n2, n2, prime_idx, mod, true);
                    for (uint64_t j2 = 0ULL; j2 < r2; ++j2) {
                        uint64_t w = tw_lookup(tw.data(), half_n2, r0 * k2a * j2, mod, true);
                        seg[j2] = ntt_mulmod(seg[j2], w, prime_idx);
                    }
                }
                for (uint64_t j2 = 0ULL; j2 < r2; ++j2) {
                    host_dit_1d(sub_ptr + j2, r2, r1, tw.data(), half_n2, n2, prime_idx, mod, true);
                }
            } else {
                host_dit_1d(sub_ptr, 1ULL, r2, tw.data(), half_n2, n2, prime_idx, mod, true);
            }
        }

        if (r0 == 3ULL) {
            for (uint64_t j1 = 0ULL; j1 < m_row; ++j1) {
                radix3_tail_elem(buf, tw.data(), n2, half_n2, c1, c2, m_row, row, j1,
                                 omega_n_inv, omega_3, omega_3_inv, prime_idx, mod);
            }
        } else {
            uint64_t w_row = 1ULL;
            uint64_t w_step = ntt_powmod(omega_n_inv, k1, prime_idx);
            for (uint64_t j = 0ULL; j < n2; ++j) {
                row_ptr[j] = ntt_mulmod(row_ptr[j], w_row, prime_idx);
                w_row = ntt_mulmod(w_row, w_step, prime_idx);
            }
        }
    }

    // Step 1^-1: Inverse Column NTTs (+ optional 1/N scaling).
    if (c1 > 1ULL) {
        uint64_t col_tw_ratio = n2 / n1;
        for (uint64_t k1a = 0ULL; k1a < c1; ++k1a) {
            for (uint64_t col = 0ULL; col < n2; ++col) {
                uint64_t base = k1a * c2 * n2 + col;
                host_dit_1d(buf + base, n2, c2, tw.data(), half_n2, n2, prime_idx, mod, true);
                for (uint64_t r2_idx = 0ULL; r2_idx < c2; ++r2_idx) {
                    uint64_t w = tw_lookup(tw.data(), half_n2, (k1a * r2_idx) * col_tw_ratio, mod, true);
                    buf[base + r2_idx * n2] = ntt_mulmod(buf[base + r2_idx * n2], w, prime_idx);
                }
            }
        }
        for (uint64_t r2_idx = 0ULL; r2_idx < c2; ++r2_idx) {
            for (uint64_t col = 0ULL; col < n2; ++col) {
                host_dit_1d(buf + r2_idx * n2 + col, c2 * n2, c1,
                            tw.data(), half_n2, n2, prime_idx, mod, true);
            }
        }
    } else {
        for (uint64_t col = 0ULL; col < n2; ++col) {
            host_dit_1d(buf + col, n2, c2, tw.data(), half_n2, n2, prime_idx, mod, true);
        }
    }

    if (scale_by_n_inv) {
        for (uint64_t i = 0ULL; i < n; ++i) {
            buf[i] = ntt_mulmod(buf[i], n_inv, prime_idx);
        }
    }
}

} // namespace fibcuda
