#include "../include/carry_cub.cuh"
#include "../include/fibc.hpp"
#include "../include/primes_ntt.cuh"
#include "../include/protocol.hpp"

#include <cub/cub.cuh>
#include <cuda_runtime.h>

#include <algorithm>
#include <cinttypes>
#include <cstdio>
#include <cstring>
#include <vector>

namespace fibcuda {

namespace {

constexpr uint32_t kTileSize = static_cast<uint32_t>(NTT_B_TILE);
constexpr uint64_t kRedTilesPerBlock = 8ULL;
constexpr uint64_t kRedElemsPerBlock = kRedTilesPerBlock * NTT_B_TILE; // 2048 limbs per block
constexpr size_t kPinnedDoubleBufLimbs = 1ULL << 20; // 8 MiB per buffer (16 MiB total <= 64 MiB)
constexpr size_t kPinnedThresholdLimbs = 65536u;     // <= 512 KiB uses direct sync D2H

struct RedPrimeParams {
    uint64_t mod;
    uint64_t n_prime;     // -mod^-1 mod 2^64 (for odd mod < 2^63)
    uint64_t r_tile_mont; // (r_step^256 * 2^64) mod mod
    uint64_t pad;
};

// 16 KiB + 256 B constant memory (well below 64 KiB limit).
__constant__ uint64_t c_red_pows[8][kTileSize];
__constant__ RedPrimeParams c_red_params[8];

#define CRT_CUDA_CHECK_RET(expr, code)                                                             \
    do {                                                                                           \
        cudaError_t err__ = (expr);                                                                \
        if (err__ != cudaSuccess) {                                                                \
            std::fprintf(stderr, "fib_cuda: CUDA error at %s:%d: %s\n",                            \
                         __FILE__, __LINE__, cudaGetErrorString(err__));                           \
            return (code);                                                                         \
        }                                                                                          \
    } while (0)

inline uint64_t grid_for_tile(uint64_t items) {
    return (items == 0ULL) ? 1ULL : ((items + NTT_B_TILE - 1ULL) / NTT_B_TILE);
}

inline uint64_t mont_neg_inv_u64(uint64_t odd_mod) {
    uint64_t inv = 1ULL;
    for (int i = 0; i < 6; ++i) {
        inv *= (2ULL - odd_mod * inv);
    }
    return 0ULL - inv;
}

__host__ __device__ __forceinline__ void crt_reconstruct_slices(
    uint64_t r1, uint64_t r2,
    uint64_t& c0, uint64_t& c1, uint64_t& c2) {
    uint64_t diff = (r1 >= r2) ? (r1 - r2) : (r1 + (P1 - r2));
    uint64_t k = ntt_mulmod_p1(diff, P2_INV_MOD_P1);
#ifdef __CUDA_ARCH__
    uint64_t p_lo;
    uint64_t p_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(p_lo), "=&l"(p_hi)
        : "l"(k), "l"(P2));
    uint64_t x_lo;
    uint64_t x_hi;
    asm("add.cc.u64 %0, %2, %3;\n\t"
        "addc.u64 %1, %4, 0;\n\t"
        : "=&l"(x_lo), "=&l"(x_hi)
        : "l"(p_lo), "l"(r2), "l"(p_hi));
#else
    ntt_u128_t x = static_cast<ntt_u128_t>(r2) +
                   static_cast<ntt_u128_t>(k) * static_cast<ntt_u128_t>(P2);
    uint64_t x_lo = static_cast<uint64_t>(x);
    uint64_t x_hi = static_cast<uint64_t>(x >> 64);
#endif
    c0 = x_lo & NTT_WORD_MASK;
    c1 = ((x_lo >> 48) | (x_hi << 16)) & NTT_WORD_MASK;
    c2 = x_hi >> 32;
}

// Warp-level non-commutative inclusive scan for CarryOp (left = lower lane, right = higher lane).
__device__ __forceinline__ uint8_t warp_scan_carry_inclusive(uint32_t lane, uint8_t op) {
    uint32_t v = static_cast<uint32_t>(op);
#pragma unroll
    for (uint32_t off = 1u; off < 32u; off <<= 1u) {
        uint32_t prev = __shfl_up_sync(0xffffffffu, v, off);
        if (lane >= off) {
            v = static_cast<uint32_t>(CarryOp{}(static_cast<uint8_t>(prev), static_cast<uint8_t>(v)));
        }
    }
    return static_cast<uint8_t>(v);
}

// 1-barrier tile reduction for CarryOp (returns valid result on tid == 0).
__device__ __forceinline__ uint8_t dev_reduce_tile_carry(uint32_t tid, uint8_t op_i) {
    __shared__ uint8_t s_warp[8];
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;

    uint8_t warp_incl = warp_scan_carry_inclusive(lane, op_i);
    if (lane == 31u) {
        s_warp[warp] = warp_incl;
    }
    __syncthreads();

    if (tid == 0u) {
        uint8_t acc = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            acc = CarryOp{}(acc, s_warp[w]);
        }
        return acc;
    }
    return INIT_CARRY;
}

// 2-barrier warp-level exclusive scan for CarryOp (replaces 16-barrier Hillis-Steele).
__device__ __forceinline__ uint64_t dev_scan_tile_cin(
    uint32_t tid, uint8_t op_i, uint8_t tile_prefix) {
    __shared__ uint8_t s_warp[8];
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;

    uint8_t warp_incl = warp_scan_carry_inclusive(lane, op_i);
    uint32_t prev_u = __shfl_up_sync(0xffffffffu, static_cast<uint32_t>(warp_incl), 1u);
    uint8_t warp_excl = (lane == 0u) ? INIT_CARRY : static_cast<uint8_t>(prev_u);

    if (lane == 31u) {
        s_warp[warp] = warp_incl;
    }
    __syncthreads();

    if (tid == 0u) {
        uint8_t acc = tile_prefix;
#pragma unroll
        for (int w = 0; w < 8; ++w) {
            uint8_t cur = s_warp[w];
            s_warp[w] = acc;
            acc = CarryOp{}(acc, cur);
        }
    }
    __syncthreads();

    uint8_t total_prefix = CarryOp{}(s_warp[warp], warp_excl);
    return static_cast<uint64_t>((total_prefix >> 1) & 1u);
}

// Phase 1 (read-only on d_ntt1/d_ntt2): compute tile CarryOp summary and save inter-tile halo.
__global__ void k_crt_carry_phase1(
    const uint64_t* __restrict__ d_r1, const uint64_t* __restrict__ d_r2, uint64_t n_fft,
    uint8_t* __restrict__ d_tile_in, uint64_t* __restrict__ d_halo) {
    __shared__ uint64_t s_c1[kTileSize];
    __shared__ uint64_t s_c2[kTileSize];
    __shared__ uint8_t s_hi[kTileSize];
    __shared__ uint64_t sh_c1_m1;
    __shared__ uint64_t sh_c2_m1;
    __shared__ uint64_t sh_c2_m2;
    __shared__ uint64_t sh_hi_m1;

    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t base = t * NTT_B_TILE;
    const uint64_t idx = base + tid;

    uint64_t c0 = 0ULL;
    uint64_t c1 = 0ULL;
    uint64_t c2 = 0ULL;
    if (idx < n_fft) {
        crt_reconstruct_slices(d_r1[idx], d_r2[idx], c0, c1, c2);
    }
    s_c1[tid] = c1;
    s_c2[tid] = c2;

    if (tid == 0u) {
        if (t > 0ULL) {
            uint64_t c0_m1 = 0ULL, c1_m1 = 0ULL, c2_m1 = 0ULL;
            uint64_t c0_m2 = 0ULL, c1_m2 = 0ULL, c2_m2 = 0ULL;
            uint64_t c0_m3 = 0ULL, c1_m3 = 0ULL, c2_m3 = 0ULL;
            crt_reconstruct_slices(d_r1[base - 1ULL], d_r2[base - 1ULL], c0_m1, c1_m1, c2_m1);
            crt_reconstruct_slices(d_r1[base - 2ULL], d_r2[base - 2ULL], c0_m2, c1_m2, c2_m2);
            crt_reconstruct_slices(d_r1[base - 3ULL], d_r2[base - 3ULL], c0_m3, c1_m3, c2_m3);
            uint64_t s_m1 = c0_m1 + c1_m2 + c2_m3;
            uint64_t hi_m1 = s_m1 >> 48;
            sh_c1_m1 = c1_m1;
            sh_c2_m1 = c2_m1;
            sh_c2_m2 = c2_m2;
            sh_hi_m1 = hi_m1;
            d_halo[2ULL * t + 0ULL] = c1_m1 | (hi_m1 << 48);
            d_halo[2ULL * t + 1ULL] = c2_m1 | (c2_m2 << 32);
        } else {
            sh_c1_m1 = 0ULL;
            sh_c2_m1 = 0ULL;
            sh_c2_m2 = 0ULL;
            sh_hi_m1 = 0ULL;
            d_halo[0] = 0ULL;
            d_halo[1] = 0ULL;
        }
    }
    __syncthreads();

    uint64_t c1_prev = (tid >= 1u) ? s_c1[tid - 1u] : sh_c1_m1;
    uint64_t c2_prev2 = (tid >= 2u) ? s_c2[tid - 2u] : ((tid == 1u) ? sh_c2_m1 : sh_c2_m2);
    uint64_t s_i = c0 + c1_prev + c2_prev2;
    uint64_t low_i = s_i & NTT_WORD_MASK;
    s_hi[tid] = static_cast<uint8_t>(s_i >> 48);
    __syncthreads();

    uint64_t hi_prev = (tid >= 1u) ? static_cast<uint64_t>(s_hi[tid - 1u]) : sh_hi_m1;
    uint64_t d_i = low_i + hi_prev;
    uint8_t g = ((d_i >> 48) != 0ULL) ? 1u : 0u;
    uint8_t p = (d_i == NTT_WORD_MASK) ? 1u : 0u;
    uint8_t op_i = (idx < n_fft) ? static_cast<uint8_t>((g << 1) | p) : INIT_CARRY;

    uint8_t tile_summary = dev_reduce_tile_carry(tid, op_i);
    if (tid == 0u) {
        d_tile_in[t] = tile_summary;
    }
}

// Phase 2: resolve exact 48-bit words into d_out_words[idx] and verify final carry into sticky flag.
__global__ void k_crt_carry_phase2(
    const uint64_t* __restrict__ d_r1, const uint64_t* d_r2, uint64_t n_fft,
    const uint8_t* __restrict__ d_tile_in, const uint8_t* __restrict__ d_tile_out,
    uint64_t num_tiles, const uint64_t* __restrict__ d_halo,
    uint64_t* d_out_words, int* __restrict__ d_carry_err) {
    __shared__ uint64_t s_c1[kTileSize];
    __shared__ uint64_t s_c2[kTileSize];
    __shared__ uint8_t s_hi[kTileSize];

    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = t * NTT_B_TILE + tid;

    uint64_t c0 = 0ULL;
    uint64_t c1 = 0ULL;
    uint64_t c2 = 0ULL;
    if (idx < n_fft) {
        crt_reconstruct_slices(d_r1[idx], d_r2[idx], c0, c1, c2);
    }
    s_c1[tid] = c1;
    s_c2[tid] = c2;
    __syncthreads();

    uint64_t c1_m1 = 0ULL;
    uint64_t hi_m1 = 0ULL;
    uint64_t c2_m1 = 0ULL;
    uint64_t c2_m2 = 0ULL;
    if (tid < 2u && t > 0ULL) {
        if (tid == 0u) {
            uint64_t h0 = d_halo[2ULL * t + 0ULL];
            c1_m1 = h0 & NTT_WORD_MASK;
            hi_m1 = h0 >> 48;
            c2_m2 = d_halo[2ULL * t + 1ULL] >> 32;
        } else {
            c2_m1 = d_halo[2ULL * t + 1ULL] & 0xffffffffULL;
        }
    }

    uint64_t c1_prev = (tid >= 1u) ? s_c1[tid - 1u] : c1_m1;
    uint64_t c2_prev2 = (tid >= 2u) ? s_c2[tid - 2u] : ((tid == 1u) ? c2_m1 : c2_m2);
    uint64_t s_i = c0 + c1_prev + c2_prev2;
    uint64_t low_i = s_i & NTT_WORD_MASK;
    s_hi[tid] = static_cast<uint8_t>(s_i >> 48);
    __syncthreads();

    uint64_t hi_prev = (tid >= 1u) ? static_cast<uint64_t>(s_hi[tid - 1u]) : hi_m1;
    uint64_t d_i = low_i + hi_prev;
    uint8_t g = ((d_i >> 48) != 0ULL) ? 1u : 0u;
    uint8_t p = (d_i == NTT_WORD_MASK) ? 1u : 0u;
    uint8_t op_i = (idx < n_fft) ? static_cast<uint8_t>((g << 1) | p) : INIT_CARRY;

    uint64_t c_in = dev_scan_tile_cin(tid, op_i, d_tile_out[t]);
    if (idx < n_fft) {
        d_out_words[idx] = (d_i + c_in) & NTT_WORD_MASK;
    }

    if (tid == 0u && t + 1ULL == num_tiles) {
        uint8_t total = CarryOp{}(d_tile_out[t], d_tile_in[t]);
        if (((total >> 1) & 1u) != 0u) {
            atomicExch(d_carry_err, 1);
        }
    }
}

