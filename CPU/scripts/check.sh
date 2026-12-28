#!/usr/bin/env bash
# check.sh - Local pre-commit gate for FibCPU (CGO / Linux / macOS hosts).
#
# Runs the canonical pre-commit checks in sequence, stopping at the first hard
# failure. Tests run WITH the race detector (-race), which requires a C
# toolchain (CGO). On Windows hosts use scripts/check.ps1 instead.
#
# Steps:
#   1. go build ./...
#   1b. 0 AVX-512 zmm instruction check on fibcalc (x86_64 + PROTO-04 negative witness)
#   2. go vet ./...
#   3. go test -race -shuffle=on -count=1 -coverprofile=<temp> ./...
#      (coverage floor derived from this run; temp profile cleaned via trap EXIT)
#   3b. gmp build tag: build+vet+test -tags gmp (hard when libgmp present, else skipped)
#   4. golangci-lint run ./...  (HARD — see below)
#   5. coverage floor (>= 90% on the module total)
#   6. govulncheck ./...  (HARD — audit DEP-01 / SEC-01)
#
# -shuffle=on randomizes test order within each package (audit TST-03). A
# failure that appears only under shuffling is a real finding: it means a test
# depends on hidden shared state. -count=1 disables the test result cache.
#
# --coverage-only: skip to a no-race test run + the coverage floor (used by
# `make coverage-check` so the floor has a single source of truth).
#
# Lint behaviour (changed by audit GATE-01, 2026-09-03): golangci-lint is part
# of the HARD gate. Tool versions live in scripts/tools.env and are invoked with
# `go run <pkg>@<version>` (audit PRO-02), closing the GATE-01 failure class.
#
# The expected state is zero findings. Tolerated cases live in TWO places:
#   1. .golangci.yml:
#      - linters.exclusions.rules (revive stutter, three named gocyclo overages
#        for fourierRecursiveUnified / Model.Update / AppConfig.Validate, and
#        _test.go relaxations including noctx);
#      - linters.settings.gosec.excludes (G104 only, duplicate of errcheck;
#        G115 is active globally);
#   2. in-source annotations audited by TestRepoInvariants/NoUnjustifiedNolint:
#      0 production //nolint directives (1 test-only //nolint in
#      fibonacci/fibonacci_property_test.go) plus targeted #nosec G115 / G304
#      annotations with documented bounds/rationale.
# Anything golangci-lint still reports outside those two sets is a real finding.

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

COVERAGE_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcpu-coverage.XXXXXX.out")"
ZMM_BIN_FILE=""
ZMM_DISASM_FILE=""
cleanup() {
    rm -f "${COVERAGE_FILE}" "${ZMM_BIN_FILE}" "${ZMM_DISASM_FILE}"
}
trap cleanup EXIT

step() {
    printf '\n==> %s\n' "$1"
}

check_coverage_floor() {
    step "coverage floor (>= ${COVERAGE_FLOOR}%)"
    total="$(LC_ALL=C go tool cover -func="${COVERAGE_FILE}" | LC_ALL=C awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${total}" ]; then
        echo "FAIL: could not parse total coverage from ${COVERAGE_FILE}"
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
    step "go test -shuffle=on -count=1 -coverprofile=<temp> ./... (coverage-only mode)"
    go test -shuffle=on -count=1 -coverprofile="${COVERAGE_FILE}" ./... >/dev/null
    check_coverage_floor
    exit 0
fi

# 1. Build
step "go build ./..."
go build ./...
echo "OK: go build"

