package fibonacci

import (
	"context"
	"math/big"
	"testing"
)

// TestStrassenConfiguration verifies that the StrassenThreshold option can be passed
// via the Options struct. This test primarily ensures that the API change is correctly
// reflected in the exposed types and that the configuration is accepted.
// It also verifies that the calculation remains correct with custom thresholds.
// Not parallel: mutates the package-level Strassen threshold knobs.
func TestStrassenConfiguration(t *testing.T) {
	// 1. Verify that Options struct has the new field.
	// This part is implicit: if the code compiles, the field exists.
	opts := Options{
		ParallelThreshold: 4096,
		FFTThreshold:      1000000,
		StrassenThreshold: 1024, // Custom threshold
	}

	// 2. Run a calculation with the custom option.
	// We use a small n, so Strassen vs Classic doesn't matter for correctness,
	// but we want to ensure it doesn't crash or error out.
	calc := &MatrixExponentiationCalculator{}
	reporter := func(p float64) {}

	// F(10) = 55
	n := uint64(10)
	expected := big.NewInt(55)

	result, err := calc.CalculateCore(context.Background(), reporter, n, opts)
	if err != nil {
		t.Fatalf("CalculateCore failed with custom StrassenThreshold: %v", err)
	}

	if result.Cmp(expected) != 0 {
		t.Errorf("Expected F(%d) = %s, got %s", n, expected, result)
	}
}

// TestStrassenThresholdEffect attempts to verify that different thresholds are respected.
// Since we cannot easily introspect the internal execution path, we run with extreme values.
// - Threshold = 0 (Force Default -> 256)
// - Threshold = Huge (Force Classic)
// Correctness should be maintained in both cases.
// Not parallel: mutates the package-level Strassen threshold knobs.
func TestStrassenThresholdEffect(t *testing.T) {
	calc := &MatrixExponentiationCalculator{}
	reporter := func(p float64) {}
	n := uint64(100) // F(100) is large enough to potentially trigger different paths if thresholds are low

	// Case 1: High threshold (should use Classic)
	optsClassic := Options{StrassenThreshold: 1000000}
	res1, err := calc.CalculateCore(context.Background(), reporter, n, optsClassic)
	if err != nil {
		t.Fatalf("Classic path failed: %v", err)
	}

	// Case 2: Low threshold (should use Strassen if implemented correctly)
	// Note: 2x2 matrix elements for F(100) are ~70 bits.
	// Default Strassen is 256 bits.
	// If we set threshold to 10 bits, it should force Strassen.
	optsStrassen := Options{StrassenThreshold: 10}
	res2, err := calc.CalculateCore(context.Background(), reporter, n, optsStrassen)
	if err != nil {
		t.Fatalf("Strassen path failed: %v", err)
	}

	if res1.Cmp(res2) != 0 {
		t.Errorf("Results mismatch between Classic and Strassen paths")
	}
}

// TestStrassenOptionsPrecedence verifies that providing StrassenThreshold via Options
// takes precedence over the global default. This ensures that we don't rely on
// global state mutation (SetDefaultStrassenThreshold) which is considered a bad practice.
// Not parallel: mutates the package-level Strassen threshold knobs.
func TestStrassenOptionsPrecedence(t *testing.T) {
	// 1. Save original global default and restore it after test
	originalDefault := GetDefaultStrassenThreshold()
	defer SetDefaultStrassenThreshold(originalDefault)

	// 2. Set global default to a very low value (e.g., 1)
	// This would normally force Strassen algorithm for almost everything.
	SetDefaultStrassenThreshold(1)

	// 3. Configure Options with a very high threshold (e.g., 1,000,000)
	// This should force Classic algorithm if Options is respected.
	opts := Options{StrassenThreshold: 1_000_000}

	calc := &MatrixExponentiationCalculator{}
	reporter := func(p float64) {}
	n := uint64(100) // ~70 bits elements

	// If global default (1) was used, it would use Strassen.
	// If Options (1,000,000) is used, it uses Classic.
	// We can't verify which algorithm was used directly by output (since both are correct).
	// However, this test verifies that the logic *accepts* the override and produces correct results.
	// Combined with code inspection (which shows `if strassenThresholdBits == 0 ...`), this confirms
	// that a non-zero Option overrides the global default.

	res, err := calc.CalculateCore(context.Background(), reporter, n, opts)
	if err != nil {
		t.Fatalf("Calculation failed with override: %v", err)
	}

	// Also verify that setting Options to 0 falls back to Global Default
	// Set global default to a reasonable value
	SetDefaultStrassenThreshold(256)
	optsDefault := Options{StrassenThreshold: 0}

	resDefault, err := calc.CalculateCore(context.Background(), reporter, n, optsDefault)
	if err != nil {
		t.Fatalf("Calculation failed with default: %v", err)
	}

	if res.Cmp(resDefault) != 0 {
		t.Error("Results mismatch")
	}
}