// Phase 3: 1 thread packs 4 x 48-bit words into 3 x 64-bit limbs (zero /3 %3, half global reads).
__global__ void k_pack_48_to_64_triplet(const uint64_t* __restrict__ d_words, uint64_t n_words,
                                        uint64_t* __restrict__ d_limbs, uint64_t out_limbs) {
    uint64_t q = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    uint64_t m_base = q * 3ULL;
    if (m_base >= out_limbs) {
        return;
    }
    uint64_t w_base = q << 2;
    uint64_t w0 = (w_base < n_words) ? (d_words[w_base] & NTT_WORD_MASK) : 0ULL;
    uint64_t w1 = (w_base + 1ULL < n_words) ? (d_words[w_base + 1ULL] & NTT_WORD_MASK) : 0ULL;
    uint64_t w2 = (w_base + 2ULL < n_words) ? (d_words[w_base + 2ULL] & NTT_WORD_MASK) : 0ULL;
    uint64_t w3 = (w_base + 3ULL < n_words) ? (d_words[w_base + 3ULL] & NTT_WORD_MASK) : 0ULL;

    d_limbs[m_base] = w0 | (w1 << 48);
    if (m_base + 1ULL < out_limbs) {
        d_limbs[m_base + 1ULL] = (w1 >> 16) | (w2 << 32);
    }
    if (m_base + 2ULL < out_limbs) {
        d_limbs[m_base + 2ULL] = (w2 >> 32) | (w3 << 16);
    }
}

// Block-reduced fallback max-nonzero finder (at most 1 global atomicMax per block).
__global__ void k_find_max_nonzero_idx_block(const uint64_t* __restrict__ limbs, uint64_t len,
                                             unsigned long long* __restrict__ d_max_idx_p1) {
    __shared__ unsigned long long s_warp[8];
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;
    const uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + tid;

    unsigned long long v = (i < len && limbs[i] != 0ULL) ? static_cast<unsigned long long>(i + 1ULL) : 0ULL;
#pragma unroll
    for (int off = 16; off > 0; off >>= 1) {
        unsigned long long o = __shfl_down_sync(0xffffffffu, v, off);
        if (o > v) {
            v = o;
        }
    }
    if (lane == 0u) {
        s_warp[warp] = v;
    }
    __syncthreads();

    if (tid == 0u) {
        unsigned long long bmax = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            if (s_warp[w] > bmax) {
                bmax = s_warp[w];
            }
        }
        if (bmax > 0ULL && bmax > *d_max_idx_p1) {
            atomicMax(d_max_idx_p1, bmax);
        }
    }
}

__device__ __forceinline__ uint64_t warp_reduce_pint_sum(uint64_t val) {
#pragma unroll
    for (int off = 16; off > 0; off >>= 1) {
        uint64_t o = __shfl_down_sync(0xffffffffu, val, off);
        val = ntt_pint_add(val, o);
    }
    return val;
}

__global__ void k_reduce_mod_pint_blocks(const uint64_t* __restrict__ limbs, uint64_t num_limbs,
                                         uint64_t* __restrict__ block_mods) {
    __shared__ uint64_t s_warp[8];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    uint64_t val = (idx < num_limbs) ? ntt_pint_reduce_u64(limbs[idx]) : 0ULL;
    uint64_t acc = warp_reduce_pint_sum(ntt_pint_mul_pow8(val, tid));
    if (lane == 0u) {
        s_warp[warp] = acc;
    }
    __syncthreads();

    if (tid == 0u) {
        uint64_t total = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            total = ntt_pint_add(total, s_warp[w]);
        }
        block_mods[bid] = total;
    }
}

__global__ void k_reduce_mod_pint_level2(const uint64_t* __restrict__ l1_mods, uint64_t num_l1,
                                         uint64_t* __restrict__ l2_mods) {
    __shared__ uint64_t s_warp[8];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    // l1_mods elements are already reduced strictly < P_INT_MOD.
    uint64_t val = (idx < num_l1) ? l1_mods[idx] : 0ULL;
    uint64_t acc = warp_reduce_pint_sum(ntt_pint_mul_pow2exp(val, (36u * tid) % 61u));
    if (lane == 0u) {
        s_warp[warp] = acc;
    }
    __syncthreads();

    if (tid == 0u) {
        uint64_t total = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            total = ntt_pint_add(total, s_warp[w]);
        }
        l2_mods[bid] = total;
    }
}

// Montgomery multiplication mod odd M < 2^63: accepts ANY uint64_t a and b < M, returns (a*b*2^-64) mod M.
__device__ __forceinline__ uint64_t dev_mont_mul(uint64_t a, uint64_t b, uint64_t mod, uint64_t n_prime) {
    uint64_t t_lo;
    uint64_t t_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(t_lo), "=&l"(t_hi)
        : "l"(a), "l"(b));
    uint64_t m = t_lo * n_prime;
    uint64_t u_lo;
    uint64_t u_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        : "=&l"(u_lo), "=&l"(u_hi)
        : "l"(m), "l"(mod));
    uint64_t res;
    asm("{\n\t"
        ".reg .u64 d;\n\t"
        "add.cc.u64 d, %1, %2;\n\t"
        "addc.u64 %0, %3, %4;\n\t"
        "}"
        : "=l"(res)
        : "l"(t_lo), "l"(u_lo), "l"(t_hi), "l"(u_hi));
    return (res >= mod) ? (res - mod) : res;
}

__device__ __forceinline__ uint64_t dev_addmod_lt63(uint64_t a, uint64_t b, uint64_t mod) {
    uint64_t s = a + b;
    return (s >= mod) ? (s - mod) : s;
}

__device__ __forceinline__ uint64_t warp_reduce_mod_sum(uint64_t val, uint64_t mod) {
#pragma unroll
    for (int off = 16; off > 0; off >>= 1) {
        uint64_t o = __shfl_down_sync(0xffffffffu, val, off);
        val = dev_addmod_lt63(val, o, mod);
    }
    return val;
}

// Single-pass 8-prime batched reduction using Montgomery arithmetic (0 divisions, 1 VRAM read per limb).
// Each block processes 8 consecutive 256-limb tiles (2048 limbs).
__global__ void k_reduce_mod_batch8_mont(const uint64_t* __restrict__ limbs, uint64_t num_limbs,
                                         uint64_t num_blocks, uint64_t* __restrict__ d_out) {
    __shared__ uint64_t s_warp[8][8];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;

    uint64_t acc[8] = {0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL, 0ULL};
    const uint64_t blk_base = bid * kRedElemsPerBlock;

    for (int t = static_cast<int>(kRedTilesPerBlock) - 1; t >= 0; --t) {
        uint64_t idx = blk_base + static_cast<uint64_t>(t) * NTT_B_TILE + tid;
        uint64_t val = (idx < num_limbs) ? limbs[idx] : 0ULL;
#pragma unroll
        for (int p = 0; p < 8; ++p) {
            uint64_t mod = c_red_params[p].mod;
            uint64_t np = c_red_params[p].n_prime;
            uint64_t term = dev_mont_mul(val, c_red_pows[p][tid], mod, np);
            uint64_t shifted = dev_mont_mul(acc[p], c_red_params[p].r_tile_mont, mod, np);
            acc[p] = dev_addmod_lt63(shifted, term, mod);
        }
    }

#pragma unroll
    for (int p = 0; p < 8; ++p) {
        uint64_t wsum = warp_reduce_mod_sum(acc[p], c_red_params[p].mod);
        if (lane == 0u) {
            s_warp[p][warp] = wsum;
        }
    }
    __syncthreads();

    if (tid < 8u) {
        int p = static_cast<int>(tid);
        uint64_t mod = c_red_params[p].mod;
        uint64_t total = s_warp[p][0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            total = dev_addmod_lt63(total, s_warp[p][w], mod);
        }
        d_out[static_cast<uint64_t>(p) * num_blocks + bid] = total;
    }
}

// Level-2 batched reduction across 8 primes (gridDim.y == 8, reads prime p's L1 slice).
__global__ void k_reduce_mod_batch8_mont_l2(const uint64_t* __restrict__ d_l1, uint64_t l1_count,
                                            uint64_t l2_blocks, uint64_t* __restrict__ d_l2) {
    __shared__ uint64_t s_warp[8];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const int p = static_cast<int>(blockIdx.y);
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;

    const uint64_t* src = d_l1 + static_cast<uint64_t>(p) * l1_count;
    const uint64_t mod = c_red_params[p].mod;
    const uint64_t np = c_red_params[p].n_prime;
    const uint64_t r_tile = c_red_params[p].r_tile_mont;
    const uint64_t pow_tid = c_red_pows[p][tid];

    uint64_t acc = 0ULL;
    const uint64_t blk_base = bid * kRedElemsPerBlock;
    for (int t = static_cast<int>(kRedTilesPerBlock) - 1; t >= 0; --t) {
        uint64_t idx = blk_base + static_cast<uint64_t>(t) * NTT_B_TILE + tid;
        uint64_t val = (idx < l1_count) ? src[idx] : 0ULL;
        uint64_t term = dev_mont_mul(val, pow_tid, mod, np);
        uint64_t shifted = dev_mont_mul(acc, r_tile, mod, np);
        acc = dev_addmod_lt63(shifted, term, mod);
    }

    uint64_t wsum = warp_reduce_mod_sum(acc, mod);
    if (lane == 0u) {
        s_warp[warp] = wsum;
    }
    __syncthreads();

    if (tid == 0u) {
        uint64_t total = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            total = dev_addmod_lt63(total, s_warp[w], mod);
        }
        d_l2[static_cast<uint64_t>(p) * l2_blocks + bid] = total;
    }
}

// Single-modulus Montgomery reduction (slot 0 of c_red_pows/c_red_params), 2048 limbs per block.
__global__ void k_reduce_mod_single_mont(const uint64_t* __restrict__ limbs, uint64_t num_limbs,
                                         uint64_t* __restrict__ block_mods) {
    __shared__ uint64_t s_warp[8];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint32_t lane = tid & 31u;
    const uint32_t warp = tid >> 5u;

    const uint64_t mod = c_red_params[0].mod;
    const uint64_t np = c_red_params[0].n_prime;
    const uint64_t r_tile = c_red_params[0].r_tile_mont;
    const uint64_t pow_tid = c_red_pows[0][tid];

    uint64_t acc = 0ULL;
    const uint64_t blk_base = bid * kRedElemsPerBlock;
    for (int t = static_cast<int>(kRedTilesPerBlock) - 1; t >= 0; --t) {
        uint64_t idx = blk_base + static_cast<uint64_t>(t) * NTT_B_TILE + tid;
        uint64_t val = (idx < num_limbs) ? limbs[idx] : 0ULL;
        uint64_t term = dev_mont_mul(val, pow_tid, mod, np);
        uint64_t shifted = dev_mont_mul(acc, r_tile, mod, np);
        acc = dev_addmod_lt63(shifted, term, mod);
    }

    uint64_t wsum = warp_reduce_mod_sum(acc, mod);
    if (lane == 0u) {
        s_warp[warp] = wsum;
    }
    __syncthreads();

    if (tid == 0u) {
        uint64_t total = s_warp[0];
#pragma unroll
        for (int w = 1; w < 8; ++w) {
            total = dev_addmod_lt63(total, s_warp[w], mod);
        }
        block_mods[bid] = total;
    }
}

__device__ __forceinline__ uint64_t dev_mulmod_u64_gen(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b)) % mod);
}

__device__ __forceinline__ uint64_t dev_addmod_u64_gen(uint64_t a, uint64_t b, uint64_t mod) {
    ntt_u128_t sum = static_cast<ntt_u128_t>(a) + static_cast<ntt_u128_t>(b);
    return (sum >= mod) ? static_cast<uint64_t>(sum - mod) : static_cast<uint64_t>(sum);
}

// Fallback reduction for arbitrary mod >= 2^63 (precomputed powers in c_red_pows[0]).
__global__ void k_reduce_mod_u64_gen(const uint64_t* __restrict__ limbs, uint64_t num_limbs,
                                     uint64_t mod, uint64_t* __restrict__ block_mods) {
    __shared__ uint64_t s_acc[kTileSize];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    uint64_t val = (idx < num_limbs) ? (limbs[idx] % mod) : 0ULL;
    s_acc[tid] = dev_mulmod_u64_gen(val, c_red_pows[0][tid], mod);
    __syncthreads();

    for (uint32_t stride = kTileSize >> 1u; stride > 0u; stride >>= 1u) {
        if (tid < stride) {
            s_acc[tid] = dev_addmod_u64_gen(s_acc[tid], s_acc[tid + stride], mod);
        }
        __syncthreads();
    }
    if (tid == 0u) {
        block_mods[bid] = s_acc[0];
    }
}

