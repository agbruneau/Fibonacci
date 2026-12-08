# BigFFT Subsystem: Implementation Internals

> **Scope**: Implementation architecture of `internal/bigfft`
> **Complexity**: recursive Schönhage-Strassen FFT over Fermat rings (`PERF-13`); above `1,800` words, `fermat.Mul`/`Sqr` recurse via negacyclic FFT with `k'` unbounded past `16`, achieving **$O(n \log n \log \log n)$** ([FFT.md § Complexity Analysis](FFT.md#complexity-analysis))
> **Provenance**: derived from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause) — see [§ Provenance](#provenance)
> **See also**: [FFT.md](FFT.md) for the mathematical theory, and [FFT.md § FFT Routing](FFT.md#fft-routing) — the canonical answer to *when* a calculation reaches this package

## Overview

The `internal/bigfft` package implements **recursive Schönhage-Strassen FFT multiplication** over
Fermat rings for arbitrarily large integers, plus fast divide-and-conquer decimal and
$O(1)$ scientific formatting (`decimal.go`, `PERF-04`). All three registered pure-Go
calculators reach it, under different rules: `"fft"` unconditionally via
`executeTakahashi*StepFFT`, `"fast"` via the same functions once `state.FK` passes
`FFTThreshold` (`n >= 633,790` at the calibrated `220,000`-bit default, `PERF-14`),
`"matrix"` via `localFFTCache` + `TransformCachedWithBump` / `smartMultiply` once the
entries of `Q^(2^i)` and `res` pass it (`n >= 841,183` at `220,000` bits). The
`--last-digits` modular path (`FastDoublingMod`, `PERF-11`) also uses `bigfft.MulTo` /
`SqrTo` for Barrett reduction above `50,000` digits, and the CLI uses `FormatDecimalFast`
/ `FormatScientific128` via the zero-edge relay (`ADR-0015 D3`). Only the optional
`-tags gmp` calculator never calls `internal/bigfft`.

The subsystem has **16** non-test source files, enumerated in
[Package Structure](#package-structure) below. They are organized around five
concerns:

1. **Public API** -- panic-safe entry points for multiplication, squaring, and decimal/scientific formatting
2. **FFT core** -- polynomial decomposition, cyclic and negacyclic forward/inverse transforms, parallel pointwise and normalization passes
3. **Fermat arithmetic** -- modular arithmetic in `Z/(2^k+1)` with recursive negacyclic FFT (`PERF-13`)
4. **Memory management** -- four pool hierarchies + SA6002-clean `*[]fermat` bump pool, exact bump allocator, monotone pool warming barrier, and capacity estimation (`PERF-02`)
5. **Transform caching & decimal engine** -- `hash/maphash`-keyed LRU transform cache and Newton-Barrett `FormatDecimalFast` / `FormatScientific128` (`PERF-04`)

---

## Provenance

The FFT multiplication core of this package is derived from
[bigfft](https://github.com/remyoudompheng/bigfft) by Rémy Oudompheng, at upstream commit
`24d4a6f8daece64d3c9a7660d4ee0974c4e31021` (2023-01-29; Go module version
`v0.0.0-20230129092748-24d4a6f8daec`). Upstream is distributed under the BSD-3-Clause license
with the notice "Copyright (c) 2012 The Go Authors. All rights reserved."; that license is
kept verbatim in [`internal/bigfft/LICENSE`](../../internal/bigfft/LICENSE) and reproduced in
the root [`NOTICE`](../../NOTICE). Its conditions still apply to the upstream portions. The
modifications, and every file not in the table below, are Copyright 2026 André-Guy Bruneau and
licensed under Apache-2.0 ([`LICENSE`](../../LICENSE)).

Six files derive from upstream. Each opens with a header that names its upstream file and
lists what it took and what changed; the table summarizes those headers.

| File | Upstream origin | Main changes in this repository |
|------|-----------------|---------------------------------|
| `arith_decl.go` | `arith_decl.go`: `Word` alias and `go:linkname` declarations (upstream carries the Go Authors 2010 notice, kept) | `mulAddVWW` dropped; `//go:noescape` directives (`PERF-04`); warning and per-declaration comments |
| `fermat.go` | `fermat.go`: the `fermat` type, `norm`, `Shift`, `ShiftHalf`, `Add`, `Sub`, `Mul`, and `basicMul` (which upstream marks "copied from math/big") | `*Safe` wrappers, `Sqr`/`basicSqr` (single-pass carry), `reduceTo`/`mulTo`/`sqrTo`, in-place `divByPow2`, recursive negacyclic FFT above 1,800 words (`PERF-04`, `PERF-13`) |
| `fft.go` | `fft.go`: `nat`, `_W`, `Mul`, `mulFFT`, `fftSize` and the `fftSizeThreshold` table, `valueSize`, the 1 800-word threshold and its calibration comment | atomic threshold (ADR-0003), error returns and panic recovery (ADR-0002), `MulTo`/`Sqr`/`SqrTo`, exported parameter helpers |
| `fft_core.go` | `fft.go`: `fourier` entry point, `fftmul` | pooled/bump scratch buffers, `fftmulTo`, `fftsqr`/`fftsqrTo`, transform cache |
| `fft_poly.go` | `fft.go`: `poly`/`polValues` (exported as `Poly`/`PolValues`), `polyFromNat`, `Int`, `trim`, `Mul`, `Transform`, `InvTransform`, `NTransform`, `InvNTransform`, pointwise `Mul` | pooled backing arrays and `Release`, `*WithBump` + `AllocUnsafe` variants, `IntTo`, pointwise `Sqr`, `Clone`, parallel pointwise, parallel in-place `normalizeInvTransform`, bump-backed `ntransformWithBump`/`invNTransformWithBump` (`PERF-02`, `PERF-04`, `PERF-13`) |
| `fft_recursion.go` | `fft.go`: the radix-2 recursion that upstream's `fourier` runs as a closure | named recursion with error returns, bounded parallel recursion and panic re-propagation, tunable thresholds, zero-escape package-level `reconstructRange` (`PERF-02`, `PERF-04`) |

Every other file — `allocator.go`, `arith.go`, `arith_purego.go`, `bump.go`, `decimal.go`, `doc.go`, `fft_cache.go`,
`memory_est.go`, `pool.go`, `pool_warming.go` and all `*_test.go` files — is original to this
repository. Upstream's `scan.go` (`FromDecimalString`) was carried at one point and removed
([ADR-0009 R1](../adr/0009-audit-2026-07-cleanup-and-rejected-fib05.md)); none of upstream's
test files are present.

The derived-file list comes from a line comparison against the upstream module. Counting
distinct whitespace-trimmed lines of 12 or more characters, other than `package bigfft`,
each derived file shares between 6 (`fft_core.go`) and 87 (`fermat.go`) with an upstream
source file; every other non-test file shares none; the test files share only generic
boilerplate (`b.ResetTimer()`, `z := new(big.Int)`) and no upstream test function.

---

## Public API

**File**: `internal/bigfft/fft.go`

```go
func Mul(x, y *big.Int) (res *big.Int, err error)
func MulTo(z, x, y *big.Int) (res *big.Int, err error)
func Sqr(x *big.Int) (res *big.Int, err error)
func SqrTo(z, x *big.Int) (res *big.Int, err error)
```

All four functions wrap their core logic in `defer/recover`, but the recovered value
is **not** unconditionally converted to an error. `fermatPanicToError`
(`internal/bigfft/fft.go:fermatPanicToError`) re-`panic`s the three internal
post-condition sentinels — `"len(z) > 2n+1"`, `"fermat.Mul: unexpected carry after normalization"`,
`"fermat.Sqr: unexpected carry after normalization"`, the three entries of
`fft.go:fermatPostConditionPanics` — so a genuine
bug in the modular reduction still crashes the caller by design (ADR-0002). Only
pre-condition panics (operand-size mismatches) and other unexpected panics become
returned errors.

**Threshold gating**: `Mul`/`MulTo` and `Sqr`/`SqrTo` compare the operand word count
against `fftThreshold` (default 1800 words, ~115 Kbits on 64-bit). `Mul`/`MulTo`
require **both** operands to exceed it (`xwords > t && ywords > t`); `Sqr`/`SqrTo`
test their single operand. Anything below falls through to `math/big`'s `Mul`,
avoiding FFT overhead for small numbers. The threshold lives in an
`atomic.Int64` read through `getFFTThreshold()`; the writer `SetFFTThreshold` has
no production caller (test-only in practice). Note this is the **package-internal,
word-based** threshold, distinct from `fibonacci.Options.FFTThreshold`, which is
bit-based and decides whether `smartMultiply` calls into this package at all.

**Squaring optimization**: `Sqr`/`SqrTo` transform the input once, so a squaring
runs **two transforms (1 forward + 1 inverse) instead of the three a general `Mul`
needs** (2 forward + 1 inverse). That is one transform out of three saved — an
operation count. The repo carries no measurement of the resulting wall-time
fraction, and `fft.go` says so at the `Sqr` declaration: "The saving is one
transform out of three, not a measured fraction of wall time."

---

## Internal Data Flow

The heart of the package is `fftmulTo`, which orchestrates a complete FFT multiplication.

**File**: `internal/bigfft/fft_core.go`

```go
func fftmulTo(dst, x, y nat) (nat, error) {
    k, m := fftSize(x, y)
    wordLen := len(x) + len(y)
    ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
    defer ReleaseBumpAllocator(ba)
    xp := polyFromNat(x, k, m)
    yp := polyFromNat(y, k, m)
    rp, err := xp.MulCachedWithBump(&yp, ba)
    if err != nil {
        return nil, err
    }
    result := rp.IntTo(dst)
    rp.Release() // return pooled buffers after the result is copied
    return result, nil
}
```

### Pipeline Stages

```mermaid
flowchart LR
    A["fftSize(x,y)"] --> B["BumpAllocator"]
    B --> C["polyFromNat"]
    C --> D["MulCachedWithBump"]
    D --> E["IntTo(dst)"]

    style A fill:#e8f4fd,stroke:#1a73e8
    style B fill:#fef7e0,stroke:#f9ab00
    style C fill:#e8f4fd,stroke:#1a73e8
    style D fill:#e6f4ea,stroke:#34a853
    style E fill:#e8f4fd,stroke:#1a73e8
```

| Stage | Responsibility |
|-------|---------------|
| `fftSize` | Select FFT length K=2^k and chunk size m from `fftSizeThreshold` table |
| `BumpAllocator` | Pre-allocate a contiguous word buffer for all temporaries |
| `polyFromNat` | Split the input `nat` into a polynomial of `ceil(len(x)/m)` chunks of m words (at most K) |
| `MulCachedWithBump` | Forward FFT, pointwise multiply, inverse FFT (with transform caching) |
| `IntTo` | Reassemble polynomial back into a single `nat` with carry propagation |

### Detailed Multiplication Pipeline

Within `MulCachedWithBump`, the following sequence executes:

```mermaid
flowchart TD
    subgraph Forward["Forward Transform"]
        T1["TransformCachedWithBump(xp)"]
        T2["TransformCachedWithBump(yp)"]
    end
    subgraph Pointwise["Pointwise Multiply"]
        PM["pv.MulWithBump(&qv)"]
    end
    subgraph Inverse["Inverse Transform"]
        IT["rv.InvTransformWithBump()"]
    end

    T1 --> PM
    T2 --> PM
    PM --> IT
```

1. **Forward transform** each polynomial into `PolValues` (evaluation at roots of unity)
2. **Pointwise multiply** the two sets of values in the Fermat ring
3. **Inverse transform** the product back to coefficient form

---

## FFT Size Selection

**File**: `internal/bigfft/fft.go`

The `fftSize` function derives the FFT parameters from a lookup table:

```go
var fftSizeThreshold = [...]int64{0, 0, 0,
    4<<10, 8<<10, 16<<10,            // k=3..5
    32<<10, 64<<10, 1<<18, 1<<20, 3<<20, // k=6..10
    8<<20, 30<<20, 100<<20, 300<<20, 600<<20,  // k=11..15
}
```

The FFT length K = 2^k is chosen so that `fftSizeThreshold[k]` exceeds the total
result bit-length. The chunk size m satisfies `m << k > len(x) + len(y)`, ensuring
the polynomial representation can hold the full product.

**Stated rationale, not the computation.** The source comment sitting above the
table (`internal/bigfft/fft.go`, just before `fftSizeThreshold`) reads: "A FFT
size of K=1<<k is adequate when K is about 2*sqrt(N) where N = x.Bitlen() +
y.Bitlen()." That is the balance argument behind the table — O(K log K) FFT cost
against O(m²) coefficient multiplications — but `fftSize` computes **no square
root**. It walks `fftSizeThreshold` and takes the first index whose entry
exceeds the bit count. The table is a **tuning artifact, not a measured
crossover**: no benchmark in this repo pins any of its 16 entries against
another value.

Consequently the rule and the table diverge, systematically and by a lot at the
low end. `fftSize` is reached only through `Mul`/`MulTo`, which require **both**
operands above `defaultFFTThresholdWords = 1800` words, so the smallest bit
count it ever sees is (1801 + 1801) × 64 = 230 528:

| Total bits N | k | K = 2^k | 2·√N | K ÷ 2√N |
|---|---|---|---|---|
| 230,528 (smallest reachable) | 8 | 256 | 960 | 0.27 |
| 1,000,000 | 9 | 512 | 2,000 | 0.26 |
| 13,900,000 (≈ F(10M) squaring) | 12 | 4,096 | 7,457 | 0.55 |
| 100,000,000 | 13 | 8,192 | 20,000 | 0.41 |
| 400,000,000 | 15 | 32,768 | 40,000 | 0.82 |
| 1,000,000,000 | 16 (capped) | 65,536 | 63,246 | 1.04 |

Read the rule as an order-of-magnitude justification for the table's shape, not
as its formula: at the smallest reachable size the table picks K nearly **4×
below** what the rule would ask for, and the two only converge (ratio 0.8–1.0)
past a few hundred million bits. The same table is also read by `GetFFTParams`, which
`internal/fibonacci/fft.go:executeDoublingStepFFT` calls with no 1800-word gate
at all — so on the FFT-only calculator path even smaller sizes are reachable,
where the divergence is larger still.

---

## Polynomial Representation

**File**: `internal/bigfft/fft_poly.go`

```go
type Poly struct {
    K uint   // 1<<K is the FFT length
    M int    // words per chunk: P(b^M) recovers the original number
    A []nat  // up to 1<<K coefficients, each M words

    pooledBacking []big.Word // backing to return to the word-slice pool on Release()
    pooledA       bool       // A itself came from the []nat pool
}
```

The two unexported fields carry the `Release()` contract: `Release()` returns
`pooledBacking` to the word-slice pool and, when `pooledA` is set, `A` to the
`[]nat` pool. They are left zero when the `Poly` was built outside the pools
(e.g. `polyFromNat`), which makes `Release()` a safe no-op there.

### Key Operations

| Function | Purpose |
|----------|---------|
| `polyFromNat(x, k, m)` | Slice a `nat` into a polynomial of m-word coefficients; the count is `ceil(len(x)/m)` (at least 1), i.e. **at most** 2^k |
| `IntTo(dst)` | Reassemble polynomial back to `nat` via carry-propagating addition |
| `Transform(n)` / `TransformWithBump(n, ba)` | Forward FFT: evaluate at K-th roots of unity |
| `InvTransform()` / `InvTransformWithBump(ba)` | Inverse FFT: reconstruct from point values |
| `MulCached(q)` / `MulCachedWithBump(q, ba)` | Full cached FFT multiply pipeline |
| `SqrCached()` / `SqrCachedWithBump(ba)` | Optimized squaring (single transform) |

### PolValues Type

```go
type PolValues struct {
    K      uint     // log2 of FFT length
    N      int      // coefficient word length
    Values []fermat // 1<<K evaluated points

    pooledBacking []big.Word // backing to return to the word-slice pool on Release()
    pooledValues  bool       // Values itself came from the []fermat pool
}
```

Same `Release()` contract as `Poly`. `pooledBacking` is deliberately left nil on
transform-cache hits (`TransformCache.getByKey`), so a caller that releases a
cache-shared `PolValues` cannot poison the pool.

`PolValues` represents a polynomial evaluated at K-th roots of unity. Pointwise
multiplication (`Mul`) and squaring (`Sqr`) operate on this type; both are
read-only on their receivers, which is why the Fast Doubling FFT step can share
one transformed operand across its three concurrent products without copying.
`Clone()` produces a deep copy, but has **no production caller** — the source
marks it a test oracle (audit OVR-10), retained for tests needing an
aliasing-free copy. The same "test oracle, no production caller" marker sits on
`Poly.Mul`, `Poly.Transform`, `Poly.NTransform`, `PolValues.InvNTransform`,
`TransformCache.Get`/`Put`/`Clear` and the non-bump `*Cached` variants.

---

## Fermat Ring Arithmetic

**File**: `internal/bigfft/fermat.go`

```go
type fermat nat  // []big.Word of length n+1, representing a number mod 2^(n*W)+1
```

A `fermat` of length `w+1` represents a number in the ring **Z/(2^(w*W)+1)** where
`W` is the machine word size (`64` or `32` bits). The last word is constrained to 0 or 1.

### Why Fermat Rings?

In `Z/(2^k+1)`, powers of 2 are roots of unity, so twiddle multiplications inside
the FFT reduce to cyclic bit shifts and additions/subtractions.

### Operations

| Method / Helper | Description |
|-----------------|-------------|
| `Shift(x, k)` | Compute `(x << k) mod (2^n+1)` via word-aligned copy, borrow, `k == 0`/`kb == 0` fast paths, and `clear(...)` (`PERF-04`) |
| `ShiftHalf(x, k, tmp)` | Shift by `k/2` bits using `sqrt(2) = 2^(3n/4) - 2^(n/4)` |
| `divByPow2(k)` | In-place division by `2^k` exploiting `2^-k ≡ -2^(nW-k) (mod 2^(nW)+1)` with alias-safe `shrVU` (`PERF-04`) |
| `Add(x, y)` / `Sub(x, y)` | Modular addition/subtraction with normalization |
| `Mul` / `mulTo`, `Sqr` / `sqrTo` | 3-tier modular multiplication/squaring reducing directly into destination (`reduceTo`, `PERF-04`, `PERF-13`) |
| `norm()` | Normalize: ensure last word is 0 or 1 |

`mulTo` / `sqrTo` dispatch across three tiers:
1. **Schoolbook (`n < smallMulThreshold = 30` words)**: `basicMul` and single-carry-pass `basicSqr` (`bits.Add`, `PERF-04`).
2. **Karatsuba (`30 <= n < getFermatRecursiveFFTThreshold()`)**: `math/big` multiplication followed by direct `reduceTo`.
3. **Recursive Negacyclic FFT (`n >= getFermatRecursiveFFTThreshold()`, default `1,800` words, `PERF-13`)**: `selectNegacyclicFFTParams(n)` chooses `K' = 2^k' >= 4` dividing `n` (growing smoothly past `k = 16` above 600 MiB bits) with strict `subN < n` termination, calling bump-backed `ntransformWithBump`/`invNTransformWithBump` (`fermatNegacyclicMulTo`/`SqrTo`); arbitrary `n` falls back to uncached cyclic FFT (`fermatCyclicMulTo`/`SqrTo`). Preserves all `ADR-0002` `fermatPostConditionPanics` sentinels and `-tags purego` parity (`BenchmarkFermatRecursiveVsKaratsuba`: `1.81×` at `n=2048` up to `5.80×`/`6.10×` at `n=16384`).

---

## FFT Transform

**Files**: `internal/bigfft/fft_core.go`, `internal/bigfft/fft_recursion.go`, `internal/bigfft/fft_poly.go`

### Entry Points

| Function | Description |
|----------|-------------|
| `fourier(dst, src, backward, n, k)` | Top-level FFT; acquires `tmp`/`tmp2` via `acquireFermat`/`releaseFermat` |
| `fourierWithBump(dst, src, backward, n, k, ba)` | FFT using bump allocator (best cache locality) |
| `ntransformWithBump` / `invNTransformWithBump` | Bump-backed negacyclic transforms (`twistWithBump`/`untwistWithBump`, zero-escape sequential `twistRange`/`untwistRange`) used by `PERF-13` recursive Fermat multiplication |

### Recursive Decomposition

**File**: `internal/bigfft/fft_recursion.go`

```go
func fourierRecursiveUnified(dst, src []fermat, backward bool, n int,
    k, size, depth uint, tmp, tmp2 fermat) error
```

Cooley-Tukey radix-2 decimation-in-time:
1. **Base cases**: `size=0` (copy) and `size=1` (butterfly).
2. **Recursive split**: `dst[:1<<(size-1)]` and `dst[1<<(size-1):]`.
3. **Reconstruct (`executeReconstruction`)**: dispatches to package-level **`reconstructRange`** / **`reconstructWorker`** (`PERF-02`), eliminating the historical heap-escaping closure (0 allocs on sequential path; `i == 0` short-circuits directly without `ShiftHalf`/`norm`, `PERF-04`).
4. **Inverse normalization (`normalizeInvTransform`, `fft_poly.go`, `PERF-04`)**: divides all `K` slots by `K = 2^k` in place via `divByPow2(k)`, parallelized across `getSemaphore()` when `K*(n+1) >= reconstructionMinParallelWords`.

### Parallelism Control

Four dispatch points share one non-blocking `getSemaphore()` channel sized to `runtime.NumCPU()` (preventing deadlock even during nested `PERF-13` recursion; panics are re-propagated per `ADR-0002`):
- **(a) Recursion split** (`fourierRecursiveUnified`): runtime-configurable via `GetFFTParallelismConfig()` / `SetFFTParallelismConfig()` (defaults: `RecursionThreshold = 4`, `MaxDepth = 3`).
- **(b) Butterfly reconstruction** (`executeReconstruction`): gated by `reconstructionMinParallelWords = 1 << 16`.
- **(c) Pointwise multiply/square** (`runPointwise`): gated by `pointwiseMinParallelWords = 1 << 16`.
- **(d) Inverse normalization & negacyclic twist/untwist** (`normalizeInvTransform`, `twistWithBump`, `untwistWithBump`): gated by `reconstructionMinParallelWords = 1 << 16`.

---

## Memory Management

### Pool System

**File**: `internal/bigfft/pool.go`

Four `sync.Pool` hierarchies (33 size classes total) minimize allocation overhead:

| Pool | Size Classes (elements) | Count | Use Case |
|------|------------------------|-------|----------|
| `wordSlicePools` | 64, 256, 1K, 4K, 16K, 64K, 256K, 1M, 4M, 16M | 10 | General `big.Word` buffers |
| `fermatPools` | 32, 128, 512, 2K, 8K, 32K, 128K, 512K, 2M | 9 | Fermat number buffers |
| `natSlicePools` | 8, 32, 128, 512, 2K, 8K, 32K | 7 | `nat` slice buffers |
| `fermatSlicePools` | 8, 32, 128, 512, 2K, 8K, 32K | 7 | `fermat` slice buffers |

`acquireWordSlice` zeroes only `slice[:size]` (audit M-05); `acquireWordSliceUnsafe` skips zeroing for callers that immediately overwrite every element. `releaseWordSlice` tracks capacity mismatches via `WordSlicePoolMissCount()`.

### Bump Allocator & Exact Capacity Estimation

**File**: `internal/bigfft/bump.go`

`BumpAllocator` provides $O(1)$ contiguous temporary allocation (`Alloc`, `AllocUnsafe` without zeroing for `(*Poly).transform`, `allocFermat`, `allocFermatSlice`/`allocFermatSliceUnsafe`, `Reset`, `Remaining`, `Used`). Since `v5.1.0` (`PERF-02`):

- **Pooled `*[]fermat` headers (`bumpFermatSlicePools`)**: slice headers for `1<<3..1<<16` are stored as pointer types `*[]fermat` (satisfying `staticcheck SA6002` with zero exclusions) and bulk-cleared/released on `Reset`/`ReleaseBumpAllocator` with `noopCleanup` (0 allocs, 0 closures).
- **Exact `EstimateBumpCapacity(wordLen)`**: derives capacity directly from `GetFFTParams(wordLen + 2)` (supporting `k = 16`, removing the old `k = 15` cap) and `valueSize(k, m, 2)` in `int64` with boundary-straddle handling and overflow saturation, achieving **0 heap fallbacks** across real FFT operations up to `N = 10^8` and `bits > 600 << 20`.

### Pool Pre-Warming & Exact Memory Estimation

**Files**: `internal/bigfft/pool_warming.go`, `internal/bigfft/memory_est.go`

- `EstimateMemoryNeeds(n)` (`PERF-02`) derives `MaxFermatSize`, `MaxNatSliceSize`, `MaxFermatSliceSize`, and `MaxWordSliceSize` directly from `GetFFTParams(2*wordLen + 2)` and `valueSize(k, m, 2)` using `_W` word width with 32/64-bit overflow saturation.
- `EnsurePoolsWarmed(maxN)` (`PERF-02`) uses double-checked `poolWarmMu sync.Mutex` + post-warm `warmedMaxN atomic.Uint64` so concurrent `--algo all` goroutines block until warming completes and larger subsequent `n` monotonically warm newly required size classes (`preWarmPoolsDelta`).
- Since `PERF-07`, `FibCalculator.CalculateWithObservers` no longer pre-warms pools eagerly for small/non-FFT runs: warming is triggered **lazily** at actual `bigfft` entry points (`executeTakahashi*StepFFT`, `executeMatrixFFTProducts`, `smartMultiply`/`smartSquare`, Barrett modular reduction).

---

## FFT Transform Caching

**File**: `internal/bigfft/fft_cache.go`

Thread-safe LRU cache (`sync.RWMutex`) bounded in both entries (`clamp(2*bits.Len64(n), 64, 4096)`) and bytes (`48 × size(F(n))`, M-08 / ADR-0010 R1). Since `v5.1.0` (`PERF-04`), key generation uses streaming **`hash/maphash`** (`cacheHashSeed` + zero-copy `unsafe.Slice` word hashing, ~6 GB/s, 0 allocs/op) instead of byte-by-byte FNV-1a, keeping `computeCacheKey` and `computePolyKey` bit-identical.

Consulted only by `TransformCached*` / `MulCachedWithBump` / `SqrCachedWithBump` (reached from `"matrix"`, `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go`); `"fast"` and `"fft"` doubling loops call `TransformWithBump` directly.

---

## Fast Decimal & $O(1)$ Scientific Formatting (`decimal.go`)

**File**: `internal/bigfft/decimal.go` (`PERF-04`, wired to CLI in `PERF-12` via `ADR-0015 D3`)

- **`FormatDecimalFast(x *big.Int) string`**: delegates sub-50K-word integers to `x.Text(10)` and formats larger integers via parallel divide-and-conquer using `bigfft.SqrTo` powers `10^(19 * 2^j)` and half-width Newton-Barrett reciprocals (`bigfft.MulTo`) into a single pre-sized byte buffer (~2.74× faster than `big.Int.String()` at F(10M)).
- **`FormatScientific128(x *big.Int) (numDigits int, sci string, ok bool)`**: exact fast path for `BitLen <= 128`, and $O(1)$ 256-bit directed-rounding interval arithmetic over precomputed `10^(2^j)` enclosures (~6.2 µs at F(10M)), returning `ok = false` on decade/half-even tie boundaries so callers fall back to exact decimal formatting with zero rounding divergence.

---

## Low-Level Arithmetic

Word-level vector arithmetic is delegated to `math/big`'s internal assembly via
`go:linkname`; under `-tags purego`, `arith_purego.go` replaces those bindings
with pure-Go `math/bits` code ([PORTABILITY.md § 2.1](../PORTABILITY.md#21-internalbigfftarithgo)).

### `go:linkname` & `//go:noescape` Declarations

**File**: `internal/bigfft/arith_decl.go` (`//go:build !purego`)

All six `//go:linkname` declarations (`addVV`, `subVV`, `addVW`, `subVW`, `shlVU`, `addMulVVW`) carry **`//go:noescape`** since `PERF-04` so Go's escape analyzer knows assembly calls never retain slice pointers.

---

## Package Structure

Sixteen non-test source files:

| File | Responsibility |
|------|---------------|
| `fft.go` | Public API: `Mul`, `MulTo`, `Sqr`, `SqrTo`; FFT size selection (`GetFFTParams`, `ValueSize`) |
| `fft_core.go` | Core FFT: `fftmulTo`, `fftsqrTo`, `fourier`, `fourierWithBump` |
| `fft_recursion.go` | Recursive FFT decomposition, `FFTParallelismConfig`, zero-escape `reconstructRange` (`PERF-02`) |
| `fft_poly.go` | `Poly` and `PolValues` types; cyclic & negacyclic bump transforms, parallel `normalizeInvTransform` (`PERF-04`, `PERF-13`) |
| `fft_cache.go` | `TransformCache`: thread-safe LRU bounded in entries and bytes, `hash/maphash` keyed (`PERF-04`) |
| `decimal.go` | `FormatDecimalFast` (parallel Newton-Barrett) and `FormatScientific128` ($O(1)$ interval arithmetic) (`PERF-04`) |
| `fermat.go` | Fermat ring arithmetic `Z/(2^k+1)`, `divByPow2`, `reduceTo`, and recursive negacyclic FFT (`PERF-04`, `PERF-13`) |
| `pool.go` | `sync.Pool` hierarchies (4 types, 33 size classes); prefix-only zeroing (M-05) |
| `pool_warming.go` | `PreWarmPools`, monotone mutex-barrier `EnsurePoolsWarmed` (`PERF-02`) |
| `bump.go` | `BumpAllocator`: $O(1)$ `Alloc`/`AllocUnsafe`, SA6002 `*[]fermat` pool, exact `EstimateBumpCapacity` (`PERF-02`) |
| `allocator.go` | `tempAllocator` interface, `poolAllocator` (`*BumpAllocator` implements it directly) |
| `memory_est.go` | Exact `EstimateMemoryNeeds` via `GetFFTParams`/`valueSize` (`PERF-02`) |
| `arith.go` | Portable vector arithmetic wrappers (test-only oracles) |
| `arith_decl.go` | Architecture-independent `go:linkname` + `//go:noescape` declarations (`!purego`, `PERF-04`) |
| `arith_purego.go` | Pure-Go `math/bits` versions of the six functions (`purego`) |
| `doc.go` | Package documentation |

---

## Integration Points

### Called From

Nine production files outside `internal/bigfft` import it (verified `2026-12-04` with
`grep -rln '"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"' internal/ cmd/ --include="*.go" | grep -v _test.go`):

- `internal/fibonacci/fft.go` -- `smartMultiply`/`smartSquare`, `executeTakahashi*StepFFT`, `executeDoublingStepFFT`, lazy `warmFFTPoolsForOperandBits`
- `internal/fibonacci/fastdoubling.go` -- holds `*bigfft.BumpAllocator` on `CalculationState`; `EstimateBumpCapacity`, `ReleaseBumpAllocator`
- `internal/fibonacci/strategy.go` -- `FFTOnlyStrategy.Multiply`/`Square` → `bigfft.MulTo`/`SqrTo`
- `internal/fibonacci/options.go` -- `configureFFTCache` → `DefaultTransformCacheConfig` / `SetTransformCacheConfig`
- `internal/fibonacci/matrix_ops.go` & `internal/fibonacci/matrix_types.go` -- `localFFTCache` (`TransformCachedWithBump`, `PolyFromInt`, `GetFFTParams`, `ValueSize`) and pooled `*bigfft.BumpAllocator` (`PERF-10`)
- `internal/fibonacci/modular.go` -- Barrett reduction above 50,000 digits via `bigfft.MulTo`/`SqrTo` (`PERF-11`)
- `internal/fibonacci/decimal.go` -- `FormatDecimal` / `DecimalMetadata` relay to `bigfft.FormatDecimalFast` / `FormatScientific128` (`PERF-12`, `ADR-0015 D3`)
- `internal/calibration/microbench.go` -- `bigfft.Mul` in the micro-benchmark

### Configuration

| Option | Default | Effect |
|--------|---------|--------|
| `FFTThreshold` | **220,000 bits** (`PERF-14`, 110,000 on 32-bit) | Bit-length gate: on `"fast"` selects `executeTakahashi*StepFFT` (`FK.BitLen() > t`), on `"matrix"` selects `localFFTCache`/`bigfft.MulTo`, on `"fft"` ignored. See [FFT.md § FFT Routing](FFT.md#fft-routing) |

The internal `fftThreshold` (`1,800` words) within `bigfft` itself controls both `Mul`/`Sqr` entry fallback and `getFermatRecursiveFFTThreshold()` (`PERF-13`).

---

## Cross-References

- [FFT.md](FFT.md) -- Mathematical theory, convolution theorem, and [§ FFT Routing](FFT.md#fft-routing), the canonical description of when each calculator reaches this package
- [FAST_DOUBLING.md](FAST_DOUBLING.md) -- Primary consumer of the BigFFT subsystem
- [MATRIX.md](MATRIX.md) -- Secondary consumer via Strassen matrix multiplication
- [../PERFORMANCE.md](../PERFORMANCE.md) -- Benchmark data and threshold tuning results

## References

1. Schonhage, A., & Strassen, V. (1971). "Schnelle Multiplikation grosser Zahlen". *Computing*, 7(3-4), 281--292.
2. Crandall, R., & Pomerance, C. (2005). *Prime Numbers: A Computational Perspective*. Chapter 9: Fast Algorithms for Large-Integer Arithmetic.
3. [GMP Library -- FFT Multiplication](https://gmplib.org/manual/FFT-Multiplication)
4. Cooley, J. W., & Tukey, J. W. (1965). "An algorithm for the machine calculation of complex Fourier series". *Mathematics of Computation*, 19(90), 297--301.
5. Oudompheng, R. [bigfft](https://github.com/remyoudompheng/bigfft): Schönhage-Strassen multiplication of `math/big` integers in Go, BSD-3-Clause. The upstream of this package (see [§ Provenance](#provenance)).
