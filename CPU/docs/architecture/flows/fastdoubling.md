# Fast Doubling Pipeline

Execution path of `Runner.Calculate` with `AlgorithmFast` (`internal/fib/fast.go`).

```mermaid
flowchart TD
    A["Runner.Calculate(ctx, n, opts, onProgress)"] --> B["opts.Validate() -> CanCalculate -> ctx.Err()"]
    B --> C{"n <= 93 (fib) or <= 92 (lucas/pair)?"}
    C -- yes --> D["Pure uint64 loop -> Result{Fib, Lucas}"]
    C -- no --> E["GCController.WithGC + acquireFastState (~2.66x Arena)"]
    E --> F["advanceUint64Prefix -> init Takahashi (a, c)"]
    F --> G{"i == 0 (final bit)?"}
    G -- no --> H["2 squarings (a^2, c^2) via Engine.Sqr<br/>(Karatsuba | Fermat FFT | SqrNTT)"]
    H --> I["takahashiCombine (2-pass parallel >= 65536 limbs)"]
    I --> G
    G -- yes --> J{"combined limbs >= NTTThresholdLimbs?"}
    J -- no --> K["Pre-allocate sa, sc (cap 2*len(a)+2) outside arena<br/>Engine.Mul / Sqr + takahashiCombinePairFinal"]
    J -- yes --> L["releaseArenaBeforeGiantFinal<br/>Engine.MulNTTFinal (Direct or Compact, freeX/freeY at Prime 3)"]
    K --> M["finalizeFastStateReleaseTo -> return Result"]
    L --> M
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7A](../../ARCH.md#7a-fast-doubling-runner).
