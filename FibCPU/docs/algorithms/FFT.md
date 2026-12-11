# FFT Multiplication for Large Integers

> **Complexity**: Schönhage–Strassen Fermat-ring FFT [[1]](../REFERENCES.md#ref-1). Since `v5.1.0` (`PERF-13`), `fermat.Mul` and `fermat.Sqr` recurse into a negacyclic FFT above `1,800` words (`getFermatRecursiveFFTThreshold()`) with `k'` growing past `16`, achieving the true **$O(n \log n \log \log n)$** asymptotic bound — see [Complexity Analysis](#complexity-analysis). Numbers in brackets refer to [`docs/REFERENCES.md`](../REFERENCES.md).
> **Used by**: `"fft"` at every size; `"fast"` from `n = 633 790` up and `"matrix"` from `n = 841 183` up at the calibrated `DefaultFFTThreshold = 220_000` bits (`PERF-14`, `bench-fft-threshold-2026-12.txt`) — see [FFT Routing](#fft-routing), which is the canonical description of the switch.

## Introduction

FFT multiplication turns an integer product into a convolution of its pieces, computed by a **Fast Fourier Transform** [[4]](../REFERENCES.md#ref-4): quadratic schoolbook multiplication costs O(n^2), Karatsuba [[3]](../REFERENCES.md#ref-3) O(n^log2 3) ≈ O(n^1.585), and the recursive FFT of Schönhage and Strassen [[1]](../REFERENCES.md#ref-1) O(n log n log log n). Prior to `v5.1.0`, `internal/bigfft` ran a single FFT level over Karatsuba (`Θ(n^log2 3)`); since `PERF-13`, `fermat.Mul`/`Sqr` recurse via negacyclic FFT above 1,152 words (`ADR-0016 D3`, 1,800 words in `v5.1.0`), restoring true O(n log n log log n) scaling ([Complexity Analysis](#complexity-analysis)). In `v5.1.0`, `DefaultFFTThreshold` was tuned from `500_000` to **`220_000` bits** via an idle ABBA sweep (`docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md), `PERF-14`), and `estimateFFTThresholdForHeuristic` (`internal/config/thresholds.go`) is aligned to `220_000` bits on 64-bit targets (`110_000` bits on 32-bit).

Even at 220,000 bits, that figure is compared against an intermediate operand, not against `F(n)`, and each calculator compares it at a different site — the full mechanism is laid out in [FFT Routing](#fft-routing) below.

## Mathematical Principle

### Convolution and Multiplication

Multiplication of two integers can be viewed as a **convolution** of their digits:

```
x = Sum_i a_i * beta^i        y = Sum_j b_j * beta^j        (beta = 2^(64*m), pieces of m words)

x * y = Sum_k c_k * beta^k    where  c_k = Sum_i a_i * b_(k-i)
```

The term c_k is the **discrete convolution** of sequences {a_i} and {b_j}. The c_k are
larger than beta, so recombining them into x*y needs carries.

### Convolution Theorem

The convolution theorem states that:

```
DFT(a * b) = DFT(a) * DFT(b)  (pointwise multiplication)
```

Where `*` is convolution and DFT is the Discrete Fourier Transform.

Therefore:
```
a * b = IDFT(DFT(a) * DFT(b))
```

### Visualization

```mermaid
sequenceDiagram
    participant A as Number A
    participant B as Number B
    participant FFT as FFT Engine
    participant Res as Result

    A->>FFT: Convert to limbs
    B->>FFT: Convert to limbs
    FFT->>FFT: Zero Padding (Power of 2)
    FFT->>FFT: Forward FFT (A)
    FFT->>FFT: Forward FFT (B)
    FFT->>FFT: Pointwise Multiplication (A*B)
    FFT->>FFT: Inverse FFT (Result)
    FFT->>Res: Carry Propagation
    Res->>Res: Reassemble BigInt
```

### FFT Multiplication Algorithm

The generic scheme — pad, transform both operands, multiply pointwise, transform back,
propagate carries — takes this concrete form in `internal/bigfft` (`fftSize`,
`valueSize` in `fft.go`; `Poly.Transform`, `PolValues.Mul`/`Sqr`, `InvTransform` in
`fft_poly.go`):

1. **Split.** For a product of `W` words, `fftSize` picks `k` from the table
   `fftSizeThreshold` and cuts each operand into pieces of `m = W>>k + 1` words, so that
   `K = 2^k` pieces hold the whole product: the convolution is **cyclic with zero padding**,
   nothing wraps around.
2. **Coefficient ring.** Each piece becomes an element of Z/(2^n'+1), with n' the smallest
   multiple of max(2^(k-2), 64) bits above `2·m·64 + k` (`valueSize(k, m, 2)`) — large enough
   that no c_k is truncated.
3. **Forward transforms.** Evaluate at θ^i, i = 0..K−1, where θ = 2^(l/2) is a K-th root of unity mod
   2^n'+1 (2^n' = 2^(K·l/4)). An integer power of 2 is a shift; the half power uses
   √2 ≡ 2^(3n'/4) − 2^(n'/4) (`fermat.ShiftHalf`), so every butterfly is shifts, an add and
   a subtract — no multiplication — radix-2 as in [[4]](../REFERENCES.md#ref-4).
4. **Pointwise products.** K products mod 2^n'+1 (`fermat.Mul`/`Sqr`, `fermat.go`):
   - Under `smallMulThreshold` (30 words): schoolbook `basicMul` / single-pass `basicSqr` (`PERF-04`).
   - Between 30 and `getFermatRecursiveFFTThreshold()` (`1,800` words by default): `math/big` Karatsuba followed by linear-time `reduceTo`.
   - **Above `1,800` words (`PERF-13`)**: recursive **negacyclic FFT** (`fermatNegacyclicMulTo`/`SqrTo` via `ntransformWithBump`/`invNTransformWithBump`) when `K' = 2^k' >= 4` divides `n'` (with `negacyclicTargetK` scaling past `k = 16`), or uncached cyclic FFT (`fermatCyclicMulTo`/`SqrTo`) for arbitrary `n'`, strictly decreasing `subN < n'` until termination.
5. **Inverse transform and recombination**, with parallel in-place `divByPow2` normalization (`normalizeInvTransform`, `PERF-04`) and carry propagation back into a `big.Int`.

Squaring transforms one operand instead of two (2 transforms instead of 3). On the
`"fast"` and `"fft"` calculators under Takahashi's 2-squaring recurrence (`PERF-09`),
each interior doubling step performs **4 transforms** (`executeTakahashiStepFFT`: 2
forward + 2 pointwise squares + 2 inverse, down from 5 transforms in the old 3-product
loop), and the final bit `i == 0` performs **3 transforms** (`executeTakahashiFinalStepFFT`:
2 forward + 1 pointwise product + 1 inverse) for both even and odd `n`.

## Implementation in FibCalc

The FFT multiplication is implemented in the `internal/bigfft` package using a **Fermat FFT** operating in the ring Z/(2^n' + 1), where the roots of unity are powers of √2 and multiplying by them becomes shifts and adds (steps 2–3 above). The package is derived from `remyoudompheng/bigfft` [[12]](../REFERENCES.md#ref-12).

For the implementation itself (public API, Fermat arithmetic, recursive negacyclic FFT, memory management, transform cache, fast decimal/scientific formatting), see [BIGFFT.md](BIGFFT.md).

## FFT Routing

**This section is the canonical description of FFT routing for this repository.** It answers, in one place: where the switch is taken, on which operand, with which threshold value, where that value comes from, and for which `n` the FFT actually runs. The other pages — [FAST_DOUBLING.md](FAST_DOUBLING.md), [MATRIX.md](MATRIX.md), [BIGFFT.md](BIGFFT.md), [COMPARISON.md](COMPARISON.md), [GMP.md](GMP.md), and outside `docs/algorithms/` the `README.md`, [`../ARCH.md`](../ARCH.md), [`../PERFORMANCE.md`](../PERFORMANCE.md) and [`../CALIBRATION.md`](../CALIBRATION.md) — link here rather than restate the rule, so it drifts in one file or in none.

The short version: there is **no single FFT switch**. `FFTThreshold` is compared against different operands at different points of the call graph, is ignored outright on two of the five paths below, and on the default `"fast"` calculator does not choose a multiplication routine at all — it chooses a whole doubling-step implementation.

### Where `FFTThreshold` is read

| Path | Decision site | Predicate | What runs above it | Reads the transform cache? |
|---|---|---|---|---|
| `"fast"` (`FastDoublingCalculator`, the default algorithm) | `AdaptiveStrategy.executeTakahashiStep` / `executeTakahashiFinalStep`, `internal/fibonacci/strategy.go` | `opts.FFTThreshold > 0 && state.FK.BitLen() > opts.FFTThreshold` — a **single** operand `a = F(k)` (the fallback 3-product `ExecuteStep`/`ExecuteFinalStep` tests `state.FK1.BitLen()`) | `executeTakahashiStepFFT` (4 transforms) / `executeTakahashiFinalStepFFT` (3 transforms) in `internal/fibonacci/fft.go`: `PolyFromInt` + `TransformWithBump`, **no further threshold test** | **no** |
| `"fast"`, below that gate | `executeTakahashiStepMultiplications` / `executeTakahashiFinalStepMultiplications` → `smartSquare` / `smartMultiply` | `bx > t` / `bx > t && by > t` | nothing — unreachable on interior steps (`c < a <= t`) | n/a |
| `"fft"` (`FFTBasedCalculator`) | `FFTOnlyStrategy.executeTakahashiStep` / `executeTakahashiFinalStep`, `strategy.go` | none | `executeTakahashiStepFFT` / `executeTakahashiFinalStepFFT` on every step past the `uint64` prefix; `FFTThreshold` is **not read** on this path | **no** |
| `"matrix"` (`MatrixCalculator`) | `executeMatrixFFTProducts` / `squareThreeMatrixElementsFFT` (`matrix_ops.go`) and `multiplicationTask` / `squaringTask` (`common.go`) | `bx > t && by > t` (products); `bx > t` (squares) | `localFFTCache` + `TransformCachedWithBump` (bulk ops, `PERF-10`) or `bigfft.MulTo` / `bigfft.SqrTo` | **yes** — local intra-op sharing + global `TransformCache` (`internal/calibration/microbench.go` also reaches global cache) |
| `-tags gmp` (`GMPCalculator`) | — | — | libgmp picks its own algorithm; the `Options` thresholds are ignored ([GMP.md](GMP.md)) | n/a |

Two consequences follow immediately, and both contradict the "2-tier multiplication" story the name `smartMultiply` suggests:

1. **Tier 1 of `smartSquare` is dead code on `"fast"` interior steps.** Reaching `executeTakahashiStepMultiplications` means `state.FK.BitLen() <= t`, and `c = F(k-1) <= F(k) = a`, so both operands are at or below `t` (`smartMultiply` on `2*a + c` at the final odd bit can exceed `t` by at most 2 bits only in the rare boundary where `a` sits within 2 bits of `t`). See [FAST_DOUBLING.md § Where this actually fires — and where it cannot](FAST_DOUBLING.md#where-this-actually-fires--and-where-it-cannot).
2. **The FFT step on `"fast"` never consults the transform cache.** `executeTakahashiStepFFT` transforms through `TransformWithBump`, while the global cache is read only by `TransformCachedWithBump` / `bigfft.Mul`/`MulTo`/`Sqr`/`SqrTo` (`internal/fibonacci/options.go:configureFFTCache`). Tuning `FFTCacheMaxEntries` on a `"fast"` run changes nothing. See [BIGFFT.md § FFT Transform Caching](BIGFFT.md#fft-transform-caching).

### Routing diagram

```mermaid
flowchart TD
    Opts["opts.FFTThreshold = t<br/>normalizeOptions rewrites 0 to 220 000"]

    subgraph FAST["algo fast — FastDoublingCalculator"]
        FA["AdaptiveStrategy.executeTakahashiStep<br/>strategy.go"] --> FG{"FK.BitLen() &gt; t ?"}
        FG -- yes --> FFFT["executeTakahashiStepFFT / FinalStepFFT<br/>fft.go (4 / 3 transforms)<br/>no threshold re-check, no transform cache"]
        FG -- no --> FSTD["executeTakahashiStepMultiplications<br/>smartSquare / smartMultiply"]
        FSTD --> FT2["Tier 2: math/big Karatsuba"]
    end

    subgraph FFTC["algo fft — FFTBasedCalculator"]
        XA["FFTOnlyStrategy.executeTakahashiStep<br/>strategy.go"] --> XFFT["executeTakahashiStepFFT / FinalStepFFT<br/>unconditional, t ignored"]
    end

    subgraph MAT["algo matrix — MatrixCalculator"]
        MA["ExecuteMatrixLoop, iteration i<br/>matrix_framework.go<br/>p = Q^(2^i), res = Q^(e mod 2^i), e = n-1"]
        MA --> MSQ["squareSymmetricMatrix (3 sqrs on Q^k)<br/>matrix_ops.go"]
        MA --> MMU["multiplyMatrices (6 Strassen on Q^r)<br/>matrix_ops.go"]
        MSQ --> MGS{"first gate to open:<br/>a = F(2^i+1), bx &gt; t ?"}
        MMU --> MGM{"first gate to open:<br/>P2 = res.a x p.a, both &gt; t ?"}
        MGS -- yes --> MT1["Tier 1: localFFTCache + TransformCachedWithBump / bigfft"]
        MGM -- yes --> MT1
        MGS -- no --> MT2["Tier 2: math/big Karatsuba"]
        MGM -- no --> MT2
    end

    Opts --> FA
    Opts --> MA
    MT1 --> IG{"second gate, inside bigfft:<br/>both operands &gt; 1800 words<br/>= 115 200 bits (64-bit) / 57 600 (32-bit)"}
    IG -- yes --> CORE["fftmulTo / localFFTCache — reads TransformCache"]
    IG -- no --> MB["math/big fallback"]
```

The `-tags gmp` calculator has no box in this diagram because it has no branch: libgmp selects its own multiplication algorithm and the `Options` thresholds are never read ([GMP.md](GMP.md)).

### The two gates are in series, not the same gate

`fibonacci.Options.FFTThreshold` counts **bits**; `bigfft`'s own `fftThreshold` counts **words** and defaults to `defaultFFTThresholdWords = 1800` (`internal/bigfft/fft.go`), i.e. 115,200 bits on a 64-bit host (57,600 bits on 32-bit). Passing the first gate does not exempt an operand from the second: `bigfft.MulTo` re-tests `xwords > t && ywords > t` and silently falls back to `math/big` below it.

In practice the second gate never bites on the `"matrix"` path for the calibrated heuristic values (`220,000` bits on 64-bit, `110,000` bits on 32-bit — both nearly 2× the `1,800`-word floor); an explicit `--fft-threshold` below 115,200 bits on 64-bit would open the bit gate while the word gate stays shut. It also matters for `"fft"`: `FFTOnlyStrategy.Multiply`/`Square` route through `bigfft.MulTo`/`SqrTo` and therefore honour the word gate, while `FFTOnlyStrategy.executeTakahashiStep` calls `executeTakahashiStepFFT`, which bypasses it entirely.

### Which values of n reach the FFT

Three production paths, three different answers, and none of them is a threshold on
`bitlen(F(n))`. Two are trivial: `FFTOnlyStrategy` never reads `FFTThreshold`, so
`"fft"` takes `executeTakahashiStepFFT` on every step past the `uint64` prefix; and
`-tags gmp` has no threshold at all ([GMP.md](GMP.md)). The two paths that answer
with a number — `"fast"` and `"matrix"` — are below, and at the calibrated
`DefaultFFTThreshold = 220_000` bits (`PERF-14`) they cross at **633,790** and
**841,183** respectively.

#### The `"fast"` path

On the `"fast"` calculator (Takahashi), the gate reads `state.FK`, the running `F(k)` — **not** `F(n)`. At the entry of the final step (`i == 0`), `k = ⌊n/2⌋`, so the largest value the gate ever sees is `bitlen(F(⌊n/2⌋)) ≈ 0.69424 · n/2`. The FFT therefore fires only from

```
n  ≥  2 · M(t)  ≈  2.881 · t
```

upward — once `F(n)` is roughly **twice** the threshold. Solved exactly for the current 32-bit and 64-bit defaults (and the pre-`v5.1.0` `500,000`-bit default for reference):

| `FFTThreshold` (and where it comes from) | Smallest `n` with at least one FFT step | `bitlen(F(n))` there |
|---|---|---|
| **110 000** — 32-bit heuristic (`estimateFFTThresholdForHeuristic`, `PERF-14`) | **316 896** | 220 002 |
| **220 000** — 64-bit default & heuristic (`DefaultFFTThreshold`, `PERF-14`) | **633 790** | 440 003 |
| 500 000 — historical pre-`v5.1.0` default | 1 440 424 *(1 440 422 on legacy `FK1`)* | 1 000 002 |

And, at the current **`220,000`-bit** default, how many of the loop's steps take the FFT branch:

| `n` | doubling steps (`bits.Len64(n)`) | of which routed to `executeTakahashi*StepFFT` |
|---|---|---|
| 400 000 | 19 | 0 |
| 600 000 | 20 | 0 |
| 700 000 | 20 | 1 |
| 1 000 000 | 20 | **1** |
| 1 500 000 | 21 | 2 |
| 10 000 000 | 24 | 4 |
| 100 000 000 | 27 | 8 |

Thus at `v5.1.0` (`DefaultFFTThreshold = 220_000`), **`-n 1000000` now takes 1 FFT step** (at `F(500,000)` = `347,121` bits), which drove the **−40.81 %** speedup on `FastDoubling/1M` in `docs/audits/bench-fft-threshold-2026-12.txt` *(Git history, [`INDEX.md`](../audits/INDEX.md))*. `-n 400000` and `-n 600000` still remain purely in `math/big`. To re-derive these counts, iterate `k = n >> (i+1)` for `i` from `bits.Len64(n)-1` down to `0` and count how often `bitlen(F(k)) > t`.

#### The `"matrix"` path

The `"fast"` number above does **not** transfer here, and the gap is about 330 000.

Write `e = n - 1` and `nb = bits.Len64(e)`, the iteration count of
`ExecuteMatrixLoop` (the loop at `internal/fibonacci/matrix_framework.go:63`, with
the `multiplyMatrices` call at `:73` and the squaring at `:81`).
`matrixState.Reset` (`matrix_types.go:88`) starts `res` at the identity and `p` at Q,
and the loop squares `p` on every iteration but the last and multiplies `res` by `p`
on every set bit of `e`. So at the **entry** of iteration `i` the loop holds

```
p   = Q^(2^i)            res = Q^(r),  r = e mod 2^i
```

and both are symmetric Fibonacci matrices, `Q^m = [[F(m+1), F(m)], [F(m), F(m-1)]]`.
Every operand any guard ever inspects is therefore a Fibonacci number, or a small
signed combination of two of them.

**The squaring branch: four products, four guards, one decisive.**
`squareSymmetricMatrix` (`internal/fibonacci/matrix_ops.go:205`) dispatches three
`smartSquare` and one `smartMultiply` per iteration, all on `p = Q^(2^i)`:

| Product | Operand(s) | Guard | Opens when |
|---|---|---|---|
| `smartSquare(a)` | `a = F(2^i + 1)` | one operand, `bx > t` | `bitlen(F(2^i + 1)) > t` |
| `smartSquare(b)` | `b = F(2^i)` | one operand, `bx > t` | `bitlen(F(2^i)) > t` |
| `smartSquare(d)` | `d = F(2^i - 1)` | one operand, `bx > t` | `bitlen(F(2^i - 1)) > t` |
| `smartMultiply(b, a+d)` | `b = F(2^i)`, `a+d = L(2^i)` | **both** operands | `bitlen(F(2^i)) > t` |

The multiplication's `&&` is decided by its *smaller* operand, and that operand is
always `b`: `a + d = F(2^i+1) + F(2^i-1)` is the Lucas number `L(2^i)`, and
`L(2^i) > F(2^i+1) > F(2^i) = b`. So it opens at
exactly the same `i` as `smartSquare(b)`, and the decisive guard — the first of the
four to open as `i` grows — is `smartSquare(a)`, since `a > b > d`. The guards being
per-operand, one iteration can send 0, 1, 2, 3 or 4 of its four products to `bigfft`;
only once `bitlen(F(2^i - 1)) > t` does an entire squaring go FFT.

**But the multiplication branch fires first.** At the last iteration (`i = nb-1`,
whose bit is always set) `res = Q^r` with `r = e` minus its top bit — an exponent that
can reach `2^(nb-1) - 1`, nearly **twice** the largest exponent any squaring reaches
(`2^(nb-2)`). Both dispatches of `multiplyMatrices` contain the product `res.a × p.a`
— `ae` in `multiplyMatrix2x2`, `P2` in `multiplyMatrixStrassen` — and its smaller
operand, `res.a = F(r+1)`, is the largest "smaller operand" among the seven (or
eight) products, so `P2` is the first of them to open. It is normally tied:
`P5 = S1 × S5` has `S1 = res.c + res.d = F(r+1)` for its smaller operand too (the
classic dispatch ties `ae` with `af = res.a × p.b` the same way), which is why the
boundary values in the table below fire **two** products rather than one. Either
way the first-fire `n` is independent of `StrassenThreshold`: whichever dispatch is
chosen, the same operand pair decides.

One product on this path can never fire at any `n`: Strassen's
`S2 = A21 + A22 - A11` is **identically zero** here, because `res` is a symmetric
Fibonacci matrix and `F(r) + F(r-1) = F(r+1)`. `P1 = S2 × S6` is a multiplication by
zero at every iteration.

**The threshold.** Let `M(t)` be the smallest `m` with `bitlen(F(m)) > t`, and
`J(t) = ⌈log2 M(t)⌉`. A `"matrix"` run sends at least one product to `bigfft`
exactly when

```
n  ≥  2^J(t) + M(t)
```

and the predicate is monotone in `n`, so this really is a single threshold: for
`nb = J+1` the run is `n = 2^J + r + 1` and the multiplication guard needs
`r + 1 ≥ M`; from `n = 2^(J+1) + 1` on, `nb ≥ J+2`, the squaring at `i = J` exists and
fires for every `n`. Nothing depends on the binary *shape* of `n - 1` — that only
changes how many products fire, not whether any does.

| `FFTThreshold` | `M(t)` | `J(t)` | Smallest `n` with ≥ 1 FFT product | First product to fire | Smallest `n` at which the squaring branch alone fires |
|---|---|---|---|---|---|
| **110 000** (32-bit heuristic, `PERF-14`) | 158 448 | 18 | **420 592** | `P2`, iteration 18 | 524 289 |
| **220 000** (64-bit default & heuristic, `PERF-14`) | 316 895 | 19 | **841 183** | `P2`, iteration 19 | 1 048 577 |
| 500 000 (historical pre-`v5.1.0` default) | 720 212 | 20 | 1 768 788 | `P2`, iteration 20 | 2 097 153 |

Note: since `PERF-10`, `multiplyMatrixStrassen` skips `P1 = S2 * S6` whenever `S2 == 0` (all Fibonacci `Q^r`), `squareSymmetricMatrix` uses 3 squarings (`b*(a+d) = a^2 - d^2`) when `a - d == b`, and bulk FFT operations share forward transforms locally via `localFFTCache` + `TransformCachedWithBump`. At `220,000` bits, `MatrixExp/1M` drops **−14.93 %** and `MatrixExp/10M` drops **−18.42 %** compared to `500,000` bits (`docs/audits/bench-fft-threshold-2026-12.txt`, Git history — see [`INDEX.md`](../audits/INDEX.md)).

#### Reading these numbers under `-algo all`

The CLI default is `-algo all` (`DefaultAlgo = "all"`,
`internal/config/config.go`), and `GetCalculatorsToRun` runs **every**
registered calculator (`internal/orchestration/calculator_selection.go`). At the
calibrated `DefaultFFTThreshold = 220_000` bits:

| `n`, default threshold (`220 000` bits) | `"fast"` | `"matrix"` | `"fft"` |
|---|---|---|---|
| 400 000 | no FFT | no FFT | FFT at every big-int step |
| 633 790 | **first FFT step** | no FFT | FFT at every big-int step |
| 841 183 | FFT | **first FFT product** | FFT at every big-int step |
| 1 000 000 | 1 FFT step (`347K` bits) | FFT active | FFT at every big-int step |

Pass `-algo fast` or `-algo matrix` to isolate the path a table above describes.

### Configuration

The FFT threshold is configured via the `fibonacci.Options` struct:

```go
opts := fibonacci.Options{
    FFTThreshold: 220_000,  // Default: 220,000 bits (calibrated PERF-14)
}
```

Setting `FFTThreshold` to 0 does **not** disable FFT: `normalizeOptions()` rewrites a
zero threshold to `DefaultFFTThreshold` (`220_000`) on every calculation path. Pass
`-1` (`config.ThresholdDisabled`) to disable FFT on `"fast"` and `"matrix"`; `"fft"`
never reads the field.

### Where the threshold value comes from

Two mechanisms produce a value for `FFTThreshold`:

**1. Calibrated hardware heuristic** — `EstimateOptimalFFTThreshold`
(`internal/config/thresholds.go`) is applied by `ApplyAdaptiveThresholds` to a
CLI threshold left at 0. Since `v5.1.0` (`PERF-14`,
`docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`INDEX.md`](../audits/INDEX.md)),
it aligns directly with `DefaultFFTThreshold` and scales by machine word size:

| Condition | Threshold returned |
|-----------|--------------------|
| word size != 64 (32-bit) | **110,000 bits** (proportional to `bigfft`'s half-sized 32-bit word floor) |
| 64-bit (all SIMD tiers) | **220,000 bits** (measured ABBA optimum across `FastDoubling` and `MatrixExp`) |

**2. Timed calibration** — `internal/calibration` runs micro-benchmarks
(`FastStrategy`) and full sweeps (`CompleteStrategy` over `GenerateFFTThresholds()`,
bracketing `220,000` from `150K` to `1M` bits alongside `-1`), writing a **v5**
profile (`CurrentProfileVersion = 5`, `ADR-0015 D6`). See [CALIBRATION.md](../CALIBRATION.md).

**Resolution order.** Highest first:
CLI flags (`--fft-threshold`) → environment (`FIBCALC_FFT_THRESHOLD`) → valid v5
cached profile → hardware heuristic (`220,000` / `110,000`) → static default
`DefaultFFTThreshold = 220_000` in `internal/fibonacci/constants.go`.

## Interaction with Parallelism

### Contention Problem

The FFT algorithm tends to **saturate CPU resources** as it performs many parallel memory operations internally. Running multiple FFT multiplications in parallel causes contention.

### Implemented Solution

Both `shouldParallelizeMultiplicationCached` (`internal/fibonacci/fastdoubling.go`) and `shouldParallelizeMatrix` (`internal/fibonacci/matrix_framework.go`, `PERF-10`) disable external parallelism when FFT is active, re-enabling it only above `ParallelFFTThreshold = 5,000,000` bits:

```go
// shouldParallelizeMultiplicationCached, internal/fibonacci/fastdoubling.go
// maxBitLen = max(fkBitLen, fk1BitLen)
if opts.FFTThreshold > 0 && maxBitLen > opts.FFTThreshold {
    // FFT will be used: parallelism is re-enabled only for
    // extremely large numbers (> ParallelFFTThreshold = 5M bits).
    return maxBitLen > ParallelFFTThreshold
}
```

## FFT-Based Calculator

The `"fft"` calculator uses `DoublingFramework` with `FFTOnlyStrategy`. Since `v5.1.0` (`PERF-07`, `PERF-09`), it shares `stateCache` (GC-immune arena + bump slot), runs Takahashi's 2-squaring recurrence, and honors `ParallelThreshold` / `ParallelFFTThreshold` on the same footing as `FastDoublingCalculator`:

```go
type FFTBasedCalculator struct {
    stateCache
}

func (c *FFTBasedCalculator) Name() string {
    return "FFT-Based Doubling"
}

func (c *FFTBasedCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback,
    n uint64, opts Options) (*big.Int, error) {
    s := c.acquireStateForN(n)
    normalizedOpts := normalizeOptions(opts)
    useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0

    strategy := &FFTOnlyStrategy{}
    framework := NewDoublingFramework(strategy)

    raw, err := framework.ExecuteDoublingLoop(ctx, reporter, n, normalizedOpts, s, useParallel)
    if err != nil {
        c.releaseState(s)
        return nil, err
    }
    return c.releaseStateWithResult(s, raw), nil
}
```

This calculator is used to isolate the FFT path for benchmarking, regression testing, and algorithm comparison; on the 2-vCPU 2026-12 host it slightly edges out `FastDoubling` at F(100M) (`825.7 ms` vs `881.2 ms`, `docs/audits/bench-scale-2026-12.txt` in Git history — see [`INDEX.md`](../audits/INDEX.md)).

## Complexity Analysis

### Four bounds, one implementation

| Algorithm | Bound for an n-bit product | Present in this project? |
|---|---|---|
| Schoolbook | Θ(n^2) | yes — `basicMul`/`basicSqr` in `bigfft/fermat.go` under 30 words; `math/big` under 40 words [[13]](../REFERENCES.md#ref-13) |
| Karatsuba [[3]](../REFERENCES.md#ref-3) | Θ(n^log2 3) ≈ n^1.585 | yes — `math/big.Int.Mul`, Tier 2 of `smartMultiply`, and Fermat residues from 30 to `1,800` words |
| Toom-Cook 3 | Θ(n^log3 5) ≈ n^1.465 | **no** — `math/big` stops at Karatsuba [[13]](../REFERENCES.md#ref-13) |
| **Schönhage–Strassen, recursive** [[1]](../REFERENCES.md#ref-1) | **$O(n \log n \log \log n)$** | **yes (since `v5.1.0`, `PERF-13`)** — `fermat.Mul`/`Sqr` recurse via negacyclic FFT above `1,800` words with `k'` unbounded past `16` |
| Harvey–van der Hoeven [[2]](../REFERENCES.md#ref-2) | O(n log n) | **no** — nor in GMP 6.3.0 [[11]](../REFERENCES.md#ref-11) |

Prior to `v5.1.0`, `fermat.Mul` sent every pointwise product back to `math/big` Karatsuba and `fftSize` capped `k` at `16`, leaving asymptotic complexity at `Θ(n^log2 3)` past `n ≈ 9.06·10^8`. In `v5.1.0` (`PERF-13`), `fermat.Mul` / `fermat.Sqr` (`internal/bigfft/fermat.go`) check `n >= getFermatRecursiveFFTThreshold()` (default `max(getFFTThreshold(), 1800)` = **1,800 words**):

- **Direct negacyclic recursion (`fermatNegacyclicMulTo` / `fermatNegacyclicSqrTo`)**: `selectNegacyclicFFTParams(n)` selects `K' = 2^k' >= 4` dividing `n` near `negacyclicTargetK(n)` (scaling smoothly past `k = 16` above 600 MiB bits), rounds `subN*_W >= 2*m'*_W + k' + 1` to a multiple of `max(K', _W)` so `θ` is an exact primitive `(2K')`-th root of unity, enforces strict `subN < n` termination, and executes bump-backed `ntransformWithBump` / `invNTransformWithBump` with zero bump fallbacks and non-blocking `getSemaphore()` parallelism.
- **Arbitrary-`n` fallback (`fermatCyclicMulTo` / `fermatCyclicSqrTo`)**: when no suitable power-of-two `K'` divides `n`, runs an uncached cyclic FFT followed by `reduceTo` (never polluting `TransformCache` with ephemeral inner residues).

Because each recursive level reduces operand size from `n'` to `O(√n')` with `O(log log n)` recursion depth, every pure-Go calculator (`"fast"`, `"fft"`, `"matrix"`) now achieves true Schönhage–Strassen **$O(n \log n \log \log n)$** asymptotic bit complexity.

Measured scaling of recursive negacyclic `fermat.Mul` / `fermat.Sqr` against Karatsuba (`BenchmarkFermatRecursiveVsKaratsuba`, `linux/amd64`, 2 vCPUs, `PERF-13`):

| Residue `n` (words) | `Mul` recursive vs Karatsuba | Speedup | `Sqr` recursive vs Karatsuba | Speedup |
|---|---|---|---|---|
| 2,048 | 810 µs vs 1,468 µs | **1.81×** | 590 µs vs 1,009 µs | **1.71×** |
| 3,328 | 1,101 µs vs 3,122 µs | **2.84×** | 881 µs vs 2,124 µs | **2.41×** |
| 8,192 | 3,490 µs vs 13,370 µs | **3.83×** | 2,150 µs vs 9,143 µs | **4.25×** |
| 16,384 | 6,798 µs vs 39,453 µs | **5.80×** | 4,527 µs vs 27,618 µs | **6.10×** |

### Crossover Point

```
                    |
    Calculation     |     /
     time           |    /  <- math/big Karatsuba, Θ(n^1.585)
                    |   /
                    |  /
                    | /       <- internal/bigfft: recursive Schönhage-Strassen FFT,
                    |/     ______   O(n log n log log n)
                    +------------------
                         220k bits      Operand size (bits)
```

The 220k-bit mark is the measured ABBA optimum `DefaultFFTThreshold = 220_000` (`internal/fibonacci/constants.go`, `docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`INDEX.md`](../audits/INDEX.md)). Because it applies to an *operand*, it activates at **`n = 633,790`** on `"fast"` (`F(k)`) and **`n = 841,183`** on `"matrix"` (`res.a × p.a`).

### FFT Overhead

FFT overhead comes from:
1. Conversion `big.Int` → FFT polynomial representation
2. Padding to next power of 2
3. Forward and inverse FFT
4. Carry propagation

## Usage

### Go API

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("fft")
result, _ := calc.Calculate(ctx, progressChan, 0, 100_000_000, fibonacci.Options{})
```

### Benchmarks

```bash
# Benchmark FFT-based calculator (sub-benchmark of BenchmarkFibonacci)
go test -bench='BenchmarkFibonacci/FFTBased' -benchmem -run='^$' ./internal/fibonacci/

# Benchmark bigfft package directly (incl. BenchmarkFermatRecursiveVsKaratsuba)
go test -bench=. -benchmem ./internal/bigfft/
```

## Cross-References

- [BIGFFT.md](BIGFFT.md) -- Implementation internals: public API, Fermat arithmetic, recursive negacyclic FFT, memory management, transform caching, fast decimal/scientific formatting
- [FAST_DOUBLING.md](FAST_DOUBLING.md) -- The `"fast"` path: Takahashi 2-squaring and FFT step gating
- [MATRIX.md](MATRIX.md) -- The one production path where the 2-tier `smartMultiply` really is 2-tier, plus local FFT sharing
- [COMPARISON.md](COMPARISON.md) -- Algorithm comparison and benchmarks
- [GMP.md](GMP.md) -- The path that ignores `FFTThreshold` entirely

## References

Full entries, with verified DOIs, in [`docs/REFERENCES.md`](../REFERENCES.md):
[[1]](../REFERENCES.md#ref-1) Schönhage & Strassen 1971 — recursive Fermat-ring FFT bound;
[[2]](../REFERENCES.md#ref-2) Harvey & van der Hoeven 2021 — the O(n log n) bound, not implemented;
[[3]](../REFERENCES.md#ref-3) Karatsuba & Ofman 1962;
[[4]](../REFERENCES.md#ref-4) Cooley & Tukey 1965;
[[10]](../REFERENCES.md#ref-10) Brent & Zimmermann 2010, ch. 2;
[[11]](../REFERENCES.md#ref-11) GMP 6.3.0 manual, § FFT Multiplication;
[[12]](../REFERENCES.md#ref-12) `remyoudompheng/bigfft`, the upstream;
[[13]](../REFERENCES.md#ref-13) `math/big` `natmul.go`.
