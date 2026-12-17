#include "pipeline_cuda_ops.hpp"

#include "carry_2pass.hpp"
#include "dag_executor.hpp"
#include "full_vram_c0.cuh"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "primes_device.cuh"

#include <algorithm>
#include <atomic>
#include <chrono>
#include <cstdlib>
#include <cstring>
#include <thread>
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

size_t parallel_shr2_inplace(uint64_t* a, size_t n, size_t num_threads) {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (num_threads <= 1ULL || n < 65536ULL) {
        for (size_t i = 0ULL; i + 1ULL < n; ++i) {
            a[i] = (a[i] >> 2U) | (a[i + 1ULL] << 62U);
        }
        a[n - 1ULL] >>= 2U;
        return fib::common::trim_limbs(a, n);
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint64_t> next_bits(nblk, 0ULL);
    for (size_t blk = 0ULL; blk + 1ULL < nblk; ++blk) {
        next_bits[blk] = a[(blk + 1ULL) * kBlock] << 62U;
    }
    fib::common::parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            for (size_t i = lo; i + 1ULL < hi; ++i) {
                a[i] = (a[i] >> 2U) | (a[i + 1ULL] << 62U);
            }
            a[hi - 1ULL] = (a[hi - 1ULL] >> 2U) | next_bits[blk];
        }
    });
    return fib::common::trim_limbs(a, n);
}

struct VramOperandArena {
    uint64_t* ptr[2] = {nullptr, nullptr};
    uint64_t cap[2] = {0ULL, 0ULL};
    uint64_t used[2] = {0ULL, 0ULL};

    uint64_t* alloc(uint64_t words) noexcept {
        if (words == 0ULL) {
            return nullptr;
        }
        const uint64_t aligned = (words + 31ULL) & ~31ULL;
        for (int i = 0; i < 2; ++i) {
            if (ptr[i] != nullptr && used[i] + aligned <= cap[i]) {
                uint64_t* res = ptr[i] + used[i];
                used[i] += aligned;
                return res;
            }
        }
        return nullptr;
    }
};

struct VramArena3 {
    uint64_t* ptr[3] = {nullptr, nullptr, nullptr};
    uint64_t cap[3] = {0ULL, 0ULL, 0ULL};
    uint64_t used[3] = {0ULL, 0ULL, 0ULL};

    uint64_t* alloc(uint64_t words) noexcept {
        if (words == 0ULL) {
            return nullptr;
        }
        const uint64_t aligned = (words + 31ULL) & ~31ULL;
        for (int i = 0; i < 3; ++i) {
            if (ptr[i] != nullptr && used[i] + aligned <= cap[i]) {
                uint64_t* res = ptr[i] + used[i];
                used[i] += aligned;
                return res;
            }
        }
        return nullptr;
    }
};

void parallel_touch_pages(uint64_t* ptr, size_t words, size_t num_threads) {
    if (ptr == nullptr || words < 65536ULL) {
        return;
    }
    constexpr size_t kStride = 512ULL; // 4 KiB
    const size_t pages = (words + kStride - size_t{1}) / kStride;
    if (num_threads <= 1ULL || pages < 256ULL) {
        for (size_t pg = 0ULL; pg < pages; ++pg) {
            ptr[pg * kStride] = 0ULL;
        }
        return;
    }
    fib::common::parallel_steal(pages, 1024ULL, num_threads, [&](size_t lo, size_t hi) {
        for (size_t pg = lo; pg < hi; ++pg) {
            ptr[pg * kStride] = 0ULL;
        }
    });
}

void parallel_add_slice_inplace(uint64_t* dst, const uint64_t* src, size_t len, uint64_t& io_carry,
                                size_t num_threads) {
    if (len == 0ULL) {
        return;
    }
    if (num_threads <= 1ULL || len < 65536ULL) {
        uint64_t c = io_carry;
        for (size_t i = 0ULL; i < len; ++i) {
            const uint64_t av = dst[i];
            const uint64_t s1 = av + src[i];
            const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
            const uint64_t s2 = s1 + c;
            const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
            dst[i] = s2;
            c = c1 + c2;
        }
        io_carry = c;
        return;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (len + kBlock - size_t{1}) / kBlock;
    std::vector<uint8_t> carries(nblk, 0U);
    fib::common::parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(len, lo + kBlock);
            uint64_t c = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = dst[i];
                const uint64_t s1 = av + src[i];
                const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
                const uint64_t s2 = s1 + c;
                const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                dst[i] = s2;
                c = c1 + c2;
            }
            carries[blk] = static_cast<uint8_t>(c);
        }
    });
    uint64_t run = io_carry;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(len, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = dst[i];
            dst[i] = cur + run;
            run = (dst[i] < cur) ? 1ULL : 0ULL;
        }
        run += carries[blk];
    }
    io_carry = run;
}

