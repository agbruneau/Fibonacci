// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), file fermat.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the fermat type (arithmetic modulo 2^n+1) and its
// norm, Shift, ShiftHalf, Add, Sub and reduce steps.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): native []uint64 representation without math/big,
// Engine-scoped pools and Tier 1 fallback, int shift counts, error-returning
// recursive negacyclic FFT, and cancellation propagation.

package arith

import (
	"context"
	"math"
	"math/bits"
	"sync/atomic"
)

// fermat represents a number modulo 2^(w*64) + 1 as a slice of length w+1.
// The last limb is zero or one after normalization.
type fermat []uint64

func addVWInPlace(z []uint64, c uint64) uint64 {
	for i := range z {
		var cc uint64
		z[i], cc = bits.Add64(z[i], c, 0)
		if cc == 0 {
			return 0
		}
		c = cc
	}
	return c
}

func subVWInPlace(z []uint64, b uint64) {
	for i := range z {
		var bb uint64
		z[i], bb = bits.Sub64(z[i], b, 0)
		if bb == 0 {
			return
		}
		b = bb
	}
}

func (z fermat) norm() {
	n := len(z) - 1
	c := z[n]
	if c == 0 {
		return
	}
	if z[0] >= c {
		z[n] = 0
		z[0] -= c
		return
	}
	subVWInPlace(z, c)
	if c > 1 {
		z[n] -= c - 1
	}
	if z[n] == 1 {
		z[n] = 0
		return
	}
	addVWInPlace(z, 1)
}

func (z fermat) divByPow2(s int) {
	if s <= 0 {
		z.norm()
		return
	}
	n := len(z) - 1
	rem := shrVU(z, z, s)
	if rem != 0 {
		d, borrow := bits.Sub64(z[n-1], rem, 0)
		z[n-1] = d
		if borrow != 0 {
			switch {
			case z[n] > 0:
				z[n]--
			case z[0] < ^uint64(0):
				z[0]++
			default:
				addVWInPlace(z, 1)
			}
		}
	}
	z.norm()
}

func (z fermat) Shift(x fermat, k int) {
	if len(z) != len(x) {
		panic("len(z) != len(x) in Shift")
	}
	n := len(x) - 1
	half := int64(n) * int64(limbBits)
	period := 2 * half
	k64 := int64(k) % period
	if k64 < 0 {
		k64 += period
	}
	if k64 == 0 {
		copy(z, x)
		z.norm()
		return
	}
	neg := false
	if k64 >= half {
		k64 -= half
		neg = true
	}

	kw := int(k64 / int64(limbBits))
	kb := int(k64 % int64(limbBits))

	if kw == 0 && !neg && x[n] == 0 {
		z[n] = shlVU(z[:n], x[:n], kb)
		z.norm()
		return
	}

	z[n] = 1
	if !neg {
		copy(z[kw:n], x[:n-kw])
		b := negVVRef(z[:kw], x[n-kw:n], 0)
		d, bw := bits.Sub64(z[kw], x[n], b)
		z[kw] = d
		if bw != 0 {
			if z[kw+1] > 0 {
				z[kw+1] -= bw
			} else {
				subVWInPlace(z[kw+1:], bw)
			}
		}
	} else {
		copy(z[:kw], x[n-kw:n])
		d, bw := bits.Sub64(x[n], x[0], 0)
		z[kw] = d
		b := negVVRef(z[kw+1:n], x[1:n-kw], bw)
		z[n] -= b
	}
	switch {
	case z[n] > 0:
		z[n]--
	case z[0] < ^uint64(0):
		z[0]++
	default:
		addVWInPlace(z, 1)
	}
	if kb > 0 {
		shlVU(z, z, kb)
	}
	z.norm()
}

