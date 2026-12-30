package fib

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func TestSignedNatOps(t *testing.T) {
	t.Parallel()

	// All 4 sign combinations + zero normalization + independent copyFrom.
	vals := []int64{-100, -17, -1, 0, 1, 17, 100}
	for _, vx := range vals {
		for _, vy := range vals {
			var sx, sy, sum, diff signedNat
			if vx < 0 {
				sx = signedNat{neg: true, abs: arith.Nat{uint64(-vx)}}
			} else if vx > 0 {
				sx = signedNat{abs: arith.Nat{uint64(vx)}}
			}
			if vy < 0 {
				sy = signedNat{neg: true, abs: arith.Nat{uint64(-vy)}}
			} else if vy > 0 {
				sy = signedNat{abs: arith.Nat{uint64(vy)}}
			}

			sum.add(&sx, &sy)
			wantSum := big.NewInt(vx + vy)
			if sum.toBigIntForTest().Cmp(wantSum) != 0 {
				t.Fatalf("(%d) + (%d): got %v, want %v", vx, vy, sum.toBigIntForTest(), wantSum)
			}
			if vx+vy == 0 && sum.neg {
				t.Fatalf("zero sum must have !neg")
			}

			diff.sub(&sx, &sy)
			wantDiff := big.NewInt(vx - vy)
			if diff.toBigIntForTest().Cmp(wantDiff) != 0 {
				t.Fatalf("(%d) - (%d): got %v, want %v", vx, vy, diff.toBigIntForTest(), wantDiff)
			}
			if vx-vy == 0 && diff.neg {
				t.Fatalf("zero diff must have !neg")
			}
		}
	}

	// Independent copyFrom (0 aliasing).
	var a, b signedNat
	a.setUint64(42)
	b.copyFrom(&a)
	a.abs[0] = 999
	if b.abs[0] != 42 {
		t.Fatalf("copyFrom aliased backing slice: b.abs[0]=%d", b.abs[0])
	}
	b.negate()
	if !b.neg || b.cmp(&a) >= 0 {
		t.Fatal("negate or cmp failed")
	}
	var z signedNat
	z.neg = true
	if !z.isZero() {
		t.Fatal("isZero must return true on empty abs")
	}
	z.normalizeZero()
	if z.neg {
		t.Fatal("normalizeZero must canonicalize neg=false on empty abs")
	}
}

func (s *signedNat) toBigIntForTest() *big.Int {
	if s.isZero() {
		return new(big.Int)
	}
	v := natToBigInt(s.abs)
	if s.neg {
		v.Neg(v)
	}
	return v
}

