// Package bigfft: 3-prime 64-bit NTT big-integer squaring and multiplication
// (Direct 3-transform mode and Compact 1-level Karatsuba mode) with atomic
// threshold control and parallel 2-pass Garner 192-bit CRT reconstruction.

package bigfft

import (
	"fmt"
	"math/big"
	"math/bits"
	"runtime"
	"runtime/debug"
	"sync/atomic"
)

const (
	// defaultNTTThresholdWords activates the 3-prime 64-bit 5-smooth NTT above
	// 192M words (~1.50 GiB product, ~F(17.7B)), preserving Fermat FFT on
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
func nttStoreR1Parallel(r1 *nttResidueBuf, src []uint64, outLen64 int) {
	nttParallelRun(outLen64, 1, 8, func(lo, hi int) {
		r1.storeU64Range(lo, hi, src)
	})
}

// nttGarnerStage1Parallel computes x2Out = ((r2 - r1 mod p2) * p1^-1) mod p2.
func nttGarnerStage1Parallel(x2Out []uint64, r1 *nttResidueBuf, r2 []uint64, outLen64 int) {
	nttParallelRun(outLen64, 2, 8, func(lo, hi int) {
		r1.garnerStage1Range(lo, hi, x2Out, r2)
	})
}

// nttGarnerCarryInPlace performs 2-pass parallel Garner 192-bit CRT + carry
// propagation in place into r1, returning an error if a non-zero carry escapes
// past outLen64 (which would indicate convolution overflow).
func nttGarnerCarryInPlace(r1 *nttResidueBuf, x2, r3 []uint64, outLen64 int) error {
	if outLen64 == 0 {
		return nil
	}
	numChunks := (outLen64 + nttGarnerChunkWords - 1) / nttGarnerChunkWords
	if numChunks <= 1 || maxFFTWorkers() <= 1 {
		cLo, cHi := r1.garnerCarryPass1Range(0, outLen64, x2, r3)
		if cLo != 0 || cHi != 0 {
			return fmt.Errorf("bigfft: NTT Garner carry overflow (lo=%d hi=%d)", cLo, cHi)
		}
		return nil
	}

	carryLo := make([]uint64, numChunks)
	carryHi := make([]uint64, numChunks)
	nttParallelRun(numChunks, nttGarnerChunkWords, 2, func(lo, hi int) {
		for c := lo; c < hi; c++ {
			start := c * nttGarnerChunkWords
			end := min(start+nttGarnerChunkWords, outLen64)
			carryLo[c], carryHi[c] = r1.garnerCarryPass1Range(start, end, x2, r3)
		}
	})

	runLo, runHi := carryLo[0], carryHi[0]
	for c := 1; c < numChunks; c++ {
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

// SqrNTTTo computes x*x using the 3-prime 64-bit 5-smooth 4-step NTT with a
// single length-N work buffer, L2-fused row squaring, and 2-pass in-place
// Garner 192-bit reconstruction. Reuses dst when its capacity suffices.
func SqrNTTTo(dst, x []big.Word) ([]big.Word, error) {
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

	// Prime 1 (Goldilocks).
	plan1 := newNTTPlan(n, r0, k, nttPrime1)
	nttColForwardStripMined(work, x, plan1)
	nttRowSqrFusedL2(work, plan1)
	nttColInverseStripMined(work, outLen64, plan1)
	nttStoreR1Parallel(&r1, work, outLen64)

	// Prime 2 (Solinas).
	plan2 := newNTTPlan(n, r0, k, nttPrime2)
	nttColForwardStripMined(work, x, plan2)
	nttRowSqrFusedL2(work, plan2)
	nttColInverseStripMined(work, outLen64, plan2)

	x2Buf := make([]uint64, outLen64)
	nttGarnerStage1Parallel(x2Buf, &r1, work, outLen64)

	// Prime 3 (Montgomery).
	plan3 := newNTTPlan(n, r0, k, nttPrime3)
	nttColForwardStripMined(work, x, plan3)
	nttRowSqrFusedL2(work, plan3)
	nttColInverseStripMined(work, outLen64, plan3)

	if err := nttGarnerCarryInPlace(&r1, x2Buf, work, outLen64); err != nil {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&work)
		return nil, err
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
	x = trim(x)
	y = trim(y)
	if len(x) == 0 || len(y) == 0 {
		invokeFree(freeX)
		invokeFree(freeY)
		return nil, nil
	}
	if compact {
		return mulNTTCompactTo(dst, x, y, freeX, freeY)
	}
	return mulNTTDirectTo(dst, x, y, freeX, freeY)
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

func mulNTTDirectTo(dst, x, y []big.Word, freeX, freeY func()) ([]big.Word, error) {
	outLen64 := nttU64Len(x) + nttU64Len(y)
	n, r0, k := next5Smooth(outLen64)
	if n == 0 {
		return nil, fmt.Errorf("bigfft.MulNTTFinalTo: product length %d exceeds 5-smooth NTT limit", outLen64)
	}

	buf1 := make([]uint64, n)
	buf2 := make([]uint64, n)

	// Prime 1 (Goldilocks).
	plan1 := newNTTPlan(n, r0, k, nttPrime1)
	nttColForwardStripMined(buf1, x, plan1)
	nttRowForwardL2(buf1, plan1)
	nttColForwardStripMined(buf2, y, plan1)
	nttRowFwdMulInvFusedL2(buf1, buf2, plan1)
	nttColInverseStripMined(buf1, outLen64, plan1)

	r1 := allocNTTResidueBuf(dst, outLen64)
	nttStoreR1Parallel(&r1, buf1, outLen64)

	// Prime 2 (Solinas): drop buf2 before allocating x2Buf to lower peak RAM.
	plan2 := newNTTPlan(n, r0, k, nttPrime2)
	nttColForwardStripMined(buf1, x, plan2)
	nttRowForwardL2(buf1, plan2)
	nttColForwardStripMined(buf2, y, plan2)
	nttRowFwdMulInvFusedL2(buf1, buf2, plan2)
	releaseSliceRef(&buf2)
	nttMaybeGC(outLen64)
	nttColInverseStripMined(buf1, outLen64, plan2)

	x2Buf := make([]uint64, outLen64)
	nttGarnerStage1Parallel(x2Buf, &r1, buf1, outLen64)

	// Prime 3 (Montgomery): release x right after its forward load, then
	// allocate buf2, release y right after its forward load, and drop buf2
	// immediately after fused mul+inverse before Garner.
	plan3 := newNTTPlan(n, r0, k, nttPrime3)
	nttColForwardStripMined(buf1, x, plan3)
	releaseSliceRef(&x)
	invokeFree(freeX)
	nttMaybeGC(outLen64)
	nttRowForwardL2(buf1, plan3)

	buf2 = make([]uint64, n)
	nttColForwardStripMined(buf2, y, plan3)
	releaseSliceRef(&y)
	invokeFree(freeY)
	nttRowFwdMulInvFusedL2(buf1, buf2, plan3)
	releaseSliceRef(&buf2)
	nttColInverseStripMined(buf1, outLen64, plan3)

	if err := nttGarnerCarryInPlace(&r1, x2Buf, buf1, outLen64); err != nil {
		releaseSliceRef(&x2Buf)
		releaseSliceRef(&buf1)
		return nil, err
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

func mulNTTCompactTo(dst, x, y []big.Word, freeX, freeY func()) ([]big.Word, error) {
	nx64 := nttU64Len(x)
	ny64 := nttU64Len(y)
	half64 := (max(nx64, ny64) + 1) / 2
	if half64 < nttCompactMinHalfU64 {
		return mulNTTDirectTo(dst, x, y, freeX, freeY)
	}

	x0, x1View := nttWordSplit(x, half64)
	y0, y1View := nttWordSplit(y, half64)
	if len(x1View) == 0 || len(y1View) == 0 {
		return mulNTTDirectTo(dst, x, y, freeX, freeY)
	}

	totalWords := len(x) + len(y)
	wordHalf := nttWordOffsetForU64(half64)
	outLen64 := nx64 + ny64

	// 1. z0 = x0 * y0 (half-size NTT).
	z0, err := mulNTTDirectTo(nil, x0, y0, nil, nil)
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
	nttMaybeGC(outLen64)

	// 3. z1 = sx * sy, releasing sx and sy early inside prime 3.
	z1, err := mulNTTDirectTo(nil, sx, sy, func() { sx = nil }, func() { sy = nil })
	if err != nil {
		return nil, err
	}
	sx, sy = nil, nil
	z1 = subWordSliceInPlace(z1, z0)

	// 4. z2 = x1 * y1, releasing x1 and y1 early inside prime 3.
	z2, err := mulNTTDirectTo(nil, x1, y1, func() { x1 = nil }, func() { y1 = nil })
	if err != nil {
		return nil, err
	}
	x1, y1 = nil, nil
	zMid := subWordSliceInPlace(z1, z2)

	return assembleKaratsuba(dst, z0, zMid, z2, wordHalf, totalWords), nil
}
