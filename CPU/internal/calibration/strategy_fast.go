// FastStrategy: micro-benchmark-driven tier of the calibration
// orchestrator. It wraps (*MicroBenchmark).RunQuick (microbench.go) and packages
// its ThresholdResults into a *CalibrationProfile so the orchestrator
// can treat it interchangeably with CompleteStrategy.

package calibration

import (
	"context"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/config"
)

// FastStrategy estimates thresholds via the in-process micro-benchmarks
// in microbench.go. Its wall time is whatever those micro-benchmarks cost
// on the host — sub-second by construction (fixed, small candidate sets),
// but no figure is recorded in the repo; the actual duration of each run is
// reported in CalibrationProfile.CalibrationTime. It does not touch any
// fibonacci.Calculator: the multiplications it times go straight
// through bigfft, which is sufficient to derive the FFT crossover and
// the parallel crossover used as fallback when no cached profile is
// available.
//
// The Strassen threshold falls back to config.EstimateOptimalStrassenThreshold()
// when BaseConfig.StrassenThreshold <= 0 because micro-benchmarks intentionally
// do not exercise matrix multiplication; persisted profile.Confidence is capped
// at partialCalibrationConfidence (0.33) while the returned Confidence preserves
// results.Confidence for escalation decisions.
type FastStrategy struct {
	runQuick func(context.Context) (ThresholdResults, error)
}

// NewFastStrategy returns a ready-to-use FastStrategy. The type is
// stateless; the constructor exists for symmetry with
// NewCompleteStrategy and to keep call sites uniform.
func NewFastStrategy() *FastStrategy { return &FastStrategy{} }

// Name implements CalibrationStrategy.
func (FastStrategy) Name() string { return "fast" }

// Calibrate implements CalibrationStrategy.
//
// It runs (*MicroBenchmark).RunQuick, converts the produced ThresholdResults into
// a *CalibrationProfile (capping persisted Confidence at partialCalibrationConfidence
// while returning Confidence(results.Confidence) for escalation),
// and reports a single informational line through opts.Reporter. The wording of
// the historical "Quick calibration (..): ..." message is preserved; the color
// is now the adapter's decision (audit ARC-01).
//
// On context cancellation or micro-benchmark failure, Calibrate returns
// (nil, 0, err) so the orchestrator can escalate to CompleteStrategy.
func (s FastStrategy) Calibrate(ctx context.Context, opts StrategyOptions) (*CalibrationProfile, Confidence, error) {
	run := s.runQuick
	if run == nil {
		run = NewMicroBenchmark().RunQuick
	}
	results, err := run(ctx)
	if err != nil {
		return nil, 0, err
	}

	strassen := opts.BaseConfig.StrassenThreshold
	if strassen <= 0 {
		strassen = config.EstimateOptimalStrassenThreshold()
	}

	profile := NewProfile()
	profile.OptimalParallelThreshold = results.ParallelThreshold
	profile.OptimalFFTThreshold = results.FFTThreshold
	profile.OptimalStrassenThreshold = strassen
	profile.CalibrationN = CalibrationN
	profile.CalibrationTime = results.Duration.String()
	profile.Confidence = min(float64(results.Confidence), partialCalibrationConfidence)

	opts.Reporter.Notice("Quick calibration (%v): parallelism=%s, FFT=%s (confidence: %.0f%%)",
		results.Duration.Round(time.Millisecond),
		formatThresholdBits(profile.OptimalParallelThreshold),
		formatThresholdBits(profile.OptimalFFTThreshold),
		results.Confidence*100)

	return profile, Confidence(results.Confidence), nil
}
