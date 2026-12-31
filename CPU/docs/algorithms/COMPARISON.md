# Algorithm Comparison

> **Scope**: Comparison of v6.0.0 execution modes in `internal/fib` (`*fib.Runner` over a shared `*arith.Engine`), arithmetic tiers, memory envelopes, certification support, and verified benchmarks.
> **See also**: [FAST_DOUBLING.md](FAST_DOUBLING.md), [MATRIX.md](MATRIX.md), [FFT.md](FFT.md), [BIGFFT.md](BIGFFT.md), [PERFORMANCE.md](../PERFORMANCE.md)

## Overview

FibCalc (`internal/fib`) provides two native `[]uint64` core algorithms behind `*fib.Runner`, sharing a single `*arith.Engine`, plus parallel cross-verification (`-algo all`) and bounded-memory streaming (`-range` / `-list`):

| Mode | Flag | Core Strategy | Final Step (`i == 0`) | Complexity | Sequences | Interior Memory |
|---|---|---|---|---|---|---|
| **Fast Doubling** | `-algo fast` | `uint64` prefix (`<= 93`/`92`), Takahashi 2-squaring (`a = F(k), c = F(k-1)`) + parallel 2-pass `takahashiCombineEven`/`Odd` [[7]](../REFERENCES.md#ref-7) | `fib`: 1 mul; `lucas`: 1 sqr (even) / 1 mul (odd); `pair`: 2 sqrs + fused `takahashiCombinePairFinal` | $\Theta(M(n))$ | `fib`, `lucas`, `pair` | `~2.66×` 5-slot `Arena` + `Bump` (released before giant NTT final) |
| **Matrix Exponentiation** | `-algo matrix` | Right-to-left $Q^{n-1}$ via `signedNat`: `FibSym` (3 products), 2-squaring $Q^{2^i}$ (`knownFibDet`), Strassen-Winograd fallback + `LocalFFTCache` (muls only) [[8]](../REFERENCES.md#ref-8) | `fib`: 2 muls (`res.a` only); `lucas`/`pair`: 3 muls (`FibSym`) + $L_n = F_n + 2F_{n-1}$ | $\Theta(M(n))$ (higher constant) | `fib`, `lucas`, `pair` | 3 `signedNat` matrices + scratch temps + `fftBump` |
| **Cross-Check** | `-algo all` *(default)* | Runs `fast` and `matrix` concurrently (`errgroup.WithContext`) on one shared `*arith.Engine` | Compares exact `Fib` and `Lucas` equality (`exit 3` on mismatch) | $\Theta(M(n))$ | `fib`, `lucas`, `pair` | Sum of both active states on shared engine |
| **Streaming** | `-range` / `-list` | `StreamRange` (rolling `[]uint64` buffers, `0` alloc/term) or `StreamIndices` (`indexCursor`, additive stepping for `delta <= 64`); defaults to `fast` | Emits `"FIBC"`/`"LUCC"` v1 (`256 KiB` `StreamWriter`) or $O(1)$ `sci` (`1..34` digits) | $O(M(n_{\text{start}}) + \text{len}\cdot L)$ | `fib`, `lucas`, `pair` | `2` (`fib`/`lucas`) or `4` (`pair`) rolling buffers |

The former `-algo fft` and `-tags gmp` modes were removed in [ADR-0019](../adr/0019-native-uint64-stateless-rewrite.md).

## Theoretical Complexity & Arithmetic Tiers

Both `fast` and `matrix` share asymptotic bit complexity $\Theta(M(n))$, where $M(n)$ is the cost of multiplying two $n$-bit integers. Because operand bit lengths double at each iteration, per-step work forms a geometric series dominated by the final steps ([FAST_DOUBLING.md § Total Complexity](FAST_DOUBLING.md#total-complexity), [MATRIX.md § Total Complexity](MATRIX.md#total-complexity)).

With `internal/arith`'s three-tier stack (`limbBits = 64` uniformly on 32-bit and 64-bit targets):

- **Tier 1 (`<= 220,000` bits uniformly on 32-bit and 64-bit)**: multiplication uses `basicMul` (`< 40` limbs) and tiled subtractive Karatsuba (`>= 40` limbs); squaring uses `basicMul` (`< 12` limbs), `basicSqr` (`12..80` limbs), and `karatsubaSqr` (`> 80` limbs) in $\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$ [[3]](../REFERENCES.md#ref-3).
- **Tier 2 (`> 220,000` bits and combined limbs `< 192 << 20`)**: Schönhage–Strassen Fermat FFT over $\mathbb{Z}/(2^{64n}+1)$ [[1]](../REFERENCES.md#ref-1) with recursive bump-hosted negacyclic FFT above `704` limbs ($O(n \log n \log \log n)$).
- **Tier 3 (combined limbs `>= 192 << 20` = `201,326,592` limbs = `1,536 MiB`)**: 3-prime 64-bit `5-smooth` 4-step Bailey NTT + Montgomery $P_3$ + 2-pass parallel 192-bit Garner CRT [[16]](../REFERENCES.md#ref-16), [[17]](../REFERENCES.md#ref-17), [[18]](../REFERENCES.md#ref-18), supporting Direct (`40.511 GiB` peak @ `100B`) and Compact Karatsuba `N/2` (`28.335 GiB` peak @ `100B` when `0 < -memory-limit < 48 GiB`).

## Memory Envelope & Certification

- **Two-regime memory budget (`internal/fib/budget.go`)**: `EstimateMemory(n)` models Fermat (`bytesPerFib < 1,536 MiB`) and sequential NTT (`>= 1,536 MiB`, `NTTBudgetKneeBytes`) with saturating arithmetic (`15.81 GiB` @ `10B`, `28.26 GiB` @ `50B`, `37.51 GiB` @ `100B`), formally verified against overflow in `formal/smt/memory_sat.smt2`.
- **Precision & cryptographic attestation (`internal/fibc`, `internal/cert`)**: exact integer results (zero floating-point truncation), exact 128-bit fixed-point bit lengths (`ExactBitlen`/`ExactBitlenLucas`, verified in `formal/smt/oracle_bitlen.smt2`), canonical `"FIBC"`/`"LUCC"` v1 binary frames (`MaxBitlen = 2^61`), $O(1)$ scientific notation (`1..34` digits), and fail-closed `TitanCert v1/v1.1/v1.2` attestations combining `16..32` CSPRNG 63-bit challenge primes (deterministic Sinclair-7 Miller-Rabin [[23]](../REFERENCES.md#ref-23)), 832-bit Binet bounds, Cassini/Pell witnesses, RFC 6962 Merkle roots [[20]](../REFERENCES.md#ref-20), SHA-256 [[22]](../REFERENCES.md#ref-22), and optional Ed25519 signatures [[21]](../REFERENCES.md#ref-21).

## Measured Benchmarks (v5 vs v6.0.0, `2026-12-30`)

Cold-vs-cold ABBA qualification (`n = 8`, `Intel Core Ultra 9 275HX`, `go1.27.5`, qualified during [ADR-0019](../adr/0019-native-uint64-stateless-rewrite.md) pre-promotion `CPU_new/` -> `CPU/`; see [`../PERFORMANCE.md`](../PERFORMANCE.md) and active regression baseline [`../audits/bench-baseline.txt`](../audits/bench-baseline.txt)):

- **`BenchmarkFibonacci` (`FastDoubling`/`MatrixExp` × `100K..100M`)**: geomean `-6.37%` `sec/op` (`FastDoubling/1M` `-35.54%`, `FastDoubling/100M` `-11.16%`, `MatrixExp/100M` `-4.34%`), `-12.92%` `allocs/op`.
- **`BenchmarkNTT` (`4K`/`32K`/`128K` words)**: geomean `-22.97%` `sec/op`, `-94.57%` `allocs/op` (`78.00 / 32.00 / 40.50 < 100` on `32K_words`).
- **Large-scale ADR-0017 oracles (`-algo fast`, `"FIBC"` v1 `SHA-256` 64/64 exact)**:
  - `1B` (Fermat): `0.695 s` *(pre-PGO)*, `1.651 GiB` peak, `gc = 0`
  - `10B` (Fermat): `7.374 s` *(pre-PGO)*, `9.977 GiB` peak, `gc = 0`
  - `50B` (NTT Direct): `50.710 s`, `20.229 GiB` peak
  - `100B` (NTT Direct / Compact `-memory-limit 44G`): `104.375 s` (`40.511 GiB`) / `130.519 s` (`28.335 GiB`)

## When to Use Each Algorithm

- **Fast Doubling (`-algo fast`)**: default choice for single-algorithm production runs (`F(0)` through `F(100B)`), minimizing multiplications, wall time, and interior memory (`~2.66×` arena + detached final slices).
- **Matrix Exponentiation (`-algo matrix`)**: independent algebraic cross-check (`signedNat` + `FibSym` + Strassen-Winograd) and intra-operation `LocalFFTCache` showcase.
- **Comparison (`-algo all`)**: default CLI mode verifying exact agreement between `fast` and `matrix` over a shared `*arith.Engine` (best for moderate indices where running both is acceptable).
- **Streaming (`-range` / `-list`)**: contiguous ranges or multi-index batches without storing full sequences in RAM.