func TestMatrixOps_ExactnessAndNonAliasing(t *testing.T) {
	t.Parallel()

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	state := newMatrixState()
	defer releaseMatrixStateTo(state, nil)

	// 1. isFibSymMatrix + multiplyMatrixFibSymmetric independent dest.c copy.
	m1 := newMatrix()
	m1.setBaseQ()
	m2 := newMatrix()
	m2.setBaseQ()
	if !isFibSymMatrix(m1, &state.s1) {
		t.Fatal("Q must be FibSym")
	}
	dest := newMatrix()
	if err := multiplyMatrixFibSymmetric(context.Background(), eng, dest, m1, m2, state, false, DefaultFFTThreshold); err != nil {
		t.Fatalf("multiplyMatrixFibSymmetric: %v", err)
	}
	// Mutating dest.b must not mutate dest.c (no slice aliasing).
	dest.b.abs[0] ^= 1
	if dest.c.abs[0] == dest.b.abs[0] {
		t.Fatal("multiplyMatrixFibSymmetric aliased dest.b and dest.c")
	}

	// 2. Arbitrary matrices: Strassen vs 2x2 across Tier 1 and Fermat LocalFFTCache (FFTThreshold: 64).
	makeArb := func(a, b, c, d int64) *matrix {
		m := newMatrix()
		setI := func(dst *signedNat, v int64) {
			if v < 0 {
				dst.setUint64(uint64(-v))
				dst.neg = true
			} else {
				dst.setUint64(uint64(v))
			}
		}
		setI(&m.a, a)
		setI(&m.b, b)
		setI(&m.c, c)
		setI(&m.d, d)
		return m
	}

	// 2a. Small signed arbitrary matrices + P1 skip case (a=b=1, c=0, d=1 -> S2=0).
	arb1 := makeArb(1, 1, 0, 1)
	arb2 := makeArb(-3, 5, 7, -11)
	d2x2 := newMatrix()
	dStr := newMatrix()
	if err := multiplyMatrix2x2(context.Background(), eng, d2x2, arb1, arb2, state, false, ThresholdDisabled); err != nil {
		t.Fatalf("multiplyMatrix2x2: %v", err)
	}
	if err := multiplyMatrixStrassen(context.Background(), eng, dStr, arb1, arb2, state, true, ThresholdDisabled); err != nil {
		t.Fatalf("multiplyMatrixStrassen: %v", err)
	}
	for _, pair := range []struct {
		name string
		x, y *signedNat
	}{
		{"a", &d2x2.a, &dStr.a},
		{"b", &d2x2.b, &dStr.b},
		{"c", &d2x2.c, &dStr.c},
		{"d", &d2x2.d, &dStr.d},
	} {
		if pair.x.cmp(pair.y) != 0 {
			t.Fatalf("Strassen vs 2x2 mismatch on %s: %v != %v", pair.name, pair.x.toBigIntForTest(), pair.y.toBigIntForTest())
		}
	}

	// 2b. Large arbitrary matrices triggering LocalFFTCache + MulInverse (FFTThreshold: 64).
	bigArb1 := newMatrix()
	bigArb2 := newMatrix()
	for _, dst := range []*signedNat{&bigArb1.a, &bigArb1.b, &bigArb1.c, &bigArb1.d, &bigArb2.a, &bigArb2.b, &bigArb2.c, &bigArb2.d} {
		dst.abs = arith.Nat{0x123456789ABCDEF0, 0x0FEDCBA987654321, 0x1111222233334444}
	}
	bigArb1.b.neg = true
	bigArb2.c.neg = true
	if err := multiplyMatrix2x2(context.Background(), eng, d2x2, bigArb1, bigArb2, state, true, 64); err != nil {
		t.Fatalf("multiplyMatrix2x2 FFT: %v", err)
	}
	if err := multiplyMatrixStrassen(context.Background(), eng, dStr, bigArb1, bigArb2, state, true, 64); err != nil {
		t.Fatalf("multiplyMatrixStrassen FFT: %v", err)
	}
	for _, pair := range []struct {
		name string
		x, y *signedNat
	}{
		{"a", &d2x2.a, &dStr.a},
		{"b", &d2x2.b, &dStr.b},
		{"c", &d2x2.c, &dStr.c},
		{"d", &d2x2.d, &dStr.d},
	} {
		if pair.x.cmp(pair.y) != 0 {
			t.Fatalf("FFT Strassen vs 2x2 mismatch on %s", pair.name)
		}
	}

	// 3. All 3 branches of squareSymmetricMatrix (FibPower det=-1/+1, general FibSym, general Sym).
	symGen := makeArb(7, 3, 3, 2) // a - d = 5 != b = 3
	sqSym := newMatrix()
	if err := squareSymmetricMatrix(context.Background(), eng, sqSym, symGen, state, false, ThresholdDisabled); err != nil {
		t.Fatalf("squareSymmetricMatrix general: %v", err)
	}
	sq2x2 := newMatrix()
	if err := multiplyMatrix2x2(context.Background(), eng, sq2x2, symGen, symGen, state, false, ThresholdDisabled); err != nil {
		t.Fatalf("multiplyMatrix2x2 sq: %v", err)
	}
	if sqSym.a.cmp(&sq2x2.a) != 0 || sqSym.b.cmp(&sq2x2.b) != 0 || sqSym.c.cmp(&sq2x2.c) != 0 || sqSym.d.cmp(&sq2x2.d) != 0 {
		t.Fatal("squareSymmetricMatrix general mismatch vs 2x2")
	}

	// General FibSym (knownFibDet == 0, a - d == b) via FFT.
	fibSymBig := newMatrix()
	fibSymBig.b.abs = arith.Nat{1, 2, 3}
	fibSymBig.c.copyFrom(&fibSymBig.b)
	fibSymBig.d.abs = arith.Nat{4, 5, 6}
	fibSymBig.a.add(&fibSymBig.b, &fibSymBig.d)
	state.knownFibDet = 0
	if err := squareSymmetricMatrix(context.Background(), eng, sqSym, fibSymBig, state, true, 64); err != nil {
		t.Fatalf("squareSymmetricMatrix FibSym FFT: %v", err)
	}
	if err := multiplyMatrix2x2(context.Background(), eng, sq2x2, fibSymBig, fibSymBig, state, false, ThresholdDisabled); err != nil {
		t.Fatalf("multiplyMatrix2x2 FibSym ref: %v", err)
	}
	if sqSym.a.cmp(&sq2x2.a) != 0 || sqSym.b.cmp(&sq2x2.b) != 0 || sqSym.d.cmp(&sq2x2.d) != 0 {
		t.Fatal("squareSymmetricMatrix FibSym FFT mismatch vs 2x2")
	}
}

