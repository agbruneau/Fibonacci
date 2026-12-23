# Fast Doubling Algorithm

> **Arithmetic operations**: pure `uint64` prefix for leading bits (`k <= 92/93`), then Takahashi's 2-squaring recurrence per interior bit (2 squarings + parallel 2-pass `takahashiCombine`, `ADR-0017`) and **1 multiplication** on the final bit (`i == 0`) for both even and odd `n` (`PERF-08`, `PERF-09`)
> **Bit complexity**: Θ(M(n)), M(n) the cost of one n-bit multiplication — the operands double at every step, so the steps sum to a geometric series; with `internal/bigfft`'s hybrid engine (recursive negacyclic Fermat FFT above **`1,152` words** up to **`192M` words**, `ADR-0016 D3`, plus **3-prime 64-bit 5-smooth 4-step NTT** above **`192M` words**, `ADR-0017`), M(n) = O(n log n log log n) asymptotically and scales cleanly to `F(100B)`. See [Complexity Analysis](#complexity-analysis). Numbers in brackets refer to [`docs/REFERENCES.md`](../REFERENCES.md).

## Introduction

The **Fast Doubling** algorithm computes F(n) in O(log n) arithmetic operations by doubling the index along the bits of n [[8]](../REFERENCES.md#ref-8), [[14]](../REFERENCES.md#ref-14). Since `v5.1.0` (`PERF-09`, [ADR-0015](../adr/0015-perf-audit-2026-12-decisions.md) D2 verdict `(a)`), `DoublingFramework` executes **Takahashi's two-squaring formulation** [[7]](../REFERENCES.md#ref-7) [[11]](../REFERENCES.md#ref-11) on both `AdaptiveStrategy` (`FastDoubling`) and `FFTOnlyStrategy` (`FFTBased`): 2 squarings per interior bit and 1 multiplication on the final bit, matching GMP's asymptotic operation count while retaining the classical 3-product `(F(k), F(k+1))` loop as a fallback for custom `DoublingStepExecutor` implementations — see [Against the two-squaring formulations](#against-the-two-squaring-formulations).

## Mathematical Foundation

### Matrix Form of Fibonacci

The Fibonacci sequence can be expressed in matrix form:

```
[ F(n+1)  F(n)   ]   [ 1  1 ]^n
[                ] = [      ]
[ F(n)    F(n-1) ]   [ 1  0 ]
```

This relation is known as the **Fibonacci Q matrix** [[8]](../REFERENCES.md#ref-8) (§1.2.8).

### Derivation of Doubling Formulae

By squaring the matrix for F(k), we obtain the matrix for F(2k):

```
[ F(k+1)  F(k)  ]^2   [ F(k+1)^2 + F(k)^2        F(k+1)F(k) + F(k)F(k-1) ]
[               ]    = [                                                     ]
[ F(k)    F(k-1)]     [ F(k)F(k+1) + F(k-1)F(k)   F(k)^2 + F(k-1)^2       ]
```

Which corresponds to:

```
[ F(2k+1)  F(2k)   ]
[                  ]
[ F(2k)    F(2k-1) ]
```

From this equality, we extract the **Fast Doubling identities**:

```
F(2k)   = F(k) * [2*F(k+1) - F(k)]
F(2k+1) = F(k+1)^2 + F(k)^2
```

> **Implementation note**: The codebase uses the equivalent reformulation `F(2k) = 2·F(k)·F(k+1) - F(k)²` which eliminates a temporary variable. Both are algebraically identical (expand `F(k)·(2F(k+1) - F(k))` to verify).

### Formal Proof by Induction

We prove the Fast Doubling identities using mathematical induction on the matrix power Q^n.

**Definitions**:
$$Q = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix}, \quad Q^n = \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix}$$

**Goal**: Derive F(2n) and F(2n+1) in terms of F(n) and F(n+1).

**Step 1: Matrix Squaring**
From the property Q^(2n) = (Q^n)^2:
$$ \begin{pmatrix} F_{2n+1} & F_{2n} \\ F_{2n} & F_{2n-1} \end{pmatrix} = \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix}^2 $$

