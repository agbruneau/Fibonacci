package calibration

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
)

func TestProfileRejectsForgedConfidenceAndBounds(t *testing.T) {
	t.Parallel()

	t.Run("IsValid rejects forged confidence and out-of-range thresholds", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name   string
			mutate func(*CalibrationProfile)
		}{
			{"negative confidence", func(p *CalibrationProfile) { p.Confidence = -99.5 }},
			{"confidence above 1", func(p *CalibrationProfile) { p.Confidence = 1.01 }},
			{"NaN confidence", func(p *CalibrationProfile) { p.Confidence = math.NaN() }},
			{"Inf confidence", func(p *CalibrationProfile) { p.Confidence = math.Inf(1) }},
			{"parallel threshold too low", func(p *CalibrationProfile) { p.OptimalParallelThreshold = -2 }},
			{"parallel threshold too high", func(p *CalibrationProfile) { p.OptimalParallelThreshold = maxCalibrationThresholdBits + 1 }},
			{"fft threshold too low", func(p *CalibrationProfile) { p.OptimalFFTThreshold = -2 }},
			{"fft threshold too high", func(p *CalibrationProfile) { p.OptimalFFTThreshold = maxCalibrationThresholdBits + 1 }},
			{"strassen negative", func(p *CalibrationProfile) { p.OptimalStrassenThreshold = -1 }},
			{"strassen too high", func(p *CalibrationProfile) { p.OptimalStrassenThreshold = maxCalibrationThresholdBits + 1 }},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				p := NewProfile()
				p.OptimalParallelThreshold = 16384
				p.OptimalFFTThreshold = 220000
				p.OptimalStrassenThreshold = 1024
				p.Confidence = 0.9
				tc.mutate(p)
				if p.IsValid() {
					t.Errorf("%s: IsValid() = true, want false", tc.name)
				}
				if profileThresholdsInRange(p) {
					t.Errorf("%s: profileThresholdsInRange() = true, want false", tc.name)
				}
			})
		}
	})

	t.Run("LoadCachedCalibration rejects forged JSON confidence on disk", func(t *testing.T) {
		t.Parallel()
		p := NewProfile()
		p.OptimalParallelThreshold = 4096
		p.OptimalFFTThreshold = 180000
		p.OptimalStrassenThreshold = 512
		p.Confidence = -99.5

		path := filepath.Join(t.TempDir(), "forged_profile.json")
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("marshal forged profile: %v", err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("write forged profile: %v", err)
		}

		base := config.AppConfig{Threshold: 0, FFTThreshold: 0, StrassenThreshold: 0}
		got, ok := LoadCachedCalibration(base, path)
		if ok {
			t.Fatalf("LoadCachedCalibration accepted forged profile: %+v", got)
		}
		if got != base {
			t.Errorf("LoadCachedCalibration mutated config on rejection: got %+v, want %+v", got, base)
		}
	})
}
