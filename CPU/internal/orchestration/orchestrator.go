package orchestration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/clock"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// ProgressBufferMultiplier defines the buffer size multiplier for the progress
// channel. A larger buffer reduces the likelihood of blocking calculation
// goroutines when the UI is slow to consume updates.
const ProgressBufferMultiplier = 5

// ExecuteCalculations orchestrates the concurrent execution of one or more
// Fibonacci calculations.
//
// It manages the lifecycle of calculation goroutines, collects their results,
// and coordinates the display of progress updates. This function is the core of
// the application's concurrency model.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - cfg: Execution configuration (calculators, n, options, reporter, etc.).
//
// Returns:
//   - []CalculationResult: A slice containing the results of each calculation.
func ExecuteCalculations(ctx context.Context, cfg ExecutionConfig) []CalculationResult {
	reporter := cfg.ProgressReporter
	if reporter == nil {
		reporter = NullProgressReporter{}
	}
	out := cfg.Out
	if out == nil {
		out = io.Discard
	}

	results := make([]CalculationResult, len(cfg.Calculators))
	progressChan := make(chan progress.ProgressUpdate, len(cfg.Calculators)*ProgressBufferMultiplier)

	var displayWg sync.WaitGroup
	displayWg.Add(1)
	go reporter.DisplayProgress(&displayWg, progressChan, len(cfg.Calculators), out)

	// Fast path: single calculator doesn't need errgroup overhead
	if len(cfg.Calculators) == 1 {
		results[0] = runSingleCalculator(ctx, cfg.Calculators[0], progressChan, 0, cfg.N, cfg.Opts)
	} else {
		g, groupCtx := errgroup.WithContext(ctx)
		for i, calc := range cfg.Calculators {
			idx, calculator := i, calc
			g.Go(func() error {
				res := runSingleCalculator(groupCtx, calculator, progressChan, idx, cfg.N, cfg.Opts)
				results[idx] = res
				// Propagate the calculation error to errgroup so that a
				// failure in one calculator cancels sibling goroutines via the
				// shared context. Each goroutine's error is already captured
				// in results[idx].Err above, so g.Wait()'s return value is
				// redundant for callers — but propagating here enables
				// cross-calculator cancellation (P0-08).
				return res.Err
			})
		}
		// g.Wait() returns the first non-nil error from a goroutine. We
		// intentionally discard it: per-calculator errors are already stored
		// in results[i].Err (see goroutine body above), and callers read the
		// error from there. Wait() is still required to block until all
		// goroutines finish before closing progressChan below.
		_ = g.Wait()
	}

	close(progressChan)
	displayWg.Wait()

	return results
}

func runSingleCalculator(
	ctx context.Context,
	calc fibonacci.Calculator,
	progressChan chan<- progress.ProgressUpdate,
	idx int,
	n uint64,
	opts fibonacci.Options,
) CalculationResult {
	startTime := clock.Now()
	seq := fibonacci.NormalizeSequence(opts.Sequence)
	if seq == fibonacci.SequenceFib {
		res, err := calc.Calculate(ctx, progressChan, idx, n, opts)
		return CalculationResult{
			Name:     calc.Name(),
			Result:   res,
			Duration: clock.Since(startTime),
			Err:      wrapCalculationFailure(err, n, opts),
		}
	}
	seqRes, err := fibonacci.CalculateSequence(ctx, calc, progressChan, idx, n, opts)
	primary := seqRes.Fib
	if seq == fibonacci.SequenceLucas {
		primary = seqRes.Lucas
	}
	return CalculationResult{
		Name:        calc.Name(),
		Result:      primary,
		LucasResult: seqRes.Lucas,
		Duration:    clock.Since(startTime),
		Err:         wrapCalculationFailure(err, n, opts),
	}
}

func wrapCalculationFailure(err error, n uint64, opts fibonacci.Options) error {
	if err == nil {
		return nil
	}
	est := memory.EstimateMemoryUsage(n)
	return apperrors.WrapCalculationError(err, apperrors.CalculationContext{
		N:                     n,
		ParallelThresholdBits: opts.ParallelThreshold,
		FFTThresholdBits:      opts.FFTThreshold,
		StrassenThresholdBits: opts.StrassenThreshold,
		MemoryEstimateBytes:   est.TotalBytes,
	})
}

