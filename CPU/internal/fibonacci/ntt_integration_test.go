package fibonacci

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
)

// TestFastDoublingFullNTTCycle exercises the full Fermat -> NTT transition in
// FastDoublingCalculator (interior SqrNTTTo, PurgeLargeWordPools,
// releaseArenaBeforeGiantFinal, Direct and Compact MulNTTFinalTo) and verifies
// exact parity against FFTBasedCalculator and MatrixExponentiationCalculator.
// Does not call t.Parallel() because it temporarily lowers bigfft.NTTThresholdWords.
func TestFastDoublingFullNTTCycle(t *testing.T) {
	origThresh := bigfft.NTTThresholdWords()
	t.Cleanup(func() {
		bigfft.SetNTTThresholdWords(origThresh)
	})

	ctx := context.Background()
	fd := &FastDoublingCalculator{}
	fftCalc := &FFTBasedCalculator{}
	matCalc := &MatrixExponentiationCalculator{}

	// Choose even and odd indices whose interior and final operands exceed 2048
	// machine words on both 64-bit and 32-bit platforms, and lower FFTThreshold
	// so AdaptiveStrategy (FastDoublingCalculator) genuinely enters FFT and
	// transitions into BOTH executeTakahashiStepNTT (nttSquareInto) and
	// executeTakahashiFinalStepNTT (MulNTTFinalTo).
	const testFFTThresholdBits = 32_000
	indices := []uint64{400_000, 400_001}

	// Compute reference values under default (Fermat) threshold first.
	refs := make(map[uint64]*big.Int, len(indices))
	for _, n := range indices {
		ref, err := fd.CalculateCore(ctx, noopReporter, n, Options{FFTThreshold: testFFTThresholdBits})
		if err != nil {
			t.Fatalf("reference FastDoubling(%d) failed: %v", n, err)
		}
		refs[n] = ref
	}

	// Lower NTT threshold to 2048 words and verify all modes and calculators.
	bigfft.SetNTTThresholdWords(2048)

	// Explicitly confirm FastDoubling (AdaptiveStrategy) enters the interior NTT
	// phase (executeTakahashiStepNTT + nttSquareInto) and sets s.nttEntered
	// before the final step clears arena state via releaseArenaBeforeGiantFinal.
	probeState := AcquireStateForN(indices[0])
	probeFramework := NewDoublingFramework(&AdaptiveStrategy{})
	var sawInteriorNTT bool
	probeReporter := func(float64) {
		if probeState.nttEntered {
			sawInteriorNTT = true
		}
	}
	probeRaw, err := probeFramework.ExecuteDoublingLoop(ctx, probeReporter, indices[0], Options{FFTThreshold: testFFTThresholdBits}, probeState, false)
	if err != nil {
		ReleaseState(probeState)
		t.Fatalf("probe AdaptiveStrategy(%d) NTT failed: %v", indices[0], err)
	}
	if !sawInteriorNTT {
		ReleaseState(probeState)
		t.Fatalf("expected FastDoubling(%d) with FFTThreshold=%d and NTTThreshold=2048 to enter interior NTT (sawInteriorNTT=false)", indices[0], testFFTThresholdBits)
	}
	probeRes := ReleaseStateWithResult(probeState, probeRaw)
	if probeRes.Cmp(refs[indices[0]]) != 0 {
		t.Fatalf("probe AdaptiveStrategy(%d) NTT mismatch", indices[0])
	}

	modeCases := []struct {
		name     string
		memLimit uint64
	}{
		{"Direct_Unlimited", 0},
		{"Direct_64GiB", 64 << 30},
		{"Compact_32GiB", 32 << 30},
	}

	for _, n := range indices {
		want := refs[n]
		for _, mc := range modeCases {
			opts := Options{
				FFTThreshold:     testFFTThresholdBits,
				MemoryLimitBytes: mc.memLimit,
			}
			gotFD, fdErr := fd.CalculateCore(ctx, noopReporter, n, opts)
			if fdErr != nil {
				t.Fatalf("FastDoubling(%d, %s) NTT failed: %v", n, mc.name, fdErr)
			}
			if gotFD.Cmp(want) != 0 {
				t.Fatalf("FastDoubling(%d, %s) NTT mismatch", n, mc.name)
			}
		}

		gotFFT, fftErr := fftCalc.CalculateCore(ctx, noopReporter, n, Options{})
		if fftErr != nil {
			t.Fatalf("FFTBased(%d) NTT failed: %v", n, fftErr)
		}
		if gotFFT.Cmp(want) != 0 {
			t.Fatalf("FFTBased(%d) NTT mismatch", n)
		}

		gotMat, matErr := matCalc.CalculateCore(ctx, noopReporter, n, Options{FFTThreshold: testFFTThresholdBits})
		if matErr != nil {
			t.Fatalf("MatrixExp(%d) NTT failed: %v", n, matErr)
		}
		if gotMat.Cmp(want) != 0 {
			t.Fatalf("MatrixExp(%d) NTT mismatch", n)
		}
	}

	// Verify pre-canceled and mid-flight NTT cancellation are honored cleanly.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, cancelErr := fd.CalculateCore(canceledCtx, noopReporter, indices[0], Options{FFTThreshold: testFFTThresholdBits}); !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("expected context.Canceled for pre-canceled context, got %v", cancelErr)
	}

	// Cancel mid-flight strictly AFTER the calculation has entered the interior
	// NTT regime (cancelState.nttEntered == true) and before completion.
	midCtx, midCancel := context.WithCancel(ctx)
	defer midCancel()
	cancelState := AcquireStateForN(2_000_000)
	defer ReleaseState(cancelState)
	var nttCanceled bool
	midReporter := func(p float64) {
		if cancelState.nttEntered && p < 0.99 && !nttCanceled {
			nttCanceled = true
			midCancel()
		}
	}
	res, err := probeFramework.ExecuteDoublingLoop(midCtx, midReporter, 2_000_000, Options{FFTThreshold: testFFTThresholdBits}, cancelState, false)
	if !cancelState.nttEntered || !nttCanceled {
		t.Fatalf("mid-flight cancellation did not fire during NTT phase (nttEntered=%v, nttCanceled=%v)", cancelState.nttEntered, nttCanceled)
	}
	if !errors.Is(err, context.Canceled) || res != nil {
		t.Fatalf("mid-flight NTT cancel: got (res!=nil=%v, err=%v), want (false, context.Canceled)", res != nil, err)
	}
}

