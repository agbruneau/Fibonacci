#include "ntt_3p64.cuh"
#include "primes_device.cuh"

#include <algorithm>
#include <array>
#include <atomic>
#include <stdexcept>
#include <string>
#include <vector>

namespace fib::cuda3p {

namespace {

std::atomic<const NttContext*> g_const_owner{nullptr};

inline void check_cuda(cudaError_t err, const char* what) {
    if (err != cudaSuccess) {
        throw std::runtime_error(std::string(what) + ": " + cudaGetErrorString(err));
    }
}

uint64_t sat_mul64(uint64_t a, uint64_t b) noexcept {
    if (a == 0ULL || b == 0ULL) {
        return 0ULL;
    }
    if (a > UINT64_MAX / b) {
        return UINT64_MAX;
    }
    return a * b;
}

uint64_t sat_add64(uint64_t a, uint64_t b) noexcept {
    if (a > UINT64_MAX - b) {
        return UINT64_MAX;
    }
    return a + b;
}

uint64_t mul_permille64(uint64_t v, uint64_t permille) noexcept {
    const unsigned __int128 prod =
        static_cast<unsigned __int128>(v) * static_cast<unsigned __int128>(permille);
    const unsigned __int128 q = prod / 1000ULL;
    return (q > UINT64_MAX) ? UINT64_MAX : static_cast<uint64_t>(q);
}

uint64_t ceil_to_step64(uint64_t v, uint64_t step) noexcept {
    if (step == 0ULL || v == 0ULL) {
        return v;
    }
    const uint64_t rem = v % step;
    if (rem == 0ULL) {
        return v;
    }
    return sat_add64(v, step - rem);
}

uint64_t round_nearest_step64(uint64_t v, uint64_t step) noexcept {
    if (step == 0ULL || v == 0ULL) {
        return v;
    }
    const uint64_t rem = v % step;
    if (rem * 2ULL >= step) {
        return sat_add64(v, step - rem);
    }
    return v - rem;
}

uint64_t apply_vram_guard_margin(uint64_t raw) noexcept {
    if (raw == UINT64_MAX) {
        return UINT64_MAX;
    }
    if (raw < 3ULL * kGiB) {
        const uint64_t guarded = sat_add64(raw, kGiB / 10ULL);
        return round_nearest_step64(guarded, kGiB / 10ULL);
    }
    if (raw < 12ULL * kGiB) {
        const uint64_t guarded = mul_permille64(raw, 1035ULL);
        return ceil_to_step64(guarded, kGiB / 20ULL);
    }
    const uint64_t guarded = mul_permille64(raw, 1028ULL);
    return ceil_to_step64(guarded, kGiB / 2ULL);
}

uint32_t ctz_u64(uint64_t v) noexcept {
    uint32_t c = 0U;
    while ((v & 1ULL) == 0ULL) {
        v >>= 1U;
        ++c;
    }
    return c;
}

} // namespace

const char* vram_tier_name(VRAMTier tier) noexcept {
    switch (tier) {
    case VRAMTier::C0Direct:
        return "C(0-direct)";
    case VRAMTier::C0Kara:
        return "C(0-kara)";
    case VRAMTier::Ci2Buf:
        return "C(i)-2buf";
    case VRAMTier::CiPlus:
        return "C(i)+";
    case VRAMTier::CiiB:
        return "C(ii-b)";
    case VRAMTier::Ci:
        return "C(i)";
    case VRAMTier::Ciii:
        return "C(iii)";
    }
    return "unknown";
}

uint64_t limbs_for_fib(uint64_t n) noexcept {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (n <= 2ULL) {
        return 1ULL;
    }
    const unsigned __int128 prod =
        static_cast<unsigned __int128>(n) * static_cast<unsigned __int128>(6942419136306173ULL);
    uint64_t bitlen = static_cast<uint64_t>(prod / 10000000000000000ULL);
    if (bitlen == 0ULL) {
        bitlen = 1ULL;
    }
    return (bitlen - 1ULL) / 64ULL + 1ULL;
}

uint64_t next_5smooth(uint64_t target) noexcept {
    if (target <= 1024ULL) {
        return 1024ULL;
    }
    uint64_t best = UINT64_MAX;
    for (uint64_t mult : {1ULL, 3ULL, 5ULL}) {
        uint64_t cand = mult;
        while (cand < target) {
            if (cand > UINT64_MAX / 2ULL) {
                cand = UINT64_MAX;
                break;
            }
            cand *= 2ULL;
        }
        if (cand >= target && cand < best) {
            best = cand;
        }
    }
    return best;
}

uint64_t v_budget_bytes(uint64_t vram_free_bytes) noexcept {
    if (vram_free_bytes <= kGiB) {
        return 0ULL;
    }
    const uint64_t minus1g = vram_free_bytes - kGiB;
    const uint64_t pct92 = (vram_free_bytes / 100ULL) * 92ULL + ((vram_free_bytes % 100ULL) * 92ULL) / 100ULL;
    return (pct92 < minus1g) ? pct92 : minus1g;
}

uint64_t req_tier_guard_bytes(VRAMTier tier, uint64_t max_n) noexcept {
    const uint64_t limbs_half = limbs_for_fib(max_n / 2ULL + (max_n & 1ULL));
    uint64_t min_fft = sat_mul64(limbs_half, 2ULL);
    if (min_fft < 1024ULL) {
        min_fft = 1024ULL;
    }
    const uint64_t nfft = next_5smooth(min_fft);
    const uint64_t b_direct = sat_mul64(nfft, 8ULL);
    const uint64_t b_kara = b_direct / 2ULL;
    const uint64_t b_op = sat_mul64(limbs_half, 8ULL);
    const uint64_t b_half = b_op / 2ULL;

    uint64_t raw = 0ULL;
    switch (tier) {
    case VRAMTier::C0Direct:
        raw = sat_add64(sat_add64(sat_mul64(b_direct, 3ULL), sat_mul64(b_op, 2ULL)),
                        kCudaOverheadBytes);
        break;
    case VRAMTier::C0Kara:
        raw = sat_add64(sat_add64(sat_mul64(b_kara, 5ULL), sat_mul64(b_op, 2ULL)),
                        kCudaOverheadBytes);
        break;
    case VRAMTier::Ci2Buf:
        raw = sat_add64(sat_add64(sat_mul64(b_direct, 2ULL), b_op), kCudaOverheadBytes);
        break;
    case VRAMTier::CiPlus:
        raw = sat_add64(sat_add64(b_direct, b_op), kCudaOverheadBytes);
        break;
    case VRAMTier::CiiB:
        raw = sat_add64(sat_add64(sat_mul64(b_kara, 2ULL), b_half), kCudaOverheadBytes);
        break;
    case VRAMTier::Ci:
        raw = sat_add64(b_direct, kCudaOverheadBytes);
        break;
    case VRAMTier::Ciii:
        return (220ULL * kGiB) / 100ULL;
    }
    return apply_vram_guard_margin(raw);
}

VRAMTier select_vram_tier(uint64_t vram_free_bytes, uint64_t max_n, uint64_t* out_budget,
                          uint64_t* out_req) noexcept {
    const uint64_t budget = v_budget_bytes(vram_free_bytes);
    if (out_budget != nullptr) {
        *out_budget = budget;
    }
    static constexpr VRAMTier kOrderedTiers[] = {
        VRAMTier::C0Direct,
        VRAMTier::C0Kara,
        VRAMTier::Ci2Buf,
        VRAMTier::CiPlus,
        VRAMTier::Ci,
        VRAMTier::CiiB,
    };
    uint64_t last_req = 0ULL;
    for (VRAMTier candidate : kOrderedTiers) {
        const uint64_t req = req_tier_guard_bytes(candidate, max_n);
        last_req = req;
        if (budget >= req) {
            if (out_req != nullptr) {
                *out_req = req;
            }
            return candidate;
        }
    }
    if (out_req != nullptr) {
        *out_req = last_req;
    }
    return VRAMTier::Ciii;
}

NttGeometry compute_ntt_geometry(uint64_t n) {
    if (n < 1024ULL) {
        throw std::invalid_argument("ntt length N must be >= 1024");
    }
    const uint32_t k = ctz_u64(n);
    if (k > 32U || k < 8U) {
        throw std::invalid_argument("ntt 2-adic exponent out of range [8, 32]");
    }
    const uint64_t r0 = n >> k;
    if (r0 != 1ULL && r0 != 3ULL && r0 != 5ULL) {
        throw std::invalid_argument("ntt length N must equal m * 2^k with m in {1, 3, 5}");
    }
    NttGeometry g{};
    g.n = n;
    g.r0 = r0;
    g.k = k;
    g.k1 = k / 2U;
    g.k2 = k - g.k1;
    g.n1 = 1ULL << g.k1;
    g.m_row = 1ULL << g.k2;
    g.n2 = r0 * g.m_row;

    if (g.n1 <= 128ULL) {
        g.c1 = g.n1;
        g.c2 = 1ULL;
        g.log2_c1 = g.k1;
        g.log2_c2 = 0U;
    } else if (g.n1 <= 4096ULL) {
        g.c2 = 64ULL;
        g.log2_c2 = 6U;
        g.c1 = g.n1 >> 6U;
        g.log2_c1 = g.k1 - 6U;
    } else if (g.n1 <= 16384ULL) {
        g.c2 = 128ULL;
        g.log2_c2 = 7U;
        g.c1 = g.n1 >> 7U;
        g.log2_c1 = g.k1 - 7U;
    } else {
        g.c2 = 256ULL;
        g.log2_c2 = 8U;
        g.c1 = g.n1 >> 8U;
        g.log2_c1 = g.k1 - 8U;
    }

    if (g.m_row <= 1024ULL) {
        g.r2 = g.m_row;
        g.log2_r2 = g.k2;
        g.r1 = 1ULL;
        g.log2_r1 = 0U;
    } else {
        g.r2 = 1024ULL;
        g.log2_r2 = 10U;
        g.r1 = g.m_row >> 10U;
        g.log2_r1 = g.k2 - 10U;
    }
    return g;
}

// ---------- Device constant symbols (<= 16.5 KiB total) ----------
__constant__ uint64_t c_omega_pow[2][4][256];
__constant__ uint64_t c_omega32[2];
__constant__ uint64_t c_r5[5];
__constant__ uint64_t c_r3[2];

namespace {

__device__ __forceinline__ uint32_t d_bitrev(uint32_t v, uint32_t bits) {
    if (bits == 0U) {
        return 0U;
    }
    return __brev(v) >> (32U - bits);
}

__device__ __forceinline__ uint32_t d_bitrev_r4(uint32_t v, uint32_t bits) {
    uint32_t res = 0U;
    while (bits >= 2U) {
        res = (res << 2U) | (v & 3U);
        v >>= 2U;
        bits -= 2U;
    }
    if (bits != 0U) {
        res = (res << 1U) | (v & 1U);
    }
    return res;
}

template <int PrimeIdx>
__device__ __forceinline__ uint64_t d_eval_omega_pow(const uint64_t* __restrict__ d_omega_pow,
                                                     uint64_t exp, int dir) {
    const uint64_t* base = d_omega_pow + static_cast<uint32_t>(dir) * 1024U;
    const uint64_t t0 = __ldg(&base[exp & 0xFFULL]);
    const uint64_t t1 = __ldg(&base[256U + ((exp >> 8U) & 0xFFULL)]);
    const uint64_t t2 = __ldg(&base[512U + ((exp >> 16U) & 0xFFULL)]);
    const uint64_t t3 = __ldg(&base[768U + ((exp >> 24U) & 0xFFULL)]);
    uint64_t acc = cuda::d_mul_domain<PrimeIdx>(t0, t1);
    const uint64_t hi = cuda::d_mul_domain<PrimeIdx>(t2, t3);
    acc = cuda::d_mul_domain<PrimeIdx>(acc, hi);
    if ((exp >> 32U) != 0ULL) {
        acc = cuda::d_mul_domain<PrimeIdx>(acc, c_omega32[dir]);
    }
    return acc;
}

template <uint64_t P>
__device__ __forceinline__ uint64_t d_tw_m_fwd(const uint64_t* __restrict__ d_tw_m, uint64_t e,
                                                uint64_t half_m) {
    return (e < half_m) ? __ldg(&d_tw_m[e]) : (P - __ldg(&d_tw_m[e - half_m]));
}

template <uint64_t P>
__device__ __forceinline__ uint64_t d_tw_m_inv_nz(const uint64_t* __restrict__ d_tw_m, uint64_t e,
                                                    uint64_t half_m, uint64_t m_row) {
    return (e <= half_m) ? (P - __ldg(&d_tw_m[half_m - e])) : __ldg(&d_tw_m[m_row - e]);
}

template <uint64_t P>
__device__ __forceinline__ uint64_t d_tw_m_inv(const uint64_t* __restrict__ d_tw_m, uint64_t e,
                                                 uint64_t half_m, uint64_t m_row, uint64_t unity) {
    if (e == 0ULL) {
        return unity;
    }
    return d_tw_m_inv_nz<P>(d_tw_m, e, half_m, m_row);
}

__device__ __forceinline__ uint64_t d_perm_row_to_k1(uint64_t row_idx, uint64_t c2,
                                                     uint32_t log2_c1, uint32_t log2_c2) {
    if (c2 <= 1ULL) {
        return row_idx;
    }
    const uint64_t c2_mask = c2 - 1ULL;
    return ((row_idx & c2_mask) << log2_c1) | (row_idx >> log2_c2);
}

template <int PrimeIdx>
__device__ __forceinline__ void d_winograd5_core(uint64_t& x0, uint64_t& x1, uint64_t& x2,
                                                  uint64_t& x3, uint64_t& x4, bool fwd) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint64_t t1 = cuda::d_add_mod<P>(x1, x4);
    const uint64_t t2 = cuda::d_add_mod<P>(x2, x3);
    const uint64_t t3 = cuda::d_sub_mod<P>(x1, x4);
    const uint64_t t4 = cuda::d_sub_mod<P>(x2, x3);
    const uint64_t t5 = cuda::d_add_mod<P>(t1, t2);

    const uint64_t y0 = cuda::d_add_mod<P>(x0, t5);
    const uint64_t m1 = cuda::d_mul_domain<PrimeIdx>(c_r5[0], t5);
    const uint64_t m2 = cuda::d_mul_domain<PrimeIdx>(c_r5[1], cuda::d_sub_mod<P>(t1, t2));
    const uint64_t m3 = cuda::d_mul_domain<PrimeIdx>(c_r5[2], cuda::d_add_mod<P>(t3, t4));
    const uint64_t m4 = cuda::d_mul_domain<PrimeIdx>(c_r5[3], t3);
    const uint64_t m5 = cuda::d_mul_domain<PrimeIdx>(c_r5[4], t4);

    const uint64_t r1 = cuda::d_add_mod<P>(y0, m1);
    const uint64_t e1 = cuda::d_add_mod<P>(r1, m2);
    const uint64_t e2 = cuda::d_sub_mod<P>(r1, m2);
    const uint64_t o1 = cuda::d_add_mod<P>(m3, m4);
    const uint64_t o2 = cuda::d_add_mod<P>(m3, m5);

