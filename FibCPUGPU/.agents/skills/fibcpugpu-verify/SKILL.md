---
name: fibcpugpu-verify
description: End-to-end verification procedure exercising the compiled fibcpugpu binary against contracts/feature_map.md and quality gates.
---

# FibCPUGPU Compiled Binary Verification

Use this skill to verify `FibCPUGPU/` changes against the real compiled binary (`./build/fibcpugpu` on Linux/WSL, `.\build\fibcpugpu.exe` on Windows). Never use `go run` to exercise CLI subcommands, never invoke Colab without explicit opt-in, and never create `../.agents/skills.json`.

## Step 1: Run the Local Quality Gates (0 CU)

From `FibCPUGPU/`:

- **Linux / WSL**:
  ```bash
  make check
  ./scripts/check-wsl.sh
  ```
- **Windows PowerShell 5.1 / pwsh** (no `&&` or `||`):
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
  if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```

Confirm build, `go vet`, `-race` tests, `TestArchitectureLayering` (`11` packages / `12` edges / `5` pure leaves), `TestRepoInvariants` (`13/13` including `ZeroCULocalPaths`, `NoColabTPU`, and `MarkdownLinksValid`), `golangci-lint` (`0` issues), coverage (`>= 90.0%` global, `>= 95.0%` `internal/fibc`), `govulncheck` (`0` vulns), C++ (`0 zmm`), and CUDA (`test_full_vram_c0`, `remote-build`, `check-ptxas-spill`) all exit `0`.

## Step 2: Replay `contracts/feature_map.md` Scenarios on Compiled Binary (0 CU)

Execute active `FM-01`–`FM-28` checks directly against `./build/fibcpugpu` (or `.\build\fibcpugpu.exe`):

1. **FM-01 Help & version (`--help`, `-h`, `calc --help`, `--version`, `-V`)**:
   Confirm exit `0`, LF-only ASCII `stdout`, and `fibcpugpu <version> (<commit>)\n`.
2. **FM-02 Strict N/suffix & FM-28 Colab static rejections (`exit 2`)**:
   Confirm `1b`, `+5`, `-1`, `1_000`, `1e9`, `""`, `18446744073709551616`, `20000000000B`, `--target colab` without target/args, TPU accelerators, `--check-mcp`, `colab stop-all` non-TTY without `--yes`, and `--stdin` > `256 MiB` without `--allow-wan-export` exit `2` with empty `stdout` and `0` Colab CLI calls.
3. **FM-03 Closed `stderr` (`2>&-`) and truncated `stdout` (`EPIPE`)**:
   Confirm `--version 2>&-` exits `0` with unchanged `stdout`, and writing to a closed `stdout` pipe exits `4` with zero leftover `.tmp` files.
4. **FM-04 & FM-27 System & Colab diagnostics (`doctor --json`, `colab doctor --json`, `colab status --json`)**:
   Confirm local `doctor --json` returns `zero_cu=true`, and `colab doctor --json` + `colab status --json` run strictly at `0 CU` (`sessions: []`, `4/4` ADC scopes, `remote_build_sources`).
5. **FM-05–FM-26 Local compute, FIBC/FIBS/FIBM verify, DAG, C(0)–C(iii), Cockpit & Consolidated Suites (`0 CU`)**:
   Confirm `6/6` golden vectors `contracts/fib_*.fibc`, `scripts/test-consolidated.{ps1,sh}` (`ErrColabForbidden` permanent in `tests/`), `go test -C cockpit -race -tags embed_ui ./...`, and `npm --prefix cockpit/web` (`typecheck`, `test`, `build`, `test:e2e -- v2-colab-mock.spec.ts`) pass at `0 CU`.

## Step 3: Verify Monorepo Isolation & 0 Active Colab Sessions

1. Confirm `git status --porcelain -- ../FibCPU ../FibGPU ../FibPolyglotte ../architecture ../tests ../scripts/build* ../scripts/check*` is clean (`../cockpit` integrated in `J4`–`J5`, `tests/` untouched).
2. Confirm `colab status --json` -> `"sessions": []` and `colab --auth=adc sessions` -> `No active sessions found on server.`.

## Step 4: Opt-In Colab Smokes (ONLY when explicitly pre-authorized, `<= 0.33 CU`, never `--a100` unapproved)

```bash
./scripts/check-colab-cpu-smoke.sh
./scripts/check-colab-gpu-smoke.sh t4
```
Verify `"sessions_leaked": 0` and empty `colab status --json` after every execution.
