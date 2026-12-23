#include <cuda_runtime.h>

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <sstream>
#include <stdexcept>
#include <string>

#include "cuda_leaf_15smooth.cuh"

namespace titan::cuda {

namespace {

inline void cuda_check(cudaError_t err, const char* expr, const char* file, int line) {
    if (err != cudaSuccess) {
        std::ostringstream oss;
        oss << "CUDA error at " << file << ":" << line << " (" << expr
            << "): " << cudaGetErrorString(err);
        throw std::runtime_error(oss.str());
    }
}

#define CUDA_CHECK(expr) ::titan::cuda::cuda_check((expr), #expr, __FILE__, __LINE__)

inline constexpr size_t align_up_256(size_t n) noexcept {
    return (n + 255U) & ~size_t{255};
}

// ---------------------------------------------------------------------------
// PTX 64-bit modular arithmetic (zero register spill across sm_80..sm_120)
// ---------------------------------------------------------------------------

template <u64 P>
__device__ __forceinline__ u64 d_add_mod(u64 a, u64 b) {
    constexpr u64 EPS = 0ULL - P;
    u64 s;
    u64 d;
    u32 c;
    asm("add.cc.u64  %0, %3, %4;\n\t"
        "addc.u32    %2, 0, 0;\n\t"
        "add.cc.u64  %1, %0, %5;\n\t"
        "addc.u32    %2, %2, 0;"
        : "=l"(s), "=l"(d), "=r"(c)
        : "l"(a), "l"(b), "l"(EPS));
    return (c != 0U) ? d : s;
}

template <u64 P>
__device__ __forceinline__ u64 d_sub_mod(u64 a, u64 b) {
    constexpr u64 EPS = 0ULL - P;
    u64 d;
    u32 brw;
    asm("sub.cc.u64  %0, %2, %3;\n\t"
        "subc.u32    %1, 0, 0;"
        : "=l"(d), "=r"(brw)
        : "l"(a), "l"(b));
    if constexpr (P == titan::common::P1) {
        return d - static_cast<u64>(brw);
    } else {
        return (brw != 0U) ? (d - EPS) : d;
    }
}

__device__ __forceinline__ u64 d_mul_mod_p1(u64 a, u64 b) {
    u64 lo;
    u64 hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(lo), "=l"(hi)
        : "l"(a), "l"(b));

    const u64 hi_hi = hi >> 32U;
    u64 r1;
    u32 brw;
    asm("sub.cc.u64  %0, %2, %3;\n\t"
        "subc.u32    %1, 0, 0;"
        : "=l"(r1), "=r"(brw)
        : "l"(lo), "l"(hi_hi));
    r1 -= static_cast<u64>(brw);

    u64 t1;
    asm("mul.wide.u32 %0, %1, 0xffffffff;" : "=l"(t1) : "r"(static_cast<u32>(hi)));
    u64 sum;
    u64 sum_eps;
    u32 c;
    asm("add.cc.u64  %0, %3, %4;\n\t"
        "addc.u32    %2, 0, 0;\n\t"
        "add.cc.u64  %1, %0, %5;\n\t"
        "addc.u32    %2, %2, 0;"
        : "=l"(sum), "=l"(sum_eps), "=r"(c)
        : "l"(r1), "l"(t1), "l"(titan::common::EPS1));
    return (c != 0U) ? sum_eps : sum;
}

template <u64 P, u64 EPS, u64 NINV>
__device__ __forceinline__ u64 d_mul_mont_p23(u64 a, u64 b) {
    u64 t_lo;
    u64 t_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(t_lo), "=l"(t_hi)
        : "l"(a), "l"(b));

    const u64 m = t_lo * NINV;
    u64 u_lo;
    u64 u_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;"
        : "=l"(u_lo), "=l"(u_hi)
        : "l"(m), "l"(P));

    u64 z_lo;
    u32 c_128;
    asm("add.cc.u64  %2, %2, %3;\n\t"
        "addc.cc.u64 %0, %4, %5;\n\t"
        "addc.u32    %1, 0, 0;"
        : "=l"(z_lo), "=r"(c_128), "+l"(t_lo)
        : "l"(u_lo), "l"(t_hi), "l"(u_hi));

    if (c_128 != 0U) {
        z_lo += EPS;
    }
    return (z_lo >= P) ? (z_lo - P) : z_lo;
}

template <int PrimeIdx>
__device__ __forceinline__ u64 d_mul_domain(u64 a, u64 b) {
    if constexpr (PrimeIdx == 0) {
        return d_mul_mod_p1(a, b);
    } else if constexpr (PrimeIdx == 1) {
        return d_mul_mont_p23<titan::common::P2, titan::common::EPS2, titan::common::P2_NINV>(
            a, b);
    } else {
        return d_mul_mont_p23<titan::common::P3, titan::common::EPS3, titan::common::P3_NINV>(
            a, b);
    }
}

template <int PrimeIdx>
__device__ __forceinline__ u64 d_to_domain(u64 x) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    const u64 r = (x >= P) ? (x - P) : x;
    if constexpr (PrimeIdx == 0) {
        return r;
    } else if constexpr (PrimeIdx == 1) {
        return d_mul_mont_p23<titan::common::P2, titan::common::EPS2, titan::common::P2_NINV>(
            r, titan::common::P2_R2);
    } else {
        return d_mul_mont_p23<titan::common::P3, titan::common::EPS3, titan::common::P3_NINV>(
            r, titan::common::P3_R2);
    }
}

template <int PrimeIdx>
__device__ __forceinline__ u64 d_eval_root_pow(const RootPowTables* __restrict__ tbl, u32 exp) {
    u64 res = tbl->t0[exp & 255U];
    const u32 e1 = (exp >> 8U) & 255U;
    if (e1 != 0U) {
        res = d_mul_domain<PrimeIdx>(res, tbl->t1[e1]);
    }
    const u32 e2 = (exp >> 16U) & 255U;
    if (e2 != 0U) {
        res = d_mul_domain<PrimeIdx>(res, tbl->t2[e2]);
    }
    const u32 e3 = (exp >> 24U) & 255U;
    if (e3 != 0U) {
        res = d_mul_domain<PrimeIdx>(res, tbl->t3[e3]);
    }
    return res;
}

template <int PrimeIdx>
__device__ __forceinline__ u64 d_eval_root_pow16(const RootPowTables* __restrict__ tbl, u32 exp) {
    u64 res = tbl->t0[exp & 255U];
    const u32 e1 = (exp >> 8U) & 255U;
    if (e1 != 0U) {
        res = d_mul_domain<PrimeIdx>(res, tbl->t1[e1]);
    }
    return res;
}

template <int PrimeIdx>
__device__ __forceinline__ void d_dft3_winograd(u64 x0,
                                                u64 x1,
                                                u64 x2,
                                                u64& y0,
                                                u64& y1,
                                                u64& y2,
                                                u64 c3_1,
                                                u64 c3_2) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    const u64 t1 = d_add_mod<P>(x1, x2);
    const u64 t2 = d_sub_mod<P>(x1, x2);
    y0 = d_add_mod<P>(x0, t1);
    const u64 s = d_add_mod<P>(x0, d_mul_domain<PrimeIdx>(c3_1, t1));
    const u64 m2 = d_mul_domain<PrimeIdx>(c3_2, t2);
    y1 = d_add_mod<P>(s, m2);
    y2 = d_sub_mod<P>(s, m2);
}

template <int PrimeIdx>
__device__ __forceinline__ void d_dft5_winograd(u64 x0,
                                                u64 x1,
                                                u64 x2,
                                                u64 x3,
                                                u64 x4,
                                                u64& y0,
                                                u64& y1,
                                                u64& y2,
                                                u64& y3,
                                                u64& y4,
                                                u64 c5_1,
                                                u64 c5_2,
                                                u64 c5_3,
                                                u64 c5_4,
                                                u64 c5_5) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    const u64 t1 = d_add_mod<P>(x1, x4);
    const u64 t2 = d_add_mod<P>(x2, x3);
    const u64 t3 = d_sub_mod<P>(x1, x4);
    const u64 t4 = d_sub_mod<P>(x2, x3);
    const u64 t5 = d_add_mod<P>(t1, t2);
    const u64 t6 = d_sub_mod<P>(t1, t2);
    y0 = d_add_mod<P>(x0, t5);
    const u64 u0 = d_add_mod<P>(x0, d_mul_domain<PrimeIdx>(c5_1, t5));
    const u64 m2 = d_mul_domain<PrimeIdx>(c5_2, t6);
    const u64 s1 = d_add_mod<P>(u0, m2);
    const u64 s2 = d_sub_mod<P>(u0, m2);
    const u64 m3 = d_mul_domain<PrimeIdx>(c5_3, d_add_mod<P>(t3, t4));
    const u64 m4 = d_mul_domain<PrimeIdx>(c5_4, t3);
    const u64 m5 = d_mul_domain<PrimeIdx>(c5_5, t4);
    const u64 d1 = d_add_mod<P>(m3, m4);
    const u64 d2 = d_sub_mod<P>(m3, m5);
    y1 = d_add_mod<P>(s1, d1);
    y4 = d_sub_mod<P>(s1, d1);
    y2 = d_add_mod<P>(s2, d2);
    y3 = d_sub_mod<P>(s2, d2);
}

struct d_u192 {
    u64 lo;
    u64 mid;
    u64 hi;
};

__device__ __forceinline__ d_u192 d_garner_192_fast(u64 r1, u64 r2, u64 r3) {
    const u64 r1_mod_p2 = (r1 >= titan::common::P2) ? (r1 - titan::common::P2) : r1;
    const u64 diff2 = d_sub_mod<titan::common::P2>(r2, r1_mod_p2);
    const u64 x2 =
        d_mul_mont_p23<titan::common::P2, titan::common::EPS2, titan::common::P2_NINV>(
            diff2, titan::common::P1_INV_MOD_P2_MONT);

    const u64 r1_mod_p3 = (r1 >= titan::common::P3) ? (r1 - titan::common::P3) : r1;
    const u64 p1_x2_mod_p3 =
        d_mul_mont_p23<titan::common::P3, titan::common::EPS3, titan::common::P3_NINV>(
            x2, titan::common::P1_MOD_P3_MONT);
    const u64 t_mod_p3 = d_add_mod<titan::common::P3>(r1_mod_p3, p1_x2_mod_p3);
    const u64 diff3 = d_sub_mod<titan::common::P3>(r3, t_mod_p3);
    const u64 x3 =
        d_mul_mont_p23<titan::common::P3, titan::common::EPS3, titan::common::P3_NINV>(
            diff3, titan::common::P1P2_INV_MOD_P3_MONT);

    u64 v12_lo;
    u64 v12_hi;
    asm("mul.lo.u64 %0, %2, %3;\n\t"
        "mul.hi.u64 %1, %2, %3;\n\t"
        "add.cc.u64 %0, %0, %4;\n\t"
        "addc.u64   %1, %1, 0;"
        : "=l"(v12_lo), "=l"(v12_hi)
        : "l"(titan::common::P1), "l"(x2), "l"(r1));

    u64 pl_lo;
    u64 pl_hi;
    u64 ph_lo;
    u64 ph_hi;
    asm("mul.lo.u64 %0, %4, %6;\n\t"
        "mul.hi.u64 %1, %4, %6;\n\t"
        "mul.lo.u64 %2, %5, %6;\n\t"
        "mul.hi.u64 %3, %5, %6;"
        : "=l"(pl_lo), "=l"(pl_hi), "=l"(ph_lo), "=l"(ph_hi)
        : "l"(titan::common::P1P2_LO), "l"(titan::common::P1P2_HI), "l"(x3));

    u64 out_lo;
    u64 out_mid;
    u64 out_hi;
    asm("add.cc.u64  %0, %3, %5;\n\t"
        "addc.cc.u64 %1, %4, %6;\n\t"
        "addc.u64    %2, %8, 0;\n\t"
        "add.cc.u64  %1, %1, %7;\n\t"
        "addc.u64    %2, %2, 0;"
        : "=l"(out_lo), "=l"(out_mid), "=l"(out_hi)
        : "l"(v12_lo), "l"(v12_hi), "l"(pl_lo), "l"(pl_hi), "l"(ph_lo), "l"(ph_hi));

    return d_u192{out_lo, out_mid, out_hi};
}

