#!/usr/bin/env bash
# bootstrap.sh - Idempotent out-of-repo installer for pinned Z3 and tla2tools.jar.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FORMAL_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
TOOLS_ENV="${FORMAL_DIR}/tools.env"

if [[ ! -f "${TOOLS_ENV}" ]]; then
    echo "FAIL: missing ${TOOLS_ENV}" >&2
    exit 1
fi

# shellcheck disable=SC1090
source "${TOOLS_ENV}"

for req in Z3_VERSION Z3_LINUX_URL Z3_LINUX_SHA256 TLA2TOOLS_VERSION TLA2TOOLS_URL TLA2TOOLS_SHA256; do
    if [[ -z "${!req:-}" ]]; then
        echo "FAIL: ${TOOLS_ENV} missing ${req}" >&2
        exit 1
    fi
done

if ! command -v java >/dev/null 2>&1; then
    echo "FAIL: java not found on PATH; OpenJDK 21+ required" >&2
    exit 1
fi

JAVA_VER_OUT="$(java -version 2>&1 || true)"
JAVA_MAJOR="$(printf '%s\n' "${JAVA_VER_OUT}" | sed -n 's/.*version "\([0-9][0-9]*\).*/\1/p' | head -n 1)"
if [[ -z "${JAVA_MAJOR}" || "${JAVA_MAJOR}" -lt 21 ]]; then
    echo "FAIL: OpenJDK 21+ required, got: ${JAVA_VER_OUT}" >&2
    exit 1
fi
echo "Java OK: $(printf '%s\n' "${JAVA_VER_OUT}" | head -n 1)"

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print tolower($1)}'
    else
        shasum -a 256 "$1" | awk '{print tolower($1)}'
    fi
}

download_file() {
    local url="$1"
    local out="$2"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL -o "${out}" "${url}"
    elif command -v wget >/dev/null 2>&1; then
        wget -q -O "${out}" "${url}"
    else
        echo "FAIL: curl or wget required" >&2
        exit 1
    fi
}

CACHE_ROOT="${HOME}/.cache/fib-formal-tools"
mkdir -p "${CACHE_ROOT}"

# 1. tla2tools.jar
TLA_JAR="${CACHE_ROOT}/tla2tools.jar"
WANT_TLA="$(printf '%s' "${TLA2TOOLS_SHA256}" | tr '[:upper:]' '[:lower:]')"
if [[ -f "${TLA_JAR}" && "$(sha256_file "${TLA_JAR}")" == "${WANT_TLA}" ]]; then
    echo "tla2tools.jar ${TLA2TOOLS_VERSION} cached and SHA-256 verified."
else
    TMP_JAR="${CACHE_ROOT}/tla2tools.jar.tmp.$$"
    trap 'rm -f "${TMP_JAR}"' EXIT
    echo "Downloading tla2tools.jar ${TLA2TOOLS_VERSION}..."
    download_file "${TLA2TOOLS_URL}" "${TMP_JAR}"
    GOT_TLA="$(sha256_file "${TMP_JAR}")"
    if [[ "${GOT_TLA}" != "${WANT_TLA}" ]]; then
        echo "FAIL: SHA-256 mismatch for tla2tools.jar: got ${GOT_TLA}, want ${WANT_TLA}" >&2
        exit 1
    fi
    mv -f "${TMP_JAR}" "${TLA_JAR}"
    trap - EXIT
    echo "tla2tools.jar ${TLA2TOOLS_VERSION} installed and verified."
fi

# 2. Z3
Z3_DIR="${CACHE_ROOT}/z3"
Z3_BIN="${Z3_DIR}/bin/z3"
Z3_STAMP="${Z3_DIR}/.archive.sha256"
WANT_Z3="$(printf '%s' "${Z3_LINUX_SHA256}" | tr '[:upper:]' '[:lower:]')"

if [[ -x "${Z3_BIN}" && -f "${Z3_STAMP}" && "$(tr '[:upper:]' '[:lower:]' < "${Z3_STAMP}" | tr -d '\r\n')" == "${WANT_Z3}" ]]; then
    echo "Z3 ${Z3_VERSION} cached and SHA-256 verified."
else
    TMP_ZIP="${CACHE_ROOT}/z3.$$.zip"
    TMP_EXT="${CACHE_ROOT}/z3.extract.$$"
    trap 'rm -rf "${TMP_ZIP}" "${TMP_EXT}"' EXIT
    echo "Downloading Z3 ${Z3_VERSION}..."
    download_file "${Z3_LINUX_URL}" "${TMP_ZIP}"
    GOT_Z3="$(sha256_file "${TMP_ZIP}")"
    if [[ "${GOT_Z3}" != "${WANT_Z3}" ]]; then
        echo "FAIL: SHA-256 mismatch for z3 archive: got ${GOT_Z3}, want ${WANT_Z3}" >&2
        exit 1
    fi
    mkdir -p "${TMP_EXT}"
    if command -v unzip >/dev/null 2>&1; then
        unzip -q "${TMP_ZIP}" -d "${TMP_EXT}"
    else
        python3 -m zipfile -e "${TMP_ZIP}" "${TMP_EXT}"
    fi
    FOUND_Z3="$(find "${TMP_EXT}" -type f -name z3 | head -n 1)"
    if [[ -z "${FOUND_Z3}" ]]; then
        echo "FAIL: downloaded Z3 archive does not contain z3 binary" >&2
        exit 1
    fi
    EXTRACTED_ROOT="$(cd "$(dirname "${FOUND_Z3}")/.." && pwd)"
    rm -rf "${Z3_DIR}"
    mv "${EXTRACTED_ROOT}" "${Z3_DIR}"
    chmod +x "${Z3_BIN}"
    printf '%s\n' "${WANT_Z3}" > "${Z3_STAMP}"
    rm -rf "${TMP_ZIP}" "${TMP_EXT}"
    trap - EXIT
    echo "Z3 ${Z3_VERSION} installed and verified."
fi

"${Z3_BIN}" --version
TLC_OUT="$(java -cp "${TLA_JAR}" tlc2.TLC -h 2>&1 || true)"
if ! printf '%s\n' "${TLC_OUT}" | grep -q 'TLC - provides model checking'; then
    echo "FAIL: tlc2.TLC -h unexpected output: ${TLC_OUT}" >&2
    exit 1
fi
echo "TLC check: OK"
