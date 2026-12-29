package memory

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/CPU/internal/fibonacci/fibmath"
)

// AddressableHeapBytes is the most heap the Go runtime can map on this target:
// 2^48 bytes (256 TiB) on 64-bit platforms, the runtime's heapAddrBits, and
// the whole 4 GiB address space on 32-bit ones.
//
// An estimate above it is not a budget question that --memory-limit could
// answer: no machine this binary runs on can hold the calculation. Before this
// ceiling existed (audit 2026-11-07), such an n reached the arena allocation
// unchecked, and the run died there — "panic: runtime error: makeslice: len
// out of range" for n = 10^16 and above, "fatal error: out of memory" or a
// hang past --timeout below that — instead of exiting with a configuration
// error. IsAddressable is the check; config.ValidateMemoryBudget and
// fibonacci.CanCalculate both apply it, budget or no budget.
const AddressableHeapBytes uint64 = 1 << addressBits

// addressBits is 48 on 64-bit targets and 32 on 32-bit ones.
const addressBits = 32 + (bits.UintSize-32)/2

// IsAddressable reports whether an estimate fits the Go heap of this target.
func IsAddressable(est MemoryEstimate) bool {
	return est.TotalBytes <= AddressableHeapBytes
}

// MemoryEstimate holds the estimated memory usage for a calculation.
type MemoryEstimate struct {
	StateBytes     uint64 // big.Int state (5 temporaries)
	FFTBufferBytes uint64 // bump allocator + FFT buffers
	CacheBytes     uint64 // transform cache
	OverheadBytes  uint64 // GC + runtime overhead
	TotalBytes     uint64
}

// Multipliers and physical ceilings over the byte size of F(n). Below the
// cache and pool-warming caps (n <= ~50M), the linear multipliers sum to 180
// (6 + 10 + 48 + 2 + 114), preserving the 2026-09 worst-algorithm envelope
// across 100K..100M. Above 100M, capping the two bounded subsystems
// (TransformCache at 512 MiB and sync.Pool pre-warming at 768 MiB) prevents the
// 10x overshoot that previously predicted 145.5 GiB at F(10B) against 14.37 GiB
// measured RSS (PERF-03).
const (
	// stateMultiplier covers the CalculationArena (~2.66x F(n)) plus the
	// detached final result (~1.0x) and concurrent state headroom.
	stateMultiplier = 6
	// fftBufferMultiplier covers the FFT bump scratch (~2x) plus live PolValues
	// and Poly buffers across a doubling step.
	fftBufferMultiplier = 10
	// cacheMultiplier matches fibonacci.FFTCacheMaxBytesFactor, capped at
	// cacheMaxBytes to match fibonacci.FFTCacheMaxBytesCap (audit M-08, PERF-03).
	cacheMultiplier = 48
	// cacheMaxBytes is the hard ceiling on global FFT transform cache bytes,
	// mirroring fibonacci.FFTCacheMaxBytesCap (512 MiB).
	cacheMaxBytes uint64 = 512 << 20
	// overheadLinearMultiplier covers GC/runtime metadata that scales linearly
	// with operand size at 1B..10B.
	overheadLinearMultiplier = 2
	// overheadPoolWarmMultiplier covers sync.Pool pre-warming (up to 6 buffers
	// rounded up to power-of-four size classes) and --algo all concurrency up to
	// overheadPoolWarmMaxBytes (6 * 128 MiB = 768 MiB, matching bigfft's max
	// pre-warmed wordSlicePools class) (PERF-03).
	overheadPoolWarmMultiplier        = 114
	overheadPoolWarmMaxBytes   uint64 = 768 << 20

	// Two-regime sequential NTT memory knee (~F(18.56B)), aligned with
	// bigfft.DefaultNTTThresholdWords() * 8 (192M words * 8 B = 1536 MiB):
	// below NTTBudgetKneeBytes the Fermat model stays bit-identical
	// (preserving 0..10B estimates and covering Fermat up to ~F(18.55B));
	// above it the 3-prime 64-bit 5-smooth NTT engine with early arena
	// teardown uses a monotonic 2-regime envelope with 4x asymptotic slope
	// (nttStateMultiplier 1x + nttFFTMultiplier 3x + 0x marginal overhead),
	// bounding Compact mode (<= 40 GiB at F(100B) -> ~37.510 GiB).
	NTTBudgetKneeBytes uint64 = 1536 << 20
	nttStateMultiplier        = 1
	nttFFTMultiplier          = 3

	// baselineBytes is the floor that applies as soon as the FFT machinery is
	// engaged at all. It is not proportional to n: the smallest pool size
	// classes, the pre-warmed buffer counts and the Go runtime's own
	// structures cost the same at F(100k) as at F(1M). Without it the
	// F(1M) --algo all point (23 MB measured) came out at 22 MB, i.e. under.
	baselineBytes = 10 << 20

	// baselineMinN is the largest n handled by the uint64 fast path. Below it
	// Calculate returns through calculateSmall without warming a pool or
	// building an arena, so none of the fixed cost above is paid.
	//
	// It names the same constant as fibonacci.MaxFibUint64, which this package
	// cannot import, rather than a hand-copied 93 (audit TYP-04).
	baselineMinN = fibmath.MaxUint64Index
)

