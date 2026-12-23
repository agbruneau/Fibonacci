package metrics

import (
	"math"
	"math/big"
	"testing"
	"time"
)

func TestCompute(t *testing.T) {
	t.Parallel()

	if ind := Compute(nil, 10, time.Second); ind.DoublingSteps != 0 || ind.IsEven {
		t.Fatalf("Compute(nil) = %+v, want zero Indicators", ind)
	}

	// F(12) = 144 (even because 3 | 12)
	f12 := big.NewInt(144)
	ind := Compute(f12, 12, 2*time.Second)
	if !ind.IsEven {
		t.Error("expected IsEven=true for n=12")
	}
	if ind.DoublingSteps != 4 {
		t.Errorf("DoublingSteps = %d, want 4", ind.DoublingSteps)
	}
	if ind.BitsPerSecond <= 0 || ind.DigitsPerSecond <= 0 || ind.StepsPerSecond <= 0 {
		t.Errorf("expected positive throughput metrics: %+v", ind)
	}
	if ind.GoldenRatioDeviation <= 0 {
		t.Errorf("expected positive golden ratio deviation for small n=12: %+v", ind)
	}

	// Zero duration skips throughput division
	ind0 := Compute(big.NewInt(1), 1, 0)
	if ind0.BitsPerSecond != 0 || ind0.GoldenRatioDeviation != 0 || ind0.IsEven {
		t.Errorf("Compute(n=1, dur=0) = %+v", ind0)
	}
}

func TestComputeLive(t *testing.T) {
	t.Parallel()

	// Invalid / edge inputs
	for _, tc := range []struct {
		n        uint64
		progress float64
		elapsed  time.Duration
	}{
		{0, 0.5, time.Second},
		{1, 0.5, time.Second},
		{100, 0, time.Second},
		{100, -0.5, time.Second},
		{100, math.NaN(), time.Second},
		{100, math.Inf(1), time.Second},
		{100, 0.5, 0},
	} {
		ind := ComputeLive(tc.n, tc.progress, tc.elapsed)
		if ind.BitsPerSecond != 0 || ind.DigitsPerSecond != 0 {
			t.Errorf("ComputeLive(%d, %v, %v) = %+v, want zero throughput", tc.n, tc.progress, tc.elapsed, ind)
		}
	}

	// Progress > 1.0 clamped to 1.0
	ind := ComputeLive(1000, 1.5, time.Second)
	ind1 := ComputeLive(1000, 1.0, time.Second)
	if ind.BitsPerSecond != ind1.BitsPerSecond || ind.DigitsPerSecond != ind1.DigitsPerSecond {
		t.Errorf("progress clamping failed: %+v vs %+v", ind, ind1)
	}
	if ind.IsEven {
		t.Error("expected IsEven=false for n=1000")
	}
}

func TestFormatThroughput(t *testing.T) {
	t.Parallel()

	bitCases := []struct {
		in   float64
		want string
	}{
		{-1, "0 bit/s"},
		{math.NaN(), "0 bit/s"},
		{math.Inf(1), "0 bit/s"},
		{500, "500 bit/s"},
		{2_500, "2.50 Kbit/s"},
		{3_500_000, "3.50 Mbit/s"},
		{4_500_000_000, "4.50 Gbit/s"},
	}
	for _, tc := range bitCases {
		if got := FormatBitsPerSecond(tc.in); got != tc.want {
			t.Errorf("FormatBitsPerSecond(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}

	digitCases := []struct {
		in   float64
		want string
	}{
		{-1, "0 digits/s"},
		{math.NaN(), "0 digits/s"},
		{math.Inf(-1), "0 digits/s"},
		{42, "42 digits/s"},
		{1_500, "1.50 K digits/s"},
		{2_500_000, "2.50 M digits/s"},
		{3_500_000_000, "3.50 G digits/s"},
	}
	for _, tc := range digitCases {
		if got := FormatDigitsPerSecond(tc.in); got != tc.want {
			t.Errorf("FormatDigitsPerSecond(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
