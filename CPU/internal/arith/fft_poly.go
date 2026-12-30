// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: poly and PolValues types, polyFromNat, intTo, Mul,
// Transform, InvTransform, NTransform, InvNTransform, and pointwise Mul.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): native Nat/[]uint64 representation without
// math/big, Engine-scoped pools and Bump allocation, per-worker dedicated
// Bump in parallel pointwise execution, parallel intTo and transform prep,
// and readOnly view guards.

package arith

import (
	"context"
	"sync/atomic"
)

type poly struct {
	k                int
	m                int
	a                []Nat
	pooledBacking    []uint64
	pooledBackingPtr *[]uint64
	pooledA          bool
	pooledAPtr       *[]Nat
	pools            *scratchPools
}

func (p *poly) release() {
	if p == nil {
		return
	}
	if p.pooledBackingPtr != nil && p.pools != nil {
		p.pools.releaseWordSlicePtr(p.pooledBackingPtr)
	}
	p.pooledBackingPtr = nil
	p.pooledBacking = nil
	if p.pooledAPtr != nil && p.pools != nil {
		p.pools.releaseNatSlicePtr(p.pooledAPtr)
	}
	p.pooledAPtr = nil
	p.a = nil
	p.pooledA = false
}

// PolValues holds the evaluations of a polynomial at the FFT roots of unity.
type PolValues struct {
	K                int
	N                int
	Values           []fermat
	pooledBacking    []uint64
	pooledBackingPtr *[]uint64
	pooledValues     bool
	pooledValuesPtr  *[]fermat
	pools            *scratchPools
	readOnly         bool
}

// Release returns any pooled buffers owned by v. Safe to call multiple times,
// on a zero-value PolValues, or on a read-only cache view (no-op).
func (v *PolValues) Release() {
	if v == nil || v.readOnly {
		return
	}
	if v.pooledBackingPtr != nil && v.pools != nil {
		v.pools.releaseWordSlicePtr(v.pooledBackingPtr)
	}
	v.pooledBackingPtr = nil
	v.pooledBacking = nil
	if v.pooledValuesPtr != nil && v.pools != nil {
		v.pools.releaseFermatSlicePtr(v.pooledValuesPtr)
	}
	v.pooledValuesPtr = nil
	v.Values = nil
	v.pooledValues = false
}

// Clone returns an independent heap-backed deep copy of v.
func (v *PolValues) Clone() PolValues {
	count := len(v.Values)
	n := v.N
	buf := make([]uint64, count*(n+1))
	vals := make([]fermat, count)
	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		vals[i] = fermat(buf[i*stride : end : end])
		copy(vals[i], v.Values[i])
	}
	return PolValues{
		K:      v.K,
		N:      n,
		Values: vals,
	}
}

func fillPolyCoeffs(dst []Nat, x Nat, m int) {
	if len(x) == 0 {
		dst[0] = nil
		return
	}
	for i := range dst {
		if len(x) < m {
			dst[i] = x
			break
		}
		dst[i] = x[:m]
		x = x[m:]
	}
}

func (e *Engine) polyFromNatPooled(x Nat, k, m int) poly {
	length := (len(x) + m - 1) / m
	if length == 0 {
		length = 1
	}
	aPtr, a := e.pools.acquireNatSlicePtr(length)
	fillPolyCoeffs(a, x, m)
	return poly{
		k:          k,
		m:          m,
		a:          a,
		pooledA:    true,
		pooledAPtr: aPtr,
		pools:      e.pools,
	}
}

func trimmedLen(a Nat) int {
	l := len(a)
	for l > 0 && a[l-1] == 0 {
		l--
	}
	return l
}

func accumulateIntToStripe(n Nat, coeffs []Nat, lo, hi, m, segStart, segEnd int, needsClear bool, spill []uint64) {
	seg := n[segStart:segEnd]
	if needsClear {
		clear(seg)
	}
	for i := lo; i < hi; i++ {
		l := trimmedLen(coeffs[i])
		if l == 0 {
			continue
		}
		accumulateCoeffIntoStripe(seg, coeffs[i][:l], i*m, segStart, segEnd, spill)
	}
}

