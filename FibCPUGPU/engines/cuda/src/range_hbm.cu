#include "full_vram_c0.cuh"

#include "digest_3hash.hpp"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"
#include "stream_formats.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <cstring>
#include <vector>

namespace fib::cuda3p {

namespace {

constexpr uint32_t kTileBlock = 256U;

inline void ck_hbm(cudaError_t err, const char* what) {
    if (err != cudaSuccess) {
        throw FullVramC0AbortError(4, std::string("range_hbm: ") + what + ": " +
                                          cudaGetErrorString(err));
    }
}

__device__ __forceinline__ uint64_t d_splitmix64(uint64_t x) {
    uint64_t z = x + 0x9e3779b97f4a7c15ULL;
    z = (z ^ (z >> 30U)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27U)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31U);
}

__device__ __forceinline__ uint64_t d_warp_xor_reduce(uint64_t val) {
#pragma unroll
    for (int offset = 16; offset > 0; offset >>= 1) {
        val ^= __shfl_xor_sync(0xFFFFFFFFU, val, offset);
    }
    return val;
}

__device__ __forceinline__ uint64_t d_warp_max_reduce(uint64_t val) {
#pragma unroll
    for (int offset = 16; offset > 0; offset >>= 1) {
        const uint64_t other = __shfl_xor_sync(0xFFFFFFFFU, val, offset);
        if (other > val) {
            val = other;
        }
    }
    return val;
}

__device__ __forceinline__ uint64_t d_ripple_carry_256(uint64_t val, bool gen_in, bool blk_cin,
                                                         uint32_t tid, bool& out_blk_cout) {
    __shared__ uint32_t s_wg[8];
    __shared__ uint32_t s_wp[8];

    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;

    const bool prop = (val == 0xFFFFFFFFFFFFFFFFULL);
    const uint32_t gmask = __ballot_sync(0xFFFFFFFFU, gen_in);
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
    const uint32_t blk_c = (((wg_mask << 1U) | (blk_cin ? 1U : 0U)) + wp_mask) ^ wp_mask;
    const uint64_t warp_cin = static_cast<uint64_t>((blk_c >> warp_id) & 1U);
    const uint64_t c64 =
        (((static_cast<uint64_t>(gmask) << 1ULL) | warp_cin) + static_cast<uint64_t>(pmask)) ^
        static_cast<uint64_t>(pmask);
    const uint64_t lane_cin = (c64 >> lane) & 1ULL;

    out_blk_cout = ((blk_c >> 8U) & 1U) != 0U;
    return val + lane_cin;
}

struct RangeTileOut {
    uint64_t count;
    uint64_t total_bits;
    uint64_t xor64;
    uint64_t sum64;
    uint64_t indexed_mix_xor64;
    uint64_t last_len;
    uint64_t last_bitlen;
    uint32_t last_is_b;
};

// Executes one HBM shard [shard_start, shard_start + shard_terms - 1] inside rolling HBM buffers
// (d_a, d_b) of capacity work_limbs, projecting each term `val_k` via warp __shfl_xor_sync +
// atomicXor into Digest3Hash matching fib::common::digest_val_from_limbs bit-for-bit.
__global__ void k_range_hbm_tile_sweep(uint64_t* __restrict__ d_a, uint64_t* __restrict__ d_b,
                                       uint64_t work_limbs, uint64_t na_init, uint64_t nb_init,
                                       uint64_t shard_start, uint64_t shard_terms,
                                       RangeTileOut* __restrict__ d_out) {
    __shared__ uint64_t s_warp_max_idx[8];
    __shared__ unsigned long long s_term_xor;
    __shared__ uint64_t s_top_idx_plus1;
    __shared__ uint64_t s_top_limb;
    __shared__ uint32_t s_carry;
    __shared__ uint64_t s_len_a;
    __shared__ uint64_t s_len_b;

    const uint32_t tid = threadIdx.x;
    const uint32_t warp_id = tid >> 5U;
    const uint32_t lane = tid & 31U;

    uint64_t acc_count = 0ULL;
    uint64_t acc_bits = 0ULL;
    uint64_t acc_xor64 = 0ULL;
    uint64_t acc_sum64 = 0ULL;
    uint64_t acc_idx_xor64 = 0ULL;
    uint64_t last_bl = 0ULL;
    uint64_t last_len = 0ULL;
    uint32_t last_is_b = 0U;

    if (tid == 0U) {
        s_len_a = na_init;
        s_len_b = nb_init;
    }
    __syncthreads();

    for (uint64_t t = 0ULL; t < shard_terms; ++t) {
        const uint64_t k_abs = shard_start + t;
        const bool update_mode = (t >= 2ULL);
        const bool write_b = ((t & 1ULL) == 1ULL);

        uint64_t* dst = write_b ? d_b : d_a;
        const uint64_t* src = write_b ? d_a : d_b;

        if (tid == 0U) {
            s_term_xor = 0ULL;
            s_top_idx_plus1 = 0ULL;
            s_top_limb = 0ULL;
            s_carry = 0U;
        }
        __syncthreads();

        const uint64_t max_prev = (s_len_a > s_len_b) ? s_len_a : s_len_b;
        const uint64_t sweep_len =
            (!update_mode) ? (write_b ? s_len_b : s_len_a) : (max_prev + 1ULL);
        const uint64_t capped_len = (sweep_len < work_limbs) ? sweep_len : work_limbs;
        const uint64_t n_stripes = (capped_len + static_cast<uint64_t>(kTileBlock) - 1ULL) /
                                   static_cast<uint64_t>(kTileBlock);

        // Since F(k) >= max(F(k-1), F(k-2)) for k >= 2 and sweep_len = max_prev + 1,
        // every stripe with (off + 256 <= max_prev) consists 100% of limbs strictly < len_t.
        const uint64_t min_len = (!update_mode) ? capped_len : max_prev;

        for (uint64_t st = 0ULL; st < n_stripes; ++st) {
            const uint64_t off = st * static_cast<uint64_t>(kTileBlock);
            const uint64_t idx = off + static_cast<uint64_t>(tid);

            uint64_t val = 0ULL;
            if (update_mode) {
                const uint64_t av = (idx < capped_len) ? dst[idx] : 0ULL;
                const uint64_t bv = (idx < capped_len) ? src[idx] : 0ULL;
                const uint64_t sum = av + bv;
                const bool gen = (sum < av);
                bool blk_cout = false;
                val = d_ripple_carry_256(sum, gen, (s_carry != 0U), tid, blk_cout);
                if (tid == 0U) {
                    s_carry = blk_cout ? 1U : 0U;
                }
                if (idx < capped_len) {
                    dst[idx] = val;
                }
            } else {
                if (idx < capped_len) {
                    val = dst[idx];
                }
                __syncthreads();
            }

            // Track maximum non-zero index + 1 across this stripe cleanly.
            const uint64_t local_nz = (idx < capped_len && val != 0ULL) ? (idx + 1ULL) : 0ULL;
            const uint64_t wmax = d_warp_max_reduce(local_nz);
            if (lane == 0U) {
                s_warp_max_idx[warp_id] = wmax;
            }
            __syncthreads();

            if (tid == 0U) {
                uint64_t bmax = 0ULL;
#pragma unroll
                for (uint32_t w = 0U; w < 8U; ++w) {
                    if (s_warp_max_idx[w] > bmax) {
                        bmax = s_warp_max_idx[w];
                    }
                }
                if (bmax > s_top_idx_plus1) {
                    s_top_idx_plus1 = bmax;
                }
            }
            __syncthreads();

            if (idx + 1ULL == s_top_idx_plus1 && s_top_idx_plus1 > 0ULL) {
                s_top_limb = val;
            }
            __syncthreads();

            // Projection `val_k`:
            // Notice: if off + 256 <= min_len, EVERY idx in this stripe is < len_t even if val == 0!
            // If off + 256 > min_len, we might be at the top boundary stripe where idx >= s_top_idx_plus1
            // are trailing zeros above MSB -> wait until the end of the stripe's s_top_idx_plus1,
            // except what if a later stripe is still non-zero? Since min_len >= prev_len - 1 and len_t
            // only grows by at most 1 limb over prev_len, off + 256 <= min_len guarantees all 256 words
            // in this stripe belong to [0 .. len_t-1]! And for the single top stripe (st == n_stripes - 1)
            // OR the stripe crossing min_len, note that if n_stripes == 1, s_top_idx_plus1 IS already exact;
            // if st < n_stripes - 1 and off + 256 > min_len, len_t is EITHER in this stripe or st+1:
            // check: capped_len == sweep_len = min_len + 1 (or 2), so ONLY `st == n_stripes - 1` can
            // exceed min_len unless `min_len % 256 == 0`, in which case at st = n_stripes - 2 ALL 256
            // indices in [off .. off+255] are ALREADY <= min_len - 1 < len_t!
            const bool full_interior = (off + static_cast<uint64_t>(kTileBlock) <= min_len);
            const uint64_t fold_end = full_interior ? (off + static_cast<uint64_t>(kTileBlock)) : s_top_idx_plus1;
            const uint64_t h =
                (idx < fold_end && idx < capped_len) ? d_splitmix64(idx ^ d_splitmix64(val)) : 0ULL;
            const uint64_t wh = d_warp_xor_reduce(h);
            if (lane == 0U && wh != 0ULL) {
                atomicXor(&s_term_xor, static_cast<unsigned long long>(wh));
            }
            __syncthreads();
        }

        if (tid == 0U) {
            const uint64_t len_t = (k_abs == 0ULL) ? 0ULL : s_top_idx_plus1;
            if (update_mode) {
                if (write_b) {
                    s_len_b = len_t;
                } else {
                    s_len_a = len_t;
                }
            }
            uint64_t bl = 0ULL;
            if (len_t > 0ULL && s_top_limb != 0ULL) {
                bl = (len_t - 1ULL) * 64ULL +
                     static_cast<uint64_t>(64 - __clzll(static_cast<long long>(s_top_limb)));
            }
            const uint64_t val_k = (bl == 0ULL) ? 0ULL : (d_splitmix64(bl) ^ static_cast<uint64_t>(s_term_xor));

            acc_xor64 ^= val_k;
            acc_sum64 += val_k;
            acc_idx_xor64 ^= d_splitmix64(k_abs ^ d_splitmix64(val_k));
            acc_bits += bl;
            ++acc_count;
            last_bl = bl;
            last_len = len_t;
            last_is_b = write_b ? 1U : 0U;
        }
        __syncthreads();
    }

    if (tid == 0U) {
        d_out->count = acc_count;
        d_out->total_bits = acc_bits;
        d_out->xor64 = acc_xor64;
        d_out->sum64 = acc_sum64;
        d_out->indexed_mix_xor64 = acc_idx_xor64;
        d_out->last_len = last_len;
        d_out->last_bitlen = last_bl;
        d_out->last_is_b = last_is_b;
    }
}

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point t0, Clock::time_point t1) noexcept {
    return std::chrono::duration<double, std::milli>(t1 - t0).count();
}

} // namespace

