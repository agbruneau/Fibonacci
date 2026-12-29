# Performance Guide

## Overview

This document describes the optimization techniques used in the Fibonacci Calculator and provides advice on achieving the best performance on your hardware.

## Reference Benchmarks

### The only throughput baseline this repo carries

`docs/audits/bench-baseline.txt` is the **only whole-calculator throughput
baseline** tracked in the repository — the file `benchstat` compares against.
Two other dated pairs of files time whole calculators without being gate
baselines: the [scale curves](#scale-curve-2026-12-v510)
(`bench-scale-2026-12.txt` and historical `bench-scale-2026-09.txt`) and the
GMP references (`bench-gmp-2026-12.txt` and historical `bench-gmp-2026-09.txt`,
read in [algorithms/GMP.md § Performance](algorithms/GMP.md#performance)). The
rest of [`docs/audits/`](audits/) holds targeted ABBA/A/B runs (Takahashi
2-squaring duel `bench-takahashi-2026-12.txt`, `DefaultFFTThreshold` sweep
`bench-fft-threshold-2026-12.txt`, dynamic threshold removal, FFT cache, pool
memclr, micro-benchmark stability) and resident-memory / CLI wall-clock readings
(`mem-baseline-2026-12.txt`, `mem-baseline-2026-09.txt`).

**Active baseline (`2026-12-23`, commit `3ee7735`, `go1.27.5 linux/amd64`).**
[`docs/audits/bench-baseline.txt`](audits/bench-baseline.txt) was refreshed on
`2026-12-23` after the `bigfft`/`fibc` pooling wave and `github.com/agbruneau/Fib/CPU`
PGO regeneration (`go1.27.5 linux/amd64`, Intel Core Ultra 9 275HX, `GOMAXPROCS=24`,
1× warm-up discarded then `-count=8 -benchtime=3x`): geomean **`1.825 ms`** (`−0.21 %` vs `5b93e9a`),
**`680.8 KiB`** (`−6.43 %`), and **`216.1 allocs/op`** (**`−41.51 %`**):

| N | Fast Doubling | Matrix Exp. | FFT-Based |
|---|---|---|---|
| 100,000 | **84.63 µs** / 15.53 KiB, 13.5 allocs | 215.6 µs / 80.76 KiB, 76.5 allocs | 441.4 µs / 131.4 KiB, 236.0 allocs |
| 1,000,000 | **1.774 ms** / 348.3 KiB, 73.0 allocs | 3.175 ms / 1.064 MiB, 152.5 allocs | 2.112 ms / 697.3 KiB, 397.5 allocs |
| 10,000,000 | **10.84 ms** / 7.401 MiB, 781.5 allocs | 18.80 ms / 13.18 MiB, 1,088.5 allocs | 11.53 ms / 6.879 MiB, 1,118.5 allocs |

**Prior `ADR-0016` baseline (`2026-12-08`, commit `5b93e9a`).**
Medians of 8 samples × `-benchtime=3x` after 1 discarded warm-up pass
(`go1.27.4 linux/amd64`, Intel Core Ultra 9 275HX, `GOMAXPROCS=24`, commit `5b93e9a` +
PGO), alongside the controlled pre/post delta vs
`a3e9b13` on the same idle host (`docs/audits/audit-et-bench-2026-12-08.md`, archived in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)):

| N | Fast Doubling | Matrix Exp. | FFT-Based |
|---|---|---|---|
| 100,000 | **82.41 µs** (−32.86 %) / 10.71 KiB, 13.0 allocs | 214.6 µs (~) / 81.53 KiB, 76.5 allocs | 497.6 µs (~) / 140.2 KiB, 554.5 allocs |
| 1,000,000 | **1.828 ms** (~) / 306.7 KiB, 131.5 allocs | 3.155 ms (−20.00 %) / 1.455 MiB, 215.0 allocs | 2.217 ms (−10.77 %) / 1.432 MiB, 1.029k allocs |
| 10,000,000 | **10.84 ms** (−15.88 %) / 6.180 MiB\*, 1.633k allocs | 16.74 ms (−35.19 %) / 15.43 MiB, 1.964k allocs | 11.23 ms (−16.80 %) / 6.801 MiB\*, 2.489k allocs |
| **Geomean vs `a3e9b13`** | **sec/op: −15.98 %** (2.177 ms → 1.829 ms) | **B/op: −3.96 %** (757.5 KiB → 727.5 KiB) | **allocs/op: −43.40 %** (652.7 → 369.4) |

*(Controlled Phase 4 `benchstat` pair `a3e9b13` vs `5b93e9a` in `audit-et-bench-2026-12-08.md` §3.1:
geomean `sec/op` **−15.78 %** (`2.177 ms → 1.834 ms`) and `allocs/op` **−43.01 %** (`652.7 → 371.9`).
\*At `10M`, the higher `B/op` reflects the outer-parallel `(1M, 4M]` worker bump and `detachedResult`,
offset by −12.6 % to −17.4 % lower latency at `10M` and **−66.4 % `B/op`** at `100M` in `pprof`.)*

### Hybrid Fermat + 3-Prime 64-bit `5-smooth` NTT Scale Benchmarks (`100M..100B`, `2026-12-15`, `ADR-0017`)

Measured serially without contention (`0 CU`, `0` swap, `Intel Core Ultra 9 275HX` 24C/24T, 63.38 GiB DDR5, WSL2 `52G` RAM `go1.26.1` and native Windows 11 `go1.27.5` post-`wsl --shutdown`). All four giant milestones (`1B`, `10B`, `50B`, `100B`) match `GPU/` (`fibtitan` CUDA, formerly `FibCPUGPU`) `SHA-256` `"FIBC"` v1 **64/64 exact**:

| N | Mode | WSL2 `calc` / `wall` (`bin`) | WSL2 `VmHWM` | Win `calc` / `wall` | Win `PeakWS` | `SHA-256[:12]` |
|---:|---|---:|---:|---:|---:|---|
| `100M` | Fermat (`gc=0`) | `81 ms` / `0.11 s` | `0.11 GiB` | `69 ms` / `111 ms` | `0.14 GiB` | `db66424f296e` |
| `1B` | Fermat (`gc=0`) | `836 ms` / `0.89 s` (`bin 939 ms`) | `1.22 GiB` | `718 ms` / `771 ms` | `1.24 GiB` | `c084099bdc04` |
| `10B` | Fermat (`gc=0`) | **`8.781 s`** / `8.96 s` (`bin 9.97 s`) | `10.51 GiB` | **`8.130 s`** / `8.46 s` | `9.81 GiB` | `725499faec5b` |
| `50B` | NTT Direct | `59.572 s` / **`58.36 s`** | `23.27 GiB` | `1m 02.65 s` / `62.78 s` | `20.22 GiB` | `684aaf382834` |
| `50B` | NTT Compact (`-memory-limit 36G`) | `1m 15.36 s` / `1m 13.65 s` | `15.77 GiB` | — | — | `684aaf382834` |
| **`100B`** | **NTT Direct** | `2m 00.55 s` / **`1m 59.78 s`** (`2129%` CPU) | **`40.39 GiB`** | **`2m 13.40 s`** / `133.69 s` | **`40.41 GiB`** | **`a958718e6c54`** |
| **`100B`** | **NTT Compact (`-memory-limit 44G`)** | `2m 40.42 s` / **`2m 35.72 s`** | **`28.32 GiB`** | — | — | **`a958718e6c54`** |
| `100B` | NTT Compact (`-memory-limit 40G`) | `2m 38.65 s` / `2m 34.89 s` | `31.37 GiB` | — | — | `a958718e6c54` |

*(Before `ADR-0017`, `10B` took `13.56 s` in binary `"FIBC"` v1 streaming and `10.66 s` WSL2 / `8.80 s` Win calc, while `50B` and `100B` OOM'd past `128 GiB` on pure Fermat FFT.)*

### AMD64 BMI2/ADX NTT & 192-bit Garner Assembly Kernels (`2026-12-28`, `ADR-0018`)

Measured with double-order ABBA `benchstat` (`-count=8`, `n=8`, `p < 0.01`, `0 CU`, `windows/amd64`,
Intel Core Ultra 9 275HX, `GOMAXPROCS=24`, toggling `FIBCALC_BENCH_NTT_MODE=baseline` vs `asm`
via runtime `golang.org/x/sys/cpu` BMI2/ADX dispatch; full 20-kernel decision matrix in
[`docs/adr/0018-ntt-asm-amd64-arm64.md`](adr/0018-ntt-asm-amd64-arm64.md)):

- **Isolated NTT & 192-bit Garner kernels (`BenchmarkNTTKernel`, `20/20` kept, `0` removed)**:
  geomean `4.715 µs → 2.039 µs` (**`−56.75 %`**, **`2.31×`** faster, all `20/20` kernels at
  `p = 0.000`, individual gains from `−35.09 %` on `PointwiseSqr/P3` to `−68.74 %` on
  `DIFSmallStages/P1`; `GarnerStage1X2` `−58.16 %`, `GarnerCarryPass1Chunk` `−63.76 %`).
- **End-to-end 3-prime 64-bit NTT (`BenchmarkNTT`, `4K`/`32K`/`128K` words, Direct & Compact)**:

| Size | `SqrNTTTo` (baseline → BMI2/ADX) | `MulNTTFinalTo_Direct` | `MulNTTFinalTo_Compact` | `p` (`n=8`) |
|---|---:|---:|---:|---:|
| `4K` words | `1.385 ms → 0.825 ms` (**`−40.44 %`**) | `1.935 ms → 1.166 ms` (**`−39.73 %`**) | `3.181 ms → 2.083 ms` (**`−34.52 %`**) | `0.000` |
| `32K` words | `4.526 ms → 3.337 ms` (**`−26.27 %`**) | `6.478 ms → 4.727 ms` (**`−27.03 %`**) | `11.754 ms → 8.784 ms` (**`−25.27 %`**) | `0.000` |
| `128K` words | `9.121 ms → 7.081 ms` (**`−22.36 %`**) | `13.35 ms → 10.19 ms` (**`−23.65 %`**) | `26.00 ms → 19.39 ms` (**`−25.41 %`**) | `0.000` |
| **Geomean (`9/9`)** | **`5.947 ms → 4.179 ms` (`−29.73 %`)** | `B/op`: **`−0.00 %`** | `allocs/op`: **`+0.01 %`** | **`9/9` `0.000`** |

- **`100K`/`1M`/`10M` non-regression (`BenchmarkFibonacci`, `n=8` ABBA)**: geomean
  `1.777 ms → 1.749 ms` (**`−1.58 %`**), **`0/9` regressions** (`~`, all `p > 0.05`).
- **`arm64` parity**: `arith_arm64.s` (`9` kernels) and `ntt_kernels_arm64.s` (`20` kernels)
  use baseline ARMv8 (`MUL`/`UMULH`/`ADDS`/`ADCS`/`SUBS`/`SBCS`/`CSEL`), validated by native
  `-race` execution in CI job `#11 cpu-arm64` (`ubuntu-24.04-arm`).

### Scale & Cross-Engine Benchmarks (`1M..10B`, `2026-12-08`, `ADR-0016`)

Measured serially on an idle 24-thread host (`Intel Core Ultra 9 275HX`, 8P+16E, 63.38 GiB RAM,
RTX 5080 Laptop 16 GiB VRAM, `go1.27.4`, PGO release binaries built from `5b93e9a`, **no manual
`GOMEMLIMIT`**, `FibGPU` strictly `--target local` / `0 CU`; full tables archived in
`docs/audits/audit-et-bench-2026-12-08.md` §3–§5 in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)):

- **`BenchmarkFibonacci` at `100M`** (`-count=5 -benchtime=1x`, 1x warm-up): `FastDoubling/100M-24`
  median **91.00 ms/op** (237.9 MB/op, 7,140 allocs/op); `FFTBased/100M-24` median **88.60 ms/op**
  (230.4 MB/op, 8,074 allocs/op).
- **`pprof 100M`** (`FastDoubling/100M`, `-benchtime=5s`, `a3e9b13 → 5b93e9a`): **111.67 → 79.55 ms/op**
  (**−28.8 %**), CPU parallelism **525.4 % → 802.5 %** (**+52.7 %**), **124.52 → 41.78 MB/op**
  (**−66.4 %**), **20,335 → 6,462 allocs/op** (**−68.2 %**), `allocFermatTemp`/`releaseFermat`
  removed from top 15.

**CLI PGO `wsl-fast-d` before vs after (`a3e9b13` → `5b93e9a`, no manual `GOMEMLIMIT`):**

| N | `W/R` | Base `compute_ms` med | Opt `compute_ms` med (Δ) | Opt `wall_ms` med (Δ) | Opt Max RSS (Δ) | `gc` |
|---:|---:|---:|---:|---:|---:|---:|
| 1M | 1/5 | 3.237 | **3.004** (−7.2 %) | 5.675 (−7.5 %) | 10.7 MiB (−0.9 %) | 0 |
| 10M | 1/5 | 19.814 | **14.742** (−25.6 %) | 19.444 (−16.5 %) | 28.3 MiB (+2.5 %) | 0 |
| 100M | 1/5 | 127.330 | **86.040** (−32.4 %) | 93.298 (−31.1 %) | **160.0 MiB** (−27.1 %) | 0 |
| 1B | 1/3 | 1,444.119 | **885.880** (−38.7 %) | 919.002 (−38.4 %) | **1,544.4 MiB** (−43.2 %) | 0 |
| 10B | 1/3 | 14,625.24 *(24GiB)* | **10,662.101** (−27.1 %) | **10,865.414** (−26.9 %) | **10,887.2 MiB** (−26.0 %) | **0** *(vs 2)* |

**Cross-engine median `compute_ms` (`FibCPU` PGO vs local `FibGPU`, `0 CU`):**

| N | `win-fast` (Go) | `wsl-fast` (Go) | `wsl-fft` (Go) | `wsl-gmp` (C) | `cpu-flint (T=8)` | `cuda-ntt` (5080) |
|---:|---:|---:|---:|---:|---:|---:|
| 1M | **2.60 ms** | 3.00 ms | 4.77 ms | 1.62 ms | 1.67 ms | 164.22 ms |
| 10M | **13.31 ms** | 14.74 ms | 19.31 ms | 18.08 ms | 6.64 ms | 161.34 ms |
| 100M | **72.39 ms** | 86.04 ms | 106.73 ms | 270.32 ms | 49.45 ms | 161.14 ms |
| 1B | **789.80 ms** | 885.88 ms | 1,016.74 ms | 3,147.92 ms | 500.50 ms | 234.35 ms |
| 10B | **8,795.32 ms** | 10,662.10 ms | 10,853.41 ms | 36,803.11 ms | 6,572.83 ms | 1,045.08 ms |

At `10B`, native Windows Go (`win-fast-d`, `11,156.9 MiB` PeakWS, `gc=0`) runs at **1.34×** of
multithreaded C `cpu-flint (T=8)` and **4.18× faster** than `wsl-gmp`, while `cuda-ntt` leads by
8.42× on the RTX 5080 (`cuda-cufft` cleanly hits its VRAM guard `exit 4` at `10B`: 19.56 GB > 15.78 GB free).
All five `1M..10B` outputs pass direct SHA-256 `"FIBC"` v1 cross-verification with `FibGPU`.

---

**Previous baseline (`2026-12-04`, `v5.1.0`, `PERF-15`, `ADR-0015 D7`, 2 vCPUs).**
Medians of 8 samples × `-benchtime=3x` after 1 discarded warm-up pass on the 2-vCPU
Linux host (`go1.26.1 linux/amd64`, Intel Xeon 2.30 GHz, `GOMAXPROCS=2`, commit `d861483`),
retained for historical comparison against `base-v0.txt`:

| N | Fast Doubling | Matrix Exp. | FFT-Based |
|---|---|---|---|
| 100,000 | **493.8 µs** (−43.42 %) / 10.65 KiB, 24.5 allocs | 1.052 ms (−30.89 %) / 72.99 KiB, 107 allocs | 1.605 ms (−50.97 %) / 65.35 KiB, 760.5 allocs |
| 1,000,000 | **5.885 ms** (−60.31 %) / 113.1 KiB, 129.5 allocs | 21.57 ms (−54.13 %) / 1.821 MiB, 282 allocs | 7.540 ms (−59.18 %) / 1.232 MiB, 1.149k allocs |
| 10,000,000 | **58.99 ms** (−49.70 %) / 1,010.2 KiB, 510 allocs | 143.0 ms (−50.49 %) / 15.88 MiB, 976 allocs | 60.57 ms (−49.62 %) / 1.065 MiB, 1.474k allocs |
| **Geomean vs `base-v0.txt`** | **sec/op: −50.49 %** (18.28 ms → 9.051 ms, 9/9 p ≤ 0.001) | **B/op: −71.80 %** (1.373 MiB → 396.4 KiB) | **allocs/op: −77.38 %** (1,505 → 340.4) |

*(Historical note: the superseded `baseline-2026-07-07` file ran `-count=5 -benchtime=1x`
without warm-up on a 24-thread host at 3.15 ms / 23.87 ms for Fast Doubling at 1M / 10M;
`ADR-0015 D7` standardized the baseline protocol on 1 discarded warm-up pass plus
`-count=8 -benchtime=3x` across `100K/1M/10M` to keep `benchstat` confidence intervals
tight enough for the 5 % regression gate.)*

### Scale curve (2026-12, `v5.1.0`)

`docs/audits/bench-scale-2026-12.txt` *(archived in Git history, see [`docs/audits/INDEX.md`](audits/INDEX.md))* (`PERF-15`)
records `BenchmarkFibonacci` at `100K`, `1M`, `10M` (`-count=8 -benchtime=3x` after
1x warm-up) and `100M` (`-count=5 -benchtime=1x` after 1x warm-up) on the 2-vCPU
Linux host (`go1.26.1 linux/amd64`, Intel Xeon 2.30 GHz, commit `d861483`):

| N | Fast Doubling | Matrix Exp. | FFT-Based |
|---|---|---|---|
| 100,000 | **373.7 µs ± 16 %** / 10.63 KiB, 24 allocs | 990.5 µs ± 27 % / 16.54 KiB, 50 allocs | 2.020 ms ± 24 % / 62.75 KiB, 761 allocs |
| 1,000,000 | **6.236 ms ± 5 %** / 937.3 KiB, 147 allocs | 21.47 ms ± 4 % / 1.821 MiB, 286.5 allocs | 7.805 ms ± 15 % / 180.0 KiB, 1.083k allocs |
| 10,000,000 | **60.16 ms ± 5 %** / 1,014.7 KiB, 517 allocs | 143.7 ms ± 3 % / 15.72 MiB, 982 allocs | 62.42 ms ± 2 % / 1.061 MiB, 1.475k allocs |
| 100,000,000 *(n=5)* | 881.2 ms / 425.2 MiB, 2.142k allocs | 2.905 s / 883.3 MiB, 6.604k allocs | **825.7 ms** / 418.1 MiB, 3.232k allocs |

Decade ratios on this 2-vCPU host: Fast Doubling `×16.7` (100K→1M), `×9.6` (1M→10M),
`×14.6` (10M→100M); FFT-Based `×3.9`, `×8.0`, `×13.2`. Notice that with `FFTBased`
now sharing `stateCache`, Takahashi 2-squaring, and parallelism parity (`PERF-07`,
`PERF-09`), `FFTBased/100M` slightly edges `FastDoubling/100M` on this 2-vCPU host
(`−6.30 %`, `p=0.016`, `n=5`) while `FastDoubling` wins at `100K`, `1M`, and `10M`.

### CLI Wall-Clock, Peak RSS & PGO Verification (`mem-baseline-2026-12.txt`)

*(Historical `v5.1.0` pre-`"FIBC"` v1 reading: the `FormatDecimalFast` rows below document the superseded base-10 engine before its removal in favor of `internal/fibc` + `scientific.go`.)*

Measured on fresh OS subprocesses (`go1.26.1 linux/amd64`, 2 vCPUs, PGO binary
built with regenerated `cmd/fibcalc/default.pgo`, `Parallelism=16384 bits`,
`FFT=220000 bits`; verbatim source `docs/audits/mem-baseline-2026-12.txt` archived in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)):

| N | Command (`fibcalc -n <N> ...`) | Wall Time | Peak RSS | Verified Notes (`v5.1.0` historical) |
|---|---|---|---|---|
| 10,000,000 | `-algo fast` (bare) | **0.081 s** | 24.1 MiB | Summary only (6,942,418 bits) |
| 10,000,000 | `-algo fast -d` (no `-c`) | **0.088 s** | 24.7 MiB | O(1) scientific metadata (+7 ms vs bare) |
| 10,000,000 | `-algo fast -d -o out10m.txt` | **0.759 s** | 129.7 MiB | Historical `v5.1.0` base-10 export (removed in `"FIBC"` v1 migration) |
| 10,000,000 | `-algo fast -q > q10m.txt` | **0.774 s** | 124.4 MiB | Historical `v5.1.0` base-10 stdout (now `-format bin -q` emits `"FIBC"` v1) |
| 10,000,000 | `--algo all -log-level debug` | **0.321 s** | 91.0 MiB | **`gc_cycles=0`** on all 3 calculators |
| 100,000,000 | `-algo fast` (bare) | **0.882 s** | 203.4 MiB | Summary only (69,424,191 bits) |
| 100,000,000 | `-algo fast -d` (no `-c`) | **0.892 s** | 203.7 MiB | O(1) scientific metadata (+10 ms vs bare) |
| 100,000,000 | `-algo fast -d -o out100m.txt` | **18.881 s** | 1,530.2 MiB | Historical `v5.1.0` base-10 export (removed in `"FIBC"` v1 migration) |
| 100,000,000 | `-algo fast -q > q100m.txt` | **16.541 s** | 1,525.2 MiB | Historical `v5.1.0` base-10 stdout (now `-format bin -q` emits `"FIBC"` v1) |
| 100,000,000 | `--algo all -log-level debug` | **4.811 s** | 883.1 MiB | **`gc_cycles=0`** on all 3 calculators |

ABBA PGO check (`-pgo=off` vs `-pgo=auto`, `cmd/fibcalc/default.pgo` with 411.16 s CPU
samples): `CLI/10M-fast` `91.72 ms → 87.88 ms` (`−4.19 %` median, `~ p=0.105`, `n=10`),
`CLI/100M-fast` `899.7 ms → 883.3 ms` (**`−1.83 %`**, `p=0.004`, `n=6`), geomean
**`−3.02 %`** with 0 regressions.

### Scale curve: four sizes, one host

*(Historical `v5.0.0` reference, `2026-09-23`, 24 threads.)*
`docs/audits/bench-scale-2026-09.txt` *(archived in Git history, see [`docs/audits/INDEX.md`](audits/INDEX.md))* (EVAL-09)
times `BenchmarkFibonacci` at N = 100K, 1M, 10M and 100M for the three
calculators on a 24-thread Windows 11 host (`go1.27.0 windows/amd64`, Intel Core
Ultra 9 275HX, commit `751c1cc`, `-count=10 -benchtime=1x`, pre-Takahashi / pre-`v5.1.0`).
Host, OS, Go version, and code all differ from the 2026-12 Linux 2-vCPU runs above, so
the two curves are not cross-comparable:

| N | Fast Doubling | Matrix Exp. | FFT-Based |
|---|---|---|---|
| 100,000 | **143.2 µs ± 46 %** / 54.12 KiB | 342.8 µs ± 24 % / 382.7 KiB | 876.7 µs ± 25 % / 523.7 KiB |
| 1,000,000 | **3.972 ms ± 27 %** / 1.270 MiB | 8.341 ms ± 8 % / 6.150 MiB | 5.853 ms ± 17 % / 5.157 MiB |
| 10,000,000 | **32.28 ms ± 13 %** / 16.63 MiB | 35.23 ms ± 5 % / 84.95 MiB | 36.53 ms ± 13 % / 29.52 MiB |
| 100,000,000 | **193.2 ms ± 11 %** / 561.5 MiB | 351.4 ms ± 19 % / 1.059 GiB | 272.0 ms ± 3 % / 347.1 MiB |

### Running Benchmarks

```bash
# Run all benchmarks
go test -bench=. -benchmem ./internal/fibonacci/

# Benchmark specific algorithm (sub-benchmarks of BenchmarkFibonacci)
go test -bench='BenchmarkFibonacci/FastDoubling' -benchmem -run='^$' ./internal/fibonacci/

# Benchmark with specific iteration count
go test -bench='BenchmarkFibonacci/FastDoubling' -benchtime=5x -run='^$' ./internal/fibonacci/
```

### Regression baseline (>= 5 %, local discipline)

Any commit touching `internal/fibonacci/` or `internal/bigfft/` should be
verified locally against `docs/audits/bench-baseline.txt` using
`benchstat`. The convention is: **no sub-benchmark regression > 5 %** in
`BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$`.

Since `ADR-0015 D7` (`PERF-15`), `make bench-baseline` discards a `1x` warm-up
pass and then records `-count=8 -benchtime=3x`:

```bash
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=1 -benchtime=1x ./internal/fibonacci/ > /dev/null
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/ > /tmp/new.txt
benchstat docs/audits/bench-baseline.txt /tmp/new.txt
```

The flags must match the baseline exactly; `make benchmark` (`-bench=.`,
no `-count`) is **not** benchstat-comparable to the baseline.

Refresh the baseline on a quiet machine when an intentional perf change
lands:

```bash
make bench-baseline                            # writes docs/audits/bench-baseline.txt
git add docs/audits/bench-baseline.txt && git commit -m 'perf(bench): refresh baseline'
```

The dynamic threshold manager was removed on 2026-09-23 (ADR-0013 D1,
EVAL-10): measured neutral at `-count=8`, with +17.9 % allocs/op at F(1M).
The measurement that decided it stays archived in
`docs/audits/bench-dtm-2026-09.txt` *(Git history, see [`docs/audits/INDEX.md`](audits/INDEX.md))*.

### Versioned benchmark snapshots (regression tracking)

To compare performance across Git revisions on the **same machine**, use a fixed command and record the environment:

1. **Record a snapshot** (writes `build/bench/snapshot-*.txt` with `go version`, full Git SHA, and benchmark output):

   ```bash
   make bench-versioned
   ```

   This runs `go test` with fixed flags: `-bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -count=3 -benchtime=2s ./internal/fibonacci/`.

2. **Annotate the result**: note the Git tag or commit (`git rev-parse HEAD`) in your changelog or ticket when you archive a snapshot. Single-run numbers are noisy; compare trends only on an idle machine, same flags, same `GOMAXPROCS` if you tune it.

3. **CHANGELOG** (optional): add a one-line entry such as
   `Perf: benchmark snapshot @ <SHA> — FastDoubling ns/op ±X% vs previous main` when you publish a measured change.

## Hardware heuristic defaults

When CLI thresholds are left at **0** (auto) and no valid v5 calibration profile is loaded, FibCalc applies `internal/config.ApplyAdaptiveThresholds`, which calls `EstimateOptimalParallelThreshold`, `EstimateOptimalFFTThreshold`, and `EstimateOptimalStrassenThreshold` (realigned to empirical crossovers in `PERF-05` and `PERF-14`):

- **Parallel (`parallelThresholdFromCPUCount`)**: `0` (single-core sequential), **`16,384` bits** (`2–16` CPUs), **`32,768` bits** (`> 16` CPUs). SIMD no longer subtracts from the parallel threshold (`ANOM-07`).
- **FFT (`estimateFFTThresholdForHeuristic`)**: **`220,000` bits** on 64-bit targets (`DefaultFFTThreshold`, calibrated by `docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](audits/INDEX.md)), **`110,000` bits** on 32-bit targets.
- **Strassen (`estimateStrassenThresholdForHeuristic`)**: **`1,024` bits** (`>= 4` CPUs), **`2,048` bits** (`< 4` CPUs).

Cached calibration profiles store `cpu_heuristic_key` and use **profile format v5** (`CurrentProfileVersion = 5`, `ADR-0015 D6`) so stale or biased pre-`v5.1.0` JSON profiles are automatically invalidated — see [CALIBRATION.md](CALIBRATION.md).

## Implemented Optimizations

### 1. State Pooling

#### Problem
Fibonacci calculations for large N create millions of temporary `big.Int` objects, causing excessive garbage collector pressure.

#### Solution
Using `sync.Pool` to recycle calculation states:

```go
var statePool = sync.Pool{
    New: func() any {
        return &CalculationState{
            FK:  new(big.Int),
            FK1: new(big.Int),
            T1:  new(big.Int),
            T2:  new(big.Int),
            T3:  new(big.Int),
        }
    },
}
```

#### Impact
- Fewer allocations per calculation: in [`docs/audits/bench-baseline.txt`](audits/bench-baseline.txt)
  (`2026-12-08`, `5b93e9a`, 24 threads), Fast Doubling allocates **10.71 KiB / 13.0 allocs** at F(100K)
  and **306.7 KiB / 131.5 allocs** at F(1M), and in `pprof 100M` drops from **124.52 MB / 20,335 allocs**
  down to **41.78 MB / 6,462 allocs** (−66.4 % `B/op`, −68.2 % `allocs/op`).
- Reduced GC pause times (`gc_cycles = 0` during calculation through F(10B)).

**Calculation Arena (`~2.66×` interior slots + zero-copy `detachedResult`, `ADR-0016 D2`)**: For N > 1,000 a contiguous `CalculationArena` (`ArenaSizingForN`, portable `bits.UintSize`) pre-allocates the 5 `big.Int` backing arrays with interior slot size `w/2 + w/32 + 512` (total **`~2.66 * wordsNeeded`**, replacing the legacy `10 * wordsNeeded` budget — saving ~6 GiB at F(10B)). On the final iteration (`i == 0`), the result is allocated directly on the heap outside the arena and handed off zero-copy via `s.detachedResult` (`ReleaseStateWithResult` preserves deep-copy semantics for any other `src`).

**GC-immune `stateCache`, tiered bump pools, and 64-bit `largeWordPools` (`ADR-0016 D1`)**: Both `FastDoublingCalculator` and `FFTBasedCalculator` embed `stateCache`, retaining the last released state in an `atomic.Pointer[CalculationState]` capped via `(*BumpAllocator).Cap()` (`REV-01`) at `maxCachedArenaWords` (4M words ≈ 32 MiB) alongside its per-calculation `BumpAllocator` (4-tier `bumpAllocatorPools` `4K/64K/1M/16M`, scoped `ba.save/restore`, 3-index slicing `[lo:hi:hi]`, `EstimateTransformBumpCapacity`, and `PolyFromIntPooled`). Beyond 16M words on 64-bit targets, `largeWordPools` recycles multi-GiB slices across 20 quarter-octave buckets (`20M..512M` words, `New: nil`, never pre-warmed) guided by scoped `ReserveLargeWordCap`. All `bigfft` slice pools store pointers (0 SA6002 boxing) and clear full capacity `s[:cap]` on release (`REV-04`).

### 2. 2-Tier Adaptive Multiplication

> **Which calculators actually reach this switch is decided elsewhere.** The two tiers below
> describe `smartMultiply` itself; they are the real routing only on the `"matrix"` path. On
> `"fast"` the threshold is read one level up (`AdaptiveStrategy.executeTakahashiStep`,
> testing `FK.BitLen() > FFTThreshold`), and on `"fft"` it is not read at all. Canonical
> description: [`algorithms/FFT.md` § FFT Routing](algorithms/FFT.md#fft-routing).

```go
func smartMultiply(z, x, y *big.Int, fftThreshold int) (*big.Int, error) {
    bx := x.BitLen()
    by := y.BitLen()

    // Tier 1: Recursive FFT multiplication (Schönhage-Strassen, see FFT.md)
    if fftThreshold > 0 && bx > fftThreshold && by > fftThreshold {
        warmFFTPoolsForOperandBits(avgOperandBits(bx, by))
        return bigfft.MulTo(z, x, y)
    }

    // Tier 2: Standard math/big (uses Karatsuba internally for large operands)
    return z.Mul(x, y), nil
}
```

| Tier | Algorithm | Complexity | Activation Threshold |
|------|-----------|------------|----------------------|
| 1a | **3-Prime 64-bit `5-smooth` 4-step Strip-Mined L2-Fused NTT** (`ADR-0017`: $P_1 = 2^{64}-2^{32}+1$ Goldilocks, $P_2 = 2^{64}-2^{40}+1$ Solinas, $P_3 = 2^{64}-241\cdot 2^{32}+1$ Montgomery, parallel 2-pass in-place Garner 192-bit CRT; Direct & Compact 1-level Karatsuba modes) | $O(n \log n)$ | **> 192M words** (`~1.50 GiB`, `~F(18.56B)`, `50B`/`100B`) |
| 1b | Recursive FFT (Schönhage-Strassen on Fermat rings, bump-hosted negacyclic recursion > **704 words**, `fermat.go`) | **$O(n \log n \log \log n)$** ([FFT.md](algorithms/FFT.md#complexity-analysis)) | **> 220,000 bits** up to `192M` words (`PERF-14`, 110,000 on 32-bit) |
| 2 | Standard `math/big` | O(n^2) / O(n^1.585) | Below FFT threshold |

**NTT Memory Transition & Direct vs. Compact Final Modes (`ADR-0017 D3`)**: Upon entering the NTT regime (`> 192M` words) and before the final giant product (`releaseArenaBeforeGiantFinal`), FibCalc releases `BumpAllocator` (`DiscardBumpAllocator`), purges `largeWordPools` (`PurgeLargeWordPools()`), and runs `runtime.GC(); debug.FreeOSMemory()`. Inside the NTT kernel, operands `x`/`y` are released early at Prime 3 and `debug.FreeOSMemory()` runs above `64M` words (`nttOSFreeThresholdWords`). By default (or when `--memory-limit >= 48G`), the **Direct** mode runs (`40.39 GiB` VmHWM / `1m 59.78 s` at `100B`); when `0 < --memory-limit < 48 GiB`, the **Compact** mode (1-level Karatsuba half-size `N/2`) activates automatically (`28.32 GiB` VmHWM / `2m 35.72 s` at `100B` under `-memory-limit 44G`).

### 3. Multi-core Parallelism & Takahashi 2-Squaring

Both `FastDoublingCalculator` and `FFTBasedCalculator` run **Takahashi's 2-squaring recurrence** (2 squarings per interior bit via `executeParallel2` with inline caller execution, **2-pass parallel `takahashiCombine`** (`ADR-0017`, further accelerating `10B` to `8.78 s` WSL2 / `8.13 s` Win) + $O(1)$ `addTwoInPlace`/`subTwoInPlace`, 1 multiplication on the final bit `i == 0` for both even and odd `n`, preceded by `advanceUint64Prefix` for leading MSB bits).

#### Considerations

- **Activation threshold**: `DefaultParallelThreshold` = **16,384 bits** (library default, aligned with empirical crossover); CLI heuristic **`16,384` bits** (`<= 16` CPUs) / **`32,768` bits** (`> 16` CPUs)
- **Internal FFT parallelism (`ADR-0016 D3`)**: `maxParallelFFTDepth = max(3, ceil(log2(GOMAXPROCS)))` (`5` on 24 threads, guarded by `minDeepParallelWords = 4,096`) with lock-free atomic work-stealing (`parallelSteal`) to balance hybrid P-cores and E-cores, plus parallel `prepareTransformInput` and 2-phase `IntTo`
- **Outer parallel FFT window**: enabled strictly in **`(ParallelFFTThreshold = 1,000,000, ParallelFFTMaxBits = 4,000,000]` bits** (`F(10M)` steps overlap in L3 for 5–14 % speedup; above `4M` bits `bigfft` saturates all 24 cores internally without duplicating multi-GiB bump/PolValues buffers)

### 4. Matrix Multiplication (3-Product Fibonacci Symmetry & Strassen-Winograd)

For Fibonacci power matrices satisfying `a - d == b == c` (`isFibSymMatrix`, `ADR-0016`), `multiplyMatrixFibSymmetric` reduces `Q^r * Q^s` to **3 products** (`a1*a2`, `b1*b2`, `d1*d2` with `C12 = C21 = C11 - C22`, zero negative intermediates). For arbitrary 2×2 matrices, Strassen-Winograd (`DefaultStrassenThreshold = 1,024` bits; CLI heuristic `1,024` for `>= 4` CPUs / `2,048` for `< 4` CPUs) short-circuits `P1 = 0` when `S2 == 0` or `S6 == 0` (**6–7 products**). Above `FFTThreshold`, `localFFTCache` deduplicates shared forward transforms within each matrix multiply (including `multiplyFinalMatrixEntry`) while consulting `TransformCachedWithBump` on misses, reusing `state.fftBump` (`REV-07`).

### 5. Symmetric Matrix Squaring (2-Squaring `Q^(2^i)` Invariant)

For `Q^(2^i)` matrices with tracked determinant `det = s = (-1)^(2^i)` (`knownFibDet`, `ADR-0016`), `a² = 3*b² - d² + 2*s` reduces squaring to **2 squarings (`b², d²`)**, skipping the largest square (`a²`) — driving a **−35.7 %** speedup on `MatrixExp/10M`. Arbitrary symmetric Fibonacci matrices fall back to 3 squarings (`b*(a+d) = a² - d²`), and arbitrary symmetric matrices to 4 products.

### 6. GC Controller (Non-STW `runtime/metrics` & Monotonic OOM Floor)

For large calculations (`N >= 1M`), `GCController` (`internal/fibonacci/memory/gc_control.go`) suppresses heap-growth-triggered GC (`debug.SetGCPercent(-1)`). Since `ADR-0015 D5` and `ADR-0016 D2`:

- **Non-STW telemetry**: all `runtime.ReadMemStats` calls are replaced by `runtime/metrics.Read` (`/memory/classes/total:bytes`, `/memory/classes/heap/objects:bytes`, `/gc/cycles/total:gc-cycles`), with heap/GC-cycle debug sampling gated on `logger.Enabled(ctx, slog.LevelDebug)`.
- **Monotonic OOM floor & instance safety**: `safeLimit = max(saturatingScaleSysBytes(sysBytes), saturatingDouble(EstimateMemoryUsage(gc.n).TotalBytes))` is installed when no explicit user `GOMEMLIMIT` is set, raised monotonically (`gcAppliedLimit`) when a larger concurrent `Begin()` overlaps a smaller one, guarded by per-instance `begun atomic.Bool`, and preserves deferred `runtime.GC()` (`gcAggressivePending`) across mixed `aggressive`+`auto` runs.
- **Pool-preserving exit**: synchronous `runtime.GC()` in `End()` runs **only** under `GCModeAggressive` (`last && (gc.mode == GCModeAggressive || gcAggressivePending)`), keeping `bigfft` pools warm in `auto` mode.

Verified in `docs/audits/audit-et-bench-2026-12-08.md` *(Git history, see [`docs/audits/INDEX.md`](audits/INDEX.md))* with `GODEBUG=gctrace=1`: **`gc_cycles = 0`** during calculation on `100M`, `1B`, and **`10B`** without any manual `GOMEMLIMIT` (and across `--algo all` at `10M`/`100M` in `mem-baseline-2026-12.txt`).

| Mode | Activation | Behavior |
|------|-----------|----------|
| `auto` (default) | N ≥ 1,000,000 | Disable GOGC during calculation; restore without forcing `runtime.GC()` |
| `aggressive` | Always | Disable GOGC regardless of N; force `runtime.GC()` on last exit |
| `disabled` | Never | Standard GC behavior |

> **Note — concurrent comparison (`--algo all`).** When several calculators run in parallel (each with its own `GCController`), GC disable/restore is serialized by a package-level refcount (`gcGlobalMu`/`gcActiveDepth`/`gcSavedPercent`/`gcSavedMemLimit`) and panic-safe `WithGC`. See [`docs/adr/0005-gc-control-concurrent.md`](adr/0005-gc-control-concurrent.md) and [`docs/adr/0015-perf-audit-2026-12-decisions.md`](adr/0015-perf-audit-2026-12-decisions.md) (`D5`).

### 7. Memory Budget Estimation

Pre-calculate estimated memory usage before starting with `--memory-limit`:

`memory.EstimateMemoryUsage(n)` (`internal/fibonacci/memory/budget.go`) is the sole
source of these numbers. Since `ADR-0016 D2` and **`ADR-0017 D4`**, it computes `bytesPerFib = (⌊n × log2 φ / 64⌋ + 1) × 8`
and uses a 2-regime sequential monotone model with knee **`NTTBudgetKneeBytes = 1536 MiB`** (`~F(18.56B)`, aligned with `bigfft.DefaultNTTThresholdWords()*8`):
- **Below `1536 MiB` (`0..18.55B`, bit-identical to `ADR-0016 D2` on `0..10B`)**: linear state/FFT/overhead terms (`state = 6×`, `fft = 10×`, `overhead = 2×`) plus physically capped subsystems (`cache = min(48×, 512 MiB)` and pool-warming `min(114×, 768 MiB)`) plus the flat **10 MiB** floor for `n > 93` (`15.81 GiB` at `10B`, `28.25 GiB` at `18.55B`).
- **Above `1536 MiB` (`18.56B..200B+`, `ADR-0017 D4` addendum)**: 2-regime monotone envelope (`state = max(6×knee, 1×result)`, `fft = max(10×knee, 3×result)`, `overheadLin = 2×knee`, `4×` asymptotic slope), bounding **Compact** mode (`28.26 GiB` at `50B`, `37.51 GiB <= 40 GiB` at `100B` vs `<= 31.4 GiB` actual VmHWM, `68.91 GiB` at `200B`) while intentionally lying below measured **Direct** VmHWM (`40.39 GiB`) at `100B`; `>= 48G` or no limit runs **Direct** mode.

| N | Estimated Peak Memory (`ADR-0016 D2` / `ADR-0017 D4`) |
|---|---|
| 1M | ~24.9 MB |
| 10M | ~159.0 MB |
| 100M | ~1.3 GB |
| 1B | ~2.7 GB |
| 5B | ~8.5 GB |
| 10B | ~15.81 GiB |
| 50B | ~28.26 GiB |
| 100B | ~37.51 GiB |

Measured on the live binary (`5b93e9a`, `2026-12-08`):
`fibcalc -n <N> -memory-limit 1K -algo fast` prints the estimate in its refusal
message, e.g. at N=10B `State: 4.8 GB, FFT: 8.1 GB, Cache: 512.0 MB, Overhead: 2.4 GB, Total: 15.8 GB exceeds limit 1K.`
(`ParseMemoryLimit` supports `K`/`M`/`G`/`T` suffixes.)

> **Safety bound (`ADR-0016 D2`).** The estimate stays deliberately conservative (above actual peak
> RSS across `100K..10B`) so `--memory-limit` rejects workloads that will not fit while allowing
> `F(10B)` under realistic limits (`--memory-limit 24G`/`32G`). Raw measurements archived in Git history (see [`docs/audits/INDEX.md`](audits/INDEX.md)):
> `docs/audits/audit-et-bench-2026-12-08.md`,
> `docs/audits/mem-baseline-2026-12.txt` and
> `docs/audits/mem-baseline-2026-09.txt`.

If the estimate exceeds the limit, the tool exits immediately with exit code 4 (`MemoryError`) before allocating the arena.

### 8. Streaming Lists, Ranges & Binary `"FIBC"` v1

Since the 100% binary `"FIBC"` v1 convergence, `fibcalc` eliminates all base-10 conversion and the legacy `--last-digits` / `modular.go` path in favor of:

- **Canonical binary output (`-format bin`, `internal/fibc`, `ADR-0017 D5`)**: streams a 24-byte little-endian header plus normalized `uint64_le` limbs (`"FIBC"` v1 for `fib`, `"LUCC"` v1 for `lucas`, bi-frame stream for `pair`) over a **`256 KiB` `StreamWriter`** writing `4×`-unrolled `4,096`-word batches (`binary.LittleEndian.PutUint64`, **`0 unsafe`**), matching `GPU/` (`fibtitan`) byte for byte (`10B` binary streaming `9.97 s` in WSL2 vs `13.56 s` previously).
- **Streaming lists and ranges (`-list`, `-range`)**: computes `0..N`, contiguous ranges `A..B` (initialized by one Fast Doubling call followed by in-place binary additions on 2 rolling buffers in $O(B)$ RAM), or arbitrary index lists `n1,n2,...` in `none`, `bin`, or `sci` formats.

```bash
fibcalc -n 1000000 -algo fast -format bin -q > f1m.fibc
fibcalc -list 0..10000 -format sci -precision 7 -q
```

### 9. CLI Formatting, Indicators & Output (`scientific.go`, `internal/fibc`)

- **$O(1)$ scientific formatting through `F(10B)+` (`internal/bigfft/scientific.go`)**: `bigfft.FormatScientific` / `AppendScientificWords` (relayed through `fibonacci` → `orchestration` → `cli`) format any non-negative integer in $O(1)$ using exact `uint128` (`bitLen <= 128`) or directed-rounding 384-bit interval arithmetic with decoupled `int64` binary exponents (`1..34` significant digits, IEEE half-to-even rounding, zero `float64`, zero base-10 conversion). Used by `-format sci`, `-c`, `-v`, and `-d`.
- **Atomic file export (`-o`)**: writes `"FIBC"` v1 binary frames (`-format bin`) or $O(1)$ scientific output via a temporary file + `os.Rename`.
- **Parallel L1-tiled indicators (`internal/metrics`)**: pure stdlib (`0` internal imports), processing L1 tiles in parallel above 32,768 chunks while staying sequential at 0 allocs below the threshold.
- **Non-STW TUI telemetry (`internal/tui`)**: samples heap/GC metrics every 500 ms via `runtime/metrics`, tags `TickMsg`/`MemStatsMsg`/`SysStatsMsg` with `Generation`, stores styles in `atomic.Pointer[tuiStyles]`, and commits log viewport flushes in `Update`.

### 10. Profile-Guided Optimization (`cmd/fibcalc/default.pgo`)

`cmd/fibcalc/default.pgo` was refreshed on `2026-12-23` for the `github.com/agbruneau/Fib/CPU` module path (`72,226` bytes; replacing the prior `2026-12-08` `ADR-0016` `402,411`-byte profile). Both Windows and WSL2 `-pgo=auto` / `-pgo=cmd/fibcalc/default.pgo` builds and the reproducible `CPU/Dockerfile` + SLSA release workflow consume it automatically.

## Tuning Guide

### Automatic Calibration

The calibration system (`internal/calibration`) tests different thresholds and determines optimal values for your hardware:

```bash
# Full threshold sweep (warm-up + 3 interleaved trials, saves v5 ~/.fibcalc_calibration.json)
fibcalc --calibrate

# Quick startup calibration with cached-profile fallback
fibcalc --auto-calibrate
```

> The programmatic entry point is `calibration.RunCalibration(ctx, out, rep, calculatorRegistry, profilePath, progressDisplay) int`; see [CALIBRATION.md](CALIBRATION.md) for the full API and the 3-tier fallback.

### Configuration Parameters

#### Algorithm Thresholds

| Parameter | Library Default | CLI Heuristic | Description |
|-----------|-----------------|---------------|-------------|
| `ParallelThreshold` | **16,384 bits** | **16,384** (`<=16` CPU) / **32,768** (`>16` CPU) | Parallelism activation threshold (`PERF-05`, `ADR-0016`) |
| `FFTThreshold` | **220,000 bits** | **220,000** (64-bit) / **110,000** (32-bit) | FFT multiplication threshold (`PERF-14`) |
| `StrassenThreshold` | **1,024 bits** | **1,024** (`>=4` CPU) / **2,048** (`<4` CPU) | Strassen algorithm threshold (`PERF-05`, `ADR-0016`) |

#### FFT Cache Settings

| Parameter | Default | Description |
|-----------|---------|-------------|
| `FFTCacheMinBitLen` | 100,000 bits | Minimum operand bit length to cache FFT transforms |
| `FFTCacheMaxEntries` | `clamp(2*bits.Len64(n), 64, 4096)` (256 if `n==0`) | Maximum number of cached FFT transforms |
| `FFTCacheEnabled` | `true` | Enable/disable FFT transform caching (domain-separated `hash/maphash` keyed with `p.M` & chunk lengths, `REV-14`) |
| (no option) `MaxBytes` | `min(48 × size(F(n)), 512 MiB)` | Byte ceiling on the whole cache, capped at `FFTCacheMaxBytesCap = 512 MiB` (`ADR-0016 D5`) |

**Cache reach is path-specific — `"fast"` and `"fft"` doubling steps never touch it.** Only `"matrix"` (`localFFTCache` → `TransformCachedWithBump` and `smartMultiply`/`smartSquare` → `bigfft.MulTo`/`SqrTo`), `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go` consult the global `TransformCache`.

#### FFT Parallelism (bigfft package)

| Variable (unexported atomic) | Accessor | Default | Description |
|----------|----------|---------|-------------|
| `parallelFFTRecursionThreshold` | `bigfft.GetParallelFFTRecursionThreshold()` | 4 | Minimum FFT size (log2) for parallel recursion |
| `maxParallelFFTDepth` | `bigfft.GetMaxParallelFFTDepth()` | `max(3, ceil(log2(GOMAXPROCS)))` (`5` on 24 threads) | Dynamic maximum depth of parallel FFT recursion (`ADR-0016 D3`) |

Both are `atomic.Uint64` package variables seeded in `init()`; they are runtime-configurable via `bigfft.SetFFTParallelismConfig()`.

All threshold parameters are configured via the `fibonacci.Options` struct:

```go
opts := fibonacci.Options{
    ParallelThreshold:  16_384,
    FFTThreshold:       220_000,
    StrassenThreshold:  1_024,
    FFTCacheEnabled:    boolPtr(true),
    FFTCacheMaxEntries: 256,
    FFTCacheMinBitLen:  100_000,
}
```

## Performance Monitoring

### Go Profiling

```bash
# CPU profiling
go test -cpuprofile=cpu.prof -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool pprof cpu.prof

# Memory profiling
go test -memprofile=mem.prof -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool pprof mem.prof

# Trace
go test -trace=trace.out -bench='BenchmarkFibonacci/FastDoubling' -run='^$' ./internal/fibonacci/
go tool trace trace.out
```

### Profiling the binary itself

Since 2026-09-07 (audit OBS-02) the binary writes its own pprof profiles, so a
real run — GC controller, arena and progress channel in place — can be profiled
without going through a benchmark:

```bash
fibcalc -n 50000000 -algo fast -cpuprofile cpu.prof -memprofile mem.prof
go tool pprof -top cpu.prof
go tool pprof -sample_index=alloc_space -top mem.prof
```

`-cpuprofile` covers the whole run. `-memprofile` is a heap profile written when
the run ends, after a forced `runtime.GC()`, so it shows what survives the
calculation rather than the peak.

### Escape analysis

```bash
go build -gcflags=-m ./internal/bigfft/ ./internal/fibonacci/ 2>&1 | grep -E 'reconstructRange|executeReconstruction|matrix_ops'
```

Verifies zero closure/task escapes on hot loops (`PERF-02`, `PERF-10`).

## Algorithm Comparison

### Fast Doubling (`ADR-0016` / `ADR-0017`, Hybrid Takahashi)

**Advantages**:
- Fastest general-purpose calculator across `100K..100B` (`82.41 µs`, `1.828 ms`, `10.84 ms` in `bench-baseline.txt`; `69 ms` Win / `81 ms` WSL2 at `100M`, `718 ms` Win / `836 ms` WSL2 at `1B`, **`8.13 s` Win / `8.78 s` WSL2 at `10B`** with `gc_cycles = 0`, `58.36 s` WSL2 at `50B`, and **`1m 59.78 s` WSL2 Direct / `2m 35.72 s` Compact (`28.32 GiB`) at `100B`**)
- Only **2 squarings per interior bit** (2-pass parallel `takahashiCombine`) and **1 multiply on the final bit**, with pure `uint64` leading-bit prefix and hybrid Fermat (`<= 192M` words) → 3-prime 64-bit `5-smooth` NTT (`> 192M` words) cutover
- `~2.66×` arena + zero-copy `detachedResult` + `largeWordPools` + `stateCache` + automatic Compact mode under `0 < --memory-limit < 48 GiB`

**Disadvantages**:
- More complex state management than naive matrix exponentiation

### Matrix Exponentiation (`ADR-0016`)

**Advantages**:
- Clear mathematical foundation (`Q^(n-1)`)
- Fibonacci invariants cut symmetric product to **3 products** (`isFibSymMatrix`), `Q^(2^i)` squaring to **2 squarings** (`knownFibDet`), and final bit to 2 products, with local FFT sharing and bump reuse (`MatrixExp/10M` **−35.7 %** to `16.60–16.74 ms`)

**Disadvantages**:
- Still ~1.5× slower than Fast Doubling at F(10M) (`16.74 ms` vs `10.84 ms`) and uses more memory at `100M..1B`

### FFT-Based (`ADR-0016`)

**Advantages**:
- Isolates the FFT path (`FFTOnlyStrategy`) while sharing `stateCache`, Takahashi 2-squaring, and parallelism parity
- Matches Fast Doubling closely at `100M..10B` (`88.60 ms` benchmark median at `100M`; `10.85 s` CLI at `10B`)

**Disadvantages**:
- Higher overhead at small/medium `N` (`100K`–`1M`) where `math/big` Karatsuba wins

## Advanced Optimization Tips

### 1. CPU Affinity (Linux)

```bash
# Force use of specific cores
taskset -c 0-7 <your-binary> [args]
```

### 2. Disable Frequency Scaling

```bash
# Performance mode
echo performance | sudo tee /sys/devices/system/cpu/cpu*/cpufreq/scaling_governor
```

### 3. GOMAXPROCS

```bash
# Limit number of Go threads
GOMAXPROCS=8 go test -bench=. ./internal/fibonacci/
```

### 4. Optimized Compilation

```bash
# Build with PGO (recommended; uses cmd/fibcalc/default.pgo automatically)
make build-pgo
```

## Known Limitations

1. **Memory**: `EstimateMemoryUsage` (`ADR-0016 D2` / `ADR-0017 D4`) puts `F(1B)` at `~2.7 GB`, `F(10B)` at `15.81 GiB` (`10.51 GiB` WSL2 / `9.81 GiB` Win measured with `gc=0`), `F(50B)` at `28.26 GiB` (`23.27 GiB` Direct / `15.77 GiB` Compact `36G`), and `F(100B)` at `37.51 GiB` (bounding Compact `28.32 GiB <= 32 GiB` under `-memory-limit 44G`, intentionally below Direct `40.39 GiB` WSL2 / `40.41 GiB` Win). Use `--memory-limit` to validate before starting or select Compact mode (`0 < limit < 48 GiB`).
2. **Time**: largest timed and cross-verified `N` in the repo is **`100,000,000,000` (`100B`)** (`1m 59.78 s` WSL2 wall / `2m 13.40 s` Win calc in Direct mode, `2m 35.72 s` WSL2 Compact `44G`, `SHA-256` 64/64 exact parity with `FibCPUGPU` CUDA, `ADR-0017`).
3. **FFT Contention**: Internal FFT parallelism saturates 24 threads above `4M` bits, so outer FFT parallelism is bounded to `(ParallelFFTThreshold = 1,000,000, ParallelFFTMaxBits = 4,000,000]` bits (`ADR-0016 D3`).
4. **Output format**: All base-10 conversion is removed; use `-format bin -q` for exact binary `"FIBC"` v1 interchange (`256 KiB` `4×`-unrolled writer, `0 unsafe`) or `-format sci -precision P` for $O(1)$ human-readable output, and `--memory-limit` (`K`/`M`/`G`/`T`) to guard peak memory before allocation.
