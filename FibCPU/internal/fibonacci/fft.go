package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"runtime"
	"runtime/debug"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// FFTSafetyMarginWords is the safety margin added to FFT word count to avoid overflow.
const FFTSafetyMarginWords = 2

// avgOperandBits returns ceil((bx + by) / 2) without signed integer overflow.
// bigfft.MulTo selects FFT parameters from len(x) + len(y), whereas
// bigfft.EstimateMemoryNeeds doubles a single operand size; averaging bx and by
// maps the product size accurately onto EstimateMemoryNeeds (PERF-07, ANOM-05).
func avgOperandBits(bx, by int) int {
	return bx/2 + by/2 + ((bx&1 + by&1 + 1) / 2)
}

// warmFFTPoolsForOperandBits lazily pre-warms bigfft's sync.Pools for an FFT
// operation whose operand has approximately operandBits bits, or whose target
// Fibonacci calculation requires peak operands of index targetOperandN.
//
// Passing the operand-sized index (F(n/2+1) for a doubling calculation of F(n))
// aligns with bigfft.EstimateMemoryNeeds, which computes GetFFTParams(2*wordLen+2)
// for two operand-sized inputs — warming the exact runtime pool buckets once
// without under-warming or overshooting into the next FFT tier (PERF-07, ANOM-05).
func warmFFTPoolsForOperandBits(operandBits int, targetOperandN uint64) {
	warmN := targetOperandN
	if operandBits > 0 {
		estN := uint64(float64(operandBits)/FibonacciGrowthFactor) + 1
		if estN > warmN {
			warmN = estN
		}
	}
	if warmN > 0 {
		bigfft.EnsurePoolsWarmed(warmN)
	}
}

// mulFFT performs the multiplication of two *big.Int instances, x and y.
// It uses an algorithm based on the Fast Fourier Transform (FFT), and returns
// the result as a new *big.Int. This method is particularly efficient for
// multiplying very large numbers, typically offering a time complexity of
// O(N log N), where N is the number of bits in the operands. It serves as a
// high-performance alternative to the standard big.Int.Mul method for numbers
// exceeding a certain size threshold.
//
// Parameters:
//   - x: The first operand.
//   - y: The second operand.
//
// Returns:
//   - *big.Int: The product of x and y.
//   - error: An error if the calculation failed.
func mulFFT(x, y *big.Int) (*big.Int, error) {
	if minWords := bigfft.FFTThresholdWords(); len(x.Bits()) > minWords && len(y.Bits()) > minWords {
		warmFFTPoolsForOperandBits(avgOperandBits(x.BitLen(), y.BitLen()), 0)
	}
	return bigfft.Mul(x, y)
}

// sqrFFT performs optimized squaring of a *big.Int using FFT.
// Squaring is cheaper than general multiplication because x is transformed
// once: two transforms (1 forward + 1 inverse) instead of the three a
// general Mul needs. That is one transform out of three saved — an
// operation count, not a measured wall-time fraction.
//
// Parameters:
//   - x: The operand to square.
//
// Returns:
//   - *big.Int: The result of x * x.
//   - error: An error if the calculation failed.
func sqrFFT(x *big.Int) (*big.Int, error) {
	if len(x.Bits()) > bigfft.FFTThresholdWords() {
		warmFFTPoolsForOperandBits(x.BitLen(), 0)
	}
	return bigfft.Sqr(x)
}

func smartMultiply(z, x, y *big.Int, fftThreshold int) (*big.Int, error) {
	if z == nil {
		z = new(big.Int)
	}

	bx := x.BitLen()
	by := y.BitLen()

	// Tier 1: FFT Multiplication for very large operands.
	// The && (BOTH operands must exceed the threshold) is intentional on the
	// correctness axis: math/big.Mul stays exact for asymmetric operands. A
	// max(bx,by) criterion would be a performance tweak (A1-07), to evaluate
	// separately under the perf gate, not a correctness fix.
	if fftThreshold > 0 && bx > fftThreshold && by > fftThreshold {
		// Warm bigfft pools lazily only once operands actually cross bigfft's
		// internal word threshold so non-FFT paths (small N, GMP) pay zero
		// pre-warming overhead (PERF-07, ANOM-05).
		if minWords := bigfft.FFTThresholdWords(); len(x.Bits()) > minWords && len(y.Bits()) > minWords {
			warmFFTPoolsForOperandBits(avgOperandBits(bx, by), 0)
		}
		return bigfft.MulTo(z, x, y)
	}

	// Tier 2: math/big Multiplication (uses optimized algorithms internally)
	return z.Mul(x, y), nil
}

