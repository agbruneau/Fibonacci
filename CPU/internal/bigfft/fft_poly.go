// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the poly and polValues types (exported here as Poly and
// PolValues), polyFromNat, Int, trim, Mul, Transform, InvTransform,
// NTransform, InvNTransform and the pointwise PolValues.Mul, with their
// comments on twisting by θ and on the roots of unity.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): exported types and fields, pointer-boxed pooled
// backing arrays with Release, error returns, bump-allocator variants with
// scoped save/restore reclamation, parallel IntTo and input preparation,
// IntToBigInt, pointwise Sqr, Clone, and zero-closure dynamic work-stealing
// parallel pointwise products.

package bigfft

import (
	"context"
	"fmt"
	"math/big"
	"sync/atomic"
)

// Poly represents an integer via a polynomial in Z[x]/(x^K+1)
// where K is the FFT length and b^m is the computation basis 1<<(m*_W).
// If P = a[0] + a[1] x + ... a[n] x^(K-1), the associated natural number
// is P(b^m).
type Poly struct {
	K uint  // K is such that 1<<K is the FFT length.
	M int   // the M such that P(b^M) is the original number.
	A []nat // a slice of at most 1<<K M-word coefficients.

	// pooledBacking, if non-nil, is the big.Word backing returned to the
	// word-slice pool when Release() is called. pooledBackingPtr carries the
	// matching pool pointer box so Release() incurs zero boxing allocations
	// (PERF-16).
	pooledBacking    []big.Word
	pooledBackingPtr *[]big.Word
	// pooledA indicates whether A itself was obtained from the []nat pool and
	// should be released on Release(); pooledAPtr holds its pointer box.
	pooledA    bool
	pooledAPtr *[]nat
}

// Release returns any pooled backing buffers of p to their sync.Pool shards.
// Safe to call multiple times and on a zero-value Poly. After Release() the
// Poly must not be used again.
func (p *Poly) Release() {
	if p == nil {
		return
	}
	if p.pooledBackingPtr != nil {
		releaseWordSlicePtr(p.pooledBackingPtr)
		p.pooledBackingPtr = nil
		p.pooledBacking = nil
	} else if p.pooledBacking != nil {
		releaseWordSlice(p.pooledBacking)
		p.pooledBacking = nil
	}
	if p.pooledAPtr != nil {
		releaseNatSlicePtr(p.pooledAPtr)
		p.pooledAPtr = nil
	} else if p.pooledA && p.A != nil {
		releaseNatSlice(p.A)
	}
	p.A = nil
	p.pooledA = false
}

