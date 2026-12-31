# Performance Guide

## Overview

This document summarizes the performance engineering, verified ABBA benchmarks, large-scale ADR-0017 oracles, PGO validation, threshold tuning, and regression baseline of the v6.0.0 `[]uint64` FibCalc engine ([ADR-0017](adr/0017-hybrid-fermat-ntt-scale-100b.md), [ADR-0018](adr/0018-ntt-asm-amd64-arm64.md), [ADR-0019](adr/0019-native-uint64-stateless-rewrite.md)).

Reference qualification host (`2026-12-30`, J7): `Intel Core Ultra 9 275HX` (24 logical CPUs, `63.38 GiB` DDR5 RAM), Windows 11 + WSL2 Linux (`go1.27.5`).

## Regression Baseline (`docs/audits/bench-baseline.txt`)

[`docs/audits/bench-baseline.txt`](audits/bench-baseline.txt) is the committed authentic J7 (`2026-12-30`) non-regression baseline for `./internal/fib/` (`BenchmarkFibonacci/(FastDoubling|MatrixExp)/(100K|1M|10M)`). Subsequent baseline refreshes via `make bench-baseline` use `1×` isolated warm-up per sub-benchmark (`BenchmarkFibonacci` creates a dedicated `arith.Engine` inside each `b.Run` to avoid cross-sub-benchmark `sync.Pool` leakage) and `-count=8 -benchtime=500ms` (replacing the historical J7 `-benchtime=3x` window that exhibited `±42–58%` scheduler jitter on `100K`).

Refresh the baseline from `CPU/` (POSIX / WSL2):

```bash
cd CPU && make bench-baseline
```

Compare local changes against the baseline with `benchstat` (version pinned in [`scripts/tools.env`](../scripts/tools.env)):

```bash
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp)/(100K|1M|10M)$' -benchmem -run='^$' -count=8 -benchtime=500ms ./internal/fib/ > /tmp/new.txt
go run golang.org/x/perf/cmd/benchstat@v0.0.0-20260825160852-19be9d8e6c70 docs/audits/bench-baseline.txt /tmp/new.txt
```

## Cold-vs-Cold ABBA Comparison (v5 vs v6.0.0, `2026-12-30`)

Measured during J7 qualification ([ADR-0019](adr/0019-native-uint64-stateless-rewrite.md), where v6.0.0 was qualified in staging directory `CPU_new/` against v5 `CPU/` before cutover) on `Intel Core Ultra 9 275HX` (24 logical CPUs, `63.38 GiB` RAM, Windows 11 `go1.27.5`): `1` discarded `1x` warm-up + alternating `A→B→B→A` blocks (`-count=2 -benchtime=3x`, **8 samples per side**, `benchstat -ignore pkg`, `FFTCacheEnabled = false` on v5 `MatrixExp/{1M,10M,100M}`).

### `BenchmarkFibonacci` (v5 vs v6.0.0)

| Sub-benchmark (`benchstat` name) | v5 (`sec/op`) | v6.0.0 (`sec/op`) | `sec/op` delta | `allocs/op` delta |
|---|---:|---:|---:|---:|
| `MatrixExp/100K-24` | `243.5µs ± 45%` | `215.1µs ± 42%` | `~ (p=0.105)` | `~ (p=0.061)` |
| `FastDoubling/100K-24` | `101.1µs ± 58%` | `145.7µs ± 49%` | `~ (p=0.878)` | `-21.43% (p=0.000)` |
| `FastDoubling/1M-24` | `2.223ms ± 24%` | `1.433ms ± 24%` | **`-35.54% (p=0.005)`** | `-16.49% (p=0.034)` |
| `FastDoubling/10M-24` | `12.04ms ± 6%` | `11.74ms ± 6%` | `~ (p=0.505)` | `-16.58% (p=0.007)` |
| `FastDoubling/100M-24` | `82.99ms ± 10%` | `73.73ms ± 6%` | **`-11.16% (p=0.001)`** | `-4.07% (p=0.015)` |
| `MatrixExp/1M-24` | `4.682ms ± 19%` | `4.264ms ± 26%` | `~ (p=0.195)` | `~ (p=0.136)` |
| `MatrixExp/10M-24` | `24.56ms ± 9%` | `23.43ms ± 6%` | `~ (p=0.195)` | `-12.62% (p=0.015)` |
| `MatrixExp/100M-24` | `210.2ms ± 5%` | `201.1ms ± 11%` | **`-4.34% (p=0.050)`** | `-3.38% (p=0.000)` |
| **Geomean** | `5.823ms` | `5.452ms` | **`-6.37%`** | **`-12.92%`** |

### `BenchmarkNTT` (v5 `internal/bigfft` vs v6.0.0 `internal/arith`)

