package orchestration

import (
	"context"
	"fmt"
	"math/big"
	"strings"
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

	// modulus = 10^k. Check context between squarings for large k so timeout
	// or cancellation is honored promptly even before FastDoublingMod begins.
	mod, err := pow10WithContext(ctx, k)
	if err != nil {
		return LastDigitsResult{}, err
	}

	start := clock.Now()
	value, err := fibonacci.FastDoublingMod(ctx, n, mod)
	elapsed := clock.Since(start)

	if err != nil {
		return LastDigitsResult{}, err
	}

	// FormatDecimal uses subquadratic base-10 conversion for large k instead
	// of math/big's O(k^2) String().
	digits := FormatDecimal(value)
	if len(digits) < k {
		digits = strings.Repeat("0", k-len(digits)) + digits
	}

	return LastDigitsResult{
		Value:    value,
		Digits:   digits,
		Duration: elapsed,
	}, nil
}

const pow10DirectLimit = 10_000

// pow10WithContext computes 10^k, checking ctx.Err() at each squaring step
// when k is large.
func pow10WithContext(ctx context.Context, k int) (*big.Int, error) {
	if k < pow10DirectLimit {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(k)), nil), nil
	}
	res := big.NewInt(1)
	base := big.NewInt(10)
	exp := k
	for exp > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if exp&1 == 1 {
			res.Mul(res, base)
		}
		exp >>= 1
		if exp > 0 {
			base.Mul(base, base)
		}
	}
	return res, nil
}
