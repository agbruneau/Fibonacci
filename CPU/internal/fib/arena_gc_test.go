package fib

import (
	"bytes"
	"errors"
	"log/slog"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func TestArenaSizingAndThreeIndexNonAliasing(t *testing.T) {
	t.Parallel()

	// Unified threshold n <= 1000 produces an empty arena.
	for _, n := range []uint64{0, 1, 93, 999, 1000} {
		a := NewArena(n)
		if a.CapacityLimbs() != 0 || a.UsedLimbs() != 0 {
			t.Fatalf("NewArena(%d) cap=%d used=%d, want 0/0", n, a.CapacityLimbs(), a.UsedLimbs())
		}
		// Exhaustion fallback allocates independent slice of requested cap.
		s := a.Alloc(8)
		if len(s) != 0 || cap(s) != 8 {
			t.Fatalf("fallback Alloc(8) = len %d cap %d, want 0/8", len(s), cap(s))
		}
	}

	// Non-positive Alloc returns nil.
	aSmall := NewArena(1001)
	if aSmall.CapacityLimbs() == 0 {
		t.Fatal("NewArena(1001) should preallocate arena")
	}
	if s := aSmall.Alloc(0); s != nil {
		t.Fatalf("Alloc(0) = %v, want nil", s)
	}
	if s := aSmall.Alloc(-3); s != nil {
		t.Fatalf("Alloc(-3) = %v, want nil", s)
	}

	// Behavioral 3-index slicing check (0 unsafe): appending past slot1 capacity
	// must NOT overwrite slot2.
	a := NewArena(5000)
	limbsNeeded, slotLimbs, totalLimbs := ArenaSizingForN(5000)
	if limbsNeeded <= 0 || slotLimbs <= 0 || totalLimbs != slotLimbs*5 {
		t.Fatalf("unexpected sizing for 5000: (%d, %d, %d)", limbsNeeded, slotLimbs, totalLimbs)
	}
	s1 := a.Alloc(slotLimbs)
	s2 := a.Alloc(slotLimbs)
	if len(s1) != 0 || cap(s1) != slotLimbs || len(s2) != 0 || cap(s2) != slotLimbs {
		t.Fatalf("slot caps mismatch: s1(%d/%d) s2(%d/%d)", len(s1), cap(s1), len(s2), cap(s2))
	}
	s2 = append(s2, 0xCAFEBABEDEADBEEF)
	for range slotLimbs + 4 {
		s1 = append(s1, 0x1111222233334444)
	}
	if s2[0] != 0xCAFEBABEDEADBEEF {
		t.Fatalf("appending past s1 cap clobbered s2 (3-index slicing broken): got %#x", s2[0])
	}
	if a.UsedLimbs() != 2*slotLimbs {
		t.Fatalf("UsedLimbs = %d, want %d", a.UsedLimbs(), 2*slotLimbs)
	}
	a.Reset()
	if a.UsedLimbs() != 0 {
		t.Fatalf("UsedLimbs after Reset = %d, want 0", a.UsedLimbs())
	}

	// Nil Arena methods are safe no-ops.
	var nilArena *Arena
	nilArena.Reset()
	if nilArena.UsedLimbs() != 0 || nilArena.CapacityLimbs() != 0 {
		t.Fatal("nil Arena methods must return 0")
	}
	if (*Runner)(nil).Engine() != nil {
		t.Fatal("nil Runner.Engine() must return nil")
	}

	// Extreme n clamps cleanly without overflow.
	mNeed, mSlot, mTot := ArenaSizingForN(math.MaxUint64)
	if mNeed <= 0 || mSlot <= 0 || mTot <= 0 || mTot > MaxReasonableLimbs {
		t.Fatalf("ArenaSizingForN(MaxUint64) = (%d, %d, %d), want positive <= %d", mNeed, mSlot, mTot, MaxReasonableLimbs)
	}

	// Verify 64.0 fixed division regardless of host word size.
	const testN uint64 = 10_000_000
	wantLimbs := int(BitsFor(testN)/64.0) + 1
	gotLimbs, _, _ := ArenaSizingForN(testN)
	if gotLimbs != wantLimbs {
		t.Fatalf("ArenaSizingForN(%d) limbsNeeded = %d, want %d", testN, gotLimbs, wantLimbs)
	}
}

func TestFastStateRelease_OverLimitOrderAndNoAlias(t *testing.T) {
	t.Parallel()

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()

	// Construct an over-limit Nat (> 50_000_000 bits -> > 781_250 limbs).
	overLimbs := MaxPooledBitLen/64 + 2
	bigNat := make(arith.Nat, overLimbs)
	bigNat[overLimbs-1] = 1

	t.Run("overLimit_drops_state_after_clearing_aliases_and_resets", func(t *testing.T) {
		t.Parallel()
		s := &fastState{}
		s.prepareForN(eng, 2000)
		s.bump = eng.AcquireBump(4096)
		s.fk = bigNat

		sinkCalled := false
		finalizeFastStateReleaseTo(s, func(*fastState) {
			sinkCalled = true
		})

		if sinkCalled {
			t.Fatal("overLimit state must not be returned to pool/cache sink")
		}
		if s.fk != nil || s.fk1 != nil || s.t1 != nil || s.t2 != nil || s.t3 != nil {
			t.Fatal("clearStateAliases did not clear all Nat slots on overLimit path")
		}
		if s.bump != nil {
			t.Fatal("bump must be released and cleared on overLimit path")
		}
		if s.arena == nil || s.arena.UsedLimbs() != 0 {
			t.Fatal("small arena should be reset before drop check")
		}
	})

	t.Run("nominal_clears_aliases_and_returns_to_sink", func(t *testing.T) {
		t.Parallel()
		s := &fastState{}
		s.prepareForN(eng, 2000)
		s.fk = append(s.fk, 42)
		s.bump = eng.AcquireBump(4096)

		var got *fastState
		finalizeFastStateReleaseTo(s, func(st *fastState) {
			got = st
		})
		if got != s {
			t.Fatal("nominal state was not delivered to sink")
		}
		if s.fk != nil || s.fk1 != nil || s.t1 != nil || s.t2 != nil || s.t3 != nil {
			t.Fatal("clearStateAliases did not clear all Nat slots on nominal path")
		}
		if s.arena.UsedLimbs() != 0 {
			t.Fatal("arena was not reset")
		}
		if s.bump != nil {
			s.bump.Release()
		}
	})

	t.Run("oversized_arena_and_bump_dropped", func(t *testing.T) {
		t.Parallel()
		s := &fastState{}
		s.arena = &Arena{buf: make([]uint64, 16), offset: 4}
		s.arenaCapLimbs = maxArenaPoolLimbs + 1
		s.bump = eng.AcquireBump(4096)
		s.fftBumpCap = 4096

		var got *fastState
		finalizeFastStateReleaseTo(s, func(st *fastState) {
			got = st
		})
		if got != s {
			t.Fatal("state with non-overlimit Nat slots should reach sink after dropping oversized arena")
		}
		if s.arena != nil || s.arenaCapLimbs != 0 || s.bump != nil {
			t.Fatal("oversized arena (> 50M limbs) and companion bump were not dropped")
		}
	})

	t.Run("releaseArenaBeforeGiantFinal", func(t *testing.T) {
		t.Parallel()
		s := &fastState{}
		s.prepareForN(eng, 2000)
		s.bump = eng.AcquireBump(4096)
		s.releaseArenaBeforeGiantFinal(eng)
		if s.arena != nil || s.arenaCapLimbs != 0 || s.bump != nil || s.fk != nil {
			t.Fatal("releaseArenaBeforeGiantFinal did not clear state")
		}
	})
}

func TestGCController_WithGC_ModesAndRestoration(t *testing.T) {
	// Mutates process-global GOGC and GOMEMLIMIT: must not run t.Parallel().
	origPercent := debug.SetGCPercent(100)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	// Disabled mode is inactive.
	gcDis := NewGCController(GCModeDisabled, 2_000_000, nil)
	if gcDis.active {
		t.Fatal("disabled mode must not be active")
	}
	called := false
	if err := gcDis.WithGC(func() error { called = true; return nil }); err != nil || !called {
		t.Fatalf("WithGC disabled: called=%v err=%v", called, err)
	}

	// Auto mode threshold at GCAutoThreshold (1M).
	if NewGCController(GCModeAuto, GCAutoThreshold-1, nil).active {
		t.Fatal("auto below threshold must be inactive")
	}
	if !NewGCController(GCModeAuto, GCAutoThreshold, nil).active {
		t.Fatal("auto at threshold must be active")
	}

	// Auto mode installs >= 2*EstimateMemory(n) when GOMEMLIMIT == MaxInt64, and restores MaxInt64.
	const n uint64 = 10_000_000
	wantFloor := saturatingDouble(EstimateMemory(n).TotalBytes)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gcAuto := NewGCController(GCModeAuto, n, logger)
	var insidePercent int
	var insideLimit int64
	sentinelErr := errors.New("boom")
	err := gcAuto.WithGC(func() error {
		insidePercent = debug.SetGCPercent(-1)
		insideLimit = debug.SetMemoryLimit(-1)
		return sentinelErr
	})
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("WithGC err = %v, want %v", err, sentinelErr)
	}
	if insidePercent != -1 {
		t.Fatalf("GOGC inside WithGC = %d, want -1", insidePercent)
	}
	if insideLimit < wantFloor || insideLimit == math.MaxInt64 {
		t.Fatalf("GOMEMLIMIT inside WithGC = %d, want finite >= %d", insideLimit, wantFloor)
	}
	if cur := debug.SetGCPercent(100); cur != 100 {
		t.Fatalf("GOGC not restored: got %d", cur)
	}
	if cur := debug.SetMemoryLimit(-1); cur != math.MaxInt64 {
		t.Fatalf("GOMEMLIMIT not restored to MaxInt64: got %d", cur)
	}
	out := logBuf.String()
	for _, want := range []string{"gc disabled", "gc re-enabled", "heap_alloc_bytes=", "gc_cycles="} {
		if !strings.Contains(out, want) {
			t.Errorf("debug log missing %q: %s", want, out)
		}
	}

	// User GOMEMLIMIT != MaxInt64 is preserved untouched.
	const userLimit int64 = 64 << 20
	debug.SetMemoryLimit(userLimit)
	var observedUser int64
	_ = NewGCController(GCModeAuto, n, nil).WithGC(func() error {
		observedUser = debug.SetMemoryLimit(-1)
		return nil
	})
	if observedUser != userLimit || debug.SetMemoryLimit(-1) != userLimit {
		t.Fatalf("user GOMEMLIMIT clobbered: during=%d after=%d want=%d", observedUser, debug.SetMemoryLimit(-1), userLimit)
	}
	debug.SetMemoryLimit(math.MaxInt64)

	// Aggressive mode triggers final runtime.GC() and recovers panic safely.
	runtime.GC()
	_, beforeAggr := readGCDebugMetrics()
	var panicked any
	func() {
		defer func() { panicked = recover() }()
		_ = NewGCController(GCModeAggressive, 100, nil).WithGC(func() error {
			panic("panic inside WithGC")
		})
	}()
	if panicked == nil {
		t.Fatal("expected panic to propagate")
	}
	if cur := debug.SetGCPercent(100); cur != 100 {
		t.Fatalf("GOGC not restored after panic: %d", cur)
	}
	_, afterAggr := readGCDebugMetrics()
	if afterAggr <= beforeAggr {
		t.Fatalf("aggressive WithGC did not run final GC: before=%d after=%d", beforeAggr, afterAggr)
	}
}