void parallel_add_shifted_inplace(fib::common::DagVec& dst, size_t shift, const uint64_t* src,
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

size_t parallel_sub_limbs_inplace(uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                                  size_t num_threads) {
    parallel_sub_inplace(a, na, b, nb, num_threads);
    return fib::common::trim_limbs(a, na);
}

Pipeline3Stage::~Pipeline3Stage() { destroy(); }

void Pipeline3Stage::cancel_prefetch() noexcept {
    if (prefetch_active_) {
        if (ev_prefetch_done_ != nullptr) {
            (void)cudaEventSynchronize(ev_prefetch_done_);
        } else if (stream_h2d_ != nullptr) {
            (void)cudaStreamSynchronize(stream_h2d_);
        }
        prefetch_active_ = false;
        prefetched_host_ptr_ = nullptr;
        prefetched_words_ = 0ULL;
    }
}

void Pipeline3Stage::destroy() noexcept {
    cancel_prefetch();
    for (size_t s = 0ULL; s < kRingSlots; ++s) {
        if (ring_events_[s] != nullptr) {
            cudaEventDestroy(ring_events_[s]);
            ring_events_[s] = nullptr;
        }
    }
    for (size_t s = 0ULL; s < kH2DPinSlots; ++s) {
        if (h2d_events_[s] != nullptr) {
            cudaEventDestroy(h2d_events_[s]);
            h2d_events_[s] = nullptr;
        }
    }
    for (int i = 0; i < 2; ++i) {
        if (ev_slot_comp_done_[i] != nullptr) {
            cudaEventDestroy(ev_slot_comp_done_[i]);
            ev_slot_comp_done_[i] = nullptr;
        }
        if (ev_slot_d2h_done_[i] != nullptr) {
            cudaEventDestroy(ev_slot_d2h_done_[i]);
            ev_slot_d2h_done_[i] = nullptr;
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
    if (ev_cache_free_ != nullptr) {
        cudaEventDestroy(ev_cache_free_);
        ev_cache_free_ = nullptr;
    }
    if (ev_prefetch_done_ != nullptr) {
        cudaEventDestroy(ev_prefetch_done_);
        ev_prefetch_done_ = nullptr;
    }
    if (stream_compute_ != nullptr) {
        cudaStreamDestroy(stream_compute_);
        stream_compute_ = nullptr;
    }
    if (stream_dma_ != nullptr) {
        cudaStreamDestroy(stream_dma_);
        stream_dma_ = nullptr;
    }
    if (stream_h2d_ != nullptr) {
        cudaStreamDestroy(stream_h2d_);
        stream_h2d_ = nullptr;
    }
    if (pinned_h2d_ != nullptr) {
        cudaFreeHost(pinned_h2d_);
        pinned_h2d_ = nullptr;
    }
    h2d_slot_words_ = 0ULL;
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
    if (d_in_cache_ != nullptr) {
        cudaFree(d_in_cache_);
        d_in_cache_ = nullptr;
    }
    cache_words_ = 0ULL;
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
    ws_r2_.reset();
    ws_r2_faulted_ = false;
    reuse_ram_workspace_ = false;
    dag_cache_initialized_ = false;
    ctx_.destroy();
    if (bailey_) {
        bailey_->destroy();
        bailey_.reset();
    }
    slot_words_ = 0ULL;
    max_buf_words_ = 0ULL;
    max_half_words_ = 0ULL;
    max_a_limbs_ = 0ULL;
    initialized_ = false;
}

void Pipeline3Stage::allocate_adaptive_in_cache(uint64_t max_a_limbs) {
    if (d_in_cache_ != nullptr) {
        cudaFree(d_in_cache_);
        d_in_cache_ = nullptr;
        cache_words_ = 0ULL;
    }
    if (tier_ == fib::cuda3p::VRAMTier::CiiB || tier_ == fib::cuda3p::VRAMTier::Ciii ||
        max_a_limbs == 0ULL) {
        return;
    }
    size_t real_free = 0ULL;
    size_t real_total = 0ULL;
    if (cudaMemGetInfo(&real_free, &real_total) != cudaSuccess) {
        return;
    }
    const uint64_t used_primary =
        ((d_buf_a_ != nullptr) ? max_buf_words_ * sizeof(uint64_t) : 0ULL) +
        ((d_buf_b_ != nullptr) ? max_buf_words_ * sizeof(uint64_t) : 0ULL) +
        ((d_half_ != nullptr) ? max_half_words_ * sizeof(uint64_t) : 0ULL) +
        128ULL * kMiB;
    const uint64_t capped_rem =
        (vram_free_bytes_ > used_primary) ? (vram_free_bytes_ - used_primary) : 0ULL;
    const uint64_t eff_free = std::min<uint64_t>(static_cast<uint64_t>(real_free), capped_rem);
    constexpr uint64_t kSafetyGuardBytes = 256ULL * kMiB;
    if (eff_free <= kSafetyGuardBytes + 8ULL * kMiB) {
        return;
    }
    const uint64_t avail_words = (eff_free - kSafetyGuardBytes) / sizeof(uint64_t);
    const uint64_t want_words = std::min<uint64_t>(max_a_limbs + 4096ULL, avail_words);
    if (want_words < 1024ULL) {
        return;
    }
    if (cudaMalloc(&d_in_cache_, static_cast<size_t>(want_words * sizeof(uint64_t))) ==
        cudaSuccess) {
        cache_words_ = want_words;
    } else {
        (void)cudaGetLastError();
        d_in_cache_ = nullptr;
        cache_words_ = 0ULL;
    }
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
        max_a_limbs_ = max_a_limbs;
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
    max_a_limbs_ = max_a_limbs;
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
    ck_cuda(cudaStreamCreateWithFlags(&stream_h2d_, cudaStreamNonBlocking), "stream_h2d");
    ck_cuda(cudaEventCreateWithFlags(&ev_dma_to_compute_, cudaEventDisableTiming), "ev_d2c");
    ck_cuda(cudaEventCreateWithFlags(&ev_compute_to_dma_, cudaEventDisableTiming), "ev_c2d");
    ck_cuda(cudaEventCreateWithFlags(&ev_cache_free_, cudaEventDisableTiming), "ev_cache_free");
    ck_cuda(cudaEventCreateWithFlags(&ev_prefetch_done_, cudaEventDisableTiming),
            "ev_prefetch_done");
    for (int i = 0; i < 2; ++i) {
        ck_cuda(cudaEventCreateWithFlags(&ev_slot_comp_done_[i], cudaEventDisableTiming),
                "ev_slot_comp");
        ck_cuda(cudaEventCreateWithFlags(&ev_slot_d2h_done_[i], cudaEventDisableTiming),
                "ev_slot_d2h");
    }
    for (size_t s = 0ULL; s < kRingSlots; ++s) {
        ck_cuda(cudaEventCreateWithFlags(&ring_events_[s], cudaEventDisableTiming), "ring_ev");
    }
    for (size_t s = 0ULL; s < kH2DPinSlots; ++s) {
        ck_cuda(cudaEventCreateWithFlags(&h2d_events_[s], cudaEventDisableTiming), "h2d_ev");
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

    h2d_slot_words_ = slot_words_;
    ck_cuda(cudaHostAlloc(&pinned_h2d_, kH2DPinSlots * h2d_slot_words_ * sizeof(uint64_t),
                          cudaHostAllocDefault),
            "cudaHostAlloc pinned_h2d");

    // Defer NTT twiddle setup to first configure(n) call; reserve twiddle headroom in used_primary.
    allocate_adaptive_in_cache(max_a_limbs);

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

void Pipeline3Stage::h2d_staged_on_h2d_stream(const uint64_t* host_src, uint64_t words,
                                              uint64_t* d_dst, bool wait_cache_free) {
    if (words == 0ULL || host_src == nullptr || d_dst == nullptr) {
        return;
    }
    if (pinned_h2d_ == nullptr || h2d_slot_words_ == 0ULL) {
        if (wait_cache_free) {
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_cache_free_, 0U), "h2d fb wait cache");
        }
        h2d_staged(host_src, words, d_dst, stream_dma_);
        return;
    }
    if (wait_cache_free) {
        ck_cuda(cudaStreamWaitEvent(stream_h2d_, ev_cache_free_, 0U), "h2d_s wait cache");
    }
    const size_t chunk_cap = h2d_slot_words_;
    const size_t num_chunks = static_cast<size_t>((words + chunk_cap - 1ULL) / chunk_cap);
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % kH2DPinSlots;
        if (c >= kH2DPinSlots) {
            ck_cuda(cudaEventSynchronize(h2d_events_[slot]), "h2d_s ring sync");
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
        uint64_t* slot_ptr = pinned_h2d_ + slot * chunk_cap;
        parallel_copy_u64(slot_ptr, host_src + word_off, n_words, num_threads_);
        ck_cuda(cudaMemcpyAsync(d_dst + word_off, slot_ptr, n_words * sizeof(uint64_t),
                                cudaMemcpyHostToDevice, stream_h2d_),
                "h2d_s staged copy");
        ck_cuda(cudaEventRecord(h2d_events_[slot], stream_h2d_), "h2d_s ring record");
    }
    const size_t tail_begin = (num_chunks > kH2DPinSlots) ? (num_chunks - kH2DPinSlots) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        ck_cuda(cudaEventSynchronize(h2d_events_[c % kH2DPinSlots]), "h2d_s tail sync");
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
                                     bool inject_tail_fault,
                                     const uint64_t* next_prefetch,
                                     uint64_t next_prefetch_words) {
    if (!initialized_) {
        throw PipelineAbortError(4, "Pipeline3Stage not initialized");
    }
    if (l_limbs == 0ULL) {
        cancel_prefetch();
        out_buf.reset();
        return 0ULL;
    }
    if (tier_ == fib::cuda3p::VRAMTier::Ciii) {
        cancel_prefetch();
        try {
            return bailey_->square_bigint(a, l_limbs, out_buf, num_threads_, on_input_consumed,
                                          inject_tail_fault);
        } catch (const fib::cuda3p::BaileyAbortError& ex) {
            throw PipelineAbortError(ex.exit_code(), ex.what());
        }
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(2ULL * l_limbs);
    if (tier_ == fib::cuda3p::VRAMTier::CiiB && l_limbs >= 8192ULL && n_direct > max_buf_words_) {
        cancel_prefetch();
        return square_karatsuba_ciib(a, l_limbs, out_buf, on_input_consumed, inject_tail_fault);
    }
    return square_direct(a, l_limbs, out_buf, on_input_consumed, inject_tail_fault, next_prefetch,
                         next_prefetch_words);
}

uint64_t* Pipeline3Stage::ensure_ws_r2_words(uint64_t words,
                                             fib::common::Aligned4KBuffer<uint64_t>& fallback) {
    if (words == 0ULL) {
        return nullptr;
    }
    const uint64_t ws_limit = std::max<uint64_t>(max_buf_words_, 2ULL * max_a_limbs_ + 8ULL);
    if (reuse_ram_workspace_ && words <= ws_limit) {
        if (ws_r2_.size() < words) {
            ws_r2_.allocate(words, false);
            ws_r2_faulted_ = false;
        }
        return ws_r2_.data();
    }
    fallback.allocate(words, false);
    return fallback.data();
}

size_t Pipeline3Stage::square_direct(const uint64_t* a, uint64_t l_limbs,
                                     fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                     const std::function<void()>& on_input_consumed,
                                     bool inject_tail_fault,
                                     const uint64_t* next_prefetch,
                                     uint64_t next_prefetch_words) {
    const uint64_t out_words = 2ULL * l_limbs;
    const uint64_t cap_words = out_words + 8ULL;
    fib::common::Aligned4KBuffer<uint64_t> local_r1;
    const bool reuse_out = (out_buf.size() >= cap_words && out_buf.data() != a);
    if (!reuse_out) {
        local_r1.allocate(cap_words, false);
    }
    fib::common::Aligned4KBuffer<uint64_t>& r1 = reuse_out ? out_buf : local_r1;
    std::memset(r1.data() + out_words, 0, 8ULL * sizeof(uint64_t));

    const size_t trimmed = square_direct_raw(a, l_limbs, r1.data(), on_input_consumed,
                                             inject_tail_fault, next_prefetch, next_prefetch_words);
    if (!reuse_out) {
        out_buf = std::move(local_r1);
    }
    return trimmed;
}

size_t Pipeline3Stage::square_direct_raw(
    const uint64_t* a, uint64_t l_limbs, uint64_t* ext_r1,
    const std::function<void()>& on_input_consumed, bool inject_tail_fault,
    const uint64_t* next_prefetch, uint64_t next_prefetch_words,
    const std::function<uint64_t*()>& materialize_r1, SubShr2HashCtx* sub_hash_ctx,
    bool touch_r1_during_ntt,
    const std::function<void(const uint64_t*&, uint64_t&)>& prepare_next_prefetch) {
    const uint64_t out_words = 2ULL * l_limbs;
    const uint64_t cap_words = out_words + 8ULL;
    const uint64_t n = fib::cuda3p::next_5smooth(out_words);
    ctx_.configure(n, stream_compute_);

    const uint64_t cached_len =
        (d_in_cache_ != nullptr) ? std::min<uint64_t>(l_limbs, cache_words_) : 0ULL;

    bool cache_hit_p1 = false;
    if (prefetch_active_) {
        if (prefetched_host_ptr_ == a && cached_len > 0ULL && prefetched_words_ == cached_len) {
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_prefetch_done_, 0U),
                    "wait prefetch ev");
            cache_hit_p1 = true;
        } else {
            cancel_prefetch();
        }
        prefetch_active_ = false;
        prefetched_host_ptr_ = nullptr;
        prefetched_words_ = 0ULL;
    }

    // Reset async tail sentinel once for all 3 primes (zero intermediate host sync!).
    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_), "zero d_flag direct");

    const uint64_t* eff_next_pf =
        (sub_hash_ctx != nullptr || d_in_cache_ == nullptr || next_prefetch == nullptr ||
         next_prefetch_words == 0ULL || next_prefetch == a)
            ? nullptr
            : next_prefetch;
    uint64_t eff_next_pf_words = (eff_next_pf != nullptr) ? next_prefetch_words : 0ULL;

    // Fast path: 100% GPU Garner when all 3 residues + operand + scratch fit in existing VRAM
    // (3x less PCIe D2H, 0 r2 RAM allocation, overlapped host output allocation + page faulting!).
    if (sub_hash_ctx == nullptr && !inject_tail_fault && !on_input_consumed &&
        eff_next_pf == nullptr && !prepare_next_prefetch && !cache_hit_p1) {
        const size_t scr_bytes = fib::cuda3p::gpu_garner_scratch_bytes(out_words);
        const uint64_t scr_words = static_cast<uint64_t>((scr_bytes + 7ULL) / 8ULL);
        VramArena3 g_arena{};
        g_arena.ptr[0] = d_buf_a_;
        g_arena.cap[0] = (d_buf_a_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[1] = d_buf_b_;
        g_arena.cap[1] = (d_buf_b_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[2] = d_in_cache_;
        g_arena.cap[2] = (d_in_cache_ != nullptr) ? cache_words_ : 0ULL;

        uint64_t* d_work = g_arena.alloc(n);
        uint64_t* d_r0 = g_arena.alloc(out_words);
        uint64_t* d_r1 = g_arena.alloc(out_words);
        uint64_t* d_op = g_arena.alloc(l_limbs);
        uint64_t* d_scr = g_arena.alloc(scr_words);
        if (d_work != nullptr && d_r0 != nullptr && d_r1 != nullptr && d_op != nullptr &&
            d_scr != nullptr) {
            h2d_staged(a, l_limbs, d_op, stream_dma_);
            ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sq gar h2d");
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait sq gar h2d");

            for (int j = 0; j < 3; ++j) {
                ck_cuda(cudaMemcpyAsync(d_work, d_op,
                                        static_cast<size_t>(l_limbs * sizeof(uint64_t)),
                                        cudaMemcpyDeviceToDevice, stream_compute_),
                        "d2d sq gar op");
                launch_reduce_and_zero_inplace(j, d_work, l_limbs, n, stream_compute_);
                ctx_.square_in_place(j, d_work, stream_compute_);
                if (out_words < n) {
                    fib::cuda3p::launch_k_or_tail_nonzero(d_work, out_words, n, d_flag_,
                                                          stream_compute_);
                }
                if (j == 0) {
                    ck_cuda(cudaMemcpyAsync(d_r0, d_work,
                                            static_cast<size_t>(out_words * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sq gar r0");
                } else if (j == 1) {
                    ck_cuda(cudaMemcpyAsync(d_r1, d_work,
                                            static_cast<size_t>(out_words * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sq gar r1");
                }
            }
            ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                    stream_compute_),
                    "d2h flag sq gar");
            fib::cuda3p::launch_gpu_garner_64to64(d_r0, d_r1, d_work, out_words, d_r0, d_scr,
                                                  scr_bytes, stream_compute_);
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev sq gar done");

            // Materialize & pre-fault host output buffer while GPU executes all 3 NTTs + Garner!
            if (ext_r1 == nullptr && materialize_r1) {
                ext_r1 = materialize_r1();
                parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
            } else if (touch_r1_during_ntt) {
                parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
            }
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait sq gar d2h");
            d2h_to_buffer_staged(d_r0, out_words, ext_r1, stream_dma_);

            ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag sq gar");
            if (*h_flag_ != 0U) {
                last_tail_zero_ok_ = false;
                throw PipelineAbortError(
                    3, "verification failed: k_check_tail_zero detected non-zero coefficient (gpu-garner)");
            }
            return fib::common::trim_limbs(ext_r1, static_cast<size_t>(out_words));
        }
    }

    fib::common::Aligned4KBuffer<uint64_t> local_r2;
    const bool keep_r2 =
        reuse_ram_workspace_ && (!on_input_consumed || sub_hash_ctx != nullptr ||
                                 eff_next_pf != nullptr || static_cast<bool>(prepare_next_prefetch));
    uint64_t* r2_ptr = nullptr;
    bool r2_needs_touch = false;
    if (keep_r2) {
        if (ws_r2_.size() < out_words) {
            ws_r2_.allocate(cap_words, false);
            ws_r2_faulted_ = false;
        }
        r2_ptr = ws_r2_.data();
        r2_needs_touch = !ws_r2_faulted_;
    } else {
        local_r2.allocate(out_words, false);
        r2_ptr = local_r2.data();
        r2_needs_touch = true;
    }

    const bool can_dual_buf =
        ((d_buf_b_ != nullptr && n <= max_buf_words_) || (n <= max_buf_words_ / 2ULL));
    const bool full_cached = (cached_len == l_limbs && cached_len > 0ULL);

    auto inject_and_check = [&](int j, uint64_t* cur_buf) {
        if (inject_tail_fault && j == 0 && out_words < n) {
            const uint64_t fault_idx = std::max<uint64_t>(out_words, n - 13ULL);
            k_inject_tail_fault_bit<<<1, 1, 0, stream_compute_>>>(cur_buf, fault_idx);
            ck_cuda(cudaGetLastError(), "k_inject_tail_fault_bit");
        }
        if (out_words < n) {
            fib::cuda3p::launch_k_or_tail_nonzero(cur_buf, out_words, n, d_flag_, stream_compute_);
        }
    };

    if (can_dual_buf && full_cached) {
        // Ci2Buf intra-buffer overlap: D2H(p_j) || NTT(p_{j+1}) with 0 re-H2D of operand `a`!
        uint64_t* slot_buf[2] = {
            d_buf_a_,
            (d_buf_b_ != nullptr && n <= max_buf_words_) ? d_buf_b_
                                                         : (d_buf_a_ + max_buf_words_ / 2ULL),
        };

        // Prime 0 -> slot 0
        if (cache_hit_p1) {
            ck_cuda(cudaMemcpyAsync(slot_buf[0], d_in_cache_,
                                    static_cast<size_t>(l_limbs * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d cached a -> slot0");
        } else {
            h2d_staged(a, l_limbs, slot_buf[0], stream_dma_);
            ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d dual p0");
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                    "wait h2d dual p0");
            ck_cuda(cudaMemcpyAsync(d_in_cache_, slot_buf[0],
                                    static_cast<size_t>(l_limbs * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d slot0 -> cache");
        }
        if (on_input_consumed) {
            on_input_consumed();
        }
        launch_reduce_and_zero_inplace(0, slot_buf[0], l_limbs, n, stream_compute_);
        ctx_.square_in_place(0, slot_buf[0], stream_compute_);
        inject_and_check(0, slot_buf[0]);
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev dual p0 comp");

        // Prime 1 -> slot 1 queued immediately on stream_compute_ (0 H2D!) while stream_dma_ runs D2H(p0)
        ck_cuda(cudaMemcpyAsync(slot_buf[1], d_in_cache_,
                                static_cast<size_t>(l_limbs * sizeof(uint64_t)),
                                cudaMemcpyDeviceToDevice, stream_compute_),
                "d2d cache -> slot1");
        launch_reduce_and_zero_inplace(1, slot_buf[1], l_limbs, n, stream_compute_);
        ctx_.square_in_place(1, slot_buf[1], stream_compute_);
        inject_and_check(1, slot_buf[1]);
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[1], stream_compute_), "ev dual p1 comp");

        // Overlap D2H(p0) from slot 0 while GPU computes NTT(p1) in slot 1!
        if (ext_r1 == nullptr && materialize_r1) {
            ext_r1 = materialize_r1();
            parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
        } else if (touch_r1_during_ntt) {
            parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
        }
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[0], 0U), "wait dual p0 d2h");
        d2h_to_buffer_staged(slot_buf[0], out_words, ext_r1, stream_dma_);
        ck_cuda(cudaEventRecord(ev_slot_d2h_done_[0], stream_dma_), "ev dual p0 d2h done");

        // Prime 2 -> slot 0 queued on stream_compute_ after slot 0 D2H finishes, overlapping D2H(p1)!
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_slot_d2h_done_[0], 0U),
                "wait slot0 free p2");
        ck_cuda(cudaMemcpyAsync(slot_buf[0], d_in_cache_,
                                static_cast<size_t>(l_limbs * sizeof(uint64_t)),
                                cudaMemcpyDeviceToDevice, stream_compute_),
                "d2d cache -> slot0 p2");
        ck_cuda(cudaEventRecord(ev_cache_free_, stream_compute_), "ev cache free dual");
        launch_reduce_and_zero_inplace(2, slot_buf[0], l_limbs, n, stream_compute_);
        ctx_.square_in_place(2, slot_buf[0], stream_compute_);
        inject_and_check(2, slot_buf[0]);
        ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                stream_compute_),
                "d2h async flag dual");

        // Overlap D2H(p1) from slot 1 while GPU computes NTT(p2) in slot 0!
        if (prepare_next_prefetch) {
            const uint64_t* pf_ptr = nullptr;
            uint64_t pf_w = 0ULL;
            prepare_next_prefetch(pf_ptr, pf_w);
            if (sub_hash_ctx == nullptr && d_in_cache_ != nullptr && pf_ptr != nullptr &&
                pf_w > 0ULL && pf_ptr != a) {
                eff_next_pf = pf_ptr;
                eff_next_pf_words = pf_w;
            }
        }
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[1], 0U), "wait dual p1 d2h");
        d2h_to_buffer_staged(slot_buf[1], out_words, r2_ptr, stream_dma_);
        if (keep_r2) {
            ws_r2_faulted_ = true;
        }

        // D2H(p2) + 24T Garner (+ optional fused sub/shr2/SHA-NI or H2D prefetch)!
        if (sub_hash_ctx != nullptr) {
            d2h_p3_garner_sub_shr2_hashed(slot_buf[0], out_words, ext_r1, r2_ptr, *sub_hash_ctx);
        } else {
            d2h_p3_garner_ripple_raw(slot_buf[0], out_words, ext_r1, r2_ptr, eff_next_pf,
                                     eff_next_pf_words, /*wait_cache_free_ev=*/true);
        }
    } else {
        // C(i)+ / C(i) path using adaptive d_in_cache_ (full or partial) + full-duplex H2D prefetch.
        auto load_operand = [&](int j) {
            if (j == 0) {
                if (cache_hit_p1) {
                    ck_cuda(cudaMemcpyAsync(d_buf_a_, d_in_cache_,
                                            static_cast<size_t>(cached_len * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d prefetched a -> d_buf_a");
                    if (cached_len < l_limbs) {
                        h2d_staged(a + cached_len, l_limbs - cached_len, d_buf_a_ + cached_len,
                                   stream_dma_);
                        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_),
                                "ev h2d p0 tail");
                        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                                "wait h2d p0 tail");
                    }
                } else {
                    h2d_staged(a, l_limbs, d_buf_a_, stream_dma_);
                    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d p0");
                    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                            "wait h2d p0");
                    if (cached_len > 0ULL) {
                        ck_cuda(cudaMemcpyAsync(d_in_cache_, d_buf_a_,
                                                static_cast<size_t>(cached_len * sizeof(uint64_t)),
                                                cudaMemcpyDeviceToDevice, stream_compute_),
                                "d2d p0 -> cache");
                    }
                }
            } else {
                // Ensure previous D2H from d_buf_a_ completed before overwriting d_buf_a_.
                ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev d2h prev done");
                ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                        "wait d2h prev done");
                if (cached_len > 0ULL) {
                    ck_cuda(cudaMemcpyAsync(d_buf_a_, d_in_cache_,
                                            static_cast<size_t>(cached_len * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d cache -> d_buf_a");
                    if (j == 2) {
                        ck_cuda(cudaEventRecord(ev_cache_free_, stream_compute_),
                                "ev cache free ci");
                    }
                }
                if (cached_len < l_limbs) {
                    h2d_staged(a + cached_len, l_limbs - cached_len, d_buf_a_ + cached_len,
                               stream_dma_);
                    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev h2d tail");
                    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                            "wait h2d tail");
                }
            }
        };

        for (int j = 0; j < 2; ++j) {
            load_operand(j);
            launch_reduce_and_zero_inplace(j, d_buf_a_, l_limbs, n, stream_compute_);
            ctx_.square_in_place(j, d_buf_a_, stream_compute_);
            inject_and_check(j, d_buf_a_);
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev comp done ci");
            if (j == 0) {
                if (ext_r1 == nullptr && materialize_r1) {
                    ext_r1 = materialize_r1();
                    parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
                } else if (touch_r1_during_ntt) {
                    parallel_touch_pages(ext_r1, static_cast<size_t>(out_words), num_threads_);
                }
            } else if (r2_needs_touch) {
                parallel_touch_pages(r2_ptr, static_cast<size_t>(out_words), num_threads_);
                if (keep_r2) {
                    ws_r2_faulted_ = true;
                }
            }
            if (j == 1 && prepare_next_prefetch) {
                const uint64_t* pf_ptr = nullptr;
                uint64_t pf_w = 0ULL;
                prepare_next_prefetch(pf_ptr, pf_w);
                if (sub_hash_ctx == nullptr && d_in_cache_ != nullptr && pf_ptr != nullptr &&
                    pf_w > 0ULL && pf_ptr != a) {
                    eff_next_pf = pf_ptr;
                    eff_next_pf_words = pf_w;
                }
            }
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait comp done ci");
            uint64_t* dst = (j == 0) ? ext_r1 : r2_ptr;
            d2h_to_buffer_staged(d_buf_a_, out_words, dst, stream_dma_);
        }

        // Prime 2 (p3): D2D from cache + optional tail H2D -> queue NTT -> release input during NTT!
        load_operand(2);
        launch_reduce_and_zero_inplace(2, d_buf_a_, l_limbs, n, stream_compute_);
        ctx_.square_in_place(2, d_buf_a_, stream_compute_);
        inject_and_check(2, d_buf_a_);
        ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                stream_compute_),
                "d2h async flag ci");
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 comp ci");
        if (on_input_consumed) {
            on_input_consumed();
        }

        if (sub_hash_ctx != nullptr) {
            d2h_p3_garner_sub_shr2_hashed(d_buf_a_, out_words, ext_r1, r2_ptr, *sub_hash_ctx,
                                          ev_compute_to_dma_);
        } else {
            d2h_p3_garner_ripple_raw(d_buf_a_, out_words, ext_r1, r2_ptr, eff_next_pf,
                                     eff_next_pf_words, /*wait_cache_free_ev=*/(cached_len > 0ULL),
                                     ev_compute_to_dma_);
        }
    }

    if (!keep_r2) {
        local_r2.reset();
    }

    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag visibility");
    if (*h_flag_ != 0U) {
        cancel_prefetch();
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(
            3, "verification failed: k_check_tail_zero detected non-zero coefficient (direct)");
    }

    if (sub_hash_ctx != nullptr) {
        return sub_hash_ctx->result_len;
    }
    return fib::common::trim_limbs(ext_r1, static_cast<size_t>(out_words));
}

void Pipeline3Stage::square_bigint_to_vec(const uint64_t* a, uint64_t na,
                                          fib::common::DagVec& out) {
    if (!initialized_) {
        throw PipelineAbortError(4, "Pipeline3Stage::square_bigint_to_vec called before init");
    }
    na = fib::common::trim_limbs(a, static_cast<size_t>(na));
    if (na == 0ULL) {
        out.clear();
        return;
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(2ULL * na);
    if (tier_ == fib::cuda3p::VRAMTier::Ciii ||
        (tier_ == fib::cuda3p::VRAMTier::CiiB && na >= 8192ULL && n_direct > max_buf_words_)) {
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = square_bigint(a, na, buf, nullptr, false);
        out.reserve(len + 4ULL);
        fib::common::fast_resize_u64_vec(out, len);
        parallel_copy_u64(out.data(), buf.data(), len, num_threads_);
        return;
    }
    const size_t len = square_direct_raw(
        a, na, nullptr, nullptr, false, nullptr, 0ULL, [&]() -> uint64_t* {
            out.reserve(static_cast<size_t>(2ULL * na + 4ULL));
            fib::common::fast_resize_u64_vec(out, static_cast<size_t>(2ULL * na));
            return out.data();
        });
    out.resize(len);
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

    fib::common::Aligned4KBuffer<uint64_t> r1(out_words + 8ULL, false);
    std::memset(r1.data() + out_words, 0, 8ULL * sizeof(uint64_t));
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
    if (!initialized_ || max_buf_words_ == 0ULL) {
        return;
    }
    set_reuse_ram_workspace(true);
    if (dag_cache_initialized_) {
        return;
    }
    dag_cache_initialized_ = true;
    if (d_buf_b_ != nullptr) {
        return;
    }
    size_t free_b = 0ULL;
    size_t total_b = 0ULL;
    ck_cuda(cudaMemGetInfo(&free_b, &total_b), "cudaMemGetInfo enable_dag_cache_buffers");
    const uint64_t cache_bytes = cache_words_ * sizeof(uint64_t);
    const uint64_t need = max_buf_words_ * sizeof(uint64_t);
    const uint64_t used_primary = max_buf_words_ * sizeof(uint64_t) + 256ULL * kMiB;
    const uint64_t capped_rem =
        (vram_free_bytes_ > used_primary) ? (vram_free_bytes_ - used_primary) : 0ULL;
    const uint64_t eff_free =
        std::min<uint64_t>(static_cast<uint64_t>(free_b) + cache_bytes, capped_rem);
    if (eff_free >= need + 384ULL * fib::cuda3p::kMiB) {
        cancel_prefetch();
        if (d_in_cache_ != nullptr) {
            cudaFree(d_in_cache_);
            d_in_cache_ = nullptr;
            cache_words_ = 0ULL;
        }
        if (cudaMalloc(&d_buf_b_, need) != cudaSuccess) {
            (void)cudaGetLastError();
            d_buf_b_ = nullptr;
        }
        allocate_adaptive_in_cache(max_a_limbs_);
    }
}

void Pipeline3Stage::d2h_p3_garner_ripple_raw(const uint64_t* d_p3, uint64_t out_words,
                                              uint64_t* r1_ptr, uint64_t* r2_ptr,
                                              const uint64_t* next_prefetch,
                                              uint64_t next_prefetch_words,
                                              bool wait_cache_free_ev, cudaEvent_t ready_ev) {
    std::vector<fib::common::ChunkCarrySpan> spans;
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((out_words + chunk_cap - 1ULL) / chunk_cap);
    spans.reserve(num_chunks * ((chunk_cap + 65535ULL) / 65536ULL) + 8ULL);

    if (ready_ev != nullptr) {
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ready_ev, 0U), "wait p3 d2h ready_ev");
    } else {
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 d2h start");
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 d2h");
    }

    // Full-duplex H2D prefetch of next operand into d_in_cache_ on stream_h2d_ overlapping D2H(p3)!
    const bool do_pf =
        (next_prefetch != nullptr && next_prefetch_words > 0ULL && d_in_cache_ != nullptr &&
         pinned_h2d_ != nullptr && h2d_slot_words_ > 0ULL);
    const uint64_t pf_words = do_pf ? std::min<uint64_t>(next_prefetch_words, cache_words_) : 0ULL;
    const size_t pf_chunk_cap = h2d_slot_words_;
    const size_t pf_num_chunks =
        (pf_words > 0ULL) ? static_cast<size_t>((pf_words + pf_chunk_cap - 1ULL) / pf_chunk_cap)
                          : 0ULL;
    size_t pf_c = 0ULL;
    if (pf_num_chunks > 0ULL && wait_cache_free_ev) {
        ck_cuda(cudaStreamWaitEvent(stream_h2d_, ev_cache_free_, 0U), "wait cache free h2d");
    }
    auto pump_prefetch_chunk = [&]() {
        if (pf_c >= pf_num_chunks) {
            return;
        }
        const size_t slot = pf_c % kH2DPinSlots;
        if (pf_c >= kH2DPinSlots) {
            ck_cuda(cudaEventSynchronize(h2d_events_[slot]), "pf h2d ring sync");
        }
        const uint64_t off = static_cast<uint64_t>(pf_c) * pf_chunk_cap;
        const size_t n_w = static_cast<size_t>(std::min<uint64_t>(pf_chunk_cap, pf_words - off));
        uint64_t* pin_ptr = pinned_h2d_ + slot * pf_chunk_cap;
        parallel_copy_u64(pin_ptr, next_prefetch + off, n_w, num_threads_);
        ck_cuda(cudaMemcpyAsync(d_in_cache_ + off, pin_ptr, n_w * sizeof(uint64_t),
                                cudaMemcpyHostToDevice, stream_h2d_),
                "pf h2d async");
        ck_cuda(cudaEventRecord(h2d_events_[slot], stream_h2d_), "pf h2d ev record");
        ++pf_c;
    };

    pump_prefetch_chunk();

    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - prev_off));
            fib::common::garner_64to64_pass1_span(r1_ptr, r2_ptr, ring_host_ + slot * chunk_cap,
                                                  prev_off, prev_n, 65536ULL, spans, num_threads_);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_p3 + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_dma_),
                "p3 d2h ring");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "p3 ring record");
        pump_prefetch_chunk();
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        fib::common::garner_64to64_pass1_span(r1_ptr, r2_ptr, ring_host_ + slot * chunk_cap,
                                              word_off, n_words, 65536ULL, spans, num_threads_);
        pump_prefetch_chunk();
    }

    while (pf_c < pf_num_chunks) {
        pump_prefetch_chunk();
    }
    if (pf_num_chunks > 0ULL) {
        ck_cuda(cudaEventRecord(ev_prefetch_done_, stream_h2d_), "pf done ev");
        prefetched_host_ptr_ = next_prefetch;
        prefetched_words_ = pf_words;
        prefetch_active_ = true;
    }

    fib::common::ripple_spans_carries_64(r1_ptr, static_cast<size_t>(out_words), spans);
}

