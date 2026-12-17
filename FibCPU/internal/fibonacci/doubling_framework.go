// This file contains the common Fast Doubling framework used by multiple
// calculator implementations to eliminate code duplication.

package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
)

// DoublingFramework encapsulates the common Fast Doubling algorithm logic.
// It uses a DoublingStepExecutor to perform multiplications, allowing
// different strategies (adaptive, FFT-only, etc.) to be plugged in.
//
// The dynamic threshold manager and the CacheStrategy hook it drove were
// removed on 2026-09-23: measured neutral (ADR-0001, bench-dtm-2026-09.txt),
// they cost a branch per iteration for no result (ADR-0013 D1, EVAL-10).
type DoublingFramework struct {
	strategy DoublingStepExecutor
}

// NewDoublingFramework creates a new Fast Doubling framework with the given strategy.
//
// Parameters:
//   - strategy: The DoublingStepExecutor strategy to use.
//
// Returns:
//   - *DoublingFramework: A new framework instance.
func NewDoublingFramework(strategy DoublingStepExecutor) *DoublingFramework {
	return &DoublingFramework{strategy: strategy}
}

// parallel2Result bundles the WaitGroup and the worker error slot used by
// executeParallel2 so the call requires a single heap allocation while op2
// runs inline on the calling goroutine (PERF-08, PERF-09).
type parallel2Result struct {
	wg   sync.WaitGroup
	err1 error
}

// runParallel2Op is the per-goroutine worker body for executeParallel2.
func runParallel2Op(ctx context.Context, sem chan struct{}, r *parallel2Result, op func() error) {
	defer r.wg.Done()
	sem <- struct{}{}
	defer func() { <-sem }()
	if err := ctx.Err(); err != nil {
		r.err1 = fmt.Errorf("canceled before parallel operation: %w", err)
		return
	}
	r.err1 = op()
}

// executeParallel2 runs two disjoint operations concurrently bounded by the
// package task semaphore, returning the first error encountered (op1 before
// op2). op1 runs on one worker goroutine while op2 executes inline on the
// calling goroutine to halve goroutine dispatch overhead; any panic in op2 is
// deferred until r.wg.Wait() completes so op1 never races with an unwinding
// caller (PERF-08, PERF-09).
func executeParallel2(ctx context.Context, op1, op2 func() error) error {
	sem := getTaskSemaphore()
	r := &parallel2Result{}
	r.wg.Add(1)

	go runParallel2Op(ctx, sem, r, op1)

	var (
		err2  error
		rSync any
	)
	func() {
		defer func() { rSync = recover() }()
		if err := ctx.Err(); err != nil {
			err2 = fmt.Errorf("canceled before parallel operation: %w", err)
			return
		}
		err2 = op2()
	}()

	r.wg.Wait()
	if rSync != nil {
		panic(rSync)
	}
	if r.err1 != nil {
		return r.err1
	}
	return err2
}

