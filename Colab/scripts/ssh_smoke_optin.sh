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
        echo "         Optional: FIBCOLAB_SSH_PORT (22), FIBCOLAB_SSH_KNOWN_HOSTS, FIBCOLAB_REMOTE_WORK_DIR (/var/tmp/fibcolab), FIBCOLAB_SSH_TIMEOUT (5m)." >&2
        exit 2
    fi
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export GOTOOLCHAIN=local
export PATH="${HOME}/.local/bin:${PATH}"

ensure_go_toolchain() {
    if grep -q -- '--print-go' "${SCRIPT_DIR}/check.sh" 2>/dev/null; then
        local delegated_bin
        delegated_bin="$(bash "${SCRIPT_DIR}/check.sh" --print-go 2>/dev/null || true)"
        if [ -n "${delegated_bin}" ] && [ -x "${delegated_bin}" ]; then
            export PATH="$(dirname "${delegated_bin}"):${PATH}"
            return 0
        fi
    fi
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
            *) return 1 ;;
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
        return 0
    fi
    echo "FAIL: local Go toolchain >= 1.26 required." >&2
    exit 1
}

ensure_go_toolchain

run_git() {
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git "$@"
    elif command -v git.exe >/dev/null 2>&1 && git.exe rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git.exe "$@" | tr -d '\r'
    else
        git "$@"
    fi
}

RAW_VERSION="$(run_git -c core.autocrlf=true -c core.filemode=false describe --tags --match 'Colab/v*' --dirty 2>/dev/null || true)"
if [ -n "${RAW_VERSION}" ]; then
    VERSION="${RAW_VERSION#Colab/v}"
    VERSION="${VERSION#Colab/}"
else
    VERSION="1.0.0"
fi
COMMIT="$(run_git -c core.autocrlf=true -c core.filemode=false rev-parse --short HEAD 2>/dev/null || echo "unknown")"
BUILD_ARGS=(-ldflags="-s -w -X github.com/agbruneau/Fib/Colab/internal/cli.Version=${VERSION} -X github.com/agbruneau/Fib/Colab/internal/cli.Commit=${COMMIT}")

tmp_dir="$(mktemp -d)"
cleanup() {
    rm -rf "${tmp_dir:-}"
}
trap cleanup EXIT

SMOKE_BIN="${tmp_dir}/fibcolab"
go build "${BUILD_ARGS[@]}" -trimpath -o "${SMOKE_BIN}" ./cmd/fibcolab

SSH_TIMEOUT="${FIBCOLAB_SSH_TIMEOUT:-5m}"

echo "==> 1. Running 0-USD offline campaign --dry-run pre-check"
DRY_RUN_PATH="${tmp_dir}/ssh_campaign_dry_run.json"
"${SMOKE_BIN}" campaign \
    --provider ssh \
    --profile B \
    --steps 1M \
    --dry-run \
    --hourly-rate-usd "${FIBCOLAB_HOURLY_RATE_USD}" \
    --timeout "${SSH_TIMEOUT}" \
    --json > "${DRY_RUN_PATH}"

python3 -c '
import json, sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    rep = json.load(fh)

if rep.get("ok") is not True or rep.get("dry_run") is not True or rep.get("provider") != "ssh":
    sys.stderr.write(f"FAIL: unexpected campaign --dry-run report: {rep!r}\n")
    sys.exit(3)
' "${DRY_RUN_PATH}"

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
    --timeout "${SSH_TIMEOUT}"
    --report-out "${REPORT_PATH}"
    --json
)
if [ -n "${FIBCOLAB_SSH_KNOWN_HOSTS:-}" ]; then
    SSH_ARGS+=(--ssh-known-hosts "${FIBCOLAB_SSH_KNOWN_HOSTS}")
fi

echo "==> 2. Running generic SSH cross-verify 1M (--max-usd 0.50 --timeout ${SSH_TIMEOUT} --yes-spend-usd)"
"${SMOKE_BIN}" cross-verify 1M "${SSH_ARGS[@]}"

python3 -c '
import json, sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    rep = json.load(fh)

errors = []
ok_val = rep.get("ok")
proof_status = rep.get("proof_status")
remote_purged = rep.get("remote_purged")
if ok_val is not True:
    errors.append(f"ok={ok_val!r} (expected True)")
if proof_status != "REMOTE_DUAL_ENGINE_AGREEMENT":
    errors.append(f"proof_status={proof_status!r} (expected REMOTE_DUAL_ENGINE_AGREEMENT)")
if remote_purged is not True:
    errors.append(f"remote_purged={remote_purged!r} (expected True)")
if not str(rep.get("teardown_notice") or "").strip():
    errors.append("missing teardown_notice in SSH smoke report")

if errors:
    sys.stderr.write("FAIL: SSH smoke report check failed: " + "; ".join(errors) + "\n")
    sys.exit(4)
' "${REPORT_PATH}"

echo "OK: ssh_smoke_optin.sh PASSED (REMOTE_DUAL_ENGINE_AGREEMENT, remote_purged=true)"
echo "REMINDER: Manually stop or terminate your external SSH VM in your cloud provider console to stop hourly USD billing."