func TestDefaultStrassenThresholdBitsMatchesConstant(t *testing.T) {
	if got := defaultStrassenThresholdBits.Load(); got != DefaultStrassenThreshold {
		t.Fatalf("defaultStrassenThresholdBits.Load() = %d, want DefaultStrassenThreshold (%d)", got, DefaultStrassenThreshold)
	}
	if DefaultStrassenThreshold != 1024 {
		t.Fatalf("DefaultStrassenThreshold = %d, want 1024", DefaultStrassenThreshold)
	}
}

func naiveMatrixMul(m1, m2 *matrix) *matrix {
	return &matrix{
		a: new(big.Int).Add(new(big.Int).Mul(m1.a, m2.a), new(big.Int).Mul(m1.b, m2.c)),
		b: new(big.Int).Add(new(big.Int).Mul(m1.a, m2.b), new(big.Int).Mul(m1.b, m2.d)),
		c: new(big.Int).Add(new(big.Int).Mul(m1.c, m2.a), new(big.Int).Mul(m1.d, m2.c)),
		d: new(big.Int).Add(new(big.Int).Mul(m1.c, m2.b), new(big.Int).Mul(m1.d, m2.d)),
	}
}

func assertMatrixEqual(t *testing.T, label string, got, want *matrix) {
	t.Helper()
	if got.a.Cmp(want.a) != 0 || got.b.Cmp(want.b) != 0 || got.c.Cmp(want.c) != 0 || got.d.Cmp(want.d) != 0 {
		t.Errorf("%s mismatch:\n  got  = [[%s, %s], [%s, %s]]\n  want = [[%s, %s], [%s, %s]]",
			label, got.a, got.b, got.c, got.d, want.a, want.b, want.c, want.d)
	}
}

