package oracle

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
)

// ErrPrecisionExhausted indicates Binet interval bounds remained ambiguous at 4096 bits.
var ErrPrecisionExhausted = errors.New("binet interval precision exhausted at 4096 bits")

var precisionLadder = [...]uint{320, 640, 1280, 2560, 4096}

const binetExactCutoff = 100

type bfInterval struct {
	lo *big.Float
	hi *big.Float
}

// ExpectedBitLen returns the exact bit length of F(n) for any n >= 0.
func ExpectedBitLen(n uint64) (uint64, error) {
	if n == 0 {
		return 0, nil
	}
	if n < binetExactCutoff {
		return uint64(exactSmallFib(n).BitLen()), nil
	}

	for _, prec := range precisionLadder {
		workPrec := prec + 64
		lnFn, ln2 := binetLnFibonacci(n, workPrec)
		log2Fn := ivQuoPos(lnFn, ln2, workPrec)
		loFloor, okLo := floorUint64(log2Fn.lo)
		hiFloor, okHi := floorUint64(log2Fn.hi)
		if okLo && okHi && loFloor == hiFloor {
			return loFloor + 1, nil
		}
	}
	return 0, fmt.Errorf("%w: bitlen for n=%d", ErrPrecisionExhausted, n)
}

// Top18Digits returns the leading up to 18 significant decimal digits of F(n) by truncation.
func Top18Digits(n uint64) (string, error) {
	if n < binetExactCutoff {
		s := exactSmallFib(n).String()
		if len(s) > 18 {
			return s[:18], nil
		}
		return s, nil
	}

	for _, prec := range precisionLadder {
		workPrec := prec + 64
		lnFn, ln2 := binetLnFibonacci(n, workPrec)
		ln5 := ivLnUint64(5, workPrec)
		ln10 := ivAdd(ln2, ln5, workPrec)
		if digits, ok := top18FromLnInterval(lnFn, ln10, workPrec); ok {
			return digits, nil
		}
	}
	return "", fmt.Errorf("%w: top18_digits for n=%d", ErrPrecisionExhausted, n)
}

// Top18DigitsFromWindow computes the leading up to 18 decimal digits directly from
// the top limbs window [limbs[L-k], ..., limbs[L-1]] and total bitlen.
func Top18DigitsFromWindow(bitlen uint64, topLimbs []uint64) (string, error) {
	if bitlen == 0 || len(topLimbs) == 0 {
		return "0", nil
	}

	totalLimbs := (bitlen-1)/64 + 1
	skippedLimbs := totalLimbs - uint64(len(topLimbs))
	topBig := bigIntFromUint64Window(topLimbs)
	if skippedLimbs == 0 {
		s := topBig.String()
		if len(s) > 18 {
			return s[:18], nil
		}
		return s, nil
	}

	// Safe because F(n) >= 2^64 when skippedLimbs >= 1, so F(n) always has >= 19 digits.
	topPlusOne := new(big.Int).Add(topBig, big.NewInt(1))
	shiftBits := skippedLimbs * 64

	for _, prec := range precisionLadder {
		workPrec := prec + 64
		ln2 := ivLn2(workPrec)
		ln5 := ivLnUint64(5, workPrec)
		ln10 := ivAdd(ln2, ln5, workPrec)

		lnLow := ivAdd(ivLnBigInt(topBig, workPrec), ivMulScalarUint64(ln2, shiftBits, workPrec), workPrec)
		lnHigh := ivAdd(ivLnBigInt(topPlusOne, workPrec), ivMulScalarUint64(ln2, shiftBits, workPrec), workPrec)
		lnVal := bfInterval{lo: lnLow.lo, hi: lnHigh.hi}
		if digits, ok := top18FromLnInterval(lnVal, ln10, workPrec); ok {
			return digits, nil
		}
	}
	return "", fmt.Errorf("%w: top18_digits from bitlen=%d", ErrPrecisionExhausted, bitlen)
}