func TestGCController_ConcurrentWithGC_PanicSafe(t *testing.T) {
	const sentinelPercent = 150
	origPercent := debug.SetGCPercent(sentinelPercent)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	const workers = 8
	const n = uint64(10_000_000)
	entered := make(chan struct{}, workers)
	release := make(chan struct{})
	var wg sync.WaitGroup

	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			mode := GCModeAuto
			if id%2 == 1 {
				mode = GCModeAggressive
			}
			gc := NewGCController(mode, n, nil)
			defer func() { _ = recover() }()
			_ = gc.WithGC(func() error {
				entered <- struct{}{}
				<-release
				if id < 2 {
					panic("worker panic")
				}
				return nil
			})
		}(i)
	}

	for range workers {
		<-entered
	}
	if cur := debug.SetGCPercent(-1); cur != -1 {
		t.Errorf("GOGC must be -1 while workers active, got %d", cur)
	}
	close(release)
	wg.Wait()

	gcGlobalMu.Lock()
	depth := gcActiveDepth
	gcGlobalMu.Unlock()
	if depth != 0 {
		t.Fatalf("gcActiveDepth = %d, want 0", depth)
	}
	if cur := debug.SetGCPercent(sentinelPercent); cur != sentinelPercent {
		t.Fatalf("GOGC = %d, want %d", cur, sentinelPercent)
	}
	if cur := debug.SetMemoryLimit(-1); cur != math.MaxInt64 {
		t.Fatalf("GOMEMLIMIT = %d, want MaxInt64", cur)
	}

	// Saturation helpers + sampleUint64 guard
	if sampleUint64(metrics.Sample{}) != 0 {
		t.Fatal("sampleUint64(empty) != 0")
	}
	if saturatingDouble(math.MaxUint64) != math.MaxInt64 {
		t.Fatal("saturatingDouble(MaxUint64) != MaxInt64")
	}
	if saturatingScaleSysBytes(math.MaxUint64) != math.MaxInt64 {
		t.Fatal("saturatingScaleSysBytes(MaxUint64) != MaxInt64")
	}
	if computeSafeMemoryLimit(0, 100) < 0 {
		t.Fatal("computeSafeMemoryLimit negative")
	}
}

