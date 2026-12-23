package fibonacci

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
)

func TestFibCalculator_Name(t *testing.T) {
	t.Parallel()

	t.Run("Name delegates to core calculator", func(t *testing.T) {
		t.Parallel()
		core := &FastDoublingCalculator{}
		calc := MustNewCalculator(core)

		name := calc.Name()
		expected := core.Name()

		if name != expected {
			t.Errorf("Name() = %q, want %q", name, expected)
		}
		// Verify it contains expected parts
		if !strings.Contains(name, "Fast") && !strings.Contains(name, "Doubling") {
			t.Errorf("Expected name to contain 'Fast' or 'Doubling', got %q", name)
		}
	})

	t.Run("Name with MatrixExponentiationCalculator", func(t *testing.T) {
		t.Parallel()
		core := &MatrixExponentiationCalculator{}
		calc := MustNewCalculator(core)

		name := calc.Name()
		expected := core.Name()

		if name != expected {
			t.Errorf("Name() = %q, want %q", name, expected)
		}
		// Verify it contains expected parts
		if !strings.Contains(name, "Matrix") && !strings.Contains(name, "Exponentiation") {
			t.Errorf("Expected name to contain 'Matrix' or 'Exponentiation', got %q", name)
		}
	})

	t.Run("Name with FFTBasedCalculator", func(t *testing.T) {
		t.Parallel()
		core := &FFTBasedCalculator{}
		calc := MustNewCalculator(core)

		name := calc.Name()
		expected := core.Name()

		if name != expected {
			t.Errorf("Name() = %q, want %q", name, expected)
		}
		// Verify it contains expected parts
		if !strings.Contains(name, "FFT") {
			t.Errorf("Expected name to contain 'FFT', got %q", name)
		}
	})
}

// TestCanCalculate verifies the verdict semantics of CanCalculate, including
// the disabled (limit==0) path and the boundary cases where the estimate
// exactly equals or just exceeds the limit.
func TestCanCalculate(t *testing.T) {
	t.Parallel()

	t.Run("zero limit disables the check", func(t *testing.T) {
		t.Parallel()
		ok, est := CanCalculate(10_000_000, 0)
		if !ok {
			t.Fatalf("CanCalculate(_, 0) should always return ok=true")
		}
		if est.TotalBytes == 0 {
			t.Errorf("expected non-zero estimate, got %d", est.TotalBytes)
		}
	})

	t.Run("over budget returns false", func(t *testing.T) {
		t.Parallel()
		ok, est := CanCalculate(10_000_000, 1024) // 1 KB cap, ~10M bits Fibonacci
		if ok {
			t.Fatalf("CanCalculate(10M, 1KB) should return ok=false (estimate=%d)", est.TotalBytes)
		}
		if est.TotalBytes <= 1024 {
			t.Errorf("expected estimate > 1024, got %d", est.TotalBytes)
		}
	})

	t.Run("ample budget returns true", func(t *testing.T) {
		t.Parallel()
		ok, est := CanCalculate(1_000, 1<<30) // 1 GB cap, trivial N
		if !ok {
			t.Fatalf("CanCalculate(1k, 1GB) should return ok=true (estimate=%d)", est.TotalBytes)
		}
	})

	t.Run("unaddressable n is refused with or without a budget", func(t *testing.T) {
		t.Parallel()
		for _, limit := range []uint64{0, math.MaxUint64} {
			if ok, est := CanCalculate(math.MaxUint64, limit); ok {
				t.Errorf("CanCalculate(MaxUint64, %d) = true (estimate=%d), want false", limit, est.TotalBytes)
			}
		}
	})
}

// TestCalculateWithObservers_UnaddressableN reproduces the audit 2026-11-07
// crash at the calculator boundary: with no budget set, F(MaxUint64) reached
// NewCalculationArena and panicked ("makeslice: len out of range"). The call
// must now return a MemoryError, for every calculator, before any allocation.
func TestCalculateWithObservers_UnaddressableN(t *testing.T) {
	t.Parallel()
	for _, core := range []CoreCalculator{&FastDoublingCalculator{}, &MatrixExponentiationCalculator{}, &FFTBasedCalculator{}} {
		calc := MustNewCalculator(core)
		result, err := calc.Calculate(context.Background(), nil, 0, math.MaxUint64, Options{})
		var memErr apperrors.MemoryError
		if !errors.As(err, &memErr) {
			t.Fatalf("%s: expected apperrors.MemoryError, got %T: %v (result=%v)", calc.Name(), err, err, result)
		}
		if memErr.Available != memory.AddressableHeapBytes || memErr.Limit != 0 {
			t.Errorf("%s: Available/Limit = %d/%d, want %d/0", calc.Name(), memErr.Available, memErr.Limit, memory.AddressableHeapBytes)
		}
	}
}

