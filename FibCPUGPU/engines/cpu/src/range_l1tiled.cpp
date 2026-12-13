#include "cpu_ops.hpp"
#include "fibc_io.hpp"
#include "l1_tiled.hpp"
#include "mul_sub.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <memory>
#include <ostream>
#include <string>
#include <vector>

namespace fib::cpu {

common::LargeMulHook default_cpu_ntt_hook() noexcept;

namespace {

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point start, Clock::time_point end) noexcept {
    return std::chrono::duration<double, std::milli>(end - start).count();
}

struct ShardSlice {
    uint64_t start_k = 0ULL;
    uint64_t terms = 0ULL;
    size_t seq_offset = 0ULL;
};

[[nodiscard]] std::vector<ShardSlice> partition_range_shards(uint64_t start, uint64_t end,
                                                             size_t num_threads,
                                                             size_t tile_k) {
    uint64_t total_terms = (end - start) + 1ULL;
    size_t num_shards = 1ULL;
    // Split into parallel shards when enough work exists per thread to amortize seeding.
    if (num_threads > 1ULL && total_terms >= num_threads * 16ULL) {
        num_shards = std::min<size_t>(num_threads, static_cast<size_t>(total_terms / 16ULL));
    }
    // Never spin extra threads when terms fit in a single tiny range < 256 at small N
    if (end < 4096ULL && total_terms < 256ULL) {
        num_shards = 1ULL;
    }

    std::vector<ShardSlice> shards(num_shards);
    uint64_t base_q = total_terms / num_shards;
    uint64_t rem = total_terms % num_shards;
    uint64_t cur = start;
    size_t seq_acc = 0ULL;
    for (size_t s = 0ULL; s < num_shards; ++s) {
        uint64_t len = base_q + ((s < rem) ? 1ULL : 0ULL);
        shards[s].start_k = cur;
        shards[s].terms = len;
        shards[s].seq_offset = seq_acc;
        // Number of L1-Tiled tiles for this shard (used for strict OrderedRingBuffer seq ordering)
        size_t n_tiles = static_cast<size_t>((len + tile_k - 1ULL) / tile_k);
        seq_acc += n_tiles;
        cur += len;
    }
    return shards;
}

[[nodiscard]] std::vector<uint8_t> serialize_fibc_tile(const uint64_t* k_vals, size_t count,
                                                       const std::vector<std::vector<uint64_t>>& frames,
                                                       const std::vector<uint64_t>& bitlens) {
    size_t total_bytes = 0ULL;
    for (size_t i = 0ULL; i < count; ++i) {
        total_bytes += common::kFibcHeaderSize + frames[i].size() * sizeof(uint64_t);
    }
    std::vector<uint8_t> buf(total_bytes);
    size_t pos = 0ULL;
    for (size_t i = 0ULL; i < count; ++i) {
        common::encode_fibc_header(buf.data() + pos, k_vals[i], bitlens[i]);
        pos += common::kFibcHeaderSize;
        if (!frames[i].empty()) {
            size_t b = frames[i].size() * sizeof(uint64_t);
            std::memcpy(buf.data() + pos, frames[i].data(), b);
            pos += b;
        }
    }
    return buf;
}

[[nodiscard]] std::vector<uint8_t> serialize_sci_tile(const std::vector<std::string>& scis) {
    size_t total = 0ULL;
    for (const auto& s : scis) {
        total += s.size() + 1ULL;
    }
    std::vector<uint8_t> buf;
    buf.reserve(total);
    for (const auto& s : scis) {
        buf.insert(buf.end(), s.begin(), s.end());
        buf.push_back('\n');
    }
    return buf;
}

} // namespace

