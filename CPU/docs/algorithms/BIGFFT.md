# `internal/arith`: Three-Tier Arithmetic Internals

> **Filename note**: This document retains its historical `BIGFFT.md` filename for inbound link continuity from pre-[ADR-0019](../adr/0019-native-uint64-stateless-rewrite.md) `internal/bigfft`, and documents the v6.0.0 `internal/arith` three-tier native `[]uint64` arithmetic engine.
> **Complexity**: Tier 1 Schoolbook / `basicSqr` / subtractive Karatsuba (`<= 220,000` bits) → Tier 2 recursive Schönhage–Strassen Fermat FFT (combined limbs `< 192 << 20`; recursive negacyclic FFT above `704` limbs, $O(n \log n \log \log n)$) → Tier 3 3-prime 64-bit `5-smooth` 4-step Bailey NTT (combined limbs `>= 192 << 20` = `201,326,592` limbs = `1,536 MiB`, Direct & Compact Karatsuba `N/2` modes) ([FFT.md § Complexity Analysis](FFT.md#complexity-analysis))
> **Provenance**: Tier 2 Fermat FFT core derived from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause); Tier 1, Tier 3 NTT, `Engine`, `FermatPlan`, `LocalFFTCache`, `Bump`, and NTT assembly kernels are Apache-2.0 — see [§ Provenance](#provenance)
> **See also**: [FFT.md § FFT Routing](FFT.md#fft-routing), [FFT Pipeline Flow](../architecture/flows/fft-pipeline.md), [ARCH.md §7C](../ARCH.md#7c-three-tier-arithmetic-engine-internalarith)

## Overview

`internal/arith` is a pure leaf package (zero internal imports, zero `math/big`, zero `unsafe`, zero `//go:linkname`, zero `func init()`, and zero package-level mutable or concurrent state). All operands and results use **`type Nat []uint64`** in little-endian 64-bit limbs (`limbBits = 64` uniformly across 32-bit and 64-bit targets; canonical zero has `len(x) == 0`; allocation ceiling `maxAllocLimbs = math.MaxInt / 8`).

All execution resources live inside an instance-scoped `*arith.Engine` constructed via `NewEngine(EngineConfig)`:

- **Normalized configuration (`EngineConfig`)**: zero values select defaults (`Workers = max(1, runtime.GOMAXPROCS(0))`, `FFTThresholdBits = 220_000`, `FermatRecThreshold = 704`, `NTTThresholdLimbs = 192 << 20`, `NTTPlanCacheMaxBytes = 64 << 20`); negative values normalize to `ThresholdDisabled = -1` to disable the corresponding tier or cache.
- **Pre-resolved kernel tables (`arithOps`, `nttOps`)**: resolved once in `NewEngine`, honoring `EngineConfig.ForcePureGo` and runtime `cpu.X86.HasBMI2 && cpu.X86.HasADX` detection on `amd64`.
- **Lock-free worker budget**: `workersInUse atomic.Int64` bounds helper goroutines to `Workers - 1` slots alongside the caller (`TryAcquireWorker` / `ReleaseWorker`, `Parallel2`, `Parallel3`, `ParallelFor`).
- **Dynamic FFT recursion depth**: `maxParallelFFTDepth = max(3, bitLenPositive(Workers - 1))` computed in `NewEngine` (`engine.go`).
- **Binary-search `scratchPools` (`pools.go`)**: pure `int` binary search (`bucketIndex`) over:
  - `wordSizes` (`10` buckets, `64 .. 16 << 20` limbs, 4× progression), pre-warmable via `WarmForProductLimbs` (`<= 16 << 20` limbs only);
  - `largeWordSizes` (`20` buckets, `20 << 20 .. 512 << 20` limbs, enabled only when `bits.UintSize == 64`; scoped capacity hint via `ReserveLargeCap`, drained via `PurgeLargePools`);
  - `fermatSizes` (`9` buckets, `32 .. 2 << 20` limbs), `sliceSizes` (`16` buckets, `8 .. 262,144` headers), and `bumpTierCaps` (`4` buckets: `4,096`, `65,536`, `1,048,576`, `16,777,216` limbs).
- **Bounded LRU NTT plan cache (`nttPlanCache`)**: caches `nttTriplePlan` twiddle arenas up to `DefaultNTTPlanCacheBytes = 64 << 20` (`64 MiB`) and `nttPlanCacheMaxEntries = 18` entries (`-1` disables caching).

## Provenance

Tier 2 Fermat FFT derives from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause, commit `24d4a6f8daec`, 2023-01-29) [[12]](../REFERENCES.md#ref-12). The upstream license is preserved verbatim in [`internal/arith/LICENSE`](../../internal/arith/LICENSE) and reproduced in [`NOTICE`](../../NOTICE). Six files carry explicit BSD-3-Clause derivation headers:

| File | Upstream origin | Main changes in `internal/arith` |
|---|---|---|
| `doc.go` | Package documentation | Native `[]uint64` `Nat` and `*arith.Engine` provenance |
| `fermat.go` | `fermat.go` | Native `[]uint64` residues mod $2^{64n}+1$, `Engine`-scoped Tier 1 leaf fallback, `int` shift counts, error-returning recursive negacyclic FFT (`n > 704` limbs) + cyclic fallback (`fermatCyclicMulTo`/`fermatCyclicSqrTo`) |
| `fft.go` | `fft.go` | Native `Nat`, `fftSizeThreshold[15] = 900 << 20` bits, `valueSize`, `Engine.MulFFT`/`SqrFFT`, no `math/big`, no `recover()` |
| `fft_core.go` | `fft.go` (`fourier`, `fftmul`) | `*arith.Engine` + `*Bump` execution (`fourierWithBumpCancel`, `fftmulTo`, `fftsqrTo`), Tier 3 NTT handoff (`nttShouldActivate`) |
| `fft_poly.go` | `fft.go` (`poly`, `polValues`) | Exported `PolValues` (`Release`, `Clone`, `readOnly` guard), parallel `prepareTransformInput`/`normalizeInvTransform`/`intToParallel`, work-stealing `runPointwise{Mul,Sqr}Slices` with per-worker dedicated `Bump` |
| `fft_recursion.go` | `fft.go` (`fourier` recursion) | Radix-4 base leaf (`fourierBase2`), work-stealing `parallelSteal` butterfly reconstruction (`minDeepParallelWords = 4096`, `reconstructionMinParallelWords = 1 << 16`), worker-only panic forwarding |

All other Go and NTT assembly files — including `engine.go` (`maxParallelFFTDepth`, `bindCancelToken` via `context.AfterFunc`), `fft_plan.go` (`FermatPlan`, `LocalFFTCache`), `bump.go` (three-index `[lo:hi:hi]` bump slicing), `pools.go`, `karatsuba.go`, `nat.go`, `errors.go`, `ntt_*.go`, and `ntt_{amd64,arm64}.s` — are original Apache-2.0 implementations. Per [`NOTICE`](../../NOTICE), `arith_{amd64,arm64}.s`, `kernels_{amd64,arm64,purego}.go`, and `arith_ref.go` are not derived from `bigfft`, but follow the vector-kernel semantics of Go's `math/big/arith.go` (BSD-3-Clause for portions followed) [[13]](../REFERENCES.md#ref-13).

## Public API

```go
type Nat []uint64

// Engine lifecycle, configuration & pool controls
func NewEngine(cfg EngineConfig) *Engine
func (e *Engine) Close() error
func (e *Engine) Workers() int
func (e *Engine) NTTThresholdLimbs() int
func (e *Engine) WarmForProductLimbs(productLimbs int)
func (e *Engine) ReserveLargeCap(productLimbs int) func()
func (e *Engine) PurgeLargePools()

// Three-tier multiplication & squaring entry points
func (e *Engine) Mul(ctx context.Context, dst, x, y Nat, opts MulOpts) (Nat, error)
func (e *Engine) Sqr(ctx context.Context, dst, x Nat, opts MulOpts) (Nat, error)
func (e *Engine) MulFFT(ctx context.Context, dst, x, y Nat) (Nat, error)
func (e *Engine) SqrFFT(ctx context.Context, dst, x Nat) (Nat, error)
func (e *Engine) MulNTTFinal(ctx context.Context, dst, x, y Nat, freeX, freeY func(), compact bool) (Nat, error)
func (e *Engine) SqrNTT(ctx context.Context, dst, x Nat, freeX func()) (Nat, error)

// Caller-driven Fermat FFT plans, local cache & scoped bump allocation
func (e *Engine) NewFermatPlan(targetLimbs int) (FermatPlan, error)
func (p FermatPlan) Forward(ctx context.Context, x Nat, bump *Bump) (*PolValues, error)
func (p FermatPlan) SqrInverseInPlace(ctx context.Context, dst Nat, pv *PolValues, bump *Bump) (Nat, error)
func (p FermatPlan) MulInverse(ctx context.Context, dst Nat, a, b *PolValues, bump *Bump) (Nat, error)
func (p FermatPlan) MulInverseInPlace(ctx context.Context, dst Nat, a, b *PolValues, bump *Bump) (Nat, error)

func NewLocalFFTCache(plan FermatPlan, bump *Bump) LocalFFTCache
func (c *LocalFFTCache) Get(ctx context.Context, x Nat) (*PolValues, error)
func (c *LocalFFTCache) Release()

func (e *Engine) AcquireBump(capLimbs int) *Bump
func EstimateTransformBumpCapacity(targetLimbs int) int
```

### Entry-Point Contracts

- **Aliasing & capacity preservation**: every entry point checks `aliases(dst, x)` / `aliases(dst, y)` via end-pointer comparison (`&a[:cap(a)][cap(a)-1]`) without `unsafe`, detaching `dst` on overlap and preserving `cap(dst)` on zero results via `dst[:0]`.
- **Operand release callbacks**: `MulOpts.FreeX` / `FreeY` (and `freeX` / `freeY` on `MulNTTFinal` / `SqrNTT`) are invoked at most once.
- **Error & panic discipline**: sequential entry points validate `checkEntry(ctx)` and return sentinel errors (`ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded`) with zero `defer recover()`. Spawned helper goroutines (`Parallel2`, `Parallel3`, `ParallelFor`, `parallelSteal`, `fourierAsyncWorker`) capture panics solely to re-panic cleanly on the caller goroutine after joining.

## Three-Tier Pipeline & Assembly Kernels

1. **Tier 1 (`karatsuba.go`, `arith_{ref.go,amd64.s,arm64.s}`, `kernels_*.go`)**:
   - **Multiplication (`mulTier1`)**: schoolbook `basicMul` for `ny < 40` (`karatsubaThreshold = 40`, where `ny = min(len(x), len(y))`); tiled subtractive Karatsuba (`karatsubaTile` / `karatsubaMul` using unsigned `SubAbs` + sign flags) for `ny >= 40` over flat `4*ny + 256` pooled scratch [[3]](../REFERENCES.md#ref-3).
   - **Squaring (`sqrTier1`)**: `basicMul(z, x, x)` for `n < 12` (`basicSqrThreshold = 12`); dedicated `basicSqr` (upper-triangle cross products shifted by `1` + diagonal `bits.Mul64` squares over a stack `[160]uint64` buffer) for **`12 <= n <= 80`** (`karatsubaSqrThreshold = 80`); recursive `sqrTier1Into` / `karatsubaSqr` over `4*n + 256` scratch for `n > 80`.
   - **Kernels**: **11** `amd64` kernels (including 8× unrolled `addMulVVWBMI2` with `MULXQ`/`ADCXQ`/`ADOXQ`) or **10** `arm64` kernels (`mulAddVWW`, preserving `R18`/`R28`), plus always-compiled pure-Go `arith_ref.go` (`10` kernels).

2. **Tier 2 (`fermat.go`, `fft*.go`, `bump.go`)**:
   - Schönhage–Strassen FFT over $\mathbb{Z}/(2^{64n}+1)$ [[1]](../REFERENCES.md#ref-1) using `fermat` slices of length $n + 1$ limbs (top limb $\in \{0, 1\}$ after `norm()`).
   - Above `DefaultFermatRecLimbs = 704` limbs, pointwise residue products recurse via bump-hosted negacyclic FFT (`selectNegacyclicFFTParams`, `fermatNegacyclic{Mul,Sqr}InBump`), falling back to cyclic Fermat FFT (`fermatCyclic{Mul,Sqr}To`) when alignment preconditions do not hold.
   - `Bump` (`bump.go`) provides $O(1)$ three-index `[lo:hi:hi]` scratch allocation with `save`/`restore`, `Reset`, `Release`, and `Discard`.
   - `FermatPlan` and `LocalFFTCache` (`fft_plan.go`) enable transform reuse within a single operation; `LocalFFTCache` stores up to `14` entries inline on the stack with a dynamic `overflow` slice fallback, fast-path pointer matching (`e.ptr == ptr`), and `readOnly` views rejected by `SqrInverseInPlace` / `MulInverseInPlace`.

3. **Tier 3 (`ntt_*.go`, `ntt_{amd64,arm64}.s`)**:
   - 3-prime 64-bit RNS with `5-smooth` lengths $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$, $k \in [10, 32]$) and strip-mined L2-fused 4-step Bailey transforms (`nttColStripWidth = 16`, `nttTilePad = 8`) [[4]](../REFERENCES.md#ref-4), [[16]](../REFERENCES.md#ref-16):
     - $P_1 = 2^{64} - 2^{32} + 1 = \text{0xffffffff00000001}$ (Goldilocks, $g_1 = 7$, $v_2 = 32$)
     - $P_2 = 2^{64} - 2^{40} + 1 = \text{0xffffff0000000001}$ (Solinas, $g_2 = 19$, $v_2 = 40$)
     - $P_3 = 2^{64} - 241 \cdot 2^{32} + 1 = \text{0xffffff0f00000001}$ ($g_3 = 7$, $v_2 = 32$, Montgomery domain with $R = 2^{64}$, $N' = -P_3^{-1} \bmod 2^{64} = \text{0xffffff0effffffff}$, $R^2 \bmod P_3 = \text{0x00d593eeffff1d20}$) [[17]](../REFERENCES.md#ref-17)
   - **20** `amd64` BMI2/ADX kernels (`0` AVX-512 `zmm`) and **20** `arm64` kernels (6 pointwise, 6 small radix-4, 6 general radix-4, 2 Garner CRT), with pure-Go radix-2/3/5 stages and full `ntt_ref.go` fallback.
   - Direct `[]uint64` 2-pass parallel 192-bit Garner CRT (`nttGarnerChunkWords = 65,536`: chunk-local carry + sequential inter-chunk propagation) [[18]](../REFERENCES.md#ref-18), Direct & Compact Karatsuba `N/2` (`mulNTTCompactTo`), early operand release at Prime 3, and 3-tier `nttMaybeGC` (`<= 16 << 20` limbs pooled / `0` GC, `(16 << 20, 64 << 20)` `runtime.GC()`, `>= 64 << 20` `debug.FreeOSMemory()`).
   - **Formal verification**: modular reduction, Montgomery arithmetic (`ntt_primes.go`), and 192-bit Garner CRT + carry propagation (`ntt_ref.go`, `ntt_3p64.go`) are formally verified in Z3 `QF_BV` (`formal/smt/ntt_arith.smt2`, `formal/smt/garner_192.smt2`, AST-locked by `formal/smt/gen_smt.go`).
