package oracle

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"sync"
)

// ErrPrecisionExhausted indicates Binet interval bounds remained ambiguous at 4096 bits.
var ErrPrecisionExhausted = errors.New("binet interval precision exhausted at 4096 bits")

var precisionLadder = [...]uint{320, 640, 1280, 2560, 4096}

const binetExactCutoff = 100

type bfInterval struct {
	lo *big.Float
	hi *big.Float
}

type precConstants struct {
	once      sync.Once
	workPrec  uint
	ln2       bfInterval
	halfSqrt2 bfInterval
	ln5       bfInterval
	ln10      bfInterval
	lnPhi     bfInterval
	halfLn5   bfInterval
	two64     *big.Float
}

var ladderCache [len(precisionLadder)]precConstants

func getLadderConstants(idx int) *precConstants {
	c := &ladderCache[idx]
	c.once.Do(func() {
		wp := precisionLadder[idx] + 64
		c.workPrec = wp
		c.ln2 = computeIvLn2(wp)
		c.halfSqrt2 = ivQuoPos(ivSqrtPos(ivExactUint64(2, wp), wp), ivExactUint64(2, wp), wp)
		five := ivExactUint64(5, wp)
		c.ln5 = ivLnPointWithConsts(five.lo, wp, c.ln2, c.halfSqrt2)
		c.ln10 = ivAdd(c.ln2, c.ln5, wp)
		sqrt5 := ivSqrtPos(five, wp)
		phi := ivQuoPos(ivAdd(ivExactUint64(1, wp), sqrt5, wp), ivExactUint64(2, wp), wp)
		c.lnPhi = ivLnIntervalWithConsts(phi, wp, c.ln2, c.halfSqrt2)
		c.halfLn5 = ivQuoPos(c.ln5, ivExactUint64(2, wp), wp)
		two64 := new(big.Float).SetPrec(wp).SetUint64(1)
		two64.SetMantExp(two64, 64)
		c.two64 = two64
	})
	return c
}

// ExpectedBitLen returns the exact bit length of F(n) for any n >= 0.
func ExpectedBitLen(n uint64) (uint64, error) {
	if n == 0 {
		return 0, nil
	}
	if n < binetExactCutoff {
		return uint64(exactSmallFib(n).BitLen()), nil
	}

	for idx := range precisionLadder {
		c := getLadderConstants(idx)
		lnFn := binetLnFibonacciWithConsts(n, c)
		log2Fn := ivQuoPos(lnFn, c.ln2, c.workPrec)
		loFloor, okLo := floorUint64WithBound(log2Fn.lo, c.two64)
		hiFloor, okHi := floorUint64WithBound(log2Fn.hi, c.two64)
		if okLo && okHi && loFloor == hiFloor {
			return loFloor + 1, nil
		}
	}
	return 0, fmt.Errorf("%w: bitlen for n=%d", ErrPrecisionExhausted, n)
}

// Top18Digits returns the leading up to 18 significant decimal digits of F(n) by truncation.
func Top18Digits(n uint64) (string, error) {
	if n < binetExactCutoff {
		return formatSmallTop18(exactSmallFib(n)), nil
	}

	for idx := range precisionLadder {
		c := getLadderConstants(idx)
		lnFn := binetLnFibonacciWithConsts(n, c)
		if digits, ok := top18FromLnIntervalWithConsts(lnFn, c); ok {
			return digits, nil
		}
	}
	return "", fmt.Errorf("%w: top18_digits for n=%d", ErrPrecisionExhausted, n)
}

// ExpectedBitLenAndTop18 returns both exact bit length and top 18 decimal digits
// of F(n), reusing a single Binet interval evaluation per precision step.
func ExpectedBitLenAndTop18(n uint64) (bitlen uint64, top18 string, err error) {
	if n == 0 {
		return 0, "0", nil
	}
	if n < binetExactCutoff {
		f := exactSmallFib(n)
		return uint64(f.BitLen()), formatSmallTop18(f), nil
	}

	var gotBL, gotTop bool
	for idx := range precisionLadder {
		c := getLadderConstants(idx)
		lnFn := binetLnFibonacciWithConsts(n, c)
		if !gotBL {
			log2Fn := ivQuoPos(lnFn, c.ln2, c.workPrec)
			loFloor, okLo := floorUint64WithBound(log2Fn.lo, c.two64)
			hiFloor, okHi := floorUint64WithBound(log2Fn.hi, c.two64)
			if okLo && okHi && loFloor == hiFloor {
				bitlen = loFloor + 1
				gotBL = true
			}
		}
		if !gotTop {
			if digits, ok := top18FromLnIntervalWithConsts(lnFn, c); ok {
				top18 = digits
				gotTop = true
			}
		}
		if gotBL && gotTop {
			return bitlen, top18, nil
		}
	}
	if !gotBL {
		return 0, "", fmt.Errorf("%w: bitlen for n=%d", ErrPrecisionExhausted, n)
	}
	return 0, "", fmt.Errorf("%w: top18_digits for n=%d", ErrPrecisionExhausted, n)
}

