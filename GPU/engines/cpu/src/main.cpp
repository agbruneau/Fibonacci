#include <atomic>
#include <csignal>
#include <iostream>
#include <string_view>
#include <unistd.h>

#include "ntt_15smooth_3p64.hpp"
#include "parallel_pool.hpp"
#include "slab_file.hpp"
#include "takahashi_titan.hpp"

void handle_cpu_termination_signal(int /*sig*/) noexcept {
    titan::common::SlabDiskTracker::emergency_cleanup_signal_safe();
    titan::common::worker_stop_flag().store(true, std::memory_order_relaxed);
}

#ifndef FIBTITAN_CPU_NO_MAIN
static void handle_cpu_fatal_signal(int sig) noexcept {
    titan::common::SlabDiskTracker::emergency_cleanup_signal_safe();
    titan::common::worker_stop_flag().store(true, std::memory_order_relaxed);
    ::_exit(128 + sig);
}
#endif

// Testable CLI entry point for fibtitan-cpu (included under FIBTITAN_CPU_NO_MAIN by coverage tests).
int run_cpu_cli(int argc,
                char** argv,
                std::istream& in,
                std::ostream& out,
                std::ostream& err_log) {
    if (argc != 2 || argv == nullptr || argv[1] == nullptr ||
        std::string_view(argv[1]) != "--stdio-v4") {
        err_log << "usage: fibtitan-cpu --stdio-v4\n";
        return 2;
    }
    return titan::common::run_worker_stdio_v4(
        in, out, err_log, "cpu",
        [](const titan::common::TitanEvalOptions&, titan::common::ThreadPool& pool) {
            return titan::common::make_cpu_leaf_mul_hook(pool);
        });
}

#ifndef FIBTITAN_CPU_NO_MAIN
int main(int argc, char** argv) {
    titan::common::worker_stop_flag().store(false, std::memory_order_relaxed);
    struct sigaction sa {};
    sa.sa_handler = handle_cpu_fatal_signal;
    sa.sa_flags = SA_RESETHAND;
    ::sigemptyset(&sa.sa_mask);
    ::sigaction(SIGINT, &sa, nullptr);
    ::sigaction(SIGTERM, &sa, nullptr);
    std::ios::sync_with_stdio(false);
    std::cin.tie(nullptr);
    return run_cpu_cli(argc, argv, std::cin, std::cout, std::cerr);
}
#endif
