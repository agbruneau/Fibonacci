#include "bailey_4step.cuh"

#include "carry_2pass.hpp"
#include "parallel_steal.hpp"
#include "primes_3p64.hpp"
#include "primes_device.cuh"

#include <algorithm>
#include <cmath>
#include <cstring>
#include <fstream>
#include <limits>
#include <string>
#include <vector>

namespace fib::cuda3p {

namespace {

constexpr size_t kNoTile = std::numeric_limits<size_t>::max();
constexpr size_t kGarnerSubChunk = 65536ULL;

inline void ck_cuda(cudaError_t err, const char* what) {
    if (err != cudaSuccess) {
        throw BaileyAbortError(4, std::string(what) + ": " + cudaGetErrorString(err));
    }
}

__global__ void k_bailey_inject_fault(uint64_t* dst, uint64_t idx) {
    dst[idx] ^= 1ULL;
}

template <typename Fn>
inline void parallel_for_range(size_t begin, size_t end, Fn&& fn, size_t num_threads,
                               size_t min_block) {
    if (end <= begin) {
        return;
    }
    if (begin == 0ULL) {
        fib::common::parallel_steal(end, min_block, num_threads, std::forward<Fn>(fn));
        return;
    }
    fib::common::parallel_steal(end - begin, min_block, num_threads,
                                [&](size_t lo, size_t hi) { fn(begin + lo, begin + hi); });
}

inline uint64_t reduce_u64_prime(uint64_t x, uint64_t p) noexcept {
    return (x >= p) ? (x - p) : x;
}

uint64_t query_host_mem_available_bytes() noexcept {
#if defined(__linux__)
    std::ifstream in("/proc/meminfo");
    if (!in.is_open()) {
        return 0ULL;
    }
    std::string label;
    uint64_t kb = 0ULL;
    std::string unit;
    while (in >> label >> kb >> unit) {
        if (label == "MemAvailable:") {
            return kb * 1024ULL;
        }
        in.ignore(std::numeric_limits<std::streamsize>::max(), '\n');
    }
#endif
    return 0ULL;
}

uint64_t pick_spill_blk_w(uint64_t n1, uint64_t n2, uint64_t slot_words) noexcept {
    const uint64_t max_cols = std::max<uint64_t>(32ULL, slot_words / std::max<uint64_t>(1ULL, n1));
    for (uint64_t cand : {512ULL, 256ULL, 128ULL, 64ULL, 32ULL}) {
        if (cand <= max_cols && n2 >= cand && (n2 % cand) == 0ULL) {
            return cand;
        }
    }
    return n2;
}

uint64_t pick_tile_cols(uint64_t n1, uint64_t n2, uint64_t slot_words, uint64_t blk_w) noexcept {
    const uint64_t raw_cols = slot_words / std::max<uint64_t>(1ULL, n1);
    const uint64_t align_w = std::max<uint64_t>(32ULL, blk_w);
    uint64_t cols = (raw_cols / align_w) * align_w;
    if (cols == 0ULL) {
        cols = std::min<uint64_t>(n2, 32ULL);
    }
    return std::min<uint64_t>(n2, cols);
}

uint64_t pick_tile_rows(uint64_t n1, uint64_t n2, uint64_t max_words, uint64_t blk_r) noexcept {
    const uint64_t raw_rows = max_words / std::max<uint64_t>(1ULL, n2);
    if (raw_rows == 0ULL) {
        return 1ULL;
    }
    if (blk_r > 1ULL && raw_rows >= blk_r) {
        return std::min<uint64_t>(n1, (raw_rows / blk_r) * blk_r);
    }
    return std::min<uint64_t>(n1, raw_rows);
}

// Host backing matrix `n1 x n2` stored either in fast 4K-aligned RAM or in a block-striped ODirectSpillFile.
class HostMatrixStorage {
public:
    HostMatrixStorage() = default;
    ~HostMatrixStorage() { release(); }

    HostMatrixStorage(const HostMatrixStorage&) = delete;
    HostMatrixStorage& operator=(const HostMatrixStorage&) = delete;

    void allocate(uint64_t n1, uint64_t n2, bool use_spill, const std::string& spill_dir,
                  const std::string& tag, uint64_t slot_words = Bailey4StepExecutor::kMaxSlotWords) {
        release();
        n1_ = n1;
        n2_ = n2;
        total_elems_ = n1 * n2;
        use_spill_ = use_spill;

        if (!use_spill_) {
            blk_r_ = 1ULL;
            blk_w_ = 1ULL;
            try {
                ram_.allocate(static_cast<size_t>(total_elems_), false);
            } catch (const std::bad_alloc&) {
                throw BaileyAbortError(4, "host RAM exhausted allocating Bailey matrix");
            }
            return;
        }

        blk_r_ = (n1 >= 64ULL && (n1 % 64ULL) == 0ULL) ? 64ULL : 1ULL;
        blk_w_ = pick_spill_blk_w(n1, n2, slot_words);
        num_bc_ = n2 / blk_w_;
        blk_elems_ = blk_r_ * blk_w_;
        band_elems_ = blk_r_ * n2_;

        const std::string dir = spill_dir.empty() ? "/tmp" : spill_dir;
        std::string err;
        const uint64_t logical_bytes = total_elems_ * sizeof(uint64_t);
        if (!spill_.create_and_preallocate(dir, tag, logical_bytes, err, false)) {
            throw BaileyAbortError(4, "Bailey host spill preallocate failed: " + err);
        }
        band_scratch_.allocate(static_cast<size_t>(band_elems_), false);
    }

    void release() noexcept {
        ram_.reset();
        band_scratch_.reset();
        spill_.unlink_and_close();
        n1_ = 0ULL;
        n2_ = 0ULL;
        total_elems_ = 0ULL;
        use_spill_ = false;
    }

    [[nodiscard]] uint64_t blk_r() const noexcept { return blk_r_; }
    [[nodiscard]] uint64_t blk_w() const noexcept { return blk_w_; }

    void write_col_tile(uint64_t col_start, uint64_t cur_w, const uint64_t* src_col_major,
                        size_t num_threads) {
        if (!use_spill_) {
            parallel_for_range(
                0ULL, static_cast<size_t>(n1_),
                [&](size_t r_lo, size_t r_hi) {
                    for (size_t r = r_lo; r < r_hi; ++r) {
                        std::memcpy(&ram_[r * static_cast<size_t>(n2_) + static_cast<size_t>(col_start)],
                                    &src_col_major[r * static_cast<size_t>(cur_w)],
                                    static_cast<size_t>(cur_w) * sizeof(uint64_t));
                    }
                },
                num_threads, 256ULL);
            return;
        }

        const uint64_t num_br = n1_ / blk_r_;
        const uint64_t col_blk_start = col_start / blk_w_;
        const uint64_t tile_bcs = cur_w / blk_w_;
        const uint64_t chunk_elems = blk_r_ * cur_w;
        std::string err;
        for (uint64_t br = 0ULL; br < num_br; ++br) {
            const uint64_t r0 = br * blk_r_;
            parallel_for_range(
                0ULL, static_cast<size_t>(tile_bcs),
                [&](size_t bc_lo, size_t bc_hi) {
                    for (size_t bc = bc_lo; bc < bc_hi; ++bc) {
                        uint64_t* dst_blk = band_scratch_.data() + bc * blk_elems_;
                        for (uint64_t lr = 0ULL; lr < blk_r_; ++lr) {
                            std::memcpy(dst_blk + lr * blk_w_,
                                        &src_col_major[(r0 + lr) * cur_w + bc * blk_w_],
                                        static_cast<size_t>(blk_w_) * sizeof(uint64_t));
                        }
                    }
                },
                num_threads, 4ULL);
            const uint64_t off_bytes = (br * num_bc_ + col_blk_start) * blk_elems_ * sizeof(uint64_t);
            if (!spill_.write_range(off_bytes, band_scratch_.data(),
                                    static_cast<size_t>(chunk_elems) * sizeof(uint64_t), err)) {
                throw BaileyAbortError(4, "Bailey spill write_col_tile failed: " + err);
            }
        }
    }