// smartSquare performs optimized squaring, choosing between math/big.Mul and
// FFT (internal/bigfft) based on the operand size.
func smartSquare(z, x *big.Int, fftThreshold int) (*big.Int, error) {
	if z == nil {
		z = new(big.Int)
	}

	bx := x.BitLen()

	// Tier 1: FFT Squaring for very large operands
	if fftThreshold > 0 && bx > fftThreshold {
		// Warm bigfft pools lazily only once the operand actually crosses
		// bigfft's internal word threshold so non-FFT paths incur zero
		// pre-warming overhead (PERF-07, ANOM-05).
		if len(x.Bits()) > bigfft.FFTThresholdWords() {
			warmFFTPoolsForOperandBits(bx, 0)
		}
		return bigfft.SqrTo(z, x)
	}

	// Tier 2: math/big Squaring (uses optimized algorithms internally)
	return z.Mul(x, x), nil
}

// acquireStateBump resets and returns s.bump when its remaining capacity
// covers single-phase EstimateTransformBumpCapacity(wordLen) (and
// s.fftBumpCapWords), or replaces it with a pooled BumpAllocator sized for the
// final step (F-012, PERF-01, PERF-08).
func acquireStateBump(s *CalculationState, wordLen int) *bigfft.BumpAllocator {
	baCap := bigfft.EstimateTransformBumpCapacity(wordLen)
	if s.fftBumpCapWords > baCap {
		baCap = s.fftBumpCapWords
	}
	ba := s.bump
	if ba != nil {
		ba.Reset()
	}
	if ba == nil || ba.Remaining() < baCap {
		bigfft.ReleaseBumpAllocator(ba) // nil-safe
		ba = bigfft.AcquireBumpAllocator(baCap)
		s.bump = ba
	}
	return ba
}

// ensureStateFFTPoolsWarmed warms bigfft's sync.Pools once per calculation on
// first FFT entry, targeting targetN/2 + 2 so even odd-n final operands
// (2*a + c <= F(n/2+2)) hit the warmed peak tier without re-warming on later
// steps (PERF-07, PERF-11, ANOM-05).
func ensureStateFFTPoolsWarmed(s *CalculationState, operandBits int) {
	if s.fftWarmed {
		return
	}
	var targetOperandN uint64
	if s.targetN > 0 {
		targetOperandN = s.targetN/2 + 2
	}
	warmFFTPoolsForOperandBits(operandBits, targetOperandN)
	if s.targetN > 0 {
		s.fftWarmed = true
	}
}