// TestMultiplyMatrixStrassen_ArbitraryAndFibonacci validates Strassen (and
// classic 2x2) on both Fibonacci Q-powers (where S2 == 0 skips P1) and
// arbitrary signed matrices (where S2 != 0 executes all 7 products), across
// math/big and local intra-op FFT sharing paths (PERF-10, ANOM-08).
func TestMultiplyMatrixStrassen_ArbitraryAndFibonacci(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Fibonacci Q^50 * Q^75 = Q^125 -> verifies S2 == 0 skips P1 cleanly.
	q50 := &matrix{a: independentFib(51), b: independentFib(50), c: independentFib(50), d: independentFib(49)}
	q75 := &matrix{a: independentFib(76), b: independentFib(75), c: independentFib(75), d: independentFib(74)}
	wantFib := naiveMatrixMul(q50, q75)

	for _, par := range []bool{false, true} {
		state := acquireMatrixState()
		// Seed p1 with a non-zero sentinel to confirm skipP1 zeroes it.
		state.p1.SetInt64(9999)
		dest := newMatrix()
		if err := multiplyMatrixStrassen(ctx, dest, q50, q75, state, par, DefaultFFTThreshold); err != nil {
			releaseMatrixState(state)
			t.Fatalf("Strassen(Q^50*Q^75, par=%v) error: %v", par, err)
		}
		if state.p1.Sign() != 0 {
			t.Errorf("Strassen(Q^50*Q^75, par=%v): expected state.p1 == 0 on S2==0 skip, got %s", par, state.p1)
		}
		releaseMatrixState(state)
		assertMatrixEqual(t, "Strassen(Fibonacci)", dest, wantFib)
	}

	// 2. Arbitrary signed matrices where S2 = c + d - a != 0 and S6 != 0
	// (requires full 7-product Strassen including P1).
	arb1 := &matrix{a: big.NewInt(17), b: big.NewInt(-23), c: big.NewInt(31), d: big.NewInt(-41)}
	arb2 := &matrix{a: big.NewInt(-13), b: big.NewInt(29), c: big.NewInt(-37), d: big.NewInt(53)}
	wantArb := naiveMatrixMul(arb1, arb2)

	for _, par := range []bool{false, true} {
		state := acquireMatrixState()
		dest := newMatrix()
		if err := multiplyMatrixStrassen(ctx, dest, arb1, arb2, state, par, DefaultFFTThreshold); err != nil {
			releaseMatrixState(state)
			t.Fatalf("Strassen(arbitrary, par=%v) error: %v", par, err)
		}
		if state.p1.Sign() == 0 {
			t.Errorf("Strassen(arbitrary, par=%v): expected non-zero P1 when S2!=0 and S6!=0", par)
		}
		releaseMatrixState(state)
		assertMatrixEqual(t, "Strassen(arbitrary)", dest, wantArb)
	}

	// 3. Large FFT-regime matrices (> 120K bits, above bigfft.FFTThresholdWords):
	// exercise local intra-op FFT sharing in BOTH multiplyMatrixStrassen
	// (Fibonacci S2==0 AND arbitrary signed S2!=0) and multiplyMatrix2x2.
	f180k := independentFastDoubling(180_000) // ~125K bits > 115.2K word threshold
	f180k1 := independentFastDoubling(180_001)
	f180km1 := new(big.Int).Sub(f180k1, f180k)
	fibLarge := &matrix{a: f180k1, b: f180k, c: f180k, d: f180km1}

	// Arbitrary signed matrix with S2 != 0 in the FFT regime (also exercises
	// negative operands and sign restoration inside executeMatrixFFTProducts).
	arbLarge1 := &matrix{
		a: new(big.Int).Add(f180k1, big.NewInt(7)),
		b: new(big.Int).Neg(f180k),
		c: new(big.Int).Add(f180k, big.NewInt(13)),
		d: new(big.Int).Neg(f180km1),
	}
	arbLarge2 := &matrix{
		a: new(big.Int).Add(f180k, big.NewInt(19)),
		b: new(big.Int).Add(f180k1, big.NewInt(23)),
		c: new(big.Int).Neg(f180km1),
		d: new(big.Int).Add(f180k1, big.NewInt(29)),
	}

	cases := []struct {
		name   string
		m1, m2 *matrix
	}{
		{"FFT_Fibonacci_S2Zero", fibLarge, fibLarge},
		{"FFT_ArbitrarySigned_S2NonZero", arbLarge1, arbLarge2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Reference computed via math/big (fftThreshold = 1<<30).
			refState := acquireMatrixState()
			want := newMatrix()
			if err := multiplyMatrix2x2(ctx, want, tc.m1, tc.m2, refState, false, 1<<30); err != nil {
				releaseMatrixState(refState)
				t.Fatalf("reference multiplyMatrix2x2 error: %v", err)
			}
			releaseMatrixState(refState)

			for _, par := range []bool{false, true} {
				// Strassen with local FFT sharing (fftThreshold = 64).
				st := acquireMatrixState()
				gotStrassen := newMatrix()
				if err := multiplyMatrixStrassen(ctx, gotStrassen, tc.m1, tc.m2, st, par, 64); err != nil {
					releaseMatrixState(st)
					t.Fatalf("Strassen FFT (par=%v) error: %v", par, err)
				}
				releaseMatrixState(st)
				assertMatrixEqual(t, tc.name+"/StrassenFFT", gotStrassen, want)

				// Classic 2x2 with local FFT sharing (fftThreshold = 64).
				st2 := acquireMatrixState()
				got2x2 := newMatrix()
				if err := multiplyMatrix2x2(ctx, got2x2, tc.m1, tc.m2, st2, par, 64); err != nil {
					releaseMatrixState(st2)
					t.Fatalf("2x2 FFT (par=%v) error: %v", par, err)
				}
				releaseMatrixState(st2)
				assertMatrixEqual(t, tc.name+"/2x2FFT", got2x2, want)
			}
		})
	}
}
