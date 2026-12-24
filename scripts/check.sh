#!/usr/bin/env bash
# check.sh - Monorepo quality gate for Fib (Linux / WSL / macOS).
#
# Steps (stop at first failure):
#   1. Verify CPU, GPU, Colab, and Cockpit scripts/tools.env 4-way pin sync (GOLANGCI_LINT, GOVULNCHECK)
#   2. Verify relative Markdown links in root *.md files
#   3. Run CPU/scripts/check.sh
#   4. Run GPU/scripts/check.sh
#   5. Run Colab/scripts/check.sh (0 CU)
#   6. Run Cockpit/scripts/check.sh (0 CU; --go-only on WSL2 without native Linux node >= 22 + pnpm)
#   7. Run scripts/test-interop.sh
#
# --root-only: run only steps 1 and 2 (monorepo root hygiene checks).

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
    local md_file line trimmed rest full target resolved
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
                resolved="${REPO_ROOT}/${target}"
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

check_tools_env_sync
check_root_markdown_links

if [ "${1:-}" = "--root-only" ]; then
    echo ""
    echo "Overall: PASS (root-only)"
    exit 0
fi

COCKPIT_GATE_MODE="full"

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
        step "6. Cockpit/scripts/check.sh (0 CU, full Go + web + E2E)"
        COCKPIT_GATE_MODE="full"
        bash "${REPO_ROOT}/Cockpit/scripts/check.sh"
    else
        step "6. Cockpit/scripts/check.sh --go-only (0 CU, WSL2/local without native Linux node >= 22 + pnpm)"
        echo "INFO: native Linux node >= 22 and non-/mnt/* pnpm not found (node=${node_bin:-none}, pnpm=${pnpm_bin:-none}); running Cockpit/ Go + py_compile gate (--go-only). Run Cockpit/scripts/check.ps1 on Windows 11 for the full frontend + Playwright E2E gate."
        COCKPIT_GATE_MODE="--go-only"
        bash "${REPO_ROOT}/Cockpit/scripts/check.sh" --go-only
    fi
}

step "3. CPU/scripts/check.sh"
bash "${REPO_ROOT}/CPU/scripts/check.sh"

step "4. GPU/scripts/check.sh"
bash "${REPO_ROOT}/GPU/scripts/check.sh"

step "5. Colab/scripts/check.sh (0 CU)"
bash "${REPO_ROOT}/Colab/scripts/check.sh"

run_cockpit_gate

step "7. scripts/test-interop.sh"
bash "${REPO_ROOT}/scripts/test-interop.sh"

echo ""
echo "================ monorepo summary ================"
echo "tools.env sync (4-way):  PASS"
echo "root markdown links:     PASS"
echo "CPU/ gate:               PASS"
echo "GPU/ gate:               PASS"
echo "Colab/ gate (0 CU):      PASS"
echo "Cockpit/ gate (0 CU):    PASS (${COCKPIT_GATE_MODE})"
echo "FIBC v1 & sci interop:   PASS"
echo "=================================================="
echo "Overall: PASS"
exit 0
