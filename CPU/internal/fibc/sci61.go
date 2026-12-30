package fibc

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

const (
	// MinSciPrecision is the minimum number of significant decimal digits for sci61.
	MinSciPrecision = 1
	// MaxSciPrecision is the maximum number of significant decimal digits for sci61.
	MaxSciPrecision = 34
	// DefaultSciPrecision is the default number of significant decimal digits for sci61.
	DefaultSciPrecision = 7
	// Sci61Levels is the number of binary power-of-ten levels covering bitlen <= 2^61.
	Sci61Levels = 61

	// floor(log10(2) * 2^64) for zero-float initial decimal exponent estimation.
	log10Of2Q64 uint64 = 0x4d104d427de7fbcc
	tenPow18    uint64 = 1_000_000_000_000_000_000

	// maxExactMidpointShift10 bounds O(1) exact stack midpoint resolution.
	// Any <= 8-limb top slice has 5-adic valuation <= 220, so exact ties are impossible above 220.
	maxExactMidpointShift10 uint64 = 512

	exactMidpointStackWords = 32
)

var (
	// ErrInvalidPrecision indicates a scientific precision outside [1, 34].
	ErrInvalidPrecision = errors.New("fibc: invalid scientific precision")
	// ErrInvalidTopLimbs indicates inconsistent bitlen or top limbs passed to sci61.
	ErrInvalidTopLimbs = errors.New("fibc: invalid top limbs")
)

type bf768 struct {
	mant [12]uint64
	exp  int64
}

type u128 struct {
	hi uint64
	lo uint64
}

var bf768Ten = bf768{mant: [12]uint64{11: 0xa000000000000000}, exp: 4}

var pow10U128 = [MaxSciPrecision + 1]u128{
	{hi: 0x0000000000000000, lo: 0x0000000000000001}, // 10^0
	{hi: 0x0000000000000000, lo: 0x000000000000000a}, // 10^1
	{hi: 0x0000000000000000, lo: 0x0000000000000064}, // 10^2
	{hi: 0x0000000000000000, lo: 0x00000000000003e8}, // 10^3
	{hi: 0x0000000000000000, lo: 0x0000000000002710}, // 10^4
	{hi: 0x0000000000000000, lo: 0x00000000000186a0}, // 10^5
	{hi: 0x0000000000000000, lo: 0x00000000000f4240}, // 10^6
	{hi: 0x0000000000000000, lo: 0x0000000000989680}, // 10^7
	{hi: 0x0000000000000000, lo: 0x0000000005f5e100}, // 10^8
	{hi: 0x0000000000000000, lo: 0x000000003b9aca00}, // 10^9
	{hi: 0x0000000000000000, lo: 0x00000002540be400}, // 10^10
	{hi: 0x0000000000000000, lo: 0x000000174876e800}, // 10^11
	{hi: 0x0000000000000000, lo: 0x000000e8d4a51000}, // 10^12
	{hi: 0x0000000000000000, lo: 0x000009184e72a000}, // 10^13
	{hi: 0x0000000000000000, lo: 0x00005af3107a4000}, // 10^14
	{hi: 0x0000000000000000, lo: 0x00038d7ea4c68000}, // 10^15
	{hi: 0x0000000000000000, lo: 0x002386f26fc10000}, // 10^16
	{hi: 0x0000000000000000, lo: 0x016345785d8a0000}, // 10^17
	{hi: 0x0000000000000000, lo: 0x0de0b6b3a7640000}, // 10^18
	{hi: 0x0000000000000000, lo: 0x8ac7230489e80000}, // 10^19
	{hi: 0x0000000000000005, lo: 0x6bc75e2d63100000}, // 10^20
	{hi: 0x0000000000000036, lo: 0x35c9adc5dea00000}, // 10^21
	{hi: 0x000000000000021e, lo: 0x19e0c9bab2400000}, // 10^22
	{hi: 0x000000000000152d, lo: 0x02c7e14af6800000}, // 10^23
	{hi: 0x000000000000d3c2, lo: 0x1bcecceda1000000}, // 10^24
	{hi: 0x0000000000084595, lo: 0x161401484a000000}, // 10^25
	{hi: 0x000000000052b7d2, lo: 0xdcc80cd2e4000000}, // 10^26
	{hi: 0x00000000033b2e3c, lo: 0x9fd0803ce8000000}, // 10^27
	{hi: 0x00000000204fce5e, lo: 0x3e25026110000000}, // 10^28
	{hi: 0x00000001431e0fae, lo: 0x6d7217caa0000000}, // 10^29
	{hi: 0x0000000c9f2c9cd0, lo: 0x4674edea40000000}, // 10^30
	{hi: 0x0000007e37be2022, lo: 0xc0914b2680000000}, // 10^31
	{hi: 0x000004ee2d6d415b, lo: 0x85acef8100000000}, // 10^32
	{hi: 0x0000314dc6448d93, lo: 0x38c15b0a00000000}, // 10^33
	{hi: 0x0001ed09bead87c0, lo: 0x378d8e6400000000}, // 10^34
}

// FormatScientific61 formats an unsigned integer described by its bit length and
// highest 64-bit limbs into canonical scientific notation with precision
// significant digits (IEEE 754 half-to-even, zero float64, zero math/big).
func FormatScientific61(bitlen uint64, topLimbs []uint64, exactIn bool, precision int) (string, error) {
	if precision < MinSciPrecision || precision > MaxSciPrecision {
		return "", fmt.Errorf("%w: precision %d not in [%d,%d]", ErrInvalidPrecision, precision, MinSciPrecision, MaxSciPrecision)
	}
	if bitlen > MaxBitlen {
		return "", fmt.Errorf("%w: bitlen %d exceeds max %d", ErrInvalidTopLimbs, bitlen, MaxBitlen)
	}
	if bitlen == 0 {
		if len(topLimbs) != 0 {
			return "", fmt.Errorf("%w: non-empty top limbs for bitlen 0", ErrInvalidTopLimbs)
		}
		return "0", nil
	}

	topLimbs, exactIn, totalLimbs, err := normalizeSci61Inputs(bitlen, topLimbs, exactIn)
	if err != nil {
		return "", err
	}

	lo, hi := buildInputInterval(bitlen, totalLimbs, topLimbs, exactIn)
	exp10, _ := bits.Mul64(bitlen-1, log10Of2Q64)
	lo, hi = applyInvPow10(lo, hi, exp10)

	scale := bf768FromU128(pow10U128[precision-1])
	if cmpBF768(lo, bf768Ten) >= 0 {
		lo = mulBF768Lo(lo, invPow10Lo[0])
		hi = mulBF768Hi(hi, invPow10Hi[0])
		exp10++
	} else if cmpBF768(hi, bf768Ten) >= 0 {
		return formatDecadeStraddle(lo, hi, scale, exp10, precision)
	}

	scaledLo := mulBF768Lo(lo, scale)
	scaledHi := mulBF768Hi(hi, scale)
	skippedLimbs := totalLimbs - uint64(len(topLimbs))

	rounded, err := resolveRoundedMantissa(scaledLo, scaledHi, topLimbs, skippedLimbs, exp10, exactIn, precision)
	if err != nil {
		return "", err
	}
	if rounded == pow10U128[precision] {
		rounded = pow10U128[precision-1]
		exp10++
	}
	return formatSciString(rounded, exp10, precision), nil
}

func normalizeSci61Inputs(bitlen uint64, topLimbs []uint64, exactIn bool) (normTop []uint64, normExact bool, totalLimbs uint64, err error) {
	totalLimbs = LimbsCount(bitlen)
	if len(topLimbs) == 0 || uint64(len(topLimbs)) > totalLimbs {
		return nil, false, 0, fmt.Errorf("%w: top limbs length %d invalid for total limbs %d", ErrInvalidTopLimbs, len(topLimbs), totalLimbs)
	}
	if len(topLimbs) > BoundaryLimbWindow {
		dropped := topLimbs[:len(topLimbs)-BoundaryLimbWindow]
		if anyNonZero(dropped) {
			exactIn = false
		}
		topLimbs = topLimbs[len(topLimbs)-BoundaryLimbWindow:]
	}
	expectedTopBits := bitlen - 64*(totalLimbs-1)
	if uint64(bits.Len64(topLimbs[len(topLimbs)-1])&0x7f) != expectedTopBits {
		return nil, false, 0, fmt.Errorf("%w: top limb bit length mismatch", ErrInvalidTopLimbs)
	}
	return topLimbs, exactIn, totalLimbs, nil
}

func formatDecadeStraddle(lo, hi, scale bf768, exp10 uint64, precision int) (string, error) {
	rLo := roundBF768ToU128(mulBF768Lo(lo, scale))
	hiNext := mulBF768Hi(hi, invPow10Hi[0])
	rHiNext := roundBF768ToU128(mulBF768Hi(hiNext, scale))
	if rLo == pow10U128[precision] && rHiNext == pow10U128[precision-1] {
		return formatSciString(pow10U128[precision-1], exp10+1, precision), nil
	}
	return "", fmt.Errorf("%w: insufficient top limbs across decade boundary for precision %d", ErrInvalidTopLimbs, precision)
}

func resolveRoundedMantissa(scaledLo, scaledHi bf768, topLimbs []uint64, skippedLimbs, exp10 uint64, exactIn bool, precision int) (u128, error) {
	rLo := roundBF768ToU128(scaledLo)
	rHi := roundBF768ToU128(scaledHi)
	if rLo == rHi {
		return rLo, nil
	}
	if precision < MinSciPrecision {
		return u128{}, fmt.Errorf("%w: precision %d", ErrInvalidPrecision, precision)
	}
	diff := subU128(rHi, rLo)
	precMinus1 := uint64(precision - 1)
	if diff.hi != 0 || diff.lo > 1 || exp10 < precMinus1 {
		return u128{}, fmt.Errorf("%w: insufficient top limbs for precision %d", ErrInvalidTopLimbs, precision)
	}
	shift10 := exp10 - precMinus1
	if shift10 > maxExactMidpointShift10 {
		if !exactIn && exp10 > 0 && cmpBF768ToHalfInt(scaledLo, rLo) >= 0 {
			return rHi, nil
		}
		return u128{}, fmt.Errorf("%w: interval straddles midpoint for precision %d", ErrInvalidTopLimbs, precision)
	}
	return resolveExactMidpointInterval(rLo, rHi, topLimbs, skippedLimbs, shift10, exactIn, precision)
}