func twistChunkWrapped(dst fermat, chunk Nat, n, kw, kb int) {
	split := n - kw
	hiLen := len(chunk) - split
	clear(dst[:kw])
	copy(dst[kw:n], chunk[:split])
	dst[n] = 1
	if b := subVV(dst[:hiLen], dst[:hiLen], chunk[split:]); b != 0 {
		subVWInPlace(dst[hiLen:], b)
	}
	switch {
	case dst[n] > 0:
		dst[n]--
	case dst[0] < ^uint64(0):
		dst[0]++
	default:
		addVWInPlace(dst, 1)
	}
	if kb > 0 {
		shlVU(dst, dst, kb)
	}
	dst.norm()
}

func twistChunkIntoFermat(dst fermat, chunk Nat, n, shift int, fallbackSrc fermat, pools *scratchPools) {
	if len(dst) != n+1 {
		panic("len(z) != len(x) in Shift")
	}
	if len(chunk) == 0 {
		clear(dst)
		return
	}
	half := int64(n) * int64(limbBits)
	period := 2 * half
	k64 := int64(shift) % period
	if k64 < 0 {
		k64 += period
	}
	if k64 == 0 {
		written := copy(dst, chunk)
		clear(dst[written:])
		dst.norm()
		return
	}
	if len(chunk) > n || k64 >= half {
		if fallbackSrc == nil {
			fp, tmp := pools.acquireFermatUnsafePtr(n + 1)
			defer pools.releaseFermatPtr(fp)
			fallbackSrc = tmp
		}
		written := copy(fallbackSrc, chunk)
		clear(fallbackSrc[written:])
		dst.Shift(fallbackSrc, shift)
		return
	}

	kw := int(k64 / int64(limbBits))
	kb := int(k64 % int64(limbBits))
	clen := len(chunk)

	if kw+clen > n {
		twistChunkWrapped(dst, chunk, n, kw, kb)
		return
	}

	clear(dst[:kw])
	if kb == 0 {
		copy(dst[kw:kw+clen], chunk)
		clear(dst[kw+clen:])
		return
	}
	carry := shlVU(dst[kw:kw+clen], chunk, kb)
	dst[kw+clen] = carry
	clear(dst[kw+clen+1:])
	if kw+clen == n && carry != 0 {
		dst.norm()
	}
}

func (z fermat) ShiftHalf(x fermat, k int, tmp fermat) {
	n := len(z) - 1
	if k&1 == 0 {
		z.Shift(x, k/2)
		return
	}
	u := (k - 1) >> 1
	a := u + (3*limbBits/4)*n
	b := u + (limbBits/4)*n
	z.Shift(x, a)
	tmp.Shift(x, b)
	z.Sub(z, tmp)
}

func (z fermat) Add(x, y fermat) fermat {
	if len(z) != len(x) {
		panic("Add: len(z) != len(x)")
	}
	if len(z) != len(y) {
		panic("Add: len(z) != len(y)")
	}
	addVV(z, x, y)
	z.norm()
	return z
}

func (z fermat) Sub(x, y fermat) fermat {
	if len(z) != len(x) {
		panic("fermat.Sub: len(z) != len(x)")
	}
	if len(z) != len(y) {
		panic("fermat.Sub: len(z) != len(y)")
	}
	n := len(y) - 1
	b := subVV(z[:n], x[:n], y[:n])
	b += y[n]
	z[n] = x[n]
	if z[0] <= ^uint64(0)-b {
		z[0] += b
	} else {
		addVWInPlace(z, b)
	}
	z.norm()
	return z
}

func fermatAddSub(sumDst, diffDst, x, y fermat, ops *arithKernelTable) {
	if len(sumDst) != len(x) || len(diffDst) != len(x) || len(x) != len(y) {
		panic("fermatAddSub: mismatched operand lengths")
	}
	n := len(x) - 1
	xn := x[n]
	yn := y[n]
	c, b := ops.addSubVV(sumDst[:n], diffDst[:n], x[:n], y[:n])

	sumDst[n] = xn + yn + c
	sumDst.norm()

	b += yn
	diffDst[n] = xn
	if diffDst[0] <= ^uint64(0)-b {
		diffDst[0] += b
	} else {
		addVWInPlace(diffDst, b)
	}
	diffDst.norm()
}

