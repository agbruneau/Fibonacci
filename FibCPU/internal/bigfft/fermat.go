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
// basicSqr, the shared reduce step, the smallMulThreshold constant, and
// rewritten carry handling and panic messages in norm, Shift and Mul.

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
// Historically those were treated as programmer-error invariants because the
// internal FFT code always sizes its operands correctly. However, the public
// bigfft.Mul / Sqr / MulTo / SqrTo entry points (fft.go) recover those panics
// and report them as opaque errors, which makes it impossible to distinguish a
// genuine logic bug from external corruption.
//
// The *Safe wrappers below return a structured error on size mismatch instead
// of panicking, while preserving the panic-based fast path used everywhere
// inside the package. They are intended for callers who want to validate
// untrusted layouts (e.g. data crossing a serialization boundary) without
// relying on recover().
//
// Internal post-condition panics (e.g. "len(z) > 2n+1", "unexpected carry
// after normalization") are NOT converted: they signal a bug inside Mul/Sqr
// itself, not bad input from the caller. Surfacing them as errors would mask
// regressions.
// ─────────────────────────────────────────────────────────────────────────────

// smallMulThreshold is the number of words below which basicMul is used
// instead of big.Int.Mul for fermat multiplication. It trades big.Int's
// setup overhead against basicMul's O(n²) inner loop; 30 words is a setting,
// with no benchmark in the repo pinning it against a nearby value.
const smallMulThreshold = 30

// fermatRecursiveFFTThresholdOverride, when positive, overrides the recursive
// FFT activation threshold in fermat.mulTo and fermat.sqrTo. Held in an
// atomic.Int64 so unit tests can exercise both recursive paths on small
// residues without mutating outer fftThreshold or racing with readers
// (REQ-PERF-09, PERF-13).
var fermatRecursiveFFTThresholdOverride atomic.Int64

// getFermatRecursiveFFTThreshold returns the residue size (in words) above
// which fermat.Mul and fermat.Sqr switch from math/big Karatsuba + reduceTo
// to recursive FFT multiplication in O(n log n log log n).
//
// By default it tracks max(getFFTThreshold(), defaultFFTThresholdWords) so
// residues never stay in Karatsuba Θ(n^1.585) once the outer FFT saturates at
// k = 16 (REQ-PERF-09, PERF-13).
func getFermatRecursiveFFTThreshold() int {
	if v := int(fermatRecursiveFFTThresholdOverride.Load()); v > 0 {
		return v
	}
	return max(getFFTThreshold(), defaultFFTThresholdWords)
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
	// z[0] < z[n].
	subVW(z, z, c) // Subtract c
	if c > 1 {
		z[n] -= c - 1
	}
	// Add back c.
	if z[n] == 1 {
		z[n] = 0
		return
	}
	addVW(z, z, 1)
}

// shrVU computes z = x >> s and returns the shifted-out low bits in the high
// bits of c (c = x[0] << (_W - s)), supporting in-place aliasing (z == x).
// Implemented in pure Go (shared by default and -tags purego builds) because
// Go 1.26's math/big does not push-linkname shrVU/rshVU (PERF-04, ANOM-09).
func shrVU(z, x []Word, s uint) (c Word) {
	if len(z) == 0 {
		return 0
	}
	if s == 0 {
		copy(z, x)
		return 0
	}
	s &= bits.UintSize - 1
	l := (bits.UintSize - s) & (bits.UintSize - 1)
	c = x[0] << l
	last := len(z) - 1
	_ = x[last]
	_ = z[last]
	for i := 0; i < last; i++ {
		z[i] = x[i]>>s | x[i+1]<<l
	}
	z[last] = x[last] >> s
	return c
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
				addVW(z, z, 1)
			}
		}
	}
	z.norm()
}

