#!/usr/bin/env bash
# check.sh - Local pre-commit gate for FibCPU (CGO / Linux / macOS hosts).
#
# Runs the canonical pre-commit checks in sequence, stopping at the first hard
# failure. Tests run WITH the race detector (-race), which requires a C
# toolchain (CGO). On Windows / no-CGO hosts use scripts/check.ps1 instead.
#
# Steps:
#   1. go build ./...
#   2. go vet ./...
#   3. go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...
#      (coverage floor derived from this run)
#   3b. gmp build tag: build+vet+test -tags gmp (hard when libgmp present, else skipped)
#   4. golangci-lint run ./...  (HARD — see below)
#   5. coverage floor (>= 90% on the module total)
#   6. govulncheck ./...  (HARD — audit DEP-01 / SEC-01)
#
# -shuffle=on randomizes test order within each package (audit TST-03; the book
# pairs it with -race as the CI default). A failure that appears only under
# shuffling is a real finding: it means a test depends on hidden shared state.
# -count=1 disables the test result cache so the gate always executes.
#
# --coverage-only: skip to a no-race test run + the coverage floor (used by
# `make coverage-check` so the floor has a single source of truth).
#
# Lint behaviour (changed by audit GATE-01, 2026-09-03): golangci-lint is now
# part of the HARD gate. It previously ran "soft" — findings and even outright
# execution failures were printed, then the script wrote "Overall: PASS" and
# exited 0. That masked a total loss of static analysis: the pinned v1.64.8
# binary could not analyze the module under a go1.27 toolchain (export data
# version 4), so for an unknown period only `go vet` was actually running.
# A missing binary is ALSO a hard failure now, for the same reason: a gate that
# silently checks nothing is worse than no gate.
#
# Tool versions are NOT installed by hand any more (audit PRO-02): they live in
# scripts/tools.env and are invoked with `go run <pkg>@<version>`, which rebuilds
# them with the current Go toolchain. That closes the GATE-01 failure class for
# good — an installed binary compiled against an older Go silently stops working,
# which is what happened to golangci-lint in 2026-09 and to govulncheck, gosec
# and staticcheck all at once on 2026-09-07. See scripts/tools.env for why the
# go.mod `tool` directive was measured and rejected.
#
# The expected state is zero findings. Tolerated cases live in TWO places:
#   1. .golangci.yml, in two distinct sections:
#      - linters.exclusions.rules (revive stutter, staticcheck SA1019, SA6002 in
#        bigfft pools, three named gocyclo overages, and the _test.go
#        relaxations — which since the v2 migration also cover noctx, whose
#        os/exec check the e2e suites trip deliberately);
#      - linters.settings.gosec.excludes, which is where G104 and G115 live —
#        NOT in exclusions.rules;
#   2. in-source annotations, which .golangci.yml does not list at all —
#      inline //nolint directives (gocognit in bigfft/fft_recursion.go,
#      gocritic in cli/completion/bash.go, fibonacci/common.go and
#      fibonacci/fibonacci_property_test.go, unparam in fibonacci/fft.go) plus
#      the #nosec G115 / G304 annotations across internal/bigfft,
#      internal/calibration/profile.go and cmd/generate-golden/main.go.
# Anything golangci-lint still reports outside those two sets is a real finding
# to fix, not a pre-approved exception.

set -euo pipefail

COVERAGE_FLOOR=90.0

# Run from repo root regardless of the caller's cwd.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

ensure_go_toolchain() {
    go_version_ge_26() {
        local v="$1"
        case "$v" in
            go1.*)
                local rest="${v#go1.}"
                local min="${rest%%.*}"
                [ -n "$min" ] && [ "$min" -ge 26 ] 2>/dev/null
                ;;
            go[2-9].*)
                return 0
                ;;
            *)
                return 1
                ;;
        esac
    }

    if command -v go >/dev/null 2>&1; then
        local cur_ver
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_version_ge_26 "${cur_ver}"; then
            return 0
        fi
    fi

    local gopath_val best_bin="" best_ver="" candidate cand_ver
    gopath_val="$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || true)"
    gopath_val="${gopath_val:-${HOME}/go}"

    shopt -s nullglob
    for candidate in \
        "/usr/local/go/bin/go" \
        "${HOME}/sdk"/go1.*/bin/go \
        "${HOME}/sdk"/go2.*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go*.linux-*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go*.darwin-*/bin/go; do
        [ -x "${candidate}" ] || continue
        cand_ver="$(GOTOOLCHAIN=local "${candidate}" env GOVERSION 2>/dev/null || true)"
        if go_version_ge_26 "${cand_ver}"; then
            if [ -z "${best_ver}" ] || [ "$(printf '%s\n%s\n' "${best_ver}" "${cand_ver}" | sort -V | tail -n1)" = "${cand_ver}" ]; then
                best_ver="${cand_ver}"
                best_bin="${candidate}"
            fi
        fi
    done
    shopt -u nullglob

    if [ -n "${best_bin}" ]; then
        export PATH="$(dirname "${best_bin}"):${PATH}"
        return 0
    fi

    echo "FAIL: Go >= 1.26 toolchain not found on PATH or in ${gopath_val}/pkg/mod/golang.org" >&2
    exit 1
}

