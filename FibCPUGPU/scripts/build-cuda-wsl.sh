#!/usr/bin/env bash
set -euo pipefail

export PATH="/usr/local/cuda-13.0/bin:/usr/local/cuda/bin:${PATH}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
CUDA_DIR="${REPO_ROOT}/engines/cuda"
BIN="${REPO_ROOT}/build/fibcpugpu-cuda"

echo "[build-cuda] nvcc: $(command -v nvcc)"
nvcc --version | head -n 4

make -C "${CUDA_DIR}" all
make -C "${CUDA_DIR}" ../../build/test_ntt_3p64
make -C "${CUDA_DIR}" ../../build/test_pipeline_spill
make -C "${CUDA_DIR}" check-ptxas-spill

echo "[build-cuda] ldd check on ${BIN}:"
ldd "${BIN}"
if ldd "${BIN}" | grep -qE 'libcudart\.so|libcufft\.so|libgmp\.so|libzstd\.so'; then
    echo "FAIL: forbidden dynamic library linked into ${BIN}" >&2
    exit 1
fi

echo "OK: built ${BIN} cleanly"