// Shift computes (x << k) mod (2^n+1).
func (z fermat) Shift(x fermat, k int) {
	if len(z) != len(x) {
		panic("len(z) != len(x) in Shift")
	}
	n := len(x) - 1
	// Shift by n*_W is taking the opposite.
	k %= 2 * n * _W
	if k < 0 {
		k += 2 * n * _W
	}
	if k == 0 {
		// Effective shift is 0 (including multiples of 2*n*_W): copy and
		// normalize directly instead of running word-shift and shlVU(0)
		// (PERF-04, ANOM-09).
		copy(z, x)
		z.norm()
		return
	}
	neg := false
	if k >= n*_W {
		k -= n * _W
		neg = true
	}

	kw, kb := k/_W, k%_W

	z[n] = 1 // Add (-1)
	if !neg {
		clear(z[:kw])
		// Shift left by kw words.
		// x = a·2^(n-k) + b
		// x<<k = (b<<k) - a
		copy(z[kw:], x[:n-kw])
		b := subVV(z[:kw+1], z[:kw+1], x[n-kw:])
		if z[kw+1] > 0 {
			z[kw+1] -= b
		} else {
			subVW(z[kw+1:], z[kw+1:], b)
		}
	} else {
		clear(z[kw+1 : n])
		// Shift left and negate, by kw words: the low part of z receives the
		// high part of x, then the high part of z has the low part of x
		// subtracted from it.
		copy(z[:kw+1], x[n-kw:n+1])
		b := subVV(z[kw:n], z[kw:n], x[:n-kw])
		z[n] -= b
	}
	// Add back 1.
	switch {
	case z[n] > 0:
		z[n]--
	case z[0] < ^big.Word(0):
		z[0]++
	default:
		addVW(z, z, 1)
	}
	// Shift left by kb bits; skip shlVU when kb == 0 to avoid an entire
	// redundant self-copy pass over z (PERF-04, ANOM-09).
	if kb > 0 {
		shlVU(z, z, uint(kb)) // #nosec G115 -- kb = k%_W is in [1, _W-1] by construction, so it always fits positively in uint
	}
	z.norm()
}

// ShiftHalf shifts x by k/2 bits the left. Shifting by 1/2 bit
// is multiplication by sqrt(2) mod 2^n+1 which is 2^(3n/4) - 2^(n/4).
// A temporary buffer must be provided in tmp.
func (z fermat) ShiftHalf(x fermat, k int, tmp fermat) {
	n := len(z) - 1
	if k%2 == 0 {
		z.Shift(x, k/2)
		return
	}
	u := (k - 1) / 2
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
	addVV(z, x, y) // there cannot be a carry here.
	z.norm()
	return z
}

// Sub computes subtraction mod 2^n+1.
func (z fermat) Sub(x, y fermat) fermat {
	if len(z) != len(x) {
		panic("fermat.Sub: len(z) != len(x)")
	}
	n := len(y) - 1
	b := subVV(z[:n], x[:n], y[:n])
	b += y[n]
	// If b > 0, we need to subtract b<<n, which is the same as adding b.
	z[n] = x[n]
	if z[0] <= ^big.Word(0)-b {
		z[0] += b
	} else {
		addVW(z, z, b)
	}
	z.norm()
	return z
}

// Mul computes x*y mod 2^(n*_W)+1 using z as scratch and returning the
// (n+1)-word reduced residue stored in z[:n+1].
func (z fermat) Mul(x, y fermat) fermat {
	return z.mulTo(z, x, y)
}