// TestCalculateWithObservers_MemoryLimitExceeded verifies that the calculator
// short-circuits with apperrors.MemoryError when opts.MemoryLimitBytes is set
// to a value below the predicted memory footprint.
func TestCalculateWithObservers_MemoryLimitExceeded(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})

	// 1 KB cap is comically below what F(10_000_000) would need; the check
	// must fire before any allocation.
	opts := Options{MemoryLimitBytes: 1024}

	result, err := calc.Calculate(context.Background(), nil, 0, 10_000_000, opts)
	if err == nil {
		t.Fatalf("expected MemoryError, got nil (result=%v)", result)
	}
	if result != nil {
		t.Errorf("expected nil result on MemoryError, got non-nil")
	}

	var memErr apperrors.MemoryError
	if !errors.As(err, &memErr) {
		t.Fatalf("expected apperrors.MemoryError, got %T: %v", err, err)
	}
	if memErr.Limit != 1024 {
		t.Errorf("memErr.Limit = %d, want 1024", memErr.Limit)
	}
	if memErr.Requested <= memErr.Limit {
		t.Errorf("memErr.Requested = %d, want > %d", memErr.Requested, memErr.Limit)
	}
}

// TestCalculateWithObservers_MemoryLimitAllowed verifies that a generous
// memory limit does NOT block a small calculation, and that the zero value
// preserves backwards-compatible (no-check) behavior.
func TestCalculateWithObservers_MemoryLimitAllowed(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})

	t.Run("ample limit", func(t *testing.T) {
		t.Parallel()
		opts := Options{MemoryLimitBytes: 1 << 30} // 1 GB cap, plenty for F(200)
		got, err := calc.Calculate(context.Background(), nil, 0, 200, opts)
		if err != nil {
			t.Fatalf("unexpected error with ample budget: %v", err)
		}
		if got == nil || got.Sign() <= 0 {
			t.Fatalf("expected positive result, got %v", got)
		}
	})

	t.Run("zero limit (disabled)", func(t *testing.T) {
		t.Parallel()
		opts := Options{} // MemoryLimitBytes == 0 → check disabled
		got, err := calc.Calculate(context.Background(), nil, 0, 200, opts)
		if err != nil {
			t.Fatalf("unexpected error with disabled check: %v", err)
		}
		if got == nil || got.Sign() <= 0 {
			t.Fatalf("expected positive result, got %v", got)
		}
	})
}

// zeroAllocStubCore is a minimal CoreCalculator returning a preallocated
// constant so allocation tests can isolate FibCalculator wrapper overhead
// (PERF-07, ANOM-12).
type zeroAllocStubCore struct {
	res *big.Int
}

func (s *zeroAllocStubCore) CalculateCore(_ context.Context, _ progress.ProgressCallback, _ uint64, _ Options) (*big.Int, error) {
	return s.res, nil
}

func (s *zeroAllocStubCore) Name() string { return "stub" }

// TestFibCalculator_NilProgressChanSkipsSubjectAlloc verifies that passing a
// nil progressChan to FibCalculator.Calculate bypasses ProgressSubject
// allocation completely (matching CalculateWithObservers(..., nil, ...)) while
// non-nil channels continue delivering progress updates (PERF-07, ANOM-12).
//
// Deliberately non-parallel because testing.AllocsPerRun reads process-wide
// MemStats.Mallocs.
func TestFibCalculator_NilProgressChanSkipsSubjectAlloc(t *testing.T) {
	calc := &FibCalculator{core: &zeroAllocStubCore{res: big.NewInt(1)}}
	ctx := context.Background()
	opts := Options{GCMode: "disabled"}

	// Warm once so one-time globals (such as the global transform cache) are
	// already initialized before counting per-call allocations.
	if _, err := calc.Calculate(ctx, nil, 0, 100, opts); err != nil {
		t.Fatalf("warmup Calculate error: %v", err)
	}

	allocsNilChan := testing.AllocsPerRun(50, func() {
		_, _ = calc.Calculate(ctx, nil, 0, 100, opts)
	})
	allocsNilSubject := testing.AllocsPerRun(50, func() {
		_, _ = calc.CalculateWithObservers(ctx, nil, 0, 100, opts)
	})
	if allocsNilChan != allocsNilSubject {
		t.Errorf("Calculate(nil progressChan) allocated %.1f objects/run, want %.1f (same as CalculateWithObservers(nil); ProgressSubject should not be allocated)",
			allocsNilChan, allocsNilSubject)
	}

	ch := make(chan progress.ProgressUpdate, 4)
	allocsWithChan := testing.AllocsPerRun(50, func() {
		_, _ = calc.Calculate(ctx, ch, 0, 100, opts)
		for len(ch) > 0 {
			<-ch
		}
	})
	if allocsWithChan <= allocsNilChan {
		t.Errorf("expected non-nil progressChan to allocate more than nil path: withChan=%.1f nilChan=%.1f",
			allocsWithChan, allocsNilChan)
	}

	// Verify non-nil channel still receives the final 1.0 update.
	if _, err := calc.Calculate(ctx, ch, 0, 100, opts); err != nil {
		t.Fatalf("Calculate with channel error: %v", err)
	}
	select {
	case u := <-ch:
		if u.Value != 1.0 {
			t.Errorf("progress update = %v, want 1.0", u.Value)
		}
	default:
		t.Error("expected a progress update on non-nil progressChan")
	}
}