// fillPolyCoeffs slices x into destination coefficient slice dst in chunks of
// m words. A non-empty trailing partial chunk (< m words) is referenced
// directly without copying into a fresh m-word allocation (PERF-16); empty
// input yields one m-word zero slice.
func fillPolyCoeffs(dst []nat, x nat, m int) {
	if len(x) == 0 {
		dst[0] = make(nat, m)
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

// polyFromNat slices the number x into a Polynomial with up to 1<<k
// coefficients made of m words.
func polyFromNat(x nat, k uint, m int) Poly {
	if m <= 0 {
		panic("bigfft.polyFromNat: non-positive m")
	}
	p := Poly{K: k, M: m}
	length := (len(x) + m - 1) / m
	if length == 0 {
		length = 1
	}
	p.A = make([]nat, length)
	fillPolyCoeffs(p.A, x, m)
	return p
}

// polyFromNatPooled is like polyFromNat but acquires the []nat header slice
// from natSlicePools (zero-boxing via pooledAPtr). Callers MUST call Release()
// on the returned Poly (PERF-16).
func polyFromNatPooled(x nat, k uint, m int) Poly {
	if m <= 0 {
		panic("bigfft.polyFromNat: non-positive m")
	}
	length := (len(x) + m - 1) / m
	if length == 0 {
		length = 1
	}
	aPtr, a := acquireNatSlicePtr(length)
	fillPolyCoeffs(a, x, m)
	return Poly{
		K:          k,
		M:          m,
		A:          a,
		pooledA:    true,
		pooledAPtr: aPtr,
	}
}

// IntToBigInt converts the Poly back to a *big.Int, reusing its buffer if possible.
func (p *Poly) IntToBigInt(z *big.Int) *big.Int {
	zb := p.IntTo(z.Bits())
	z.SetBits(zb)
	return z
}

// Int evaluates back a Poly to its integer value, as a big.Word magnitude
// slice in the layout expected by big.Int.SetBits.
func (p *Poly) Int() []big.Word {
	return p.IntTo(nil)
}

// trimmedLen returns the length of a after stripping trailing zero words.
func trimmedLen(a nat) int {
	l := len(a)
	for l > 0 && a[l-1] == 0 {
		l--
	}
	return l
}

// accumulateIntToStripe clears (when needsClear) n[segStart:segEnd] and
// accumulates coefficients p.A[lo:hi] into n[segStart:segEnd] with any
// words or carries extending past segEnd captured into spill (which represents
// absolute positions [segEnd, segEnd+len(spill))) (PERF-16).
func accumulateIntToStripe(n nat, coeffs []nat, lo, hi, m, segStart, segEnd int, needsClear bool, spill []big.Word) {
	seg := n[segStart:segEnd]
	if needsClear {
		clear(seg)
	}
	for i := lo; i < hi; i++ {
		l := trimmedLen(coeffs[i])
		if l == 0 {
			continue
		}
		a := coeffs[i][:l]
		pos := i * m
		if pos+l <= segEnd {
			dstOff := pos - segStart
			if c := addVV(seg[dstOff:dstOff+l], seg[dstOff:dstOff+l], a); c != 0 {
				if c = addVWInPlace(seg[dstOff+l:], c); c != 0 && len(spill) > 0 {
					addVWInPlace(spill, c)
				}
			}
			continue
		}
		var c Word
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
}

type intToStripeDesc struct {
	lo       int
	hi       int
	segStart int
	segEnd   int
	spill    []big.Word
}

func intToStripeWorker(n nat, coeffs []nat, m int, needsClear bool, stripes []intToStripeDesc, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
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
		for s := lo; s < hi; s++ {
			st := &stripes[s]
			accumulateIntToStripe(n, coeffs, st.lo, st.hi, m, st.segStart, st.segEnd, needsClear, st.spill)
		}
	}
}

// buildIntToStripes partitions activeCoeffs into contiguous disjoint output
// stripes with exact per-stripe spillover slices.
func buildIntToStripes(totalLen int, coeffs []nat, activeCoeffs, m, numStripes int) []intToStripeDesc {
	stripes := make([]intToStripeDesc, 0, numStripes)
	perStripe := (activeCoeffs + numStripes - 1) / numStripes
	for s := 0; s < numStripes; s++ {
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
		var spill []big.Word
		if segEnd < totalLen {
			stripeMaxEnd := segEnd
			for i := lo; i < hi; i++ {
				if end := i*m + trimmedLen(coeffs[i]); end > stripeMaxEnd {
					stripeMaxEnd = end
				}
			}
			spillLen := min((stripeMaxEnd-segEnd)+1, totalLen-segEnd)
			if spillLen > 0 {
				spill = make([]big.Word, spillLen)
			}
		}
		stripes = append(stripes, intToStripeDesc{
			lo: lo, hi: hi, segStart: segStart, segEnd: segEnd, spill: spill,
		})
	}
	return stripes
}

func runIntToStripeRange(n nat, coeffs []nat, m int, needsClear bool, stripes []intToStripeDesc, lo, hi int) {
	for s := lo; s < hi; s++ {
		st := &stripes[s]
		accumulateIntToStripe(n, coeffs, st.lo, st.hi, m, st.segStart, st.segEnd, needsClear, st.spill)
	}
}

// intToParallel executes 2-phase parallel stripe accumulation + sequential
// spillover stitch for large polynomials (PERF-16).
func intToParallel(n nat, coeffs []nat, activeCoeffs, m int, needsClear bool, workers int) {
	numStripes := min(workers, activeCoeffs/4)
	stripes := buildIntToStripes(len(n), coeffs, activeCoeffs, m, numStripes)
	if len(stripes) < 2 {
		if needsClear {
			clear(n)
		}
		accumulateIntToStripe(n, coeffs, 0, activeCoeffs, m, 0, len(n), false, nil)
		return
	}

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(len(stripes), 1)
	helpers := min(workers-1, remBlocks)
	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go intToStripeWorker(n, coeffs, m, needsClear, stripes, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		runIntToStripeRange(n, coeffs, m, needsClear, stripes, 0, firstHi)
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			runIntToStripeRange(n, coeffs, m, needsClear, stripes, lo, hi)
		}
	}()
	ps.finishAndRepanic(rSync)

	// Phase 2: stitch small stripe spillovers sequentially.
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

func intToSequential(n nat, coeffs []nat, activeCoeffs, m int, needsClear bool) {
	if needsClear {
		clear(n)
	}
	np := n
	for i := 0; i < activeCoeffs; i++ {
		if l := trimmedLen(coeffs[i]); l > 0 {
			if c := addVV(np[:l], np[:l], coeffs[i][:l]); c != 0 {
				if np[l] < ^big.Word(0) {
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

// IntTo evaluates back a Poly to its integer value, reusing the provided
// destination buffer if it has sufficient capacity. If dst is nil or too
// small, a new slice is allocated.
//
// Computes the exact maximum output span across all coefficients (handling
// arbitrary jagged lengths safely, ANOM-15), trims trailing zero words per
// coefficient, and parallelizes large evaluations (PERF-16).
func (p *Poly) IntTo(dst []big.Word) []big.Word {
	if len(p.A) == 0 {
		return nil
	}
	m := p.M
	if m <= 0 {
		panic("bigfft.Poly.IntTo: non-positive M")
	}

	maxEnd := 0
	activeCoeffs := 0
	for i, ai := range p.A {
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
		return nil
	}
	length := maxEnd + 1

	var n nat
	needsClear := false
	if cap(dst) >= length {
		n = dst[:length]
		needsClear = true
	} else {
		n = make(nat, length)
	}

	workers := maxFFTWorkers()
	if length >= reconstructionMinParallelWords && workers > 1 && activeCoeffs >= 8 {
		intToParallel(n, p.A, activeCoeffs, m, needsClear, workers)
		return trim(n)
	}
	intToSequential(n, p.A, activeCoeffs, m, needsClear)
	return trim(n)
}

func trim(n nat) nat {
	for i := range n {
		if n[len(n)-1-i] != 0 {
			return n[:len(n)-i]
		}
	}
	return nil
}

// Mul multiplies p and q modulo X^K-1, where K = 1<<p.K.
// The product is done via a Fourier transform.
//
// Test oracle: no production caller; cross-validated by fuzz/precision tests
// against MulWithBump and other multiplication paths (audit OVR-10). Kept.
func (p *Poly) Mul(q *Poly) (Poly, error) {
	return p.mul(q, defaultPoolAllocator)
}

// MulWithBump multiplies p and q using a bump allocator for temporary allocations.
// This provides better cache locality and reduces GC pressure.
func (p *Poly) MulWithBump(q *Poly, ba *BumpAllocator) (Poly, error) {
	return p.mul(q, ba)
}

func (p *Poly) mul(q *Poly, alloc tempAllocator) (Poly, error) {
	// extra=2 because:
	// * some power of 2 is a K-th root of unity when n is a multiple of K/2
	// * 2 itself is a square (see fermat.ShiftHalf)
	n := valueSize(p.K, p.M, 2)

	pv, err := p.transform(n, alloc, nil)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	qv, err := q.transform(n, alloc, nil)
	if err != nil {
		return Poly{}, err
	}
	defer qv.Release()

	rv, err := pv.mul(&qv, alloc)
	if err != nil {
		return Poly{}, err
	}
	// Release pv/qv immediately before invTransform allocates output storage
	// to cut peak pool footprint (PERF-16). Deferred calls stay idempotent.
	pv.Release()
	qv.Release()
	defer rv.Release()

	r, err := rv.invTransform(alloc, nil)
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}

// sqrWithBump squares p modulo X^K-1 using a bump allocator while bypassing
// the global TransformCache.
func (p *Poly) sqrWithBump(ba *BumpAllocator) (Poly, error) {
	n := valueSize(p.K, p.M, 2)

	pv, err := p.transform(n, ba, nil)
	if err != nil {
		return Poly{}, err
	}
	defer pv.Release()

	rv, err := pv.sqr(ba)
	if err != nil {
		return Poly{}, err
	}
	pv.Release()
	defer rv.Release()

	r, err := rv.invTransform(ba, nil)
	if err != nil {
		return Poly{}, err
	}
	r.M = p.M
	return r, nil
}

// A PolValues represents the value of a Poly at the powers of a
// K-th root of unity θ=2^(l/2) in Z/(b^n+1)Z, where b^n = 2^(K/4*l).
type PolValues struct {
	K      uint     // K is such that 1<<K is the FFT length.
	N      int      // the length of coefficients, n*_W a multiple of K/4.
	Values []fermat // a slice of 1<<K (n+1)-word values

	// pooledBacking / pooledBackingPtr track pooled word storage (nil on
	// cache hits so Release() is a safe no-op).
	pooledBacking    []big.Word
	pooledBackingPtr *[]big.Word
	// pooledValues / pooledValuesPtr track pooled []fermat headers.
	pooledValues    bool
	pooledValuesPtr *[]fermat
}

// Release returns any pooled backing buffers of v to their sync.Pool shards.
// Safe to call on a zero-value PolValues and on cache-shared values.
func (v *PolValues) Release() {
	if v == nil {
		return
	}
	if v.pooledBackingPtr != nil {
		releaseWordSlicePtr(v.pooledBackingPtr)
		v.pooledBackingPtr = nil
		v.pooledBacking = nil
	} else if v.pooledBacking != nil {
		releaseWordSlice(v.pooledBacking)
		v.pooledBacking = nil
	}
	if v.pooledValuesPtr != nil {
		releaseFermatSlicePtr(v.pooledValuesPtr)
		v.pooledValuesPtr = nil
	} else if v.pooledValues && v.Values != nil {
		releaseFermatSlice(v.Values)
	}
	v.Values = nil
	v.pooledValues = false
}

// Transform evaluates p at θ^i for i = 0...K-1, where
// θ is a K-th primitive root of unity in Z/(b^n+1)Z.
//
// Test oracle: retained as the reference for cross-validation (audit OVR-10).
func (p *Poly) Transform(n int) (PolValues, error) {
	return p.transform(n, defaultPoolAllocator, nil)
}

// TransformWithBump evaluates p at θ^i for i = 0...K-1, using a bump allocator
// for temporary allocations.
func (p *Poly) TransformWithBump(n int, ba *BumpAllocator) (PolValues, error) {
	return p.transform(n, ba, nil)
}

// TransformWithBumpContext evaluates p at θ^i for i = 0...K-1 using ba while
// honoring per-call context cancellation inside FFT recursion.
func (p *Poly) TransformWithBumpContext(ctx context.Context, n int, ba *BumpAllocator) (PolValues, error) {
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return PolValues{}, err
	}
	defer stop()
	pv, err := p.transform(n, ba, cancel)
	if err != nil && isCanceled(cancel) {
		return PolValues{}, nttContextErr(ctx)
	}
	return pv, err
}

func fillTransformInputRange(input []fermat, coeffs []nat, lo, hi, numCoeffs int) {
	for i := lo; i < hi; i++ {
		if i < numCoeffs {
			written := copy(input[i], coeffs[i])
			clear(input[i][written:])
		} else {
			clear(input[i])
		}
	}
}

func fillTransformInputWorker(input []fermat, coeffs []nat, numCoeffs int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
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

// prepareTransformInput populates input[0:K] from coeffs[0:numCoeffs] and
// clears unwritten tails/slots, parallelizing via work-stealing on large
// transforms (PERF-16).
func prepareTransformInput(input []fermat, inbits []big.Word, coeffs []nat, numCoeffs, n int) {
	K := len(input)
	workers := maxFFTWorkers()
	if K*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		for i := 0; i < numCoeffs; i++ {
			written := copy(input[i], coeffs[i])
			clear(input[i][written:])
		}
		if numCoeffs < K {
			clear(inbits[numCoeffs*(n+1):])
		}
		return
	}
	if workers > K {
		workers = K
	}
	block := computeStealBlock(K, workers, n+1, 6)
	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(K, block)
	helpers := min(workers-1, remBlocks)
	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go fillTransformInputWorker(input, coeffs, numCoeffs, sem, ps)
		} else {
			break
		}
	}
	var rSync any
	func() {
		defer func() { rSync = recover() }()
		fillTransformInputRange(input, coeffs, 0, firstHi, numCoeffs)
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			fillTransformInputRange(input, coeffs, lo, hi, numCoeffs)
		}
	}()
	ps.finishAndRepanic(rSync)
}

func (p *Poly) transform(n int, alloc tempAllocator, cancel *atomic.Bool) (PolValues, error) {
	if isCanceled(cancel) {
		return PolValues{}, context.Canceled
	}
	k := p.K
	K := 1 << k
	wordCount := (n + 1) * K
	numCoeffs := min(len(p.A), K)

	ba, isBump := alloc.(*BumpAllocator)
	var input []fermat
	var cleanup func()
	if isBump {
		// Reclaim transient transform allocations on return so sequential
		// transforms share one single-phase bump buffer (PERF-16).
		mark := ba.save()
		defer ba.restore(mark)
		var inbits []big.Word
		input, inbits, cleanup = ba.allocFermatSliceUnsafe(K, n)
		prepareTransformInput(input, inbits, p.A, numCoeffs, n)
	} else {
		input, _, cleanup = alloc.allocFermatSlice(K, n)
		for i := 0; i < numCoeffs; i++ {
			copy(input[i], p.A[i])
		}
	}
	defer cleanup()

	// Pooled output storage (zero-boxing pointer handles, panic-safe release, PERF-16).
	valPtr, valbits := acquireWordSliceUnsafePtr(wordCount)
	valsPtr, values := acquireFermatSlicePtr(K)
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(valPtr)
			releaseFermatSlicePtr(valsPtr)
		}
	}()
	for i := 0; i < K; i++ {
		values[i] = fermat(valbits[i*(n+1) : (i+1)*(n+1)])
	}

	var err error
	if isBump {
		err = fourierWithBumpCancel(values, input, false, n, k, ba, cancel)
	} else {
		err = fourierCancel(values, input, false, n, k, cancel)
	}
	if err != nil {
		return PolValues{}, err
	}

	completed = true
	return PolValues{
		K:                k,
		N:                n,
		Values:           values,
		pooledBacking:    valbits,
		pooledBackingPtr: valPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
	}, nil
}

// InvTransform reconstructs p (modulo X^K - 1) from its
// values at θ^i for i = 0..K-1.
func (v *PolValues) InvTransform() (Poly, error) {
	return v.invTransform(defaultPoolAllocator, nil)
}

// InvTransformContext reconstructs p while honoring per-call ctx cancellation.
func (v *PolValues) InvTransformContext(ctx context.Context) (Poly, error) {
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return Poly{}, err
	}
	defer stop()
	p, err := v.invTransform(defaultPoolAllocator, cancel)
	if err != nil && isCanceled(cancel) {
		return Poly{}, nttContextErr(ctx)
	}
	return p, err
}

