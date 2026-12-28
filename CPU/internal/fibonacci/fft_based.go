package fibonacci

import (
	"context"
	"math/big"
	"runtime"

	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// FFTBasedCalculator is a specialized Fibonacci calculator that uses the Fast
// Doubling algorithm, but with a significant modification: it exclusively relies
// on FFT-based multiplication for all big.Int operations.
//
// Unlike the FastDoublingCalculator calculator, which adaptively switches
// between standard and FFT-based multiplication, this implementation uses
// the FFT doubling step for every multiplication, regardless of the numbers'
// size. This makes it a tool for benchmarking the FFT path in isolation.
//
// It is NOT the faster calculator at the sizes the repo measures: in
// docs/audits/bench-baseline.txt the medians are FFTBased 5.13 ms vs
// FastDoubling 3.15 ms at F(1M), and 29.1 ms vs 23.9 ms at F(10M). Any
// crossover where forcing FFT at every size pays off lies beyond F(10M) and
// is unmeasured here — so "use this for very large n" is a hypothesis, not a
// result.
type FFTBasedCalculator struct {
	// stateCache pins the last released CalculationState (with its bound arena
	// and FFT bump allocator) in a GC-immune atomic slot shared with
	// FastDoublingCalculator so repeated calls reuse buffers without
	// reallocating the arena (PERF-07, ANOM-11).
	stateCache
}

// Name returns the name of the algorithm, indicating its reliance on FFT.
//
// Returns:
//   - string: The name of the algorithm.
func (c *FFTBasedCalculator) Name() string {
	return "FFT-Based Doubling"
}

// CalculateCore computes F(n) using the Fast Doubling algorithm, with all
// multiplications performed via FFT.
//
// This implementation uses the DoublingFramework with FFTOnlyStrategy to
// consistently use FFT-based multiplication for all operations, regardless
// of operand size. That makes it a way to exercise the FFT path in isolation;
// it is not the faster calculator at any size the repo measures (see the type
// doc above).
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation (ParallelThreshold honored;
//     FFTThreshold is ignored because FFT is forced on every step).
//
// Returns:
//   - *big.Int: The calculated Fibonacci number.
//   - error: An error if one occurred (e.g., context cancellation).
func (c *FFTBasedCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error) {
	// acquireStateForN reuses (or grows) the state's bound arena and FFT bump
	// scratch via the per-calculator cache slot, falling back to the shared
	// pool. On success releaseStateWithResult hands off a detached heap final
	// result zero-copy, or deep-copies an arena-aliased result out before
	// releasing the state (PERF-02, PERF-07, ANOM-11).
	s := c.acquireStateForN(n)

	// Normalize options so ParallelThreshold defaults match FastDoublingCalculator
	// and ExecuteDoublingLoop can parallelize FFT transforms when operand sizes
	// fall in (ParallelFFTThreshold, ParallelFFTMaxBits] (PERF-04, PERF-07, ANOM-11).
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0

	// Use framework with FFT-only strategy
	strategy := &FFTOnlyStrategy{}
	framework := NewDoublingFramework(strategy)

	raw, err := framework.ExecuteDoublingLoop(ctx, reporter, n, normalizedOpts, s, useParallel)
	if err != nil {
		c.releaseState(s)
		return nil, err
	}
	return c.releaseStateWithResult(s, raw), nil
}

func (c *FFTBasedCalculator) calculateSequenceCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error) {
	s := c.acquireStateForN(n)
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0
	framework := NewDoublingFramework(&FFTOnlyStrategy{})

	seqRes, err := framework.ExecuteDoublingLoopSequence(ctx, reporter, n, normalizedOpts, s, useParallel)
	if err != nil {
		c.releaseState(s)
		return SequenceResult{}, err
	}
	return c.releaseStateWithSequenceResult(s, seqRes), nil
}