    x0 = y0;
    if (fwd) {
        x1 = cuda::d_add_mod<P>(e1, o1);
        x4 = cuda::d_sub_mod<P>(e1, o1);
        x2 = cuda::d_add_mod<P>(e2, o2);
        x3 = cuda::d_sub_mod<P>(e2, o2);
    } else {
        x1 = cuda::d_sub_mod<P>(e1, o1);
        x4 = cuda::d_add_mod<P>(e1, o1);
        x2 = cuda::d_sub_mod<P>(e2, o2);
        x3 = cuda::d_add_mod<P>(e2, o2);
    }
}

template <int PrimeIdx>
__device__ __forceinline__ void d_radix3_core(uint64_t& x0, uint64_t& x1, uint64_t& x2, bool fwd) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint64_t t1 = cuda::d_add_mod<P>(x1, x2);
    const uint64_t t2 = cuda::d_sub_mod<P>(x1, x2);
    const uint64_t y0 = cuda::d_add_mod<P>(x0, t1);
    const uint64_t m1 = cuda::d_mul_domain<PrimeIdx>(c_r3[0], t1);
    const uint64_t m2 = cuda::d_mul_domain<PrimeIdx>(c_r3[1], t2);
    const uint64_t r1 = cuda::d_add_mod<P>(y0, m1);
    x0 = y0;
    if (fwd) {
        x1 = cuda::d_add_mod<P>(r1, m2);
        x2 = cuda::d_sub_mod<P>(r1, m2);
    } else {
        x1 = cuda::d_sub_mod<P>(r1, m2);
        x2 = cuda::d_add_mod<P>(r1, m2);
    }
}

__device__ __forceinline__ uint32_t d_smem_idx(uint32_t i) {
    return i + (i >> 5U);
}

__device__ __forceinline__ uint32_t d_smem_sw(uint32_t i) {
    return i ^ ((i >> 2U) & 0xCU);
}

__device__ __forceinline__ void d_warp_transpose_4x4(uint64_t& y0, uint64_t& y1,
                                                     uint64_t& y2, uint64_t& y3,
                                                     uint32_t p) {
    auto pick = [&](uint32_t idx) -> uint64_t {
        switch (idx) {
        case 0U: return y0;
        case 1U: return y1;
        case 2U: return y2;
        default: return y3;
        }
    };
    const uint64_t v0 = pick(p);
    const uint64_t v1 = __shfl_xor_sync(0xFFFFFFFFU, pick(p ^ 1U), 1);
    const uint64_t v2 = __shfl_xor_sync(0xFFFFFFFFU, pick(p ^ 2U), 2);
    const uint64_t v3 = __shfl_xor_sync(0xFFFFFFFFU, pick(p ^ 3U), 3);

    auto map_v = [&](uint32_t j) -> uint64_t {
        switch (p ^ j) {
        case 0U: return v0;
        case 1U: return v1;
        case 2U: return v2;
        default: return v3;
        }
    };
    y0 = map_v(0U);
    y1 = map_v(1U);
    y2 = map_v(2U);
    y3 = map_v(3U);
}

template <int PrimeIdx>
__device__ __forceinline__ void d_smem_dif_radix4_2(uint64_t* smem,
                                                     const uint64_t* __restrict__ d_tw_m,
                                                     uint32_t r2, uint32_t log2_r2, uint64_t m_row,
                                                     uint64_t w4_fwd, uint32_t tid) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint32_t num_q = r2 >> 2U;
    for (uint32_t len = r2; len >= 4U; len >>= 2U) {
        const uint32_t q = len >> 2U;
        const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
        if (tid < num_q) {
            const uint32_t pos = tid & (q - 1U);
            const uint32_t base = ((tid - pos) << 2U) + pos;

            const uint64_t x0 = smem[d_smem_idx(base)];
            const uint64_t x1 = smem[d_smem_idx(base + q)];
            const uint64_t x2 = smem[d_smem_idx(base + 2U * q)];
            const uint64_t x3 = smem[d_smem_idx(base + 3U * q)];

            const uint64_t t0 = cuda::d_add_mod<P>(x0, x2);
            const uint64_t t1 = cuda::d_add_mod<P>(x1, x3);
            const uint64_t t2 = cuda::d_sub_mod<P>(x0, x2);
            const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(x1, x3, w4_fwd);

            const uint64_t y0 = cuda::d_add_mod<P>(t0, t1);
            const uint64_t y1_raw = cuda::d_add_mod<P>(t2, t3);
            const uint64_t y2_raw = cuda::d_sub_mod<P>(t0, t1);
            const uint64_t y3_raw = cuda::d_sub_mod<P>(t2, t3);

            const uint64_t e1 = static_cast<uint64_t>(pos) * tw_step;
            const uint64_t w1 = d_tw_m[e1];
            const uint64_t w2 = d_tw_m[e1 << 1U];
            const uint64_t w3 = cuda::d_mul_domain<PrimeIdx>(w1, w2);

            smem[d_smem_idx(base)] = y0;
            smem[d_smem_idx(base + q)] = cuda::d_mul_domain<PrimeIdx>(y1_raw, w1);
            smem[d_smem_idx(base + 2U * q)] = cuda::d_mul_domain<PrimeIdx>(y2_raw, w2);
            smem[d_smem_idx(base + 3U * q)] = cuda::d_mul_domain<PrimeIdx>(y3_raw, w3);
        }
        __syncthreads();
    }
    if ((log2_r2 & 1U) != 0U) {
        if (tid < (r2 >> 1U)) {
            const uint32_t i0 = tid << 1U;
            const uint32_t i1 = i0 + 1U;
            const uint64_t x0 = smem[d_smem_idx(i0)];
            const uint64_t x1 = smem[d_smem_idx(i1)];
            smem[d_smem_idx(i0)] = cuda::d_add_mod<P>(x0, x1);
            smem[d_smem_idx(i1)] = cuda::d_sub_mod<P>(x0, x1);
        }
        __syncthreads();
    }
}

template <int PrimeIdx>
__device__ __forceinline__ void d_smem_dit_radix4_2(uint64_t* smem,
                                                     const uint64_t* __restrict__ d_tw_m,
                                                     uint32_t r2, uint32_t log2_r2, uint64_t m_row,
                                                     uint64_t w4_fwd, uint32_t tid) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint64_t half_m = m_row >> 1U;
    uint32_t start_len = 4U;

    if ((log2_r2 & 1U) != 0U) {
        if (tid < (r2 >> 1U)) {
            const uint32_t i0 = tid << 1U;
            const uint32_t i1 = i0 + 1U;
            const uint64_t x0 = smem[d_smem_idx(i0)];
            const uint64_t x1 = smem[d_smem_idx(i1)];
            smem[d_smem_idx(i0)] = cuda::d_add_mod<P>(x0, x1);
            smem[d_smem_idx(i1)] = cuda::d_sub_mod<P>(x0, x1);
        }
        __syncthreads();
        start_len = 8U;
    }

    const uint32_t num_q = r2 >> 2U;
    for (uint32_t len = start_len; len <= r2; len <<= 2U) {
        const uint32_t q = len >> 2U;
        const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
        if (tid < num_q) {
            const uint32_t pos = tid & (q - 1U);
            const uint32_t base = ((tid - pos) << 2U) + pos;

            const uint64_t x0 = smem[d_smem_idx(base)];
            uint64_t x1 = smem[d_smem_idx(base + q)];
            uint64_t x2 = smem[d_smem_idx(base + 2U * q)];
            uint64_t x3 = smem[d_smem_idx(base + 3U * q)];

            if (pos != 0U) {
                const uint64_t e1 = static_cast<uint64_t>(pos) * tw_step;
                const uint64_t w1 = P - d_tw_m[half_m - e1];
                const uint64_t w2 = P - d_tw_m[half_m - (e1 << 1U)];
                const uint64_t w3 = cuda::d_mul_domain<PrimeIdx>(w1, w2);
                x1 = cuda::d_mul_domain<PrimeIdx>(x1, w1);
                x2 = cuda::d_mul_domain<PrimeIdx>(x2, w2);
                x3 = cuda::d_mul_domain<PrimeIdx>(x3, w3);
            }

            const uint64_t t0 = cuda::d_add_mod<P>(x0, x2);
            const uint64_t t1 = cuda::d_add_mod<P>(x1, x3);
            const uint64_t t2 = cuda::d_sub_mod<P>(x0, x2);
            const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(x1, x3, w4_fwd);

            smem[d_smem_idx(base)] = cuda::d_add_mod<P>(t0, t1);
            smem[d_smem_idx(base + q)] = cuda::d_add_mod<P>(t2, t3);
            smem[d_smem_idx(base + 2U * q)] = cuda::d_sub_mod<P>(t0, t1);
            smem[d_smem_idx(base + 3U * q)] = cuda::d_sub_mod<P>(t2, t3);
        }
        __syncthreads();
    }
}

} // namespace

// ======================== Kernels ========================

template <int PrimeIdx>
__global__ void k_reduce_and_zero(const uint64_t* src, uint64_t l_limbs,
                                  uint64_t* dst, uint64_t n) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    for (uint64_t idx = static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        if (idx < l_limbs) {
            dst[idx] = cuda::d_reduce_u64<P>(src[idx]);
        } else {
            dst[idx] = 0ULL;
        }
    }
}

template <int PrimeIdx>
__global__ void k_reduce_sum_and_zero(const uint64_t* __restrict__ a0, uint64_t l0,
                                      const uint64_t* __restrict__ a1, uint64_t l1,
                                      uint64_t* dst, uint64_t n) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint64_t max_l = (l0 > l1) ? l0 : l1;
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    for (uint64_t idx = static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        if (idx < max_l) {
            const uint64_t v0 = (idx < l0) ? cuda::d_reduce_u64<P>(a0[idx]) : 0ULL;
            const uint64_t v1 = (idx < l1) ? cuda::d_reduce_u64<P>(a1[idx]) : 0ULL;
            dst[idx] = cuda::d_add_mod<P>(v0, v1);
        } else {
            dst[idx] = 0ULL;
        }
    }
}

template <int PrimeIdx, bool Fwd, int PassKind>
__global__ void k_ntt_col_sub(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                              uint64_t n2, uint64_t m_row, uint32_t l_sub, uint32_t log2_l,
                              uint64_t other_dim, uint64_t w4_fwd, uint64_t ratio_n1,
                              uint64_t unity) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    extern __shared__ uint64_t smem[];

    const uint32_t tx = threadIdx.x; // 0..7 (2 columns each => 16 columns total)
    const uint32_t ty = threadIdx.y; // 0..31
    const uint64_t tile_idx = static_cast<uint64_t>(blockIdx.x);
    const uint64_t other_idx = static_cast<uint64_t>(blockIdx.y);
    const uint64_t n2_pair = tile_idx * 16ULL + static_cast<uint64_t>(tx) * 2ULL;
    const uint64_t half_m = m_row >> 1U;

    if constexpr (PassKind != 1) {
        (void)ratio_n1;
    }
    if constexpr (Fwd) {
        (void)unity;
    }

    if (n2_pair + 1ULL < n2) {
        for (uint32_t i = ty; i < l_sub; i += 32U) {
            const uint64_t row = (PassKind == 2)
                                     ? (other_idx * static_cast<uint64_t>(l_sub) + static_cast<uint64_t>(i))
                                     : (static_cast<uint64_t>(i) * other_dim + other_idx);
            const ulonglong2 pair =
                *reinterpret_cast<const ulonglong2*>(&d_buf[row * n2 + n2_pair]);
            uint64_t vx = pair.x;
            uint64_t vy = pair.y;
            if constexpr (!Fwd && PassKind == 1) {
                const uint64_t tw = d_tw_m_inv<P>(
                    d_tw_m, (static_cast<uint64_t>(i) * other_idx) * ratio_n1, half_m, m_row,
                    unity);
                vx = cuda::d_mul_domain<PrimeIdx>(vx, tw);
                vy = cuda::d_mul_domain<PrimeIdx>(vy, tw);
            }
            const uint32_t br = d_bitrev_r4(i, log2_l);
            smem[br * 16U + tx * 2U] = vx;
            smem[br * 16U + tx * 2U + 1U] = vy;
        }
    }
    __syncthreads();

    const uint32_t tid = ty * 8U + tx;
    const uint32_t col = tid & 15U;
    const uint32_t bt = tid >> 4U;

    uint32_t start_s = 0U;
    if ((log2_l & 1U) != 0U) {
        const uint32_t half_sub = l_sub >> 1U;
        for (uint32_t b = bt; b < half_sub; b += 16U) {
            const uint32_t i0 = b << 1U;
            const uint32_t i1 = i0 + 1U;
            const uint64_t u = smem[i0 * 16U + col];
            const uint64_t v = smem[i1 * 16U + col];
            smem[i0 * 16U + col] = cuda::d_add_mod<P>(u, v);
            smem[i1 * 16U + col] = cuda::d_sub_mod<P>(u, v);
        }
        __syncthreads();
        start_s = 1U;
    }

    const uint32_t num_q = l_sub >> 2U;
    for (uint32_t s = start_s; s < log2_l; s += 2U) {
        const uint32_t q = 1U << s;
        const uint32_t len = q << 2U;
        const uint64_t tw_step = m_row / static_cast<uint64_t>(len);

        for (uint32_t b = bt; b < num_q; b += 16U) {
            const uint32_t pos = b & (q - 1U);
            const uint32_t base = ((b - pos) << 2U) + pos;

            const uint64_t a0 = smem[base * 16U + col];
            uint64_t a1 = smem[(base + q) * 16U + col];
            uint64_t a2 = smem[(base + 2U * q) * 16U + col];
            uint64_t a3 = smem[(base + 3U * q) * 16U + col];

            if (pos != 0U) {
                const uint64_t e1 = static_cast<uint64_t>(pos) * tw_step;
                uint64_t w1, w2, w3;
                if constexpr (Fwd) {
                    w1 = __ldg(&d_tw_m[e1]);
                    w2 = __ldg(&d_tw_m[e1 << 1U]);
                    w3 = d_tw_m_fwd<P>(d_tw_m, e1 * 3ULL, half_m);
                } else {
                    w1 = P - __ldg(&d_tw_m[half_m - e1]);
                    w2 = P - __ldg(&d_tw_m[half_m - (e1 << 1U)]);
                    w3 = d_tw_m_inv_nz<P>(d_tw_m, e1 * 3ULL, half_m, m_row);
                }
                a1 = cuda::d_mul_domain<PrimeIdx>(a1, w1);
                a2 = cuda::d_mul_domain<PrimeIdx>(a2, w2);
                a3 = cuda::d_mul_domain<PrimeIdx>(a3, w3);
            }

            const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
            const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
            const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
            const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, Fwd>(a1, a3, w4_fwd);

            smem[base * 16U + col] = cuda::d_add_mod<P>(t0, t1);
            smem[(base + q) * 16U + col] = cuda::d_add_mod<P>(t2, t3);
            smem[(base + 2U * q) * 16U + col] = cuda::d_sub_mod<P>(t0, t1);
            smem[(base + 3U * q) * 16U + col] = cuda::d_sub_mod<P>(t2, t3);
        }
        __syncthreads();
    }

    if (n2_pair + 1ULL < n2) {
        for (uint32_t i = ty; i < l_sub; i += 32U) {
            uint64_t vx = smem[i * 16U + tx * 2U];
            uint64_t vy = smem[i * 16U + tx * 2U + 1U];
            if constexpr (Fwd && PassKind == 1) {
                const uint64_t tw = d_tw_m_fwd<P>(
                    d_tw_m, (static_cast<uint64_t>(i) * other_idx) * ratio_n1, half_m);
                vx = cuda::d_mul_domain<PrimeIdx>(vx, tw);
                vy = cuda::d_mul_domain<PrimeIdx>(vy, tw);
            }
            const uint64_t row = (PassKind == 2)
                                     ? (other_idx * static_cast<uint64_t>(l_sub) + static_cast<uint64_t>(i))
                                     : (static_cast<uint64_t>(i) * other_dim + other_idx);
            *reinterpret_cast<ulonglong2*>(&d_buf[row * n2 + n2_pair]) = make_ulonglong2(vx, vy);
        }
    }
}

