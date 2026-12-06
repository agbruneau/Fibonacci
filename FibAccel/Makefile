# POSIX/WSL Makefile for FibAccel.
# On Windows native, run scripts/check.ps1.

BINARY_NAME := fibaccel
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/fibaccel
GO := go

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fibonacci/FibAccel/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fibonacci/FibAccel/internal/cli.Commit=$(COMMIT)"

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
	FIBACCEL_BIN="$(CURDIR)/build/$(BINARY_NAME)" $(GO) test -v -race -shuffle=on -count=1 ./...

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