// InvTransformWithBump reconstructs p (modulo X^K - 1) from its values,
// using a bump allocator for temporary allocations.
func (v *PolValues) InvTransformWithBump(ba *BumpAllocator) (Poly, error) {
	return v.invTransform(ba, nil)
}

// InvTransformWithBumpContext reconstructs p using ba while honoring per-call
// context cancellation inside FFT recursion.
func (v *PolValues) InvTransformWithBumpContext(ctx context.Context, ba *BumpAllocator) (Poly, error) {
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return Poly{}, err
	}
	defer stop()
	p, err := v.invTransform(ba, cancel)
	if err != nil && isCanceled(cancel) {
		return Poly{}, nttContextErr(ctx)
	}
	return p, err
}

func (v *PolValues) invTransform(alloc tempAllocator, cancel *atomic.Bool) (Poly, error) {
	if isCanceled(cancel) {
		return Poly{}, context.Canceled
	}
	k, n := v.K, v.N
	K := 1 << k
	wordCount := (n + 1) * K

	pbitsPtr, pbits := acquireWordSliceUnsafePtr(wordCount)
	pPtr, p := acquireFermatSlicePtr(K)
	defer releaseFermatSlicePtr(pPtr)

	var aPtr *[]nat
	var a []nat
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(pbitsPtr)
			if aPtr != nil {
				releaseNatSlicePtr(aPtr)
			}
		}
	}()
	for i := 0; i < K; i++ {
		p[i] = fermat(pbits[i*(n+1) : (i+1)*(n+1)])
	}

	var err error
	if ba, ok := alloc.(*BumpAllocator); ok {
		mark := ba.save()
		defer ba.restore(mark)
		err = fourierWithBumpCancel(p, v.Values, true, n, k, ba, cancel)
	} else {
		err = fourierCancel(p, v.Values, true, n, k, cancel)
	}
	if err != nil {
		return Poly{}, err
	}

	aPtr, a = acquireNatSlicePtr(K)
	normalizeInvTransform(a, p, k, n)

	completed = true
	return Poly{
		K:                k,
		M:                0,
		A:                a,
		pooledBacking:    pbits,
		pooledBackingPtr: pbitsPtr,
		pooledA:          true,
		pooledAPtr:       aPtr,
	}, nil
}