// transformPairWithBump forward-transforms x and y into pooled PolValues for
// FFT parameters (k, m, nWords). On sequential paths it resets ba between
// transforms so both reuse the same scratch buffer (PERF-01). When inParallel
// is true it overlaps both forward transforms via executeParallel2, using ba on
// the caller goroutine and a temporary pooled BumpAllocator on the worker
// goroutine (PERF-04).
func transformPairWithBump(
	ctx context.Context,
	x, y *big.Int,
	k uint,
	m, nWords int,
	ba *bigfft.BumpAllocator,
	baWordLen int,
	inParallel bool,
) (xPoly, yPoly bigfft.PolValues, err error) {
	if !inParallel {
		ba.Reset()
		pX := bigfft.PolyFromIntPooled(x, k, m)
		defer pX.Release()
		xPoly, err = pX.TransformWithBumpContext(ctx, nWords, ba)
		pX.Release()
		if err != nil {
			return bigfft.PolValues{}, bigfft.PolValues{}, fmt.Errorf("FFT transform operand 1 failed: %w", err)
		}
		ba.Reset()
		pY := bigfft.PolyFromIntPooled(y, k, m)
		defer pY.Release()
		yPoly, err = pY.TransformWithBumpContext(ctx, nWords, ba)
		pY.Release()
		if err != nil {
			xPoly.Release()
			return bigfft.PolValues{}, bigfft.PolValues{}, fmt.Errorf("FFT transform operand 2 failed: %w", err)
		}
		return xPoly, yPoly, nil
	}

	ba.Reset()
	parErr := executeParallel2(ctx,
		func() error {
			workerBA := bigfft.AcquireBumpAllocator(bigfft.EstimateTransformBumpCapacity(baWordLen))
			defer bigfft.ReleaseBumpAllocator(workerBA)
			pY := bigfft.PolyFromIntPooled(y, k, m)
			defer pY.Release()
			var yErr error
			yPoly, yErr = pY.TransformWithBumpContext(ctx, nWords, workerBA)
			if yErr != nil {
				return fmt.Errorf("parallel FFT transform operand 2 failed: %w", yErr)
			}
			return nil
		},
		func() error {
			pX := bigfft.PolyFromIntPooled(x, k, m)
			defer pX.Release()
			var xErr error
			xPoly, xErr = pX.TransformWithBumpContext(ctx, nWords, ba)
			if xErr != nil {
				return fmt.Errorf("parallel FFT transform operand 1 failed: %w", xErr)
			}
			return nil
		},
	)
	if parErr != nil {
		xPoly.Release()
		yPoly.Release()
		return bigfft.PolValues{}, bigfft.PolValues{}, parErr
	}
	return xPoly, yPoly, nil
}

// executeDoublingStepFFT performs the three multiplications of a doubling step
// while minimizing redundant FFT transforms.
// It transforms F_k and F_k1 only once and then performs the calculations.
//
// The `opts` parameter is currently unused inside the body (thresholds are
// only consulted by the caller to decide whether to route here), but the
// signature is kept symmetrical with executeDoublingStepMultiplications so
// both can be invoked uniformly from the strategy dispatcher — see
// strategy.go AdaptiveStrategy.ExecuteStep / FFTOnlyStrategy.ExecuteStep.
// Extra tuning knobs (e.g. an FFT-specific threshold override) will plug
// in through this parameter without a signature break.
func executeDoublingStepFFT(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error { //nolint:unparam // opts kept for dispatcher signature parity, documented above
	// This function computes only the three raw FFT products of a doubling
	// step: T3 = F(k)*F(k+1), T1 = F(k+1)^2, T2 = F(k)^2. The identity
	// combination F(2k) = 2*T3 - T2 and F(2k+1) = T1 + T2 is applied later in
	// doubling_framework.go, not here.
	fk1Words := len(s.FK1.Bits())
	targetWords := 2*fk1Words + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before FFT transforms: %w", err)
	}

	ensureStateFFTPoolsWarmed(s, s.FK1.BitLen())

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*fk1Words)

	fkPoly, fk1Poly, err := transformPairWithBump(ctx, s.FK, s.FK1, k, m, nWords, ba, 2*fk1Words, inParallel)
	if err != nil {
		return err
	}
	defer fkPoly.Release()
	defer fk1Poly.Release()

	return executeFFTTransforms(ctx, &fkPoly, &fk1Poly, s, m, ba, inParallel)
}