    void read_col_tile(uint64_t col_start, uint64_t cur_w, uint64_t* dst_col_major,
                       size_t num_threads) {
        if (!use_spill_) {
            parallel_for_range(
                0ULL, static_cast<size_t>(n1_),
                [&](size_t r_lo, size_t r_hi) {
                    for (size_t r = r_lo; r < r_hi; ++r) {
                        std::memcpy(&dst_col_major[r * static_cast<size_t>(cur_w)],
                                    &ram_[r * static_cast<size_t>(n2_) + static_cast<size_t>(col_start)],
                                    static_cast<size_t>(cur_w) * sizeof(uint64_t));
                    }
                },
                num_threads, 256ULL);
            return;
        }

        const uint64_t num_br = n1_ / blk_r_;
        const uint64_t col_blk_start = col_start / blk_w_;
        const uint64_t tile_bcs = cur_w / blk_w_;
        const uint64_t chunk_elems = blk_r_ * cur_w;
        std::string err;
        for (uint64_t br = 0ULL; br < num_br; ++br) {
            const uint64_t off_bytes = (br * num_bc_ + col_blk_start) * blk_elems_ * sizeof(uint64_t);
            if (!spill_.read_range(off_bytes, band_scratch_.data(),
                                   static_cast<size_t>(chunk_elems) * sizeof(uint64_t), err)) {
                throw BaileyAbortError(4, "Bailey spill read_col_tile failed: " + err);
            }
            const uint64_t r0 = br * blk_r_;
            parallel_for_range(
                0ULL, static_cast<size_t>(tile_bcs),
                [&](size_t bc_lo, size_t bc_hi) {
                    for (size_t bc = bc_lo; bc < bc_hi; ++bc) {
                        const uint64_t* src_blk = band_scratch_.data() + bc * blk_elems_;
                        for (uint64_t lr = 0ULL; lr < blk_r_; ++lr) {
                            std::memcpy(&dst_col_major[(r0 + lr) * cur_w + bc * blk_w_],
                                        src_blk + lr * blk_w_,
                                        static_cast<size_t>(blk_w_) * sizeof(uint64_t));
                        }
                    }
                },
                num_threads, 4ULL);
        }
    }

    void read_row_tile(uint64_t row_start, uint64_t cur_rows, uint64_t* dst_row_major,
                       size_t num_threads) {
        if (!use_spill_) {
            const size_t total = static_cast<size_t>(cur_rows * n2_);
            const uint64_t* src = &ram_[static_cast<size_t>(row_start * n2_)];
            parallel_for_range(
                0ULL, total,
                [&](size_t lo, size_t hi) {
                    std::memcpy(dst_row_major + lo, src + lo, (hi - lo) * sizeof(uint64_t));
                },
                num_threads, 65536ULL);
            return;
        }

        const uint64_t br_start = row_start / blk_r_;
        const uint64_t bands = cur_rows / blk_r_;
        const size_t band_bytes = static_cast<size_t>(band_elems_) * sizeof(uint64_t);
        std::string err;
        for (uint64_t b = 0ULL; b < bands; ++b) {
            const uint64_t off_bytes = (br_start + b) * static_cast<uint64_t>(band_bytes);
            if (!spill_.read_range(off_bytes, band_scratch_.data(), band_bytes, err)) {
                throw BaileyAbortError(4, "Bailey spill read_row_tile failed: " + err);
            }
            uint64_t* out_band = dst_row_major + b * band_elems_;
            parallel_for_range(
                0ULL, static_cast<size_t>(num_bc_),
                [&](size_t bc_lo, size_t bc_hi) {
                    for (size_t bc = bc_lo; bc < bc_hi; ++bc) {
                        const uint64_t* src_blk = band_scratch_.data() + bc * blk_elems_;
                        for (uint64_t lr = 0ULL; lr < blk_r_; ++lr) {
                            std::memcpy(&out_band[lr * n2_ + bc * blk_w_], src_blk + lr * blk_w_,
                                        static_cast<size_t>(blk_w_) * sizeof(uint64_t));
                        }
                    }
                },
                num_threads, 4ULL);
        }
    }

    void write_row_tile(uint64_t row_start, uint64_t cur_rows, const uint64_t* src_row_major,
                        size_t num_threads) {
        if (!use_spill_) {
            const size_t total = static_cast<size_t>(cur_rows * n2_);
            uint64_t* dst = &ram_[static_cast<size_t>(row_start * n2_)];
            parallel_for_range(
                0ULL, total,
                [&](size_t lo, size_t hi) {
                    std::memcpy(dst + lo, src_row_major + lo, (hi - lo) * sizeof(uint64_t));
                },
                num_threads, 65536ULL);
            return;
        }

        const uint64_t br_start = row_start / blk_r_;
        const uint64_t bands = cur_rows / blk_r_;
        const size_t band_bytes = static_cast<size_t>(band_elems_) * sizeof(uint64_t);
        std::string err;
        for (uint64_t b = 0ULL; b < bands; ++b) {
            const uint64_t* in_band = src_row_major + b * band_elems_;
            parallel_for_range(
                0ULL, static_cast<size_t>(num_bc_),
                [&](size_t bc_lo, size_t bc_hi) {
                    for (size_t bc = bc_lo; bc < bc_hi; ++bc) {
                        uint64_t* dst_blk = band_scratch_.data() + bc * blk_elems_;
                        for (uint64_t lr = 0ULL; lr < blk_r_; ++lr) {
                            std::memcpy(dst_blk + lr * blk_w_, &in_band[lr * n2_ + bc * blk_w_],
                                        static_cast<size_t>(blk_w_) * sizeof(uint64_t));
                        }
                    }
                },
                num_threads, 4ULL);
            const uint64_t off_bytes = (br_start + b) * static_cast<uint64_t>(band_bytes);
            if (!spill_.write_range(off_bytes, band_scratch_.data(), band_bytes, err)) {
                throw BaileyAbortError(4, "Bailey spill write_row_tile failed: " + err);
            }
        }
    }

    void extract_prefix(uint64_t out_words, uint64_t* dst, size_t num_threads) {
        if (!use_spill_) {
            parallel_for_range(
                0ULL, static_cast<size_t>(out_words),
                [&](size_t lo, size_t hi) {
                    std::memcpy(dst + lo, ram_.data() + lo, (hi - lo) * sizeof(uint64_t));
                },
                num_threads, 65536ULL);
            return;
        }

        fib::common::Aligned4KBuffer<uint64_t> row_buf(static_cast<size_t>(band_elems_), false);
        uint64_t done = 0ULL;
        uint64_t row = 0ULL;
        while (done < out_words) {
            read_row_tile(row, blk_r_, row_buf.data(), num_threads);
            const uint64_t take = std::min<uint64_t>(band_elems_, out_words - done);
            std::memcpy(dst + done, row_buf.data(), static_cast<size_t>(take) * sizeof(uint64_t));
            done += take;
            row += blk_r_;
        }
    }

