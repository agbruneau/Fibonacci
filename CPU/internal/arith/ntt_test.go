package arith

import (
	"context"
	"errors"
	"math"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
)

func TestNTTAccuracyDirectAndCompact(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{Workers: 4})
	defer eng.Close()
	pureEng := NewEngine(EngineConfig{Workers: 1, ForcePureGo: true})
	defer pureEng.Close()

	ctx := context.Background()
	cases := []struct {
		nx, ny int
	}{
		{0, 0},
		{0, 100},
		{1, 1},
		{64, 64},
		{256, 256},
		{1024, 1024},
		{2500, 2500}, // r0 = 3 (6144)
		{4096, 4096},
		{2048, 8192},
		{16384, 512},
		{40000, 40000},
	}

	for _, tc := range cases {
		x := makePatternNat(tc.nx, uint64(tc.nx*13+5))
		y := makePatternNat(tc.ny, uint64(tc.ny*29+11))
		xb := natToBig(x)
		yb := natToBig(y)
		wantSqr := bigToNat(new(big.Int).Mul(xb, xb))
		wantMul := bigToNat(new(big.Int).Mul(xb, yb))

		gotPure, err := pureEng.MulNTTFinal(ctx, nil, x, y, nil, nil, false)
		if err != nil {
			t.Fatalf("pure MulNTTFinal(%d,%d) error: %v", tc.nx, tc.ny, err)
		}
		if Trim(gotPure).Cmp(Trim(wantMul)) != 0 {
			t.Fatalf("pure MulNTTFinal(%d,%d) mismatch: got=%v want=%v", tc.nx, tc.ny, Trim(gotPure)[:min(4, len(gotPure))], Trim(wantMul)[:min(4, len(wantMul))])
		}

		gotSqr, err := eng.SqrNTT(ctx, nil, x, nil)
		if err != nil {
			t.Fatalf("SqrNTT(%d) error: %v", tc.nx, err)
		}
		if Trim(gotSqr).Cmp(Trim(wantSqr)) != 0 {
			t.Fatalf("SqrNTT(%d) mismatch", tc.nx)
		}

		for _, compact := range []bool{false, true} {
			gotMul, mulErr := eng.MulNTTFinal(ctx, nil, x, y, nil, nil, compact)
			if mulErr != nil {
				t.Fatalf("MulNTTFinal(%d,%d,compact=%v) error: %v", tc.nx, tc.ny, compact, mulErr)
			}
			if Trim(gotMul).Cmp(Trim(wantMul)) != 0 {
				t.Fatalf("MulNTTFinal(%d,%d,compact=%v) mismatch", tc.nx, tc.ny, compact)
			}
		}
	}

	// Verify Engine.Mul / Engine.Sqr routing via ForceNTT and NTTThresholdLimbs.
	nttEng := NewEngine(EngineConfig{Workers: 2, NTTThresholdLimbs: 128})
	defer nttEng.Close()
	a := makePatternNat(80, 901)
	b := makePatternNat(80, 902)
	wantAB := bigToNat(new(big.Int).Mul(natToBig(a), natToBig(b)))
	gotAB, err := nttEng.Mul(ctx, nil, a, b, MulOpts{})
	if err != nil || Trim(gotAB).Cmp(Trim(wantAB)) != 0 {
		t.Fatalf("Engine.Mul NTTThresholdLimbs mismatch: err=%v", err)
	}
	wantAA := bigToNat(new(big.Int).Mul(natToBig(a), natToBig(a)))
	gotAA, err := eng.Sqr(ctx, nil, a, MulOpts{ForceNTT: true})
	if err != nil || Trim(gotAA).Cmp(Trim(wantAA)) != 0 {
		t.Fatalf("Engine.Sqr ForceNTT mismatch: err=%v", err)
	}
}

