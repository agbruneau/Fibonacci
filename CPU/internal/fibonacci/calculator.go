package fibonacci

import (
	"context"
	"errors"
	"log/slog"
	"math/big"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/fibmath"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
)

// MaxFibUint64 = 93 because F(93) is the largest Fibonacci number that fits in
// a uint64, as F(94) exceeds 2^64.
//
// Defined in internal/fibonacci/fibmath so internal/fibonacci/memory can share
// it: that package had its own copy, named baselineMinN, with a comment saying
// it "mirrors fibonacci.MaxFibUint64" and could not import it (audit TYP-04).
const (
	MaxFibUint64 = fibmath.MaxUint64Index
)

// Calculator defines the public interface for a Fibonacci calculator.
// It is the primary abstraction used by the application's orchestration layer to
// interact with different Fibonacci calculation algorithms.
type Calculator interface {
	// Calculate executes the calculation of the n-th Fibonacci number. It is
	// designed for safe concurrent execution and supports cancellation through the
	// provided context. Progress updates are sent asynchronously to the
	// progressChan.
	//
	// Parameters:
	//   - ctx: The context for managing cancellation and deadlines.
	//   - progressChan: The channel for sending progress updates.
	//   - calcIndex: A unique index for the calculator instance.
	//   - n: The index of the Fibonacci number to calculate.
	//   - opts: Configuration options for the calculation.
	//
	// Returns:
	//   - *big.Int: The calculated Fibonacci number.
	//   - error: An error if one occurred (e.g., context cancellation).
	Calculate(ctx context.Context, progressChan chan<- progress.ProgressUpdate, calcIndex int, n uint64, opts Options) (*big.Int, error)

	// Name returns the display name of the calculation algorithm (e.g., "Fast Doubling").
	//
	// Returns:
	//   - string: The name of the algorithm.
	Name() string
}

// CoreCalculator defines the interface for a pure calculation algorithm.
// It is the extension point for adding new Fibonacci calculation strategies.
// Implementations only need to provide the core algorithm logic; cross-cutting
// concerns (small-N fast path, GC control, FFT cache, progress adaptation)
// are handled by FibCalculator which wraps CoreCalculator via the Decorator pattern.
//
// To register a custom algorithm:
//
//	type MyAlgorithm struct{}
//	func (a *MyAlgorithm) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts fibonacci.Options) (*big.Int, error) { ... }
//	func (a *MyAlgorithm) Name() string { return "My Algorithm" }
//
//	factory := fibonacci.NewDefaultFactory()
//	factory.Register("myalgo", func() fibonacci.CoreCalculator { return &MyAlgorithm{} })
type CoreCalculator interface {
	CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error)
	Name() string
}

// fftCacheSkipper is an internal extension implemented by backends that never
// consult bigfft's global TransformCache (e.g. GMPCalculator) so
// CalculateWithObservers skips mutating process-wide FFT cache settings
// (ANOM-11).
type fftCacheSkipper interface {
	skipFFTCacheConfig() bool
}

// FibCalculator is an implementation of the Calculator interface that uses the
// Decorator design pattern.
// It wraps a CoreCalculator to add cross-cutting concerns, such as the lookup
// table optimization for small `n` and the adaptation of the progress reporting
// mechanism.
type FibCalculator struct {
	core CoreCalculator
}

// NewCalculator is a factory function that constructs and returns a new
// FibCalculator.
// It takes a CoreCalculator as input, which represents the specific Fibonacci
// algorithm to be used, and returns an error if the core calculator is nil.
//
// Parameters:
//   - core: The core calculator to be wrapped.
//
// Returns:
//   - Calculator: A new FibCalculator instance implementing the Calculator interface.
//   - error: An error if the core implementation is nil.
func NewCalculator(core CoreCalculator) (Calculator, error) {
	if core == nil {
		return nil, errors.New("fibonacci: the `CoreCalculator` implementation cannot be nil")
	}
	return &FibCalculator{core: core}, nil
}

