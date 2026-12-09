CC ?= gcc
FLINT_PREFIX ?= $(HOME)/.cache/fibgpu-deps/prefix

BUILD_ROOT := ../../build
OBJ_DIR := $(BUILD_ROOT)/cpu-flint
BIN := $(BUILD_ROOT)/fib_flint
TEST_BIN := $(BUILD_ROOT)/test_fib_flint
TEST_MPN64_BIN := $(BUILD_ROOT)/test_mpn_64bit

CSTD := -std=c17
OPTFLAGS := -O3 -march=haswell -mavx2 -mfma
WARNFLAGS := -Wall -Wextra -Werror
DEFS := -D_POSIX_C_SOURCE=200809L
INCLUDES := -Isrc -I$(FLINT_PREFIX)/include

CFLAGS ?= $(CSTD) $(OPTFLAGS) $(WARNFLAGS) $(DEFS) $(INCLUDES)
STATIC_LIBS := $(FLINT_PREFIX)/lib/libflint.a $(FLINT_PREFIX)/lib/libmpfr.a $(FLINT_PREFIX)/lib/libgmp.a
LDLIBS := -lzstd -lpthread -lm

LIB_OBJS := $(OBJ_DIR)/fibc_io.o $(OBJ_DIR)/protocol.o $(OBJ_DIR)/fib_sci.o
MAIN_OBJ := $(OBJ_DIR)/fib_flint.o
TEST_LIB_OBJ := $(OBJ_DIR)/fib_flint_lib.o
TEST_OBJ := $(OBJ_DIR)/test_fib_flint.o
TEST_MPN64_OBJ := $(OBJ_DIR)/test_mpn_64bit.o

.PHONY: all test test-mpn64 clean check-static

all: $(BIN) check-static

$(OBJ_DIR):
	@mkdir -p $(OBJ_DIR)

$(OBJ_DIR)/fibc_io.o: src/fibc_io.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(OBJ_DIR)/protocol.o: src/protocol.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(OBJ_DIR)/fib_sci.o: src/fib_sci.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(OBJ_DIR)/fib_flint.o: src/fib_flint.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(OBJ_DIR)/fib_flint_lib.o: src/fib_flint.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -DFIB_FLINT_NO_MAIN -c $< -o $@

$(OBJ_DIR)/test_fib_flint.o: tests/test_fib_flint.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(OBJ_DIR)/test_mpn_64bit.o: tests/test_mpn_64bit.c src/fib_internal.h | $(OBJ_DIR)
	$(CC) $(CFLAGS) -c $< -o $@

$(BIN): $(MAIN_OBJ) $(LIB_OBJS) $(STATIC_LIBS)
	@mkdir -p $(BUILD_ROOT)
	$(CC) $(CFLAGS) $(MAIN_OBJ) $(LIB_OBJS) $(STATIC_LIBS) $(LDLIBS) -o $@

$(TEST_BIN): $(TEST_OBJ) $(TEST_LIB_OBJ) $(LIB_OBJS) $(STATIC_LIBS)
	@mkdir -p $(BUILD_ROOT)
	$(CC) $(CFLAGS) $(TEST_OBJ) $(TEST_LIB_OBJ) $(LIB_OBJS) $(STATIC_LIBS) $(LDLIBS) -o $@

$(TEST_MPN64_BIN): $(TEST_MPN64_OBJ) $(TEST_LIB_OBJ) $(LIB_OBJS) $(STATIC_LIBS)
	@mkdir -p $(BUILD_ROOT)
	$(CC) $(CFLAGS) $(TEST_MPN64_OBJ) $(TEST_LIB_OBJ) $(LIB_OBJS) $(STATIC_LIBS) $(LDLIBS) -o $@

check-static: $(BIN) $(MAIN_OBJ) $(LIB_OBJS)
	@if ldd $(BIN) | grep -qE 'lib(flint|gmp|mpfr)\.so'; then \
		echo "FAIL: dynamic link to flint/gmp/mpfr detected"; \
		ldd $(BIN); \
		exit 1; \
	fi
	@if nm -u $(MAIN_OBJ) $(LIB_OBJS) $(BIN) | grep -wE 'fmpz_fib_ui|mpz_fib_ui|fmpz_init|mpz_init|radix_init|radix_get_str_decimal'; then \
		echo "FAIL: forbidden fmpz_fib_ui, legacy init, or radix base-10 symbol imported"; \
		exit 1; \
	fi

test: all $(TEST_BIN)
	$(TEST_BIN)

test-mpn64: all $(TEST_MPN64_BIN)
	@if nm -u $(TEST_MPN64_BIN) | grep -wE 'fmpz_fib_ui|mpz_fib_ui|fmpz_init|mpz_init'; then \
		echo "FAIL: forbidden fmpz_fib_ui or legacy init symbol in test_mpn_64bit"; \
		exit 1; \
	fi
	$(TEST_MPN64_BIN)

clean:
	rm -rf $(OBJ_DIR) $(BIN) $(TEST_BIN) $(TEST_MPN64_BIN)