func formatSmallTop18(f *big.Int) string {
	s := f.String()
	if len(s) > 18 {
		return s[:18]
	}
	return s
}

// Top18DigitsFromWindow computes the leading up to 18 decimal digits directly from
// the top limbs window [limbs[L-k], ..., limbs[L-1]] and total bitlen.
func Top18DigitsFromWindow(bitlen uint64, topLimbs []uint64) (string, error) {
	if bitlen == 0 {
		return "0", nil
	}
	if len(topLimbs) == 0 {
		return "", fmt.Errorf("empty top limbs window for non-zero bitlen %d", bitlen)
	}

	totalLimbs := (bitlen-1)/64 + 1
	winLen := uint64(len(topLimbs))
	if winLen > totalLimbs {
		return "", fmt.Errorf("top limbs window length %d exceeds total limbs %d for bitlen %d", winLen, totalLimbs, bitlen)
	}
	if topLimbs[len(topLimbs)-1] == 0 {
		return "", fmt.Errorf("most significant limb is zero for non-zero bitlen %d", bitlen)
	}
	// winLen >= 1 guarantees skippedLimbs <= (MaxUint64-1)/64, so skippedLimbs*64 cannot overflow uint64.
	skippedLimbs := totalLimbs - winLen
	topBig := bigIntFromUint64Window(topLimbs)
	if skippedLimbs == 0 {
		return formatSmallTop18(topBig), nil
	}

	// Safe because F(n) >= 2^64 when skippedLimbs >= 1, so F(n) always has >= 19 digits.
	topPlusOne := new(big.Int).Add(topBig, big.NewInt(1))
	shiftBits := skippedLimbs * 64

	for idx := range precisionLadder {
		c := getLadderConstants(idx)
		shiftLn2 := ivMulScalarUint64(c.ln2, shiftBits, c.workPrec)
		lnLow := ivAdd(ivLnBigIntWithConsts(topBig, c.workPrec, c.ln2, c.halfSqrt2), shiftLn2, c.workPrec)
		lnHigh := ivAdd(ivLnBigIntWithConsts(topPlusOne, c.workPrec, c.ln2, c.halfSqrt2), shiftLn2, c.workPrec)
		lnVal := bfInterval{lo: lnLow.lo, hi: lnHigh.hi}
		if digits, ok := top18FromLnIntervalWithConsts(lnVal, c); ok {
			return digits, nil
		}
	}
	return "", fmt.Errorf("%w: top18_digits from bitlen=%d", ErrPrecisionExhausted, bitlen)
}

func top18FromLnIntervalWithConsts(lnVal bfInterval, c *precConstants) (string, bool) {
	prec := c.workPrec
	log10Val := ivQuoPos(lnVal, c.ln10, prec)
	eLo, okLo := floorUint64WithBound(log10Val.lo, c.two64)
	eHi, okHi := floorUint64WithBound(log10Val.hi, c.two64)
	if !okLo || !okHi || eLo != eHi {
		return "", false
	}

	eIntv := ivExactUint64(eLo, prec)
	frac := ivSub(log10Val, eIntv, prec)
	if frac.lo.Sign() < 0 {
		return "", false
	}
	expArg := ivMulPos(ivAdd(frac, ivExactUint64(17, prec), prec), c.ln10, prec)
	mant := ivExpWithLn2(expArg, prec, c.ln2)

	mLo, okMLo := floorUint64WithBound(mant.lo, c.two64)
	mHi, okMHi := floorUint64WithBound(mant.hi, c.two64)
	if !okMLo || !okMHi || mLo != mHi {
		return "", false
	}
	if mLo < 100_000_000_000_000_000 || mLo >= 1_000_000_000_000_000_000 {
		return "", false
	}
	return strconv.FormatUint(mLo, 10), true
}

