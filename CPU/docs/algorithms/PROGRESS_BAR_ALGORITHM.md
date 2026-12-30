# Progress Bar Algorithm for O(log n) Algorithms

## Mathematical Model

For binary doubling and matrix exponentiation algorithms (`internal/fib/progress.go`), operand sizes double at each step, so multiplication work grows approximately by a factor of $4$ toward the least significant bit:

$$
\text{progress}(i) = \frac{4^{-i} - 4^{-\text{numBits}}}{1 - 4^{-\text{numBits}}}
$$

Evaluating with negative exponents keeps all intermediate values in $(0, 1]$, preventing `float64` overflow for any `numBits >= 512`.

## Implementation (`internal/fib/progress.go`)

- `stepProgress(i, numBits int) float64` clamps results strictly to `[0.0, 1.0]` and returns `1.0` when `i <= 0` or `numBits <= 0`.
- `reportStepProgress(reporter ProgressFunc, lastReported *float64, i, numBits int)` enforces a `1%` (`0.01`) delta threshold while always emitting the first (`i == numBits - 1`) and final (`i == 0`) steps.
- `StreamRange` and `StreamIndices` (`internal/fib/stream.go`) advance linearly over rolling buffers and emit progress proportionally by term index rather than $4^i$.
