# POSIX/WSL Makefile for FibCockpit (0 CU for all standard targets).
# On Windows native, run scripts/check.ps1.

BINARY_NAME := cockpit
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/cockpit
GO ?= $(shell bash -c 'best=""; bestv=""; if command -v go >/dev/null 2>&1; then v=$$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then best="$$(command -v go)"; bestv="$$v"; fi; fi; gp=$$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "$$HOME/go"); for c in /usr/local/go/bin/go "$$HOME"/sdk/go1.*/bin/go "$$gp"/pkg/mod/golang.org/toolchain@v0.0.1-go1.*.linux-*/bin/go; do [ -x "$$c" ] || continue; v=$$(GOTOOLCHAIN=local "$$c" env GOVERSION 2>/dev/null); m=$${v#go1.}; m=$${m%%.*}; if [ -n "$$m" ] && [ "$$m" -ge 26 ] 2>/dev/null; then if [ -z "$$bestv" ] || [ "$$(printf "%s\n%s\n" "$$bestv" "$$v" | sort -V | tail -n1)" = "$$v" ]; then bestv="$$v"; best="$$c"; fi; fi; done; echo "$${best:-go}"')

VERSION ?= $(shell git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "0.1.0")
COMMIT ?= $(shell git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)"

include scripts/tools.env

.PHONY: build-web build build-win build-dev check check-go test fuzz-smoke lint vuln vulncheck clean help

build-web:
	pnpm --dir web build

build: build-web
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local $(GO) build -tags embed_web $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

build-win: build-web
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local GOOS=windows GOARCH=amd64 $(GO) build -tags embed_web $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

build-dev:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

check:
	@bash scripts/check.sh

check-go:
	@bash scripts/check.sh --go-only

test:
	GOTOOLCHAIN=local $(GO) test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...

fuzz-smoke:
	GOTOOLCHAIN=local $(GO) test -run='^$$' -fuzz='^FuzzNormalizeExitCode$$' -fuzztime=30s ./internal/adapters
	GOTOOLCHAIN=local $(GO) test -run='^$$' -fuzz='^FuzzSchedulerStateMachine$$' -fuzztime=30s ./internal/scheduler

lint:
	@GOTOOLCHAIN=local $(GO) run $(GOLANGCI_LINT) run ./...

vuln: vulncheck

vulncheck:
	@GOTOOLCHAIN=local $(GO) run $(GOVULNCHECK) ./...

clean:
	@rm -rf $(BUILD_DIR) internal/webui/dist coverage.out coverage.html \
		web/coverage web/test-results web/playwright-report web/.vite \
		internal/adapters/embedded/__pycache__
	@GOTOOLCHAIN=local $(GO) clean

help:
	@echo "Available targets: build-web, build, build-win, build-dev, check, check-go, test, fuzz-smoke, lint, vuln, vulncheck, clean, help"

.DEFAULT_GOAL := help