    void garner_inplace_over_r1(uint64_t out_words,
                                fib::common::Aligned4KBuffer<uint64_t>& r1,
                                const fib::common::Aligned4KBuffer<uint64_t>& r2,
                                size_t num_threads) {
        if (!use_spill_) {
            const size_t num_sub =
                (static_cast<size_t>(out_words) + kGarnerSubChunk - 1ULL) / kGarnerSubChunk;
            std::vector<fib::common::Carry128Plus> carries(num_sub);
            fib::common::garner_64to64_pass1_inplace(r1.data(), r2.data(), ram_.data(),
                                                     static_cast<size_t>(out_words),
                                                     kGarnerSubChunk, carries.data(), num_threads);
            release();
            fib::common::ripple_subchunk_carries_64(r1.data(), static_cast<size_t>(out_words),
                                                    static_cast<size_t>(out_words),
                                                    kGarnerSubChunk, carries.data());
            return;
        }

        std::vector<fib::common::ChunkCarrySpan> spans;
        fib::common::Aligned4KBuffer<uint64_t> row_buf(static_cast<size_t>(band_elems_), false);
        uint64_t done = 0ULL;
        uint64_t row = 0ULL;
        while (done < out_words) {
            read_row_tile(row, blk_r_, row_buf.data(), num_threads);
            const uint64_t take = std::min<uint64_t>(band_elems_, out_words - done);
            fib::common::garner_64to64_pass1_span(r1.data(), r2.data(), row_buf.data(),
                                                  static_cast<size_t>(done),
                                                  static_cast<size_t>(take),
                                                  kGarnerSubChunk, spans, num_threads);
            done += take;
            row += blk_r_;
        }
        release();
        fib::common::ripple_spans_carries_64(r1.data(), static_cast<size_t>(out_words), spans);
    }

private:
    uint64_t n1_ = 0ULL;
    uint64_t n2_ = 0ULL;
    uint64_t total_elems_ = 0ULL;
    uint64_t blk_r_ = 1ULL;
    uint64_t blk_w_ = 1ULL;
    uint64_t num_bc_ = 0ULL;
    uint64_t blk_elems_ = 0ULL;
    uint64_t band_elems_ = 0ULL;
    bool use_spill_ = false;
    fib::common::Aligned4KBuffer<uint64_t> ram_;
    fib::common::Aligned4KBuffer<uint64_t> band_scratch_;
    fib::common::ODirectSpillFile spill_;
};

} // namespace

Bailey4StepExecutor::~Bailey4StepExecutor() {
    destroy();
}

BaileyPlanInfo Bailey4StepExecutor::inspect_geometry(uint64_t nfft, uint64_t slot_words) {
    const NttGeometry g = compute_ntt_geometry(nfft);
    BaileyPlanInfo info{};
    info.nfft = g.n;
    info.n1 = g.n1;
    info.n2 = g.n2;
    info.c1 = g.c1;
    info.c2 = g.c2;
    info.r1 = g.r1;
    info.r2 = g.r2;
    info.m_row = g.m_row;
    info.tw_m_bytes = (g.m_row / 2ULL) * sizeof(uint64_t);
    const uint64_t max_c = std::max<uint64_t>(g.c1, g.c2);
    info.col_smem_bytes = max_c * 16ULL * sizeof(uint64_t);
    if (g.c1 > 256ULL || g.c2 > 256ULL || info.col_smem_bytes > kColMaxSmemBytes) {
        throw BaileyAbortError(4, "Bailey geometry exceeds c1/c2 <= 256 (34.0 KiB smem) guard");
    }

    const uint64_t cap_words = std::min<uint64_t>(slot_words, kMaxSlotWords);
    const uint64_t effective_words = std::min<uint64_t>(cap_words, std::max<uint64_t>(g.n, 1024ULL));
    info.tile_buf_bytes = cap_words * sizeof(uint64_t);
    info.pinned_bytes_total = 2ULL * cap_words * sizeof(uint64_t);
    info.device_tile_bytes_total = 2ULL * cap_words * sizeof(uint64_t);
    info.device_twiddle_bytes =
        3ULL * ((g.m_row / 2ULL + g.m_row + 3ULL * 768ULL + 2ULL * 4ULL * 256ULL) * sizeof(uint64_t)) +
        sizeof(uint32_t);
    info.spill_blk_w = pick_spill_blk_w(g.n1, g.n2, effective_words);
    info.tile_cols = pick_tile_cols(g.n1, g.n2, effective_words, info.spill_blk_w);
    info.tile_rows_sq = pick_tile_rows(g.n1, g.n2, effective_words, 64ULL);
    info.tile_rows_mul = pick_tile_rows(g.n1, g.n2, effective_words / 2ULL, 64ULL);

    const double crt_bits = std::log2(static_cast<double>(fib::common::P1)) +
                            std::log2(static_cast<double>(fib::common::P2)) +
                            std::log2(static_cast<double>(fib::common::P3));
    info.crt_headroom_bits = crt_bits - (128.0 + std::log2(static_cast<double>(g.n)));
    info.pass2_roundtrips_per_prime = 1U;
    return info;
}

void Bailey4StepExecutor::destroy() noexcept {
    if (stream_dma_ != nullptr) {
        cudaStreamSynchronize(stream_dma_);
    }
    if (stream_compute_ != nullptr) {
        cudaStreamSynchronize(stream_compute_);
    }
    for (int s = 0; s < 2; ++s) {
        if (ev_h2d_[s] != nullptr) {
            cudaEventDestroy(ev_h2d_[s]);
            ev_h2d_[s] = nullptr;
        }
        if (ev_comp_[s] != nullptr) {
            cudaEventDestroy(ev_comp_[s]);
            ev_comp_[s] = nullptr;
        }
        if (ev_d2h_[s] != nullptr) {
            cudaEventDestroy(ev_d2h_[s]);
            ev_d2h_[s] = nullptr;
        }
        if (d_tile_[s] != nullptr) {
            cudaFree(d_tile_[s]);
            d_tile_[s] = nullptr;
        }
        if (h_pin_[s] != nullptr) {
            cudaFreeHost(h_pin_[s]);
            h_pin_[s] = nullptr;
        }
    }
    if (d_tail_flags_ != nullptr) {
        cudaFree(d_tail_flags_);
        d_tail_flags_ = nullptr;
    }
    if (h_tail_flags_ != nullptr) {
        cudaFreeHost(h_tail_flags_);
        h_tail_flags_ = nullptr;
    }
    if (stream_dma_ != nullptr) {
        cudaStreamDestroy(stream_dma_);
        stream_dma_ = nullptr;
    }
    if (stream_compute_ != nullptr) {
        cudaStreamDestroy(stream_compute_);
        stream_compute_ = nullptr;
    }
    ctx_.destroy();
    slot_words_ = 0ULL;
    configured_nfft_ = 0ULL;
    baseline_free_vram_ = 0ULL;
    initialized_ = false;
}

void Bailey4StepExecutor::init(uint64_t max_nfft, const std::string& spill_dir) {
    destroy();
    spill_dir_ = spill_dir;

    size_t free_b = 0ULL;
    size_t total_b = 0ULL;
    ck_cuda(cudaMemGetInfo(&free_b, &total_b), "cudaMemGetInfo bailey init");
    baseline_free_vram_ = static_cast<uint64_t>(free_b);

    uint64_t target_slot_words = kMaxSlotWords;
    if (max_nfft != 0ULL && max_nfft < kMaxSlotWords) {
        target_slot_words = std::max<uint64_t>(4096ULL, max_nfft);
    }
    slot_words_ = target_slot_words;

    ck_cuda(cudaStreamCreateWithFlags(&stream_dma_, cudaStreamNonBlocking), "cudaStreamCreate dma");
    ck_cuda(cudaStreamCreateWithFlags(&stream_compute_, cudaStreamNonBlocking),
            "cudaStreamCreate compute");
    for (int s = 0; s < 2; ++s) {
        ck_cuda(cudaEventCreateWithFlags(&ev_h2d_[s], cudaEventDisableTiming), "event h2d");
        ck_cuda(cudaEventCreateWithFlags(&ev_comp_[s], cudaEventDisableTiming), "event comp");
        ck_cuda(cudaEventCreateWithFlags(&ev_d2h_[s], cudaEventDisableTiming), "event d2h");
        const size_t slot_bytes = static_cast<size_t>(slot_words_) * sizeof(uint64_t);
        ck_cuda(cudaMalloc(&d_tile_[s], slot_bytes), "cudaMalloc bailey d_tile");
        ck_cuda(cudaHostAlloc(&h_pin_[s], slot_bytes, cudaHostAllocDefault),
                "cudaHostAlloc bailey h_pin");
    }
    ck_cuda(cudaMalloc(&d_tail_flags_, 4ULL * sizeof(uint32_t)), "cudaMalloc d_tail_flags");
    ck_cuda(cudaHostAlloc(&h_tail_flags_, 4ULL * sizeof(uint32_t), cudaHostAllocDefault),
            "cudaHostAlloc h_tail_flags");

    if (max_nfft != 0ULL) {
        ensure_configured(max_nfft);
    }
    initialized_ = true;
}

void Bailey4StepExecutor::ensure_configured(uint64_t nfft) {
    if (!initialized_ && stream_dma_ == nullptr) {
        init(nfft, spill_dir_);
    }
    if (configured_nfft_ != nfft) {
        (void)inspect_geometry(nfft, slot_words_);
        ctx_.configure(nfft, stream_compute_);
        configured_nfft_ = nfft;
    }
}

uint64_t Bailey4StepExecutor::sample_vram_delta(uint64_t baseline_free,
                                                 uint64_t& peak_delta) const {
    size_t free_b = 0ULL;
    size_t total_b = 0ULL;
    if (cudaMemGetInfo(&free_b, &total_b) != cudaSuccess) {
        return peak_delta;
    }
    const uint64_t cur_free = static_cast<uint64_t>(free_b);
    const uint64_t delta = (baseline_free > cur_free) ? (baseline_free - cur_free) : 0ULL;
    if (delta > peak_delta) {
        peak_delta = delta;
    }
    return peak_delta;
}

namespace {

template <typename PrepareFn, typename DispatchFn, typename FinishFn>
void run_double_buffered_tiles(size_t num_tiles,
                               cudaStream_t stream_dma,
                               cudaStream_t stream_compute,
                               cudaEvent_t* ev_h2d,
                               cudaEvent_t* ev_comp,
                               cudaEvent_t* ev_d2h,
                               uint64_t** d_tile,
                               uint64_t** h_pin,
                               PrepareFn&& prepare_slot,
                               DispatchFn&& dispatch_slot,
                               FinishFn&& finish_slot) {
    size_t active_tile[2] = {kNoTile, kNoTile};
    for (size_t t = 0ULL; t < num_tiles; ++t) {
        const size_t s = t & 1ULL;
        if (active_tile[s] != kNoTile) {
            ck_cuda(cudaEventSynchronize(ev_d2h[s]), "cudaEventSynchronize d2h slot");
            finish_slot(s, active_tile[s]);
            active_tile[s] = kNoTile;
        }
        size_t h2d_bytes = 0ULL;
        size_t d2h_bytes = 0ULL;
        prepare_slot(s, t, h_pin[s], h2d_bytes, d2h_bytes);

        ck_cuda(cudaMemcpyAsync(d_tile[s], h_pin[s], h2d_bytes, cudaMemcpyHostToDevice, stream_dma),
                "cudaMemcpyAsync bailey H2D");
        ck_cuda(cudaEventRecord(ev_h2d[s], stream_dma), "record ev_h2d");
        ck_cuda(cudaStreamWaitEvent(stream_compute, ev_h2d[s], 0U), "wait ev_h2d");

        dispatch_slot(s, t, d_tile[s]);

        ck_cuda(cudaEventRecord(ev_comp[s], stream_compute), "record ev_comp");
        ck_cuda(cudaStreamWaitEvent(stream_dma, ev_comp[s], 0U), "wait ev_comp");
        ck_cuda(cudaMemcpyAsync(h_pin[s], d_tile[s], d2h_bytes, cudaMemcpyDeviceToHost, stream_dma),
                "cudaMemcpyAsync bailey D2H");
        ck_cuda(cudaEventRecord(ev_d2h[s], stream_dma), "record ev_d2h");
        active_tile[s] = t;
    }

    const size_t start_rem = (num_tiles >= 2ULL) ? (num_tiles - 2ULL) : 0ULL;
    for (size_t rem = start_rem; rem < num_tiles; ++rem) {
        const size_t s = rem & 1ULL;
        if (active_tile[s] != kNoTile) {
            ck_cuda(cudaEventSynchronize(ev_d2h[s]), "cudaEventSynchronize d2h drain");
            finish_slot(s, active_tile[s]);
            active_tile[s] = kNoTile;
        }
    }
}

void pack_reduced_col_tile(const uint64_t* src, uint64_t src_len, uint64_t prime_p,
                           uint64_t n1, uint64_t n2, uint64_t col_start, uint64_t cur_w,
                           uint64_t* dst_col_major, size_t num_threads) {
    parallel_for_range(
        0ULL, static_cast<size_t>(n1),
        [&](size_t r_lo, size_t r_hi) {
            for (size_t r = r_lo; r < r_hi; ++r) {
                uint64_t* dst_row = dst_col_major + r * static_cast<size_t>(cur_w);
                const uint64_t base_idx = static_cast<uint64_t>(r) * n2 + col_start;
                if (base_idx >= src_len) {
                    std::memset(dst_row, 0, static_cast<size_t>(cur_w) * sizeof(uint64_t));
                } else if (base_idx + cur_w <= src_len) {
                    const uint64_t* srow = src + base_idx;
                    for (uint64_t lc = 0ULL; lc < cur_w; ++lc) {
                        dst_row[lc] = reduce_u64_prime(srow[lc], prime_p);
                    }
                } else {
                    const uint64_t avail = src_len - base_idx;
                    const uint64_t* srow = src + base_idx;
                    for (uint64_t lc = 0ULL; lc < avail; ++lc) {
                        dst_row[lc] = reduce_u64_prime(srow[lc], prime_p);
                    }
                    std::memset(dst_row + avail, 0,
                                static_cast<size_t>(cur_w - avail) * sizeof(uint64_t));
                }
            }
        },
        num_threads, 256ULL);
}

void build_col_tiles(uint64_t n2, uint64_t tile_cols, std::vector<std::pair<uint64_t, uint64_t>>& out) {
    out.clear();
    for (uint64_t c = 0ULL; c < n2; c += tile_cols) {
        out.emplace_back(c, std::min<uint64_t>(tile_cols, n2 - c));
    }
}

void build_row_tiles(uint64_t n1, uint64_t tile_rows, std::vector<std::pair<uint64_t, uint64_t>>& out) {
    out.clear();
    for (uint64_t r = 0ULL; r < n1; r += tile_rows) {
        out.emplace_back(r, std::min<uint64_t>(tile_rows, n1 - r));
    }
}

} // namespace

void Bailey4StepExecutor::run_single_prime_square(int prime_idx, const uint64_t* a, uint64_t la,
                                                  uint64_t nfft, uint64_t out_words,
                                                  uint64_t* out_residue, size_t num_threads,
                                                  bool inject_tail_fault,
                                                  uint64_t* out_peak_vram_delta,
                                                  BaileyPlanInfo* out_info) {
    if (prime_idx < 0 || prime_idx > 2) {
        throw BaileyAbortError(4, "prime_idx must be 0, 1, or 2");
    }
    if (out_words > nfft) {
        throw BaileyAbortError(4, "out_words exceeds Bailey nfft");
    }
    ensure_configured(nfft);
    const size_t eff_threads =
        (num_threads == 0ULL) ? fib::common::StealPool::default_hw_threads() : num_threads;
    const NttGeometry& g = ctx_.geometry();
    const uint64_t p_val = fib::cuda::kPrimeP[prime_idx];

    const uint64_t matrix_bytes = g.n * sizeof(uint64_t);
    const uint64_t avail_ram = query_host_mem_available_bytes();
    const uint64_t pending_bytes =
        (out_residue != nullptr) ? (2ULL * out_words * sizeof(uint64_t)) : 0ULL;
    const uint64_t eff_avail = (avail_ram > pending_bytes) ? (avail_ram - pending_bytes) : 0ULL;
    const bool use_spill =
        (avail_ram != 0ULL) && (matrix_bytes >= (2ULL << 30)) && (eff_avail < matrix_bytes + (3ULL << 30));

    HostMatrixStorage mat_a;
    mat_a.allocate(g.n1, g.n2, use_spill, spill_dir_, "bailey_sq", slot_words_);

    const uint64_t col_align = use_spill ? mat_a.blk_w() : 32ULL;
    const uint64_t row_align = use_spill ? mat_a.blk_r() : 1ULL;
    const uint64_t tile_cols = pick_tile_cols(g.n1, g.n2, slot_words_, col_align);
    const uint64_t tile_rows = pick_tile_rows(g.n1, g.n2, slot_words_, row_align);

    if (out_info != nullptr) {
        *out_info = inspect_geometry(nfft, slot_words_);
        out_info->tile_cols = tile_cols;
        out_info->tile_rows_sq = tile_rows;
        out_info->device_twiddle_bytes = ctx_.device_twiddle_bytes();
    }

    uint64_t peak_delta = 0ULL;
    sample_vram_delta(baseline_free_vram_, peak_delta);

    std::vector<std::pair<uint64_t, uint64_t>> col_tiles;
    std::vector<std::pair<uint64_t, uint64_t>> row_tiles;
    build_col_tiles(g.n2, tile_cols, col_tiles);
    build_row_tiles(g.n1, tile_rows, row_tiles);

    // Pass 1: Column-tile forward NTT.
    run_double_buffered_tiles(
        col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            const uint64_t c0 = col_tiles[t].first;
            const uint64_t cw = col_tiles[t].second;
            pack_reduced_col_tile(a, la, p_val, g.n1, g.n2, c0, cw, pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(g.n1 * cw) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t, size_t t, uint64_t* d_buf) {
            ctx_.col_forward_tile(prime_idx, d_buf, col_tiles[t].second, stream_compute_);
        },
        [&](size_t s, size_t t) {
            mat_a.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s], eff_threads);
        });
    sample_vram_delta(baseline_free_vram_, peak_delta);

    // Pass 2 (fused): Row-tile forward + square + inverse in 1 PCIe roundtrip.
    run_double_buffered_tiles(
        row_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            const uint64_t r0 = row_tiles[t].first;
            const uint64_t cr = row_tiles[t].second;
            mat_a.read_row_tile(r0, cr, pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(cr * g.n2) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t, size_t t, uint64_t* d_buf) {
            ctx_.row_square_roundtrip_tile(prime_idx, d_buf, row_tiles[t].first,
                                           row_tiles[t].second, stream_compute_);
        },
        [&](size_t s, size_t t) {
            mat_a.write_row_tile(row_tiles[t].first, row_tiles[t].second, h_pin_[s], eff_threads);
        });
    sample_vram_delta(baseline_free_vram_, peak_delta);

    // Pass 3: Column-tile inverse NTT + GPU k_check_tail_zero sentinel (exit 3 on non-zero tail).
    const uint64_t b_row = out_words / g.n2;
    const uint64_t b_col = out_words % g.n2;
    const uint64_t full_tail_row = (out_words + g.n2 - 1ULL) / g.n2;
    bool fault_injected = false;
    bool tail_dirty = false;
    uint32_t has_flag_mask[2] = {0U, 0U};

    run_double_buffered_tiles(
        col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t s, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            has_flag_mask[s] = 0U;
            const uint64_t c0 = col_tiles[t].first;
            const uint64_t cw = col_tiles[t].second;
            mat_a.read_col_tile(c0, cw, pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(g.n1 * cw) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t s, size_t t, uint64_t* d_buf) {
            const uint64_t c0 = col_tiles[t].first;
            const uint64_t cw = col_tiles[t].second;
            ctx_.col_inverse_tile(prime_idx, d_buf, cw, stream_compute_);

            if (inject_tail_fault && !fault_injected && full_tail_row < g.n1) {
                const uint64_t tail_elem = (g.n1 - 1ULL) * cw;
                k_bailey_inject_fault<<<1, 1, 0, stream_compute_>>>(d_buf, tail_elem);
                ck_cuda(cudaGetLastError(), "k_bailey_inject_fault");
                fault_injected = true;
            }
            if (full_tail_row < g.n1) {
                has_flag_mask[s] |= 1U;
                ctx_.launch_check_tail_zero(d_buf, full_tail_row * cw, g.n1 * cw,
                                            d_tail_flags_ + s * 2ULL, stream_compute_);
                ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL, d_tail_flags_ + s * 2ULL,
                                        sizeof(uint32_t), cudaMemcpyDeviceToHost, stream_compute_),
                        "copy tail flag 0");
            }
            if (b_col != 0ULL && (c0 + cw) > b_col && b_row < g.n1) {
                const uint64_t local_start = (c0 >= b_col) ? 0ULL : (b_col - c0);
                if (inject_tail_fault && !fault_injected) {
                    k_bailey_inject_fault<<<1, 1, 0, stream_compute_>>>(
                        d_buf + b_row * cw, local_start);
                    ck_cuda(cudaGetLastError(), "k_bailey_inject_fault boundary");
                    fault_injected = true;
                }
                has_flag_mask[s] |= 2U;
                ctx_.launch_check_tail_zero(d_buf + b_row * cw, local_start, cw,
                                            d_tail_flags_ + s * 2ULL + 1ULL, stream_compute_);
                ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL + 1ULL,
                                        d_tail_flags_ + s * 2ULL + 1ULL, sizeof(uint32_t),
                                        cudaMemcpyDeviceToHost, stream_compute_),
                        "copy tail flag 1");
            }
        },
        [&](size_t s, size_t t) {
            if ((has_flag_mask[s] & 1U) != 0U && h_tail_flags_[s * 2ULL] != 0U) {
                tail_dirty = true;
            }
            if ((has_flag_mask[s] & 2U) != 0U && h_tail_flags_[s * 2ULL + 1ULL] != 0U) {
                tail_dirty = true;
            }
            if (!tail_dirty) {
                if (out_residue != nullptr && !use_spill) {
                    const uint64_t c0 = col_tiles[t].first;
                    const uint64_t cw = col_tiles[t].second;
                    const uint64_t* src_tile = h_pin_[s];
                    parallel_for_range(
                        0ULL, static_cast<size_t>(std::min<uint64_t>(g.n1, full_tail_row)),
                        [&](size_t r_lo, size_t r_hi) {
                            for (size_t r = r_lo; r < r_hi; ++r) {
                                const uint64_t row_off = static_cast<uint64_t>(r) * g.n2 + c0;
                                if (row_off >= out_words) {
                                    break;
                                }
                                const uint64_t copy_n = std::min<uint64_t>(cw, out_words - row_off);
                                std::memcpy(out_residue + row_off, &src_tile[r * cw],
                                            static_cast<size_t>(copy_n) * sizeof(uint64_t));
                            }
                        },
                        eff_threads, 256ULL);
                } else {
                    mat_a.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s],
                                         eff_threads);
                }
            }
        });
    sample_vram_delta(baseline_free_vram_, peak_delta);

    if (out_peak_vram_delta != nullptr) {
        *out_peak_vram_delta = peak_delta;
    }
    if (tail_dirty) {
        throw BaileyAbortError(3, "verification failed: k_check_tail_zero detected non-zero coefficient (bailey C(iii))");
    }
    if (out_residue != nullptr && use_spill) {
        mat_a.extract_prefix(out_words, out_residue, eff_threads);
    }
}

