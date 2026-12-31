package fib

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

const (
	metricTotalBytes  = "/memory/classes/total:bytes"
	metricHeapObjects = "/memory/classes/heap/objects:bytes"
	metricGCCycles    = "/gc/cycles/total:gc-cycles"
)

var (
	gcGlobalMu          sync.Mutex
	gcActiveDepth       int
	gcSavedPercent      int
	gcSavedMemLimit     int64
	gcAppliedLimit      int64
	gcAggressivePending bool
)

// GCController manages Go garbage collection settings during intensive
// calculations via its panic-safe WithGC method. Each instance is designed for
// single-goroutine ownership; WithGC additionally guards defer gc.end() on
// gc.begin() winning the atomic CAS so concurrent calls on a shared instance
// cannot prematurely pair end() and leak GOGC=-1.
type GCController struct {
	mode          GCMode
	n             uint64
	active        bool
	begun         atomic.Bool
	logger        *slog.Logger
	startGCCycles uint64
	sampledStart  bool
}

// NewGCController creates a GCController for mode, target index n, and logger.
func NewGCController(mode GCMode, n uint64, logger *slog.Logger) *GCController {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	gc := &GCController{mode: mode, n: n, logger: logger}
	switch mode {
	case GCModeAggressive:
		gc.active = true
	case GCModeAuto:
		gc.active = n >= GCAutoThreshold
	default:
		gc.active = false
	}
	return gc
}

// WithGC executes fn under GC control, disabling GC for active controllers and
// guaranteeing restoration on return or panic. Only the goroutine whose begin()
// wins the atomic CAS registers defer gc.end(), eliminating shared-instance leaks.
func (gc *GCController) WithGC(fn func() error) error {
	if gc.begin() {
		defer gc.end()
	}
	return fn()
}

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

func (gc *GCController) begin() bool {
	if gc == nil || !gc.active || !gc.begun.CompareAndSwap(false, true) {
		return false
	}

	gcGlobalMu.Lock()
	if gcActiveDepth == 0 {
		gcSavedPercent = debug.SetGCPercent(-1)
		gcSavedMemLimit = debug.SetMemoryLimit(-1)
		gcAppliedLimit = 0
		gcAggressivePending = false
	}
	if gc.mode == GCModeAggressive {
		gcAggressivePending = true
	}
	applyOrRaiseSafeLimitLocked(gc.n)
	gcActiveDepth++
	gcGlobalMu.Unlock()

	gc.startGCCycles = 0
	gc.sampledStart = false
	ctx := context.Background()
	if gc.logger.Enabled(ctx, slog.LevelDebug) {
		startHeap, startCycles := readGCDebugMetrics()
		gc.startGCCycles = startCycles
		gc.sampledStart = true
		gc.logger.LogAttrs(ctx, slog.LevelDebug, "gc disabled",
			slog.String("mode", string(gc.mode)),
			slog.Uint64("heap_alloc_bytes", startHeap),
		)
	}
	return true
}

func (gc *GCController) end() {
	if gc == nil || !gc.active || !gc.begun.CompareAndSwap(true, false) {
		return
	}

	ctx := context.Background()
	debugEnabled := gc.logger.Enabled(ctx, slog.LevelDebug)
	var endHeap, endGCCycles uint64
	if debugEnabled {
		endHeap, endGCCycles = readGCDebugMetrics()
	}

	gcGlobalMu.Lock()
	last := false
	runGC := false
	if gcActiveDepth > 0 {
		gcActiveDepth--
		last = gcActiveDepth == 0
		if last {
			debug.SetGCPercent(gcSavedPercent)
			debug.SetMemoryLimit(gcSavedMemLimit)
			gcAppliedLimit = 0
			runGC = gcAggressivePending
			gcAggressivePending = false
		}
	}
	gcGlobalMu.Unlock()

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

func computeSafeMemoryLimit(sysBytes, n uint64) int64 {
	est := EstimateMemory(n)
	sysLimit := saturatingScaleSysBytes(sysBytes)
	estLimit := saturatingDouble(est.TotalBytes)
	return max(sysLimit, estLimit)
}

func saturatingScaleSysBytes(sysBytes uint64) int64 {
	const maxThirdInt64 = uint64(math.MaxInt64) / 3
	if sysBytes > maxThirdInt64 {
		return math.MaxInt64
	}
	return int64((sysBytes * 3) & math.MaxInt64)
}

func saturatingDouble(v uint64) int64 {
	const maxHalfInt64 = uint64(math.MaxInt64) / 2
	if v > maxHalfInt64 {
		return math.MaxInt64
	}
	return int64((v * 2) & math.MaxInt64)
}

func readTotalMemoryBytes() uint64 {
	samples := [1]metrics.Sample{{Name: metricTotalBytes}}
	metrics.Read(samples[:])
	return sampleUint64(samples[0])
}

func readGCDebugMetrics() (heapBytes, gcCycles uint64) {
	samples := [2]metrics.Sample{
		{Name: metricHeapObjects},
		{Name: metricGCCycles},
	}
	metrics.Read(samples[:])
	return sampleUint64(samples[0]), sampleUint64(samples[1])
}

func sampleUint64(s metrics.Sample) uint64 {
	if s.Value.Kind() == metrics.KindUint64 {
		return s.Value.Uint64()
	}
	return 0
}