// EstimateMemoryUsage estimates the memory needed to compute F(n).
//
// The estimate is a SAFETY BOUND, deliberately biased high: its only consumers
// are --memory-limit (config.ValidateMemoryBudget) and the calculator-boundary
// guard (fibonacci.CanCalculate), and both exist to refuse work that would not
// fit. Under-estimating defeats the whole point; over-estimating refuses a
// calculation that would have fitted.
//
// Counting only five big.Int for the state, three for FFT buffers and two for
// the cache under-estimates by 5x to 12x (audit H-03): the model must also
// cover the CalculationArena (~2.66x F(n)) plus detached final result, FFT
// bump/buffer scratch, capped TransformCache (512 MiB) and sync.Pool
// pre-warming (768 MiB), and --algo all running three calculators at once
// (PERF-02, PERF-03). Historical 2026-09 MemStats.Sys deltas used to fit the
// 100K..100M envelope ("old est"):
//
//	n      old est   fast    fft   matrix    all
//	100k     0 MB     0       -       -        6
//	1M       1 MB     9      18      13       23
//	10M     12 MB    62      67     141      101
//	50M     62 MB   536       -       -        -
//	100M   124 MB   617     460       -        -
//
// A closed form is out of reach from this package: the dominant term is
// bigfft's pool pre-warming, whose power-of-four size classes make the true
// cost a step function that can jump 4x, and internal/bigfft cannot be
// imported here (internal/config imports this package, and the architecture
// gate forbids config -> bigfft). So the multipliers above are fitted to the
// worst algorithm at each measured n, which leaves the estimate between 1.0x
// and 2.5x the measured figure across the whole range — never under. The
// 2.5x appears at F(100M), which sits just past a size-class step.
//
// Above NTTBudgetKneeBytes (1536 MiB, ~F(18.56B), aligned with
// bigfft.DefaultNTTThresholdWords()*8), the estimator switches to the 2-regime
// sequential NTT envelope with 4x asymptotic slope (nttStateMultiplier = 1,
// nttFFTMultiplier = 3, capped linear overhead). Ratified scope (PRD §6.3 #2):
// above the knee, EstimateMemoryUsage deliberately bounds **Compact** mode
// (<= 40 GiB at F(100B), predicting ~37.510 GiB vs 28.32-31.37 GiB measured
// VmHWM, keeping TestCompactModeReachableAt100B green) and intentionally lies
// below measured **Direct** mode VmHWM (~40.39 GiB at F(100B), activated when
// --memory-limit is unset or >= 48 GiB).
//
// See docs/audits/mem-baseline-2026-09.txt for the raw measurements.
func EstimateMemoryUsage(n uint64) MemoryEstimate {
	bitsPerFib := fibmath.BitsFor(n)
	// bitsPerFib is non-negative (n is uint64) and at most ~1.3e19/64, so the
	// uint64 conversion is exact and cannot overflow — no intermediate int.
	wordsPerFib := uint64(bitsPerFib/64) + 1
	bytesPerFib := satMul(wordsPerFib, 8)

	// Saturating arithmetic: a silent uint64 wrap of total toward a small
	// value would let CanCalculate pass for a physically uncomputable n.
	// Defense-in-depth — for realistic n the result is bit-identical.
	var stateBytes, fftBytes, overheadLin uint64
	if bytesPerFib < NTTBudgetKneeBytes {
		stateBytes = satMul(bytesPerFib, stateMultiplier)
		fftBytes = satMul(bytesPerFib, fftBufferMultiplier)
		overheadLin = satMul(bytesPerFib, overheadLinearMultiplier)
	} else {
		stateBytes = max(satMul(NTTBudgetKneeBytes, stateMultiplier), satMul(bytesPerFib, nttStateMultiplier))
		fftBytes = max(satMul(NTTBudgetKneeBytes, fftBufferMultiplier), satMul(bytesPerFib, nttFFTMultiplier))
		overheadLin = satMul(NTTBudgetKneeBytes, overheadLinearMultiplier)
	}
	cacheBytes := min(satMul(bytesPerFib, cacheMultiplier), cacheMaxBytes)
	poolWarmBytes := min(satMul(bytesPerFib, overheadPoolWarmMultiplier), overheadPoolWarmMaxBytes)
	overheadBytes := satAdd(overheadLin, poolWarmBytes)
	if n > baselineMinN {
		overheadBytes = satAdd(overheadBytes, baselineBytes)
	}

	total := satAdd(satAdd(satAdd(stateBytes, fftBytes), cacheBytes), overheadBytes)
	return MemoryEstimate{
		StateBytes:     stateBytes,
		FFTBufferBytes: fftBytes,
		CacheBytes:     cacheBytes,
		OverheadBytes:  overheadBytes,
		TotalBytes:     total,
	}
}

