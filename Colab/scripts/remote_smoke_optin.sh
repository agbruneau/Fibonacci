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

python3 -c '
import json, sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    rep = json.load(fh)

errors = []
ok_val = rep.get("ok")
proof_status = rep.get("proof_status")
remote_purged = rep.get("remote_purged")
session_stopped = rep.get("session_stopped")
if ok_val is not True:
    errors.append(f"ok={ok_val!r} (expected True)")
if proof_status != "REMOTE_DUAL_ENGINE_AGREEMENT":
    errors.append(f"proof_status={proof_status!r} (expected REMOTE_DUAL_ENGINE_AGREEMENT)")
if remote_purged is not True:
    errors.append(f"remote_purged={remote_purged!r} (expected True)")
if session_stopped is not True:
    errors.append(f"session_stopped={session_stopped!r} (expected True)")
if not str(rep.get("session") or "").strip() and not str(rep.get("endpoint") or "").strip():
    errors.append("missing session/endpoint identifier in report")

if errors:
    sys.stderr.write("FAIL: smoke report check failed: " + "; ".join(errors) + "\n")
    sys.exit(3)
' "${REPORT_PATH}"

echo "==> 3. Confirming created Colab session is absent from active sessions (0 CU)"
AUTH_POST_PATH="${tmp_dir}/auth_post.json"
"${SMOKE_BIN}" auth-check --auth adc --json > "${AUTH_POST_PATH}"
python3 -c '
import json, sys

with open(sys.argv[1], "r", encoding="utf-8") as fh:
    rep = json.load(fh)
with open(sys.argv[2], "r", encoding="utf-8") as fh:
    auth = json.load(fh)

target_sess = str(rep.get("session") or "").strip()
target_ep = str(rep.get("endpoint") or "").strip()
for group in ("sessions", "orphan_sessions"):
    for entry in auth.get(group) or []:
        name = str(entry.get("name") or "").strip()
        ep = str(entry.get("endpoint") or "").strip()
        if (target_sess and name == target_sess) or (target_ep and ep == target_ep):
            sys.stderr.write(f"FAIL: created Colab session still present in {group}: name={name!r} endpoint={ep!r}\n")
            sys.exit(4)

other_active = len(auth.get("sessions") or [])
print(f"Verified created session ({target_sess or target_ep}) is absent (other active sessions: {other_active}).")
' "${REPORT_PATH}" "${AUTH_POST_PATH}"

echo "OK: remote_smoke_optin.sh PASSED (REMOTE_DUAL_ENGINE_AGREEMENT, remote_purged=true, session_stopped=true)"
