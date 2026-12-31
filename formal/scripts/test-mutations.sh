#!/usr/bin/env bash
# test-mutations.sh - Executes all 14 mandatory mutations in isolated temp dirs (0 repo edits).
# POSIX/Linux/WSL2 parity counterpart to formal/scripts/test-mutations.ps1.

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
    echo "FAIL: java not found on PATH; OpenJDK 21+ required." >&2
    exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
    echo "FAIL: python3 required for isolated mutation harness." >&2
    exit 1
fi

export GOTOOLCHAIN=local
cd "${REPO_ROOT}"

python3 - "${REPO_ROOT}" "${Z3_BIN}" "${TLA_JAR}" <<'PYEOF'
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

repo_root = Path(sys.argv[1]).resolve()
z3_bin = sys.argv[2]
tla_jar = sys.argv[3]

def run_cmd(argv, cwd):
    return subprocess.run(argv, cwd=str(cwd), text=True, capture_output=True)

def mutate_text(src_path: Path, target: str, replacement: str) -> str:
    raw = src_path.read_text(encoding="utf-8")
    idx = raw.find(target)
    if idx < 0:
        raise RuntimeError(f"Target snippet not found in {src_path}: {target!r}")
    if raw.find(target, idx + len(target)) >= 0:
        raise RuntimeError(f"Target snippet is ambiguous in {src_path}: {target!r}")
    return raw[:idx] + replacement + raw[idx + len(target):]

def write_overlay(overlay_path: Path, orig_abs: Path, mut_abs: Path) -> None:
    payload = {"Replace": {str(orig_abs): str(mut_abs)}}
    overlay_path.write_text(json.dumps(payload), encoding="utf-8")

before_status = run_cmd(["git", "status", "--porcelain", "--", "CPU", "GPU", "Colab", "Cockpit"], repo_root)
before_diff = run_cmd(["git", "diff", "--", "CPU", "GPU", "Colab", "Cockpit"], repo_root)
if before_status.returncode != 0 or before_diff.returncode != 0:
    raise RuntimeError("git baseline check failed before mutations")

work_tmp = Path(tempfile.mkdtemp(prefix="fib-mutations-"))
detected = 0
total = 14

