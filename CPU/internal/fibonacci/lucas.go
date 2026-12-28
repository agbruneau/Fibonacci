package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"runtime"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// MaxLucasUint64 = 92 because L(92) = 16860207025497407047 is the largest Lucas
// number that fits in a uint64; L(93) = 27280388024614569596 requires 65 bits.
const MaxLucasUint64 uint64 = 92

// SequenceResult holds the computed Fibonacci and/or Lucas value(s) for index N.
type SequenceResult struct {
	Fib   *big.Int
	Lucas *big.Int
}

// PairCalculator is an optional extension implemented by calculators capable of
// computing F(n), L(n), or both (pair) in a single pass.
type PairCalculator interface {
	CalculateSequence(ctx context.Context, progressChan chan<- progress.ProgressUpdate, calcIndex int, n uint64, opts Options) (SequenceResult, error)
}

// coreSequenceCalculator is an internal extension implemented by CoreCalculator
// backends to compute fib, lucas, or pair directly without redundant work.
type coreSequenceCalculator interface {
	calculateSequenceCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error)
}

// takahashiSequenceExecutor extends takahashiStepExecutor with Lucas and pair
// final-step evaluation from (a, c) = (F(k), F(k-1)).
type takahashiSequenceExecutor interface {
	takahashiStepExecutor
	executeTakahashiSequenceFinalStep(ctx context.Context, s *CalculationState, nOdd, signMinus bool, opts Options, inParallel bool, seq string) (SequenceResult, error)
}

