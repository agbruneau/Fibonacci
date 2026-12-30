# Fast Doubling Algorithm

> **Arithmetic operations**: pure `uint64` prefix (`<= 93` for `fib`, `<= 92` for `lucas`/`pair`), then Takahashi's 2-squaring recurrence per interior bit (2 squarings + parallel 2-pass `takahashiCombine`) and **1 multiplication** on the final bit (`i == 0`) for both even and odd $n$ [[7]](../REFERENCES.md#ref-7)
> **Bit complexity**: $\Theta(M(n))$, scaling seamlessly from Karatsuba (`<= 220k` bits) through recursive Fermat FFT (`<= 192M` limbs, $O(n \log n \log \log n)$) to 3-prime 64-bit NTT (`> 192M` limbs)

## Mathematical Foundation

From the Fibonacci Q-matrix $Q^n = \begin{pmatrix} F_{n+1} & F_n \\ F_n & F_{n-1} \end{pmatrix}$ [[8]](../REFERENCES.md#ref-8), Takahashi's formulation tracks $(a, c) = (F(k), F(k-1))$ and sign $(-1)^k$, computing $a^2$ and $c^2$ on each interior bit:

- $F(2k-1) = a^2 + c^2$
- $F(2k+1) = 4a^2 - c^2 + 2(-1)^k$
- $F(2k) = F(2k+1) - F(2k-1)$

On the final bit (`i == 0`), a single multiplication suffices:
- Even $n = 2k$: $F(2k) = a \cdot (a + 2c)$
- Odd $n = 2k+1$: $F(2k+1) = (2a - c) \cdot (2a + c) + 2(-1)^k$

For Lucas (`lucas`) and dual (`pair`) sequences, $L(N) = 2F(N+1) - F(N)$ is derived linearly from the final state (`takahashiCombinePairFinal` using pre-allocated heap slices `sa, sc` of capacity `2*len(a)+2` outside the arena).

## Against the Two-Squaring Formulations

Takahashi's 2-squaring recurrence saves one multiplication per interior bit compared to the classical 3-product `(F(k), F(k+1))` loop [[14]](../REFERENCES.md#ref-14), lowering FFT-model work to $\le \frac{7}{6} M(\gamma n)$ with $\gamma = \log_2 \varphi \approx 0.6942419136306174$.

## Total Complexity

Summing geometric operand lengths from $1$ bit up to $\gamma n / 2$ bits gives total bit complexity $\Theta(M(n))$ for any super-linear multiplier $M$.

## Complexity Analysis

See [`FFT.md § Complexity Analysis`](FFT.md#complexity-analysis) and [`BIGFFT.md`](BIGFFT.md) for the three-tier arithmetic bounds (`Karatsuba` → `Fermat FFT` → `3-prime 64-bit NTT`).

## Implementation in `internal/fib`

- `internal/fib/fast.go`, `fast_combine.go`, `fast_state.go`: `advanceUint64Prefix` handles `n <= 93` (`fib`) or `n <= 92` (`lucas`/`pair`, avoiding 65-bit `L(93)` truncation); `fastState` holds an interior `~2.66×` `Arena` plus an `arith.Bump`.
- Before giant Tier 3 NTT final multiplications (`> 192M` limbs), `releaseArenaBeforeGiantFinal` frees the arena and bump allocator and passes `FreeX`/`FreeY` callbacks to `Engine.MulNTTFinal` so input operands are released immediately once Prime 3 loads.
- State release (`finalizeFastStateReleaseTo`) checks `overLimit` (`MaxPooledBitLen = 50,000,000`), clears slice aliases (`clearStateAliases`), resets the arena/bump, and drops oversized states instead of retaining unbounded memory.