int run_range_worker(const RangeJob& job, std::ostream& out, std::ostream& err) {
    if (job.start > job.end) {
        err << "fibcpugpu-cpu: invalid range start > end\n";
        return 2;
    }
    if (job.step == 0ULL) {
        err << "fibcpugpu-cpu: invalid step == 0\n";
        return 2;
    }
    if (job.start == 0ULL && job.end == UINT64_MAX) {
        err << "fibcpugpu-cpu: range count overflows uint64\n";
        return 2;
    }
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cpu: invalid precision\n";
        return 2;
    }

    const size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    const common::LargeMulHook hook =
        (job.ntt_hook != nullptr) ? job.ntt_hook : default_cpu_ntt_hook();

    std::string init_line = common::format_init_stream_line(
        "cpu-l1tiled", job.is_stride ? "stride" : "range", job.start, job.end, job.step, true);

    // Mode B (--ipc-out != "") reserves stdout for raw data stream (`bin`/`sci`),
    // while Mode A writes IPC JSONL directly to `out` (stdout) and binary/sci data to `--out`.
    const bool mode_b = !job.ipc_out_path.empty();
    std::unique_ptr<common::DirectFileWriter> ipc_writer;
    if (mode_b) {
        ipc_writer = std::make_unique<common::DirectFileWriter>(16ULL * 1024ULL);
        if (!ipc_writer->open(job.ipc_out_path, /*excl=*/false, /*allow_direct=*/false)) {
            err << "fibcpugpu-cpu: failed to open --ipc-out " << job.ipc_out_path << "\n";
            return 4;
        }
        std::string line = init_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size())) {
            err << "fibcpugpu-cpu: failed to write INIT to --ipc-out\n";
            return 4;
        }
    } else {
        out << init_line << '\n';
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cpu: failed to write INIT\n";
            return 4;
        }
    }

    // Configure output data sink when --format bin or --format sci
    std::unique_ptr<common::DirectFileWriter> data_writer;
    const bool emit_data =
        (job.format == common::RangeOutFormat::Bin || job.format == common::RangeOutFormat::Sci);
    if (emit_data && !mode_b) {
        if (job.out_path.empty()) {
            err << "fibcpugpu-cpu: Mode A bin/sci requires --out path\n";
            return 4;
        }
        data_writer = std::make_unique<common::DirectFileWriter>(256ULL * 1024ULL);
        bool allow_direct = (job.format == common::RangeOutFormat::Bin);
        if (!data_writer->open(job.out_path, /*excl=*/false, allow_direct)) {
            err << "fibcpugpu-cpu: failed to open data output " << job.out_path << "\n";
            return 4;
        }
    }

    auto sink_fn = [&](const uint8_t* bytes, size_t len) -> bool {
        if (len == 0ULL) {
            return true;
        }
        if (mode_b) {
            out.write(reinterpret_cast<const char*>(bytes), static_cast<std::streamsize>(len));
            return out.good();
        }
        return data_writer->write_all(bytes, len);
    };

    common::OrderedRingBuffer<decltype(sink_fn)> ring(16ULL, sink_fn);

    // Phase 1: Partition & Seed Shards in parallel
    auto t_seed0 = Clock::now();
    std::vector<ShardSlice> shards =
        partition_range_shards(job.start, job.end, eff_threads, job.tile_k);
    const size_t n_shards = shards.size();

    struct SeedPair {
        std::vector<uint64_t> fk;
        std::vector<uint64_t> fkp1;
        size_t na = 0ULL;
        size_t nb = 0ULL;
    };
    std::vector<SeedPair> seeds(n_shards);

    // Seed each shard concurrently if multiple shards exist; for large ranges (start >= 200k
    // and small span <= 200k like FM-09 1B..1B+4096), compute F(start) ONCE using all threads
    // (3x64b NTT) and advance shards in parallel by small Q^offset to avoid 24x NTT RAM blowup.
    if (n_shards > 1ULL && job.start >= 200000ULL && (job.end - job.start) <= 200000ULL) {
        auto f_base = common::compute_fibonacci_takahashi(job.start, eff_threads, hook, job.ntt_ctx);
        std::vector<uint64_t> f_base_p1(std::max(f_base.fn.size(), f_base.fnm1.size()) + 1ULL, 0ULL);
        size_t len_p1 = common::add_limbs(f_base.fn.data(), f_base.fn.size(), f_base.fnm1.data(),
                                          f_base.fnm1.size(), f_base_p1.data());
        f_base_p1.resize(len_p1);

        auto finalize_shard_buf = [&](size_t s, std::vector<uint64_t>&& a,
                                      std::vector<uint64_t>&& b) {
            size_t na = a.size();
            size_t nb = b.size();
            size_t K = std::max<size_t>(2ULL, job.tile_k);
            uint64_t sterms = shards[s].terms;
            size_t grow = (sterms > K) ? (static_cast<size_t>(sterms / 85ULL) + 32ULL)
                                       : (static_cast<size_t>(sterms / 85ULL) + 16ULL);
            size_t cap = std::max(na, nb) + grow;
            a.resize(cap, 0ULL);
            b.resize(cap, 0ULL);
            seeds[s].fk = std::move(a);
            seeds[s].fkp1 = std::move(b);
            seeds[s].na = na;
            seeds[s].nb = nb;
        };

        common::parallel_steal(n_shards - 1ULL, 1ULL, eff_threads, [&](size_t s_lo, size_t s_hi) {
            for (size_t idx = s_lo; idx < s_hi; ++idx) {
                size_t s = idx + 1ULL;
                uint64_t d = shards[s].start_k - job.start;
                auto fd_res = common::compute_fibonacci_takahashi(d, 1ULL);
                std::vector<uint64_t> fdp1(std::max(fd_res.fn.size(), fd_res.fnm1.size()) + 1ULL,
                                           0ULL);
                size_t len_fdp1 = common::add_limbs(fd_res.fn.data(), fd_res.fn.size(),
                                                    fd_res.fnm1.data(), fd_res.fnm1.size(),
                                                    fdp1.data());
                fdp1.resize(len_fdp1);

                size_t max_l = std::max(f_base.fn.size(), f_base_p1.size()) +
                               std::max({fd_res.fnm1.size(), fd_res.fn.size(), fdp1.size()}) + 4ULL;
                common::BumpArena local_arena(common::recommended_arena_words(
                    std::max(fdp1.size(), std::max(fd_res.fn.size(), size_t{64}))));

                // F(start + d)     = F(d)   * F(start+1) + F(d-1) * F(start)
                // F(start + d + 1) = F(d+1) * F(start+1) + F(d)   * F(start)
                std::vector<uint64_t> p1(max_l, 0ULL), p2(max_l, 0ULL), a_out(max_l, 0ULL),
                    b_out(max_l, 0ULL);
                size_t np1 = common::mul_dispatch(f_base_p1.data(), f_base_p1.size(),
                                                  fd_res.fn.data(), fd_res.fn.size(), p1.data(),
                                                  local_arena);
                size_t np2 = common::mul_dispatch(f_base.fn.data(), f_base.fn.size(),
                                                  fd_res.fnm1.data(), fd_res.fnm1.size(), p2.data(),
                                                  local_arena);
                size_t na = common::add_limbs(p1.data(), np1, p2.data(), np2, a_out.data());
                a_out.resize(na);

                np1 = common::mul_dispatch(f_base_p1.data(), f_base_p1.size(), fdp1.data(),
                                           fdp1.size(), p1.data(), local_arena);
                np2 = common::mul_dispatch(f_base.fn.data(), f_base.fn.size(), fd_res.fn.data(),
                                           fd_res.fn.size(), p2.data(), local_arena);
                size_t nb = common::add_limbs(p1.data(), np1, p2.data(), np2, b_out.data());
                b_out.resize(nb);

                finalize_shard_buf(s, std::move(a_out), std::move(b_out));
            }
        });

        finalize_shard_buf(0ULL, std::move(f_base.fn), std::move(f_base_p1));
    } else {
        auto seed_one = [&](size_t s) {
            size_t inner_threads = (n_shards == 1ULL) ? eff_threads : 1ULL;
            uint64_t sk = shards[s].start_k;
            auto fk_res =
                common::compute_fibonacci_takahashi(sk, inner_threads, hook, job.ntt_ctx);
            std::vector<uint64_t> fkp1;
            if (sk == 0ULL) {
                fkp1 = {1ULL};
            } else {
                fkp1.resize(std::max(fk_res.fn.size(), fk_res.fnm1.size()) + 1ULL, 0ULL);
                size_t len = common::add_limbs(fk_res.fn.data(), fk_res.fn.size(),
                                               fk_res.fnm1.data(), fk_res.fnm1.size(), fkp1.data());
                fkp1.resize(len);
            }
            size_t na = fk_res.fn.size();
            size_t nb = fkp1.size();
            size_t K = std::max<size_t>(2ULL, job.tile_k);
            uint64_t sterms = shards[s].terms;
            size_t grow = (sterms > K) ? (static_cast<size_t>(sterms / 85ULL) + 32ULL)
                                       : (static_cast<size_t>(sterms / 85ULL) + 16ULL);
            size_t cap = std::max(na, nb) + grow;
            fk_res.fn.resize(cap, 0ULL);
            fkp1.resize(cap, 0ULL);
            seeds[s].fk = std::move(fk_res.fn);
            seeds[s].fkp1 = std::move(fkp1);
            seeds[s].na = na;
            seeds[s].nb = nb;
        };

        if (n_shards == 1ULL) {
            seed_one(0ULL);
        } else {
            common::parallel_steal(n_shards, 1ULL, eff_threads, [&](size_t lo, size_t hi) {
                for (size_t s = lo; s < hi; ++s) {
                    seed_one(s);
                }
            });
        }
    }
    auto t_seed1 = Clock::now();
    double seed_ms = elapsed_ms(t_seed0, t_seed1);

    // Phase 2: Parallel L1-Tiled sweep across shards
    common::L1TiledConfig l1_cfg;
    l1_cfg.tile_s = job.tile_s;
    l1_cfg.tile_k = job.tile_k;
    l1_cfg.num_threads = eff_threads;
    l1_cfg.emit_step = static_cast<size_t>(job.step);
    l1_cfg.format = job.format;
    l1_cfg.precision = job.precision;

    std::vector<common::L1TiledResult> shard_res(n_shards);

    auto t_step0 = Clock::now();
    auto run_one_shard = [&](size_t s) {
        size_t tile_idx = 0ULL;
        const size_t base_seq = shards[s].seq_offset;

        auto bin_emit = [&](const uint64_t* k_vals, size_t count,
                            const std::vector<std::vector<uint64_t>>& frames,
                            const std::vector<uint64_t>& bitlens) -> bool {
            std::vector<uint8_t> pkt = serialize_fibc_tile(k_vals, count, frames, bitlens);
            return ring.push(base_seq + tile_idx++, std::move(pkt));
        };

        auto sci_emit = [&](const std::vector<std::string>& scis) -> bool {
            std::vector<uint8_t> pkt = serialize_sci_tile(scis);
            return ring.push(base_seq + tile_idx++, std::move(pkt));
        };

        // Note: if step > 1 and a tile happens to emit 0 items (only if step > K, which cannot happen
        // in Regime 1 step <= 12 since K >= 2), bin_emit/sci_emit is always called once per tile.
        // Still, when emit_data == true & a tile skips all items (unused here since step<=12, K>=2),
        // push empty chunk to keep ring sequence numbers contiguous!
        using BinFn = std::function<bool(const uint64_t*, size_t,
                                         const std::vector<std::vector<uint64_t>>&,
                                         const std::vector<uint64_t>&)>;
        using SciFn = std::function<bool(const std::vector<std::string>&)>;
        shard_res[s] = common::run_l1_tiled_shard_inplace(
            shards[s].start_k, shards[s].terms, seeds[s].fk, seeds[s].na, seeds[s].fkp1,
            seeds[s].nb, l1_cfg, job.start,
            (job.format == common::RangeOutFormat::Bin) ? BinFn(bin_emit) : BinFn(),
            (job.format == common::RangeOutFormat::Sci) ? SciFn(sci_emit) : SciFn());
    };

    if (n_shards == 1ULL) {
        run_one_shard(0ULL);
    } else {
        common::parallel_steal(n_shards, 1ULL, eff_threads, [&](size_t lo, size_t hi) {
            for (size_t s = lo; s < hi; ++s) {
                run_one_shard(s);
            }
        });
    }
    auto t_step1 = Clock::now();
    double step_ms = elapsed_ms(t_step0, t_step1);

    if (emit_data && !ring.ok()) {
        if (data_writer) {
            data_writer->close_abort();
        }
        err << "fibcpugpu-cpu: output write failed\n";
        return 4;
    }

    if (data_writer && !data_writer->finish_and_close()) {
        err << "fibcpugpu-cpu: failed to sync/close data file\n";
        return 4;
    }
    if (mode_b) {
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cpu: failed to flush stdout stream\n";
            return 4;
        }
    }

    // Aggregate counts, total_bits, last term info, and 3-hash digest strictly across shards.
    uint64_t total_count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_bitlen = 0ULL;
    std::string last_sci = "0";
    common::Digest3Hash total_digest{};

    for (size_t s = 0ULL; s < n_shards; ++s) {
        total_count += shard_res[s].count;
        total_bits += shard_res[s].total_bits;
        total_digest.merge(shard_res[s].digest);
        if (shard_res[s].count > 0ULL) {
            last_bitlen = shard_res[s].last_bitlen;
            last_sci = shard_res[s].last_sci;
        }
    }

    std::array<std::string, 3> digest_hex{
        common::Digest3Hash::hex16(total_digest.xor64),
        common::Digest3Hash::hex16(total_digest.sum64),
        common::Digest3Hash::hex16(total_digest.indexed_mix_xor64),
    };
    std::string done_line = common::format_done_range_line(
        total_count, seed_ms, step_ms, last_bitlen, last_sci, total_bits,
        (job.format == common::RangeOutFormat::Digest), digest_hex);

    if (done_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: DONE exceeds 2048 bytes\n";
        return 3;
    }

    if (mode_b) {
        std::string line = done_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size()) || !ipc_writer->finish_and_close()) {
            ipc_writer->close_abort();
            err << "fibcpugpu-cpu: failed to flush DONE to --ipc-out\n";
            return 4;
        }
    } else {
        out << done_line << '\n';
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cpu: failed to write DONE\n";
            return 4;
        }
    }
    return 0;
}

} // namespace fib::cpu
