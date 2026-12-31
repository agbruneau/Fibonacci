#!/usr/bin/env bash
# test-wasm-verifier.sh - Build GPU/cmd/titancert-wasm into GPU/build/verifier/,
# run GOOS=js GOARCH=wasm go vet, typecheck GPU/web/verifier/ via tsc --checkJs,
# and run offline Playwright E2E tests (0 CU / 0 USD, D-08 zero residual).

set -euo pipefail

export GOTOOLCHAIN=local

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

tmp_dir="$(mktemp -d)"
cleanup() {
    rm -rf "${tmp_dir:-}"
}
trap cleanup EXIT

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
    local cur_ver="" cur_bin="" best_bin="" best_ver=""
    if command -v go >/dev/null 2>&1; then
        cur_bin="$(command -v go)"
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_minor_ge_26 "${cur_ver}"; then
            best_bin="${cur_bin}"
            best_ver="${cur_ver}"
        fi
    fi
    local gopath_val candidate cand_ver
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
        return 0
    fi
    echo "FAIL: Go >= 1.26 required."
    exit 1
}

ensure_go_toolchain

echo "==> 1. GOOS=js GOARCH=wasm go vet & build GPU/build/verifier/"
(
    cd "${REPO_ROOT}/GPU"
    GOOS=js GOARCH=wasm go vet ./cmd/titancert-wasm
    mkdir -p build/verifier
    GOOS=js GOARCH=wasm go build -trimpath -buildvcs=false -ldflags="-s -w" \
        -o build/verifier/titancert.wasm ./cmd/titancert-wasm
    goroot="$(go env GOROOT)"
    if [ -f "${goroot}/lib/wasm/wasm_exec.js" ]; then
        cp "${goroot}/lib/wasm/wasm_exec.js" build/verifier/wasm_exec.js
    elif [ -f "${goroot}/misc/wasm/wasm_exec.js" ]; then
        cp "${goroot}/misc/wasm/wasm_exec.js" build/verifier/wasm_exec.js
    else
        echo "FAIL: wasm_exec.js not found under ${goroot}"
        exit 1
    fi
    cp web/verifier/* build/verifier/
)

wasm_path="${REPO_ROOT}/GPU/build/verifier/titancert.wasm"
raw_bytes="$(wc -c < "${wasm_path}" | tr -d ' ')"
gzip_bytes="$(gzip -c -9 "${wasm_path}" | wc -c | tr -d ' ')"
echo "OK: titancert.wasm built (raw=${raw_bytes} B, gzip=${gzip_bytes} B)"

echo "==> 2. Verify zero package.json in GPU/"
if find "${REPO_ROOT}/GPU" -name 'package.json' | grep -q .; then
    echo "FAIL: package.json is forbidden under GPU/"
    exit 1
fi
echo "OK: 0 package.json in GPU/"

E2E_DIR="${REPO_ROOT}/scripts/wasm-verifier-e2e"
TSC_BIN="${E2E_DIR}/node_modules/.bin/tsc"
PW_BIN="${E2E_DIR}/node_modules/.bin/playwright"
if [ ! -x "${TSC_BIN}" ] || [ ! -x "${PW_BIN}" ]; then
    if command -v pnpm >/dev/null 2>&1 && [ -f "${E2E_DIR}/pnpm-lock.yaml" ]; then
        echo "==> 2b. Installing standalone scripts/wasm-verifier-e2e devDependencies (decoupled from Cockpit/web)"
        pnpm --dir "${E2E_DIR}" install --frozen-lockfile
    fi
fi
if [ ! -x "${TSC_BIN}" ] || [ ! -x "${PW_BIN}" ]; then
    TSC_BIN="${REPO_ROOT}/Cockpit/web/node_modules/.bin/tsc"
    PW_BIN="${REPO_ROOT}/Cockpit/web/node_modules/.bin/playwright"
fi
if [ ! -x "${TSC_BIN}" ] || [ ! -x "${PW_BIN}" ]; then
    echo "FAIL: missing tsc or playwright (run: pnpm --dir scripts/wasm-verifier-e2e install --frozen-lockfile)"
    exit 1
fi

echo "==> 3. tsc --noEmit --checkJs on GPU/web/verifier/"
"${TSC_BIN}" --noEmit -p "${REPO_ROOT}/scripts/wasm-verifier-e2e/tsconfig.json"
echo "OK: tsc --checkJs (0 errors)"

echo "==> 4. Compile temporary host fibcalc & fibtitan for real cert E2E fixtures"
(cd "${REPO_ROOT}/CPU" && go build -o "${tmp_dir}/fibcalc" ./cmd/fibcalc)
(cd "${REPO_ROOT}/GPU" && go build -o "${tmp_dir}/fibtitan" ./cmd/fibtitan)
echo "OK: temporary host binaries compiled in ${tmp_dir}"

echo "==> 5. Playwright offline E2E suite (0 external requests, 0 console errors)"
WASM_VERIFIER_FIBTITAN="${tmp_dir}/fibtitan" \
WASM_VERIFIER_FIBCALC="${tmp_dir}/fibcalc" \
"${PW_BIN}" test --config "${REPO_ROOT}/scripts/wasm-verifier-e2e/playwright.config.mjs"

echo "Overall: PASS (wasm-verifier, raw=${raw_bytes} B, gzip=${gzip_bytes} B, 0 CU / 0 USD)"