void Pipeline3Stage::d2h_p3_garner_sub_shr2_hashed(const uint64_t* d_p3, uint64_t out_words,
                                                   uint64_t* r1_ptr, uint64_t* r2_ptr,
                                                   SubShr2HashCtx& hash_ctx, cudaEvent_t ready_ev) {
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((out_words + chunk_cap - 1ULL) / chunk_cap);
    const size_t n_sq_sum = hash_ctx.n_sq_sum;
    uint64_t* const target_out = hash_ctx.target_out;
    const size_t expected_limbs = static_cast<size_t>((hash_ctx.expected_bitlen + 63ULL) / 64ULL);

    if (ready_ev != nullptr) {
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ready_ev, 0U), "wait p3 fused ready_ev");
    } else {
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev p3 fused start");
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait p3 fused");
    }

    std::atomic<size_t> sha_ready_words{0ULL};
    std::atomic<bool> sha_abort{false};
    std::string sha_hex;
    const bool run_sha = (hash_ctx.out_sha256 != nullptr && hash_ctx.target_n > 0ULL &&
                          hash_ctx.expected_bitlen > 0ULL && expected_limbs > 0ULL);
    std::thread sha_thr;
    struct ShaGuard {
        std::atomic<bool>& abort_flag;
        std::thread& thr;
        ~ShaGuard() {
            abort_flag.store(true, std::memory_order_release);
            if (thr.joinable()) {
                thr.join();
            }
        }
    } sha_guard{sha_abort, sha_thr};

    if (run_sha) {
        const uint64_t t_n = hash_ctx.target_n;
        const uint64_t exp_bl = hash_ctx.expected_bitlen;
        sha_thr = std::thread([&]() {
            fib::common::Sha256 hasher;
            uint8_t hdr[fib::common::kFibcHeaderSize];
            fib::common::encode_fibc_header(hdr, t_n, exp_bl);
            hasher.update(hdr, fib::common::kFibcHeaderSize);
            size_t hashed = 0ULL;
            while (hashed < expected_limbs) {
                if (sha_abort.load(std::memory_order_acquire)) {
                    return;
                }
                const size_t avail = sha_ready_words.load(std::memory_order_acquire);
                if (avail > hashed) {
                    const size_t n = std::min(avail, expected_limbs) - hashed;
                    hasher.update(target_out + hashed, n * sizeof(uint64_t));
                    hashed += n;
                } else {
                    std::this_thread::sleep_for(std::chrono::microseconds(200));
                }
            }
            auto d = hasher.final();
            auto hx = fib::common::Sha256::to_hex(d);
            sha_hex.assign(hx.data(), 64ULL);
        });
    }

    uint64_t g_c0 = 0ULL;
    uint64_t g_c1 = 0ULL;
    uint64_t g_c2 = 0ULL;
    uint64_t sub_borrow = 0ULL;
    uint64_t prev_word = 0ULL;
    bool have_prev_word = false;
    std::vector<fib::common::ChunkCarrySpan> chunk_spans;
    chunk_spans.reserve(((chunk_cap + 65535ULL) / 65536ULL) + 4ULL);

    auto process_chunk = [&](const uint64_t* r3_slot, uint64_t off, size_t n_w) {
        chunk_spans.clear();
        fib::common::garner_64to64_pass1_span(r1_ptr, r2_ptr, r3_slot, static_cast<size_t>(off),
                                              n_w, 65536ULL, chunk_spans, num_threads_);
        for (const auto& sp : chunk_spans) {
            const size_t hi = std::min<size_t>(static_cast<size_t>(out_words), sp.hi);
            size_t j = sp.lo;
            while (j < hi && (g_c0 != 0ULL || g_c1 != 0ULL || g_c2 != 0ULL)) {
                const fib::common::u128 sum0 = static_cast<fib::common::u128>(r1_ptr[j]) + g_c0;
                r1_ptr[j] = static_cast<uint64_t>(sum0);
                const fib::common::u128 sum1 =
                    static_cast<fib::common::u128>(g_c1) + static_cast<uint64_t>(sum0 >> 64U);
                g_c0 = static_cast<uint64_t>(sum1);
                g_c1 = g_c2 + static_cast<uint64_t>(sum1 >> 64U);
                g_c2 = 0ULL;
                ++j;
            }
            const fib::common::u128 t0 = static_cast<fib::common::u128>(g_c0) + sp.carry.c0;
            g_c0 = static_cast<uint64_t>(t0);
            const fib::common::u128 t1 = static_cast<fib::common::u128>(g_c1) + sp.carry.c1 +
                                         static_cast<uint64_t>(t0 >> 64U);
            g_c1 = static_cast<uint64_t>(t1);
            g_c2 = g_c2 + sp.carry.c2 + static_cast<uint64_t>(t1 >> 64U);
        }

        const size_t sub_lo = static_cast<size_t>(off);
        const size_t sub_hi = std::min<size_t>(static_cast<size_t>(off + n_w), n_sq_sum);
        if (sub_lo >= sub_hi) {
            return;
        }
        const size_t len = sub_hi - sub_lo;
        uint64_t* const dst = target_out + sub_lo;
        const uint64_t* const src = r1_ptr + sub_lo;

        if (num_threads_ <= 1ULL || len < 65536ULL) {
            uint64_t b = sub_borrow;
            for (size_t i = 0ULL; i < len; ++i) {
                const uint64_t av = dst[i];
                const uint64_t bv = src[i];
                const uint64_t d1 = av - bv;
                const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
                const uint64_t d2 = d1 - b;
                const uint64_t b2 = (d1 < b) ? 1ULL : 0ULL;
                dst[i] = d2;
                b = b1 + b2;
            }
            sub_borrow = b;
        } else {
            constexpr size_t kBlock = 65536ULL;
            const size_t nblk = (len + kBlock - 1ULL) / kBlock;
            std::vector<uint8_t> borrows(nblk, 0U);
            fib::common::parallel_steal(nblk, 1ULL, num_threads_, [&](size_t b_lo, size_t b_hi) {
                for (size_t blk = b_lo; blk < b_hi; ++blk) {
                    const size_t lo = blk * kBlock;
                    const size_t hi = std::min(len, lo + kBlock);
                    uint64_t b = 0ULL;
                    for (size_t i = lo; i < hi; ++i) {
                        const uint64_t av = dst[i];
                        const uint64_t bv = src[i];
                        const uint64_t d1 = av - bv;
                        const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
                        const uint64_t d2 = d1 - b;
                        const uint64_t b2 = (d1 < b) ? 1ULL : 0ULL;
                        dst[i] = d2;
                        b = b1 + b2;
                    }
                    borrows[blk] = static_cast<uint8_t>(b);
                }
            });
            uint64_t run = sub_borrow;
            for (size_t blk = 0ULL; blk < nblk; ++blk) {
                const size_t lo = blk * kBlock;
                const size_t hi = std::min(len, lo + kBlock);
                for (size_t i = lo; i < hi && run != 0ULL; ++i) {
                    const uint64_t cur = dst[i];
                    dst[i] = cur - run;
                    run = (cur < run) ? 1ULL : 0ULL;
                }
                run += borrows[blk];
            }
            sub_borrow = run;
        }

        if (have_prev_word) {
            target_out[sub_lo - 1ULL] = (prev_word >> 2U) | (dst[0] << 62U);
        }
        const uint64_t next_prev = dst[len - 1ULL];
        const size_t shift_len = len - 1ULL;
        if (shift_len > 0ULL) {
            if (num_threads_ <= 1ULL || shift_len < 65536ULL) {
                for (size_t i = 0ULL; i + 1ULL < shift_len; ++i) {
                    dst[i] = (dst[i] >> 2U) | (dst[i + 1ULL] << 62U);
                }
                dst[shift_len - 1ULL] = (dst[shift_len - 1ULL] >> 2U) | (next_prev << 62U);
            } else {
                constexpr size_t kBlock = 65536ULL;
                const size_t nblk = (shift_len + kBlock - 1ULL) / kBlock;
                std::vector<uint64_t> boundary_next(nblk, 0ULL);
                for (size_t blk = 0ULL; blk < nblk; ++blk) {
                    const size_t hi = std::min<size_t>(shift_len, (blk + size_t{1}) * kBlock);
                    boundary_next[blk] = (hi < shift_len) ? dst[hi] : next_prev;
                }
                fib::common::parallel_steal(
                    nblk, 1ULL, num_threads_, [&](size_t b_lo, size_t b_hi) {
                        for (size_t blk = b_lo; blk < b_hi; ++blk) {
                            const size_t lo = blk * kBlock;
                            const size_t hi = std::min(shift_len, lo + kBlock);
                            for (size_t i = lo; i + 1ULL < hi; ++i) {
                                dst[i] = (dst[i] >> 2U) | (dst[i + 1ULL] << 62U);
                            }
                            dst[hi - 1ULL] =
                                (dst[hi - 1ULL] >> 2U) | (boundary_next[blk] << 62U);
                        }
                    });
            }
        }
        prev_word = next_prev;
        have_prev_word = true;
        if (run_sha) {
            sha_ready_words.store(std::min<size_t>(sub_hi - 1ULL, expected_limbs),
                                  std::memory_order_release);
        }
    };

    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 fused ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - prev_off));
            process_chunk(ring_host_ + slot * chunk_cap, prev_off, prev_n);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_p3 + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_dma_),
                "p3 fused d2h ring");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "p3 fused ring record");
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "p3 fused tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, out_words - word_off));
        process_chunk(ring_host_ + slot * chunk_cap, word_off, n_words);
    }

    const size_t tail_pos = static_cast<size_t>(out_words);
    if (tail_pos < n_sq_sum) {
        for (size_t i = tail_pos; i < n_sq_sum && sub_borrow != 0ULL; ++i) {
            const uint64_t cur = target_out[i];
            target_out[i] = cur - sub_borrow;
            sub_borrow = (cur < sub_borrow) ? 1ULL : 0ULL;
        }
        if (have_prev_word) {
            target_out[tail_pos - 1ULL] = (prev_word >> 2U) | (target_out[tail_pos] << 62U);
        }
        (void)parallel_shr2_inplace(target_out + tail_pos, n_sq_sum - tail_pos, num_threads_);
    } else if (have_prev_word && n_sq_sum > 0ULL) {
        target_out[n_sq_sum - 1ULL] = prev_word >> 2U;
    }

    const size_t final_len = fib::common::trim_limbs(target_out, n_sq_sum);
    hash_ctx.result_len = final_len;
    if (run_sha) {
        const uint64_t actual_bl = fib::common::fibc_bitlen(target_out, final_len);
        if (final_len == expected_limbs && actual_bl == hash_ctx.expected_bitlen) {
            sha_ready_words.store(expected_limbs, std::memory_order_release);
            if (sha_thr.joinable()) {
                sha_thr.join();
            }
            *hash_ctx.out_sha256 = std::move(sha_hex);
        } else {
            sha_abort.store(true, std::memory_order_release);
            if (sha_thr.joinable()) {
                sha_thr.join();
            }
            hash_ctx.out_sha256->clear();
        }
    }
}

void Pipeline3Stage::d2h_consume_with_h2d_overlap(
    const uint64_t* d_src, uint64_t d2h_words,
    const std::function<void(const uint64_t*, uint64_t, size_t)>& consume_chunk,
    const uint64_t* h2d_src, uint64_t h2d_words, uint64_t* d_h2d_dst) {
    const size_t chunk_cap = slot_words_;
    const size_t num_chunks = static_cast<size_t>((d2h_words + chunk_cap - 1ULL) / chunk_cap);
    const bool do_h2d = (h2d_src != nullptr && h2d_words > 0ULL && d_h2d_dst != nullptr &&
                         pinned_h2d_ != nullptr && h2d_slot_words_ > 0ULL);
    const size_t pf_chunk_cap = h2d_slot_words_;
    const size_t pf_num_chunks =
        do_h2d ? static_cast<size_t>((h2d_words + pf_chunk_cap - 1ULL) / pf_chunk_cap) : 0ULL;
    size_t pf_c = 0ULL;

    ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait ovl d2h");
    if (pf_num_chunks > 0ULL) {
        ck_cuda(cudaStreamWaitEvent(stream_h2d_, ev_cache_free_, 0U), "wait ovl h2d");
    }

    auto pump_h2d = [&]() {
        if (pf_c >= pf_num_chunks) {
            return;
        }
        const size_t slot = pf_c % kH2DPinSlots;
        if (pf_c >= kH2DPinSlots) {
            ck_cuda(cudaEventSynchronize(h2d_events_[slot]), "ovl h2d ring sync");
        }
        const uint64_t off = static_cast<uint64_t>(pf_c) * pf_chunk_cap;
        const size_t n_w = static_cast<size_t>(std::min<uint64_t>(pf_chunk_cap, h2d_words - off));
        uint64_t* pin_ptr = pinned_h2d_ + slot * pf_chunk_cap;
        parallel_copy_u64(pin_ptr, h2d_src + off, n_w, num_threads_);
        ck_cuda(cudaMemcpyAsync(d_h2d_dst + off, pin_ptr, n_w * sizeof(uint64_t),
                                cudaMemcpyHostToDevice, stream_h2d_),
                "ovl h2d async");
        ck_cuda(cudaEventRecord(h2d_events_[slot], stream_h2d_), "ovl h2d ev");
        ++pf_c;
    };

    pump_h2d();
    pump_h2d();

    for (size_t c = 0ULL; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        if (c >= ring_slots_) {
            const size_t done_c = c - ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "ovl d2h ring sync");
            const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
            const size_t prev_n =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, d2h_words - prev_off));
            consume_chunk(ring_host_ + slot * chunk_cap, prev_off, prev_n);
        }
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, d2h_words - word_off));
        ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_src + word_off,
                                n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost, stream_dma_),
                "ovl d2h copy");
        ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "ovl d2h ev");
        pump_h2d();
    }
    const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
    for (size_t c = tail_begin; c < num_chunks; ++c) {
        const size_t slot = c % ring_slots_;
        ck_cuda(cudaEventSynchronize(ring_events_[slot]), "ovl d2h tail sync");
        const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
        const size_t n_words =
            static_cast<size_t>(std::min<uint64_t>(chunk_cap, d2h_words - word_off));
        consume_chunk(ring_host_ + slot * chunk_cap, word_off, n_words);
        pump_h2d();
    }
    while (pf_c < pf_num_chunks) {
        pump_h2d();
    }
    if (pf_num_chunks > 0ULL) {
        const size_t pf_tail =
            (pf_num_chunks > kH2DPinSlots) ? (pf_num_chunks - kH2DPinSlots) : 0ULL;
        for (size_t c = pf_tail; c < pf_num_chunks; ++c) {
            ck_cuda(cudaEventSynchronize(h2d_events_[c % kH2DPinSlots]), "ovl h2d tail sync");
        }
    } else if (h2d_src != nullptr && h2d_words > 0ULL && d_h2d_dst != nullptr) {
        h2d_staged(h2d_src, h2d_words, d_h2d_dst, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev ovl fallback h2d");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                "wait ovl fallback h2d");
    }
}

