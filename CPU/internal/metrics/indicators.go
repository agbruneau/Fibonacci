package metrics

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"time"
)

// Indicators holds O(1) performance and mathematical metrics of a Fibonacci
// computation. During execution, performance indicators are estimated from
// progress; after completion, all indicators are derived in O(1) from the
// result bit length and index without scanning result limbs.
type Indicators struct {
	// Performance
	BitsPerSecond   float64 // bits of result produced per second
	DigitsPerSecond float64 // estimated decimal digits produced per second
	DoublingSteps   int     // number of doubling iterations ≈ log₂(n), i.e. bits.Len64(n) ∈ [0, 64]
	StepsPerSecond  float64 // doubling steps executed per second

	// Mathematical (only available after calculation completes)
	GoldenRatioDeviation float64 // % deviation of actual bitLen vs theoretical n·log₂(φ)
	IsEven               bool    // true when F(n) is even (iff 3 | n)
}

// log2Phi is log₂(φ) where φ = (1+√5)/2 ≈ 1.6180339887.
// By Binet's formula, F(n) ≈ φⁿ/√5, so log₂(F(n)) ≈ n·log₂(φ) - log₂(√5)
// (a constant ≈ 1.161-bit offset whose relative deviation vanishes as O(1/n)).
var log2Phi = math.Log2(math.Phi)

// ComputeLive estimates indicators from progress data during execution.
// Performance metrics are derived from the theoretical result size (n·log₂(φ))
// scaled by progress.
func ComputeLive(n uint64, progress float64, elapsed time.Duration) *Indicators {
	if elapsed <= 0 || math.IsNaN(progress) || math.IsInf(progress, 0) || progress <= 0 || n <= 1 {
		return &Indicators{
			DoublingSteps: bits.Len64(n),
			IsEven:        n%3 == 0,
		}
	}
	if progress > 1.0 {
		progress = 1.0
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

// Compute calculates all indicators from a completed Fibonacci result in O(1)
// time using only result.BitLen() and n, with zero limb scans or base-10
// conversions.
func Compute(result *big.Int, n uint64, duration time.Duration) *Indicators {
	if result == nil {
		return &Indicators{}
	}

	bitLen := result.BitLen()
	doublingSteps := bits.Len64(n)

	ind := &Indicators{
		DoublingSteps: doublingSteps,
		IsEven:        n%3 == 0,
	}

	if duration > 0 {
		seconds := duration.Seconds()
		estimatedDigits := float64(bitLen) * math.Log10(2)
		ind.BitsPerSecond = float64(bitLen) / seconds
		ind.DigitsPerSecond = estimatedDigits / seconds
		ind.StepsPerSecond = float64(doublingSteps) / seconds
	}

	// Golden ratio deviation: compare actual bitLen to theoretical n·log₂(φ)
	if n > 1 {
		theoretical := float64(n) * log2Phi
		ind.GoldenRatioDeviation = math.Abs(float64(bitLen)-theoretical) / theoretical * 100
	}

	return ind
}

// FormatBitsPerSecond formats a bits/s value with appropriate unit suffix.
func FormatBitsPerSecond(bps float64) string {
	if math.IsNaN(bps) || math.IsInf(bps, 0) || bps < 0 {
		return "0 bit/s"
	}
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
	if math.IsNaN(dps) || math.IsInf(dps, 0) || dps < 0 {
		return "0 digits/s"
	}
	switch {
	case dps >= 1e9:
		return fmt.Sprintf("%.2f G digits/s", dps/1e9)
	case dps >= 1e6:
		return fmt.Sprintf("%.2f M digits/s", dps/1e6)
	case dps >= 1e3:
		return fmt.Sprintf("%.2f K digits/s", dps/1e3)
	default:
		return fmt.Sprintf("%.0f digits/s", dps)
	}
}
