package fib

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func TestOptionsValidate(t *testing.T) {
	t.Parallel()

	validCases := []Options{
		{},
		{Algo: AlgorithmFast, Sequence: SequenceFib, GCMode: GCModeAuto},
		{Algo: AlgorithmMatrix, Sequence: SequenceLucas, GCMode: GCModeAggressive},
		{Sequence: SequencePair, GCMode: GCModeDisabled, ParallelThreshold: ThresholdDisabled, FFTThreshold: ThresholdDisabled, StrassenThreshold: 0},
		{ParallelThreshold: 1, FFTThreshold: 256, StrassenThreshold: 512},
	}
	for i, opts := range validCases {
		if err := opts.Validate(); err != nil {
			t.Errorf("validCase[%d] %+v unexpected error: %v", i, opts, err)
		}
	}

	invalidCases := []struct {
		name  string
		opts  Options
		field string
	}{
		{"algo_fft", Options{Algo: "fft"}, "Algo"},
		{"algo_unknown", Options{Algo: "bogus"}, "Algo"},
		{"seq_unknown", Options{Sequence: "tribonacci"}, "Sequence"},
		{"gc_unknown", Options{GCMode: "manual"}, "GCMode"},
		{"parallel_lt_minus1", Options{ParallelThreshold: -2}, "ParallelThreshold"},
		{"fft_lt_minus1", Options{FFTThreshold: -2}, "FFTThreshold"},
		{"strassen_minus1", Options{StrassenThreshold: -1}, "StrassenThreshold"},
		{"strassen_minus5", Options{StrassenThreshold: -5}, "StrassenThreshold"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.opts.Validate()
			if err == nil {
				t.Fatalf("expected error for %+v", tc.opts)
			}
			var inv InvalidOptionError
			if !errors.As(err, &inv) {
				t.Fatalf("expected InvalidOptionError, got %T: %v", err, err)
			}
			if inv.Field != tc.field {
				t.Errorf("Field = %q, want %q", inv.Field, tc.field)
			}
		})
	}
}

func TestProgress4Adic(t *testing.T) {
	t.Parallel()

	// nil-safe invocations must not panic
	reportStepProgress(nil, nil, 0, 10)
	var last float64 = -1
	reportStepProgress(nil, &last, 0, 10)
	reportStepProgress(func(float64) { t.Fatal("should not be called when lastReported is nil") }, nil, 0, 10)
	reportStepProgress(func(float64) { t.Fatal("should not be called when numBits <= 0") }, &last, 0, 0)

	var updates []float64
	last = -1
	const numBits = 20
	for i := numBits - 1; i >= 0; i-- {
		reportStepProgress(func(p float64) {
			updates = append(updates, p)
		}, &last, i, numBits)
	}
	if len(updates) < 2 {
		t.Fatalf("expected multiple updates, got %d", len(updates))
	}
	if updates[0] >= 0.05 {
		t.Errorf("first progress %f should be very small for MSB step", updates[0])
	}
	if updates[len(updates)-1] != 1.0 {
		t.Errorf("final progress = %f, want 1.0", updates[len(updates)-1])
	}
	for i := 1; i < len(updates); i++ {
		if updates[i] < updates[i-1] {
			t.Fatalf("non-monotonic progress at %d: %f < %f", i, updates[i], updates[i-1])
		}
		if i < len(updates)-1 && updates[i]-updates[i-1] < progressReportThreshold-1e-12 {
			t.Errorf("update %d did not coalesce below 0.01: %f -> %f", i, updates[i-1], updates[i])
		}
	}

	// Huge numBits must not overflow or return NaN
	if p := stepProgress(1, 10_000); p <= 0 || p >= 1 || math.IsNaN(p) {
		t.Errorf("stepProgress(1, 10000) = %v, want finite in (0,1)", p)
	}
}

