package arith

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
)

func TestFFTMulSqrParity(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{
		Workers:            4,
		FFTThresholdBits:   2048,
		FermatRecThreshold: 32,
	})
	defer eng.Close()

	sizes := []struct {
		nx, ny int
	}{
		{0, 100},
		{1, 200},
		{64, 64},
		{256, 256},
		{543, 543},
		{1024, 300},
		{2048, 2048},
		{40000, 40000},
	}

	for _, tc := range sizes {
		x := makePatternNat(tc.nx, uint64(tc.nx*17+3))
		y := makePatternNat(tc.ny, uint64(tc.ny*31+7))
		wantMul := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(y)))
		wantSqr := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(x)))

		gotMul, err := eng.MulFFT(context.Background(), nil, x, y)
		if err != nil {
			t.Fatalf("MulFFT(%d,%d) error: %v", tc.nx, tc.ny, err)
		}
		if Trim(gotMul).Cmp(Trim(wantMul)) != 0 {
			t.Fatalf("MulFFT(%d,%d) mismatch: got len=%d want len=%d", tc.nx, tc.ny, len(gotMul), len(wantMul))
		}

		// Aliasing dst == x
		dstAlias := append(Nat(nil), x...)
		gotAlias, err := eng.MulFFT(context.Background(), dstAlias, dstAlias, y)
		if err != nil || Trim(gotAlias).Cmp(Trim(wantMul)) != 0 {
			t.Fatalf("MulFFT(%d,%d) alias dst==x mismatch: err=%v", tc.nx, tc.ny, err)
		}

		gotSqr, err := eng.SqrFFT(context.Background(), nil, x)
		if err != nil {
			t.Fatalf("SqrFFT(%d) error: %v", tc.nx, err)
		}
		if Trim(gotSqr).Cmp(Trim(wantSqr)) != 0 {
			t.Fatalf("SqrFFT(%d) mismatch", tc.nx)
		}
		aliasSqr := append(Nat(nil), x...)
		if gotAliasSqr, aErr := eng.SqrFFT(context.Background(), aliasSqr, aliasSqr); aErr != nil || Trim(gotAliasSqr).Cmp(Trim(wantSqr)) != 0 {
			t.Fatalf("SqrFFT(%d) alias mismatch: err=%v", tc.nx, aErr)
		}
	}
}

func TestFFTCancelPanicPolicyAndThresholds(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{
		Workers:          4,
		FFTThresholdBits: 4096, // much smaller than any 1800-word floor
	})
	defer eng.Close()

	x := makePatternNat(256, 777) // 16384 bits > 4096 bits, < 1800 words
	y := makePatternNat(256, 888)
	want := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(y)))

	// FreeX/FreeY called at most once.
	var fx, fy atomic.Int32
	got, err := eng.Mul(context.Background(), nil, x, y, MulOpts{
		FreeX: func() { fx.Add(1) },
		FreeY: func() { fy.Add(1) },
	})
	if err != nil || Trim(got).Cmp(Trim(want)) != 0 {
		t.Fatalf("Mul FFT threshold mismatch: err=%v", err)
	}
	if fx.Load() != 1 || fy.Load() != 1 {
		t.Fatalf("Free counts = (%d,%d), want (1,1)", fx.Load(), fy.Load())
	}

	// ThresholdDisabled forces Tier 1 without error.
	gotTier1, err := eng.Mul(context.Background(), nil, x, y, MulOpts{FFTThresholdBits: ThresholdDisabled})
	if err != nil || Trim(gotTier1).Cmp(Trim(want)) != 0 {
		t.Fatalf("Mul ThresholdDisabled mismatch: err=%v", err)
	}

	// ForceFFT overrides ThresholdDisabled.
	gotForced, err := eng.Sqr(context.Background(), nil, x, MulOpts{
		FFTThresholdBits: ThresholdDisabled,
		ForceFFT:         true,
	})
	wantSqr := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(x)))
	if err != nil || Trim(gotForced).Cmp(Trim(wantSqr)) != 0 {
		t.Fatalf("Sqr ForceFFT mismatch: err=%v", err)
	}

	// Pre-canceled context returns context.Canceled cleanly.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := eng.MulFFT(cctx, nil, x, y); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled MulFFT = %v, want context.Canceled", err)
	}

	// Concurrent MulFFT / SqrFFT race safety.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			res, rerr := eng.MulFFT(context.Background(), nil, x, y)
			if rerr != nil || Trim(res).Cmp(Trim(want)) != 0 {
				t.Errorf("goroutine %d MulFFT err=%v", id, rerr)
			}
		}(g)
	}
	wg.Wait()
}

