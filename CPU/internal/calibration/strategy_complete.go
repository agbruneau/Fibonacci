// CompleteStrategy: full-sweep tier of the calibration orchestrator.
// It wraps calibrationRunner (runner.go) and exercises each candidate
// threshold against the real fibonacci.Calculator.

package calibration

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/clock"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
)

// ErrMissingFastCalculator is returned by CompleteStrategy.Calibrate
// when opts.CalculatorRegistry does not contain a "fast" entry.
// AutoCalibrateWithProfile guards against this case earlier, but the
// strategy reports it explicitly so callers exercising it directly
// (e.g. tests) get a clear failure mode rather than a nil-deref panic.
var ErrMissingFastCalculator = errors.New("calibration: 'fast' calculator missing from registry")

// ErrNoUsefulResults is returned when every candidate threshold timed
// out or errored, leaving CompleteStrategy with no signal to report.
// The orchestrator surfaces this as a calibration failure (ok=false)
// to the caller.
var ErrNoUsefulResults = errors.New("calibration: no usable timings collected")

// CompleteStrategy runs the runner-based threshold sweep: it walks the
// parallel/FFT/Strassen candidate sets (quick for parallel & Strassen,
// comprehensive for FFT; adaptive.go) and times each one against the real
// fibonacci.Calculator, picking the best timing per dimension. It is slower
// than FastStrategy by construction — it times real F(n) computations across
// three candidate sets instead of bigfft micro-benchmarks — but provides the
// authoritative value recorded with full confidence (1.0). The sweep records
// its wall-clock duration in CalibrationProfile.CalibrationTime (rounded to
// milliseconds) so profiles produced by CompleteStrategy carry a non-empty
// timing even when invoked directly without persistCalibrationProfile.
type CompleteStrategy struct{}

// NewCompleteStrategy returns a ready-to-use CompleteStrategy.
// Stateless; constructor mirrors NewFastStrategy.
func NewCompleteStrategy() *CompleteStrategy { return &CompleteStrategy{} }

// Name implements CalibrationStrategy.
func (CompleteStrategy) Name() string { return "complete" }

// Calibrate implements CalibrationStrategy.
//
// The behavior matches the legacy runFullCalibration helper exactly:
//   - require a "fast" calculator in opts.CalculatorRegistry;
//   - sweep parallel, then FFT (using the discovered parallel value),
//     then optionally Strassen if "matrix" is registered;
//   - if every dimension timed out, fail with ErrNoUsefulResults so the
//     orchestrator can return ok=false to the caller;
//   - otherwise, package the discovered values into a *CalibrationProfile
//     with Confidence=1.0.
//
// Persistence (SaveProfile) and end-user "Auto-calibration: ..." output
// remain the orchestrator's responsibility — the strategy stays a pure
// measurement step.
func (s CompleteStrategy) Calibrate(ctx context.Context, opts StrategyOptions) (*CalibrationProfile, Confidence, error) {
	fastCalc := opts.CalculatorRegistry["fast"]
	if fastCalc == nil {
		return nil, 0, ErrMissingFastCalculator
	}

	start := clock.Now()
	runner := newCalibrationRunner(ctx, opts.BaseConfig.Timeout)
	base := opts.BaseConfig

	// Single warm-up pass so the first candidate does not absorb cold pool /
	// cache startup latency.
	if ctx.Err() == nil {
		_, _ = runner.runTrial(fastCalc, fibonacci.Options{
			ParallelThreshold: base.Threshold,
			FFTThreshold:      base.FFTThreshold,
		})
	}

	bestPar, bestParDur, parRounds := runner.findBest(fastCalc, GenerateQuickParallelThresholds(), base.Threshold,
		func(t int) fibonacci.Options { return fibonacci.Options{ParallelThreshold: t} })
	bestFFT, bestFFTDur, fftRounds := runner.findBest(fastCalc, GenerateFFTThresholds(), base.FFTThreshold,
		func(t int) fibonacci.Options { return fibonacci.Options{ParallelThreshold: bestPar, FFTThreshold: t} })

	bestStrassen, bestStrassenDur, strassenRounds := base.StrassenThreshold, noTiming, 0
	if matCalc := opts.CalculatorRegistry["matrix"]; matCalc != nil {
		bestStrassen, bestStrassenDur, strassenRounds = runner.findBest(matCalc, GenerateQuickStrassenThresholds(), base.StrassenThreshold,
			func(t int) fibonacci.Options {
				return fibonacci.Options{
					ParallelThreshold: bestPar,
					FFTThreshold:      bestFFT,
					StrassenThreshold: t,
				}
			})
	}

	// applyCalibrationResults already encodes the "at least one dimension
	// produced a real timing" rule via its maxDuration sentinel check;
	// reuse it here so the legacy fallback semantics are preserved.
	updated, ok := applyCalibrationResults(opts.BaseConfig, bestPar, bestParDur, bestFFT, bestFFTDur, bestStrassen, bestStrassenDur)
	if !ok {
		return nil, 0, ErrNoUsefulResults
	}

	trials := runner.trials
	measuredDims := 0
	minRounds := trials
	if bestParDur != noTiming {
		measuredDims++
		minRounds = min(minRounds, parRounds)
	}
	if bestFFTDur != noTiming {
		measuredDims++
		minRounds = min(minRounds, fftRounds)
	}
	if bestStrassenDur != noTiming {
		measuredDims++
		minRounds = min(minRounds, strassenRounds)
	}
	conf := math.Round(((float64(measuredDims)/3.0)*(float64(minRounds)/float64(trials)))*100) / 100

	profile := NewProfile()
	profile.OptimalParallelThreshold = updated.Threshold
	profile.OptimalFFTThreshold = updated.FFTThreshold
	profile.OptimalStrassenThreshold = updated.StrassenThreshold
	profile.CalibrationN = CalibrationN
	profile.CalibrationTime = clock.Since(start).Round(time.Millisecond).String()
	profile.Confidence = conf

	return profile, Confidence(conf), nil
}
