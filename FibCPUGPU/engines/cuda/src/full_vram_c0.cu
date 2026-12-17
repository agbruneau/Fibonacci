#include "full_vram_c0.cuh"

#include "fibc_io.hpp"
#include "garner_192.hpp"
#include "mul_sub.hpp"
#include "odirect_spill.hpp"
#include "primes_3p64.hpp"
#include "primes_device.cuh"

#include <algorithm>
#include <array>
#include <cstring>
#include <vector>

namespace fib::cuda3p {

namespace {

constexpr uint32_t kBlockElems = 256U;
constexpr uint64_t kRedChunkElems = 65536ULL;
constexpr uint64_t kMersenne61 = (1ULL << 61U) - 1ULL;
constexpr uint32_t kM61ChunkShift = static_cast<uint32_t>((3ULL * kRedChunkElems) % 61ULL);
constexpr uint64_t kStreamPinWords = 2ULL * 1024ULL * 1024ULL; // 16 MiB per pinned buffer

[[nodiscard]] constexpr uint64_t align32_u64(uint64_t v) noexcept {
    return (v + 31ULL) & ~31ULL;
}

[[nodiscard]] inline uint64_t host_mulmod_u64(uint64_t a, uint64_t b, uint64_t m) noexcept {
    return static_cast<uint64_t>((static_cast<unsigned __int128>(a) *
                                  static_cast<unsigned __int128>(b)) %
                                 m);
}

[[nodiscard]] inline uint64_t host_powmod_u64(uint64_t base, uint64_t exp, uint64_t m) noexcept {
    uint64_t res = 1ULL % m;
    base %= m;
    while (exp > 0ULL) {
        if ((exp & 1ULL) != 0ULL) {
            res = host_mulmod_u64(res, base, m);
        }
        base = host_mulmod_u64(base, base, m);
        exp >>= 1U;
    }
    return res;
}

[[nodiscard]] inline uint64_t host_mont_neg_inv64(uint64_t m) noexcept {
    uint64_t inv = 1ULL;
    for (int i = 0; i < 6; ++i) {
        inv *= (2ULL - m * inv);
    }
    return 0ULL - inv;
}

[[nodiscard]] inline uint64_t host_m61_rot_add(uint64_t acc, uint32_t sh, uint64_t add) noexcept {
    const uint64_t rot = (sh == 0U) ? acc : (((acc << sh) & kMersenne61) | (acc >> (61U - sh)));
    uint64_t s = rot + add;
    s = (s & kMersenne61) + (s >> 61U);
    if (s >= kMersenne61) {
        s -= kMersenne61;
    }
    return s;
}

inline void ck_c0(cudaError_t err, const char* what) {
    if (err != cudaSuccess) {
        throw FullVramC0AbortError(4, std::string("full_vram_c0: ") + what + ": " +
                                          cudaGetErrorString(err));
    }
}

struct DeviceU192 {
    uint64_t w0;
    uint64_t w1;
    uint64_t w2;
};

constexpr uint64_t kGarnerP1 = fib::common::P1;
constexpr uint64_t kGarnerP2 = fib::common::P2;
constexpr uint64_t kGarnerP3 = fib::common::P3;
constexpr uint64_t kGarnerP1InvP2M =
    fib::common::to_mont<kGarnerP2, fib::common::P2_NINV, fib::common::R2_P2>(
        fib::common::P1_INV_P2);
constexpr uint64_t kGarnerP1ModP3M =
    fib::common::to_mont<kGarnerP3, fib::common::P3_NINV, fib::common::R2_P3>(
        fib::common::P1_MOD_P3);
constexpr uint64_t kGarnerP12InvP3M =
    fib::common::to_mont<kGarnerP3, fib::common::P3_NINV, fib::common::R2_P3>(
        fib::common::P12_INV_P3);
constexpr fib::common::u128 kGarnerP12_128 =
    static_cast<fib::common::u128>(kGarnerP1) * static_cast<fib::common::u128>(kGarnerP2);
constexpr uint64_t kGarnerP12Lo = static_cast<uint64_t>(kGarnerP12_128);
constexpr uint64_t kGarnerP12Hi = static_cast<uint64_t>(kGarnerP12_128 >> 64U);

__device__ __forceinline__ DeviceU192 d_garner_192(uint64_t r1, uint64_t r2, uint64_t r3) {
    constexpr uint64_t P1 = kGarnerP1;
    constexpr uint64_t P2 = kGarnerP2;
    constexpr uint64_t P3 = kGarnerP3;
    constexpr uint64_t P1_INV_P2_M = kGarnerP1InvP2M;
    constexpr uint64_t P1_MOD_P3_M = kGarnerP1ModP3M;
    constexpr uint64_t P12_INV_P3_M = kGarnerP12InvP3M;
    constexpr uint64_t P12_LO = kGarnerP12Lo;
    constexpr uint64_t P12_HI = kGarnerP12Hi;

    const uint64_t r1_mod_p2 = (r1 >= P2) ? (r1 - P2) : r1;
    const uint64_t diff2 = cuda::d_sub_mod<P2>(r2, r1_mod_p2);
    const uint64_t x2 = cuda::d_mul_domain<1>(diff2, P1_INV_P2_M);

    const uint64_t r1_mod_p3 = (r1 >= P3) ? (r1 - P3) : r1;
    const uint64_t x2_mod_p3 = (x2 >= P3) ? (x2 - P3) : x2;
    const uint64_t p1_x2_mod_p3 = cuda::d_mul_domain<2>(P1_MOD_P3_M, x2_mod_p3);
    const uint64_t u = cuda::d_add_mod<P3>(r1_mod_p3, p1_x2_mod_p3);
    const uint64_t diff3 = cuda::d_sub_mod<P3>(r3, u);
    const uint64_t x3 = cuda::d_mul_domain<2>(diff3, P12_INV_P3_M);

    const uint64_t lo_p1x2 = P1 * x2;
    const uint64_t hi_p1x2 = __umul64hi(P1, x2);
    uint64_t acc0 = lo_p1x2 + r1;
    const uint64_t c_r1 = (acc0 < lo_p1x2) ? 1ULL : 0ULL;
    uint64_t acc1 = hi_p1x2 + c_r1;

    const uint64_t t_lo0 = P12_LO * x3;
    const uint64_t t_lo1 = __umul64hi(P12_LO, x3);
    const uint64_t t_hi0 = P12_HI * x3;
    const uint64_t t_hi1 = __umul64hi(P12_HI, x3);

    acc0 += t_lo0;
    const uint64_t c0 = (acc0 < t_lo0) ? 1ULL : 0ULL;

    const uint64_t s1a = acc1 + t_lo1;
    const uint64_t cy1a = (s1a < acc1) ? 1ULL : 0ULL;
    const uint64_t s1b = s1a + t_hi0;
    const uint64_t cy1b = (s1b < s1a) ? 1ULL : 0ULL;
    acc1 = s1b + c0;
    const uint64_t cy1c = (acc1 < s1b) ? 1ULL : 0ULL;

    const uint64_t acc2 = t_hi1 + cy1a + cy1b + cy1c;
    return DeviceU192{acc0, acc1, acc2};
}

// Shared 256-thread 1-bit carry/borrow lookahead within a block using __ballot_sync.
// `extra_gen` is 1 if this lane already generated an outgoing carry/borrow into lane+1.
// `blk_cin` is an incoming 1-bit carry/borrow into lane 0 of the block.
template <bool IsSub>
__device__ __forceinline__ void d_block_ripple_1bit(uint64_t& val, bool extra_gen, bool blk_cin,
                                                    uint32_t tid, bool& out_blk_cout,
                                                    bool& out_blk_all_prop) {
    __shared__ uint32_t s_wg[8];
    __shared__ uint32_t s_wp[8];

    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;

    const bool prop = IsSub ? (val == 0ULL) : (val == 0xFFFFFFFFFFFFFFFFULL);
    const uint32_t gmask = __ballot_sync(0xFFFFFFFFU, extra_gen);
    const uint32_t pmask = __ballot_sync(0xFFFFFFFFU, prop);

    const uint64_t intra64 =
        ((static_cast<uint64_t>(gmask) << 1ULL) + static_cast<uint64_t>(pmask)) ^
        static_cast<uint64_t>(pmask);
    if (lane == 0U) {
        s_wg[warp_id] = static_cast<uint32_t>((intra64 >> 32U) & 1ULL);
        s_wp[warp_id] = (pmask == 0xFFFFFFFFU) ? 1U : 0U;
    }
    __syncthreads();

    uint32_t wg_mask = 0U;
    uint32_t wp_mask = 0U;
#pragma unroll
    for (uint32_t w = 0U; w < 8U; ++w) {
        wg_mask |= (s_wg[w] << w);
        wp_mask |= (s_wp[w] << w);
    }
    const uint32_t blk_c =
        (((wg_mask << 1U) | (blk_cin ? 1U : 0U)) + wp_mask) ^ wp_mask;
    const uint64_t warp_cin = static_cast<uint64_t>((blk_c >> warp_id) & 1U);
    const uint64_t c64 =
        (((static_cast<uint64_t>(gmask) << 1ULL) | warp_cin) + static_cast<uint64_t>(pmask)) ^
        static_cast<uint64_t>(pmask);
    const uint64_t lane_cin = (c64 >> lane) & 1ULL;

    if constexpr (IsSub) {
        val -= lane_cin;
    } else {
        val += lane_cin;
    }

    out_blk_cout = ((blk_c >> 8U) & 1U) != 0U;
    const bool lane_prop_after = IsSub ? (val == 0ULL) : (val == 0xFFFFFFFFFFFFFFFFULL);
    out_blk_all_prop = (__syncthreads_and(lane_prop_after ? 1 : 0) != 0);
}

__global__ void k_garner_pass1(const uint64_t* r0, const uint64_t* r1, const uint64_t* r2,
                               uint64_t out_len, uint64_t* d_out,
                               Carry192* __restrict__ d_carries) {
    __shared__ uint64_t s_w1[258];
    __shared__ uint64_t s_w2[258];
    __shared__ uint64_t s_csmall[257];
    __shared__ uint64_t s_cin1[257];

    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    if (tid == 0U) {
        s_w1[0] = 0ULL;
        s_w2[0] = 0ULL;
        s_w2[1] = 0ULL;
        s_csmall[0] = 0ULL;
        s_cin1[0] = 0ULL;
    }

    DeviceU192 x{0ULL, 0ULL, 0ULL};
    if (idx < out_len) {
        x = d_garner_192(r0[idx], r1[idx], r2[idx]);
    }
    s_w1[tid + 1U] = x.w1;
    s_w2[tid + 2U] = x.w2;
    __syncthreads();

    const uint64_t u_sum = x.w0 + s_w1[tid];
    const uint64_t ca = (u_sum < x.w0) ? 1ULL : 0ULL;
    const uint64_t base_val = u_sum + s_w2[tid];
    const uint64_t cb = (base_val < u_sum) ? 1ULL : 0ULL;
    s_csmall[tid + 1U] = ca + cb;
    __syncthreads();

    const uint64_t val = base_val + s_csmall[tid];
    const uint64_t c_small = (val < base_val) ? 1ULL : 0ULL;
    s_cin1[tid + 1U] = c_small;
    __syncthreads();

    const uint64_t val2 = val + s_cin1[tid];
    const bool gen_bit = (val2 < val);
    uint64_t final_val = val2;
    bool blk_cout = false;
    bool blk_all_ones = false;
    d_block_ripple_1bit<false>(final_val, gen_bit, false, tid, blk_cout, blk_all_ones);
    (void)blk_all_ones;

    if (idx < out_len) {
        d_out[idx] = final_val;
    }

    if (tid == 255U) {
        // Carry out of index 255 into chunk+1 limbs {0, 1, 2}.
        uint64_t c0 = s_w1[256];
        const uint64_t s0 = c0 + s_w2[256];
        uint64_t cy0 = (s0 < c0) ? 1ULL : 0ULL;
        c0 = s0;

        const uint64_t rem0 = s_csmall[256] + s_cin1[256] + (blk_cout ? 1ULL : 0ULL);
        const uint64_t s1 = c0 + rem0;
        if (s1 < c0) {
            ++cy0;
        }
        c0 = s1;

        const uint64_t c1 = s_w2[257] + cy0;
        const uint64_t c2 = (c1 < s_w2[257]) ? 1ULL : 0ULL;
        d_carries[blk] = Carry192{c0, c1, c2};
    }
}

__global__ void k_garner_pass2(uint64_t* __restrict__ d_out, uint64_t out_len,
                               const Carry192* __restrict__ d_carries,
                               uint8_t* __restrict__ d_g, uint8_t* __restrict__ d_p) {
    __shared__ uint64_t s_low[4];
    __shared__ uint64_t s_c4;

    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    uint64_t val = (idx < out_len) ? d_out[idx] : 0ULL;
    if (tid < 4U) {
        s_low[tid] = val;
    }
    if (tid == 0U) {
        s_c4 = 0ULL;
    }
    __syncthreads();

    if (tid == 0U && blk > 0ULL) {
        const Carry192 ic = d_carries[blk - 1ULL];
        uint64_t c = ic.c0;

        const uint64_t w0 = s_low[0] + c;
        c = (w0 < s_low[0]) ? 1ULL : 0ULL;
        s_low[0] = w0;

        const uint64_t w1a = s_low[1] + ic.c1;
        uint64_t c1 = (w1a < s_low[1]) ? 1ULL : 0ULL;
        const uint64_t w1b = w1a + c;
        if (w1b < w1a) {
            ++c1;
        }
        s_low[1] = w1b;
        c = c1;

        const uint64_t w2a = s_low[2] + ic.c2;
        uint64_t c2 = (w2a < s_low[2]) ? 1ULL : 0ULL;
        const uint64_t w2b = w2a + c;
        if (w2b < w2a) {
            ++c2;
        }
        s_low[2] = w2b;

        const uint64_t w3 = s_low[3] + c2;
        s_c4 = (w3 < s_low[3]) ? 1ULL : 0ULL;
        s_low[3] = w3;
    }
    __syncthreads();

    if (tid < 4U) {
        val = s_low[tid];
    }
    const bool gen3 = (tid == 3U && s_c4 != 0ULL);
    bool blk_cout = false;
    bool blk_all_ones = false;
    d_block_ripple_1bit<false>(val, gen3, false, tid, blk_cout, blk_all_ones);

    if (idx < out_len) {
        d_out[idx] = val;
    } else {
        blk_all_ones = false;
    }
    if (tid == 0U) {
        d_g[blk] = blk_cout ? 1U : 0U;
        d_p[blk] = blk_all_ones ? 1U : 0U;
    }
}

__global__ void k_gp_scan_blocks(const uint8_t* __restrict__ d_g,
                                 const uint8_t* __restrict__ d_p, uint64_t count,
                                 uint8_t* __restrict__ d_cin,
                                 uint8_t* __restrict__ d_g_out,
                                 uint8_t* __restrict__ d_p_out) {
    __shared__ uint32_t s_wg[8];
    __shared__ uint32_t s_wp[8];

    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    const bool g = (idx < count) ? (d_g[idx] != 0U) : false;
    const bool p = (idx < count) ? (d_p[idx] != 0U) : false;

    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;

    const uint32_t gmask = __ballot_sync(0xFFFFFFFFU, g);
    const uint32_t pmask = __ballot_sync(0xFFFFFFFFU, p);
    const uint64_t intra64 =
        ((static_cast<uint64_t>(gmask) << 1ULL) + static_cast<uint64_t>(pmask)) ^
        static_cast<uint64_t>(pmask);
    if (lane == 0U) {
        s_wg[warp_id] = static_cast<uint32_t>((intra64 >> 32U) & 1ULL);
        s_wp[warp_id] = (pmask == 0xFFFFFFFFU) ? 1U : 0U;
    }
    __syncthreads();

    uint32_t wg_mask = 0U;
    uint32_t wp_mask = 0U;
#pragma unroll
    for (uint32_t w = 0U; w < 8U; ++w) {
        wg_mask |= (s_wg[w] << w);
        wp_mask |= (s_wp[w] << w);
    }
    const uint32_t blk_c = ((wg_mask << 1U) + wp_mask) ^ wp_mask;
    const uint64_t warp_cin = static_cast<uint64_t>((blk_c >> warp_id) & 1U);
    const uint64_t c64 =
        (((static_cast<uint64_t>(gmask) << 1ULL) | warp_cin) + static_cast<uint64_t>(pmask)) ^
        static_cast<uint64_t>(pmask);

    if (idx < count) {
        d_cin[idx] = static_cast<uint8_t>((c64 >> lane) & 1ULL);
    }
    if (tid == 0U && d_g_out != nullptr && d_p_out != nullptr) {
        d_g_out[blk] = ((blk_c >> 8U) & 1U) != 0U ? 1U : 0U;
        d_p_out[blk] = (wp_mask == 0xFFU) ? 1U : 0U;
    }
}

__global__ void k_gp_apply_parent_cin(const uint8_t* __restrict__ d_p,
                                      const uint8_t* __restrict__ d_parent_cin, uint64_t count,
                                      uint8_t* __restrict__ d_cin) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);
    const bool parent_c = (d_parent_cin[blk] != 0U);
    if (!parent_c) {
        return;
    }
    const bool p = (idx < count) ? (d_p[idx] != 0U) : true;
    // All elements [0 .. tid-1] within this block must have p == 1 for parent_c to reach tid.
    __shared__ uint32_t s_wp[8];
    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;
    const uint32_t pmask = __ballot_sync(0xFFFFFFFFU, p);
    if (lane == 0U) {
        s_wp[warp_id] = (pmask == 0xFFFFFFFFU) ? 1U : 0U;
    }
    __syncthreads();

    uint32_t wp_mask = 0U;
#pragma unroll
    for (uint32_t w = 0U; w < 8U; ++w) {
        wp_mask |= (s_wp[w] << w);
    }
    const uint32_t blk_c = (1U + wp_mask) ^ wp_mask;
    const uint64_t warp_cin = static_cast<uint64_t>((blk_c >> warp_id) & 1U);
    const uint64_t c64 = (warp_cin + static_cast<uint64_t>(pmask)) ^ static_cast<uint64_t>(pmask);
    if (idx < count && ((c64 >> lane) & 1ULL) != 0ULL) {
        d_cin[idx] = 1U;
    }
}

template <bool IsSub>
__global__ void k_apply_1bit_to_chunks(uint64_t* __restrict__ d_out, uint64_t out_len,
                                       const uint8_t* __restrict__ d_cin) {
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    if (d_cin[blk] == 0U) {
        return;
    }
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);
    uint64_t val = (idx < out_len) ? d_out[idx] : 0ULL;
    bool blk_cout = false;
    bool blk_all_prop = false;
    d_block_ripple_1bit<IsSub>(val, false, true, tid, blk_cout, blk_all_prop);
    (void)blk_cout;
    (void)blk_all_prop;
    if (idx < out_len) {
        d_out[idx] = val;
    }
}

__global__ void k_add_limbs_pass1(const uint64_t* __restrict__ a, uint64_t na,
                                  const uint64_t* __restrict__ b, uint64_t nb, uint64_t b_offset,
                                  uint64_t out_len, uint64_t* __restrict__ d_out,
                                  uint8_t* __restrict__ d_g, uint8_t* __restrict__ d_p) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    const uint64_t av = (idx < na) ? a[idx] : 0ULL;
    const uint64_t bv = (idx >= b_offset && (idx - b_offset) < nb) ? b[idx - b_offset] : 0ULL;
    uint64_t val = av + bv;
    const bool gen = (val < av);

    bool blk_cout = false;
    bool blk_all_ones = false;
    d_block_ripple_1bit<false>(val, gen, false, tid, blk_cout, blk_all_ones);

    if (idx < out_len) {
        d_out[idx] = val;
    } else {
        blk_all_ones = false;
    }
    if (tid == 0U) {
        d_g[blk] = blk_cout ? 1U : 0U;
        d_p[blk] = blk_all_ones ? 1U : 0U;
    }
}

