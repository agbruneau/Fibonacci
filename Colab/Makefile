# POSIX/WSL Makefile for FibColab (0 CU / 0 USD for all standard targets).
# On Windows native, run scripts/check.ps1.

BINARY_NAME := fibcolab
BINARY_WIN := $(BINARY_NAME).exe
BUILD_DIR := ./build
CMD_DIR := ./cmd/fibcolab

ifndef GO
GO := $(shell bash -c 'if grep -q -- "--print-go" scripts/check.sh 2>/dev/null; then b=$$(bash scripts/check.sh --print-go 2>/dev/null || true); if [ -n "$$b" ]; then echo "$$b"; exit 0; fi; fi; go_ok() { printf "%s\n" "$$1" | awk -F. "/^go1\./ { exit !(int(\$$2) >= 26) } /^go[2-9]\./ { exit 0 } { exit 1 }"; }; best=""; bestv=""; if command -v go >/dev/null 2>&1; then v=$$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true); if go_ok "$$v"; then best="$$(command -v go)"; bestv="$$v"; fi; fi; gp=$$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "$$HOME/go"); for c in /usr/local/go/bin/go "$$HOME"/sdk/go1.*/bin/go "$$HOME"/sdk/go2.*/bin/go "$$gp"/pkg/mod/golang.org/toolchain@v0.0.1-go*.linux-*/bin/go; do [ -x "$$c" ] || continue; v=$$(GOTOOLCHAIN=local "$$c" env GOVERSION 2>/dev/null || true); if go_ok "$$v"; then if [ -z "$$bestv" ] || [ "$$(printf "%s\n%s\n" "$$bestv" "$$v" | sort -V | tail -n1)" = "$$v" ]; then bestv="$$v"; best="$$c"; fi; fi; done; echo "$${best:-go}"')
endif
GO_BIN_DIR := $(patsubst %/,%,$(dir $(GO)))
ifneq ($(filter /%,$(GO)),)
export PATH := $(GO_BIN_DIR):$(HOME)/.local/bin:$(PATH)
endif
ifndef GOFMT
GOFMT := $(shell d=$$(dirname "$(GO)" 2>/dev/null); if [ -n "$$d" ] && [ -x "$$d/gofmt" ]; then echo "$$d/gofmt"; else echo gofmt; fi)
endif

# Scoped multi-module version tag (Colab/vX.Y.Z -> X.Y.Z), falling back to 1.0.0.
VERSION ?= $(shell bash -c 'v=$$(git -c core.autocrlf=true -c core.filemode=false describe --tags --match "Colab/v*" --dirty 2>/dev/null || true); if [ -n "$$v" ]; then printf "%s" "$$v" | sed "s|^Colab/v||; s|^Colab/||"; else echo "1.0.0"; fi')
COMMIT ?= $(shell git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Use BUILD_FLAGS rather than GOFLAGS so Make never overrides Go's GOFLAGS environment variable.
BUILD_FLAGS := -ldflags="-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=$(VERSION) -X github.com/agbruneau/Fib/Colab/internal/cli.Commit=$(COMMIT)"

include scripts/tools.env

.PHONY: build build-linux-arm64 build-win build-all check test coverage-check fuzz-smoke lint vuln vulncheck format stats clean help

## build: Build fibcolab for the current POSIX host
build:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)

## build-linux-arm64: Cross-compile fibcolab for linux/arm64
build-linux-arm64:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local GOOS=linux GOARCH=arm64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_NAME)_linux_arm64 $(CMD_DIR)

## build-win: Cross-compile fibcolab.exe for windows/amd64
build-win:
	@mkdir -p $(BUILD_DIR)
	GOTOOLCHAIN=local GOOS=windows GOARCH=amd64 $(GO) build $(BUILD_FLAGS) -trimpath -o $(BUILD_DIR)/$(BINARY_WIN) $(CMD_DIR)

## build-all: Build host Linux, linux/arm64, and windows/amd64 binaries
build-all: build build-linux-arm64 build-win

## check: Run the full POSIX/WSL2 quality gate (0 CU / 0 USD)
check:
	@bash scripts/check.sh

## test: Run all unit and local 0-CU E2E tests with -race and -shuffle=on
test:
	GOTOOLCHAIN=local $(GO) test -v -p=1 -race -shuffle=on -count=1 -timeout 30m ./...

