# FFT & NTT Multiplication for Large Integers

> **Complexity**: Three-tier multiplication in `internal/arith` — Tier 1 Schoolbook / `basicSqr` / Karatsuba (`<= 220,000` bits) → Tier 2 **recursive Schönhage–Strassen Fermat FFT** [[1]](../REFERENCES.md#ref-1) (combined limbs `< 192 << 20`; negacyclic recursion above `704` limbs, $O(n \log n \log \log n)$) → Tier 3 **3-prime 64-bit `5-smooth` 4-step Bailey NTT** (combined limbs `>= 192 << 20` = `201,326,592` limbs = `1,536 MiB`, Direct & Compact Karatsuba `N/2` modes).
> **See also**: [BIGFFT.md](BIGFFT.md), [FFT Pipeline Flow](../architecture/flows/fft-pipeline.md), [PERFORMANCE.md](../PERFORMANCE.md)

## Complexity Analysis

All tiers operate directly on little-endian 64-bit limbs (`type Nat []uint64`, `limbBits = 64` across both 32-bit and 64-bit targets).

1. **Tier 1 (`internal/arith/karatsuba.go`)**:
   - **Multiplication (`mulTier1`)**: schoolbook `basicMul` for `ny < 40` (`karatsubaThreshold = 40`, where `ny = min(len(x), len(y))`) and tiled subtractive Karatsuba (`karatsubaTile` / `karatsubaMul`) for `ny >= 40` in $\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$ [[3]](../REFERENCES.md#ref-3).
   - **Squaring (`sqrTier1`)**: `basicMul(z, x, x)` for `n < 12` (`basicSqrThreshold = 12`), dedicated upper-triangle `basicSqr` for **`12 <= n <= 80`** (`karatsubaSqrThreshold = 80`), and recursive `karatsubaSqr` for `n > 80`.
   - Backed by **11** `amd64` (including 8× BMI2/ADX `addMulVVWBMI2`) / **10** `arm64` / **10** pure-Go kernels.

2. **Tier 2 (`internal/arith/fermat.go`, `fft*.go`)**:
   - Schönhage–Strassen FFT over $\mathbb{Z}/(2^{64n}+1)$ [[1]](../REFERENCES.md#ref-1), [[4]](../REFERENCES.md#ref-4), [[10]](../REFERENCES.md#ref-10).
   - Transform order $K = 2^k$ ($k \in [3, 16]$) is chosen from `fftSizeThreshold` (up to `fftSizeThreshold[15] = 900 << 20` bits), chunk size $m = \lfloor L / 2^k \rfloor + 1$, and residue width $n' = 64n$ bits (`valueSize`) is the smallest multiple of $\max(64, 2^{k-2})$ strictly exceeding $2m \cdot 64 + k$.
   - For residue limb counts `n > DefaultFermatRecLimbs` (`704` limbs), pointwise products recurse via bump-hosted negacyclic FFT (`selectNegacyclicFFTParams`, falling back to cyclic Fermat FFT when $v_2(n) < 2$ or `targetK - k > 2`), yielding $O(n \log n \log \log n)$ bit complexity.

3. **Tier 3 (`internal/arith/ntt_*.go`)**:
   - 3-prime 64-bit Residue Number System (RNS) [[16]](../REFERENCES.md#ref-16), [[17]](../REFERENCES.md#ref-17), [[18]](../REFERENCES.md#ref-18):
     - $P_1 = 2^{64} - 2^{32} + 1$ (Goldilocks, $g_1 = 7$, $v_2 = 32$)
     - $P_2 = 2^{64} - 2^{40} + 1$ (Solinas, $g_2 = 19$, $v_2 = 40$)
     - $P_3 = 2^{64} - 241 \cdot 2^{32} + 1$ ($g_3 = 7$, $v_2 = 32$, Montgomery arithmetic with $R = 2^{64}$)
   - All three moduli satisfy $3 \mid (P_i - 1)$ and $5 \mid (P_i - 1)$, supporting `5-smooth` transform lengths $N = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5\}$, $k \in [10, 32]$). Because $P_1 P_2 P_3 \approx 2^{192}$, any convolution of length $N \le 5 \cdot 2^{32}$ over 64-bit limbs satisfies $N \cdot (2^{64} - 1)^2 \ll P_1 P_2 P_3$ without wraparound.
   - Each prime transform uses a 4-step Bailey decomposition (`rows = 2^{\lfloor k/2 \rfloor}`, `m = 2^{\lceil k/2 \rceil}`, `cols = r_0 m`) with `16`-column strip-mined column transforms (`nttColStripWidth = 16`, `nttTilePad = 8` cache-set padding) and L2-fused row forward/pointwise/inverse passes, accelerated by **20** `amd64` BMI2/ADX (`0` AVX-512 `zmm`) and **20** `arm64` kernels.
   - Reconstruction runs a 2-pass parallel 192-bit Garner CRT (`nttGarnerChunkWords = 65,536`: independent chunk-local carry + sequential inter-chunk carry propagation) directly into `[]uint64`. Modular arithmetic and 192-bit Garner CRT carry invariants are formally verified in Z3 `QF_BV` (`formal/smt/ntt_arith.smt2`, `formal/smt/garner_192.smt2`).
   - **Direct vs Compact Karatsuba `N/2`**:
     - `SqrNTT` always executes Direct with a single transform buffer `work` (`tp.n`), releasing `x` via `freeX` immediately after Prime 3 column load.
     - `MulNTTFinal(..., compact=false)` (Direct) holds two transform buffers (`buf1`, `buf2`), drops `buf2` after Prime 2 when `outLen64 > 16 << 20` limbs, and releases `x`/`y` sequentially during Prime 3.
     - `MulNTTFinal(..., compact=true)` (`mulNTTCompactTo`) splits operands at `half = (max(len(x), len(y)) + 1) / 2` (falling back to Direct if `half < 64` or either operand `<= half`), executes three half-size Direct NTTs (`z0 = x0*y0`, `z1 = (x0+x1)(y0+y1) - z0`, `z2 = x1*y1`, `zMid = z1 - z2`), and releases `x`/`y` and temporary half-sums eagerly to cut peak RAM from `40.511 GiB` to `28.335 GiB` at `F(100B)`.

## FFT Routing

**Canonical description of multiplication routing in `internal/arith` and `internal/fib`:**

| Regime | Condition | Engine Path | Typical Range ($F(n)$) |
|---|---|---|---|
| **1. Tier 1 Karatsuba** | Operand `BitLen <= FFTThreshold` (`220,000` bits uniformly on 64-bit and 32-bit targets) | `Engine.Mul` / `Sqr` → `mulTier1` / `sqrTier1` (`11` `amd64` / `10` `arm64` / `10` pure-Go kernels) | `n < 633,790` (`fast`), `n < 841,183` (`matrix`) |
| **2. Tier 2 Fermat FFT** | Above `FFTThreshold` and combined limbs `< NTTThresholdLimbs` (`192 << 20` limbs) | `Engine.Mul` / `Sqr` / `MulFFT` / `SqrFFT` (`fftmulTo`/`fftsqrTo`) or caller-driven `FermatPlan` + `Bump` (recursive negacyclic above `704` limbs) | `633,790 <= n <= ~18.56B` (`1M`..`10B`) |
| **3. Tier 3 3-Prime NTT** | Combined limbs `>= NTTThresholdLimbs` (`192 << 20` = `201,326,592` limbs = `1,536 MiB`) | `Engine.MulNTTFinal` / `SqrNTT` (**Direct** by default or `MemoryLimitBytes >= 48 GiB`; **Compact** Karatsuba `N/2` on `MulNTTFinal` when `0 < MemoryLimitBytes < 48 GiB`) | `n > ~18.56B` (`50B`, `100B`) |

### Routing & Concurrency Invariants

- **Exact Tier 1 → Tier 2 operand gates**:
  - `Engine.Mul` activates Tier 2 when `opts.ForceFFT || (thresh > 0 && x.BitLen() > thresh && y.BitLen() > thresh)` (both operands must exceed `thresh`); `Engine.Sqr` activates when `opts.ForceFFT || (thresh > 0 && x.BitLen() > thresh)`.
  - `internal/fib` checks `max(fkBits, fk1Bits) > opts.FFTThreshold` on interior `fast` steps, `s.fk.BitLen() > opts.FFTThreshold` on final `fast` steps, and `maxBitLenMatrix(m1) > fftThreshold && maxBitLenMatrix(m2) > fftThreshold` in `shouldUseMatrixFFT` (and `b, d > fftThreshold` in `squareFibPowerMatrix`).
  - `Options.FFTThreshold > 0` applies directly without any hidden word floor.
- **Tri-state thresholds**: `0` selects defaults (`DefaultFFTThresholdBits = 220_000`, `DefaultNTTThresholdLimbs = 192 << 20`); `ThresholdDisabled` (`-1`) explicitly disables parallelism or FFT (`StrassenThreshold < 0` is rejected by `Options.Validate()`).
- **Outer vs inner parallelism**:
  - Outer parallelism in `internal/fib` for FFT steps is enabled **only for Tier 2 Fermat FFT** inside `(1,000,000, 4,000,000]` bits (`shouldParallelizeFast` checks `maxBitLen > FFTThreshold`; `shouldParallelizeMatrix` checks `minOpBits > FFTThreshold`).
  - **Tier 3 NTT steps never run outer-parallel** in `fast` or `matrix`: each `SqrNTT` / `MulNTTFinal` runs sequentially at the outer level so `*arith.Engine` saturates all cores internally via `Workers` and lock-free `workersInUse` while minimizing peak RAM.
- **Compact NTT scope**: `shouldUseCompactNTT` triggers when `0 < MemoryLimitBytes < CompactNTTMemoryThreshold` (`48 << 30` = `48 GiB`) and applies to `MulNTTFinal` (`SqrNTT` is always Direct).
- **Transform caching**: `matrix` uses stack-backed `LocalFFTCache` (`[14]` inline entries + dynamic `overflow` slice in `internal/arith/fft_plan.go`) strictly inside `executeMatrixFFTProducts` (matrix multiplications, not squarings); `fast` invokes `FermatPlan`, `SqrNTT`, and `MulNTTFinal` directly with zero global transform cache.