# 1b. Zero AVX-512 zmm check on fibcalc module symbols (x86_64) + PROTO-04 negative witness
step "zero AVX-512 zmm check on fibcalc (module symbols)"
ZMM_STATUS="SKIP (non-x86_64 host)"
HOST_ARCH="$(uname -m)"
if [ "${HOST_ARCH}" = "x86_64" ] || [ "${HOST_ARCH}" = "amd64" ]; then
    if ! command -v objdump >/dev/null 2>&1; then
        echo "FAIL: objdump is required on x86_64 for the zero-zmm check"
        exit 1
    fi
    extract_module_disasm() {
        LC_ALL=C awk '/^[0-9a-fA-F]+ <.*>:$/ { in_mod = (index($0, "<github.com/agbruneau/Fib/CPU/") > 0) } in_mod { print }'
    }
    count_zmm_hits() {
        grep -cE '(^|[^[:alnum:]_])zmm[0-9]+([^[:alnum:]_]|$)' || true
    }
    # PROTO-04 negative witness: verify that the exact module filter rejects a synthetic zmm instruction.
    witness_hits="$(printf '0000000000001000 <github.com/agbruneau/Fib/CPU/internal/bigfft.proto04Witness>:\n  1000: 62 f1 fd 48 58 c1    vaddpd %%zmm1,%%zmm0,%%zmm0\n' | extract_module_disasm | count_zmm_hits)"
    if [ "${witness_hits}" -ne 1 ]; then
        echo "FAIL: zero-zmm filter failed PROTO-04 negative witness (got ${witness_hits}, want 1)"
        exit 1
    fi
    ZMM_BIN_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcalc-zmm.XXXXXX")"
    ZMM_DISASM_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcalc-zmm-disasm.XXXXXX")"
    go build -o "${ZMM_BIN_FILE}" ./cmd/fibcalc
    objdump -d "${ZMM_BIN_FILE}" | extract_module_disasm > "${ZMM_DISASM_FILE}"
    rm -f "${ZMM_BIN_FILE}"
    ZMM_BIN_FILE=""
    mod_syms="$(grep -cE '^[0-9a-fA-F]+ <github\.com/agbruneau/Fib/CPU/' "${ZMM_DISASM_FILE}" || true)"
    if [ "${mod_syms}" -lt 20 ]; then
        echo "FAIL: expected >= 20 module symbols in fibcalc disassembly, got ${mod_syms}"
        exit 1
    fi
    zmm_hits="$(count_zmm_hits < "${ZMM_DISASM_FILE}")"
    rm -f "${ZMM_DISASM_FILE}"
    ZMM_DISASM_FILE=""
    if [ "${zmm_hits}" -ne 0 ]; then
        echo "FAIL: found ${zmm_hits} AVX-512 zmm instructions in fibcalc module symbols"
        exit 1
    fi
    ZMM_STATUS="PASS (0 zmm across ${mod_syms} module symbols, PROTO-04 witness OK)"
    echo "OK: 0 AVX-512 zmm instructions across ${mod_syms} module symbols (PROTO-04 witness PASS)"
else
    echo "SKIP: zero-zmm check (host arch: ${HOST_ARCH})"
fi

# 2. Vet
step "go vet ./..."
go vet ./...
echo "OK: go vet"

# 3. Tests + coverage (with race detector; requires CGO) — single run, one temp profile
step "go test -race -shuffle=on -count=1 -coverprofile=<temp> ./..."
go test -race -shuffle=on -count=1 -coverprofile="${COVERAGE_FILE}" ./...
echo "OK: go test -race -shuffle=on"

# 3b. GMP build tag (hard when libgmp is available, skipped otherwise).
step "gmp build tag (-tags gmp)"
GMP_STATUS="SKIP (libgmp headers not found)"
if [ -f /usr/include/gmp.h ] || [ -f /usr/include/x86_64-linux-gnu/gmp.h ] || [ -f /usr/include/aarch64-linux-gnu/gmp.h ] || [ -f /opt/homebrew/include/gmp.h ] || [ -f /usr/local/include/gmp.h ]; then
    go build -tags gmp ./...
    go vet -tags gmp ./internal/fibonacci/
    go test -tags gmp -race -shuffle=on -count=1 ./internal/fibonacci/
    GMP_STATUS="PASS"
    echo "OK: gmp build tag"
else
    echo "SKIP: gmp (libgmp headers not found; apt-get install libgmp-dev)"
fi

# 4. Lint (HARD — GATE-01).
step "golangci-lint run ./... (${GOLANGCI_LINT})"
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

# 5. Coverage floor (>= 90% on the module total) — derived from the temp profile
check_coverage_floor

# 6. Vulnerability scan (HARD — audit DEP-01 / SEC-01).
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
echo "race detector:           ENABLED"
echo "zero AVX-512 zmm:        ${ZMM_STATUS}"
echo "gmp build tag:           ${GMP_STATUS}"
echo "build/vet/test/coverage: PASS"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "========================================"

# Every step above is hard (GATE-01): reaching here means all of them passed.
echo "Overall: PASS"
exit 0
