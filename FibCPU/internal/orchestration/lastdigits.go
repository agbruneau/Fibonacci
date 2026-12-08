package orchestration

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/clock"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

// LastDigitsResult holds the outcome of a partial Fibonacci computation
// limited to the last K decimal digits.
type LastDigitsResult struct {
	// Value is F(n) mod 10^k. It is in [0, 10^k).
	Value *big.Int
	// Digits is Value formatted as a fixed-width string of length k,
	// zero-padded on the left.
	Digits string
	// Duration is the wall-clock time spent computing Value.
	Duration time.Duration
}

// ComputeLastDigits computes the last k decimal digits of F(n) using modular
// arithmetic. It uses O(k) memory regardless of n.
//
// The function is pure with respect to I/O: it performs no printing, no
// signal handling and no logging. The provided context is checked before the
// computation begins and propagated to the modular calculator
// (FastDoublingMod), which re-checks it at each doubling iteration — timeout
// and Ctrl-C therefore interrupt the computation with at most one iteration
// of overshoot, even for large k.
//
// Returns:
//   - LastDigitsResult: The result, including a pre-formatted zero-padded string.
//   - error: An error if k <= 0, or if the modular computation fails (including
//     ctx cancellation).
func ComputeLastDigits(ctx context.Context, n uint64, k int) (LastDigitsResult, error) {
	if k <= 0 {
		return LastDigitsResult{}, fmt.Errorf("last-digits count must be > 0, got %d", k)
	}

	if err := ctx.Err(); err != nil {
		return LastDigitsResult{}, err
	}

	// modulus = 10^k. k is bounded by user input; treat as an int64 exponent.
	mod := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(k)), nil)

	start := clock.Now()
	value, err := fibonacci.FastDoublingMod(ctx, n, mod)
	elapsed := clock.Since(start)

	if err != nil {
		return LastDigitsResult{}, err
	}

	return LastDigitsResult{
		Value:    value,
		Digits:   fmt.Sprintf("%0*s", k, value.String()), // zero-padded on the left to exactly k digits
		Duration: elapsed,
	}, nil
}
