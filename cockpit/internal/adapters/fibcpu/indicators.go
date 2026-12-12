package fibcpu

import "github.com/agbruneau/Fibonacci/cockpit/internal/config"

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

// ComputeIndicatorsO1 delegates to config.ComputeIndicatorsO1 (exact Q64 single
// source of truth) so FibCPU and all other local targets share one formula.
func ComputeIndicatorsO1(n, bitlen uint64, computeMS float64) IndicatorsO1 {
	c := config.ComputeIndicatorsO1(n, bitlen, computeMS)
	return IndicatorsO1{
		N:                    n,
		Bitlen:               bitlen,
		EstimatedDigits:      c.EstimatedDigits,
		GoldenRatioDeviation: c.GoldenRatioDeviation,
		IsEven:               c.NMod3Even,
		DoublingSteps:        c.DoublingSteps,
		BitsPerSec:           c.BitsPerSec,
		DigitsPerSec:         c.DigitsPerSec,
		StepsPerSec:          c.StepsPerSec,
	}
}