func TestNTTAliasingAndEarlyFreeX(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{Workers: 4})
	defer eng.Close()
	ctx := context.Background()

	x := makePatternNat(1024, 555)
	y := makePatternNat(1024, 666)
	wantSqr := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(x)))
	wantMul := bigToNat(new(big.Int).Mul(natToBig(x), natToBig(y)))

	// Aliasing dst == x on SqrNTT.
	aliasDst := make(Nat, 1024, 4096)
	copy(aliasDst, x)
	var freeSqr atomic.Int32
	gotSqr, err := eng.SqrNTT(ctx, aliasDst, aliasDst, func() { freeSqr.Add(1) })
	if err != nil || Trim(gotSqr).Cmp(Trim(wantSqr)) != 0 {
		t.Fatalf("SqrNTT alias dst==x mismatch: err=%v", err)
	}
	if freeSqr.Load() != 1 {
		t.Fatalf("SqrNTT freeX count = %d, want 1", freeSqr.Load())
	}

	// Aliasing dst == y on MulNTTFinal direct & compact + freeX/freeY once.
	for _, compact := range []bool{false, true} {
		aliasY := make(Nat, 1024, 4096)
		copy(aliasY, y)
		var fx, fy atomic.Int32
		gotMul, mulErr := eng.MulNTTFinal(ctx, aliasY, x, aliasY,
			func() { fx.Add(1) }, func() { fy.Add(1) }, compact)
		if mulErr != nil || Trim(gotMul).Cmp(Trim(wantMul)) != 0 {
			t.Fatalf("MulNTTFinal alias compact=%v mismatch: err=%v", compact, mulErr)
		}
		if fx.Load() != 1 || fy.Load() != 1 {
			t.Fatalf("MulNTTFinal compact=%v free counts = (%d,%d), want (1,1)", compact, fx.Load(), fy.Load())
		}
	}

	// Zero-operand path invokes freeX/freeY once and preserves cap(dst).
	preDst := make(Nat, 5, 256)
	var fx0, fy0 atomic.Int32
	zRes, err := eng.MulNTTFinal(ctx, preDst, nil, y, func() { fx0.Add(1) }, func() { fy0.Add(1) }, false)
	if err != nil || len(zRes) != 0 || cap(zRes) != 256 || fx0.Load() != 1 || fy0.Load() != 1 {
		t.Fatalf("zero MulNTTFinal unexpected: len=%d cap=%d free=(%d,%d) err=%v", len(zRes), cap(zRes), fx0.Load(), fy0.Load(), err)
	}

	preSqrDst := make(Nat, 5, 256)
	var fxSqr0 atomic.Int32
	zSqr, err := eng.SqrNTT(ctx, preSqrDst, nil, func() { fxSqr0.Add(1) })
	if err != nil || len(zSqr) != 0 || cap(zSqr) != 256 || fxSqr0.Load() != 1 {
		t.Fatalf("zero SqrNTT unexpected: len=%d cap=%d free=%d err=%v", len(zSqr), cap(zSqr), fxSqr0.Load(), err)
	}

	// Pre-canceled context and closed engine checks.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, cErr := eng.SqrNTT(cctx, nil, x, nil); !errors.Is(cErr, context.Canceled) {
		t.Fatalf("pre-canceled SqrNTT = %v, want context.Canceled", cErr)
	}
	// Mid-flight cancel check via nttCanceled + propagateCarryRange carry propagation.
	var cFlag atomic.Bool
	cFlag.Store(true)
	if !nttCanceled(ctx, &cFlag) {
		t.Fatal("nttCanceled with true atomic flag must return true")
	}
	if !errors.Is(nttContextErr(ctx), context.Canceled) {
		t.Fatal("nttContextErr fallback must return context.Canceled")
	}
	carryBuf := []uint64{^uint64(0), ^uint64(0), 0}
	remLo, remHi := propagateCarryRange(carryBuf, 5, 1)
	if remLo != 0 || remHi != 0 || carryBuf[0] != 4 || carryBuf[1] != 1 || carryBuf[2] != 1 {
		t.Fatalf("propagateCarryRange unexpected: buf=%v rem=(%d,%d)", carryBuf, remLo, remHi)
	}
	nttMaybeGC(nttPoolMaxLimbs + 1)
	closedEng := NewEngine(EngineConfig{Workers: 1})
	_ = closedEng.Close()
	if _, cErr := closedEng.SqrNTT(ctx, nil, x, nil); !errors.Is(cErr, ErrEngineClosed) {
		t.Fatalf("closed SqrNTT = %v, want ErrEngineClosed", cErr)
	}
	if _, cErr := closedEng.MulNTTFinal(ctx, nil, x, y, nil, nil, false); !errors.Is(cErr, ErrEngineClosed) {
		t.Fatalf("closed MulNTTFinal = %v, want ErrEngineClosed", cErr)
	}
	if _, _, _, lErr := nttSelectShape(math.MaxInt / 2); !errors.Is(lErr, ErrNTTLimitExceeded) {
		t.Fatalf("nttSelectShape(MaxInt/2) = %v, want ErrNTTLimitExceeded", lErr)
	}
}

