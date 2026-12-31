#!/usr/bin/env bash
# verify-formal.sh - Unified formal verification gate (< 60s, 0 CU / 0 USD).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FORMAL_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${FORMAL_DIR}/.." && pwd)"

CACHE_ROOT="${HOME}/.cache/fib-formal-tools"
Z3_BIN="${CACHE_ROOT}/z3/bin/z3"
TLA_JAR="${CACHE_ROOT}/tla2tools.jar"

if [[ ! -x "${Z3_BIN}" ]]; then
    echo "FAIL: missing Z3 binary at ${Z3_BIN}. Run: bash formal/scripts/bootstrap.sh" >&2
    exit 1
fi
if [[ ! -f "${TLA_JAR}" ]]; then
    echo "FAIL: missing tla2tools.jar at ${TLA_JAR}. Run: bash formal/scripts/bootstrap.sh" >&2
    exit 1
fi
if ! command -v java >/dev/null 2>&1; then
    echo "FAIL: java not found on PATH; OpenJDK 21+ is required. Run: bash formal/scripts/bootstrap.sh" >&2
    exit 1
fi

ensure_go_toolchain() {
    go_version_ge_26() {
        local v="$1"
        case "$v" in
            go1.*)
                local rest="${v#go1.}"
                local min="${rest%%[^0-9]*}"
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
export GOTOOLCHAIN=local
cd "${REPO_ROOT}"

TOTAL_START="$(date +%s)"

echo "==> (1/4) gen_smt AST & constant lock check"
go run formal/smt/gen_smt.go --check

echo "==> (2/4) Z3 SMT proofs (QF_BV)"
SMT_START="$(date +%s)"
for smt_name in ntt_arith.smt2 garner_192.smt2 oracle_bitlen.smt2 memory_sat.smt2; do
    smt_path="${FORMAL_DIR}/smt/${smt_name}"
    out="$("${Z3_BIN}" "${smt_path}" 2>&1)"
    mapfile -t lines < <(printf '%s\n' "${out}" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//' | grep -v '^$' || true)
    if [[ "${#lines[@]}" -eq 0 ]]; then
        echo "FAIL: Z3 produced no output for ${smt_name}" >&2
        exit 1
    fi
    for line in "${lines[@]}"; do
        if [[ "${line}" != "unsat" ]]; then
            echo "FAIL: Z3 returned '${line}' on ${smt_name} (expected only unsat)" >&2
            exit 1
        fi
    done
    echo "  PASS ${smt_name} (${#lines[@]} unsat)"
done
SMT_END="$(date +%s)"
echo "  SMT phase completed in $((SMT_END - SMT_START))s"

echo "==> (3/4) Property-based, parity & fuzz state machines (CPU rapid/parity + Cockpit testing.F, 0 CU)"
PBT_START="$(date +%s)"
go test -C CPU -race -count=1 ./internal/fibc ./internal/fib ./internal/arith -run 'Rapid|Property|TestGCController|TestNTTKernelsParity20|TestArithKernelsParity'
go test -C Cockpit -race -count=1 ./internal/adapters ./internal/scheduler -run 'FuzzNormalizeExitCode|FuzzSchedulerStateMachine'
go test -C Cockpit -run '^$' -fuzz '^FuzzNormalizeExitCode$' -fuzztime 2s ./internal/adapters
go test -C Cockpit -run '^$' -fuzz '^FuzzSchedulerStateMachine$' -fuzztime 2s ./internal/scheduler
PBT_END="$(date +%s)"
echo "  Property/Fuzz phase completed in $((PBT_END - PBT_START))s"

echo "==> (4/4) TLA+ TLC concurrency model checking (no -deadlock + negative witness SharedBug)"
TLC_START="$(date +%s)"
TLC_META_DIR="$(mktemp -d)"
TLC_NEG_DIR="$(mktemp -d)"
trap 'rm -rf "${TLC_META_DIR}" "${TLC_NEG_DIR}"' EXIT
(
    cd "${FORMAL_DIR}/tla"
    for model in GCController CockpitScheduler ProcessSupervision; do
        java -XX:+UseParallelGC -cp "${TLA_JAR}" tlc2.TLC -workers auto -metadir "${TLC_META_DIR}" -config "${model}.cfg" "${model}.tla"
    done
)
cp "${FORMAL_DIR}/tla/GCController.tla" "${FORMAL_DIR}/tla/GCController_SharedBug.cfg" "${TLC_NEG_DIR}/"
set +e
(
    cd "${TLC_NEG_DIR}"
    java -XX:+UseParallelGC -cp "${TLA_JAR}" tlc2.TLC -workers auto -metadir "${TLC_META_DIR}" -config GCController_SharedBug.cfg GCController.tla >/dev/null 2>&1
)
NEG_RC=$?
set -e
if [[ "${NEG_RC}" -eq 0 ]]; then
    echo "FAIL: TLC negative witness GCController_SharedBug.cfg passed unexpectedly" >&2
    exit 1
fi
echo "  PASS negative witness GCController_SharedBug.cfg (rejected with exit ${NEG_RC})"
rm -rf "${TLC_META_DIR}" "${TLC_NEG_DIR}"
trap - EXIT
TLC_END="$(date +%s)"
echo "  TLC phase completed in $((TLC_END - TLC_START))s"

TOTAL_END="$(date +%s)"
TOTAL_ELAPSED="$((TOTAL_END - TOTAL_START))"
if [[ "${TOTAL_ELAPSED}" -ge 60 ]]; then
    echo "FAIL: formal gate exceeded 60s budget (${TOTAL_ELAPSED}s)" >&2
    exit 1
fi

echo ""
echo "PASS: verify-formal completed in ${TOTAL_ELAPSED}s (0 CU / 0 USD)."