// AnalyzeComparisonResults processes the results from multiple algorithms and
// generates a summary report.
//
// It sorts the results by execution time, validates consistency across
// successful calculations, and displays a comparative table. It handles the
// logic for determining global success or failure based on the individual
// outcomes.
//
// It mutates results in place (sort.Slice): callers must not hold pointers
// into the slice across this call, and must not rely on the input order
// afterward.
//
// Parameters:
//   - results: The slice of calculation results to analyze.
//   - presOpts: Presentation options (N, verbose, details, showValue).
//   - presenter: The result presenter for display formatting.
//   - out: The io.Writer for the summary report.
//
// Returns:
//   - int: An exit code indicating success (0) or the type of failure.
//
// Presentation output (comparison table, success status, result) goes to out;
// failure statuses and diagnostics go to errOut so scripts capturing stdout
// never receive error text as data.
func AnalyzeComparisonResults(results []CalculationResult, presOpts PresentationOptions, presenter ResultPresenter, errHandler ErrorHandler, out, errOut io.Writer) int {
	sort.Slice(results, func(i, j int) bool {
		if (results[i].Err == nil) != (results[j].Err == nil) {
			return results[i].Err == nil
		}
		return results[i].Duration < results[j].Duration
	})

	var firstValidResult *CalculationResult
	var firstError error
	var firstErrorDuration time.Duration
	successCount := 0

	for i := range results {
		if results[i].Err != nil {
			// ERR-07: when one calculator fails for a real reason, errgroup
			// cancels its siblings, which then finish with context.Canceled —
			// often faster, hence sorted first. Prefer the first non-Canceled
			// error as the root cause so the exit-code class is deterministic;
			// fall back to the first error when all are cancellations.
			if firstError == nil || (errors.Is(firstError, context.Canceled) && !errors.Is(results[i].Err, context.Canceled)) {
				firstError = results[i].Err
				firstErrorDuration = results[i].Duration
			}
		} else {
			successCount++
			if firstValidResult == nil {
				firstValidResult = &results[i]
			}
		}
	}

	// Present the comparison table
	presenter.PresentComparisonTable(results, out)

	if successCount == 0 {
		fmt.Fprintf(errOut, "\nGlobal Status: Failure. No algorithm could complete the calculation.\n")
		if firstError == nil {
			// No calculator produced a result at all (e.g. none were constructed
			// or selected): there is no error to classify, but this is still a
			// failure — never report success.
			return apperrors.ExitErrorGeneric
		}
		return errHandler.HandleError(firstError, firstErrorDuration, errOut)
	}

	if HasResultMismatch(results) {
		fmt.Fprintf(errOut, "\n%s\n", MismatchMessage)
		return apperrors.ExitErrorMismatch
	}

	fmt.Fprintf(out, "\nGlobal Status: Success. All valid results are consistent.\n")
	presenter.PresentResult(*firstValidResult, presOpts.N, presOpts.Verbose, presOpts.Details, presOpts.ShowValue, out)
	return apperrors.ExitSuccess
}

// MismatchMessage is the single wording used whenever the comparison detects
// divergent results, shared by AnalyzeComparisonResults and by the quiet-mode
// fast path in internal/app so the two cannot drift (audit M-06).
const MismatchMessage = "Global Status: CRITICAL ERROR! An inconsistency was detected between the results of the algorithms."

// HasResultMismatch reports whether two or more successful results disagree on
// the computed value. Failed results (Err != nil) are ignored; with fewer than
// two successes it returns false. It is the single source of truth for the
// cross-algorithm consistency check, shared by the comparison report and the
// quiet-mode fast path so the two cannot drift.
func HasResultMismatch(results []CalculationResult) bool {
	var firstResult, firstLucas *big.Int
	hasFirst := false
	for i := range results {
		if results[i].Err != nil {
			continue
		}
		if !hasFirst {
			firstResult = results[i].Result
			firstLucas = results[i].LucasResult
			hasFirst = true
			continue
		}
		if !bigIntsEqual(results[i].Result, firstResult) || !bigIntsEqual(results[i].LucasResult, firstLucas) {
			return true
		}
	}
	return false
}

func bigIntsEqual(a, b *big.Int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Cmp(b) == 0
}