__global__ void k_xor_bit0(uint64_t* ptr) {
    if (threadIdx.x == 0 && blockIdx.x == 0) {
        ptr[0] ^= 1ULL;
    }
}

// Tiled u64 linear combination kernels sharing the W_cub tile buffers (zero extra VRAM).
__global__ void k_u64_add_tile_prep(
    const uint64_t* __restrict__ a, uint64_t an,
    const uint64_t* __restrict__ b, uint64_t bn,
    uint64_t* __restrict__ out, uint8_t* __restrict__ d_tile_in, uint64_t m_len) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    if (i < m_len) {
        uint64_t ai = (i < an) ? a[i] : 0ULL;
        uint64_t bi = (i < bn) ? b[i] : 0ULL;
        uint64_t sum = ai + bi;
        out[i] = sum;
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint8_t summary = dev_reduce_tile_carry(tid, op_i);
    if (tid == 0u) {
        d_tile_in[t] = summary;
    }
}

__global__ void k_u64_add_tile_apply(
    const uint64_t* __restrict__ a, uint64_t an,
    uint64_t* __restrict__ out,
    const uint8_t* __restrict__ d_tile_in, const uint8_t* __restrict__ d_tile_out,
    uint64_t num_tiles, uint64_t m_len, int* __restrict__ d_carry_err) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    uint64_t sum = 0ULL;
    if (i < m_len) {
        uint64_t ai = (i < an) ? a[i] : 0ULL;
        sum = out[i];
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint64_t c_in = dev_scan_tile_cin(tid, op_i, d_tile_out[t]);
    if (i < m_len) {
        out[i] = sum + c_in;
    }
    if (tid == 0u && t + 1ULL == num_tiles) {
        uint8_t total = CarryOp{}(d_tile_out[t], d_tile_in[t]);
        if (((total >> 1) & 1u) != 0u) {
            atomicExch(d_carry_err, 1);
        }
    }
}

__device__ __forceinline__ uint64_t dev_sa4_limb(const uint64_t* sa, uint64_t san, uint64_t i, int s_even) {
    uint64_t lo_part = (i < san) ? (sa[i] << 2) : 0ULL;
    uint64_t hi_part = (i > 0ULL && (i - 1ULL) < san) ? (sa[i - 1ULL] >> 62) : 0ULL;
    uint64_t v = lo_part | hi_part;
    if (s_even != 0 && i == 0ULL) {
        v |= 2ULL;
    }
    return v;
}

__global__ void k_u64_tak_odd_tile_prep(
    const uint64_t* __restrict__ sa, uint64_t san,
    const uint64_t* sc, uint64_t scn,
    int s_even, uint64_t* out, uint8_t* __restrict__ d_tile_in, uint64_t m_len) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    if (i < m_len) {
        uint64_t ai = dev_sa4_limb(sa, san, i, s_even);
        uint64_t bi = ~((i < scn) ? sc[i] : 0ULL);
        if (s_even == 0 && i == 0ULL) {
            bi -= 1ULL;
        }
        uint64_t sum = ai + bi;
        out[i] = sum;
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint8_t summary = dev_reduce_tile_carry(tid, op_i);
    if (tid == 0u) {
        d_tile_in[t] = summary;
    }
}

__global__ void k_u64_tak_odd_tile_apply(
    const uint64_t* __restrict__ sa, uint64_t san, int s_even,
    uint64_t* __restrict__ out,
    const uint8_t* __restrict__ d_tile_in, const uint8_t* __restrict__ d_tile_out,
    uint64_t num_tiles, uint64_t m_len, int* __restrict__ d_carry_err) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    uint64_t sum = 0ULL;
    if (i < m_len) {
        uint64_t ai = dev_sa4_limb(sa, san, i, s_even);
        sum = out[i];
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint64_t c_in = dev_scan_tile_cin(tid, op_i, d_tile_out[t]);
    if (i < m_len) {
        out[i] = sum + c_in;
    }
    if (tid == 0u && t + 1ULL == num_tiles) {
        uint8_t total = CarryOp{}(d_tile_out[t], d_tile_in[t]);
        if (((total >> 1) & 1u) != 1u) {
            atomicExch(d_carry_err, 1);
        }
    }
}

__global__ void k_u64_sub_tile_prep(
    const uint64_t* a, uint64_t an,
    const uint64_t* b, uint64_t bn,
    uint64_t* out, uint8_t* __restrict__ d_tile_in, uint64_t m_len) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    if (i < m_len) {
        uint64_t ai = (i < an) ? a[i] : 0ULL;
        uint64_t bi = ~((i < bn) ? b[i] : 0ULL);
        uint64_t sum = ai + bi;
        out[i] = sum;
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint8_t summary = dev_reduce_tile_carry(tid, op_i);
    if (tid == 0u) {
        d_tile_in[t] = summary;
    }
}

__global__ void k_u64_sub_tile_apply(
    const uint64_t* __restrict__ ref, uint64_t ref_len, bool ref_is_inverted_b,
    uint64_t* __restrict__ out,
    const uint8_t* __restrict__ d_tile_in, const uint8_t* __restrict__ d_tile_out,
    uint64_t num_tiles, uint64_t m_len, int* __restrict__ d_carry_err) {
    const uint64_t t = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t i = t * NTT_B_TILE + tid;

    uint8_t op_i = INIT_CARRY;
    uint64_t sum = 0ULL;
    if (i < m_len) {
        uint64_t rv = (i < ref_len) ? ref[i] : 0ULL;
        uint64_t eff = ref_is_inverted_b ? (~rv) : rv;
        sum = out[i];
        uint8_t g = (sum < eff) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        op_i = static_cast<uint8_t>((g << 1) | p);
    }
    uint64_t c_in = dev_scan_tile_cin(tid, op_i, d_tile_out[t]);
    if (i < m_len) {
        out[i] = sum + c_in;
    }
    if (tid == 0u && t + 1ULL == num_tiles) {
        uint8_t total = CarryOp{}(d_tile_out[t], d_tile_in[t]);
        if (((total >> 1) & 1u) != 1u) {
            atomicExch(d_carry_err, 1);
        }
    }
}

int gpu_reduce_mod_odd_mont_impl(const uint64_t* d_limbs, uint64_t len, uint64_t mod,
                                 uint64_t* d_scratch, uint64_t scratch_u64_cap,
                                 uint64_t& out_mod) {
    uint64_t r64 = static_cast<uint64_t>((static_cast<ntt_u128_t>(1ULL) << 64) % mod);
    uint64_t num_blocks = (len + kRedElemsPerBlock - 1ULL) / kRedElemsPerBlock;
    bool use_l2 = (num_blocks > 4096ULL);
    uint64_t l2_blocks = use_l2 ? ((num_blocks + kRedElemsPerBlock - 1ULL) / kRedElemsPerBlock) : 0ULL;
    uint64_t total_slots = num_blocks + l2_blocks;

    uint64_t* d_mods = nullptr;
    bool free_tmp = false;
    if (d_scratch != nullptr && total_slots <= scratch_u64_cap) {
        d_mods = d_scratch;
    } else {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_mods, static_cast<size_t>(total_slots) * sizeof(uint64_t)), 4);
        free_tmp = true;
    }

    auto cleanup_tmp = [&]() {
        if (free_tmp && d_mods != nullptr) {
            cudaFree(d_mods);
            d_mods = nullptr;
        }
    };

    uint64_t h_pows[kTileSize];
    uint64_t cur = r64; // R * r64^0 = 2^64 mod mod
    for (uint32_t i = 0u; i < kTileSize; ++i) {
        h_pows[i] = cur;
        cur = mulmod_u64(cur, r64, mod);
    }
    RedPrimeParams hp{};
    hp.mod = mod;
    hp.n_prime = mont_neg_inv_u64(mod);
    hp.r_tile_mont = cur; // (r64^256 * R) mod mod

    if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows), 0) != cudaSuccess ||
        cudaMemcpyToSymbol(c_red_params, &hp, sizeof(hp), 0) != cudaSuccess) {
        cleanup_tmp();
        return 4;
    }

    k_reduce_mod_single_mont<<<num_blocks, kTileSize>>>(d_limbs, len, d_mods);
    cudaError_t kerr = cudaGetLastError();
    if (kerr != cudaSuccess) {
        cleanup_tmp();
        std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_single_mont: %s\n", cudaGetErrorString(kerr));
        return 4;
    }

    uint64_t r_block = powmod_u64(r64, kRedElemsPerBlock, mod);
    const uint64_t* d_host_src = d_mods;
    uint64_t host_count = num_blocks;
    uint64_t combine_stride = r_block;

    if (use_l2) {
        // Upload L2 powers: c_red_pows[0][tid] = (r_block^tid * R) mod mod.
        cur = r64; // R * r_block^0
        for (uint32_t i = 0u; i < kTileSize; ++i) {
            h_pows[i] = cur;
            cur = mulmod_u64(cur, r_block, mod);
        }
        hp.r_tile_mont = cur; // (r_block^256 * R) mod mod
        if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows), 0) != cudaSuccess ||
            cudaMemcpyToSymbol(c_red_params, &hp, sizeof(hp), 0) != cudaSuccess) {
            cleanup_tmp();
            return 4;
        }
        uint64_t* d_l2 = d_mods + num_blocks;
        k_reduce_mod_single_mont<<<l2_blocks, kTileSize>>>(d_mods, num_blocks, d_l2);
        kerr = cudaGetLastError();
        if (kerr != cudaSuccess) {
            cleanup_tmp();
            std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_single_mont L2: %s\n", cudaGetErrorString(kerr));
            return 4;
        }
        d_host_src = d_l2;
        host_count = l2_blocks;
        combine_stride = powmod_u64(r_block, kRedElemsPerBlock, mod);
    }

    std::vector<uint64_t> h_mods(static_cast<size_t>(host_count));
    cudaError_t cerr = cudaMemcpy(h_mods.data(), d_host_src,
                                  static_cast<size_t>(host_count) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost);
    cleanup_tmp();
    if (cerr != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: CUDA error copying single mod: %s\n", cudaGetErrorString(cerr));
        return 4;
    }

    uint64_t acc = 0ULL;
    for (size_t b = h_mods.size(); b > 0u; --b) {
        acc = static_cast<uint64_t>(
            (static_cast<ntt_u128_t>(acc) * combine_stride + h_mods[b - 1u]) % mod);
    }
    out_mod = acc;
    return 0;
}

struct NttWorkspace {
    NttPlan plan{};
    uint64_t n_fft_cap = 0ULL;
    uint64_t s_final_bytes = 0ULL;

    uint64_t* d_ntt1 = nullptr;
    uint64_t* d_ntt2 = nullptr;

    uint64_t* d_pool = nullptr;
    uint64_t pool_limbs = 0ULL;

    uint64_t cap_tiles = 0ULL;
    uint8_t* d_tile_in = nullptr;
    uint8_t* d_tile_out = nullptr;
    uint64_t* d_halo = nullptr;
    void* d_cub_temp = nullptr;
    size_t cub_temp_bytes = 0;

    unsigned long long* d_u64_scalar = nullptr;
    int* d_carry_err = nullptr;

    cudaStream_t stream_p1 = nullptr;
    cudaStream_t stream_p2 = nullptr;
    cudaEvent_t ev_unpack = nullptr;
    cudaEvent_t ev_p1 = nullptr;
    cudaEvent_t ev_p2 = nullptr;

    ~NttWorkspace() {
        release_buffers();
        if (ev_unpack != nullptr) { cudaEventDestroy(ev_unpack); ev_unpack = nullptr; }
        if (ev_p1 != nullptr) { cudaEventDestroy(ev_p1); ev_p1 = nullptr; }
        if (ev_p2 != nullptr) { cudaEventDestroy(ev_p2); ev_p2 = nullptr; }
        if (stream_p1 != nullptr) { cudaStreamDestroy(stream_p1); stream_p1 = nullptr; }
        if (stream_p2 != nullptr) { cudaStreamDestroy(stream_p2); stream_p2 = nullptr; }
        if (d_u64_scalar != nullptr) { cudaFree(d_u64_scalar); d_u64_scalar = nullptr; }
        if (d_carry_err != nullptr) { cudaFree(d_carry_err); d_carry_err = nullptr; }
    }