// executeFFTProductInto computes dst = x * y via 2 forward transforms, 1
// pointwise MulWithBump, and 1 InvTransformWithBump (3 transforms total),
// releasing xPoly and yPoly before InvTransformWithBump to lower peak RAM
// (PERF-01, PERF-04, PERF-08, PERF-09).
func executeFFTProductInto(ctx context.Context, s *CalculationState, dst, x, y *big.Int, inParallel bool) error {
	xWords := len(x.Bits())
	yWords := len(y.Bits())
	targetWords := xWords + yWords + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final FFT transforms: %w", err)
	}

	ensureStateFFTPoolsWarmed(s, avgOperandBits(x.BitLen(), y.BitLen()))

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, xWords+yWords)

	xPoly, yPoly, err := transformPairWithBump(ctx, x, y, k, m, nWords, ba, xWords+yWords, inParallel)
	if err != nil {
		return err
	}
	defer xPoly.Release()
	defer yPoly.Release()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled before final FFT multiply: %w", ctxErr)
	}

	ba.Reset()
	xPoly.MulInPlaceWithBump(&yPoly, ba)
	// Release yPoly immediately before InvTransform allocates the output Poly
	// backing array; xPoly is released by fftInvTransformPolValuesPtr.
	yPoly.Release()

	if invErr := fftInvTransformPolValuesPtr(ctx, dst, m, &xPoly, ba); invErr != nil {
		return fmt.Errorf("final FFT inverse transform failed: %w", invErr)
	}
	return nil
}

// executeTwoFFTSquaresInPlace executes two in-place pointwise squarings and
// inverse transforms (dst1 = poly1², dst2 = poly2²) for exclusively owned
// (uncached) PolValues, avoiding two full PolValues pool allocations per step.
func executeTwoFFTSquaresInPlace(ctx context.Context, poly1, poly2 *bigfft.PolValues, dst1, dst2 *big.Int, m int, ba *bigfft.BumpAllocator, inParallel bool) error {
	if inParallel {
		op1 := func() error {
			poly1.SqrInPlace()
			return fftInvTransformPolValuesPtr(ctx, dst1, m, poly1, nil)
		}
		op2 := func() error {
			ba.Reset()
			poly2.SqrInPlaceWithBump(ba)
			return fftInvTransformPolValuesPtr(ctx, dst2, m, poly2, ba)
		}
		return executeParallel2(ctx, op1, op2)
	}

	ba.Reset()
	poly1.SqrInPlaceWithBump(ba)
	if invErr := fftInvTransformPolValuesPtr(ctx, dst1, m, poly1, ba); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT square 1: %w", ctxErr)
	}
	ba.Reset()
	poly2.SqrInPlaceWithBump(ba)
	return fftInvTransformPolValuesPtr(ctx, dst2, m, poly2, ba)
}

// executeTwoFFTSquares executes two out-of-place pointwise squarings and
// inverse transforms (dst1 = poly1², dst2 = poly2²), safe for cache-shared
// PolValues (e.g. squareTwoMatrixElementsFFT).
func executeTwoFFTSquares(ctx context.Context, poly1, poly2 *bigfft.PolValues, dst1, dst2 *big.Int, m int, ba *bigfft.BumpAllocator, inParallel bool) error {
	if inParallel {
		op1 := func() error {
			v, err := poly1.Sqr()
			if err != nil {
				return err
			}
			poly1.Release()
			return fftInvTransformPolValues(ctx, dst1, m, v, nil)
		}
		op2 := func() error {
			ba.Reset()
			v, err := poly2.SqrWithBump(ba)
			if err != nil {
				return err
			}
			poly2.Release()
			return fftInvTransformPolValues(ctx, dst2, m, v, ba)
		}
		return executeParallel2(ctx, op1, op2)
	}

	ba.Reset()
	v, err := poly1.SqrWithBump(ba)
	if err != nil {
		return err
	}
	poly1.Release()
	if invErr := fftInvTransformPolValues(ctx, dst1, m, v, ba); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT square 1: %w", ctxErr)
	}
	ba.Reset()
	v, err = poly2.SqrWithBump(ba)
	if err != nil {
		return err
	}
	poly2.Release()
	return fftInvTransformPolValues(ctx, dst2, m, v, ba)
}

// executeFinalDoublingStepFFT computes only F(n) on the final doubling step
// (i == 0), writing the detached result into s.FK and discarding F(n+1)
// (PERF-02, PERF-08).
func executeFinalDoublingStepFFT(ctx context.Context, s *CalculationState, nOdd, inParallel bool) error {
	if !nOdd {
		return executeFinalDoublingEvenFFT(ctx, s, inParallel)
	}
	return executeFinalDoublingOddFFT(ctx, s, inParallel)
}

