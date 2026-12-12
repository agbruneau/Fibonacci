package config

import (
	"math"
	"math/bits"
	"strconv"
	"strings"
)

const (
	// log10TwoQ64 = floor(log10(2) * 2^64).
	log10TwoQ64 uint64 = 0x4d104d427de7fbcc
)

// ComputeIndicatorsO1 computes O(1) mathematical and throughput indicators directly from
// Fibonacci index n, exact bitlen, and duration in milliseconds without base-10 conversion.
// This Q64 formula is the single Go source of truth shared across all local targets.
func ComputeIndicatorsO1(n, bitlen uint64, durationMS float64) IndicatorsO1 {
	ind := IndicatorsO1{
		NMod3Even:     n%3 == 0,
		DoublingSteps: bits.Len64(n),
	}

	if bitlen == 0 {
		ind.EstimatedDigits = 1
	} else {
		exp10, _ := bits.Mul64(bitlen-1, log10TwoQ64)
		ind.EstimatedDigits = exp10 + 1
	}

	if n >= 3 && bitlen > 0 {
		// Asymptotic Binet bitlen: n*log2(phi) - 0.5*log2(5) + 1.
		expectedBitlen := float64(n)*math.Log2(math.Phi) - 0.5*math.Log2(5.0) + 1.0
		dev := math.Abs(float64(bitlen)-expectedBitlen) / float64(bitlen)
		if !math.IsNaN(dev) && !math.IsInf(dev, 0) {
			ind.GoldenRatioDeviation = dev
		}
	}

	if durationMS > 0 {
		sec := durationMS / 1000.0
		ind.BitsPerSec = float64(bitlen) / sec
		ind.DigitsPerSec = float64(ind.EstimatedDigits) / sec
		ind.StepsPerSec = float64(ind.DoublingSteps) / sec
	}

	return ind
}

// AttachIndicatorsO1 populates res.IndicatorsO1 using ComputeIndicatorsO1 when res
// succeeded, has a valid positive Bitlen, and a resolvable Fibonacci index N.
func AttachIndicatorsO1(res *TargetExecutionResult, nStr string) {
	if res == nil || res.Status != JobStateSucceeded || res.IndicatorsO1 != nil {
		return
	}
	bitlenStr := strings.TrimSpace(res.Bitlen)
	if bitlenStr == "" {
		return
	}
	bitlen, err := strconv.ParseUint(bitlenStr, 10, 64)
	if err != nil || bitlen == 0 {
		return
	}

	candidateN := strings.TrimSpace(nStr)
	if candidateN == "" && res.FirstFramePreview != nil && res.FirstFramePreview.Bitlen == bitlenStr {
		candidateN = strings.TrimSpace(res.FirstFramePreview.N)
	}
	if candidateN == "" && res.LastFramePreview != nil && res.LastFramePreview.Bitlen == bitlenStr {
		candidateN = strings.TrimSpace(res.LastFramePreview.N)
	}
	if candidateN == "" {
		return
	}
	n, err := strconv.ParseUint(candidateN, 10, 64)
	if err != nil {
		return
	}

	var durationMS float64
	if res.ComputeMS != nil && *res.ComputeMS > 0 {
		durationMS = *res.ComputeMS
	} else if res.WallMS > 0 {
		durationMS = res.WallMS
	}

	ind := ComputeIndicatorsO1(n, bitlen, durationMS)
	res.IndicatorsO1 = &ind
}