// MustNewCalculator is a helper that wraps a call to NewCalculator and panics
// if the returned error is non-nil. It is intended for use in variable initializations
// and `init()` functions where propagating an error is impossible.
//
// Parameters:
//   - core: The core calculator to be wrapped.
//
// Returns:
//   - Calculator: A new FibCalculator instance implementing the Calculator interface.
func MustNewCalculator(core CoreCalculator) Calculator {
	calc, err := NewCalculator(core)
	if err != nil {
		panic(err)
	}
	return calc
}

// Name returns the name of the encapsulated CoreCalculator, fulfilling the
// Calculator interface by delegating the call.
//
// Returns:
//   - string: The name of the algorithm.
func (c *FibCalculator) Name() string {
	return c.core.Name()
}

// Calculate orchestrates the calculation process.
// It first checks for small values of `n` (≤93) which can be computed
// efficiently using iterative addition without the overhead of the full
// algorithm. For larger values, it adapts the progressChan into a
// ProgressCallback callback and delegates the core calculation to the wrapped
// CoreCalculator. This method ensures that progress is reported completely upon
// successful calculation.
//
// This method provides backward compatibility with channel-based progress reporting.
// For more flexible observer-based progress reporting, use CalculateWithObservers.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - progressChan: The channel for sending progress updates.
//   - calcIndex: A unique index for the calculator instance.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number.
//   - error: An error if one occurred.
func (c *FibCalculator) Calculate(ctx context.Context, progressChan chan<- progress.ProgressUpdate, calcIndex int, n uint64, opts Options) (result *big.Int, err error) {
	// Skip allocating a ProgressSubject when no channel was supplied:
	// CalculateWithObservers treats a nil subject as a no-op reporter, avoiding
	// unnecessary heap allocations on non-reporting calls (PERF-07, ANOM-12).
	if progressChan == nil {
		return c.CalculateWithObservers(ctx, nil, calcIndex, n, opts)
	}
	// Create a subject with a channel observer for backward compatibility
	subject := progress.NewProgressSubject()
	subject.Register(progress.NewChannelObserver(progressChan))
	return c.CalculateWithObservers(ctx, subject, calcIndex, n, opts)
}

// CanCalculate reports whether F(n) is expected to fit within the supplied
// memory budget. It returns the underlying [memory.MemoryEstimate] so callers
// can present the predicted breakdown regardless of the verdict.
//
// Semantics:
//   - An estimate beyond memory.AddressableHeapBytes is refused whatever the
//     budget: no machine this binary runs on can hold it (audit 2026-11-07).
//   - Otherwise, memLimitBytes == 0 disables the budget check and CanCalculate
//     returns true.
//   - Otherwise, the verdict is (estimate.TotalBytes <= memLimitBytes).
//
// CanCalculate is a pure function: it performs no allocation beyond the
// returned estimate and does not consult runtime.MemStats. It is the
// programmatic entry point shared by [FibCalculator.CalculateWithObservers]
// (calculator-level guard) and external callers that want to gate work
// upstream of the calculator (e.g. dispatch layer, tests).
//
// This complements (does not replace) config.ValidateMemoryBudget which
// performs the same check at config-parsing time; CanCalculate intervenes
// lower in the stack so the protection holds even when the validator is
// bypassed.
func CanCalculate(n, memLimitBytes uint64) (bool, memory.MemoryEstimate) {
	est := memory.EstimateMemoryUsage(n)
	if !memory.IsAddressable(est) {
		return false, est
	}
	if memLimitBytes == 0 {
		return true, est
	}
	return est.TotalBytes <= memLimitBytes, est
}

