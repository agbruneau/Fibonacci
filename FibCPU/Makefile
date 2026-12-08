# Makefile for Fibonacci Calculator
# ===================================
# POSIX/WSL only: every recipe uses a POSIX shell ([ -f ], mkdir -p, ...).
# On Windows, run via WSL (`wsl make ...`); the native gate is scripts/check.ps1.

# Variables
BINARY_NAME=fibcalc
BINARY_UNIX=$(BINARY_NAME)_unix
BINARY_WIN=$(BINARY_NAME).exe
BUILD_DIR=./build
CMD_DIR=./cmd/fibcalc
ifndef GO
GO := $(shell bash scripts/check.sh --print-go 2>/dev/null || echo go)
endif
GO_BIN_DIR := $(patsubst %/,%,$(dir $(GO)))
ifneq ($(filter /%,$(GO)),)
export PATH := $(GO_BIN_DIR):$(HOME)/.local/bin:$(PATH)
endif
ifndef GOFMT
GOFMT := $(shell d=$$(dirname "$(GO)" 2>/dev/null); if [ -n "$$d" ] && [ -x "$$d/gofmt" ]; then echo "$$d/gofmt"; else echo gofmt; fi)
endif

# PGO Profile paths
PGO_PROFILE=$(CMD_DIR)/default.pgo
PGO_RAW_PROFILE=$(BUILD_DIR)/cpu.prof

# Version information (can be overridden via environment variables)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

# Linker flags for version injection
LDFLAGS=-ldflags="-s -w \
	-X github.com/agbruneau/Fibonacci/FibCPU/internal/app.Version=$(VERSION) \
	-X github.com/agbruneau/Fibonacci/FibCPU/internal/app.Commit=$(COMMIT) \
	-X github.com/agbruneau/Fibonacci/FibCPU/internal/app.BuildDate=$(BUILD_DATE)"
# NOT named GOFLAGS: that is a Go environment variable, and make re-exports any
# variable that also exists in the environment. The devcontainer, the Dockerfile
# and the CI workflow all set GOFLAGS=-trimpath, so `make build` there handed
# `go build` an environment GOFLAGS containing -ldflags and it refused to start:
# "go: parsing $$GOFLAGS: unknown flag -X". Found by the first CI docker job.
BUILD_FLAGS=$(LDFLAGS)

# Pinned developer tools (audit PRO-02). scripts/tools.env is KEY=value, which
# is valid Make syntax, so the same file feeds this Makefile, scripts/check.sh,
# scripts/check.ps1 and the CI workflow. Tools run via `go run <pkg>@<version>`
# so they are always rebuilt with the current toolchain — see the file header
# for why installed binaries and the go.mod `tool` directive were both rejected.
include scripts/tools.env

.PHONY: all build build-pgo build-all build-linux build-linux-arm64 build-windows build-windows-arm64 build-darwin clean test test-win test-short coverage coverage-check benchmark bench-baseline bench-versioned fuzz-smoke stats run run-fast run-calibrate help version install lint security vulncheck format check tidy deps upgrade pgo-profile pgo-check pgo-clean pgo-rebuild build-pgo-linux build-pgo-linux-arm64 build-pgo-windows build-pgo-windows-arm64 build-pgo-darwin build-pgo-all

# Default target
all: clean build test

## build: Build the application for current platform (uses PGO if profile exists)
build:
	@echo "Building $(BINARY_NAME) version $(VERSION)..."
	@mkdir -p $(BUILD_DIR)
	@if [ -f $(PGO_PROFILE) ]; then \
		echo "PGO profile found, building with PGO..."; \
		$(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR); \
	else \
		$(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR); \
	fi
	@echo "Build complete: $(BUILD_DIR)/$(BINARY_NAME)"

# POSIX-only (requires bash/date/tee)
## pgo-profile: Generate CPU profile from benchmarks for PGO
pgo-profile:
	@echo "Generating CPU profile for PGO..."
	@mkdir -p $(BUILD_DIR)
	$(GO) test -cpuprofile=$(PGO_RAW_PROFILE) -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchtime=5s -count=3 -run='^$$' ./internal/fibonacci/
	@if [ -f $(PGO_RAW_PROFILE) ]; then \
		mv $(PGO_RAW_PROFILE) $(PGO_PROFILE); \
		echo "Profile generated: $(PGO_PROFILE)"; \
	else \
		echo "Error: Profile generation failed"; \
		exit 1; \
	fi

