package bigfft

import (
	"math"
	"testing"
)

// TestLog2PhiIsExact keeps this package's copy of fibmath.GrowthFactor exact:
// the truncated 0.69424 it replaced under-sized buffers from n = 10^8.
func TestLog2PhiIsExact(t *testing.T) {
	t.Parallel()
	if want := math.Log2(math.Phi); log2Phi != want {
		t.Errorf("log2Phi = %v, want math.Log2(math.Phi) = %v", log2Phi, want)
	}
}

func TestEstimateMemoryNeeds(t *testing.T) {
	t.Parallel()

	// Architecture-independent verification against GetFFTParams(2*wordLen+2)
	// and valueSize(k, m, 2) across small through huge Fibonacci indices.
	for _, n := range []uint64{0, 100, 1_000_000, 10_000_000, 100_000_000} {
		got := EstimateMemoryNeeds(n)
		bitLen := uint64(float64(n) * log2Phi)
		wordLen := int((bitLen + uint64(_W) - 1) / uint64(_W))
		k, m := GetFFTParams(2*wordLen + 2)
		nWords := valueSize(k, m, 2)
		want := MemoryEstimate{
			MaxWordSliceSize:   (nWords + 1) << k,
			MaxFermatSize:      nWords + 1,
			MaxNatSliceSize:    1 << k,
			MaxFermatSliceSize: 1 << k,
		}
		if got != want {
			t.Errorf("EstimateMemoryNeeds(%d) = %+v, want %+v", n, got, want)
		}
	}

	// Pin exact 64-bit values to ensure pool warming targets the true FFT
	// buckets (e.g. MaxFermatSize = 113 -> bucket 128 at N=10M instead of the
	// old 524288 heuristic that wasted 24 MiB) (PERF-02, ANOM-05).
	if _W == 64 {
		tests := []struct {
			name string
			n    uint64
			want MemoryEstimate
		}{
			{
				name: "Small n",
				n:    100,
				want: MemoryEstimate{
					MaxWordSliceSize:   32,
					MaxFermatSize:      4,
					MaxNatSliceSize:    8,
					MaxFermatSliceSize: 8,
				},
			},
			{
				name: "Medium n (1M)",
				n:    1_000_000,
				want: MemoryEstimate{
					MaxWordSliceSize:   50_176,
					MaxFermatSize:      49,
					MaxNatSliceSize:    1024,
					MaxFermatSliceSize: 1024,
				},
			},
			{
				name: "Large n (10M)",
				n:    10_000_000,
				want: MemoryEstimate{
					MaxWordSliceSize:   462_848,
					MaxFermatSize:      113,
					MaxNatSliceSize:    4096,
					MaxFermatSliceSize: 4096,
				},
			},
			{
				name: "Huge n (100M)",
				n:    100_000_000,
				want: MemoryEstimate{
					MaxWordSliceSize:   5_259_264,
					MaxFermatSize:      321,
					MaxNatSliceSize:    16_384,
					MaxFermatSliceSize: 16_384,
				},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				got := EstimateMemoryNeeds(tt.n)
				if got != tt.want {
					t.Errorf("EstimateMemoryNeeds(%d) = %+v, want %+v", tt.n, got, tt.want)
				}
			})
		}
	}
}

// TestEstimateMemoryNeedsOverflowSafe guards against int/int64 overflow under
// extreme Fibonacci indices, especially on 32-bit targets (GOARCH=386) where
// (nWords+1)<<k and 2*wordLen+2 can exceed math.MaxInt32 (PERF-02).
func TestEstimateMemoryNeedsOverflowSafe(t *testing.T) {
	t.Parallel()
	extremes := []uint64{
		0,
		1_000_000_000,
		100_000_000_000,
		1 << 50,
		math.MaxUint64,
	}
	for _, n := range extremes {
		got := EstimateMemoryNeeds(n)
		if got.MaxWordSliceSize <= 0 || got.MaxFermatSize <= 0 ||
			got.MaxNatSliceSize <= 0 || got.MaxFermatSliceSize <= 0 {
			t.Errorf("EstimateMemoryNeeds(%d) produced non-positive field: %+v", n, got)
		}
	}
}
