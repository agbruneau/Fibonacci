package orchestration

import (
	"math"
	"math/big"
	"math/bits"
	"runtime"
	"sync"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

// FormatDecimal returns the base-10 decimal representation of x via
// fibonacci.FormatDecimal (backed by bigfft.FormatDecimalFast). Re-exporting
// here preserves the Clean Architecture hierarchy
// cli -> orchestration -> fibonacci -> bigfft without adding an import edge
// (PERF-12, ANOM-06).
func FormatDecimal(x *big.Int) string {
	return fibonacci.FormatDecimal(x)
}

// DecimalMetadata computes the exact base-10 digit count and 7-significant-digit
// half-to-even scientific notation ("d.dddddde+XX") of a non-negative integer x
// in O(1) time via fibonacci.DecimalMetadata. Callers must fall back to
// FormatDecimal when ok == false (PERF-12, ANOM-06).
func DecimalMetadata(x *big.Int) (numDigits int, sci string, ok bool) {
	return fibonacci.DecimalMetadata(x)
}

const (
	maxPreviewEdges             = 25
	previewFloatPrec            = 288
	previewTenPow19      uint64 = 10_000_000_000_000_000_000
	previewWordsPerU64          = 64 / bits.UintSize
	previewParallelChunk        = 32_768
)

// TruncatedDecimalPreview computes the exact first `edges` and last `edges`
// decimal digits of a large positive integer x without full base-10 conversion.
//
// Leading digits are enclosed with directed-rounding big.Float arithmetic using
// a decoupled int64 binary exponent (avoiding big.Float's int32 exponent limit
// for billion-bit integers like F(10B)). Trailing digits are computed modulo
// 2^edges * 5^edges via Garner's CRT with parallel block Möller-Granlund
// reduction for huge operands. Returns ok=false if x is too small, edges is
// out of [1, 25], or the leading-digit enclosure straddles a decimal carry;
// callers then fall back to FormatDecimal.
func TruncatedDecimalPreview(x *big.Int, edges int) (prefix, suffix string, ok bool) {
	if x == nil || x.Sign() <= 0 || edges <= 0 || edges > maxPreviewEdges {
		return "", "", false
	}
	words := x.Bits()
	needLimbs := 192/bits.UintSize + 1
	if len(words) < needLimbs {
		return "", "", false
	}

	prefix, ok = topDecimalDigits(words, needLimbs, edges)
	if !ok {
		return "", "", false
	}
	suffix = bottomDecimalDigits(words, edges)
	return prefix, suffix, true
}

// scaledFloat pairs a normalized big.Float mantissa in [0.5, 1) with a
// decoupled int64 power-of-two exponent so values up to 2^(10^15) never hit
// big.Float's 32-bit exponent cap.
type scaledFloat struct {
	m    *big.Float
	exp2 int64
}

func newScaledFloat(val uint64, mode big.RoundingMode) scaledFloat {
	f := new(big.Float).SetPrec(previewFloatPrec).SetMode(mode).SetUint64(val)
	e := int64(f.MantExp(f))
	return scaledFloat{m: f, exp2: e}
}

func (s *scaledFloat) mulAssign(other scaledFloat) {
	s.m.Mul(s.m, other.m)
	s.exp2 += other.exp2 + int64(s.m.MantExp(s.m))
}

// pow10Interval returns a guaranteed enclosure lo <= 10^exp <= hi using
// directed rounding and decoupled int64 exponents.
func pow10Interval(exp int64) (lo, hi scaledFloat) {
	lo = newScaledFloat(1, big.ToZero)
	hi = newScaledFloat(1, big.AwayFromZero)
	baseLo := newScaledFloat(10, big.ToZero)
	baseHi := newScaledFloat(10, big.AwayFromZero)

	for e := exp; e > 0; e >>= 1 {
		if e&1 == 1 {
			lo.mulAssign(baseLo)
			hi.mulAssign(baseHi)
		}
		if e > 1 {
			baseLo.mulAssign(baseLo)
			baseHi.mulAssign(baseHi)
		}
	}
	return lo, hi
}

// topDecimalDigits encloses the leading d decimal digits of the integer
// represented by little-endian limbs words.
func topDecimalDigits(words []big.Word, needLimbs, d int) (string, bool) {
	var topBuf [8]big.Word
	copy(topBuf[:needLimbs], words[len(words)-needLimbs:])
	hiInt := new(big.Int).SetBits(topBuf[:needLimbs])
	hiIntPlus1 := new(big.Int).Add(hiInt, big.NewInt(1))
	dropBits := int64(len(words)-needLimbs) * int64(bits.UintSize)

	mLo := new(big.Float).SetPrec(previewFloatPrec).SetMode(big.ToZero).SetInt(hiInt)
	mHi := new(big.Float).SetPrec(previewFloatPrec).SetMode(big.AwayFromZero).SetInt(hiIntPlus1)
	eLo := int64(mLo.MantExp(mLo)) + dropBits
	eHi := int64(mHi.MantExp(mHi)) + dropBits

	mf, _ := mLo.Float64()
	estExp := int64(math.Floor((float64(eLo) + math.Log2(mf)) * math.Log10(2)))
	if estExp < 0 {
		estExp = 0
	}

	p10Lo, p10Hi := pow10Interval(estExp)

	qLo := new(big.Float).SetPrec(previewFloatPrec).SetMode(big.ToZero).Quo(mLo, p10Hi.m)
	qLoExp := int64(qLo.MantExp(qLo)) + (eLo - p10Hi.exp2)
	qHi := new(big.Float).SetPrec(previewFloatPrec).SetMode(big.AwayFromZero).Quo(mHi, p10Lo.m)
	qHiExp := int64(qHi.MantExp(qHi)) + (eHi - p10Lo.exp2)
	if qLoExp < -64 || qLoExp > 64 || qHiExp < -64 || qHiExp > 64 {
		return "", false
	}
	qLo.SetMantExp(qLo, int(qLoExp))
	qHi.SetMantExp(qHi, int(qHiExp))

	ten := new(big.Float).SetPrec(previewFloatPrec).SetInt64(10)
	one := new(big.Float).SetPrec(previewFloatPrec).SetInt64(1)
	for qLo.Cmp(ten) >= 0 {
		qLo.Quo(qLo, ten)
		qHi.Quo(qHi, ten)
	}
	for qHi.Cmp(one) < 0 {
		qLo.Mul(qLo, ten)
		qHi.Mul(qHi, ten)
	}
	if qLo.Cmp(one) < 0 || qHi.Cmp(ten) >= 0 {
		return "", false
	}

	scale := new(big.Float).SetPrec(previewFloatPrec).SetInt(
		new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(d-1)), nil),
	)
	qLo.Mul(qLo, scale)
	qHi.Mul(qHi, scale)

	intLo, _ := qLo.Int(nil)
	intHi, _ := qHi.Int(nil)
	if intLo.Cmp(intHi) != 0 {
		return "", false
	}
	s := intLo.String()
	if len(s) != d {
		return "", false
	}
	return s, true
}

