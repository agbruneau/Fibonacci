#pragma once

#include "carry_2pass.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "transform_cache.hpp"

#include <algorithm>
#include <bit>
#include <cassert>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <vector>

namespace fib::common {

// -----------------------------------------------------------------------------
// CPU 3x64-bit RNS-NTT with 4-step cache-blocked Cooley-Tukey / DIF-DIT (T05)
//   - Primes: P1 (Goldilocks 2^64-2^32+1), P2 (2^64-2^40+1), P3 (2^64-241*2^32+1)
//   - Radix 2^32 input decomposition so convolution sums <= N * 2^64 < 2^192 for all N.
//   - 4-step Bailey decomposition for N >= 16384 keeps row/col sub-NTTs inside L1/L2.
//   - Zero AVX-512, zero GMP, parallelized with lock-free parallel_steal.
// -----------------------------------------------------------------------------

namespace detail {

template <int PrimeIdx>
struct PrimeOps;

template <>
struct PrimeOps<0> {
    static constexpr u64 P = P1;
    static constexpr u64 OMEGA_MAX = OMEGA_MAX_P1;
    static constexpr u64 OMEGA_MAX_INV = OMEGA_MAX_INV_P1;
    static constexpr uint32_t MAX_LOG2 = TWO_ADICITY_1;

    [[nodiscard]] static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P1>(a, b); }
    [[nodiscard]] static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P1>(a, b); }
    [[nodiscard]] static constexpr u64 mul(u64 a, u64 b) noexcept { return mul_mod_p1(a, b); }
    [[nodiscard]] static constexpr u64 to_domain(u64 x) noexcept { return x; }
    [[nodiscard]] static constexpr u64 from_domain(u64 x) noexcept { return x; }
    [[nodiscard]] static constexpr u64 one() noexcept { return 1ULL; }
    [[nodiscard]] static constexpr u64 pow_std(u64 base, u64 exp) noexcept {
        return pow_mod<P1>(base, exp);
    }
    [[nodiscard]] static constexpr u64 inv_std(u64 x) noexcept { return inv_mod<P1>(x); }
};

template <>
struct PrimeOps<1> {
    static constexpr u64 P = P2;
    static constexpr u64 OMEGA_MAX = OMEGA_MAX_P2;
    static constexpr u64 OMEGA_MAX_INV = OMEGA_MAX_INV_P2;
    static constexpr uint32_t MAX_LOG2 = TWO_ADICITY_2;

    [[nodiscard]] static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P2>(a, b); }
    [[nodiscard]] static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P2>(a, b); }
    [[nodiscard]] static constexpr u64 mul(u64 a, u64 b) noexcept {
        return mul_mont_c128<P2, P2_NINV>(a, b);
    }
    [[nodiscard]] static constexpr u64 to_domain(u64 x) noexcept {
        return to_mont<P2, P2_NINV, R2_P2>(x);
    }
    [[nodiscard]] static constexpr u64 from_domain(u64 x) noexcept {
        return from_mont<P2, P2_NINV>(x);
    }
    [[nodiscard]] static constexpr u64 one() noexcept { return R1_P2; }
    [[nodiscard]] static constexpr u64 pow_std(u64 base, u64 exp) noexcept {
        return pow_mod<P2>(base, exp);
    }
    [[nodiscard]] static constexpr u64 inv_std(u64 x) noexcept { return inv_mod<P2>(x); }
};

template <>
struct PrimeOps<2> {
    static constexpr u64 P = P3;
    static constexpr u64 OMEGA_MAX = OMEGA_MAX_P3;
    static constexpr u64 OMEGA_MAX_INV = OMEGA_MAX_INV_P3;
    static constexpr uint32_t MAX_LOG2 = TWO_ADICITY_3;

