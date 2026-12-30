# Performance Guide

## Overview

This document summarizes the performance engineering, verified ABBA comparisons, large-scale ADR-0017 oracles, and regression baseline of the rewritten `[]uint64` FibCalc engine ([ADR-0019](adr/0019-native-uint64-stateless-rewrite.md)).

## Regression Baseline (`docs/audits/bench-baseline.txt`)

`docs/audits/bench-baseline.txt` is the active non-regression baseline for `./internal/fib/` (`BenchmarkFibonacci/(FastDoubling|MatrixExp)/(100K|1M|10M)`), generated via `make bench-baseline` (1× warm-up discarded, then `-count=8 -benchtime=3x` on `go1.27.5 linux/amd64`, `Intel Core Ultra 9 275HX`, `GOMAXPROCS=24`):

```bash
wsl bash -lc "cd /mnt/c/Github/Prospection/CPU_new && make bench-baseline"
```

Compare local changes against the baseline with `benchstat`:

```bash
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp)/(100K|1M|10M)$' -benchmem -run='^$' -count=1 -benchtime=1x ./internal/fib/ > /dev/null
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp)/(100K|1M|10M)$' -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fib/ > /tmp/new.txt
go run golang.org/x/perf/cmd/benchstat@v0.0.0-20260825160852-19be9d8e6c70 docs/audits/bench-baseline.txt /tmp/new.txt
```

## Cold-vs-Cold ABBA Comparison (`CPU/` v5 vs `CPU_new/`, `2026-12-30`)

Measured on `Intel Core Ultra 9 275HX` (24 logical CPUs, 63.38 GiB RAM, Windows 11 `go1.27.5`), 1 discarded `1x` warm-up + alternating `A→B→B→A` blocks (`-count=2 -benchtime=3x`, **8 samples per side**, `FFTCacheEnabled = false` on `CPU/` `MatrixExp/{1M,10M,100M}`):

### `BenchmarkFibonacci` (`CPU/` vs `CPU_new/`)

| Sub-benchmark | `CPU/` (`sec/op`) | `CPU_new/` (`sec/op`) | `sec/op` delta | `allocs/op` delta |
|---|---:|---:|---:|---:|
| `MatrixExp/100K-24` | `243.5µs ± 45%` | `215.1µs ± 42%` | `~ (p=0.105)` | `~ (p=0.061)` |
| `FastDoubling/100K-24` | `101.1µs ± 58%` | `145.7µs ± 49%` | `~ (p=0.878)` | `-21.43% (p=0.000)` |
| `FastDoubling/1M-24` | `2.223ms ± 24%` | `1.433ms ± 24%` | **`-35.54% (p=0.005)`** | `-16.49% (p=0.034)` |
| `FastDoubling/10M-24` | `12.04ms ± 6%` | `11.74ms ± 6%` | `~ (p=0.505)` | `-16.58% (p=0.007)` |
| `FastDoubling/100M-24` | `82.99ms ± 10%` | `73.73ms ± 6%` | **`-11.16% (p=0.001)`** | `-4.07% (p=0.015)` |
| `MatrixExp/1M-24` | `4.682ms ± 19%` | `4.264ms ± 26%` | `~ (p=0.195)` | `~ (p=0.136)` |
| `MatrixExp/1M→10M-24` (`10M`) | `24.56ms ± 9%` | `23.43ms ± 6%` | `~ (p=0.195)` | `-12.62% (p=0.015)` |
| `MatrixExp/100M-24` | `210.2ms ± 5%` | `201.1ms ± 11%` | **`-4.34% (p=0.050)`** | `-3.38% (p=0.000)` |
| **Geomean** | `5.823ms` | `5.452ms` | **`-6.37%`** | **`-12.92%`** |

### `BenchmarkNTT` (`CPU/internal/bigfft` vs `CPU_new/internal/arith`)

| Sub-benchmark | `CPU/` (`sec/op`) | `CPU_new/` (`sec/op`) | `sec/op` delta | `CPU_new/` `allocs/op` |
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

## Large-Scale ADR-0017 Oracles (`1B..100B`)

Measured on Windows 11 `go1.27.5` (`-algo fast -format bin -o <tmp.fibc>`), all matching the canonical `"FIBC"` v1 `SHA-256` 64/64:

| Milestone ($N$) | Mode | Duration | Peak RAM (`PeakWorkingSet64`) | `gc_cycles` | `"FIBC"` v1 `SHA-256[:12]` |
|---:|---|---:|---:|---:|---|
| `1B` | Fermat | `0.695 s` *(pre-PGO)* | `1.651 GiB` | `0` | `c084099bdc04` |
| `10B` | Fermat | `7.374 s` *(pre-PGO)* | `9.977 GiB` (`+4.63% <= +5%`) | `0` | `725499faec5b` |
| `50B` | NTT Direct | `50.710 s` | `20.229 GiB` (`<= 41 GiB`) | `—` | `684aaf382834` |
| `100B` | NTT Direct | `104.375 s` | `40.511 GiB` (`<= 41 GiB`) | `—` | `a958718e6c54` |
| `100B` | NTT Compact (`-memory-limit 44G`) | `130.519 s` | `28.335 GiB` (`<= 32 GiB`) | `—` | `a958718e6c54` |

## PGO Profile (`cmd/fibcalc/default.pgo`)

Freshly generated from `CPU_new` (`253,372` bytes) and ABBA-validated (`-pgo=off` vs `-pgo=auto`) at **`-2.59%` geomean** (`0` regression `> +2%`), with `0 zmm` instructions verified across all module symbols.

## Threshold & Memory Tuning

- **`ParallelThreshold`** (`0` = adaptive `0` [1 CPU], `16,384` [2..16 CPUs], `32,768` [>16 CPUs]; `-1` disables parallelism).
- **`FFTThreshold`** (`0` = `220,000` bits 64-bit / `110,000` bits 32-bit; `-1` disables FFT).
- **`StrassenThreshold`** (`0` = `1,024` bits [>=4 CPUs] / `2,048` bits [<4 CPUs]; negative values rejected).
- **`-memory-limit`**: piecewise estimation (`15.81 GiB` @ `10B`, `28.26 GiB` @ `50B`, `37.51 GiB` @ `100B`); `0 < limit < 48 GiB` selects NTT Compact Karatsuba `N/2` automatically.