func top18FromLnInterval(lnVal, ln10 bfInterval, prec uint) (string, bool) {
	log10Val := ivQuoPos(lnVal, ln10, prec)
	eLo, okLo := floorUint64(log10Val.lo)
	eHi, okHi := floorUint64(log10Val.hi)
	if !okLo || !okHi || eLo != eHi {
		return "", false
	}

	eIntv := ivExactUint64(eLo, prec)
	frac := ivSub(log10Val, eIntv, prec)
	if frac.lo.Sign() < 0 {
		return "", false
	}
	expArg := ivMulPos(ivAdd(frac, ivExactUint64(17, prec), prec), ln10, prec)
	mant := ivExp(expArg, prec)

	mLo, okMLo := floorUint64(mant.lo)
	mHi, okMHi := floorUint64(mant.hi)
	if !okMLo || !okMHi || mLo != mHi {
		return "", false
	}
	if mLo < 100_000_000_000_000_000 || mLo >= 1_000_000_000_000_000_000 {
		return "", false
	}
	return strconv.FormatUint(mLo, 10), true
}

func binetLnFibonacci(n uint64, prec uint) (lnFn, ln2 bfInterval) {
	ln2 = ivLn2(prec)
	five := ivExactUint64(5, prec)
	ln5 := ivLnPoint(five.lo, prec)
	sqrt5 := ivSqrtPos(five, prec)
	phi := ivQuoPos(ivAdd(ivExactUint64(1, prec), sqrt5, prec), ivExactUint64(2, prec), prec)
	lnPhi := ivLnInterval(phi, prec)

	mainTerm := ivMulScalarUint64(lnPhi, n, prec)
	halfLn5 := ivQuoPos(ln5, ivExactUint64(2, prec), prec)
	center := ivSub(mainTerm, halfLn5, prec)

	// For n >= 100, |ln(1 - (-1)^n * phi^(-2n))| <= 2 * phi^(-200) < 2^(-137).
	eps := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetInt64(1)
	eps.SetMantExp(eps, -137)
	epsIv := bfInterval{lo: eps, hi: eps}

	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sub(center.lo, epsIv.hi)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(center.hi, epsIv.hi)
	return bfInterval{lo: lo, hi: hi}, ln2
}

func exactSmallFib(n uint64) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func bigIntFromUint64Window(limbs []uint64) *big.Int {
	val := new(big.Int)
	word := new(big.Int)
	for i := len(limbs) - 1; i >= 0; i-- {
		val.Lsh(val, 64)
		word.SetUint64(limbs[i])
		val.Add(val, word)
	}
	return val
}

func floorUint64(x *big.Float) (uint64, bool) {
	if x.Sign() < 0 {
		return 0, false
	}
	v, acc := x.Uint64()
	if acc == big.Above && v == 0 {
		return 0, false
	}
	if x.Cmp(new(big.Float).SetPrec(x.Prec()).SetUint64(^uint64(0))) > 0 {
		return 0, false
	}
	return v, true
}

func ivExactUint64(v uint64, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(v)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(v)
	return bfInterval{lo: lo, hi: hi}
}

func ivExactBigInt(v *big.Int, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetInt(v)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetInt(v)
	return bfInterval{lo: lo, hi: hi}
}

func ivAdd(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Add(a.lo, b.lo)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(a.hi, b.hi)
	return bfInterval{lo: lo, hi: hi}
}

func ivSub(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sub(a.lo, b.hi)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Sub(a.hi, b.lo)
	return bfInterval{lo: lo, hi: hi}
}

func ivNeg(a bfInterval) bfInterval {
	return bfInterval{
		lo: new(big.Float).Neg(a.hi),
		hi: new(big.Float).Neg(a.lo),
	}
}

func ivMulPos(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Mul(a.lo, b.lo)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Mul(a.hi, b.hi)
	return bfInterval{lo: lo, hi: hi}
}