// normalizeInvTransformRange divides p[lo:hi] by 2^k in place and records each
// residue as a nat view in a[lo:hi].
func normalizeInvTransformRange(a []nat, p []fermat, lo, hi int, k uint) {
	for i := lo; i < hi; i++ {
		p[i].divByPow2(k)
		a[i] = nat(p[i])
	}
}

func normalizeInvTransformStealWorker(a []nat, p []fermat, k uint, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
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
		normalizeInvTransformRange(a, p, lo, hi, k)
	}
}

// normalizeInvTransform divides every residue in p by 2^k in place and assigns
// a[i] = nat(p[i]), parallelizing via dynamic work-stealing across
// maxFFTWorkers() once K*(n+1) reaches reconstructionMinParallelWords (PERF-16).
func normalizeInvTransform(a []nat, p []fermat, k uint, n int) {
	K := len(p)
	workers := maxFFTWorkers()
	if K*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		normalizeInvTransformRange(a, p, 0, K, k)
		return
	}
	if workers > K {
		workers = K
	}
	block := computeStealBlock(K, workers, n+1, 6)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(K, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go normalizeInvTransformStealWorker(a, p, k, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		normalizeInvTransformRange(a, p, 0, firstHi, k)
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			normalizeInvTransformRange(a, p, lo, hi, k)
		}
	}()
	ps.finishAndRepanic(rSync)
}