template <int PrimeIdx, bool Fwd, bool FusedR1>
__global__ void k_row_radix5_head(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                                  const uint64_t* __restrict__ d_tw_n1,
                                  const uint64_t* __restrict__ d_omega_pow, uint64_t n1,
                                  uint64_t n2, uint64_t m_row, uint32_t r1, uint32_t log2_r1,
                                  uint64_t r2, uint64_t c2, uint32_t log2_c1, uint32_t log2_c2,
                                  uint64_t m_tiles, uint64_t w4_fwd, uint64_t unity,
                                  uint64_t row_offset) {
    if constexpr (!FusedR1) {
        (void)d_tw_m;
        (void)n1;
        (void)r1;
        (void)log2_r1;
        (void)r2;
        (void)w4_fwd;
        (void)unity;
        const uint64_t row_idx = static_cast<uint64_t>(blockIdx.x) / m_tiles;
        const uint64_t m = (static_cast<uint64_t>(blockIdx.x) % m_tiles) *
                               static_cast<uint64_t>(blockDim.x) +
                           static_cast<uint64_t>(threadIdx.x);
        if (row_idx >= n1 || m >= m_row) {
            return;
        }

        uint64_t* row_ptr = d_buf + row_idx * n2;
        const uint64_t k1 = d_perm_row_to_k1(row_offset + row_idx, c2, log2_c1, log2_c2);
        uint64_t x0, x1, x2, x3, x4;

        if constexpr (Fwd) {
            const uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 0);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 0);
            const uint64_t ws2 = cuda::d_mul_domain<PrimeIdx>(w_step, w_step);
            const uint64_t ws3 = cuda::d_mul_domain<PrimeIdx>(w_step, ws2);
            const uint64_t ws4 = cuda::d_mul_domain<PrimeIdx>(ws2, ws2);
            x0 = cuda::d_mul_domain<PrimeIdx>(row_ptr[0ULL * m_row + m], w);
            x1 = cuda::d_mul_domain<PrimeIdx>(row_ptr[1ULL * m_row + m],
                                              cuda::d_mul_domain<PrimeIdx>(w, w_step));
            x2 = cuda::d_mul_domain<PrimeIdx>(row_ptr[2ULL * m_row + m],
                                              cuda::d_mul_domain<PrimeIdx>(w, ws2));
            x3 = cuda::d_mul_domain<PrimeIdx>(row_ptr[3ULL * m_row + m],
                                              cuda::d_mul_domain<PrimeIdx>(w, ws3));
            x4 = cuda::d_mul_domain<PrimeIdx>(row_ptr[4ULL * m_row + m],
                                              cuda::d_mul_domain<PrimeIdx>(w, ws4));

            d_winograd5_core<PrimeIdx>(x0, x1, x2, x3, x4, true);

            const uint64_t wr = __ldg(&d_tw_n1[m]);
            const uint64_t wr2 = cuda::d_mul_domain<PrimeIdx>(wr, wr);
            const uint64_t wr3 = cuda::d_mul_domain<PrimeIdx>(wr, wr2);
            const uint64_t wr4 = cuda::d_mul_domain<PrimeIdx>(wr2, wr2);
            row_ptr[0ULL * m_row + m] = x0;
            row_ptr[1ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x1, wr);
            row_ptr[2ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x2, wr2);
            row_ptr[3ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x3, wr3);
            row_ptr[4ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x4, wr4);
        } else {
            const uint64_t wr = __ldg(&d_tw_n1[m_row + m]);
            const uint64_t wr2 = cuda::d_mul_domain<PrimeIdx>(wr, wr);
            const uint64_t wr3 = cuda::d_mul_domain<PrimeIdx>(wr, wr2);
            const uint64_t wr4 = cuda::d_mul_domain<PrimeIdx>(wr2, wr2);
            x0 = row_ptr[0ULL * m_row + m];
            x1 = cuda::d_mul_domain<PrimeIdx>(row_ptr[1ULL * m_row + m], wr);
            x2 = cuda::d_mul_domain<PrimeIdx>(row_ptr[2ULL * m_row + m], wr2);
            x3 = cuda::d_mul_domain<PrimeIdx>(row_ptr[3ULL * m_row + m], wr3);
            x4 = cuda::d_mul_domain<PrimeIdx>(row_ptr[4ULL * m_row + m], wr4);

            d_winograd5_core<PrimeIdx>(x0, x1, x2, x3, x4, false);

            const uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 1);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 1);
            const uint64_t ws2 = cuda::d_mul_domain<PrimeIdx>(w_step, w_step);
            const uint64_t ws3 = cuda::d_mul_domain<PrimeIdx>(w_step, ws2);
            const uint64_t ws4 = cuda::d_mul_domain<PrimeIdx>(ws2, ws2);
            row_ptr[0ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x0, w);
            row_ptr[1ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x1, cuda::d_mul_domain<PrimeIdx>(w, w_step));
            row_ptr[2ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x2, cuda::d_mul_domain<PrimeIdx>(w, ws2));
            row_ptr[3ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x3, cuda::d_mul_domain<PrimeIdx>(w, ws3));
            row_ptr[4ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x4, cuda::d_mul_domain<PrimeIdx>(w, ws4));
        }
        return;
    }

    (void)n1;
    (void)m_tiles;
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    __shared__ uint64_t smem[5U * 16U * 32U]; // 20 KiB for r1 <= 16, w_tile = 32

    const uint32_t tx = threadIdx.x; // j2 offset in [0, 31]
    const uint32_t ty = threadIdx.y; // [0, blockDim.y - 1]
    const uint32_t threads_y = blockDim.y;
    const uint64_t row_idx = static_cast<uint64_t>(blockIdx.y);
    const uint64_t j2 = static_cast<uint64_t>(blockIdx.x) * 32ULL + static_cast<uint64_t>(tx);
    uint64_t* row_ptr = d_buf + row_idx * n2;
    const uint64_t k1 = d_perm_row_to_k1(row_offset + row_idx, c2, log2_c1, log2_c2);
    const uint64_t half_m = m_row >> 1U;

    if constexpr (Fwd) {
        const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 0);
        const uint64_t ws2 = cuda::d_mul_domain<PrimeIdx>(w_step, w_step);
        const uint64_t ws3 = cuda::d_mul_domain<PrimeIdx>(w_step, ws2);
        const uint64_t ws4 = cuda::d_mul_domain<PrimeIdx>(ws2, ws2);
        const uint64_t w_jump =
            d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * static_cast<uint64_t>(threads_y) * r2, 0);
        uint64_t w = (ty < r1)
                         ? d_eval_omega_pow<PrimeIdx>(
                               d_omega_pow, k1 * (static_cast<uint64_t>(ty) * r2 + j2), 0)
                         : 0ULL;
        for (uint32_t j1 = ty; j1 < r1; j1 += threads_y) {
            const uint64_t m = static_cast<uint64_t>(j1) * r2 + j2;
            const uint64_t r0v = row_ptr[0ULL * m_row + m];
            const uint64_t r1v = row_ptr[1ULL * m_row + m];
            const uint64_t r2v = row_ptr[2ULL * m_row + m];
            const uint64_t r3v = row_ptr[3ULL * m_row + m];
            const uint64_t r4v = row_ptr[4ULL * m_row + m];
            const uint64_t wr = __ldg(&d_tw_n1[m]);
            uint64_t x0 = cuda::d_mul_domain<PrimeIdx>(r0v, w);
            uint64_t x1 = cuda::d_mul_domain<PrimeIdx>(r1v, cuda::d_mul_domain<PrimeIdx>(w, w_step));
            uint64_t x2 = cuda::d_mul_domain<PrimeIdx>(r2v, cuda::d_mul_domain<PrimeIdx>(w, ws2));
            uint64_t x3 = cuda::d_mul_domain<PrimeIdx>(r3v, cuda::d_mul_domain<PrimeIdx>(w, ws3));
            uint64_t x4 = cuda::d_mul_domain<PrimeIdx>(r4v, cuda::d_mul_domain<PrimeIdx>(w, ws4));

            d_winograd5_core<PrimeIdx>(x0, x1, x2, x3, x4, true);

            const uint64_t wr2 = cuda::d_mul_domain<PrimeIdx>(wr, wr);
            const uint64_t wr3 = cuda::d_mul_domain<PrimeIdx>(wr, wr2);
            const uint64_t wr4 = cuda::d_mul_domain<PrimeIdx>(wr2, wr2);
            const uint32_t br = d_bitrev_r4(j1, log2_r1);
            smem[(0U * r1 + br) * 32U + tx] = x0;
            smem[(1U * r1 + br) * 32U + tx] = cuda::d_mul_domain<PrimeIdx>(x1, wr);
            smem[(2U * r1 + br) * 32U + tx] = cuda::d_mul_domain<PrimeIdx>(x2, wr2);
            smem[(3U * r1 + br) * 32U + tx] = cuda::d_mul_domain<PrimeIdx>(x3, wr3);
            smem[(4U * r1 + br) * 32U + tx] = cuda::d_mul_domain<PrimeIdx>(x4, wr4);
            if (j1 + threads_y < r1) {
                w = cuda::d_mul_domain<PrimeIdx>(w, w_jump);
            }
        }
        __syncthreads();

        uint32_t start_s = 0U;
        if ((log2_r1 & 1U) != 0U) {
            const uint32_t half_r1 = r1 >> 1U;
            for (uint32_t bf = ty; bf < 5U * half_r1; bf += threads_y) {
                const uint32_t k0 = bf / half_r1;
                const uint32_t b = bf & (half_r1 - 1U);
                const uint32_t i0 = b << 1U;
                const uint32_t base = k0 * r1;
                const uint64_t u = smem[(base + i0) * 32U + tx];
                const uint64_t v = smem[(base + i0 + 1U) * 32U + tx];
                smem[(base + i0) * 32U + tx] = cuda::d_add_mod<P>(u, v);
                smem[(base + i0 + 1U) * 32U + tx] = cuda::d_sub_mod<P>(u, v);
            }
            __syncthreads();
            start_s = 1U;
        }

        const uint32_t num_q = r1 >> 2U;
        for (uint32_t s = start_s; s < log2_r1; s += 2U) {
            const uint32_t q = 1U << s;
            const uint32_t len = q << 2U;
            const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
            for (uint32_t bf = ty; bf < 5U * num_q; bf += threads_y) {
                const uint32_t k0 = bf / num_q;
                const uint32_t b = bf & (num_q - 1U);
                const uint32_t pos = b & (q - 1U);
                const uint32_t base_i = ((b - pos) << 2U) + pos;
                const uint32_t off = k0 * r1;
                const uint64_t a0 = smem[(off + base_i) * 32U + tx];
                uint64_t a1 = smem[(off + base_i + q) * 32U + tx];
                uint64_t a2 = smem[(off + base_i + 2U * q) * 32U + tx];
                uint64_t a3 = smem[(off + base_i + 3U * q) * 32U + tx];
                if (pos != 0U) {
                    const uint64_t e1 = static_cast<uint64_t>(pos) * tw_step;
                    a1 = cuda::d_mul_domain<PrimeIdx>(a1, __ldg(&d_tw_m[e1]));
                    a2 = cuda::d_mul_domain<PrimeIdx>(a2, __ldg(&d_tw_m[e1 << 1U]));
                    a3 = cuda::d_mul_domain<PrimeIdx>(a3, d_tw_m_fwd<P>(d_tw_m, e1 * 3ULL, half_m));
                }
                const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
                const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
                const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
                const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(a1, a3, w4_fwd);
                smem[(off + base_i) * 32U + tx] = cuda::d_add_mod<P>(t0, t1);
                smem[(off + base_i + q) * 32U + tx] = cuda::d_add_mod<P>(t2, t3);
                smem[(off + base_i + 2U * q) * 32U + tx] = cuda::d_sub_mod<P>(t0, t1);
                smem[(off + base_i + 3U * q) * 32U + tx] = cuda::d_sub_mod<P>(t2, t3);
            }
            __syncthreads();
        }

        for (uint32_t k2a = ty; k2a < r1; k2a += threads_y) {
            const uint64_t m = static_cast<uint64_t>(k2a) * r2 + j2;
            const uint64_t tw = d_tw_m_fwd<P>(d_tw_m, static_cast<uint64_t>(k2a) * j2, half_m);
            for (uint32_t k0 = 0U; k0 < 5U; ++k0) {
                row_ptr[static_cast<uint64_t>(k0) * m_row + m] =
                    cuda::d_mul_domain<PrimeIdx>(smem[(k0 * r1 + k2a) * 32U + tx], tw);
            }
        }
    } else {
        for (uint32_t k2a = ty; k2a < r1; k2a += threads_y) {
            const uint64_t m = static_cast<uint64_t>(k2a) * r2 + j2;
            const uint64_t tw =
                d_tw_m_inv<P>(d_tw_m, static_cast<uint64_t>(k2a) * j2, half_m, m_row, unity);
            const uint32_t br = d_bitrev_r4(k2a, log2_r1);
            for (uint32_t k0 = 0U; k0 < 5U; ++k0) {
                smem[(k0 * r1 + br) * 32U + tx] = cuda::d_mul_domain<PrimeIdx>(
                    row_ptr[static_cast<uint64_t>(k0) * m_row + m], tw);
            }
        }
        __syncthreads();

        uint32_t start_s = 0U;
        if ((log2_r1 & 1U) != 0U) {
            const uint32_t half_r1 = r1 >> 1U;
            for (uint32_t bf = ty; bf < 5U * half_r1; bf += threads_y) {
                const uint32_t k0 = bf / half_r1;
                const uint32_t b = bf & (half_r1 - 1U);
                const uint32_t i0 = b << 1U;
                const uint32_t base = k0 * r1;
                const uint64_t u = smem[(base + i0) * 32U + tx];
                const uint64_t v = smem[(base + i0 + 1U) * 32U + tx];
                smem[(base + i0) * 32U + tx] = cuda::d_add_mod<P>(u, v);
                smem[(base + i0 + 1U) * 32U + tx] = cuda::d_sub_mod<P>(u, v);
            }
            __syncthreads();
            start_s = 1U;
        }

        const uint32_t num_q = r1 >> 2U;
        for (uint32_t s = start_s; s < log2_r1; s += 2U) {
            const uint32_t q = 1U << s;
            const uint32_t len = q << 2U;
            const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
            for (uint32_t bf = ty; bf < 5U * num_q; bf += threads_y) {
                const uint32_t k0 = bf / num_q;
                const uint32_t b = bf & (num_q - 1U);
                const uint32_t pos = b & (q - 1U);
                const uint32_t base_i = ((b - pos) << 2U) + pos;
                const uint32_t off = k0 * r1;
                const uint64_t a0 = smem[(off + base_i) * 32U + tx];
                uint64_t a1 = smem[(off + base_i + q) * 32U + tx];
                uint64_t a2 = smem[(off + base_i + 2U * q) * 32U + tx];
                uint64_t a3 = smem[(off + base_i + 3U * q) * 32U + tx];
                if (pos != 0U) {
                    const uint64_t e1 = static_cast<uint64_t>(pos) * tw_step;
                    a1 = cuda::d_mul_domain<PrimeIdx>(a1, P - __ldg(&d_tw_m[half_m - e1]));
                    a2 = cuda::d_mul_domain<PrimeIdx>(a2, P - __ldg(&d_tw_m[half_m - (e1 << 1U)]));
                    a3 = cuda::d_mul_domain<PrimeIdx>(a3, d_tw_m_inv<P>(d_tw_m, e1 * 3ULL, half_m, m_row, unity));
                }
                const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
                const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
                const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
                const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(a1, a3, w4_fwd);
                smem[(off + base_i) * 32U + tx] = cuda::d_add_mod<P>(t0, t1);
                smem[(off + base_i + q) * 32U + tx] = cuda::d_add_mod<P>(t2, t3);
                smem[(off + base_i + 2U * q) * 32U + tx] = cuda::d_sub_mod<P>(t0, t1);
                smem[(off + base_i + 3U * q) * 32U + tx] = cuda::d_sub_mod<P>(t2, t3);
            }
            __syncthreads();
        }

        const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 1);
        const uint64_t ws2 = cuda::d_mul_domain<PrimeIdx>(w_step, w_step);
        const uint64_t ws3 = cuda::d_mul_domain<PrimeIdx>(w_step, ws2);
        const uint64_t ws4 = cuda::d_mul_domain<PrimeIdx>(ws2, ws2);
        const uint64_t w_jump =
            d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * static_cast<uint64_t>(threads_y) * r2, 1);
        uint64_t w = (ty < r1)
                         ? d_eval_omega_pow<PrimeIdx>(
                               d_omega_pow, k1 * (static_cast<uint64_t>(ty) * r2 + j2), 1)
                         : 0ULL;
        for (uint32_t j1 = ty; j1 < r1; j1 += threads_y) {
            const uint64_t m = static_cast<uint64_t>(j1) * r2 + j2;
            const uint64_t wr = __ldg(&d_tw_n1[m_row + m]);
            const uint64_t wr2 = cuda::d_mul_domain<PrimeIdx>(wr, wr);
            const uint64_t wr3 = cuda::d_mul_domain<PrimeIdx>(wr, wr2);
            const uint64_t wr4 = cuda::d_mul_domain<PrimeIdx>(wr2, wr2);
            uint64_t x0 = smem[(0U * r1 + j1) * 32U + tx];
            uint64_t x1 = cuda::d_mul_domain<PrimeIdx>(smem[(1U * r1 + j1) * 32U + tx], wr);
            uint64_t x2 = cuda::d_mul_domain<PrimeIdx>(smem[(2U * r1 + j1) * 32U + tx], wr2);
            uint64_t x3 = cuda::d_mul_domain<PrimeIdx>(smem[(3U * r1 + j1) * 32U + tx], wr3);
            uint64_t x4 = cuda::d_mul_domain<PrimeIdx>(smem[(4U * r1 + j1) * 32U + tx], wr4);

            d_winograd5_core<PrimeIdx>(x0, x1, x2, x3, x4, false);

            row_ptr[0ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x0, w);
            row_ptr[1ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x1, cuda::d_mul_domain<PrimeIdx>(w, w_step));
            row_ptr[2ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x2, cuda::d_mul_domain<PrimeIdx>(w, ws2));
            row_ptr[3ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x3, cuda::d_mul_domain<PrimeIdx>(w, ws3));
            row_ptr[4ULL * m_row + m] =
                cuda::d_mul_domain<PrimeIdx>(x4, cuda::d_mul_domain<PrimeIdx>(w, ws4));
            if (j1 + threads_y < r1) {
                w = cuda::d_mul_domain<PrimeIdx>(w, w_jump);
            }
        }
    }
}

