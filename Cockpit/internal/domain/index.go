package domain

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"strings"
)

const (
	// High-precision 128-bit fixed-point constants matching GPU/internal/sysinfo
	// and Colab/internal/remoteprobe (zero float64 rounding).
	log2PhiHi          uint64 = 0xb1b9d68a8e53425d
	log2PhiLo          uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
	// floor(log10(2) * 2^64) = 5553023288523357132.
	log10TwoQ64 uint64 = 0x4d104d427de7fbcc

	fibcHeaderBytes uint64 = 24
	cpuBaselineRAM  uint64 = 10 << 20

	cpuStateMultiplier      uint64 = 6
	cpuFFTBufferMultiplier  uint64 = 10
	cpuCacheMultiplier      uint64 = 48
	cpuCacheMaxBytes        uint64 = 512 << 20
	cpuOverheadLinearMult   uint64 = 2
	cpuOverheadPoolWarmMult uint64 = 114
	cpuOverheadPoolWarmMax  uint64 = 768 << 20
	cpuNTTBudgetKneeBytes   uint64 = 1536 << 20
	cpuNTTStateMultiplier   uint64 = 1
	cpuNTTFFTMultiplier     uint64 = 3
	cpuR0MaxIndex           uint64 = 93
)

// ParseIndex parses a strict Fibonacci index literal: "0" or [1-9](_?[0-9])*[kKmMbBgGtT]?.
// Values must lie in [0, MaxSupportedIndex] (2.5e18).
func ParseIndex(raw string) (uint64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty index")
	}
	if s == "0" {
		return 0, nil
	}
	digitsPart, mult := splitIndexSuffix(s)
	val, err := parseStrictUnsignedDigits(digitsPart)
	if err != nil {
		return 0, err
	}
	hi, lo := bits.Mul64(val, mult)
	if hi != 0 || lo > MaxSupportedIndex {
		return 0, fmt.Errorf("index %q exceeds max %d", raw, MaxSupportedIndex)
	}
	return lo, nil
}

func splitIndexSuffix(raw string) (digits string, mult uint64) {
	switch raw[len(raw)-1] {
	case 'k', 'K':
		return raw[:len(raw)-1], 1_000
	case 'm', 'M':
		return raw[:len(raw)-1], 1_000_000
	case 'b', 'B', 'g', 'G':
		return raw[:len(raw)-1], 1_000_000_000
	case 't', 'T':
		return raw[:len(raw)-1], 1_000_000_000_000
	default:
		return raw, 1
	}
}

func parseStrictUnsignedDigits(s string) (uint64, error) {
	if s == "" || s[0] < '1' || s[0] > '9' {
		return 0, fmt.Errorf("invalid index literal %q", s)
	}
	if s[len(s)-1] == '_' {
		return 0, fmt.Errorf("trailing underscore in index %q", s)
	}
	var acc uint64
	prevUnderscore := false
	for i := range len(s) {
		ch := s[i]
		if ch == '_' {
			if prevUnderscore {
				return 0, fmt.Errorf("consecutive underscores in index %q", s)
			}
			prevUnderscore = true
			continue
		}
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("invalid character %q in index %q", ch, s)
		}
		prevUnderscore = false
		hi, lo := bits.Mul64(acc, 10)
		if hi != 0 {
			return 0, fmt.Errorf("index overflow in %q", s)
		}
		next, carry := bits.Add64(lo, uint64(ch-'0'), 0)
		if carry != 0 {
			return 0, fmt.Errorf("index overflow in %q", s)
		}
		acc = next
	}
	return acc, nil
}

// ParseList parses a comma-separated list of distinct Fibonacci indices ("n1,n2,...").
func ParseList(raw string) ([]uint64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty list")
	}
	parts := strings.Split(s, ",")
	out := make([]uint64, 0, len(parts))
	seen := make(map[uint64]bool, len(parts))
	for _, p := range parts {
		n, err := ParseIndex(strings.TrimSpace(p))
		if err != nil {
			return nil, fmt.Errorf("invalid list element %q: %w", p, err)
		}
		if seen[n] {
			return nil, fmt.Errorf("duplicate index %d in list", n)
		}
		seen[n] = true
		out = append(out, n)
	}
	return out, nil
}

