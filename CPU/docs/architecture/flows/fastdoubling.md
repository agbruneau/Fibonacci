# Fast Doubling Pipeline

From the `FibCalculator` decorator to zero-copy result extraction, by way of `DoublingFramework` (Takahashi 2-squaring recurrence), `takahashiCombine`, and the hybrid Fermat FFT / 3-prime 64-bit NTT backend.

```mermaid
flowchart LR
    subgraph Input["Input Processing (FibCalculator decorator)"]
        A1[FibCalculator.Calculate] --> A4[Create ProgressSubject]
        A4 --> A5["Register ChannelObserver<br/>(if progressChan != nil)"]
        A5 --> A5b[CalculateWithObservers]
        A5b --> A5c["Memory budget guard (CanCalculate),<br/>monotone GCController, reporter = subject.Freeze"]
        A5c --> A2{n <= 93?}
        A2 -->|Yes| A3["calculateSmall:<br/>iterative uint64/big.Int fast path"]
        A2 -->|No| A5d["configureFFTCache (skipped for gmp),<br/>gcCtrl.WithGC wrapping core.CalculateCore()<br/>(bigfft pools warmed lazily on first FFT entry)"]
    end

    subgraph Strategy["CoreCalculator (chosen by factory before Calculate)"]
        A5d --> B1{Which CoreCalculator?}
        B1 -->|fast| B2["FastDoublingCalculator:<br/>stateCache.acquireStateForN (~2.66x arena),<br/>normalizeOptions, useParallel, AdaptiveStrategy"]
        B1 -->|fft| B3["FFTBasedCalculator:<br/>stateCache.acquireStateForN (~2.66x arena),<br/>normalizeOptions, useParallel aligned with fast,<br/>FFTOnlyStrategy"]
        B1 -->|"gmp (-tags gmp)"| B4["GMPCalculator: standalone Takahashi loop<br/>(advanceUint64Prefix + executeParallel2 on a^2/c^2)"]
    end

    subgraph Framework["DoublingFramework.ExecuteDoublingLoop (Takahashi 2-squaring)"]
        B2 --> C0["reserveLargeWordCapForN(n)<br/>advanceUint64Prefix (k <= 92/93 in uint64)"]
        B3 --> C0
        C0 --> C0a{Done in uint64?}
        C0a -->|Yes| G3
        C0a -->|No| C1["Convert (F(k), F(k+1)) to (a, c) = (F(k), F(k-1))<br/>signMinus = (k & 1 == 1); iterate i = startBit..0"]
        C1 --> C2{"i == 0 (final bit)?"}
        C2 -->|No| C3["Interior step: executeTakahashiStep<br/>2 squarings: T1 = a^2, T2 = c^2"]
        C2 -->|Yes| C4["Final step: executeTakahashiFinalStep<br/>1 multiply: even a*(a+2c) | odd (2a-c)*(2a+c)+2*(-1)^k"]
    end

    subgraph Dispatch["Regime & Parallelism Dispatch"]
        C3 -->|AdaptiveStrategy| D1{"FFTThreshold > 0 AND<br/>state.FK.BitLen() > FFTThreshold (220k)?"}
        C4 -->|AdaptiveStrategy| D1
        D1 -->|No| D2["Regime 1: math/big Karatsuba<br/>executeTakahashi*Multiplications<br/>(executeParallel2 when inParallel;<br/>subFFTOpts.FFTThreshold = 0 on final bit)"]
        D1 -->|Yes| D3["executeTakahashiStepFFT / FinalStepFFT"]
        C3 -->|"FFTOnlyStrategy (threshold ignored)"| D3
        C4 -->|"FFTOnlyStrategy (threshold ignored)"| D3
        C1 -.->|"computed once per bit before step"| D4{shouldParallelizeMultiplicationCached}
        D4 -->|"FFT active: true ONLY in<br/>(ParallelFFTThreshold 1M, ParallelFFTMaxBits 4M]"| D4a[inParallel]
        D4 -->|"sub-FFT: maxBitLen > ParallelThreshold (16384)"| D4a
    end

    subgraph HybridEngine["Hybrid Fermat FFT / 3-Prime 64-Bit NTT (internal/fibonacci/fft.go)"]
        D3 --> H0{"targetWords >= NTTThresholdWords()<br/>(192M words, ~F(17.7B), ADR-0017)?"}
        H0 -->|"No (<= 192M words)"| F1["Regime 2: Fermat FFT (Z/(2^k+1))<br/>ensureStateFFTPoolsWarmed + acquireStateBump<br/>PolyFromIntPooled + TransformWithBump (no LRU)<br/>recursive negacyclic Fermat > 1,152 words<br/>parallelSteal + largeWordPools (gc = 0)"]
        H0 -->|"Yes (> 192M words)"| N0["Clean Fermat -> NTT teardown:<br/>DiscardBumpAllocator + PurgeLargeWordPools<br/>+ releaseArenaBeforeGiantFinal (on i == 0)"]
        N0 --> N1{"Interior Sqr vs Final Mul?"}
        N1 -->|Interior| N2["Regime 3: SqrNTTTo (a^2, c^2)<br/>3x64b 5-smooth 4-step + Garner 192b"]
        N1 -->|"Final, Direct (limit == 0 or >= 48 GiB)"| N3["Regime 3a: MulNTTFinalTo(compact=false)<br/>early freeX/freeY at Prime 3 (~40.4 GiB @ 100B)"]
        N1 -->|"Final, Compact (0 < limit < 48 GiB)"| N4["Regime 3b: MulNTTFinalTo(compact=true)<br/>1-level Karatsuba N/2 (28.32 GiB @ 100B @ 44G)"]
    end

    subgraph Combine["Combine & Zero-Copy Result Extraction"]
        D2 --> G1["Interior: takahashiCombine (parallel 2-pass >= 65,536 words)<br/>F(2k-1) = sa+sc, F(2k+1) = 4*sa-sc+2*(-1)^k, F(2k) = F(2k+1)-F(2k-1)"]
        F1 --> G1
        N2 --> G1
        G1 --> G2["Next bit (update signMinus, ReportStepProgress)"]
        G2 --> C2
        F1 -->|"Final i == 0 -> heap detachedResult"| G3
        D2 -->|"Final i == 0 -> heap detachedResult"| G3
        N3 -->|"Final i == 0 -> heap detachedResult"| G3
        N4 -->|"Final i == 0 -> heap detachedResult"| G3
        G3["releaseStateWithResult:<br/>zero-copy handoff for s.detachedResult<br/>(deep-copy fallback only for arena-aliased slots)"]
        G3 --> G4["Return state to shared stateCache<br/>(arena <= 4M words & bump.Cap() <= 4M)<br/>or statePool (drop if > 50M bits)"]
        G4 --> G5[Return big.Int F(n)]
    end

    style Input fill:#e1f5fe
    style Strategy fill:#f3e5f5
    style Framework fill:#fff3e0
    style Dispatch fill:#e8f5e9
    style HybridEngine fill:#fce4ec
    style Combine fill:#e0f2f1
```

---
[← Back to the architecture hub](../README.md)
Narrative legend of this figure: [§7A Fast Doubling](../../ARCH.md#a-fast-doubling-fastdoublingcalculator).
