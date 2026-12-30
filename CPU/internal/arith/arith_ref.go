package arith

import "math/bits"

type arithKernelTable struct {
	pureGo    bool
	bmi2ADX   bool
	addVV     func(z, x, y []uint64) uint64
	subVV     func(z, x, y []uint64) uint64
	addVW     func(z, x []uint64, y uint64) uint64
	subVW     func(z, x []uint64, y uint64) uint64
	shlVU     func(z, x []uint64, s int) uint64
	shrVU     func(z, x []uint64, s int) uint64
	addMulVVW func(z, x []uint64, y uint64) uint64
	mulAddVWW func(z, x []uint64, y, r uint64) uint64
	addSubVV  func(sum, diff, x, y []uint64) (uint64, uint64)
	negVV     func(z, y []uint64, borrow uint64) uint64
}

func pureGoArithKernels() arithKernelTable {
	return arithKernelTable{
		pureGo:    true,
		addVV:     addVVRef,
		subVV:     subVVRef,
		addVW:     addVWRef,
		subVW:     subVWRef,
		shlVU:     shlVURef,
		shrVU:     shrVURef,
		addMulVVW: addMulVVWRef,
		mulAddVWW: mulAddVWWRef,
		addSubVV:  addSubVVRef,
		negVV:     negVVRef,
	}
}

func addVVRef(z, x, y []uint64) uint64 {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	_ = y[n-1]
	var c uint64
	i := 0
	for ; i+3 < n; i += 4 {
		z[i], c = bits.Add64(x[i], y[i], c)
		z[i+1], c = bits.Add64(x[i+1], y[i+1], c)
		z[i+2], c = bits.Add64(x[i+2], y[i+2], c)
		z[i+3], c = bits.Add64(x[i+3], y[i+3], c)
	}
	for ; i < n; i++ {
		z[i], c = bits.Add64(x[i], y[i], c)
	}
	return c
}

func subVVRef(z, x, y []uint64) uint64 {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	_ = y[n-1]
	var b uint64
	i := 0
	for ; i+3 < n; i += 4 {
		z[i], b = bits.Sub64(x[i], y[i], b)
		z[i+1], b = bits.Sub64(x[i+1], y[i+1], b)
		z[i+2], b = bits.Sub64(x[i+2], y[i+2], b)
		z[i+3], b = bits.Sub64(x[i+3], y[i+3], b)
	}
	for ; i < n; i++ {
		z[i], b = bits.Sub64(x[i], y[i], b)
	}
	return b
}

func addVWRef(z, x []uint64, y uint64) uint64 {
	if len(z) == 0 {
		return y
	}
	_ = x[len(z)-1]
	c := y
	for i := range z {
		var cc uint64
		z[i], cc = bits.Add64(x[i], c, 0)
		if cc == 0 {
			if &z[0] != &x[0] {
				copy(z[i+1:], x[i+1:])
			}
			return 0
		}
		c = cc
	}
	return c
}

func subVWRef(z, x []uint64, y uint64) uint64 {
	if len(z) == 0 {
		return y
	}
	_ = x[len(z)-1]
	b := y
	for i := range z {
		var bb uint64
		z[i], bb = bits.Sub64(x[i], b, 0)
		if bb == 0 {
			if &z[0] != &x[0] {
				copy(z[i+1:], x[i+1:])
			}
			return 0
		}
		b = bb
	}
	return b
}