func ivMulScalarUint64(a bfInterval, s uint64, prec uint) bfInterval {
	return ivMulPos(a, ivExactUint64(s, prec), prec)
}

func ivQuoPos(a, b bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Quo(a.lo, b.hi)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Quo(a.hi, b.lo)
	return bfInterval{lo: lo, hi: hi}
}

func ivSqrtPos(a bfInterval, prec uint) bfInterval {
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sqrt(a.lo)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Sqrt(a.hi)
	return bfInterval{lo: lo, hi: hi}
}

func ivLnUint64(v uint64, prec uint) bfInterval {
	if v == 2 {
		return ivLn2(prec)
	}
	return ivLnInterval(ivExactUint64(v, prec), prec)
}

func ivLnBigInt(v *big.Int, prec uint) bfInterval {
	return ivLnInterval(ivExactBigInt(v, prec), prec)
}

func ivLnInterval(x bfInterval, prec uint) bfInterval {
	low := ivLnPoint(x.lo, prec)
	high := ivLnPoint(x.hi, prec)
	return bfInterval{lo: low.lo, hi: high.hi}
}

// ivLn2 computes ln(2) = 2*ln(4/3) + ln(9/8) rigorously without circularity.
func ivLn2(prec uint) bfInterval {
	fourThirds := ivQuoPos(ivExactUint64(4, prec), ivExactUint64(3, prec), prec)
	nineEighths := ivQuoPos(ivExactUint64(9, prec), ivExactUint64(8, prec), prec)
	ln43 := ivLnReduced(fourThirds, prec)
	ln98 := ivLnReduced(nineEighths, prec)
	return ivAdd(ivMulScalarUint64(ln43, 2, prec), ln98, prec)
}

func ivLnPoint(v *big.Float, prec uint) bfInterval {
	one := ivExactUint64(1, prec)
	if v.Cmp(one.lo) == 0 {
		z := new(big.Float).SetPrec(prec)
		return bfInterval{lo: z, hi: z}
	}

	m := new(big.Float).SetPrec(prec)
	exp2 := v.MantExp(m)

	halfSqrt2 := ivQuoPos(ivSqrtPos(ivExactUint64(2, prec), prec), ivExactUint64(2, prec), prec)
	if m.Cmp(halfSqrt2.lo) < 0 {
		m.SetMantExp(m, 1)
		exp2--
	}

	mIv := bfInterval{
		lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Set(m),
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Set(m),
	}
	lnM := ivLnReduced(mIv, prec)
	if exp2 == 0 {
		return lnM
	}

	ln2 := ivLn2(prec)
	if exp2 > 0 {
		return ivAdd(lnM, ivMulScalarUint64(ln2, uint64(exp2), prec), prec)
	}
	return ivSub(lnM, ivMulScalarUint64(ln2, uint64(-exp2), prec), prec)
}

