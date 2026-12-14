#include "pipeline_cuda_ops.hpp"

#include "carry_2pass.hpp"
#include "dag_executor.hpp"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "primes_device.cuh"

#include <algorithm>
#include <cstdlib>
#include <cstring>
#include <vector>

namespace fib::cuda {

namespace {

constexpr uint64_t kMiB = 1024ULL * 1024ULL;

template <int PrimeIdx>
__global__ void k_reduce_and_zero_inplace(uint64_t* buf, uint64_t l_limbs, uint64_t n) {
    constexpr uint64_t P = PrimeTraits<PrimeIdx>::P;
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    for (uint64_t idx = static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                        static_cast<uint64_t>(threadIdx.x);
         idx < n; idx += stride) {
        if (idx < l_limbs) {
            buf[idx] = d_reduce_u64<P>(buf[idx]);
        } else {
            buf[idx] = 0ULL;
        }
    }
}

__global__ void k_inject_tail_fault_bit(uint64_t* buf, uint64_t idx) {
    if (threadIdx.x == 0U && blockIdx.x == 0U) {
        buf[idx] ^= (1ULL << 37U);
    }
}

void ck_cuda(cudaError_t err, const char* what) {
    if (err != cudaSuccess) {
        throw PipelineAbortError(4, std::string("CUDA error (") + what + "): " +
                                        cudaGetErrorString(err));
    }
}

void launch_reduce_and_zero_inplace(int prime_idx, uint64_t* d_buf, uint64_t l_limbs, uint64_t n,
                                    cudaStream_t stream) {
    uint64_t blk_u64 = (n + 255ULL) / 256ULL;
    const uint32_t blocks = static_cast<uint32_t>(std::min<uint64_t>(blk_u64, 65535ULL));
    switch (prime_idx) {
    case 0:
        k_reduce_and_zero_inplace<0><<<blocks, 256, 0, stream>>>(d_buf, l_limbs, n);
        break;
    case 1:
        k_reduce_and_zero_inplace<1><<<blocks, 256, 0, stream>>>(d_buf, l_limbs, n);
        break;
    case 2:
        k_reduce_and_zero_inplace<2><<<blocks, 256, 0, stream>>>(d_buf, l_limbs, n);
        break;
    default:
        throw PipelineAbortError(4, "invalid prime index in launch_reduce_and_zero_inplace");
    }
    ck_cuda(cudaGetLastError(), "k_reduce_and_zero_inplace");
}

template <int PrimeIdx>
__global__ void k_add_scalar_domain_inplace(uint64_t* buf, uint64_t n, uint64_t val_domain) {
    constexpr uint64_t P = PrimeTraits<PrimeIdx>::P;
    const uint64_t stride = static_cast<uint64_t>(gridDim.x) * static_cast<uint64_t>(blockDim.x);
    for (uint64_t i = static_cast<uint64_t>(blockIdx.x) * static_cast<uint64_t>(blockDim.x) +
                      static_cast<uint64_t>(threadIdx.x);
         i < n; i += stride) {
        buf[i] = d_add_mod<P>(buf[i], val_domain);
    }
}

void launch_add_scalar_domain_inplace(int prime_idx, uint64_t* d_buf, uint64_t n,
                                      uint64_t scalar_val, cudaStream_t stream) {
    if (prime_idx < 0 || prime_idx >= 3) {
        throw PipelineAbortError(4, "invalid prime index in launch_add_scalar_domain_inplace");
    }
    // NttContext::forward outputs residues in standard domain [0, P), because
    // k_row_mul_pointwise compensates with h_to_r2_domain(inv_n) = R^2 * N^-1.
    const uint64_t dom = scalar_val % kPrimeP[prime_idx];
    if (dom == 0ULL || n == 0ULL) {
        return;
    }
    uint64_t blk_u64 = (n + 255ULL) / 256ULL;
    if (blk_u64 > 65535ULL) {
        blk_u64 = 65535ULL;
    }
    const dim3 blocks(static_cast<unsigned int>(std::max<uint64_t>(1ULL, blk_u64)));
    switch (prime_idx) {
    case 0:
        k_add_scalar_domain_inplace<0><<<blocks, 256, 0, stream>>>(d_buf, n, dom);
        break;
    case 1:
        k_add_scalar_domain_inplace<1><<<blocks, 256, 0, stream>>>(d_buf, n, dom);
        break;
    case 2:
        k_add_scalar_domain_inplace<2><<<blocks, 256, 0, stream>>>(d_buf, n, dom);
        break;
    default:
        throw PipelineAbortError(4, "invalid prime index in launch_add_scalar_domain_inplace");
    }
    ck_cuda(cudaGetLastError(), "k_add_scalar_domain_inplace");
}

[[nodiscard]] uint64_t estimate_max_n_from_vram(uint64_t vram_free_bytes) noexcept {
    const uint64_t budget = fib::cuda3p::v_budget_bytes(vram_free_bytes);
    if (budget < fib::cuda3p::req_tier_guard_bytes(fib::cuda3p::VRAMTier::Ci, 1000000ULL)) {
        return 0ULL;
    }
    uint64_t lo = 1000000ULL;
    uint64_t hi = 1000000000000ULL;
    while (lo < hi) {
        const uint64_t mid = lo + (hi - lo + 1ULL) / 2ULL;
        if (fib::cuda3p::req_tier_guard_bytes(fib::cuda3p::VRAMTier::Ci, mid) <= budget) {
            lo = mid;
        } else {
            hi = mid - 1ULL;
        }
    }
    return lo;
}

[[nodiscard]] constexpr uint64_t prime_by_idx(int idx) noexcept {
    return (idx == 0) ? fib::common::P1 : ((idx == 1) ? fib::common::P2 : fib::common::P3);
}

[[nodiscard]] inline uint64_t add_mod_prime(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const unsigned __int128 s = static_cast<unsigned __int128>(a) + static_cast<unsigned __int128>(b);
    return (s >= p) ? static_cast<uint64_t>(s - p) : static_cast<uint64_t>(s);
}

[[nodiscard]] inline uint64_t add_mul2_mod_prime(uint64_t cur, uint64_t mval, uint64_t p) noexcept {
    const uint64_t m2 = add_mod_prime(mval, mval, p);
    return add_mod_prime(cur, m2, p);
}

void parallel_copy_u64(uint64_t* __restrict dst, const uint64_t* __restrict src, size_t count,
                       size_t num_threads) {
    if (count == 0ULL) {
        return;
    }
    if (num_threads <= 1ULL || count < 131072ULL) {
        std::memcpy(dst, src, count * sizeof(uint64_t));
        return;
    }
    fib::common::parallel_steal(count, 32768ULL, num_threads, [&](size_t lo, size_t hi) {
        std::memcpy(dst + lo, src + lo, (hi - lo) * sizeof(uint64_t));
    });
}

void parallel_zero_u64(uint64_t* dst, size_t count, size_t num_threads) {
    if (count == 0ULL) {
        return;
    }
    if (num_threads <= 1ULL || count < 131072ULL) {
        std::memset(dst, 0, count * sizeof(uint64_t));
        return;
    }
    fib::common::parallel_steal(count, 32768ULL, num_threads, [&](size_t lo, size_t hi) {
        std::memset(dst + lo, 0, (hi - lo) * sizeof(uint64_t));
    });
}

size_t parallel_add_limbs_buf(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                              fib::common::Aligned4KBuffer<uint64_t>& out, size_t num_threads) {
    const size_t n = std::max(na, nb);
    out.allocate(n + 1ULL, false);
    if (n == 0ULL) {
        out[0] = 0ULL;
        return 0ULL;
    }
    if (num_threads <= 1ULL || n < 65536ULL) {
        const size_t w = fib::common::add_limbs(a, na, b, nb, out.data());
        return fib::common::trim_limbs(out.data(), w);
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> carries(nblk, 0U);
    fib::common::parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            uint64_t c = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = (i < na) ? a[i] : 0ULL;
                const uint64_t bv = (i < nb) ? b[i] : 0ULL;
                const uint64_t s1 = av + bv;
                const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
                const uint64_t s2 = s1 + c;
                const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                out[i] = s2;
                c = c1 + c2;
            }
            carries[blk] = static_cast<uint8_t>(c);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(n, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = out[i];
            const uint64_t nxt = cur + run;
            run = (nxt < cur) ? 1ULL : 0ULL;
            out[i] = nxt;
        }
        run += carries[blk];
    }
    out[n] = run;
    return fib::common::trim_limbs(out.data(), n + 1ULL);
}

void parallel_sub_inplace(uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                          size_t num_threads) {
    const size_t n = std::min(na, nb);
    if (n == 0ULL) {
        if (nb > na && fib::common::trim_limbs(b, nb) > na) {
            throw PipelineAbortError(4, "parallel_sub_inplace underflow (nb > na)");
        }
        return;
    }
    if (num_threads <= 1ULL || n < 65536ULL) {
        uint64_t bw = 0ULL;
        for (size_t i = 0ULL; i < n; ++i) {
            const uint64_t av = a[i];
            const uint64_t bv = b[i];
            const uint64_t d1 = av - bv;
            const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
            const uint64_t d2 = d1 - bw;
            const uint64_t b2 = (d1 < bw) ? 1ULL : 0ULL;
            a[i] = d2;
            bw = b1 + b2;
        }
        for (size_t i = n; i < na && bw != 0ULL; ++i) {
            const uint64_t av = a[i];
            a[i] = av - bw;
            bw = (av < bw) ? 1ULL : 0ULL;
        }
        if (bw != 0ULL) {
            throw PipelineAbortError(4, "parallel_sub_inplace underflow");
        }
        return;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> borrows(nblk, 0U);
    fib::common::parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            uint64_t bw = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = a[i];
                const uint64_t bv = b[i];
                const uint64_t d1 = av - bv;
                const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
                const uint64_t d2 = d1 - bw;
                const uint64_t b2 = (d1 < bw) ? 1ULL : 0ULL;
                a[i] = d2;
                bw = b1 + b2;
            }
            borrows[blk] = static_cast<uint8_t>(bw);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(n, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = a[i];
            a[i] = cur - run;
            run = (cur < run) ? 1ULL : 0ULL;
        }
        run += borrows[blk];
    }
    for (size_t i = n; i < na && run != 0ULL; ++i) {
        const uint64_t cur = a[i];
        a[i] = cur - run;
        run = (cur < run) ? 1ULL : 0ULL;
    }
    if (run != 0ULL) {
        throw PipelineAbortError(4, "parallel_sub_inplace underflow");
    }
}

