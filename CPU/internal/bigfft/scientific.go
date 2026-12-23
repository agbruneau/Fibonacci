// Canonical O(1) exponential formatting ("d.dddde+XX" / "0") for arbitrarily
// large non-negative integers using pure binary arithmetic (zero float64,
// zero base-10 conversion or fallback).
//
// Contract:
//   - x == 0 -> "0"
//   - x > 0  -> "<d>.<P-1 digits>e+<exp>" (or "<d>e+<exp>" when P == 1),
//     exponent >= 2 digits (e+00, e+05, e+2089876), IEEE half-to-even rounding,
//     carry 9.999... -> 1.000...e+(e+1).
//   - Precision P is configurable in [1, 34] (default 7).
//
// Algorithm:
//   - bitLen <= 128: exact stack-allocated uint128 formatting (0 allocs).
//   - bitLen > 128:  O(1) directed-rounding interval arithmetic on the top K
//     bits (K = 128 for P <= 18, K = 256 for P <= 34) with decoupled int64
//     binary exponents and a precomputed 384-bit 10^(2^j) table. If an interval
//     straddles a decade or half-way boundary, K doubles (256 -> 512 -> ...)
//     with matching precision, falling through to an exact binary integer
//     comparison (2*x vs (2q+1)*5^s*2^s) for exact mathematical ties.

package bigfft

import (
	"math"
	"math/big"
	"math/bits"
	"strconv"
	"sync"
)

const asciiDigits = "0123456789"

const (
	// DefaultScientificPrecision is the default number of significant digits.
	DefaultScientificPrecision = 7
	// MinScientificPrecision is the minimum supported significant digit count.
	MinScientificPrecision = 1
	// MaxScientificPrecision is the maximum supported significant digit count.
	MaxScientificPrecision = 34

	// sciFastPrec is the bit precision of the precomputed 10^(2^j) enclosures
	// and fast-path scratch floats (384 bits = 6 uint64 words). After 61
	// squarings/multiplications the accumulated error is <= 2^(61-383) = 2^-322,
	// leaving >64 guard bits beyond a 256-bit top-bit window.
	sciFastPrec = 384

	// sciPow10TableBits covers decimal exponents up to 2^61 - 1 (~2.3e18)
	// without int64 binary-exponent overflow.
	sciPow10TableBits = 61

	// tenPow19 is 10^19, the largest power of 10 fitting in uint64.
	tenPow19 uint64 = 10_000_000_000_000_000_000

	// log10Of2Fixed64 is floor(log10(2) * 2^64). Multiplying (bitLen-1) by
	// this constant with bits.Mul64 yields floor((bitLen-1)*log10(2)) in pure
	// integer arithmetic (zero float64), within {e-1, e} of floor(log10(x)).
	log10Of2Fixed64 uint64 = 5553023288523357132
)

// uint128 holds an unsigned 128-bit integer (hi*2^64 + lo).
type uint128 struct {
	hi, lo uint64
}

// sciFloat represents a positive real value mant * 2^exp where mant is a
// big.Float normalized in [0.5, 1) and exp is a decoupled int64 binary exponent.
type sciFloat struct {
	mant big.Float
	exp  int64
}

// mulSciFloat sets dst = a * b using dst.mant's precision and rounding mode,
// keeping dst.mant normalized in [0.5, 1).
func mulSciFloat(dst, a, b *sciFloat) {
	dst.mant.Mul(&a.mant, &b.mant)
	de := dst.mant.MantExp(&dst.mant)
	dst.exp = a.exp + b.exp + int64(de)
}

// sciScratch holds pre-sized 384-bit temporaries reused across fast-path calls.
type sciScratch struct {
	xLo, xHi       sciFloat
	fHi, fLo       big.Float
	pLo, pHi       sciFloat
	pTmpLo, pTmpHi sciFloat
	mLo, mHi       big.Float
	halfLo, halfHi big.Float
	intLo, intHi   big.Int
}

