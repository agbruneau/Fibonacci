package memory

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log/slog"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
)

func TestGCController_Disabled(t *testing.T) {
	t.Parallel()

	gc := NewGCController("disabled", 1_000_000, nil)
	gc.Begin()
	defer gc.End()

	if gc.active {
		t.Error("GC controller should not be active in disabled mode")
	}
}

func TestGCController_Auto_SmallN(t *testing.T) {
	t.Parallel()

	gc := NewGCController("auto", 100, nil)
	gc.Begin()
	defer gc.End()

	if gc.active {
		t.Error("GC controller should not be active for small N")
	}
}

func TestGCController_Auto_LargeN(t *testing.T) {
	t.Parallel()

	gc := NewGCController("auto", 2_000_000, nil)
	if !gc.active {
		t.Error("GC controller should be active for N >= 1M in auto mode")
	}
	gc.Begin()
	// Cleanup, not a bare End: this controller is ACTIVE, so End is what
	// restores the process-global SetGCPercent/SetMemoryLimit (gc_control.go
	// warns a bare Begin/End pair leaks them if anything escapes between the
	// two). What matters is that the restore is registered rather than
	// written as a trailing statement an early exit would skip; `defer
	// gc.End()` would be exactly equivalent (t.Fatal calls runtime.Goexit
	// and panic unwinds, and both run deferred functions). Either form is
	// correct here, and this file uses both.
	t.Cleanup(gc.End)
}

func TestGCController_Aggressive(t *testing.T) {
	t.Parallel()

	gc := NewGCController("aggressive", 100, nil)
	if !gc.active {
		t.Error("GC controller should be active in aggressive mode regardless of N")
	}
	gc.Begin()
	t.Cleanup(gc.End) // active controller: see TestGCController_Auto_LargeN
}

// TestGCController_WithGC_PanicRestoresGC verifies that WithGC restores the
// GC settings even when fn panics. Without WithGC, a panic between Begin and
// End would leave debug.SetGCPercent(-1) in place process-wide, silently
// disabling GC for the remainder of the process lifetime (the bug WithGC
// is designed to prevent).
//
// This test cannot run with t.Parallel() because debug.SetGCPercent is a
// process-global setting; concurrent tests mutating GCPercent would race.
func TestGCController_WithGC_PanicRestoresGC(t *testing.T) {
	// Snapshot the current GCPercent without changing it. SetGCPercent
	// returns the previous value; immediately restore so we observe but
	// do not perturb global state.
	original := debug.SetGCPercent(100)
	debug.SetGCPercent(original)

	gc := NewGCController("aggressive", 2_000_000, nil)
	if !gc.active {
		t.Fatal("test prerequisite: GC controller must be active")
	}

	defer func() {
		// The panic must propagate; recover here to keep the test green.
		if r := recover(); r == nil {
			t.Fatal("expected panic to propagate out of WithGC, but recover returned nil")
		}

		// After WithGC unwinds via deferred End, GCPercent must be back
		// to its original value. SetGCPercent again returns the value
		// that was active at call time.
		current := debug.SetGCPercent(original)
		if current != original {
			t.Errorf("GCPercent not restored after panic: got %d, want %d", current, original)
		}
	}()

	_ = gc.WithGC(func() error {
		panic("simulated calculation failure")
	})
	t.Fatal("WithGC should not return when fn panics")
}

// TestGCController_WithGC_ReturnsError verifies that a non-panicking fn's
// error is propagated and that GC is restored normally.
func TestGCController_WithGC_ReturnsError(t *testing.T) {
	original := debug.SetGCPercent(100)
	debug.SetGCPercent(original)

	gc := NewGCController("aggressive", 2_000_000, nil)
	sentinel := errors.New("sentinel")

	err := gc.WithGC(func() error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Errorf("WithGC should propagate fn error: got %v, want %v", err, sentinel)
	}

	current := debug.SetGCPercent(original)
	if current != original {
		t.Errorf("GCPercent not restored after normal return: got %d, want %d", current, original)
	}
}