__global__ void k_sub_limbs_pass1(const uint64_t* __restrict__ a, uint64_t na,
                                  const uint64_t* __restrict__ b, uint64_t nb, uint64_t out_len,
                                  uint64_t* __restrict__ d_out, uint8_t* __restrict__ d_g,
                                  uint8_t* __restrict__ d_p) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    const uint64_t av = (idx < na) ? a[idx] : 0ULL;
    const uint64_t bv = (idx < nb) ? b[idx] : 0ULL;
    uint64_t val = av - bv;
    const bool gen_borrow = (av < bv);

    bool blk_bout = false;
    bool blk_all_zero = false;
    d_block_ripple_1bit<true>(val, gen_borrow, false, tid, blk_bout, blk_all_zero);

    if (idx < out_len) {
        d_out[idx] = val;
    } else {
        blk_all_zero = false;
    }
    if (tid == 0U) {
        d_g[blk] = blk_bout ? 1U : 0U;
        d_p[blk] = blk_all_zero ? 1U : 0U;
    }
}

__global__ void k_shl_small_limbs(const uint64_t* __restrict__ src, uint64_t n, uint32_t shift,
                                  uint64_t* __restrict__ dst, uint64_t out_len) {
    const uint64_t idx =
        static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
        static_cast<uint64_t>(threadIdx.x);
    if (idx >= out_len) {
        return;
    }
    const uint64_t cur = (idx < n) ? src[idx] : 0ULL;
    const uint64_t prev = (idx > 0ULL && (idx - 1ULL) < n) ? src[idx - 1ULL] : 0ULL;
    dst[idx] = (cur << shift) | ((shift > 0U) ? (prev >> (64U - shift)) : 0ULL);
}

__global__ void k_add_const0_pass1(uint64_t* __restrict__ d_out, uint64_t out_len, uint64_t delta,
                                   bool is_sub, uint8_t* __restrict__ d_g,
                                   uint8_t* __restrict__ d_p) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    uint64_t val = (idx < out_len) ? d_out[idx] : 0ULL;
    bool gen = false;
    if (idx == 0ULL) {
        if (is_sub) {
            gen = (val < delta);
            val -= delta;
        } else {
            const uint64_t nv = val + delta;
            gen = (nv < val);
            val = nv;
        }
    }
    bool blk_cout = false;
    bool blk_all_prop = false;
    if (is_sub) {
        d_block_ripple_1bit<true>(val, gen, false, tid, blk_cout, blk_all_prop);
    } else {
        d_block_ripple_1bit<false>(val, gen, false, tid, blk_cout, blk_all_prop);
    }
    if (idx < out_len) {
        d_out[idx] = val;
    } else {
        blk_all_prop = false;
    }
    if (tid == 0U) {
        d_g[blk] = blk_cout ? 1U : 0U;
        d_p[blk] = blk_all_prop ? 1U : 0U;
    }
}

__global__ void k_find_top_limb(const uint64_t* __restrict__ buf, uint64_t max_len,
                                uint64_t* __restrict__ out_max_idx_plus1) {
    const uint64_t idx =
        static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
        static_cast<uint64_t>(threadIdx.x);
    const uint64_t stride =
        static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    uint64_t local_top = 0ULL;
    for (uint64_t i = idx; i < max_len; i += stride) {
        if (buf[i] != 0ULL) {
            local_top = i + 1ULL;
        }
    }
    // Warp-reduce max before atomicMax on global result.
#pragma unroll
    for (int offset = 16; offset > 0; offset >>= 1) {
        const uint64_t other = __shfl_xor_sync(0xFFFFFFFFU, local_top, offset);
        if (other > local_top) {
            local_top = other;
        }
    }
    if ((threadIdx.x & 31U) == 0U && local_top > 0ULL) {
        atomicMax(reinterpret_cast<unsigned long long*>(out_max_idx_plus1),
                  static_cast<unsigned long long>(local_top));
    }
}

__global__ void k_inject_tail_fault_word(uint64_t* d_buf, uint64_t idx) {
    if (threadIdx.x == 0U && blockIdx.x == 0U) {
        d_buf[idx] ^= 1ULL;
    }
}

// -----------------------------------------------------------------------------
// Zero-spill S3 signed-carry monoid {-1, 0, +1} + fused 1-pass Takahashi combine
// -----------------------------------------------------------------------------
// State encoding: -1 -> 0, 0 -> 1, +1 -> 2.
// Transfer function f: {0,1,2} -> {0,1,2} packed into 6 bits:
//   bits [1:0] = f(0), bits [3:2] = f(1), bits [5:4] = f(2). Identity = 0x24U.
__device__ __forceinline__ uint32_t d_compose_s3(uint32_t g, uint32_t f) {
    const uint32_t r0 = (g >> (((f >> 0U) & 3U) << 1U)) & 3U;
    const uint32_t r1 = (g >> (((f >> 2U) & 3U) << 1U)) & 3U;
    const uint32_t r2 = (g >> (((f >> 4U) & 3U) << 1U)) & 3U;
    return r0 | (r1 << 2U) | (r2 << 4U);
}

__device__ __forceinline__ uint32_t d_make_s3_fn(int32_t c1, uint64_t v) {
    const uint32_t fm1 = static_cast<uint32_t>(c1 - ((v == 0ULL) ? 1 : 0) + 1);
    const uint32_t f0 = static_cast<uint32_t>(c1 + 1);
    const uint32_t fp1 = static_cast<uint32_t>(c1 + ((v == 0xFFFFFFFFFFFFFFFFULL) ? 1 : 0) + 1);
    return fm1 | (f0 << 2U) | (fp1 << 4U);
}

__device__ __forceinline__ void d_block_scan_s3(uint32_t fn, uint32_t tid, uint32_t& out_lane_excl,
                                                uint32_t& out_blk_fn) {
    __shared__ uint32_t s_wfn[8];
    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;

    uint32_t pf = fn;
#pragma unroll
    for (int off = 1; off < 32; off <<= 1) {
        const uint32_t prev = __shfl_up_sync(0xFFFFFFFFU, pf, off);
        if (lane >= static_cast<uint32_t>(off)) {
            pf = d_compose_s3(pf, prev);
        }
    }
    if (lane == 31U) {
        s_wfn[warp_id] = pf;
    }
    __syncthreads();

    uint32_t warp_excl = 0x24U;
#pragma unroll
    for (uint32_t w = 0U; w < 8U; ++w) {
        if (w < warp_id) {
            warp_excl = d_compose_s3(s_wfn[w], warp_excl);
        }
    }
    const uint32_t prev_in_warp = __shfl_up_sync(0xFFFFFFFFU, pf, 1);
    out_lane_excl = (lane == 0U) ? warp_excl : d_compose_s3(prev_in_warp, warp_excl);
    out_blk_fn = d_compose_s3(pf, warp_excl);
}

__launch_bounds__(256, 4)
__global__ void k_takahashi_combine_c0(const uint64_t* __restrict__ d_sa, uint64_t nsa,
                                       const uint64_t* __restrict__ d_sc, uint64_t nsc,
                                       uint32_t bit_is_one, uint32_t k_is_odd, uint64_t out_len,
                                       uint64_t* __restrict__ d_odd,
                                       uint64_t* __restrict__ d_even,
                                       uint8_t* __restrict__ d_odd_g,
                                       uint8_t* __restrict__ d_odd_p,
                                       int64_t* __restrict__ d_signed_carries) {
    __shared__ int32_t s_dhi[257];

    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    const uint64_t av = (idx < nsa) ? d_sa[idx] : 0ULL;
    const uint64_t cv = (idx < nsc) ? d_sc[idx] : 0ULL;

    // Part 1: odd = S_c + S_a (1-bit unsigned carry lookahead, flushed early to keep regs low).
    {
        uint64_t odd_val = cv + av;
        const bool odd_gen = (odd_val < cv);
        bool odd_cout = false;
        bool odd_all_ones = false;
        d_block_ripple_1bit<false>(odd_val, odd_gen, false, tid, odd_cout, odd_all_ones);
        if (idx < out_len) {
            d_odd[idx] = odd_val;
        } else {
            odd_all_ones = false;
        }
        if (tid == 0U) {
            d_odd_g[blk] = odd_cout ? 1U : 0U;
            d_odd_p[blk] = odd_all_ones ? 1U : 0U;
        }
    }

    // Part 2: even = alpha * S_c - beta * S_a +/- 2 using exact signed S3 monoid scan.
    uint64_t p_lo = cv << 1U;
    uint64_t p_hi = cv >> 63U;
    if (bit_is_one != 0U) {
        const uint64_t p3 = p_lo + cv;
        p_hi += (p3 < p_lo) ? 1ULL : 0ULL;
        p_lo = p3;
    }

    uint64_t q_lo = av << 1U;
    uint64_t q_hi = av >> 63U;
    if (bit_is_one == 0U) {
        const uint64_t q3 = q_lo + av;
        q_hi += (q3 < q_lo) ? 1ULL : 0ULL;
        q_lo = q3;
    }

    uint64_t d_lo = p_lo - q_lo;
    int32_t d_hi = static_cast<int32_t>(p_hi) - static_cast<int32_t>(q_hi) -
                   ((p_lo < q_lo) ? 1 : 0);

    if (idx == 0ULL) {
        if (k_is_odd != 0U) {
            const uint64_t t = d_lo + 2ULL;
            if (t < d_lo) {
                ++d_hi;
            }
            d_lo = t;
        } else {
            if (d_lo < 2ULL) {
                --d_hi;
            }
            d_lo -= 2ULL;
        }
    }

    if (tid == 0U) {
        s_dhi[0] = 0;
    }
    s_dhi[tid + 1U] = d_hi;
    __syncthreads();

    const int32_t inc = s_dhi[tid];
    uint64_t v = d_lo;
    int32_t c1 = 0;
    if (inc > 0) {
        const uint64_t u = static_cast<uint64_t>(inc);
        v = d_lo + u;
        c1 = (v < d_lo) ? 1 : 0;
    } else if (inc < 0) {
        const uint64_t u = static_cast<uint64_t>(-inc);
        c1 = (d_lo < u) ? -1 : 0;
        v = d_lo - u;
    }

    const uint32_t fn = d_make_s3_fn(c1, v);
    uint32_t lane_excl = 0x24U;
    uint32_t blk_fn = 0x24U;
    d_block_scan_s3(fn, tid, lane_excl, blk_fn);

    const uint32_t cin_code = (lane_excl >> 2U) & 3U;
    if (cin_code == 2U) {
        ++v;
    } else if (cin_code == 0U) {
        --v;
    }
    if (idx < out_len) {
        d_even[idx] = v;
    }
    if (tid == 255U) {
        const int32_t c_ripple = static_cast<int32_t>((blk_fn >> 2U) & 3U) - 1;
        d_signed_carries[blk] = static_cast<int64_t>(s_dhi[256] + c_ripple);
    }
}

__launch_bounds__(256, 4)
__global__ void k_takahashi_lin_pass2(uint64_t* __restrict__ d_even, uint64_t out_len,
                                      const int64_t* __restrict__ d_signed_carries,
                                      uint8_t* __restrict__ d_s3_fn) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    uint64_t v = (idx < out_len) ? d_even[idx] : 0ULL;
    int32_t c1 = 0;
    if (tid == 0U && blk > 0ULL) {
        const int64_t sc = d_signed_carries[blk - 1ULL];
        if (sc > 0LL) {
            const uint64_t u = static_cast<uint64_t>(sc);
            const uint64_t nv = v + u;
            c1 = (nv < v) ? 1 : 0;
            v = nv;
        } else if (sc < 0LL) {
            const uint64_t u = static_cast<uint64_t>(-sc);
            c1 = (v < u) ? -1 : 0;
            v -= u;
        }
    }

    const uint32_t fn = d_make_s3_fn(c1, v);
    uint32_t lane_excl = 0x24U;
    uint32_t blk_fn = 0x24U;
    d_block_scan_s3(fn, tid, lane_excl, blk_fn);

    const uint32_t cin_code = (lane_excl >> 2U) & 3U;
    if (cin_code == 2U) {
        ++v;
    } else if (cin_code == 0U) {
        --v;
    }
    if (idx < out_len) {
        d_even[idx] = v;
    }

    const bool lane_ones = (idx < out_len && v == 0xFFFFFFFFFFFFFFFFULL);
    const bool lane_zeros = (idx < out_len && v == 0ULL);
    const bool all_ones = (__syncthreads_and(lane_ones ? 1 : 0) != 0);
    const bool all_zeros = (__syncthreads_and(lane_zeros ? 1 : 0) != 0);

    if (tid == 255U) {
        const int32_t c_out = static_cast<int32_t>((blk_fn >> 2U) & 3U) - 1;
        const uint32_t fm1 = static_cast<uint32_t>(c_out - (all_zeros ? 1 : 0) + 1);
        const uint32_t f0 = static_cast<uint32_t>(c_out + 1);
        const uint32_t fp1 = static_cast<uint32_t>(c_out + (all_ones ? 1 : 0) + 1);
        d_s3_fn[blk] = static_cast<uint8_t>(fm1 | (f0 << 2U) | (fp1 << 4U));
    }
}

__launch_bounds__(256, 4)
__global__ void k_s3_scan_blocks(const uint8_t* __restrict__ d_fn_in, uint64_t count,
                                 uint8_t* __restrict__ d_excl_out,
                                 uint8_t* __restrict__ d_blk_fn_out) {
    const uint32_t tid = threadIdx.x;
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);

    const uint32_t fn = (idx < count) ? static_cast<uint32_t>(d_fn_in[idx]) : 0x24U;
    uint32_t lane_excl = 0x24U;
    uint32_t blk_fn = 0x24U;
    d_block_scan_s3(fn, tid, lane_excl, blk_fn);

    if (idx < count) {
        d_excl_out[idx] = static_cast<uint8_t>(lane_excl);
    }
    if (tid == 255U && d_blk_fn_out != nullptr) {
        d_blk_fn_out[blk] = static_cast<uint8_t>(blk_fn);
    }
}

__launch_bounds__(256, 4)
__global__ void k_s3_apply_parent_fn(const uint8_t* __restrict__ d_parent_excl, uint64_t count,
                                     uint8_t* __restrict__ d_excl) {
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(threadIdx.x);
    if (idx >= count) {
        return;
    }
    const uint32_t pfn = static_cast<uint32_t>(d_parent_excl[blk]);
    if (pfn == 0x24U) {
        return;
    }
    d_excl[idx] = static_cast<uint8_t>(d_compose_s3(static_cast<uint32_t>(d_excl[idx]), pfn));
}

__launch_bounds__(256, 4)
__global__ void k_apply_s3_to_chunks(uint64_t* __restrict__ d_even, uint64_t out_len,
                                     const uint8_t* __restrict__ d_excl) {
    const uint64_t blk = static_cast<uint64_t>(blockIdx.x);
    const uint32_t cin_code = (static_cast<uint32_t>(d_excl[blk]) >> 2U) & 3U;
    if (cin_code == 1U) {
        return;
    }
    const uint32_t tid = threadIdx.x;
    const uint64_t idx = blk * static_cast<uint64_t>(kBlockElems) + static_cast<uint64_t>(tid);
    uint64_t val = (idx < out_len) ? d_even[idx] : 0ULL;
    bool blk_cout = false;
    bool blk_prop = false;
    if (cin_code == 2U) {
        d_block_ripple_1bit<false>(val, false, true, tid, blk_cout, blk_prop);
    } else {
        d_block_ripple_1bit<true>(val, false, true, tid, blk_cout, blk_prop);
    }
    (void)blk_cout;
    (void)blk_prop;
    if (idx < out_len) {
        d_even[idx] = val;
    }
}

// -----------------------------------------------------------------------------
// Zero-spill GPU reduction modulo Mersenne prime 2^61 - 1 (pair a, b)
// -----------------------------------------------------------------------------
__device__ __forceinline__ uint64_t d_m61_add(uint64_t a, uint64_t b) {
    uint64_t s = a + b;
    if (s >= kMersenne61) {
        s -= kMersenne61;
    }
    return s;
}

__launch_bounds__(256, 4)
__global__ void k_reduce_mersenne61_pair(const uint64_t* __restrict__ d_a, uint64_t na,
                                         const uint64_t* __restrict__ d_b, uint64_t nb,
                                         uint64_t num_chunks,
                                         uint64_t* __restrict__ d_partials) {
    __shared__ uint64_t s_warp[8];
    const uint32_t tid = threadIdx.x;
    const uint32_t pair_idx = blockIdx.y;
    const uint64_t* ptr = (pair_idx == 0U) ? d_a : d_b;
    const uint64_t n = (pair_idx == 0U) ? na : nb;
    const uint32_t lane_sh = (3U * tid) % 61U;

    for (uint64_t blk = static_cast<uint64_t>(blockIdx.x); blk < num_chunks;
         blk += static_cast<uint64_t>(gridDim.x)) {
        const uint64_t base = blk * kRedChunkElems;
        uint64_t acc = 0ULL;
        if (base < n) {
            for (int t = 255; t >= 0; --t) {
                const uint64_t idx = base + (static_cast<uint64_t>(t) << 8U) + tid;
                const uint64_t w = (idx < n) ? ptr[idx] : 0ULL;
                const uint64_t rot = ((acc << 36U) & kMersenne61) | (acc >> 25U);
                const uint64_t wr = (w & kMersenne61) + (w >> 61U);
                uint64_t s = rot + wr;
                s = (s & kMersenne61) + (s >> 61U);
                if (s >= kMersenne61) {
                    s -= kMersenne61;
                }
                acc = s;
            }
            if (lane_sh != 0U) {
                acc = ((acc << lane_sh) & kMersenne61) | (acc >> (61U - lane_sh));
            }
        }

#pragma unroll
        for (int off = 16; off > 0; off >>= 1) {
            const uint64_t other = __shfl_down_sync(0xFFFFFFFFU, acc, off);
            acc = d_m61_add(acc, other);
        }
        if ((tid & 31U) == 0U) {
            s_warp[tid >> 5U] = acc;
        }
        __syncthreads();
        if (tid == 0U) {
            uint64_t sum = 0ULL;
#pragma unroll
            for (uint32_t w = 0U; w < 8U; ++w) {
                sum = d_m61_add(sum, s_warp[w]);
            }
            d_partials[static_cast<uint64_t>(pair_idx) * num_chunks + blk] = sum;
        }
        __syncthreads();
    }
}

// -----------------------------------------------------------------------------
// Zero-spill GPU Montgomery 64-bit reduction modulo 8 odd CHALLENGE primes
// -----------------------------------------------------------------------------
__device__ __forceinline__ uint64_t d_add_mod_any64(uint64_t a, uint64_t b, uint64_t m) {
    const uint64_t s = a + b;
    return (s < a || s >= m) ? (s - m) : s;
}

__device__ __forceinline__ uint64_t d_mont_mul_any_odd(uint64_t a, uint64_t b, uint64_t m,
                                                       uint64_t ninv) {
    const uint64_t lo = a * b;
    const uint64_t hi = __umul64hi(a, b);
    const uint64_t q = lo * ninv;
    const uint64_t qm_hi = __umul64hi(q, m);
    const uint64_t carry_lo = (lo != 0ULL) ? 1ULL : 0ULL;
    const uint64_t s1 = hi + qm_hi;
    const uint64_t c1 = (s1 < hi) ? 1ULL : 0ULL;
    uint64_t s2 = s1 + carry_lo;
    const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
    if ((c1 | c2) != 0ULL || s2 >= m) {
        s2 -= m;
    }
    return s2;
}

__device__ __forceinline__ uint64_t d_mont_fma_any_odd(uint64_t acc, uint64_t mult, uint64_t w,
                                                       uint64_t m, uint64_t ninv) {
    const uint64_t p_lo = acc * mult;
    const uint64_t p_hi = __umul64hi(acc, mult);
    const uint64_t lo = p_lo + w;
    const uint64_t hi = p_hi + ((lo < p_lo) ? 1ULL : 0ULL);
    const uint64_t q = lo * ninv;
    const uint64_t qm_hi = __umul64hi(q, m);
    const uint64_t carry_lo = (lo != 0ULL) ? 1ULL : 0ULL;
    const uint64_t s1 = hi + qm_hi;
    const uint64_t c1 = (s1 < hi) ? 1ULL : 0ULL;
    uint64_t s2 = s1 + carry_lo;
    const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
    if ((c1 | c2) != 0ULL || s2 >= m) {
        s2 -= m;
    }
    return s2;
}

