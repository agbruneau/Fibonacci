// Package bigfft: 3-prime 64-bit NTT big-integer squaring and multiplication
// (Direct 3-transform mode and Compact 1-level Karatsuba mode) with atomic
// threshold control and parallel 2-pass Garner 192-bit CRT reconstruction.

package bigfft

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"runtime"
	"runtime/debug"
	"sync/atomic"
)

const (
	// defaultNTTThresholdWords activates the 3-prime 64-bit 5-smooth NTT above
	// 192M words (~1.50 GiB product, ~F(18.56B)), preserving Fermat FFT on
	// 100K..10B while unlocking F(50B) and F(100B) inside 48 GiB RAM.
	defaultNTTThresholdWords = 192 << 20

	// nttGarnerChunkWords sizes each parallel Garner Pass-1 chunk.
	nttGarnerChunkWords = 65536

	// nttGCFreeThresholdWords gates explicit runtime.GC() calls when releasing
	// multi-megabyte intermediate buffers so small unit tests pay zero STW overhead.
	nttGCFreeThresholdWords = 1 << 20

	// nttOSFreeThresholdWords gates debug.FreeOSMemory() on multi-GiB products
	// (>= 512 MiB) so freed multi-GiB spans return to the OS before the next
	// large allocation without affecting unit tests or 0..10B calculations.
	nttOSFreeThresholdWords = 64 << 20

	// nttCompactMinHalfU64 is the minimum half-size (in 64-bit limbs) where
	// 1-level Karatsuba compact splitting is applied.
	nttCompactMinHalfU64 = 64
)

var nttThresholdWords atomic.Int64

func init() {
	nttThresholdWords.Store(int64(defaultNTTThresholdWords))
}

// DefaultNTTThresholdWords returns the default product size threshold (in
// machine big.Word units) at or above which multiplication and squaring route
// to the 3-prime 64-bit NTT. Used by cross-package checks to keep
// memory.NTTBudgetKneeBytes aligned with bigfft.
func DefaultNTTThresholdWords() int {
	return defaultNTTThresholdWords
}

// NTTThresholdWords returns the product size (in machine big.Word units) at or
// above which multiplication and squaring route to the 3-prime 64-bit NTT.
func NTTThresholdWords() int {
	return int(nttThresholdWords.Load())
}

// SetNTTThresholdWords updates the NTT activation threshold (in machine
// big.Word units) atomically. Primarily intended for tests, fuzzing, and
// microbenchmarks; restore the original value in t.Cleanup.
func SetNTTThresholdWords(words int) {
	nttThresholdWords.Store(int64(words))
}

// nttShouldActivate reports whether a product of wordLen machine words should
// be computed via the 3-prime 64-bit NTT engine.
func nttShouldActivate(wordLen int) bool {
	thresh := NTTThresholdWords()
	return thresh > 0 && wordLen >= thresh
}

// nttMaybeGC reclaims large noscan spans immediately when the operation handles
// multi-megabyte operands, and returns pages to the OS on giant products
// (>= 512 MiB) so subsequent multi-GiB allocations do not inflate VmHWM.
func nttMaybeGC(outLen64 int) {
	if outLen64 >= nttOSFreeThresholdWords {
		debug.FreeOSMemory()
		return
	}
	if outLen64 >= nttGCFreeThresholdWords {
		runtime.GC()
	}
}

// nttStoreR1Parallel copies prime-1 residues from src[:outLen64] into r1.
func nttStoreR1Parallel(r1 *nttResidueBuf, src []uint64, outLen64 int, cancel *atomic.Bool) {
	nttParallelRunCancel(outLen64, 1, 8, cancel, func(lo, hi int) {
		r1.storeU64Range(lo, hi, src)
	})
}

