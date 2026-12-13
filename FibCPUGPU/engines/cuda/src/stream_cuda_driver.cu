#include "stream_cuda_ops.hpp"

#include "fibc_io.hpp"
#include "protocol_jsonl.hpp"
#include "stream_formats.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <cstdint>
#include <cstring>
#include <cuda_runtime.h>
#include <memory>
#include <string>
#include <vector>

namespace fib::cuda {

namespace {

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point t0, Clock::time_point t1) noexcept {
    return std::chrono::duration<double, std::milli>(t1 - t0).count();
}

[[nodiscard]] bool cuda_ok(cudaError_t err, const char* what, std::ostream& err_out) {
    if (err == cudaSuccess) {
        return true;
    }
    err_out << "fibcpugpu-cuda: " << what << ": " << cudaGetErrorString(err) << "\n";
    return false;
}

[[nodiscard]] int emit_done_line(bool mode_b,
                                 std::unique_ptr<common::DirectFileWriter>& ipc_writer,
                                 std::ostream& out, std::ostream& err, uint64_t total_count,
                                 double compute_ms, const std::string& last_sci,
                                 bool include_digest, const std::array<std::string, 3>& digest_hex,
                                 uint64_t bf512_count, const std::string& sha256_file) {
    std::string done_line = common::format_done_stream_line(
        total_count, compute_ms, last_sci, include_digest, digest_hex,
        /*include_bf512=*/true, bf512_count, mode_b ? std::string{} : sha256_file);

    if (done_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: DONE exceeds 2048 bytes\n";
        return 3;
    }
    if (mode_b) {
        std::string line = done_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size()) || !ipc_writer->finish_and_close()) {
            ipc_writer->close_abort();
            err << "fibcpugpu-cuda: failed to write DONE to --ipc-out\n";
            return 4;
        }
    } else {
        out << done_line << '\n';
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cuda: failed to write DONE\n";
            return 4;
        }
    }
    return 0;
}

[[nodiscard]] int run_stream_cuda_mod(const CudaStreamJob& job, const common::ModulusSpec& spec,
                                      bool mode_b,
                                      std::unique_ptr<common::DirectFileWriter>& data_writer,
                                      std::unique_ptr<common::DirectFileWriter>& ipc_writer,
                                      std::ostream& out, std::ostream& err) {
    const uint64_t total_terms = (job.end - job.start) + 1ULL;
    const bool emit_file = (job.format == StreamOutFormat::Mod);

    if (!emit_file) {
        auto t0 = Clock::now();
        CudaDigestResult res{};
        constexpr int kModGrid = 240;
        constexpr int kModBlock = 256;
        if (!run_cuda_mod_blockadd_digest(job.start, total_terms, spec, kModGrid, kModBlock,
                                          /*raw_xor_only=*/false, res, err)) {
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            return 4;
        }
        auto t1 = Clock::now();
        double compute_ms = elapsed_ms(t0, t1);
        return emit_done_line(mode_b, ipc_writer, out, err, total_terms, compute_ms, "",
                              /*include_digest=*/true, res.digest.hex_triplet(), 0ULL, "");
    }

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

    common::FibmStreamWriter<decltype(raw_sink)> fibm_writer(spec, job.start, job.end, raw_sink);
    if (!fibm_writer.begin()) {
        if (data_writer) {
            data_writer->close_abort();
        }
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: failed to write FIBM header\n";
        return 4;
    }

    constexpr uint64_t kModChunkTerms = 4194304ULL;
    const uint64_t cap_terms = std::min<uint64_t>(total_terms, kModChunkTerms);
    const size_t cap_bytes = static_cast<size_t>(cap_terms) * spec.word_bytes;
    void* d_out = nullptr;
    if (!cuda_ok(cudaMalloc(&d_out, std::max<size_t>(cap_bytes, 8ULL)), "cudaMalloc mod vram",
                 err)) {
        if (data_writer) {
            data_writer->close_abort();
        }
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        return 4;
    }
    std::vector<uint8_t> host_buf(cap_bytes);

    auto t0 = Clock::now();
    bool ok = true;
    for (uint64_t off = 0ULL; off < total_terms;) {
        uint64_t len = std::min<uint64_t>(cap_terms, total_terms - off);
        uint64_t c_start = job.start + off;
        double chunk_ms = 0.0;
        int grid = static_cast<int>(std::min<uint64_t>(1024ULL, std::max<uint64_t>(1ULL, (len + 8191ULL) / 8192ULL)));
        if (!run_cuda_mod_leapfrog32_vram(c_start, len, spec, d_out, grid, 256, chunk_ms, err)) {
            ok = false;
            break;
        }
        size_t copy_bytes = static_cast<size_t>(len) * spec.word_bytes;
        if (!cuda_ok(cudaMemcpy(host_buf.data(), d_out, copy_bytes, cudaMemcpyDeviceToHost),
                     "cudaMemcpy D2H mod stream", err)) {
            ok = false;
            break;
        }
        if (!fibm_writer.push_raw_bytes(host_buf.data(), copy_bytes)) {
            err << "fibcpugpu-cuda: failed writing FIBM payload bytes\n";
            ok = false;
            break;
        }
        off += len;
    }
    (void)cudaFree(d_out);

    if (!ok) {
        if (data_writer) {
            data_writer->close_abort();
        }
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        return 4;
    }

    std::string sha256_file;
    if (!fibm_writer.finish(sha256_file)) {
        if (data_writer) {
            data_writer->close_abort();
        }
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: failed to finalize FIBM SHA-256 footer\n";
        return 4;
    }
    if (data_writer && !data_writer->finish_and_close()) {
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: failed to close FIBM file\n";
        return 4;
    }
    if (mode_b) {
        out.flush();
        if (!out.good()) {
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cuda: failed to flush stdout stream\n";
            return 4;
        }
    }

    auto t1 = Clock::now();
    double compute_ms = elapsed_ms(t0, t1);
    return emit_done_line(mode_b, ipc_writer, out, err, total_terms, compute_ms, "",
                          /*include_digest=*/false, {}, 0ULL, sha256_file);
}