size_t Bailey4StepExecutor::square_bigint(const uint64_t* a, uint64_t la,
                                          fib::common::Aligned4KBuffer<uint64_t>& out,
                                          size_t num_threads,
                                          const std::function<void()>& on_input_consumed,
                                          bool inject_tail_fault,
                                          uint64_t* out_peak_vram_delta,
                                          BaileyPlanInfo* out_info) {
    if (la == 0ULL) {
        out.reset();
        return 0ULL;
    }
    const uint64_t out_words = 2ULL * la;
    const uint64_t nfft = next_5smooth(std::max<uint64_t>(1024ULL, out_words));
    ensure_configured(nfft);
    const size_t eff_threads =
        (num_threads == 0ULL) ? fib::common::StealPool::default_hw_threads() : num_threads;
    const NttGeometry& g = ctx_.geometry();

    const uint64_t cap_words = out_words + 8ULL;
    fib::common::Aligned4KBuffer<uint64_t> r1(static_cast<size_t>(cap_words), false);
    std::memset(r1.data() + out_words, 0, 8ULL * sizeof(uint64_t));
    fib::common::Aligned4KBuffer<uint64_t> r2(static_cast<size_t>(out_words), false);

    uint64_t peak_delta = 0ULL;
    for (int j = 0; j < 2; ++j) {
        uint64_t prime_peak = 0ULL;
        run_single_prime_square(j, a, la, nfft, out_words, (j == 0) ? r1.data() : r2.data(),
                                eff_threads, (inject_tail_fault && j == 0), &prime_peak,
                                (j == 0) ? out_info : nullptr);
        if (prime_peak > peak_delta) {
            peak_delta = prime_peak;
        }
    }

    // Prime 2 (p3): stream into HostMatrixStorage and Garner directly over r1/r2.
    const uint64_t p3 = fib::cuda::kPrimeP[2];
    const uint64_t matrix_bytes = g.n * sizeof(uint64_t);
    const uint64_t avail_ram = query_host_mem_available_bytes();
    const uint64_t pending_res = 2ULL * out_words * sizeof(uint64_t);
    const uint64_t eff_avail = (avail_ram > pending_res) ? (avail_ram - pending_res) : 0ULL;
    const bool use_spill =
        (avail_ram != 0ULL) && (matrix_bytes >= (2ULL << 30)) && (eff_avail < matrix_bytes + (3ULL << 30));

    HostMatrixStorage mat_p3;
    mat_p3.allocate(g.n1, g.n2, use_spill, spill_dir_, "bailey_p3", slot_words_);

    const uint64_t col_align = use_spill ? mat_p3.blk_w() : 32ULL;
    const uint64_t row_align = use_spill ? mat_p3.blk_r() : 1ULL;
    const uint64_t tile_cols = pick_tile_cols(g.n1, g.n2, slot_words_, col_align);
    const uint64_t tile_rows = pick_tile_rows(g.n1, g.n2, slot_words_, row_align);

    std::vector<std::pair<uint64_t, uint64_t>> col_tiles;
    std::vector<std::pair<uint64_t, uint64_t>> row_tiles;
    build_col_tiles(g.n2, tile_cols, col_tiles);
    build_row_tiles(g.n1, tile_rows, row_tiles);

    run_double_buffered_tiles(
        col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            pack_reduced_col_tile(a, la, p3, g.n1, g.n2, col_tiles[t].first, col_tiles[t].second,
                                  pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(g.n1 * col_tiles[t].second) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t, size_t t, uint64_t* d_buf) {
            ctx_.col_forward_tile(2, d_buf, col_tiles[t].second, stream_compute_);
        },
        [&](size_t s, size_t t) {
            mat_p3.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s], eff_threads);
        });
    if (on_input_consumed) {
        on_input_consumed();
    }
    sample_vram_delta(baseline_free_vram_, peak_delta);

    run_double_buffered_tiles(
        row_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            mat_p3.read_row_tile(row_tiles[t].first, row_tiles[t].second, pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(row_tiles[t].second * g.n2) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t, size_t t, uint64_t* d_buf) {
            ctx_.row_square_roundtrip_tile(2, d_buf, row_tiles[t].first, row_tiles[t].second,
                                           stream_compute_);
        },
        [&](size_t s, size_t t) {
            mat_p3.write_row_tile(row_tiles[t].first, row_tiles[t].second, h_pin_[s], eff_threads);
        });
    sample_vram_delta(baseline_free_vram_, peak_delta);

    const uint64_t b_row = out_words / g.n2;
    const uint64_t b_col = out_words % g.n2;
    const uint64_t full_tail_row = (out_words + g.n2 - 1ULL) / g.n2;
    bool tail_dirty = false;
    uint32_t has_flag_mask[2] = {0U, 0U};

    run_double_buffered_tiles(
        col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_, h_pin_,
        [&](size_t s, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
            has_flag_mask[s] = 0U;
            mat_p3.read_col_tile(col_tiles[t].first, col_tiles[t].second, pin_dst, eff_threads);
            const size_t bytes = static_cast<size_t>(g.n1 * col_tiles[t].second) * sizeof(uint64_t);
            h2d_b = bytes;
            d2h_b = bytes;
        },
        [&](size_t s, size_t t, uint64_t* d_buf) {
            const uint64_t c0 = col_tiles[t].first;
            const uint64_t cw = col_tiles[t].second;
            ctx_.col_inverse_tile(2, d_buf, cw, stream_compute_);
            if (full_tail_row < g.n1) {
                has_flag_mask[s] |= 1U;
                ctx_.launch_check_tail_zero(d_buf, full_tail_row * cw, g.n1 * cw,
                                            d_tail_flags_ + s * 2ULL, stream_compute_);
                ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL, d_tail_flags_ + s * 2ULL,
                                        sizeof(uint32_t), cudaMemcpyDeviceToHost, stream_compute_),
                        "copy p3 tail flag 0");
            }
            if (b_col != 0ULL && (c0 + cw) > b_col && b_row < g.n1) {
                const uint64_t local_start = (c0 >= b_col) ? 0ULL : (b_col - c0);
                has_flag_mask[s] |= 2U;
                ctx_.launch_check_tail_zero(d_buf + b_row * cw, local_start, cw,
                                            d_tail_flags_ + s * 2ULL + 1ULL, stream_compute_);
                ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL + 1ULL,
                                        d_tail_flags_ + s * 2ULL + 1ULL, sizeof(uint32_t),
                                        cudaMemcpyDeviceToHost, stream_compute_),
                        "copy p3 tail flag 1");
            }
        },
        [&](size_t s, size_t t) {
            if ((has_flag_mask[s] & 1U) != 0U && h_tail_flags_[s * 2ULL] != 0U) {
                tail_dirty = true;
            }
            if ((has_flag_mask[s] & 2U) != 0U && h_tail_flags_[s * 2ULL + 1ULL] != 0U) {
                tail_dirty = true;
            }
            if (!tail_dirty) {
                mat_p3.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s],
                                      eff_threads);
            }
        });
    sample_vram_delta(baseline_free_vram_, peak_delta);
    if (out_peak_vram_delta != nullptr) {
        *out_peak_vram_delta = peak_delta;
    }
    if (tail_dirty) {
        throw BaileyAbortError(3, "verification failed: k_check_tail_zero detected non-zero coefficient (bailey p3)");
    }

    mat_p3.garner_inplace_over_r1(out_words, r1, r2, eff_threads);
    r2.reset();
    size_t trimmed = static_cast<size_t>(out_words);
    while (trimmed > 0ULL && r1[trimmed - 1ULL] == 0ULL) {
        --trimmed;
    }
    out = std::move(r1);
    return trimmed;
}

