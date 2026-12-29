package fibonacci

import (
	"context"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
)

// TestMatrixExponentiation_FFTPathIsolation closes an audit coverage gap:
// the golden test compares all calculators at DEFAULT thresholds, where the
// matrix path may never route a multiplication through the FFT tier. If the
// matrix x FFT coupling broke, every existing test would still pass. This
// test forces the routing decision both ways on the same input and requires
// identical results, so a regression in the matrix FFT path (or in the
// Strassen + FFT combination) fails loudly.
//
// N must be chosen against bigfft's INPUT operand sizes, not the final
// result: bigfft.MulTo/SqrTo apply their own 1800-word (~115k-bit) gate on
// the operands, and the largest F(N)-sized value is only the OUTPUT of the
// final multiply. Simulating ExecuteMatrixLoop's schedule: at N=600k the
// largest squaring operands are the elements of Q^262144 (~2844 words),
// which pass the gate, yielding 3 FFT-eligible squarings and 1 FFT-eligible
// multiply per run. (At N=300k the max input was 1422 words — every
// operation silently fell back to math/big and the test asserted nothing
// about the transforms.)
func TestMatrixExponentiation_FFTPathIsolation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping FFT-path isolation (N=600k) in -short mode")
	}
	t.Parallel()

	const n = 600_000
	calc := &MatrixExponentiationCalculator{}
	ctx := context.Background()

	run := func(name string, opts Options) string {
		t.Helper()
		res, err := calc.CalculateCore(ctx, noopReporter, n, opts)
		if err != nil {
			t.Fatalf("%s: CalculateCore(F(%d)) failed: %v", name, n, err)
		}
		return res.Text(16)
	}

	// Reference: FFT and Strassen disabled (thresholds above any operand).
	want := run("fft-off", Options{
		FFTThreshold:      1 << 30,
		ParallelThreshold: 4096,
		StrassenThreshold: 1 << 30,
	})

	// FFT forced: every multiplication above 64 bits routes through the
	// bigfft tier of smartMultiply/smartSquare.
	if got := run("fft-forced", Options{
		FFTThreshold:      64,
		ParallelThreshold: 4096,
		StrassenThreshold: 1 << 30,
	}); got != want {
		t.Error("matrix exponentiation result differs when FFT path is forced")
	}

	// FFT + Strassen forced together: exercises the executeTasks /
	// executeMixedTasks batch dispatch with FFT-tier multiplications.
	if got := run("fft+strassen-forced", Options{
		FFTThreshold:      64,
		ParallelThreshold: 4096,
		StrassenThreshold: 128,
	}); got != want {
		t.Error("matrix exponentiation result differs when FFT and Strassen paths are forced")
	}
}

// TestFFTMulSignedPolValues_BumpAndPoolMatch verifies that fftMulSignedPolValues
// produces identical signed products whether executing sequentially with a
// BumpAllocator (MulWithBump + InvTransformWithBump) or concurrently via the
// pool path (Mul + InvTransform) (PERF-10, ANOM-08).
func TestFFTMulSignedPolValues_BumpAndPoolMatch(t *testing.T) {
	t.Parallel()

	// Build two ~2048-word operands (above bigfft's 1800-word floor) with
	// non-trivial word patterns so pointwise products exercise full carries.
	const words = 2048
	xWords := make([]big.Word, words)
	yWords := make([]big.Word, words)
	for i := range words {
		xWords[i] = big.Word(uint64(i)*0x9E3779B97F4A7C15 + 0x12345)
		yWords[i] = big.Word(uint64(i)*0xBF58476D1CE4E5B9 + 0x6789B)
	}
	x := new(big.Int).SetBits(xWords)
	y := new(big.Int).SetBits(yWords)
	wantPos := new(big.Int).Mul(x, y)
	wantNeg := new(big.Int).Neg(wantPos)

	targetWords := 2*words + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)
	nWords := bigfft.ValueSize(k, m, 2)
	ba := bigfft.AcquireBumpAllocator(bigfft.EstimateTransformBumpCapacity(targetWords))
	defer bigfft.ReleaseBumpAllocator(ba)

	pxPoly := bigfft.PolyFromIntPooled(x, k, m)
	defer pxPoly.Release()
	px, err := pxPoly.TransformWithBump(nWords, ba)
	if err != nil {
		t.Fatalf("forward transform x failed: %v", err)
	}
	defer px.Release()

	ba.Reset()
	pyPoly := bigfft.PolyFromIntPooled(y, k, m)
	defer pyPoly.Release()
	py, err := pyPoly.TransformWithBump(nWords, ba)
	if err != nil {
		t.Fatalf("forward transform y failed: %v", err)
	}
	defer py.Release()

	for _, neg := range []bool{false, true} {
		want := wantPos
		if neg {
			want = wantNeg
		}

		gotBump := new(big.Int)
		if err := fftMulSignedPolValues(gotBump, m, &px, &py, neg, ba); err != nil {
			t.Fatalf("fftMulSignedPolValues(neg=%v, bump) error: %v", neg, err)
		}
		if gotBump.Cmp(want) != 0 {
			t.Errorf("fftMulSignedPolValues(neg=%v, bump) mismatch", neg)
		}

		gotPool := new(big.Int)
		if err := fftMulSignedPolValues(gotPool, m, &px, &py, neg, nil); err != nil {
			t.Fatalf("fftMulSignedPolValues(neg=%v, pool) error: %v", neg, err)
		}
		if gotPool.Cmp(want) != 0 {
			t.Errorf("fftMulSignedPolValues(neg=%v, pool) mismatch", neg)
		}
	}
}

