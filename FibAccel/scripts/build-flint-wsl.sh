#!/usr/bin/env bash
# build-flint-wsl.sh - Build static PIC GMP 6.3.0, MPFR 4.2.2, FLINT 3.6.0 (AVX2), and build/fib_flint.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

# shellcheck source=tools.env
. "${SCRIPT_DIR}/tools.env"

DEPS_ONLY=0
if [ "${1:-}" = "--deps-only" ]; then
    DEPS_ONLY=1
elif [ "$#" -gt 0 ]; then
    echo "Usage: $0 [--deps-only]" >&2
    exit 2
fi

CACHE_DIR="${FIBACCEL_DEPS_DIR:-${HOME}/.cache/fibaccel-deps}"
PREFIX="${FIBACCEL_FLINT_PREFIX:-${CACHE_DIR}/prefix}"
SRC_DIR="${CACHE_DIR}/src"
BUILD_WORK_DIR="${CACHE_DIR}/build"
STAMP_FILE="${PREFIX}/.fibaccel-deps.stamp"

for var in GMP_VERSION GMP_SHA256 MPFR_VERSION MPFR_SHA256 FLINT_VERSION FLINT_SHA256; do
    if [ -z "${!var:-}" ]; then
        echo "FAIL: ${var} missing from scripts/tools.env" >&2
        exit 1
    fi
done

require_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "FAIL: required tool '$1' not found on PATH" >&2
        exit 1
    fi
}

for cmd in gcc m4 make xz curl sha256sum ldd nm; do
    require_cmd "${cmd}"
done

check_libzstd_dev() {
    local tmp_bin
    tmp_bin="$(mktemp)"
    if ! printf '#include <zstd.h>\nint main(void) { return ZSTD_versionNumber() == 0; }\n' \
        | gcc -x c - -lzstd -o "${tmp_bin}" >/dev/null 2>&1; then
        rm -f "${tmp_bin}"
        echo "FAIL: libzstd-dev (<zstd.h> + -lzstd) not usable; install libzstd-dev" >&2
        exit 1
    fi
    rm -f "${tmp_bin}"
}

check_libzstd_dev

verify_sha256() {
    local file="$1"
    local expected="$2"
    local actual
    actual="$(sha256sum "${file}" | awk '{print $1}')"
    if [ "${actual}" != "${expected}" ]; then
        echo "FAIL: SHA-256 mismatch for ${file}: got ${actual}, want ${expected}" >&2
        return 1
    fi
}

download_if_needed() {
    local filename="$1"
    local expected_sha="$2"
    shift 2
    local target="${CACHE_DIR}/${filename}"

    if [ -f "${target}" ]; then
        if verify_sha256 "${target}" "${expected_sha}"; then
            return 0
        fi
        echo "Re-downloading ${filename} after checksum mismatch..." >&2
        rm -f "${target}"
    fi

    for url in "$@"; do
        echo "==> Downloading ${filename} from ${url}"
        if curl -fsSL -o "${target}.tmp" "${url}"; then
            mv -f "${target}.tmp" "${target}"
            verify_sha256 "${target}" "${expected_sha}"
            return 0
        fi
        rm -f "${target}.tmp"
    done

    echo "FAIL: could not download ${filename}" >&2
    exit 1
}

mkdir -p "${CACHE_DIR}" "${SRC_DIR}" "${BUILD_WORK_DIR}"

GMP_TAR="gmp-${GMP_VERSION}.tar.xz"
MPFR_TAR="mpfr-${MPFR_VERSION}.tar.xz"
FLINT_TAR="flint-${FLINT_VERSION}.tar.gz"

download_if_needed "${GMP_TAR}" "${GMP_SHA256}" \
    "https://gmplib.org/download/gmp/${GMP_TAR}"
download_if_needed "${MPFR_TAR}" "${MPFR_SHA256}" \
    "https://www.mpfr.org/mpfr-current/${MPFR_TAR}" \
    "https://ftp.gnu.org/gnu/mpfr/${MPFR_TAR}"
download_if_needed "${FLINT_TAR}" "${FLINT_SHA256}" \
    "https://github.com/flintlib/flint/releases/download/v${FLINT_VERSION}/${FLINT_TAR}"

EXPECTED_STAMP="gmp=${GMP_VERSION}:${GMP_SHA256}|mpfr=${MPFR_VERSION}:${MPFR_SHA256}|flint=${FLINT_VERSION}:${FLINT_SHA256}|arch=haswell-avx2-pic"
NPROC="$(nproc 2>/dev/null || echo 2)"
TARGET_CFLAGS="-O3 -march=haswell -mavx2 -mfma -fPIC"

deps_ready() {
    [ "${FIBACCEL_REBUILD_DEPS:-0}" = "0" ] &&
    [ -f "${STAMP_FILE}" ] &&
    [ "$(cat "${STAMP_FILE}")" = "${EXPECTED_STAMP}" ] &&
    [ -f "${PREFIX}/lib/libgmp.a" ] &&
    [ -f "${PREFIX}/lib/libmpfr.a" ] &&
    [ -f "${PREFIX}/lib/libflint.a" ] &&
    [ -f "${PREFIX}/include/flint/flint.h" ] &&
    [ -f "${PREFIX}/include/flint/mpn_extras.h" ] &&
    [ -f "${PREFIX}/include/flint/radix.h" ]
}

