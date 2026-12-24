#!/usr/bin/env bash
# check.sh - Local pre-commit quality gate for FibCockpit (POSIX/WSL2, 0 CU).

set -euo pipefail

export GOTOOLCHAIN=local

GO_ONLY=0
for arg in "$@"; do
    case "${arg}" in
        --go-only)
            GO_ONLY=1
            ;;
        -h|--help)
            echo "Usage: bash scripts/check.sh [--go-only]"
            exit 0
            ;;
        *)
            echo "FAIL: unknown argument: ${arg}"
            exit 2
            ;;
    esac
done

COVERAGE_FLOOR=90.0
DOMAIN_COVERAGE_FLOOR=95.0
ARTIFACTS_COVERAGE_FLOOR=95.0
SCHEDULER_COVERAGE_FLOOR=95.0
EXPECTED_MODULE="github.com/agbruneau/Fib/Cockpit"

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
BUILD_ARGS=(-ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}")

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
    step "6. coverage floor (> ${COVERAGE_FLOOR}% global strict, >= ${DOMAIN_COVERAGE_FLOOR}% domain/artifacts/scheduler)"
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

    check_pkg_coverage_floor "internal/domain" "${DOMAIN_COVERAGE_FLOOR}" "${tmp_gate_dir}/domain.out"
    check_pkg_coverage_floor "internal/artifacts" "${ARTIFACTS_COVERAGE_FLOOR}" "${tmp_gate_dir}/artifacts.out"
    check_pkg_coverage_floor "internal/scheduler" "${SCHEDULER_COVERAGE_FLOOR}" "${tmp_gate_dir}/scheduler.out"
}

check_native_linux_pnpm() {
    local pnpm_bin node_bin node_major
    pnpm_bin="$(command -v pnpm 2>/dev/null || true)"
    if [ -z "${pnpm_bin}" ]; then
        echo "FAIL: native Linux pnpm not found (on WSL2 without Linux Node/pnpm, pass --go-only and run scripts/check.ps1 on Windows)."
        exit 1
    fi
    case "${pnpm_bin}" in
        /mnt/*)
            echo "FAIL: rejecting Windows /mnt/* pnpm shim (${pnpm_bin}); install native Linux Node >= 22 + pnpm or pass --go-only."
            exit 1
            ;;
    esac
    node_bin="$(command -v node 2>/dev/null || true)"
    if [ -z "${node_bin}" ]; then
        echo "FAIL: native Linux node >= 22 not found (pass --go-only on WSL2 without Linux Node)."
        exit 1
    fi
    case "${node_bin}" in
        /mnt/*)
            echo "FAIL: rejecting Windows /mnt/* node shim (${node_bin}); install native Linux Node >= 22 or pass --go-only."
            exit 1
            ;;
    esac
    node_major="$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
    if [ "${node_major}" -lt 22 ] 2>/dev/null; then
        echo "FAIL: Node >= 22 required (found major ${node_major})."
        exit 1
    fi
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

# 1b. Compile smoke binary in temp dir (0 leftovers in Cockpit/).
step "1b. compile smoke binary cockpit"
SMOKE_BIN="${tmp_gate_dir}/cockpit"
go build "${BUILD_ARGS[@]}" -trimpath -o "${SMOKE_BIN}" ./cmd/cockpit
echo "OK: compiled ${SMOKE_BIN}"

# 2. Static vet (linux + windows) and embedded Python syntax verification
step "2. go vet ./... (linux + windows) and python3 -m py_compile"
go vet ./...
GOOS=windows go vet ./...
PYTHONDONTWRITEBYTECODE=1 python3 -m py_compile internal/adapters/embedded/wsl_supervisor.py
echo "OK: go vet (linux and windows) + py_compile"

# 3. Full test suite with race detector, shuffle, atomic coverage (0 CU)
step "3. go test -race -shuffle=on -count=1 -covermode=atomic -coverprofile coverage.out ./..."
go test -p=1 -race -shuffle=on -count=1 -timeout 30m -covermode=atomic -coverprofile coverage.out ./...
echo "OK: go test -race -shuffle=on"

# 4. Architecture layering, repository invariants, negative guards, and binary smoke
step "4. arch_test, invariants_test, negative guards, and 0-CU binary smoke"
go test -count=1 ./internal -run '^(TestArchitectureLayering|TestArchitectureLayeringRejectsViolations|TestRepoInvariants|TestInvariantCheckersRejectViolations)$'
ver_out="$("${SMOKE_BIN}" --version 2>&-)"
if [ -z "${ver_out}" ]; then
    echo "FAIL: cockpit --version with closed stderr returned empty stdout"
    exit 1
fi
if printf '%s' "${ver_out}" | grep -q $'\r'; then
    echo "FAIL: cockpit --version emitted CR bytes"
    exit 1
fi
set +e
"${SMOKE_BIN}" --addr 0.0.0.0:8787 >/dev/null 2>&1
bad_addr_rc=$?
set -e
if [ "${bad_addr_rc}" -ne 2 ]; then
    echo "FAIL: cockpit --addr 0.0.0.0:8787 expected exit 2, got ${bad_addr_rc}"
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

# 6. Coverage floors (Go strict > 90.0%, >= 95.0% domain/artifacts/scheduler)
check_coverage_floor

# 7. Vulnerability scan
step "7. govulncheck ./... (${GOVULNCHECK})"
if go run "${GOVULNCHECK}" ./...; then
    echo "OK: govulncheck"
else
    echo "FAIL: govulncheck reported reachable vulnerabilities or could not run."
    exit 1
fi

WEB_SUMMARY="SKIPPED (--go-only)"
if [ "${GO_ONLY}" -eq 0 ]; then
    step "8. frontend, embed_web, and E2E gate"
    check_native_linux_pnpm
    if [ ! -f web/package.json ]; then
        echo "FAIL: web/package.json missing (pass --go-only when frontend is not present)."
        exit 1
    fi
    pnpm --dir web typecheck
    pnpm --dir web lint
    pnpm --dir web test:coverage
    pnpm --dir web build

    EMBED_BIN="${tmp_gate_dir}/cockpit-embed"
    go build -tags embed_web "${BUILD_ARGS[@]}" -trimpath -o "${EMBED_BIN}" ./cmd/cockpit
    go test -tags embed_web -count=1 ./internal/webui
    if [ -d web/e2e ] && ls web/e2e/*.spec.ts >/dev/null 2>&1; then
        COCKPIT_E2E_BIN="${EMBED_BIN}" pnpm --dir web test:e2e
    fi
    WEB_SUMMARY="PASS (typecheck, lint, coverage, embed_web)"
fi

echo ""
echo "================ summary ================"
echo "go toolchain:            $(go env GOVERSION)"
echo "race detector:           ENABLED"
echo "build/vet/test/coverage: PASS (> ${COVERAGE_FLOOR}% global, >= ${DOMAIN_COVERAGE_FLOOR}% domain/artifacts/scheduler, 0 CU)"
echo "arch/invariants:         PASS"
echo "python py_compile:       PASS"
echo "lint:                    PASS"
echo "govulncheck:             PASS"
echo "web/embed/e2e:           ${WEB_SUMMARY}"
echo "========================================"
echo "Overall: PASS"
exit 0
