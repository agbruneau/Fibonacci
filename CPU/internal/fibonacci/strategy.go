// This file defines the multiplication strategy abstraction to eliminate code
// duplication between different calculator implementations.

package fibonacci

import (
	"context"
	"fmt"
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// Multiplier defines pure multiplication and squaring operations used in
// Fibonacci calculations. Different implementations can choose between
// standard math/big, FFT, or other multiplication algorithms.
//
// This is the narrow interface: consumers that only need Multiply/Square
// should depend on Multiplier rather than the wider DoublingStepExecutor.
type Multiplier interface {
	// Multiply computes x * y and stores the result in z (which may be reused).
	// The result is returned, which may be z or a new *big.Int.
	//
	// Parameters:
	//   - z: The destination big.Int (may be nil or reused).
	//   - x: The first operand.
	//   - y: The second operand.
	//   - opts: Configuration options.
	//
	// Returns:
	//   - *big.Int: The product of x and y.
	//   - error: An error if the calculation failed.
	Multiply(z, x, y *big.Int, opts Options) (*big.Int, error)

	// Square computes x * x and stores the result in z (which may be reused).
	// Squaring is optimized compared to general multiplication.
	//
	// Parameters:
	//   - z: The destination big.Int (may be nil or reused).
	//   - x: The operand to square.
	//   - opts: Configuration options.
	//
	// Returns:
	//   - *big.Int: The square of x.
	//   - error: An error if the calculation failed.
	Square(z, x *big.Int, opts Options) (*big.Int, error)

	// Name returns a descriptive name for the strategy.
	Name() string
}

// DoublingStepExecutor extends Multiplier with a doubling-step-aware execution
// method. Consumers that need the full doubling step (which combines multiple
// multiplications with algorithm-specific optimizations like FFT transform
// reuse) should depend on this interface.
type DoublingStepExecutor interface {
	Multiplier

	// ExecuteStep performs a complete doubling step calculation:
	// F(2k) = F(k) * (2*F(k+1) - F(k))
	// F(2k+1) = F(k+1)^2 + F(k)^2
	//
	// This specialized method allows strategies to optimize the doubling step
	// by reusing temporary results or transformations (e.g., FFT transforms).
	//
	// Parameters:
	//   - ctx: The context for cancellation checking between multiplications.
	//   - s: The calculation state containing operands and temporaries.
	//   - opts: Configuration options.
	//   - inParallel: Whether to execute multiplications in parallel.
	//
	// Returns:
	//   - error: An error if the calculation failed.
	ExecuteStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error

	// ExecuteFinalStep computes only F(n) on the final doubling iteration
	// (i == 0), writing the result into s.FK and discarding F(n+1). Because
	// the final step dominates the geometric cost of Fast Doubling, computing
	// F(2k) = F(k)*(2*F(k+1)-F(k)) with 1 multiplication (nOdd == false) or
	// F(2k+1) = F(k+1)^2 + F(k)^2 with 2 squarings (nOdd == true) avoids
	// computing the unused F(n+1) term (PERF-08).
	ExecuteFinalStep(ctx context.Context, s *CalculationState, nOdd bool, opts Options, inParallel bool) error
}

// takahashiStepExecutor is an internal extension implemented by both
// AdaptiveStrategy and FFTOnlyStrategy to execute Takahashi's 2-squaring
// recurrence on the (a, c) = (F(k), F(k-1)) invariant (2 squarings per
// interior bit, 1 multiplication on the final bit for both even and odd n).
// Adopted everywhere per ADR-0015 D2 verdict (a) (see
// docs/audits/bench-takahashi-2026-12.txt); keeping it as an internal
// extension preserves the exported DoublingStepExecutor contract
// (REQ-PERF-02, PERF-09).
type takahashiStepExecutor interface {
	executeTakahashiStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error
	executeTakahashiFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool) error
}

// AdaptiveStrategy uses smartMultiply and smartSquare to adaptively choose
// between math/big and FFT-based multiplication based on operand sizes
// and thresholds.
type AdaptiveStrategy struct{}

// Name returns the name of the adaptive strategy.
func (s *AdaptiveStrategy) Name() string {
	return "Adaptive (math/big + FFT)"
}

// Multiply performs adaptive multiplication using smartMultiply.
func (s *AdaptiveStrategy) Multiply(z, x, y *big.Int, opts Options) (*big.Int, error) {
	return smartMultiply(z, x, y, opts.FFTThreshold)
}

// Square performs adaptive squaring using smartSquare.
func (s *AdaptiveStrategy) Square(z, x *big.Int, opts Options) (*big.Int, error) {
	return smartSquare(z, x, opts.FFTThreshold)
}

// ExecuteStep performs a doubling step, choosing between standard logic
// and optimized FFT transform reuse based on operand size.
func (s *AdaptiveStrategy) ExecuteStep(ctx context.Context, state *CalculationState, opts Options, inParallel bool) error {
	// If operands are large enough for FFT, use specialized reuse logic
	if opts.FFTThreshold > 0 && state.FK1.BitLen() > opts.FFTThreshold {
		return executeDoublingStepFFT(ctx, state, opts, inParallel)
	}
	// Fallback to standard doubling step multiplication
	return executeDoublingStepMultiplications(ctx, s, state, opts, inParallel)
}

// ExecuteFinalStep computes only F(n) on the final doubling iteration, routing
// to the specialized FFT final step above FFTThreshold and to the 1-multiply /
// 2-squaring math/big path below it (PERF-08).
func (s *AdaptiveStrategy) ExecuteFinalStep(ctx context.Context, state *CalculationState, nOdd bool, opts Options, inParallel bool) error {
	if opts.FFTThreshold > 0 && state.FK1.BitLen() > opts.FFTThreshold {
		return executeFinalDoublingStepFFT(ctx, state, nOdd, inParallel)
	}
	return executeFinalDoublingStepMultiplications(ctx, s, state, nOdd, opts, inParallel)
}

