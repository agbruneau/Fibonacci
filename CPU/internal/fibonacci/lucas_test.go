package fibonacci

import (
	"context"
	"math"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

func iterFibAndLucasOracle(n uint64) (fib, lucas *big.Int) {
	fa, fb := big.NewInt(0), big.NewInt(1)
	la, lb := big.NewInt(2), big.NewInt(1)
	if n == 0 {
		return fa, la
	}
	if n == 1 {
		return fb, lb
	}
	tmp := new(big.Int)
	for i := uint64(2); i <= n; i++ {
		tmp.Add(fa, fb)
		fa.Set(fb)
		fb.Set(tmp)
		tmp.Add(la, lb)
		la.Set(lb)
		lb.Set(tmp)
	}
	return fb, lb
}

func assertPellExact(t *testing.T, n uint64, fn, ln *big.Int) {
	t.Helper()
	l2 := new(big.Int).Mul(ln, ln)
	f2 := new(big.Int).Mul(fn, fn)
	f2.Mul(f2, big.NewInt(5))
	lhs := new(big.Int).Sub(l2, f2)
	want := big.NewInt(4)
	if n&1 == 1 {
		want.SetInt64(-4)
	}
	if lhs.Cmp(want) != 0 {
		t.Fatalf("Pell identity failed at N=%d: L^2 - 5*F^2 = %s, want %s", n, lhs, want)
	}
}

func TestLucasAndPairParityAllNativeEngines(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	engines := []struct {
		name string
		calc Calculator
	}{
		{"fast", MustNewCalculator(&FastDoublingCalculator{})},
		{"matrix", MustNewCalculator(&MatrixExponentiationCalculator{})},
		{"fft", MustNewCalculator(&FFTBasedCalculator{})},
	}

	indices := []uint64{0, 1, 2, 3, 4, 5, 10, 46, 47, 91, 92, 93, 94, 95, 184, 185, 186, 187, 1000, 1001, 5000, 5001, 10000, 10001}
	optsList := []Options{
		{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold},
		{ParallelThreshold: 128, FFTThreshold: 256},
	}

	for _, n := range indices {
		wantFib, wantLucas := iterFibAndLucasOracle(n)
		assertPellExact(t, n, wantFib, wantLucas)

		for _, eng := range engines {
			for _, baseOpts := range optsList {
				// 1. SequenceLucas via Calculate
				lOpts := baseOpts
				lOpts.Sequence = SequenceLucas
				gotL, err := eng.calc.Calculate(ctx, nil, 0, n, lOpts)
				if err != nil {
					t.Fatalf("%s Calculate(lucas, %d): %v", eng.name, n, err)
				}
				if gotL.Cmp(wantLucas) != 0 {
					t.Fatalf("%s L(%d) mismatch: got bitlen %d, want bitlen %d", eng.name, n, gotL.BitLen(), wantLucas.BitLen())
				}

				// 2. SequenceLucas via CalculateSequence
				seqL, err := CalculateSequence(ctx, eng.calc, nil, 0, n, lOpts)
				if err != nil {
					t.Fatalf("%s CalculateSequence(lucas, %d): %v", eng.name, n, err)
				}
				if seqL.Fib != nil || seqL.Lucas == nil || seqL.Lucas.Cmp(wantLucas) != 0 {
					t.Fatalf("%s CalculateSequence(lucas, %d) mismatch", eng.name, n)
				}

				// 3. SequencePair via CalculateSequence
				pOpts := baseOpts
				pOpts.Sequence = SequencePair
				seqP, err := CalculateSequence(ctx, eng.calc, nil, 0, n, pOpts)
				if err != nil {
					t.Fatalf("%s CalculateSequence(pair, %d): %v", eng.name, n, err)
				}
				if seqP.Fib == nil || seqP.Lucas == nil {
					t.Fatalf("%s CalculateSequence(pair, %d) returned nil component", eng.name, n)
				}
				if seqP.Fib.Cmp(wantFib) != 0 || seqP.Lucas.Cmp(wantLucas) != 0 {
					t.Fatalf("%s CalculateSequence(pair, %d) mismatch", eng.name, n)
				}
				assertPellExact(t, n, seqP.Fib, seqP.Lucas)
			}
		}
	}
}

func TestLucasAndPairLargeFFTCrossParity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping large FFT Lucas parity test in -short mode")
	}
	t.Parallel()

	ctx := context.Background()
	fd := MustNewCalculator(&FastDoublingCalculator{})
	mat := MustNewCalculator(&MatrixExponentiationCalculator{})
	fft := MustNewCalculator(&FFTBasedCalculator{})

	opts := Options{
		Sequence:          SequencePair,
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      1024,
	}
	for _, n := range []uint64{100_000, 100_001} {
		rFD, err := CalculateSequence(ctx, fd, nil, 0, n, opts)
		if err != nil {
			t.Fatalf("fast pair(%d): %v", n, err)
		}
		rMat, err := CalculateSequence(ctx, mat, nil, 0, n, opts)
		if err != nil {
			t.Fatalf("matrix pair(%d): %v", n, err)
		}
		rFFT, err := CalculateSequence(ctx, fft, nil, 0, n, opts)
		if err != nil {
			t.Fatalf("fft pair(%d): %v", n, err)
		}
		if rFD.Fib.Cmp(rMat.Fib) != 0 || rFD.Fib.Cmp(rFFT.Fib) != 0 {
			t.Fatalf("F(%d) disagreement across fast/matrix/fft", n)
		}
		if rFD.Lucas.Cmp(rMat.Lucas) != 0 || rFD.Lucas.Cmp(rFFT.Lucas) != 0 {
			t.Fatalf("L(%d) disagreement across fast/matrix/fft", n)
		}
		// Verify L(n) == F(n+1) + F(n-1) via Pell mod small prime and exact bitlen.
		assertPellExact(t, n, rFD.Fib, rFD.Lucas)
	}
}

