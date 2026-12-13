#include "cpu_ops.hpp"
#include "digest_3hash.hpp"
#include "fibc_io.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"
#include "sci_stream.hpp"
#include "stream_formats.hpp"

#include <algorithm>
#include <array>
#include <atomic>
#include <chrono>
#include <cstdint>
#include <cstring>
#include <memory>
#include <ostream>
#include <string>
#include <vector>

namespace fib::cpu {

namespace {

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point start, Clock::time_point end) noexcept {
    return std::chrono::duration<double, std::milli>(end - start).count();
}

struct StreamChunkAgg {
    uint64_t count = 0ULL;
    uint64_t bf512_count = 0ULL;
    common::Digest3Hash digest{};
    common::detail::SciU128 last_q{};
    uint64_t last_e10 = 0ULL;
    bool has_last = false;
};

[[nodiscard]] int run_stream_mod(const StreamJob& job, const common::ModulusSpec& spec,
                                 size_t eff_threads, bool mode_b,
                                 std::unique_ptr<common::DirectFileWriter>& data_writer,
                                 std::unique_ptr<common::DirectFileWriter>& ipc_writer,
                                 std::ostream& out, std::ostream& err) {
    const uint64_t span = job.end - job.start;
    const uint64_t total_terms = span + 1ULL;
    const bool emit_file = (job.format == StreamOutFormat::Mod);

    auto t0 = Clock::now();
    // Use fixed chunk size independent of eff_threads so 1T == 4T == 12T == 24T always matches.
    constexpr uint64_t kChunkTerms = 65536ULL;
    const size_t num_chunks = static_cast<size_t>((total_terms + kChunkTerms - 1ULL) / kChunkTerms);
    std::vector<common::Digest3Hash> chunk_digests(num_chunks);

    auto raw_sink = [&](const uint8_t* bytes, size_t len) -> bool {
        if (len == 0ULL) {
            return true;
        }
        if (mode_b) {
            out.write(reinterpret_cast<const char*>(bytes), static_cast<std::streamsize>(len));
            return out.good();
        }
        return data_writer->write_all(bytes, len);
    };

    std::unique_ptr<common::FibmStreamWriter<decltype(raw_sink)>> fibm_writer;
    if (emit_file) {
        fibm_writer =
            std::make_unique<common::FibmStreamWriter<decltype(raw_sink)>>(spec, job.start, job.end,
                                                                           raw_sink);
        if (!fibm_writer->begin()) {
            err << "fibcpugpu-cpu: failed to write FIBM header\n";
            return 4;
        }
    }

    auto ring_sink = [&](const uint8_t* bytes, size_t len) -> bool {
        return fibm_writer->push_raw_bytes(bytes, len);
    };
    std::unique_ptr<common::OrderedRingBuffer<decltype(ring_sink)>> ring;
    if (emit_file) {
        ring = std::make_unique<common::OrderedRingBuffer<decltype(ring_sink)>>(
            std::max<size_t>(32ULL, 2ULL * eff_threads), ring_sink);
    }

    // For pure digest across large counts (> num_chunks or huge chunk loops), parallelize chunk-wise.
    size_t min_blk = emit_file ? 1ULL : std::max<size_t>(1ULL, num_chunks / (eff_threads * 4ULL + 1ULL));
    common::parallel_steal(num_chunks, min_blk, eff_threads, [&](size_t c_lo, size_t c_hi) {
        std::vector<uint8_t> pkt;
        for (size_t c = c_lo; c < c_hi; ++c) {
            uint64_t c_start = job.start + static_cast<uint64_t>(c) * kChunkTerms;
            uint64_t rem = total_terms - static_cast<uint64_t>(c) * kChunkTerms;
            uint64_t len = std::min<uint64_t>(kChunkTerms, rem);

            auto [a, b] = common::fib_pair_mod_spec(c_start, spec);
            common::Digest3Hash d{};

            if (emit_file) {
                pkt.resize(static_cast<size_t>(len) * spec.word_bytes);
                uint8_t* dst = pkt.data();
                for (uint64_t i = 0ULL; i < len; ++i) {
                    uint64_t k = c_start + i;
                    d.add_term(k, a);
                    for (uint8_t bidx = 0U; bidx < spec.word_bytes; ++bidx) {
                        *dst++ = static_cast<uint8_t>((a >> (bidx * 8U)) & 0xffU);
                    }
                    uint64_t nxt = common::mod_add_step(a, b, spec);
                    a = b;
                    b = nxt;
                }
                chunk_digests[c] = d;
                if (!ring->push(c, std::move(pkt))) {
                    break;
                }
            } else {
                for (uint64_t i = 0ULL; i < len; ++i) {
                    uint64_t k = c_start + i;
                    d.add_term(k, a);
                    uint64_t nxt = common::mod_add_step(a, b, spec);
                    a = b;
                    b = nxt;
                }
                chunk_digests[c] = d;
            }
        }
    });

    if (emit_file && (!ring->ok())) {
        if (data_writer) {
            data_writer->close_abort();
        }
        err << "fibcpugpu-cpu: failed streaming FIBM output\n";
        return 4;
    }

    std::string sha256_file;
    if (emit_file) {
        if (!fibm_writer->finish(sha256_file)) {
            if (data_writer) {
                data_writer->close_abort();
            }
            err << "fibcpugpu-cpu: failed to finalize FIBM SHA-256 footer\n";
            return 4;
        }
        if (data_writer && !data_writer->finish_and_close()) {
            err << "fibcpugpu-cpu: failed to close FIBM file\n";
            return 4;
        }
        if (mode_b) {
            out.flush();
            if (!out.good()) {
                err << "fibcpugpu-cpu: failed to flush stdout stream\n";
                return 4;
            }
        }
    }

    common::Digest3Hash total_digest{};
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        total_digest.merge(chunk_digests[c]);
    }
    auto t1 = Clock::now();
    double compute_ms = elapsed_ms(t0, t1);

