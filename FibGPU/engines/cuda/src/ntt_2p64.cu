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

// 32 KiB constant memory: base-256 powers of omega_n and omega_n_inv for both primes.
// Layout: [prime_idx 0..1][inverse 0..1][byte 0..3][val 0..255].
__constant__ uint64_t c_omega_pow[2][2][4][256];

uint64_t g_const_cached_n = 0ULL;
uint64_t g_const_cached_omega[2] = {0ULL, 0ULL};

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

// Bank-conflict-free index mapping for contiguous 1D shared memory (adds 1 uint64 pad every 32 elements).
__device__ __forceinline__ uint32_t smem_contig_idx(uint32_t idx) {
    return idx + (idx >> 5u);
}

// O(1) omega_n^e lookup using 4x256 base-256 constant memory tables (e < N <= 3*2^30 < 2^32).
template <int PrimeIdx, bool Inverse>
__device__ __forceinline__ uint64_t dev_omega_pow(uint32_t e) {
    constexpr int Inv = Inverse ? 1 : 0;
    uint64_t w0 = c_omega_pow[PrimeIdx][Inv][0][e & 0xffu];
    uint32_t e1 = e >> 8u;
    if (e1 == 0u) {
        return w0;
    }
    uint64_t w1 = c_omega_pow[PrimeIdx][Inv][1][e1 & 0xffu];
    uint64_t r = ntt_mulmod_t<PrimeIdx>(w0, w1);
    uint32_t e2 = e1 >> 8u;
    if (e2 == 0u) {
        return r;
    }
    uint64_t w2 = c_omega_pow[PrimeIdx][Inv][2][e2 & 0xffu];
    uint32_t e3 = e2 >> 8u;
    if (e3 == 0u) {
        return ntt_mulmod_t<PrimeIdx>(r, w2);
    }
    uint64_t w3 = c_omega_pow[PrimeIdx][Inv][3][e3];
    return ntt_mulmod_t<PrimeIdx>(r, ntt_mulmod_t<PrimeIdx>(w2, w3));
}

// Fast lookup when caller guarantees 0 <= e < half_n2 (always true inside 1D butterflies).
template <int PrimeIdx, bool Inverse>
__device__ __forceinline__ uint64_t dev_tw_half(const uint64_t* tw, uint64_t half_n2, uint64_t e) {
    constexpr uint64_t Mod = ntt_prime_t<PrimeIdx>();
    if constexpr (!Inverse) {
        return tw[e];
    } else {
        return (e == 0ULL) ? 1ULL : (Mod - tw[half_n2 - e]);
    }
}

// Fast lookup when caller guarantees 0 <= e < n2 (no 64-bit modulo).
template <int PrimeIdx, bool Inverse>
__device__ __forceinline__ uint64_t dev_tw_reduced(const uint64_t* tw, uint64_t half_n2, uint64_t e) {
    constexpr uint64_t Mod = ntt_prime_t<PrimeIdx>();
    if (e == 0ULL) {
        return 1ULL;
    }
    if constexpr (Inverse) {
        e = (half_n2 << 1) - e;
    }
    if (e < half_n2) {
        return tw[e];
    }
    return Mod - tw[e - half_n2];
}

// Host-side general tw_lookup (retained for reference host NTT).
inline uint64_t tw_lookup_host(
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

inline uint64_t extract_word48_host(const uint64_t* limbs, size_t num_limbs, uint64_t word_idx) {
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

// 1 thread per 4-word / 3-limb group: each input limb read once, zero switch divergence.
template <bool DualOut>
__global__ void k_unpack_64to48_group(const uint64_t* __restrict__ d_limbs, size_t num_limbs,
                                      uint64_t l_words, uint64_t n_fft,
                                      uint64_t* __restrict__ d_out1,
                                      uint64_t* __restrict__ d_out2) {
    uint64_t q = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    uint64_t w_base = q << 2;
    if (w_base >= n_fft) {
        return;
    }

    uint64_t w0 = 0ULL;
    uint64_t w1 = 0ULL;
    uint64_t w2 = 0ULL;
    uint64_t w3 = 0ULL;

    if (w_base < l_words) {
        size_t j = static_cast<size_t>(q * 3ULL);
        uint64_t l0 = (j < num_limbs) ? d_limbs[j] : 0ULL;
        uint64_t l1 = (j + 1u < num_limbs) ? d_limbs[j + 1u] : 0ULL;
        uint64_t l2 = (j + 2u < num_limbs) ? d_limbs[j + 2u] : 0ULL;

        w0 = l0 & NTT_WORD_MASK;
        if (w_base + 1ULL < l_words) {
            w1 = ((l0 >> 48) | (l1 << 16)) & NTT_WORD_MASK;
        }
        if (w_base + 2ULL < l_words) {
            w2 = ((l1 >> 32) | (l2 << 32)) & NTT_WORD_MASK;
        }
        if (w_base + 3ULL < l_words) {
            w3 = (l2 >> 16) & NTT_WORD_MASK;
        }
    }

    d_out1[w_base] = w0;
    if (w_base + 1ULL < n_fft) d_out1[w_base + 1ULL] = w1;
    if (w_base + 2ULL < n_fft) d_out1[w_base + 2ULL] = w2;
    if (w_base + 3ULL < n_fft) d_out1[w_base + 3ULL] = w3;

    if constexpr (DualOut) {
        d_out2[w_base] = w0;
        if (w_base + 1ULL < n_fft) d_out2[w_base + 1ULL] = w1;
        if (w_base + 2ULL < n_fft) d_out2[w_base + 2ULL] = w2;
        if (w_base + 3ULL < n_fft) d_out2[w_base + 3ULL] = w3;
    }
}

__global__ void k_fill_twiddles_both(uint64_t* __restrict__ d_tw0,
                                     uint64_t* __restrict__ d_tw1,
                                     uint64_t half_n2, uint64_t n1) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i >= half_n2) {
        return;
    }
    uint32_t exp_u32 = static_cast<uint32_t>(i * n1);
    d_tw0[i] = dev_omega_pow<0, false>(exp_u32);
    d_tw1[i] = dev_omega_pow<1, false>(exp_u32);
}