// TestGCController_ConcurrentBeginEnd_RestoresOriginal verifies the
// package-level refcount (A2-01 / ADR-0005). With two active controllers — the
// --algo all comparison-mode shape — GC must stay disabled until the LAST End,
// and the original GOGC must be restored exactly once. Before the fix, the
// second Begin captured -1 as its "original" and GC could leak disabled, while
// the first End dropped the OOM memory limit under a still-running sibling.
//
// Not parallel: it mutates and probes process-global GC state.
func TestGCController_ConcurrentBeginEnd_RestoresOriginal(t *testing.T) {
	const sentinel = 150
	original := debug.SetGCPercent(sentinel) // install a known GOGC, capture prior
	defer debug.SetGCPercent(original)       // best-effort restore for other tests

	c1 := NewGCController("aggressive", 2_000_000, nil)
	c2 := NewGCController("aggressive", 2_000_000, nil)
	if !c1.active || !c2.active {
		t.Fatal("test prerequisite: both controllers must be active")
	}

	c1.Begin()
	c2.Begin()
	// Both active -> GC must be disabled. Probe non-destructively: SetGCPercent
	// returns the current value; we re-assert -1 so the probe is a no-op.
	if cur := debug.SetGCPercent(-1); cur != -1 {
		t.Fatalf("GC must be disabled while controllers are active: got %d, want -1", cur)
	}

	c1.End()
	// c2 still active -> GC must remain disabled (the bug would restore here).
	if cur := debug.SetGCPercent(-1); cur != -1 {
		t.Fatalf("GC must stay disabled until the last End: got %d, want -1", cur)
	}

	c2.End()
	// Last End -> original GOGC restored exactly once.
	if cur := debug.SetGCPercent(sentinel); cur != sentinel {
		t.Fatalf("GC not restored after last End: got %d, want %d", cur, sentinel)
	}
}

// TestGCController_RestoresMemoryLimit verifies that End restores the soft
// memory limit present before Begin rather than zeroing it to "no limit". A
// process launched with GOMEMLIMIT (applied through the same process-global
// debug.SetMemoryLimit knob) must keep that OOM net after a GC-controlled
// calculation. Closes the coverage gap that let the MaxInt64 reset slip by.
//
// Not parallel: it mutates and probes the process-global soft memory limit.
func TestGCController_RestoresMemoryLimit(t *testing.T) {
	const sentinel int64 = 512 << 20 // 512 MiB, a plausible user GOMEMLIMIT
	original := debug.SetMemoryLimit(sentinel)
	defer debug.SetMemoryLimit(original) // restore whatever was there for other tests

	gc := NewGCController("aggressive", 2_000_000, nil)
	if !gc.active {
		t.Fatal("test prerequisite: aggressive controller must be active")
	}

	if err := gc.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("WithGC: %v", err)
	}

	if cur := debug.SetMemoryLimit(-1); cur != sentinel {
		t.Fatalf("soft memory limit not restored after End: got %d, want %d", cur, sentinel)
	}
}

// TestGCController_SetLogger_EmitsGCEvents verifies that SetLogger wires the
// logger actually used by Begin/End: the "gc disabled" and "gc re-enabled"
// debug records must land in the injected sink, with the mode field set.
//
// The logger is a constructor parameter (audit OBS-01). Behind a test-only
// setter, these two records — the ones that answer "did GOGC=off actually
// hold, and how many cycles ran anyway?" — could not be seen from the binary
// at any verbosity.
//
// Not parallel: Begin/End (via WithGC) mutate the process-global GOGC through
// the package refcount. WithGC itself restores the original value on return,
// but the test stays sequential so no parallel test observes the temporary
// GC-off window or asserts global GC state concurrently.
func TestGCController_SetLogger_EmitsGCEvents(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gc := NewGCController("aggressive", 100, logger)
	if !gc.active {
		t.Fatal("test prerequisite: aggressive controller must be active")
	}

	if err := gc.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("WithGC: %v", err)
	}

	out := buf.String()
	for _, want := range []string{"gc disabled", "gc re-enabled", string(GCModeAggressive), "heap_alloc_bytes=", "gc_cycles="} {
		if !strings.Contains(out, want) {
			t.Errorf("log output missing %q: %s", want, out)
		}
	}
}