// CalculateSequence computes F(n), L(n), or both using calc when it implements
// PairCalculator, falling back to Calculate for custom calculators.
func CalculateSequence(ctx context.Context, calc Calculator, progressChan chan<- progress.ProgressUpdate, calcIndex int, n uint64, opts Options) (SequenceResult, error) {
	if pc, ok := calc.(PairCalculator); ok {
		return pc.CalculateSequence(ctx, progressChan, calcIndex, n, opts)
	}
	seq := NormalizeSequence(opts.Sequence)
	if seq == SequenceFib {
		res, err := calc.Calculate(ctx, progressChan, calcIndex, n, opts)
		return SequenceResult{Fib: res}, err
	}
	if n <= MaxLucasUint64 {
		if seq == SequenceLucas {
			return SequenceResult{Lucas: calculateSmallLucas(n)}, nil
		}
		return SequenceResult{Fib: calculateSmall(n), Lucas: calculateSmallLucas(n)}, nil
	}
	fibOpts := opts
	fibOpts.Sequence = SequenceFib
	fn, err := calc.Calculate(ctx, progressChan, calcIndex, n, fibOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	fn1, err := calc.Calculate(ctx, nil, calcIndex, n+1, fibOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	ln := new(big.Int).Lsh(fn1, 1)
	ln.Sub(ln, fn)
	if seq == SequenceLucas {
		return SequenceResult{Lucas: ln}, nil
	}
	return SequenceResult{Fib: fn, Lucas: ln}, nil
}

func calculateCoreSequence(ctx context.Context, core CoreCalculator, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error) {
	if sc, ok := core.(coreSequenceCalculator); ok {
		return sc.calculateSequenceCore(ctx, reporter, n, opts)
	}
	seq := NormalizeSequence(opts.Sequence)
	fibOpts := opts
	fibOpts.Sequence = SequenceFib
	fn, err := core.CalculateCore(ctx, reporter, n, fibOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	if seq == SequenceFib {
		return SequenceResult{Fib: fn}, nil
	}
	fn1, err := core.CalculateCore(ctx, func(float64) {}, n+1, fibOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	ln := new(big.Int).Lsh(fn1, 1)
	ln.Sub(ln, fn)
	if seq == SequenceLucas {
		return SequenceResult{Lucas: ln}, nil
	}
	return SequenceResult{Fib: fn, Lucas: ln}, nil
}

// calculateSmallLucas returns L(n) for n <= MaxLucasUint64 (92) using pure
// uint64 registers with a single big.Int allocation on exit.
func calculateSmallLucas(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(2)
	}
	if n == 1 {
		return big.NewInt(1)
	}
	var a, b uint64 = 2, 1
	for i := uint64(2); i <= n; i++ {
		a, b = b, a+b
	}
	return new(big.Int).SetUint64(b)
}

// advanceUint64PrefixForSequence behaves identically to advanceUint64Prefix for
// Fibonacci, and caps the final-bit uint64 fast path at MaxLucasUint64 (92)
// when Lucas output is requested so L(93) (65 bits) enters the big.Int final step.
func advanceUint64PrefixForSequence(n uint64, numBits int, needLucas bool) (fk, fk1 uint64, nextBit int, done bool) {
	maxFinal := uint64(MaxFibUint64)
	if needLucas {
		maxFinal = MaxLucasUint64
	}
	fk, fk1 = 0, 1
	var k uint64
	for i := numBits - 1; i >= 0; i-- {
		bit := (n >> i) & 1
		nextIdx := (k << 1) | bit
		if i == 0 {
			if nextIdx > maxFinal {
				return fk, fk1, 0, false
			}
			if bit == 0 {
				return fk * (2*fk1 - fk), 0, -1, true
			}
			return fk*fk + fk1*fk1, 0, -1, true
		}
		if nextIdx > MaxFibUint64-1 {
			return fk, fk1, i, false
		}
		f2k := fk * (2*fk1 - fk)
		f2k1 := fk*fk + fk1*fk1
		if bit == 1 {
			fk, fk1 = f2k1, f2k+f2k1
		} else {
			fk, fk1 = f2k, f2k1
		}
		k = nextIdx
	}
	return fk, fk1, -1, true
}

var bigOne = big.NewInt(1)

func addOneInPlace(z *big.Int) {
	if z.Sign() < 0 {
		z.Add(z, bigOne)
		return
	}
	words := z.Bits()
	if len(words) == 0 {
		z.SetUint64(1)
		return
	}
	sum, carry := bits.Add(uint(words[0]), 1, 0)
	words[0] = big.Word(sum)
	if carry == 0 {
		return
	}
	for i := 1; i < len(words); i++ {
		words[i]++
		if words[i] != 0 {
			return
		}
	}
	words = append(words, 1)
	z.SetBits(words)
}

func subOneInPlace(z *big.Int) {
	words := z.Bits()
	if z.Sign() <= 0 {
		z.Sub(z, bigOne)
		return
	}
	diff, borrow := bits.Sub(uint(words[0]), 1, 0)
	words[0] = big.Word(diff)
	if borrow != 0 {
		for i := 1; i < len(words); i++ {
			prev := words[i]
			words[i] = prev - 1
			if prev != 0 {
				break
			}
		}
	}
	if len(words) > 0 && words[len(words)-1] == 0 {
		z.SetBits(trimWords(words))
	}
}

func adjustLucasFinalInPlace(z *big.Int, nOdd, signMinus bool) {
	if !nOdd {
		if signMinus {
			addTwoInPlace(z)
		} else {
			subTwoInPlace(z)
		}
		return
	}
	if signMinus {
		addOneInPlace(z)
	} else {
		subOneInPlace(z)
	}
}

func buildLucasOddOperandRange(out, a, c []big.Word, lo, hi int) uint {
	var carry uint
	for i := lo; i < hi; i++ {
		var av, cv uint
		if i < len(a) {
			av = uint(a[i])
		}
		if i < len(c) {
			cv = uint(c[i])
		}
		// Compute 3*av + cv + carry without overflow.
		lo3, c3 := bits.Add(av<<1, av, 0)
		hi3 := (av >> (bits.UintSize - 1)) + c3
		s1, c1 := bits.Add(lo3, cv, 0)
		s2, c2 := bits.Add(s1, carry, 0)
		out[i] = big.Word(s2)
		carry = hi3 + c1 + c2
	}
	return carry
}

func fillLucasOddOperand(out, a, c []big.Word, n int) []big.Word {
	if n == 0 {
		return out[:0]
	}
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		out[n] = big.Word(buildLucasOddOperandRange(out, a, c, 0, n))
		return trimWords(out)
	}
	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	carries := make([]uint, numChunks)
	runCombineChunksParallel(numChunks, func(chunk int) {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		carries[chunk] = buildLucasOddOperandRange(out, a, c, lo, hi)
	})
	carry := int(carries[0])
	for chunk := 1; chunk < numChunks; chunk++ {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		carry = int(carries[chunk]) + propagateSignedCarry(out, lo, hi, carry)
	}
	out[n] = big.Word(carry)
	return trimWords(out)
}

// buildLucasFinalOddOperand computes 3*a + c in a standalone slice (outside
// CalculationArena) using a fused 1-pass word loop.
func buildLucasFinalOddOperand(a, c []big.Word) []big.Word {
	n := max(len(a), len(c))
	if n == 0 {
		return nil
	}
	out := make([]big.Word, n+1)
	return fillLucasOddOperand(out, a, c, n)
}

func buildLucasFinalOddOperandInto(dst *big.Int, a, c []big.Word) {
	n := max(len(a), len(c))
	out := resizeWordBuf(dst, n+1)
	dst.SetBits(fillLucasOddOperand(out, a, c, n))
}

func executeFFTSquareInto(ctx context.Context, s *CalculationState, dst, x *big.Int) error {
	xWords := len(x.Bits())
	targetWords := 2*xWords + FFTSafetyMarginWords
	k, m := bigfft.GetFFTParams(targetWords)

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before final Lucas FFT square: %w", err)
	}

	ensureStateFFTPoolsWarmed(s, x.BitLen())

	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireStateBump(s, 2*xWords)
	return executeSingleFFTSquare(ctx, x, dst, k, m, nWords, ba)
}

func executeTakahashiLucasFinalMultiplications(strategy Multiplier, s *CalculationState, nOdd, signMinus bool, opts Options) (*big.Int, error) {
	// Form L(k) = a + 2c in T1.
	buildFinalEvenOperandInto(s.T1, s.FK.Bits(), s.FK1.Bits())
	if !nOdd {
		out, err := strategy.Square(new(big.Int), s.T1, opts)
		if err != nil {
			return nil, fmt.Errorf("final Takahashi Lucas even square failed: %w", err)
		}
		adjustLucasFinalInPlace(out, false, signMinus)
		return out, nil
	}
	// Form L(k+1) = 3a + c in T2.
	buildLucasFinalOddOperandInto(s.T2, s.FK.Bits(), s.FK1.Bits())
	out, err := strategy.Multiply(new(big.Int), s.T1, s.T2, opts)
	if err != nil {
		return nil, fmt.Errorf("final Takahashi Lucas odd multiply failed: %w", err)
	}
	adjustLucasFinalInPlace(out, true, signMinus)
	return out, nil
}

func executeTakahashiFibFinalMultiplications(strategy Multiplier, s *CalculationState, nOdd, signMinus bool, opts Options) (*big.Int, error) {
	if !nOdd {
		buildFinalEvenOperandInto(s.T1, s.FK.Bits(), s.FK1.Bits())
		out, err := strategy.Multiply(new(big.Int), s.FK, s.T1, opts)
		if err != nil {
			return nil, fmt.Errorf("final Takahashi even multiply a*(a+2*c) failed: %w", err)
		}
		return out, nil
	}
	buildFinalOddOperandsInto(s.T2, s.T1, s.FK.Bits(), s.FK1.Bits())
	out, err := strategy.Multiply(new(big.Int), s.T2, s.T1, opts)
	if err != nil {
		return nil, fmt.Errorf("final Takahashi odd multiply (2*a-c)*(2*a+c) failed: %w", err)
	}
	if signMinus {
		subTwoInPlace(out)
	} else {
		addTwoInPlace(out)
	}
	return out, nil
}

func executeTakahashiSequenceFinalNTT(
	ctx context.Context,
	s *CalculationState,
	nOdd, signMinus bool,
	memLimitBytes uint64,
	seq string,
) (SequenceResult, error) {
	if err := ctx.Err(); err != nil {
		return SequenceResult{}, fmt.Errorf("canceled before final Takahashi NTT step: %w", err)
	}
	compact := memLimitBytes > 0 && memLimitBytes < compactNTTMemoryThreshold

	var (
		aCopy, cCopy []big.Word
		fibOut       *big.Int
	)
	if seq == SequencePair {
		aCopy = cloneWordsParallel(s.FK.Bits())
		cCopy = cloneWordsParallel(s.FK1.Bits())
		s.releaseArenaBeforeGiantFinal()

		var fx, fy []big.Word
		if !nOdd {
			fx = cloneWordsParallel(aCopy)
			fy = buildFinalEvenOperand(aCopy, cCopy)
		} else {
			fx, fy = buildFinalOddOperands(aCopy, cCopy)
		}
		fWords, err := bigfft.MulNTTFinalToContext(ctx, nil, fx, fy, func() { fx = nil }, func() { fy = nil }, compact)
		if err != nil {
			return SequenceResult{}, fmt.Errorf("final Takahashi pair Fib NTT multiply failed: %w", err)
		}
		fibOut = new(big.Int)
		fibOut.SetBits(fWords)
		if nOdd {
			if signMinus {
				subTwoInPlace(fibOut)
			} else {
				addTwoInPlace(fibOut)
			}
		}
	} else {
		aCopy = s.FK.Bits()
		cCopy = s.FK1.Bits()
	}

	var lx, ly []big.Word
	{
		var aSrc, cSrc []big.Word
		if seq == SequencePair {
			aSrc, cSrc = aCopy, cCopy
		} else {
			aSrc, cSrc = s.FK.Bits(), s.FK1.Bits()
		}
		lx = buildFinalEvenOperand(aSrc, cSrc)
		if nOdd {
			ly = buildLucasFinalOddOperand(aSrc, cSrc)
		}
	}
	if seq != SequencePair {
		s.releaseArenaBeforeGiantFinal()
	}

	var lWords []big.Word
	var err error
	if !nOdd {
		lWords, err = bigfft.SqrNTTToContext(ctx, nil, lx)
	} else {
		lWords, err = bigfft.MulNTTFinalToContext(ctx, nil, lx, ly, func() { lx = nil }, func() { ly = nil }, compact)
	}
	if err != nil {
		return SequenceResult{}, fmt.Errorf("final Takahashi Lucas NTT step failed: %w", err)
	}
	lucasOut := new(big.Int)
	lucasOut.SetBits(lWords)
	adjustLucasFinalInPlace(lucasOut, nOdd, signMinus)
	return SequenceResult{Fib: fibOut, Lucas: lucasOut}, nil
}

func executeTakahashiSequenceFinalFFT(
	ctx context.Context,
	s *CalculationState,
	nOdd, signMinus bool,
	memLimitBytes uint64,
	inParallel bool,
	seq string,
) (SequenceResult, error) {
	if err := ctx.Err(); err != nil {
		return SequenceResult{}, fmt.Errorf("canceled before final Takahashi FFT step: %w", err)
	}

	aWords := s.FK.Bits()
	cWords := s.FK1.Bits()
	maxWords := max(len(aWords), len(cWords))
	targetWords := 2*(maxWords+1) + FFTSafetyMarginWords
	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		return executeTakahashiSequenceFinalNTT(ctx, s, nOdd, signMinus, memLimitBytes, seq)
	}

	var fibOut *big.Int
	if seq == SequencePair {
		fibOut = new(big.Int)
		if !nOdd {
			buildFinalEvenOperandInto(s.T1, aWords, cWords)
			if err := executeFFTProductInto(ctx, s, fibOut, s.FK, s.T1, inParallel); err != nil {
				return SequenceResult{}, err
			}
		} else {
			buildFinalOddOperandsInto(s.T2, s.T1, aWords, cWords)
			if err := executeFFTProductInto(ctx, s, fibOut, s.T2, s.T1, inParallel); err != nil {
				return SequenceResult{}, err
			}
			if signMinus {
				subTwoInPlace(fibOut)
			} else {
				addTwoInPlace(fibOut)
			}
		}
	}

	lucasOut := new(big.Int)
	buildFinalEvenOperandInto(s.T1, s.FK.Bits(), s.FK1.Bits())
	if !nOdd {
		if err := executeFFTSquareInto(ctx, s, lucasOut, s.T1); err != nil {
			return SequenceResult{}, err
		}
	} else {
		buildLucasFinalOddOperandInto(s.T2, s.FK.Bits(), s.FK1.Bits())
		if err := executeFFTProductInto(ctx, s, lucasOut, s.T1, s.T2, inParallel); err != nil {
			return SequenceResult{}, err
		}
	}
	adjustLucasFinalInPlace(lucasOut, nOdd, signMinus)
	return SequenceResult{Fib: fibOut, Lucas: lucasOut}, nil
}

