package metrics

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"time"
)

// Indicators holds metrics that provide insight into both the performance
// characteristics and mathematical properties of a Fibonacci computation.
// During execution, performance indicators are estimated from progress;
// after completion, all indicators (including mathematical ones) are exact.
type Indicators struct {
	// Performance
	BitsPerSecond   float64 // bits of result produced per second
	DigitsPerSecond float64 // estimated decimal digits produced per second
	DoublingSteps   int     // number of doubling iterations ≈ log₂(n), i.e. bits.Len64(n) ∈ [0, 64]
	StepsPerSecond  float64 // doubling steps executed per second

	// Mathematical (only available after calculation completes)
	GoldenRatioDeviation float64 // % deviation of actual bitLen vs theoretical n·log₂(φ)
	DigitalRoot          int     // iterative digit sum until single digit (1-9)
	LastDigits           string  // last 20 decimal digits of F(n)
	IsEven               bool    // true when F(n) is even (iff 3 | n)
}

// log2Phi is log₂(φ) where φ = (1+√5)/2 ≈ 1.6180339887.
// Used for theoretical bit-length estimation: F(n) ≈ φⁿ/√5 → bitLen ≈ n·log₂(φ).
var log2Phi = math.Log2(math.Phi)

const (
	// maxFastLastDigits is the largest decimal suffix width handled by the
	// stack-allocated CRT path. 5^20 = 95_367_431_640_625 < 2^47 fits inside
	// uint64 with >= 17 leading zeros for normalized division, and 10^20 < 2^67
	// fits in a 128-bit (hi, lo) pair (PERF-03).
	maxFastLastDigits = 20

	// tenPow19 is 10^19, the largest power of 10 that fits in a uint64.
	// It splits any 20-digit remainder R < 10^20 into its leading digit
	// R/10^19 in [0, 9] and low 19 digits R%10^19 via one bits.Div64 (PERF-03).
	tenPow19 uint64 = 10_000_000_000_000_000_000

	// tenPow20Hi and tenPow20Lo encode 10^20 = 5*2^64 + 7_766_279_631_452_241_920
	// so x < 10^20 can be checked directly on x.Bits() without allocating a
	// big.Int modulus (PERF-03).
	tenPow20Hi uint64 = 5
	tenPow20Lo uint64 = 7_766_279_631_452_241_920

	// wordBaseMod9 is (2^bits.UintSize) mod 9. Because 2^6 = 64 ≡ 1 (mod 9),
	// 2^32 ≡ 4 (mod 9) on 32-bit targets and 2^64 ≡ 16 ≡ 7 (mod 9) on 64-bit
	// targets. On both architectures B^3 is a power of 2^6, so B^3 ≡ 1 (mod 9)
	// and limbs repeat their residue weight every three words (PERF-03).
	wordBaseMod9   uint64 = (1 << (bits.UintSize % 6)) % 9
	wordBaseSqMod9 uint64 = (wordBaseMod9 * wordBaseMod9) % 9

	// uint64CarryMod9 is 2^64 mod 9 = 7. Each carry produced by bits.Add64
	// represents an exact overflow of 2^64 regardless of host big.Word width.
	uint64CarryMod9 uint64 = 7

	// wordsPerUint64 is the number of big.Word limbs packed into one uint64
	// chunk (1 on 64-bit targets, 2 on 32-bit targets).
	wordsPerUint64 = 64 / bits.UintSize
)

// pow5Table stores 5^d for 0 <= d <= 20 so modPow5 avoids runtime exponentiation
// and big.Int allocations on the fast CRT path (PERF-03).
var pow5Table = [maxFastLastDigits + 1]uint64{
	1,
	5,
	25,
	125,
	625,
	3_125,
	15_625,
	78_125,
	390_625,
	1_953_125,
	9_765_625,
	48_828_125,
	244_140_625,
	1_220_703_125,
	6_103_515_625,
	30_517_578_125,
	152_587_890_625,
	762_939_453_125,
	3_814_697_265_625,
	19_073_486_328_125,
	95_367_431_640_625,
}

// invPow5Mod2Table stores (5^d)^(-1) mod 2^d for 1 <= d <= 20, used in Garner's
// CRT recombination k = ((r2 - r5) * invPow5Mod2Table[d]) mod 2^d (PERF-03).
var invPow5Mod2Table = [maxFastLastDigits + 1]uint64{
	0,
	0x00001,
	0x00001,
	0x00005,
	0x00001,
	0x0001d,
	0x00039,
	0x00025,
	0x00021,
	0x0006d,
	0x00349,
	0x00175,
	0x00eb1,
	0x01fbd,
	0x02659,
	0x02145,
	0x0a041,
	0x1200d,
	0x10669,
	0x1ce15,
	0xec2d1,
}

