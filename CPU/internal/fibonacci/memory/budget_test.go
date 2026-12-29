package memory

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestEstimateMemoryUsage(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n        uint64
		minBytes uint64
		maxBytes uint64
	}{
		{1_000_000, 1_000_000, 50_000_000},
		{10_000_000, 10_000_000, 500_000_000},
		{1_000_000_000, 2_000_000_000, 6_000_000_000},
		{10_000_000_000, 14_000_000_000, 25_000_000_000},
		{50_000_000_000, 20 << 30, 32 << 30},
		{100_000_000_000, 36 << 30, 48 << 30},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("N=%d", tc.n), func(t *testing.T) {
			t.Parallel()
			est := EstimateMemoryUsage(tc.n)
			if est.TotalBytes < tc.minBytes {
				t.Errorf("estimate %d too low, want >= %d", est.TotalBytes, tc.minBytes)
			}
			if est.TotalBytes > tc.maxBytes {
				t.Errorf("estimate %d too high, want <= %d", est.TotalBytes, tc.maxBytes)
			}
		})
	}
}

// TestEstimateMemoryUsage_SaturatesNoWrap verifies that an extreme (physically
// uncomputable) n does not wrap TotalBytes toward a small value, which would
// silently defeat the CanCalculate memory guard.
func TestEstimateMemoryUsage_SaturatesNoWrap(t *testing.T) {
	t.Parallel()

	est := EstimateMemoryUsage(math.MaxUint64)
	if est.TotalBytes < uint64(1)<<62 {
		t.Errorf("TotalBytes wrapped: got %d, want >= %d", est.TotalBytes, uint64(1)<<62)
	}
}

// TestAddressableHeapBytes pins the ceiling per word size and the boundary of
// IsAddressable. The ceiling must sit far above every n the repository
// measures (F(100M) estimates ~1.6 GB) and below the estimate of the n that
// used to panic in the arena allocation (10^16, ~1.6e17 bytes).
func TestAddressableHeapBytes(t *testing.T) {
	t.Parallel()

	want := uint64(1) << 48
	if math.MaxUint == math.MaxUint32 {
		want = 1 << 32
	}
	if AddressableHeapBytes != want {
		t.Fatalf("AddressableHeapBytes = %d, want %d", AddressableHeapBytes, want)
	}

	if !IsAddressable(MemoryEstimate{TotalBytes: AddressableHeapBytes}) {
		t.Error("an estimate equal to the ceiling must be addressable")
	}
	if IsAddressable(MemoryEstimate{TotalBytes: AddressableHeapBytes + 1}) {
		t.Error("an estimate one byte above the ceiling must not be addressable")
	}
	if !IsAddressable(EstimateMemoryUsage(100_000_000)) {
		t.Error("F(100M), the repository's largest measured point, must be addressable")
	}
	for _, n := range []uint64{10_000_000_000_000_000, math.MaxUint64} {
		if IsAddressable(EstimateMemoryUsage(n)) {
			t.Errorf("F(%d) must not be addressable", n)
		}
	}
}

func TestParseMemoryLimit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input string
		want  uint64
	}{
		{"1T", 1024 * 1024 * 1024 * 1024},
		{"2t", 2 * 1024 * 1024 * 1024 * 1024},
		{"8G", 8 * 1024 * 1024 * 1024},
		{"512M", 512 * 1024 * 1024},
		{"1024K", 1024 * 1024},
		{"1073741824", 1073741824},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			got, err := ParseMemoryLimit(tc.input)
			if err != nil {
				t.Fatalf("ParseMemoryLimit(%q) error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("ParseMemoryLimit(%q) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}

// TestParseMemoryLimit_OverflowSaturates verifies that a value*multiplier
// product exceeding uint64 range saturates to math.MaxUint64 instead of
// silently wrapping to a small value, which would defeat the CanCalculate
// memory guard (memLimitBytes == 0 means "no limit").
func TestParseMemoryLimit_OverflowSaturates(t *testing.T) {
	t.Parallel()

	// 2^54 * 1024 (K multiplier) = 2^64, which wraps to 0 under raw uint64
	// multiplication.
	got, err := ParseMemoryLimit("18014398509481984K")
	if err != nil {
		t.Fatalf("ParseMemoryLimit() error: %v", err)
	}
	if got != math.MaxUint64 {
		t.Errorf("ParseMemoryLimit() = %d, want saturated %d (must not wrap to a small value)", got, uint64(math.MaxUint64))
	}
}

func TestParseMemoryLimit_Errors(t *testing.T) {
	t.Parallel()

	cases := []string{"", "abc", "-5G", "0x10M"}
	for _, input := range cases {
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			_, err := ParseMemoryLimit(input)
			if err == nil {
				t.Errorf("ParseMemoryLimit(%q) should return error", input)
			}
		})
	}
}

