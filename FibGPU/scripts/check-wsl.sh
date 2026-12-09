#!/usr/bin/env bash
# check-wsl.sh - Full WSL Ubuntu 24.04 quality gate for FibGPU (0 CU).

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
    printf '\n==> [check-wsl] %s\n' "$1"
}

TMP_DIR="$(mktemp -d)"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

# Step 1: Go quality gate (-race, arch_test, invariants_test, lint, >=90% coverage, govulncheck).
step "1. scripts/check.sh (Go race, arch, invariants, lint, coverage, govulncheck)"
bash "${SCRIPT_DIR}/check.sh"

# Step 2: Static AVX2 FLINT 3.6.0 build, C unit tests, and full FibCPU/golden parity.
step "2. build-flint-wsl.sh and cpu-flint unit tests"
bash "${SCRIPT_DIR}/build-flint-wsl.sh"
FLINT_PREFIX="${FIBGPU_FLINT_PREFIX:-${HOME}/.cache/fibgpu-deps/prefix}"
FLINT_PREFIX="${FLINT_PREFIX}" make -C "${REPO_ROOT}/engines/cpu-flint" test test-mpn64

step "2b. FibCPU read-only parity and golden dataset verification"
FIBCPU_BIN="../FibCPU/fibcalc"
if [ ! -x "${FIBCPU_BIN}" ]; then
    go build -C ../FibCPU -o "${TMP_DIR}/fibcalc" ./cmd/fibcalc
    FIBCPU_BIN="${TMP_DIR}/fibcalc"
fi

for n in 0 1 2 93 94 1000 1000000 10000000; do
    out_fibc="${TMP_DIR}/fib_${n}.fibc"
    ./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "${FIBCPU_BIN}" --export-bin "${out_fibc}" -q "${n}" >/dev/null
    ./build/fibgpu verify --parity --fibcpu-bin "${FIBCPU_BIN}" -q "${out_fibc}" >/dev/null
done
echo "OK: SHA-256 parity verified on {0, 1, 2, 93, 94, 1000, 10^6, 10^7}"

./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "${FIBCPU_BIN}" \
    --export-bin "${TMP_DIR}/fib_1000.fibc.zst" --zstd -q 1000 >/dev/null
./build/fibgpu verify --parity --fibcpu-bin "${FIBCPU_BIN}" -q "${TMP_DIR}/fib_1000.fibc.zst" >/dev/null
"${FIBCPU_BIN}" -n 1000 -algo fast -format bin -q > "${TMP_DIR}/fib_1000.fibcpu.fibc"
./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "${FIBCPU_BIN}" \
    --export-bin "${TMP_DIR}/fib_1000.fibgpu.fibc" -q 1000 >/dev/null
cmp "${TMP_DIR}/fib_1000.fibcpu.fibc" "${TMP_DIR}/fib_1000.fibgpu.fibc"
echo "OK: --export-bin --zstd + verify --parity + FIBC v1 byte parity verified on n=1000"

./build/fibgpu list --engine cpu-flint --format bin --export-bin "${TMP_DIR}/list_0_1000.fibc" --json -q 0..1000 >/dev/null
./build/fibgpu list --engine cpu-flint --sci --precision 7 -q 0,1,10,94,1000 >/dev/null
echo "OK: fibgpu list range (bin) and arbitrary values (sci) verified"

GOLDEN_JSON="../FibCPU/internal/fibonacci/testdata/fibonacci_golden.json"
python3 - "${GOLDEN_JSON}" "${TMP_DIR}/golden.triples" <<'PYEOF'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as fh:
    cases = json.load(fh)
if len(cases) != 26:
    raise SystemExit(f"expected 26 golden cases, got {len(cases)}")
with open(sys.argv[2], "w", encoding="utf-8") as out:
    for item in cases:
        out.write(f"{item['n']} {item['bitlen']} {item['fibc_sha256']}\n")
PYEOF

golden_count=0
while read -r gn gbits gsha; do
    run_out="$(./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "${FIBCPU_BIN}" --json -q "${gn}")"
    python3 - "${run_out}" "${gn}" "${gbits}" "${gsha}" <<'PYEOF'
import json, sys
d = json.loads(sys.argv[1])
n, bits, sha = int(sys.argv[2]), int(sys.argv[3]), sys.argv[4]
if d.get("schema_version") != 2 or d.get("bitlen") != bits or d.get("sha256") != sha or not d.get("verified"):
    raise SystemExit(f"FAIL: golden binary mismatch at n={n}: got {d}, want bitlen={bits} sha={sha}")
PYEOF
    golden_count=$((golden_count + 1))
done < "${TMP_DIR}/golden.triples"
echo "OK: all ${golden_count} binary FIBC cases from fibonacci_golden.json verified"

# Step 3: CUDA engine build and host unit tests (0 CU; GPU tests run only if nvidia-smi succeeds).
step "3. cuda engine gate"
CUDA_GATE_STATUS="SKIP (nvcc absent)"
if [ -d "/usr/local/cuda/bin" ]; then
    export PATH="/usr/local/cuda/bin:${PATH}"
fi
if [ -d "/usr/local/cuda-13.0/bin" ]; then
    export PATH="/usr/local/cuda-13.0/bin:${PATH}"
fi
if [ -f "${REPO_ROOT}/engines/cuda/Makefile" ] && command -v nvcc >/dev/null 2>&1; then
    bash "${SCRIPT_DIR}/build-cuda-wsl.sh"
    make -C "${REPO_ROOT}/engines/cuda" test-host test-ntt-host test-crt-host test-scale-host
    if command -v nvidia-smi >/dev/null 2>&1 && nvidia-smi >/dev/null 2>&1; then
        make -C "${REPO_ROOT}/engines/cuda" test-gpu test-ntt-gpu test-crt-gpu test-scale-gpu
        CUDA_GATE_STATUS="PASS (host + GPU)"
    else
        echo "SKIP: no NVIDIA GPU detected; GPU tests skipped (0 CU)"
        CUDA_GATE_STATUS="PASS (host; GPU skipped)"
    fi
else
    echo "SKIP: nvcc not found on PATH"
fi

# Step 4: Colab environment doctor (0 CU, HARD since T05).
step "4. fibgpu colab doctor"
./build/fibgpu colab doctor
echo "OK: fibgpu colab doctor exited 0"

# Step 5: Monorepo isolation check (IA-R4).
step "5. monorepo isolation check"
NEIGHBOR_STATUS="$(git status --short -- ../FibCPU ../FibPolyglotte)"
if [ -n "${NEIGHBOR_STATUS}" ]; then
    echo "FAIL: monorepo isolation violation in neighbor directories:" >&2
    printf '%s\n' "${NEIGHBOR_STATUS}" >&2
    exit 1
fi
echo "OK: ../FibCPU and ../FibPolyglotte are clean"

echo ""
echo "================ check-wsl summary ================"
echo "scripts/check.sh:        PASS"
echo "cpu-flint + FibCPU:      PASS"
echo "cuda:                    ${CUDA_GATE_STATUS}"
echo "colab doctor:            PASS"
echo "monorepo isolation:      PASS"
echo "==================================================="
exit 0
