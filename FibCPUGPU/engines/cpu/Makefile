CXX ?= g++
BASE_CXXFLAGS := -std=c++20 -O3 -march=haswell -mavx2 -mbmi2 -madx -pthread -Wall -Wextra -Werror -I../common -Isrc
CXXFLAGS ?= $(BASE_CXXFLAGS)

BUILD_DIR ?= ../../build
EXE_EXT ?=
TARGET := $(BUILD_DIR)/fibcpugpu-cpu$(EXE_EXT)

SRCS := src/main.cpp src/takahashi_cpu.cpp src/range_l1tiled.cpp
OBJS := $(patsubst src/%.cpp,$(BUILD_DIR)/cpu_obj_wsl/%.o,$(SRCS))

TEST_BIN_DIR := $(BUILD_DIR)/cpu_tests_wsl
TESTS_NO_GMP := \
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT) \
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT) \
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)
TEST_GMP := $(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT)

.PHONY: all clean test test-no-gmp

all: $(TARGET)

$(BUILD_DIR)/cpu_obj_wsl/%.o: src/%.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) -c $< -o $@

$(TARGET): $(OBJS)
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $(LDFLAGS) $^ -o $@

$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT): tests/test_common_arith.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $< -o $@ $(LDFLAGS)

$(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT): tests/test_mul_sub_gmp.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $< -o $@ -lgmp $(LDFLAGS)

$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT): tests/test_l1tiled_range.cpp src/range_l1tiled.cpp src/takahashi_cpu.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $^ -o $@ $(LDFLAGS)

$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT): tests/test_protocol_cpu.cpp src/takahashi_cpu.cpp src/range_l1tiled.cpp
	@mkdir -p $(dir $@)
	$(CXX) $(CXXFLAGS) $^ -o $@ $(LDFLAGS)

test-no-gmp: $(TESTS_NO_GMP)
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT)
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT)
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)

test: $(TESTS_NO_GMP) $(TEST_GMP)
	$(TEST_BIN_DIR)/test_common_arith$(EXE_EXT)
	$(TEST_BIN_DIR)/test_mul_sub_gmp$(EXE_EXT)
	$(TEST_BIN_DIR)/test_l1tiled_range$(EXE_EXT)
	$(TEST_BIN_DIR)/test_protocol_cpu$(EXE_EXT)

clean:
	rm -f $(BUILD_DIR)/cpu_obj_wsl/*.o $(TEST_BIN_DIR)/* $(TARGET)