type stubNonTakahashiStrategy struct{}

func (stubNonTakahashiStrategy) Multiply(z, x, y *big.Int, _ Options) (*big.Int, error) {
	if z == nil {
		z = new(big.Int)
	}
	return z.Mul(x, y), nil
}

func (stubNonTakahashiStrategy) Square(z, x *big.Int, _ Options) (*big.Int, error) {
	if z == nil {
		z = new(big.Int)
	}
	return z.Mul(x, x), nil
}

func (stubNonTakahashiStrategy) Name() string { return "stub" }

func (s stubNonTakahashiStrategy) ExecuteStep(ctx context.Context, state *CalculationState, opts Options, inParallel bool) error {
	return executeDoublingStepMultiplications(ctx, s, state, opts, inParallel)
}

func (s stubNonTakahashiStrategy) ExecuteFinalStep(ctx context.Context, state *CalculationState, nOdd bool, opts Options, inParallel bool) error {
	return executeFinalDoublingStepMultiplications(ctx, s, state, nOdd, opts, inParallel)
}

type stubCoreOnlyCalc struct{}

func (stubCoreOnlyCalc) Name() string { return "stub-core" }
func (stubCoreOnlyCalc) CalculateCore(_ context.Context, _ progress.ProgressCallback, n uint64, _ Options) (*big.Int, error) {
	f, _ := iterFibAndLucasOracle(n)
	return f, nil
}

type stubCalcOnly struct{}

func (stubCalcOnly) Name() string { return "stub-calc" }
func (stubCalcOnly) Calculate(_ context.Context, _ chan<- progress.ProgressUpdate, _ int, n uint64, _ Options) (*big.Int, error) {
	f, _ := iterFibAndLucasOracle(n)
	return f, nil
}

