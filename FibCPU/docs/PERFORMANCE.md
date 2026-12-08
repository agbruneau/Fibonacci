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

**Current baseline (`2026-12-04`, `v5.1.0`, `PERF-15`, `ADR-0015 D7`).**
Medians of 8 samples × `-benchtime=3x` after 1 discarded warm-up pass, computed
by `benchstat` from [`docs/audits/bench-baseline.txt`](audits/bench-baseline.txt)
(`go1.26.1 linux/amd64`, Intel Xeon 2.30 GHz, `GOMAXPROCS=2`, commit `d861483` +
regenerated `cmd/fibcalc/default.pgo`), with cumulative delta vs pre-audit
`base-v0.txt` on the same idle host:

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

[`docs/audits/bench-scale-2026-12.txt`](audits/bench-scale-2026-12.txt) (`PERF-15`)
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

Measured on fresh OS subprocesses (`go1.26.1 linux/amd64`, 2 vCPUs, PGO binary
built with regenerated `cmd/fibcalc/default.pgo`, `Parallelism=16384 bits`,
`FFT=220000 bits`; verbatim source [`docs/audits/mem-baseline-2026-12.txt`](audits/mem-baseline-2026-12.txt)):

| N | Command (`fibcalc -n <N> ...`) | Wall Time | Peak RSS | Verified Notes |
|---|---|---|---|---|
| 10,000,000 | `-algo fast` (bare) | **0.081 s** | 24.1 MiB | Summary only (6,942,418 bits) |
| 10,000,000 | `-algo fast -d` (no `-c`) | **0.088 s** | 24.7 MiB | O(1) `FormatScientific128` (+7 ms vs bare) |
| 10,000,000 | `-algo fast -d -o out10m.txt` | **0.759 s** | 129.7 MiB | Single `FormatDecimalFast` + 256 KiB `bufio`; SHA-256 matches `-q` |
| 10,000,000 | `-algo fast -q > q10m.txt` | **0.774 s** | 124.4 MiB | `FormatDecimalFast` stdout (2,089,878 B) |
| 10,000,000 | `--algo all -log-level debug` | **0.321 s** | 91.0 MiB | **`gc_cycles=0`** on all 3 calculators |
| 100,000,000 | `-algo fast` (bare) | **0.882 s** | 203.4 MiB | Summary only (69,424,191 bits) |
| 100,000,000 | `-algo fast -d` (no `-c`) | **0.892 s** | 203.7 MiB | O(1) `FormatScientific128` (+10 ms vs bare) |
| 100,000,000 | `-algo fast -d -o out100m.txt` | **18.881 s** | 1,530.2 MiB | Single `FormatDecimalFast` + 256 KiB `bufio`; SHA-256 matches `-q` |
| 100,000,000 | `-algo fast -q > q100m.txt` | **16.541 s** | 1,525.2 MiB | `FormatDecimalFast` stdout (20,898,765 B) |
| 100,000,000 | `--algo all -log-level debug` | **4.811 s** | 883.1 MiB | **`gc_cycles=0`** on all 3 calculators |

ABBA PGO check (`-pgo=off` vs `-pgo=auto`, `cmd/fibcalc/default.pgo` with 411.16 s CPU
samples): `CLI/10M-fast` `91.72 ms → 87.88 ms` (`−4.19 %` median, `~ p=0.105`, `n=10`),
`CLI/100M-fast` `899.7 ms → 883.3 ms` (**`−1.83 %`**, `p=0.004`, `n=6`), geomean
**`−3.02 %`** with 0 regressions.

### Scale curve: four sizes, one host

*(Historical `v5.0.0` reference, `2026-09-23`, 24 threads.)*
[`docs/audits/bench-scale-2026-09.txt`](audits/bench-scale-2026-09.txt) (EVAL-09)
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
[`docs/audits/bench-dtm-2026-09.txt`](audits/bench-dtm-2026-09.txt).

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
- **FFT (`estimateFFTThresholdForHeuristic`)**: **`220,000` bits** on 64-bit targets (`DefaultFFTThreshold`, calibrated by [`docs/audits/bench-fft-threshold-2026-12.txt`](audits/bench-fft-threshold-2026-12.txt)), **`110,000` bits** on 32-bit targets.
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
- Fewer allocations per calculation: in `docs/audits/bench-baseline.txt` (`v5.1.0`,
  `2026-12-04`), Fast Doubling allocates **113.1 KiB/op** at F(1M) and **1,010.2 KiB/op**
  at F(10M) (510 allocs/op, −96.20 % vs `base-v0.txt`), against 1.821 MiB / 15.88 MiB
  for Matrix Exponentiation.