func TestNTTPlanCacheLRUAndCancel(t *testing.T) {
	t.Parallel()
	eng := NewEngine(EngineConfig{
		Workers:              4,
		NTTPlanCacheMaxBytes: 8 << 20,
	})
	defer eng.Close()

	// Insert >18 distinct shapes to exercise both LRU entry cap (18) and byte budget.
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := range 8 {
				minLen := 1024 + (base*8+i)*128
				tp, err := eng.getNTTTriplePlan(minLen)
				if err != nil {
					t.Errorf("getNTTTriplePlan(%d) error: %v", minLen, err)
					return
				}
				if tp == nil || tp.plans[0] == nil || tp.plans[2] == nil {
					t.Errorf("invalid triple plan for %d", minLen)
					return
				}
			}
		}(g)
	}
	wg.Wait()

	if eng.nttPlans.len() > nttPlanCacheMaxEntries {
		t.Fatalf("nttPlanCache len=%d > max %d", eng.nttPlans.len(), nttPlanCacheMaxEntries)
	}
	if eng.nttPlans.bytes() > 8<<20 {
		t.Fatalf("nttPlanCache bytes=%d > max %d", eng.nttPlans.bytes(), 8<<20)
	}

	// Negative NTTPlanCacheMaxBytes disables caching cleanly.
	noCacheEng := NewEngine(EngineConfig{Workers: 1, NTTPlanCacheMaxBytes: -1})
	defer noCacheEng.Close()
	if _, err := noCacheEng.getNTTTriplePlan(2048); err != nil {
		t.Fatalf("noCache getNTTTriplePlan error: %v", err)
	}
	if noCacheEng.nttPlans.len() != 0 {
		t.Fatalf("expected 0 cached entries when disabled, got %d", noCacheEng.nttPlans.len())
	}

	// Engine.Close drains nttPlans.
	_ = eng.Close()
	if eng.nttPlans.len() != 0 {
		t.Fatalf("expected 0 cached entries after Close, got %d", eng.nttPlans.len())
	}
}

