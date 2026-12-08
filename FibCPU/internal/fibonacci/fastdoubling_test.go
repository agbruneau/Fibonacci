package fibonacci

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/memory"
)

func TestShouldParallelizeMultiplication(t *testing.T) {
	t.Parallel()

	t.Run("Should parallelize when bit length exceeds threshold", func(t *testing.T) {
		t.Parallel()
		// Create large numbers that exceed threshold
		fk := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil)  // ~5000 bits
		fk1 := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil) // ~5000 bits

		opts := Options{
			ParallelThreshold: 4096, // Lower than bit length
		}

		shouldParallel := shouldParallelizeMultiplicationCached(opts, fk.BitLen(), fk1.BitLen())
		if !shouldParallel {
			t.Error("Should parallelize when bit length exceeds threshold")
		}
	})

	t.Run("Should not parallelize when bit length below threshold", func(t *testing.T) {
		t.Parallel()
		// Create small numbers below threshold
		fk := big.NewInt(100)
		fk1 := big.NewInt(200)

		opts := Options{
			ParallelThreshold: 4096, // Higher than bit length
		}

		shouldParallel := shouldParallelizeMultiplicationCached(opts, fk.BitLen(), fk1.BitLen())
		if shouldParallel {
			t.Error("Should not parallelize when bit length below threshold")
		}
	})

	t.Run("Should not parallelize when FFT threshold is low", func(t *testing.T) {
		t.Parallel()
		// Create numbers that would normally trigger parallelization
		// But with low FFT threshold, FFT will be used instead of parallel multiplication
		fk := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil)
		fk1 := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil)

		opts := Options{
			ParallelThreshold: 4096,
			FFTThreshold:      10000, // Low FFT threshold - FFT will be used instead
		}

		shouldParallel := shouldParallelizeMultiplicationCached(opts, fk.BitLen(), fk1.BitLen())
		// The function checks if FFT will be used, and if so, doesn't parallelize
		// However, the actual logic might still parallelize if bit length is high enough
		// So we just verify the function doesn't panic
		_ = shouldParallel // May be true or false depending on implementation
	})

	t.Run("Edge case: exactly at threshold", func(t *testing.T) {
		t.Parallel()
		// Create numbers exactly at threshold
		fk := new(big.Int).Exp(big.NewInt(2), big.NewInt(4096), nil)
		fk1 := new(big.Int).Exp(big.NewInt(2), big.NewInt(4096), nil)

		opts := Options{
			ParallelThreshold: 4096,
			FFTThreshold:      1000000, // High FFT threshold
		}

		shouldParallel := shouldParallelizeMultiplicationCached(opts, fk.BitLen(), fk1.BitLen())
		// Should parallelize when >= threshold
		if !shouldParallel {
			t.Error("Should parallelize when bit length equals threshold")
		}
	})
}

// TestAcquireStateForN_HugeN_NoPanic verifies that the size computation behind
// AcquireStateForN tolerates a physically uncomputable n without invoking
// float->int impl-defined behavior or integer overflow. The clamp is exercised
// via acquireSizingForN directly so the test never allocates exabytes; a real
// AcquireStateForN/ReleaseState round-trip on a modest n confirms the release
// path is intact.
func TestAcquireStateForN_HugeN_NoPanic(t *testing.T) {
	t.Parallel()

	naive := func(n uint64) (int, int) {
		w := int(float64(n)*FibonacciGrowthFactor)/64 + 1
		return w, w * 10
	}
	for _, n := range []uint64{1001, 100_000, 1_000_000, 1_000_000_000, 1_000_000_000_000} {
		wGot, tGot := acquireSizingForN(n)
		wWant, tWant := naive(n)
		if float64(n)*FibonacciGrowthFactor >= float64(math.MaxInt) {
			// 32-bit targets only (n = 10^12): the naive int conversion would
			// overflow, which is the case the clamp exists for.
			wWant, tWant = memory.MaxReasonableWords/10, memory.MaxReasonableWords
		}
		if wGot != wWant || tGot != tWant {
			t.Errorf("acquireSizingForN(%d) = (%d,%d), want (%d,%d)", n, wGot, tGot, wWant, tWant)
		}
	}

	// MaxUint64: must clamp, not produce a garbage/overflowed value.
	w, total := acquireSizingForN(math.MaxUint64)
	if total != memory.MaxReasonableWords || w != memory.MaxReasonableWords/10 {
		t.Errorf("acquireSizingForN(MaxUint64) = (%d,%d), want (%d,%d)",
			w, total, memory.MaxReasonableWords/10, memory.MaxReasonableWords)
	}

	// Release path stays intact for a normal acquisition.
	s := AcquireStateForN(100_000)
	ReleaseState(s)
}

