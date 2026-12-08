package fibonacci

import (
	"context"
	"fmt"
	"math/big"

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
// covers wordLen (and s.fftBumpCapWords), or replaces it with a pooled
// BumpAllocator sized for the final step (F-012, PERF-08).
func acquireStateBump(s *CalculationState, wordLen int) *bigfft.BumpAllocator {
	baCap := bigfft.EstimateBumpCapacity(wordLen)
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

	// Determine result size bit length (approx 2 * bitlen(F_k))
	// FK1 is roughly N iterations * 2.
	// For GetFFTParams, we need words.
	fk1Words := len(s.FK1.Bits())
	targetWords := 2*fk1Words + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before FFT transforms: %w", err)
	}

	// Lazily warm bigfft pools only when a calculation actually enters the FFT
	// doubling path so non-FFT calculations (small N, GMP) pay zero pool
	// pre-allocation. When s.targetN is known from prepareStateForN, target the
	// final step's operand index (n/2 + 1) so pools are warmed once for the
	// actual peak FFT tier rather than step-by-step or one tier too high
	// (PERF-07, ANOM-05).
	var targetOperandN uint64
	if s.targetN > 0 {
		targetOperandN = s.targetN/2 + 1
	}
	warmFFTPoolsForOperandBits(s.FK1.BitLen(), targetOperandN)

	// Transform operands once
	// Use ValueSize to get the correct coefficient length n in words
	nWords := bigfft.ValueSize(k, m, 2)
	n := nWords

	// P1-01 / F-012: bump allocator supplies transient forward-transform
	// buffers and travels with s across steps, staying confined to this
	// mono-goroutine forward phase (never shared with executeParallel3).
	ba := acquireStateBump(s, 2*fk1Words)

	pFk := bigfft.PolyFromInt(s.FK, k, m)
	fkPoly, err := pFk.TransformWithBump(n, ba)
	if err != nil {
		return fmt.Errorf("FFT transform FK failed: %w", err)
	}
	defer fkPoly.Release()

	pFk1 := bigfft.PolyFromInt(s.FK1, k, m)
	fk1Poly, err := pFk1.TransformWithBump(n, ba)
	if err != nil {
		return fmt.Errorf("FFT transform FK1 failed: %w", err)
	}
	defer fk1Poly.Release()

	return executeFFTTransforms(ctx, &fkPoly, &fk1Poly, s, m, inParallel)
}

// executeFFTProductInto computes s.T3 = x * y via 2 forward transforms, 1
// pointwise Mul, and 1 inverse transform using s.bump (3 transforms total),
// preserving s.T3's arena-backed capacity (PERF-08, PERF-09).
func executeFFTProductInto(ctx context.Context, s *CalculationState, x, y *big.Int) error {
	xWords := len(x.Bits())
	yWords := len(y.Bits())
	targetWords := xWords + yWords + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final FFT transforms: %w", err)
	}

	var targetOperandN uint64
	if s.targetN > 0 {
		targetOperandN = s.targetN/2 + 1
	}
	warmFFTPoolsForOperandBits(avgOperandBits(x.BitLen(), y.BitLen()), targetOperandN)

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, xWords+yWords)

	pX := bigfft.PolyFromInt(x, k, m)
	xPoly, err := pX.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("final FFT transform operand 1 failed: %w", err)
	}
	defer xPoly.Release()

	pY := bigfft.PolyFromInt(y, k, m)
	yPoly, err := pY.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("final FFT transform operand 2 failed: %w", err)
	}
	defer yPoly.Release()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled before final FFT multiply: %w", ctxErr)
	}

	v, err := xPoly.Mul(&yPoly)
	if err != nil {
		return fmt.Errorf("final FFT pointwise multiply failed: %w", err)
	}
	if invErr := fftInvTransformPolValues(&s.T3, m, v); invErr != nil {
		return fmt.Errorf("final FFT inverse transform failed: %w", invErr)
	}
	return nil
}