void parallel_add_shifted_inplace(std::vector<uint64_t>& dst, size_t shift, const uint64_t* src,
                                  size_t nsrc, size_t num_threads) {
    if (nsrc == 0ULL) {
        return;
    }
    if (dst.size() < shift + nsrc + 1ULL) {
        dst.resize(shift + nsrc + 1ULL, 0ULL);
    }
    uint64_t* d = dst.data() + shift;
    const size_t tail_cap = dst.size() - shift;
    if (num_threads <= 1ULL || nsrc < 65536ULL) {
        uint64_t c = 0ULL;
        for (size_t i = 0ULL; i < nsrc; ++i) {
            const uint64_t cur = d[i];
            const uint64_t s1 = cur + src[i];
            const uint64_t c1 = (s1 < cur) ? 1ULL : 0ULL;
            const uint64_t s2 = s1 + c;
            const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
            d[i] = s2;
            c = c1 + c2;
        }
        size_t pos = nsrc;
        while (c != 0ULL) {
            if (pos >= tail_cap) {
                dst.push_back(c);
                break;
            }
            const uint64_t cur = d[pos];
            d[pos] = cur + c;
            c = (d[pos] < cur) ? 1ULL : 0ULL;
            ++pos;
        }
        return;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (nsrc + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> carries(nblk, 0U);
    fib::common::parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(nsrc, lo + kBlock);
            uint64_t c = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t cur = d[i];
                const uint64_t s1 = cur + src[i];
                const uint64_t c1 = (s1 < cur) ? 1ULL : 0ULL;
                const uint64_t s2 = s1 + c;
                const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                d[i] = s2;
                c = c1 + c2;
            }
            carries[blk] = static_cast<uint8_t>(c);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(nsrc, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = d[i];
            d[i] = cur + run;
            run = (d[i] < cur) ? 1ULL : 0ULL;
        }
        run += carries[blk];
    }
    size_t pos = nsrc;
    while (run != 0ULL) {
        if (pos >= tail_cap) {
            dst.push_back(run);
            break;
        }
        const uint64_t cur = d[pos];
        d[pos] = cur + run;
        run = (d[pos] < cur) ? 1ULL : 0ULL;
        ++pos;
    }
}

bool check_sentinel_sync(const fib::cuda3p::NttContext& ctx, const uint64_t* d_buf,
                         uint64_t start_idx, uint64_t n, uint32_t* d_flag, uint32_t* h_flag,
                         cudaStream_t stream) {
    ctx.launch_check_tail_zero(d_buf, start_idx, n, d_flag, stream);
    ck_cuda(cudaMemcpyAsync(h_flag, d_flag, sizeof(uint32_t), cudaMemcpyDeviceToHost, stream),
            "D2H sentinel flag");
    ck_cuda(cudaStreamSynchronize(stream), "sync sentinel");
    return (*h_flag == 0U);
}

} // namespace

Pipeline3Stage::~Pipeline3Stage() { destroy(); }

void Pipeline3Stage::destroy() noexcept {
    for (size_t s = 0ULL; s < kRingSlots; ++s) {
        if (ring_events_[s] != nullptr) {
            cudaEventDestroy(ring_events_[s]);
            ring_events_[s] = nullptr;
        }
    }
    if (ev_dma_to_compute_ != nullptr) {
        cudaEventDestroy(ev_dma_to_compute_);
        ev_dma_to_compute_ = nullptr;
    }
    if (ev_compute_to_dma_ != nullptr) {
        cudaEventDestroy(ev_compute_to_dma_);
        ev_compute_to_dma_ = nullptr;
    }
    if (stream_compute_ != nullptr) {
        cudaStreamDestroy(stream_compute_);
        stream_compute_ = nullptr;
    }
    if (stream_dma_ != nullptr) {
        cudaStreamDestroy(stream_dma_);
        stream_dma_ = nullptr;
    }
    if (ring_host_ != nullptr) {
        cudaFreeHost(ring_host_);
        ring_host_ = nullptr;
    }
    if (h_flag_ != nullptr) {
        cudaFreeHost(h_flag_);
        h_flag_ = nullptr;
    }
    if (d_flag_ != nullptr) {
        cudaFree(d_flag_);
        d_flag_ = nullptr;
    }
    if (d_half_ != nullptr) {
        cudaFree(d_half_);
        d_half_ = nullptr;
    }
    if (d_buf_b_ != nullptr) {
        cudaFree(d_buf_b_);
        d_buf_b_ = nullptr;
    }
    if (d_buf_a_ != nullptr) {
        cudaFree(d_buf_a_);
        d_buf_a_ = nullptr;
    }
    ctx_.destroy();
    if (bailey_) {
        bailey_->destroy();
        bailey_.reset();
    }
    slot_words_ = 0ULL;
    max_buf_words_ = 0ULL;
    max_half_words_ = 0ULL;
    initialized_ = false;
}

void Pipeline3Stage::init(uint64_t max_n, size_t num_threads, std::ostream& /*err_out*/) {
    destroy();
    num_threads_ =
        (num_threads == 0ULL) ? fib::common::StealPool::default_hw_threads() : num_threads;

    int dev_count = 0;
    ck_cuda(cudaGetDeviceCount(&dev_count), "cudaGetDeviceCount");
    if (dev_count <= 0) {
        throw PipelineAbortError(4, "no CUDA device available");
    }
    ck_cuda(cudaSetDevice(0), "cudaSetDevice(0)");

    size_t free_b = 0ULL;
    size_t total_b = 0ULL;
    ck_cuda(cudaMemGetInfo(&free_b, &total_b), "cudaMemGetInfo");
    vram_free_bytes_ = static_cast<uint64_t>(free_b);

    if (const char* env_max_mib = std::getenv("FIBCPUGPU_MAX_VRAM_MIB");
        env_max_mib != nullptr && *env_max_mib != '\0') {
        uint64_t cap_mib = 0ULL;
        bool ok = true;
        for (const char* p = env_max_mib; *p != '\0'; ++p) {
            if (*p < '0' || *p > '9') {
                ok = false;
                break;
            }
            cap_mib = cap_mib * 10ULL + static_cast<uint64_t>(*p - '0');
        }
        if (ok && cap_mib > 0ULL && cap_mib * kMiB < vram_free_bytes_) {
            vram_free_bytes_ = cap_mib * kMiB;
        }
    }

    uint64_t req_bytes = 0ULL;
    tier_ = fib::cuda3p::select_vram_tier(vram_free_bytes_, max_n, &vram_budget_bytes_, &req_bytes);
    if (has_tier_override_) {
        tier_ = tier_override_;
    }
    if (tier_ == fib::cuda3p::VRAMTier::Ciii) {
        const uint64_t ciii_req =
            fib::cuda3p::req_tier_guard_bytes(fib::cuda3p::VRAMTier::Ciii, max_n);
        if (vram_free_bytes_ < ciii_req) {
            const uint64_t max_sup = estimate_max_n_from_vram(vram_free_bytes_);
            throw PipelineAbortError(
                4, "CUDA VRAM insufficient even for C(iii) Bailey fallback (max_supported_n=" +
                       std::to_string(max_sup) + ", requested_bytes=" + std::to_string(ciii_req) +
                       ", free_bytes=" + std::to_string(vram_free_bytes_) + ")");
        }
        const uint64_t max_a_limbs =
            std::max<uint64_t>(1024ULL, fib::cuda3p::limbs_for_fib(max_n / 2ULL + (max_n & 1ULL)));
        const uint64_t max_bailey_nfft = fib::cuda3p::next_5smooth(2ULL * max_a_limbs);
        max_buf_words_ = 0ULL;
        max_half_words_ = 0ULL;
        bailey_ = std::make_unique<fib::cuda3p::Bailey4StepExecutor>();
        try {
            bailey_->init(max_bailey_nfft, spill_dir_);
        } catch (const fib::cuda3p::BaileyAbortError& ex) {
            throw PipelineAbortError(ex.exit_code(), ex.what());
        }
        initialized_ = true;
        return;
    }

    const uint64_t max_a_limbs =
        std::max<uint64_t>(1024ULL, fib::cuda3p::limbs_for_fib(max_n / 2ULL + (max_n & 1ULL)));
    if (tier_ == fib::cuda3p::VRAMTier::CiiB && max_a_limbs >= 8192ULL) {
        max_half_words_ = (max_a_limbs + 1ULL) / 2ULL;
        max_buf_words_ = fib::cuda3p::next_5smooth(2ULL * max_half_words_);
        ck_cuda(cudaMalloc(&d_buf_a_, max_buf_words_ * sizeof(uint64_t)), "malloc d_buf_a C(ii-b)");
        ck_cuda(cudaMalloc(&d_buf_b_, max_buf_words_ * sizeof(uint64_t)), "malloc d_buf_b C(ii-b)");
        ck_cuda(cudaMalloc(&d_half_, max_half_words_ * sizeof(uint64_t)), "malloc d_half C(ii-b)");
    } else {
        if (tier_ == fib::cuda3p::VRAMTier::CiiB) {
            tier_ = fib::cuda3p::VRAMTier::Ci;
        }
        max_half_words_ = 0ULL;
        max_buf_words_ = fib::cuda3p::next_5smooth(2ULL * max_a_limbs);
        ck_cuda(cudaMalloc(&d_buf_a_, max_buf_words_ * sizeof(uint64_t)), "malloc d_buf_a C(i)");
    }

    ck_cuda(cudaMalloc(&d_flag_, sizeof(uint32_t)), "malloc d_flag");
    ck_cuda(cudaHostAlloc(&h_flag_, sizeof(uint32_t), cudaHostAllocDefault), "hostAlloc h_flag");

    ck_cuda(cudaStreamCreateWithFlags(&stream_compute_, cudaStreamNonBlocking), "stream_compute");
    ck_cuda(cudaStreamCreateWithFlags(&stream_dma_, cudaStreamNonBlocking), "stream_dma");
    ck_cuda(cudaEventCreateWithFlags(&ev_dma_to_compute_, cudaEventDisableTiming), "ev_d2c");
    ck_cuda(cudaEventCreateWithFlags(&ev_compute_to_dma_, cudaEventDisableTiming), "ev_c2d");
    for (size_t s = 0ULL; s < kRingSlots; ++s) {
        ck_cuda(cudaEventCreateWithFlags(&ring_events_[s], cudaEventDisableTiming), "ring_ev");
    }

    // Allocate pinned 256 MiB ring (4 x 64 MiB), scaled down proportionally only for tiny inputs.
    const uint64_t total_out_words = 2ULL * max_a_limbs;
    const size_t aligned_slot =
        std::max<size_t>(65536ULL, ((total_out_words + 65535ULL) / 65536ULL) * 65536ULL);
    slot_words_ = std::min<size_t>(kMaxSlotWords, aligned_slot);
    ring_slots_ = kRingSlots;
    ck_cuda(cudaHostAlloc(&ring_host_, ring_slots_ * slot_words_ * sizeof(uint64_t),
                          cudaHostAllocDefault),
            "cudaHostAlloc ring 256MiB");

    initialized_ = true;
}

