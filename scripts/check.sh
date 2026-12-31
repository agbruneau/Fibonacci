#!/usr/bin/env bash
# check.sh - Monorepo quality gate for Fib (Linux / WSL / macOS).
#
# Steps (stop at first failure):
#   1. Verify CPU, GPU, Colab, and Cockpit scripts/tools.env 4-way pin sync (GOLANGCI_LINT, GOVULNCHECK)
#   2. Verify relative Markdown links in root *.md files
#   3. Run scripts/verify_docs.go (7/7 + --self-test), scripts/verify_invariants.go, and formal/smt/gen_smt.go --check
#   4. Run CPU/scripts/check.sh
#   5. Run GPU/scripts/check.sh
#   6. Run Colab/scripts/check.sh (0 CU)
#   7. Run Cockpit/scripts/check.sh (0 CU; explicit PARTIAL status if --go-only on WSL2 without native Linux node >= 22 + pnpm)
#   8. Run scripts/test-interop.sh
#   9. Run formal/scripts/verify-formal.sh when pinned Z3/TLC tools are bootstrapped (or fail with --require-formal)
#
# --root-only: run only steps 1, 2, and 3 (monorepo root hygiene + verify_docs + gen_smt AST lock).
# --require-full: fail instead of degrading Cockpit/ to --go-only when native Node >= 22 + pnpm is absent.
# --require-formal: fail if pinned Z3/TLC tools are not bootstrapped.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

step() {
    printf '\n==> %s\n' "$1"
}

read_env_key() {
    local file="$1"
    local key="$2"
    awk -F= -v k="${key}" '
        $0 ~ "^[[:space:]]*" k "=" {
            sub(/^[[:space:]]*[^=]+=/, "", $0)
            sub(/[[:space:]]*$/, "", $0)
            print $0
            found = 1
            exit 0
        }
        END { if (!found) exit 1 }
    ' "${file}"
}

check_tools_env_sync() {
    step "1. tools.env synchronization (CPU vs GPU vs Colab vs Cockpit)"
    local cpu_env="${REPO_ROOT}/CPU/scripts/tools.env"
    local gpu_env="${REPO_ROOT}/GPU/scripts/tools.env"
    local colab_env="${REPO_ROOT}/Colab/scripts/tools.env"
    local cockpit_env="${REPO_ROOT}/Cockpit/scripts/tools.env"
    if [ ! -f "${cpu_env}" ] || [ ! -f "${gpu_env}" ] || [ ! -f "${colab_env}" ] || [ ! -f "${cockpit_env}" ]; then
        echo "FAIL: missing CPU, GPU, Colab, or Cockpit scripts/tools.env" >&2
        exit 1
    fi

    local key cpu_val gpu_val colab_val cockpit_val
    for key in GOLANGCI_LINT GOVULNCHECK; do
        cpu_val="$(read_env_key "${cpu_env}" "${key}")" || {
            echo "FAIL: ${key} missing from CPU/scripts/tools.env" >&2
            exit 1
        }
        gpu_val="$(read_env_key "${gpu_env}" "${key}")" || {
            echo "FAIL: ${key} missing from GPU/scripts/tools.env" >&2
            exit 1
        }
        colab_val="$(read_env_key "${colab_env}" "${key}")" || {
            echo "FAIL: ${key} missing from Colab/scripts/tools.env" >&2
            exit 1
        }
        cockpit_val="$(read_env_key "${cockpit_env}" "${key}")" || {
            echo "FAIL: ${key} missing from Cockpit/scripts/tools.env" >&2
            exit 1
        }
        if [ "${cpu_val}" != "${gpu_val}" ] || [ "${cpu_val}" != "${colab_val}" ] || [ "${cpu_val}" != "${cockpit_val}" ]; then
            echo "FAIL: ${key} mismatch: CPU='${cpu_val}' vs GPU='${gpu_val}' vs Colab='${colab_val}' vs Cockpit='${cockpit_val}'" >&2
            exit 1
        fi
        printf '  %s = %s\n' "${key}" "${cpu_val}"
    done
    echo "OK: tools.env pins synchronized (4-way: CPU, GPU, Colab, Cockpit)"
}