func reduceTo(dst, src fermat, n int, who string) {
	if len(src) > 2*n+1 {
		panic("len(z) > 2n+1")
	}
	dst = dst[:n+1]
	if len(src) <= n {
		copy(dst, src)
		clear(dst[len(src):])
		return
	}
	var top uint64
	if len(src) > 2*n {
		top = src[2*n]
	}
	var c2 uint64
	if len(src) >= 2*n {
		c2 = subVV(dst[:n], src[:n], src[n:2*n])
	} else {
		m := len(src) - n
		c2 = subVV(dst[:m], src[:m], src[n:])
		c2 = subVW(dst[m:n], src[m:n], c2)
	}
	var c1 uint64
	if top != 0 {
		c1 = addVWInPlace(dst[:n], top)
	}
	dst[n] = c1
	if c2 != 0 {
		if dst[0] < ^uint64(0) {
			dst[0] += c2
		} else if c := addVWInPlace(dst, c2); c != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
	}
	dst.norm()
}

func negateFermat(dst, x fermat) {
	n := len(x) - 1
	dst = dst[:n+1]
	if x[n] != 0 {
		clear(dst)
		dst[0] = 1
		return
	}
	isZero := true
	for i := range n {
		if x[i] != 0 {
			isZero = false
			break
		}
	}
	if isZero {
		clear(dst)
		return
	}
	for i := range n {
		dst[i] = ^x[i]
	}
	dst[n] = addVWInPlace(dst[:n], 2)
}

func extractSignedCoeff(c Nat, subN int, magBuf []uint64, who string) (mag Nat, isNeg bool) {
	if c[subN] != 0 {
		magBuf[0] = 1
		return Nat(magBuf[:1]), true
	}
	if c[subN-1]>>(limbBits-1) != 0 {
		for j := range subN {
			magBuf[j] = ^c[j]
		}
		if carry := addVWInPlace(magBuf, 2); carry != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
		return Trim(Nat(magBuf)), true
	}
	return Trim(c[:subN]), false
}

func addShiftedModFermat(lowDst, highDst fermat, mag Nat, offset, n int, who string) {
	split := n - offset
	lowLen := min(len(mag), split)
	if c1 := addVV(lowDst[offset:offset+lowLen], lowDst[offset:offset+lowLen], mag[:lowLen]); c1 != 0 {
		if c2 := addVWInPlace(lowDst[offset+lowLen:], c1); c2 != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
	}
	if len(mag) > split {
		high := mag[split:]
		if c1 := addVV(highDst[:len(high)], highDst[:len(high)], high); c1 != 0 {
			if c2 := addVWInPlace(highDst[len(high):], c1); c2 != 0 {
				panic("fermat." + who + ": unexpected carry after normalization")
			}
		}
	}
}

func recombineNegacyclicFermatsTo(dst fermat, coeffs []fermat, m, n, subN int, who string, ba *Bump) {
	pos := ba.allocFermat(n)
	neg := ba.allocFermat(n)
	magBuf := ba.allocUnsafe(subN)

	for r, c := range coeffs {
		mag, isNeg := extractSignedCoeff(Nat(c), subN, magBuf, who)
		if len(mag) == 0 {
			continue
		}
		if isNeg {
			addShiftedModFermat(neg, pos, mag, r*m, n, who)
		} else {
			addShiftedModFermat(pos, neg, mag, r*m, n, who)
		}
	}

	pos.norm()
	neg.norm()
	dst = dst[:n+1]
	dst.Sub(pos, neg)
}

