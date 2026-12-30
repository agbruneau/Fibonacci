# Matrix Exponentiation

> **Arithmetic operations**: $O(\log n)$ matrix operations (`bits.Len64(n-1)` iterations)
> **Bit complexity**: $\Theta(M(n))$ — see [Total Complexity](#total-complexity)

## Mathematical Foundation

Binary exponentiation of the Fibonacci Q-matrix $Q = \begin{pmatrix} 1 & 1 \\ 1 & 0 \end{pmatrix}$ computes $Q^{n-1} = \begin{pmatrix} F_n & F_{n-1} \\ F_{n-1} & F_{n-2} \end{pmatrix}$ in $\lceil \log_2 n \rceil$ iterations [[8]](../REFERENCES.md#ref-8), [[9]](../REFERENCES.md#ref-9).

## Optimizations in `internal/fib/matrix*.go`

1. **Signed native representation (`signedNat`)**: stores `{neg bool; abs arith.Nat}` directly over `[]uint64` with zero `math/big` dependencies.
2. **Symmetric Fibonacci specialization (`FibSym`)**: exploits `b == c` and `a - d == b` to reduce general 2×2 multiplication to **3 products** ($a_1 a_2, b_1 b_2, d_1 d_2$) and $Q^{2^i}$ squaring to **2 squarings** ($b^2, d^2$) using Cassini's determinant $(-1)^{2^i}$.
3. **Strassen-Winograd fallback** [[5]](../REFERENCES.md#ref-5), [[6]](../REFERENCES.md#ref-6): engaged for arbitrary 2×2 matrices above `StrassenThreshold` (`1,024` bits default on `>= 4` CPUs, `2,048` on `< 4` CPUs), skipping $P_1$ whenever $S_2 = 0$ or $S_6 = 0$.
4. **Intra-operation `LocalFFTCache`**: stack-bounded `[14]` `FermatPlan` cache (`readOnly` views rejected by in-place inverse routines) shares forward Fermat transforms across entries of the same matrix multiply/square without any global LRU mutex.
5. **Endpoint shortcuts**: the first set bit of `n-1` swaps `res` and `p` in $O(1)$ without multiplication, and the final bit computes only the required top row/entry (`dest.c` copied safely without aliasing).

## Total Complexity

Because entry bit-lengths double on every squaring up to $\gamma n$ bits, summing the geometric series of per-step costs yields total complexity $\Theta(M(n))$.