ensure_go_toolchain

if [ "${1:-}" = "--print-go" ]; then
    command -v go
    exit 0
fi

# Pinned tool versions (single source of truth, shared with check.ps1, the
# Makefile and the CI workflow).
# shellcheck source=tools.env
. "${SCRIPT_DIR}/tools.env"

step() {
    printf '\n==> %s\n' "$1"
}

check_coverage_floor() {
    step "coverage floor (>= ${COVERAGE_FLOOR}%)"
    total="$(LC_ALL=C go tool cover -func=coverage.out | LC_ALL=C awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${total}" ]; then
        echo "FAIL: could not parse total coverage from coverage.out"
        exit 1
    fi
    printf 'Total coverage: %s%%\n' "${total}"
    if LC_ALL=C awk -v t="${total}" -v f="${COVERAGE_FLOOR}" 'BEGIN { exit (t+0 < f+0) }'; then
        printf 'OK: coverage %s%% >= %s%%\n' "${total}" "${COVERAGE_FLOOR}"
    else
        printf 'FAIL: coverage %s%% < %s%%\n' "${total}" "${COVERAGE_FLOOR}"
        exit 1
    fi
}

# --coverage-only: single-source entry point for `make coverage-check`
# (BUILD-03) — regenerate the profile (no -race: works on no-CGO hosts too)
# and apply the same floor as the full gate, nothing else.
if [ "${1:-}" = "--coverage-only" ]; then
    step "go test -shuffle=on -count=1 -coverprofile=coverage.out ./... (coverage-only mode)"
    go test -shuffle=on -count=1 -coverprofile=coverage.out ./... >/dev/null
    check_coverage_floor
    exit 0
fi

# 1. Build
step "go build ./..."
go build ./...
echo "OK: go build"

# 2. Vet
step "go vet ./..."
go vet ./...
echo "OK: go vet"

# 3. Tests + coverage (with race detector; requires CGO) — single run, one profile
step "go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./..."
go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...
echo "OK: go test -race -shuffle=on"

# 3b. GMP build tag (hard when libgmp is available, skipped otherwise).
# The gmp backend (CGO + libgmp) is not compiled by the default steps above;
# it has silently broken before (globalFactory, fixed in the 2026-07 audit).
# Header search covers the Debian/Ubuntu multiarch path as well as /usr/include.
step "gmp build tag (-tags gmp)"
if [ -f /usr/include/gmp.h ] || [ -f /usr/include/x86_64-linux-gnu/gmp.h ] || [ -f /usr/include/aarch64-linux-gnu/gmp.h ] || [ -f /opt/homebrew/include/gmp.h ] || [ -f /usr/local/include/gmp.h ]; then
    go build -tags gmp ./...
    go vet -tags gmp ./internal/fibonacci/
    go test -tags gmp -race -shuffle=on -count=1 ./internal/fibonacci/
    echo "OK: gmp build tag"
else
    echo "SKIP: gmp (libgmp headers not found; apt-get install libgmp-dev)"
fi

# 4. Lint (HARD — GATE-01). Built from source at the pinned version, so there is
# no PATH binary that can go stale against the toolchain.
step "golangci-lint run ./... (${GOLANGCI_LINT})"
# Any non-zero exit fails the gate: 1 means findings, higher codes mean the
# linter could not analyze the module at all (the GATE-01 failure mode).
if go run "${GOLANGCI_LINT}" run ./...; then
    echo "OK: golangci-lint"
else
    lint_status=$?
    echo "FAIL: golangci-lint exited ${lint_status}."
    if [ "${lint_status}" -ne 1 ]; then
        echo "      Exit != 1 means the linter could not run (config mismatch, or"
        echo "      the pinned version cannot build), not that your code has"
        echo "      findings. Check GOLANGCI_LINT in scripts/tools.env."
    fi
    exit 1
fi

# 5. Coverage floor (>= 90% on the module total) — derived from the profile above
check_coverage_floor

# 6. Vulnerability scan (HARD — audit DEP-01 / SEC-01). govulncheck reports only
# vulnerabilities your code can actually reach, so a finding here is actionable.
step "govulncheck ./... (${GOVULNCHECK})"
if go run "${GOVULNCHECK}" ./...; then
    echo "OK: govulncheck"
else
    echo "FAIL: govulncheck reported reachable vulnerabilities (or could not run)."
    exit 1
fi

# Summary
echo ""
echo "================ summary ================"
echo "build/vet/test/coverage: PASS"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "========================================"

# Every step above is hard (GATE-01): reaching here means all of them passed.
echo "Overall: PASS"
exit 0