func (z fermat) mulToWithBump(dst, x, y fermat, eng *Engine, ba *Bump, cancel *atomic.Bool) error {
	if len(x) != len(y) {
		return ErrShapeMismatch
	}
	n := len(x) - 1
	if eng != nil && eng.cfg.FermatRecThreshold > 0 && n > eng.cfg.FermatRecThreshold && x[n] <= 1 && y[n] <= 1 {
		handled, err := fermatRecursiveMulToWithBump(dst, x, y, n, eng, ba, cancel)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}
	}
	return fermatLeafMul(z, dst, x, y, n, eng)
}

func (z fermat) sqrToWithBump(dst, x fermat, eng *Engine, ba *Bump, cancel *atomic.Bool) error {
	n := len(x) - 1
	if eng != nil && eng.cfg.FermatRecThreshold > 0 && n > eng.cfg.FermatRecThreshold && x[n] <= 1 {
		handled, err := fermatRecursiveSqrToWithBump(dst, x, n, eng, ba, cancel)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}
	}
	return fermatLeafSqr(z, dst, x, n, eng)
}

func fermatLeafMul(scratch, dst, x, y fermat, n int, eng *Engine) error {
	xt := Trim(Nat(x))
	yt := Trim(Nat(y))
	if len(xt) == 0 || len(yt) == 0 {
		clear(dst[:n+1])
		return nil
	}
	if len(scratch) < 2*n+2 {
		if eng != nil && eng.pools != nil {
			fp, tmp := eng.pools.acquireFermatUnsafePtr(2*n + 2)
			defer eng.pools.releaseFermatPtr(fp)
			scratch = tmp
		} else {
			scratch = make(fermat, 2*n+2)
		}
	}
	var raw Nat
	if eng != nil {
		raw = eng.mulTier1(Nat(scratch[:0]), xt, yt)
	} else {
		raw = make(Nat, len(xt)+len(yt))
		basicMulPureGo(raw, xt, yt)
		raw = Trim(raw)
	}
	reduceTo(dst, fermat(raw), n, "Mul")
	return nil
}

func fermatLeafSqr(scratch, dst, x fermat, n int, eng *Engine) error {
	xt := Trim(Nat(x))
	if len(xt) == 0 {
		clear(dst[:n+1])
		return nil
	}
	if len(scratch) < 2*n+2 {
		if eng != nil && eng.pools != nil {
			fp, tmp := eng.pools.acquireFermatUnsafePtr(2*n + 2)
			defer eng.pools.releaseFermatPtr(fp)
			scratch = tmp
		} else {
			scratch = make(fermat, 2*n+2)
		}
	}
	var raw Nat
	if eng != nil {
		raw = eng.sqrTier1(Nat(scratch[:0]), xt)
	} else {
		raw = make(Nat, 2*len(xt))
		basicMulPureGo(raw, xt, xt)
		raw = Trim(raw)
	}
	reduceTo(dst, fermat(raw), n, "Sqr")
	return nil
}

func negacyclicTargetK(n int) int {
	if n <= 0 || int64(n) > math.MaxInt64/int64(limbBits) {
		return 0
	}
	bits64 := int64(n) * int64(limbBits)
	for i := range fftSizeThreshold {
		if fftSizeThreshold[i] > bits64 {
			return i
		}
	}
	k := (bits.Len64(uint64(bits64)) + 2) / 2
	if k < len(fftSizeThreshold) {
		k = len(fftSizeThreshold)
	}
	return k
}

