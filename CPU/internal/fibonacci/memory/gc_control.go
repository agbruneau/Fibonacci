package memory

import (
	"context"
	"log/slog"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
)

// GCMode controls the garbage collector behavior during calculation.
type GCMode string

const (
	GCModeAuto       GCMode = "auto"
	GCModeAggressive GCMode = "aggressive"
	GCModeDisabled   GCMode = "disabled"
)

// GCAutoThreshold is the minimum N for auto GC control to activate.
const GCAutoThreshold uint64 = 1_000_000

// DefaultMemoryLimitMultiplier is the factor applied to the runtime's total
// mapped bytes (/memory/classes/total:bytes) to derive the soft GOMEMLIMIT
// floor installed while GC is disabled (combined with 2*EstimateMemoryUsage(n)
// so cold-start runs do not throttle below their expected working set;
// PERF-01). It acts as an OOM safety net: if the calculation runs away, the Go
// runtime will trigger emergency GC instead of letting the process consume
// unbounded memory.
//
// The value (3.0) is a headroom setting, not a measured one: it is meant to
// leave room for the doubling-loop working set (a + b + temp + arena)
// without giving up the OOM guard. Audit R4.2 named the constant and moved
// it here; it did not measure it, and no artifact in the repo pins 3.0
// against any other factor.
const DefaultMemoryLimitMultiplier = 3.0

const (
	metricTotalBytes  = "/memory/classes/total:bytes"
	metricHeapObjects = "/memory/classes/heap/objects:bytes"
	metricGCCycles    = "/gc/cycles/total:gc-cycles"
)

// Concurrency-safe process-wide GC control (A2-01 / ADR-0005).
//
// GOGC and the soft memory limit are process-global, but in comparison mode
// (--algo all, N >= GCAutoThreshold) several GCControllers run concurrently via
// errgroup. A naive per-controller save/restore is unsafe: the second Begin
// captures -1 as its "original", and the first End restores GOGC (or drops the
// OOM memory limit) while a sibling is still computing a huge number.
//
// We serialize through a package-level refcount: only the first active Begin
// disables GC and records the TRUE original GOGC and soft memory limit; only the
// last active End restores both. Restoring (not zeroing) the memory limit keeps
// a user-supplied GOMEMLIMIT in effect across calculations. This preserves the
// panic-safe WithGC contract while making concurrent activation correct.
var (
	gcGlobalMu          sync.Mutex
	gcActiveDepth       int
	gcSavedPercent      int
	gcSavedMemLimit     int64
	gcAppliedLimit      int64
	gcAggressivePending bool
)

// GCController manages Go's garbage collector during intensive calculations.
// It disables GC during computation and restores it afterward, reducing
// pause times and memory overhead for large calculations.
//
// Concurrency contract: each *GCController instance is single-goroutine owned.
// Calling Begin, End, or WithGC concurrently on the same *GCController instance
// is unsupported because gc.begun.CompareAndSwap runs outside gcGlobalMu and can
// interleave with another goroutine's End/Begin on the same instance, leaving
// gcActiveDepth > 0 and GOGC = -1 permanently. Using multiple distinct
// *GCController instances concurrently across goroutines is safe because all
// process-global GOGC and GOMEMLIMIT updates are serialized under gcGlobalMu.
type GCController struct {
	mode          GCMode
	n             uint64
	active        bool
	begun         atomic.Bool
	logger        *slog.Logger
	startGCCycles uint64
	sampledStart  bool
}

// NewGCController creates a GC controller for the given mode and N.
//
// logger receives the "gc disabled" / "gc re-enabled" records, which report the
// heap size at each boundary and the number of cycles that ran anyway. A nil
// logger discards them.
//
// Before audit OBS-01 the logger was not a parameter at all: it defaulted to a
// no-op and the only way to change it was a test-only setter, so these two
// records — the ones that answer "did GOGC=off actually hold?" — could not be
// seen from the binary at any verbosity.
func NewGCController(mode string, n uint64, logger *slog.Logger) *GCController {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	gc := &GCController{mode: GCMode(mode), n: n, logger: logger}
	switch gc.mode {
	case GCModeAggressive:
		gc.active = true
	case GCModeAuto:
		gc.active = n >= GCAutoThreshold
	default:
		gc.active = false
	}
	return gc
}

