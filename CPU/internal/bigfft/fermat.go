// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), file fermat.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the fermat type (arithmetic modulo 2^n+1) and its
// String, norm, Shift, ShiftHalf, Add, Sub and Mul methods, and basicMul,
// which upstream marks as copied from math/big.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): the *Safe error-returning wrappers, Sqr and
// basicSqr, the shared reduce step, the smallMulThreshold constant, rewritten
// carry handling and panic messages in norm, Shift and Mul, inlineable
// in-place carry helpers, direct chunk twisting, and bump-hosted recursive
// negacyclic FFT multiplication/squaring.

package bigfft

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"sync/atomic"
)

// ─────────────────────────────────────────────────────────────────────────────
// Error-returning wrappers (audit R3.8)
//
// The Mul, Sqr, Add, Sub and Shift methods below panic on size mismatches.
// The *Safe wrappers return a structured error on size mismatch instead of
// panicking, while preserving the panic-based fast path used inside the
// package. Internal post-condition panics (e.g. "len(z) > 2n+1", "unexpected
// carry after normalization") are NOT converted (ADR-0002).
// ─────────────────────────────────────────────────────────────────────────────

// smallMulThreshold is the number of words below which basicMul is used
// instead of big.Int.Mul for fermat multiplication.
const smallMulThreshold = 30

// defaultFermatRecursiveFFTThreshold is the default residue size (in words)
// above which fermat.Mul switches from math/big Karatsuba + reduceTo to
// bump-hosted negacyclic FFT. defaultFermatRecursiveFFTSqrThreshold sets the
// squaring threshold separately (recalibrated via BenchmarkFermatRecursiveVsKaratsuba
// so F(1B) k=15 residues at n=768 take recursive negacyclic FFT squaring).
const (
	defaultFermatRecursiveFFTThreshold    = 704
	defaultFermatRecursiveFFTSqrThreshold = 704
)

// fermatRecursiveFFTThresholdOverride, when positive, overrides the recursive
// FFT activation threshold in fermat.mulTo and fermat.sqrTo. Held in an
// atomic.Int64 so unit tests can exercise both recursive paths on small
// residues without mutating outer fftThreshold or racing with readers
// (REQ-PERF-09, PERF-13).
var fermatRecursiveFFTThresholdOverride atomic.Int64

// getFermatRecursiveFFTThreshold returns the residue size (in words) above
// which fermat.Mul switches from math/big Karatsuba + reduceTo to recursive
// FFT multiplication in O(n log n log log n) (PERF-16).
func getFermatRecursiveFFTThreshold() int {
	if v := int(fermatRecursiveFFTThresholdOverride.Load()); v > 0 {
		return v
	}
	return defaultFermatRecursiveFFTThreshold
}

// getFermatRecursiveFFTSqrThreshold returns the residue size (in words) above
// which fermat.Sqr switches from math/big Karatsuba + reduceTo to recursive
// FFT squaring.
func getFermatRecursiveFFTSqrThreshold() int {
	if v := int(fermatRecursiveFFTThresholdOverride.Load()); v > 0 {
		return v
	}
	return defaultFermatRecursiveFFTSqrThreshold
}

// setFermatRecursiveFFTThresholdOverride sets (when v > 0) or clears (when
// v <= 0) the test override for getFermatRecursiveFFTThreshold.
func setFermatRecursiveFFTThresholdOverride(v int) {
	fermatRecursiveFFTThresholdOverride.Store(int64(v))
}

// Arithmetic modulo 2^n+1.

// fermat represents a number modulo 2^(w*_W) + 1 as a slice of length w+1.
// The last word is zero or one. A number has at most two representatives
// satisfying the 0-1 last word constraint.
type fermat nat

func (z fermat) String() string { return nat(z).String() }

// addVWInPlace adds c to z in place and returns the carry out. Because
// carries almost always terminate at word 0 or 1, this inlineable loop avoids
// a linkname call and an O(n) pass on the common path (PERF-16).
func addVWInPlace(z []Word, c Word) Word {
	for i := range z {
		s, cc := bits.Add(uint(z[i]), uint(c), 0)
		z[i] = Word(s)
		if cc == 0 {
			return 0
		}
		c = Word(cc)
	}
	return c
}