// TestGCController_WithGC_InactiveNoOp verifies that WithGC on an inactive
// controller still calls fn and propagates its result without touching GC.
func TestGCController_WithGC_InactiveNoOp(t *testing.T) {
	t.Parallel()

	gc := NewGCController("disabled", 2_000_000, nil)
	called := false
	err := gc.WithGC(func() error {
		called = true
		return nil
	})
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !called {
		t.Error("fn was not invoked")
	}
}

// TestGCController_NoUserMemoryLimit_AppliesSafeFloor verifies that when no
// GOMEMLIMIT is active (math.MaxInt64), Begin installs a finite soft limit at
// least 2*EstimateMemoryUsage(n).TotalBytes even with a DiscardHandler, and
// End restores math.MaxInt64 (PERF-01, ANOM-01).
//
// Not parallel: mutates and probes process-global GOGC and GOMEMLIMIT.
func TestGCController_NoUserMemoryLimit_AppliesSafeFloor(t *testing.T) {
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	const n uint64 = 10_000_000
	wantFloor := saturatingDouble(EstimateMemoryUsage(n).TotalBytes)

	// nil logger installs slog.DiscardHandler; safeLimit must still be computed
	// from non-STW /memory/classes/total:bytes and EstimateMemoryUsage(n).
	gc := NewGCController("auto", n, nil)
	if !gc.active {
		t.Fatal("test prerequisite: auto controller must be active for N=10M")
	}

	var activeLimit int64
	if err := gc.WithGC(func() error {
		activeLimit = debug.SetMemoryLimit(-1)
		return nil
	}); err != nil {
		t.Fatalf("WithGC: %v", err)
	}

	if activeLimit < wantFloor {
		t.Errorf("active GOMEMLIMIT below 2*EstimateMemoryUsage(10M): got %d, want >= %d", activeLimit, wantFloor)
	}
	if activeLimit == math.MaxInt64 {
		t.Errorf("active GOMEMLIMIT should be a finite OOM safety net, got math.MaxInt64")
	}
	if restored := debug.SetMemoryLimit(-1); restored != math.MaxInt64 {
		t.Errorf("GOMEMLIMIT not restored to math.MaxInt64 after End: got %d", restored)
	}
}

// TestGCController_UserMemoryLimit_Monotonicity verifies that an explicit
// user/container GOMEMLIMIT (0 < limit < math.MaxInt64) is preserved untouched
// during and after WithGC: neither raised when stricter than safeLimit nor
// lowered when more generous than safeLimit (PERF-01, ANOM-01).
//
// Not parallel: mutates and probes process-global GOMEMLIMIT.
func TestGCController_UserMemoryLimit_Monotonicity(t *testing.T) {
	tests := []struct {
		name      string
		userLimit int64
		n         uint64
	}{
		{
			name:      "stricter 64 MiB limit is not raised",
			userLimit: int64(64) << 20,
			n:         10_000_000,
		},
		{
			name:      "generous 4 GiB limit is not lowered",
			userLimit: int64(4) << 30,
			n:         10_000_000,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			origLimit := debug.SetMemoryLimit(tc.userLimit)
			defer debug.SetMemoryLimit(origLimit)

			gc := NewGCController("auto", tc.n, nil)
			if !gc.active {
				t.Fatal("test prerequisite: controller must be active")
			}

			var observedDuring int64
			if err := gc.WithGC(func() error {
				observedDuring = debug.SetMemoryLimit(-1)
				return nil
			}); err != nil {
				t.Fatalf("WithGC: %v", err)
			}

			if observedDuring != tc.userLimit {
				t.Errorf("user GOMEMLIMIT mutated during WithGC: got %d, want %d", observedDuring, tc.userLimit)
			}
			if after := debug.SetMemoryLimit(-1); after != tc.userLimit {
				t.Errorf("user GOMEMLIMIT not preserved after End: got %d, want %d", after, tc.userLimit)
			}
		})
	}
}