// WithGC executes fn under GC control: it disables GC via Begin before running
// fn and guarantees restoration via a deferred End, even if fn panics. If fn
// panics, GC settings are restored before the panic is re-raised, preventing
// the silent process-wide GC leak that occurs when Begin/End are used directly
// and a panic escapes between the two calls.
//
// Returns the error returned by fn (nil on success).
func (gc *GCController) WithGC(fn func() error) (err error) {
	gc.Begin()
	defer gc.End()
	return fn()
}

// applyOrRaiseSafeLimitLocked installs or monotonically raises the process
// soft GOMEMLIMIT when no user-supplied limit was active before Begin.
// Caller must hold gcGlobalMu (ANOM-02, PERF-03).
func applyOrRaiseSafeLimitLocked(n uint64) {
	if gcSavedMemLimit != math.MaxInt64 {
		return
	}
	sysBytes := readTotalMemoryBytes()
	safeLimit := computeSafeMemoryLimit(sysBytes, n)
	if safeLimit > gcAppliedLimit && safeLimit < math.MaxInt64 {
		debug.SetMemoryLimit(safeLimit)
		gcAppliedLimit = safeLimit
	}
}

// Deprecated: Use WithGC() for panic-safe usage. Begin/End used directly leak
// GC settings if a panic escapes between the two calls.
//
// Begin disables GC if the controller is active. Calling Begin more than once
// on the same active controller without an intervening End is a no-op so the
// global refcount cannot be inflated (ANOM-02).
func (gc *GCController) Begin() {
	if !gc.active || !gc.begun.CompareAndSwap(false, true) {
		return
	}

	gcGlobalMu.Lock()
	if gcActiveDepth == 0 {
		// First active controller: capture the TRUE original GOGC and soft
		// memory limit, then disable GC process-wide. SetMemoryLimit(-1) reads
		// the current limit without changing it.
		gcSavedPercent = debug.SetGCPercent(-1)
		gcSavedMemLimit = debug.SetMemoryLimit(-1)
		gcAppliedLimit = 0
		gcAggressivePending = false
	}
	if gc.mode == GCModeAggressive {
		gcAggressivePending = true
	}
	// Install or monotonically raise the OOM safety net so a larger concurrent
	// calculation entering while a smaller one is active is never throttled to
	// the smaller sibling's floor (PERF-01, PERF-03, ANOM-01, ANOM-02).
	applyOrRaiseSafeLimitLocked(gc.n)
	gcActiveDepth++
	gcGlobalMu.Unlock()

	// Sample debug metrics only when debug logging is enabled, after GC has
	// been disabled so the cycle delta reflects only cycles that occurred
	// inside the guarded region, without any stop-the-world ReadMemStats pause
	// (PERF-01, ANOM-01).
	gc.startGCCycles = 0
	gc.sampledStart = false
	ctx := context.Background()
	if gc.logger.Enabled(ctx, slog.LevelDebug) {
		startHeap, startCycles := readDebugMetrics()
		gc.startGCCycles = startCycles
		gc.sampledStart = true
		gc.logger.LogAttrs(ctx, slog.LevelDebug, "gc disabled",
			slog.String("mode", string(gc.mode)),
			slog.Uint64("heap_alloc_bytes", startHeap),
		)
	}
}

