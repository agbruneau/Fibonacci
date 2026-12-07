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

__device__ __forceinline__ uint8_t dev_reduce_tile_carry(uint32_t tid, uint8_t op_i) {
    __shared__ uint8_t s_op[kTileSize];
    s_op[tid] = op_i;
    __syncthreads();
    for (uint32_t stride = carry_reduce_first_stride();
         !carry_reduce_done(stride);
         stride = carry_reduce_next_stride(stride)) {
        carry_reduce_combine_at(s_op, tid, stride);
        __syncthreads();
    }
    return s_op[0];
}

__device__ __forceinline__ uint64_t dev_scan_tile_cin(
    uint32_t tid, uint8_t op_i, uint8_t tile_prefix) {
    __shared__ uint8_t s_a[kTileSize];
    __shared__ uint8_t s_b[kTileSize];
    s_a[tid] = op_i;
    __syncthreads();
    for (uint32_t off = 1u; off < kTileSize; off <<= 1u) {
        uint8_t cur = s_a[tid];
        if (tid >= off) {
            cur = CarryOp{}(s_a[tid - off], cur);
        }
        s_b[tid] = cur;
        __syncthreads();
        s_a[tid] = s_b[tid];
        __syncthreads();
    }
    uint8_t local_prefix = (tid == 0u) ? INIT_CARRY : s_a[tid - 1u];
    uint8_t total_prefix = CarryOp{}(tile_prefix, local_prefix);
    return static_cast<uint64_t>((total_prefix >> 1) & 1u);
}

// Phase 1 (read-only on d_ntt1/d_ntt2): compute tile CarryOp summary and save inter-tile halo.
__global__ void k_crt_carry_phase1(
    const uint64_t* d_r1, const uint64_t* d_r2, uint64_t n_fft,
    uint8_t* d_tile_in, uint64_t* d_halo) {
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

// Phase 2: resolve exact 48-bit words into d_out_words[idx] using saved d_halo and d_tile_out.
// Each block reads/writes strictly disjoint indices [t*256 .. t*256+255].
__global__ void k_crt_carry_phase2(
    const uint64_t* d_r1, const uint64_t* d_r2, uint64_t n_fft,
    const uint8_t* d_tile_out, const uint64_t* d_halo, uint64_t* d_out_words) {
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

    uint64_t h0 = (t > 0ULL) ? d_halo[2ULL * t + 0ULL] : 0ULL;
    uint64_t h1 = (t > 0ULL) ? d_halo[2ULL * t + 1ULL] : 0ULL;
    uint64_t c1_m1 = h0 & NTT_WORD_MASK;
    uint64_t hi_m1 = h0 >> 48;
    uint64_t c2_m1 = h1 & 0xffffffffULL;
    uint64_t c2_m2 = h1 >> 32;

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
}

// Phase 3: out-of-place 48->64 bit pack (4 words <-> 3 limbs, exact 192-bit periodicity).
__global__ void k_pack_48_to_64(const uint64_t* d_words, uint64_t n_words,
                                uint64_t* d_limbs, uint64_t out_limbs) {
    uint64_t m = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (m >= out_limbs) {
        return;
    }
    auto word_at = [&](uint64_t idx) -> uint64_t {
        return (idx < n_words) ? (d_words[idx] & NTT_WORD_MASK) : 0ULL;
    };
    uint64_t q = m / 3ULL;
    uint64_t s = m % 3ULL;
    uint64_t w = q * 4ULL;
    uint64_t val = 0ULL;
    if (s == 0ULL) {
        val = word_at(w) | (word_at(w + 1ULL) << 48);
    } else if (s == 1ULL) {
        val = (word_at(w + 1ULL) >> 16) | (word_at(w + 2ULL) << 32);
    } else {
        val = (word_at(w + 2ULL) >> 32) | (word_at(w + 3ULL) << 16);
    }
    d_limbs[m] = val;
}

__global__ void k_find_max_nonzero_idx(const uint64_t* limbs, uint64_t len, unsigned long long* d_max_idx_p1) {
    uint64_t i = static_cast<uint64_t>(blockIdx.x) * blockDim.x + threadIdx.x;
    if (i < len && limbs[i] != 0ULL) {
        atomicMax(d_max_idx_p1, static_cast<unsigned long long>(i + 1ULL));
    }
}

__global__ void k_reduce_mod_pint_blocks(const uint64_t* limbs, uint64_t num_limbs, uint64_t* block_mods) {
    __shared__ uint64_t s_acc[kTileSize];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    uint64_t val = (idx < num_limbs) ? (limbs[idx] % P_INT_MOD) : 0ULL;
    s_acc[tid] = ntt_pint_mul_pow8(val, tid);
    __syncthreads();

    for (uint32_t stride = kTileSize >> 1u; stride > 0u; stride >>= 1u) {
        if (tid < stride) {
            s_acc[tid] = ntt_pint_add(s_acc[tid], s_acc[tid + stride]);
        }
        __syncthreads();
    }
    if (tid == 0u) {
        block_mods[bid] = s_acc[0];
    }
}

__global__ void k_reduce_mod_pint_level2(const uint64_t* l1_mods, uint64_t num_l1, uint64_t* l2_mods) {
    __shared__ uint64_t s_acc[kTileSize];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    uint64_t val = (idx < num_l1) ? (l1_mods[idx] % P_INT_MOD) : 0ULL;
    s_acc[tid] = ntt_pint_mul_pow2exp(val, (36u * tid) % 61u);
    __syncthreads();

    for (uint32_t stride = kTileSize >> 1u; stride > 0u; stride >>= 1u) {
        if (tid < stride) {
            s_acc[tid] = ntt_pint_add(s_acc[tid], s_acc[tid + stride]);
        }
        __syncthreads();
    }
    if (tid == 0u) {
        l2_mods[bid] = s_acc[0];
    }
}

__device__ __forceinline__ uint64_t dev_mulmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    return static_cast<uint64_t>((static_cast<ntt_u128_t>(a) * static_cast<ntt_u128_t>(b)) % mod);
}