## pgo-check: Verify PGO profile exists and is valid
pgo-check:
	@if [ ! -f $(PGO_PROFILE) ]; then \
		echo "Error: PGO profile not found at $(PGO_PROFILE)"; \
		echo "Run 'make pgo-profile' to generate it"; \
		exit 1; \
	fi
	@echo "PGO profile found: $(PGO_PROFILE)"

## build-pgo: Build with Profile-Guided Optimization (PGO)
build-pgo: pgo-check
	@echo "Building $(BINARY_NAME) with PGO..."
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)
	@echo "PGO Build complete: $(BUILD_DIR)/$(BINARY_NAME)"

## build-pgo-linux: Build for Linux (amd64) with PGO
build-pgo-linux: pgo-check
	@echo "Building for Linux (amd64) with PGO..."
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_UNIX) $(CMD_DIR)

## build-pgo-linux-arm64: Build for Linux (arm64) with PGO
build-pgo-linux-arm64: pgo-check
	@echo "Building for Linux (arm64) with PGO..."
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME)_linux_arm64 $(CMD_DIR)

## build-pgo-windows: Build for Windows (amd64) with PGO
build-pgo-windows: pgo-check
	@echo "Building for Windows (amd64) with PGO..."
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

## build-pgo-windows-arm64: Build for Windows (arm64) with PGO
build-pgo-windows-arm64: pgo-check
	@echo "Building for Windows (arm64) with PGO..."
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME)_windows_arm64.exe $(CMD_DIR)

## build-pgo-darwin: Build for macOS with PGO
build-pgo-darwin: pgo-check
	@echo "Building for macOS with PGO..."
	@mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME)_darwin_amd64 $(CMD_DIR)
	GOOS=darwin GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -pgo=$(PGO_PROFILE) -o $(BUILD_DIR)/$(BINARY_NAME)_darwin_arm64 $(CMD_DIR)

## build-pgo-all: Build for all platforms with PGO
build-pgo-all: build-pgo-linux build-pgo-linux-arm64 build-pgo-windows build-pgo-windows-arm64 build-pgo-darwin

## pgo-rebuild: Regenerate profile and build with PGO (full workflow)
pgo-rebuild: pgo-profile build-pgo
	@echo "PGO rebuild complete!"

## pgo-clean: Clean PGO profile and related artifacts
pgo-clean:
	@echo "Cleaning PGO artifacts..."
	@rm -f $(PGO_PROFILE) $(PGO_RAW_PROFILE)
	@echo "PGO clean complete"

## version: Display version information
version: build
	@$(BUILD_DIR)/$(BINARY_NAME) --version

## build-all: Build for all platforms (linux/windows amd64+arm64, macOS amd64+arm64)
build-all: build-linux build-linux-arm64 build-windows build-windows-arm64 build-darwin

## build-linux: Build for Linux (amd64)
build-linux:
	@echo "Building for Linux (amd64)..."
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_UNIX) $(CMD_DIR)

## build-linux-arm64: Build for Linux (arm64)
build-linux-arm64:
	@echo "Building for Linux (arm64)..."
	@mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME)_linux_arm64 $(CMD_DIR)

## build-windows: Build for Windows (amd64)
build-windows:
	@echo "Building for Windows (amd64)..."
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

## build-windows-arm64: Build for Windows (arm64)
build-windows-arm64:
	@echo "Building for Windows (arm64)..."
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME)_windows_arm64.exe $(CMD_DIR)

## build-darwin: Build for macOS (amd64 and arm64)
build-darwin:
	@echo "Building for macOS (amd64)..."
	@mkdir -p $(BUILD_DIR)
	GOOS=darwin GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME)_darwin_amd64 $(CMD_DIR)
	@echo "Building for macOS (arm64)..."
	GOOS=darwin GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME)_darwin_arm64 $(CMD_DIR)

## install: Install the binary to $GOPATH/bin
install:
	@echo "Installing $(BINARY_NAME)..."
	$(GO) install $(CMD_DIR)

## clean: Remove build artifacts
clean:
	@echo "Cleaning..."
	@rm -rf $(BUILD_DIR)
	@rm -f coverage.out coverage.html
	@$(GO) clean
	@echo "Clean complete"

# -shuffle=on -count=1 mirror the gate (audit TST-03): random order inside each
# package, and no cached results.
## test: Run all tests
test:
	@echo "Running tests..."
	$(GO) test -v -race -shuffle=on -count=1 -cover ./...