    std::string done_line = common::format_done_stream_line(
        total_terms, compute_ms, /*last_sci=*/"", (job.format == StreamOutFormat::Digest),
        total_digest.hex_triplet(), /*include_bf512=*/true, /*bf512_count=*/0ULL,
        mode_b ? std::string{} : sha256_file);

    if (done_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: DONE exceeds 2048 bytes\n";
        return 3;
    }
    if (mode_b) {
        std::string line = done_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size()) || !ipc_writer->finish_and_close()) {
            ipc_writer->close_abort();
            err << "fibcpugpu-cpu: failed to write DONE to --ipc-out\n";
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

[[nodiscard]] int run_stream_sci(const StreamJob& job, size_t eff_threads, bool mode_b,
                                 std::unique_ptr<common::DirectFileWriter>& data_writer,
                                 std::unique_ptr<common::DirectFileWriter>& ipc_writer,
                                 std::ostream& out, std::ostream& err) {
    if (job.end > common::kMaxSciStreamN) {
        err << "fibcpugpu-cpu: sci-stream end=" << job.end << " exceeds 5.26T preflight bound\n";
        return 4;
    }

    const uint64_t total_terms = (job.end - job.start) + 1ULL;
    const bool emit_text = (job.format == StreamOutFormat::Sci);
    const bool emit_bin = (job.format == StreamOutFormat::SciBin);
    const bool emit_data = emit_text || emit_bin;

    // Fixed chunk width (multiple of 64) independent of eff_threads => 1T == 4T == 12T == 24T!
    const uint64_t chunk_terms = (total_terms > 2000000ULL) ? 65536ULL : 8192ULL;
    const size_t num_chunks = static_cast<size_t>((total_terms + chunk_terms - 1ULL) / chunk_terms);
    std::vector<StreamChunkAgg> chunk_aggs(num_chunks);

    auto raw_sink = [&](const uint8_t* bytes, size_t len) -> bool {
        if (len == 0ULL) {
            return true;
        }
        if (mode_b) {
            out.write(reinterpret_cast<const char*>(bytes), static_cast<std::streamsize>(len));
            return out.good();
        }
        return data_writer->write_all(bytes, len);
    };

    std::unique_ptr<common::FibsStreamWriter<decltype(raw_sink)>> fibs_writer;
    if (emit_bin) {
        fibs_writer = std::make_unique<common::FibsStreamWriter<decltype(raw_sink)>>(
            static_cast<uint8_t>(job.precision), job.start, job.end, raw_sink);
    }

    auto ring_sink = [&](const uint8_t* bytes, size_t len) -> bool {
        if (emit_text) {
            return raw_sink(bytes, len);
        }
        // Unpack 24-byte (q.lo, q.hi, e_out) tuples emitted in order by chunk workers
        constexpr size_t kEntryBytes = 24ULL;
        for (size_t off = 0ULL; off + kEntryBytes <= len; off += kEntryBytes) {
            uint64_t lo = 0ULL, hi = 0ULL, e_out = 0ULL;
            std::memcpy(&lo, bytes + off, 8ULL);
            std::memcpy(&hi, bytes + off + 8ULL, 8ULL);
            std::memcpy(&e_out, bytes + off + 16ULL, 8ULL);
            if (!fibs_writer->push_term({hi, lo}, e_out)) {
                return false;
            }
        }
        return true;
    };

    std::unique_ptr<common::OrderedRingBuffer<decltype(ring_sink)>> ring;
    if (emit_data) {
        ring = std::make_unique<common::OrderedRingBuffer<decltype(ring_sink)>>(
            std::max<size_t>(32ULL, 2ULL * eff_threads), ring_sink);
    }

    auto t0 = Clock::now();
    std::atomic<bool> all_slices_ok{true};
    common::parallel_steal(num_chunks, 1ULL, eff_threads, [&](size_t c_lo, size_t c_hi) {
        for (size_t c = c_lo; c < c_hi; ++c) {
            uint64_t c_start = job.start + static_cast<uint64_t>(c) * chunk_terms;
            uint64_t rem = total_terms - static_cast<uint64_t>(c) * chunk_terms;
            uint64_t len = std::min<uint64_t>(chunk_terms, rem);
            uint64_t c_end = c_start + len - 1ULL;

            common::SciStreamStats st{};
            std::vector<uint8_t> pkt;
            if (emit_text) {
                pkt.reserve(static_cast<size_t>(len) * static_cast<size_t>(job.precision + 18));
            } else if (emit_bin) {
                pkt.reserve(static_cast<size_t>(len) * 24ULL);
            }

            bool ok = common::run_sci_stream_slice(
                c_start, c_end, job.precision, st,
                [&](uint64_t /*k*/, common::detail::SciU128 q, uint64_t e_out) -> bool {
                    if (emit_text) {
                        std::string line = common::format_sci_from_qe(q, e_out, job.precision);
                        pkt.insert(pkt.end(), line.begin(), line.end());
                        pkt.push_back('\n');
                    } else if (emit_bin) {
                        size_t old_sz = pkt.size();
                        pkt.resize(old_sz + 24ULL);
                        std::memcpy(pkt.data() + old_sz, &q.lo, 8ULL);
                        std::memcpy(pkt.data() + old_sz + 8ULL, &q.hi, 8ULL);
                        std::memcpy(pkt.data() + old_sz + 16ULL, &e_out, 8ULL);
                    }
                    return true;
                });

            chunk_aggs[c].count = st.count;
            chunk_aggs[c].bf512_count = st.bf512_fallbacks;
            chunk_aggs[c].digest = st.digest;
            chunk_aggs[c].last_q = st.last_q;
            chunk_aggs[c].last_e10 = st.last_e10;
            chunk_aggs[c].has_last = (st.count > 0ULL);

            if (!ok) {
                all_slices_ok.store(false, std::memory_order_relaxed);
                if (ring) {
                    ring->abort();
                }
                break;
            }
            if (emit_data && !ring->push(c, std::move(pkt))) {
                break;
            }
        }
    });

    if (!all_slices_ok.load(std::memory_order_relaxed) || (emit_data && !ring->ok())) {
        if (data_writer) {
            data_writer->close_abort();
        }
        err << "fibcpugpu-cpu: failed streaming sci output\n";
        return 4;
    }

    std::string sha256_file;
    if (emit_bin) {
        if (!fibs_writer->finish(sha256_file)) {
            if (data_writer) {
                data_writer->close_abort();
            }
            err << "fibcpugpu-cpu: failed to finalize FIBS SHA-256 footer\n";
            return 4;
        }
    }
    if (data_writer && !data_writer->finish_and_close()) {
        err << "fibcpugpu-cpu: failed to close output file\n";
        return 4;
    }
    if (emit_data && mode_b) {
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cpu: failed to flush stdout stream\n";
            return 4;
        }
    }

    uint64_t total_count = 0ULL;
    uint64_t total_bf512 = 0ULL;
    common::Digest3Hash total_digest{};
    common::detail::SciU128 last_q{};
    uint64_t last_e10 = 0ULL;
    for (size_t c = 0ULL; c < num_chunks; ++c) {
        total_count += chunk_aggs[c].count;
        total_bf512 += chunk_aggs[c].bf512_count;
        total_digest.merge(chunk_aggs[c].digest);
        if (chunk_aggs[c].has_last) {
            last_q = chunk_aggs[c].last_q;
            last_e10 = chunk_aggs[c].last_e10;
        }
    }
    std::string last_sci = common::format_sci_from_qe(last_q, last_e10, job.precision);
    auto t1 = Clock::now();
    double compute_ms = elapsed_ms(t0, t1);

    std::string done_line = common::format_done_stream_line(
        total_count, compute_ms, last_sci, (job.format == StreamOutFormat::Digest),
        total_digest.hex_triplet(), /*include_bf512=*/true, total_bf512,
        mode_b ? std::string{} : sha256_file);

    if (done_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: DONE exceeds 2048 bytes\n";
        return 3;
    }
    if (mode_b) {
        std::string line = done_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size()) || !ipc_writer->finish_and_close()) {
            ipc_writer->close_abort();
            err << "fibcpugpu-cpu: failed to write DONE to --ipc-out\n";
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

} // namespace