void Pipeline3Stage::h2d_staged(const uint64_t* host_src, uint64_t words, uint64_t* d_dst,
                                cudaStream_t stream) {
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((words + chunk_cap - 1ULL) / chunk_cap);
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "h2d ring sync");
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
        uint64_t* slot_ptr = ring_host_ + slot * chunk_cap;
        parallel_copy_u64(slot_ptr, host_src + word_off, n_words, num_threads_);
        ck_cuda(cudaMemcpyAsync(d_dst + word_off, slot_ptr, n_words * sizeof(uint64_t),
                                cudaMemcpyHostToDevice, stream),
                "h2d staged copy");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream), "h2d ring record");
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        ck_cuda(cudaEventSynchronize(ring_events_[c % ring_slots_]), "h2d tail sync");
    }
}

void Pipeline3Stage::d2h_to_buffer_staged(const uint64_t* d_src, uint64_t words, uint64_t* host_dst,
                                          cudaStream_t stream) {
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((words + chunk_cap - 1ULL) / chunk_cap);
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "d2h ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - prev_off));
            parallel_copy_u64(host_dst + prev_off, ring_host_ + slot * chunk_cap, prev_n,
                              num_threads_);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_src + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream),
                "d2h staged copy");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream), "d2h ring record");
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "d2h tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
        parallel_copy_u64(host_dst + word_off, ring_host_ + slot * chunk_cap, n_words, num_threads_);
    }
}

size_t Pipeline3Stage::square_bigint(const uint64_t* a, uint64_t l_limbs,
                                     fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                     const std::function<void()>& on_input_consumed,
                                     bool inject_tail_fault) {
    if (!initialized_) {
        throw PipelineAbortError(4, "Pipeline3Stage not initialized");
    }
    if (l_limbs == 0ULL) {
        out_buf.reset();
        return 0ULL;
    }
    if (tier_ == fib::cuda3p::VRAMTier::Ciii) {
        try {
            return bailey_->square_bigint(a, l_limbs, out_buf, num_threads_, on_input_consumed,
                                          inject_tail_fault);
        } catch (const fib::cuda3p::BaileyAbortError& ex) {
            throw PipelineAbortError(ex.exit_code(), ex.what());
        }
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(2ULL * l_limbs);
    if (tier_ == fib::cuda3p::VRAMTier::CiiB && l_limbs >= 8192ULL && n_direct > max_buf_words_) {
        return square_karatsuba_ciib(a, l_limbs, out_buf, on_input_consumed, inject_tail_fault);
    }
    return square_direct(a, l_limbs, out_buf, on_input_consumed, inject_tail_fault);
}

size_t Pipeline3Stage::square_direct(const uint64_t* a, uint64_t l_limbs,
                                     fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                     const std::function<void()>& on_input_consumed,
                                     bool inject_tail_fault) {
    const uint64_t out_words = 2ULL * l_limbs;
    const uint64_t n = fib::cuda3p::next_5smooth(out_words);
    ctx_.configure(n, stream_compute_);

    fib::common::Aligned4KBuffer<uint64_t> r1(out_words, false);
    fib::common::Aligned4KBuffer<uint64_t> r2(out_words, false);

    // Prime 0 and Prime 1
    for (int j = 0; j < 2; ++j) {
        h2d_staged(a, l_limbs, d_buf_a_, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d");

        launch_reduce_and_zero_inplace(j, d_buf_a_, l_limbs, n, stream_compute_);
        ctx_.square_in_place(j, d_buf_a_, stream_compute_);
        if (inject_tail_fault && j == 0) {
            k_inject_tail_fault_bit<<<1, 1, 0, stream_compute_>>>(d_buf_a_, n - 13ULL);
        }
        if (!check_sentinel_sync(ctx_, d_buf_a_, out_words, n, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(
                3, "verification failed: k_check_tail_zero detected non-zero coefficient (direct)");
        }
        uint64_t* dst = (j == 0) ? r1.data() : r2.data();
        d2h_to_buffer_staged(d_buf_a_, out_words, dst, stream_dma_);
    }

    // Prime 2 (p3): H2D -> optionally release host input (-4.04 GiB!) -> compute -> D2H ring -> 24T Garner in-place over r1
    h2d_staged(a, l_limbs, d_buf_a_, stream_dma_);
    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d p3");
    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d p3");
    if (on_input_consumed) {
        on_input_consumed();
    }

    launch_reduce_and_zero_inplace(2, d_buf_a_, l_limbs, n, stream_compute_);
    ctx_.square_in_place(2, d_buf_a_, stream_compute_);
    if (!check_sentinel_sync(ctx_, d_buf_a_, out_words, n, d_flag_, h_flag_, stream_compute_)) {
        throw PipelineAbortError(
            3, "verification failed: k_check_tail_zero detected non-zero coefficient (p3 direct)");
    }

    ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 done");
    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 done");

    std::vector<fib::common::ChunkCarrySpan> spans;
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((out_words + chunk_cap - 1ULL) / chunk_cap);
    spans.reserve(num_chunks * ((chunk_cap + 65535ULL) / 65536ULL) + 8ULL);

    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - prev_off));
            fib::common::garner_64to64_pass1_span(
                r1.data(), r2.data(), ring_host_ + slot * chunk_cap, prev_off, prev_n, 65536ULL,
                spans, num_threads_);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_buf_a_ + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_dma_),
                "p3 d2h ring");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "p3 ring record");
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        fib::common::garner_64to64_pass1_span(r1.data(), r2.data(), ring_host_ + slot * chunk_cap,
                                              word_off, n_words, 65536ULL, spans, num_threads_);
    }

    r2.reset();
    fib::common::ripple_spans_carries_64(r1.data(), static_cast<size_t>(out_words), spans);

    const size_t trimmed = fib::common::trim_limbs(r1.data(), static_cast<size_t>(out_words));
    out_buf = std::move(r1);
    return trimmed;
}