func TestEstimateMemory_TwoRegimesAndConstants(t *testing.T) {
	t.Parallel()

	wantKnee := uint64(arith.DefaultNTTThresholdLimbs) * 8
	if NTTBudgetKneeBytes != wantKnee {
		t.Fatalf("NTTBudgetKneeBytes = %d, want %d", NTTBudgetKneeBytes, wantKnee)
	}

	const want10B uint64 = 16_973_106_240
	est10B := EstimateMemory(10_000_000_000)
	if est10B.TotalBytes != want10B {
		t.Fatalf("EstimateMemory(10B).TotalBytes = %d, want %d", est10B.TotalBytes, want10B)
	}

	const giB = uint64(1) << 30
	est100B := EstimateMemory(100_000_000_000)
	if est100B.TotalBytes < 36*giB || est100B.TotalBytes > 40*giB {
		t.Fatalf("EstimateMemory(100B) = %d (%.3f GiB), want in [36, 40] GiB", est100B.TotalBytes, float64(est100B.TotalBytes)/float64(giB))
	}
	if est100B.TotalBytes >= CompactNTTMemoryThreshold {
		t.Fatalf("EstimateMemory(100B) = %d >= CompactNTTMemoryThreshold %d", est100B.TotalBytes, CompactNTTMemoryThreshold)
	}

	if EstimateMemory(MaxFibUint64).TotalBytes >= 10<<20 {
		t.Errorf("n=%d should not carry baseline floor", MaxFibUint64)
	}
	if EstimateMemory(MaxFibUint64+1).TotalBytes < 10<<20 {
		t.Errorf("n=%d should carry baseline floor", MaxFibUint64+1)
	}

	var prev uint64
	for _, n := range []uint64{0, 1, 93, 94, 1000, 1_000_000, 100_000_000, 10_000_000_000, 18_550_000_000, 18_560_000_000, 50_000_000_000, 100_000_000_000, 200_000_000_000} {
		est := EstimateMemory(n)
		if est.TotalBytes < prev {
			t.Fatalf("non-monotonic at n=%d: %d < %d", n, est.TotalBytes, prev)
		}
		prev = est.TotalBytes
		if est.CacheBytes > 512<<20 {
			t.Fatalf("n=%d CacheBytes %d > 512 MiB", n, est.CacheBytes)
		}
		if est.StateBytes+est.FFTBufferBytes+est.CacheBytes+est.OverheadBytes != est.TotalBytes {
			t.Fatalf("n=%d component sum mismatch", n)
		}
	}

	if estMax := EstimateMemory(math.MaxUint64); estMax.TotalBytes < uint64(1)<<62 {
		t.Fatalf("EstimateMemory(MaxUint64) wrapped: %d", estMax.TotalBytes)
	}
}

func TestAddressableAndCanCalculate(t *testing.T) {
	t.Parallel()

	wantAddr := uint64(1) << 48
	if math.MaxUint == math.MaxUint32 {
		wantAddr = 1 << 32
	}
	if AddressableHeapBytes != wantAddr {
		t.Fatalf("AddressableHeapBytes = %d, want %d", AddressableHeapBytes, wantAddr)
	}
	if !IsAddressable(MemoryEstimate{TotalBytes: AddressableHeapBytes}) {
		t.Fatal("boundary must be addressable")
	}
	if IsAddressable(MemoryEstimate{TotalBytes: AddressableHeapBytes + 1}) {
		t.Fatal("above boundary must not be addressable")
	}
	if ok, _ := CanCalculate(math.MaxUint64, 0); ok {
		t.Fatal("MaxUint64 must not pass CanCalculate even with limit=0")
	}
	if ok, _ := CanCalculate(100_000_000, 1); ok {
		t.Fatal("100M must not pass 1-byte limit")
	}
	if ok, _ := CanCalculate(100, 0); !ok {
		t.Fatal("100 with limit=0 must pass")
	}
}