func (s *AdaptiveStrategy) executeTakahashiSequenceFinalStep(
	ctx context.Context,
	state *CalculationState,
	nOdd, signMinus bool,
	opts Options,
	inParallel bool,
	seq string,
) (SequenceResult, error) {
	if opts.FFTThreshold > 0 && state.FK.BitLen() > opts.FFTThreshold {
		return executeTakahashiSequenceFinalFFT(ctx, state, nOdd, signMinus, opts.MemoryLimitBytes, inParallel, seq)
	}
	subFFTOpts := opts
	subFFTOpts.FFTThreshold = 0
	var (
		fibOut *big.Int
		err    error
	)
	if seq == SequencePair {
		fibOut, err = executeTakahashiFibFinalMultiplications(s, state, nOdd, signMinus, subFFTOpts)
		if err != nil {
			return SequenceResult{}, err
		}
	}
	lucasOut, err := executeTakahashiLucasFinalMultiplications(s, state, nOdd, signMinus, subFFTOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	return SequenceResult{Fib: fibOut, Lucas: lucasOut}, nil
}

func (s *FFTOnlyStrategy) executeTakahashiSequenceFinalStep(
	ctx context.Context,
	state *CalculationState,
	nOdd, signMinus bool,
	opts Options,
	inParallel bool,
	seq string,
) (SequenceResult, error) {
	return executeTakahashiSequenceFinalFFT(ctx, state, nOdd, signMinus, opts.MemoryLimitBytes, inParallel, seq)
}

// ExecuteDoublingLoopSequence executes the Fast Doubling loop for fib, lucas,
// or pair sequences.
func (f *DoublingFramework) ExecuteDoublingLoopSequence(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	opts Options,
	s *CalculationState,
	useParallel bool,
) (SequenceResult, error) {
	seq := NormalizeSequence(opts.Sequence)
	if seq == SequenceFib {
		raw, err := f.ExecuteDoublingLoop(ctx, reporter, n, opts, s, useParallel)
		return SequenceResult{Fib: raw}, err
	}
	if err := ctx.Err(); err != nil {
		return SequenceResult{}, fmt.Errorf("fast doubling calculation canceled before start: %w", err)
	}
	if n <= MaxLucasUint64 {
		if reporter != nil {
			reporter(1.0)
		}
		if seq == SequenceLucas {
			return SequenceResult{Lucas: calculateSmallLucas(n)}, nil
		}
		return SequenceResult{Fib: calculateSmall(n), Lucas: calculateSmallLucas(n)}, nil
	}

	numBits := bits.Len64(n)
	releaseLargeCap := reserveLargeWordCapForN(n)
	defer releaseLargeCap()
	currentOpts := normalizeOptions(opts)

	if ts, ok := f.strategy.(takahashiSequenceExecutor); ok {
		return executeDoublingLoopTakahashiSequence(ctx, reporter, n, numBits, currentOpts, s, useParallel, ts, seq)
	}

	return f.executeDoublingLoopGenericSequence(ctx, reporter, n, numBits, currentOpts, s, useParallel, seq)
}

func executeDoublingLoopTakahashiSequence(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	numBits int,
	currentOpts Options,
	s *CalculationState,
	useParallel bool,
	ts takahashiSequenceExecutor,
	seq string,
) (SequenceResult, error) {
	lastReportedProgress := -1.0
	fkU64, fk1U64, startBit, done := advanceUint64PrefixForSequence(n, numBits, true)
	if done {
		progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
		if seq == SequenceLucas {
			return SequenceResult{Lucas: calculateSmallLucas(n)}, nil
		}
		return SequenceResult{Fib: new(big.Int).SetUint64(fkU64), Lucas: calculateSmallLucas(n)}, nil
	}

	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return SequenceResult{}, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, s.FK.BitLen(), s.FK1.BitLen())
		if i == 0 {
			res, err := ts.executeTakahashiSequenceFinalStep(ctx, s, n&1 == 1, signMinus, currentOpts, shouldParallel, seq)
			if err != nil {
				return SequenceResult{}, fmt.Errorf("final doubling step failed: %w", err)
			}
			// Mark detached heap results so releaseStateWithSequenceResult hands them off zero-copy.
			if res.Fib != nil {
				s.detachedResult = res.Fib
			}
			if res.Lucas != nil {
				s.detachedLucas = res.Lucas
			}
			progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
			return res, nil
		}

		if err := ts.executeTakahashiStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return SequenceResult{}, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		bitSet := (n>>i)&1 == 1
		takahashiCombine(s, bitSet, signMinus)
		signMinus = bitSet
		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}
	return SequenceResult{}, nil
}

