package fibcpu

import (
	"math"
	"math/bits"
)

const (
	// log10TwoQ64 = floor(log10(2) * 2^64).
	log10TwoQ64 uint64 = 0x4d104d427de7fbcc
)

// IndicatorsO1 holds O(1) mathematical and throughput metrics derived from
// (n, bitlen, compute_ms) without converting F(n) to base 10 (PRD FR-CPU-03).
type IndicatorsO1 struct {
	N                    uint64  `json:"n"`
	Bitlen               uint64  `json:"bitlen"`
	EstimatedDigits      uint64  `json:"estimated_digits"`
	GoldenRatioDeviation float64 `json:"golden_ratio_deviation"`
	IsEven               bool    `json:"is_even"` // F(n) is even iff n % 3 == 0
	DoublingSteps        int     `json:"doubling_steps"`
	BitsPerSec           float64 `json:"bits_per_sec"`
	DigitsPerSec         float64 `json:"digits_per_sec"`
	StepsPerSec          float64 `json:"steps_per_sec"`
}

// ComputeIndicatorsO1 computes O(1) FibCPU summary indicators directly from
// index n, exact bitlen, and compute duration in milliseconds.
func ComputeIndicatorsO1(n, bitlen uint64, computeMS float64) IndicatorsO1 {
	ind := IndicatorsO1{
		N:             n,
		Bitlen:        bitlen,
		IsEven:        n%3 == 0,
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

	if computeMS > 0 {
		sec := computeMS / 1000.0
		ind.BitsPerSec = float64(bitlen) / sec
		ind.DigitsPerSec = float64(ind.EstimatedDigits) / sec
		ind.StepsPerSec = float64(ind.DoublingSteps) / sec
	}

	return ind
}