__launch_bounds__(256, 4)
__global__ void k_reduce_challenge8_mont_pair(const uint64_t* __restrict__ d_a, uint64_t na,
                                              const uint64_t* __restrict__ d_b, uint64_t nb,
                                              const uint64_t* __restrict__ d_meta,
                                              uint64_t num_chunks,
                                              uint64_t* __restrict__ d_partials) {
    __shared__ uint64_t s_warp[8];
    const uint32_t tid = threadIdx.x;
    const uint32_t prime_idx = blockIdx.x;
    const uint32_t pair_idx = blockIdx.z;

    const uint64_t* meta = d_meta + static_cast<uint64_t>(prime_idx) * 260ULL;
    const uint64_t m = meta[0];
    const uint64_t ninv = meta[1];
    const uint64_t b256_m = meta[2];
    const uint64_t pow_r = meta[4ULL + static_cast<uint64_t>(tid)];

    const uint64_t* ptr = (pair_idx == 0U) ? d_a : d_b;
    const uint64_t n = (pair_idx == 0U) ? na : nb;
    const uint64_t out_base = (static_cast<uint64_t>(pair_idx) * 8ULL + prime_idx) * num_chunks;

    for (uint64_t blk = static_cast<uint64_t>(blockIdx.y); blk < num_chunks;
         blk += static_cast<uint64_t>(gridDim.y)) {
        const uint64_t base = blk * kRedChunkElems;
        uint64_t val = 0ULL;
        if (base < n) {
            uint64_t acc = 0ULL;
            for (int t = 255; t >= 0; --t) {
                const uint64_t idx = base + (static_cast<uint64_t>(t) << 8U) + tid;
                const uint64_t w = (idx < n) ? ptr[idx] : 0ULL;
                acc = d_mont_fma_any_odd(acc, b256_m, w, m, ninv);
            }
            val = d_mont_mul_any_odd(acc, pow_r, m, ninv);
        }

#pragma unroll
        for (int off = 16; off > 0; off >>= 1) {
            const uint64_t other = __shfl_down_sync(0xFFFFFFFFU, val, off);
            val = d_add_mod_any64(val, other, m);
        }
        if ((tid & 31U) == 0U) {
            s_warp[tid >> 5U] = val;
        }
        __syncthreads();
        if (tid == 0U) {
            uint64_t sum = 0ULL;
#pragma unroll
            for (uint32_t w = 0U; w < 8U; ++w) {
                sum = d_add_mod_any64(sum, s_warp[w], m);
            }
            d_partials[out_base + blk] = sum;
        }
        __syncthreads();
    }
}

void run_s3_scan_inplace_gpu(uint8_t** d_fn, uint8_t** d_excl, uint64_t num_chunks,
                             cudaStream_t stream) {
    std::array<uint64_t, 4> counts{};
    int levels = 0;
    uint64_t cur = num_chunks;
    while (levels < 4) {
        counts[levels] = cur;
        const uint64_t next = (cur + kBlockElems - 1ULL) / kBlockElems;
        if (next <= 1ULL || levels == 3) {
            k_s3_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
                d_fn[levels], cur, d_excl[levels], nullptr);
            ck_c0(cudaGetLastError(), "k_s3_scan_blocks top");
            ++levels;
            break;
        }
        k_s3_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
            d_fn[levels], cur, d_excl[levels], d_fn[levels + 1]);
        ck_c0(cudaGetLastError(), "k_s3_scan_blocks level");
        cur = next;
        ++levels;
    }
    for (int lvl = levels - 2; lvl >= 0; --lvl) {
        const uint64_t blks = (counts[lvl] + kBlockElems - 1ULL) / kBlockElems;
        k_s3_apply_parent_fn<<<static_cast<uint32_t>(blks), kBlockElems, 0, stream>>>(
            d_excl[lvl + 1], counts[lvl], d_excl[lvl]);
        ck_c0(cudaGetLastError(), "k_s3_apply_parent_fn");
    }
}

// Host helpers for GPU linear big-int operations & 2-pass Garner host fallback (Ci2Buf / CiPlus).

uint64_t gpu_trim_len(const uint64_t* d_buf, uint64_t cap, uint32_t* d_scratch_u64,
                      cudaStream_t stream) {
    if (cap == 0ULL) {
        return 0ULL;
    }
    uint64_t* d_top = reinterpret_cast<uint64_t*>(d_scratch_u64) + 1ULL;
    ck_c0(cudaMemsetAsync(d_top, 0, sizeof(uint64_t), stream), "memset d_top");
    const uint32_t blocks =
        static_cast<uint32_t>(std::min<uint64_t>(1024ULL, (cap + 255ULL) / 256ULL));
    k_find_top_limb<<<blocks, 256, 0, stream>>>(d_buf, cap, d_top);
    ck_c0(cudaGetLastError(), "k_find_top_limb");
    uint64_t top = 0ULL;
    ck_c0(cudaMemcpyAsync(&top, d_top, sizeof(uint64_t), cudaMemcpyDeviceToHost, stream),
          "D2H top");
    ck_c0(cudaStreamSynchronize(stream), "sync top");
    return top;
}

void garner_reconstruct_host_64(const uint64_t* r0, const uint64_t* r1, const uint64_t* r2,
                                uint64_t len, uint64_t* out, uint64_t& out_trimmed) {
    unsigned __int128 carry = 0U;
    for (uint64_t i = 0ULL; i < len; ++i) {
        const fib::common::U192 c = fib::common::garner_192_fast(r0[i], r1[i], r2[i]);
        const unsigned __int128 lo = static_cast<unsigned __int128>(c.w0) +
                                     static_cast<unsigned __int128>(static_cast<uint64_t>(carry));
        out[i] = static_cast<uint64_t>(lo);
        const unsigned __int128 mid = static_cast<unsigned __int128>(c.w1) +
                                      (lo >> 64U) + (carry >> 64U);
        const unsigned __int128 hi = static_cast<unsigned __int128>(c.w2) + (mid >> 64U);
        carry = (hi << 64U) | static_cast<uint64_t>(mid);
    }
    out_trimmed = len;
    while (out_trimmed > 0ULL && out[out_trimmed - 1ULL] == 0ULL) {
        --out_trimmed;
    }
}

} // namespace

FullVramC0Executor::~FullVramC0Executor() {
    destroy();
}

void FullVramC0Executor::destroy() noexcept {
    ctx_.destroy();
    if (d_pool_ != nullptr) {
        cudaFree(d_pool_);
        d_pool_ = nullptr;
        for (size_t i = 0ULL; i < 5ULL; ++i) {
            d_ntt_[i] = nullptr;
        }
    } else {
        for (size_t i = 0ULL; i < 5ULL; ++i) {
            if (d_ntt_[i] != nullptr) {
                cudaFree(d_ntt_[i]);
                d_ntt_[i] = nullptr;
            }
        }
    }
    pool_words_ = 0ULL;
    d_state_ = nullptr;
    state_half_stride_ = 0ULL;
    if (d_mul_scratch_ != nullptr) {
        cudaFree(d_mul_scratch_);
        d_mul_scratch_ = nullptr;
    }
    mul_scratch_words_ = 0ULL;
    for (size_t i = 0ULL; i < 6ULL; ++i) {
        if (d_work_[i] != nullptr) {
            cudaFree(d_work_[i]);
            d_work_[i] = nullptr;
        }
    }
    for (size_t i = 0ULL; i < 3ULL; ++i) {
        if (h_pin_r_[i] != nullptr) {
            cudaFreeHost(h_pin_r_[i]);
            h_pin_r_[i] = nullptr;
        }
    }
    for (size_t i = 0ULL; i < 2ULL; ++i) {
        if (ev_stream_pin_[i] != nullptr) {
            cudaEventDestroy(ev_stream_pin_[i]);
            ev_stream_pin_[i] = nullptr;
        }
        if (h_stream_pin_[i] != nullptr) {
            cudaFreeHost(h_stream_pin_[i]);
            h_stream_pin_[i] = nullptr;
        }
    }
    stream_pin_words_ = 0ULL;
    if (d_reduce_partials_ != nullptr) {
        cudaFree(d_reduce_partials_);
        d_reduce_partials_ = nullptr;
    }
    reduce_partials_cap_ = 0ULL;
    if (d_mont_meta_ != nullptr) {
        cudaFree(d_mont_meta_);
        d_mont_meta_ = nullptr;
    }
    if (d_carries_ != nullptr) {
        cudaFree(d_carries_);
        d_carries_ = nullptr;
    }
    for (int lvl = 0; lvl < 4; ++lvl) {
        if (d_gp_g_[lvl] != nullptr) {
            cudaFree(d_gp_g_[lvl]);
            d_gp_g_[lvl] = nullptr;
        }
        if (d_gp_p_[lvl] != nullptr) {
            cudaFree(d_gp_p_[lvl]);
            d_gp_p_[lvl] = nullptr;
        }
        if (d_gp_cin_[lvl] != nullptr) {
            cudaFree(d_gp_cin_[lvl]);
            d_gp_cin_[lvl] = nullptr;
        }
    }
    if (d_tail_flag_ != nullptr) {
        cudaFree(d_tail_flag_);
        d_tail_flag_ = nullptr;
    }
    if (d_signed_carries_ != nullptr) {
        cudaFree(d_signed_carries_);
        d_signed_carries_ = nullptr;
    }
    if (owns_streams_) {
        if (stream_comp_ != nullptr) {
            cudaStreamDestroy(stream_comp_);
        }
        if (stream_dma_ != nullptr) {
            cudaStreamDestroy(stream_dma_);
        }
    } else if (stream_dma_ != nullptr) {
        cudaStreamDestroy(stream_dma_);
    }
    stream_comp_ = nullptr;
    stream_dma_ = nullptr;
    owns_streams_ = false;
    num_ntt_slots_ = 0ULL;
    ntt_slot_elems_ = 0ULL;
    work_cap_limbs_ = 0ULL;
    pin_cap_limbs_ = 0ULL;
    max_chunks_ = 0ULL;
    gp_cap_chunks_ = 0ULL;
    max_op_limbs_ = 0ULL;
    max_out_limbs_ = 0ULL;
    max_nfft_ = 0ULL;
    initialized_ = false;
}

std::vector<uint64_t> FullVramC0Executor::build_takahashi_milestones(uint64_t n) {
    if (n <= 93ULL) {
        return {n};
    }
    const fib::common::PrefixSplit ps = fib::common::advance_uint64_prefix_split(n);
    std::vector<uint64_t> milestones;
    milestones.reserve(static_cast<size_t>(ps.remaining_bits) + 1ULL);
    uint64_t k_cur = ps.prefix;
    milestones.push_back(k_cur);
    for (uint32_t s = ps.remaining_bits; s > 0U; --s) {
        const bool bit = ((n >> (s - 1U)) & 1ULL) != 0ULL;
        k_cur = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
        milestones.push_back(k_cur);
    }
    return milestones;
}

uint64_t FullVramC0Executor::max_supported_prefix_milestone(
    const std::vector<uint64_t>& milestones, uint64_t vram_budget_bytes) noexcept {
    for (auto it = milestones.rbegin(); it != milestones.rend(); ++it) {
        const uint64_t k = *it;
        if (k == 0ULL) {
            continue;
        }
        if (req_tier_guard_bytes(VRAMTier::C0Direct, k) <= vram_budget_bytes) {
            return k;
        }
    }
    return 0ULL;
}

void FullVramC0Executor::init(VRAMTier tier, uint64_t max_n, cudaStream_t stream) {
    const uint64_t l_half = std::max<uint64_t>(64ULL, limbs_for_fib(max_n / 2ULL + (max_n & 1ULL)) + 16ULL);
    init_for_limbs(tier, l_half, stream);
}

void FullVramC0Executor::init_for_limbs(VRAMTier tier, uint64_t max_op_limbs, cudaStream_t stream) {
    if (tier != VRAMTier::C0Direct && tier != VRAMTier::C0Kara &&
        tier != VRAMTier::Ci2Buf && tier != VRAMTier::CiPlus) {
        throw FullVramC0AbortError(4, std::string("FullVramC0Executor does not handle tier ") +
                                          vram_tier_name(tier));
    }
    destroy();

    tier_ = tier;
    max_op_limbs_ = std::max<uint64_t>(64ULL, max_op_limbs);
    max_out_limbs_ = 2ULL * max_op_limbs_ + 64ULL;

    if (tier_ == VRAMTier::C0Kara) {
        const uint64_t split = (max_op_limbs_ + 1ULL) / 2ULL;
        const uint64_t min_kara = std::max<uint64_t>(1024ULL, 2ULL * (split + 4ULL) + 8ULL);
        max_nfft_ = next_5smooth(min_kara);
        num_ntt_slots_ = 5ULL;
    } else {
        const uint64_t min_direct = std::max<uint64_t>(1024ULL, max_out_limbs_);
        max_nfft_ = next_5smooth(min_direct);
        if (tier_ == VRAMTier::C0Direct) {
            num_ntt_slots_ = 3ULL;
        } else if (tier_ == VRAMTier::Ci2Buf) {
            num_ntt_slots_ = 2ULL;
        } else {
            num_ntt_slots_ = 1ULL;
        }
    }
    ntt_slot_elems_ = (tier_ == VRAMTier::C0Direct) ? align32_u64(max_nfft_) : max_nfft_;
    work_cap_limbs_ = std::max<uint64_t>(max_nfft_, max_out_limbs_ + 32ULL);

    if (stream != nullptr) {
        stream_comp_ = stream;
        ck_c0(cudaStreamCreateWithFlags(&stream_dma_, cudaStreamNonBlocking),
              "create stream_dma");
        owns_streams_ = false;
    } else {
        ck_c0(cudaStreamCreateWithFlags(&stream_comp_, cudaStreamNonBlocking),
              "create stream_comp");
        ck_c0(cudaStreamCreateWithFlags(&stream_dma_, cudaStreamNonBlocking),
              "create stream_dma");
        owns_streams_ = true;
    }

    if (tier_ == VRAMTier::C0Direct) {
        // Compacted contiguous single VRAM pool:
        //   3 * align32(max_nfft_) + 2 * align32(max_op_limbs_ + 64) words
        //   (~4.56 GiB @ 10B, ~9.52 GiB @ 25B <= 13.5 GiB RTX 5080 budget).
        state_half_stride_ = align32_u64(max_op_limbs_ + 64ULL);
        pool_words_ = 3ULL * ntt_slot_elems_ + 2ULL * state_half_stride_;
        ck_c0(cudaMalloc(&d_pool_, static_cast<size_t>(pool_words_ * sizeof(uint64_t))),
              "cudaMalloc d_pool C0Direct");
        d_ntt_[0] = d_pool_;
        d_ntt_[1] = d_pool_ + ntt_slot_elems_;
        d_ntt_[2] = d_pool_ + 2ULL * ntt_slot_elems_;
        d_state_ = d_pool_ + 3ULL * ntt_slot_elems_;
    } else {
        for (size_t i = 0ULL; i < num_ntt_slots_; ++i) {
            ck_c0(cudaMalloc(&d_ntt_[i], static_cast<size_t>(ntt_slot_elems_ * sizeof(uint64_t))),
                  "cudaMalloc d_ntt slot");
        }
        for (size_t i = 0ULL; i < 6ULL; ++i) {
            ck_c0(cudaMalloc(&d_work_[i], static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))),
                  "cudaMalloc d_work");
        }
        if (tier_ == VRAMTier::Ci2Buf || tier_ == VRAMTier::CiPlus) {
            pin_cap_limbs_ = work_cap_limbs_;
            for (size_t i = 0ULL; i < 3ULL; ++i) {
                ck_c0(cudaHostAlloc(&h_pin_r_[i],
                                    static_cast<size_t>(pin_cap_limbs_ * sizeof(uint64_t)),
                                    cudaHostAllocDefault),
                      "cudaHostAlloc h_pin_r");
            }
        }
    }

    ck_c0(cudaMalloc(&d_tail_flag_, 4ULL * sizeof(uint64_t)), "cudaMalloc d_tail_flag");

    const uint64_t init_chunks = (work_cap_limbs_ + kBlockElems - 1ULL) / kBlockElems;
    ensure_gp_capacity(init_chunks);

    ctx_.configure(max_nfft_, stream_comp_);
    ck_c0(cudaStreamSynchronize(stream_comp_), "init sync");
    initialized_ = true;
}

void FullVramC0Executor::ensure_gp_capacity(uint64_t num_chunks) {
    const uint64_t need = std::max<uint64_t>(256ULL, num_chunks);
    if (need <= gp_cap_chunks_ && d_signed_carries_ != nullptr) {
        return;
    }
    if (d_carries_ != nullptr) {
        cudaFree(d_carries_);
        d_carries_ = nullptr;
    }
    if (d_signed_carries_ != nullptr) {
        cudaFree(d_signed_carries_);
        d_signed_carries_ = nullptr;
    }
    for (int lvl = 0; lvl < 4; ++lvl) {
        if (d_gp_g_[lvl] != nullptr) {
            cudaFree(d_gp_g_[lvl]);
            d_gp_g_[lvl] = nullptr;
        }
        if (d_gp_p_[lvl] != nullptr) {
            cudaFree(d_gp_p_[lvl]);
            d_gp_p_[lvl] = nullptr;
        }
        if (d_gp_cin_[lvl] != nullptr) {
            cudaFree(d_gp_cin_[lvl]);
            d_gp_cin_[lvl] = nullptr;
        }
    }

    ck_c0(cudaMalloc(&d_carries_, static_cast<size_t>(need * sizeof(Carry192))),
          "cudaMalloc d_carries");
    ck_c0(cudaMalloc(&d_signed_carries_, static_cast<size_t>(need * sizeof(int64_t))),
          "cudaMalloc d_signed_carries");
    uint64_t sz = need;
    for (int lvl = 0; lvl < 4; ++lvl) {
        ck_c0(cudaMalloc(&d_gp_g_[lvl], static_cast<size_t>(sz)), "cudaMalloc d_gp_g");
        ck_c0(cudaMalloc(&d_gp_p_[lvl], static_cast<size_t>(sz)), "cudaMalloc d_gp_p");
        ck_c0(cudaMalloc(&d_gp_cin_[lvl], static_cast<size_t>(sz)), "cudaMalloc d_gp_cin");
        sz = std::max<uint64_t>(1ULL, (sz + kBlockElems - 1ULL) / kBlockElems);
    }
    max_chunks_ = need;
    gp_cap_chunks_ = need;
}

void FullVramC0Executor::ensure_stream_pin_buffers() {
    if (h_stream_pin_[0] != nullptr) {
        return;
    }
    stream_pin_words_ = kStreamPinWords;
    for (int i = 0; i < 2; ++i) {
        ck_c0(cudaHostAlloc(&h_stream_pin_[i],
                            static_cast<size_t>(stream_pin_words_ * sizeof(uint64_t)),
                            cudaHostAllocDefault),
              "cudaHostAlloc h_stream_pin");
        ck_c0(cudaEventCreateWithFlags(&ev_stream_pin_[i], cudaEventDisableTiming),
              "cudaEventCreate ev_stream_pin");
    }
}

void FullVramC0Executor::ensure_reduce_partials(uint64_t elems) {
    if (elems <= reduce_partials_cap_ && d_reduce_partials_ != nullptr) {
        return;
    }
    if (d_reduce_partials_ != nullptr) {
        cudaFree(d_reduce_partials_);
        d_reduce_partials_ = nullptr;
    }
    const uint64_t cap = std::max<uint64_t>(256ULL, elems);
    ck_c0(cudaMalloc(&d_reduce_partials_, static_cast<size_t>(cap * sizeof(uint64_t))),
          "cudaMalloc d_reduce_partials");
    reduce_partials_cap_ = cap;
}

void FullVramC0Executor::ensure_mul_scratch(uint64_t nfft) {
    if (nfft <= mul_scratch_words_ && d_mul_scratch_ != nullptr) {
        return;
    }
    if (d_mul_scratch_ != nullptr) {
        cudaFree(d_mul_scratch_);
        d_mul_scratch_ = nullptr;
    }
    ck_c0(cudaMalloc(&d_mul_scratch_, static_cast<size_t>(nfft * sizeof(uint64_t))),
          "cudaMalloc d_mul_scratch");
    mul_scratch_words_ = nfft;
}

