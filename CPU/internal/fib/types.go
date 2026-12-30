package fib

import (
	"fmt"
	"log/slog"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

// Algorithm identifies the core sequence calculation strategy.
type Algorithm string

const (
	// AlgorithmFast selects Takahashi fast doubling.
	AlgorithmFast Algorithm = "fast"
	// AlgorithmMatrix selects symmetric 2x2 matrix exponentiation.
	AlgorithmMatrix Algorithm = "matrix"
)

// Sequence selects which recurrence sequence(s) are computed.
type Sequence string

const (
	// SequenceFib selects Fibonacci numbers F(N).
	SequenceFib Sequence = "fib"
	// SequenceLucas selects Lucas numbers L(N).
	SequenceLucas Sequence = "lucas"
	// SequencePair selects both F(N) and L(N).
	SequencePair Sequence = "pair"
)

// NormalizeSequence returns the canonical Sequence value, defaulting empty or
// unrecognized values to SequenceFib.
func NormalizeSequence(seq Sequence) Sequence {
	switch seq {
	case SequenceLucas:
		return SequenceLucas
	case SequencePair:
		return SequencePair
	default:
		return SequenceFib
	}
}

// GCMode configures garbage collection control during large calculations.
type GCMode string

const (
	// GCModeAuto disables GC when n >= GCAutoThreshold.
	GCModeAuto GCMode = "auto"
	// GCModeAggressive always disables GC during calculation and collects on exit.
	GCModeAggressive GCMode = "aggressive"
	// GCModeDisabled leaves Go GC settings untouched.
	GCModeDisabled GCMode = "disabled"
)

const (
	// ThresholdDisabled disables ParallelThreshold or FFTThreshold when passed
	// in Options. StrassenThreshold does not accept ThresholdDisabled.
	ThresholdDisabled = -1

	// DefaultParallelThreshold is the operand bit threshold above which
	// independent multiplications or squarings run in parallel.
	DefaultParallelThreshold = 16_384

	// DefaultFFTThreshold is the operand bit threshold above which Tier 2
	// Fermat FFT is engaged.
	DefaultFFTThreshold = 220_000

	// DefaultStrassenThreshold is the matrix-entry bit threshold above which
	// arbitrary 2x2 products switch to Strassen-Winograd.
	DefaultStrassenThreshold = 1_024

	// CompactNTTMemoryThreshold is the memory limit (48 GiB) below which Tier 3
	// NTT switches to 1-level Karatsuba compact mode.
	CompactNTTMemoryThreshold = uint64(48) << 30

	// GCAutoThreshold is the minimum index N for GCModeAuto to activate.
	GCAutoThreshold = uint64(1_000_000)

	// MaxFibUint64 is the largest N where F(N) fits in uint64.
	MaxFibUint64 = uint64(93)

	// MaxLucasUint64 is the largest N where L(N) fits in uint64.
	MaxLucasUint64 = uint64(92)

	// GrowthFactor is log2(phi), used to bound the bit length of F(N) and L(N).
	GrowthFactor = 0.6942419136306174

	// NTTBudgetKneeBytes is the byte size of F(N) where EstimateMemory
	// transitions to the sequential NTT envelope (aligned with arith.DefaultNTTThresholdLimbs*8).
	NTTBudgetKneeBytes = uint64(1536) << 20

	// MaxPooledBitLen is the maximum bit length retained in pooled states.
	MaxPooledBitLen = 50_000_000

	parallelFFTThreshold = 1_000_000
	parallelFFTMaxBits   = 4_000_000
	maxCachedArenaLimbs  = 4_000_000
	maxArenaPoolLimbs    = 50_000_000
	fftSafetyMarginLimbs = 2
)

// ProgressFunc receives normalized calculation progress in [0.0, 1.0].
type ProgressFunc func(progress float64)

// EmitFunc receives streamed sequence terms from StreamRange or StreamIndices.
// Slices passed to EmitFunc may alias rolling internal buffers in read-only
// mode and are valid only for the duration of the callback invocation.
type EmitFunc func(n uint64, fib, lucas arith.Nat) error

// Result holds the calculated Fibonacci and/or Lucas value(s).
type Result struct {
	Fib   arith.Nat
	Lucas arith.Nat
}

// Options configures sequence calculation, thresholds, memory budget, and GC.
type Options struct {
	Algo              Algorithm
	Sequence          Sequence
	ParallelThreshold int
	FFTThreshold      int
	StrassenThreshold int
	MemoryLimitBytes  uint64
	GCMode            GCMode
	Logger            *slog.Logger
}

// InvalidOptionError reports an invalid Options field.
type InvalidOptionError struct {
	Field   string
	Message string
}

// Error returns a formatted error message describing the invalid option.
func (e InvalidOptionError) Error() string {
	return fmt.Sprintf("fib: invalid option %s: %s", e.Field, e.Message)
}

// Validate validates o and returns InvalidOptionError on invalid fields.
// Zero values select package defaults. ThresholdDisabled (-1) is permitted for
// ParallelThreshold and FFTThreshold, and rejected for StrassenThreshold.
func (o Options) Validate() error {
	switch o.Algo {
	case "", AlgorithmFast, AlgorithmMatrix:
	default:
		return InvalidOptionError{Field: "Algo", Message: fmt.Sprintf("unsupported algorithm %q", o.Algo)}
	}
	switch o.Sequence {
	case "", SequenceFib, SequenceLucas, SequencePair:
	default:
		return InvalidOptionError{Field: "Sequence", Message: fmt.Sprintf("unsupported sequence %q", o.Sequence)}
	}
	switch o.GCMode {
	case "", GCModeAuto, GCModeAggressive, GCModeDisabled:
	default:
		return InvalidOptionError{Field: "GCMode", Message: fmt.Sprintf("unsupported GC mode %q", o.GCMode)}
	}
	if o.ParallelThreshold < ThresholdDisabled {
		return InvalidOptionError{Field: "ParallelThreshold", Message: fmt.Sprintf("must be >= %d, got %d", ThresholdDisabled, o.ParallelThreshold)}
	}
	if o.FFTThreshold < ThresholdDisabled {
		return InvalidOptionError{Field: "FFTThreshold", Message: fmt.Sprintf("must be >= %d, got %d", ThresholdDisabled, o.FFTThreshold)}
	}
	if o.StrassenThreshold < 0 {
		return InvalidOptionError{Field: "StrassenThreshold", Message: fmt.Sprintf("must be >= 0, got %d", o.StrassenThreshold)}
	}
	return nil
}

func normalizeOptions(opts Options) Options {
	if opts.Algo == "" {
		opts.Algo = AlgorithmFast
	}
	if opts.Sequence == "" {
		opts.Sequence = SequenceFib
	}
	if opts.GCMode == "" {
		opts.GCMode = GCModeAuto
	}
	if opts.ParallelThreshold == 0 {
		opts.ParallelThreshold = DefaultParallelThreshold
	}
	if opts.FFTThreshold == 0 {
		opts.FFTThreshold = DefaultFFTThreshold
	}
	if opts.StrassenThreshold == 0 {
		opts.StrassenThreshold = DefaultStrassenThreshold
	}
	return opts
}

// MemoryError indicates that the estimated memory requirement exceeds either the
// configured limit or the platform's addressable heap space.
type MemoryError struct {
	Requested     uint64
	Available     uint64
	Limit         uint64
	Unaddressable bool
}

// Error returns a human-readable description of the memory budget failure.
func (e MemoryError) Error() string {
	if e.Unaddressable {
		return fmt.Sprintf("memory error: unaddressable requirement %s (requested %d bytes > addressable %d bytes)",
			FormatBytes(e.Requested), e.Requested, e.Available)
	}
	return fmt.Sprintf("memory error: requested %s (%d bytes) exceeds available %s (%d bytes, limit %d)",
		FormatBytes(e.Requested), e.Requested, FormatBytes(e.Available), e.Available, e.Limit)
}
