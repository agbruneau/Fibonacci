#pragma once

#include <cstring>
#include <istream>
#include <memory>
#include <ostream>
#include <string>

#include "cuda_leaf_15smooth.cuh"
#include "takahashi_titan.hpp"

namespace titan::cuda {

struct CudaWorkerOptions {
    int device_id = 0;
    u64 min_gpu_conv_limbs = 65536ULL;
    bool enable_gpu_garner = true;
    u64 vram_budget_bytes = 0ULL;
};

// Non-owning forwarding wrapper allowing run_cuda_worker_stdio_v4 to borrow an injected
// ICudaRuntimeOps (real CUDA runtime or mock runtime in gcov host tests).
class BorrowingCudaRuntimeOps final : public ICudaRuntimeOps {
public:
    explicit BorrowingCudaRuntimeOps(ICudaRuntimeOps& target) noexcept : target_(target) {}

    void set_device(int device_id) override { target_.set_device(device_id); }
    void mem_get_info(u64& free_bytes, u64& total_bytes) override {
        target_.mem_get_info(free_bytes, total_bytes);
    }
    void* device_malloc(size_t bytes) override { return target_.device_malloc(bytes); }
    void device_free(void* ptr) noexcept override { target_.device_free(ptr); }
    void* host_alloc_pinned(size_t bytes) override { return target_.host_alloc_pinned(bytes); }
    void host_free_pinned(void* ptr) noexcept override { target_.host_free_pinned(ptr); }

    CudaStreamHandle stream_create() override { return target_.stream_create(); }
    void stream_destroy(CudaStreamHandle s) noexcept override { target_.stream_destroy(s); }
    void stream_synchronize(CudaStreamHandle s) override { target_.stream_synchronize(s); }

    CudaEventHandle event_create() override { return target_.event_create(); }
    void event_destroy(CudaEventHandle e) noexcept override { target_.event_destroy(e); }
    void event_record(CudaEventHandle e, CudaStreamHandle s) override {
        target_.event_record(e, s);
    }
    void event_synchronize(CudaEventHandle e) override { target_.event_synchronize(e); }
    void stream_wait_event(CudaStreamHandle s, CudaEventHandle e) override {
        target_.stream_wait_event(s, e);
    }

    void memcpy_h2d_async(void* dst,
                          const void* src,
                          size_t bytes,
                          CudaStreamHandle s) override {
        target_.memcpy_h2d_async(dst, src, bytes, s);
    }
    void memcpy_d2h_async(void* dst,
                          const void* src,
                          size_t bytes,
                          CudaStreamHandle s) override {
        target_.memcpy_d2h_async(dst, src, bytes, s);
    }
    void memset_async(void* dst, int val, size_t bytes, CudaStreamHandle s) override {
        target_.memset_async(dst, val, bytes, s);
    }

    size_t required_garner_aux_bytes(size_t m) const noexcept override {
        return target_.required_garner_aux_bytes(m);
    }