template <int PrimeIdx, bool Fwd, bool FusedR1>
__global__ void k_row_radix3_head(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                                  const uint64_t* __restrict__ d_tw_n1,
                                  const uint64_t* __restrict__ d_omega_pow, uint64_t n1,
                                  uint64_t n2, uint64_t m_row, uint32_t r1, uint32_t log2_r1,
                                  uint64_t r2, uint64_t c2, uint32_t log2_c1, uint32_t log2_c2,
                                  uint64_t m_tiles, uint64_t unity, uint64_t row_offset) {
    if constexpr (!FusedR1) {
        (void)d_tw_m;
        (void)n1;
        (void)r1;
        (void)log2_r1;
        (void)r2;
        (void)unity;
        const uint64_t row_idx = static_cast<uint64_t>(blockIdx.x) / m_tiles;
        const uint64_t m = (static_cast<uint64_t>(blockIdx.x) % m_tiles) *
                               static_cast<uint64_t>(blockDim.x) +
                           static_cast<uint64_t>(threadIdx.x);
        if (row_idx >= n1 || m >= m_row) {
            return;
        }

        uint64_t* row_ptr = d_buf + row_idx * n2;
        const uint64_t k1 = d_perm_row_to_k1(row_offset + row_idx, c2, log2_c1, log2_c2);
        uint64_t x0, x1, x2;

        if constexpr (Fwd) {
            uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 0);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 0);
            x0 = cuda::d_mul_domain<PrimeIdx>(row_ptr[0ULL * m_row + m], w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            x1 = cuda::d_mul_domain<PrimeIdx>(row_ptr[1ULL * m_row + m], w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            x2 = cuda::d_mul_domain<PrimeIdx>(row_ptr[2ULL * m_row + m], w);

            d_radix3_core<PrimeIdx>(x0, x1, x2, true);

            const uint64_t wr = __ldg(&d_tw_n1[m]);
            row_ptr[0ULL * m_row + m] = x0;
            row_ptr[1ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x1, wr);
            row_ptr[2ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x2, cuda::d_mul_domain<PrimeIdx>(wr, wr));
        } else {
            const uint64_t wr = __ldg(&d_tw_n1[m_row + m]);
            x0 = row_ptr[0ULL * m_row + m];
            x1 = cuda::d_mul_domain<PrimeIdx>(row_ptr[1ULL * m_row + m], wr);
            x2 = cuda::d_mul_domain<PrimeIdx>(row_ptr[2ULL * m_row + m], cuda::d_mul_domain<PrimeIdx>(wr, wr));

            d_radix3_core<PrimeIdx>(x0, x1, x2, false);

            uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 1);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 1);
            row_ptr[0ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x0, w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            row_ptr[1ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x1, w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            row_ptr[2ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x2, w);
        }
        return;
    }

    (void)n1;
    (void)m_tiles;
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    __shared__ uint64_t smem[3U * 16U * 16U]; // 6 KiB for r1 <= 16, w_tile = 16

    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;
    const uint64_t row_idx = static_cast<uint64_t>(blockIdx.x);
    const uint64_t j2 = static_cast<uint64_t>(blockIdx.y) * 16ULL + static_cast<uint64_t>(tx);
    uint64_t* row_ptr = d_buf + row_idx * n2;
    const uint64_t k1 = d_perm_row_to_k1(row_offset + row_idx, c2, log2_c1, log2_c2);
    const uint64_t half_m = m_row >> 1U;

    if constexpr (Fwd) {
        if (ty < r1) {
            const uint64_t m = static_cast<uint64_t>(ty) * r2 + j2;
            uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 0);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 0);
            uint64_t x0 = cuda::d_mul_domain<PrimeIdx>(row_ptr[0ULL * m_row + m], w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            uint64_t x1 = cuda::d_mul_domain<PrimeIdx>(row_ptr[1ULL * m_row + m], w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            uint64_t x2 = cuda::d_mul_domain<PrimeIdx>(row_ptr[2ULL * m_row + m], w);

            d_radix3_core<PrimeIdx>(x0, x1, x2, true);

            const uint64_t wr = __ldg(&d_tw_n1[m]);
            const uint32_t br = d_bitrev(ty, log2_r1);
            smem[(0U * r1 + br) * 16U + tx] = x0;
            smem[(1U * r1 + br) * 16U + tx] = cuda::d_mul_domain<PrimeIdx>(x1, wr);
            smem[(2U * r1 + br) * 16U + tx] =
                cuda::d_mul_domain<PrimeIdx>(x2, cuda::d_mul_domain<PrimeIdx>(wr, wr));
        }
        __syncthreads();

        const uint32_t half_r1 = r1 >> 1U;
        for (uint32_t s = 0U; s < log2_r1; ++s) {
            const uint32_t half = 1U << s;
            const uint32_t len = half << 1U;
            const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
            for (uint32_t bf = ty; bf < 3U * half_r1; bf += 16U) {
                const uint32_t k0 = bf / half_r1;
                const uint32_t b = bf & (half_r1 - 1U);
                const uint32_t pos = b & (half - 1U);
                const uint32_t i0 = ((b - pos) << 1U) + pos;
                const uint32_t i1 = i0 + half;
                const uint64_t w = __ldg(&d_tw_m[static_cast<uint64_t>(pos) * tw_step]);
                const uint32_t base = k0 * r1;
                const uint64_t u = smem[(base + i0) * 16U + tx];
                const uint64_t v = cuda::d_mul_domain<PrimeIdx>(smem[(base + i1) * 16U + tx], w);
                smem[(base + i0) * 16U + tx] = cuda::d_add_mod<P>(u, v);
                smem[(base + i1) * 16U + tx] = cuda::d_sub_mod<P>(u, v);
            }
            __syncthreads();
        }

        if (ty < r1) {
            const uint64_t m = static_cast<uint64_t>(ty) * r2 + j2;
            const uint64_t tw = d_tw_m_fwd<P>(d_tw_m, static_cast<uint64_t>(ty) * j2, half_m);
            for (uint32_t k0 = 0U; k0 < 3U; ++k0) {
                row_ptr[static_cast<uint64_t>(k0) * m_row + m] =
                    cuda::d_mul_domain<PrimeIdx>(smem[(k0 * r1 + ty) * 16U + tx], tw);
            }
        }
    } else {
        if (ty < r1) {
            const uint64_t m = static_cast<uint64_t>(ty) * r2 + j2;
            const uint64_t tw =
                d_tw_m_inv<P>(d_tw_m, static_cast<uint64_t>(ty) * j2, half_m, m_row, unity);
            const uint32_t br = d_bitrev(ty, log2_r1);
            for (uint32_t k0 = 0U; k0 < 3U; ++k0) {
                smem[(k0 * r1 + br) * 16U + tx] = cuda::d_mul_domain<PrimeIdx>(
                    row_ptr[static_cast<uint64_t>(k0) * m_row + m], tw);
            }
        }
        __syncthreads();

        const uint32_t half_r1 = r1 >> 1U;
        for (uint32_t s = 0U; s < log2_r1; ++s) {
            const uint32_t half = 1U << s;
            const uint32_t len = half << 1U;
            const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
            for (uint32_t bf = ty; bf < 3U * half_r1; bf += 16U) {
                const uint32_t k0 = bf / half_r1;
                const uint32_t b = bf & (half_r1 - 1U);
                const uint32_t pos = b & (half - 1U);
                const uint32_t i0 = ((b - pos) << 1U) + pos;
                const uint32_t i1 = i0 + half;
                const uint64_t e = static_cast<uint64_t>(pos) * tw_step;
                const uint64_t w = (e == 0ULL) ? unity : (P - __ldg(&d_tw_m[half_m - e]));
                const uint32_t base = k0 * r1;
                const uint64_t u = smem[(base + i0) * 16U + tx];
                const uint64_t v = cuda::d_mul_domain<PrimeIdx>(smem[(base + i1) * 16U + tx], w);
                smem[(base + i0) * 16U + tx] = cuda::d_add_mod<P>(u, v);
                smem[(base + i1) * 16U + tx] = cuda::d_sub_mod<P>(u, v);
            }
            __syncthreads();
        }

        if (ty < r1) {
            const uint64_t m = static_cast<uint64_t>(ty) * r2 + j2;
            const uint64_t wr = __ldg(&d_tw_n1[m_row + m]);
            uint64_t x0 = smem[(0U * r1 + ty) * 16U + tx];
            uint64_t x1 = cuda::d_mul_domain<PrimeIdx>(smem[(1U * r1 + ty) * 16U + tx], wr);
            uint64_t x2 = cuda::d_mul_domain<PrimeIdx>(
                smem[(2U * r1 + ty) * 16U + tx], cuda::d_mul_domain<PrimeIdx>(wr, wr));

            d_radix3_core<PrimeIdx>(x0, x1, x2, false);

            uint64_t w = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m, 1);
            const uint64_t w_step = d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * m_row, 1);
            row_ptr[0ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x0, w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            row_ptr[1ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x1, w);
            w = cuda::d_mul_domain<PrimeIdx>(w, w_step);
            row_ptr[2ULL * m_row + m] = cuda::d_mul_domain<PrimeIdx>(x2, w);
        }
    }
}

