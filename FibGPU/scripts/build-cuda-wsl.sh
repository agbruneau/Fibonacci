#!/usr/bin/env bash
# build-cuda-wsl.sh - Build CUDA 13.0 fatbinary build/fib_cuda and host/GPU test binaries.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

if [ -d "/usr/local/cuda-13.0/bin" ]; then
    export PATH="/usr/local/cuda-13.0/bin:${PATH}"
elif [ -d "/usr/local/cuda/bin" ]; then
    export PATH="/usr/local/cuda/bin:${PATH}"
fi

NATIVE_BUILD=0
if [ "${1:-}" = "--native" ]; then
    NATIVE_BUILD=1
elif [ "$#" -gt 0 ]; then
    echo "Usage: $0 [--native]" >&2
    exit 2
fi

require_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "FAIL: required tool '$1' not found on PATH" >&2
        exit 1
    fi
}

for cmd in nvcc g++ make ldd; do
    require_cmd "${cmd}"
done

NVCC_VER="$(nvcc --version | tail -n1)"
echo "==> Using nvcc: ${NVCC_VER}"

if [ "${NATIVE_BUILD}" -eq 1 ]; then
    echo "==> Building build/fib_cuda (-arch=native) via engines/cuda"
    make -C "${REPO_ROOT}/engines/cuda" remote-build
else
    echo "==> Building build/fib_cuda fatbinary (sm_75..sm_120) and test binaries"
    make -j"$(nproc)" -C "${REPO_ROOT}/engines/cuda" all
fi

BIN="${REPO_ROOT}/build/fib_cuda"
if [ ! -x "${BIN}" ]; then
    echo "FAIL: ${BIN} was not produced" >&2
    exit 1
fi

LDD_OUT="$(ldd "${BIN}")"
printf '%s\n' "${LDD_OUT}"
if printf '%s\n' "${LDD_OUT}" | grep -q 'libcudart\.so'; then
    echo "FAIL: ${BIN} dynamically links libcudart.so; --cudart static is required" >&2
    exit 1
fi
if ! printf '%s\n' "${LDD_OUT}" | grep -q 'libcufft\.so'; then
    echo "FAIL: ${BIN} does not link libcufft.so" >&2
    exit 1
fi
if ! printf '%s\n' "${LDD_OUT}" | grep -q 'libzstd\.so'; then
    echo "FAIL: ${BIN} does not link libzstd.so" >&2
    exit 1
fi

if [ "${NATIVE_BUILD}" -eq 0 ]; then
    for test_bin in "${REPO_ROOT}/build/test_cufft_gpu" "${REPO_ROOT}/build/test_ntt_2p64" "${REPO_ROOT}/build/test_crt_carry" "${REPO_ROOT}/build/test_vram_scale"; do
        if [ ! -x "${test_bin}" ]; then
            echo "FAIL: ${test_bin} was not produced" >&2
            exit 1
        fi
        if ldd "${test_bin}" | grep -q 'libcudart\.so'; then
            echo "FAIL: ${test_bin} dynamically links libcudart.so; --cudart static is required" >&2
            exit 1
        fi
    done
fi

echo "OK: ${BIN} built and verified via ldd"