// subVWInPlace subtracts b from z in place, exiting immediately once the
// borrow clears (PERF-16).
func subVWInPlace(z []Word, b Word) {
	for i := range z {
		d, bb := bits.Sub(uint(z[i]), uint(b), 0)
		z[i] = Word(d)
		if bb == 0 {
			return
		}
		b = Word(bb)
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
	// z[0] < z[n]: subtract c with early-exit borrow propagation.
	subVWInPlace(z, c)
	if c > 1 {
		z[n] -= c - 1
	}
	// Add back c.
	if z[n] == 1 {
		z[n] = 0
		return
	}
	addVWInPlace(z, 1)
}

// divByPow2 divides z by 2^k modulo 2^(n*_W)+1 in place, where n = len(z)-1
// and k < _W. Because 2^(-k) ≡ -2^(n*_W - k) (mod 2^(n*_W)+1), shifting z right
// by k bits turns the low k remainder bits into a single word subtracted at
// position n-1, eliminating the temporary buffer and copy previously required
// by (*PolValues).invTransform (PERF-04, ANOM-10).
func (z fermat) divByPow2(k uint) {
	if k == 0 {
		z.norm()
		return
	}
	n := len(z) - 1
	rem := shrVU(z, z, k)
	if rem != 0 {
		d, borrow := bits.Sub(uint(z[n-1]), uint(rem), 0)
		z[n-1] = big.Word(d)
		if borrow != 0 {
			switch {
			case z[n] > 0:
				z[n]--
			case z[0] < ^big.Word(0):
				z[0]++
			default:
				addVWInPlace(z, 1)
			}
		}
	}
	z.norm()
}

// Shift computes (x << k) mod (2^(n*_W)+1) into z.
// Precondition: z and x must have equal length and must not alias.
// Period reduction uses int64 so 32-bit platforms cannot overflow 2*n*_W
// (ANOM-15); small positive shifts (kw == 0 && !neg && x[n] == 0) take a
// single-pass shlVU fast path (PERF-16).
func (z fermat) Shift(x fermat, k int) {
	if len(z) != len(x) {
		panic("len(z) != len(x) in Shift")
	}
	n := len(x) - 1
	half := int64(n) * int64(_W)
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

	kw := int(k64 / int64(_W))
	kb := int(k64 % int64(_W))

	// Single-pass fast path for bit-only positive shifts when top word is zero:
	// avoids clear, copy, subVV, and an in-place shlVU pass (PERF-16).
	if kw == 0 && !neg && x[n] == 0 {
		z[n] = shlVU(z[:n], x[:n], uint(kb)) // #nosec G115 -- kb is in [1, _W-1]
		z.norm()
		return
	}

	z[n] = 1 // Add (-1)
	if !neg {
		// Shift left by kw words: x = a·2^(n-k) + b, x<<k = (b<<k) - a.
		// negVV writes 0 - x[n-kw:n] directly into z[:kw] without a prior clear.
		copy(z[kw:n], x[:n-kw])
		b := negVV(z[:kw], x[n-kw:n], 0)
		d, bw := bits.Sub(uint(z[kw]), uint(x[n]), uint(b))
		z[kw] = Word(d)
		if bw != 0 {
			if z[kw+1] > 0 {
				z[kw+1] -= Word(bw)
			} else {
				subVWInPlace(z[kw+1:], Word(bw))
			}
		}
	} else {
		// Shift left and negate, by kw words.
		copy(z[:kw], x[n-kw:n])
		d, bw := bits.Sub(uint(x[n]), uint(x[0]), 0)
		z[kw] = Word(d)
		b := negVV(z[kw+1:n], x[1:n-kw], Word(bw))
		z[n] -= b
	}
	// Add back 1.
	switch {
	case z[n] > 0:
		z[n]--
	case z[0] < ^big.Word(0):
		z[0]++
	default:
		addVWInPlace(z, 1)
	}
	if kb > 0 {
		shlVU(z, z, uint(kb)) // #nosec G115 -- kb is in [1, _W-1]
	}
	z.norm()
}

// twistChunkWrapped handles the wrapping branch of twistChunkIntoFermat where
// kw + len(chunk) > n: low words land at dst[kw:n] and high words fold
// negatively into dst[0:hiLen] via 2^(n*_W) ≡ -1.
func twistChunkWrapped(dst fermat, chunk nat, n, kw, kb int) {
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
	case dst[0] < ^big.Word(0):
		dst[0]++
	default:
		addVWInPlace(dst, 1)
	}
	if kb > 0 {
		shlVU(dst, dst, uint(kb)) // #nosec G115 -- kb in [1, _W-1]
	}
	dst.norm()
}

// twistChunkIntoFermat computes (chunk << shift) mod (2^(n*_W)+1) directly into
// dst without allocating or clearing an intermediate (n+1)-word source buffer
// when len(chunk) <= n and shift falls in [0, n*_W) (always true for forward
// negacyclic twists) (PERF-16). Falls back to dst.Shift via src otherwise.
func twistChunkIntoFermat(dst fermat, chunk nat, n, shift int, fallbackSrc fermat) {
	if len(dst) != n+1 {
		panic("len(z) != len(x) in Shift")
	}
	if len(chunk) == 0 {
		clear(dst)
		return
	}
	half := int64(n) * int64(_W)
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
			fp, tmp := acquireFermatUnsafePtr(n + 1)
			defer releaseFermatPtr(fp)
			fallbackSrc = tmp
		}
		written := copy(fallbackSrc, chunk)
		clear(fallbackSrc[written:])
		dst.Shift(fallbackSrc, shift)
		return
	}

	kw := int(k64 / int64(_W))
	kb := int(k64 % int64(_W))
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
	carry := shlVU(dst[kw:kw+clen], chunk, uint(kb)) // #nosec G115 -- kb in [1, _W-1]
	dst[kw+clen] = carry
	clear(dst[kw+clen+1:])
	if kw+clen == n && carry != 0 {
		dst.norm()
	}
}