func raceDetectorEnabled() bool {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range bi.Settings {
		if s.Key == "-race" && s.Value == "true" {
			return true
		}
	}
	return false
}

// measureColdAllocInSubprocess spawns a fresh test binary process so bigfft's
// package-level pools and statePool start genuinely cold regardless of
// -shuffle=on test ordering (PERF-07, ANOM-05).
func measureColdAllocInSubprocess(t *testing.T, helperTest, envKey, mode string) uint64 {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run=^"+helperTest+"$")
	cmd.Env = append(os.Environ(), envKey+"="+mode)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cold alloc subprocess (%s) failed: %v\noutput:\n%s", mode, err, string(out))
	}
	for _, line := range strings.Split(string(out), "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), "COLD_ALLOC_BYTES="); ok {
			n, parseErr := strconv.ParseUint(after, 10, 64)
			if parseErr != nil {
				t.Fatalf("parse COLD_ALLOC_BYTES=%q: %v", after, parseErr)
			}
			return n
		}
	}
	t.Fatalf("COLD_ALLOC_BYTES line not found in subprocess output:\n%s", string(out))
	return 0
}

// TestColdAllocHelper is the subprocess entrypoint used by
// TestColdAlloc_FastDoubling100K to measure truly cold first-call allocations.
func TestColdAllocHelper(t *testing.T) {
	mode := os.Getenv("FIBCPU_COLD_ALLOC_HELPER")
	if mode == "" {
		return
	}
	if mode != "fast100k" {
		t.Fatalf("unknown mode %q", mode)
	}

	// Pin GOMAXPROCS=1 so math/big's per-P Karatsuba scratch pool allocates a
	// single deterministic stack (~27 KiB) rather than 1..3 stacks depending on
	// scheduler interleaving across host cores (PERF-07, ANOM-05).
	runtime.GOMAXPROCS(1)

	calc := MustNewCalculator(&FastDoublingCalculator{})
	opts := Options{ParallelThreshold: DefaultParallelThreshold}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := calc.Calculate(context.Background(), nil, 0, 100_000, opts)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("Calculate(100k) error: %v", err)
	}
	if res == nil || res.Sign() <= 0 {
		t.Fatalf("invalid result: %v", res)
	}
	fmt.Printf("COLD_ALLOC_BYTES=%d\n", after.TotalAlloc-before.TotalAlloc)
}

// TestColdAlloc_FastDoubling100K verifies that a cold FastDoubling calculation
// below DefaultFFTThreshold does not eagerly warm bigfft's sync.Pools and stays
// below 150 KiB on normal builds (~127 KiB measured vs ~767 KiB before PERF-07;
// under -race, runtime instrumentation adds ~22 KiB so the bound relaxes to
// 220 KiB while still catching any ~650 KiB eager-warming regression)
// (PERF-07, ANOM-05).
func TestColdAlloc_FastDoubling100K(t *testing.T) {
	t.Parallel()
	got := measureColdAllocInSubprocess(t, "TestColdAllocHelper", "FIBCPU_COLD_ALLOC_HELPER", "fast100k")
	limit := uint64(150 << 10)
	if raceDetectorEnabled() {
		limit = 220 << 10
	}
	if got >= limit {
		t.Errorf("cold FastDoubling/100K allocated %d bytes (%.1f KiB), want < %d bytes (%.1f KiB); eager bigfft pool warming may have regressed",
			got, float64(got)/1024, limit, float64(limit)/1024)
	}
}