size_t Pipeline3Stage::square_karatsuba_ciib(const uint64_t* a, uint64_t l_limbs,
                                             fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                             const std::function<void()>& on_input_consumed,
                                             bool inject_tail_fault) {
    const uint64_t h = (l_limbs + 1ULL) / 2ULL;
    const uint64_t l0 = h;
    const uint64_t l1 = l_limbs - h;
    const uint64_t out_words = 2ULL * l_limbs;
    const uint64_t n_k = fib::cuda3p::next_5smooth(2ULL * h);
    ctx_.configure(n_k, stream_compute_);

    fib::common::Aligned4KBuffer<uint64_t> r1(out_words, false);
    fib::common::Aligned4KBuffer<uint64_t> r2(out_words, false);

    // Stream D2H from d_src and apply callback on each CPU chunk [base_off, base_off + len).
    auto stream_d2h_consume = [&](const uint64_t* d_src, uint64_t words, cudaStream_t stream,
                                  const auto& consume_fn) {
        const size_t chunk_cap = slot_words_;
        const size_t num_chunks = static_cast<size_t>((words + chunk_cap - 1ULL) / chunk_cap);
        for (size_t c = 0ULL; c < num_chunks; ++c) {
            const size_t slot = c % ring_slots_;
            if (c >= ring_slots_) {
                const size_t done_c = c - ring_slots_;
                ck_cuda(cudaEventSynchronize(ring_events_[slot]), "kara ring sync");
                const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
                const size_t prev_n =
                    static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - prev_off));
                consume_fn(ring_host_ + slot * chunk_cap, prev_off, prev_n);
            }
            const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
            const size_t n_words =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
            ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_src + word_off,
                                    n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream),
                    "kara d2h");
            ck_cuda(cudaEventRecord(ring_events_[slot], stream), "kara d2h ev");
        }
        const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
        for (size_t c = tail_begin; c < num_chunks; ++c) {
            const size_t slot = c % ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "kara tail sync");
            const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
            const size_t n_words =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
            consume_fn(ring_host_ + slot * chunk_cap, word_off, n_words);
        }
    };

    // Primes 0 and 1: accumulate directly into r1 / r2 (zero extra M buffer needed!)
    for (int j = 0; j < 2; ++j) {
        const uint64_t p_mod = prime_by_idx(j);
        uint64_t* dst = (j == 0) ? r1.data() : r2.data();

        // 1. a_1 -> d_half_ -> fwd(d_buf_b_)
        h2d_staged(a + h, l1, d_half_, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev a1");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait a1");
        ctx_.reduce_and_zero(j, d_half_, l1, d_buf_b_, stream_compute_);
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev a1 free half");
        ctx_.forward(j, d_buf_b_, false, stream_compute_);

        // 2. a_0 -> d_half_ -> fwd(d_buf_a_) overlapping forward(d_buf_b_)
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait half free");
        h2d_staged(a, l0, d_half_, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev a0");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait a0");
        ctx_.reduce_and_zero(j, d_half_, l0, d_buf_a_, stream_compute_);
        ctx_.forward(j, d_buf_a_, false, stream_compute_);

        // 3. M = a_0 * a_1 in d_buf_a_ while queuing P_1 = a_1^2 on d_buf_b_
        ctx_.mul_pointwise(j, d_buf_a_, d_buf_b_, stream_compute_);
        ctx_.inverse(j, d_buf_a_, false, stream_compute_);
        if (inject_tail_fault && j == 0) {
            k_inject_tail_fault_bit<<<1, 1, 0, stream_compute_>>>(d_buf_a_, n_k - 13ULL);
        }
        if (!check_sentinel_sync(ctx_, d_buf_a_, l_limbs, n_k, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on M");
        }
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev M ready");

        // Compute P_1 = a_1^2 on d_buf_b_ (already in NTT frequency domain) while DMA streams M
        ctx_.mul_pointwise(j, d_buf_b_, d_buf_b_, stream_compute_);
        ctx_.inverse(j, d_buf_b_, false, stream_compute_);
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait M ready");

        // Initialize dst[0..h) and dst[h+l_limbs..out_words) to 0 while storing 2*M at dst[h..h+l_limbs)
        parallel_zero_u64(dst, static_cast<size_t>(h), num_threads_);
        parallel_zero_u64(dst + h + l_limbs, static_cast<size_t>(out_words - (h + l_limbs)),
                          num_threads_);
        stream_d2h_consume(
            d_buf_a_, l_limbs, stream_dma_, [&](const uint64_t* slot, uint64_t rel_off, size_t n_w) {
                fib::common::parallel_steal(n_w, 32768ULL, num_threads_, [&](size_t s_lo, size_t s_hi) {
                    for (size_t i = s_lo; i < s_hi; ++i) {
                        const uint64_t v = slot[i];
                        dst[h + rel_off + i] = add_mod_prime(v, v, p_mod);
                    }
                });
            });
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev M consumed");

        // Wait P_1 sentinel & compute P_0 on d_buf_a_ (reusing a_0 still resident in d_half_!)
        if (!check_sentinel_sync(ctx_, d_buf_b_, 2ULL * l1, n_k, d_flag_, h_flag_,
                                 stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on P1");
        }
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev P1 ready");

        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait d_buf_a free");
        ctx_.reduce_and_zero(j, d_half_, l0, d_buf_a_, stream_compute_);
        ctx_.square_in_place(j, d_buf_a_, stream_compute_);

        // Stream P_1 from d_buf_b_ and add mod p_mod into dst[2*h..]
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait P1 ready");
        stream_d2h_consume(
            d_buf_b_, 2ULL * l1, stream_dma_,
            [&](const uint64_t* slot, uint64_t rel_off, size_t n_w) {
                fib::common::parallel_steal(n_w, 32768ULL, num_threads_, [&](size_t s_lo, size_t s_hi) {
                    for (size_t i = s_lo; i < s_hi; ++i) {
                        const uint64_t g = 2ULL * h + rel_off + i;
                        dst[g] = add_mod_prime(dst[g], slot[i], p_mod);
                    }
                });
            });

        // Wait P_0 sentinel & add mod p_mod into dst[0..2*l0)
        if (!check_sentinel_sync(ctx_, d_buf_a_, 2ULL * l0, n_k, d_flag_, h_flag_,
                                 stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on P0");
        }
        stream_d2h_consume(
            d_buf_a_, 2ULL * l0, stream_dma_,
            [&](const uint64_t* slot, uint64_t rel_off, size_t n_w) {
                fib::common::parallel_steal(n_w, 32768ULL, num_threads_, [&](size_t s_lo, size_t s_hi) {
                    for (size_t i = s_lo; i < s_hi; ++i) {
                        const uint64_t g = rel_off + i;
                        dst[g] = add_mod_prime(dst[g], slot[i], p_mod);
                    }
                });
            });
    }

    // Prime 2 (p3): free a (-4.04 GiB) once resident in VRAM, hold M (l_limbs <= 4.04 GiB) in h_m,
    // stream P_0 [0..2h) and P_1 [2h..2L) through 256 MiB ring directly into 24T in-place Garner!
    h2d_staged(a + h, l1, d_half_, stream_dma_);
    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev p3 a1");
    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait p3 a1");
    ctx_.reduce_and_zero(2, d_half_, l1, d_buf_b_, stream_compute_);
    ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 half free");
    ctx_.forward(2, d_buf_b_, false, stream_compute_);

    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 half free");
    h2d_staged(a, l0, d_half_, stream_dma_);
    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev p3 a0");
    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait p3 a0");
    if (on_input_consumed) {
        on_input_consumed();
    }

    ctx_.reduce_and_zero(2, d_half_, l0, d_buf_a_, stream_compute_);
    ctx_.forward(2, d_buf_a_, false, stream_compute_);

    ctx_.mul_pointwise(2, d_buf_a_, d_buf_b_, stream_compute_);
    ctx_.inverse(2, d_buf_a_, false, stream_compute_);
    if (!check_sentinel_sync(ctx_, d_buf_a_, l_limbs, n_k, d_flag_, h_flag_, stream_compute_)) {
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on p3 M");
    }
    ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 M ready");

    ctx_.mul_pointwise(2, d_buf_b_, d_buf_b_, stream_compute_);
    ctx_.inverse(2, d_buf_b_, false, stream_compute_);
    if (!check_sentinel_sync(ctx_, d_buf_b_, 2ULL * l1, n_k, d_flag_, h_flag_, stream_compute_)) {
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on p3 P1");
    }

    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 M ready");
    fib::common::Aligned4KBuffer<uint64_t> h_m(l_limbs, false);
    d2h_to_buffer_staged(d_buf_a_, l_limbs, h_m.data(), stream_dma_);

    // Now d_buf_a_ is free; compute P_0 on d_buf_a_
    ctx_.reduce_and_zero(2, d_half_, l0, d_buf_a_, stream_compute_);
    ctx_.square_in_place(2, d_buf_a_, stream_compute_);
    if (!check_sentinel_sync(ctx_, d_buf_a_, 2ULL * l0, n_k, d_flag_, h_flag_, stream_compute_)) {
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty on p3 P0");
    }
    ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 P0 ready");
    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 P0 ready");

    std::vector<fib::common::ChunkCarrySpan> spans;
    spans.reserve(static_cast<size_t>((out_words / 65536ULL) + 16ULL));
    constexpr uint64_t kP3 = fib::common::P3;

    // 1) Stream P_0 covering [0 .. 2*h) + combine 2*M[i-h] -> 24T in-place Garner
    stream_d2h_consume(
        d_buf_a_, 2ULL * l0, stream_dma_,
        [&](uint64_t* slot, uint64_t rel_off, size_t n_w) {
            fib::common::parallel_steal(n_w, 32768ULL, num_threads_, [&](size_t s_lo, size_t s_hi) {
                for (size_t i = s_lo; i < s_hi; ++i) {
                    const uint64_t g = rel_off + i;
                    if (g >= h) {
                        slot[i] = add_mul2_mod_prime(slot[i], h_m[g - h], kP3);
                    }
                }
            });
            fib::common::garner_64to64_pass1_span(r1.data(), r2.data(), slot, rel_off, n_w,
                                                  65536ULL, spans, num_threads_);
        });

    // 2) Stream P_1 covering [2*h .. 2*L) + combine 2*M[i-h] -> 24T in-place Garner
    stream_d2h_consume(
        d_buf_b_, 2ULL * l1, stream_dma_,
        [&](uint64_t* slot, uint64_t rel_off, size_t n_w) {
            fib::common::parallel_steal(n_w, 32768ULL, num_threads_, [&](size_t s_lo, size_t s_hi) {
                for (size_t i = s_lo; i < s_hi; ++i) {
                    const uint64_t g = 2ULL * h + rel_off + i;
                    const uint64_t m_idx = g - h;
                    if (m_idx < l_limbs) {
                        slot[i] = add_mul2_mod_prime(slot[i], h_m[m_idx], kP3);
                    }
                }
            });
            fib::common::garner_64to64_pass1_span(r1.data(), r2.data(), slot, 2ULL * h + rel_off,
                                                  n_w, 65536ULL, spans, num_threads_);
        });

    h_m.reset();
    r2.reset();
    fib::common::ripple_spans_carries_64(r1.data(), static_cast<size_t>(out_words), spans);

    const size_t trimmed = fib::common::trim_limbs(r1.data(), static_cast<size_t>(out_words));
    out_buf = std::move(r1);
    return trimmed;
}

uint64_t Pipeline3Stage::max_two_buffer_words() const noexcept {
    if (d_buf_b_ != nullptr) {
        return max_buf_words_;
    }
    if (d_buf_a_ != nullptr) {
        return max_buf_words_ / 2ULL;
    }
    return 0ULL;
}

bool Pipeline3Stage::acquire_two_buffers(uint64_t nfft, uint64_t*& out_b0,
                                         uint64_t*& out_b1) const noexcept {
    if (d_buf_b_ != nullptr && nfft <= max_buf_words_) {
        out_b0 = d_buf_a_;
        out_b1 = d_buf_b_;
        return true;
    }
    if (d_buf_a_ != nullptr && nfft <= (max_buf_words_ / 2ULL)) {
        out_b0 = d_buf_a_;
        out_b1 = d_buf_a_ + (max_buf_words_ / 2ULL);
        return true;
    }
    return false;
}

void Pipeline3Stage::enable_dag_cache_buffers() {
    if (!initialized_ || d_buf_b_ != nullptr || max_buf_words_ == 0ULL) {
        return;
    }
    size_t free_b = 0ULL;
    size_t total_b = 0ULL;
    ck_cuda(cudaMemGetInfo(&free_b, &total_b), "cudaMemGetInfo enable_dag_cache_buffers");
    const uint64_t need = max_buf_words_ * sizeof(uint64_t);
    if (free_b >= need + 384ULL * fib::cuda3p::kMiB) {
        ck_cuda(cudaMalloc(&d_buf_b_, need), "malloc d_buf_b DAG cache");
    }
}

void Pipeline3Stage::d2h_p3_garner_ripple(const uint64_t* d_p3, uint64_t out_words,
                                          fib::common::Aligned4KBuffer<uint64_t>& r1,
                                          fib::common::Aligned4KBuffer<uint64_t>& r2) {
    std::vector<fib::common::ChunkCarrySpan> spans;
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((out_words + chunk_cap - 1ULL) / chunk_cap);
    spans.reserve(num_chunks * ((chunk_cap + 65535ULL) / 65536ULL) + 8ULL);

    ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 d2h start");
    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 d2h");

    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - prev_off));
            fib::common::garner_64to64_pass1_span(
                r1.data(), r2.data(), ring_host_ + slot * chunk_cap, prev_off, prev_n, 65536ULL,
                spans, num_threads_);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_p3 + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_dma_),
                "p3 d2h ring");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "p3 ring record");
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        fib::common::garner_64to64_pass1_span(r1.data(), r2.data(), ring_host_ + slot * chunk_cap,
                                              word_off, n_words, 65536ULL, spans, num_threads_);
    }

    r2.reset();
    fib::common::ripple_spans_carries_64(r1.data(), static_cast<size_t>(out_words), spans);
}

