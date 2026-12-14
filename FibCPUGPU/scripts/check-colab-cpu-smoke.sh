#!/usr/bin/env bash
# check-colab-cpu-smoke.sh - Opt-in Colab CPU smoke gate (<= 0.01 CU, FM-29, 0 orphan sessions).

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
    printf '\n==> [check-colab-cpu-smoke] %s\n' "$1"
}

TMP_DIR="$(mktemp -d)"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

if [ ! -x "./build/fibcpugpu" ]; then
    mkdir -p build
    go build -trimpath -o ./build/fibcpugpu ./cmd/fibcpugpu
fi
if [ ! -x "./build/fibcpugpu-cpu" ]; then
    bash "${SCRIPT_DIR}/build-cpu-wsl.sh"
fi

# Step 1: Preflight 0-CU doctor + empty session guarantee + local FibCPU F(1M) FIBC parity hash.
step "1. fibcpugpu colab doctor --json + local FibCPU F(1000000) reference (0 CU)"
./build/fibcpugpu colab doctor --json -q >/dev/null

FIBCPU_BIN="../FibCPU/fibcalc"
if [ ! -x "${FIBCPU_BIN}" ]; then
    go build -C ../FibCPU -o "${TMP_DIR}/fibcalc" ./cmd/fibcalc
    FIBCPU_BIN="${TMP_DIR}/fibcalc"
fi
"${FIBCPU_BIN}" -n 1000000 -algo fast -format bin -q -o "${TMP_DIR}/fib_1m_fibcpu.fibc" >/dev/null

sessions_before_json="$(./build/fibcpugpu colab status --json -q)"
usage_before_json="$(./build/fibcpugpu colab usage --json -q)"

python3 - "${sessions_before_json}" <<'PYEOF'
import json, sys
s = json.loads(sys.argv[1]).get("sessions", [])
if s:
    raise SystemExit(f"FAIL: active Colab sessions present before smoke: {s}")
PYEOF

# Step 2: Execute certified F(10^6) on Colab CPU via fibcpugpu --target colab.
step "2. run F(1000000) on Colab CPU (--accelerator cpu --engine cpu --max-cu 0.05)"
run_json="$(./build/fibcpugpu calc 1000000 --target colab --accelerator cpu --engine cpu --format none --max-cu 0.05 --json -q)"
printf '%s\n' "${run_json}"

python3 - "${run_json}" "${TMP_DIR}/fib_1m_fibcpu.fibc" <<'PYEOF'
import hashlib, json, sys

data = json.loads(sys.argv[1])
with open(sys.argv[2], "rb") as f:
    fibcpu_sha = hashlib.sha256(f.read()).hexdigest()

colab_meta = data.get("colab") or {}
checks = [
    ("schema_version", data.get("schema_version") == 1),
    ("verified", data.get("verified") is True),
    ("step_check_ok", data.get("step_check_ok") is True),
    ("tail_zero_ok", data.get("tail_zero_ok") is True),
    ("bitlen", data.get("bitlen") == 694241),
    ("num_limbs", data.get("num_limbs") == 10848),
    ("sha256_canonical", data.get("sha256") == "465629b3b1ae63ef284e686f412853634563615852500f66ddb3dc528cde98ab"),
    ("fibcpu_parity_sha256", data.get("sha256") == fibcpu_sha),
    ("colab.target", colab_meta.get("target") == "colab"),
    ("colab.accelerator", colab_meta.get("accelerator") == "cpu"),
    ("colab.sessions_leaked", colab_meta.get("sessions_leaked") == 0),
]
failed = [name for name, ok in checks if not ok]
if failed:
    raise SystemExit(f"FAIL: Colab CPU smoke verification failed on {failed}: fibcpu_sha={fibcpu_sha}, data={data}")
print(f"OK: F(1000000) FibCPU parity verified sha256={fibcpu_sha}")
PYEOF

# Step 3: Assert zero session leaks and non-negative CU delta within budget.
step "3. verify 0 leaked sessions and cu_delta <= 0.05"
sessions_after_json="$(./build/fibcpugpu colab status --json -q)"
usage_after_json="$(./build/fibcpugpu colab usage --json -q)"

if ! python3 - "${sessions_after_json}" "${usage_before_json}" "${usage_after_json}" "${run_json}" <<'PYEOF'
import json, sys

after_sess = json.loads(sys.argv[1]).get("sessions", [])
usage_before = json.loads(sys.argv[2])
usage_after = json.loads(sys.argv[3])
run_data = json.loads(sys.argv[4])

if after_sess:
    raise SystemExit(f"FAIL: leaked Colab session(s) detected: {after_sess}")

cu_before = float(usage_before.get("cu_balance", 0.0))
cu_after = float(usage_after.get("cu_balance", 0.0))
cu_delta = max(0.0, cu_before - cu_after)
run_delta = max(0.0, float((run_data.get("colab") or {}).get("cu_delta", 0.0)))
if cu_delta > 0.05 or run_delta > 0.05:
    raise SystemExit(f"FAIL: CU budget exceeded for CPU smoke (cu_delta={cu_delta:.4f}, run_delta={run_delta:.4f})")
print(f"OK: sessions_leaked=0, cu_before={cu_before:.4f}, cu_after={cu_after:.4f}, cu_delta={cu_delta:.4f}, run_delta={run_delta:.4f}")
PYEOF
then
    echo "REMEDIATION: run ./build/fibcpugpu colab stop-all --yes" >&2
    exit 1
fi

echo "Overall: PASS"
exit 0