**Step 2: Expansion**
Performing the matrix multiplication on the RHS:
$$ \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix} \times \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix} = \begin{pmatrix} F_{n+1}^2 + F_n^2 & F_{n+1}F_n + F_nF_{n-1} \\ F_nF_{n+1} + F_{n-1}F_n & F_n^2 + F_{n-1}^2 \end{pmatrix} $$

**Step 3: Equating Terms**
By comparing the elements of the matrices:

1.  **Top-left element (F(2n+1))**:
    $$ F_{2n+1} = F_{n+1}^2 + F_n^2 $$
    *(This is the second Fast Doubling identity)*

2.  **Top-right element (F(2n))**:
    $$ F_{2n} = F_n(F_{n+1} + F_{n-1}) $$
    Substituting F(n-1) = F(n+1) - F(n):
    $$ F_{2n} = F_n(F_{n+1} + F_{n+1} - F_n) $$
    $$ F_{2n} = F_n(2F_{n+1} - F_n) $$
    *(This is the first Fast Doubling identity)*

**Conclusion**:
The identities hold for all n >= 1 by the properties of matrix exponentiation.

## Visualization

The algorithm iterates through the bits of N from MSB to LSB. Since `v5.1.0`
(`PERF-08`, `PERF-09`), `DoublingFramework.ExecuteDoublingLoop`
(`internal/fibonacci/doubling_framework.go`) consumes the leading bits in pure
`uint64` registers (`advanceUint64Prefix`, up to `k <= 92` / final `n <= 93`),
converts `(F(k), F(k+1))` to Takahashi's `(a, c) = (F(k), F(k-1))` pair, and
runs `executeDoublingLoopTakahashi` (2 squarings per interior bit, 1 product on
the final bit `i == 0` for both parities):

```mermaid
graph TD
    Start([Start]) --> Prefix["advanceUint64Prefix (pure uint64)<br/>leading bits while index <= 92/93"]
    Prefix --> DoneEarly{Done in uint64?}
    DoneEarly -- Yes --> RetEarly([Return F(n)])
    DoneEarly -- No --> Init["Init a = F(k), c = F(k+1)-F(k), sign = (-1)^k"]
    Init --> CheckLast{"i == 0 (final bit)?"}
    CheckLast -- Yes --> Final["executeTakahashiFinalStep (1 multiply)<br/>Fermat <= 192M words or NTT 3x64b Direct/Compact > 192M<br/>even: a*(a+2c) | odd: (2a-c)*(2a+c) + 2*(-1)^k<br/>→ detachedResult (zero-copy handoff)"]
    Final --> Done([Return F(n)])
    CheckLast -- No --> Sqr["executeTakahashiStep (2 squarings)<br/>math/big <= 220k bits | Fermat <= 192M words | NTT SqrNTTTo > 192M<br/>sa = a², sc = c²"]
    Sqr --> Combine["takahashiCombine (parallel 2-pass >= 65,536 words)<br/>F(2k-1) = sa + sc, F(2k+1) = 4*sa - sc + 2*(-1)^k<br/>F(2k) = F(2k+1) - F(2k-1)"]
    Combine --> IsBitSet{Current Bit == 1?}
    IsBitSet -- No --> Even["(a, c) = (F(2k), F(2k-1)), sign = +1"]
    IsBitSet -- Yes --> Odd["(a, c) = (F(2k+1), F(2k)), sign = -1"]
    Even --> NextBit[Next Bit]
    Odd --> NextBit
    NextBit --> CheckLast
```

## Algorithm

### Pseudocode

```
FastDoubling(n):
    if n == 0:
        return (0, 1)  // (F(0), F(1))

    (a, b) = FastDoubling(n // 2)  // (F(k), F(k+1)) where k = n/2

    c = a * (2*b - a)      // F(2k)
    d = a^2 + b^2          // F(2k+1)

    if n is even:
        return (c, d)   // (F(n), F(n+1))
    else:
        return (d, c+d) // (F(n), F(n+1))
```

### Go Implementation (Simplified)

