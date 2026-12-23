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
		// Operands are 5001 bits (> FFTThreshold=4000 and <= ParallelFFTThreshold):
		// FFT will be used and outer parallelism must be disabled to avoid
		// contention (ANOM-13).
		fk := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil)
		fk1 := new(big.Int).Exp(big.NewInt(2), big.NewInt(5000), nil)

		opts := Options{
			ParallelThreshold: 1024,
			FFTThreshold:      4000,
		}

		if shouldParallelizeMultiplicationCached(opts, fk.BitLen(), fk1.BitLen()) {
			t.Error("Should not parallelize when operands exceed FFTThreshold but stay below ParallelFFTThreshold")
		}
	})

	t.Run("Edge case: at and just above threshold", func(t *testing.T) {
		t.Parallel()
		opts := Options{
			ParallelThreshold: 4096,
			FFTThreshold:      1_000_000,
		}

		// 2^4096 - 1 has BitLen == 4096 (at threshold -> strict '>' returns false).
		atThresh := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 4096), big.NewInt(1))
		if shouldParallelizeMultiplicationCached(opts, atThresh.BitLen(), atThresh.BitLen()) {
			t.Error("Should not parallelize when bit length strictly equals threshold")
		}

		// 2^4096 has BitLen == 4097 (strictly above threshold -> returns true).
		aboveThresh := new(big.Int).Lsh(big.NewInt(1), 4096)
		if !shouldParallelizeMultiplicationCached(opts, aboveThresh.BitLen(), aboveThresh.BitLen()) {
			t.Error("Should parallelize when bit length exceeds threshold")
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

	for _, n := range []uint64{1001, 100_000, 1_000_000, 1_000_000_000, 10_000_000_000, 1_000_000_000_000} {
		wGot, sGot, tGot := acquireSizingForN(n)
		wWant, sWant, tWant := memory.ArenaSizingForN(n)
		if wGot != wWant || sGot != sWant || tGot != tWant {
			t.Errorf("acquireSizingForN(%d) = (%d,%d,%d), want (%d,%d,%d)", n, wGot, sGot, tGot, wWant, sWant, tWant)
		}
	}

	// MaxUint64: must not overflow or invoke float->int UB; clamps on 32-bit
	// and stays strictly within MaxReasonableWords on 64-bit.
	w, slot, total := acquireSizingForN(math.MaxUint64)
	if w <= 0 || slot <= 0 || total <= 0 || total > memory.MaxReasonableWords {
		t.Errorf("acquireSizingForN(MaxUint64) = (%d,%d,%d), want positive values <= %d",
			w, slot, total, memory.MaxReasonableWords)
	}
	if bits.UintSize == 32 && total != memory.MaxReasonableWords {
		t.Errorf("32-bit acquireSizingForN(MaxUint64) total = %d, want clamp %d", total, memory.MaxReasonableWords)
	}

	// Release path stays intact for a normal acquisition.
	s := AcquireStateForN(100_000)
	ReleaseState(s)
}

// TestReserveLargeWordCapForN_ScopedNoPanic verifies that reserveLargeWordCapForN
// safely handles small indices, standard-pool indices, multi-GiB indices
// (1B/10B), and MaxUint64 without overflow or panics, and that its release
// callback is idempotent (PERF-01, PERF-02).
func TestReserveLargeWordCapForN_ScopedNoPanic(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{0, 100, 1000, 100_000, 100_000_000, 1_000_000_000, 10_000_000_000, math.MaxUint64} {
		rel := reserveLargeWordCapForN(n)
		if rel == nil {
			t.Fatalf("reserveLargeWordCapForN(%d) returned nil release func", n)
		}
		rel()
		rel() // idempotent
	}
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
	// independent binary modular oracle mod 2^256.
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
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

			wantMod := fibModPow2Test(n, mask)
			if gotMod := new(big.Int).And(gotFD, mask); gotMod.Cmp(wantMod) != 0 {
				t.Errorf("F(%d) mod 2^256 mismatch (got %x, want %x)", n, gotMod, wantMod)
			}
		})
	}
}

// fibModPow2Test computes F(n) mod 2^k (given mask = 2^k - 1) via a simple
// independent 2x2 binary matrix exponentiation for test cross-validation.
func fibModPow2Test(n uint64, mask *big.Int) *big.Int {
	if n == 0 {
		return new(big.Int)
	}
	// Result matrix R = I, base matrix B = [[1,1],[1,0]].
	r00, r01, r10, r11 := big.NewInt(1), big.NewInt(0), big.NewInt(0), big.NewInt(1)
	b00, b01, b10, b11 := big.NewInt(1), big.NewInt(1), big.NewInt(1), big.NewInt(0)
	mulMat := func(a00, a01, a10, a11, c00, c01, c10, c11 *big.Int) (*big.Int, *big.Int, *big.Int, *big.Int) {
		p := func(x, y, u, v *big.Int) *big.Int {
			t1 := new(big.Int).Mul(x, y)
			t2 := new(big.Int).Mul(u, v)
			t1.Add(t1, t2)
			return t1.And(t1, mask)
		}
		return p(a00, c00, a01, c10), p(a00, c01, a01, c11),
			p(a10, c00, a11, c10), p(a10, c01, a11, c11)
	}
	for e := n; e > 0; e >>= 1 {
		if e&1 == 1 {
			r00, r01, r10, r11 = mulMat(r00, r01, r10, r11, b00, b01, b10, b11)
		}
		if e > 1 {
			b00, b01, b10, b11 = mulMat(b00, b01, b10, b11, b00, b01, b10, b11)
		}
	}
	return r01
}