// pow10Table stores 10^d for 0 <= d <= 19 so x < 10^d is decided directly from
// x.Bits() without constructing a big.Int modulus (PERF-03).
var pow10Table = [maxFastLastDigits]uint64{
	1,
	10,
	100,
	1_000,
	10_000,
	100_000,
	1_000_000,
	10_000_000,
	100_000_000,
	1_000_000_000,
	10_000_000_000,
	100_000_000_000,
	1_000_000_000_000,
	10_000_000_000_000,
	100_000_000_000_000,
	1_000_000_000_000_000,
	10_000_000_000_000_000,
	100_000_000_000_000_000,
	1_000_000_000_000_000_000,
	10_000_000_000_000_000_000,
}

// ComputeLive estimates indicators from progress data during execution.
// Performance metrics are derived from the theoretical result size (n·log₂(φ))
// scaled by progress. Mathematical indicators that require the actual result
// (digital root, last digits, golden ratio deviation) are left at zero.
func ComputeLive(n uint64, progress float64, elapsed time.Duration) *Indicators {
	if elapsed <= 0 || progress <= 0 || n <= 1 {
		return &Indicators{
			DoublingSteps: bits.Len64(n),
			IsEven:        n%3 == 0,
		}
	}

	seconds := elapsed.Seconds()
	theoreticalBits := float64(n) * log2Phi
	estimatedBitsProduced := progress * theoreticalBits
	estimatedDigitsProduced := estimatedBitsProduced * math.Log10(2)
	doublingSteps := bits.Len64(n)
	completedSteps := progress * float64(doublingSteps)

	return &Indicators{
		BitsPerSecond:   estimatedBitsProduced / seconds,
		DigitsPerSecond: estimatedDigitsProduced / seconds,
		DoublingSteps:   doublingSteps,
		StepsPerSecond:  completedSteps / seconds,
		IsEven:          n%3 == 0,
	}
}

// Compute calculates all indicators from a completed Fibonacci result.
// It scans x.Bits() directly for the digital root and last 20 decimal digits,
// avoiding full-result string conversion and multi-word big.Int copies or
// divisions to keep post-calculation overhead minimal (ANOM-12, PERF-03).
func Compute(result *big.Int, n uint64, duration time.Duration) *Indicators {
	if result == nil || duration <= 0 {
		return &Indicators{}
	}

	bitLen := result.BitLen()
	seconds := duration.Seconds()
	estimatedDigits := float64(bitLen) * math.Log10(2)
	doublingSteps := bits.Len64(n)

	ind := &Indicators{
		BitsPerSecond:   float64(bitLen) / seconds,
		DigitsPerSecond: estimatedDigits / seconds,
		DoublingSteps:   doublingSteps,
		StepsPerSecond:  float64(doublingSteps) / seconds,
		IsEven:          n%3 == 0,
	}

	// Golden ratio deviation: compare actual bitLen to theoretical n·log₂(φ)
	if n > 1 {
		theoretical := float64(n) * log2Phi
		ind.GoldenRatioDeviation = math.Abs(float64(bitLen)-theoretical) / theoretical * 100
	}

	// Digital root via direct O(len(words)) mod-9 limb accumulation (PERF-03).
	ind.DigitalRoot = digitalRoot(result)

	// Last 20 decimal digits via O(len(words)) CRT mod 2^20 * 5^20 (PERF-03).
	ind.LastDigits = lastNDigits(result, 20)

	return ind
}