void FullVramC0Executor::takahashi_combine_gpu(const uint64_t* d_sa, uint64_t nsa,
                                               const uint64_t* d_sc, uint64_t nsc, bool bit,
                                               bool k_is_odd, uint64_t out_len, uint64_t* d_out_a,
                                               uint64_t* d_out_c, cudaStream_t stream) {
    if (out_len == 0ULL) {
        return;
    }
    const uint64_t num_chunks = (out_len + kBlockElems - 1ULL) / kBlockElems;
    ensure_gp_capacity(num_chunks);
    uint64_t* d_odd = bit ? d_out_a : d_out_c;
    uint64_t* d_even = bit ? d_out_c : d_out_a;

    k_takahashi_combine_c0<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_sa, nsa, d_sc, nsc, bit ? 1U : 0U, k_is_odd ? 1U : 0U, out_len, d_odd, d_even,
        d_gp_g_[0], d_gp_p_[0], d_signed_carries_);
    ck_c0(cudaGetLastError(), "k_takahashi_combine_c0");

    if (num_chunks <= 1ULL) {
        return;
    }

    // Resolve odd = S_c + S_a cross-block 1-bit carries.
    std::array<uint64_t, 4> counts{};
    int levels = 0;
    uint64_t cur = num_chunks;
    while (levels < 4) {
        counts[levels] = cur;
        const uint64_t next = (cur + kBlockElems - 1ULL) / kBlockElems;
        if (next <= 1ULL || levels == 3) {
            k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
                d_gp_g_[levels], d_gp_p_[levels], cur, d_gp_cin_[levels], nullptr, nullptr);
            ck_c0(cudaGetLastError(), "k_gp_scan_blocks odd top");
            ++levels;
            break;
        }
        k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
            d_gp_g_[levels], d_gp_p_[levels], cur, d_gp_cin_[levels], d_gp_g_[levels + 1],
            d_gp_p_[levels + 1]);
        ck_c0(cudaGetLastError(), "k_gp_scan_blocks odd level");
        cur = next;
        ++levels;
    }
    for (int lvl = levels - 2; lvl >= 0; --lvl) {
        const uint64_t blks = (counts[lvl] + kBlockElems - 1ULL) / kBlockElems;
        k_gp_apply_parent_cin<<<static_cast<uint32_t>(blks), kBlockElems, 0, stream>>>(
            d_gp_p_[lvl], d_gp_cin_[lvl + 1], counts[lvl], d_gp_cin_[lvl]);
        ck_c0(cudaGetLastError(), "k_gp_apply_parent_cin odd");
    }
    k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_odd, out_len, d_gp_cin_[0]);
    ck_c0(cudaGetLastError(), "k_apply_1bit_to_chunks odd");

    // Resolve even = alpha * S_c - beta * S_a +/- 2 cross-block signed carries via S3 monoid.
    k_takahashi_lin_pass2<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_even, out_len, d_signed_carries_, d_gp_g_[0]);
    ck_c0(cudaGetLastError(), "k_takahashi_lin_pass2");
    run_s3_scan_inplace_gpu(d_gp_g_, d_gp_cin_, num_chunks, stream);
    k_apply_s3_to_chunks<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_even, out_len, d_gp_cin_[0]);
    ck_c0(cudaGetLastError(), "k_apply_s3_to_chunks");
}

void FullVramC0Executor::garner_carry_2pass_gpu(const uint64_t* d_r0, const uint64_t* d_r1,
                                                const uint64_t* d_r2, uint64_t out_len,
                                                uint64_t* d_out, cudaStream_t stream) {
    if (out_len == 0ULL) {
        return;
    }
    const uint64_t num_chunks = (out_len + kBlockElems - 1ULL) / kBlockElems;
    ensure_gp_capacity(num_chunks);

    k_garner_pass1<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_r0, d_r1, d_r2, out_len, d_out, d_carries_);
    ck_c0(cudaGetLastError(), "k_garner_pass1");

    if (num_chunks <= 1ULL) {
        return;
    }

    k_garner_pass2<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_out, out_len, d_carries_, d_gp_g_[0], d_gp_p_[0]);
    ck_c0(cudaGetLastError(), "k_garner_pass2");

    // Hierarchical (G, P) prefix scan over chunks (<= 4 levels handles > 4 billion chunks).
    std::array<uint64_t, 4> counts{};
    int levels = 0;
    uint64_t cur = num_chunks;
    while (levels < 4) {
        counts[levels] = cur;
        const uint64_t next = (cur + kBlockElems - 1ULL) / kBlockElems;
        if (next <= 1ULL || levels == 3) {
            k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
                d_gp_g_[levels], d_gp_p_[levels], cur, d_gp_cin_[levels], nullptr, nullptr);
            ck_c0(cudaGetLastError(), "k_gp_scan_blocks top");
            ++levels;
            break;
        }
        k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
            d_gp_g_[levels], d_gp_p_[levels], cur, d_gp_cin_[levels], d_gp_g_[levels + 1],
            d_gp_p_[levels + 1]);
        ck_c0(cudaGetLastError(), "k_gp_scan_blocks level");
        cur = next;
        ++levels;
    }
    for (int lvl = levels - 2; lvl >= 0; --lvl) {
        const uint64_t blks = (counts[lvl] + kBlockElems - 1ULL) / kBlockElems;
        k_gp_apply_parent_cin<<<static_cast<uint32_t>(blks), kBlockElems, 0, stream>>>(
            d_gp_p_[lvl], d_gp_cin_[lvl + 1], counts[lvl], d_gp_cin_[lvl]);
        ck_c0(cudaGetLastError(), "k_gp_apply_parent_cin");
    }

    k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_out, out_len, d_gp_cin_[0]);
    ck_c0(cudaGetLastError(), "k_apply_1bit_to_chunks garner");
}

namespace {

void run_gp_scan_inplace_gpu(uint8_t** d_g, uint8_t** d_p, uint8_t** d_cin, uint64_t num_chunks,
                             cudaStream_t stream) {
    std::array<uint64_t, 4> counts{};
    int levels = 0;
    uint64_t cur = num_chunks;
    while (levels < 4) {
        counts[levels] = cur;
        const uint64_t next = (cur + kBlockElems - 1ULL) / kBlockElems;
        if (next <= 1ULL || levels == 3) {
            k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
                d_g[levels], d_p[levels], cur, d_cin[levels], nullptr, nullptr);
            ck_c0(cudaGetLastError(), "k_gp_scan_blocks inplace top");
            ++levels;
            break;
        }
        k_gp_scan_blocks<<<static_cast<uint32_t>(next), kBlockElems, 0, stream>>>(
            d_g[levels], d_p[levels], cur, d_cin[levels], d_g[levels + 1], d_p[levels + 1]);
        ck_c0(cudaGetLastError(), "k_gp_scan_blocks inplace");
        cur = next;
        ++levels;
    }
    for (int lvl = levels - 2; lvl >= 0; --lvl) {
        const uint64_t blks = (counts[lvl] + kBlockElems - 1ULL) / kBlockElems;
        k_gp_apply_parent_cin<<<static_cast<uint32_t>(blks), kBlockElems, 0, stream>>>(
            d_p[lvl], d_cin[lvl + 1], counts[lvl], d_cin[lvl]);
        ck_c0(cudaGetLastError(), "k_gp_apply_parent_cin inplace");
    }
}

} // namespace

void FullVramC0Executor::square_or_mul_direct_gpu(const uint64_t* d_a, uint64_t la,
                                                  const uint64_t* d_b, uint64_t lb, bool is_square,
                                                  uint64_t* d_out, uint64_t& out_limbs,
                                                  bool inject_tail_fault, cudaStream_t stream) {
    const uint64_t eff_lb = is_square ? la : lb;
    if (la == 0ULL || eff_lb == 0ULL) {
        out_limbs = 0ULL;
        last_tail_zero_ok_ = true;
        return;
    }
    const uint64_t prod_bound = la + eff_lb;
    const uint64_t nfft = next_5smooth(std::max<uint64_t>(1024ULL, prod_bound + 2ULL));
    if (nfft > ntt_slot_elems_) {
        throw FullVramC0AbortError(4, "C(0-direct) product length exceeds configured VRAM slot");
    }
    ctx_.configure(nfft, stream);

    const uint64_t tail_start = std::min<uint64_t>(nfft, prod_bound);
    ck_c0(cudaMemsetAsync(d_tail_flag_, 0, sizeof(uint32_t), stream), "zero d_tail_flag direct");
    for (int j = 0; j < 3; ++j) {
        if (is_square) {
            ctx_.full_square(j, d_a, la, d_ntt_[j], stream);
        } else {
            uint64_t* scratch = nullptr;
            if (j == 0) {
                scratch = d_ntt_[1];
            } else if (j == 1) {
                scratch = d_ntt_[2];
            } else {
                ensure_mul_scratch(nfft);
                scratch = d_mul_scratch_;
            }
            ctx_.full_mul(j, d_a, la, d_b, eff_lb, d_ntt_[j], scratch, stream);
        }
        if (j == 0 && inject_tail_fault && tail_start < nfft) {
            k_inject_tail_fault_word<<<1, 1, 0, stream>>>(d_ntt_[j], tail_start);
            ck_c0(cudaGetLastError(), "k_inject_tail_fault_word");
        }
        if (tail_start < nfft) {
            launch_k_or_tail_nonzero(d_ntt_[j], tail_start, nfft, d_tail_flag_, stream);
        }
    }
    uint32_t tail_flag = 0U;
    ck_c0(cudaMemcpyAsync(&tail_flag, d_tail_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost, stream),
          "D2H tail_flag direct");
    ck_c0(cudaStreamSynchronize(stream), "sync tail_flag direct");
    last_tail_zero_ok_ = (tail_flag == 0U);
    if (!last_tail_zero_ok_) {
        throw FullVramC0AbortError(3, "verification failed: k_check_tail_zero in C(0-direct)");
    }

    const uint64_t rec_len =
        std::min<uint64_t>(ntt_slot_elems_, std::min<uint64_t>(nfft, prod_bound + 2ULL));
    garner_carry_2pass_gpu(d_ntt_[0], d_ntt_[1], d_ntt_[2], rec_len, d_out, stream);
    out_limbs = gpu_trim_len(d_out, rec_len, d_tail_flag_, stream);
}

void FullVramC0Executor::square_or_mul_kara_gpu(const uint64_t* d_a, uint64_t la,
                                                const uint64_t* d_b, uint64_t lb, bool is_square,
                                                uint64_t* d_out, uint64_t& out_limbs,
                                                bool inject_tail_fault, cudaStream_t stream) {
    const uint64_t eff_lb = is_square ? la : lb;
    if (la == 0ULL || eff_lb == 0ULL) {
        out_limbs = 0ULL;
        last_tail_zero_ok_ = true;
        return;
    }

    // Sub-block helper executing one half-size 3-prime NTT + GPU Garner purely inside VRAM.
    auto eval_small_mul_vram = [&](const uint64_t* da, uint64_t nla, const uint64_t* db,
                                   uint64_t nlb, bool sq, uint64_t* d_dst, bool inj_fault) -> uint64_t {
        if (nla == 0ULL || (!sq && nlb == 0ULL)) {
            return 0ULL;
        }
        const uint64_t eb = sq ? nla : nlb;
        const uint64_t pbound = nla + eb;
        const uint64_t nfft = next_5smooth(std::max<uint64_t>(1024ULL, pbound + 2ULL));
        if (nfft > ntt_slot_elems_) {
            throw FullVramC0AbortError(4, "C(0-kara) subproduct length exceeds half-NTT VRAM slot");
        }
        ctx_.configure(nfft, stream);
        const uint64_t tstart = std::min<uint64_t>(nfft, pbound);
        for (int j = 0; j < 3; ++j) {
            if (sq) {
                ctx_.full_square(j, da, nla, d_ntt_[j], stream);
            } else {
                // d_ntt_[4] acts as transient B spectrum slot so d_ntt_[0..2] keep r0,r1,r2 intact.
                ctx_.full_mul(j, da, nla, db, eb, d_ntt_[j], d_ntt_[4], stream);
            }
            if (j == 0 && inj_fault && tstart < nfft) {
                k_inject_tail_fault_word<<<1, 1, 0, stream>>>(d_ntt_[j], tstart);
                ck_c0(cudaGetLastError(), "k_inject_tail_fault_word kara");
            }
            if (tstart < nfft && !ctx_.check_tail_zero(d_ntt_[j], tstart, nfft, stream)) {
                last_tail_zero_ok_ = false;
                throw FullVramC0AbortError(3, "verification failed: k_check_tail_zero in C(0-kara)");
            }
        }
        const uint64_t rlen = std::min<uint64_t>(work_cap_limbs_, std::min<uint64_t>(nfft, pbound + 2ULL));
        garner_carry_2pass_gpu(d_ntt_[0], d_ntt_[1], d_ntt_[2], rlen, d_dst, stream);
        return gpu_trim_len(d_dst, rlen, d_tail_flag_, stream);
    };

    const uint64_t max_l = std::max(la, eff_lb);
    if (max_l <= 256ULL || (max_l * 2ULL + 8ULL) <= ntt_slot_elems_) {
        // Fits inside a single half-size NTT slot directly without splitting!
        out_limbs = eval_small_mul_vram(d_a, la, d_b, eff_lb, is_square, d_out, inject_tail_fault);
        last_tail_zero_ok_ = true;
        return;
    }

    const uint64_t split = (max_l + 1ULL) / 2ULL;
    const uint64_t la0 = std::min(la, split);
    const uint64_t la1 = (la > split) ? (la - split) : 0ULL;
    const uint64_t lb0 = std::min(eff_lb, split);
    const uint64_t lb1 = (eff_lb > split) ? (eff_lb - split) : 0ULL;

    // Helper lambdas reusing our GPU (G, P) prefix scan on arbitrary device slices.
    auto gpu_add = [&](const uint64_t* x, uint64_t nx, const uint64_t* y, uint64_t ny,
                       uint64_t y_off, uint64_t* dst, uint64_t cap) -> uint64_t {
        const uint64_t n = std::min<uint64_t>(cap, std::max<uint64_t>(nx, ny + y_off) + 1ULL);
        if (n == 0ULL) {
            return 0ULL;
        }
        const uint64_t chunks = (n + kBlockElems - 1ULL) / kBlockElems;
        ensure_gp_capacity(chunks);
        k_add_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream>>>(
            x, nx, y, ny, y_off, n, dst, d_gp_g_[0], d_gp_p_[0]);
        ck_c0(cudaGetLastError(), "k_add_limbs_pass1 kara");
        if (chunks > 1ULL) {
            run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, stream);
            k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream>>>(
                dst, n, d_gp_cin_[0]);
            ck_c0(cudaGetLastError(), "k_apply_1bit add kara");
        }
        return gpu_trim_len(dst, n, d_tail_flag_, stream);
    };

    auto gpu_sub = [&](const uint64_t* x, uint64_t nx, const uint64_t* y, uint64_t ny,
                       uint64_t* dst, uint64_t cap) -> uint64_t {
        const uint64_t n = std::min(cap, std::max(nx, ny));
        if (n == 0ULL) {
            return 0ULL;
        }
        const uint64_t chunks = (n + kBlockElems - 1ULL) / kBlockElems;
        ensure_gp_capacity(chunks);
        k_sub_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream>>>(
            x, nx, y, ny, n, dst, d_gp_g_[0], d_gp_p_[0]);
        ck_c0(cudaGetLastError(), "k_sub_limbs_pass1 kara");
        if (chunks > 1ULL) {
            run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, stream);
            k_apply_1bit_to_chunks<true><<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream>>>(
                dst, n, d_gp_cin_[0]);
            ck_c0(cudaGetLastError(), "k_apply_1bit sub kara");
        }
        return gpu_trim_len(dst, n, d_tail_flag_, stream);
    };

    // Use d_ntt_[3] for P0 and d_work_[5] as mid/sum scratch (never collides with caller d_a/d_c/d_sa/d_sc/d_tmp!).
    // Note: if d_work_[5] is already held as d_out, assemble directly via d_ntt_[3] / d_ntt_[4].
    uint64_t* d_p0 = d_ntt_[3];
    uint64_t* d_p2_buf = d_ntt_[4]; // note: for is_square, eval_small_mul_vram doesn't touch d_ntt_[4]!
    // Wait: for !is_square, eval_small_mul_vram touches d_ntt_[4], so keep P0 in d_ntt_[3] (up to ntt_slot_elems_),
    // write P1 into d_out at offset 0 temporarily or copy P1 into d_out[2*split..], and use P2 directly in d_out[0..]!
    const uint64_t np0 = eval_small_mul_vram(d_a, la0, d_b, lb0, is_square, d_p0, inject_tail_fault);
    // Compute P1 into d_out (at offset 0 temporarily; product length <= 2*split).
    const uint64_t* da1 = (la1 > 0ULL) ? (d_a + split) : d_a;
    const uint64_t* db1 = (!is_square && lb1 > 0ULL) ? (d_b + split) : d_b;
    const uint64_t np1 =
        (la1 == 0ULL || (!is_square && lb1 == 0ULL))
            ? 0ULL
            : eval_small_mul_vram(da1, la1, db1, lb1, is_square, d_out, false);

    // Build S_a = A0 + A1 in d_p2_buf (temporary before squaring), S_b = B0 + B1 in d_work_[5] (if !is_square).
    // Wait: what if d_out == d_work_[5]? For FullVramC0Executor, caller never aliases d_work_[5] with d_out!
    // Still, guard by allocating/using a safe staging check: d_out is caller-supplied (d_sa, d_sc, d_tmp, d_dag_aux).
    // Even cleaner: copy P1 from d_out[0..np1) into d_out[2*split..), then zero d_out[0..2*split), copy P0 into d_out[0..np0)!
    // Wait: P1 could overlap if np1 > 2*split? Impossible: la1 <= max_l - split <= split, so np1 <= 2*split ALWAYS!
    if (np1 > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_out + 2ULL * split, d_out, static_cast<size_t>(np1 * sizeof(uint64_t)),
                              cudaMemcpyDeviceToDevice, stream),
              "copy P1 high");
    }
    const uint64_t p1_top = 2ULL * split + np1;
    if (p1_top < work_cap_limbs_) {
        ck_c0(cudaMemsetAsync(d_out + p1_top, 0,
                              static_cast<size_t>((work_cap_limbs_ - p1_top) * sizeof(uint64_t)), stream),
              "zero d_out tail");
    }
    ck_c0(cudaMemsetAsync(d_out, 0, static_cast<size_t>(2ULL * split * sizeof(uint64_t)), stream),
          "zero d_out low");
    if (np0 > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_out, d_p0, static_cast<size_t>(np0 * sizeof(uint64_t)),
                              cudaMemcpyDeviceToDevice, stream),
              "copy P0 low");
    }
    const uint64_t total_base_len = std::max(np0, p1_top);

    // Now d_p0 is still in d_ntt_[3], P1 is safely at d_out[2*split..].
    // Store S_a in d_ntt_[0..split+1) and copy to d_work_[5] (Wait: can't touch d_out; if d_work_[5] aliases d_out we avoid d_work_[5]!).
    // Wait: where can P2 live while S_a/S_b are fed to eval_small_mul_vram?
    // Inside d_p2_buf = d_ntt_[4] ONLY if eval_small_mul_vram outputs to a buffer NOT overwritten by mul!
    // Look: inside eval_small_mul_vram, for prime j=2, d_ntt_[0..2] store r0,r1,r2; d_ntt_[3] has P0; d_work_[5] is free UNLESS d_out == d_work_[5].
    // So just allocate/keep d_sa, d_sc, d_tmp as d_work_[0..4] and keep d_work_[5] EXCLUSIVE for internal Kara scratch!
    uint64_t* d_kara_scratch = d_work_[5];
    const uint64_t nsa = gpu_add(d_a, la0, da1, la1, 0ULL, d_kara_scratch, work_cap_limbs_);
    uint64_t np2 = 0ULL;
    if (is_square) {
        np2 = eval_small_mul_vram(d_kara_scratch, nsa, nullptr, 0ULL, true, d_p2_buf, false);
    } else {
        // Store S_b in d_ntt_[0] BEFORE NTT overwrites d_ntt_[0]? No, NTT(j=0) reads d_b BEFORE overwriting d_ntt_[0]?
        // No! Wait: in full_mul(j=0), d_ntt_[4] reads d_b while d_ntt_[0] reads d_a! So if S_a is in d_kara_scratch
        // and S_b is in d_ntt_[4] (temporary for prime 0?), wait: prime 0 full_mul OVERWRITES d_ntt_[4] for B's spectrum!!
        // Solution: store S_a at d_kara_scratch[0..split+2) and S_b at d_kara_scratch[split+4 .. 2*split+6)!
        // Their sizes <= split+2 each -> total <= 2*split+6 <= max_op_limbs_ + 6 <= work_cap_limbs_! ZERO aliasing!
        uint64_t* d_sb = d_kara_scratch + (split + 4ULL);
        const uint64_t nsb = gpu_add(d_b, lb0, db1, lb1, 0ULL, d_sb, work_cap_limbs_ - (split + 4ULL));
        np2 = eval_small_mul_vram(d_kara_scratch, nsa, d_sb, nsb, false, d_kara_scratch, false);
        // Copy np2 result to d_p2_buf? Actually keep P2 right in d_kara_scratch!
        d_p2_buf = d_kara_scratch;
    }

    // Now subtract P0 (in d_p0 = d_ntt_[3]) and P1 (in d_out + 2*split) from P2 (in d_p2_buf):
    // Use d_ntt_[0] as temp for mid = (P2 - P0) - P1!
    uint64_t* d_mid = d_ntt_[0];
    uint64_t* d_mid2 = d_ntt_[1];
    const uint64_t nmid1 = gpu_sub(d_p2_buf, np2, d_p0, np0, d_mid, ntt_slot_elems_);
    const uint64_t nmid = gpu_sub(d_mid, nmid1, d_out + 2ULL * split, np1, d_mid2, ntt_slot_elems_);

    // Add (d_mid2 << split*64) into d_out in-place:
    const uint64_t final_bound = std::min<uint64_t>(work_cap_limbs_, std::max(total_base_len, split + nmid) + 2ULL);
    out_limbs = gpu_add(d_out, total_base_len, d_mid2, nmid, split, d_out, final_bound);
    last_tail_zero_ok_ = true;
}

