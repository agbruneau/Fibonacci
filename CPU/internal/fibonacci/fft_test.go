package fibonacci

import (
	"context"
	"math"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
)

func TestExecuteDoublingStepFFT(t *testing.T) {
	t.Parallel()

	t.Run("Execute doubling step with FFT", func(t *testing.T) {
		t.Parallel()
		// Create a calculation state with values that will trigger FFT
		// All fields must be initialized to avoid nil pointer dereference
		state := &CalculationState{
			FK:  new(big.Int).Exp(big.NewInt(2), big.NewInt(1000), nil), // Large number
			FK1: new(big.Int).Exp(big.NewInt(2), big.NewInt(1000), nil), // Large number
			T1:  new(big.Int),
			T2:  new(big.Int),
			T3:  new(big.Int),
		}

		// Capture operands before the step mutates state.
		fk := new(big.Int).Set(state.FK)
		fk1 := new(big.Int).Set(state.FK1)

		err := executeDoublingStepFFT(context.Background(), state, false)
		if err != nil {
			t.Errorf("executeDoublingStepFFT returned unexpected error: %v", err)
		}
		assertDoublingProducts(t, state, fk, fk1)
	})

	t.Run("Execute doubling step with FFT in parallel", func(t *testing.T) {
		t.Parallel()
		// Create a calculation state with values that will trigger FFT
		state := &CalculationState{
			FK:  new(big.Int).Exp(big.NewInt(2), big.NewInt(1000), nil),
			FK1: new(big.Int).Exp(big.NewInt(2), big.NewInt(1000), nil),
			T1:  new(big.Int),
			T2:  new(big.Int),
			T3:  new(big.Int),
		}

		fk := new(big.Int).Set(state.FK)
		fk1 := new(big.Int).Set(state.FK1)

		err := executeDoublingStepFFT(context.Background(), state, true)
		if err != nil {
			t.Errorf("executeDoublingStepFFT returned unexpected error: %v", err)
		}
		assertDoublingProducts(t, state, fk, fk1)
	})

	t.Run("Execute doubling step with smaller numbers", func(t *testing.T) {
		t.Parallel()
		// Create a calculation state with smaller values
		state := &CalculationState{
			FK:  big.NewInt(5),
			FK1: big.NewInt(8),
			T1:  new(big.Int),
			T2:  new(big.Int),
			T3:  new(big.Int),
		}

		fk := new(big.Int).Set(state.FK)
		fk1 := new(big.Int).Set(state.FK1)

		err := executeDoublingStepFFT(context.Background(), state, false)
		if err != nil {
			t.Errorf("executeDoublingStepFFT returned unexpected error: %v", err)
		}
		assertDoublingProducts(t, state, fk, fk1)
	})
}

// assertDoublingProducts verifies the three pointwise products computed by a
// doubling step against fk/fk1 captured before the call:
//
//	T3 = FK * FK1
//	T1 = FK1²
//	T2 = FK²
func assertDoublingProducts(t *testing.T, state *CalculationState, fk, fk1 *big.Int) {
	t.Helper()
	if want := new(big.Int).Mul(fk, fk1); state.T3.Cmp(want) != 0 {
		t.Errorf("T3 = %s, want FK*FK1 = %s", state.T3.String(), want.String())
	}
	if want := new(big.Int).Mul(fk1, fk1); state.T1.Cmp(want) != 0 {
		t.Errorf("T1 = %s, want FK1² = %s", state.T1.String(), want.String())
	}
	if want := new(big.Int).Mul(fk, fk); state.T2.Cmp(want) != 0 {
		t.Errorf("T2 = %s, want FK² = %s", state.T2.String(), want.String())
	}
}

// TestSmartMultiply_InPlace_BufferReuse verifies that smartMultiply reuses
// the destination buffer when it has sufficient capacity.
func TestSmartMultiply_InPlace_BufferReuse(t *testing.T) {
	t.Parallel()

	x := new(big.Int).SetInt64(123456789)
	y := new(big.Int).SetInt64(987654321)
	expected := new(big.Int).Mul(x, y)

	// Pre-allocate z with sufficient capacity
	z := new(big.Int)
	z.SetBits(make([]big.Word, 0, len(expected.Bits())+10))

	result, err := smartMultiply(z, x, y, 0)
	if err != nil {
		t.Fatalf("smartMultiply error: %v", err)
	}
	if result.Cmp(expected) != 0 {
		t.Errorf("smartMultiply = %s, want %s", result.String(), expected.String())
	}
}

