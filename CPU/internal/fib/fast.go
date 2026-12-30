package fib

import (
	"context"
	"fmt"
	"math/bits"
	"runtime"
	"runtime/debug"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func uint64ToNat(v uint64) arith.Nat {
	if v == 0 {
		return nil
	}
	return arith.Nat{v}
}

func smallFibUint64(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	if n == 1 {
		return 1
	}
	var a, b uint64 = 0, 1
	for i := uint64(2); i <= n; i++ {
		a, b = b, a+b
	}
	return b
}

func smallLucasUint64(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	if n == 1 {
		return 1
	}
	var a, b uint64 = 2, 1
	for i := uint64(2); i <= n; i++ {
		a, b = b, a+b
	}
	return b
}

func advanceUint64Prefix(n uint64, numBits int, needLucas bool) (fk, fk1 uint64, nextBit int, done bool) {
	maxFinal := MaxFibUint64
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

func shouldParallelizeFast(opts Options, fkBitLen, fk1BitLen int) bool {
	maxBitLen := max(fkBitLen, fk1BitLen)
	if opts.FFTThreshold > 0 && maxBitLen > opts.FFTThreshold {
		return maxBitLen > parallelFFTThreshold && maxBitLen <= parallelFFTMaxBits
	}
	return opts.ParallelThreshold > 0 && maxBitLen > opts.ParallelThreshold
}

func (s *fastState) acquireBump(eng *arith.Engine, limbLen int) *arith.Bump {
	baCap := max(arith.EstimateTransformBumpCapacity(limbLen), s.fftBumpCap)
	if s.bump != nil {
		s.bump.Reset()
		if s.bump.Remaining() >= baCap {
			return s.bump
		}
		s.bump.Release()
	}
	s.bump = eng.AcquireBump(baCap)
	return s.bump
}

func ensureFastPoolsWarmed(eng *arith.Engine, s *fastState) {
	if s.fftWarmed || s.targetN == 0 {
		return
	}
	warmN := s.targetN/2 + 2
	limbsWarm, _, _ := ArenaSizingForN(warmN)
	eng.WarmForProductLimbs(2*limbsWarm + fftSafetyMarginLimbs)
	s.fftWarmed = true
}

func (r *Runner) calculateFast(ctx context.Context, n uint64, opts Options, onProgress ProgressFunc) (Result, error) {
	numBits := bits.Len64(n)
	if numBits == 0 {
		if onProgress != nil {
			onProgress(1.0)
		}
		return trySmallFromZero(opts.Sequence), nil
	}

	needLucas := opts.Sequence != SequenceFib
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits, needLucas)
	if done {
		if onProgress != nil {
			onProgress(1.0)
		}
		return smallResultFromPrefix(n, opts.Sequence, fkU64), nil
	}

	releaseLarge := r.reserveLargeCapForN(n)
	defer releaseLarge()

	s := r.acquireFastState(n)
	defer r.releaseFastState(s)

	s.fk = setNatUint64PreserveCap(s.fk, fkU64)
	s.fk1 = setNatUint64PreserveCap(s.fk1, fk1U64-fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1
	useParallel := r.eng.Workers() > 1 && opts.ParallelThreshold > 0
	lastReported := -1.0

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("fast doubling canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		fkBits := s.fk.BitLen()
		fk1Bits := s.fk1.BitLen()
		inParallel := useParallel && shouldParallelizeFast(opts, fkBits, fk1Bits)

		if i == 0 {
			res, err := r.executeFastFinalStep(ctx, s, n&1 == 1, signMinus, opts, inParallel)
			if err != nil {
				return Result{}, fmt.Errorf("final doubling step failed: %w", err)
			}
			reportStepProgress(onProgress, &lastReported, 0, numBits)
			return res, nil
		}

		if err := r.executeFastStep(ctx, s, opts, inParallel, max(fkBits, fk1Bits)); err != nil {
			return Result{}, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		bitSet := (n>>i)&1 == 1
		delta := 2
		if signMinus {
			delta = -2
		}
		if bitSet {
			takahashiCombineOdd(r.eng, &s.fk, &s.fk1, s.t1, s.t2, delta)
		} else {
			takahashiCombineEven(r.eng, &s.fk, &s.fk1, s.t1, s.t2, delta)
		}
		signMinus = bitSet
		reportStepProgress(onProgress, &lastReported, i, numBits)
	}
	return Result{}, nil
}

func trySmallFromZero(seq Sequence) Result {
	switch seq {
	case SequenceLucas:
		return Result{Lucas: arith.Nat{2}}
	case SequencePair:
		return Result{Lucas: arith.Nat{2}}
	default:
		return Result{}
	}
}

func smallResultFromPrefix(n uint64, seq Sequence, fkU64 uint64) Result {
	switch seq {
	case SequenceLucas:
		return Result{Lucas: uint64ToNat(smallLucasUint64(n))}
	case SequencePair:
		return Result{Fib: uint64ToNat(fkU64), Lucas: uint64ToNat(smallLucasUint64(n))}
	default:
		return Result{Fib: uint64ToNat(fkU64)}
	}
}

func (r *Runner) executeFastStep(ctx context.Context, s *fastState, opts Options, inParallel bool, maxBitLen int) error {
	if opts.FFTThreshold > 0 && maxBitLen > opts.FFTThreshold {
		return r.executeFastStepFFT(ctx, s, inParallel)
	}
	mulOpts := arith.MulOpts{FFTThresholdBits: arith.ThresholdDisabled}
	if inParallel {
		return r.eng.Parallel2(
			func() error {
				res, err := r.eng.Sqr(ctx, s.t1, s.fk, mulOpts)
				if err != nil {
					return err
				}
				s.t1 = res
				return nil
			},
			func() error {
				res, err := r.eng.Sqr(ctx, s.t2, s.fk1, mulOpts)
				if err != nil {
					return err
				}
				s.t2 = res
				return nil
			},
		)
	}
	var err error
	s.t1, err = r.eng.Sqr(ctx, s.t1, s.fk, mulOpts)
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	s.t2, err = r.eng.Sqr(ctx, s.t2, s.fk1, mulOpts)
	return err
}

func (r *Runner) executeFastStepFFT(ctx context.Context, s *fastState, inParallel bool) error {
	maxLimbs := max(len(s.fk), len(s.fk1))
	targetLimbs := 2*maxLimbs + fftSafetyMarginLimbs
	if nttThresh := r.eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
		return r.executeFastStepNTT(ctx, s)
	}

	ensureFastPoolsWarmed(r.eng, s)
	plan, err := r.eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return err
	}
	ba := s.acquireBump(r.eng, 2*maxLimbs)

	if !inParallel {
		return r.executeFastStepFermatSeq(ctx, s, plan, ba)
	}
	return r.executeFastStepFermatPar(ctx, s, plan, ba, maxLimbs)
}

func (r *Runner) executeFastStepFermatSeq(ctx context.Context, s *fastState, plan arith.FermatPlan, ba *arith.Bump) error {
	ba.Reset()
	pv1, err := plan.Forward(ctx, s.fk, ba)
	if err != nil {
		return err
	}
	ba.Reset()
	s.t1, err = plan.SqrInverseInPlace(ctx, s.t1, pv1, ba)
	pv1.Release()
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	ba.Reset()
	pv2, err := plan.Forward(ctx, s.fk1, ba)
	if err != nil {
		return err
	}
	ba.Reset()
	s.t2, err = plan.SqrInverseInPlace(ctx, s.t2, pv2, ba)
	pv2.Release()
	return err
}

func (r *Runner) executeFastStepFermatPar(ctx context.Context, s *fastState, plan arith.FermatPlan, ba *arith.Bump, maxLimbs int) error {
	ba.Reset()
	var pv1, pv2 *arith.PolValues
	bumpCap := arith.EstimateTransformBumpCapacity(2 * maxLimbs)

	if err := r.eng.Parallel2(
		func() error {
			wBa := r.eng.AcquireBump(bumpCap)
			defer wBa.Release()
			var fErr error
			pv2, fErr = plan.Forward(ctx, s.fk1, wBa)
			return fErr
		},
		func() error {
			var fErr error
			pv1, fErr = plan.Forward(ctx, s.fk, ba)
			return fErr
		},
	); err != nil {
		pv1.Release()
		pv2.Release()
		return err
	}
	defer pv1.Release()
	defer pv2.Release()

	return r.eng.Parallel2(
		func() error {
			wBa := r.eng.AcquireBump(bumpCap)
			defer wBa.Release()
			res, sqErr := plan.SqrInverseInPlace(ctx, s.t2, pv2, wBa)
			if sqErr != nil {
				return sqErr
			}
			s.t2 = res
			return nil
		},
		func() error {
			ba.Reset()
			res, sqErr := plan.SqrInverseInPlace(ctx, s.t1, pv1, ba)
			if sqErr != nil {
				return sqErr
			}
			s.t1 = res
			return nil
		},
	)
}

func (r *Runner) executeFastStepNTT(ctx context.Context, s *fastState) error {
	if !s.nttEntered {
		s.nttEntered = true
		s.bump.Discard()
		s.bump = nil
		s.fftBumpCap = 0
		r.eng.PurgeLargePools()
		runtime.GC()
		debug.FreeOSMemory()
	}
	var err error
	s.t1, err = r.eng.SqrNTT(ctx, s.t1, s.fk, nil)
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	s.t2, err = r.eng.SqrNTT(ctx, s.t2, s.fk1, nil)
	return err
}

func shouldUseCompactNTT(memLimitBytes uint64) bool {
	return memLimitBytes > 0 && memLimitBytes < CompactNTTMemoryThreshold
}

func (r *Runner) executeFastFinalStep(ctx context.Context, s *fastState, nOdd, signMinus bool, opts Options, inParallel bool) (Result, error) {
	useFFT := opts.FFTThreshold > 0 && s.fk.BitLen() > opts.FFTThreshold
	if opts.Sequence == SequencePair {
		return r.executeFastPairFinal(ctx, s, nOdd, signMinus, useFFT, inParallel)
	}
	if useFFT {
		return r.executeFastSingleFinalFFT(ctx, s, nOdd, signMinus, opts, inParallel)
	}
	return r.executeFastSingleFinalTier1(ctx, s, nOdd, signMinus, opts.Sequence)
}

func adjustLucasFinalInPlace(z arith.Nat, nOdd, signMinus bool) arith.Nat {
	if !nOdd {
		if signMinus {
			return addUint64InPlace(z, 2)
		}
		return subUint64InPlace(z, 2)
	}
	if signMinus {
		return addUint64InPlace(z, 1)
	}
	return subUint64InPlace(z, 1)
}

func adjustFibOddFinalInPlace(z arith.Nat, signMinus bool) arith.Nat {
	if signMinus {
		return subUint64InPlace(z, 2)
	}
	return addUint64InPlace(z, 2)
}

func (r *Runner) executeFastSingleFinalTier1(ctx context.Context, s *fastState, nOdd, signMinus bool, seq Sequence) (Result, error) {
	mulOpts := arith.MulOpts{FFTThresholdBits: arith.ThresholdDisabled}
	if seq == SequenceLucas {
		buildFinalEvenOperandInto(r.eng, &s.t1, s.fk, s.fk1)
		if !nOdd {
			out, err := r.eng.Sqr(ctx, nil, s.t1, mulOpts)
			if err != nil {
				return Result{}, err
			}
			return Result{Lucas: adjustLucasFinalInPlace(out, false, signMinus)}, nil
		}
		buildLucasFinalOddOperandInto(r.eng, &s.t2, s.fk, s.fk1)
		out, err := r.eng.Mul(ctx, nil, s.t1, s.t2, mulOpts)
		if err != nil {
			return Result{}, err
		}
		return Result{Lucas: adjustLucasFinalInPlace(out, true, signMinus)}, nil
	}

	if !nOdd {
		buildFinalEvenOperandInto(r.eng, &s.t1, s.fk, s.fk1)
		out, err := r.eng.Mul(ctx, nil, s.fk, s.t1, mulOpts)
		if err != nil {
			return Result{}, err
		}
		return Result{Fib: out}, nil
	}
	buildFinalOddOperandsInto(r.eng, &s.t2, &s.t1, s.fk, s.fk1)
	out, err := r.eng.Mul(ctx, nil, s.t2, s.t1, mulOpts)
	if err != nil {
		return Result{}, err
	}
	return Result{Fib: adjustFibOddFinalInPlace(out, signMinus)}, nil
}

func (r *Runner) executeFastSingleFinalFFT(ctx context.Context, s *fastState, nOdd, signMinus bool, opts Options, inParallel bool) (Result, error) {
	maxLimbs := max(len(s.fk), len(s.fk1))
	targetLimbs := 2*(maxLimbs+1) + fftSafetyMarginLimbs
	if !nOdd && opts.Sequence == SequenceFib {
		targetLimbs = len(s.fk) + maxLimbs + 1 + fftSafetyMarginLimbs
	}
	if nttThresh := r.eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
		return r.executeFastSingleFinalNTT(ctx, s, nOdd, signMinus, opts)
	}

	ensureFastPoolsWarmed(r.eng, s)
	if opts.Sequence == SequenceLucas {
		buildFinalEvenOperandInto(r.eng, &s.t1, s.fk, s.fk1)
		if !nOdd {
			out, err := r.executeFermatSqrOut(ctx, s, s.t1)
			if err != nil {
				return Result{}, err
			}
			return Result{Lucas: adjustLucasFinalInPlace(out, false, signMinus)}, nil
		}
		buildLucasFinalOddOperandInto(r.eng, &s.t2, s.fk, s.fk1)
		out, err := r.executeFermatMulOut(ctx, s, s.t1, s.t2, inParallel)
		if err != nil {
			return Result{}, err
		}
		return Result{Lucas: adjustLucasFinalInPlace(out, true, signMinus)}, nil
	}

	if !nOdd {
		buildFinalEvenOperandInto(r.eng, &s.t1, s.fk, s.fk1)
		out, err := r.executeFermatMulOut(ctx, s, s.fk, s.t1, inParallel)
		if err != nil {
			return Result{}, err
		}
		return Result{Fib: out}, nil
	}
	buildFinalOddOperandsInto(r.eng, &s.t2, &s.t1, s.fk, s.fk1)
	out, err := r.executeFermatMulOut(ctx, s, s.t2, s.t1, inParallel)
	if err != nil {
		return Result{}, err
	}
	return Result{Fib: adjustFibOddFinalInPlace(out, signMinus)}, nil
}

