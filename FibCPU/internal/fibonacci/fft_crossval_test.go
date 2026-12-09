package fibonacci

import (
	"context"
	"math/big"
	"testing"
)

// TestCalculators_AboveDefaultFFTThreshold cross-validates the three
// calculators in the default FFT regime, then recoups the result against an
// independent modular oracle.
//
// The FFT branch of AdaptiveStrategy.ExecuteStep is taken when the operand
// exceeds DefaultFFTThreshold (220_000 bits, tuned from 500_000 in PERF-14),
// and the largest k a doubling loop reaches is about n/2. F(k) has about
// 0.694·k bits, so n = 1_500_000 gives an operand of ≈ 520k bits on the last
// step and stays well inside the FFT regime (EVAL-13).
func TestCalculators_AboveDefaultFFTThreshold(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FFT-regime cross-validation in -short mode")
	}
	t.Parallel()

	const n = uint64(1_500_000)

	ctx := context.Background()
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
	}

	fd := MustNewCalculator(&FastDoublingCalculator{})
	gotFD, err := fd.Calculate(ctx, nil, 0, n, opts)
	if err != nil {
		t.Fatalf("FastDoubling F(%d) failed: %v", n, err)
	}

	for _, core := range []CoreCalculator{&MatrixExponentiationCalculator{}, &FFTBasedCalculator{}} {
		got, calcErr := MustNewCalculator(core).Calculate(ctx, nil, 0, n, opts)
		if calcErr != nil {
			t.Fatalf("%s F(%d) failed: %v", core.Name(), n, calcErr)
		}
		if gotFD.Cmp(got) != 0 {
			t.Errorf("FastDoubling and %s disagree at F(%d)", core.Name(), n)
		}
	}

	// Independent binary modular oracle: the low 256 bits must match.
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	want := new(big.Int).And(gotFD, mask)
	gotMod := fibModPow2Test(n, mask)
	if gotMod.Cmp(want) != 0 {
		t.Errorf("binary modular oracle mismatch at F(%d) mod 2^256:\n  oracle = %x\n  F(n)   = %x",
			n, gotMod, want)
	}
}