[[nodiscard]] int run_stream_cuda_sci(const CudaStreamJob& job, bool mode_b,
                                      std::unique_ptr<common::DirectFileWriter>& data_writer,
                                      std::unique_ptr<common::DirectFileWriter>& ipc_writer,
                                      std::ostream& out, std::ostream& err) {
    const uint64_t total_terms = (job.end - job.start) + 1ULL;

    if (job.format == StreamOutFormat::Digest) {
        auto t0 = Clock::now();
        CudaDigestResult res{};
        const int kSciGrid = (job.precision <= 18) ? 180 : 360;
        constexpr int kSciBlock = 128;
        if (!run_cuda_sci_digest(job.start, job.end, job.precision, kSciGrid, kSciBlock, 0ULL,
                                 UINT64_MAX, res, err)) {
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            return 4;
        }
        auto t1 = Clock::now();
        double compute_ms = elapsed_ms(t0, t1);
        std::string last_sci = common::format_sci_from_qe(res.last_q, res.last_e10, job.precision);
        return emit_done_line(mode_b, ipc_writer, out, err, total_terms, compute_ms, last_sci,
                              /*include_digest=*/true, res.digest.hex_triplet(), res.bf512_count,
                              "");
    }

    const bool emit_text = (job.format == StreamOutFormat::Sci);
    const bool emit_bin = (job.format == StreamOutFormat::SciBin);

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

    std::string text_buf;
    if (emit_text) {
        text_buf.reserve(65536ULL);
    }
    auto flush_text = [&]() -> bool {
        if (text_buf.empty()) {
            return true;
        }
        bool ok = raw_sink(reinterpret_cast<const uint8_t*>(text_buf.data()), text_buf.size());
        text_buf.clear();
        return ok;
    };

    auto t0 = Clock::now();
    uint64_t total_bf512 = 0ULL;
    common::detail::SciU128 last_q{};
    uint64_t last_e10 = 0ULL;

    if (job.start <= 250ULL) {
        uint64_t p_end = std::min<uint64_t>(job.end, 250ULL);
        common::SciStreamStats st{};
        bool ok_p = common::run_sci_stream_slice(
            job.start, p_end, job.precision, st,
            [&](uint64_t /*k*/, common::detail::SciU128 q, uint64_t e_out) -> bool {
                if (emit_text) {
                    std::string line = common::format_sci_from_qe(q, e_out, job.precision);
                    text_buf.append(line);
                    text_buf.push_back('\n');
                    if (text_buf.size() >= 65536ULL) {
                        return flush_text();
                    }
                    return true;
                }
                return fibs_writer->push_term(q, e_out);
            });
        if (!ok_p) {
            if (data_writer) {
                data_writer->close_abort();
            }
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cuda: failed prefix sci-stream\n";
            return 4;
        }
        total_bf512 += st.bf512_fallbacks;
        if (st.count > 0ULL) {
            last_q = st.last_q;
            last_e10 = st.last_e10;
        }
    }

    if (job.end > 250ULL) {
        uint64_t gpu_start = std::max<uint64_t>(job.start, 251ULL);
        uint64_t gpu_total = (job.end - gpu_start) + 1ULL;
        const bool use_u192 = (job.precision >= 19);
        constexpr uint64_t kSciChunkTerms = 4194304ULL;
        const uint64_t cap = std::min<uint64_t>(gpu_total, kSciChunkTerms);

        uint64_t* d_q_lo = nullptr;
        uint64_t* d_q_hi = nullptr;
        uint64_t* d_e_out = nullptr;
        bool alloc_ok =
            cuda_ok(cudaMalloc(&d_q_lo, static_cast<size_t>(cap) * sizeof(uint64_t)),
                    "cudaMalloc d_q_lo", err) &&
            cuda_ok(cudaMalloc(&d_e_out, static_cast<size_t>(cap) * sizeof(uint64_t)),
                    "cudaMalloc d_e_out", err) &&
            (!use_u192 ||
             cuda_ok(cudaMalloc(&d_q_hi, static_cast<size_t>(cap) * sizeof(uint64_t)),
                     "cudaMalloc d_q_hi", err));
        if (!alloc_ok) {
            if (d_q_lo != nullptr) {
                (void)cudaFree(d_q_lo);
            }
            if (d_q_hi != nullptr) {
                (void)cudaFree(d_q_hi);
            }
            if (d_e_out != nullptr) {
                (void)cudaFree(d_e_out);
            }
            if (data_writer) {
                data_writer->close_abort();
            }
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            return 4;
        }

        std::vector<uint64_t> h_q_lo(static_cast<size_t>(cap));
        std::vector<uint64_t> h_e_out(static_cast<size_t>(cap));
        std::vector<uint64_t> h_q_hi(use_u192 ? static_cast<size_t>(cap) : 0ULL);

        bool gpu_ok = true;
        for (uint64_t off = 0ULL; off < gpu_total;) {
            uint64_t len = std::min<uint64_t>(cap, gpu_total - off);
            uint64_t c_start = gpu_start + off;
            int grid = static_cast<int>(
                std::min<uint64_t>(512ULL, std::max<uint64_t>(1ULL, (len + 255ULL) / 256ULL)));
            uint64_t chunk_bf = 0ULL;
            double chunk_ms = 0.0;
            if (!run_cuda_sci_smem_transpose_vram(c_start, len, job.precision, d_q_lo,
                                                  use_u192 ? d_q_hi : nullptr, d_e_out, &chunk_bf,
                                                  grid, 0ULL, chunk_ms, err)) {
                gpu_ok = false;
                break;
            }
            total_bf512 += chunk_bf;

            size_t copy_bytes = static_cast<size_t>(len) * sizeof(uint64_t);
            if (!cuda_ok(cudaMemcpy(h_q_lo.data(), d_q_lo, copy_bytes, cudaMemcpyDeviceToHost),
                         "cudaMemcpy D2H q_lo", err) ||
                !cuda_ok(cudaMemcpy(h_e_out.data(), d_e_out, copy_bytes, cudaMemcpyDeviceToHost),
                         "cudaMemcpy D2H e_out", err) ||
                (use_u192 &&
                 !cuda_ok(cudaMemcpy(h_q_hi.data(), d_q_hi, copy_bytes, cudaMemcpyDeviceToHost),
                          "cudaMemcpy D2H q_hi", err))) {
                gpu_ok = false;
                break;
            }

            for (size_t i = 0ULL; i < static_cast<size_t>(len); ++i) {
                common::detail::SciU128 q{use_u192 ? h_q_hi[i] : 0ULL, h_q_lo[i]};
                uint64_t e_out = h_e_out[i];
                if (emit_text) {
                    std::string line = common::format_sci_from_qe(q, e_out, job.precision);
                    text_buf.append(line);
                    text_buf.push_back('\n');
                    if (text_buf.size() >= 65536ULL && !flush_text()) {
                        gpu_ok = false;
                        break;
                    }
                } else if (!fibs_writer->push_term(q, e_out)) {
                    gpu_ok = false;
                    break;
                }
                if (i + 1ULL == static_cast<size_t>(len)) {
                    last_q = q;
                    last_e10 = e_out;
                }
            }
            if (!gpu_ok) {
                break;
            }
            off += len;
        }

        (void)cudaFree(d_q_lo);
        if (d_q_hi != nullptr) {
            (void)cudaFree(d_q_hi);
        }
        (void)cudaFree(d_e_out);

        if (!gpu_ok) {
            if (data_writer) {
                data_writer->close_abort();
            }
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cuda: failed streaming sci GPU output\n";
            return 4;
        }
    }

    if (emit_text && !flush_text()) {
        if (data_writer) {
            data_writer->close_abort();
        }
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: failed flushing sci text buffer\n";
        return 4;
    }

    std::string sha256_file;
    if (emit_bin) {
        if (!fibs_writer->finish(sha256_file)) {
            if (data_writer) {
                data_writer->close_abort();
            }
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cuda: failed to finalize FIBS SHA-256 footer\n";
            return 4;
        }
    }
    if (data_writer && !data_writer->finish_and_close()) {
        if (ipc_writer) {
            ipc_writer->close_abort();
        }
        err << "fibcpugpu-cuda: failed to close output file\n";
        return 4;
    }
    if (mode_b) {
        out.flush();
        if (!out.good()) {
            if (ipc_writer) {
                ipc_writer->close_abort();
            }
            err << "fibcpugpu-cuda: failed to flush stdout stream\n";
            return 4;
        }
    }

    std::string last_sci = common::format_sci_from_qe(last_q, last_e10, job.precision);
    auto t1 = Clock::now();
    double compute_ms = elapsed_ms(t0, t1);
    return emit_done_line(mode_b, ipc_writer, out, err, total_terms, compute_ms, last_sci,
                          /*include_digest=*/false, {}, total_bf512, sha256_file);
}

} // namespace

