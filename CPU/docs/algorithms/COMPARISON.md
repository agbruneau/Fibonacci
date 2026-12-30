# Algorithm Comparison

## Overview

FibCalc (`internal/fib`) provides two pure-Go `[]uint64` algorithms behind `*fib.Runner`, sharing a single `*arith.Engine`:

| Algorithm | Flag | Core Recurrence | Multiplication Stack |
|---|---|---|---|
| **Fast Doubling** | `-algo fast` | Takahashi 2-squaring (`a = F(k), c = F(k-1)`) + parallel 2-pass `takahashiCombine` + 1 final multiply | `arith.Engine`: Karatsuba (`<= 220k` bits) → Fermat FFT (`<= 192M` limbs) → 3-prime 64-bit NTT (`> 192M` limbs, Direct/Compact) |
| **Matrix Exponentiation** | `-algo matrix` | Binary exponentiation of $Q^{n-1}$ via `signedNat`: `FibSym` (3 products), 2-squaring `Q^(2^i)`, Strassen-Winograd (`> 1,024` bits) + `LocalFFTCache` | Same `arith.Engine` with `LocalFFTCache` intra-op transform sharing |

`-algo all` (default) executes both `fast` and `matrix` in parallel on the shared `*arith.Engine` and verifies exact equality on both $F(N)$ and $L(N)$ (`exit 3` on mismatch). The former `-algo fft` and `-tags gmp` modes were removed in [ADR-0019](../adr/0019-native-uint64-stateless-rewrite.md).

## Theoretical Complexity

Both algorithms share asymptotic bit complexity $\Theta(M(n))$, where $M(n)$ is the cost of multiplying two $n$-bit integers. Because operands double at each bit iteration, costs form a geometric series dominated by the final steps ([FAST_DOUBLING.md § Total Complexity](FAST_DOUBLING.md#total-complexity), [MATRIX.md § Total Complexity](MATRIX.md#total-complexity)).

With `internal/arith`'s three-tier stack:
- **Below `220,000` bits** (`110,000` on 32-bit): Schoolbook (`< 12`/`40` limbs) and symmetric Karatsuba ($\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$) [[3]](../REFERENCES.md#ref-3).
- **Recursive Fermat FFT (`<= 192M` limbs)**: Schönhage–Strassen over $\mathbb{Z}/(2^{n'}+1)$ [[1]](../REFERENCES.md#ref-1) with recursive negacyclic FFT above `704` limbs ($O(n \log n \log \log n)$).
- **3-Prime 64-bit 5-Smooth NTT (`> 192M` limbs)**: Bailey 4-step strip-mined L2-fused transforms + 2-pass parallel Garner 192-bit CRT, supporting Direct (`40.511 GiB` @ `100B`) and Compact Karatsuba `N/2` (`28.335 GiB` @ `100B` under `-memory-limit 44G`).

## Measured ABBA Benchmarks (`CPU/` v5 vs `CPU_new/`, `2026-12-30`)

Cold-vs-cold `benchstat -ignore pkg` (`n = 8`, `Intel Core Ultra 9 275HX`, see [`../PERFORMANCE.md`](../PERFORMANCE.md)):
- **`BenchmarkFibonacci` (`FastDoubling`/`MatrixExp` × `100K..100M`)**: geomean `-6.37%` `sec/op` (`FastDoubling/1M` `-35.54%`, `FastDoubling/100M` `-11.16%`, `MatrixExp/100M` `-4.34%`), `-12.92%` `allocs/op`.
- **`BenchmarkNTT` (`4K`/`32K`/`128K` words)**: geomean `-22.97%` `sec/op`, `-94.57%` `allocs/op` (`78.00 / 32.00 / 40.50 < 100` on `32K_words`).

## When to Use Each Algorithm

- **Fast Doubling (`-algo fast`)**: default choice for single-algorithm production runs (`F(0)` through `F(100B)`), using the fewest multiplications and lowest interior memory (`~2.66×` arena + detached final slices).
- **Matrix Exponentiation (`-algo matrix`)**: independent algebraic cross-check (`signedNat` + `FibSym` + Strassen-Winograd) and intra-operation `LocalFFTCache` showcase.
- **Comparison (`-algo all`)**: verifies exact agreement between `fast` and `matrix` over a shared `*arith.Engine`.