func resolveExactMidpointInterval(rLo, rHi u128, topLimbs []uint64, skippedLimbs, shift10 uint64, exactIn bool, precision int) (u128, error) {
	if skippedLimbs+uint64(len(topLimbs))+1 > exactMidpointStackWords {
		return u128{}, fmt.Errorf("%w: midpoint check exceeds stack bound for precision %d", ErrInvalidTopLimbs, precision)
	}
	cmpLo := compareExactMidpoint(topLimbs, skippedLimbs, rLo, shift10, false)
	if exactIn {
		if cmpLo < 0 {
			return rLo, nil
		}
		if cmpLo > 0 {
			return rHi, nil
		}
		if rLo.lo&1 == 0 {
			return rLo, nil
		}
		return rHi, nil
	}
	if cmpLo >= 0 {
		return rHi, nil
	}
	if skippedLimbs > 0 {
		cmpHi := compareExactMidpoint(topLimbs, skippedLimbs, rLo, shift10, true)
		if cmpHi < 0 || (cmpHi == 0 && rLo.lo&1 == 0) {
			return rLo, nil
		}
	}
	return u128{}, fmt.Errorf("%w: interval straddles rounding midpoint for precision %d", ErrInvalidTopLimbs, precision)
}

func cmpBF768ToHalfInt(x bf768, m u128) int {
	twoMPlus1 := u128{
		hi: (m.hi << 1) | (m.lo >> 63),
		lo: (m.lo << 1) | 1,
	}
	halfInt := bf768FromU128(twoMPlus1)
	halfInt.exp--
	return cmpBF768(x, halfInt)
}

func compareExactMidpoint(topLimbs []uint64, skippedLimbs uint64, m u128, shift10 uint64, addMaxSkipped bool) int {
	lhs, lhsLen := buildScaledCandidate2X(topLimbs, skippedLimbs, addMaxSkipped)
	rhs, rhsLen := buildMidpointRHS(m, shift10)
	return cmpLimbSlices(lhs[:lhsLen], rhs[:rhsLen])
}

func buildScaledCandidate2X(topLimbs []uint64, skippedLimbs uint64, addMaxSkipped bool) (out [exactMidpointStackWords]uint64, n int) {
	skip := int(skippedLimbs & 0x3f)
	var carry uint64
	if addMaxSkipped && skip > 0 {
		out[0] = ^uint64(1)
		for i := 1; i < skip; i++ {
			out[i] = ^uint64(0)
		}
		carry = 1
	}
	for i, w := range topLimbs {
		out[skip+i] = (w << 1) | carry
		carry = w >> 63
	}
	n = skip + len(topLimbs)
	if carry != 0 {
		out[n] = carry
		n++
	}
	for n > 0 && out[n-1] == 0 {
		n--
	}
	return out, n
}

func buildMidpointRHS(m u128, shift10 uint64) (out [exactMidpointStackWords]uint64, n int) {
	out[0] = (m.lo << 1) | 1
	n = 1
	if hi := (m.hi << 1) | (m.lo >> 63); hi != 0 {
		out[1] = hi
		n = 2
	}
	for rem := shift10; rem > 0; {
		step := min(rem, 18)
		mult := pow10U128[step].lo
		var mulCarry uint64
		for i := range n {
			hi, lo := bits.Mul64(out[i], mult)
			sum, c := bits.Add64(lo, mulCarry, 0)
			out[i] = sum
			mulCarry = hi + c
		}
		if mulCarry != 0 {
			out[n] = mulCarry
			n++
		}
		rem -= step
	}
	for n > 0 && out[n-1] == 0 {
		n--
	}
	return out, n
}