// TestComputeSafeMemoryLimit_AndOverflowGuards verifies the safeLimit formula
// and saturation guards against signed int64 overflow on both 32-bit and
// 64-bit targets (PERF-01).
func TestComputeSafeMemoryLimit_AndOverflowGuards(t *testing.T) {
	t.Parallel()

	t.Run("saturatingDouble", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			in   uint64
			want int64
		}{
			{0, 0},
			{1024, 2048},
			{uint64(math.MaxInt64 / 2), math.MaxInt64 - 1},
			{uint64(math.MaxInt64/2) + 1, math.MaxInt64},
			{math.MaxInt64, math.MaxInt64},
			{math.MaxUint64, math.MaxInt64},
		}
		for _, tc := range cases {
			if got := saturatingDouble(tc.in); got != tc.want {
				t.Errorf("saturatingDouble(%d) = %d, want %d", tc.in, got, tc.want)
			}
		}
	})

	t.Run("saturatingScaleSysBytes", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			in   uint64
			want int64
		}{
			{0, 0},
			{10 << 20, 30 << 20},
			{uint64(math.MaxInt64/3) + 1, math.MaxInt64},
			{uint64(math.MaxInt64), math.MaxInt64},
			{math.MaxUint64, math.MaxInt64},
		}
		for _, tc := range cases {
			if got := saturatingScaleSysBytes(tc.in); got != tc.want {
				t.Errorf("saturatingScaleSysBytes(%d) = %d, want %d", tc.in, got, tc.want)
			}
		}
		// A value just under MaxInt64/3 must remain strictly positive and finite.
		nearMax := saturatingScaleSysBytes(uint64(math.MaxInt64/3) - 1024)
		if nearMax <= 0 {
			t.Errorf("saturatingScaleSysBytes(nearMax) overflowed to %d", nearMax)
		}
	})

	t.Run("computeSafeMemoryLimit", func(t *testing.T) {
		t.Parallel()
		est10M := saturatingDouble(EstimateMemoryUsage(10_000_000).TotalBytes)

		// Cold-start small sysBytes: 2*EstimateMemoryUsage(10M) dominates 3*sysBytes.
		coldStart := computeSafeMemoryLimit(4<<20, 10_000_000)
		if coldStart != est10M {
			t.Errorf("cold-start safeLimit = %d, want %d (2*EstimateMemoryUsage(10M))", coldStart, est10M)
		}

		// Large existing heap: 3*sysBytes dominates 2*EstimateMemoryUsage(1M).
		const largeSys uint64 = 1 << 30
		warmHeap := computeSafeMemoryLimit(largeSys, 1_000_000)
		wantWarm := int64(3) << 30
		if warmHeap != wantWarm {
			t.Errorf("warm-heap safeLimit = %d, want %d", warmHeap, wantWarm)
		}

		// Huge n saturates to math.MaxInt64 without negative wrap-around.
		if got := computeSafeMemoryLimit(4<<20, math.MaxUint64); got != math.MaxInt64 {
			t.Errorf("computeSafeMemoryLimit(4MiB, MaxUint64) = %d, want math.MaxInt64", got)
		}

		// Huge sysBytes saturates to math.MaxInt64 without negative wrap-around.
		if got := computeSafeMemoryLimit(math.MaxUint64, 1_000_000); got != math.MaxInt64 {
			t.Errorf("computeSafeMemoryLimit(MaxUint64, 1M) = %d, want math.MaxInt64", got)
		}
	})
}