// TestParallelTakahashiCombineAndFinalBuilders verifies the 2-pass parallel
// paths (>= 65,536 words) of takahashiCombineOdd, takahashiCombineEven,
// buildFinalEvenOperand, buildFinalOddOperands, and cloneWordsParallel against
// math/big, including saturated all-ones carry-chain inputs across chunk seams.
func TestParallelTakahashiCombineAndFinalBuilders(t *testing.T) {
	t.Parallel()

	const wordCount = parallelCombineThresholdWords + 777
	makePattern := func(seed uint64, n int) []big.Word {
		w := make([]big.Word, n)
		s := seed ^ 0x9e3779b97f4a7c15
		for i := range w {
			s ^= s << 13
			s ^= s >> 7
			s ^= s << 17
			w[i] = big.Word(s)
		}
		w[n-1] |= 1
		return w
	}
	makeOnes := func(n int) []big.Word {
		w := make([]big.Word, n)
		for i := range w {
			w[i] = ^big.Word(0)
		}
		return w
	}

	pairs := []struct {
		name string
		a    []big.Word
		c    []big.Word
	}{
		{"pseudorandom_large", makePattern(11, wordCount), makePattern(22, wordCount-100)},
		{"all_ones_carry_chain", makeOnes(wordCount), makeOnes(wordCount - 1)},
	}

	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Ensure a > c so 4*sa - sc, 3*sa - 2*sc, and 2*a - c stay positive.
			aBig := new(big.Int).SetBits(append([]big.Word(nil), tc.a...))
			cBig := new(big.Int).SetBits(append([]big.Word(nil), tc.c...))
			// Scale aBig >= 2*cBig for Takahashi squares invariants.
			aScaled := new(big.Int).Lsh(aBig, 2)
			sa := aScaled.Bits()
			sc := cBig.Bits()

			for _, delta := range []int{2, -2} {
				// Odd combine: F(2k+1) = 4*sa - sc + delta, F(2k) = 3*sa - 2*sc + delta.
				dstA, dstC := new(big.Int), new(big.Int)
				takahashiCombineOdd(dstA, dstC, sa, sc, delta)

				wantA := new(big.Int).Lsh(aScaled, 2)
				wantA.Sub(wantA, cBig)
				wantA.Add(wantA, big.NewInt(int64(delta)))

				wantC := new(big.Int).Mul(big.NewInt(3), aScaled)
				wantC.Sub(wantC, new(big.Int).Lsh(cBig, 1))
				wantC.Add(wantC, big.NewInt(int64(delta)))

				if dstA.Cmp(wantA) != 0 || dstC.Cmp(wantC) != 0 {
					t.Fatalf("takahashiCombineOdd(delta=%d) mismatch", delta)
				}

				// Even combine: F(2k) = 3*sa - 2*sc + delta, F(2k-1) = sa + sc.
				dstAE, dstCE := new(big.Int), new(big.Int)
				takahashiCombineEven(dstAE, dstCE, sa, sc, delta)

				wantCE := new(big.Int).Add(aScaled, cBig)
				if dstAE.Cmp(wantC) != 0 || dstCE.Cmp(wantCE) != 0 {
					t.Fatalf("takahashiCombineEven(delta=%d) mismatch", delta)
				}
			}

			// Final even operand: a + 2*c.
			evenWords := buildFinalEvenOperand(sa, sc)
			wantEven := new(big.Int).Add(aScaled, new(big.Int).Lsh(cBig, 1))
			if new(big.Int).SetBits(evenWords).Cmp(wantEven) != 0 {
				t.Fatal("buildFinalEvenOperand mismatch")
			}

			// Final odd operands: (2*a - c, 2*a + c).
			xOdd, yOdd := buildFinalOddOperands(sa, sc)
			wantX := new(big.Int).Sub(new(big.Int).Lsh(aScaled, 1), cBig)
			wantY := new(big.Int).Add(new(big.Int).Lsh(aScaled, 1), cBig)
			if new(big.Int).SetBits(xOdd).Cmp(wantX) != 0 {
				t.Fatal("buildFinalOddOperands(2a-c) mismatch")
			}
			if new(big.Int).SetBits(yOdd).Cmp(wantY) != 0 {
				t.Fatal("buildFinalOddOperands(2a+c) mismatch")
			}

			// Parallel clone.
			cloned := cloneWordsParallel(sa)
			if new(big.Int).SetBits(cloned).Cmp(aScaled) != 0 {
				t.Fatal("cloneWordsParallel mismatch")
			}
		})
	}
}

