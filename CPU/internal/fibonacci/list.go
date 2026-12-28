package fibonacci

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"runtime"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
)

const (
	// rangeCtxCheckMask checks ctx.Err() every 1024 rolling additions so
	// cancellation stays responsive without branching on every addition.
	rangeCtxCheckMask = 1023

	// opportunisticAddMaxDelta is the maximum index gap between consecutive
	// entries in an arbitrary list where stepping additively from the cached
	// pair (F(k), F(k+1)) beats a fresh Fast Doubling call.
	opportunisticAddMaxDelta = 64
)

// calculateSmallPair returns (F(n), F(n+1)) for n <= MaxFibUint64 (93).
func calculateSmallPair(n uint64) (fn, fn1 *big.Int) {
	switch {
	case n == 0:
		return new(big.Int), big.NewInt(1)
	case n == 1:
		return big.NewInt(1), big.NewInt(1)
	case n < MaxFibUint64:
		a, b := calculateSmallPairUint64(n)
		return new(big.Int).SetUint64(a), new(big.Int).SetUint64(b)
	default:
		a, b := calculateSmallPairUint64(MaxFibUint64 - 1)
		f93 := new(big.Int).SetUint64(b)
		f94 := new(big.Int).Add(new(big.Int).SetUint64(a), f93)
		return f93, f94
	}
}