// CalculateWithObservers executes the calculation with observer-based progress reporting.
// This method allows for dynamic registration of multiple progress observers,
// enabling decoupled handling of progress events for UI, logging, metrics, etc.
//
// Use this method when you need to register multiple observers or when you want
// to use custom observer implementations. For simple channel-based reporting,
// use the Calculate method instead.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - subject: The progress subject with registered observers. If nil, progress is ignored.
//   - calcIndex: A unique index for the calculator instance.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number.
//   - error: An error if one occurred.
func (c *FibCalculator) CalculateWithObservers(ctx context.Context, subject *progress.ProgressSubject, calcIndex int, n uint64, opts Options) (result *big.Int, err error) {
	// Defense-in-depth memory budget check. Runs before any heavy allocation
	// or pool warm-up so an over-budget request fails fast. Mirrors the
	// contract of config.ValidateMemoryBudget but at the calculator boundary,
	// so the guard holds even when the config-level validator is bypassed
	// (programmatic embedding, tests, future entry points). It runs with no
	// budget too: an unaddressable n would otherwise reach the arena
	// allocation, which panics ("makeslice: len out of range").
	if ok, est := CanCalculate(n, opts.MemoryLimitBytes); !ok {
		available := opts.MemoryLimitBytes
		if available == 0 || available > memory.AddressableHeapBytes {
			available = memory.AddressableHeapBytes
		}
		return nil, apperrors.MemoryError{
			Requested: est.TotalBytes,
			Available: available,
			Limit:     opts.MemoryLimitBytes,
		}
	}

	// GC control for large calculations
	gcMode := opts.GCMode
	if gcMode == "" {
		gcMode = "auto"
	}
	logger := optionsLogger(opts)
	gcCtrl := memory.NewGCController(gcMode, n, logger)

	start := time.Now()
	defer func() {
		duration := time.Since(start).Seconds()
		status := "success"
		if err != nil {
			status = "error"
		}
		logger.LogAttrs(ctx, slog.LevelDebug, "calculation completed",
			slog.String("algo", c.core.Name()),
			slog.Uint64("n", n),
			slog.Float64("duration_seconds", duration),
			slog.String("status", status),
		)
	}()

	// Create a reporter that notifies all observers.
	// Fast path: if no observers are registered, use a no-op reporter
	// to avoid lock acquisition and iteration overhead on every progress update.
	// Use Freeze() to create a lock-free snapshot for the calculation loop.
	var reporter progress.ProgressCallback
	if subject != nil && subject.ObserverCount() > 0 {
		reporter = subject.Freeze(calcIndex)
	} else {
		reporter = func(float64) {} // No-op reporter
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}

	if n <= MaxFibUint64 {
		reporter(1.0)
		return calculateSmall(n), nil
	}

	// Configure FFT cache based on options for calculators that use bigfft (ANOM-11).
	if skipper, ok := c.core.(fftCacheSkipper); !ok || !skipper.skipFFTCacheConfig() {
		configureFFTCache(opts, n)
	}

	// FFT pools are warmed lazily inside internal/fibonacci/fft.go only when a
	// calculation actually enters a bigfft path, so non-FFT workloads (small N
	// FastDoubling, GMP) avoid paying pool pre-allocation costs (PERF-07, ANOM-05).

	// Run the core calculation under panic-safe GC control. WithGC guarantees
	// debug.SetGCPercent restoration even if CalculateCore panics, preventing
	// process-wide GC leaks.
	err = gcCtrl.WithGC(func() error {
		var coreErr error
		result, coreErr = c.core.CalculateCore(ctx, reporter, n, opts)
		return coreErr
	})
	if err == nil && result != nil {
		reporter(1.0)
	}
	return result, err
}

// calculateSmall returns the n-th Fibonacci number for n <= MaxFibUint64 (93)
// using pure uint64 registers and a single big.Int allocation on exit (zero
// intermediate heap allocations) (PERF-11, ANOM-12).
//
// P2-04: mathematically identical to cmd/generate-golden.fibBig over the
// small-N domain [0, MaxFibUint64] (F(93) = 12200160415121876738 < 2^64).
// The golden-data oracle must not import this package (using the library to
// generate the library's own ground truth would turn every golden test into a
// tautology); TestCalculateSmall_OracleEquivalence locks equivalence across
// [0, 93].
func calculateSmall(n uint64) *big.Int {
	if n == 0 {
		return new(big.Int)
	}
	if n == 1 {
		return big.NewInt(1)
	}
	var a, b uint64 = 0, 1
	for i := uint64(2); i <= n; i++ {
		a, b = b, a+b
	}
	return new(big.Int).SetUint64(b)
}
