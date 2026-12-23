package fibonacci

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func waitForGoroutineReturn(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.Gosched()
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("goroutine leak detected: baseline=%d, after=%d", baseline, runtime.NumGoroutine())
}

// TestNoGoroutineLeak_NormalParallelAndCanceled verifies that neither completed
// parallel calculations nor canceled mid-flight calculations leak goroutines.
// Does not call t.Parallel() because runtime.NumGoroutine is process-wide.
func TestNoGoroutineLeak_NormalParallelAndCanceled(t *testing.T) {
	// Warm up runtime and lazy pools before capturing baseline.
	fd := &FastDoublingCalculator{}
	mat := &MatrixExponentiationCalculator{}
	fft := &FFTBasedCalculator{}
	if _, err := fd.CalculateCore(context.Background(), noopReporter, 100_000, Options{}); err != nil {
		t.Fatalf("warmup failed: %v", err)
	}
	runtime.GC()
	baseline := runtime.NumGoroutine()

	// 1. Completed parallel calculations across all three algorithms.
	for _, calc := range []CoreCalculator{fd, mat, fft} {
		if _, err := calc.CalculateCore(context.Background(), noopReporter, 500_000, Options{}); err != nil {
			t.Fatalf("%T(500K) failed: %v", calc, err)
		}
	}
	waitForGoroutineReturn(t, baseline)

	// 2. Canceled mid-flight calculation (short timeout on large N).
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	_, _ = fd.CalculateCore(ctx, noopReporter, 50_000_000, Options{})
	waitForGoroutineReturn(t, baseline)
}