// executeTakahashiStep computes T1 = a^2 and T2 = c^2 for Takahashi's
// 2-squaring recurrence, routing to the 4-transform FFT path once a = F(k)
// exceeds FFTThreshold (PERF-09).
func (s *AdaptiveStrategy) executeTakahashiStep(ctx context.Context, state *CalculationState, opts Options, inParallel bool) error {
	if opts.FFTThreshold > 0 && state.FK.BitLen() > opts.FFTThreshold {
		return executeTakahashiStepFFT(ctx, state, inParallel)
	}
	return executeTakahashiStepMultiplications(ctx, s, state, opts, inParallel)
}

// executeTakahashiFinalStep computes F(n) in 1 multiplication for both even
// and odd n on the final bit, routing to the 3-transform FFT product once
// a = F(k) exceeds FFTThreshold (PERF-04, PERF-09, ANOM-07).
func (s *AdaptiveStrategy) executeTakahashiFinalStep(ctx context.Context, state *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool) error {
	if opts.FFTThreshold > 0 && state.FK.BitLen() > opts.FFTThreshold {
		return executeTakahashiFinalStepFFT(ctx, state, nOdd, signMinus, opts.MemoryLimitBytes, inParallel)
	}
	// Clear FFTThreshold on the sub-FFT branch so odd-n operands (2*a-c, 2*a+c)
	// just above a's bit length stay on math/big instead of silently entering
	// bigfft.MulTo + TransformCache (ANOM-07).
	subFFTOpts := opts
	subFFTOpts.FFTThreshold = 0
	return executeTakahashiFinalStepMultiplications(s, state, nOdd, signMinus, subFFTOpts)
}

// FFTOnlyStrategy forces FFT-based multiplication for all operations,
// regardless of operand size. This is useful for benchmarking FFT performance
// or for very large numbers where FFT is always optimal.
type FFTOnlyStrategy struct{}

// Name returns the name of the FFT-only strategy.
func (s *FFTOnlyStrategy) Name() string {
	return "FFT-Only"
}

// Multiply performs FFT-based multiplication. When z != nil it writes directly
// into z via bigfft.MulTo (reusing z's buffer), avoiding the fresh allocation +
// O(n) copy that mulFFT() plus a manual copy into z would incur. bigfft.MulTo
// applies the same getFFTThreshold gate (and math/big fallback + sign
// handling) as mulFFT, so the result is identical. A3-03.
func (s *FFTOnlyStrategy) Multiply(z, x, y *big.Int, _ Options) (*big.Int, error) {
	if z == nil {
		res, err := mulFFT(x, y)
		if err != nil {
			return nil, fmt.Errorf("FFT multiplication failed: %w", err)
		}
		return res, nil
	}
	if minWords := bigfft.FFTThresholdWords(); len(x.Bits()) > minWords && len(y.Bits()) > minWords {
		warmFFTPoolsForOperandBits(avgOperandBits(x.BitLen(), y.BitLen()), 0)
	}
	res, err := bigfft.MulTo(z, x, y)
	if err != nil {
		return nil, fmt.Errorf("FFT multiplication failed: %w", err)
	}
	return res, nil
}

// Square performs FFT-based squaring. When z != nil it writes directly into z
// via bigfft.SqrTo, avoiding the fresh allocation + O(n) copy. A3-03.
func (s *FFTOnlyStrategy) Square(z, x *big.Int, _ Options) (*big.Int, error) {
	if z == nil {
		res, err := sqrFFT(x)
		if err != nil {
			return nil, fmt.Errorf("FFT squaring failed: %w", err)
		}
		return res, nil
	}
	if len(x.Bits()) > bigfft.FFTThresholdWords() {
		warmFFTPoolsForOperandBits(x.BitLen(), 0)
	}
	res, err := bigfft.SqrTo(z, x)
	if err != nil {
		return nil, fmt.Errorf("FFT squaring failed: %w", err)
	}
	return res, nil
}

// ExecuteStep performs a doubling step using FFT transform reuse.
func (s *FFTOnlyStrategy) ExecuteStep(ctx context.Context, state *CalculationState, opts Options, inParallel bool) error {
	return executeDoublingStepFFT(ctx, state, opts, inParallel)
}

// ExecuteFinalStep computes only F(n) on the final doubling iteration using
// the specialized FFT final step (3 transforms + 1 pointwise product when n is
// even, 4 transforms + 2 pointwise squarings when n is odd) (PERF-08).
func (s *FFTOnlyStrategy) ExecuteFinalStep(ctx context.Context, state *CalculationState, nOdd bool, _ Options, inParallel bool) error {
	return executeFinalDoublingStepFFT(ctx, state, nOdd, inParallel)
}

// executeTakahashiStep computes T1 = a^2 and T2 = c^2 via the 4-transform FFT
// squaring step (PERF-09).
func (s *FFTOnlyStrategy) executeTakahashiStep(ctx context.Context, state *CalculationState, _ Options, inParallel bool) error {
	return executeTakahashiStepFFT(ctx, state, inParallel)
}

// executeTakahashiFinalStep computes F(n) via a single 3-transform FFT product
// for both even and odd n (PERF-04, PERF-09).
func (s *FFTOnlyStrategy) executeTakahashiFinalStep(ctx context.Context, state *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool) error {
	return executeTakahashiFinalStepFFT(ctx, state, nOdd, signMinus, opts.MemoryLimitBytes, inParallel)
}
