#!/usr/bin/env bash
# check-colab-gpu-smoke.sh - Opt-in Colab GPU smoke gate (<= 0.15 CU, t4/l4 only, FM-31, 0 orphan sessions).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

ACCEL="${1:-t4}"
case "${ACCEL}" in
    t4|l4) ;;
    *)
        echo "FAIL: GPU smoke gate only accepts t4 or l4 accelerator (got ${ACCEL}; a100/g4/h100 forbidden in smoke gate)" >&2
        exit 2
        ;;
esac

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
    printf '\n==> [check-colab-gpu-smoke] %s\n' "$1"
}

if [ ! -x "./build/fibcpugpu" ]; then
    mkdir -p build
    go build -trimpath -o ./build/fibcpugpu ./cmd/fibcpugpu
fi
if [ ! -x "./build/fibcpugpu-cuda" ]; then
    bash "${SCRIPT_DIR}/build-cuda-wsl.sh"
fi

# Step 1: Preflight 0-CU doctor and verify 0 active Colab sessions.
step "1. fibcpugpu colab doctor --json + clean session state (0 CU)"
./build/fibcpugpu colab doctor --json -q >/dev/null
sessions_before_json="$(./build/fibcpugpu colab status --json -q)"
usage_before_json="$(./build/fibcpugpu colab usage --json -q)"

python3 - "${sessions_before_json}" <<'PYEOF'
import json, sys
s = json.loads(sys.argv[1]).get("sessions", [])
if s:
    raise SystemExit(f"FAIL: active Colab sessions present before GPU smoke: {s}")
PYEOF

# Step 2: Execute F(1B) on Colab GPU using two-level deploy (fatbinary or automatic remote-build fallback).
step "2. run F(1000000000) on Colab GPU (--accelerator ${ACCEL} --engine cuda --max-cu 0.08)"
run_1b_json="$(./build/fibcpugpu calc 1000000000 --target colab --engine cuda --accelerator "${ACCEL}" --format none --max-cu 0.08 --json -q)"
printf '%s\n' "${run_1b_json}"

python3 - "${run_1b_json}" "${ACCEL}" <<'PYEOF'
import json, sys

data = json.loads(sys.argv[1])
accel = sys.argv[2]
colab_meta = data.get("colab") or {}
checks = [
    ("schema_version", data.get("schema_version") == 1),
    ("verified", data.get("verified") is True),
    ("step_check_ok", data.get("step_check_ok") is True),
    ("tail_zero_ok", data.get("tail_zero_ok") is True),
    ("bitlen", data.get("bitlen") == 694241913),
    ("num_limbs", data.get("num_limbs") == 10847530),
    ("sha256", data.get("sha256") == "c084099bdc04b4394a368707c8cc549d5a891822891b00066ecd3a0be9290092"),
    ("colab.target", colab_meta.get("target") == "colab"),
    ("colab.accelerator", colab_meta.get("accelerator") == accel),
    ("colab.vram_tier_remote", bool(colab_meta.get("vram_tier_remote"))),
    ("colab.sessions_leaked", colab_meta.get("sessions_leaked") == 0),
]
failed = [name for name, ok in checks if not ok]
if failed:
    raise SystemExit(f"FAIL: F(1B) GPU smoke failed on {failed}: {data}")
PYEOF

sessions_mid_json="$(./build/fibcpugpu colab status --json -q)"
python3 - "${sessions_mid_json}" <<'PYEOF'
import json, sys
s = json.loads(sys.argv[1]).get("sessions", [])
if s:
    raise SystemExit(f"FAIL: Colab session leaked after F(1B) GPU smoke: {s}")
PYEOF

# Step 3: Execute F(10B) forcing --remote-build (tar + nvcc -arch=native on Colab GPU).
step "3. run F(10000000000) with --remote-build on Colab GPU (--accelerator ${ACCEL} --max-cu 0.14)"
run_10b_json="$(./build/fibcpugpu calc 10000000000 --target colab --engine cuda --accelerator "${ACCEL}" --remote-build --format none --max-cu 0.14 --json -q)"
printf '%s\n' "${run_10b_json}"

python3 - "${run_10b_json}" "${ACCEL}" <<'PYEOF'
import json, sys

data = json.loads(sys.argv[1])
accel = sys.argv[2]
colab_meta = data.get("colab") or {}
checks = [
    ("schema_version", data.get("schema_version") == 1),
    ("verified", data.get("verified") is True),
    ("step_check_ok", data.get("step_check_ok") is True),
    ("tail_zero_ok", data.get("tail_zero_ok") is True),
    ("bitlen", data.get("bitlen") == 6942419136),
    ("num_limbs", data.get("num_limbs") == 108475299),
    ("sha256", data.get("sha256") == "725499faec5be51a9b92be7583ddbc1103573e68a5b6ce07b095bbf93d3d4217"),
    ("colab.target", colab_meta.get("target") == "colab"),
    ("colab.accelerator", colab_meta.get("accelerator") == accel),
    ("colab.remote_build", colab_meta.get("remote_build") is True),
    ("colab.vram_tier_remote", bool(colab_meta.get("vram_tier_remote"))),
    ("colab.sessions_leaked", colab_meta.get("sessions_leaked") == 0),
]
failed = [name for name, ok in checks if not ok]
if failed:
    raise SystemExit(f"FAIL: F(10B) --remote-build GPU smoke failed on {failed}: {data}")
PYEOF

# Step 4: Verify zero session leaks and total GPU smoke CU <= 0.15.
step "4. verify 0 leaked sessions and cumulative GPU smoke delta <= 0.15 CU"
sessions_after_json="$(./build/fibcpugpu colab status --json -q)"
usage_after_json="$(./build/fibcpugpu colab usage --json -q)"

if ! python3 - "${sessions_after_json}" "${usage_before_json}" "${usage_after_json}" "${run_1b_json}" "${run_10b_json}" <<'PYEOF'
import json, sys

after_sess = json.loads(sys.argv[1]).get("sessions", [])
usage_before = json.loads(sys.argv[2])
usage_after = json.loads(sys.argv[3])
r1 = (json.loads(sys.argv[4]).get("colab") or {}).get("cu_delta", 0.0)
r2 = (json.loads(sys.argv[5]).get("colab") or {}).get("cu_delta", 0.0)

if after_sess:
    raise SystemExit(f"FAIL: leaked Colab session(s) detected: {after_sess}")

cu_before = float(usage_before.get("cu_balance", 0.0))
cu_after = float(usage_after.get("cu_balance", 0.0))
cu_delta = max(0.0, cu_before - cu_after)
if cu_delta > 0.15:
    raise SystemExit(f"FAIL: GPU smoke exceeded 0.15 CU cap (cu_delta={cu_delta:.4f})")
print(f"OK: sessions_leaked=0, cu_before={cu_before:.4f}, cu_after={cu_after:.4f}, cu_delta={cu_delta:.4f}, sum_reported={float(r1)+float(r2):.4f}")
PYEOF
then
    echo "REMEDIATION: run ./build/fibcpugpu colab stop-all --yes" >&2
    exit 1
fi

echo "Overall: PASS"
exit 0
