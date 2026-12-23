package orchestration

import (
	"math"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
)

const maxETADuration = 24 * time.Hour

// ProgressAggregator manages multi-calculator progress aggregation with ETA
// estimation: it keeps the latest fraction reported by each calculator,
// averages them, and applies time-based smoothing to produce a stable ETA.
//
// Both CLI and TUI use this type so that aggregation, smoothing, and ETA
// computation are not duplicated across UI layers.
//
// ProgressAggregator is NOT thread-safe. It is designed to be accessed from a
// single consumer goroutine that reads from the progress channel.
type ProgressAggregator struct {
	progresses []float64 // latest fraction per calculator, indexed by CalculatorIndex

	// ETA computation state.
	startTime    time.Time
	lastUpdate   time.Time
	lastProgress float64
	progressRate float64 // smoothed progress rate (progress per second)
}

// NewProgressAggregator creates a new aggregator for the given number
// of calculators. Returns nil if numCalculators <= 0.
func NewProgressAggregator(numCalculators int) *ProgressAggregator {
	if numCalculators <= 0 {
		return nil
	}
	now := time.Now()
	return &ProgressAggregator{
		progresses: make([]float64, numCalculators),
		startTime:  now,
		lastUpdate: now,
	}
}

// AggregatedProgress holds the result of processing a single progress update.
type AggregatedProgress struct {
	// CalculatorIndex is the index of the calculator that sent the update.
	CalculatorIndex int
	// Value is the raw progress value from the update (0.0 to 1.0).
	Value float64
	// AverageProgress is the aggregated average across all calculators.
	AverageProgress float64
	// ETA is the estimated time remaining based on smoothed progress rate.
	ETA time.Duration
}

// Update processes a single progress update and returns the aggregated result.
// It refreshes the smoothed progress rate using exponential smoothing so the
// ETA stays stable even when updates arrive at irregular intervals. Updates
// carrying an out-of-range CalculatorIndex are ignored.
func (a *ProgressAggregator) Update(update progress.ProgressUpdate) AggregatedProgress {
	i := update.CalculatorIndex
	if i < 0 || i >= len(a.progresses) || math.IsNaN(update.Value) || math.IsInf(update.Value, 0) {
		avg := a.CalculateAverage()
		return AggregatedProgress{
			CalculatorIndex: update.CalculatorIndex,
			Value:           update.Value,
			AverageProgress: avg,
			ETA:             capETA(a.progressRate, avg),
		}
	}
	val := update.Value
	if val < 0 {
		val = 0
	} else if val > 1 {
		val = 1
	}
	a.progresses[i] = val
	avg := a.CalculateAverage()
	eta := a.recomputeETA(avg)

	return AggregatedProgress{
		CalculatorIndex: update.CalculatorIndex,
		Value:           val,
		AverageProgress: avg,
		ETA:             eta,
	}
}

// recomputeETA refreshes the smoothed progress rate and returns the resulting
// ETA. It requires some elapsed time and progress before producing a
// meaningful estimate, uses 70/30 exponential smoothing, and caps the ETA at
// 24h.
//
// The fraction parameter is named frac, not progress: the latter shadows the
// imported internal/progress package (gocritic importShadow).
func (a *ProgressAggregator) recomputeETA(frac float64) time.Duration {
	now := time.Now()
	elapsed := now.Sub(a.startTime)

	// Need some elapsed time and progress to make meaningful estimates.
	if elapsed < 100*time.Millisecond || frac <= 0.001 {
		a.lastUpdate = now
		a.lastProgress = frac
		return 0
	}

	// Calculate instantaneous rate if enough time has passed.
	timeSinceUpdate := now.Sub(a.lastUpdate).Seconds()
	if timeSinceUpdate > 0.05 { // At least 50ms between updates.
		progressDelta := frac - a.lastProgress
		if progressDelta > 0 {
			instantRate := progressDelta / timeSinceUpdate

			// Exponential smoothing: 70% old rate, 30% new rate.
			if a.progressRate > 0 {
				a.progressRate = 0.7*a.progressRate + 0.3*instantRate
			} else {
				// First meaningful rate calculation - use simple estimation.
				a.progressRate = frac / elapsed.Seconds()
			}
		}

		a.lastUpdate = now
		a.lastProgress = frac
	}

	return capETA(a.progressRate, frac)
}

// CalculateAverage returns the current average progress across all tracked
// calculators without updating. Useful for periodic refresh between updates
// (e.g., CLI ticker).
func (a *ProgressAggregator) CalculateAverage() float64 {
	var total float64
	for _, p := range a.progresses {
		total += p
	}
	return total / float64(len(a.progresses))
}

// GetETA returns the current ETA estimate without updating progress.
// Useful for periodic refresh between updates (e.g., CLI ticker).
func (a *ProgressAggregator) GetETA() time.Duration {
	return capETA(a.progressRate, a.CalculateAverage())
}

// IsMultiCalculator returns true if tracking more than one calculator.
func (a *ProgressAggregator) IsMultiCalculator() bool {
	return len(a.progresses) > 1
}

// DrainChannel reads all updates from the channel without processing.
// Use this when numCalculators <= 0 and updates should be discarded.
func DrainChannel(progressChan <-chan progress.ProgressUpdate) {
	for range progressChan {
	}
}

// capETA converts a smoothed rate + progress fraction into a remaining
// duration, capped at 24h. Returns 0 when the estimate is not yet meaningful.
// frac, not progress: see recomputeETA (gocritic importShadow).
func capETA(rate, frac float64) time.Duration {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 ||
		math.IsNaN(frac) || math.IsInf(frac, 0) || frac >= 1.0 {
		return 0
	}
	if frac < 0 {
		frac = 0
	}
	remaining := 1.0 - frac
	etaSec := remaining / rate
	if math.IsNaN(etaSec) || math.IsInf(etaSec, 0) || etaSec >= maxETADuration.Seconds() {
		return maxETADuration
	}
	return time.Duration(etaSec * float64(time.Second))
}