void Pipeline3Stage::d2h_with_h2d_overlap(const uint64_t* d_src, uint64_t d2h_words,
                                          uint64_t* host_dst, const uint64_t* h2d_src,
                                          uint64_t h2d_words, uint64_t* d_h2d_dst) {
    d2h_consume_with_h2d_overlap(
        d_src, d2h_words,
        [&](const uint64_t* slot_ptr, uint64_t off, size_t n_w) {
            parallel_copy_u64(host_dst + off, slot_ptr, n_w, num_threads_);
        },
        h2d_src, h2d_words, d_h2d_dst);
}

void Pipeline3Stage::d2h_p3_garner_ripple(const uint64_t* d_p3, uint64_t out_words,
                                          fib::common::Aligned4KBuffer<uint64_t>& r1,
                                          fib::common::Aligned4KBuffer<uint64_t>& r2,
                                          bool release_r2, const uint64_t* next_prefetch,
                                          uint64_t next_prefetch_words, bool wait_cache_free_ev) {
    d2h_p3_garner_ripple_raw(d_p3, out_words, r1.data(), r2.data(), next_prefetch,
                             next_prefetch_words, wait_cache_free_ev, nullptr);
    if (release_r2) {
        r2.reset();
    }
}

size_t Pipeline3Stage::mul_direct(const uint64_t* a, uint64_t na, const uint64_t* b, uint64_t nb,
                                  fib::common::Aligned4KBuffer<uint64_t>& out_buf,
                                  const std::function<void()>& on_input_consumed,
                                  bool inject_tail_fault) {
    cancel_prefetch();
    const uint64_t out_words = na + nb;
    const uint64_t cap_words = out_words + 8ULL;
    const uint64_t n = fib::cuda3p::next_5smooth(out_words);
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    if (!acquire_two_buffers(n, b0, b1)) {
        throw PipelineAbortError(4, "mul_direct requires two GPU NTT buffers for nfft");
    }
    ctx_.configure(n, stream_compute_);

    fib::common::Aligned4KBuffer<uint64_t> local_r1;
    const bool reuse_out = (out_buf.size() >= cap_words && out_buf.data() != a && out_buf.data() != b);
    if (!reuse_out) {
        local_r1.allocate(cap_words, false);
    }
    fib::common::Aligned4KBuffer<uint64_t>& r1 = reuse_out ? out_buf : local_r1;
    std::memset(r1.data() + out_words, 0, 8ULL * sizeof(uint64_t));

    fib::common::Aligned4KBuffer<uint64_t> local_r2;
    const bool keep_r2 = reuse_ram_workspace_ && !on_input_consumed;
    if (keep_r2) {
        if (ws_r2_.size() < out_words) {
            ws_r2_.allocate(cap_words, false);
        }
    } else {
        local_r2.allocate(out_words, false);
    }
    fib::common::Aligned4KBuffer<uint64_t>& r2 = keep_r2 ? ws_r2_ : local_r2;

    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_), "zero d_flag mul");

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
        if (inject_tail_fault && j == 0 && out_words < n) {
            k_inject_tail_fault_bit<<<1, 1, 0, stream_compute_>>>(
                b0, std::max<uint64_t>(out_words, n - 13ULL));
        }
        if (out_words < n) {
            fib::cuda3p::launch_k_or_tail_nonzero(b0, out_words, n, d_flag_, stream_compute_);
        }
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev mul comp");
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait mul comp");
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
    if (out_words < n) {
        fib::cuda3p::launch_k_or_tail_nonzero(b0, out_words, n, d_flag_, stream_compute_);
    }
    ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                            stream_compute_),
            "d2h mul flag");

    d2h_p3_garner_ripple(b0, out_words, r1, r2, !keep_r2);
    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync mul flag");
    if (*h_flag_ != 0U) {
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (mul direct)");
    }
    const size_t trimmed = fib::common::trim_limbs(r1.data(), static_cast<size_t>(out_words));
    if (!reuse_out) {
        out_buf = std::move(local_r1);
    }
    return trimmed;
}

void Pipeline3Stage::mul_direct_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                       uint64_t nb, fib::common::DagVec& out) {
    mul_bigint_to_vec(a, na, b, nb, out);
}

void Pipeline3Stage::mul_karatsuba_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                          uint64_t nb, fib::common::DagVec& out) {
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
        fib::common::DagVec p1;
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
    fib::common::DagVec vec;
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

    // Prefer 2 direct squares ((a + b)^2 - |a - b|^2) >> 2 with full-duplex H2D prefetch
    // over 3-way Karatsuba whenever both operands fit in the single C(i) NTT buffer!
    const uint64_t sq_need = fib::cuda3p::next_5smooth(2ULL * (std::max(na, nb) + 1ULL));
    if (tier_ != fib::cuda3p::VRAMTier::CiiB && sq_need <= max_buf_words_) {
        const int cmp = fib::common::cmp_limbs(a, na, b, nb);
        const uint64_t* hi_p = (cmp >= 0) ? a : b;
        const size_t n_hi = static_cast<size_t>((cmp >= 0) ? na : nb);
        const uint64_t* lo_p = (cmp >= 0) ? b : a;
        const size_t n_lo = static_cast<size_t>((cmp >= 0) ? nb : na);

        fib::common::Aligned4KBuffer<uint64_t> sum_buf;
        const size_t n_sum = parallel_add_limbs_buf(a, na, b, nb, sum_buf, num_threads_);

        fib::common::Aligned4KBuffer<uint64_t> diff_buf(n_hi, false);
        if (n_hi > 0ULL) {
            parallel_copy_u64(diff_buf.data(), hi_p, n_hi, num_threads_);
            parallel_sub_inplace(diff_buf.data(), n_hi, lo_p, n_lo, num_threads_);
        }
        const size_t n_diff = fib::common::trim_limbs(diff_buf.data(), n_hi);
        if (on_input_consumed) {
            on_input_consumed();
        }

        fib::common::Aligned4KBuffer<uint64_t> sq_sum;
        const size_t n_sq_sum = square_bigint(sum_buf.data(), n_sum, sq_sum, nullptr,
                                              inject_tail_fault, diff_buf.data(), n_diff);
        sum_buf.reset();

        fib::common::Aligned4KBuffer<uint64_t> sq_diff;
        const size_t n_sq_diff = square_bigint(diff_buf.data(), n_diff, sq_diff, nullptr, false);
        diff_buf.reset();

        parallel_sub_inplace(sq_sum.data(), n_sq_sum, sq_diff.data(), n_sq_diff, num_threads_);
        sq_diff.reset();
        const size_t len = parallel_shr2_inplace(sq_sum.data(), n_sq_sum, num_threads_);
        out_buf = std::move(sq_sum);
        return len;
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
    const size_t len = parallel_shr2_inplace(sq_sum.data(), n_sq_sum, num_threads_);
    out_buf = std::move(sq_sum);
    return len;
}

void Pipeline3Stage::mul_bigint_to_vec(const uint64_t* a, uint64_t na, const uint64_t* b,
                                       uint64_t nb, fib::common::DagVec& out, uint64_t target_n,
                                       uint64_t expected_bitlen, std::string* out_sha256) {
    if (out_sha256 != nullptr) {
        out_sha256->clear();
    }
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
        square_bigint_to_vec(a, na, out);
        return;
    }
    const uint64_t n_direct = fib::cuda3p::next_5smooth(na + nb);
    enable_dag_cache_buffers();
    const uint64_t two_cap = max_two_buffer_words();
    if (n_direct <= two_cap) {
        fib::common::Aligned4KBuffer<uint64_t> buf;
        const size_t len = mul_direct(a, na, b, nb, buf, nullptr, false);
        fib::common::fast_resize_u64_vec(out, len);
        parallel_copy_u64(out.data(), buf.data(), len, num_threads_);
        return;
    }
    const uint64_t sq_need = fib::cuda3p::next_5smooth(2ULL * (std::max(na, nb) + 1ULL));
    const bool alias_ab = (!out.empty() && (out.data() == a || out.data() == b));
    if (!alias_ab && tier_ != fib::cuda3p::VRAMTier::CiiB && tier_ != fib::cuda3p::VRAMTier::Ciii &&
        sq_need <= max_buf_words_) {
        // Compute ((a + b)^2 - |a - b|^2) >> 2 writing (a + b)^2 directly into zero-init DagVec `out`
        // (0.02 ms mmap THP resize!), overlapping |a - b| computation behind p1 NTT of (a + b)^2,
        // full-duplex H2D prefetch of |a - b|, and fused streaming Garner + sub + shr2 + SHA-NI!
        fib::common::Aligned4KBuffer<uint64_t> sum_buf;
        const size_t n_sum = parallel_add_limbs_buf(a, static_cast<size_t>(na), b,
                                                    static_cast<size_t>(nb), sum_buf, num_threads_);

        fib::common::Aligned4KBuffer<uint64_t> diff_buf;
        size_t n_diff = 0ULL;
        auto compute_diff_cb = [&](const uint64_t*& pf_ptr, uint64_t& pf_w) {
            const int cmp =
                fib::common::cmp_limbs(a, static_cast<size_t>(na), b, static_cast<size_t>(nb));
            const uint64_t* hi_p = (cmp >= 0) ? a : b;
            const size_t n_hi = static_cast<size_t>((cmp >= 0) ? na : nb);
            const uint64_t* lo_p = (cmp >= 0) ? b : a;
            const size_t n_lo = static_cast<size_t>((cmp >= 0) ? nb : na);
            diff_buf.allocate(std::max<size_t>(n_hi, size_t{1}), false);
            if (n_hi > 0ULL) {
                parallel_copy_u64(diff_buf.data(), hi_p, n_hi, num_threads_);
                parallel_sub_inplace(diff_buf.data(), n_hi, lo_p, n_lo, num_threads_);
                n_diff = fib::common::trim_limbs(diff_buf.data(), n_hi);
            } else {
                diff_buf[0] = 0ULL;
                n_diff = 0ULL;
            }
            pf_ptr = diff_buf.data();
            pf_w = static_cast<uint64_t>(n_diff);
        };

        fib::common::fast_resize_u64_vec(out, static_cast<size_t>(2ULL * n_sum));
        const size_t n_sq_sum = square_direct_raw(
            sum_buf.data(), n_sum, out.data(), [&]() { sum_buf.reset(); }, false, nullptr, 0ULL,
            nullptr, nullptr, /*touch_r1_during_ntt=*/true, compute_diff_cb);

        if (n_diff >= 1048576ULL && n_sq_sum > 0ULL) {
            fib::common::Aligned4KBuffer<uint64_t> r1_diff(2ULL * n_diff + 8ULL, false);
            std::memset(r1_diff.data() + 2ULL * n_diff, 0, 8ULL * sizeof(uint64_t));
            SubShr2HashCtx hctx{};
            hctx.target_out = out.data();
            hctx.n_sq_sum = n_sq_sum;
            hctx.target_n = target_n;
            hctx.expected_bitlen = expected_bitlen;
            hctx.out_sha256 = out_sha256;
            const size_t len = square_direct_raw(
                diff_buf.data(), n_diff, r1_diff.data(), [&]() { diff_buf.reset(); }, false,
                nullptr, 0ULL, nullptr, &hctx, /*touch_r1_during_ntt=*/true);
            r1_diff.reset();
            out.resize(len);
            return;
        }

        fib::common::Aligned4KBuffer<uint64_t> sq_diff;
        const size_t n_sq_diff = square_bigint(diff_buf.data(), n_diff, sq_diff, nullptr, false);
        diff_buf.reset();

        parallel_sub_inplace(out.data(), n_sq_sum, sq_diff.data(), n_sq_diff, num_threads_);
        sq_diff.reset();
        const size_t len = parallel_shr2_inplace(out.data(), n_sq_sum, num_threads_);
        out.resize(len);
        return;
    }
    if (two_cap >= 32ULL) {
        mul_karatsuba_to_vec(a, na, b, nb, out);
        return;
    }
    fib::common::Aligned4KBuffer<uint64_t> buf;
    const size_t len = mul_bigint(a, na, b, nb, buf, nullptr, false);
    fib::common::fast_resize_u64_vec(out, len);
    parallel_copy_u64(out.data(), buf.data(), len, num_threads_);
}

