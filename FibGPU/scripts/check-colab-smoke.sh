#!/usr/bin/env bash
# check-colab-smoke.sh - Opt-in Colab CPU smoke gate (~0.002-0.005 CU, 0 orphan sessions).

set -euo pipefail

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

step() {
    printf '\n==> [check-colab-smoke] %s\n' "$1"
}

TMP_DIR="$(mktemp -d)"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

if [ ! -x "./build/fibgpu" ]; then
    mkdir -p build
    go build -trimpath -o ./build/fibgpu ./cmd/fibgpu
fi
if [ ! -x "./build/fib_flint" ]; then
    bash "${SCRIPT_DIR}/build-flint-wsl.sh"
fi

# Step 1: Preflight 0-CU doctor check and read-only FibCPU binary resolution.
step "1. fibgpu colab doctor --json (0 CU)"
./build/fibgpu colab doctor --json -q >/dev/null

FIBCPU_BIN="../FibCPU/fibcalc"
if [ ! -x "${FIBCPU_BIN}" ]; then
    go build -C ../FibCPU -o "${TMP_DIR}/fibcalc" ./cmd/fibcalc
    FIBCPU_BIN="${TMP_DIR}/fibcalc"
fi

# Step 2: Snapshot sessions and CU usage before provisioning.
step "2. snapshot colab status and usage before smoke run"
sessions_before_json="$(./build/fibgpu colab status --json -q)"
usage_before_json="$(./build/fibgpu colab usage --json -q)"

# Step 3: Execute certified F(10^6) on Colab CPU standard via cpu-flint.
step "3. run F(1000000) on Colab CPU with local FibCPU cross-check"
run_json="$(./build/fibgpu run --target colab --accelerator cpu --engine cpu-flint --fibcpu-bin "${FIBCPU_BIN}" --json 1000000)"
printf '%s\n' "${run_json}"

python3 - "${run_json}" <<'PYEOF'
import json, sys

data = json.loads(sys.argv[1])
checks = [
    ("schema_version", data.get("schema_version") == 2),
    ("verified", data.get("verified") is True),
    ("bitlen", data.get("bitlen") == 694241),
    ("num_limbs", data.get("num_limbs") == 10848),
    ("sci", data.get("sci") == "1.953282e+208987"),
    ("challenge_primes_count", data.get("challenge_primes_count") == 8),
    ("cassini_ok", data.get("cassini_ok") is True),
    ("doubling_ok", data.get("doubling_ok") is True),
    ("fibcpu_cross_check", data.get("fibcpu_cross_check") is True),
    ("max_roe", data.get("max_roe") is None),
]
failed = [name for name, ok in checks if not ok]
if failed:
    raise SystemExit(f"FAIL: Colab smoke certificate mismatch on {failed}: {data}")
PYEOF

# Step 4: Assert zero session leaks / zero [?] orphans and report non-negative cu_delta.
step "4. verify 0 orphan sessions and cu_delta >= 0"
sessions_after_json="$(./build/fibgpu colab status --json -q)"
usage_after_json="$(./build/fibgpu colab usage --json -q)"

if ! python3 - "${sessions_before_json}" "${sessions_after_json}" "${usage_before_json}" "${usage_after_json}" "${run_json}" <<'PYEOF'
import json, sys

before_sess = json.loads(sys.argv[1]).get("sessions", [])
after_sess = json.loads(sys.argv[2]).get("sessions", [])
usage_before = json.loads(sys.argv[3])
usage_after = json.loads(sys.argv[4])
run_data = json.loads(sys.argv[5])

orphans = [s for s in after_sess if s.get("orphan") is True]
if orphans:
    raise SystemExit(f"FAIL: orphan [?] Colab session(s) detected: {orphans}")

before_keys = sorted((s.get("name", ""), s.get("accelerator", ""), bool(s.get("orphan"))) for s in before_sess)
after_keys = sorted((s.get("name", ""), s.get("accelerator", ""), bool(s.get("orphan"))) for s in after_sess)
if before_keys != after_keys:
    raise SystemExit(f"FAIL: session mismatch before={before_keys} after={after_keys}")

cu_before = float(usage_before.get("cu_balance", 0.0))
cu_after = float(usage_after.get("cu_balance", 0.0))
cu_delta = max(0.0, cu_before - cu_after)
run_delta = max(0.0, float(run_data.get("cu_delta", 0.0)))
print(f"OK: 0 orphan sessions (sessions_before == sessions_after == {len(after_keys)})")
print(f"OK: cu_before={cu_before:.4f} cu_after={cu_after:.4f} cu_delta={cu_delta:.4f} (run_cu_delta={run_delta:.4f})")
PYEOF
then
    echo "REMEDIATION: run ./build/fibgpu colab stop-all --yes to clean up any remaining VM" >&2
    exit 1
fi

echo "Overall: PASS"
exit 0
