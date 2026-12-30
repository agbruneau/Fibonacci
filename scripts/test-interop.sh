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

if ! command -v python3 >/dev/null 2>&1; then
    echo "FAIL: python3 not found on PATH (required for compact/indented JSON parsing)" >&2
    exit 1
fi

json_top_string() {
    local json="$1"
    local key="$2"
    printf '%s' "${json}" | python3 -c '
import json, sys
key = sys.argv[1]
data = json.load(sys.stdin)
val = data.get(key) if isinstance(data, dict) else None
if isinstance(val, str):
    sys.stdout.write(val)
' "${key}"
}

json_top_scalar() {
    local json="$1"
    local key="$2"
    printf '%s' "${json}" | python3 -c '
import json, sys
key = sys.argv[1]
data = json.load(sys.stdin)
val = data.get(key) if isinstance(data, dict) else None
if isinstance(val, bool):
    sys.stdout.write("true" if val else "false")
elif isinstance(val, (int, float)):
    sys.stdout.write(str(val))
elif val is None and isinstance(data, dict) and key in data:
    sys.stdout.write("null")
' "${key}"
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

step "7. Lucas (LUCC v1) and pair bi-frame byte-for-byte SHA-256 parity (fibcalc == fibtitan)"
LUCAS_INDICES=(0 1 2 10 92 93 1000 10000 100000)
for n in "${LUCAS_INDICES[@]}"; do
    cpu_lucc="${TMP_DIR}/cpu_l_${n}.lucc"
    gpu_lucc="${TMP_DIR}/gpu_l_${n}.lucc"
    "${FIBCALC_BIN}" -n "${n}" -algo fast -sequence lucas -format bin -o "${cpu_lucc}" >/dev/null
    gpu_l_json="$("${FIBTITAN_BIN}" calc "${n}" --engine inproc --sequence lucas --format bin -o "${gpu_lucc}" --json)"

    cpu_l_hash="$(sha256_file "${cpu_lucc}")"
    gpu_l_hash="$(sha256_file "${gpu_lucc}")"
    json_l_hash="$(json_top_string "${gpu_l_json}" "lucc_sha256")"
    cpu_l_len="$(wc -c < "${cpu_lucc}" | tr -d ' ')"
    gpu_l_len="$(wc -c < "${gpu_lucc}" | tr -d ' ')"
    if [ "${cpu_l_hash}" != "${gpu_l_hash}" ] || [ "${cpu_l_len}" != "${gpu_l_len}" ] || [ "${gpu_l_hash}" != "${json_l_hash}" ]; then
        echo "FAIL: LUCC byte mismatch for L(${n}): cpu=(${cpu_l_len} B, ${cpu_l_hash}) vs gpu=(${gpu_l_len} B, ${gpu_l_hash}, json=${json_l_hash})" >&2
        exit 1
    fi

    ver_l_json="$("${FIBTITAN_BIN}" verify "${cpu_lucc}" --json)"
    vl_status="$(json_top_string "${ver_l_json}" "status")"
    vl_verified="$(json_top_scalar "${ver_l_json}" "verified")"
    vl_kind="$(json_top_string "${ver_l_json}" "target_kind")"
    vl_seq="$(json_top_string "${ver_l_json}" "sequence")"
    vl_id_ok="$(json_top_scalar "${ver_l_json}" "lucas_identity_ok")"
    if [ "${vl_status}" != "VERIFIED_END_TO_END" ] || [ "${vl_verified}" != "true" ] || [ "${vl_kind}" != "lucc" ] || [ "${vl_seq}" != "lucas" ] || [ "${vl_id_ok}" != "true" ]; then
        echo "FAIL: fibtitan verify cpu LUCC failed for L(${n}): status=${vl_status} kind=${vl_kind} seq=${vl_seq} id_ok=${vl_id_ok}" >&2
        exit 1
    fi
    cpu_ver_l="$("${FIBCALC_BIN}" -verify "${gpu_lucc}")"
    if ! printf '%s\n' "${cpu_ver_l}" | grep -q "VERIFIED_END_TO_END"; then
        echo "FAIL: fibcalc -verify gpu LUCC failed for L(${n})" >&2
        exit 1
    fi

    cpu_pair="${TMP_DIR}/cpu_p_${n}.pair"
    gpu_pair="${TMP_DIR}/gpu_p_${n}.pair"
    "${FIBCALC_BIN}" -n "${n}" -algo fast -sequence pair -format bin -o "${cpu_pair}" >/dev/null
    "${FIBTITAN_BIN}" calc "${n}" --engine inproc --sequence pair --format bin -o "${gpu_pair}" --json >/dev/null

    cpu_p_hash="$(sha256_file "${cpu_pair}")"
    gpu_p_hash="$(sha256_file "${gpu_pair}")"
    cpu_p_len="$(wc -c < "${cpu_pair}" | tr -d ' ')"
    gpu_p_len="$(wc -c < "${gpu_pair}" | tr -d ' ')"
    if [ "${cpu_p_hash}" != "${gpu_p_hash}" ] || [ "${cpu_p_len}" != "${gpu_p_len}" ]; then
        echo "FAIL: pair bi-frame byte mismatch for N=${n}: cpu=(${cpu_p_len} B, ${cpu_p_hash}) vs gpu=(${gpu_p_len} B, ${gpu_p_hash})" >&2
        exit 1
    fi

    ver_p_json="$("${FIBTITAN_BIN}" verify "${cpu_pair}" --json)"
    vp_status="$(json_top_string "${ver_p_json}" "status")"
    vp_verified="$(json_top_scalar "${ver_p_json}" "verified")"
    vp_kind="$(json_top_string "${ver_p_json}" "target_kind")"
    vp_items="$(json_top_scalar "${ver_p_json}" "items")"
    vp_id_ok="$(json_top_scalar "${ver_p_json}" "lucas_identity_ok")"
    if [ "${vp_status}" != "VERIFIED_END_TO_END" ] || [ "${vp_verified}" != "true" ] || [ "${vp_kind}" != "pair" ] || [ "${vp_items}" != "2" ] || [ "${vp_id_ok}" != "true" ]; then
        echo "FAIL: fibtitan verify cpu pair failed for N=${n}: status=${vp_status} kind=${vp_kind} items=${vp_items} id_ok=${vp_id_ok}" >&2
        exit 1
    fi
    cpu_ver_p="$("${FIBCALC_BIN}" -verify "${gpu_pair}")"
    if ! printf '%s\n' "${cpu_ver_p}" | grep -q "VERIFIED_END_TO_END"; then
        echo "FAIL: fibcalc -verify gpu pair failed for N=${n}" >&2
        exit 1
    fi
    printf '  N=%s: LUCC (%s B, %s) & pair (%s B) exact match\n' "${n}" "${cpu_l_len}" "${cpu_l_hash}" "${cpu_p_len}"
done
printf 'OK: LUCC v1 and pair bi-frame parity verified (%d/%d indices)\n' "${#LUCAS_INDICES[@]}" "${#LUCAS_INDICES[@]}"

step "8. Cross-engine TitanCert v1.2 attestation (lucas & pair, Pell, Binet 832b, Merkle 16M, Ed25519, CompareCerts)"
ED25519_PRIV="${TMP_DIR}/interop_ed25519.priv"
ED25519_PUB="${TMP_DIR}/interop_ed25519.pub"
printf '0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20\n' > "${ED25519_PRIV}"
chmod 600 "${ED25519_PRIV}"

CPU_LUCAS_BIN="${TMP_DIR}/crypto_cpu_l10000.lucc"
CPU_LUCAS_CERT="${TMP_DIR}/crypto_cpu_l10000.cert.json"
GPU_LUCAS_BIN="${TMP_DIR}/crypto_gpu_l10000.lucc"
GPU_LUCAS_CERT="${TMP_DIR}/crypto_gpu_l10000.cert.json"

"${FIBCALC_BIN}" -n 10000 -algo fast -sequence lucas -format bin -o "${CPU_LUCAS_BIN}" -cert-out "${CPU_LUCAS_CERT}" -merkle-chunk 16M -sign-key "${ED25519_PRIV}" >/dev/null
"${FIBTITAN_BIN}" calc 10000 --engine inproc --sequence lucas --format bin -o "${GPU_LUCAS_BIN}" --cert-out "${GPU_LUCAS_CERT}" --merkle-chunk 16M --sign-key "${ED25519_PRIV}" --json >/dev/null

cpu_lcert_raw="$(cat "${CPU_LUCAS_CERT}")"
gpu_lcert_raw="$(cat "${GPU_LUCAS_CERT}")"
cpu_lver="$(json_top_string "${cpu_lcert_raw}" "cert_version")"
gpu_lver="$(json_top_string "${gpu_lcert_raw}" "cert_version")"
cpu_lseq="$(json_top_string "${cpu_lcert_raw}" "sequence")"
gpu_lseq="$(json_top_string "${gpu_lcert_raw}" "sequence")"
cpu_lid="$(json_top_scalar "${cpu_lcert_raw}" "lucas_identity_ok")"
gpu_lid="$(json_top_scalar "${gpu_lcert_raw}" "lucas_identity_ok")"
cpu_lsha="$(json_top_string "${cpu_lcert_raw}" "lucc_sha256")"
gpu_lsha="$(json_top_string "${gpu_lcert_raw}" "lucc_sha256")"
cpu_lbnd="$(json_top_string "${cpu_lcert_raw}" "lucas_boundary_sha256")"
gpu_lbnd="$(json_top_string "${gpu_lcert_raw}" "lucas_boundary_sha256")"
cpu_lmrk="$(json_top_string "${cpu_lcert_raw}" "lucas_merkle_root_sha256")"
gpu_lmrk="$(json_top_string "${gpu_lcert_raw}" "lucas_merkle_root_sha256")"
ed_pub_hex="$(json_top_string "${cpu_lcert_raw}" "ed25519_pubkey")"
gpu_pub_hex="$(json_top_string "${gpu_lcert_raw}" "ed25519_pubkey")"

if [ "${cpu_lver}" != "titancert-v1.2" ] || [ "${gpu_lver}" != "titancert-v1.2" ] || [ "${cpu_lseq}" != "lucas" ] || [ "${gpu_lseq}" != "lucas" ] || [ "${cpu_lid}" != "true" ] || [ "${gpu_lid}" != "true" ]; then
    echo "FAIL: invalid TitanCert v1.2 lucas header metadata" >&2
    exit 1
fi
if [ "${cpu_lsha}" != "${gpu_lsha}" ] || [ "${cpu_lbnd}" != "${gpu_lbnd}" ] || [ "${#cpu_lmrk}" -ne 64 ] || [ "${cpu_lmrk}" != "${gpu_lmrk}" ] || [ "${#ed_pub_hex}" -ne 64 ] || [ "${ed_pub_hex}" != "${gpu_pub_hex}" ]; then
    echo "FAIL: TitanCert v1.2 lucas digest/merkle/pubkey mismatch between CPU and GPU" >&2
    exit 1
fi
printf '%s\n' "${ed_pub_hex}" > "${ED25519_PUB}"

gpu_ver_cpu_lcert="$("${FIBTITAN_BIN}" verify "${CPU_LUCAS_CERT}" --verify-pubkey "${ED25519_PUB}" --require-ed25519 --json)"
if [ "$(json_top_string "${gpu_ver_cpu_lcert}" "status")" != "CERT_CONSISTENT_NOT_E2E_PROOF" ] || [ "$(json_top_scalar "${gpu_ver_cpu_lcert}" "verified")" != "true" ] || [ "$(json_top_scalar "${gpu_ver_cpu_lcert}" "ed25519_verified")" != "true" ] || [ "$(json_top_scalar "${gpu_ver_cpu_lcert}" "lucas_identity_ok")" != "true" ]; then
    echo "FAIL: fibtitan verify CPU v1.2 lucas cert (Ed25519) failed" >&2
    exit 1
fi
cpu_ver_gpu_lcert="$("${FIBCALC_BIN}" -verify "${GPU_LUCAS_CERT}" -verify-pubkey "${ED25519_PUB}" -require-ed25519)"
if ! printf '%s\n' "${cpu_ver_gpu_lcert}" | grep -q "CERT_CONSISTENT_NOT_E2E_PROOF" || ! printf '%s\n' "${cpu_ver_gpu_lcert}" | grep -q "ed25519_verified=true"; then
    echo "FAIL: fibcalc -verify GPU v1.2 lucas cert (Ed25519) failed" >&2
    exit 1
fi
cmp_lucas_out="$("${FIBCALC_BIN}" -verify "${CPU_LUCAS_CERT}" -compare-cert "${GPU_LUCAS_CERT}" -verify-pubkey "${ED25519_PUB}" -require-ed25519)"
if ! printf '%s\n' "${cmp_lucas_out}" | grep -q "CERT_COMPARE: MATCH"; then
    echo "FAIL: fibcalc -compare-cert v1.2 lucas did not report MATCH" >&2
    exit 1
fi
gpu_ver_cpu_lucc_m="$("${FIBTITAN_BIN}" verify "${CPU_LUCAS_BIN}" --merkle-chunk 16M --merkle-root "${cpu_lmrk}" --json)"
if [ "$(json_top_string "${gpu_ver_cpu_lucc_m}" "status")" != "VERIFIED_END_TO_END" ] || [ "$(json_top_scalar "${gpu_ver_cpu_lucc_m}" "merkle_verified")" != "true" ]; then
    echo "FAIL: fibtitan verify CPU .lucc with Merkle root failed" >&2
    exit 1
fi
cpu_ver_gpu_lucc_m="$("${FIBCALC_BIN}" -verify "${GPU_LUCAS_BIN}" -merkle-chunk 16M -merkle-root "${cpu_lmrk}")"
if ! printf '%s\n' "${cpu_ver_gpu_lucc_m}" | grep -q "VERIFIED_END_TO_END"; then
    echo "FAIL: fibcalc -verify GPU .lucc with Merkle root failed" >&2
    exit 1
fi
echo "  TitanCert v1.2 lucas (Ed25519 + Merkle 16M + CompareCerts): MATCH"

CPU_PAIR_BIN="${TMP_DIR}/crypto_cpu_p10000.pair"
CPU_PAIR_CERT="${TMP_DIR}/crypto_cpu_p10000.cert.json"
GPU_PAIR_BIN="${TMP_DIR}/crypto_gpu_p10000.pair"
GPU_PAIR_CERT="${TMP_DIR}/crypto_gpu_p10000.cert.json"

"${FIBCALC_BIN}" -n 10000 -algo fast -sequence pair -format bin -o "${CPU_PAIR_BIN}" -cert-out "${CPU_PAIR_CERT}" -merkle-chunk 16M -sign-key "${ED25519_PRIV}" >/dev/null
"${FIBTITAN_BIN}" calc 10000 --engine inproc --sequence pair --format bin -o "${GPU_PAIR_BIN}" --cert-out "${GPU_PAIR_CERT}" --merkle-chunk 16M --sign-key "${ED25519_PRIV}" --json >/dev/null

cpu_pcert_raw="$(cat "${CPU_PAIR_CERT}")"
gpu_pcert_raw="$(cat "${GPU_PAIR_CERT}")"
if [ "$(json_top_string "${cpu_pcert_raw}" "cert_version")" != "titancert-v1.2" ] || [ "$(json_top_string "${cpu_pcert_raw}" "sequence")" != "pair" ] || [ "$(json_top_scalar "${cpu_pcert_raw}" "lucas_identity_ok")" != "true" ]; then
    echo "FAIL: invalid CPU TitanCert v1.2 pair metadata" >&2
    exit 1
fi
if [ "$(json_top_string "${cpu_pcert_raw}" "fibc_sha256")" != "$(json_top_string "${gpu_pcert_raw}" "fibc_sha256")" ] || [ "$(json_top_string "${cpu_pcert_raw}" "lucc_sha256")" != "$(json_top_string "${gpu_pcert_raw}" "lucc_sha256")" ] || [ "$(json_top_string "${cpu_pcert_raw}" "merkle_root_sha256")" != "$(json_top_string "${gpu_pcert_raw}" "merkle_root_sha256")" ] || [ "$(json_top_string "${cpu_pcert_raw}" "lucas_merkle_root_sha256")" != "$(json_top_string "${gpu_pcert_raw}" "lucas_merkle_root_sha256")" ]; then
    echo "FAIL: TitanCert v1.2 pair hash/merkle mismatch between CPU and GPU" >&2
    exit 1
fi

gpu_ver_cpu_pcert="$("${FIBTITAN_BIN}" verify "${CPU_PAIR_CERT}" --verify-pubkey "${ED25519_PUB}" --require-ed25519 --json)"
if [ "$(json_top_string "${gpu_ver_cpu_pcert}" "status")" != "CERT_CONSISTENT_NOT_E2E_PROOF" ] || [ "$(json_top_scalar "${gpu_ver_cpu_pcert}" "verified")" != "true" ] || [ "$(json_top_scalar "${gpu_ver_cpu_pcert}" "ed25519_verified")" != "true" ] || [ "$(json_top_scalar "${gpu_ver_cpu_pcert}" "lucas_identity_ok")" != "true" ]; then
    echo "FAIL: fibtitan verify CPU v1.2 pair cert (Ed25519) failed" >&2
    exit 1
fi
cpu_ver_gpu_pcert="$("${FIBCALC_BIN}" -verify "${GPU_PAIR_CERT}" -verify-pubkey "${ED25519_PUB}" -require-ed25519)"
if ! printf '%s\n' "${cpu_ver_gpu_pcert}" | grep -q "CERT_CONSISTENT_NOT_E2E_PROOF" || ! printf '%s\n' "${cpu_ver_gpu_pcert}" | grep -q "ed25519_verified=true"; then
    echo "FAIL: fibcalc -verify GPU v1.2 pair cert (Ed25519) failed" >&2
    exit 1
fi
cmp_pair_out="$("${FIBCALC_BIN}" -verify "${CPU_PAIR_CERT}" -compare-cert "${GPU_PAIR_CERT}" -verify-pubkey "${ED25519_PUB}" -require-ed25519)"
if ! printf '%s\n' "${cmp_pair_out}" | grep -q "CERT_COMPARE: MATCH"; then
    echo "FAIL: fibcalc -compare-cert v1.2 pair did not report MATCH" >&2
    exit 1
fi
cpu_ver_gpu_pair_cmp="$("${FIBCALC_BIN}" -verify "${GPU_PAIR_BIN}" -merkle-chunk 16M -compare-cert "${GPU_PAIR_CERT}")"
if ! printf '%s\n' "${cpu_ver_gpu_pair_cmp}" | grep -q "VERIFIED_END_TO_END" || ! printf '%s\n' "${cpu_ver_gpu_pair_cmp}" | grep -q "CERT_COMPARE: MATCH"; then
    echo "FAIL: fibcalc -verify GPU pair bi-frame -compare-cert failed" >&2
    exit 1
fi
echo "  TitanCert v1.2 pair (Ed25519 + Merkle 16M + CompareCerts + bi-frame): MATCH"
echo "OK: cross-engine TitanCert v1.2 (lucas & pair) verified"

step "9. PROTO-04 negative witnesses for LUCC v1 & TitanCert v1.2 (exit code 3)"
# 9a. Altered L(N) limb in .lucc -> exit 3 on both engines
TAMPERED_LUCC="${TMP_DIR}/tampered_l10000.lucc"
cp "${CPU_LUCAS_BIN}" "${TAMPERED_LUCC}"
last_byte_hex="$(tail -c 1 "${TAMPERED_LUCC}" | od -An -tx1 | tr -d ' \n')"
flipped_dec=$(( (0x${last_byte_hex}) ^ 1 ))
printf "\\$(printf '%03o' "${flipped_dec}")" | dd of="${TAMPERED_LUCC}" bs=1 seek=$(( $(wc -c < "${TAMPERED_LUCC}") - 1 )) count=1 conv=notrunc 2>/dev/null

set +e
"${FIBTITAN_BIN}" verify "${TAMPERED_LUCC}" --json >/dev/null 2>&1
rc_gpu_tamper=$?
"${FIBCALC_BIN}" -verify "${TAMPERED_LUCC}" >/dev/null 2>&1
rc_cpu_tamper=$?
set -e
if [ "${rc_gpu_tamper}" -ne 3 ] || [ "${rc_cpu_tamper}" -ne 3 ]; then
    echo "FAIL: tampered .lucc expected exit 3 on both engines, got gpu=${rc_gpu_tamper} cpu=${rc_cpu_tamper}" >&2
    exit 1
fi
echo "  negative witness 1 (altered L(10000) limb): rejected with exit 3 (CPU & GPU)"

# 9b. FIBC/LUCC magic confusion -> exit 3 on both engines
CONFUSED_AS_FIBC="${TMP_DIR}/lucc_as_fibc.bin"
CONFUSED_AS_LUCC="${TMP_DIR}/fibc_as_lucc.bin"
cp "${CPU_LUCAS_BIN}" "${CONFUSED_AS_FIBC}"
printf 'FIBC' | dd of="${CONFUSED_AS_FIBC}" bs=1 count=4 conv=notrunc 2>/dev/null
cp "${CPU_CRYPTO_FIBC}" "${CONFUSED_AS_LUCC}"
printf 'LUCC' | dd of="${CONFUSED_AS_LUCC}" bs=1 count=4 conv=notrunc 2>/dev/null

set +e
"${FIBTITAN_BIN}" verify "${CONFUSED_AS_FIBC}" --json >/dev/null 2>&1
rc_gpu_cf=$?
"${FIBCALC_BIN}" -verify "${CONFUSED_AS_FIBC}" >/dev/null 2>&1
rc_cpu_cf=$?
"${FIBTITAN_BIN}" verify "${CONFUSED_AS_LUCC}" --json >/dev/null 2>&1
rc_gpu_cl=$?
"${FIBCALC_BIN}" -verify "${CONFUSED_AS_LUCC}" >/dev/null 2>&1
rc_cpu_cl=$?
set -e
if [ "${rc_gpu_cf}" -ne 3 ] || [ "${rc_cpu_cf}" -ne 3 ] || [ "${rc_gpu_cl}" -ne 3 ] || [ "${rc_cpu_cl}" -ne 3 ]; then
    echo "FAIL: FIBC/LUCC magic confusion expected exit 3, got gpu_cf=${rc_gpu_cf} cpu_cf=${rc_cpu_cf} gpu_cl=${rc_gpu_cl} cpu_cl=${rc_cpu_cl}" >&2
    exit 1
fi
echo "  negative witness 2 (FIBC/LUCC magic confusion): rejected with exit 3 (CPU & GPU)"

# 9c. Cross-sequence CompareCerts (fib vs lucas at same N=10000) -> exit 3
set +e
"${FIBCALC_BIN}" -verify "${CPU_CRYPTO_CERT}" -compare-cert "${GPU_LUCAS_CERT}" >/dev/null 2>&1
rc_cross_seq=$?
set -e
if [ "${rc_cross_seq}" -ne 3 ]; then
    echo "FAIL: CompareCerts fib vs lucas expected exit 3, got ${rc_cross_seq}" >&2
    exit 1
fi
echo "  negative witness 3 (CompareCerts fib vs lucas): rejected with exit 3"
echo "OK: all 3 PROTO-04 Lucas/v1.2 negative witnesses verified"

echo ""
echo "================ interop summary ================"
printf 'single-frame FIBC v1:    PASS (%d indices)\n' "${#SINGLE_INDICES[@]}"
echo "multi-frame FIBC v1:     PASS (6 items)"
printf 'reverse SHA-256 parity:  PASS (%d indices)\n' "${#REVERSE_INDICES[@]}"
printf 'scientific parity:       PASS (%d cases)\n' "${sci_checked}"
echo "crypto attestation v1.1: PASS (TitanCert + Merkle + CompareCerts + exit-3 guard)"
printf 'LUCC v1 & pair parity:   PASS (%d indices)\n' "${#LUCAS_INDICES[@]}"
echo "crypto attestation v1.2: PASS (lucas & pair + Pell + Merkle + Ed25519 + CompareCerts)"
echo "PROTO-04 Lucas guards:   PASS (3/3 exit-3 negative witnesses)"
echo "================================================="
echo "Overall: PASS"
exit 0