- Reduced GC pause times.

**Calculation Arena (balanced 2× slots, state-bound)**: For N > 1,000 a contiguous `CalculationArena` pre-allocates all 5 `big.Int` backing arrays from a single `10 * wordsNeeded` `[]big.Word` block (ADR-0009 R4). Since `v5.1.0` (`PERF-07`, `ADR-0015 D4`), `prepareStateForN` allocates **`2 * wordsNeeded` words to each of the 5 slots** (`FK`, `FK1`, `T1`, `T2`, `T3`), eliminating heap spills in `(*Poly).IntTo` (0 B / 0 heap reallocs across all 5 slots on F(1.5M) and F(10M)). `ReleaseStateWithResult(s, src)` deep-copies the result out of the arena before resetting it. Past `maxArenaPoolWords` (~50M words ≈ 400 MB), the arena is dropped rather than pooled.

**GC-immune `stateCache` and per-state FFT scratch**: Both `FastDoublingCalculator` and `FFTBasedCalculator` embed `stateCache` (`PERF-07`), retaining the last released state in an `atomic.Pointer[CalculationState]` capped at `maxCachedArenaWords` (4M words ≈ 32 MB, covering `n` up to ≈ 36.9M) alongside its per-calculation `BumpAllocator` (exact `EstimateBumpCapacity` supporting `k=16` + `AllocUnsafe` + SA6002-clean `*[]fermat` pool, `PERF-02`).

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