// executeFinalDoublingEvenFFT computes F(2k) = F(k) * (2*F(k+1) - F(k)) into a
// detached heap big.Int using 2 forward transforms, 1 pointwise product, and 1
// inverse transform (PERF-02, PERF-04, PERF-08).
func executeFinalDoublingEvenFFT(ctx context.Context, s *CalculationState, inParallel bool) error {
	s.T1.Lsh(s.FK1, 1)
	s.T1.Sub(s.T1, s.FK)
	out := new(big.Int)
	if err := executeFFTProductInto(ctx, s, out, s.FK, s.T1, inParallel); err != nil {
		return err
	}
	s.FK = out
	s.detachedResult = out
	return nil
}

// executeFinalDoublingOddFFT computes F(2k+1) = F(k+1)^2 + F(k)^2 into a
// detached heap big.Int using 2 forward transforms, 2 pointwise squarings, and
// 2 inverse transforms (PERF-02, PERF-04, PERF-08).
func executeFinalDoublingOddFFT(ctx context.Context, s *CalculationState, inParallel bool) error {
	fk1Words := len(s.FK1.Bits())
	targetWords := 2*fk1Words + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final FFT transforms: %w", err)
	}

	ensureStateFFTPoolsWarmed(s, s.FK1.BitLen())

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*fk1Words)

	fkPoly, fk1Poly, err := transformPairWithBump(ctx, s.FK, s.FK1, k, m, nWords, ba, 2*fk1Words, inParallel)
	if err != nil {
		return err
	}
	defer fkPoly.Release()
	defer fk1Poly.Release()

	if invErr := executeTwoFFTSquaresInPlace(ctx, &fk1Poly, &fkPoly, s.T1, s.T2, m, ba, inParallel); invErr != nil {
		return invErr
	}
	out := new(big.Int).Add(s.T1, s.T2)
	s.FK = out
	s.detachedResult = out
	return nil
}

// executeSingleFFTSquare transforms src, squares its PolValues in place, and
// writes the inverse transform into dst so only one PolValues is live at a time.
func executeSingleFFTSquare(ctx context.Context, src, dst *big.Int, k uint, m, nWords int, ba *bigfft.BumpAllocator) error {
	ba.Reset()
	p := bigfft.PolyFromIntPooled(src, k, m)
	defer p.Release()
	pv, err := p.TransformWithBumpContext(ctx, nWords, ba)
	p.Release()
	if err != nil {
		return fmt.Errorf("FFT transform failed: %w", err)
	}
	defer pv.Release()
	ba.Reset()
	pv.SqrInPlaceWithBump(ba)
	return fftInvTransformPolValuesPtr(ctx, dst, m, &pv, ba)
}

func nttSquareInto(ctx context.Context, dst, src *big.Int) error {
	prev := dst.Bits()
	res, err := bigfft.SqrNTTToContext(ctx, prev, src.Bits())
	if err != nil {
		return err
	}
	if len(res) == 0 && cap(prev) > 0 {
		dst.SetBits(prev[:0])
		return nil
	}
	dst.SetBits(res)
	return nil
}