func (r *Runner) executeFastSingleFinalNTT(ctx context.Context, s *fastState, nOdd, signMinus bool, opts Options) (Result, error) {
	compact := shouldUseCompactNTT(opts.MemoryLimitBytes)
	if opts.Sequence == SequenceLucas {
		lx := buildFinalEvenOperand(r.eng, s.fk, s.fk1)
		if !nOdd {
			s.releaseArenaBeforeGiantFinal(r.eng)
			out, err := r.eng.SqrNTT(ctx, nil, lx, func() { lx = nil })
			if err != nil {
				return Result{}, err
			}
			return Result{Lucas: adjustLucasFinalInPlace(out, false, signMinus)}, nil
		}
		ly := buildLucasFinalOddOperand(r.eng, s.fk, s.fk1)
		s.releaseArenaBeforeGiantFinal(r.eng)
		out, err := r.eng.MulNTTFinal(ctx, nil, lx, ly, func() { lx = nil }, func() { ly = nil }, compact)
		if err != nil {
			return Result{}, err
		}
		return Result{Lucas: adjustLucasFinalInPlace(out, true, signMinus)}, nil
	}

	var x, y arith.Nat
	if !nOdd {
		x = cloneNatParallel(r.eng, s.fk)
		y = buildFinalEvenOperand(r.eng, s.fk, s.fk1)
	} else {
		x, y = buildFinalOddOperands(r.eng, s.fk, s.fk1)
	}
	s.releaseArenaBeforeGiantFinal(r.eng)
	out, err := r.eng.MulNTTFinal(ctx, nil, x, y, func() { x = nil }, func() { y = nil }, compact)
	if err != nil {
		return Result{}, err
	}
	if nOdd {
		out = adjustFibOddFinalInPlace(out, signMinus)
	}
	return Result{Fib: out}, nil
}

