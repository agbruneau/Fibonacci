// This file contains the common Fast Doubling framework used by multiple
// calculator implementations to eliminate code duplication.

package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"sync"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
)

// DoublingFramework encapsulates the common Fast Doubling algorithm logic.
// It uses a DoublingStepExecutor to perform multiplications, allowing
// different strategies (adaptive, FFT-only, etc.) to be plugged in.
//
// The dynamic threshold manager and the CacheStrategy hook it drove were
// removed on 2026-09-23: measured neutral (ADR-0001, bench-dtm-2026-09.txt),
// they cost a branch per iteration for no result (ADR-0013 D1, EVAL-10).
type DoublingFramework struct {
	strategy DoublingStepExecutor
}

// NewDoublingFramework creates a new Fast Doubling framework with the given strategy.
//
// Parameters:
//   - strategy: The DoublingStepExecutor strategy to use.
//
// Returns:
//   - *DoublingFramework: A new framework instance.
func NewDoublingFramework(strategy DoublingStepExecutor) *DoublingFramework {
	return &DoublingFramework{strategy: strategy}
}

// parallel2Result bundles the WaitGroup and two per-operation error slots used
// by executeParallel2 so the call requires a single heap allocation, matching
// executeParallel3's pattern without taking *error pointers (PERF-08).
type parallel2Result struct {
	wg   sync.WaitGroup
	errs [2]error
}

// runParallel2Op is the per-goroutine worker body for executeParallel2.
func runParallel2Op(ctx context.Context, sem chan struct{}, r *parallel2Result, idx int, op func() error) {
	defer r.wg.Done()
	sem <- struct{}{}
	defer func() { <-sem }()
	if err := ctx.Err(); err != nil {
		r.errs[idx] = fmt.Errorf("canceled before parallel operation: %w", err)
		return
	}
	r.errs[idx] = op()
}

// executeParallel2 runs two disjoint operations concurrently bounded by the
// package task semaphore, returning the first error encountered. Used by the
// odd final doubling step (F(k+1)² and F(k)²) and the final matrix endpoint
// (res.a*p.a and res.b*p.c) (PERF-08).
func executeParallel2(ctx context.Context, op1, op2 func() error) error {
	sem := getTaskSemaphore()
	r := &parallel2Result{}
	r.wg.Add(2)

	go runParallel2Op(ctx, sem, r, 0, op1)
	go runParallel2Op(ctx, sem, r, 1, op2)

	r.wg.Wait()
	if r.errs[0] != nil {
		return r.errs[0]
	}
	return r.errs[1]
}