// ShiftHalf shifts x by k/2 bits the left. Shifting by 1/2 bit
// is multiplication by sqrt(2) mod 2^n+1 which is 2^(3n/4) - 2^(n/4).
// A temporary buffer must be provided in tmp.
func (z fermat) ShiftHalf(x fermat, k int, tmp fermat) {
	n := len(z) - 1
	if k&1 == 0 {
		z.Shift(x, k/2)
		return
	}
	u := (k - 1) >> 1
	a := u + (3*_W/4)*n
	b := u + (_W/4)*n
	z.Shift(x, a)
	tmp.Shift(x, b)
	z.Sub(z, tmp)
}

// Add computes addition mod 2^n+1.
func (z fermat) Add(x, y fermat) fermat {
	if len(z) != len(x) {
		panic("Add: len(z) != len(x)")
	}
	if len(z) != len(y) {
		panic("Add: len(z) != len(y)")
	}
	addVV(z, x, y) // there cannot be a carry here.
	z.norm()
	return z
}

// Sub computes subtraction mod 2^n+1.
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
	// If b > 0, we need to subtract b<<n, which is the same as adding b.
	z[n] = x[n]
	if z[0] <= ^big.Word(0)-b {
		z[0] += b
	} else {
		addVWInPlace(z, b)
	}
	z.norm()
	return z
}

// fermatAddSub computes sumDst = (x + y) mod (2^(n*_W)+1) and
// diffDst = (x - y) mod (2^(n*_W)+1) in a single pass over x[:n] and y[:n].
// Safe when sumDst aliases x; sumDst and diffDst must not alias each other.
func fermatAddSub(sumDst, diffDst, x, y fermat) {
	if len(sumDst) != len(x) || len(diffDst) != len(x) || len(x) != len(y) {
		panic("fermatAddSub: mismatched operand lengths")
	}
	n := len(x) - 1
	xn := x[n]
	yn := y[n]
	c, b := addSubVV(sumDst[:n], diffDst[:n], x[:n], y[:n])

	sumDst[n] = xn + yn + c
	sumDst.norm()

	b += yn
	diffDst[n] = xn
	if diffDst[0] <= ^big.Word(0)-b {
		diffDst[0] += b
	} else {
		addVWInPlace(diffDst, b)
	}
	diffDst.norm()
}

// Mul computes x*y mod 2^(n*_W)+1 using z as scratch and returning the
// (n+1)-word reduced residue stored in z[:n+1].
func (z fermat) Mul(x, y fermat) fermat {
	return z.mulToWithBump(z, x, y, nil)
}

// mulTo computes x*y mod 2^(n*_W)+1 using z as scratch and writes the
// normalized (n+1)-word residue directly into dst, avoiding a trailing copy
// in PolValues.mul (PERF-04, ANOM-10). dst may alias z.
func (z fermat) mulTo(dst, x, y fermat) fermat {
	return z.mulToWithBump(dst, x, y, nil)
}

// mulToWithBump computes x*y mod 2^(n*_W)+1 into dst, reusing the caller's
// per-worker BumpAllocator for recursive negacyclic FFT when n exceeds
// getFermatRecursiveFFTThreshold() (PERF-16). If z has fewer than 2*n+2 words
// on the non-recursive fallback path, a temporary scratch is borrowed from
// fermatPools lazily.
func (z fermat) mulToWithBump(dst, x, y fermat, ba *BumpAllocator) fermat {
	if len(x) != len(y) {
		panic("Mul: len(x) != len(y)")
	}
	n := len(x) - 1
	if n > getFermatRecursiveFFTThreshold() && x[n] <= 1 && y[n] <= 1 {
		if res, ok := fermatRecursiveMulToWithBump(dst, x, y, n, ba); ok {
			return res
		}
	}
	scratch := z
	if len(scratch) < 2*n+2 {
		fp, tmp := acquireFermatUnsafePtr(2*n + 2)
		defer releaseFermatPtr(fp)
		scratch = tmp
	}
	var raw fermat
	if n < smallMulThreshold {
		raw = scratch[:2*n+2]
		basicMul(raw, x, y)
		raw = raw[:2*n+1]
	} else {
		var xi, yi, zi big.Int
		xi.SetBits(x)
		yi.SetBits(y)
		zi.SetBits(scratch)
		raw = fermat(zi.Mul(&xi, &yi).Bits())
	}
	return reduceTo(dst, raw, n, "Mul")
}

// reduceTo folds the raw product src (at most 2n+1 words) modulo 2^(n*_W)+1
// and writes the normalized (n+1)-word residue directly into dst (which may
// alias src[:n+1]). Shared tail of mulTo and sqrTo; who names the caller in
// the post-condition panic, whose exact text is a sentinel of
// fermatPostConditionPanics (fft.go) and must not change (ADR-0002).
func reduceTo(dst, src fermat, n int, who string) fermat {
	if len(src) > 2*n+1 {
		panic("len(z) > 2n+1")
	}
	dst = dst[:n+1]
	if len(src) <= n {
		// Short product: no modular folding needed.
		copy(dst, src)
		clear(dst[len(src):])
		return dst
	}
	var top big.Word
	if len(src) > 2*n {
		top = src[2*n]
	}
	var c2 big.Word
	if len(src) >= 2*n {
		c2 = subVV(dst[:n], src[:n], src[n:2*n])
	} else {
		m := len(src) - n
		c2 = subVV(dst[:m], src[:m], src[n:])
		c2 = subVW(dst[m:n], src[m:n], c2)
	}
	var c1 big.Word
	if top != 0 {
		c1 = addVWInPlace(dst[:n], top)
	}
	dst[n] = c1
	if c2 != 0 {
		if dst[0] < ^big.Word(0) {
			dst[0] += c2
		} else if c := addVWInPlace(dst, c2); c != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
	}
	dst.norm()
	return dst
}

