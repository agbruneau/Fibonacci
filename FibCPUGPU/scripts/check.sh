#!/usr/bin/env bash
# check.sh - Local pre-commit quality gate for FibCPUGPU (POSIX/WSL).

set -euo pipefail

COVERAGE_FLOOR=90.0
FIBC_COVERAGE_FLOOR=95.0
EXPECTED_MODULE="github.com/agbruneau/Fibonacci/FibCPUGPU"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

ensure_go_toolchain() {
    go_minor_ge_26() {
        local v="$1"
        case "$v" in
            go1.*)
                local rest="${v#go1.}"
                local min="${rest%%.*}"
                [ -n "$min" ] && [ "$min" -ge 26 ] 2>/dev/null
                ;;
            *) return 1 ;;
        esac
    }
    if command -v go >/dev/null 2>&1; then
        local cur_ver
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_minor_ge_26 "${cur_ver}"; then
            return 0
        fi
    fi
    local gopath_val best_bin="" best_ver="" candidate cand_ver
    gopath_val="$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "${HOME}/go")"
    shopt -s nullglob
    for candidate in \
        "/usr/local/go/bin/go" \
        "${HOME}/sdk"/go1.*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go1.*.linux-*/bin/go; do
        [ -x "${candidate}" ] || continue
        cand_ver="$(GOTOOLCHAIN=local "${candidate}" env GOVERSION 2>/dev/null || true)"
        if go_minor_ge_26 "${cand_ver}"; then
            if [ -z "${best_ver}" ] || [ "$(printf '%s\n%s\n' "${best_ver}" "${cand_ver}" | sort -V | tail -n1)" = "${cand_ver}" ]; then
                best_ver="${cand_ver}"
                best_bin="${candidate}"
            fi
        fi
    done
    shopt -u nullglob
    if [ -n "${best_bin}" ]; then
        export PATH="$(dirname "${best_bin}"):${PATH}"
    fi
}

ensure_go_toolchain

# Ensure Go >= 1.27.5 so GO-2026-7038 (encoding/json@go1.27.4) is resolved cleanly.
cur_go_ver="$(go env GOVERSION 2>/dev/null || true)"
case "${cur_go_ver}" in
    go1.26|go1.26.*|go1.27|go1.27.[0-4]|go1.27.[0-4].*)
        export GOTOOLCHAIN="go1.27.5"
        ;;
esac

# shellcheck source=tools.env
. "${SCRIPT_DIR}/tools.env"

run_git() {
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git "$@"
    elif command -v git.exe >/dev/null 2>&1 && git.exe rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git.exe "$@" | tr -d '\r'
    else
        git "$@"
    fi
}

VERSION="$(run_git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "dev")"
COMMIT="$(run_git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")"
BUILD_ARGS=(-ldflags="-s -w -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Version=${VERSION} -X github.com/agbruneau/Fibonacci/FibCPUGPU/internal/cli.Commit=${COMMIT}")

step() {
    printf '\n==> %s\n' "$1"
}

check_coverage_floor() {
    step "coverage floor (>= ${COVERAGE_FLOOR}% global, >= ${FIBC_COVERAGE_FLOOR}% internal/fibc)"
    total="$(LC_ALL=C go tool cover -func=coverage.out | awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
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

    local fibc_cov_tmp
    fibc_cov_tmp="$(mktemp)"
    trap 'rm -f "${fibc_cov_tmp:-}"' RETURN
    head -n 1 coverage.out > "${fibc_cov_tmp}"
    grep "^${EXPECTED_MODULE}/internal/fibc/" coverage.out >> "${fibc_cov_tmp}" || true
    if [ "$(wc -l < "${fibc_cov_tmp}")" -lt 2 ]; then
        echo "FAIL: no internal/fibc coverage blocks found in coverage.out"
        exit 1
    fi
    fibc_total="$(LC_ALL=C go tool cover -func="${fibc_cov_tmp}" | awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${fibc_total}" ]; then
        echo "FAIL: could not parse internal/fibc coverage"
        exit 1
    fi
    printf 'internal/fibc coverage: %s%%\n' "${fibc_total}"
    if LC_ALL=C awk -v t="${fibc_total}" -v f="${FIBC_COVERAGE_FLOOR}" 'BEGIN { exit (t+0 < f+0) }'; then
        printf 'OK: internal/fibc coverage %s%% >= %s%%\n' "${fibc_total}" "${FIBC_COVERAGE_FLOOR}"
    else
        printf 'FAIL: internal/fibc coverage %s%% < %s%%\n' "${fibc_total}" "${FIBC_COVERAGE_FLOOR}"
        exit 1
    fi
}

