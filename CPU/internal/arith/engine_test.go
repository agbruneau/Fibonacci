package arith

import (
	"context"
	"errors"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEngineConfigAndClose(t *testing.T) {
	t.Parallel()

	eDef := NewEngine(EngineConfig{})
	wantWorkers := max(1, runtime.GOMAXPROCS(0))
	if got := eDef.Workers(); got != wantWorkers {
		t.Fatalf("default Workers() = %d, want %d", got, wantWorkers)
	}
	if got := eDef.NTTThresholdLimbs(); got != DefaultNTTThresholdLimbs {
		t.Fatalf("default NTTThresholdLimbs() = %d, want %d", got, DefaultNTTThresholdLimbs)
	}
	if err := eDef.Close(); err != nil {
		t.Fatalf("first Close() failed: %v", err)
	}
	if err := eDef.Close(); err != nil {
		t.Fatalf("second Close() not idempotent: %v", err)
	}

	var nilEng *Engine
	if nilEng.Workers() != 0 || nilEng.NTTThresholdLimbs() != 0 {
		t.Fatal("nil Engine accessors must return 0")
	}
	if err := nilEng.Close(); err != nil {
		t.Fatalf("nil Engine.Close() = %v, want nil", err)
	}

	eDisabled := NewEngine(EngineConfig{
		Workers:              2,
		FFTThresholdBits:     -5,
		FermatRecThreshold:   -1,
		NTTThresholdLimbs:    -99,
		NTTPlanCacheMaxBytes: -1,
		ForcePureGo:          true,
	})
	if eDisabled.Workers() != 2 {
		t.Fatalf("Workers() = %d, want 2", eDisabled.Workers())
	}
	if eDisabled.NTTThresholdLimbs() != ThresholdDisabled {
		t.Fatalf("NTTThresholdLimbs() = %d, want %d", eDisabled.NTTThresholdLimbs(), ThresholdDisabled)
	}
	if eDisabled.cfg.FFTThresholdBits != ThresholdDisabled ||
		eDisabled.cfg.FermatRecThreshold != ThresholdDisabled ||
		eDisabled.cfg.NTTPlanCacheMaxBytes != ThresholdDisabled {
		t.Fatalf("expected negative config values normalized to ThresholdDisabled, got %+v", eDisabled.cfg)
	}

	// Concurrent Close() race check.
	eConc := NewEngine(EngineConfig{Workers: 4})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := eConc.Close(); err != nil {
				t.Errorf("concurrent Close() failed: %v", err)
			}
		}()
	}
	wg.Wait()
	if eConc.TryAcquireWorker() {
		t.Fatal("TryAcquireWorker must fail after Close")
	}
}

func TestEngineNonBlockingAntiDeadlock(t *testing.T) {
	t.Parallel()

	e1 := NewEngine(EngineConfig{Workers: 1})
	defer func() { _ = e1.Close() }()
	if e1.TryAcquireWorker() {
		t.Fatal("Workers=1 must never allow TryAcquireWorker")
	}
	var seqCnt atomic.Int32
	if err := e1.Parallel3(
		func() error { seqCnt.Add(1); return nil },
		func() error { seqCnt.Add(1); return nil },
		func() error { seqCnt.Add(1); return nil },
	); err != nil || seqCnt.Load() != 3 {
		t.Fatalf("Workers=1 Parallel3 err=%v cnt=%d", err, seqCnt.Load())
	}
	boom2 := errors.New("boom2")
	if err := e1.Parallel3(
		func() error { return nil },
		func() error { return boom2 },
		func() error { return nil },
	); !errors.Is(err, boom2) {
		t.Fatalf("Workers=1 Parallel3 err2 = %v", err)
	}

	// 4-level nesting with Workers=2 must complete without deadlock.
	e2 := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = e2.Close() }()

	done := make(chan error, 1)
	go func() {
		done <- e2.Parallel3(
			func() error {
				return e2.Parallel2(
					func() error {
						var sum atomic.Int64
						e2.ParallelFor(100, 7, func(lo, hi int) {
							var inner atomic.Int64
							e2.ParallelFor(hi-lo, 3, func(ilo, ihi int) {
								inner.Add(int64(ihi - ilo))
							})
							sum.Add(inner.Load())
						})
						if sum.Load() != 100 {
							return errors.New("nested ParallelFor count mismatch")
						}
						return nil
					},
					func() error { return nil },
				)
			},
			func() error {
				return e2.Parallel2(func() error { return nil }, func() error { return nil })
			},
			func() error { return nil },
		)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("nested parallel execution failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nested parallel execution deadlocked")
	}

	if e2.workersInUse.Load() != 0 {
		t.Fatalf("workersInUse leaked: %d", e2.workersInUse.Load())
	}

	// Error propagation in Parallel2 and Parallel3.
	errBoom := errors.New("boom")
	if err := e2.Parallel2(func() error { return nil }, func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("Parallel2 err = %v, want %v", err, errBoom)
	}
	if err := e2.Parallel3(func() error { return nil }, func() error { return nil }, func() error { return errBoom }); !errors.Is(err, errBoom) {
		t.Fatalf("Parallel3 err = %v, want %v", err, errBoom)
	}

	// Panic propagation after wg.Wait().
	for _, tc := range []struct {
		name string
		fn   func()
	}{
		{
			name: "Parallel2",
			fn: func() {
				_ = e2.Parallel2(func() error { return nil }, func() error { panic("p2-panic") })
			},
		},
		{
			name: "Parallel3",
			fn: func() {
				_ = e2.Parallel3(func() error { return nil }, func() error { return nil }, func() error { panic("p3-panic") })
			},
		},
		{
			name: "ParallelFor",
			fn: func() {
				e2.ParallelFor(64, 8, func(lo, hi int) {
					if lo > 0 {
						panic("pfor-panic")
					}
				})
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var recovered any
			func() {
				defer func() {
					recovered = recover()
				}()
				tc.fn()
			}()
			if recovered == nil {
				t.Fatalf("%s did not propagate worker panic", tc.name)
			}
			if e2.workersInUse.Load() != 0 {
				t.Fatalf("workersInUse leaked after panic: %d", e2.workersInUse.Load())
			}
		})
	}
}

