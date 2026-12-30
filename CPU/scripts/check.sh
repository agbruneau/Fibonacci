#!/usr/bin/env bash
# check.sh - Local pre-commit gate for FibCPU (CGO / Linux / macOS hosts).
#
# Steps:
#   1. go build ./...
#   1b. Zero AVX-512 zmm instruction check on fibcalc module symbols (amd64)
#       via `go tool objdump -gnu` + double negative witness (PROTO-04 + stdlib)
#   2. go vet ./...
#   3. go test -race -shuffle=on -count=1 -coverprofile=<temp> ./...
#   4. golangci-lint run ./...
#   5. go run "${GOSEC}" -tags purego ./...
#   6. coverage floor (>= 90.0% on the module total)
#   7. govulncheck ./...

set -euo pipefail

COVERAGE_FLOOR=90.0
MIN_MODULE_SYMBOLS=20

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
                local min="${rest%%[^0-9]*}"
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

# Pinned tool versions (single source of truth, shared with check.ps1 and the Makefile).
# shellcheck source=tools.env
. "${SCRIPT_DIR}/tools.env"

for required in GOLANGCI_LINT GOVULNCHECK GOSEC; do
    if [ -z "${!required:-}" ]; then
        echo "FAIL: ${required} missing from scripts/tools.env" >&2
        exit 1
    fi
done