if [ "${1:-}" = "--coverage-only" ]; then
    step "building binary and running coverage-only suite"
    mkdir -p build
    go build "${BUILD_ARGS[@]}" -trimpath -o build/fibcpugpu ./cmd/fibcpugpu
    export FIBCPUGPU_BIN="${REPO_ROOT}/build/fibcpugpu"
    go test -p=1 -shuffle=on -count=1 -timeout 30m -coverprofile=coverage.out ./... >/dev/null
    check_coverage_floor
    exit 0
fi

# 1a. Build and verify zero third-party Go dependencies.
step "1a. go build ./... and zero third-party deps"
go build ./...
mods="$(go list -m all)"
line_count="$(printf '%s\n' "${mods}" | wc -l | tr -d ' ')"
if [ "${line_count}" -ne 1 ] || [ "${mods}" != "${EXPECTED_MODULE}" ]; then
    echo "FAIL: unexpected module dependencies in go list -m all:"
    printf '%s\n' "${mods}"
    exit 1
fi
echo "OK: go build and single module (${mods})"

# 1b. Compile real binary and export FIBCPUGPU_BIN before running tests.
step "1b. compile build/fibcpugpu and export FIBCPUGPU_BIN"
mkdir -p build
go build "${BUILD_ARGS[@]}" -trimpath -o build/fibcpugpu ./cmd/fibcpugpu
export FIBCPUGPU_BIN="${REPO_ROOT}/build/fibcpugpu"
echo "OK: FIBCPUGPU_BIN=${FIBCPUGPU_BIN}"

# 2. Static vet
step "2. go vet ./..."
go vet ./...
echo "OK: go vet"

# 3. Full test suite with race detector, shuffle, no cache, and coverage
step "3. go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./..."
go test -p=1 -race -shuffle=on -count=1 -timeout 30m -coverprofile=coverage.out ./...
echo "OK: go test -race -shuffle=on"

# 4. Architecture layering, repository invariants, golden vectors, and closed-stderr binary smoke
step "4. arch_test, invariants_test, golden FIBC vectors, and closed-stderr binary check"
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestRepoInvariants)$'
vec_count=0
shopt -s nullglob
for f in contracts/fib_*.fibc; do
    ./build/fibcpugpu verify --no-fibcpu -q "${f}"
    vec_count=$((vec_count + 1))
done
shopt -u nullglob
if [ "${vec_count}" -ne 6 ]; then
    echo "FAIL: expected 6 golden vectors in contracts/fib_*.fibc, found ${vec_count}"
    exit 1
fi
ver_out="$(./build/fibcpugpu --version 2>&-)"
if [ -z "${ver_out}" ]; then
    echo "FAIL: ./build/fibcpugpu --version with closed stderr returned empty stdout"
    exit 1
fi
if printf '%s' "${ver_out}" | grep -q $'\r'; then
    echo "FAIL: ./build/fibcpugpu --version emitted CR bytes"
    exit 1
fi
echo "OK: arch, invariants, 6 golden vectors, and closed-stderr check (${ver_out})"

# 5. Linter
step "5. golangci-lint run ./... (${GOLANGCI_LINT})"
if go run "${GOLANGCI_LINT}" run ./...; then
    echo "OK: golangci-lint"
else
    lint_status=$?
    echo "FAIL: golangci-lint exited ${lint_status}."
    if [ "${lint_status}" -ne 1 ]; then
        echo "      Exit != 1 indicates a linter runtime or configuration error rather than findings."
        echo "      Verify GOLANGCI_LINT in scripts/tools.env and .golangci.yml."
    fi
    exit 1
fi

# 6. Coverage floor
step "6. coverage check"
check_coverage_floor

# 7. Vulnerability scan
step "7. govulncheck ./... (${GOVULNCHECK})"
if go run "${GOVULNCHECK}" ./...; then
    echo "OK: govulncheck"
else
    echo "FAIL: govulncheck reported reachable vulnerabilities or could not run."
    exit 1
fi

echo ""
echo "================ summary ================"
echo "race detector:           ENABLED"
echo "build/vet/test/coverage: PASS"
echo "arch/invariants:         PASS"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "========================================"
echo "Overall: PASS"
exit 0
