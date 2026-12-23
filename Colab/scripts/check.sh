#!/usr/bin/env bash
# check.sh - Local pre-commit quality gate for FibColab (POSIX/WSL2, 0 CU).

set -euo pipefail

export GOTOOLCHAIN=local

COVERAGE_FLOOR=90.0
BUDGET_COVERAGE_FLOOR=95.0
REMOTEPROBE_COVERAGE_FLOOR=95.0
EXPECTED_MODULE="github.com/agbruneau/Fib/Colab"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

tmp_gate_dir="$(mktemp -d)"

cleanup() {
    rm -f "${REPO_ROOT}/coverage.out"
    rm -rf "${tmp_gate_dir:-}"
    find "${REPO_ROOT}" -maxdepth 5 -type d -name '__pycache__' -exec rm -rf {} + 2>/dev/null || true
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

VERSION="$(run_git -c core.autocrlf=true -c core.filemode=false describe --tags --always --dirty 2>/dev/null || echo "0.1.0")"
COMMIT="$(run_git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")"
BUILD_ARGS=(-ldflags="-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=${VERSION} -X github.com/agbruneau/Fib/Colab/internal/cli.Commit=${COMMIT}")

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
    step "6. coverage floor (> ${COVERAGE_FLOOR}% global strict, >= ${BUDGET_COVERAGE_FLOOR}% internal/budget, >= ${REMOTEPROBE_COVERAGE_FLOOR}% internal/remoteprobe)"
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

    check_pkg_coverage_floor "internal/budget" "${BUDGET_COVERAGE_FLOOR}" "${tmp_gate_dir}/budget.out"
    check_pkg_coverage_floor "internal/remoteprobe" "${REMOTEPROBE_COVERAGE_FLOOR}" "${tmp_gate_dir}/remoteprobe.out"
}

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

# 1b. Compile smoke binary in temp dir (0 leftovers in Colab/).
step "1b. compile smoke binary fibcolab"
SMOKE_BIN="${tmp_gate_dir}/fibcolab"
go build "${BUILD_ARGS[@]}" -trimpath -o "${SMOKE_BIN}" ./cmd/fibcolab
echo "OK: compiled ${SMOKE_BIN}"

# 2. Static vet (linux + windows) and embedded Python syntax verification
step "2. go vet ./... (linux + windows) and python3 -m py_compile"
go vet ./...
GOOS=windows go vet ./...
PYTHONDONTWRITEBYTECODE=1 python3 -m py_compile internal/colabcli/embedded/remote_agent.py
echo "OK: go vet (linux and windows) + py_compile"

# 3. Full test suite with race detector, shuffle, atomic coverage (0 CU)
step "3. go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./..."
go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./...
echo "OK: go test -race -shuffle=on"

# 4. Architecture layering, repository invariants, negative guards, and closed-stderr smoke
step "4. arch_test, invariants_test, negative guards, and 0-CU binary smoke"
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestArchitectureLayeringRejectsViolations|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'
ver_out="$("${SMOKE_BIN}" version 2>&-)"
if [ -z "${ver_out}" ]; then
    echo "FAIL: fibcolab version with closed stderr returned empty stdout"
    exit 1
fi
if printf '%s' "${ver_out}" | grep -q $'\r'; then
    echo "FAIL: fibcolab version emitted CR bytes"
    exit 1
fi
plan_out="$("${SMOKE_BIN}" plan 10B --gpu-profile L4 --mode cross-verify --json)"
if ! printf '%s' "${plan_out}" | grep -q '"n": "10000000000"'; then
    echo "FAIL: fibcolab plan 10B JSON missing string-encoded n"
    exit 1
fi
echo "OK: arch, invariants, and 0-CU binary smoke (${ver_out})"

# 5. Linter
step "5. golangci-lint run ./... (${GOLANGCI_LINT})"
if go run "${GOLANGCI_LINT}" run ./...; then
    echo "OK: golangci-lint"
else
    lint_status=$?
    echo "FAIL: golangci-lint exited ${lint_status}."
    exit 1
fi

# 6. Coverage floors (Go strict > 90.0%, >= 95.0% budget and remoteprobe)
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
echo "go toolchain:            $(go env GOVERSION)"
echo "race detector:           ENABLED"
echo "build/vet/test/coverage: PASS (> ${COVERAGE_FLOOR}% global, >= ${BUDGET_COVERAGE_FLOOR}% budget/remoteprobe, 0 CU)"
echo "arch/invariants:         PASS"
echo "python py_compile:       PASS"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "========================================"
echo "Overall: PASS"
exit 0