void FullVramC0Executor::square_or_mul_staged_gpu(const uint64_t* d_a, uint64_t la,
                                                  const uint64_t* d_b, uint64_t lb, bool is_square,
                                                  uint64_t* d_out, uint64_t& out_limbs,
                                                  bool inject_tail_fault, cudaStream_t stream) {
    const uint64_t eff_lb = is_square ? la : lb;
    if (la == 0ULL || eff_lb == 0ULL) {
        out_limbs = 0ULL;
        last_tail_zero_ok_ = true;
        return;
    }
    const uint64_t prod_bound = la + eff_lb;
    const uint64_t nfft = next_5smooth(std::max<uint64_t>(1024ULL, prod_bound + 2ULL));
    if (nfft > ntt_slot_elems_) {
        throw FullVramC0AbortError(4, "staged tier product length exceeds NTT slot capacity");
    }
    ctx_.configure(nfft, stream);

    const uint64_t rec_len = std::min<uint64_t>(pin_cap_limbs_, std::min<uint64_t>(nfft, prod_bound + 2ULL));
    const uint64_t tail_start = std::min<uint64_t>(nfft, prod_bound);
    const size_t copy_bytes = static_cast<size_t>(rec_len * sizeof(uint64_t));

    // For mul (!is_square), stage B once on host or use 2nd slot if Ci2Buf;
    // keep d_a / d_b resident on GPU so zero repeated H2D of operands occurs!
    cudaEvent_t ev_comp{};
    ck_c0(cudaEventCreateWithFlags(&ev_comp, cudaEventDisableTiming), "create ev_comp");

    uint64_t* d_b_tmp = nullptr;
    if (!is_square) {
        // Temporary B spectrum slot when Ci2Buf uses slot 1 or allocate transient scratch if CiPlus.
        d_b_tmp = (tier_ == VRAMTier::Ci2Buf) ? d_ntt_[1] : nullptr;
        if (d_b_tmp == nullptr) {
            ck_c0(cudaMalloc(&d_b_tmp, static_cast<size_t>(nfft * sizeof(uint64_t))),
                  "cudaMalloc d_b_tmp staged");
        }
    }

    for (int j = 0; j < 3; ++j) {
        const size_t slot = (tier_ == VRAMTier::Ci2Buf && is_square) ? static_cast<size_t>(j & 1) : 0ULL;
        if (tier_ == VRAMTier::Ci2Buf && is_square && j >= 2) {
            // Ensure slot 0 D2H completed before overwriting d_ntt_[0].
            ck_c0(cudaStreamSynchronize(stream_dma_), "sync stream_dma");
        }
        if (is_square) {
            ctx_.full_square(j, d_a, la, d_ntt_[slot], stream);
        } else {
            ctx_.full_mul(j, d_a, la, d_b, eff_lb, d_ntt_[slot], d_b_tmp, stream);
        }
        if (j == 0 && inject_tail_fault && tail_start < nfft) {
            k_inject_tail_fault_word<<<1, 1, 0, stream>>>(d_ntt_[slot], tail_start);
            ck_c0(cudaGetLastError(), "k_inject_tail_fault_word staged");
        }
        if (tail_start < nfft && !ctx_.check_tail_zero(d_ntt_[slot], tail_start, nfft, stream)) {
            if (!is_square && tier_ == VRAMTier::CiPlus && d_b_tmp != nullptr) {
                cudaFree(d_b_tmp);
            }
            cudaEventDestroy(ev_comp);
            last_tail_zero_ok_ = false;
            throw FullVramC0AbortError(3, "verification failed: k_check_tail_zero in staged tier");
        }

        ck_c0(cudaEventRecord(ev_comp, stream), "record ev_comp");
        ck_c0(cudaStreamWaitEvent(stream_dma_, ev_comp, 0U), "wait ev_comp");
        ck_c0(cudaMemcpyAsync(h_pin_r_[j], d_ntt_[slot], copy_bytes, cudaMemcpyDeviceToHost,
                              stream_dma_),
              "D2H residue staged");
        if (tier_ == VRAMTier::CiPlus || !is_square) {
            ck_c0(cudaStreamSynchronize(stream_dma_), "sync D2H staged");
        }
    }
    ck_c0(cudaStreamSynchronize(stream_dma_), "drain D2H staged");
    cudaEventDestroy(ev_comp);
    if (!is_square && tier_ == VRAMTier::CiPlus && d_b_tmp != nullptr) {
        cudaFree(d_b_tmp);
    }

    last_tail_zero_ok_ = true;
    std::vector<uint64_t> h_out(static_cast<size_t>(rec_len), 0ULL);
    uint64_t trimmed = 0ULL;
    garner_reconstruct_host_64(h_pin_r_[0], h_pin_r_[1], h_pin_r_[2], rec_len, h_out.data(),
                               trimmed);
    out_limbs = trimmed;
    if (d_out != nullptr && trimmed > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_out, h_out.data(), static_cast<size_t>(trimmed * sizeof(uint64_t)),
                              cudaMemcpyHostToDevice, stream),
              "H2D reconstructed staged");
        ck_c0(cudaStreamSynchronize(stream), "sync H2D staged");
    }
}

void FullVramC0Executor::square_device(const uint64_t* d_in, uint64_t l_in, uint64_t* d_out,
                                       uint64_t& out_limbs, bool inject_tail_fault,
                                       cudaStream_t stream) {
    if (!initialized_) {
        throw FullVramC0AbortError(4, "FullVramC0Executor::square_device called before init");
    }
    cudaStream_t s = (stream != nullptr) ? stream : stream_comp_;
    if (tier_ == VRAMTier::C0Direct) {
        square_or_mul_direct_gpu(d_in, l_in, nullptr, 0ULL, true, d_out, out_limbs,
                                 inject_tail_fault, s);
    } else if (tier_ == VRAMTier::C0Kara) {
        square_or_mul_kara_gpu(d_in, l_in, nullptr, 0ULL, true, d_out, out_limbs,
                               inject_tail_fault, s);
    } else {
        square_or_mul_staged_gpu(d_in, l_in, nullptr, 0ULL, true, d_out, out_limbs,
                                 inject_tail_fault, s);
    }
}

void FullVramC0Executor::mul_device(const uint64_t* d_a, uint64_t la, const uint64_t* d_b,
                                    uint64_t lb, uint64_t* d_out, uint64_t& out_limbs,
                                    bool inject_tail_fault, cudaStream_t stream) {
    if (!initialized_) {
        throw FullVramC0AbortError(4, "FullVramC0Executor::mul_device called before init");
    }
    cudaStream_t s = (stream != nullptr) ? stream : stream_comp_;
    if (tier_ == VRAMTier::C0Direct) {
        square_or_mul_direct_gpu(d_a, la, d_b, lb, false, d_out, out_limbs, inject_tail_fault, s);
    } else if (tier_ == VRAMTier::C0Kara) {
        square_or_mul_kara_gpu(d_a, la, d_b, lb, false, d_out, out_limbs, inject_tail_fault, s);
    } else {
        square_or_mul_staged_gpu(d_a, la, d_b, lb, false, d_out, out_limbs, inject_tail_fault, s);
    }
}

void FullVramC0Executor::square_host(const uint64_t* a, size_t la, std::vector<uint64_t>& out,
                                     bool inject_tail_fault) {
    out.clear();
    if (la == 0ULL) {
        last_tail_zero_ok_ = true;
        return;
    }
    const uint64_t req_op = static_cast<uint64_t>(la);
    if (!initialized_ || req_op > max_op_limbs_) {
        init_for_limbs(tier_, req_op);
    }
    uint64_t* d_in = (tier_ == VRAMTier::C0Direct) ? d_state_ : d_work_[0];
    uint64_t* d_dst = (tier_ == VRAMTier::C0Direct) ? d_ntt_[0] : d_work_[2];
    ck_c0(cudaMemcpyAsync(d_in, a, la * sizeof(uint64_t), cudaMemcpyHostToDevice, stream_comp_),
          "H2D square_host");
    uint64_t out_l = 0ULL;
    square_device(d_in, req_op, d_dst, out_l, inject_tail_fault, stream_comp_);
    out.resize(static_cast<size_t>(out_l));
    if (out_l > 0ULL) {
        ck_c0(cudaMemcpyAsync(out.data(), d_dst, static_cast<size_t>(out_l * sizeof(uint64_t)),
                              cudaMemcpyDeviceToHost, stream_comp_),
              "D2H square_host");
    }
    ck_c0(cudaStreamSynchronize(stream_comp_), "sync square_host");
}

void FullVramC0Executor::mul_host(const uint64_t* a, size_t la, const uint64_t* b, size_t lb,
                                  std::vector<uint64_t>& out, bool inject_tail_fault) {
    out.clear();
    if (la == 0ULL || lb == 0ULL) {
        last_tail_zero_ok_ = true;
        return;
    }
    const uint64_t req_op = std::max<uint64_t>(static_cast<uint64_t>(la), static_cast<uint64_t>(lb));
    if (!initialized_ || req_op > max_op_limbs_) {
        init_for_limbs(tier_, req_op);
    }
    uint64_t* d_a = (tier_ == VRAMTier::C0Direct) ? d_state_ : d_work_[0];
    uint64_t* d_b = (tier_ == VRAMTier::C0Direct) ? (d_state_ + state_half_stride_) : d_work_[1];
    uint64_t* d_dst = (tier_ == VRAMTier::C0Direct) ? d_ntt_[0] : d_work_[2];
    ck_c0(cudaMemcpyAsync(d_a, a, la * sizeof(uint64_t), cudaMemcpyHostToDevice, stream_comp_),
          "H2D mul_host a");
    ck_c0(cudaMemcpyAsync(d_b, b, lb * sizeof(uint64_t), cudaMemcpyHostToDevice, stream_comp_),
          "H2D mul_host b");
    uint64_t out_l = 0ULL;
    mul_device(d_a, static_cast<uint64_t>(la), d_b, static_cast<uint64_t>(lb), d_dst, out_l,
               inject_tail_fault, stream_comp_);
    out.resize(static_cast<size_t>(out_l));
    if (out_l > 0ULL) {
        ck_c0(cudaMemcpyAsync(out.data(), d_dst, static_cast<size_t>(out_l * sizeof(uint64_t)),
                              cudaMemcpyDeviceToHost, stream_comp_),
              "D2H mul_host");
    }
    ck_c0(cudaStreamSynchronize(stream_comp_), "sync mul_host");
}