// CalculatePair computes the consecutive pair (F(n), F(n+1)) in a single Fast
// Doubling pass (no redundant second calculation). Used to seed contiguous
// range streaming and opportunistic additive advances in arbitrary lists.
func CalculatePair(ctx context.Context, n uint64, opts Options) (fn, fn1 *big.Int, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("pair calculation canceled before start: %w", err)
	}
	if n <= MaxFibUint64 {
		fn, fn1 = calculateSmallPair(n)
		return fn, fn1, nil
	}

	if ok, est := CanCalculate(n, opts.MemoryLimitBytes); !ok {
		available := opts.MemoryLimitBytes
		if available == 0 || available > memory.AddressableHeapBytes {
			available = memory.AddressableHeapBytes
		}
		return nil, nil, apperrors.MemoryError{
			Requested: est.TotalBytes,
			Available: available,
			Limit:     opts.MemoryLimitBytes,
		}
	}

	releaseLargeCap := reserveLargeWordCapForN(n)
	defer releaseLargeCap()

	s := AcquireStateForN(n)
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0
	strategy := &AdaptiveStrategy{}

	numBits := bits.Len64(n)
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		ReleaseState(s)
		return new(big.Int).SetUint64(fkU64), new(big.Int).SetUint64(fk1U64), nil
	}

	// Takahashi state: (s.FK, s.FK1) = (F(k), F(k-1)).
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			ReleaseState(s)
			return nil, nil, fmt.Errorf("pair calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}
		fkBitLen := s.FK.BitLen()
		fk1BitLen := s.FK1.BitLen()
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(normalizedOpts, fkBitLen, fk1BitLen)

		if err := strategy.executeTakahashiStep(ctx, s, normalizedOpts, shouldParallel); err != nil {
			ReleaseState(s)
			return nil, nil, fmt.Errorf("pair doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}
		if i == 0 {
			// Write the final F(n) directly into a detached heap big.Int so it
			// never aliases s.arena and needs no post-loop full-size copy.
			s.FK = new(big.Int)
		}
		bitSet := (n>>i)&1 == 1
		takahashiCombine(s, bitSet, signMinus)
		signMinus = bitSet
	}

	// After all bits of n: s.FK = F(n) (detached on i == 0), s.FK1 = F(n-1),
	// so F(n+1) = F(n) + F(n-1).
	fn = s.FK
	fn1 = new(big.Int).Add(fn, s.FK1)
	ReleaseState(s)
	return fn, fn1, nil
}

// calculateSmallPairUint64 returns (F(n), F(n+1)) for 1 <= n < MaxFibUint64 (93).
func calculateSmallPairUint64(n uint64) (fn, fn1 uint64) {
	var a, b uint64 = 0, 1
	for range n {
		a, b = b, a+b
	}
	return a, b
}

// ComputeRange streams the contiguous Fibonacci range F(start)..F(end)
// inclusive using a single Fast Doubling seed for (F(start), F(start+1)) when
// start > 0 followed by in-place binary additions on two pre-sized rolling
// buffers (O(end) RAM, zero per-term heap allocations).
//
// The words slice passed to emit aliases the rolling buffer and is valid only
// during the callback invocation. A nil emit performs pure computation.
func ComputeRange(ctx context.Context, start, end uint64, opts Options, emit func(n uint64, words []big.Word) error) error {
	if start > end {
		return fmt.Errorf("invalid range: start (%d) > end (%d)", start, end)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	// Verify rolling buffer memory fits in address space and optional budget.
	wordsNeeded, _, _ := acquireSizingForN(end)
	capWords := max(wordsNeeded+2, 4)
	rollingBytes := uint64(capWords) * 2 * uint64(bits.UintSize/8)
	if rollingBytes > memory.AddressableHeapBytes {
		return apperrors.MemoryError{
			Requested: rollingBytes,
			Available: memory.AddressableHeapBytes,
			Limit:     opts.MemoryLimitBytes,
		}
	}
	if opts.MemoryLimitBytes > 0 && rollingBytes > opts.MemoryLimitBytes {
		return apperrors.MemoryError{
			Requested: rollingBytes,
			Available: opts.MemoryLimitBytes,
			Limit:     opts.MemoryLimitBytes,
		}
	}

	// Pre-allocate two rolling big.Int buffers with capacity >= wordsNeeded(end)+2
	// so every in-place a.Add(a, b) executes Go's assembly addVV with 0 allocs.
	a := new(big.Int).SetBits(make([]big.Word, 0, capWords))
	b := new(big.Int).SetBits(make([]big.Word, 0, capWords))
	if err := seedRollingRange(ctx, start, NormalizeSequence(opts.Sequence), opts, a, b); err != nil {
		return err
	}

	for k := start; ; k++ {
		if (k-start)&rangeCtxCheckMask == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if emit != nil {
			if err := emit(k, a.Bits()); err != nil {
				return err
			}
		}
		if k == end {
			break
		}
		a.Add(a, b)
		a, b = b, a
	}
	return nil
}

func seedRollingRange(ctx context.Context, start uint64, seq string, opts Options, a, b *big.Int) error {
	if start == 0 {
		if seq == SequenceLucas {
			a.SetInt64(2)
			b.SetInt64(1)
			return nil
		}
		a.SetInt64(0)
		b.SetInt64(1)
		return nil
	}
	fa, fb, err := CalculatePair(ctx, start, opts)
	if err != nil {
		return err
	}
	if seq == SequenceLucas {
		a.Lsh(fb, 1)
		a.Sub(a, fa)
		b.Lsh(fa, 1)
		b.Add(b, fb)
		return nil
	}
	a.Set(fa)
	b.Set(fb)
	return nil
}

type indexCursor struct {
	hasLast bool
	hasNext bool
	lastK   uint64
	cur     *big.Int
	next    *big.Int
}

func (c *indexCursor) resolve(
	ctx context.Context,
	target uint64,
	nextNearby bool,
	calc Calculator,
	opts Options,
) (*big.Int, error) {
	if c.hasLast && target == c.lastK {
		return c.cur, nil
	}
	if c.hasLast && c.hasNext && target > c.lastK && target-c.lastK <= opportunisticAddMaxDelta {
		delta := target - c.lastK
		for range delta {
			c.cur.Add(c.cur, c.next)
			c.cur, c.next = c.next, c.cur
		}
		c.lastK = target
		return c.cur, nil
	}
	if nextNearby {
		fa, fb, err := CalculatePair(ctx, target, opts)
		if err != nil {
			return nil, err
		}
		if NormalizeSequence(opts.Sequence) == SequenceLucas {
			la := new(big.Int).Lsh(fb, 1)
			la.Sub(la, fa)
			lb := new(big.Int).Lsh(fa, 1)
			lb.Add(lb, fb)
			c.cur, c.next = la, lb
		} else {
			c.cur, c.next = fa, fb
		}
		c.lastK = target
		c.hasLast = true
		c.hasNext = true
		return c.cur, nil
	}
	res, err := calc.Calculate(ctx, nil, 0, target, opts)
	if err != nil {
		return nil, err
	}
	c.cur = res
	c.next = nil
	c.lastK = target
	c.hasLast = true
	c.hasNext = false
	return c.cur, nil
}

func maxIndexAndCheckBudget(indices []uint64, memLimitBytes uint64) (uint64, error) {
	var maxN uint64
	for _, n := range indices {
		if n > maxN {
			maxN = n
		}
	}
	if ok, est := CanCalculate(maxN, memLimitBytes); !ok {
		available := memLimitBytes
		if available == 0 || available > memory.AddressableHeapBytes {
			available = memory.AddressableHeapBytes
		}
		return 0, apperrors.MemoryError{
			Requested: est.TotalBytes,
			Available: available,
			Limit:     memLimitBytes,
		}
	}
	return maxN, nil
}

func isNextIndexNearby(indices []uint64, i int, target uint64) bool {
	return i+1 < len(indices) &&
		indices[i+1] > target &&
		indices[i+1]-target <= opportunisticAddMaxDelta &&
		target < math.MaxUint64
}

// ComputeIndices computes F(n) for each index in indices (preserving order and
// duplicates), reusing the calculator's stateCache and bigfft large-word pools
// across the batch, with opportunistic in-place additive advance whenever
// consecutive requested indices are close (delta <= opportunisticAddMaxDelta).
//
// The words slice passed to emit is valid only during the callback invocation.
func ComputeIndices(ctx context.Context, indices []uint64, calc Calculator, opts Options, emit func(n uint64, words []big.Word) error) error {
	if len(indices) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	maxN, err := maxIndexAndCheckBudget(indices, opts.MemoryLimitBytes)
	if err != nil {
		return err
	}

	if calc == nil {
		calc = MustNewCalculator(&FastDoublingCalculator{})
	}

	releaseLargeCap := reserveLargeWordCapForN(maxN)
	defer releaseLargeCap()

	var cursor indexCursor
	for i, target := range indices {
		if err := ctx.Err(); err != nil {
			return err
		}
		val, err := cursor.resolve(ctx, target, isNextIndexNearby(indices, i, target), calc, opts)
		if err != nil {
			return err
		}
		if emit != nil {
			if err := emit(target, val.Bits()); err != nil {
				return err
			}
		}
	}
	return nil
}

// ComputeRangePair streams both F(k) and L(k) for k in [start, end] inclusive
// using rolling in-place binary additions for both sequences.
func ComputeRangePair(ctx context.Context, start, end uint64, opts Options, emit func(n uint64, fibWords, lucasWords []big.Word) error) error {
	if start > end {
		return fmt.Errorf("invalid range: start (%d) > end (%d)", start, end)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	wordsNeeded, _, _ := acquireSizingForN(end)
	capWords := max(wordsNeeded+2, 4)
	rollingBytes := uint64(capWords) * 4 * uint64(bits.UintSize/8)
	if rollingBytes > memory.AddressableHeapBytes {
		return apperrors.MemoryError{Requested: rollingBytes, Available: memory.AddressableHeapBytes, Limit: opts.MemoryLimitBytes}
	}
	if opts.MemoryLimitBytes > 0 && rollingBytes > opts.MemoryLimitBytes {
		return apperrors.MemoryError{Requested: rollingBytes, Available: opts.MemoryLimitBytes, Limit: opts.MemoryLimitBytes}
	}

	fa := new(big.Int).SetBits(make([]big.Word, 0, capWords))
	fb := new(big.Int).SetBits(make([]big.Word, 0, capWords))
	la := new(big.Int).SetBits(make([]big.Word, 0, capWords))
	lb := new(big.Int).SetBits(make([]big.Word, 0, capWords))

	if start == 0 {
		fa.SetInt64(0)
		fb.SetInt64(1)
		la.SetInt64(2)
		lb.SetInt64(1)
	} else {
		f0, f1, err := CalculatePair(ctx, start, opts)
		if err != nil {
			return err
		}
		fa.Set(f0)
		fb.Set(f1)
		la.Lsh(f1, 1)
		la.Sub(la, f0)
		lb.Lsh(f0, 1)
		lb.Add(lb, f1)
	}

	for k := start; ; k++ {
		if (k-start)&rangeCtxCheckMask == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if emit != nil {
			if err := emit(k, fa.Bits(), la.Bits()); err != nil {
				return err
			}
		}
		if k == end {
			break
		}
		fa.Add(fa, fb)
		fa, fb = fb, fa
		la.Add(la, lb)
		la, lb = lb, la
	}
	return nil
}

// ComputeIndicesPair computes both F(n) and L(n) for each index in indices.
func ComputeIndicesPair(ctx context.Context, indices []uint64, calc Calculator, opts Options, emit func(n uint64, fibWords, lucasWords []big.Word) error) error {
	if len(indices) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	maxN, err := maxIndexAndCheckBudget(indices, opts.MemoryLimitBytes)
	if err != nil {
		return err
	}
	if calc == nil {
		calc = MustNewCalculator(&FastDoublingCalculator{})
	}
	releaseLargeCap := reserveLargeWordCapForN(maxN)
	defer releaseLargeCap()

	pairOpts := opts
	pairOpts.Sequence = SequencePair
	for _, target := range indices {
		if err := ctx.Err(); err != nil {
			return err
		}
		res, cErr := CalculateSequence(ctx, calc, nil, 0, target, pairOpts)
		if cErr != nil {
			return cErr
		}
		if emit != nil {
			if err := emit(target, res.Fib.Bits(), res.Lucas.Bits()); err != nil {
				return err
			}
		}
	}
	return nil
}