// mulTo computes x*y mod 2^(n*_W)+1 using z as scratch and writes the
// normalized (n+1)-word residue directly into dst, avoiding a trailing copy
// in PolValues.mul (PERF-04, ANOM-10). dst may alias z.
//
// When n exceeds getFermatRecursiveFFTThreshold() (default >= 1800 words,
// matching outer k=16 saturation), mulTo switches from math/big Karatsuba +
// reduceTo to recursive FFT multiplication in O(n log n log log n):
//   - Direct negacyclic FFT modulo 2^(n*_W)+1 whenever a near-optimal power of
//     two K' = 2^k' divides n (always satisfied by valueSize-chosen residues
//     at k=16 saturation, avoiding cyclic doubling and trailing reduction).
//   - Recursive cyclic FFT + reduceTo fallback for arbitrary n without a
//     large power-of-two factor (e.g. odd n).
//
// Operands with x[n] > 1 or y[n] > 1 fall through to math/big + reduceTo so
// malformed top words keep triggering the ADR-0002 post-condition panics
// (REQ-PERF-09, PERF-13).
func (z fermat) mulTo(dst, x, y fermat) fermat {
	if len(x) != len(y) {
		panic("Mul: len(x) != len(y)")
	}
	n := len(x) - 1
	if n > getFermatRecursiveFFTThreshold() && x[n] <= 1 && y[n] <= 1 {
		if res, ok := fermatRecursiveMulTo(dst, x, y, n); ok {
			return res
		}
	}
	var raw fermat
	if n < smallMulThreshold {
		raw = z[:2*n+2]
		basicMul(raw, x, y)
		raw = raw[:2*n+1]
	} else {
		var xi, yi, zi big.Int
		xi.SetBits(x)
		yi.SetBits(y)
		zi.SetBits(z)
		raw = fermat(zi.Mul(&xi, &yi).Bits())
	}
	return reduceTo(dst, raw, n, "Mul")
}

// reduceTo folds the raw product src (at most 2n+1 words) modulo 2^(n*_W)+1
// and writes the normalized (n+1)-word residue directly into dst (which may
// alias src[:n+1]). We have src = src[:n] + 1<<(n*W) * src[n:2n+1], which
// normalizes to src[:n] - src[n:2n] + src[2n]; carries and borrows are folded
// back via 2^(n*_W) ≡ -1 and the result normalized. Shared tail of mulTo and
// sqrTo; who names the caller in the post-condition panic, whose exact text is
// a sentinel of fermatPostConditionPanics (fft.go) and must not change
// (ADR-0002, PERF-04, ANOM-10).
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
		c1 = addVW(dst[:n], dst[:n], top)
	}
	dst[n] = c1
	if c2 != 0 {
		if dst[0] < ^big.Word(0) {
			dst[0] += c2
		} else if c := addVW(dst, dst, c2); c != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
	}
	dst.norm()
	return dst
}

// Sqr computes x*x mod 2^(n*_W)+1. It is optimized compared to Mul(x, x)
// because:
//   - For n < smallMulThreshold: basicSqr exploits the symmetry of x*x to
//     skip roughly half of the partial products.
//   - For smallMulThreshold <= n <= getFermatRecursiveFFTThreshold(): uses the
//     same big.Int pointer for both operands so math/big detects squaring.
//   - For n > getFermatRecursiveFFTThreshold(): uses recursive FFT squaring
//     with a single forward transform (REQ-PERF-09, PERF-13).
func (z fermat) Sqr(x fermat) fermat {
	return z.sqrTo(z, x)
}

// sqrTo computes x*x mod 2^(n*_W)+1 using z as scratch and writes the
// normalized (n+1)-word residue directly into dst, avoiding a trailing copy
// in PolValues.sqr (PERF-04, ANOM-10). dst may alias z.
func (z fermat) sqrTo(dst, x fermat) fermat {
	n := len(x) - 1
	if n > getFermatRecursiveFFTThreshold() && x[n] <= 1 {
		if res, ok := fermatRecursiveSqrTo(dst, x, n); ok {
			return res
		}
	}
	var raw fermat
	if n < smallMulThreshold {
		raw = z[:2*n+2]
		basicSqr(raw, x)
		raw = raw[:2*n+1]
	} else {
		var xi, zi big.Int
		xi.SetBits(x)
		zi.SetBits(z)
		// Pass &xi for both operands so big.Int.Mul detects squaring.
		raw = fermat(zi.Mul(&xi, &xi).Bits())
	}
	return reduceTo(dst, raw, n, "Sqr")
}

