# Matrix Exponentiation Pipeline

Binary exponentiation of the Fibonacci Q matrix with `knownFibDet` 2-squaring, `isFibSymMatrix` 3-product symmetric multiply, Strassen-Winograd fallback, `localFFTCache` intra-op transform sharing, and zero-copy pointer steal.

```mermaid
flowchart LR
    subgraph Input["Input Processing"]
        A1[FibCalculator.Calculate] --> A2{n <= 93?}
        A2 -->|Yes| A3["calculateSmall:<br/>iterative fast path"]
        A2 -->|No| A4["acquireMatrixState() -> Reset()<br/>res = identity, p = Q, knownFibDet = 0"]
        A4 --> A5["NewMatrixFramework()<br/>SquareFunc = squareSymmetricMatrix<br/>reserveLargeWordCapForN(n)"]
    end

    subgraph Framework["MatrixFramework.ExecuteMatrixLoop — exponent = n-1"]
        A5 --> B1["numBits = bits.Len64(n-1)<br/>for i = 0 .. numBits-1 (LSB to MSB)"]
        B1 --> B2{"bit i of (n-1) set?"}
        B2 -->|No| B4[Skip multiply]
        B2 -->|"Yes, first set bit"| B2a["O(1) pointer swap res, p = p, res<br/>(0 multiplications)"]
        B2 -->|"Yes, final bit (i == numBits-1)"| B2b["multiplyFinalMatrixEntry:<br/>res.a = res.a*p.a + res.b*p.c (2 prods)"]
        B2 -->|"Yes, interior bit"| B3["multiplyMatrices: tempMatrix = res x p,<br/>then swap res/tempMatrix"]
        B2a --> B5{"i < numBits-1?"}
        B3 --> B5
        B4 --> B5
        B5 -->|Yes| C0["squareFibPower:<br/>set state.knownFibDet = -1 (i==0) or +1 (i>=1)<br/>defer reset to 0"]
        B5 -->|No| B6[ReportStepProgress]
        B2b --> B6
        C0 --> C2
        C2 -.-> B6
        B6 --> B7{More bits?}
        B7 -->|Yes| B1
        B7 -->|No| F3
    end

    subgraph Squaring["Symmetric Matrix Squaring (squareSymmetricMatrix)"]
        C2{"a - d == b AND<br/>state.knownFibDet != 0?"}
        C2 -->|"Yes (Q^(2^i), ADR-0016)"| C2a["squareFibPowerMatrix: 2 squarings (b^2, d^2)<br/>dest.a = 4b^2-d^2+2s, dest.d = b^2+d^2<br/>(squareTwoMatrixElementsFFT above FFTThreshold)"]
        C2 -->|"No, a - d == b"| C2b["3 squarings (a^2, b^2, d^2), b*(a+d) = a^2-d^2<br/>(squareThreeMatrixElementsFFT above FFTThreshold)"]
        C2 -->|"No (arbitrary symmetric)"| C2c["4 ops: 3 squarings + b*(a+d)<br/>via executeMixedTasks"]
    end

    subgraph Multiply["Matrix Multiply Dispatch (multiplyMatrices)"]
        B3 --> D0{"isFibSymMatrix(m1) AND<br/>isFibSymMatrix(m2)?"}
        D0 -->|"Yes (ADR-0016)"| D0a["multiplyMatrixFibSymmetric: 3 products<br/>(a1*a2, b1*b2, d1*d2), C12 = C11 - C22"]
        D0 -->|No| D1{"maxBitLenTwoMatrices(m1, m2)<br/>vs StrassenThreshold (1024 bits)"}
        D1 -->|<= StrassenThreshold| D2["multiplyMatrix2x2<br/>8 multiplications"]
        D1 -->|> StrassenThreshold| D3["multiplyMatrixStrassen (Winograd)<br/>6 prods on Q^r (P1=0 skipped) / 7 general, 15 add/sub"]
    end

    subgraph BigMul["Big Integer Multiply & Local FFT Sharing"]
        D0a --> E1{"operands > FFTThreshold (220k)<br/>AND > bigfft.FFTThresholdWords (1800)?"}
        D2 --> E1
        D3 --> E1
        C2a --> E1
        C2b --> E1
        C2c --> E1
        E1 -->|No| E2["executeTasks / smartMultiply / smartSquare<br/>math/big Karatsuba (parallel > ParallelThreshold)"]
        E1 -->|Yes| E3["executeMatrixFFTProducts / square*MatrixElementsFFT:<br/>localFFTCache (intra-op dedup) + state.fftBump<br/>+ global TransformCachedWithBump (512 MiB cap, REV-14)<br/>outer parallel only in (1M, 4M] bits; NTT > 192M words"]
    end

    subgraph Result["Result"]
        F3["Steal res.a zero-copy and replace slot with fresh big.Int<br/>(safe: matrixState holds independent big.Ints, no arena aliasing)"]
        F3 --> F4[Return big.Int F(n)]
    end

    style Input fill:#e1f5fe
    style Framework fill:#f3e5f5
    style Squaring fill:#fff3e0
    style Multiply fill:#e8f5e9
    style BigMul fill:#fce4ec
    style Result fill:#f5f5f5
```

---
[← Back to the architecture hub](../README.md)
Narrative legend of this figure: [§7B Matrix Exponentiation](../../ARCH.md#b-matrix-exponentiation-matrixexponentiationcalculator).