size_t RangeHbmExecutor::recommended_tiles(uint64_t vram_free_bytes) noexcept {
    // 1 tile on L4 / <= 32 GiB GPUs, 4 concurrent HBM tiles on A100/H100 (40G/80G).
    if (vram_free_bytes >= 34ULL * kGiB) {
        return 4ULL;
    }
    return 1ULL;
}

RangeHbmResult RangeHbmExecutor::compute_digest_range(uint64_t start, uint64_t end,
                                                      size_t requested_tiles, int sci_precision,
                                                      size_t cpu_seed_threads) {
    if (start > end) {
        throw FullVramC0AbortError(2, "range_hbm: invalid start > end");
    }
    size_t vram_free = 0ULL;
    size_t vram_total = 0ULL;
    ck_hbm(cudaMemGetInfo(&vram_free, &vram_total), "cudaMemGetInfo");

    size_t tiles =
        (requested_tiles > 0ULL) ? requested_tiles : recommended_tiles(static_cast<uint64_t>(vram_free));
    const uint64_t total_terms = (end - start) + 1ULL;
    if (total_terms < 256ULL) {
        tiles = 1ULL;
    } else if (tiles > static_cast<size_t>(total_terms / 16ULL)) {
        tiles = std::max<size_t>(1ULL, static_cast<size_t>(total_terms / 16ULL));
    }
    tiles = std::min<size_t>(std::max<size_t>(1ULL, tiles), 16ULL);

    struct TileSpec {
        uint64_t start_k = 0ULL;
        uint64_t terms = 0ULL;
        uint64_t work_limbs = 0ULL;
        std::vector<uint64_t> a;
        std::vector<uint64_t> b;
        uint64_t na = 0ULL;
        uint64_t nb = 0ULL;
        uint64_t* d_a = nullptr;
        uint64_t* d_b = nullptr;
        RangeTileOut* d_res = nullptr;
        cudaStream_t stream = nullptr;
        RangeTileOut h_res{};
    };
    std::vector<TileSpec> specs(tiles);

    const uint64_t base_q = total_terms / static_cast<uint64_t>(tiles);
    const uint64_t rem = total_terms % static_cast<uint64_t>(tiles);
    uint64_t cursor = start;
    for (size_t t = 0ULL; t < tiles; ++t) {
        const uint64_t len = base_q + ((t < rem) ? 1ULL : 0ULL);
        specs[t].start_k = cursor;
        specs[t].terms = len;
        cursor += len;
    }

    auto ts0 = Clock::now();
    const size_t seed_threads = std::max<size_t>(1ULL, cpu_seed_threads);
    fib::common::parallel_steal(tiles, 1ULL, std::min(seed_threads, tiles),
                                [&](size_t lo, size_t hi) {
                                    for (size_t t = lo; t < hi; ++t) {
                                        const uint64_t sk = specs[t].start_k;
                                        const size_t inner_th =
                                            (tiles == 1ULL) ? seed_threads : 1ULL;
                                        auto fk = fib::common::compute_fibonacci_takahashi(
                                            sk, inner_th);
                                        std::vector<uint64_t> fkp1;
                                        if (sk == 0ULL) {
                                            fkp1 = {1ULL};
                                        } else {
                                            fkp1.resize(
                                                std::max(fk.fn.size(), fk.fnm1.size()) + 1ULL,
                                                0ULL);
                                            const size_t nl = fib::common::add_limbs(
                                                fk.fn.data(), fk.fn.size(), fk.fnm1.data(),
                                                fk.fnm1.size(), fkp1.data());
                                            fkp1.resize(nl);
                                        }
                                        specs[t].na = static_cast<uint64_t>(fk.fn.size());
                                        specs[t].nb = static_cast<uint64_t>(fkp1.size());
                                        specs[t].work_limbs = std::max<uint64_t>(
                                            {16ULL, specs[t].na, specs[t].nb}) +
                                            specs[t].terms / 85ULL + 32ULL;
                                        specs[t].a = std::move(fk.fn);
                                        specs[t].b = std::move(fkp1);
                                    }
                                });
    auto ts1 = Clock::now();

    auto cleanup = [&]() noexcept {
        for (auto& sp : specs) {
            if (sp.d_a != nullptr) {
                cudaFree(sp.d_a);
            }
            if (sp.d_b != nullptr) {
                cudaFree(sp.d_b);
            }
            if (sp.d_res != nullptr) {
                cudaFree(sp.d_res);
            }
            if (sp.stream != nullptr) {
                cudaStreamDestroy(sp.stream);
            }
        }
    };

    RangeHbmResult out{};
    out.tiles_used = tiles;
    out.seed_ms = elapsed_ms(ts0, ts1);

    auto tk0 = Clock::now();
    try {
        for (size_t t = 0ULL; t < tiles; ++t) {
            auto& sp = specs[t];
            ck_hbm(cudaStreamCreateWithFlags(&sp.stream, cudaStreamNonBlocking),
                   "create tile stream");
            const size_t bytes = static_cast<size_t>(sp.work_limbs * sizeof(uint64_t));
            ck_hbm(cudaMalloc(&sp.d_a, bytes), "malloc tile d_a");
            ck_hbm(cudaMalloc(&sp.d_b, bytes), "malloc tile d_b");
            ck_hbm(cudaMalloc(&sp.d_res, sizeof(RangeTileOut)), "malloc tile d_res");
            ck_hbm(cudaMemsetAsync(sp.d_a, 0, bytes, sp.stream), "memset d_a");
            ck_hbm(cudaMemsetAsync(sp.d_b, 0, bytes, sp.stream), "memset d_b");
            if (sp.na > 0ULL) {
                ck_hbm(cudaMemcpyAsync(sp.d_a, sp.a.data(),
                                       static_cast<size_t>(sp.na * sizeof(uint64_t)),
                                       cudaMemcpyHostToDevice, sp.stream),
                       "H2D d_a");
            }
            if (sp.nb > 0ULL) {
                ck_hbm(cudaMemcpyAsync(sp.d_b, sp.b.data(),
                                       static_cast<size_t>(sp.nb * sizeof(uint64_t)),
                                       cudaMemcpyHostToDevice, sp.stream),
                       "H2D d_b");
            }
            k_range_hbm_tile_sweep<<<1, kTileBlock, 0, sp.stream>>>(
                sp.d_a, sp.d_b, sp.work_limbs, sp.na, sp.nb, sp.start_k, sp.terms, sp.d_res);
            ck_hbm(cudaGetLastError(), "k_range_hbm_tile_sweep");
            ck_hbm(cudaMemcpyAsync(&sp.h_res, sp.d_res, sizeof(RangeTileOut),
                                   cudaMemcpyDeviceToHost, sp.stream),
                   "D2H tile res");
        }

        for (size_t t = 0ULL; t < tiles; ++t) {
            ck_hbm(cudaStreamSynchronize(specs[t].stream), "sync tile");
            out.count += specs[t].h_res.count;
            out.total_bits += specs[t].h_res.total_bits;
            out.digest.xor64 ^= specs[t].h_res.xor64;
            out.digest.sum64 += specs[t].h_res.sum64;
            out.digest.indexed_mix_xor64 ^= specs[t].h_res.indexed_mix_xor64;
        }

        // Format `last_sci` from final term limbs of the last tile on host.
        const auto& last_sp = specs.back();
        out.last_bitlen = last_sp.h_res.last_bitlen;
        if (last_sp.h_res.last_len > 0ULL) {
            const uint64_t* d_last =
                (last_sp.h_res.last_is_b != 0U) ? last_sp.d_b : last_sp.d_a;
            const size_t nlimbs = static_cast<size_t>(last_sp.h_res.last_len);
            std::vector<uint64_t> h_last(nlimbs, 0ULL);
            ck_hbm(cudaMemcpyAsync(h_last.data(), d_last, nlimbs * sizeof(uint64_t),
                                   cudaMemcpyDeviceToHost, last_sp.stream),
                   "D2H last term");
            ck_hbm(cudaStreamSynchronize(last_sp.stream), "sync last term");
            out.last_sci = fib::common::format_scientific_limbs(
                h_last.data(), nlimbs, last_sp.h_res.last_bitlen, sci_precision);
        }
    } catch (...) {
        cleanup();
        throw;
    }
    auto tk1 = Clock::now();
    out.step_ms = elapsed_ms(tk0, tk1);
    cleanup();
    return out;
}

} // namespace fib::cuda3p