var (
	sciBigOne  = big.NewInt(1)
	sciBigFive = big.NewInt(5)

	invPow10Pow2Lo [sciPow10TableBits]sciFloat
	invPow10Pow2Hi [sciPow10TableBits]sciFloat

	pow10Float  [MaxScientificPrecision + 1]big.Float
	pow10BinExp [MaxScientificPrecision + 1]int64
	pow10U128   [MaxScientificPrecision + 1]uint128
	sciConst05  big.Float

	sciScratchPool = sync.Pool{
		New: func() any {
			return newSciScratch(sciFastPrec)
		},
	}
)

func newSciScratch(prec uint) *sciScratch {
	s := &sciScratch{}
	s.xLo.mant.SetPrec(prec)
	s.xHi.mant.SetPrec(prec)
	s.fHi.SetPrec(prec)
	s.fLo.SetPrec(prec)
	s.pLo.mant.SetPrec(prec).SetMode(big.ToNegativeInf)
	s.pHi.mant.SetPrec(prec).SetMode(big.ToPositiveInf)
	s.pTmpLo.mant.SetPrec(prec).SetMode(big.ToNegativeInf)
	s.pTmpHi.mant.SetPrec(prec).SetMode(big.ToPositiveInf)
	s.mLo.SetPrec(prec).SetMode(big.ToNegativeInf)
	s.mHi.SetPrec(prec).SetMode(big.ToPositiveInf)
	s.halfLo.SetPrec(prec).SetMode(big.ToNegativeInf)
	s.halfHi.SetPrec(prec).SetMode(big.ToPositiveInf)
	return s
}

func init() {
	// Enclose 1/10 = 0.8 * 2^-3 with directed rounding using exact integers (zero float64).
	var oneF, tenF big.Float
	oneF.SetPrec(sciFastPrec).SetUint64(1)
	tenF.SetPrec(sciFastPrec).SetUint64(10)
	invPow10Pow2Lo[0].mant.SetPrec(sciFastPrec).SetMode(big.ToNegativeInf).Quo(&oneF, &tenF)
	invPow10Pow2Lo[0].exp = int64(invPow10Pow2Lo[0].mant.MantExp(&invPow10Pow2Lo[0].mant))
	invPow10Pow2Hi[0].mant.SetPrec(sciFastPrec).SetMode(big.ToPositiveInf).Quo(&oneF, &tenF)
	invPow10Pow2Hi[0].exp = int64(invPow10Pow2Hi[0].mant.MantExp(&invPow10Pow2Hi[0].mant))
	for j := 1; j < sciPow10TableBits; j++ {
		invPow10Pow2Lo[j].mant.SetPrec(sciFastPrec).SetMode(big.ToNegativeInf)
		mulSciFloat(&invPow10Pow2Lo[j], &invPow10Pow2Lo[j-1], &invPow10Pow2Lo[j-1])
		invPow10Pow2Hi[j].mant.SetPrec(sciFastPrec).SetMode(big.ToPositiveInf)
		mulSciFloat(&invPow10Pow2Hi[j], &invPow10Pow2Hi[j-1], &invPow10Pow2Hi[j-1])
	}

	// Exact 0.5 = 1 * 2^-1 via SetUint64 + SetMantExp (zero float64).
	sciConst05.SetPrec(sciFastPrec).SetUint64(1)
	sciConst05.SetMantExp(&sciConst05, -1)

	// Precompute exact 10^p for p in [0, 34] (10^34 < 2^113 fits in uint128 and 384-bit float).
	cur := uint128{lo: 1}
	for p := 0; p <= MaxScientificPrecision; p++ {
		pow10U128[p] = cur
		setBigFloatFromUint128(&pow10Float[p], sciFastPrec, cur)
		pow10BinExp[p] = int64(pow10Float[p].MantExp(nil))
		if p < MaxScientificPrecision {
			cur = mulUint128By10(cur)
		}
	}
}

func mulUint128By10(v uint128) uint128 {
	hi, lo := bits.Mul64(v.lo, 10)
	return uint128{hi: v.hi*10 + hi, lo: lo}
}