// Strided 1D DIT in shared memory (for column and row-column passes where stride is odd).
template <int PrimeIdx, bool Inverse, uint32_t SmemStride>
__device__ __forceinline__ void dev_smem_dit_strided(
    uint64_t* lane_base, uint32_t len_m, uint32_t tid, uint32_t nthreads,
    const uint64_t* __restrict__ tw, uint64_t half_n2, uint64_t n2) {
    const uint32_t num_pairs = len_m >> 1u;

    // Stage 1 (stage_len == 2, half == 1): twiddle is always 1 (zero mulmod).
    if (len_m >= 2u) {
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t i0 = b << 1u;
            uint32_t i1 = i0 + 1u;
            uint64_t u = lane_base[i0 * SmemStride];
            uint64_t v = lane_base[i1 * SmemStride];
            lane_base[i0 * SmemStride] = ntt_addmod_t<PrimeIdx>(u, v);
            lane_base[i1 * SmemStride] = ntt_submod_t<PrimeIdx>(u, v);
        }
        __syncthreads();
    }

    uint32_t stage_shift = 2u;
    for (uint32_t stage_len = 4u; stage_len <= len_m; stage_len <<= 1u, ++stage_shift) {
        const uint32_t half = stage_len >> 1u;
        const uint64_t tw_step = n2 >> stage_shift;
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t j = b & (half - 1u);
            uint32_t base = (b - j) << 1u;
            uint32_t i0 = base + j;
            uint32_t i1 = i0 + half;
            uint64_t w = dev_tw_half<PrimeIdx, Inverse>(tw, half_n2, static_cast<uint64_t>(j) * tw_step);
            uint64_t u = lane_base[i0 * SmemStride];
            uint64_t v = ntt_mulmod_t<PrimeIdx>(lane_base[i1 * SmemStride], w);
            lane_base[i0 * SmemStride] = ntt_addmod_t<PrimeIdx>(u, v);
            lane_base[i1 * SmemStride] = ntt_submod_t<PrimeIdx>(u, v);
        }
        __syncthreads();
    }
}

// Contiguous padded 1D DIT in shared memory (bit-reversed input -> natural-order output).
template <int PrimeIdx, bool Inverse>
__device__ __forceinline__ void dev_smem_dit_contig(
    uint64_t* smem, uint32_t len_m, uint32_t tid, uint32_t nthreads,
    const uint64_t* __restrict__ tw, uint64_t half_n2, uint64_t n2) {
    const uint32_t num_pairs = len_m >> 1u;

    if (len_m >= 2u) {
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t i0 = smem_contig_idx(b << 1u);
            uint32_t i1 = smem_contig_idx((b << 1u) + 1u);
            uint64_t u = smem[i0];
            uint64_t v = smem[i1];
            smem[i0] = ntt_addmod_t<PrimeIdx>(u, v);
            smem[i1] = ntt_submod_t<PrimeIdx>(u, v);
        }
        __syncthreads();
    }

    uint32_t stage_shift = 2u;
    for (uint32_t stage_len = 4u; stage_len <= len_m; stage_len <<= 1u, ++stage_shift) {
        const uint32_t half = stage_len >> 1u;
        const uint64_t tw_step = n2 >> stage_shift;
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t j = b & (half - 1u);
            uint32_t base = (b - j) << 1u;
            uint32_t p0 = smem_contig_idx(base + j);
            uint32_t p1 = smem_contig_idx(base + j + half);
            uint64_t w = dev_tw_half<PrimeIdx, Inverse>(tw, half_n2, static_cast<uint64_t>(j) * tw_step);
            uint64_t u = smem[p0];
            uint64_t v = ntt_mulmod_t<PrimeIdx>(smem[p1], w);
            smem[p0] = ntt_addmod_t<PrimeIdx>(u, v);
            smem[p1] = ntt_submod_t<PrimeIdx>(u, v);
        }
        __syncthreads();
    }
}

// Contiguous padded 1D DIF in shared memory (natural-order input -> bit-reversed output).
template <int PrimeIdx>
__device__ __forceinline__ void dev_smem_dif_contig_fwd(
    uint64_t* smem, uint32_t len_m, unsigned int log2_m, uint32_t tid, uint32_t nthreads,
    const uint64_t* __restrict__ tw, uint64_t half_n2, uint64_t n2) {
    const uint32_t num_pairs = len_m >> 1u;

    unsigned int stage_shift = log2_m;
    for (uint32_t stage_len = len_m; stage_len >= 4u; stage_len >>= 1u, --stage_shift) {
        const uint32_t half = stage_len >> 1u;
        const uint64_t tw_step = n2 >> stage_shift;
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t j = b & (half - 1u);
            uint32_t base = (b - j) << 1u;
            uint32_t p0 = smem_contig_idx(base + j);
            uint32_t p1 = smem_contig_idx(base + j + half);
            uint64_t u = smem[p0];
            uint64_t v = smem[p1];
            uint64_t w = dev_tw_half<PrimeIdx, false>(tw, half_n2, static_cast<uint64_t>(j) * tw_step);
            smem[p0] = ntt_addmod_t<PrimeIdx>(u, v);
            smem[p1] = ntt_mulmod_t<PrimeIdx>(ntt_submod_t<PrimeIdx>(u, v), w);
        }
        __syncthreads();
    }

    // Final stage (stage_len == 2, half == 1): twiddle is always 1 (zero mulmod).
    if (len_m >= 2u) {
        for (uint32_t b = tid; b < num_pairs; b += nthreads) {
            uint32_t p0 = smem_contig_idx(b << 1u);
            uint32_t p1 = smem_contig_idx((b << 1u) + 1u);
            uint64_t u = smem[p0];
            uint64_t v = smem[p1];
            smem[p0] = ntt_addmod_t<PrimeIdx>(u, v);
            smem[p1] = ntt_submod_t<PrimeIdx>(u, v);
        }
        __syncthreads();
    }
}

template <int PrimeIdx, bool Inverse, bool ApplyColTwiddle, bool ApplyScale>
__global__ void k_ntt_col_sub_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t n1_mask,
    uint32_t len_m, unsigned int log2_m, uint64_t elem_stride,
    uint64_t group_stride, uint64_t col_tw_ratio, uint64_t scale_val) {
    extern __shared__ uint64_t smem[];

    const uint64_t tile_idx = static_cast<uint64_t>(blockIdx.x);
    const uint64_t group_idx = static_cast<uint64_t>(blockIdx.y);
    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;

    const uint64_t col = tile_idx * kColTileWidth + tx;
    const bool active_col = (col < n2);
    const uint64_t base_offset = group_idx * group_stride + col;

    for (uint32_t r = ty; r < len_m; r += kColBlockRows) {
        uint64_t val = active_col ? buf[base_offset + static_cast<uint64_t>(r) * elem_stride] : 0ULL;
        if constexpr (!Inverse && ApplyColTwiddle) {
            if (active_col) {
                uint64_t exp = ((group_idx * static_cast<uint64_t>(r)) & n1_mask) * col_tw_ratio;
                uint64_t w = dev_tw_reduced<PrimeIdx, false>(tw, half_n2, exp);
                val = ntt_mulmod_t<PrimeIdx>(val, w);
            }
        }
        smem[bitrev_u32(r, log2_m) * kColSmemStride + tx] = val;
    }
    __syncthreads();

    dev_smem_dit_strided<PrimeIdx, Inverse, kColSmemStride>(
        &smem[tx], len_m, ty, kColBlockRows, tw, half_n2, n2);

    if (active_col) {
        for (uint32_t r = ty; r < len_m; r += kColBlockRows) {
            uint64_t val = smem[r * kColSmemStride + tx];
            if constexpr (Inverse && ApplyColTwiddle) {
                uint64_t exp = ((group_idx * static_cast<uint64_t>(r)) & n1_mask) * col_tw_ratio;
                uint64_t w = dev_tw_reduced<PrimeIdx, true>(tw, half_n2, exp);
                val = ntt_mulmod_t<PrimeIdx>(val, w);
            }
            if constexpr (ApplyScale) {
                val = ntt_mulmod_t<PrimeIdx>(val, scale_val);
            }
            buf[base_offset + static_cast<uint64_t>(r) * elem_stride] = val;
        }
    }
}