// NTransform evaluates p at θω^i for i = 0...K-1, where
// θ is a (2K)-th primitive root of unity in Z/(b^n+1)Z
// and ω = θ².
//
// Test oracle: retained as a cross-validation reference (audit OVR-10).
func (p *Poly) NTransform(n int) (PolValues, error) {
	k := p.K
	if len(p.A) >= 1<<k {
		panic("Transform: len(p.A) >= 1<<k")
	}
	θshift := (n * _W) >> k
	wordCount := (n + 1) << k
	tbitsPtr, tbits := acquireWordSlicePtr(wordCount)
	defer releaseWordSlicePtr(tbitsPtr)

	K := 1 << k
	twistedPtr, twisted := acquireFermatSlicePtr(K)
	defer releaseFermatSlicePtr(twistedPtr)

	srcPtr, src := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(srcPtr)

	for i := range twisted {
		twisted[i] = fermat(tbits[i*(n+1) : (i+1)*(n+1)])
		if i < len(p.A) {
			twistChunkIntoFermat(twisted[i], p.A[i], n, θshift*i, src)
		}
	}

	valPtr, valbits := acquireWordSliceUnsafePtr(wordCount)
	valsPtr, values := acquireFermatSlicePtr(K)
	for i := range values {
		values[i] = fermat(valbits[i*(n+1) : (i+1)*(n+1)])
	}
	if err := fourier(values, twisted, false, n, k); err != nil {
		releaseWordSlicePtr(valPtr)
		releaseFermatSlicePtr(valsPtr)
		return PolValues{}, fmt.Errorf("NTransform: forward fourier failed: %w", err)
	}
	return PolValues{
		K:                k,
		N:                n,
		Values:           values,
		pooledBacking:    valbits,
		pooledBackingPtr: valPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
	}, nil
}

// InvNTransform reconstructs a polynomial from its values at
// roots of x^K+1. The M field of the returned polynomial is unspecified.
//
// Test oracle: pairs with NTransform as a round-trip cross-validation
// reference (audit OVR-10). Uses pooled buffers so repeated calls do not
// churn the heap (ANOM-15).
func (v *PolValues) InvNTransform() (Poly, error) {
	k := v.K
	n := v.N
	K := 1 << k
	θshift := (n * _W) >> k
	wordCount := (n + 1) << k

	qbitsPtr, qbits := acquireWordSliceUnsafePtr(wordCount)
	qPtr, q := acquireFermatSlicePtr(K)
	defer releaseFermatSlicePtr(qPtr)
	for i := range q {
		q[i] = fermat(qbits[i*(n+1) : (i+1)*(n+1)])
	}
	if err := fourier(q, v.Values, true, n, k); err != nil {
		releaseWordSlicePtr(qbitsPtr)
		return Poly{}, fmt.Errorf("InvNTransform: inverse fourier failed: %w", err)
	}

	uPtr, u := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(uPtr)
	aPtr, a := acquireNatSlicePtr(K)
	for i := range q {
		u.Shift(q[i], -int(k)-i*θshift) // #nosec G115 -- k is an FFT level (< 64 by construction), so int(k) cannot overflow
		copy(q[i], u)
		a[i] = nat(q[i])
	}
	return Poly{
		K:                k,
		M:                0,
		A:                a,
		pooledBacking:    qbits,
		pooledBackingPtr: qbitsPtr,
		pooledA:          true,
		pooledAPtr:       aPtr,
	}, nil
}

// twistRange multiplies coefficients coeffs[lo:hi] by θ^i = 2^(i*thetaShift)
// modulo 2^(n*_W)+1 into twisted[lo:hi], using twistChunkIntoFermat to avoid
// redundant full-width copies when len(coeffs[i]) <= n (PERF-16).
func twistRange(twisted []fermat, coeffs []nat, lo, hi, thetaShift, n int, src fermat) {
	numCoeffs := len(coeffs)
	for i := lo; i < hi; i++ {
		if i >= numCoeffs {
			clear(twisted[i])
			continue
		}
		twistChunkIntoFermat(twisted[i], coeffs[i], n, thetaShift*i, src)
	}
}

func twistStealWorker(twisted []fermat, coeffs []nat, thetaShift, n int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	srcPtr, src := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(srcPtr)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		twistRange(twisted, coeffs, lo, hi, thetaShift, n, src)
	}
}

// twistWithBump twists coeffs by powers of θ into twisted using dynamic
// work-stealing across maxFFTWorkers() (PERF-16).
func twistWithBump(twisted []fermat, coeffs []nat, thetaShift, n int, ba *BumpAllocator) {
	K := len(twisted)
	src := ba.allocFermatUnsafe(n)
	workers := maxFFTWorkers()
	if K*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		twistRange(twisted, coeffs, 0, K, thetaShift, n, src)
		return
	}
	if workers > K {
		workers = K
	}
	block := computeStealBlock(K, workers, n+1, 6)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(K, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go twistStealWorker(twisted, coeffs, thetaShift, n, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		twistRange(twisted, coeffs, 0, firstHi, thetaShift, n, src)
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			twistRange(twisted, coeffs, lo, hi, thetaShift, n, src)
		}
	}()
	ps.finishAndRepanic(rSync)
}

