# FFT & NTT Multiplication Pipeline (`internal/bigfft`)

Full hybrid path of `internal/bigfft`: outer word gate (`defaultFFTThresholdWords`), hybrid dispatch between recursive Fermat FFT (`<= 192M` words, negacyclic recursion above `1,152` words, `parallelSteal`, `largeWordPools`) and 3-prime 64-bit 5-smooth 4-step NTT (`> 192M` words, Direct & Compact modes).

```mermaid
flowchart LR
    subgraph Input["Entry Gate (bigfft.Mul / MulTo / Sqr / SqrTo)"]
        A0{"len(x.Bits()) > getFFTThreshold()<br/>(defaultFFTThresholdWords = 1800 words;<br/>both operands for Mul/MulTo)"}
        A0 -->|No| A0a[math/big Karatsuba fallback — no FFT]
        A0 -->|Yes| A1[fftmulTo / fftsqrTo]
        A1 --> H0{"nttShouldActivate(wordLen)?<br/>(wordLen >= 192M words, ~F(17.7B), ADR-0017)"}
    end

    subgraph NTTBranch["Regime 3: 3-Prime 64-Bit 5-Smooth 4-Step NTT (> 192M words)"]
        H0 -->|Yes| N1["next5Smooth(outLen64): N = r0 * 2^k<br/>r0 in {1, 3, 5}, 10 <= k <= 32 (ntt_primes.go)"]
        N1 --> N2["SqrNTTTo / MulNTTFinalTo (Direct or Compact N/2)<br/>P1 Goldilocks, P2 Solinas, P3 Montgomery<br/>4-step Bailey strip-mined cols + L2-fused rows (ntt_4step.go)<br/>parallelSteal + math/bits branchless kernels (0 unsafe)"]
        N2 --> N3["2-pass parallel 192-bit Garner CRT in place<br/>(nttGarnerCarryInPlace, 65536-word chunks)<br/>ntt_words_64.go / ntt_words_32.go -> finalizeWords"]
        N3 --> G3
    end

    subgraph FermatAlloc["Regime 2: Fermat FFT Setup (<= 192M words)"]
        H0 -->|No| A2["fftSize / fftSizeSqr -> k, m<br/>(fftSizeThreshold[15] = 900<<20, ADR-0016 D3)"]
        A2 --> B2["AcquireBumpAllocator(EstimateBumpCapacity)<br/>4-tier pools (4K/64K/1M/16M) + 64-bit largeWordPools (20M..512M)<br/>pointer-boxed k=3..18 slice pools (0 SA6002)"]
        B2 --> C1["polyFromNatPooled: split into m-word chunks<br/>each coefficient in Z/(2^(n*W)+1)"]
    end

    subgraph ForwardFFT["Forward FFT (TransformCachedWithBump / TransformWithBump)"]
        C1 --> D1{"cacheGate(): enabled<br/>AND polyBitLen >= MinBitLen?"}
        D1 -->|No| D3["TransformWithBump -> fourierWithBump<br/>dynamic depth max(3, ceil(log2(GOMAXPROCS)))<br/>+ parallelSteal work-stealing"]
        D1 -->|Yes| D1a{"Domain-separated maphash key<br/>(cacheKeyDomainPoly + p.M + lengths, REV-14)?"}
        D1a -->|Hit| D2[Cached PolValues copied outside RLock]
        D1a -->|Miss| D4[TransformWithBump, then putByKey 512 MiB cap]
        D3 --> D5[Transformed PolValues]
        D2 --> D5
        D4 --> D5
    end

    subgraph Pointwise["Pointwise Fermat Multiply / Square (runPointwise + parallelSteal)"]
        D5 --> E2{"fermat.Mul / Sqr residue size n<br/>(internal/bigfft/fermat.go)"}
        E2 -->|"n < 30 words"| E2a[basicMul / single-pass basicSqr]
        E2 -->|"30 <= n < 1,152 words"| E2b[math/big Karatsuba + reduceTo]
        E2 -->|"n >= 1,152 words (ADR-0016 D3)"| E2c["Recursive negacyclic FFT (O(n log n log log n))<br/>bump-hosted ntransformWithBump + fourierSequential<br/>(0 allocs/op; cyclic fallback for arbitrary n)"]
        E2a --> E4["arith_amd64.s (baseline x86-64, 0 unsafe)<br/>or !amd64 / -tags purego arith_purego.go (math/bits)"]
        E2b --> E4
        E2c --> E4
    end

    subgraph InverseFFT["Inverse Transform & Recombination"]
        E4 --> F1["fourierWithBump backward=true<br/>+ parallel in-place divByPow2 (normalizeInvTransform)"]
        F1 --> G1["IntTo: carry-propagating reassembly + trim"]
        G1 --> G3[Return big.Int product]
    end

    style Input fill:#e1f5fe
    style NTTBranch fill:#ede7f6
    style FermatAlloc fill:#f3e5f5
    style ForwardFFT fill:#e8f5e9
    style Pointwise fill:#fce4ec
    style InverseFFT fill:#e0f2f1
```

---
[← Back to the architecture hub](../README.md)
Narrative legend of this figure: [§7C FFT-Based Doubling](../../ARCH.md#c-fft-based-doubling-fftbasedcalculator).
