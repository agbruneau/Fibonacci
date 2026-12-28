// This file contains configuration options for Fibonacci calculations.

package fibonacci

import (
	"log/slog"
	"math"
	"math/bits"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
)

const (
	// SequenceFib selects Fibonacci numbers F(N).
	SequenceFib = "fib"
	// SequenceLucas selects Lucas numbers L(N).
	SequenceLucas = "lucas"
	// SequencePair selects both F(N) and L(N).
	SequencePair = "pair"
)

// NormalizeSequence returns the canonical sequence identifier ("fib", "lucas", or "pair").
// Empty input defaults to SequenceFib.
func NormalizeSequence(seq string) string {
	switch seq {
	case SequenceLucas:
		return SequenceLucas
	case SequencePair:
		return SequencePair
	default:
		return SequenceFib
	}
}

// Options configures the Fibonacci calculation.
type Options struct {
	// Sequence selects which sequence to compute: "fib" (default), "lucas", or "pair".
	Sequence string
	// ParallelThreshold is the bit size threshold for parallelizing multiplications.
	// If 0, a default value may be used by the implementation.
	ParallelThreshold int
	// FFTThreshold is the bit size threshold for using FFT-based multiplication.
	// If 0, a default value may be used by the implementation.
	FFTThreshold int
	// StrassenThreshold is the bit size threshold for switching to Strassen's algorithm.
	// If 0, a default value may be used by the implementation.
	StrassenThreshold int
	// FFTCacheMinBitLen is the minimum operand bit length to cache FFT transforms.
	// Smaller values don't benefit from caching. If 0, uses the default (100,000 bits).
	//
	// P2-01 warning: lowering this below the default (e.g. 50,000) is a
	// pessimisation for typical Fibonacci workloads — operand values change
	// every iteration, so most transforms are cached and never read back
	// while hashing and the deep copy are paid on every put. Raise this,
	// don't lower it, unless profiling on your exact workload confirms a
	// win. No hit-rate or slowdown percentage is quoted: their source, an
	// audit document (bench/TEAM_A_PERFORMANCE.md), is not in the repo, and
	// nothing here measures them: BenchmarkCacheImpact
	// and BenchmarkCacheHitRate configure the cache but drive a
	// FastDoublingCalculator, whose FFT step never consults it, so they
	// report a 0% hit rate whatever this value is set to.
	FFTCacheMinBitLen int
	// FFTCacheMaxEntries is the maximum number of cached FFT transforms.
	// If 0, configureFFTCache sizes it from n as clamp(2*bits.Len64(n), 64,
	// 4096), which is 64..128 in practice since bits.Len64 caps at 64; the
	// package default of 256 only applies when n is 0. Larger values improve
	// hit rates but consume more memory.
	FFTCacheMaxEntries int
	// FFTCacheEnabled controls whether FFT transform caching is active.
	// Default is true. Set to false to disable caching (useful for memory-constrained scenarios).
	FFTCacheEnabled *bool
	// GCMode controls the garbage collector during calculation.
	// Valid values: "auto" (default), "aggressive", "disabled".
	GCMode string
	// MemoryLimitBytes, when > 0, enforces an upper bound on the estimated
	// memory required to compute F(n). If the estimate (see
	// memory.EstimateMemoryUsage) exceeds this limit, Calculate returns an
	// apperrors.MemoryError before any heavy work is done. A zero value
	// disables the check.
	//
	// This is a defense-in-depth complement to config.ValidateMemoryBudget
	// (R3.6): the validator runs at config-parsing time, while this check
	// runs at the calculator boundary so the protection survives any path
	// that bypasses the validator (programmatic embedding, tests, …).
	MemoryLimitBytes uint64
	// Logger receives the calculator's diagnostic records: the completion
	// summary here, and "gc disabled" / "gc re-enabled" from the GC controller.
	// A nil Logger
	// discards all of them, which is what a caller that only wants the result
	// should leave it as.
	//
	// Injected rather than package-global (audit OBS-01 / API-03). Reaching
	// for a third-party process-wide logger is what the book calls out twice
	// over: a domain package depending on a third-party logger (ch. 14) and
	// library code deciding where its records go (ch. 6). The practical cost
	// is worse than the principle — with every emitter wired to a no-op or
	// filtered out by a global level set in app.Run, none of them can be seen
	// from the binary.
	Logger *slog.Logger
}

