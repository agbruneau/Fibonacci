package fib

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"slices"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

const (
	rangeCtxCheckMask        = 1023
	opportunisticAddMaxDelta = 64
)

func checkRollingBudget(end, memLimitBytes uint64, seq Sequence) (int, error) {
	limbsEnd := uint64(BitsFor(end)/64.0) + 1
	capLimbsU64 := max(satAdd(limbsEnd, 2), 4)
	bufCount := uint64(2)
	if seq == SequencePair {
		bufCount = 4
	}
	rollingBytes := satMul(satMul(capLimbsU64, bufCount), 8)
	if rollingBytes > AddressableHeapBytes || capLimbsU64 > uint64(math.MaxInt/8) {
		return 0, MemoryError{
			Requested:     rollingBytes,
			Available:     AddressableHeapBytes,
			Limit:         memLimitBytes,
			Unaddressable: true,
		}
	}
	if memLimitBytes > 0 && rollingBytes > memLimitBytes {
		return 0, MemoryError{
			Requested:     rollingBytes,
			Available:     memLimitBytes,
			Limit:         memLimitBytes,
			Unaddressable: false,
		}
	}
	return int(capLimbsU64 & math.MaxInt), nil
}

func smallFibConsecutivePair(n uint64) (fn, fn1 arith.Nat) {
	switch {
	case n == 0:
		return nil, arith.Nat{1}
	case n == 1:
		return arith.Nat{1}, arith.Nat{1}
	case n < MaxFibUint64:
		var a, b uint64 = 0, 1
		for range n {
			a, b = b, a+b
		}
		return arith.Nat{a}, arith.Nat{b}
	default:
		var a, b uint64 = 0, 1
		for range MaxFibUint64 - 1 {
			a, b = b, a+b
		}
		f92 := arith.Nat{a}
		f93 := arith.Nat{b}
		f94 := arith.Add(nil, f92, f93)
		return f93, f94
	}
}

func (r *Runner) calculateFibConsecutivePair(ctx context.Context, n uint64, opts Options) (fn, fn1 arith.Nat, err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, fmt.Errorf("pair calculation canceled before start: %w", ctxErr)
	}
	if n <= MaxFibUint64 {
		a, b := smallFibConsecutivePair(n)
		return a, b, nil
	}
	if bErr := checkCalculateBudget(n, opts.MemoryLimitBytes); bErr != nil {
		return nil, nil, bErr
	}

	gcCtrl := NewGCController(opts.GCMode, n, opts.Logger)
	err = gcCtrl.WithGC(func() error {
		fn, fn1, err = r.calculateFibConsecutivePairCore(ctx, n, opts)
		return err
	})
	return fn, fn1, err
}

