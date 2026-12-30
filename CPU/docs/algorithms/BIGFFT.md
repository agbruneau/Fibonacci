# `internal/arith`: Three-Tier Arithmetic Internals

> **Scope**: Implementation architecture of `internal/arith`
> **Complexity**: Tier 1 Schoolbook / `basicSqr` / symmetric Karatsuba (`<= 220,000` bits) → Tier 2 recursive Schönhage–Strassen Fermat FFT (`<= 192M` limbs; recursive negacyclic FFT above `704` limbs, $O(n \log n \log \log n)$) → Tier 3 3-prime 64-bit 5-smooth 4-step NTT (`> 192M` limbs, Direct & Compact Karatsuba `N/2` modes) ([FFT.md § Complexity Analysis](FFT.md#complexity-analysis))
> **Provenance**: Tier 2 Fermat FFT core derived from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause); Tier 1, Tier 3 NTT, `Engine`, `Bump`, and assembly kernels are Apache-2.0 — see [§ Provenance](#provenance)
> **See also**: [FFT.md § FFT Routing](FFT.md#fft-routing)

## Overview

`internal/arith` is a pure leaf package (zero internal imports, zero `math/big`, zero `unsafe`, zero `//go:linkname`, zero package-level mutable state). All operands and results use **`type Nat []uint64`** in little-endian 64-bit limbs (`limbBits = 64` across 32-bit and 64-bit targets).

Execution resources live inside `*arith.Engine` (`NewEngine(EngineConfig)`):
- Pre-resolved kernel dispatch tables (`arithOps`, `nttOps`), honoring `EngineConfig.ForcePureGo`.
- Lock-free worker budget (`workersInUse atomic.Int64`, `TryAcquireWorker` / `ReleaseWorker`, `Parallel2`, `Parallel3`, `ParallelFor`).
- Binary-search `scratchPools` (`bucketIndex`, 64-bit `largeWordSizes` `20M..512M` limbs, `ReserveLargeCap`, `PurgeLargePools`).
- Bounded LRU NTT plan cache (`nttPlanCache`, default `64 MiB` / `18` entries).

## Provenance

Tier 2 Fermat FFT derives from [`github.com/remyoudompheng/bigfft`](https://github.com/remyoudompheng/bigfft) (BSD-3-Clause, commit `24d4a6f8daec`, 2023-01-29). The upstream license is preserved verbatim in [`internal/arith/LICENSE`](../../internal/arith/LICENSE) and reproduced in [`NOTICE`](../../NOTICE). Six files carry explicit BSD-3-Clause derivation headers:

| File | Upstream origin | Main changes in `internal/arith` |
|---|---|---|
| `doc.go` | Package documentation | Native `[]uint64` `Nat` and `*arith.Engine` provenance |
| `fermat.go` | `fermat.go` | Native `[]uint64`, `Engine`-scoped Tier 1 fallback, `int` shift counts, error-returning recursive negacyclic FFT (`> 704` limbs) |
| `fft.go` | `fft.go` | Native `Nat` operands, `Engine.MulFFT`/`SqrFFT`, `fftSizeThreshold[15] = 900<<20`, no `math/big`, no `recover()` |
| `fft_core.go` | `fft.go` (`fourier`, `fftmul`) | `*arith.Engine` + `*Bump` execution, `fftmulTo` / `fftsqrTo`, NTT handoff (`nttShouldActivate`) |
| `fft_poly.go` | `fft.go` (`poly`, `polValues`) | Three-index `[lo:hi:hi]` bump slicing, `FermatPlan`, `LocalFFTCache` stack `[14]` with `readOnly` protection |
| `fft_recursion.go` | `fft.go` (`fourier` recursion) | Dynamic parallel depth `max(3, bitLenPositive(Workers-1))`, lock-free work stealing, `context.AfterFunc` cancellation |

## Public API

```go
type Nat []uint64

func NewEngine(cfg EngineConfig) *Engine
func (e *Engine) Close() error
func (e *Engine) Mul(ctx context.Context, dst, x, y Nat, opts MulOpts) (Nat, error)
func (e *Engine) Sqr(ctx context.Context, dst, x Nat, opts MulOpts) (Nat, error)
func (e *Engine) MulFFT(ctx context.Context, dst, x, y Nat) (Nat, error)
func (e *Engine) SqrFFT(ctx context.Context, dst, x Nat) (Nat, error)
func (e *Engine) MulNTTFinal(ctx context.Context, dst, x, y Nat, opts MulOpts) (Nat, error)
func (e *Engine) SqrNTT(ctx context.Context, dst, x Nat, freeX func()) (Nat, error)
func (e *Engine) NewFermatPlan(targetLimbs int, bump *Bump) (*FermatPlan, error)
func (e *Engine) AcquireBump(capLimbs int) *Bump
```

All entry points check `aliases(dst, x)` / `aliases(dst, y)` via end-pointer comparison, preserve `cap(dst)` on zero results via `dst[:0]`, and invoke `FreeX` / `FreeY` at most once. Sequential entry points return sentinel errors (`ErrEngineClosed`, `ErrInvalidFFTParams`, `ErrShapeMismatch`, `ErrNTTLimitExceeded`) without `defer recover()`.

## Three-Tier Pipeline & Assembly Kernels

1. **Tier 1 (`karatsuba.go`, `arith_{ref.go,amd64.s,arm64.s}`)**: Schoolbook (`basicMul`, `basicSqr` below `12` limbs) and symmetric non-signed Karatsuba (`karatsubaThreshold = 40`, `karatsubaSqrThreshold = 80`) over flat `4*n + 256` scratch. Uses `11` `amd64` kernels (including `addMulVVWBMI2` with 8× `MULXQ`/`ADCXQ`/`ADOXQ`) or `10` `arm64` kernels (`mulAddVWW`, preserving `R18`/`R28`).
2. **Tier 2 (`fermat.go`, `fft*.go`, `bump.go`)**: Fermat FFT over $\mathbb{Z}/(2^{n'}+1)$ with recursive negacyclic FFT above `DefaultFermatRecLimbs = 704`, scoped `Bump` allocator, and stack-allocated `LocalFFTCache` (`[14]`).
3. **Tier 3 (`ntt_*.go`, `ntt_{amd64,arm64}.s`)**: 3-prime 64-bit `5-smooth` 4-step Bailey NTT ($P_1 = 2^{64}-2^{32}+1$, $P_2 = 2^{64}-2^{40}+1$, $P_3 = 2^{64}-241\cdot 2^{32}+1$) with **20** `amd64` BMI2/ADX & `arm64` kernels (`0 zmm`), direct `[]uint64` 2-pass parallel Garner 192-bit CRT, early operand release at Prime 3, and 3-tier `nttMaybeGC` (`<= 16M` pooled, `(16M, 64M)` `runtime.GC()`, `>= 64M` `debug.FreeOSMemory()`).
