package calibration

import (
	"context"
	"errors"
	"io"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// TestStrategyNames pins the human-facing names so log output stays
// stable; downstream tooling greps for these tokens.
func TestStrategyNames(t *testing.T) {
	t.Parallel()
	if got := NewFastStrategy().Name(); got != "fast" {
		t.Errorf("FastStrategy.Name() = %q, want %q", got, "fast")
	}
	if got := NewCompleteStrategy().Name(); got != "complete" {
		t.Errorf("CompleteStrategy.Name() = %q, want %q", got, "complete")
	}
}

// TestFastStrategy_Calibrate_ReturnsProfile checks that the fast tier
// runs without a calculator registry, returns a populated profile and
// a confidence in [0, 1].
func TestFastStrategy_Calibrate_ReturnsProfile(t *testing.T) {
	t.Parallel()

	out := &strings.Builder{}
	opts := StrategyOptions{
		BaseConfig: config.AppConfig{
			Threshold:         2048,
			FFTThreshold:      500000,
			StrassenThreshold: 256,
		},
		Reporter: newTestReporter(out),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	profile, conf, err := NewFastStrategy().Calibrate(ctx, opts)
	if err != nil {
		t.Fatalf("Fast.Calibrate err = %v, want nil", err)
	}
	if profile == nil {
		t.Fatal("Fast.Calibrate profile = nil, want non-nil")
	}
	if conf < 0 || conf > 1 {
		t.Errorf("Fast.Calibrate confidence = %v, want [0,1]", conf)
	}
	if profile.OptimalParallelThreshold == 0 {
		t.Error("Fast.Calibrate did not set OptimalParallelThreshold")
	}
	if profile.OptimalFFTThreshold == 0 {
		t.Error("Fast.Calibrate did not set OptimalFFTThreshold")
	}
	// Strassen must come from BaseConfig (micro-bench does not test it).
	if profile.OptimalStrassenThreshold != opts.BaseConfig.StrassenThreshold {
		t.Errorf("Fast.Calibrate OptimalStrassenThreshold = %d, want %d (from BaseConfig)",
			profile.OptimalStrassenThreshold, opts.BaseConfig.StrassenThreshold)
	}
	if !strings.Contains(out.String(), "Quick calibration") {
		t.Errorf("Fast.Calibrate output should mention 'Quick calibration'; got %q", out.String())
	}
}

// TestCompleteStrategy_Calibrate_ReturnsProfile uses the same
// MockCalculator already exercised by TestAutoCalibrate to confirm
// CompleteStrategy returns a fully-populated profile with
// confidence = 1.0.
func TestCompleteStrategy_Calibrate_ReturnsProfile(t *testing.T) {
	t.Parallel()

	registry := map[string]fibonacci.Calculator{
		"fast":   &MockCalculator{name: "fast"},
		"matrix": &MockCalculator{name: "matrix"},
	}

	opts := StrategyOptions{
		BaseConfig: config.AppConfig{
			Timeout:           1 * time.Second,
			Threshold:         4096,
			FFTThreshold:      750000,
			StrassenThreshold: 256,
		},
		CalculatorRegistry: registry,
		Reporter:           newTestReporter(io.Discard),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	profile, conf, err := NewCompleteStrategy().Calibrate(ctx, opts)
	if err != nil {
		t.Fatalf("Complete.Calibrate err = %v, want nil", err)
	}
	if profile == nil {
		t.Fatal("Complete.Calibrate profile = nil, want non-nil")
	}
	if conf != 1.0 {
		t.Errorf("Complete.Calibrate confidence = %v, want 1.0", conf)
	}
	if profile.Confidence != 1.0 {
		t.Errorf("Complete.Calibrate profile.Confidence = %v, want 1.0", profile.Confidence)
	}
	if profile.OptimalParallelThreshold == 0 {
		t.Error("Complete.Calibrate did not set OptimalParallelThreshold")
	}
}

// TestCompleteStrategy_Calibrate_MissingFastCalculator confirms the
// strategy fails fast (rather than panicking) when the required "fast"
// entry is absent. AutoCalibrateWithProfile guards against this case
// upstream, but the strategy reports it explicitly for direct callers.
func TestCompleteStrategy_Calibrate_MissingFastCalculator(t *testing.T) {
	t.Parallel()

	opts := StrategyOptions{
		BaseConfig:         config.AppConfig{Timeout: 1 * time.Second},
		CalculatorRegistry: map[string]fibonacci.Calculator{}, // no "fast"
		Reporter:           newTestReporter(io.Discard),
	}

	profile, conf, err := NewCompleteStrategy().Calibrate(context.Background(), opts)
	if !errors.Is(err, ErrMissingFastCalculator) {
		t.Errorf("Complete.Calibrate err = %v, want ErrMissingFastCalculator", err)
	}
	if profile != nil {
		t.Errorf("Complete.Calibrate profile = %v, want nil on error", profile)
	}
	if conf != 0 {
		t.Errorf("Complete.Calibrate confidence = %v, want 0 on error", conf)
	}
}

// TestCalibrationStrategy_InterfaceConformance is a compile-time
// guard that both implementations satisfy the interface.
func TestCalibrationStrategy_InterfaceConformance(t *testing.T) {
	t.Parallel()
	var _ CalibrationStrategy = (*FastStrategy)(nil)
	var _ CalibrationStrategy = (*CompleteStrategy)(nil)
}

type abbaMockCalc struct {
	mu    sync.Mutex
	calls []int
	fn    func(ctx context.Context, callIdx int, opts fibonacci.Options) (time.Duration, error)
}

func (a *abbaMockCalc) Name() string { return "abba" }

func (a *abbaMockCalc) Calculate(ctx context.Context, _ chan<- progress.ProgressUpdate, _ int, _ uint64, opts fibonacci.Options) (*big.Int, error) {
	a.mu.Lock()
	idx := len(a.calls)
	a.calls = append(a.calls, opts.ParallelThreshold)
	a.mu.Unlock()

	if a.fn != nil {
		d, err := a.fn(ctx, idx, opts)
		if err != nil {
			return nil, err
		}
		if d > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(d):
			}
		}
	}
	return big.NewInt(1), nil
}

func TestCompleteStrategy_ABBA3RoundsAndHonestConfidence(t *testing.T) {
	t.Parallel()

	t.Run("3 forward-backward interleaved rounds scored by median", func(t *testing.T) {
		t.Parallel()
		cands := []int{100, 200, 300}
		var calls []int
		trialIdx := make(map[int]int)
		calc := &abbaMockCalc{
			fn: func(_ context.Context, _ int, opts fibonacci.Options) (time.Duration, error) {
				calls = append(calls, opts.ParallelThreshold)
				idx := trialIdx[opts.ParallelThreshold]
				trialIdx[opts.ParallelThreshold] = idx + 1
				switch opts.ParallelThreshold {
				case 100:
					return 15 * time.Millisecond, nil
				case 200:
					// Round 1 outlier (60ms), median remains 4ms.
					if idx == 1 {
						return 60 * time.Millisecond, nil
					}
					return 4 * time.Millisecond, nil
				case 300:
					return 20 * time.Millisecond, nil
				}
				return 10 * time.Millisecond, nil
			},
		}

		runner := newCalibrationRunner(context.Background(), 5*time.Second)
		best, bestDur, rounds := runner.findBest(calc, cands, 999, func(th int) fibonacci.Options {
			return fibonacci.Options{ParallelThreshold: th}
		})

		wantOrder := []int{
			100, 200, 300, // round 0 forward
			300, 200, 100, // round 1 backward
			100, 200, 300, // round 2 forward
		}
		if !slices.Equal(calls, wantOrder) {
			t.Errorf("call order = %v, want %v", calls, wantOrder)
		}
		if rounds != 3 {
			t.Errorf("roundsCompleted = %d, want 3", rounds)
		}
		if best != 200 {
			t.Errorf("best = %d, want 200 (median should reject single-trial outlier)", best)
		}
		if bestDur >= 20*time.Millisecond {
			t.Errorf("bestDur = %v, want ~4ms median", bestDur)
		}
	})

	t.Run("stops cleanly near ctx deadline after at least 1 round", func(t *testing.T) {
		t.Parallel()
		cands := []int{100, 200, 300}
		calc := &abbaMockCalc{
			fn: func(_ context.Context, _ int, _ fibonacci.Options) (time.Duration, error) {
				return 25 * time.Millisecond, nil
			},
		}

		// Round 0 takes ~75ms; deadline of 120ms leaves ~45ms < 75ms, so round 1 must not start.
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		runner := newCalibrationRunner(ctx, 5*time.Second)
		best, bestDur, rounds := runner.findBest(calc, cands, 999, func(th int) fibonacci.Options {
			return fibonacci.Options{ParallelThreshold: th}
		})

		if rounds < 1 || rounds >= 3 {
			t.Errorf("roundsCompleted = %d, want in [1, 2] when stopping cleanly near deadline", rounds)
		}
		if bestDur == noTiming || best == 999 {
			t.Errorf("expected valid best result after >= 1 round, got best=%d bestDur=%v", best, bestDur)
		}
	})

	t.Run("honest confidence 1.0 for 3/3, 0.67 for 2/3, 0.33 for 1/3", func(t *testing.T) {
		t.Parallel()

		fastCalc := &abbaMockCalc{}
		matCalc := &abbaMockCalc{}

		// 3/3 dimensions x 3 rounds => 1.0
		opts3 := StrategyOptions{
			BaseConfig: config.AppConfig{Timeout: 5 * time.Second, Threshold: 4096, FFTThreshold: 220000, StrassenThreshold: 1024},
			CalculatorRegistry: map[string]fibonacci.Calculator{
				"fast":   fastCalc,
				"matrix": matCalc,
			},
			Reporter: newTestReporter(io.Discard),
		}
		p3, conf3, err := NewCompleteStrategy().Calibrate(context.Background(), opts3)
		if err != nil {
			t.Fatalf("3/3 Calibrate err = %v", err)
		}
		if conf3 != 1.0 || p3.Confidence != 1.0 {
			t.Errorf("3/3 confidence = (%v, %v), want (1.0, 1.0)", conf3, p3.Confidence)
		}

		// 2/3 dimensions (no "matrix" in registry) x 3 rounds => 0.67
		opts2 := StrategyOptions{
			BaseConfig:         config.AppConfig{Timeout: 5 * time.Second, Threshold: 4096, FFTThreshold: 220000, StrassenThreshold: 1024},
			CalculatorRegistry: map[string]fibonacci.Calculator{"fast": fastCalc},
			Reporter:           newTestReporter(io.Discard),
		}
		p2, conf2, err := NewCompleteStrategy().Calibrate(context.Background(), opts2)
		if err != nil {
			t.Fatalf("2/3 Calibrate err = %v", err)
		}
		if conf2 != 0.67 || p2.Confidence != 0.67 {
			t.Errorf("2/3 confidence = (%v, %v), want (0.67, 0.67)", conf2, p2.Confidence)
		}

		// 1/3 dimensions (FFT fails for all candidates, no "matrix") x 3 rounds => 0.33
		fftFailCalc := &abbaMockCalc{
			fn: func(_ context.Context, _ int, opts fibonacci.Options) (time.Duration, error) {
				if opts.FFTThreshold != 0 {
					return 0, errors.New("fft failure")
				}
				return 0, nil
			},
		}
		opts1 := StrategyOptions{
			BaseConfig:         config.AppConfig{Timeout: 5 * time.Second, Threshold: 4096, FFTThreshold: 220000, StrassenThreshold: 1024},
			CalculatorRegistry: map[string]fibonacci.Calculator{"fast": fftFailCalc},
			Reporter:           newTestReporter(io.Discard),
		}
		p1, conf1, err := NewCompleteStrategy().Calibrate(context.Background(), opts1)
		if err != nil {
			t.Fatalf("1/3 Calibrate err = %v", err)
		}
		if conf1 != 0.33 || p1.Confidence != 0.33 {
			t.Errorf("1/3 confidence = (%v, %v), want (0.33, 0.33)", conf1, p1.Confidence)
		}
	})
}

func TestFastStrategy_NonZeroStrassenAndCappedConfidence(t *testing.T) {
	t.Parallel()

	wantStrassen := config.EstimateOptimalStrassenThreshold()
	if wantStrassen <= 0 {
		t.Fatalf("EstimateOptimalStrassenThreshold() = %d, want > 0", wantStrassen)
	}

	// Deterministic check with high microbench confidence (0.8 >= 0.5 escalation bar):
	// persisted profile.Confidence must be capped at partialCalibrationConfidence (0.33),
	// while the returned Confidence preserves 0.8 (above 0.5 escalation threshold),
	// and BaseConfig.StrassenThreshold <= 0 falls back to EstimateOptimalStrassenThreshold().
	fs := &FastStrategy{
		runQuick: func(context.Context) (ThresholdResults, error) {
			return ThresholdResults{
				ParallelThreshold: 16384,
				FFTThreshold:      220000,
				Confidence:        0.8,
				Duration:          10 * time.Millisecond,
			}, nil
		},
	}
	profile, conf, err := fs.Calibrate(context.Background(), StrategyOptions{
		BaseConfig: config.AppConfig{StrassenThreshold: 0},
		Reporter:   newTestReporter(io.Discard),
	})
	if err != nil {
		t.Fatalf("FastStrategy.Calibrate err = %v", err)
	}
	if profile.OptimalStrassenThreshold != wantStrassen {
		t.Errorf("OptimalStrassenThreshold = %d, want %d", profile.OptimalStrassenThreshold, wantStrassen)
	}
	if profile.Confidence != partialCalibrationConfidence {
		t.Errorf("persisted profile.Confidence = %v, want capped %v", profile.Confidence, partialCalibrationConfidence)
	}
	if conf != 0.8 {
		t.Errorf("returned Confidence = %v, want 0.8 (escalation return preserved)", conf)
	}

	// Also verify escalation threshold (0.5) is preserved when RunQuick returns exactly 0.5.
	fsAtBar := &FastStrategy{
		runQuick: func(context.Context) (ThresholdResults, error) {
			return ThresholdResults{
				ParallelThreshold: 16384,
				FFTThreshold:      220000,
				Confidence:        0.5,
				Duration:          10 * time.Millisecond,
			}, nil
		},
	}
	profileBar, confBar, err := fsAtBar.Calibrate(context.Background(), StrategyOptions{
		BaseConfig: config.AppConfig{StrassenThreshold: -1},
		Reporter:   newTestReporter(io.Discard),
	})
	if err != nil {
		t.Fatalf("FastStrategy.Calibrate at 0.5 err = %v", err)
	}
	if profileBar.OptimalStrassenThreshold != wantStrassen {
		t.Errorf("OptimalStrassenThreshold (for -1) = %d, want %d", profileBar.OptimalStrassenThreshold, wantStrassen)
	}
	if profileBar.Confidence > partialCalibrationConfidence {
		t.Errorf("persisted profile.Confidence = %v, want <= %v", profileBar.Confidence, partialCalibrationConfidence)
	}
	if confBar != EscalationConfidenceThreshold {
		t.Errorf("returned Confidence = %v, want %v", confBar, EscalationConfidenceThreshold)
	}

	// Real RunQuick smoke check with BaseConfig.StrassenThreshold == 0.
	realProfile, _, err := NewFastStrategy().Calibrate(context.Background(), StrategyOptions{
		BaseConfig: config.AppConfig{StrassenThreshold: 0},
		Reporter:   newTestReporter(io.Discard),
	})
	if err != nil {
		t.Fatalf("real FastStrategy.Calibrate err = %v", err)
	}
	if realProfile.OptimalStrassenThreshold != wantStrassen {
		t.Errorf("real OptimalStrassenThreshold = %d, want %d", realProfile.OptimalStrassenThreshold, wantStrassen)
	}
	if realProfile.Confidence > partialCalibrationConfidence {
		t.Errorf("real profile.Confidence = %v, want <= %v", realProfile.Confidence, partialCalibrationConfidence)
	}
}