func (f *DoublingFramework) executeDoublingLoopGenericSequence(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	numBits int,
	currentOpts Options,
	s *CalculationState,
	useParallel bool,
	seq string,
) (SequenceResult, error) {
	lastReportedProgress := -1.0
	fkU64, fk1U64, startBit, _ := advanceUint64PrefixForSequence(n, numBits, true)
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64)

	for i := startBit; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return SequenceResult{}, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, s.FK.BitLen(), s.FK1.BitLen())
		if err := f.strategy.ExecuteStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return SequenceResult{}, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		s.T3.Lsh(s.T3, 1)
		s.T3.Sub(s.T3, s.T2)
		s.T1.Add(s.T1, s.T2)
		s.FK, s.FK1, s.T2, s.T3, s.T1 = s.T3, s.T1, s.FK, s.FK1, s.T2
		if (n>>i)&1 == 1 {
			s.T1.Add(s.FK, s.FK1)
			s.FK, s.FK1, s.T1 = s.FK1, s.T1, s.FK
		}
		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}

	// Final step from (s.FK, s.FK1) = (F(k), F(k+1)) where k = n >> 1.
	nOdd := n&1 == 1
	signMinus := ((n >> 1) & 1) == 1
	// Convert to (a, c) = (F(k), F(k-1)) in place to reuse final-step builders.
	s.T3.Sub(s.FK1, s.FK)
	s.FK1.Set(s.T3)

	var (
		fibOut *big.Int
		err    error
	)
	if seq == SequencePair {
		fibOut, err = executeTakahashiFibFinalMultiplications(f.strategy, s, nOdd, signMinus, currentOpts)
		if err != nil {
			return SequenceResult{}, err
		}
	}
	lucasOut, err := executeTakahashiLucasFinalMultiplications(f.strategy, s, nOdd, signMinus, currentOpts)
	if err != nil {
		return SequenceResult{}, err
	}
	progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
	return SequenceResult{Fib: fibOut, Lucas: lucasOut}, nil
}

