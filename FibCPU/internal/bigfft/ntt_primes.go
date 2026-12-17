// Package bigfft: 3-prime 64-bit RNS primes, modular arithmetic, Montgomery/Garner
// constants, and 5-smooth length selection for the 4-step NTT engine.

package bigfft

import (
	"math"
	"math/bits"
)

const (
	nttPrime1 = 0
	nttPrime2 = 1
	nttPrime3 = 2

	// Prime 1: Goldilocks 2^64 - 2^32 + 1 (v2 = 32, divisible by 3 and 5).
	nttP1   uint64 = 0xffffffff00000001
	nttEps1 uint64 = 0x00000000ffffffff
	nttG1   uint64 = 7
	nttV2P1 uint   = 32

	// Prime 2: Solinas 2^64 - 2^40 + 1 (v2 = 40, divisible by 3 and 5).
	nttP2     uint64 = 0xffffff0000000001
	nttEps2   uint64 = 0x000000ffffffffff
	nttP2NInv uint64 = 0xfffffeffffffffff // -p2^(-1) mod 2^64
	nttG2     uint64 = 19
	nttV2P2   uint   = 40
	r1P2      uint64 = 0x000000ffffffffff // 2^64 mod p2
	r2P2      uint64 = 0x00fffdffffff0001 // 2^128 mod p2

	// Prime 3: 2^64 - 241*2^32 + 1 (v2 = 32, divisible by 3 and 5, Montgomery).
	nttP3     uint64 = 0xffffff0f00000001
	nttEps3   uint64 = 0x000000f0ffffffff
	nttP3NInv uint64 = 0xffffff0effffffff // -p3^(-1) mod 2^64
	nttG3     uint64 = 7
	nttV2P3   uint   = 32
	r1P3      uint64 = 0x000000f0ffffffff // 2^64 mod p3
	r2P3      uint64 = 0x00d593eeffff1d20 // 2^128 mod p3

	// Garner 192-bit CRT constants:
	//   p1InvP2  = p1^(-1) mod p2
	//   p1ModP3  = p1 mod p3
	//   p12InvP3 = (p1 * p2)^(-1) mod p3
	//   p1 * p2  = p12Hi * 2^64 + p12Lo
	p1InvP2  uint64 = 0xfffffefffefeff01
	p1ModP3  uint64 = 0x000000f000000000
	p12InvP3 uint64 = 0x0fedcb9a99abcde0
	p12Lo    uint64 = 0xfffffeff00000001
	p12Hi    uint64 = 0xfffffeff00000101

	// Montgomery-scaled Garner multipliers for prime 3:
	// mulMontP3(x, cMont) == (x * c) mod p3 directly in standard domain.
	p1ModP3Mont  uint64 = 0x00d4b1ffffff1e10
	p12InvP3Mont uint64 = 0x889abc5e67777778

	nttMinLog2 uint = 10
	nttMaxLog2 uint = 32
)

type nttPrimeSpec struct {
	p  uint64
	g  uint64
	v2 uint
}

var nttPrimes = [3]nttPrimeSpec{
	{p: nttP1, g: nttG1, v2: nttV2P1},
	{p: nttP2, g: nttG2, v2: nttV2P2},
	{p: nttP3, g: nttG3, v2: nttV2P3},
}

// nttAddMod computes (a + b) mod p without branches for a, b < p and p > 2^63.
func nttAddMod(a, b, p uint64) uint64 {
	sum, c := bits.Add64(a, b, 0)
	diff, bw := bits.Sub64(sum, p, 0)
	return diff + ((0 - (bw &^ c)) & p)
}

// nttSubMod computes (a - b) mod p without branches for a, b < p.
func nttSubMod(a, b, p uint64) uint64 {
	diff, bw := bits.Sub64(a, b, 0)
	return diff + ((0 - bw) & p)
}

// nttReduceWord reduces an arbitrary uint64 into [0, p-1] for p > 2^63.
func nttReduceWord(x, p uint64) uint64 {
	diff, bw := bits.Sub64(x, p, 0)
	return diff + ((0 - bw) & p)
}

// mulModP1Goldilocks computes (a * b) mod nttP1 in standard domain without branches.
// Uses 2^64 ≡ 2^32 - 1 and 2^96 ≡ -1 (mod nttP1).
func mulModP1Goldilocks(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	hiLo := hi & nttEps1
	hiHi := hi >> 32

	loSub, bw := bits.Sub64(lo, hiHi, 0)
	loSub -= (0 - bw) & nttEps1

	prod := (hiLo << 32) - hiLo
	res, c := bits.Add64(loSub, prod, 0)
	res += (0 - c) & nttEps1

	diff, bw2 := bits.Sub64(res, nttP1, 0)
	return diff + ((0 - bw2) & nttP1)
}