template <int PrimeIdx>
__global__ void k_ntt_row_radix3_head_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t c1, uint64_t c2, uint64_t m_row) {
    const uint64_t j1 = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (j1 >= m_row) {
        return;
    }
    const uint64_t row = static_cast<uint64_t>(blockIdx.y);
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = row * n2;

    uint64_t x0 = buf[row_base + j1];
    uint64_t x1 = buf[row_base + m_row + j1];
    uint64_t x2 = buf[row_base + 2ULL * m_row + j1];

    uint64_t w0 = dev_omega_pow<PrimeIdx, false>(static_cast<uint32_t>(k1 * j1));
    uint64_t w_step = dev_omega_pow<PrimeIdx, false>(static_cast<uint32_t>(k1 * m_row));
    uint64_t w1 = ntt_mulmod_t<PrimeIdx>(w0, w_step);
    uint64_t w2 = ntt_mulmod_t<PrimeIdx>(w1, w_step);
    x0 = ntt_mulmod_t<PrimeIdx>(x0, w0);
    x1 = ntt_mulmod_t<PrimeIdx>(x1, w1);
    x2 = ntt_mulmod_t<PrimeIdx>(x2, w2);

    constexpr uint64_t Omega3 = ntt_cube_root_t<PrimeIdx, false>();
    constexpr uint64_t Omega3Inv = ntt_cube_root_t<PrimeIdx, true>();

    uint64_t y0 = ntt_addmod_t<PrimeIdx>(x0, ntt_addmod_t<PrimeIdx>(x1, x2));
    uint64_t y1 = ntt_addmod_t<PrimeIdx>(
        x0, ntt_addmod_t<PrimeIdx>(ntt_mulmod_t<PrimeIdx>(x1, Omega3),
                                   ntt_mulmod_t<PrimeIdx>(x2, Omega3Inv)));
    uint64_t y2 = ntt_addmod_t<PrimeIdx>(
        x0, ntt_addmod_t<PrimeIdx>(ntt_mulmod_t<PrimeIdx>(x1, Omega3Inv),
                                   ntt_mulmod_t<PrimeIdx>(x2, Omega3)));

    // j1 < m_row = n2/3 < half_n2, and 2*j1 < 2*n2/3 < n2 (zero modulo).
    y1 = ntt_mulmod_t<PrimeIdx>(y1, dev_tw_half<PrimeIdx, false>(tw, half_n2, j1));
    y2 = ntt_mulmod_t<PrimeIdx>(y2, dev_tw_reduced<PrimeIdx, false>(tw, half_n2, j1 << 1));

    buf[row_base + j1] = y0;
    buf[row_base + m_row + j1] = y1;
    buf[row_base + 2ULL * m_row + j1] = y2;
}

template <int PrimeIdx>
__global__ void k_ntt_row_radix3_tail_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t c1, uint64_t c2, uint64_t m_row) {
    const uint64_t j1 = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (j1 >= m_row) {
        return;
    }
    const uint64_t row = static_cast<uint64_t>(blockIdx.y);
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = row * n2;

    uint64_t y0 = buf[row_base + j1];
    uint64_t y1 = ntt_mulmod_t<PrimeIdx>(buf[row_base + m_row + j1],
                                         dev_tw_half<PrimeIdx, true>(tw, half_n2, j1));
    uint64_t y2 = ntt_mulmod_t<PrimeIdx>(buf[row_base + 2ULL * m_row + j1],
                                         dev_tw_reduced<PrimeIdx, true>(tw, half_n2, j1 << 1));

    constexpr uint64_t Omega3 = ntt_cube_root_t<PrimeIdx, false>();
    constexpr uint64_t Omega3Inv = ntt_cube_root_t<PrimeIdx, true>();

    uint64_t x0 = ntt_addmod_t<PrimeIdx>(y0, ntt_addmod_t<PrimeIdx>(y1, y2));
    uint64_t x1 = ntt_addmod_t<PrimeIdx>(
        y0, ntt_addmod_t<PrimeIdx>(ntt_mulmod_t<PrimeIdx>(y1, Omega3Inv),
                                   ntt_mulmod_t<PrimeIdx>(y2, Omega3)));
    uint64_t x2 = ntt_addmod_t<PrimeIdx>(
        y0, ntt_addmod_t<PrimeIdx>(ntt_mulmod_t<PrimeIdx>(y1, Omega3),
                                   ntt_mulmod_t<PrimeIdx>(y2, Omega3Inv)));

    uint64_t w0 = dev_omega_pow<PrimeIdx, true>(static_cast<uint32_t>(k1 * j1));
    uint64_t w_step = dev_omega_pow<PrimeIdx, true>(static_cast<uint32_t>(k1 * m_row));
    uint64_t w1 = ntt_mulmod_t<PrimeIdx>(w0, w_step);
    uint64_t w2 = ntt_mulmod_t<PrimeIdx>(w1, w_step);

    buf[row_base + j1] = ntt_mulmod_t<PrimeIdx>(x0, w0);
    buf[row_base + m_row + j1] = ntt_mulmod_t<PrimeIdx>(x1, w1);
    buf[row_base + 2ULL * m_row + j1] = ntt_mulmod_t<PrimeIdx>(x2, w2);
}

template <int PrimeIdx, bool Inverse, bool ApplyStep2>
__global__ void k_ntt_row_col_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t c1, uint64_t c2,
    uint64_t r0, uint64_t m_row, uint32_t r1, unsigned int log2_r1, uint64_t r2) {
    extern __shared__ uint64_t smem[];

    const uint64_t tile_x = static_cast<uint64_t>(blockIdx.x);
    const uint64_t row = static_cast<uint64_t>(blockIdx.y);
    const uint64_t k0 = static_cast<uint64_t>(blockIdx.z);
    const uint64_t sub_row = row * r0 + k0;
    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;

    const uint64_t j2 = tile_x * kRowColTileX + tx;
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = sub_row * m_row;

    uint64_t w = 1ULL;
    uint64_t w_step = 1ULL;
    if constexpr (ApplyStep2) {
        if (ty < r1) {
            w = dev_omega_pow<PrimeIdx, Inverse>(
                static_cast<uint32_t>(k1 * (static_cast<uint64_t>(ty) * r2 + j2)));
            if (r1 > kRowColTileY) {
                w_step = dev_omega_pow<PrimeIdx, Inverse>(
                    static_cast<uint32_t>(k1 * (static_cast<uint64_t>(kRowColTileY) * r2)));
            }
        }
    }

    for (uint32_t j1 = ty; j1 < r1; j1 += kRowColTileY) {
        uint64_t val = buf[row_base + static_cast<uint64_t>(j1) * r2 + j2];
        if constexpr (!Inverse && ApplyStep2) {
            val = ntt_mulmod_t<PrimeIdx>(val, w);
            if (r1 > kRowColTileY) {
                w = ntt_mulmod_t<PrimeIdx>(w, w_step);
            }
        }
        smem[bitrev_u32(j1, log2_r1) * kRowColSmemStride + tx] = val;
    }
    __syncthreads();

    dev_smem_dit_strided<PrimeIdx, Inverse, kRowColSmemStride>(
        &smem[tx], r1, ty, kRowColTileY, tw, half_n2, n2);

    for (uint32_t j1 = ty; j1 < r1; j1 += kRowColTileY) {
        uint64_t val = smem[j1 * kRowColSmemStride + tx];
        if constexpr (Inverse && ApplyStep2) {
            val = ntt_mulmod_t<PrimeIdx>(val, w);
            if (r1 > kRowColTileY) {
                w = ntt_mulmod_t<PrimeIdx>(w, w_step);
            }
        }
        buf[row_base + static_cast<uint64_t>(j1) * r2 + j2] = val;
    }
}