    int init_scalars() {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_u64_scalar, sizeof(unsigned long long)), 4);
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_carry_err, sizeof(int)), 4);
        CRT_CUDA_CHECK_RET(cudaMemset(d_carry_err, 0, sizeof(int)), 4);
        CRT_CUDA_CHECK_RET(cudaStreamCreateWithFlags(&stream_p1, cudaStreamNonBlocking), 4);
        CRT_CUDA_CHECK_RET(cudaStreamCreateWithFlags(&stream_p2, cudaStreamNonBlocking), 4);
        CRT_CUDA_CHECK_RET(cudaEventCreateWithFlags(&ev_unpack, cudaEventDisableTiming), 4);
        CRT_CUDA_CHECK_RET(cudaEventCreateWithFlags(&ev_p1, cudaEventDisableTiming), 4);
        CRT_CUDA_CHECK_RET(cudaEventCreateWithFlags(&ev_p2, cudaEventDisableTiming), 4);
        return 0;
    }

    void release_buffers() {
        ntt_plan_destroy(plan);
        if (d_ntt1 != nullptr) { cudaFree(d_ntt1); d_ntt1 = nullptr; }
        if (d_ntt2 != nullptr) { cudaFree(d_ntt2); d_ntt2 = nullptr; }
        if (d_pool != nullptr) { cudaFree(d_pool); d_pool = nullptr; }
        if (d_tile_in != nullptr) { cudaFree(d_tile_in); d_tile_in = nullptr; }
        if (d_tile_out != nullptr) { cudaFree(d_tile_out); d_tile_out = nullptr; }
        if (d_halo != nullptr) { cudaFree(d_halo); d_halo = nullptr; }
        if (d_cub_temp != nullptr) { cudaFree(d_cub_temp); d_cub_temp = nullptr; }
        n_fft_cap = 0ULL;
        pool_limbs = 0ULL;
        cap_tiles = 0ULL;
        cub_temp_bytes = 0;
    }

    int alloc_device_buf(void** ptr, size_t bytes, const char* label) {
        cudaError_t err = cudaMalloc(ptr, bytes);
        if (err != cudaSuccess) {
            std::fprintf(stderr, "fib_cuda: cudaMalloc failed for %s (%zu bytes): %s\n",
                         label, bytes, cudaGetErrorString(err));
            return 4;
        }
        return 0;
    }

    // Single upfront allocation of worst-case workspace + operand pool strictly within V_alloc,ntt.
    int init_for_worst(uint64_t n_fft_worst, uint64_t final_bytes, uint64_t min_pool_bytes = 0ULL) {
        release_buffers();
        s_final_bytes = final_bytes;

        if (!ntt_is_valid_len(n_fft_worst)) {
            std::fprintf(stderr, "fib_cuda: requested NTT size %" PRIu64 " is not supported (max 3*2^30)\n",
                         n_fft_worst);
            return 4;
        }

        uint64_t tiles = ntt_num_tiles(n_fft_worst);
        size_t need_cub = 0;
        CRT_CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            nullptr, need_cub, d_tile_in, d_tile_out, CarryOp{}, INIT_CARRY, static_cast<int>(tiles)), 4);
        if (need_cub == 0) {
            need_cub = 256;
        }

        uint64_t tw_bytes = ntt_twiddle_reserved_bytes(n_fft_worst);
        uint64_t pool_bytes = std::max(align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL),
                                       align256_u64(min_pool_bytes));
        uint64_t req_bytes = ntt_vram_alloc_bytes(n_fft_worst, s_final_bytes, tw_bytes, need_cub);
        if (pool_bytes > align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL)) {
            req_bytes += (pool_bytes - align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL));
        }

        size_t free_bytes_sz = 0;
        size_t total_bytes_sz = 0;
        CRT_CUDA_CHECK_RET(cudaMemGetInfo(&free_bytes_sz, &total_bytes_sz), 4);
        uint64_t free_bytes = static_cast<uint64_t>(free_bytes_sz);
        uint64_t total_bytes = static_cast<uint64_t>(total_bytes_sz);
        if (!ntt_vram_fits(req_bytes, free_bytes)) {
            uint64_t max_n = ntt_max_supported_n_for_vram(free_bytes, need_cub);
            std::fprintf(stderr,
                         "fib_cuda: insufficient VRAM for cuda-ntt (requested_bytes=%" PRIu64
                         ", free_bytes=%" PRIu64 ", total_bytes=%" PRIu64 ", max_supported_n=%" PRIu64 ")\n",
                         req_bytes, free_bytes, total_bytes, max_n);
            return 4;
        }

        if (ntt_plan_reserve_max(plan, n_fft_worst) != 0) {
            release_buffers();
            return 4;
        }

        size_t ntt_bytes = static_cast<size_t>(n_fft_worst) * sizeof(uint64_t);
        if (alloc_device_buf(reinterpret_cast<void**>(&d_ntt1), ntt_bytes, "d_ntt1") != 0 ||
            alloc_device_buf(reinterpret_cast<void**>(&d_ntt2), ntt_bytes, "d_ntt2") != 0 ||
            alloc_device_buf(reinterpret_cast<void**>(&d_tile_in), static_cast<size_t>(tiles), "d_tile_in") != 0 ||
            alloc_device_buf(reinterpret_cast<void**>(&d_tile_out), static_cast<size_t>(tiles), "d_tile_out") != 0 ||
            alloc_device_buf(reinterpret_cast<void**>(&d_halo), static_cast<size_t>(ntt_halo_bytes(n_fft_worst)), "d_halo") != 0 ||
            alloc_device_buf(&d_cub_temp, need_cub, "d_cub_temp") != 0) {
            release_buffers();
            return 4;
        }
        if (pool_bytes > 0ULL) {
            if (alloc_device_buf(reinterpret_cast<void**>(&d_pool), static_cast<size_t>(pool_bytes), "d_pool") != 0) {
                release_buffers();
                return 4;
            }
            pool_limbs = pool_bytes / sizeof(uint64_t);
        }

        n_fft_cap = n_fft_worst;
        cap_tiles = tiles;
        cub_temp_bytes = need_cub;
        return 0;
    }

    int check_sticky_carry_error() {
        int err_flag = 0;
        CRT_CUDA_CHECK_RET(cudaMemcpy(&err_flag, d_carry_err, sizeof(int), cudaMemcpyDeviceToHost), 4);
        if (err_flag != 0) {
            std::fprintf(stderr, "fib_cuda: CarryOp final carry mismatch detected on GPU\n");
            return 3;
        }
        return 0;
    }

    int run_tile_scan(uint64_t num_tiles, uint8_t init_op) {
        size_t scan_bytes = cub_temp_bytes;
        CRT_CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_tile_in, d_tile_out, CarryOp{}, init_op, static_cast<int>(num_tiles)), 4);
        return 0;
    }

    // Squares d_op (op_len limbs, op_bitlen) into 48-bit words residing in d_ntt2[0..n_fft-1].
    // Uses dual unpack + concurrent p1/p2 streams + fused DIF/sqr/DIT roundtrip kernel.
    int square_to_words(const uint64_t* d_op, uint64_t op_len, uint64_t op_bitlen,
                        bool capture_mod, uint64_t& captured_mod, uint64_t& out_n_fft) {
        if (op_len == 0ULL || op_bitlen == 0ULL) {
            if (capture_mod) {
                captured_mod = 0ULL;
            }
            out_n_fft = 0ULL;
            return 0;
        }

        uint64_t l_words = ntt_num_words_48(op_bitlen);
        uint64_t n_fft = ntt_next_mixed_len(l_words);
        if (n_fft > n_fft_cap) {
            std::fprintf(stderr, "fib_cuda: dynamic NTT size %" PRIu64 " exceeds reserved %" PRIu64 "\n",
                         n_fft, n_fft_cap);
            return 4;
        }
        if (ntt_plan_configure_inplace(plan, n_fft) != 0) {
            return 4;
        }

        if (capture_mod) {
            if (gpu_reduce_mod_pint_dev(d_op, op_len, d_halo, 2ULL * cap_tiles, captured_mod) != 0) {
                return 4;
            }
        }

        // Single-pass dual unpack into d_ntt1 and d_ntt2 on default stream.
        if (ntt_unpack_64to48_dual_gpu(d_op, static_cast<size_t>(op_len), op_bitlen, n_fft, d_ntt1, d_ntt2) != 0) {
            return 4;
        }

        // Overlap p1 (d_ntt1) and p2 (d_ntt2) fused square NTTs on concurrent non-blocking streams.
        CRT_CUDA_CHECK_RET(cudaEventRecord(ev_unpack, nullptr), 4);
        CRT_CUDA_CHECK_RET(cudaStreamWaitEvent(stream_p1, ev_unpack, 0), 4);
        CRT_CUDA_CHECK_RET(cudaStreamWaitEvent(stream_p2, ev_unpack, 0), 4);

        if (ntt_4step_square_gpu(plan, d_ntt1, 0, stream_p1) != 0 ||
            ntt_4step_square_gpu(plan, d_ntt2, 1, stream_p2) != 0) {
            return 4;
        }

        CRT_CUDA_CHECK_RET(cudaEventRecord(ev_p1, stream_p1), 4);
        CRT_CUDA_CHECK_RET(cudaEventRecord(ev_p2, stream_p2), 4);
        CRT_CUDA_CHECK_RET(cudaStreamWaitEvent(nullptr, ev_p1, 0), 4);
        CRT_CUDA_CHECK_RET(cudaStreamWaitEvent(nullptr, ev_p2, 0), 4);

        // CRT + CarryOp (Phase 1 read-only -> CUB scan -> Phase 2 writes 48-bit words into d_ntt2).
        uint64_t tiles = ntt_num_tiles(n_fft);
        k_crt_carry_phase1<<<tiles, kTileSize>>>(d_ntt1, d_ntt2, n_fft, d_tile_in, d_halo);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        if (run_tile_scan(tiles, INIT_CARRY) != 0) {
            return 4;
        }

        k_crt_carry_phase2<<<tiles, kTileSize>>>(
            d_ntt1, d_ntt2, n_fft, d_tile_in, d_tile_out, tiles, d_halo, d_ntt2, d_carry_err);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        out_n_fft = n_fft;
        return 0;
    }

    int run_u64_add(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_add_tile_prep<<<tiles, kTileSize>>>(a, an, b, bn, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        if (run_tile_scan(tiles, INIT_CARRY) != 0) {
            return 4;
        }
        k_u64_add_tile_apply<<<tiles, kTileSize>>>(a, an, out, d_tile_in, d_tile_out, tiles, m_len, d_carry_err);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }

    int run_takahashi_odd(const uint64_t* sa, uint64_t san, const uint64_t* sc, uint64_t scn,
                          int s_even, uint64_t* out, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_tak_odd_tile_prep<<<tiles, kTileSize>>>(sa, san, sc, scn, s_even, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        uint8_t init_op = s_even ? 0x02u : INIT_CARRY;
        if (run_tile_scan(tiles, init_op) != 0) {
            return 4;
        }
        k_u64_tak_odd_tile_apply<<<tiles, kTileSize>>>(
            sa, san, s_even, out, d_tile_in, d_tile_out, tiles, m_len, d_carry_err);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }

    int run_u64_sub(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, bool out_is_a, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_sub_tile_prep<<<tiles, kTileSize>>>(a, an, b, bn, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        if (run_tile_scan(tiles, 0x02u) != 0) {
            return 4;
        }
        const uint64_t* ref = out_is_a ? b : a;
        uint64_t ref_len = out_is_a ? bn : an;
        k_u64_sub_tile_apply<<<tiles, kTileSize>>>(
            ref, ref_len, out_is_a, out, d_tile_in, d_tile_out, tiles, m_len, d_carry_err);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }
};

double crt_elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

// Executes Takahashi steps i = start_bit..0 in VRAM, leaving final F(n) in ws.d_ntt1 (out_fn_len)
// and F(n-1) in ws.d_ntt2 (out_fnm1_len). Zero cudaMalloc/cudaFree inside the loop.
int ntt_exec_gpu_loop(NttWorkspace& ws,
                      uint64_t n,
                      int start_bit,
                      int s_init,
                      const std::vector<uint64_t>& a_init,
                      const std::vector<uint64_t>& c_init,
                      bool inject_fault,
                      uint64_t& out_fn_len,
                      uint64_t& out_fn_top,
                      uint64_t& out_fnm1_len,
                      uint64_t& out_last_a_mod,
                      uint64_t& out_last_c_mod,
                      int& out_last_s_in) {
    if (start_bit < 0) {
        return 4;
    }

    uint64_t est_final_bits = estimate_fib_bitlen(n);
    uint64_t est_final_limbs = (est_final_bits == 0ULL) ? 0ULL : ((est_final_bits - 1ULL) / 64ULL + 1ULL);
    uint64_t s_final_bytes = est_final_limbs * 8ULL;

    uint64_t final_half_bits = (est_final_bits / 2ULL) + 64ULL;
    uint64_t l_worst = ntt_num_words_48(final_half_bits);
    uint64_t n_fft_worst = ntt_next_mixed_len(l_worst);
    uint64_t init_bytes = (a_init.size() + c_init.size()) * sizeof(uint64_t);
    if (ws.init_for_worst(n_fft_worst, s_final_bytes, init_bytes) != 0) {
        return 4;
    }

    uint64_t an = static_cast<uint64_t>(a_init.size());
    uint64_t cn = static_cast<uint64_t>(c_init.size());
    if (an + cn > ws.pool_limbs) {
        std::fprintf(stderr, "fib_cuda: initial operands exceed operand pool\n");
        return 4;
    }

    uint64_t* d_a = ws.d_pool;
    uint64_t* d_c = ws.d_pool + (ws.pool_limbs - cn);
    uint64_t a_top = (an > 0ULL) ? a_init[static_cast<size_t>(an - 1ULL)] : 0ULL;
    uint64_t c_top = (cn > 0ULL) ? c_init[static_cast<size_t>(cn - 1ULL)] : 0ULL;

    if (an > 0ULL) {
        CRT_CUDA_CHECK_RET(cudaMemcpy(d_a, a_init.data(), static_cast<size_t>(an) * sizeof(uint64_t),
                                      cudaMemcpyHostToDevice), 4);
    }
    if (cn > 0ULL) {
        CRT_CUDA_CHECK_RET(cudaMemcpy(d_c, c_init.data(), static_cast<size_t>(cn) * sizeof(uint64_t),
                                      cudaMemcpyHostToDevice), 4);
    }

    int s = s_init;
    out_last_a_mod = 0ULL;
    out_last_c_mod = 0ULL;
    out_last_s_in = s_init;
    out_fn_top = 0ULL;

    for (int i = start_bit; i >= 0; --i) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        bool is_last = (i == 0);

        uint64_t a_bitlen = (an == 0ULL) ? 0ULL : ((an - 1ULL) * 64ULL + u64_bitlen(a_top));
        if (is_last) {
            out_last_s_in = s;
        }

        uint64_t n_fft_a = 0ULL;
        int rc = ws.square_to_words(d_a, an, a_bitlen, is_last, out_last_a_mod, n_fft_a);
        if (rc != 0) {
            return rc;
        }

        // d_a (at d_pool + 0) is dead after square_to_words; pack d_sa directly into d_pool + 0.
        uint64_t san_cap = (n_fft_a > 0ULL)
            ? std::min((n_fft_a * 3ULL) / 4ULL, (2ULL * a_bitlen + 63ULL) / 64ULL)
            : 0ULL;
        if (cn >= ws.pool_limbs || san_cap > ws.pool_limbs - cn) {
            std::fprintf(stderr,
                         "fib_cuda: NTT operand pool overflow (san_cap=%" PRIu64
                         ", cn=%" PRIu64 ", pool_limbs=%" PRIu64 ")\n",
                         san_cap, cn, ws.pool_limbs);
            return 4;
        }

        uint64_t* d_sa = ws.d_pool;
        uint64_t san = 0ULL;
        uint64_t sa_top = 0ULL;
        if (san_cap > 0ULL) {
            uint64_t triplets = (san_cap + 2ULL) / 3ULL;
            k_pack_48_to_64_triplet<<<grid_for_tile(triplets), kTileSize>>>(ws.d_ntt2, n_fft_a, d_sa, san_cap);
            CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
            if (gpu_find_norm_len_and_top(d_sa, san_cap, ws.d_u64_scalar, san, sa_top) != 0) {
                return 4;
            }
        }
        if (is_last && inject_fault && san > 0ULL) {
            k_xor_bit0<<<1, 1>>>(d_sa);
            CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        }

        uint64_t c_bitlen = (cn == 0ULL) ? 0ULL : ((cn - 1ULL) * 64ULL + u64_bitlen(c_top));
        uint64_t n_fft_c = 0ULL;
        rc = ws.square_to_words(d_c, cn, c_bitlen, is_last, out_last_c_mod, n_fft_c);
        if (rc != 0) {
            return rc;
        }

        uint64_t scn_cap = (n_fft_c > 0ULL)
            ? std::min((n_fft_c * 3ULL) / 4ULL, (2ULL * c_bitlen + 63ULL) / 64ULL)
            : 0ULL;
        uint64_t* d_sc = ws.d_ntt1;
        uint64_t scn = 0ULL;
        uint64_t sc_top = 0ULL;
        if (scn_cap > 0ULL) {
            uint64_t triplets = (scn_cap + 2ULL) / 3ULL;
            k_pack_48_to_64_triplet<<<grid_for_tile(triplets), kTileSize>>>(ws.d_ntt2, n_fft_c, d_sc, scn_cap);
            CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
            if (gpu_find_norm_len_and_top(d_sc, scn_cap, ws.d_u64_scalar, scn, sc_top) != 0) {
                return 4;
            }
        } else {
            CRT_CUDA_CHECK_RET(cudaMemset(d_sc, 0, sizeof(uint64_t)), 4);
        }

        // Takahashi combinations strictly inside (d_ntt1, d_ntt2) + d_sa (in d_pool):
        // 1) F(2k - 1) = S_a + S_c -> d_ntt2 (written across all 0..m_len-1).
        uint64_t m_len = san + 1ULL;
        uint64_t* d_f2km1 = ws.d_ntt2;
        uint64_t* d_f2kp1 = ws.d_ntt1;

        rc = ws.run_u64_add(d_sa, san, d_sc, scn, d_f2km1, m_len);
        if (rc != 0) {
            return rc;
        }

        // 2) F(2k + 1) = 4*S_a - S_c + 2*(-1)^k -> in-place into d_ntt1 (written across all 0..m_len-1).
        rc = ws.run_takahashi_odd(d_sa, san, d_sc, scn, ((s & 1) == 0) ? 1 : 0, d_f2kp1, m_len);
        if (rc != 0) {
            return rc;
        }

        // 3) F(2k) = F(2k + 1) - F(2k - 1) -> in-place into d_ntt1 (bit_i==0) or d_ntt2 (bit_i==1).
        // Both d_f2kp1 and d_f2km1 are zero-extended to m_len, avoiding intermediate find_norm_len calls.
        if (bit_i == 0) {
            rc = ws.run_u64_sub(d_f2kp1, m_len, d_f2km1, m_len, ws.d_ntt1, true, m_len);
            s = 0;
        } else {
            rc = ws.run_u64_sub(d_f2kp1, m_len, d_f2km1, m_len, ws.d_ntt2, false, m_len);
            s = 1;
        }
        if (rc != 0) {
            return rc;
        }

        // Normalize next (a in d_ntt1, c in d_ntt2) and capture top limbs simultaneously.
        if (gpu_find_norm_len_and_top(ws.d_ntt1, m_len, ws.d_u64_scalar, an, a_top) != 0 ||
            gpu_find_norm_len_and_top(ws.d_ntt2, m_len, ws.d_u64_scalar, cn, c_top) != 0) {
            return 4;
        }

        if (is_last) {
            out_fn_len = an;
            out_fn_top = a_top;
            out_fnm1_len = cn;
        } else {
            if (an + cn > ws.pool_limbs) {
                std::fprintf(stderr, "fib_cuda: next operands exceed operand pool\n");
                return 4;
            }
            d_a = ws.d_pool;
            d_c = ws.d_pool + (ws.pool_limbs - cn);
            if (an > 0ULL) {
                CRT_CUDA_CHECK_RET(cudaMemcpyAsync(
                    d_a, ws.d_ntt1, static_cast<size_t>(an) * sizeof(uint64_t),
                    cudaMemcpyDeviceToDevice, nullptr), 4);
            }
            if (cn > 0ULL) {
                CRT_CUDA_CHECK_RET(cudaMemcpyAsync(
                    d_c, ws.d_ntt2, static_cast<size_t>(cn) * sizeof(uint64_t),
                    cudaMemcpyDeviceToDevice, nullptr), 4);
            }
        }
    }

    return ws.check_sticky_carry_error();
}

} // namespace

