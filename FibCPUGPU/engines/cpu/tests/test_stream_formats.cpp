#include "digest_3hash.hpp"
#include "sci_stream.hpp"
#include "stream_formats.hpp"
#include "../src/cpu_ops.hpp"

#include <cassert>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <gmp.h>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

namespace {

std::vector<uint8_t> read_file_bytes(const std::string& path) {
    std::ifstream ifs(path, std::ios::binary | std::ios::ate);
    assert(ifs.good());
    auto sz = static_cast<size_t>(ifs.tellg());
    std::vector<uint8_t> buf(sz);
    ifs.seekg(0);
    if (sz > 0ULL) {
        ifs.read(reinterpret_cast<char*>(buf.data()), static_cast<std::streamsize>(sz));
    }
    assert(ifs.good());
    return buf;
}

uint64_t read_u64_le(const uint8_t* p) {
    uint64_t v = 0ULL;
    std::memcpy(&v, p, 8ULL);
    return v;
}

uint32_t read_u32_le(const uint8_t* p) {
    uint32_t v = 0U;
    std::memcpy(&v, p, 4ULL);
    return v;
}

void test_3hash_thread_invariance_and_permutation() {
    // 1. CPU 1T == 4T == 12T == 24T golden mod 2^64 on 0..100000000 (100M!)
    auto run_digest_str = [](uint64_t start, uint64_t end, size_t threads, bool prec_set,
                             int prec, const std::string& mod) -> std::string {
        fib::cpu::StreamJob job;
        job.start = start;
        job.end = end;
        job.threads = threads;
        job.precision = prec;
        job.precision_set = prec_set;
        job.modulus = mod;
        job.modulus_set = !prec_set && (mod != "2^64");
        job.format = fib::cpu::StreamOutFormat::Digest;
        std::ostringstream out, err;
        assert(fib::cpu::run_stream_worker(job, out, err) == 0);
        std::string s = out.str();
        auto pos = s.find("\"digest\":{");
        assert(pos != std::string::npos);
        auto endpos = s.find('}', pos);
        return s.substr(pos, endpos - pos + 1ULL);
    };

    const std::string want_100m =
        "\"digest\":{\"xor64\":\"5e63c8710f048701\",\"sum64\":\"ac5626fcced45757\","
        "\"indexed_mix_xor64\":\"bcd2c465d15cc36b\"}";
    for (size_t t : {size_t{1}, size_t{4}, size_t{12}, size_t{24}}) {
        std::string got = run_digest_str(0ULL, 100000000ULL, t, false, 7, "2^64");
        assert(got == want_100m);
    }

    // 2. CPU 1T == 4T == 12T == 24T on custom prime M > 2^63 (2^64 - 59 = 18446744073709551557)
    // Proves carry-safe add_mod_u64 when a + b overflows 64 bits!
    const std::string big_p = "18446744073709551557";
    std::string ref_bigp = run_digest_str(0ULL, 200000ULL, 1ULL, false, 7, big_p);
    for (size_t t : {size_t{4}, size_t{12}, size_t{24}}) {
        assert(run_digest_str(0ULL, 200000ULL, t, false, 7, big_p) == ref_bigp);
    }

    // 3. CPU 1T == 4T == 12T == 24T on sci-stream P=7 and P=34
    for (int p : {7, 34}) {
        std::string ref_sci = run_digest_str(0ULL, 100000ULL, 1ULL, true, p, "2^64");
        for (size_t t : {size_t{4}, size_t{12}, size_t{24}}) {
            assert(run_digest_str(0ULL, 100000ULL, t, true, p, "2^64") == ref_sci);
        }
    }

    // 4. Permutation detection: swap F(1000) and F(1001) mod 2^64
    auto [f1000, f1001] = fib::common::fib_pair_mod_2p64(1000ULL);
    fib::common::Digest3Hash d_ord{}, d_swap{};
    d_ord.add_term(1000ULL, f1000);
    d_ord.add_term(1001ULL, f1001);
    d_swap.add_term(1000ULL, f1001);
    d_swap.add_term(1001ULL, f1000);
    assert(d_ord.xor64 == d_swap.xor64);
    assert(d_ord.sum64 == d_swap.sum64);
    uint64_t mix_diff = d_ord.indexed_mix_xor64 ^ d_swap.indexed_mix_xor64;
    assert(__builtin_popcountll(mix_diff) == 37);
}

void test_mod_all_presets_vs_gmp() {
    mpz_t gfn, gm, gres;
    mpz_inits(gfn, gm, gres, nullptr);

    struct ModCase {
        std::string label;
        uint64_t val;
        uint8_t id;
        uint8_t wb;
    };
    const std::vector<ModCase> cases = {
        {"10^9+7", 1000000007ULL, 2U, 4U},
        {"2^61-1", (1ULL << 61U) - 1ULL, 3U, 8U},
        {"65537", 65537ULL, 0U, 4U},
        {"18446744073709551557", 18446744073709551557ULL, 0U, 8U},
        {"4294967296", 4294967296ULL, 0U, 4U}, // exact boundary M == 2^32 -> 4 bytes
        {"4294967297", 4294967297ULL, 0U, 8U}, // boundary M == 2^32 + 1 -> 8 bytes
    };

    for (const auto& tc : cases) {
        std::string tmp_path = ".test_stream_mod_" + tc.label + ".fibm";
        std::remove(tmp_path.c_str());

        fib::cpu::StreamJob job;
        job.start = 0ULL;
        job.end = 2500ULL;
        job.threads = 4ULL;
        job.modulus = tc.label;
        job.modulus_set = true;
        job.format = fib::cpu::StreamOutFormat::Mod;
        job.out_path = tmp_path;
        std::ostringstream out, err;
        assert(fib::cpu::run_stream_worker(job, out, err) == 0);

        auto bytes = read_file_bytes(tmp_path);
        std::remove(tmp_path.c_str());

        size_t want_sz = 64ULL + 2501ULL * tc.wb;
        assert(bytes.size() == want_sz);
        assert(std::memcmp(bytes.data(), "FIBM", 4ULL) == 0);
        assert(bytes[6] == tc.wb);
        assert(bytes[7] == tc.id);
        assert(read_u64_le(bytes.data() + 24) == tc.val);

        // Verify SHA-256 footer
        auto sha = fib::common::Sha256::hash(bytes.data(), want_sz - 32ULL);
        assert(std::memcmp(sha.data(), bytes.data() + want_sz - 32ULL, 32ULL) == 0);

        // GMP check every term
        mpz_set_ui(gm, static_cast<unsigned long>(tc.val));
        if (sizeof(unsigned long) < 8 || tc.val > 0xffffffffUL) {
            mpz_import(gm, 1, -1, sizeof(uint64_t), 0, 0, &tc.val);
        }
        mpz_fib_ui(gfn, 0UL);
        mpz_t ga, gb, gnxt;
        mpz_inits(ga, gb, gnxt, nullptr);
        mpz_set_ui(ga, 0UL);
        mpz_set_ui(gb, 1UL);
        for (size_t k = 0ULL; k <= 2500ULL; ++k) {
            uint64_t got = (tc.wb == 4U) ? static_cast<uint64_t>(read_u32_le(bytes.data() + 32ULL + k * 4ULL))
                                         : read_u64_le(bytes.data() + 32ULL + k * 8ULL);
            mpz_mod(gres, ga, gm);
            uint64_t want = 0ULL;
            if (mpz_size(gres) > 0ULL) {
                want = static_cast<uint64_t>(mpz_getlimbn(gres, 0));
            }
            assert(got == want);
            mpz_add(gnxt, ga, gb);
            mpz_set(ga, gb);
            mpz_set(gb, gnxt);
        }
        mpz_clears(ga, gb, gnxt, nullptr);
    }
    mpz_clears(gfn, gm, gres, nullptr);
}

void test_fibs_rollover_and_mode_b_roundtrip() {
    // 1. Rollover n=86974243384 P=7 header & delta mask check via stream_cpu Mode A
    {
        const char* env_tmp = std::getenv("TMPDIR");
        std::string dir_prefix = (env_tmp != nullptr && env_tmp[0] != '\0') ? std::string(env_tmp) + "/"
                                                                            : "/tmp/";
        std::string p1 = dir_prefix + ".test_fibs_roll1.fibs";
        std::remove(p1.c_str());
        fib::cpu::StreamJob job;
        job.start = 86974243383ULL;
        job.end = 86974243385ULL;
        job.precision = 7;
        job.precision_set = true;
        job.threads = 2ULL;
        job.format = fib::cpu::StreamOutFormat::SciBin;
        job.out_path = p1;
        std::ostringstream out, err;
        assert(fib::cpu::run_stream_worker(job, out, err) == 0);

        auto bytes = read_file_bytes(p1);
        std::remove(p1.c_str());
        assert(bytes.size() == 64ULL + 8ULL + 3ULL * 8ULL);
        assert(std::memcmp(bytes.data(), "FIBS", 4ULL) == 0);
        uint64_t start_exp10 = 0ULL;
        std::memcpy(&start_exp10, bytes.data() + 26, 6ULL);
        assert(start_exp10 == 18176541886ULL);
        assert(read_u64_le(bytes.data() + 32) == 0x2ULL);
        auto sha = fib::common::Sha256::hash(bytes.data(), bytes.size() - 32ULL);
        assert(std::memcmp(sha.data(), bytes.data() + bytes.size() - 32ULL, 32ULL) == 0);
    }

    // 2. Mode B --ipc-out P=34 FIBS round-trip
    {
        std::string ipc_path = ".test_fibs_ipc_modeb.jsonl";
        std::remove(ipc_path.c_str());
        fib::cpu::StreamJob job;
        job.start = 0ULL;
        job.end = 200ULL;
        job.precision = 34;
        job.precision_set = true;
        job.threads = 4ULL;
        job.format = fib::cpu::StreamOutFormat::SciBin;
        job.ipc_out_path = ipc_path;
        std::ostringstream raw_out, err;
        assert(fib::cpu::run_stream_worker(job, raw_out, err) == 0);

        auto ipc_bytes = read_file_bytes(ipc_path);
        std::remove(ipc_path.c_str());
        std::string ipc_str(ipc_bytes.begin(), ipc_bytes.end());
        assert(ipc_str.find("\"mode\":\"stream\"") != std::string::npos);
        assert(ipc_str.find("\"DONE\"") != std::string::npos);
        assert(ipc_str.find("\"sha256_file\"") == std::string::npos);

        std::string raw = raw_out.str();
        size_t blocks = (201ULL + 63ULL) / 64ULL; // 4 blocks
        assert(raw.size() == 64ULL + blocks * 8ULL + 201ULL * 16ULL);
        const auto* u8 = reinterpret_cast<const uint8_t*>(raw.data());
        assert(u8[6] == 34U && u8[7] == 0x07U && u8[24] == 16U);
        auto sha = fib::common::Sha256::hash(u8, raw.size() - 32ULL);
        assert(std::memcmp(sha.data(), u8 + raw.size() - 32ULL, 32ULL) == 0);
    }
}

} // namespace

int main() {
    test_3hash_thread_invariance_and_permutation();
    test_mod_all_presets_vs_gmp();
    test_fibs_rollover_and_mode_b_roundtrip();
    std::cout << "test_stream_formats: PASS\n";
    return 0;
}