func TestLucasFallbacksHelpersAndCancellation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Generic (non-Takahashi) DoublingFramework sequence fallback.
	fw := NewDoublingFramework(stubNonTakahashiStrategy{})
	for _, n := range []uint64{93, 94, 250, 251} {
		wantF, wantL := iterFibAndLucasOracle(n)
		s := AcquireStateForN(n)
		res, err := fw.ExecuteDoublingLoopSequence(ctx, func(float64) {}, n, Options{Sequence: SequencePair}, s, false)
		if err != nil {
			ReleaseState(s)
			t.Fatalf("generic pair(%d): %v", n, err)
		}
		fibOut := ReleaseStateWithResult(s, res.Fib)
		if fibOut.Cmp(wantF) != 0 || res.Lucas.Cmp(wantL) != 0 {
			t.Fatalf("generic pair(%d) mismatch", n)
		}
	}

	// Custom CoreCalculator fallback (CalculateSequence & Calculate).
	wrapped := MustNewCalculator(stubCoreOnlyCalc{})
	pChan := make(chan progress.ProgressUpdate, 8)
	res, err := CalculateSequence(ctx, wrapped, pChan, 0, 120, Options{Sequence: SequencePair})
	if err != nil {
		t.Fatalf("stubCoreOnlyCalc pair(120): %v", err)
	}
	wantF, wantL := iterFibAndLucasOracle(120)
	if res.Fib.Cmp(wantF) != 0 || res.Lucas.Cmp(wantL) != 0 {
		t.Fatalf("stubCoreOnlyCalc pair(120) mismatch")
	}
	gotL, err := wrapped.Calculate(ctx, nil, 0, 120, Options{Sequence: SequenceLucas})
	if err != nil || gotL.Cmp(wantL) != 0 {
		t.Fatalf("stubCoreOnlyCalc lucas(120) mismatch: err=%v", err)
	}

	// Custom Calculator (non-PairCalculator) fallback.
	for _, seq := range []string{SequenceFib, SequenceLucas, SequencePair} {
		for _, n := range []uint64{10, 120} {
			wF, wL := iterFibAndLucasOracle(n)
			r, rErr := CalculateSequence(ctx, stubCalcOnly{}, nil, 0, n, Options{Sequence: seq})
			if rErr != nil {
				t.Fatalf("stubCalcOnly(%s, %d): %v", seq, n, rErr)
			}
			if seq != SequenceLucas && r.Fib.Cmp(wF) != 0 {
				t.Fatalf("stubCalcOnly fib(%d) mismatch", n)
			}
			if seq != SequenceFib && r.Lucas.Cmp(wL) != 0 {
				t.Fatalf("stubCalcOnly lucas(%d) mismatch", n)
			}
		}
	}

	// addOneInPlace and subOneInPlace carry/borrow across word boundaries and zero/negative.
	z := new(big.Int).SetUint64(math.MaxUint64)
	addOneInPlace(z)
	if z.Cmp(new(big.Int).Lsh(big.NewInt(1), 64)) != 0 {
		t.Fatalf("addOneInPlace carry failed: %s", z)
	}
	subOneInPlace(z)
	if z.Cmp(new(big.Int).SetUint64(math.MaxUint64)) != 0 {
		t.Fatalf("subOneInPlace borrow failed: %s", z)
	}
	zero := new(big.Int)
	addOneInPlace(zero)
	if zero.Int64() != 1 {
		t.Fatalf("addOneInPlace(0) = %s", zero)
	}
	neg := big.NewInt(-3)
	addOneInPlace(neg)
	if neg.Int64() != -2 {
		t.Fatalf("addOneInPlace(-3) = %s", neg)
	}
	subOneInPlace(neg)
	if neg.Int64() != -3 {
		t.Fatalf("subOneInPlace(-2) = %s", neg)
	}

	// buildLucasFinalOddOperand exactness check: 3*a + c.
	aBig := new(big.Int).Lsh(big.NewInt(1), 200)
	aBig.Sub(aBig, big.NewInt(1))
	cBig := new(big.Int).Set(aBig)
	gotOddWords := buildLucasFinalOddOperand(aBig.Bits(), cBig.Bits())
	gotOdd := new(big.Int).SetBits(gotOddWords)
	wantOdd := new(big.Int).Mul(aBig, big.NewInt(3))
	wantOdd.Add(wantOdd, cBig)
	if gotOdd.Cmp(wantOdd) != 0 {
		t.Fatalf("buildLucasFinalOddOperand mismatch: got %s want %s", gotOdd, wantOdd)
	}

	// Cancellation & memory budget rejection in CalculateSequence.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	fd := MustNewCalculator(&FastDoublingCalculator{})
	if _, err := CalculateSequence(canceledCtx, fd, nil, 0, 1000, Options{Sequence: SequencePair}); err == nil {
		t.Error("expected cancellation error in CalculateSequence")
	}
	if _, err := CalculateSequence(ctx, fd, nil, 0, 10_000_000, Options{Sequence: SequencePair, MemoryLimitBytes: 1}); err == nil {
		t.Error("expected MemoryError in CalculateSequence with 1-byte budget")
	}
}

// TestLucasAndPairNTTPath verifies the 3-prime 64-bit NTT final step for both
// lucas and pair (even and odd N) by temporarily lowering bigfft.NTTThresholdWords.
func TestLucasAndPairNTTPath(t *testing.T) {
	origNTT := bigfft.NTTThresholdWords()
	defer bigfft.SetNTTThresholdWords(origNTT)
	bigfft.SetNTTThresholdWords(64)

	ctx := context.Background()
	fd := MustNewCalculator(&FastDoublingCalculator{})
	for _, n := range []uint64{10_000, 10_001} {
		wantF, wantL := iterFibAndLucasOracle(n)
		for _, seq := range []string{SequenceLucas, SequencePair} {
			opts := Options{
				Sequence:          seq,
				ParallelThreshold: DefaultParallelThreshold,
				FFTThreshold:      256,
			}
			got, err := CalculateSequence(ctx, fd, nil, 0, n, opts)
			if err != nil {
				t.Fatalf("NTT %s(%d): %v", seq, n, err)
			}
			if got.Lucas == nil || got.Lucas.Cmp(wantL) != 0 {
				t.Fatalf("NTT %s L(%d) mismatch", seq, n)
			}
			if seq == SequencePair {
				if got.Fib == nil || got.Fib.Cmp(wantF) != 0 {
					t.Fatalf("NTT pair F(%d) mismatch", n)
				}
				assertPellExact(t, n, got.Fib, got.Lucas)
			}
		}
	}
}
