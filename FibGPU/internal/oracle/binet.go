package oracle

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"math/bits"
	"strconv"
	"sync"
)

const (
	// DefaultSciPrecision is the default significant-digit precision for O(1) exponential output.
	DefaultSciPrecision = 7
	// MinSciPrecision is the minimum valid precision for O(1) exponential output.
	MinSciPrecision = 1
	// MaxSciPrecision is the maximum valid precision for O(1) exponential output.
	MaxSciPrecision = 34

	// binetLog10TwoFrac64 is floor(log10(2) * 2^64).
	binetLog10TwoFrac64 uint64 = 0x4d104d427de7fbcc
)

var (
	// ErrPrecisionExhausted indicates Binet interval bounds remained ambiguous at 4096 bits.
	ErrPrecisionExhausted = errors.New("binet interval precision exhausted at 4096 bits")
	// ErrInvalidPrecision indicates a precision outside [1, 34].
	ErrInvalidPrecision = errors.New("precision must be in [1, 34]")
)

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

// ExpectedSci returns the canonical O(1) exponential notation of F(n) at precision P in [1, 34].
func ExpectedSci(n uint64, precision int) (string, error) {
	if precision < MinSciPrecision || precision > MaxSciPrecision {
		return "", fmt.Errorf("%w (got %d)", ErrInvalidPrecision, precision)
	}
	if n == 0 {
		return "0", nil
	}
	if n < binetExactCutoff {
		return formatSmallFibSci(exactSmallFib(n), precision), nil
	}

	for idx := range precisionLadder {
		c := getLadderConstants(idx)
		lnFn := binetLnFibonacciWithConsts(n, c)
		if sci, ok := sciFromLnIntervalWithConsts(lnFn, c, precision); ok {
			return sci, nil
		}
	}
	return "", fmt.Errorf("%w: sci for n=%d precision=%d", ErrPrecisionExhausted, n, precision)
}

// ExpectedBitLenAndSci returns both exact bit length and canonical O(1) exponential
// notation of F(n), reusing a single Binet interval evaluation per precision step.
func ExpectedBitLenAndSci(n uint64, precision int) (bitlen uint64, sci string, err error) {
	if precision < MinSciPrecision || precision > MaxSciPrecision {
		return 0, "", fmt.Errorf("%w (got %d)", ErrInvalidPrecision, precision)
	}
	if n == 0 {
		return 0, "0", nil
	}
	if n < binetExactCutoff {
		f := exactSmallFib(n)
		return uint64(f.BitLen()), formatSmallFibSci(f, precision), nil
	}

	var gotBL, gotSci bool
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
		if !gotSci {
			if s, ok := sciFromLnIntervalWithConsts(lnFn, c, precision); ok {
				sci = s
				gotSci = true
			}
		}
		if gotBL && gotSci {
			return bitlen, sci, nil
		}
	}
	if !gotBL {
		return 0, "", fmt.Errorf("%w: bitlen for n=%d", ErrPrecisionExhausted, n)
	}
	return 0, "", fmt.Errorf("%w: sci for n=%d precision=%d", ErrPrecisionExhausted, n, precision)
}

type u128 struct {
	hi uint64
	lo uint64
}

func (a u128) cmp(b u128) int {
	if a.hi != b.hi {
		if a.hi < b.hi {
			return -1
		}
		return 1
	}
	if a.lo != b.lo {
		if a.lo < b.lo {
			return -1
		}
		return 1
	}
	return 0
}

func (a u128) add(b u128) u128 {
	lo, carry := bits.Add64(a.lo, b.lo, 0)
	hi, _ := bits.Add64(a.hi, b.hi, carry)
	return u128{hi: hi, lo: lo}
}

func (a u128) sub(b u128) u128 {
	lo, borrow := bits.Sub64(a.lo, b.lo, 0)
	hi, _ := bits.Sub64(a.hi, b.hi, borrow)
	return u128{hi: hi, lo: lo}
}

func (a u128) mul(b u128) u128 {
	hi, lo := bits.Mul64(a.lo, b.lo)
	hi += a.hi*b.lo + a.lo*b.hi
	return u128{hi: hi, lo: lo}
}