func setBigFloatFromUint128(dst *big.Float, prec uint, v uint128) {
	var fHi, fLo big.Float
	fHi.SetPrec(prec).SetUint64(v.hi)
	fHi.SetMantExp(&fHi, 64)
	fLo.SetPrec(prec).SetUint64(v.lo)
	dst.SetPrec(prec).Add(&fHi, &fLo)
}

func clampPrecision(precision int) int {
	if precision < MinScientificPrecision {
		return DefaultScientificPrecision
	}
	if precision > MaxScientificPrecision {
		return MaxScientificPrecision
	}
	return precision
}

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
	precision = clampPrecision(precision)
	for len(words) > 0 && words[len(words)-1] == 0 {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return append(dst, '0'), 1
	}

	bitLen := wordsBitLen(words)
	if bitLen <= 128 {
		v := extractExactUint128(words)
		return appendSciUint128Exact(dst, v, precision)
	}

	// Fast O(1) pass with pooled 384-bit scratch.
	if out, digits, ok := appendSciFast(dst, words, bitLen, precision); ok {
		return out, digits
	}

	// Extensible window: double K (256 -> 512 -> 1024 -> ...) up to bitLen.
	if out, digits, ok := appendSciExtensible(dst, words, bitLen, precision); ok {
		return out, digits
	}

	// Exact binary integer comparison for mathematically exact ties / powers of 10.
	return appendSciExactBinary(dst, words, bitLen, precision)
}

func wordsBitLen(words []big.Word) int64 {
	n := len(words)
	if n == 0 {
		return 0
	}
	return int64(n-1)*int64(_W) + int64(bits.Len(uint(words[n-1])))
}

func extractExactUint128(words []big.Word) uint128 {
	if _W == 64 {
		lo := uint64(words[0])
		var hi uint64
		if len(words) > 1 {
			hi = uint64(words[1])
		}
		return uint128{hi: hi, lo: lo}
	}
	var lo, hi uint64
	if len(words) > 0 {
		lo = uint64(words[0])
	}
	if len(words) > 1 {
		lo |= uint64(words[1]) << 32
	}
	if len(words) > 2 {
		hi = uint64(words[2])
	}
	if len(words) > 3 {
		hi |= uint64(words[3]) << 32
	}
	return uint128{hi: hi, lo: lo}
}

// appendSciUint128Exact formats any positive uint128 into canonical scientific
// notation with exact half-to-even rounding and zero heap allocations.
func appendSciUint128Exact(dst []byte, v uint128, precision int) (out []byte, numDigits int64) {
	var digBuf [40]byte
	start := formatUint128Digits(&digBuf, v)
	digits := digBuf[start:]
	numDigits = int64(len(digits))
	exp := numDigits - 1

	var mant [MaxScientificPrecision]byte
	if len(digits) <= precision {
		copy(mant[:], digits)
		for i := len(digits); i < precision; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant[:precision], digits[:precision])
		if shouldRoundUpHalfEvenBytes(mant[precision-1], digits[precision:]) {
			if carryMantissa(mant[:precision]) {
				exp++
			}
		}
	}
	return appendSciMantissa(dst, mant[:precision], exp), numDigits
}

// formatUint128Digits writes the unpadded decimal digits of positive v into
// the tail of buf (40 bytes) using at most two uint64 divisions by 10^19.
func formatUint128Digits(buf *[40]byte, v uint128) int {
	if v.hi == 0 {
		pos := len(buf)
		x := v.lo
		for x > 0 {
			pos--
			q := x / 10
			buf[pos] = asciiDigits[x-q*10]
			x = q
		}
		return pos
	}

	var qHi, rHi uint64
	if v.hi >= tenPow19 {
		qHi = 1
		rHi = v.hi - tenPow19
	} else {
		rHi = v.hi
	}
	qLo, rLo := bits.Div64(rHi, v.lo, tenPow19)
	q2, rMid := bits.Div64(qHi, qLo, tenPow19)

	writeFixed19(buf[21:40], rLo)
	if q2 == 0 {
		pos := 21
		x := rMid
		for x > 0 {
			pos--
			q := x / 10
			buf[pos] = asciiDigits[x-q*10]
			x = q
		}
		return pos
	}
	writeFixed19(buf[2:21], rMid)
	buf[1] = asciiDigits[q2]
	return 1
}

