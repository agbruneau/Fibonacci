package fib

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"
)

const addressBits = 32 + (bits.UintSize-32)/2

// AddressableHeapBytes is the maximum Go heap addressable on this target.
const AddressableHeapBytes uint64 = 1 << addressBits

// MemoryEstimate holds the component-wise memory estimate for a calculation.
type MemoryEstimate struct {
	StateBytes     uint64
	FFTBufferBytes uint64
	CacheBytes     uint64
	OverheadBytes  uint64
	TotalBytes     uint64
}

const (
	stateMultiplier                   = 6
	fftBufferMultiplier               = 10
	cacheMultiplier                   = 48
	cacheMaxBytes              uint64 = 512 << 20
	overheadLinearMultiplier          = 2
	overheadPoolWarmMultiplier        = 114
	overheadPoolWarmMaxBytes   uint64 = 768 << 20
	nttStateMultiplier                = 1
	nttFFTMultiplier                  = 3
	baselineBytes              uint64 = 10 << 20
)

// BitsFor returns the approximate bit length of F(n).
func BitsFor(n uint64) float64 {
	return float64(n) * GrowthFactor
}

// IsAddressable reports whether est fits within the target's addressable heap.
func IsAddressable(est MemoryEstimate) bool {
	return est.TotalBytes <= AddressableHeapBytes
}

// EstimateMemory estimates the memory required to compute F(n) using the
// two-regime Fermat/NTT safety-bound envelope.
func EstimateMemory(n uint64) MemoryEstimate {
	bitsPerFib := BitsFor(n)
	limbsPerFib := uint64(bitsPerFib/64) + 1
	bytesPerFib := satMul(limbsPerFib, 8)

	var stateBytes, fftBytes, overheadLin uint64
	if bytesPerFib < NTTBudgetKneeBytes {
		stateBytes = satMul(bytesPerFib, stateMultiplier)
		fftBytes = satMul(bytesPerFib, fftBufferMultiplier)
		overheadLin = satMul(bytesPerFib, overheadLinearMultiplier)
	} else {
		stateBytes = max(satMul(NTTBudgetKneeBytes, stateMultiplier), satMul(bytesPerFib, nttStateMultiplier))
		fftBytes = max(satMul(NTTBudgetKneeBytes, fftBufferMultiplier), satMul(bytesPerFib, nttFFTMultiplier))
		overheadLin = satMul(NTTBudgetKneeBytes, overheadLinearMultiplier)
	}

	cacheBytes := min(satMul(bytesPerFib, cacheMultiplier), cacheMaxBytes)
	poolWarmBytes := min(satMul(bytesPerFib, overheadPoolWarmMultiplier), overheadPoolWarmMaxBytes)
	overheadBytes := satAdd(overheadLin, poolWarmBytes)
	if n > MaxFibUint64 {
		overheadBytes = satAdd(overheadBytes, baselineBytes)
	}

	total := satAdd(satAdd(satAdd(stateBytes, fftBytes), cacheBytes), overheadBytes)
	return MemoryEstimate{
		StateBytes:     stateBytes,
		FFTBufferBytes: fftBytes,
		CacheBytes:     cacheBytes,
		OverheadBytes:  overheadBytes,
		TotalBytes:     total,
	}
}

// CanCalculate reports whether F(n) fits in the target address space and
// within memLimitBytes (when memLimitBytes > 0).
func CanCalculate(n, memLimitBytes uint64) (bool, MemoryEstimate) {
	est := EstimateMemory(n)
	if !IsAddressable(est) {
		return false, est
	}
	if memLimitBytes == 0 {
		return true, est
	}
	return est.TotalBytes <= memLimitBytes, est
}

// ParseMemoryLimit parses a human-readable byte limit (e.g. "8G", "512M", "2T").
func ParseMemoryLimit(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty memory limit")
	}

	multiplier := uint64(1)
	switch s[len(s)-1] {
	case 'K', 'k':
		multiplier = 1024
		s = s[:len(s)-1]
	case 'M', 'm':
		multiplier = 1024 * 1024
		s = s[:len(s)-1]
	case 'G', 'g':
		multiplier = 1024 * 1024 * 1024
		s = s[:len(s)-1]
	case 'T', 't':
		multiplier = 1024 * 1024 * 1024 * 1024
		s = s[:len(s)-1]
	}

	val, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) {
			err = numErr.Err
		}
		return 0, fmt.Errorf("want a whole number of bytes with an optional K, M, G or T suffix (%w)", err)
	}
	return satMul(val, multiplier), nil
}

// FormatBytes formats a byte count using binary IEC suffixes (B..TB).
func FormatBytes(b uint64) string {
	switch {
	case b >= 1024*1024*1024*1024:
		return fmt.Sprintf("%.1f TB", float64(b)/(1024*1024*1024*1024))
	case b >= 1024*1024*1024:
		return fmt.Sprintf("%.1f GB", float64(b)/(1024*1024*1024))
	case b >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(b)/(1024*1024))
	case b >= 1024:
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

// FormatMemoryEstimate formats all components of est as a single summary string.
func FormatMemoryEstimate(est MemoryEstimate) string {
	return fmt.Sprintf("State: %s, FFT: %s, Cache: %s, Overhead: %s, Total: %s",
		FormatBytes(est.StateBytes),
		FormatBytes(est.FFTBufferBytes),
		FormatBytes(est.CacheBytes),
		FormatBytes(est.OverheadBytes),
		FormatBytes(est.TotalBytes))
}

// EstimateFIBCBytes returns the canonical FIBC v1 frame size in bytes for F(n),
// saturating on overflow.
func EstimateFIBCBytes(n uint64) uint64 {
	if n == 0 {
		return 24
	}
	bitsPerFib := BitsFor(n)
	limbs := uint64(bitsPerFib/64) + 1
	return satAdd(24, satMul(limbs, 8))
}

// EstimateLUCCBytes returns the canonical LUCC v1 frame size in bytes for L(n),
// saturating on overflow. L(0) = 2 occupies 1 limb (32 bytes total).
func EstimateLUCCBytes(n uint64) uint64 {
	if n == 0 {
		return 32
	}
	bitsPerLucas := BitsFor(n)
	limbs := uint64(bitsPerLucas/64) + 1
	return satAdd(24, satMul(limbs, 8))
}

// EstimateFIBCRangeBytes returns an upper-bound byte estimate for a contiguous
// FIBC v1 stream covering [start, end], saturating on overflow.
func EstimateFIBCRangeBytes(start, end uint64) uint64 {
	if end < start {
		return 0
	}
	count := uint64(math.MaxUint64)
	if start != 0 || end != math.MaxUint64 {
		count = end - start + 1
	}
	avgBits := (BitsFor(start) + BitsFor(end)) / 2
	var avgLimbs uint64
	if end > 0 {
		avgLimbs = uint64(avgBits/64) + 1
	}
	perFrame := satAdd(24, satMul(avgLimbs, 8))
	return satMul(count, perFrame)
}

func satMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
}

func satAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}