void Pipeline3Stage::sqr_and_mul_cached(const uint64_t* a, uint64_t na, const uint64_t* b,
                                          uint64_t nb, fib::common::DagVec& out_aa,
                                          fib::common::DagVec& out_ab,
                                          fib::common::LocalFFTCacheStats* stats) {
    cancel_prefetch();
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
    uint64_t* b2 = nullptr;
    VramOperandArena arena{};
    arena.ptr[0] = d_in_cache_;
    arena.cap[0] = cache_words_;
    if (d_buf_b_ != nullptr && 2ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_b_;
        b2 = d_buf_a_ + nfft;
        arena.ptr[1] = d_buf_a_ + 2ULL * nfft;
        arena.cap[1] = max_buf_words_ - 2ULL * nfft;
    } else if (d_buf_b_ == nullptr && d_buf_a_ != nullptr && 3ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_a_ + nfft;
        b2 = d_buf_a_ + 2ULL * nfft;
        arena.ptr[1] = d_buf_a_ + 3ULL * nfft;
        arena.cap[1] = max_buf_words_ - 3ULL * nfft;
    } else if (d_buf_b_ != nullptr && nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_b_;
        if (max_buf_words_ > nfft) {
            arena.ptr[1] = d_buf_a_ + nfft;
            arena.cap[1] = max_buf_words_ - nfft;
        }
    } else if (d_buf_a_ != nullptr && 2ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_a_ + nfft;
        arena.ptr[1] = d_buf_a_ + 2ULL * nfft;
        arena.cap[1] = max_buf_words_ - 2ULL * nfft;
    }
    const bool alias = (!out_aa.empty() && (out_aa.data() == a || out_aa.data() == b)) ||
                       (!out_ab.empty() && (out_ab.data() == a || out_ab.data() == b));
    if (b0 == nullptr || nb == 0ULL || alias) {
        square_bigint_to_vec(a, na, out_aa);
        mul_bigint_to_vec(a, na, b, nb, out_ab);
        return;
    }

    // Fast path: 100% GPU Garner for both a^2 and a*b (shares fwd(a), 3x less D2H, 0 r2 RAM!).
    {
        const size_t scr_bytes = fib::cuda3p::gpu_garner_scratch_bytes(std::max(w_aa, w_ab));
        const uint64_t scr_words = static_cast<uint64_t>((scr_bytes + 7ULL) / 8ULL);
        VramArena3 g_arena{};
        g_arena.ptr[0] = d_buf_a_;
        g_arena.cap[0] = (d_buf_a_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[1] = d_buf_b_;
        g_arena.cap[1] = (d_buf_b_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[2] = d_in_cache_;
        g_arena.cap[2] = (d_in_cache_ != nullptr) ? cache_words_ : 0ULL;

        uint64_t* gb0 = g_arena.alloc(nfft);
        uint64_t* gb1 = g_arena.alloc(nfft);
        uint64_t* d_aa0 = g_arena.alloc(w_aa);
        uint64_t* d_aa1 = g_arena.alloc(w_aa);
        uint64_t* d_ab0 = g_arena.alloc(w_ab);
        uint64_t* d_ab1 = g_arena.alloc(w_ab);
        uint64_t* g_ca = g_arena.alloc(na);
        uint64_t* g_cb = g_arena.alloc(nb);
        uint64_t* g_scr = g_arena.alloc(scr_words);
        if (gb0 != nullptr && gb1 != nullptr && d_aa0 != nullptr && d_aa1 != nullptr &&
            d_ab0 != nullptr && d_ab1 != nullptr && g_ca != nullptr && g_cb != nullptr &&
            g_scr != nullptr) {
            ctx_.configure(nfft, stream_compute_);
            ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_),
                    "zero d_flag sqrmul gar");
            h2d_staged(a, na, g_ca, stream_dma_);
            h2d_staged(b, nb, g_cb, stream_dma_);
            ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sqrmul gar h2d");
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                    "wait sqrmul gar h2d");

            for (int j = 0; j < 3; ++j) {
                ck_cuda(cudaMemcpyAsync(gb1, g_ca, static_cast<size_t>(na * sizeof(uint64_t)),
                                        cudaMemcpyDeviceToDevice, stream_compute_),
                        "d2d sqrmul gar a");
                launch_reduce_and_zero_inplace(j, gb1, na, nfft, stream_compute_);
                ctx_.forward(j, gb1, false, stream_compute_);
                if (stats != nullptr) {
                    ++stats->forward_transforms;
                }

                // 1) a^2 keeping gb1 = fwd(a)
                ck_cuda(cudaMemcpyAsync(gb0, gb1, nfft * sizeof(uint64_t), cudaMemcpyDeviceToDevice,
                                        stream_compute_),
                        "d2d sqrmul gar fwd(a)");
                ctx_.mul_pointwise(j, gb0, gb1, stream_compute_);
                ctx_.inverse(j, gb0, false, stream_compute_);
                if (stats != nullptr) {
                    ++stats->inverse_transforms;
                }
                if (w_aa < nfft) {
                    fib::cuda3p::launch_k_or_tail_nonzero(gb0, w_aa, nfft, d_flag_, stream_compute_);
                }
                if (j == 0) {
                    ck_cuda(cudaMemcpyAsync(d_aa0, gb0, static_cast<size_t>(w_aa * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sqrmul gar aa0");
                } else if (j == 1) {
                    ck_cuda(cudaMemcpyAsync(d_aa1, gb0, static_cast<size_t>(w_aa * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sqrmul gar aa1");
                } else {
                    fib::cuda3p::launch_gpu_garner_64to64(d_aa0, d_aa1, gb0, w_aa, d_aa0, g_scr,
                                                          scr_bytes, stream_compute_);
                    ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_),
                            "ev sqrmul gar aa done");
                }

                // 2) a * b reusing gb1 = fwd(a)
                if (stats != nullptr) {
                    ++stats->cache_hits;
                }
                ck_cuda(cudaMemcpyAsync(gb0, g_cb, static_cast<size_t>(nb * sizeof(uint64_t)),
                                        cudaMemcpyDeviceToDevice, stream_compute_),
                        "d2d sqrmul gar b");
                launch_reduce_and_zero_inplace(j, gb0, nb, nfft, stream_compute_);
                ctx_.forward(j, gb0, false, stream_compute_);
                if (stats != nullptr) {
                    ++stats->forward_transforms;
                }
                ctx_.mul_pointwise(j, gb0, gb1, stream_compute_);
                ctx_.inverse(j, gb0, false, stream_compute_);
                if (stats != nullptr) {
                    ++stats->inverse_transforms;
                }
                if (w_ab < nfft) {
                    fib::cuda3p::launch_k_or_tail_nonzero(gb0, w_ab, nfft, d_flag_, stream_compute_);
                }
                if (j == 0) {
                    ck_cuda(cudaMemcpyAsync(d_ab0, gb0, static_cast<size_t>(w_ab * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sqrmul gar ab0");
                } else if (j == 1) {
                    ck_cuda(cudaMemcpyAsync(d_ab1, gb0, static_cast<size_t>(w_ab * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d sqrmul gar ab1");
                } else {
                    fib::cuda3p::launch_gpu_garner_64to64(d_ab0, d_ab1, gb0, w_ab, d_ab0, g_scr,
                                                          scr_bytes, stream_compute_);
                }
            }
            ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                    stream_compute_),
                    "d2h flag sqrmul gar");
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev sqrmul gar done");

            // Resize & pre-fault host outputs while GPU runs all 3 primes + Garner, then overlap
            // D2H(a^2) with j=2 NTT+Garner of a*b!
            fib::common::fast_resize_u64_vec(out_aa, static_cast<size_t>(w_aa));
            parallel_touch_pages(out_aa.data(), static_cast<size_t>(w_aa), num_threads_);
            fib::common::fast_resize_u64_vec(out_ab, static_cast<size_t>(w_ab));
            parallel_touch_pages(out_ab.data(), static_cast<size_t>(w_ab), num_threads_);
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[0], 0U),
                    "wait sqrmul gar aa d2h");
            d2h_to_buffer_staged(d_aa0, w_aa, out_aa.data(), stream_dma_);
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U),
                    "wait sqrmul gar ab d2h");
            d2h_to_buffer_staged(d_ab0, w_ab, out_ab.data(), stream_dma_);

            ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag sqrmul gar");
            if (*h_flag_ != 0U) {
                last_tail_zero_ok_ = false;
                throw PipelineAbortError(
                    3, "verification failed: k_check_tail_zero dirty (sqr_and_mul gpu-garner)");
            }
            out_aa.resize(fib::common::trim_limbs(out_aa.data(), static_cast<size_t>(w_aa)));
            out_ab.resize(fib::common::trim_limbs(out_ab.data(), static_cast<size_t>(w_ab)));
            return;
        }
    }

    uint64_t* d_ca = arena.alloc(na);
    uint64_t* d_cb = arena.alloc(nb);

    ctx_.configure(nfft, stream_compute_);
    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_), "zero d_flag sqrmul");

    fib::common::fast_resize_u64_vec(out_aa, static_cast<size_t>(w_aa));
    fib::common::fast_resize_u64_vec(out_ab, static_cast<size_t>(w_ab));
    fib::common::Aligned4KBuffer<uint64_t> local_r2_pool;
    uint64_t* r2_base = ensure_ws_r2_words(w_aa + w_ab, local_r2_pool);
    uint64_t* r2_aa_ptr = r2_base;
    uint64_t* r2_ab_ptr = r2_base + w_aa;

    auto load_op = [&](int j, const uint64_t* h_ptr, uint64_t len, uint64_t* d_cache,
                       uint64_t* d_dst) {
        if (j > 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_dst, d_cache, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d cached op sqrmul");
            return;
        }
        h2d_staged(h_ptr, len, d_dst, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev sqrmul op");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait sqrmul op");
        if (j == 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_cache, d_dst, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d store cache sqrmul");
        }
    };

    if (b2 != nullptr) {
        // 3-slot overlapped pipeline: s_keep holds fwd(a), s_io[0]/s_io[1] ping-pong D2H || NTT!
        uint64_t* s_keep = b0;
        uint64_t* s_io[2] = {b1, b2};
        struct PendingD2H {
            bool active = false;
            int ev_slot = 0;
            int prime_j = 0;
            const uint64_t* d_buf = nullptr;
            uint64_t words = 0ULL;
            uint64_t* r1_ptr = nullptr;
            uint64_t* r2_ptr = nullptr;
        };
        PendingD2H pend{};
        auto drain_pending = [&]() {
            if (!pend.active) {
                return;
            }
            if (pend.prime_j < 2) {
                ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[pend.ev_slot], 0U),
                        "wait sqrmul 3s d2h");
                d2h_to_buffer_staged(pend.d_buf, pend.words,
                                     (pend.prime_j == 0) ? pend.r1_ptr : pend.r2_ptr, stream_dma_);
            } else {
                d2h_p3_garner_ripple_raw(pend.d_buf, pend.words, pend.r1_ptr, pend.r2_ptr, nullptr,
                                         0ULL, false, ev_slot_comp_done_[pend.ev_slot]);
            }
            pend.active = false;
        };

        for (int j = 0; j < 3; ++j) {
            // 1) a^2 -> s_io[0] (s_keep = fwd(a))
            load_op(j, a, na, d_ca, s_keep);
            launch_reduce_and_zero_inplace(j, s_keep, na, nfft, stream_compute_);
            ctx_.forward(j, s_keep, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }
            ck_cuda(cudaMemcpyAsync(s_io[0], s_keep, nfft * sizeof(uint64_t),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d fwd(a) 3s");
            ctx_.mul_pointwise(j, s_io[0], s_keep, stream_compute_);
            ctx_.inverse(j, s_io[0], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            if (w_aa < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[0], w_aa, nfft, d_flag_, stream_compute_);
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev sqrmul 3s aa");
            drain_pending();
            pend = {true, 0, j, s_io[0], w_aa, out_aa.data(), r2_aa_ptr};

            // 2) a * b -> s_io[1] (reuses s_keep = fwd(a), overlaps D2H(a^2)!)
            if (stats != nullptr) {
                ++stats->cache_hits;
            }
            load_op(j, b, nb, d_cb, s_io[1]);
            launch_reduce_and_zero_inplace(j, s_io[1], nb, nfft, stream_compute_);
            ctx_.forward(j, s_io[1], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }
            ctx_.mul_pointwise(j, s_io[1], s_keep, stream_compute_);
            ctx_.inverse(j, s_io[1], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            if (w_ab < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[1], w_ab, nfft, d_flag_, stream_compute_);
            }
            if (j == 2) {
                ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                        stream_compute_),
                        "d2h flag sqrmul 3s");
                ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev flag sqrmul 3s");
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[1], stream_compute_), "ev sqrmul 3s ab");
            drain_pending();
            pend = {true, 1, j, s_io[1], w_ab, out_ab.data(), r2_ab_ptr};
        }
        drain_pending();
    } else {
        auto finish_out = [&](int j, bool save_p01, uint64_t* d_res, uint64_t words,
                              uint64_t* r1_ptr, uint64_t* r2_ptr) {
            if (words < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(d_res, words, nfft, d_flag_, stream_compute_);
            }
            if (save_p01) {
                ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev sqrmul d2h");
                ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait sqrmul d2h");
                d2h_to_buffer_staged(d_res, words, (j == 0) ? r1_ptr : r2_ptr, stream_dma_);
            } else {
                d2h_p3_garner_ripple_raw(d_res, words, r1_ptr, r2_ptr);
            }
        };

        auto run_prime = [&](int j, bool save_p01) {
            load_op(j, a, na, d_ca, b1);
            launch_reduce_and_zero_inplace(j, b1, na, nfft, stream_compute_);
            ctx_.forward(j, b1, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }

            ck_cuda(cudaMemcpyAsync(b0, b1, nfft * sizeof(uint64_t), cudaMemcpyDeviceToDevice,
                                    stream_compute_),
                    "d2d fwd(a)");
            ctx_.mul_pointwise(j, b0, b1, stream_compute_);
            ctx_.inverse(j, b0, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            finish_out(j, save_p01, b0, w_aa, out_aa.data(), r2_aa_ptr);

            if (stats != nullptr) {
                ++stats->cache_hits;
            }
            load_op(j, b, nb, d_cb, b0);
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
            if (!save_p01) {
                if (w_ab < nfft) {
                    fib::cuda3p::launch_k_or_tail_nonzero(b0, w_ab, nfft, d_flag_, stream_compute_);
                }
                ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                        stream_compute_),
                        "d2h flag sqrmul");
                d2h_p3_garner_ripple_raw(b0, w_ab, out_ab.data(), r2_ab_ptr);
            } else {
                finish_out(j, save_p01, b0, w_ab, out_ab.data(), r2_ab_ptr);
            }
        };

        run_prime(0, true);
        run_prime(1, true);
        run_prime(2, false);
    }

    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag sqrmul");
    if (*h_flag_ != 0U) {
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (sqr_and_mul)");
    }

    out_aa.resize(fib::common::trim_limbs(out_aa.data(), static_cast<size_t>(w_aa)));
    out_ab.resize(fib::common::trim_limbs(out_ab.data(), static_cast<size_t>(w_ab)));
}

void Pipeline3Stage::mul_pair_const_shift_cached(const uint64_t* a1, uint64_t na1,
                                                 const uint64_t* a2, uint64_t na2,
                                                 const uint64_t* base_b, uint64_t nbase,
                                                 uint64_t shift_c, bool second_gets_shift,
                                                 fib::common::DagVec& out1,
                                                 fib::common::DagVec& out2,
                                                 fib::common::LocalFFTCacheStats* stats) {
    cancel_prefetch();
    na1 = fib::common::trim_limbs(a1, static_cast<size_t>(na1));
    na2 = fib::common::trim_limbs(a2, static_cast<size_t>(na2));
    nbase = fib::common::trim_limbs(base_b, static_cast<size_t>(nbase));
    const uint64_t w1 = na1 + nbase + 1ULL;
    const uint64_t w2 = na2 + nbase + 1ULL;
    const uint64_t nfft = fib::cuda3p::next_5smooth(std::max(w1, w2));
    enable_dag_cache_buffers();
    uint64_t* b0 = nullptr;
    uint64_t* b1 = nullptr;
    VramOperandArena arena{};
    arena.ptr[0] = d_in_cache_;
    arena.cap[0] = cache_words_;
    if (d_buf_b_ != nullptr && nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_b_;
        if (max_buf_words_ > nfft) {
            arena.ptr[1] = d_buf_a_ + nfft;
            arena.cap[1] = max_buf_words_ - nfft;
        }
    } else if (d_buf_a_ != nullptr && 2ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_a_ + nfft;
        arena.ptr[1] = d_buf_a_ + 2ULL * nfft;
        arena.cap[1] = max_buf_words_ - 2ULL * nfft;
    }
    const bool alias =
        (!out1.empty() && (out1.data() == a1 || out1.data() == a2 || out1.data() == base_b)) ||
        (!out2.empty() && (out2.data() == a1 || out2.data() == a2 || out2.data() == base_b));
    if (b0 == nullptr || na1 == 0ULL || na2 == 0ULL || nbase == 0ULL || alias) {
        fib::common::DagVec shifted(base_b, base_b + nbase);
        fib::common::add_u64_inplace_vec(shifted, shift_c);
        mul_bigint_to_vec(a1, na1, second_gets_shift ? base_b : shifted.data(),
                          second_gets_shift ? nbase : shifted.size(), out1);
        mul_bigint_to_vec(a2, na2, second_gets_shift ? shifted.data() : base_b,
                          second_gets_shift ? shifted.size() : nbase, out2);
        return;
    }

    const uint64_t* unsh_a = second_gets_shift ? a1 : a2;
    const uint64_t unsh_na = second_gets_shift ? na1 : na2;
    const uint64_t unsh_w = second_gets_shift ? w1 : w2;
    const uint64_t* sh_a = second_gets_shift ? a2 : a1;
    const uint64_t sh_na = second_gets_shift ? na2 : na1;
    const uint64_t sh_w = second_gets_shift ? w2 : w1;

    uint64_t* d_cbase = arena.alloc(nbase);
    uint64_t* d_cunsh = arena.alloc(unsh_na);
    uint64_t* d_csh = arena.alloc(sh_na);

    ctx_.configure(nfft, stream_compute_);
    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_), "zero d_flag shift");

    fib::common::fast_resize_u64_vec(out1, static_cast<size_t>(w1));
    fib::common::fast_resize_u64_vec(out2, static_cast<size_t>(w2));
    fib::common::Aligned4KBuffer<uint64_t> local_r2_pool;
    uint64_t* r2_base = ensure_ws_r2_words(w1 + w2, local_r2_pool);
    uint64_t* unsh_r1 = second_gets_shift ? out1.data() : out2.data();
    uint64_t* unsh_r2 = second_gets_shift ? r2_base : (r2_base + w1);
    uint64_t* sh_r1 = second_gets_shift ? out2.data() : out1.data();
    uint64_t* sh_r2 = second_gets_shift ? (r2_base + w1) : r2_base;

    auto load_op = [&](int j, const uint64_t* h_ptr, uint64_t len, uint64_t* d_cache,
                       uint64_t* d_dst) {
        if (j > 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_dst, d_cache, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d cached op shift");
            return;
        }
        h2d_staged(h_ptr, len, d_dst, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev shift op");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait shift op");
        if (j == 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_cache, d_dst, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d store cache shift");
        }
    };

    auto finish_out = [&](int j, bool save_p01, uint64_t* d_res, uint64_t words, uint64_t* r1_ptr,
                          uint64_t* r2_ptr) {
        if (words < nfft) {
            fib::cuda3p::launch_k_or_tail_nonzero(d_res, words, nfft, d_flag_, stream_compute_);
        }
        if (save_p01) {
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev shift d2h");
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait shift d2h");
            d2h_to_buffer_staged(d_res, words, (j == 0) ? r1_ptr : r2_ptr, stream_dma_);
        } else {
            d2h_p3_garner_ripple_raw(d_res, words, r1_ptr, r2_ptr);
        }
    };

    auto run_prime = [&](int j, bool save_p01) {
        load_op(j, base_b, nbase, d_cbase, b1);
        launch_reduce_and_zero_inplace(j, b1, nbase, nfft, stream_compute_);
        ctx_.forward(j, b1, false, stream_compute_);
        if (stats != nullptr) {
            ++stats->forward_transforms;
        }

        // Unshifted operand
        load_op(j, unsh_a, unsh_na, d_cunsh, b0);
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
        finish_out(j, save_p01, b0, unsh_w, unsh_r1, unsh_r2);

        // Frequency-domain shift b1 += to_domain(shift_c) (0 second forward transform!)
        launch_add_scalar_domain_inplace(j, b1, nfft, shift_c, stream_compute_);
        if (stats != nullptr) {
            ++stats->cache_hits;
        }
        load_op(j, sh_a, sh_na, d_csh, b0);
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
        if (!save_p01) {
            if (sh_w < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(b0, sh_w, nfft, d_flag_, stream_compute_);
            }
            ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                    stream_compute_),
                    "d2h flag shift");
            d2h_p3_garner_ripple_raw(b0, sh_w, sh_r1, sh_r2);
        } else {
            finish_out(j, save_p01, b0, sh_w, sh_r1, sh_r2);
        }
    };

    run_prime(0, true);
    run_prime(1, true);
    run_prime(2, false);

    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag shift");
    if (*h_flag_ != 0U) {
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (shift)");
    }

    out1.resize(fib::common::trim_limbs(out1.data(), static_cast<size_t>(w1)));
    out2.resize(fib::common::trim_limbs(out2.data(), static_cast<size_t>(w2)));
}