func TestNTT32KAllocsBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping allocation budget test in short mode")
	}
	eng := NewEngine(EngineConfig{Workers: 4})
	defer eng.Close()
	ctx := context.Background()

	const words32K = 32768
	x := makePatternNat(words32K, 101+words32K)
	y := makePatternNat(words32K, 202+words32K)
	dst := make(Nat, 2*words32K)

	// Warm up plan cache and scratch pools once before measuring.
	if _, err := eng.SqrNTT(ctx, dst, x, nil); err != nil {
		t.Fatalf("warmup SqrNTT error: %v", err)
	}
	if _, err := eng.MulNTTFinal(ctx, dst, x, y, nil, nil, false); err != nil {
		t.Fatalf("warmup MulNTTFinal direct error: %v", err)
	}
	if _, err := eng.MulNTTFinal(ctx, dst, x, y, nil, nil, true); err != nil {
		t.Fatalf("warmup MulNTTFinal compact error: %v", err)
	}

	allocSqr := testing.AllocsPerRun(3, func() {
		if _, err := eng.SqrNTT(ctx, dst, x, nil); err != nil {
			t.Fatal(err)
		}
	})
	allocDirect := testing.AllocsPerRun(3, func() {
		if _, err := eng.MulNTTFinal(ctx, dst, x, y, nil, nil, false); err != nil {
			t.Fatal(err)
		}
	})
	allocCompact := testing.AllocsPerRun(3, func() {
		if _, err := eng.MulNTTFinal(ctx, dst, x, y, nil, nil, true); err != nil {
			t.Fatal(err)
		}
	})

	t.Logf("32K_words allocs/op: SqrNTT=%.1f Direct=%.1f Compact=%.1f", allocSqr, allocDirect, allocCompact)
	const budget = 100
	if allocSqr >= budget || allocDirect >= budget || allocCompact >= budget {
		t.Fatalf("32K_words allocs/op exceeded < %d budget: Sqr=%.1f Direct=%.1f Compact=%.1f",
			budget, allocSqr, allocDirect, allocCompact)
	}
}

func FuzzNTTMulSqr(f *testing.F) {
	f.Add([]byte{0x01}, []byte{0x02})
	f.Add(makeRepeatedByte(0xff, 512), makeRepeatedByte(0xff, 512))
	f.Add(makeRepeatedByte(0xa5, 4096), makeRepeatedByte(0x5a, 4096))
	f.Add(makeRepeatedByte(0xff, 10000), makeRepeatedByte(0x81, 9000))

	eng := NewEngine(EngineConfig{Workers: 2})
	f.Cleanup(func() { _ = eng.Close() })
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, a, b []byte) {
		const maxBytes = 32_000
		if len(a) == 0 || len(b) == 0 || len(a) > maxBytes || len(b) > maxBytes {
			return
		}
		xi := new(big.Int).SetBytes(a)
		yi := new(big.Int).SetBytes(b)
		x := bigToNat(xi)
		y := bigToNat(yi)

		gotSqr, err := eng.SqrNTT(ctx, nil, x, nil)
		if err != nil {
			t.Fatalf("SqrNTT error: %v", err)
		}
		if natToBig(gotSqr).Cmp(new(big.Int).Mul(xi, xi)) != 0 {
			t.Fatal("SqrNTT mismatch against math/big")
		}

		wantMul := new(big.Int).Mul(xi, yi)
		for _, compact := range []bool{false, true} {
			gotMul, mulErr := eng.MulNTTFinal(ctx, nil, x, y, nil, nil, compact)
			if mulErr != nil {
				t.Fatalf("MulNTTFinal(compact=%v) error: %v", compact, mulErr)
			}
			if natToBig(gotMul).Cmp(wantMul) != 0 {
				t.Fatalf("MulNTTFinal(compact=%v) mismatch against math/big", compact)
			}
		}
	})
}

func makeRepeatedByte(v byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = v
	}
	return b
}

func BenchmarkNTT(b *testing.B) {
	eng := NewEngine(EngineConfig{Workers: 0})
	b.Cleanup(func() { _ = eng.Close() })
	ctx := context.Background()

	cases := []struct {
		name  string
		words int
	}{
		{"4K_words", 4096},
		{"32K_words", 32768},
		{"128K_words", 131072},
	}
	for _, tc := range cases {
		xw := makePatternNat(tc.words, 101+uint64(tc.words))
		yw := makePatternNat(tc.words, 202+uint64(tc.words))
		dst := make(Nat, 2*len(xw))

		b.Run("SqrNTTTo/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := eng.SqrNTT(ctx, dst, xw, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("MulNTTFinalTo_Direct/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := eng.MulNTTFinal(ctx, dst, xw, yw, nil, nil, false); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("MulNTTFinalTo_Compact/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := eng.MulNTTFinal(ctx, dst, xw, yw, nil, nil, true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