// TestMatrixExponentiation_TransformCacheMixedMParity guards against false
// TransformCache hits when multiplyMatrixFibSymmetric and squareFibPowerMatrix
// transform the same operand with distinct chunk widths m1 != m2 that map to
// the same (k, n) pair. At N = 10_445_568 (bit 20: (k=10, m=22, n=48) followed
// by (k=10, m=23, n=48)), a missing p.M / chunk-boundary term in
// computePolyKey silently corrupted Q^(2^21) and produced the wrong bit length
// (PERF-10, ANOM-08).
//
// Not parallel: configures and clears the process-global TransformCache.
func TestMatrixExponentiation_TransformCacheMixedMParity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping F(10_445_568) matrix FFT cache parity test in -short mode")
	}

	const n = 10_445_568
	orig := bigfft.GetTransformCache().Config()
	defer func() {
		bigfft.GetTransformCache().Clear()
		bigfft.SetTransformCacheConfig(orig)
	}()

	enabled := true
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
		FFTCacheEnabled:   &enabled,
	}
	configureFFTCache(opts, n)
	bigfft.GetTransformCache().Clear()

	ctx := context.Background()
	matrixCalc := &MatrixExponentiationCalculator{}
	got, err := matrixCalc.CalculateCore(ctx, noopReporter, n, opts)
	if err != nil {
		t.Fatalf("MatrixExponentiationCalculator.CalculateCore(%d) error: %v", n, err)
	}
	if stats := bigfft.GetTransformCache().Stats(); stats.Size == 0 {
		t.Fatalf("expected TransformCache to be active and populated during matrix FFT run, got Size=0")
	}

	fastCalc := &FastDoublingCalculator{}
	want, err := fastCalc.CalculateCore(ctx, noopReporter, n, opts)
	if err != nil {
		t.Fatalf("FastDoublingCalculator.CalculateCore(%d) error: %v", n, err)
	}

	if got.Sign() <= 0 || got.BitLen() != want.BitLen() || got.Cmp(want) != 0 {
		t.Fatalf("F(%d) matrix vs fast-doubling mismatch: got sign=%d bits=%d, want sign=%d bits=%d",
			n, got.Sign(), got.BitLen(), want.Sign(), want.BitLen())
	}
}