func selectNegacyclicFFTParams(n int) (k, m, subN, bumpCap int, ok bool) {
	if n < 4 || int64(n) > math.MaxInt64/int64(limbBits) {
		return 0, 0, 0, 0, false
	}
	v2 := bits.TrailingZeros64(uint64(n))
	if v2 < 2 {
		return 0, 0, 0, 0, false
	}
	targetK := negacyclicTargetK(n)
	k = min(targetK, v2)
	if targetK-k > 2 || k >= bits.UintSize-2 {
		return 0, 0, 0, 0, false
	}
	m = n >> k
	if m <= 0 {
		return 0, 0, 0, 0, false
	}

	bitsNeeded := 2*int64(m)*int64(limbBits) + int64(k) + 1
	alignBits := int64(1) << k
	if alignBits < int64(limbBits) {
		alignBits = int64(limbBits)
	}
	nBits := ((bitsNeeded + alignBits - 1) / alignBits) * alignBits
	subN64 := nBits / int64(limbBits)
	if subN64 <= 0 || subN64 >= int64(n) || nBits > int64(math.MaxInt)/2 {
		return 0, 0, 0, 0, false
	}

	bigK := int64(1) << k
	coeffTerms := 3*bigK + 6
	if (subN64 + 1) > int64(math.MaxInt)/coeffTerms {
		return 0, 0, 0, 0, false
	}
	bumpCap64 := coeffTerms*(subN64+1) + 4*(int64(n)+1) + 64
	if bumpCap64 <= 0 || bumpCap64 > int64(math.MaxInt) || bumpCap64 > int64(maxAllocLimbs) {
		return 0, 0, 0, 0, false
	}
	return k, m, int(subN64), int(bumpCap64), true
}

func normalizeFermatWithBump(x fermat, ba *Bump) fermat {
	if x[len(x)-1] == 0 {
		return x
	}
	nrm := ba.allocFermatUnsafe(len(x) - 1)
	copy(nrm, x)
	nrm.norm()
	return nrm
}

func twistFermatChunks(dst []fermat, xNorm fermat, m, subN, thetaShift int, pools *scratchPools) {
	count := len(dst)
	if count == 0 {
		return
	}
	written := copy(dst[0], xNorm[:m])
	clear(dst[0][written:])
	for i := 1; i < count; i++ {
		twistChunkIntoFermat(dst[i], Nat(xNorm[i*m:(i+1)*m]), subN, thetaShift*i, nil, pools)
	}
}

func fourierNegacyclicInner(dst, src []fermat, backward bool, subN, k int, tmp, tmp2 fermat, eng *Engine, ba *Bump, cancel *atomic.Bool) error {
	if isCanceled(cancel) {
		return context.Canceled
	}
	if len(dst)*(subN+1) < reconstructionMinParallelWords {
		return eng.fourierSequential(dst, src, backward, subN, k, k, tmp, tmp2)
	}
	mark := ba.save()
	err := eng.fourierWithBumpCancel(dst, src, backward, subN, k, ba, cancel)
	ba.restore(mark)
	return err
}

func untwistFermatsDirect(dst, src []fermat, k, thetaShift int) {
	count := len(src)
	if count == 0 {
		return
	}
	negK := -k
	if k < limbBits {
		copy(dst[0], src[0])
		dst[0].divByPow2(k)
	} else {
		dst[0].Shift(src[0], negK)
	}
	for i := 1; i < count; i++ {
		dst[i].Shift(src[i], negK-i*thetaShift)
	}
}

func fermatRecursiveMulToWithBump(dst, x, y fermat, n int, eng *Engine, ba *Bump, cancel *atomic.Bool) (handled bool, err error) {
	if isCanceled(cancel) {
		return false, context.Canceled
	}
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		if ba != nil && ba.Remaining() >= bumpCap {
			err = fermatNegacyclicMulInBump(dst, x, y, n, k, m, subN, eng, ba, cancel)
			return err == nil, err
		}
		localBa := eng.AcquireBump(bumpCap)
		defer localBa.Release()
		err = fermatNegacyclicMulInBump(dst, x, y, n, k, m, subN, eng, localBa, cancel)
		return err == nil, err
	}
	return fermatCyclicMulTo(dst, x, y, n, eng, cancel)
}