// executeDoublingStepMultiplications performs the three multiplications required
// for a doubling step, either sequentially or in parallel based on the inParallel flag.
// This function encapsulates the parallelization logic to keep ExecuteDoublingLoop clean.
//
// It depends on the narrow Multiplier interface since it only calls Multiply and Square.
//
// Parameters:
//   - ctx: The context for cancellation checking between sequential multiplications.
//   - strategy: The Multiplier to use for Multiply/Square operations.
//   - s: The calculation state containing operands and temporaries.
//   - opts: Configuration options for the calculation.
//   - inParallel: Whether to execute multiplications in parallel.
//
// Returns:
//   - error: An error if any multiplication failed, with context about which operation failed.
func executeDoublingStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, opts Options, inParallel bool) error {
	if inParallel {
		// Each goroutine writes to a disjoint destination (T3, T1, T2)
		// and reads shared sources (FK, FK1) which are read-only here.
		return executeParallel3(ctx,
			func() error {
				var err error
				s.T3, err = strategy.Multiply(s.T3, s.FK, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel multiply FK * FK1 failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T1, err = strategy.Square(s.T1, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel square FK1 failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T2, err = strategy.Square(s.T2, s.FK, opts)
				if err != nil {
					return fmt.Errorf("parallel square FK failed: %w", err)
				}
				return nil
			},
		)
	}

	// Sequential execution with context checks between multiplications
	var err error
	s.T3, err = strategy.Multiply(s.T3, s.FK, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("multiply FK * FK1 failed: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("canceled after multiply: %w", err)
	}
	s.T1, err = strategy.Square(s.T1, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("square FK1 failed: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("canceled after square FK1: %w", err)
	}
	s.T2, err = strategy.Square(s.T2, s.FK, opts)
	if err != nil {
		return fmt.Errorf("square FK failed: %w", err)
	}
	return nil
}

// executeFinalDoublingStepMultiplications computes only F(n) on the final bit
// (i == 0) using the narrow Multiplier interface, storing the result in s.FK.
// Even n needs only 1 multiplication F(2k) = F(k)*(2*F(k+1)-F(k)); odd n needs
// only 2 squarings F(2k+1) = F(k+1)^2 + F(k)^2 (PERF-08).
func executeFinalDoublingStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, nOdd bool, opts Options, inParallel bool) error {
	if !nOdd {
		s.T1.Lsh(s.FK1, 1)
		s.T1.Sub(s.T1, s.FK)
		out, err := strategy.Multiply(new(big.Int), s.FK, s.T1, opts)
		if err != nil {
			return fmt.Errorf("final even multiply FK*(2*FK1-FK) failed: %w", err)
		}
		s.FK = out
		s.detachedResult = out
		return nil
	}

	if inParallel {
		err := executeParallel2(ctx,
			func() error {
				var sqrErr error
				s.T1, sqrErr = strategy.Square(s.T1, s.FK1, opts)
				if sqrErr != nil {
					return fmt.Errorf("parallel final square FK1 failed: %w", sqrErr)
				}
				return nil
			},
			func() error {
				var sqrErr error
				s.T2, sqrErr = strategy.Square(s.T2, s.FK, opts)
				if sqrErr != nil {
					return fmt.Errorf("parallel final square FK failed: %w", sqrErr)
				}
				return nil
			},
		)
		if err != nil {
			return err
		}
	} else {
		var err error
		s.T1, err = strategy.Square(s.T1, s.FK1, opts)
		if err != nil {
			return fmt.Errorf("final square FK1 failed: %w", err)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled after final square FK1: %w", ctxErr)
		}
		s.T2, err = strategy.Square(s.T2, s.FK, opts)
		if err != nil {
			return fmt.Errorf("final square FK failed: %w", err)
		}
	}

	out := new(big.Int).Add(s.T1, s.T2)
	s.FK = out
	s.detachedResult = out
	return nil
}

// advanceUint64Prefix consumes the leading MSB bits of n in pure uint64
// registers (fk, fk1) = (F(k), F(k+1)) while all intermediate products and
// post-step outputs stay strictly within uint64:
//   - On any interior bit (i > 0), requiring nextIdx <= MaxFibUint64-1 (92)
//     guarantees k <= 46 (and k <= 45 when bit == 1), so 2*fk1 - fk, fk^2,
//     fk1^2, F(2k) <= F(92), F(2k+1) <= F(93), and (for bit == 1) F(2k+2) <= F(92)
//     cannot overflow uint64.
//   - On the final bit (i == 0), F(n+1) is discarded, so nextIdx <= MaxFibUint64
//     (93) is safe: F(92) = F(46)*(2*F(47)-F(46)) and F(93) = F(46)^2 + F(47)^2
//     both fit in uint64 without computing F(94).
//
// Returns (fk, fk1, nextBit, done); when done is true, fk holds F(n) (PERF-08).
func advanceUint64Prefix(n uint64, numBits int) (fk, fk1 uint64, nextBit int, done bool) {
	fk, fk1 = 0, 1
	var k uint64
	for i := numBits - 1; i >= 0; i-- {
		bit := (n >> i) & 1
		nextIdx := (k << 1) | bit
		if i == 0 {
			if nextIdx > MaxFibUint64 {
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

// bigTwo is an immutable package-level constant used for the 2*(-1)^k term in
// modular Takahashi recurrences without per-step heap allocation (PERF-09).
var bigTwo = big.NewInt(2)

// addTwoInPlace adds 2 to non-negative z in place, stopping as soon as carry
// reaches 0 (O(1) amortized vs math/big's O(N) full-slice addVW scan) (PERF-07).
func addTwoInPlace(z *big.Int) {
	if z.Sign() < 0 {
		z.Add(z, bigTwo)
		return
	}
	words := z.Bits()
	if len(words) == 0 {
		z.SetUint64(2)
		return
	}
	sum, carry := bits.Add(uint(words[0]), 2, 0)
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

// subTwoInPlace subtracts 2 from z >= 2 in place, stopping as soon as borrow
// reaches 0 (O(1) amortized vs math/big's O(N) full-slice subVW scan) (PERF-07).
func subTwoInPlace(z *big.Int) {
	words := z.Bits()
	if z.Sign() <= 0 || (len(words) == 1 && words[0] < 2) {
		z.Sub(z, bigTwo)
		return
	}
	diff, borrow := bits.Sub(uint(words[0]), 2, 0)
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
		n := len(words)
		for n > 0 && words[n-1] == 0 {
			n--
		}
		z.SetBits(words[:n])
	}
}

// resizeWordBuf returns a slice of length n backed by z's existing slice when
// capacity suffices (preserving arena tenancy), or allocates a new slice.
func resizeWordBuf(z *big.Int, n int) []big.Word {
	b := z.Bits()
	if cap(b) >= n {
		return b[:n]
	}
	return make([]big.Word, n)
}

// trimWords strips trailing zero words while preserving backing capacity when
// the value is zero (returning w[:0] instead of nil).
func trimWords(w []big.Word) []big.Word {
	n := len(w)
	for n > 0 && w[n-1] == 0 {
		n--
	}
	return w[:n]
}

// addSignedCarry adds a small signed carry in [-3, 3] into (hi*2^W + lo).
func addSignedCarry(lo uint, hi, carry int) (outLo uint, outHi int) {
	if carry >= 0 {
		sum, c := bits.Add(lo, uint(carry), 0)
		return sum, hi + int(c)
	}
	diff, b := bits.Sub(lo, uint(-carry), 0)
	return diff, hi - int(b)
}

const (
	// parallelCombineThresholdWords gates 2-pass parallel word-level linear
	// combinations (takahashiCombine and final operand builders).
	parallelCombineThresholdWords = 65_536
	combineChunkWords             = 65_536
)

func tryAcquireTaskToken(sem chan struct{}) bool {
	select {
	case sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func runCombineChunksParallel(numChunks int, fn func(chunkIdx int)) {
	workers := runtime.GOMAXPROCS(0)
	if numChunks <= 1 || workers <= 1 {
		for c := range numChunks {
			fn(c)
		}
		return
	}
	sem := getTaskSemaphore()
	var next atomic.Int64
	next.Store(1)
	helpers := min(workers-1, numChunks-1)
	var wg sync.WaitGroup
	defer wg.Wait()
	for range helpers {
		if !tryAcquireTaskToken(sem) {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			for {
				c := int(next.Add(1) - 1)
				if c >= numChunks {
					return
				}
				fn(c)
			}
		}()
	}
	fn(0)
	for {
		c := int(next.Add(1) - 1)
		if c >= numChunks {
			break
		}
		fn(c)
	}
}

// propagateSignedCarry propagates a small signed carry across out[lo:hi],
// stopping as soon as carry/borrow clears, and returns any carry out of hi.
func propagateSignedCarry(out []big.Word, lo, hi, carry int) int {
	if carry > 0 {
		c := uint(carry)
		for i := lo; i < hi && c != 0; i++ {
			sum, cc := bits.Add(uint(out[i]), c, 0)
			out[i] = big.Word(sum)
			c = cc
		}
		return int(c)
	}
	if carry < 0 {
		b := uint(-carry)
		for i := lo; i < hi && b != 0; i++ {
			diff, bb := bits.Sub(uint(out[i]), b, 0)
			out[i] = big.Word(diff)
			b = bb
		}
		return -int(b)
	}
	return 0
}

func takahashiCombineOddRange(outA, outC, sa, sc []big.Word, lo, hi, carryA, carryC int) (outCarryA, outCarryC int) {
	for i := lo; i < hi; i++ {
		var a, b uint
		if i < len(sa) {
			a = uint(sa[i])
		}
		if i < len(sc) {
			b = uint(sc[i])
		}
		loA, hiA := addSignedCarry(a<<2, int(a>>(bits.UintSize-2)), carryA)
		loA, bwA := bits.Sub(loA, b, 0)
		outA[i] = big.Word(loA)
		carryA = hiA - int(bwA)

		lo3, c3 := bits.Add(a<<1, a, 0)
		hi3 := int(a>>(bits.UintSize-1)) + int(c3)
		loC, hiC := addSignedCarry(lo3, hi3, carryC)
		loC, bwC := bits.Sub(loC, b<<1, 0)
		outC[i] = big.Word(loC)
		carryC = hiC - int(b>>(bits.UintSize-1)) - int(bwC)
	}
	return carryA, carryC
}

// takahashiCombineOdd fuses F(2k+1) = 4*sa - sc + delta and
// F(2k) = 3*sa - 2*sc + delta into a single pass over (sa, sc) directly into
// (dstA, dstC) without touching s.T3 (PERF-07). Parallelized in 2 passes at
// >= parallelCombineThresholdWords words.
func takahashiCombineOdd(dstA, dstC *big.Int, sa, sc []big.Word, delta int) {
	n := max(len(sa), len(sc))
	outA := resizeWordBuf(dstA, n+1)
	outC := resizeWordBuf(dstC, n+1)
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		cA, cC := takahashiCombineOddRange(outA, outC, sa, sc, 0, n, delta, delta)
		outA[n] = big.Word(cA)
		outC[n] = big.Word(cC)
		dstA.SetBits(trimWords(outA))
		dstC.SetBits(trimWords(outC))
		return
	}

	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	chunkCA := make([]int, numChunks)
	chunkCC := make([]int, numChunks)
	runCombineChunksParallel(numChunks, func(c int) {
		lo := c * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		initCarry := 0
		if c == 0 {
			initCarry = delta
		}
		chunkCA[c], chunkCC[c] = takahashiCombineOddRange(outA, outC, sa, sc, lo, hi, initCarry, initCarry)
	})

	cA, cC := chunkCA[0], chunkCC[0]
	for c := 1; c < numChunks; c++ {
		lo := c * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		cA = chunkCA[c] + propagateSignedCarry(outA, lo, hi, cA)
		cC = chunkCC[c] + propagateSignedCarry(outC, lo, hi, cC)
	}
	outA[n] = big.Word(cA)
	outC[n] = big.Word(cC)
	dstA.SetBits(trimWords(outA))
	dstC.SetBits(trimWords(outC))
}

func takahashiCombineEvenRange(outA, outC, sa, sc []big.Word, lo, hi, carryA int, carryC uint) (outCarryA int, outCarryC uint) {
	for i := lo; i < hi; i++ {
		var a, b uint
		if i < len(sa) {
			a = uint(sa[i])
		}
		if i < len(sc) {
			b = uint(sc[i])
		}
		lo3, c3 := bits.Add(a<<1, a, 0)
		hi3 := int(a>>(bits.UintSize-1)) + int(c3)
		loA, hiA := addSignedCarry(lo3, hi3, carryA)
		loA, bwA := bits.Sub(loA, b<<1, 0)
		outA[i] = big.Word(loA)
		carryA = hiA - int(b>>(bits.UintSize-1)) - int(bwA)

		var sumC uint
		sumC, carryC = bits.Add(a, b, carryC)
		outC[i] = big.Word(sumC)
	}
	return carryA, carryC
}

// takahashiCombineEven fuses F(2k) = 3*sa - 2*sc + delta and
// F(2k-1) = sa + sc into a single pass over (sa, sc) directly into
// (dstA, dstC) without touching s.T3 (PERF-07). Parallelized in 2 passes at
// >= parallelCombineThresholdWords words.
func takahashiCombineEven(dstA, dstC *big.Int, sa, sc []big.Word, delta int) {
	n := max(len(sa), len(sc))
	outA := resizeWordBuf(dstA, n+1)
	outC := resizeWordBuf(dstC, n+1)
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		cA, cC := takahashiCombineEvenRange(outA, outC, sa, sc, 0, n, delta, 0)
		outA[n] = big.Word(cA)
		outC[n] = big.Word(cC)
		dstA.SetBits(trimWords(outA))
		dstC.SetBits(trimWords(outC))
		return
	}

	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	chunkCA := make([]int, numChunks)
	chunkCC := make([]uint, numChunks)
	runCombineChunksParallel(numChunks, func(c int) {
		lo := c * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		initCarry := 0
		if c == 0 {
			initCarry = delta
		}
		chunkCA[c], chunkCC[c] = takahashiCombineEvenRange(outA, outC, sa, sc, lo, hi, initCarry, 0)
	})

	cA := chunkCA[0]
	cC := int(chunkCC[0])
	for c := 1; c < numChunks; c++ {
		lo := c * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		cA = chunkCA[c] + propagateSignedCarry(outA, lo, hi, cA)
		cC = int(chunkCC[c]) + propagateSignedCarry(outC, lo, hi, cC)
	}
	outA[n] = big.Word(cA)
	outC[n] = big.Word(cC)
	dstA.SetBits(trimWords(outA))
	dstC.SetBits(trimWords(outC))
}

func buildFinalEvenRange(out, a, c []big.Word, lo, hi int) uint {
	var carry uint
	for i := lo; i < hi; i++ {
		var av, cv uint
		if i < len(a) {
			av = uint(a[i])
		}
		if i < len(c) {
			cv = uint(c[i])
		}
		sum1, c1 := bits.Add(av, cv<<1, 0)
		sum2, c2 := bits.Add(sum1, carry, 0)
		out[i] = big.Word(sum2)
		carry = (cv >> (bits.UintSize - 1)) + c1 + c2
	}
	return carry
}

func fillFinalEvenOperand(out, a, c []big.Word, n int) []big.Word {
	if n == 0 {
		return out[:0]
	}
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		out[n] = big.Word(buildFinalEvenRange(out, a, c, 0, n))
		return trimWords(out)
	}
	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	carries := make([]uint, numChunks)
	runCombineChunksParallel(numChunks, func(chunk int) {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		carries[chunk] = buildFinalEvenRange(out, a, c, lo, hi)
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

// buildFinalEvenOperand computes a + 2*c in a standalone slice (outside any
// CalculationArena) using a fused 1-pass parallel word loop.
func buildFinalEvenOperand(a, c []big.Word) []big.Word {
	n := max(len(a), len(c))
	if n == 0 {
		return nil
	}
	out := make([]big.Word, n+1)
	return fillFinalEvenOperand(out, a, c, n)
}

func buildFinalEvenOperandInto(dst *big.Int, a, c []big.Word) {
	n := max(len(a), len(c))
	out := resizeWordBuf(dst, n+1)
	dst.SetBits(fillFinalEvenOperand(out, a, c, n))
}

func buildFinalOddRange(xOut, yOut, a, c []big.Word, lo, hi int) (outCarryX int, outCarryY uint) {
	carryX := 0
	var carryY uint
	for i := lo; i < hi; i++ {
		var av, cv uint
		if i < len(a) {
			av = uint(a[i])
		}
		if i < len(c) {
			cv = uint(c[i])
		}
		a2Lo := av << 1
		a2Hi := int(av >> (bits.UintSize - 1))

		loX, hiX := addSignedCarry(a2Lo, a2Hi, carryX)
		loX, bwX := bits.Sub(loX, cv, 0)
		xOut[i] = big.Word(loX)
		carryX = hiX - int(bwX)

		sum1, c1 := bits.Add(a2Lo, cv, 0)
		sum2, c2 := bits.Add(sum1, carryY, 0)
		yOut[i] = big.Word(sum2)
		carryY = uint(a2Hi) + c1 + c2
	}
	return carryX, carryY
}

func fillFinalOddOperands(xOut, yOut, a, c []big.Word, n int) (x, y []big.Word) {
	if n == 0 {
		return xOut[:0], yOut[:0]
	}
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		cX, cY := buildFinalOddRange(xOut, yOut, a, c, 0, n)
		xOut[n] = big.Word(cX)
		yOut[n] = big.Word(cY)
		return trimWords(xOut), trimWords(yOut)
	}
	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	chunkCX := make([]int, numChunks)
	chunkCY := make([]uint, numChunks)
	runCombineChunksParallel(numChunks, func(chunk int) {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		chunkCX[chunk], chunkCY[chunk] = buildFinalOddRange(xOut, yOut, a, c, lo, hi)
	})
	cX := chunkCX[0]
	cY := int(chunkCY[0])
	for chunk := 1; chunk < numChunks; chunk++ {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		cX = chunkCX[chunk] + propagateSignedCarry(xOut, lo, hi, cX)
		cY = int(chunkCY[chunk]) + propagateSignedCarry(yOut, lo, hi, cY)
	}
	xOut[n] = big.Word(cX)
	yOut[n] = big.Word(cY)
	return trimWords(xOut), trimWords(yOut)
}

// buildFinalOddOperands computes (2*a - c, 2*a + c) simultaneously in two
// standalone slices (outside any CalculationArena) in one parallel pass.
func buildFinalOddOperands(a, c []big.Word) (x, y []big.Word) {
	n := max(len(a), len(c))
	if n == 0 {
		return nil, nil
	}
	xOut := make([]big.Word, n+1)
	yOut := make([]big.Word, n+1)
	return fillFinalOddOperands(xOut, yOut, a, c, n)
}

func buildFinalOddOperandsInto(dstX, dstY *big.Int, a, c []big.Word) {
	n := max(len(a), len(c))
	xOut := resizeWordBuf(dstX, n+1)
	yOut := resizeWordBuf(dstY, n+1)
	x, y := fillFinalOddOperands(xOut, yOut, a, c, n)
	dstX.SetBits(x)
	dstY.SetBits(y)
}

// cloneWordsParallel copies src into a standalone heap slice so callers can
// drop CalculationArena before a giant final NTT multiplication.
func cloneWordsParallel(src []big.Word) []big.Word {
	n := len(src)
	if n == 0 {
		return nil
	}
	dst := make([]big.Word, n)
	if n < parallelCombineThresholdWords || runtime.GOMAXPROCS(0) <= 1 {
		copy(dst, src)
		return dst
	}
	numChunks := (n + combineChunkWords - 1) / combineChunkWords
	runCombineChunksParallel(numChunks, func(chunk int) {
		lo := chunk * combineChunkWords
		hi := min(lo+combineChunkWords, n)
		copy(dst[lo:hi], src[lo:hi])
	})
	return dst
}

// takahashiCombine computes the next (s.FK, s.FK1) pair directly from
// (s.T1, s.T2) = (a^2, c^2) in one word-level pass, replacing 5 full-slice
// math/big passes (3.25x less memory bandwidth on large operands) (PERF-07).
func takahashiCombine(s *CalculationState, bitSet, signMinus bool) {
	delta := 2
	if signMinus {
		delta = -2
	}
	sa := s.T1.Bits()
	sc := s.T2.Bits()
	if bitSet {
		takahashiCombineOdd(s.FK, s.FK1, sa, sc, delta)
		return
	}
	takahashiCombineEven(s.FK, s.FK1, sa, sc, delta)
}

// executeTakahashiStepMultiplications computes the two squarings T1 = a^2 and
// T2 = c^2 required by an interior Takahashi doubling step (PERF-09).
func executeTakahashiStepMultiplications(ctx context.Context, strategy Multiplier, s *CalculationState, opts Options, inParallel bool) error {
	if inParallel {
		return executeParallel2(ctx,
			func() error {
				var err error
				s.T1, err = strategy.Square(s.T1, s.FK, opts)
				if err != nil {
					return fmt.Errorf("parallel Takahashi square a failed: %w", err)
				}
				return nil
			},
			func() error {
				var err error
				s.T2, err = strategy.Square(s.T2, s.FK1, opts)
				if err != nil {
					return fmt.Errorf("parallel Takahashi square c failed: %w", err)
				}
				return nil
			},
		)
	}

	var err error
	s.T1, err = strategy.Square(s.T1, s.FK, opts)
	if err != nil {
		return fmt.Errorf("takahashi square a failed: %w", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled after takahashi square a: %w", ctxErr)
	}
	s.T2, err = strategy.Square(s.T2, s.FK1, opts)
	if err != nil {
		return fmt.Errorf("takahashi square c failed: %w", err)
	}
	return nil
}

// executeTakahashiFinalStepMultiplications computes F(n) on the final bit
// (i == 0) using a single multiplication for both parities and stores F(n) in
// s.FK (PERF-09):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func executeTakahashiFinalStepMultiplications(strategy Multiplier, s *CalculationState, nOdd, signMinus bool, opts Options) error {
	if !nOdd {
		s.T1.Lsh(s.FK1, 1)
		s.T1.Add(s.T1, s.FK)
		out, err := strategy.Multiply(new(big.Int), s.FK, s.T1, opts)
		if err != nil {
			return fmt.Errorf("final Takahashi even multiply a*(a+2*c) failed: %w", err)
		}
		s.FK = out
		s.detachedResult = out
		return nil
	}

	s.T1.Lsh(s.FK, 1)
	s.T2.Sub(s.T1, s.FK1) // 2*a - c
	s.T1.Add(s.T1, s.FK1) // 2*a + c
	out, err := strategy.Multiply(new(big.Int), s.T2, s.T1, opts)
	if err != nil {
		return fmt.Errorf("final Takahashi odd multiply (2*a-c)*(2*a+c) failed: %w", err)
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

// executeDoublingLoopTakahashi runs the Fast Doubling loop with Takahashi's
// 2-squaring invariant (a, c) = (F(k), F(k-1)) in (s.FK, s.FK1), tracking
// (-1)^k via signMinus = (k & 1 == 1). Adopted across both sub-FFT and FFT
// regimes under ADR-0015 D2 verdict (a) after the ABBA duel in
// docs/audits/bench-takahashi-2026-12.txt measured -15.93% to -24.03%
// multi-core and -16.24% to -26.85% single-core with zero sub-FFT regression
// (REQ-PERF-02, PERF-09).
func executeDoublingLoopTakahashi(
	ctx context.Context,
	reporter progress.ProgressCallback,
	n uint64,
	numBits int,
	currentOpts Options,
	s *CalculationState,
	useParallel bool,
	ts takahashiStepExecutor,
) (*big.Int, error) {
	lastReportedProgress := -1.0

	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		s.FK.SetUint64(fkU64)
		progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
		return s.FK, nil
	}

	// Convert prefix output (F(k), F(k+1)) into (a, c) = (F(k), F(k-1)) via
	// F(k-1) = F(k+1) - F(k). Because done is false only for n >= 94, k >= 46
	// always holds so fk1U64 >= fkU64.
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		fkBitLen := s.FK.BitLen()
		fk1BitLen := s.FK1.BitLen()
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, fkBitLen, fk1BitLen)

		if i == 0 {
			if err := ts.executeTakahashiFinalStep(ctx, s, n&1 == 1, signMinus, currentOpts, shouldParallel); err != nil {
				return nil, fmt.Errorf("final doubling step failed: %w", err)
			}
			progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
			break
		}

		// Compute T1 = a^2 (sa) and T2 = c^2 (sc) using 2 squarings only.
		if err := ts.executeTakahashiStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return nil, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		// Single-pass fused linear combination directly into (s.FK, s.FK1),
		// preserving arena tenancy with zero allocations (PERF-07).
		bitSet := (n>>i)&1 == 1
		takahashiCombine(s, bitSet, signMinus)
		signMinus = bitSet

		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}
	return s.FK, nil
}

// ExecuteDoublingLoop executes the Fast Doubling algorithm loop.
// This is the core computation logic shared by FastDoublingCalculator and
// FFTBasedCalculator.
//
// The algorithm iterates over the bits of n from most significant to least
// significant, consuming the leading bits in uint64 registers while values fit
// in 64 bits, then performing big.Int doubling steps via Takahashi's 2-squaring
// recurrence (adopted under ADR-0015 D2 — see docs/audits/bench-takahashi-2026-12.txt,
// REQ-PERF-02, PERF-09), and finally specializing the last bit (i == 0) to
// compute only F(n) in 1 multiplication (PERF-08, PERF-09).
// Custom DoublingStepExecutor implementations that do not implement the
// internal Takahashi extension fall back cleanly to the 3-product loop.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//   - s: The calculation state (must be initialized with FK=0, FK1=1).
//   - useParallel: Whether to use parallelization when beneficial.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number F(n).
//   - error: An error if one occurred (e.g., context cancellation).
func (f *DoublingFramework) ExecuteDoublingLoop(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options, s *CalculationState, useParallel bool) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("fast doubling calculation canceled before start: %w", err)
	}

	numBits := bits.Len64(n)
	if numBits == 0 {
		return s.FK, nil
	}

	// Scope bigfft's 64-bit large-word recycler hint to this calculation so
	// F(1B)..F(10B) reuse 3-4 demand-paged buffers across doubling steps with
	// zero leak into subsequent smaller calculations (PERF-01, PERF-02).
	releaseLargeCap := reserveLargeWordCapForN(n)
	defer releaseLargeCap()

	// Normalize options to ensure consistent default threshold handling
	currentOpts := normalizeOptions(opts)

	// Takahashi 2-squaring recurrence adopted across all regimes per ADR-0015 D2
	// verdict (a) (docs/audits/bench-takahashi-2026-12.txt, REQ-PERF-02, PERF-09).
	if ts, ok := f.strategy.(takahashiStepExecutor); ok {
		return executeDoublingLoopTakahashi(ctx, reporter, n, numBits, currentOpts, s, useParallel, ts)
	}

	lastReportedProgress := -1.0

	// Consume the leading MSB bits in pure uint64 registers while all values
	// fit in 64 bits, avoiding 6-7 big.Int/FFT iterations and per-step BitLen
	// and strategy dispatch overhead (PERF-08).
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		s.FK.SetUint64(fkU64)
		progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
		return s.FK, nil
	}
	s.FK.SetUint64(fkU64)
	s.FK1.SetUint64(fk1U64)

	for i := startBit; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("fast doubling calculation canceled at bit %d/%d: %w", i, numBits-1, err)
		}

		// Doubling Step — cache bit lengths once (BitLen() walks the rep).
		fkBitLen := s.FK.BitLen()
		fk1BitLen := s.FK1.BitLen()
		shouldParallel := useParallel && shouldParallelizeMultiplicationCached(currentOpts, fkBitLen, fk1BitLen)

		// On the final bit (i == 0), F(n+1) is discarded: specialize to 1
		// multiplication (even n) or 2 squarings (odd n) (PERF-08).
		if i == 0 {
			if err := f.strategy.ExecuteFinalStep(ctx, s, n&1 == 1, currentOpts, shouldParallel); err != nil {
				return nil, fmt.Errorf("final doubling step failed: %w", err)
			}
			progress.ReportStepProgress(reporter, &lastReportedProgress, 0, numBits)
			break
		}

		// Execute the three multiplications: T3 = FK·FK1, T2 = FK², T1 = FK1².
		if err := f.strategy.ExecuteStep(ctx, s, currentOpts, shouldParallel); err != nil {
			return nil, fmt.Errorf("doubling step failed at bit %d/%d: %w", i, numBits-1, err)
		}

		// Post-multiply: F(2k) = 2·T3 - T2, F(2k+1) = T1 + T2.
		s.T3.Lsh(s.T3, 1)
		s.T3.Sub(s.T3, s.T2)
		s.T1.Add(s.T1, s.T2)

		// Rotate pointers so FK/FK1 hold F(2k)/F(2k+1) and the rest become temps.
		s.FK, s.FK1, s.T2, s.T3, s.T1 = s.T3, s.T1, s.FK, s.FK1, s.T2

		// Addition Step: if bit i of n is set, advance one extra index.
		// i is a bit index in [0, bits.Len64(n)-1] ⊂ [0, 63]; Go accepts a
		// signed shift count, so no uint conversion is needed.
		if (n>>i)&1 == 1 {
			s.T1.Add(s.FK, s.FK1)
			s.FK, s.FK1, s.T1 = s.FK1, s.T1, s.FK
		}

		// Harmonized reporting via common utility function
		progress.ReportStepProgress(reporter, &lastReportedProgress, i, numBits)
	}
	// P1-04 / PERF-02: do NOT "steal" an arena-aliased s.FK slot here.
	// Interior slots alias s.arena's backing buffer, which the next
	// AcquireStateForN resets and overwrites. Built-in strategies instead
	// write the final-step F(n) into a freshly heap-allocated
	// s.detachedResult (also assigned to s.FK), which ReleaseStateWithResult
	// and releaseStateWithResult hand off zero-copy; any arena-aliased result
	// (e.g. small-n uint64 prefix or custom strategy) is still deep-copied
	// out of the arena at release time.
	return s.FK, nil
}
