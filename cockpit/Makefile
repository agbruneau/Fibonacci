# Makefile for Fibonacci Web Cockpit (cockpit/)
# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.

BINARY_NAME := cockpit
ifeq ($(OS),Windows_NT)
BINARY_EXT := .exe
else
BINARY_EXT :=
endif
BUILD_DIR := ./build
CMD_DIR := ./cmd/cockpit
GO ?= go

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Never name this GOFLAGS: Make re-exports environment variables of the same name.
BUILD_FLAGS := -ldflags="-s -w -X main.Version=$(VERSION) -X main.Commit=$(COMMIT)"

# Auto-detect race detector availability on Windows vs POSIX hosts.
ifeq ($(OS),Windows_NT)
HAS_CC := $(shell where gcc >NUL 2>&1 && echo 1 || (where clang >NUL 2>&1 && echo 1 || echo 0))
ifeq ($(HAS_CC),1)
RACE_FLAG := -race
else
RACE_FLAG :=
endif
else
RACE_FLAG := -race
endif

.PHONY: dev build build-ui build-go test test-win test-e2e check clean help

dev:
	$(GO) run $(BUILD_FLAGS) $(CMD_DIR) --dev --no-open

build-ui:
	npm --prefix web run build

build-go:
	@mkdir -p $(BUILD_DIR)
	$(GO) build -tags embed_ui -trimpath $(BUILD_FLAGS) -o $(BUILD_DIR)/$(BINARY_NAME)$(BINARY_EXT) $(CMD_DIR)

build: build-ui build-go

test:
	$(GO) test $(RACE_FLAG) -tags embed_ui -shuffle=on -count=1 ./...

test-win:
	$(GO) test -tags embed_ui -shuffle=on -count=1 ./...

test-e2e:
	npm --prefix web run test:e2e

check:
	$(GO) vet -tags embed_ui ./...
	$(GO) test $(RACE_FLAG) -tags embed_ui -shuffle=on -count=1 ./...
	@if [ -f web/package.json ]; then npm --prefix web run typecheck && npm --prefix web run test; fi

clean:
	@rm -rf $(BUILD_DIR) coverage.out coverage.html
	@$(GO) clean

help:
	@echo "Available targets: dev, build, build-ui, build-go, test, test-win, test-e2e, check, clean"

.DEFAULT_GOAL := help