func fermatRecursiveSqrToWithBump(dst, x fermat, n int, eng *Engine, ba *Bump, cancel *atomic.Bool) (handled bool, err error) {
	if isCanceled(cancel) {
		return false, context.Canceled
	}
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		if ba != nil && ba.Remaining() >= bumpCap {
			err = fermatNegacyclicSqrInBump(dst, x, n, k, m, subN, eng, ba, cancel)
			return err == nil, err
		}
		localBa := eng.AcquireBump(bumpCap)
		defer localBa.Release()
		err = fermatNegacyclicSqrInBump(dst, x, n, k, m, subN, eng, localBa, cancel)
		return err == nil, err
	}
	return fermatCyclicSqrTo(dst, x, n, eng, cancel)
}

func fermatNegacyclicMulInBump(dst, x, y fermat, n, k, m, subN int, eng *Engine, ba *Bump, cancel *atomic.Bool) error {
	mark := ba.save()
	defer ba.restore(mark)

	xNorm := normalizeFermatWithBump(x, ba)
	yNorm := normalizeFermatWithBump(y, ba)
	if xNorm[n] != 0 {
		negateFermat(dst, yNorm)
		return nil
	}
	if yNorm[n] != 0 {
		negateFermat(dst, xNorm)
		return nil
	}

	count := 1 << k
	thetaShift := (subN * limbBits) >> k
	twisted, _ := ba.allocFermatSliceUnsafe(count, subN)
	pv, _ := ba.allocFermatSliceUnsafe(count, subN)
	qv, _ := ba.allocFermatSliceUnsafe(count, subN)
	tmp := ba.allocFermatUnsafe(subN)
	tmp2 := ba.allocFermatUnsafe(subN)

	twistFermatChunks(twisted, xNorm, m, subN, thetaShift, eng.pools)
	if err := fourierNegacyclicInner(pv, twisted, false, subN, k, tmp, tmp2, eng, ba, cancel); err != nil {
		return err
	}

	twistFermatChunks(twisted, yNorm, m, subN, thetaShift, eng.pools)
	if err := fourierNegacyclicInner(qv, twisted, false, subN, k, tmp, tmp2, eng, ba, cancel); err != nil {
		return err
	}

	if err := eng.runPointwiseMulSlices(twisted, pv, qv, subN, ba, cancel); err != nil {
		return err
	}

	if err := fourierNegacyclicInner(pv, twisted, true, subN, k, tmp, tmp2, eng, ba, cancel); err != nil {
		return err
	}
	untwistFermatsDirect(twisted, pv, k, thetaShift)

	recombineNegacyclicFermatsTo(dst, twisted, m, n, subN, "Mul", ba)
	return nil
}

func fermatNegacyclicSqrInBump(dst, x fermat, n, k, m, subN int, eng *Engine, ba *Bump, cancel *atomic.Bool) error {
	mark := ba.save()
	defer ba.restore(mark)

	xNorm := normalizeFermatWithBump(x, ba)
	if xNorm[n] != 0 {
		dst = dst[:n+1]
		clear(dst)
		dst[0] = 1
		return nil
	}

	count := 1 << k
	thetaShift := (subN * limbBits) >> k
	twisted, _ := ba.allocFermatSliceUnsafe(count, subN)
	pv, _ := ba.allocFermatSliceUnsafe(count, subN)
	tmp := ba.allocFermatUnsafe(subN)
	tmp2 := ba.allocFermatUnsafe(subN)

	twistFermatChunks(twisted, xNorm, m, subN, thetaShift, eng.pools)
	if err := fourierNegacyclicInner(pv, twisted, false, subN, k, tmp, tmp2, eng, ba, cancel); err != nil {
		return err
	}

	if err := eng.runPointwiseSqrSlices(twisted, pv, subN, ba, cancel); err != nil {
		return err
	}

	if err := fourierNegacyclicInner(pv, twisted, true, subN, k, tmp, tmp2, eng, ba, cancel); err != nil {
		return err
	}
	untwistFermatsDirect(twisted, pv, k, thetaShift)

	recombineNegacyclicFermatsTo(dst, twisted, m, n, subN, "Sqr", ba)
	return nil
}

