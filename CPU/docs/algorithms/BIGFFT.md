# BigFFT Subsystem: Implementation Internals

> **Scope**: Implementation architecture of `internal/bigfft`
> **Complexity**: hybrid **recursive Schönhage–Strassen FFT** over Fermat rings (`<= 192M` words; above **`704` words**, `fermat.Mul`/`Sqr` recurse via negacyclic FFT with `k'` unbounded past `16`, achieving **$O(n \log n \log \log n)$**, `PERF-13`, `fermat.go`) + **3-prime 64-bit 5-smooth 4-step NTT** (`> 192M` words, `~F(17.7B)` through `F(100B)`, `ADR-0017`) ([FFT.md § Complexity Analysis](FFT.md#complexity-analysis))
> **Provenance**: Fermat FFT core derived from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause); 3-prime 64-bit NTT engine and memory/formatting layers are original Apache-2.0 code — see [§ Provenance](#provenance)
> **See also**: [FFT.md](FFT.md) for the mathematical theory, and [FFT.md § FFT Routing](FFT.md#fft-routing) — the canonical answer to *when* a calculation reaches each regime

## Overview

The `internal/bigfft` package implements a **hybrid large-integer multiplication engine** —
recursive Schönhage–Strassen FFT over Fermat rings (`<= 192M` words) paired with a 3-prime 64-bit
5-smooth 4-step NTT (`> 192M` words, `ADR-0017`) — plus canonical $O(1)$ scientific formatting
(`scientific.go`, zero `float64`, zero base-10 conversion). All three registered pure-Go
calculators reach it, under different rules: `"fft"` unconditionally via
`executeTakahashi*StepFFT`, `"fast"` via the same functions once `state.FK` passes
`FFTThreshold` (`n >= 633,790` at the calibrated `220,000`-bit default, `PERF-14`),
`"matrix"` via `localFFTCache` + `TransformCachedWithBump` / `smartMultiply` once the
entries of `Q^(2^i)` and `res` pass it (`n >= 841,183` at `220,000` bits). Both doubling
calculators (`"fast"` and `"fft"`) automatically switch from Fermat FFT to the 3-prime 64-bit
5-smooth NTT once `targetWords >= NTTThresholdWords()` (`192M` words by default, `~F(17.7B)`),
and `fftmulTo`/`fftsqrTo` apply the same threshold for direct `bigfft.Mul`/`Sqr` callers. The CLI
reaches `FormatScientific` / `AppendScientificWords` via the zero-edge relay
(`fibonacci/scientific.go` → `orchestration/scientific.go`). Only the optional `-tags gmp`
calculator never calls `internal/bigfft`.

The subsystem has **23** non-test source files (16 Fermat/memory/formatting files + 7 NTT files),
enumerated in [Package Structure](#package-structure) below. They are organized around six
concerns:

1. **Public API** -- panic-safe entry points for Fermat/NTT multiplication, squaring (`Mul`, `MulTo`, `Sqr`, `SqrTo`, `SqrNTTTo`, `MulNTTFinalTo`), and $O(1)$ scientific formatting
2. **Fermat FFT core** -- polynomial decomposition, cyclic and negacyclic forward/inverse transforms, dynamic-depth `parallelSteal` work-stealing, and in-place normalization
3. **Fermat arithmetic** -- modular arithmetic in `Z/(2^k+1)` with bump-hosted recursive negacyclic FFT above **`704` words** (`PERF-13`, `fermat.go`)
4. **3-prime 64-bit 5-smooth 4-step NTT (`> 192M` words)** -- Goldilocks/Solinas/Montgomery primes, Bailey 4-step strip-mined L2-fused transforms, branchless `math/bits` kernels, parallel 2-pass 192-bit Garner CRT, zero-`unsafe` 32/64-bit word adapters, and Direct / Compact Karatsuba `N/2` modes (`ADR-0017`)
5. **Memory management** -- four standard pool hierarchies (up to `k=18`) + 20-class 64-bit `largeWordPools` (`ReserveLargeWordCap`, `PurgeLargeWordPools`) + SA6002-clean pointer pools, 4-tier bump allocator (`DiscardBumpAllocator`, `EstimateTransformBumpCapacity`, `Cap`), monotone pool warming barrier, and capacity estimation (`PERF-02`, `ADR-0016 D1`, `ADR-0017 D3`)
6. **Transform caching & $O(1)$ scientific formatter** -- domain-separated `hash/maphash`-keyed LRU transform cache (`REV-14`, `512 MiB` cap) and `FormatScientific` / `AppendScientificWords` (`scientific.go`)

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

Five files derive from upstream. Each opens with a header that names its upstream file and
lists what it took and what changed; the table summarizes those headers.

| File | Upstream origin | Main changes in this repository |
|------|-----------------|---------------------------------|
| `fermat.go` | `fermat.go`: the `fermat` type, `norm`, `Shift`, `ShiftHalf`, `Add`, `Sub`, `Mul`, and `basicMul` (which upstream marks "copied from math/big") | `*Safe` wrappers, `Sqr`/`basicSqr` (single-pass carry), `reduceTo`/`mulTo`/`sqrTo`, in-place `divByPow2`, inline carry helpers, bump-hosted recursive negacyclic FFT above **`704` words** (`PERF-04`, `PERF-13`, `fermat.go`) |
| `fft.go` | `fft.go`: `nat`, `_W`, `Mul`, `mulFFT`, `fftSize` and the `fftSizeThreshold` table, `valueSize`, the `defaultFFTThresholdWords` threshold and its calibration comment | atomic threshold (ADR-0003), error returns and panic recovery (ADR-0002), `MulTo`/`Sqr`/`SqrTo`, `PolyFromIntPooled`, `fftSizeThreshold[15] = 900<<20` (`ADR-0016 D3`), exported parameter helpers |
| `fft_core.go` | `fft.go`: `fourier` entry point, `fftmul` | pooled/bump scratch buffers, `fftmulTo`, `fftsqr`/`fftsqrTo`, NTT hybrid handoff (`nttShouldActivate`), transform cache |
| `fft_poly.go` | `fft.go`: `poly`/`polValues` (exported as `Poly`/`PolValues`), `polyFromNat`, `Int`, `trim`, `Mul`, `Transform`, `InvTransform`, `NTransform`, `InvNTransform`, pointwise `Mul` | pooled backing arrays and `Release`, `*WithBump` + `AllocUnsafe` variants, `IntTo`, pointwise `Sqr`, `Clone`, parallel pointwise, parallel in-place `normalizeInvTransform`, bump-backed `ntransformWithBump`/`invNTransformWithBump` (`PERF-02`, `PERF-04`, `PERF-13`) |
| `fft_recursion.go` | `fft.go`: the radix-2 recursion that upstream's `fourier` runs as a closure | named recursion with error returns, dynamic-depth parallel recursion (`max(3, ceil(log2(GOMAXPROCS)))`), `parallelSteal` work-stealing, `fourierSequential`, panic re-propagation, tunable thresholds, zero-escape package-level `reconstructRange` (`PERF-02`, `PERF-04`, `ADR-0016 D3`) |

Every other file — `allocator.go`, `arith.go`, `arith_amd64.go`, `arith_amd64.s`, `arith_purego.go`, `bump.go`, `doc.go`, `fft_cache.go`,
`memory_est.go`, `ntt_3p64.go`, `ntt_4step.go`, `ntt_kernels_generic.go`, `ntt_kernels_ref.go`,
`ntt_primes.go`, `ntt_words_32.go`, `ntt_words_64.go`, `pool.go`, `pool_warming.go`, `scientific.go`,
and all `*_test.go` files — is original to this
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

**File**: `internal/bigfft/fft.go`, `internal/bigfft/ntt_3p64.go`

```go
// Fermat/hybrid general entry points (fft.go)
func Mul(x, y *big.Int) (res *big.Int, err error)
func MulTo(z, x, y *big.Int) (res *big.Int, err error)
func Sqr(x *big.Int) (res *big.Int, err error)
func SqrTo(z, x *big.Int) (res *big.Int, err error)

// 3-prime 64-bit 5-smooth NTT entry points (ntt_3p64.go, ADR-0017)
func SqrNTTTo(dst, x []big.Word) ([]big.Word, error)
func MulNTTFinalTo(dst, x, y []big.Word, freeX, freeY func(), compact bool) ([]big.Word, error)
func NTTThresholdWords() int
func SetNTTThresholdWords(words int)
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
    wordLen := len(x) + len(y)
    if nttShouldActivate(wordLen) {
        return MulNTTFinalTo(dst, x, y, nil, nil, false)
    }
    k, m := fftSize(x, y)
    ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
    defer ReleaseBumpAllocator(ba)
    xp := polyFromNatPooled(x, k, m)
    defer xp.Release()
    yp := polyFromNatPooled(y, k, m)
    defer yp.Release()
    rp, err := xp.MulCachedWithBump(&yp, ba)
    if err != nil {
        return nil, err
    }
    defer rp.Release()
    return rp.IntTo(dst), nil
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
    8<<20, 30<<20, 100<<20, 300<<20, 900<<20,  // k=11..15 (entry 15 raised to 900<<20 in ADR-0016 D3)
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
3. **Recursive Negacyclic FFT (`n >= getFermatRecursiveFFTThreshold()`, default `704` words for both `Mul` and `Sqr`, `PERF-13` / `fermat.go`)**: `selectNegacyclicFFTParams(n)` chooses `K' = 2^k' >= 4` dividing `n` (growing smoothly past `k = 16` above 900 MiB bits) with strict `subN < n` termination, calling bump-backed `ntransformWithBump`/`invNTransformWithBump` over `fourierSequential` (`0 allocs/op`, zero semaphore contention, `fermatNegacyclicMulTo`/`SqrTo`); arbitrary `n` falls back to uncached cyclic FFT (`fermatCyclicMulTo`/`SqrTo`). Preserves all `ADR-0002` `fermatPostConditionPanics` sentinels and `-tags purego` parity (lowered from `1,800` in `v5.1.0` to **`704` words** via `BenchmarkFermatRecursiveVsKaratsuba` so `F(1B)` `k=15` residues at `n = 768` and `F(10B)` step 1 at `n = 1,792` take the recursive path: `~2.1×` faster at `n = 1,792` and `~3.4×` faster at `n = 3,328`).

---

## 3-Prime 64-Bit 5-Smooth 4-Step NTT Engine (`> 192M` Words, ADR-0017)

**Files**: `ntt_primes.go`, `ntt_kernels_ref.go`, `ntt_kernels_generic.go`, `ntt_4step.go`, `ntt_words_64.go`, `ntt_words_32.go`, `ntt_3p64.go`

Pure Fermat FFT requires power-of-two transform lengths with zero-padding in $\mathbb{Z}/(2^k+1)$, which projects `F(50B)` and `F(100B)` past `128 GiB` RAM. Since [ADR-0017](../adr/0017-hybrid-fermat-ntt-scale-100b.md), `internal/bigfft` keeps Fermat FFT untouched up to **`192M` words** (`defaultNTTThresholdWords = 192 << 20`, `~1.50 GiB` product, `~F(17.7B)`) and switches above that threshold to a **3-prime 64-bit 5-smooth 4-step *Strip-Mined L2-Fused* NTT** (`0 unsafe`):

### Three 64-Bit RNS Primes & 192-Bit Garner CRT

| Prime | Value | Primitive Root | $v_2(P-1)$ | Reduction Domain (`ntt_primes.go`) |
|---|---|---|---|---|
| $P_1$ (Goldilocks) | $2^{64} - 2^{32} + 1$ (`0xffffffff00000001`) | $g_1 = 7$ | 32 | Standard domain, branchless shift-add (`mulModP1Goldilocks`) |
| $P_2$ (Solinas) | $2^{64} - 2^{40} + 1$ (`0xffffff0000000001`) | $g_2 = 19$ | 40 | Standard domain, 3-step shift-add (`mulModP2Solinas`) |
| $P_3$ (Montgomery) | $2^{64} - 241 \cdot 2^{32} + 1$ (`0xffffff0f00000001`) | $g_3 = 7$ | 32 | Montgomery domain (`mulMontP3`, `toMontP3`/`fromMontP3`) |

All three primes satisfy $3 \mid (P-1)$ and $5 \mid (P-1)$, giving exact convolution lengths $N = r_0 \cdot 2^k$ with $r_0 \in \{1, 3, 5\}$ and $10 \le k \le 32$ (`next5Smooth`), avoiding the up-to-2× power-of-two padding blowup.

After transforming each prime sequentially into the shared work buffer, residues $(r_1, r_2, r_3)$ are reconstructed in place into `r1` by **2-pass parallel 192-bit Garner CRT + carry propagation** (`nttGarnerStage1Parallel` followed by `nttGarnerCarryInPlace` in `65,536`-word chunks, with strict final carry-overflow detection).

### 4-Step Bailey Geometry & Branchless Kernels

- **Geometry (`ntt_4step.go`)**: $N = R \times C$ with $R = 2^{\lfloor k/2 \rfloor}$, $M = 2^{k - \lfloor k/2 \rfloor}$, $C = r_0 \cdot M$ ($r_0 \in \{1, 3, 5\}$).
- **Strip-mined columns + L2-fused rows**: column forward/inverse passes process `nttColStripWidth = 16` columns per strip (`nttColForwardStripMined`, `nttColInverseStripMined`) for TLB/cache locality; row passes fuse forward + pointwise square/multiply + inverse inside L2 cache (`nttRowSqrFusedL2`, `nttRowFwdMulInvFusedL2`). Parallelism reuses `parallelSteal` and `getSemaphore()`.
- **Portable branchless kernels (`ntt_kernels_ref.go`, `ntt_kernels_generic.go`)**: Radix-4 DIF/DIT, L1 small stages, Radix-3 and Winograd Radix-5 heads/tails, pointwise squaring/multiplication, and Garner CRT chunks built exclusively on `math/bits` (`Add64`, `Sub64`, `Mul64`), which the Go compiler lowers directly to `MULQ`/`ADCQ`/`SBBQ` on `amd64`/`arm64`.
- **Zero-`unsafe` 32/64-bit word adapters (`ntt_words_64.go`, `ntt_words_32.go`)**:
  - On 64-bit targets (`!386 && !arm && !mips && !mipsle`), `nttResidueBuf` stores prime-1 residues and final Garner output **directly inside the destination `[]big.Word`** in 512-word stack tiles, saving an entire `~8 GiB` duplicate buffer at `F(100B)` with `0 unsafe`.
  - On 32-bit targets (`386 || arm || mips || mipsle`), `ntt_words_32.go` pairs two 32-bit `big.Word` limbs per `uint64` NTT limb and unpacks on `finalizeWords()`.

### Memory Transition & Direct vs Compact Modes (`ADR-0017 D3`)

1. **Clean Fermat → NTT handoff**: before the first NTT squaring (`executeTakahashiStepNTT`) and before the giant final product (`releaseArenaBeforeGiantFinal`), the caller drops Fermat buffers via `DiscardBumpAllocator(ba)` and `PurgeLargeWordPools()` followed by `runtime.GC(); debug.FreeOSMemory()`. Inside the NTT kernel, multi-GiB products (`outLen64 >= nttOSFreeThresholdWords = 64 << 20`, `512 MiB`) invoke `debug.FreeOSMemory()` at phase boundaries to return multi-GiB spans to the OS.
2. **Direct mode** (`MulNTTFinalTo(..., compact=false)` — default or `--memory-limit >= 48G`): runs 3 transforms per prime with early operand release (`freeX` / `freeY` invoked as soon as Prime 3 loads `x` and `y`) and drops `buf2` before Garner reconstruction (`~40.4 GiB` peak RSS at `F(100B)`, `1m 59.78 s` WSL2 / `2m 13.40 s` Win).
3. **Compact mode** (`MulNTTFinalTo(..., compact=true)` — automatic when `0 < --memory-limit < 48 GiB`, `compactNTTMemoryThreshold = 48 << 30`): applies **1-level Karatsuba at half-size `N/2`** (`z0 = x0*y0`, `z1 = (x0+x1)*(y0+y1) - z0 - z2`, `z2 = x1*y1`), releasing `x`/`y` and intermediate sums as soon as consumed to cap `F(100B)` peak RSS at **`28.32 GiB`** (`<= 32 GiB`) under `-memory-limit 44G` (`2m 35.72 s` WSL2).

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

All parallel dispatch points share one non-blocking `getSemaphore()` channel sized to `runtime.GOMAXPROCS(0)` (respecting container CPU quotas, preventing deadlock even during nested `PERF-13` recursion; panics are re-propagated per `ADR-0002`):
- **(a) Recursion split** (`fourierRecursiveUnified`): runtime-configurable via `GetFFTParallelismConfig()` / `SetFFTParallelismConfig()` (defaults: `RecursionThreshold = 4`, `MaxDepth = max(3, ceil(log2(GOMAXPROCS)))` — e.g. `5` on 24 threads — with `minDeepParallelWords = 4096` guarding spawns at depth `>= 3`, `ADR-0016 D3`). Inner recursive negacyclic Fermat transforms run on worker bump scratch via `fourierSequential` (`0 allocs/op`, zero semaphore contention).
- **(b) Butterfly reconstruction** (`executeReconstruction`): atomic lock-free work-stealing (`parallelSteal`, balancing hybrid P-cores/E-cores, `ADR-0016 D3`), gated by `reconstructionMinParallelWords = 1 << 16`.
- **(c) Pointwise multiply/square** (`runPointwise`): gated by `pointwiseMinParallelWords = 1 << 16`.
- **(d) Inverse normalization, negacyclic twist/untwist, and NTT 4-step passes** (`normalizeInvTransform`, `twistWithBump`, `untwistWithBump`, `nttParallelRun`): share `parallelSteal` and `getSemaphore()`.

---

## Memory Management

### Pool System

**File**: `internal/bigfft/pool.go`

Five `sync.Pool` hierarchies (51 standard classes + 20 lazy 64-bit large-word classes, all pointer-boxed for zero `SA6002` allocations since `ADR-0016 D1`) minimize allocation overhead:

| Pool | Size Classes (elements) | Count | Use Case |
|------|------------------------|-------|----------|
| `wordSlicePools` | 64, 256, 1K, 4K, 16K, 64K, 256K, 1M, 4M, 16M | 10 | Standard `*[]big.Word` buffers (`<= 128 MiB`) |
| `largeWordPools` | 20M, 24M, 28M, 32M, …, 448M, 512M (quarter-octave, `<= 25%` slack) | 20 | Lazy (`New: nil`) 64-bit recycler (`> 16M` up to `512M` words = `4 GiB`), disabled on 32-bit; driven by scoped `ReserveLargeWordCap(words) func()` and drained by `PurgeLargeWordPools()` at NTT entry (`ADR-0016 D1`, `ADR-0017 D3`) |
| `fermatPools` | 32, 128, 512, 2K, 8K, 32K, 128K, 512K, 2M | 9 | `*fermat` number buffers |
| `natSlicePools` | 8, 16, 32, …, 65,536, 131,072, 262,144 (`k = 3..18`) | 16 | Exact power-of-two `*[]nat` slice headers (`ADR-0016 D1`) |
| `fermatSlicePools` | 8, 16, 32, …, 65,536, 131,072, 262,144 (`k = 3..18`) | 16 | Exact power-of-two `*[]fermat` slice headers (`ADR-0016 D1`) |

`acquireWordSlice` zeroes only `slice[:size]` (audit M-05); `acquireWordSliceUnsafe` skips zeroing for callers that immediately overwrite every element. `releaseNatSlicePtr` / `releaseFermatSlicePtr` reslice to `s[:cap]` before `clear(s)` (`REV-04`) so idle slices never pin backing arrays. `releaseWordSlice` tracks capacity mismatches via `WordSlicePoolMissCount()`.

### Bump Allocator & Exact Capacity Estimation

**File**: `internal/bigfft/bump.go`

`BumpAllocator` provides $O(1)$ contiguous temporary allocation (`Alloc`, `AllocUnsafe` with 3-index `[lo:hi:hi]` slicing, `allocFermat`, `allocFermatSlice`/`allocFermatSliceUnsafe`, `save`/`restore`, `Reset`, `Remaining`, `Used`, `Cap`, `DiscardBumpAllocator`). Since `ADR-0016 D1` / `ADR-0017 D3`:

- **4-tier bump pools (`bumpAllocatorPools`)**: `4K`, `64K`, `1M`, `16M` words, plus `largeWordPools` recycling above `16M` words.
- **Pooled `*[]fermat` headers (`bumpFermatSlicePools`)**: exact power-of-two pointer headers for `k = 3..18` (`8..262,144`, `SA6002`-clean) bulk-cleared/released on `Reset`/`ReleaseBumpAllocator` with `noopCleanup` (0 allocs, 0 closures).
- **Exact `EstimateBumpCapacity(wordLen)` & `EstimateTransformBumpCapacity(wordLen)`**: derive capacities from `GetFFTParams(wordLen + 2)` and `valueSize(k, m, 2)` in `int64` with boundary-straddle handling and overflow saturation; `(*BumpAllocator).Cap()` lets `stateCache` enforce its retention ceiling reliably (`REV-01`).
- **`DiscardBumpAllocator(ba)`**: releases tracked headers and drops backing word references immediately without returning multi-GiB slices to the pool during Fermat → NTT transition (`ADR-0017 D3`).

### Pool Pre-Warming & Exact Memory Estimation

**Files**: `internal/bigfft/pool_warming.go`, `internal/bigfft/memory_est.go`

- `EstimateMemoryNeeds(n)` (`PERF-02`) derives `MaxFermatSize`, `MaxNatSliceSize`, `MaxFermatSliceSize`, and `MaxWordSliceSize` directly from `GetFFTParams(2*wordLen + 2)` and `valueSize(k, m, 2)` using `_W` word width with 32/64-bit overflow saturation.
- `EnsurePoolsWarmed(maxN)` (`PERF-02`) uses double-checked `poolWarmMu sync.Mutex` + post-warm `warmedMaxN atomic.Uint64` so concurrent `--algo all` goroutines block until warming completes and larger subsequent `n` monotonically warm newly required standard classes (`preWarmPoolsDelta`); `largeWordPools` (`New: nil`) is never speculatively pre-warmed.
- Since `PERF-07`, `FibCalculator.CalculateWithObservers` no longer pre-warms pools eagerly for small/non-FFT runs: warming is triggered **lazily** at actual `bigfft` entry points (`executeTakahashi*StepFFT`, `executeMatrixFFTProducts`, `squareTwoMatrixElementsFFT`, `squareThreeMatrixElementsFFT`, `smartMultiply`/`smartSquare`).

---

## FFT Transform Caching

**File**: `internal/bigfft/fft_cache.go`

Thread-safe LRU cache (`sync.RWMutex`) bounded in both entries (`clamp(2*bits.Len64(n), 64, 4096)`) and bytes (`min(48 × size(F(n)), FFTCacheMaxBytesCap = 512 MiB)`, M-08 / ADR-0010 R1 / `ADR-0016 D5`). Key generation uses domain-separated streaming **`hash/maphash`** (`cacheKeyDomainNat = 0` for `computeCacheKey`, `cacheKeyDomainPoly = 1` for `computePolyKey`, framing `p.M`, `len(p.A)`, and each `uint64(len(a))` before `writeNat(a)` at 0 allocs/op, closing the `m1 != m2` collision class `REV-14`), with entry copies performed outside `tc.mu.Lock()`.

Consulted only by `TransformCached*` / `MulCachedWithBump` / `SqrCachedWithBump` (reached from `"matrix"`, `FFTOnlyStrategy.Multiply`/`Square`, and `calibration/microbench.go`); `"fast"` and `"fft"` doubling loops call `TransformWithBump` directly.

---

## Canonical $O(1)$ Scientific Formatting (`scientific.go`)

**File**: `internal/bigfft/scientific.go` (relayed to CLI via `internal/fibonacci/scientific.go` → `internal/orchestration/scientific.go`)

- **`FormatScientific(x *big.Int, precision int) (numDigits int64, sci string)`** and **`AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64)`**: canonical $O(1)$ exponential formatting (`"0"` or `"<d>.<P-1 digits>e+<exp>"` with `1 <= P <= 34`, default `7`, IEEE half-to-even rounding, carry `9.999... → 1.000...e+(e+1)`, zero `float64`, zero base-10 conversion). Uses exact stack-allocated `uint128` for `bitLen <= 128` (0 allocs) and 384-bit directed-rounding interval arithmetic over a precomputed `10^(2^j)` table with decoupled `int64` exponents for arbitrarily large integers (`bitLen` up to `10B+`). *(Replaces the former `decimal.go` / `FormatDecimalFast` removed during the 100% binary `"FIBC"` v1 convergence.)*

---

## Low-Level Arithmetic & Assembly Kernels (`ADR-0018`)

Word-level vector arithmetic and NTT/Garner hot loops use native assembly on
both `amd64` and `arm64` (zero `unsafe`, zero `go:linkname`, zero AVX-512 `zmm`)
and pure-Go `math/bits` code (`arith_purego.go`, `ntt_kernels_generic.go`) on
other targets and whenever `-tags purego` is set ([PORTABILITY.md § 2.1](../PORTABILITY.md#21-internalbigfftarithgo)):

- **`amd64` (`//go:build amd64 && !purego`)**: 9 baseline x86-64 vector kernels (`arith_amd64.go` + `arith_amd64.s`) plus runtime `golang.org/x/sys/cpu` (`HasBMI2 && HasADX`) dispatch (`ntt_dispatch_amd64.go`) to 20 BMI2/ADX NTT & 192-bit Garner kernels (`ntt_kernels_amd64.s`, `−56.75 %` isolated / `−29.73 %` end-to-end NTT, automatic fallback to `ntt_*Ref`).
- **`arm64` (`//go:build arm64 && !purego`)**: 9 baseline ARMv8 vector kernels (`arith_arm64.go` + `arith_arm64.s`) plus 20 ARMv8 NTT & 192-bit Garner kernels (`ntt_dispatch_arm64.go` + `ntt_kernels_arm64.s`).
- All assembly declarations carry **`//go:noescape`** so Go's escape analyzer knows the kernels never retain slice pointers.

---

## Package Structure

Thirty (**30**) non-test files (**26** `.go` + **4** `.s` assembly files: `arith_amd64.s`, `arith_arm64.s`, `ntt_kernels_amd64.s`, `ntt_kernels_arm64.s`):

| File | Responsibility |
|------|---------------|
| `fft.go` | Public API: `Mul`, `MulTo`, `Sqr`, `SqrTo`; FFT size selection (`GetFFTParams`, `ValueSize`, `PolyFromIntPooled`) |
| `fft_core.go` | Core FFT: `fftmulTo`, `fftsqrTo` (with `nttShouldActivate` dispatch), `fourier`, `fourierWithBump` |
| `fft_recursion.go` | Recursive FFT decomposition, dynamic-depth `FFTParallelismConfig`, `parallelSteal`, `fourierSequential`, zero-escape `reconstructRange` (`PERF-02`, `ADR-0016 D3`) |
| `fft_poly.go` | `Poly` and `PolValues` types; cyclic & negacyclic bump transforms, parallel `normalizeInvTransform` (`PERF-04`, `PERF-13`) |
| `fft_cache.go` | `TransformCache`: thread-safe LRU bounded in entries and bytes (`512 MiB` cap), domain-separated `hash/maphash` (`REV-14`) |
| `scientific.go` | `FormatScientific` and `AppendScientificWords` ($O(1)$ interval arithmetic, 1..34 digits, half-to-even, zero `float64`) |
| `fermat.go` | Fermat ring arithmetic `Z/(2^k+1)`, `divByPow2`, `reduceTo`, and bump-hosted recursive negacyclic FFT above `704` words (`PERF-04`, `PERF-13`) |
| `ntt_primes.go` | 3-prime 64-bit RNS constants ($P_1$ Goldilocks, $P_2$ Solinas, $P_3$ Montgomery), branchless modular arithmetic, Garner 192-bit constants, `next5Smooth` ($r_0 \in \{1, 3, 5\}$) (`ADR-0017`) |
| `ntt_kernels_ref.go` | Branchless `math/bits` reference kernels: Radix-2/4 DIF/DIT, L1 small stages, Radix-3 and Winograd Radix-5 heads/tails, pointwise sqr/mul, 192-bit Garner CRT chunks (`ADR-0017`) |
| `ntt_kernels_generic.go` | Portable `math/bits` dispatch (`(!amd64 && !arm64) \|\| purego`) wiring `ntt_4step.go` and `ntt_3p64.go` to the reference kernels (`ADR-0017`, `ADR-0018`) |
| `ntt_dispatch_amd64.go` / `ntt_kernels_amd64.s` | Runtime BMI2/ADX (`x/sys/cpu`) dispatch (`amd64 && !purego`, `0 zmm`) to 20 NTT & 192-bit Garner assembly kernels (`ADR-0018`) |
| `ntt_dispatch_arm64.go` / `ntt_kernels_arm64.s` | Baseline ARMv8 dispatch (`arm64 && !purego`) to 20 NTT & 192-bit Garner assembly kernels (`ADR-0018`) |
| `ntt_4step.go` | 4-step Bailey 5-smooth strip-mined L2-fused NTT planner and transforms (`nttColStripWidth = 16`), parallelized via `parallelSteal` + `getSemaphore()` (`ADR-0017`) |
| `ntt_words_64.go` | 64-bit (`!386 && !arm && !mips && !mipsle`) zero-`unsafe` `big.Word ↔ uint64` adapters storing prime-1 and Garner output in place (`ADR-0017`) |
| `ntt_words_32.go` | 32-bit (`386 || arm || mips || mipsle`) zero-`unsafe` limb-pairing `big.Word ↔ uint64` adapters (`ADR-0017`) |
| `ntt_3p64.go` | Top-level `SqrNTTTo`, `MulNTTFinalTo` (Direct & Compact 1-level Karatsuba `N/2`), `NTTThresholdWords`/`SetNTTThresholdWords` (`192M` words), parallel 2-pass Garner CRT, `nttMaybeGC` (`ADR-0017`) |
| `pool.go` | `sync.Pool` hierarchies (51 standard + 20 lazy 64-bit `largeWordPools` classes, pointer-boxed); `ReserveLargeWordCap`, `PurgeLargeWordPools`, prefix-only zeroing (M-05, `ADR-0016 D1`, `ADR-0017 D3`) |
| `pool_warming.go` | `PreWarmPools`, monotone mutex-barrier `EnsurePoolsWarmed` (`PERF-02`) |
| `bump.go` | `BumpAllocator`: 4-tier pools, $O(1)$ `Alloc`/`AllocUnsafe`, SA6002 `*[]fermat` pool (`k=3..18`), `Cap`, `save`/`restore`, `DiscardBumpAllocator`, `EstimateTransformBumpCapacity` (`PERF-02`, `ADR-0016 D1`, `ADR-0017 D3`) |
| `allocator.go` | `tempAllocator` interface, `poolAllocator` (`*BumpAllocator` implements it directly) |
| `memory_est.go` | Exact `EstimateMemoryNeeds` via `GetFFTParams`/`valueSize` (`PERF-02`) |
| `arith.go` | `Word` alias and portable vector arithmetic wrappers (test-only oracles) |
| `arith_amd64.go` / `arith_amd64.s` | Baseline x86-64 `//go:noescape` 9 vector kernels (`amd64 && !purego`, `0 unsafe`, `0 go:linkname`) |
| `arith_arm64.go` / `arith_arm64.s` | Baseline ARMv8 `//go:noescape` 9-kernel parity (`arm64 && !purego`, `0 unsafe`, `ADR-0018`) |
| `arith_purego.go` | Pure-Go `math/bits` versions of the 9 vector kernels (`(!amd64 && !arm64) \|\| purego`) |
| `doc.go` | Package documentation |

---

## Integration Points

### Called From

Production files outside `internal/bigfft` importing it:

- `internal/fibonacci/fft.go` -- `smartMultiply`/`smartSquare`, `executeTakahashi*StepFFT`, `executeTakahashiStepNTT` / `executeTakahashiFinalStepNTT` (`SqrNTTTo`, `MulNTTFinalTo`, `NTTThresholdWords`, `DiscardBumpAllocator`, `PurgeLargeWordPools`), `executeDoublingStepFFT`, lazy `warmFFTPoolsForOperandBits`
- `internal/fibonacci/fastdoubling.go` -- holds `*bigfft.BumpAllocator` on `CalculationState`; `EstimateTransformBumpCapacity`, `ReserveLargeWordCap`, `ReleaseBumpAllocator`, `DiscardBumpAllocator`, `PurgeLargeWordPools`
- `internal/fibonacci/strategy.go` -- `FFTOnlyStrategy.Multiply`/`Square` → `bigfft.MulTo`/`SqrTo`
- `internal/fibonacci/options.go` -- `configureFFTCache` → `DefaultTransformCacheConfig` / `SetTransformCacheConfig`
- `internal/fibonacci/matrix_ops.go` & `internal/fibonacci/matrix_types.go` -- `localFFTCache` (`TransformCachedWithBump`, `PolyFromIntPooled`, `GetFFTParams`, `ValueSize`) and pooled `*bigfft.BumpAllocator` (`PERF-10`, `ADR-0016`)
- `internal/fibonacci/scientific.go` -- `FormatScientific` / `AppendScientificWords` relay to `internal/bigfft/scientific.go`
- `internal/calibration/microbench.go` -- `bigfft.Mul` in the micro-benchmark

### Configuration

| Threshold / Option | Default | Scope & Effect |
|--------------------|---------|----------------|
| `fibonacci.Options.FFTThreshold` | **220,000 bits** (`PERF-14`, 110,000 on 32-bit) | Bit-length gate: on `"fast"` selects `executeTakahashi*StepFFT` (`FK.BitLen() > t`), on `"matrix"` selects `localFFTCache`/`bigfft.MulTo`, on `"fft"` ignored. See [FFT.md § FFT Routing](FFT.md#fft-routing) |
| `defaultFFTThresholdWords` (`fft.go`) | **1800 words** (~115 Kbits on 64-bit / 57.6 Kbits on 32-bit) | Package-internal outer word gate for `Mul`/`MulTo`/`Sqr`/`SqrTo` (`FFTThresholdWords()` / `SetFFTThreshold`) |
| `defaultFermatRecursiveFFTThreshold` / `defaultFermatRecursiveFFTSqrThreshold` (`fermat.go`) | **704 words** (recalibrated post-`ADR-0016 D3`) | Independent inner Fermat residue size at which `fermat.Mul`/`Sqr` recurse into bump-hosted negacyclic FFT (`getFermatRecursiveFFTThreshold()`) |
| `defaultNTTThresholdWords` (`ntt_3p64.go`) | **192M words** (`192 << 20`, ~1.50 GiB, `~F(17.7B)`, `ADR-0017`) | Product word length at which doubling steps and `fftmulTo`/`fftsqrTo` switch from Fermat FFT to the 3-prime 64-bit 5-smooth 4-step NTT (`NTTThresholdWords()` / `SetNTTThresholdWords`) |
| `compactNTTMemoryThreshold` (`fibonacci/fft.go`) | **48 GiB** (`48 << 30`, `ADR-0017 D3`) | When `0 < --memory-limit < 48 GiB`, switches the final giant NTT multiply from Direct mode to Compact 1-level Karatsuba `N/2` mode |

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
