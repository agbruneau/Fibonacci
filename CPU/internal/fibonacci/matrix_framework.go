// This file contains the common Matrix Exponentiation framework used by the
// MatrixExponentiationCalculator calculator to eliminate code duplication potential.

package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"runtime"

	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// SquareSymmetricMatrixFunc is the function signature for symmetric matrix squaring.
// It is injectable on MatrixFramework for testing purposes.
type SquareSymmetricMatrixFunc func(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error

// MatrixFramework encapsulates the common Matrix Exponentiation algorithm logic.
// The framework manages the binary exponentiation loop and progress reporting.
//
// The SquareFunc field allows injection of a custom symmetric matrix squaring
// function for testing. By default, it uses the optimized squareSymmetricMatrix.
type MatrixFramework struct {
	SquareFunc SquareSymmetricMatrixFunc
}

// NewMatrixFramework creates a new Matrix Exponentiation framework
// with the default squareSymmetricMatrix implementation.
func NewMatrixFramework() *MatrixFramework {
	return &MatrixFramework{
		SquareFunc: squareSymmetricMatrix,
	}
}

// ExecuteMatrixLoop executes the Matrix Exponentiation algorithm loop.
// This encapsulates the common logic for binary exponentiation of the Fibonacci matrix.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//   - state: The matrix state (must be initialized with res=identity, p=base Q).
//
// Returns:
//   - *big.Int: The calculated Fibonacci number F(n).
//   - error: An error if one occurred (e.g., context cancellation).
func (f *MatrixFramework) ExecuteMatrixLoop(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options, state *matrixState) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("matrix exponentiation calculation canceled before start: %w", err)
	}
	if n == 0 {
		return big.NewInt(0), nil
	}

	releaseLargeCap := reserveLargeWordCapForN(n)
	defer releaseLargeCap()

	exponent := n - 1
	numBits := bits.Len64(exponent)
	// Normalize options to ensure consistent default threshold handling
	normalizedOpts := normalizeOptions(opts)
	ctx = withCompactNTT(ctx, shouldUseCompactNTT(normalizedOpts.MemoryLimitBytes))
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0

	lastReportedProgress := -1.0
	resInitialized := false

	for i := 0; i < numBits; i++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("matrix exponentiation calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		// i is a bit index in [0, bits.Len64(exponent)-1] ⊂ [0, 63]; Go accepts
		// a signed shift count, so no uint conversion is needed.
		bitSet := (exponent>>i)&1 == 1
		isLast := i == numBits-1
		if err := f.executeMatrixStep(ctx, state, &resInitialized, i, bitSet, isLast, useParallel, normalizedOpts); err != nil {
			return nil, fmt.Errorf("matrix step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		// Harmonized reporting via common utility function
		// For Matrix Exponentiation, we iterate from LSB (small work) to MSB (large work).
		// However, ReportStepProgress assumes `i` counts down from MSB (large work) to LSB.
		// To correct this, we invert the index passed to ReportStepProgress so that
		// stepIndex becomes `i`, resulting in increasing work values.
		progress.ReportStepProgress(reporter, &lastReportedProgress, numBits-1-i, numBits)
	}
	// Optimization: Avoid copying the entire result by "stealing" res.a from
	// the matrix state. We replace it with a fresh empty big.Int so the state
	// remains valid for pool return via releaseMatrixState. This eliminates an
	// O(n) copy of the result, trading it for a single 24-byte allocation.
	//
	// Why stealing is safe HERE but forbidden in ExecuteDoublingLoop (P1-04):
	// matrixState's big.Ints are independent new(big.Int) allocations — there
	// is no shared arena backing. Once the pointer is detached from the state
	// (the slot is overwritten with a fresh big.Int before pool return),
	// nothing the pool does can touch the stolen value. The doubling state's
	// interior slots, by contrast, alias a state-bound arena whose buffer is
	// Reset() and reused by the next AcquireStateForN, so only an explicitly
	// heap-detached final result (s.detachedResult) can be handed off
	// zero-copy by ReleaseStateWithResult, while arena-aliased slots are
	// deep-copied out (PERF-02).
	result := state.res.a
	state.res.a = new(big.Int)
	return result, nil
}

// shouldParallelizeMatrix determines whether a matrix operation whose operands
// have maximum bit lengths (minOpBits, maxOpBits) should dispatch
// sub-operations concurrently.
//
// For squaring, pass (matBits, matBits). For multiplication m1*m2, pass
// (min(b1, b2), max(b1, b2)): multiplication enters bigfft only when BOTH
// matrices exceed opts.FFTThreshold (matching smartMultiply and
// shouldUseMatrixFFT), so asymmetric products (e.g. bit 20 of F(10M), where
// res is ~387K bits and p is ~728K bits) still execute via single-threaded
// math/big and benefit from parallel Strassen tasks. Once both operands enter
// bigfft, apply the same (ParallelFFTThreshold, ParallelFFTMaxBits]
// (1M..4M-bit) anti-contention window as FastDoubling (PERF-04, PERF-10, ANOM-08).
func shouldParallelizeMatrix(opts Options, minOpBits, maxOpBits int) bool {
	if opts.FFTThreshold > 0 && minOpBits > opts.FFTThreshold {
		return maxOpBits > ParallelFFTThreshold && maxOpBits <= ParallelFFTMaxBits
	}
	parallelThreshold := opts.ParallelThreshold
	if parallelThreshold == 0 {
		parallelThreshold = DefaultParallelThreshold
	}
	return maxOpBits > parallelThreshold
}

// squareFibPower runs f.SquareFunc on Q^(2^stepIdx) with state.knownFibDet set
// to det(Q^(2^stepIdx)) (-1 for stepIdx==0, +1 for stepIdx>=1) and always
// restores state.knownFibDet to 0 afterward (PERF-06).
func (f *MatrixFramework) squareFibPower(
	ctx context.Context,
	dest, mat *matrix,
	state *matrixState,
	stepIdx int,
	inParallel bool,
	fftThreshold int,
) error {
	if stepIdx == 0 {
		state.knownFibDet = -1
	} else {
		state.knownFibDet = 1
	}
	defer func() { state.knownFibDet = 0 }()
	return f.SquareFunc(ctx, dest, mat, state, inParallel, fftThreshold)
}

// executeMatrixStep executes one binary-exponentiation iteration of Q^(n-1):
//   - On the first set bit (*resInitialized == false), res is still the
//     identity matrix I, so I*p = p is assigned in O(1) via pointer swap
//     (avoiding multiplications and any 4-element copy). If more bits follow,
//     the swapped power (now in state.res) is squared directly into state.p
//     (PERF-08).
//   - On the final bit (isLast == true, always set for exponent > 0) when res
//     is already initialized, only the returned top-left entry
//     res.a = res.a*p.a + res.b*p.c is computed via 2 multiplications instead
//     of a full 2x2 matrix product (PERF-08).
func (f *MatrixFramework) executeMatrixStep(
	ctx context.Context,
	state *matrixState,
	resInitialized *bool,
	stepIdx int,
	bitSet, isLast, useParallel bool,
	opts Options,
) error {
	if bitSet && !*resInitialized {
		state.res, state.p = state.p, state.res
		*resInitialized = true
		if !isLast {
			resBits := maxBitLenMatrix(state.res)
			inParallel := useParallel && shouldParallelizeMatrix(opts, resBits, resBits)
			if err := f.squareFibPower(ctx, state.p, state.res, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
				return fmt.Errorf("matrix squaring failed: %w", err)
			}
		}
		return nil
	}

	if bitSet {
		resBits := maxBitLenMatrix(state.res)
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, min(resBits, pBits), max(resBits, pBits))
		if isLast {
			if err := multiplyFinalMatrixEntry(ctx, state, inParallel, opts.FFTThreshold); err != nil {
				return fmt.Errorf("final matrix multiplication failed: %w", err)
			}
			return nil
		}
		if err := multiplyMatrices(ctx, state.tempMatrix, state.res, state.p, state, inParallel, opts.FFTThreshold, opts.StrassenThreshold); err != nil {
			return fmt.Errorf("matrix multiplication failed: %w", err)
		}
		state.res, state.tempMatrix = state.tempMatrix, state.res
	}

	if !isLast {
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, pBits, pBits)
		if err := f.squareFibPower(ctx, state.tempMatrix, state.p, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
			return fmt.Errorf("matrix squaring failed: %w", err)
		}
		state.p, state.tempMatrix = state.tempMatrix, state.p
	}
	return nil
}

