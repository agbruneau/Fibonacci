#!/usr/bin/env bash
# test-interop.sh - Cross-engine FIBC v1 and scientific notation interoperability suite
# between CPU/ (fibcalc) and GPU/ (fibtitan) on Linux / WSL / macOS.
#
# Builds temporary binaries into a temp directory cleaned via trap EXIT so zero
# build artifacts are left inside the repository.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

export PATH="${HOME}/.local/bin:${PATH}"

ensure_go_toolchain() {
    go_version_ge_26() {
        local v="$1"
        case "$v" in
            go1.*)
                local rest="${v#go1.}"
                local min="${rest%%.*}"
                [ -n "$min" ] && [ "$min" -ge 26 ] 2>/dev/null
                ;;
            go[2-9].*)
                return 0
                ;;
            *)
                return 1
                ;;
        esac
    }

    if command -v go >/dev/null 2>&1; then
        local cur_ver
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_version_ge_26 "${cur_ver}"; then
            return 0
        fi
    fi

    local gopath_val best_bin="" best_ver="" candidate cand_ver
    gopath_val="$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || true)"
    gopath_val="${gopath_val:-${HOME}/go}"

    shopt -s nullglob
    for candidate in \
        "/usr/local/go/bin/go" \
        "${HOME}/sdk"/go1.*/bin/go \
        "${HOME}/sdk"/go2.*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go*.linux-*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go*.darwin-*/bin/go; do
        [ -x "${candidate}" ] || continue
        cand_ver="$(GOTOOLCHAIN=local "${candidate}" env GOVERSION 2>/dev/null || true)"
        if go_version_ge_26 "${cand_ver}"; then
            if [ -z "${best_ver}" ] || [ "$(printf '%s\n%s\n' "${best_ver}" "${cand_ver}" | sort -V | tail -n1)" = "${cand_ver}" ]; then
                best_ver="${cand_ver}"
                best_bin="${candidate}"
            fi
        fi
    done
    shopt -u nullglob

    if [ -n "${best_bin}" ]; then
        export PATH="$(dirname "${best_bin}"):${PATH}"
        return 0
    fi

    echo "FAIL: Go >= 1.26 toolchain not found on PATH or in ${gopath_val}/pkg/mod/golang.org" >&2
    exit 1
}