func TestPoolsBinarySearchAndLifecycle(t *testing.T) {
	t.Parallel()

	// Check bucketIndex boundary behavior on all 5 size tables (covering 6 pool families).
	tables := [][]int{
		wordSizes[:],
		largeWordSizes[:],
		fermatSizes[:],
		sliceSizes[:],
		bumpTierCaps[:],
	}
	for ti, tbl := range tables {
		if got := bucketIndex(tbl, 0); got != 0 {
			t.Fatalf("table %d size=0 got %d, want 0", ti, got)
		}
		if got := bucketIndex(tbl, -5); got != 0 {
			t.Fatalf("table %d size=-5 got %d, want 0", ti, got)
		}
		for i, v := range tbl {
			if got := bucketIndex(tbl, v); got != i {
				t.Fatalf("table %d exact v=%d got %d, want %d", ti, v, got, i)
			}
			if i > 0 && tbl[i-1]+1 < v {
				if got := bucketIndex(tbl, tbl[i-1]+1); got != i {
					t.Fatalf("table %d v=%d+1 got %d, want %d", ti, tbl[i-1], got, i)
				}
			}
		}
		if got := bucketIndex(tbl, tbl[len(tbl)-1]+1); got != -1 {
			t.Fatalf("table %d overflow got %d, want -1", ti, got)
		}
	}

	eng := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()

	// ReserveLargeCap: <= 16M is no-op, nested & idempotent release.
	relSmall := eng.ReserveLargeCap(16 << 20)
	relSmall()
	relSmall()

	rel1 := eng.ReserveLargeCap(24 << 20)
	rel2 := eng.ReserveLargeCap(48 << 20)
	if bits.UintSize == 64 {
		if got := eng.pools.largeWordHintCap.Load(); got != 48<<20 {
			t.Fatalf("nested ReserveLargeCap = %d, want %d", got, 48<<20)
		}
	} else {
		if got := eng.pools.largeWordHintCap.Load(); got != 0 {
			t.Fatalf("32-bit ReserveLargeCap must be no-op, got %d", got)
		}
	}
	rel2()
	rel2() // idempotent
	if bits.UintSize == 64 {
		if got := eng.pools.largeWordHintCap.Load(); got != 24<<20 {
			t.Fatalf("after releasing inner ReserveLargeCap = %d, want %d", got, 24<<20)
		}
	}
	rel1()
	if got := eng.pools.largeWordHintCap.Load(); got != 0 {
		t.Fatalf("after releasing all ReserveLargeCap = %d, want 0", got)
	}
	eng.WarmForProductLimbs(1_500_000)
	eng.PurgeLargePools()

	// Borrowed slices remain valid during concurrent PurgeLargePools.
	sp, s := eng.pools.acquireWordSlicePtr(2000)
	s[0] = 0x1234
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			eng.PurgeLargePools()
		}()
	}
	wg.Wait()
	if s[0] != 0x1234 {
		t.Fatal("borrowed slice mutated by PurgeLargePools")
	}
	eng.pools.releaseWordSlicePtr(sp)

	// WarmForProductLimbs monotone per Engine and never pre-warms > 16M.
	eng.WarmForProductLimbs(1024)
	w1 := eng.pools.warmedProductLimbs.Load()
	eng.WarmForProductLimbs(512) // smaller -> no regression
	if eng.pools.warmedProductLimbs.Load() != w1 {
		t.Fatal("WarmForProductLimbs must be monotone")
	}
	eng.WarmForProductLimbs(64 << 20)
	if eng.pools.warmedProductLimbs.Load() != 64<<20 {
		t.Fatal("WarmForProductLimbs did not advance")
	}

	// Nil engine lifecycle helpers are safe no-ops.
	var nilEng *Engine
	nilEng.WarmForProductLimbs(100)
	nilEng.ReserveLargeCap(20 << 20)()
	nilEng.PurgeLargePools()
	nilEng.ReleaseWorker()

	// Exercise warm tiers, miss count, and oversized slice acquisition.
	engWarm := NewEngine(EngineConfig{Workers: 4})
	defer func() { _ = engWarm.Close() }()
	engWarm.WarmForProductLimbs(50)
	engWarm.WarmForProductLimbs(15_000)
	engWarm.WarmForProductLimbs(150_000)
	engWarm.WarmForProductLimbs(1_500_000)

	unpooled := make([]uint64, 70)
	engWarm.pools.releaseWordSlicePtr(&unpooled)
	if engWarm.pools.wordMissCount.Load() == 0 {
		t.Fatal("expected wordMissCount increment on non-bucket capacity")
	}
	engWarm.pools.releaseWordSlicePtr(nil)
	if spNil, sNil := engWarm.pools.acquireWordSlicePtr(0); spNil != nil || sNil != nil {
		t.Fatal("acquireWordSlicePtr(0) must return nil, nil")
	}

	// Multi-worker Parallel3 + ParallelFor edge cases.
	var p3Count atomic.Int64
	if err := engWarm.Parallel3(
		func() error { p3Count.Add(1); return nil },
		func() error { p3Count.Add(1); return nil },
		func() error { p3Count.Add(1); return nil },
	); err != nil || p3Count.Load() != 3 {
		t.Fatalf("Parallel3 multi-worker count=%d err=%v", p3Count.Load(), err)
	}
	engWarm.ParallelFor(0, 4, func(lo, hi int) { t.Fatal("should not run") })
	engWarm.ParallelFor(10, 0, func(lo, hi int) {})
}