// TestRuntimeMetricsHelpers verifies non-STW metric helpers return sensible
// values on live runtime samples and handle unsupported sample kinds safely
// (PERF-01).
func TestRuntimeMetricsHelpers(t *testing.T) {
	t.Parallel()

	if got := sampleUint64(metrics.Sample{}); got != 0 {
		t.Errorf("sampleUint64(zero sample) = %d, want 0", got)
	}
	if total := readTotalMemoryBytes(); total == 0 {
		t.Error("readTotalMemoryBytes() returned 0, expected > 0")
	}
	heap, _ := readDebugMetrics()
	if heap == 0 {
		t.Error("readDebugMetrics() returned heapBytes == 0, expected > 0")
	}
}

// TestGCController_End_GCOnlyInAggressiveMode verifies that End() does not
// force a synchronous runtime.GC() in GCModeAuto (preserving bigfft's
// sync.Pools across calls), while GCModeAggressive still triggers one
// (PERF-01, ADR-0015 D5).
//
// Not parallel: observes process-wide GC cycle count and mutates GOGC/GOMEMLIMIT.
func TestGCController_End_GCOnlyInAggressiveMode(t *testing.T) {
	origPercent := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	// Settle any pending GC work before sampling the baseline cycle count.
	runtime.GC()
	_, beforeAuto := readDebugMetrics()

	gcAuto := NewGCController("auto", 10_000_000, nil)
	if err := gcAuto.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("auto WithGC: %v", err)
	}
	_, afterAuto := readDebugMetrics()
	if afterAuto != beforeAuto {
		t.Errorf("GCModeAuto End() triggered unexpected GC cycles: before=%d after=%d", beforeAuto, afterAuto)
	}

	gcAggressive := NewGCController("aggressive", 100, nil)
	if err := gcAggressive.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("aggressive WithGC: %v", err)
	}
	_, afterAggressive := readDebugMetrics()
	if afterAggressive <= afterAuto {
		t.Errorf("GCModeAggressive End() did not trigger synchronous GC: before=%d after=%d", afterAuto, afterAggressive)
	}
}

