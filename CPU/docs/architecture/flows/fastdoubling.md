# Fast Doubling Pipeline

Execution path of `Runner.Calculate` with `AlgorithmFast` (`internal/fib/runner.go`, `fast.go`, `fast_combine.go`, `fast_state.go`, `progress.go`).

```mermaid
flowchart TD
    A["Runner.Calculate(ctx, n, opts, onProgress)"] --> B["Entry guards: opts.Validate() -> checkCalculateBudget (CanCalculate) -> ctx.Err()"]
    B --> C{"trySmallSequence: n <= 93 (fib) or <= 92 (lucas/pair)?"}
    C -- "yes" --> D["Pure uint64 loop -> onProgress(1.0) -> Result{Fib, Lucas}"]
    C -- "no" --> E["GCController.WithGC -> calculateFast: advanceUint64Prefix (up to k <= 92)"]
    E --> F["reserveLargeCapForN(n) -> acquireFastState(n) (~2.66x 5-slot Arena for n > 1000) -> init Takahashi (a = F(k), c = F(k-1), signMinus)"]
    F --> G{"Loop bit i = startBit .. 0: i == 0 (final bit)?"}
    G -- "no (interior bit)" --> H["executeFastStep (2 squarings a^2, c^2): Tier 1 Engine.Sqr | Tier 2 FermatPlan Forward+SqrInverseInPlace (Parallel2 in (1M, 4M] bits) | Tier 3 executeFastStepNTT (discard bump, PurgeLargePools, GC, FreeOSMemory, 2x SqrNTT)"]
    H --> I["takahashiCombineOdd / takahashiCombineEven (2-pass parallel >= 65536 limbs) -> reportStepProgress (4^-i curve)"]
    I --> G
    G -- "yes (final bit)" --> J{"opts.Sequence == pair?"}
    J -- "yes (pair)" --> P1{"useFFT && targetLimbs >= 192 << 20 (192 Mi limbs)?"}
    P1 -- "no" --> P2["Pre-allocate sa, sc (cap 2*len(a)+2) outside arena -> 2 squarings (Tier 1 Engine.Sqr or Tier 2 FermatPlan)"]
    P1 -- "yes" --> P3["Clone a, c -> releaseArenaBeforeGiantFinal -> pre-allocate sa, sc -> 2x Engine.SqrNTT (freeX at Prime 3)"]
    P2 --> P4["takahashiCombinePairFinal (single fused linear pass) -> Result{Fib, Lucas}"]
    P3 --> P4
    J -- "no (fib or lucas)" --> S1{"useFFT && targetLimbs >= 192 << 20 (192 Mi limbs)?"}
    S1 -- "no" --> S2["1 product/squaring into dst=nil outside arena (Tier 1 Engine.Mul/Sqr or Tier 2 FermatPlan MulInverseInPlace/SqrInverseInPlace) + O(N) final +/-1, +/-2 adjustment"]
    S1 -- "yes" --> S3["Build operands outside arena -> releaseArenaBeforeGiantFinal -> even lucas: 1x Engine.SqrNTT; fib or odd lucas: 1x Engine.MulNTTFinal (Direct or Compact if 0 < limit < 48 GiB, freeX/freeY)"]
    S2 --> M["reportStepProgress(1.0) -> finalizeFastStateReleaseTo (pool <= 50M bits / <= 50M limbs, fastCache <= 4M limbs) -> return Result"]
    S3 --> M
    P4 --> M
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7A](../../ARCH.md#7a-fast-doubling-runner) · Algorithm specification: [`FAST_DOUBLING.md`](../../algorithms/FAST_DOUBLING.md).