void Pipeline3Stage::quintuple_batch_4muls_cached(
    const uint64_t* f, size_t nf, const uint64_t* l, size_t nl, const uint64_t* p_lo_f,
    size_t np_lo_f, const uint64_t* p_hi_f, size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
    fib::common::DagVec& out_f_plo, fib::common::DagVec& out_f_phi,
    fib::common::DagVec& out_l_plo, fib::common::DagVec& out_l_phi,
    fib::common::LocalFFTCacheStats* stats) {
    cancel_prefetch();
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
    uint64_t* b2 = nullptr;
    VramOperandArena arena{};
    arena.ptr[0] = d_in_cache_;
    arena.cap[0] = cache_words_;
    if (d_buf_b_ != nullptr && 2ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_b_;
        b2 = d_buf_a_ + nfft;
        arena.ptr[1] = d_buf_a_ + 2ULL * nfft;
        arena.cap[1] = max_buf_words_ - 2ULL * nfft;
    } else if (d_buf_b_ == nullptr && d_buf_a_ != nullptr && 3ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_a_ + nfft;
        b2 = d_buf_a_ + 2ULL * nfft;
        arena.ptr[1] = d_buf_a_ + 3ULL * nfft;
        arena.cap[1] = max_buf_words_ - 3ULL * nfft;
    } else if (d_buf_b_ != nullptr && nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_b_;
        if (max_buf_words_ > nfft) {
            arena.ptr[1] = d_buf_a_ + nfft;
            arena.cap[1] = max_buf_words_ - nfft;
        }
    } else if (d_buf_a_ != nullptr && 2ULL * nfft <= max_buf_words_) {
        b0 = d_buf_a_;
        b1 = d_buf_a_ + nfft;
        arena.ptr[1] = d_buf_a_ + 2ULL * nfft;
        arena.cap[1] = max_buf_words_ - 2ULL * nfft;
    }
    if (b0 == nullptr || nf == 0ULL || nl == 0ULL || np_lo_f == 0ULL || np_hi_f == 0ULL ||
        np_lo_l == 0ULL) {
        mul_bigint_to_vec(f, nf, p_lo_f, np_lo_f, out_f_plo);
        mul_bigint_to_vec(f, nf, p_hi_f, np_hi_f, out_f_phi);
        mul_bigint_to_vec(l, nl, p_lo_l, np_lo_l, out_l_plo);
        mul_bigint_to_vec(l, nl, p_hi_f, np_hi_f, out_l_phi);
        return;
    }

    // Fast path for multi-GiB quintuple steps (e.g. 10B -> 50B): 100% GPU Garner per product
    // cuts PCIe D2H by 3x (31.3 GiB -> 10.4 GiB), eliminates 9.7 GiB r2 RAM, caches operands
    // across consecutive products, and overlaps host vector THP allocation with GPU compute!
    if (max_w >= 16777216ULL) {
        const size_t scr_bytes = fib::cuda3p::gpu_garner_scratch_bytes(max_w);
        const uint64_t scr_words = static_cast<uint64_t>((scr_bytes + 7ULL) / 8ULL);
        VramArena3 g_arena{};
        g_arena.ptr[0] = d_buf_a_;
        g_arena.cap[0] = (d_buf_a_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[1] = d_buf_b_;
        g_arena.cap[1] = (d_buf_b_ != nullptr) ? max_buf_words_ : 0ULL;
        g_arena.ptr[2] = d_in_cache_;
        g_arena.cap[2] = (d_in_cache_ != nullptr) ? cache_words_ : 0ULL;

        uint64_t* gb0 = g_arena.alloc(nfft);
        uint64_t* gb1 = g_arena.alloc(nfft);
        uint64_t* gr0 = g_arena.alloc(max_w);
        uint64_t* gr1 = g_arena.alloc(max_w);
        uint64_t* gscr = g_arena.alloc(scr_words);
        uint64_t* gc_fl = g_arena.alloc(std::max<uint64_t>(nf, nl));
        uint64_t* gc_p = g_arena.alloc(std::max({np_lo_f, np_hi_f, np_lo_l}));
        if (gb0 != nullptr && gb1 != nullptr && gr0 != nullptr && gr1 != nullptr &&
            gscr != nullptr && gc_fl != nullptr && gc_p != nullptr) {
            ctx_.configure(nfft, stream_compute_);
            ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_),
                    "zero d_flag quint gar");

            auto run_one_mul = [&](const uint64_t* h_a, uint64_t la, bool a_cached, uint64_t* d_ca,
                                   const uint64_t* h_b, uint64_t lb, bool b_cached, uint64_t* d_cb,
                                   uint64_t w_out, fib::common::DagVec& out_vec, bool last_prod,
                                   const uint64_t* next_h2d_src, uint64_t next_h2d_words,
                                   uint64_t* next_h2d_dst) {
                if (!a_cached) {
                    h2d_staged(h_a, la, d_ca, stream_dma_);
                }
                if (!b_cached) {
                    h2d_staged(h_b, lb, d_cb, stream_dma_);
                }
                if (!a_cached || !b_cached) {
                    ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev quint gar h2d");
                    ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                            "wait quint gar h2d");
                }
                for (int j = 0; j < 3; ++j) {
                    ck_cuda(cudaMemcpyAsync(gb0, d_ca, static_cast<size_t>(la * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d quint gar a");
                    ck_cuda(cudaMemcpyAsync(gb1, d_cb, static_cast<size_t>(lb * sizeof(uint64_t)),
                                            cudaMemcpyDeviceToDevice, stream_compute_),
                            "d2d quint gar b");
                    if (j == 2 && next_h2d_src != nullptr) {
                        ck_cuda(cudaEventRecord(ev_cache_free_, stream_compute_),
                                "ev quint cache free");
                    }
                    launch_reduce_and_zero_inplace(j, gb0, la, nfft, stream_compute_);
                    ctx_.forward(j, gb0, false, stream_compute_);

                    launch_reduce_and_zero_inplace(j, gb1, lb, nfft, stream_compute_);
                    ctx_.forward(j, gb1, false, stream_compute_);

                    ctx_.mul_pointwise(j, gb0, gb1, stream_compute_);
                    ctx_.inverse(j, gb0, false, stream_compute_);
                    if (stats != nullptr) {
                        stats->forward_transforms += 2ULL;
                        stats->inverse_transforms += 1ULL;
                    }
                    if (w_out < nfft) {
                        fib::cuda3p::launch_k_or_tail_nonzero(gb0, w_out, nfft, d_flag_,
                                                              stream_compute_);
                    }
                    if (j == 0) {
                        ck_cuda(cudaMemcpyAsync(gr0, gb0,
                                                static_cast<size_t>(w_out * sizeof(uint64_t)),
                                                cudaMemcpyDeviceToDevice, stream_compute_),
                                "d2d quint gar r0");
                    } else if (j == 1) {
                        ck_cuda(cudaMemcpyAsync(gr1, gb0,
                                                static_cast<size_t>(w_out * sizeof(uint64_t)),
                                                cudaMemcpyDeviceToDevice, stream_compute_),
                                "d2d quint gar r1");
                    }
                }
                fib::cuda3p::launch_gpu_garner_64to64(gr0, gr1, gb0, w_out, gr0, gscr, scr_bytes,
                                                      stream_compute_);
                if (last_prod) {
                    ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t),
                                            cudaMemcpyDeviceToHost, stream_compute_),
                            "d2h flag quint gar");
                }
                ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev quint gar done");

                fib::common::fast_resize_u64_vec(out_vec, static_cast<size_t>(w_out));
                d2h_with_h2d_overlap(gr0, w_out, out_vec.data(), next_h2d_src, next_h2d_words,
                                     next_h2d_dst);
                out_vec.resize(fib::common::trim_limbs(out_vec.data(), static_cast<size_t>(w_out)));
            };

            run_one_mul(f, nf, false, gc_fl, p_lo_f, np_lo_f, false, gc_p, w_flo, out_f_plo, false,
                        p_hi_f, np_hi_f, gc_p);
            run_one_mul(f, nf, true, gc_fl, p_hi_f, np_hi_f, true, gc_p, w_fhi, out_f_phi, false,
                        l, nl, gc_fl);
            run_one_mul(l, nl, true, gc_fl, p_hi_f, np_hi_f, true, gc_p, w_lhi, out_l_phi, false,
                        p_lo_l, np_lo_l, gc_p);
            run_one_mul(l, nl, true, gc_fl, p_lo_l, np_lo_l, true, gc_p, w_llo, out_l_plo, true,
                        nullptr, 0ULL, nullptr);

            ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag quint gar");
            if (*h_flag_ != 0U) {
                last_tail_zero_ok_ = false;
                throw PipelineAbortError(
                    3, "verification failed: k_check_tail_zero dirty (quintuple gpu-garner)");
            }
            return;
        }
    }

    // Cache all 5 operands in VRAM (d_in_cache_ + unused tail of d_buf_a_) -> 0 re-H2D on j=1,2!
    uint64_t* d_cf = arena.alloc(nf);
    uint64_t* d_cl = arena.alloc(nl);
    uint64_t* d_cplof = arena.alloc(np_lo_f);
    uint64_t* d_cphif = arena.alloc(np_hi_f);
    uint64_t* d_cplol = arena.alloc(np_lo_l);

    ctx_.configure(nfft, stream_compute_);
    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_), "zero d_flag quint");

    // Write p0/Garner outputs directly into out_* (0 extra 10.4 GiB r1 buffers, 0 copy!).
    fib::common::fast_resize_u64_vec(out_f_plo, static_cast<size_t>(w_flo));
    fib::common::fast_resize_u64_vec(out_f_phi, static_cast<size_t>(w_fhi));
    fib::common::fast_resize_u64_vec(out_l_plo, static_cast<size_t>(w_llo));
    fib::common::fast_resize_u64_vec(out_l_phi, static_cast<size_t>(w_lhi));

    const uint64_t total_r2 = w_flo + w_fhi + w_llo + w_lhi;
    fib::common::Aligned4KBuffer<uint64_t> local_r2_pool;
    uint64_t* r2_base = ensure_ws_r2_words(total_r2, local_r2_pool);
    uint64_t* r2_flo = r2_base;
    uint64_t* r2_fhi = r2_flo + w_flo;
    uint64_t* r2_llo = r2_fhi + w_fhi;
    uint64_t* r2_lhi = r2_llo + w_llo;

    auto load_op = [&](int j, const uint64_t* h_ptr, uint64_t len, uint64_t* d_cache,
                       uint64_t* d_dst) {
        if (j > 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_dst, d_cache, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d cached op quint");
            return;
        }
        h2d_staged(h_ptr, len, d_dst, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev quint op");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait quint op");
        if (j == 0 && d_cache != nullptr) {
            ck_cuda(cudaMemcpyAsync(d_cache, d_dst, static_cast<size_t>(len * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d store cache quint");
        }
    };

    if (b2 != nullptr) {
        // 3-slot overlapped D2H || NTT across all 4 products and across primes j=0..2!
        uint64_t* s_keep = b0;
        uint64_t* s_io[2] = {b1, b2};
        struct PendingD2H {
            bool active = false;
            int ev_slot = 0;
            int prime_j = 0;
            const uint64_t* d_buf = nullptr;
            uint64_t words = 0ULL;
            uint64_t* r1_ptr = nullptr;
            uint64_t* r2_ptr = nullptr;
        };
        PendingD2H pend{};
        auto drain_pending = [&]() {
            if (!pend.active) {
                return;
            }
            if (pend.prime_j < 2) {
                ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[pend.ev_slot], 0U),
                        "wait quint 3s d2h");
                d2h_to_buffer_staged(pend.d_buf, pend.words,
                                     (pend.prime_j == 0) ? pend.r1_ptr : pend.r2_ptr, stream_dma_);
            } else {
                d2h_p3_garner_ripple_raw(pend.d_buf, pend.words, pend.r1_ptr, pend.r2_ptr, nullptr,
                                         0ULL, false, ev_slot_comp_done_[pend.ev_slot]);
            }
            pend.active = false;
        };

        for (int j = 0; j < 3; ++j) {
            // Prod 0: F * P_lo_F -> s_io[0], keeping s_keep = fwd(F)
            load_op(j, f, nf, d_cf, s_keep);
            launch_reduce_and_zero_inplace(j, s_keep, nf, nfft, stream_compute_);
            ctx_.forward(j, s_keep, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }
            load_op(j, p_lo_f, np_lo_f, d_cplof, s_io[0]);
            launch_reduce_and_zero_inplace(j, s_io[0], np_lo_f, nfft, stream_compute_);
            ctx_.forward(j, s_io[0], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }
            ctx_.mul_pointwise(j, s_io[0], s_keep, stream_compute_);
            ctx_.inverse(j, s_io[0], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            if (w_flo < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[0], w_flo, nfft, d_flag_, stream_compute_);
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev quint 3s p0");
            drain_pending();
            pend = {true, 0, j, s_io[0], w_flo, out_f_plo.data(), r2_flo};

            // Prod 1: F * P_hi_F -> s_keep then swap(s_keep, s_io[1]) so s_keep = fwd(P_hi_F)
            load_op(j, p_hi_f, np_hi_f, d_cphif, s_io[1]);
            launch_reduce_and_zero_inplace(j, s_io[1], np_hi_f, nfft, stream_compute_);
            ctx_.forward(j, s_io[1], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
                ++stats->cache_hits;
            }
            ctx_.mul_pointwise(j, s_keep, s_io[1], stream_compute_);
            ctx_.inverse(j, s_keep, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            std::swap(s_keep, s_io[1]);
            if (w_fhi < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[1], w_fhi, nfft, d_flag_, stream_compute_);
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[1], stream_compute_), "ev quint 3s p1");
            drain_pending();
            pend = {true, 1, j, s_io[1], w_fhi, out_f_phi.data(), r2_fhi};

            // Prod 2: L * P_hi_F -> s_keep then swap(s_keep, s_io[0]) so s_keep = fwd(L)
            load_op(j, l, nl, d_cl, s_io[0]);
            launch_reduce_and_zero_inplace(j, s_io[0], nl, nfft, stream_compute_);
            ctx_.forward(j, s_io[0], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
                ++stats->cache_hits;
            }
            ctx_.mul_pointwise(j, s_keep, s_io[0], stream_compute_);
            ctx_.inverse(j, s_keep, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            std::swap(s_keep, s_io[0]);
            if (w_lhi < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[0], w_lhi, nfft, d_flag_, stream_compute_);
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev quint 3s p2");
            drain_pending();
            pend = {true, 0, j, s_io[0], w_lhi, out_l_phi.data(), r2_lhi};

            // Prod 3: L * P_lo_L -> s_io[1] (reuses s_keep = fwd(L))
            if (stats != nullptr) {
                ++stats->cache_hits;
            }
            load_op(j, p_lo_l, np_lo_l, d_cplol, s_io[1]);
            launch_reduce_and_zero_inplace(j, s_io[1], np_lo_l, nfft, stream_compute_);
            ctx_.forward(j, s_io[1], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }
            ctx_.mul_pointwise(j, s_io[1], s_keep, stream_compute_);
            ctx_.inverse(j, s_io[1], false, stream_compute_);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
            if (w_llo < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(s_io[1], w_llo, nfft, d_flag_, stream_compute_);
            }
            if (j == 2) {
                ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                        stream_compute_),
                        "d2h flag quint 3s");
                ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev flag quint 3s");
            }
            ck_cuda(cudaEventRecord(ev_slot_comp_done_[1], stream_compute_), "ev quint 3s p3");
            drain_pending();
            pend = {true, 1, j, s_io[1], w_llo, out_l_plo.data(), r2_llo};
        }
        drain_pending();
    } else {
        auto finish_out = [&](int j, bool save_p01, uint64_t* d_res, uint64_t words,
                              uint64_t* r1_ptr, uint64_t* r2_ptr, bool record_flag = false) {
            if (words < nfft) {
                fib::cuda3p::launch_k_or_tail_nonzero(d_res, words, nfft, d_flag_, stream_compute_);
            }
            if (record_flag) {
                ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                        stream_compute_),
                        "d2h flag quint");
            }
            if (save_p01) {
                ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev quint d2h");
                ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U), "wait quint d2h");
                d2h_to_buffer_staged(d_res, words, (j == 0) ? r1_ptr : r2_ptr, stream_dma_);
            } else {
                d2h_p3_garner_ripple_raw(d_res, words, r1_ptr, r2_ptr);
            }
        };

        auto run_prime = [&](int j, bool save_p01) {
            load_op(j, f, nf, d_cf, b1);
            launch_reduce_and_zero_inplace(j, b1, nf, nfft, stream_compute_);
            ctx_.forward(j, b1, false, stream_compute_);
            if (stats != nullptr) {
                ++stats->forward_transforms;
            }

            load_op(j, p_lo_f, np_lo_f, d_cplof, b0);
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
            finish_out(j, save_p01, b0, w_flo, out_f_plo.data(), r2_flo);

            load_op(j, p_hi_f, np_hi_f, d_cphif, b0);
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
            finish_out(j, save_p01, b1, w_fhi, out_f_phi.data(), r2_fhi);

            load_op(j, l, nl, d_cl, b1);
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
            finish_out(j, save_p01, b0, w_lhi, out_l_phi.data(), r2_lhi);

            if (stats != nullptr) {
                ++stats->cache_hits;
            }
            load_op(j, p_lo_l, np_lo_l, d_cplol, b0);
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
            finish_out(j, save_p01, b0, w_llo, out_l_plo.data(), r2_llo, /*record_flag=*/!save_p01);
        };

        run_prime(0, true);
        run_prime(1, true);
        run_prime(2, false);
    }

    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag quint");
    if (*h_flag_ != 0U) {
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(3, "verification failed: k_check_tail_zero dirty (quintuple batch)");
    }

    out_f_plo.resize(fib::common::trim_limbs(out_f_plo.data(), static_cast<size_t>(w_flo)));
    out_f_phi.resize(fib::common::trim_limbs(out_f_phi.data(), static_cast<size_t>(w_fhi)));
    out_l_plo.resize(fib::common::trim_limbs(out_l_plo.data(), static_cast<size_t>(w_llo)));
    out_l_phi.resize(fib::common::trim_limbs(out_l_phi.data(), static_cast<size_t>(w_lhi)));
}