// executeTwoFFTSquares executes two pointwise squarings and inverse transforms
// (*dst1 = poly1², *dst2 = poly2²), running concurrently via executeParallel2
// when inParallel is true (PERF-08, PERF-09).
func executeTwoFFTSquares(ctx context.Context, poly1, poly2 *bigfft.PolValues, dst1, dst2 **big.Int, m int, inParallel bool) error {
	if inParallel {
		op1 := func() error {
			v, err := poly1.Sqr()
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(dst1, m, v)
		}
		op2 := func() error {
			v, err := poly2.Sqr()
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(dst2, m, v)
		}
		return executeParallel2(ctx, op1, op2)
	}

	v, err := poly1.Sqr()
	if err != nil {
		return err
	}
	if invErr := fftInvTransformPolValues(dst1, m, v); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT square 1: %w", ctxErr)
	}
	v, err = poly2.Sqr()
	if err != nil {
		return err
	}
	return fftInvTransformPolValues(dst2, m, v)
}

// executeFinalDoublingStepFFT computes only F(n) on the final doubling step
// (i == 0), writing the result into s.FK and discarding F(n+1) (PERF-08).
func executeFinalDoublingStepFFT(ctx context.Context, s *CalculationState, nOdd, inParallel bool) error {
	if !nOdd {
		return executeFinalDoublingEvenFFT(ctx, s)
	}
	return executeFinalDoublingOddFFT(ctx, s, inParallel)
}

// executeFinalDoublingEvenFFT computes F(2k) = F(k) * (2*F(k+1) - F(k)) using
// 2 forward transforms, 1 pointwise product, and 1 inverse transform (3
// transforms + 1 product instead of 5 transforms + 3 pointwise ops) (PERF-08).
func executeFinalDoublingEvenFFT(ctx context.Context, s *CalculationState) error {
	s.T1.Lsh(s.FK1, 1)
	s.T1.Sub(s.T1, s.FK)
	if err := executeFFTProductInto(ctx, s, s.FK, s.T1); err != nil {
		return err
	}
	s.FK, s.T3 = s.T3, s.FK
	return nil
}

// executeFinalDoublingOddFFT computes F(2k+1) = F(k+1)^2 + F(k)^2 using 2
// forward transforms, 2 pointwise squarings, and 2 inverse transforms (4
// transforms + 2 squarings, skipping FK * FK1) (PERF-08).
func executeFinalDoublingOddFFT(ctx context.Context, s *CalculationState, inParallel bool) error {
	fk1Words := len(s.FK1.Bits())
	targetWords := 2*fk1Words + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final FFT transforms: %w", err)
	}

	var targetOperandN uint64
	if s.targetN > 0 {
		targetOperandN = s.targetN/2 + 1
	}
	warmFFTPoolsForOperandBits(s.FK1.BitLen(), targetOperandN)

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*fk1Words)

	pFk := bigfft.PolyFromInt(s.FK, k, m)
	fkPoly, err := pFk.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("final FFT transform FK failed: %w", err)
	}
	defer fkPoly.Release()

	pFk1 := bigfft.PolyFromInt(s.FK1, k, m)
	fk1Poly, err := pFk1.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("final FFT transform FK1 failed: %w", err)
	}
	defer fk1Poly.Release()

	if invErr := executeTwoFFTSquares(ctx, &fk1Poly, &fkPoly, &s.T1, &s.T2, m, inParallel); invErr != nil {
		return invErr
	}
	s.T1.Add(s.T1, s.T2)
	s.FK, s.T1 = s.T1, s.FK
	return nil
}

// executeTakahashiStepFFT computes T1 = a^2 and T2 = c^2 for an interior
// Takahashi doubling step using 2 forward transforms, 2 pointwise squarings,
// and 2 inverse transforms (4 transforms total instead of 5; adopted under
// ADR-0015 D2 — docs/audits/bench-takahashi-2026-12.txt) (REQ-PERF-02, PERF-09).
func executeTakahashiStepFFT(ctx context.Context, s *CalculationState, inParallel bool) error {
	maxWords := max(len(s.FK.Bits()), len(s.FK1.Bits()))
	targetWords := 2*maxWords + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before Takahashi FFT transforms: %w", err)
	}

	var targetOperandN uint64
	if s.targetN > 0 {
		targetOperandN = s.targetN/2 + 1
	}
	warmFFTPoolsForOperandBits(max(s.FK.BitLen(), s.FK1.BitLen()), targetOperandN)

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*maxWords)

	pA := bigfft.PolyFromInt(s.FK, k, m)
	aPoly, err := pA.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("takahashi FFT transform a failed: %w", err)
	}
	defer aPoly.Release()

	pC := bigfft.PolyFromInt(s.FK1, k, m)
	cPoly, err := pC.TransformWithBump(nWords, ba)
	if err != nil {
		return fmt.Errorf("takahashi FFT transform c failed: %w", err)
	}
	defer cPoly.Release()

	return executeTwoFFTSquares(ctx, &aPoly, &cPoly, &s.T1, &s.T2, m, inParallel)
}