// ParseMemoryLimit parses a human-readable memory limit (e.g., "8G", "512M", "2T").
func ParseMemoryLimit(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty memory limit")
	}

	multiplier := uint64(1)
	suffix := s[len(s)-1]
	switch suffix {
	case 'K', 'k':
		multiplier = 1024
		s = s[:len(s)-1]
	case 'M', 'm':
		multiplier = 1024 * 1024
		s = s[:len(s)-1]
	case 'G', 'g':
		multiplier = 1024 * 1024 * 1024
		s = s[:len(s)-1]
	case 'T', 't':
		multiplier = 1024 * 1024 * 1024 * 1024
		s = s[:len(s)-1]
	}

	// The cause only: both callers (config.Validate, config.MemoryLimitParseError)
	// already prefix `invalid memory limit "<value>"`. Repeating it printed the
	// prefix twice, the second time with the suffix stripped ("1.5G" quoted as
	// "1.5"); strconv's own message would quote that stripped value again.
	val, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) {
			err = numErr.Err // strconv.ErrSyntax or strconv.ErrRange
		}
		return 0, fmt.Errorf("want a whole number of bytes with an optional K, M, G or T suffix (%w)", err)
	}

	return satMul(val, multiplier), nil
}

// FormatMemoryEstimate returns a human-readable string of the estimate.
func FormatMemoryEstimate(est MemoryEstimate) string {
	return fmt.Sprintf("State: %s, FFT: %s, Cache: %s, Overhead: %s, Total: %s",
		formatBytesInternal(est.StateBytes),
		formatBytesInternal(est.FFTBufferBytes),
		formatBytesInternal(est.CacheBytes),
		formatBytesInternal(est.OverheadBytes),
		formatBytesInternal(est.TotalBytes))
}

// FormatBytes renders a byte count with a binary unit, from B up to TB.
func FormatBytes(b uint64) string { return formatBytesInternal(b) }

// EstimateFIBCBytes returns the canonical FIBC v1 frame size in bytes
// (24 + 8*ceil(bitlen/64)) for F(n), saturating on overflow.
func EstimateFIBCBytes(n uint64) uint64 {
	if n == 0 {
		return 24
	}
	bitsPerFib := fibmath.BitsFor(n)
	limbs := uint64(bitsPerFib/64) + 1
	return satAdd(24, satMul(limbs, 8))
}

// EstimateFIBCRangeBytes returns an upper-bound estimate in bytes for a
// contiguous FIBC v1 stream covering [start, end], saturating on overflow.
func EstimateFIBCRangeBytes(start, end uint64) uint64 {
	if end < start {
		return 0
	}
	count := uint64(math.MaxUint64)
	if start != 0 || end != math.MaxUint64 {
		count = end - start + 1
	}
	avgBits := (fibmath.BitsFor(start) + fibmath.BitsFor(end)) / 2
	var avgLimbs uint64
	if end > 0 {
		avgLimbs = uint64(avgBits/64) + 1
	}
	perFrame := satAdd(24, satMul(avgLimbs, 8))
	return satMul(count, perFrame)
}

func formatBytesInternal(b uint64) string {
	switch {
	case b >= 1024*1024*1024*1024:
		return fmt.Sprintf("%.1f TB", float64(b)/(1024*1024*1024*1024))
	case b >= 1024*1024*1024:
		return fmt.Sprintf("%.1f GB", float64(b)/(1024*1024*1024))
	case b >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(b)/(1024*1024))
	case b >= 1024:
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// satMul multiplies a and b, saturating to math.MaxUint64 on overflow instead
// of wrapping. The wrap would otherwise turn a huge estimate into a small one.
func satMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
}

// satAdd adds a and b, saturating to math.MaxUint64 on overflow instead of
// wrapping.
func satAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}