template <int PrimeIdx, bool Fwd, bool ApplyStep2>
__global__ void k_row_col(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                          const uint64_t* __restrict__ d_omega_pow, uint64_t r0, uint64_t m_row,
                          uint32_t r1, uint32_t log2_r1, uint64_t r2, uint64_t c2,
                          uint32_t log2_c1, uint32_t log2_c2, uint64_t unity, uint64_t row_offset) {
    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    extern __shared__ uint64_t smem[];

    constexpr uint32_t kWTile = 32U;
    const uint64_t seg_idx = static_cast<uint64_t>(blockIdx.x);
    const uint64_t j2 = static_cast<uint64_t>(blockIdx.y) * kWTile +
                        static_cast<uint64_t>(threadIdx.x);
    const uint32_t tx = threadIdx.x;
    const uint32_t ty = threadIdx.y;
    const uint32_t threads_y = blockDim.y;
    const uint64_t half_m = m_row >> 1U;

    uint64_t* seg_ptr = d_buf + seg_idx * m_row;
    const uint64_t k1 = ApplyStep2
                            ? d_perm_row_to_k1(row_offset + (seg_idx / r0), c2, log2_c1, log2_c2)
                            : 0ULL;

    if constexpr (Fwd) {
        for (uint32_t j1 = ty; j1 < r1; j1 += threads_y) {
            uint64_t val = seg_ptr[static_cast<uint64_t>(j1) * r2 + j2];
            if constexpr (ApplyStep2) {
                const uint64_t w = d_eval_omega_pow<PrimeIdx>(
                    d_omega_pow, k1 * (static_cast<uint64_t>(j1) * r2 + j2), 0);
                val = cuda::d_mul_domain<PrimeIdx>(val, w);
            }
            const uint32_t br = d_bitrev(j1, log2_r1);
            smem[br * kWTile + tx] = val;
        }
    } else {
        for (uint32_t k2a = ty; k2a < r1; k2a += threads_y) {
            uint64_t val = seg_ptr[static_cast<uint64_t>(k2a) * r2 + j2];
            const uint64_t tw = d_tw_m_inv<P>(d_tw_m, static_cast<uint64_t>(k2a) * j2, half_m,
                                              m_row, unity);
            val = cuda::d_mul_domain<PrimeIdx>(val, tw);
            const uint32_t br = d_bitrev(k2a, log2_r1);
            smem[br * kWTile + tx] = val;
        }
    }
    __syncthreads();

    const uint32_t half_r1 = r1 >> 1U;
    for (uint32_t s = 0U; s < log2_r1; ++s) {
        const uint32_t half = 1U << s;
        const uint32_t len = half << 1U;
        const uint64_t tw_step = m_row / static_cast<uint64_t>(len);
        for (uint32_t b = ty; b < half_r1; b += threads_y) {
            const uint32_t pos = b & (half - 1U);
            const uint32_t i0 = ((b - pos) << 1U) + pos;
            const uint32_t i1 = i0 + half;
            const uint64_t e = static_cast<uint64_t>(pos) * tw_step;
            uint64_t w;
            if constexpr (Fwd) {
                w = __ldg(&d_tw_m[e]);
            } else {
                w = (e == 0ULL) ? unity : (P - __ldg(&d_tw_m[half_m - e]));
            }
            const uint64_t u = smem[i0 * kWTile + tx];
            const uint64_t v = cuda::d_mul_domain<PrimeIdx>(smem[i1 * kWTile + tx], w);
            smem[i0 * kWTile + tx] = cuda::d_add_mod<P>(u, v);
            smem[i1 * kWTile + tx] = cuda::d_sub_mod<P>(u, v);
        }
        __syncthreads();
    }

    if constexpr (Fwd) {
        for (uint32_t k2a = ty; k2a < r1; k2a += threads_y) {
            uint64_t val = smem[k2a * kWTile + tx];
            const uint64_t tw =
                d_tw_m_fwd<P>(d_tw_m, static_cast<uint64_t>(k2a) * j2, half_m);
            val = cuda::d_mul_domain<PrimeIdx>(val, tw);
            seg_ptr[static_cast<uint64_t>(k2a) * r2 + j2] = val;
        }
    } else {
        for (uint32_t j1 = ty; j1 < r1; j1 += threads_y) {
            uint64_t val = smem[j1 * kWTile + tx];
            if constexpr (ApplyStep2) {
                const uint64_t w = d_eval_omega_pow<PrimeIdx>(
                    d_omega_pow, k1 * (static_cast<uint64_t>(j1) * r2 + j2), 1);
                val = cuda::d_mul_domain<PrimeIdx>(val, w);
            }
            seg_ptr[static_cast<uint64_t>(j1) * r2 + j2] = val;
        }
    }
}

template <int PrimeIdx, bool ApplyStep2>
__global__ void k_row_sqr_roundtrip_1024(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_r2_fwd,
                                         const uint64_t* __restrict__ d_tw_r2_inv,
                                         const uint64_t* __restrict__ d_tw_r2_inv_scaled,
                                         const uint64_t* __restrict__ d_omega_pow, uint64_t w4_fwd,
                                         uint64_t c2, uint32_t log2_c1, uint32_t log2_c2,
                                         uint64_t row_offset) {
    // 1024 + 32 = 1056 uint64_t = 8448 B = 8.25 KiB static shared memory.
    __shared__ uint64_t smem[1056];

    constexpr uint64_t P = cuda::PrimeTraits<PrimeIdx>::P;
    const uint32_t tid = threadIdx.x;
    const uint64_t subrow_idx = static_cast<uint64_t>(blockIdx.x);
    uint64_t* ptr = d_buf + subrow_idx * 1024ULL;
    const uint64_t k1 = ApplyStep2
                            ? d_perm_row_to_k1(row_offset + subrow_idx, c2, log2_c1, log2_c2)
                            : 0ULL;

    // 1. Load + len=1024 DIF in registers -> write smem (#1).
    uint64_t x0 = ptr[tid];
    uint64_t x1 = ptr[tid + 256U];
    uint64_t x2 = ptr[tid + 512U];
    uint64_t x3 = ptr[tid + 768U];
    if constexpr (ApplyStep2) {
        x0 = cuda::d_mul_domain<PrimeIdx>(x0, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid), 0));
        x1 = cuda::d_mul_domain<PrimeIdx>(x1, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 256U), 0));
        x2 = cuda::d_mul_domain<PrimeIdx>(x2, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 512U), 0));
        x3 = cuda::d_mul_domain<PrimeIdx>(x3, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 768U), 0));
    }
    {
        const uint64_t t0 = cuda::d_add_mod<P>(x0, x2);
        const uint64_t t1 = cuda::d_add_mod<P>(x1, x3);
        const uint64_t t2 = cuda::d_sub_mod<P>(x0, x2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(x1, x3, w4_fwd);
        const uint64_t w1 = __ldg(&d_tw_r2_fwd[tid]);
        const uint64_t w2 = __ldg(&d_tw_r2_fwd[256U + tid]);
        const uint64_t w3 = __ldg(&d_tw_r2_fwd[512U + tid]);
        smem[d_smem_sw(tid)] = cuda::d_add_mod<P>(t0, t1);
        smem[d_smem_sw(tid + 256U)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_add_mod<P>(t2, t3), w1);
        smem[d_smem_sw(tid + 512U)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_sub_mod<P>(t0, t1), w2);
        smem[d_smem_sw(tid + 768U)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_sub_mod<P>(t2, t3), w3);
    }
    __syncthreads();

    // 2. len=256 (q=64) DIF (#2) and len=64 (q=16) DIF (#3).
#pragma unroll 1
    for (uint32_t s = 0U; s < 2U; ++s) {
        const uint32_t q = (s == 0U) ? 64U : 16U;
        const uint32_t tw_shift = (s == 0U) ? 2U : 4U;
        const uint32_t pos = tid & (q - 1U);
        const uint32_t base = ((tid - pos) << 2U) + pos;
        const uint64_t a0 = smem[d_smem_sw(base)];
        const uint64_t a1 = smem[d_smem_sw(base + q)];
        const uint64_t a2 = smem[d_smem_sw(base + 2U * q)];
        const uint64_t a3 = smem[d_smem_sw(base + 3U * q)];
        const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
        const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
        const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(a1, a3, w4_fwd);
        const uint32_t e1 = pos << tw_shift;
        const uint64_t w1 = __ldg(&d_tw_r2_fwd[e1]);
        const uint64_t w2 = __ldg(&d_tw_r2_fwd[256U + e1]);
        const uint64_t w3 = __ldg(&d_tw_r2_fwd[512U + e1]);
        smem[d_smem_sw(base)] = cuda::d_add_mod<P>(t0, t1);
        smem[d_smem_sw(base + q)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_add_mod<P>(t2, t3), w1);
        smem[d_smem_sw(base + 2U * q)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_sub_mod<P>(t0, t1), w2);
        smem[d_smem_sw(base + 3U * q)] = cuda::d_mul_domain<PrimeIdx>(cuda::d_sub_mod<P>(t2, t3), w3);
        if (s == 0U) {
            __syncthreads();
        } else {
            __syncwarp();
        }
    }

    // 3. len=16 (q=4) DIF -> 4x4 warp shfl -> len=4 DIF -> sqr -> len=4 DIT -> 4x4 warp shfl -> len=16 DIT -> write smem (#4).
    const uint32_t pos4 = tid & 3U;
    const uint32_t base4 = ((tid - pos4) << 2U) + pos4;
    uint64_t y0, y1, y2, y3;
    {
        const uint64_t a0 = smem[d_smem_sw(base4)];
        const uint64_t a1 = smem[d_smem_sw(base4 + 4U)];
        const uint64_t a2 = smem[d_smem_sw(base4 + 8U)];
        const uint64_t a3 = smem[d_smem_sw(base4 + 12U)];
        const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
        const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
        const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(a1, a3, w4_fwd);
        y0 = cuda::d_add_mod<P>(t0, t1);
        y1 = cuda::d_add_mod<P>(t2, t3);
        y2 = cuda::d_sub_mod<P>(t0, t1);
        y3 = cuda::d_sub_mod<P>(t2, t3);
        if (pos4 != 0U) {
            const uint32_t e1 = pos4 << 6U;
            y1 = cuda::d_mul_domain<PrimeIdx>(y1, __ldg(&d_tw_r2_fwd[e1]));
            y2 = cuda::d_mul_domain<PrimeIdx>(y2, __ldg(&d_tw_r2_fwd[256U + e1]));
            y3 = cuda::d_mul_domain<PrimeIdx>(y3, __ldg(&d_tw_r2_fwd[512U + e1]));
        }
    }
    d_warp_transpose_4x4(y0, y1, y2, y3, pos4);
    {
        const uint64_t t0 = cuda::d_add_mod<P>(y0, y2);
        const uint64_t t1 = cuda::d_add_mod<P>(y1, y3);
        const uint64_t t2 = cuda::d_sub_mod<P>(y0, y2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, true>(y1, y3, w4_fwd);
        uint64_t z0 = cuda::d_add_mod<P>(t0, t1);
        uint64_t z1 = cuda::d_add_mod<P>(t2, t3);
        uint64_t z2 = cuda::d_sub_mod<P>(t0, t1);
        uint64_t z3 = cuda::d_sub_mod<P>(t2, t3);

        z0 = cuda::d_mul_domain<PrimeIdx>(z0, z0);
        z1 = cuda::d_mul_domain<PrimeIdx>(z1, z1);
        z2 = cuda::d_mul_domain<PrimeIdx>(z2, z2);
        z3 = cuda::d_mul_domain<PrimeIdx>(z3, z3);

        const uint64_t u0 = cuda::d_add_mod<P>(z0, z2);
        const uint64_t u1 = cuda::d_add_mod<P>(z1, z3);
        const uint64_t u2 = cuda::d_sub_mod<P>(z0, z2);
        const uint64_t u3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(z1, z3, w4_fwd);
        y0 = cuda::d_add_mod<P>(u0, u1);
        y1 = cuda::d_add_mod<P>(u2, u3);
        y2 = cuda::d_sub_mod<P>(u0, u1);
        y3 = cuda::d_sub_mod<P>(u2, u3);
    }
    d_warp_transpose_4x4(y0, y1, y2, y3, pos4);
    {
        if (pos4 != 0U) {
            const uint32_t e1 = pos4 << 6U;
            y1 = cuda::d_mul_domain<PrimeIdx>(y1, __ldg(&d_tw_r2_inv[e1]));
            y2 = cuda::d_mul_domain<PrimeIdx>(y2, __ldg(&d_tw_r2_inv[256U + e1]));
            y3 = cuda::d_mul_domain<PrimeIdx>(y3, __ldg(&d_tw_r2_inv[512U + e1]));
        }
        const uint64_t t0 = cuda::d_add_mod<P>(y0, y2);
        const uint64_t t1 = cuda::d_add_mod<P>(y1, y3);
        const uint64_t t2 = cuda::d_sub_mod<P>(y0, y2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(y1, y3, w4_fwd);
        smem[d_smem_sw(base4)] = cuda::d_add_mod<P>(t0, t1);
        smem[d_smem_sw(base4 + 4U)] = cuda::d_add_mod<P>(t2, t3);
        smem[d_smem_sw(base4 + 8U)] = cuda::d_sub_mod<P>(t0, t1);
        smem[d_smem_sw(base4 + 12U)] = cuda::d_sub_mod<P>(t2, t3);
    }
    __syncwarp();

    // 4. len=64 (q=16) DIT (#5) and len=256 (q=64) DIT (#6).
#pragma unroll 1
    for (uint32_t s = 0U; s < 2U; ++s) {
        const uint32_t q = (s == 0U) ? 16U : 64U;
        const uint32_t tw_shift = (s == 0U) ? 4U : 2U;
        const uint32_t pos = tid & (q - 1U);
        const uint32_t base = ((tid - pos) << 2U) + pos;
        const uint64_t a0 = smem[d_smem_sw(base)];
        uint64_t a1 = smem[d_smem_sw(base + q)];
        uint64_t a2 = smem[d_smem_sw(base + 2U * q)];
        uint64_t a3 = smem[d_smem_sw(base + 3U * q)];
        if (pos != 0U) {
            const uint32_t e1 = pos << tw_shift;
            a1 = cuda::d_mul_domain<PrimeIdx>(a1, __ldg(&d_tw_r2_inv[e1]));
            a2 = cuda::d_mul_domain<PrimeIdx>(a2, __ldg(&d_tw_r2_inv[256U + e1]));
            a3 = cuda::d_mul_domain<PrimeIdx>(a3, __ldg(&d_tw_r2_inv[512U + e1]));
        }
        const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
        const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
        const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
        const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(a1, a3, w4_fwd);
        smem[d_smem_sw(base)] = cuda::d_add_mod<P>(t0, t1);
        smem[d_smem_sw(base + q)] = cuda::d_add_mod<P>(t2, t3);
        smem[d_smem_sw(base + 2U * q)] = cuda::d_sub_mod<P>(t0, t1);
        smem[d_smem_sw(base + 3U * q)] = cuda::d_sub_mod<P>(t2, t3);
        __syncthreads();
    }

    // 5. len=1024 (q=256) DIT in registers with pre-folded 1/N scaling -> global store.
    const uint64_t a0 =
        cuda::d_mul_domain<PrimeIdx>(smem[d_smem_sw(tid)], __ldg(&d_tw_r2_inv_scaled[0]));
    const uint64_t a1 =
        cuda::d_mul_domain<PrimeIdx>(smem[d_smem_sw(tid + 256U)], __ldg(&d_tw_r2_inv_scaled[tid]));
    const uint64_t a2 = cuda::d_mul_domain<PrimeIdx>(smem[d_smem_sw(tid + 512U)],
                                                     __ldg(&d_tw_r2_inv_scaled[256U + tid]));
    const uint64_t a3 = cuda::d_mul_domain<PrimeIdx>(smem[d_smem_sw(tid + 768U)],
                                                     __ldg(&d_tw_r2_inv_scaled[512U + tid]));
    const uint64_t t0 = cuda::d_add_mod<P>(a0, a2);
    const uint64_t t1 = cuda::d_add_mod<P>(a1, a3);
    const uint64_t t2 = cuda::d_sub_mod<P>(a0, a2);
    const uint64_t t3 = cuda::d_sub_mul_w4_domain<PrimeIdx, false>(a1, a3, w4_fwd);
    uint64_t o0 = cuda::d_add_mod<P>(t0, t1);
    uint64_t o1 = cuda::d_add_mod<P>(t2, t3);
    uint64_t o2 = cuda::d_sub_mod<P>(t0, t1);
    uint64_t o3 = cuda::d_sub_mod<P>(t2, t3);
    if constexpr (ApplyStep2) {
        o0 = cuda::d_mul_domain<PrimeIdx>(o0, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid), 1));
        o1 = cuda::d_mul_domain<PrimeIdx>(o1, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 256U), 1));
        o2 = cuda::d_mul_domain<PrimeIdx>(o2, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 512U), 1));
        o3 = cuda::d_mul_domain<PrimeIdx>(o3, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * (tid + 768U), 1));
    }
    ptr[tid] = o0;
    ptr[tid + 256U] = o1;
    ptr[tid + 512U] = o2;
    ptr[tid + 768U] = o3;
}