func TestGCController_SharedInstanceConcurrentWithGC_NoLeak(t *testing.T) {
	// Verifies that sharing a single *GCController across goroutines cannot leak
	// GOGC=-1 because WithGC only registers defer gc.end() when gc.begin() wins CAS.
	const sentinelPercent = 100
	origPercent := debug.SetGCPercent(sentinelPercent)
	defer debug.SetGCPercent(origPercent)
	origLimit := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(origLimit)

	shared := NewGCController(GCModeAggressive, 10_000_000, nil)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = shared.WithGC(func() error {
				runtime.Gosched()
				return nil
			})
		}()
	}
	close(start)
	wg.Wait()

	gcGlobalMu.Lock()
	depth := gcActiveDepth
	gcGlobalMu.Unlock()
	if depth != 0 {
		t.Fatalf("gcActiveDepth = %d after shared WithGC, want 0", depth)
	}
	if cur := debug.SetGCPercent(sentinelPercent); cur != sentinelPercent {
		t.Fatalf("GOGC leaked after shared WithGC: got %d, want %d", cur, sentinelPercent)
	}
	if cur := debug.SetMemoryLimit(-1); cur != math.MaxInt64 {
		t.Fatalf("GOMEMLIMIT leaked after shared WithGC: got %d, want MaxInt64", cur)
	}
}