// ExecuteMatrixLoopSequence computes F(n), L(n), or both from Q^(n-1):
// Q^(n-1) = [[F(n), F(n-1)], [F(n-1), F(n-2)]], giving F(n) = res.a and
// L(n) = F(n+1) + F(n-1) = res.a + 2*res.b with zero extra multiplications.
func (f *MatrixFramework) ExecuteMatrixLoopSequence(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	opts Options,
	state *matrixState,
) (SequenceResult, error) {
	seq := NormalizeSequence(opts.Sequence)
	if seq == SequenceFib {
		fVal, err := f.ExecuteMatrixLoop(ctx, reporter, n, opts, state)
		return SequenceResult{Fib: fVal}, err
	}
	if err := ctx.Err(); err != nil {
		return SequenceResult{}, fmt.Errorf("matrix exponentiation calculation canceled before start: %w", err)
	}
	if n == 0 {
		if seq == SequenceLucas {
			return SequenceResult{Lucas: big.NewInt(2)}, nil
		}
		return SequenceResult{Fib: big.NewInt(0), Lucas: big.NewInt(2)}, nil
	}

	releaseLargeCap := reserveLargeWordCapForN(n)
	defer releaseLargeCap()

	exponent := n - 1
	numBits := bits.Len64(exponent)
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0

	lastReportedProgress := -1.0
	resInitialized := false

	for i := 0; i < numBits; i++ {
		if err := ctx.Err(); err != nil {
			return SequenceResult{}, fmt.Errorf("matrix exponentiation calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		bitSet := (exponent>>i)&1 == 1
		isLast := i == numBits-1
		if err := f.executeMatrixStepFullLast(ctx, state, &resInitialized, i, bitSet, isLast, useParallel, normalizedOpts); err != nil {
			return SequenceResult{}, fmt.Errorf("matrix step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		progress.ReportStepProgress(reporter, &lastReportedProgress, numBits-1-i, numBits)
	}

	// L(n) = F(n+1) + F(n-1) = F(n) + 2*F(n-1) = res.a + 2*res.b.
	lucas := new(big.Int).Lsh(state.res.b, 1)
	lucas.Add(lucas, state.res.a)
	if seq == SequenceLucas {
		return SequenceResult{Lucas: lucas}, nil
	}
	fibRes := state.res.a
	state.res.a = new(big.Int)
	return SequenceResult{Fib: fibRes, Lucas: lucas}, nil
}

func (f *MatrixFramework) executeMatrixStepFullLast(
	ctx context.Context,
	state *matrixState,
	resInitialized *bool,
	stepIdx int,
	bitSet, isLast, useParallel bool,
	opts Options,
) error {
	if bitSet && !*resInitialized {
		state.res, state.p = state.p, state.res
		*resInitialized = true
		if !isLast {
			resBits := maxBitLenMatrix(state.res)
			inParallel := useParallel && shouldParallelizeMatrix(opts, resBits, resBits)
			if err := f.squareFibPower(ctx, state.p, state.res, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
				return fmt.Errorf("matrix squaring failed: %w", err)
			}
		}
		return nil
	}

	if bitSet {
		resBits := maxBitLenMatrix(state.res)
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, min(resBits, pBits), max(resBits, pBits))
		if err := multiplyMatrices(ctx, state.tempMatrix, state.res, state.p, state, inParallel, opts.FFTThreshold, opts.StrassenThreshold); err != nil {
			return fmt.Errorf("matrix multiplication failed: %w", err)
		}
		state.res, state.tempMatrix = state.tempMatrix, state.res
	}

	if !isLast {
		pBits := maxBitLenMatrix(state.p)
		inParallel := useParallel && shouldParallelizeMatrix(opts, pBits, pBits)
		if err := f.squareFibPower(ctx, state.tempMatrix, state.p, state, stepIdx, inParallel, opts.FFTThreshold); err != nil {
			return fmt.Errorf("matrix squaring failed: %w", err)
		}
		state.p, state.tempMatrix = state.tempMatrix, state.p
	}
	return nil
}