// digitalRoot computes the digital root of x (repeated digit sum until single digit).
// Scanning x.Bits() directly runs in O(len(x.Bits())) with zero allocations,
// eliminating the full-integer copy in big.Int.Sub(x, 1) and multi-word Mod
// (ANOM-12, PERF-03).
//
// Because (2^bits.UintSize)^3 is a power of 2^6 = 64 ≡ 1 (mod 9) on both 32-bit
// and 64-bit targets, limbs spaced 3 apart share the same weight modulo 9
// (1, wordBaseMod9, wordBaseSqMod9). Summing the three independent lanes with
// bits.Add64 defers all modulo-9 reductions until after the scan.
func digitalRoot(x *big.Int) int {
	if x == nil || x.Sign() <= 0 {
		return 0
	}

	words := x.Bits()
	var s0, s1, s2 uint64
	var c0, c1, c2 uint64
	var carry uint64

	i := 0
	for ; i+2 < len(words); i += 3 {
		s0, carry = bits.Add64(s0, uint64(words[i]), 0)
		c0 += carry
		s1, carry = bits.Add64(s1, uint64(words[i+1]), 0)
		c1 += carry
		s2, carry = bits.Add64(s2, uint64(words[i+2]), 0)
		c2 += carry
	}
	if i < len(words) {
		s0, carry = bits.Add64(s0, uint64(words[i]), 0)
		c0 += carry
		if i+1 < len(words) {
			s1, carry = bits.Add64(s1, uint64(words[i+1]), 0)
			c1 += carry
		}
	}

	r0 := (s0%9 + uint64CarryMod9*(c0%9)) % 9
	r1 := (s1%9 + uint64CarryMod9*(c1%9)) % 9
	r2 := (s2%9 + uint64CarryMod9*(c2%9)) % 9
	rem := (r0 + wordBaseMod9*r1 + wordBaseSqMod9*r2) % 9
	if rem == 0 {
		return 9
	}
	return int(rem)
}

// lastNDigits returns the last n decimal digits of x, zero-padded to width n
// whenever x >= 10^n (and unpadded when 0 < x < 10^n).
// For 1 <= n <= 20, it avoids multi-word big.Int.Mod and big.Int.String
// allocations by combining x mod 2^n and x mod 5^n via the Chinese Remainder
// Theorem into a stack-allocated [20]byte buffer (ANOM-12, PERF-03).
func lastNDigits(x *big.Int, n int) string {
	if x == nil || x.Sign() <= 0 || n <= 0 {
		return "0"
	}
	if n > maxFastLastDigits {
		return lastNDigitsBig(x, n)
	}

	var buf [maxFastLastDigits]byte
	start := formatLastNDigits(&buf, x, n)
	return string(buf[start:])
}

// formatLastNDigits writes the last n decimal digits of positive x (1 <= n <= 20)
// right-aligned at the end of buf and returns the starting index of the digits.
// Keeping all arithmetic and decimal formatting on the caller's stack array
// guarantees zero intermediate heap allocations (PERF-03).
func formatLastNDigits(buf *[maxFastLastDigits]byte, x *big.Int, n int) int {
	words := x.Bits()

	var modHi, modLo uint64
	if n == maxFastLastDigits {
		modHi, modLo = tenPow20Hi, tenPow20Lo
	} else {
		modLo = pow10Table[n]
	}

	// If x < 10^n, x mod 10^n == x and no leading-zero padding applies.
	if xHi, xLo, fits := extractUint128(words); fits && (xHi < modHi || (xHi == modHi && xLo < modLo)) {
		return formatUint128Unpadded(buf, xHi, xLo)
	}

	// Factor 10^n = 2^n * 5^n. Because n <= 20 < 32 <= bits.UintSize, x mod 2^n
	// always fits inside the lowest limb words[0] on both 32-bit and 64-bit targets.
	mask2 := (uint64(1) << uint(n)) - 1
	r2 := uint64(words[0]) & mask2
	m5 := pow5Table[n]
	r5 := modPow5(words, m5)

	// Recombine via Garner's CRT form: R = r5 + k*5^n with
	// k = ((r2 - r5) * (5^n)^(-1)) mod 2^n. Because 0 <= k < 2^n and
	// 0 <= r5 < 5^n, R already lies in [0, 10^n - 1] with no final reduction.
	k := ((r2 - r5) * invPow5Mod2Table[n]) & mask2

	if n < maxFastLastDigits {
		r := r5 + k*m5
		start := maxFastLastDigits - n
		formatUint64Fixed(buf[start:], r)
		return start
	}

	// For n == 20, R < 10^20 < 6 * 2^64 exceeds uint64; accumulate in 128 bits
	// and split off the leading digit by dividing by 10^19 (hi <= 5 < 10^19).
	hi, lo := bits.Mul64(k, m5)
	var carry uint64
	lo, carry = bits.Add64(lo, r5, 0)
	hi += carry

	topDigit, low19 := bits.Div64(hi, lo, tenPow19)
	buf[0] = byte('0' + topDigit)
	formatUint64Fixed(buf[1:], low19)
	return 0
}

