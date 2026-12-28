#!/usr/bin/env bash
# ssh_smoke_optin.sh - Opt-in live generic SSH GPU VM smoke test (capped at --max-usd 0.50).
# Refuses to run unless FIBCOLAB_LIVE_SSH=1 is explicitly set in the environment.

set -euo pipefail

if [ "${FIBCOLAB_LIVE_SSH:-0}" != "1" ]; then
    echo "REFUSED: ssh_smoke_optin.sh connects to a user-rented SSH GPU VM (hourly USD billing)." >&2
    echo "         Set FIBCOLAB_LIVE_SSH=1 to explicitly authorize spending <= 0.50 USD." >&2
    exit 2
fi

for req_var in FIBCOLAB_SSH_HOST FIBCOLAB_SSH_USER FIBCOLAB_SSH_KEY FIBCOLAB_HOURLY_RATE_USD; do
    if [ -z "${!req_var:-}" ]; then
        echo "REFUSED: missing required environment variable ${req_var}." >&2
        echo "         Required: FIBCOLAB_SSH_HOST, FIBCOLAB_SSH_USER, FIBCOLAB_SSH_KEY, FIBCOLAB_HOURLY_RATE_USD." >&2
        echo "         Optional: FIBCOLAB_SSH_PORT (22), FIBCOLAB_SSH_KNOWN_HOSTS, FIBCOLAB_REMOTE_WORK_DIR (/var/tmp/fibcolab)." >&2
        exit 2
    fi
done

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

REPORT_PATH="${tmp_dir}/ssh_smoke_1m.report.json"
SSH_ARGS=(
    --provider ssh
    --ssh-host "${FIBCOLAB_SSH_HOST}"
    --ssh-port "${FIBCOLAB_SSH_PORT:-22}"
    --ssh-user "${FIBCOLAB_SSH_USER}"
    --ssh-key "${FIBCOLAB_SSH_KEY}"
    --remote-work-dir "${FIBCOLAB_REMOTE_WORK_DIR:-/var/tmp/fibcolab}"
    --hourly-rate-usd "${FIBCOLAB_HOURLY_RATE_USD}"
    --max-usd 0.50
    --yes-spend-usd
    --merkle-chunk 16M
    --timeout 10m
    --report-out "${REPORT_PATH}"
    --json
)
if [ -n "${FIBCOLAB_SSH_KNOWN_HOSTS:-}" ]; then
    SSH_ARGS+=(--ssh-known-hosts "${FIBCOLAB_SSH_KNOWN_HOSTS}")
fi

echo "==> 1. Running generic SSH cross-verify 1M (--max-usd 0.50 --yes-spend-usd)"
"${SMOKE_BIN}" cross-verify 1M "${SSH_ARGS[@]}"

if ! grep -q '"proof_status": "REMOTE_DUAL_ENGINE_AGREEMENT"' "${REPORT_PATH}"; then
    echo "FAIL: expected REMOTE_DUAL_ENGINE_AGREEMENT in ${REPORT_PATH}" >&2
    exit 3
fi

if ! grep -q '"remote_purged": true' "${REPORT_PATH}"; then
    echo "FAIL: expected D-08 remote_purged=true in ${REPORT_PATH}" >&2
    exit 4
fi

echo "OK: ssh_smoke_optin.sh PASSED (REMOTE_DUAL_ENGINE_AGREEMENT, remote_purged=true)"
echo "REMINDER: Manually stop or terminate your external SSH VM in your cloud provider console to stop hourly USD billing."