__device__ __forceinline__ u8 d_will_ripple(u64 out0, u64 out1, u64 cin_lo, u64 cin_hi) {
    u32 c2;
    asm("{\n\t"
        ".reg .u64 t0, t1;\n\t"
        "add.cc.u64  t0, %1, %3;\n\t"
        "addc.cc.u64 t1, %2, %4;\n\t"
        "addc.u32    %0, 0, 0;\n\t"
        "}"
        : "=r"(c2)
        : "l"(out0), "l"(out1), "l"(cin_lo), "l"(cin_hi));
    return static_cast<u8>(c2 != 0U ? 1U : 0U);
}

// ---------------------------------------------------------------------------
// Hot Device Kernels (all verified 0 stack frame / 0 spill via ptxas -v)
// ---------------------------------------------------------------------------

template <int PrimeIdx>
__global__ void k_reduce_pad_u64(const u64* __restrict__ d_src,
                                 size_t n_src,
                                 u64* __restrict__ d_dst,
                                 size_t m) {
    const size_t stride = static_cast<size_t>(gridDim.x) * static_cast<size_t>(blockDim.x);
    for (size_t idx = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                      static_cast<size_t>(threadIdx.x);
         idx < m; idx += stride) {
        d_dst[idx] = (idx < n_src) ? d_to_domain<PrimeIdx>(d_src[idx]) : 0ULL;
    }
}

template <int PrimeIdx>
__global__ void k_reduce_from_tail(u64* __restrict__ d_buf, size_t nb, size_t m) {
    const size_t tail_off = m - nb;
    const size_t stride = static_cast<size_t>(gridDim.x) * static_cast<size_t>(blockDim.x);
    for (size_t idx = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                      static_cast<size_t>(threadIdx.x);
         idx < nb; idx += stride) {
        d_buf[idx] = d_to_domain<PrimeIdx>(d_buf[tail_off + idx]);
    }
}

