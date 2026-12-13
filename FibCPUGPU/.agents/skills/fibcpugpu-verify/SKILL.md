---
name: fibcpugpu-verify
description: End-to-end verification procedure exercising the compiled fibcpugpu binary against contracts/feature_map.md and quality gates.
---

# FibCPUGPU Compiled Binary Verification

Use this skill to verify `FibCPUGPU/` changes against the real compiled binary (`./build/fibcpugpu` on Linux/WSL, `.\build\fibcpugpu.exe` on Windows). Never use `go run` to exercise CLI subcommands, and never create `../.agents/skills.json`.

## Step 1: Run the Local Quality Gate (0 CU)

From `FibCPUGPU/`:

- **Linux / WSL**:
  ```bash
  make check
  ```
- **Windows PowerShell 5.1 / pwsh** (no `&&` or `||`):
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
  if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```

Confirm build, `go vet`, `-race` tests, `TestArchitectureLayering`, `TestRepoInvariants` (`11/11` in `J0`-`J4`), `golangci-lint`, coverage (`>= 90.0%`), and `govulncheck` all exit `0`.

## Step 2: Replay Active `contracts/feature_map.md` Scenarios on Compiled Binary (0 CU)

Execute active milestone scenarios directly against `./build/fibcpugpu` (or `.\build\fibcpugpu.exe`):

1. **FM-01 Help & version (`--help`, `-h`, `calc --help`, `--version`, `-V`)**:
   Confirm exit `0`, LF-only ASCII `stdout`, and `fibcpugpu <version> (<commit>)\n`.
2. **FM-02 Strict N/suffix & grammar rejections (`exit 2`)**:
   Confirm `1b`, `+5`, `-1`, `1_000`, `1e9`, `""`, `18446744073709551616`, `20000000000B`, `unknown --help`, `--version extra`, and `--target colab` exit `2` with empty `stdout` and `fibcpugpu: invalid ...` on `stderr`.
3. **FM-03 Closed `stderr` (`2>&-`) and truncated `stdout` (`EPIPE`)**:
   Confirm `--version 2>&-` exits `0` with unchanged `stdout`, and writing to a closed `stdout` pipe exits `4` with zero leftover `.tmp` files.
4. **FM-04 System diagnostics (`doctor --json`)** *(active from `T03`)*:
   Confirm `schema_version=1`, `memory_mode_100b`, `zero_cu=true`, and `ok:false -> exit 4` with valid JSON.
5. **FM-05 Format validation (`verify`)** *(active from `T02`)*:
   Confirm `fibcpugpu verify --no-fibcpu` passes on all 6 golden vectors `contracts/fib_*.fibc`, `.fibc.zst`, `.fibs`, and `.fibm`, exits `3` (`fibcpugpu: verification failed:`) on 1-bit corruption or truncation, and exits `2` on missing file.
6. **FM-06 Disk & Theta(N^2) guards** *(active from `T03`)*:
   Confirm `fibcpugpu range 0..1B --format bin -o tmp.fibc` and `FAT32`/`G:` targets reject immediately (`< 50 ms`) with `exit 4`, `disk_required_bytes=`, and zero files created.

## Step 3: Verify Monorepo Isolation

Confirm `git status --porcelain -- ../FibCPU ../FibGPU ../FibPolyglotte ../architecture ../tests ../cockpit ../scripts` is empty (`J0`-`J3`).