// ntransformWithBump evaluates p at θω^i for i = 0..K-1 using a bump allocator
// for temporary buffers and pooled storage for the returned PolValues.
func (p *Poly) ntransformWithBump(n int, ba *BumpAllocator) (PolValues, error) {
	k := p.K
	K := 1 << k
	if len(p.A) > K {
		return PolValues{}, fmt.Errorf("ntransformWithBump: len(p.A)=%d exceeds 1<<%d", len(p.A), k)
	}
	if (n*_W)&(K-1) != 0 {
		return PolValues{}, fmt.Errorf("ntransformWithBump: %d*_W is not divisible by 1<<%d", n, k)
	}
	thetaShift := (n * _W) >> k

	mark := ba.save()
	defer ba.restore(mark)

	twisted, _, cleanup := ba.allocFermatSliceUnsafe(K, n)
	defer cleanup()
	twistWithBump(twisted, p.A, thetaShift, n, ba)

	wordCount := (n + 1) * K
	valPtr, valbits := acquireWordSliceUnsafePtr(wordCount)
	valsPtr, values := acquireFermatSlicePtr(K)
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(valPtr)
			releaseFermatSlicePtr(valsPtr)
		}
	}()
	for i := 0; i < K; i++ {
		values[i] = fermat(valbits[i*(n+1) : (i+1)*(n+1)])
	}
	if err := fourierWithBump(values, twisted, false, n, k, ba); err != nil {
		return PolValues{}, fmt.Errorf("ntransformWithBump: forward fourier failed: %w", err)
	}
	completed = true
	return PolValues{
		K:                k,
		N:                n,
		Values:           values,
		pooledBacking:    valbits,
		pooledBackingPtr: valPtr,
		pooledValues:     true,
		pooledValuesPtr:  valsPtr,
	}, nil
}

// untwistRange divides q[lo:hi] by K = 2^k and untwists by θ^(-i) modulo
// 2^(n*_W)+1, recording each normalized residue as a nat view in a[lo:hi].
func untwistRange(a []nat, q []fermat, lo, hi int, k uint, thetaShift int, u fermat) {
	for i := lo; i < hi; i++ {
		if i == 0 && k < uint(_W) {
			q[0].divByPow2(k)
			a[0] = nat(q[0])
			continue
		}
		u.Shift(q[i], -int(k)-i*thetaShift) // #nosec G115 -- k is bounded by FFT level (< 64)
		copy(q[i], u)
		a[i] = nat(q[i])
	}
}

func untwistStealWorker(a []nat, q []fermat, k uint, thetaShift, n int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	uPtr, u := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(uPtr)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		untwistRange(a, q, lo, hi, k, thetaShift, u)
	}
}

// untwistWithBump normalizes and untwists every residue of q using dynamic
// work-stealing across maxFFTWorkers() (PERF-16).
func untwistWithBump(a []nat, q []fermat, k uint, thetaShift, n int, ba *BumpAllocator) {
	K := len(q)
	u := ba.allocFermatUnsafe(n)
	workers := maxFFTWorkers()
	if K*(n+1) < reconstructionMinParallelWords || workers <= 1 {
		untwistRange(a, q, 0, K, k, thetaShift, u)
		return
	}
	if workers > K {
		workers = K
	}
	block := computeStealBlock(K, workers, n+1, 6)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(K, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go untwistStealWorker(a, q, k, thetaShift, n, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		untwistRange(a, q, 0, firstHi, k, thetaShift, u)
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			untwistRange(a, q, lo, hi, k, thetaShift, u)
		}
	}()
	ps.finishAndRepanic(rSync)
}

// invNTransformWithBump reconstructs a polynomial modulo X^K+1 from its
// evaluations at θω^i using a bump allocator for scratch and pooled storage
// for the returned Poly.
func (v *PolValues) invNTransformWithBump(ba *BumpAllocator) (Poly, error) {
	k, n := v.K, v.N
	K := 1 << k
	if (n*_W)&(K-1) != 0 {
		return Poly{}, fmt.Errorf("invNTransformWithBump: %d*_W is not divisible by 1<<%d", n, k)
	}
	thetaShift := (n * _W) >> k

	mark := ba.save()
	defer ba.restore(mark)

	wordCount := (n + 1) * K
	qbitsPtr, qbits := acquireWordSliceUnsafePtr(wordCount)
	qPtr, q := acquireFermatSlicePtr(K)
	defer releaseFermatSlicePtr(qPtr)

	var aPtr *[]nat
	var a []nat
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(qbitsPtr)
			if aPtr != nil {
				releaseNatSlicePtr(aPtr)
			}
		}
	}()

	for i := 0; i < K; i++ {
		q[i] = fermat(qbits[i*(n+1) : (i+1)*(n+1)])
	}
	if err := fourierWithBump(q, v.Values, true, n, k, ba); err != nil {
		return Poly{}, fmt.Errorf("invNTransformWithBump: inverse fourier failed: %w", err)
	}

	aPtr, a = acquireNatSlicePtr(K)
	untwistWithBump(a, q, k, thetaShift, n, ba)
	completed = true
	return Poly{
		K:                k,
		M:                0,
		A:                a,
		pooledBacking:    qbits,
		pooledBackingPtr: qbitsPtr,
		pooledA:          true,
		pooledAPtr:       aPtr,
	}, nil
}

// pointwiseMinParallelWords gates the parallel pointwise path: below this
// total output size (K*(n+1) words) goroutine dispatch and pool traffic
// cost more than the coefficient multiplications they spread.
const pointwiseMinParallelWords = 1 << 16

func runPointwiseStealWorker(n int, body func(i int, buf fermat), sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	fp, buf := acquireFermatPtr(8*n + 1)
	defer releaseFermatPtr(fp)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		for i := lo; i < hi; i++ {
			body(i, buf)
		}
	}
}

