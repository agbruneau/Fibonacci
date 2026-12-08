package config

import "testing"

// TestApplyAdaptiveThresholds_ZeroDefaults verifies that zero values are
// replaced by heuristic estimates while non-zero overrides are preserved.
func TestApplyAdaptiveThresholds_ZeroDefaults(t *testing.T) {
	t.Parallel()

	cfg := AppConfig{
		Threshold:         0,
		FFTThreshold:      0,
		StrassenThreshold: 0,
	}
	got := ApplyAdaptiveThresholds(cfg)

	if got.Threshold <= 0 {
		t.Errorf("Threshold: expected a positive heuristic value when zero, got %d", got.Threshold)
	}
	if got.FFTThreshold <= 0 {
		t.Errorf("FFTThreshold: expected a positive heuristic value when zero, got %d", got.FFTThreshold)
	}
	if got.StrassenThreshold <= 0 {
		t.Errorf("StrassenThreshold: expected a positive heuristic value when zero, got %d", got.StrassenThreshold)
	}
}

// TestApplyAdaptiveThresholds_PreservesOverrides verifies that explicit
// non-zero values are passed through unchanged.
func TestApplyAdaptiveThresholds_PreservesOverrides(t *testing.T) {
	t.Parallel()

	cfg := AppConfig{
		Threshold:         1234,
		FFTThreshold:      567890,
		StrassenThreshold: 42,
	}
	got := ApplyAdaptiveThresholds(cfg)

	if got.Threshold != 1234 {
		t.Errorf("Threshold override not preserved: want 1234, got %d", got.Threshold)
	}
	if got.FFTThreshold != 567890 {
		t.Errorf("FFTThreshold override not preserved: want 567890, got %d", got.FFTThreshold)
	}
	if got.StrassenThreshold != 42 {
		t.Errorf("StrassenThreshold override not preserved: want 42, got %d", got.StrassenThreshold)
	}
}

// TestApplyAdaptiveThresholds_PartialOverride verifies that only zero-valued
// fields are adapted while explicit fields remain untouched.
func TestApplyAdaptiveThresholds_PartialOverride(t *testing.T) {
	t.Parallel()

	cfg := AppConfig{
		Threshold:         99, // explicit
		FFTThreshold:      0,  // zero → adapted
		StrassenThreshold: 77, // explicit
	}
	got := ApplyAdaptiveThresholds(cfg)

	if got.Threshold != 99 {
		t.Errorf("Threshold: want 99, got %d", got.Threshold)
	}
	if got.FFTThreshold <= 0 {
		t.Errorf("FFTThreshold: expected adapted value, got %d", got.FFTThreshold)
	}
	if got.StrassenThreshold != 77 {
		t.Errorf("StrassenThreshold: want 77, got %d", got.StrassenThreshold)
	}
}

// TestEstimateOptimalParallelThreshold_NonNegative verifies the estimator
// returns a non-negative value that matches the heuristic function.
func TestEstimateOptimalParallelThreshold_NonNegative(t *testing.T) {
	t.Parallel()

	got := EstimateOptimalParallelThreshold()
	if got < 0 {
		t.Errorf("EstimateOptimalParallelThreshold returned negative value: %d", got)
	}
	// The wrapper must agree with the inner implementation on the detected host.
	want := estimateParallelThresholdForHeuristic(DetectHardwareHeuristic())
	if got != want {
		t.Errorf("EstimateOptimalParallelThreshold = %d; estimateParallelThresholdForHeuristic(detected) = %d", got, want)
	}
}

// TestEstimateOptimalFFTThreshold_Positive verifies the estimator returns a
// positive threshold consistent with the heuristic function.
func TestEstimateOptimalFFTThreshold_Positive(t *testing.T) {
	t.Parallel()

	got := EstimateOptimalFFTThreshold()
	if got <= 0 {
		t.Errorf("EstimateOptimalFFTThreshold returned non-positive value: %d", got)
	}
	want := estimateFFTThresholdForHeuristic(DetectHardwareHeuristic())
	if got != want {
		t.Errorf("EstimateOptimalFFTThreshold = %d; estimateFFTThresholdForHeuristic(detected) = %d", got, want)
	}
}

