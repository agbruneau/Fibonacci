# Algorithm Comparison

## Overview

This document compares the Fibonacci calculation algorithms implemented in FibCalc (`CPU/`): the three built-in pure-Go calculators (`"fast"`, `"matrix"`, `"fft"`) and the optional `-tags gmp` calculator (`"gmp"`).

## Available Algorithms

| Algorithm | Registry Name | `Name()` Output | Recurrence & Multiplication Engine |
|-----------|---------------|-----------------|------------------------------------|
| Fast Doubling | `"fast"` | `"Fast Doubling"` | Takahashi 2-squaring (`takahashiCombine` parallel 2-pass) + 1 final multiply; `math/big` Karatsuba (`<= 220k` bits) → recursive Fermat FFT (`<= 192M` words) → 3-prime 64-bit 5-smooth 4-step NTT (`> 192M` words, Direct/Compact) |
| Matrix Exponentiation | `"matrix"` | `"Matrix Exponentiation"` | Binary exponentiation of $Q^{n-1}$: 2-squaring `knownFibDet` on $Q^{2^i}$, 3-product `isFibSymMatrix`, Strassen-Winograd (`6`/`7` prods) fallback + `localFFTCache` + global `TransformCache` |
| FFT-Based | `"fft"` | `"FFT-Based Doubling"` | Same Takahashi 2-squaring loop and `stateCache` as `"fast"`, forcing FFT (`<= 192M` words) / NTT (`> 192M` words) on every big-int step past the `uint64` prefix |
| GMP (`-tags gmp`) | `"gmp"` | `"GMP (Fast Doubling)"` | Same Takahashi 2-squaring loop (parallel squares via `executeParallel2`, pointer rotation) over GNU MP `mpz` (`ncw/gmp`) — see [`GMP.md`](GMP.md) |

When built with `-tags gmp`, every factory `NewDefaultFactory()` builds registers `"gmp"` alongside the three pure-Go calculators, so `fibcalc -algo gmp` works and `-algo all` compares four calculators.

> **Note**: The former base-10 modular path (`--last-digits` / `FastDoublingMod` in `modular.go`) was removed during the 100% binary `"FIBC"` v1 convergence; streaming list and range modes (`-list`, `-range`) now handle multi-term workloads in $O(B)$ RAM without base-10 conversion.

## Theoretical Comparison

### Complexity

All calculators have the same asymptotic bit complexity:

```
Θ(M(n))
```

