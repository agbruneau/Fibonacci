#!/usr/bin/env bash
# check.sh - Local pre-commit quality gate for FibColab (POSIX/WSL2, 0 CU / 0 USD).
#
# Flags:
#   --print-go       Print the resolved Go >= 1.26 binary path and exit 0.
#   --coverage-only  Run tests with atomic coverage and enforce global + critical package floors only.

set -euo pipefail

export GOTOOLCHAIN=local

COVERAGE_FLOOR=90.0
BUDGET_COVERAGE_FLOOR=95.0
REMOTEPROBE_COVERAGE_FLOOR=95.0
REPORT_COVERAGE_FLOOR=95.0
EXPECTED_MODULE="github.com/agbruneau/Fib/Colab"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

MODE="full"
for arg in "$@"; do
    case "${arg}" in
        --print-go)
            MODE="print-go"
            ;;
        --coverage-only)
            MODE="coverage-only"
            ;;
        *)
            echo "FAIL: unknown option: ${arg}" >&2
            exit 2
            ;;
    esac
done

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
    local cur_ver="" cur_bin="" best_bin="" best_ver=""
    if command -v go >/dev/null 2>&1; then
        cur_bin="$(command -v go)"
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_version_ge_26 "${cur_ver}"; then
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
        "${HOME}/sdk"/go2.*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go*.linux-*/bin/go; do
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
        RESOLVED_GO_BIN="${best_bin}"
        return 0
    fi
    echo "FAIL: local Go toolchain >= 1.26 required offline (found: ${cur_ver:-none})." >&2
    echo "      Install Go >= 1.26 under /usr/local/go or \$HOME/sdk/go1.*/bin." >&2
    exit 1
}

RESOLVED_GO_BIN=""
ensure_go_toolchain

if [ "${MODE}" = "print-go" ]; then
    printf '%s\n' "${RESOLVED_GO_BIN}"
    exit 0
fi

tmp_gate_dir="$(mktemp -d)"
COV_FILE="${tmp_gate_dir}/coverage.out"

cleanup() {
    rm -f "${REPO_ROOT}/coverage.out"
    rm -rf "${tmp_gate_dir:-}"
    find "${REPO_ROOT}" -maxdepth 5 -type d -name '__pycache__' -exec rm -rf {} + 2>/dev/null || true
}
trap cleanup EXIT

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

RAW_VER="$(run_git -c core.autocrlf=true -c core.filemode=false describe --tags --match "Colab/v*" --dirty 2>/dev/null || true)"
if [ -n "${RAW_VER}" ]; then
    VERSION="$(printf '%s' "${RAW_VER}" | sed 's|^Colab/v||; s|^Colab/||')"
else
    VERSION="1.0.0"
fi
COMMIT="$(run_git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")"
BUILD_ARGS=(-ldflags="-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=${VERSION} -X github.com/agbruneau/Fib/Colab/internal/cli.Commit=${COMMIT}")

step() {
    printf '\n==> %s\n' "$1"
}

check_negative_smoke_exit2() {
    local bin="$1"
    local label="$2"
    shift 2
    set +e
    "${bin}" "$@" >/dev/null 2>&1
    local rc=$?
    set -e
    if [ "${rc}" -ne 2 ]; then
        echo "FAIL: negative smoke [${label}] expected exit 2, got ${rc}"
        exit 1
    fi
}

check_pkg_coverage_floor() {
    local pkg_subpath="$1"
    local floor="$2"
    local tmp_file="$3"
    head -n 1 "${COV_FILE}" > "${tmp_file}"
    grep "^${EXPECTED_MODULE}/${pkg_subpath}/" "${COV_FILE}" >> "${tmp_file}" || true
    if [ "$(wc -l < "${tmp_file}")" -lt 2 ]; then
        echo "FAIL: no ${pkg_subpath} coverage blocks found in coverage profile"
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
    step "6. coverage floor (> ${COVERAGE_FLOOR}% global strict, >= ${BUDGET_COVERAGE_FLOOR}% internal/budget, >= ${REMOTEPROBE_COVERAGE_FLOOR}% internal/remoteprobe, >= ${REPORT_COVERAGE_FLOOR}% internal/report)"
    local total
    total="$(LC_ALL=C go tool cover -func "${COV_FILE}" | awk '/^total:/ {gsub(/%/,"",$3); print $3}')"
    if [ -z "${total}" ]; then
        echo "FAIL: could not parse total coverage from coverage profile"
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
    check_pkg_coverage_floor "internal/report" "${REPORT_COVERAGE_FLOOR}" "${tmp_gate_dir}/report.out"
}

if [ "${MODE}" = "coverage-only" ]; then
    step "3. go test -p=1 -race -shuffle=on -count=1 -covermode=atomic -coverprofile <temp> ./..."
    go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile "${COV_FILE}" ./...
    check_coverage_floor
    echo "Overall: PASS (coverage-only)"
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