// Sqr computes x*x mod 2^(n*_W)+1.
func (z fermat) Sqr(x fermat) fermat {
	return z.sqrToWithBump(z, x, nil)
}

// sqrTo computes x*x mod 2^(n*_W)+1 using z as scratch and writes the
// normalized (n+1)-word residue directly into dst (PERF-04, ANOM-10).
func (z fermat) sqrTo(dst, x fermat) fermat {
	return z.sqrToWithBump(dst, x, nil)
}

// sqrToWithBump computes x*x mod 2^(n*_W)+1 into dst, reusing ba for recursive
// negacyclic FFT squaring when n exceeds getFermatRecursiveFFTThreshold()
// (PERF-16).
func (z fermat) sqrToWithBump(dst, x fermat, ba *BumpAllocator) fermat {
	n := len(x) - 1
	if n > getFermatRecursiveFFTSqrThreshold() && x[n] <= 1 {
		if res, ok := fermatRecursiveSqrToWithBump(dst, x, n, ba); ok {
			return res
		}
	}
	scratch := z
	if len(scratch) < 2*n+2 {
		fp, tmp := acquireFermatUnsafePtr(2*n + 2)
		defer releaseFermatPtr(fp)
		scratch = tmp
	}
	var raw fermat
	if n < smallMulThreshold {
		raw = scratch[:2*n+2]
		basicSqr(raw, x)
		raw = raw[:2*n+1]
	} else {
		var xi, zi big.Int
		xi.SetBits(x)
		zi.SetBits(scratch)
		// Pass &xi for both operands so big.Int.Mul detects squaring.
		raw = fermat(zi.Mul(&xi, &xi).Bits())
	}
	return reduceTo(dst, raw, n, "Sqr")
}

// ─────────────────────────────────────────────────────────────────────────────
// Recursive Schönhage–Strassen FFT in Z/(2^(n*_W)+1)Z (REQ-PERF-09, PERF-13)
// ─────────────────────────────────────────────────────────────────────────────

// negacyclicTargetK returns the target FFT level k' for a negacyclic transform
// spanning n words (n*_W bits). Below fftSizeThreshold's ceiling it matches
// GetFFTParams(n); above it, k' grows as ~log2(sqrt(n*_W)) so recursive Fermat
// multiplication scales in O(n log n log log n) without saturating at k = 16.
func negacyclicTargetK(n int) uint {
	bits64 := int64(n) * int64(_W)
	if bits64 <= 0 {
		return 0
	}
	for i := range fftSizeThreshold {
		if fftSizeThreshold[i] > bits64 {
			return uint(i)
		}
	}
	k := uint((bits.Len64(uint64(bits64)) + 2) / 2)
	if k < uint(len(fftSizeThreshold)) {
		k = uint(len(fftSizeThreshold))
	}
	return k
}

// selectNegacyclicFFTParams checks whether an n-word Fermat modulus 2^(n*_W)+1
// admits an efficient word-aligned negacyclic convolution modulo X^K' + 1
// (over X = 2^(m'*_W) with K' = 2^k' dividing n).
func selectNegacyclicFFTParams(n int) (k uint, m, subN, bumpCap int, ok bool) {
	if n < 4 || int64(n) > math.MaxInt64/int64(_W) {
		return 0, 0, 0, 0, false
	}
	v2 := uint(bits.TrailingZeros(uint(n)))
	if v2 < 2 {
		return 0, 0, 0, 0, false
	}
	targetK := negacyclicTargetK(n)
	k = min(targetK, v2)
	if targetK-k > 2 || k >= uint(bits.UintSize-2) {
		return 0, 0, 0, 0, false
	}
	m = n >> k
	if m <= 0 {
		return 0, 0, 0, 0, false
	}

	bitsNeeded := int64(2)*int64(m)*int64(_W) + int64(k) + 1
	alignBits := int64(1) << k
	if alignBits < int64(_W) {
		alignBits = int64(_W)
	}
	nBits := ((bitsNeeded + alignBits - 1) / alignBits) * alignBits
	subN64 := nBits / int64(_W)
	if subN64 <= 0 || subN64 >= int64(n) || nBits > int64(math.MaxInt)/2 {
		return 0, 0, 0, 0, false
	}

	K := int64(1) << k
	// Exact BumpAllocator capacity covering both the fully bump-hosted
	// fermatNegacyclicMulInBump (3*K buffers + temps + scratch + norm/pos/neg)
	// and legacy ntransformWithBump/invNTransformWithBump callers with 0
	// heap fallbacks (PERF-16).
	coeffTerms := 3*K + 6
	if (subN64 + 1) > int64(math.MaxInt)/coeffTerms {
		return 0, 0, 0, 0, false
	}
	bumpCap64 := coeffTerms*(subN64+1) + 4*(int64(n)+1) + 64
	if bumpCap64 <= 0 || bumpCap64 > int64(math.MaxInt) {
		return 0, 0, 0, 0, false
	}
	return k, m, int(subN64), int(bumpCap64), true
}