// ParseRange parses a contiguous inclusive Fibonacci range "A..B".
func ParseRange(raw string) (start, end uint64, err error) {
	s := strings.TrimSpace(raw)
	left, right, ok := strings.Cut(s, "..")
	if !ok || strings.Contains(right, "..") {
		return 0, 0, fmt.Errorf("invalid range %q (expected A..B)", raw)
	}
	start, err = ParseIndex(left)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range start %q: %w", left, err)
	}
	end, err = ParseIndex(right)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid range end %q: %w", right, err)
	}
	if end < start {
		return 0, 0, fmt.Errorf("invalid range %q: end < start", raw)
	}
	return start, end, nil
}

// ExpandRange expands an inclusive range [start, end] when its term count is <= maxTerms.
func ExpandRange(start, end uint64, maxTerms int) ([]uint64, error) {
	if end < start {
		return nil, fmt.Errorf("invalid range %d..%d: end < start", start, end)
	}
	if maxTerms <= 0 {
		return nil, errors.New("maxTerms must be positive")
	}
	span := end - start
	if span >= uint64(maxTerms) {
		return nil, fmt.Errorf("range %d..%d has %d terms, exceeding max %d", start, end, span+1, maxTerms)
	}
	out := make([]uint64, 0, min(maxTerms, 64))
	for cur := start; ; cur++ {
		out = append(out, cur)
		if cur == end {
			break
		}
	}
	return out, nil
}

// EstimateBitlenExact computes the exact bit length of F(n) in O(1) using
// 128-bit fixed-point integer arithmetic (no float64).
func EstimateBitlenExact(n uint64) uint64 {
	switch n {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3:
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, q0 := bits.Mul64(n, log2PhiLo)
	w1, c1 := bits.Add64(p1, q1, 0)
	w2 := p2 + c1
	_, b0 := bits.Sub64(q0, fracHalfLog2FiveLo, 0)
	_, b1 := bits.Sub64(w1, fracHalfLog2FiveHi, b0)
	return w2 - b1
}

// LimbsCount returns the number of 64-bit limbs required for bitlen bits.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// EstimateFIBCBytes computes the exact canonical FIBC v1 frame size for F(n).
func EstimateFIBCBytes(n uint64) uint64 {
	limbs := LimbsCount(EstimateBitlenExact(n))
	return satAdd64(fibcHeaderBytes, satMul64(limbs, 8))
}

// EstimateDecimalDigits returns an O(1) 128-bit integer estimate of the decimal
// digit count of an integer with bitlen bits (no float64).
func EstimateDecimalDigits(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 1
	}
	hi, _ := bits.Mul64(bitlen, log10TwoQ64)
	return satAdd64(hi, 1)
}

// EstimateCPURAMBytes estimates conservative working RAM for fibcalc on F(n),
// mirroring CPU/internal/fib/budget.go (EstimateMemory 2-regime
// sequential NTT model anchored at cpuNTTBudgetKneeBytes = 1536 MiB; above the
// knee it bounds Compact mode <= 40 GiB at F(100B)).
func EstimateCPURAMBytes(n uint64) uint64 {
	bitlen := EstimateBitlenExact(n)
	wordsPerFib := bitlen/64 + 1
	bytesPerFib := satMul64(wordsPerFib, 8)

	var stateBytes, fftBytes, overheadLin uint64
	if bytesPerFib < cpuNTTBudgetKneeBytes {
		stateBytes = satMul64(bytesPerFib, cpuStateMultiplier)
		fftBytes = satMul64(bytesPerFib, cpuFFTBufferMultiplier)
		overheadLin = satMul64(bytesPerFib, cpuOverheadLinearMult)
	} else {
		stateBytes = max(satMul64(cpuNTTBudgetKneeBytes, cpuStateMultiplier), satMul64(bytesPerFib, cpuNTTStateMultiplier))
		fftBytes = max(satMul64(cpuNTTBudgetKneeBytes, cpuFFTBufferMultiplier), satMul64(bytesPerFib, cpuNTTFFTMultiplier))
		overheadLin = satMul64(cpuNTTBudgetKneeBytes, cpuOverheadLinearMult)
	}
	cacheBytes := min(satMul64(bytesPerFib, cpuCacheMultiplier), cpuCacheMaxBytes)
	poolWarmBytes := min(satMul64(bytesPerFib, cpuOverheadPoolWarmMult), cpuOverheadPoolWarmMax)
	overheadBytes := satAdd64(overheadLin, poolWarmBytes)
	if n > cpuR0MaxIndex {
		overheadBytes = satAdd64(overheadBytes, cpuBaselineRAM)
	}
	return satAdd64(satAdd64(satAdd64(stateBytes, fftBytes), cacheBytes), overheadBytes)
}

func satMul64(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

func satAdd64(a, b uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return math.MaxUint64
	}
	return sum
}