__device__ __forceinline__ uint64_t dev_addmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    ntt_u128_t sum = static_cast<ntt_u128_t>(a) + static_cast<ntt_u128_t>(b);
    return (sum >= mod) ? static_cast<uint64_t>(sum - mod) : static_cast<uint64_t>(sum);
}

__device__ __forceinline__ uint64_t dev_powmod_u64(uint64_t base, uint32_t exp, uint64_t mod) {
    uint64_t res = 1ULL;
    uint64_t cur = base % mod;
    while (exp > 0u) {
        if ((exp & 1u) != 0u) {
            res = dev_mulmod_u64(res, cur, mod);
        }
        cur = dev_mulmod_u64(cur, cur, mod);
        exp >>= 1u;
    }
    return res;
}

__global__ void k_reduce_mod_u64_blocks(const uint64_t* limbs, uint64_t num_limbs,
                                        uint64_t r_step, uint64_t mod, uint64_t* block_mods) {
    __shared__ uint64_t s_acc[kTileSize];
    const uint64_t bid = static_cast<uint64_t>(blockIdx.x);
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = bid * NTT_B_TILE + tid;

    uint64_t val = (idx < num_limbs) ? (limbs[idx] % mod) : 0ULL;
    uint64_t w = dev_powmod_u64(r_step, tid, mod);
    s_acc[tid] = dev_mulmod_u64(val, w, mod);
    __syncthreads();

    for (uint32_t stride = kTileSize >> 1u; stride > 0u; stride >>= 1u) {
        if (tid < stride) {
            s_acc[tid] = dev_addmod_u64(s_acc[tid], s_acc[tid + stride], mod);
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
    const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
    uint64_t* out, uint8_t* d_tile_in, uint64_t m_len) {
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
    const uint64_t* a, uint64_t an, uint64_t* out, const uint8_t* d_tile_out, uint64_t m_len) {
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
    const uint64_t* sa, uint64_t san, const uint64_t* sc, uint64_t scn,
    int s_even, uint64_t* out, uint8_t* d_tile_in, uint64_t m_len) {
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
    const uint64_t* sa, uint64_t san, int s_even,
    uint64_t* out, const uint8_t* d_tile_out, uint64_t m_len) {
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
}

__global__ void k_u64_sub_tile_prep(
    const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
    uint64_t* out, uint8_t* d_tile_in, uint64_t m_len) {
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

// When ref_is_inverted_b == true, ref holds F(2k-1) so b_eff = ~ref[i]; otherwise ref holds F(2k+1).
__global__ void k_u64_sub_tile_apply(
    const uint64_t* ref, uint64_t ref_len, bool ref_is_inverted_b,
    uint64_t* out, const uint8_t* d_tile_out, uint64_t m_len) {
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
}

struct NttWorkspace {
    NttPlan plan{};
    uint64_t n_fft_cur = 0ULL;
    uint64_t s_final_bytes = 0ULL;

    uint64_t* d_ntt1 = nullptr;
    uint64_t* d_ntt2 = nullptr;

    uint64_t cap_tiles = 0ULL;
    uint8_t* d_tile_in = nullptr;
    uint8_t* d_tile_out = nullptr;
    uint64_t* d_halo = nullptr;
    void* d_cub_temp = nullptr;
    size_t cub_temp_bytes = 0;

    unsigned long long* d_u64_scalar = nullptr;

    ~NttWorkspace() {
        release_buffers();
        if (d_u64_scalar != nullptr) {
            cudaFree(d_u64_scalar);
            d_u64_scalar = nullptr;
        }
    }

    int init_scalars() {
        CRT_CUDA_CHECK_RET(cudaMalloc(&d_u64_scalar, sizeof(unsigned long long)), 4);
        return 0;
    }

    void release_buffers() {
        ntt_plan_destroy(plan);
        if (d_ntt1 != nullptr) { cudaFree(d_ntt1); d_ntt1 = nullptr; }
        if (d_ntt2 != nullptr) { cudaFree(d_ntt2); d_ntt2 = nullptr; }
        if (d_tile_in != nullptr) { cudaFree(d_tile_in); d_tile_in = nullptr; }
        if (d_tile_out != nullptr) { cudaFree(d_tile_out); d_tile_out = nullptr; }
        if (d_halo != nullptr) { cudaFree(d_halo); d_halo = nullptr; }
        if (d_cub_temp != nullptr) { cudaFree(d_cub_temp); d_cub_temp = nullptr; }
        n_fft_cur = 0ULL;
        cap_tiles = 0ULL;
        cub_temp_bytes = 0;
    }

    int ensure_for_n(uint64_t n_fft, uint64_t active_operand_bytes) {
        if (n_fft == n_fft_cur && d_ntt1 != nullptr && d_ntt2 != nullptr) {
            return 0;
        }
        release_buffers();

        if (!ntt_is_valid_len(n_fft)) {
            std::fprintf(stderr, "fib_cuda: requested NTT size %" PRIu64 " is not supported (max 3*2^30)\n", n_fft);
            return 4;
        }

        uint64_t tiles = ntt_num_tiles(n_fft);
        size_t need_cub = 0;
        CRT_CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            nullptr, need_cub, d_tile_in, d_tile_out, CarryOp{}, INIT_CARRY, static_cast<int>(tiles)), 4);
        if (need_cub == 0) {
            need_cub = 256;
        }

        uint64_t tw_bytes = ntt_twiddle_bytes(n_fft);
        uint64_t req_bytes = ntt_midloop_vram_req_bytes(
            n_fft, s_final_bytes, active_operand_bytes, tw_bytes, need_cub);

        size_t free_bytes_sz = 0;
        size_t total_bytes_sz = 0;
        CRT_CUDA_CHECK_RET(cudaMemGetInfo(&free_bytes_sz, &total_bytes_sz), 4);
        uint64_t free_bytes = static_cast<uint64_t>(free_bytes_sz);
        uint64_t total_bytes = static_cast<uint64_t>(total_bytes_sz);
        // Active operands already allocated are subtracted from remaining free_bytes in total budget check:
        uint64_t effective_free = free_bytes + active_operand_bytes;
        if (!ntt_vram_fits(req_bytes, effective_free)) {
            uint64_t max_n = ntt_max_supported_n_for_vram(effective_free, need_cub);
            std::fprintf(stderr,
                         "fib_cuda: insufficient VRAM for cuda-ntt (requested_bytes=%" PRIu64
                         ", free_bytes=%" PRIu64 ", total_bytes=%" PRIu64 ", max_supported_n=%" PRIu64 ")\n",
                         req_bytes, free_bytes, total_bytes, max_n);
            return 4;
        }

        if (ntt_plan_init(plan, n_fft) != 0) {
            release_buffers();
            return 4;
        }

        size_t ntt_bytes = static_cast<size_t>(n_fft) * sizeof(uint64_t);
        if (cudaMalloc(&d_ntt1, ntt_bytes) != cudaSuccess ||
            cudaMalloc(&d_ntt2, ntt_bytes) != cudaSuccess ||
            cudaMalloc(&d_tile_in, static_cast<size_t>(tiles)) != cudaSuccess ||
            cudaMalloc(&d_tile_out, static_cast<size_t>(tiles)) != cudaSuccess ||
            cudaMalloc(&d_halo, static_cast<size_t>(ntt_halo_bytes(n_fft))) != cudaSuccess ||
            cudaMalloc(&d_cub_temp, need_cub) != cudaSuccess) {
            release_buffers();
            std::fprintf(stderr, "fib_cuda: cudaMalloc failed during cuda-ntt workspace allocation\n");
            return 4;
        }

        n_fft_cur = n_fft;
        cap_tiles = tiles;
        cub_temp_bytes = need_cub;
        return 0;
    }

    int check_scan_carry(uint64_t num_tiles, uint8_t init_op, uint8_t expect_cout) {
        size_t scan_bytes = cub_temp_bytes;
        CRT_CUDA_CHECK_RET(cub::DeviceScan::ExclusiveScan(
            d_cub_temp, scan_bytes, d_tile_in, d_tile_out, CarryOp{}, init_op, static_cast<int>(num_tiles)), 4);
        uint8_t last_in = 0u;
        uint8_t last_out = 0u;
        CRT_CUDA_CHECK_RET(cudaMemcpy(&last_in, d_tile_in + (num_tiles - 1ULL), 1, cudaMemcpyDeviceToHost), 4);
        CRT_CUDA_CHECK_RET(cudaMemcpy(&last_out, d_tile_out + (num_tiles - 1ULL), 1, cudaMemcpyDeviceToHost), 4);
        uint8_t c_out = static_cast<uint8_t>((CarryOp{}(last_out, last_in) >> 1) & 1u);
        if (c_out != expect_cout) {
            std::fprintf(stderr, "fib_cuda: CarryOp final carry mismatch (got=%u want=%u)\n",
                         static_cast<unsigned int>(c_out), static_cast<unsigned int>(expect_cout));
            return 3;
        }
        return 0;
    }

    int find_norm_len(const uint64_t* d_limbs, uint64_t cap, uint64_t& out_len) {
        if (cap == 0ULL) {
            out_len = 0ULL;
            return 0;
        }
        CRT_CUDA_CHECK_RET(cudaMemset(d_u64_scalar, 0, sizeof(unsigned long long)), 4);
        k_find_max_nonzero_idx<<<grid_for_tile(cap), kTileSize>>>(d_limbs, cap, d_u64_scalar);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        unsigned long long res = 0ULL;
        CRT_CUDA_CHECK_RET(cudaMemcpy(&res, d_u64_scalar, sizeof(unsigned long long), cudaMemcpyDeviceToHost), 4);
        out_len = static_cast<uint64_t>(res);
        return 0;
    }

    int reduce_mod_pint(const uint64_t* d_limbs, uint64_t len, uint64_t& out_mod) {
        if (len == 0ULL) {
            out_mod = 0ULL;
            return 0;
        }
        uint64_t num_blocks = grid_for_tile(len);
        bool use_l2 = (num_blocks > 4096ULL);
        uint64_t l2_blocks = use_l2 ? grid_for_tile(num_blocks) : 0ULL;
        uint64_t total_slots = num_blocks + l2_blocks;

        uint64_t* d_mods = nullptr;
        bool free_tmp = false;
        if (d_halo != nullptr && total_slots <= 2ULL * cap_tiles) {
            d_mods = d_halo;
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

    int reduce_mod_u64(const uint64_t* d_limbs, uint64_t len, uint64_t mod, uint64_t& out_mod) {
        if (len == 0ULL || mod <= 1ULL) {
            out_mod = 0ULL;
            return 0;
        }
        uint64_t r64 = static_cast<uint64_t>((static_cast<ntt_u128_t>(1ULL) << 64) % mod);
        uint64_t num_blocks = grid_for_tile(len);
        bool use_l2 = (num_blocks > 4096ULL);
        uint64_t l2_blocks = use_l2 ? grid_for_tile(num_blocks) : 0ULL;
        uint64_t total_slots = num_blocks + l2_blocks;

        uint64_t* d_mods = nullptr;
        bool free_tmp = false;
        if (d_halo != nullptr && total_slots <= 2ULL * cap_tiles) {
            d_mods = d_halo;
        } else {
            CRT_CUDA_CHECK_RET(cudaMalloc(&d_mods, static_cast<size_t>(total_slots) * sizeof(uint64_t)), 4);
            free_tmp = true;
        }

        k_reduce_mod_u64_blocks<<<num_blocks, kTileSize>>>(d_limbs, len, r64, mod, d_mods);
        cudaError_t kerr = cudaGetLastError();
        if (kerr != cudaSuccess) {
            if (free_tmp) { cudaFree(d_mods); }
            std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_u64_blocks: %s\n", cudaGetErrorString(kerr));
            return 4;
        }

        uint64_t r_block = powmod_u64(r64, NTT_B_TILE, mod);
        const uint64_t* d_host_src = d_mods;
        uint64_t host_count = num_blocks;
        uint64_t combine_stride = r_block;
        if (use_l2) {
            uint64_t* d_l2 = d_mods + num_blocks;
            k_reduce_mod_u64_blocks<<<l2_blocks, kTileSize>>>(d_mods, num_blocks, r_block, mod, d_l2);
            kerr = cudaGetLastError();
            if (kerr != cudaSuccess) {
                if (free_tmp) { cudaFree(d_mods); }
                std::fprintf(stderr, "fib_cuda: CUDA error in k_reduce_mod_u64_level2: %s\n", cudaGetErrorString(kerr));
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
        if (free_tmp) {
            cudaFree(d_mods);
        }
        if (cerr != cudaSuccess) {
            std::fprintf(stderr, "fib_cuda: CUDA error copying challenge mods: %s\n", cudaGetErrorString(cerr));
            return 4;
        }
        uint64_t acc = 0ULL;
        for (size_t b = h_mods.size(); b > 0; --b) {
            acc = static_cast<uint64_t>(
                (static_cast<ntt_u128_t>(acc) * combine_stride + (h_mods[b - 1] % mod)) % mod);
        }
        out_mod = acc;
        return 0;
    }

    // Squares d_op (len limbs, bitlen) into 48-bit words residing in d_ntt2[0..n_fft-1].
    // Frees *d_op_ptr AFTER unpacking into d_ntt2 (and optional i=0 mod capture) if free_op_after_unpack is true.
    int square_to_words(uint64_t** d_op_ptr, uint64_t op_len, uint64_t op_bitlen,
                        uint64_t active_operand_bytes, bool capture_mod, uint64_t& captured_mod,
                        bool free_op_after_unpack, uint64_t& out_n_fft) {
        if (op_len == 0ULL || op_bitlen == 0ULL) {
            if (capture_mod) {
                captured_mod = 0ULL;
            }
            if (free_op_after_unpack && d_op_ptr != nullptr && *d_op_ptr != nullptr) {
                cudaFree(*d_op_ptr);
                *d_op_ptr = nullptr;
            }
            out_n_fft = 0ULL;
            return 0;
        }

        uint64_t l_words = ntt_num_words_48(op_bitlen);
        uint64_t n_fft = ntt_next_mixed_len(l_words);
        int rc = ensure_for_n(n_fft, active_operand_bytes);
        if (rc != 0) {
            return rc;
        }

        // Unpack into d_ntt1, run NTT(p1) -> sqr*N_inv -> INTT(p1) -> R1 in d_ntt1.
        if (ntt_unpack_64to48_gpu(*d_op_ptr, static_cast<size_t>(op_len), op_bitlen, n_fft, d_ntt1) != 0 ||
            ntt_4step_forward_gpu(plan, d_ntt1, 0, true) != 0 ||
            ntt_4step_inverse_gpu(plan, d_ntt1, 0, false) != 0) {
            return 4;
        }

        // Unpack into d_ntt2; capture mod p_int if i == 0; then immediately free operand d_op_ptr.
        if (ntt_unpack_64to48_gpu(*d_op_ptr, static_cast<size_t>(op_len), op_bitlen, n_fft, d_ntt2) != 0) {
            return 4;
        }
        if (capture_mod) {
            if (reduce_mod_pint(*d_op_ptr, op_len, captured_mod) != 0) {
                return 4;
            }
        }
        if (free_op_after_unpack && d_op_ptr != nullptr && *d_op_ptr != nullptr) {
            cudaFree(*d_op_ptr);
            *d_op_ptr = nullptr;
        }

        // Run NTT(p2) -> sqr*N_inv -> INTT(p2) -> R2 in d_ntt2.
        if (ntt_4step_forward_gpu(plan, d_ntt2, 1, true) != 0 ||
            ntt_4step_inverse_gpu(plan, d_ntt2, 1, false) != 0) {
            return 4;
        }

        // CRT + CarryOp (Phase 1 read-only -> CUB scan -> Phase 2 writes 48-bit words in d_ntt2).
        uint64_t tiles = ntt_num_tiles(n_fft);
        k_crt_carry_phase1<<<tiles, kTileSize>>>(d_ntt1, d_ntt2, n_fft, d_tile_in, d_halo);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        rc = check_scan_carry(tiles, INIT_CARRY, 0u);
        if (rc != 0) {
            return rc;
        }

        k_crt_carry_phase2<<<tiles, kTileSize>>>(d_ntt1, d_ntt2, n_fft, d_tile_out, d_halo, d_ntt2);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);

        out_n_fft = n_fft;
        return 0;
    }

    int run_u64_add(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_add_tile_prep<<<tiles, kTileSize>>>(a, an, b, bn, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        int rc = check_scan_carry(tiles, INIT_CARRY, 0u);
        if (rc != 0) {
            return rc;
        }
        k_u64_add_tile_apply<<<tiles, kTileSize>>>(a, an, out, d_tile_out, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }

    int run_takahashi_odd(const uint64_t* sa, uint64_t san, const uint64_t* sc, uint64_t scn,
                          int s_even, uint64_t* out, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_tak_odd_tile_prep<<<tiles, kTileSize>>>(sa, san, sc, scn, s_even, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        uint8_t init_op = s_even ? 0x02u : INIT_CARRY;
        int rc = check_scan_carry(tiles, init_op, 1u);
        if (rc != 0) {
            return rc;
        }
        k_u64_tak_odd_tile_apply<<<tiles, kTileSize>>>(sa, san, s_even, out, d_tile_out, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }

    int run_u64_sub(const uint64_t* a, uint64_t an, const uint64_t* b, uint64_t bn,
                    uint64_t* out, bool out_is_a, uint64_t m_len) {
        uint64_t tiles = ntt_num_tiles(m_len);
        k_u64_sub_tile_prep<<<tiles, kTileSize>>>(a, an, b, bn, out, d_tile_in, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        int rc = check_scan_carry(tiles, 0x02u, 1u);
        if (rc != 0) {
            return rc;
        }
        const uint64_t* ref = out_is_a ? b : a;
        uint64_t ref_len = out_is_a ? bn : an;
        k_u64_sub_tile_apply<<<tiles, kTileSize>>>(ref, ref_len, out_is_a, out, d_tile_out, m_len);
        CRT_CUDA_CHECK_RET(cudaGetLastError(), 4);
        return 0;
    }
};

} // namespace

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
        uint64_t req = ntt_vram_alloc_bytes(n_fft, s_bytes, ntt_twiddle_bytes(n_fft), cub_temp_bytes);
        if (ntt_vram_fits(req, free_bytes)) {
            lo = mid;
        } else {
            hi = mid - 1ULL;
        }
    }
    return lo;
}

namespace {

double crt_elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = static_cast<double>(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = static_cast<double>(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

// Executes Takahashi steps i = start_bit..0 in VRAM, leaving final F(n) in ws.d_ntt1 (out_fn_len)
// and F(n-1) in ws.d_ntt2 (out_fnm1_len). Caller must have start_bit >= 0.
int ntt_exec_gpu_loop(NttWorkspace& ws,
                      uint64_t n,
                      int start_bit,
                      int s_init,
                      const std::vector<uint64_t>& a_init,
                      const std::vector<uint64_t>& c_init,
                      bool inject_fault,
                      uint64_t& out_fn_len,
                      uint64_t& out_fnm1_len,
                      uint64_t& out_last_a_mod,
                      uint64_t& out_last_c_mod,
                      int& out_last_s_in) {
    if (start_bit < 0) {
        return 4;
    }

    uint64_t est_final_bits = estimate_fib_bitlen(n);
    uint64_t est_final_limbs = (est_final_bits == 0ULL) ? 0ULL : ((est_final_bits - 1ULL) / 64ULL + 1ULL);
    ws.s_final_bytes = est_final_limbs * 8ULL;

    uint64_t final_half_bits = (est_final_bits / 2ULL) + 64ULL;
    uint64_t l_worst = ntt_num_words_48(final_half_bits);
    uint64_t n_fft_worst = ntt_next_mixed_len(l_worst);
    if (ws.ensure_for_n(n_fft_worst, 0ULL) != 0) {
        return 4;
    }
    ws.release_buffers();

    uint64_t* d_a = nullptr;
    uint64_t* d_c = nullptr;
    uint64_t an = static_cast<uint64_t>(a_init.size());
    uint64_t cn = static_cast<uint64_t>(c_init.size());

    auto cleanup_ac = [&]() {
        if (d_a != nullptr) { cudaFree(d_a); d_a = nullptr; }
        if (d_c != nullptr) { cudaFree(d_c); d_c = nullptr; }
    };

    if (an > 0ULL) {
        if (cudaMalloc(&d_a, static_cast<size_t>(an) * sizeof(uint64_t)) != cudaSuccess ||
            cudaMemcpy(d_a, a_init.data(), static_cast<size_t>(an) * sizeof(uint64_t), cudaMemcpyHostToDevice) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
    }
    if (cn > 0ULL) {
        if (cudaMalloc(&d_c, static_cast<size_t>(cn) * sizeof(uint64_t)) != cudaSuccess ||
            cudaMemcpy(d_c, c_init.data(), static_cast<size_t>(cn) * sizeof(uint64_t), cudaMemcpyHostToDevice) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
    }

    int s = s_init;
    out_last_a_mod = 0ULL;
    out_last_c_mod = 0ULL;
    out_last_s_in = s_init;

    for (int i = start_bit; i >= 0; --i) {
        int bit_i = static_cast<int>((n >> i) & 1ULL);
        bool is_last = (i == 0);

        uint64_t a_top = 0ULL;
        if (an > 0ULL && cudaMemcpy(&a_top, d_a + (an - 1ULL), sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
            cleanup_ac();
            return 4;
        }
        uint64_t a_bitlen = (an == 0ULL) ? 0ULL : ((an - 1ULL) * 64ULL + u64_bitlen(a_top));

        uint64_t n_fft_a = 0ULL;
        uint64_t op_bytes_a = (an + cn) * sizeof(uint64_t);
        if (is_last) {
            out_last_s_in = s;
        }
        int rc = ws.square_to_words(&d_a, an, a_bitlen, op_bytes_a, is_last, out_last_a_mod, true, n_fft_a);
        if (rc != 0) {
            cleanup_ac();
            return rc;
        }

        uint64_t san_cap = (n_fft_a > 0ULL) ? std::min((n_fft_a * 3ULL) / 4ULL, 2ULL * an) : 0ULL;
        uint64_t* d_sa = nullptr;
        uint64_t san = 0ULL;
        if (san_cap > 0ULL) {
            if (cudaMalloc(&d_sa, static_cast<size_t>(san_cap) * sizeof(uint64_t)) != cudaSuccess) {
                cleanup_ac();
                return 4;
            }
            k_pack_48_to_64<<<grid_for_tile(san_cap), kTileSize>>>(ws.d_ntt2, n_fft_a, d_sa, san_cap);
            if (cudaGetLastError() != cudaSuccess || ws.find_norm_len(d_sa, san_cap, san) != 0) {
                cudaFree(d_sa);
                cleanup_ac();
                return 4;
            }
        }
        if (is_last && inject_fault && san > 0ULL) {
            k_xor_bit0<<<1, 1>>>(d_sa);
            if (cudaGetLastError() != cudaSuccess) {
                cudaFree(d_sa);
                cleanup_ac();
                return 4;
            }
        }

        uint64_t c_top = 0ULL;
        if (cn > 0ULL && cudaMemcpy(&c_top, d_c + (cn - 1ULL), sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
            cudaFree(d_sa);
            cleanup_ac();
            return 4;
        }
        uint64_t c_bitlen = (cn == 0ULL) ? 0ULL : ((cn - 1ULL) * 64ULL + u64_bitlen(c_top));

        uint64_t n_fft_c = 0ULL;
        uint64_t op_bytes_c = (san_cap + cn) * sizeof(uint64_t);
        rc = ws.square_to_words(&d_c, cn, c_bitlen, op_bytes_c, is_last, out_last_c_mod, true, n_fft_c);
        if (rc != 0) {
            cudaFree(d_sa);
            cleanup_ac();
            return rc;
        }

        uint64_t scn_cap = (n_fft_c > 0ULL) ? std::min((n_fft_c * 3ULL) / 4ULL, 2ULL * cn) : 0ULL;
        uint64_t* d_sc = ws.d_ntt1;
        uint64_t scn = 0ULL;
        if (scn_cap > 0ULL) {
            k_pack_48_to_64<<<grid_for_tile(scn_cap), kTileSize>>>(ws.d_ntt2, n_fft_c, d_sc, scn_cap);
            if (cudaGetLastError() != cudaSuccess || ws.find_norm_len(d_sc, scn_cap, scn) != 0) {
                cudaFree(d_sa);
                return 4;
            }
        } else {
            if (cudaMemset(d_sc, 0, sizeof(uint64_t)) != cudaSuccess) {
                cudaFree(d_sa);
                return 4;
            }
        }

        // Takahashi combinations strictly inside (d_ntt1, d_ntt2) + d_sa:
        // 1) F(2k - 1) = S_a + S_c -> d_ntt2
        uint64_t m_len = san + 1ULL;
        uint64_t* d_f2km1 = ws.d_ntt2;
        uint64_t* d_f2kp1 = ws.d_ntt1;

        rc = ws.run_u64_add(d_sa, san, d_sc, scn, d_f2km1, m_len);
        if (rc != 0) {
            cudaFree(d_sa);
            return rc;
        }
        uint64_t f2km1_len = 0ULL;
        if (ws.find_norm_len(d_f2km1, m_len, f2km1_len) != 0) {
            cudaFree(d_sa);
            return 4;
        }

        // 2) F(2k + 1) = 4*S_a - S_c + 2*(-1)^k -> in-place into d_ntt1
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

        // 3) F(2k) = F(2k + 1) - F(2k - 1) -> in-place into d_ntt1 (bit_i==0) or d_ntt2 (bit_i==1).
        if (bit_i == 0) {
            rc = ws.run_u64_sub(d_f2kp1, f2kp1_len, d_f2km1, f2km1_len, ws.d_ntt1, true, m_len);
            if (rc != 0) {
                return rc;
            }
            uint64_t f2k_len = 0ULL;
            if (ws.find_norm_len(ws.d_ntt1, m_len, f2k_len) != 0) {
                return 4;
            }
            an = f2k_len;
            cn = f2km1_len;
            s = 0;
        } else {
            rc = ws.run_u64_sub(d_f2kp1, f2kp1_len, d_f2km1, f2km1_len, ws.d_ntt2, false, m_len);
            if (rc != 0) {
                return rc;
            }
            uint64_t f2k_len = 0ULL;
            if (ws.find_norm_len(ws.d_ntt2, m_len, f2k_len) != 0) {
                return 4;
            }
            an = f2kp1_len;
            cn = f2k_len;
            s = 1;
        }

        if (is_last) {
            out_fn_len = an;
            out_fnm1_len = cn;
        } else {
            if (an > 0ULL) {
                if (cudaMalloc(&d_a, static_cast<size_t>(an) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_a, ws.d_ntt1, static_cast<size_t>(an) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
            if (cn > 0ULL) {
                if (cudaMalloc(&d_c, static_cast<size_t>(cn) * sizeof(uint64_t)) != cudaSuccess ||
                    cudaMemcpy(d_c, ws.d_ntt2, static_cast<size_t>(cn) * sizeof(uint64_t),
                               cudaMemcpyDeviceToDevice) != cudaSuccess) {
                    cleanup_ac();
                    return 4;
                }
            }
        }
    }

    return 0;
}

} // namespace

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
    uint64_t final_fnm1_len = 0ULL;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;
    int rc = ntt_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init, inject_fault,
                               final_fn_len, final_fnm1_len, last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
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
    uint64_t fn_mod_pint = reduce_limbs_mod_u64(out_res.fn.data(), out_res.fn.size(), INTERNAL_CHECK_PRIME);
    uint64_t fnm1_mod_pint = reduce_limbs_mod_u64(out_res.fnm1.data(), out_res.fnm1.size(), INTERNAL_CHECK_PRIME);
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
    uint64_t fnm1_len = 0ULL;
    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = s_init;
    int rc = ntt_exec_gpu_loop(ws, n, start_bit, s_init, a_init, c_init, inject_fault,
                               fn_len, fnm1_len, last_a_mod, last_c_mod, last_s_in);
    if (rc != 0) {
        return rc;
    }

    uint64_t top_limb = 0ULL;
    if (fn_len > 0ULL && cudaMemcpy(&top_limb, ws.d_ntt1 + (fn_len - 1ULL),
                                    sizeof(uint64_t), cudaMemcpyDeviceToHost) != cudaSuccess) {
        std::fprintf(stderr, "fib_cuda: failed to read top limb from VRAM\n");
        return 4;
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

    auto read_fn_chunk = [&](size_t start_limb, size_t count, uint64_t* dst) -> bool {
        if (count == 0u) {
            return true;
        }
        return cudaMemcpy(dst, ws.d_ntt1 + start_limb,
                          count * sizeof(uint64_t), cudaMemcpyDeviceToHost) == cudaSuccess;
    };

    char sha_hex[65];
    if (!compute_fibc_sha256_streamed(n, bitlen, static_cast<size_t>(fn_len), read_fn_chunk, sha_hex)) {
        std::fprintf(stderr, "fib_cuda: failed to stream FIBC v1 SHA-256\n");
        return 4;
    }

    char mod18[19];
    if (!compute_mod10e18_streamed(static_cast<size_t>(fn_len), read_fn_chunk, mod18)) {
        std::fprintf(stderr, "fib_cuda: failed to stream mod10e18\n");
        return 4;
    }

    if (!emit_commit(stdout, "cuda-ntt", n, bitlen, fn_len,
                     sha_hex, top18, mod18, compute_ms, 0.0, false)) {
        std::fprintf(stderr, "fib_cuda: failed to write COMMIT\n");
        return 4;
    }

    char challenge_line[PROTOCOL_MAX_LINE + 1];
    size_t challenge_len = 0;
    if (!read_bounded_line(stdin, challenge_line, sizeof(challenge_line), &challenge_len)) {
        std::fprintf(stderr, "fib_cuda: missing or oversized CHALLENGE line\n");
        return 2;
    }

    uint64_t primes[8];
    if (!parse_challenge_line(challenge_line, challenge_len, primes)) {
        std::fprintf(stderr, "fib_cuda: invalid or composite CHALLENGE primes\n");
        return 2;
    }

    struct timespec t_verify_start{}, t_verify_end{};
    clock_gettime(CLOCK_MONOTONIC, &t_verify_start);

    uint64_t fn_mod_p[8];
    uint64_t fnm1_mod_p[8];
    for (int i = 0; i < 8; ++i) {
        if (ws.reduce_mod_u64(ws.d_ntt1, fn_len, primes[i], fn_mod_p[i]) != 0 ||
            ws.reduce_mod_u64(ws.d_ntt2, fnm1_len, primes[i], fnm1_mod_p[i]) != 0) {
            return 4;
        }
    }
    bool cassini_ok = check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);

    uint64_t fn_mod_pint = 0ULL;
    uint64_t fnm1_mod_pint = 0ULL;
    if (ws.reduce_mod_pint(ws.d_ntt1, fn_len, fn_mod_pint) != 0 ||
        ws.reduce_mod_pint(ws.d_ntt2, fnm1_len, fnm1_mod_pint) != 0) {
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
        if (!write_fibc_file_streamed(export_bin, n, bitlen, static_cast<size_t>(fn_len),
                                      read_fn_chunk, use_zstd)) {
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
    NttWorkspace ws;
    if (ws.init_scalars() != 0) {
        return 4;
    }

    uint64_t bitlen = limbs_bitlen(in_limbs.data(), in_limbs.size());
    if (bitlen == 0ULL) {
        return 0;
    }
    uint64_t* d_in = nullptr;
    if (cudaMalloc(&d_in, in_limbs.size() * sizeof(uint64_t)) != cudaSuccess) {
        return 4;
    }
    if (cudaMemcpy(d_in, in_limbs.data(), in_limbs.size() * sizeof(uint64_t), cudaMemcpyHostToDevice) != cudaSuccess) {
        cudaFree(d_in);
        return 4;
    }

    uint64_t n_fft = 0ULL;
    uint64_t dummy_mod = 0ULL;
    int rc = ws.square_to_words(&d_in, in_limbs.size(), bitlen,
                                in_limbs.size() * sizeof(uint64_t), false, dummy_mod, true, n_fft);
    if (d_in != nullptr) {
        cudaFree(d_in);
        d_in = nullptr;
    }
    if (rc != 0) {
        return rc;
    }

    uint64_t out_cap = (n_fft * 3ULL) / 4ULL;
    k_pack_48_to_64<<<grid_for_tile(out_cap), kTileSize>>>(ws.d_ntt2, n_fft, ws.d_ntt1, out_cap);
    if (cudaGetLastError() != cudaSuccess) {
        return 4;
    }
    uint64_t norm_len = 0ULL;
    if (ws.find_norm_len(ws.d_ntt1, out_cap, norm_len) != 0) {
        return 4;
    }
    out_limbs.resize(static_cast<size_t>(norm_len));
    if (norm_len > 0ULL && cudaMemcpy(out_limbs.data(), ws.d_ntt1,
                                      static_cast<size_t>(norm_len) * sizeof(uint64_t),
                                      cudaMemcpyDeviceToHost) != cudaSuccess) {
        return 4;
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

    // Tiled B_tile = 256 CarryOp prefix resolution mirroring GPU phase 1 -> scan -> phase 2.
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