    [[nodiscard]] static constexpr u64 add(u64 a, u64 b) noexcept { return add_mod<P3>(a, b); }
    [[nodiscard]] static constexpr u64 sub(u64 a, u64 b) noexcept { return sub_mod<P3>(a, b); }
    [[nodiscard]] static constexpr u64 mul(u64 a, u64 b) noexcept {
        return mul_mont_c128<P3, P3_NINV>(a, b);
    }
    [[nodiscard]] static constexpr u64 to_domain(u64 x) noexcept {
        return to_mont<P3, P3_NINV, R2_P3>(x);
    }
    [[nodiscard]] static constexpr u64 from_domain(u64 x) noexcept {
        return from_mont<P3, P3_NINV>(x);
    }
    [[nodiscard]] static constexpr u64 one() noexcept { return R1_P3; }
    [[nodiscard]] static constexpr u64 pow_std(u64 base, u64 exp) noexcept {
        return pow_mod<P3>(base, exp);
    }
    [[nodiscard]] static constexpr u64 inv_std(u64 x) noexcept { return inv_mod<P3>(x); }
};

// In-place DIF (Decimation In Frequency) forward NTT: natural order in -> bit-reversed out.
// All operands and twiddles stay inside `PrimeOps<Idx>` internal domain (standard for P1, Mont for P2/P3).
template <int Idx>
inline void ntt_dif_small(u64* __restrict a, size_t n, bool inverse = false) noexcept {
    using Ops = PrimeOps<Idx>;
    if (n <= 1ULL) {
        return;
    }
    uint32_t log_n = static_cast<uint32_t>(std::countr_zero(n));
    assert(log_n <= Ops::MAX_LOG2);
    u64 root_max = inverse ? Ops::OMEGA_MAX_INV : Ops::OMEGA_MAX;
    u64 w_step = Ops::pow_std(root_max, 1ULL << (Ops::MAX_LOG2 - log_n));
    // Precompute stage base roots up to 40 entries
    u64 stage_roots[40]{};
    stage_roots[0] = w_step;
    for (uint32_t s = 1U; s < log_n; ++s) {
        stage_roots[s] = Ops::pow_std(stage_roots[s - 1U], 2ULL);
    }

    uint32_t stage = 0U;
    for (size_t half = n >> 1U; half >= 1ULL; half >>= 1U, ++stage) {
        u64 wlen = Ops::to_domain(stage_roots[stage]);
        size_t span = half << 1U;
        if (half == 1ULL) {
            for (size_t i = 0ULL; i < n; i += 2ULL) {
                u64 u = a[i];
                u64 v = a[i + 1ULL];
                a[i] = Ops::add(u, v);
                a[i + 1ULL] = Ops::sub(u, v);
            }
        } else if (half == 2ULL) {
            u64 w1 = wlen;
            for (size_t i = 0ULL; i < n; i += 4ULL) {
                u64 u0 = a[i], v0 = a[i + 2ULL];
                a[i] = Ops::add(u0, v0);
                a[i + 2ULL] = Ops::sub(u0, v0);
                u64 u1 = a[i + 1ULL], v1 = a[i + 3ULL];
                a[i + 1ULL] = Ops::add(u1, v1);
                a[i + 3ULL] = Ops::mul(Ops::sub(u1, v1), w1);
            }
        } else {
            for (size_t i = 0ULL; i < n; i += span) {
                u64 w = Ops::one();
                for (size_t j = 0ULL; j < half; ++j) {
                    u64 u = a[i + j];
                    u64 v = a[i + j + half];
                    a[i + j] = Ops::add(u, v);
                    a[i + j + half] = Ops::mul(Ops::sub(u, v), w);
                    w = Ops::mul(w, wlen);
                }
            }
        }
    }
}