template <int PrimeIdx, bool Inverse, bool FuseSquare>
__global__ void k_ntt_row_contig_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t c1, uint64_t c2,
    uint64_t r0, uint64_t m_row, uint64_t m_row_mask,
    uint64_t r1, uint32_t r2, unsigned int log2_r2, uint64_t n_inv) {
    extern __shared__ uint64_t smem[];

    const uint64_t k2a = static_cast<uint64_t>(blockIdx.x);
    const uint64_t row = static_cast<uint64_t>(blockIdx.y);
    const uint64_t k0 = static_cast<uint64_t>(blockIdx.z);
    const uint64_t sub_row = row * r0 + k0;
    const uint32_t tx = threadIdx.x;
    const uint32_t nthreads = blockDim.x;
    uint64_t* base_ptr = buf + sub_row * m_row + k2a * static_cast<uint64_t>(r2);

    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const bool apply_step2 = (r1 == 1ULL && r0 == 1ULL);

    uint64_t w_cur = 1ULL;
    uint64_t w_step = 1ULL;
    if (apply_step2 && tx < r2) {
        w_cur = dev_omega_pow<PrimeIdx, Inverse>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(tx)));
        if (r2 > nthreads) {
            w_step = dev_omega_pow<PrimeIdx, Inverse>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(nthreads)));
        }
    }

    for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
        uint64_t val = base_ptr[j2];
        if constexpr (!Inverse) {
            if (apply_step2) {
                val = ntt_mulmod_t<PrimeIdx>(val, w_cur);
                if (r2 > nthreads) {
                    w_cur = ntt_mulmod_t<PrimeIdx>(w_cur, w_step);
                }
            } else if (r1 > 1ULL) {
                uint64_t exp = r0 * ((k2a * static_cast<uint64_t>(j2)) & m_row_mask);
                uint64_t w = dev_tw_reduced<PrimeIdx, false>(tw, half_n2, exp);
                val = ntt_mulmod_t<PrimeIdx>(val, w);
            }
        }
        smem[smem_contig_idx(bitrev_u32(j2, log2_r2))] = val;
    }
    __syncthreads();

    dev_smem_dit_contig<PrimeIdx, Inverse>(smem, r2, tx, nthreads, tw, half_n2, n2);

    for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
        uint64_t val = smem[smem_contig_idx(j2)];
        if constexpr (!Inverse && FuseSquare) {
            val = ntt_mulmod_t<PrimeIdx>(val, val);
            val = ntt_mulmod_t<PrimeIdx>(val, n_inv);
        }
        if constexpr (Inverse) {
            if (apply_step2) {
                val = ntt_mulmod_t<PrimeIdx>(val, w_cur);
                if (r2 > nthreads) {
                    w_cur = ntt_mulmod_t<PrimeIdx>(w_cur, w_step);
                }
            } else if (r1 > 1ULL) {
                uint64_t exp = r0 * ((k2a * static_cast<uint64_t>(j2)) & m_row_mask);
                uint64_t w = dev_tw_reduced<PrimeIdx, true>(tw, half_n2, exp);
                val = ntt_mulmod_t<PrimeIdx>(val, w);
            }
        }
        base_ptr[j2] = val;
    }
}

// Fused forward DIF -> pointwise (x^2 * n_inv) -> inverse DIT in shared memory:
// zero bit-reversal permutation and eliminates 2 full global memory passes of the entire NTT array.
template <int PrimeIdx>
__global__ void k_ntt_row_contig_sqr_roundtrip_t(
    uint64_t* __restrict__ buf, const uint64_t* __restrict__ tw,
    uint64_t n2, uint64_t half_n2, uint64_t c1, uint64_t c2,
    uint64_t r0, uint64_t m_row, uint64_t m_row_mask,
    uint64_t r1, uint32_t r2, unsigned int log2_r2, uint64_t n_inv) {
    extern __shared__ uint64_t smem[];

    const uint64_t k2a = static_cast<uint64_t>(blockIdx.x);
    const uint64_t row = static_cast<uint64_t>(blockIdx.y);
    const uint64_t k0 = static_cast<uint64_t>(blockIdx.z);
    const uint64_t sub_row = row * r0 + k0;
    const uint32_t tx = threadIdx.x;
    const uint32_t nthreads = blockDim.x;
    uint64_t* base_ptr = buf + sub_row * m_row + k2a * static_cast<uint64_t>(r2);

    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const bool apply_step2 = (r1 == 1ULL && r0 == 1ULL);

    // 1. Coalesced load + forward pre-twiddle directly in natural order.
    if (apply_step2) {
        uint64_t w_cur = (tx < r2)
            ? dev_omega_pow<PrimeIdx, false>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(tx)))
            : 1ULL;
        uint64_t w_step = (r2 > nthreads && tx < r2)
            ? dev_omega_pow<PrimeIdx, false>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(nthreads)))
            : 1ULL;
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            uint64_t val = ntt_mulmod_t<PrimeIdx>(base_ptr[j2], w_cur);
            if (r2 > nthreads) {
                w_cur = ntt_mulmod_t<PrimeIdx>(w_cur, w_step);
            }
            smem[smem_contig_idx(j2)] = val;
        }
    } else if (r1 > 1ULL) {
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            uint64_t exp = r0 * ((k2a * static_cast<uint64_t>(j2)) & m_row_mask);
            uint64_t w = dev_tw_reduced<PrimeIdx, false>(tw, half_n2, exp);
            smem[smem_contig_idx(j2)] = ntt_mulmod_t<PrimeIdx>(base_ptr[j2], w);
        }
    } else {
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            smem[smem_contig_idx(j2)] = base_ptr[j2];
        }
    }
    __syncthreads();

    // 2. Forward DIF (natural -> bit-reversed).
    dev_smem_dif_contig_fwd<PrimeIdx>(smem, r2, log2_r2, tx, nthreads, tw, half_n2, n2);

    // 3. Pointwise squaring + 1/N scaling (permutation-invariant!).
    for (uint32_t k = tx; k < r2; k += nthreads) {
        uint32_t p = smem_contig_idx(k);
        uint64_t v = smem[p];
        v = ntt_mulmod_t<PrimeIdx>(v, v);
        smem[p] = ntt_mulmod_t<PrimeIdx>(v, n_inv);
    }
    __syncthreads();

    // 4. Inverse DIT (bit-reversed -> natural).
    dev_smem_dit_contig<PrimeIdx, true>(smem, r2, tx, nthreads, tw, half_n2, n2);

    // 5. Inverse post-twiddle + coalesced store.
    if (apply_step2) {
        uint64_t w_cur = (tx < r2)
            ? dev_omega_pow<PrimeIdx, true>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(tx)))
            : 1ULL;
        uint64_t w_step = (r2 > nthreads && tx < r2)
            ? dev_omega_pow<PrimeIdx, true>(static_cast<uint32_t>(k1 * static_cast<uint64_t>(nthreads)))
            : 1ULL;
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            uint64_t val = ntt_mulmod_t<PrimeIdx>(smem[smem_contig_idx(j2)], w_cur);
            if (r2 > nthreads) {
                w_cur = ntt_mulmod_t<PrimeIdx>(w_cur, w_step);
            }
            base_ptr[j2] = val;
        }
    } else if (r1 > 1ULL) {
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            uint64_t exp = r0 * ((k2a * static_cast<uint64_t>(j2)) & m_row_mask);
            uint64_t w = dev_tw_reduced<PrimeIdx, true>(tw, half_n2, exp);
            base_ptr[j2] = ntt_mulmod_t<PrimeIdx>(smem[smem_contig_idx(j2)], w);
        }
    } else {
        for (uint32_t j2 = tx; j2 < r2; j2 += nthreads) {
            base_ptr[j2] = smem[smem_contig_idx(j2)];
        }
    }
}