// modPow5 reduces the positive little-endian limb slice words modulo m5 using
// Horner's method in 64-bit chunks with zero allocations (PERF-03).
//
// Each 128-by-64 step uses Moller-Granlund 2-by-1 division by the normalized
// divisor dNorm = m5 << shift with a single precomputed reciprocal, replacing a
// per-word hardware DIV instruction with two Mul64 operations.
// Precondition: 5 <= m5 <= 5^20 < 2^47, guaranteeing 17 <= shift <= 61.
func modPow5(words []big.Word, m5 uint64) uint64 {
	shift := uint(bits.LeadingZeros64(m5))
	dNorm := m5 << shift
	// dNorm >= 2^63 implies ^dNorm = 2^64 - 1 - dNorm < dNorm, so Div64 cannot overflow.
	inv, _ := bits.Div64(^dNorm, ^uint64(0), dNorm)
	invShift := 64 - shift

	n64 := (len(words) + wordsPerUint64 - 1) / wordsPerUint64
	var rNorm uint64
	for i := n64 - 1; i >= 0; i-- {
		w := readUint64Word(words, i)
		// Keeping rNorm = r5 << shift leaves the low shift bits zero, so
		// u1 = rNorm | (w >> invShift) <= (dNorm - 2^shift) + (2^shift - 1) < dNorm.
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

// extractUint128 decodes words into a 128-bit (hi, lo) pair when the value fits
// within 128 bits, reporting fits=false when it exceeds 2^128 - 1.
func extractUint128(words []big.Word) (hi, lo uint64, fits bool) {
	n64 := (len(words) + wordsPerUint64 - 1) / wordsPerUint64
	switch n64 {
	case 1:
		return 0, readUint64Word(words, 0), true
	case 2:
		return readUint64Word(words, 1), readUint64Word(words, 0), true
	default:
		return 0, 0, n64 == 0
	}
}

// readUint64Word reads the idx-th little-endian 64-bit chunk from words,
// combining two 32-bit limbs when bits.UintSize == 32.
func readUint64Word(words []big.Word, idx int) uint64 {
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

// formatUint128Unpadded writes a positive 128-bit value < 10^20 right-aligned
// at the end of buf without leading zeros and returns the starting index.
func formatUint128Unpadded(buf *[maxFastLastDigits]byte, hi, lo uint64) int {
	if hi > 0 || lo >= tenPow19 {
		topDigit, low19 := bits.Div64(hi, lo, tenPow19)
		buf[0] = byte('0' + topDigit)
		formatUint64Fixed(buf[1:], low19)
		return 0
	}

	pos := maxFastLastDigits
	v := lo
	for v > 0 {
		pos--
		q := v / 10
		buf[pos] = byte('0' + v - q*10)
		v = q
	}
	return pos
}

// formatUint64Fixed writes v as decimal ASCII digits right-aligned into dst,
// zero-padding all leading positions so every byte of dst is populated.
func formatUint64Fixed(dst []byte, v uint64) {
	for i := len(dst) - 1; i >= 0; i-- {
		q := v / 10
		dst[i] = byte('0' + v - q*10)
		v = q
	}
}

// lastNDigitsBig is the fallback for n > 20 where 10^n exceeds the 128-bit
// CRT fast path.
func lastNDigitsBig(x *big.Int, n int) string {
	mod := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
	last := new(big.Int).Mod(x, mod)
	s := last.String()
	if len(s) < n && x.Cmp(mod) >= 0 {
		s = fmt.Sprintf("%0*s", n, s)
	}
	return s
}

// FormatBitsPerSecond formats a bits/s value with appropriate unit suffix.
func FormatBitsPerSecond(bps float64) string {
	switch {
	case bps >= 1e9:
		return fmt.Sprintf("%.2f Gbit/s", bps/1e9)
	case bps >= 1e6:
		return fmt.Sprintf("%.2f Mbit/s", bps/1e6)
	case bps >= 1e3:
		return fmt.Sprintf("%.2f Kbit/s", bps/1e3)
	default:
		return fmt.Sprintf("%.0f bit/s", bps)
	}
}

// FormatDigitsPerSecond formats a digits/s value with appropriate unit suffix.
func FormatDigitsPerSecond(dps float64) string {
	switch {
	case dps >= 1e6:
		return fmt.Sprintf("%.2f M digits/s", dps/1e6)
	case dps >= 1e3:
		return fmt.Sprintf("%.2f K digits/s", dps/1e3)
	default:
		return fmt.Sprintf("%.0f digits/s", dps)
	}
}