template <int Idx>
inline void ntt_dit_core(u64* __restrict a, size_t n, bool inverse) noexcept {
    using Ops = PrimeOps<Idx>;
    if (n <= 1ULL) {
        return;
    }
    uint32_t log_n = static_cast<uint32_t>(std::countr_zero(n));
    assert(log_n <= Ops::MAX_LOG2);
    u64 root_max = inverse ? Ops::OMEGA_MAX_INV : Ops::OMEGA_MAX;
    u64 w_n = Ops::pow_std(root_max, 1ULL << (Ops::MAX_LOG2 - log_n));
    u64 stage_roots[40]{};
    stage_roots[log_n - 1U] = w_n;
    for (int s = static_cast<int>(log_n) - 2; s >= 0; --s) {
        stage_roots[s] = Ops::pow_std(stage_roots[s + 1], 2ULL);
    }

    for (uint32_t s = 0U; s < log_n; ++s) {
        size_t half = size_t{1} << s;
        size_t span = half << 1U;
        u64 wlen = Ops::to_domain(stage_roots[s]);
        if (half == 1ULL) {
            for (size_t i = 0ULL; i < n; i += 2ULL) {
                u64 u = a[i];
                u64 v = a[i + 1ULL];
                a[i] = Ops::add(u, v);
                a[i + 1ULL] = Ops::sub(u, v);
            }
        } else if (half == 2ULL) {
            u64 w1 = wlen;
            for (size_t i = 0ULL; i < n; i += 4ULL) {
                u64 u0 = a[i], v0 = a[i + 2ULL];
                a[i] = Ops::add(u0, v0);
                a[i + 2ULL] = Ops::sub(u0, v0);
                u64 u1 = a[i + 1ULL];
                u64 v1 = Ops::mul(a[i + 3ULL], w1);
                a[i + 1ULL] = Ops::add(u1, v1);
                a[i + 3ULL] = Ops::sub(u1, v1);
            }
        } else {
            for (size_t i = 0ULL; i < n; i += span) {
                u64 w = Ops::one();
                for (size_t j = 0ULL; j < half; ++j) {
                    u64 u = a[i + j];
                    u64 v = Ops::mul(a[i + j + half], w);
                    a[i + j] = Ops::add(u, v);
                    a[i + j + half] = Ops::sub(u, v);
                    w = Ops::mul(w, wlen);
                }
            }
        }
    }
}

inline void bit_reverse_permute(u64* a, size_t n) noexcept {
    uint32_t log_n = static_cast<uint32_t>(std::countr_zero(n));
    size_t rev = 0ULL;
    for (size_t i = 1ULL; i < n; ++i) {
        size_t bit = n >> 1U;
        while ((rev & bit) != 0ULL) {
            rev ^= bit;
            bit >>= 1U;
        }
        rev ^= bit;
        (void)log_n;
        if (i < rev) {
            std::swap(a[i], a[rev]);
        }
    }
}

// Cache-blocked parallel matrix transpose src[rows x cols] -> dst[cols x rows].
inline void transpose_blocked_parallel(const u64* src, u64* dst, size_t rows, size_t cols,
                                       size_t num_threads) {
    constexpr size_t kTile = 32ULL;
    size_t row_tiles = (rows + kTile - 1ULL) / kTile;
    parallel_steal(row_tiles, 1ULL, num_threads, [&](size_t rt_lo, size_t rt_hi) {
        for (size_t rt = rt_lo; rt < rt_hi; ++rt) {
            size_t r0 = rt * kTile;
            size_t r1 = std::min(rows, r0 + kTile);
            for (size_t c0 = 0ULL; c0 < cols; c0 += kTile) {
                size_t c1 = std::min(cols, c0 + kTile);
                for (size_t r = r0; r < r1; ++r) {
                    for (size_t c = c0; c < c1; ++c) {
                        dst[c * rows + r] = src[r * cols + c];
                    }
                }
            }
        }
    });
}

