#!/usr/bin/env bash
# check-wsl.sh - WSL Ubuntu 24.04 quality gate for FibCPUGPU (0 CU).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:${HOME}/.local/bin:${PATH}"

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

# Ensure Go >= 1.27.5 so GO-2026-7038 (encoding/json@go1.27.4) is resolved cleanly.
cur_go_ver="$(go env GOVERSION 2>/dev/null || true)"
case "${cur_go_ver}" in
    go1.26|go1.26.*|go1.27|go1.27.[0-4]|go1.27.[0-4].*)
        export GOTOOLCHAIN="go1.27.5"
        ;;
esac

run_git() {
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git "$@"
    elif command -v git.exe >/dev/null 2>&1 && git.exe rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git.exe "$@" | tr -d '\r'
    else
        git "$@"
    fi
}

step() {
    printf '\n==> [check-wsl] %s\n' "$1"
}

# Step 0: Build C++20 CPU worker and run native + GMP C++ unit tests.
step "0. build-cpu-wsl.sh & engines/cpu C++ tests (0 zmm, 0 libgmp/libzstd dynamic)"
bash "${SCRIPT_DIR}/build-cpu-wsl.sh"
if [[ ! -f /usr/include/x86_64-linux-gnu/gmp.h && ! -f /usr/include/gmp.h ]]; then
    echo "FAIL: libgmp-dev header gmp.h missing in WSL2 (sudo apt install libgmp-dev)" >&2
    exit 1
fi

if [ "${1:-}" = "--stream-cpu" ]; then
    step "stream-cpu gate: test-stream C++, 1T/4T/12T/24T 100M digest parity, and FM-11/14/15 CLI contracts"
    make -C "${REPO_ROOT}/engines/cpu" test-stream
    go build -o "${REPO_ROOT}/build/fibcpugpu" ./cmd/fibcpugpu
    export FIBCPUGPU_BIN="${REPO_ROOT}/build/fibcpugpu"
    for th in 1 4 12 24; do
        out_json="$("${FIBCPUGPU_BIN}" stream 0..100000000 --engine cpu --format digest --threads "${th}" --json -q)"
        printf '%s' "${out_json}" | grep -q '"xor64":"5e63c8710f048701"'
        printf '%s' "${out_json}" | grep -q '"sum64":"ac5626fcced45757"'
        printf '%s' "${out_json}" | grep -q '"indexed_mix_xor64":"bcd2c465d15cc36b"'
    done
    go test -count=1 -v ./contracts -run '^(TestSciStreamParityContractFM11|TestStreamFormatsRoundTripCorruptionAndZstdFM14|TestStreamDiskGuardAndBoundsFM15)$'
    echo "OK: --stream-cpu gate PASS"
    exit 0
fi

make -C "${REPO_ROOT}/engines/cpu" test

step "0b. build-cuda-wsl.sh & engines/cuda test-stream + test-ntt + test-full-vram-c0 + remote-build (0 spill, 0 libgmp/libcudart dynamic, GDDR7, 100B)"
make -C "${REPO_ROOT}/engines/cuda" remote-build BIN="${REPO_ROOT}/build/fibcpugpu-cuda-remote"
rm -f "${REPO_ROOT}/build/fibcpugpu-cuda-remote"
bash "${SCRIPT_DIR}/build-cuda-wsl.sh"
make -C "${REPO_ROOT}/engines/cuda" test-stream test-ntt test-pipeline-spill test-dag test-bailey test-full-vram-c0
export FIBCPUGPU_REQUIRE_CUDA=1

# Step 1: Go quality gate (-race, arch_test, invariants_test, lint, >=90% coverage, govulncheck).
step "1. scripts/check.sh (Go race, arch, invariants, lint, coverage, govulncheck)"
bash "${SCRIPT_DIR}/check.sh"

# Step 2: Monorepo isolation check (IA-R4, Windows-worktree compatible under WSL2).
step "2. monorepo isolation check"
NEIGHBOR_STATUS="$(run_git -c core.autocrlf=true -c core.filemode=false status --short -- ../FibCPU ../FibGPU ../FibPolyglotte ../architecture)"
if [ -n "${NEIGHBOR_STATUS}" ]; then
    echo "FAIL: monorepo isolation violation in neighbor directories:" >&2
    printf '%s\n' "${NEIGHBOR_STATUS}" >&2
    exit 1
fi
echo "OK: neighbor directories are clean"

echo ""
echo "================ check-wsl summary ================"
echo "scripts/check.sh:        PASS"
echo "monorepo isolation:      PASS"
echo "==================================================="
exit 0