## test-win: Run all tests WITHOUT the race detector (Windows / no-CGO hosts)
test-win:
	@echo "Running tests (no -race; Windows/no-CGO)..."
	$(GO) test -v -shuffle=on -count=1 -cover ./...

## test-short: Run tests without slow ones
test-short:
	@echo "Running short tests..."
	$(GO) test -v -short ./...

## coverage: Generate test coverage report
coverage:
	@echo "Generating coverage report..."
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

# POSIX-only (requires awk)
## coverage-check: Fail if total coverage drops below the floor (single source: scripts/check.sh step 5)
coverage-check:
	@bash scripts/check.sh --coverage-only

## benchmark: Run benchmarks
benchmark:
	@echo "Running benchmarks..."
	$(GO) test -bench=. -benchmem ./internal/fibonacci/

# POSIX-only (shell loop). Seeds are replayed by every `go test`; this target is
# the mutation run, which nothing scheduled before (audit TST-04). CI runs the
# same targets weekly with a longer budget; 30s each is the local smoke test.
## fuzz-smoke: Run every fuzz target for 30s (mutation, not just seed replay)
fuzz-smoke:
	@for t in FuzzMul FuzzSqr; do \
		echo "==> internal/bigfft $$t"; \
		$(GO) test -run='^$$' -fuzz="^$$t$$" -fuzztime=30s ./internal/bigfft/ || exit 1; \
	done
	@for t in FuzzFastDoublingConsistency FuzzFastDoublingMod FuzzFFTBasedConsistency FuzzFibonacciIdentities FuzzProgressMonotonicity; do \
		echo "==> internal/fibonacci $$t"; \
		$(GO) test -run='^$$' -fuzz="^$$t$$" -fuzztime=30s ./internal/fibonacci/ || exit 1; \
	done

# POSIX-only (requires find/xargs/wc/awk)
## stats: Print package and LOC counts (canonical source for docs/ARCH.md)
##
## Replaces the hardcoded package/LOC numbers that drift on each refactor.
## Run this before refreshing the documentation if the counts look stale.
stats:
	@echo "── Package count ──"
	@printf "Total Go packages:   "; $(GO) list ./... | wc -l
	@printf "Under internal/:     "; $(GO) list ./internal/... | wc -l
	@printf "Under cmd/:          "; $(GO) list ./cmd/... | wc -l
	@echo ""
	@echo "── Lines of code (excluding _test.go) ──"
	@find . -name '*.go' -not -name '*_test.go' -not -path './.understand-anything/*' -print0 \
		| xargs -0 wc -l 2>/dev/null \
		| tail -1 \
		| awk '{print "Production LOC: "$$1}'
	@echo "── Lines of code (test files only) ──"
	@find . -name '*_test.go' -not -path './.understand-anything/*' -print0 \
		| xargs -0 wc -l 2>/dev/null \
		| tail -1 \
		| awk '{print "Test LOC:       "$$1}'

# POSIX-only (requires bash/date/tee)
## bench-baseline: Refresh docs/audits/bench-baseline.txt regression baseline
# Protocol (ADR-0015 D7, PERF-15): discard a 1x warm-up pass before recording
# -benchtime=3x -count=8 across 100K/1M/10M so cold pool/arena initialization
# does not inflate benchstat CIs and desensitize the 5% gate. Do not regenerate
# the baseline without a cause: it is the reference the 5% perf gate compares to.
##
## Use benchstat locally to compare new runs against this baseline at the
## documented 5% threshold (see docs/PERFORMANCE.md). Run this target on a
## quiet machine before bumping the baseline.
bench-baseline:
	@echo "Refreshing docs/audits/bench-baseline.txt ..."
	@mkdir -p docs/audits
	@$(GO) test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$$' \
		-benchmem -run='^$$' -count=1 -benchtime=1x ./internal/fibonacci/ > /dev/null
	@tmp_raw=$$(mktemp) && tmp_out=$$(mktemp) && \
		trap 'rm -f "$$tmp_raw" "$$tmp_out"' EXIT && \
		$(GO) test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$$' \
			-benchmem -run='^$$' -count=8 -benchtime=3x ./internal/fibonacci/ > "$$tmp_raw" && \
		{ \
			echo "# FibCPU regression baseline (ADR-0015 D7, PERF-15)"; \
			echo "# date: $$(date -u +%Y-%m-%dT%H:%M:%SZ)"; \
			echo "# go_version: $$($(GO) version)"; \
			echo "# commit: $$(git rev-parse HEAD 2>/dev/null || echo unknown)"; \
			echo "# command: $(GO) test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$$' -benchmem -run='^$$' -count=8 -benchtime=3x ./internal/fibonacci/"; \
			grep -E '^(goos:|goarch:|pkg:|cpu:|Benchmark)' "$$tmp_raw"; \
		} > "$$tmp_out" && \
		mv "$$tmp_out" docs/audits/bench-baseline.txt
	@echo "Baseline written. Review the diff and commit."