func normalizeFermatCopyIfNeeded(x fermat, n int, eng *Engine) (norm fermat, fp *fermat) {
	if x[n] == 0 {
		return x, nil
	}
	var xBuf fermat
	if eng != nil && eng.pools != nil {
		fp, xBuf = eng.pools.acquireFermatUnsafePtr(n + 1)
	} else {
		xBuf = make(fermat, n+1)
	}
	copy(xBuf, x)
	xBuf.norm()
	return xBuf, fp
}

func fermatCyclicMulTo(dst, x, y fermat, n int, eng *Engine, cancel *atomic.Bool) (handled bool, err error) {
	xNorm, xFp := normalizeFermatCopyIfNeeded(x, n, eng)
	if xFp != nil {
		defer eng.pools.releaseFermatPtr(xFp)
	}
	yNorm, yFp := normalizeFermatCopyIfNeeded(y, n, eng)
	if yFp != nil {
		defer eng.pools.releaseFermatPtr(yFp)
	}
	if xNorm[n] != 0 {
		negateFermat(dst, yNorm)
		return true, nil
	}
	if yNorm[n] != 0 {
		negateFermat(dst, xNorm)
		return true, nil
	}

	xTrim := Trim(Nat(xNorm[:n]))
	yTrim := Trim(Nat(yNorm[:n]))
	if len(xTrim) == 0 || len(yTrim) == 0 {
		clear(dst[:n+1])
		return true, nil
	}

	k, m := fftSize(xTrim, yTrim)
	subN, vErr := valueSize(k, m)
	if vErr != nil || subN >= n {
		return false, vErr
	}

	ba := eng.AcquireBump(EstimateTransformBumpCapacity(len(xTrim) + len(yTrim)))
	defer ba.Release()

	xp := eng.polyFromNatPooled(xTrim, k, m)
	defer xp.release()
	yp := eng.polyFromNatPooled(yTrim, k, m)
	defer yp.release()

	rp, err := xp.mulWithBumpCancel(eng, &yp, ba, cancel)
	if err != nil {
		return false, err
	}
	defer rp.release()

	rawPtr, rawBuf := eng.pools.acquireWordSliceUnsafePtr(len(rp.a)*rp.m + 1 + subN + 1)
	defer eng.pools.releaseWordSlicePtr(rawPtr)
	raw := rp.intTo(eng, rawBuf)
	reduceTo(dst, fermat(raw), n, "Mul")
	return true, nil
}

func fermatCyclicSqrTo(dst, x fermat, n int, eng *Engine, cancel *atomic.Bool) (handled bool, err error) {
	xNorm, xFp := normalizeFermatCopyIfNeeded(x, n, eng)
	if xFp != nil {
		defer eng.pools.releaseFermatPtr(xFp)
	}
	if xNorm[n] != 0 {
		dst = dst[:n+1]
		clear(dst)
		dst[0] = 1
		return true, nil
	}

	xTrim := Trim(Nat(xNorm[:n]))
	if len(xTrim) == 0 {
		clear(dst[:n+1])
		return true, nil
	}

	k, m := fftSizeSqr(xTrim)
	subN, vErr := valueSize(k, m)
	if vErr != nil || subN >= n {
		return false, vErr
	}

	ba := eng.AcquireBump(EstimateTransformBumpCapacity(2 * len(xTrim)))
	defer ba.Release()

	xp := eng.polyFromNatPooled(xTrim, k, m)
	defer xp.release()

	rp, err := xp.sqrWithBumpCancel(eng, ba, cancel)
	if err != nil {
		return false, err
	}
	defer rp.release()

	rawPtr, rawBuf := eng.pools.acquireWordSliceUnsafePtr(len(rp.a)*rp.m + 1 + subN + 1)
	defer eng.pools.releaseWordSlicePtr(rawPtr)
	raw := rp.intTo(eng, rawBuf)
	reduceTo(dst, fermat(raw), n, "Sqr")
	return true, nil
}
