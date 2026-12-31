# Progress Bar & ETA Algorithm for $O(\log n)$ Algorithms

> **Scope**: Weighted step-progress model (`internal/fib/progress.go`) and CLI progress aggregation, EWMA ETA estimation, interactive terminal bar, and structured stderr `[worker]` protocol (`internal/cli/progress.go`)
> **See also**: [FAST_DOUBLING.md](FAST_DOUBLING.md), [MATRIX.md](MATRIX.md), [ARCH.md §6](../ARCH.md#6-data-flow-cli-input-to-final-result)

## Mathematical Model

For binary doubling and matrix exponentiation (`internal/fib/progress.go`), operand sizes double at each step, so per-step multiplication work grows rapidly toward the least significant bit (by a factor of $4$ in the schoolbook regime, forming a conservative convex envelope across Karatsuba, Fermat FFT, and NTT so progress never stalls on the final steps):

$$
\text{progress}(i) = \frac{4^{-i} - 4^{-\text{numBits}}}{1 - 4^{-\text{numBits}}}
$$

Evaluating with negative exponents $4^{-i}$ keeps every intermediate value in $[0, 1]$, preventing IEEE-754 `float64` overflow for any `numBits >= 512` (where $4^{512} = 2^{1024} = +\infty$). For large $i \ge 538$, $4^{-i}$ underflows smoothly to `0.0` with `denom = 1.0`, yielding finite values in `[0.0, 1.0]` with zero `NaN` or `Inf`.

### Algorithm Step Mapping

- **Fast Doubling (`internal/fib/fast.go`)**: iterates MSB→LSB (`i = startBit .. 0`) and passes `i` directly (`i == 0` maps to `1.0`). Because `lastReported` starts at `-1.0`, the first post-prefix step always emits even when `advanceUint64Prefix` skips top bits.
- **Matrix Exponentiation (`internal/fib/matrix.go`)**: iterates LSB→MSB (`i = 0 .. numBits - 1`) and passes the remaining-bit index `numBits - 1 - i` so progress advances monotonically from `0` toward `1.0`.
- **Small fast paths**: `trySmallSequence` (`n <= 93` `fib`, `n <= 92` `lucas`/`pair`) and `numBits == 0` emit `1.0` directly.

## Core Emission & Throttling (`internal/fib/progress.go`)

- `stepProgress(i, numBits int) float64` returns `1.0` when `numBits <= 0` or `i <= 0`, clamps `i >= numBits` to `numBits` (`0.0`), and clamps the final output strictly to `[0.0, 1.0]`.
- `reportStepProgress(reporter ProgressFunc, lastReported *float64, i, numBits int)` is nil-safe and enforces a `1%` (`progressReportThreshold = 0.01`) coalescing delta while unconditionally emitting the first (`i == numBits - 1`) and final (`i == 0`) steps.
- **Streaming APIs (`internal/fib/stream.go`)**: `StreamRange` (contiguous rolling-buffer iteration, `0` alloc/term) and `StreamIndices` (`indexCursor` with opportunistic additive stepping for `delta <= 64`) do **not** accept a `ProgressFunc` or emit progress callbacks (`indexCursor.resolve` passes `nil` to `Runner.Calculate`).

## CLI Aggregation, ETA & Stderr Protocol (`internal/cli/progress.go`)

### 1. Multi-Algorithm Aggregator & EWMA ETA (`progressAggregator`)

`progressAggregator` maintains one `[0.0, 1.0]` slot per active calculator (`1` for `-algo fast`/`matrix`, `2` for `-algo all`), ignores out-of-range indices and `NaN`/`Inf`, and averages all slots (`calculateAverage`).

ETA estimation (`recomputeETA` and `capETA`):
- **Warm-up guard**: no rate is estimated while `elapsed < 100ms` or `frac <= 0.001`.
- **Sampling gate**: updates only when `dt = now.Sub(lastUpdate).Seconds() > 0.05` (`50ms`) and `delta = frac - lastProgress > 0`.
- **EWMA smoothing ($\alpha = 0.3$)**: initializes `progressRate = frac / elapsed.Seconds()`, then smooths subsequent updates via:
  $$r_t = 0.7\, r_{t-1} + 0.3\, \frac{\Delta \text{frac}}{\Delta t}$$
- **Capping**: $\text{ETA} = \min\!\left(\frac{1 - \text{frac}}{r_t},\; 24\text{h}\right)$ (`maxETADuration = 24 * time.Hour`). Returns `0` (rendered as `"calculating..."`) while `rate <= 0` or `frac >= 1.0`.

### 2. Interactive Terminal Progress Bar (`displayProgress`)

- Refreshes every `200ms` (`progressRefreshRate`) with a 10-frame Braille spinner (`⠋..⠏`), a `40`-character bar (`progressBarWidth = 40`, `█`/`░`), label `"Progress"` (single algorithm) or `"Avg progress"` (`-algo all`), and space-padded `\r` redraws (`progressLine`).
- On channel close, clears the transient line and prints a clean final line (`ETA: < 1s` on completion, `ETA: N/A (interrupted)` if `finalProgress < 1.0`).
- Suppressed (channel drained silently) when `-quiet`, raw binary/scientific stdout (`-format bin|sci` without `-o`), or `-machine` is active without `-progress-stderr`.

### 3. Structured Stderr Protocol (`StderrProgressReporter`, `-progress-stderr`)

Activated when `-progress-stderr` is set and `N >= MinStderrProgressIndex` (`1,000,000`), leaving `stdout` untouched (compatible with `-machine -q` and external orchestrators):

- Maps average fraction to a discrete step in `1..totalSteps` where `totalSteps = bits.Len64(n)` (or `1` if `n == 0`) via `progressFractionToStep` (`math.Round(fraction * totalSteps)`, clamped to `[1, totalSteps - 1]` for `0 < fraction < 1` and `totalSteps` for `fraction >= 1.0`).
- **Strict monotonicity & `200ms` throttle**: emits `[worker] phase=doubling step=<s>/<t> elapsed=<ms>ms` only when `step > lastStep` **and** (`!emittedAny` or `step == totalSteps` or `now.Sub(lastEmit) >= StderrProgressInterval` [`200ms`]).
- Guarantees a final `step=<t>/<t>` emission on drain whenever `maxObserved >= 1.0 && lastStep < totalSteps`.
- When cryptographic attestation (`-cert-out` / `-compare-cert`) completes, `internal/cli/run.go` emits `[worker] phase=cert step=1/1 elapsed=<ms>ms`.

## Verification

- **Unit tests (`internal/fib/types_budget_test.go`, `TestProgress4Adic`)**: verifies nil safety, `0.01` coalescing, strict monotonicity, final `1.0`, and finite non-`NaN` output at `numBits = 10,000`.
- **Fuzzing (`internal/fib/fuzz_test.go`, `FuzzProgressMonotonicity`)**: fuzzes `Runner.Calculate` to verify $0 \le p_k \le p_{k+1} \le 1$ and final $p = 1.0$.
