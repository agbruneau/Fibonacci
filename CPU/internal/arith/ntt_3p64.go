package arith

import (
	"context"
	"fmt"
	"math/bits"
	"runtime"
	"runtime/debug"
	"sync/atomic"
)

const (
	nttGarnerChunkWords     = 65536
	nttPoolMaxLimbs         = largeWordMinExclusive // 16M limbs: poolable, 0 GC
	nttOSFreeThresholdLimbs = 64 << 20              // 64M limbs: FreeOSMemory()
	nttCompactMinHalfLimbs  = 64
)

func nttMaybeGC(outLen64 int) {
	if outLen64 >= nttOSFreeThresholdLimbs {
		debug.FreeOSMemory()
		return
	}
	if outLen64 > nttPoolMaxLimbs {
		runtime.GC()
	}
}

func nttCanceled(ctx context.Context, cancel *atomic.Bool) bool {
	if isCanceled(cancel) {
		return true
	}
	if ctx != nil && ctx != context.Background() && ctx.Done() != nil && ctx.Err() != nil {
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

func propagateCarryRange(r1 []uint64, cLo, cHi uint64) (outLo, outHi uint64) {
	for i, w := range r1 {
		if cLo == 0 && cHi == 0 {
			return 0, 0
		}
		sum, c := bits.Add64(w, cLo, 0)
		r1[i] = sum
		cLo, cHi = bits.Add64(cHi, 0, c)
	}
	return cLo, cHi
}

func (e *Engine) nttStoreR1Parallel(r1, src []uint64, outLen64 int, cancel *atomic.Bool) {
	if outLen64 <= nttGarnerChunkWords || e.Workers() <= 1 {
		copy(r1[:outLen64], src[:outLen64])
		return
	}
	e.runNTTJob(outLen64, 1, 8, nttJobDesc{
		kind: nttJobStoreR1,
		buf1: r1,
		src:  src,
	}, cancel)
}

func (e *Engine) nttGarnerStage1Parallel(x2Out, r1, r2 []uint64, outLen64 int, cancel *atomic.Bool) {
	if outLen64 <= nttGarnerChunkWords || e.Workers() <= 1 {
		e.garnerStage1(x2Out[:outLen64], r1[:outLen64], r2[:outLen64])
		return
	}
	e.runNTTJob(outLen64, 2, 8, nttJobDesc{
		kind: nttJobGarnerStage1,
		buf1: r1,
		buf2: x2Out,
		src:  r2,
	}, cancel)
}

func nttGarnerCarryPass1Range(e *Engine, r1, x2, r3, carryLo, carryHi []uint64, outLen64, lo, hi int) {
	for c := lo; c < hi; c++ {
		start := c * nttGarnerChunkWords
		end := min(start+nttGarnerChunkWords, outLen64)
		carryLo[c], carryHi[c] = e.garnerCarry1(r1[start:end], x2[start:end], r3[start:end], 0, 0)
	}
}

func (e *Engine) nttGarnerCarryInPlace(r1, x2, r3 []uint64, outLen64 int, cancel *atomic.Bool) error {
	if outLen64 == 0 {
		return nil
	}
	if isCanceled(cancel) {
		return context.Canceled
	}
	numChunks := (outLen64 + nttGarnerChunkWords - 1) / nttGarnerChunkWords
	if numChunks <= 1 || e.Workers() <= 1 {
		cLo, cHi := e.garnerCarry1(r1[:outLen64], x2[:outLen64], r3[:outLen64], 0, 0)
		if isCanceled(cancel) {
			return context.Canceled
		}
		if cLo != 0 || cHi != 0 {
			return fmt.Errorf("%w: NTT Garner carry overflow", ErrInvalidFFTParams)
		}
		return nil
	}

	cLoPtr, carryLo := e.pools.acquireWordSliceUnsafePtr(numChunks)
	defer e.pools.releaseWordSlicePtr(cLoPtr)
	cHiPtr, carryHi := e.pools.acquireWordSliceUnsafePtr(numChunks)
	defer e.pools.releaseWordSlicePtr(cHiPtr)

	e.runNTTJob(numChunks, nttGarnerChunkWords, 2, nttJobDesc{
		kind:    nttJobGarnerCarry1,
		buf1:    r1,
		buf2:    x2,
		src:     r3,
		carryLo: carryLo,
		carryHi: carryHi,
		outLen:  outLen64,
	}, cancel)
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
		remLo, remHi := propagateCarryRange(r1[start:end], runLo, runHi)
		var c1 uint64
		runLo, c1 = bits.Add64(remLo, carryLo[c], 0)
		runHi = remHi + carryHi[c] + c1
	}
	if runLo != 0 || runHi != 0 {
		return fmt.Errorf("%w: NTT Garner final carry overflow", ErrInvalidFFTParams)
	}
	return nil
}

func (e *Engine) acquireNTTBuf(n int) (ptr *[]uint64, buf []uint64) {
	if n <= nttPoolMaxLimbs {
		return e.pools.acquireWordSliceUnsafePtr(n)
	}
	buf = make([]uint64, n)
	return nil, buf
}

func (e *Engine) releaseNTTBuf(ptrPtr **[]uint64, buf *[]uint64) {
	if ptrPtr != nil && *ptrPtr != nil {
		e.pools.releaseWordSlicePtr(*ptrPtr)
		*ptrPtr = nil
	}
	if buf != nil {
		*buf = nil
	}
}

func (e *Engine) nttSqrPrimePass(ctx context.Context, work, x []uint64, outLen64 int, plan *nttPlan, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttColForwardStripMined(work, x, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttRowSqrFusedL2(work, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttColInverseStripMined(work, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

// SqrNTT computes dst = x * x via the 3-prime 64-bit 5-smooth 4-step NTT.
// freeX, if provided, is invoked at most once right after Prime 3 loads x.
func (e *Engine) SqrNTT(ctx context.Context, dst, x Nat, freeX func()) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	if len(x) == 0 {
		invokeFreeOnce(freeX)
		return dst[:0], nil
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()
	if aliases(dst, x) {
		dst = nil
	}
	outLen64 := 2 * len(x)
	tp, err := e.getNTTTriplePlan(outLen64)
	if err != nil {
		return nil, err
	}
	return e.sqrNTTWithPlan(ctx, cancel, dst, x, freeX, outLen64, tp)
}

func (e *Engine) sqrNTTWithPlan(ctx context.Context, cancel *atomic.Bool, dst, x Nat, freeX func(), outLen64 int, tp *nttTriplePlan) (Nat, error) {
	workPtr, work := e.acquireNTTBuf(tp.n)
	defer e.releaseNTTBuf(&workPtr, &work)

	var x2Ptr *[]uint64
	var x2Buf []uint64
	defer e.releaseNTTBuf(&x2Ptr, &x2Buf)

	r1 := ensureCap(dst, outLen64)[:outLen64]

	if !e.nttSqrPrimePass(ctx, work, x, outLen64, tp.plans[nttPrime1], cancel) {
		return nil, nttContextErr(ctx)
	}
	e.nttStoreR1Parallel(r1, work, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}

	if !e.nttSqrPrimePass(ctx, work, x, outLen64, tp.plans[nttPrime2], cancel) {
		return nil, nttContextErr(ctx)
	}
	x2Ptr, x2Buf = e.acquireNTTBuf(outLen64)
	e.nttGarnerStage1Parallel(x2Buf, r1, work, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}

	// Prime 3: release x + invoke freeX + nttMaybeGC right after column load.
	e.nttColForwardStripMined(work, x, tp.plans[nttPrime3], cancel)
	invokeFreeOnce(freeX)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}
	nttMaybeGC(outLen64)
	e.nttRowSqrFusedL2(work, tp.plans[nttPrime3], cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}
	e.nttColInverseStripMined(work, outLen64, tp.plans[nttPrime3], cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}

	if err := e.nttGarnerCarryInPlace(r1, x2Buf, work, outLen64, cancel); err != nil {
		if nttCanceled(ctx, cancel) {
			return nil, nttContextErr(ctx)
		}
		return nil, err
	}
	e.releaseNTTBuf(&x2Ptr, &x2Buf)
	e.releaseNTTBuf(&workPtr, &work)
	nttMaybeGC(outLen64)
	return Trim(r1), nil
}

// MulNTTFinal computes dst = x * y via the 3-prime 64-bit 5-smooth 4-step NTT.
// When compact is true, applies 1-level Karatsuba splitting at half-size N/2.
// freeX and freeY, if provided, are invoked at most once.
func (e *Engine) MulNTTFinal(ctx context.Context, dst, x, y Nat, freeX, freeY func(), compact bool) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	y = Trim(y)
	if len(x) == 0 || len(y) == 0 {
		invokeFreeOnce(freeX)
		invokeFreeOnce(freeY)
		return dst[:0], nil
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()
	if aliases(dst, x) || aliases(dst, y) {
		dst = nil
	}
	if compact {
		return e.mulNTTCompactTo(ctx, cancel, dst, x, y, freeX, freeY)
	}
	return e.mulNTTDirectTo(ctx, cancel, dst, x, y, freeX, freeY)
}

func (e *Engine) nttMulPrime1And2Pass(ctx context.Context, buf1 []uint64, buf2Ptr **[]uint64, buf2 *[]uint64, x, y []uint64, outLen64 int, plan *nttPlan, dropBuf2 bool, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttColForwardPairMined(buf1, *buf2, x, y, plan, cancel)
	e.nttRowFwdBothMulInvFusedL2(buf1, *buf2, plan, cancel)
	if dropBuf2 && outLen64 > nttPoolMaxLimbs {
		e.releaseNTTBuf(buf2Ptr, buf2)
		if !nttCanceled(ctx, cancel) {
			nttMaybeGC(outLen64)
		}
	}
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttColInverseStripMined(buf1, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

func (e *Engine) nttMulPrime3Pass(ctx context.Context, buf1 []uint64, buf2Ptr **[]uint64, buf2 *[]uint64, x, y *Nat, freeX, freeY func(), n, outLen64 int, plan *nttPlan, cancel *atomic.Bool) bool {
	if nttCanceled(ctx, cancel) {
		return false
	}
	if *buf2 != nil && outLen64 <= nttPoolMaxLimbs {
		e.nttColForwardPairMined(buf1, *buf2, *x, *y, plan, cancel)
		*x = nil
		*y = nil
		invokeFreeOnce(freeX)
		invokeFreeOnce(freeY)
		if nttCanceled(ctx, cancel) {
			return false
		}
		e.nttRowFwdBothMulInvFusedL2(buf1, *buf2, plan, cancel)
		e.nttColInverseStripMined(buf1, outLen64, plan, cancel)
		return !nttCanceled(ctx, cancel)
	}
	e.nttColForwardStripMined(buf1, *x, plan, cancel)
	*x = nil
	invokeFreeOnce(freeX)
	if nttCanceled(ctx, cancel) {
		return false
	}
	nttMaybeGC(outLen64)
	e.nttRowForwardL2Cancel(buf1, plan, cancel)
	if nttCanceled(ctx, cancel) {
		return false
	}
	if *buf2 == nil {
		*buf2Ptr, *buf2 = e.acquireNTTBuf(n)
	}
	e.nttColForwardStripMined(*buf2, *y, plan, cancel)
	*y = nil
	invokeFreeOnce(freeY)
	if nttCanceled(ctx, cancel) {
		return false
	}
	e.nttRowFwdMulInvFusedL2(buf1, *buf2, plan, cancel)
	if outLen64 > nttPoolMaxLimbs {
		e.releaseNTTBuf(buf2Ptr, buf2)
	}
	e.nttColInverseStripMined(buf1, outLen64, plan, cancel)
	return !nttCanceled(ctx, cancel)
}

func (e *Engine) mulNTTDirectTo(ctx context.Context, cancel *atomic.Bool, dst, x, y Nat, freeX, freeY func()) (Nat, error) {
	outLen64 := len(x) + len(y)
	tp, err := e.getNTTTriplePlan(outLen64)
	if err != nil {
		return nil, err
	}

	buf1Ptr, buf1 := e.acquireNTTBuf(tp.n)
	defer e.releaseNTTBuf(&buf1Ptr, &buf1)
	buf2Ptr, buf2 := e.acquireNTTBuf(tp.n)
	defer e.releaseNTTBuf(&buf2Ptr, &buf2)

	var x2Ptr *[]uint64
	var x2Buf []uint64
	defer e.releaseNTTBuf(&x2Ptr, &x2Buf)

	if !e.nttMulPrime1And2Pass(ctx, buf1, &buf2Ptr, &buf2, x, y, outLen64, tp.plans[nttPrime1], false, cancel) {
		return nil, nttContextErr(ctx)
	}
	r1 := ensureCap(dst, outLen64)[:outLen64]
	e.nttStoreR1Parallel(r1, buf1, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}

	if !e.nttMulPrime1And2Pass(ctx, buf1, &buf2Ptr, &buf2, x, y, outLen64, tp.plans[nttPrime2], true, cancel) {
		return nil, nttContextErr(ctx)
	}
	x2Ptr, x2Buf = e.acquireNTTBuf(outLen64)
	e.nttGarnerStage1Parallel(x2Buf, r1, buf1, outLen64, cancel)
	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}

	if !e.nttMulPrime3Pass(ctx, buf1, &buf2Ptr, &buf2, &x, &y, freeX, freeY, tp.n, outLen64, tp.plans[nttPrime3], cancel) {
		return nil, nttContextErr(ctx)
	}

	if err := e.nttGarnerCarryInPlace(r1, x2Buf, buf1, outLen64, cancel); err != nil {
		if nttCanceled(ctx, cancel) {
			return nil, nttContextErr(ctx)
		}
		return nil, err
	}
	e.releaseNTTBuf(&x2Ptr, &x2Buf)
	e.releaseNTTBuf(&buf2Ptr, &buf2)
	e.releaseNTTBuf(&buf1Ptr, &buf1)
	nttMaybeGC(outLen64)
	return Trim(r1), nil
}

func (e *Engine) addCompactHalves(a, b Nat) (ptr *[]uint64, buf []uint64, sum Nat) {
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(a) == 0 {
		return nil, nil, nil
	}
	ptr, buf = e.acquireNTTBuf(len(a) + 1)
	c := uint64(0)
	if len(b) > 0 {
		c = e.arithOps.addVV(buf[:len(b)], a[:len(b)], b)
	}
	if len(a) > len(b) {
		c = e.arithOps.addVW(buf[len(b):len(a)], a[len(b):], c)
	}
	buf[len(a)] = c
	return ptr, buf, Trim(Nat(buf[:len(a)+1]))
}

func (e *Engine) subNatInPlace(dst, sub Nat) Nat {
	if len(sub) == 0 {
		return Trim(dst)
	}
	bw := e.arithOps.subVV(dst[:len(sub)], dst[:len(sub)], sub)
	if bw != 0 && len(dst) > len(sub) {
		e.arithOps.subVW(dst[len(sub):], dst[len(sub):], bw)
	}
	return Trim(dst)
}

func (e *Engine) assembleNTTKaratsuba(dst, z0, zMid, z2 Nat, half, totalLimbs int) Nat {
	out := ensureCap(dst, totalLimbs)[:totalLimbs]
	clear(out)
	copy(out, z0)
	if len(z2) > 0 {
		copy(out[2*half:], z2)
	}
	if len(zMid) > 0 {
		if c := e.arithOps.addVV(out[half:half+len(zMid)], out[half:half+len(zMid)], zMid); c != 0 {
			e.arithOps.addVW(out[half+len(zMid):], out[half+len(zMid):], c)
		}
	}
	return Trim(out)
}

func (e *Engine) copyCompactHigh(view Nat) (ptr *[]uint64, buf []uint64, out Nat) {
	ptr, buf = e.acquireNTTBuf(len(view))
	copy(buf, view)
	return ptr, buf, Trim(Nat(buf[:len(view)]))
}

func (e *Engine) compactFreeFunc(totalLimbs int, ptr **[]uint64, buf *[]uint64, view *Nat) func() {
	if totalLimbs <= nttPoolMaxLimbs {
		return nil
	}
	return func() {
		e.releaseNTTBuf(ptr, buf)
		*view = nil
	}
}

func (e *Engine) mulNTTCompactTo(ctx context.Context, cancel *atomic.Bool, dst, x, y Nat, freeX, freeY func()) (Nat, error) {
	half := (max(len(x), len(y)) + 1) / 2
	if half < nttCompactMinHalfLimbs || len(x) <= half || len(y) <= half {
		return e.mulNTTDirectTo(ctx, cancel, dst, x, y, freeX, freeY)
	}

	x0, x1View := Trim(x[:half]), x[half:]
	y0, y1View := Trim(y[:half]), y[half:]
	totalLimbs := len(x) + len(y)

	z0Ptr, z0Buf := e.acquireNTTBuf(2 * half)
	defer e.releaseNTTBuf(&z0Ptr, &z0Buf)
	z0, err := e.mulNTTDirectTo(ctx, cancel, z0Buf, x0, y0, nil, nil)
	if err != nil {
		return nil, err
	}

	sxPtr, sxBuf, sx := e.addCompactHalves(x0, x1View)
	defer e.releaseNTTBuf(&sxPtr, &sxBuf)
	x1Ptr, x1Buf, x1 := e.copyCompactHigh(x1View)
	defer e.releaseNTTBuf(&x1Ptr, &x1Buf)
	invokeFreeOnce(freeX)

	syPtr, syBuf, sy := e.addCompactHalves(y0, y1View)
	defer e.releaseNTTBuf(&syPtr, &syBuf)
	y1Ptr, y1Buf, y1 := e.copyCompactHigh(y1View)
	defer e.releaseNTTBuf(&y1Ptr, &y1Buf)
	invokeFreeOnce(freeY)

	if nttCanceled(ctx, cancel) {
		return nil, nttContextErr(ctx)
	}
	nttMaybeGC(totalLimbs)

	freeSX := e.compactFreeFunc(totalLimbs, &sxPtr, &sxBuf, &sx)
	freeSY := e.compactFreeFunc(totalLimbs, &syPtr, &syBuf, &sy)
	freeX1 := e.compactFreeFunc(totalLimbs, &x1Ptr, &x1Buf, &x1)
	freeY1 := e.compactFreeFunc(totalLimbs, &y1Ptr, &y1Buf, &y1)

	z1Ptr, z1Buf := e.acquireNTTBuf(2*half + 2)
	defer e.releaseNTTBuf(&z1Ptr, &z1Buf)
	z1, err := e.mulNTTDirectTo(ctx, cancel, z1Buf, sx, sy, freeSX, freeSY)
	if err != nil {
		return nil, err
	}
	e.releaseNTTBuf(&sxPtr, &sxBuf)
	e.releaseNTTBuf(&syPtr, &syBuf)
	z1 = e.subNatInPlace(z1, z0)

	z2Ptr, z2Buf := e.acquireNTTBuf(len(x1) + len(y1))
	defer e.releaseNTTBuf(&z2Ptr, &z2Buf)
	z2, err := e.mulNTTDirectTo(ctx, cancel, z2Buf, x1, y1, freeX1, freeY1)
	if err != nil {
		return nil, err
	}
	e.releaseNTTBuf(&x1Ptr, &x1Buf)
	e.releaseNTTBuf(&y1Ptr, &y1Buf)
	zMid := e.subNatInPlace(z1, z2)
	return e.assembleNTTKaratsuba(dst, z0, zMid, z2, half, totalLimbs), nil
}
