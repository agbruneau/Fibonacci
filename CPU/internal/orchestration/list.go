package orchestration

import (
	"context"
	"math"
	"math/big"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/clock"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
)

// ListSpec describes a parsed Fibonacci list target: either a contiguous range
// [Start, End] inclusive (IsRange == true) or an explicit ordered list of
// arbitrary indices (IsRange == false).
type ListSpec struct {
	IsRange bool
	Start   uint64
	End     uint64
	Indices []uint64
}

// Count returns the total number of Fibonacci terms in the spec, saturating at
// math.MaxUint64 for the full uint64 range [0, math.MaxUint64].
func (s ListSpec) Count() uint64 {
	if s.IsRange {
		if s.End < s.Start {
			return 0
		}
		if s.Start == 0 && s.End == math.MaxUint64 {
			return math.MaxUint64
		}
		return s.End - s.Start + 1
	}
	return uint64(len(s.Indices))
}

// MaxN returns the largest Fibonacci index requested by the spec.
func (s ListSpec) MaxN() uint64 {
	if s.IsRange {
		return s.End
	}
	var maxN uint64
	for _, n := range s.Indices {
		if n > maxN {
			maxN = n
		}
	}
	return maxN
}

// ListExecutionConfig configures streaming execution of a Fibonacci list.
type ListExecutionConfig struct {
	Spec       ListSpec
	Calculator fibonacci.Calculator
	Opts       fibonacci.Options
	Emit       func(n uint64, words []big.Word) error
}

// ListExecutionResult summarizes a completed list execution.
type ListExecutionResult struct {
	Count    uint64
	Duration time.Duration
}

// ListPairExecutionConfig configures streaming execution of a Fibonacci+Lucas pair list.
type ListPairExecutionConfig struct {
	Spec       ListSpec
	Calculator fibonacci.Calculator
	Opts       fibonacci.Options
	Emit       func(n uint64, fibWords, lucasWords []big.Word) error
}

// ExecuteListPair streams both F(n) and L(n) across a contiguous range or
// arbitrary index list.
func ExecuteListPair(ctx context.Context, cfg ListPairExecutionConfig) (ListExecutionResult, error) {
	start := clock.Now()
	var err error
	if cfg.Spec.IsRange {
		err = fibonacci.ComputeRangePair(ctx, cfg.Spec.Start, cfg.Spec.End, cfg.Opts, cfg.Emit)
	} else {
		err = fibonacci.ComputeIndicesPair(ctx, cfg.Spec.Indices, cfg.Calculator, cfg.Opts, cfg.Emit)
	}
	elapsed := clock.Since(start)
	if err != nil {
		return ListExecutionResult{Duration: elapsed}, wrapCalculationFailure(err, cfg.Spec.MaxN(), cfg.Opts)
	}
	return ListExecutionResult{
		Count:    cfg.Spec.Count(),
		Duration: elapsed,
	}, nil
}

// ExecuteList runs either a contiguous range (rolling in-place binary additions)
// or an arbitrary index list (stateCache + large-word pool reuse + opportunistic
// additive advance), streaming each term directly to cfg.Emit without any
// base-10 conversion.
func ExecuteList(ctx context.Context, cfg ListExecutionConfig) (ListExecutionResult, error) {
	start := clock.Now()
	var err error
	if cfg.Spec.IsRange {
		err = fibonacci.ComputeRange(ctx, cfg.Spec.Start, cfg.Spec.End, cfg.Opts, cfg.Emit)
	} else {
		err = fibonacci.ComputeIndices(ctx, cfg.Spec.Indices, cfg.Calculator, cfg.Opts, cfg.Emit)
	}
	elapsed := clock.Since(start)
	if err != nil {
		return ListExecutionResult{Duration: elapsed}, wrapCalculationFailure(err, cfg.Spec.MaxN(), cfg.Opts)
	}
	return ListExecutionResult{
		Count:    cfg.Spec.Count(),
		Duration: elapsed,
	}, nil
}