func cmpLimbSlices(a, b []uint64) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	for i := len(a) - 1; i >= 0; i-- {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func buildInputInterval(bitlen, totalLimbs uint64, topLimbs []uint64, exactIn bool) (outLo, outHi bf768) {
	topBits := (bitlen - 64*(totalLimbs-1)) & 0x7f
	lz := uint(64-topBits) & 0x3f

	var lo bf768
	lo.exp = boundedBitlenInt64(bitlen)
	n := len(topLimbs)
	for j := range n {
		cur := topLimbs[n-1-j]
		if lz == 0 {
			lo.mant[11-j] = cur
			continue
		}
		var next uint64
		if n-2-j >= 0 {
			next = topLimbs[n-2-j]
		}
		lo.mant[11-j] = (cur << lz) | (next >> (64 - lz))
	}

	if exactIn {
		return lo, lo
	}

	skipped := totalLimbs - uint64(n)
	bitsInTop := bitlen - 64*skipped
	shift := 768 - int(bitsInTop&0x3ff)
	hi := lo
	if skipped > 0 && bitlen <= 768 {
		setBitRange(&hi.mant, 768-int(bitlen&0x3ff), shift)
		return lo, hi
	}
	return lo, addBitBF768(hi, shift)
}

func boundedBitlenInt64(bitlen uint64) int64 {
	if bitlen > MaxBitlen {
		return int64(MaxBitlen)
	}
	return int64(bitlen)
}

func setBitRange(mant *[12]uint64, lowBit, highBitExcl int) {
	for b := lowBit; b < highBitExcl; b++ {
		mant[b/64] |= uint64(1) << (uint(b) & 0x3f)
	}
}

func addBitBF768(x bf768, bitPos int) bf768 {
	word := bitPos / 64
	add := uint64(1) << (uint(bitPos) & 0x3f)
	var carry uint64
	x.mant[word], carry = bits.Add64(x.mant[word], add, 0)
	for i := word + 1; i < 12 && carry != 0; i++ {
		x.mant[i], carry = bits.Add64(x.mant[i], 0, carry)
	}
	if carry != 0 {
		x.mant = [12]uint64{11: 1 << 63}
		x.exp++
	}
	return x
}

func applyInvPow10(lo, hi bf768, e10 uint64) (outLo, outHi bf768) {
	for level := 0; e10 != 0; level++ {
		if e10&1 != 0 {
			lo = mulBF768Lo(lo, invPow10Lo[level])
			hi = mulBF768Hi(hi, invPow10Hi[level])
		}
		e10 >>= 1
	}
	return lo, hi
}

func bf768FromU128(v u128) bf768 {
	var out bf768
	if v.hi != 0 {
		lz := uint(bits.LeadingZeros64(v.hi)) & 0x3f
		out.exp = int64(128 - lz)
		if lz == 0 {
			out.mant[11] = v.hi
			out.mant[10] = v.lo
		} else {
			out.mant[11] = (v.hi << lz) | (v.lo >> (64 - lz))
			out.mant[10] = v.lo << lz
		}
		return out
	}
	lz := uint(bits.LeadingZeros64(v.lo)) & 0x3f
	out.exp = int64(64 - lz)
	out.mant[11] = v.lo << lz
	return out
}

func cmpBF768(a, b bf768) int {
	if a.exp < b.exp {
		return -1
	}
	if a.exp > b.exp {
		return 1
	}
	for i := 11; i >= 0; i-- {
		if a.mant[i] < b.mant[i] {
			return -1
		}
		if a.mant[i] > b.mant[i] {
			return 1
		}
	}
	return 0
}

func mulBF768Lo(a, b bf768) bf768 { return mulBF768(a, b, false) }
func mulBF768Hi(a, b bf768) bf768 { return mulBF768(a, b, true) }

func mulBF768(a, b bf768, roundUp bool) bf768 {
	var prod [24]uint64
	for i := range 12 {
		ai := a.mant[i]
		var carry uint64
		for j := range 12 {
			hi, lo := bits.Mul64(ai, b.mant[j])
			s1, c1 := bits.Add64(prod[i+j], lo, 0)
			s2, c2 := bits.Add64(s1, carry, 0)
			prod[i+j] = s2
			carry = hi + c1 + c2
		}
		prod[i+12] = carry
	}

	var (
		out    bf768
		hasLow bool
	)
	if prod[23]>>63 != 0 {
		out.exp = a.exp + b.exp
		copy(out.mant[:], prod[12:24])
		hasLow = anyNonZero(prod[:12])
	} else {
		out.exp = a.exp + b.exp - 1
		for i := range 12 {
			out.mant[i] = (prod[12+i] << 1) | (prod[11+i] >> 63)
		}
		hasLow = (prod[11]&((uint64(1)<<63)-1)) != 0 || anyNonZero(prod[:11])
	}

	if roundUp && hasLow {
		return addBitBF768(out, 0)
	}
	return out
}

func roundBF768ToU128(x bf768) u128 {
	if x.exp <= 0 {
		if x.exp == 0 && (x.mant[11] > (1<<63) || anyNonZero(x.mant[:11])) {
			return u128{lo: 1}
		}
		return u128{}
	}

	shift := 768 - int(x.exp&0x3ff)
	wordIdx := shift / 64
	bitIdx := uint(shift) & 0x3f

	var intPart u128
	switch {
	case wordIdx == 11:
		intPart.lo = x.mant[11] >> bitIdx
	case bitIdx == 0:
		intPart.hi = x.mant[11]
		intPart.lo = x.mant[10]
	default:
		intPart.hi = x.mant[11] >> bitIdx
		intPart.lo = (x.mant[11] << (64 - bitIdx)) | (x.mant[10] >> bitIdx)
	}

	hbPos := shift - 1
	hbWord := hbPos / 64
	hbBit := uint(hbPos) & 0x3f
	halfBit := (x.mant[hbWord] >> hbBit) & 1
	sticky := (x.mant[hbWord]&((uint64(1)<<hbBit)-1)) != 0 || anyNonZero(x.mant[:hbWord])

	if halfBit == 1 && (sticky || (intPart.lo&1) == 1) {
		return addU128One(intPart)
	}
	return intPart
}

func addU128One(v u128) u128 {
	lo, c := bits.Add64(v.lo, 1, 0)
	return u128{hi: v.hi + c, lo: lo}
}

func subU128(a, b u128) u128 {
	lo, borrow := bits.Sub64(a.lo, b.lo, 0)
	hi, _ := bits.Sub64(a.hi, b.hi, borrow)
	return u128{hi: hi, lo: lo}
}

func anyNonZero(xs []uint64) bool {
	for _, v := range xs {
		if v != 0 {
			return true
		}
	}
	return false
}

func formatSciString(rounded u128, exp10 uint64, precision int) string {
	hi18, lo18 := bits.Div64(rounded.hi, rounded.lo, tenPow18)
	var digits string
	if hi18 == 0 {
		digits = strconv.FormatUint(lo18, 10)
	} else {
		loStr := strconv.FormatUint(lo18, 10)
		var db strings.Builder
		db.Grow(precision)
		db.WriteString(strconv.FormatUint(hi18, 10))
		for range 18 - len(loStr) {
			db.WriteByte('0')
		}
		db.WriteString(loStr)
		digits = db.String()
	}

	var b strings.Builder
	b.Grow(precision + 24)
	b.WriteByte(digits[0])
	if precision > 1 {
		b.WriteByte('.')
		b.WriteString(digits[1:])
	}
	b.WriteString("e+")
	if exp10 < 10 {
		b.WriteByte('0')
	}
	b.WriteString(strconv.FormatUint(exp10, 10))
	return b.String()
}

// invPow10Lo holds directed 768-bit lower bounds of 10^(-2^j) for j in [0, 60].
var invPow10Lo = [Sci61Levels]bf768{
	{mant: [12]uint64{0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc}, exp: -3},
	{mant: [12]uint64{0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a, 0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a, 0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a}, exp: -6},
	{mant: [12]uint64{0x81d7dbf487fcb923, 0x4c985f06f6944673, 0x36113404ea4a8c15, 0x71758e219652bd3c, 0x31f8a0902de00d1b, 0xaacd9e83e425aee6, 0x0f27bb2fec56d5cf, 0x923a29c779a6b50b, 0x67381d7dbf487fcb, 0xc154c985f06f6944, 0xd3c36113404ea4a8, 0xd1b71758e219652b}, exp: -13},
	{mant: [12]uint64{0x50901058e8a46eb4, 0xa79ab92956e66baf, 0xf289cac489dd3900, 0xb5d437d025f2addc, 0x94406951a83e4d17, 0x55091bdd8125039a, 0x8dd947039f9cbde6, 0x5705755fd37a3b04, 0x7068f3b46d2f8350, 0x3d4d3d758161697c, 0xfdc20d2b36ba7c3d, 0xabcc77118461cefc}, exp: -26},
	{mant: [12]uint64{0xba291c248474ad16, 0xde4236e8be229fa6, 0x04093289cd450e52, 0x56f524448ae28440, 0x9c549671fcf03cb3, 0xb82b4f8baffdb8f6, 0x858294ca267ae62d, 0xd6e012cf7fa7cf42, 0x23ccd3484db670aa, 0xbf716c1add27f085, 0x4c2ebe687989a9b3, 0xe69594bec44de15b}, exp: -53},
	{mant: [12]uint64{0x4ae22624eed89eac, 0xdbab57f7be604814, 0xab3728ce177e120f, 0xf7c25fc97727ac4e, 0xd94d6dd8a0d48efc, 0xd185e627c28efd14, 0x3c7ede8038a3b843, 0x56760892162196af, 0x59e338e387ad8e28, 0x0b5b1aa028ccd99e, 0x67de18eda5814af2, 0xcfb11ead453994ba}, exp: -106},
	{mant: [12]uint64{0x34f056f119b7ccc7, 0xed90e0ac3c51e6c5, 0x0e64ecddac3e5db4, 0x952506ec10215c1f, 0x20a045fea510b02a, 0xeeb11beaf4823361, 0xe4926e2d6669a035, 0x6f203147025d1129, 0x0e128b5d938cfb3f, 0x2a1fee40d90aab31, 0x3f2398d747b36224, 0xa87fea27a539e9a5}, exp: -212},
	{mant: [12]uint64{0xe64e338fbe3efb85, 0xaa32e712a86433de, 0xb55b1c645bbecab3, 0x0390e18dd2e30f0b, 0x484db2c791d9d77a, 0x30eacfefed54ddeb, 0xee49e1c12e611caa, 0xf2f3a45f9009f3c9, 0x4ed775fc49f27952, 0xe26ca6063461fffa, 0xac7cb3f6d05ddbde, 0xddd0467c64bce4a0}, exp: -425},
	{mant: [12]uint64{0x1e2d5fed8c3744fb, 0x5f6ac417402b20c6, 0x231bb409bd2f7b29, 0x4e21885de07dff83, 0x46e7e44227c7792a, 0x996c8440ac86a8a5, 0x55f3dff45e1bdf17, 0x7a730e52e6e74360, 0x9b03537708b1648f, 0xa23e2ed27766e8cc, 0xfa911155fefb5308, 0xc0314325637a1939}, exp: -850},
	{mant: [12]uint64{0x5143d3ba9eb1af78, 0x3018e3ee7319560b, 0x0e42132539a47d37, 0x0c1ec3eb3e8e0a80, 0xe83184600e906d64, 0x47d7c1375d35bafb, 0xe0e47572dfadea99, 0xfefde89b01e51068, 0xd4c94a9da0693e0c, 0xe7317d62209b6a93, 0x7132d332e3f204d4, 0x9049ee32db23d21c}, exp: -1700},
	{mant: [12]uint64{0xca5c14669be6d311, 0xf7cb29560ffa753e, 0x790c0220e8f0ea8a, 0xf904a16e256d8390, 0x64822d873d4584f7, 0x791d963cf9e43fbc, 0x62702807d10d8cfa, 0x5191a70f9e339aa9, 0xc0eaff3755a2ddcd, 0xf53e94d1b2357c32, 0x87a601586bd3f698, 0xa2a682a5da57c0bd}, exp: -3401},
	{mant: [12]uint64{0x8ee6a01d1b5f928a, 0xa00847a857e4aca5, 0x3b2d324c69a75d44, 0xf05788d4fd98d935, 0x9c8c0d9077ecce4d, 0x2cba0316ecf72da5, 0x0583c8fe05b57dc3, 0xddddc0dfbb0d6f2c, 0x71aad59046c74249, 0x8263ca5cbc774bd9, 0x492512d4f2ead2cb, 0xceae534f34362de4}, exp: -6803},
	{mant: [12]uint64{0x1605890879e0f480, 0x2ced8c027d6d7749, 0xbc5f7fd87ac90add, 0x9a57c17fb08da860, 0xf22c3f4705668d3e, 0xb1e18621d364461a, 0x9834265791e1cf28, 0x04e663ac16d51215, 0x5e2d7403972f6f2b, 0x20305d0244e091ba, 0x2de38123a1c3cffc, 0xa6dd04c8d2ce9fde}, exp: -13606},
	{mant: [12]uint64{0x1aa3e35decf66558, 0xeeebc7a0ca08b3d2, 0xeddff5c3600498db, 0xee8cf7290ce77a0c, 0xfd7b1c7700eddd40, 0xdc43411943b307d5, 0x4628bee7c8b0d71a, 0x354824302cb9572c, 0x6e7ad89a55416d56, 0xeef183849aee88f7, 0x5d1d4fd85b05f4c2, 0xd986c20b686da869}, exp: -27213},
	{mant: [12]uint64{0x69de4d9f4d1347e6, 0x5ffc377c2dd5735e, 0x02e314479a9d1b52, 0x0703e028bb4d7845, 0xbb9e5f8ec9886ef0, 0xffe9c27e143dc2a9, 0x1876005af6efa18b, 0x1a29f86c2138b9fd, 0xed3491e867b318b7, 0x538a30f4bfe56662, 0x456e9e094283bb25, 0xb8d5bbe70e108517}, exp: -54426},
	{mant: [12]uint64{0x2fcb8e9de03f02b8, 0xaa173774648268a8, 0x3a1ebe90abcd9538, 0x832cf07567d339d4, 0x6ad0b829e2c1238e, 0xb64206fe2d649b78, 0x197a57c855637174, 0x74a104cf5e82cd5b, 0xd31f7cb6ffc3e1d3, 0xd2b17e716f5893a0, 0x718e8c4ea73abf7c, 0x8573f08e5ca085e5}, exp: -108852},
	{mant: [12]uint64{0xe33fa8b186966ac4, 0xa8f53cd13d9e116a, 0x67c01003531aa40a, 0xc2063b0ebd412f05, 0x4b96bed6302e70b4, 0x5d8179ee450f3086, 0x1509a10228680295, 0xcaac64f8d86be15a, 0x0947fbefe1b7e2e9, 0x99f6b65165d787bf, 0x2591506b30320e73, 0x8b2358ebdc628061}, exp: -217705},
	{mant: [12]uint64{0x758eba53c22ede3e, 0x44d55f830a398cc9, 0x663d0c8fbb3343af, 0x93d7eb61a9bdf612, 0x19fba1dfefcc545c, 0x3219388138d6228f, 0x2090f8357dc75bc3, 0x6c03ed24bfa41e54, 0xfec838f9b5d01eac, 0xfb30d3b4168e9301, 0x586003998e195e6d, 0x973ecee321687655}, exp: -435411},
	{mant: [12]uint64{0x9ad84a59515c2afd, 0xa2ff6a5fd929471c, 0x68cf27fc33dff257, 0xf54bbb4f65fe5ced, 0x6c81d64a73ddb6d3, 0x6c131d936cdca200, 0x3d261d335adec36e, 0xbdc54d6b86351fd6, 0xee9191606531f7d5, 0x4b17aa38482448ca, 0xc34ec2f101cf3b1e, 0xb2b64ef19d3f7af4}, exp: -870823},
	{mant: [12]uint64{0xe766f0337677107c, 0x66f7b1624a3cb290, 0x3c84d0cf7c85e4a5, 0xf7a0053213a0fe96, 0x33863168eabec522, 0x78b4d5bcb998065f, 0x49060d93847ca8b3, 0x1bcd350a0533757b, 0xa6559d3232f33a4d, 0xc6f9d80bb630b0f5, 0xa9519efc0abb2f92, 0xf9840f38ad1ffa36}, exp: -1741647},
	{mant: [12]uint64{0xcd4b13fc33767b7c, 0x652b5e69c8f7a851, 0xe402e85ad8bca996, 0xb00bd9b2571b5616, 0x108ee75133467f7e, 0x890d9ff6b5e4a9ae, 0xbdbc5d0932326ed8, 0x2cabe219b421307d, 0xecac054fb6919961, 0xa8630850b3e120a3, 0x50237f6053c66c1f, 0xf33229bbf4226e8e}, exp: -3483294},
	{mant: [12]uint64{0x208a1fff767fb153, 0xdc0efbd96f5fef67, 0x7fd0f0e55d91c7cc, 0xd9d3095330f00e5f, 0xebcbfbf06736315d, 0x0aef8cad038138f9, 0x94c965ac8eaae3c7, 0x2069391c2fe8b64d, 0xf9716db3aa167f96, 0x3fc4acdcfcdff49b, 0xf64372a3e9a3ec8f, 0xe708450f25b27986}, exp: -6966588},
	{mant: [12]uint64{0xb1b0b15e7e7f39bf, 0x8a6befdca0ddca78, 0x8d146fe938295d74, 0x2914f37a66b30f0f, 0x4f5bbfe970ab06ac, 0xa3b527dcef21ef55, 0xcba67b06db7ef117, 0x6ae3227f422decc1, 0x8fef4a4e92797fc0, 0x581ed04f436faed8, 0xced72f3a6e270b32, 0xd07fece5b99b9db0}, exp: -13933176},
	{mant: [12]uint64{0x57e42c71aec4c8c4, 0x8b41b4d35578f8bf, 0x1bc85226fc602726, 0x34ff8aae8356271e, 0xde59e2473c6bafb8, 0x2883cc92bd99caa6, 0x65a9adc4b5997bc7, 0x031d84abe93601e0, 0xfdd93864ed0ff5cd, 0x9c87cd6a054df827, 0x47434a707b36c936, 0xa9d020e234c36502}, exp: -27866352},
	{mant: [12]uint64{0x9470fab3f4d2b854, 0x08286b8e32cdebed, 0xd2d5431607aaea0d, 0x0fcff2f5545df32b, 0x0f454f47d6872623, 0xa3d8719a90c8a1c0, 0x3fadf2ec1033edb3, 0xdf524c73fba6c61f, 0xb56952aa2eabca3d, 0x6af9b938d7657503, 0x65d30b482a519e33, 0xe148e9403af21be6}, exp: -55732705},
	{mant: [12]uint64{0xad8f74a842e834c9, 0xe6820b2ee7823cda, 0x702d8fe779842f4b, 0x712f25a8dcf7eb74, 0x00e40cbe77a6be66, 0x14ea5d3c3dbdc811, 0x7648075c735dae1a, 0xc4da26d7bad66e8f, 0xc33c22e59a8e6eef, 0xc57687f85d2f8ba3, 0xee0032b56fd0d410, 0xc6413ec6f044b8a4}, exp: -111465410},
	{mant: [12]uint64{0xbee3f34c8fc57d27, 0x639410d992afd6ba, 0xcd9fd8a25da88352, 0x001ad7a0b468f2f6, 0x649886e7d08769da, 0xde9a1f300ed6f194, 0x4f520c84dffd7b99, 0xb2d4fdbe908e8223, 0xc678f5942a77f1bb, 0xf82ce6290efe214e, 0xb927999a85047278, 0x9988fdbcac15477e}, exp: -222930820},
	{mant: [12]uint64{0xe52d0b047c1990f2, 0xd1ae6e975f7ae632, 0x4bfe38b647399d42, 0xce7283d01eba21dc, 0xc77951d7c264bd06, 0xac85e875571eec71, 0x68a675b3992e358f, 0x858c4560b65cbccb, 0xb33ba591b74fb61f, 0xf0531f32363d806e, 0x64684b3a6d019783, 0xb82a1134334d7a81}, exp: -445861641},
	{mant: [12]uint64{0xc9a589f885177fdf, 0xde26de1d5650c531, 0xf577e6082ce8b3d2, 0x0da0c57da9f3add7, 0xad630cd80a4e4b46, 0xf259704da4f2a0dc, 0xd31ae12af1e85499, 0x9ea89e16c3d386c3, 0x5e34625e3e6b214f, 0x284cc701083cc9bc, 0x5ed1c885cab1ea5a, 0x847c7fa4b0082efb}, exp: -891723282},
	{mant: [12]uint64{0xd9eb5085474890e0, 0xa3750fce33685f55, 0xbf4fdd91a421bd69, 0x52b47e5daee27d6e, 0x8b1e089876b66749, 0x20eac8cee2bc7227, 0x829f942dc107a869, 0x79115b52ecfcbf14, 0x3ef259a0f94c0325, 0x61fe85a5efaf4abc, 0xbee21a0cee2e5c96, 0x8921405b796f91f5}, exp: -1783446565},
	{mant: [12]uint64{0xaf802c1bafdfb052, 0x02bddc1587eddfa5, 0xf6036fd0b4cc96fb, 0x4bdeb19623c6c565, 0xcd64b26dd8da01fd, 0xfd4f42f813aeb705, 0xeb543cce64a77a01, 0x0c275267917cc954, 0x855903ab3fc0affa, 0x67c7f67619951275, 0xff2105db099b2c56, 0x92e936671f792cc7}, exp: -3566893131},
	{mant: [12]uint64{0x2e0eb110ea462103, 0x2e265508e621c1fa, 0xab525d2a433f322e, 0x0c6a7c72e89d6a85, 0x51d205f4fd67b80e, 0x6c3841d7f5525f5c, 0x3524df672bc8485e, 0xb1f33faf5b08e4d5, 0xb7a2c4e58fc650a9, 0x1075fb3a682ba22b, 0x32aa1f1f0ecc43da, 0xa89dad03665a58f2}, exp: -7133786263},
	{mant: [12]uint64{0xf5fb8777bcd8ea15, 0x3152504a1607b4fd, 0xeca78ef2e0b2a7e6, 0xe1375443ca985086, 0x2195910cdcf6de31, 0xb925105fd90d90f6, 0x3b58c37dc05d945d, 0xbc2308718fdaefe5, 0xf7062a90048ccb3c, 0x8c833f34098b48d8, 0x4da5f4db6e47196e, 0xde1ea86442df6fe1}, exp: -14267572527},
	{mant: [12]uint64{0x901ce73438638e62, 0x1bcc35d805931129, 0x21a2b3fc0f19a96b, 0x5df8ea6ba42d4165, 0x96974dffb00a4de1, 0xbcc944c49c6cb3e0, 0xbfb35405c670202b, 0x070f3af0370cd13d, 0x137872c2ae283528, 0x654c446177b87ad8, 0x8e591e34b92c75f2, 0xc0b92fb9ca3ef172}, exp: -28535145054},
	{mant: [12]uint64{0x6932f9747451a784, 0x8ba252a4eeb714f9, 0x3b29c5b51ec483e1, 0xd7e7eb868acf2a66, 0xde8a001146f1d226, 0x72b80cb7ba543634, 0x925601f7396f71a2, 0x0b744646045366b6, 0x46a04c68837c2915, 0xbd034c243e61b536, 0xd87fd675d3b5d17c, 0x91164d8cb2ca783d}, exp: -57070290108},
	{mant: [12]uint64{0x7a4cf631df1e5100, 0xe4a2cab2892726b3, 0x9eb48f8ea7add6e0, 0xde3e1a29a6883982, 0xf38344829a3d4a7f, 0x3e9fbbfe89e1dd12, 0x49869208a755d21b, 0xf2c1c347acbec895, 0xc8b3084cfee7ccaa, 0x8fbbf3272dc06e21, 0x2111dc48081e8d5a, 0xa4748b959c6c0fc9}, exp: -114140580217},
	{mant: [12]uint64{0xb08c10fa862390e9, 0x44e0def5a583a18d, 0x898ad2a1db50d154, 0x60bd5e26e7c40217, 0x2984cd47aebab54a, 0xa4a9478109ce988f, 0xd2f443e33d5e03d2, 0x3491ff4d9e8e8938, 0x5294ab7c2dc3a973, 0xe834030f0496bafa, 0x9e4f0aa0855401ca, 0xd34b0fccf8380ae9}, exp: -228281160435},
	{mant: [12]uint64{0xd48a27675ae9aab7, 0x20dff5c0a3d98741, 0x2aa5cfa832e1b08b, 0x003d7eec0d272b34, 0xfb06f10dfa2cabde, 0xaffb37917883060d, 0xbb7833759f0d69b9, 0xcfaca78805591d9f, 0x6bc39569e65ed391, 0x40eb1279996e3051, 0x9b1e741fd073d65d, 0xae64d20e243f7c06}, exp: -456562320870},
	{mant: [12]uint64{0xb069d6d049e517e7, 0x2499966568100fe9, 0x11d63cb4224816e2, 0x61055aa9c35d337c, 0x1530a74d87c58be7, 0x72351b688f1ff2cd, 0x2db7e35e30c8f253, 0xfe991a729fa36c47, 0xafbdaed44709288c, 0xa75414e456cb3514, 0x0729cefa12110eec, 0xed9a6a80015ba4e4}, exp: -913124641741},
	{mant: [12]uint64{0x4ac21043d65b2df7, 0xf8828265bd7879ba, 0x24e893a982cb380c, 0x3d28649f72f0fa10, 0xaf72f8155c3b9514, 0xbbb15131f7622bf6, 0xb687848a4e92beb0, 0x32e31c57996e2762, 0x209089c6a5008244, 0xc1bf460b004c347c, 0xd7cf99963fe7c2d1, 0xdc87465550d392b1}, exp: -1826249283482},
	{mant: [12]uint64{0x9d9c6ab8f6ba2f01, 0x82d3e2f4711ec9a3, 0x09c8b88c7e35b8a8, 0x6b8c088e1f88f31a, 0xd63bb79e0f246cda, 0x820ad910ef6412fd, 0x3b5d761e54ab969f, 0x1325985bee6f5236, 0x5bf88d88aaf94b90, 0x307b7e291f76f8c8, 0xdcbc03975e42bbeb, 0xbdf8c85de439a7e8}, exp: -3652498566964},
	{mant: [12]uint64{0x6eb3bf85db70b487, 0xbf85c6648b462fdb, 0x85592a073f4ee50c, 0x420f554baef89eda, 0xe78196a07cd6ff4d, 0xecd99070666b4e32, 0xc40a95c5bd7edbf2, 0xb83df6070199a36f, 0x2c8cffbf5a2f5fc5, 0x7878d4394e979adb, 0xdccfe1bd99af1ff5, 0x8cf9499f75ba28ac}, exp: -7304997133928},
	{mant: [12]uint64{0xdc419ec342ed93c6, 0xf6b16088e1bfbbc3, 0xbbf55aa953413816, 0xcf79002b25c9e6e8, 0x9b3bb8fa36fdd026, 0x45da1acd87cf5b0c, 0xddfe369ec38abec1, 0xf47491395c35259a, 0x59282af20409154e, 0x62c44c2db5091026, 0xa0bb7104fec4d1e2, 0x9b43368d6c45ea2f}, exp: -14609994267857},
	{mant: [12]uint64{0x860b12b921758d25, 0x8acadf25a335d156, 0x94acad8c3abfedd0, 0xeddbf0ba889fa12c, 0x2f3c602ec06597b4, 0x604dad63eb625c17, 0xb576f33dbda9d011, 0x4b93eedd430c0744, 0x697a8e6dcfb67b68, 0xcaedf6a9cd04bb6a, 0x66587bdf359c6687, 0xbc54eb69b5869bf8}, exp: -29219988535715},
	{mant: [12]uint64{0x23172da2dbf4cd4f, 0xb73a723056293167, 0x794ac3a8623b0075, 0x70b22bd46d2a544a, 0x89414e3c8112ef46, 0x5d2f6d35527a5b3a, 0xca4893f5dc032db8, 0x5418a4d9755505e6, 0x416f91885c24715e, 0xc38a4dce8107582d, 0xbcd2bd0071054f82, 0x8a8cd5ee98781456}, exp: -58439977071430},
	{mant: [12]uint64{0x939607981b81491f, 0xd64a0113af5a3a45, 0x3d71f5224e989470, 0xea6cc22a73ba015e, 0x8c6f2c9051a637d5, 0x34125ab911ed45e2, 0x3f92e95045329561, 0x932a2df6b660489c, 0x22bc1d5d2525a54e, 0xf617e03aa94f453e, 0xdcbd647617b0e2a5, 0x95f8483fd83e42b6}, exp: -116879954142861},
	{mant: [12]uint64{0x6d4195ca8228530f, 0x0385b7a97821d4cc, 0xd2af6d558f0a589f, 0xe8482ecab75bc98e, 0xf75bb4854168f8af, 0x9a64830f73757792, 0x459523b52c15998a, 0x6cdf468e3c8c8365, 0x5da8db27d3a89954, 0x5e5a8ce4f65cf5ac, 0x9429ef908121ff67, 0xafb5e9ccc39ed7b2}, exp: -233759908285723},
	{mant: [12]uint64{0x9daf4c35b3405b53, 0x42843b78ba386ecb, 0x14a21c0a6f1420cd, 0xa76996304f30a3c8, 0x7118ef4ef17ac80f, 0x499007ae346b4a44, 0x1d2c060445e78143, 0x960fabd0fee0db3f, 0x904ac23d5d9d612d, 0xafa803e52d8ba476, 0x50ba1c9b9f644d95, 0xf1346dd4c90c52c5}, exp: -467519816571447},
	{mant: [12]uint64{0x5a573a6081b8bd27, 0xa9a9f3c6a706c561, 0xbc2d466b0e1438e6, 0x10f0ec5f6a590bef, 0x2350a1d59011f806, 0xfc4e16c0c80f92c0, 0xf65913aa56d79fb4, 0x72567b41b2a027fe, 0x423bcc8540d7f1ae, 0x62d6b121d5595b3b, 0x3af0ad9687f6547a, 0xe343c1877019c4eb}, exp: -935039633142894},
	{mant: [12]uint64{0xf4403218990578b3, 0x9417dc617af65eef, 0xeb0bd9a6731f0f22, 0x20b8af73a0562d2e, 0x1407004c2ca7b69a, 0x106e38e6dfd6338c, 0x0f4893253a5553c2, 0xa22ef77637ddbcff, 0x6647e66693e9c87d, 0x802358233922fb53, 0x84d69bb0c27b37d1, 0xc9c13b250fffdf64}, exp: -1870079266285788},
	{mant: [12]uint64{0xb13483ee9d763091, 0x776bd19d39f7ebba, 0xcfc18394d2b3b7f6, 0x6b302bc7e6ca65db, 0xc4582d605e4c0ee3, 0x63ad1c7b2258d9d3, 0x128a6f26f3520dfa, 0x26e0fb7fa6204586, 0x858478ca1c13b017, 0xf936e4b6d8548cb2, 0x40183048387946dc, 0x9f0100ba6eac0758}, exp: -3740158532571576},
	{mant: [12]uint64{0xd4de3237a458506e, 0xca76d5f795f5fdde, 0x1ab4f3f573d88d01, 0xd327640b5e551a1f, 0x809a29be09164014, 0xd5e57878d332e161, 0x0cb74b72efc49318, 0x051c591516ea578e, 0x2a81a6d35412632d, 0x00d8ed55aa50a16e, 0x604304a1df7c37af, 0xc5847dd12dde2c79}, exp: -7480317065143153},
	{mant: [12]uint64{0xeb83cfb4253bac4e, 0x4dd3f6cae397204a, 0xb9b0ddcd37b91104, 0x60e845e28313f337, 0x3633817ecebc23fb, 0x32e8c5359d6af3c7, 0x87ab090efe9d847c, 0x936ee09e7e94dfad, 0x1ec060f3efa1c701, 0x1970316eb7410b51, 0x8fbd6ce25eebc0db, 0x98652e35ee252f47}, exp: -14960634130286306},
	{mant: [12]uint64{0xf9c4771617c0f84b, 0xee262cc2b29ebfa3, 0x7514d67faa8adec0, 0x1e944c39c74413c4, 0xf50067acc7a66fac, 0x01a5b209048a78bb, 0x8936e5d3addea9b1, 0x6c6e38b7918ab2f5, 0x51819818f5442c04, 0xbb68c01d14099b00, 0x3e29a2bc2b2cd1c2, 0xb5709dbb1362fcdc}, exp: -29921268260572613},
	{mant: [12]uint64{0x1041875b6282043a, 0xb14a8b3b592960a1, 0x60db3fa284a9e8e4, 0xff8ce1551fdc8587, 0xe25f0ed3601f5dc2, 0xea024698badaf655, 0x7f5ab6479d12640b, 0xe6b6d5180c2cbe0d, 0x8ced04d22057b0e6, 0x59ad77241dfe9dee, 0x6ed8aa5d9fbdd196, 0x80987094ee49eea9}, exp: -59842536521145226},
	{mant: [12]uint64{0xdd1d6c2261b392ae, 0xec84805637302d33, 0x438449980fbe6f6e, 0xe0ee8c59be978a41, 0x9aae8791085fb7a4, 0xb14afb725a247626, 0xd4c3da8b6bb17635, 0x0e6483faf33db04d, 0x18e8d090c00ebf80, 0x58aba7a0ce5171ac, 0xd8541b55677bf337, 0x813196b5a14f1b33}, exp: -119685073042290453},
	{mant: [12]uint64{0xbb770372a2c15ec7, 0x945854dd06834e83, 0x013e16e17263c549, 0x5597e390de8df480, 0x3cb09b1d775d22a2, 0xdd28c6701ec148d2, 0x68b39ced8556ad6c, 0xa97ded745780796a, 0xe28a2ed0ca7087eb, 0xd398e1b7e543ed14, 0xba7eca7405e11a0c, 0x826606fc2da5a731}, exp: -239370146084580907},
	{mant: [12]uint64{0x963e501f08e056c7, 0x6c37d2a172ad194e, 0xaac95ee24a9b3c0d, 0xdd665c3d726107cf, 0xee4a264a8b5e3b58, 0xb1b4495cec95a6ca, 0x901f1a95b02863f4, 0xedc3354e05426882, 0x3b2a6da1d903b6d8, 0x0b5bb549d9cc30d3, 0xce49128968cc7040, 0x84d78f835f02d0ba}, exp: -478740292169161815},
	{mant: [12]uint64{0xbd6e01ef4707de74, 0x0e1ade260ddf8f62, 0xb08e225431da165f, 0x8e1c6124c300c7aa, 0xf561644499b8f311, 0x3b6ad3b8fea2e9a5, 0xc323dc6872a04396, 0xa393cc555f6f3037, 0x6c9ae3e2873fe440, 0x54c2b8ca80a48af2, 0x87ae84e45529c693, 0x89de0303b2310b15}, exp: -957480584338323631},
	{mant: [12]uint64{0xf99418b193217dbb, 0x9383729045c7166f, 0xef29a68b81edc687, 0x4d1ca6f1981ddb61, 0x45d2cfc0a16d97b1, 0xf3f6af51fd528a85, 0x3b373256a44ec3ce, 0xa842135a4558435a, 0x0e7fbec612869af3, 0x035e59fbfa5dbd11, 0x28023ad2a78cbed8, 0x947ebf865e55424e}, exp: -1914961168676647263},
	{mant: [12]uint64{0x868d2308fa0ef9db, 0x014a39290129e223, 0x20f946b46a9882c4, 0xff0b4bf71026bbd9, 0xa8a27b95d6081f1b, 0x321aeef2f7e8bce4, 0x429b53a005cf7e2f, 0x927194341479a07e, 0xc8bd56e6481f8177, 0xbb0ca1ba2ba9f2f1, 0x804d71a25b505dd8, 0xac459868e9426fc3}, exp: -3829922337353294527},
}

// invPow10Hi holds directed 768-bit upper bounds of 10^(-2^j) for j in [0, 60].
var invPow10Hi = [Sci61Levels]bf768{
	{mant: [12]uint64{0xcccccccccccccccd, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc, 0xcccccccccccccccc}, exp: -3},
	{mant: [12]uint64{0x3d70a3d70a3d70a4, 0xa3d70a3d70a3d70a, 0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a, 0x0a3d70a3d70a3d70, 0x70a3d70a3d70a3d7, 0xd70a3d70a3d70a3d, 0x3d70a3d70a3d70a3, 0xa3d70a3d70a3d70a}, exp: -6},
	{mant: [12]uint64{0x81d7dbf487fcb924, 0x4c985f06f6944673, 0x36113404ea4a8c15, 0x71758e219652bd3c, 0x31f8a0902de00d1b, 0xaacd9e83e425aee6, 0x0f27bb2fec56d5cf, 0x923a29c779a6b50b, 0x67381d7dbf487fcb, 0xc154c985f06f6944, 0xd3c36113404ea4a8, 0xd1b71758e219652b}, exp: -13},
	{mant: [12]uint64{0x50901058e8a46eb5, 0xa79ab92956e66baf, 0xf289cac489dd3900, 0xb5d437d025f2addc, 0x94406951a83e4d17, 0x55091bdd8125039a, 0x8dd947039f9cbde6, 0x5705755fd37a3b04, 0x7068f3b46d2f8350, 0x3d4d3d758161697c, 0xfdc20d2b36ba7c3d, 0xabcc77118461cefc}, exp: -26},
	{mant: [12]uint64{0xba291c248474ad17, 0xde4236e8be229fa6, 0x04093289cd450e52, 0x56f524448ae28440, 0x9c549671fcf03cb3, 0xb82b4f8baffdb8f6, 0x858294ca267ae62d, 0xd6e012cf7fa7cf42, 0x23ccd3484db670aa, 0xbf716c1add27f085, 0x4c2ebe687989a9b3, 0xe69594bec44de15b}, exp: -53},
	{mant: [12]uint64{0x4ae22624eed89ead, 0xdbab57f7be604814, 0xab3728ce177e120f, 0xf7c25fc97727ac4e, 0xd94d6dd8a0d48efc, 0xd185e627c28efd14, 0x3c7ede8038a3b843, 0x56760892162196af, 0x59e338e387ad8e28, 0x0b5b1aa028ccd99e, 0x67de18eda5814af2, 0xcfb11ead453994ba}, exp: -106},
	{mant: [12]uint64{0x34f056f119b7ccc8, 0xed90e0ac3c51e6c5, 0x0e64ecddac3e5db4, 0x952506ec10215c1f, 0x20a045fea510b02a, 0xeeb11beaf4823361, 0xe4926e2d6669a035, 0x6f203147025d1129, 0x0e128b5d938cfb3f, 0x2a1fee40d90aab31, 0x3f2398d747b36224, 0xa87fea27a539e9a5}, exp: -212},
	{mant: [12]uint64{0xe64e338fbe3efb86, 0xaa32e712a86433de, 0xb55b1c645bbecab3, 0x0390e18dd2e30f0b, 0x484db2c791d9d77a, 0x30eacfefed54ddeb, 0xee49e1c12e611caa, 0xf2f3a45f9009f3c9, 0x4ed775fc49f27952, 0xe26ca6063461fffa, 0xac7cb3f6d05ddbde, 0xddd0467c64bce4a0}, exp: -425},
	{mant: [12]uint64{0x1e2d5fed8c3744fc, 0x5f6ac417402b20c6, 0x231bb409bd2f7b29, 0x4e21885de07dff83, 0x46e7e44227c7792a, 0x996c8440ac86a8a5, 0x55f3dff45e1bdf17, 0x7a730e52e6e74360, 0x9b03537708b1648f, 0xa23e2ed27766e8cc, 0xfa911155fefb5308, 0xc0314325637a1939}, exp: -850},
	{mant: [12]uint64{0x5143d3ba9eb1af79, 0x3018e3ee7319560b, 0x0e42132539a47d37, 0x0c1ec3eb3e8e0a80, 0xe83184600e906d64, 0x47d7c1375d35bafb, 0xe0e47572dfadea99, 0xfefde89b01e51068, 0xd4c94a9da0693e0c, 0xe7317d62209b6a93, 0x7132d332e3f204d4, 0x9049ee32db23d21c}, exp: -1700},
	{mant: [12]uint64{0xca5c14669be6d312, 0xf7cb29560ffa753e, 0x790c0220e8f0ea8a, 0xf904a16e256d8390, 0x64822d873d4584f7, 0x791d963cf9e43fbc, 0x62702807d10d8cfa, 0x5191a70f9e339aa9, 0xc0eaff3755a2ddcd, 0xf53e94d1b2357c32, 0x87a601586bd3f698, 0xa2a682a5da57c0bd}, exp: -3401},
	{mant: [12]uint64{0x8ee6a01d1b5f928b, 0xa00847a857e4aca5, 0x3b2d324c69a75d44, 0xf05788d4fd98d935, 0x9c8c0d9077ecce4d, 0x2cba0316ecf72da5, 0x0583c8fe05b57dc3, 0xddddc0dfbb0d6f2c, 0x71aad59046c74249, 0x8263ca5cbc774bd9, 0x492512d4f2ead2cb, 0xceae534f34362de4}, exp: -6803},
	{mant: [12]uint64{0x1605890879e0f481, 0x2ced8c027d6d7749, 0xbc5f7fd87ac90add, 0x9a57c17fb08da860, 0xf22c3f4705668d3e, 0xb1e18621d364461a, 0x9834265791e1cf28, 0x04e663ac16d51215, 0x5e2d7403972f6f2b, 0x20305d0244e091ba, 0x2de38123a1c3cffc, 0xa6dd04c8d2ce9fde}, exp: -13606},
	{mant: [12]uint64{0x1aa3e35decf66559, 0xeeebc7a0ca08b3d2, 0xeddff5c3600498db, 0xee8cf7290ce77a0c, 0xfd7b1c7700eddd40, 0xdc43411943b307d5, 0x4628bee7c8b0d71a, 0x354824302cb9572c, 0x6e7ad89a55416d56, 0xeef183849aee88f7, 0x5d1d4fd85b05f4c2, 0xd986c20b686da869}, exp: -27213},
	{mant: [12]uint64{0x69de4d9f4d1347e7, 0x5ffc377c2dd5735e, 0x02e314479a9d1b52, 0x0703e028bb4d7845, 0xbb9e5f8ec9886ef0, 0xffe9c27e143dc2a9, 0x1876005af6efa18b, 0x1a29f86c2138b9fd, 0xed3491e867b318b7, 0x538a30f4bfe56662, 0x456e9e094283bb25, 0xb8d5bbe70e108517}, exp: -54426},
	{mant: [12]uint64{0x2fcb8e9de03f02b9, 0xaa173774648268a8, 0x3a1ebe90abcd9538, 0x832cf07567d339d4, 0x6ad0b829e2c1238e, 0xb64206fe2d649b78, 0x197a57c855637174, 0x74a104cf5e82cd5b, 0xd31f7cb6ffc3e1d3, 0xd2b17e716f5893a0, 0x718e8c4ea73abf7c, 0x8573f08e5ca085e5}, exp: -108852},
	{mant: [12]uint64{0xe33fa8b186966ac5, 0xa8f53cd13d9e116a, 0x67c01003531aa40a, 0xc2063b0ebd412f05, 0x4b96bed6302e70b4, 0x5d8179ee450f3086, 0x1509a10228680295, 0xcaac64f8d86be15a, 0x0947fbefe1b7e2e9, 0x99f6b65165d787bf, 0x2591506b30320e73, 0x8b2358ebdc628061}, exp: -217705},
	{mant: [12]uint64{0x758eba53c22ede3f, 0x44d55f830a398cc9, 0x663d0c8fbb3343af, 0x93d7eb61a9bdf612, 0x19fba1dfefcc545c, 0x3219388138d6228f, 0x2090f8357dc75bc3, 0x6c03ed24bfa41e54, 0xfec838f9b5d01eac, 0xfb30d3b4168e9301, 0x586003998e195e6d, 0x973ecee321687655}, exp: -435411},
	{mant: [12]uint64{0x9ad84a59515c2afe, 0xa2ff6a5fd929471c, 0x68cf27fc33dff257, 0xf54bbb4f65fe5ced, 0x6c81d64a73ddb6d3, 0x6c131d936cdca200, 0x3d261d335adec36e, 0xbdc54d6b86351fd6, 0xee9191606531f7d5, 0x4b17aa38482448ca, 0xc34ec2f101cf3b1e, 0xb2b64ef19d3f7af4}, exp: -870823},
	{mant: [12]uint64{0xe766f0337677107d, 0x66f7b1624a3cb290, 0x3c84d0cf7c85e4a5, 0xf7a0053213a0fe96, 0x33863168eabec522, 0x78b4d5bcb998065f, 0x49060d93847ca8b3, 0x1bcd350a0533757b, 0xa6559d3232f33a4d, 0xc6f9d80bb630b0f5, 0xa9519efc0abb2f92, 0xf9840f38ad1ffa36}, exp: -1741647},
	{mant: [12]uint64{0xcd4b13fc33767b7d, 0x652b5e69c8f7a851, 0xe402e85ad8bca996, 0xb00bd9b2571b5616, 0x108ee75133467f7e, 0x890d9ff6b5e4a9ae, 0xbdbc5d0932326ed8, 0x2cabe219b421307d, 0xecac054fb6919961, 0xa8630850b3e120a3, 0x50237f6053c66c1f, 0xf33229bbf4226e8e}, exp: -3483294},
	{mant: [12]uint64{0x208a1fff767fb154, 0xdc0efbd96f5fef67, 0x7fd0f0e55d91c7cc, 0xd9d3095330f00e5f, 0xebcbfbf06736315d, 0x0aef8cad038138f9, 0x94c965ac8eaae3c7, 0x2069391c2fe8b64d, 0xf9716db3aa167f96, 0x3fc4acdcfcdff49b, 0xf64372a3e9a3ec8f, 0xe708450f25b27986}, exp: -6966588},
	{mant: [12]uint64{0xb1b0b15e7e7f39c0, 0x8a6befdca0ddca78, 0x8d146fe938295d74, 0x2914f37a66b30f0f, 0x4f5bbfe970ab06ac, 0xa3b527dcef21ef55, 0xcba67b06db7ef117, 0x6ae3227f422decc1, 0x8fef4a4e92797fc0, 0x581ed04f436faed8, 0xced72f3a6e270b32, 0xd07fece5b99b9db0}, exp: -13933176},
	{mant: [12]uint64{0x57e42c71aec4c8c5, 0x8b41b4d35578f8bf, 0x1bc85226fc602726, 0x34ff8aae8356271e, 0xde59e2473c6bafb8, 0x2883cc92bd99caa6, 0x65a9adc4b5997bc7, 0x031d84abe93601e0, 0xfdd93864ed0ff5cd, 0x9c87cd6a054df827, 0x47434a707b36c936, 0xa9d020e234c36502}, exp: -27866352},
	{mant: [12]uint64{0x9470fab3f4d2b855, 0x08286b8e32cdebed, 0xd2d5431607aaea0d, 0x0fcff2f5545df32b, 0x0f454f47d6872623, 0xa3d8719a90c8a1c0, 0x3fadf2ec1033edb3, 0xdf524c73fba6c61f, 0xb56952aa2eabca3d, 0x6af9b938d7657503, 0x65d30b482a519e33, 0xe148e9403af21be6}, exp: -55732705},
	{mant: [12]uint64{0xad8f74a842e834ca, 0xe6820b2ee7823cda, 0x702d8fe779842f4b, 0x712f25a8dcf7eb74, 0x00e40cbe77a6be66, 0x14ea5d3c3dbdc811, 0x7648075c735dae1a, 0xc4da26d7bad66e8f, 0xc33c22e59a8e6eef, 0xc57687f85d2f8ba3, 0xee0032b56fd0d410, 0xc6413ec6f044b8a4}, exp: -111465410},
	{mant: [12]uint64{0xbee3f34c8fc57d28, 0x639410d992afd6ba, 0xcd9fd8a25da88352, 0x001ad7a0b468f2f6, 0x649886e7d08769da, 0xde9a1f300ed6f194, 0x4f520c84dffd7b99, 0xb2d4fdbe908e8223, 0xc678f5942a77f1bb, 0xf82ce6290efe214e, 0xb927999a85047278, 0x9988fdbcac15477e}, exp: -222930820},
	{mant: [12]uint64{0xe52d0b047c1990f3, 0xd1ae6e975f7ae632, 0x4bfe38b647399d42, 0xce7283d01eba21dc, 0xc77951d7c264bd06, 0xac85e875571eec71, 0x68a675b3992e358f, 0x858c4560b65cbccb, 0xb33ba591b74fb61f, 0xf0531f32363d806e, 0x64684b3a6d019783, 0xb82a1134334d7a81}, exp: -445861641},
	{mant: [12]uint64{0xc9a589f885177fe0, 0xde26de1d5650c531, 0xf577e6082ce8b3d2, 0x0da0c57da9f3add7, 0xad630cd80a4e4b46, 0xf259704da4f2a0dc, 0xd31ae12af1e85499, 0x9ea89e16c3d386c3, 0x5e34625e3e6b214f, 0x284cc701083cc9bc, 0x5ed1c885cab1ea5a, 0x847c7fa4b0082efb}, exp: -891723282},
	{mant: [12]uint64{0xd9eb5085474890e1, 0xa3750fce33685f55, 0xbf4fdd91a421bd69, 0x52b47e5daee27d6e, 0x8b1e089876b66749, 0x20eac8cee2bc7227, 0x829f942dc107a869, 0x79115b52ecfcbf14, 0x3ef259a0f94c0325, 0x61fe85a5efaf4abc, 0xbee21a0cee2e5c96, 0x8921405b796f91f5}, exp: -1783446565},
	{mant: [12]uint64{0xaf802c1bafdfb053, 0x02bddc1587eddfa5, 0xf6036fd0b4cc96fb, 0x4bdeb19623c6c565, 0xcd64b26dd8da01fd, 0xfd4f42f813aeb705, 0xeb543cce64a77a01, 0x0c275267917cc954, 0x855903ab3fc0affa, 0x67c7f67619951275, 0xff2105db099b2c56, 0x92e936671f792cc7}, exp: -3566893131},
	{mant: [12]uint64{0x2e0eb110ea462104, 0x2e265508e621c1fa, 0xab525d2a433f322e, 0x0c6a7c72e89d6a85, 0x51d205f4fd67b80e, 0x6c3841d7f5525f5c, 0x3524df672bc8485e, 0xb1f33faf5b08e4d5, 0xb7a2c4e58fc650a9, 0x1075fb3a682ba22b, 0x32aa1f1f0ecc43da, 0xa89dad03665a58f2}, exp: -7133786263},
	{mant: [12]uint64{0xf5fb8777bcd8ea16, 0x3152504a1607b4fd, 0xeca78ef2e0b2a7e6, 0xe1375443ca985086, 0x2195910cdcf6de31, 0xb925105fd90d90f6, 0x3b58c37dc05d945d, 0xbc2308718fdaefe5, 0xf7062a90048ccb3c, 0x8c833f34098b48d8, 0x4da5f4db6e47196e, 0xde1ea86442df6fe1}, exp: -14267572527},
	{mant: [12]uint64{0x901ce73438638e63, 0x1bcc35d805931129, 0x21a2b3fc0f19a96b, 0x5df8ea6ba42d4165, 0x96974dffb00a4de1, 0xbcc944c49c6cb3e0, 0xbfb35405c670202b, 0x070f3af0370cd13d, 0x137872c2ae283528, 0x654c446177b87ad8, 0x8e591e34b92c75f2, 0xc0b92fb9ca3ef172}, exp: -28535145054},
	{mant: [12]uint64{0x6932f9747451a785, 0x8ba252a4eeb714f9, 0x3b29c5b51ec483e1, 0xd7e7eb868acf2a66, 0xde8a001146f1d226, 0x72b80cb7ba543634, 0x925601f7396f71a2, 0x0b744646045366b6, 0x46a04c68837c2915, 0xbd034c243e61b536, 0xd87fd675d3b5d17c, 0x91164d8cb2ca783d}, exp: -57070290108},
	{mant: [12]uint64{0x7a4cf631df1e5101, 0xe4a2cab2892726b3, 0x9eb48f8ea7add6e0, 0xde3e1a29a6883982, 0xf38344829a3d4a7f, 0x3e9fbbfe89e1dd12, 0x49869208a755d21b, 0xf2c1c347acbec895, 0xc8b3084cfee7ccaa, 0x8fbbf3272dc06e21, 0x2111dc48081e8d5a, 0xa4748b959c6c0fc9}, exp: -114140580217},
	{mant: [12]uint64{0xb08c10fa862390ea, 0x44e0def5a583a18d, 0x898ad2a1db50d154, 0x60bd5e26e7c40217, 0x2984cd47aebab54a, 0xa4a9478109ce988f, 0xd2f443e33d5e03d2, 0x3491ff4d9e8e8938, 0x5294ab7c2dc3a973, 0xe834030f0496bafa, 0x9e4f0aa0855401ca, 0xd34b0fccf8380ae9}, exp: -228281160435},
	{mant: [12]uint64{0xd48a27675ae9aab8, 0x20dff5c0a3d98741, 0x2aa5cfa832e1b08b, 0x003d7eec0d272b34, 0xfb06f10dfa2cabde, 0xaffb37917883060d, 0xbb7833759f0d69b9, 0xcfaca78805591d9f, 0x6bc39569e65ed391, 0x40eb1279996e3051, 0x9b1e741fd073d65d, 0xae64d20e243f7c06}, exp: -456562320870},
	{mant: [12]uint64{0xb069d6d049e517e8, 0x2499966568100fe9, 0x11d63cb4224816e2, 0x61055aa9c35d337c, 0x1530a74d87c58be7, 0x72351b688f1ff2cd, 0x2db7e35e30c8f253, 0xfe991a729fa36c47, 0xafbdaed44709288c, 0xa75414e456cb3514, 0x0729cefa12110eec, 0xed9a6a80015ba4e4}, exp: -913124641741},
	{mant: [12]uint64{0x4ac21043d65b2df8, 0xf8828265bd7879ba, 0x24e893a982cb380c, 0x3d28649f72f0fa10, 0xaf72f8155c3b9514, 0xbbb15131f7622bf6, 0xb687848a4e92beb0, 0x32e31c57996e2762, 0x209089c6a5008244, 0xc1bf460b004c347c, 0xd7cf99963fe7c2d1, 0xdc87465550d392b1}, exp: -1826249283482},
	{mant: [12]uint64{0x9d9c6ab8f6ba2f02, 0x82d3e2f4711ec9a3, 0x09c8b88c7e35b8a8, 0x6b8c088e1f88f31a, 0xd63bb79e0f246cda, 0x820ad910ef6412fd, 0x3b5d761e54ab969f, 0x1325985bee6f5236, 0x5bf88d88aaf94b90, 0x307b7e291f76f8c8, 0xdcbc03975e42bbeb, 0xbdf8c85de439a7e8}, exp: -3652498566964},
	{mant: [12]uint64{0x6eb3bf85db70b488, 0xbf85c6648b462fdb, 0x85592a073f4ee50c, 0x420f554baef89eda, 0xe78196a07cd6ff4d, 0xecd99070666b4e32, 0xc40a95c5bd7edbf2, 0xb83df6070199a36f, 0x2c8cffbf5a2f5fc5, 0x7878d4394e979adb, 0xdccfe1bd99af1ff5, 0x8cf9499f75ba28ac}, exp: -7304997133928},
	{mant: [12]uint64{0xdc419ec342ed93c7, 0xf6b16088e1bfbbc3, 0xbbf55aa953413816, 0xcf79002b25c9e6e8, 0x9b3bb8fa36fdd026, 0x45da1acd87cf5b0c, 0xddfe369ec38abec1, 0xf47491395c35259a, 0x59282af20409154e, 0x62c44c2db5091026, 0xa0bb7104fec4d1e2, 0x9b43368d6c45ea2f}, exp: -14609994267857},
	{mant: [12]uint64{0x860b12b921758d26, 0x8acadf25a335d156, 0x94acad8c3abfedd0, 0xeddbf0ba889fa12c, 0x2f3c602ec06597b4, 0x604dad63eb625c17, 0xb576f33dbda9d011, 0x4b93eedd430c0744, 0x697a8e6dcfb67b68, 0xcaedf6a9cd04bb6a, 0x66587bdf359c6687, 0xbc54eb69b5869bf8}, exp: -29219988535715},
	{mant: [12]uint64{0x23172da2dbf4cd50, 0xb73a723056293167, 0x794ac3a8623b0075, 0x70b22bd46d2a544a, 0x89414e3c8112ef46, 0x5d2f6d35527a5b3a, 0xca4893f5dc032db8, 0x5418a4d9755505e6, 0x416f91885c24715e, 0xc38a4dce8107582d, 0xbcd2bd0071054f82, 0x8a8cd5ee98781456}, exp: -58439977071430},
	{mant: [12]uint64{0x939607981b814920, 0xd64a0113af5a3a45, 0x3d71f5224e989470, 0xea6cc22a73ba015e, 0x8c6f2c9051a637d5, 0x34125ab911ed45e2, 0x3f92e95045329561, 0x932a2df6b660489c, 0x22bc1d5d2525a54e, 0xf617e03aa94f453e, 0xdcbd647617b0e2a5, 0x95f8483fd83e42b6}, exp: -116879954142861},
	{mant: [12]uint64{0x6d4195ca82285310, 0x0385b7a97821d4cc, 0xd2af6d558f0a589f, 0xe8482ecab75bc98e, 0xf75bb4854168f8af, 0x9a64830f73757792, 0x459523b52c15998a, 0x6cdf468e3c8c8365, 0x5da8db27d3a89954, 0x5e5a8ce4f65cf5ac, 0x9429ef908121ff67, 0xafb5e9ccc39ed7b2}, exp: -233759908285723},
	{mant: [12]uint64{0x9daf4c35b3405b54, 0x42843b78ba386ecb, 0x14a21c0a6f1420cd, 0xa76996304f30a3c8, 0x7118ef4ef17ac80f, 0x499007ae346b4a44, 0x1d2c060445e78143, 0x960fabd0fee0db3f, 0x904ac23d5d9d612d, 0xafa803e52d8ba476, 0x50ba1c9b9f644d95, 0xf1346dd4c90c52c5}, exp: -467519816571447},
	{mant: [12]uint64{0x5a573a6081b8bd28, 0xa9a9f3c6a706c561, 0xbc2d466b0e1438e6, 0x10f0ec5f6a590bef, 0x2350a1d59011f806, 0xfc4e16c0c80f92c0, 0xf65913aa56d79fb4, 0x72567b41b2a027fe, 0x423bcc8540d7f1ae, 0x62d6b121d5595b3b, 0x3af0ad9687f6547a, 0xe343c1877019c4eb}, exp: -935039633142894},
	{mant: [12]uint64{0xf4403218990578b4, 0x9417dc617af65eef, 0xeb0bd9a6731f0f22, 0x20b8af73a0562d2e, 0x1407004c2ca7b69a, 0x106e38e6dfd6338c, 0x0f4893253a5553c2, 0xa22ef77637ddbcff, 0x6647e66693e9c87d, 0x802358233922fb53, 0x84d69bb0c27b37d1, 0xc9c13b250fffdf64}, exp: -1870079266285788},
	{mant: [12]uint64{0xb13483ee9d763092, 0x776bd19d39f7ebba, 0xcfc18394d2b3b7f6, 0x6b302bc7e6ca65db, 0xc4582d605e4c0ee3, 0x63ad1c7b2258d9d3, 0x128a6f26f3520dfa, 0x26e0fb7fa6204586, 0x858478ca1c13b017, 0xf936e4b6d8548cb2, 0x40183048387946dc, 0x9f0100ba6eac0758}, exp: -3740158532571576},
	{mant: [12]uint64{0xd4de3237a458506f, 0xca76d5f795f5fdde, 0x1ab4f3f573d88d01, 0xd327640b5e551a1f, 0x809a29be09164014, 0xd5e57878d332e161, 0x0cb74b72efc49318, 0x051c591516ea578e, 0x2a81a6d35412632d, 0x00d8ed55aa50a16e, 0x604304a1df7c37af, 0xc5847dd12dde2c79}, exp: -7480317065143153},
	{mant: [12]uint64{0xeb83cfb4253bac4f, 0x4dd3f6cae397204a, 0xb9b0ddcd37b91104, 0x60e845e28313f337, 0x3633817ecebc23fb, 0x32e8c5359d6af3c7, 0x87ab090efe9d847c, 0x936ee09e7e94dfad, 0x1ec060f3efa1c701, 0x1970316eb7410b51, 0x8fbd6ce25eebc0db, 0x98652e35ee252f47}, exp: -14960634130286306},
	{mant: [12]uint64{0xf9c4771617c0f84c, 0xee262cc2b29ebfa3, 0x7514d67faa8adec0, 0x1e944c39c74413c4, 0xf50067acc7a66fac, 0x01a5b209048a78bb, 0x8936e5d3addea9b1, 0x6c6e38b7918ab2f5, 0x51819818f5442c04, 0xbb68c01d14099b00, 0x3e29a2bc2b2cd1c2, 0xb5709dbb1362fcdc}, exp: -29921268260572613},
	{mant: [12]uint64{0x1041875b6282043b, 0xb14a8b3b592960a1, 0x60db3fa284a9e8e4, 0xff8ce1551fdc8587, 0xe25f0ed3601f5dc2, 0xea024698badaf655, 0x7f5ab6479d12640b, 0xe6b6d5180c2cbe0d, 0x8ced04d22057b0e6, 0x59ad77241dfe9dee, 0x6ed8aa5d9fbdd196, 0x80987094ee49eea9}, exp: -59842536521145226},
	{mant: [12]uint64{0xdd1d6c2261b392af, 0xec84805637302d33, 0x438449980fbe6f6e, 0xe0ee8c59be978a41, 0x9aae8791085fb7a4, 0xb14afb725a247626, 0xd4c3da8b6bb17635, 0x0e6483faf33db04d, 0x18e8d090c00ebf80, 0x58aba7a0ce5171ac, 0xd8541b55677bf337, 0x813196b5a14f1b33}, exp: -119685073042290453},
	{mant: [12]uint64{0xbb770372a2c15ec8, 0x945854dd06834e83, 0x013e16e17263c549, 0x5597e390de8df480, 0x3cb09b1d775d22a2, 0xdd28c6701ec148d2, 0x68b39ced8556ad6c, 0xa97ded745780796a, 0xe28a2ed0ca7087eb, 0xd398e1b7e543ed14, 0xba7eca7405e11a0c, 0x826606fc2da5a731}, exp: -239370146084580907},
	{mant: [12]uint64{0x963e501f08e056c8, 0x6c37d2a172ad194e, 0xaac95ee24a9b3c0d, 0xdd665c3d726107cf, 0xee4a264a8b5e3b58, 0xb1b4495cec95a6ca, 0x901f1a95b02863f4, 0xedc3354e05426882, 0x3b2a6da1d903b6d8, 0x0b5bb549d9cc30d3, 0xce49128968cc7040, 0x84d78f835f02d0ba}, exp: -478740292169161815},
	{mant: [12]uint64{0xbd6e01ef4707de75, 0x0e1ade260ddf8f62, 0xb08e225431da165f, 0x8e1c6124c300c7aa, 0xf561644499b8f311, 0x3b6ad3b8fea2e9a5, 0xc323dc6872a04396, 0xa393cc555f6f3037, 0x6c9ae3e2873fe440, 0x54c2b8ca80a48af2, 0x87ae84e45529c693, 0x89de0303b2310b15}, exp: -957480584338323631},
	{mant: [12]uint64{0xf99418b193217dbc, 0x9383729045c7166f, 0xef29a68b81edc687, 0x4d1ca6f1981ddb61, 0x45d2cfc0a16d97b1, 0xf3f6af51fd528a85, 0x3b373256a44ec3ce, 0xa842135a4558435a, 0x0e7fbec612869af3, 0x035e59fbfa5dbd11, 0x28023ad2a78cbed8, 0x947ebf865e55424e}, exp: -1914961168676647263},
	{mant: [12]uint64{0x868d2308fa0ef9dc, 0x014a39290129e223, 0x20f946b46a9882c4, 0xff0b4bf71026bbd9, 0xa8a27b95d6081f1b, 0x321aeef2f7e8bce4, 0x429b53a005cf7e2f, 0x927194341479a07e, 0xc8bd56e6481f8177, 0xbb0ca1ba2ba9f2f1, 0x804d71a25b505dd8, 0xac459868e9426fc3}, exp: -3829922337353294527},
}