func writeFixed19(dst []byte, v uint64) {
	for i := len(dst) - 1; i >= 0; i-- {
		q := v / 10
		dst[i] = asciiDigits[v-q*10]
		v = q
	}
}

func shouldRoundUpHalfEvenBytes(lastDigit byte, rest []byte) bool {
	if len(rest) == 0 || rest[0] < '5' {
		return false
	}
	if rest[0] > '5' {
		return true
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] != '0' {
			return true
		}
	}
	return (lastDigit-'0')&1 == 1
}

func carryMantissa(mant []byte) bool {
	for i := len(mant) - 1; i >= 0; i-- {
		if mant[i] < '9' {
			mant[i]++
			return false
		}
		mant[i] = '0'
	}
	mant[0] = '1'
	return true
}

func estimateExp10(bitLen int64) int64 {
	if bitLen <= 1 {
		return 0
	}
	hi, _ := bits.Mul64(uint64(bitLen-1), log10Of2Fixed64)
	if hi > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(hi)
}

// appendSciFast runs the O(1) pooled 384-bit interval path using K=128 (for
// P <= 18) or K=256 (for P > 18).
func appendSciFast(dst []byte, words []big.Word, bitLen int64, precision int) (out []byte, numDigits int64, ok bool) {
	sc := sciScratchPool.Get().(*sciScratch)
	defer sciScratchPool.Put(sc)

	var strictHi bool
	if precision <= 18 {
		hi, lo := extractTop128(words)
		buildTop128Interval(sc, hi, lo, bitLen)
		strictHi = true
	} else {
		k := min(bitLen, int64(256))
		strictHi = k < bitLen
		buildTopKInterval(sc, words, bitLen, k, sciFastPrec)
	}

	return resolveIntervalSci(dst, sc, estimateExp10(bitLen), precision, strictHi, true)
}

// appendSciExtensible widens the top-bit window K = 256, 512, 1024, ... up to
// bitLen with matching directed-rounding precision prec = K + 128.
func appendSciExtensible(dst []byte, words []big.Word, bitLen int64, precision int) (out []byte, numDigits int64, ok bool) {
	expEst := estimateExp10(bitLen)
	startK := int64(256)
	if precision > 18 {
		startK = 512
	}

	for k := startK; ; k *= 2 {
		useK := min(k, bitLen)
		if useK < 0 {
			return nil, 0, false
		}
		strictHi := useK < bitLen
		prec := uint(useK) + 128
		sc := newSciScratch(prec)
		buildTopKInterval(sc, words, bitLen, useK, prec)

		if out, digits, ok := resolveIntervalSci(dst, sc, expEst, precision, strictHi, false); ok {
			return out, digits, true
		}
		if useK >= bitLen {
			return nil, 0, false
		}
	}
}

func resolveIntervalSci(
	dst []byte,
	sc *sciScratch,
	expEst int64,
	precision int,
	strictHi bool,
	usePrecomputedTable bool,
) (out []byte, numDigits int64, ok bool) {
	expAligned, ok := alignScientificDecade(sc, expEst, precision, strictHi, usePrecomputedTable)
	if !ok {
		return nil, 0, false
	}

	sc.halfLo.Add(&sc.mLo, &sciConst05)
	sc.halfHi.Add(&sc.mHi, &sciConst05)

	qLo, accLo := extractFloorUint128(&sc.halfLo, &sc.intLo)
	qHi, _ := extractFloorUint128(&sc.halfHi, &sc.intHi)
	if qLo != qHi || accLo == big.Exact {
		return nil, 0, false
	}

	numDigits = expAligned + 1
	sciExp := expAligned
	mant := qLo
	if mant == pow10U128[precision] {
		mant = pow10U128[precision-1]
		sciExp++
	}
	return appendSciFromUint128Mant(dst, mant, precision, sciExp), numDigits, true
}