```go
func FastDoublingSimple(n uint64) (*big.Int, *big.Int) {
    if n == 0 {
        return big.NewInt(0), big.NewInt(1)
    }

    a, b := FastDoublingSimple(n / 2)

    // c = a * (2b - a) = F(2k)
    c := new(big.Int).Lsh(b, 1)     // 2b
    c.Sub(c, a)                      // 2b - a
    c.Mul(c, a)                      // a * (2b - a)

    // d = a^2 + b^2 = F(2k+1)
    a2 := new(big.Int).Mul(a, a)
    b2 := new(big.Int).Mul(b, b)
    d := new(big.Int).Add(a2, b2)

    if n%2 == 0 {
        return c, d
    }
    return d, new(big.Int).Add(c, d)
}
```

## Implemented Optimizations

### 1. DoublingFramework with Strategy Pattern & Takahashi 2-Squaring

The recursive version is converted to an iterative `DoublingFramework` that accepts a pluggable `DoublingStepExecutor`:

```go
type DoublingFramework struct {
    strategy DoublingStepExecutor
}

// Create framework with a strategy
framework := NewDoublingFramework(strategy)

// Execute the main loop
result, err := framework.ExecuteDoublingLoop(ctx, reporter, n, opts, state, inParallel)
```

Both `AdaptiveStrategy` (`FastDoublingCalculator`) and `FFTOnlyStrategy` (`FFTBasedCalculator`) implement the internal `takahashiStepExecutor` extension (`executeTakahashiStep` / `executeTakahashiFinalStep`), so `ExecuteDoublingLoop` runs Takahashi's 2-squaring recurrence unconditionally on both production calculators (`PERF-09`, `ADR-0015 D2 (a)`). Custom external strategies that only implement the exported `DoublingStepExecutor` (`ExecuteStep` + `ExecuteFinalStep`, `PERF-08`) seamlessly run the 3-product fallback loop with 1-multiply/2-squaring final-bit specialization.

Before allocating or mutating any `big.Int` buffers inside the loop, `advanceUint64Prefix` (`PERF-08`) processes the leading MSB bits of `n` in pure `uint64` registers while the resulting index stays `<= 92` (or `<= 93` on `i == 0`), skipping the first 6–7 `big.Int` iterations with zero allocations.

After the two interior squarings ($T_1 = a^2, T_2 = c^2$), **`takahashiCombine`** (`internal/fibonacci/doubling_framework.go`, `takahashiCombineEven` / `takahashiCombineOdd`) computes the next `(s.FK, s.FK1)` pair directly in one word-level fused pass (replacing 5 full-slice `math/big` passes). Since [ADR-0017](../adr/0017-hybrid-fermat-ntt-scale-100b.md), once operand length reaches `parallelCombineThresholdWords = 65,536` words, `takahashiCombine` and the final-operand builders (`buildFinalEvenOperand`, `buildFinalOddOperands`, `cloneWordsParallel`) execute in **2 parallel passes**: pass 1 combines independent `65,536`-word chunks across `GOMAXPROCS` workers while recording per-chunk signed carries, and pass 2 propagates carries across chunk boundaries — cutting `F(10B)` wall time from `10.66 s` to `8.78 s` (WSL2) / `8.80 s` to `8.13 s` (Windows).

### 2. State Pooling with sync.Pool, Shared `stateCache` & Zero-Copy `detachedResult`

Calculation states are recycled via a `sync.Pool`. The `CalculationState` type owns five `*big.Int` temporaries, its interior `CalculationArena`, its FFT bump scratch, a heap-allocated `detachedResult` pointer, and lazy Fermat/NTT lifecycle flags:

```go
type CalculationState struct {
    FK, FK1, T1, T2, T3 *big.Int

    arena           *memory.CalculationArena // interior arena (~2.66x wordsNeeded, ADR-0016 D2)
    arenaCapWords   int                      // cached arena capacity in words

    bump            *bigfft.BumpAllocator // FFT forward-transform scratch, acquired once per calculation (F-012)
    fftBumpCapWords int                   // bump capacity capped at NTTThresholdWords (ADR-0017)
    targetN         uint64                // target Fibonacci index for lazy FFT pool warming (PERF-07)
    detachedResult  *big.Int              // heap-allocated final F(n) for zero-copy handoff (ADR-0016 D2)
    fftWarmed       bool                  // tracks lazy pool warming
    nttEntered      bool                  // tracks one-time Fermat -> NTT pool teardown (ADR-0017)
}
```