namespace fib::cuda {

int run_range_cuda_worker(const RangeCudaJob& job, std::ostream& out, std::ostream& err) {
    if (job.start > job.end) {
        err << "fibcpugpu-cuda: invalid range start > end\n";
        return 2;
    }
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cuda: invalid --precision\n";
        return 2;
    }
    if (job.format != "digest" && job.format != "none") {
        err << "fibcpugpu-cuda: GPU range supports --format digest|none, got " << job.format << "\n";
        return 2;
    }
    int dev_count = 0;
    if (cudaGetDeviceCount(&dev_count) != cudaSuccess || dev_count <= 0) {
        err << "fibcpugpu-cuda: no CUDA device available\n";
        return 4;
    }
    (void)cudaSetDevice(0);

    try {
        const std::string init_line = fib::common::format_init_stream_line(
            "cuda-range-hbm", "range", job.start, job.end, 1ULL, false);
        out << init_line << '\n';
        out.flush();

        fib::cuda3p::RangeHbmExecutor exec;
        const auto res = exec.compute_digest_range(
            job.start, job.end, job.tiles, job.precision,
            (job.threads > 0ULL) ? job.threads : 4ULL);

        const std::array<std::string, 3> digest_hex = {
            fib::common::Digest3Hash::hex16(res.digest.xor64),
            fib::common::Digest3Hash::hex16(res.digest.sum64),
            fib::common::Digest3Hash::hex16(res.digest.indexed_mix_xor64),
        };
        const std::string done_line = fib::common::format_done_range_line(
            res.count, res.seed_ms, res.step_ms, res.last_bitlen, res.last_sci, res.total_bits,
            job.format == "digest", digest_hex);
        if (done_line.size() + 1ULL > fib::common::kMaxJSONLLineBytes) {
            err << "fibcpugpu-cuda: DONE exceeds 2048 bytes\n";
            return 3;
        }
        out << done_line << '\n';
        out.flush();
        return 0;
    } catch (const fib::cuda3p::FullVramC0AbortError& ex) {
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return ex.exit_code();
    } catch (const std::exception& ex) {
        err << "fibcpugpu-cuda: range failure: " << ex.what() << "\n";
        return 4;
    }
}

} // namespace fib::cuda
