# POSIX/WSL Makefile for FibGPU.
# On Windows native, run scripts/check.ps1.

BINARY_NAME := fibgpu
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/fibgpu
GO ?= $(shell bash -c 'if command -v go >/dev/null 2>&1; then v=$$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null && command -v go && exit 0; fi; gp=$$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "$$HOME/go"); best=""; bestv=""; for c in /usr/local/go/bin/go "$$HOME"/sdk/go1.*/bin/go "$$gp"/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go; do [ -x "$$c" ] || continue; v=$$(GOTOOLCHAIN=local "$$c" env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then if [ -z "$$bestv" ] || [ "$$(printf "%s\n%s\n" "$$bestv" "$$v" | sort -V | tail -n1)" = "$$v" ]; then bestv="$$v"; best="$$c"; fi; fi; done; echo "$${best:-go}"')

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fibonacci/FibGPU/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fibonacci/FibGPU/internal/cli.Commit=$(COMMIT)"

include scripts/tools.env

.PHONY: build build-win build-flint build-cuda check check-wsl check-colab-smoke test lint vulncheck clean help

build:
	@mkdir -p $(BUILD_DIR)
	$(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

build-win:
	@mkdir -p $(BUILD_DIR)
	GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

build-flint:
	@bash scripts/build-flint-wsl.sh

build-cuda:
	@bash scripts/build-cuda-wsl.sh

check:
	@bash scripts/check.sh

check-wsl:
	@bash scripts/check-wsl.sh

check-colab-smoke:
	@bash scripts/check-colab-smoke.sh

test: build
	FIBGPU_BIN="$(CURDIR)/build/$(BINARY_NAME)" $(GO) test -v -race -shuffle=on -count=1 ./...

lint:
	@$(GO) run $(GOLANGCI_LINT) run ./...

vulncheck:
	@$(GO) run $(GOVULNCHECK) ./...

clean:
	@rm -rf $(BUILD_DIR) coverage.out coverage.html
	@$(GO) clean

help:
	@echo "Available targets: build, build-win, build-flint, build-cuda, check, check-wsl, check-colab-smoke, test, lint, vulncheck, clean"

.DEFAULT_GOAL := help