// mulModP2Solinas computes (a * b) mod nttP2 in standard domain without branches.
// Uses 2^64 ≡ 2^40 - 1 (mod nttP2) folded in three shift/add steps.
func mulModP2Solinas(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)

	qLo, bw1 := bits.Sub64(hi<<40, hi, 0)
	qHi := (hi >> 24) - bw1
	sLo, c1 := bits.Add64(lo, qLo, 0)
	sHi := qHi + c1

	rLo, bw2 := bits.Sub64(sHi<<40, sHi, 0)
	rHi := (sHi >> 24) - bw2
	tLo, c2 := bits.Add64(sLo, rLo, 0)
	tHi := rHi + c2

	u := (tHi << 40) - tHi
	res, c3 := bits.Add64(tLo, u, 0)
	res += (0 - c3) & nttEps2

	diff, bw3 := bits.Sub64(res, nttP2, 0)
	return diff + ((0 - bw3) & nttP2)
}

// mulMontP2 computes a * b * 2^(-64) mod nttP2 in Montgomery form without branches.
func mulMontP2(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	m := lo * nttP2NInv
	mHi, mLo := bits.Mul64(m, nttP2)
	_, c1 := bits.Add64(lo, mLo, 0)
	res, c2 := bits.Add64(hi, mHi, c1)
	diff, bw := bits.Sub64(res, nttP2, 0)
	return diff + ((0 - (bw &^ c2)) & nttP2)
}

// mulMontP3 computes a * b * 2^(-64) mod nttP3 in Montgomery form without branches.
func mulMontP3(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	m := lo * nttP3NInv
	mHi, mLo := bits.Mul64(m, nttP3)
	_, c1 := bits.Add64(lo, mLo, 0)
	res, c2 := bits.Add64(hi, mHi, c1)
	diff, bw := bits.Sub64(res, nttP3, 0)
	return diff + ((0 - (bw &^ c2)) & nttP3)
}

// toMontP3 converts an arbitrary uint64 word into prime 3's Montgomery domain.
func toMontP3(x uint64) uint64 {
	return mulMontP3(nttReduceWord(x, nttP3), r2P3)
}

// fromMontP3 converts a residue x < nttP3 from prime 3's Montgomery domain back
// to standard representation.
func fromMontP3(x uint64) uint64 {
	m := x * nttP3NInv
	mHi, mLo := bits.Mul64(m, nttP3)
	_, c := bits.Add64(x, mLo, 0)
	return mHi + c
}

// nttMulModStd multiplies a and b modulo nttPrimes[primeIdx].p in standard domain.
func nttMulModStd(a, b uint64, primeIdx int) uint64 {
	switch primeIdx {
	case nttPrime1:
		return mulModP1Goldilocks(a, b)
	case nttPrime2:
		return mulModP2Solinas(a, b)
	default:
		return mulMontP3(mulMontP3(a, b), r2P3)
	}
}

// nttToDomain converts a standard-domain residue into the working domain of primeIdx.
func nttToDomain(x uint64, primeIdx int) uint64 {
	if primeIdx == nttPrime3 {
		return toMontP3(x)
	}
	return nttReduceWord(x, nttPrimes[primeIdx].p)
}

// nttPowMod computes base^exp mod nttPrimes[primeIdx].p in standard domain.
func nttPowMod(base, exp uint64, primeIdx int) uint64 {
	p := nttPrimes[primeIdx].p
	b := nttReduceWord(base, p)
	res := uint64(1)
	for exp > 0 {
		if exp&1 != 0 {
			res = nttMulModStd(res, b, primeIdx)
		}
		b = nttMulModStd(b, b, primeIdx)
		exp >>= 1
	}
	return res
}

// nttInvMod computes a^(-1) mod nttPrimes[primeIdx].p in standard domain via
// Fermat's little theorem.
func nttInvMod(a uint64, primeIdx int) uint64 {
	return nttPowMod(a, nttPrimes[primeIdx].p-2, primeIdx)
}

// next5Smooth returns the smallest length n = r0 * 2^k >= minLen with
// r0 in {1, 3, 5} and 10 <= k <= 32. Returns (0, 0, 0) if no candidate fits
// in platform int or within k <= 32.
func next5Smooth(minLen int) (n, r0 int, k uint) {
	if minLen <= 1<<nttMinLog2 {
		return 1 << nttMinLog2, 1, nttMinLog2
	}
	target := uint64(minLen)
	maxInt := uint64(math.MaxInt)

	var best uint64
	var bestR0 int
	var bestK uint

	radices := [3]struct {
		r  int
		ur uint64
	}{
		{1, 1},
		{3, 3},
		{5, 5},
	}
	for _, rad := range radices {
		r := rad.r
		ur := rad.ur
		// Find smallest shift s >= nttMinLog2 with ur << s >= target.
		quot := (target + ur - 1) / ur
		shift := uint(bits.Len64(quot - 1))
		if shift < nttMinLog2 {
			shift = nttMinLog2
		}
		if shift > nttMaxLog2 {
			continue
		}
		cand := ur << shift
		if cand > maxInt {
			continue
		}
		if best == 0 || cand < best {
			best = cand
			bestR0 = r
			bestK = shift
		}
	}
	if best == 0 {
		return 0, 0, 0
	}
	return int(best), bestR0, bestK
}