check_root_markdown_links() {
    step "2. root Markdown relative links"
    local md_file line trimmed rest full target decoded_target rem resolved
    local in_fence=0 line_no=0 checked=0 broken=0 md_count=0
    local link_re='\]\(([^)#[:space:]]+)(#[^)[:space:]]*)?\)'

    shopt -s nullglob
    for md_file in "${REPO_ROOT}"/*.md; do
        md_count=$((md_count + 1))
        in_fence=0
        line_no=0
        while IFS= read -r line || [ -n "${line}" ]; do
            line_no=$((line_no + 1))
            trimmed="${line#"${line%%[![:space:]]*}"}"
            case "${trimmed}" in
                '```'*|'~~~'*)
                    if [ "${in_fence}" -eq 0 ]; then in_fence=1; else in_fence=0; fi
                    continue
                    ;;
            esac
            if [ "${in_fence}" -eq 1 ]; then
                continue
            fi
            rest="${line}"
            while [[ "${rest}" =~ ${link_re} ]]; do
                target="${BASH_REMATCH[1]}"
                full="${BASH_REMATCH[0]}"
                rest="${rest#*"${full}"}"
                case "${target}" in
                    http://*|https://*|mailto:*|\#*) continue ;;
                esac
                checked=$((checked + 1))
                decoded_target=""
                rem="${target}"
                while [[ "${rem}" =~ ^([^%]*)%([0-9A-Fa-f]{2})(.*)$ ]]; do
                    decoded_target+="${BASH_REMATCH[1]}$(printf "\\x${BASH_REMATCH[2]}")"
                    rem="${BASH_REMATCH[3]}"
                done
                decoded_target+="${rem}"
                resolved="${REPO_ROOT}/${decoded_target}"
                if [ ! -e "${resolved}" ]; then
                    printf 'FAIL: %s:%d broken relative Markdown link %s\n' "$(basename "${md_file}")" "${line_no}" "${target}" >&2
                    broken=$((broken + 1))
                fi
            done
        done < "${md_file}"
    done
    shopt -u nullglob

    if [ "${md_count}" -eq 0 ]; then
        echo "FAIL: no root *.md files found in ${REPO_ROOT}" >&2
        exit 1
    fi
    if [ "${checked}" -eq 0 ]; then
        echo "FAIL: no relative Markdown links found in root *.md files" >&2
        exit 1
    fi
    if [ "${broken}" -ne 0 ]; then
        echo "FAIL: ${broken} broken relative Markdown link(s) in root *.md" >&2
        exit 1
    fi
    printf 'OK: root Markdown links (%d relative links verified)\n' "${checked}"
}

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
    if [ -z "${best_bin}" ]; then
        echo "FAIL: Go >= 1.26 toolchain not found on PATH or under ${gopath_val}/pkg/mod/golang.org" >&2
        exit 1
    fi
    export PATH="$(dirname "${best_bin}"):${PATH}"
}

check_verify_docs() {
    step "3. verify_docs (7/7 + --self-test), verify_invariants, and formal/smt/gen_smt.go --check"
    ensure_go_toolchain
    GOTOOLCHAIN=local go run "${REPO_ROOT}/scripts/verify_docs.go"
    GOTOOLCHAIN=local go run "${REPO_ROOT}/scripts/verify_docs.go" --self-test
    GOTOOLCHAIN=local go run "${REPO_ROOT}/scripts/verify_invariants.go" --module all
    GOTOOLCHAIN=local go run "${REPO_ROOT}/scripts/verify_invariants.go" --module all --self-test
    GOTOOLCHAIN=local go run "${REPO_ROOT}/formal/smt/gen_smt.go" --check
}

ROOT_ONLY=0
REQUIRE_FULL=0
REQUIRE_FORMAL=0
for arg in "$@"; do
    case "${arg}" in
        --root-only) ROOT_ONLY=1 ;;
        --require-full) REQUIRE_FULL=1 ;;
        --require-formal) REQUIRE_FORMAL=1 ;;
        *)
            echo "FAIL: unknown flag ${arg} (supported: --root-only, --require-full, --require-formal)" >&2
            exit 2
            ;;
    esac
done

check_tools_env_sync
check_root_markdown_links
check_verify_docs

if [ "${ROOT_ONLY}" -eq 1 ]; then
    echo ""
    echo "Overall: PASS (root-only)"
    exit 0
fi

COCKPIT_GATE_MODE="full"
FORMAL_GATE_STATUS="SKIP (tools not bootstrapped)"

run_cockpit_gate() {
    local check_path="${HOME}/.local/bin:${PATH}"
    local node_bin pnpm_bin node_major has_native_web=0
    node_bin="$(PATH="${check_path}" command -v node 2>/dev/null || true)"
    pnpm_bin="$(PATH="${check_path}" command -v pnpm 2>/dev/null || true)"

    if [ -n "${node_bin}" ] && [ -n "${pnpm_bin}" ]; then
        case "${node_bin}" in
            /mnt/*) ;;
            *)
                case "${pnpm_bin}" in
                    /mnt/*) ;;
                    *)
                        node_major="$(PATH="${check_path}" node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
                        if [ "${node_major}" -ge 22 ] 2>/dev/null; then
                            has_native_web=1
                        fi
                        ;;
                esac
                ;;
        esac
    fi

    if [ "${has_native_web}" -eq 1 ]; then
        step "7. Cockpit/scripts/check.sh (0 CU, full Go + web + E2E)"
        COCKPIT_GATE_MODE="full"
        bash "${REPO_ROOT}/Cockpit/scripts/check.sh"
    elif [ "${REQUIRE_FULL}" -eq 1 ]; then
        echo "FAIL: --require-full specified but native Linux node >= 22 + pnpm not found (node=${node_bin:-none}, pnpm=${pnpm_bin:-none})" >&2
        exit 1
    else
        step "7. Cockpit/scripts/check.sh --go-only (0 CU, PARTIAL: frontend & E2E skipped)"
        echo "WARN: native Linux node >= 22 and non-/mnt/* pnpm not found (node=${node_bin:-none}, pnpm=${pnpm_bin:-none}); Cockpit frontend (tsc/eslint/vitest/embed_web/Playwright E2E) SKIPPED. Run Cockpit/scripts/check.ps1 on Windows 11 or install native Linux Node >= 22 + pnpm." >&2
        COCKPIT_GATE_MODE="PARTIAL (--go-only, web+E2E skipped)"
        bash "${REPO_ROOT}/Cockpit/scripts/check.sh" --go-only
    fi
}

step "4. CPU/scripts/check.sh"
bash "${REPO_ROOT}/CPU/scripts/check.sh"

step "5. GPU/scripts/check.sh"
bash "${REPO_ROOT}/GPU/scripts/check.sh"

step "6. Colab/scripts/check.sh (0 CU)"
bash "${REPO_ROOT}/Colab/scripts/check.sh"

run_cockpit_gate

step "8. scripts/test-interop.sh"
bash "${REPO_ROOT}/scripts/test-interop.sh"

if [ -x "${HOME}/.cache/fib-formal-tools/z3/bin/z3" ] && [ -f "${HOME}/.cache/fib-formal-tools/tla2tools.jar" ] && command -v java >/dev/null 2>&1; then
    step "9. formal/scripts/verify-formal.sh (Z3 + PBT + TLA+)"
    bash "${REPO_ROOT}/formal/scripts/verify-formal.sh"
    FORMAL_GATE_STATUS="PASS"
elif [ "${REQUIRE_FORMAL}" -eq 1 ]; then
    echo "FAIL: --require-formal set but Z3/tla2tools.jar/java not bootstrapped. Run: bash formal/scripts/bootstrap.sh" >&2
    exit 1
else
    step "9. formal/scripts/verify-formal.sh (SKIPPED - Z3/TLC not bootstrapped)"
    echo "WARN: formal SMT/TLC gate skipped; run bash formal/scripts/bootstrap.sh to enable full formal gating." >&2
fi

echo ""
echo "================ monorepo summary ================"
echo "tools.env sync (4-way):  PASS"
echo "root markdown links:     PASS"
echo "verify_docs + self-test: PASS"
echo "verify_invariants:       PASS"
echo "gen_smt AST lock:        PASS"
echo "CPU/ gate:               PASS"
echo "GPU/ gate:               PASS"
echo "Colab/ gate (0 CU):      PASS"
echo "Cockpit/ gate (0 CU):    ${COCKPIT_GATE_MODE}"
echo "FIBC v1 & sci interop:   PASS"
echo "formal gate (Z3/TLC):    ${FORMAL_GATE_STATUS}"
echo "=================================================="
if [ "${COCKPIT_GATE_MODE}" = "full" ] && [ "${FORMAL_GATE_STATUS}" = "PASS" ]; then
    echo "Overall: PASS"
else
    echo "Overall: PASS (PARTIAL: cockpit=${COCKPIT_GATE_MODE}, formal=${FORMAL_GATE_STATUS})"
fi
exit 0