// nttGarnerStage1Parallel computes x2Out = ((r2 - r1 mod p2) * p1^-1) mod p2.
func nttGarnerStage1Parallel(x2Out []uint64, r1 *nttResidueBuf, r2 []uint64, outLen64 int, cancel *atomic.Bool) {
	nttParallelRunCancel(outLen64, 2, 8, cancel, func(lo, hi int) {
		r1.garnerStage1Range(lo, hi, x2Out, r2)
	})
}

// nttGarnerCarryInPlace performs 2-pass parallel Garner 192-bit CRT + carry
// propagation in place into r1, returning an error if canceled or if a non-zero
// carry escapes past outLen64 (which would indicate convolution overflow).
func nttGarnerCarryInPlace(r1 *nttResidueBuf, x2, r3 []uint64, outLen64 int, cancel *atomic.Bool) error {
	if outLen64 == 0 {
		return nil
	}
	if isCanceled(cancel) {
		return context.Canceled
	}
	numChunks := (outLen64 + nttGarnerChunkWords - 1) / nttGarnerChunkWords
	if numChunks <= 1 || maxFFTWorkers() <= 1 {
		cLo, cHi := r1.garnerCarryPass1Range(0, outLen64, x2, r3)
		if isCanceled(cancel) {
			return context.Canceled
		}
		if cLo != 0 || cHi != 0 {
			return fmt.Errorf("bigfft: NTT Garner carry overflow (lo=%d hi=%d)", cLo, cHi)
		}
		return nil
	}

	carryLo := make([]uint64, numChunks)
	carryHi := make([]uint64, numChunks)
	nttParallelRunCancel(numChunks, nttGarnerChunkWords, 2, cancel, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			start := c * nttGarnerChunkWords
			end := min(start+nttGarnerChunkWords, outLen64)
			carryLo[c], carryHi[c] = r1.garnerCarryPass1Range(start, end, x2, r3)
		}
	})
	if isCanceled(cancel) {
		return context.Canceled
	}

	runLo, runHi := carryLo[0], carryHi[0]
	for c := 1; c < numChunks; c++ {
		if c&15 == 0 && isCanceled(cancel) {
			return context.Canceled
		}
		start := c * nttGarnerChunkWords
		end := min(start+nttGarnerChunkWords, outLen64)
		remLo, remHi := r1.propagateCarryRange(start, end, runLo, runHi)
		var c1 uint64
		runLo, c1 = bits.Add64(remLo, carryLo[c], 0)
		runHi = remHi + carryHi[c] + c1
	}
	if runLo != 0 || runHi != 0 {
		return fmt.Errorf("bigfft: NTT Garner final carry overflow (lo=%d hi=%d)", runLo, runHi)
	}
	return nil
}

func nttCanceled(ctx context.Context, cancel *atomic.Bool) bool {
	if isCanceled(cancel) {
		return true
	}
	if ctx != nil && ctx.Err() != nil {
		if cancel != nil {
			cancel.Store(true)
		}
		return true
	}
	return false
}

func nttContextErr(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return context.Canceled
}

// SqrNTTTo computes x*x using the 3-prime 64-bit 5-smooth 4-step NTT with a
// single length-N work buffer, L2-fused row squaring, and 2-pass in-place
// Garner 192-bit reconstruction. Reuses dst when its capacity suffices.
func SqrNTTTo(dst, x []big.Word) ([]big.Word, error) {
	return SqrNTTToContext(context.Background(), dst, x)
}