// TestFFTThresholdParityBetweenFastAndMatrix verifies that lowering
// opts.FFTThreshold below bigfft's 1800-word floor genuinely activates the FFT
// path in FastDoubling, FFTOnlyStrategy, AND MatrixExp (EX-C8.1).
//
// Not parallel: reads/clears the process-global TransformCache.
func TestFFTThresholdParityBetweenFastAndMatrix(t *testing.T) {
	origCache := bigfft.GetTransformCache().Config()
	t.Cleanup(func() {
		bigfft.GetTransformCache().Clear()
		bigfft.SetTransformCacheConfig(origCache)
	})

	// Choose n = 20_000 (F(20_000) ~ 13_885 bits ~ 217 64-bit words << 1800 words)
	// and FFTThreshold = 1000 bits so every calculator enters FFT well below
	// bigfft.defaultFFTThresholdWords (1800).
	const n = 20_000
	const fftBits = 1000
	enabled := true
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      fftBits,
		StrassenThreshold: DefaultStrassenThreshold,
		FFTCacheMinBitLen: 64,
		FFTCacheEnabled:   &enabled,
	}

	ctx := context.Background()
	fd := &FastDoublingCalculator{}
	fftCalc := &FFTBasedCalculator{}
	matCalc := &MatrixExponentiationCalculator{}

	want, err := fd.CalculateCore(ctx, noopReporter, n, Options{FFTThreshold: 1 << 30})
	if err != nil {
		t.Fatalf("reference FastDoubling(%d) failed: %v", n, err)
	}

	gotFD, err := fd.CalculateCore(ctx, noopReporter, n, opts)
	if err != nil || gotFD.Cmp(want) != 0 {
		t.Fatalf("FastDoubling(%d, FFTThreshold=%d) mismatch: err=%v", n, fftBits, err)
	}

	gotFFT, err := fftCalc.CalculateCore(ctx, noopReporter, n, opts)
	if err != nil || gotFFT.Cmp(want) != 0 {
		t.Fatalf("FFTBased(%d, FFTThreshold=%d) mismatch: err=%v", n, fftBits, err)
	}

	// MatrixExp uses TransformCachedWithBump in executeMatrixFFTProducts and
	// squareTwoMatrixElementsFFT; verify cache population proves FFT entry
	// below bigfft's 1800-word floor.
	bigfft.SetTransformCacheConfig(bigfft.TransformCacheConfig{
		MaxEntries: 64,
		MinBitLen:  64,
		Enabled:    true,
	})
	bigfft.GetTransformCache().Clear()

	gotMat, err := matCalc.CalculateCore(ctx, noopReporter, n, opts)
	if err != nil || gotMat.Cmp(want) != 0 {
		t.Fatalf("MatrixExp(%d, FFTThreshold=%d) mismatch: err=%v", n, fftBits, err)
	}
	if stats := bigfft.GetTransformCache().Stats(); stats.Size == 0 {
		t.Fatalf("MatrixExp(%d, FFTThreshold=%d) bypassed FFT below 1800 words (TransformCache Size=0)", n, fftBits)
	}

	// Verify smartMultiplyContext, smartSquareContext, and FFTOnlyStrategy.Multiply/Square
	// directly enter bigfft below 1800 words without hitting math/big fallback.
	x := new(big.Int).Set(want) // ~217 words < 1800 words
	y := new(big.Int).Add(want, big.NewInt(12345))
	wantMul := new(big.Int).Mul(x, y)
	wantSqr := new(big.Int).Mul(x, x)

	checkPopulatesCache := func(label string, fn func() (*big.Int, error), expected *big.Int) {
		t.Helper()
		bigfft.GetTransformCache().Clear()
		got, fnErr := fn()
		if fnErr != nil || got.Cmp(expected) != 0 {
			t.Fatalf("%s failed: err=%v", label, fnErr)
		}
		if stats := bigfft.GetTransformCache().Stats(); stats.Size == 0 {
			t.Fatalf("%s did not enter bigfft below 1800 words (TransformCache Size=0)", label)
		}
	}

	checkPopulatesCache("smartMultiplyContext", func() (*big.Int, error) {
		return smartMultiplyContext(ctx, new(big.Int), x, y, fftBits, false)
	}, wantMul)
	checkPopulatesCache("smartSquareContext", func() (*big.Int, error) {
		return smartSquareContext(ctx, new(big.Int), x, fftBits)
	}, wantSqr)

	fftOnly := &FFTOnlyStrategy{}
	checkPopulatesCache("FFTOnlyStrategy.Multiply", func() (*big.Int, error) {
		return fftOnly.Multiply(new(big.Int), x, y, opts)
	}, wantMul)
	checkPopulatesCache("FFTOnlyStrategy.Square", func() (*big.Int, error) {
		return fftOnly.Square(new(big.Int), x, opts)
	}, wantSqr)
}