func (r *Runner) calculateFibConsecutivePairCore(ctx context.Context, n uint64, opts Options) (fn, fn1 arith.Nat, err error) {
	releaseLarge := r.reserveLargeCapForN(n)
	defer releaseLarge()

	s := r.acquireFastState(n)
	defer r.releaseFastState(s)

	numBits := bits.Len64(n)
	fkU64, fk1U64, startBit, _ := advanceUint64Prefix(n, numBits, false)

	s.fk = setNatUint64PreserveCap(s.fk, fkU64)
	s.fk1 = setNatUint64PreserveCap(s.fk1, fk1U64-fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1
	useParallel := r.eng.Workers() > 1 && opts.ParallelThreshold > 0

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, nil, fmt.Errorf("pair calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		fkBits := s.fk.BitLen()
		fk1Bits := s.fk1.BitLen()
		maxBits := max(fkBits, fk1Bits)
		inParallel := useParallel && shouldParallelizeFast(opts, fkBits, fk1Bits)

		bitSet := (n>>i)&1 == 1
		delta := 2
		if signMinus {
			delta = -2
		}

		if i == 0 {
			return r.finishConsecutivePairStep(ctx, s, opts, inParallel, maxBits, bitSet, delta)
		}

		if err := r.executeFastStep(ctx, s, opts, inParallel, maxBits); err != nil {
			return nil, nil, fmt.Errorf("pair doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		if bitSet {
			takahashiCombineOdd(r.eng, &s.fk, &s.fk1, s.t1, s.t2, delta)
		} else {
			takahashiCombineEven(r.eng, &s.fk, &s.fk1, s.t1, s.t2, delta)
		}
		signMinus = bitSet
	}
	return nil, nil, nil
}

func (r *Runner) finishConsecutivePairStep(ctx context.Context, s *fastState, opts Options, inParallel bool, maxBits int, bitSet bool, delta int) (fnOut, fn1Out arith.Nat, err error) {
	maxLimbs := max(len(s.fk), len(s.fk1))
	targetLimbs := 2*maxLimbs + fftSafetyMarginLimbs
	nttThresh := r.eng.NTTThresholdLimbs()
	useNTT := opts.FFTThreshold > 0 && maxBits > opts.FFTThreshold && nttThresh > 0 && targetLimbs >= nttThresh

	var sa, sc arith.Nat
	if useNTT {
		aCopy := cloneNatParallel(r.eng, s.fk)
		cCopy := cloneNatParallel(r.eng, s.fk1)
		s.releaseArenaBeforeGiantFinal(r.eng)

		sa, err = r.eng.SqrNTT(ctx, nil, aCopy, func() { aCopy = nil })
		if err != nil {
			return nil, nil, err
		}
		sc, err = r.eng.SqrNTT(ctx, nil, cCopy, func() { cCopy = nil })
		if err != nil {
			return nil, nil, err
		}
	} else {
		if stepErr := r.executeFastStep(ctx, s, opts, inParallel, maxBits); stepErr != nil {
			return nil, nil, fmt.Errorf("pair doubling step failed at bit 0: %w", stepErr)
		}
		sa = s.t1
		sc = s.t2
	}

	outCap := max(len(sa), len(sc)) + 1
	fn := make(arith.Nat, 0, outCap)
	fnMinus1 := make(arith.Nat, 0, outCap)
	if bitSet {
		takahashiCombineOdd(r.eng, &fn, &fnMinus1, sa, sc, delta)
	} else {
		takahashiCombineEven(r.eng, &fn, &fnMinus1, sa, sc, delta)
	}
	fn1 := arith.Add(nil, fn, fnMinus1)
	return fn, fn1, nil
}

// StreamRange streams [start, end] inclusive for fib, lucas, or pair using
// pre-allocated rolling buffers with zero per-term allocations.
// Slices passed to emit alias rolling internal buffers in read-only mode and
// are valid only during the callback invocation.
func (r *Runner) StreamRange(ctx context.Context, start, end uint64, opts Options, emit EmitFunc) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	if start > end {
		return fmt.Errorf("invalid range: start (%d) > end (%d)", start, end)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	normOpts := normalizeOptions(opts)
	capLimbs, err := checkRollingBudget(end, normOpts.MemoryLimitBytes, normOpts.Sequence)
	if err != nil {
		return err
	}

	if normOpts.Sequence == SequencePair {
		return r.streamRangePair(ctx, start, end, capLimbs, normOpts, emit)
	}
	return r.streamRangeSingle(ctx, start, end, capLimbs, normOpts, emit)
}

func (r *Runner) streamRangeSingle(ctx context.Context, start, end uint64, capLimbs int, opts Options, emit EmitFunc) error {
	a := make(arith.Nat, 0, capLimbs)
	b := make(arith.Nat, 0, capLimbs)

	if start == 0 {
		if opts.Sequence == SequenceLucas {
			a = append(a, 2)
		}
		b = append(b, 1)
	} else {
		fa, fb, err := r.calculateFibConsecutivePair(ctx, start, opts)
		if err != nil {
			return err
		}
		if opts.Sequence == SequenceLucas {
			a = arith.Lsh(a, fb, 1)
			a = arith.Sub(a, a, fa)
			b = arith.Lsh(b, fa, 1)
			b = arith.Add(b, b, fb)
		} else {
			a = copyIntoCap(a, fa)
			b = copyIntoCap(b, fb)
		}
	}

	isLucas := opts.Sequence == SequenceLucas
	for k := start; ; k++ {
		if (k-start)&rangeCtxCheckMask == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if emit != nil {
			var emitErr error
			if isLucas {
				emitErr = emit(k, nil, a)
			} else {
				emitErr = emit(k, a, nil)
			}
			if emitErr != nil {
				return emitErr
			}
		}
		if k == end {
			break
		}
		a = arith.Add(a, a, b)
		a, b = b, a
	}
	return nil
}

func (r *Runner) streamRangePair(ctx context.Context, start, end uint64, capLimbs int, opts Options, emit EmitFunc) error {
	fa := make(arith.Nat, 0, capLimbs)
	fb := make(arith.Nat, 0, capLimbs)
	la := make(arith.Nat, 0, capLimbs)
	lb := make(arith.Nat, 0, capLimbs)

	if start == 0 {
		fb = append(fb, 1)
		la = append(la, 2)
		lb = append(lb, 1)
	} else {
		f0, f1, err := r.calculateFibConsecutivePair(ctx, start, opts)
		if err != nil {
			return err
		}
		fa = copyIntoCap(fa, f0)
		fb = copyIntoCap(fb, f1)
		la = arith.Lsh(la, f1, 1)
		la = arith.Sub(la, la, f0)
		lb = arith.Lsh(lb, f0, 1)
		lb = arith.Add(lb, lb, f1)
	}

	for k := start; ; k++ {
		if (k-start)&rangeCtxCheckMask == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if emit != nil {
			if err := emit(k, fa, la); err != nil {
				return err
			}
		}
		if k == end {
			break
		}
		fa = arith.Add(fa, fa, fb)
		fa, fb = fb, fa
		la = arith.Add(la, la, lb)
		la, lb = lb, la
	}
	return nil
}

func copyIntoCap(dst, src arith.Nat) arith.Nat {
	src = arith.Trim(src)
	if len(src) == 0 {
		return dst[:0]
	}
	dst = resizeNatPreserveCap(dst, len(src))
	copy(dst, src)
	return dst
}

type indexCursor struct {
	hasLast   bool
	hasNext   bool
	lastK     uint64
	curFib    arith.Nat
	nextFib   arith.Nat
	curLucas  arith.Nat
	nextLucas arith.Nat
}

func (c *indexCursor) advancePair(seq Sequence, delta uint64) {
	for range delta {
		if seq != SequenceLucas {
			c.curFib = arith.Add(c.curFib, c.curFib, c.nextFib)
			c.curFib, c.nextFib = c.nextFib, c.curFib
		}
		if seq != SequenceFib {
			c.curLucas = arith.Add(c.curLucas, c.curLucas, c.nextLucas)
			c.curLucas, c.nextLucas = c.nextLucas, c.curLucas
		}
	}
}

func (c *indexCursor) resolve(
	ctx context.Context,
	r *Runner,
	target uint64,
	nextNearby bool,
	opts Options,
) (fib, lucas arith.Nat, err error) {
	if c.hasLast && target == c.lastK {
		return c.curFib, c.curLucas, nil
	}
	if c.hasLast && c.hasNext && target > c.lastK && target-c.lastK <= opportunisticAddMaxDelta {
		c.advancePair(opts.Sequence, target-c.lastK)
		c.lastK = target
		return c.curFib, c.curLucas, nil
	}
	if nextNearby {
		fa, fb, pairErr := r.calculateFibConsecutivePair(ctx, target, opts)
		if pairErr != nil {
			return nil, nil, pairErr
		}
		c.seedNearby(opts.Sequence, target, fa, fb)
		return c.curFib, c.curLucas, nil
	}
	res, err := r.Calculate(ctx, target, opts, nil)
	if err != nil {
		return nil, nil, err
	}
	c.curFib = res.Fib
	c.curLucas = res.Lucas
	c.nextFib = nil
	c.nextLucas = nil
	c.lastK = target
	c.hasLast = true
	c.hasNext = false
	return c.curFib, c.curLucas, nil
}

func (c *indexCursor) seedNearby(seq Sequence, target uint64, fa, fb arith.Nat) {
	c.curFib = nil
	c.nextFib = nil
	c.curLucas = nil
	c.nextLucas = nil
	if seq != SequenceLucas {
		c.curFib = fa
		c.nextFib = fb
	}
	if seq != SequenceFib {
		la := arith.Lsh(nil, fb, 1)
		la = arith.Sub(la, la, fa)
		lb := arith.Lsh(nil, fa, 1)
		lb = arith.Add(lb, lb, fb)
		c.curLucas = la
		c.nextLucas = lb
	}
	c.lastK = target
	c.hasLast = true
	c.hasNext = true
}

func isNextIndexNearby(indices []uint64, i int, target uint64) bool {
	if target == math.MaxUint64 {
		return false
	}
	for j := i + 1; j < len(indices); j++ {
		next := indices[j]
		if next == target {
			continue
		}
		return next > target && next-target <= opportunisticAddMaxDelta
	}
	return false
}

// StreamIndices computes F(n), L(n), or both for each index in indices in
// order, using an indexCursor that reuses duplicates and nearby additive
// transitions for fib, lucas, and pair sequences.
func (r *Runner) StreamIndices(ctx context.Context, indices []uint64, opts Options, emit EmitFunc) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	if len(indices) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	normOpts := normalizeOptions(opts)
	maxN := slices.Max(indices)
	if err := checkCalculateBudget(maxN, normOpts.MemoryLimitBytes); err != nil {
		return err
	}

	releaseLarge := r.reserveLargeCapForN(maxN)
	defer releaseLarge()

	var cursor indexCursor
	for i, target := range indices {
		if err := ctx.Err(); err != nil {
			return err
		}
		fVal, lVal, err := cursor.resolve(ctx, r, target, isNextIndexNearby(indices, i, target), normOpts)
		if err != nil {
			return err
		}
		if emit != nil {
			if err := emit(target, fVal, lVal); err != nil {
				return err
			}
		}
	}
	return nil
}