// TestGCController_DebugLogger_GatedSampling verifies that metrics sampling
// and debug records are skipped when debug logging is disabled, and emitted
// with exact gc_cycles=0 when debug logging is enabled (PERF-01).
//
// Not parallel: mutates process-global GOGC and GOMEMLIMIT.
func TestGCController_DebugLogger_GatedSampling(t *testing.T) {
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	var infoBuf bytes.Buffer
	infoLogger := slog.New(slog.NewTextHandler(&infoBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	gcInfo := NewGCController("auto", 10_000_000, infoLogger)
	if err := gcInfo.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("info WithGC: %v", err)
	}
	if gcInfo.sampledStart {
		t.Error("expected sampledStart=false when debug logging is disabled")
	}
	if infoBuf.Len() != 0 {
		t.Errorf("expected no log output at Info level, got: %s", infoBuf.String())
	}

	var debugBuf bytes.Buffer
	debugLogger := slog.New(slog.NewTextHandler(&debugBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gcDebug := NewGCController("auto", 10_000_000, debugLogger)
	if err := gcDebug.WithGC(func() error { return nil }); err != nil {
		t.Fatalf("debug WithGC: %v", err)
	}
	if !gcDebug.sampledStart {
		t.Error("expected sampledStart=true when debug logging is enabled")
	}
	out := debugBuf.String()
	for _, want := range []string{"gc disabled", "gc re-enabled", "mode=auto", "heap_alloc_bytes=", "gc_cycles=0"} {
		if !strings.Contains(out, want) {
			t.Errorf("debug log missing %q: %s", want, out)
		}
	}
}

// TestGCController_ConcurrentGoroutines_PanicSafe exercises concurrent WithGC
// callers under -race, including panicking workers and mixed loggers, and
// verifies that GOGC, GOMEMLIMIT, and gcActiveDepth are restored exactly once
// when all workers finish (ADR-0005, PERF-01).
//
// Not parallel: mutates and probes process-global GC state.
func TestGCController_ConcurrentGoroutines_PanicSafe(t *testing.T) {
	const sentinelPercent = 150
	origPercent := debug.SetGCPercent(sentinelPercent)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	const (
		workers = 8
		n       = uint64(10_000_000)
	)
	wantFloor := saturatingDouble(EstimateMemoryUsage(n).TotalBytes)

	entered := make(chan struct{}, workers)
	release := make(chan struct{})
	var wg sync.WaitGroup

	released := false
	defer func() {
		if !released {
			close(release)
		}
		wg.Wait()
	}()

	debugLogger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))

	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			mode := "auto"
			if id%2 == 1 {
				mode = "aggressive"
			}
			var logger *slog.Logger
			if id%2 == 0 {
				logger = debugLogger
			}
			gc := NewGCController(mode, n, logger)
			defer func() {
				_ = recover()
			}()
			_ = gc.WithGC(func() error {
				entered <- struct{}{}
				<-release
				if id < 2 {
					panic("simulated concurrent worker panic")
				}
				return nil
			})
		}(i)
	}

	for range workers {
		<-entered
	}

	if cur := debug.SetGCPercent(-1); cur != -1 {
		t.Errorf("GC must be disabled while concurrent workers are active: got %d, want -1", cur)
	}
	if curLimit := debug.SetMemoryLimit(-1); curLimit < wantFloor || curLimit == math.MaxInt64 {
		t.Errorf("active GOMEMLIMIT = %d, want finite value >= %d", curLimit, wantFloor)
	}
	gcGlobalMu.Lock()
	depth := gcActiveDepth
	gcGlobalMu.Unlock()
	if depth != workers {
		t.Errorf("gcActiveDepth = %d, want %d", depth, workers)
	}

	released = true
	close(release)
	wg.Wait()

	gcGlobalMu.Lock()
	finalDepth := gcActiveDepth
	gcGlobalMu.Unlock()
	if finalDepth != 0 {
		t.Errorf("gcActiveDepth not zero after all workers finished: got %d", finalDepth)
	}
	if cur := debug.SetGCPercent(sentinelPercent); cur != sentinelPercent {
		t.Errorf("GOGC not restored after concurrent panic-safe run: got %d, want %d", cur, sentinelPercent)
	}
	if curLimit := debug.SetMemoryLimit(-1); curLimit != math.MaxInt64 {
		t.Errorf("GOMEMLIMIT not restored to math.MaxInt64: got %d", curLimit)
	}
}

// TestGCController_UnbalancedEnd_DoesNotClobberGlobalState verifies that a
// stray End() without a matching Begin() neither underflows gcActiveDepth nor
// overwrites GOGC/GOMEMLIMIT with zero values (ADR-0005).
//
// Not parallel: probes process-global GC state.
func TestGCController_UnbalancedEnd_DoesNotClobberGlobalState(t *testing.T) {
	const (
		sentinelPercent       = 125
		sentinelLimit   int64 = int64(256) << 20
	)
	origPercent := debug.SetGCPercent(sentinelPercent)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(sentinelLimit)
	defer debug.SetMemoryLimit(origLimit)

	gc := NewGCController("auto", 2_000_000, nil)
	gc.End()

	if cur := debug.SetGCPercent(sentinelPercent); cur != sentinelPercent {
		t.Errorf("unbalanced End() clobbered GOGC: got %d, want %d", cur, sentinelPercent)
	}
	if curLimit := debug.SetMemoryLimit(-1); curLimit != sentinelLimit {
		t.Errorf("unbalanced End() clobbered GOMEMLIMIT: got %d, want %d", curLimit, sentinelLimit)
	}
}