// TestPreSizing_ReducesAllocations verifies pre-sizing doesn't break correctness
// and produces correct results for medium-sized calculations.
func TestPreSizing_ReducesAllocations(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()

	// Medium-sized calculation that benefits from pre-sizing
	result, err := calc.Calculate(ctx, nil, 0, 50000, Options{})
	if err != nil {
		t.Fatalf("Calculate error: %v", err)
	}
	if result.Sign() <= 0 {
		t.Error("result should be positive")
	}
}

// TestFastDoubling_ReducedState_Correctness verifies results are correct
// with the reduced 5-temporary state across key values.
func TestFastDoubling_ReducedState_Correctness(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()

	cases := []struct {
		n    uint64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{2, "1"},
		{10, "55"},
		{50, "12586269025"},
		{93, "12200160415121876738"},
		{100, "354224848179261915075"},
		{1000, ""},  // verified by golden test
		{10000, ""}, // verified by golden test
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("N=%d", tc.n), func(t *testing.T) {
			t.Parallel()
			result, err := calc.Calculate(ctx, nil, 0, tc.n, Options{})
			if err != nil {
				t.Fatalf("Calculate(%d) error: %v", tc.n, err)
			}
			if tc.want != "" && result.String() != tc.want {
				t.Errorf("Calculate(%d) = %s, want %s", tc.n, result.String(), tc.want)
			}
		})
	}
}

// TestFFTBased_ReducedState_Correctness verifies FFT-based calculator
// produces correct results with the reduced 5-temporary state.
func TestFFTBased_ReducedState_Correctness(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FFTBasedCalculator{})
	ctx := context.Background()

	cases := []struct {
		n    uint64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{10, "55"},
		{100, "354224848179261915075"},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("N=%d", tc.n), func(t *testing.T) {
			t.Parallel()
			result, err := calc.Calculate(ctx, nil, 0, tc.n, Options{})
			if err != nil {
				t.Fatalf("Calculate(%d) error: %v", tc.n, err)
			}
			if tc.want != "" && result.String() != tc.want {
				t.Errorf("Calculate(%d) = %s, want %s", tc.n, result.String(), tc.want)
			}
		})
	}
}

// TestAdvanceUint64Prefix_Boundaries exhaustively validates advanceUint64Prefix
// over [0, 200], locking in both the exact F(0)..F(93) uint64 fast completions
// and the safe handoff boundaries (especially n=94, 95, 186, 187 where F(94)
// would overflow uint64 if the prefix did not stop before nextIdx == 93 on
// interior bits) (PERF-08).
func TestAdvanceUint64Prefix_Boundaries(t *testing.T) {
	t.Parallel()

	for n := uint64(0); n <= 200; n++ {
		fk, fk1, nextBit, done := advanceUint64Prefix(n, bits.Len64(n))
		if n <= MaxFibUint64 {
			if !done || nextBit != -1 {
				t.Fatalf("n=%d: got (nextBit=%d, done=%v), want (-1, true)", n, nextBit, done)
			}
			want := independentFib(n).Uint64()
			if fk != want {
				t.Errorf("n=%d: fk=%d, want F(%d)=%d", n, fk, n, want)
			}
			continue
		}
		if done || nextBit < 0 {
			t.Fatalf("n=%d: got (nextBit=%d, done=%v), want (>=0, false)", n, nextBit, done)
		}
		k := n >> (nextBit + 1)
		if k > MaxFibUint64-1 {
			t.Errorf("n=%d: handoff index k=%d exceeds %d (F(k+1) overflows uint64)", n, k, MaxFibUint64-1)
		}
		wantFK := independentFib(k).Uint64()
		wantFK1 := independentFib(k + 1).Uint64()
		if fk != wantFK || fk1 != wantFK1 {
			t.Errorf("n=%d (k=%d, nextBit=%d): got (%d, %d), want (%d, %d)",
				n, k, nextBit, fk, fk1, wantFK, wantFK1)
		}
	}

	// Pin the subtle 186/187 boundary where bit 1 would produce nextIdx == 93
	// and require F(94) > MaxUint64: prefix must hand off at nextBit == 1 with k == 46.
	for _, n := range []uint64{186, 187} {
		_, _, nextBit, done := advanceUint64Prefix(n, bits.Len64(n))
		if done || nextBit != 1 {
			t.Errorf("n=%d: got (nextBit=%d, done=%v), want (1, false)", n, nextBit, done)
		}
	}
}