| Tier | Algorithm | Complexity | Activation Threshold (`v5.1.0`) |
|------|-----------|------------|---------------------------------|
| 1 | Recursive FFT (Schönhage-Strassen, negacyclic recursion > 1,800 words, `PERF-13`) | **$O(n \log n \log \log n)$** ([FFT.md](algorithms/FFT.md#complexity-analysis)) | **> 220,000 bits** (`PERF-14`, 110,000 on 32-bit) |
| 2 | Standard `math/big` | O(n^2) / O(n^1.585) | Below FFT threshold |

### 3. Multi-core Parallelism & Takahashi 2-Squaring

Since `v5.1.0` (`PERF-09`, `ADR-0015 D2 (a)`), both `FastDoublingCalculator` and `FFTBasedCalculator` run **Takahashi's 2-squaring recurrence** (2 squarings per interior bit via `executeParallel2`, 4 FFT transforms instead of 5; 1 multiplication on the final bit `i == 0` via 3 FFT transforms for both even and odd `n`, preceded by `advanceUint64Prefix` for leading MSB bits, `PERF-08`).

#### Considerations

- **Activation threshold**: `DefaultParallelThreshold` = 4,096 bits (library default); CLI heuristic **`16,384` bits** (`<= 16` CPUs) / **`32,768` bits** (`> 16` CPUs) (`PERF-05`)
- **Disabled with FFT**: Parallelism is disabled when FFT is active (both Fast Doubling and Matrix via `shouldParallelizeMatrix`, `PERF-10`) because FFT saturates cores internally
- **Parallel FFT threshold**: Re-enabled above 5,000,000 bits (`ParallelFFTThreshold`)

### 4. Strassen Algorithm (`P1 = 0` Short-Circuit & Local FFT Sharing)

For matrix exponentiation, Strassen-Winograd reduces 2×2 multiplication from 8 to 7 products (15 additions/subtractions). On every Fibonacci `Q^r`, `S2 = F(r) + F(r-1) - F(r+1) == 0`, so `multiplyMatrixStrassen` (`PERF-10`) short-circuits `P1 = 0` directly (**6 multiplications** on `Q^r`, preserving all 7 for arbitrary matrices). Above `FFTThreshold`, `localFFTCache` deduplicates shared forward transforms within each matrix multiply ($\le 8$ forward transforms instead of 12–14) while consulting `TransformCachedWithBump` on misses, and pre-allocated task arrays on `matrixState` eliminate all 23 historical heap task escapes.

CLI heuristic: **`1,024` bits** (`>= 4` CPUs) / **`2,048` bits** (`< 4` CPUs) (`PERF-05`); library default `DefaultStrassenThreshold = 3,072` bits.

### 5. Symmetric Matrix Squaring (3-Squaring Fibonacci Invariant)

For symmetric matrices (`b = c`), squaring normally takes 4 products. Since `PERF-10`, `squareSymmetricMatrix` checks the Fibonacci invariant `a - d == b` in $O(\text{words})$: when satisfied (all `Q^k`), `b*(a+d) = a^2 - d^2` reuses the already-computed squares, reducing squaring from **4 products to 3 squarings** (falling back to 4 products for arbitrary symmetric matrices). Endpoint optimizations (`PERF-08`) also swap `res, p = p, res` on the first set bit and compute only `res.a = res.a*p.a + res.b*p.c` (2 multiplies) on the final bit.

### 6. GC Controller (Non-STW `runtime/metrics` & Safe OOM Floor)

For large calculations (`N >= 1M`), `GCController` (`internal/fibonacci/memory/gc_control.go`) suppresses heap-growth-triggered GC (`debug.SetGCPercent(-1)`). Since `v5.1.0` (`PERF-01`, `ANOM-01`, `ADR-0015 D5`):

- **Non-STW telemetry**: all `runtime.ReadMemStats` calls are replaced by `runtime/metrics.Read` (`/memory/classes/total:bytes`, `/memory/classes/heap/objects:bytes`, `/gc/cycles/total:gc-cycles`), with heap/GC-cycle debug sampling gated on `logger.Enabled(ctx, slog.LevelDebug)`.
- **Overflow-safe OOM floor & user monotonicity**: `safeLimit = max(saturatingScaleSysBytes(sysBytes), saturatingDouble(EstimateMemoryUsage(gc.n).TotalBytes))` is installed **only** when the caller did not set an explicit `GOMEMLIMIT` (`gcSavedMemLimit == math.MaxInt64`), preventing premature emergency GC thrashing during concurrent `--algo all` runs while respecting container memory limits.
- **Pool-preserving exit**: synchronous `runtime.GC()` in `End()` runs **only** under `GCModeAggressive` (`last && gc.mode == GCModeAggressive`), keeping `bigfft`'s 33 `sync.Pool` hierarchies warm in `auto` mode.

Verified in [`docs/audits/mem-baseline-2026-12.txt`](audits/mem-baseline-2026-12.txt): **`gc_cycles=0`** across all three calculators under `--algo all -log-level debug` at both `N = 10,000,000` and `N = 100,000,000`.

| Mode | Activation | Behavior |
|------|-----------|----------|
| `auto` (default) | N ≥ 1,000,000 | Disable GOGC during calculation; restore without forcing `runtime.GC()` |
| `aggressive` | Always | Disable GOGC regardless of N; force `runtime.GC()` on last exit |
| `disabled` | Never | Standard GC behavior |

> **Note — concurrent comparison (`--algo all`).** When several calculators run in parallel (each with its own `GCController`), GC disable/restore is serialized by a package-level refcount (`gcGlobalMu`/`gcActiveDepth`/`gcSavedPercent`/`gcSavedMemLimit`) and panic-safe `WithGC`. See [`docs/adr/0005-gc-control-concurrent.md`](adr/0005-gc-control-concurrent.md) and [`docs/adr/0015-perf-audit-2026-12-decisions.md`](adr/0015-perf-audit-2026-12-decisions.md) (`D5`).

### 7. Memory Budget Estimation

Pre-calculate estimated memory usage before starting with `--memory-limit`:

`memory.EstimateMemoryUsage(n)` (`internal/fibonacci/memory/budget.go`) is the sole
source of these numbers. It computes `bytesPerFib = (⌊n × log2 φ / 64⌋ + 1) × 8` (log2 φ = `fibmath.GrowthFactor`) and
totals **180 × bytesPerFib**, plus a flat **10 MiB** floor once the FFT machinery is
engaged at all (`n > 93`). The four terms are a descriptive split of one calibrated
total — state 36× + FFT buffers 39× + transform cache 48× + overhead 57× — so moving
weight between them (as the M-08 cache bound did, 4× → 48×) must keep the sum constant.

| N | Estimated Peak Memory |
|---|---|
| 1M | ~24.9 MB |
| 10M | ~159 MB |
| 100M | ~1.5 GB |
| 1B | ~14.6 GB |
| 5B | ~72.7 GB |

Measured on the binary, 2026-09-03 and re-verified 2026-09-04 (same five totals):
`fibcalc -n <N> -memory-limit 1K -algo fast` prints the estimate in its refusal
message, e.g. at N=10M `State: 29.8 MB, FFT: 32.3 MB, Cache: 39.7 MB,
Overhead: 57.2 MB, Total: 159.0 MB exceeds limit 1K.`

> **Re-modelled by audit H-03 (2026-09).** The estimate is a deliberate **safety bound**,
> between 1.0× and 2.5× the measured figure across the range and never under. Raw
> measurements: [`docs/audits/mem-baseline-2026-09.txt`](audits/mem-baseline-2026-09.txt)
> and [`docs/audits/mem-baseline-2026-12.txt`](audits/mem-baseline-2026-12.txt).

If the estimate exceeds the limit, the tool exits with an error and suggests `--last-digits K` as an alternative.

### 8. Partial Computation (Last Digits)

The `--last-digits K` mode computes `F(N) mod 10^K` in $O(\log N)$ doubling steps and $O(K)$ memory via a **3-tier** `FastDoublingMod` (`internal/fibonacci/modular.go`, `PERF-11`):

1. **`K <= 18` (`m < 2^63`)**: 0-alloc pure `uint64` doubling using `bits.Mul64` + `bits.Div64` (`2.25 µs` @ `K=18`, `0` inner allocs).
2. **`19 <= K <= 50,000`**: `big.Int` doubling with $O(\log m)$ conditional `Add`/`Sub` linear reductions and pointer swaps (zero `.Set()` copies).
3. **`K > 50,000`**: precomputed **Barrett reducer** backed by `bigfft.MulTo`/`SqrTo`, reducing asymptotic complexity from $O(K^2)$ to $O(M(K) \log N)$ (`22.4 ms` @ `K=60,000`).

```bash
fibcalc -n 10000000000 --last-digits 100
```

### 9. CLI Formatting, Indicators & Output (`PERF-03`, `PERF-04`, `PERF-12`)

- **$O(1)$ `--details` without `-c`/`-v`**: `cli/display.go` computes digit count and 6-digit scientific notation via `orchestration.DecimalMetadata` → `bigfft.FormatScientific128` (256-bit directed-rounding interval arithmetic, ~6.2 µs at F(10M), automatic exact fallback on decade/half-even boundaries), avoiding base-10 conversion altogether (`0.088 s` at F(10M), `0.892 s` at F(100M) in `mem-baseline-2026-12.txt`).
- **Fast base-10 conversion & `-o` deduplication**: when full digits are needed (`-c`, `-v`, `-q`, `-o`), `orchestration.FormatDecimal` → `bigfft.FormatDecimalFast` uses parallel Newton-Barrett divide-and-conquer (~2.74× faster than `big.Int.String()` at F(10M)), converts at most once across `-d -c -o` / `-q -o`, and writes through a 256 KiB `bufio.Writer`.
- **Zero-alloc indicators (`internal/metrics`)**: `digitalRoot` scans `x.Bits()` mod 9 in 3 carry lanes (`wordBaseMod9`: `4` on 32-bit, `7` on 64-bit; 0 allocs) and `lastNDigits(x, 20)` combines `x mod 2^d` and `x mod 5^d` via Garner CRT (0 `big.Int` allocs).
- **Non-STW TUI telemetry (`internal/tui/commands.go`, `PERF-06`)**: samples heap/GC metrics every 500 ms via `runtime/metrics` instead of `runtime.ReadMemStats`.

### 10. Profile-Guided Optimization (`cmd/fibcalc/default.pgo`)

`cmd/fibcalc/default.pgo` was regenerated on `2026-12-04` (`PERF-15`, `ADR-0015 D7`) via `make pgo-profile` (`411.16 s` CPU samples; top flat: `math/big.addMulVVWW` 46.42 %, `addVV` 7.91 %, `subVV` 7.42 %, 0 GC frames in top 15). Interleaved ABBA verification (`-pgo=off` vs `-pgo=auto`, [`docs/audits/mem-baseline-2026-12.txt`](audits/mem-baseline-2026-12.txt)) measured **−3.02 %** CLI geomean (`CLI/100M-fast` **−1.83 %**, `p=0.004`, 0 regressions).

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

| Parameter | Library Default | CLI Heuristic (`v5.1.0`) | Description |
|-----------|-----------------|--------------------------|-------------|
| `ParallelThreshold` | 4,096 bits | **16,384** (`<=16` CPU) / **32,768** (`>16` CPU) | Parallelism activation threshold (`PERF-05`) |
| `FFTThreshold` | **220,000 bits** | **220,000** (64-bit) / **110,000** (32-bit) | FFT multiplication threshold (`PERF-14`) |
| `StrassenThreshold` | 3,072 bits | **1,024** (`>=4` CPU) / **2,048** (`<4` CPU) | Strassen algorithm threshold (`PERF-05`) |

#### FFT Cache Settings

| Parameter | Default | Description |
|-----------|---------|-------------|
| `FFTCacheMinBitLen` | 100,000 bits | Minimum operand bit length to cache FFT transforms |
| `FFTCacheMaxEntries` | `clamp(2*bits.Len64(n), 64, 4096)` (256 if `n==0`) | Maximum number of cached FFT transforms |
| `FFTCacheEnabled` | `true` | Enable/disable FFT transform caching (`hash/maphash` keyed since `PERF-04`) |
| (no option) `MaxBytes` | `48 × size(F(n))` | Byte ceiling on the whole cache, installed by `configureFFTCache` from `n` (audit M-08 / ADR-0010 R1) |

**Cache reach is path-specific — `"fast"` and `"fft"` doubling steps never touch it.** Only `"matrix"` (`localFFTCache` → `TransformCachedWithBump` and `smartMultiply`/`smartSquare` → `bigfft.MulTo`/`SqrTo`), `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go` consult the global `TransformCache`.

#### FFT Parallelism (bigfft package)

| Variable (unexported atomic) | Accessor | Default | Description |
|----------|----------|---------|-------------|
| `parallelFFTRecursionThreshold` | `bigfft.GetParallelFFTRecursionThreshold()` | 4 | Minimum FFT size (log2) for parallel recursion |
| `maxParallelFFTDepth` | `bigfft.GetMaxParallelFFTDepth()` | 3 | Maximum depth of parallel FFT recursion |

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

### Fast Doubling (`v5.1.0`, Takahashi)

**Advantages**:
- Fastest general-purpose calculator across `100K`–`10M` (`493.8 µs`, `5.885 ms`, `58.99 ms` in `bench-baseline.txt`)
- Only **2 squarings per interior bit** and **1 multiply on the final bit** (`PERF-09`), with pure `uint64` leading-bit prefix (`PERF-08`)
- Balanced `2x` state-bound arena + `stateCache` (1,010.2 KiB / 510 allocs at F(10M))

**Disadvantages**:
- More complex state management than naive matrix exponentiation

### Matrix Exponentiation (`v5.1.0`)

**Advantages**:
- Clear mathematical foundation (`Q^(n-1)`)
- Fibonacci invariants cut Strassen to 6 products (`P1=0`), symmetric squaring to 3 squarings (`a-d=b`), and final bit to 2 products, with local FFT sharing and 0 task escapes (`PERF-08`, `PERF-10`)

**Disadvantages**:
- 3 squarings per clear bit, 9 products per set bit (vs Takahashi's flat 2 squarings), so ~2.4× slower than Fast Doubling at F(10M) (`143.0 ms` vs `58.99 ms`)

### FFT-Based (`v5.1.0`)

**Advantages**:
- Isolates the FFT path (`FFTOnlyStrategy`) while now sharing `stateCache`, Takahashi 2-squaring, and parallelism parity (`PERF-07`, `PERF-09`)
- Slightly edges `FastDoubling` at F(100M) on the 2-vCPU host (`825.7 ms` vs `881.2 ms` in `bench-scale-2026-12.txt`)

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

1. **Memory**: `EstimateMemoryUsage` puts F(1 billion) at ~14.6 GB (safety bound, re-modelled by audit H-03). Use `--memory-limit` to validate before starting.
2. **Time**: largest timed `N` in the repo is `100,000,000` (`0.882 s` CLI bare on 2 vCPUs in `mem-baseline-2026-12.txt`; `0.193 s` `FastDoubling` on 24 threads in historical `bench-scale-2026-09.txt`).
3. **FFT Contention**: The FFT algorithm saturates cores internally, so external parallelism is gated above `ParallelFFTThreshold = 5,000,000` bits.
4. **Workaround**: Use `--last-digits K` for $O(K)$ memory usage with arbitrarily large `N`.