## bench-versioned: Comparable benchmark run with Go version and Git revision (see docs/PERFORMANCE.md)
##
## The -bench regex targets the three algorithmic subtests of
## BenchmarkFibonacci (FastDoubling / MatrixExp / FFTBased), so a single
## snapshot covers every algorithm (P3-03).
bench-versioned:
	@echo "Recording versioned benchmark snapshot to $(BUILD_DIR)/bench/"
	@mkdir -p $(BUILD_DIR)/bench
	@tmp_raw=$$(mktemp) && out_file="$(BUILD_DIR)/bench/snapshot-$$(date -u +%Y%m%d-%H%M%SZ 2>/dev/null || echo manual).txt" && \
		trap 'rm -f "$$tmp_raw"' EXIT && \
		$(GO) test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -count=3 -benchtime=2s ./internal/fibonacci/ > "$$tmp_raw" && \
		{ \
			echo "=== FibCalc benchmark snapshot ==="; \
			echo "Date (UTC): $$(date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)"; \
			echo "Git revision: $$(git rev-parse HEAD 2>/dev/null || echo unknown)"; \
			echo "Git describe: $$(git describe --tags --always --dirty 2>/dev/null || echo unknown)"; \
			echo "Go version: $$($(GO) version)"; \
			echo ""; \
			echo "Command: $(GO) test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -count=3 -benchtime=2s ./internal/fibonacci/"; \
			echo ""; \
			cat "$$tmp_raw"; \
		} | tee "$$out_file"

## run: Build and run the application with default settings
run: build
	@echo "Running $(BINARY_NAME)..."
	$(BUILD_DIR)/$(BINARY_NAME)

## run-fast: Quick run with small n value
run-fast: build
	$(BUILD_DIR)/$(BINARY_NAME) -n 1000 -algo fast -d

## run-calibrate: Run calibration mode
run-calibrate: build
	$(BUILD_DIR)/$(BINARY_NAME) --calibrate

## lint: Run linter (golangci-lint)
lint:
	@echo "Running linter ($(GOLANGCI_LINT))..."
	@$(GO) run $(GOLANGCI_LINT) run ./...

## security: Run security audit (gosec)
security:
	@echo "Running security audit ($(GOSEC))..."
	@$(GO) run $(GOSEC) ./...

## vulncheck: Scan dependencies for known vulnerabilities (gate step 6)
vulncheck:
	@echo "Running vulnerability scan ($(GOVULNCHECK))..."
	@$(GO) run $(GOVULNCHECK) ./...

## format: Format Go code
format:
	@echo "Formatting code..."
	$(GO) fmt ./...
	$(GOFMT) -s -w .

## check: Run the canonical pre-commit gate (delegates to scripts/check.sh)
check:
	@bash scripts/check.sh

## tidy: Tidy up go.mod and go.sum
tidy:
	@echo "Tidying modules..."
	$(GO) mod tidy
	$(GO) mod verify

## deps: Download dependencies
deps:
	@echo "Downloading dependencies..."
	$(GO) mod download

# Patch-level only (audit DEP-03). The book asks for deliberate upgrades; a
# blanket `go get -u ./...` moves minor versions of every direct and indirect
# dependency in one unreviewable step. For a minor or major bump, name the
# module: `go get example.com/mod@v1.4.0 && make tidy && make check`.
## upgrade: Upgrade dependencies to their latest PATCH release
upgrade:
	@echo "Upgrading dependencies (patch level only)..."
	$(GO) get -u=patch ./...
	$(GO) mod tidy

## help: Display this help message
help:
	@echo "Available targets:"
	@awk 'BEGIN {FS = ":[[:space:]]*"} /^##[[:space:]]+/ {sub(/^##[[:space:]]+/, "", $$0); split($$0, a, ":[[:space:]]*"); printf "  %-24s %s\n", a[1], substr($$0, length(a[1]) + 2)}' $(MAKEFILE_LIST)

.DEFAULT_GOAL := help