// TestCanceledContext_SmallNAndSequentialTasks verifies that canceled contexts
// are honored on n=0/1/50 across FibCalculator, DoublingFramework,
// MatrixFramework, sequential executeTasks/executeMixedTasks, MockCalculator,
// and re-entrant DefaultFactory creators (ANOM-05, ANOM-08, ANOM-12).
func TestCanceledContext_SmallNAndSequentialTasks(t *testing.T) {
	t.Parallel()

	cctx, cancel := context.WithCancel(context.Background())
	cancel()

	t.Run("FibCalculator_SmallN", func(t *testing.T) {
		t.Parallel()
		calc := MustNewCalculator(&FastDoublingCalculator{})
		for _, n := range []uint64{0, 1, 50, 93} {
			if _, err := calc.Calculate(cctx, nil, 0, n, Options{}); !errors.Is(err, context.Canceled) {
				t.Errorf("Calculate(canceled, n=%d) = %v, want context.Canceled", n, err)
			}
		}
	})

	t.Run("Frameworks_Zero", func(t *testing.T) {
		t.Parallel()
		s := AcquireStateForN(0)
		defer ReleaseState(s)
		fw := NewDoublingFramework(&AdaptiveStrategy{})
		if _, err := fw.ExecuteDoublingLoop(cctx, noopReporter, 0, Options{}, s, false); !errors.Is(err, context.Canceled) {
			t.Errorf("ExecuteDoublingLoop(canceled, 0) = %v, want context.Canceled", err)
		}

		ms := acquireMatrixState()
		defer releaseMatrixState(ms)
		mfw := NewMatrixFramework()
		if _, err := mfw.ExecuteMatrixLoop(cctx, noopReporter, 0, Options{}, ms); !errors.Is(err, context.Canceled) {
			t.Errorf("ExecuteMatrixLoop(canceled, 0) = %v, want context.Canceled", err)
		}
		if _, err := mfw.ExecuteMatrixLoop(cctx, noopReporter, 1, Options{}, ms); !errors.Is(err, context.Canceled) {
			t.Errorf("ExecuteMatrixLoop(canceled, 1) = %v, want context.Canceled", err)
		}
	})

	t.Run("SequentialTasks_Cancel", func(t *testing.T) {
		t.Parallel()
		d1, d2 := new(big.Int), new(big.Int)
		mulTasks := []multiplicationTask{{&d1, big.NewInt(3), big.NewInt(4), 1000}}
		if err := executeTasks[multiplicationTask, *multiplicationTask](cctx, mulTasks, false); !errors.Is(err, context.Canceled) {
			t.Errorf("executeTasks(canceled, seq) = %v, want context.Canceled", err)
		}
		sqrTasks := []squaringTask{{&d2, big.NewInt(5), 1000}}
		if err := executeMixedTasks(cctx, sqrTasks, mulTasks, false); !errors.Is(err, context.Canceled) {
			t.Errorf("executeMixedTasks(canceled, seq) = %v, want context.Canceled", err)
		}
	})

	t.Run("MockCalculator_UnbufferedCanceled", func(t *testing.T) {
		t.Parallel()
		mock := &MockCalculator{Result: big.NewInt(1)}
		unbuf := make(chan progress.ProgressUpdate) // no reader -> would deadlock without select
		if _, err := mock.Calculate(cctx, unbuf, 0, 10, Options{}); !errors.Is(err, context.Canceled) {
			t.Errorf("MockCalculator.Calculate(canceled, unbuffered) = %v, want context.Canceled", err)
		}
	})

	t.Run("DefaultFactory_ReentrantCreator", func(t *testing.T) {
		t.Parallel()
		f := NewDefaultFactory()
		if err := f.Register("reentrant", func() CoreCalculator {
			// Must not deadlock calling f.List() from inside creator().
			_ = f.List()
			return &zeroAllocStubCore{res: big.NewInt(1)}
		}); err != nil {
			t.Fatalf("Register failed: %v", err)
		}
		if _, err := f.Get("reentrant"); err != nil {
			t.Fatalf("Get(reentrant) failed: %v", err)
		}
		if err := f.Register("reentrant2", func() CoreCalculator {
			_ = f.List()
			return &zeroAllocStubCore{res: big.NewInt(2)}
		}); err != nil {
			t.Fatalf("Register 2 failed: %v", err)
		}
		all := f.GetAll()
		if all["reentrant2"] == nil {
			t.Error("GetAll missing reentrant2")
		}
	})
}
