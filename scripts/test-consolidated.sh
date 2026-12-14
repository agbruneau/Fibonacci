#!/usr/bin/env bash
# test-consolidated.sh - Lance la suite de tests consolidée du monorepo Fibonacci (Linux / WSL2).
# Garantie stricte 0 CU : exécution 100 % locale, aucun appel Google Colab.

set -euo pipefail

TIER="standard"
PACKAGE="./..."
SHORT_FLAG=0
NO_BUILD=0
REPORT_PATH=""
FILTER=""

usage() {
    cat <<'EOF'
Usage: test-consolidated.sh [OPTIONS]

Exécute la suite de tests consolidée (tests/) pour FibCPU, FibPolyglotte, FibGPU et FibCPUGPU.
Garantie stricte 0 CU : 100 % local, aucun appel Google Colab.

Options :
  --tier <standard|high|extreme|ultra>  Palier hautes valeurs (défaut : standard)
  --package <pkg>                 Paquet Go dans tests/ (défaut : ./...)
  --short                         Passe -short à go test
  --no-build                      Définit FIB_AUTO_BUILD=0 (réutilise les binaires existants)
  --report <path>                 Chemin du rapport optionnel (FIB_REPORT_PATH)
  --filter <regex>                Filtre transmis à go test -run
  -h, --help                      Affiche cette aide
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --tier)
            [ "$#" -ge 2 ] || { echo "ERREUR : --tier exige une valeur." >&2; exit 2; }
            TIER="$2"
            shift 2
            ;;
        --tier=*)
            TIER="${1#--tier=}"
            shift
            ;;
        --package)
            [ "$#" -ge 2 ] || { echo "ERREUR : --package exige une valeur." >&2; exit 2; }
            PACKAGE="$2"
            shift 2
            ;;
        --package=*)
            PACKAGE="${1#--package=}"
            shift
            ;;
        --short)
            SHORT_FLAG=1
            shift
            ;;
        --no-build)
            NO_BUILD=1
            shift
            ;;
        --report)
            [ "$#" -ge 2 ] || { echo "ERREUR : --report exige un chemin." >&2; exit 2; }
            REPORT_PATH="$2"
            shift 2
            ;;
        --report=*)
            REPORT_PATH="${1#--report=}"
            shift
            ;;
        --filter)
            [ "$#" -ge 2 ] || { echo "ERREUR : --filter exige une expression régulière." >&2; exit 2; }
            FILTER="$2"
            shift 2
            ;;
        --filter=*)
            FILTER="${1#--filter=}"
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            echo "ERREUR : option inconnue : $1" >&2
            usage >&2
            exit 2
            ;;
    esac
done

case "${TIER}" in
    standard) TIMEOUT="5m" ;;
    high)     TIMEOUT="15m" ;;
    extreme)  TIMEOUT="30m" ;;
    ultra)    TIMEOUT="45m" ;;
    *)
        echo "ERREUR : palier invalide '${TIER}' (attendu : standard, high, extreme ou ultra)." >&2
        exit 2
        ;;
esac

CALLER_PWD="$(pwd)"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
TESTS_DIR="${REPO_ROOT}/tests"

if [ ! -f "${TESTS_DIR}/go.mod" ]; then
    echo "ERREUR : module Go introuvable dans ${TESTS_DIR} (go.mod absent)." >&2
    exit 1
fi

export PATH="${HOME}/.local/bin:${PATH}"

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

    if command -v go >/dev/null 2>&1; then
        local cur_ver
        cur_ver="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)"
        if go_minor_ge_26 "${cur_ver}"; then
            return 0
        fi
    fi

    local gopath_val best_bin="" best_ver="" candidate cand_ver
    gopath_val="$(GOTOOLCHAIN=local go env GOPATH 2>/dev/null || echo "${HOME}/go")"
    shopt -s nullglob
    for candidate in \
        "/usr/local/go/bin/go" \
        "${HOME}/sdk"/go1.*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go1.27*/bin/go \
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

    echo "ERREUR : Go 1.26+ introuvable (PATH, /usr/local/go, ~/sdk ou cache toolchain ~/go/pkg/mod)." >&2
    exit 1
}

ensure_go_toolchain

export FIB_TEST_TIER="${TIER}"
if [ "${NO_BUILD}" -eq 1 ]; then
    export FIB_AUTO_BUILD="0"
elif [ -z "${FIB_AUTO_BUILD:-}" ]; then
    export FIB_AUTO_BUILD="1"
fi

if [ -n "${REPORT_PATH}" ]; then
    case "${REPORT_PATH}" in
        /*) export FIB_REPORT_PATH="${REPORT_PATH}" ;;
        *)  export FIB_REPORT_PATH="${CALLER_PWD}/${REPORT_PATH}" ;;
    esac
fi

GO_VERSION="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || go version)"
REPORT_DISPLAY="${FIB_REPORT_PATH:-(désactivé)}"
FILTER_DISPLAY="${FILTER:-(aucun)}"
SHORT_DISPLAY="non"
if [ "${SHORT_FLAG}" -eq 1 ]; then
    SHORT_DISPLAY="oui (-short)"
fi

printf '%s\n' '========================================================================'
printf ' Suite de tests consolidée Fibonacci (FibCPU / FibPolyglotte / FibGPU / FibCPUGPU)\n'
printf '%s\n' '------------------------------------------------------------------------'
printf ' Garantie 0 CU   : exécution 100 %% locale (aucun appel Google Colab)\n'
printf ' Palier (tier)   : %s (timeout %s)\n' "${TIER}" "${TIMEOUT}"
printf ' Go              : %s\n' "${GO_VERSION}"
printf ' Paquet          : %s | Short : %s | Filtre : %s\n' "${PACKAGE}" "${SHORT_DISPLAY}" "${FILTER_DISPLAY}"
printf ' FIB_TEST_TIER   : %s\n' "${FIB_TEST_TIER}"
printf ' FIB_AUTO_BUILD  : %s\n' "${FIB_AUTO_BUILD}"
printf ' FIB_REPORT_PATH : %s\n' "${REPORT_DISPLAY}"
printf '%s\n' '========================================================================'

GO_ARGS=(test -v -count=1 -timeout "${TIMEOUT}")
if [ "${SHORT_FLAG}" -eq 1 ]; then
    GO_ARGS+=(-short)
fi
if [ -n "${FILTER}" ]; then
    GO_ARGS+=(-run "${FILTER}")
fi
GO_ARGS+=("${PACKAGE}")

cd "${TESTS_DIR}"
set +e
go "${GO_ARGS[@]}"
rc=$?
set -e
exit "${rc}"
