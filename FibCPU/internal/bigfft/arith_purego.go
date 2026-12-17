//go:build !amd64 || purego

// Pure-Go vector arithmetic kernels using math/bits (zero unsafe and no
// math/big linkname bindings). Built on non-amd64 targets and whenever
// -tags purego is specified across 32-bit and 64-bit architectures (EVAL-21).
//
// Each function follows math/big's generic (non-assembly) semantics: operate on
// len(z) words and return the carry or borrow out of the top word. The generic
// algorithms are Copyright The Go Authors, BSD 3-Clause (https://go.dev/LICENSE);
// see /NOTICE. Modifications Copyright 2026 Andre-Guy Bruneau, Apache-2.0.

package bigfft

import "math/bits"

// addVV computes z = x + y element-wise and returns the carry.
func addVV(z, x, y []Word) (c Word) {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	_ = y[n-1]
	var cc uint
	i := 0
	for ; i+3 < n; i += 4 {
		var s0, s1, s2, s3 uint
		s0, cc = bits.Add(uint(x[i]), uint(y[i]), cc)
		s1, cc = bits.Add(uint(x[i+1]), uint(y[i+1]), cc)
		s2, cc = bits.Add(uint(x[i+2]), uint(y[i+2]), cc)
		s3, cc = bits.Add(uint(x[i+3]), uint(y[i+3]), cc)
		z[i] = Word(s0)
		z[i+1] = Word(s1)
		z[i+2] = Word(s2)
		z[i+3] = Word(s3)
	}
	for ; i < n; i++ {
		var s uint
		s, cc = bits.Add(uint(x[i]), uint(y[i]), cc)
		z[i] = Word(s)
	}
	return Word(cc)
}

// subVV computes z = x - y element-wise and returns the borrow.
func subVV(z, x, y []Word) (c Word) {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	_ = y[n-1]
	var bb uint
	i := 0
	for ; i+3 < n; i += 4 {
		var d0, d1, d2, d3 uint
		d0, bb = bits.Sub(uint(x[i]), uint(y[i]), bb)
		d1, bb = bits.Sub(uint(x[i+1]), uint(y[i+1]), bb)
		d2, bb = bits.Sub(uint(x[i+2]), uint(y[i+2]), bb)
		d3, bb = bits.Sub(uint(x[i+3]), uint(y[i+3]), bb)
		z[i] = Word(d0)
		z[i+1] = Word(d1)
		z[i+2] = Word(d2)
		z[i+3] = Word(d3)
	}
	for ; i < n; i++ {
		var d uint
		d, bb = bits.Sub(uint(x[i]), uint(y[i]), bb)
		z[i] = Word(d)
	}
	return Word(bb)
}

// addVW computes z = x + y where y is a single word, and returns the carry.
// Exits early once carry drops to zero, matching math/big's addVW_g (PERF-16).
func addVW(z, x []Word, y Word) (c Word) {
	if len(z) == 0 {
		return y
	}
	_ = x[len(z)-1]
	c = y
	for i := range z {
		s, cc := bits.Add(uint(x[i]), uint(c), 0)
		z[i] = Word(s)
		if cc == 0 {
			if &z[0] != &x[0] {
				copy(z[i+1:], x[i+1:])
			}
			return 0
		}
		c = Word(cc)
	}
	return c
}

// subVW computes z = x - y where y is a single word, and returns the borrow.
// Exits early once borrow drops to zero, matching math/big's subVW_g (PERF-16).
func subVW(z, x []Word, y Word) (c Word) {
	if len(z) == 0 {
		return y
	}
	_ = x[len(z)-1]
	c = y
	for i := range z {
		d, bb := bits.Sub(uint(x[i]), uint(c), 0)
		z[i] = Word(d)
		if bb == 0 {
			if &z[0] != &x[0] {
				copy(z[i+1:], x[i+1:])
			}
			return 0
		}
		c = Word(bb)
	}
	return c
}

// shlVU computes z = x << s and returns the shifted-out high bits.
// s is masked to [0, bits.UintSize-1] before the zero check so multiples of
// bits.UintSize behave identically to s == 0 (ANOM-15).
func shlVU(z, x []Word, s uint) (c Word) {
	if len(z) == 0 {
		return 0
	}
	s &= bits.UintSize - 1
	if s == 0 {
		copy(z, x)
		return 0
	}
	r := bits.UintSize - s
	last := len(z) - 1
	_ = x[last]
	_ = z[last]
	c = x[last] >> r
	i := last
	for ; i >= 4; i -= 4 {
		x0 := x[i]
		x1 := x[i-1]
		x2 := x[i-2]
		x3 := x[i-3]
		x4 := x[i-4]
		z[i] = x0<<s | x1>>r
		z[i-1] = x1<<s | x2>>r
		z[i-2] = x2<<s | x3>>r
		z[i-3] = x3<<s | x4>>r
	}
	for ; i > 0; i-- {
		z[i] = x[i]<<s | x[i-1]>>r
	}
	z[0] = x[0] << s
	return c
}

// addMulVVW computes z += x*y element-wise and returns the carry.
func addMulVVW(z, x []Word, y Word) (c Word) {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	yv := uint(y)
	var carry uint
	i := 0
	for ; i+3 < n; i += 4 {
		hi0, lo0 := bits.Mul(uint(x[i]), yv)
		lo0, c0 := bits.Add(lo0, uint(z[i]), 0)
		lo0, c1 := bits.Add(lo0, carry, 0)
		z[i] = Word(lo0)
		carry = hi0 + c0 + c1

		hi1, lo1 := bits.Mul(uint(x[i+1]), yv)
		lo1, c0 = bits.Add(lo1, uint(z[i+1]), 0)
		lo1, c1 = bits.Add(lo1, carry, 0)
		z[i+1] = Word(lo1)
		carry = hi1 + c0 + c1

		hi2, lo2 := bits.Mul(uint(x[i+2]), yv)
		lo2, c0 = bits.Add(lo2, uint(z[i+2]), 0)
		lo2, c1 = bits.Add(lo2, carry, 0)
		z[i+2] = Word(lo2)
		carry = hi2 + c0 + c1

		hi3, lo3 := bits.Mul(uint(x[i+3]), yv)
		lo3, c0 = bits.Add(lo3, uint(z[i+3]), 0)
		lo3, c1 = bits.Add(lo3, carry, 0)
		z[i+3] = Word(lo3)
		carry = hi3 + c0 + c1
	}
	for ; i < n; i++ {
		hi, lo := bits.Mul(uint(x[i]), yv)
		lo, c0 := bits.Add(lo, uint(z[i]), 0)
		lo, c1 := bits.Add(lo, carry, 0)
		z[i] = Word(lo)
		carry = hi + c0 + c1
	}
	return Word(carry)
}