Both `FastDoublingCalculator` and `FFTBasedCalculator` embed the shared `stateCache` (`PERF-07`), acquiring via `c.acquireStateForN(n)` and releasing via `c.releaseState(s)` on error or `c.releaseStateWithResult(s, raw)` on success. When `raw == s.detachedResult` (the final `i == 0` step writes directly to a heap `*big.Int` outside `s.arena`), `extractDetachedOrCopy` hands it off **zero-copy** (`ADR-0016 D2`); any arena-aliased slot (such as the small-`n` `uint64` prefix or a custom strategy) is still deep-copied out before resetting the arena.

Objects exceeding `MaxPooledBitLen` (50M bits) are left for GC rather than returned to the pool (`overLimit` evaluated before `clearStateAliases`).

### 3. Calculation Arena (`~2.66×` Interior Slots, State-Bound) & Giant NTT Transition

For `N > 1,000`, `CalculationArena` pre-allocates a single contiguous block sized by `memory.ArenaSizingForN(n)` (`ADR-0016 D2`): each of the five interior slots (`FK`, `FK1`, `T1`, `T2`, `T3`) receives `wordsNeeded/2 + wordsNeeded/32 + 512` words — **`~2.66 * wordsNeeded` total** (down from `10 * wordsNeeded`), because interior Takahashi steps never exceed `~0.52 * wordsNeeded` while the full-size final step `i == 0` writes directly into the detached heap result `s.detachedResult`.

If the arena is exhausted, allocation falls back to the standard heap. Past `maxArenaPoolWords` (50M words / ~400 MB), the arena is dropped rather than pooled. Two refinements layered on top of the pool are shared by both `FastDoublingCalculator` and `FFTBasedCalculator` via `stateCache`:

- **GC-immune cache slot** (`cachedState`, `atomic.Pointer[CalculationState]`): bounded by `maxCachedArenaWords` (`4M` words ≈ `32 MiB`, checked on both `arenaCapWords` and `s.bump.Cap()`, covering `n` up to `~138M`), surviving GC cycles between calls.
- **Per-calculation FFT bump allocator & scoped `largeWordPools` hint** (`reserveLargeWordCapForN`): `fftBumpCapWords` is capped at `bigfft.NTTThresholdWords()` (`192M` words) so giant calculations (`50B`/`100B`) never pre-allocate multi-GiB Fermat scratch past the NTT crossover, while `1B..10B` reuse 3–4 demand-paged `largeWordPools` buffers with `gc = 0`.

**Transition to 3-prime 64-bit 5-smooth NTT (`> 192M` words, `ADR-0017`)**:
- **Interior giant steps** (`executeTakahashiStepFFT` → `executeTakahashiStepNTT` when `targetWords >= 192M` words, `~F(17.7B)`): on first entry (`!s.nttEntered`), drops Fermat scratch via `bigfft.DiscardBumpAllocator(s.bump)` + `bigfft.PurgeLargeWordPools()` + `runtime.GC(); debug.FreeOSMemory()`, then computes $T_1 = a^2$ and $T_2 = c^2$ via `bigfft.SqrNTTTo`.
- **Final giant step** (`executeTakahashiFinalStepFFT` → `executeTakahashiFinalStepNTT` when `targetWords >= 192M` words): extracts the standalone operands (`cloneWordsParallel` + `buildFinalEvenOperand`, or `buildFinalOddOperands`), calls `s.releaseArenaBeforeGiantFinal()` to drop `CalculationArena`, `s.bump`, and `largeWordPools` + reclaim OS pages, then invokes `bigfft.MulNTTFinalTo` with early operand release (`freeX`/`freeY` at Prime 3):
  - **Direct mode** (`--memory-limit` unset or `>= 48 GiB`): 3 transforms/prime (`40.39 GiB` WSL2 / `40.41 GiB` Win at `F(100B)`, `1m 59.78 s` wall WSL2 / `2m 13.40 s` calc Win).
  - **Compact mode** (`0 < --memory-limit < 48 GiB`, `compactNTTMemoryThreshold = 48 << 30`): 1-level Karatsuba at half-size `N/2` (`28.32 GiB <= 32 GiB` at `F(100B)` under `-memory-limit 44G`, `2m 35.72 s` wall WSL2).

### 4. Parallel Multiplication via Strategy