func accumulateCoeffIntoStripe(seg []uint64, a Nat, pos, segStart, segEnd int, spill []uint64) {
	l := len(a)
	if pos+l <= segEnd {
		dstOff := pos - segStart
		if c := addVV(seg[dstOff:dstOff+l], seg[dstOff:dstOff+l], a); c != 0 {
			if c = addVWInPlace(seg[dstOff+l:], c); c != 0 && len(spill) > 0 {
				addVWInPlace(spill, c)
			}
		}
		return
	}
	var c uint64
	if pos < segEnd {
		inLen := segEnd - pos
		dstOff := pos - segStart
		c = addVV(seg[dstOff:], seg[dstOff:], a[:inLen])
		a = a[inLen:]
		pos = segEnd
	}
	spillOff := pos - segEnd
	if c != 0 {
		addVWInPlace(spill[spillOff:], c)
	}
	if len(a) > 0 {
		if c2 := addVV(spill[spillOff:spillOff+len(a)], spill[spillOff:spillOff+len(a)], a); c2 != 0 {
			addVWInPlace(spill[spillOff+len(a):], c2)
		}
	}
}

type intToStripeDesc struct {
	lo       int
	hi       int
	segStart int
	segEnd   int
	spill    []uint64
}

func (e *Engine) intToStripeWorker(n Nat, coeffs []Nat, m int, needsClear bool, stripes []intToStripeDesc, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		runIntToStripeRange(n, coeffs, m, needsClear, stripes, lo, hi)
	}
}

func buildIntToStripes(totalLen int, coeffs []Nat, activeCoeffs, m, numStripes int) []intToStripeDesc {
	stripes := make([]intToStripeDesc, 0, numStripes)
	perStripe := (activeCoeffs + numStripes - 1) / numStripes
	for s := range numStripes {
		lo := s * perStripe
		if lo >= activeCoeffs {
			break
		}
		hi := min(lo+perStripe, activeCoeffs)
		segStart := lo * m
		if segStart >= totalLen {
			break
		}
		segEnd := hi * m
		if hi == activeCoeffs || segEnd > totalLen {
			segEnd = totalLen
		}
		var spill []uint64
		if segEnd < totalLen {
			stripeMaxEnd := segEnd
			for i := lo; i < hi; i++ {
				if end := i*m + trimmedLen(coeffs[i]); end > stripeMaxEnd {
					stripeMaxEnd = end
				}
			}
			spillLen := min((stripeMaxEnd-segEnd)+1, totalLen-segEnd)
			if spillLen > 0 {
				spill = make([]uint64, spillLen)
			}
		}
		stripes = append(stripes, intToStripeDesc{
			lo: lo, hi: hi, segStart: segStart, segEnd: segEnd, spill: spill,
		})
	}
	return stripes
}

func runIntToStripeRange(n Nat, coeffs []Nat, m int, needsClear bool, stripes []intToStripeDesc, lo, hi int) {
	for s := lo; s < hi; s++ {
		st := &stripes[s]
		accumulateIntToStripe(n, coeffs, st.lo, st.hi, m, st.segStart, st.segEnd, needsClear, st.spill)
	}
}

func (e *Engine) runIntToParallelSteal(n Nat, coeffs []Nat, m int, needsClear bool, stripes []intToStripeDesc, workers int) any {
	ps := e.pools.acquireParallelSteal(nil)
	defer ps.waitAndRelease(e.pools)
	firstHi, remBlocks := ps.init(len(stripes), 1)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.intToStripeWorker(n, coeffs, m, needsClear, stripes, ps)
	}

	runIntToStripeRange(n, coeffs, m, needsClear, stripes, 0, firstHi)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		runIntToStripeRange(n, coeffs, m, needsClear, stripes, lo, hi)
	}
	r, _ := ps.workerResult()
	return r
}

func (e *Engine) intToParallel(n Nat, coeffs []Nat, activeCoeffs, m int, needsClear bool, workers int) {
	numStripes := min(workers, activeCoeffs/4)
	stripes := buildIntToStripes(len(n), coeffs, activeCoeffs, m, numStripes)
	if len(stripes) < 2 {
		intToSequential(n, coeffs, activeCoeffs, m, needsClear)
		return
	}

	if r := e.runIntToParallelSteal(n, coeffs, m, needsClear, stripes, workers); r != nil {
		panic(r)
	}

	for i := range stripes {
		st := &stripes[i]
		spLen := trimmedLen(st.spill)
		if spLen == 0 {
			continue
		}
		dst := n[st.segEnd:]
		if c := addVV(dst[:spLen], dst[:spLen], st.spill[:spLen]); c != 0 {
			addVWInPlace(dst[spLen:], c)
		}
	}
}