template <int PrimeIdx, bool ApplyStep2>
__global__ void k_row_sqr_roundtrip_small(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                                          const uint64_t* __restrict__ d_omega_pow, uint32_t r2,
                                          uint32_t log2_r2, uint64_t m_row, uint64_t w4_fwd,
                                          uint64_t inv_n_domain, uint64_t c2, uint32_t log2_c1,
                                          uint32_t log2_c2, uint64_t row_offset) {
    __shared__ uint64_t smem[1056];

    const uint32_t tid = threadIdx.x;
    const uint64_t subrow_idx = static_cast<uint64_t>(blockIdx.x);
    uint64_t* ptr = d_buf + subrow_idx * static_cast<uint64_t>(r2);
    const uint64_t k1 = ApplyStep2
                            ? d_perm_row_to_k1(row_offset + subrow_idx, c2, log2_c1, log2_c2)
                            : 0ULL;

    for (uint32_t idx = tid; idx < r2; idx += 256U) {
        uint64_t v = ptr[idx];
        if constexpr (ApplyStep2) {
            v = cuda::d_mul_domain<PrimeIdx>(v, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * idx, 0));
        }
        smem[d_smem_idx(idx)] = v;
    }
    __syncthreads();

    d_smem_dif_radix4_2<PrimeIdx>(smem, d_tw_m, r2, log2_r2, m_row, w4_fwd, tid);

    for (uint32_t idx = tid; idx < r2; idx += 256U) {
        uint64_t v = smem[d_smem_idx(idx)];
        v = cuda::d_mul_domain<PrimeIdx>(v, v);
        v = cuda::d_mul_domain<PrimeIdx>(v, inv_n_domain);
        smem[d_smem_idx(idx)] = v;
    }
    __syncthreads();

    d_smem_dit_radix4_2<PrimeIdx>(smem, d_tw_m, r2, log2_r2, m_row, w4_fwd, tid);

    for (uint32_t idx = tid; idx < r2; idx += 256U) {
        uint64_t v = smem[d_smem_idx(idx)];
        if constexpr (ApplyStep2) {
            v = cuda::d_mul_domain<PrimeIdx>(v, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * idx, 1));
        }
        ptr[idx] = v;
    }
}

template <int PrimeIdx, bool Fwd, bool ApplyStep2>
__global__ void k_row_contig_1024(uint64_t* d_buf, const uint64_t* __restrict__ d_tw_m,
                                  const uint64_t* __restrict__ d_omega_pow, uint32_t r2,
                                  uint32_t log2_r2, uint64_t m_row, uint64_t w4_fwd,
                                  uint64_t c2, uint32_t log2_c1, uint32_t log2_c2,
                                  uint64_t row_offset) {
    __shared__ uint64_t smem[1056];

    const uint32_t tid = threadIdx.x;
    const uint64_t subrow_idx = static_cast<uint64_t>(blockIdx.x);
    uint64_t* ptr = d_buf + subrow_idx * static_cast<uint64_t>(r2);
    const uint64_t k1 = ApplyStep2
                            ? d_perm_row_to_k1(row_offset + subrow_idx, c2, log2_c1, log2_c2)
                            : 0ULL;

    for (uint32_t idx = tid; idx < r2; idx += 256U) {
        uint64_t v = ptr[idx];
        if constexpr (Fwd && ApplyStep2) {
            v = cuda::d_mul_domain<PrimeIdx>(v, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * idx, 0));
        }
        smem[d_smem_idx(idx)] = v;
    }
    __syncthreads();

    if constexpr (Fwd) {
        d_smem_dif_radix4_2<PrimeIdx>(smem, d_tw_m, r2, log2_r2, m_row, w4_fwd, tid);
    } else {
        d_smem_dit_radix4_2<PrimeIdx>(smem, d_tw_m, r2, log2_r2, m_row, w4_fwd, tid);
    }

    for (uint32_t idx = tid; idx < r2; idx += 256U) {
        uint64_t v = smem[d_smem_idx(idx)];
        if constexpr (!Fwd && ApplyStep2) {
            v = cuda::d_mul_domain<PrimeIdx>(v, d_eval_omega_pow<PrimeIdx>(d_omega_pow, k1 * idx, 1));
        }
        ptr[idx] = v;
    }
}

template <int PrimeIdx>
__global__ void k_row_mul_pointwise(uint64_t* d_dst, const uint64_t* d_src,
                                    uint64_t n, uint64_t inv_n_domain) {
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    for (uint64_t idx = static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        const uint64_t prod = cuda::d_mul_domain<PrimeIdx>(d_dst[idx], d_src[idx]);
        d_dst[idx] = cuda::d_mul_domain<PrimeIdx>(prod, inv_n_domain);
    }
}

__global__ void k_check_tail_zero(const uint64_t* __restrict__ d_buf, uint64_t start_idx,
                                  uint64_t n, uint32_t* d_flag) {
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    uint32_t local_nz = 0U;
    for (uint64_t idx = start_idx +
                        static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        if (d_buf[idx] != 0ULL) {
            local_nz = 1U;
            break;
        }
    }
    const uint32_t warp_nz = __any_sync(0xFFFFFFFFU, local_nz != 0U) ? 1U : 0U;
    if ((threadIdx.x & 31U) == 0U && warp_nz != 0U) {
        atomicOr(d_flag, 1U);
    }
}

void launch_k_check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                              uint32_t* d_flag, cudaStream_t stream) {
    check_cuda(cudaMemsetAsync(d_flag, 0, sizeof(uint32_t), stream), "cudaMemsetAsync d_flag");
    if (start_idx >= n) {
        return;
    }
    const uint64_t tail_len = n - start_idx;
    const uint32_t blocks = static_cast<uint32_t>(
        std::min<uint64_t>(65535ULL, (tail_len + 255ULL) / 256ULL));
    k_check_tail_zero<<<blocks, 256, 0, stream>>>(d_buf, start_idx, n, d_flag);
    check_cuda(cudaGetLastError(), "k_check_tail_zero launch");
}

__global__ void k_or_tail_nonzero(const uint64_t* __restrict__ d_buf, uint64_t start_idx,
                                  uint64_t n, uint32_t* d_flag) {
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    uint32_t local_nz = 0U;
    for (uint64_t idx = start_idx +
                        static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        if (d_buf[idx] != 0ULL) {
            local_nz = 1U;
            break;
        }
    }
    const uint32_t warp_nz = __any_sync(0xFFFFFFFFU, local_nz != 0U) ? 1U : 0U;
    if ((threadIdx.x & 31U) == 0U && warp_nz != 0U) {
        atomicOr(d_flag, 1U);
    }
}

void launch_k_or_tail_nonzero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                              uint32_t* d_flag, cudaStream_t stream) {
    if (start_idx >= n) {
        return;
    }
    const uint64_t tail_len = n - start_idx;
    const uint32_t blocks = static_cast<uint32_t>(
        std::min<uint64_t>(65535ULL, (tail_len + 255ULL) / 256ULL));
    k_or_tail_nonzero<<<blocks, 256, 0, stream>>>(d_buf, start_idx, n, d_flag);
    check_cuda(cudaGetLastError(), "k_or_tail_nonzero launch");
}

// ======================== NttContext Dispatch ========================

namespace {

template <int PrimeIdx>
void dispatch_reduce_and_zero(const uint64_t* d_src, uint64_t l_limbs, uint64_t* d_buf,
                              uint64_t n, cudaStream_t stream) {
    const uint32_t blocks = static_cast<uint32_t>(std::min<uint64_t>(65535ULL, (n + 255ULL) / 256ULL));
    k_reduce_and_zero<PrimeIdx><<<blocks, 256, 0, stream>>>(d_src, l_limbs, d_buf, n);
    check_cuda(cudaGetLastError(), "k_reduce_and_zero");
}

template <int PrimeIdx>
void dispatch_reduce_sum_and_zero(const uint64_t* d_a0, uint64_t l0, const uint64_t* d_a1,
                                  uint64_t l1, uint64_t* d_buf, uint64_t n, cudaStream_t stream) {
    const uint32_t blocks = static_cast<uint32_t>(std::min<uint64_t>(65535ULL, (n + 255ULL) / 256ULL));
    k_reduce_sum_and_zero<PrimeIdx><<<blocks, 256, 0, stream>>>(d_a0, l0, d_a1, l1, d_buf, n);
    check_cuda(cudaGetLastError(), "k_reduce_sum_and_zero");
}

template <int PrimeIdx>
void dispatch_col_sub(const NttGeometry& g, uint64_t* d_buf, const uint64_t* d_tw_m,
                      uint64_t w4_fwd, uint64_t unity, bool fwd, cudaStream_t stream,
                      uint64_t override_n2 = 0ULL) {
    const uint64_t stride_n2 = (override_n2 != 0ULL) ? override_n2 : g.n2;
    const uint64_t ratio_n1 = g.m_row / g.n1;
    auto run_pass = [&](auto pass_tag, uint32_t l_sub, uint32_t log2_l, uint64_t other_dim) {
        constexpr int PassKind = decltype(pass_tag)::value;
        const uint32_t w_tile = 16U;
        const uint64_t n2_tiles = (stride_n2 + static_cast<uint64_t>(w_tile) - 1ULL) / static_cast<uint64_t>(w_tile);
        const size_t smem_bytes = static_cast<size_t>(l_sub) * static_cast<size_t>(w_tile) * sizeof(uint64_t);
        dim3 grid(static_cast<uint32_t>(n2_tiles), static_cast<uint32_t>(other_dim));
        dim3 block(8U, 32U);
        if (fwd) {
            k_ntt_col_sub<PrimeIdx, true, PassKind><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, stride_n2, g.m_row, l_sub, log2_l, other_dim, w4_fwd, ratio_n1, unity);
        } else {
            k_ntt_col_sub<PrimeIdx, false, PassKind><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, stride_n2, g.m_row, l_sub, log2_l, other_dim, w4_fwd, ratio_n1, unity);
        }
        check_cuda(cudaGetLastError(), "k_ntt_col_sub");
    };

    if (g.c2 == 1ULL) {
        run_pass(std::integral_constant<int, 0>{}, static_cast<uint32_t>(g.c1), g.log2_c1, 1ULL);
    } else if (fwd) {
        run_pass(std::integral_constant<int, 1>{}, static_cast<uint32_t>(g.c1), g.log2_c1, g.c2);
        run_pass(std::integral_constant<int, 2>{}, static_cast<uint32_t>(g.c2), g.log2_c2, g.c1);
    } else {
        run_pass(std::integral_constant<int, 2>{}, static_cast<uint32_t>(g.c2), g.log2_c2, g.c1);
        run_pass(std::integral_constant<int, 1>{}, static_cast<uint32_t>(g.c1), g.log2_c1, g.c2);
    }
}

inline bool row_fused_r1(const NttGeometry& g) noexcept {
    return (g.r0 == 5ULL || g.r0 == 3ULL) && g.r1 > 1ULL && g.r1 <= 16ULL;
}

template <int PrimeIdx>
void dispatch_row_radix_head(const NttGeometry& g, uint64_t* d_buf, const uint64_t* d_tw_m,
                             const uint64_t* d_tw_n1, const uint64_t* d_omega_pow, uint64_t w4_fwd,
                             uint64_t unity, bool fwd, cudaStream_t stream,
                             uint64_t row_offset = 0ULL, uint64_t tile_rows = 0ULL) {
    if (g.r0 == 1ULL) {
        return;
    }
    const uint64_t rows = (tile_rows != 0ULL) ? tile_rows : g.n1;
    const bool fused = row_fused_r1(g);
    if (fused) {
        if (g.r0 == 5ULL) {
            const uint64_t j2_tiles = g.r2 >> 5U;
            const uint32_t threads_y = (g.r1 <= 4ULL) ? 4U : 8U;
            dim3 grid(static_cast<uint32_t>(j2_tiles), static_cast<uint32_t>(rows));
            dim3 block(32U, threads_y);
            if (fwd) {
                k_row_radix5_head<PrimeIdx, true, true><<<grid, block, 0, stream>>>(
                    d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                    static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                    0ULL, w4_fwd, unity, row_offset);
            } else {
                k_row_radix5_head<PrimeIdx, false, true><<<grid, block, 0, stream>>>(
                    d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                    static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                    0ULL, w4_fwd, unity, row_offset);
            }
            check_cuda(cudaGetLastError(), "k_row_radix5_head fused");
        } else {
            const uint64_t j2_tiles = g.r2 >> 4U;
            dim3 grid(static_cast<uint32_t>(rows), static_cast<uint32_t>(j2_tiles));
            dim3 block(16U, 16U);
            if (fwd) {
                k_row_radix3_head<PrimeIdx, true, true><<<grid, block, 0, stream>>>(
                    d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                    static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                    0ULL, unity, row_offset);
            } else {
                k_row_radix3_head<PrimeIdx, false, true><<<grid, block, 0, stream>>>(
                    d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                    static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                    0ULL, unity, row_offset);
            }
            check_cuda(cudaGetLastError(), "k_row_radix3_head fused");
        }
        return;
    }

    const uint64_t m_tiles = (g.m_row + 255ULL) / 256ULL;
    const uint32_t blocks = static_cast<uint32_t>(rows * m_tiles);
    if (g.r0 == 5ULL) {
        if (fwd) {
            k_row_radix5_head<PrimeIdx, true, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                m_tiles, w4_fwd, unity, row_offset);
        } else {
            k_row_radix5_head<PrimeIdx, false, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                m_tiles, w4_fwd, unity, row_offset);
        }
        check_cuda(cudaGetLastError(), "k_row_radix5_head");
    } else if (g.r0 == 3ULL) {
        if (fwd) {
            k_row_radix3_head<PrimeIdx, true, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                m_tiles, unity, row_offset);
        } else {
            k_row_radix3_head<PrimeIdx, false, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_tw_n1, d_omega_pow, rows, g.n2, g.m_row,
                static_cast<uint32_t>(g.r1), g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2,
                m_tiles, unity, row_offset);
        }
        check_cuda(cudaGetLastError(), "k_row_radix3_head");
    }
}

template <int PrimeIdx>
void dispatch_row_col(const NttGeometry& g, uint64_t* d_buf, const uint64_t* d_tw_m,
                      const uint64_t* d_omega_pow, uint64_t unity, bool fwd, cudaStream_t stream,
                      uint64_t row_offset = 0ULL, uint64_t tile_rows = 0ULL) {
    if (g.r1 <= 1ULL || row_fused_r1(g)) {
        return;
    }
    const uint64_t rows = (tile_rows != 0ULL) ? tile_rows : g.n1;
    const uint64_t j2_tiles = g.r2 >> 5U;
    const uint64_t total_segs = rows * g.r0;
    const uint32_t threads_y = (g.r1 <= 2ULL) ? 1U : (g.r1 <= 8ULL) ? 4U : 8U;
    const size_t smem_bytes = static_cast<size_t>(g.r1) * 32ULL * sizeof(uint64_t);
    dim3 grid(static_cast<uint32_t>(total_segs), static_cast<uint32_t>(j2_tiles));
    dim3 block(32U, threads_y);

    const bool apply_step2 = (g.r0 == 1ULL);
    if (fwd) {
        if (apply_step2) {
            k_row_col<PrimeIdx, true, true><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, d_omega_pow, g.r0, g.m_row, static_cast<uint32_t>(g.r1),
                g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2, unity, row_offset);
        } else {
            k_row_col<PrimeIdx, true, false><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, d_omega_pow, g.r0, g.m_row, static_cast<uint32_t>(g.r1),
                g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2, unity, row_offset);
        }
    } else {
        if (apply_step2) {
            k_row_col<PrimeIdx, false, true><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, d_omega_pow, g.r0, g.m_row, static_cast<uint32_t>(g.r1),
                g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2, unity, row_offset);
        } else {
            k_row_col<PrimeIdx, false, false><<<grid, block, smem_bytes, stream>>>(
                d_buf, d_tw_m, d_omega_pow, g.r0, g.m_row, static_cast<uint32_t>(g.r1),
                g.log2_r1, g.r2, g.c2, g.log2_c1, g.log2_c2, unity, row_offset);
        }
    }
    check_cuda(cudaGetLastError(), "k_row_col");
}

