# Matrix Exponentiation

> **Arithmetic operations**: $O(\log n)$ matrix operations ($\lceil \log_2 n \rceil = \text{bits.Len64}(n - 1)$ iterations for $n \ge 1$)
> **Bit complexity**: $\Theta(M(n))$ — see [Total Complexity](#total-complexity)
> **See also**: [Matrix Exponentiation Flow](../architecture/flows/matrix.md), [ARCH.md §7B](../ARCH.md#7b-matrix-exponentiation-runner), [COMPARISON.md](COMPARISON.md)

## Mathematical Foundation

Binary exponentiation of the Fibonacci Q-matrix $Q = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix}$ computes

$$
Q^{n-1} = \begin{pmatrix} F_n & F_{n-1} \\ F_{n-1} & F_{n-2} \end{pmatrix} \qquad (n \ge 1,\; Q^0 = I \text{ with } F_{-1} = 1)
$$

in $\lceil \log_2 n \rceil = \text{bits.Len64}(n - 1)$ right-to-left bit iterations ($n = 0$ is handled directly before the loop) [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9).

When `lucas` or `pair` is requested, $L_n$ is derived linearly from the top row of $Q^{n-1}$ [[19]](../REFERENCES.md#ref-19):

$$
L_n = F_{n+1} + F_{n-1} = F_n + 2 F_{n-1}
$$

computed by `buildFinalEvenOperand(r.eng, state.res.a.abs, state.res.b.abs)` (`internal/fib/matrix.go`).

### Symmetric Fibonacci Identities (`FibSym`)

Every power $Q^k = \begin{pmatrix} a & b \\ c & d \end{pmatrix}$ satisfies $b = c$ and $a - d = b$ (`isFibSymMatrix`):

- **`FibSym` multiplication (`multiplyMatrixFibSymmetric`, 3 products)**:
  $$p_1 = a_1 a_2,\quad p_2 = b_1 b_2,\quad p_3 = d_1 d_2 \implies a' = p_1 + p_2,\quad d' = p_2 + p_3,\quad b' = c' = a' - d'$$
- **Power-of-two squaring $Q^{2^i} \mapsto Q^{2^{i+1}}$ (`squareFibPowerMatrix`, 2 squarings)**: using Cassini's determinant $\delta_i = \det(Q^{2^i}) = (-1)^{2^i}$ (`-1` at `stepIdx == 0`, `+1` for `stepIdx >= 1`),
  $$a' = 4 b^2 - d^2 + 2\delta_i,\qquad d' = b^2 + d^2,\qquad b' = c' = a' - d'$$
- **General symmetric squaring (`squareSymmetricMatrix`)**: uses 3 squarings ($a^2, b^2, d^2$) for `FibSym` matrices without a known determinant, or 3 squarings + 1 product ($b(a + d)$) for arbitrary symmetric matrices.

## Optimizations in `internal/fib/matrix*.go`

1. **Signed native representation (`signed_nat.go`)**: `signedNat` stores `{neg bool; abs arith.Nat}` directly over little-endian `[]uint64` limbs with zero `math/big` dependencies and canonical zero normalization (`len(abs) == 0 => neg == false`).
2. **Symmetric Fibonacci specialization (`matrix_ops.go`)**: `isFibSymMatrix` handles 100% of Fibonacci Q-matrix multiplications in 3 products and all $Q^{2^i}$ squarings in 2 squarings via `knownFibDet`.
3. **Strassen-Winograd fallback** [[5]](../REFERENCES.md#ref-5), [[6]](../REFERENCES.md#ref-6): engaged for arbitrary non-`FibSym` 2×2 matrices when `maxBitLenTwoMatrices(m1, m2) > StrassenThreshold` (`DefaultStrassenThreshold = 1,024` bits in `internal/fib`; `cli.ApplyAdaptiveThresholds` resolves `0` to `1,024` bits on `>= 4` CPUs and `2,048` bits on `< 4` CPUs; negative values are rejected by `Options.Validate()`), skipping $P_1 = S_2 S_6$ whenever $S_2 = 0$ or $S_6 = 0$.
4. **Intra-operation `LocalFFTCache` (`internal/arith/fft_plan.go`)**: stack-backed `[14]` inline cache (with dynamic `overflow` slice fallback and `readOnly` views rejected by in-place inverse routines) shares forward Fermat transforms across entries inside **`executeMatrixFFTProducts` (matrix multiplications only)** with zero global mutex. Matrix squarings (`squareTwoMatrixElementsFFT`, `squareThreeMatrixElementsFFT`) invoke `FermatPlan.Forward` + `SqrInverseInPlace` directly because each matrix entry is squared once.
5. **Endpoint shortcuts (`matrix.go`)**:
   - **First set bit of `n - 1`**: swaps `state.res, state.p = state.p, state.res` in $O(1)$ without multiplication, then squares `res` directly into `p` if more bits remain.
   - **Final set bit (`isLast && bitSet`)**:
     - For `SequenceFib`, `multiplyFinalMatrixEntry` computes **only the top-left entry** $F_n = \text{res}.a \cdot p.a + \text{res}.b \cdot p.c$ (**2 products** instead of 3).
     - For `SequenceLucas` and `SequencePair`, executes full `FibSym` (`multiplyMatrices`, 3 products, copying `dest.c.copyFrom(&dest.b)` safely without aliasing) so both $F_n$ and $F_{n-1}$ are available for $L_n = F_n + 2 F_{n-1}$.
6. **Adaptive parallelism & Tier 3 NTT escalation**:
   - `shouldParallelizeMatrix` parallelizes independent products/squarings (`Engine.ParallelFor`, `Parallel2`, `Parallel3`) above `ParallelThreshold` in Tier 1, or inside `(1,000,000, 4,000,000]` bits (`minOpBits > FFTThreshold`) in Tier 2 Fermat FFT.
   - At `targetLimbs >= 192 << 20` limbs, `releaseMatrixBumpForNTT` discards `state.fftBump` and calls `PurgeLargePools()` + `runtime.GC()` + `debug.FreeOSMemory()`, then runs Tier 3 `MulNTTFinal` (Direct or Compact when `0 < MemoryLimitBytes < 48 GiB`) and `SqrNTT` sequentially at the outer level.
7. **Bounded state pooling (`matrix_state.go`)**: `Runner.matrixPool` reuses `matrixState` scratch, dropping states whose entries exceed `MaxPooledBitLen = 50,000,000` bits or `maxPooledMatrixLimbs = 781,250` limbs, and releasing `fftBump` above `maxCachedArenaLimbs = 4,000,000` limbs.

## Total Complexity

Because the bit lengths of entries in $Q^{2^i}$ double on every squaring up to $\gamma n$ bits ($\gamma = \log_2 \varphi \approx 0.6942419136306174$), summing the geometric series of per-step costs gives total bit complexity $\Theta(M(n))$ for any super-linear multiplier $M$. Compared to Fast Doubling, Matrix Exponentiation carries a higher constant factor because every set bit of `n - 1` multiplies two matrices via `FibSym` (3 products, or 2 at the final `fib` bit) in addition to the 2-squaring `p` updates.
