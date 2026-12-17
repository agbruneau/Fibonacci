CXX ?= g++
BASE_CXXFLAGS := -std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread -Wall -Wextra -Werror -MMD -MP -I../common -Isrc
CXXFLAGS ?= $(BASE_CXXFLAGS)

BUILD_DIR ?= ../../build
EXE_EXT ?=
TARGET := $(BUILD_DIR)/fibcpugpu-cpu$(EXE_EXT)

SRCS := src/main.cpp src/takahashi_cpu.cpp src/calc_c2_ntt.cpp src/range_l1tiled.cpp src/stride_qdelta.cpp src/stream_cpu.cpp
OBJS := $(patsubst src/%.cpp,$(BUILD_DIR)/cpu_obj_wsl/%.o,$(SRCS))
DEPS := $(OBJS:.o=.d)
COMMON_HDRS := $(wildcard ../common/*.hpp) src/cpu_ops.hpp

TEST_BIN_DIR := $(BUILD_DIR)/cpu_tests_wsl
TESTS_NO_GMP := \
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT) \
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT) \
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)
TEST_GMP := $(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT)
TEST_ARITH_TSAN := $(TEST_BIN_DIR)/test_common_arith_tsan$(EXE_EXT)
TEST_STRIDE := $(TEST_BIN_DIR)/test_stride_cache$(EXE_EXT)
TEST_STRIDE_TSAN := $(TEST_BIN_DIR)/test_stride_cache_tsan$(EXE_EXT)
TEST_SCI_STREAM := $(TEST_BIN_DIR)/test_sci_stream$(EXE_EXT)
TEST_STREAM_FORMATS := $(TEST_BIN_DIR)/test_stream_formats$(EXE_EXT)
TEST_C2 := $(TEST_BIN_DIR)/test_ntt_cpu_c2$(EXE_EXT)
TEST_DAG := $(TEST_BIN_DIR)/test_dag_ops$(EXE_EXT)

.PHONY: all clean test test-no-gmp test-stride test-stream test-c2 test-dag

all: $(TARGET)

$(BUILD_DIR)/cpu_obj_wsl/%.o: src/%.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) -c $< -o $@

$(TARGET): $(OBJS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $(LDFLAGS) $^ -o $@

$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT): tests/test_common_arith.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $< -o $@ $(LDFLAGS)

$(TEST_ARITH_TSAN): tests/test_common_arith.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) -g -O2 -fsanitize=thread $< -o $@ $(LDFLAGS)

$(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT): tests/test_mul_sub_gmp.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $< -o $@ -lgmp $(LDFLAGS)

$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT): tests/test_l1tiled_range.cpp src/range_l1tiled.cpp src/takahashi_cpu.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $^ -o $@ $(LDFLAGS)

$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT): tests/test_protocol_cpu.cpp src/takahashi_cpu.cpp src/range_l1tiled.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $^ -o $@ $(LDFLAGS)

$(TEST_SCI_STREAM): tests/test_sci_stream.cpp src/stream_cpu.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) tests/test_sci_stream.cpp src/stream_cpu.cpp -o $@ -lgmp $(LDFLAGS)

$(TEST_STREAM_FORMATS): tests/test_stream_formats.cpp src/stream_cpu.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) tests/test_stream_formats.cpp src/stream_cpu.cpp -o $@ -lgmp $(LDFLAGS)

test-stream: $(TEST_SCI_STREAM) $(TEST_STREAM_FORMATS)
	$(TEST_SCI_STREAM)
	$(TEST_STREAM_FORMATS)

$(TEST_STRIDE): tests/test_stride_cache.cpp src/stride_qdelta.cpp src/range_l1tiled.cpp src/takahashi_cpu.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $^ -o $@ -lgmp $(LDFLAGS)

$(TEST_STRIDE_TSAN): tests/test_stride_cache.cpp src/stride_qdelta.cpp src/range_l1tiled.cpp src/takahashi_cpu.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) -g -O2 -fsanitize=thread $^ -o $@ -lgmp $(LDFLAGS)

$(TEST_C2): tests/test_ntt_cpu_c2.cpp src/calc_c2_ntt.cpp src/takahashi_cpu.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) tests/test_ntt_cpu_c2.cpp src/calc_c2_ntt.cpp src/takahashi_cpu.cpp -o $@ -lgmp $(LDFLAGS)

test-c2: $(TEST_C2)
	$(TEST_C2)

$(TEST_DAG): tests/test_dag_ops.cpp $(COMMON_HDRS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) tests/test_dag_ops.cpp -o $@ -lgmp $(LDFLAGS)

test-dag: $(TEST_DAG)
	$(TEST_DAG)

test-stride: $(TEST_STRIDE) $(TEST_STRIDE_TSAN)
	$(TEST_STRIDE)
	TSAN_OPTIONS="halt_on_error=1" setarch x86_64 -R $(TEST_STRIDE_TSAN)

test-no-gmp: $(TESTS_NO_GMP)
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT)
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT)
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)

test: $(TESTS_NO_GMP) $(TEST_ARITH_TSAN) $(TEST_GMP) test-stride test-stream test-c2 test-dag
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT)
	TSAN_OPTIONS="halt_on_error=1" setarch x86_64 -R $(TEST_ARITH_TSAN)
	$(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT)
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT)
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)
	$(TEST_DAG)

clean:
	rm -f $(BUILD_DIR)/cpu_obj_wsl/*.o $(BUILD_DIR)/cpu_obj_wsl/*.d $(TEST_BIN_DIR)/* $(TARGET)

-include $(DEPS)
