package fibc

import (
	"math"
	"math/bits"
	"strconv"
)

const sciDigits = "0123456789"

// FormatScientific returns the exact base-10 digit count (pre-carry) and
// canonical O(1) exponential string of a non-negative integer represented by
// little-endian 64-bit limbs with `precision` significant digits (clamped to
// [1, 34]; values < 1 default to 7).
//
// For zero it returns (1, "0").
func FormatScientific(limbs []uint64, precision int) (numDigits int64, sci string) {
	var buf [64]byte
	out, digits := AppendScientific(buf[:0], limbs, precision)
	return digits, string(out)
}

// AppendScientific appends canonical scientific notation for the non-negative
// integer represented by little-endian 64-bit limbs to dst and returns the
// extended slice alongside the exact base-10 digit count (pre-carry).
//
// Stage 1 executes with zero heap allocations on all inputs that do not
// straddle a decade or rounding midpoint boundary.
func AppendScientific(dst []byte, limbs []uint64, precision int) (out []byte, numDigits int64) {
	precision = clampSciPrecision(precision)
	limbs = trimLimbs(limbs)
	if len(limbs) == 0 {
		return append(dst, '0'), 1
	}

	bitlen := LimbsBitLen(limbs)
	if bitlen <= MaxBitlen {
		totalLimbs := LimbsCount(bitlen)
		totalLimbsInt := len(limbs)
		win := min(totalLimbsInt, BoundaryLimbWindow)
		topLimbs := limbs[totalLimbsInt-win:]
		if out, digits, ok := appendSciTopLimbs(dst, bitlen, totalLimbs, topLimbs, totalLimbs <= BoundaryLimbWindow, precision); ok {
			return out, digits
		}
	}

	return appendSciExactBinary(dst, limbs, bitlen, precision)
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