// multiplyFinalMatrixEntry computes only the top-left coefficient
// res.a = res.a*p.a + res.b*p.c on the final bit of binary exponentiation,
// cutting the last (most expensive) step down to 2 products and routing FFT
// operands through executeMatrixFFTProducts to reuse state.fftBump and
// localFFTCache (PERF-06, PERF-08).
func multiplyFinalMatrixEntry(ctx context.Context, state *matrixState, inParallel bool, fftThreshold int) error {
	if shouldUseMatrixFFT(state.res, state.p, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: state.t1, x: state.res.a, y: state.p.a}
		state.fftProds[1] = matrixFFTProduct{dst: state.t2, x: state.res.b, y: state.p.c}
		if err := executeMatrixFFTProducts(ctx, state, state.fftProds[:2], inParallel, fftThreshold); err != nil {
			return err
		}
		state.res.a.Add(state.t1, state.t2)
		return nil
	}

	compact := compactNTTFromContext(ctx)
	if inParallel {
		op1 := func() error {
			res, err := smartMultiplyContext(ctx, state.t1, state.res.a, state.p.a, fftThreshold, compact)
			if err != nil {
				return err
			}
			state.t1 = res
			return nil
		}
		op2 := func() error {
			res, err := smartMultiplyContext(ctx, state.t2, state.res.b, state.p.c, fftThreshold, compact)
			if err != nil {
				return err
			}
			state.t2 = res
			return nil
		}
		if err := executeParallel2(ctx, op1, op2); err != nil {
			return err
		}
		state.res.a.Add(state.t1, state.t2)
		return nil
	}

	res1, err := smartMultiplyContext(ctx, state.t1, state.res.a, state.p.a, fftThreshold, compact)
	if err != nil {
		return err
	}
	state.t1 = res1
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled during final matrix multiply: %w", ctxErr)
	}
	res2, err := smartMultiplyContext(ctx, state.t2, state.res.b, state.p.c, fftThreshold, compact)
	if err != nil {
		return err
	}
	state.t2 = res2
	state.res.a.Add(state.t1, state.t2)
	return nil
}