// TestGCController_NestedLargerN_RaisesMemoryLimit verifies that when a nested
// controller with a larger n begins while a smaller controller is already
// active (and no user GOMEMLIMIT was set), GOMEMLIMIT is monotonically raised
// to cover the larger calculation, then restored on the last End (ANOM-02, PERF-03).
//
// Not parallel: mutates and probes process-global GOGC and GOMEMLIMIT.
func TestGCController_NestedLargerN_RaisesMemoryLimit(t *testing.T) {
	origPercent := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	cSmall := NewGCController("auto", 2_000_000, nil)
	cLarge := NewGCController("auto", 1_000_000_000, nil)

	cSmall.Begin()
	defer cSmall.End()
	limitSmall := debug.SetMemoryLimit(-1)

	cLarge.Begin()
	limitLarge := debug.SetMemoryLimit(-1)
	wantFloor := saturatingDouble(EstimateMemoryUsage(1_000_000_000).TotalBytes)
	if limitLarge < wantFloor {
		t.Errorf("nested larger Begin did not raise GOMEMLIMIT: got %d, want >= %d", limitLarge, wantFloor)
	}
	if limitLarge <= limitSmall {
		t.Errorf("nested larger GOMEMLIMIT (%d) should exceed smaller (%d)", limitLarge, limitSmall)
	}

	cLarge.End()
	cSmall.End()
	if restored := debug.SetMemoryLimit(-1); restored != math.MaxInt64 {
		t.Errorf("GOMEMLIMIT not restored after nested End: got %d", restored)
	}
}

// TestGCController_DoubleBeginEnd_Idempotent verifies that repeated Begin() or
// End() calls on the same controller instance are idempotent and cannot corrupt
// gcActiveDepth (ANOM-02).
//
// Not parallel: mutates and probes process-global GC state.
func TestGCController_DoubleBeginEnd_Idempotent(t *testing.T) {
	origPercent := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	gc := NewGCController("auto", 2_000_000, nil)
	gc.Begin()
	gc.Begin() // idempotent no-op

	gcGlobalMu.Lock()
	depth := gcActiveDepth
	gcGlobalMu.Unlock()
	if depth != 1 {
		t.Errorf("double Begin() incremented gcActiveDepth to %d, want 1", depth)
	}

	gc.End()
	gc.End() // idempotent no-op

	gcGlobalMu.Lock()
	finalDepth := gcActiveDepth
	gcGlobalMu.Unlock()
	if finalDepth != 0 {
		t.Errorf("double End() left gcActiveDepth = %d, want 0", finalDepth)
	}
}

// TestGCController_MixedAggressiveAuto_PreservesDeferredGC verifies that when
// an aggressive controller finishes while an auto controller is still active,
// the final End() of the auto controller still executes the deferred
// synchronous runtime.GC() requested by the aggressive caller (ANOM-02).
//
// Not parallel: observes process-wide GC cycle count and mutates GOGC/GOMEMLIMIT.
func TestGCController_MixedAggressiveAuto_PreservesDeferredGC(t *testing.T) {
	origPercent := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	runtime.GC()
	_, before := readDebugMetrics()

	cAuto := NewGCController("auto", 2_000_000, nil)
	cAggr := NewGCController("aggressive", 100, nil)

	cAuto.Begin()
	cAggr.Begin()
	cAggr.End() // cAuto still active -> GC deferred until last End
	_, mid := readDebugMetrics()
	if mid != before {
		t.Errorf("aggressive End while auto active ran GC early: before=%d mid=%d", before, mid)
	}

	cAuto.End() // last End -> deferred aggressive GC must run now
	_, after := readDebugMetrics()
	if after <= mid {
		t.Errorf("final End did not execute deferred aggressive runtime.GC(): mid=%d after=%d", mid, after)
	}
}

// TestGCController_NoReadMemStatsInSource is a static regression guard
// ensuring gc_control.go never reintroduces stop-the-world runtime.ReadMemStats
// calls (PERF-01, ANOM-01).
func TestGCController_NoReadMemStatsInSource(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "gc_control.go", nil, 0)
	if err != nil {
		t.Fatalf("parse gc_control.go: %v", err)
	}

	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "ReadMemStats" {
			t.Errorf("gc_control.go calls ReadMemStats at %s; use non-STW runtime/metrics instead",
				fset.Position(sel.Pos()))
		}
		return true
	})
}
