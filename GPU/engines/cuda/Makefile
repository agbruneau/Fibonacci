export PATH := /usr/local/cuda-13.0/bin:/usr/local/cuda/bin:$(PATH)

NVCC      ?= nvcc
CXX       ?= g++
READELF   ?= readelf
TARGET_ARCH ?= $(shell uname -m)

ifeq ($(TARGET_ARCH),x86_64)
HOST_ARCH_CXXFLAGS := -march=x86-64-v3 -mno-avx512f
else ifeq ($(TARGET_ARCH),aarch64)
HOST_ARCH_CXXFLAGS := -march=armv8.2-a
else ifeq ($(TARGET_ARCH),arm64)
HOST_ARCH_CXXFLAGS := -march=armv8.2-a
else
$(error unsupported TARGET_ARCH '$(TARGET_ARCH)' (supported: x86_64, aarch64))
endif

BUILD_DIR := ../../build
OBJ_DIR   := $(BUILD_DIR)/cuda-obj
COV_DIR   := $(BUILD_DIR)/cuda-cov-host
FORBIDDEN_NEEDED_RE := \(NEEDED\).*\[(libcudart|libcufft|libgmp|libzstd|libcrypto|libssl|liburing|libaio)\.so

CUDA_ARCH_FLAGS ?= \
	-gencode arch=compute_80,code=sm_80 \
	-gencode arch=compute_86,code=sm_86 \
	-gencode arch=compute_89,code=sm_89 \
	-gencode arch=compute_90,code=sm_90 \
	-gencode arch=compute_120,code=sm_120 \
	-gencode arch=compute_120,code=compute_120

TEST_ARCH_FLAGS ?= -arch=native

NVCC_COMMON_FLAGS := -std=c++20 -O3 --cudart static --threads 0 \
	-I../common -Iinclude \
	-Werror all-warnings \
	-Xcompiler -Wall,-Wextra,-Werror

NVCC_FLAGS      := $(NVCC_COMMON_FLAGS) $(CUDA_ARCH_FLAGS)
NVCC_TEST_FLAGS := $(NVCC_COMMON_FLAGS) $(TEST_ARCH_FLAGS)

HOST_CXXFLAGS := -std=c++20 -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer \
	-pthread -Wall -Wextra -Werror -I../common -Iinclude

HOST_REL_CXXFLAGS := -std=c++20 -O3 $(HOST_ARCH_CXXFLAGS) -pthread -Wall -Wextra -Werror \
	-I../common -Iinclude

COMMON_HDRS := $(wildcard ../common/*.hpp) $(wildcard include/*.cuh) $(wildcard include/*.hpp)
CUDA_OBJS   := $(OBJ_DIR)/cuda_leaf_15smooth.o $(OBJ_DIR)/main.o
BIN         := $(BUILD_DIR)/fibtitan-cuda
TEST_DEV    := $(BUILD_DIR)/test_cuda_leaf_device
TEST_HOST   := $(BUILD_DIR)/test_cuda_leaf_host

.PHONY: all release remote-build check-ptxas-spill test test-device test-host test-sanitizer test-sanitizer-full coverage-host clean

all: $(BIN)

release: all

remote-build:
	$(MAKE) -j$$(nproc) OBJ_DIR="$(BUILD_DIR)/cuda-obj-remote" CUDA_ARCH_FLAGS="-arch=native" BIN="$(BIN)" all

$(OBJ_DIR):
	@mkdir -p $(OBJ_DIR)

$(OBJ_DIR)/main.o: src/main.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(CXX) $(HOST_REL_CXXFLAGS) -x c++ -c $< -o $@

$(OBJ_DIR)/%.o: src/%.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_FLAGS) -c $< -o $@

$(BIN): $(CUDA_OBJS)
	$(NVCC) -std=c++20 -O3 --cudart static $(CUDA_ARCH_FLAGS) $^ -Xlinker -lpthread -o $@
	@if [ "$(TARGET_ARCH)" = "x86_64" ]; then \
		if objdump -d $@ | grep -q 'zmm'; then \
			echo "ERROR: AVX-512 zmm instruction found in $@" >&2; \
			exit 1; \
		fi; \
	fi
	@if ! printf ' 0x0000000000000001 (NEEDED) Shared library: [libaio.so.1]\n' | grep -qE '$(FORBIDDEN_NEEDED_RE)'; then \
		echo "ERROR: PROTO-04 negative check failed (readelf -d filter must reject libaio.so.1)" >&2; \
		exit 1; \
	fi
	@if $(READELF) -d $@ | grep -qE '$(FORBIDDEN_NEEDED_RE)'; then \
		echo "ERROR: forbidden dynamic library dependency in $@" >&2; \
		$(READELF) -d $@ >&2; \
		exit 1; \
	fi
	@echo "[OK] built $@ (0 zmm, 0 forbidden dynamic libs via readelf -d)"

check-ptxas-spill: | $(OBJ_DIR)
	@echo "==> Checking ptxas stack frames and register spills across sm_80..sm_120..."
	@log="$(OBJ_DIR)/ptxas.log"; \
	rm -f "$$log"; \
	$(NVCC) $(NVCC_FLAGS) --ptxas-options=-v -c src/cuda_leaf_15smooth.cu -o "$(OBJ_DIR)/check_cuda_leaf.o" 2>&1 | tee "$$log"; \
	python3 -c 'import re, sys; txt = open(sys.argv[1], encoding="utf-8").read(); cur = None; hot = ("k_reduce_pad_u64", "k_reduce_from_tail", "k_dft_head_15smooth_fwd", "k_dft_head_15smooth_inv", "k_bailey_col_ntt_256", "k_bailey_twiddle_transpose_32x33", "k_bailey_row_ntt_256", "k_bailey_row_sqr_roundtrip_256", "k_pointwise_sqr_mul", "k_gpu_garner_local", "k_gpu_carry_scan_blocks", "k_gpu_carry_propagate"); seen = {h: 0 for h in hot}; bad = []; exec("for line in txt.splitlines():\n m = re.search(r\"Function properties for (\\S+)\", line)\n if m:\n  cur = m.group(1)\n  for h in hot:\n   if h in cur: seen[h] += 1\n if cur and any(h in cur for h in hot):\n  if re.search(r\"[1-9]\\d*\\s+bytes\\s+(stack frame|spill stores|spill loads)\", line): bad.append(f\"{cur}: {line.strip()}\")"); missing = [h for h, c in seen.items() if c == 0]; print("PTXAS:", seen); print("PTXAS_BAD:", bad) if bad else None; sys.exit(1 if (missing or bad) else 0)' "$$log"; \
	rm -f "$$log" "$(OBJ_DIR)/check_cuda_leaf.o"

$(OBJ_DIR)/cuda_leaf_15smooth_test.o: src/cuda_leaf_15smooth.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_TEST_FLAGS) -c $< -o $@

$(OBJ_DIR)/test_cuda_leaf_device.o: tests/test_cuda_leaf_device.cu $(COMMON_HDRS) | $(OBJ_DIR)
	$(NVCC) $(NVCC_TEST_FLAGS) -c $< -o $@

$(TEST_DEV): $(OBJ_DIR)/test_cuda_leaf_device.o $(OBJ_DIR)/cuda_leaf_15smooth_test.o
	$(NVCC) -std=c++20 -O3 --cudart static $(TEST_ARCH_FLAGS) $^ -Xlinker -lpthread -o $@

$(TEST_HOST): tests/test_cuda_leaf_host.cpp $(COMMON_HDRS) | $(OBJ_DIR)
	$(CXX) $(HOST_CXXFLAGS) $< -o $@

test-host: $(TEST_HOST)
	ASAN_OPTIONS=detect_leaks=1:halt_on_error=1 UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1 $(TEST_HOST)

test-device: $(TEST_DEV)
	$(TEST_DEV)

test: test-host test-device

# Interactive gate runs full memcheck + --quick racecheck/initcheck to stay within
# local gate latency; use test-sanitizer-full for exhaustive un-flagged racecheck/initcheck.
test-sanitizer: $(TEST_DEV)
	compute-sanitizer --tool memcheck --error-exitcode=1 $(TEST_DEV)
	compute-sanitizer --tool racecheck --error-exitcode=1 $(TEST_DEV) --quick
	compute-sanitizer --tool initcheck --error-exitcode=1 $(TEST_DEV) --quick

test-sanitizer-full: $(TEST_DEV)
	compute-sanitizer --tool memcheck --error-exitcode=1 $(TEST_DEV)
	compute-sanitizer --tool racecheck --error-exitcode=1 $(TEST_DEV)
	compute-sanitizer --tool initcheck --error-exitcode=1 $(TEST_DEV)

coverage-host:
	@bash -euo pipefail -c '\
	cleanup() { \
		rm -rf "$(COV_DIR)"; \
		find . -maxdepth 4 \( -name "*.gcda" -o -name "*.gcno" -o -name "*.gcov" \) -delete 2>/dev/null || true; \
	}; \
	trap cleanup EXIT; \
	if awk "BEGIN { exit !(90.0 > 90.0) }"; then \
		echo "ERROR: PROTO-04 negative coverage threshold gate failed (90.0 must not pass > 90.0)"; \
		exit 1; \
	fi; \
	rm -rf "$(COV_DIR)"; \
	mkdir -p "$(COV_DIR)"; \
	$(CXX) -std=c++20 -O0 -g --coverage -pthread -Wall -Wextra -Werror \
		-I"$(CURDIR)/../common" -I"$(CURDIR)/include" \
		"$(CURDIR)/tests/test_cuda_leaf_host.cpp" -o "$(COV_DIR)/test_cuda_leaf_host_cov"; \
	"$(COV_DIR)/test_cuda_leaf_host_cov"; \
	(cd "$(COV_DIR)" && gcov -l test_cuda_leaf_host_cov-test_cuda_leaf_host.gcno >/dev/null); \
	pct=$$(awk -F: '\'' \
		/^        -:/ { next } \
		/^    #####:/ { miss++; next } \
		/^ *[0-9]+:/ { hit++; next } \
		END { \
			tot = hit + miss; \
			if (tot == 0) { printf "0.00"; exit 0 } \
			printf "%.2f", (100.0 * hit) / tot; \
		}'\'' "$(COV_DIR)"/*cuda_leaf_15smooth.cuh.gcov "$(COV_DIR)"/*cuda_worker_host.hpp.gcov); \
	echo "CUDA host line coverage (cuda_leaf_15smooth.cuh + cuda_worker_host.hpp): $${pct}% (required strictly > 90.0%)"; \
	echo "Note: gcov instruments host C++ headers only; PTX device kernels (cuda_leaf_15smooth.cu) are qualified by test-device, check-ptxas-spill (0 spill), and compute-sanitizer."; \
	if ! awk -v p="$$pct" "BEGIN { exit !(p > 90.0) }"; then \
		echo "ERROR: CUDA host coverage $${pct}% does not exceed 90.0%"; \
		grep -n "#####" "$(COV_DIR)"/*cuda_leaf_15smooth.cuh.gcov "$(COV_DIR)"/*cuda_worker_host.hpp.gcov || true; \
		exit 1; \
	fi; \
	echo "CUDA coverage-host gate PASSED ($${pct}% > 90.0%)"'

clean:
	rm -rf $(OBJ_DIR) $(BUILD_DIR)/cuda-obj-remote $(COV_DIR) $(BIN) $(TEST_DEV) $(TEST_HOST)
	find . -maxdepth 4 \( -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' \) -delete