// ivLnReduced computes ln(m) for m in [sqrt(2)/2, sqrt(2)].
func ivLnReduced(m bfInterval, prec uint) bfInterval {
	one := ivExactUint64(1, prec)
	if m.lo.Cmp(one.lo) == 0 && m.hi.Cmp(one.hi) == 0 {
		z := new(big.Float).SetPrec(prec)
		return bfInterval{lo: z, hi: z}
	}
	negate := false
	var num bfInterval
	switch {
	case m.hi.Cmp(one.lo) <= 0:
		negate = true
		num = ivSub(one, m, prec)
	case m.lo.Cmp(one.hi) >= 0:
		num = ivSub(m, one, prec)
	default:
		// m strictly straddles 1: split into [m.lo, 1] (hits <= 0) and [1, m.hi] (hits >= 0).
		loDist := ivLnReduced(bfInterval{lo: m.lo, hi: one.lo}, prec)
		hiDist := ivLnReduced(bfInterval{lo: one.hi, hi: m.hi}, prec)
		return bfInterval{lo: loDist.lo, hi: hiDist.hi}
	}

	den := ivAdd(m, one, prec)
	u := ivQuoPos(num, den, prec)
	u2 := ivMulPos(u, u, prec)

	sum := bfInterval{
		lo: new(big.Float).SetPrec(prec),
		hi: new(big.Float).SetPrec(prec),
	}
	pow := u

	thresh := new(big.Float).SetPrec(prec).SetInt64(1)
	thresh.SetMantExp(thresh, -int(prec))

	var lastTerm bfInterval
	for k := uint64(0); ; k++ {
		denom := ivExactUint64(2*k+1, prec)
		term := ivQuoPos(pow, denom, prec)
		sum = ivAdd(sum, term, prec)
		lastTerm = term
		if term.hi.Cmp(thresh) < 0 || k >= 4096 {
			break
		}
		pow = ivMulPos(pow, u2, prec)
	}

	two := ivExactUint64(2, prec)
	res := ivMulPos(two, sum, prec)
	// Truncation remainder <= 2 * lastTerm / (1 - u^2) < 4 * lastTerm since u^2 <= 0.03.
	remBound := ivMulScalarUint64(lastTerm, 4, prec)
	res = bfInterval{
		lo: res.lo,
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(res.hi, remBound.hi),
	}
	if negate {
		return ivNeg(res)
	}
	return res
}

func ivExp(x bfInterval, prec uint) bfInterval {
	low := ivExpPoint(x.lo, prec)
	high := ivExpPoint(x.hi, prec)
	return bfInterval{lo: low.lo, hi: high.hi}
}

func ivExpPoint(v *big.Float, prec uint) bfInterval {
	ln2 := ivLn2(prec)
	kFloat := new(big.Float).SetPrec(prec).Quo(v, ln2.lo)
	kInt, _ := kFloat.Int64()

	vIv := bfInterval{
		lo: new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Set(v),
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Set(v),
	}

	var r bfInterval
	switch {
	case kInt > 0:
		r = ivSub(vIv, ivMulScalarUint64(ln2, uint64(kInt), prec), prec)
	case kInt < 0:
		r = ivAdd(vIv, ivMulScalarUint64(ln2, uint64(-kInt), prec), prec)
	default:
		r = vIv
	}

	var expR bfInterval
	switch {
	case r.hi.Sign() < 0:
		expPos := ivExpNonNeg(ivNeg(r), prec)
		expR = ivQuoPos(ivExactUint64(1, prec), expPos, prec)
	case r.lo.Sign() >= 0:
		expR = ivExpNonNeg(r, prec)
	default:
		expLo := ivQuoPos(ivExactUint64(1, prec), ivExpNonNeg(ivNeg(bfInterval{lo: r.lo, hi: r.lo}), prec), prec)
		expHi := ivExpNonNeg(bfInterval{lo: r.hi, hi: r.hi}, prec)
		expR = bfInterval{lo: expLo.lo, hi: expHi.hi}
	}

	if kInt == 0 {
		return expR
	}
	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetMantExp(expR.lo, int(kInt))
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetMantExp(expR.hi, int(kInt))
	return bfInterval{lo: lo, hi: hi}
}

func ivExpNonNeg(r bfInterval, prec uint) bfInterval {
	sum := ivExactUint64(1, prec)
	term := ivExactUint64(1, prec)
	thresh := new(big.Float).SetPrec(prec).SetInt64(1)
	thresh.SetMantExp(thresh, -int(prec))

	var lastTerm bfInterval
	for j := uint64(1); ; j++ {
		term = ivQuoPos(ivMulPos(term, r, prec), ivExactUint64(j, prec), prec)
		sum = ivAdd(sum, term, prec)
		lastTerm = term
		if term.hi.Cmp(thresh) < 0 || j >= 4096 {
			break
		}
	}
	// Remainder bounded by 2 * lastTerm when |r| < 1 and j >= 2.
	remBound := ivMulScalarUint64(lastTerm, 2, prec)
	return bfInterval{
		lo: sum.lo,
		hi: new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(sum.hi, remBound.hi),
	}
}
