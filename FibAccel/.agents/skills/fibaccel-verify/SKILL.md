---
name: fibaccel-verify
description: End-to-end verification procedure exercising the compiled fibaccel binary against contracts/feature_map.md and quality gates.
---

# FibAccel Compiled Binary Verification

Use this skill to verify `FibAccel/` changes against the real compiled binary (`./build/fibaccel` on Linux/WSL, `.\build\fibaccel.exe` on Windows). Never use `go run` to exercise CLI subcommands, and never create `Fibonacci/.agents/skills.json`.

## Step 1: Run the Local Quality Gate (0 CU)

From `FibAccel/`:

- **Linux / WSL**:
  ```bash
  make check
  ```
- **Windows PowerShell 5.1 / pwsh** (no `&&` or `||`):
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
  if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```

Verify that build, `go vet`, `-race` tests, `TestArchitectureLayering`, `TestRepoInvariants`, `golangci-lint`, coverage (`>= 90.0%`), and `govulncheck` all exit `0`.

## Step 2: Replay Active `contracts/feature_map.md` Scenarios on Compiled Binary (0 CU)

Execute these checks directly against `./build/fibaccel` (or `.\build\fibaccel.exe`):

1. **FM-01 Root usage (`--help` / `-h`)**:
   Confirm exit `0`, empty `stderr`, LF-only ASCII `stdout` matching the 6-line root usage in `PRD.md` § 5.1.
2. **FM-02 Version & arity (`--version` / `-V`)**:
   Confirm `--version` and `-V` exit `0` (`fibaccel <version> (<commit>)\n`), and `--version extra` exits `2` with empty `stdout` and a single `fibaccel: ...` line on `stderr`.
3. **FM-03 Help priority**:
   Confirm `colab badaction --help` exits `0`, whereas `--bogus --help`, `bad --help`, and `run -- -h` exit `2` with empty `stdout`.
4. **FM-04 Strict `N` parsing**:
   Confirm `+5`, `-1`, `1_000`, `1,000`, `0x10`, `1e8`, `" 5 "`, non-ASCII digits, and `18446744073709551616` exit `2` with empty `stdout`.
5. **FM-05 D2 static constraints**:
   Confirm exit `2` and empty `stdout` for `--target local --colab-config /tmp/c`, `--target colab --accelerator t4`, `--target colab --accelerator T4 --engine cuda-cufft`, `--target colab --accelerator cpu --remote-build`, `--fibgo-bin /tmp/f --no-fibgo`, `bench --export-bin x 10`, `verify /nonexistent`, `verify .`, and non-TTY `colab stop-all`.
6. **FM-06 L4 `--high-mem` warning and J0 GPU preflight**:
   Confirm `run --target colab --accelerator L4 --high-mem 10` emits `[fibaccel] warning:` on `stderr` and exits `4`, `-q` suppresses the warning while still exiting `4`, and `run --target colab --accelerator A100 10` exits `4` at 0 CU.
7. **FM-07 Closed `stderr` invariance (POSIX)**:
   Run `./build/fibaccel --version 2>&-` (exit `0`, unchanged `stdout`) and `./build/fibaccel run -1 2>&-` (exit `2`, empty `stdout`).

## Step 3: Verify Monorepo Isolation and Record Evidence

Confirm `git status --short ../FibGo ../FibPolyglotte` is empty. Report `PASS` or `FAIL` per scenario (`FM-01`..`FM-07`), literal exit codes, coverage percentage, and isolation check output.
