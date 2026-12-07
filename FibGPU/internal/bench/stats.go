package bench

import (
	"math"
	"slices"
)

// Stats holds summary latency metrics in milliseconds.
type Stats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

// ComputeStats calculates min, median, nearest-rank p95, and max over samples.
// Median uses sorted[R/2] for odd R and the mean of the two middle elements for even R.
// P95 uses 0-indexed nearest-rank sorted[ceil(0.95*R)-1] (PRD 5.2 / ADR-0001 D8).
func ComputeStats(samples []float64) Stats {
	r := len(samples)
	if r == 0 {
		return Stats{}
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)

	var median float64
	if r%2 == 1 {
		median = sorted[r/2]
	} else {
		median = (sorted[r/2-1] + sorted[r/2]) / 2.0
	}

	p95Idx := int(math.Ceil(0.95*float64(r))) - 1
	p95Idx = max(0, min(p95Idx, r-1))

	return Stats{
		Min:    sorted[0],
		Median: median,
		P95:    sorted[p95Idx],
		Max:    sorted[r-1],
	}
}
