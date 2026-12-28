# Matrix Exponentiation

> **Arithmetic operations**: O(log n) matrix operations — `bits.Len64(n-1)` iterations
> **Bit complexity**: Θ(M(n)), M(n) the cost of one n-bit multiplication — as for Fast Doubling, the entry sizes double at every iteration and the costs sum to a geometric series; see [Total Complexity](#total-complexity). Numbers in brackets refer to [`docs/REFERENCES.md`](../REFERENCES.md).

## Introduction

**Matrix exponentiation** computes F(n) as an entry of Q^(n−1) by binary exponentiation
[[9]](../REFERENCES.md#ref-9) (§4.6.3), which takes O(log n) matrix operations
[[8]](../REFERENCES.md#ref-8). Its 2×2 products can use Strassen's seven-multiplication scheme
[[5]](../REFERENCES.md#ref-5) in Winograd's 15-addition form [[6]](../REFERENCES.md#ref-6).

## Mathematical Foundation

### Fibonacci Q Matrix

The Fibonacci sequence satisfies the matrix relation:

```
[ F(n+1) ]   [ 1  1 ]   [ F(n)   ]
[        ] = [      ] * [        ]
[ F(n)   ]   [ 1  0 ]   [ F(n-1) ]
```

Applying this relation n times from initial conditions F(1) = 1, F(0) = 0:

```
[ F(n+1)  F(n)   ]   [ 1  1 ]^n
[                ] = [      ]
[ F(n)    F(n-1) ]   [ 1  0 ]
```

The matrix `Q = [[1,1], [1,0]]` is called the **Fibonacci Q matrix** [[8]](../REFERENCES.md#ref-8) (§1.2.8).

### Formal Proof of Q-matrix Power Property

We prove by induction that Q^n has F(n+1), F(n), F(n), F(n-1) as its elements.

**Base Case (n=1)**:
$$ Q^1 = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix} = \begin{pmatrix} F_2 & F_1 \\ F_1 & F_0 \end{pmatrix} $$
Since F(2)=1, F(1)=1, F(0)=0, the base case holds.

**Inductive Step**:
Assume the property holds for k: Q^k has elements F(k+1), F(k), F(k), F(k-1).
We want to show it holds for k+1.

$$ Q^{k+1} = Q^k \times Q = \begin{pmatrix} F_{k+1} & F_k \\ F_k & F_{k-1} \end{pmatrix} \times \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix} $$

Performing the multiplication:
$$ Q^{k+1} = \begin{pmatrix} F_{k+1} + F_k & F_{k+1} \\ F_k + F_{k-1} & F_k \end{pmatrix} $$

Using the Fibonacci recurrence F(m) = F(m-1) + F(m-2):
- Top-left: F(k+1) + F(k) = F(k+2)
- Top-right: F(k+1)
- Bottom-left: F(k) + F(k-1) = F(k+1)
- Bottom-right: F(k)

This matches the formula for n=k+1. The property holds for all n >= 1.

### Properties of Q

1. **Determinant**: det(Q^n) = (-1)^n
2. **Symmetry**: Q^n is always a symmetric matrix (Q^n[0][1] = Q^n[1][0])
3. **Cassini's Identity**: F(n+1)*F(n-1) - F(n)^2 = (-1)^n — property 1 read through the
   Q^n form [[8]](../REFERENCES.md#ref-8); `TestCassinisIdentity_PropertyBased`
   (`internal/fibonacci/fibonacci_property_test.go`) checks it against every calculator

## Algorithm

### Fast Exponentiation (Binary Exponentiation)

The key idea is to use binary decomposition of the exponent:

```
n = Sum b_i * 2^i  (where b_i in {0, 1})
```

Then:
```
Q^n = Q^(Sum b_i * 2^i) = Product Q^(b_i * 2^i)
```

### Visualization

```mermaid
graph TD
    Start([Start]) --> Init[Res = Identity, Base = Q]
    Init --> CheckExp{Exponent > 0?}
    CheckExp -- No --> Done([Return Res])
    CheckExp -- Yes --> IsOdd{Is Odd?}
    IsOdd -- Yes --> Mult[Res = Res * Base]
    IsOdd -- No --> Square[Base = Base * Base]
    Mult --> Square
    Square --> Shift[Exponent >>= 1]
    Shift --> CheckExp
```

### Pseudocode

```
MatrixFibonacci(n):
    if n == 0:
        return 0

    result = identity matrix I
    base = Q = [[1,1], [1,0]]

    exponent = n - 1

    while exponent > 0:
        if exponent is odd:
            result = result * base
        base = base * base  // Squaring
        exponent = exponent / 2

    return result[0][0]  // This is F(n)
```

> **How the implementation differs from this pseudocode** (`MatrixFramework.ExecuteMatrixLoop`,
> `internal/fibonacci/matrix_framework.go`): it does not shift a running
> `exponent` down to 0. It computes `exponent := n - 1` and
> `numBits := bits.Len64(exponent)` once, then walks
> `i` from `0` to `numBits-1`, testing `(exponent>>i)&1`. Three endpoint
> optimizations avoid wasted work (`PERF-08`):
> 1. **First set bit**: swaps `res, p = p, res` in $O(1)$ instead of multiplying by the identity matrix (saving 6–8 products and any 4-element copy), then squares `res → p` if more bits follow.
> 2. **Final bit (`i == numBits-1`)**: skips squaring `p`, and when `res` is already initialized computes only the returned entry `res.a = res.a*p.a + res.b*p.c` via `multiplyFinalMatrixEntry` (2 multiplications instead of a full 2×2 matrix multiply).
> 3. **Small/edge cases**: `n == 0` returns 0, `n == 1` (`exponent == 0`) returns 1, and power-of-two exponents (`n = 2^k + 1`) avoid any full matrix multiplication altogether.

### Go Implementation

The implementation uses the `MatrixFramework` to encapsulate the exponentiation loop:

```go
type MatrixExponentiationCalculator struct{}

func (c *MatrixExponentiationCalculator) Name() string {
    return "Matrix Exponentiation"
}

func (c *MatrixExponentiationCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback,
    n uint64, opts Options) (*big.Int, error) {
    state := acquireMatrixState()
    defer releaseMatrixState(state)

    framework := NewMatrixFramework()
    return framework.ExecuteMatrixLoop(ctx, reporter, n, opts, state)
}
```

The `matrix` type (defined in `matrix_types.go`) represents a 2x2 matrix:

```go
type matrix struct{ a, b, c, d *big.Int }
// Layout: [ a b ]
//         [ c d ]
```

## Implemented Optimizations

### 1. Fibonacci Symmetric Multiply (`isFibSymMatrix`, 3 Products) & Strassen-Winograd Fallback

Every matrix produced during Fibonacci exponentiation satisfies the symmetric Fibonacci invariant `b == c` and `a - d == b` (`F(k+1) - F(k-1) = F(k)`). Before falling back to classic 2×2 or Strassen-Winograd multiplication, `multiplyMatrices` (`internal/fibonacci/matrix_ops.go`, `ADR-0016`) checks `isFibSymMatrix(m1, state.s1) && isFibSymMatrix(m2, state.s2)` in $O(\text{words})$ and dispatches to **`multiplyMatrixFibSymmetric`**, which collapses the 2×2 matrix product from 6–8 multiplications down to **3 multiplications** (`a1*a2`, `b1*b2`, `d1*d2`):

```
C11 = a1*a2 + b1*b2
C22 = b1*b2 + d1*d2
C12 = C21 = C11 - C22 = a1*a2 - d1*d2
```

Proof: `a1*b2 + b1*d2 = (b1+d1)*b2 + b1*d2 = (b1+d1)*(b2+d2) - d1*d2 = a1*a2 - d1*d2`. Above `FFTThreshold`, those 3 products route through `executeMatrixFFTProducts` with `localFFTCache` + `state.fftBump`.

For arbitrary (non-Fibonacci) 2×2 matrices with large elements, `multiplyMatrices` falls back to **Strassen-Winograd** (`multiplyMatrixStrassen`), reducing 8 multiplications to 7 [[5]](../REFERENCES.md#ref-5) with 15 additions/subtractions [[6]](../REFERENCES.md#ref-6) (and still skipping `P1 = S2 * S6` whenever `S2 == 0 || S6 == 0`):

```
Classic 2x2 multiplication:
  C[0][0] = A[0][0]*B[0][0] + A[0][1]*B[1][0]  (2 mult)
  C[0][1] = A[0][0]*B[0][1] + A[0][1]*B[1][1]  (2 mult)
  C[1][0] = A[1][0]*B[0][0] + A[1][1]*B[1][0]  (2 mult)
  C[1][1] = A[1][0]*B[0][1] + A[1][1]*B[1][1]  (2 mult)
  Total: 8 multiplications

Strassen-Winograd 2x2 (1-based indices: A11 = A[0][0], ..., B22 = B[1][1]):

  Pre-computations (8 additions/subtractions, computeStrassenIntermediates):
    S1 = A21 + A22
    S2 = S1 - A11       // identically 0 on all Fibonacci Q^r (F(r)+F(r-1)-F(r+1) = 0)
    S3 = A11 - A21
    S4 = A12 - S2
    S5 = B12 - B11
    S6 = B22 - S5
    S7 = B22 - B12
    S8 = S6 - B21

  Products (7 in general; 6 on Fibonacci Q^r because P1 = 0):
    P1 = S2 * S6        // skipped (p1 = 0) whenever S2 == 0 || S6 == 0 (PERF-10)
    P2 = A11 * B11
    P3 = A12 * B21
    P4 = S3 * S7
    P5 = S1 * S5
    P6 = S4 * B22
    P7 = A22 * S8

  Post-computations and assembly (7 additions/subtractions, assembleStrassenResult):
    T1 = P1 + P2
    T2 = T1 + P4

    C11 = P2 + P3
    C12 = T1 + P5 + P6
    C21 = T2 - P7
    C22 = T2 + P5

  Total: 6 multiplications on Fibonacci Q^r (7 for arbitrary matrices) + 15 additions/subtractions
```

**Strassen-Winograd Decomposition Diagram** (dataflow as implemented in `matrix_ops.go`):

```mermaid
graph TD
    subgraph Input
        A[Matrix A]
        B[Matrix B]
    end

    subgraph Pre_Computations
        S1["S1 = A21 + A22"]
        S2["S2 = S1 - A11"]
        S3["S3 = A11 - A21"]
        S4["S4 = A12 - S2"]
        S5["S5 = B12 - B11"]
        S6["S6 = B22 - S5"]
        S7["S7 = B22 - B12"]
        S8["S8 = S6 - B21"]
    end

    subgraph Products
        P1["P1 = S2 * S6 (0 on Q^r)"]
        P2["P2 = A11 * B11"]
        P3["P3 = A12 * B21"]
        P4["P4 = S3 * S7"]
        P5["P5 = S1 * S5"]
        P6["P6 = S4 * B22"]
        P7["P7 = A22 * S8"]
    end

    subgraph Post_Computations
        T1["T1 = P1 + P2"]
        T2["T2 = T1 + P4"]
    end

    subgraph Output
        C11["C11 = P2 + P3"]
        C12["C12 = T1 + P5 + P6"]
        C21["C21 = T2 - P7"]
        C22["C22 = T2 + P5"]
    end

    A --> S1
    A --> S2
    A --> S3
    A --> S4
    B --> S5
    B --> S6
    B --> S7
    B --> S8
    S1 --> S2
    S2 --> S4
    S5 --> S6
    S6 --> S8
    S2 --> P1
    S6 --> P1
    A --> P2
    B --> P2
    A --> P3
    B --> P3
    S3 --> P4
    S7 --> P4
    S1 --> P5
    S5 --> P5
    S4 --> P6
    B --> P6
    A --> P7
    S8 --> P7
    P1 --> T1
    P2 --> T1
    T1 --> T2
    P4 --> T2
    P2 --> C11
    P3 --> C11
    T1 --> C12
    P5 --> C12
    P6 --> C12
    T2 --> C21
    P7 --> C21
    T2 --> C22
    P5 --> C22
```

#### Threshold Mechanism

For non-Fibonacci matrices (where `isFibSymMatrix` does not hold), `multiplyMatrices()` dynamically dispatches between classic 2×2 (8 products) and Strassen-Winograd (7 products) based on operand bit size. Three threshold levels exist:

| Threshold | Value | Scope |
|-----------|-------|-------|
| Internal default (`defaultStrassenThresholdBits`) | 256 bits | Test-only package fallback (`SetDefaultStrassenThreshold`) |
| Config heuristic (`estimateStrassenThresholdForHeuristic`) | 1,024 bits ($\ge 4$ CPUs) / 2,048 bits (< 4 CPUs) | Applied by `ApplyAdaptiveThresholds` on CLI runs without a cached profile (`PERF-05`) |
| Library static default (`DefaultStrassenThreshold`) | **1,024 bits** (`ADR-0016 D3`) | Used by `normalizeOptions()` when `Options.StrassenThreshold == 0` |

When `Options.StrassenThreshold` is set explicitly, it takes precedence over both defaults. When `Options.StrassenThreshold == 0`, `normalizeOptions()` fills it with `DefaultStrassenThreshold` (`1,024`).

#### Runtime Configuration

The internal default can be adjusted at runtime via atomic operations:

```go
// Set custom internal default
fibonacci.SetDefaultStrassenThreshold(512)

// Read current internal default
current := fibonacci.GetDefaultStrassenThreshold()
```

This is a **test-only safety net**, not a production tuning path: `normalizeOptions`
(`internal/fibonacci/options.go`) rewrites a zero `Options.StrassenThreshold` to
`DefaultStrassenThreshold` (`1,024`) before any matrix multiply, so `multiplyMatrices`
never falls back to this atomic in production. `internal/calibration` does not call
it; the only callers outside `matrix_ops.go` are in
`internal/fibonacci/fibonacci_strassen_test.go`.

#### Implementation Details

The `multiplyMatrixStrassen()` function uses a three-phase approach:

1. **`computeStrassenIntermediates()`** -- Pre-computes the eight sums/differences S1-S8 using temporary storage from the pooled `matrixState`.
2. **Product phase** -- Skips `P1` whenever `s2.Sign() == 0 || s6.Sign() == 0` (`p1.SetInt64(0)`, saving one full product on every Fibonacci `Q^r` while executing all 7 on arbitrary matrices, `PERF-10`), then dispatches the remaining products either through `executeMatrixFFTProducts` (with intra-op local FFT sharing above `FFTThreshold` and `bigfft.FFTThresholdWords()`) or through `executeTasks` using pre-allocated `state.mulTasks`.
3. **`assembleStrassenResult()`** -- Computes T1/T2 and combines the products into the four result matrix elements.

Independent Strassen products can be parallelized; see [Parallelism](#4-parallelism) for the exact gate.

### 2. Symmetric Matrix Squaring (2-Squaring `knownFibDet` & 3-Squaring Fallback)

`squareSymmetricMatrix` (`internal/fibonacci/matrix_ops.go`) checks the Fibonacci symmetric invariant `a - d == b` in $O(\text{words})$ without mutating the matrix and dispatches across three tiers:

1. **Fibonacci `Q^(2^i)` power with known determinant (`isFibSym && state.knownFibDet != 0`, `ADR-0016`)**: `MatrixFramework.squareFibPower` sets `state.knownFibDet = -1` for `stepIdx == 0` (`Q^1`) and `+1` for `stepIdx >= 1` (`Q^(2^i)`, restored via `defer`), allowing **`squareFibPowerMatrix`** to square `Q^(2^i)` with only **2 squarings** (`b^2` and `d^2`, omitting the largest entry `a^2`):
   ```
   dest.a = 4*b^2 - d^2 + 2*s      (s = state.knownFibDet in {-1, +1})
   dest.d = b^2 + d^2
   dest.b = dest.c = dest.a - dest.d
   ```
   Above `FFTThreshold` and `bigfft.FFTThresholdWords()`, `squareFibPowerMatrix` calls **`squareTwoMatrixElementsFFT`** (using `state.fftBump` and `TransformCachedWithBump`).
2. **General Fibonacci symmetric matrix (`a - d == b`, `knownFibDet == 0`)**: exploits `b * (a + d) = (a - d)(a + d) = a^2 - d^2` to compute only **3 squarings** (`a^2`, `b^2`, `d^2`, via `squareThreeMatrixElementsFFT` above FFT threshold).
3. **Arbitrary symmetric matrix (`a - d != b`)**: falls back cleanly to the general 4-operation path (3 squarings + `b*(a+d)`) via `executeMixedTasks`.

### 3. State Pooling & Zero-Escape Task Arrays

Matrix states are recycled via a `sync.Pool` and carry pre-allocated fixed task arrays, `knownFibDet`, and a reusable FFT bump allocator (`internal/fibonacci/matrix_types.go`, `PERF-10`, `ADR-0016`):

```go
type matrixState struct {
    res, p, tempMatrix *matrix
    // Temporaries for Strassen (p1-p7, s1-s8) and symmetric square (t1-t5)
    mulTasks    [8]multiplicationTask
    sqrTasks    [3]squaringTask
    fftProds    [8]matrixFFTProduct
    fftBump     *bigfft.BumpAllocator
    knownFibDet int8 // -1 for Q^1, +1 for Q^(2^i) (i>=1), 0 unknown
}
```

Writing tasks directly into `state.mulTasks`, `state.sqrTasks`, and `state.fftProds` with `&state.*` field pointers eliminated all 23 historical heap task escapes in `matrix_ops.go` (verified via `go build -gcflags="-m"`). Task slices are cleared before pool return, and `fftBump` is released on oversized state drops.

### 4. Parallelism

The independent multiplications — the 3 Fibonacci symmetric products, the 6 (or 7) Strassen products, the 8 products of `multiplyMatrix2x2`, and the 2 or 3 squarings (or 3 squarings + 1 product) of `squareSymmetricMatrix` — are dispatched through the generic task executor (`executeTasks` / `executeMixedTasks`, `common.go`), which runs them on an `errgroup` bounded by a package-level semaphore of `runtime.GOMAXPROCS(0)` tokens.

`shouldParallelizeMatrix(opts, minOpBits, maxOpBits)` (`internal/fibonacci/matrix_framework.go`, `ADR-0016 D3`) applies the exact same `(ParallelFFTThreshold = 1,000,000, ParallelFFTMaxBits = 4,000,000]` bits outer-parallelism window as Fast Doubling whenever **both** operands exceed `opts.FFTThreshold` (avoiding contention and buffer duplication above `4M` bits), while keeping asymmetric `math/big` Karatsuba products parallel when only one operand exceeds `FFTThreshold`.

### 5. FFT Multiplication & Local Transform Sharing (`localFFTCache`)

Every `math/big`-fallback product and square of matrix entries goes through `multiplicationTask` / `squaringTask` (`internal/fibonacci/common.go`), calling `smartMultiply` / `smartSquare` (`internal/fibonacci/fft.go`). Above `opts.FFTThreshold` (`DefaultFFTThreshold = 220,000` bits since `PERF-14`) and `bigfft.FFTThresholdWords()` (`defaultFFTThresholdWords = 1800` words; inner Fermat negacyclic recursion activates at **`704` words**, `fermat.go`), `matrix_ops.go` routes bulk operations through **`executeMatrixFFTProducts`**, **`squareTwoMatrixElementsFFT`**, and **`squareThreeMatrixElementsFFT`** with a per-operation **`localFFTCache`** (`PERF-10`, `ADR-0016`):

- Lazily warms `bigfft` pools only when FFT is actually entered (`PERF-07`).
- Deduplicates repeated operands within a single matrix multiply (`multiplyMatrixFibSymmetric`, Strassen `S1 == m1.a`, `S3 == m1.d`, `S4 == m1.b`, `|S5| == |m2.d|`, or symmetric 2×2 `b == c`) using a small stack-local cache keyed by `(ptr, k, m, nWords)` before falling through to `TransformCachedWithBump`.
- On local cache misses, consults the global domain-separated `TransformCache` (`REV-14`, `512 MiB` cap) using `state.fftBump`.

This makes the matrix calculator the **only production path where the "2-tier adaptive multiplication" really has two live tiers** — on the `"fast"` path an upstream gate makes Tier 1 unreachable — and the only calculator that reads the global `bigfft` transform cache. The canonical routing rules and exact crossover sizes (`n >= 841,183` at `DefaultFFTThreshold = 220,000`) are in [FFT.md § FFT Routing](FFT.md#fft-routing) and [FFT.md § The `"matrix"` path](FFT.md#the-matrix-path).

## Complexity Analysis

### Operations per Matrix Operation

| Operation | Classic | Strassen* (Fibonacci `Q^r` / general) | Fib. Symmetric Multiply (`isFibSymMatrix`) | Symmetric Square (`knownFibDet` / `a-d=b` / general) |
|-----------|---------|---------------------------------------|--------------------------------------------|------------------------------------------------------|
| Multiplications / Squarings | 8 | 6 (`P1=0` skipped) / 7 | **3 products** | **2 squarings** (`Q^(2^i)`) / 3 squarings / 4 |
| Additions / Subtractions | 4 | 15 | 3 | 3 / 4 / 3 |

\* Strassen-Winograd variant as implemented in `matrix_ops.go` (15 additions/subtractions; the classical Strassen formulation requires 18).

### Number of Iterations

- `bits.Len64(n-1)` = ⌊log2(n−1)⌋ + 1 iterations (`ExecuteMatrixLoop`, `matrix_framework.go`)
- First set bit: $O(1)$ pointer swap `res, p = p, res` (0 multiplications)
- Interior iterations: 1 `Q^(2^i)` squaring (**2 squarings** via `knownFibDet`) + 1 Fibonacci symmetric multiplication when the exponent bit is set (**3 products** via `isFibSymMatrix`, falling back to Strassen-Winograd / classic 2×2 only for arbitrary non-Fibonacci matrices)
- Final bit (`i == numBits-1`): squaring skipped; only `res.a = res.a*p.a + res.b*p.c` computed in **2 multiplications**

### Total Complexity

At iteration i the loop holds `p = Q^(2^i)` and `res = Q^r` with `r < 2^i`, so every operand of every product is an entry of size at most about `γ·2^i` bits (`γ = log2 φ ≈ 0.694`). With at most **5 operations** per interior bit on Fibonacci `Q^k` (2 squarings + 3 symmetric products) and `M(x)/x` non-decreasing,

```
T(n) ≤ 5 · Σ_{i < nb} M(γ·2^i)  ≤  5 · M(γ·2^nb)  ≤  5 · M(2γn),     nb = bits.Len64(n−1)
```

so **T(n) = Θ(M(n))**, the same asymptotic class as Fast Doubling — **$O(n \log n \log \log n)$** asymptotically (`PERF-13` recursive negacyclic FFT above `704` words in `internal/bigfft`, [FFT.md § Complexity Analysis](FFT.md#complexity-analysis)). The constant remains larger than Takahashi Fast Doubling (2 squarings per clear bit, 2 squarings + 3 products per set bit, against Takahashi's flat 2 squarings per interior bit and 1 product on the final bit).

## Comparison with Fast Doubling

| Criterion | Matrix Exp. (`ADR-0016`) | Fast Doubling (`ADR-0017`, Takahashi) |
|-----------|--------------------------|---------------------------------------|
| Ops per matrix operation | **2 squarings** (`knownFibDet`), **3 products** (`isFibSymMatrix`), 6/7 (Strassen fallback), 8 (classic), 2 (final bit) | n/a |
| Ops per interior loop bit | **2** (bit clear) or **5** (bit set: 2 sqrs + 3 prods) | **2 squarings** (1 multiply on final bit) |
| Mathematical complexity | More intuitive | More compact |
| Measured performance (`bench-baseline.txt`, `2026-12-23`, `3ee7735`, 24T, 100K / 1M / 10M) | 215.6 µs / 3.175 ms / 18.80 ms | **84.63 µs / 1.774 ms / 10.84 ms** |
| Prior `ADR-0016` reading (`2026-12-08`, `5b93e9a`, 24T, 100K / 1M / 10M) | 214.6 µs / 3.155 ms / 16.74 ms | **82.41 µs / 1.828 ms / 10.84 ms** |
| Historical 2-vCPU baseline (`2026-12-04`, 100K / 1M / 10M) | 1.052 ms / 21.57 ms / 143.0 ms | **493.8 µs / 5.885 ms / 58.99 ms** |

The active baseline row comes from [`docs/audits/bench-baseline.txt`](../audits/bench-baseline.txt) (`go1.27.5 linux/amd64`, 24 threads, commit `3ee7735` + PGO, 8 × `3x` samples, geomean `1.825 ms`, `216.1 allocs/op`). Combining `knownFibDet` (2 squarings) and `isFibSymMatrix` (3 products) cut `MatrixExp/10M` by a further **−35.19 %** (`ADR-0016`).

**Allocated bytes are not resident bytes, and the two still differ.** The
`-benchmem` B/op figure counts every byte the allocator ever handed out during
an op; it says nothing about how much is live at once. Historical resident
measurements (`runtime.MemStats.Sys` delta, one process per data point, Windows
24 threads) live in `docs/audits/mem-baseline-2026-09.txt` *(archived in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md))*:

| n | `fast` | `fft` | `matrix` |
|---|---|---|---|
| 1,000,000 | 9 MB | 18 MB | **13 MB** |
| 10,000,000 | 62 MB | 67 MB | **141 MB** |

In the 2026-12 PGO CLI baseline (`docs/audits/mem-baseline-2026-12.txt`, archived in Git history — see [`docs/audits/INDEX.md`](../audits/INDEX.md),
linux/amd64, 2 vCPUs), `--algo all -log-level debug` logs `gc_cycles=0` across all
three calculators (`heap_alloc_bytes` after Matrix completion: 109.7 MiB at F(10M),
1,240.7 MiB at F(100M); full process peak RSS for all three concurrently: 91.0 MiB
at F(10M), 883.1 MiB at F(100M)). Quote whichever metric — B/op or RSS/heap —
answers the question being asked, and do not read one as a proxy for the other.

## Usage

### Go API

```go
factory := fibonacci.NewDefaultFactory()
calc, _ := factory.Get("matrix")
result, _ := calc.Calculate(ctx, progressChan, 0, n, fibonacci.Options{
    StrassenThreshold: 1_024,
})
```

### Benchmarks

```bash
# Run Matrix Exponentiation benchmarks
go test -bench='BenchmarkFibonacci/MatrixExp' -benchmem -run='^$' ./internal/fibonacci/

# Compare with Fast Doubling
go test -bench='BenchmarkFibonacci/(FastDoubling|MatrixExp)' -benchmem -run='^$' ./internal/fibonacci/
```

## References

Full entries, with verified DOIs, in [`docs/REFERENCES.md`](../REFERENCES.md):
[[5]](../REFERENCES.md#ref-5) Strassen 1969 — seven products;
[[6]](../REFERENCES.md#ref-6) Winograd 1971 — the 15-addition variant in `matrix_ops.go`;
[[8]](../REFERENCES.md#ref-8) Knuth, TAOCP vol. 1, §1.2.8 — Q matrix, Cassini;
[[9]](../REFERENCES.md#ref-9) Knuth, TAOCP vol. 2, §4.6.3 — binary exponentiation.