void radix3_head_elem_host(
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

    y1 = ntt_mulmod(y1, tw_lookup_host(tw, half_n2, j1, mod, false), prime_idx);
    y2 = ntt_mulmod(y2, tw_lookup_host(tw, half_n2, 2ULL * j1, mod, false), prime_idx);

    buf[row_base + j1] = y0;
    buf[row_base + m_row + j1] = y1;
    buf[row_base + 2ULL * m_row + j1] = y2;
}

void radix3_tail_elem_host(
    uint64_t* buf, const uint64_t* tw, uint64_t n2, uint64_t half_n2,
    uint64_t c1, uint64_t c2, uint64_t m_row,
    uint64_t row, uint64_t j1,
    uint64_t omega_n_inv, uint64_t omega_3, uint64_t omega_3_inv,
    int prime_idx, uint64_t mod) {
    const uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
    const uint64_t row_base = row * n2;

    uint64_t y0 = buf[row_base + j1];
    uint64_t y1 = ntt_mulmod(buf[row_base + m_row + j1],
                             tw_lookup_host(tw, half_n2, j1, mod, true), prime_idx);
    uint64_t y2 = ntt_mulmod(buf[row_base + 2ULL * m_row + j1],
                             tw_lookup_host(tw, half_n2, 2ULL * j1, mod, true), prime_idx);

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
                uint64_t w = tw_lookup_host(tw, half_n2, j * tw_step, mod, inverse);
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

int ensure_const_omega_tables(const NttPlan& plan) {
    if (g_const_cached_n == plan.n &&
        g_const_cached_omega[0] == plan.omega_n[0] &&
        g_const_cached_omega[1] == plan.omega_n[1]) {
        return 0;
    }

    uint64_t h_tbl[2][2][4][256];
    for (int p = 0; p < 2; ++p) {
        const uint64_t roots[2] = {plan.omega_n[p], plan.omega_n_inv[p]};
        for (int inv = 0; inv < 2; ++inv) {
            uint64_t base = roots[inv];
            for (int b = 0; b < 4; ++b) {
                h_tbl[p][inv][b][0] = 1ULL;
                uint64_t cur = 1ULL;
                for (int v = 1; v < 256; ++v) {
                    cur = ntt_mulmod(cur, base, p);
                    h_tbl[p][inv][b][v] = cur;
                }
                base = ntt_mulmod(cur, base, p); // base^(256)
            }
        }
    }

    NTT_CUDA_CHECK_RET(cudaMemcpyToSymbol(c_omega_pow, h_tbl, sizeof(h_tbl)), 4);
    g_const_cached_n = plan.n;
    g_const_cached_omega[0] = plan.omega_n[0];
    g_const_cached_omega[1] = plan.omega_n[1];
    return 0;
}

bool validate_plan_for_gpu(const NttPlan& plan, int prime_idx) {
    if (plan.n == 0ULL || (prime_idx != 0 && prime_idx != 1) ||
        plan.d_twiddles[prime_idx] == nullptr) {
        return false;
    }
    if (plan.c1 == 0ULL || plan.c1 > 256ULL || plan.c2 == 0ULL || plan.c2 > 256ULL ||
        plan.r1 == 0ULL || plan.r1 > 64ULL || plan.r2 == 0ULL || plan.r2 > 1024ULL) {
        return false;
    }
    if (plan.r1 > 1ULL && (plan.r2 < kRowColTileX || (plan.r2 % kRowColTileX) != 0ULL)) {
        return false;
    }
    return true;
}

inline uint32_t contig_block_threads(uint64_t r2) {
    uint32_t half = static_cast<uint32_t>(r2 >> 1);
    return std::min(256u, std::max(32u, half));
}

inline size_t contig_smem_bytes(uint64_t r2) {
    uint32_t padded = static_cast<uint32_t>(r2) + static_cast<uint32_t>(r2 >> 5) + 1u;
    return static_cast<size_t>(padded) * sizeof(uint64_t);
}

template <int PrimeIdx>
int dispatch_forward_gpu(const NttPlan& plan, uint64_t* d_buf, bool fuse_square, cudaStream_t stream) {
    const uint64_t* d_tw = plan.d_twiddles[PrimeIdx];
    const uint64_t half_n2 = plan.n2 >> 1;
    const uint64_t n1_mask = plan.n1 - 1ULL;
    const uint64_t m_row_mask = plan.m_row - 1ULL;
    const uint64_t num_col_tiles = (plan.n2 + kColTileWidth - 1ULL) / kColTileWidth;
    const dim3 col_block(static_cast<unsigned int>(kColTileWidth), kColBlockRows);

    // Step 1: Column NTTs (N1 along stride N2).
    if (plan.c1 > 1ULL) {
        dim3 grid_1a(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c2));
        size_t smem_1a = static_cast<size_t>(plan.c1) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, false, false><<<grid_1a, col_block, smem_1a, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
            plan.c2 * plan.n2, plan.n2, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        dim3 grid_1b(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c1));
        size_t smem_1b = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, true, false><<<grid_1b, col_block, smem_1b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, plan.n2 / plan.n1, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        dim3 grid_1(static_cast<unsigned int>(num_col_tiles), 1u);
        size_t smem_1 = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, false, false><<<grid_1, col_block, smem_1, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, 0ULL, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Step 2 + 3: Optional radix-3 head + inter-axis twiddles + Row NTTs + optional fused squaring.
    if (plan.r0 == 3ULL) {
        uint64_t grid_j1 = (plan.m_row + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        dim3 grid_r3(static_cast<unsigned int>(grid_j1), static_cast<unsigned int>(plan.n1));
        k_ntt_row_radix3_head_t<PrimeIdx><<<grid_r3, kUnpackBlockSize, 0, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.m_row);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r1 > 1ULL) {
        dim3 grid_3a(static_cast<unsigned int>(plan.r2 / kRowColTileX),
                     static_cast<unsigned int>(plan.n1),
                     static_cast<unsigned int>(plan.r0));
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        size_t smem_3a = static_cast<size_t>(plan.r1) * kRowColSmemStride * sizeof(uint64_t);
        if (plan.r0 == 1ULL) {
            k_ntt_row_col_t<PrimeIdx, false, true><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        } else {
            k_ntt_row_col_t<PrimeIdx, false, false><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    dim3 grid_3b(static_cast<unsigned int>(plan.r1),
                 static_cast<unsigned int>(plan.n1),
                 static_cast<unsigned int>(plan.r0));
    uint32_t threads_3b = contig_block_threads(plan.r2);
    size_t smem_3b = contig_smem_bytes(plan.r2);
    if (fuse_square) {
        k_ntt_row_contig_t<PrimeIdx, false, true><<<grid_3b, threads_3b, smem_3b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row, m_row_mask,
            plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2), plan.n_inv[PrimeIdx]);
    } else {
        k_ntt_row_contig_t<PrimeIdx, false, false><<<grid_3b, threads_3b, smem_3b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row, m_row_mask,
            plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2), plan.n_inv[PrimeIdx]);
    }
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    return 0;
}