// --- Shared GPU helpers declared in carry_cub.cuh ---

int gpu_find_norm_len_and_top(const uint64_t* d_limbs, uint64_t cap,
                              unsigned long long* d_scalar,
                              uint64_t& out_len, uint64_t& out_top_limb) {
    out_len = 0ULL;
    out_top_limb = 0ULL;
    if (cap == 0ULL || d_limbs == nullptr) {
        return 0;
    }

    // Fast tail short-circuit (<= 64 limbs = 512 bytes D2H, 0 kernel launch in the common Takahashi case).
    constexpr uint64_t kTailLimbs = 64ULL;
    uint64_t tail = std::min(cap, kTailLimbs);
    uint64_t tail_start = cap - tail;
    uint64_t h_tail[kTailLimbs];
    CRT_CUDA_CHECK_RET(cudaMemcpy(h_tail, d_limbs + tail_start,
                                  static_cast<size_t>(tail) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost), 4);
    for (uint64_t k = tail; k > 0ULL; --k) {
        if (h_tail[k - 1ULL] != 0ULL) {
            out_len = tail_start + k;
            out_top_limb = h_tail[k - 1ULL];
            return 0;
        }
    }
    if (tail_start == 0ULL) {
        return 0;
    }

    // Fallback: block-reduced GPU scan over [0 .. tail_start).
    if (d_scalar == nullptr) {
        return 4;
    }
    CRT_CUDA_CHECK_RET(cudaMemset(d_scalar, 0, sizeof(unsigned long long)), 4);
    k_find_max_nonzero_idx_block<<<grid_for_tile(tail_start), kTileSize>>>(d_limbs, tail_start, d_scalar);
    CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
    unsigned long long res = 0ULL;
    CRT_CUDA_CHECK_RET(cudaMemcpy(&res, d_scalar, sizeof(unsigned long long), cudaMemcpyDeviceToHost), 4);
    out_len = static_cast<uint64_t>(res);
    if (out_len > 0ULL) {
        CRT_CUDA_CHECK_RET(cudaMemcpy(&out_top_limb, d_limbs + (out_len - 1ULL),
                                      sizeof(uint64_t), cudaMemcpyDeviceToHost), 4);
    }
    return 0;
}

int gpu_reduce_mod_pint_dev(const uint64_t* d_limbs, uint64_t len,
                            uint64_t* d_scratch, uint64_t scratch_u64_cap,
                            uint64_t& out_mod) {
    if (len == 0ULL || d_limbs == nullptr) {
        out_mod = 0ULL;
        return 0;
    }
    uint64_t num_blocks = grid_for_tile(len);
    bool use_l2 = (num_blocks > 4096ULL);
    uint64_t l2_blocks = use_l2 ? grid_for_tile(num_blocks) : 0ULL;
    uint64_t total_slots = num_blocks + l2_blocks;

    uint64_t* d_mods = nullptr;
    bool free_tmp = false;
    if (d_scratch != nullptr && total_slots <= scratch_u64_cap) {
        d_mods = d_scratch;
    } else {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_mods, static_cast<size_t>(total_slots) * sizeof(uint64_t)), 4);
        free_tmp = true;
    }

    k_reduce_mod_pint_blocks<<<num_blocks, kTileSize>>>(d_limbs, len, d_mods);
    cudaError_t kerr = cudaGetLastError();
    if (kerr != cudaSuccess) {
        if (free_tmp) { cudaFree(d_mods); }
        std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_pint_blocks: %s\n", cudaGetErrorString(kerr));
        return 4;
    }

    const uint64_t* d_host_src = d_mods;
    uint64_t host_count = num_blocks;
    uint64_t stride_factor = 1ULL << 36;
    if (use_l2) {
        uint64_t* d_l2 = d_mods + num_blocks;
        k_reduce_mod_pint_level2<<<l2_blocks, kTileSize>>>(d_mods, num_blocks, d_l2);
        kerr = cudaGetLastError();
        if (kerr != cudaSuccess) {
            if (free_tmp) { cudaFree(d_mods); }
            std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_pint_level2: %s\n", cudaGetErrorString(kerr));
            return 4;
        }
        d_host_src = d_l2;
        host_count = l2_blocks;
        stride_factor = 1ULL << 5; // 2^(36 * 256) mod (2^61 - 1)
    }

    std::vector<uint64_t> h_mods(static_cast<size_t>(host_count));
    cudaError_t cerr = cudaMemcpy(h_mods.data(), d_host_src,
                                  static_cast<size_t>(host_count) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost);
    if (free_tmp) {
        cudaFree(d_mods);
    }
    if (cerr != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: CUDA error copying block mods: %s\n", cudaGetErrorString(cerr));
        return 4;
    }
    out_mod = ntt_combine_block_mods_pint_stride(h_mods.data(), h_mods.size(), stride_factor);
    return 0;
}

