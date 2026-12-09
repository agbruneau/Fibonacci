package fibc

import (
	"fmt"
	"math/bits"
)

// DefaultPrimes holds 8 distinct 64-bit primes in [2^62, 2^63), each satisfying
// p ≡ 3 (mod 4) so that v2(p-1) = 1 (avoiding all NTT-friendly primes such as
// 0xffffffff00000001). Their product exceeds 2^501.
var DefaultPrimes = [8]uint64{
	0x43b5c7d9e1f2a41b, // 4879025509938406427
	0x4b7e91a3c5d7e9ff, // 5439945532495096319
	0x53d1e3f5a7b9c2b7, // 6039859219501007543
	0x5b9a8c7e6f5d4bab, // 6600742678527036331
	0x63e7d5c3b1a997ab, // 7198957565851047851
	0x6b5c4d3e2f1a09a3, // 7736143189389216163
	0x73a9b8c7d6e5f4db, // 8334395753869210843
	0x7be1d2c3b4a59713, // 8926647674416240403
}

// Fixed-point constants for Binet bitlen bounds (128-bit fractional precision):
//
//	log2(phi)   = (kLog2PhiHi * 2^64 + kLog2PhiLo) / 2^128 + eps, 0 <= eps < 2^-128
//	0.5*log2(5) = 1 + kHalfLog2FiveHi / 2^64 + eps',              0 <= eps' < 2^-64
const (
	kLog2PhiHi      uint64 = 0xb1b9d68a8e53425d
	kLog2PhiLo      uint64 = 0xe48fc7426f0c4428
	kHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	// binetMarginQ64 = 1/8 in Q0.64. For every n >= 3,
	// |log2(F(n)) - (n*log2(phi) - 0.5*log2(5))| < 0.08 < 0.125,
	// and truncation error is < 2^-63, so +/- 1/8 always brackets bitlen(F(n))
	// with maxBits - minBits <= 1.
	binetMarginQ64 uint64 = 1 << 61
)

// addMod64 computes (a + b) mod m for 0 <= a, b < m without uint64 overflow.
func addMod64(a, b, m uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 || sum >= m {
		sum -= m
	}
	return sum
}

// subMod64 computes (a - b) mod m for 0 <= a, b < m without uint64 underflow.
func subMod64(a, b, m uint64) uint64 {
	if a >= b {
		return a - b
	}
	return m - (b - a)
}

// mulMod64 computes (a * b) mod m for 0 <= a, b < m using 128-bit arithmetic.
func mulMod64(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, rem := bits.Div64(hi, lo, m)
	return rem
}

// powMod64 computes (base^exp) mod m for 0 <= base < m and m >= 2.
func powMod64(base, exp, m uint64) uint64 {
	res := uint64(1)
	b := base
	for exp > 0 {
		if exp&1 != 0 {
			res = mulMod64(res, b, m)
		}
		exp >>= 1
		if exp > 0 {
			b = mulMod64(b, b, m)
		}
	}
	return res
}

// FastDoublingModPairUint64 computes (F(n) mod mod, F(n+1) mod mod) in O(log n)
// time and zero heap allocations using 128-bit math/bits modular arithmetic.
// It is overflow-safe for all uint64 n and all mod >= 1 (including primes up to
// 2^63-1 and beyond). It panics if mod == 0.
func FastDoublingModPairUint64(n, mod uint64) (fn, fn1 uint64) {
	if mod == 0 {
		panic("fibc: modulus must be > 0")
	}
	if mod == 1 {
		return 0, 0
	}

	a, b := uint64(0), uint64(1)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		// F(2k)   = F(k) * (2*F(k+1) - F(k))
		// F(2k+1) = F(k)^2 + F(k+1)^2
		twoB := addMod64(b, b, mod)
		diff := subMod64(twoB, a, mod)
		c := mulMod64(a, diff, mod)
		a2 := mulMod64(a, a, mod)
		b2 := mulMod64(b, b, mod)
		d := addMod64(a2, b2, mod)

		if (n>>uint(i))&1 != 0 {
			a = d
			b = addMod64(c, d, mod)
		} else {
			a = c
			b = d
		}
	}
	return a, b
}

// FastDoublingModUint64 computes F(n) mod mod in O(log n) time and zero heap
// allocations. It panics if mod == 0.
func FastDoublingModUint64(n, mod uint64) uint64 {
	fn, _ := FastDoublingModPairUint64(n, mod)
	return fn
}

// VerifyResidues checks that residues[i] == F(n) mod primes[i] for every i.
func VerifyResidues(n uint64, primes, residues []uint64) error {
	if len(primes) != len(residues) {
		return fmt.Errorf("fibc: primes length (%d) != residues length (%d)", len(primes), len(residues))
	}
	for i, p := range primes {
		if p < 2 {
			return fmt.Errorf("fibc: invalid prime[%d]=%d (must be >= 2)", i, p)
		}
		expected := FastDoublingModUint64(n, p)
		if residues[i] != expected {
			return fmt.Errorf("fibc: residue mismatch for F(%d) mod %d (prime[%d]): got %d, want %d",
				n, p, i, residues[i], expected)
		}
	}
	return nil
}

// ExpectedBitlenBounds returns tight lower and upper bounds on the exact bit
// length of F(n). For n <= 2 it is exact (0->(0,0), 1->(1,1), 2->(1,1)).
// For n >= 3 it uses 128-bit fixed-point Binet arithmetic so that
// minBits <= bitlen(F(n)) <= maxBits and maxBits - minBits <= 1 for all uint64 n.
func ExpectedBitlenBounds(n uint64) (minBits, maxBits uint64) {
	switch n {
	case 0:
		return 0, 0
	case 1, 2:
		return 1, 1
	}

	// Compute n * log2(phi) with 128-bit fractional precision, keeping Q64.64.
	p1Hi, p1Lo := bits.Mul64(n, kLog2PhiHi)
	p0Hi, _ := bits.Mul64(n, kLog2PhiLo)
	fracHi, carry := bits.Add64(p1Lo, p0Hi, 0)
	intPart := p1Hi + carry

	// Subtract 0.5*log2(5) = 1 + kHalfLog2FiveHi / 2^64.
	fracHi, borrow := bits.Sub64(fracHi, kHalfLog2FiveHi, 0)
	intPart -= 1 + borrow

	// Apply +/- 1/8 margin in Q0.64 and add 1 for floor(log2(x)) + 1.
	_, borrowMin := bits.Sub64(fracHi, binetMarginQ64, 0)
	_, carryMax := bits.Add64(fracHi, binetMarginQ64, 0)
	return (intPart - borrowMin) + 1, (intPart + carryMax) + 1
}