// executeTakahashiFinalStepFFT computes F(n) on the final bit (i == 0) via a
// single 3-transform FFT product for both parities and stores F(n) in s.FK
// (REQ-PERF-02, PERF-09):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func executeTakahashiFinalStepFFT(ctx context.Context, s *CalculationState, nOdd, signMinus bool) error {
	if !nOdd {
		s.T1.Lsh(s.FK1, 1)
		s.T1.Add(s.T1, s.FK)
		if err := executeFFTProductInto(ctx, s, s.FK, s.T1); err != nil {
			return err
		}
		s.FK, s.T3 = s.T3, s.FK
		return nil
	}

	s.T1.Lsh(s.FK, 1)
	s.T2.Sub(s.T1, s.FK1) // 2*a - c
	s.T1.Add(s.T1, s.FK1) // 2*a + c
	if err := executeFFTProductInto(ctx, s, s.T2, s.T1); err != nil {
		return err
	}
	if signMinus {
		s.T3.Sub(s.T3, bigTwo)
	} else {
		s.T3.Add(s.T3, bigTwo)
	}
	s.FK, s.T3 = s.T3, s.FK
	return nil
}

// fftInvTransformPolValues runs the inverse transform on v (releasing v and
// the intermediate Poly) and writes the resulting big.Int into *dst, reusing
// dst's existing arena-backed storage.
func fftInvTransformPolValues(dst **big.Int, m int, v bigfft.PolValues) error {
	defer v.Release()
	p, err := v.InvTransform()
	if err != nil {
		return err
	}
	defer p.Release()
	p.M = m
	// Preserve *dst's arena-backed capacity when the product evaluates to zero:
	// (*Poly).IntTo trims an all-zero result to nil, and SetBits(nil) would
	// permanently detach the slot from CalculationArena (notably on step 0 of
	// FFTBasedCalculator where FK == 0), forcing heap reallocations in
	// (*Poly).IntTo on every subsequent doubling step (PERF-07, ANOM-03).
	prev := (*dst).Bits()
	*dst = p.IntToBigInt(*dst)
	if (*dst).Sign() == 0 && cap(prev) > 0 {
		(*dst).SetBits(prev[:0])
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
// executeParallel3 (semaphore-bounded, see common.go). Otherwise they run
// sequentially without allocating wrapper closures, with explicit context
// cancellation checks between operations.
//
// Optimization: no clones needed. PolValues.Mul() and PolValues.Sqr() are
// read-only on their receivers — they read p.Values[i] as operands to
// fermat.Mul(buf, x, y) where buf is a separate temporary, so the source
// PolValues are never modified. Multiple concurrent readers with no writers
// is safe, eliminating two Clone() calls that would each allocate and copy
// K*(n+1) words (e.g., ~hundreds of KB for F(10M)).
func executeFFTTransforms(ctx context.Context, fkPoly, fk1Poly *bigfft.PolValues, s *CalculationState, m int, inParallel bool) error {
	if inParallel {
		op1 := func() error {
			v, err := fkPoly.Mul(fk1Poly)
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(&s.T3, m, v)
		}
		op2 := func() error {
			v, err := fk1Poly.Sqr()
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(&s.T1, m, v)
		}
		op3 := func() error {
			v, err := fkPoly.Sqr()
			if err != nil {
				return err
			}
			return fftInvTransformPolValues(&s.T2, m, v)
		}
		return executeParallel3(ctx, op1, op2, op3)
	}

	v, err := fkPoly.Mul(fk1Poly)
	if err != nil {
		return err
	}
	if invErr := fftInvTransformPolValues(&s.T3, m, v); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT multiply: %w", ctxErr)
	}
	v, err = fk1Poly.Sqr()
	if err != nil {
		return err
	}
	if invErr := fftInvTransformPolValues(&s.T1, m, v); invErr != nil {
		return invErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after FFT square FK1: %w", ctxErr)
	}
	v, err = fkPoly.Sqr()
	if err != nil {
		return err
	}
	return fftInvTransformPolValues(&s.T2, m, v)
}