template <int PrimeIdx>
void dispatch_row_contig_1024(const NttGeometry& g, uint64_t* d_buf, const uint64_t* d_tw_m,
                              const uint64_t* d_omega_pow, uint64_t w4_fwd, bool fwd,
                              cudaStream_t stream, uint64_t row_offset = 0ULL,
                              uint64_t tile_rows = 0ULL) {
    const uint64_t rows = (tile_rows != 0ULL) ? tile_rows : g.n1;
    const uint64_t total_subrows = rows * (g.n2 / g.r2);
    const uint32_t blocks = static_cast<uint32_t>(total_subrows);
    const bool apply_step2 = (g.r0 == 1ULL && g.r1 == 1ULL);
    if (fwd) {
        if (apply_step2) {
            k_row_contig_1024<PrimeIdx, true, true><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row,
                w4_fwd, g.c2, g.log2_c1, g.log2_c2, row_offset);
        } else {
            k_row_contig_1024<PrimeIdx, true, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row,
                w4_fwd, g.c2, g.log2_c1, g.log2_c2, row_offset);
        }
    } else {
        if (apply_step2) {
            k_row_contig_1024<PrimeIdx, false, true><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row,
                w4_fwd, g.c2, g.log2_c1, g.log2_c2, row_offset);
        } else {
            k_row_contig_1024<PrimeIdx, false, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row,
                w4_fwd, g.c2, g.log2_c1, g.log2_c2, row_offset);
        }
    }
    check_cuda(cudaGetLastError(), "k_row_contig_1024");
}

template <int PrimeIdx>
void dispatch_row_sqr_roundtrip_1024(const NttGeometry& g, uint64_t* d_buf, const uint64_t* d_tw_m,
                                     const uint64_t* d_tw_r2_fwd, const uint64_t* d_tw_r2_inv,
                                     const uint64_t* d_tw_r2_inv_scaled, const uint64_t* d_omega_pow,
                                     uint64_t w4_fwd, uint64_t inv_n_domain, cudaStream_t stream,
                                     uint64_t row_offset = 0ULL, uint64_t tile_rows = 0ULL) {
    const uint64_t rows = (tile_rows != 0ULL) ? tile_rows : g.n1;
    const uint64_t total_subrows = rows * (g.n2 / g.r2);
    const uint32_t blocks = static_cast<uint32_t>(total_subrows);
    const bool apply_step2 = (g.r0 == 1ULL && g.r1 == 1ULL);
    if (g.r2 == 1024ULL) {
        if (apply_step2) {
            k_row_sqr_roundtrip_1024<PrimeIdx, true><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_r2_fwd, d_tw_r2_inv, d_tw_r2_inv_scaled, d_omega_pow, w4_fwd, g.c2,
                g.log2_c1, g.log2_c2, row_offset);
        } else {
            k_row_sqr_roundtrip_1024<PrimeIdx, false><<<blocks, 256, 0, stream>>>(
                d_buf, d_tw_r2_fwd, d_tw_r2_inv, d_tw_r2_inv_scaled, d_omega_pow, w4_fwd, g.c2,
                g.log2_c1, g.log2_c2, row_offset);
        }
        check_cuda(cudaGetLastError(), "k_row_sqr_roundtrip_1024");
        return;
    }
    if (apply_step2) {
        k_row_sqr_roundtrip_small<PrimeIdx, true><<<blocks, 256, 0, stream>>>(
            d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row, w4_fwd,
            inv_n_domain, g.c2, g.log2_c1, g.log2_c2, row_offset);
    } else {
        k_row_sqr_roundtrip_small<PrimeIdx, false><<<blocks, 256, 0, stream>>>(
            d_buf, d_tw_m, d_omega_pow, static_cast<uint32_t>(g.r2), g.log2_r2, g.m_row, w4_fwd,
            inv_n_domain, g.c2, g.log2_c1, g.log2_c2, row_offset);
    }
    check_cuda(cudaGetLastError(), "k_row_sqr_roundtrip_small");
}

template <int PrimeIdx>
void dispatch_mul_pointwise(uint64_t* d_dst, const uint64_t* d_src, uint64_t n,
                            uint64_t inv_n_domain, cudaStream_t stream) {
    const uint32_t blocks = static_cast<uint32_t>(std::min<uint64_t>(65535ULL, (n + 255ULL) / 256ULL));
    k_row_mul_pointwise<PrimeIdx><<<blocks, 256, 0, stream>>>(d_dst, d_src, n, inv_n_domain);
    check_cuda(cudaGetLastError(), "k_row_mul_pointwise");
}

} // namespace

NttContext::~NttContext() {
    destroy();
}

void NttContext::destroy() noexcept {
    for (int j = 0; j < 3; ++j) {
        if (d_tw_m_[j] != nullptr) {
            cudaFree(d_tw_m_[j]);
            d_tw_m_[j] = nullptr;
        }
        if (d_tw_n1_[j] != nullptr) {
            cudaFree(d_tw_n1_[j]);
            d_tw_n1_[j] = nullptr;
        }
        if (d_tw_r2_fwd_[j] != nullptr) {
            cudaFree(d_tw_r2_fwd_[j]);
            d_tw_r2_fwd_[j] = nullptr;
        }
        if (d_tw_r2_inv_[j] != nullptr) {
            cudaFree(d_tw_r2_inv_[j]);
            d_tw_r2_inv_[j] = nullptr;
        }
        if (d_tw_r2_inv_scaled_[j] != nullptr) {
            cudaFree(d_tw_r2_inv_scaled_[j]);
            d_tw_r2_inv_scaled_[j] = nullptr;
        }
        if (d_omega_pow_[j] != nullptr) {
            cudaFree(d_omega_pow_[j]);
            d_omega_pow_[j] = nullptr;
        }
    }
    if (d_flag_ != nullptr) {
        cudaFree(d_flag_);
        d_flag_ = nullptr;
    }
    tw_m_cap_elems_ = 0ULL;
    geom_ = {};
    active_prime_ = -1;
    active_n_ = 0ULL;
    const NttContext* expected = this;
    g_const_owner.compare_exchange_strong(expected, nullptr, std::memory_order_acq_rel);
}