func shlVURef(z, x []uint64, s int) uint64 {
	if len(z) == 0 {
		return 0
	}
	s &= limbBits - 1
	if s == 0 {
		copy(z, x)
		return 0
	}
	r := limbBits - s
	last := len(z) - 1
	_ = x[last]
	_ = z[last]
	c := x[last] >> r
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

func shrVURef(z, x []uint64, s int) uint64 {
	if len(z) == 0 {
		return 0
	}
	s &= limbBits - 1
	if s == 0 {
		copy(z, x)
		return 0
	}
	l := limbBits - s
	c := x[0] << l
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

func addMulVVWRef(z, x []uint64, y uint64) uint64 {
	n := len(z)
	if n == 0 {
		return 0
	}
	_ = x[n-1]
	var carry uint64
	i := 0
	for ; i+3 < n; i += 4 {
		hi0, lo0 := bits.Mul64(x[i], y)
		lo0, c0 := bits.Add64(lo0, z[i], 0)
		lo0, c1 := bits.Add64(lo0, carry, 0)
		z[i] = lo0
		carry = hi0 + c0 + c1

		hi1, lo1 := bits.Mul64(x[i+1], y)
		lo1, c0 = bits.Add64(lo1, z[i+1], 0)
		lo1, c1 = bits.Add64(lo1, carry, 0)
		z[i+1] = lo1
		carry = hi1 + c0 + c1

		hi2, lo2 := bits.Mul64(x[i+2], y)
		lo2, c0 = bits.Add64(lo2, z[i+2], 0)
		lo2, c1 = bits.Add64(lo2, carry, 0)
		z[i+2] = lo2
		carry = hi2 + c0 + c1

		hi3, lo3 := bits.Mul64(x[i+3], y)
		lo3, c0 = bits.Add64(lo3, z[i+3], 0)
		lo3, c1 = bits.Add64(lo3, carry, 0)
		z[i+3] = lo3
		carry = hi3 + c0 + c1
	}
	for ; i < n; i++ {
		hi, lo := bits.Mul64(x[i], y)
		lo, c0 := bits.Add64(lo, z[i], 0)
		lo, c1 := bits.Add64(lo, carry, 0)
		z[i] = lo
		carry = hi + c0 + c1
	}
	return carry
}

func mulAddVWWRef(z, x []uint64, y, r uint64) uint64 {
	n := len(z)
	if n == 0 {
		return r
	}
	_ = x[n-1]
	carry := r
	i := 0
	for ; i+3 < n; i += 4 {
		hi0, lo0 := bits.Mul64(x[i], y)
		lo0, c0 := bits.Add64(lo0, carry, 0)
		z[i] = lo0
		carry = hi0 + c0

		hi1, lo1 := bits.Mul64(x[i+1], y)
		lo1, c1 := bits.Add64(lo1, carry, 0)
		z[i+1] = lo1
		carry = hi1 + c1

		hi2, lo2 := bits.Mul64(x[i+2], y)
		lo2, c2 := bits.Add64(lo2, carry, 0)
		z[i+2] = lo2
		carry = hi2 + c2

		hi3, lo3 := bits.Mul64(x[i+3], y)
		lo3, c3 := bits.Add64(lo3, carry, 0)
		z[i+3] = lo3
		carry = hi3 + c3
	}
	for ; i < n; i++ {
		hi, lo := bits.Mul64(x[i], y)
		lo, c0 := bits.Add64(lo, carry, 0)
		z[i] = lo
		carry = hi + c0
	}
	return carry
}

func addSubVVRef(sum, diff, x, y []uint64) (c, b uint64) {
	n := len(sum)
	if n == 0 {
		return 0, 0
	}
	_ = diff[n-1]
	_ = x[n-1]
	_ = y[n-1]
	i := 0
	for ; i+3 < n; i += 4 {
		x0, x1, x2, x3 := x[i], x[i+1], x[i+2], x[i+3]
		y0, y1, y2, y3 := y[i], y[i+1], y[i+2], y[i+3]
		var s0, s1, s2, s3 uint64
		s0, c = bits.Add64(x0, y0, c)
		s1, c = bits.Add64(x1, y1, c)
		s2, c = bits.Add64(x2, y2, c)
		s3, c = bits.Add64(x3, y3, c)
		var d0, d1, d2, d3 uint64
		d0, b = bits.Sub64(x0, y0, b)
		d1, b = bits.Sub64(x1, y1, b)
		d2, b = bits.Sub64(x2, y2, b)
		d3, b = bits.Sub64(x3, y3, b)
		sum[i], sum[i+1], sum[i+2], sum[i+3] = s0, s1, s2, s3
		diff[i], diff[i+1], diff[i+2], diff[i+3] = d0, d1, d2, d3
	}
	for ; i < n; i++ {
		xi, yi := x[i], y[i]
		var si, di uint64
		si, c = bits.Add64(xi, yi, c)
		di, b = bits.Sub64(xi, yi, b)
		sum[i] = si
		diff[i] = di
	}
	return c, b
}

func negVVRef(z, y []uint64, borrow uint64) uint64 {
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