// TestParseMemoryLimit_ErrorIsTheCauseOnly pins the audit 2026-11-07 fix: the
// callers prefix `invalid memory limit "<value>"`, so the cause must neither
// repeat that prefix nor quote the suffix-stripped number ("1.5G" was reported
// as `invalid memory limit "1.5G": invalid memory limit "1.5": strconv...`).
func TestParseMemoryLimit_ErrorIsTheCauseOnly(t *testing.T) {
	t.Parallel()

	_, err := ParseMemoryLimit("1.5G")
	if err == nil {
		t.Fatal(`ParseMemoryLimit("1.5G") should return an error`)
	}
	msg := err.Error()
	if strings.Contains(msg, "invalid memory limit") || strings.Contains(msg, `"1.5"`) {
		t.Errorf("error %q repeats the caller's prefix or quotes the stripped value", msg)
	}
	if !errors.Is(err, strconv.ErrSyntax) {
		t.Errorf("error %q should wrap strconv.ErrSyntax", msg)
	}
	if _, err := ParseMemoryLimit("99999999999999999999K"); !errors.Is(err, strconv.ErrRange) {
		t.Errorf("an out-of-range number should wrap strconv.ErrRange, got %v", err)
	}
}

// TestFormatMemoryEstimate pins the exact rendering (field order and units)
// so a formatting regression cannot slip through unnoticed.
func TestFormatMemoryEstimate(t *testing.T) {
	t.Parallel()

	est := MemoryEstimate{
		StateBytes:     2 * 1024 * 1024 * 1024, // GB branch
		FFTBufferBytes: 3 * 1024 * 1024,        // MB branch
		CacheBytes:     512 * 1024,             // KB branch
		OverheadBytes:  100,                    // B branch
		TotalBytes:     1536,                   // fractional KB
	}
	got := FormatMemoryEstimate(est)
	want := "State: 2.0 GB, FFT: 3.0 MB, Cache: 512.0 KB, Overhead: 100 B, Total: 1.5 KB"
	if got != want {
		t.Errorf("FormatMemoryEstimate() = %q, want %q", got, want)
	}
}

func TestFormatBytesInternal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		b    uint64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		// Just below the GB threshold must stay in MB (rounds to 1024.0).
		{1024*1024*1024 - 1, "1024.0 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
		{5 * 1024 * 1024 * 1024, "5.0 GB"},
		// The TB branch exists for the AddressableHeapBytes refusal, whose
		// ceiling read "262144.0 GB" without it.
		{1024*1024*1024*1024 - 1, "1024.0 GB"},
		{1 << 40, "1.0 TB"},
		{1 << 48, "256.0 TB"},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d", tc.b), func(t *testing.T) {
			t.Parallel()
			if got := FormatBytes(tc.b); got != tc.want {
				t.Errorf("formatBytesInternal(%d) = %q, want %q", tc.b, got, tc.want)
			}
		})
	}
}

