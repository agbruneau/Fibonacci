package fibc

import (
	"math/big"
	"math/bits"
)

// appendSciExactBinary runs Stage 2: exact integer comparison and QuoRem
// fallback (zero big.Float) when Stage 1 encounters an unresolvable
// midpoint/decade straddle or bitlen > MaxBitlen.
// This is the only non-test file in internal/fibc permitted to import math/big.
func appendSciExactBinary(dst []byte, limbs []uint64, bitlen uint64, precision int) (out []byte, numDigits int64) {
	x := limbsToBigInt(limbs)

	exp, _ := bits.Mul64(bitlen-1, log10Of2Q64)
	p10 := pow10BigInt(exp)
	ten := big.NewInt(10)
	for x.Cmp(p10) < 0 {
		exp--
		p10.Quo(p10, ten)
	}
	var nextP10 big.Int
	nextP10.Mul(p10, ten)
	for x.Cmp(&nextP10) >= 0 {
		exp++
		p10.Set(&nextP10)
		nextP10.Mul(&nextP10, ten)
	}

	numDigits = boundedExp10ToNumDigits(exp)

	if precision < MinSciPrecision {
		precision = DefaultSciPrecision
	}
	var q big.Int
	if precMinus1 := uint64(precision - 1); exp < precMinus1 {
		q.Mul(x, pow10BigInt(precMinus1-exp))
	} else {
		scale := pow10BigInt(exp - precMinus1)
		var rem big.Int
		q.QuoRem(x, scale, &rem)
		rem.Lsh(&rem, 1)
		if cmp := rem.Cmp(scale); cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
			q.Add(&q, big.NewInt(1))
		}
	}

	rounded := u128FromBigInt(&q)
	sciExp := exp
	if rounded == pow10U128[precision] {
		rounded = pow10U128[precision-1]
		sciExp++
	}
	return appendSciFromU128(dst, rounded, sciExp, precision), numDigits
}

func limbsToBigInt(limbs []uint64) *big.Int {
	limbs = trimLimbs(limbs)
	if len(limbs) == 0 {
		return new(big.Int)
	}
	if bits.UintSize == 64 {
		words := make([]big.Word, len(limbs))
		for i, w := range limbs {
			words[i] = big.Word(w)
		}
		return new(big.Int).SetBits(words)
	}
	words := make([]big.Word, 0, len(limbs)*2)
	for _, w := range limbs {
		words = append(words, big.Word(w&0xffffffff), big.Word(w>>32))
	}
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	return new(big.Int).SetBits(words)
}

func pow10BigInt(exp uint64) *big.Int {
	if exp == 0 {
		return big.NewInt(1)
	}
	var e big.Int
	e.SetUint64(exp)
	res := new(big.Int).Exp(big.NewInt(5), &e, nil)
	const maxChunk = 1 << 30
	for exp >= maxChunk {
		res.Lsh(res, maxChunk)
		exp -= maxChunk
	}
	return res.Lsh(res, uint(exp&0x3fffffff))
}

func u128FromBigInt(q *big.Int) u128 {
	words := q.Bits()
	if len(words) == 0 {
		return u128{}
	}
	if bits.UintSize == 64 {
		out := u128{lo: uint64(words[0])}
		if len(words) >= 2 {
			out.hi = uint64(words[1])
		}
		return out
	}
	lo := uint64(words[0])
	if len(words) >= 2 {
		lo |= uint64(words[1]) << 32
	}
	var hi uint64
	if len(words) >= 3 {
		hi = uint64(words[2])
	}
	if len(words) >= 4 {
		hi |= uint64(words[3]) << 32
	}
	return u128{hi: hi, lo: lo}
}