func (r *Runner) executeFastPairFinal(ctx context.Context, s *fastState, nOdd, signMinus, useFFT, inParallel bool) (Result, error) {
	maxLimbs := max(len(s.fk), len(s.fk1))
	targetLimbs := 2*maxLimbs + fftSafetyMarginLimbs
	if useFFT {
		if nttThresh := r.eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
			aCopy := cloneNatParallel(r.eng, s.fk)
			cCopy := cloneNatParallel(r.eng, s.fk1)
			s.releaseArenaBeforeGiantFinal(r.eng)

			sa := make(arith.Nat, 0, 2*len(aCopy)+2)
			sc := make(arith.Nat, 0, 2*len(aCopy)+2)
			var err error
			sa, err = r.eng.SqrNTT(ctx, sa, aCopy, func() { aCopy = nil })
			if err != nil {
				return Result{}, err
			}
			sc, err = r.eng.SqrNTT(ctx, sc, cCopy, func() { cCopy = nil })
			if err != nil {
				return Result{}, err
			}
			takahashiCombinePairFinal(r.eng, &sa, &sc, sa, sc, nOdd, signMinus)
			return Result{Fib: sa, Lucas: sc}, nil
		}
	}

	sa := make(arith.Nat, 0, 2*len(s.fk)+2)
	sc := make(arith.Nat, 0, 2*len(s.fk)+2)
	if useFFT {
		ensureFastPoolsWarmed(r.eng, s)
		plan, err := r.eng.NewFermatPlan(targetLimbs)
		if err != nil {
			return Result{}, err
		}
		ba := s.acquireBump(r.eng, 2*maxLimbs)
		if err := r.executeFastPairFermat(ctx, s.fk, s.fk1, &sa, &sc, plan, ba, inParallel, maxLimbs); err != nil {
			return Result{}, err
		}
	} else {
		mulOpts := arith.MulOpts{FFTThresholdBits: arith.ThresholdDisabled}
		if err := r.executeFastPairTier1(ctx, s.fk, s.fk1, &sa, &sc, mulOpts, inParallel); err != nil {
			return Result{}, err
		}
	}
	takahashiCombinePairFinal(r.eng, &sa, &sc, sa, sc, nOdd, signMinus)
	return Result{Fib: sa, Lucas: sc}, nil
}