// Full-domain 4-step forward NTT producing identical scrambled layout for convolution:
//   - For n <= 16384: direct DIF (natural in -> bit-reversed out, internal domain).
//   - For n > 16384: 4-step R*C decomposition (R = 2^{floor(k/2)}, C = 2^{ceil(k/2)}),
//     returning internal-domain values ready for pointwise multiply.
template <int Idx>
inline void ntt_forward_4step(u64* data, size_t n, size_t num_threads, std::vector<u64>& tmp) {
    using Ops = PrimeOps<Idx>;
    if (n <= 16384ULL) {
        for (size_t i = 0ULL; i < n; ++i) {
            data[i] = Ops::to_domain(data[i]);
        }
        ntt_dif_small<Idx>(data, n, false);
        return;
    }

    uint32_t log_n = static_cast<uint32_t>(std::countr_zero(n));
    uint32_t log_r = log_n / 2U;
    uint32_t log_c = log_n - log_r;
    size_t R = size_t{1} << log_r;
    size_t C = size_t{1} << log_c;

    if (tmp.size() < n) {
        tmp.resize(n);
    }

    // 1. Transpose R x C -> C x R while converting to internal Montgomery domain (no-op for P1)
    constexpr size_t kTile = 32ULL;
    size_t row_tiles = (R + kTile - 1ULL) / kTile;
    parallel_steal(row_tiles, 1ULL, num_threads, [&](size_t rt_lo, size_t rt_hi) {
        for (size_t rt = rt_lo; rt < rt_hi; ++rt) {
            size_t r0 = rt * kTile;
            size_t r1 = std::min(R, r0 + kTile);
            for (size_t c0 = 0ULL; c0 < C; c0 += kTile) {
                size_t c1 = std::min(C, c0 + kTile);
                for (size_t r = r0; r < r1; ++r) {
                    for (size_t c = c0; c < c1; ++c) {
                        tmp[c * R + r] = Ops::to_domain(data[r * C + c]);
                    }
                }
            }
        }
    });

    // Precompute W_N^c step factors for twiddle multiplication
    u64 w_N_std = Ops::pow_std(Ops::OMEGA_MAX, 1ULL << (Ops::MAX_LOG2 - log_n));
    u64 w_N = Ops::to_domain(w_N_std);

    // 2. For each column c in [0..C): natural length-R NTT (DIF + bit-reverse -> natural!)
    //    then multiply element (c, r) by W_N^{c * r}.
    parallel_steal(C, 4ULL, num_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            u64* row = tmp.data() + c * R;
            ntt_dif_small<Idx>(row, R, false);
            bit_reverse_permute(row, R);
            if (c > 0ULL) {
                u64 wc = Ops::to_domain(Ops::pow_std(w_N_std, c));
                u64 w = Ops::one();
                for (size_t r = 0ULL; r < R; ++r) {
                    row[r] = Ops::mul(row[r], w);
                    w = Ops::mul(w, wc);
                }
            }
        }
    });
    (void)w_N;

    // 3. Transpose C x R -> R x C
    transpose_blocked_parallel(tmp.data(), data, C, R, num_threads);

    // 4. For each row r in [0..R): DIF length-C NTT (leaves rows bit-reversed; matches inverse DIT!)
    parallel_steal(R, 4ULL, num_threads, [&](size_t r_lo, size_t r_hi) {
        for (size_t r = r_lo; r < r_hi; ++r) {
            ntt_dif_small<Idx>(data + r * C, C, false);
        }
    });
}

