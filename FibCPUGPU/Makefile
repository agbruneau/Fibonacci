# POSIX/WSL Makefile for FibCPUGPU.
# On Windows native, run scripts/check.ps1.

BINARY_NAME := fibcpugpu
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/fibcpugpu
GO ?= $(shell bash -c 'if command -v go >/dev/null 2>&1; then v=$$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null && command -v go && exit 0; fi; gp=$$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "$$HOME/go"); best=""; bestv=""; for c in /usr/local/go/bin/go "$$HOME"/sdk/go1.*/bin/go "$$gp"/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go; do [ -x "$$c" ] || continue; v=$$(GOTOOLCHAIN=local "$$c" env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then if [ -z "$$bestv" ] || [ "$$(printf "%s\n%s\n" "$$bestv" "$$v" | sort -V | tail -n1)" = "$$v" ]; then bestv="$$v"; best="$$c"; fi; fi; done; echo "$${best:-go}"')

VERSION ?= $(shell git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Commit=$(COMMIT)"

include scripts/tools.env

.PHONY: build build-win build-cpu build-cuda test-cpu test-cuda test-stream check check-wsl test lint vuln vulncheck clean help

build:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

build-win:
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

build-cpu:
	@bash scripts/build-cpu-wsl.sh

build-cuda:
	@bash scripts/build-cuda-wsl.sh

test-cpu: build-cpu
	@$(MAKE) -C engines/cpu test

test-cuda: build-cuda
	@$(MAKE) -C engines/cuda test-stream

test-stream: build-cpu
	@$(MAKE) -C engines/cpu test-stream

check:
	@bash scripts/check.sh

check-wsl:
	@bash scripts/check-wsl.sh

test: build
	FIBCPUGPU_BIN="$(CURDIR)/build/$(BINARY_NAME)" $(GO) test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...

lint:
	@$(GO) run $(GOLANGCI_LINT) run ./...

vuln: vulncheck

vulncheck:
	@$(GO) run $(GOVULNCHECK) ./...

clean:
	@rm -rf $(BUILD_DIR) coverage.out coverage.html
	@$(GO) clean

help:
	@echo "Available targets: build, build-win, build-cpu, build-cuda, test-cpu, test-cuda, test-stream, check, check-wsl, test, lint, vuln, vulncheck, clean"

.DEFAULT_GOAL := help
