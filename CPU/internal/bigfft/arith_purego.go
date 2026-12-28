//go:build (!amd64 && !arm64) || purego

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

// shrVU computes z = x >> s and returns the shifted-out low bits in the high
// bits of c (c = x[0] << (bits.UintSize - s)), supporting in-place aliasing.
func shrVU(z, x []Word, s uint) (c Word) {
	if len(z) == 0 {
		return 0
	}
	s &= bits.UintSize - 1
	if s == 0 {
		copy(z, x)
		return 0
	}
	l := bits.UintSize - s
	c = x[0] << l
	last := len(z) - 1
	_ = x[last]
	_ = z[last]
	i := 0
	for ; i+3 < last; i += 4 {
		x0, x1, x2, x3, x4 := x[i], x[i+1], x[i+2], x[i+3], x[i+4]
		z[i] = x0>>s | x1<<l
		z[i+1] = x1>>s | x2<<l
		z[i+2] = x2>>s | x3<<l
		z[i+3] = x3>>s | x4<<l
	}
	for ; i < last; i++ {
		z[i] = x[i]>>s | x[i+1]<<l
	}
	z[last] = x[last] >> s
	return c
}

// addSubVV computes sum = x + y (carry c) and diff = x - y (borrow b) in a
// single pass. Safe for any aliasing between (sum, diff) and (x, y) as long
// as sum != diff.
func addSubVV(sum, diff, x, y []Word) (c, b Word) {
	n := len(sum)
	if n == 0 {
		return 0, 0
	}
	_ = diff[n-1]
	_ = x[n-1]
	_ = y[n-1]
	var cc, bb uint
	i := 0
	for ; i+3 < n; i += 4 {
		x0, x1, x2, x3 := uint(x[i]), uint(x[i+1]), uint(x[i+2]), uint(x[i+3])
		y0, y1, y2, y3 := uint(y[i]), uint(y[i+1]), uint(y[i+2]), uint(y[i+3])
		var s0, s1, s2, s3 uint
		s0, cc = bits.Add(x0, y0, cc)
		s1, cc = bits.Add(x1, y1, cc)
		s2, cc = bits.Add(x2, y2, cc)
		s3, cc = bits.Add(x3, y3, cc)
		var d0, d1, d2, d3 uint
		d0, bb = bits.Sub(x0, y0, bb)
		d1, bb = bits.Sub(x1, y1, bb)
		d2, bb = bits.Sub(x2, y2, bb)
		d3, bb = bits.Sub(x3, y3, bb)
		sum[i], sum[i+1], sum[i+2], sum[i+3] = Word(s0), Word(s1), Word(s2), Word(s3)
		diff[i], diff[i+1], diff[i+2], diff[i+3] = Word(d0), Word(d1), Word(d2), Word(d3)
	}
	for ; i < n; i++ {
		xi, yi := uint(x[i]), uint(y[i])
		var si, di uint
		si, cc = bits.Add(xi, yi, cc)
		di, bb = bits.Sub(xi, yi, bb)
		sum[i] = Word(si)
		diff[i] = Word(di)
	}
	return Word(cc), Word(bb)
}

// negVV computes z = 0 - y - borrow (for borrow in {0, 1}) without reading z,
// returning the borrow out (0 or 1).
func negVV(z, y []Word, borrow Word) (b Word) {
	n := len(z)
	if n == 0 {
		return borrow
	}
	_ = y[n-1]
	i := 0
	if borrow == 0 {
		for i < n && y[i] == 0 {
			z[i] = 0
			i++
		}
		if i == n {
			return 0
		}
		z[i] = -y[i]
		i++
	}
	for ; i+3 < n; i += 4 {
		z[i] = ^y[i]
		z[i+1] = ^y[i+1]
		z[i+2] = ^y[i+2]
		z[i+3] = ^y[i+3]
	}
	for ; i < n; i++ {
		z[i] = ^y[i]
	}
	return 1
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
