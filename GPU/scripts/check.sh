#!/usr/bin/env bash
# check.sh - Local pre-commit quality gate for FibTitan (POSIX/WSL2, 0 CU).

set -euo pipefail

export GOTOOLCHAIN=local

COVERAGE_FLOOR=90.0
FIBC_COVERAGE_FLOOR=95.0
ORACLE_COVERAGE_FLOOR=95.0
EXPECTED_MODULE="github.com/agbruneau/Fib/GPU"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

fibc_cov_tmp=""
oracle_cov_tmp=""

cleanup() {
    rm -f "${REPO_ROOT}/coverage.out" "${fibc_cov_tmp:-}" "${oracle_cov_tmp:-}"
    find "${REPO_ROOT}" -maxdepth 5 \( -name '*.gcda' -o -name '*.gcno' -o -name '*.gcov' \) -delete 2>/dev/null || true
}
trap cleanup EXIT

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
    local cur_ver="" cur_bin="" best_bin="" best_ver=""
    if command -v go >/dev/null 2>&1; then
        cur_bin="$(command -v go)"
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_minor_ge_26 "${cur_ver}"; then
            best_bin="${cur_bin}"
            best_ver="${cur_ver}"
        fi
    fi
    local gopath_val candidate cand_ver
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
        return 0
    fi
    echo "FAIL: local Go toolchain >= 1.26 required offline (found: ${cur_ver:-none})."
    echo "      Install Go >= 1.26 under /usr/local/go or \$HOME/sdk/go1.*/bin."
    exit 1
}

ensure_go_toolchain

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

VERSION="$(run_git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "0.2.0-m2")"
COMMIT="$(run_git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")"
BUILD_ARGS=(-ldflags="-s -w -X github.com/agbruneau/Fib/GPU/internal/cli.Version=${VERSION} -X github.com/agbruneau/Fib/GPU/internal/cli.Commit=${COMMIT}")

step() {
    printf '\n==> %s\n' "$1"
}

check_pkg_coverage_floor() {
    local pkg_subpath="$1"
    local floor="$2"
    local tmp_file="$3"
    head -n 1 coverage.out > "${tmp_file}"
    grep "^${EXPECTED_MODULE}/${pkg_subpath}/" coverage.out >> "${tmp_file}" || true
    if [ "$(wc -l < "${tmp_file}")" -lt 2 ]; then
        echo "FAIL: no ${pkg_subpath} coverage blocks found in coverage.out"
        exit 1
    fi
    local pkg_total
    pkg_total="$(LC_ALL=C go tool cover -func "${tmp_file}" | awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${pkg_total}" ]; then
        echo "FAIL: could not parse ${pkg_subpath} coverage"
        exit 1
    fi
    printf '%s coverage: %s%%\n' "${pkg_subpath}" "${pkg_total}"
    if LC_ALL=C awk -v t="${pkg_total}" -v f="${floor}" 'BEGIN { exit !(t+0 >= f+0) }'; then
        printf 'OK: %s coverage %s%% >= %s%%\n' "${pkg_subpath}" "${pkg_total}" "${floor}"
    else
        printf 'FAIL: %s coverage %s%% < %s%%\n' "${pkg_subpath}" "${pkg_total}" "${floor}"
        exit 1
    fi
}

check_coverage_floor() {
    step "6. coverage floor (> ${COVERAGE_FLOOR}% global strict, >= ${FIBC_COVERAGE_FLOOR}% internal/fibc, >= ${ORACLE_COVERAGE_FLOOR}% internal/oracle)"
    local total
    total="$(LC_ALL=C go tool cover -func coverage.out | awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${total}" ]; then
        echo "FAIL: could not parse total coverage from coverage.out"
        exit 1
    fi
    printf 'Total coverage: %s%%\n' "${total}"
    if LC_ALL=C awk -v t="${total}" -v f="${COVERAGE_FLOOR}" 'BEGIN { exit !(t+0 > f+0) }'; then
        printf 'OK: coverage %s%% > %s%% (strict)\n' "${total}" "${COVERAGE_FLOOR}"
    else
        printf 'FAIL: coverage %s%% <= %s%% (strict > required)\n' "${total}" "${COVERAGE_FLOOR}"
        exit 1
    fi

    fibc_cov_tmp="$(mktemp)"
    check_pkg_coverage_floor "internal/fibc" "${FIBC_COVERAGE_FLOOR}" "${fibc_cov_tmp}"

    oracle_cov_tmp="$(mktemp)"
    check_pkg_coverage_floor "internal/oracle" "${ORACLE_COVERAGE_FLOOR}" "${oracle_cov_tmp}"
}

if [ "${1:-}" = "--coverage-only" ]; then
    step "building binary and running coverage-only suite"
    mkdir -p build
    go build "${BUILD_ARGS[@]}" -trimpath -o build/fibtitan ./cmd/fibtitan
    export FIBTITAN_BIN="${REPO_ROOT}/build/fibtitan"
    go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./... >/dev/null
    check_coverage_floor
    exit 0
fi