func TestMatrix_ShouldParallelizeAsymmetricWindow(t *testing.T) {
	t.Parallel()

	opts := Options{
		ParallelThreshold: 16_384,
		FFTThreshold:      220_000,
	}
	// Asymmetric product: minOpBits <= FFTThreshold, maxOpBits > ParallelThreshold -> true (single-threaded Tier 1 Strassen/2x2 tasks).
	if !shouldParallelizeMatrix(opts, 100_000, 5_000_000) {
		t.Fatal("asymmetric product with minOpBits <= FFTThreshold should parallelize")
	}
	// Both > FFTThreshold, maxOpBits <= 1M -> false.
	if shouldParallelizeMatrix(opts, 300_000, 900_000) {
		t.Fatal("both > FFTThreshold and max <= 1M should not parallelize")
	}
	// Both > FFTThreshold, maxOpBits in (1M, 4M] -> true.
	if !shouldParallelizeMatrix(opts, 300_000, 2_000_000) {
		t.Fatal("both > FFTThreshold in (1M, 4M] should parallelize")
	}
	// Both > FFTThreshold, maxOpBits > 4M -> false.
	if shouldParallelizeMatrix(opts, 300_000, 4_500_000) {
		t.Fatal("both > FFTThreshold > 4M should not parallelize")
	}
	// ParallelThreshold disabled (-1) -> false.
	optsDis := Options{ParallelThreshold: ThresholdDisabled, FFTThreshold: 220_000}
	if shouldParallelizeMatrix(optsDis, 300_000, 2_000_000) {
		t.Fatal("disabled ParallelThreshold must still be checked by caller")
	}
}