// executeDoublingStepMultiplications performs the three multiplications required
// for a doubling step, either sequentially or in parallel based on the inParallel flag.
// This function encapsulates the parallelization logic to keep ExecuteDoublingLoop clean.
//
// It depends on the narrow Multiplier interface since it only calls Multiply and Square.
//
// Parameters:
//   - ctx: The context for cancellation checking between sequential multiplications.
//   - strategy: The Multiplier to use for Multiply/Square operations.
//   - s: The calculation state containing operands and temporaries.
//   - opts: Configuration options for the calculation.
//   - inParallel: Whether to execute multiplications in parallel.
//
// Returns:
//   - error: An error if any multiplication failed, with context about which operation failed.
func executeDoublingStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, opts Options, inParallel bool) error {
	if inParallel {
		// Each goroutine writes to a disjoint destination (T3, T1, T2)
		// and reads shared sources (FK, FK1) which are read-only here.
		return executeParallel3(ctx,
			func() error {
				var err error
				s.T3, err = strategy.Multiply(s.T3, s.FK, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel multiply FK * FK1 failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T1, err = strategy.Square(s.T1, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel square FK1 failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T2, err = strategy.Square(s.T2, s.FK, opts)
				if err != nil {
					return fmt.Errorf("parallel square FK failed: %w", err)
				}
				return nil
			},
		)
	}

	// Sequential execution with context checks between multiplications
	var err error
	s.T3, err = strategy.Multiply(s.T3, s.FK, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("multiply FK * FK1 failed: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("canceled after multiply: %w", err)
	}
	s.T1, err = strategy.Square(s.T1, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("square FK1 failed: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("canceled after square FK1: %w", err)
	}
	s.T2, err = strategy.Square(s.T2, s.FK, opts)
	if err != nil {
		return fmt.Errorf("square FK failed: %w", err)
	}
	return nil
}

// executeFinalDoublingStepMultiplications computes only F(n) on the final bit
// (i == 0) using the narrow Multiplier interface, storing the result in s.FK.
// Even n needs only 1 multiplication F(2k) = F(k)*(2*F(k+1)-F(k)); odd n needs
// only 2 squarings F(2k+1) = F(k+1)^2 + F(k)^2 (PERF-08).
func executeFinalDoublingStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, nOdd bool, opts Options, inParallel bool) error {
	if !nOdd {
		s.T1.Lsh(s.FK1, 1)
		s.T1.Sub(s.T1, s.FK)
		var err error
		s.T3, err = strategy.Multiply(s.T3, s.FK, s.T1, opts)
		if err != nil {
			return fmt.Errorf("final even multiply FK*(2*FK1-FK) failed: %w", err)
		}
		s.FK, s.T3 = s.T3, s.FK
		return nil
	}

	if inParallel {
		err := executeParallel2(ctx,
			func() error {
				var sqrErr error
				s.T1, sqrErr = strategy.Square(s.T1, s.FK1, opts)
				if sqrErr != nil {
					return fmt.Errorf("parallel final square FK1 failed: %w", sqrErr)
				}
				return nil
			},
			func() error {
				var sqrErr error
				s.T2, sqrErr = strategy.Square(s.T2, s.FK, opts)
				if sqrErr != nil {
					return fmt.Errorf("parallel final square FK failed: %w", sqrErr)
				}
				return nil
			},
		)
		if err != nil {
			return err
		}
	} else {
		var err error
		s.T1, err = strategy.Square(s.T1, s.FK1, opts)
		if err != nil {
			return fmt.Errorf("final square FK1 failed: %w", err)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled after final square FK1: %w", ctxErr)
		}
		s.T2, err = strategy.Square(s.T2, s.FK, opts)
		if err != nil {
			return fmt.Errorf("final square FK failed: %w", err)
		}
	}

	s.T1.Add(s.T1, s.T2)
	s.FK, s.T1 = s.T1, s.FK
	return nil
}

// advanceUint64Prefix consumes the leading MSB bits of n in pure uint64
// registers (fk, fk1) = (F(k), F(k+1)) while all intermediate products and
// post-step outputs stay strictly within uint64:
//   - On any interior bit (i > 0), requiring nextIdx <= MaxFibUint64-1 (92)
//     guarantees k <= 46 (and k <= 45 when bit == 1), so 2*fk1 - fk, fk^2,
//     fk1^2, F(2k) <= F(92), F(2k+1) <= F(93), and (for bit == 1) F(2k+2) <= F(92)
//     cannot overflow uint64.
//   - On the final bit (i == 0), F(n+1) is discarded, so nextIdx <= MaxFibUint64
//     (93) is safe: F(92) = F(46)*(2*F(47)-F(46)) and F(93) = F(46)^2 + F(47)^2
//     both fit in uint64 without computing F(94).
//
// Returns (fk, fk1, nextBit, done); when done is true, fk holds F(n) (PERF-08).
func advanceUint64Prefix(n uint64, numBits int) (fk, fk1 uint64, nextBit int, done bool) {
	fk, fk1 = 0, 1
	var k uint64
	for i := numBits - 1; i >= 0; i-- {
		bit := (n >> i) & 1
		nextIdx := (k << 1) | bit
		if i == 0 {
			if nextIdx > MaxFibUint64 {
				return fk, fk1, 0, false
			}
			if bit == 0 {
				return fk * (2*fk1 - fk), 0, -1, true
			}
			return fk*fk + fk1*fk1, 0, -1, true
		}
		if nextIdx > MaxFibUint64-1 {
			return fk, fk1, i, false
		}
		f2k := fk * (2*fk1 - fk)
		f2k1 := fk*fk + fk1*fk1
		if bit == 1 {
			fk, fk1 = f2k1, f2k+f2k1
		} else {
			fk, fk1 = f2k, f2k1
		}
		k = nextIdx
	}
	return fk, fk1, -1, true
}

// bigTwo is an immutable package-level constant used for the 2*(-1)^k term in
// Takahashi's 2-squaring recurrence without per-step heap allocation (PERF-09).
var bigTwo = big.NewInt(2)

// executeTakahashiStepMultiplications computes the two squarings T1 = a^2 and
// T2 = c^2 required by an interior Takahashi doubling step (PERF-09).
func executeTakahashiStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, opts Options, inParallel bool) error {
	if inParallel {
		return executeParallel2(ctx,
			func() error {
				var err error
				s.T1, err = strategy.Square(s.T1, s.FK, opts)
				if err != nil {
					return fmt.Errorf("parallel Takahashi square a failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T2, err = strategy.Square(s.T2, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel Takahashi square c failed: %w", err)
				}
				return nil
			},
		)
	}

	var err error
	s.T1, err = strategy.Square(s.T1, s.FK, opts)
	if err != nil {
		return fmt.Errorf("takahashi square a failed: %w", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after takahashi square a: %w", ctxErr)
	}
	s.T2, err = strategy.Square(s.T2, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("takahashi square c failed: %w", err)
	}
	return nil
}

// executeTakahashiFinalStepMultiplications computes F(n) on the final bit
// (i == 0) using a single multiplication for both parities and stores F(n) in
// s.FK (PERF-09):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func executeTakahashiFinalStepMultiplications(strategy Multiplier, s *CalculationState, nOdd, signMinus bool, opts Options) error {
	if !nOdd {
		s.T1.Lsh(s.FK1, 1)
		s.T1.Add(s.T1, s.FK)
		var err error
		s.T3, err = strategy.Multiply(s.T3, s.FK, s.T1, opts)
		if err != nil {
			return fmt.Errorf("final Takahashi even multiply a*(a+2*c) failed: %w", err)
		}
		s.FK, s.T3 = s.T3, s.FK
		return nil
	}

	s.T1.Lsh(s.FK, 1)
	s.T2.Sub(s.T1, s.FK1) // 2*a - c
	s.T1.Add(s.T1, s.FK1) // 2*a + c
	var err error
	s.T3, err = strategy.Multiply(s.T3, s.T2, s.T1, opts)
	if err != nil {
		return fmt.Errorf("final Takahashi odd multiply (2*a-c)*(2*a+c) failed: %w", err)
	}
	if signMinus {
		s.T3.Sub(s.T3, bigTwo)
	} else {
		s.T3.Add(s.T3, bigTwo)
	}
	s.FK, s.T3 = s.T3, s.FK
	return nil
}

// executeDoublingLoopTakahashi runs the Fast Doubling loop with Takahashi's
// 2-squaring invariant (a, c) = (F(k), F(k-1)) in (s.FK, s.FK1), tracking
// (-1)^k via signMinus = (k & 1 == 1). Adopted across both sub-FFT and FFT
// regimes under ADR-0015 D2 verdict (a) after the ABBA duel in
// docs/audits/bench-takahashi-2026-12.txt measured -15.93% to -24.03%
// multi-core and -16.24% to -26.85% single-core with zero sub-FFT regression
// (REQ-PERF-02, PERF-09).
func executeDoublingLoopTakahashi(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	numBits int,
	currentOpts Options,
	s *CalculationState,
	useParallel bool,
	ts takahashiStepExecutor,
) (*big.Int, error) {
	lastReportedProgress := -1.0

	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		s.FK.SetUint64(fkU64)
		progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
		return s.FK, nil
	}

	// Convert prefix output (F(k), F(k+1)) into (a, c) = (F(k), F(k-1)) via
	// F(k-1) = F(k+1) - F(k). Because done is false only for n >= 94, k >= 46
	// always holds so fk1U64 >= fkU64.
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		fkBitLen := s.FK.BitLen()
		fk1BitLen := s.FK1.BitLen()
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, fkBitLen, fk1BitLen)

		if i == 0 {
			if err := ts.executeTakahashiFinalStep(ctx, s, n&1 == 1, signMinus, currentOpts); err != nil {
				return nil, fmt.Errorf("final doubling step failed: %w", err)
			}
			progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
			break
		}

		// Compute T1 = a^2 (sa) and T2 = c^2 (sc) using 2 squarings only.
		if err := ts.executeTakahashiStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return nil, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		// Post-squaring linear combination in arena slots (0 allocations):
		//   T3 = F(2k-1) = sa + sc
		//   T1 = F(2k+1) = 4*sa - sc + 2*(-1)^k
		//   T2 = F(2k)   = F(2k+1) - F(2k-1)
		s.T3.Add(s.T1, s.T2)
		s.T1.Lsh(s.T1, 2)
		s.T1.Sub(s.T1, s.T2)
		if signMinus {
			s.T1.Sub(s.T1, bigTwo)
		} else {
			s.T1.Add(s.T1, bigTwo)
		}
		s.T2.Sub(s.T1, s.T3)

		if (n>>i)&1 == 1 {
			// Next index 2k+1 (odd): (a, c) = (F(2k+1), F(2k)) = (T1, T2).
			s.FK, s.FK1, s.T1, s.T2 = s.T1, s.T2, s.FK, s.FK1
			signMinus = true
		} else {
			// Next index 2k (even): (a, c) = (F(2k), F(2k-1)) = (T2, T3).
			s.FK, s.FK1, s.T2, s.T3 = s.T2, s.T3, s.FK, s.FK1
			signMinus = false
		}

		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}
	return s.FK, nil
}