size_t Bailey4StepExecutor::mul_bigint(const uint64_t* a, uint64_t la, const uint64_t* b,
                                       uint64_t lb, fib::common::Aligned4KBuffer<uint64_t>& out,
                                       size_t num_threads,
                                       const std::function<void()>& on_input_consumed,
                                       bool inject_tail_fault,
                                       uint64_t* out_peak_vram_delta,
                                       BaileyPlanInfo* out_info) {
    if (la == 0ULL || lb == 0ULL) {
        out.reset();
        return 0ULL;
    }
    if (a == b && la == lb) {
        return square_bigint(a, la, out, num_threads, on_input_consumed, inject_tail_fault,
                             out_peak_vram_delta, out_info);
    }

    const uint64_t out_words = la + lb;
    const uint64_t nfft = next_5smooth(std::max<uint64_t>(1024ULL, out_words));
    ensure_configured(nfft);
    const size_t eff_threads =
        (num_threads == 0ULL) ? fib::common::StealPool::default_hw_threads() : num_threads;
    const NttGeometry& g = ctx_.geometry();

    const uint64_t matrix_bytes = g.n * sizeof(uint64_t);
    const uint64_t avail_ram = query_host_mem_available_bytes();
    const uint64_t pending_res = 2ULL * out_words * sizeof(uint64_t);
    const uint64_t eff_avail = (avail_ram > pending_res) ? (avail_ram - pending_res) : 0ULL;
    const bool use_spill =
        (avail_ram != 0ULL) && ((2ULL * matrix_bytes) >= (2ULL << 30)) &&
        (eff_avail < (2ULL * matrix_bytes) + (3ULL << 30));

    HostMatrixStorage mat_a;
    HostMatrixStorage mat_b;
    mat_a.allocate(g.n1, g.n2, use_spill, spill_dir_, "bailey_ma", slot_words_);
    mat_b.allocate(g.n1, g.n2, use_spill, spill_dir_, "bailey_mb", slot_words_);

    const uint64_t col_align = use_spill ? mat_a.blk_w() : 32ULL;
    const uint64_t row_align = use_spill ? mat_a.blk_r() : 1ULL;
    const uint64_t tile_cols = pick_tile_cols(g.n1, g.n2, slot_words_, col_align);
    const uint64_t tile_rows = pick_tile_rows(g.n1, g.n2, slot_words_ / 2ULL, row_align);

    if (out_info != nullptr) {
        *out_info = inspect_geometry(nfft, slot_words_);
        out_info->tile_cols = tile_cols;
        out_info->tile_rows_mul = tile_rows;
        out_info->device_twiddle_bytes = ctx_.device_twiddle_bytes();
    }

    std::vector<std::pair<uint64_t, uint64_t>> col_tiles;
    std::vector<std::pair<uint64_t, uint64_t>> row_tiles;
    build_col_tiles(g.n2, tile_cols, col_tiles);
    build_row_tiles(g.n1, tile_rows, row_tiles);

    const uint64_t cap_words = out_words + 8ULL;
    fib::common::Aligned4KBuffer<uint64_t> r1(static_cast<size_t>(cap_words), false);
    std::memset(r1.data() + out_words, 0, 8ULL * sizeof(uint64_t));
    fib::common::Aligned4KBuffer<uint64_t> r2(static_cast<size_t>(out_words), false);
    uint64_t peak_delta = 0ULL;
    sample_vram_delta(baseline_free_vram_, peak_delta);

    const uint64_t b_row = out_words / g.n2;
    const uint64_t b_col = out_words % g.n2;
    const uint64_t full_tail_row = (out_words + g.n2 - 1ULL) / g.n2;

    for (int j = 0; j < 3; ++j) {
        const uint64_t p_val = fib::cuda::kPrimeP[j];

        // Pass 1 for A and B separately into mat_a / mat_b.
        for (int op_idx = 0; op_idx < 2; ++op_idx) {
            const uint64_t* src_ptr = (op_idx == 0) ? a : b;
            const uint64_t src_len = (op_idx == 0) ? la : lb;
            HostMatrixStorage& dst_mat = (op_idx == 0) ? mat_a : mat_b;
            run_double_buffered_tiles(
                col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_,
                h_pin_,
                [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
                    pack_reduced_col_tile(src_ptr, src_len, p_val, g.n1, g.n2, col_tiles[t].first,
                                          col_tiles[t].second, pin_dst, eff_threads);
                    const size_t bytes =
                        static_cast<size_t>(g.n1 * col_tiles[t].second) * sizeof(uint64_t);
                    h2d_b = bytes;
                    d2h_b = bytes;
                },
                [&](size_t, size_t t, uint64_t* d_buf) {
                    ctx_.col_forward_tile(j, d_buf, col_tiles[t].second, stream_compute_);
                },
                [&](size_t s, size_t t) {
                    dst_mat.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s],
                                           eff_threads);
                });
        }
        if (j == 2 && on_input_consumed) {
            on_input_consumed();
        }
        sample_vram_delta(baseline_free_vram_, peak_delta);

        // Pass 2 (fused): Row-tile forward(A), forward(B), pointwise_mul, inverse(A) in 1 PCIe A/R.
        run_double_buffered_tiles(
            row_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_,
            h_pin_,
            [&](size_t, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
                const uint64_t r0 = row_tiles[t].first;
                const uint64_t cr = row_tiles[t].second;
                const uint64_t elems = cr * g.n2;
                mat_a.read_row_tile(r0, cr, pin_dst, eff_threads);
                mat_b.read_row_tile(r0, cr, pin_dst + elems, eff_threads);
                h2d_b = static_cast<size_t>(2ULL * elems) * sizeof(uint64_t);
                d2h_b = static_cast<size_t>(elems) * sizeof(uint64_t);
            },
            [&](size_t, size_t t, uint64_t* d_buf) {
                const uint64_t r0 = row_tiles[t].first;
                const uint64_t cr = row_tiles[t].second;
                const uint64_t elems = cr * g.n2;
                ctx_.row_mul_roundtrip_tile(j, d_buf, d_buf + elems, r0, cr, stream_compute_);
            },
            [&](size_t s, size_t t) {
                mat_a.write_row_tile(row_tiles[t].first, row_tiles[t].second, h_pin_[s],
                                     eff_threads);
            });
        sample_vram_delta(baseline_free_vram_, peak_delta);

        // Pass 3: Column-tile inverse + k_check_tail_zero.
        bool fault_injected = false;
        bool tail_dirty = false;
        uint32_t has_flag_mask[2] = {0U, 0U};
        uint64_t* dst_res = (j == 0) ? r1.data() : (j == 1) ? r2.data() : nullptr;

        run_double_buffered_tiles(
            col_tiles.size(), stream_dma_, stream_compute_, ev_h2d_, ev_comp_, ev_d2h_, d_tile_,
            h_pin_,
            [&](size_t s, size_t t, uint64_t* pin_dst, size_t& h2d_b, size_t& d2h_b) {
                has_flag_mask[s] = 0U;
                mat_a.read_col_tile(col_tiles[t].first, col_tiles[t].second, pin_dst, eff_threads);
                const size_t bytes =
                    static_cast<size_t>(g.n1 * col_tiles[t].second) * sizeof(uint64_t);
                h2d_b = bytes;
                d2h_b = bytes;
            },
            [&](size_t s, size_t t, uint64_t* d_buf) {
                const uint64_t c0 = col_tiles[t].first;
                const uint64_t cw = col_tiles[t].second;
                ctx_.col_inverse_tile(j, d_buf, cw, stream_compute_);
                if (inject_tail_fault && j == 0 && !fault_injected && full_tail_row < g.n1) {
                    k_bailey_inject_fault<<<1, 1, 0, stream_compute_>>>(d_buf, (g.n1 - 1ULL) * cw);
                    ck_cuda(cudaGetLastError(), "k_bailey_inject_fault mul");
                    fault_injected = true;
                }
                if (full_tail_row < g.n1) {
                    has_flag_mask[s] |= 1U;
                    ctx_.launch_check_tail_zero(d_buf, full_tail_row * cw, g.n1 * cw,
                                                d_tail_flags_ + s * 2ULL, stream_compute_);
                    ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL, d_tail_flags_ + s * 2ULL,
                                            sizeof(uint32_t), cudaMemcpyDeviceToHost,
                                            stream_compute_),
                            "copy mul tail flag 0");
                }
                if (b_col != 0ULL && (c0 + cw) > b_col && b_row < g.n1) {
                    const uint64_t local_start = (c0 >= b_col) ? 0ULL : (b_col - c0);
                    if (inject_tail_fault && j == 0 && !fault_injected) {
                        k_bailey_inject_fault<<<1, 1, 0, stream_compute_>>>(
                            d_buf + b_row * cw, local_start);
                        ck_cuda(cudaGetLastError(), "k_bailey_inject_fault mul boundary");
                        fault_injected = true;
                    }
                    has_flag_mask[s] |= 2U;
                    ctx_.launch_check_tail_zero(d_buf + b_row * cw, local_start, cw,
                                                d_tail_flags_ + s * 2ULL + 1ULL, stream_compute_);
                    ck_cuda(cudaMemcpyAsync(h_tail_flags_ + s * 2ULL + 1ULL,
                                            d_tail_flags_ + s * 2ULL + 1ULL, sizeof(uint32_t),
                                            cudaMemcpyDeviceToHost, stream_compute_),
                            "copy mul tail flag 1");
                }
            },
            [&](size_t s, size_t t) {
                if ((has_flag_mask[s] & 1U) != 0U && h_tail_flags_[s * 2ULL] != 0U) {
                    tail_dirty = true;
                }
                if ((has_flag_mask[s] & 2U) != 0U && h_tail_flags_[s * 2ULL + 1ULL] != 0U) {
                    tail_dirty = true;
                }
                if (!tail_dirty) {
                    if (dst_res != nullptr && !use_spill) {
                        const uint64_t c0 = col_tiles[t].first;
                        const uint64_t cw = col_tiles[t].second;
                        const uint64_t* src_tile = h_pin_[s];
                        parallel_for_range(
                            0ULL, static_cast<size_t>(std::min<uint64_t>(g.n1, full_tail_row)),
                            [&](size_t r_lo, size_t r_hi) {
                                for (size_t r = r_lo; r < r_hi; ++r) {
                                    const uint64_t row_off = static_cast<uint64_t>(r) * g.n2 + c0;
                                    if (row_off >= out_words) {
                                        break;
                                    }
                                    const uint64_t copy_n =
                                        std::min<uint64_t>(cw, out_words - row_off);
                                    std::memcpy(dst_res + row_off, &src_tile[r * cw],
                                                static_cast<size_t>(copy_n) * sizeof(uint64_t));
                                }
                            },
                            eff_threads, 256ULL);
                    } else {
                        mat_a.write_col_tile(col_tiles[t].first, col_tiles[t].second, h_pin_[s],
                                             eff_threads);
                    }
                }
            });
        sample_vram_delta(baseline_free_vram_, peak_delta);
        if (tail_dirty) {
            throw BaileyAbortError(3, "verification failed: k_check_tail_zero detected non-zero coefficient (bailey mul)");
        }
        if (dst_res != nullptr && use_spill) {
            mat_a.extract_prefix(out_words, dst_res, eff_threads);
        }
    }

    mat_b.release();
    mat_a.garner_inplace_over_r1(out_words, r1, r2, eff_threads);
    r2.reset();
    size_t trimmed = static_cast<size_t>(out_words);
    while (trimmed > 0ULL && r1[trimmed - 1ULL] == 0ULL) {
        --trimmed;
    }
    out = std::move(r1);
    if (out_peak_vram_delta != nullptr) {
        *out_peak_vram_delta = peak_delta;
    }
    return trimmed;
}

} // namespace fib::cuda3p