func TestMatrix_SequencesAndEdgeCases(t *testing.T) {
	t.Parallel()

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4})
	defer func() { _ = eng.Close() }()
	r := NewRunner(eng)

	for _, n := range []uint64{0, 1, 2, 3, 92, 93, 94, 1000, 5000, 5001} {
		for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
			optsFast := Options{Algo: AlgorithmFast, Sequence: seq, FFTThreshold: 256}
			optsMat := Options{Algo: AlgorithmMatrix, Sequence: seq, FFTThreshold: 256}

			resFast, err := r.Calculate(context.Background(), n, optsFast, nil)
			if err != nil {
				t.Fatalf("fast(%d, %s): %v", n, seq, err)
			}
			var lastP float64 = -1
			resMat, err := r.Calculate(context.Background(), n, optsMat, func(p float64) { lastP = p })
			if err != nil {
				t.Fatalf("matrix(%d, %s): %v", n, seq, err)
			}
			if lastP != 1.0 {
				t.Fatalf("matrix(%d, %s) final progress = %v, want 1.0", n, seq, lastP)
			}
			if resFast.Fib.Cmp(resMat.Fib) != 0 || resFast.Lucas.Cmp(resMat.Lucas) != 0 {
				t.Fatalf("matrix(%d, %s) differs from fast", n, seq)
			}
		}
	}

	// Cancellation check inside matrix loop (pre-canceled and mid-flight).
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.calculateMatrix(cctx, 10_000, Options{Algo: AlgorithmMatrix, Sequence: SequenceFib}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	midCtx, midCancel := context.WithCancel(context.Background())
	defer midCancel()
	if _, err := r.Calculate(midCtx, 200_000, Options{Algo: AlgorithmMatrix}, func(p float64) {
		if p > 0.05 {
			midCancel()
		}
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected mid-flight matrix cancel, got %v", err)
	}
}

func TestMatrixStateOversized_ActiveAndRetainedCap(t *testing.T) {
	t.Parallel()

	// Active bit length > MaxPooledBitLen
	over := MaxPooledBitLen/64 + 1
	s1 := newMatrixState()
	s1.p1.abs = make(arith.Nat, over)
	s1.p1.abs[over-1] = 1
	if !matrixStateOversized(s1) {
		t.Fatal("active oversized p1 must mark matrixState oversized")
	}
	returned := false
	releaseMatrixStateTo(s1, func(any) { returned = true })
	if returned {
		t.Fatal("oversized matrixState must not return to pool")
	}

	// Retained zeroed backing capacity > 781_250 limbs
	s2 := newMatrixState()
	s2.t5.abs = make(arith.Nat, 0, 781_251)
	if !matrixStateOversized(s2) {
		t.Fatal("retained cap > 781_250 limbs must mark matrixState oversized")
	}
	returned = false
	releaseMatrixStateTo(s2, func(any) { returned = true })
	if returned {
		t.Fatal("retained-cap oversized matrixState must not return to pool")
	}

	// Boundary 781_250 limbs with <= MaxPooledBitLen bits is not oversized.
	s3 := newMatrixState()
	s3.t5.abs = make(arith.Nat, 0, 781_250)
	if matrixStateOversized(s3) {
		t.Fatal("cap == 781_250 with len == 0 must not be oversized")
	}
	returned = false
	releaseMatrixStateTo(s3, func(any) { returned = true })
	if !returned {
		t.Fatal("nominal matrixState should return to pool")
	}
}

func TestMatrix_SignedNatAndParallelMixedAndNTT(t *testing.T) {
	t.Parallel()

	// signedNat cmp, copyFrom, lsh edge cases
	var zero, pos, neg signedNat
	pos.setUint64(10)
	neg.setUint64(10)
	neg.neg = true
	if zero.cmp(&zero) != 0 || zero.cmp(&pos) >= 0 || zero.cmp(&neg) <= 0 ||
		pos.cmp(&zero) <= 0 || neg.cmp(&zero) >= 0 || pos.cmp(&neg) <= 0 || neg.cmp(&pos) >= 0 {
		t.Fatal("signedNat.cmp failed")
	}
	neg2 := signedNat{neg: true, abs: arith.Nat{20}}
	if neg.cmp(&neg2) <= 0 {
		t.Fatal("-10 must be > -20")
	}
	pos.copyFrom(&pos)
	pos.copyFrom(nil)
	if !pos.isZero() {
		t.Fatal("copyFrom(nil) must zero")
	}
	var sh signedNat
	sh.lsh(&zero, 5)
	if !sh.isZero() {
		t.Fatal("lsh(0) must be zero")
	}
	sh.lsh(&neg, 65)
	if !sh.neg || len(sh.abs) != 2 {
		t.Fatalf("lsh(-10, 65) mismatch: neg=%v len=%d", sh.neg, len(sh.abs))
	}

	eng := arith.NewEngine(arith.EngineConfig{Workers: 4, NTTThresholdLimbs: 8})
	defer func() { _ = eng.Close() }()
	state := newMatrixState()
	defer releaseMatrixStateTo(state, nil)

	// General symmetric matrix (a - d != b) in parallel -> covers executeMixedMatrixTasks parallel.
	symGen := newMatrix()
	symGen.a.abs = arith.Nat{11, 22, 33, 44}
	symGen.b.abs = arith.Nat{5, 6, 7}
	symGen.c.copyFrom(&symGen.b)
	symGen.d.abs = arith.Nat{1, 2, 3}
	sqPar := newMatrix()
	sqRef := newMatrix()
	if err := squareSymmetricMatrix(context.Background(), eng, sqPar, symGen, state, true, ThresholdDisabled); err != nil {
		t.Fatalf("squareSymmetricMatrix parallel: %v", err)
	}
	if err := multiplyMatrix2x2(context.Background(), eng, sqRef, symGen, symGen, state, false, ThresholdDisabled); err != nil {
		t.Fatalf("multiplyMatrix2x2 ref: %v", err)
	}
	if sqPar.a.cmp(&sqRef.a) != 0 || sqPar.b.cmp(&sqRef.b) != 0 || sqPar.d.cmp(&sqRef.d) != 0 {
		t.Fatal("parallel general symmetric square mismatch")
	}

	// FibSym sequential & parallel & NTT squareThreeMatrixElementsFFT.
	fibSym := newMatrix()
	fibSym.b.abs = arith.Nat{3, 4, 5}
	fibSym.c.copyFrom(&fibSym.b)
	fibSym.d.abs = arith.Nat{7, 8, 9}
	fibSym.a.add(&fibSym.b, &fibSym.d)
	if err := squareThreeMatrixElementsFFT(context.Background(), eng, fibSym, state, false); err != nil {
		t.Fatalf("squareThreeMatrixElementsFFT NTT: %v", err)
	}

	engFermat := arith.NewEngine(arith.EngineConfig{Workers: 4})
	defer func() { _ = engFermat.Close() }()
	stateF := newMatrixState()
	defer releaseMatrixStateTo(stateF, nil)
	if err := squareThreeMatrixElementsFFT(context.Background(), engFermat, fibSym, stateF, false); err != nil {
		t.Fatalf("squareThreeMatrixElementsFFT seq: %v", err)
	}
	if err := squareThreeMatrixElementsFFT(context.Background(), engFermat, fibSym, stateF, true); err != nil {
		t.Fatalf("squareThreeMatrixElementsFFT par: %v", err)
	}

	// multiplyMatrices dispatching 2x2 and Strassen + executeMatrixNTTProducts.
	arb1 := newMatrix()
	arb2 := newMatrix()
	arb1.a.abs = arith.Nat{10, 20, 30}
	arb1.b.abs = arith.Nat{1, 2, 3}
	arb1.c.abs = arith.Nat{4, 5, 6}
	arb1.d.abs = arith.Nat{7, 8, 9}
	arb2.a.abs = arith.Nat{2, 3, 4}
	arb2.b.abs = arith.Nat{5, 6, 7}
	arb2.c.abs = arith.Nat{8, 9, 10}
	arb2.d.abs = arith.Nat{11, 12, 13}
	outA, outB := newMatrix(), newMatrix()
	if err := multiplyMatrices(context.Background(), engFermat, outA, arb1, arb2, stateF, false, ThresholdDisabled, 10_000); err != nil {
		t.Fatalf("multiplyMatrices 2x2: %v", err)
	}
	if err := multiplyMatrices(context.Background(), engFermat, outB, arb1, arb2, stateF, true, ThresholdDisabled, 16); err != nil {
		t.Fatalf("multiplyMatrices Strassen: %v", err)
	}
	if outA.a.cmp(&outB.a) != 0 || outA.b.cmp(&outB.b) != 0 || outA.c.cmp(&outB.c) != 0 || outA.d.cmp(&outB.d) != 0 {
		t.Fatal("multiplyMatrices 2x2 vs Strassen mismatch")
	}

	// NTT products via multiplyMatrix2x2 (incl. zero & below-threshold fallback) and squareTwoMatrixElementsFFT NTT.
	if err := multiplyMatrix2x2(context.Background(), eng, outA, arb1, arb2, state, false, 64); err != nil {
		t.Fatalf("multiplyMatrix2x2 NTT: %v", err)
	}
	arbZero := newMatrix()
	arbZero.a.abs = arith.Nat{1} // 1 bit <= fftThreshold=64
	if err := multiplyMatrix2x2(context.Background(), eng, outA, arbZero, arb2, state, false, 64); err != nil {
		t.Fatalf("multiplyMatrix2x2 NTT mixed/zero: %v", err)
	}
	if err := squareTwoMatrixElementsFFT(context.Background(), eng, fibSym, state, false); err != nil {
		t.Fatalf("squareTwoMatrixElementsFFT NTT: %v", err)
	}
	if err := squareTwoMatrixElementsFFT(context.Background(), engFermat, fibSym, stateF, true); err != nil {
		t.Fatalf("squareTwoMatrixElementsFFT Fermat par: %v", err)
	}

	// Matrix parallel Fermat path at N = 3_000_000.
	if !testing.Short() {
		rMat := NewRunner(engFermat)
		if resM, mErr := rMat.Calculate(context.Background(), 3_000_000, Options{
			Algo:              AlgorithmMatrix,
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      DefaultFFTThreshold,
		}, nil); mErr != nil || resM.Fib.IsZero() {
			t.Fatalf("matrix(3M): res=%v err=%v", len(resM.Fib), mErr)
		}
	}

	// Direct calculateMatrix for n=0 and n=1 across all sequences.
	runner := NewRunner(engFermat)
	for _, n := range []uint64{0, 1} {
		for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
			res, err := runner.calculateMatrix(context.Background(), n, Options{Sequence: seq}, nil)
			if err != nil {
				t.Fatalf("calculateMatrix(%d, %s): %v", n, seq, err)
			}
			wantF, wantL := iterOracleBig(n)
			if seq != SequenceLucas && natToBigInt(res.Fib).Cmp(wantF) != 0 {
				t.Fatalf("calculateMatrix(%d, %s) fib mismatch", n, seq)
			}
			if seq != SequenceFib && natToBigInt(res.Lucas).Cmp(wantL) != 0 {
				t.Fatalf("calculateMatrix(%d, %s) lucas mismatch", n, seq)
			}
		}
	}
}
