#include "stream_cuda_ops.hpp"

#include <chrono>
#include <cuda_runtime.h>
#include <vector>

namespace fib::cuda {

namespace {

using fib::common::ModulusKind;
using fib::common::ModulusSpec;
using fib::common::u128;
using fib::common::u64;

[[nodiscard]] bool check_cuda(cudaError_t err, const char* what, std::ostream& err_out) {
    if (err == cudaSuccess) {
        return true;
    }
    err_out << "fibcpugpu-cuda: " << what << ": " << cudaGetErrorString(err) << "\n";
    return false;
}

__device__ inline uint64_t reduce_u128_mers61(u128 x) noexcept {
    uint64_t lo = static_cast<uint64_t>(x) & common::kModMers61;
    uint64_t mid = static_cast<uint64_t>(x >> 61U) & common::kModMers61;
    uint64_t hi = static_cast<uint64_t>(x >> 122U);
    uint64_t s = lo + mid + hi;
    s = (s & common::kModMers61) + (s >> 61U);
    return (s >= common::kModMers61) ? (s - common::kModMers61) : s;
}

template <ModulusKind Kind>
__device__ inline void leapfrog32_step(uint64_t& a, uint64_t& b, uint64_t mod_val) noexcept {
    constexpr uint64_t F31 = 1346269ULL;
    constexpr uint64_t F32 = 2178309ULL;
    constexpr uint64_t F33 = 3524578ULL;
    if constexpr (Kind == ModulusKind::Pow2_64) {
        uint64_t na = F31 * a + F32 * b;
        uint64_t nb = F32 * a + F33 * b;
        a = na;
        b = nb;
    } else if constexpr (Kind == ModulusKind::Prime1e9p7) {
        uint64_t na = (F31 * a + F32 * b) % common::kMod1e9p7;
        uint64_t nb = (F32 * a + F33 * b) % common::kMod1e9p7;
        a = na;
        b = nb;
    } else if constexpr (Kind == ModulusKind::Mersenne61) {
        u128 s1 = static_cast<u128>(F31) * a + static_cast<u128>(F32) * b;
        u128 s2 = static_cast<u128>(F32) * a + static_cast<u128>(F33) * b;
        a = reduce_u128_mers61(s1);
        b = reduce_u128_mers61(s2);
    } else if constexpr (Kind == ModulusKind::CRT2x32) {
        uint64_t a1 = a >> 32U;
        uint64_t a2 = a & 0xffffffffULL;
        uint64_t b1 = b >> 32U;
        uint64_t b2 = b & 0xffffffffULL;
        uint64_t na1 = (F31 * a1 + F32 * b1) % common::kMod1e9p7;
        uint64_t nb1 = (F32 * a1 + F33 * b1) % common::kMod1e9p7;
        uint64_t na2 = (F31 * a2 + F32 * b2) % common::kModCRTSecond;
        uint64_t nb2 = (F32 * a2 + F33 * b2) % common::kModCRTSecond;
        a = common::pack_crt2x32(na1, na2);
        b = common::pack_crt2x32(nb1, nb2);
    } else {
        uint64_t na = common::add_mod_u64(common::mul_mod_u64(a, F31, mod_val),
                                          common::mul_mod_u64(b, F32, mod_val), mod_val);
        uint64_t nb = common::add_mod_u64(common::mul_mod_u64(a, F32, mod_val),
                                          common::mul_mod_u64(b, F33, mod_val), mod_val);
        a = na;
        b = nb;
    }
}

__device__ inline void reduce_digest_block(uint64_t lx, uint64_t ls, uint64_t lmix,
                                           unsigned long long* d_out) noexcept {
    unsigned int lane = threadIdx.x & 31U;
    unsigned int wid = threadIdx.x >> 5U;
    for (int offset = 16; offset > 0; offset >>= 1) {
        lx ^= __shfl_xor_sync(0xffffffffU, lx, offset);
        ls += __shfl_xor_sync(0xffffffffU, ls, offset);
        lmix ^= __shfl_xor_sync(0xffffffffU, lmix, offset);
    }
    __shared__ uint64_t s_xor[32];
    __shared__ uint64_t s_sum[32];
    __shared__ uint64_t s_mix[32];
    if (lane == 0U) {
        s_xor[wid] = lx;
        s_sum[wid] = ls;
        s_mix[wid] = lmix;
    }
    __syncthreads();
    unsigned int num_warps = (blockDim.x + 31U) >> 5U;
    if (wid == 0U) {
        uint64_t bx = (lane < num_warps) ? s_xor[lane] : 0ULL;
        uint64_t bs = (lane < num_warps) ? s_sum[lane] : 0ULL;
        uint64_t bmix = (lane < num_warps) ? s_mix[lane] : 0ULL;
        for (int offset = 16; offset > 0; offset >>= 1) {
            bx ^= __shfl_xor_sync(0xffffffffU, bx, offset);
            bs += __shfl_xor_sync(0xffffffffU, bs, offset);
            bmix ^= __shfl_xor_sync(0xffffffffU, bmix, offset);
        }
        if (lane == 0U) {
            atomicXor(d_out + 0, static_cast<unsigned long long>(bx));
            atomicAdd(d_out + 1, static_cast<unsigned long long>(bs));
            atomicXor(d_out + 2, static_cast<unsigned long long>(bmix));
        }
    }
}

} // namespace

template <ModulusKind Kind, bool RawXorOnly>
__global__ void kernel_mod_blockadd_digest(uint64_t start, uint64_t count, uint64_t mod_val,
                                           unsigned long long* d_out) {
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

    if (tid < active_threads) {
        uint64_t base_chunk = count / active_threads;
        uint64_t rem = count % active_threads;
        uint64_t offset = tid * base_chunk + (tid < rem ? tid : rem);
        uint64_t len = base_chunk + (tid < rem ? 1ULL : 0ULL);
        uint64_t k = start + offset;

        const ModulusSpec spec{Kind, mod_val, 8U};
        uint64_t a = 0ULL, b = 0ULL;
        common::fib_pair_mod_spec_out(k, spec, a, b);

        for (uint64_t i = 0ULL; i < len; ++i, ++k) {
            lx ^= a;
            if constexpr (!RawXorOnly) {
                ls += a;
                lmix ^= common::splitmix64(k ^ common::splitmix64(a));
            }
            uint64_t nxt = common::mod_add_step(a, b, spec);
            a = b;
            b = nxt;
        }
    }

    reduce_digest_block(lx, ls, lmix, d_out);
}

template <ModulusKind Kind>
__global__ void kernel_mod_leapfrog32_digest(uint64_t start, uint64_t count, uint64_t mod_val,
                                             unsigned long long* d_out) {
    uint64_t num_tiles = (count + 31ULL) >> 5U;
    uint64_t warps_per_block = blockDim.x >> 5U;
    uint64_t block_warp_base = static_cast<uint64_t>(blockIdx.x) * warps_per_block;
    if (block_warp_base >= num_tiles) {
        return;
    }

    uint64_t lane = threadIdx.x & 31U;
    uint64_t warp_id = block_warp_base + (threadIdx.x >> 5U);
    uint64_t total_warps = static_cast<uint64_t>(gridDim.x) * warps_per_block;
    uint64_t active_warps = (num_tiles < total_warps) ? num_tiles : total_warps;

    uint64_t lx = 0ULL;
    uint64_t ls = 0ULL;
    uint64_t lmix = 0ULL;

    if (warp_id < active_warps) {
        uint64_t base_t = num_tiles / active_warps;
        uint64_t rem_t = num_tiles % active_warps;
        uint64_t tile_start = warp_id * base_t + (warp_id < rem_t ? warp_id : rem_t);
        uint64_t tile_count = base_t + (warp_id < rem_t ? 1ULL : 0ULL);
        uint64_t idx = (tile_start << 5U) + lane;
        uint64_t end_idx = (tile_start + tile_count) << 5U;
        if (end_idx > count) {
            end_idx = count;
        }

        if (idx < end_idx) {
            const ModulusSpec spec{Kind, mod_val, 8U};
            uint64_t a = 0ULL, b = 0ULL;
            common::fib_pair_mod_spec_out(start + idx, spec, a, b);

            for (uint64_t cur = idx; cur < end_idx; cur += 32ULL) {
                uint64_t k = start + cur;
                lx ^= a;
                ls += a;
                lmix ^= common::splitmix64(k ^ common::splitmix64(a));
                leapfrog32_step<Kind>(a, b, mod_val);
            }
        }
    }

    reduce_digest_block(lx, ls, lmix, d_out);
}

template <ModulusKind Kind, int WordBytes>
__global__ void kernel_mod_leapfrog32_vram(uint64_t start, uint64_t count, uint64_t mod_val,
                                           void* d_out_raw) {
    uint64_t num_tiles = (count + 31ULL) >> 5U;
    uint64_t warps_per_block = blockDim.x >> 5U;
    uint64_t warp_id = static_cast<uint64_t>(blockIdx.x) * warps_per_block + (threadIdx.x >> 5U);
    uint64_t total_warps = static_cast<uint64_t>(gridDim.x) * warps_per_block;
    uint64_t active_warps = (num_tiles < total_warps) ? num_tiles : total_warps;
    if (warp_id >= active_warps) {
        return;
    }

    uint64_t lane = threadIdx.x & 31U;
    uint64_t base_t = num_tiles / active_warps;
    uint64_t rem_t = num_tiles % active_warps;
    uint64_t tile_start = warp_id * base_t + (warp_id < rem_t ? warp_id : rem_t);
    uint64_t tile_count = base_t + (warp_id < rem_t ? 1ULL : 0ULL);

    uint64_t idx = (tile_start << 5U) + lane;
    uint64_t end_idx = (tile_start + tile_count) << 5U;
    if (end_idx > count) {
        end_idx = count;
    }
    if (idx >= end_idx) {
        return;
    }

    const ModulusSpec spec{Kind, mod_val, static_cast<uint8_t>(WordBytes)};
    uint64_t a = 0ULL, b = 0ULL;
    common::fib_pair_mod_spec_out(start + idx, spec, a, b);

    uint64_t full_end = end_idx & ~31ULL;
    if constexpr (WordBytes == 4) {
        auto* out32 = static_cast<uint32_t*>(d_out_raw);
        for (; idx < full_end; idx += 32ULL) {
            out32[idx] = static_cast<uint32_t>(a);
            leapfrog32_step<Kind>(a, b, mod_val);
        }
        if (idx < end_idx) {
            out32[idx] = static_cast<uint32_t>(a);
        }
    } else {
        auto* out64 = static_cast<uint64_t*>(d_out_raw);
        for (; idx < full_end; idx += 32ULL) {
            out64[idx] = a;
            leapfrog32_step<Kind>(a, b, mod_val);
        }
        if (idx < end_idx) {
            out64[idx] = a;
        }
    }
}

namespace {

template <ModulusKind Kind>
bool launch_blockadd_kind(uint64_t start, uint64_t count, uint64_t mod_val, int grid, int block,
                          bool raw_xor_only, unsigned long long* d_out, std::ostream& err) {
    if (raw_xor_only) {
        kernel_mod_blockadd_digest<Kind, true><<<grid, block>>>(start, count, mod_val, d_out);
    } else {
        kernel_mod_blockadd_digest<Kind, false><<<grid, block>>>(start, count, mod_val, d_out);
    }
    return check_cuda(cudaGetLastError(), "launch kernel_mod_blockadd_digest", err);
}

template <ModulusKind Kind>
bool launch_leapfrog_digest_kind(uint64_t start, uint64_t count, uint64_t mod_val, int grid,
                                 int block, unsigned long long* d_out, std::ostream& err) {
    kernel_mod_leapfrog32_digest<Kind><<<grid, block>>>(start, count, mod_val, d_out);
    return check_cuda(cudaGetLastError(), "launch kernel_mod_leapfrog32_digest", err);
}

template <ModulusKind Kind>
bool launch_leapfrog_vram_kind(uint64_t start, uint64_t count, const ModulusSpec& spec, void* d_out,
                               int grid, int block, std::ostream& err) {
    if (spec.word_bytes == 4U) {
        kernel_mod_leapfrog32_vram<Kind, 4><<<grid, block>>>(start, count, spec.value, d_out);
    } else {
        kernel_mod_leapfrog32_vram<Kind, 8><<<grid, block>>>(start, count, spec.value, d_out);
    }
    return check_cuda(cudaGetLastError(), "launch kernel_mod_leapfrog32_vram", err);
}

} // namespace

bool init_cuda_device(std::ostream& err) {
    int count = 0;
    if (!check_cuda(cudaGetDeviceCount(&count), "cudaGetDeviceCount", err)) {
        return false;
    }
    if (count <= 0) {
        err << "fibcpugpu-cuda: no CUDA device found\n";
        return false;
    }
    if (!check_cuda(cudaSetDevice(0), "cudaSetDevice(0)", err)) {
        return false;
    }
    if (!check_cuda(cudaFree(nullptr), "cudaFree(0) context init", err)) {
        return false;
    }
    return true;
}

bool run_cuda_mod_blockadd_digest(uint64_t start, uint64_t count, const ModulusSpec& spec,
                                  int grid, int block, bool raw_xor_only, CudaDigestResult& out,
                                  std::ostream& err) {
    if (!init_cuda_device(err)) {
        return false;
    }
    unsigned long long* d_out = nullptr;
    if (!check_cuda(cudaMalloc(&d_out, 3ULL * sizeof(unsigned long long)), "cudaMalloc d_out",
                    err)) {
        return false;
    }
    bool ok = check_cuda(cudaMemset(d_out, 0, 3ULL * sizeof(unsigned long long)),
                         "cudaMemset d_out", err);

    cudaEvent_t ev_start = nullptr, ev_stop = nullptr;
    if (ok) {
        ok = check_cuda(cudaEventCreate(&ev_start), "cudaEventCreate start", err) &&
             check_cuda(cudaEventCreate(&ev_stop), "cudaEventCreate stop", err);
    }
    if (ok) {
        ok = check_cuda(cudaEventRecord(ev_start), "cudaEventRecord start", err);
    }
    if (ok) {
        switch (spec.kind) {
        case ModulusKind::Pow2_64:
            ok = launch_blockadd_kind<ModulusKind::Pow2_64>(start, count, spec.value, grid, block,
                                                            raw_xor_only, d_out, err);
            break;
        case ModulusKind::Prime1e9p7:
            ok = launch_blockadd_kind<ModulusKind::Prime1e9p7>(start, count, spec.value, grid,
                                                               block, raw_xor_only, d_out, err);
            break;
        case ModulusKind::Mersenne61:
            ok = launch_blockadd_kind<ModulusKind::Mersenne61>(start, count, spec.value, grid,
                                                               block, raw_xor_only, d_out, err);
            break;
        case ModulusKind::CRT2x32:
            ok = launch_blockadd_kind<ModulusKind::CRT2x32>(start, count, spec.value, grid, block,
                                                            raw_xor_only, d_out, err);
            break;
        case ModulusKind::Custom:
        default:
            ok = launch_blockadd_kind<ModulusKind::Custom>(start, count, spec.value, grid, block,
                                                           raw_xor_only, d_out, err);
            break;
        }
    }
    unsigned long long host_res[3]{};
    if (ok) {
        ok = check_cuda(cudaEventRecord(ev_stop), "cudaEventRecord stop", err) &&
             check_cuda(cudaEventSynchronize(ev_stop), "cudaEventSynchronize stop", err) &&
             check_cuda(cudaMemcpy(host_res, d_out, sizeof(host_res), cudaMemcpyDeviceToHost),
                        "cudaMemcpy D2H mod blockadd", err);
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

    out = CudaDigestResult{};
    out.digest.xor64 = static_cast<uint64_t>(host_res[0]);
    out.digest.sum64 = static_cast<uint64_t>(host_res[1]);
    out.digest.indexed_mix_xor64 = static_cast<uint64_t>(host_res[2]);
    out.kernel_ms = static_cast<double>(ms);
    return ok;
}

bool run_cuda_mod_leapfrog32_digest(uint64_t start, uint64_t count, const ModulusSpec& spec,
                                    int grid, int block, CudaDigestResult& out, std::ostream& err) {
    if (!init_cuda_device(err)) {
        return false;
    }
    unsigned long long* d_out = nullptr;
    if (!check_cuda(cudaMalloc(&d_out, 3ULL * sizeof(unsigned long long)), "cudaMalloc d_out",
                    err)) {
        return false;
    }
    bool ok = check_cuda(cudaMemset(d_out, 0, 3ULL * sizeof(unsigned long long)),
                         "cudaMemset d_out", err);

    cudaEvent_t ev_start = nullptr, ev_stop = nullptr;
    if (ok) {
        ok = check_cuda(cudaEventCreate(&ev_start), "cudaEventCreate start", err) &&
             check_cuda(cudaEventCreate(&ev_stop), "cudaEventCreate stop", err);
    }
    if (ok) {
        ok = check_cuda(cudaEventRecord(ev_start), "cudaEventRecord start", err);
    }
    if (ok) {
        switch (spec.kind) {
        case ModulusKind::Pow2_64:
            ok = launch_leapfrog_digest_kind<ModulusKind::Pow2_64>(start, count, spec.value, grid,
                                                                   block, d_out, err);
            break;
        case ModulusKind::Prime1e9p7:
            ok = launch_leapfrog_digest_kind<ModulusKind::Prime1e9p7>(start, count, spec.value,
                                                                      grid, block, d_out, err);
            break;
        case ModulusKind::Mersenne61:
            ok = launch_leapfrog_digest_kind<ModulusKind::Mersenne61>(start, count, spec.value,
                                                                      grid, block, d_out, err);
            break;
        case ModulusKind::CRT2x32:
            ok = launch_leapfrog_digest_kind<ModulusKind::CRT2x32>(start, count, spec.value, grid,
                                                                   block, d_out, err);
            break;
        case ModulusKind::Custom:
        default:
            ok = launch_leapfrog_digest_kind<ModulusKind::Custom>(start, count, spec.value, grid,
                                                                  block, d_out, err);
            break;
        }
    }
    unsigned long long host_res[3]{};
    if (ok) {
        ok = check_cuda(cudaEventRecord(ev_stop), "cudaEventRecord stop", err) &&
             check_cuda(cudaEventSynchronize(ev_stop), "cudaEventSynchronize stop", err) &&
             check_cuda(cudaMemcpy(host_res, d_out, sizeof(host_res), cudaMemcpyDeviceToHost),
                        "cudaMemcpy D2H mod leapfrog", err);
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

    out = CudaDigestResult{};
    out.digest.xor64 = static_cast<uint64_t>(host_res[0]);
    out.digest.sum64 = static_cast<uint64_t>(host_res[1]);
    out.digest.indexed_mix_xor64 = static_cast<uint64_t>(host_res[2]);
    out.kernel_ms = static_cast<double>(ms);
    return ok;
}

bool run_cuda_mod_leapfrog32_vram(uint64_t start, uint64_t count, const ModulusSpec& spec,
                                  void* d_out, int grid, int block, double& out_kernel_ms,
                                  std::ostream& err) {
    cudaEvent_t ev_start = nullptr, ev_stop = nullptr;
    if (!check_cuda(cudaEventCreate(&ev_start), "cudaEventCreate start", err) ||
        !check_cuda(cudaEventCreate(&ev_stop), "cudaEventCreate stop", err)) {
        if (ev_start != nullptr) {
            (void)cudaEventDestroy(ev_start);
        }
        return false;
    }
    bool ok = check_cuda(cudaEventRecord(ev_start), "cudaEventRecord start", err);
    if (ok) {
        switch (spec.kind) {
        case ModulusKind::Pow2_64:
            ok = launch_leapfrog_vram_kind<ModulusKind::Pow2_64>(start, count, spec, d_out, grid,
                                                                 block, err);
            break;
        case ModulusKind::Prime1e9p7:
            ok = launch_leapfrog_vram_kind<ModulusKind::Prime1e9p7>(start, count, spec, d_out, grid,
                                                                    block, err);
            break;
        case ModulusKind::Mersenne61:
            ok = launch_leapfrog_vram_kind<ModulusKind::Mersenne61>(start, count, spec, d_out, grid,
                                                                    block, err);
            break;
        case ModulusKind::CRT2x32:
            ok = launch_leapfrog_vram_kind<ModulusKind::CRT2x32>(start, count, spec, d_out, grid,
                                                                 block, err);
            break;
        case ModulusKind::Custom:
        default:
            ok = launch_leapfrog_vram_kind<ModulusKind::Custom>(start, count, spec, d_out, grid,
                                                                block, err);
            break;
        }
    }
    if (ok) {
        ok = check_cuda(cudaEventRecord(ev_stop), "cudaEventRecord stop", err) &&
             check_cuda(cudaEventSynchronize(ev_stop), "cudaEventSynchronize stop", err);
    }
    float ms = 0.0f;
    if (ok) {
        (void)cudaEventElapsedTime(&ms, ev_start, ev_stop);
    }
    (void)cudaEventDestroy(ev_start);
    (void)cudaEventDestroy(ev_stop);
    out_kernel_ms = static_cast<double>(ms);
    return ok;
}

} // namespace fib::cuda