// ─────────────────────────────────────────────────────────────────────────────
// Recursive Schönhage–Strassen FFT in Z/(2^(n*_W)+1)Z (REQ-PERF-09, PERF-13)
// ─────────────────────────────────────────────────────────────────────────────

// negacyclicTargetK returns the target FFT level k' for a negacyclic transform
// spanning n words (n*_W bits). Below fftSizeThreshold's ceiling (600 MiB of
// bits) it matches GetFFTParams(n); above it, k' grows as ~log2(sqrt(n*_W)) so
// recursive Fermat multiplication scales in O(n log n log log n) without
// saturating at k = 16 (REQ-PERF-09, PERF-13).
func negacyclicTargetK(n int) uint {
	bits64 := int64(n) * int64(_W)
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
//
// Divisibility and sizing invariants:
//  1. K' = 2^k' >= 4 must divide n (so m' = n/K' >= 1 is exact in words and
//     sub-residue size ~2*m' strictly shrinks n).
//  2. k' must stay within 2 levels of negacyclicTargetK(n) so K' tracks
//     sqrt(n*_W) instead of degenerating to small fixed K' (which would lose
//     O(n log n log log n) scaling). Outer valueSize-chosen residues at k=16
//     saturation always have v2(n) >= 8 (64-bit) / 9 (32-bit), satisfying this
//     directly; arbitrary n (such as odd n) return ok=false and fall back to
//     recursive cyclic FFT + reduceTo.
//  3. Signed negacyclic coefficients satisfy |c_r| < K'*b^(2*m') = 2^(2*m'*_W+k').
//     Setting subN*_W >= 2*m'*_W + k' + 1 rounded up to a multiple of max(K', _W)
//     simultaneously guarantees:
//     - non-negative c_r lie in [0, 2^(subN*_W-1)) and negative c_r wrap into
//     (2^(subN*_W-1), 2^(subN*_W)] for O(1) top-bit sign decoding;
//     - K' divides subN*_W, so θ = 2^((subN*_W)>>k') is an exact primitive
//     (2*K')-th root of unity in Z/(2^(subN*_W)+1)Z and ω = θ^2 satisfies
//     fourier's 4*subN*_W divisibility precondition;
//     - subN < n, guaranteeing strict size decrease and termination.
//
// (REQ-PERF-09, PERF-13)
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
	coeffTerms := 2*K + 10
	if (subN64 + 1) > int64(math.MaxInt)/coeffTerms {
		return 0, 0, 0, 0, false
	}
	// Exact BumpAllocator capacity covering mulTo (and strictly covering sqrTo):
	// 2 normalized copies + 2 forward ntransformWithBump + 8*subN pointwise
	// scratch + 1 inverse invNTransformWithBump + pos/neg/mag recombination + margin.
	bumpCap64 := coeffTerms*(subN64+1) + 8*subN64 + 1 + 4*(int64(n)+1) + 64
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
	dst[n] = addVW(dst[:n], dst[:n], 2)
	return dst
}

// normalizeFermatWithBump returns a normalized view of x without mutating x.
// When x[n] == 0 (the common case), x is already normalized and returned
// directly with zero copies (REQ-PERF-09, PERF-13).
func normalizeFermatWithBump(x fermat, ba *BumpAllocator) fermat {
	if x[len(x)-1] == 0 {
		return x
	}
	norm := ba.allocFermat(len(x) - 1)
	copy(norm, x)
	norm.norm()
	return norm
}