size_t Pipeline3Stage::mul_direct(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                                  fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                  const std::function<void()>& on_input_consumed,
                                  bool inject_tail_fault) {
    const uint64_t out_words = na + nb;
    const uint64_t n = fib::cuda3p::next_5smooth(out_words);
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    if (!acquire_two_buffers(n, b0, b1)) {
        throw PipelineAbortError(4, "mul_direct requires two GPU NTT buffers for nfft");
    }
    ctx_.configure(n, stream_compute_);

    fib::common::Aligned4KBuffer<uint64_t> r1(out_words, false);
    fib::common::Aligned4KBuffer<uint64_t> r2(out_words, false);

    for (int j = 0; j < 2; ++j) {
        h2d_staged(b, nb, b1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d mul b");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d mul b");
        launch_reduce_and_zero_inplace(j, b1, nb, n, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);

        h2d_staged(a, na, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d mul a");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d mul a");
        launch_reduce_and_zero_inplace(j, b0, na, n, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);

        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (inject_tail_fault && j == 0) {
            k_inject_tail_fault_bit<<<1, 1, 0, stream_compute_>>>(b0, n - 13ULL);
        }
        if (!check_sentinel_sync(ctx_, b0, out_words, n, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (mul direct)");
        }
        uint64_t* dst = (j == 0) ? r1.data() : r2.data();
        d2h_to_buffer_staged(b0, out_words, dst, stream_dma_);
    }

    h2d_staged(b, nb, b1, stream_dma_);
    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d mul p3 b");
    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d mul p3 b");
    launch_reduce_and_zero_inplace(2, b1, nb, n, stream_compute_);
    ctx_.forward(2, b1, false, stream_compute_);

    h2d_staged(a, na, b0, stream_dma_);
    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d mul p3 a");
    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait h2d mul p3 a");
    if (on_input_consumed) {
        on_input_consumed();
    }
    launch_reduce_and_zero_inplace(2, b0, na, n, stream_compute_);
    ctx_.forward(2, b0, false, stream_compute_);
    ctx_.mul_pointwise(2, b0, b1, stream_compute_);
    ctx_.inverse(2, b0, false, stream_compute_);
    if (!check_sentinel_sync(ctx_, b0, out_words, n, d_flag_, h_flag_, stream_compute_)) {
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (mul p3 direct)");
    }

    d2h_p3_garner_ripple(b0, out_words, r1, r2);
    const size_t trimmed = fib::common::trim_limbs(r1.data(), static_cast<size_t>(out_words));
    out_buf = std::move(r1);
    return trimmed;
}

void Pipeline3Stage::mul_direct_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                       uint64_t nb, std::vector<uint64_t>& out) {
    mul_bigint_to_vec(a, na, b, nb, out);
}

void Pipeline3Stage::mul_karatsuba_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                          uint64_t nb, std::vector<uint64_t>& out) {
    const uint64_t two_cap = max_two_buffer_words();
    if (two_cap <= 16ULL) {
        throw PipelineAbortError(4, "Pipeline3Stage two-buffer capacity too small for Karatsuba");
    }
    const uint64_t h = std::min<uint64_t>((std::max(na, nb) + 1ULL) / 2ULL, two_cap / 2ULL - 4ULL);
    const uint64_t a0_n = fib::common::trim_limbs(a, static_cast<size_t>(std::min(na, h)));
    const uint64_t a1_n =
        (na > h) ? fib::common::trim_limbs(a + h, static_cast<size_t>(na - h)) : 0ULL;
    const uint64_t b0_n = fib::common::trim_limbs(b, static_cast<size_t>(std::min(nb, h)));
    const uint64_t b1_n =
        (nb > h) ? fib::common::trim_limbs(b + h, static_cast<size_t>(nb - h)) : 0ULL;

    if (a1_n == 0ULL && b1_n == 0ULL) {
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = mul_direct(a, a0_n, b, b0_n, buf, nullptr, false);
        out.assign(buf.data(), buf.data() + len);
        return;
    }

    if (a1_n == 0ULL || b1_n == 0ULL) {
        std::vector<uint64_t> p1;
        if (b1_n == 0ULL) {
            mul_bigint_to_vec(a, a0_n, b, b0_n, out);
            mul_bigint_to_vec(a + h, a1_n, b, b0_n, p1);
        } else {
            mul_bigint_to_vec(a, a0_n, b, b0_n, out);
            mul_bigint_to_vec(a, a0_n, b + h, b1_n, p1);
        }
        parallel_add_shifted_inplace(out, static_cast<size_t>(h), p1.data(), p1.size(),
                                     num_threads_);
        fib::common::trim_vec(out);
        return;
    }

    fib::common::Aligned4KBuffer<uint64_t> sum_a, sum_b, m_buf;
    const size_t n_suma = parallel_add_limbs_buf(a, a0_n, a + h, a1_n, sum_a, num_threads_);
    const size_t n_sumb = parallel_add_limbs_buf(b, b0_n, b + h, b1_n, sum_b, num_threads_);
    size_t m_len = mul_bigint(sum_a.data(), n_suma, sum_b.data(), n_sumb, m_buf, nullptr, false);
    sum_a.reset();
    sum_b.reset();

    fib::common::Aligned4KBuffer<uint64_t> z0_buf;
    const size_t z0_len = mul_bigint(a, a0_n, b, b0_n, z0_buf, nullptr, false);
    parallel_sub_inplace(m_buf.data(), m_len, z0_buf.data(), z0_len, num_threads_);
    m_len = fib::common::trim_limbs(m_buf.data(), m_len);
    out.assign(z0_buf.data(), z0_buf.data() + z0_len);
    z0_buf.reset();

    fib::common::Aligned4KBuffer<uint64_t> z2_buf;
    const size_t z2_len = mul_bigint(a + h, a1_n, b + h, b1_n, z2_buf, nullptr, false);
    parallel_sub_inplace(m_buf.data(), m_len, z2_buf.data(), z2_len, num_threads_);
    m_len = fib::common::trim_limbs(m_buf.data(), m_len);

    const size_t out_cap = std::max<size_t>(
        {out.size(), static_cast<size_t>(2ULL * h + z2_len), static_cast<size_t>(h + m_len)}) +
        2ULL;
    out.resize(out_cap, 0ULL);
    if (z2_len > 0ULL) {
        if (z0_len <= static_cast<size_t>(2ULL * h)) {
            parallel_copy_u64(out.data() + 2ULL * h, z2_buf.data(), z2_len, num_threads_);
        } else {
            parallel_add_shifted_inplace(out, static_cast<size_t>(2ULL * h), z2_buf.data(), z2_len,
                                         num_threads_);
        }
    }
    z2_buf.reset();

    parallel_add_shifted_inplace(out, static_cast<size_t>(h), m_buf.data(), m_len, num_threads_);
    m_buf.reset();
    fib::common::trim_vec(out);
}

