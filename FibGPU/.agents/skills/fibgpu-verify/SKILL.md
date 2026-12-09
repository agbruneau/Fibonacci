---
name: fibgpu-verify
description: End-to-end verification procedure exercising the compiled fibgpu binary against contracts/feature_map.md and quality gates.
---

# FibGPU Compiled Binary Verification

Use this skill to verify `FibGPU/` changes against the real compiled binary (`./build/fibgpu` on Linux/WSL, `.\build\fibgpu.exe` on Windows). Never use `go run` to exercise CLI subcommands, and never create `Fibonacci/.agents/skills.json`.

## Step 1: Run the Local Quality Gate (0 CU)

From `FibGPU/`:

- **Linux / WSL**:
  ```bash
  make check
  ```
- **Windows PowerShell 5.1 / pwsh** (no `&&` or `||`):
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1
  if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```

Verify that build, `go vet`, `-race` tests, `TestArchitectureLayering`, `TestRepoInvariants`, the 6 golden vector checks, `golangci-lint`, coverage (`>= 90.0%`), and `govulncheck` all exit `0`.

## Step 2: Replay Active `contracts/feature_map.md` Scenarios on Compiled Binary (0 CU)

Execute these checks directly against `./build/fibgpu` (or `.\build\fibgpu.exe`):

1. **FM-01 Root usage (`--help` / `-h`)**:
   Confirm exit `0`, empty `stderr`, LF-only ASCII `stdout` matching the 7-line root usage (including `list`).
2. **FM-02 Version & arity (`--version` / `-V`)**:
   Confirm `--version` and `-V` exit `0` (`fibgpu <version> (<commit>)\n`), and `--version extra` exits `2` with empty `stdout` and a single `fibgpu: ...` line on `stderr`.
3. **FM-03 Help priority**:
   Confirm `colab badaction --help` exits `0`, whereas `--bogus --help`, `bad --help`, and `run -- -h` exit `2` with empty `stdout`.
4. **FM-04 Strict `N` parsing**:
   Confirm `+5`, `-1`, `1_000`, `1,000`, `0x10`, `1e8`, `" 5 "`, non-ASCII digits, and `18446744073709551616` exit `2` with empty `stdout`.
5. **FM-05 D2 static constraints**:
   Confirm exit `2` and empty `stdout` for `--target local --colab-config /tmp/c`, `--target colab --accelerator t4`, `--target colab --accelerator T4 --engine cuda-cufft`, `--target colab --accelerator cpu --remote-build`, `--fibcpu-bin /tmp/f --no-fibcpu`, `bench --export-bin x 10`, `verify /nonexistent`, `verify .`, and non-TTY `colab stop-all`.
6. **FM-06 L4 `--high-mem` warning and J2 `auto -> cuda-ntt` vs explicit `cuda-cufft` preflight (`0 CU`)**:
   Confirm `run --target colab --accelerator <T4|L4|G4> --engine cuda-cufft 10` exits `2` with empty `stdout`, `run --target colab --accelerator L4 --high-mem 10` (and explicit `--engine cuda-cufft --allow-slow-fp64`) emits `[fibgpu] warning:` on `stderr` and exits `4`, `-q` suppresses the warning while still exiting `4`, and `run --target colab --accelerator A100 10` exits `4` at 0 CU.
7. **FM-07 Closed `stderr` invariance (POSIX)**:
   Run `./build/fibgpu --version 2>&-` (exit `0`, unchanged `stdout`) and `./build/fibgpu run -1 2>&-` (exit `2`, empty `stdout`).
8. **FM-08 Golden `"FIBC"` v1 vectors (`verify --no-fibcpu`)**:
   Run `./build/fibgpu verify --no-fibcpu` (human and `--json -q`) across all 6 `contracts/fib_{0,1,2,10,93,94}.fibc`; confirm exit `0`, `verified=true`, `challenge_primes_count=8`, `fibcpu_cross_check=null`, `parity_ok=null`, `schema_version=2`, canonical `sci`, and exact `vectors.json` SHA-256 digests.
9. **FM-09 FibCPU parity (`verify --parity`)**:
   Compile `../FibCPU/cmd/fibcalc` into a temporary directory (zero writes to `FibCPU/`) and run `./build/fibgpu verify --parity --fibcpu-bin <tmp>/fibcalc --json -q contracts/fib_94.fibc`; confirm exit `0`, `fibcpu_cross_check=true`, `parity_ok=true`.
10. **FM-10 Zstd-wrapped FIBC (`verify` on `.fibc.zst`)**:
    Compress `contracts/fib_10.fibc` with `zstd -c` into a temporary `.fibc.zst` file and run `./build/fibgpu verify --no-fibcpu -q <tmp>/fib_10.fibc.zst`; confirm exit `0` and identical SHA-256.
11. **FM-11 Corruption rejection (`verify` negative path)**:
    Flip 1 bit in a temporary copy of `contracts/fib_94.fibc` (and truncate a `.fibc.zst` copy) and confirm `./build/fibgpu verify --no-fibcpu` exits `3` with empty `stdout`.
12. **FM-12 Missing FibCPU guidance**:
    When `../FibCPU/fibcalc` is absent, run `./build/fibgpu verify contracts/fib_10.fibc` without `--no-fibcpu` or `--fibcpu-bin` and confirm exit `4` with `stderr` naming both `--fibcpu-bin` and `--no-fibcpu`.
13. **FM-13 Non-TTY `colab stop-all` guard**:
    Run `./build/fibgpu colab stop-all` and `./build/fibgpu colab stop-all --json` with closed/non-TTY stdin; confirm exit `2`, empty `stdout`, and `fibgpu: ...` on `stderr` at 0 CU.
14. **FM-14 Colab doctor (`0 CU`)**:
    Run `./build/fibgpu colab doctor` and `./build/fibgpu colab doctor --json -q`; confirm 6 structured checks (`wsl`, `colab_cli`, `ssh_key`, `adc_scopes`, `sessions_usage`, `wsl_build_tools`) on `stdout` (`schema_version=2` in `--json`) even when failing in exit `4` (e.g. missing ADC).
15. **FM-15 Colab MCP secret-safe check (`--check-mcp`)**:
    Run `./build/fibgpu colab doctor --check-mcp --json` (and `.\build\fibgpu.exe colab doctor --check-mcp --json` on Windows); confirm 7th check `id=colab-mcp`, zero third-party keys/secrets in `stdout` or `stderr`, and explicit Windows guidance on non-WSL Linux.
16. **FM-16 Colab read-only `status` and `usage` (`0 CU`)**:
    When ADC is configured, run `./build/fibgpu colab status --json` and `./build/fibgpu colab usage --json` (confirm `0 CU` read-only JSON); when ADC is missing, confirm exit `4` with empty `stdout` and `fibgpu: ...` on `stderr`.
17. **FM-17 Local `cpu-flint` compute & protocol (`0 CU`)**:
    Run `./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "$FIBCPU_BIN" --json -q <N>` across `{0, 1, 2, 10, 93, 94, 1000, 1000000}`; confirm exit `0`, `verified=true`, `cassini_ok=true`, `doubling_ok=true`, `fibcpu_cross_check=true`, `cu_delta=0`, `accelerator="local"`, `max_roe=null`.
18. **FM-18 Local post-`PROOF` exports, list mode & parity (`0 CU`)**:
    Run `./build/fibgpu run --target local --engine cpu-flint --fibcpu-bin "$FIBCPU_BIN" --export-bin <tmp>/f.fibc.zst --zstd -q 1000`, verify with `verify --parity`, compare raw `--export-bin` against `"$FIBCPU_BIN" -n 1000 -algo fast -format bin -q`, and run `./build/fibgpu list` (range `--format bin --export-bin` and values `--sci --precision P`).
19. **FM-19 `--decompress-zstd` and pre-allocation RAM guard (`0 CU`)**:
    Verify `build/fib_flint --decompress-zstd` roundtrips valid `.fibc.zst` (`exit 0`) and rejects truncated/empty frames (`exit 3`), and `FIBGPU_TEST_MEM_AVAIL_BYTES=100000000000 ./build/fibgpu run --target local --engine cpu-flint --no-fibcpu 200000000000` exits `4` with empty `stdout`.
20. **FM-20 Post-`PROOF` atomicity & challenge validation (`0 CU`)**:
    Confirm `build/fib_flint --n 10 --export-bin <tmp>/x.fibc` exits `2` on composite/forbidden `CHALLENGE` without creating `<tmp>/x.fibc`, and `make check-wsl` exercises all 26 `fibonacci_golden.json` cases + `ldd`/`nm` static PIC checks.
21. **FM-21 Local benchmark campaign (`0 CU`)**:
    Run `./build/fibgpu bench --target local --warmup 1 --runs 3 --fibcpu-bin "$FIBCPU_BIN" 1000 10000 --json --out <tmp>/bench-local.txt`; confirm exit `0`, `schema_version=2`, `engine="cpu-flint"`, `target="local"`, `accelerator="local"`, `cu_before=null`, `cu_after=null`, `cu_delta=0`, verified `compute_ms`/`wall_ms` stats (`min <= median <= p95 <= max`) for `1000` and `10000`, and `<tmp>/bench-local.txt` written atomically.
22. **FM-23 Local `cuda-cufft` & `cuda-ntt` preflight (`0 CU`)**:
    Run `./build/fibgpu run --target local --engine cuda-cufft --no-fibcpu 10` and `./build/fibgpu run --target local --engine cuda-ntt --no-fibcpu 10` on a no-GPU host; confirm exit `4`, empty `stdout`, and diagnostic on `stderr`.
23. **FM-24 CUDA 13.0 fatbinary build & `test-host` (`0 CU`)**:
    Run `make build-cuda && make -C engines/cuda test-host`; confirm exit `0`, static cudart linkage (`ldd build/fib_cuda` has no `libcudart.so`), and all host tests (`SignedCarryOp` 19 683 triplets, `F(1674)` `b=14`, `maxROE`/`NaN`/`2^52`, `V_alloc,cufft`/`W_carry`, Miller-Rabin 7 bases) pass.
24. **FM-25 `--remote-build` & explicit `cuda-cufft` FP64 preflight checks (`0 CU`)**:
    Run `./build/fibgpu run --target colab --accelerator <T4|L4|G4> --engine cuda-cufft --remote-build 10` (confirm exit `2`, empty `stdout`, 0 `colab new` calls); run `./build/fibgpu run --target colab --accelerator L4 --engine cuda-cufft --high-mem --allow-slow-fp64 --remote-build 10` (confirm `[fibgpu] warning:` on `stderr`, suppressed with `-q`, exit `4`); and run `CLOUDSDK_CONFIG=<empty-tmp> ./build/fibgpu run --target colab --accelerator A100 --remote-build --no-fibcpu 10` (and `bench`) confirming exit `4` at `0 CU` without requiring prebuilt `build/fib_cuda`.
25. **FM-26 `cuda-ntt` CRT/Carry verification & J2 `auto -> cuda-ntt` preflight (`0 CU`)**:
    Run `make -C engines/cuda test-ntt-host test-crt-host`; confirm exit `0`, `INTT(NTT(a))==a` up to `2^22`, saturated `2^48-1` convolution vs `O(L^2)`, CRT optimized vs canonical equivalence, `CarryOp` 27 triplets + `>3*B_tile` carry chain, Takahashi `±2` with `S_c[0]=0xFFFFFFFFFFFFFFF9`, `doubling_ok=false` fault exit `3`, and `V_alloc,ntt` 6-row table/OOM checks pass; confirm `CLOUDSDK_CONFIG=<empty-tmp> ./build/fibgpu run --target colab --accelerator T4 --remote-build --no-fibcpu -q 10` resolves `auto -> cuda-ntt` without `--allow-slow-fp64` and exits `4` at `0 CU`.
26. **FM-27 Mixed-radix `3*2^30`, `<=64 MiB` host staging & 64-bit `flint_mpn_*` scale bounds (`0 CU`)**:
    Run `make -C engines/cuda test-scale-host`, `make -C engines/cpu-flint test-mpn64`, and `./build/fib_flint --n 200000000000`; confirm `test-scale-host` exits `0` (verifying `OMEGA1_3`/`OMEGA2_3`, `INTT(NTT(a))==a` on `3*2^k`, squaring `3*2^k == 2^(k+2)` bit-for-bit, `V_alloc,ntt` up to `2.227e11` passing `G4` 96 GiB and refusing 80 GiB, and streamed SHA-256/FIBC `<= 64 MiB`), `test-mpn64` exits `0` (`sizeof(mp_size_t)==8`, `"FIBC"` v1 offsets `> INT32_MAX`, `2e11` RAM guard, zero forbidden symbols), and `fib_flint --n 200000000000` exits `4` with empty `stdout` on `<200 GB` RAM host.
27. **FM-28 Non-PTY streamed Colab export preflight (`0 CU`)**:
    Confirm `./build/fibgpu run --target colab --accelerator cpu --export-bin <tmp>/missing/out.fibc --no-fibcpu 10` fails preflight in exit `4` with empty `stdout` at `0 CU`, and `go test ./internal/colab ./internal/cli` verifies raw binary stream (`0x00, 0x0A, 0x0D, 0x1A, 0xFF`), zero local target on `PROOF`/SSH failure, and `rm -f` cleanup under `WithoutCancel`.

## Step 2b: Opt-In Colab Smoke & Scale Gates (explicit approval only)

Do **NOT** run these steps during default `0 CU` verification. When explicitly authorized for live Colab validation:

28. **FM-22 Colab CPU smoke (`make check-colab-smoke`, `~0.002-0.005 CU`)**:
    Run `make check-colab-smoke` and confirm `colab doctor --json` passes, `F(1000000)` returns `schema_version=2`, `verified=true`, `bitlen=694241`, `num_limbs=10848`, `sci="1.953282e+208987"`, `challenge_primes_count=8`, `cassini_ok=true`, `doubling_ok=true`, `fibcpu_cross_check=true`, `max_roe=null`, `sessions_after == sessions_before` (`0` `[?]` orphan), and `cu_delta >= 0`.
29. **FM-28b Opt-in `G4` scale (`10^11..2.227e11`) & streamed export (`--export-bin [--zstd]` -> `verify --parity`)**:
    When authorized for `T11` GPU execution, run `n=10^11` (and `2e11`, `2.227e11` on `G4` 96 GiB) plus `--export-bin [--zstd] 100000000` followed by local `verify --parity`, explicitly stop named session (`colab --auth=adc stop -s fibgpu-j3`), and confirm `fibgpu colab status` shows `0` orphan sessions.

## Step 3: Verify Monorepo Isolation and Record Evidence

Confirm `git status --short ../FibCPU ../FibPolyglotte` is empty. Report `PASS` or `FAIL` per scenario (`FM-01`..`FM-21`, `FM-23`..`FM-28`, plus `FM-22`/`FM-28b` if opt-in authorized), literal exit codes, coverage percentage, and isolation check output.