func (a u128) lsh1() u128 {
	return u128{hi: (a.hi << 1) | (a.lo >> 63), lo: a.lo << 1}
}

func (a u128) divMod10() (quot u128, rem uint64) {
	qHi, rHi := bits.Div64(0, a.hi, 10)
	qLo, rLo := bits.Div64(rHi, a.lo, 10)
	return u128{hi: qHi, lo: qLo}, rLo
}

func (a u128) divMod(d u128) (q, r u128) {
	if a.cmp(d) < 0 {
		return u128{}, a
	}
	if d.hi == 0 {
		qHi, rHi := bits.Div64(0, a.hi, d.lo)
		qLo, rLo := bits.Div64(rHi, a.lo, d.lo)
		return u128{hi: qHi, lo: qLo}, u128{lo: rLo}
	}
	nBits := 64 + bits.Len64(a.hi)
	for bit := nBits - 1; bit >= 0; bit-- {
		r = r.lsh1()
		if bit >= 64 {
			r.lo |= (a.hi >> uint(bit-64)) & 1
		} else {
			r.lo |= (a.lo >> uint(bit)) & 1
		}
		if r.cmp(d) >= 0 {
			r = r.sub(d)
			if bit >= 64 {
				q.hi |= uint64(1) << uint(bit-64)
			} else {
				q.lo |= uint64(1) << uint(bit)
			}
		}
	}
	return q, r
}

var oraclePow10U128 = initOraclePow10U128()

func initOraclePow10U128() [39]u128 {
	var t [39]u128
	t[0] = u128{lo: 1}
	ten := u128{lo: 10}
	for i := 1; i < len(t); i++ {
		t[i] = t[i-1].mul(ten)
	}
	return t
}

func bigIntToU128(v *big.Int) (u128, bool) {
	if v == nil || v.Sign() < 0 || v.BitLen() > 128 {
		return u128{}, false
	}
	var buf [16]byte
	v.FillBytes(buf[:])
	return u128{
		hi: binary.BigEndian.Uint64(buf[0:8]),
		lo: binary.BigEndian.Uint64(buf[8:16]),
	}, true
}

func formatSciMantissaU128(mant u128, exp uint64, precision int) string {
	var digits [MaxSciPrecision]byte
	cur := mant
	for i := precision - 1; i >= 0; i-- {
		var rem uint64
		cur, rem = cur.divMod10()
		digits[i] = byte('0' + rem)
	}
	var buf [MaxSciPrecision + 32]byte
	pos := 0
	buf[pos] = digits[0]
	pos++
	if precision > 1 {
		buf[pos] = '.'
		pos++
		copy(buf[pos:], digits[1:precision])
		pos += precision - 1
	}
	buf[pos] = 'e'
	buf[pos+1] = '+'
	pos += 2
	if exp < 10 {
		buf[pos] = '0'
		buf[pos+1] = byte('0' + exp)
		pos += 2
		return string(buf[:pos])
	}
	return string(strconv.AppendUint(buf[:pos], exp, 10))
}

func formatSmallFibSci(f *big.Int, precision int) string {
	if f == nil || f.Sign() == 0 {
		return "0"
	}
	x, _ := bigIntToU128(f)
	bl := uint64(f.BitLen())
	e, _ := bits.Mul64(bl-1, binetLog10TwoFrac64)
	for e+1 < uint64(len(oraclePow10U128)) && x.cmp(oraclePow10U128[e+1]) >= 0 {
		e++
	}
	for e > 0 && x.cmp(oraclePow10U128[e]) < 0 {
		e--
	}

	pMinus1 := uint64(precision - 1)
	var mant u128
	switch {
	case e < pMinus1:
		mant = x.mul(oraclePow10U128[pMinus1-e])
	case e == pMinus1:
		mant = x
	default:
		d := oraclePow10U128[e-pMinus1]
		q, r := x.divMod(d)
		twoR := r.lsh1()
		cmp := twoR.cmp(d)
		if cmp > 0 || (cmp == 0 && (q.lo&1) == 1) {
			q = q.add(u128{lo: 1})
		}
		if q.cmp(oraclePow10U128[precision]) == 0 {
			q = oraclePow10U128[precision-1]
			e++
		}
		mant = q
	}
	return formatSciMantissaU128(mant, e, precision)
}