void FullVramC0Executor::export_device_limbs_d2h(const uint64_t* d_src, uint64_t n_limbs,
                                                 uint64_t* h_dst) {
    if (n_limbs == 0ULL || d_src == nullptr || h_dst == nullptr) {
        return;
    }
    ensure_stream_pin_buffers();
    ck_c0(cudaStreamSynchronize(stream_comp_), "sync comp before export_d2h");

    const uint64_t chunk_words = stream_pin_words_;
    const uint64_t num_chunks = (n_limbs + chunk_words - 1ULL) / chunk_words;
    for (uint64_t c = 0ULL; c < num_chunks; ++c) {
        const uint64_t off = c * chunk_words;
        const uint64_t len = std::min(chunk_words, n_limbs - off);
        const int cur = static_cast<int>(c & 1ULL);
        if (c == 0ULL) {
            ck_c0(cudaMemcpyAsync(h_stream_pin_[cur], d_src + off,
                                  static_cast<size_t>(len * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_dma_),
                  "D2H export chunk 0");
            ck_c0(cudaEventRecord(ev_stream_pin_[cur], stream_dma_), "record export ev 0");
        }
        if (c + 1ULL < num_chunks) {
            const uint64_t next_off = (c + 1ULL) * chunk_words;
            const uint64_t next_len = std::min(chunk_words, n_limbs - next_off);
            const int nxt = cur ^ 1;
            ck_c0(cudaMemcpyAsync(h_stream_pin_[nxt], d_src + next_off,
                                  static_cast<size_t>(next_len * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_dma_),
                  "D2H export chunk next");
            ck_c0(cudaEventRecord(ev_stream_pin_[nxt], stream_dma_), "record export ev next");
        }
        ck_c0(cudaEventSynchronize(ev_stream_pin_[cur]), "sync export ev cur");
        std::memcpy(h_dst + off, h_stream_pin_[cur], static_cast<size_t>(len * sizeof(uint64_t)));
    }
}

std::string FullVramC0Executor::stream_sha256_and_fibc_from_device(
    uint64_t n, const uint64_t* d_fn, uint64_t n_fn, uint64_t bitlen,
    const std::string& bin_output_path) {
    uint8_t hdr[fib::common::kFibcHeaderSize];
    fib::common::encode_fibc_header(hdr, n, bitlen);

    fib::common::Sha256 hasher;
    hasher.update(hdr, sizeof(hdr));

    fib::common::DirectFileWriter writer;
    int out_slot = -1;
    const bool write_bin = !bin_output_path.empty();
    if (write_bin) {
        out_slot = fib::common::register_ephemeral_cleanup_path(bin_output_path);
        if (!writer.open(bin_output_path, /*excl=*/false, /*allow_direct=*/true)) {
            fib::common::unregister_ephemeral_cleanup_path(out_slot);
            throw FullVramC0AbortError(4, "failed to open output file " + bin_output_path);
        }
        if (!writer.write_all(hdr, sizeof(hdr))) {
            writer.close_abort();
            fib::common::unregister_ephemeral_cleanup_path(out_slot);
            throw FullVramC0AbortError(4, "failed to write FIBC header");
        }
    }

    if (n_fn > 0ULL && d_fn != nullptr) {
        ensure_stream_pin_buffers();
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync comp before stream_sha256");

        const uint64_t chunk_words = stream_pin_words_;
        const uint64_t num_chunks = (n_fn + chunk_words - 1ULL) / chunk_words;
        for (uint64_t c = 0ULL; c < num_chunks; ++c) {
            const uint64_t off = c * chunk_words;
            const uint64_t len = std::min(chunk_words, n_fn - off);
            const int cur = static_cast<int>(c & 1ULL);
            if (c == 0ULL) {
                ck_c0(cudaMemcpyAsync(h_stream_pin_[cur], d_fn + off,
                                      static_cast<size_t>(len * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToHost, stream_dma_),
                      "D2H stream sha chunk 0");
                ck_c0(cudaEventRecord(ev_stream_pin_[cur], stream_dma_), "record sha ev 0");
            }
            if (c + 1ULL < num_chunks) {
                const uint64_t next_off = (c + 1ULL) * chunk_words;
                const uint64_t next_len = std::min(chunk_words, n_fn - next_off);
                const int nxt = cur ^ 1;
                ck_c0(cudaMemcpyAsync(h_stream_pin_[nxt], d_fn + next_off,
                                      static_cast<size_t>(next_len * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToHost, stream_dma_),
                      "D2H stream sha chunk next");
                ck_c0(cudaEventRecord(ev_stream_pin_[nxt], stream_dma_), "record sha ev next");
            }
            ck_c0(cudaEventSynchronize(ev_stream_pin_[cur]), "sync sha ev cur");
            const size_t nbytes = static_cast<size_t>(len * sizeof(uint64_t));
            hasher.update(h_stream_pin_[cur], nbytes);
            if (write_bin && !writer.write_all(h_stream_pin_[cur], nbytes)) {
                writer.close_abort();
                fib::common::unregister_ephemeral_cleanup_path(out_slot);
                throw FullVramC0AbortError(4, "failed to write FIBC streamed chunk");
            }
        }
    }

    if (write_bin) {
        if (!writer.finish_and_close()) {
            writer.close_abort();
            fib::common::unregister_ephemeral_cleanup_path(out_slot);
            throw FullVramC0AbortError(4, "failed to finalize FIBC output");
        }
        fib::common::unregister_ephemeral_cleanup_path(out_slot);
    }

    const auto digest = hasher.final();
    const auto hex = fib::common::Sha256::to_hex(digest);
    return std::string(hex.data(), 64ULL);
}

void FullVramC0Executor::reduce_pair_mersenne61_gpu(const uint64_t* d_a, uint64_t na,
                                                    const uint64_t* d_b, uint64_t nb,
                                                    uint64_t& out_ra, uint64_t& out_rb,
                                                    cudaStream_t stream) {
    out_ra = 0ULL;
    out_rb = 0ULL;
    const uint64_t max_n = std::max(na, nb);
    if (max_n == 0ULL) {
        return;
    }
    cudaStream_t st = (stream != nullptr) ? stream : stream_comp_;
    const uint64_t num_chunks = (max_n + kRedChunkElems - 1ULL) / kRedChunkElems;
    ensure_reduce_partials(2ULL * num_chunks);

    const uint32_t gx = static_cast<uint32_t>(std::min<uint64_t>(num_chunks, 65535ULL));
    const dim3 grid(gx, 2U, 1U);
    k_reduce_mersenne61_pair<<<grid, kBlockElems, 0, st>>>(d_a, na, d_b, nb, num_chunks,
                                                           d_reduce_partials_);
    ck_c0(cudaGetLastError(), "k_reduce_mersenne61_pair");

    std::vector<uint64_t> h_partials(static_cast<size_t>(2ULL * num_chunks), 0ULL);
    ck_c0(cudaMemcpyAsync(h_partials.data(), d_reduce_partials_,
                          h_partials.size() * sizeof(uint64_t), cudaMemcpyDeviceToHost, st),
          "D2H m61 partials");
    ck_c0(cudaStreamSynchronize(st), "sync m61 partials");

    uint64_t acc_a = 0ULL;
    uint64_t acc_b = 0ULL;
    for (uint64_t c = num_chunks; c > 0ULL; --c) {
        const uint64_t blk = c - 1ULL;
        acc_a = host_m61_rot_add(acc_a, kM61ChunkShift, h_partials[static_cast<size_t>(blk)]);
        acc_b = host_m61_rot_add(acc_b, kM61ChunkShift,
                                 h_partials[static_cast<size_t>(num_chunks + blk)]);
    }
    out_ra = acc_a;
    out_rb = acc_b;
}

void FullVramC0Executor::reduce_pair_challenge8_gpu(const uint64_t* d_a, uint64_t na,
                                                    const uint64_t* d_b, uint64_t nb,
                                                    const std::array<uint64_t, 8>& mods,
                                                    std::array<uint64_t, 8>& out_a,
                                                    std::array<uint64_t, 8>& out_b,
                                                    cudaStream_t stream) {
    out_a.fill(0ULL);
    out_b.fill(0ULL);
    const uint64_t max_n = std::max(na, nb);
    if (max_n == 0ULL) {
        return;
    }
    for (int p = 0; p < 8; ++p) {
        if (mods[p] < 3ULL || (mods[p] & 1ULL) == 0ULL) {
            throw FullVramC0AbortError(2, "reduce_pair_challenge8_gpu requires odd primes >= 3");
        }
    }
    cudaStream_t st = (stream != nullptr) ? stream : stream_comp_;

    if (d_mont_meta_ == nullptr) {
        ck_c0(cudaMalloc(&d_mont_meta_, static_cast<size_t>(8ULL * 260ULL * sizeof(uint64_t))),
              "cudaMalloc d_mont_meta");
    }
    std::vector<uint64_t> h_meta(8ULL * 260ULL, 0ULL);
    std::array<uint64_t, 8> chunk_mul{};
    for (size_t p = 0ULL; p < 8ULL; ++p) {
        const uint64_t m = mods[p];
        const uint64_t ninv = host_mont_neg_inv64(m);
        const uint64_t r1 =
            static_cast<uint64_t>((static_cast<unsigned __int128>(1U) << 64U) % m);
        const uint64_t r2 = host_mulmod_u64(r1, r1, m);
        uint64_t* dst = h_meta.data() + p * 260ULL;
        dst[0] = m;
        dst[1] = ninv;
        dst[4] = r2;
        for (size_t t = 1ULL; t < 256ULL; ++t) {
            dst[4ULL + t] = host_mulmod_u64(dst[3ULL + t], r1, m);
        }
        // dst[4 + 255] = R^257 mod m = b256_m; dst[4 + 254] = R^256 mod m.
        dst[2] = dst[4ULL + 255ULL];
        dst[3] = 0ULL;
        chunk_mul[p] = host_powmod_u64(dst[4ULL + 254ULL], 256ULL, m);
    }
    ck_c0(cudaMemcpyAsync(d_mont_meta_, h_meta.data(), h_meta.size() * sizeof(uint64_t),
                          cudaMemcpyHostToDevice, st),
          "H2D d_mont_meta");

    const uint64_t num_chunks = (max_n + kRedChunkElems - 1ULL) / kRedChunkElems;
    ensure_reduce_partials(16ULL * num_chunks);

    const uint32_t gy = static_cast<uint32_t>(std::min<uint64_t>(num_chunks, 65535ULL));
    const dim3 grid(8U, gy, 2U);
    k_reduce_challenge8_mont_pair<<<grid, kBlockElems, 0, st>>>(d_a, na, d_b, nb, d_mont_meta_,
                                                                num_chunks, d_reduce_partials_);
    ck_c0(cudaGetLastError(), "k_reduce_challenge8_mont_pair");

    std::vector<uint64_t> h_partials(static_cast<size_t>(16ULL * num_chunks), 0ULL);
    ck_c0(cudaMemcpyAsync(h_partials.data(), d_reduce_partials_,
                          h_partials.size() * sizeof(uint64_t), cudaMemcpyDeviceToHost, st),
          "D2H challenge8 partials");
    ck_c0(cudaStreamSynchronize(st), "sync challenge8 partials");

    for (size_t p = 0ULL; p < 8ULL; ++p) {
        const uint64_t m = mods[p];
        const uint64_t cm = chunk_mul[p];
        const uint64_t* pa = h_partials.data() + p * static_cast<size_t>(num_chunks);
        const uint64_t* pb = h_partials.data() + (8ULL + p) * static_cast<size_t>(num_chunks);
        uint64_t acc_a = 0ULL;
        uint64_t acc_b = 0ULL;
        for (uint64_t c = num_chunks; c > 0ULL; --c) {
            const uint64_t blk = c - 1ULL;
            acc_a = static_cast<uint64_t>((static_cast<unsigned __int128>(acc_a) * cm +
                                           pa[static_cast<size_t>(blk)]) %
                                          m);
            acc_b = static_cast<uint64_t>((static_cast<unsigned __int128>(acc_b) * cm +
                                           pb[static_cast<size_t>(blk)]) %
                                          m);
        }
        out_a[p] = acc_a;
        out_b[p] = acc_b;
    }
}

C0PrefixPairView FullVramC0Executor::run_doubling_prefix_device(uint64_t target_n,
                                                                uint64_t stop_milestone) {
    C0PrefixPairView view{};
    if (stop_milestone == 0ULL || stop_milestone > target_n) {
        throw FullVramC0AbortError(4, "invalid stop_milestone for run_doubling_prefix_device");
    }
    const uint64_t req_op =
        std::max<uint64_t>(64ULL, limbs_for_fib(stop_milestone / 2ULL + (stop_milestone & 1ULL)) + 16ULL);
    if (!initialized_ || req_op > max_op_limbs_) {
        init_for_limbs(tier_, req_op);
    }

    const fib::common::PrefixSplit ps = fib::common::advance_uint64_prefix_split(target_n);
    const fib::common::U64FibPair init_pair = fib::common::fib_pair_u64_strict(ps.prefix);

    constexpr size_t kGpuCutoffLimbs = 64ULL;
    std::vector<uint64_t> ha{init_pair.fk};
    std::vector<uint64_t> hc{init_pair.fk1};
    uint64_t na = (init_pair.fk == 0ULL) ? 0ULL : 1ULL;
    uint64_t nc = (init_pair.fk1 == 0ULL) ? 0ULL : 1ULL;
    uint64_t k_cur = ps.prefix;
    uint32_t s = ps.remaining_bits;

    fib::common::BumpArena small_arena(
        fib::common::recommended_arena_words(kGpuCutoffLimbs + 128ULL));
    bool gpu_loaded = false;
    const bool compact = (tier_ == VRAMTier::C0Direct);

    uint64_t* const B0 = d_ntt_[0];
    uint64_t* const B1 = d_ntt_[1];
    uint64_t* const B2 = d_ntt_[2];
    uint64_t* const S = d_state_;
    const uint64_t half = state_half_stride_;

    ck_c0(cudaMemsetAsync(d_tail_flag_, 0, sizeof(uint32_t), stream_comp_), "zero tail prefix");

    while (s > 0U && k_cur < stop_milestone) {
        const uint32_t bit_idx = s - 1U;
        const bool bit = ((target_n >> bit_idx) & 1ULL) != 0ULL;
        const bool k_is_odd = (k_cur & 1ULL) != 0ULL;
        const uint64_t k_next = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
        const bool is_last = (k_next == stop_milestone) || (s == 1U);

        if (!gpu_loaded && std::max(na, nc) < kGpuCutoffLimbs && !is_last) {
            const size_t sq_cap =
                2ULL * std::max<size_t>(static_cast<size_t>(std::max(na, nc)), 4ULL) + 8ULL;
            std::vector<uint64_t> a2(sq_cap, 0ULL), c2(sq_cap, 0ULL);
            const size_t na2 = fib::common::sqr_dispatch(ha.data(), static_cast<size_t>(na),
                                                         a2.data(), small_arena, 1ULL);
            const size_t nc2 = fib::common::sqr_dispatch(hc.data(), static_cast<size_t>(nc),
                                                         c2.data(), small_arena, 1ULL);
            const size_t cap_c = std::max(na2, nc2) + 4ULL;
            std::vector<uint64_t> next_a(cap_c, 0ULL), next_c(cap_c, 0ULL);
            size_t nna = 0ULL, nnc = 0ULL;
            fib::common::takahashi_combine_onepass(a2.data(), na2, c2.data(), nc2, bit, k_is_odd,
                                                   next_a.data(), nna, next_c.data(), nnc);
            ha.assign(next_a.begin(), next_a.begin() + static_cast<ptrdiff_t>(nna));
            hc.assign(next_c.begin(), next_c.begin() + static_cast<ptrdiff_t>(nnc));
            na = static_cast<uint64_t>(nna);
            nc = static_cast<uint64_t>(nnc);
            k_cur = k_next;
            --s;
            continue;
        }

        if (!gpu_loaded) {
            uint64_t* dst_a = compact ? S : d_work_[0];
            uint64_t* dst_c = compact ? (S + half) : d_work_[1];
            if (na > 0ULL) {
                ck_c0(cudaMemcpyAsync(dst_a, ha.data(), static_cast<size_t>(na * sizeof(uint64_t)),
                                      cudaMemcpyHostToDevice, stream_comp_),
                      "H2D prefix a");
            }
            if (nc > 0ULL) {
                ck_c0(cudaMemcpyAsync(dst_c, hc.data(), static_cast<size_t>(nc * sizeof(uint64_t)),
                                      cudaMemcpyHostToDevice, stream_comp_),
                      "H2D prefix c");
            }
            gpu_loaded = true;
        }

        if (compact) {
            const uint64_t prod_a = 2ULL * na;
            const uint64_t nfft_a = next_5smooth(std::max<uint64_t>(1024ULL, prod_a + 2ULL));
            if (nfft_a > ntt_slot_elems_) {
                throw FullVramC0AbortError(4, "C(0-compact) prefix a^2 exceeds VRAM slot");
            }
            ctx_.configure(nfft_a, stream_comp_);
            ctx_.full_square(0, S, na, B0, stream_comp_);
            ctx_.full_square(1, S, na, B1, stream_comp_);
            ctx_.full_square(2, S, na, B2, stream_comp_);
            if (prod_a < nfft_a) {
                launch_k_or_tail_nonzero(B0, prod_a, nfft_a, d_tail_flag_, stream_comp_);
                launch_k_or_tail_nonzero(B1, prod_a, nfft_a, d_tail_flag_, stream_comp_);
                launch_k_or_tail_nonzero(B2, prod_a, nfft_a, d_tail_flag_, stream_comp_);
            }
            const uint64_t rec_a =
                std::min<uint64_t>(ntt_slot_elems_, std::min<uint64_t>(nfft_a, prod_a + 2ULL));
            garner_carry_2pass_gpu(B0, B1, B2, rec_a, B0, stream_comp_);

            const uint64_t prod_c = 2ULL * nc;
            const uint64_t nfft_c = next_5smooth(std::max<uint64_t>(1024ULL, prod_c + 2ULL));
            if (nfft_c > ntt_slot_elems_) {
                throw FullVramC0AbortError(4, "C(0-compact) prefix c^2 exceeds VRAM slot");
            }
            ctx_.configure(nfft_c, stream_comp_);
            ctx_.full_square(0, S + half, nc, B1, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B1, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            ck_c0(cudaMemcpyAsync(B2, S + half, static_cast<size_t>(nc * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToDevice, stream_comp_),
                  "D2D c -> B2 prefix");
            ck_c0(cudaMemcpyAsync(S, B0, static_cast<size_t>(rec_a * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToDevice, stream_comp_),
                  "D2D Sa -> S prefix");
            ctx_.full_square(1, B2, nc, B0, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B0, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            ctx_.full_square(2, B2, nc, B2, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B2, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            const uint64_t rec_c =
                std::min<uint64_t>(ntt_slot_elems_, std::min<uint64_t>(nfft_c, prod_c + 2ULL));
            garner_carry_2pass_gpu(B1, B0, B2, rec_c, B1, stream_comp_);

            const uint64_t nsa = std::min<uint64_t>(rec_a, prod_a);
            const uint64_t nsc = std::min<uint64_t>(rec_c, prod_c);
            const uint64_t out_len =
                std::min<uint64_t>(ntt_slot_elems_, std::max(nsa, nsc) + 2ULL);
            takahashi_combine_gpu(S, nsa, B1, nsc, bit, k_is_odd, out_len, B0, B2, stream_comp_);

            if (!is_last) {
                na = std::min<uint64_t>(half, std::min<uint64_t>(out_len, limbs_for_fib(k_next) + 1ULL));
                nc = std::min<uint64_t>(
                    half, std::min<uint64_t>(out_len, limbs_for_fib(k_next + 1ULL) + 1ULL));
                ck_c0(cudaMemcpyAsync(S, B0, static_cast<size_t>(na * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToDevice, stream_comp_),
                      "D2D a' -> S prefix");
                ck_c0(cudaMemcpyAsync(S + half, B2, static_cast<size_t>(nc * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToDevice, stream_comp_),
                      "D2D c' -> S prefix");
            } else {
                na = out_len;
                nc = out_len;
            }
        } else {
            uint64_t nsa = 0ULL;
            uint64_t nsc = 0ULL;
            square_device(d_work_[0], na, d_work_[2], nsa, false, stream_comp_);
            square_device(d_work_[1], nc, d_work_[3], nsc, false, stream_comp_);
            const uint64_t out_len =
                std::min<uint64_t>(work_cap_limbs_, std::max(nsa, nsc) + 2ULL);
            takahashi_combine_gpu(d_work_[2], nsa, d_work_[3], nsc, bit, k_is_odd, out_len,
                                  d_work_[0], d_work_[1], stream_comp_);
            na = std::min<uint64_t>(out_len, limbs_for_fib(k_next) + 1ULL);
            nc = std::min<uint64_t>(out_len, limbs_for_fib(k_next + 1ULL) + 1ULL);
        }

        k_cur = k_next;
        --s;
    }

    if (k_cur != stop_milestone) {
        throw FullVramC0AbortError(4, "stop_milestone is not a Takahashi milestone of target_n");
    }

    if (!gpu_loaded) {
        uint64_t* dst_a = compact ? B0 : d_work_[0];
        uint64_t* dst_c = compact ? B2 : d_work_[1];
        if (na > 0ULL) {
            ck_c0(cudaMemcpyAsync(dst_a, ha.data(), static_cast<size_t>(na * sizeof(uint64_t)),
                                  cudaMemcpyHostToDevice, stream_comp_),
                  "H2D prefix final a");
        }
        if (nc > 0ULL) {
            ck_c0(cudaMemcpyAsync(dst_c, hc.data(), static_cast<size_t>(nc * sizeof(uint64_t)),
                                  cudaMemcpyHostToDevice, stream_comp_),
                  "H2D prefix final c");
        }
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync prefix final host");
        view.d_a = dst_a;
        view.na = na;
        view.d_c = dst_c;
        view.nc = nc;
        view.k_reached = k_cur;
        view.tail_zero_ok = true;
        return view;
    }

    uint32_t tail_flag = 0U;
    ck_c0(cudaMemcpyAsync(&tail_flag, d_tail_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                          stream_comp_),
          "D2H prefix tail_flag");
    ck_c0(cudaStreamSynchronize(stream_comp_), "sync prefix tail_flag");
    last_tail_zero_ok_ = (tail_flag == 0U);
    if (!last_tail_zero_ok_) {
        throw FullVramC0AbortError(3, "verification failed: k_check_tail_zero in C(0-compact) prefix");
    }

    uint64_t* d_a_final = compact ? B0 : d_work_[0];
    uint64_t* d_c_final = compact ? B2 : d_work_[1];
    view.d_a = d_a_final;
    view.na = gpu_trim_len(d_a_final, na, d_tail_flag_, stream_comp_);
    view.d_c = d_c_final;
    view.nc = gpu_trim_len(d_c_final, nc, d_tail_flag_, stream_comp_);
    view.k_reached = k_cur;
    view.tail_zero_ok = true;
    return view;
}

C0DeviceFibView FullVramC0Executor::compute_fibonacci_device(uint64_t n,
                                                             const std::string& fault) {
    C0DeviceFibView view{};
    const uint64_t req_op = std::max<uint64_t>(64ULL, limbs_for_fib(n / 2ULL + (n & 1ULL)) + 16ULL);
    if (!initialized_ || req_op > max_op_limbs_) {
        init_for_limbs(tier_, req_op);
    }
    const bool compact = (tier_ == VRAMTier::C0Direct);

    if (n <= 93ULL) {
        fib::common::FibCalcResult sm = fib::common::compute_fibonacci_takahashi(n, 1ULL);
        uint64_t* d_fn_dst = compact ? d_ntt_[0] : d_work_[0];
        uint64_t* d_fnm1_dst = compact ? d_ntt_[1] : d_work_[4];
        if (!sm.fn.empty()) {
            ck_c0(cudaMemcpyAsync(d_fn_dst, sm.fn.data(), sm.fn.size() * sizeof(uint64_t),
                                  cudaMemcpyHostToDevice, stream_comp_),
                  "H2D small fn");
        }
        if (!sm.fnm1.empty()) {
            ck_c0(cudaMemcpyAsync(d_fnm1_dst, sm.fnm1.data(), sm.fnm1.size() * sizeof(uint64_t),
                                  cudaMemcpyHostToDevice, stream_comp_),
                  "H2D small fnm1");
        }
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync small fib");
        view.d_fn = d_fn_dst;
        view.n_fn = static_cast<uint64_t>(sm.fn.size());
        view.d_fnm1 = d_fnm1_dst;
        view.n_fnm1 = static_cast<uint64_t>(sm.fnm1.size());
        view.bitlen = sm.bitlen;
        const size_t keep = std::min<size_t>(sm.fn.size(), 10ULL);
        if (keep > 0ULL) {
            view.top_limbs.assign(sm.fn.end() - static_cast<ptrdiff_t>(keep), sm.fn.end());
        }
        view.cassini_ok = true;
        view.step_check_ok = sm.step_check_ok;
        view.tail_zero_ok = sm.tail_zero_ok && (fault != "tail_zero_flag");
        view.step_op = sm.step_op;
        return view;
    }

    const fib::common::PrefixSplit ps = fib::common::advance_uint64_prefix_split(n);
    const fib::common::U64FibPair init_pair = fib::common::fib_pair_u64_strict(ps.prefix);

    constexpr size_t kGpuCutoffLimbs = 64ULL;
    std::vector<uint64_t> ha{init_pair.fk};
    std::vector<uint64_t> hc{init_pair.fk1};
    uint64_t na = (init_pair.fk == 0ULL) ? 0ULL : 1ULL;
    uint64_t nc = (init_pair.fk1 == 0ULL) ? 0ULL : 1ULL;
    uint64_t k_cur = ps.prefix;
    uint32_t s = ps.remaining_bits;

    fib::common::BumpArena small_arena(
        fib::common::recommended_arena_words(kGpuCutoffLimbs + 128ULL));
    bool gpu_loaded = false;

    uint64_t* const B0 = d_ntt_[0];
    uint64_t* const B1 = d_ntt_[1];
    uint64_t* const B2 = d_ntt_[2];
    uint64_t* const S = d_state_;
    const uint64_t half = state_half_stride_;

    ck_c0(cudaMemsetAsync(d_tail_flag_, 0, sizeof(uint32_t), stream_comp_), "zero d_tail_flag fib");

    bool last_bit = false;
    uint64_t last_nsa = 0ULL;
    uint64_t last_nsc = 0ULL;
    while (s > 0U) {
        const uint32_t bit_idx = s - 1U;
        const bool bit = ((n >> bit_idx) & 1ULL) != 0ULL;
        const bool k_is_odd = (k_cur & 1ULL) != 0ULL;
        const bool is_final = (s == 1U);
        const uint64_t k_next = (k_cur << 1U) | (bit ? 1ULL : 0ULL);
        last_bit = bit;
        view.step_op = bit ? "DOUBLE_ADD1(2k+1)" : "DOUBLE(2k)";

        if (!gpu_loaded && std::max(na, nc) < kGpuCutoffLimbs && !is_final) {
            const size_t sq_cap =
                2ULL * std::max<size_t>(static_cast<size_t>(std::max(na, nc)), 4ULL) + 8ULL;
            std::vector<uint64_t> a2(sq_cap, 0ULL), c2(sq_cap, 0ULL);
            const size_t na2 = fib::common::sqr_dispatch(ha.data(), static_cast<size_t>(na),
                                                         a2.data(), small_arena, 1ULL);
            const size_t nc2 = fib::common::sqr_dispatch(hc.data(), static_cast<size_t>(nc),
                                                         c2.data(), small_arena, 1ULL);
            const size_t cap_c = std::max(na2, nc2) + 4ULL;
            std::vector<uint64_t> next_a(cap_c, 0ULL), next_c(cap_c, 0ULL);
            size_t nna = 0ULL, nnc = 0ULL;
            fib::common::takahashi_combine_onepass(a2.data(), na2, c2.data(), nc2, bit, k_is_odd,
                                                   next_a.data(), nna, next_c.data(), nnc);
            ha.assign(next_a.begin(), next_a.begin() + static_cast<ptrdiff_t>(nna));
            hc.assign(next_c.begin(), next_c.begin() + static_cast<ptrdiff_t>(nnc));
            na = static_cast<uint64_t>(nna);
            nc = static_cast<uint64_t>(nnc);
            k_cur = k_next;
            --s;
            continue;
        }

        if (!gpu_loaded) {
            uint64_t* dst_a = compact ? S : d_work_[0];
            uint64_t* dst_c = compact ? (S + half) : d_work_[1];
            if (na > 0ULL) {
                ck_c0(cudaMemcpyAsync(dst_a, ha.data(), static_cast<size_t>(na * sizeof(uint64_t)),
                                      cudaMemcpyHostToDevice, stream_comp_),
                      "H2D seed a");
            }
            if (nc > 0ULL) {
                ck_c0(cudaMemcpyAsync(dst_c, hc.data(), static_cast<size_t>(nc * sizeof(uint64_t)),
                                      cudaMemcpyHostToDevice, stream_comp_),
                      "H2D seed c");
            }
            gpu_loaded = true;
        }

        const bool inject_tail = is_final && (fault == "tail_zero_bit");

        if (compact) {
            const uint64_t prod_a = 2ULL * na;
            const uint64_t nfft_a = next_5smooth(std::max<uint64_t>(1024ULL, prod_a + 2ULL));
            if (nfft_a > ntt_slot_elems_) {
                throw FullVramC0AbortError(4, "C(0-compact) a^2 exceeds VRAM slot");
            }
            ctx_.configure(nfft_a, stream_comp_);
            ctx_.full_square(0, S, na, B0, stream_comp_);
            ctx_.full_square(1, S, na, B1, stream_comp_);
            ctx_.full_square(2, S, na, B2, stream_comp_);
            if (inject_tail && prod_a < nfft_a) {
                k_inject_tail_fault_word<<<1, 1, 0, stream_comp_>>>(B0, prod_a);
                ck_c0(cudaGetLastError(), "k_inject_tail_fault_word c0");
            }
            if (prod_a < nfft_a) {
                launch_k_or_tail_nonzero(B0, prod_a, nfft_a, d_tail_flag_, stream_comp_);
                launch_k_or_tail_nonzero(B1, prod_a, nfft_a, d_tail_flag_, stream_comp_);
                launch_k_or_tail_nonzero(B2, prod_a, nfft_a, d_tail_flag_, stream_comp_);
            }
            const uint64_t rec_a =
                std::min<uint64_t>(ntt_slot_elems_, std::min<uint64_t>(nfft_a, prod_a + 2ULL));
            garner_carry_2pass_gpu(B0, B1, B2, rec_a, B0, stream_comp_);

            const uint64_t prod_c = 2ULL * nc;
            const uint64_t nfft_c = next_5smooth(std::max<uint64_t>(1024ULL, prod_c + 2ULL));
            if (nfft_c > ntt_slot_elems_) {
                throw FullVramC0AbortError(4, "C(0-compact) c^2 exceeds VRAM slot");
            }
            ctx_.configure(nfft_c, stream_comp_);
            ctx_.full_square(0, S + half, nc, B1, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B1, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            ck_c0(cudaMemcpyAsync(B2, S + half, static_cast<size_t>(nc * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToDevice, stream_comp_),
                  "D2D c -> B2");
            ck_c0(cudaMemcpyAsync(S, B0, static_cast<size_t>(rec_a * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToDevice, stream_comp_),
                  "D2D Sa -> S");
            ctx_.full_square(1, B2, nc, B0, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B0, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            ctx_.full_square(2, B2, nc, B2, stream_comp_);
            if (prod_c < nfft_c) {
                launch_k_or_tail_nonzero(B2, prod_c, nfft_c, d_tail_flag_, stream_comp_);
            }
            const uint64_t rec_c =
                std::min<uint64_t>(ntt_slot_elems_, std::min<uint64_t>(nfft_c, prod_c + 2ULL));
            garner_carry_2pass_gpu(B1, B0, B2, rec_c, B1, stream_comp_);

            last_nsa = std::min<uint64_t>(rec_a, prod_a);
            last_nsc = std::min<uint64_t>(rec_c, prod_c);
            const uint64_t out_len =
                std::min<uint64_t>(ntt_slot_elems_, std::max(last_nsa, last_nsc) + 2ULL);
            takahashi_combine_gpu(S, last_nsa, B1, last_nsc, bit, k_is_odd, out_len, B0, B2,
                                  stream_comp_);

            if (!is_final) {
                na = std::min<uint64_t>(half, std::min<uint64_t>(out_len, limbs_for_fib(k_next) + 1ULL));
                nc = std::min<uint64_t>(
                    half, std::min<uint64_t>(out_len, limbs_for_fib(k_next + 1ULL) + 1ULL));
                ck_c0(cudaMemcpyAsync(S, B0, static_cast<size_t>(na * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToDevice, stream_comp_),
                      "D2D a' -> S");
                ck_c0(cudaMemcpyAsync(S + half, B2, static_cast<size_t>(nc * sizeof(uint64_t)),
                                      cudaMemcpyDeviceToDevice, stream_comp_),
                      "D2D c' -> S");
            } else {
                na = out_len;
                nc = out_len;
            }
        } else {
            uint64_t nsa = 0ULL;
            uint64_t nsc = 0ULL;
            square_device(d_work_[0], na, d_work_[2], nsa, inject_tail, stream_comp_);
            square_device(d_work_[1], nc, d_work_[3], nsc, false, stream_comp_);
            last_nsa = nsa;
            last_nsc = nsc;
            const uint64_t out_len =
                std::min<uint64_t>(work_cap_limbs_, std::max(nsa, nsc) + 2ULL);
            takahashi_combine_gpu(d_work_[2], nsa, d_work_[3], nsc, bit, k_is_odd, out_len,
                                  d_work_[0], d_work_[1], stream_comp_);
            if (!is_final) {
                na = std::min<uint64_t>(out_len, limbs_for_fib(k_next) + 1ULL);
                nc = std::min<uint64_t>(out_len, limbs_for_fib(k_next + 1ULL) + 1ULL);
            } else {
                na = out_len;
                nc = out_len;
            }
        }

        k_cur = k_next;
        --s;
    }

    if (compact) {
        uint32_t tail_flag = 0U;
        ck_c0(cudaMemcpyAsync(&tail_flag, d_tail_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                              stream_comp_),
              "D2H fib tail_flag");
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync fib tail_flag");
        last_tail_zero_ok_ = (tail_flag == 0U);
        if (!last_tail_zero_ok_) {
            throw FullVramC0AbortError(3, "verification failed: k_check_tail_zero in C(0-direct)");
        }
    }

    // Reduce last (S_a, S_c) mod kPInt = 2^61 - 1 directly on GPU before reusing B1 for F(n-1).
    const uint64_t* d_sa_final = compact ? S : d_work_[2];
    const uint64_t* d_sc_final = compact ? B1 : d_work_[3];
    reduce_pair_mersenne61_gpu(d_sa_final, last_nsa, d_sc_final, last_nsc, view.r_a2_pint,
                               view.r_c2_pint, stream_comp_);

    uint64_t* d_a_final = compact ? B0 : d_work_[0];
    uint64_t* d_c_final = compact ? B2 : d_work_[1];
    uint64_t* d_fnm1_out = compact ? B1 : d_work_[4];
    const uint64_t cap_final = compact ? ntt_slot_elems_ : work_cap_limbs_;

    // F(n-1) = F(n+1) - F(n) = d_c_final - d_a_final strictly in VRAM.
    const uint64_t sub_len = std::min(cap_final, std::max(nc, na));
    if (sub_len > 0ULL) {
        const uint64_t chunks = (sub_len + kBlockElems - 1ULL) / kBlockElems;
        ensure_gp_capacity(chunks);
        k_sub_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream_comp_>>>(
            d_c_final, nc, d_a_final, na, sub_len, d_fnm1_out, d_gp_g_[0], d_gp_p_[0]);
        ck_c0(cudaGetLastError(), "k_sub_limbs_pass1 final");
        if (chunks > 1ULL) {
            run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, stream_comp_);
            k_apply_1bit_to_chunks<true><<<static_cast<uint32_t>(chunks), kBlockElems, 0, stream_comp_>>>(
                d_fnm1_out, sub_len, d_gp_cin_[0]);
            ck_c0(cudaGetLastError(), "k_apply_1bit sub final");
        }
    }

    const uint64_t na_trim = gpu_trim_len(d_a_final, na, d_tail_flag_, stream_comp_);
    const uint64_t n_fnm1_trim = gpu_trim_len(d_fnm1_out, sub_len, d_tail_flag_, stream_comp_);

    // GPU Mersenne61 reduction of (F(n), F(n-1)) for Cassini + step_check.
    uint64_t r_fn = 0ULL;
    uint64_t r_fnm1 = 0ULL;
    reduce_pair_mersenne61_gpu(d_a_final, na_trim, d_fnm1_out, n_fnm1_trim, r_fn, r_fnm1,
                               stream_comp_);

    constexpr uint64_t kPInt = kMersenne61;
    uint64_t r_fnp1 = r_fn + r_fnm1;
    if (r_fnp1 >= kPInt) {
        r_fnp1 -= kPInt;
    }
    const uint64_t fn_sq =
        static_cast<uint64_t>((static_cast<unsigned __int128>(r_fn) * r_fn) % kPInt);
    const uint64_t prod =
        static_cast<uint64_t>((static_cast<unsigned __int128>(r_fnp1) * r_fnm1) % kPInt);
    const uint64_t cassini_lhs = (fn_sq >= prod) ? (fn_sq - prod) : (kPInt - (prod - fn_sq));
    const uint64_t want_cassini = ((n & 1ULL) == 0ULL) ? (kPInt - 1ULL) : 1ULL;
    view.cassini_ok = (cassini_lhs == want_cassini);

    const uint64_t r_f2kp1 = (view.r_a2_pint + view.r_c2_pint) % kPInt;
    const uint64_t want_f2kp1 = last_bit ? r_fn : r_fnp1;
    view.step_check_ok = view.cassini_ok && (r_f2kp1 == want_f2kp1);
    view.tail_zero_ok = last_tail_zero_ok_ && (fault != "tail_zero_flag");

    view.d_fn = d_a_final;
    view.n_fn = na_trim;
    view.d_fnm1 = d_fnm1_out;
    view.n_fnm1 = n_fnm1_trim;

    if (na_trim > 0ULL) {
        const size_t keep = static_cast<size_t>(std::min<uint64_t>(na_trim, 10ULL));
        view.top_limbs.resize(keep);
        ck_c0(cudaMemcpyAsync(view.top_limbs.data(), d_a_final + (na_trim - keep),
                              keep * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_comp_),
              "D2H top_limbs");
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync top_limbs");
        const uint64_t top_w = view.top_limbs.back();
        const uint32_t top_bits = (top_w == 0ULL) ? 0U : (64U - static_cast<uint32_t>(__builtin_clzll(top_w)));
        view.bitlen = (na_trim - 1ULL) * 64ULL + static_cast<uint64_t>(top_bits);
    } else {
        view.bitlen = 0ULL;
    }

    return view;
}

C0FibResult FullVramC0Executor::compute_fibonacci(uint64_t n, const std::string& fault) {
    C0FibResult res{};
    if (n <= 93ULL) {
        fib::common::FibCalcResult sm = fib::common::compute_fibonacci_takahashi(n, 1ULL);
        res.fn.assign(sm.fn.begin(), sm.fn.end());
        res.fnm1.assign(sm.fnm1.begin(), sm.fnm1.end());
        res.bitlen = sm.bitlen;
        res.step_check_ok = sm.step_check_ok;
        res.tail_zero_ok = sm.tail_zero_ok;
        res.step_op = sm.step_op;
        return res;
    }
    const C0DeviceFibView view = compute_fibonacci_device(n, fault);
    res.fn.resize(static_cast<size_t>(view.n_fn));
    res.fnm1.resize(static_cast<size_t>(view.n_fnm1));
    if (view.n_fn > 0ULL) {
        export_device_limbs_d2h(view.d_fn, view.n_fn, res.fn.data());
    }
    if (view.n_fnm1 > 0ULL) {
        export_device_limbs_d2h(view.d_fnm1, view.n_fnm1, res.fnm1.data());
    }
    res.bitlen = view.bitlen;
    res.step_check_ok = view.step_check_ok;
    res.tail_zero_ok = view.tail_zero_ok;
    res.r_a2_pint = view.r_a2_pint;
    res.r_c2_pint = view.r_c2_pint;
    res.step_op = view.step_op;
    return res;
}

void FullVramC0Executor::dag_triple_device(const uint64_t* d_fk, uint64_t nf, const uint64_t* d_lk,
                                           uint64_t nl, bool k_even, bool need_lucas, uint64_t* d_f3k,
                                           uint64_t& out_nf, uint64_t* d_l3k, uint64_t& out_nl,
                                           cudaStream_t stream) {
    cudaStream_t st = (stream != nullptr) ? stream : stream_comp_;
    if (nf == 0ULL) {
        out_nf = 0ULL;
        out_nl = 0ULL;
        return;
    }
    const bool alloc_transient = (d_work_[2] == nullptr);
    uint64_t* d_s = d_work_[2];
    uint64_t* d_five_s = d_work_[3];
    uint64_t* d_aux = d_work_[4];
    if (alloc_transient) {
        ck_c0(cudaMalloc(&d_s, static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))),
              "malloc triple d_s");
        ck_c0(cudaMalloc(&d_five_s, static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))),
              "malloc triple d_five_s");
        ck_c0(cudaMalloc(&d_aux, static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))),
              "malloc triple d_aux");
    }
    auto cleanup_transient = [&]() noexcept {
        if (alloc_transient) {
            cudaFree(d_s);
            cudaFree(d_five_s);
            cudaFree(d_aux);
        }
    };

    try {
        auto gpu_add = [&](const uint64_t* x, uint64_t nx, const uint64_t* y, uint64_t ny,
                           uint64_t* dst) -> uint64_t {
            const uint64_t len = std::min<uint64_t>(work_cap_limbs_, std::max(nx, ny) + 1ULL);
            const uint64_t chunks = (len + kBlockElems - 1ULL) / kBlockElems;
            ensure_gp_capacity(chunks);
            k_add_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                x, nx, y, ny, 0ULL, len, dst, d_gp_g_[0], d_gp_p_[0]);
            ck_c0(cudaGetLastError(), "triple add");
            if (chunks > 1ULL) {
                run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, st);
                k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                    dst, len, d_gp_cin_[0]);
            }
            return gpu_trim_len(dst, len, d_tail_flag_, st);
        };
        auto gpu_const0 = [&](uint64_t* dst, uint64_t len, uint64_t delta, bool is_sub) -> uint64_t {
            const uint64_t n_op = is_sub ? len : std::min<uint64_t>(work_cap_limbs_, len + 1ULL);
            if (n_op == 0ULL) {
                return 0ULL;
            }
            if (!is_sub && len < n_op) {
                ck_c0(cudaMemsetAsync(dst + len, 0, sizeof(uint64_t), st), "zero delta");
            }
            const uint64_t chunks = (n_op + kBlockElems - 1ULL) / kBlockElems;
            ensure_gp_capacity(chunks);
            k_add_const0_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                dst, n_op, delta, is_sub, d_gp_g_[0], d_gp_p_[0]);
            if (chunks > 1ULL) {
                run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, st);
                if (is_sub) {
                    k_apply_1bit_to_chunks<true><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                        dst, n_op, d_gp_cin_[0]);
                } else {
                    k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                        dst, n_op, d_gp_cin_[0]);
                }
            }
            return gpu_trim_len(dst, n_op, d_tail_flag_, st);
        };

        uint64_t ns = 0ULL;
        square_device(d_fk, nf, d_s, ns, false, st);
        // 5*S = S + (S << 2)
        const uint64_t shl_len = std::min<uint64_t>(work_cap_limbs_, ns + 1ULL);
        k_shl_small_limbs<<<static_cast<uint32_t>((shl_len + 255ULL) / 256ULL), 256, 0, st>>>(
            d_s, ns, 2U, d_aux, shl_len);
        const uint64_t n4s = gpu_trim_len(d_aux, shl_len, d_tail_flag_, st);
        uint64_t n5s = gpu_add(d_s, ns, d_aux, n4s, d_five_s);

        if (!need_lucas) {
            n5s = gpu_const0(d_five_s, n5s, 3ULL, !k_even);
            mul_device(d_fk, nf, d_five_s, n5s, d_f3k, out_nf, false, st);
            out_nl = 0ULL;
            cleanup_transient();
            return;
        }

        if (k_even) {
            // M_L = 5*S + 1, M_F = M_L + 2 = 5*S + 3
            const uint64_t nml = gpu_const0(d_five_s, n5s, 1ULL, false);
            mul_device(d_lk, nl, d_five_s, nml, d_l3k, out_nl, false, st);
            const uint64_t nmf = gpu_const0(d_five_s, nml, 2ULL, false);
            mul_device(d_fk, nf, d_five_s, nmf, d_f3k, out_nf, false, st);
        } else {
            // M_F = 5*S - 3, M_L = M_F + 2 = 5*S - 1
            const uint64_t nmf = gpu_const0(d_five_s, n5s, 3ULL, true);
            mul_device(d_fk, nf, d_five_s, nmf, d_f3k, out_nf, false, st);
            const uint64_t nml = gpu_const0(d_five_s, nmf, 2ULL, false);
            mul_device(d_lk, nl, d_five_s, nml, d_l3k, out_nl, false, st);
        }
        cleanup_transient();
    } catch (...) {
        cleanup_transient();
        throw;
    }
}

void FullVramC0Executor::dag_quintuple_device(const uint64_t* d_fk, uint64_t nf,
                                              const uint64_t* d_lk, uint64_t nl, bool k_even,
                                              bool need_lucas, uint64_t* d_f5k, uint64_t& out_nf,
                                              uint64_t* d_l5k, uint64_t& out_nl,
                                              cudaStream_t stream) {
    cudaStream_t st = (stream != nullptr) ? stream : stream_comp_;
    if (nf == 0ULL) {
        out_nf = 0ULL;
        out_nl = 0ULL;
        return;
    }

    // Allocate transient GPU work buffers sized cleanly for 5*max(nf, nl) + 64 limbs;
    // max NTT product length inside quintuple is Q = S^2 (~4*lk limbs).
    const uint64_t lk = std::max<uint64_t>(1ULL, std::max(nf, nl));
    if ((4ULL * lk + 16ULL) > max_nfft_) {
        throw FullVramC0AbortError(4, "dag_quintuple_device operand exceeds configured NTT slot");
    }
    const uint64_t buf_cap = std::max<uint64_t>(work_cap_limbs_, 5ULL * lk + 64ULL);

    auto alloc_tmp = [&]() -> uint64_t* {
        uint64_t* p = nullptr;
        ck_c0(cudaMalloc(&p, static_cast<size_t>(buf_cap * sizeof(uint64_t))), "malloc quint tmp");
        return p;
    };
    uint64_t* d_s = alloc_tmp();
    uint64_t* d_q = alloc_tmp();
    uint64_t* d_pf = alloc_tmp();
    uint64_t* d_aux1 = alloc_tmp();
    uint64_t* d_aux2 = alloc_tmp();
    uint64_t* d_alo = alloc_tmp();
    uint64_t* d_ahi = alloc_tmp();

    auto free_all = [&]() noexcept {
        cudaFree(d_s);
        cudaFree(d_q);
        cudaFree(d_pf);
        cudaFree(d_aux1);
        cudaFree(d_aux2);
        cudaFree(d_alo);
        cudaFree(d_ahi);
    };

    try {
        auto gpu_add = [&](const uint64_t* x, uint64_t nx, const uint64_t* y, uint64_t ny,
                           uint64_t y_off, uint64_t* dst) -> uint64_t {
            const uint64_t len = std::min<uint64_t>(buf_cap, std::max<uint64_t>(nx, ny + y_off) + 1ULL);
            const uint64_t chunks = (len + kBlockElems - 1ULL) / kBlockElems;
            ensure_gp_capacity(chunks);
            k_add_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                x, nx, y, ny, y_off, len, dst, d_gp_g_[0], d_gp_p_[0]);
            if (chunks > 1ULL) {
                run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, st);
                k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                    dst, len, d_gp_cin_[0]);
            }
            return gpu_trim_len(dst, len, d_tail_flag_, st);
        };
        auto gpu_sub = [&](const uint64_t* x, uint64_t nx, const uint64_t* y, uint64_t ny,
                           uint64_t* dst) -> uint64_t {
            const uint64_t len = std::min(buf_cap, std::max(nx, ny));
            if (len == 0ULL) {
                return 0ULL;
            }
            const uint64_t chunks = (len + kBlockElems - 1ULL) / kBlockElems;
            ensure_gp_capacity(chunks);
            k_sub_limbs_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                x, nx, y, ny, len, dst, d_gp_g_[0], d_gp_p_[0]);
            if (chunks > 1ULL) {
                run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, st);
                k_apply_1bit_to_chunks<true><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                    dst, len, d_gp_cin_[0]);
            }
            return gpu_trim_len(dst, len, d_tail_flag_, st);
        };
        auto gpu_const0 = [&](uint64_t* dst, uint64_t len, uint64_t delta, bool is_sub) -> uint64_t {
            const uint64_t n_op = is_sub ? len : std::min<uint64_t>(buf_cap, len + 1ULL);
            if (n_op == 0ULL) {
                return 0ULL;
            }
            if (!is_sub && len < n_op) {
                ck_c0(cudaMemsetAsync(dst + len, 0, sizeof(uint64_t), st), "zero delta q");
            }
            const uint64_t chunks = (n_op + kBlockElems - 1ULL) / kBlockElems;
            ensure_gp_capacity(chunks);
            k_add_const0_pass1<<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                dst, n_op, delta, is_sub, d_gp_g_[0], d_gp_p_[0]);
            if (chunks > 1ULL) {
                run_gp_scan_inplace_gpu(d_gp_g_, d_gp_p_, d_gp_cin_, chunks, st);
                if (is_sub) {
                    k_apply_1bit_to_chunks<true><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                        dst, n_op, d_gp_cin_[0]);
                } else {
                    k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(chunks), kBlockElems, 0, st>>>(
                        dst, n_op, d_gp_cin_[0]);
                }
            }
            return gpu_trim_len(dst, n_op, d_tail_flag_, st);
        };
        auto gpu_scale25 = [&](const uint64_t* src, uint64_t len, uint64_t* dst) -> uint64_t {
            // 25*x = (x << 4) + (x << 3) + x
            const uint64_t sl = std::min<uint64_t>(buf_cap, len + 1ULL);
            const uint32_t blks = static_cast<uint32_t>((sl + 255ULL) / 256ULL);
            k_shl_small_limbs<<<blks, 256, 0, st>>>(src, len, 4U, d_aux1, sl);
            const uint64_t n16 = gpu_trim_len(d_aux1, sl, d_tail_flag_, st);
            k_shl_small_limbs<<<blks, 256, 0, st>>>(src, len, 3U, d_aux2, sl);
            const uint64_t n8 = gpu_trim_len(d_aux2, sl, d_tail_flag_, st);
            const uint64_t n24 = gpu_add(d_aux1, n16, d_aux2, n8, 0ULL, d_aux1);
            return gpu_add(d_aux1, n24, src, len, 0ULL, dst);
        };

        uint64_t ns = 0ULL;
        square_device(d_fk, nf, d_s, ns, false, st);
        uint64_t nq = 0ULL;
        square_device(d_s, ns, d_q, nq, false, st);

        const uint64_t n25q = gpu_scale25(d_q, nq, d_pf);
        const uint64_t n25s = gpu_scale25(d_s, ns, d_q);
        uint64_t npf = k_even ? gpu_add(d_pf, n25q, d_q, n25s, 0ULL, d_pf)
                              : gpu_sub(d_pf, n25q, d_q, n25s, d_pf);
        npf = gpu_const0(d_pf, npf, 5ULL, false);

        const uint64_t m_limbs = 2ULL * std::max<uint64_t>(1ULL, nl) + 1ULL;
        const uint64_t np_lo_f = std::min(npf, m_limbs);
        const uint64_t np_hi_f = (npf > m_limbs) ? (npf - m_limbs) : 0ULL;

        uint64_t n_alo = 0ULL;
        uint64_t n_ahi = 0ULL;
        mul_device(d_fk, nf, d_pf, np_lo_f, d_alo, n_alo, false, st);
        if (np_hi_f > 0ULL) {
            mul_device(d_fk, nf, d_pf + m_limbs, np_hi_f, d_ahi, n_ahi, false, st);
        }
        out_nf = gpu_add(d_alo, n_alo, d_ahi, n_ahi, m_limbs, d_f5k);

        if (!need_lucas) {
            out_nl = 0ULL;
            free_all();
            return;
        }

        // diff = 10*S + (k_even ? +4 : -4) = (S<<3) + (S<<1) +/- 4
        const uint64_t sl = std::min<uint64_t>(buf_cap, ns + 1ULL);
        const uint32_t blks = static_cast<uint32_t>((sl + 255ULL) / 256ULL);
        k_shl_small_limbs<<<blks, 256, 0, st>>>(d_s, ns, 3U, d_aux1, sl);
        const uint64_t n8s = gpu_trim_len(d_aux1, sl, d_tail_flag_, st);
        k_shl_small_limbs<<<blks, 256, 0, st>>>(d_s, ns, 1U, d_aux2, sl);
        const uint64_t n2s = gpu_trim_len(d_aux2, sl, d_tail_flag_, st);
        uint64_t ndiff = gpu_add(d_aux1, n8s, d_aux2, n2s, 0ULL, d_q);
        ndiff = gpu_const0(d_q, ndiff, 4ULL, !k_even);

        // Build P_lo_L in d_aux1 cleanly with exact borrow detection via host compare on top mismatch if needed,
        // or GPU sub/add: notice we already have d_pf[0..np_lo_f) and d_q[0..ndiff)!
        int borrow = 0;
        uint64_t np_lo_l = 0ULL;
        if (k_even) {
            // Check if P_lo_F < diff by comparing (diff > P_lo_F) via trial subtraction on GPU or size check:
            // Actually compute trial `P_lo_F - diff`: if `d_pf[m_limbs]` borrow? Check `chunks` MSB borrow!
            // Simple & exact: copy P_lo_F & diff only when same length, or even easier: compute B^m + P_lo_F - diff directly!
            // If result >= B^m (has limb at index >= m_limbs), borrow == 0 and keep lower m_limbs;
            // else (result < B^m), borrow == 1 and keep all of result!
            ck_c0(cudaMemsetAsync(d_aux2, 0, static_cast<size_t>((m_limbs + 2ULL) * sizeof(uint64_t)), st),
                  "zero Bm");
            const uint64_t one = 1ULL;
            ck_c0(cudaMemcpyAsync(d_aux2 + m_limbs, &one, sizeof(uint64_t), cudaMemcpyHostToDevice, st),
                  "set Bm");
            const uint64_t nbmpf = gpu_add(d_aux2, m_limbs + 1ULL, d_pf, np_lo_f, 0ULL, d_aux2);
            const uint64_t nres = gpu_sub(d_aux2, nbmpf, d_q, ndiff, d_aux1);
            if (nres > m_limbs) {
                borrow = 0;
                np_lo_l = gpu_trim_len(d_aux1, m_limbs, d_tail_flag_, st);
            } else {
                borrow = 1;
                np_lo_l = nres;
            }
        } else {
            const uint64_t nraw = gpu_add(d_pf, np_lo_f, d_q, ndiff, 0ULL, d_aux1);
            if (nraw > m_limbs) {
                borrow = 1;
                np_lo_l = gpu_trim_len(d_aux1, m_limbs, d_tail_flag_, st);
            } else {
                borrow = 0;
                np_lo_l = nraw;
            }
        }

        uint64_t n_blo = 0ULL;
        uint64_t n_bhi = 0ULL;
        mul_device(d_lk, nl, d_aux1, np_lo_l, d_alo, n_blo, false, st);
        if (np_hi_f > 0ULL) {
            mul_device(d_lk, nl, d_pf + m_limbs, np_hi_f, d_ahi, n_bhi, false, st);
        } else {
            n_bhi = 0ULL;
        }
        if (borrow == 1) {
            if (k_even) {
                n_bhi = gpu_sub(d_ahi, n_bhi, d_lk, nl, d_ahi);
            } else {
                n_bhi = gpu_add(d_ahi, n_bhi, d_lk, nl, 0ULL, d_ahi);
            }
        }
        out_nl = gpu_add(d_alo, n_blo, d_ahi, n_bhi, m_limbs, d_l5k);
        free_all();
    } catch (...) {
        free_all();
        throw;
    }
}