func executeTakahashiStepNTT(ctx context.Context, s *CalculationState) error {
	if !s.nttEntered {
		s.nttEntered = true
		bigfft.DiscardBumpAllocator(s.bump)
		s.bump = nil
		s.fftBumpCapWords = 0
		bigfft.PurgeLargeWordPools()
		// Two GC cycles (the second via debug.FreeOSMemory) clear both per-P
		// private slots and victim caches of Fermat sync.Pools and immediately
		// return freed pages to the OS before multi-GiB NTT allocations.
		runtime.GC()
		debug.FreeOSMemory()
	}
	if err := nttSquareInto(ctx, s.T1, s.FK); err != nil {
		return fmt.Errorf("takahashi NTT square a failed: %w", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after takahashi NTT square a: %w", ctxErr)
	}
	if err := nttSquareInto(ctx, s.T2, s.FK1); err != nil {
		return fmt.Errorf("takahashi NTT square c failed: %w", err)
	}
	return nil
}

// executeTakahashiStepFFT computes T1 = a^2 and T2 = c^2 for an interior
// Takahashi doubling step. Routes to 3-prime 64-bit NTT once targetWords
// reaches bigfft.NTTThresholdWords(); below it, sequential steps transform,
// square in place, and inverse-transform a before c (1 live PolValues instead
// of 3).
func executeTakahashiStepFFT(ctx context.Context, s *CalculationState, inParallel bool) error {
	maxWords := max(len(s.FK.Bits()), len(s.FK1.Bits()))
	targetWords := 2*maxWords + FFTSafetyMarginWords

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before Takahashi FFT transforms: %w", err)
	}

	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		return executeTakahashiStepNTT(ctx, s)
	}

	k, m := bigfft.GetFFTParams(targetWords)
	ensureStateFFTPoolsWarmed(s, max(s.FK.BitLen(), s.FK1.BitLen()))

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*maxWords)

	if !inParallel {
		if err := executeSingleFFTSquare(ctx, s.FK, s.T1, k, m, nWords, ba); err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled after Takahashi FFT square 1: %w", ctxErr)
		}
		return executeSingleFFTSquare(ctx, s.FK1, s.T2, k, m, nWords, ba)
	}

	aPoly, cPoly, err := transformPairWithBump(ctx, s.FK, s.FK1, k, m, nWords, ba, 2*maxWords, inParallel)
	if err != nil {
		return err
	}
	defer aPoly.Release()
	defer cPoly.Release()

	return executeTwoFFTSquaresInPlace(ctx, &aPoly, &cPoly, s.T1, s.T2, m, ba, inParallel)
}

const compactNTTMemoryThreshold uint64 = 48 << 30

func executeTakahashiFinalStepNTT(ctx context.Context, s *CalculationState, nOdd, signMinus bool, memLimitBytes uint64) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final Takahashi NTT step: %w", err)
	}
	var xWords, yWords []big.Word
	if !nOdd {
		xWords = cloneWordsParallel(s.FK.Bits())
		yWords = buildFinalEvenOperand(s.FK.Bits(), s.FK1.Bits())
	} else {
		xWords, yWords = buildFinalOddOperands(s.FK.Bits(), s.FK1.Bits())
	}

	s.releaseArenaBeforeGiantFinal()
	compact := memLimitBytes > 0 && memLimitBytes < compactNTTMemoryThreshold

	outWords, err := bigfft.MulNTTFinalToContext(
		ctx,
		nil,
		xWords,
		yWords,
		func() { xWords = nil },
		func() { yWords = nil },
		compact,
	)
	if err != nil {
		return fmt.Errorf("final Takahashi NTT multiply failed: %w", err)
	}

	out := new(big.Int)
	out.SetBits(outWords)
	if nOdd {
		if signMinus {
			subTwoInPlace(out)
		} else {
			addTwoInPlace(out)
		}
	}
	s.FK = out
	s.detachedResult = out
	return nil
}

// executeTakahashiFinalStepFFT computes F(n) on the final bit (i == 0) into a
// detached heap big.Int via a single product for both parities and stores F(n)
// in s.FK (REQ-PERF-02, PERF-02, PERF-04, PERF-07, PERF-09):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func executeTakahashiFinalStepFFT(ctx context.Context, s *CalculationState, nOdd, signMinus bool, memLimitBytes uint64, inParallel bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final Takahashi FFT step: %w", err)
	}

	aWords := s.FK.Bits()
	cWords := s.FK1.Bits()
	maxWords := max(len(aWords), len(cWords))
	targetWords := 2*(maxWords+1) + FFTSafetyMarginWords
	if !nOdd {
		targetWords = len(aWords) + maxWords + 1 + FFTSafetyMarginWords
	}
	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		return executeTakahashiFinalStepNTT(ctx, s, nOdd, signMinus, memLimitBytes)
	}

	out := new(big.Int)
	if !nOdd {
		buildFinalEvenOperandInto(s.T1, aWords, cWords)
		if err := executeFFTProductInto(ctx, s, out, s.FK, s.T1, inParallel); err != nil {
			return err
		}
		s.FK = out
		s.detachedResult = out
		return nil
	}

	buildFinalOddOperandsInto(s.T2, s.T1, aWords, cWords)
	if err := executeFFTProductInto(ctx, s, out, s.T2, s.T1, inParallel); err != nil {
		return err
	}
	if signMinus {
		subTwoInPlace(out)
	} else {
		addTwoInPlace(out)
	}
	s.FK = out
	s.detachedResult = out
	return nil
}

