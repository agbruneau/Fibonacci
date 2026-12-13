#include "cpu_ops.hpp"
#include "carry_2pass.hpp"
#include "fibc_io.hpp"
#include "l1_tiled.hpp"
#include "mul_sub.hpp"
#include "ntt_cpu_3p64.hpp"
#include "parallel_steal.hpp"
#include "protocol_jsonl.hpp"
#include "transform_cache.hpp"

#include <algorithm>
#include <array>
#include <bit>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <memory>
#include <ostream>
#include <string>
#include <vector>

namespace fib::cpu {

common::LargeMulHook default_cpu_ntt_hook() noexcept;

namespace {

using Clock = std::chrono::steady_clock;

[[nodiscard]] double elapsed_ms(Clock::time_point s, Clock::time_point e) noexcept {
    return std::chrono::duration<double, std::milli>(e - s).count();
}

[[nodiscard]] uint64_t est_limbs(uint64_t n) noexcept {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (n <= 2ULL) {
        return 1ULL;
    }
    double bits = static_cast<double>(n) * 0.6942419136306173;
    uint64_t bl = static_cast<uint64_t>(bits);
    if (bl == 0ULL) {
        bl = 1ULL;
    }
    return (bl - 1ULL) / 64ULL + 1ULL;
}

[[nodiscard]] std::vector<uint8_t> serialize_fibc_single(uint64_t k, const std::vector<uint64_t>& fn,
                                                         uint64_t bitlen) {
    std::vector<uint8_t> out(common::kFibcHeaderSize + fn.size() * sizeof(uint64_t));
    common::encode_fibc_header(out.data(), k, bitlen);
    if (!fn.empty()) {
        std::memcpy(out.data() + common::kFibcHeaderSize, fn.data(), fn.size() * sizeof(uint64_t));
    }
    return out;
}

// Regime 2: 13 <= delta <= 92 -> 1-limb F_d, F_{d-1}, F_{d-2} (< 2^63) fused 1-pass M1,M2,M3.
void step_qdelta_1limb_fused(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b,
                             uint64_t f_dm2, uint64_t f_dm1, uint64_t f_d,
                             std::vector<uint64_t>& a_next, std::vector<uint64_t>& b_next) {
    using u128 = common::u128;
    using i128 = __int128_t;
    size_t work = std::max(a.size(), b.size()) + 2ULL;
    a_next.resize(work);
    b_next.resize(work);

    uint64_t c_ab = 0ULL;
    uint64_t c1 = 0ULL;
    uint64_t c2 = 0ULL;
    uint64_t c3 = 0ULL;
    i128 carry_sub = 0;
    uint64_t c_add = 0ULL;

    for (size_t i = 0ULL; i < work; ++i) {
        uint64_t ai = (i < a.size()) ? a[i] : 0ULL;
        uint64_t bi = (i < b.size()) ? b[i] : 0ULL;

        u128 sab = static_cast<u128>(ai) + bi + c_ab;
        uint64_t ab_i = static_cast<uint64_t>(sab);
        c_ab = static_cast<uint64_t>(sab >> 64);

        u128 p1 = static_cast<u128>(f_d) * ab_i + c1;
        uint64_t m1_i = static_cast<uint64_t>(p1);
        c1 = static_cast<uint64_t>(p1 >> 64);

        u128 p2 = static_cast<u128>(f_dm2) * ai + c2;
        uint64_t m2_i = static_cast<uint64_t>(p2);
        c2 = static_cast<uint64_t>(p2 >> 64);

        u128 p3 = static_cast<u128>(f_dm1) * bi + c3;
        uint64_t m3_i = static_cast<uint64_t>(p3);
        c3 = static_cast<uint64_t>(p3 >> 64);

        i128 diff = static_cast<i128>(static_cast<u128>(m1_i)) -
                    static_cast<i128>(static_cast<u128>(m2_i)) + carry_sub;
        uint64_t lo_a = static_cast<uint64_t>(diff);
        a_next[i] = lo_a;
        carry_sub = (diff - static_cast<i128>(static_cast<u128>(lo_a))) >> 64;

        u128 sum3 = static_cast<u128>(m1_i) + m3_i + c_add;
        b_next[i] = static_cast<uint64_t>(sum3);
        c_add = static_cast<uint64_t>(sum3 >> 64);
    }

    a_next.resize(common::trim_limbs(a_next.data(), a_next.size()));
    b_next.resize(common::trim_limbs(b_next.data(), b_next.size()));
}

// Accumulate overlap-add 5-NTT M1,M2,M3 residues for one prime Idx into full-length coeff buffers.
template <int Idx>
void accum_qdelta_ntt_prime(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b,
                            const std::vector<uint64_t>& q0, const std::vector<uint64_t>& q1,
                            const std::vector<uint64_t>& q2, uint64_t delta, size_t n_ntt,
                            size_t coeff_len, common::TransformCache* cache, bool use_cache,
                            size_t ntt_threads, std::vector<uint64_t>& r_m1,
                            std::vector<uint64_t>& r_m2, std::vector<uint64_t>& r_m3) {
    using Ops = common::detail::PrimeOps<Idx>;
    r_m1.assign(coeff_len, 0ULL);
    r_m2.assign(coeff_len, 0ULL);
    r_m3.assign(coeff_len, 0ULL);

    // Acquire transformed {hat(Q0), hat(Q1), hat(Q2)} via TransformCache or uncached forward NTTs.
    std::shared_ptr<const std::vector<uint64_t>> q_bundle;
    std::vector<uint64_t> uncached_bundle;
    const uint64_t* q_ptr = nullptr;
    if (use_cache && cache != nullptr) {
        q_bundle = common::cached_stride_q_bundle<Idx>(*cache, delta, q0.data(), q0.size(),
                                                       q1.data(), q1.size(), q2.data(), q2.size(),
                                                       n_ntt, ntt_threads);
        q_ptr = q_bundle->data();
    } else {
        uncached_bundle.assign(3ULL * n_ntt, 0ULL);
        std::vector<uint64_t> tmp;
        common::detail::pack_limbs_u32(q0.data(), q0.size(), uncached_bundle.data(), n_ntt,
                                       ntt_threads);
        common::detail::ntt_forward_4step<Idx>(uncached_bundle.data(), n_ntt, ntt_threads, tmp);
        common::detail::pack_limbs_u32(q1.data(), q1.size(), uncached_bundle.data() + n_ntt, n_ntt,
                                       ntt_threads);
        common::detail::ntt_forward_4step<Idx>(uncached_bundle.data() + n_ntt, n_ntt, ntt_threads,
                                               tmp);
        common::detail::pack_limbs_u32(q2.data(), q2.size(), uncached_bundle.data() + 2ULL * n_ntt,
                                       n_ntt, ntt_threads);
        common::detail::ntt_forward_4step<Idx>(uncached_bundle.data() + 2ULL * n_ntt, n_ntt,
                                               ntt_threads, tmp);
        q_ptr = uncached_bundle.data();
    }

    const uint64_t* hat_q0 = q_ptr;
    const uint64_t* hat_q1 = q_ptr + n_ntt;
    const uint64_t* hat_q2 = q_ptr + 2ULL * n_ntt;

    const size_t nq32 = 2ULL * std::max({q0.size(), q1.size(), q2.size()});
    const size_t max_ab32 = std::max<size_t>(1ULL, 2ULL * std::max(a.size(), b.size()));
    const size_t block_32 = (n_ntt > nq32) ? (n_ntt - nq32) : 1ULL;

    std::vector<uint64_t> hat_a(n_ntt), hat_b(n_ntt), p1(n_ntt), p2(n_ntt), p3(n_ntt), tmp;

    auto extract_slice_u32 = [](const std::vector<uint64_t>& src, size_t off32, size_t len32,
                                uint64_t* dst, size_t n_pad) {
        size_t i = 0ULL;
        for (; i < len32; ++i) {
            size_t idx = off32 + i;
            size_t w_idx = idx >> 1U;
            uint32_t w32 = 0U;
            if (w_idx < src.size()) {
                uint64_t w64 = src[w_idx];
                w32 = ((idx & 1ULL) == 0ULL) ? static_cast<uint32_t>(w64 & 0xffffffffULL)
                                             : static_cast<uint32_t>(w64 >> 32U);
            }
            dst[i] = static_cast<uint64_t>(w32);
        }
        if (i < n_pad) {
            std::fill_n(dst + i, n_pad - i, 0ULL);
        }
    };

    for (size_t off = 0ULL; off < max_ab32; off += block_32) {
        size_t slen = std::min(block_32, max_ab32 - off);
        // 2 forward NTTs per block: hat(a_blk), hat(b_blk); hat(a+b) by linearity!
        extract_slice_u32(a, off, slen, hat_a.data(), n_ntt);
        common::detail::ntt_forward_4step<Idx>(hat_a.data(), n_ntt, ntt_threads, tmp);
        extract_slice_u32(b, off, slen, hat_b.data(), n_ntt);
        common::detail::ntt_forward_4step<Idx>(hat_b.data(), n_ntt, ntt_threads, tmp);

        for (size_t i = 0ULL; i < n_ntt; ++i) {
            uint64_t ha = hat_a[i];
            uint64_t hb = hat_b[i];
            uint64_t hab = Ops::add(ha, hb);
            p1[i] = Ops::mul(hab, hat_q2[i]); // M1 = F(d)   * (a + b)
            p2[i] = Ops::mul(ha, hat_q0[i]);  // M2 = F(d-2) * a
            p3[i] = Ops::mul(hb, hat_q1[i]);  // M3 = F(d-1) * b
        }

        // 3 inverse NTTs per block
        common::inverse_ntt_prime_inplace<Idx>(p1.data(), n_ntt, ntt_threads, tmp);
        common::inverse_ntt_prime_inplace<Idx>(p2.data(), n_ntt, ntt_threads, tmp);
        common::inverse_ntt_prime_inplace<Idx>(p3.data(), n_ntt, ntt_threads, tmp);

        size_t add_len = std::min(n_ntt, coeff_len - off);
        for (size_t j = 0ULL; j < add_len; ++j) {
            r_m1[off + j] = Ops::add(r_m1[off + j], p1[j]);
            r_m2[off + j] = Ops::add(r_m2[off + j], p2[j]);
            r_m3[off + j] = Ops::add(r_m3[off + j], p3[j]);
        }
    }
}

void step_qdelta_ntt_5ntt(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b,
                          const std::vector<uint64_t>& q0, const std::vector<uint64_t>& q1,
                          const std::vector<uint64_t>& q2, uint64_t delta, size_t n_ntt,
                          common::TransformCache* cache, bool use_cache, size_t ntt_threads,
                          std::vector<uint64_t>& a_next, std::vector<uint64_t>& b_next) {
    size_t max_ab = std::max<size_t>(1ULL, std::max(a.size(), b.size()));
    size_t nq_max = std::max({q0.size(), q1.size(), q2.size()});
    size_t coeff_len = 2ULL * (max_ab + nq_max) + 2ULL;

    std::vector<uint64_t> m1_r1, m1_r2, m1_r3, m2_r1, m2_r2, m2_r3, m3_r1, m3_r2, m3_r3;
    accum_qdelta_ntt_prime<0>(a, b, q0, q1, q2, delta, n_ntt, coeff_len, cache, use_cache,
                              ntt_threads, m1_r1, m2_r1, m3_r1);
    accum_qdelta_ntt_prime<1>(a, b, q0, q1, q2, delta, n_ntt, coeff_len, cache, use_cache,
                              ntt_threads, m1_r2, m2_r2, m3_r2);
    accum_qdelta_ntt_prime<2>(a, b, q0, q1, q2, delta, n_ntt, coeff_len, cache, use_cache,
                              ntt_threads, m1_r3, m2_r3, m3_r3);

    size_t out_cap = max_ab + nq_max + 2ULL;
    std::vector<uint64_t> m1_64(out_cap), m2_64(out_cap), m3_64(out_cap);
    common::garner_carry_2pass_32to64(m1_r1.data(), m1_r2.data(), m1_r3.data(), coeff_len,
                                      m1_64.data(), out_cap, ntt_threads);
    common::garner_carry_2pass_32to64(m2_r1.data(), m2_r2.data(), m2_r3.data(), coeff_len,
                                      m2_64.data(), out_cap, ntt_threads);
    common::garner_carry_2pass_32to64(m3_r1.data(), m3_r2.data(), m3_r3.data(), coeff_len,
                                      m3_64.data(), out_cap, ntt_threads);

    size_t nm1 = common::trim_limbs(m1_64.data(), out_cap);
    size_t nm2 = common::trim_limbs(m2_64.data(), out_cap);
    size_t nm3 = common::trim_limbs(m3_64.data(), out_cap);

    a_next.resize(out_cap + 1ULL);
    size_t na_out = common::sub_limbs(m1_64.data(), nm1, m2_64.data(), nm2, a_next.data());
    a_next.resize(na_out);

    b_next.resize(out_cap + 1ULL);
    size_t nb_out = common::add_limbs(m1_64.data(), nm1, m3_64.data(), nm3, b_next.data());
    b_next.resize(nb_out);
}

// Compute {F(delta-2), F(delta-1), F(delta)} without ever touching F(94) in uint64.
void compute_q_operators(uint64_t delta, size_t ntt_threads, std::vector<uint64_t>& q0,
                         std::vector<uint64_t>& q1, std::vector<uint64_t>& q2) {
    auto hook = default_cpu_ntt_hook();
    auto r_d = common::compute_fibonacci_takahashi(delta, ntt_threads, hook);
    q2 = std::move(r_d.fn);
    q1 = std::move(r_d.fnm1);
    q0.resize(std::max(q2.size(), q1.size()) + 1ULL, 0ULL);
    size_t nq0 = common::sub_limbs(q2.data(), q2.size(), q1.data(), q1.size(), q0.data());
    q0.resize(nq0);
}

struct StrideAgg {
    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_bitlen = 0ULL;
    std::string last_sci = "0";
    common::Digest3Hash digest{};
};

} // namespace

StrideRegime3Result run_stride_regime3_ntt_chain(uint64_t start_k, uint64_t step_delta,
                                                  uint64_t count, size_t n_ntt,
                                                  common::TransformCache& cache, bool use_cache,
                                                  size_t ntt_threads) {
    StrideRegime3Result out;
    if (count == 0ULL) {
        return out;
    }
    std::vector<uint64_t> q0, q1, q2;
    compute_q_operators(step_delta, ntt_threads, q0, q1, q2);
    auto hook = default_cpu_ntt_hook();
    auto seed = common::compute_fibonacci_takahashi(start_k, ntt_threads, hook);
    std::vector<uint64_t> a = std::move(seed.fn);
    std::vector<uint64_t> b;
    if (start_k == 0ULL) {
        b = {1ULL};
    } else {
        b.resize(std::max(a.size(), seed.fnm1.size()) + 1ULL, 0ULL);
        size_t nb = common::add_limbs(a.data(), a.size(), seed.fnm1.data(), seed.fnm1.size(),
                                      b.data());
        b.resize(nb);
    }

    std::vector<uint64_t> a_next, b_next;
    for (uint64_t j = 0ULL; j < count; ++j) {
        uint64_t k = start_k + j * step_delta;
        uint64_t bl = common::limbs_bitlen(a.data(), a.size());
        out.total_bits += bl;
        out.digest.add_term(k, common::digest_val_from_limbs(bl, a.data(), a.size()));
        ++out.count;
        if (j + 1ULL < count) {
            step_qdelta_ntt_5ntt(a, b, q0, q1, q2, step_delta, n_ntt, &cache, use_cache,
                                 ntt_threads, a_next, b_next);
            a.swap(a_next);
            b.swap(b_next);
        }
    }
    out.last_fn = std::move(a);
    return out;
}

int run_stride_worker(const RangeJob& job, std::ostream& out, std::ostream& err) {
    if (job.start > job.end) {
        err << "fibcpugpu-cpu: invalid stride start > end\n";
        return 2;
    }
    if (job.step == 0ULL) {
        err << "fibcpugpu-cpu: invalid stride --step == 0\n";
        return 2;
    }
    if (job.precision < 1 || job.precision > 34) {
        err << "fibcpugpu-cpu: invalid precision\n";
        return 2;
    }

    // Regime 1: 1 <= step <= 12 -> L1-Tiled via run_range_worker!
    if (job.step <= 12ULL) {
        RangeJob rjob = job;
        rjob.is_stride = true;
        return run_range_worker(rjob, out, err);
    }

    const uint64_t span = job.end - job.start;
    const uint64_t total_emitted = span / job.step + 1ULL;
    const size_t eff_threads =
        (job.threads == 0ULL) ? common::StealPool::default_hw_threads() : job.threads;
    const common::LargeMulHook hook =
        (job.ntt_hook != nullptr) ? job.ntt_hook : default_cpu_ntt_hook();

    std::string init_line = common::format_init_stream_line("cpu-stride", "stride", job.start,
                                                             job.end, job.step, true);
    const bool mode_b = !job.ipc_out_path.empty();
    std::unique_ptr<common::DirectFileWriter> ipc_writer;
    if (mode_b) {
        ipc_writer = std::make_unique<common::DirectFileWriter>(16ULL * 1024ULL);
        if (!ipc_writer->open(job.ipc_out_path, /*excl=*/false, /*allow_direct=*/false)) {
            err << "fibcpugpu-cpu: failed to open --ipc-out " << job.ipc_out_path << "\n";
            return 4;
        }
        std::string l = init_line + '\n';
        if (!ipc_writer->write_all(l.data(), l.size())) {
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

    const bool emit_data =
        (job.format == common::RangeOutFormat::Bin || job.format == common::RangeOutFormat::Sci);
    std::unique_ptr<common::DirectFileWriter> data_writer;
    if (emit_data && !mode_b) {
        data_writer = std::make_unique<common::DirectFileWriter>(256ULL * 1024ULL);
        bool allow_direct = (job.format == common::RangeOutFormat::Bin);
        if (!data_writer->open(job.out_path, /*excl=*/false, allow_direct)) {
            err << "fibcpugpu-cpu: failed to open stride output " << job.out_path << "\n";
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

    // Select regime for step >= 13
    const uint64_t l_delta = est_limbs(job.step);
    const uint64_t l_b = std::max<uint64_t>(1ULL, est_limbs(job.end));
    const double ntt_limit = 0.5 * std::pow(static_cast<double>(l_b), 0.8);
    const bool is_regime2 = (job.step <= 92ULL);
    const bool is_regime3 =
        (!is_regime2 && total_emitted > 1ULL && static_cast<double>(l_delta) < ntt_limit &&
         total_emitted >= 4ULL * eff_threads);

    auto record_term = [&](uint64_t k, const std::vector<uint64_t>& fn, StrideAgg& agg,
                           size_t seq_id) -> bool {
        uint64_t bl = common::limbs_bitlen(fn.data(), fn.size());
        ++agg.count;
        agg.total_bits += bl;
        agg.last_bitlen = bl;
        if (job.format == common::RangeOutFormat::Digest) {
            agg.digest.add_term(k, common::digest_val_from_limbs(bl, fn.data(), fn.size()));
        }
        if (emit_data) {
            std::vector<uint8_t> pkt;
            if (job.format == common::RangeOutFormat::Bin) {
                pkt = serialize_fibc_single(k, fn, bl);
            } else {
                std::string s = common::format_scientific_limbs(fn.data(), fn.size(), bl,
                                                                job.precision);
                agg.last_sci = s;
                pkt.assign(s.begin(), s.end());
                pkt.push_back('\n');
            }
            return ring.push(seq_id, std::move(pkt));
        }
        return true;
    };

    double seed_ms = 0.0;
    double step_ms = 0.0;
    StrideAgg total_agg{};
    std::vector<uint64_t> final_fn;

    if (total_emitted == 1ULL) {
        auto t0 = Clock::now();
        auto res0 = common::compute_fibonacci_takahashi(job.start, eff_threads, hook, job.ntt_ctx);
        auto t1 = Clock::now();
        seed_ms = elapsed_ms(t0, t1);
        final_fn = res0.fn;
        (void)record_term(job.start, res0.fn, total_agg, 0ULL);
    } else if (is_regime2 || is_regime3) {
        // Partition sub-chains across shards cleanly (only parallelize when M >= 4 * P).
        size_t n_shards = 1ULL;
        if (eff_threads > 1ULL && total_emitted >= 4ULL * eff_threads && l_b <= 16384ULL) {
            n_shards = std::min<size_t>(eff_threads, static_cast<size_t>(total_emitted / 4ULL));
        }

        auto ts0 = Clock::now();
        std::vector<uint64_t> q0, q1, q2;
        if (is_regime2) {
            auto p_d = common::fib_pair_u64_strict(job.step); // safe since step <= 92
            uint64_t f_d = p_d.fk;
            uint64_t f_dm1 = p_d.fk1 - p_d.fk;
            uint64_t f_dm2 = f_d - f_dm1;
            q0 = {f_dm2};
            q1 = {f_dm1};
            q2 = {f_d};
        } else {
            compute_q_operators(job.step, (n_shards == 1ULL) ? eff_threads : 1ULL, q0, q1, q2);
        }

        struct ChainSeed {
            uint64_t start_idx = 0ULL;
            uint64_t count = 0ULL;
            std::vector<uint64_t> a;
            std::vector<uint64_t> b;
        };
        std::vector<ChainSeed> chains(n_shards);
        uint64_t q_cnt = total_emitted / n_shards;
        uint64_t r_cnt = total_emitted % n_shards;
        uint64_t idx_acc = 0ULL;
        for (size_t s = 0ULL; s < n_shards; ++s) {
            uint64_t c = q_cnt + ((s < r_cnt) ? 1ULL : 0ULL);
            chains[s].start_idx = idx_acc;
            chains[s].count = c;
            idx_acc += c;
        }
        common::parallel_steal(n_shards, 1ULL, eff_threads, [&](size_t s_lo, size_t s_hi) {
            size_t inner = (n_shards == 1ULL) ? eff_threads : 1ULL;
            for (size_t s = s_lo; s < s_hi; ++s) {
                uint64_t k0 = job.start + chains[s].start_idx * job.step;
                auto fk = common::compute_fibonacci_takahashi(k0, inner, hook, job.ntt_ctx);
                chains[s].a = std::move(fk.fn);
                if (k0 == 0ULL) {
                    chains[s].b = {1ULL};
                } else {
                    chains[s].b.resize(std::max(chains[s].a.size(), fk.fnm1.size()) + 1ULL, 0ULL);
                    size_t nb = common::add_limbs(chains[s].a.data(), chains[s].a.size(),
                                                  fk.fnm1.data(), fk.fnm1.size(),
                                                  chains[s].b.data());
                    chains[s].b.resize(nb);
                }
            }
        });
        auto ts1 = Clock::now();
        seed_ms = elapsed_ms(ts0, ts1);

        // Step phase: Regime 2 fused 1-pass OR Regime 3 5-NTT + TransformCache REV-14
        common::TransformCache cache(common::kDefaultTransformCacheBytes);
        const size_t nq32 = 2ULL * std::max({q0.size(), q1.size(), q2.size()});
        const size_t max_b32 = 2ULL * static_cast<size_t>(l_b);
        size_t n_ntt = 0ULL;
        if (is_regime3) {
            if (max_b32 + nq32 + 4ULL <= 16384ULL) {
                n_ntt = std::bit_ceil(max_b32 + nq32 + 4ULL);
            } else {
                n_ntt = std::bit_ceil(std::max<size_t>(2ULL * nq32 + 64ULL, 4096ULL));
            }
        }

        std::vector<StrideAgg> aggs(n_shards);
        std::vector<uint64_t> last_fn_of_last;
        auto tp0 = Clock::now();
        auto run_chain = [&](size_t s) {
            size_t ntt_t = (n_shards == 1ULL) ? eff_threads : 1ULL;
            std::vector<uint64_t> a = std::move(chains[s].a);
            std::vector<uint64_t> b = std::move(chains[s].b);
            std::vector<uint64_t> a_next, b_next;
            for (uint64_t j = 0ULL; j < chains[s].count; ++j) {
                uint64_t global_j = chains[s].start_idx + j;
                uint64_t k = job.start + global_j * job.step;
                if (!record_term(k, a, aggs[s], static_cast<size_t>(global_j))) {
                    return;
                }
                if (j + 1ULL < chains[s].count) {
                    if (is_regime2) {
                        step_qdelta_1limb_fused(a, b, q0[0], q1[0], q2[0], a_next, b_next);
                    } else {
                        step_qdelta_ntt_5ntt(a, b, q0, q1, q2, job.step, n_ntt, &cache, true,
                                             ntt_t, a_next, b_next);
                    }
                    a.swap(a_next);
                    b.swap(b_next);
                }
            }
            if (s + 1ULL == n_shards) {
                last_fn_of_last = std::move(a);
            }
        };
        if (n_shards == 1ULL) {
            run_chain(0ULL);
        } else {
            common::parallel_steal(n_shards, 1ULL, eff_threads, [&](size_t lo, size_t hi) {
                for (size_t s = lo; s < hi; ++s) {
                    run_chain(s);
                }
            });
        }
        auto tp1 = Clock::now();
        step_ms = elapsed_ms(tp0, tp1);
        final_fn = std::move(last_fn_of_last);
        for (size_t s = 0ULL; s < n_shards; ++s) {
            total_agg.count += aggs[s].count;
            total_agg.total_bits += aggs[s].total_bits;
            total_agg.digest.merge(aggs[s].digest);
            if (aggs[s].count > 0ULL) {
                total_agg.last_bitlen = aggs[s].last_bitlen;
                total_agg.last_sci = aggs[s].last_sci;
            }
        }
    } else {
        // Regime 4: Parallel multi-point Fast Doubling
        auto tp0 = Clock::now();
        size_t n_workers = std::min<size_t>(eff_threads, static_cast<size_t>(total_emitted));
        std::vector<StrideAgg> worker_aggs(n_workers);
        std::vector<uint64_t> last_term_fn;

        common::parallel_steal_indexed(
            static_cast<size_t>(total_emitted), 1ULL, n_workers,
            [&](size_t wid, size_t j_lo, size_t j_hi) {
                for (size_t j = j_lo; j < j_hi; ++j) {
                    uint64_t k = job.start + static_cast<uint64_t>(j) * job.step;
                    auto r = common::compute_fibonacci_takahashi(k, 1ULL, hook, job.ntt_ctx);
                    if (!record_term(k, r.fn, worker_aggs[wid], j)) {
                        return;
                    }
                    if (static_cast<uint64_t>(j) + 1ULL == total_emitted) {
                        last_term_fn = std::move(r.fn);
                    }
                }
            });
        auto tp1 = Clock::now();
        step_ms = elapsed_ms(tp0, tp1);
        final_fn = std::move(last_term_fn);

        for (const auto& a : worker_aggs) {
            total_agg.count += a.count;
            total_agg.total_bits += a.total_bits;
            total_agg.digest.merge(a.digest);
        }
        uint64_t last_k = job.start + (total_emitted - 1ULL) * job.step;
        (void)last_k;
        total_agg.last_bitlen = common::limbs_bitlen(final_fn.data(), final_fn.size());
    }

    if (emit_data && !ring.ok()) {
        if (data_writer) {
            data_writer->close_abort();
        }
        err << "fibcpugpu-cpu: stride output failed\n";
        return 4;
    }
    if (data_writer && !data_writer->finish_and_close()) {
        err << "fibcpugpu-cpu: failed to close stride data output\n";
        return 4;
    }
    if (mode_b) {
        out.flush();
        if (!out.good()) {
            err << "fibcpugpu-cpu: failed to flush stdout stream\n";
            return 4;
        }
    }

    if (job.format != common::RangeOutFormat::Sci) {
        total_agg.last_sci = common::format_scientific_limbs(
            final_fn.data(), final_fn.size(), total_agg.last_bitlen, job.precision);
    }

    std::array<std::string, 3> digest_hex{
        common::Digest3Hash::hex16(total_agg.digest.xor64),
        common::Digest3Hash::hex16(total_agg.digest.sum64),
        common::Digest3Hash::hex16(total_agg.digest.indexed_mix_xor64),
    };
    std::string done_line = common::format_done_range_line(
        total_agg.count, seed_ms, step_ms, total_agg.last_bitlen, total_agg.last_sci,
        total_agg.total_bits, (job.format == common::RangeOutFormat::Digest), digest_hex);

    if (done_line.size() + 1ULL > common::kMaxJSONLLineBytes) {
        err << "fibcpugpu-cpu: DONE exceeds 2048 bytes\n";
        return 3;
    }

    if (mode_b) {
        std::string l = done_line + '\n';
        if (!ipc_writer->write_all(l.data(), l.size()) || !ipc_writer->finish_and_close()) {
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

} // namespace fib::cpu