template <int PrimeIdx>
int dispatch_inverse_gpu(const NttPlan& plan, uint64_t* d_buf, bool scale_by_n_inv, cudaStream_t stream) {
    const uint64_t* d_tw = plan.d_twiddles[PrimeIdx];
    const uint64_t half_n2 = plan.n2 >> 1;
    const uint64_t n1_mask = plan.n1 - 1ULL;
    const uint64_t m_row_mask = plan.m_row - 1ULL;
    const uint64_t num_col_tiles = (plan.n2 + kColTileWidth - 1ULL) / kColTileWidth;
    const dim3 col_block(static_cast<unsigned int>(kColTileWidth), kColBlockRows);

    // Step 3^-1 + 2^-1: Inverse Row NTTs + inverse inter-axis twiddles + optional radix-3 tail.
    dim3 grid_3b(static_cast<unsigned int>(plan.r1),
                 static_cast<unsigned int>(plan.n1),
                 static_cast<unsigned int>(plan.r0));
    uint32_t threads_3b = contig_block_threads(plan.r2);
    size_t smem_3b = contig_smem_bytes(plan.r2);
    k_ntt_row_contig_t<PrimeIdx, true, false><<<grid_3b, threads_3b, smem_3b, stream>>>(
        d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row, m_row_mask,
        plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2), plan.n_inv[PrimeIdx]);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

    if (plan.r1 > 1ULL) {
        dim3 grid_3a(static_cast<unsigned int>(plan.r2 / kRowColTileX),
                     static_cast<unsigned int>(plan.n1),
                     static_cast<unsigned int>(plan.r0));
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        size_t smem_3a = static_cast<size_t>(plan.r1) * kRowColSmemStride * sizeof(uint64_t);
        if (plan.r0 == 1ULL) {
            k_ntt_row_col_t<PrimeIdx, true, true><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        } else {
            k_ntt_row_col_t<PrimeIdx, true, false><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r0 == 3ULL) {
        uint64_t grid_j1 = (plan.m_row + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        dim3 grid_r3(static_cast<unsigned int>(grid_j1), static_cast<unsigned int>(plan.n1));
        k_ntt_row_radix3_tail_t<PrimeIdx><<<grid_r3, kUnpackBlockSize, 0, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.m_row);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Step 1^-1: Inverse Column NTTs (+ optional 1/N scaling).
    if (plan.c1 > 1ULL) {
        dim3 grid_1b(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c1));
        size_t smem_1b = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, true, true, false><<<grid_1b, col_block, smem_1b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, plan.n2 / plan.n1, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        dim3 grid_1a(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c2));
        size_t smem_1a = static_cast<size_t>(plan.c1) * kColSmemStride * sizeof(uint64_t);
        if (scale_by_n_inv) {
            k_ntt_col_sub_t<PrimeIdx, true, false, true><<<grid_1a, col_block, smem_1a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, n1_mask,
                static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
                plan.c2 * plan.n2, plan.n2, 1ULL, plan.n_inv[PrimeIdx]);
        } else {
            k_ntt_col_sub_t<PrimeIdx, true, false, false><<<grid_1a, col_block, smem_1a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, n1_mask,
                static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
                plan.c2 * plan.n2, plan.n2, 1ULL, 1ULL);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        dim3 grid_1(static_cast<unsigned int>(num_col_tiles), 1u);
        size_t smem_1 = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        if (scale_by_n_inv) {
            k_ntt_col_sub_t<PrimeIdx, true, false, true><<<grid_1, col_block, smem_1, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, n1_mask,
                static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
                plan.n2, 0ULL, 1ULL, plan.n_inv[PrimeIdx]);
        } else {
            k_ntt_col_sub_t<PrimeIdx, true, false, false><<<grid_1, col_block, smem_1, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, n1_mask,
                static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
                plan.n2, 0ULL, 1ULL, 1ULL);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }
    return 0;
}