// TestCompactModeReachableAt100B guards the budget/Compact invariant: F(100B)'s
// memory estimate must pass a 40 GiB --memory-limit while staying strictly
// below compactNTTMemoryThreshold (48 GiB) so Compact Karatsuba mode is
// reachable across [39G, 47G].
func TestCompactModeReachableAt100B(t *testing.T) {
	t.Parallel()

	const (
		limit40GiB uint64 = 40 << 30
		limit44GiB uint64 = 44 << 30
		limit48GiB uint64 = 48 << 30
	)
	if compactNTTMemoryThreshold != limit48GiB {
		t.Fatalf("compactNTTMemoryThreshold = %d, want 48 GiB (%d)", compactNTTMemoryThreshold, limit48GiB)
	}
	if limit44GiB >= compactNTTMemoryThreshold {
		t.Fatalf("44 GiB (%d) must be strictly below compactNTTMemoryThreshold (%d)", limit44GiB, compactNTTMemoryThreshold)
	}
	est100B := memory.EstimateMemoryUsage(100_000_000_000)
	if est100B.TotalBytes > limit40GiB {
		t.Fatalf("EstimateMemoryUsage(100B) = %d bytes > 40 GiB (%d); -memory-limit 40G would reject F(100B)",
			est100B.TotalBytes, limit40GiB)
	}
	if est100B.TotalBytes >= compactNTTMemoryThreshold {
		t.Fatalf("EstimateMemoryUsage(100B) = %d bytes >= compactNTTMemoryThreshold (%d); Compact mode unreachable",
			est100B.TotalBytes, compactNTTMemoryThreshold)
	}
}