func intToSequential(n Nat, coeffs []Nat, activeCoeffs, m int, needsClear bool) {
	if needsClear {
		clear(n)
	}
	np := n
	for i := range activeCoeffs {
		if l := trimmedLen(coeffs[i]); l > 0 {
			if c := addVV(np[:l], np[:l], coeffs[i][:l]); c != 0 {
				if np[l] < ^uint64(0) {
					np[l] += c
				} else {
					addVWInPlace(np[l:], c)
				}
			}
		}
		if i+1 < activeCoeffs {
			np = np[m:]
		}
	}
}

func (p *poly) intTo(eng *Engine, dst Nat) Nat {
	if len(p.a) == 0 {
		return dst[:0]
	}
	m := p.m
	maxEnd := 0
	activeCoeffs := 0
	for i, ai := range p.a {
		l := trimmedLen(ai)
		if l == 0 {
			continue
		}
		activeCoeffs = i + 1
		if end := i*m + l; end > maxEnd {
			maxEnd = end
		}
	}
	if maxEnd == 0 {
		return dst[:0]
	}
	length := maxEnd + 1
	needsClear := cap(dst) >= length
	n := ensureCap(dst, length)

	workers := eng.Workers()
	if length >= reconstructionMinParallelWords && workers > 1 && activeCoeffs >= 8 {
		eng.intToParallel(n, p.a, activeCoeffs, m, needsClear, workers)
		return Trim(n)
	}
	intToSequential(n, p.a, activeCoeffs, m, needsClear)
	return Trim(n)
}

func (p *poly) mulWithBumpCancel(eng *Engine, q *poly, ba *Bump, cancel *atomic.Bool) (poly, error) {
	n, err := valueSize(p.k, p.m)
	if err != nil {
		return poly{}, err
	}
	pv, err := p.transformWithBumpCancel(eng, n, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	defer pv.Release()

	qv, err := q.transformWithBumpCancel(eng, n, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	defer qv.Release()

	rv, err := pv.mulWithBumpCancel(eng, &qv, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	pv.Release()
	qv.Release()
	defer rv.Release()

	r, err := rv.invTransformWithBumpCancel(eng, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	r.m = p.m
	return r, nil
}

func (p *poly) sqrWithBumpCancel(eng *Engine, ba *Bump, cancel *atomic.Bool) (poly, error) {
	n, err := valueSize(p.k, p.m)
	if err != nil {
		return poly{}, err
	}
	pv, err := p.transformWithBumpCancel(eng, n, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	defer pv.Release()

	rv, err := pv.sqrWithBumpCancel(eng, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	pv.Release()
	defer rv.Release()

	r, err := rv.invTransformWithBumpCancel(eng, ba, cancel)
	if err != nil {
		return poly{}, err
	}
	r.m = p.m
	return r, nil
}

func fillTransformInputRange(input []fermat, coeffs []Nat, lo, hi, numCoeffs int) {
	for i := lo; i < hi; i++ {
		if i < numCoeffs {
			written := copy(input[i], coeffs[i])
			clear(input[i][written:])
		} else {
			clear(input[i])
		}
	}
}

func (e *Engine) fillTransformInputWorker(input []fermat, coeffs []Nat, numCoeffs int, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		fillTransformInputRange(input, coeffs, lo, hi, numCoeffs)
	}
}

func (e *Engine) runPrepareTransformInputSteal(input []fermat, coeffs []Nat, count, numCoeffs, workers int, block int64) any {
	ps := e.pools.acquireParallelSteal(nil)
	defer ps.waitAndRelease(e.pools)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.fillTransformInputWorker(input, coeffs, numCoeffs, ps)
	}
	fillTransformInputRange(input, coeffs, 0, firstHi, numCoeffs)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		fillTransformInputRange(input, coeffs, lo, hi, numCoeffs)
	}
	r, _ := ps.workerResult()
	return r
}

func (e *Engine) prepareTransformInput(input []fermat, inbits []uint64, coeffs []Nat, numCoeffs, n int) {
	count := len(input)
	workers := e.Workers()
	if count*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		for i := range numCoeffs {
			written := copy(input[i], coeffs[i])
			clear(input[i][written:])
		}
		if numCoeffs < count {
			clear(inbits[numCoeffs*(n+1):])
		}
		return
	}
	workers = min(workers, count)
	block := computeStealBlock(count, workers, n+1, 6)
	if r := e.runPrepareTransformInputSteal(input, coeffs, count, numCoeffs, workers, block); r != nil {
		panic(r)
	}
}

func (p *poly) transformWithBumpCancel(eng *Engine, n int, ba *Bump, cancel *atomic.Bool) (PolValues, error) {
	if isCanceled(cancel) {
		return PolValues{}, context.Canceled
	}
	k := p.k
	count := 1 << k
	wordCount := (n + 1) * count
	numCoeffs := min(len(p.a), count)

	mark := ba.save()
	defer ba.restore(mark)
	input, inbits := ba.allocFermatSliceUnsafe(count, n)
	eng.prepareTransformInput(input, inbits, p.a, numCoeffs, n)

	valPtr, valbits := eng.pools.acquireWordSliceUnsafePtr(wordCount)
	valsPtr, values := eng.pools.acquireFermatSlicePtr(count)
	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		values[i] = fermat(valbits[i*stride : end : end])
	}

	if err := eng.fourierWithBumpCancel(values, input, false, n, k, ba, cancel); err != nil {
		eng.pools.releaseWordSlicePtr(valPtr)
		eng.pools.releaseFermatSlicePtr(valsPtr)
		return PolValues{}, err
	}

	return PolValues{
		K:                k,
		N:                n,
		Values:           values,
		pooledBacking:    valbits,
		pooledBackingPtr: valPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
		pools:            eng.pools,
	}, nil
}

func normalizeInvTransformRange(a []Nat, pv []fermat, lo, hi, k int) {
	for i := lo; i < hi; i++ {
		pv[i].divByPow2(k)
		a[i] = Nat(pv[i])
	}
}

func (e *Engine) normalizeInvTransformStealWorker(a []Nat, pv []fermat, k int, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		normalizeInvTransformRange(a, pv, lo, hi, k)
	}
}