template <int PrimeIdx, u32 R0>
__global__ void k_dft_head_15smooth_fwd(u64* __restrict__ data,
                                        size_t n2,
                                        const PrimeTwiddlePack* __restrict__ pack) {
    const u64 c3_1 = pack->wino[0];
    const u64 c3_2 = pack->wino[1];
    const u64 c5_1 = pack->wino[2];
    const u64 c5_2 = pack->wino[3];
    const u64 c5_3 = pack->wino[4];
    const u64 c5_4 = pack->wino[5];
    const u64 c5_5 = pack->wino[6];
    const RootPowTables* head_pow = &pack->head_pow;

    const size_t stride = static_cast<size_t>(gridDim.x) * static_cast<size_t>(blockDim.x);
    for (size_t j = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                    static_cast<size_t>(threadIdx.x);
         j < n2; j += stride) {
        const u64 wj = d_eval_root_pow<PrimeIdx>(head_pow, static_cast<u32>(j));
        if constexpr (R0 == 3U) {
            u64 y0;
            u64 y1;
            u64 y2;
            d_dft3_winograd<PrimeIdx>(data[j], data[n2 + j], data[2U * n2 + j], y0, y1, y2, c3_1,
                                      c3_2);
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            data[j] = y0;
            data[n2 + j] = d_mul_domain<PrimeIdx>(y1, wj);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(y2, w2);
        } else if constexpr (R0 == 5U) {
            u64 y0;
            u64 y1;
            u64 y2;
            u64 y3;
            u64 y4;
            d_dft5_winograd<PrimeIdx>(data[j], data[n2 + j], data[2U * n2 + j],
                                      data[3U * n2 + j], data[4U * n2 + j], y0, y1, y2, y3, y4,
                                      c5_1, c5_2, c5_3, c5_4, c5_5);
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            const u64 w3 = d_mul_domain<PrimeIdx>(w2, wj);
            const u64 w4 = d_mul_domain<PrimeIdx>(w2, w2);
            data[j] = y0;
            data[n2 + j] = d_mul_domain<PrimeIdx>(y1, wj);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(y2, w2);
            data[3U * n2 + j] = d_mul_domain<PrimeIdx>(y3, w3);
            data[4U * n2 + j] = d_mul_domain<PrimeIdx>(y4, w4);
        } else {
            u64 a00, a10, a20;
            u64 a01, a11, a21;
            u64 a02, a12, a22;
            u64 a03, a13, a23;
            u64 a04, a14, a24;
            d_dft3_winograd<PrimeIdx>(data[0U * n2 + j], data[5U * n2 + j], data[10U * n2 + j],
                                      a00, a10, a20, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(data[3U * n2 + j], data[8U * n2 + j], data[13U * n2 + j],
                                      a01, a11, a21, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(data[6U * n2 + j], data[11U * n2 + j], data[1U * n2 + j],
                                      a02, a12, a22, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(data[9U * n2 + j], data[14U * n2 + j], data[4U * n2 + j],
                                      a03, a13, a23, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(data[12U * n2 + j], data[2U * n2 + j], data[7U * n2 + j],
                                      a04, a14, a24, c3_1, c3_2);

            u64 r0, r1, r2, r3, r4;
            d_dft5_winograd<PrimeIdx>(a00, a01, a02, a03, a04, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            const u64 w3 = d_mul_domain<PrimeIdx>(w2, wj);
            const u64 w4 = d_mul_domain<PrimeIdx>(w2, w2);
            const u64 w6 = d_mul_domain<PrimeIdx>(w3, w3);
            const u64 w9 = d_mul_domain<PrimeIdx>(w6, w3);
            const u64 w12 = d_mul_domain<PrimeIdx>(w6, w6);
            data[0U * n2 + j] = r0;
            data[6U * n2 + j] = d_mul_domain<PrimeIdx>(r1, w6);
            data[12U * n2 + j] = d_mul_domain<PrimeIdx>(r2, w12);
            data[3U * n2 + j] = d_mul_domain<PrimeIdx>(r3, w3);
            data[9U * n2 + j] = d_mul_domain<PrimeIdx>(r4, w9);

            d_dft5_winograd<PrimeIdx>(a10, a11, a12, a13, a14, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            const u64 w7 = d_mul_domain<PrimeIdx>(w6, wj);
            const u64 w10 = d_mul_domain<PrimeIdx>(w9, wj);
            const u64 w13 = d_mul_domain<PrimeIdx>(w12, wj);
            data[10U * n2 + j] = d_mul_domain<PrimeIdx>(r0, w10);
            data[1U * n2 + j] = d_mul_domain<PrimeIdx>(r1, wj);
            data[7U * n2 + j] = d_mul_domain<PrimeIdx>(r2, w7);
            data[13U * n2 + j] = d_mul_domain<PrimeIdx>(r3, w13);
            data[4U * n2 + j] = d_mul_domain<PrimeIdx>(r4, w4);

            d_dft5_winograd<PrimeIdx>(a20, a21, a22, a23, a24, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            const u64 w5 = d_mul_domain<PrimeIdx>(w4, wj);
            const u64 w8 = d_mul_domain<PrimeIdx>(w4, w4);
            const u64 w11 = d_mul_domain<PrimeIdx>(w9, w2);
            const u64 w14 = d_mul_domain<PrimeIdx>(w12, w2);
            data[5U * n2 + j] = d_mul_domain<PrimeIdx>(r0, w5);
            data[11U * n2 + j] = d_mul_domain<PrimeIdx>(r1, w11);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(r2, w2);
            data[8U * n2 + j] = d_mul_domain<PrimeIdx>(r3, w8);
            data[14U * n2 + j] = d_mul_domain<PrimeIdx>(r4, w14);
        }
    }
}

template <int PrimeIdx, u32 R0>
__global__ void k_dft_head_15smooth_inv(u64* __restrict__ data,
                                        size_t n2,
                                        const PrimeTwiddlePack* __restrict__ pack,
                                        u64 inv_m_std) {
    const u64 c3_1 = pack->wino[0];
    const u64 c3_2 = pack->wino[1];
    const u64 c5_1 = pack->wino[2];
    const u64 c5_2 = pack->wino[3];
    const u64 c5_3 = pack->wino[4];
    const u64 c5_4 = pack->wino[5];
    const u64 c5_5 = pack->wino[6];
    const RootPowTables* head_pow = &pack->head_pow;

    const size_t stride = static_cast<size_t>(gridDim.x) * static_cast<size_t>(blockDim.x);
    for (size_t j = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                    static_cast<size_t>(threadIdx.x);
         j < n2; j += stride) {
        const u64 wj = d_eval_root_pow<PrimeIdx>(head_pow, static_cast<u32>(j));
        if constexpr (R0 == 3U) {
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            const u64 x0 = data[j];
            const u64 x1 = d_mul_domain<PrimeIdx>(data[n2 + j], wj);
            const u64 x2 = d_mul_domain<PrimeIdx>(data[2U * n2 + j], w2);
            u64 y0;
            u64 y1;
            u64 y2;
            d_dft3_winograd<PrimeIdx>(x0, x1, x2, y0, y1, y2, c3_1, c3_2);
            data[j] = d_mul_domain<PrimeIdx>(y0, inv_m_std);
            data[n2 + j] = d_mul_domain<PrimeIdx>(y1, inv_m_std);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(y2, inv_m_std);
        } else if constexpr (R0 == 5U) {
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            const u64 w3 = d_mul_domain<PrimeIdx>(w2, wj);
            const u64 w4 = d_mul_domain<PrimeIdx>(w2, w2);
            const u64 x0 = data[j];
            const u64 x1 = d_mul_domain<PrimeIdx>(data[n2 + j], wj);
            const u64 x2 = d_mul_domain<PrimeIdx>(data[2U * n2 + j], w2);
            const u64 x3 = d_mul_domain<PrimeIdx>(data[3U * n2 + j], w3);
            const u64 x4 = d_mul_domain<PrimeIdx>(data[4U * n2 + j], w4);
            u64 y0;
            u64 y1;
            u64 y2;
            u64 y3;
            u64 y4;
            d_dft5_winograd<PrimeIdx>(x0, x1, x2, x3, x4, y0, y1, y2, y3, y4, c5_1, c5_2, c5_3,
                                      c5_4, c5_5);
            data[j] = d_mul_domain<PrimeIdx>(y0, inv_m_std);
            data[n2 + j] = d_mul_domain<PrimeIdx>(y1, inv_m_std);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(y2, inv_m_std);
            data[3U * n2 + j] = d_mul_domain<PrimeIdx>(y3, inv_m_std);
            data[4U * n2 + j] = d_mul_domain<PrimeIdx>(y4, inv_m_std);
        } else {
            const u64 w2 = d_mul_domain<PrimeIdx>(wj, wj);
            const u64 w3 = d_mul_domain<PrimeIdx>(w2, wj);
            const u64 w4 = d_mul_domain<PrimeIdx>(w2, w2);
            const u64 w5 = d_mul_domain<PrimeIdx>(w4, wj);
            const u64 w6 = d_mul_domain<PrimeIdx>(w3, w3);
            const u64 w7 = d_mul_domain<PrimeIdx>(w6, wj);
            const u64 w8 = d_mul_domain<PrimeIdx>(w4, w4);
            const u64 w9 = d_mul_domain<PrimeIdx>(w6, w3);
            const u64 w10 = d_mul_domain<PrimeIdx>(w9, wj);
            const u64 w11 = d_mul_domain<PrimeIdx>(w9, w2);
            const u64 w12 = d_mul_domain<PrimeIdx>(w6, w6);
            const u64 w13 = d_mul_domain<PrimeIdx>(w12, wj);
            const u64 w14 = d_mul_domain<PrimeIdx>(w12, w2);

            u64 a00, a10, a20;
            u64 a01, a11, a21;
            u64 a02, a12, a22;
            u64 a03, a13, a23;
            u64 a04, a14, a24;
            d_dft3_winograd<PrimeIdx>(data[0U * n2 + j],
                                      d_mul_domain<PrimeIdx>(data[5U * n2 + j], w5),
                                      d_mul_domain<PrimeIdx>(data[10U * n2 + j], w10), a00, a10,
                                      a20, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(d_mul_domain<PrimeIdx>(data[3U * n2 + j], w3),
                                      d_mul_domain<PrimeIdx>(data[8U * n2 + j], w8),
                                      d_mul_domain<PrimeIdx>(data[13U * n2 + j], w13), a01, a11,
                                      a21, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(d_mul_domain<PrimeIdx>(data[6U * n2 + j], w6),
                                      d_mul_domain<PrimeIdx>(data[11U * n2 + j], w11),
                                      d_mul_domain<PrimeIdx>(data[1U * n2 + j], wj), a02, a12,
                                      a22, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(d_mul_domain<PrimeIdx>(data[9U * n2 + j], w9),
                                      d_mul_domain<PrimeIdx>(data[14U * n2 + j], w14),
                                      d_mul_domain<PrimeIdx>(data[4U * n2 + j], w4), a03, a13,
                                      a23, c3_1, c3_2);
            d_dft3_winograd<PrimeIdx>(d_mul_domain<PrimeIdx>(data[12U * n2 + j], w12),
                                      d_mul_domain<PrimeIdx>(data[2U * n2 + j], w2),
                                      d_mul_domain<PrimeIdx>(data[7U * n2 + j], w7), a04, a14,
                                      a24, c3_1, c3_2);

            u64 r0, r1, r2, r3, r4;
            d_dft5_winograd<PrimeIdx>(a00, a01, a02, a03, a04, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            data[0U * n2 + j] = d_mul_domain<PrimeIdx>(r0, inv_m_std);
            data[6U * n2 + j] = d_mul_domain<PrimeIdx>(r1, inv_m_std);
            data[12U * n2 + j] = d_mul_domain<PrimeIdx>(r2, inv_m_std);
            data[3U * n2 + j] = d_mul_domain<PrimeIdx>(r3, inv_m_std);
            data[9U * n2 + j] = d_mul_domain<PrimeIdx>(r4, inv_m_std);

            d_dft5_winograd<PrimeIdx>(a10, a11, a12, a13, a14, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            data[10U * n2 + j] = d_mul_domain<PrimeIdx>(r0, inv_m_std);
            data[1U * n2 + j] = d_mul_domain<PrimeIdx>(r1, inv_m_std);
            data[7U * n2 + j] = d_mul_domain<PrimeIdx>(r2, inv_m_std);
            data[13U * n2 + j] = d_mul_domain<PrimeIdx>(r3, inv_m_std);
            data[4U * n2 + j] = d_mul_domain<PrimeIdx>(r4, inv_m_std);

            d_dft5_winograd<PrimeIdx>(a20, a21, a22, a23, a24, r0, r1, r2, r3, r4, c5_1, c5_2,
                                      c5_3, c5_4, c5_5);
            data[5U * n2 + j] = d_mul_domain<PrimeIdx>(r0, inv_m_std);
            data[11U * n2 + j] = d_mul_domain<PrimeIdx>(r1, inv_m_std);
            data[2U * n2 + j] = d_mul_domain<PrimeIdx>(r2, inv_m_std);
            data[8U * n2 + j] = d_mul_domain<PrimeIdx>(r3, inv_m_std);
            data[14U * n2 + j] = d_mul_domain<PrimeIdx>(r4, inv_m_std);
        }
    }
}

// Column NTT with radix R <= 64 (Cols=32, 16.5 KiB SMEM) or R == 128 (Cols=16, 17 KiB SMEM).
// Uses SMEM-cached stage twiddles and per-column geometric twiddle stepping (1 mul/elem).
template <int PrimeIdx, bool Inverse, u32 Cols>
__global__ void k_bailey_col_ntt_256(u64* __restrict__ data,
                                     size_t sub_len,
                                     u32 rad,
                                     u32 log_rad,
                                     size_t stride,
                                     size_t num_subs,
                                     const u64* __restrict__ d_tw_r,
                                     const RootPowTables* __restrict__ d_tw_sub,
                                     u64 final_scale) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    constexpr u64 ONE = titan::common::PrimeTraits<PrimeIdx>::ONE;
    constexpr u32 MaxRows = (Cols == 32U) ? 64U : 128U;
    constexpr u32 TyStride = (Cols == 32U) ? 8U : 16U;
    constexpr u32 ColShift = (Cols == 32U) ? 5U : 4U;

    __shared__ u64 smem[MaxRows][Cols + 1U];
    __shared__ u64 s_tw_r[64];
    __shared__ u64 s_wstep[Cols];

    const u32 tx = threadIdx.x;  // 0..Cols-1
    const u32 ty = threadIdx.y;  // 0..TyStride-1
    const u32 lin_tid = ty * Cols + tx;
    const u32 half_rad = rad >> 1U;
    if (lin_tid < half_rad) {
        s_tw_r[lin_tid] = d_tw_r[lin_tid];
    }
    __syncthreads();

    const size_t col_tiles = stride >> ColShift;
    const size_t total_blocks = num_subs * col_tiles;

    for (size_t blk = static_cast<size_t>(blockIdx.x); blk < total_blocks;
         blk += static_cast<size_t>(gridDim.x)) {
        const size_t sub_id = blk / col_tiles;
        const size_t tile_c = blk % col_tiles;
        u64* base_ptr = data + sub_id * sub_len;
        const size_t col = (tile_c << ColShift) + static_cast<size_t>(tx);

        // Precompute geometric step omega^{TyStride * col} once per column.
        if (ty == 0U) {
            if (col == 0ULL) {
                s_wstep[tx] = ONE;
            } else {
                const u64 w1 = d_eval_root_pow<PrimeIdx>(d_tw_sub, static_cast<u32>(col));
                const u64 w2 = d_mul_domain<PrimeIdx>(w1, w1);
                const u64 w4 = d_mul_domain<PrimeIdx>(w2, w2);
                const u64 w8 = d_mul_domain<PrimeIdx>(w4, w4);
                if constexpr (TyStride == 8U) {
                    s_wstep[tx] = w8;
                } else {
                    s_wstep[tx] = d_mul_domain<PrimeIdx>(w8, w8);
                }
            }
        }
        __syncthreads();

        const u64 w_step = s_wstep[tx];
        u64 w_cur = (ty == 0U || col == 0ULL)
                        ? ONE
                        : d_eval_root_pow<PrimeIdx>(
                              d_tw_sub, static_cast<u32>(static_cast<size_t>(ty) * col));

        if constexpr (!Inverse) {
            for (u32 r = ty; r < rad; r += TyStride) {
                smem[r][tx] = base_ptr[static_cast<size_t>(r) * stride + col];
            }
            __syncthreads();

            for (u32 half = half_rad; half >= 1U; half >>= 1U) {
                const u32 step = rad / (half << 1U);
                for (u32 bf = ty; bf < half_rad; bf += TyStride) {
                    const u32 grp = bf / half;
                    const u32 j = bf & (half - 1U);
                    const u32 i0 = grp * (half << 1U) + j;
                    const u32 i1 = i0 + half;
                    const u64 u = smem[i0][tx];
                    const u64 v = smem[i1][tx];
                    smem[i0][tx] = d_add_mod<P>(u, v);
                    smem[i1][tx] = d_mul_domain<PrimeIdx>(d_sub_mod<P>(u, v), s_tw_r[j * step]);
                }
                __syncthreads();
            }

            for (u32 r = ty; r < rad; r += TyStride) {
                const u32 rev_r = __brev(r) >> (32U - log_rad);
                u64 val = smem[rev_r][tx];
                if (r != 0U && col != 0ULL) {
                    val = d_mul_domain<PrimeIdx>(val, w_cur);
                }
                base_ptr[static_cast<size_t>(r) * stride + col] = val;
                if (col != 0ULL && r + TyStride < rad) {
                    w_cur = d_mul_domain<PrimeIdx>(w_cur, w_step);
                }
            }
            __syncthreads();
        } else {
            for (u32 r = ty; r < rad; r += TyStride) {
                u64 val = base_ptr[static_cast<size_t>(r) * stride + col];
                if (r != 0U && col != 0ULL) {
                    val = d_mul_domain<PrimeIdx>(val, w_cur);
                }
                const u32 rev_r = __brev(r) >> (32U - log_rad);
                smem[rev_r][tx] = val;
                if (col != 0ULL && r + TyStride < rad) {
                    w_cur = d_mul_domain<PrimeIdx>(w_cur, w_step);
                }
            }
            __syncthreads();

            for (u32 half = 1U; half <= half_rad; half <<= 1U) {
                const u32 step = rad / (half << 1U);
                for (u32 bf = ty; bf < half_rad; bf += TyStride) {
                    const u32 grp = bf / half;
                    const u32 j = bf & (half - 1U);
                    const u32 i0 = grp * (half << 1U) + j;
                    const u32 i1 = i0 + half;
                    const u64 u = smem[i0][tx];
                    const u64 v = d_mul_domain<PrimeIdx>(smem[i1][tx], s_tw_r[j * step]);
                    smem[i0][tx] = d_add_mod<P>(u, v);
                    smem[i1][tx] = d_sub_mod<P>(u, v);
                }
                __syncthreads();
            }

            for (u32 r = ty; r < rad; r += TyStride) {
                u64 val = smem[r][tx];
                if (final_scale != 0ULL) {
                    val = d_mul_domain<PrimeIdx>(val, final_scale);
                }
                base_ptr[static_cast<size_t>(r) * stride + col] = val;
            }
            __syncthreads();
        }
    }
}

// In-place square Bailey 4-Step 32x33 SMEM transpose + optional fused twiddle & final scale.
template <int PrimeIdx, bool ApplyTwiddle>
__global__ void k_bailey_twiddle_transpose_32x33(u64* __restrict__ data,
                                                 u32 side,
                                                 size_t num_mats,
                                                 const RootPowTables* __restrict__ d_tw_sq,
                                                 u64 final_scale) {
    __shared__ u64 tile_a[32][33];
    __shared__ u64 tile_b[32][33];

    const u32 tx = threadIdx.x;  // 0..31
    const u32 ty = threadIdx.y;  // 0..7
    const u32 tiles_side = side >> 5U;
    const u32 pairs_per_mat = (tiles_side * (tiles_side + 1U)) >> 1U;
    const size_t mat_elems = static_cast<size_t>(side) * static_cast<size_t>(side);
    const size_t total_blocks = num_mats * static_cast<size_t>(pairs_per_mat);

    for (size_t blk = static_cast<size_t>(blockIdx.x); blk < total_blocks;
         blk += static_cast<size_t>(gridDim.x)) {
        const size_t mat_id = blk / static_cast<size_t>(pairs_per_mat);
        u32 pair_id = static_cast<u32>(blk % static_cast<size_t>(pairs_per_mat));

        u32 t_row = 0U;
        while (pair_id >= (tiles_side - t_row)) {
            pair_id -= (tiles_side - t_row);
            ++t_row;
        }
        const u32 t_col = t_row + pair_id;
        u64* mat = data + mat_id * mat_elems;
        const u32 r_base = t_row << 5U;
        const u32 c_base = t_col << 5U;

        if (t_row == t_col) {
            for (u32 y = ty; y < 32U; y += 8U) {
                const u32 gr = r_base + y;
                const u32 gc = c_base + tx;
                u64 val = mat[static_cast<size_t>(gr) * static_cast<size_t>(side) + gc];
                if constexpr (ApplyTwiddle) {
                    const u32 exp = gr * gc;
                    if (exp != 0U) {
                        val = d_mul_domain<PrimeIdx>(val, d_eval_root_pow16<PrimeIdx>(d_tw_sq, exp));
                    }
                }
                tile_a[y][tx] = val;
            }
            __syncthreads();

            for (u32 y = ty; y < 32U; y += 8U) {
                const u32 gr = r_base + y;
                const u32 gc = c_base + tx;
                u64 val = tile_a[tx][y];
                if (final_scale != 0ULL) {
                    val = d_mul_domain<PrimeIdx>(val, final_scale);
                }
                mat[static_cast<size_t>(gr) * static_cast<size_t>(side) + gc] = val;
            }
            __syncthreads();
        } else {
            for (u32 y = ty; y < 32U; y += 8U) {
                const u32 gr_a = r_base + y;
                const u32 gc_a = c_base + tx;
                u64 va = mat[static_cast<size_t>(gr_a) * static_cast<size_t>(side) + gc_a];
                if constexpr (ApplyTwiddle) {
                    const u32 exp_a = gr_a * gc_a;
                    if (exp_a != 0U) {
                        va = d_mul_domain<PrimeIdx>(va, d_eval_root_pow16<PrimeIdx>(d_tw_sq, exp_a));
                    }
                }
                tile_a[y][tx] = va;

                const u32 gr_b = c_base + y;
                const u32 gc_b = r_base + tx;
                u64 vb = mat[static_cast<size_t>(gr_b) * static_cast<size_t>(side) + gc_b];
                if constexpr (ApplyTwiddle) {
                    const u32 exp_b = gr_b * gc_b;
                    if (exp_b != 0U) {
                        vb = d_mul_domain<PrimeIdx>(vb, d_eval_root_pow16<PrimeIdx>(d_tw_sq, exp_b));
                    }
                }
                tile_b[y][tx] = vb;
            }
            __syncthreads();

            for (u32 y = ty; y < 32U; y += 8U) {
                u64 out_a = tile_b[tx][y];
                u64 out_b = tile_a[tx][y];
                if (final_scale != 0ULL) {
                    out_a = d_mul_domain<PrimeIdx>(out_a, final_scale);
                    out_b = d_mul_domain<PrimeIdx>(out_b, final_scale);
                }
                mat[static_cast<size_t>(r_base + y) * static_cast<size_t>(side) + (c_base + tx)] =
                    out_a;
                mat[static_cast<size_t>(c_base + y) * static_cast<size_t>(side) + (r_base + tx)] =
                    out_b;
            }
            __syncthreads();
        }
    }
}

// Contiguous row SMEM NTT of length L in {2, 4, 8, 16, 32, 64, 128, 256} (3 KiB SMEM).
// Natural order in, natural order out; 128 threads/block processing 256 elements.
template <int PrimeIdx, bool Inverse>
__global__ void k_bailey_row_ntt_256(u64* __restrict__ data,
                                     u32 row_len,
                                     u32 log_row,
                                     size_t num_rows,
                                     const u64* __restrict__ d_tw_r,
                                     u64 final_scale) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    __shared__ u64 smem[256];
    __shared__ u64 s_tw_r[128];

    const u32 tid = threadIdx.x;  // 0..127
    const u32 half_l = row_len >> 1U;
    if (tid < half_l) {
        s_tw_r[tid] = d_tw_r[tid];
    }
    __syncthreads();

    const u32 rows_per_blk = 256U / row_len;
    const u32 local_row = tid / half_l;
    const u32 bf = tid & (half_l - 1U);
    const u32 smem_base = local_row * row_len;
    const size_t total_blocks = (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) /
                                static_cast<size_t>(rows_per_blk);

    for (size_t blk = static_cast<size_t>(blockIdx.x); blk < total_blocks;
         blk += static_cast<size_t>(gridDim.x)) {
        const size_t global_row = blk * static_cast<size_t>(rows_per_blk) + local_row;
        const bool active = (global_row < num_rows);
        u64* row_ptr = data + global_row * static_cast<size_t>(row_len);

        if constexpr (!Inverse) {
            if (active) {
                smem[smem_base + bf] = row_ptr[bf];
                smem[smem_base + bf + half_l] = row_ptr[bf + half_l];
            }
            __syncthreads();

            for (u32 half = half_l; half >= 1U; half >>= 1U) {
                if (active) {
                    const u32 step = row_len / (half << 1U);
                    const u32 grp = bf / half;
                    const u32 j = bf & (half - 1U);
                    const u32 i0 = smem_base + grp * (half << 1U) + j;
                    const u32 i1 = i0 + half;
                    const u64 u = smem[i0];
                    const u64 v = smem[i1];
                    smem[i0] = d_add_mod<P>(u, v);
                    smem[i1] = d_mul_domain<PrimeIdx>(d_sub_mod<P>(u, v), s_tw_r[j * step]);
                }
                __syncthreads();
            }

            if (active) {
                const u32 p0 = bf;
                const u32 p1 = bf + half_l;
                const u32 r0 = __brev(p0) >> (32U - log_row);
                const u32 r1 = __brev(p1) >> (32U - log_row);
                row_ptr[p0] = smem[smem_base + r0];
                row_ptr[p1] = smem[smem_base + r1];
            }
            __syncthreads();
        } else {
            if (active) {
                const u32 p0 = bf;
                const u32 p1 = bf + half_l;
                const u32 r0 = __brev(p0) >> (32U - log_row);
                const u32 r1 = __brev(p1) >> (32U - log_row);
                smem[smem_base + r0] = row_ptr[p0];
                smem[smem_base + r1] = row_ptr[p1];
            }
            __syncthreads();

            for (u32 half = 1U; half <= half_l; half <<= 1U) {
                if (active) {
                    const u32 step = row_len / (half << 1U);
                    const u32 grp = bf / half;
                    const u32 j = bf & (half - 1U);
                    const u32 i0 = smem_base + grp * (half << 1U) + j;
                    const u32 i1 = i0 + half;
                    const u64 u = smem[i0];
                    const u64 v = d_mul_domain<PrimeIdx>(smem[i1], s_tw_r[j * step]);
                    smem[i0] = d_add_mod<P>(u, v);
                    smem[i1] = d_sub_mod<P>(u, v);
                }
                __syncthreads();
            }

            if (active) {
                u64 v0 = smem[smem_base + bf];
                u64 v1 = smem[smem_base + bf + half_l];
                if (final_scale != 0ULL) {
                    v0 = d_mul_domain<PrimeIdx>(v0, final_scale);
                    v1 = d_mul_domain<PrimeIdx>(v1, final_scale);
                }
                row_ptr[bf] = v0;
                row_ptr[bf + half_l] = v1;
            }
            __syncthreads();
        }
    }
}

// Fused SQ roundtrip: DIF(fwd) -> pointwise square -> DIT(inv) in SMEM (4 KiB SMEM, 0 bitrev,
// replaces 3 full GDDR7 passes with 1 single pass on every SQ leaf).
template <int PrimeIdx>
__global__ void k_bailey_row_sqr_roundtrip_256(u64* __restrict__ data,
                                               u32 row_len,
                                               size_t num_rows,
                                               const u64* __restrict__ d_tw_fwd,
                                               const u64* __restrict__ d_tw_inv,
                                               u64 final_scale) {
    constexpr u64 P = titan::common::PrimeTraits<PrimeIdx>::P;
    __shared__ u64 smem[256];
    __shared__ u64 s_tw_fwd[128];
    __shared__ u64 s_tw_inv[128];

    const u32 tid = threadIdx.x;  // 0..127
    const u32 half_l = row_len >> 1U;
    if (tid < half_l) {
        s_tw_fwd[tid] = d_tw_fwd[tid];
        s_tw_inv[tid] = d_tw_inv[tid];
    }
    __syncthreads();

    const u32 rows_per_blk = 256U / row_len;
    const u32 local_row = tid / half_l;
    const u32 bf = tid & (half_l - 1U);
    const u32 smem_base = local_row * row_len;
    const size_t total_blocks = (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) /
                                static_cast<size_t>(rows_per_blk);

    for (size_t blk = static_cast<size_t>(blockIdx.x); blk < total_blocks;
         blk += static_cast<size_t>(gridDim.x)) {
        const size_t global_row = blk * static_cast<size_t>(rows_per_blk) + local_row;
        const bool active = (global_row < num_rows);
        u64* row_ptr = data + global_row * static_cast<size_t>(row_len);

        if (active) {
            smem[smem_base + bf] = row_ptr[bf];
            smem[smem_base + bf + half_l] = row_ptr[bf + half_l];
        }
        __syncthreads();

        // 1. Forward DIF in SMEM (natural -> bit-reversed).
        for (u32 half = half_l; half >= 1U; half >>= 1U) {
            if (active) {
                const u32 step = row_len / (half << 1U);
                const u32 grp = bf / half;
                const u32 j = bf & (half - 1U);
                const u32 i0 = smem_base + grp * (half << 1U) + j;
                const u32 i1 = i0 + half;
                const u64 u = smem[i0];
                const u64 v = smem[i1];
                smem[i0] = d_add_mod<P>(u, v);
                smem[i1] = d_mul_domain<PrimeIdx>(d_sub_mod<P>(u, v), s_tw_fwd[j * step]);
            }
            __syncthreads();
        }

        // 2. Pointwise square directly in bit-reversed SMEM order.
        if (active) {
            const u64 a0 = smem[smem_base + bf];
            const u64 a1 = smem[smem_base + bf + half_l];
            smem[smem_base + bf] = d_mul_domain<PrimeIdx>(a0, a0);
            smem[smem_base + bf + half_l] = d_mul_domain<PrimeIdx>(a1, a1);
        }
        __syncthreads();

        // 3. Inverse DIT in SMEM (bit-reversed -> natural).
        for (u32 half = 1U; half <= half_l; half <<= 1U) {
            if (active) {
                const u32 step = row_len / (half << 1U);
                const u32 grp = bf / half;
                const u32 j = bf & (half - 1U);
                const u32 i0 = smem_base + grp * (half << 1U) + j;
                const u32 i1 = i0 + half;
                const u64 u = smem[i0];
                const u64 v = d_mul_domain<PrimeIdx>(smem[i1], s_tw_inv[j * step]);
                smem[i0] = d_add_mod<P>(u, v);
                smem[i1] = d_sub_mod<P>(u, v);
            }
            __syncthreads();
        }

        if (active) {
            u64 v0 = smem[smem_base + bf];
            u64 v1 = smem[smem_base + bf + half_l];
            if (final_scale != 0ULL) {
                v0 = d_mul_domain<PrimeIdx>(v0, final_scale);
                v1 = d_mul_domain<PrimeIdx>(v1, final_scale);
            }
            row_ptr[bf] = v0;
            row_ptr[bf + half_l] = v1;
        }
        __syncthreads();
    }
}

template <int PrimeIdx, bool IsSquare>
__global__ void k_pointwise_sqr_mul(u64* __restrict__ d_a,
                                    const u64* __restrict__ d_b,
                                    size_t m) {
    const size_t stride = static_cast<size_t>(gridDim.x) * static_cast<size_t>(blockDim.x);
    for (size_t idx = static_cast<size_t>(blockIdx.x) * static_cast<size_t>(blockDim.x) +
                      static_cast<size_t>(threadIdx.x);
         idx < m; idx += stride) {
        const u64 va = d_a[idx];
        if constexpr (IsSquare) {
            d_a[idx] = d_mul_domain<PrimeIdx>(va, va);
        } else {
            d_a[idx] = d_mul_domain<PrimeIdx>(va, d_b[idx]);
        }
    }
}

// ---------------------------------------------------------------------------
// GPU-Garner 192-bit CRT + Hierarchical Carry Propagation Kernels
// ---------------------------------------------------------------------------

__global__ void k_gpu_garner_local(const u64* __restrict__ d_r1,
                                   const u64* __restrict__ d_r2,
                                   const u64* __restrict__ d_r3,
                                   size_t m,
                                   u64* __restrict__ d_out,
                                   u64* __restrict__ d_block_carry_lo,
                                   u64* __restrict__ d_block_carry_hi,
                                   u8* __restrict__ d_block_all_ones) {
    __shared__ u64 s_mid[258];
    __shared__ u64 s_hi[258];
    __shared__ u8 s_c[257];
    __shared__ u32 s_warp_g[8];
    __shared__ u32 s_warp_p[8];
    __shared__ u32 s_warp_cin[8];
    __shared__ u64 s_carry_lo;
    __shared__ u64 s_carry_hi;
    __shared__ u32 s_all_ones;
    __shared__ u64 s_end_carry_lo;
    __shared__ u64 s_end_carry_hi;

    const u32 tid = threadIdx.x;  // 0..255
    const u32 lane = tid & 31U;
    const u32 warp = tid >> 5U;
    const size_t num_blocks = (m + 1023ULL) >> 10U;

    for (size_t b = static_cast<size_t>(blockIdx.x); b < num_blocks;
         b += static_cast<size_t>(gridDim.x)) {
        const size_t base = b << 10U;
        if (tid == 0U) {
            s_carry_lo = 0ULL;
            s_carry_hi = 0ULL;
            s_all_ones = 1U;
            s_end_carry_lo = 0ULL;
            s_end_carry_hi = 0ULL;
        }
        __syncthreads();

        for (u32 chunk = 0U; chunk < 4U; ++chunk) {
            const size_t off = (static_cast<size_t>(chunk) << 8U) + static_cast<size_t>(tid);
            const size_t idx = base + off;
            u64 r1 = 0ULL;
            u64 r2 = 0ULL;
            u64 r3 = 0ULL;
            if (idx < m) {
                r1 = d_r1[idx];
                r2 = d_r2[idx];
                r3 = d_r3[idx];
            }
            const d_u192 v = d_garner_192_fast(r1, r2, r3);
            s_mid[tid + 1U] = v.mid;
            s_hi[tid + 2U] = v.hi;
            if (tid == 0U) {
                s_mid[0] = s_carry_lo;
                s_hi[0] = 0ULL;
                s_hi[1] = s_carry_hi;
            }
            __syncthreads();

            u64 w;
            u32 c2;
            asm("add.cc.u64  %0, %2, %3;\n\t"
                "addc.u32    %1, 0, 0;\n\t"
                "add.cc.u64  %0, %0, %4;\n\t"
                "addc.u32    %1, %1, 0;"
                : "=l"(w), "=r"(c2)
                : "l"(v.lo), "l"(s_mid[tid]), "l"(s_hi[tid]));
            s_c[tid + 1U] = static_cast<u8>(c2);
            if (tid == 0U) {
                s_c[0] = 0U;
            }
            __syncthreads();

            const u64 c_prev = static_cast<u64>(s_c[tid]);
            const u64 wp = w + c_prev;
            const u32 gen = (wp < w) ? 1U : 0U;
            const u32 prop = (wp == 0xffffffffffffffffULL) ? 1U : 0U;

            const u32 gm = __ballot_sync(0xffffffffU, gen != 0U);
            const u32 pm = __ballot_sync(0xffffffffU, prop != 0U);
            const u64 cw =
                ((static_cast<u64>(gm) << 1U) + static_cast<u64>(pm)) ^ static_cast<u64>(pm);
            if (lane == 0U) {
                s_warp_g[warp] = static_cast<u32>((cw >> 32U) & 1ULL);
                s_warp_p[warp] = (pm == 0xffffffffU) ? 1U : 0U;
            }
            __syncthreads();

            if (tid == 0U) {
                u32 bg = 0U;
                u32 bp = 0U;
                for (u32 w_idx = 0U; w_idx < 8U; ++w_idx) {
                    bg |= (s_warp_g[w_idx] << w_idx);
                    bp |= (s_warp_p[w_idx] << w_idx);
                }
                const u32 bc = ((bg << 1U) + bp) ^ bp;
                for (u32 w_idx = 0U; w_idx < 8U; ++w_idx) {
                    s_warp_cin[w_idx] = (bc >> w_idx) & 1U;
                }
                const u64 g_out = static_cast<u64>((bc >> 8U) & 1U);
                const u64 tail_c = static_cast<u64>(s_c[256]) + g_out;
                u64 out_lo;
                u64 out_c;
                asm("add.cc.u64  %0, %2, %3;\n\t"
                    "addc.u64    %1, 0, 0;\n\t"
                    "add.cc.u64  %0, %0, %4;\n\t"
                    "addc.u64    %1, %1, 0;"
                    : "=l"(out_lo), "=l"(out_c)
                    : "l"(s_mid[256]), "l"(s_hi[256]), "l"(tail_c));
                s_carry_lo = out_lo;
                s_carry_hi = s_hi[257] + out_c;
            }
            __syncthreads();

            const u64 w_cin = static_cast<u64>(s_warp_cin[warp]);
            const u64 fmask =
                (((static_cast<u64>(gm) << 1U) + static_cast<u64>(pm) + w_cin) ^
                 static_cast<u64>(pm));
            const u64 lane_cin = (fmask >> lane) & 1ULL;
            const u64 limb = wp + lane_cin;

            if (idx < m) {
                d_out[idx] = limb;
                if (off >= 2ULL && limb != 0xffffffffffffffffULL) {
                    atomicAnd(&s_all_ones, 0U);
                }
            } else if (idx == m) {
                s_end_carry_lo = limb;
            } else if (idx == m + 1ULL) {
                s_end_carry_hi = limb;
            }
            __syncthreads();
        }

        if (tid == 0U) {
            if (base + 1024ULL <= m) {
                d_block_carry_lo[b] = s_carry_lo;
                d_block_carry_hi[b] = s_carry_hi;
            } else if (base + 1023ULL == m) {
                d_block_carry_lo[b] = s_end_carry_lo;
                d_block_carry_hi[b] = s_carry_lo;
            } else {
                d_block_carry_lo[b] = s_end_carry_lo;
                d_block_carry_hi[b] = s_end_carry_hi;
            }
            d_block_all_ones[b] = static_cast<u8>(s_all_ones);
        }
        __syncthreads();
    }
}

__global__ void k_gpu_carry_scan_blocks(const u64* __restrict__ d_out,
                                        size_t m,
                                        const u64* __restrict__ d_block_carry_lo,
                                        const u64* __restrict__ d_block_carry_hi,
                                        const u8* __restrict__ d_block_all_ones,
                                        const u8* __restrict__ d_in_gen,
                                        const u8* __restrict__ d_in_prop,
                                        const u8* __restrict__ d_super_cin,
                                        size_t num_items,
                                        u8* __restrict__ d_extra_out,
                                        u8* __restrict__ d_super_gen_out,
                                        u8* __restrict__ d_super_prop_out,
                                        int mode) {
    __shared__ u32 s_warp_g[8];
    __shared__ u32 s_warp_p[8];
    __shared__ u32 s_warp_cin[8];
    __shared__ u32 s_chunk_cin;

    const u32 tid = threadIdx.x;  // 0..255
    const u32 lane = tid & 31U;
    const u32 warp = tid >> 5U;
    const size_t sb = static_cast<size_t>(blockIdx.x);
    const size_t sb_base = sb << 11U;  // sb * 2048

    if (tid == 0U) {
        s_chunk_cin = (d_super_cin != nullptr) ? static_cast<u32>(d_super_cin[sb]) : 0U;
    }
    __syncthreads();

    u8 local_g[8];
    u8 local_p[8];
    u8 agg_g = 0U;
    u8 agg_p = 1U;

    for (u32 j = 0U; j < 8U; ++j) {
        const size_t idx = sb_base + static_cast<size_t>(tid) * 8ULL + static_cast<size_t>(j);
        u8 gj = 0U;
        u8 pj = 1U;
        if (idx < num_items) {
            if (mode == 0) {
                if (idx == 0ULL) {
                    gj = 0U;
                    pj = 0U;
                } else {
                    const u8 all_ones = d_block_all_ones[idx];
                    const size_t off0 = idx << 10U;
                    if (all_ones != 0U && off0 + 1ULL < m) {
                        const u64 o0 = d_out[off0];
                        const u64 o1 = d_out[off0 + 1ULL];
                        const u64 b_lo = d_block_carry_lo[idx - 1ULL];
                        const u64 b_hi = d_block_carry_hi[idx - 1ULL];
                        const u64 b1_lo = b_lo + 1ULL;
                        const u64 b1_hi = b_hi + ((b1_lo == 0ULL) ? 1ULL : 0ULL);
                        const u8 r0 = d_will_ripple(o0, o1, b_lo, b_hi);
                        const u8 r1 = d_will_ripple(o0, o1, b1_lo, b1_hi);
                        gj = r0;
                        pj = static_cast<u8>(r1 & static_cast<u8>(r0 ^ 1U));
                    } else {
                        gj = 0U;
                        pj = 0U;
                    }
                }
            } else {
                gj = d_in_gen[idx];
                pj = d_in_prop[idx];
            }
        }
        local_g[j] = gj;
        local_p[j] = pj;
        agg_g = static_cast<u8>(gj | (pj & agg_g));
        agg_p = static_cast<u8>(pj & agg_p);
    }

    const u32 gm = __ballot_sync(0xffffffffU, agg_g != 0U);
    const u32 pm = __ballot_sync(0xffffffffU, agg_p != 0U);
    const u64 cw = ((static_cast<u64>(gm) << 1U) + static_cast<u64>(pm)) ^ static_cast<u64>(pm);
    if (lane == 0U) {
        s_warp_g[warp] = static_cast<u32>((cw >> 32U) & 1ULL);
        s_warp_p[warp] = (pm == 0xffffffffU) ? 1U : 0U;
    }
    __syncthreads();

    if (tid == 0U) {
        u32 bg = 0U;
        u32 bp = 0U;
        for (u32 w_idx = 0U; w_idx < 8U; ++w_idx) {
            bg |= (s_warp_g[w_idx] << w_idx);
            bp |= (s_warp_p[w_idx] << w_idx);
        }
        const u32 bc = ((bg << 1U) + bp + s_chunk_cin) ^ bp;
        for (u32 w_idx = 0U; w_idx < 8U; ++w_idx) {
            s_warp_cin[w_idx] = (bc >> w_idx) & 1U;
        }
        if (d_super_gen_out != nullptr && d_super_prop_out != nullptr) {
            const u32 bc0 = ((bg << 1U) + bp) ^ bp;
            d_super_gen_out[sb] = static_cast<u8>((bc0 >> 8U) & 1U);
            d_super_prop_out[sb] = static_cast<u8>((bp == 0xffU) ? 1U : 0U);
        }
    }
    __syncthreads();

    const u64 w_cin = static_cast<u64>(s_warp_cin[warp]);
    const u64 fmask =
        (((static_cast<u64>(gm) << 1U) + static_cast<u64>(pm) + w_cin) ^ static_cast<u64>(pm));
    u8 cur_c = static_cast<u8>((fmask >> lane) & 1ULL);

    for (u32 j = 0U; j < 8U; ++j) {
        const size_t idx = sb_base + static_cast<size_t>(tid) * 8ULL + static_cast<size_t>(j);
        if (idx < num_items) {
            d_extra_out[idx] = cur_c;
            cur_c = static_cast<u8>(local_g[j] | (local_p[j] & cur_c));
            if (idx + 1ULL == num_items) {
                d_extra_out[num_items] = cur_c;
            }
        }
    }
}

__global__ void k_gpu_carry_propagate(u64* __restrict__ d_out,
                                      size_t m,
                                      size_t nout,
                                      const u64* __restrict__ d_block_carry_lo,
                                      const u64* __restrict__ d_block_carry_hi,
                                      const u8* __restrict__ d_block_extra,
                                      u32* __restrict__ d_overflow_flag,
                                      u64* __restrict__ d_final_carry) {
    __shared__ u32 s_c2;
    __shared__ u32 s_first_non_ff;

    const u32 tid = threadIdx.x;  // 0..255
    const size_t num_blocks = (m + 1023ULL) >> 10U;

    for (size_t b = static_cast<size_t>(blockIdx.x); b < num_blocks;
         b += static_cast<size_t>(gridDim.x)) {
        const size_t base = b << 10U;

        if (tid == 0U) {
            u32 c2 = 0U;
            if (b > 0ULL) {
                const u64 ex = static_cast<u64>(d_block_extra[b]);
                const u64 inc_lo = d_block_carry_lo[b - 1ULL] + ex;
                const u64 inc_hi = d_block_carry_hi[b - 1ULL] + ((inc_lo < ex) ? 1ULL : 0ULL);
                if (inc_lo != 0ULL || inc_hi != 0ULL) {
                    u64 o0 = d_out[base];
                    u64 o1 = d_out[base + 1ULL];
                    u64 s0;
                    u64 s1;
                    asm("add.cc.u64  %1, %3, %5;\n\t"
                        "addc.cc.u64 %2, %4, %6;\n\t"
                        "addc.u32    %0, 0, 0;"
                        : "=r"(c2), "=l"(s0), "=l"(s1)
                        : "l"(o0), "l"(o1), "l"(inc_lo), "l"(inc_hi));
                    d_out[base] = s0;
                    d_out[base + 1ULL] = s1;
                }
            }
            s_c2 = c2;
            s_first_non_ff = 1024U;
        }
        __syncthreads();

        if (s_c2 != 0U) {
            for (u32 k = 0U; k < 4U; ++k) {
                const u32 off = (k << 8U) + tid;
                const size_t idx = base + static_cast<size_t>(off);
                if (off >= 2U && idx < m && d_out[idx] != 0xffffffffffffffffULL) {
                    atomicMin(&s_first_non_ff, off);
                }
            }
            __syncthreads();

            const u32 stop_off = s_first_non_ff;
            for (u32 k = 0U; k < 4U; ++k) {
                const u32 off = (k << 8U) + tid;
                const size_t idx = base + static_cast<size_t>(off);
                if (off >= 2U && idx < m) {
                    if (off < stop_off) {
                        d_out[idx] = 0ULL;
                    } else if (off == stop_off) {
                        d_out[idx] += 1ULL;
                    }
                }
            }
            __syncthreads();
        }

        for (u32 k = 0U; k < 4U; ++k) {
            const u32 off = (k << 8U) + tid;
            const size_t idx = base + static_cast<size_t>(off);
            if (idx < m && idx >= nout && d_out[idx] != 0ULL) {
                atomicOr(d_overflow_flag, 1U);
            }
        }

        if (b + 1ULL == num_blocks && tid == 0U) {
            const u64 ex_final = static_cast<u64>(d_block_extra[num_blocks]);
            const u64 fc_lo = d_block_carry_lo[num_blocks - 1ULL] + ex_final;
            const u64 fc_hi =
                d_block_carry_hi[num_blocks - 1ULL] + ((fc_lo < ex_final) ? 1ULL : 0ULL);
            d_final_carry[0] = fc_lo;
            d_final_carry[1] = fc_hi;
            if ((m >= nout && (fc_lo != 0ULL || fc_hi != 0ULL)) ||
                (m + 1ULL == nout && fc_hi != 0ULL)) {
                atomicOr(d_overflow_flag, 1U);
            }
        }
        __syncthreads();
    }
}

// ---------------------------------------------------------------------------
// Dispatch helpers and RealCudaRuntimeOps
// ---------------------------------------------------------------------------

inline u32 bounded_grid_1d(size_t blocks) noexcept {
    const size_t capped = std::min<size_t>(blocks, size_t{65535});
    return static_cast<u32>(std::max<size_t>(capped, size_t{1}));
}

template <int PrimeIdx, bool Inverse>
void launch_col_stage(u64* d_buf,
                      size_t m,
                      u32 rad,
                      u32 log_rad,
                      size_t stride,
                      const u64* d_tw_r,
                      const RootPowTables* d_tw_sub,
                      u64 final_scale,
                      cudaStream_t stream) {
    const size_t sub_len = static_cast<size_t>(rad) * stride;
    const size_t num_subs = m / sub_len;
    if (rad <= 64U) {
        const size_t total_blocks = num_subs * (stride >> 5U);
        const dim3 grid(bounded_grid_1d(total_blocks));
        const dim3 block(32U, 8U);
        k_bailey_col_ntt_256<PrimeIdx, Inverse, 32U><<<grid, block, 0, stream>>>(
            d_buf, sub_len, rad, log_rad, stride, num_subs, d_tw_r, d_tw_sub, final_scale);
    } else {
        const size_t total_blocks = num_subs * (stride >> 4U);
        const dim3 grid(bounded_grid_1d(total_blocks));
        const dim3 block(16U, 16U);
        k_bailey_col_ntt_256<PrimeIdx, Inverse, 16U><<<grid, block, 0, stream>>>(
            d_buf, sub_len, rad, log_rad, stride, num_subs, d_tw_r, d_tw_sub, final_scale);
    }
    CUDA_CHECK(cudaGetLastError());
}

template <int PrimeIdx>
void dispatch_head_forward(const PrimeNttPlan& plan,
                           u64* d_buf,
                           const PrimeTwiddlePack* d_pack,
                           cudaStream_t stream) {
    if (plan.r0 <= 1ULL) {
        return;
    }
    const u32 blocks = bounded_grid_1d((plan.n2 + 255ULL) >> 8U);
    if (plan.r0 == 3ULL) {
        k_dft_head_15smooth_fwd<PrimeIdx, 3U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack);
    } else if (plan.r0 == 5ULL) {
        k_dft_head_15smooth_fwd<PrimeIdx, 5U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack);
    } else {
        k_dft_head_15smooth_fwd<PrimeIdx, 15U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack);
    }
    CUDA_CHECK(cudaGetLastError());
}

template <int PrimeIdx>
void dispatch_head_inverse(const PrimeNttPlan& plan,
                           u64* d_buf,
                           const PrimeTwiddlePack* d_pack,
                           cudaStream_t stream) {
    if (plan.r0 <= 1ULL) {
        return;
    }
    const u32 blocks = bounded_grid_1d((plan.n2 + 255ULL) >> 8U);
    if (plan.r0 == 3ULL) {
        k_dft_head_15smooth_inv<PrimeIdx, 3U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack, plan.inv_m_std);
    } else if (plan.r0 == 5ULL) {
        k_dft_head_15smooth_inv<PrimeIdx, 5U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack, plan.inv_m_std);
    } else {
        k_dft_head_15smooth_inv<PrimeIdx, 15U><<<blocks, 256U, 0, stream>>>(
            d_buf, static_cast<size_t>(plan.n2), d_pack, plan.inv_m_std);
    }
    CUDA_CHECK(cudaGetLastError());
}

template <int PrimeIdx>
void dispatch_ntt_forward_prime(const PrimeNttPlan& plan,
                                u64* d_buf,
                                const PrimeTwiddlePack* d_pack,
                                cudaStream_t stream) {
    if (plan.m <= 1ULL) {
        return;
    }
    dispatch_head_forward<PrimeIdx>(plan, d_buf, d_pack, stream);
    if (plan.n2 <= 1ULL) {
        return;
    }

    for (u32 s = 0U; s < plan.num_col_stages; ++s) {
        launch_col_stage<PrimeIdx, false>(d_buf, static_cast<size_t>(plan.m), plan.col_radices[s],
                                          plan.col_log_radices[s],
                                          static_cast<size_t>(plan.col_strides[s]),
                                          d_pack->col_tw_r[s], &d_pack->col_pow[s], 0ULL, stream);
    }

    if (plan.bailey_side == 0U) {
        const size_t num_rows = static_cast<size_t>(plan.m) / static_cast<size_t>(plan.row_len);
        const u32 rows_per_blk = 256U / plan.row_len;
        const size_t total_blocks =
            (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) / rows_per_blk;
        k_bailey_row_ntt_256<PrimeIdx, false><<<bounded_grid_1d(total_blocks), 128U, 0, stream>>>(
            d_buf, plan.row_len, plan.row_log_len, num_rows, d_pack->row_tw, 0ULL);
        CUDA_CHECK(cudaGetLastError());
    } else {
        const u32 side = plan.bailey_side;
        const size_t mat_elems = static_cast<size_t>(side) * static_cast<size_t>(side);
        const size_t num_mats = static_cast<size_t>(plan.m) / mat_elems;
        const u32 tiles_side = side >> 5U;
        const u32 pairs = (tiles_side * (tiles_side + 1U)) >> 1U;
        const dim3 t_grid(bounded_grid_1d(num_mats * static_cast<size_t>(pairs)));
        const dim3 t_block(32U, 8U);

        const size_t num_rows = static_cast<size_t>(plan.m) / static_cast<size_t>(side);
        const u32 rows_per_blk = 256U / side;
        const u32 r_grid =
            bounded_grid_1d((num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) / rows_per_blk);

        k_bailey_twiddle_transpose_32x33<PrimeIdx, false><<<t_grid, t_block, 0, stream>>>(
            d_buf, side, num_mats, &d_pack->bailey_pow, 0ULL);
        CUDA_CHECK(cudaGetLastError());

        k_bailey_row_ntt_256<PrimeIdx, false><<<r_grid, 128U, 0, stream>>>(
            d_buf, side, plan.bailey_log_side, num_rows, d_pack->row_tw, 0ULL);
        CUDA_CHECK(cudaGetLastError());

        k_bailey_twiddle_transpose_32x33<PrimeIdx, true><<<t_grid, t_block, 0, stream>>>(
            d_buf, side, num_mats, &d_pack->bailey_pow, 0ULL);
        CUDA_CHECK(cudaGetLastError());

        k_bailey_row_ntt_256<PrimeIdx, false><<<r_grid, 128U, 0, stream>>>(
            d_buf, side, plan.bailey_log_side, num_rows, d_pack->row_tw, 0ULL);
        CUDA_CHECK(cudaGetLastError());
    }
}

template <int PrimeIdx>
void dispatch_ntt_inverse_prime(const PrimeNttPlan& plan,
                                u64* d_buf,
                                const PrimeTwiddlePack* d_pack,
                                cudaStream_t stream) {
    if (plan.m <= 1ULL) {
        return;
    }
    const bool fuse_bottom = (plan.r0 == 1ULL && plan.num_col_stages == 0U);

    if (plan.n2 > 1ULL) {
        if (plan.bailey_side == 0U) {
            const size_t num_rows =
                static_cast<size_t>(plan.m) / static_cast<size_t>(plan.row_len);
            const u32 rows_per_blk = 256U / plan.row_len;
            const size_t total_blocks =
                (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) / rows_per_blk;
            k_bailey_row_ntt_256<PrimeIdx, true>
                <<<bounded_grid_1d(total_blocks), 128U, 0, stream>>>(
                    d_buf, plan.row_len, plan.row_log_len, num_rows, d_pack->row_tw,
                    fuse_bottom ? plan.inv_m_std : 0ULL);
            CUDA_CHECK(cudaGetLastError());
        } else {
            const u32 side = plan.bailey_side;
            const size_t mat_elems = static_cast<size_t>(side) * static_cast<size_t>(side);
            const size_t num_mats = static_cast<size_t>(plan.m) / mat_elems;
            const u32 tiles_side = side >> 5U;
            const u32 pairs = (tiles_side * (tiles_side + 1U)) >> 1U;
            const dim3 t_grid(bounded_grid_1d(num_mats * static_cast<size_t>(pairs)));
            const dim3 t_block(32U, 8U);

            const size_t num_rows = static_cast<size_t>(plan.m) / static_cast<size_t>(side);
            const u32 rows_per_blk = 256U / side;
            const u32 r_grid = bounded_grid_1d(
                (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) / rows_per_blk);

            k_bailey_row_ntt_256<PrimeIdx, true><<<r_grid, 128U, 0, stream>>>(
                d_buf, side, plan.bailey_log_side, num_rows, d_pack->row_tw, 0ULL);
            CUDA_CHECK(cudaGetLastError());

            k_bailey_twiddle_transpose_32x33<PrimeIdx, true><<<t_grid, t_block, 0, stream>>>(
                d_buf, side, num_mats, &d_pack->bailey_pow, 0ULL);
            CUDA_CHECK(cudaGetLastError());

            k_bailey_row_ntt_256<PrimeIdx, true><<<r_grid, 128U, 0, stream>>>(
                d_buf, side, plan.bailey_log_side, num_rows, d_pack->row_tw, 0ULL);
            CUDA_CHECK(cudaGetLastError());

            k_bailey_twiddle_transpose_32x33<PrimeIdx, false><<<t_grid, t_block, 0, stream>>>(
                d_buf, side, num_mats, &d_pack->bailey_pow,
                fuse_bottom ? plan.inv_m_std : 0ULL);
            CUDA_CHECK(cudaGetLastError());
        }

        for (u32 idx = plan.num_col_stages; idx-- > 0U;) {
            const bool fuse_col = (plan.r0 == 1ULL && idx == 0U);
            launch_col_stage<PrimeIdx, true>(
                d_buf, static_cast<size_t>(plan.m), plan.col_radices[idx],
                plan.col_log_radices[idx], static_cast<size_t>(plan.col_strides[idx]),
                d_pack->col_tw_r[idx], &d_pack->col_pow[idx], fuse_col ? plan.inv_m_std : 0ULL,
                stream);
        }
    }

    dispatch_head_inverse<PrimeIdx>(plan, d_buf, d_pack, stream);
}

template <int PrimeIdx>
void dispatch_ntt_sqr_roundtrip_prime(const PrimeNttPlan& plan,
                                      u64* d_buf,
                                      const PrimeTwiddlePack* d_pack_fwd,
                                      const PrimeTwiddlePack* d_pack_inv,
                                      cudaStream_t stream) {
    if (plan.bailey_side > 0U || plan.n2 <= 1ULL) {
        dispatch_ntt_forward_prime<PrimeIdx>(plan, d_buf, d_pack_fwd, stream);
        const u32 blocks = bounded_grid_1d((plan.m + 255ULL) >> 8U);
        k_pointwise_sqr_mul<PrimeIdx, true><<<blocks, 256U, 0, stream>>>(
            d_buf, nullptr, static_cast<size_t>(plan.m));
        CUDA_CHECK(cudaGetLastError());
        dispatch_ntt_inverse_prime<PrimeIdx>(plan, d_buf, d_pack_inv, stream);
        return;
    }

    // Fused path: head_fwd -> col_fwd* -> fused SMEM row_sqr_roundtrip -> col_inv* -> head_inv.
    dispatch_head_forward<PrimeIdx>(plan, d_buf, d_pack_fwd, stream);
    for (u32 s = 0U; s < plan.num_col_stages; ++s) {
        launch_col_stage<PrimeIdx, false>(
            d_buf, static_cast<size_t>(plan.m), plan.col_radices[s], plan.col_log_radices[s],
            static_cast<size_t>(plan.col_strides[s]), d_pack_fwd->col_tw_r[s],
            &d_pack_fwd->col_pow[s], 0ULL, stream);
    }

    const bool fuse_bottom = (plan.r0 == 1ULL && plan.num_col_stages == 0U);
    const size_t num_rows = static_cast<size_t>(plan.m) / static_cast<size_t>(plan.row_len);
    const u32 rows_per_blk = 256U / plan.row_len;
    const size_t total_blocks =
        (num_rows + static_cast<size_t>(rows_per_blk) - 1ULL) / rows_per_blk;
    k_bailey_row_sqr_roundtrip_256<PrimeIdx><<<bounded_grid_1d(total_blocks), 128U, 0, stream>>>(
        d_buf, plan.row_len, num_rows, d_pack_fwd->row_tw, d_pack_inv->row_tw,
        fuse_bottom ? plan.inv_m_std : 0ULL);
    CUDA_CHECK(cudaGetLastError());

    for (u32 idx = plan.num_col_stages; idx-- > 0U;) {
        const bool fuse_col = (plan.r0 == 1ULL && idx == 0U);
        launch_col_stage<PrimeIdx, true>(
            d_buf, static_cast<size_t>(plan.m), plan.col_radices[idx], plan.col_log_radices[idx],
            static_cast<size_t>(plan.col_strides[idx]), d_pack_inv->col_tw_r[idx],
            &d_pack_inv->col_pow[idx], fuse_col ? plan.inv_m_std : 0ULL, stream);
    }

    dispatch_head_inverse<PrimeIdx>(plan, d_buf, d_pack_inv, stream);
}

struct GarnerAuxLayout {
    u64* carry_lo;
    u64* carry_hi;
    u8* all_ones;
    u8* block_extra;
    u8* super_gen;
    u8* super_prop;
    u8* super_extra;
    size_t total_bytes;
};

inline GarnerAuxLayout compute_garner_aux_layout(size_t m, void* base_ptr) noexcept {
    const size_t num_blocks = (m + 1023U) >> 10U;
    const size_t num_super = (num_blocks + 2047U) >> 11U;
    auto* base = static_cast<u8*>(base_ptr);

    size_t off = 0;
    GarnerAuxLayout l{};
    l.carry_lo = reinterpret_cast<u64*>(base + off);
    off = align_up_256(off + num_blocks * sizeof(u64));
    l.carry_hi = reinterpret_cast<u64*>(base + off);
    off = align_up_256(off + num_blocks * sizeof(u64));
    l.all_ones = base + off;
    off = align_up_256(off + num_blocks);
    l.block_extra = base + off;
    off = align_up_256(off + num_blocks + 1U);
    l.super_gen = base + off;
    off = align_up_256(off + num_super);
    l.super_prop = base + off;
    off = align_up_256(off + num_super);
    l.super_extra = base + off;
    off = align_up_256(off + num_super + 1U);
    l.total_bytes = off;
    return l;
}

class RealCudaRuntimeOps final : public ICudaRuntimeOps {
public:
    void set_device(int device_id) override { CUDA_CHECK(cudaSetDevice(device_id)); }

    void mem_get_info(u64& free_bytes, u64& total_bytes) override {
        size_t f = 0;
        size_t t = 0;
        CUDA_CHECK(cudaMemGetInfo(&f, &t));
        free_bytes = static_cast<u64>(f);
        total_bytes = static_cast<u64>(t);
    }

    void* device_malloc(size_t bytes) override {
        void* p = nullptr;
        CUDA_CHECK(cudaMalloc(&p, bytes));
        return p;
    }

    void device_free(void* ptr) noexcept override {
        if (ptr != nullptr) {
            (void)cudaFree(ptr);
        }
    }

    void* host_alloc_pinned(size_t bytes) override {
        void* p = nullptr;
        CUDA_CHECK(cudaHostAlloc(&p, bytes, cudaHostAllocPortable));
        return p;
    }

    void host_free_pinned(void* ptr) noexcept override {
        if (ptr != nullptr) {
            (void)cudaFreeHost(ptr);
        }
    }

    CudaStreamHandle stream_create() override {
        cudaStream_t s = nullptr;
        CUDA_CHECK(cudaStreamCreateWithFlags(&s, cudaStreamNonBlocking));
        return static_cast<CudaStreamHandle>(s);
    }

    void stream_destroy(CudaStreamHandle s) noexcept override {
        if (s != nullptr) {
            (void)cudaStreamDestroy(static_cast<cudaStream_t>(s));
        }
    }

    void stream_synchronize(CudaStreamHandle s) override {
        CUDA_CHECK(cudaStreamSynchronize(static_cast<cudaStream_t>(s)));
    }

    CudaEventHandle event_create() override {
        cudaEvent_t e = nullptr;
        CUDA_CHECK(cudaEventCreateWithFlags(&e, cudaEventDisableTiming));
        return static_cast<CudaEventHandle>(e);
    }

    void event_destroy(CudaEventHandle e) noexcept override {
        if (e != nullptr) {
            (void)cudaEventDestroy(static_cast<cudaEvent_t>(e));
        }
    }

    void event_record(CudaEventHandle e, CudaStreamHandle s) override {
        CUDA_CHECK(cudaEventRecord(static_cast<cudaEvent_t>(e), static_cast<cudaStream_t>(s)));
    }

    void event_synchronize(CudaEventHandle e) override {
        CUDA_CHECK(cudaEventSynchronize(static_cast<cudaEvent_t>(e)));
    }

    void stream_wait_event(CudaStreamHandle s, CudaEventHandle e) override {
        CUDA_CHECK(
            cudaStreamWaitEvent(static_cast<cudaStream_t>(s), static_cast<cudaEvent_t>(e), 0U));
    }

    void memcpy_h2d_async(void* dst,
                          const void* src,
                          size_t bytes,
                          CudaStreamHandle s) override {
        CUDA_CHECK(cudaMemcpyAsync(dst, src, bytes, cudaMemcpyHostToDevice,
                                   static_cast<cudaStream_t>(s)));
    }

    void memcpy_d2h_async(void* dst,
                          const void* src,
                          size_t bytes,
                          CudaStreamHandle s) override {
        CUDA_CHECK(cudaMemcpyAsync(dst, src, bytes, cudaMemcpyDeviceToHost,
                                   static_cast<cudaStream_t>(s)));
    }

    void memset_async(void* dst, int val, size_t bytes, CudaStreamHandle s) override {
        CUDA_CHECK(cudaMemsetAsync(dst, val, bytes, static_cast<cudaStream_t>(s)));
    }

    size_t required_garner_aux_bytes(size_t m) const noexcept override {
        return compute_garner_aux_layout(m, nullptr).total_bytes;
    }

    void launch_reduce_pad(int prime_idx,
                           const u64* d_src,
                           size_t n_src,
                           u64* d_dst,
                           size_t m,
                           CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        const u32 blocks = bounded_grid_1d((m + 255U) >> 8U);
        if (prime_idx == 0) {
            k_reduce_pad_u64<0><<<blocks, 256U, 0, stream>>>(d_src, n_src, d_dst, m);
        } else if (prime_idx == 1) {
            k_reduce_pad_u64<1><<<blocks, 256U, 0, stream>>>(d_src, n_src, d_dst, m);
        } else {
            k_reduce_pad_u64<2><<<blocks, 256U, 0, stream>>>(d_src, n_src, d_dst, m);
        }
        CUDA_CHECK(cudaGetLastError());
    }

    void launch_reduce_from_tail(int prime_idx,
                                 u64* d_buf,
                                 size_t nb,
                                 size_t m,
                                 CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        const u32 blocks = bounded_grid_1d((nb + 255U) >> 8U);
        if (prime_idx == 0) {
            k_reduce_from_tail<0><<<blocks, 256U, 0, stream>>>(d_buf, nb, m);
        } else if (prime_idx == 1) {
            k_reduce_from_tail<1><<<blocks, 256U, 0, stream>>>(d_buf, nb, m);
        } else {
            k_reduce_from_tail<2><<<blocks, 256U, 0, stream>>>(d_buf, nb, m);
        }
        CUDA_CHECK(cudaGetLastError());
        if (m > nb) {
            CUDA_CHECK(cudaMemsetAsync(d_buf + nb, 0, (m - nb) * sizeof(u64), stream));
        }
    }

    void launch_ntt_forward(const PrimeNttPlan& plan,
                            u64* d_buf,
                            const PrimeTwiddlePack* d_pack,
                            CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        if (plan.prime_idx == 0) {
            dispatch_ntt_forward_prime<0>(plan, d_buf, d_pack, stream);
        } else if (plan.prime_idx == 1) {
            dispatch_ntt_forward_prime<1>(plan, d_buf, d_pack, stream);
        } else {
            dispatch_ntt_forward_prime<2>(plan, d_buf, d_pack, stream);
        }
    }

    void launch_ntt_inverse(const PrimeNttPlan& plan,
                            u64* d_buf,
                            const PrimeTwiddlePack* d_pack,
                            CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        if (plan.prime_idx == 0) {
            dispatch_ntt_inverse_prime<0>(plan, d_buf, d_pack, stream);
        } else if (plan.prime_idx == 1) {
            dispatch_ntt_inverse_prime<1>(plan, d_buf, d_pack, stream);
        } else {
            dispatch_ntt_inverse_prime<2>(plan, d_buf, d_pack, stream);
        }
    }

    void launch_ntt_sqr_roundtrip(const PrimeNttPlan& plan,
                                  u64* d_buf,
                                  const PrimeTwiddlePack* d_pack_fwd,
                                  const PrimeTwiddlePack* d_pack_inv,
                                  CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        if (plan.prime_idx == 0) {
            dispatch_ntt_sqr_roundtrip_prime<0>(plan, d_buf, d_pack_fwd, d_pack_inv, stream);
        } else if (plan.prime_idx == 1) {
            dispatch_ntt_sqr_roundtrip_prime<1>(plan, d_buf, d_pack_fwd, d_pack_inv, stream);
        } else {
            dispatch_ntt_sqr_roundtrip_prime<2>(plan, d_buf, d_pack_fwd, d_pack_inv, stream);
        }
    }

    void launch_pointwise_sqr_mul(int prime_idx,
                                  u64* d_a,
                                  const u64* d_b,
                                  size_t m,
                                  bool is_square,
                                  CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        const u32 blocks = bounded_grid_1d((m + 255U) >> 8U);
        if (prime_idx == 0) {
            if (is_square) {
                k_pointwise_sqr_mul<0, true><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            } else {
                k_pointwise_sqr_mul<0, false><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            }
        } else if (prime_idx == 1) {
            if (is_square) {
                k_pointwise_sqr_mul<1, true><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            } else {
                k_pointwise_sqr_mul<1, false><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            }
        } else {
            if (is_square) {
                k_pointwise_sqr_mul<2, true><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            } else {
                k_pointwise_sqr_mul<2, false><<<blocks, 256U, 0, stream>>>(d_a, d_b, m);
            }
        }
        CUDA_CHECK(cudaGetLastError());
    }

    void launch_gpu_garner_carry(const u64* d_r1,
                                 const u64* d_r2,
                                 const u64* d_r3,
                                 size_t m,
                                 u64* d_out,
                                 size_t nout,
                                 void* d_garner_aux,
                                 size_t aux_bytes,
                                 u32* d_overflow_flag,
                                 u64* d_final_carry,
                                 CudaStreamHandle s) override {
        auto stream = static_cast<cudaStream_t>(s);
        const GarnerAuxLayout aux = compute_garner_aux_layout(m, d_garner_aux);
        if (aux_bytes < aux.total_bytes) {
            throw std::runtime_error("GPU-Garner auxiliary buffer smaller than required");
        }

        const size_t num_blocks = (m + 1023U) >> 10U;
        const u32 grid_blocks = bounded_grid_1d(num_blocks);

        k_gpu_garner_local<<<grid_blocks, 256U, 0, stream>>>(
            d_r1, d_r2, d_r3, m, d_out, aux.carry_lo, aux.carry_hi, aux.all_ones);
        CUDA_CHECK(cudaGetLastError());

        const size_t num_super = (num_blocks + 2047U) >> 11U;
        if (num_super > 2048U) {
            throw std::runtime_error("GPU-Garner block count exceeds 2-level scan limit");
        }
        if (num_super <= 1U) {
            k_gpu_carry_scan_blocks<<<1U, 256U, 0, stream>>>(
                d_out, m, aux.carry_lo, aux.carry_hi, aux.all_ones, nullptr, nullptr, nullptr,
                num_blocks, aux.block_extra, nullptr, nullptr, 0);
            CUDA_CHECK(cudaGetLastError());
        } else {
            k_gpu_carry_scan_blocks<<<static_cast<u32>(num_super), 256U, 0, stream>>>(
                d_out, m, aux.carry_lo, aux.carry_hi, aux.all_ones, nullptr, nullptr, nullptr,
                num_blocks, aux.block_extra, aux.super_gen, aux.super_prop, 0);
            CUDA_CHECK(cudaGetLastError());

            k_gpu_carry_scan_blocks<<<1U, 256U, 0, stream>>>(
                nullptr, 0U, nullptr, nullptr, nullptr, aux.super_gen, aux.super_prop, nullptr,
                num_super, aux.super_extra, nullptr, nullptr, 1);
            CUDA_CHECK(cudaGetLastError());

            k_gpu_carry_scan_blocks<<<static_cast<u32>(num_super), 256U, 0, stream>>>(
                d_out, m, aux.carry_lo, aux.carry_hi, aux.all_ones, nullptr, nullptr,
                aux.super_extra, num_blocks, aux.block_extra, nullptr, nullptr, 0);
            CUDA_CHECK(cudaGetLastError());
        }

        k_gpu_carry_propagate<<<grid_blocks, 256U, 0, stream>>>(
            d_out, m, nout, aux.carry_lo, aux.carry_hi, aux.block_extra, d_overflow_flag,
            d_final_carry);
        CUDA_CHECK(cudaGetLastError());
    }
};

}  // namespace

std::unique_ptr<ICudaRuntimeOps> make_real_cuda_runtime() {
    return std::make_unique<RealCudaRuntimeOps>();
}

CudaLeafEngine::CudaLeafEngine(const CudaLeafConfig& cfg,
                               titan::common::ThreadPool& fallback_pool)
    : CudaLeafEngine(cfg, fallback_pool, make_real_cuda_runtime()) {}

}  // namespace titan::cuda