# 1a. Build and verify zero third-party Go dependencies.
step "1a. go build ./..., go list -m all, and zero go.sum"
go build ./...
mods="$(go list -m all)"
line_count="$(printf '%s\n' "${mods}" | wc -l | tr -d ' ')"
if [ "${line_count}" -ne 1 ] || [ "${mods}" != "${EXPECTED_MODULE}" ]; then
    echo "FAIL: unexpected module dependencies in go list -m all:"
    printf '%s\n' "${mods}"
    exit 1
fi
if [ -e go.sum ]; then
    echo "FAIL: go.sum must not exist in zero-dependency module"
    exit 1
fi
echo "OK: go build, single module (${mods}), zero go.sum"

# 1b. Compile real binary and export FIBTITAN_BIN before running tests.
step "1b. compile build/fibtitan and export FIBTITAN_BIN"
mkdir -p build
go build "${BUILD_ARGS[@]}" -trimpath -o build/fibtitan ./cmd/fibtitan
export FIBTITAN_BIN="${REPO_ROOT}/build/fibtitan"
echo "OK: FIBTITAN_BIN=${FIBTITAN_BIN}"

# 2. Static vet (native + cross-OS Windows)
step "2. go vet ./... (linux + windows)"
go vet ./...
GOOS=windows go vet ./...
echo "OK: go vet (linux and windows)"

# 3. Full test suite with race detector, shuffle, atomic coverage
step "3. go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./..."
go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./...
echo "OK: go test -race -shuffle=on"

# 4. Architecture layering, repository invariants, negative guards, 12 golden vectors (FIBC + LUCC), and closed-stderr smoke
step "4. arch_test, invariants_test, negative guards, 12 golden FIBC/LUCC vectors, and closed-stderr smoke"
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'
fib_vec_count=0
lucas_vec_count=0
shopt -s nullglob
for f in contracts/fib_*.fibc; do
    ./build/fibtitan verify -q "${f}"
    fib_vec_count=$((fib_vec_count + 1))
done
for f in contracts/lucas_*.lucc; do
    ./build/fibtitan verify -q "${f}"
    lucas_vec_count=$((lucas_vec_count + 1))
done
shopt -u nullglob
if [ "${fib_vec_count}" -ne 6 ]; then
    echo "FAIL: expected 6 golden vectors in contracts/fib_*.fibc, found ${fib_vec_count}"
    exit 1
fi
if [ "${lucas_vec_count}" -ne 6 ]; then
    echo "FAIL: expected 6 golden vectors in contracts/lucas_*.lucc, found ${lucas_vec_count}"
    exit 1
fi
ver_out="$(./build/fibtitan --version 2>&-)"
if [ -z "${ver_out}" ]; then
    echo "FAIL: ./build/fibtitan --version with closed stderr returned empty stdout"
    exit 1
fi
if printf '%s' "${ver_out}" | grep -q $'\r'; then
    echo "FAIL: ./build/fibtitan --version emitted CR bytes"
    exit 1
fi
echo "OK: arch, invariants, 12 golden vectors (6 FIBC + 6 LUCC), and closed-stderr check (${ver_out})"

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

# 6. Coverage floor (Go strict > 90.0%, >= 95.0% fibc and oracle)
check_coverage_floor

# 6b. Native C++20 tests, TSan and coverage (> 90.0%)
cpp_summary="NOT PRESENT (M0)"
if [ -f engines/cpu/Makefile ]; then
    step "6b. native C++20 tests, TSan and coverage (> 90.0%)"
    make -C engines/cpu test test-tsan coverage
    cpp_summary="PASS (ASan/UBSan + TSan + coverage)"
fi

# 6c. Native CUDA host tests, coverage (> 90.0%), and device/spill checks when nvcc/GPU available
cuda_summary="NOT PRESENT (M0)"
if [ -f engines/cuda/Makefile ]; then
    step "6c. native CUDA host tests and coverage (> 90.0%)"
    make -C engines/cuda test-host coverage-host
    cuda_summary="PASS (host + coverage)"
    nvcc_bin=""
    if [ -x /usr/local/cuda/bin/nvcc ]; then
        nvcc_bin="/usr/local/cuda/bin/nvcc"
    elif command -v nvcc >/dev/null 2>&1; then
        nvcc_bin="$(command -v nvcc)"
    fi
    if [ -n "${nvcc_bin}" ]; then
        step "6d. CUDA PTX register spill check (0 spill)"
        make -C engines/cuda check-ptxas-spill
        cuda_summary="PASS (host + coverage + 0 spill)"
        if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi -L >/dev/null 2>&1; then
            step "6e. CUDA device tests (real GPU)"
            make -C engines/cuda test-device
            cuda_summary="PASS (host + coverage + 0 spill + device)"
        fi
    fi
fi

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
echo "go toolchain:            $(go env GOVERSION)"
echo "race detector:           ENABLED"
echo "build/vet/test/coverage: PASS (> ${COVERAGE_FLOOR}% global, >= ${FIBC_COVERAGE_FLOOR}% fibc/oracle)"
echo "arch/invariants:         PASS"
echo "lint:                    PASS"
echo "cpp20 coverage:          ${cpp_summary}"
echo "cuda validation:         ${cuda_summary}"
echo "govulncheck:             PASS"
echo "========================================"
echo "Overall: PASS"
exit 0
