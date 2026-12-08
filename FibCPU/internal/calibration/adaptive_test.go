package calibration

import (
	"context"
	"runtime"
	"slices"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

func TestGenerateParallelThresholds(t *testing.T) {
	t.Parallel()
	thresholds := GenerateParallelThresholds()

	// FIB-02: the baseline candidate must be -1 (genuinely sequential —
	// normalizeOptions only replaces ==0 with the default, so 0 was a
	// duplicate of the default candidate, never a real baseline).
	if len(thresholds) == 0 || thresholds[0] != -1 {
		t.Error("Expected thresholds to start with -1 (sequential baseline)")
	}

	// Should have at least one threshold
	if len(thresholds) < 1 {
		t.Error("Expected at least one threshold")
	}

	// Verify thresholds are appropriate for CPU count
	numCPU := runtime.NumCPU()
	switch {
	case numCPU == 1:
		if len(thresholds) != 1 {
			t.Errorf("For 1 CPU, expected 1 threshold, got %d", len(thresholds))
		}
	case numCPU <= 4:
		if len(thresholds) < 7 {
			t.Errorf("For %d CPUs, expected at least 7 thresholds, got %d", numCPU, len(thresholds))
		}
		// The sequential baseline is config.ThresholdDisabled (-1), not 0.
		// FIB-02 changed the generator because normalizeOptions replaces a 0
		// with the package default, so 0 silently duplicated the default
		// candidate instead of measuring the no-parallelism run. PERF-14
		// widened the multi-core grid through 65,536 bits to cover the
		// measured parallel break-even region (ANOM-07, ANOM-13).
		expected := []int{config.ThresholdDisabled, 2048, 4096, 8192, 16384, 32768, 65536}
		for _, exp := range expected {
			if !slices.Contains(thresholds, exp) {
				t.Errorf("Expected threshold %d not found in %v", exp, thresholds)
			}
		}
	case numCPU <= 8:
		if len(thresholds) < 8 {
			t.Errorf("For %d CPUs, expected at least 8 thresholds, got %d", numCPU, len(thresholds))
		}
	case numCPU <= 16:
		if len(thresholds) < 9 {
			t.Errorf("For %d CPUs, expected at least 9 thresholds, got %d", numCPU, len(thresholds))
		}
	default:
		if len(thresholds) < 10 {
			t.Errorf("For %d CPUs, expected at least 10 thresholds, got %d", numCPU, len(thresholds))
		}
	}
	if numCPU > 1 && !slices.Contains(thresholds, 65536) {
		t.Errorf("For %d CPUs, expected 65536 in thresholds, got %v", numCPU, thresholds)
	}

	// Log the thresholds for visibility
	t.Logf("Generated %d parallel thresholds for %d CPUs: %v",
		len(thresholds), numCPU, thresholds)
}

func TestGenerateQuickParallelThresholds(t *testing.T) {
	t.Parallel()
	thresholds := GenerateQuickParallelThresholds()

	// Should be shorter than full list
	fullThresholds := GenerateParallelThresholds()
	if len(thresholds) > len(fullThresholds) {
		t.Error("Quick thresholds should not be longer than full thresholds")
	}

	// Should have at least one threshold
	if len(thresholds) < 1 {
		t.Error("Expected at least one threshold")
	}

	// Verify thresholds are appropriate for CPU count
	numCPU := runtime.NumCPU()
	switch {
	case numCPU == 1:
		if len(thresholds) != 1 || thresholds[0] != -1 {
			t.Errorf("For 1 CPU, expected [-1], got %v", thresholds)
		}
	case numCPU <= 4:
		if len(thresholds) != 3 {
			t.Errorf("For %d CPUs, expected 3 thresholds, got %d", numCPU, len(thresholds))
		}
	case numCPU <= 8:
		if len(thresholds) != 4 {
			t.Errorf("For %d CPUs, expected 4 thresholds, got %d", numCPU, len(thresholds))
		}
	case numCPU <= 16:
		if len(thresholds) != 5 {
			t.Errorf("For %d CPUs, expected 5 thresholds, got %d", numCPU, len(thresholds))
		}
	default:
		if len(thresholds) != 6 {
			t.Errorf("For %d CPUs, expected 6 thresholds, got %d", numCPU, len(thresholds))
		}
	}

	t.Logf("Generated %d quick parallel thresholds: %v", len(thresholds), thresholds)
}

func TestGenerateQuickStrassenThresholds(t *testing.T) {
	t.Parallel()
	thresholds := GenerateQuickStrassenThresholds()
	want := []int{768, 1024, 1536, 2048, 3072, 4096}

	if !slices.Equal(thresholds, want) {
		t.Errorf("GenerateQuickStrassenThresholds() = %v, want %v", thresholds, want)
	}

	t.Logf("Generated %d quick Strassen thresholds: %v", len(thresholds), thresholds)
}

func TestGenerateFFTThresholds(t *testing.T) {
	t.Parallel()
	thresholds := GenerateFFTThresholds()
	if len(thresholds) == 0 || thresholds[0] != config.ThresholdDisabled {
		t.Fatalf("GenerateFFTThresholds() = %v, want first element %d", thresholds, config.ThresholdDisabled)
	}
	if slices.Contains(thresholds, 0) {
		t.Errorf("GenerateFFTThresholds() must not contain 0: %v", thresholds)
	}
	for i := 1; i < len(thresholds); i++ {
		if thresholds[i] <= thresholds[i-1] {
			t.Errorf("GenerateFFTThresholds() not strictly increasing at %d: %v", i, thresholds)
		}
	}
	// Must bracket the measured 220,000-bit crossover on both sides.
	for _, mustInclude := range []int{180000, 220000, 260000, 500000, 1000000} {
		if !slices.Contains(thresholds, mustInclude) {
			t.Errorf("GenerateFFTThresholds() = %v missing expected candidate %d", thresholds, mustInclude)
		}
	}
}

// TestBaselineCandidateIsGenuinelySequential is the FIB-02 red test: the
// "Sequential (no parallelism)" candidate emitted by the generators must
// survive fibonacci.normalizeOptions as a real baseline. normalizeOptions
// treats ==0 as "unset" and substitutes the package defaults, so a 0
// candidate silently becomes a duplicate of the default run — only a
// negative threshold reliably disables both parallelism (useParallel :=
// ... && ParallelThreshold > 0) and FFT (FFTThreshold > 0 && ...). We spy
// on the effective behavior via the real "fast" calculator: F(64) is tiny
// enough that a -1 threshold and the (previous, buggy) 0 threshold would
// both compute correctly, so this asserts the generator output directly,
// which is what actually reaches Calculate.
func TestBaselineCandidateIsGenuinelySequential(t *testing.T) {
	t.Parallel()

	baseline := GenerateParallelThresholds()[0]
	if baseline >= 0 {
		t.Fatalf("baseline parallel candidate = %d, want negative (0 duplicates the default via normalizeOptions)", baseline)
	}

	fftBaseline := GenerateFFTThresholds()[0]
	if fftBaseline >= 0 {
		t.Fatalf("baseline FFT candidate = %d, want negative (0 duplicates the default via normalizeOptions)", fftBaseline)
	}

	// Confirm the negative candidate is actually honored end-to-end by the
	// real calculator (not just by the generator): a tiny calculation must
	// still succeed with the baseline options.
	calc := fibonacci.MustNewCalculator(&fibonacci.FastDoublingCalculator{})
	if _, err := calc.Calculate(context.Background(), nil, 0, 64, fibonacci.Options{ParallelThreshold: baseline, FFTThreshold: fftBaseline}); err != nil {
		t.Fatalf("Calculate with baseline options failed: %v", err)
	}
}

// Benchmark threshold generation
func BenchmarkGenerateParallelThresholds(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = GenerateParallelThresholds()
	}
}