func nttSqrPrimePass(ctx context.Context, work []uint64, x []big.Word, outLen64 int, plan *nttPlan, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttColForwardStripMined(work, x, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttRowSqrFusedL2(work, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttColInverseStripMined(work, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

// SqrNTTToContext computes x*x via the 3-prime 64-bit NTT while honoring ctx
// cancellation across prime passes and parallel work-stealing blocks.
func SqrNTTToContext(ctx context.Context, dst, x []big.Word) ([]big.Word, error) {
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	x = trim(x)
	if len(x) == 0 {
		return nil, nil
	}
	xLen64 := nttU64Len(x)
	outLen64 := 2 * xLen64
	n, r0, k := next5Smooth(outLen64)
	if n == 0 {
		return nil, fmt.Errorf("bigfft.SqrNTTTo: product length %d exceeds 5-smooth NTT limit", outLen64)
	}

	work := make([]uint64, n)
	r1 := allocNTTResidueBuf(dst, outLen64)
	var x2Buf []uint64
	abort := func() ([]big.Word, error) {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&work)
		return nil, nttContextErr(ctx)
	}

	// Prime 1 (Goldilocks).
	if !nttSqrPrimePass(ctx, work, x, outLen64, newNTTPlan(n, r0, k, nttPrime1), cancel) {
		return abort()
	}
	nttStoreR1Parallel(&r1, work, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return abort()
	}

	// Prime 2 (Solinas).
	if !nttSqrPrimePass(ctx, work, x, outLen64, newNTTPlan(n, r0, k, nttPrime2), cancel) {
		return abort()
	}

	x2Buf = make([]uint64, outLen64)
	nttGarnerStage1Parallel(x2Buf, &r1, work, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return abort()
	}

	// Prime 3 (Montgomery).
	if !nttSqrPrimePass(ctx, work, x, outLen64, newNTTPlan(n, r0, k, nttPrime3), cancel) {
		return abort()
	}

	if err := nttGarnerCarryInPlace(&r1, x2Buf, work, outLen64, cancel); err != nil {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&work)
		if nttCanceled(ctx, cancel) {
			return nil, nttContextErr(ctx)
		}
		return nil, err
	}
	if nttCanceled(ctx, cancel) {
		return abort()
	}
	releaseSliceRef(&x2Buf)
	releaseSliceRef(&work)
	nttMaybeGC(outLen64)
	return r1.finalizeWords(), nil
}

// MulNTTFinalTo computes x*y using the 3-prime 64-bit 5-smooth 4-step NTT.
//
// When compact is false (Direct mode), it runs 3 transforms per prime with
// early operand release (invoking freeX and freeY as soon as prime 3 loads x
// and y) and drops buf2 before in-place Garner reconstruction.
//
// When compact is true (Compact mode, selected when 0 < MemoryLimitBytes < 48 GiB),
// it applies 1-level Karatsuba at half-size N/2 to keep peak RAM <= 29.3 GiB
// at F(100B).
func MulNTTFinalTo(dst, x, y []big.Word, freeX, freeY func(), compact bool) ([]big.Word, error) {
	return MulNTTFinalToContext(context.Background(), dst, x, y, freeX, freeY, compact)
}

// MulNTTFinalToContext computes x*y via the 3-prime 64-bit NTT while honoring
// ctx cancellation across prime passes, parallel strips, and Karatsuba stages.
func MulNTTFinalToContext(ctx context.Context, dst, x, y []big.Word, freeX, freeY func(), compact bool) ([]big.Word, error) {
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	x = trim(x)
	y = trim(y)
	if len(x) == 0 || len(y) == 0 {
		invokeFree(freeX)
		invokeFree(freeY)
		return nil, nil
	}
	if compact {
		return mulNTTCompactTo(ctx, cancel, dst, x, y, freeX, freeY)
	}
	return mulNTTDirectTo(ctx, cancel, dst, x, y, freeX, freeY)
}

func invokeFree(fn func()) {
	if fn != nil {
		fn()
	}
}

// releaseSliceRef clears a slice header in place so multi-GiB backing arrays
// become unreachable immediately before the next large allocation or GC cycle.
func releaseSliceRef[T any](s *[]T) {
	*s = nil
}

func nttMulPrime1And2Pass(ctx context.Context, buf1 []uint64, buf2 *[]uint64, x, y []big.Word, outLen64 int, plan *nttPlan, dropBuf2 bool, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttColForwardStripMined(buf1, x, plan, cancel)
	nttRowForwardL2Cancel(buf1, plan, cancel)
	nttColForwardStripMined(*buf2, y, plan, cancel)
	nttRowFwdMulInvFusedL2(buf1, *buf2, plan, cancel)
	if dropBuf2 {
		releaseSliceRef(buf2)
		if !nttCanceled(ctx, cancel) {
			nttMaybeGC(outLen64)
		}
	}
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttColInverseStripMined(buf1, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

func nttMulPrime3Pass(ctx context.Context, buf1 []uint64, buf2 *[]uint64, x, y *[]big.Word, freeX, freeY func(), n, outLen64 int, plan *nttPlan, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttColForwardStripMined(buf1, *x, plan, cancel)
	releaseSliceRef(x)
	invokeFree(freeX)
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttMaybeGC(outLen64)
	nttRowForwardL2Cancel(buf1, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	*buf2 = make([]uint64, n)
	nttColForwardStripMined(*buf2, *y, plan, cancel)
	releaseSliceRef(y)
	invokeFree(freeY)
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttRowFwdMulInvFusedL2(buf1, *buf2, plan, cancel)
	releaseSliceRef(buf2)
	nttColInverseStripMined(buf1, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

func mulNTTDirectTo(ctx context.Context, cancel *atomic.Bool, dst, x, y []big.Word, freeX, freeY func()) ([]big.Word, error) {
	outLen64 := nttU64Len(x) + nttU64Len(y)
	n, r0, k := next5Smooth(outLen64)
	if n == 0 {
		return nil, fmt.Errorf("bigfft.MulNTTFinalTo: product length %d exceeds 5-smooth NTT limit", outLen64)
	}

	buf1 := make([]uint64, n)
	buf2 := make([]uint64, n)
	var x2Buf []uint64
	abort := func() ([]big.Word, error) {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&buf2)
		releaseSliceRef(&buf1)
		return nil, nttContextErr(ctx)
	}

	// Prime 1 (Goldilocks).
	if !nttMulPrime1And2Pass(ctx, buf1, &buf2, x, y, outLen64, newNTTPlan(n, r0, k, nttPrime1), false, cancel) {
		return abort()
	}
	r1 := allocNTTResidueBuf(dst, outLen64)
	nttStoreR1Parallel(&r1, buf1, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return abort()
	}

	// Prime 2 (Solinas): drop buf2 before allocating x2Buf to lower peak RAM.
	if !nttMulPrime1And2Pass(ctx, buf1, &buf2, x, y, outLen64, newNTTPlan(n, r0, k, nttPrime2), true, cancel) {
		return abort()
	}
	x2Buf = make([]uint64, outLen64)
	nttGarnerStage1Parallel(x2Buf, &r1, buf1, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return abort()
	}

	// Prime 3 (Montgomery): release x/y early right after their forward loads.
	if !nttMulPrime3Pass(ctx, buf1, &buf2, &x, &y, freeX, freeY, n, outLen64, newNTTPlan(n, r0, k, nttPrime3), cancel) {
		return abort()
	}

	if err := nttGarnerCarryInPlace(&r1, x2Buf, buf1, outLen64, cancel); err != nil {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&buf1)
		if nttCanceled(ctx, cancel) {
			return nil, nttContextErr(ctx)
		}
		return nil, err
	}
	if nttCanceled(ctx, cancel) {
		return abort()
	}
	releaseSliceRef(&x2Buf)
	releaseSliceRef(&buf1)
	nttMaybeGC(outLen64)
	return r1.finalizeWords(), nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Compact Mode: 1-level Karatsuba at half-size N/2 (peak <= 29.3 GiB @ 100B)
// ─────────────────────────────────────────────────────────────────────────────

func addWordSlices(a, b []big.Word) []big.Word {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a) == 0 {
		return nil
	}
	out := make([]big.Word, len(a)+1)
	var c big.Word
	if len(b) > 0 {
		c = addVV(out[:len(b)], a[:len(b)], b)
	}
	if len(a) > len(b) {
		c = addVW(out[len(b):len(a)], a[len(b):], c)
	}
	out[len(a)] = c
	return trim(out)
}

func subWordSliceInPlace(dst, sub []big.Word) []big.Word {
	if len(sub) == 0 {
		return trim(dst)
	}
	bw := subVV(dst[:len(sub)], dst[:len(sub)], sub)
	if bw != 0 && len(dst) > len(sub) {
		subVWInPlace(dst[len(sub):], bw)
	}
	return trim(dst)
}

func cloneWordSlice(src []big.Word) []big.Word {
	if len(src) == 0 {
		return nil
	}
	out := make([]big.Word, len(src))
	copy(out, src)
	return out
}

func assembleKaratsuba(dst, z0, zMid, z2 []big.Word, wordHalf, totalWords int) []big.Word {
	var out []big.Word
	if cap(dst) >= totalWords {
		out = dst[:totalWords]
		clear(out)
	} else {
		out = make([]big.Word, totalWords)
	}
	copy(out, z0)
	if len(z2) > 0 {
		copy(out[2*wordHalf:], z2)
	}
	if len(zMid) > 0 {
		if c := addVV(out[wordHalf:wordHalf+len(zMid)], out[wordHalf:wordHalf+len(zMid)], zMid); c != 0 {
			addVWInPlace(out[wordHalf+len(zMid):], c)
		}
	}
	return trim(out)
}

func mulNTTCompactTo(ctx context.Context, cancel *atomic.Bool, dst, x, y []big.Word, freeX, freeY func()) ([]big.Word, error) {
	nx64 := nttU64Len(x)
	ny64 := nttU64Len(y)
	half64 := (max(nx64, ny64) + 1) / 2
	if half64 < nttCompactMinHalfU64 {
		return mulNTTDirectTo(ctx, cancel, dst, x, y, freeX, freeY)
	}

	x0, x1View := nttWordSplit(x, half64)
	y0, y1View := nttWordSplit(y, half64)
	if len(x1View) == 0 || len(y1View) == 0 {
		return mulNTTDirectTo(ctx, cancel, dst, x, y, freeX, freeY)
	}

	totalWords := len(x) + len(y)
	wordHalf := nttWordOffsetForU64(half64)
	outLen64 := nx64 + ny64

	// 1. z0 = x0 * y0 (half-size NTT).
	z0, err := mulNTTDirectTo(ctx, cancel, nil, x0, y0, nil, nil)
	if err != nil {
		return nil, err
	}

	// 2. Build sx = x0 + x1, standalone x1, and free X immediately; same for Y.
	sx := addWordSlices(x0, x1View)
	x1 := cloneWordSlice(x1View)
	releaseSliceRef(&x0)
	releaseSliceRef(&x1View)
	releaseSliceRef(&x)
	invokeFree(freeX)

	sy := addWordSlices(y0, y1View)
	y1 := cloneWordSlice(y1View)
	releaseSliceRef(&y0)
	releaseSliceRef(&y1View)
	releaseSliceRef(&y)
	invokeFree(freeY)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}
	nttMaybeGC(outLen64)

	// 3. z1 = sx * sy, releasing sx and sy early inside prime 3.
	z1, err := mulNTTDirectTo(ctx, cancel, nil, sx, sy, func() { sx = nil }, func() { sy = nil })
	if err != nil {
		return nil, err
	}
	sx, sy = nil, nil
	z1 = subWordSliceInPlace(z1, z0)

	// 4. z2 = x1 * y1, releasing x1 and y1 early inside prime 3.
	z2, err := mulNTTDirectTo(ctx, cancel, nil, x1, y1, func() { x1 = nil }, func() { y1 = nil })
	if err != nil {
		return nil, err
	}
	x1, y1 = nil, nil
	zMid := subWordSliceInPlace(z1, z2)

	return assembleKaratsuba(dst, z0, zMid, z2, wordHalf, totalWords), nil
}