// Inverse 4-step NTT restoring canonical residue [0, P) in standard representation.
template <int Idx>
inline void ntt_inverse_4step(u64* data, size_t n, size_t num_threads, std::vector<u64>& tmp) {
    using Ops = PrimeOps<Idx>;
    if (n <= 16384ULL) {
        ntt_dit_core<Idx>(data, n, true);
        u64 inv_n = Ops::to_domain(Ops::inv_std(static_cast<u64>(n)));
        for (size_t i = 0ULL; i < n; ++i) {
            data[i] = Ops::from_domain(Ops::mul(data[i], inv_n));
        }
        return;
    }

    uint32_t log_n = static_cast<uint32_t>(std::countr_zero(n));
    uint32_t log_r = log_n / 2U;
    uint32_t log_c = log_n - log_r;
    size_t R = size_t{1} << log_r;
    size_t C = size_t{1} << log_c;

    if (tmp.size() < n) {
        tmp.resize(n);
    }

    // 1. DIT length-C inverse NTT per row r (bit-reversed in -> natural out)
    parallel_steal(R, 4ULL, num_threads, [&](size_t r_lo, size_t r_hi) {
        for (size_t r = r_lo; r < r_hi; ++r) {
            ntt_dit_core<Idx>(data + r * C, C, true);
        }
    });

    // 2. Transpose R x C -> C x R
    transpose_blocked_parallel(data, tmp.data(), R, C, num_threads);

    // 3. Multiply by W_N^{-c * r} and natural length-R inverse NTT (bit-reverse -> DIT -> natural out)
    u64 w_N_inv_std = Ops::pow_std(Ops::OMEGA_MAX_INV, 1ULL << (Ops::MAX_LOG2 - log_n));
    u64 inv_n = Ops::to_domain(Ops::inv_std(static_cast<u64>(n)));
    parallel_steal(C, 4ULL, num_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            u64* row = tmp.data() + c * R;
            if (c > 0ULL) {
                u64 wc = Ops::to_domain(Ops::pow_std(w_N_inv_std, c));
                u64 w = Ops::one();
                for (size_t r = 0ULL; r < R; ++r) {
                    row[r] = Ops::mul(row[r], w);
                    w = Ops::mul(w, wc);
                }
            }
            bit_reverse_permute(row, R);
            ntt_dit_core<Idx>(row, R, true);
        }
    });

    // 4. Transpose C x R -> R x C while scaling by N^{-1} and converting from internal domain.
    constexpr size_t kTile = 32ULL;
    size_t row_tiles = (C + kTile - 1ULL) / kTile;
    parallel_steal(row_tiles, 1ULL, num_threads, [&](size_t ct_lo, size_t ct_hi) {
        for (size_t ct = ct_lo; ct < ct_hi; ++ct) {
            size_t c0 = ct * kTile;
            size_t c1 = std::min(C, c0 + kTile);
            for (size_t r0 = 0ULL; r0 < R; r0 += kTile) {
                size_t r1 = std::min(R, r0 + kTile);
                for (size_t c = c0; c < c1; ++c) {
                    for (size_t r = r0; r < r1; ++r) {
                        data[r * C + c] = Ops::from_domain(Ops::mul(tmp[c * R + r], inv_n));
                    }
                }
            }
        }
    });
}

// Pack little-endian uint64 limbs (na limbs) into 32-bit zero-padded array of length n_ntt.
inline void pack_limbs_u32(const u64* a, size_t na, u64* dst, size_t n_ntt, size_t num_threads) {
    size_t used = std::min<size_t>(n_ntt, 2ULL * na);
    size_t limb_pairs = used / 2ULL;
    if (num_threads > 1ULL && limb_pairs >= 4096ULL) {
        parallel_steal(limb_pairs, 1024ULL, num_threads, [&](size_t lo, size_t hi) {
            for (size_t i = lo; i < hi; ++i) {
                u64 w = a[i];
                dst[2ULL * i] = w & 0xffffffffULL;
                dst[2ULL * i + 1ULL] = w >> 32U;
            }
        });
    } else {
        for (size_t i = 0ULL; i < limb_pairs; ++i) {
            u64 w = a[i];
            dst[2ULL * i] = w & 0xffffffffULL;
            dst[2ULL * i + 1ULL] = w >> 32U;
        }
    }
    if ((used & 1ULL) != 0ULL && limb_pairs < na) {
        dst[used - 1ULL] = a[limb_pairs] & 0xffffffffULL;
    }
    if (used < n_ntt) {
        std::fill_n(dst + used, n_ntt - used, 0ULL);
    }
}