func scaleSciInterval(sc *sciScratch, scaleExp int64, usePrecomputedTable bool) (mLoExp, mHiExp int64) {
	if usePrecomputedTable {
		invPow10IntervalFast(sc, scaleExp)
		sc.mLo.Mul(&sc.xLo.mant, &sc.pLo.mant)
		mLoExp = sc.xLo.exp + sc.pLo.exp + int64(sc.mLo.MantExp(&sc.mLo))
		sc.mHi.Mul(&sc.xHi.mant, &sc.pHi.mant)
		mHiExp = sc.xHi.exp + sc.pHi.exp + int64(sc.mHi.MantExp(&sc.mHi))
		return mLoExp, mHiExp
	}
	pow10IntervalDynamic(&sc.pLo, &sc.pHi, scaleExp, sc.pLo.mant.Prec())
	sc.mLo.Quo(&sc.xLo.mant, &sc.pHi.mant)
	mLoExp = sc.xLo.exp - sc.pHi.exp + int64(sc.mLo.MantExp(&sc.mLo))
	sc.mHi.Quo(&sc.xHi.mant, &sc.pLo.mant)
	mHiExp = sc.xHi.exp - sc.pLo.exp + int64(sc.mHi.MantExp(&sc.mHi))
	return mLoExp, mHiExp
}

func alignScientificDecade(
	sc *sciScratch,
	expEst int64,
	precision int,
	strictHi bool,
	usePrecomputedTable bool,
) (int64, bool) {
	minBinExp := pow10BinExp[precision-1]
	maxBinExp := pow10BinExp[precision]
	loBound := &pow10Float[precision-1]
	hiBound := &pow10Float[precision]

	for range 4 {
		scaleExp := expEst - int64(precision-1)
		if scaleExp < 0 || scaleExp >= int64(1)<<sciPow10TableBits {
			return 0, false
		}
		mLoExp, mHiExp := scaleSciInterval(sc, scaleExp, usePrecomputedTable)

		if mHiExp < minBinExp {
			expEst--
			continue
		}
		if mLoExp > maxBinExp {
			expEst++
			continue
		}
		if mLoExp < -1024 || mLoExp > 1024 || mHiExp < -1024 || mHiExp > 1024 {
			return 0, false
		}
		sc.mLo.SetMantExp(&sc.mLo, int(mLoExp))
		sc.mHi.SetMantExp(&sc.mHi, int(mHiExp))

		if step, resolved := checkDecadeBounds(&sc.mLo, &sc.mHi, loBound, hiBound, strictHi); resolved {
			return expEst, true
		} else if step != 0 {
			expEst += step
			continue
		}
		return 0, false
	}
	return 0, false
}

func checkDecadeBounds(mLo, mHi, loBound, hiBound *big.Float, strictHi bool) (step int64, resolved bool) {
	if cmp := mHi.Cmp(loBound); cmp < 0 || (strictHi && cmp == 0) {
		return -1, false
	}
	if mLo.Cmp(hiBound) >= 0 {
		return 1, false
	}
	hiCmp := mHi.Cmp(hiBound)
	if mLo.Cmp(loBound) < 0 || hiCmp > 0 || (!strictHi && hiCmp == 0) {
		return 0, false
	}
	return 0, true
}

// appendSciExactBinary resolves exact mathematical ties or exact powers of 10
// using pure binary integer arithmetic (5^s << s and QuoRem), with zero
// base-10 string conversion.
func appendSciExactBinary(dst []byte, words []big.Word, bitLen int64, precision int) (out []byte, numDigits int64) {
	var x big.Int
	x.SetBits(words)

	exp := estimateExp10(bitLen)
	p10 := pow10BigInt(exp)
	ten := big.NewInt(10)
	for x.Cmp(p10) < 0 {
		exp--
		p10.Quo(p10, ten)
	}
	nextP10 := new(big.Int).Mul(p10, ten)
	for x.Cmp(nextP10) >= 0 {
		exp++
		p10.Set(nextP10)
		nextP10.Mul(nextP10, ten)
	}

	scaleExp := exp - int64(precision-1)
	scale := pow10BigInt(scaleExp)

	q := new(big.Int)
	rem := new(big.Int)
	q.QuoRem(&x, scale, rem)

	twiceRem := rem.Lsh(rem, 1)
	cmp := twiceRem.Cmp(scale)
	if cmp > 0 || (cmp == 0 && q.Bit(0) == 1) {
		q.Add(q, sciBigOne)
	}

	mant := extractExactUint128(q.Bits())
	numDigits = exp + 1
	sciExp := exp
	if mant == pow10U128[precision] {
		mant = pow10U128[precision-1]
		sciExp++
	}
	return appendSciFromUint128Mant(dst, mant, precision, sciExp), numDigits
}