func TestParseMemoryLimitAndFormatting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want uint64
	}{
		{"1T", 1 << 40},
		{"2t", 2 << 40},
		{"8G", 8 << 30},
		{"512M", 512 << 20},
		{"1024K", 1 << 20},
		{"4096", 4096},
		{"18014398509481984K", math.MaxUint64},
	}
	for _, tc := range cases {
		got, err := ParseMemoryLimit(tc.in)
		if err != nil {
			t.Fatalf("ParseMemoryLimit(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseMemoryLimit(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}

	if _, err := ParseMemoryLimit(""); err == nil {
		t.Fatal("expected error for empty input")
	}
	if _, err := ParseMemoryLimit("1.5G"); !errors.Is(err, strconv.ErrSyntax) {
		t.Fatalf("expected ErrSyntax, got %v", err)
	}
	if _, err := ParseMemoryLimit("99999999999999999999K"); !errors.Is(err, strconv.ErrRange) {
		t.Fatalf("expected ErrRange, got %v", err)
	}

	if got := FormatBytes(1536); got != "1.5 KB" {
		t.Errorf("FormatBytes(1536) = %q", got)
	}
	if got := FormatBytes(1 << 40); got != "1.0 TB" {
		t.Errorf("FormatBytes(1TB) = %q", got)
	}
	est := MemoryEstimate{
		StateBytes:     2 << 30,
		FFTBufferBytes: 3 << 20,
		CacheBytes:     512 << 10,
		OverheadBytes:  100,
		TotalBytes:     1536,
	}
	wantFmt := "State: 2.0 GB, FFT: 3.0 MB, Cache: 512.0 KB, Overhead: 100 B, Total: 1.5 KB"
	if got := FormatMemoryEstimate(est); got != wantFmt {
		t.Errorf("FormatMemoryEstimate = %q, want %q", got, wantFmt)
	}

	memErr := MemoryError{Requested: 200, Available: 100, Limit: 100, Unaddressable: true}
	if !strings.Contains(memErr.Error(), "200") || !strings.Contains(memErr.Error(), "unaddressable") {
		t.Errorf("unexpected MemoryError string: %q", memErr.Error())
	}
	memErr2 := MemoryError{Requested: 200, Available: 100, Limit: 100}
	if !strings.Contains(memErr2.Error(), "200") || strings.Contains(memErr2.Error(), "unaddressable") {
		t.Errorf("unexpected MemoryError string: %q", memErr2.Error())
	}
}

func TestEstimateFIBCAndLUCCBytes(t *testing.T) {
	t.Parallel()

	if got := EstimateFIBCBytes(0); got != 24 {
		t.Errorf("EstimateFIBCBytes(0) = %d, want 24", got)
	}
	if got := EstimateFIBCBytes(92); got != 32 {
		t.Errorf("EstimateFIBCBytes(92) = %d, want 32", got)
	}
	if got := EstimateFIBCBytes(93); got != 40 {
		t.Errorf("EstimateFIBCBytes(93) = %d, want 40", got)
	}

	if got := EstimateLUCCBytes(0); got != 32 {
		t.Errorf("EstimateLUCCBytes(0) = %d, want 32", got)
	}
	if got := EstimateLUCCBytes(92); got != 32 {
		t.Errorf("EstimateLUCCBytes(92) = %d, want 32", got)
	}
	if got := EstimateLUCCBytes(93); got != 40 {
		t.Errorf("EstimateLUCCBytes(93) = %d, want 40", got)
	}
	if got := EstimateLUCCBytes(math.MaxUint64); got == 0 {
		t.Error("EstimateLUCCBytes(MaxUint64) wrapped")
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

	if NormalizeSequence("") != SequenceFib || NormalizeSequence("bogus") != SequenceFib ||
		NormalizeSequence(SequenceFib) != SequenceFib || NormalizeSequence(SequenceLucas) != SequenceLucas ||
		NormalizeSequence(SequencePair) != SequencePair {
		t.Fatal("NormalizeSequence mismatch")
	}
	invErr := InvalidOptionError{Field: "Algo", Message: "bad"}
	if !strings.Contains(invErr.Error(), "Algo") || !strings.Contains(invErr.Error(), "bad") {
		t.Fatalf("InvalidOptionError.Error() = %q", invErr.Error())
	}
	if satAdd(math.MaxUint64, 1) != math.MaxUint64 {
		t.Fatal("satAdd overflow did not saturate")
	}
}