int run_stream_worker(const StreamJob& job, std::ostream& out, std::ostream& err) {
    if (job.start > job.end) {
        err << "fibcpugpu-cpu: invalid stream start > end\n";
        return 2;
    }
    if (job.start == 0ULL && job.end == UINT64_MAX) {
        err << "fibcpugpu-cpu: stream range overflows uint64\n";
        return 2;
    }
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cpu: invalid precision\n";
        return 2;
    }
    if (job.modulus_set && job.format != StreamOutFormat::Mod &&
        job.format != StreamOutFormat::Digest) {
        err << "fibcpugpu-cpu: --modulus forbidden with selected format\n";
        return 2;
    }
    if (job.precision_set && job.format == StreamOutFormat::Mod) {
        err << "fibcpugpu-cpu: --precision forbidden with --format mod\n";
        return 2;
    }
    if (job.format == StreamOutFormat::Digest && job.precision_set && job.modulus_set) {
        err << "fibcpugpu-cpu: --precision and --modulus mutually exclusive under digest\n";
        return 2;
    }

    common::ModulusSpec mod_spec{};
    if (!common::parse_modulus_spec(job.modulus, mod_spec)) {
        err << "fibcpugpu-cpu: invalid --modulus " << job.modulus << "\n";
        return 2;
    }

    const bool is_sci = (job.format == StreamOutFormat::Sci || job.format == StreamOutFormat::SciBin ||
                         (job.format == StreamOutFormat::Digest && job.precision_set));
    if (is_sci && job.end > common::kMaxSciStreamN) {
        err << "fibcpugpu-cpu: sci-stream end=" << job.end << " exceeds 5.26T preflight bound\n";
        return 4;
    }

    const size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    const bool mode_b = !job.ipc_out_path.empty();
    const bool need_data = (job.format != StreamOutFormat::Digest);

    if (need_data && !mode_b && job.out_path.empty()) {
        err << "fibcpugpu-cpu: Mode A stream output requires --out path\n";
        return 4;
    }

    std::unique_ptr<common::DirectFileWriter> ipc_writer;
    std::unique_ptr<common::DirectFileWriter> data_writer;

    std::string init_line =
        common::format_init_stream_line("cpu-stream", "stream", job.start, job.end, 1ULL, false);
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

    if (need_data && !mode_b) {
        data_writer = std::make_unique<common::DirectFileWriter>(256ULL * 1024ULL);
        bool allow_direct =
            (job.format == StreamOutFormat::SciBin || job.format == StreamOutFormat::Mod);
        if (!data_writer->open(job.out_path, /*excl=*/false, allow_direct)) {
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cpu: failed to open data output " << job.out_path << "\n";
            return 4;
        }
    }

    if (is_sci) {
        return run_stream_sci(job, eff_threads, mode_b, data_writer, ipc_writer, out, err);
    }
    return run_stream_mod(job, mod_spec, eff_threads, mode_b, data_writer, ipc_writer, out, err);
}

} // namespace fib::cpu
