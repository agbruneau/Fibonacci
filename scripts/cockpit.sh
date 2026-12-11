#!/usr/bin/env bash
# cockpit.sh - Compile (si nécessaire) et lance le Cockpit Web Fibonacci sur 127.0.0.1 (Linux / WSL2 / macOS).
# Garantie stricte 0 CU par défaut : écoute exclusive sur boucle locale 127.0.0.1.

set -euo pipefail

PORT=8765
NO_OPEN=0
DEV_MODE=0
DEV_ORIGIN="http://127.0.0.1:5173"
STORE_KIND="jsonl"
DATA_DIR=""
BUILD_ONLY=0
REBUILD=0

usage() {
    cat <<'EOF'
Usage: cockpit.sh [OPTIONS]

Compile (si nécessaire) et lance le Cockpit Web Fibonacci (127.0.0.1, 0 CU par défaut).

Options :
  --port <N>             Port local 127.0.0.1 (défaut : 8765, 0 = port éphémère)
  --no-open              Ne pas ouvrir automatiquement le navigateur
  --dev                  Active le mode dev Vite (--dev + --dev-origin)
  --dev-origin <url>     Origine Vite autorisée en mode --dev (défaut : http://127.0.0.1:5173)
  --store <jsonl|sqlite> Backend de persistance (défaut : jsonl)
  --data-dir <path>      Répertoire de données personnalisé (.cockpit-data par défaut)
  --build                Compile l'UI et le binaire Go puis quitte sans lancer le serveur
  --rebuild              Force la recompilation complète de l'UI et du binaire Go
  -h, --help             Affiche cette aide
EOF
}

while [ "$#" -gt 0 ]; do
    case "$1" in
        --port)
            [ "$#" -ge 2 ] || { echo "ERREUR : --port exige un entier." >&2; exit 2; }
            PORT="$2"
            shift 2
            ;;
        --port=*)
            PORT="${1#--port=}"
            shift
            ;;
        --no-open)
            NO_OPEN=1
            shift
            ;;
        --dev)
            DEV_MODE=1
            shift
            ;;
        --dev-origin)
            [ "$#" -ge 2 ] || { echo "ERREUR : --dev-origin exige une URL." >&2; exit 2; }
            DEV_ORIGIN="$2"
            shift 2
            ;;
        --dev-origin=*)
            DEV_ORIGIN="${1#--dev-origin=}"
            shift
            ;;
        --store)
            [ "$#" -ge 2 ] || { echo "ERREUR : --store exige jsonl ou sqlite." >&2; exit 2; }
            STORE_KIND="$2"
            shift 2
            ;;
        --store=*)
            STORE_KIND="${1#--store=}"
            shift
            ;;
        --data-dir)
            [ "$#" -ge 2 ] || { echo "ERREUR : --data-dir exige un chemin." >&2; exit 2; }
            DATA_DIR="$2"
            shift 2
            ;;
        --data-dir=*)
            DATA_DIR="${1#--data-dir=}"
            shift
            ;;
        --build)
            BUILD_ONLY=1
            shift
            ;;
        --rebuild)
            REBUILD=1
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

case "${STORE_KIND}" in
    jsonl|sqlite) ;;
    *)
        echo "ERREUR : --store invalide '${STORE_KIND}' (attendu : jsonl ou sqlite)." >&2
        exit 2
        ;;
esac

if ! [[ "${PORT}" =~ ^[0-9]+$ ]] || [ "${PORT}" -lt 0 ] || [ "${PORT}" -gt 65535 ]; then
    echo "ERREUR : --port doit être dans [0, 65535], reçu '${PORT}'." >&2
    exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
COCKPIT_DIR="${REPO_ROOT}/cockpit"
WEB_DIR="${COCKPIT_DIR}/web"
DIST_INDEX="${WEB_DIR}/dist/index.html"
BUILD_DIR="${COCKPIT_DIR}/build"
BIN_PATH="${BUILD_DIR}/cockpit"

if [ ! -f "${COCKPIT_DIR}/go.mod" ]; then
    echo "ERREUR : module Go introuvable dans ${COCKPIT_DIR} (go.mod absent)." >&2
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
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go1.*.linux-*/bin/go \
        "${gopath_val}/pkg/mod/golang.org"/toolchain@v0.0.1-go1.*.darwin-*/bin/go; do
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

GO_VERSION="$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || go version)"