func binetLnFibonacciWithConsts(n uint64, c *precConstants) bfInterval {
	prec := c.workPrec
	mainTerm := ivMulScalarUint64(c.lnPhi, n, prec)
	center := ivSub(mainTerm, c.halfLn5, prec)

	// For n >= 100, |ln(1 - (-1)^n * phi^(-2n))| <= 2 * phi^(-2n) < 2^(-max(137, min(n, prec+64)))
	// because phi^2 > 2.618 > 2^1.388, so 2 * phi^(-2n) < 2^(-137) at n=100 and < 2^(-n) for all n >= 100.
	epsExp := 137
	capExp := int(prec) + 64
	if n > uint64(epsExp) {
		if n >= uint64(capExp) {
			epsExp = capExp
		} else {
			epsExp = int(n)
		}
	}
	eps := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetInt64(1)
	eps.SetMantExp(eps, -epsExp)

	lo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Sub(center.lo, eps)
	hi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Add(center.hi, eps)
	return bfInterval{lo: lo, hi: hi}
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

func floorUint64WithBound(x, two64 *big.Float) (uint64, bool) {
	if x.Sign() < 0 || x.IsInf() {
		return 0, false
	}
	if x.Cmp(two64) >= 0 {
		return 0, false
	}
	v, acc := x.Uint64()
	if acc == big.Above && v == 0 {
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

func ivLnBigIntWithConsts(v *big.Int, prec uint, ln2, halfSqrt2 bfInterval) bfInterval {
	return ivLnIntervalWithConsts(ivExactBigInt(v, prec), prec, ln2, halfSqrt2)
}

func ivLnIntervalWithConsts(x bfInterval, prec uint, ln2, halfSqrt2 bfInterval) bfInterval {
	low := ivLnPointWithConsts(x.lo, prec, ln2, halfSqrt2)
	high := ivLnPointWithConsts(x.hi, prec, ln2, halfSqrt2)
	return bfInterval{lo: low.lo, hi: high.hi}
}

// computeIvLn2 computes ln(2) = 2*ln(4/3) + ln(9/8) rigorously without circularity.
func computeIvLn2(prec uint) bfInterval {
	fourThirds := ivQuoPos(ivExactUint64(4, prec), ivExactUint64(3, prec), prec)
	nineEighths := ivQuoPos(ivExactUint64(9, prec), ivExactUint64(8, prec), prec)
	ln43 := ivLnReduced(fourThirds, prec)
	ln98 := ivLnReduced(nineEighths, prec)
	return ivAdd(ivMulScalarUint64(ln43, 2, prec), ln98, prec)
}

func ivLnPointWithConsts(v *big.Float, prec uint, ln2, halfSqrt2 bfInterval) bfInterval {
	one := ivExactUint64(1, prec)
	if v.Cmp(one.lo) == 0 {
		z := new(big.Float).SetPrec(prec)
		return bfInterval{lo: z, hi: z}
	}

	m := new(big.Float).SetPrec(prec)
	exp2 := v.MantExp(m)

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

	if exp2 > 0 {
		return ivAdd(lnM, ivMulScalarUint64(ln2, uint64(exp2), prec), prec)
	}
	return ivSub(lnM, ivMulScalarUint64(ln2, uint64(-exp2), prec), prec)
}

// ivLnReduced computes ln(m) for m in [sqrt(2)/2, sqrt(2)] reusing scratch big.Floats.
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

	res := ivLnSeries(u, u2, prec)
	if negate {
		return ivNeg(res)
	}
	return res
}

func ivLnSeries(u, u2 bfInterval, prec uint) bfInterval {
	sumLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf)
	sumHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf)
	powLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Set(u.lo)
	powHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).Set(u.hi)
	termLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf)
	termHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf)
	denom := new(big.Float).SetPrec(prec)

	thresh := new(big.Float).SetPrec(prec).SetInt64(1)
	thresh.SetMantExp(thresh, -int(prec))

	for k := uint64(0); ; k++ {
		denom.SetUint64(2*k + 1)
		termLo.Quo(powLo, denom)
		termHi.Quo(powHi, denom)
		sumLo.Add(sumLo, termLo)
		sumHi.Add(sumHi, termHi)
		if termHi.Cmp(thresh) < 0 || k >= 4096 {
			break
		}
		powLo.Mul(powLo, u2.lo)
		powHi.Mul(powHi, u2.hi)
	}

	// Multiply sum by 2 and add truncation remainder bound < 4 * lastTerm (since u^2 <= 0.03).
	sumLo.SetMantExp(sumLo, 1)
	sumHi.SetMantExp(sumHi, 1)
	termHi.SetMantExp(termHi, 2)
	sumHi.Add(sumHi, termHi)
	return bfInterval{lo: sumLo, hi: sumHi}
}

func ivExpWithLn2(x bfInterval, prec uint, ln2 bfInterval) bfInterval {
	low := ivExpPointWithLn2(x.lo, prec, ln2)
	high := ivExpPointWithLn2(x.hi, prec, ln2)
	return bfInterval{lo: low.lo, hi: high.hi}
}

func ivExpPointWithLn2(v *big.Float, prec uint, ln2 bfInterval) bfInterval {
	kFloat := new(big.Float).SetPrec(prec).Quo(v, ln2.lo)
	half := new(big.Float).SetPrec(prec).SetFloat64(0.5)
	if kFloat.Sign() >= 0 {
		kFloat.Add(kFloat, half)
	} else {
		kFloat.Sub(kFloat, half)
	}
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
	sumLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(1)
	sumHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(1)
	termLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(1)
	termHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(1)
	jFloat := new(big.Float).SetPrec(prec)

	thresh := new(big.Float).SetPrec(prec).SetInt64(1)
	thresh.SetMantExp(thresh, -int(prec))

	for j := uint64(1); ; j++ {
		jFloat.SetUint64(j)
		termLo.Mul(termLo, r.lo)
		termLo.Quo(termLo, jFloat)
		termHi.Mul(termHi, r.hi)
		termHi.Quo(termHi, jFloat)
		sumLo.Add(sumLo, termLo)
		sumHi.Add(sumHi, termHi)
		if termHi.Cmp(thresh) < 0 || j >= 4096 {
			break
		}
	}
	// Remainder bounded by 2 * lastTerm when |r| < 1 and j >= 2.
	termHi.SetMantExp(termHi, 1)
	sumHi.Add(sumHi, termHi)
	return bfInterval{lo: sumLo, hi: sumHi}
}