// extractSignedCoeff decodes a normalized (subN+1)-word Fermat residue c into
// its signed magnitude under the bound |c_r| < 2^(subN*_W - 1): non-negative
// values occupy [0, 2^(subN*_W-1)) while negative values wrap into
// (2^(subN*_W-1), 2^(subN*_W)] and decode as (2^(subN*_W)+1) - c
// (REQ-PERF-09, PERF-13).
func extractSignedCoeff(c nat, subN int, magBuf []big.Word, who string) (mag nat, isNeg bool) {
	if c[subN] != 0 {
		magBuf[0] = 1
		return nat(magBuf[:1]), true
	}
	if c[subN-1]>>(_W-1) != 0 {
		for j := 0; j < subN; j++ {
			magBuf[j] = ^c[j]
		}
		if carry := addVW(magBuf, magBuf, 2); carry != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
		return trim(nat(magBuf)), true
	}
	return trim(c[:subN]), false
}

// addShiftedModFermat adds mag * 2^(offset*_W) modulo 2^(n*_W)+1 by adding the
// low words into lowDst[offset:] and folding words at or above n into
// highDst[0:] via 2^(n*_W) ≡ -1 (REQ-PERF-09, PERF-13).
func addShiftedModFermat(lowDst, highDst fermat, mag nat, offset, n int, who string) {
	split := n - offset
	lowLen := min(len(mag), split)
	if c1 := addVV(lowDst[offset:offset+lowLen], lowDst[offset:offset+lowLen], mag[:lowLen]); c1 != 0 {
		if c2 := addVW(lowDst[offset+lowLen:], lowDst[offset+lowLen:], c1); c2 != 0 {
			panic("fermat." + who + ": unexpected carry after normalization")
		}
	}
	if len(mag) > split {
		high := mag[split:]
		if c1 := addVV(highDst[:len(high)], highDst[:len(high)], high); c1 != 0 {
			if c2 := addVW(highDst[len(high):], highDst[len(high):], c1); c2 != 0 {
				panic("fermat." + who + ": unexpected carry after normalization")
			}
		}
	}
}

// recombineNegacyclicTo evaluates sum_{r=0}^{K'-1} c_r * 2^(r*m*_W) modulo
// 2^(n*_W)+1 into dst[:n+1]. Accumulating positive and negative contributions
// separately into pos and neg bounds pos[n], neg[n] <= K' (no word overflow on
// 32- or 64-bit targets) before normalizing and computing pos - neg
// (REQ-PERF-09, PERF-13).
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

// fermatRecursiveMulTo dispatches x*y mod (2^(n*_W)+1) to direct negacyclic FFT
// when selectNegacyclicFFTParams succeeds, or falls back to recursive cyclic
// FFT + reduceTo for arbitrary n (REQ-PERF-09, PERF-13).
func fermatRecursiveMulTo(dst, x, y fermat, n int) (res fermat, ok bool) {
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		return fermatNegacyclicMulTo(dst, x, y, n, k, m, subN, bumpCap), true
	}
	return fermatCyclicMulTo(dst, x, y, n)
}

// fermatRecursiveSqrTo dispatches x*x mod (2^(n*_W)+1) to direct negacyclic FFT
// squaring when selectNegacyclicFFTParams succeeds, or falls back to recursive
// cyclic FFT squaring + reduceTo for arbitrary n (REQ-PERF-09, PERF-13).
func fermatRecursiveSqrTo(dst, x fermat, n int) (res fermat, ok bool) {
	if k, m, subN, bumpCap, canNegacyclic := selectNegacyclicFFTParams(n); canNegacyclic {
		return fermatNegacyclicSqrTo(dst, x, n, k, m, subN, bumpCap), true
	}
	return fermatCyclicSqrTo(dst, x, n)
}