// negateFermat computes -x mod (2^(n*_W)+1) into dst for a normalized (n+1)-word
// residue x. Safe when dst aliases x (REQ-PERF-09, PERF-13).
func negateFermat(dst, x fermat) fermat {
	n := len(x) - 1
	dst = dst[:n+1]
	if x[n] != 0 {
		// Normalized x with x[n] == 1 represents 2^(n*_W) ≡ -1, so -x ≡ 1.
		clear(dst)
		dst[0] = 1
		return dst
	}
	isZero := true
	for i := 0; i < n; i++ {
		if x[i] != 0 {
			isZero = false
			break
		}
	}
	if isZero {
		clear(dst)
		return dst
	}
	// For 1 <= x < 2^(n*_W), (2^(n*_W) + 1) - x = (^x[:n]) + 2.
	for i := 0; i < n; i++ {
		dst[i] = ^x[i]
	}
	dst[n] = addVWInPlace(dst[:n], 2)
	return dst
}

// normalizeFermatWithBump returns a normalized view of x without mutating x.
// When x[n] == 0 (the common case), x is already normalized and returned
// directly with zero copies (REQ-PERF-09, PERF-13).
func normalizeFermatWithBump(x fermat, ba *BumpAllocator) fermat {
	if x[len(x)-1] == 0 {
		return x
	}
	norm := ba.allocFermatUnsafe(len(x) - 1)
	copy(norm, x)
	norm.norm()
	return norm
}

// extractSignedCoeff decodes a normalized (subN+1)-word Fermat residue c into
// its signed magnitude under the bound |c_r| < 2^(subN*_W - 1): non-negative
// values occupy [0, 2^(subN*_W-1)) while negative values wrap into
// (2^(subN*_W-1), 2^(subN*_W)] and decode as (2^(subN*_W)+1) - c.
func extractSignedCoeff(c nat, subN int, magBuf []big.Word, who string) (mag nat, isNeg bool) {
	if c[subN] != 0 {
		magBuf[0] = 1
		return nat(magBuf[:1]), true
	}
	if c[subN-1]>>(_W-1) != 0 {
		for j := 0; j < subN; j++ {
			magBuf[j] = ^c[j]
		}
		if carry := addVWInPlace(magBuf, 2); carry != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
		return trim(nat(magBuf)), true
	}
	return trim(c[:subN]), false
}

