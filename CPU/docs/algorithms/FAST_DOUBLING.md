# Fast Doubling Algorithm

> **Arithmetic operations**: `uint64` fast path (`<= 93` for `fib`, `<= 92` for `lucas`/`pair`), Takahashi's 2-squaring recurrence per interior bit (2 squarings + parallel 2-pass `takahashiCombineEven`/`Odd`), and final bit (`i == 0`) using **1 multiply** (`fib`, odd `lucas`), **1 squaring** (even `lucas`), or **2 squarings + fused single-pass `takahashiCombinePairFinal`** (`pair`) [[7]](../REFERENCES.md#ref-7), [[19]](../REFERENCES.md#ref-19)
> **Bit complexity**: $\Theta(M(n))$, scaling seamlessly from Tier 1 Karatsuba (`<= 220,000` bits) through Tier 2 recursive Fermat FFT (`< 192 << 20` limbs, $O(n \log n \log \log n)$) to Tier 3 3-prime 64-bit NTT (`>= 192 << 20` limbs)
> **See also**: [Fast Doubling Flow](../architecture/flows/fastdoubling.md), [ARCH.md §7A](../ARCH.md#7a-fast-doubling-runner), [COMPARISON.md](COMPARISON.md)

## Mathematical Foundation

From the Fibonacci Q-matrix $Q^n = \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix}$ [[8]](../REFERENCES.md#ref-8), Takahashi's formulation tracks $(a, c) = (F(k), F(k-1))$ and sign parity $(-1)^k$ (`signMinus` is `true` when $k$ is odd, setting $\delta = 2(-1)^k \in \{+2, -2\}$).

### Interior Bits (`i > 0`)

Each interior bit computes two squarings $s_a = a^2$ and $s_c = c^2$, then derives the next pair $(a', c')$ in a single fused limb pass (`takahashiCombineEven` / `takahashiCombineOdd` in `internal/fib/fast_combine.go`) directly from:

- $F(2k - 1) = s_a + s_c$
- $F(2k) = 3 s_a - 2 s_c + 2(-1)^k$
- $F(2k + 1) = 4 s_a - s_c + 2(-1)^k$

Specifically:
- **Bit `0` ($k' = 2k$, `takahashiCombineEven`)**: $(a', c') = (F(2k),\, F(2k - 1))$.
- **Bit `1` ($k' = 2k + 1$, `takahashiCombineOdd`)**: $(a', c') = (F(2k + 1),\, F(2k))$.

### Final Bit (`i == 0`)

With $L(k) = F(k - 1) + F(k + 1) = a + 2c$ and $L(k + 1) = F(k) + F(k + 2) = 3a + c$, `executeFastFinalStep` dispatches by requested sequence (`internal/fib/fast.go`):

- **Fibonacci (`-sequence fib`, 1 multiplication)**:
  - Even $N = 2k$: $F(2k) = a \cdot (a + 2c)$
  - Odd $N = 2k + 1$: $F(2k + 1) = (2a - c) \cdot (2a + c) + 2(-1)^k$
- **Lucas (`-sequence lucas`, 1 squaring or 1 multiplication)** [[19]](../REFERENCES.md#ref-19):
  - Even $N = 2k$: $L(2k) = (a + 2c)^2 - 2(-1)^k$ (**1 squaring**, using `Sqr` / `executeFermatSqrOut` / `SqrNTT`)
  - Odd $N = 2k + 1$: $L(2k + 1) = (a + 2c) \cdot (3a + c) - (-1)^k$ (**1 multiplication**)
- **Simultaneous Pair (`-sequence pair`, 2 squarings + fused linear pass)**:
  - Pre-allocates detached heap slices `sa, sc` (`cap = 2*len(a) + 2`) outside the arena, computes $s_a = a^2$ and $s_c = c^2$, and derives both $F(N)$ and $L(N)$ in place in a single fused linear pass (`takahashiCombinePairFinal`):
    - Even $N = 2k$: $F(2k) = 3 s_a - 2 s_c + 2(-1)^k$ and $L(2k) = 5 s_a + 2(-1)^k$
    - Odd $N = 2k + 1$: $F(2k + 1) = 4 s_a - s_c + 2(-1)^k$ and $L(2k + 1) = 10 s_a - 5 s_c + 6(-1)^k$

*(The classical linear identity $L(N) = 2F(N+1) - F(N)$ is used when seeding `StreamRange` / `StreamIndices` in `internal/fib/stream.go` and in modular verification `FastDoublingLucasModUint64` in `internal/cert/oracle.go`.)*

## Against the Two-Squaring Formulations

Takahashi's 2-squaring recurrence eliminates one multiplication per interior bit compared to the classical 3-product $(F(k), F(k+1))$ doubling loop [[14]](../REFERENCES.md#ref-14). Let $M(b)$ denote the cost of multiplying two $b$-bit integers (with $M(b)/b$ non-decreasing) and $\gamma = \log_2 \varphi \approx 0.6942419136306174$. In the FFT cost model where squaring costs $S(b) \approx \frac{2}{3} M(b)$ (two transforms instead of three):

- Final bit (`i == 0`, `fib`): 1 multiply of $(\gamma n / 2)$-bit operands $\le \frac{1}{2} M(\gamma n)$.
- Interior bits ($j = 1, 2, \dots$): 2 squarings of $(\gamma n / 2^{j+1})$-bit operands, summing to $\frac{4}{3} \sum_{j=1}^{\infty} 2^{-(j+1)} M(\gamma n) = \frac{2}{3} M(\gamma n)$.

Total FFT-model work is therefore bounded by $\left(\frac{1}{2} + \frac{2}{3}\right) M(\gamma n) = \frac{7}{6} M(\gamma n)$ [[7]](../REFERENCES.md#ref-7).

## Bit-Length Formulas & Sizing

All buffers use little-endian 64-bit limbs (`limbBits = 64`):

- **Sizing estimate (`internal/fib/budget.go`)**: `BitsFor(n) = float64(n) * GrowthFactor` (`GrowthFactor = 0.6942419136306174`), with `limbsNeeded = int(BitsFor(n)/64) + 1`.
- **Exact bit lengths (`internal/cert/oracle.go`)**: `ExactBitlen(n)` and `ExactBitlenLucas(n)` compute exact bit lengths for every $n \in [0, 2.5 \times 10^{18}]$ in 128-bit fixed-point arithmetic (zero `float64`), bounded by `MaxBitlen = 2^61` and formally verified in Z3 `QF_BV` (`formal/smt/oracle_bitlen.smt2`).

## Total Complexity

Because operand bit lengths double at each iteration from $1$ bit up to $\gamma n / 2$ bits, summing the geometric series yields total bit complexity $\Theta(M(n))$ for any super-linear multiplier $M$ ($M(2b) \ge 2 M(b)$).

## Complexity Analysis

See [`FFT.md § Complexity Analysis`](FFT.md#complexity-analysis) and [`BIGFFT.md`](BIGFFT.md) for the three-tier arithmetic bounds (`Karatsuba` → `Fermat FFT` → `3-prime 64-bit NTT`).

## Implementation in `internal/fib`

- **Fast paths & prefix (`runner.go`, `fast.go`)**: `Runner.Calculate` runs entry checks in strict order (`Validate` → `CanCalculate` → `ctx.Err()`), intercepts `n <= 93` (`MaxFibUint64`, `fib`) and `n <= 92` (`MaxLucasUint64`, `lucas`/`pair`, avoiding 65-bit `L(93)` truncation) in `trySmallSequence`, and for larger $n$ runs `advanceUint64Prefix` over the top bits while `nextIdx <= 92` before acquiring heap state.
- **Parallel combine (`fast_combine.go`)**: `takahashiCombineEven`, `takahashiCombineOdd`, `takahashiCombinePairFinal`, and final operand builders switch to 2-pass parallel execution (`Engine.ParallelFor` over `combineChunkLimbs = 65,536` limb chunks followed by signed carry propagation) when `n >= 65,536` limbs.
- **Adaptive parallelism (`fast.go`)**: `shouldParallelizeFast` runs the two squarings in parallel via `Engine.Parallel2` when `maxBitLen > ParallelThreshold` (`16,384` bits default; CLI adaptive `0`/`16,384`/`32,768`) in Tier 1, or inside the Tier 2 Fermat window `(1,000,000, 4,000,000]` bits (`maxBitLen > FFTThreshold`); Tier 3 NTT steps always run sequentially at the outer level.
- **Interior arena & giant NTT transitions (`arena.go`, `fast_state.go`)**:
  - For `n > 1000`, `ArenaSizingForN(n)` allocates 5 non-aliasing three-index-sliced interior slots (`fk, fk1, t1, t2, t3`) of `slotLimbs = limbsNeeded/2 + limbsNeeded/32 + 512`, totaling `~2.66×` `limbsNeeded`, paired with a reusable `*arith.Bump`.
  - On first interior Tier 3 NTT entry (`targetLimbs >= 192 << 20`, `executeFastStepNTT`), `s.bump` is discarded and `PurgeLargePools()` + `runtime.GC()` + `debug.FreeOSMemory()` reclaim Fermat scratch.
  - Before Tier 3 NTT final operations (`executeFastSingleFinalNTT` / `executeFastPairFinal`), operands are detached, `releaseArenaBeforeGiantFinal` frees the arena and bump allocator, and `FreeX`/`FreeY` callbacks release inputs immediately at Prime 3.
- **State pooling & GC control (`fast_state.go`, `runner.go`, `gc_control.go`)**:
  - `finalizeFastStateReleaseTo` checks `MaxPooledBitLen = 50,000,000` bits, clears slice aliases (`clearStateAliases`), drops arena/bump backing above `maxArenaPoolLimbs = 50,000,000` limbs, and returns reusable states to `Runner.fastCache` (single-slot lock-free `atomic.Pointer`, capped at `maxCachedArenaLimbs = 4,000,000` limbs) or `Runner.fastPool`.
  - `GCController.WithGC` suppresses GC (`auto` for `n >= 1,000,000`, `aggressive`, or `disabled`) using `runtime/metrics` (`/memory/classes/total:bytes`) with saturating memory-limit bounds verified in `formal/smt/memory_sat.smt2` and concurrency safety model-checked in `formal/tla/GCController.tla`.
