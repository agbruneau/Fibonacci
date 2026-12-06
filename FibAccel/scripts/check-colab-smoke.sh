#!/usr/bin/env bash
# check-colab-smoke.sh - Opt-in Colab CPU smoke gate (~0.002-0.005 CU, 0 orphan sessions).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

step() {
    printf '\n==> [check-colab-smoke] %s\n' "$1"
}

TMP_DIR="$(mktemp -d)"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

if [ ! -x "./build/fibaccel" ]; then
    mkdir -p build
    go build -trimpath -o ./build/fibaccel ./cmd/fibaccel
fi
if [ ! -x "./build/fib_flint" ]; then
    bash "${SCRIPT_DIR}/build-flint-wsl.sh"
fi

# Step 1: Preflight 0-CU doctor check and read-only FibGo binary resolution.
step "1. fibaccel colab doctor --json (0 CU)"
./build/fibaccel colab doctor --json -q >/dev/null

FIBGO_BIN="../FibGo/fibcalc"
if [ ! -x "${FIBGO_BIN}" ]; then
    go build -C ../FibGo -o "${TMP_DIR}/fibcalc" ./cmd/fibcalc
    FIBGO_BIN="${TMP_DIR}/fibcalc"
fi

# Step 2: Snapshot sessions and CU usage before provisioning.
step "2. snapshot colab status and usage before smoke run"
sessions_before_json="$(./build/fibaccel colab status --json -q)"
usage_before_json="$(./build/fibaccel colab usage --json -q)"

# Step 3: Execute certified F(10^6) on Colab CPU standard via cpu-flint.
step "3. run F(1000000) on Colab CPU with local FibGo cross-check"
run_json="$(./build/fibaccel run --target colab --accelerator cpu --engine cpu-flint --fibgo-bin "${FIBGO_BIN}" --json 1000000)"
printf '%s\n' "${run_json}"

python3 - "${run_json}" <<'PYEOF'
import json, sys

data = json.loads(sys.argv[1])
checks = [
    ("schema_version", data.get("schema_version") == 1),
    ("verified", data.get("verified") is True),
    ("bitlen", data.get("bitlen") == 694241),
    ("num_limbs", data.get("num_limbs") == 10848),
    ("top18_digits", data.get("top18_digits") == "195328212870775773"),
    ("challenge_primes_count", data.get("challenge_primes_count") == 8),
    ("cassini_ok", data.get("cassini_ok") is True),
    ("doubling_ok", data.get("doubling_ok") is True),
    ("fibgo_cross_check", data.get("fibgo_cross_check") is True),
    ("max_roe", data.get("max_roe") is None),
]
failed = [name for name, ok in checks if not ok]
if failed:
    raise SystemExit(f"FAIL: Colab smoke certificate mismatch on {failed}: {data}")
PYEOF

# Step 4: Assert zero session leaks / zero [?] orphans and report non-negative cu_delta.
step "4. verify 0 orphan sessions and cu_delta >= 0"
sessions_after_json="$(./build/fibaccel colab status --json -q)"
usage_after_json="$(./build/fibaccel colab usage --json -q)"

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
    echo "REMEDIATION: run ./build/fibaccel colab stop-all --yes to clean up any remaining VM" >&2
    exit 1
fi

echo "Overall: PASS"
exit 0
