# Matrix Exponentiation Pipeline

Binary exponentiation of $Q^{n-1}$ inside `internal/fib/matrix.go`, `matrix_ops.go`, and `signed_nat.go`.

```mermaid
flowchart TD
    A["Runner.Calculate(..., AlgorithmMatrix)"] --> B["acquireMatrixState() -> signedNat matrices res=I, p=Q"]
    B --> C["Loop bit i = 0 .. bits.Len64(n-1)-1"]
    C --> D{"bit i of n-1 set?"}
    D -- "first set bit" --> E["O(1) swap res, p = p, res"]
    D -- "final bit" --> F["Compute top row / entry (copy dest.c safely, 0 aliasing)"]
    D -- "interior bit" --> G{"FibSym (b==c and a-d==b)?"}
    G -- yes --> H["3 products (a1*a2, b1*b2, d1*d2) + LocalFFTCache"]
    G -- no --> I["Strassen-Winograd (> StrassenThreshold) or 8-mul 2x2"]
    E --> J{"More bits?"}
    H --> J
    I --> J
    J -- yes --> K["Square p: 2 squarings (knownFibDet) or 3/4 ops + LocalFFTCache"]
    K --> C
    J -- no --> L["Final Lucas derivation if lucas/pair -> releaseMatrixState"]
    F --> L
```

---
[← Back to the architecture hub](../README.md) · Narrative legend: [`ARCH.md` §7B](../../ARCH.md#7b-matrix-exponentiation-runner).