func TestBindCancelTokenZeroAlloc(t *testing.T) {
	// Zero allocations on context.Background() and nil context.
	if allocs := testing.AllocsPerRun(20, func() {
		flag, stop, err := bindCancelToken(context.Background())
		if err != nil || flag != nil {
			t.Fatalf("unexpected result on Background: flag=%v err=%v", flag, err)
		}
		stop()
	}); allocs != 0 {
		t.Fatalf("bindCancelToken(Background) allocs = %v, want 0", allocs)
	}
	if allocs := testing.AllocsPerRun(20, func() {
		var nilCtx context.Context
		flag, stop, err := bindCancelToken(nilCtx)
		if err != nil || flag != nil {
			t.Fatalf("unexpected result on nil context: flag=%v err=%v", flag, err)
		}
		stop()
	}); allocs != 0 {
		t.Fatalf("bindCancelToken(nil) allocs = %v, want 0", allocs)
	}

	// Pre-canceled context returns ctx.Err().
	preCtx, preCancel := context.WithCancel(context.Background())
	preCancel()
	if _, _, err := bindCancelToken(preCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled bindCancelToken err = %v, want context.Canceled", err)
	}

	// Active context sets flag.Load() on cancel().
	ctx, cancel := context.WithCancel(context.Background())
	flag, stop, err := bindCancelToken(ctx)
	if err != nil || flag == nil {
		t.Fatalf("active bindCancelToken failed: flag=%v err=%v", flag, err)
	}
	if flag.Load() {
		t.Fatal("flag must be false before cancel")
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for !flag.Load() && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if !flag.Load() {
		t.Fatal("flag did not become true after cancel()")
	}
	stop()
}