ensure_go_toolchain

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/fib-interop.XXXXXX")"
cleanup() {
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

step() {
    printf '\n==> %s\n' "$1"
}

sha256_file() {
    local path="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "${path}" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "${path}" | awk '{print $1}'
    else
        echo "FAIL: neither sha256sum nor shasum found on PATH" >&2
        exit 1
    fi
}

json_top_string() {
    local json="$1"
    local key="$2"
    printf '%s\n' "${json}" | sed -nE 's/^  "'"${key}"'":[[:space:]]*"([^"]*)".*$/\1/p' | head -n 1
}

json_top_scalar() {
    local json="$1"
    local key="$2"
    printf '%s\n' "${json}" | sed -nE 's/^  "'"${key}"'":[[:space:]]*([^,[:space:]]+).*$/\1/p' | head -n 1
}

FIBCALC_BIN="${TMP_DIR}/fibcalc"
FIBTITAN_BIN="${TMP_DIR}/fibtitan"

step "1. Build temporary fibcalc and fibtitan binaries"
go -C "${REPO_ROOT}/CPU" build -trimpath -o "${FIBCALC_BIN}" ./cmd/fibcalc
go -C "${REPO_ROOT}/GPU" build -trimpath -o "${FIBTITAN_BIN}" ./cmd/fibtitan
echo "OK: built temporary binaries in ${TMP_DIR}"

step "2. Forward single-frame FIBC v1 (fibcalc -> fibtitan verify --json)"
SINGLE_INDICES=(0 1 2 10 93 94 1000 10000 100000)
for n in "${SINGLE_INDICES[@]}"; do
    fibc_file="${TMP_DIR}/cpu_single_${n}.fibc"
    "${FIBCALC_BIN}" -n "${n}" -algo fast -format bin -o "${fibc_file}" >/dev/null
    verify_json="$("${FIBTITAN_BIN}" verify "${fibc_file}" --json)"

    status="$(json_top_string "${verify_json}" "status")"
    verified="$(json_top_scalar "${verify_json}" "verified")"
    kind="$(json_top_string "${verify_json}" "target_kind")"
    items="$(json_top_scalar "${verify_json}" "items")"
    got_n="$(json_top_scalar "${verify_json}" "n")"
    sha="$(json_top_string "${verify_json}" "fibc_sha256")"

    if [ "${status}" != "VERIFIED_END_TO_END" ] || [ "${verified}" != "true" ] || [ "${kind}" != "fibc" ] || [ "${items}" != "1" ] || [ "${got_n}" != "${n}" ]; then
        echo "FAIL: unexpected verify report for F(${n}): status=${status} verified=${verified} kind=${kind} items=${items} n=${got_n}" >&2
        exit 1
    fi
    printf '  F(%s): %s (sha256=%s)\n' "${n}" "${status}" "${sha}"
done
printf 'OK: all %d single-frame FIBC v1 files verified end-to-end\n' "${#SINGLE_INDICES[@]}"

step "3. Multi-frame FIBC v1 (fibcalc -list -> fibtitan verify --json)"
LIST_FILE="${TMP_DIR}/cpu_list.fibc"
"${FIBCALC_BIN}" -list "0,1,2,10,93,94" -algo fast -format bin -o "${LIST_FILE}" >/dev/null
list_json="$("${FIBTITAN_BIN}" verify "${LIST_FILE}" --json)"

l_status="$(json_top_string "${list_json}" "status")"
l_verified="$(json_top_scalar "${list_json}" "verified")"
l_kind="$(json_top_string "${list_json}" "target_kind")"
l_items="$(json_top_scalar "${list_json}" "items")"
l_n="$(json_top_scalar "${list_json}" "n")"
if [ "${l_status}" != "VERIFIED_END_TO_END" ] || [ "${l_verified}" != "true" ] || [ "${l_kind}" != "fibc" ] || [ "${l_items}" != "6" ] || [ "${l_n}" != "94" ]; then
    echo "FAIL: unexpected multi-frame verify report: status=${l_status} verified=${l_verified} kind=${l_kind} items=${l_items} n=${l_n}" >&2
    exit 1
fi
printf '  multi-frame (6 items, last N=%s): %s\n' "${l_n}" "${l_status}"
echo "OK: multi-frame FIBC v1 stream verified end-to-end"

step "4. Reverse direction byte-for-byte SHA-256 identity (fibtitan calc == fibcalc)"
REVERSE_INDICES=(0 1 2 10 93 94 10000)
for n in "${REVERSE_INDICES[@]}"; do
    cpu_file="${TMP_DIR}/cpu_rev_${n}.fibc"
    gpu_file="${TMP_DIR}/gpu_rev_${n}.fibc"

    "${FIBCALC_BIN}" -n "${n}" -algo fast -format bin -o "${cpu_file}" >/dev/null
    gpu_json="$("${FIBTITAN_BIN}" calc "${n}" --engine inproc --format bin -o "${gpu_file}" --json)"

    cpu_hash="$(sha256_file "${cpu_file}")"
    gpu_hash="$(sha256_file "${gpu_file}")"
    json_hash="$(json_top_string "${gpu_json}" "fibc_sha256")"
    cpu_len="$(wc -c < "${cpu_file}" | tr -d ' ')"
    gpu_len="$(wc -c < "${gpu_file}" | tr -d ' ')"

    if [ "${cpu_hash}" != "${gpu_hash}" ] || [ "${cpu_len}" != "${gpu_len}" ] || [ "${gpu_hash}" != "${json_hash}" ]; then
        echo "FAIL: byte mismatch for F(${n}): cpu=(${cpu_len} B, ${cpu_hash}) vs gpu=(${gpu_len} B, ${gpu_hash}, json=${json_hash})" >&2
        exit 1
    fi
    printf '  F(%s): %s bytes, sha256=%s (exact match)\n' "${n}" "${cpu_len}" "${cpu_hash}"
done
echo "OK: reverse direction FIBC v1 byte-for-byte identical"

step "5. Scientific notation exact parity (P = 1, 7, 15, 34)"
SCI_INDICES=(0 1 10 93 94 10000)
PRECISIONS=(1 7 15 34)
sci_checked=0
for n in "${SCI_INDICES[@]}"; do
    for p in "${PRECISIONS[@]}"; do
        cpu_sci="$("${FIBCALC_BIN}" -n "${n}" -algo fast -format sci -precision "${p}" | tr -d '\r\n')"
        gpu_json="$("${FIBTITAN_BIN}" calc "${n}" --engine inproc --format sci --precision "${p}" --json)"
        gpu_sci="$(json_top_string "${gpu_json}" "sci")"

        if [ "${cpu_sci}" != "${gpu_sci}" ]; then
            echo "FAIL: scientific notation mismatch for F(${n}) P=${p}: fibcalc='${cpu_sci}' vs fibtitan='${gpu_sci}'" >&2
            exit 1
        fi
        sci_checked=$((sci_checked + 1))
    done
done
printf 'OK: exact scientific notation parity verified (%d/%d cases)\n' "${sci_checked}" "${sci_checked}"

step "6. Cross-engine crypto attestation (TitanCert + Merkle RFC 6962 + CompareCerts)"
CPU_CRYPTO_FIBC="${TMP_DIR}/crypto_cpu_10000.fibc"
CPU_CRYPTO_CERT="${TMP_DIR}/crypto_cpu_10000.cert.json"
GPU_CRYPTO_FIBC="${TMP_DIR}/crypto_gpu_10000.fibc"
GPU_CRYPTO_CERT="${TMP_DIR}/crypto_gpu_10000.cert.json"
GPU_OTHER_CERT="${TMP_DIR}/crypto_gpu_94.cert.json"

"${FIBCALC_BIN}" -n 10000 -algo fast -format bin -o "${CPU_CRYPTO_FIBC}" -cert-out "${CPU_CRYPTO_CERT}" -merkle-chunk 16M >/dev/null
"${FIBTITAN_BIN}" calc 10000 --engine inproc --format bin -o "${GPU_CRYPTO_FIBC}" --cert-out "${GPU_CRYPTO_CERT}" --merkle-chunk 16M --json >/dev/null
"${FIBTITAN_BIN}" calc 94 --engine inproc --cert-out "${GPU_OTHER_CERT}" --merkle-chunk 16M --json >/dev/null

cpu_cert_raw="$(cat "${CPU_CRYPTO_CERT}")"
gpu_cert_raw="$(cat "${GPU_CRYPTO_CERT}")"
cpu_merkle="$(json_top_string "${cpu_cert_raw}" "merkle_root_sha256")"
gpu_merkle="$(json_top_string "${gpu_cert_raw}" "merkle_root_sha256")"
cpu_fibc_sha="$(json_top_string "${cpu_cert_raw}" "fibc_sha256")"
gpu_fibc_sha="$(json_top_string "${gpu_cert_raw}" "fibc_sha256")"
cpu_bnd_sha="$(json_top_string "${cpu_cert_raw}" "boundary_sha256")"
gpu_bnd_sha="$(json_top_string "${gpu_cert_raw}" "boundary_sha256")"

if [ "${#cpu_merkle}" -ne 64 ] || [ "${cpu_merkle}" != "${gpu_merkle}" ]; then
    echo "FAIL: merkle_root_sha256 mismatch: cpu='${cpu_merkle}' vs gpu='${gpu_merkle}'" >&2
    exit 1
fi
if [ "${cpu_fibc_sha}" != "${gpu_fibc_sha}" ] || [ "${cpu_bnd_sha}" != "${gpu_bnd_sha}" ]; then
    echo "FAIL: cert hash mismatch between CPU and GPU TitanCert" >&2
    exit 1
fi

# 6a. fibtitan verify CPU cert -> CERT_CONSISTENT_NOT_E2E_PROOF
gpu_ver_cpu_cert="$("${FIBTITAN_BIN}" verify "${CPU_CRYPTO_CERT}" --json)"
gvc_status="$(json_top_string "${gpu_ver_cpu_cert}" "status")"
gvc_verified="$(json_top_scalar "${gpu_ver_cpu_cert}" "verified")"
if [ "${gvc_status}" != "CERT_CONSISTENT_NOT_E2E_PROOF" ] || [ "${gvc_verified}" != "true" ]; then
    echo "FAIL: unexpected fibtitan verify cpu cert report: status=${gvc_status} verified=${gvc_verified}" >&2
    exit 1
fi
printf '  fibtitan verify cpu.cert.json: %s\n' "${gvc_status}"

# 6b. fibcalc -verify GPU cert -> CERT_CONSISTENT_NOT_E2E_PROOF
cpu_ver_gpu_cert="$("${FIBCALC_BIN}" -verify "${GPU_CRYPTO_CERT}")"
if ! printf '%s\n' "${cpu_ver_gpu_cert}" | grep -q "CERT_CONSISTENT_NOT_E2E_PROOF"; then
    echo "FAIL: fibcalc -verify gpu cert did not report CERT_CONSISTENT_NOT_E2E_PROOF" >&2
    exit 1
fi
echo "  fibcalc -verify gpu.cert.json: CERT_CONSISTENT_NOT_E2E_PROOF"

# 6c. fibcalc -verify CPU cert -compare-cert GPU cert -> CERT_COMPARE: MATCH
cmp_out="$("${FIBCALC_BIN}" -verify "${CPU_CRYPTO_CERT}" -compare-cert "${GPU_CRYPTO_CERT}")"
if ! printf '%s\n' "${cmp_out}" | grep -q "CERT_COMPARE: MATCH"; then
    echo "FAIL: fibcalc -compare-cert did not report CERT_COMPARE: MATCH" >&2
    exit 1
fi
echo "  fibcalc -compare-cert (CPU vs GPU): CERT_COMPARE: MATCH"

# 6d. fibtitan verify CPU .fibc with Merkle root -> VERIFIED_END_TO_END
gpu_ver_cpu_fibc="$("${FIBTITAN_BIN}" verify "${CPU_CRYPTO_FIBC}" --merkle-chunk 16M --merkle-root "${cpu_merkle}" --json)"
gvf_status="$(json_top_string "${gpu_ver_cpu_fibc}" "status")"
gvf_verified="$(json_top_scalar "${gpu_ver_cpu_fibc}" "verified")"
gvf_merkle="$(json_top_scalar "${gpu_ver_cpu_fibc}" "merkle_verified")"
if [ "${gvf_status}" != "VERIFIED_END_TO_END" ] || [ "${gvf_verified}" != "true" ] || [ "${gvf_merkle}" != "true" ]; then
    echo "FAIL: unexpected fibtitan merkle verify report: status=${gvf_status} verified=${gvf_verified} merkle_verified=${gvf_merkle}" >&2
    exit 1
fi
printf '  fibtitan verify cpu.fibc (Merkle): %s\n' "${gvf_status}"

# 6e. fibcalc -verify GPU .fibc with Merkle root -> VERIFIED_END_TO_END
cpu_ver_gpu_fibc="$("${FIBCALC_BIN}" -verify "${GPU_CRYPTO_FIBC}" -merkle-chunk 16M -merkle-root "${cpu_merkle}")"
if ! printf '%s\n' "${cpu_ver_gpu_fibc}" | grep -q "VERIFIED_END_TO_END"; then
    echo "FAIL: fibcalc -verify gpu .fibc with merkle root did not report VERIFIED_END_TO_END" >&2
    exit 1
fi
echo "  fibcalc -verify gpu.fibc (Merkle): VERIFIED_END_TO_END"

# 6f. Negative witness: F(10000) cert vs F(94) cert must fail with exit code 3
set +e
"${FIBCALC_BIN}" -verify "${CPU_CRYPTO_CERT}" -compare-cert "${GPU_OTHER_CERT}" >/dev/null 2>&1
neg_rc=$?
set -e
if [ "${neg_rc}" -ne 3 ]; then
    echo "FAIL: negative compare-cert (F(10000) vs F(94)) expected exit 3, got ${neg_rc}" >&2
    exit 1
fi
echo "  negative witness (F(10000) vs F(94)): rejected with exit 3"
echo "OK: cross-engine TitanCert, Merkle RFC 6962, CompareCerts, and negative guard verified"

echo ""
echo "================ interop summary ================"
printf 'single-frame FIBC v1:    PASS (%d indices)\n' "${#SINGLE_INDICES[@]}"
echo "multi-frame FIBC v1:     PASS (6 items)"
printf 'reverse SHA-256 parity:  PASS (%d indices)\n' "${#REVERSE_INDICES[@]}"
printf 'scientific parity:       PASS (%d cases)\n' "${sci_checked}"
echo "crypto attestation:      PASS (TitanCert + Merkle + CompareCerts + exit-3 guard)"
echo "================================================="
echo "Overall: PASS"
exit 0