C0DagPair FullVramC0Executor::dag_triple_host(const uint64_t* fk, size_t nf, const uint64_t* lk,
                                              size_t nl, uint64_t k, bool need_lucas) {
    const uint64_t max_in = std::max<uint64_t>(1ULL, std::max<uint64_t>(nf, nl));
    const uint64_t req = std::max<uint64_t>(64ULL, ((3ULL * max_in + 32ULL) + 1ULL) / 2ULL + 16ULL);
    if (!initialized_ || req > max_op_limbs_) {
        init_for_limbs(tier_, req);
    }
    uint64_t* d_fk = (tier_ == VRAMTier::C0Direct) ? d_state_ : d_work_[0];
    uint64_t* d_lk = (tier_ == VRAMTier::C0Direct) ? (d_state_ + state_half_stride_) : d_work_[1];
    if (nf > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_fk, fk, nf * sizeof(uint64_t), cudaMemcpyHostToDevice,
                              stream_comp_),
              "H2D triple fk");
    }
    if (need_lucas && nl > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_lk, lk, nl * sizeof(uint64_t), cudaMemcpyHostToDevice,
                              stream_comp_),
              "H2D triple lk");
    }
    uint64_t* d_f3k = nullptr;
    uint64_t* d_l3k = nullptr;
    ck_c0(cudaMalloc(&d_f3k, static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))), "malloc d_f3k");
    ck_c0(cudaMalloc(&d_l3k, static_cast<size_t>(work_cap_limbs_ * sizeof(uint64_t))), "malloc d_l3k");
    C0DagPair out{};
    try {
        uint64_t onf = 0ULL, onl = 0ULL;
        dag_triple_device(d_fk, static_cast<uint64_t>(nf), d_lk, static_cast<uint64_t>(nl),
                          (k & 1ULL) == 0ULL, need_lucas, d_f3k, onf, d_l3k, onl, stream_comp_);
        out.f.resize(static_cast<size_t>(onf));
        out.l.resize(static_cast<size_t>(onl));
        if (onf > 0ULL) {
            ck_c0(cudaMemcpyAsync(out.f.data(), d_f3k, static_cast<size_t>(onf * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_comp_),
                  "D2H f3k");
        }
        if (onl > 0ULL) {
            ck_c0(cudaMemcpyAsync(out.l.data(), d_l3k, static_cast<size_t>(onl * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_comp_),
                  "D2H l3k");
        }
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync triple");
    } catch (...) {
        cudaFree(d_f3k);
        cudaFree(d_l3k);
        throw;
    }
    cudaFree(d_f3k);
    cudaFree(d_l3k);
    return out;
}

C0DagPair FullVramC0Executor::dag_quintuple_host(const uint64_t* fk, size_t nf, const uint64_t* lk,
                                                 size_t nl, uint64_t k, bool need_lucas) {
    const uint64_t max_in = std::max<uint64_t>(1ULL, std::max<uint64_t>(nf, nl));
    const uint64_t req = std::max<uint64_t>(64ULL, 2ULL * max_in + 32ULL);
    if (!initialized_ || req > max_op_limbs_) {
        init_for_limbs(tier_, req);
    }
    uint64_t* d_fk = (tier_ == VRAMTier::C0Direct) ? d_state_ : d_work_[0];
    uint64_t* d_lk = (tier_ == VRAMTier::C0Direct) ? (d_state_ + state_half_stride_) : d_work_[1];
    if (nf > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_fk, fk, nf * sizeof(uint64_t), cudaMemcpyHostToDevice,
                              stream_comp_),
              "H2D quint fk");
    }
    if (need_lucas && nl > 0ULL) {
        ck_c0(cudaMemcpyAsync(d_lk, lk, nl * sizeof(uint64_t), cudaMemcpyHostToDevice,
                              stream_comp_),
              "H2D quint lk");
    }
    const uint64_t out_cap = std::max<uint64_t>(work_cap_limbs_, 5ULL * max_in + 64ULL);
    uint64_t* d_f5k = nullptr;
    uint64_t* d_l5k = nullptr;
    ck_c0(cudaMalloc(&d_f5k, static_cast<size_t>(out_cap * sizeof(uint64_t))), "malloc d_f5k");
    ck_c0(cudaMalloc(&d_l5k, static_cast<size_t>(out_cap * sizeof(uint64_t))), "malloc d_l5k");
    C0DagPair out{};
    try {
        uint64_t onf = 0ULL, onl = 0ULL;
        dag_quintuple_device(d_fk, static_cast<uint64_t>(nf), d_lk, static_cast<uint64_t>(nl),
                             (k & 1ULL) == 0ULL, need_lucas, d_f5k, onf, d_l5k, onl, stream_comp_);
        out.f.resize(static_cast<size_t>(onf));
        out.l.resize(static_cast<size_t>(onl));
        if (onf > 0ULL) {
            ck_c0(cudaMemcpyAsync(out.f.data(), d_f5k, static_cast<size_t>(onf * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_comp_),
                  "D2H f5k");
        }
        if (onl > 0ULL) {
            ck_c0(cudaMemcpyAsync(out.l.data(), d_l5k, static_cast<size_t>(onl * sizeof(uint64_t)),
                                  cudaMemcpyDeviceToHost, stream_comp_),
                  "D2H l5k");
        }
        ck_c0(cudaStreamSynchronize(stream_comp_), "sync quint");
    } catch (...) {
        cudaFree(d_f5k);
        cudaFree(d_l5k);
        throw;
    }
    cudaFree(d_f5k);
    cudaFree(d_l5k);
    return out;
}