// bottomDecimalDigits computes the exact last d decimal digits (zero-padded to
// width d, 1 <= d <= 25) of a large integer x >= 10^d via Garner's CRT modulo
// 2^d * 5^d.
func bottomDecimalDigits(words []big.Word, d int) string {
	m5 := uint64(1)
	for range d {
		m5 *= 5
	}
	mask2 := (uint64(1) << uint(d)) - 1
	r2 := uint64(words[0]) & mask2
	r5 := modPow5Preview(words, m5)

	// Newton-Hensel modular inverse of odd m5 modulo 2^d (5 steps cover up to 2^32).
	inv := uint64(1)
	for range 5 {
		inv *= 2 - m5*inv
	}
	k := ((r2 - r5) * (inv & mask2)) & mask2

	hi, lo := bits.Mul64(k, m5)
	var carry uint64
	lo, carry = bits.Add64(lo, r5, 0)
	hi += carry

	var buf [maxPreviewEdges]byte
	if d <= 19 {
		formatUint64FixedPreview(buf[maxPreviewEdges-d:], lo)
		return string(buf[maxPreviewEdges-d:])
	}
	top, low19 := bits.Div64(hi, lo, previewTenPow19)
	formatUint64FixedPreview(buf[maxPreviewEdges-d:maxPreviewEdges-19], top)
	formatUint64FixedPreview(buf[maxPreviewEdges-19:], low19)
	return string(buf[maxPreviewEdges-d:])
}