// runPointwise executes body(i, buf) for every i in [0, count) with an
// 8*n+1-word fermat scratch buffer. Retained for custom pointwise callers and
// tests (TestRunPointwiseVisitsEveryIndexExactlyOnce); PolValues.mul and
// PolValues.sqr use the zero-closure runPointwiseMulSlices /
// runPointwiseSqrSlices helpers below (PERF-16).
func runPointwise(count, n int, alloc tempAllocator, body func(i int, buf fermat)) {
	workers := maxFFTWorkers()
	if count*(n+1) < pointwiseMinParallelWords || workers <= 1 {
		if ba, ok := alloc.(*BumpAllocator); ok {
			mark := ba.save()
			defer ba.restore(mark)
		}
		buf, cleanup := alloc.allocFermatTemp(8 * n)
		defer cleanup()
		for i := 0; i < count; i++ {
			body(i, buf)
		}
		return
	}
	if workers > count {
		workers = count
	}
	block := computeStealBlock(count, workers, n+1, 8)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go runPointwiseStealWorker(n, body, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		if ba, ok := alloc.(*BumpAllocator); ok {
			mark := ba.save()
			defer ba.restore(mark)
		}
		buf, cleanup := alloc.allocFermatTemp(8 * n)
		defer cleanup()
		for i := 0; i < firstHi; i++ {
			body(i, buf)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			for i := lo; i < hi; i++ {
				body(i, buf)
			}
		}
	}()
	ps.finishAndRepanic(rSync)
}

// pointwiseScratch holds per-worker scratch resources by value so releasing
// them via defer ws.release() incurs zero heap-escaping closures (PERF-16).
type pointwiseScratch struct {
	scratch    fermat
	scratchPtr *fermat
	workerBa   *BumpAllocator
	callerBa   *BumpAllocator
	mark       bumpMark
	ownedBa    bool
}

func (ws *pointwiseScratch) release() {
	if ws.ownedBa {
		ReleaseBumpAllocator(ws.workerBa)
		ws.workerBa = nil
		ws.ownedBa = false
	}
	if ws.callerBa != nil {
		ws.callerBa.restore(ws.mark)
		ws.callerBa = nil
	}
	if ws.scratchPtr != nil {
		releaseFermatPtr(ws.scratchPtr)
		ws.scratchPtr = nil
	}
}

// acquirePointwiseWorkerScratch acquires per-worker scratch once for all stolen
// residues in runPointwiseMulSlices / runPointwiseSqrSlices without allocating
// a cleanup closure:
//   - when recursive negacyclic Fermat applies (n > threshold): one reusable
//     BumpAllocator sized to negBumpCap (0 word-pool round-trips per residue);
//   - otherwise: one exact (2*n+2)-word fermat scratch (4x smaller than 8*n)
//     (PERF-16).
func acquirePointwiseWorkerScratch(n int, callerBa *BumpAllocator, isSqr bool) pointwiseScratch {
	thresh := getFermatRecursiveFFTThreshold()
	if isSqr {
		thresh = getFermatRecursiveFFTSqrThreshold()
	}
	if n > thresh {
		if _, _, _, negBumpCap, ok := selectNegacyclicFFTParams(n); ok {
			if callerBa != nil && callerBa.Remaining() >= negBumpCap {
				return pointwiseScratch{
					workerBa: callerBa,
					callerBa: callerBa,
					mark:     callerBa.save(),
				}
			}
			return pointwiseScratch{
				workerBa: AcquireBumpAllocator(negBumpCap),
				ownedBa:  true,
			}
		}
		return pointwiseScratch{}
	}
	need := 2*n + 2
	if callerBa != nil && callerBa.Remaining() >= need {
		mark := callerBa.save()
		return pointwiseScratch{
			scratch:  fermat(callerBa.AllocUnsafe(need)),
			workerBa: callerBa,
			callerBa: callerBa,
			mark:     mark,
		}
	}
	fp, buf := acquireFermatUnsafePtr(need)
	return pointwiseScratch{
		scratch:    buf,
		scratchPtr: fp,
	}
}

func pointwiseMulStealWorker(dst, x, y []fermat, n int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	ws := acquirePointwiseWorkerScratch(n, nil, false)
	defer ws.release()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		for i := lo; i < hi; i++ {
			ws.scratch.mulToWithBump(dst[i], x[i], y[i], ws.workerBa)
		}
	}
}

func pointwiseSqrStealWorker(dst, x []fermat, n int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	ws := acquirePointwiseWorkerScratch(n, nil, true)
	defer ws.release()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		for i := lo; i < hi; i++ {
			ws.scratch.sqrToWithBump(dst[i], x[i], ws.workerBa)
		}
	}
}

// runPointwiseMulSlices computes dst[i] = x[i] * y[i] mod (2^(n*_W)+1) across
// [0, len(dst)) with zero closures, exact (2*n+2)-word or bump-hosted scratch,
// and dynamic work-stealing across maxFFTWorkers() (PERF-16).
func runPointwiseMulSlices(dst, x, y []fermat, n int, alloc tempAllocator) {
	count := len(dst)
	ba, _ := alloc.(*BumpAllocator)
	workers := maxFFTWorkers()
	if count*(n+1) < pointwiseMinParallelWords || workers <= 1 {
		ws := acquirePointwiseWorkerScratch(n, ba, false)
		defer ws.release()
		for i := 0; i < count; i++ {
			ws.scratch.mulToWithBump(dst[i], x[i], y[i], ws.workerBa)
		}
		return
	}
	if workers > count {
		workers = count
	}
	block := computeStealBlock(count, workers, n+1, 16)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go pointwiseMulStealWorker(dst, x, y, n, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		ws := acquirePointwiseWorkerScratch(n, ba, false)
		defer ws.release()
		for i := 0; i < firstHi; i++ {
			ws.scratch.mulToWithBump(dst[i], x[i], y[i], ws.workerBa)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			for i := lo; i < hi; i++ {
				ws.scratch.mulToWithBump(dst[i], x[i], y[i], ws.workerBa)
			}
		}
	}()
	ps.finishAndRepanic(rSync)
}