template <int PrimeIdx>
int dispatch_square_gpu(const NttPlan& plan, uint64_t* d_buf, cudaStream_t stream) {
    const uint64_t* d_tw = plan.d_twiddles[PrimeIdx];
    const uint64_t half_n2 = plan.n2 >> 1;
    const uint64_t n1_mask = plan.n1 - 1ULL;
    const uint64_t m_row_mask = plan.m_row - 1ULL;
    const uint64_t num_col_tiles = (plan.n2 + kColTileWidth - 1ULL) / kColTileWidth;
    const dim3 col_block(static_cast<unsigned int>(kColTileWidth), kColBlockRows);

    // Forward Step 1: Column NTTs.
    if (plan.c1 > 1ULL) {
        dim3 grid_1a(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c2));
        size_t smem_1a = static_cast<size_t>(plan.c1) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, false, false><<<grid_1a, col_block, smem_1a, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
            plan.c2 * plan.n2, plan.n2, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        dim3 grid_1b(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c1));
        size_t smem_1b = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, true, false><<<grid_1b, col_block, smem_1b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, plan.n2 / plan.n1, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        dim3 grid_1(static_cast<unsigned int>(num_col_tiles), 1u);
        size_t smem_1 = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, false, false, false><<<grid_1, col_block, smem_1, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, 0ULL, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Forward Step 2 + 3a.
    if (plan.r0 == 3ULL) {
        uint64_t grid_j1 = (plan.m_row + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        dim3 grid_r3(static_cast<unsigned int>(grid_j1), static_cast<unsigned int>(plan.n1));
        k_ntt_row_radix3_head_t<PrimeIdx><<<grid_r3, kUnpackBlockSize, 0, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.m_row);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r1 > 1ULL) {
        dim3 grid_3a(static_cast<unsigned int>(plan.r2 / kRowColTileX),
                     static_cast<unsigned int>(plan.n1),
                     static_cast<unsigned int>(plan.r0));
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        size_t smem_3a = static_cast<size_t>(plan.r1) * kRowColSmemStride * sizeof(uint64_t);
        if (plan.r0 == 1ULL) {
            k_ntt_row_col_t<PrimeIdx, false, true><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        } else {
            k_ntt_row_col_t<PrimeIdx, false, false><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Fused Step 3b (DIF forward -> x^2 * n_inv -> DIT inverse) in SMEM!
    {
        dim3 grid_3b(static_cast<unsigned int>(plan.r1),
                     static_cast<unsigned int>(plan.n1),
                     static_cast<unsigned int>(plan.r0));
        uint32_t threads_3b = contig_block_threads(plan.r2);
        size_t smem_3b = contig_smem_bytes(plan.r2);
        k_ntt_row_contig_sqr_roundtrip_t<PrimeIdx><<<grid_3b, threads_3b, smem_3b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row, m_row_mask,
            plan.r1, static_cast<uint32_t>(plan.r2), ntt_ctz_u64(plan.r2), plan.n_inv[PrimeIdx]);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Inverse Step 3a^-1 + 2^-1.
    if (plan.r1 > 1ULL) {
        dim3 grid_3a(static_cast<unsigned int>(plan.r2 / kRowColTileX),
                     static_cast<unsigned int>(plan.n1),
                     static_cast<unsigned int>(plan.r0));
        dim3 rowcol_block(kRowColTileX, kRowColTileY);
        size_t smem_3a = static_cast<size_t>(plan.r1) * kRowColSmemStride * sizeof(uint64_t);
        if (plan.r0 == 1ULL) {
            k_ntt_row_col_t<PrimeIdx, true, true><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        } else {
            k_ntt_row_col_t<PrimeIdx, true, false><<<grid_3a, rowcol_block, smem_3a, stream>>>(
                d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.r0, plan.m_row,
                static_cast<uint32_t>(plan.r1), ntt_ctz_u64(plan.r1), plan.r2);
        }
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    if (plan.r0 == 3ULL) {
        uint64_t grid_j1 = (plan.m_row + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                           static_cast<uint64_t>(kUnpackBlockSize);
        dim3 grid_r3(static_cast<unsigned int>(grid_j1), static_cast<unsigned int>(plan.n1));
        k_ntt_row_radix3_tail_t<PrimeIdx><<<grid_r3, kUnpackBlockSize, 0, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, plan.c1, plan.c2, plan.m_row);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }

    // Inverse Step 1^-1 (scaling already applied in fused squaring).
    if (plan.c1 > 1ULL) {
        dim3 grid_1b(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c1));
        size_t smem_1b = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, true, true, false><<<grid_1b, col_block, smem_1b, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, plan.c2 * plan.n2, plan.n2 / plan.n1, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        dim3 grid_1a(static_cast<unsigned int>(num_col_tiles), static_cast<unsigned int>(plan.c2));
        size_t smem_1a = static_cast<size_t>(plan.c1) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, true, false, false><<<grid_1a, col_block, smem_1a, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c1), ntt_ctz_u64(plan.c1),
            plan.c2 * plan.n2, plan.n2, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    } else {
        dim3 grid_1(static_cast<unsigned int>(num_col_tiles), 1u);
        size_t smem_1 = static_cast<size_t>(plan.c2) * kColSmemStride * sizeof(uint64_t);
        k_ntt_col_sub_t<PrimeIdx, true, false, false><<<grid_1, col_block, smem_1, stream>>>(
            d_buf, d_tw, plan.n2, half_n2, n1_mask,
            static_cast<uint32_t>(plan.c2), ntt_ctz_u64(plan.c2),
            plan.n2, 0ULL, 1ULL, 1ULL);
        NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    }
    return 0;
}

} // namespace

int ntt_plan_reserve_max(NttPlan& plan, uint64_t max_n) {
    ntt_plan_destroy(plan);
    if (!ntt_is_valid_len(max_n)) {
        std::fprintf(stderr, "fib_cuda: unsupported NTT transform length %" PRIu64 "\n", max_n);
        return 4;
    }
    uint64_t reserved_bytes = ntt_twiddle_reserved_bytes(max_n);
    uint64_t cap_elems = reserved_bytes / (2ULL * sizeof(uint64_t));
    size_t bytes = static_cast<size_t>(cap_elems) * sizeof(uint64_t);

    for (int p = 0; p < 2; ++p) {
        cudaError_t err = cudaMalloc(&plan.d_twiddles[p], bytes);
        if (err != cudaSuccess) {
            std::fprintf(stderr, "fib_cuda: failed to allocate NTT twiddle buffer (%zu bytes): %s\n",
                         bytes, cudaGetErrorString(err));
            ntt_plan_destroy(plan);
            return 4;
        }
    }
    plan.twiddle_cap_elems = cap_elems;
    plan.twiddle_bytes = reserved_bytes;
    return 0;
}

int ntt_plan_configure_inplace(NttPlan& plan, uint64_t n) {
    if (!ntt_is_valid_len(n)) {
        std::fprintf(stderr, "fib_cuda: unsupported NTT transform length %" PRIu64 "\n", n);
        return 4;
    }
    if (plan.n == n && plan.d_twiddles[0] != nullptr && plan.d_twiddles[1] != nullptr) {
        return ensure_const_omega_tables(plan);
    }

    uint64_t n1 = 0ULL, n2 = 0ULL, c1 = 1ULL, c2 = 0ULL, r0 = 1ULL, m_row = 0ULL, r1 = 1ULL, r2 = 0ULL;
    decompose_plan_axes(n, n1, n2, c1, c2, r0, m_row, r1, r2);
    uint64_t half_n2 = n2 >> 1;
    if (plan.d_twiddles[0] == nullptr || plan.d_twiddles[1] == nullptr ||
        half_n2 > plan.twiddle_cap_elems) {
        std::fprintf(stderr, "fib_cuda: NTT twiddle buffer capacity %" PRIu64 " < required %" PRIu64 "\n",
                     plan.twiddle_cap_elems, half_n2);
        return 4;
    }

    plan.n = n;
    plan.n1 = n1;
    plan.n2 = n2;
    plan.c1 = c1;
    plan.c2 = c2;
    plan.r0 = r0;
    plan.m_row = m_row;
    plan.r1 = r1;
    plan.r2 = r2;
    for (int p = 0; p < 2; ++p) {
        uint64_t mod = ntt_prime_of(p);
        plan.omega_n[p] = ntt_root_for_size(n, p, false);
        plan.omega_n_inv[p] = ntt_root_for_size(n, p, true);
        plan.n_inv[p] = ntt_powmod(n, mod - 2ULL, p);
    }

    if (ensure_const_omega_tables(plan) != 0) {
        return 4;
    }

    uint64_t grid = (half_n2 + 255ULL) / 256ULL;
    k_fill_twiddles_both<<<grid, 256>>>(plan.d_twiddles[0], plan.d_twiddles[1], half_n2, plan.n1);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    plan.twiddle_bytes = ntt_twiddle_bytes(n);
    return 0;
}