func (e *Engine) runNormalizeInvTransformSteal(a []Nat, pv []fermat, k, count, workers int, block int64) any {
	ps := e.pools.acquireParallelSteal(nil)
	defer ps.waitAndRelease(e.pools)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.normalizeInvTransformStealWorker(a, pv, k, ps)
	}

	normalizeInvTransformRange(a, pv, 0, firstHi, k)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		normalizeInvTransformRange(a, pv, lo, hi, k)
	}
	r, _ := ps.workerResult()
	return r
}

func (e *Engine) normalizeInvTransform(a []Nat, pv []fermat, k, n int) {
	count := len(pv)
	workers := e.Workers()
	if count*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		normalizeInvTransformRange(a, pv, 0, count, k)
		return
	}
	workers = min(workers, count)
	block := computeStealBlock(count, workers, n+1, 6)
	if r := e.runNormalizeInvTransformSteal(a, pv, k, count, workers, block); r != nil {
		panic(r)
	}
}

func (v *PolValues) invTransformWithBumpCancel(eng *Engine, ba *Bump, cancel *atomic.Bool) (poly, error) {
	if isCanceled(cancel) {
		return poly{}, context.Canceled
	}
	k, n := v.K, v.N
	count := 1 << k
	wordCount := (n + 1) * count

	pbitsPtr, pbits := eng.pools.acquireWordSliceUnsafePtr(wordCount)
	pPtr, pv := eng.pools.acquireFermatSlicePtr(count)
	defer eng.pools.releaseFermatSlicePtr(pPtr)

	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		pv[i] = fermat(pbits[i*stride : end : end])
	}

	mark := ba.save()
	err := eng.fourierWithBumpCancel(pv, v.Values, true, n, k, ba, cancel)
	ba.restore(mark)
	if err != nil {
		eng.pools.releaseWordSlicePtr(pbitsPtr)
		return poly{}, err
	}

	aPtr, a := eng.pools.acquireNatSlicePtr(count)
	eng.normalizeInvTransform(a, pv, k, n)

	return poly{
		k:                k,
		m:                0,
		a:                a,
		pooledBacking:    pbits,
		pooledBackingPtr: pbitsPtr,
		pooledA:          true,
		pooledAPtr:       aPtr,
		pools:            eng.pools,
	}, nil
}

