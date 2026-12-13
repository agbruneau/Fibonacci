#include "stream_cuda_ops.hpp"

#include <algorithm>
#include <cuda_runtime.h>
#include <vector>

namespace fib::cuda {

namespace {

using fib::common::SciTermResult;
using fib::common::detail::Q192;
using fib::common::detail::SciFloat;
using fib::common::detail::SciU128;

[[nodiscard]] bool check_cuda_sci(cudaError_t err, const char* what, std::ostream& err_out) {
    if (err == cudaSuccess) {
        return true;
    }
    err_out << "fibcpugpu-cuda: " << what << ": " << cudaGetErrorString(err) << "\n";
    return false;
}

struct AnchorU128 {
    __uint128_t y_cur = 0U;
    __uint128_t y_nxt = 0U;
    uint64_t e_base = 0ULL;
};

struct AnchorQ192 {
    Q192 y_cur{};
    Q192 y_nxt{};
    uint64_t e_base = 0ULL;
};

__device__ __noinline__ AnchorU128 init_anchor_q64(uint64_t k, int precision,
                                                   uint64_t p10) noexcept {
    common::detail::ScaledAnchorW<4> sa = common::detail::resolve_bigfloat_scaled_w<4>(k, precision);
    common::detail::FixedWords3 fw_cur = common::detail::sfw_to_fixed_words(sa.fk, 64);
    common::detail::FixedWords3 fw_nxt = common::detail::sfw_to_fixed_words(sa.fk1, 64);
    __uint128_t y_cur = (static_cast<__uint128_t>(fw_cur.w[1]) << 64U) | fw_cur.w[0];
    __uint128_t y_nxt = (static_cast<__uint128_t>(fw_nxt.w[1]) << 64U) | fw_nxt.w[0];
    uint64_t e_base = sa.e10;

    while (static_cast<uint64_t>(y_cur >> 64) >= p10) {
        y_cur = (precision <= 14) ? common::detail::div10_round_u128_p14(y_cur)
                                  : common::detail::div10_round_u128(y_cur);
        y_nxt = (precision <= 14) ? common::detail::div10_round_u128_p14(y_nxt)
                                  : common::detail::div10_round_u128(y_nxt);
        ++e_base;
    }
    return {y_cur, y_nxt, e_base};
}

__device__ __noinline__ AnchorQ192 init_anchor_q192(uint64_t k, int precision,
                                                    SciU128 p10_hi) noexcept {
    common::detail::ScaledAnchorW<4> sa = common::detail::resolve_bigfloat_scaled_w<4>(k, precision);
    common::detail::FixedWords3 fw_cur = common::detail::sfw_to_fixed_words(sa.fk, 76);
    common::detail::FixedWords3 fw_nxt = common::detail::sfw_to_fixed_words(sa.fk1, 76);

    AnchorQ192 anch{};
    anch.e_base = sa.e10;
    anch.y_cur.w[0] = fw_cur.w[0];
    anch.y_cur.w[1] = fw_cur.w[1];
    anch.y_cur.w[2] = fw_cur.w[2];
    anch.y_nxt.w[0] = fw_nxt.w[0];
    anch.y_nxt.w[1] = fw_nxt.w[1];
    anch.y_nxt.w[2] = fw_nxt.w[2];

    while (common::detail::sci_u128_cmp(common::detail::q192_int_part(anch.y_cur), p10_hi) >= 0) {
        anch.y_cur = common::detail::div10_round_q192(anch.y_cur);
        anch.y_nxt = common::detail::div10_round_q192(anch.y_nxt);
        ++anch.e_base;
    }
    return anch;
}

struct SciStepMat {
    uint64_t a_lo = 0ULL;
    uint64_t a_hi = 0ULL;
    uint64_t b_lo = 0ULL;
    uint64_t b_hi = 0ULL;
    uint64_t c_lo = 0ULL;
    uint64_t c_hi = 0ULL;
};

[[nodiscard]] inline SciStepMat make_sci_step_mat(uint64_t span) noexcept {
    auto [fa, fb] = common::detail::sfw_fib_pair<4>(span - 1ULL);
    auto [fb2, fc] = common::detail::sfw_fib_pair<4>(span);
    (void)fb2;
    const common::detail::Pow10Entry* inv_tbl = common::detail::inv_pow10_table_2j();
    uint64_t d =
        common::detail::mulhi64(static_cast<uint64_t>(fc.exp2 - 1), common::kLog10TwoFrac64);
    common::detail::SciFloatW<4> inv_d = common::detail::sfw_pow10_bound<4>(inv_tbl, d, false);
    // Keep C < 5.0 so (y_cur, y_nxt) * Q^span never overflows uint64_t integer part even at P=18.
    for (int iter = 0; iter < 4; ++iter) {
        common::detail::SciFloatW<4> prod = common::detail::sfw_mul(fc, inv_d, false);
        if (prod.exp2 < 3) {
            common::detail::FixedWords3 fw = common::detail::sfw_to_fixed_words(prod, 64);
            if (fw.w[1] < 5ULL) {
                break;
            }
        }
        ++d;
        inv_d = common::detail::sfw_pow10_bound<4>(inv_tbl, d, false);
    }
    auto scale_q120 = [&](const common::detail::SciFloatW<4>& f) -> __uint128_t {
        common::detail::SciFloatW<4> p = common::detail::sfw_mul(f, inv_d, false);
        common::detail::FixedWords3 fw = common::detail::sfw_to_fixed_words(p, 120);
        return (static_cast<__uint128_t>(fw.w[1]) << 64U) | fw.w[0];
    };
    __uint128_t A = scale_q120(fa);
    __uint128_t B = scale_q120(fb);
    __uint128_t C = scale_q120(fc);
    return {static_cast<uint64_t>(A),       static_cast<uint64_t>(A >> 64),
            static_cast<uint64_t>(B),       static_cast<uint64_t>(B >> 64),
            static_cast<uint64_t>(C),       static_cast<uint64_t>(C >> 64)};
}

__device__ inline __uint128_t mul_u128_q120(__uint128_t x, __uint128_t y_q120) noexcept {
    uint64_t x0 = static_cast<uint64_t>(x);
    uint64_t x1 = static_cast<uint64_t>(x >> 64);
    uint64_t y0 = static_cast<uint64_t>(y_q120);
    uint64_t y1 = static_cast<uint64_t>(y_q120 >> 64);
    __uint128_t p00 = static_cast<__uint128_t>(x0) * y0;
    __uint128_t p01 = static_cast<__uint128_t>(x0) * y1;
    __uint128_t p10 = static_cast<__uint128_t>(x1) * y0;
    __uint128_t p11 = static_cast<__uint128_t>(x1) * y1;
    __uint128_t mid = (p00 >> 64) + static_cast<uint64_t>(p01) + static_cast<uint64_t>(p10);
    __uint128_t hi = (p01 >> 64) + (p10 >> 64) + (mid >> 64) + static_cast<uint64_t>(p11);
    __uint128_t top = p11 >> 64;
    uint64_t mid_lo = static_cast<uint64_t>(mid);
    return (top << 72U) + (hi << 8U) + (mid_lo >> 56U);
}

__device__ inline void reduce_sci_digest_block(uint64_t lx, uint64_t ls, uint64_t lmix,
                                               uint64_t lbf, unsigned long long* d_out) noexcept {
    unsigned int lane = threadIdx.x & 31U;
    unsigned int wid = threadIdx.x >> 5U;
    for (int offset = 16; offset > 0; offset >>= 1) {
        lx ^= __shfl_xor_sync(0xffffffffU, lx, offset);
        ls += __shfl_xor_sync(0xffffffffU, ls, offset);
        lmix ^= __shfl_xor_sync(0xffffffffU, lmix, offset);
        lbf += __shfl_xor_sync(0xffffffffU, lbf, offset);
    }
    __shared__ uint64_t s_xor[32];
    __shared__ uint64_t s_sum[32];
    __shared__ uint64_t s_mix[32];
    __shared__ uint64_t s_bf[32];
    if (lane == 0U) {
        s_xor[wid] = lx;
        s_sum[wid] = ls;
        s_mix[wid] = lmix;
        s_bf[wid] = lbf;
    }
    __syncthreads();
    unsigned int num_warps = (blockDim.x + 31U) >> 5U;
    if (wid == 0U) {
        uint64_t bx = (lane < num_warps) ? s_xor[lane] : 0ULL;
        uint64_t bs = (lane < num_warps) ? s_sum[lane] : 0ULL;
        uint64_t bmix = (lane < num_warps) ? s_mix[lane] : 0ULL;
        uint64_t bbf = (lane < num_warps) ? s_bf[lane] : 0ULL;
        for (int offset = 16; offset > 0; offset >>= 1) {
            bx ^= __shfl_xor_sync(0xffffffffU, bx, offset);
            bs += __shfl_xor_sync(0xffffffffU, bs, offset);
            bmix ^= __shfl_xor_sync(0xffffffffU, bmix, offset);
            bbf += __shfl_xor_sync(0xffffffffU, bbf, offset);
        }
        if (lane == 0U) {
            atomicXor(d_out + 0, static_cast<unsigned long long>(bx));
            atomicAdd(d_out + 1, static_cast<unsigned long long>(bs));
            atomicXor(d_out + 2, static_cast<unsigned long long>(bmix));
            if (bbf != 0ULL) {
                atomicAdd(d_out + 3, static_cast<unsigned long long>(bbf));
            }
        }
    }
}

} // namespace

template <bool EnableForced, bool FastP14>
__global__ void kernel_sci_dec_u128(uint64_t start, uint64_t count, int precision,
                                    uint64_t forced_mod, uint64_t forced_target,
                                    unsigned long long* d_out, unsigned long long* d_last) {
    uint64_t block_base = static_cast<uint64_t>(blockIdx.x) * blockDim.x;
    if (block_base >= count) {
        return;
    }
    uint64_t tid = block_base + threadIdx.x;
    uint64_t total_threads = static_cast<uint64_t>(gridDim.x) * blockDim.x;
    uint64_t active_threads = (count < total_threads) ? count : total_threads;

    uint64_t lx = 0ULL;
    uint64_t ls = 0ULL;
    uint64_t lmix = 0ULL;
    uint64_t lbf = 0ULL;

    if (tid < active_threads) {
        const SciU128* p10_tbl = common::detail::pow10_u128_table();
        const uint64_t p10 = p10_tbl[precision].lo;
        const uint64_t p10m1 = p10_tbl[precision - 1].lo;

        uint64_t base_chunk = count / active_threads;
        uint64_t rem = count % active_threads;
        uint64_t offset = tid * base_chunk + (tid < rem ? tid : rem);
        uint64_t len = base_chunk + (tid < rem ? 1ULL : 0ULL);

        uint64_t last_q_lo = 0ULL;
        uint64_t last_e_out = 0ULL;

        for (uint64_t off = 0ULL; off < len;) {
            uint64_t k = start + offset + off;
            uint64_t sub = len - off;
            if (sub > common::kSciAnchorInterval) {
                sub = common::kSciAnchorInterval;
            }
            AnchorU128 anch = init_anchor_q64(k, precision, p10);
            __uint128_t y_cur = anch.y_cur;
            __uint128_t y_nxt = anch.y_nxt;
            uint64_t e_base = anch.e_base;

            for (uint64_t i = 0ULL; i < sub; ++i, ++k) {
                uint64_t int_part = static_cast<uint64_t>(y_cur >> 64);
                uint64_t frac = static_cast<uint64_t>(y_cur);
                bool near_half = common::detail::near_half_q64(frac);
                bool force_tb = false;
                if constexpr (EnableForced) {
                    force_tb = ((forced_mod != 0ULL) && ((k % forced_mod) == 0ULL)) ||
                               (k == forced_target);
                }

                uint64_t q_lo = 0ULL;
                uint64_t e_out = e_base;
                if (near_half || force_tb) {
                    ++lbf;
                    SciTermResult tb = common::tiebreak_bf512(k, precision);
                    q_lo = tb.q.lo;
                    e_out = tb.e10;
                } else {
                    uint64_t q = int_part + ((frac >> 63U) & 1ULL);
                    if (q >= p10) {
                        q = p10m1;
                        ++e_out;
                    }
                    q_lo = q;
                }

                last_q_lo = q_lo;
                last_e_out = e_out;
                uint64_t val = common::digest_val_from_sci({0ULL, q_lo}, e_out, precision);
                lx ^= val;
                ls += val;
                lmix ^= common::splitmix64(k ^ common::splitmix64(val));

                __uint128_t y_sum = y_cur + y_nxt;
                y_cur = y_nxt;
                y_nxt = y_sum;
                if (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                    if constexpr (FastP14) {
                        y_cur = common::detail::div10_round_u128_p14(y_cur);
                        y_nxt = common::detail::div10_round_u128_p14(y_nxt);
                    } else {
                        y_cur = common::detail::div10_round_u128(y_cur);
                        y_nxt = common::detail::div10_round_u128(y_nxt);
                    }
                    ++e_base;
                }
            }
            off += sub;
        }

        if (tid + 1ULL == active_threads) {
            d_last[0] = static_cast<unsigned long long>(last_q_lo);
            d_last[1] = 0ULL;
            d_last[2] = static_cast<unsigned long long>(last_e_out);
        }
    }

    reduce_sci_digest_block(lx, ls, lmix, lbf, d_out);
}

template <bool EnableForced>
__global__ void kernel_sci_dec_u192(uint64_t start, uint64_t count, int precision,
                                    uint64_t forced_mod, uint64_t forced_target,
                                    unsigned long long* d_out, unsigned long long* d_last) {
    uint64_t block_base = static_cast<uint64_t>(blockIdx.x) * blockDim.x;
    if (block_base >= count) {
        return;
    }
    uint64_t tid = block_base + threadIdx.x;
    uint64_t total_threads = static_cast<uint64_t>(gridDim.x) * blockDim.x;
    uint64_t active_threads = (count < total_threads) ? count : total_threads;

    uint64_t lx = 0ULL;
    uint64_t ls = 0ULL;
    uint64_t lmix = 0ULL;
    uint64_t lbf = 0ULL;

    if (tid < active_threads) {
        const SciU128* p10_tbl = common::detail::pow10_u128_table();
        const SciU128 p10_hi = p10_tbl[precision];
        const SciU128 p10_lo = p10_tbl[precision - 1];

        uint64_t base_chunk = count / active_threads;
        uint64_t rem = count % active_threads;
        uint64_t offset = tid * base_chunk + (tid < rem ? tid : rem);
        uint64_t len = base_chunk + (tid < rem ? 1ULL : 0ULL);

        SciU128 last_q{};
        uint64_t last_e_out = 0ULL;

        for (uint64_t off = 0ULL; off < len;) {
            uint64_t k = start + offset + off;
            uint64_t sub = len - off;
            if (sub > common::kSciAnchorInterval) {
                sub = common::kSciAnchorInterval;
            }
            AnchorQ192 anch = init_anchor_q192(k, precision, p10_hi);
            Q192 y_cur = anch.y_cur;
            Q192 y_nxt = anch.y_nxt;
            uint64_t e_base = anch.e_base;

            for (uint64_t i = 0ULL; i < sub; ++i, ++k) {
                SciU128 int_part = common::detail::q192_int_part(y_cur);
                uint64_t f_hi = y_cur.w[1] & 0x0fffULL;
                uint64_t f_lo = y_cur.w[0];
                bool near_half = false;
                if (f_hi == 0x800ULL) {
                    near_half = (f_lo <= common::kQ116EBound);
                } else if (f_hi == 0x7ffULL) {
                    near_half = (f_lo >= (UINT64_MAX - common::kQ116EBound + 1ULL));
                }
                bool force_tb = false;
                if constexpr (EnableForced) {
                    force_tb = ((forced_mod != 0ULL) && ((k % forced_mod) == 0ULL)) ||
                               (k == forced_target);
                }

                SciU128 q_out{};
                uint64_t e_out = e_base;
                if (near_half || force_tb) {
                    ++lbf;
                    SciTermResult tb = common::tiebreak_bf512(k, precision);
                    q_out = tb.q;
                    e_out = tb.e10;
                } else {
                    bool round_up = (f_hi >= 0x800ULL);
                    q_out = round_up ? common::detail::sci_u128_add(int_part, {0ULL, 1ULL})
                                     : int_part;
                    if (common::detail::sci_u128_cmp(q_out, p10_hi) >= 0) {
                        q_out = p10_lo;
                        ++e_out;
                    }
                }

                last_q = q_out;
                last_e_out = e_out;
                uint64_t val = common::digest_val_from_sci(q_out, e_out, precision);
                lx ^= val;
                ls += val;
                lmix ^= common::splitmix64(k ^ common::splitmix64(val));

                Q192 y_sum = common::detail::q192_add(y_cur, y_nxt);
                y_cur = y_nxt;
                y_nxt = y_sum;
                if (common::detail::sci_u128_cmp(common::detail::q192_int_part(y_cur), p10_hi) >=
                    0) {
                    y_cur = common::detail::div10_round_q192(y_cur);
                    y_nxt = common::detail::div10_round_q192(y_nxt);
                    ++e_base;
                }
            }
            off += sub;
        }

        if (tid + 1ULL == active_threads) {
            d_last[0] = static_cast<unsigned long long>(last_q.lo);
            d_last[1] = static_cast<unsigned long long>(last_q.hi);
            d_last[2] = static_cast<unsigned long long>(last_e_out);
        }
    }

    reduce_sci_digest_block(lx, ls, lmix, lbf, d_out);
}

// Coalesced 32x33 shared-memory transpose kernel (`WarpsPerBlk` in {2, 4}):
// - Mode WriteFullTuple == false (`WarpsPerBlk = 2`, 64 threads, 16,896B smem): writes coalesced
//   `uint64_t q_lo[count]` via 128-bit `ulonglong2` stores with deferred tie-break masks.
// - Mode WriteFullTuple == true  (`WarpsPerBlk = 4`, 128 threads, 33,792B smem): writes coalesced
//   `q_lo`, `(q_hi for P >= 19)`, and `e_out`.
template <int WarpsPerBlk, bool WriteFullTuple, bool UseU192, bool EnableForced, bool FastP14,
          uint64_t FixedM, int SubTiles = 1>
__global__ void kernel_sci_blockadd_smem_transpose(
    uint64_t start, uint64_t count, int precision, uint64_t forced_mod, SciStepMat step_mat,
    uint64_t* d_q_lo, uint64_t* d_q_hi, uint64_t* d_e_out, unsigned long long* d_bf512_count) {
    __shared__ uint64_t smem[WarpsPerBlk][32][33];

    unsigned int warp_in_blk = threadIdx.x >> 5U;
    unsigned int lane = threadIdx.x & 31U;
    uint64_t global_warp =
        static_cast<uint64_t>(blockIdx.x) * WarpsPerBlk + warp_in_blk;
    uint64_t total_warps = static_cast<uint64_t>(gridDim.x) * WarpsPerBlk;

    constexpr uint64_t kSubSpan = 32ULL * FixedM;
    constexpr uint64_t kWarpSpan = kSubSpan * static_cast<uint64_t>(SubTiles);
    uint64_t num_warp_tiles = (count + kWarpSpan - 1ULL) / kWarpSpan;
    uint64_t local_bf512 = 0ULL;

    const SciU128* p10_tbl = common::detail::pow10_u128_table();
    const SciU128 p10_hi = p10_tbl[precision];
    const SciU128 p10_lo = p10_tbl[precision - 1];
    const uint64_t p10 = p10_hi.lo;
    const uint64_t p10m1 = p10_lo.lo;
    const __uint128_t step_a =
        (static_cast<__uint128_t>(step_mat.a_hi) << 64U) | step_mat.a_lo;
    const __uint128_t step_b =
        (static_cast<__uint128_t>(step_mat.b_hi) << 64U) | step_mat.b_lo;
    const __uint128_t step_c =
        (static_cast<__uint128_t>(step_mat.c_hi) << 64U) | step_mat.c_lo;

    for (uint64_t tile = global_warp; tile < num_warp_tiles; tile += total_warps) {
        uint64_t outer_base = tile * kWarpSpan;
        uint64_t thread_base = outer_base + static_cast<uint64_t>(lane) * FixedM;
        uint64_t k = start + thread_base;

        if constexpr (!UseU192) {
            AnchorU128 anch{};
            if (thread_base < count) {
                anch = init_anchor_q64(k, precision, p10);
            }
            __uint128_t y_cur = anch.y_cur;
            __uint128_t y_nxt = anch.y_nxt;
            uint64_t e_base = anch.e_base;

            if constexpr (!WriteFullTuple) {
                constexpr uint64_t kBatches = FixedM >> 5U;
#pragma unroll 1
                for (int st = 0; st < SubTiles; ++st) {
                    uint64_t warp_base = outer_base + static_cast<uint64_t>(st) * kSubSpan;
                    if (warp_base >= count) {
                        break;
                    }
                    uint64_t sub_thread_base = warp_base + static_cast<uint64_t>(lane) * FixedM;
                    bool is_full = (warp_base + kSubSpan <= count);
                    if (is_full) {
#pragma unroll 1
                        for (uint64_t b = 0ULL; b < kBatches; ++b) {
                            uint32_t tb_mask = 0U;
#pragma unroll 1
                            for (unsigned int t = 0U; t < 32U; ++t) {
                                uint64_t int_part = static_cast<uint64_t>(y_cur >> 64);
                                uint64_t frac = static_cast<uint64_t>(y_cur);
                                bool force_tb = false;
                                if constexpr (EnableForced) {
                                    force_tb =
                                        (forced_mod != 0ULL) && (((k + t) % forced_mod) == 0ULL);
                                }
                                if (common::detail::near_half_q64(frac) || force_tb) {
                                    tb_mask |= (1U << t);
                                }
                                uint64_t q = int_part + ((frac >> 63U) & 1ULL);
                                if (q >= p10) {
                                    q = p10m1;
                                }
                                smem[warp_in_blk][lane][t] = q;
                                __uint128_t y_sum = y_cur + y_nxt;
                                y_cur = y_nxt;
                                y_nxt = y_sum;
                                if (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                                    if constexpr (FastP14) {
                                        y_cur = common::detail::div10_round_u128_p14(y_cur);
                                        y_nxt = common::detail::div10_round_u128_p14(y_nxt);
                                    } else {
                                        y_cur = common::detail::div10_round_u128(y_cur);
                                        y_nxt = common::detail::div10_round_u128(y_nxt);
                                    }
                                }
                            }
                            if (tb_mask != 0U) {
                                uint32_t m = tb_mask;
                                while (m != 0U) {
                                    unsigned int bit =
                                        static_cast<unsigned int>(__ffs(static_cast<int>(m)) - 1);
                                    m &= (m - 1U);
                                    ++local_bf512;
                                    SciTermResult tb = common::tiebreak_bf512(k + bit, precision);
                                    smem[warp_in_blk][lane][bit] = tb.q.lo;
                                }
                            }
                            k += 32ULL;
                            __syncwarp();
#pragma unroll
                            for (uint64_t src = 0ULL; src < 32ULL; src += 2ULL) {
                                unsigned int row = static_cast<unsigned int>(src) + (lane >> 4U);
                                unsigned int col2 = (lane & 15U) * 2U;
                                ulonglong2 v{smem[warp_in_blk][row][col2],
                                             smem[warp_in_blk][row][col2 + 1U]};
                                uint64_t dst_idx = warp_base +
                                                   static_cast<uint64_t>(row) * FixedM +
                                                   (b << 5U) + col2;
                                *reinterpret_cast<ulonglong2*>(d_q_lo + dst_idx) = v;
                            }
                            __syncwarp();
                        }
                    } else {
                        for (uint64_t b = 0ULL; b < kBatches; ++b) {
                            for (unsigned int t = 0U; t < 32U; ++t) {
                                uint64_t cur_idx = sub_thread_base + (b << 5U) + t;
                                uint64_t q_lo = 0ULL;
                                if (cur_idx < count) {
                                    uint64_t int_part = static_cast<uint64_t>(y_cur >> 64);
                                    uint64_t frac = static_cast<uint64_t>(y_cur);
                                    bool force_tb = false;
                                    if constexpr (EnableForced) {
                                        force_tb = (forced_mod != 0ULL) &&
                                                   (((k + t) % forced_mod) == 0ULL);
                                    }
                                    if (common::detail::near_half_q64(frac) || force_tb) {
                                        ++local_bf512;
                                        SciTermResult tb =
                                            common::tiebreak_bf512(k + t, precision);
                                        q_lo = tb.q.lo;
                                    } else {
                                        uint64_t q = int_part + ((frac >> 63U) & 1ULL);
                                        if (q >= p10) {
                                            q = p10m1;
                                        }
                                        q_lo = q;
                                    }
                                    __uint128_t y_sum = y_cur + y_nxt;
                                    y_cur = y_nxt;
                                    y_nxt = y_sum;
                                    if (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                                        y_cur = FastP14
                                                    ? common::detail::div10_round_u128_p14(y_cur)
                                                    : common::detail::div10_round_u128(y_cur);
                                        y_nxt = FastP14
                                                    ? common::detail::div10_round_u128_p14(y_nxt)
                                                    : common::detail::div10_round_u128(y_nxt);
                                    }
                                }
                                smem[warp_in_blk][lane][t] = q_lo;
                            }
                            k += 32ULL;
                            __syncwarp();
                            for (uint64_t src = 0ULL; src < 32ULL; ++src) {
                                uint64_t dst_idx = warp_base + src * FixedM + (b << 5U) + lane;
                                if (dst_idx < count) {
                                    d_q_lo[dst_idx] = smem[warp_in_blk][src][lane];
                                }
                            }
                            __syncwarp();
                        }
                    }
                    if constexpr (SubTiles > 1) {
                        if (st + 1 < SubTiles) {
                            __uint128_t nc =
                                mul_u128_q120(y_cur, step_a) + mul_u128_q120(y_nxt, step_b);
                            __uint128_t nn =
                                mul_u128_q120(y_cur, step_b) + mul_u128_q120(y_nxt, step_c);
                            y_cur = nc;
                            y_nxt = nn;
                            for (int s = 0; s < 4 && static_cast<uint64_t>(y_cur >> 64) < p10m1;
                                 ++s) {
                                y_cur *= 10ULL;
                                y_nxt *= 10ULL;
                            }
                            for (int s = 0; s < 4 && static_cast<uint64_t>(y_cur >> 64) >= p10;
                                 ++s) {
                                y_cur = FastP14 ? common::detail::div10_round_u128_p14(y_cur)
                                                : common::detail::div10_round_u128(y_cur);
                                y_nxt = FastP14 ? common::detail::div10_round_u128_p14(y_nxt)
                                                : common::detail::div10_round_u128(y_nxt);
                            }
                            k += kSubSpan - FixedM;
                        }
                    }
                }
            } else {
                uint64_t warp_base = outer_base;
                constexpr uint64_t kBatches = FixedM >> 3U;
                for (uint64_t b = 0ULL; b < kBatches; ++b) {
                    for (unsigned int t = 0U; t < 8U; ++t) {
                        uint64_t cur_idx = thread_base + (b << 3U) + t;
                        uint64_t q_lo = 0ULL;
                        uint64_t e_out = 0ULL;
                        if (cur_idx < count) {
                            uint64_t int_part = static_cast<uint64_t>(y_cur >> 64);
                            uint64_t frac = static_cast<uint64_t>(y_cur);
                            bool force_tb = false;
                            if constexpr (EnableForced) {
                                force_tb =
                                    (forced_mod != 0ULL) && (((k + t) % forced_mod) == 0ULL);
                            }
                            e_out = e_base;
                            if (common::detail::near_half_q64(frac) || force_tb) {
                                ++local_bf512;
                                SciTermResult tb = common::tiebreak_bf512(k + t, precision);
                                q_lo = tb.q.lo;
                                e_out = tb.e10;
                            } else {
                                uint64_t q = int_part + ((frac >> 63U) & 1ULL);
                                if (q >= p10) {
                                    q = p10m1;
                                    ++e_out;
                                }
                                q_lo = q;
                            }
                            __uint128_t y_sum = y_cur + y_nxt;
                            y_cur = y_nxt;
                            y_nxt = y_sum;
                            if (static_cast<uint64_t>(y_cur >> 64) >= p10) {
                                y_cur = FastP14 ? common::detail::div10_round_u128_p14(y_cur)
                                                : common::detail::div10_round_u128(y_cur);
                                y_nxt = FastP14 ? common::detail::div10_round_u128_p14(y_nxt)
                                                : common::detail::div10_round_u128(y_nxt);
                                ++e_base;
                            }
                        }
                        smem[warp_in_blk][lane][t] = q_lo;
                        smem[warp_in_blk][lane][8U + t] = e_out;
                    }
                    k += 8ULL;
                    __syncwarp();
                    unsigned int sub_t = lane & 7U;
                    for (uint64_t src = 0ULL; src < 32ULL; ++src) {
                        uint64_t dst_idx = warp_base + src * FixedM + (b << 3U) + sub_t;
                        if (dst_idx < count) {
                            if (lane < 8U) {
                                d_q_lo[dst_idx] = smem[warp_in_blk][src][sub_t];
                            } else if (lane < 16U) {
                                d_e_out[dst_idx] = smem[warp_in_blk][src][8U + sub_t];
                            }
                        }
                    }
                    __syncwarp();
                }
            }
        } else {
            uint64_t warp_base = outer_base;
            AnchorQ192 anch{};
            if (thread_base < count) {
                anch = init_anchor_q192(k, precision, p10_hi);
            }
            Q192 y_cur = anch.y_cur;
            Q192 y_nxt = anch.y_nxt;
            uint64_t e_base = anch.e_base;

            constexpr uint64_t kBatches = FixedM >> 3U;
            for (uint64_t b = 0ULL; b < kBatches; ++b) {
                for (unsigned int t = 0U; t < 8U; ++t) {
                    uint64_t cur_idx = thread_base + (b << 3U) + t;
                    SciU128 q_out{};
                    uint64_t e_out = 0ULL;
                    if (cur_idx < count) {
                        SciU128 int_part = common::detail::q192_int_part(y_cur);
                        uint64_t f_hi = y_cur.w[1] & 0x0fffULL;
                        uint64_t f_lo = y_cur.w[0];
                        bool near_half = false;
                        if (f_hi == 0x800ULL) {
                            near_half = (f_lo <= common::kQ116EBound);
                        } else if (f_hi == 0x7ffULL) {
                            near_half = (f_lo >= (UINT64_MAX - common::kQ116EBound + 1ULL));
                        }
                        bool force_tb = false;
                        if constexpr (EnableForced) {
                            force_tb = (forced_mod != 0ULL) && (((k + t) % forced_mod) == 0ULL);
                        }
                        e_out = e_base;
                        if (near_half || force_tb) {
                            ++local_bf512;
                            SciTermResult tb = common::tiebreak_bf512(k + t, precision);
                            q_out = tb.q;
                            e_out = tb.e10;
                        } else {
                            bool round_up = (f_hi >= 0x800ULL);
                            q_out = round_up ? common::detail::sci_u128_add(int_part, {0ULL, 1ULL})
                                             : int_part;
                            if (common::detail::sci_u128_cmp(q_out, p10_hi) >= 0) {
                                q_out = p10_lo;
                                ++e_out;
                            }
                        }
                        Q192 y_sum = common::detail::q192_add(y_cur, y_nxt);
                        y_cur = y_nxt;
                        y_nxt = y_sum;
                        if (common::detail::sci_u128_cmp(common::detail::q192_int_part(y_cur),
                                                         p10_hi) >= 0) {
                            y_cur = common::detail::div10_round_q192(y_cur);
                            y_nxt = common::detail::div10_round_q192(y_nxt);
                            ++e_base;
                        }
                    }
                    smem[warp_in_blk][lane][t] = q_out.lo;
                    smem[warp_in_blk][lane][8U + t] = q_out.hi;
                    smem[warp_in_blk][lane][16U + t] = e_out;
                }
                k += 8ULL;
                __syncwarp();
                unsigned int sub_t = lane & 7U;
                for (uint64_t src = 0ULL; src < 32ULL; ++src) {
                    uint64_t dst_idx = warp_base + src * FixedM + (b << 3U) + sub_t;
                    if (dst_idx < count) {
                        if (lane < 8U) {
                            d_q_lo[dst_idx] = smem[warp_in_blk][src][sub_t];
                        } else if (lane < 16U && d_q_hi != nullptr) {
                            d_q_hi[dst_idx] = smem[warp_in_blk][src][8U + sub_t];
                        } else if (lane < 24U && d_e_out != nullptr) {
                            d_e_out[dst_idx] = smem[warp_in_blk][src][16U + sub_t];
                        }
                    }
                }
                __syncwarp();
            }
        }
    }

    if (d_bf512_count != nullptr) {
        for (int offset = 16; offset > 0; offset >>= 1) {
            local_bf512 += __shfl_xor_sync(0xffffffffU, local_bf512, offset);
        }
        if (lane == 0U && local_bf512 != 0ULL) {
            atomicAdd(d_bf512_count, static_cast<unsigned long long>(local_bf512));
        }
    }
}

bool run_cuda_sci_digest(uint64_t start, uint64_t end, int precision, int grid, int block,
                         uint64_t forced_bf512_modulus, uint64_t forced_bf512_target,
                         CudaDigestResult& out, std::ostream& err) {
    out = CudaDigestResult{};
    if (start > end || precision < 1 || precision > 34 || end > common::kMaxSciStreamN) {
        err << "fibcpugpu-cuda: invalid sci-stream bounds or precision\n";
        return false;
    }

    common::SciStreamStats prefix_st{};
    if (start <= 250ULL) {
        uint64_t p_end = std::min<uint64_t>(end, 250ULL);
        bool ok_p = common::run_sci_stream_slice(
            start, p_end, precision, prefix_st,
            [](uint64_t /*k*/, SciU128 /*q*/, uint64_t /*e_out*/) -> bool { return true; },
            forced_bf512_modulus);
        if (!ok_p) {
            err << "fibcpugpu-cuda: prefix sci-stream failed\n";
            return false;
        }
    }

    if (end <= 250ULL) {
        out.digest = prefix_st.digest;
        out.bf512_count = prefix_st.bf512_fallbacks;
        out.last_q = prefix_st.last_q;
        out.last_e10 = prefix_st.last_e10;
        out.kernel_ms = 0.0;
        return true;
    }

    uint64_t gpu_start = std::max<uint64_t>(start, 251ULL);
    uint64_t gpu_count = (end - gpu_start) + 1ULL;

    if (!init_cuda_device(err)) {
        return false;
    }

    unsigned long long* d_out = nullptr;
    unsigned long long* d_last = nullptr;
    if (!check_cuda_sci(cudaMalloc(&d_out, 4ULL * sizeof(unsigned long long)), "cudaMalloc d_out",
                        err) ||
        !check_cuda_sci(cudaMalloc(&d_last, 3ULL * sizeof(unsigned long long)), "cudaMalloc d_last",
                        err)) {
        if (d_out != nullptr) {
            (void)cudaFree(d_out);
        }
        return false;
    }

    bool ok =
        check_cuda_sci(cudaMemset(d_out, 0, 4ULL * sizeof(unsigned long long)), "cudaMemset d_out",
                       err) &&
        check_cuda_sci(cudaMemset(d_last, 0, 3ULL * sizeof(unsigned long long)),
                       "cudaMemset d_last", err);

    cudaEvent_t ev_start = nullptr, ev_stop = nullptr;
    if (ok) {
        ok = check_cuda_sci(cudaEventCreate(&ev_start), "cudaEventCreate start", err) &&
             check_cuda_sci(cudaEventCreate(&ev_stop), "cudaEventCreate stop", err);
    }
    if (ok) {
        ok = check_cuda_sci(cudaEventRecord(ev_start), "cudaEventRecord start", err);
    }

    const bool use_forced = (forced_bf512_modulus != 0ULL) || (forced_bf512_target != UINT64_MAX);
    if (ok) {
        if (precision <= 14) {
            if (use_forced) {
                kernel_sci_dec_u128<true, true><<<grid, block>>>(
                    gpu_start, gpu_count, precision, forced_bf512_modulus, forced_bf512_target,
                    d_out, d_last);
            } else {
                kernel_sci_dec_u128<false, true><<<grid, block>>>(
                    gpu_start, gpu_count, precision, 0ULL, UINT64_MAX, d_out, d_last);
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_dec_u128", err);
        } else if (precision <= 18) {
            if (use_forced) {
                kernel_sci_dec_u128<true, false><<<grid, block>>>(
                    gpu_start, gpu_count, precision, forced_bf512_modulus, forced_bf512_target,
                    d_out, d_last);
            } else {
                kernel_sci_dec_u128<false, false><<<grid, block>>>(
                    gpu_start, gpu_count, precision, 0ULL, UINT64_MAX, d_out, d_last);
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_dec_u128", err);
        } else {
            if (use_forced) {
                kernel_sci_dec_u192<true><<<grid, block>>>(gpu_start, gpu_count, precision,
                                                           forced_bf512_modulus,
                                                           forced_bf512_target, d_out, d_last);
            } else {
                kernel_sci_dec_u192<false><<<grid, block>>>(gpu_start, gpu_count, precision, 0ULL,
                                                            UINT64_MAX, d_out, d_last);
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_dec_u192", err);
        }
    }

    unsigned long long host_out[4]{};
    unsigned long long host_last[3]{};
    if (ok) {
        ok = check_cuda_sci(cudaEventRecord(ev_stop), "cudaEventRecord stop", err) &&
             check_cuda_sci(cudaEventSynchronize(ev_stop), "cudaEventSynchronize stop", err) &&
             check_cuda_sci(cudaMemcpy(host_out, d_out, sizeof(host_out), cudaMemcpyDeviceToHost),
                            "cudaMemcpy D2H sci out", err) &&
             check_cuda_sci(cudaMemcpy(host_last, d_last, sizeof(host_last), cudaMemcpyDeviceToHost),
                            "cudaMemcpy D2H sci last", err);
    }

    float ms = 0.0f;
    if (ok) {
        (void)cudaEventElapsedTime(&ms, ev_start, ev_stop);
    }
    if (ev_start != nullptr) {
        (void)cudaEventDestroy(ev_start);
    }
    if (ev_stop != nullptr) {
        (void)cudaEventDestroy(ev_stop);
    }
    (void)cudaFree(d_out);
    (void)cudaFree(d_last);

    if (!ok) {
        return false;
    }

    common::Digest3Hash gpu_d{};
    gpu_d.xor64 = static_cast<uint64_t>(host_out[0]);
    gpu_d.sum64 = static_cast<uint64_t>(host_out[1]);
    gpu_d.indexed_mix_xor64 = static_cast<uint64_t>(host_out[2]);
    prefix_st.digest.merge(gpu_d);

    out.digest = prefix_st.digest;
    out.bf512_count = prefix_st.bf512_fallbacks + static_cast<uint64_t>(host_out[3]);
    out.last_q = {static_cast<uint64_t>(host_last[1]), static_cast<uint64_t>(host_last[0])};
    out.last_e10 = static_cast<uint64_t>(host_last[2]);
    out.kernel_ms = static_cast<double>(ms);
    return true;
}

bool run_cuda_sci_smem_transpose_vram(
    uint64_t start, uint64_t count, int precision, uint64_t* d_q_lo, uint64_t* d_q_hi,
    uint64_t* d_e_out, uint64_t* d_bf512_count, int grid, uint64_t forced_bf512_modulus,
    double& out_kernel_ms, std::ostream& err) {
    if (count == 0ULL || precision < 1 || precision > 34 || start < 251ULL) {
        err << "fibcpugpu-cuda: invalid smem_transpose arguments\n";
        return false;
    }
    const bool write_full = (d_e_out != nullptr) || (d_q_hi != nullptr);
    const bool use_u192 = (precision >= 19);
    if (use_u192 && !write_full) {
        err << "fibcpugpu-cuda: U192 transpose requires d_e_out\n";
        return false;
    }
    const bool use_forced = (forced_bf512_modulus != 0ULL);
    const bool fast_p14 = (precision <= 14);
    unsigned long long* d_bf_ull = nullptr;
    cudaEvent_t ev_start = nullptr, ev_stop = nullptr;
    bool ok = true;
    if (d_bf512_count != nullptr) {
        ok = check_cuda_sci(cudaMalloc(&d_bf_ull, sizeof(unsigned long long)), "cudaMalloc d_bf_ull",
                            err) &&
             check_cuda_sci(cudaMemset(d_bf_ull, 0, sizeof(unsigned long long)),
                            "cudaMemset d_bf_ull", err);
    }
    if (ok) {
        ok = check_cuda_sci(cudaEventCreate(&ev_start), "cudaEventCreate start", err) &&
             check_cuda_sci(cudaEventCreate(&ev_stop), "cudaEventCreate stop", err);
    }
    if (ok) {
        ok = check_cuda_sci(cudaEventRecord(ev_start), "cudaEventRecord start", err);
    }
    if (ok) {
        if (!write_full) {
            constexpr int kBlockCompact = 64; // 2 warps -> 2 * 32 * 33 * 8 = 16,896 bytes smem
            auto launch_compact = [&](auto fixed_m_tag, auto sub_tiles_tag) {
                constexpr uint64_t kM = decltype(fixed_m_tag)::value;
                constexpr int kTiles = decltype(sub_tiles_tag)::value;
                SciStepMat step_mat = (kTiles > 1) ? make_sci_step_mat(31ULL * kM) : SciStepMat{};
                if (fast_p14) {
                    if (use_forced) {
                        kernel_sci_blockadd_smem_transpose<2, false, false, true, true, kM, kTiles>
                            <<<grid, kBlockCompact>>>(start, count, precision, forced_bf512_modulus,
                                                      step_mat, d_q_lo, nullptr, nullptr, d_bf_ull);
                    } else {
                        kernel_sci_blockadd_smem_transpose<2, false, false, false, true, kM,
                                                           kTiles>
                            <<<grid, kBlockCompact>>>(start, count, precision, 0ULL, step_mat,
                                                      d_q_lo, nullptr, nullptr, d_bf_ull);
                    }
                } else {
                    if (use_forced) {
                        kernel_sci_blockadd_smem_transpose<2, false, false, true, false, kM,
                                                           kTiles>
                            <<<grid, kBlockCompact>>>(start, count, precision, forced_bf512_modulus,
                                                      step_mat, d_q_lo, nullptr, nullptr, d_bf_ull);
                    } else {
                        kernel_sci_blockadd_smem_transpose<2, false, false, false, false, kM,
                                                           kTiles>
                            <<<grid, kBlockCompact>>>(start, count, precision, 0ULL, step_mat,
                                                      d_q_lo, nullptr, nullptr, d_bf_ull);
                    }
                }
            };
            if (count >= 4ULL * 1024ULL * 1024ULL) {
                launch_compact(std::integral_constant<uint64_t, 512ULL>{},
                               std::integral_constant<int, 8>{});
            } else if (count >= 65536ULL) {
                launch_compact(std::integral_constant<uint64_t, 1024ULL>{},
                               std::integral_constant<int, 1>{});
            } else {
                launch_compact(std::integral_constant<uint64_t, 32ULL>{},
                               std::integral_constant<int, 1>{});
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_blockadd_smem_transpose",
                                err);
        } else if (!use_u192) {
            constexpr int kBlockFull = 128; // 4 warps -> 4 * 32 * 33 * 8 = 33,792 bytes smem
            SciStepMat step_mat{};
            auto launch_full_u128 = [&](auto fixed_m_tag) {
                constexpr uint64_t kM = decltype(fixed_m_tag)::value;
                if (fast_p14) {
                    if (use_forced) {
                        kernel_sci_blockadd_smem_transpose<4, true, false, true, true, kM>
                            <<<grid, kBlockFull>>>(start, count, precision, forced_bf512_modulus,
                                                   step_mat, d_q_lo, nullptr, d_e_out, d_bf_ull);
                    } else {
                        kernel_sci_blockadd_smem_transpose<4, true, false, false, true, kM>
                            <<<grid, kBlockFull>>>(start, count, precision, 0ULL, step_mat, d_q_lo,
                                                   nullptr, d_e_out, d_bf_ull);
                    }
                } else {
                    if (use_forced) {
                        kernel_sci_blockadd_smem_transpose<4, true, false, true, false, kM>
                            <<<grid, kBlockFull>>>(start, count, precision, forced_bf512_modulus,
                                                   step_mat, d_q_lo, nullptr, d_e_out, d_bf_ull);
                    } else {
                        kernel_sci_blockadd_smem_transpose<4, true, false, false, false, kM>
                            <<<grid, kBlockFull>>>(start, count, precision, 0ULL, step_mat, d_q_lo,
                                                   nullptr, d_e_out, d_bf_ull);
                    }
                }
            };
            if (count >= 65536ULL) {
                launch_full_u128(std::integral_constant<uint64_t, 1024ULL>{});
            } else {
                launch_full_u128(std::integral_constant<uint64_t, 8ULL>{});
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_blockadd_smem_transpose",
                                err);
        } else {
            constexpr int kBlockFull = 128;
            SciStepMat step_mat{};
            auto launch_full_u192 = [&](auto fixed_m_tag) {
                constexpr uint64_t kM = decltype(fixed_m_tag)::value;
                if (use_forced) {
                    kernel_sci_blockadd_smem_transpose<4, true, true, true, false, kM>
                        <<<grid, kBlockFull>>>(start, count, precision, forced_bf512_modulus,
                                               step_mat, d_q_lo, d_q_hi, d_e_out, d_bf_ull);
                } else {
                    kernel_sci_blockadd_smem_transpose<4, true, true, false, false, kM>
                        <<<grid, kBlockFull>>>(start, count, precision, 0ULL, step_mat, d_q_lo,
                                               d_q_hi, d_e_out, d_bf_ull);
                }
            };
            if (count >= 65536ULL) {
                launch_full_u192(std::integral_constant<uint64_t, 1024ULL>{});
            } else {
                launch_full_u192(std::integral_constant<uint64_t, 8ULL>{});
            }
            ok = check_cuda_sci(cudaGetLastError(), "launch kernel_sci_blockadd_smem_transpose",
                                err);
        }
    }

    if (ok) {
        ok = check_cuda_sci(cudaEventRecord(ev_stop), "cudaEventRecord stop", err) &&
             check_cuda_sci(cudaEventSynchronize(ev_stop), "cudaEventSynchronize stop", err);
    }
    float ms = 0.0f;
    if (ok) {
        (void)cudaEventElapsedTime(&ms, ev_start, ev_stop);
        if (d_bf512_count != nullptr) {
            unsigned long long bf_val = 0ULL;
            ok = check_cuda_sci(
                cudaMemcpy(&bf_val, d_bf_ull, sizeof(bf_val), cudaMemcpyDeviceToHost),
                "cudaMemcpy D2H bf512_count", err);
            *d_bf512_count = static_cast<uint64_t>(bf_val);
        }
    }
    if (ev_start != nullptr) {
        (void)cudaEventDestroy(ev_start);
    }
    if (ev_stop != nullptr) {
        (void)cudaEventDestroy(ev_stop);
    }
    if (d_bf_ull != nullptr) {
        (void)cudaFree(d_bf_ull);
    }
    out_kernel_ms = static_cast<double>(ms);
    return ok;
}

} // namespace fib::cuda