// addShiftedModFermat adds mag * 2^(offset*_W) modulo 2^(n*_W)+1 by adding the
// low words into lowDst[offset:] and folding words at or above n into
// highDst[0:] via 2^(n*_W) ≡ -1.
func addShiftedModFermat(lowDst, highDst fermat, mag nat, offset, n int, who string) {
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

// recombineNegacyclicTo evaluates sum_{r=0}^{K'-1} c_r * 2^(r*m*_W) modulo
// 2^(n*_W)+1 into dst[:n+1] from a []nat coefficient slice.
func recombineNegacyclicTo(dst fermat, coeffs []nat, m, n, subN int, who string, ba *BumpAllocator) fermat {
	pos := ba.allocFermat(n)
	neg := ba.allocFermat(n)
	magBuf := ba.AllocUnsafe(subN)

	for r, c := range coeffs {
		mag, isNeg := extractSignedCoeff(c, subN, magBuf, who)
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
	return dst.Sub(pos, neg)
}

// recombineNegacyclicFermatsTo evaluates sum_{r=0}^{K'-1} c_r * 2^(r*m*_W)
// modulo 2^(n*_W)+1 directly from []fermat without allocating a []nat view
// (PERF-16).
func recombineNegacyclicFermatsTo(dst fermat, coeffs []fermat, m, n, subN int, who string, ba *BumpAllocator) fermat {
	pos := ba.allocFermat(n)
	neg := ba.allocFermat(n)
	magBuf := ba.AllocUnsafe(subN)

	for r, c := range coeffs {
		mag, isNeg := extractSignedCoeff(nat(c), subN, magBuf, who)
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
	return dst.Sub(pos, neg)
}

// twistFermatChunks twists the K m-word chunks of xNorm by θ^i directly into
// dst without allocating []nat headers or a temporary (subN+1)-word copy
// buffer (PERF-16).
func twistFermatChunks(dst []fermat, xNorm fermat, m, subN, thetaShift int) {
	K := len(dst)
	if K == 0 {
		return
	}
	// i == 0: θ^0 = 1, copy directly and clear unwritten tail.
	written := copy(dst[0], xNorm[:m])
	clear(dst[0][written:])
	for i := 1; i < K; i++ {
		twistChunkIntoFermat(dst[i], nat(xNorm[i*m:(i+1)*m]), subN, thetaShift*i, nil)
	}
}

// fourierNegacyclicInner runs a forward or inverse FFT for an inner negacyclic
// Fermat convolution, using zero-overhead fourierSequential when the transform
// sits below reconstructionMinParallelWords (always true for k=16 saturation
// residues) and fourierWithBump for gigantic single residues (PERF-16).
func fourierNegacyclicInner(dst, src []fermat, backward bool, subN int, k uint, tmp, tmp2 fermat, ba *BumpAllocator) {
	var err error
	if len(dst)*(subN+1) < reconstructionMinParallelWords {
		err = fourierSequential(dst, src, backward, subN, k, k, tmp, tmp2)
	} else {
		mark := ba.save()
		err = fourierWithBump(dst, src, backward, subN, k, ba)
		ba.restore(mark)
	}
	if err != nil {
		panic(err)
	}
}

// untwistFermatsDirect divides src[i] by 2^k and untwists by θ^(-i) directly
// into disjoint dst[i], avoiding the extra temporary buffer and copy(q[i], u)
// of in-place untwisting (PERF-16).
func untwistFermatsDirect(dst, src []fermat, k uint, thetaShift int) {
	K := len(src)
	if K == 0 {
		return
	}
	if k > math.MaxInt {
		panic("bigfft: FFT level k exceeds math.MaxInt")
	}
	negK := -int(k)
	if k < uint(_W) {
		copy(dst[0], src[0])
		dst[0].divByPow2(k)
	} else {
		dst[0].Shift(src[0], negK)
	}
	for i := 1; i < K; i++ {
		dst[i].Shift(src[i], negK-i*thetaShift)
	}
}

// fermatRecursiveMulToWithBump dispatches x*y mod (2^(n*_W)+1) to bump-hosted
// negacyclic FFT when selectNegacyclicFFTParams succeeds, or falls back to
// recursive cyclic FFT + reduceTo for arbitrary n (PERF-16).
func fermatRecursiveMulToWithBump(dst, x, y fermat, n int, ba *BumpAllocator) (res fermat, ok bool) {
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		if ba != nil && ba.Remaining() >= bumpCap {
			return fermatNegacyclicMulInBump(dst, x, y, n, k, m, subN, ba), true
		}
		localBa := AcquireBumpAllocator(bumpCap)
		defer ReleaseBumpAllocator(localBa)
		return fermatNegacyclicMulInBump(dst, x, y, n, k, m, subN, localBa), true
	}
	return fermatCyclicMulTo(dst, x, y, n)
}

// fermatRecursiveSqrToWithBump dispatches x*x mod (2^(n*_W)+1) to bump-hosted
// negacyclic FFT squaring when selectNegacyclicFFTParams succeeds, or falls
// back to recursive cyclic FFT squaring + reduceTo (PERF-16).
func fermatRecursiveSqrToWithBump(dst, x fermat, n int, ba *BumpAllocator) (res fermat, ok bool) {
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		if ba != nil && ba.Remaining() >= bumpCap {
			return fermatNegacyclicSqrInBump(dst, x, n, k, m, subN, ba), true
		}
		localBa := AcquireBumpAllocator(bumpCap)
		defer ReleaseBumpAllocator(localBa)
		return fermatNegacyclicSqrInBump(dst, x, n, k, m, subN, localBa), true
	}
	return fermatCyclicSqrTo(dst, x, n)
}

// fermatNegacyclicMulInBump computes x*y mod (2^(n*_W)+1) entirely inside ba
// via a K'-point negacyclic convolution in Z/(2^(subN*_W)+1)Z with zero global
// sync.Pool word/nat/fermat round-trips and zero closures (PERF-16).
func fermatNegacyclicMulInBump(dst, x, y fermat, n int, k uint, m, subN int, ba *BumpAllocator) fermat {
	mark := ba.save()
	defer ba.restore(mark)

	xNorm := normalizeFermatWithBump(x, ba)
	yNorm := normalizeFermatWithBump(y, ba)
	if xNorm[n] != 0 {
		return negateFermat(dst, yNorm)
	}
	if yNorm[n] != 0 {
		return negateFermat(dst, xNorm)
	}

	K := 1 << k
	thetaShift := (subN * _W) >> k
	twisted, _, _ := ba.allocFermatSliceUnsafe(K, subN)
	pv, _, _ := ba.allocFermatSliceUnsafe(K, subN)
	qv, _, _ := ba.allocFermatSliceUnsafe(K, subN)
	tmp := ba.allocFermatUnsafe(subN)
	tmp2 := ba.allocFermatUnsafe(subN)

	twistFermatChunks(twisted, xNorm, m, subN, thetaShift)
	fourierNegacyclicInner(pv, twisted, false, subN, k, tmp, tmp2, ba)

	twistFermatChunks(twisted, yNorm, m, subN, thetaShift)
	fourierNegacyclicInner(qv, twisted, false, subN, k, tmp, tmp2, ba)

	// Pointwise multiply pv[i] * qv[i] into disjoint twisted[i].
	if K*(subN+1) >= pointwiseMinParallelWords && maxFFTWorkers() > 1 {
		runPointwiseMulSlices(twisted, pv, qv, subN, ba)
	} else {
		scratch := fermat(ba.AllocUnsafe(2*subN + 2))
		for i := 0; i < K; i++ {
			scratch.mulToWithBump(twisted[i], pv[i], qv[i], ba)
		}
	}

	// Inverse FFT twisted -> pv, then untwist pv -> twisted (disjoint, 0 extra copy).
	fourierNegacyclicInner(pv, twisted, true, subN, k, tmp, tmp2, ba)
	untwistFermatsDirect(twisted, pv, k, thetaShift)

	return recombineNegacyclicFermatsTo(dst, twisted, m, n, subN, "Mul", ba)
}

// fermatNegacyclicSqrInBump computes x*x mod (2^(n*_W)+1) entirely inside ba
// using only two K'-element Fermat buffers (twisted and pv) with zero global
// sync.Pool word/nat/fermat round-trips and zero closures (PERF-16).
func fermatNegacyclicSqrInBump(dst, x fermat, n int, k uint, m, subN int, ba *BumpAllocator) fermat {
	mark := ba.save()
	defer ba.restore(mark)

	xNorm := normalizeFermatWithBump(x, ba)
	if xNorm[n] != 0 {
		dst = dst[:n+1]
		clear(dst)
		dst[0] = 1
		return dst
	}

	K := 1 << k
	thetaShift := (subN * _W) >> k
	twisted, _, _ := ba.allocFermatSliceUnsafe(K, subN)
	pv, _, _ := ba.allocFermatSliceUnsafe(K, subN)
	tmp := ba.allocFermatUnsafe(subN)
	tmp2 := ba.allocFermatUnsafe(subN)

	twistFermatChunks(twisted, xNorm, m, subN, thetaShift)
	fourierNegacyclicInner(pv, twisted, false, subN, k, tmp, tmp2, ba)

	// Pointwise square pv[i] into disjoint twisted[i].
	if K*(subN+1) >= pointwiseMinParallelWords && maxFFTWorkers() > 1 {
		runPointwiseSqrSlices(twisted, pv, subN, ba)
	} else {
		scratch := fermat(ba.AllocUnsafe(2*subN + 2))
		for i := 0; i < K; i++ {
			scratch.sqrToWithBump(twisted[i], pv[i], ba)
		}
	}

	fourierNegacyclicInner(pv, twisted, true, subN, k, tmp, tmp2, ba)
	untwistFermatsDirect(twisted, pv, k, thetaShift)

	return recombineNegacyclicFermatsTo(dst, twisted, m, n, subN, "Sqr", ba)
}

// fermatCyclicMulTo computes x*y mod (2^(n*_W)+1) via uncached cyclic FFT
// followed by reduceTo for arbitrary n where no near-optimal power of two
// divides n. Returns ok=false if cyclic FFT cannot strictly shrink n, letting
// mulTo fall back to math/big + reduceTo (REQ-PERF-09, PERF-13).
func fermatCyclicMulTo(dst, x, y fermat, n int) (res fermat, ok bool) {
	xNorm := x
	if x[n] != 0 {
		fp, xBuf := acquireFermatUnsafePtr(n + 1)
		defer releaseFermatPtr(fp)
		copy(xBuf, x)
		xBuf.norm()
		xNorm = xBuf
	}
	yNorm := y
	if y[n] != 0 {
		fp, yBuf := acquireFermatUnsafePtr(n + 1)
		defer releaseFermatPtr(fp)
		copy(yBuf, y)
		yBuf.norm()
		yNorm = yBuf
	}
	if xNorm[n] != 0 {
		return negateFermat(dst, yNorm), true
	}
	if yNorm[n] != 0 {
		return negateFermat(dst, xNorm), true
	}

	xTrim := trim(nat(xNorm[:n]))
	yTrim := trim(nat(yNorm[:n]))
	if len(xTrim) == 0 || len(yTrim) == 0 {
		dst = dst[:n+1]
		clear(dst)
		return dst, true
	}

	k, m := fftSize(xTrim, yTrim)
	subN := valueSize(k, m, 2)
	if subN >= n {
		return nil, false
	}

	ba := AcquireBumpAllocator(EstimateBumpCapacity(len(xTrim) + len(yTrim)))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(xTrim, k, m)
	defer xp.Release()
	yp := polyFromNatPooled(yTrim, k, m)
	defer yp.Release()
	rp, err := xp.MulWithBump(&yp, ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	rawPtr, rawBuf := acquireWordSliceUnsafePtr(len(rp.A)*rp.M + 1 + subN + 1)
	defer releaseWordSlicePtr(rawPtr)
	raw := rp.IntTo(rawBuf)
	return reduceTo(dst, fermat(raw), n, "Mul"), true
}

// fermatCyclicSqrTo computes x*x mod (2^(n*_W)+1) via uncached cyclic FFT
// squaring followed by reduceTo for arbitrary n where direct negacyclic FFT
// does not apply (REQ-PERF-09, PERF-13).
func fermatCyclicSqrTo(dst, x fermat, n int) (res fermat, ok bool) {
	xNorm := x
	if x[n] != 0 {
		fp, xBuf := acquireFermatUnsafePtr(n + 1)
		defer releaseFermatPtr(fp)
		copy(xBuf, x)
		xBuf.norm()
		xNorm = xBuf
	}
	if xNorm[n] != 0 {
		dst = dst[:n+1]
		clear(dst)
		dst[0] = 1
		return dst, true
	}

	xTrim := trim(nat(xNorm[:n]))
	if len(xTrim) == 0 {
		dst = dst[:n+1]
		clear(dst)
		return dst, true
	}

	k, m := fftSizeSqr(xTrim)
	subN := valueSize(k, m, 2)
	if subN >= n {
		return nil, false
	}

	ba := AcquireBumpAllocator(EstimateBumpCapacity(2 * len(xTrim)))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(xTrim, k, m)
	defer xp.Release()
	rp, err := xp.sqrWithBump(ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	rawPtr, rawBuf := acquireWordSliceUnsafePtr(len(rp.A)*rp.M + 1 + subN + 1)
	defer releaseWordSlicePtr(rawPtr)
	raw := rp.IntTo(rawBuf)
	return reduceTo(dst, fermat(raw), n, "Sqr"), true
}

// MulSafe is the error-returning counterpart of (fermat).Mul.
func (z fermat) MulSafe(x, y fermat) (fermat, error) {
	if len(x) != len(y) {
		return nil, fmt.Errorf("fermat.MulSafe: operand size mismatch: len(x)=%d, len(y)=%d", len(x), len(y))
	}
	return z.Mul(x, y), nil
}

// SqrSafe is the error-returning counterpart of (fermat).Sqr.
func (z fermat) SqrSafe(x fermat) (fermat, error) {
	if len(x) < 1 {
		return nil, fmt.Errorf("fermat.SqrSafe: empty operand: len(x)=%d", len(x))
	}
	return z.Sqr(x), nil
}

// ShiftSafe is the error-returning counterpart of (fermat).Shift.
func (z fermat) ShiftSafe(x fermat, k int) error {
	if len(z) != len(x) {
		return fmt.Errorf("fermat.ShiftSafe: operand size mismatch: len(z)=%d, len(x)=%d", len(z), len(x))
	}
	z.Shift(x, k)
	return nil
}

// AddSafe is the error-returning counterpart of (fermat).Add.
func (z fermat) AddSafe(x, y fermat) (fermat, error) {
	if len(z) != len(x) {
		return nil, fmt.Errorf("fermat.AddSafe: operand size mismatch: len(z)=%d, len(x)=%d", len(z), len(x))
	}
	if len(z) != len(y) {
		return nil, fmt.Errorf("fermat.AddSafe: operand size mismatch: len(z)=%d, len(y)=%d", len(z), len(y))
	}
	return z.Add(x, y), nil
}

// SubSafe is the error-returning counterpart of (fermat).Sub.
func (z fermat) SubSafe(x, y fermat) (fermat, error) {
	if len(z) != len(x) {
		return nil, fmt.Errorf("fermat.SubSafe: operand size mismatch: len(z)=%d, len(x)=%d", len(z), len(x))
	}
	if len(z) != len(y) {
		return nil, fmt.Errorf("fermat.SubSafe: operand size mismatch: len(z)=%d, len(y)=%d", len(z), len(y))
	}
	return z.Sub(x, y), nil
}

// copied from math/big
//
// basicMul multiplies x and y and leaves the result in z.
// The (non-normalized) result is placed in z[0 : len(x) + len(y)].
// Trims trailing zero words (including Fermat's usually-zero top word) to skip
// redundant rows/columns (PERF-16).
func basicMul(z, x, y fermat) {
	clear(z)
	nx := len(x)
	for nx > 0 && x[nx-1] == 0 {
		nx--
	}
	ny := len(y)
	for ny > 0 && y[ny-1] == 0 {
		ny--
	}
	if nx == 0 || ny == 0 {
		return
	}
	xt := x[:nx]
	for i, d := range y[:ny] {
		if d != 0 {
			z[nx+i] = addMulVVW(z[i:i+nx], xt, d)
		}
	}
}

// basicSqr computes x*x and places the result in z.
// Trims trailing zero words (including Fermat's usually-zero top word) to skip
// redundant work (PERF-16).
func basicSqr(z, x fermat) {
	clear(z[:2*len(x)])
	n := len(x)
	for n > 0 && x[n-1] == 0 {
		n--
	}
	if n == 0 {
		return
	}

	// Off-diagonal terms: for each i, accumulate x[i] * x[j] for j > i.
	for i := 0; i < n-1; i++ {
		if x[i] != 0 {
			z[i+n] = addMulVVW(z[2*i+1:i+n], x[i+1:n], x[i])
		}
	}

	// Double the off-diagonal terms (shift left by 1 bit).
	shlVU(z[:2*n], z[:2*n], 1)

	// Add diagonal terms x[i]^2 in a single linear carry-propagated pass.
	var carry uint
	for i := 0; i < n; i++ {
		hi, lo := bits.Mul(uint(x[i]), uint(x[i]))
		s0, c0 := bits.Add(uint(z[2*i]), lo, carry)
		z[2*i] = big.Word(s0)
		s1, c1 := bits.Add(uint(z[2*i+1]), hi, c0)
		z[2*i+1] = big.Word(s1)
		carry = c1
	}
}