bool Pipeline3Stage::quintuple_assemble_direct_cuda(
    const uint64_t* f, size_t nf, const uint64_t* l, size_t nl, const uint64_t* p_lo_f,
    size_t np_lo_f, const uint64_t* p_hi_f, size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
    size_t m_limbs, int borrow, bool k_even, fib::common::DagVec& out_f, fib::common::DagVec& out_l,
    uint64_t target_n, uint64_t expected_bitlen, std::string* out_sha256,
    fib::common::LocalFFTCacheStats* stats) {
    if (!initialized_ || tier_ == fib::cuda3p::VRAMTier::Ciii ||
        tier_ == fib::cuda3p::VRAMTier::CiiB) {
        return false;
    }
    nf = fib::common::trim_limbs(f, nf);
    nl = fib::common::trim_limbs(l, nl);
    np_lo_f = fib::common::trim_limbs(p_lo_f, np_lo_f);
    np_hi_f = fib::common::trim_limbs(p_hi_f, np_hi_f);
    np_lo_l = fib::common::trim_limbs(p_lo_l, np_lo_l);
    if (nf == 0ULL || nl == 0ULL || np_lo_f == 0ULL || np_hi_f == 0ULL || np_lo_l == 0ULL) {
        return false;
    }
    const bool alias =
        (!out_f.empty() && (out_f.data() == f || out_f.data() == l || out_f.data() == p_lo_f ||
                            out_f.data() == p_hi_f || out_f.data() == p_lo_l)) ||
        (!out_l.empty() && (out_l.data() == f || out_l.data() == l || out_l.data() == p_lo_f ||
                            out_l.data() == p_hi_f || out_l.data() == p_lo_l));
    if (alias) {
        return false;
    }

    const uint64_t w_flo = static_cast<uint64_t>(nf + np_lo_f);
    const uint64_t w_fhi = static_cast<uint64_t>(nf + np_hi_f);
    const uint64_t w_llo = static_cast<uint64_t>(nl + np_lo_l);
    const uint64_t w_lhi = static_cast<uint64_t>(nl + np_hi_f);
    const uint64_t max_w = std::max({w_flo, w_fhi, w_llo, w_lhi, uint64_t(1)});
    if (max_w < 16777216ULL) {
        return false;
    }
    const uint64_t nfft = fib::cuda3p::next_5smooth(max_w);
    enable_dag_cache_buffers();

    const size_t scr_bytes = fib::cuda3p::gpu_garner_scratch_bytes(max_w);
    const uint64_t scr_words = static_cast<uint64_t>((scr_bytes + 7ULL) / 8ULL);
    VramArena3 g_arena{};
    g_arena.ptr[0] = d_buf_a_;
    g_arena.cap[0] = (d_buf_a_ != nullptr) ? max_buf_words_ : 0ULL;
    g_arena.ptr[1] = d_buf_b_;
    g_arena.cap[1] = (d_buf_b_ != nullptr) ? max_buf_words_ : 0ULL;
    g_arena.ptr[2] = d_in_cache_;
    g_arena.cap[2] = (d_in_cache_ != nullptr) ? cache_words_ : 0ULL;

    uint64_t* gb0 = g_arena.alloc(nfft);
    uint64_t* gb1 = g_arena.alloc(nfft);
    uint64_t* gr[2] = {g_arena.alloc(max_w), g_arena.alloc(max_w)};
    uint64_t* gscr = g_arena.alloc(scr_words);
    if (gb0 == nullptr || gb1 == nullptr || gr[0] == nullptr || gr[1] == nullptr ||
        gscr == nullptr) {
        return false;
    }
    // Optional VRAM operand caches: keep 100% GPU Garner even when VRAM is tight (0 VRAM cliff!),
    // and enable full double-buffered ping-pong GPU || D2H overlap when gc_p0 & gc_p1 both fit.
    uint64_t* gc_fl = g_arena.alloc(std::max<uint64_t>(nf, nl));
    const uint64_t max_p_words = std::max<uint64_t>({np_lo_f, np_hi_f, np_lo_l});
    uint64_t* gc_p0 = g_arena.alloc(max_p_words);
    uint64_t* gc_p1 = (gc_fl != nullptr && gc_p0 != nullptr) ? g_arena.alloc(max_p_words) : nullptr;

    cancel_prefetch();
    ctx_.configure(nfft, stream_compute_);
    ck_cuda(cudaMemsetAsync(d_flag_, 0, sizeof(uint32_t), stream_compute_),
            "zero d_flag quint direct");

    auto queue_prime_j = [&](int j, const uint64_t* h_a, uint64_t la, uint64_t* d_ca,
                             const uint64_t* h_b, uint64_t lb, uint64_t* d_cb, uint64_t w_out,
                             uint64_t* d_dst_r, bool record_cache_free_on_j2) {
        if (d_ca == nullptr || d_cb == nullptr) {
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev qdir wait gb free");
            ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_compute_to_dma_, 0U),
                    "wait qdir gb free");
        }
        if (d_ca != nullptr) {
            ck_cuda(cudaMemcpyAsync(gb0, d_ca, static_cast<size_t>(la * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d qdir a");
        } else {
            h2d_staged(h_a, la, gb0, stream_dma_);
            ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev qdir stream a");
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                    "wait qdir stream a");
        }
        if (d_cb != nullptr) {
            ck_cuda(cudaMemcpyAsync(gb1, d_cb, static_cast<size_t>(lb * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d qdir b");
        } else {
            h2d_staged(h_b, lb, gb1, stream_dma_);
            ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev qdir stream b");
            ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                    "wait qdir stream b");
        }
        if (j == 2 && record_cache_free_on_j2) {
            ck_cuda(cudaEventRecord(ev_cache_free_, stream_compute_), "ev qdir cache free");
        }
        launch_reduce_and_zero_inplace(j, gb0, la, nfft, stream_compute_);
        ctx_.forward(j, gb0, false, stream_compute_);

        launch_reduce_and_zero_inplace(j, gb1, lb, nfft, stream_compute_);
        ctx_.forward(j, gb1, false, stream_compute_);

        ctx_.mul_pointwise(j, gb0, gb1, stream_compute_);
        ctx_.inverse(j, gb0, false, stream_compute_);
        if (stats != nullptr) {
            stats->forward_transforms += 2ULL;
            stats->inverse_transforms += 1ULL;
        }
        if (w_out < nfft) {
            fib::cuda3p::launch_k_or_tail_nonzero(gb0, w_out, nfft, d_flag_, stream_compute_);
        }
        if (j < 2) {
            ck_cuda(cudaMemcpyAsync(d_dst_r, gb0, static_cast<size_t>(w_out * sizeof(uint64_t)),
                                    cudaMemcpyDeviceToDevice, stream_compute_),
                    "d2d qdir r");
        }
    };

    auto d2h_consume_staged = [&](const uint64_t* d_src, uint64_t words, cudaEvent_t ready_ev,
                                  const auto& consume_fn) {
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ready_ev, 0U), "wait qdir pp d2h");
        const size_t chunk_cap = slot_words_;
        const size_t num_chunks = static_cast<size_t>((words + chunk_cap - 1ULL) / chunk_cap);
        for (size_t c = 0ULL; c < num_chunks; ++c) {
            const size_t slot = c % ring_slots_;
            if (c >= ring_slots_) {
                const size_t done_c = c - ring_slots_;
                ck_cuda(cudaEventSynchronize(ring_events_[slot]), "qdir pp ring sync");
                const uint64_t prev_off = static_cast<uint64_t>(done_c) * chunk_cap;
                const size_t prev_n =
                    static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - prev_off));
                consume_fn(ring_host_ + slot * chunk_cap, prev_off, prev_n);
            }
            const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
            const size_t n_words =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
            ck_cuda(cudaMemcpyAsync(ring_host_ + slot * chunk_cap, d_src + word_off,
                                    n_words * sizeof(uint64_t), cudaMemcpyDeviceToHost,
                                    stream_dma_),
                    "qdir pp d2h copy");
            ck_cuda(cudaEventRecord(ring_events_[slot], stream_dma_), "qdir pp d2h ev");
        }
        const size_t tail_begin = (num_chunks > ring_slots_) ? (num_chunks - ring_slots_) : 0ULL;
        for (size_t c = tail_begin; c < num_chunks; ++c) {
            const size_t slot = c % ring_slots_;
            ck_cuda(cudaEventSynchronize(ring_events_[slot]), "qdir pp tail sync");
            const uint64_t word_off = static_cast<uint64_t>(c) * chunk_cap;
            const size_t n_words =
                static_cast<size_t>(std::min<uint64_t>(chunk_cap, words - word_off));
            consume_fn(ring_host_ + slot * chunk_cap, word_off, n_words);
        }
    };

    const size_t f_cap =
        std::max<size_t>(static_cast<size_t>(w_flo), m_limbs + static_cast<size_t>(w_fhi)) +
        size_t{2};
    const size_t l_cap =
        std::max<size_t>(static_cast<size_t>(w_llo),
                         m_limbs + static_cast<size_t>(w_lhi) + size_t{1}) +
        size_t{2};

    std::thread sha_thr;
    struct ThrJoinGuard {
        std::thread& t;
        ~ThrJoinGuard() {
            if (t.joinable()) {
                t.join();
            }
        }
    } sha_guard{sha_thr};

    const auto launch_sha_if_target = [&]() {
        if (out_sha256 != nullptr && target_n > 0ULL && expected_bitlen > 0ULL &&
            out_f.size() >= 1048576ULL) {
            const uint64_t bl = fib::common::fibc_bitlen(out_f.data(), out_f.size());
            if (bl == expected_bitlen) {
                sha_thr = std::thread([&out_f, out_sha256, target_n, bl]() {
                    *out_sha256 =
                        fib::common::sha256_fibc_frame_hex(target_n, out_f.data(), out_f.size(), bl);
                });
            }
        }
    };

    const auto apply_borrow_out_l = [&]() {
        if (borrow == 1) {
            if (k_even) {
                parallel_sub_inplace(out_l.data() + m_limbs, l_cap - m_limbs, l, nl, num_threads_);
            } else {
                uint64_t b_carry = 0ULL;
                parallel_add_slice_inplace(out_l.data() + m_limbs, l, nl, b_carry, num_threads_);
                for (size_t pos = m_limbs + nl; b_carry != 0ULL && pos < l_cap; ++pos) {
                    const uint64_t cur = out_l[pos];
                    out_l[pos] = cur + b_carry;
                    b_carry = (out_l[pos] < cur) ? 1ULL : 0ULL;
                }
            }
        }
    };

    if (gc_fl != nullptr && gc_p0 != nullptr && gc_p1 != nullptr) {
        // Full ping-pong pipeline: gr[0]/gr[1] alternate Garner outputs while gc_p0/gc_p1
        // double-buffer polynomial H2D so next product j=0 overlaps previous product D2H+CPU add!
        h2d_staged(f, nf, gc_fl, stream_dma_);
        h2d_staged(p_lo_f, np_lo_f, gc_p0, stream_dma_);
        ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev qdir pp init");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U), "wait qdir pp init");

        // Prod 0 (F * P_lo_F -> gr[0])
        queue_prime_j(0, f, nf, gc_fl, p_lo_f, np_lo_f, gc_p0, w_flo, gr[0], false);
        queue_prime_j(1, f, nf, gc_fl, p_lo_f, np_lo_f, gc_p0, w_flo, gr[1], false);
        queue_prime_j(2, f, nf, gc_fl, p_lo_f, np_lo_f, gc_p0, w_flo, nullptr, false);
        fib::cuda3p::launch_gpu_garner_64to64(gr[0], gr[1], gb0, w_flo, gr[0], gscr, scr_bytes,
                                              stream_compute_);
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev qdir pp p0");

        // Overlap H2D(P_hi_F -> gc_p1) + out_f allocation/touch with Prod 0, then queue Prod 1 j=0!
        h2d_staged_on_h2d_stream(p_hi_f, np_hi_f, gc_p1, false);
        fib::common::fast_resize_u64_vec(out_f, f_cap);
        parallel_touch_pages(out_f.data(), static_cast<size_t>(w_flo), num_threads_);
        parallel_zero_u64(out_f.data() + w_flo, f_cap - static_cast<size_t>(w_flo), num_threads_);
        queue_prime_j(0, f, nf, gc_fl, p_hi_f, np_hi_f, gc_p1, w_fhi, gr[1], false);

        // Drain Prod 0 gr[0] -> out_f[0..w_flo) in parallel with Prod 1 j=0!
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[0], 0U), "wait qdir pp p0 d2h");
        d2h_to_buffer_staged(gr[0], w_flo, out_f.data(), stream_dma_);

        // Prod 1 j=1,2 + Garner -> gr[1] (gr[0] is now completely drained!)
        queue_prime_j(1, f, nf, gc_fl, p_hi_f, np_hi_f, gc_p1, w_fhi, gr[0], false);
        queue_prime_j(2, f, nf, gc_fl, p_hi_f, np_hi_f, gc_p1, w_fhi, nullptr, true);
        fib::cuda3p::launch_gpu_garner_64to64(gr[1], gr[0], gb0, w_fhi, gr[1], gscr, scr_bytes,
                                              stream_compute_);
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[1], stream_compute_), "ev qdir pp p1");

        // Overlap H2D(L -> gc_fl) behind Prod 1 j=2 + Garner, then queue Prod 2 j=0!
        h2d_staged_on_h2d_stream(l, nl, gc_fl, true);
        queue_prime_j(0, l, nl, gc_fl, p_hi_f, np_hi_f, gc_p1, w_lhi, gr[0], false);

        // Drain Prod 1 gr[1] -> add into out_f[m_limbs..) in parallel with Prod 2 j=0!
        uint64_t f_carry = 0ULL;
        d2h_consume_staged(gr[1], w_fhi, ev_slot_comp_done_[1],
                           [&](const uint64_t* slot_ptr, uint64_t off, size_t n_w) {
                               parallel_add_slice_inplace(
                                   out_f.data() + m_limbs + static_cast<size_t>(off), slot_ptr,
                                   n_w, f_carry, num_threads_);
                           });
        for (size_t pos = m_limbs + static_cast<size_t>(w_fhi); f_carry != 0ULL && pos < f_cap;
             ++pos) {
            const uint64_t cur = out_f[pos];
            out_f[pos] = cur + f_carry;
            f_carry = (out_f[pos] < cur) ? 1ULL : 0ULL;
        }
        out_f.resize(fib::common::trim_limbs(out_f.data(), f_cap));
        launch_sha_if_target();

        // Prod 2 j=1,2 + Garner -> gr[0] (gr[1] is now completely drained!)
        queue_prime_j(1, l, nl, gc_fl, p_hi_f, np_hi_f, gc_p1, w_lhi, gr[1], false);
        queue_prime_j(2, l, nl, gc_fl, p_hi_f, np_hi_f, gc_p1, w_lhi, nullptr, false);
        fib::cuda3p::launch_gpu_garner_64to64(gr[0], gr[1], gb0, w_lhi, gr[0], gscr, scr_bytes,
                                              stream_compute_);
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[0], stream_compute_), "ev qdir pp p2");

        // Overlap H2D(P_lo_L -> gc_p0) + out_l allocation/touch with Prod 2, then queue Prod 3 j=0!
        h2d_staged_on_h2d_stream(p_lo_l, np_lo_l, gc_p0, false);
        fib::common::fast_resize_u64_vec(out_l, l_cap);
        parallel_touch_pages(out_l.data() + m_limbs, static_cast<size_t>(w_lhi), num_threads_);
        parallel_zero_u64(out_l.data() + m_limbs + w_lhi,
                          l_cap - (m_limbs + static_cast<size_t>(w_lhi)), num_threads_);
        if (static_cast<size_t>(w_llo) < m_limbs) {
            parallel_zero_u64(out_l.data() + w_llo, m_limbs - static_cast<size_t>(w_llo),
                              num_threads_);
        }
        queue_prime_j(0, l, nl, gc_fl, p_lo_l, np_lo_l, gc_p0, w_llo, gr[1], false);

        // Drain Prod 2 gr[0] -> out_l[m_limbs..) + borrow adjust in parallel with Prod 3 j=0!
        ck_cuda(cudaStreamWaitEvent(stream_dma_, ev_slot_comp_done_[0], 0U), "wait qdir pp p2 d2h");
        d2h_to_buffer_staged(gr[0], w_lhi, out_l.data() + m_limbs, stream_dma_);
        apply_borrow_out_l();

        // Prod 3 j=1,2 + Garner -> gr[1] + flag D2H (gr[0] is now completely drained!)
        queue_prime_j(1, l, nl, gc_fl, p_lo_l, np_lo_l, gc_p0, w_llo, gr[0], false);
        queue_prime_j(2, l, nl, gc_fl, p_lo_l, np_lo_l, gc_p0, w_llo, nullptr, false);
        fib::cuda3p::launch_gpu_garner_64to64(gr[1], gr[0], gb0, w_llo, gr[1], gscr, scr_bytes,
                                              stream_compute_);
        ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                stream_compute_),
                "d2h flag qdir pp");
        ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev qdir pp p3");

        parallel_touch_pages(out_l.data(), std::min<size_t>(static_cast<size_t>(w_llo), m_limbs),
                             num_threads_);
        uint64_t l_carry = 0ULL;
        d2h_consume_staged(
            gr[1], w_llo, ev_compute_to_dma_,
            [&](const uint64_t* slot_ptr, uint64_t off, size_t n_w) {
                const size_t s_lo = static_cast<size_t>(off);
                const size_t s_hi = s_lo + n_w;
                if (s_hi <= m_limbs) {
                    parallel_copy_u64(out_l.data() + s_lo, slot_ptr, n_w, num_threads_);
                } else if (s_lo >= m_limbs) {
                    parallel_add_slice_inplace(out_l.data() + s_lo, slot_ptr, n_w, l_carry,
                                               num_threads_);
                } else {
                    const size_t lo_n = m_limbs - s_lo;
                    parallel_copy_u64(out_l.data() + s_lo, slot_ptr, lo_n, num_threads_);
                    parallel_add_slice_inplace(out_l.data() + m_limbs, slot_ptr + lo_n,
                                               n_w - lo_n, l_carry, num_threads_);
                }
            });
        for (size_t pos = static_cast<size_t>(w_llo); l_carry != 0ULL && pos < l_cap; ++pos) {
            const uint64_t cur = out_l[pos];
            out_l[pos] = cur + l_carry;
            l_carry = (out_l[pos] < cur) ? 1ULL : 0ULL;
        }
        out_l.resize(fib::common::trim_limbs(out_l.data(), l_cap));
    } else {
        // Low-VRAM resilient path (gc_p1 == nullptr, or gc_p0/gc_fl == nullptr):
        // Keeps 100% GPU Garner (3x less D2H, 0 r2 RAM, 0 temp vectors) down to 11.0 GiB VRAM!
        auto queue_gpu_mul_resilient = [&](const uint64_t* h_a, uint64_t la, bool a_cached,
                                           uint64_t* d_ca, const uint64_t* h_b, uint64_t lb,
                                           bool b_cached, uint64_t* d_cb, uint64_t w_out,
                                           bool last_prod, bool record_cache_free) {
            const bool upload_a = (d_ca != nullptr && !a_cached);
            const bool upload_b = (d_cb != nullptr && !b_cached);
            if (upload_a) {
                h2d_staged(h_a, la, d_ca, stream_dma_);
            }
            if (upload_b) {
                h2d_staged(h_b, lb, d_cb, stream_dma_);
            }
            if (upload_a || upload_b) {
                ck_cuda(cudaEventRecord(ev_dma_to_compute_, stream_dma_), "ev qdir h2d");
                ck_cuda(cudaStreamWaitEvent(stream_compute_, ev_dma_to_compute_, 0U),
                        "wait qdir h2d");
            }
            queue_prime_j(0, h_a, la, d_ca, h_b, lb, d_cb, w_out, gr[0], false);
            queue_prime_j(1, h_a, la, d_ca, h_b, lb, d_cb, w_out, gr[1], false);
            queue_prime_j(2, h_a, la, d_ca, h_b, lb, d_cb, w_out, nullptr, record_cache_free);
            fib::cuda3p::launch_gpu_garner_64to64(gr[0], gr[1], gb0, w_out, gr[0], gscr, scr_bytes,
                                                  stream_compute_);
            if (last_prod) {
                ck_cuda(cudaMemcpyAsync(h_flag_, d_flag_, sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                        stream_compute_),
                        "d2h flag qdir");
            }
            ck_cuda(cudaEventRecord(ev_compute_to_dma_, stream_compute_), "ev qdir done");
        };

        // Prod 0: a_lo = F * P_lo_F
        queue_gpu_mul_resilient(f, nf, false, gc_fl, p_lo_f, np_lo_f, false, gc_p0, w_flo, false,
                                gc_p0 != nullptr);
        fib::common::fast_resize_u64_vec(out_f, f_cap);
        parallel_touch_pages(out_f.data(), static_cast<size_t>(w_flo), num_threads_);
        parallel_zero_u64(out_f.data() + w_flo, f_cap - static_cast<size_t>(w_flo), num_threads_);
        d2h_with_h2d_overlap(gr[0], w_flo, out_f.data(), (gc_p0 != nullptr) ? p_hi_f : nullptr,
                             (gc_p0 != nullptr) ? np_hi_f : 0ULL, gc_p0);

        // Prod 1: a_hi = F * P_hi_F
        queue_gpu_mul_resilient(f, nf, gc_fl != nullptr, gc_fl, p_hi_f, np_hi_f, gc_p0 != nullptr,
                                gc_p0, w_fhi, false, gc_fl != nullptr);
        uint64_t f_carry = 0ULL;
        d2h_consume_with_h2d_overlap(
            gr[0], w_fhi,
            [&](const uint64_t* slot_ptr, uint64_t off, size_t n_w) {
                parallel_add_slice_inplace(out_f.data() + m_limbs + static_cast<size_t>(off),
                                           slot_ptr, n_w, f_carry, num_threads_);
            },
            (gc_fl != nullptr) ? l : nullptr, (gc_fl != nullptr) ? nl : 0ULL, gc_fl);
        for (size_t pos = m_limbs + static_cast<size_t>(w_fhi); f_carry != 0ULL && pos < f_cap;
             ++pos) {
            const uint64_t cur = out_f[pos];
            out_f[pos] = cur + f_carry;
            f_carry = (out_f[pos] < cur) ? 1ULL : 0ULL;
        }
        out_f.resize(fib::common::trim_limbs(out_f.data(), f_cap));
        launch_sha_if_target();

        // Prod 2: b_hi = L * P_hi_F
        queue_gpu_mul_resilient(l, nl, gc_fl != nullptr, gc_fl, p_hi_f, np_hi_f, gc_p0 != nullptr,
                                gc_p0, w_lhi, false, gc_p0 != nullptr);
        fib::common::fast_resize_u64_vec(out_l, l_cap);
        parallel_touch_pages(out_l.data() + m_limbs, static_cast<size_t>(w_lhi), num_threads_);
        parallel_zero_u64(out_l.data() + m_limbs + w_lhi,
                          l_cap - (m_limbs + static_cast<size_t>(w_lhi)), num_threads_);
        if (static_cast<size_t>(w_llo) < m_limbs) {
            parallel_zero_u64(out_l.data() + w_llo, m_limbs - static_cast<size_t>(w_llo),
                              num_threads_);
        }
        d2h_with_h2d_overlap(gr[0], w_lhi, out_l.data() + m_limbs,
                             (gc_p0 != nullptr) ? p_lo_l : nullptr,
                             (gc_p0 != nullptr) ? np_lo_l : 0ULL, gc_p0);
        apply_borrow_out_l();

        // Prod 3: b_lo = L * P_lo_L
        queue_gpu_mul_resilient(l, nl, gc_fl != nullptr, gc_fl, p_lo_l, np_lo_l, gc_p0 != nullptr,
                                gc_p0, w_llo, true, false);
        parallel_touch_pages(out_l.data(), std::min<size_t>(static_cast<size_t>(w_llo), m_limbs),
                             num_threads_);
        uint64_t l_carry = 0ULL;
        d2h_consume_with_h2d_overlap(
            gr[0], w_llo,
            [&](const uint64_t* slot_ptr, uint64_t off, size_t n_w) {
                const size_t s_lo = static_cast<size_t>(off);
                const size_t s_hi = s_lo + n_w;
                if (s_hi <= m_limbs) {
                    parallel_copy_u64(out_l.data() + s_lo, slot_ptr, n_w, num_threads_);
                } else if (s_lo >= m_limbs) {
                    parallel_add_slice_inplace(out_l.data() + s_lo, slot_ptr, n_w, l_carry,
                                               num_threads_);
                } else {
                    const size_t lo_n = m_limbs - s_lo;
                    parallel_copy_u64(out_l.data() + s_lo, slot_ptr, lo_n, num_threads_);
                    parallel_add_slice_inplace(out_l.data() + m_limbs, slot_ptr + lo_n,
                                               n_w - lo_n, l_carry, num_threads_);
                }
            },
            nullptr, 0ULL, nullptr);
        for (size_t pos = static_cast<size_t>(w_llo); l_carry != 0ULL && pos < l_cap; ++pos) {
            const uint64_t cur = out_l[pos];
            out_l[pos] = cur + l_carry;
            l_carry = (out_l[pos] < cur) ? 1ULL : 0ULL;
        }
        out_l.resize(fib::common::trim_limbs(out_l.data(), l_cap));
    }

    ck_cuda(cudaEventSynchronize(ev_compute_to_dma_), "sync flag qdir");
    if (sha_thr.joinable()) {
        sha_thr.join();
    }
    if (*h_flag_ != 0U) {
        last_tail_zero_ok_ = false;
        throw PipelineAbortError(
            3, "verification failed: k_check_tail_zero dirty (quintuple direct)");
    }
    return true;
}