Under Takahashi's 2-squaring recurrence (`PERF-09`), `executeTakahashiStepMultiplications` runs the two independent squarings (`a^2` and `c^2`) concurrently via `executeParallel2` (1-alloc `parallel2Result` bounded by `getTaskSemaphore()`), and `executeTakahashiStepFFT` parallelizes the two FFT squarings/inverse transforms when `inParallel` is true (`PERF-08`, `PERF-09`). `DoublingFramework.ExecuteDoublingLoop` computes `shouldParallelizeMultiplicationCached(opts, fkBitLen, fk1BitLen)` and passes the verdict as `inParallel`:

```go
// Narrow interface for basic operations
type Multiplier interface {
    Multiply(z, x, y *big.Int, opts Options) (*big.Int, error)
    Square(z, x *big.Int, opts Options) (*big.Int, error)
    Name() string
}

// Wide interface with doubling-step and final-step awareness
type DoublingStepExecutor interface {
    Multiplier
    ExecuteStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error
    ExecuteFinalStep(ctx context.Context, s *CalculationState, nOdd bool, opts Options, inParallel bool) error
}
```

Parallelism considerations (`ADR-0016 D3`):
- **Activation threshold**: `DefaultParallelThreshold = 16,384` bits (`internal/fibonacci/constants.go`); CLI heuristic `16,384` bits (`<= 16` CPUs) / `32,768` bits (`> 16` CPUs).
- **Disabled with FFT outside the L3 window**: FFT saturates all cores internally via dynamic depth `max(3, ceil(log2(GOMAXPROCS)))` + `parallelSteal`.
- **Re-enabled only in `(ParallelFFTThreshold, ParallelFFTMaxBits]` = `(1,000,000, 4,000,000]` bits**: L3-fit operands (`F(10M)`) gain 5–14% by overlapping two transforms, while above `4M` bits (`F(100M)..F(10B)`) sequential outer transforms avoid duplicating multi-GiB buffers.

### 5. 2-Tier Adaptive Multiplication

The `smartMultiply` function (`internal/fibonacci/fft.go`) selects the
multiplication algorithm from the operand sizes (with lazy FFT pool warming via
`warmFFTPoolsForOperandBits` whenever crossing into `bigfft`, `PERF-07`):

```go
func smartMultiply(z, x, y *big.Int, fftThreshold int) (*big.Int, error) {
    if z == nil {
        z = new(big.Int)
    }

    bx := x.BitLen()
    by := y.BitLen()

    // Tier 1: FFT Multiplication for very large operands.
    if fftThreshold > 0 && bx > fftThreshold && by > fftThreshold {
        warmFFTPoolsForOperandBits(avgOperandBits(bx, by))
        return bigfft.MulTo(z, x, y)
    }

    // Tier 2: math/big Multiplication (uses optimized algorithms internally)
    return z.Mul(x, y), nil
}
```

The `&&` (BOTH operands above the threshold) is deliberate (`A1-07`). `smartSquare` is the one-operand twin and gates on `bx > fftThreshold` alone.

#### Where this actually fires — and where it cannot