func formatUint64FixedPreview(dst []byte, v uint64) {
	for i := len(dst) - 1; i >= 0; i-- {
		q := v / 10
		dst[i] = byte('0' + v - q*10)
		v = q
	}
}

func modPow5Preview(words []big.Word, m5 uint64) uint64 {
	shift := uint(bits.LeadingZeros64(m5))
	dNorm := m5 << shift
	inv, _ := bits.Div64(^dNorm, ^uint64(0), dNorm)

	n64 := (len(words) + previewWordsPerU64 - 1) / previewWordsPerU64
	maxWorkers := runtime.GOMAXPROCS(0)
	if maxWorkers <= 1 || n64 < 2*previewParallelChunk {
		return modPow5PreviewRange(words, 0, n64, shift, dNorm, inv)
	}

	workers := min(maxWorkers, n64/previewParallelChunk)
	chunkN64 := (n64 + workers - 1) / workers
	numBlocks := (n64 + chunkN64 - 1) / chunkN64
	blockR5 := make([]uint64, numBlocks)

	var wg sync.WaitGroup
	wg.Add(numBlocks)
	for b := range numBlocks {
		lo := b * chunkN64
		hi := min(lo+chunkN64, n64)
		go func(idx, loChunk, hiChunk int) {
			defer wg.Done()
			blockR5[idx] = modPow5PreviewRange(words, loChunk, hiChunk, shift, dNorm, inv)
		}(b, lo, hi)
	}
	wg.Wait()

	_, base64ModM5 := bits.Div64(1, 0, m5)
	blockPow := powMod64Preview(base64ModM5, uint64(chunkN64), m5)
	acc := blockR5[numBlocks-1]
	for b := numBlocks - 2; b >= 0; b-- {
		hi, lo := bits.Mul64(acc, blockPow)
		_, prod := bits.Div64(hi, lo, m5)
		acc = prod + blockR5[b]
		if acc >= m5 {
			acc -= m5
		}
	}
	return acc
}

func modPow5PreviewRange(words []big.Word, loChunk, hiChunk int, shift uint, dNorm, inv uint64) uint64 {
	invShift := 64 - shift
	var rNorm uint64
	for i := hiChunk - 1; i >= loChunk; i-- {
		w := readUint64Preview(words, i)
		u1 := rNorm | (w >> invShift)
		u0 := w << shift

		q1, q0 := bits.Mul64(inv, u1)
		var carry uint64
		q0, carry = bits.Add64(q0, u0, 0)
		q1, _ = bits.Add64(q1, u1, carry)
		q1++

		rNorm = u0 - q1*dNorm
		if rNorm > q0 {
			rNorm += dNorm
		}
		if rNorm >= dNorm {
			rNorm -= dNorm
		}
	}
	return rNorm >> shift
}

func readUint64Preview(words []big.Word, idx int) uint64 {
	if bits.UintSize == 64 {
		return uint64(words[idx])
	}
	base := idx * 2
	v := uint64(words[base])
	if base+1 < len(words) {
		v |= uint64(words[base+1]) << 32
	}
	return v
}

func powMod64Preview(base, exp, m uint64) uint64 {
	res := uint64(1)
	b := base % m
	for exp > 0 {
		if exp&1 == 1 {
			hi, lo := bits.Mul64(res, b)
			_, res = bits.Div64(hi, lo, m)
		}
		exp >>= 1
		if exp > 0 {
			hi, lo := bits.Mul64(b, b)
			_, b = bits.Div64(hi, lo, m)
		}
	}
	return res
}