func pow10BigInt(exp int64) *big.Int {
	if exp <= 0 {
		return big.NewInt(1)
	}
	res := new(big.Int).Exp(sciBigFive, big.NewInt(exp), nil)
	return res.Lsh(res, uint(exp))
}

func extractFloorUint128(f *big.Float, scratch *big.Int) (uint128, big.Accuracy) {
	if f.MantExp(nil) <= 64 {
		u, acc := f.Uint64()
		return uint128{lo: u}, acc
	}
	i, acc := f.Int(scratch)
	return extractExactUint128(i.Bits()), acc
}

// extractTop128 extracts floor(x / 2^(bitLen-128)) as (hi, lo) in O(1).
// Caller requires wordsBitLen(words) > 128.
func extractTop128(words []big.Word) (hi, lo uint64) {
	n := len(words)
	topBits := bits.Len(uint(words[n-1]))
	if _W == 64 {
		w0 := uint64(words[n-1])
		w1 := uint64(words[n-2])
		if topBits == 64 {
			return w0, w1
		}
		w2 := uint64(words[n-3])
		lsh := uint(64 - topBits)
		rsh := uint(topBits)
		return (w0 << lsh) | (w1 >> rsh), (w1 << lsh) | (w2 >> rsh)
	}

	w0 := (uint64(words[n-1]) << 32) | uint64(words[n-2])
	w1 := (uint64(words[n-3]) << 32) | uint64(words[n-4])
	if topBits == 32 {
		return w0, w1
	}
	w2 := uint64(words[n-5]) << 32
	topBits64 := topBits + 32
	lsh := uint(64 - topBits64)
	rsh := uint(topBits64)
	return (w0 << lsh) | (w1 >> rsh), (w1 << lsh) | (w2 >> rsh)
}

func buildTop128Interval(sc *sciScratch, hi, lo uint64, bitLen int64) {
	setSciFloatFromUint128(&sc.xLo, &sc.fHi, &sc.fLo, hi, lo, bitLen)
	loNext, carry := bits.Add64(lo, 1, 0)
	hiNext, overflow := bits.Add64(hi, 0, carry)
	if overflow != 0 {
		sc.xHi.mant.SetUint64(1)
		sc.xHi.mant.SetMantExp(&sc.xHi.mant, -1)
		sc.xHi.exp = bitLen + 1
		return
	}
	setSciFloatFromUint128(&sc.xHi, &sc.fHi, &sc.fLo, hiNext, loNext, bitLen)
}

func setSciFloatFromUint128(dst *sciFloat, fHi, fLo *big.Float, hi, lo uint64, bitLen int64) {
	fHi.SetUint64(hi)
	fHi.SetMantExp(fHi, 64)
	fLo.SetUint64(lo)
	dst.mant.Add(fHi, fLo)
	de := dst.mant.MantExp(&dst.mant)
	dst.exp = bitLen - 128 + int64(de)
}