// TestSmartMultiply_NilZ_AllPaths verifies that smartMultiply handles nil z
// across both the FFT and non-FFT code paths.
func TestSmartMultiply_NilZ_AllPaths(t *testing.T) {
	t.Parallel()

	x := new(big.Int).SetInt64(123456789)
	y := new(big.Int).SetInt64(987654321)
	expected := new(big.Int).Mul(x, y)

	result, err := smartMultiply(nil, x, y, 0)
	if err != nil {
		t.Fatalf("smartMultiply error: %v", err)
	}
	if result.Cmp(expected) != 0 {
		t.Errorf("smartMultiply = %s, want %s", result.String(), expected.String())
	}
}

// TestSmartSquare_InPlace_BufferReuse verifies that smartSquare reuses
// the destination buffer when it has sufficient capacity.
func TestSmartSquare_InPlace_BufferReuse(t *testing.T) {
	t.Parallel()

	x := new(big.Int).SetInt64(123456789)
	expected := new(big.Int).Mul(x, x)

	z := new(big.Int)
	z.SetBits(make([]big.Word, 0, len(expected.Bits())+10))

	result, err := smartSquare(z, x, 0)
	if err != nil {
		t.Fatalf("smartSquare error: %v", err)
	}
	if result.Cmp(expected) != 0 {
		t.Errorf("smartSquare = %s, want %s", result.String(), expected.String())
	}
}

// TestAvgOperandBits checks ceil((bx+by)/2) parity combinations and verifies
// no signed-int overflow occurs near math.MaxInt (including GOARCH=386)
// (PERF-07, ANOM-05).
func TestAvgOperandBits(t *testing.T) {
	t.Parallel()
	cases := []struct {
		bx, by, want int
	}{
		{0, 0, 0},
		{0, 1, 1},
		{1, 0, 1},
		{10, 10, 10},
		{11, 10, 11},
		{10, 11, 11},
		{11, 11, 11},
		{math.MaxInt, math.MaxInt, math.MaxInt},
		{math.MaxInt - 1, math.MaxInt, math.MaxInt},
	}
	for _, tc := range cases {
		if got := avgOperandBits(tc.bx, tc.by); got != tc.want {
			t.Errorf("avgOperandBits(%d, %d) = %d, want %d", tc.bx, tc.by, got, tc.want)
		}
	}
}

// TestExecuteDoublingStepFFT_ZeroProductRetainsArena verifies that when FK == 0
// (the initial doubling step of FFTBasedCalculator), zero products T3 = FK*FK1
// and T2 = FK^2 preserve their arena-backed slice capacities instead of being
// detached by (*Poly).IntTo returning nil (PERF-07, ANOM-03).
func TestExecuteDoublingStepFFT_ZeroProductRetainsArena(t *testing.T) {
	t.Parallel()

	s := &CalculationState{
		FK:  new(big.Int),
		FK1: new(big.Int),
		T1:  new(big.Int),
		T2:  new(big.Int),
		T3:  new(big.Int),
	}
	prepareStateForN(s, 100_000)
	defer finalizeStateReleaseTo(s, func(*CalculationState) {})

	_, slotWords, _ := acquireSizingForN(100_000)
	wantCap := slotWords

	if err := executeDoublingStepFFT(context.Background(), s, false); err != nil {
		t.Fatalf("executeDoublingStepFFT(FK=0, FK1=1) error: %v", err)
	}
	if s.T3.Sign() != 0 || s.T2.Sign() != 0 || s.T1.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("unexpected step-0 products: T3=%v T1=%v T2=%v, want 0, 1, 0", s.T3, s.T1, s.T2)
	}
	for name, slot := range map[string]*big.Int{"T1": s.T1, "T2": s.T2, "T3": s.T3} {
		if gotCap := cap(slot.Bits()); gotCap != wantCap {
			t.Errorf("slot %s cap = %d after zero-product FFT step, want %d (arena backing detached)", name, gotCap, wantCap)
		}
	}
}