type pointwiseScratch struct {
	scratch    fermat
	scratchPtr *fermat
	workerBa   *Bump
	callerBa   *Bump
	mark       bumpMark
	ownedBa    bool
	pools      *scratchPools
}

func (ws *pointwiseScratch) release() {
	if ws.ownedBa && ws.workerBa != nil {
		ws.workerBa.Release()
		ws.workerBa = nil
		ws.ownedBa = false
	}
	if ws.callerBa != nil {
		ws.callerBa.restore(ws.mark)
		ws.callerBa = nil
	}
	if ws.scratchPtr != nil && ws.pools != nil {
		ws.pools.releaseFermatPtr(ws.scratchPtr)
		ws.scratchPtr = nil
	}
}

func acquirePointwiseWorkerScratch(eng *Engine, n int, callerBa *Bump) pointwiseScratch {
	if eng != nil && eng.cfg.FermatRecThreshold > 0 && n > eng.cfg.FermatRecThreshold {
		if _, _, _, negBumpCap, ok := selectNegacyclicFFTParams(n); ok {
			if callerBa != nil && callerBa.Remaining() >= negBumpCap {
				return pointwiseScratch{
					workerBa: callerBa,
					callerBa: callerBa,
					mark:     callerBa.save(),
					pools:    eng.pools,
				}
			}
			return pointwiseScratch{
				workerBa: eng.AcquireBump(negBumpCap),
				ownedBa:  true,
				pools:    eng.pools,
			}
		}
		return pointwiseScratch{pools: eng.pools}
	}
	need := 2*n + 2
	if callerBa != nil && callerBa.Remaining() >= need {
		mark := callerBa.save()
		return pointwiseScratch{
			scratch:  fermat(callerBa.allocUnsafe(need)),
			workerBa: callerBa,
			callerBa: callerBa,
			mark:     mark,
			pools:    eng.pools,
		}
	}
	fp, buf := eng.pools.acquireFermatUnsafePtr(need)
	return pointwiseScratch{
		scratch:    buf,
		scratchPtr: fp,
		pools:      eng.pools,
	}
}

func (e *Engine) pointwiseMulStealWorker(dst, x, y []fermat, n int, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	ws := acquirePointwiseWorkerScratch(e, n, nil)
	defer ws.release()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		for i := lo; i < hi; i++ {
			if err := ws.scratch.mulToWithBump(dst[i], x[i], y[i], e, ws.workerBa, ps.cancel); err != nil {
				ps.recordErr(err)
				return
			}
		}
	}
}

func (e *Engine) pointwiseSqrStealWorker(dst, x []fermat, n int, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	ws := acquirePointwiseWorkerScratch(e, n, nil)
	defer ws.release()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		for i := lo; i < hi; i++ {
			if err := ws.scratch.sqrToWithBump(dst[i], x[i], e, ws.workerBa, ps.cancel); err != nil {
				ps.recordErr(err)
				return
			}
		}
	}
}

func (e *Engine) runPointwiseMulSteal(dst, x, y []fermat, n, count, workers int, block int64, ba *Bump, cancel *atomic.Bool) (panicVal any, err error) {
	ps := e.pools.acquireParallelSteal(cancel)
	defer ps.waitAndRelease(e.pools)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.pointwiseMulStealWorker(dst, x, y, n, ps)
	}

	ws := acquirePointwiseWorkerScratch(e, n, ba)
	defer ws.release()
	for i := range firstHi {
		if err = ws.scratch.mulToWithBump(dst[i], x[i], y[i], e, ws.workerBa, cancel); err != nil {
			ps.recordErr(err)
			break
		}
	}
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		for i := lo; i < hi; i++ {
			if err = ws.scratch.mulToWithBump(dst[i], x[i], y[i], e, ws.workerBa, cancel); err != nil {
				ps.recordErr(err)
				break
			}
		}
	}
	return ps.workerResult()
}