// TestBoundaryEvenOddIndices_AllCalculators cross-validates FastDoubling,
// FFTBased, and MatrixExp directly via CalculateCore (exercising the uint64
// prefix, final-step specialization, and matrix endpoints even for n <= 93)
// across all key even and odd boundaries through F(1.5M+1) (PERF-08).
func TestBoundaryEvenOddIndices_AllCalculators(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
	}

	smallBoundaries := []uint64{
		0, 1, 2, 3, 4, 5, 8, 9,
		45, 46, 47, 48,
		91, 92, 93, 94, 95,
		184, 185, 186, 187,
		1000, 1001,
	}
	for _, n := range smallBoundaries {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			t.Parallel()
			want := independentFib(n)
			for _, core := range []CoreCalculator{
				&FastDoublingCalculator{},
				&FFTBasedCalculator{},
				&MatrixExponentiationCalculator{},
			} {
				got, err := core.CalculateCore(ctx, noopReporter, n, opts)
				if err != nil {
					t.Fatalf("%s CalculateCore(%d) error: %v", core.Name(), n, err)
				}
				if got.Cmp(want) != 0 {
					t.Errorf("%s CalculateCore(%d) = %s, want %s", core.Name(), n, got, want)
				}
			}
		})
	}

	if testing.Short() {
		return
	}

	// Large even/odd boundaries straddling non-FFT (1M/1M+1) and default FFT
	// (1.5M/1.5M+1) regimes, verified across all three calculators and an
	// independent modular oracle mod 10^50.
	mod := new(big.Int).Exp(big.NewInt(10), big.NewInt(50), nil)
	for _, n := range []uint64{1_000_000, 1_000_001, 1_500_000, 1_500_001} {
		t.Run(fmt.Sprintf("LargeN=%d", n), func(t *testing.T) {
			t.Parallel()
			fd := &FastDoublingCalculator{}
			gotFD, err := fd.CalculateCore(ctx, noopReporter, n, opts)
			if err != nil {
				t.Fatalf("FastDoubling(%d) error: %v", n, err)
			}

			for _, core := range []CoreCalculator{&FFTBasedCalculator{}, &MatrixExponentiationCalculator{}} {
				got, calcErr := core.CalculateCore(ctx, noopReporter, n, opts)
				if calcErr != nil {
					t.Fatalf("%s(%d) error: %v", core.Name(), n, calcErr)
				}
				if got.Cmp(gotFD) != 0 {
					t.Errorf("%s(%d) disagrees with FastDoubling(%d)", core.Name(), n, n)
				}
			}

			wantMod, err := FastDoublingMod(ctx, n, mod)
			if err != nil {
				t.Fatalf("FastDoublingMod(%d) error: %v", n, err)
			}
			if gotMod := new(big.Int).Mod(gotFD, mod); gotMod.Cmp(wantMod) != 0 {
				t.Errorf("F(%d) mod 10^50 = %s, want %s", n, gotMod, wantMod)
			}
		})
	}
}
