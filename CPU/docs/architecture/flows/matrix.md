# Matrix Exponentiation Pipeline

Binary exponentiation of $Q^{n-1}$ inside `internal/fib/matrix.go`, `matrix_ops.go`, `matrix_state.go`, and `signed_nat.go`.

```mermaid
flowchart TD
    A["Runner.Calculate(ctx, n, opts, onProgress) [AlgorithmMatrix]"] --> B["Entry guards (Validate -> CanCalculate -> ctx.Err) -> trySmallSequence (n <= 93 fib / <= 92 lucas,pair) -> GCController.WithGC"]
    B --> C["reserveLargeCapForN(n) -> acquireMatrixState() (signedNat res=I, p=Q; compactNTT = 0 < limit < 48 GiB)"]
    C --> D["Loop bit i = 0 .. bits.Len64(n-1)-1 (LSB -> MSB)"]
    D --> E{"bit i of n-1 set?"}
    E -- "no" --> SQ{"!isLast?"}
    E -- "yes: first set bit" --> F1["O(1) swap res, p = p, res (resInitialized = true)"]
    F1 --> F1Q{"!isLast?"}
    F1Q -- "yes" --> F1S["squareFibPower(dest=p, src=res) — squares res into p"]
    F1S --> PR
    F1Q -- "no" --> L
    E -- "yes: isLast && Sequence == fib" --> F2["multiplyFinalMatrixEntry: 2 products (res.a*p.a + res.b*p.c) -> top-left res.a only"]
    F2 --> L
    E -- "yes: interior bit (or isLast && lucas/pair)" --> G{"isFibSymMatrix (b == c && a - d == b)?"}
    G -- "yes" --> H["multiplyMatrixFibSymmetric: 3 products (a1*a2, b1*b2, d1*d2); Tier 2 uses FermatPlan + LocalFFTCache ([14] inline); Tier 3 uses executeMatrixNTTProducts (MulNTTFinal)"]
    G -- "no" --> I["maxBitLen > StrassenThreshold (1024/2048): Strassen-Winograd (6-7 muls) else 8-mul 2x2 (same Tier 1 / Tier 2+LocalFFTCache / Tier 3 dispatch)"]
    H --> SW["Swap res, tempMatrix = tempMatrix, res"]
    I --> SW
    SW --> SQ
    SQ -- "yes" --> K["squareFibPower (knownFibDet = -1 at i=0 else +1): 2 squarings (b^2, d^2) via Tier 1 Engine.Sqr, Tier 2 FermatPlan+Bump (no LocalFFTCache), or Tier 3 SqrNTT -> swap p, tempMatrix"]
    K --> PR["reportStepProgress(numBits-1-i, numBits)"]
    PR --> D
    SQ -- "no" --> L["Final derivation: fib -> res.a; lucas/pair -> L(n) = F(n) + 2*F(n-1) via buildFinalEvenOperand(res.a, res.b) -> releaseMatrixState"]
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7B](../../ARCH.md#7b-matrix-exponentiation-runner) · Algorithm specification: [`MATRIX.md`](../../algorithms/MATRIX.md).