// fftInvTransformPolValues runs the inverse transform on v (using ba when
// non-nil, releasing v and the intermediate Poly) and writes the resulting
// big.Int into dst, reusing dst's existing arena-backed storage when present
// (PERF-01, ANOM-11).
func fftInvTransformPolValues(ctx context.Context, dst *big.Int, m int, v bigfft.PolValues, ba *bigfft.BumpAllocator) error {
	return fftInvTransformPolValuesPtr(ctx, dst, m, &v, ba)
}

func fftInvTransformPolValuesPtr(ctx context.Context, dst *big.Int, m int, v *bigfft.PolValues, ba *bigfft.BumpAllocator) error {
	defer v.Release()
	var (
		p   bigfft.Poly
		err error
	)
	if ba != nil {
		ba.Reset()
		p, err = v.InvTransformWithBumpContext(ctx, ba)
	} else {
		p, err = v.InvTransformContext(ctx)
	}
	if err != nil {
		return err
	}
	defer p.Release()
	p.M = m
	// Preserve dst's arena-backed capacity when the product evaluates to zero:
	// (*Poly).IntTo trims an all-zero result to nil, and SetBits(nil) would
	// permanently detach the slot from CalculationArena (notably on step 0 of
	// FFTBasedCalculator where FK == 0), forcing heap reallocations in
	// (*Poly).IntTo on every subsequent doubling step (PERF-07, ANOM-03).
	prev := dst.Bits()
	p.IntToBigInt(dst)
	if dst.Sign() == 0 && cap(prev) > 0 {
		dst.SetBits(prev[:0])
	}
	return nil
}

// executeFFTTransforms performs the three FFT pointwise multiplications and
// inverse transforms required by a doubling step:
//   - T3 = FK * FK1
//   - T1 = FK1²
//   - T2 = FK²
//
// When inParallel is true the three operations run concurrently via
// executeParallel3 (op3 runs inline on the caller goroutine reusing ba; op1 and
// op2 use pool scratch). Otherwise all three run sequentially reusing ba.
func executeFFTTransforms(ctx context.Context, fkPoly, fk1Poly *bigfft.PolValues, s *CalculationState, m int, ba *bigfft.BumpAllocator, inParallel bool) error {
	if inParallel {
		op1 := func() error {
			v, err := fkPoly.Mul(fk1Poly)
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(ctx, s.T3, m, v, nil)
		}
		op2 := func() error {
			v, err := fk1Poly.Sqr()
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(ctx, s.T1, m, v, nil)
		}
		op3 := func() error {
			ba.Reset()
			v, err := fkPoly.SqrWithBump(ba)
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(ctx, s.T2, m, v, ba)
		}
		return executeParallel3(ctx, op1, op2, op3)
	}

	ba.Reset()
	v, err := fkPoly.MulWithBump(fk1Poly, ba)
	if err != nil {
		return err
	}
	if invErr := fftInvTransformPolValues(ctx, s.T3, m, v, ba); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT multiply: %w", ctxErr)
	}
	ba.Reset()
	v, err = fk1Poly.SqrWithBump(ba)
	if err != nil {
		return err
	}
	if invErr := fftInvTransformPolValues(ctx, s.T1, m, v, ba); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT square FK1: %w", ctxErr)
	}
	ba.Reset()
	v, err = fkPoly.SqrWithBump(ba)
	if err != nil {
		return err
	}
	return fftInvTransformPolValues(ctx, s.T2, m, v, ba)
}