func TestFermatPlanAndLocalFFTCache(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{Workers: 2})
	defer eng.Close()

	if _, err := eng.NewFermatPlan(0); !errors.Is(err, ErrInvalidFFTParams) {
		t.Fatalf("NewFermatPlan(0) = %v, want ErrInvalidFFTParams", err)
	}
	if _, err := eng.NewFermatPlan(-5); !errors.Is(err, ErrInvalidFFTParams) {
		t.Fatalf("NewFermatPlan(-5) = %v, want ErrInvalidFFTParams", err)
	}

	ctx := context.Background()
	plan, err := eng.NewFermatPlan(512)
	if err != nil {
		t.Fatalf("NewFermatPlan(512) error: %v", err)
	}
	otherPlan, err := eng.NewFermatPlan(16384)
	if err != nil {
		t.Fatalf("NewFermatPlan(16384) error: %v", err)
	}

	ba := eng.AcquireBump(EstimateTransformBumpCapacity(512))
	defer ba.Release()

	x := makePatternNat(200, 101)
	y := makePatternNat(200, 202)
	wantMul := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(y)))
	wantSqr := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(x)))

	px, err := plan.Forward(ctx, x, ba)
	if err != nil {
		t.Fatalf("Forward(x) error: %v", err)
	}
	defer px.Release()

	pxClone := px.Clone()
	if pxClone.K != px.K || pxClone.N != px.N || len(pxClone.Values) != len(px.Values) {
		t.Fatalf("PolValues.Clone mismatch")
	}

	py, err := plan.Forward(ctx, y, ba)
	if err != nil {
		t.Fatalf("Forward(y) error: %v", err)
	}
	defer py.Release()

	// Shape mismatch across plans.
	if _, mErr := otherPlan.MulInverse(ctx, nil, px, py, ba); !errors.Is(mErr, ErrShapeMismatch) {
		t.Fatalf("otherPlan.MulInverse = %v, want ErrShapeMismatch", mErr)
	}

	gotMul, err := plan.MulInverse(ctx, nil, px, py, ba)
	if err != nil || Trim(gotMul).Cmp(Trim(wantMul)) != 0 {
		t.Fatalf("MulInverse mismatch: err=%v", err)
	}

	// MulInverseInPlace mutates a, preserves b.
	gotInPlace, err := plan.MulInverseInPlace(ctx, nil, px, py, ba)
	if err != nil || Trim(gotInPlace).Cmp(Trim(wantMul)) != 0 {
		t.Fatalf("MulInverseInPlace mismatch: err=%v", err)
	}

	// SqrInverseInPlace.
	px2, err := plan.Forward(ctx, x, ba)
	if err != nil {
		t.Fatalf("Forward(x) 2 error: %v", err)
	}
	defer px2.Release()
	gotSqr, err := plan.SqrInverseInPlace(ctx, nil, px2, ba)
	if err != nil || Trim(gotSqr).Cmp(Trim(wantSqr)) != 0 {
		t.Fatalf("SqrInverseInPlace mismatch: err=%v", err)
	}

	// LocalFFTCache: ptr+len dedup, slices.Equal dedup, readOnly rejection, [14] + overflow, idempotent Release.
	cache := NewLocalFFTCache(plan, ba)
	defer cache.Release()

	v1, err := cache.Get(ctx, x)
	if err != nil || !v1.readOnly {
		t.Fatalf("cache.Get(x) err=%v readOnly=%v", err, v1 != nil && v1.readOnly)
	}
	v2, err := cache.Get(ctx, x) // ptr+len hit
	if err != nil || v2 != v1 {
		t.Fatalf("cache.Get(x) ptr+len miss: v2=%p v1=%p err=%v", v2, v1, err)
	}
	xCopy := append(Nat(nil), x...)
	v3, err := cache.Get(ctx, xCopy) // slices.Equal hit
	if err != nil || v3 != v1 {
		t.Fatalf("cache.Get(xCopy) slices.Equal miss: v3=%p v1=%p err=%v", v3, v1, err)
	}

	// readOnly view rejected by *InPlace methods.
	if _, roErr := plan.SqrInverseInPlace(ctx, nil, v1, ba); !errors.Is(roErr, ErrInvalidFFTParams) {
		t.Fatalf("SqrInverseInPlace on readOnly = %v, want ErrInvalidFFTParams", roErr)
	}
	if _, roErr := plan.MulInverseInPlace(ctx, nil, v1, py, ba); !errors.Is(roErr, ErrInvalidFFTParams) {
		t.Fatalf("MulInverseInPlace on readOnly = %v, want ErrInvalidFFTParams", roErr)
	}
	// Allowed in read-only MulInverse.
	gotCachedMul, err := plan.MulInverse(ctx, nil, v1, py, ba)
	if err != nil || Trim(gotCachedMul).Cmp(Trim(wantMul)) != 0 {
		t.Fatalf("MulInverse with readOnly view mismatch: err=%v", err)
	}
	v1.Release() // must be a no-op on readOnly view

	// Exceed inline capacity [14] to exercise overflow slice + Release idempotence.
	for i := range 17 {
		elem := makePatternNat(100, uint64(5000+i))
		if _, gErr := cache.Get(ctx, elem); gErr != nil {
			t.Fatalf("cache.Get overflow %d error: %v", i, gErr)
		}
	}
	if len(cache.overflow) == 0 {
		t.Fatal("expected overflow entries after >14 unique keys")
	}
	cache.Release()
	cache.Release()

	// Closed engine rejected by NewFermatPlan & Forward.
	closedEng := NewEngine(EngineConfig{Workers: 1})
	_ = closedEng.Close()
	if _, cErr := closedEng.NewFermatPlan(512); !errors.Is(cErr, ErrEngineClosed) {
		t.Fatalf("closed NewFermatPlan = %v, want ErrEngineClosed", cErr)
	}
	closedPlan := plan
	closedPlan.eng = closedEng
	if _, cErr := closedPlan.Forward(ctx, x, nil); !errors.Is(cErr, ErrEngineClosed) {
		t.Fatalf("closed Forward = %v, want ErrEngineClosed", cErr)
	}

	// nil bump resolution + shape mismatch + canceled context across all FermatPlan methods.
	pxNil, err := plan.Forward(ctx, x, nil)
	if err != nil {
		t.Fatalf("Forward(nil bump) error: %v", err)
	}
	defer pxNil.Release()
	pyNil, err := plan.Forward(ctx, y, nil)
	if err != nil {
		t.Fatalf("Forward(y, nil bump) error: %v", err)
	}
	defer pyNil.Release()
	if res, mErr := plan.MulInverse(ctx, nil, pxNil, pyNil, nil); mErr != nil || Trim(res).Cmp(Trim(wantMul)) != 0 {
		t.Fatalf("MulInverse(nil bump) err=%v", mErr)
	}
	if res, mErr := plan.MulInverseInPlace(ctx, nil, pxNil, pyNil, nil); mErr != nil || Trim(res).Cmp(Trim(wantMul)) != 0 {
		t.Fatalf("MulInverseInPlace(nil bump) err=%v", mErr)
	}
	pxSqrNil, err := plan.Forward(ctx, x, nil)
	if err != nil {
		t.Fatalf("Forward(x, nil bump) sqr error: %v", err)
	}
	defer pxSqrNil.Release()
	if res, sErr := plan.SqrInverseInPlace(ctx, nil, pxSqrNil, nil); sErr != nil || Trim(res).Cmp(Trim(wantSqr)) != 0 {
		t.Fatalf("SqrInverseInPlace(nil bump) err=%v", sErr)
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, cErr := plan.SqrInverseInPlace(cctx, nil, px, nil); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("canceled SqrInverseInPlace = %v", cErr)
	}
	if _, cErr := plan.MulInverse(cctx, nil, px, py, nil); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("canceled MulInverse = %v", cErr)
	}
	if _, cErr := plan.MulInverseInPlace(cctx, nil, px, py, nil); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("canceled MulInverseInPlace = %v", cErr)
	}
	if _, mErr := otherPlan.SqrInverseInPlace(ctx, nil, px, nil); !errors.Is(mErr, ErrShapeMismatch) {
		t.Fatalf("otherPlan.SqrInverseInPlace = %v, want ErrShapeMismatch", mErr)
	}
	if _, mErr := otherPlan.MulInverseInPlace(ctx, nil, px, py, nil); !errors.Is(mErr, ErrShapeMismatch) {
		t.Fatalf("otherPlan.MulInverseInPlace = %v, want ErrShapeMismatch", mErr)
	}
	if _, sErr := plan.Forward(ctx, makePatternNat(plan.m<<plan.k+1, 7), nil); !errors.Is(sErr, ErrShapeMismatch) {
		t.Fatalf("oversized Forward = %v, want ErrShapeMismatch", sErr)
	}
}