int run_stream_cuda_worker(const CudaStreamJob& job, std::ostream& out, std::ostream& err) {
    if (job.start > job.end) {
        err << "fibcpugpu-cuda: invalid stream start > end\n";
        return 2;
    }
    if (job.start == 0ULL && job.end == UINT64_MAX) {
        err << "fibcpugpu-cuda: stream range overflows uint64\n";
        return 2;
    }
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cuda: invalid precision\n";
        return 2;
    }
    if (job.modulus_set && job.format != StreamOutFormat::Mod &&
        job.format != StreamOutFormat::Digest) {
        err << "fibcpugpu-cuda: --modulus forbidden with selected format\n";
        return 2;
    }
    if (job.precision_set && job.format == StreamOutFormat::Mod) {
        err << "fibcpugpu-cuda: --precision forbidden with --format mod\n";
        return 2;
    }
    if (job.format == StreamOutFormat::Digest && job.precision_set && job.modulus_set) {
        err << "fibcpugpu-cuda: --precision and --modulus mutually exclusive under digest\n";
        return 2;
    }

    common::ModulusSpec mod_spec{};
    if (!common::parse_modulus_spec(job.modulus, mod_spec)) {
        err << "fibcpugpu-cuda: invalid --modulus " << job.modulus << "\n";
        return 2;
    }

    const bool is_sci = (job.format == StreamOutFormat::Sci || job.format == StreamOutFormat::SciBin ||
                         (job.format == StreamOutFormat::Digest && job.precision_set));
    if (is_sci && job.end > common::kMaxSciStreamN) {
        err << "fibcpugpu-cuda: sci-stream end=" << job.end << " exceeds 5.26T preflight bound\n";
        return 4;
    }

    const bool mode_b = !job.ipc_out_path.empty();
    const bool need_data = (job.format != StreamOutFormat::Digest);
    if (need_data && !mode_b && job.out_path.empty()) {
        err << "fibcpugpu-cuda: Mode A stream output requires --out path\n";
        return 4;
    }

    if (!init_cuda_device(err)) {
        return 4;
    }

    std::unique_ptr<common::DirectFileWriter> ipc_writer;
    std::unique_ptr<common::DirectFileWriter> data_writer;

    std::string init_line =
        common::format_init_stream_line("cuda-stream", "stream", job.start, job.end, 1ULL, false);
    if (mode_b) {
        ipc_writer = std::make_unique<common::DirectFileWriter>(16ULL * 1024ULL);
        if (!ipc_writer->open(job.ipc_out_path, /*excl=*/false, /*allow_direct=*/false)) {
            err << "fibcpugpu-cuda: failed to open --ipc-out " << job.ipc_out_path << "\n";
            return 4;
        }
        std::string line = init_line + '\n';
        if (!ipc_writer->write_all(line.data(), line.size())) {
            ipc_writer->close_abort();
            err << "fibcpugpu-cuda: failed to write INIT to --ipc-out\n";
            return 4;
        }
    } else {
        out << init_line << '\n';
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cuda: failed to write INIT\n";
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
            err << "fibcpugpu-cuda: failed to open data output " << job.out_path << "\n";
            return 4;
        }
    }

    if (is_sci) {
        return run_stream_cuda_sci(job, mode_b, data_writer, ipc_writer, out, err);
    }
    return run_stream_cuda_mod(job, mod_spec, mode_b, data_writer, ipc_writer, out, err);
}

} // namespace fib::cuda