// buildTopKInterval constructs exact normalized sciFloats enclosing
// xLo <= x <= xHi (strictly x < xHi when k < bitLen) from only the top k bits.
func buildTopKInterval(sc *sciScratch, words []big.Word, bitLen, k int64, prec uint) {
	needWords := int(k/int64(_W)) + 2
	dropWords := max(len(words)-needWords, 0)
	sub := words[dropWords:]
	subBitLen := bitLen - int64(dropWords)*int64(_W)
	var shift uint
	if diff := subBitLen - k; diff > 0 {
		shift = uint(diff)
	}

	var view big.Int
	view.SetBits(sub)
	sc.intLo.Rsh(&view, shift)

	sc.xLo.mant.SetPrec(prec).SetMode(big.ToNegativeInf).SetInt(&sc.intLo)
	deLo := sc.xLo.mant.MantExp(&sc.xLo.mant)
	sc.xLo.exp = (bitLen - k) + int64(deLo)

	if k < bitLen {
		sc.intHi.Add(&sc.intLo, sciBigOne)
	} else {
		sc.intHi.Set(&sc.intLo)
	}
	sc.xHi.mant.SetPrec(prec).SetMode(big.ToPositiveInf).SetInt(&sc.intHi)
	deHi := sc.xHi.mant.MantExp(&sc.xHi.mant)
	sc.xHi.exp = (bitLen - k) + int64(deHi)
}

func invPow10IntervalFast(sc *sciScratch, exp int64) {
	// 1 = 0.5 * 2^1 via SetUint64 + MantExp (zero float64).
	curLo, nxtLo := &sc.pLo, &sc.pTmpLo
	curHi, nxtHi := &sc.pHi, &sc.pTmpHi
	curLo.mant.SetUint64(1)
	curLo.exp = int64(curLo.mant.MantExp(&curLo.mant))
	curHi.mant.SetUint64(1)
	curHi.exp = int64(curHi.mant.MantExp(&curHi.mant))
	if exp <= 0 {
		return
	}
	for j, e := 0, uint64(exp); e > 0; j, e = j+1, e>>1 {
		if e&1 != 0 {
			mulSciFloat(nxtLo, curLo, &invPow10Pow2Lo[j])
			mulSciFloat(nxtHi, curHi, &invPow10Pow2Hi[j])
			curLo, nxtLo = nxtLo, curLo
			curHi, nxtHi = nxtHi, curHi
		}
	}
	if curLo != &sc.pLo {
		sc.pLo.mant.Set(&curLo.mant)
		sc.pLo.exp = curLo.exp
		sc.pHi.mant.Set(&curHi.mant)
		sc.pHi.exp = curHi.exp
	}
}

func pow10IntervalDynamic(lo, hi *sciFloat, exp int64, prec uint) {
	lo.mant.SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(1)
	lo.exp = int64(lo.mant.MantExp(&lo.mant))
	hi.mant.SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(1)
	hi.exp = int64(hi.mant.MantExp(&hi.mant))

	var baseLo, baseHi sciFloat
	baseLo.mant.SetPrec(prec).SetMode(big.ToNegativeInf).SetUint64(10)
	baseLo.exp = int64(baseLo.mant.MantExp(&baseLo.mant))
	baseHi.mant.SetPrec(prec).SetMode(big.ToPositiveInf).SetUint64(10)
	baseHi.exp = int64(baseHi.mant.MantExp(&baseHi.mant))

	if exp <= 0 {
		return
	}
	for e := uint64(exp); e > 0; e >>= 1 {
		if e&1 != 0 {
			mulSciFloat(lo, lo, &baseLo)
			mulSciFloat(hi, hi, &baseHi)
		}
		if e > 1 {
			mulSciFloat(&baseLo, &baseLo, &baseLo)
			mulSciFloat(&baseHi, &baseHi, &baseHi)
		}
	}
}

func appendSciFromUint128Mant(dst []byte, mant uint128, precision int, exp int64) []byte {
	var digBuf [40]byte
	start := formatUint128Digits(&digBuf, mant)
	digits := digBuf[start:]
	// digits has exact length == precision (since 10^(P-1) <= mant < 10^P).
	return appendSciMantissa(dst, digits[:precision], exp)
}

func appendSciMantissa(dst, mant []byte, exp int64) []byte {
	dst = append(dst, mant[0])
	if len(mant) > 1 {
		dst = append(dst, '.')
		dst = append(dst, mant[1:]...)
	}
	dst = append(dst, 'e', '+')
	if exp < 10 {
		dst = append(dst, '0')
	}
	return strconv.AppendInt(dst, exp, 10)
}
