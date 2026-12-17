export PATH := /usr/local/cuda-13.0/bin:/usr/local/cuda/bin:$(PATH)

NVCC      ?= nvcc
CXX       ?= g++
BUILD_DIR := ../../build
OBJ_DIR   := $(BUILD_DIR)/cuda-obj

CUDA_ARCH_FLAGS := \
	-gencode arch=compute_75,code=sm_75 \
	-gencode arch=compute_80,code=sm_80 \
	-gencode arch=compute_89,code=sm_89 \
	-gencode arch=compute_90,code=sm_90 \
	-gencode arch=compute_120,code=sm_120 \
	-gencode arch=compute_90,code=compute_90

NVCC_FLAGS := -std=c++20 -O3 --cudart static --threads 0 \
	-I../common -Iinclude -Isrc \
	-Werror all-warnings \
	-Xcompiler -Wall,-Wextra,-Werror \
	$(CUDA_ARCH_FLAGS)

COMMON_HDRS  := $(wildcard ../common/*.hpp) $(wildcard include/*.cuh) src/stream_cuda_ops.hpp src/pipeline_cuda_ops.hpp
CUDA_OBJS    := $(OBJ_DIR)/stream_mod.o $(OBJ_DIR)/stream_sci.o \
                $(OBJ_DIR)/stream_cuda_driver.o $(OBJ_DIR)/ntt_3p64.o \
                $(OBJ_DIR)/bailey_4step.o $(OBJ_DIR)/full_vram_c0.o $(OBJ_DIR)/range_hbm.o \
                $(OBJ_DIR)/pipeline_3stage.o $(OBJ_DIR)/takahashi_cuda.o $(OBJ_DIR)/main.o
BIN          := $(BUILD_DIR)/fibcpugpu-cuda
TEST_BIN     := $(BUILD_DIR)/test_stream_cuda
TEST_NTT_BIN := $(BUILD_DIR)/test_ntt_3p64
TEST_PIPE_BIN := $(BUILD_DIR)/test_pipeline_spill
TEST_DAG_BIN := $(BUILD_DIR)/test_dag_ops_cuda
TEST_BAILEY_BIN := $(BUILD_DIR)/test_bailey_4step
TEST_C0_BIN  := $(BUILD_DIR)/test_full_vram_c0

.PHONY: all remote-build check-ptxas-spill test test-stream test-ntt test-pipeline-spill test-dag test-bailey test-full-vram-c0 clean

all: $(BIN)

remote-build:
	$(MAKE) -j$$(nproc) OBJ_DIR="$(BUILD_DIR)/cuda-obj-remote" CUDA_ARCH_FLAGS="-arch=native" BIN="$(BIN)" all

$(OBJ_DIR):
	@mkdir -p $(OBJ_DIR)

$(OBJ_DIR)/%.o: src/%.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(BIN): $(CUDA_OBJS)
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -o $@
	@if ldd $@ | grep -qE 'libcudart\.so|libcufft\.so|libgmp\.so|libzstd\.so'; then \
		echo "ERROR: forbidden dynamic library dependency in $@"; \
		ldd $@; \
		exit 1; \
	fi

check-ptxas-spill: | $(OBJ_DIR)
	@echo "==> Checking ptxas registers/stack/spills across all GPU targets..."
	@log="$(OBJ_DIR)/ptxas.log"; \
	rm -f "$$log"; \
	for src in src/stream_mod.cu src/stream_sci.cu src/ntt_3p64.cu src/bailey_4step.cu src/full_vram_c0.cu src/range_hbm.cu src/pipeline_3stage.cu; do \
		$(NVCC) $(NVCC_FLAGS) --ptxas-options=-v -c "$$src" -o "$(OBJ_DIR)/check_$$(basename $$src .cu).o" 2>&1 | tee -a "$$log"; \
	done; \
	python3 -c 'import re, sys; txt = open(sys.argv[1], encoding="utf-8").read(); cur = None; hot = ("kernel_mod_blockadd_digest", "kernel_mod_leapfrog32_vram", "kernel_mod_leapfrog32_digest", "kernel_sci_dec_u128", "kernel_sci_dec_u192", "kernel_sci_blockadd_smem_transpose", "tiebreak_bf512", "k_reduce_and_zero", "k_reduce_and_zero_inplace", "k_ntt_col_sub", "k_row_radix5_head", "k_row_radix3_head", "k_row_col", "k_row_contig_1024", "k_row_sqr_roundtrip_1024", "k_row_mul_pointwise", "k_check_tail_zero", "k_or_tail_nonzero", "k_garner_pass1", "k_garner_pass2", "k_gp_scan_blocks", "k_gp_apply_parent_cin", "k_apply_1bit_to_chunks", "k_add_limbs_pass1", "k_sub_limbs_pass1", "k_shl_small_limbs", "k_add_const0_pass1", "k_find_top_limb", "k_takahashi_combine_c0", "k_reduce_mersenne61_pair", "k_reduce_challenge8_mont_pair", "k_range_hbm_tile_sweep"); seen = {h: 0 for h in hot}; bad = []; exec("for line in txt.splitlines():\n m = re.search(r\"Function properties for (\\S+)\", line)\n if m: cur = m.group(1)\n for h in hot:\n  if cur and h in cur: seen[h] += 1\n if cur and any(h in cur for h in hot):\n  if re.search(r\"[1-9]\\d*\\s+bytes\\s+(stack frame|spill stores|spill loads)\", line): bad.append(f\"{cur}: {line.strip()}\")"); missing = [h for h, c in seen.items() if c == 0]; print("PTXAS:", seen); print("PTXAS_BAD:", bad) if bad else None; sys.exit(1 if (missing or bad) else 0)' "$$log"

$(OBJ_DIR)/test_stream_cpu.o: ../cpu/src/stream_cpu.cpp $(COMMON_HDRS) ../cpu/src/cpu_ops.hpp | $(OBJ_DIR)
	$(CXX) -std=c++20 -O3 -Wall -Wextra -Werror -pthread -I../common -I../cpu/src -c $< -o $@

$(OBJ_DIR)/test_stream_cuda.o: tests/test_stream_cuda.cu $(COMMON_HDRS) ../cpu/src/cpu_ops.hpp | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -I../cpu/src -c $< -o $@

$(TEST_BIN): $(OBJ_DIR)/stream_mod.o $(OBJ_DIR)/stream_sci.o $(OBJ_DIR)/stream_cuda_driver.o $(OBJ_DIR)/test_stream_cpu.o $(OBJ_DIR)/test_stream_cuda.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

$(OBJ_DIR)/test_ntt_3p64.o: tests/test_ntt_3p64.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(TEST_NTT_BIN): $(OBJ_DIR)/test_ntt_3p64.o $(OBJ_DIR)/ntt_3p64.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

$(OBJ_DIR)/test_pipeline_spill.o: tests/test_pipeline_spill.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(OBJ_DIR)/test_dag_ops.o: tests/test_dag_ops.cu $(COMMON_HDRS) src/pipeline_cuda_ops.hpp | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(OBJ_DIR)/test_bailey_4step.o: tests/test_bailey_4step.cu $(COMMON_HDRS) src/pipeline_cuda_ops.hpp | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(OBJ_DIR)/test_full_vram_c0.o: tests/test_full_vram_c0.cu $(COMMON_HDRS) src/pipeline_cuda_ops.hpp | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(TEST_DAG_BIN): $(OBJ_DIR)/test_dag_ops.o $(OBJ_DIR)/pipeline_3stage.o $(OBJ_DIR)/bailey_4step.o $(OBJ_DIR)/full_vram_c0.o $(OBJ_DIR)/ntt_3p64.o $(OBJ_DIR)/takahashi_cuda.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

$(TEST_PIPE_BIN): $(OBJ_DIR)/test_pipeline_spill.o $(OBJ_DIR)/ntt_3p64.o $(OBJ_DIR)/bailey_4step.o $(OBJ_DIR)/full_vram_c0.o $(OBJ_DIR)/pipeline_3stage.o $(OBJ_DIR)/takahashi_cuda.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

$(TEST_BAILEY_BIN): $(OBJ_DIR)/test_bailey_4step.o $(OBJ_DIR)/bailey_4step.o $(OBJ_DIR)/full_vram_c0.o $(OBJ_DIR)/ntt_3p64.o $(OBJ_DIR)/pipeline_3stage.o $(OBJ_DIR)/takahashi_cuda.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

$(TEST_C0_BIN): $(OBJ_DIR)/test_full_vram_c0.o $(OBJ_DIR)/full_vram_c0.o $(OBJ_DIR)/range_hbm.o $(OBJ_DIR)/ntt_3p64.o $(OBJ_DIR)/bailey_4step.o $(OBJ_DIR)/pipeline_3stage.o
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lgmp -lpthread -o $@

test: test-stream test-ntt test-pipeline-spill test-dag test-bailey test-full-vram-c0

test-stream: $(TEST_BIN)
	$(TEST_BIN)

test-ntt: $(TEST_NTT_BIN)
	$(TEST_NTT_BIN)

test-pipeline-spill: $(TEST_PIPE_BIN)
	$(TEST_PIPE_BIN)

test-dag: $(TEST_DAG_BIN)
	$(TEST_DAG_BIN)

test-bailey: $(TEST_BAILEY_BIN)
	$(TEST_BAILEY_BIN)

test-full-vram-c0: $(TEST_C0_BIN)
	$(TEST_C0_BIN)

clean:
	rm -rf $(OBJ_DIR) $(BUILD_DIR)/cuda-obj-remote $(BIN) $(TEST_BIN) $(TEST_NTT_BIN) $(TEST_PIPE_BIN) $(TEST_DAG_BIN) $(TEST_BAILEY_BIN) $(TEST_C0_BIN)
