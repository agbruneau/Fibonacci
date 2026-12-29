package fibc

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
)

const sciDigits = "0123456789"

// FormatScientific returns the exact base-10 digit count and canonical O(1)
// exponential string of a non-negative integer x with `precision` significant
// digits (clamped to [1, 34]; values < 1 default to 7).
//
// For x == 0 it returns (1, "0"). For nil or negative inputs it returns (0, "").
func FormatScientific(x *big.Int, precision int) (numDigits int64, sci string) {
	if x == nil || x.Sign() < 0 {
		return 0, ""
	}
	var buf [64]byte
	out, digits := AppendScientificWords(buf[:0], x.Bits(), precision)
	return digits, string(out)
}

// FormatScientificWords formats a non-negative integer represented by
// little-endian big.Word limbs into canonical scientific notation.
func FormatScientificWords(words []big.Word, precision int) (numDigits int64, sci string) {
	var buf [64]byte
	out, digits := AppendScientificWords(buf[:0], words, precision)
	return digits, string(out)
}

// AppendScientificWords appends canonical scientific notation for the
// non-negative integer represented by little-endian words to dst and returns
// the extended slice alongside the exact base-10 digit count.
func AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64) {
	precision = clampSciPrecision(precision)
	words = trimTrailingZeroWords(words)
	if len(words) == 0 {
		return append(dst, '0'), 1
	}

	bitlen := WordsBitLen(words)
	if bitlen <= MaxBitlen {
		totalLimbs := LimbsCount(bitlen)
		totalLimbsInt := wordsLimbCount(words)
		var topBuf [BoundaryLimbWindow]uint64
		win := min(totalLimbsInt, BoundaryLimbWindow)
		base := totalLimbsInt - win
		for i := range win {
			topBuf[i] = wordLimbAt(words, base+i)
		}
		if out, digits, ok := appendSciTopLimbs(dst, bitlen, totalLimbs, topBuf[:win], totalLimbs <= BoundaryLimbWindow, precision); ok {
			return out, digits
		}
	}

	return appendSciExactBinary(dst, words, bitlen, precision)
}

func clampSciPrecision(precision int) int {
	if precision < MinSciPrecision {
		return DefaultSciPrecision
	}
	if precision > MaxSciPrecision {
		return MaxSciPrecision
	}
	return precision
}

// appendSciTopLimbs runs Stage 1: O(1), zero-allocation stack-only scientific
// formatting backed by sci61's 768-bit interval arithmetic.
func appendSciTopLimbs(dst []byte, bitlen, totalLimbs uint64, topLimbs []uint64, exactIn bool, precision int) (out []byte, numDigits int64, ok bool) {
	if bitlen > MaxBitlen || len(topLimbs) == 0 {
		return nil, 0, false
	}

	lo, hi := buildInputInterval(bitlen, totalLimbs, topLimbs, exactIn)
	exp10, _ := bits.Mul64(bitlen-1, log10Of2Q64)
	lo, hi = applyInvPow10(lo, hi, exp10)

	if cmpBF768(lo, bf768Ten) >= 0 {
		lo = mulBF768Lo(lo, invPow10Lo[0])
		hi = mulBF768Hi(hi, invPow10Hi[0])
		exp10++
	} else if cmpBF768(hi, bf768Ten) >= 0 {
		// Decade straddle makes numDigits (before carry) ambiguous without full
		// comparison against 10^(exp10+1); fall back to Stage 2 exact integer math.
		return nil, 0, false
	}

	scale := bf768FromU128(pow10U128[precision-1])
	scaledLo := mulBF768Lo(lo, scale)
	scaledHi := mulBF768Hi(hi, scale)
	skippedLimbs := totalLimbs - uint64(len(topLimbs))

	rLo := roundBF768ToU128(scaledLo)
	rHi := roundBF768ToU128(scaledHi)
	var rounded u128
	if rLo == rHi {
		rounded = rLo
	} else {
		if !exactIn {
			// Truncated lower limbs straddle a rounding midpoint; fall back to
			// Stage 2 exact integer comparison to resolve ties accurately.
			return nil, 0, false
		}
		var err error
		rounded, err = resolveRoundedMantissa(scaledLo, scaledHi, topLimbs, skippedLimbs, exp10, exactIn, precision)
		if err != nil {
			return nil, 0, false
		}
	}

	numDigits = boundedExp10ToNumDigits(exp10)
	sciExp := exp10
	if rounded == pow10U128[precision] {
		rounded = pow10U128[precision-1]
		sciExp++
	}
	return appendSciFromU128(dst, rounded, sciExp, precision), numDigits, true
}

