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
	"math/big"
	"math/bits"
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
func (z fermat) mulTo(dst, x, y fermat) fermat {
	if len(x) != len(y) {
		panic("Mul: len(x) != len(y)")
	}
	n := len(x) - 1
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
//   - For n >= smallMulThreshold: uses the same big.Int pointer for both
//     operands so that Go's math/big can detect squaring internally.
func (z fermat) Sqr(x fermat) fermat {
	return z.sqrTo(z, x)
}

// sqrTo computes x*x mod 2^(n*_W)+1 using z as scratch and writes the
// normalized (n+1)-word residue directly into dst, avoiding a trailing copy
// in PolValues.sqr (PERF-04, ANOM-10). dst may alias z.
func (z fermat) sqrTo(dst, x fermat) fermat {
	n := len(x) - 1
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