    void launch_reduce_pad(int prime_idx,
                           const u64* d_src,
                           size_t n_src,
                           u64* d_dst,
                           size_t m,
                           CudaStreamHandle s) override {
        target_.launch_reduce_pad(prime_idx, d_src, n_src, d_dst, m, s);
    }
    void launch_reduce_from_tail(int prime_idx,
                                 u64* d_buf,
                                 size_t nb,
                                 size_t m,
                                 CudaStreamHandle s) override {
        target_.launch_reduce_from_tail(prime_idx, d_buf, nb, m, s);
    }
    void launch_ntt_forward(const PrimeNttPlan& plan,
                            u64* d_buf,
                            const PrimeTwiddlePack* d_pack,
                            CudaStreamHandle s) override {
        target_.launch_ntt_forward(plan, d_buf, d_pack, s);
    }
    void launch_ntt_inverse(const PrimeNttPlan& plan,
                            u64* d_buf,
                            const PrimeTwiddlePack* d_pack,
                            CudaStreamHandle s) override {
        target_.launch_ntt_inverse(plan, d_buf, d_pack, s);
    }
    void launch_ntt_sqr_roundtrip(const PrimeNttPlan& plan,
                                  u64* d_buf,
                                  const PrimeTwiddlePack* d_pack_fwd,
                                  const PrimeTwiddlePack* d_pack_inv,
                                  CudaStreamHandle s) override {
        target_.launch_ntt_sqr_roundtrip(plan, d_buf, d_pack_fwd, d_pack_inv, s);
    }
    void launch_pointwise_sqr_mul(int prime_idx,
                                  u64* d_a,
                                  const u64* d_b,
                                  size_t m,
                                  bool is_square,
                                  CudaStreamHandle s) override {
        target_.launch_pointwise_sqr_mul(prime_idx, d_a, d_b, m, is_square, s);
    }
    void launch_gpu_garner_carry(const u64* d_r1,
                                 const u64* d_r2,
                                 const u64* d_r3,
                                 size_t m,
                                 u64* d_out,
                                 size_t nout,
                                 void* d_garner_aux,
                                 size_t aux_bytes,
                                 u32* d_overflow_flag,
                                 u64* d_final_carry,
                                 CudaStreamHandle s) override {
        target_.launch_gpu_garner_carry(d_r1, d_r2, d_r3, m, d_out, nout, d_garner_aux, aux_bytes,
                                        d_overflow_flag, d_final_carry, s);
    }

private:
    ICudaRuntimeOps& target_;
};

// Resolve CudaLeafConfig from INIT options (E-09) and live GPU VRAM calibration (D-02).
[[nodiscard]] inline CudaLeafConfig resolve_cuda_leaf_config(
    const titan::common::TitanEvalOptions& opts,
    ICudaRuntimeOps& rt,
    const CudaWorkerOptions& wopts = {}) {
    rt.set_device(wopts.device_id);
    u64 free_b = 0ULL;
    u64 total_b = 0ULL;
    rt.mem_get_info(free_b, total_b);

    CudaLeafConfig cfg{};
    cfg.device_id = wopts.device_id;
    cfg.enable_gpu_garner = wopts.enable_gpu_garner;
    cfg.vram_budget_bytes = wopts.vram_budget_bytes;
    cfg.min_gpu_conv_limbs = wopts.min_gpu_conv_limbs;

    const u64 calibrated = calibrate_gpu_leaf_limbs(total_b);
    cfg.max_leaf_limbs = (opts.leaf_limbs >= 32ULL) ? opts.leaf_limbs : calibrated;
    return cfg;
}

// Host-testable JSONL v4 worker loop for fibtitan-cuda (PLAN.md §3.3 T1.7).
inline int run_cuda_worker_stdio_v4(std::istream& in,
                                    std::ostream& out,
                                    std::ostream& err_log,
                                    ICudaRuntimeOps& rt,
                                    const CudaWorkerOptions& wopts = {}) {
    return titan::common::run_worker_stdio_v4(
        in, out, err_log, "cuda",
        [&rt, wopts](const titan::common::TitanEvalOptions& opts,
                     titan::common::ThreadPool& pool) -> titan::common::LeafMulHook {
            const CudaLeafConfig cfg = resolve_cuda_leaf_config(opts, rt, wopts);
            auto engine = std::make_shared<CudaLeafEngine>(
                cfg, pool, std::make_unique<BorrowingCudaRuntimeOps>(rt));
            return [engine](const u64* a, size_t na, const u64* b, size_t nb, u64* out_ptr,
                            size_t nout, bool is_square) {
                engine->multiply_leaf(a, na, b, nb, out_ptr, nout, is_square);
            };
        });
}

// CLI entry point for fibtitan-cuda (accepts strictly --stdio-v4).
inline int run_cuda_cli(int argc,
                        char** argv,
                        std::istream& in,
                        std::ostream& out,
                        std::ostream& err_log,
                        ICudaRuntimeOps& rt,
                        const CudaWorkerOptions& wopts = {}) {
    if (argc != 2 || argv[1] == nullptr || std::strcmp(argv[1], "--stdio-v4") != 0) {
        err_log << "usage: fibtitan-cuda --stdio-v4\n";
        return 2;
    }
    return run_cuda_worker_stdio_v4(in, out, err_log, rt, wopts);
}

}  // namespace titan::cuda
