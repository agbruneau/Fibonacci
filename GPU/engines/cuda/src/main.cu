#include <csignal>
#include <iostream>
#include <unistd.h>

#include "cuda_leaf_15smooth.cuh"
#include "cuda_worker_host.hpp"
#include "slab_file.hpp"
#include "takahashi_titan.hpp"

namespace {

void handle_cuda_fatal_signal(int sig) noexcept {
    titan::common::SlabDiskTracker::emergency_cleanup_signal_safe();
    titan::common::worker_stop_flag().store(true, std::memory_order_relaxed);
    ::_exit(128 + sig);
}

}  // namespace

int main(int argc, char** argv) {
    titan::common::worker_stop_flag().store(false, std::memory_order_relaxed);
    struct sigaction sa {};
    sa.sa_handler = handle_cuda_fatal_signal;
    sa.sa_flags = SA_RESETHAND;
    ::sigemptyset(&sa.sa_mask);
    ::sigaction(SIGINT, &sa, nullptr);
    ::sigaction(SIGTERM, &sa, nullptr);

    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);

    auto rt = titan::cuda::make_real_cuda_runtime();
    return titan::cuda::run_cuda_cli(argc, argv, std::cin, std::cout, std::cerr, *rt);
}
