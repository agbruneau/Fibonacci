# Three-Tier Arithmetic Pipeline (`internal/arith`)

Dispatch across Tier 1 (Karatsuba), Tier 2 (Fermat FFT), and Tier 3 (3-Prime 64-bit 5-Smooth NTT) inside `*arith.Engine`.

```mermaid
flowchart TD
    A["Engine.Mul / Engine.Sqr(ctx, dst, x, y, opts)"] --> B["Trim inputs; handle zero preserving cap(dst); detach aliased dst"]
    B --> C{"ForceNTT or combined limbs >= NTTThresholdLimbs (192M)?"}
    C -- yes --> D["Tier 3: 3-Prime 64-bit 5-Smooth 4-Step NTT<br/>P1 Goldilocks, P2 Solinas, P3 Montgomery<br/>Direct or Compact Karatsuba N/2 -> 2-pass parallel Garner CRT -> nttMaybeGC"]
    C -- no --> E{"ForceFFT or BitLen > FFTThresholdBits (220k)?"}
    E -- yes --> F["Tier 2: Recursive Fermat FFT over Z/(2^n'+1)<br/>AcquireBump + FermatPlan / LocalFFTCache<br/>Recursive negacyclic FFT > 704 limbs -> IntTo(dst)"]
    E -- no --> G["Tier 1: Schoolbook (<12/40 limbs) & Symmetric Karatsuba (40/80)<br/>11 amd64 (addMulVVWBMI2) / 10 arm64 / pure-Go kernels"]
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7C](../../ARCH.md#7c-three-tier-arithmetic-engine-internalarith).