func TestNTTBudgetKneeAlignedWithBigfft(t *testing.T) {
	t.Parallel()

	want := uint64(bigfft.DefaultNTTThresholdWords()) * 8
	if memory.NTTBudgetKneeBytes != want {
		t.Fatalf("memory.NTTBudgetKneeBytes = %d, want %d (bigfft.DefaultNTTThresholdWords()*8)",
			memory.NTTBudgetKneeBytes, want)
	}
}

// TestMatrixExpNTT_CompactAndCancel verifies that MatrixExponentiationCalculator
// enters the 3-prime 64-bit NTT path in both Compact (32 GiB) and Direct (64 GiB)
// modes when targetWords >= bigfft.NTTThresholdWords(), matches FastDoubling
// exactness (including Lucas/Pair), and returns context.Canceled on cancellation.
//
// Not parallel: temporarily lowers bigfft.SetNTTThresholdWords(2048).
func TestMatrixExpNTT_CompactAndCancel(t *testing.T) {
	origThresh := bigfft.NTTThresholdWords()
	t.Cleanup(func() {
		bigfft.SetNTTThresholdWords(origThresh)
	})

	if shouldUseCompactNTT(0) {
		t.Fatal("shouldUseCompactNTT(0) = true, want false")
	}
	if !shouldUseCompactNTT(32 << 30) {
		t.Fatal("shouldUseCompactNTT(32 GiB) = false, want true")
	}
	if shouldUseCompactNTT(48 << 30) {
		t.Fatal("shouldUseCompactNTT(48 GiB) = true, want false")
	}
	if shouldUseCompactNTT(64 << 30) {
		t.Fatal("shouldUseCompactNTT(64 GiB) = true, want false")
	}

	const testFFTThresholdBits = 32_000
	indices := []uint64{400_000, 400_001}
	ctx := context.Background()
	fd := &FastDoublingCalculator{}
	matCalc := &MatrixExponentiationCalculator{}

	refs := make(map[uint64]*big.Int, len(indices))
	for _, n := range indices {
		ref, err := fd.CalculateCore(ctx, noopReporter, n, Options{FFTThreshold: testFFTThresholdBits})
		if err != nil {
			t.Fatalf("reference FastDoubling(%d) failed: %v", n, err)
		}
		refs[n] = ref
	}

	bigfft.SetNTTThresholdWords(2048)

	// Verify MatrixExponentiationCalculator enters NTT and drops fftBump on NTT entry,
	// matching FastDoubling across Compact (32 GiB), Direct (64 GiB), and Unlimited (0).
	for _, n := range indices {
		want := refs[n]
		for _, mc := range []struct {
			name     string
			memLimit uint64
		}{
			{"Compact_32GiB", 32 << 30},
			{"Direct_64GiB", 64 << 30},
			{"Direct_Unlimited", 0},
		} {
			opts := Options{
				FFTThreshold:     testFFTThresholdBits,
				MemoryLimitBytes: mc.memLimit,
			}
			got, err := matCalc.CalculateCore(ctx, noopReporter, n, opts)
			if err != nil {
				t.Fatalf("MatrixExp(%d, %s) failed: %v", n, mc.name, err)
			}
			if got.Cmp(want) != 0 {
				t.Fatalf("MatrixExp(%d, %s) mismatch against FastDoubling", n, mc.name)
			}
		}

		pairOpts := Options{
			Sequence:         SequencePair,
			FFTThreshold:     testFFTThresholdBits,
			MemoryLimitBytes: 32 << 30,
		}
		pairMat, err := matCalc.calculateSequenceCore(ctx, noopReporter, n, pairOpts)
		if err != nil {
			t.Fatalf("MatrixExp pair(%d, Compact) failed: %v", n, err)
		}
		pairFD, err := fd.calculateSequenceCore(ctx, noopReporter, n, pairOpts)
		if err != nil {
			t.Fatalf("FastDoubling pair(%d, Compact) failed: %v", n, err)
		}
		if pairMat.Fib.Cmp(pairFD.Fib) != 0 || pairMat.Lucas.Cmp(pairFD.Lucas) != 0 {
			t.Fatalf("MatrixExp pair(%d, Compact) mismatch against FastDoubling", n)
		}
	}

	// Verify MatrixExponentiationCalculator transitions Fermat -> NTT inside
	// matrix_ops.go (allocating fftBump in Fermat, then discarding it on NTT entry).
	probeState := acquireMatrixState()
	defer releaseMatrixState(probeState)
	var sawProbeFermat, sawProbeNTT bool
	fw := NewMatrixFramework()
	fw.SquareFunc = func(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
		err := squareSymmetricMatrix(ctx, dest, mat, state, inParallel, fftThreshold)
		if err == nil {
			if state.fftBump != nil {
				sawProbeFermat = true
			} else if sawProbeFermat {
				sawProbeNTT = true
			}
		}
		return err
	}
	probeRes, err := fw.ExecuteMatrixLoop(ctx, noopReporter, indices[0], Options{
		FFTThreshold:     testFFTThresholdBits,
		MemoryLimitBytes: 32 << 30,
	}, probeState)
	if err != nil {
		t.Fatalf("probe ExecuteMatrixLoop(%d) failed: %v", indices[0], err)
	}
	if !sawProbeFermat || !sawProbeNTT {
		t.Fatalf("probe MatrixExp did not transition Fermat->NTT (sawFermat=%v, sawNTT=%v)", sawProbeFermat, sawProbeNTT)
	}
	if probeRes.Cmp(refs[indices[0]]) != 0 {
		t.Fatalf("probe ExecuteMatrixLoop(%d) mismatch", indices[0])
	}
	if probeState.fftBump != nil {
		t.Fatalf("expected MatrixExp NTT entry to discard Fermat fftBump, got non-nil")
	}

	// Pre-flight cancellation.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, cancelErr := matCalc.CalculateCore(cctx, noopReporter, indices[0], Options{
		FFTThreshold:     testFFTThresholdBits,
		MemoryLimitBytes: 32 << 30,
	}); !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("pre-canceled MatrixExp: got %v, want context.Canceled", cancelErr)
	}

	// In-flight cancellation during NTT-scale MatrixExp (strictly after NTT entry).
	midCtx, midCancel := context.WithCancel(ctx)
	defer midCancel()
	cancelState := acquireMatrixState()
	defer releaseMatrixState(cancelState)
	var sawFermatBump, canceledInNTT bool
	cancelFW := NewMatrixFramework()
	cancelFW.SquareFunc = func(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
		sqErr := squareSymmetricMatrix(ctx, dest, mat, state, inParallel, fftThreshold)
		if sqErr == nil {
			if state.fftBump != nil {
				sawFermatBump = true
			} else if sawFermatBump && !canceledInNTT {
				canceledInNTT = true
				midCancel()
			}
		}
		return sqErr
	}
	_, err = cancelFW.ExecuteMatrixLoop(midCtx, noopReporter, 2_000_000, Options{
		FFTThreshold:     testFFTThresholdBits,
		MemoryLimitBytes: 32 << 30,
	}, cancelState)
	if !sawFermatBump || !canceledInNTT {
		t.Fatalf("mid-flight cancel did not observe Fermat->NTT transition before completion (sawFermatBump=%v, canceledInNTT=%v)",
			sawFermatBump, canceledInNTT)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-flight canceled MatrixExp: got %v, want context.Canceled", err)
	}
}