// ExecuteDoublingLoop executes the Fast Doubling algorithm loop.
// This is the core computation logic shared by FastDoublingCalculator and
// FFTBasedCalculator.
//
// The algorithm iterates over the bits of n from most significant to least
// significant, consuming the leading bits in uint64 registers while values fit
// in 64 bits, then performing big.Int doubling steps via Takahashi's 2-squaring
// recurrence (adopted under ADR-0015 D2 — see docs/audits/bench-takahashi-2026-12.txt,
// REQ-PERF-02, PERF-09), and finally specializing the last bit (i == 0) to
// compute only F(n) in 1 multiplication (PERF-08, PERF-09).
// Custom DoublingStepExecutor implementations that do not implement the
// internal Takahashi extension fall back cleanly to the 3-product loop.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//   - s: The calculation state (must be initialized with FK=0, FK1=1).
//   - useParallel: Whether to use parallelization when beneficial.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number F(n).
//   - error: An error if one occurred (e.g., context cancellation).
func (f *DoublingFramework) ExecuteDoublingLoop(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options, s *CalculationState, useParallel bool) (*big.Int, error) {
	numBits := bits.Len64(n)
	if numBits == 0 {
		return s.FK, nil
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("fast doubling calculation canceled before start: %w", err)
	}

	// Normalize options to ensure consistent default threshold handling
	currentOpts := normalizeOptions(opts)

	// Takahashi 2-squaring recurrence adopted across all regimes per ADR-0015 D2
	// verdict (a) (docs/audits/bench-takahashi-2026-12.txt, REQ-PERF-02, PERF-09).
	if ts, ok := f.strategy.(takahashiStepExecutor); ok {
		return executeDoublingLoopTakahashi(ctx, reporter, n, numBits, currentOpts, s, useParallel, ts)
	}

	lastReportedProgress := -1.0

	// Consume the leading MSB bits in pure uint64 registers while all values
	// fit in 64 bits, avoiding 6-7 big.Int/FFT iterations and per-step BitLen
	// and strategy dispatch overhead (PERF-08).
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		s.FK.SetUint64(fkU64)
		progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
		return s.FK, nil
	}
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64)

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		// Doubling Step — cache bit lengths once (BitLen() walks the rep).
		fkBitLen := s.FK.BitLen()
		fk1BitLen := s.FK1.BitLen()
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, fkBitLen, fk1BitLen)

		// On the final bit (i == 0), F(n+1) is discarded: specialize to 1
		// multiplication (even n) or 2 squarings (odd n) (PERF-08).
		if i == 0 {
			if err := f.strategy.ExecuteFinalStep(ctx, s, n&1 == 1, currentOpts, shouldParallel); err != nil {
				return nil, fmt.Errorf("final doubling step failed: %w", err)
			}
			progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
			break
		}

		// Execute the three multiplications: T3 = FK·FK1, T2 = FK², T1 = FK1².
		if err := f.strategy.ExecuteStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return nil, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		// Post-multiply: F(2k) = 2·T3 - T2, F(2k+1) = T1 + T2.
		s.T3.Lsh(s.T3, 1)
		s.T3.Sub(s.T3, s.T2)
		s.T1.Add(s.T1, s.T2)

		// Rotate pointers so FK/FK1 hold F(2k)/F(2k+1) and the rest become temps.
		s.FK, s.FK1, s.T2, s.T3, s.T1 = s.T3, s.T1, s.FK, s.FK1, s.T2

		// Addition Step: if bit i of n is set, advance one extra index.
		// i is a bit index in [0, bits.Len64(n)-1] ⊂ [0, 63]; Go accepts a
		// signed shift count, so no uint conversion is needed.
		if (n>>i)&1 == 1 {
			s.T1.Add(s.FK, s.FK1)
			s.FK, s.FK1, s.T1 = s.FK1, s.T1, s.FK
		}

		// Harmonized reporting via common utility function
		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}
	// P1-04: do NOT "steal" s.FK here. The state's big.Ints alias the
	// state-bound arena's backing buffer. If we returned s.FK directly and
	// nulled the slot, the result would still alias the arena that the
	// pooled state retains — the next AcquireStateForN that reuses the
	// arena would Reset() its offset and the next allocation would silently
	// overwrite this result. ReleaseStateWithResult at the call site
	// performs the necessary deep-copy out of the arena. That copy is one
	// linear pass over the result (≈ 850 KB for F(10M): n*0.69424 bits), i.e.
	// O(n) against the loop's O(log n) multiplications of O(n)-bit operands —
	// asymptotically dominated, but its share of runtime has not been measured
	// here, so none is claimed. The alternative (returning s.FK directly) is
	// not a speed/safety trade at all: it is the aliasing bug described above.
	return s.FK, nil
}