# Étape 1 : Build UI frontend (cockpit/web/dist/index.html) si absent, périmé ou --rebuild.
NEED_UI_BUILD=0
if [ "${DEV_MODE}" -eq 0 ]; then
    if [ "${REBUILD}" -eq 1 ] || [ ! -f "${DIST_INDEX}" ]; then
        NEED_UI_BUILD=1
    elif [ -d "${WEB_DIR}/src" ] && [ -n "$(find "${WEB_DIR}/src" -type f -newer "${DIST_INDEX}" 2>/dev/null | head -n1)" ]; then
        NEED_UI_BUILD=1
    else
        for ui_cfg in "${WEB_DIR}/index.html" "${WEB_DIR}/package.json" "${WEB_DIR}/vite.config.ts"; do
            if [ -f "${ui_cfg}" ] && [ "${ui_cfg}" -nt "${DIST_INDEX}" ]; then
                NEED_UI_BUILD=1
                break
            fi
        done
    fi
fi

if [ "${NEED_UI_BUILD}" -eq 1 ]; then
    if ! command -v npm >/dev/null 2>&1; then
        echo "ERREUR : 'npm' introuvable dans PATH (requis pour compiler cockpit/web)." >&2
        exit 1
    fi
    printf '[cockpit] Compilation de l'\''interface Web dans %s ...\n' "${WEB_DIR}"
    (
        cd "${WEB_DIR}"
        if [ ! -d "node_modules" ]; then
            npm install
        fi
        npm run build
    )
fi

# Étape 2 : Build binaire Go avec -tags embed_ui -trimpath.
NEED_GO_BUILD=0
if [ "${REBUILD}" -eq 1 ] || [ "${BUILD_ONLY}" -eq 1 ] || [ ! -x "${BIN_PATH}" ]; then
    NEED_GO_BUILD=1
elif [ -n "$(find "${COCKPIT_DIR}" -path "${WEB_DIR}/node_modules" -prune -o -name '*.go' -newer "${BIN_PATH}" -print 2>/dev/null | head -n1)" ]; then
    NEED_GO_BUILD=1
elif [ -f "${DIST_INDEX}" ] && [ "${DIST_INDEX}" -nt "${BIN_PATH}" ]; then
    NEED_GO_BUILD=1
fi

if [ "${NEED_GO_BUILD}" -eq 1 ]; then
    mkdir -p "${BUILD_DIR}"
    COCKPIT_VERSION="$(git -C "${REPO_ROOT}" describe --tags --always --dirty 2>/dev/null || echo "dev")"
    COCKPIT_COMMIT="$(git -C "${REPO_ROOT}" rev-parse --short HEAD 2>/dev/null || echo "unknown")"
    BUILD_ARGS=(build -trimpath -ldflags "-s -w -X main.Version=${COCKPIT_VERSION} -X main.Commit=${COCKPIT_COMMIT}" -o "${BIN_PATH}")
    if [ "${DEV_MODE}" -eq 0 ] || [ -f "${DIST_INDEX}" ]; then
        BUILD_ARGS+=(-tags embed_ui)
    fi
    BUILD_ARGS+=(./cmd/cockpit)
    printf '[cockpit] Compilation de %s (%s) ...\n' "${BIN_PATH}" "${GO_VERSION}"
    (
        cd "${COCKPIT_DIR}"
        go "${BUILD_ARGS[@]}"
    )
fi

if [ "${BUILD_ONLY}" -eq 1 ]; then
    printf '[cockpit] Compilation terminée : %s\n' "${BIN_PATH}"
    exit 0
fi

# Étape 3 : Lancement strictement local (127.0.0.1, 0 CU par défaut).
RUN_ARGS=(--port "${PORT}" --root "${REPO_ROOT}" --store "${STORE_KIND}")
if [ "${NO_OPEN}" -eq 1 ]; then
    RUN_ARGS+=(--no-open)
fi
if [ "${DEV_MODE}" -eq 1 ]; then
    RUN_ARGS+=(--dev --dev-origin "${DEV_ORIGIN}")
fi
if [ -n "${DATA_DIR}" ]; then
    RUN_ARGS+=(--data-dir "${DATA_DIR}")
fi

printf '%s\n' '========================================================================'
printf ' Fibonacci Web Cockpit (127.0.0.1:%s | 0 CU par défaut | store=%s)\n' "${PORT}" "${STORE_KIND}"
printf '%s\n' '========================================================================'

cd "${REPO_ROOT}"
exec "${BIN_PATH}" "${RUN_ARGS[@]}"