// fermatNegacyclicMulTo computes x*y mod (2^(n*_W)+1) directly via a K'-point
// negacyclic convolution in Z/(2^(subN*_W)+1)Z with zero extra modular fold
// (REQ-PERF-09, PERF-13).
func fermatNegacyclicMulTo(dst, x, y fermat, n int, k uint, m, subN, bumpCap int) fermat {
	ba := AcquireBumpAllocator(bumpCap)
	defer ReleaseBumpAllocator(ba)

	xNorm := normalizeFermatWithBump(x, ba)
	yNorm := normalizeFermatWithBump(y, ba)
	if xNorm[n] != 0 {
		return negateFermat(dst, yNorm)
	}
	if yNorm[n] != 0 {
		return negateFermat(dst, xNorm)
	}

	K := 1 << k
	xCoeffs := acquireNatSlice(K)
	defer releaseNatSlice(xCoeffs)
	yCoeffs := acquireNatSlice(K)
	defer releaseNatSlice(yCoeffs)
	for i := 0; i < K; i++ {
		xCoeffs[i] = nat(xNorm[i*m : (i+1)*m])
		yCoeffs[i] = nat(yNorm[i*m : (i+1)*m])
	}

	xp := Poly{K: k, M: m, A: xCoeffs}
	yp := Poly{K: k, M: m, A: yCoeffs}

	pv, err := xp.ntransformWithBump(subN, ba)
	if err != nil {
		panic(err)
	}
	defer pv.Release()

	qv, err := yp.ntransformWithBump(subN, ba)
	if err != nil {
		panic(err)
	}
	defer qv.Release()

	rv, err := pv.mul(&qv, ba)
	if err != nil {
		panic(err)
	}
	defer rv.Release()

	rp, err := rv.invNTransformWithBump(ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	return recombineNegacyclicTo(dst, rp.A, m, n, subN, "Mul", ba)
}

// fermatNegacyclicSqrTo computes x*x mod (2^(n*_W)+1) directly via a single
// forward K'-point negacyclic transform and pointwise squaring
// (REQ-PERF-09, PERF-13).
func fermatNegacyclicSqrTo(dst, x fermat, n int, k uint, m, subN, bumpCap int) fermat {
	ba := AcquireBumpAllocator(bumpCap)
	defer ReleaseBumpAllocator(ba)

	xNorm := normalizeFermatWithBump(x, ba)
	if xNorm[n] != 0 {
		// (-1)^2 ≡ 1 mod (2^(n*_W)+1).
		dst = dst[:n+1]
		clear(dst)
		dst[0] = 1
		return dst
	}

	K := 1 << k
	xCoeffs := acquireNatSlice(K)
	defer releaseNatSlice(xCoeffs)
	for i := 0; i < K; i++ {
		xCoeffs[i] = nat(xNorm[i*m : (i+1)*m])
	}

	xp := Poly{K: k, M: m, A: xCoeffs}

	pv, err := xp.ntransformWithBump(subN, ba)
	if err != nil {
		panic(err)
	}
	defer pv.Release()

	rv, err := pv.sqr(ba)
	if err != nil {
		panic(err)
	}
	defer rv.Release()

	rp, err := rv.invNTransformWithBump(ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	return recombineNegacyclicTo(dst, rp.A, m, n, subN, "Sqr", ba)
}

// fermatCyclicMulTo computes x*y mod (2^(n*_W)+1) via uncached cyclic FFT
// followed by reduceTo for arbitrary n where no near-optimal power of two
// divides n. Returns ok=false if cyclic FFT cannot strictly shrink n, letting
// mulTo fall back to math/big + reduceTo (REQ-PERF-09, PERF-13).
func fermatCyclicMulTo(dst, x, y fermat, n int) (res fermat, ok bool) {
	xNorm := x
	if x[n] != 0 {
		xBuf := acquireFermat(n + 1)
		defer releaseFermat(xBuf)
		copy(xBuf, x)
		xBuf.norm()
		xNorm = xBuf
	}
	yNorm := y
	if y[n] != 0 {
		yBuf := acquireFermat(n + 1)
		defer releaseFermat(yBuf)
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

	xp := polyFromNat(xTrim, k, m)
	yp := polyFromNat(yTrim, k, m)
	rp, err := xp.MulWithBump(&yp, ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	rawBuf := acquireWordSliceUnsafe(len(rp.A)*rp.M + 1 + subN + 1)
	defer releaseWordSlice(rawBuf)
	raw := rp.IntTo(rawBuf)
	return reduceTo(dst, fermat(raw), n, "Mul"), true
}

// fermatCyclicSqrTo computes x*x mod (2^(n*_W)+1) via uncached cyclic FFT
// squaring followed by reduceTo for arbitrary n where direct negacyclic FFT
// does not apply (REQ-PERF-09, PERF-13).
func fermatCyclicSqrTo(dst, x fermat, n int) (res fermat, ok bool) {
	xNorm := x
	if x[n] != 0 {
		xBuf := acquireFermat(n + 1)
		defer releaseFermat(xBuf)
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

	xp := polyFromNat(xTrim, k, m)
	rp, err := xp.sqrWithBump(ba)
	if err != nil {
		panic(err)
	}
	defer rp.Release()

	rawBuf := acquireWordSliceUnsafe(len(rp.A)*rp.M + 1 + subN + 1)
	defer releaseWordSlice(rawBuf)
	raw := rp.IntTo(rawBuf)
	return reduceTo(dst, fermat(raw), n, "Sqr"), true
}

// MulSafe is the error-returning counterpart of (fermat).Mul. It validates
// that len(x) == len(y) before delegating to Mul, returning a descriptive
// error on mismatch instead of panicking. Internal post-condition violations
// inside Mul still panic (they signal a bug, not bad input).
func (z fermat) MulSafe(x, y fermat) (fermat, error) {
	if len(x) != len(y) {
		return nil, fmt.Errorf("fermat.MulSafe: operand size mismatch: len(x)=%d, len(y)=%d", len(x), len(y))
	}
	return z.Mul(x, y), nil
}

// SqrSafe is the error-returning counterpart of (fermat).Sqr. Sqr itself has
// no externally-validatable size precondition (it only requires len(x) >= 1),
// but we expose this wrapper for symmetry with MulSafe and to centralize the
// minimal validation. Internal post-condition violations still panic.
func (z fermat) SqrSafe(x fermat) (fermat, error) {
	if len(x) < 1 {
		return nil, fmt.Errorf("fermat.SqrSafe: empty operand: len(x)=%d", len(x))
	}
	return z.Sqr(x), nil
}

// ShiftSafe is the error-returning counterpart of (fermat).Shift. It
// validates that len(z) == len(x) before delegating to Shift.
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
func basicMul(z, x, y fermat) {
	clear(z)
	for i, d := range y {
		if d != 0 {
			z[len(x)+i] = addMulVVW(z[i:i+len(x)], x, d)
		}
	}
}

// basicSqr computes x*x and places the result in z.
// It exploits the symmetry of squaring: for i != j, the cross-terms
// x[i]*x[j] appear twice, so we compute them once and double (shift left by 1).
// Then we add the diagonal terms x[i]*x[i].
// This saves roughly half the multiplications compared to basicMul(z, x, x).
func basicSqr(z, x fermat) {
	n := len(x)
	clear(z[:2*n])

	// Off-diagonal terms: for each i, accumulate x[i] * x[j] for j > i.
	// Each iteration computes x[i] * x[i+1..n-1] and places the partial
	// products into z[2*i+1..i+n-1] with carry into z[i+n].
	for i := 0; i < n-1; i++ {
		if x[i] != 0 {
			// x[i+1:n] has length n-1-i, z[2*i+1:i+n] also has length n-1-i
			z[i+n] = addMulVVW(z[2*i+1:i+n], x[i+1:n], x[i])
		}
	}

	// Double the off-diagonal terms (shift left by 1 bit)
	shlVU(z[:2*n], z[:2*n], 1)

	// Add diagonal terms x[i]^2 in a single linear carry-propagated pass using
	// bits.Add instead of two O(n) addVW calls per word (PERF-04, ANOM-09).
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
