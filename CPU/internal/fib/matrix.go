package fib

import (
	"context"
	"fmt"
	"math/bits"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func shouldParallelizeMatrix(opts Options, minOpBits, maxOpBits int) bool {
	if opts.ParallelThreshold <= 0 {
		return false
	}
	if opts.FFTThreshold > 0 && minOpBits > opts.FFTThreshold {
		return maxOpBits > parallelFFTThreshold && maxOpBits <= parallelFFTMaxBits
	}
	return maxOpBits > opts.ParallelThreshold
}

func squareFibPower(ctx context.Context, eng *arith.Engine, dest, mat *matrix, state *matrixState, stepIdx int, inParallel bool, fftThreshold int) error {
	if stepIdx == 0 {
		state.knownFibDet = -1
	} else {
		state.knownFibDet = 1
	}
	defer func() { state.knownFibDet = 0 }()
	return squareSymmetricMatrix(ctx, eng, dest, mat, state, inParallel, fftThreshold)
}

func multiplyFinalMatrixEntry(ctx context.Context, eng *arith.Engine, state *matrixState, inParallel bool, fftThreshold int) error {
	if shouldUseMatrixFFT(state.res, state.p, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: &state.t1, x: &state.res.a, y: &state.p.a}
		state.fftProds[1] = matrixFFTProduct{dst: &state.t2, x: &state.res.b, y: &state.p.c}
		if err := executeMatrixFFTProducts(ctx, eng, state, state.fftProds[:2], inParallel, fftThreshold); err != nil {
			return err
		}
		state.res.a.add(&state.t1, &state.t2)
		return nil
	}

	state.mulTasks[0] = matrixMulTask{dst: &state.t1, a: &state.res.a, b: &state.p.a, fftThreshold: fftThreshold}
	state.mulTasks[1] = matrixMulTask{dst: &state.t2, a: &state.res.b, b: &state.p.c, fftThreshold: fftThreshold}
	if err := executeMatrixMulTasks(ctx, eng, state.mulTasks[:2], inParallel, state.compactNTT); err != nil {
		return err
	}
	state.res.a.add(&state.t1, &state.t2)
	return nil
}

func executeMatrixStep(ctx context.Context, eng *arith.Engine, state *matrixState, resInitialized *bool, stepIdx int, bitSet, isLast, useParallel bool, opts Options) error {
	if bitSet && !*resInitialized {
		state.res, state.p = state.p, state.res
		*resInitialized = true
		if !isLast {
			resBits := maxBitLenMatrix(state.res)
			inParallel := useParallel && shouldParallelizeMatrix(opts, resBits, resBits)
			if err := squareFibPower(ctx, eng, state.p, state.res, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
				return fmt.Errorf("matrix squaring failed: %w", err)
			}
		}
		return nil
	}

	if bitSet {
		resBits := maxBitLenMatrix(state.res)
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, min(resBits, pBits), max(resBits, pBits))
		if isLast && opts.Sequence == SequenceFib {
			if err := multiplyFinalMatrixEntry(ctx, eng, state, inParallel, opts.FFTThreshold); err != nil {
				return fmt.Errorf("final matrix multiplication failed: %w", err)
			}
			return nil
		}
		if err := multiplyMatrices(ctx, eng, state.tempMatrix, state.res, state.p, state, inParallel, opts.FFTThreshold, opts.StrassenThreshold); err != nil {
			return fmt.Errorf("matrix multiplication failed: %w", err)
		}
		state.res, state.tempMatrix = state.tempMatrix, state.res
	}

	if !isLast {
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, pBits, pBits)
		if err := squareFibPower(ctx, eng, state.tempMatrix, state.p, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
			return fmt.Errorf("matrix squaring failed: %w", err)
		}
		state.p, state.tempMatrix = state.tempMatrix, state.p
	}
	return nil
}

func (r *Runner) calculateMatrix(ctx context.Context, n uint64, opts Options, onProgress ProgressFunc) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("matrix exponentiation canceled before start: %w", err)
	}
	if n == 0 {
		if onProgress != nil {
			onProgress(1.0)
		}
		return trySmallFromZero(opts.Sequence), nil
	}

	releaseLarge := r.reserveLargeCapForN(n)
	defer releaseLarge()

	state := r.acquireMatrixState()
	defer r.releaseMatrixState(state)
	state.compactNTT = shouldUseCompactNTT(opts.MemoryLimitBytes)

	exponent := n - 1
	numBits := bits.Len64(exponent)
	useParallel := r.eng.Workers() > 1 && opts.ParallelThreshold > 0
	lastReported := -1.0
	resInitialized := false

	for i := range numBits {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("matrix exponentiation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		bitSet := (exponent>>i)&1 == 1
		isLast := i == numBits-1
		if err := executeMatrixStep(ctx, r.eng, state, &resInitialized, i, bitSet, isLast, useParallel, opts); err != nil {
			return Result{}, fmt.Errorf("matrix step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		reportStepProgress(onProgress, &lastReported, numBits-1-i, numBits)
	}
	if numBits == 0 && onProgress != nil {
		onProgress(1.0)
	}

	if opts.Sequence == SequenceFib {
		fibOut := arith.Trim(state.res.a.abs)
		state.res.a.abs = nil
		return Result{Fib: fibOut}, nil
	}

	lucasOut := buildFinalEvenOperand(r.eng, state.res.a.abs, state.res.b.abs)
	if opts.Sequence == SequenceLucas {
		return Result{Lucas: lucasOut}, nil
	}
	fibOut := arith.Trim(state.res.a.abs)
	state.res.a.abs = nil
	return Result{Fib: fibOut, Lucas: lucasOut}, nil
}