# 1b. Compile smoke binary in temp dir (0 leftovers in Colab/).
step "1b. compile smoke binary fibcolab (version=${VERSION})"
SMOKE_BIN="${tmp_gate_dir}/fibcolab"
go build "${BUILD_ARGS[@]}" -trimpath -o "${SMOKE_BIN}" ./cmd/fibcolab
echo "OK: compiled ${SMOKE_BIN}"

# 2. Static vet (linux + windows) and embedded Python syntax verification
step "2. go vet ./... (linux + windows) and python3 -m py_compile"
go vet ./...
GOOS=windows go vet ./...
PYTHONDONTWRITEBYTECODE=1 python3 -m py_compile internal/colabcli/embedded/remote_agent.py
echo "OK: go vet (linux and windows) + py_compile"

# 3. Full test suite with race detector, shuffle, atomic coverage (0 CU / 0 USD)
# Includes arch_test, invariants_test, and 0-CU E2E.
step "3. go test -p=1 -race -shuffle=on -count=1 -covermode=atomic -coverprofile <temp> ./..."
go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile "${COV_FILE}" ./...
echo "OK: go test -race -shuffle=on"

# 4. Compiled binary 0-CU / 0-USD smoke, closed-stderr check, and negative exit-2 witnesses
step "4. compiled binary 0-CU / 0-USD smoke and negative exit-2 witnesses"
ver_out="$("${SMOKE_BIN}" version 2>&-)"
if [ -z "${ver_out}" ]; then
    echo "FAIL: fibcolab version with closed stderr returned empty stdout"
    exit 1
fi
if printf '%s' "${ver_out}" | grep -q $'\r'; then
    echo "FAIL: fibcolab version emitted CR bytes"
    exit 1
fi

ver_json="$("${SMOKE_BIN}" version --json)"
if ! printf '%s' "${ver_json}" | grep -q '"schema_version": "fibcolab-v1"'; then
    echo "FAIL: fibcolab version --json missing schema_version=fibcolab-v1"
    exit 1
fi
if ! printf '%s' "${ver_json}" | grep -q '"ok": true'; then
    echo "FAIL: fibcolab version --json missing ok=true"
    exit 1
fi

help_out="$("${SMOKE_BIN}" help)"
if [ -z "${help_out}" ]; then
    echo "FAIL: fibcolab help returned empty stdout"
    exit 1
fi

plan_out="$("${SMOKE_BIN}" plan 10B --gpu-profile L4 --mode cross-verify --sequence pair --json)"
if ! printf '%s' "${plan_out}" | grep -q '"n": "10000000000"'; then
    echo "FAIL: fibcolab plan 10B JSON missing string-encoded n"
    exit 1
fi
if ! printf '%s' "${plan_out}" | grep -q '"schema_version": "fibcolab-v1"'; then
    echo "FAIL: fibcolab plan 10B JSON missing schema_version=fibcolab-v1"
    exit 1
fi
if ! printf '%s' "${plan_out}" | grep -q '"sequence": "pair"'; then
    echo "FAIL: fibcolab plan 10B JSON missing sequence=pair"
    exit 1
fi

camp_out="$("${SMOKE_BIN}" campaign --provider ssh --profile B --steps 1M --dry-run --json)"
if ! printf '%s' "${camp_out}" | grep -q '"dry_run": true' || ! printf '%s' "${camp_out}" | grep -q '"ok": true'; then
    echo "FAIL: fibcolab campaign --dry-run JSON missing ok=true or dry_run=true"
    exit 1
fi

check_negative_smoke_exit2 "${SMOKE_BIN}" "tpu-rejected" run 1M --tpu v6e1
check_negative_smoke_exit2 "${SMOKE_BIN}" "run-no-consent" run 1M --gpu L4
check_negative_smoke_exit2 "${SMOKE_BIN}" "run-dry-run" run 1M --gpu L4 --dry-run
check_negative_smoke_exit2 "${SMOKE_BIN}" "session-ssh" session up --provider ssh

echo "OK: compiled binary smoke + 4 negative exit-2 witnesses (${ver_out})"

# 5. Linter (distinguish exit 1 findings vs tool/config error)
step "5. golangci-lint run ./... (${GOLANGCI_LINT})"
set +e
go run "${GOLANGCI_LINT}" run ./...
lint_status=$?
set -e
if [ "${lint_status}" -eq 0 ]; then
    echo "OK: golangci-lint"
elif [ "${lint_status}" -eq 1 ]; then
    echo "FAIL: golangci-lint reported lint findings (exit 1)."
    exit 1
else
    echo "FAIL: golangci-lint tool/config error (exit ${lint_status})."
    exit "${lint_status}"
fi

# 6. Coverage floors (Go strict > 90.0%, >= 95.0% budget, remoteprobe, report)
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
echo "build/vet/test/coverage: PASS (> ${COVERAGE_FLOOR}% global, >= ${BUDGET_COVERAGE_FLOOR}% budget/remoteprobe/report, 0 CU)"
echo "arch/invariants:         PASS (covered in Step 3 under -race)"
echo "python py_compile:       PASS"
echo "binary smoke:            PASS (+ 4 negative exit-2 witnesses)"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "========================================"
echo "Overall: PASS"
exit 0