int ntt_plan_init(NttPlan& plan, uint64_t n) {
    if (ntt_plan_reserve_max(plan, n) != 0) {
        return 4;
    }
    if (ntt_plan_configure_inplace(plan, n) != 0) {
        ntt_plan_destroy(plan);
        return 4;
    }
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
    plan.twiddle_cap_elems = 0ULL;
}

int ntt_unpack_64to48_gpu(const uint64_t* d_limbs, size_t num_limbs,
                          uint64_t bitlen, uint64_t n_fft, uint64_t* d_buf) {
    if (n_fft == 0ULL || d_buf == nullptr || (num_limbs > 0u && d_limbs == nullptr)) {
        return 4;
    }
    uint64_t l_words = ntt_num_words_48(bitlen);
    if (l_words > n_fft) {
        return 4;
    }
    uint64_t num_groups = (n_fft + 3ULL) >> 2;
    uint64_t grid = (num_groups + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                    static_cast<uint64_t>(kUnpackBlockSize);
    k_unpack_64to48_group<false><<<grid, kUnpackBlockSize>>>(
        d_limbs, num_limbs, l_words, n_fft, d_buf, nullptr);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    return 0;
}

int ntt_unpack_64to48_dual_gpu(const uint64_t* d_limbs, size_t num_limbs,
                               uint64_t bitlen, uint64_t n_fft,
                               uint64_t* d_buf1, uint64_t* d_buf2, void* stream_ptr) {
    if (n_fft == 0ULL || d_buf1 == nullptr || d_buf2 == nullptr ||
        (num_limbs > 0u && d_limbs == nullptr)) {
        return 4;
    }
    uint64_t l_words = ntt_num_words_48(bitlen);
    if (l_words > n_fft) {
        return 4;
    }
    cudaStream_t stream = static_cast<cudaStream_t>(stream_ptr);
    uint64_t num_groups = (n_fft + 3ULL) >> 2;
    uint64_t grid = (num_groups + static_cast<uint64_t>(kUnpackBlockSize) - 1ULL) /
                    static_cast<uint64_t>(kUnpackBlockSize);
    k_unpack_64to48_group<true><<<grid, kUnpackBlockSize, 0, stream>>>(
        d_limbs, num_limbs, l_words, n_fft, d_buf1, d_buf2);
    NTT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    return 0;
}

int ntt_4step_forward_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool fuse_square) {
    if (d_buf == nullptr || !validate_plan_for_gpu(plan, prime_idx)) {
        return 4;
    }
    if (ensure_const_omega_tables(plan) != 0) {
        return 4;
    }
    if (prime_idx == 0) {
        return dispatch_forward_gpu<0>(plan, d_buf, fuse_square, nullptr);
    }
    return dispatch_forward_gpu<1>(plan, d_buf, fuse_square, nullptr);
}

int ntt_4step_inverse_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, bool scale_by_n_inv) {
    if (d_buf == nullptr || !validate_plan_for_gpu(plan, prime_idx)) {
        return 4;
    }
    if (ensure_const_omega_tables(plan) != 0) {
        return 4;
    }
    if (prime_idx == 0) {
        return dispatch_inverse_gpu<0>(plan, d_buf, scale_by_n_inv, nullptr);
    }
    return dispatch_inverse_gpu<1>(plan, d_buf, scale_by_n_inv, nullptr);
}

int ntt_4step_square_gpu(const NttPlan& plan, uint64_t* d_buf, int prime_idx, void* stream_ptr) {
    if (d_buf == nullptr || !validate_plan_for_gpu(plan, prime_idx)) {
        return 4;
    }
    if (ensure_const_omega_tables(plan) != 0) {
        return 4;
    }
    cudaStream_t stream = static_cast<cudaStream_t>(stream_ptr);
    if (prime_idx == 0) {
        return dispatch_square_gpu<0>(plan, d_buf, stream);
    }
    return dispatch_square_gpu<1>(plan, d_buf, stream);
}

void ntt_unpack_64to48_host(const uint64_t* limbs, size_t num_limbs,
                            uint64_t bitlen, uint64_t n_fft, uint64_t* out_words) {
    uint64_t l_words = ntt_num_words_48(bitlen);
    for (uint64_t i = 0ULL; i < n_fft; ++i) {
        out_words[i] = (i < l_words) ? extract_word48_host(limbs, num_limbs, i) : 0ULL;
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
                    uint64_t w = tw_lookup_host(tw.data(), half_n2, (k1a * r2_idx) * col_tw_ratio, mod, false);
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

    for (uint64_t row = 0ULL; row < n1; ++row) {
        uint64_t k1 = (c1 == 1ULL) ? row : ((row % c2) * c1 + (row / c2));
        uint64_t* row_ptr = buf + row * n2;
        if (r0 == 3ULL) {
            for (uint64_t j1 = 0ULL; j1 < m_row; ++j1) {
                radix3_head_elem_host(buf, tw.data(), n2, half_n2, c1, c2, m_row, row, j1,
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
                        uint64_t w = tw_lookup_host(tw.data(), half_n2, r0 * k2a * j2, mod, false);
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
                        uint64_t w = tw_lookup_host(tw.data(), half_n2, r0 * k2a * j2, mod, true);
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
                radix3_tail_elem_host(buf, tw.data(), n2, half_n2, c1, c2, m_row, row, j1,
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

    if (c1 > 1ULL) {
        uint64_t col_tw_ratio = n2 / n1;
        for (uint64_t k1a = 0ULL; k1a < c1; ++k1a) {
            for (uint64_t col = 0ULL; col < n2; ++col) {
                uint64_t base = k1a * c2 * n2 + col;
                host_dit_1d(buf + base, n2, c2, tw.data(), half_n2, n2, prime_idx, mod, true);
                for (uint64_t r2_idx = 0ULL; r2_idx < c2; ++r2_idx) {
                    uint64_t w = tw_lookup_host(tw.data(), half_n2, (k1a * r2_idx) * col_tw_ratio, mod, true);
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
