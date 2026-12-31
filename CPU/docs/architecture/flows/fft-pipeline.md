# Three-Tier Arithmetic Pipeline (`internal/arith`)

Dispatch across Tier 1 (Schoolbook / Karatsuba), Tier 2 (Recursive Fermat FFT), and Tier 3 (3-Prime 64-bit 5-Smooth 4-Step NTT) inside `*arith.Engine` (`internal/arith/engine.go`, `karatsuba.go`, `fft.go`, `fft_core.go`, `fft_plan.go`, `fft_poly.go`, `fermat.go`, `ntt_3p64.go`, `ntt_4step.go`).

```mermaid
flowchart TD
    A["Engine.Mul / Engine.Sqr(ctx, dst, x, y, opts) — MulFFT/SqrFFT bypass Tier 1 and still auto-escalate to Tier 3"] --> B["checkEntry(ctx) (ErrEngineClosed / ctx.Err) -> Trim inputs; on zero invoke FreeX/FreeY & return dst[:0]; detach aliased dst"]
    B --> C{"ForceNTT or combined limbs >= NTTThresholdLimbs (192 << 20 = 192 Mi limbs = 1,536 MiB)?"}
    C -- "yes (Tier 3)" --> D["3-Prime 64-bit 5-Smooth 4-Step Bailey NTT (nttPlanCache: 18 entries / 64 MiB; P1 Goldilocks 2^64-2^32+1, P2 Solinas 2^64-2^40+1, P3 Montgomery 2^64-241*2^32+1; 20 amd64 BMI2/ADX / 20 arm64 / pure-Go kernels)"]
    D --> D1["MulNTTFinal: Direct or Compact Karatsuba N/2 (compact=true) | SqrNTT: always Direct; freeX/freeY at Prime 3 -> 2-pass parallel 192-bit Garner CRT -> nttMaybeGC (>16 Mi limbs GC, >=64 Mi limbs FreeOSMemory)"]
    C -- "no" --> E{"ForceFFT or (Mul: x.BitLen > thresh && y.BitLen > thresh; Sqr: x.BitLen > thresh) [default 220,000 bits]?"}
    E -- "yes (Tier 2: < 192 << 20 limbs)" --> F["fftmulTo / fftsqrTo over Z/(2^(n*64)+1): polyFromNatPooled + AcquireBump + radix-2/4 parallel Fourier -> pointwise recursive negacyclic FFT (> 704 limbs, cyclic fallback) or Tier 1 leaf -> invTransform + intTo(dst)"]
    E -- "no (Tier 1)" --> G["mulTier1 / sqrTier1: Mul = basicMul (< 40 limbs) / tiled Karatsuba (>= 40); Sqr = basicMul (< 12) / basicSqr (12..80) / karatsubaSqr (> 80) — 11 amd64 (addMulVVWBMI2) / 10 arm64 / pure-Go kernels"]
```

> **Caller-driven Tier 2 API (`internal/arith/fft_plan.go`)**: `internal/fib` bypasses `Engine.Mul`/`Sqr` during Tier 2 interior steps by creating an explicit `FermatPlan` (`Engine.NewFermatPlan(targetLimbs)`) paired with a scoped `*Bump` (`Forward`, `SqrInverseInPlace`, `MulInverse`, `MulInverseInPlace`) and, for matrix multiplications, a stack-bounded `LocalFFTCache` (`[14]` inline entries + overflow slice).

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7C](../../ARCH.md#7c-three-tier-arithmetic-engine-internalarith) · Algorithm specifications: [`BIGFFT.md`](../../algorithms/BIGFFT.md) · [`FFT.md`](../../algorithms/FFT.md).