namespace {

[[nodiscard]] constexpr size_t align256_sz(size_t v) noexcept {
    return (v + size_t{255}) & ~size_t{255};
}

} // namespace

size_t gpu_garner_scratch_bytes(uint64_t out_len) noexcept {
    if (out_len == 0ULL) {
        return size_t{256};
    }
    const uint64_t num_chunks = (out_len + kBlockElems - 1ULL) / kBlockElems;
    size_t total = align256_sz(static_cast<size_t>(num_chunks) * sizeof(Carry192));
    uint64_t sz = num_chunks;
    for (int lvl = 0; lvl < 4; ++lvl) {
        const size_t step = align256_sz(static_cast<size_t>(sz));
        total += 3ULL * step;
        sz = std::max<uint64_t>(1ULL, (sz + kBlockElems - 1ULL) / kBlockElems);
    }
    return total;
}

void launch_gpu_garner_64to64(const uint64_t* d_r0, const uint64_t* d_r1, const uint64_t* d_r2,
                              uint64_t out_len, uint64_t* d_out, void* d_scratch,
                              size_t scratch_bytes, cudaStream_t stream) {
    if (out_len == 0ULL) {
        return;
    }
    const size_t req = gpu_garner_scratch_bytes(out_len);
    if (d_scratch == nullptr || scratch_bytes < req) {
        throw FullVramC0AbortError(4, "launch_gpu_garner_64to64: insufficient VRAM scratch");
    }
    const uint64_t num_chunks = (out_len + kBlockElems - 1ULL) / kBlockElems;
    auto* base = static_cast<uint8_t*>(d_scratch);
    size_t off = 0ULL;

    auto* d_carries = reinterpret_cast<Carry192*>(base + off);
    off += align256_sz(static_cast<size_t>(num_chunks) * sizeof(Carry192));

    uint8_t* d_g[4]{};
    uint8_t* d_p[4]{};
    uint8_t* d_cin[4]{};
    uint64_t sz = num_chunks;
    for (int lvl = 0; lvl < 4; ++lvl) {
        const size_t step = align256_sz(static_cast<size_t>(sz));
        d_g[lvl] = base + off;
        off += step;
        d_p[lvl] = base + off;
        off += step;
        d_cin[lvl] = base + off;
        off += step;
        sz = std::max<uint64_t>(1ULL, (sz + kBlockElems - 1ULL) / kBlockElems);
    }

    k_garner_pass1<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_r0, d_r1, d_r2, out_len, d_out, d_carries);
    ck_c0(cudaGetLastError(), "k_garner_pass1 ext");

    if (num_chunks <= 1ULL) {
        return;
    }

    k_garner_pass2<<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_out, out_len, d_carries, d_g[0], d_p[0]);
    ck_c0(cudaGetLastError(), "k_garner_pass2 ext");

    run_gp_scan_inplace_gpu(d_g, d_p, d_cin, num_chunks, stream);

    k_apply_1bit_to_chunks<false><<<static_cast<uint32_t>(num_chunks), kBlockElems, 0, stream>>>(
        d_out, out_len, d_cin[0]);
    ck_c0(cudaGetLastError(), "k_apply_1bit_to_chunks ext");
}

void build_challenge8_mont_meta(const std::array<uint64_t, 8>& mods, uint64_t* h_meta_out,
                                std::array<uint64_t, 8>& out_chunk_mul) {
    static_assert(kChallenge8ChunkElems == kRedChunkElems, "challenge8 chunk size mismatch");
    for (size_t p = 0ULL; p < 8ULL; ++p) {
        const uint64_t m = mods[p];
        if (m < 3ULL || (m & 1ULL) == 0ULL) {
            throw FullVramC0AbortError(2, "build_challenge8_mont_meta requires odd primes >= 3");
        }
        const uint64_t ninv = host_mont_neg_inv64(m);
        const uint64_t r1 =
            static_cast<uint64_t>((static_cast<unsigned __int128>(1U) << 64U) % m);
        const uint64_t r2 = host_mulmod_u64(r1, r1, m);
        uint64_t* dst = h_meta_out + p * 260ULL;
        dst[0] = m;
        dst[1] = ninv;
        dst[4] = r2;
        for (size_t t = 1ULL; t < 256ULL; ++t) {
            dst[4ULL + t] = host_mulmod_u64(dst[3ULL + t], r1, m);
        }
        dst[2] = dst[4ULL + 255ULL];
        dst[3] = 0ULL;
        out_chunk_mul[p] = host_powmod_u64(dst[4ULL + 254ULL], 256ULL, m);
    }
}

void launch_reduce_challenge8_mont_pair_raw(const uint64_t* d_a, uint64_t na, const uint64_t* d_b,
                                            uint64_t nb, const uint64_t* d_meta,
                                            uint64_t num_chunks, uint64_t* d_partials,
                                            cudaStream_t stream) {
    if (num_chunks == 0ULL) {
        return;
    }
    const uint32_t gy = static_cast<uint32_t>(std::min<uint64_t>(num_chunks, 65535ULL));
    const dim3 grid(8U, gy, 2U);
    k_reduce_challenge8_mont_pair<<<grid, kBlockElems, 0, stream>>>(d_a, na, d_b, nb, d_meta,
                                                                    num_chunks, d_partials);
    ck_c0(cudaGetLastError(), "k_reduce_challenge8_mont_pair raw");
}

} // namespace fib::cuda3p