// End restores original GC settings when the last active controller exits and
// triggers a synchronous collection if any controller in the active window ran
// in GCModeAggressive. Calling End without a matching Begin (or calling End
// twice) is a safe no-op that never disturbs sibling controllers (ANOM-02).
func (gc *GCController) End() {
	if !gc.active || !gc.begun.CompareAndSwap(true, false) {
		return
	}

	ctx := context.Background()
	debugEnabled := gc.logger.Enabled(ctx, slog.LevelDebug)
	var endHeap, endGCCycles uint64
	if debugEnabled {
		endHeap, endGCCycles = readDebugMetrics()
	}

	gcGlobalMu.Lock()
	last := false
	runGC := false
	if gcActiveDepth > 0 {
		gcActiveDepth--
		last = gcActiveDepth == 0
		if last {
			// Last active controller: no sibling is still computing, so it is safe
			// to restore the original GOGC and soft memory limit (restoring, not
			// zeroing, so a pre-existing GOMEMLIMIT survives).
			debug.SetGCPercent(gcSavedPercent)
			debug.SetMemoryLimit(gcSavedMemLimit)
			gcAppliedLimit = 0
			runGC = gcAggressivePending
			gcAggressivePending = false
		}
	}
	gcGlobalMu.Unlock()

	// Only trigger a synchronous GC when an aggressive controller ran in this
	// active window: forcing runtime.GC() on every auto calculation purges
	// bigfft's sync.Pools between back-to-back runs (benchmarks, calibration,
	// TUI) and adds STW latency to the final exiting worker (PERF-01, ANOM-01,
	// ANOM-02, ADR-0015 D5).
	if last && runGC {
		runtime.GC()
	}

	if debugEnabled {
		var gcCycles uint64
		if gc.sampledStart && endGCCycles >= gc.startGCCycles {
			gcCycles = endGCCycles - gc.startGCCycles
		}
		gc.logger.LogAttrs(ctx, slog.LevelDebug, "gc re-enabled",
			slog.String("mode", string(gc.mode)),
			slog.Uint64("heap_alloc_bytes", endHeap),
			slog.Uint64("gc_cycles", gcCycles),
		)
	}
}

// computeSafeMemoryLimit derives the soft GOMEMLIMIT floor installed while GC
// is disabled. Taking the maximum of 3*sysBytes and 2*EstimateMemoryUsage(n)
// prevents cold-start runs from throttling below the expected calculation
// working set (which previously triggered dozens to hundreds of emergency GC
// cycles under --algo all), while retaining an OOM safety net (PERF-01,
// ANOM-01).
func computeSafeMemoryLimit(sysBytes, n uint64) int64 {
	est := EstimateMemoryUsage(n)
	sysLimit := saturatingScaleSysBytes(sysBytes)
	estLimit := saturatingDouble(est.TotalBytes)
	return max(sysLimit, estLimit)
}

// saturatingScaleSysBytes computes int64(float64(sysBytes) * DefaultMemoryLimitMultiplier),
// clamping to math.MaxInt64 instead of overflowing signed 64-bit bounds
// (PERF-01).
func saturatingScaleSysBytes(sysBytes uint64) int64 {
	if sysBytes == 0 {
		return 0
	}
	scaled := float64(sysBytes) * DefaultMemoryLimitMultiplier
	// float64(math.MaxInt64) rounds up to 2^63, so any value strictly below it
	// converts to int64 without overflow; anything >= 2^63 must saturate.
	if scaled >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(scaled)
}

// saturatingDouble returns 2*v as int64, clamping to math.MaxInt64 on overflow
// so huge uint64 estimates never wrap negative on 32-bit or 64-bit targets
// (PERF-01).
func saturatingDouble(v uint64) int64 {
	const maxHalfInt64 = uint64(math.MaxInt64 / 2)
	if v > maxHalfInt64 {
		return math.MaxInt64
	}
	return int64(v * 2)
}

// readTotalMemoryBytes reads the runtime's total mapped bytes without a
// stop-the-world pause, replacing runtime.ReadMemStats.Sys (PERF-01, ANOM-01).
func readTotalMemoryBytes() uint64 {
	samples := [1]metrics.Sample{{Name: metricTotalBytes}}
	metrics.Read(samples[:])
	return sampleUint64(samples[0])
}

// readDebugMetrics reads heap object bytes and completed GC cycle count via
// runtime/metrics without stop-the-world pauses (PERF-01, ANOM-01).
func readDebugMetrics() (heapBytes, gcCycles uint64) {
	samples := [2]metrics.Sample{
		{Name: metricHeapObjects},
		{Name: metricGCCycles},
	}
	metrics.Read(samples[:])
	return sampleUint64(samples[0]), sampleUint64(samples[1])
}

// sampleUint64 extracts a uint64 metric value safely, returning 0 if the
// runtime reports a non-uint64 or unsupported sample kind.
func sampleUint64(s metrics.Sample) uint64 {
	if s.Value.Kind() == metrics.KindUint64 {
		return s.Value.Uint64()
	}
	return 0
}