*(Go prints `BenchmarkNTT/<subtest>-24`; `benchstat` strips the `Benchmark` prefix.)*

| Sub-benchmark (`benchstat` name) | v5 (`sec/op`) | v6.0.0 (`sec/op`) | `sec/op` delta | v6.0.0 `allocs/op` |
|---|---:|---:|---:|---:|
| `NTT/SqrNTTTo/4K_words-24` | `927.2µs` | `796.1µs` | `-14.14% (p=0.007)` | `7.500` (`-94.12%`) |
| `NTT/MulNTTFinalTo_Direct/4K_words-24` | `1209.6µs` | `775.2µs` | `-35.91% (p=0.005)` | `14.00` (`-89.82%`) |
| `NTT/MulNTTFinalTo_Compact/4K_words-24` | `2.369ms` | `1.955ms` | `-17.46% (p=0.000)` | `14.50` (`-96.26%`) |
| `NTT/SqrNTTTo/32K_words-24` | `2.550ms` | `2.313ms` | `~ (p=0.161)` | **`78.00`** (`< 100`, `-83.10%`) |
| `NTT/MulNTTFinalTo_Direct/32K_words-24` | `3.384ms` | `2.486ms` | `-26.54% (p=0.000)` | **`32.00`** (`< 100`, `-94.66%`) |
| `NTT/MulNTTFinalTo_Compact/32K_words-24` | `6.664ms` | `4.677ms` | `-29.81% (p=0.000)` | **`40.50`** (`< 100`, `-96.32%`) |
| `NTT/SqrNTTTo/128K_words-24` | `5.783ms` | `4.711ms` | `-18.54% (p=0.000)` | `38.50` (`-93.28%`) |
| `NTT/MulNTTFinalTo_Direct/128K_words-24` | `8.721ms` | `6.370ms` | `-26.97% (p=0.000)` | `29.00` (`-96.35%`) |
| `NTT/MulNTTFinalTo_Compact/128K_words-24` | `17.20ms` | `12.99ms` | `-24.49% (p=0.002)` | `53.00` (`-97.74%`) |
| **Geomean** | `3.708ms` | `2.856ms` | **`-22.97%`** | `27.54` (**`-94.57%`**) |

### BMI2/ADX NTT & Garner Kernel Speedups ([ADR-0018](adr/0018-ntt-asm-amd64-arm64.md))

The 20 `amd64` BMI2/ADX assembly kernels ported into `internal/arith/ntt_amd64.s` were ABBA-validated (`-count=8`, `p < 0.001` on 20/20 kernels) against pure-Go `math/bits` reference kernels:
- **Isolated kernel geomean (`20/20` kernels)**: **`-56.75%`** (`2.31×`, ranging from `-35.09%` on `PointwiseSqr/P3` to `-68.74%` on `DIFSmallStages/P1`, with `GarnerCarryPass1Chunk` at `-63.76%`).
- **End-to-end `BenchmarkNTT` (`4K/32K/128K` words)**: **`-29.73%`** geomean vs pure Go.

## Large-Scale ADR-0017 Oracles (`1B..100B`)

Single-run (`n = 1`) qualification measurements on Windows 11 `go1.27.5` (`-algo fast -format bin -o <tmp.fibc>`, J7 qualification `2026-12-30`), all matching the canonical `"FIBC"` v1 `SHA-256` 64/64 against `GPU/` (`FibTitan` CUDA). Pre-PGO (`1B`, `10B`) and post-PGO (`50B`, `100B`) builds are explicitly distinguished below:

| Milestone ($N$) | Mode | Build | Duration (`n = 1`) | Peak RAM (`PeakWorkingSet64`) | `gc_cycles` | `"FIBC"` v1 `SHA-256[:12]` |
|---:|---|---|---:|---:|---:|---|
| `1B` | Fermat | `pre-PGO` | `0.695 s` | `1.651 GiB` | `0` | `c084099bdc04` |
| `10B` | Fermat | `pre-PGO` | `7.374 s` | `9.977 GiB` (`+4.63% <= +5%`) | `0` | `725499faec5b` |
| `50B` | NTT Direct | `post-PGO` | `50.710 s` | `20.229 GiB` (`<= 41 GiB`) | `—` | `684aaf382834` |
| `100B` | NTT Direct | `post-PGO` | `104.375 s` | `40.511 GiB` (`<= 41 GiB`) | `—` | `a958718e6c54` |
| `100B` | NTT Compact (`-memory-limit 44G`) | `post-PGO` | `130.519 s` | `28.335 GiB` (`<= 32 GiB`) | `—` | `a958718e6c54` |

## PGO Profile (`cmd/fibcalc/default.pgo`)

