NVCC ?= nvcc
CXX ?= g++

BUILD_ROOT := ../../build
OBJ_DIR := $(BUILD_ROOT)/cuda
BIN := $(BUILD_ROOT)/fib_cuda
TEST_HOST_BIN := $(BUILD_ROOT)/test_cufft_host
TEST_GPU_BIN := $(BUILD_ROOT)/test_cufft_gpu
TEST_NTT_BIN := $(BUILD_ROOT)/test_ntt_2p64
TEST_CRT_BIN := $(BUILD_ROOT)/test_crt_carry
TEST_SCALE_BIN := $(BUILD_ROOT)/test_vram_scale
CUDA_BINS := $(BIN) $(TEST_GPU_BIN) $(TEST_NTT_BIN) $(TEST_CRT_BIN) $(TEST_SCALE_BIN)

CUDA_ARCH_FLAGS := \
	-gencode arch=compute_75,code=sm_75 \
	-gencode arch=compute_80,code=sm_80 \
	-gencode arch=compute_89,code=sm_89 \
	-gencode arch=compute_90,code=sm_90 \
	-gencode arch=compute_120,code=sm_120 \
	-gencode arch=compute_90,code=compute_90

NVCC_COMMON := -std=c++20 -O3 --threads 0 --cudart static -Xcompiler -Wall,-Wextra,-Werror -Iinclude
NVCCFLAGS ?= $(NVCC_COMMON) $(CUDA_ARCH_FLAGS)
NVCC_NATIVE_FLAGS := $(NVCC_COMMON) -arch=native

CXXFLAGS ?= -std=c++20 -O2 -Wall -Wextra -Werror -Iinclude
LDLIBS := -lcufft -lzstd
HOST_LDLIBS := -lzstd

HEADERS := include/fibc.hpp include/protocol.hpp include/carry_cub.cuh include/primes_ntt.cuh
CORE_OBJS := $(OBJ_DIR)/takahashi.o $(OBJ_DIR)/cufft_fp64.o $(OBJ_DIR)/ntt_2p64.o $(OBJ_DIR)/crt_carry.o
MAIN_OBJ := $(OBJ_DIR)/main.o
TEST_GPU_OBJ := $(OBJ_DIR)/test_cufft_gpu.o
TEST_NTT_OBJ := $(OBJ_DIR)/test_ntt_2p64.o
TEST_CRT_OBJ := $(OBJ_DIR)/test_crt_carry.o
TEST_SCALE_OBJ := $(OBJ_DIR)/test_vram_scale.o

.PHONY: all remote-build check-static test-host test-gpu test-ntt test-ntt-host test-ntt-gpu test-crt test-crt-host test-crt-gpu test-scale test-scale-host test-scale-gpu clean

all: $(BIN) $(TEST_HOST_BIN) $(TEST_GPU_BIN) $(TEST_NTT_BIN) $(TEST_CRT_BIN) $(TEST_SCALE_BIN)

$(OBJ_DIR):
	@mkdir -p $(OBJ_DIR)

$(OBJ_DIR)/main.o: src/main.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/takahashi.o: src/takahashi.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/cufft_fp64.o: src/cufft_fp64.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/ntt_2p64.o: src/ntt_2p64.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/crt_carry.o: src/crt_carry.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/test_cufft_gpu.o: tests/test_cufft_gpu.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/test_ntt_2p64.o: tests/test_ntt_2p64.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/test_crt_carry.o: tests/test_crt_carry.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(OBJ_DIR)/test_vram_scale.o: tests/test_vram_scale.cu $(HEADERS) | $(OBJ_DIR)
	$(NVCC) $(NVCCFLAGS) -c $< -o $@

$(BIN): $(MAIN_OBJ) $(CORE_OBJS)
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCCFLAGS) $^ $(LDLIBS) -o $@

$(TEST_GPU_BIN): $(TEST_GPU_OBJ) $(CORE_OBJS)
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCCFLAGS) $^ $(LDLIBS) -o $@

$(TEST_NTT_BIN): $(TEST_NTT_OBJ) $(OBJ_DIR)/ntt_2p64.o
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCCFLAGS) $^ -o $@

$(TEST_CRT_BIN): $(TEST_CRT_OBJ) $(OBJ_DIR)/crt_carry.o $(OBJ_DIR)/ntt_2p64.o $(OBJ_DIR)/takahashi.o $(OBJ_DIR)/cufft_fp64.o
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCCFLAGS) $^ $(LDLIBS) -o $@

$(TEST_SCALE_BIN): $(TEST_SCALE_OBJ) $(OBJ_DIR)/crt_carry.o $(OBJ_DIR)/ntt_2p64.o $(OBJ_DIR)/takahashi.o $(OBJ_DIR)/cufft_fp64.o
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCCFLAGS) $^ $(LDLIBS) -o $@

$(TEST_HOST_BIN): tests/test_cufft_host.cpp $(HEADERS)
	@mkdir -p $(BUILD_ROOT)
	$(CXX) $(CXXFLAGS) $< $(HOST_LDLIBS) -o $@

remote-build: $(HEADERS) src/main.cu src/takahashi.cu src/cufft_fp64.cu src/ntt_2p64.cu src/crt_carry.cu
	@mkdir -p $(BUILD_ROOT)
	$(NVCC) $(NVCC_NATIVE_FLAGS) src/main.cu src/takahashi.cu src/cufft_fp64.cu src/ntt_2p64.cu src/crt_carry.cu $(LDLIBS) -o $(BIN)

check-static: $(CUDA_BINS)
	@for bin in $(CUDA_BINS); do \
		if ldd "$$bin" | grep -q 'libcudart\.so'; then \
			echo "FAIL: $$bin dynamically links libcudart.so; --cudart static is required"; \
			ldd "$$bin"; \
			exit 1; \
		fi; \
	done

test-host: $(TEST_HOST_BIN)
	$(TEST_HOST_BIN)

test-gpu: $(TEST_GPU_BIN)
	$(TEST_GPU_BIN)

test-ntt-host: $(TEST_NTT_BIN)
	$(TEST_NTT_BIN)

test-ntt-gpu: $(TEST_NTT_BIN)
	$(TEST_NTT_BIN) --gpu

test-ntt: $(TEST_NTT_BIN)
	$(TEST_NTT_BIN)
	@if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi >/dev/null 2>&1; then $(TEST_NTT_BIN) --gpu; fi

test-crt-host: $(TEST_CRT_BIN)
	$(TEST_CRT_BIN)

test-crt-gpu: $(TEST_CRT_BIN)
	$(TEST_CRT_BIN) --gpu

test-crt: $(TEST_CRT_BIN)
	$(TEST_CRT_BIN)
	@if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi >/dev/null 2>&1; then $(TEST_CRT_BIN) --gpu; fi

test-scale-host: $(TEST_SCALE_BIN)
	$(TEST_SCALE_BIN)

test-scale-gpu: $(TEST_SCALE_BIN)
	$(TEST_SCALE_BIN) --gpu

test-scale: $(TEST_SCALE_BIN)
	$(TEST_SCALE_BIN)
	@if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi >/dev/null 2>&1; then $(TEST_SCALE_BIN) --gpu; fi

clean:
	rm -rf $(OBJ_DIR) $(BIN) $(TEST_HOST_BIN) $(TEST_GPU_BIN) $(TEST_NTT_BIN) $(TEST_CRT_BIN) $(TEST_SCALE_BIN)
