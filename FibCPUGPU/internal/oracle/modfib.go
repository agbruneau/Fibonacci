package oracle

import "math/bits"

// FastDoublingModUint64 returns F(n) mod mod using zero heap allocations.
func FastDoublingModUint64(n, mod uint64) uint64 {
	fn, _ := FastDoublingModPairUint64(n, mod)
	return fn
}

// FastDoublingModPairUint64 returns (F(n) mod mod, F(n-1) mod mod) with zero heap allocations.
// For n == 0 with mod > 1, F(-1) = 1 returns (0, 1).
func FastDoublingModPairUint64(n, mod uint64) (fn, fnm1 uint64) {
	if mod <= 1 {
		return 0, 0
	}
	if n == 0 {
		return 0, 1
	}

	var fk, fk1 uint64 = 0, 1
	numBits := bits.Len64(n)
	for i := numBits - 1; i >= 1; i-- {
		c, d := doublingStep(fk, fk1, mod)
		if (n>>i)&1 == 1 {
			fk, fk1 = d, addMod64(c, d, mod)
		} else {
			fk, fk1 = c, d
		}
	}

	c, d := doublingStep(fk, fk1, mod)
	if n&1 == 0 {
		return c, subMod64(d, c, mod)
	}
	return d, c
}

func doublingStep(fk, fk1, mod uint64) (c, d uint64) {
	twoFk1 := addMod64(fk1, fk1, mod)
	twoFk1MinusFk := subMod64(twoFk1, fk, mod)
	c = mulMod64(fk, twoFk1MinusFk, mod)
	sq0 := mulMod64(fk, fk, mod)
	sq1 := mulMod64(fk1, fk1, mod)
	d = addMod64(sq0, sq1, mod)
	return c, d
}

func addMod64(a, b, m uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

func subMod64(a, b, m uint64) uint64 {
	if a >= b {
		return a - b
	}
	return a + (m - b)
}

func mulMod64(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}