## coverage-check: Enforce global and critical leaf coverage floors (0 CU / 0 USD)
coverage-check:
	@if grep -q -- '--coverage-only' scripts/check.sh 2>/dev/null; then \
		bash scripts/check.sh --coverage-only; \
	else \
		tmp_cov=$$(mktemp "$${TMPDIR:-/tmp}/fibcolab-cov.XXXXXX.out"); \
		trap 'rm -f "$$tmp_cov"' EXIT; \
		GOTOOLCHAIN=local $(GO) test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile="$$tmp_cov" ./... >/dev/null; \
		total=$$(LC_ALL=C GOTOOLCHAIN=local $(GO) tool cover -func="$$tmp_cov" | awk '/^total:/ {gsub(/%/,"",$$3); print $$3}'); \
		printf 'Total coverage: %s%%\n' "$$total"; \
		LC_ALL=C awk -v t="$$total" -v f="90.0" 'BEGIN { exit !(t+0 > f+0) }'; \
	fi

## fuzz-smoke: Run mutation fuzzing across every Fuzz* target (FUZZTIME=15s default, 0 CU)
fuzz-smoke:
	@found=0; \
	for pkg in $$(GOTOOLCHAIN=local $(GO) list ./...); do \
		targets=$$(GOTOOLCHAIN=local $(GO) test -list='^Fuzz' "$$pkg" 2>/dev/null | grep '^Fuzz' || true); \
		for t in $$targets; do \
			found=$$((found + 1)); \
			echo "==> $$pkg $$t"; \
			GOTOOLCHAIN=local $(GO) test -run='^$$' -fuzz="^$$t$$" -fuzztime=$${FUZZTIME:-15s} "$$pkg" || exit 1; \
		done; \
	done; \
	if [ "$$found" -eq 0 ]; then \
		echo "FAIL: no Fuzz* targets found across ./..." >&2; \
		exit 1; \
	fi; \
	echo "OK: fuzz-smoke passed ($$found targets)"

## lint: Run pinned golangci-lint across ./...
lint:
	@GOTOOLCHAIN=local $(GO) run $(GOLANGCI_LINT) run ./...

## vuln: Alias for vulncheck
vuln: vulncheck

## vulncheck: Run pinned govulncheck across ./...
vulncheck:
	@GOTOOLCHAIN=local $(GO) run $(GOVULNCHECK) ./...

## format: Format Go source files with go fmt and gofmt -s
format:
	GOTOOLCHAIN=local $(GO) fmt ./...
	$(GOFMT) -s -w .

## stats: Print canonical package and LOC counts for FibColab
stats:
	@echo "-- Package count --"
	@printf "Total Go packages:   "; GOTOOLCHAIN=local $(GO) list ./... | wc -l
	@printf "Under internal/:     "; GOTOOLCHAIN=local $(GO) list ./internal/... | wc -l
	@printf "Under cmd/:          "; GOTOOLCHAIN=local $(GO) list ./cmd/... | wc -l
	@echo ""
	@echo "-- Lines of code --"
	@find . -name '*.go' -not -name '*_test.go' -print0 \
		| xargs -0 wc -l 2>/dev/null \
		| tail -1 \
		| awk '{print "Production LOC: "$$1}'
	@find . -name '*_test.go' -print0 \
		| xargs -0 wc -l 2>/dev/null \
		| tail -1 \
		| awk '{print "Test LOC:       "$$1}'

## clean: Remove build, coverage, and Python cache artifacts
clean:
	@rm -rf $(BUILD_DIR) coverage.out coverage.html coverage_local \
		internal/colabcli/embedded/__pycache__ notebooks/.ipynb_checkpoints
	@GOTOOLCHAIN=local $(GO) clean

## help: Display available FibColab targets
help:
	@echo "FibColab targets (0 CU / 0 USD):"
	@awk 'BEGIN {FS = ":[[:space:]]*"} /^##[[:space:]]+/ {sub(/^##[[:space:]]+/, "", $$0); split($$0, a, ":[[:space:]]*"); printf "  %-20s %s\n", a[1], substr($$0, length(a[1]) + 2)}' $(MAKEFILE_LIST)

.DEFAULT_GOAL := help
