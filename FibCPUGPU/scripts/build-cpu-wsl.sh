#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
BUILD_BIN="${ROOT_DIR}/build/fibcpugpu-cpu"

echo "Building fibcpugpu-cpu (WSL2 g++ C++20)..."
make -C "${ROOT_DIR}/engines/cpu" all

if [[ ! -x "${BUILD_BIN}" ]]; then
    echo "FAIL: missing compiled binary ${BUILD_BIN}" >&2
    exit 1
fi

zmm_count="$(objdump -d "${BUILD_BIN}" | grep -c zmm || true)"
if [[ "${zmm_count}" -ne 0 ]]; then
    echo "FAIL: AVX-512 zmm instructions detected (${zmm_count}) in ${BUILD_BIN}" >&2
    exit 1
fi

if ldd "${BUILD_BIN}" | grep -Eq 'libgmp\.so|libzstd\.so'; then
    echo "FAIL: forbidden dynamic link (libgmp/libzstd) detected in ${BUILD_BIN}" >&2
    ldd "${BUILD_BIN}" >&2
    exit 1
fi

echo "PASS: ${BUILD_BIN} built cleanly (0 zmm, 0 libgmp/libzstd dynamic links)"
