#include "pipeline_cuda_ops.hpp"

#include "carry_2pass.hpp"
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
    slot_words_ = 0ULL;
    max_buf_words_ = 0ULL;
    max_half_words_ = 0ULL;
    initialized_ = false;
}

void Pipeline3Stage::init(uint64_t max_n, size_t num_threads, std::ostream& /*err_out*/) {
    destroy();
    num_threads_ = (num_threads == 0ULL) ? 1ULL : num_threads;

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
    if (tier_ == fib::cuda3p::VRAMTier::Ciii) {
        const uint64_t ci_req =
            fib::cuda3p::req_tier_guard_bytes(fib::cuda3p::VRAMTier::Ci, max_n);
        const uint64_t max_sup = estimate_max_n_from_vram(vram_free_bytes_);
        throw PipelineAbortError(
            4, "CUDA VRAM insufficient without C(iii) Bailey fallback in J2 (max_supported_n=" +
                   std::to_string(max_sup) + ", requested_bytes=" + std::to_string(ci_req) +
                   ", free_bytes=" + std::to_string(vram_free_bytes_) + ")");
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
        tier_ = fib::cuda3p::VRAMTier::Ci;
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

} // namespace fib::cuda