// TestEstimateOptimalStrassenThreshold_Positive verifies the estimator returns
// a positive threshold consistent with the heuristic function.
func TestEstimateOptimalStrassenThreshold_Positive(t *testing.T) {
	t.Parallel()

	got := EstimateOptimalStrassenThreshold()
	if got <= 0 {
		t.Errorf("EstimateOptimalStrassenThreshold returned non-positive value: %d", got)
	}
	want := estimateStrassenThresholdForHeuristic(DetectHardwareHeuristic())
	if got != want {
		t.Errorf("EstimateOptimalStrassenThreshold = %d; estimateStrassenThresholdForHeuristic(detected) = %d", got, want)
	}
}

// TestParallelThresholdFromCPUCount pins the full CPU-count ladder, including
// tiers (e.g. >16 cores) that host-detected heuristics never reach on a given
// machine, and verifies monotonicity across multi-core tiers (ANOM-07,
// PERF-05).
func TestParallelThresholdFromCPUCount(t *testing.T) {
	t.Parallel()
	cases := []struct {
		numCPU int
		want   int
	}{
		{0, 0},
		{1, 0},
		{2, 16384},
		{3, 16384},
		{4, 16384},
		{5, 16384},
		{8, 16384},
		{9, 16384},
		{16, 16384},
		{17, 32768},
		{24, 32768},
		{64, 32768},
	}
	prev := 0
	for _, tc := range cases {
		got := parallelThresholdFromCPUCount(tc.numCPU)
		if got != tc.want {
			t.Errorf("parallelThresholdFromCPUCount(%d) = %d, want %d", tc.numCPU, got, tc.want)
		}
		if got < prev {
			t.Errorf("parallelThresholdFromCPUCount(%d) = %d dropped below previous tier %d", tc.numCPU, got, prev)
		}
		prev = got
	}
}

// TestHeuristicThresholdInvariants verifies that neither SIMD class nor high
// core count pushes the heuristic thresholds back below the measured
// docs/CALIBRATION.md crossover floors (16,384 bits parallel, 1,024 bits
// Strassen; ANOM-07, PERF-05).
func TestHeuristicThresholdInvariants(t *testing.T) {
	t.Parallel()

	simds := []SIMDKind{SIMDNone, SIMDAVX2, SIMDAVX512}
	for _, simd := range simds {
		for _, cpus := range []int{0, 1, 2, 3, 4, 8, 16, 17, 24, 64} {
			h := HardwareHeuristic{NumCPU: cpus, GOARCH: "amd64", SIMD: simd}

			gotPar := estimateParallelThresholdForHeuristic(h)
			wantPar := parallelThresholdFromCPUCount(cpus)
			if gotPar != wantPar {
				t.Errorf("parallel(%+v) = %d, want %d", h, gotPar, wantPar)
			}
			if cpus >= 2 && gotPar < 16384 {
				t.Errorf("parallel(%+v) = %d fell below measured 16384-bit crossover floor", h, gotPar)
			}

			gotStrassen := estimateStrassenThresholdForHeuristic(h)
			wantStrassen := 2048
			if cpus >= 4 {
				wantStrassen = 1024
			}
			if gotStrassen != wantStrassen {
				t.Errorf("strassen(%+v) = %d, want %d", h, gotStrassen, wantStrassen)
			}
			if gotStrassen < 1024 {
				t.Errorf("strassen(%+v) = %d fell below measured 1024-bit crossover floor", h, gotStrassen)
			}

			gotFFT := estimateFFTThresholdForHeuristic(h)
			wantFFT := 220000
			if 32<<(^uint(0)>>63) != 64 {
				wantFFT = 110000
			}
			if gotFFT != wantFFT {
				t.Errorf("fft(%+v) = %d, want %d", h, gotFFT, wantFFT)
			}
		}
	}
}
