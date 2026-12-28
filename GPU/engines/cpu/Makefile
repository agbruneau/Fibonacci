SHELL := /bin/bash
.SHELLFLAGS := -euo pipefail -c

CXX ?= g++
GCOV ?= gcov
READELF ?= readelf
TARGET_ARCH ?= $(shell uname -m)

ifeq ($(TARGET_ARCH),x86_64)
ARCH_CXXFLAGS := -march=x86-64-v3
else ifeq ($(TARGET_ARCH),aarch64)
ARCH_CXXFLAGS := -march=armv8.2-a
else ifeq ($(TARGET_ARCH),arm64)
ARCH_CXXFLAGS := -march=armv8.2-a
else
$(error unsupported TARGET_ARCH '$(TARGET_ARCH)' (supported: x86_64, aarch64))
endif

BUILD_DIR := ../../build
OBJ_DIR := $(BUILD_DIR)/cpu_obj
COV_DIR := $(BUILD_DIR)/cpu_cov
TARGET := $(BUILD_DIR)/fibtitan-cpu

COMMON_HEADERS := $(wildcard ../common/*.hpp)
SRC := src/main.cpp
TEST_SRC := tests/test_titan_m1_m2.cpp

FORBIDDEN_NEEDED_RE := \(NEEDED\).*\[(libgmp|libzstd|libcudart|libcufft|libcrypto|libssl|liburing|libaio)\.so

BASE_CXXFLAGS := -std=c++20 -pthread -Wall -Wextra -Werror -I../common
CXXFLAGS := $(BASE_CXXFLAGS) -O3 $(ARCH_CXXFLAGS) -MMD -MP
ASAN_CXXFLAGS := $(BASE_CXXFLAGS) -O2 -g -fsanitize=address,undefined -fno-omit-frame-pointer -DFIBTITAN_CPU_NO_MAIN -Isrc
TSAN_CXXFLAGS := $(BASE_CXXFLAGS) -O2 -g -fsanitize=thread -DFIBTITAN_CPU_NO_MAIN -Isrc
BENCH_CXXFLAGS := $(BASE_CXXFLAGS) -O3 $(ARCH_CXXFLAGS) -DFIBTITAN_CPU_NO_MAIN -Isrc
COV_CXXFLAGS := $(BASE_CXXFLAGS) -O0 -g --coverage -DFIBTITAN_CPU_NO_MAIN -DFIBTITAN_COVERAGE_BUILD -Isrc

.PHONY: all release test test-asan test-tsan bench-scaling bench-shani coverage clean

all: $(TARGET)

release: all

$(TARGET): $(SRC) $(COMMON_HEADERS)
	@mkdir -p $(BUILD_DIR) $(OBJ_DIR)
	$(CXX) $(CXXFLAGS) -MF $(OBJ_DIR)/main.d -MT $@ $(SRC) -o $@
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
	@if ! printf ' 0x0000000000000001 (NEEDED) Shared library: [liburing.so.2]\n' | grep -qE '$(FORBIDDEN_NEEDED_RE)'; then \
		echo "ERROR: PROTO-04 negative check failed (readelf -d filter must reject liburing.so.2)" >&2; \
		exit 1; \
	fi
	@if $(READELF) -d $@ | grep -qE '$(FORBIDDEN_NEEDED_RE)'; then \
		echo "ERROR: forbidden dynamic library linked in $@" >&2; \
		$(READELF) -d $@ >&2; \
		exit 1; \
	fi
	@echo "[OK] built $@ ($(TARGET_ARCH), 0 zmm, 0 forbidden dynamic libs via readelf -d)"

test: $(TEST_SRC) $(SRC) $(COMMON_HEADERS)
	@set -euo pipefail; \
	bin="/tmp/fibtitan_cpu_asan_$$$$"; \
	cleanup() { rm -f "$$bin"; }; \
	trap cleanup EXIT; \
	$(CXX) $(ASAN_CXXFLAGS) $(TEST_SRC) -o "$$bin"; \
	ASAN_OPTIONS=detect_leaks=1:halt_on_error=1 UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1 "$$bin"

test-asan: test

test-tsan: $(TEST_SRC) $(SRC) $(COMMON_HEADERS)
	@set -euo pipefail; \
	bin="/tmp/fibtitan_cpu_tsan_$$$$"; \
	cleanup() { rm -f "$$bin"; }; \
	trap cleanup EXIT; \
	$(CXX) $(TSAN_CXXFLAGS) $(TEST_SRC) -o "$$bin"; \
	TSAN_OPTIONS=halt_on_error=1 setarch "$$(uname -m)" -R "$$bin" --filter=t1_2; \
	TSAN_OPTIONS=halt_on_error=1 setarch "$$(uname -m)" -R "$$bin" --filter=t1_5; \
	TSAN_OPTIONS=halt_on_error=1 setarch "$$(uname -m)" -R "$$bin" --filter=test_slab_direct_pread_pool_o_direct_and_tsan; \
	TSAN_OPTIONS=halt_on_error=1 setarch "$$(uname -m)" -R "$$bin" --filter=test_parallel_fastmod_merkle_and_toom_perf_parity

bench-scaling: $(TEST_SRC) $(SRC) $(COMMON_HEADERS)
	@set -euo pipefail; \
	bin="/tmp/fibtitan_cpu_bench_$$$$"; \
	cleanup() { rm -f "$$bin"; }; \
	trap cleanup EXIT; \
	$(CXX) $(BENCH_CXXFLAGS) $(TEST_SRC) -o "$$bin"; \
	"$$bin" --filter=test_ntt_24t_scaling_and_determinism

bench-shani: $(TEST_SRC) $(SRC) $(COMMON_HEADERS)
	@set -euo pipefail; \
	bin="/tmp/fibtitan_cpu_shani_$$$$"; \
	cleanup() { rm -f "$$bin"; }; \
	trap cleanup EXIT; \
	$(CXX) $(BENCH_CXXFLAGS) $(TEST_SRC) -o "$$bin"; \
	"$$bin" --filter=test_sha256_shani_throughput_sanity

coverage: $(TEST_SRC) $(SRC) $(COMMON_HEADERS)
	@set -euo pipefail; \
	cov_dir="/tmp/fibtitan_cpu_cov_$$$$"; \
	cleanup() { \
		rm -rf "$$cov_dir" "$(COV_DIR)"; \
		find . ../common -type f \( -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' \) -delete; \
	}; \
	trap cleanup EXIT; \
	mkdir -p "$$cov_dir"; \
	if awk 'BEGIN { exit !(90.0 > 90.0) }'; then \
		echo "ERROR: PROTO-04 negative check failed (90.0 must be rejected)" >&2; \
		exit 1; \
	fi; \
	$(CXX) -std=c++20 -pthread -Wall -Wextra -Werror -O0 -g --coverage -DFIBTITAN_CPU_NO_MAIN -DFIBTITAN_COVERAGE_BUILD -I"$$PWD/../common" -I"$$PWD/src" "$$PWD/$(TEST_SRC)" -o "$$cov_dir/test_cov"; \
	"$$cov_dir/test_cov"; \
	(cd "$$cov_dir" && $(GCOV) -l test_cov-test_titan_m1_m2.gcno >/dev/null); \
	awk ' \
		FNR == 1 { \
			src = ""; \
			if (match($$0, /0:Source:(.*)$$/)) { \
				src = substr($$0, RSTART + 9); \
			} \
			keep = (src ~ /(^|\/)common\/[^\/]+\.hpp$$/ || src ~ /(^|\/)src\/main\.cpp$$/); \
			if (keep) { \
				files[src] = 1; \
			} \
		} \
		keep { \
			if ($$0 ~ /^[[:space:]]*[0-9]+:/) { \
				cov[src]++; tot[src]++; total_cov++; total_lines++; \
			} else if ($$0 ~ /^[[:space:]]*(#####|=====):/) { \
				tot[src]++; total_lines++; \
			} \
		} \
		END { \
			nfiles = 0; \
			for (f in files) { \
				nfiles++; \
				p = (tot[f] > 0) ? (100.0 * cov[f] / tot[f]) : 0.0; \
				printf("  %-48s %5d / %5d (%6.2f%%)\n", f, cov[f] + 0, tot[f] + 0, p); \
			} \
			if (nfiles < 10 || total_lines == 0) { \
				printf("ERROR: expected >= 10 production files, got %d (lines=%d)\n", nfiles, total_lines) > "/dev/stderr"; \
				exit 1; \
			} \
			pct = 100.0 * total_cov / total_lines; \
			printf("TOTAL C++20 LINE COVERAGE: %d / %d = %.2f%% (gate: > 90.0%%)\n", total_cov, total_lines, pct); \
			if (!(pct > 90.0)) { \
				printf("FAIL: coverage %.2f%% does not exceed strict 90.0%% gate\n", pct) > "/dev/stderr"; \
				exit 1; \
			} \
		} \
	' "$$cov_dir"/*.gcov

clean:
	rm -rf $(TARGET) $(OBJ_DIR) $(COV_DIR)
	find . ../common -type f \( -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' \) -delete

-include $(OBJ_DIR)/main.d