template <int Idx>
inline void pointwise_mul_internal(const u64* __restrict a, const u64* __restrict b,
                                   u64* __restrict out, size_t n, size_t num_threads) {
    using Ops = PrimeOps<Idx>;
    if (num_threads > 1ULL && n >= 8192ULL) {
        parallel_steal(n, 2048ULL, num_threads, [&](size_t lo, size_t hi) {
            for (size_t i = lo; i < hi; ++i) {
                out[i] = Ops::mul(a[i], b[i]);
            }
        });
    } else {
        for (size_t i = 0ULL; i < n; ++i) {
            out[i] = Ops::mul(a[i], b[i]);
        }
    }
}

template <int Idx>
inline void pointwise_sqr_internal(const u64* __restrict a, u64* __restrict out, size_t n,
                                   size_t num_threads) {
    using Ops = PrimeOps<Idx>;
    if (num_threads > 1ULL && n >= 8192ULL) {
        parallel_steal(n, 2048ULL, num_threads, [&](size_t lo, size_t hi) {
            for (size_t i = lo; i < hi; ++i) {
                u64 v = a[i];
                out[i] = Ops::mul(v, v);
            }
        });
    } else {
        for (size_t i = 0ULL; i < n; ++i) {
            u64 v = a[i];
            out[i] = Ops::mul(v, v);
        }
    }
}

template <int Idx>
inline void convolve_prime(const u64* a, size_t na, const u64* b, size_t nb, bool is_sqr,
                           size_t n_ntt, size_t num_threads, std::vector<u64>& out,
                           std::vector<u64>& scratch_b, std::vector<u64>& tmp) {
    out.resize(n_ntt);
    pack_limbs_u32(a, na, out.data(), n_ntt, num_threads);
    ntt_forward_4step<Idx>(out.data(), n_ntt, num_threads, tmp);
    if (is_sqr) {
        pointwise_sqr_internal<Idx>(out.data(), out.data(), n_ntt, num_threads);
    } else {
        scratch_b.resize(n_ntt);
        pack_limbs_u32(b, nb, scratch_b.data(), n_ntt, num_threads);
        ntt_forward_4step<Idx>(scratch_b.data(), n_ntt, num_threads, tmp);
        pointwise_mul_internal<Idx>(out.data(), scratch_b.data(), out.data(), n_ntt, num_threads);
    }
    ntt_inverse_4step<Idx>(out.data(), n_ntt, num_threads, tmp);
}

} // namespace detail

// Multiply/square two canonical little-endian uint64 arrays using 3x64b RNS-NTT + Garner 2-pass.
// `out` must have space >= na + nb (or 2*na when squaring). Returns trimmed limb length.
inline size_t ntt_mul_3p64(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                           size_t num_threads = 1ULL) {
    while (na > 0ULL && a[na - 1ULL] == 0ULL) {
        --na;
    }
    while (nb > 0ULL && b[nb - 1ULL] == 0ULL) {
        --nb;
    }
    if (na == 0ULL || nb == 0ULL) {
        return 0ULL;
    }
    bool is_sqr = (a == b && na == nb);
    size_t coeff_len = 2ULL * (na + nb);
    size_t n_ntt = std::bit_ceil(coeff_len);

    std::vector<u64> r1, r2, r3, scratch_b, tmp;
    detail::convolve_prime<0>(a, na, b, nb, is_sqr, n_ntt, num_threads, r1, scratch_b, tmp);
    detail::convolve_prime<1>(a, na, b, nb, is_sqr, n_ntt, num_threads, r2, scratch_b, tmp);
    detail::convolve_prime<2>(a, na, b, nb, is_sqr, n_ntt, num_threads, r3, scratch_b, tmp);

    size_t out_cap = na + nb;
    garner_carry_2pass_32to64(r1.data(), r2.data(), r3.data(), coeff_len, out, out_cap,
                              num_threads);
    size_t out_len = out_cap;
    while (out_len > 0ULL && out[out_len - 1ULL] == 0ULL) {
        --out_len;
    }
    return out_len;
}