func (r *Runner) executeFastPairTier1(ctx context.Context, a, c arith.Nat, sa, sc *arith.Nat, mulOpts arith.MulOpts, inParallel bool) error {
	if inParallel {
		return r.eng.Parallel2(
			func() error {
				res, err := r.eng.Sqr(ctx, *sa, a, mulOpts)
				if err != nil {
					return err
				}
				*sa = res
				return nil
			},
			func() error {
				res, err := r.eng.Sqr(ctx, *sc, c, mulOpts)
				if err != nil {
					return err
				}
				*sc = res
				return nil
			},
		)
	}
	var err error
	*sa, err = r.eng.Sqr(ctx, *sa, a, mulOpts)
	if err != nil {
		return err
	}
	*sc, err = r.eng.Sqr(ctx, *sc, c, mulOpts)
	return err
}

func (r *Runner) executeFastPairFermat(ctx context.Context, a, c arith.Nat, sa, sc *arith.Nat, plan arith.FermatPlan, ba *arith.Bump, inParallel bool, maxLimbs int) error {
	if !inParallel {
		ba.Reset()
		pv1, err := plan.Forward(ctx, a, ba)
		if err != nil {
			return err
		}
		ba.Reset()
		*sa, err = plan.SqrInverseInPlace(ctx, *sa, pv1, ba)
		pv1.Release()
		if err != nil {
			return err
		}
		ba.Reset()
		pv2, err := plan.Forward(ctx, c, ba)
		if err != nil {
			return err
		}
		ba.Reset()
		*sc, err = plan.SqrInverseInPlace(ctx, *sc, pv2, ba)
		pv2.Release()
		return err
	}

	ba.Reset()
	var pv1, pv2 *arith.PolValues
	bumpCap := arith.EstimateTransformBumpCapacity(2 * maxLimbs)
	if err := r.eng.Parallel2(
		func() error {
			wBa := r.eng.AcquireBump(bumpCap)
			defer wBa.Release()
			var fErr error
			pv2, fErr = plan.Forward(ctx, c, wBa)
			return fErr
		},
		func() error {
			var fErr error
			pv1, fErr = plan.Forward(ctx, a, ba)
			return fErr
		},
	); err != nil {
		pv1.Release()
		pv2.Release()
		return err
	}
	defer pv1.Release()
	defer pv2.Release()

	return r.eng.Parallel2(
		func() error {
			wBa := r.eng.AcquireBump(bumpCap)
			defer wBa.Release()
			res, sqErr := plan.SqrInverseInPlace(ctx, *sc, pv2, wBa)
			if sqErr != nil {
				return sqErr
			}
			*sc = res
			return nil
		},
		func() error {
			ba.Reset()
			res, sqErr := plan.SqrInverseInPlace(ctx, *sa, pv1, ba)
			if sqErr != nil {
				return sqErr
			}
			*sa = res
			return nil
		},
	)
}