// appendSciExactBinary runs Stage 2: exact integer comparison (5^s << s) and
// QuoRem fallback (zero big.Float) when Stage 1 encounters an unresolvable
// midpoint/decade straddle or bitlen > MaxBitlen.
func appendSciExactBinary(dst []byte, words []big.Word, bitlen uint64, precision int) (out []byte, numDigits int64) {
	var x big.Int
	x.SetBits(words)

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
		q.Mul(&x, pow10BigInt(precMinus1-exp))
	} else {
		scale := pow10BigInt(exp - precMinus1)
		var rem big.Int
		q.QuoRem(&x, scale, &rem)
		rem.Lsh(&rem, 1)
		if cmp := rem.Cmp(scale); cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
			q.Add(&q, big.NewInt(1))
		}
	}

	rounded := u128FromWords(q.Bits())
	sciExp := exp
	if rounded == pow10U128[precision] {
		rounded = pow10U128[precision-1]
		sciExp++
	}
	return appendSciFromU128(dst, rounded, sciExp, precision), numDigits
}

func pow10BigInt(exp uint64) *big.Int {
	if exp == 0 {
		return big.NewInt(1)
	}
	var e big.Int
	e.SetUint64(exp)
	res := new(big.Int).Exp(big.NewInt(5), &e, nil)
	const maxChunk = 1 << 30
	for exp > maxChunk {
		res.Lsh(res, maxChunk)
		exp -= maxChunk
	}
	return res.Lsh(res, uint(exp))
}

func u128FromWords(words []big.Word) u128 {
	words = trimTrailingZeroWords(words)
	nLimbs := wordsLimbCount(words)
	if nLimbs == 0 {
		return u128{}
	}
	var out u128
	out.lo = wordLimbAt(words, 0)
	if nLimbs >= 2 {
		out.hi = wordLimbAt(words, 1)
	}
	return out
}

func boundedExp10ToNumDigits(exp10 uint64) int64 {
	if exp10 >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(exp10) + 1
}

func appendSciFromU128(dst []byte, rounded u128, exp10 uint64, precision int) []byte {
	var digBuf [40]byte
	hi18, lo18 := bits.Div64(rounded.hi, rounded.lo, tenPow18)

	pos := len(digBuf)
	if hi18 == 0 {
		x := lo18
		if x == 0 {
			pos--
			digBuf[pos] = '0'
		} else {
			for x > 0 {
				pos--
				q := x / 10
				digBuf[pos] = sciDigits[x-q*10]
				x = q
			}
		}
	} else {
		x := lo18
		for range 18 {
			pos--
			q := x / 10
			digBuf[pos] = sciDigits[x-q*10]
			x = q
		}
		x = hi18
		for x > 0 {
			pos--
			q := x / 10
			digBuf[pos] = sciDigits[x-q*10]
			x = q
		}
	}

	digits := digBuf[pos:]
	dst = append(dst, digits[0])
	if precision > 1 {
		dst = append(dst, '.')
		dst = append(dst, digits[1:precision]...)
	}
	dst = append(dst, 'e', '+')
	if exp10 < 10 {
		dst = append(dst, '0')
	}
	return strconv.AppendUint(dst, exp10, 10)
}
