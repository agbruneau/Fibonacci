#include "cpu_ops.hpp"
#include "fibc_io.hpp"
#include "protocol_jsonl.hpp"

#include <array>
#include <cassert>
#include <cstdio>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>

namespace {

using namespace fib::common;

void test_calc_ipc_protocol() {
    std::string out_file = ".test_proto_calc.fibc";
    std::remove(out_file.c_str());

    fib::cpu::CalcJob job;
    job.n = 94ULL;
    job.threads = 2ULL;
    job.precision = 7;
    job.format = "bin";
    job.out_path = out_file;

    // 8 real challenge primes from protocol_version=3 (Sinclair 2011)
    std::istringstream in(
        "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":3,\"item_index\":0,\"primes\":["
        "\"5764607523034235009\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n");
    std::ostringstream out, err;
    int rc = fib::cpu::run_calc_worker(job, in, out, err);
    assert(rc == 0);

    std::istringstream lines(out.str());
    std::string l_init, l_commit, l_proof, l_done, l_extra;
    assert(std::getline(lines, l_init));
    assert(std::getline(lines, l_commit));
    assert(std::getline(lines, l_proof));
    assert(std::getline(lines, l_done));
    assert(!std::getline(lines, l_extra));

    assert(l_init.size() + 1ULL <= kMaxJSONLLineBytes);
    assert(l_commit.size() + 1ULL <= kMaxJSONLLineBytes);
    assert(l_proof.size() + 1ULL <= kMaxJSONLLineBytes);
    assert(l_done.size() + 1ULL <= kMaxJSONLLineBytes);
    assert(l_init.find("\"engine\":\"cpu-c2\"") != std::string::npos);
    assert(l_commit.find("4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc") !=
           std::string::npos);
    assert(l_proof.find("\"cassini_ok\":true") != std::string::npos);
    assert(l_proof.find("\"step_check_ok\":true") != std::string::npos);
    assert(l_proof.find("\"tail_zero_ok\":true") != std::string::npos);
    assert(l_done.find("\"items_verified\":1") != std::string::npos);

    std::remove(out_file.c_str());
}

void test_calc_rejects_composite_challenge_prime() {
    fib::cpu::CalcJob job;
    job.n = 100ULL;
    job.threads = 1ULL;
    job.precision = 7;
    job.format = "none";

    // Prime[0] replaced by even composite -> Sinclair MR MUST reject with exit 2
    std::istringstream in(
        "{\"type\":\"CHALLENGE_ITEM\",\"protocol_version\":3,\"item_index\":0,\"primes\":["
        "\"5764607523034235010\",\"6123456789012345773\",\"6891234567890123467\","
        "\"7234567890123456823\",\"7789012345678901279\",\"8123456789012345743\","
        "\"8567890123456789067\",\"9123456789012345697\"]}\n");
    std::ostringstream out, err;
    int rc = fib::cpu::run_calc_worker(job, in, out, err);
    assert(rc == 2);
}

void test_range_mode_b_ipc_out() {
    std::string ipc_path = ".test_range_mode_b.ipc";
    std::remove(ipc_path.c_str());

    fib::cpu::RangeJob job;
    job.start = 0ULL;
    job.end = 10ULL;
    job.threads = 1ULL;
    job.format = RangeOutFormat::Sci;
    job.precision = 7;
    job.ipc_out_path = ipc_path;

    std::ostringstream data_out, err;
    int rc = fib::cpu::run_range_worker(job, data_out, err);
    assert(rc == 0);

    // Check stdout carried raw sci lines (11 lines)
    std::istringstream sci_lines(data_out.str());
    std::string line;
    int count = 0;
    while (std::getline(sci_lines, line)) {
        ++count;
    }
    assert(count == 11);

    // Check --ipc-out carried INIT + DONE
    std::ifstream ipc_in(ipc_path);
    std::string init_l, done_l, extra_l;
    assert(std::getline(ipc_in, init_l));
    assert(std::getline(ipc_in, done_l));
    assert(!std::getline(ipc_in, extra_l));
    assert(init_l.find("\"type\":\"INIT\"") != std::string::npos);
    assert(done_l.find("\"count\":11") != std::string::npos);
    ipc_in.close();
    std::remove(ipc_path.c_str());
}

} // namespace

int main() {
    test_calc_ipc_protocol();
    test_calc_rejects_composite_challenge_prime();
    test_range_mode_b_ipc_out();
    std::cout << "test_protocol_cpu: PASS\n";
    return 0;
}