func (r *Runner) executeFermatSqrOut(ctx context.Context, s *fastState, x arith.Nat) (arith.Nat, error) {
	targetLimbs := 2*len(x) + fftSafetyMarginLimbs
	plan, err := r.eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return nil, err
	}
	ba := s.acquireBump(r.eng, 2*len(x))
	ba.Reset()
	pv, err := plan.Forward(ctx, x, ba)
	if err != nil {
		return nil, err
	}
	defer pv.Release()
	ba.Reset()
	return plan.SqrInverseInPlace(ctx, nil, pv, ba)
}

func (r *Runner) executeFermatMulOut(ctx context.Context, s *fastState, x, y arith.Nat, inParallel bool) (arith.Nat, error) {
	sumLimbs := len(x) + len(y)
	targetLimbs := sumLimbs + fftSafetyMarginLimbs
	plan, err := r.eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return nil, err
	}
	ba := s.acquireBump(r.eng, sumLimbs)
	var px, py *arith.PolValues
	if !inParallel {
		ba.Reset()
		px, err = plan.Forward(ctx, x, ba)
		if err != nil {
			return nil, err
		}
		defer px.Release()
		ba.Reset()
		py, err = plan.Forward(ctx, y, ba)
		if err != nil {
			return nil, err
		}
		defer py.Release()
	} else {
		ba.Reset()
		bumpCap := arith.EstimateTransformBumpCapacity(sumLimbs)
		if parErr := r.eng.Parallel2(
			func() error {
				wBa := r.eng.AcquireBump(bumpCap)
				defer wBa.Release()
				var fErr error
				py, fErr = plan.Forward(ctx, y, wBa)
				return fErr
			},
			func() error {
				var fErr error
				px, fErr = plan.Forward(ctx, x, ba)
				return fErr
			},
		); parErr != nil {
			px.Release()
			py.Release()
			return nil, parErr
		}
		defer px.Release()
		defer py.Release()
	}
	ba.Reset()
	return plan.MulInverseInPlace(ctx, nil, px, py, ba)
}