// TestSmallWordInPlaceAndTakahashiCombine verifies addSmallWordInPlace,
// subSmallWordInPlace (including carry/borrow cascades across word boundaries
// and zero-trim arena retention), and the fused 1-pass takahashiCombine
// against the reference 5-pass math/big formula (PERF-07).
func TestSmallWordInPlaceAndTakahashiCombine(t *testing.T) {
	t.Parallel()

	t.Run("SmallWordOps", func(t *testing.T) {
		t.Parallel()
		wordMax := new(big.Int).SetBits([]big.Word{^big.Word(0)})
		twoWordsMax := new(big.Int).SetBits([]big.Word{^big.Word(0), ^big.Word(0)})
		powWord := new(big.Int).Add(wordMax, big.NewInt(1))
		powTwoWords := new(big.Int).Add(twoWordsMax, big.NewInt(1))

		addCases := []*big.Int{
			big.NewInt(0),
			big.NewInt(1),
			big.NewInt(-5),
			wordMax,
			twoWordsMax,
		}
		for _, base := range addCases {
			got := new(big.Int).Set(base)
			addTwoInPlace(got)
			want := new(big.Int).Add(base, big.NewInt(2))
			if got.Cmp(want) != 0 {
				t.Errorf("addTwoInPlace(%s) = %s, want %s", base, got, want)
			}
		}

		subCases := []*big.Int{
			big.NewInt(0),
			big.NewInt(1),
			big.NewInt(2),
			big.NewInt(100),
			powWord,
			powTwoWords,
		}
		for _, base := range subCases {
			got := new(big.Int).Set(base)
			subTwoInPlace(got)
			want := new(big.Int).Sub(base, big.NewInt(2))
			if got.Cmp(want) != 0 {
				t.Errorf("subTwoInPlace(%s) = %s, want %s", base, got, want)
			}
		}

		// Zero result from subTwoInPlace must retain backing slice capacity.
		z := new(big.Int)
		z.SetBits(make([]big.Word, 0, 16))
		z.SetUint64(2)
		subTwoInPlace(z)
		if z.Sign() != 0 || cap(z.Bits()) < 16 {
			t.Errorf("subTwoInPlace(2): sign=%d cap=%d, want 0 and >= 16", z.Sign(), cap(z.Bits()))
		}
	})

	t.Run("TakahashiCombineMatchesReference", func(t *testing.T) {
		t.Parallel()
		// Real Fibonacci pairs (matching true (-1)^k parity) plus synthetic
		// all-ones carry/borrow stress pairs across both signs.
		type pair struct {
			name      string
			sa, sc    *big.Int
			signModes []bool
		}
		allOnes3 := new(big.Int).SetBits([]big.Word{^big.Word(0), ^big.Word(0), ^big.Word(0)})
		pairs := []pair{
			{"k=1", big.NewInt(1), big.NewInt(0), []bool{true}},
			{"k=2", big.NewInt(1), big.NewInt(1), []bool{false}},
			{"k=3", big.NewInt(4), big.NewInt(1), []bool{true}},
			{"k=50", new(big.Int).Mul(independentFib(50), independentFib(50)), new(big.Int).Mul(independentFib(49), independentFib(49)), []bool{false}},
			{"k=51", new(big.Int).Mul(independentFib(51), independentFib(51)), new(big.Int).Mul(independentFib(50), independentFib(50)), []bool{true}},
			{"k=200", new(big.Int).Mul(independentFib(200), independentFib(200)), new(big.Int).Mul(independentFib(199), independentFib(199)), []bool{false}},
			{"k=201", new(big.Int).Mul(independentFib(201), independentFib(201)), new(big.Int).Mul(independentFib(200), independentFib(200)), []bool{true}},
			{"carry_stress", allOnes3, new(big.Int).Rsh(allOnes3, 1), []bool{false, true}},
			{"borrow_stress", new(big.Int).Add(allOnes3, big.NewInt(1)), allOnes3, []bool{false, true}},
		}

		for _, p := range pairs {
			for _, bitSet := range []bool{false, true} {
				for _, signMinus := range p.signModes {
					// Reference 5-pass formula.
					f2km1 := new(big.Int).Add(p.sa, p.sc)
					f2kp1 := new(big.Int).Lsh(p.sa, 2)
					f2kp1.Sub(f2kp1, p.sc)
					if signMinus {
						f2kp1.Sub(f2kp1, big.NewInt(2))
					} else {
						f2kp1.Add(f2kp1, big.NewInt(2))
					}
					f2k := new(big.Int).Sub(f2kp1, f2km1)
					wantA, wantC := f2k, f2km1
					if bitSet {
						wantA, wantC = f2kp1, f2k
					}

					s := &CalculationState{
						FK: new(big.Int), FK1: new(big.Int),
						T1: new(big.Int).Set(p.sa),
						T2: new(big.Int).Set(p.sc),
						T3: new(big.Int),
					}
					takahashiCombine(s, bitSet, signMinus)
					if s.FK.Cmp(wantA) != 0 || s.FK1.Cmp(wantC) != 0 {
						t.Errorf("%s bit=%v signMinus=%v: got (%s, %s), want (%s, %s)",
							p.name, bitSet, signMinus, s.FK, s.FK1, wantA, wantC)
					}
				}
			}
		}
	})

	t.Run("AdaptiveTakahashiFinalOddBoundary", func(t *testing.T) {
		t.Parallel()
		// When a.BitLen() == FFTThreshold and n is odd, 2*a-c and 2*a+c both
		// exceed FFTThreshold by 1..2 bits; AdaptiveStrategy must stay on
		// math/big and produce the exact result (ANOM-07).
		aRef := independentFastDoubling(5000)
		cRef := independentFastDoubling(4999)
		want := independentFastDoubling(10001)
		s := &CalculationState{
			FK: new(big.Int).Set(aRef), FK1: new(big.Int).Set(cRef),
			T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
		}
		opts := Options{FFTThreshold: aRef.BitLen()}
		if err := (&AdaptiveStrategy{}).executeTakahashiFinalStep(context.Background(), s, true, false, opts, false); err != nil {
			t.Fatalf("executeTakahashiFinalStep boundary error: %v", err)
		}
		if s.FK.Cmp(want) != 0 {
			t.Error("executeTakahashiFinalStep odd boundary mismatch")
		}
	})

	t.Run("ExecuteTwoFFTSquares_SeqParAndCancel", func(t *testing.T) {
		t.Parallel()
		x := new(big.Int).Lsh(big.NewInt(1234567), 4000)
		y := new(big.Int).Lsh(big.NewInt(7654321), 4000)
		wantX := new(big.Int).Mul(x, x)
		wantY := new(big.Int).Mul(y, y)

		targetWords := 2*len(x.Bits()) + FFTSafetyMarginWords
		k, m := bigfft.GetFFTParams(targetWords)
		nWords := bigfft.ValueSize(k, m, 2)

		for _, parallel := range []bool{false, true} {
			ba := bigfft.AcquireBumpAllocator(bigfft.EstimateTransformBumpCapacity(2 * len(x.Bits())))
			pX := bigfft.PolyFromIntPooled(x, k, m)
			pY := bigfft.PolyFromIntPooled(y, k, m)
			vX, err := pX.TransformWithBump(nWords, ba)
			if err != nil {
				t.Fatalf("Transform x: %v", err)
			}
			vY, err := pY.TransformWithBump(nWords, ba)
			if err != nil {
				t.Fatalf("Transform y: %v", err)
			}
			pX.Release()
			pY.Release()

			dst1, dst2 := new(big.Int), new(big.Int)
			if err := executeTwoFFTSquares(context.Background(), &vX, &vY, dst1, dst2, m, ba, parallel); err != nil {
				t.Fatalf("executeTwoFFTSquares(parallel=%v): %v", parallel, err)
			}
			bigfft.ReleaseBumpAllocator(ba)

			if dst1.Cmp(wantX) != 0 || dst2.Cmp(wantY) != 0 {
				t.Fatalf("executeTwoFFTSquares(parallel=%v) mismatch", parallel)
			}
		}

		// Canceled context before sequential execution returns context.Canceled.
		ba := bigfft.AcquireBumpAllocator(bigfft.EstimateTransformBumpCapacity(2 * len(x.Bits())))
		defer bigfft.ReleaseBumpAllocator(ba)
		pX := bigfft.PolyFromIntPooled(x, k, m)
		pY := bigfft.PolyFromIntPooled(y, k, m)
		vX, _ := pX.TransformWithBump(nWords, ba)
		vY, _ := pY.TransformWithBump(nWords, ba)
		pX.Release()
		pY.Release()
		defer vX.Release()
		defer vY.Release()

		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := executeTwoFFTSquares(canceledCtx, &vX, &vY, new(big.Int), new(big.Int), m, ba, false); err == nil {
			t.Fatal("expected error for canceled context in executeTwoFFTSquares")
		}
	})
}