func floorBigIntWithFrac(x *big.Float) (val u128, hasFrac, ok bool) {
	if x == nil || x.Sign() < 0 || x.IsInf() {
		return u128{}, false, false
	}
	iv, acc := x.Int(nil)
	u, fits := bigIntToU128(iv)
	if !fits {
		return u128{}, false, false
	}
	return u, acc == big.Below, true
}

func sciFromLnIntervalWithConsts(lnVal bfInterval, c *precConstants, precision int) (string, bool) {
	prec := c.workPrec
	log10Val := ivQuoPos(lnVal, c.ln10, prec)
	eLo, okLo := floorUint64WithBound(log10Val.lo, c.two64)
	eHi, okHi := floorUint64WithBound(log10Val.hi, c.two64)
	if !okLo || !okHi {
		return "", false
	}
	if eLo == eHi {
		return resolveBinetNormalSci(log10Val, eLo, c, precision)
	}
	if eHi == eLo+1 {
		return resolveBinetRolloverSci(log10Val, eHi, c, precision)
	}
	return "", false
}

func resolveBinetNormalSci(log10Val bfInterval, e uint64, c *precConstants, precision int) (string, bool) {
	prec := c.workPrec
	frac := ivSub(log10Val, ivExactUint64(e, prec), prec)
	if frac.lo.Sign() < 0 {
		return "", false
	}
	expArg := ivMulPos(ivAdd(frac, ivExactUint64(uint64(precision-1), prec), prec), c.ln10, prec)
	mant := ivExpWithLn2(expArg, prec, c.ln2)

	twoLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).SetMantExp(mant.lo, 1)
	twoHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetMantExp(mant.hi, 1)
	fLo, fracLo, okLo := floorBigIntWithFrac(twoLo)
	fHi, _, okHi := floorBigIntWithFrac(twoHi)
	if !okLo || !okHi {
		return "", false
	}

	cand := fLo.add(u128{lo: 1})
	cand = u128{hi: cand.hi >> 1, lo: (cand.lo >> 1) | (cand.hi << 63)}
	twoCand := cand.lsh1()
	twoCandMinus1 := twoCand.sub(u128{lo: 1})

	gtLower := fLo.cmp(twoCandMinus1) > 0 || (fLo.cmp(twoCandMinus1) == 0 && fracLo)
	ltUpper := fHi.cmp(twoCand) <= 0
	if !gtLower || !ltUpper {
		return "", false
	}
	if cand.cmp(oraclePow10U128[precision]) == 0 {
		cand = oraclePow10U128[precision-1]
		e++
	}
	if cand.cmp(oraclePow10U128[precision-1]) < 0 || cand.cmp(oraclePow10U128[precision]) >= 0 {
		return "", false
	}
	return formatSciMantissaU128(cand, e, precision), true
}

func resolveBinetRolloverSci(log10Val bfInterval, eNext uint64, c *precConstants, precision int) (string, bool) {
	prec := c.workPrec
	frac := ivSub(log10Val, ivExactUint64(eNext, prec), prec)
	shift := ivAdd(frac, ivExactUint64(uint64(precision-1), prec), prec)
	expArg := ivMulPos(shift, c.ln10, prec)
	mant := ivExpWithLn2(expArg, prec, c.ln2)

	twentyLo := new(big.Float).SetPrec(prec).SetMode(big.ToNegativeInf).Mul(mant.lo, new(big.Float).SetPrec(prec).SetUint64(20))
	twoHi := new(big.Float).SetPrec(prec).SetMode(big.ToPositiveInf).SetMantExp(mant.hi, 1)
	fLo20, fracLo20, okLo := floorBigIntWithFrac(twentyLo)
	fHi2, _, okHi := floorBigIntWithFrac(twoHi)
	if !okLo || !okHi {
		return "", false
	}

	base := oraclePow10U128[precision-1]
	lowerBound := base.mul(u128{lo: 20}).sub(u128{lo: 1})
	upperBound := base.lsh1()
	if (fLo20.cmp(lowerBound) > 0 || (fLo20.cmp(lowerBound) == 0 && fracLo20)) && fHi2.cmp(upperBound) <= 0 {
		return formatSciMantissaU128(base, eNext, precision), true
	}
	return "", false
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