// normalizeOptions returns a copy of opts with default values filled in for zero values.
// This ensures consistent threshold handling across all calculator implementations.
//
// Parameters:
//   - opts: The options to normalize.
//
// Returns:
//   - Options: A normalized copy of opts with defaults applied.
func normalizeOptions(opts Options) Options {
	normalized := opts
	if normalized.ParallelThreshold == 0 {
		normalized.ParallelThreshold = DefaultParallelThreshold
	}
	if normalized.FFTThreshold == 0 {
		normalized.FFTThreshold = DefaultFFTThreshold
	}
	if normalized.StrassenThreshold == 0 {
		normalized.StrassenThreshold = DefaultStrassenThreshold
	}
	return normalized
}

// configureFFTCache installs the process-global bigfft transform cache
// configuration derived from opts, sizing MaxEntries from n when the caller
// did not pin it.
//
// Scope of what this actually affects: the cache is only consulted by
// bigfft.Mul/MulTo/Sqr/SqrTo (fft_core.go fftmulTo/fftsqrTo) and
// TransformCachedWithBump. The default Fast Doubling FFT steps
// (executeTakahashiStepFFT, executeFFTProductInto, executeDoublingStepFFT)
// transform with TransformWithBump and never read the cache — so tuning these
// knobs does not touch that path. The production callers it does reach are the
// matrix-exponentiation calculator (matrix_ops.go) and
// internal/calibration/microbench.go.
//
// No figure for the cache's effect is asserted here: the repo carries no
// artifact measuring it, and no benchmark that would produce one —
// BenchmarkCacheImpact drives a FastDoublingCalculator, which by the paragraph
// above never reaches the cache.
func configureFFTCache(opts Options, n uint64) {
	config := bigfft.DefaultTransformCacheConfig()

	// Override with user-provided options if specified
	if opts.FFTCacheMaxEntries > 0 {
		config.MaxEntries = opts.FFTCacheMaxEntries
	} else if n > 0 {
		// Log2(N) iterations roughly, producing at most 2 new transforms each
		dynamicSize := 2 * bits.Len64(n)
		if dynamicSize < 64 {
			dynamicSize = 64
		} else if dynamicSize > 4096 {
			dynamicSize = 4096
		}
		config.MaxEntries = dynamicSize
	}

	if opts.FFTCacheMinBitLen > 0 {
		config.MinBitLen = opts.FFTCacheMinBitLen
	}
	if opts.FFTCacheEnabled != nil {
		config.Enabled = *opts.FFTCacheEnabled
	}

	// Bound the cache in BYTES as well as entries (audit M-08). An entry holds
	// K*(n+1) words, roughly twice its operand, so a fixed entry budget is not
	// a memory bound: at F(10M) the matrix path retained 20 entries of ~1.7 MB,
	// and the same 64-128 entry budget at F(100M) would allow gigabytes.
	// Nothing frees the cache between calculations in a long-lived process.
	//
	// FFTCacheMaxBytesFactor is sized to hold ONE calculation's transforms and
	// no more. A tighter bound was measured and rejected: 4x the size of F(n)
	// (2 entries at F(10M)) cost MatrixExp/10M +22% sec/op, +76% B/op and
	// +137% allocs/op on benchstat, well past the 5% gate of the ADR-0009 R4
	// protocol. The zero hit rate measured for a single run is real, but it
	// does not generalize: a repeated calculation of the same n -- the TUI's
	// restart key, a calibration sweep, the benchmarks themselves -- replays
	// identical operands and does hit. Bounding is the goal here; starving is
	// not.
	if n > 0 {
		fibBytes := uint64(float64(n)*FibonacciGrowthFactor) / 8
		budget := uint64(FFTCacheMaxBytesCap)
		if fibBytes < budget/FFTCacheMaxBytesFactor {
			budget = FFTCacheMaxBytesFactor * fibBytes
		}
		if budget > 0 && budget <= uint64(math.MaxInt) {
			config.MaxBytes = int(budget)
		}
	}

	// Apply configuration to global cache
	bigfft.SetTransformCacheConfig(config)

	// The transform cache is a process-global singleton, so it cannot take the
	// logger through Options the way the calculators do; it is installed here,
	// alongside the configuration it belongs to. Doing it from this package
	// rather than from internal/app also keeps the dependency arrows pointing
	// inward — app reaches bigfft through fibonacci, never directly.
	bigfft.SetTransformCacheLogger(opts.Logger)
}

// discardLogger is the shared sink for Options with no Logger set. slog.Logger
// is safe for concurrent use, so one instance serves every calculation.
var discardLogger = slog.New(slog.DiscardHandler)

// optionsLogger returns the logger to use for opts, never nil.
func optionsLogger(opts Options) *slog.Logger {
	if opts.Logger != nil {
		return opts.Logger
	}
	return discardLogger
}
