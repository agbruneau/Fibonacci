#!/usr/bin/env bash
# remote_smoke_optin.sh - Opt-in live Google Colab L4 smoke test (consumes <= 0.35 CU).
# Refuses to run unless FIBCOLAB_LIVE_CU=1 is explicitly set in the environment.

set -euo pipefail

if [ "${FIBCOLAB_LIVE_CU:-0}" != "1" ]; then
    echo "REFUSED: remote_smoke_optin.sh allocates a paid Google Colab L4 VM." >&2
    echo "         Set FIBCOLAB_LIVE_CU=1 to explicitly authorize spending <= 0.35 CU." >&2
    exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export GOTOOLCHAIN=local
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
    echo "FAIL: local Go toolchain >= 1.26 required." >&2
    exit 1
}

ensure_go_toolchain

tmp_dir="$(mktemp -d)"
cleanup() {
    rm -rf "${tmp_dir:-}"
}
trap cleanup EXIT

SMOKE_BIN="${tmp_dir}/fibcolab"
go build -trimpath -o "${SMOKE_BIN}" ./cmd/fibcolab

echo "==> 1. Verifying ADC auth (0 CU)"
"${SMOKE_BIN}" auth-check --auth adc --json

echo "==> 2. Running L4 (with cheaper fallback-tier) cross-verify 1M (--merkle-chunk 16M --remote-fibc-verify --timeout 4m --max-cu 0.35)"
REPORT_PATH="${tmp_dir}/smoke_1m.report.json"
"${SMOKE_BIN}" cross-verify 1M \
    --gpu L4 \
    --fallback-tier \
    --merkle-chunk 16M \
    --remote-fibc-verify \
    --yes-spend-cu \
    --timeout 4m \
    --max-cu 0.35 \
    --report-out "${REPORT_PATH}" \
    --json

if ! grep -q '"proof_status": "REMOTE_DUAL_ENGINE_AGREEMENT"' "${REPORT_PATH}"; then
    echo "FAIL: expected REMOTE_DUAL_ENGINE_AGREEMENT in ${REPORT_PATH}" >&2
    exit 3
fi

echo "==> 3. Confirming 0 residual Colab sessions (0 CU)"
COLAB_BIN="${FIBCOLAB_COLAB_BIN:-${HOME}/.local/bin/colab}"
sessions_out="$("${COLAB_BIN}" --auth=adc sessions)"
printf '%s\n' "${sessions_out}"
if ! printf '%s\n' "${sessions_out}" | grep -qi "No active sessions"; then
    echo "FAIL: residual active Colab session detected after smoke run!" >&2
    exit 4
fi

echo "OK: remote_smoke_optin.sh PASSED (REMOTE_DUAL_ENGINE_AGREEMENT, 0 residual sessions)"
