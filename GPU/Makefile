# POSIX/WSL Makefile for FibTitan.
# On Windows native, run scripts/check.ps1.

BINARY_NAME := fibtitan
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/fibtitan
GO ?= $(shell bash -c 'best=""; bestv=""; if command -v go >/dev/null 2>&1; then v=$$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then best="$$(command -v go)"; bestv="$$v"; fi; fi; gp=$$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "$$HOME/go"); for c in /usr/local/go/bin/go "$$HOME"/sdk/go1.*/bin/go "$$gp"/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go; do [ -x "$$c" ] || continue; v=$$(GOTOOLCHAIN=local "$$c" env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then if [ -z "$$bestv" ] || [ "$$(printf "%s\n%s\n" "$$bestv" "$$v" | sort -V | tail -n1)" = "$$v" ]; then bestv="$$v"; best="$$c"; fi; fi; done; echo "$${best:-go}"')

VERSION ?= $(shell git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "0.2.0-m2")
COMMIT ?= $(shell git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fib/GPU/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fib/GPU/internal/cli.Commit=$(COMMIT)"

include scripts/tools.env

.PHONY: build build-go build-win build-wasm build-cpu build-cuda check test lint vuln vulncheck clean help

build:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

build-go: build

build-win:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

build-wasm:
	@mkdir -p $(BUILD_DIR)/verifier
	GOTOOLCHAIN=local GOOS=js GOARCH=wasm $(GO) build -trimpath -buildvcs=false -ldflags="-s -w" -o $(BUILD_DIR)/verifier/titancert.wasm ./cmd/titancert-wasm
	@goroot="$$(GOTOOLCHAIN=local $(GO) env GOROOT)"; \
	if [ -f "$$goroot/lib/wasm/wasm_exec.js" ]; then \
		cp "$$goroot/lib/wasm/wasm_exec.js" $(BUILD_DIR)/verifier/wasm_exec.js; \
	elif [ -f "$$goroot/misc/wasm/wasm_exec.js" ]; then \
		cp "$$goroot/misc/wasm/wasm_exec.js" $(BUILD_DIR)/verifier/wasm_exec.js; \
	else \
		echo "FAIL: wasm_exec.js not found under $$goroot"; exit 1; \
	fi
	@cp web/verifier/* $(BUILD_DIR)/verifier/

build-cpu:
	@$(MAKE) -C engines/cpu

build-cuda:
	@$(MAKE) -C engines/cuda

check:
	@bash scripts/check.sh

test: build
	FIBTITAN_BIN="$(CURDIR)/build/$(BINARY_NAME)" GOTOOLCHAIN=local $(GO) test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...

lint:
	@GOTOOLCHAIN=local $(GO) run $(GOLANGCI_LINT) run ./...

vuln: vulncheck

vulncheck:
	@GOTOOLCHAIN=local $(GO) run $(GOVULNCHECK) ./...

clean:
	@rm -rf $(BUILD_DIR) coverage.out coverage.html
	@GOTOOLCHAIN=local $(GO) clean

help:
	@echo "Available targets: build, build-go, build-win, build-wasm, build-cpu, build-cuda, check, test, lint, vuln, vulncheck, clean, help"

.DEFAULT_GOAL := help