// runPointwiseSqrSlices computes dst[i] = x[i]^2 mod (2^(n*_W)+1) across
// [0, len(dst)) with zero closures, exact (2*n+2)-word or bump-hosted scratch,
// and dynamic work-stealing across maxFFTWorkers() (PERF-16).
func runPointwiseSqrSlices(dst, x []fermat, n int, alloc tempAllocator) {
	count := len(dst)
	ba, _ := alloc.(*BumpAllocator)
	workers := maxFFTWorkers()
	if count*(n+1) < pointwiseMinParallelWords || workers <= 1 {
		ws := acquirePointwiseWorkerScratch(n, ba, true)
		defer ws.release()
		for i := 0; i < count; i++ {
			ws.scratch.sqrToWithBump(dst[i], x[i], ws.workerBa)
		}
		return
	}
	if workers > count {
		workers = count
	}
	block := computeStealBlock(count, workers, n+1, 16)

	ps := acquireParallelSteal(nil)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(count, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go pointwiseSqrStealWorker(dst, x, n, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		ws := acquirePointwiseWorkerScratch(n, ba, true)
		defer ws.release()
		for i := 0; i < firstHi; i++ {
			ws.scratch.sqrToWithBump(dst[i], x[i], ws.workerBa)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			for i := lo; i < hi; i++ {
				ws.scratch.sqrToWithBump(dst[i], x[i], ws.workerBa)
			}
		}
	}()
	ps.finishAndRepanic(rSync)
}

// Mul returns the pointwise product of v and q.
func (v *PolValues) Mul(q *PolValues) (PolValues, error) {
	return v.mul(q, defaultPoolAllocator)
}

// MulWithBump returns the pointwise product of v and q, using a bump allocator
// for temporary buffers.
func (v *PolValues) MulWithBump(q *PolValues, ba *BumpAllocator) (PolValues, error) {
	return v.mul(q, ba)
}

// MulInPlaceWithBump computes the pointwise product v[i] = v[i] * q[i]
// mod (2^(N*_W)+1) directly in place without allocating a third PolValues.
// Callers must hold exclusive ownership of v (never a cache-shared PolValues).
func (v *PolValues) MulInPlaceWithBump(q *PolValues, ba *BumpAllocator) {
	runPointwiseMulSlices(v.Values, v.Values, q.Values, v.N, ba)
}

func (v *PolValues) mul(q *PolValues, alloc tempAllocator) (PolValues, error) {
	n := v.N
	K := len(v.Values)
	var r PolValues
	r.K, r.N = v.K, v.N

	valsPtr, vals := acquireFermatSlicePtr(K)
	wordCount := K * (n + 1)
	bitsPtr, bitsBuf := acquireWordSliceUnsafePtr(wordCount)
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(bitsPtr)
			releaseFermatSlicePtr(valsPtr)
		}
	}()
	for i := 0; i < K; i++ {
		vals[i] = bitsBuf[i*(n+1) : (i+1)*(n+1)]
	}

	runPointwiseMulSlices(vals, v.Values, q.Values, n, alloc)

	completed = true
	r.Values = vals
	r.pooledBacking = bitsBuf
	r.pooledBackingPtr = bitsPtr
	r.pooledValues = true
	r.pooledValuesPtr = valsPtr
	return r, nil
}

// Sqr returns the pointwise square of v (v[i] * v[i] for each i).
func (v *PolValues) Sqr() (PolValues, error) {
	return v.sqr(defaultPoolAllocator)
}

// SqrWithBump returns the pointwise square of v, using a bump allocator
// for temporary buffers.
func (v *PolValues) SqrWithBump(ba *BumpAllocator) (PolValues, error) {
	return v.sqr(ba)
}

// SqrInPlace computes the pointwise square v[i] = v[i]^2 mod (2^(N*_W)+1)
// directly in place using pooled temporary buffers without allocating a second
// PolValues. Callers must hold exclusive ownership of v (never a cache-shared
// PolValues).
func (v *PolValues) SqrInPlace() {
	runPointwiseSqrSlices(v.Values, v.Values, v.N, defaultPoolAllocator)
}

// SqrInPlaceWithBump computes the pointwise square v[i] = v[i]^2
// mod (2^(N*_W)+1) directly in place without allocating a second PolValues.
// Callers must hold exclusive ownership of v (never a cache-shared PolValues).
func (v *PolValues) SqrInPlaceWithBump(ba *BumpAllocator) {
	runPointwiseSqrSlices(v.Values, v.Values, v.N, ba)
}

func (v *PolValues) sqr(alloc tempAllocator) (PolValues, error) {
	n := v.N
	K := len(v.Values)
	var r PolValues
	r.K, r.N = v.K, v.N

	valsPtr, vals := acquireFermatSlicePtr(K)
	wordCount := K * (n + 1)
	bitsPtr, bitsBuf := acquireWordSliceUnsafePtr(wordCount)
	completed := false
	defer func() {
		if !completed {
			releaseWordSlicePtr(bitsPtr)
			releaseFermatSlicePtr(valsPtr)
		}
	}()
	for i := 0; i < K; i++ {
		vals[i] = bitsBuf[i*(n+1) : (i+1)*(n+1)]
	}

	runPointwiseSqrSlices(vals, v.Values, n, alloc)

	completed = true
	r.Values = vals
	r.pooledBacking = bitsBuf
	r.pooledBackingPtr = bitsPtr
	r.pooledValues = true
	r.pooledValuesPtr = valsPtr
	return r, nil
}

// Clone creates a deep copy of PolValues to allow safe concurrent usage.
// Test oracle: retained for tests that need an independent copy (audit OVR-10).
func (v *PolValues) Clone() PolValues {
	K := len(v.Values)
	n := v.N
	wordCount := K * (n + 1)

	bitsBuf := make([]big.Word, wordCount)
	values := make([]fermat, K)

	for i := 0; i < K; i++ {
		values[i] = fermat(bitsBuf[i*(n+1) : (i+1)*(n+1)])
		copy(values[i], v.Values[i])
	}

	return PolValues{
		K:      v.K,
		N:      v.N,
		Values: values,
	}
}