void NttContext::configure(uint64_t n, cudaStream_t stream) {
    if (active_n_ == n && geom_.n == n && d_tw_m_[0] != nullptr) {
        return;
    }
    const NttGeometry g = compute_ntt_geometry(n);
    const uint64_t half_m = g.m_row / 2ULL;

    if (d_flag_ == nullptr) {
        check_cuda(cudaMalloc(&d_flag_, sizeof(uint32_t)), "cudaMalloc d_flag");
        auto set_carve = [](const void* fn) {
            cudaFuncSetAttribute(fn, cudaFuncAttributePreferredSharedMemoryCarveout,
                                 cudaSharedmemCarveoutMaxShared);
        };
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, true, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, false, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, true, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, false, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, true, 2>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<0, false, 2>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, true, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, false, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, true, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, false, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, true, 2>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<1, false, 2>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, true, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, false, 0>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, true, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, false, 1>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, true, 2>));
        set_carve(reinterpret_cast<const void*>(k_ntt_col_sub<2, false, 2>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<0, true, true>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<0, false, true>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<1, true, true>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<1, false, true>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<2, true, true>));
        set_carve(reinterpret_cast<const void*>(k_row_radix5_head<2, false, true>));
    }
    if (d_tw_r2_fwd_[0] == nullptr) {
        for (int j = 0; j < 3; ++j) {
            check_cuda(cudaMalloc(&d_tw_r2_fwd_[j], 768ULL * sizeof(uint64_t)), "cudaMalloc d_tw_r2_fwd");
            check_cuda(cudaMalloc(&d_tw_r2_inv_[j], 768ULL * sizeof(uint64_t)), "cudaMalloc d_tw_r2_inv");
            check_cuda(cudaMalloc(&d_tw_r2_inv_scaled_[j], 768ULL * sizeof(uint64_t)),
                       "cudaMalloc d_tw_r2_inv_scaled");
            check_cuda(cudaMalloc(&d_omega_pow_[j], sizeof(h_omega_pow_[j])), "cudaMalloc d_omega_pow");
        }
    }
    if (half_m > tw_m_cap_elems_) {
        for (int j = 0; j < 3; ++j) {
            if (d_tw_m_[j] != nullptr) {
                cudaFree(d_tw_m_[j]);
                d_tw_m_[j] = nullptr;
            }
            if (d_tw_n1_[j] != nullptr) {
                cudaFree(d_tw_n1_[j]);
                d_tw_n1_[j] = nullptr;
            }
        }
        for (int j = 0; j < 3; ++j) {
            check_cuda(cudaMalloc(&d_tw_m_[j], static_cast<size_t>(half_m * sizeof(uint64_t))),
                       "cudaMalloc d_tw_m");
            check_cuda(cudaMalloc(&d_tw_n1_[j], static_cast<size_t>(2ULL * g.m_row * sizeof(uint64_t))),
                       "cudaMalloc d_tw_n1");
        }
        tw_m_cap_elems_ = half_m;
    }

    std::vector<uint64_t> h_tw_m(half_m);
    std::vector<uint64_t> h_tw_n1(2ULL * g.m_row);
    for (int j = 0; j < 3; ++j) {
        const uint64_t p = cuda::kPrimeP[j];
        const uint64_t w_n_fwd = cuda::h_find_primitive_root(j, g.n);
        const uint64_t w_n_inv = cuda::h_inv_mod_u64(w_n_fwd, p);

        // Build c_omega_pow[2][4][256].
        for (int dir = 0; dir < 2; ++dir) {
            const uint64_t base_w = (dir == 0) ? w_n_fwd : w_n_inv;
            uint64_t radix_pow = base_w;
            for (int c = 0; c < 4; ++c) {
                uint64_t acc = 1ULL;
                for (int d = 0; d < 256; ++d) {
                    h_omega_pow_[j][dir][c][d] = cuda::h_to_domain(j, acc);
                    acc = cuda::h_mul_mod_u64(acc, radix_pow, p);
                }
                radix_pow = cuda::h_pow_mod_u64(radix_pow, 256ULL, p);
            }
            h_omega32_[j][dir] = cuda::h_to_domain(j, radix_pow);
        }

        // Build c_r5 and c_r3 constants.
        cuda::fill_winograd5_constants(j, h_r5_[j]);
        cuda::fill_radix3_constants(j, h_r3_[j]);

        // Build scalar domain helpers.
        const uint64_t inv_n = cuda::h_inv_mod_u64(g.n % p, p);
        h_inv_n_domain_[j] = cuda::h_to_r2_domain(j, inv_n);
        h_one_[j] = cuda::h_to_domain(j, 1ULL);

        // Build d_tw_m[half_m] for primitive m_row-th root of unity.
        const uint64_t w_m = cuda::h_pow_mod_u64(w_n_fwd, g.n / g.m_row, p);
        uint64_t cur = 1ULL;
        for (uint64_t idx = 0ULL; idx < half_m; ++idx) {
            h_tw_m[idx] = cuda::h_to_domain(j, cur);
            cur = cuda::h_mul_mod_u64(cur, w_m, p);
        }
        h_w4_fwd_[j] = h_tw_m[g.m_row / 4ULL];
        check_cuda(cudaMemcpyAsync(d_tw_m_[j], h_tw_m.data(),
                                   static_cast<size_t>(half_m * sizeof(uint64_t)),
                                   cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_tw_m");

        // Build d_tw_n1[2][m_row] = (omega^n1)^m (fwd & inv) for L1/L2 lookup in radix-3/5 head.
        const uint64_t w_n1_f = cuda::h_pow_mod_u64(w_n_fwd, g.n1, p);
        const uint64_t w_n1_i = cuda::h_pow_mod_u64(w_n_inv, g.n1, p);
        uint64_t cnf = 1ULL;
        uint64_t cni = 1ULL;
        for (uint64_t idx = 0ULL; idx < g.m_row; ++idx) {
            h_tw_n1[idx] = cuda::h_to_domain(j, cnf);
            h_tw_n1[g.m_row + idx] = cuda::h_to_domain(j, cni);
            cnf = cuda::h_mul_mod_u64(cnf, w_n1_f, p);
            cni = cuda::h_mul_mod_u64(cni, w_n1_i, p);
        }
        check_cuda(cudaMemcpyAsync(d_tw_n1_[j], h_tw_n1.data(),
                                   static_cast<size_t>(2ULL * g.m_row * sizeof(uint64_t)),
                                   cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_tw_n1");

        // Pack SoA 1024-point twiddles (w1[256], w2[256], w3[256]) for contiguous L1 lookup.
        std::array<uint64_t, 768> h_tw_r2_fwd{};
        std::array<uint64_t, 768> h_tw_r2_inv{};
        std::array<uint64_t, 768> h_tw_r2_inv_scaled{};
        const uint64_t w_1024 = cuda::h_pow_mod_u64(w_n_fwd, g.n / 1024ULL, p);
        const uint64_t w_1024_inv = cuda::h_inv_mod_u64(w_1024, p);
        uint64_t cf = 1ULL;
        uint64_t ci = 1ULL;
        for (size_t idx = 0; idx < 256; ++idx) {
            const uint64_t cf2 = cuda::h_mul_mod_u64(cf, cf, p);
            const uint64_t cf3 = cuda::h_mul_mod_u64(cf2, cf, p);
            h_tw_r2_fwd[idx] = cuda::h_to_domain(j, cf);
            h_tw_r2_fwd[256 + idx] = cuda::h_to_domain(j, cf2);
            h_tw_r2_fwd[512 + idx] = cuda::h_to_domain(j, cf3);

            const uint64_t ci2 = cuda::h_mul_mod_u64(ci, ci, p);
            const uint64_t ci3 = cuda::h_mul_mod_u64(ci2, ci, p);
            h_tw_r2_inv[idx] = cuda::h_to_domain(j, ci);
            h_tw_r2_inv[256 + idx] = cuda::h_to_domain(j, ci2);
            h_tw_r2_inv[512 + idx] = cuda::h_to_domain(j, ci3);

            h_tw_r2_inv_scaled[idx] = cuda::h_to_r2_domain(j, cuda::h_mul_mod_u64(ci, inv_n, p));
            h_tw_r2_inv_scaled[256 + idx] = cuda::h_to_r2_domain(j, cuda::h_mul_mod_u64(ci2, inv_n, p));
            h_tw_r2_inv_scaled[512 + idx] = cuda::h_to_r2_domain(j, cuda::h_mul_mod_u64(ci3, inv_n, p));

            cf = cuda::h_mul_mod_u64(cf, w_1024, p);
            ci = cuda::h_mul_mod_u64(ci, w_1024_inv, p);
        }
        check_cuda(cudaMemcpyAsync(d_omega_pow_[j], h_omega_pow_[j], sizeof(h_omega_pow_[j]),
                                   cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_omega_pow");
        check_cuda(cudaMemcpyAsync(d_tw_r2_fwd_[j], h_tw_r2_fwd.data(), 768ULL * sizeof(uint64_t),
                                   cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_tw_r2_fwd");
        check_cuda(cudaMemcpyAsync(d_tw_r2_inv_[j], h_tw_r2_inv.data(), 768ULL * sizeof(uint64_t),
                                   cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_tw_r2_inv");
        check_cuda(cudaMemcpyAsync(d_tw_r2_inv_scaled_[j], h_tw_r2_inv_scaled.data(),
                                   768ULL * sizeof(uint64_t), cudaMemcpyHostToDevice, stream),
                   "cudaMemcpyAsync d_tw_r2_inv_scaled");
    }
    check_cuda(cudaStreamSynchronize(stream), "cudaStreamSynchronize configure");

    geom_ = g;
    active_prime_ = -1;
    active_n_ = g.n;
}

void NttContext::ensure_prime_constants(int prime_idx, cudaStream_t stream) {
    if (prime_idx < 0 || prime_idx > 2) {
        throw std::invalid_argument("prime_idx must be 0, 1, or 2");
    }
    if (geom_.n == 0ULL) {
        throw std::logic_error("NttContext must be configured before kernel dispatch");
    }
    if (active_prime_ == prime_idx && active_n_ == geom_.n &&
        g_const_owner.load(std::memory_order_acquire) == this) {
        return;
    }
    check_cuda(cudaMemcpyToSymbolAsync(c_omega_pow, h_omega_pow_[prime_idx],
                                       sizeof(h_omega_pow_[prime_idx]), 0,
                                       cudaMemcpyHostToDevice, stream),
               "cudaMemcpyToSymbolAsync c_omega_pow");
    check_cuda(cudaMemcpyToSymbolAsync(c_omega32, h_omega32_[prime_idx],
                                       sizeof(h_omega32_[prime_idx]), 0,
                                       cudaMemcpyHostToDevice, stream),
               "cudaMemcpyToSymbolAsync c_omega32");
    check_cuda(cudaMemcpyToSymbolAsync(c_r5, h_r5_[prime_idx], sizeof(h_r5_[prime_idx]), 0,
                                       cudaMemcpyHostToDevice, stream),
               "cudaMemcpyToSymbolAsync c_r5");
    check_cuda(cudaMemcpyToSymbolAsync(c_r3, h_r3_[prime_idx], sizeof(h_r3_[prime_idx]), 0,
                                       cudaMemcpyHostToDevice, stream),
               "cudaMemcpyToSymbolAsync c_r3");
    active_prime_ = prime_idx;
    active_n_ = geom_.n;
    g_const_owner.store(this, std::memory_order_release);
}

void NttContext::reduce_and_zero(int prime_idx, const uint64_t* d_src, uint64_t l_limbs,
                                 uint64_t* d_buf, cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    switch (prime_idx) {
    case 0:
        dispatch_reduce_and_zero<0>(d_src, l_limbs, d_buf, geom_.n, stream);
        break;
    case 1:
        dispatch_reduce_and_zero<1>(d_src, l_limbs, d_buf, geom_.n, stream);
        break;
    case 2:
        dispatch_reduce_and_zero<2>(d_src, l_limbs, d_buf, geom_.n, stream);
        break;
    default:
        break;
    }
}

void NttContext::reduce_sum_and_zero(int prime_idx, const uint64_t* d_a0, uint64_t l0,
                                     const uint64_t* d_a1, uint64_t l1, uint64_t* d_buf,
                                     cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    switch (prime_idx) {
    case 0:
        dispatch_reduce_sum_and_zero<0>(d_a0, l0, d_a1, l1, d_buf, geom_.n, stream);
        break;
    case 1:
        dispatch_reduce_sum_and_zero<1>(d_a0, l0, d_a1, l1, d_buf, geom_.n, stream);
        break;
    case 2:
        dispatch_reduce_sum_and_zero<2>(d_a0, l0, d_a1, l1, d_buf, geom_.n, stream);
        break;
    default:
        break;
    }
}

void NttContext::col_forward_tile(int prime_idx, uint64_t* d_tile, uint64_t tile_cols,
                                  cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t* tw = d_tw_m_[prime_idx];
    const uint64_t unity = h_one_[prime_idx];
    const uint64_t w4 = h_w4_fwd_[prime_idx];
    auto run = [&](auto tag) {
        dispatch_col_sub<decltype(tag)::value>(geom_, d_tile, tw, w4, unity, true, stream, tile_cols);
    };
    if (prime_idx == 0) {
        run(std::integral_constant<int, 0>{});
    } else if (prime_idx == 1) {
        run(std::integral_constant<int, 1>{});
    } else {
        run(std::integral_constant<int, 2>{});
    }
}

void NttContext::col_inverse_tile(int prime_idx, uint64_t* d_tile, uint64_t tile_cols,
                                  cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t* tw = d_tw_m_[prime_idx];
    const uint64_t unity = h_one_[prime_idx];
    const uint64_t w4 = h_w4_fwd_[prime_idx];
    auto run = [&](auto tag) {
        dispatch_col_sub<decltype(tag)::value>(geom_, d_tile, tw, w4, unity, false, stream, tile_cols);
    };
    if (prime_idx == 0) {
        run(std::integral_constant<int, 0>{});
    } else if (prime_idx == 1) {
        run(std::integral_constant<int, 1>{});
    } else {
        run(std::integral_constant<int, 2>{});
    }
}

void NttContext::row_forward_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                                  uint64_t tile_rows, bool skip_contig_1024, cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t* tw = d_tw_m_[prime_idx];
    const uint64_t* tw_n1 = d_tw_n1_[prime_idx];
    const uint64_t* d_op = d_omega_pow_[prime_idx];
    const uint64_t unity = h_one_[prime_idx];
    const uint64_t w4 = h_w4_fwd_[prime_idx];
    auto run = [&](auto tag) {
        constexpr int PIdx = decltype(tag)::value;
        dispatch_row_radix_head<PIdx>(geom_, d_tile, tw, tw_n1, d_op, w4, unity, true, stream,
                                      row_offset, tile_rows);
        dispatch_row_col<PIdx>(geom_, d_tile, tw, d_op, unity, true, stream, row_offset, tile_rows);
        if (!skip_contig_1024) {
            dispatch_row_contig_1024<PIdx>(geom_, d_tile, tw, d_op, w4, true, stream, row_offset,
                                           tile_rows);
        }
    };
    if (prime_idx == 0) {
        run(std::integral_constant<int, 0>{});
    } else if (prime_idx == 1) {
        run(std::integral_constant<int, 1>{});
    } else {
        run(std::integral_constant<int, 2>{});
    }
}

void NttContext::row_inverse_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                                  uint64_t tile_rows, bool skip_contig_1024, cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t* tw = d_tw_m_[prime_idx];
    const uint64_t* tw_n1 = d_tw_n1_[prime_idx];
    const uint64_t* d_op = d_omega_pow_[prime_idx];
    const uint64_t unity = h_one_[prime_idx];
    const uint64_t w4 = h_w4_fwd_[prime_idx];
    auto run = [&](auto tag) {
        constexpr int PIdx = decltype(tag)::value;
        if (!skip_contig_1024) {
            dispatch_row_contig_1024<PIdx>(geom_, d_tile, tw, d_op, w4, false, stream, row_offset,
                                           tile_rows);
        }
        dispatch_row_col<PIdx>(geom_, d_tile, tw, d_op, unity, false, stream, row_offset, tile_rows);
        dispatch_row_radix_head<PIdx>(geom_, d_tile, tw, tw_n1, d_op, w4, unity, false, stream,
                                      row_offset, tile_rows);
    };
    if (prime_idx == 0) {
        run(std::integral_constant<int, 0>{});
    } else if (prime_idx == 1) {
        run(std::integral_constant<int, 1>{});
    } else {
        run(std::integral_constant<int, 2>{});
    }
}

void NttContext::row_square_roundtrip_tile(int prime_idx, uint64_t* d_tile, uint64_t row_offset,
                                           uint64_t tile_rows, cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t* tw = d_tw_m_[prime_idx];
    const uint64_t* tw_n1 = d_tw_n1_[prime_idx];
    const uint64_t* tw_r2_f = d_tw_r2_fwd_[prime_idx];
    const uint64_t* tw_r2_i = d_tw_r2_inv_[prime_idx];
    const uint64_t* tw_r2_is = d_tw_r2_inv_scaled_[prime_idx];
    const uint64_t* d_op = d_omega_pow_[prime_idx];
    const uint64_t unity = h_one_[prime_idx];
    const uint64_t w4 = h_w4_fwd_[prime_idx];
    const uint64_t inv_n = h_inv_n_domain_[prime_idx];
    auto run = [&](auto tag) {
        constexpr int PIdx = decltype(tag)::value;
        dispatch_row_radix_head<PIdx>(geom_, d_tile, tw, tw_n1, d_op, w4, unity, true, stream,
                                      row_offset, tile_rows);
        dispatch_row_col<PIdx>(geom_, d_tile, tw, d_op, unity, true, stream, row_offset, tile_rows);
        dispatch_row_sqr_roundtrip_1024<PIdx>(geom_, d_tile, tw, tw_r2_f, tw_r2_i, tw_r2_is, d_op,
                                              w4, inv_n, stream, row_offset, tile_rows);
        dispatch_row_col<PIdx>(geom_, d_tile, tw, d_op, unity, false, stream, row_offset, tile_rows);
        dispatch_row_radix_head<PIdx>(geom_, d_tile, tw, tw_n1, d_op, w4, unity, false, stream,
                                      row_offset, tile_rows);
    };
    if (prime_idx == 0) {
        run(std::integral_constant<int, 0>{});
    } else if (prime_idx == 1) {
        run(std::integral_constant<int, 1>{});
    } else {
        run(std::integral_constant<int, 2>{});
    }
}

void NttContext::row_mul_roundtrip_tile(int prime_idx, uint64_t* d_tile_a, uint64_t* d_tile_b,
                                        uint64_t row_offset, uint64_t tile_rows,
                                        cudaStream_t stream) {
    row_forward_tile(prime_idx, d_tile_a, row_offset, tile_rows, false, stream);
    row_forward_tile(prime_idx, d_tile_b, row_offset, tile_rows, false, stream);
    const uint64_t elem_count = tile_rows * geom_.n2;
    const uint64_t inv_n = h_inv_n_domain_[prime_idx];
    if (prime_idx == 0) {
        dispatch_mul_pointwise<0>(d_tile_a, d_tile_b, elem_count, inv_n, stream);
    } else if (prime_idx == 1) {
        dispatch_mul_pointwise<1>(d_tile_a, d_tile_b, elem_count, inv_n, stream);
    } else {
        dispatch_mul_pointwise<2>(d_tile_a, d_tile_b, elem_count, inv_n, stream);
    }
    row_inverse_tile(prime_idx, d_tile_a, row_offset, tile_rows, false, stream);
}

uint64_t NttContext::device_twiddle_bytes() const noexcept {
    if (geom_.n == 0ULL) {
        return 0ULL;
    }
    const uint64_t per_prime =
        static_cast<uint64_t>((geom_.m_row / 2ULL + geom_.m_row + 3ULL * 768ULL + 2ULL * 4ULL * 256ULL) *
                              sizeof(uint64_t));
    return 3ULL * per_prime + sizeof(uint32_t);
}

void NttContext::forward(int prime_idx, uint64_t* d_buf, bool skip_contig_1024,
                         cudaStream_t stream) {
    col_forward_tile(prime_idx, d_buf, geom_.n2, stream);
    row_forward_tile(prime_idx, d_buf, 0ULL, geom_.n1, skip_contig_1024, stream);
}

void NttContext::square_in_place(int prime_idx, uint64_t* d_buf, cudaStream_t stream) {
    col_forward_tile(prime_idx, d_buf, geom_.n2, stream);
    row_square_roundtrip_tile(prime_idx, d_buf, 0ULL, geom_.n1, stream);
    col_inverse_tile(prime_idx, d_buf, geom_.n2, stream);
}

void NttContext::mul_pointwise(int prime_idx, uint64_t* d_dst, const uint64_t* d_src,
                               cudaStream_t stream) {
    ensure_prime_constants(prime_idx, stream);
    const uint64_t inv_n = h_inv_n_domain_[prime_idx];
    if (prime_idx == 0) {
        dispatch_mul_pointwise<0>(d_dst, d_src, geom_.n, inv_n, stream);
    } else if (prime_idx == 1) {
        dispatch_mul_pointwise<1>(d_dst, d_src, geom_.n, inv_n, stream);
    } else {
        dispatch_mul_pointwise<2>(d_dst, d_src, geom_.n, inv_n, stream);
    }
}

void NttContext::inverse(int prime_idx, uint64_t* d_buf, bool skip_contig_1024,
                         cudaStream_t stream) {
    row_inverse_tile(prime_idx, d_buf, 0ULL, geom_.n1, skip_contig_1024, stream);
    col_inverse_tile(prime_idx, d_buf, geom_.n2, stream);
}

void NttContext::full_square(int prime_idx, const uint64_t* d_in, uint64_t l_limbs,
                             uint64_t* d_buf, cudaStream_t stream) {
    reduce_and_zero(prime_idx, d_in, l_limbs, d_buf, stream);
    square_in_place(prime_idx, d_buf, stream);
}

void NttContext::full_mul(int prime_idx, const uint64_t* d_a, uint64_t la, const uint64_t* d_b,
                          uint64_t lb, uint64_t* d_buf_a, uint64_t* d_buf_b,
                          cudaStream_t stream) {
    reduce_and_zero(prime_idx, d_a, la, d_buf_a, stream);
    reduce_and_zero(prime_idx, d_b, lb, d_buf_b, stream);
    forward(prime_idx, d_buf_a, false, stream);
    forward(prime_idx, d_buf_b, false, stream);
    mul_pointwise(prime_idx, d_buf_a, d_buf_b, stream);
    inverse(prime_idx, d_buf_a, false, stream);
}

void NttContext::launch_check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                                       uint32_t* d_flag_dev, cudaStream_t stream) const {
    launch_k_check_tail_zero(d_buf, start_idx, n, d_flag_dev, stream);
}

bool NttContext::check_tail_zero(const uint64_t* d_buf, uint64_t start_idx, uint64_t n,
                                 cudaStream_t stream) {
    if (d_flag_ == nullptr) {
        throw std::logic_error("NttContext not configured for check_tail_zero");
    }
    launch_k_check_tail_zero(d_buf, start_idx, n, d_flag_, stream);
    uint32_t flag = 0U;
    check_cuda(cudaMemcpyAsync(&flag, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost, stream),
               "cudaMemcpyAsync d_flag D2H");
    check_cuda(cudaStreamSynchronize(stream), "cudaStreamSynchronize check_tail_zero");
    return (flag == 0U);
}

} // namespace fib::cuda3p
