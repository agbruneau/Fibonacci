package oracle

import (
	"fmt"
	"math/bits"
)

// Mod10e18 is 10^18, used for trailing decimal digit cross-checks.
const Mod10e18 uint64 = 1_000_000_000_000_000_000

// FastDoublingModUint64 returns F(n) mod m using zero heap allocations.
func FastDoublingModUint64(n, m uint64) uint64 {
	fn, _ := FastDoublingModPairUint64(n, m)
	return fn
}

// FastDoublingModPairUint64 returns (F(n) mod m, F(n-1) mod m) with zero heap
// allocations. By nega-Fibonacci extension F(-1) = 1, n == 0 returns (0, 1 % m).
func FastDoublingModPairUint64(n, m uint64) (fn, fnm1 uint64) {
	if m <= 1 {
		return 0, 0
	}
	if n == 0 {
		return 0, 1
	}

	var fk, fk1 uint64 = 0, 1
	numBits := bits.Len64(n)
	for i := numBits - 1; i >= 1; i-- {
		twoFk1 := addMod64(fk1, fk1, m)
		twoFk1MinusFk := subMod64(twoFk1, fk, m)
		c := mulMod64(fk, twoFk1MinusFk, m)

		sq0 := mulMod64(fk, fk, m)
		sq1 := mulMod64(fk1, fk1, m)
		d := addMod64(sq0, sq1, m)

		if (n>>i)&1 == 1 {
			fk, fk1 = d, addMod64(c, d, m)
		} else {
			fk, fk1 = c, d
		}
	}

	twoFk1 := addMod64(fk1, fk1, m)
	twoFk1MinusFk := subMod64(twoFk1, fk, m)
	c := mulMod64(fk, twoFk1MinusFk, m)

	sq0 := mulMod64(fk, fk, m)
	sq1 := mulMod64(fk1, fk1, m)
	d := addMod64(sq0, sq1, m)

	if n&1 == 0 {
		return c, subMod64(d, c, m)
	}
	return d, c
}

// FormatMod10e18 formats F(n) mod 10^18 as an 18-character zero-padded decimal string.
func FormatMod10e18(n uint64) string {
	return fmt.Sprintf("%018d", FastDoublingModUint64(n, Mod10e18))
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