bool Pipeline3Stage::reduce_pair_mod8_gpu(const uint64_t* a, size_t na, const uint64_t* b,
                                          size_t nb, const std::array<uint64_t, 8>& primes,
                                          std::array<uint64_t, 8>& out_a,
                                          std::array<uint64_t, 8>& out_b) {
    out_a.fill(0ULL);
    out_b.fill(0ULL);
    if (!initialized_ || tier_ == fib::cuda3p::VRAMTier::Ciii || d_buf_a_ == nullptr ||
        pinned_h2d_ == nullptr || ring_host_ == nullptr || ring_slots_ < 3ULL) {
        return false;
    }
    const size_t max_n = std::max(na, nb);
    if (max_n == 0ULL) {
        return true;
    }
    for (size_t p = 0ULL; p < 8ULL; ++p) {
        if (primes[p] < 3ULL || (primes[p] & 1ULL) == 0ULL) {
            return false;
        }
    }

    constexpr uint64_t kChunkElems = fib::cuda3p::kChallenge8ChunkElems;
    constexpr uint64_t kMetaWords = fib::cuda3p::kChallenge8MetaWords;
    uint64_t slice_words = std::min<uint64_t>({static_cast<uint64_t>(h2d_slot_words_),
                                               static_cast<uint64_t>(slot_words_), 8388608ULL});
    slice_words = (slice_words / kChunkElems) * kChunkElems;
    auto calc_dev_words = [&](uint64_t sw) noexcept -> uint64_t {
        const uint64_t chunks = sw / kChunkElems;
        const uint64_t p_slot = ((16ULL * chunks) + 31ULL) & ~31ULL;
        return kMetaWords + 2ULL * p_slot + 4ULL * sw;
    };
    while (slice_words >= kChunkElems && calc_dev_words(slice_words) > max_buf_words_) {
        slice_words /= 2ULL;
        slice_words = (slice_words / kChunkElems) * kChunkElems;
    }
    if (slice_words < kChunkElems) {
        return false;
    }

    const uint64_t max_chunks_per_slice = slice_words / kChunkElems;
    const uint64_t part_slot_words = ((16ULL * max_chunks_per_slice) + 31ULL) & ~31ULL;
    if (kMetaWords + 2ULL * part_slot_words > static_cast<uint64_t>(slot_words_)) {
        return false;
    }

    cancel_prefetch();

    // Carve device & pinned host staging exclusively from existing d_buf_a_ / ring_host_ / pinned_h2d_.
    uint64_t* d_meta = d_buf_a_;
    uint64_t* d_partials[2] = {d_meta + kMetaWords, d_meta + kMetaWords + part_slot_words};
    uint64_t* d_slot_a[2] = {d_partials[1] + part_slot_words,
                             d_partials[1] + part_slot_words + slice_words};
    uint64_t* d_slot_b[2] = {d_slot_a[1] + slice_words, d_slot_a[1] + 2ULL * slice_words};

    uint64_t* h_meta_pin = ring_host_ + 2ULL * slot_words_;
    uint64_t* h_partials_pin[2] = {h_meta_pin + kMetaWords,
                                   h_meta_pin + kMetaWords + part_slot_words};

    std::array<uint64_t, 8> chunk_mul{};
    fib::cuda3p::build_challenge8_mont_meta(primes, h_meta_pin, chunk_mul);

    auto powmod_u64 = [](uint64_t base, uint64_t exp, uint64_t mod) noexcept -> uint64_t {
        uint64_t res = 1ULL % mod;
        base %= mod;
        while (exp > 0ULL) {
            if ((exp & 1ULL) != 0ULL) {
                res = static_cast<uint64_t>((static_cast<unsigned __int128>(res) * base) % mod);
            }
            base = static_cast<uint64_t>((static_cast<unsigned __int128>(base) * base) % mod);
            exp >>= 1U;
        }
        return res;
    };
    std::array<uint64_t, 8> slice_mul{};
    for (size_t p = 0ULL; p < 8ULL; ++p) {
        slice_mul[p] = powmod_u64(chunk_mul[p], max_chunks_per_slice, primes[p]);
    }

    ck_cuda(cudaMemcpyAsync(d_meta, h_meta_pin, static_cast<size_t>(kMetaWords * sizeof(uint64_t)),
                            cudaMemcpyHostToDevice, stream_compute_),
            "H2D challenge8 meta");

    const size_t slices_a = (na + static_cast<size_t>(slice_words) - 1ULL) /
                            static_cast<size_t>(slice_words);
    const size_t slices_b = (nb + static_cast<size_t>(slice_words) - 1ULL) /
                            static_cast<size_t>(slice_words);
    const size_t total_slices = std::max(slices_a, slices_b);

    std::vector<std::array<uint64_t, 8>> rem_a(slices_a);
    std::vector<std::array<uint64_t, 8>> rem_b(slices_b);
    std::array<uint64_t, 2> slot_chunks{0ULL, 0ULL};
    std::array<size_t, 2> slot_slice_idx{0ULL, 0ULL};

    auto finish_slot = [&](int slot) {
        ck_cuda(cudaEventSynchronize(ev_slot_comp_done_[slot]), "sync challenge8 slice");
        const size_t s_idx = slot_slice_idx[slot];
        const uint64_t nc = slot_chunks[slot];
        const uint64_t* hp = h_partials_pin[slot];
        for (size_t p = 0ULL; p < 8ULL; ++p) {
            const uint64_t m = primes[p];
            const uint64_t cm = chunk_mul[p];
            if (s_idx < slices_a) {
                const uint64_t* pa = hp + p * static_cast<size_t>(nc);
                uint64_t acc = 0ULL;
                for (uint64_t c = nc; c > 0ULL; --c) {
                    acc = static_cast<uint64_t>(
                        (static_cast<unsigned __int128>(acc) * cm + pa[static_cast<size_t>(c - 1ULL)]) %
                        m);
                }
                rem_a[s_idx][p] = acc;
            }
            if (s_idx < slices_b) {
                const uint64_t* pb = hp + (8ULL + p) * static_cast<size_t>(nc);
                uint64_t acc = 0ULL;
                for (uint64_t c = nc; c > 0ULL; --c) {
                    acc = static_cast<uint64_t>(
                        (static_cast<unsigned __int128>(acc) * cm + pb[static_cast<size_t>(c - 1ULL)]) %
                        m);
                }
                rem_b[s_idx][p] = acc;
            }
        }
    };

    for (size_t s = 0ULL; s < total_slices; ++s) {
        const int slot = static_cast<int>(s & 1ULL);
        if (s >= 2ULL) {
            finish_slot(slot);
        }
        const size_t off = s * static_cast<size_t>(slice_words);
        const uint64_t la = (off < na) ? static_cast<uint64_t>(
                                             std::min<size_t>(static_cast<size_t>(slice_words), na - off))
                                       : 0ULL;
        const uint64_t lb = (off < nb) ? static_cast<uint64_t>(
                                             std::min<size_t>(static_cast<size_t>(slice_words), nb - off))
                                       : 0ULL;
        const uint64_t nc = (std::max(la, lb) + kChunkElems - 1ULL) / kChunkElems;

        // Copy slices into pinned buffers with up to 3 dedicated helper threads (never touching
        // StealPool so parallel CPU challenge verification runs with zero queue contention).
        auto copy_pinned_4t = [](uint64_t* dst, const uint64_t* src, uint64_t words) {
            constexpr uint64_t kParMinWords = 524288ULL; // 4 MiB
            if (words < kParMinWords) {
                std::memcpy(dst, src, static_cast<size_t>(words) * sizeof(uint64_t));
                return;
            }
            constexpr size_t kParts = 4ULL;
            std::array<std::thread, kParts - 1ULL> workers;
            const uint64_t chunk = (words + kParts - 1ULL) / kParts;
            for (size_t t = 1ULL; t < kParts; ++t) {
                const uint64_t lo = t * chunk;
                if (lo >= words) {
                    continue;
                }
                const uint64_t hi = std::min<uint64_t>(words, lo + chunk);
                workers[t - 1ULL] = std::thread([dst, src, lo, hi]() {
                    std::memcpy(dst + lo, src + lo, static_cast<size_t>(hi - lo) * sizeof(uint64_t));
                });
            }
            const uint64_t hi0 = std::min<uint64_t>(words, chunk);
            std::memcpy(dst, src, static_cast<size_t>(hi0) * sizeof(uint64_t));
            for (auto& w : workers) {
                if (w.joinable()) {
                    w.join();
                }
            }
        };
        if (la > 0ULL) {
            uint64_t* pin_a = pinned_h2d_ + static_cast<size_t>(slot) * h2d_slot_words_;
            copy_pinned_4t(pin_a, a + off, la);
            ck_cuda(cudaMemcpyAsync(d_slot_a[slot], pin_a,
                                    static_cast<size_t>(la) * sizeof(uint64_t),
                                    cudaMemcpyHostToDevice, stream_h2d_),
                    "H2D challenge8 a");
        }
        if (lb > 0ULL) {
            uint64_t* pin_b = ring_host_ + static_cast<size_t>(slot) * slot_words_;
            copy_pinned_4t(pin_b, b + off, lb);
            ck_cuda(cudaMemcpyAsync(d_slot_b[slot], pin_b,
                                    static_cast<size_t>(lb) * sizeof(uint64_t),
                                    cudaMemcpyHostToDevice, stream_h2d_),
                    "H2D challenge8 b");
        }
        ck_cuda(cudaEventRecord(h2d_events_[slot], stream_h2d_), "ev challenge8 h2d");
        ck_cuda(cudaStreamWaitEvent(stream_compute_, h2d_events_[slot], 0U),
                "wait challenge8 h2d");
        fib::cuda3p::launch_reduce_challenge8_mont_pair_raw(d_slot_a[slot], la, d_slot_b[slot], lb,
                                                            d_meta, nc, d_partials[slot],
                                                            stream_compute_);
        ck_cuda(cudaMemcpyAsync(h_partials_pin[slot], d_partials[slot],
                                static_cast<size_t>(16ULL * nc * sizeof(uint64_t)),
                                cudaMemcpyDeviceToHost, stream_compute_),
                "D2H challenge8 partials");
        ck_cuda(cudaEventRecord(ev_slot_comp_done_[slot], stream_compute_), "ev challenge8 comp");
        slot_chunks[slot] = nc;
        slot_slice_idx[slot] = s;
    }

    const size_t tail_begin = (total_slices > 2ULL) ? (total_slices - 2ULL) : 0ULL;
    for (size_t s = tail_begin; s < total_slices; ++s) {
        finish_slot(static_cast<int>(s & 1ULL));
    }

    for (size_t p = 0ULL; p < 8ULL; ++p) {
        const uint64_t m = primes[p];
        const uint64_t sm = slice_mul[p];
        uint64_t acc_a = 0ULL;
        for (size_t s = slices_a; s > 0ULL; --s) {
            acc_a = static_cast<uint64_t>(
                (static_cast<unsigned __int128>(acc_a) * sm + rem_a[s - 1ULL][p]) % m);
        }
        uint64_t acc_b = 0ULL;
        for (size_t s = slices_b; s > 0ULL; --s) {
            acc_b = static_cast<uint64_t>(
                (static_cast<unsigned __int128>(acc_b) * sm + rem_b[s - 1ULL][p]) % m);
        }
        out_a[p] = acc_a;
        out_b[p] = acc_b;
    }
    return true;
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
                    fib::common::DagVec& out,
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

    void mul_bigint_hashed(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                           fib::common::DagVec& out, uint64_t target_n, uint64_t expected_bitlen,
                           std::string& out_sha256,
                           fib::common::LocalFFTCacheStats* stats = nullptr) override {
        out_sha256.clear();
        na = fib::common::trim_limbs(a, na);
        nb = fib::common::trim_limbs(b, nb);
        if (na == 0ULL || nb == 0ULL || std::max(na, nb) < 512ULL) {
            mul_bigint(a, na, b, nb, out, stats);
            return;
        }
        pipe_.mul_bigint_to_vec(a, na, b, nb, out, target_n, expected_bitlen, &out_sha256);
        if (stats != nullptr) {
            stats->forward_transforms += 6ULL;
            stats->inverse_transforms += 3ULL;
        }
    }

    void sqr_bigint(const uint64_t* a, size_t na, fib::common::DagVec& out,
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
        pipe_.square_bigint_to_vec(a, na, out);
        if (stats != nullptr) {
            stats->forward_transforms += 3ULL;
            stats->inverse_transforms += 3ULL;
        }
    }

    void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                            fib::common::DagVec& out_aa, fib::common::DagVec& out_ab,
                            fib::common::LocalFFTCacheStats* stats = nullptr) override {
        if (std::max(na, nb) < 512ULL) {
            fib::common::IDagBackend::sqr_and_mul_shared(a, na, b, nb, out_aa, out_ab, stats);
            return;
        }
        pipe_.sqr_and_mul_cached(a, na, b, nb, out_aa, out_ab, stats);
    }

    void mul_pair_const_shift(const uint64_t* a1, size_t na1, const uint64_t* a2, size_t na2,
                              const uint64_t* base_b, size_t nbase, uint64_t shift_c,
                              bool second_gets_shift, fib::common::DagVec& out1,
                              fib::common::DagVec& out2,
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
                               fib::common::DagVec& out_f_plo,
                               fib::common::DagVec& out_f_phi,
                               fib::common::DagVec& out_l_plo,
                               fib::common::DagVec& out_l_phi,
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

    bool quintuple_assemble_direct(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                                   const uint64_t* p_lo_f, size_t np_lo_f, const uint64_t* p_hi_f,
                                   size_t np_hi_f, const uint64_t* p_lo_l, size_t np_lo_l,
                                   size_t m_limbs, int borrow, bool k_even,
                                   fib::common::DagVec& out_f, fib::common::DagVec& out_l,
                                   uint64_t target_n, uint64_t expected_bitlen,
                                   std::string* out_sha256,
                                   fib::common::LocalFFTCacheStats* stats = nullptr) override {
        return pipe_.quintuple_assemble_direct_cuda(
            f, nf, l, nl, p_lo_f, np_lo_f, p_hi_f, np_hi_f, p_lo_l, np_lo_l, m_limbs, borrow,
            k_even, out_f, out_l, target_n, expected_bitlen, out_sha256, stats);
    }

    [[nodiscard]] bool supports_gpu_verify() const noexcept override { return true; }

    bool reduce_pair_mod8_gpu(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                              const std::array<uint64_t, 8>& primes, std::array<uint64_t, 8>& out_a,
                              std::array<uint64_t, 8>& out_b) override {
        return pipe_.reduce_pair_mod8_gpu(a, na, b, nb, primes, out_a, out_b);
    }

    void release_scratch() noexcept override { pipe_.release_r2_workspace(); }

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