func (e *Engine) runPointwiseMulSlices(dst, x, y []fermat, n int, ba *Bump, cancel *atomic.Bool) error {
	count := len(dst)
	workers := e.Workers()
	if count*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		ws := acquirePointwiseWorkerScratch(e, n, ba)
		defer ws.release()
		for i := range count {
			if err := ws.scratch.mulToWithBump(dst[i], x[i], y[i], e, ws.workerBa, cancel); err != nil {
				return err
			}
		}
		return nil
	}
	workers = min(workers, count)
	block := computeStealBlock(count, workers, n+1, 16)
	r, err := e.runPointwiseMulSteal(dst, x, y, n, count, workers, block, ba, cancel)
	if r != nil {
		panic(r)
	}
	return err
}

func (e *Engine) runPointwiseSqrSteal(dst, x []fermat, n, count, workers int, block int64, ba *Bump, cancel *atomic.Bool) (panicVal any, err error) {
	ps := e.pools.acquireParallelSteal(cancel)
	defer ps.waitAndRelease(e.pools)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.pointwiseSqrStealWorker(dst, x, n, ps)
	}

	ws := acquirePointwiseWorkerScratch(e, n, ba)
	defer ws.release()
	for i := range firstHi {
		if err = ws.scratch.sqrToWithBump(dst[i], x[i], e, ws.workerBa, cancel); err != nil {
			ps.recordErr(err)
			break
		}
	}
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		for i := lo; i < hi; i++ {
			if err = ws.scratch.sqrToWithBump(dst[i], x[i], e, ws.workerBa, cancel); err != nil {
				ps.recordErr(err)
				break
			}
		}
	}
	return ps.workerResult()
}

func (e *Engine) runPointwiseSqrSlices(dst, x []fermat, n int, ba *Bump, cancel *atomic.Bool) error {
	count := len(dst)
	workers := e.Workers()
	if count*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		ws := acquirePointwiseWorkerScratch(e, n, ba)
		defer ws.release()
		for i := range count {
			if err := ws.scratch.sqrToWithBump(dst[i], x[i], e, ws.workerBa, cancel); err != nil {
				return err
			}
		}
		return nil
	}
	workers = min(workers, count)
	block := computeStealBlock(count, workers, n+1, 16)
	r, err := e.runPointwiseSqrSteal(dst, x, n, count, workers, block, ba, cancel)
	if r != nil {
		panic(r)
	}
	return err
}

func (v *PolValues) mulWithBumpCancel(eng *Engine, q *PolValues, ba *Bump, cancel *atomic.Bool) (PolValues, error) {
	if v.K != q.K || v.N != q.N || len(v.Values) != len(q.Values) {
		return PolValues{}, ErrShapeMismatch
	}
	n := v.N
	count := len(v.Values)
	valsPtr, vals := eng.pools.acquireFermatSlicePtr(count)
	wordCount := count * (n + 1)
	bitsPtr, bitsBuf := eng.pools.acquireWordSliceUnsafePtr(wordCount)
	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		vals[i] = fermat(bitsBuf[i*stride : end : end])
	}

	if err := eng.runPointwiseMulSlices(vals, v.Values, q.Values, n, ba, cancel); err != nil {
		eng.pools.releaseWordSlicePtr(bitsPtr)
		eng.pools.releaseFermatSlicePtr(valsPtr)
		return PolValues{}, err
	}

	return PolValues{
		K:                v.K,
		N:                n,
		Values:           vals,
		pooledBacking:    bitsBuf,
		pooledBackingPtr: bitsPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
		pools:            eng.pools,
	}, nil
}

func (v *PolValues) sqrWithBumpCancel(eng *Engine, ba *Bump, cancel *atomic.Bool) (PolValues, error) {
	n := v.N
	count := len(v.Values)
	valsPtr, vals := eng.pools.acquireFermatSlicePtr(count)
	wordCount := count * (n + 1)
	bitsPtr, bitsBuf := eng.pools.acquireWordSliceUnsafePtr(wordCount)
	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		vals[i] = fermat(bitsBuf[i*stride : end : end])
	}

	if err := eng.runPointwiseSqrSlices(vals, v.Values, n, ba, cancel); err != nil {
		eng.pools.releaseWordSlicePtr(bitsPtr)
		eng.pools.releaseFermatSlicePtr(valsPtr)
		return PolValues{}, err
	}

	return PolValues{
		K:                v.K,
		N:                n,
		Values:           vals,
		pooledBacking:    bitsBuf,
		pooledBackingPtr: bitsPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
		pools:            eng.pools,
	}, nil
}