try:
    smt_specs = [
        {
            "id": "M-SMT-1",
            "smt_file": "formal/smt/ntt_arith.smt2",
            "smt_target": "(bvadd diff (bvand (mask_bit (bvand bw (bvnot c))) p)))))",
            "smt_replace": "(bvadd diff (bvand (mask_bit bw) p)))))",
            "go_file": "CPU/internal/arith/ntt_primes.go",
            "go_target": "return diff + ((0 - (bw &^ c)) & p)",
            "go_replace": "return diff + ((0 - bw) & p)",
        },
        {
            "id": "M-SMT-2",
            "smt_file": "formal/smt/ntt_arith.smt2",
            "smt_target": "(define-fun nttMulModP1Final ((res (_ BitVec 64))) (_ BitVec 64)\n  (let ((diff (sub64_diff res GO_nttP1 #b0))\n        (bw2  (sub64_borrow res GO_nttP1 #b0)))\n    (bvadd diff (bvand (mask_bit bw2) GO_nttP1))))",
            "smt_replace": "(define-fun nttMulModP1Final ((res (_ BitVec 64))) (_ BitVec 64)\n  res)",
            "go_file": "CPU/internal/arith/ntt_primes.go",
            "go_target": "\tdiff, bw2 := bits.Sub64(res, nttP1, 0)\n\treturn diff + ((0 - bw2) & nttP1)",
            "go_replace": "\treturn res",
        },
        {
            "id": "M-SMT-3",
            "smt_file": "formal/smt/garner_192.smt2",
            "smt_target": "(define-fun garnerCarryStageU ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (uLo (_ BitVec 64)) (uHi (_ BitVec 64))) (_ BitVec 192)\n  (let ((ns0 (add64_sum s0 uLo #b0))\n        (c3  (add64_carry s0 uLo #b0)))\n    (let ((ns1 (add64_sum s1 uHi c3))\n          (c4  (add64_carry s1 uHi c3)))\n      (let ((ns2 (bvadd s2 ((_ zero_extend 63) c4))))\n        (concat ns2 ns1 ns0)))))",
            "smt_replace": "(define-fun garnerCarryStageU ((s0 (_ BitVec 64)) (s1 (_ BitVec 64)) (s2 (_ BitVec 64)) (uLo (_ BitVec 64)) (uHi (_ BitVec 64))) (_ BitVec 192)\n  (let ((ns0 (add64_sum s0 uLo #b0))\n        (c3  (add64_carry s0 uLo #b0)))\n    (let ((ns1 (add64_sum s1 uHi c3)))\n      (concat s2 ns1 ns0))))",
            "go_file": "CPU/internal/arith/ntt_ref.go",
            "go_target": "\t\tuHi, uLo := bits.Mul64(x3, nttP12Lo)\n\t\ts0, c = bits.Add64(s0, uLo, 0)\n\t\ts1, c = bits.Add64(s1, uHi, c)\n\t\ts2 += c",
            "go_replace": "\t\tuHi, uLo := bits.Mul64(x3, nttP12Lo)\n\t\ts0, c = bits.Add64(s0, uLo, 0)\n\t\ts1, _ = bits.Add64(s1, uHi, c)",
        },
        {
            "id": "M-SMT-4",
            "smt_file": "formal/smt/oracle_bitlen.smt2",
            "smt_target": "(bvsub w2 ((_ zero_extend 63) b1))))))",
            "smt_replace": "w2)))))",
            "go_file": "CPU/internal/cert/oracle.go",
            "go_target": "return w2 - b1",
            "go_replace": "return w2",
        },
        {
            "id": "M-SMT-5",
            "smt_file": "formal/smt/memory_sat.smt2",
            "smt_target": "(ite (bvugt sysBytes maxThirdInt64)",
            "smt_replace": "(ite (bvugt sysBytes (bvadd maxThirdInt64 #x0000000000000001)))",
            "go_file": "CPU/internal/fib/gc_control.go",
            "go_target": "if sysBytes > maxThirdInt64 {",
            "go_replace": "if sysBytes > maxThirdInt64+1 {",
        },
    ]

    for spec in smt_specs:
        mut_dir = work_tmp / spec["id"]
        mut_dir.mkdir(parents=True, exist_ok=True)
        orig_smt = repo_root / spec["smt_file"]
        mut_smt = mut_dir / orig_smt.name
        mut_smt.write_text(mutate_text(orig_smt, spec["smt_target"], spec["smt_replace"]), encoding="utf-8")
        z3_res = run_cmd([z3_bin, str(mut_smt)], mut_dir)
        lines = [ln.strip() for ln in z3_res.stdout.splitlines() if ln.strip()]
        if "sat" not in lines:
            raise RuntimeError(f"{spec['id']} failed: Z3 did not return sat: {lines}")

        orig_go = repo_root / spec["go_file"]
        mut_go = mut_dir / orig_go.name
        mut_go.write_text(mutate_text(orig_go, spec["go_target"], spec["go_replace"]), encoding="utf-8")
        overlay_path = mut_dir / "overlay.json"
        write_overlay(overlay_path, orig_go, mut_go)
        gen_res = run_cmd(["go", "run", "formal/smt/gen_smt.go", "--check", "--overlay", str(overlay_path)], repo_root)
        if gen_res.returncode == 0:
            raise RuntimeError(f"{spec['id']} failed: gen_smt --check --overlay did not reject drift")
        detected += 1
        print(f"  DETECTED {spec['id']}: Z3=sat + gen_smt AST drift rejected ({spec['go_file']})")

    prop_specs = [
        {
            "id": "M-PROP-1",
            "module": "CPU",
            "go_file": "CPU/internal/fibc/merkle.go",
            "go_target": "pushLeafInto(&stackCopy, &count, hashMerkleLeaf(count, b.buf))",
            "go_replace": "pushLeafInto(&b.stack, &b.count, hashMerkleLeaf(b.count, b.buf))",
            "pkg": "./internal/fibc",
            "run": "^TestMerkleBuilderRapid$",
            "extra": ["-rapid.nofailfile"],
        },
        {
            "id": "M-PROP-2",
            "module": "CPU",
            "go_file": "CPU/internal/fibc/merkle.go",
            "go_target": '\tif proof.ChunkIndex+1 < proof.TotalChunks && proof.ChunkLen != proof.ChunkBytes {\n\t\treturn fmt.Errorf("%w: non-final chunk length %d != %d", ErrInvalidMerkleProof, proof.ChunkLen, proof.ChunkBytes)\n\t}',
            "go_replace": "\t// M-PROP-2: non-final chunk length check removed",
            "pkg": "./internal/fibc",
            "run": "^TestMerkleBuilderRapid$",
            "extra": ["-rapid.nofailfile"],
        },
        {
            "id": "M-PROP-3",
            "module": "CPU",
            "go_file": "CPU/internal/fib/gc_control.go",
            "go_target": "\tif gcActiveDepth == 0 {\n\t\tgcSavedPercent = debug.SetGCPercent(-1)",
            "go_replace": "\tif true {\n\t\tgcSavedPercent = debug.SetGCPercent(-1)",
            "pkg": "./internal/fib",
            "run": "^TestGCController_ConcurrentWithGC_PanicSafe$",
            "extra": [],
        },
        {
            "id": "M-PROP-4",
            "module": "CPU",
            "go_file": "CPU/internal/fib/gc_control.go",
            "go_target": "\tif gcSavedMemLimit != math.MaxInt64 {\n\t\treturn\n\t}",
            "go_replace": "\t// M-PROP-4: user GOMEMLIMIT guard removed",
            "pkg": "./internal/fib",
            "run": "^TestGCController_WithGC_ModesAndRestoration$",
            "extra": [],
        },
        {
            "id": "M-PROP-5",
            "module": "Cockpit",
            "go_file": "Cockpit/internal/adapters/exitnorm.go",
            "go_target": "\tif exitCode == 0 && ctxErr == nil {\n\t\treturn domain.ErrCodeOK\n\t}",
            "go_replace": "\tif (exitCode == 0 && ctxErr == nil) || exitCode == 1 {\n\t\treturn domain.ErrCodeOK\n\t}",
            "pkg": "./internal/adapters",
            "run": "^FuzzNormalizeExitCode$",
            "extra": [],
        },
        {
            "id": "M-PROP-6",
            "module": "Cockpit",
            "go_file": "Cockpit/internal/scheduler/scheduler.go",
            "go_target": "\tif targetID == domain.TargetGPUCUDA {\n\t\tif err := acquireSem(s.gpuLocalSem); err != nil {\n\t\t\treleaseAll()\n\t\t\treturn nil, err\n\t\t}\n\t}",
            "go_replace": "\t// M-PROP-6: gpuLocalSem acquisition removed",
            "pkg": "./internal/scheduler",
            "run": "^FuzzSchedulerStateMachine$",
            "extra": [],
        },
    ]

    for spec in prop_specs:
        mut_dir = work_tmp / spec["id"]
        mut_dir.mkdir(parents=True, exist_ok=True)
        orig_go = repo_root / spec["go_file"]
        mut_go = mut_dir / orig_go.name
        mut_go.write_text(mutate_text(orig_go, spec["go_target"], spec["go_replace"]), encoding="utf-8")
        overlay_path = mut_dir / "overlay.json"
        write_overlay(overlay_path, orig_go, mut_go)
        argv = ["go", "test", "-C", spec["module"], "-overlay", str(overlay_path), "-count=1"] + spec["extra"] + [spec["pkg"], "-run", spec["run"]]
        res = run_cmd(argv, repo_root)
        if res.returncode == 0:
            raise RuntimeError(f"{spec['id']} failed: {spec['run']} passed unexpectedly under mutation")
        detected += 1
        print(f"  DETECTED {spec['id']}: {spec['run']} failed under overlay ({spec['go_file']})")

    tla_src_dir = repo_root / "formal" / "tla"
    tla_specs = [
        {
            "id": "M-TLA-1",
            "tla_file": "GCController.tla",
            "cfg_file": "GCController.cfg",
            "target": '    /\\ IF gcActiveDepth = 0\n       THEN /\\ gcSavedPercent\' = gogc\n            /\\ gcSavedMemLimit\' = curSavedLimit\n            /\\ gogc\' = -1\n            /\\ gcAggressivePending\' = (m = "aggressive")\n       ELSE /\\ UNCHANGED <<gcSavedPercent, gcSavedMemLimit, gogc>>\n            /\\ gcAggressivePending\' = (gcAggressivePending \\/ (m = "aggressive"))',
            "replace": '    /\\ gcSavedPercent\' = gogc\n    /\\ gcSavedMemLimit\' = curSavedLimit\n    /\\ gogc\' = -1\n    /\\ gcAggressivePending\' = (gcAggressivePending \\/ (m = "aggressive"))',
        },
        {
            "id": "M-TLA-2",
            "tla_file": "CockpitScheduler.tla",
            "cfg_file": "CockpitScheduler.cfg",
            "target": 'NextPhaseAfterRLock(t) ==\n    IF TargetIsHeavy(t) THEN "need_heavy"\n    ELSE IF TargetIsGPUCUDA(t) THEN "need_gpu"\n    ELSE IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"\n\nNextPhaseAfterHeavy(t) ==\n    IF TargetIsGPUCUDA(t) THEN "need_gpu"\n    ELSE IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"\n\nNextPhaseAfterGPU(t) ==\n    IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"',
            "replace": 'NextPhaseAfterRLock(t) ==\n    IF t = "t2" THEN "need_gpu"\n    ELSE IF TargetIsHeavy(t) THEN "need_heavy"\n    ELSE IF TargetIsGPUCUDA(t) THEN "need_gpu"\n    ELSE IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"\n\nNextPhaseAfterHeavy(t) ==\n    IF t = "t2" THEN "running"\n    ELSE IF TargetIsGPUCUDA(t) THEN "need_gpu"\n    ELSE IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"\n\nNextPhaseAfterGPU(t) ==\n    IF t = "t2" THEN "need_heavy"\n    ELSE IF TargetIsColab(t) THEN "need_colab"\n    ELSE "running"',
        },
        {
            "id": "M-TLA-3",
            "tla_file": "ProcessSupervision.tla",
            "cfg_file": "ProcessSupervision.cfg",
            "target": "    \\/ WSLReceiveEOFAndSIGTERM",
            "replace": "    \\* M-TLA-3: WSLReceiveEOFAndSIGTERM removed",
        },
    ]

    for spec in tla_specs:
        mut_dir = work_tmp / spec["id"]
        meta_dir = mut_dir / "metadir"
        meta_dir.mkdir(parents=True, exist_ok=True)
        for p in tla_src_dir.iterdir():
            if p.suffix in (".tla", ".cfg"):
                shutil.copy2(p, mut_dir / p.name)
        mut_tla = mut_dir / spec["tla_file"]
        mut_tla.write_text(mutate_text(mut_tla, spec["target"], spec["replace"]), encoding="utf-8")
        tlc_res = run_cmd([
            "java", "-XX:+UseParallelGC", "-cp", tla_jar, "tlc2.TLC",
            "-workers", "auto", "-metadir", str(meta_dir),
            "-config", spec["cfg_file"], spec["tla_file"],
        ], mut_dir)
        if tlc_res.returncode == 0:
            raise RuntimeError(f"{spec['id']} failed: TLC exited 0 unexpectedly")
        detected += 1
        print(f"  DETECTED {spec['id']}: TLC exited {tlc_res.returncode} with counterexample ({spec['tla_file']})")

    if detected != total:
        raise RuntimeError(f"Expected {total}/{total} mutations detected, got {detected}")

    after_status = run_cmd(["git", "status", "--porcelain", "--", "CPU", "GPU", "Colab", "Cockpit"], repo_root)
    after_diff = run_cmd(["git", "diff", "--", "CPU", "GPU", "Colab", "Cockpit"], repo_root)
    if after_status.stdout != before_status.stdout or after_diff.stdout != before_diff.stdout:
        raise RuntimeError("Working tree modified during mutations")

    print(f"\nPASS: {detected}/{total} mutations detected in isolated temp dir (0 repo modifications).")
finally:
    shutil.rmtree(work_tmp, ignore_errors=True)
PYEOF