if deps_ready; then
    echo "OK: static PIC GMP/MPFR/FLINT dependencies already built in ${PREFIX}"
else
    echo "==> Building static PIC GMP ${GMP_VERSION}, MPFR ${MPFR_VERSION}, and FLINT ${FLINT_VERSION}"
    rm -rf "${PREFIX}" "${BUILD_WORK_DIR}"
    mkdir -p "${PREFIX}" "${BUILD_WORK_DIR}"

    if [ ! -d "${SRC_DIR}/gmp-${GMP_VERSION}" ]; then
        tar -xf "${CACHE_DIR}/${GMP_TAR}" -C "${SRC_DIR}"
    fi
    if [ ! -d "${SRC_DIR}/mpfr-${MPFR_VERSION}" ]; then
        tar -xf "${CACHE_DIR}/${MPFR_TAR}" -C "${SRC_DIR}"
    fi
    if [ ! -d "${SRC_DIR}/flint-${FLINT_VERSION}" ]; then
        tar -xzf "${CACHE_DIR}/${FLINT_TAR}" -C "${SRC_DIR}"
    fi

    echo "==> Configuring & building GMP ${GMP_VERSION} (--enable-fat --enable-static --disable-shared --with-pic)"
    mkdir -p "${BUILD_WORK_DIR}/gmp"
    (
        cd "${BUILD_WORK_DIR}/gmp"
        "${SRC_DIR}/gmp-${GMP_VERSION}/configure" \
            --prefix="${PREFIX}" \
            --enable-fat \
            --enable-static \
            --disable-shared \
            --with-pic
        make -j"${NPROC}"
        make install
    )

    echo "==> Configuring & building MPFR ${MPFR_VERSION} (--enable-static --disable-shared --with-pic)"
    mkdir -p "${BUILD_WORK_DIR}/mpfr"
    (
        cd "${BUILD_WORK_DIR}/mpfr"
        "${SRC_DIR}/mpfr-${MPFR_VERSION}/configure" \
            --prefix="${PREFIX}" \
            --with-gmp="${PREFIX}" \
            --enable-static \
            --disable-shared \
            --with-pic \
            CFLAGS="${TARGET_CFLAGS}"
        make -j"${NPROC}"
        make install
    )

    echo "==> Configuring & building FLINT ${FLINT_VERSION} (--enable-avx2 --enable-static --disable-shared --with-pic --disable-assert)"
    mkdir -p "${BUILD_WORK_DIR}/flint"
    (
        cd "${BUILD_WORK_DIR}/flint"
        "${SRC_DIR}/flint-${FLINT_VERSION}/configure" \
            --prefix="${PREFIX}" \
            --build=haswell-pc-linux-gnu \
            --host=haswell-pc-linux-gnu \
            --with-gmp="${PREFIX}" \
            --with-mpfr="${PREFIX}" \
            --enable-avx2 \
            --enable-static \
            --disable-shared \
            --with-pic \
            --disable-assert \
            CFLAGS="${TARGET_CFLAGS}"
        make -j"${NPROC}"
        make install
    )

    # Ensure zero shared libraries exist in the static dependency prefix.
    if find "${PREFIX}/lib" -maxdepth 2 -name '*.so*' | grep -q .; then
        echo "FAIL: unexpected shared library found in ${PREFIX}/lib" >&2
        exit 1
    fi

    printf '%s\n' "${EXPECTED_STAMP}" > "${STAMP_FILE}"
    echo "OK: static PIC dependencies installed in ${PREFIX}"
fi

if [ "${DEPS_ONLY}" -eq 1 ]; then
    exit 0
fi

echo "==> Building build/fib_flint via engines/cpu-flint"
FLINT_PREFIX="${PREFIX}" make -C "${REPO_ROOT}/engines/cpu-flint" all

BIN="${REPO_ROOT}/build/fib_flint"
if [ ! -x "${BIN}" ]; then
    echo "FAIL: ${BIN} was not produced" >&2
    exit 1
fi

LDD_OUT="$(ldd "${BIN}")"
printf '%s\n' "${LDD_OUT}"
if printf '%s\n' "${LDD_OUT}" | grep -qE 'lib(flint|gmp|mpfr)\.so'; then
    echo "FAIL: ${BIN} dynamically links libflint/libgmp/libmpfr; static PIC linkage required" >&2
    exit 1
fi

if nm -u "${REPO_ROOT}"/build/cpu-flint/*.o "${BIN}" | grep -wE 'fmpz_fib_ui|mpz_fib_ui|fmpz_init|mpz_init'; then
    echo "FAIL: ${BIN} or its object files import forbidden fmpz_fib_ui/mpz_init/fmpz_init" >&2
    exit 1
fi

echo "OK: ${BIN} built with static AVX2 FLINT ${FLINT_VERSION} and verified via ldd/nm"