> The canonical routing description — every entry point, the threshold's origin,
> and the `n` from which the FFT actually runs — lives in
> [FFT.md § FFT Routing](FFT.md#fft-routing).

On `"fast"`, the routing decision is taken one level up in `AdaptiveStrategy.executeTakahashiStep` / `executeTakahashiFinalStep` (`internal/fibonacci/strategy.go`), testing `state.FK.BitLen() > opts.FFTThreshold` (where `state.FK = a = F(k)`):

```go
if opts.FFTThreshold > 0 && state.FK.BitLen() > opts.FFTThreshold {
    return executeTakahashiStepFFT(ctx, state, inParallel)
}
return executeTakahashiStepMultiplications(ctx, s, state, opts, inParallel)
```

Because `c = F(k-1) <= F(k) = a`, reaching `executeTakahashiStepMultiplications` guarantees `c.BitLen() <= a.BitLen() <= FFTThreshold`, so Tier 1 of `smartSquare` is unreachable on interior `"fast"` steps (only the matrix path genuinely uses both tiers of `smartMultiply`/`smartSquare` and consults the global FFT transform cache).

With the calibrated `DefaultFFTThreshold = 220_000` bits (`PERF-14`, `docs/audits/bench-fft-threshold-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md)), the FFT branch activates on `"fast"` starting at **`n = 633,790`** (`F(1,000,000)` now takes 1 FFT step on its final bit at `347,121` bits). See [FFT.md § Which values of n reach the FFT](FFT.md#which-values-of-n-reach-the-fft).

## Complexity Analysis

### Number of Operations

- Leading MSB bits (`k <= 92` / final `n <= 93`): pure `uint64` registers (`advanceUint64Prefix`), 0 `big.Int` operations.
- Each interior bit (`i > 0`): **2 squarings** (`sa = a^2`, `sc = c^2`), 1 left shift (`4*sa`), 3 additions/subtractions, and a ±2 Cassini parity adjustment (`2*(-1)^k`).
- Final bit (`i == 0`): **1 multiplication** (`a*(a+2*c)` if `n` is even; `(2*a-c)*(2*a+c) + 2*(-1)^k` if `n` is odd).

Total iterations: `bits.Len64(n)` = `⌊log2 n⌋ + 1`.

### Multiplication Cost

F(n) has `γn − log2 √5 + O(1) ≈ 0.69424·n` bits, with `γ = log2 φ`.
The routines behind `M`:

- `math/big`: schoolbook under 40 words, Karatsuba above — `Θ(n^log2 3) ≈ n^1.585`
  [[3]](../REFERENCES.md#ref-3), [[13]](../REFERENCES.md#ref-13).
- `internal/bigfft`: hybrid multiplication engine — **recursive** Schönhage–Strassen
  Fermat-ring FFT (`<= 192M` words; `fermat.Mul`/`Sqr` recurse via bump-hosted negacyclic FFT above **`1,152` words**, `ADR-0016 D3`, with `k'` growing past 16 — true **$O(n \log n \log \log n)$** [[1]](../REFERENCES.md#ref-1)) paired with the **3-prime 64-bit 5-smooth 4-step NTT** above **`192M` words** (`~F(17.7B)` through `F(100B)`, `ADR-0017`).
  Harvey–van der Hoeven $O(n \log n)$ [[2]](../REFERENCES.md#ref-2) is not implemented.
  Derivation in [FFT.md § Complexity Analysis](FFT.md#complexity-analysis).
- `-tags gmp`: GMP's own multiplication [[11]](../REFERENCES.md#ref-11); the `Options`
  thresholds are not read ([GMP.md](GMP.md)).

### Total Complexity

At step `i` (counting down from the top), the loop holds `(F(k), F(k-1))` with `k = ⌊n / 2^(i+1)⌋` (~`γn / 2^(i+1)` bits). Because operand bit-lengths halve going backwards and `M(x)/x` is non-decreasing, the work forms a geometric series dominated by the final two steps:

```
T(n) = M(γn/2) + Σ_{j >= 2} 2·S(γn / 2^j)  =  Θ(M(n))
```

So **T(n) = Θ(M(n))** — asymptotically **$O(n \log n \log \log n)$** with `internal/bigfft` (`PERF-13`).

### Against the two-squaring formulations

Prior to `v5.1.0`, `DoublingFramework` evaluated the classical 3-product `(F(k), F(k+1))` pair [[14]](../REFERENCES.md#ref-14) on every bit including the last. During `PERF-09` (`ADR-0015 D2`), an idle ABBA `benchstat` duel (`docs/audits/bench-takahashi-2026-12.txt` in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md), `n=10+10` across `100K/1M/10M/100M` on both `GOMAXPROCS=2` and `GOMAXPROCS=1`) compared Takahashi's 2-squaring recurrence against `PERF-08` (3-product + specialized final bit):

| Loop | Per interior bit | Last step (`i == 0`) | FFT-model total | Measured ABBA delta vs `PERF-08` (`bench-takahashi-2026-12.txt`) |
|---|---|---|---|---|
| Legacy 3-product (pre-`PERF-08`) | 1 M + 2 S (5 FFT transforms) | same | ≈ (5/3) · M(γn) | baseline prior to `PERF-08` |
| `PERF-08` (3-product + specialized final) | 1 M + 2 S (5 FFT transforms) | 1 M (even) / 2 S (odd) | ≈ (4/3) · M(γn) | duel arm A |
| **Takahashi 2-squaring (`v5.1.0`, `PERF-09`)** | **2 S (4 FFT transforms)** | **1 M (3 FFT transforms)** | **≤ (7/6) · M(γn)** [[7]](../REFERENCES.md#ref-7) | **Verdict `D2 = (a)` — adopted everywhere**: `FFTBased/10M-2` **−24.03 %** (p=0.000), `FastDoubling/10M-2` **−15.93 %** (p=0.002), `FastDoubling/100M-2` **−23.76 %** (p=0.000), `FFTBased/100M-2` **−21.06 %** (p=0.000), `FastDoubling/1M-2` **−7.61 %** (p=0.001), 1-core geomean **−21.23 %**, 0 sub-FFT regressions |

## Comparison with Other Methods

| Method | Bit complexity | Multiplications per interior bit | Final bit | Note |
|--------|----------------|----------------------------------|-----------|------|
| **Fast Doubling (Takahashi, `ADR-0017`)** | Θ(M(n)) = O(n log n log log n) | **2 squarings** (4 FFT transforms + parallel `takahashiCombine`) | **1 multiply** (Fermat or NTT 3×64b Direct/Compact) | Implemented in `fast`, `fft`, and `gmp` (`PERF-09`, `PERF-11`, `ADR-0017`) |
| Legacy 3-product Fast Doubling | Θ(M(n)) | 3 (1 product, 2 squares) | 1 M / 2 S | Retained as fallback for custom `DoublingStepExecutor` |
| Matrix Exp. (`ADR-0016`) | Θ(M(n)) = O(n log n log log n) | **2 squarings** (`knownFibDet`, bit clear) or **2 sqrs + 3 prods** (`isFibSymMatrix`, bit set) | 2 multiplies | See [MATRIX.md](MATRIX.md) |
| Naive recursion | Θ(φ^n) additions | 0 | — | Impractical |
| Iteration | Θ(n²) bit operations | 0 | — | Simple, slow for large n |

## Usage

### Go API

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("fast")
result, _ := calc.Calculate(ctx, progressChan, 0, n, fibonacci.Options{
    ParallelThreshold: 16_384,
    FFTThreshold:      220_000,
})
```

### Benchmarks

```bash
# Run Fast Doubling benchmarks (sub-benchmarks of BenchmarkFibonacci)
go test -bench='BenchmarkFibonacci/FastDoubling' -benchmem -run='^$' ./internal/fibonacci/

# Compare with other algorithms
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)' -benchmem -run='^$' ./internal/fibonacci/

# benchstat-comparable run against docs/audits/bench-baseline.txt (ADR-0015 D7):
# discard 1x warm-up, then record -count=8 -benchtime=3x across 100K/1M/10M
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=1 -benchtime=1x ./internal/fibonacci/ > /dev/null
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp|FFTBased)/(100K|1M|10M)$' \
    -benchmem -run='^$' -count=8 -benchtime=3x ./internal/fibonacci/ > /tmp/new.txt
benchstat docs/audits/bench-baseline.txt /tmp/new.txt
```

`make bench-baseline` is **not** the comparison command: it *overwrites*
`docs/audits/bench-baseline.txt` with a fresh run, destroying the reference. Run
it only when deliberately refreshing the baseline — see
[`../TESTING.md`](../TESTING.md#benchmark-testing).

## References

Full entries in [`docs/REFERENCES.md`](../REFERENCES.md):
[[7]](../REFERENCES.md#ref-7) Takahashi 2000 — two squarings per bit (implemented in `v5.1.0`);
[[8]](../REFERENCES.md#ref-8) Knuth, TAOCP vol. 1, §1.2.8 — Q matrix, Cassini;
[[9]](../REFERENCES.md#ref-9) Knuth, TAOCP vol. 2, §4.6.3 — binary exponentiation;
[[11]](../REFERENCES.md#ref-11) GMP 6.3.0 manual, § Fibonacci Numbers;
[[14]](../REFERENCES.md#ref-14) Project Nayuki — the (F(k), F(k+1)) fallback pair;
[[1]](../REFERENCES.md#ref-1), [[2]](../REFERENCES.md#ref-2), [[3]](../REFERENCES.md#ref-3),
[[13]](../REFERENCES.md#ref-13) for the multiplication bounds.