COVERAGE_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcpu-coverage.XXXXXX.out")"
ZMM_BIN_FILE=""
ZMM_DISASM_FILE=""
ZMM_WITNESS_FILE=""
cleanup() {
    rm -f "${COVERAGE_FILE}" "${ZMM_BIN_FILE}" "${ZMM_DISASM_FILE}" "${ZMM_WITNESS_FILE}"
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

# 1b. Zero AVX-512 zmm check on fibcalc module symbols (amd64) + double negative witness
step "zero AVX-512 zmm check on fibcalc (module symbols)"
ZMM_STATUS="SKIP (non-amd64 host)"
TARGET_ARCH="$(go env GOARCH)"
if [ "${TARGET_ARCH}" = "amd64" ]; then
    strip_objdump_prefix() {
        LC_ALL=C sed -E '/^TEXT[[:space:]]+/d; s/^[[:space:]]*[^[:space:]:]+:[0-9]+[[:space:]]+0x[0-9a-fA-F]+[[:space:]]+[0-9a-fA-F]+[[:space:]]+//'
    }
    count_zmm_hits() {
        strip_objdump_prefix | LC_ALL=C grep -cE '(^|[^[:alnum:]_])(zmm|Z)([0-9]|[12][0-9]|3[01])([^[:alnum:]_]|$)' || true
    }

    # PROTO-04 synthetic negative witness (GNU + Plan 9).
    witness_hits="$(printf 'TEXT github.com/agbruneau/Fib/CPU/internal/arith.proto04Witness(SB) /synthetic.go\n  synthetic.go:1\t0x1000\t62f1fd4858c1\tVADDPD Z1, Z0, Z0 // vaddpd %%zmm1,%%zmm0,%%zmm0\n  synthetic.go:2\t0x1006\t62f1fe486f08\tVMOVDQU64 0(AX), Z1 // vmovdqu64 (%%rax),%%zmm1\n  synthetic.go:3\t0x100c\t4801c3\tADDQ AX, BX // add %%rax,%%rbx\n' | count_zmm_hits)"
    if [ "${witness_hits}" -ne 2 ]; then
        echo "FAIL: zero-zmm filter failed PROTO-04 negative witness (got ${witness_hits}, want 2)"
        exit 1
    fi

    ZMM_BIN_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcalc-zmm.XXXXXX")"
    ZMM_WITNESS_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcalc-zmm-witness.XXXXXX")"
    ZMM_DISASM_FILE="$(mktemp "${TMPDIR:-/tmp}/fibcalc-zmm-disasm.XXXXXX")"
    go build -o "${ZMM_BIN_FILE}" ./cmd/fibcalc

    # Real binary stdlib negative witness.
    go tool objdump -gnu -s 'AVX512|avx512|ieeeCLMUL' "${ZMM_BIN_FILE}" > "${ZMM_WITNESS_FILE}"
    stdlib_syms="$(LC_ALL=C grep -cE '^TEXT[[:space:]]+' "${ZMM_WITNESS_FILE}" || true)"
    stdlib_hits="$(count_zmm_hits < "${ZMM_WITNESS_FILE}")"
    rm -f "${ZMM_WITNESS_FILE}"
    ZMM_WITNESS_FILE=""
    if [ "${stdlib_syms}" -lt 1 ] || [ "${stdlib_hits}" -lt 1 ]; then
        echo "FAIL: stdlib AVX512 negative witness failed (syms=${stdlib_syms}, hits=${stdlib_hits})"
        exit 1
    fi

    # Module disassembly scan.
    go tool objdump -gnu -s '^(github\.com/agbruneau/Fib/CPU/|main\.)' "${ZMM_BIN_FILE}" > "${ZMM_DISASM_FILE}"
    rm -f "${ZMM_BIN_FILE}"
    ZMM_BIN_FILE=""
    mod_syms="$(LC_ALL=C grep -cE '^TEXT[[:space:]]+' "${ZMM_DISASM_FILE}" || true)"
    if [ "${mod_syms}" -lt "${MIN_MODULE_SYMBOLS}" ]; then
        echo "FAIL: expected >= ${MIN_MODULE_SYMBOLS} module symbols in fibcalc disassembly, got ${mod_syms}"
        exit 1
    fi
    zmm_hits="$(count_zmm_hits < "${ZMM_DISASM_FILE}")"
    rm -f "${ZMM_DISASM_FILE}"
    ZMM_DISASM_FILE=""
    if [ "${zmm_hits}" -ne 0 ]; then
        echo "FAIL: found ${zmm_hits} AVX-512 zmm instructions in fibcalc module symbols"
        exit 1
    fi
    ZMM_STATUS="PASS (0 zmm across ${mod_syms} module symbols, double witness OK)"
    echo "OK: 0 AVX-512 zmm instructions across ${mod_syms} module symbols (double witness PASS)"
else
    echo "SKIP: zero-zmm check (GOARCH: ${TARGET_ARCH})"
fi

# 2. Vet
step "go vet ./..."
go vet ./...
echo "OK: go vet"

# 3. Tests + coverage (with race detector)
step "go test -race -shuffle=on -count=1 -coverprofile=<temp> ./..."
go test -race -shuffle=on -count=1 -coverprofile="${COVERAGE_FILE}" ./...
echo "OK: go test -race -shuffle=on"

# 4. Lint
step "golangci-lint run ./... (${GOLANGCI_LINT})"
if go run "${GOLANGCI_LINT}" run ./...; then
    echo "OK: golangci-lint"
else
    lint_status=$?
    echo "FAIL: golangci-lint exited ${lint_status}."
    if [ "${lint_status}" -ne 1 ]; then
        echo "      Exit != 1 means the linter could not run (config mismatch, or"
        echo "      the pinned version cannot build). Check GOLANGCI_LINT in scripts/tools.env."
    fi
    exit 1
fi

# 5. Security scan (gosec standalone with -tags purego)
step "gosec -tags purego ./... (${GOSEC})"
go run "${GOSEC}" -tags purego ./...
echo "OK: gosec -tags purego"

# 6. Coverage floor (>= 90.0%)
check_coverage_floor

# 7. Vulnerability scan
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
echo "build/vet/test/coverage: PASS"
echo "lint:                    PASS"
echo "gosec (-tags purego):    PASS"
echo "govulncheck:             PASS"
echo "========================================"
echo "Overall: PASS"
exit 0