// TestSatMul covers the zero and overflow branches, which EstimateMemoryUsage
// never reaches (its operands are always non-zero and below the saturation
// point for the multipliers it uses). An unguarded a*b would wrap 2^32 * 2^32
// to 0 — exactly the small-value wrap satMul exists to prevent.
func TestSatMul(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		a, b uint64
		want uint64
	}{
		{"zero_left", 0, 5, 0},
		{"zero_right", 5, 0, 0},
		{"normal", 3, 4, 12},
		{"max_times_one_no_saturation", math.MaxUint64, 1, math.MaxUint64},
		{"saturates_max_times_two", math.MaxUint64, 2, math.MaxUint64},
		{"saturates_wrap_to_zero_case", 1 << 32, 1 << 32, math.MaxUint64},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := satMul(tc.a, tc.b); got != tc.want {
				t.Errorf("satMul(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// TestEstimateMemoryUsageEnvelope pins audit H-03. The estimate is a safety
// bound for --memory-limit, so the property that matters is directional: it
// must never fall below what a calculation really costs, or the flag validates
// runs that go on to exhaust the machine. The old model did exactly that,
// under-estimating by 5x to 12x at every measured point.
//
// The measured figures are MemStats.Sys deltas for the worst of the three
// algorithms at each n, one process per point
// (docs/audits/mem-baseline-2026-09.txt). They are machine-specific, so the
// upper bound is deliberately loose; the lower bound is the real assertion.
func TestEstimateMemoryUsageEnvelope(t *testing.T) {
	t.Parallel()

	const mb = 1 << 20
	// worstMeasuredMB is the largest Sys delta observed across fast / fft /
	// matrix / all at that index.
	tests := []struct {
		n               uint64
		worstMeasuredMB uint64
	}{
		{100_000, 6},
		{1_000_000, 23},
		{5_000_000, 34},
		{10_000_000, 141},
		{50_000_000, 536},
		{100_000_000, 617},
	}

	for _, tt := range tests {
		est := EstimateMemoryUsage(tt.n).TotalBytes
		measured := tt.worstMeasuredMB * mb

		if est < measured {
			t.Errorf("n=%d: estimate %d MB is BELOW the measured %d MB; --memory-limit would validate a run it cannot cover",
				tt.n, est/mb, tt.worstMeasuredMB)
		}
		// 4x leaves room for a slower machine or a different Go version while
		// still failing if a future edit inflates the model out of usefulness.
		if est > 4*measured {
			t.Errorf("n=%d: estimate %d MB is more than 4x the measured %d MB; the bound is too coarse to be useful",
				tt.n, est/mb, tt.worstMeasuredMB)
		}
	}
}

// TestEstimateMemoryUsageMonotonic guards the shape of the model: a larger
// index can never be cheaper, and the components must sum to the total.
func TestEstimateMemoryUsageMonotonic(t *testing.T) {
	t.Parallel()

	var prev uint64
	for _, n := range []uint64{0, 1, 93, 94, 1000, 100_000, 1_000_000, 10_000_000, 100_000_000, 1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000} {
		est := EstimateMemoryUsage(n)
		if est.TotalBytes < prev {
			t.Errorf("n=%d: total %d is below the previous index's %d", n, est.TotalBytes, prev)
		}
		prev = est.TotalBytes

		sum := est.StateBytes + est.FFTBufferBytes + est.CacheBytes + est.OverheadBytes
		if sum != est.TotalBytes {
			t.Errorf("n=%d: components sum to %d but TotalBytes is %d", n, sum, est.TotalBytes)
		}
		if est.CacheBytes > cacheMaxBytes {
			t.Errorf("n=%d: CacheBytes %d exceeds cacheMaxBytes %d", n, est.CacheBytes, cacheMaxBytes)
		}
	}
}

// TestEstimateMemoryUsageBaselineOnlyAboveSmallN checks that the fixed floor is
// not charged to indices that never build an arena or warm a pool: at or below
// MaxFibUint64, Calculate returns through calculateSmall.
func TestEstimateMemoryUsageBaselineOnlyAboveSmallN(t *testing.T) {
	t.Parallel()

	if got := EstimateMemoryUsage(baselineMinN).TotalBytes; got >= baselineBytes {
		t.Errorf("n=%d takes the small-N path and must not be charged the %d-byte floor, got %d",
			baselineMinN, baselineBytes, got)
	}
	if got := EstimateMemoryUsage(baselineMinN + 1).TotalBytes; got < baselineBytes {
		t.Errorf("n=%d engages the FFT machinery and must carry the floor, got %d", baselineMinN+1, got)
	}
}

func TestEstimateFIBCBytesAndRange(t *testing.T) {
	t.Parallel()

	if got := EstimateFIBCBytes(0); got != 24 {
		t.Errorf("EstimateFIBCBytes(0) = %d, want 24", got)
	}
	if got := EstimateFIBCBytes(1); got != 32 {
		t.Errorf("EstimateFIBCBytes(1) = %d, want 32", got)
	}
	if got := EstimateFIBCBytes(100); got < 32 {
		t.Errorf("EstimateFIBCBytes(100) = %d, want >= 32", got)
	}
	if got := EstimateFIBCBytes(math.MaxUint64); got == 0 {
		t.Error("EstimateFIBCBytes(MaxUint64) should not wrap to 0")
	}

	if got := EstimateFIBCRangeBytes(10, 5); got != 0 {
		t.Errorf("EstimateFIBCRangeBytes(10, 5) = %d, want 0", got)
	}
	if got := EstimateFIBCRangeBytes(0, 0); got != 24 {
		t.Errorf("EstimateFIBCRangeBytes(0, 0) = %d, want 24", got)
	}
	if got := EstimateFIBCRangeBytes(0, 10); got < 11*24 {
		t.Errorf("EstimateFIBCRangeBytes(0, 10) = %d, want >= %d", got, 11*24)
	}
	if got := EstimateFIBCRangeBytes(0, math.MaxUint64); got != math.MaxUint64 {
		t.Errorf("EstimateFIBCRangeBytes(0, MaxUint64) = %d, want MaxUint64", got)
	}
}

func TestEstimateMemoryUsage_NTTSegmentsAndMonotonicity(t *testing.T) {
	t.Parallel()

	const giB = uint64(1) << 30

	// F(10B) must remain bit-identical to ADR-0017 D4 / ADR-0016 D2 (~15.807 GiB).
	const want10BBytes uint64 = 16_973_106_240
	est10B := EstimateMemoryUsage(10_000_000_000)
	if est10B.TotalBytes != want10BBytes {
		t.Fatalf("F(10B) TotalBytes = %d, want %d (bit-identical to ADR-0017 D4)", est10B.TotalBytes, want10BBytes)
	}

	// F(18.55B) sits just below the 1536 MiB NTT knee (~28.246 GiB >= 28 GiB).
	est1855 := EstimateMemoryUsage(18_550_000_000)
	if est1855.TotalBytes < 28*giB {
		t.Errorf("F(18.55B) TotalBytes = %d (< 28 GiB)", est1855.TotalBytes)
	}

	// Component-wise and total monotonicity across the 15B..200B range.
	indices := []uint64{
		15_000_000_000,
		18_550_000_000,
		18_560_000_000,
		20_000_000_000,
		50_000_000_000,
		100_000_000_000,
		200_000_000_000,
	}
	var prev MemoryEstimate
	for i, n := range indices {
		est := EstimateMemoryUsage(n)
		if est.StateBytes+est.FFTBufferBytes+est.CacheBytes+est.OverheadBytes != est.TotalBytes {
			t.Fatalf("F(%d): component sum mismatch", n)
		}
		if i > 0 {
			if est.StateBytes < prev.StateBytes {
				t.Errorf("F(%d).StateBytes = %d < prev %d", n, est.StateBytes, prev.StateBytes)
			}
			if est.FFTBufferBytes < prev.FFTBufferBytes {
				t.Errorf("F(%d).FFTBufferBytes = %d < prev %d", n, est.FFTBufferBytes, prev.FFTBufferBytes)
			}
			if est.CacheBytes < prev.CacheBytes {
				t.Errorf("F(%d).CacheBytes = %d < prev %d", n, est.CacheBytes, prev.CacheBytes)
			}
			if est.OverheadBytes < prev.OverheadBytes {
				t.Errorf("F(%d).OverheadBytes = %d < prev %d", n, est.OverheadBytes, prev.OverheadBytes)
			}
			if est.TotalBytes < prev.TotalBytes {
				t.Errorf("F(%d).TotalBytes = %d < prev %d", n, est.TotalBytes, prev.TotalBytes)
			}
		}
		prev = est
	}

	est50B := EstimateMemoryUsage(50_000_000_000)
	if est50B.TotalBytes < 20*giB || est50B.TotalBytes > 32*giB {
		t.Errorf("F(50B) = %d (%.3f GiB), want in [20 GiB, 32 GiB]", est50B.TotalBytes, float64(est50B.TotalBytes)/float64(giB))
	}

	est100B := EstimateMemoryUsage(100_000_000_000)
	if est100B.TotalBytes < 36*giB || est100B.TotalBytes > 40*giB {
		t.Errorf("F(100B) = %d (%.3f GiB), want in [36 GiB, 40 GiB]", est100B.TotalBytes, float64(est100B.TotalBytes)/float64(giB))
	}

	est200B := EstimateMemoryUsage(200_000_000_000)
	est200BGiB := float64(est200B.TotalBytes) / float64(giB)
	if est200BGiB < 68.0 || est200BGiB > 70.0 {
		t.Errorf("F(200B) = %.3f GiB, want ~68.91 GiB in [68, 70] GiB", est200BGiB)
	}
}