Generated directly from v6.0.0 (`253,372` bytes) and ABBA-validated (`-pgo=off` vs `-pgo=auto`) at **`-2.59%` geomean** (`0` regressions `> +2%`), with `0` AVX-512 `zmm` instructions verified across all module symbols (`1,076` symbols during J7).

## Three-Tier Arithmetic Thresholds & Memory Tuning

### Engine Thresholds & Cache Parameters (`internal/arith`, `internal/fib`)

| Parameter / Tier | Value / Condition | Source |
|---|---|---|
| **Tier 1 Mul (`basicMul` / Karatsuba)** | `ny < 40` limbs → `basicMul`; `ny >= 40` limbs → symmetric Karatsuba (`karatsubaThreshold = 40`) | `internal/arith/karatsuba.go` |
| **Tier 1 Sqr (`basicMul` / `basicSqr` / Karatsuba)** | `n < 12` → `basicMul`; `12 <= n <= 80` → `basicSqr`; `n > 80` → `karatsubaSqr` | `internal/arith/karatsuba.go` |
| **Tier 2 Fermat FFT (`FFTThreshold`)** | `0` = **`220,000` bits** uniformly on 32-bit and 64-bit targets (`-1` disables FFT); active while combined limbs `< 192 << 20` | `internal/arith/nat.go`, `internal/fib/types.go`, `internal/cli/config.go` |
| **Fermat Recursive Negacyclic FFT** | `DefaultFermatRecLimbs = 704` limbs (bump-hosted $O(n \log n \log \log n)$ recursion) | `internal/arith/nat.go`, `fermat.go` |
| **Tier 3 3-Prime 64-bit 5-Smooth NTT** | Combined limbs `>= 192 << 20` (`201,326,592` limbs = `1,536 MiB`); 4-step Bailey + 192-bit 2-pass parallel Garner CRT | `internal/arith/nat.go`, `ntt_*.go` |
| **NTT Plan LRU Cache** | `64 MiB` cap (`DefaultNTTPlanCacheBytes = 64 << 20`), max `18` entries (`nttPlanCacheMaxEntries`) | `internal/arith/ntt_plan.go` |
| **NTT Memory Reclamation (`nttMaybeGC`)** | `<= 16 Mi` limbs (`16 << 20`): pooled (`0` GC); `(16 Mi, 64 Mi)`: `runtime.GC()`; `>= 64 Mi` (`64 << 20`): `debug.FreeOSMemory()` | `internal/arith/ntt_3p64.go` |
| **Parallelism (`ParallelThreshold`)** | `0` = adaptive: `0` (`1` CPU), `16,384` bits (`2..16` CPUs), `32,768` bits (`> 16` CPUs); `-1` disables parallelism; Fermat outer-parallel window `(1M, 4M]` bits | `internal/cli/config.go`, `internal/fib/types.go` |
| **Strassen-Winograd (`StrassenThreshold`)** | `0` = adaptive: `1,024` bits (`>= 4` CPUs), `2,048` bits (`< 4` CPUs); negative values rejected (`exit 4`) | `internal/cli/config.go`, `internal/fib/types.go` |

### Memory Budget & Direct vs Compact Mode (`-memory-limit`)

- **Two-regime `EstimateMemory`** (`internal/fib/budget.go`): Transitions at `NTTBudgetKneeBytes = 1536 << 20` (`1,536 MiB`, aligned with `DefaultNTTThresholdLimbs * 8`), yielding **`15.81 GiB`** at `10B`, **`28.26 GiB`** at `50B`, and **`37.51 GiB`** at `100B`.
- **Automatic Compact selection**: Setting `0 < -memory-limit < 48G` (`CompactNTTMemoryThreshold = 48 << 30`) automatically switches `MulNTTFinal` to 1-level Karatsuba `N/2` Compact mode (`SqrNTT` remains Direct), cutting `F(100B)` peak RAM from `40.511 GiB` to `28.335 GiB` (`<= 32 GiB`).
- **Monotone `GCController`**: Disables GC (`GOGC = -1`, `gc_cycles = 0` through Fermat `10B`) for `n >= 1,000,000` in `auto` mode while preserving any explicit user `GOMEMLIMIT`.

## Benchmark Suites

All 5 benchmark families in the module can be run independently:

```bash
go test -bench=BenchmarkFibonacci         -benchmem -run='^$' ./internal/fib/
go test -bench=BenchmarkNTT               -benchmem -run='^$' ./internal/arith/
go test -bench=BenchmarkArithTier1        -benchmem -run='^$' ./internal/arith/
go test -bench=BenchmarkFIBC              -benchmem -run='^$' ./internal/fibc/
go test -bench=BenchmarkFormatScientific  -benchmem -run='^$' ./internal/fibc/
```

See also [`algorithms/COMPARISON.md`](algorithms/COMPARISON.md) and [`algorithms/FFT.md`](algorithms/FFT.md#fft-routing).