size_t Pipeline3Stage::mul_karatsuba_ciib(const uint64_t* a, uint64_t na, const uint64_t* b,
                                          uint64_t nb,
                                          fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                          const std::function<void()>& on_input_consumed,
                                          bool inject_tail_fault) {
    (void)inject_tail_fault;
    std::vector<uint64_t> vec;
    mul_karatsuba_to_vec(a, na, b, nb, vec);
    if (on_input_consumed) {
        on_input_consumed();
    }
    out_buf.allocate(vec.size(), false);
    if (!vec.empty()) {
        parallel_copy_u64(out_buf.data(), vec.data(), vec.size(), num_threads_);
    }
    return vec.size();
}

size_t Pipeline3Stage::mul_bigint(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                                  fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                  const std::function<void()>& on_input_consumed,
                                  bool inject_tail_fault) {
    if (!initialized_) {
        throw PipelineAbortError(4, "Pipeline3Stage::mul_bigint called before init");
    }
    na = fib::common::trim_limbs(a, static_cast<size_t>(na));
    nb = fib::common::trim_limbs(b, static_cast<size_t>(nb));
    if (na == 0ULL || nb == 0ULL) {
        out_buf.reset();
        if (on_input_consumed) {
            on_input_consumed();
        }
        return 0ULL;
    }
    if (na == nb && std::memcmp(a, b, static_cast<size_t>(na) * sizeof(uint64_t)) == 0) {
        return square_bigint(a, na, out_buf, on_input_consumed, inject_tail_fault);
    }
    if (tier_ == fib::cuda3p::VRAMTier::Ciii) {
        try {
            return bailey_->mul_bigint(a, na, b, nb, out_buf, num_threads_, on_input_consumed,
                                       inject_tail_fault);
        } catch (const fib::cuda3p::BaileyAbortError& ex) {
            throw PipelineAbortError(ex.exit_code(), ex.what());
        }
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(na + nb);
    enable_dag_cache_buffers();
    const uint64_t two_cap = max_two_buffer_words();
    if (n_direct <= two_cap) {
        return mul_direct(a, na, b, nb, out_buf, on_input_consumed, inject_tail_fault);
    }
    if (two_cap >= 32ULL) {
        return mul_karatsuba_ciib(a, na, b, nb, out_buf, on_input_consumed, inject_tail_fault);
    }

    // Single-buffer narrow fallback via ((a + b)^2 - |a - b|^2) >> 2 without redundant copies.
    const int cmp = fib::common::cmp_limbs(a, na, b, nb);
    const uint64_t* hi_p = (cmp >= 0) ? a : b;
    const size_t n_hi = static_cast<size_t>((cmp >= 0) ? na : nb);
    const uint64_t* lo_p = (cmp >= 0) ? b : a;
    const size_t n_lo = static_cast<size_t>((cmp >= 0) ? nb : na);

    fib::common::Aligned4KBuffer<uint64_t> diff_buf(n_hi, false);
    if (n_hi > 0ULL) {
        parallel_copy_u64(diff_buf.data(), hi_p, n_hi, num_threads_);
        parallel_sub_inplace(diff_buf.data(), n_hi, lo_p, n_lo, num_threads_);
    }
    const size_t n_diff = fib::common::trim_limbs(diff_buf.data(), n_hi);
    fib::common::Aligned4KBuffer<uint64_t> sq_diff;
    const size_t n_sq_diff = square_bigint(diff_buf.data(), n_diff, sq_diff, nullptr, false);
    diff_buf.reset();

    fib::common::Aligned4KBuffer<uint64_t> sum_buf;
    const size_t n_sum = parallel_add_limbs_buf(a, na, b, nb, sum_buf, num_threads_);
    if (on_input_consumed) {
        on_input_consumed();
    }
    fib::common::Aligned4KBuffer<uint64_t> sq_sum;
    const size_t n_sq_sum = square_bigint(sum_buf.data(), n_sum, sq_sum, nullptr, false);
    sum_buf.reset();

    parallel_sub_inplace(sq_sum.data(), n_sq_sum, sq_diff.data(), n_sq_diff, num_threads_);
    sq_diff.reset();
    size_t len = fib::common::trim_limbs(sq_sum.data(), n_sq_sum);
    len = fib::common::shr1_inplace(sq_sum.data(), len);
    len = fib::common::shr1_inplace(sq_sum.data(), len);
    out_buf = std::move(sq_sum);
    return fib::common::trim_limbs(out_buf.data(), len);
}

void Pipeline3Stage::mul_bigint_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                       uint64_t nb, std::vector<uint64_t>& out) {
    if (!initialized_) {
        throw PipelineAbortError(4, "Pipeline3Stage::mul_bigint_to_vec called before init");
    }
    na = fib::common::trim_limbs(a, static_cast<size_t>(na));
    nb = fib::common::trim_limbs(b, static_cast<size_t>(nb));
    if (na == 0ULL || nb == 0ULL) {
        out.clear();
        return;
    }
    if (na == nb && std::memcmp(a, b, static_cast<size_t>(na) * sizeof(uint64_t)) == 0) {
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = square_bigint(a, na, buf, nullptr, false);
        out.assign(buf.data(), buf.data() + len);
        return;
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(na + nb);
    enable_dag_cache_buffers();
    const uint64_t two_cap = max_two_buffer_words();
    if (n_direct <= two_cap) {
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = mul_direct(a, na, b, nb, buf, nullptr, false);
        out.assign(buf.data(), buf.data() + len);
        return;
    }
    if (two_cap >= 32ULL) {
        mul_karatsuba_to_vec(a, na, b, nb, out);
        return;
    }
    fib::common::Aligned4KBuffer<uint64_t> buf;
    const size_t len = mul_bigint(a, na, b, nb, buf, nullptr, false);
    out.assign(buf.data(), buf.data() + len);
}

void Pipeline3Stage::sqr_and_mul_cached(const uint64_t* a, uint64_t na, const uint64_t* b,
                                          uint64_t nb, std::vector<uint64_t>& out_aa,
                                          std::vector<uint64_t>& out_ab,
                                          fib::common::LocalFFTCacheStats* stats) {
    na = fib::common::trim_limbs(a, static_cast<size_t>(na));
    nb = fib::common::trim_limbs(b, static_cast<size_t>(nb));
    if (na == 0ULL) {
        out_aa.clear();
        out_ab.clear();
        return;
    }
    const uint64_t w_aa = 2ULL * na;
    const uint64_t w_ab = na + nb;
    const uint64_t nfft = fib::cuda3p::next_5smooth(std::max(w_aa, w_ab));
    enable_dag_cache_buffers();
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    if (!acquire_two_buffers(nfft, b0, b1) || nb == 0ULL) {
        fib::common::Aligned4KBuffer<uint64_t> buf_sq;
        const size_t laa = square_bigint(a, na, buf_sq, nullptr, false);
        out_aa.assign(buf_sq.data(), buf_sq.data() + laa);
        buf_sq.reset();
        mul_bigint_to_vec(a, na, b, nb, out_ab);
        return;
    }

    ctx_.configure(nfft, stream_compute_);
    fib::common::Aligned4KBuffer<uint64_t> r1_aa(w_aa, false), r2_aa(w_aa, false);
    fib::common::Aligned4KBuffer<uint64_t> r1_ab(w_ab, false), r2_ab(w_ab, false);

    auto run_prime = [&](int j, bool save_p01) {
        h2d_staged(a, na, b1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sqrmul a");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait sqrmul a");
        launch_reduce_and_zero_inplace(j, b1, na, nfft, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }

        // 1) a^2 keeping b1 (fwd(a)) intact
        ck_cuda(cudaMemcpyAsync(b0, b1, nfft * sizeof(uint64_t), cudaMemcpyDeviceToDevice,
                                stream_compute_),
                "d2d fwd(a)");
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        if (!check_sentinel_sync(ctx_, b0, w_aa, nfft, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (sqr_and_mul sqr)");
        }
        if (save_p01) {
            d2h_to_buffer_staged(b0, w_aa, (j == 0) ? r1_aa.data() : r2_aa.data(), stream_dma_);
        } else {
            d2h_p3_garner_ripple(b0, w_aa, r1_aa, r2_aa);
        }

        // 2) a * b reusing b1 = fwd(a) directly (0 second forward transform!)
        if (stats != nullptr) {
            ++stats->cache_hits;
        }
        h2d_staged(b, nb, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sqrmul b");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait sqrmul b");
        launch_reduce_and_zero_inplace(j, b0, nb, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        if (!check_sentinel_sync(ctx_, b0, w_ab, nfft, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (sqr_and_mul mul)");
        }
        if (save_p01) {
            d2h_to_buffer_staged(b0, w_ab, (j == 0) ? r1_ab.data() : r2_ab.data(), stream_dma_);
        } else {
            d2h_p3_garner_ripple(b0, w_ab, r1_ab, r2_ab);
        }
    };

    run_prime(0, true);
    run_prime(1, true);
    run_prime(2, false);

    const size_t laa = fib::common::trim_limbs(r1_aa.data(), static_cast<size_t>(w_aa));
    out_aa.assign(r1_aa.data(), r1_aa.data() + laa);
    r1_aa.reset();
    const size_t lab = fib::common::trim_limbs(r1_ab.data(), static_cast<size_t>(w_ab));
    out_ab.assign(r1_ab.data(), r1_ab.data() + lab);
}

void Pipeline3Stage::mul_pair_const_shift_cached(const uint64_t* a1, uint64_t na1,
                                                 const uint64_t* a2, uint64_t na2,
                                                 const uint64_t* base_b, uint64_t nbase,
                                                 uint64_t shift_c, bool second_gets_shift,
                                                 std::vector<uint64_t>& out1,
                                                 std::vector<uint64_t>& out2,
                                                 fib::common::LocalFFTCacheStats* stats) {
    na1 = fib::common::trim_limbs(a1, static_cast<size_t>(na1));
    na2 = fib::common::trim_limbs(a2, static_cast<size_t>(na2));
    nbase = fib::common::trim_limbs(base_b, static_cast<size_t>(nbase));
    const uint64_t w1 = na1 + nbase + 1ULL;
    const uint64_t w2 = na2 + nbase + 1ULL;
    const uint64_t nfft = fib::cuda3p::next_5smooth(std::max(w1, w2));
    enable_dag_cache_buffers();
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    if (!acquire_two_buffers(nfft, b0, b1) || na1 == 0ULL || na2 == 0ULL || nbase == 0ULL) {
        std::vector<uint64_t> shifted(base_b, base_b + nbase);
        fib::common::add_u64_inplace_vec(shifted, shift_c);
        mul_bigint_to_vec(a1, na1, second_gets_shift ? base_b : shifted.data(),
                          second_gets_shift ? nbase : shifted.size(), out1);
        mul_bigint_to_vec(a2, na2, second_gets_shift ? shifted.data() : base_b,
                          second_gets_shift ? shifted.size() : nbase, out2);
        return;
    }

    ctx_.configure(nfft, stream_compute_);
    fib::common::Aligned4KBuffer<uint64_t> r1_1(w1, false), r2_1(w1, false);
    fib::common::Aligned4KBuffer<uint64_t> r1_2(w2, false), r2_2(w2, false);

    const uint64_t* unsh_a = second_gets_shift ? a1 : a2;
    const uint64_t unsh_na = second_gets_shift ? na1 : na2;
    const uint64_t unsh_w = second_gets_shift ? w1 : w2;
    auto& unsh_r1 = second_gets_shift ? r1_1 : r1_2;
    auto& unsh_r2 = second_gets_shift ? r2_1 : r2_2;

    const uint64_t* sh_a = second_gets_shift ? a2 : a1;
    const uint64_t sh_na = second_gets_shift ? na2 : na1;
    const uint64_t sh_w = second_gets_shift ? w2 : w1;
    auto& sh_r1 = second_gets_shift ? r1_2 : r1_1;
    auto& sh_r2 = second_gets_shift ? r2_2 : r2_1;

    auto run_prime = [&](int j, bool save_p01) {
        h2d_staged(base_b, nbase, b1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev shift b");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait shift b");
        launch_reduce_and_zero_inplace(j, b1, nbase, nfft, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }

        // Unshifted operand
        h2d_staged(unsh_a, unsh_na, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev unsh a");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait unsh a");
        launch_reduce_and_zero_inplace(j, b0, unsh_na, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        if (!check_sentinel_sync(ctx_, b0, unsh_w, nfft, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (shift unsh)");
        }
        if (save_p01) {
            d2h_to_buffer_staged(b0, unsh_w, (j == 0) ? unsh_r1.data() : unsh_r2.data(),
                                 stream_dma_);
        } else {
            d2h_p3_garner_ripple(b0, unsh_w, unsh_r1, unsh_r2);
        }

        // Frequency-domain shift b1 += to_domain(shift_c) (0 second forward transform!)
        launch_add_scalar_domain_inplace(j, b1, nfft, shift_c, stream_compute_);
        if (stats != nullptr) {
            ++stats->cache_hits;
        }
        h2d_staged(sh_a, sh_na, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sh a");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait sh a");
        launch_reduce_and_zero_inplace(j, b0, sh_na, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        if (!check_sentinel_sync(ctx_, b0, sh_w, nfft, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (shift sh)");
        }
        if (save_p01) {
            d2h_to_buffer_staged(b0, sh_w, (j == 0) ? sh_r1.data() : sh_r2.data(), stream_dma_);
        } else {
            d2h_p3_garner_ripple(b0, sh_w, sh_r1, sh_r2);
        }
    };

    run_prime(0, true);
    run_prime(1, true);
    run_prime(2, false);

    const size_t l1 = fib::common::trim_limbs(r1_1.data(), static_cast<size_t>(w1));
    out1.assign(r1_1.data(), r1_1.data() + l1);
    r1_1.reset();
    const size_t l2 = fib::common::trim_limbs(r1_2.data(), static_cast<size_t>(w2));
    out2.assign(r1_2.data(), r1_2.data() + l2);
}

void Pipeline3Stage::quintuple_batch_4muls_cached(
    const uint64_t* f, size_t nf, const uint64_t* l, size_t nl, const uint64_t* p_lo_f,
    size_t np_lo_f, const uint64_t* p_hi_f, size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
    std::vector<uint64_t>& out_f_plo, std::vector<uint64_t>& out_f_phi,
    std::vector<uint64_t>& out_l_plo, std::vector<uint64_t>& out_l_phi,
    fib::common::LocalFFTCacheStats* stats) {
    nf = fib::common::trim_limbs(f, nf);
    nl = fib::common::trim_limbs(l, nl);
    np_lo_f = fib::common::trim_limbs(p_lo_f, np_lo_f);
    np_hi_f = fib::common::trim_limbs(p_hi_f, np_hi_f);
    np_lo_l = fib::common::trim_limbs(p_lo_l, np_lo_l);

    const uint64_t w_flo = nf + np_lo_f;
    const uint64_t w_fhi = nf + np_hi_f;
    const uint64_t w_llo = nl + np_lo_l;
    const uint64_t w_lhi = nl + np_hi_f;
    const uint64_t max_w = std::max({w_flo, w_fhi, w_llo, w_lhi, uint64_t(1)});
    const uint64_t nfft = fib::cuda3p::next_5smooth(max_w);
    enable_dag_cache_buffers();
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    if (!acquire_two_buffers(nfft, b0, b1) || nf == 0ULL || nl == 0ULL || np_lo_f == 0ULL ||
        np_hi_f == 0ULL || np_lo_l == 0ULL) {
        mul_bigint_to_vec(f, nf, p_lo_f, np_lo_f, out_f_plo);
        mul_bigint_to_vec(f, nf, p_hi_f, np_hi_f, out_f_phi);
        mul_bigint_to_vec(l, nl, p_lo_l, np_lo_l, out_l_plo);
        mul_bigint_to_vec(l, nl, p_hi_f, np_hi_f, out_l_phi);
        return;
    }

    ctx_.configure(nfft, stream_compute_);
    fib::common::Aligned4KBuffer<uint64_t> r1_flo(w_flo, false), r2_flo(w_flo, false);
    fib::common::Aligned4KBuffer<uint64_t> r1_fhi(w_fhi, false), r2_fhi(w_fhi, false);
    fib::common::Aligned4KBuffer<uint64_t> r1_llo(w_llo, false), r2_llo(w_llo, false);
    fib::common::Aligned4KBuffer<uint64_t> r1_lhi(w_lhi, false), r2_lhi(w_lhi, false);

    auto finish_out = [&](int j, bool save_p01, uint64_t* d_res, uint64_t words,
                          fib::common::Aligned4KBuffer<uint64_t>& r1,
                          fib::common::Aligned4KBuffer<uint64_t>& r2) {
        if (!check_sentinel_sync(ctx_, d_res, words, nfft, d_flag_, h_flag_, stream_compute_)) {
            throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (quintuple batch)");
        }
        if (save_p01) {
            d2h_to_buffer_staged(d_res, words, (j == 0) ? r1.data() : r2.data(), stream_dma_);
        } else {
            d2h_p3_garner_ripple(d_res, words, r1, r2);
        }
    };

    auto run_prime = [&](int j, bool save_p01) {
        // 1) Load & forward(F) -> b1
        h2d_staged(f, nf, b1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev q f");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait q f");
        launch_reduce_and_zero_inplace(j, b1, nf, nfft, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }

        // 2) F * P_lo_F -> b0 (b1 = fwd(F) preserved)
        h2d_staged(p_lo_f, np_lo_f, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev q plof");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait q plof");
        launch_reduce_and_zero_inplace(j, b0, np_lo_f, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        finish_out(j, save_p01, b0, w_flo, r1_flo, r2_flo);

        // 3) F * P_hi_F -> b1 (fwd(F) hit!), keeping b0 = fwd(P_hi_F)
        h2d_staged(p_hi_f, np_hi_f, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev q phif");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait q phif");
        launch_reduce_and_zero_inplace(j, b0, np_hi_f, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
            ++stats->cache_hits;
        }
        ctx_.mul_pointwise(j, b1, b0, stream_compute_);
        ctx_.inverse(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        finish_out(j, save_p01, b1, w_fhi, r1_fhi, r2_fhi);

        // 4) Load & forward(L) -> b1, compute L * P_hi_F -> b0 (P_hi_F hit!), keep b1 = fwd(L)
        h2d_staged(l, nl, b1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev q l");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait q l");
        launch_reduce_and_zero_inplace(j, b1, nl, nfft, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
            ++stats->cache_hits;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        finish_out(j, save_p01, b0, w_lhi, r1_lhi, r2_lhi);

        // 5) L * P_lo_L -> b0 (fwd(L) hit!)
        if (stats != nullptr) {
            ++stats->cache_hits;
        }
        h2d_staged(p_lo_l, np_lo_l, b0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev q plol");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait q plol");
        launch_reduce_and_zero_inplace(j, b0, np_lo_l, nfft, stream_compute_);
        ctx_.forward(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }
        ctx_.mul_pointwise(j, b0, b1, stream_compute_);
        ctx_.inverse(j, b0, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->inverse_transforms;
        }
        finish_out(j, save_p01, b0, w_llo, r1_llo, r2_llo);
    };

    run_prime(0, true);
    run_prime(1, true);
    run_prime(2, false);

    auto take_vec = [&](fib::common::Aligned4KBuffer<uint64_t>& r1, uint64_t w,
                        std::vector<uint64_t>& dst) {
        const size_t t = fib::common::trim_limbs(r1.data(), static_cast<size_t>(w));
        dst.assign(r1.data(), r1.data() + t);
        r1.reset();
    };
    take_vec(r1_flo, w_flo, out_f_plo);
    take_vec(r1_fhi, w_fhi, out_f_phi);
    take_vec(r1_llo, w_llo, out_l_plo);
    take_vec(r1_lhi, w_lhi, out_l_phi);
}

class CudaDagBackend final : public fib::common::IDagBackend {
public:
    explicit CudaDagBackend(Pipeline3Stage& pipe)
        : pipe_(pipe), tier_name_(fib::cuda3p::vram_tier_name(pipe.tier())) {}

    [[nodiscard]] const char* engine_name() const noexcept override { return "cuda-3p64"; }
    [[nodiscard]] std::string vram_tier_name() const override { return tier_name_; }

    void reset_tail_zero_status() noexcept override {
        cpu_tail_ok_ = true;
        pipe_.reset_tail_zero_ok();
    }
    [[nodiscard]] bool last_tail_zero_ok() const noexcept override {
        if (const char* fault = std::getenv("FIBCPUGPU_TEST_FAULT");
            fault != nullptr && std::strcmp(fault, "tail_zero_flag") == 0) {
            return false;
        }
        return cpu_tail_ok_ && pipe_.last_tail_zero_ok();
    }

    void mul_bigint(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                    std::vector<uint64_t>& out,
                    fib::common::LocalFFTCacheStats* stats = nullptr) override {
        na = fib::common::trim_limbs(a, na);
        nb = fib::common::trim_limbs(b, nb);
        if (na == 0ULL || nb == 0ULL) {
            out.clear();
            return;
        }
        if (std::max(na, nb) < 512ULL) {
            out.assign(na + nb + 4ULL, 0ULL);
            fib::common::BumpArena arena(std::max<size_t>(4096ULL, (na + nb) * 24ULL));
            const size_t w = fib::common::mul_dispatch(a, na, b, nb, out.data(), arena,
                                                       std::max<size_t>(1ULL, pipe_.num_threads()));
            for (size_t i = w; i < out.size(); ++i) {
                if (out[i] != 0ULL) {
                    cpu_tail_ok_ = false;
                    break;
                }
            }
            out.resize(w);
            fib::common::trim_vec(out);
            return;
        }
        pipe_.mul_bigint_to_vec(a, na, b, nb, out);
        if (stats != nullptr) {
            stats->forward_transforms += 6ULL;
            stats->inverse_transforms += 3ULL;
        }
    }

    void sqr_bigint(const uint64_t* a, size_t na, std::vector<uint64_t>& out,
                    fib::common::LocalFFTCacheStats* stats = nullptr) override {
        na = fib::common::trim_limbs(a, na);
        if (na == 0ULL) {
            out.clear();
            return;
        }
        if (na < 512ULL) {
            out.assign(2ULL * na + 4ULL, 0ULL);
            fib::common::BumpArena arena(std::max<size_t>(4096ULL, na * 32ULL));
            const size_t w = fib::common::sqr_dispatch(a, na, out.data(), arena,
                                                       std::max<size_t>(1ULL, pipe_.num_threads()));
            for (size_t i = w; i < out.size(); ++i) {
                if (out[i] != 0ULL) {
                    cpu_tail_ok_ = false;
                    break;
                }
            }
            out.resize(w);
            fib::common::trim_vec(out);
            return;
        }
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = pipe_.square_bigint(a, na, buf, nullptr, false);
        out.assign(buf.data(), buf.data() + len);
        if (stats != nullptr) {
            stats->forward_transforms += 3ULL;
            stats->inverse_transforms += 3ULL;
        }
    }

    void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                            std::vector<uint64_t>& out_aa, std::vector<uint64_t>& out_ab,
                            fib::common::LocalFFTCacheStats* stats = nullptr) override {
        if (std::max(na, nb) < 512ULL) {
            fib::common::IDagBackend::sqr_and_mul_shared(a, na, b, nb, out_aa, out_ab, stats);
            return;
        }
        pipe_.sqr_and_mul_cached(a, na, b, nb, out_aa, out_ab, stats);
    }

    void mul_pair_const_shift(const uint64_t* a1, size_t na1, const uint64_t* a2, size_t na2,
                              const uint64_t* base_b, size_t nbase, uint64_t shift_c,
                              bool second_gets_shift, std::vector<uint64_t>& out1,
                              std::vector<uint64_t>& out2,
                              fib::common::LocalFFTCacheStats* stats = nullptr) override {
        if (std::max({na1, na2, nbase}) < 512ULL) {
            fib::common::IDagBackend::mul_pair_const_shift(
                a1, na1, a2, na2, base_b, nbase, shift_c, second_gets_shift, out1, out2, stats);
            return;
        }
        pipe_.mul_pair_const_shift_cached(a1, na1, a2, na2, base_b, nbase, shift_c, second_gets_shift,
                                          out1, out2, stats);
    }

    void quintuple_batch_4muls(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                               const uint64_t* p_lo_f, size_t np_lo_f,
                               const uint64_t* p_hi_f, size_t np_hi_f,
                               const uint64_t* p_lo_l, size_t np_lo_l,
                               std::vector<uint64_t>& out_f_plo,
                               std::vector<uint64_t>& out_f_phi,
                               std::vector<uint64_t>& out_l_plo,
                               std::vector<uint64_t>& out_l_phi,
                               fib::common::LocalFFTCacheStats* stats = nullptr) override {
        if (std::max({nf, nl, np_lo_f, np_hi_f, np_lo_l}) < 512ULL) {
            fib::common::IDagBackend::quintuple_batch_4muls(f, nf, l, nl, p_lo_f, np_lo_f, p_hi_f,
                                                            np_hi_f, p_lo_l, np_lo_l, out_f_plo,
                                                            out_f_phi, out_l_plo, out_l_phi, stats);
            return;
        }
        pipe_.quintuple_batch_4muls_cached(f, nf, l, nl, p_lo_f, np_lo_f, p_hi_f, np_hi_f, p_lo_l,
                                           np_lo_l, out_f_plo, out_f_phi, out_l_plo, out_l_phi,
                                           stats);
    }

private:
    Pipeline3Stage& pipe_;
    std::string tier_name_;
    bool cpu_tail_ok_ = true;
};

std::unique_ptr<fib::common::IDagBackend> make_cuda_dag_backend(Pipeline3Stage& pipe) {
    return std::make_unique<CudaDagBackend>(pipe);
}

int run_cuda_dag_list_worker(const CudaDagListJob& job, std::istream& in, std::ostream& out,
                             std::ostream& err) {
    try {
        fib::common::DagPlan plan;
        std::string parse_err;
        if (!fib::common::parse_dag_plan_file(job.plan_path, plan, parse_err)) {
            err << "fibcpugpu-cuda: " << parse_err << "\n";
            return 2;
        }
        uint64_t max_n = 0ULL;
        for (const auto& node : plan.nodes) {
            if (node.n > max_n) {
                max_n = node.n;
            }
        }
        const size_t eff_threads =
            (job.threads == 0ULL) ? fib::common::StealPool::default_hw_threads() : job.threads;
        Pipeline3Stage pipe;
        pipe.set_spill_dir(job.spill_dir);
        pipe.init(std::max<uint64_t>(max_n, 1024ULL), eff_threads, err);
        pipe.enable_dag_cache_buffers();
        auto backend = make_cuda_dag_backend(pipe);
        fib::common::DagListRunOptions opts;
        opts.plan_path = job.plan_path;
        opts.out_path = job.out_path;
        opts.ipc_out_path = job.ipc_out_path;
        opts.format = job.format;
        opts.precision = job.precision;
        opts.num_threads = eff_threads;
        return fib::common::run_dag_list_worker(*backend, opts, in, out, err);
    } catch (const PipelineAbortError& abort_err) {
        err << "fibcpugpu-cuda: " << abort_err.what() << "\n";
        return abort_err.exit_code();
    } catch (const std::exception& ex) {
        err << "fibcpugpu-cuda: " << ex.what() << "\n";
        return 4;
    }
}

} // namespace fib::cuda
