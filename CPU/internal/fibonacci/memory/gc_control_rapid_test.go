package memory

import (
	"errors"
	"math"
	"runtime"
	"runtime/debug"
	"testing"

	"pgregory.net/rapid"
)

func TestGCControllerRapid(t *testing.T) {
	savedPercent := debug.SetGCPercent(100)
	savedLimit := debug.SetMemoryLimit(math.MaxInt64)
	t.Cleanup(func() {
		debug.SetGCPercent(savedPercent)
		debug.SetMemoryLimit(savedLimit)
	})

	modes := []string{
		string(GCModeAuto),
		string(GCModeAggressive),
		string(GCModeDisabled),
		"invalid",
	}
	nChoices := []uint64{
		0,
		GCAutoThreshold - 1,
		GCAutoThreshold,
		10_000_000,
		1_000_000_000,
	}
	origLimits := []int64{
		math.MaxInt64,
		64 << 20,
		4 << 30,
	}
	origPercents := []int{100, 150}

	rapid.Check(t, func(rt *rapid.T) {
		origPercent := rapid.SampledFrom(origPercents).Draw(rt, "origPercent")
		origLimit := rapid.SampledFrom(origLimits).Draw(rt, "origLimit")
		poolSize := rapid.IntRange(1, 6).Draw(rt, "poolSize")

		controllers := make([]*GCController, poolSize)
		modelActive := make([]bool, poolSize)
		modelBegun := make([]bool, poolSize)
		modelMode := make([]string, poolSize)
		modelN := make([]uint64, poolSize)

		for i := range poolSize {
			m := rapid.SampledFrom(modes).Draw(rt, "mode")
			n := rapid.SampledFrom(nChoices).Draw(rt, "n")
			controllers[i] = NewGCController(m, n, nil)
			modelMode[i] = m
			modelN[i] = n
			switch GCMode(m) {
			case GCModeAggressive:
				modelActive[i] = true
			case GCModeAuto:
				modelActive[i] = n >= GCAutoThreshold
			default:
				modelActive[i] = false
			}
			if controllers[i].active != modelActive[i] {
				rt.Fatalf("controller[%d] active=%v, want %v (mode=%q n=%d)", i, controllers[i].active, modelActive[i], m, n)
			}
		}

		// Settle GC and install known baseline GOGC/GOMEMLIMIT for this trace.
		runtime.GC()
		debug.SetGCPercent(origPercent)
		debug.SetMemoryLimit(origLimit)

		var (
			modelDepth             int
			modelAggressivePending bool
			prevSafeLimit          int64
		)

		defer func() {
			for i, gc := range controllers {
				if modelBegun[i] {
					gc.End()
				}
			}
			debug.SetGCPercent(origPercent)
			debug.SetMemoryLimit(origLimit)
		}()

		assertInvariants := func() {
			gcGlobalMu.Lock()
			depth := gcActiveDepth
			applied := gcAppliedLimit
			aggrPending := gcAggressivePending
			savedPct := gcSavedPercent
			savedLim := gcSavedMemLimit
			gcGlobalMu.Unlock()

			if depth != modelDepth {
				rt.Fatalf("gcActiveDepth = %d, want %d", depth, modelDepth)
			}
			if aggrPending != modelAggressivePending {
				rt.Fatalf("gcAggressivePending = %v, want %v", aggrPending, modelAggressivePending)
			}

			if modelDepth > 0 {
				if savedPct != origPercent {
					rt.Fatalf("gcSavedPercent = %d, want %d", savedPct, origPercent)
				}
				if savedLim != origLimit {
					rt.Fatalf("gcSavedMemLimit = %d, want %d", savedLim, origLimit)
				}
				if curPct := debug.SetGCPercent(-1); curPct != -1 {
					rt.Fatalf("GOGC = %d while depth=%d, want -1", curPct, modelDepth)
				}
				curLim := debug.SetMemoryLimit(-1)
				if origLimit != math.MaxInt64 {
					if curLim != origLimit {
						rt.Fatalf("user GOMEMLIMIT mutated while active: got %d, want %d", curLim, origLimit)
					}
					if applied != 0 {
						rt.Fatalf("gcAppliedLimit = %d when user limit active, want 0", applied)
					}
				} else {
					if curLim == math.MaxInt64 || curLim <= 0 {
						rt.Fatalf("expected finite safe GOMEMLIMIT while active, got %d", curLim)
					}
					if curLim < prevSafeLimit {
						rt.Fatalf("safe GOMEMLIMIT decreased monotonically: %d < %d", curLim, prevSafeLimit)
					}
					if applied != curLim {
						rt.Fatalf("gcAppliedLimit = %d != active GOMEMLIMIT %d", applied, curLim)
					}
					prevSafeLimit = curLim
				}
			} else {
				if applied != 0 {
					rt.Fatalf("gcAppliedLimit = %d when depth=0, want 0", applied)
				}
				curPct := debug.SetGCPercent(origPercent)
				if curPct != origPercent {
					rt.Fatalf("GOGC not restored at depth=0: got %d, want %d", curPct, origPercent)
				}
				if curLim := debug.SetMemoryLimit(-1); curLim != origLimit {
					rt.Fatalf("GOMEMLIMIT not restored at depth=0: got %d, want %d", curLim, origLimit)
				}
			}
		}

		applyBeginModel := func(idx int) {
			if !modelActive[idx] || modelBegun[idx] {
				return
			}
			modelBegun[idx] = true
			if modelDepth == 0 {
				modelAggressivePending = false
				prevSafeLimit = 0
			}
			if modelMode[idx] == string(GCModeAggressive) {
				modelAggressivePending = true
			}
			modelDepth++
		}

		rt.Repeat(map[string]func(*rapid.T){
			"": func(_ *rapid.T) {
				assertInvariants()
			},
			"Begin": func(rt *rapid.T) {
				idx := rapid.IntRange(0, poolSize-1).Draw(rt, "idx")
				controllers[idx].Begin()
				applyBeginModel(idx)
				assertInvariants()
			},
			"End": func(rt *rapid.T) {
				idx := rapid.IntRange(0, poolSize-1).Draw(rt, "idx")
				willDropToZero := modelActive[idx] && modelBegun[idx] && modelDepth == 1
				expectedRunGC := willDropToZero && modelAggressivePending
				_, beforeCycles := readDebugMetrics()

				controllers[idx].End()

				if modelActive[idx] && modelBegun[idx] {
					modelBegun[idx] = false
					modelDepth--
					if modelDepth == 0 {
						modelAggressivePending = false
						prevSafeLimit = 0
					}
				}
				_, afterCycles := readDebugMetrics()
				if willDropToZero {
					if expectedRunGC && afterCycles <= beforeCycles {
						rt.Fatalf("aggressive End() did not trigger runtime.GC(): before=%d after=%d", beforeCycles, afterCycles)
					}
					if !expectedRunGC && afterCycles != beforeCycles {
						rt.Fatalf("non-aggressive End() triggered unexpected GC: before=%d after=%d", beforeCycles, afterCycles)
					}
				}
				assertInvariants()
			},
			"WithGCSuccess": func(rt *rapid.T) {
				idx := rapid.IntRange(0, poolSize-1).Draw(rt, "idx")
				sentinelErr := errors.New("calc err")
				returnErr := rapid.Bool().Draw(rt, "returnErr")

				willEnter := modelActive[idx] && !modelBegun[idx]
				willDropToZero := modelActive[idx] && (modelDepth == 0 && willEnter || modelBegun[idx] && modelDepth == 1)
				expectedAggr := modelAggressivePending || (modelActive[idx] && modelMode[idx] == string(GCModeAggressive))
				if modelDepth == 0 && !willEnter {
					expectedAggr = false
				}
				_, beforeCycles := readDebugMetrics()

				var insideObserved bool
				err := controllers[idx].WithGC(func() error {
					applyBeginModel(idx)
					assertInvariants()
					insideObserved = true
					if returnErr {
						return sentinelErr
					}
					return nil
				})
				if !insideObserved {
					rt.Fatalf("WithGC did not execute callback")
				}
				if returnErr && !errors.Is(err, sentinelErr) {
					rt.Fatalf("WithGC swallowed error: got %v", err)
				}
				if !returnErr && err != nil {
					rt.Fatalf("WithGC unexpected error: %v", err)
				}

				if modelActive[idx] && modelBegun[idx] {
					modelBegun[idx] = false
					modelDepth--
					if modelDepth == 0 {
						modelAggressivePending = false
						prevSafeLimit = 0
					}
				}
				_, afterCycles := readDebugMetrics()
				if willDropToZero {
					if expectedAggr && afterCycles <= beforeCycles {
						rt.Fatalf("aggressive WithGC did not trigger runtime.GC(): before=%d after=%d", beforeCycles, afterCycles)
					}
					if !expectedAggr && afterCycles != beforeCycles {
						rt.Fatalf("non-aggressive WithGC triggered unexpected GC: before=%d after=%d", beforeCycles, afterCycles)
					}
				}
				assertInvariants()
			},
			"WithGCPanic": func(rt *rapid.T) {
				idx := rapid.IntRange(0, poolSize-1).Draw(rt, "idx")

				willEnter := modelActive[idx] && !modelBegun[idx]
				willDropToZero := modelActive[idx] && (modelDepth == 0 && willEnter || modelBegun[idx] && modelDepth == 1)
				expectedAggr := modelAggressivePending || (modelActive[idx] && modelMode[idx] == string(GCModeAggressive))
				if modelDepth == 0 && !willEnter {
					expectedAggr = false
				}
				_, beforeCycles := readDebugMetrics()

				var recovered any
				func() {
					defer func() {
						recovered = recover()
					}()
					_ = controllers[idx].WithGC(func() error {
						applyBeginModel(idx)
						assertInvariants()
						panic("rapid-simulated-panic")
					})
				}()
				if recovered != "rapid-simulated-panic" {
					rt.Fatalf("WithGC panic did not propagate: got %v", recovered)
				}

				if modelActive[idx] && modelBegun[idx] {
					modelBegun[idx] = false
					modelDepth--
					if modelDepth == 0 {
						modelAggressivePending = false
						prevSafeLimit = 0
					}
				}
				_, afterCycles := readDebugMetrics()
				if willDropToZero {
					if expectedAggr && afterCycles <= beforeCycles {
						rt.Fatalf("aggressive WithGC panic did not trigger runtime.GC(): before=%d after=%d", beforeCycles, afterCycles)
					}
					if !expectedAggr && afterCycles != beforeCycles {
						rt.Fatalf("non-aggressive WithGC panic triggered unexpected GC: before=%d after=%d", beforeCycles, afterCycles)
					}
				}
				assertInvariants()
			},
		})
	})
}