func TestFFTMidFlightCancelAndWorkerPanicPropagation(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{Workers: 4})
	defer eng.Close()

	// Exercise parallelSteal recordPanic + workerResult propagation.
	var cFlag atomic.Bool
	ps := eng.pools.acquireParallelSteal(&cFlag)
	ps.init(10, 2)
	ps.recordPanic("boom-worker")
	ps.recordErr(errors.New("boom-err"))
	r, err := ps.workerResult()
	eng.pools.releaseParallelSteal(ps)
	if r != "boom-worker" || err == nil {
		t.Fatalf("parallelSteal panic/err unexpected: r=%v err=%v", r, err)
	}

	// Mid-flight cancel inside fourierRecursiveUnified.
	var cancelTok atomic.Bool
	cancelTok.Store(true)
	if _, sErr := eng.fftsqrTo(context.Background(), nil, makePatternNat(100, 1)); sErr != nil {
		t.Fatalf("fftsqrTo baseline err=%v", sErr)
	}
	k, n := 5, 16
	src := make([]fermat, 1<<k)
	dst := make([]fermat, 1<<k)
	for i := range src {
		src[i] = make(fermat, n+1)
		dst[i] = make(fermat, n+1)
	}
	tmp := make(fermat, n+1)
	tmp2 := make(fermat, n+1)
	if fErr := eng.fourierRecursiveUnified(dst, src, false, n, k, k, 0, tmp, tmp2, &cancelTok); !errors.Is(fErr, context.Canceled) {
		t.Fatalf("expected context.Canceled on canceled token, got %v", fErr)
	}

	// Cover SqrFFT closed/canceled and fourierBase size=0/size=1/error paths.
	closedEng := NewEngine(EngineConfig{Workers: 1})
	_ = closedEng.Close()
	if _, err := closedEng.SqrFFT(context.Background(), nil, Nat{1}); !errors.Is(err, ErrEngineClosed) {
		t.Fatalf("closed SqrFFT = %v", err)
	}
	if _, err := closedEng.MulFFT(context.Background(), nil, Nat{1}, Nat{2}); !errors.Is(err, ErrEngineClosed) {
		t.Fatalf("closed MulFFT = %v", err)
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if _, err := eng.SqrFFT(cctx, nil, Nat{1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled SqrFFT = %v", err)
	}
	if bErr := fourierBase(dst, src, n, 0, 0, 0, tmp, tmp2, &eng.arithOps); bErr != nil {
		t.Fatalf("fourierBase(size=0) = %v", bErr)
	}
	if bErr := fourierBase(dst, src, n, 0, 1, 0, tmp, tmp2, &eng.arithOps); bErr != nil {
		t.Fatalf("fourierBase(size=1) = %v", bErr)
	}
	if bErr := fourierBase(dst, src, n, 0, 3, 0, tmp, tmp2, &eng.arithOps); !errors.Is(bErr, ErrInvalidFFTParams) {
		t.Fatalf("fourierBase(size=3) = %v", bErr)
	}
}