int gpu_reduce_mod_u64_dev(const uint64_t* d_limbs, uint64_t len, uint64_t mod,
                           uint64_t* d_scratch, uint64_t scratch_u64_cap,
                           uint64_t& out_mod) {
    if (len == 0ULL || d_limbs == nullptr || mod <= 1ULL) {
        out_mod = 0ULL;
        return 0;
    }
    if (mod == P_INT_MOD) {
        return gpu_reduce_mod_pint_dev(d_limbs, len, d_scratch, scratch_u64_cap, out_mod);
    }

    // Factor out powers of 2: mod = 2^s * odd_m.
    // Handles odd primes AND even moduli like MOD18 = 2^18 * 5^18 with zero GPU divisions!
    if (mod < (1ULL << 63)) {
        unsigned int s = static_cast<unsigned int>(__builtin_ctzll(mod));
        uint64_t odd_m = mod >> s;
        if (s == 0u) {
            return gpu_reduce_mod_odd_mont_impl(d_limbs, len, odd_m, d_scratch, scratch_u64_cap, out_mod);
        }
        uint64_t limb0 = 0ULL;
        CRT_CUDA_CHECK_RET(cudaMemcpy(&limb0, d_limbs, sizeof(uint64_t), cudaMemcpyDeviceToHost), 4);
        uint64_t mask2s = (1ULL << s) - 1ULL;
        uint64_t r2 = limb0 & mask2s;
        if (odd_m == 1ULL) {
            out_mod = r2;
            return 0;
        }
        uint64_t r_odd = 0ULL;
        if (gpu_reduce_mod_odd_mont_impl(d_limbs, len, odd_m, d_scratch, scratch_u64_cap, r_odd) != 0) {
            return 4;
        }
        uint64_t inv_odd = (0ULL - mont_neg_inv_u64(odd_m)) & mask2s;
        uint64_t k = ((r2 - (r_odd & mask2s)) * inv_odd) & mask2s;
        out_mod = r_odd + k * odd_m;
        return 0;
    }

    // Fallback for arbitrary mod >= 2^63 (precomputed powers in c_red_pows[0]).
    uint64_t r64 = static_cast<uint64_t>((static_cast<ntt_u128_t>(1ULL) << 64) % mod);
    uint64_t num_blocks = grid_for_tile(len);
    bool use_l2 = (num_blocks > 4096ULL);
    uint64_t l2_blocks = use_l2 ? grid_for_tile(num_blocks) : 0ULL;
    uint64_t total_slots = num_blocks + l2_blocks;

    uint64_t* d_mods = nullptr;
    bool free_tmp = false;
    if (d_scratch != nullptr && total_slots <= scratch_u64_cap) {
        d_mods = d_scratch;
    } else {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_mods, static_cast<size_t>(total_slots) * sizeof(uint64_t)), 4);
        free_tmp = true;
    }

    auto cleanup_tmp = [&]() {
        if (free_tmp && d_mods != nullptr) {
            cudaFree(d_mods);
            d_mods = nullptr;
        }
    };

    uint64_t h_pows[kTileSize];
    h_pows[0] = 1ULL;
    for (uint32_t i = 1u; i < kTileSize; ++i) {
        h_pows[i] = mulmod_u64(h_pows[i - 1u], r64, mod);
    }
    if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows), 0) != cudaSuccess) {
        cleanup_tmp();
        return 4;
    }

    k_reduce_mod_u64_gen<<<num_blocks, kTileSize>>>(d_limbs, len, mod, d_mods);
    if (cudaGetLastError() != cudaSuccess) {
        cleanup_tmp();
        return 4;
    }

    uint64_t r_block = powmod_u64(r64, NTT_B_TILE, mod);
    const uint64_t* d_host_src = d_mods;
    uint64_t host_count = num_blocks;
    uint64_t combine_stride = r_block;
    if (use_l2) {
        h_pows[0] = 1ULL;
        for (uint32_t i = 1u; i < kTileSize; ++i) {
            h_pows[i] = mulmod_u64(h_pows[i - 1u], r_block, mod);
        }
        if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows), 0) != cudaSuccess) {
            cleanup_tmp();
            return 4;
        }
        uint64_t* d_l2 = d_mods + num_blocks;
        k_reduce_mod_u64_gen<<<l2_blocks, kTileSize>>>(d_mods, num_blocks, mod, d_l2);
        if (cudaGetLastError() != cudaSuccess) {
            cleanup_tmp();
            return 4;
        }
        d_host_src = d_l2;
        host_count = l2_blocks;
        combine_stride = powmod_u64(r_block, NTT_B_TILE, mod);
    }

    std::vector<uint64_t> h_mods(static_cast<size_t>(host_count));
    cudaError_t cerr = cudaMemcpy(h_mods.data(), d_host_src,
                                  static_cast<size_t>(host_count) * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost);
    cleanup_tmp();
    if (cerr != cudaSuccess) {
        return 4;
    }
    uint64_t acc = 0ULL;
    for (size_t b = h_mods.size(); b > 0u; --b) {
        acc = static_cast<uint64_t>(
            (static_cast<ntt_u128_t>(acc) * combine_stride + (h_mods[b - 1u] % mod)) % mod);
    }
    out_mod = acc;
    return 0;
}

int gpu_reduce_mod_u64_batch8_dev(const uint64_t* d_limbs, uint64_t len,
                                  const uint64_t primes[8],
                                  uint64_t* d_scratch, uint64_t scratch_u64_cap,
                                  uint64_t out_mods[8]) {
    if (len == 0ULL || d_limbs == nullptr) {
        for (int p = 0; p < 8; ++p) {
            out_mods[p] = 0ULL;
        }
        return 0;
    }

    bool all_odd_lt63 = true;
    for (int p = 0; p < 8; ++p) {
        if (primes[p] < 3ULL || (primes[p] & 1ULL) == 0ULL || primes[p] >= (1ULL << 63)) {
            all_odd_lt63 = false;
            break;
        }
    }
    if (!all_odd_lt63) {
        for (int p = 0; p < 8; ++p) {
            if (gpu_reduce_mod_u64_dev(d_limbs, len, primes[p], d_scratch, scratch_u64_cap, out_mods[p]) != 0) {
                return 4;
            }
        }
        return 0;
    }

    uint64_t num_blocks = (len + kRedElemsPerBlock - 1ULL) / kRedElemsPerBlock;
    bool use_l2 = (num_blocks > 4096ULL);
    uint64_t l2_blocks = use_l2 ? ((num_blocks + kRedElemsPerBlock - 1ULL) / kRedElemsPerBlock) : 0ULL;
    uint64_t l1_total = 8ULL * num_blocks;
    uint64_t l2_total = 8ULL * l2_blocks;
    uint64_t total_slots = l1_total + l2_total;

    uint64_t* d_mods = nullptr;
    bool free_tmp = false;
    if (d_scratch != nullptr && total_slots <= scratch_u64_cap) {
        d_mods = d_scratch;
    } else {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_mods, static_cast<size_t>(total_slots) * sizeof(uint64_t)), 4);
        free_tmp = true;
    }

    auto cleanup_tmp = [&]() {
        if (free_tmp && d_mods != nullptr) {
            cudaFree(d_mods);
            d_mods = nullptr;
        }
    };

    uint64_t h_pows[8][kTileSize];
    RedPrimeParams h_params[8];
    uint64_t r64[8];
    uint64_t r_block[8];
    for (int p = 0; p < 8; ++p) {
        uint64_t mod = primes[p];
        r64[p] = static_cast<uint64_t>((static_cast<ntt_u128_t>(1ULL) << 64) % mod);
        uint64_t cur = r64[p]; // R * r64^0
        for (uint32_t i = 0u; i < kTileSize; ++i) {
            h_pows[p][i] = cur;
            cur = mulmod_u64(cur, r64[p], mod);
        }
        h_params[p].mod = mod;
        h_params[p].n_prime = mont_neg_inv_u64(mod);
        h_params[p].r_tile_mont = cur; // (r64^256 * R) mod mod
        h_params[p].pad = 0ULL;
        r_block[p] = powmod_u64(r64[p], kRedElemsPerBlock, mod);
    }

    if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows)) != cudaSuccess ||
        cudaMemcpyToSymbol(c_red_params, h_params, sizeof(h_params)) != cudaSuccess) {
        cleanup_tmp();
        return 4;
    }

    k_reduce_mod_batch8_mont<<<num_blocks, kTileSize>>>(d_limbs, len, num_blocks, d_mods);
    cudaError_t kerr = cudaGetLastError();
    if (kerr != cudaSuccess) {
        cleanup_tmp();
        std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_batch8_mont: %s\n", cudaGetErrorString(kerr));
        return 4;
    }

    const uint64_t* d_host_src = d_mods;
    uint64_t count_per_prime = num_blocks;
    uint64_t combine_stride[8];
    for (int p = 0; p < 8; ++p) {
        combine_stride[p] = r_block[p];
    }

    if (use_l2) {
        for (int p = 0; p < 8; ++p) {
            uint64_t mod = primes[p];
            uint64_t cur = r64[p]; // R * r_block^0
            for (uint32_t i = 0u; i < kTileSize; ++i) {
                h_pows[p][i] = cur;
                cur = mulmod_u64(cur, r_block[p], mod);
            }
            h_params[p].r_tile_mont = cur; // (r_block^256 * R) mod mod
            combine_stride[p] = powmod_u64(r_block[p], kRedElemsPerBlock, mod);
        }
        if (cudaMemcpyToSymbol(c_red_pows, h_pows, sizeof(h_pows)) != cudaSuccess ||
            cudaMemcpyToSymbol(c_red_params, h_params, sizeof(h_params)) != cudaSuccess) {
            cleanup_tmp();
            return 4;
        }
        uint64_t* d_l2 = d_mods + l1_total;
        dim3 grid_l2(static_cast<unsigned int>(l2_blocks), 8u);
        k_reduce_mod_batch8_mont_l2<<<grid_l2, kTileSize>>>(d_mods, num_blocks, l2_blocks, d_l2);
        kerr = cudaGetLastError();
        if (kerr != cudaSuccess) {
            cleanup_tmp();
            std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_batch8_mont_l2: %s\n",
                         cudaGetErrorString(kerr));
            return 4;
        }
        d_host_src = d_l2;
        count_per_prime = l2_blocks;
    }

    std::vector<uint64_t> h_mods(static_cast<size_t>(8ULL * count_per_prime));
    cudaError_t cerr = cudaMemcpy(h_mods.data(), d_host_src,
                                  h_mods.size() * sizeof(uint64_t),
                                  cudaMemcpyDeviceToHost);
    cleanup_tmp();
    if (cerr != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: CUDA error copying batch8 mods: %s\n", cudaGetErrorString(cerr));
        return 4;
    }

    for (int p = 0; p < 8; ++p) {
        uint64_t mod = primes[p];
        uint64_t stride = combine_stride[p];
        const uint64_t* slice = h_mods.data() + static_cast<size_t>(p) * static_cast<size_t>(count_per_prime);
        uint64_t acc = 0ULL;
        for (size_t b = static_cast<size_t>(count_per_prime); b > 0u; --b) {
            acc = static_cast<uint64_t>(
                (static_cast<ntt_u128_t>(acc) * stride + slice[b - 1u]) % mod);
        }
        out_mods[p] = acc;
    }
    return 0;
}