where $M(n)$ is the cost of multiplying two $n$-bit numbers. The familiar $O(\log n \cdot M(n))$ — $O(\log n)$ steps times one multiplication each — is only an upper bound: the operands double at every step, so for any $M$ with $M(x)/x$ non-decreasing the per-step costs form a geometric series dominated by the final two steps ([FAST_DOUBLING.md § Total Complexity](FAST_DOUBLING.md#total-complexity), [MATRIX.md § Total Complexity](MATRIX.md#total-complexity)).

With FibCalc's hybrid multiplication stack (`internal/bigfft`, `PERF-13`, [ADR-0016](../adr/0016-audit-2026-12-08-scale-10b-decisions.md) D3, [ADR-0017](../adr/0017-hybrid-fermat-ntt-scale-100b.md), [ADR-0018](../adr/0018-ntt-asm-amd64-arm64.md)):

- **Below `220,000` bits** (`110,000` bits on 32-bit): `math/big` schoolbook (`< 40` words) and Karatsuba (`>= 40` words, $\Theta(n^{\log_2 3}) \approx n^{1.585}$) [[3]](../REFERENCES.md#ref-3), [[13]](../REFERENCES.md#ref-13).
- **Recursive Fermat FFT (`> 220,000` bits up to `192M` words)**: Schönhage–Strassen over $\mathbb{Z}/(2^{n'}+1)$ [[1]](../REFERENCES.md#ref-1), [[12]](../REFERENCES.md#ref-12); above **`704` words** (`defaultFermatRecursiveFFTThreshold` / `defaultFermatRecursiveFFTSqrThreshold`, `fermat.go`), `fermat.Mul`/`Sqr` recurse into bump-hosted negacyclic FFT (`fourierSequential`, `0 allocs/op`) with `k'` unbounded past `16`, achieving true **$O(n \log n \log \log n)$** asymptotic bit complexity ([FFT.md § Complexity Analysis](FFT.md#complexity-analysis)).
- **3-Prime 64-bit 5-Smooth 4-Step NTT (`> 192M` words, `~F(17.7B)` through `F(100B)`)**: three 64-bit RNS primes ($P_1$ Goldilocks, $P_2$ Solinas, $P_3$ Montgomery) with $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$), strip-mined L2-fused 4-step Bailey transforms, and parallel 2-pass 192-bit Garner CRT — accelerated by 20 `amd64` BMI2/ADX & `arm64` assembly kernels (`0` `zmm`, pure-Go fallback under `-tags purego` and other architectures, [ADR-0018](../adr/0018-ntt-asm-amd64-arm64.md)) — keeping peak RAM within `40.4 GiB` (Direct) or `28.32 GiB` (Compact Karatsuba `N/2`) at `F(100B)`.
- **Harvey–van der Hoeven** $O(n \log n)$ [[2]](../REFERENCES.md#ref-2) is not implemented (nor in GMP 6.3.0 [[11]](../REFERENCES.md#ref-11)). Under `-tags gmp`, products use libgmp's own multiplication stack [[11]](../REFERENCES.md#ref-11). Numbers in brackets refer to [`docs/REFERENCES.md`](../REFERENCES.md).

### Detailed Operation Count

The unit differs by row — one interior loop iteration for Takahashi Fast Doubling (`fast`, `fft`, `gmp`), and one single matrix operation for the Matrix Exp. rows:

| Algorithm / Operation | BigInt Mults / Squares | Linear Work / Notes |
|-----------------------|------------------------|---------------------|
| **Fast Doubling — Takahashi interior bit** (`fast`, `fft`, `gmp`) | **2 squarings** ($a^2, c^2$; 4 FFT transforms) | Single-pass / 2-pass parallel `takahashiCombine` (`>= 65,536` words, `ADR-0017`) |
| **Fast Doubling — Takahashi final bit (`i == 0`)** | **1 multiply** (3 FFT transforms, both even & odd `n`) | `a*(a+2c)` (even) or `(2a-c)*(2a+c) + 2(-1)^k` (odd), written directly to detached heap result |
| Matrix Exp. — `Q^(2^i)` Square (`knownFibDet`, `ADR-0016`) | **2 squarings** ($b^2, d^2$) | `dest.a = 4b² - d² + 2s`, `dest.d = b² + d²`, `dest.b = dest.a - dest.d` |
| Matrix Exp. — Fibonacci Symmetric Multiply (`isFibSymMatrix`, `ADR-0016`) | **3 products** ($a_1 a_2, b_1 b_2, d_1 d_2$) | `C11 = p1+p2`, `C22 = p2+p3`, `C12 = C21 = C11-C22` |
| Matrix Exp. — General Symmetric Square (`a-d == b` / arbitrary) | 3 squarings / 4 (3 sqrs + 1 mul) | Fallback when `knownFibDet == 0` |
| Matrix Exp. — Strassen-Winograd (`> StrassenThreshold = 1,024`) | 6 (`Q^r`, `P1=0`) / 7 (arbitrary) | 15 additions/subtractions; fallback for non-Fibonacci matrices |
| Matrix Exp. — Classic 2×2 (`<= StrassenThreshold`) | 8 | 4 additions; fallback for small non-Fibonacci matrices |

> **Note**: On the final matrix bit (`i == numBits - 1`), squaring is skipped and `multiplyFinalMatrixEntry` computes only the returned top-left entry $F(n) = \text{res.a} \cdot p.a + \text{res.b} \cdot p.c$ in **2 multiplications**. On the first set exponent bit, `res, p = p, res` swaps in $O(1)$ with 0 multiplications.

### Asymptotic Constants Analysis

Let $T(n)$ be the time to compute $F(n)$, with operands halving going backwards from $\approx \gamma n / 2$ bits ($\gamma = \log_2 \varphi \approx 0.69424$):

1. **Fast Doubling (`"fast"`, `"fft"`, `"gmp"` — Takahashi 2-squaring, `PERF-09`, `ADR-0015 D2`)**:
   - Leading bits (`k <= 92` / final `n <= 93`) run in pure `uint64` registers (`advanceUint64Prefix`).
   - Every interior bit performs **2 squarings** ($a^2, c^2$, i.e. 4 FFT transforms) followed by fused word-level combination (`takahashiCombine`, parallelized in 2 passes above `65,536` words in `ADR-0017`).
   - The final bit (`i == 0`) performs **1 multiplication** (3 FFT transforms) for both even and odd `n`, yielding total FFT-model work $\le \frac{7}{6} M(\gamma n)$ [[7]](../REFERENCES.md#ref-7) — matching GMP `mpz_fib_ui`'s operation count [[11]](../REFERENCES.md#ref-11) (see [FAST_DOUBLING.md § Against the two-squaring formulations](FAST_DOUBLING.md#against-the-two-squaring-formulations)).
   - The legacy 3-product `(F(k), F(k+1))` loop is retained only as a compatibility fallback for external custom `DoublingStepExecutor` implementations that do not implement the internal `takahashiStepExecutor` extension.

2. **Matrix Exponentiation (`"matrix"` — `ADR-0016` specializations)**:
   - Every interior squaring of $Q^{2^i}$ uses `knownFibDet` (`squareFibPowerMatrix`): **2 squarings** ($b^2, d^2$, omitting the largest entry $a^2$).
   - Every set interior exponent bit adds one Fibonacci symmetric multiplication (`isFibSymMatrix` → `multiplyMatrixFibSymmetric`): **3 products** ($a_1 a_2, b_1 b_2, d_1 d_2$), rather than 6–8.
   - Per interior bit, the cost therefore alternates between **2 squarings** (bit clear) and **2 squarings + 3 products** (bit set), averaging ~3.5 operations per bit against Takahashi's flat 2 squarings per interior bit and 1 product on the final bit.

### Memory Architecture

| Algorithm | Working State | Memory Management & Peak Behavior |
|-----------|---------------|-------------------------------------|
| **Fast Doubling (`"fast"`) & FFT-Based (`"fft"`)** | 5 `*big.Int` in `CalculationState` | State-bound `CalculationArena` sized to **`~2.66 × wordsNeeded`** (`w/2 + w/32 + 512` words × 5 slots, `ADR-0016 D2`) + heap-allocated **`detachedResult`** zero-copy final handoff; shared per-calculator GC-immune `stateCache` (cap `4M` words ≈ `32 MiB`, covering `n` up to `~138M`) + `sync.Pool`; `largeWordPools` (20 quarter-octave 64-bit classes `20M..512M` words) with `gc = 0` through `F(10B)`; clean NTT teardown (`DiscardBumpAllocator` + `PurgeLargeWordPools()` + `releaseArenaBeforeGiantFinal`) for `50B`/`100B` |
| **Matrix Exp. (`"matrix"`)** | 3 matrices (`res`, `p`, `tempMatrix`) + temporaries + fixed task arrays (`[8]`, `[3]`, `[8]`) + `fftBump` in `matrixState` | Zero-escape pre-allocated task arrays, zero-copy `res.a` steal on exit, intra-op `localFFTCache` + global `TransformCache` (`512 MiB` cap) |
| **GMP (`"gmp"`)** | 5 `*gmp.Int` registers rotated by pointer swap | Explicit `Clear()` on return (`toStdBigIntAndClear` frees dead C buffers before `Bytes()`/`SetBytes()`), outside Go heap |

Piecewise memory budget (`internal/fibonacci/memory/budget.go`, `ADR-0017 D4`): below `nttBudgetKneeBytes = 868 MiB` (`~F(10.5B)`), `EstimateMemoryUsage` preserves the Fermat envelope (`15.81 GiB` at `10B`); above the knee, marginal growth drops to `3×` (`state 1× + fft 2× + overhead 0×`), giving **`26.10 GiB`** at `50B` and **`38.22 GiB`** at `100B` — guaranteeing that `-memory-limit` in `[39G, 47G]` triggers automatic Compact Karatsuba `N/2` mode (`<= 31.4 GiB` measured) while `>= 48G` or unset uses Direct mode (`~40.4 GiB` measured).

## Benchmarks & Certified Measurements

### Certified `100M..100B` Scale Campaign (`2026-12-15`, ADR-0017)

Measured sequentially without contention (`0 CU`, `0` swap, Intel Core Ultra 9 275HX 24C/24T, 63.38 GiB DDR5, WSL2 `52G` RAM `go1.26.1` and native Windows 11 `go1.27.5` post-`wsl --shutdown`), with **64/64 exact `"FIBC"` v1 `SHA-256` parity** against `FibCPUGPU` CUDA on `1B`, `10B`, `50B`, and `100B`:

| Milestone ($N$) | Mode | WSL2 `calc` / `wall` | WSL2 `VmHWM` | Windows `calc` / `wall` | Windows `PeakWS` | `SHA-256[:12]` (`"FIBC"` v1) |
|---:|---|---:|---:|---:|---:|---|
| `100M` | Fermat (`gc=0`) | `81 ms` / `0.11 s` | `0.11 GiB` | `69 ms` / `111 ms` | `0.14 GiB` | `db66424f296e` |
| `1B` | Fermat (`gc=0`) | `836 ms` / `0.89 s` | `1.22 GiB` | `718 ms` / `771 ms` | `1.24 GiB` | `c084099bdc04` |
| `10B` | Fermat (`gc=0`) | **`8.781 s`** / `8.96 s` | `10.51 GiB` | **`8.130 s`** / `8.46 s` | `9.81 GiB` | `725499faec5b` |
| `50B` | NTT Direct | `59.572 s` / **`58.36 s`** | `23.27 GiB` | `1m 02.65 s` / `62.78 s` | `20.22 GiB` | `684aaf382834` |
| `50B` | NTT Compact (`36G`) | `1m 15.36 s` / `1m 13.65 s` | `15.77 GiB` | — | — | `684aaf382834` |
| **`100B`** | **NTT Direct** | `2m 00.55 s` / **`1m 59.78 s`** | **`40.39 GiB`** | **`2m 13.40 s`** / `133.69 s` | **`40.41 GiB`** | **`a958718e6c54`** |
| **`100B`** | **NTT Compact (`44G`)** | `2m 40.42 s` / **`2m 35.72 s`** | **`28.32 GiB`** | — | — | **`a958718e6c54`** |

### Cross-Algorithm Regression Baseline (`bench-baseline.txt`, `2026-12-23`)

[`docs/audits/bench-baseline.txt`](../audits/bench-baseline.txt) (`go1.27.5 linux/amd64`, `GOMAXPROCS=24`, commit `3ee7735` + PGO, 1× warm-up discarded then `-count=8 -benchtime=3x`, geomean **`1.825 ms`**, **`680.8 KiB`**, **`216.1 allocs/op`**, `−41.51 %` `allocs/op` vs the prior `2026-12-08` `5b93e9a` `ADR-0016` reading):

| $N$ | Fast Doubling (`"fast"`) | FFT-Based (`"fft"`) | Matrix Exp. (`"matrix"`) |
|---:|---:|---:|---:|
| `100K` | **84.63 µs** (`13.5 allocs`) | 441.4 µs (`236.0 allocs`) | 215.6 µs (`76.5 allocs`) |
| `1M` | **1.774 ms** (`73.0 allocs`) | 2.112 ms (`397.5 allocs`) | 3.175 ms (`152.5 allocs`) |
| `10M` | **10.84 ms** (`781.5 allocs`) | 11.53 ms (`1,118.5 allocs`) | 18.80 ms (`1,088.5 allocs`) |

At `100K`, `Fast < Matrix < FFT` (FFT overhead dominates small operands); from `1M` upward, `Fast < FFT < Matrix` because `"fft"` shares Takahashi's 2-squaring loop and `stateCache` while `"matrix"` still performs extra products on set exponent bits.

### Cross-Algorithm CLI Comparison (`1M..10B`, `ADR-0016` / `ADR-0017`)

On the 24-thread Intel Core Ultra 9 275HX reference station (`0 CU`), `win-fast` (`8.13 s` post-ADR-0017, `8.80 s` in ADR-0016) beats `wsl-gmp` (`36.80 s` at `10B`, **> 4.1× faster** because `fast` parallelizes across all 24 threads while `gmp` parallelizes at most 2 squares) and stays within ~1.24× of `FibGPU cpu-flint (T=8)` (`6.57 s`).

### Historical Resident Memory Reference (`100K..100M`)

Historical `runtime.MemStats.Sys` deltas from `docs/audits/mem-baseline-2026-09.txt` *(archived in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md))*, one fresh process per data point prior to the `ADR-0016` `~2.66×` arena reduction:

| $n$ | `fast` | `fft` | `matrix` | `all` |
|---:|---:|---:|---:|---:|
| `1,000,000` | 9 MB | 18 MB | 13 MB | 23 MB |
| `10,000,000` | 62 MB | 67 MB | 141 MB | 101 MB |
| `100,000,000` | 617 MB | 460 MB | — | — |

Post-`ADR-0016`/`ADR-0017` peak RSS (`VmHWM` on WSL2) for `"fast"` dropped to `10.7 MiB` (`1M`), `28.3 MiB` (`10M`), `0.11 GiB` (`100M`), `1.22 GiB` (`1B`), and `10.51 GiB` (`10B`, `gc = 0`).

## When to Use Each Algorithm

### Fast Doubling (`"fast"`)

**Recommended for**: all general production workloads from `N = 0` to `N = 100B`. Lowest operation count (Takahashi 2-squaring + 1 final multiply), lowest memory footprint (`~2.66×` arena + `detachedResult` + hybrid Fermat/NTT with automatic Compact mode under `--memory-limit < 48G`), and fastest across every measured size. Note that the CLI default is `-algo all`; pass `-algo fast` to run this calculator alone.

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("fast")
result, _ := calc.Calculate(ctx, progressChan, 0, 10_000_000, fibonacci.Options{
    ParallelThreshold: 16_384,
    FFTThreshold:      220_000,
})
```

### Matrix Exponentiation (`"matrix"`)

**Recommended for**: educational clarity, cross-verification of results, and exercising `localFFTCache` + global `TransformCache` / Strassen-Winograd paths. With `knownFibDet` (2 squarings) and `isFibSymMatrix` (3 products), `MatrixExp/10M` reaches `16.74 ms` (`bench-baseline.txt`, `2026-12-08`).

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("matrix")
result, _ := calc.Calculate(ctx, progressChan, 0, 10_000_000, fibonacci.Options{
    StrassenThreshold: 1_024,
})
```

### FFT-Based (`"fft"`)

**Recommended for**: isolating the `internal/bigfft` Fermat/NTT path for benchmarking, regression testing, and cross-checking against `"fast"`. Because `"fft"` shares `stateCache`, Takahashi 2-squaring, parallel `takahashiCombine`, and the `192M`-word NTT handoff, it converges closely toward `"fast"` from `10M` upward (`11.23 ms` vs `10.84 ms` at `10M`; `10.85 s` at `10B` WSL2) while still paying FFT overhead on small steps.

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("fft")
result, _ := calc.Calculate(ctx, progressChan, 0, 100_000_000, fibonacci.Options{})
```

### GMP (`"gmp"`, `-tags gmp`)

**Recommended for**: comparing pure-Go arithmetic against GNU MP C/assembly on Linux/WSL/macOS hosts with `libgmp-dev` installed ([GMP.md](GMP.md)).

### Streaming Lists & Ranges (`-list`, `-range`)

**Recommended for**: generating prefixes (`0..N`), contiguous ranges (`A..B`), or arbitrary index lists (`n1,n2,...`) in $O(B)$ RAM using rolling binary buffers (`internal/fibonacci/list.go`), emitting `"FIBC"` v1 binary frames (`-format bin`) or $O(1)$ scientific notation (`-format sci`).

## Running a Complete Comparison

```bash
# Compare all pure-Go algorithm benchmarks
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -run='^$' ./internal/fibonacci/
```

## Configuration Recommendations

All thresholds are configured via `fibonacci.Options` (passing `0` selects the calibrated default; pass `-1` to disable parallelism or FFT):

```go
// Small calculations (N < 100,000): stay purely sequential in math/big
opts := fibonacci.Options{
    ParallelThreshold: -1, // genuine sequential sentinel
    FFTThreshold:      -1, // disable FFT
}

// Medium to large calculations (100K <= N <= 10B): calibrated defaults
opts := fibonacci.Options{
    ParallelThreshold: 16_384,  // DefaultParallelThreshold (ADR-0016 D3)
    FFTThreshold:      220_000, // DefaultFFTThreshold (PERF-14)
    StrassenThreshold: 1_024,   // DefaultStrassenThreshold (ADR-0016 D3)
}

// Giant calculations (50B..100B) on 32-48 GiB hosts: enable Compact NTT mode
opts := fibonacci.Options{
    MemoryLimitBytes: 44 << 30, // 0 < limit < 48 GiB -> Karatsuba N/2 Compact NTT (28.32 GiB @ 100B)
}
```

Before tuning `FFTThreshold`, read [FFT.md § FFT Routing](FFT.md#fft-routing) — the canonical description of the three-regime switch (`Karatsuba <= 220k bits → Fermat FFT <= 192M words → NTT 3×64b > 192M words`).

## Conclusion

- **Fast Doubling (`"fast"`)** is the universal choice from `N = 0` to `N = 100B`: Takahashi's 2-squaring recurrence + parallel 2-pass `takahashiCombine`, `~2.66×` arena + `detachedResult`, recursive Fermat FFT (`> 704` words, `gc = 0` through `10B`), and 3-prime 64-bit 5-smooth 4-step NTT (`> 192M` words, Direct & Compact modes) deliver `8.13 s` Win / `8.78 s` WSL2 at `10B`, `58.36 s` at `50B`, and `1m 59.78 s` Direct (`40.39 GiB`) / `2m 35.72 s` Compact (`28.32 GiB`) at `100B`.
- **Matrix Exponentiation (`"matrix"`)** remains valuable for pedagogy and cross-validation, now accelerated by `knownFibDet` (2 squarings), `isFibSymMatrix` (3 products), and `localFFTCache`.
- **FFT-Based (`"fft"`)** isolates `internal/bigfft` (Fermat + NTT) under the exact same Takahashi loop and `stateCache` as `"fast"`, serving as the dedicated engine testbed.