// LargeMulHook adapter compatible with mul_sub.hpp (`compute_fibonacci_takahashi`).
inline bool cpu_ntt_mul_hook(const u64* a, size_t na, const u64* b, size_t nb, u64* out,
                             size_t* out_len, size_t num_threads, void* /*user_ctx*/) {
    *out_len = ntt_mul_3p64(a, na, b, nb, out, num_threads);
    return true;
}

// TransformCache-backed forward NTT evaluation helper for a specific prime [0..2],
// keeping cached vectors in the prime's internal NTT domain (`P1` standard, `P2`/`P3` Montgomery).
template <int Idx>
inline TransformCache::EntryPtr cached_forward_ntt_prime(TransformCache& cache, uint64_t domain_tag,
                                                          uint64_t id, const u64* limbs,
                                                          size_t nlimbs, size_t n_ntt,
                                                          size_t num_threads) {
    TransformCacheKey key{domain_tag, static_cast<uint8_t>(Idx), id, n_ntt};
    return cache.get_or_compute(key, [&]() {
        std::vector<u64> buf(n_ntt, 0ULL);
        std::vector<u64> tmp;
        detail::pack_limbs_u32(limbs, nlimbs, buf.data(), n_ntt, num_threads);
        detail::ntt_forward_4step<Idx>(buf.data(), n_ntt, num_threads, tmp);
        return buf;
    });
}

// Cache bundle of {hat(Q0=F(d-2)), hat(Q1=F(d-1)), hat(Q2=F(d))} per prime [0..2]
// under key (kDomainStrideQBundle, Idx, delta, n_ntt) -> 1 miss per prime on step 0,
// 1 hit per prime on every subsequent step and overlap-add block.
template <int Idx>
inline TransformCache::EntryPtr cached_stride_q_bundle(TransformCache& cache, uint64_t delta,
                                                        const u64* q0, size_t nq0, const u64* q1,
                                                        size_t nq1, const u64* q2, size_t nq2,
                                                        size_t n_ntt, size_t num_threads) {
    TransformCacheKey key{kDomainStrideQBundle, static_cast<uint8_t>(Idx), delta, n_ntt};
    return cache.get_or_compute(key, [&]() {
        std::vector<u64> buf(3ULL * n_ntt, 0ULL);
        std::vector<u64> tmp;
        detail::pack_limbs_u32(q0, nq0, buf.data(), n_ntt, num_threads);
        detail::ntt_forward_4step<Idx>(buf.data(), n_ntt, num_threads, tmp);
        detail::pack_limbs_u32(q1, nq1, buf.data() + n_ntt, n_ntt, num_threads);
        detail::ntt_forward_4step<Idx>(buf.data() + n_ntt, n_ntt, num_threads, tmp);
        detail::pack_limbs_u32(q2, nq2, buf.data() + 2ULL * n_ntt, n_ntt, num_threads);
        detail::ntt_forward_4step<Idx>(buf.data() + 2ULL * n_ntt, n_ntt, num_threads, tmp);
        return buf;
    });
}

// Inverse transform of one prime residue buffer (`data` mutated in-place).
template <int Idx>
inline void inverse_ntt_prime_inplace(u64* data, size_t n_ntt, size_t num_threads,
                                      std::vector<u64>& tmp) {
    detail::ntt_inverse_4step<Idx>(data, n_ntt, num_threads, tmp);
}

template <int Idx>
inline void forward_ntt_u32_slice_prime(const uint32_t* slice, size_t slice_len, u64* out,
                                        size_t n_ntt, size_t num_threads, std::vector<u64>& tmp) {
    size_t copy_n = std::min(slice_len, n_ntt);
    for (size_t i = 0ULL; i < copy_n; ++i) {
        out[i] = static_cast<u64>(slice[i]);
    }
    if (copy_n < n_ntt) {
        std::fill_n(out + copy_n, n_ntt - copy_n, 0ULL);
    }
    detail::ntt_forward_4step<Idx>(out, n_ntt, num_threads, tmp);
}

} // namespace fib::common