bool gpu_stream_sha256_pinned(const uint64_t* d_limbs, uint64_t n, uint64_t bitlen,
                              size_t num_limbs, char hex_out[65]) {
    if ((n == 0ULL) != (bitlen == 0ULL)) {
        return false;
    }
    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);
    Sha256Ctx ctx{};
    sha256_init(&ctx);
    sha256_update(&ctx, hdr, sizeof(hdr));

    if (bitlen == 0ULL) {
        if (num_limbs != 0u) {
            return false;
        }
        uint8_t digest[32];
        sha256_final(&ctx, digest);
        sha256_hex(digest, hex_out);
        return true;
    }
    size_t expected_limbs = static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
    if (num_limbs != expected_limbs || num_limbs == 0u || d_limbs == nullptr) {
        return false;
    }

    uint64_t top_limb = 0ULL;
    if (num_limbs <= kPinnedThresholdLimbs) {
        std::vector<uint64_t> buf(num_limbs);
        if (cudaMemcpy(buf.data(), d_limbs, num_limbs * sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
            return false;
        }
        top_limb = buf[num_limbs - 1u];
        sha256_update_limbs_le(&ctx, buf.data(), num_limbs);
    } else {
        // Double-buffered pinned host staging (<= 2 x 8 MiB = 16 MiB <= 64 MiB cap) + async D2H DMA.
        size_t half_limbs = (num_limbs + 1u) / 2u;
        size_t chunk_limbs = std::min(kPinnedDoubleBufLimbs, half_limbs);
        static_assert(2u * kPinnedDoubleBufLimbs * sizeof(uint64_t) <= (64ULL << 20),
                      "double-buffered pinned staging must stay <= 64 MiB");

        uint64_t* h_buf[2] = {nullptr, nullptr};
        cudaStream_t stream = nullptr;
        cudaEvent_t ev[2] = {nullptr, nullptr};

        auto cleanup = [&]() {
            // Drain any in-flight async D2H DMA before freeing pinned host buffers or destroying the stream.
            if (stream != nullptr) (void)cudaStreamSynchronize(stream);
            if (ev[0] != nullptr) cudaEventDestroy(ev[0]);
            if (ev[1] != nullptr) cudaEventDestroy(ev[1]);
            if (stream != nullptr) cudaStreamDestroy(stream);
            if (h_buf[0] != nullptr) cudaFreeHost(h_buf[0]);
            if (h_buf[1] != nullptr) cudaFreeHost(h_buf[1]);
        };

        bool pinned_ok =
            cudaMallocHost(&h_buf[0], chunk_limbs * sizeof(uint64_t)) == cudaSuccess &&
            cudaMallocHost(&h_buf[1], chunk_limbs * sizeof(uint64_t)) == cudaSuccess &&
            cudaStreamCreateWithFlags(&stream, cudaStreamNonBlocking) == cudaSuccess &&
            cudaEventCreateWithFlags(&ev[0], cudaEventDisableTiming) == cudaSuccess &&
            cudaEventCreateWithFlags(&ev[1], cudaEventDisableTiming) == cudaSuccess;

        if (!pinned_ok) {
            cleanup();
            auto read_fallback = [&](size_t start, size_t count, uint64_t* dst) -> bool {
                if (count == 0u) return true;
                return cudaMemcpy(dst, d_limbs + start, count * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess;
            };
            return compute_fibc_sha256_streamed(n, bitlen, num_limbs, read_fallback, hex_out);
        }

        // Wait for any prior default-stream GPU work before starting async D2H on non-blocking stream.
        cudaEvent_t ev_ready = nullptr;
        if (cudaEventCreateWithFlags(&ev_ready, cudaEventDisableTiming) != cudaSuccess ||
            cudaEventRecord(ev_ready, nullptr) != cudaSuccess ||
            cudaStreamWaitEvent(stream, ev_ready, 0) != cudaSuccess) {
            if (ev_ready != nullptr) cudaEventDestroy(ev_ready);
            cleanup();
            return false;
        }
        cudaEventDestroy(ev_ready);

        size_t idx = 0u;
        size_t take0 = std::min(chunk_limbs, num_limbs);
        if (cudaMemcpyAsync(h_buf[0], d_limbs, take0 * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream) != cudaSuccess ||
            cudaEventRecord(ev[0], stream) != cudaSuccess) {
            cleanup();
            return false;
        }

        int cur = 0;
        size_t cur_take = take0;
        idx = take0;
        bool ok = true;
        while (ok) {
            int nxt = 1 - cur;
            size_t nxt_take = (idx < num_limbs) ? std::min(chunk_limbs, num_limbs - idx) : 0u;
            if (nxt_take > 0u) {
                if (cudaMemcpyAsync(h_buf[nxt], d_limbs + idx, nxt_take * sizeof(uint64_t),
                                    cudaMemcpyDeviceToHost, stream) != cudaSuccess ||
                    cudaEventRecord(ev[nxt], stream) != cudaSuccess) {
                    ok = false;
                    break;
                }
            }
            if (cudaEventSynchronize(ev[cur]) != cudaSuccess) {
                ok = false;
                break;
            }
            if (nxt_take == 0u) {
                top_limb = h_buf[cur][cur_take - 1u];
            }
            sha256_update_limbs_le(&ctx, h_buf[cur], cur_take);
            if (nxt_take == 0u) {
                break;
            }
            cur = nxt;
            cur_take = nxt_take;
            idx += nxt_take;
        }
        cleanup();
        if (!ok) {
            return false;
        }
    }

    if (top_limb == 0ULL) {
        return false;
    }
    uint64_t actual_bitlen = static_cast<uint64_t>(num_limbs - 1u) * 64ULL + u64_bitlen(top_limb);
    if (actual_bitlen != bitlen) {
        return false;
    }
    uint8_t digest[32];
    sha256_final(&ctx, digest);
    sha256_hex(digest, hex_out);
    return true;
}

bool gpu_stream_write_fibc_pinned(const char* path, const uint64_t* d_limbs,
                                  uint64_t n, uint64_t bitlen, size_t num_limbs,
                                  bool use_zstd) {
    if (path == nullptr || path[0] == '\0' || (n == 0ULL) != (bitlen == 0ULL)) {
        return false;
    }
    if (bitlen == 0ULL) {
        if (num_limbs != 0u) {
            return false;
        }
        return write_fibc_file(path, n, bitlen, nullptr, 0u, use_zstd);
    }
    size_t expected_limbs = static_cast<size_t>((bitlen - 1ULL) / 64ULL + 1ULL);
    if (num_limbs != expected_limbs || num_limbs == 0u || d_limbs == nullptr) {
        return false;
    }

    if (num_limbs <= kPinnedThresholdLimbs) {
        std::vector<uint64_t> buf(num_limbs);
        if (cudaMemcpy(buf.data(), d_limbs, num_limbs * sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
            return false;
        }
        return write_fibc_file(path, n, bitlen, buf.data(), num_limbs, use_zstd);
    }

    size_t half_limbs = (num_limbs + 1u) / 2u;
    size_t chunk_limbs = std::min(kPinnedDoubleBufLimbs, half_limbs);

    uint64_t* h_buf[2] = {nullptr, nullptr};
    cudaStream_t stream = nullptr;
    cudaEvent_t ev[2] = {nullptr, nullptr};

    auto cleanup_cuda = [&]() {
        // Drain any in-flight async D2H DMA before freeing pinned host buffers or destroying the stream.
        if (stream != nullptr) (void)cudaStreamSynchronize(stream);
        if (ev[0] != nullptr) cudaEventDestroy(ev[0]);
        if (ev[1] != nullptr) cudaEventDestroy(ev[1]);
        if (stream != nullptr) cudaStreamDestroy(stream);
        if (h_buf[0] != nullptr) cudaFreeHost(h_buf[0]);
        if (h_buf[1] != nullptr) cudaFreeHost(h_buf[1]);
    };

    bool pinned_ok =
        cudaMallocHost(&h_buf[0], chunk_limbs * sizeof(uint64_t)) == cudaSuccess &&
        cudaMallocHost(&h_buf[1], chunk_limbs * sizeof(uint64_t)) == cudaSuccess &&
        cudaStreamCreateWithFlags(&stream, cudaStreamNonBlocking) == cudaSuccess &&
        cudaEventCreateWithFlags(&ev[0], cudaEventDisableTiming) == cudaSuccess &&
        cudaEventCreateWithFlags(&ev[1], cudaEventDisableTiming) == cudaSuccess;

    if (!pinned_ok) {
        cleanup_cuda();
        auto read_fallback = [&](size_t start, size_t count, uint64_t* dst) -> bool {
            if (count == 0u) return true;
            return cudaMemcpy(dst, d_limbs + start, count * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess;
        };
        return write_fibc_file_streamed(path, n, bitlen, num_limbs, read_fallback, use_zstd);
    }

    cudaEvent_t ev_ready = nullptr;
    if (cudaEventCreateWithFlags(&ev_ready, cudaEventDisableTiming) != cudaSuccess ||
        cudaEventRecord(ev_ready, nullptr) != cudaSuccess ||
        cudaStreamWaitEvent(stream, ev_ready, 0) != cudaSuccess) {
        if (ev_ready != nullptr) cudaEventDestroy(ev_ready);
        cleanup_cuda();
        return false;
    }
    cudaEventDestroy(ev_ready);

    uint8_t hdr[24];
    encode_fibc_header(hdr, n, bitlen);
    FILE* fp = std::fopen(path, "wb");
    if (fp == nullptr) {
        cleanup_cuda();
        return false;
    }

    ZSTD_CCtx* cctx = nullptr;
    std::vector<uint8_t> out_buf;
    size_t out_cap = 0u;
    bool ok = true;

    if (!use_zstd) {
        if (std::fwrite(hdr, 1, sizeof(hdr), fp) != sizeof(hdr)) {
            ok = false;
        }
    } else {
        out_cap = ZSTD_CStreamOutSize();
        out_buf.resize(out_cap);
        cctx = ZSTD_createCCtx();
        if (cctx == nullptr ||
            ZSTD_isError(ZSTD_CCtx_setParameter(cctx, ZSTD_c_checksumFlag, 1)) ||
            !zstd_write_chunk(cctx, fp, hdr, sizeof(hdr), out_buf.data(), out_cap, ZSTD_e_continue)) {
            ok = false;
        }
    }

    uint64_t top_limb = 0ULL;
    size_t take0 = std::min(chunk_limbs, num_limbs);
    if (ok && (cudaMemcpyAsync(h_buf[0], d_limbs, take0 * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream) != cudaSuccess ||
               cudaEventRecord(ev[0], stream) != cudaSuccess)) {
        ok = false;
    }

    int cur = 0;
    size_t cur_take = take0;
    size_t idx = take0;
    while (ok) {
        int nxt = 1 - cur;
        size_t nxt_take = (idx < num_limbs) ? std::min(chunk_limbs, num_limbs - idx) : 0u;
        if (nxt_take > 0u) {
            if (cudaMemcpyAsync(h_buf[nxt], d_limbs + idx, nxt_take * sizeof(uint64_t),
                                cudaMemcpyDeviceToHost, stream) != cudaSuccess ||
                cudaEventRecord(ev[nxt], stream) != cudaSuccess) {
                ok = false;
                break;
            }
        }
        if (cudaEventSynchronize(ev[cur]) != cudaSuccess) {
            ok = false;
            break;
        }
        bool is_final = (nxt_take == 0u);
        if (is_final) {
            top_limb = h_buf[cur][cur_take - 1u];
        }
        if (!use_zstd) {
            ok = write_limbs_raw_le(fp, h_buf[cur], cur_take);
        } else {
            ok = write_limbs_zstd_le(cctx, fp, h_buf[cur], cur_take, out_buf.data(), out_cap, is_final);
        }
        if (is_final) {
            break;
        }
        cur = nxt;
        cur_take = nxt_take;
        idx += nxt_take;
    }

    if (cctx != nullptr) {
        ZSTD_freeCCtx(cctx);
    }
    cleanup_cuda();

    if (ok) {
        if (top_limb == 0ULL ||
            (static_cast<uint64_t>(num_limbs - 1u) * 64ULL + u64_bitlen(top_limb)) != bitlen) {
            ok = false;
        }
    }
    if (std::ferror(fp) != 0) {
        ok = false;
    }
    if (std::fflush(fp) != 0) {
        ok = false;
    }
    if (std::fclose(fp) != 0) {
        ok = false;
    }
    if (!ok) {
        unlink(path);
    }
    return ok;
}

int check_ntt_device_preflight() {
    int dev_count = 0;
    cudaError_t err = cudaGetDeviceCount(&dev_count);
    if (err != cudaSuccess || dev_count <= 0) {
        std::fprintf(stderr,
                     "fib_cuda: no CUDA GPU device available (%s)\n",
                     (err != cudaSuccess) ? cudaGetErrorString(err) : "device count = 0");
        return 4;
    }
    return 0;
}

uint64_t ntt_max_supported_n_for_vram(uint64_t free_bytes, size_t cub_temp_bytes) {
    uint64_t lo = 0ULL;
    uint64_t hi = 222790000000ULL; // N <= 3*2^30 CRT acyclic cap
    while (lo < hi) {
        uint64_t mid = lo + (hi - lo + 1ULL) / 2ULL;
        uint64_t bits = estimate_fib_bitlen(mid);
        uint64_t limbs = (bits == 0ULL) ? 0ULL : ((bits - 1ULL) / 64ULL + 1ULL);
        uint64_t s_bytes = limbs * 8ULL;
        uint64_t half_bits = (bits / 2ULL) + 64ULL;
        uint64_t l_words = ntt_num_words_48(half_bits);
        uint64_t n_fft = ntt_next_mixed_len(l_words);
        if (n_fft > NTT_J3_MAX_N) {
            hi = mid - 1ULL;
            continue;
        }
        uint64_t req = ntt_vram_alloc_bytes(n_fft, s_bytes, ntt_twiddle_reserved_bytes(n_fft), cub_temp_bytes);
        if (ntt_vram_fits(req, free_bytes)) {
            lo = mid;
        } else {
            hi = mid - 1ULL;
        }
    }
    return lo;
}

int ntt_run_gpu_takahashi(uint64_t n,
                          int start_bit,
                          int s_init,
                          const std::vector<uint64_t>& a_init,
                          const std::vector<uint64_t>& c_init,
                          bool inject_fault,
                          NttComputeResult& out_res) {
    NttWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t final_fn_len = 0ULL;
    uint64_t final_fn_top = 0ULL;
    uint64_t final_fnm1_len = 0ULL;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;
    int rc = ntt_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init, inject_fault,
                               final_fn_len, final_fn_top, final_fnm1_len,
                               last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t fn_mod_pint = 0ULL;
    uint64_t fnm1_mod_pint = 0ULL;
    if (gpu_reduce_mod_pint_dev(ws.d_ntt1, final_fn_len, ws.d_halo, 2ULL * ws.cap_tiles, fn_mod_pint) != 0 ||
        gpu_reduce_mod_pint_dev(ws.d_ntt2, final_fnm1_len, ws.d_halo, 2ULL * ws.cap_tiles, fnm1_mod_pint) != 0) {
        return 4;
    }

    out_res.fn.resize(static_cast<size_t>(final_fn_len));
    out_res.fnm1.resize(static_cast<size_t>(final_fnm1_len));
    if (final_fn_len > 0ULL &&
        cudaMemcpy(out_res.fn.data(), ws.d_ntt1, static_cast<size_t>(final_fn_len) * sizeof(uint64_t),
                   cudaMemcpyDeviceToHost) != cudaSuccess) {
        return 4;
    }
    if (final_fnm1_len > 0ULL &&
        cudaMemcpy(out_res.fnm1.data(), ws.d_ntt2, static_cast<size_t>(final_fnm1_len) * sizeof(uint64_t),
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
    out_res.doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);
    out_res.exit_code = out_res.doubling_ok ? 0 : 3;
    return out_res.exit_code;
}

int ntt_run_gpu_takahashi_streaming(uint64_t n,
                                    int start_bit,
                                    int s_init,
                                    const std::vector<uint64_t>& a_init,
                                    const std::vector<uint64_t>& c_init,
                                    bool inject_fault,
                                    const char* export_bin,
                                    bool use_zstd,
                                    const struct timespec& t_start) {
    NttWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t fn_len = 0ULL;
    uint64_t top_limb = 0ULL;
    uint64_t fnm1_len = 0ULL;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;
    int rc = ntt_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init, inject_fault,
                               fn_len, top_limb, fnm1_len,
                               last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t bitlen = (fn_len == 0ULL) ? 0ULL : ((fn_len - 1ULL) * 64ULL + u64_bitlen(top_limb));

    struct timespec t_compute_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = crt_elapsed_ms(t_start, t_compute_end);

    char top18[19];
    size_t win_count = static_cast<size_t>(std::min(fn_len, uint64_t{10}));
    std::vector<uint64_t> top_win(win_count, 0ULL);
    if (win_count > 0u &&
        cudaMemcpy(top_win.data(), ws.d_ntt1 + (fn_len - win_count),
                   win_count * sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: failed to copy top window from VRAM\n");
        return 4;
    }
    if (!compute_top18_from_top_window(top_win.data(), win_count, static_cast<size_t>(fn_len), bitlen, top18)) {
        std::fprintf(stderr, "fib_cuda: failed to compute top18_digits from VRAM window\n");
        return 4;
    }

    // Compute mod 10^18 directly on GPU (eliminates 2nd full PCIe D2H transfer).
    uint64_t mod18_val = 0ULL;
    if (gpu_reduce_mod_u64_dev(ws.d_ntt1, fn_len, MOD18, ws.d_halo, 2ULL * ws.cap_tiles, mod18_val) != 0) {
        std::fprintf(stderr, "fib_cuda: failed to compute GPU mod10e18\n");
        return 4;
    }
    char mod18[19];
    std::snprintf(mod18, sizeof(mod18), "%018" PRIu64, mod18_val);

    // Compute FIBC v1 SHA-256 via double-buffered pinned async D2H + SHA-NI.
    char sha_hex[65];
    if (!gpu_stream_sha256_pinned(ws.d_ntt1, n, bitlen, static_cast<size_t>(fn_len), sha_hex)) {
        std::fprintf(stderr, "fib_cuda: failed to stream FIBC v1 SHA-256\n");
        return 4;
    }

    if (!emit_commit(stdout, "cuda-ntt", n, bitlen, fn_len,
                     sha_hex, top18, mod18, compute_ms, 0.0, false)) {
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
    if (gpu_reduce_mod_u64_batch8_dev(ws.d_ntt1, fn_len, primes, ws.d_halo, 2ULL * ws.cap_tiles, fn_mod_p) != 0 ||
        gpu_reduce_mod_u64_batch8_dev(ws.d_ntt2, fnm1_len, primes, ws.d_halo, 2ULL * ws.cap_tiles, fnm1_mod_p) != 0) {
        return 4;
    }
    bool cassini_ok = check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);

    uint64_t fn_mod_pint = 0ULL;
    uint64_t fnm1_mod_pint = 0ULL;
    if (gpu_reduce_mod_pint_dev(ws.d_ntt1, fn_len, ws.d_halo, 2ULL * ws.cap_tiles, fn_mod_pint) != 0 ||
        gpu_reduce_mod_pint_dev(ws.d_ntt2, fnm1_len, ws.d_halo, 2ULL * ws.cap_tiles, fnm1_mod_pint) != 0) {
        return 4;
    }
    bool doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, static_cast<int>(n & 1ULL), fn_mod_pint, fnm1_mod_pint);

    clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
    double verify_ms = crt_elapsed_ms(t_verify_start, t_verify_end);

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
        if (!gpu_stream_write_fibc_pinned(export_bin, ws.d_ntt1, n, bitlen,
                                          static_cast<size_t>(fn_len), use_zstd)) {
            std::fprintf(stderr, "fib_cuda: failed to write FIBC export %s\n", export_bin);
            return 4;
        }
    }

    return 0;
}

int ntt_square_limbs_gpu(const std::vector<uint64_t>& in_limbs,
                         std::vector<uint64_t>& out_limbs) {
    out_limbs.clear();
    if (in_limbs.empty()) {
        return 0;
    }
    uint64_t bitlen = limbs_bitlen(in_limbs.data(), in_limbs.size());
    if (bitlen == 0ULL) {
        return 0;
    }

    NttWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t l_words = ntt_num_words_48(bitlen);
    uint64_t n_fft = ntt_next_mixed_len(l_words);
    uint64_t final_bytes = ((2ULL * bitlen + 63ULL) / 64ULL) * sizeof(uint64_t);
    uint64_t in_bytes = in_limbs.size() * sizeof(uint64_t);
    if (ws.init_for_worst(n_fft, final_bytes, in_bytes) != 0) {
        return 4;
    }

    CRT_CUDA_CHECK_RET(cudaMemcpy(ws.d_pool, in_limbs.data(), in_bytes, cudaMemcpyHostToDevice), 4);

    uint64_t out_n_fft = 0ULL;
    uint64_t dummy_mod = 0ULL;
    int rc = ws.square_to_words(ws.d_pool, in_limbs.size(), bitlen, false, dummy_mod, out_n_fft);
    if (rc != 0) {
        return rc;
    }
    rc = ws.check_sticky_carry_error();
    if (rc != 0) {
        return rc;
    }

    uint64_t out_cap = (out_n_fft * 3ULL) / 4ULL;
    uint64_t triplets = (out_cap + 2ULL) / 3ULL;
    k_pack_48_to_64_triplet<<<grid_for_tile(triplets), kTileSize>>>(ws.d_ntt2, out_n_fft, ws.d_ntt1, out_cap);
    CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);

    uint64_t norm_len = 0ULL;
    uint64_t top_limb = 0ULL;
    if (gpu_find_norm_len_and_top(ws.d_ntt1, out_cap, ws.d_u64_scalar, norm_len, top_limb) != 0) {
        return 4;
    }
    out_limbs.resize(static_cast<size_t>(norm_len));
    if (norm_len > 0ULL) {
        CRT_CUDA_CHECK_RET(cudaMemcpy(out_limbs.data(), ws.d_ntt1,
                                      static_cast<size_t>(norm_len) * sizeof(uint64_t),
                                      cudaMemcpyDeviceToHost), 4);
    }
    return 0;
}

void ntt_crt_carry_host_resolve(const uint64_t* r1,
                                const uint64_t* r2,
                                size_t n_fft,
                                std::vector<uint64_t>& out_words,
                                int& out_final_carry) {
    out_words.assign(n_fft, 0ULL);
    if (n_fft == 0) {
        out_final_carry = 0;
        return;
    }
    std::vector<uint64_t> c0(n_fft, 0ULL);
    std::vector<uint64_t> c1(n_fft, 0ULL);
    std::vector<uint64_t> c2(n_fft, 0ULL);
    for (size_t i = 0; i < n_fft; ++i) {
        crt_reconstruct_slices(r1[i], r2[i], c0[i], c1[i], c2[i]);
    }

    std::vector<uint64_t> low(n_fft, 0ULL);
    std::vector<uint64_t> hi(n_fft, 0ULL);
    for (size_t i = 0; i < n_fft; ++i) {
        uint64_t s_i = c0[i] + ((i >= 1) ? c1[i - 1] : 0ULL) + ((i >= 2) ? c2[i - 2] : 0ULL);
        low[i] = s_i & NTT_WORD_MASK;
        hi[i] = s_i >> 48;
    }

    std::vector<uint64_t> d_arr(n_fft, 0ULL);
    std::vector<uint8_t> ops(n_fft, INIT_CARRY);
    for (size_t i = 0; i < n_fft; ++i) {
        uint64_t d_i = low[i] + ((i >= 1) ? hi[i - 1] : 0ULL);
        d_arr[i] = d_i;
        uint8_t g = ((d_i >> 48) != 0ULL) ? 1u : 0u;
        uint8_t p = (d_i == NTT_WORD_MASK) ? 1u : 0u;
        ops[i] = static_cast<uint8_t>((g << 1) | p);
    }

    size_t num_tiles = static_cast<size_t>(ntt_num_tiles(static_cast<uint64_t>(n_fft)));
    std::vector<uint8_t> tile_in(num_tiles, INIT_CARRY);
    std::vector<uint8_t> tile_out(num_tiles, INIT_CARRY);
    CarryOp op{};
    for (size_t t = 0; t < num_tiles; ++t) {
        uint8_t acc = INIT_CARRY;
        size_t end = std::min((t + 1) * static_cast<size_t>(NTT_B_TILE), n_fft);
        for (size_t i = t * static_cast<size_t>(NTT_B_TILE); i < end; ++i) {
            acc = op(acc, ops[i]);
        }
        tile_in[t] = acc;
    }
    uint8_t scan_acc = INIT_CARRY;
    for (size_t t = 0; t < num_tiles; ++t) {
        tile_out[t] = scan_acc;
        scan_acc = op(scan_acc, tile_in[t]);
    }
    out_final_carry = static_cast<int>((scan_acc >> 1) & 1u);

    for (size_t t = 0; t < num_tiles; ++t) {
        uint8_t local = INIT_CARRY;
        size_t start = t * static_cast<size_t>(NTT_B_TILE);
        size_t end = std::min(start + static_cast<size_t>(NTT_B_TILE), n_fft);
        for (size_t i = start; i < end; ++i) {
            uint8_t total = op(tile_out[t], local);
            uint64_t c_in = static_cast<uint64_t>((total >> 1) & 1u);
            out_words[i] = (d_arr[i] + c_in) & NTT_WORD_MASK;
            local = op(local, ops[i]);
        }
    }
}

namespace {

int host_carryop_u64_add(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b,
                         size_t m_len, bool init_carry, int expect_cout,
                         std::vector<uint64_t>& out) {
    out.assign(m_len, 0ULL);
    std::vector<uint8_t> ops(m_len, INIT_CARRY);
    for (size_t i = 0; i < m_len; ++i) {
        uint64_t ai = (i < a.size()) ? a[i] : 0ULL;
        uint64_t bi = (i < b.size()) ? b[i] : 0ULL;
        uint64_t sum = ai + bi;
        out[i] = sum;
        uint8_t g = (sum < ai) ? 1u : 0u;
        uint8_t p = (sum == UINT64_MAX) ? 1u : 0u;
        ops[i] = static_cast<uint8_t>((g << 1) | p);
    }

    CarryOp op{};
    uint8_t prefix = init_carry ? 0x02u : INIT_CARRY;
    for (size_t i = 0; i < m_len; ++i) {
        uint64_t c_in = static_cast<uint64_t>((prefix >> 1) & 1u);
        out[i] += c_in;
        prefix = op(prefix, ops[i]);
    }
    int c_out = static_cast<int>((prefix >> 1) & 1u);
    if (c_out != expect_cout) {
        return 3;
    }
    while (!out.empty() && out.back() == 0ULL) {
        out.pop_back();
    }
    return 0;
}

} // namespace

int ntt_takahashi_linear_host(const std::vector<uint64_t>& sa,
                              const std::vector<uint64_t>& sc,
                              int s_in,
                              int bit_i,
                              std::vector<uint64_t>& out_a_next,
                              std::vector<uint64_t>& out_c_next) {
    size_t m_len = sa.size() + 1;
    std::vector<uint64_t> f2km1;
    if (host_carryop_u64_add(sa, sc, m_len, false, 0, f2km1) != 0) {
        return 3;
    }

    int s_even = ((s_in & 1) == 0) ? 1 : 0;
    std::vector<uint64_t> sa4(m_len, 0ULL);
    std::vector<uint64_t> inv_sc(m_len, 0ULL);
    for (size_t i = 0; i < m_len; ++i) {
        uint64_t lo_part = (i < sa.size()) ? (sa[i] << 2) : 0ULL;
        uint64_t hi_part = (i > 0 && (i - 1) < sa.size()) ? (sa[i - 1] >> 62) : 0ULL;
        sa4[i] = lo_part | hi_part;
        inv_sc[i] = ~((i < sc.size()) ? sc[i] : 0ULL);
    }
    if (s_even != 0) {
        sa4[0] |= 2ULL;
    } else {
        inv_sc[0] -= 1ULL;
    }

    std::vector<uint64_t> f2kp1;
    if (host_carryop_u64_add(sa4, inv_sc, m_len, s_even != 0, 1, f2kp1) != 0) {
        return 3;
    }

    std::vector<uint64_t> inv_f2km1(m_len, 0ULL);
    for (size_t i = 0; i < m_len; ++i) {
        inv_f2km1[i] = ~((i < f2km1.size()) ? f2km1[i] : 0ULL);
    }
    std::vector<uint64_t> f2k;
    if (host_carryop_u64_add(f2kp1, inv_f2km1, m_len, true, 1, f2k) != 0) {
        return 3;
    }

    if (bit_i == 0) {
        out_a_next = std::move(f2k);
        out_c_next = std::move(f2km1);
    } else {
        out_a_next = std::move(f2kp1);
        out_c_next = std::move(f2k);
    }
    return 0;
}

} // namespace fibcuda
