# FFT & NTT Multiplication for Large Integers

> **Complexity**: Three-tier multiplication in `internal/arith` — Schoolbook/Karatsuba (`<= 220,000` bits) → **recursive Schönhage–Strassen Fermat FFT** [[1]](../REFERENCES.md#ref-1) (`<= 192M` limbs, negacyclic recursion above `704` limbs, $O(n \log n \log \log n)$) → **3-prime 64-bit 5-smooth 4-step NTT** (`> 192M` limbs, Direct & Compact modes).

## Complexity Analysis

1. **Tier 1 (`karatsuba.go`)**: Schoolbook (`basicMul`, `basicSqr` below `12` limbs) and symmetric Karatsuba (`karatsubaThreshold = 40`, `karatsubaSqrThreshold = 80`) in $\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$ [[3]](../REFERENCES.md#ref-3).
2. **Tier 2 (`fermat.go`, `fft*.go`)**: Schönhage–Strassen FFT over $\mathbb{Z}/(2^{n'}+1)$ [[1]](../REFERENCES.md#ref-1), [[4]](../REFERENCES.md#ref-4), recursing via bump-hosted negacyclic FFT above `DefaultFermatRecLimbs = 704` limbs to achieve $O(n \log n \log \log n)$.
3. **Tier 3 (`ntt_*.go`)**: 3-prime 64-bit RNS ($P_1 = 2^{64}-2^{32}+1$, $P_2 = 2^{64}-2^{40}+1$, $P_3 = 2^{64}-241\cdot 2^{32}+1$) with `5-smooth` lengths $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$), strip-mined L2-fused 4-step Bailey transforms, and 2-pass parallel 192-bit Garner CRT directly into `[]uint64`.

## FFT Routing

**Canonical description of multiplication routing in `internal/arith` and `internal/fib`:**

| Regime | Condition | Engine Path | Typical Range |
|---|---|---|---|
| **1. Tier 1 Karatsuba** | `BitLen <= FFTThreshold` (`220,000` bits 64-bit / `110,000` bits 32-bit) | `Engine.mulTier1` / `sqrTier1` (`11` `amd64` / `10` `arm64` / pure-Go kernels) | `n < 633,790` (`fast`), `n < 841,183` (`matrix`) |
| **2. Tier 2 Fermat FFT** | `BitLen > FFTThreshold` and combined limbs `< NTTThresholdLimbs` (`192M` limbs) | `Engine.fftmulTo` / `fftsqrTo` (`FermatPlan`, `Bump`, recursive negacyclic above `704` limbs) | `633,790 <= n <= ~18.56B` (`1M`..`10B`) |
| **3. Tier 3 3-Prime NTT** | Combined limbs `>= NTTThresholdLimbs` (`192 << 20` limbs) | `Engine.MulNTTFinal` / `SqrNTT` (**Direct** by default or `>= 48 GiB`; **Compact** Karatsuba `N/2` when `0 < MemoryLimitBytes < 48 GiB`) | `n > ~18.56B` (`50B`, `100B`) |

Key invariants:
- `Options.FFTThreshold > 0` applies directly without any hidden `1,800`-word floor.
- `ThresholdDisabled` (`-1`) disables parallelism or FFT explicitly.
- Outer parallelism for Fermat/NTT steps in `internal/fib` is enabled inside `(1,000,000, 4,000,000]` bits (`minOpBits > FFTThreshold`) while `Engine` saturates cores internally via `Workers` and lock-free `workersInUse`.
- `matrix` uses stack-bounded `LocalFFTCache` (`[14]`) per operation; `fast` calls `FermatPlan` / `SqrNTT` / `MulNTTFinal` directly without a global transform cache.
