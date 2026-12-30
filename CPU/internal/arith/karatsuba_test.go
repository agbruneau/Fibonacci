package arith

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"testing"
)

func makePatternNat(n int, seed uint64) Nat {
	if n <= 0 {
		return nil
	}
	out := make(Nat, n)
	s := seed ^ 0x9e3779b97f4a7c15
	for i := range n {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		out[i] = s
	}
	out[n-1] |= 1
	return out
}

func TestTier1KaratsubaThresholdsAndTiling(t *testing.T) {
	t.Parallel()

	eng := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	pureEng := NewEngine(EngineConfig{Workers: 1, ForcePureGo: true})
	defer func() { _ = pureEng.Close() }()

	ctx := context.Background()
	sizes := []int{0, 1, 2, 11, 12, 13, 39, 40, 41, 79, 80, 81, 127, 128, 129, 256, 543, 1024, 2048}

	for _, n := range sizes {
		x := makePatternNat(n, uint64(n+101))
		y := makePatternNat(n, uint64(n+202))
		xb := natToBig(x)
		yb := natToBig(y)

		wantMul := new(big.Int).Mul(xb, yb)
		wantSqr := new(big.Int).Mul(xb, xb)

		for _, tc := range []struct {
			name string
			e    *Engine
		}{
			{"native", eng},
			{"purego", pureEng},
		} {
			gotMul, err := tc.e.Mul(ctx, nil, x, y, MulOpts{})
			if err != nil {
				t.Fatalf("n=%d %s Mul err: %v", n, tc.name, err)
			}
			if natToBig(gotMul).Cmp(wantMul) != 0 {
				t.Fatalf("n=%d %s Mul mismatch", n, tc.name)
			}

			gotSqr, err := tc.e.Sqr(ctx, nil, x, MulOpts{})
			if err != nil {
				t.Fatalf("n=%d %s Sqr err: %v", n, tc.name, err)
			}
			if natToBig(gotSqr).Cmp(wantSqr) != 0 {
				t.Fatalf("n=%d %s Sqr mismatch", n, tc.name)
			}
		}
	}

	// Asymmetric tiling pairs.
	pairs := [][2]int{
		{500, 1},
		{500, 39},
		{500, 40},
		{500, 41},
		{500, 123},
		{543, 271},
		{1000, 128},
		{199, 100},
	}
	for _, p := range pairs {
		for _, swap := range []bool{false, true} {
			nx, ny := p[0], p[1]
			if swap {
				nx, ny = ny, nx
			}
			x := makePatternNat(nx, uint64(nx*31+ny))
			y := makePatternNat(ny, uint64(ny*37+nx))
			want := new(big.Int).Mul(natToBig(x), natToBig(y))

			got, err := eng.Mul(ctx, nil, x, y, MulOpts{})
			if err != nil {
				t.Fatalf("(%d,%d) Mul err: %v", nx, ny, err)
			}
			if natToBig(got).Cmp(want) != 0 {
				t.Fatalf("(%d,%d) asymmetric Mul mismatch", nx, ny)
			}
		}
	}
}

func TestTier1KaratsubaAliasingAndSigns(t *testing.T) {
	t.Parallel()

	eng := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	ctx := context.Background()

	// 4 adversarial sign combinations for Karatsuba (x0 vs x1) x (y0 vs y1),
	// plus x0 == x1, all-ones, sparse 1<<k, and zero.
	for _, k := range []int{42, 82, 164, 543} {
		n2 := k / 2
		loSmall := makePatternNat(n2, 1)
		loSmall[n2-1] = 0x0001_0000_0000_0000
		hiBig := makePatternNat(n2, 2)
		hiBig[n2-1] = 0xffff_0000_0000_0000

		loBig := makePatternNat(n2, 3)
		loBig[n2-1] = 0xffff_0000_0000_0000
		hiSmall := makePatternNat(n2, 4)
		hiSmall[n2-1] = 0x0001_0000_0000_0000

		xLoGt := append(append(Nat(nil), loBig...), hiSmall...)
		xLoLt := append(append(Nat(nil), loSmall...), hiBig...)
		yLoGt := append(append(Nat(nil), loBig...), hiSmall...)
		yLoLt := append(append(Nat(nil), loSmall...), hiBig...)
		xEq := append(append(Nat(nil), loBig...), loBig...)

		allOnes := make(Nat, k)
		for i := range allOnes {
			allOnes[i] = ^uint64(0)
		}
		sparse := make(Nat, k)
		sparse[0] = 1
		sparse[k-1] = 1 << 63

		cases := []struct {
			name string
			x, y Nat
		}{
			{"gt_gt", xLoGt, yLoGt},
			{"gt_lt", xLoGt, yLoLt},
			{"lt_gt", xLoLt, yLoGt},
			{"lt_lt", xLoLt, yLoLt},
			{"eq_eq", xEq, xEq},
			{"all_ones", allOnes, allOnes},
			{"sparse", sparse, xLoLt},
			{"zero_left", nil, xLoGt},
			{"zero_right", xLoGt, nil},
		}
		for _, tc := range cases {
			want := new(big.Int).Mul(natToBig(tc.x), natToBig(tc.y))
			got, err := eng.Mul(ctx, nil, tc.x, tc.y, MulOpts{})
			if err != nil {
				t.Fatalf("k=%d %s Mul err: %v", k, tc.name, err)
			}
			if natToBig(got).Cmp(want) != 0 {
				t.Fatalf("k=%d %s Mul mismatch", k, tc.name)
			}
			gotSqr, err := eng.Sqr(ctx, nil, tc.x, MulOpts{})
			if err != nil {
				t.Fatalf("k=%d %s Sqr err: %v", k, tc.name, err)
			}
			wantSqr := new(big.Int).Mul(natToBig(tc.x), natToBig(tc.x))
			if natToBig(gotSqr).Cmp(wantSqr) != 0 {
				t.Fatalf("k=%d %s Sqr mismatch", k, tc.name)
			}
		}
	}

	// Aliasing dst==x, dst==y, dst==x==y and input immutability.
	xOrig := makePatternNat(96, 777)
	yOrig := makePatternNat(96, 888)
	wantXY := new(big.Int).Mul(natToBig(xOrig), natToBig(yOrig))
	wantXX := new(big.Int).Mul(natToBig(xOrig), natToBig(xOrig))

	xBuf := append(make(Nat, 0, 256), xOrig...)
	yBuf := append(make(Nat, 0, 256), yOrig...)

	got1, err := eng.Mul(ctx, xBuf, xBuf, yBuf, MulOpts{})
	if err != nil || natToBig(got1).Cmp(wantXY) != 0 {
		t.Fatalf("dst==x Mul failed: err=%v", err)
	}
	if xBuf.Cmp(xOrig) != 0 || yBuf.Cmp(yOrig) != 0 {
		t.Fatal("input mutated on dst==x")
	}

	got2, err := eng.Mul(ctx, yBuf, xBuf, yBuf, MulOpts{})
	if err != nil || natToBig(got2).Cmp(wantXY) != 0 {
		t.Fatalf("dst==y Mul failed: err=%v", err)
	}
	if xBuf.Cmp(xOrig) != 0 || yBuf.Cmp(yOrig) != 0 {
		t.Fatal("input mutated on dst==y")
	}

	got3, err := eng.Mul(ctx, xBuf, xBuf, xBuf, MulOpts{})
	if err != nil || natToBig(got3).Cmp(wantXX) != 0 {
		t.Fatalf("dst==x==y Mul failed: err=%v", err)
	}
	if xBuf.Cmp(xOrig) != 0 {
		t.Fatal("input mutated on dst==x==y")
	}

	got4, err := eng.Sqr(ctx, xBuf, xBuf, MulOpts{})
	if err != nil || natToBig(got4).Cmp(wantXX) != 0 {
		t.Fatalf("dst==x Sqr failed: err=%v", err)
	}
	if xBuf.Cmp(xOrig) != 0 {
		t.Fatal("input mutated on dst==x Sqr")
	}

	// Capacity preservation on zero result + FreeX/FreeY called at most once.
	dstCap := make(Nat, 0, 32)
	var freeXC, freeYC int
	zeroRes, err := eng.Mul(ctx, dstCap, nil, xOrig, MulOpts{
		FreeX: func() { freeXC++ },
		FreeY: func() { freeYC++ },
	})
	if err != nil || len(zeroRes) != 0 || cap(zeroRes) != 32 {
		t.Fatalf("zero Mul dst cap=%d len=%d err=%v", cap(zeroRes), len(zeroRes), err)
	}
	if freeXC != 1 || freeYC != 1 {
		t.Fatalf("zero Mul FreeX=%d FreeY=%d, want 1, 1", freeXC, freeYC)
	}

	freeXC, freeYC = 0, 0
	if _, mulErr := eng.Mul(ctx, nil, xOrig, yOrig, MulOpts{
		FreeX: func() { freeXC++ },
		FreeY: func() { freeYC++ },
	}); mulErr != nil || freeXC != 1 || freeYC != 1 {
		t.Fatalf("non-zero Mul FreeX=%d FreeY=%d err=%v", freeXC, freeYC, mulErr)
	}

	freeXC = 0
	zeroSqr, err := eng.Sqr(ctx, dstCap, Nat{0, 0}, MulOpts{FreeX: func() { freeXC++ }})
	if err != nil || len(zeroSqr) != 0 || cap(zeroSqr) != 32 || freeXC != 1 {
		t.Fatalf("zero Sqr failed: len=%d cap=%d freeXC=%d err=%v", len(zeroSqr), cap(zeroSqr), freeXC, err)
	}

	// Canceled ctx and closed engine.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := eng.Mul(cCtx, nil, xOrig, yOrig, MulOpts{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Mul err=%v, want context.Canceled", err)
	}
	if _, err := eng.Sqr(cCtx, nil, xOrig, MulOpts{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Sqr err=%v, want context.Canceled", err)
	}

	closedEng := NewEngine(EngineConfig{})
	_ = closedEng.Close()
	if _, err := closedEng.Mul(ctx, nil, xOrig, yOrig, MulOpts{}); !errors.Is(err, ErrEngineClosed) {
		t.Fatalf("closed Mul err=%v, want ErrEngineClosed", err)
	}
	if _, err := closedEng.Sqr(ctx, nil, xOrig, MulOpts{}); !errors.Is(err, ErrEngineClosed) {
		t.Fatalf("closed Sqr err=%v, want ErrEngineClosed", err)
	}
}

func FuzzMul(f *testing.F) {
	f.Add([]byte{}, []byte{})
	f.Add([]byte{1}, []byte{2})
	f.Add(make([]byte, 320), make([]byte, 320))
	f.Add(make([]byte, 1024), make([]byte, 512))

	eng := NewEngine(EngineConfig{Workers: 2})
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, xbBytes, ybBytes []byte) {
		if len(xbBytes) > 16384 || len(ybBytes) > 16384 {
			return
		}
		xb := new(big.Int).SetBytes(xbBytes)
		yb := new(big.Int).SetBytes(ybBytes)
		x := bigToNat(xb)
		y := bigToNat(yb)

		got, err := eng.Mul(ctx, nil, x, y, MulOpts{})
		if err != nil {
			t.Fatalf("Mul err: %v", err)
		}
		want := new(big.Int).Mul(xb, yb)
		if natToBig(got).Cmp(want) != 0 {
			t.Fatalf("Mul fuzz mismatch (lenx=%d leny=%d)", len(x), len(y))
		}
	})
}

func FuzzSqr(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{1})
	f.Add(make([]byte, 96))
	f.Add(make([]byte, 700))

	eng := NewEngine(EngineConfig{Workers: 2})
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, xbBytes []byte) {
		if len(xbBytes) > 16384 {
			return
		}
		xb := new(big.Int).SetBytes(xbBytes)
		x := bigToNat(xb)

		got, err := eng.Sqr(ctx, nil, x, MulOpts{})
		if err != nil {
			t.Fatalf("Sqr err: %v", err)
		}
		want := new(big.Int).Mul(xb, xb)
		if natToBig(got).Cmp(want) != 0 {
			t.Fatalf("Sqr fuzz mismatch (lenx=%d)", len(x))
		}
	})
}

var (
	benchSinkNat Nat
	benchSinkBig *big.Int
)

func BenchmarkArithTier1(b *testing.B) {
	sizes := []int{8, 24, 48, 96, 192, 384, 543, 1024, 2048}
	useMathBig := os.Getenv("ARITH_BENCH_IMPL") == "mathbig"

	eng := NewEngine(EngineConfig{Workers: 1})
	defer func() { _ = eng.Close() }()
	ctx := context.Background()
	opts := MulOpts{FFTThresholdBits: ThresholdDisabled}

	rng := rand.New(rand.NewSource(424242))
	inputsX := make(map[int]Nat, len(sizes))
	inputsY := make(map[int]Nat, len(sizes))
	for _, n := range sizes {
		x := make(Nat, n)
		y := make(Nat, n)
		for i := range n {
			x[i] = rng.Uint64()
			y[i] = rng.Uint64()
		}
		x[n-1] |= 1
		y[n-1] |= 1
		inputsX[n] = x
		inputsY[n] = y
	}

	b.Run("Mul", func(b *testing.B) {
		for _, n := range sizes {
			x := inputsX[n]
			y := inputsY[n]
			b.Run(fmt.Sprintf("%d_limbs", n), func(b *testing.B) {
				b.ReportAllocs()
				if useMathBig {
					xb := natToBig(x)
					yb := natToBig(y)
					z := new(big.Int).Mul(xb, yb)
					b.ResetTimer()
					for range b.N {
						z.Mul(xb, yb)
					}
					benchSinkBig = z
					return
				}
				dst := make(Nat, 2*n)
				dst, _ = eng.Mul(ctx, dst, x, y, opts)
				b.ResetTimer()
				for range b.N {
					dst, _ = eng.Mul(ctx, dst, x, y, opts)
				}
				benchSinkNat = dst
			})
		}
	})

	b.Run("Sqr", func(b *testing.B) {
		for _, n := range sizes {
			x := inputsX[n]
			b.Run(fmt.Sprintf("%d_limbs", n), func(b *testing.B) {
				b.ReportAllocs()
				if useMathBig {
					xb := natToBig(x)
					z := new(big.Int).Mul(xb, xb)
					b.ResetTimer()
					for range b.N {
						z.Mul(xb, xb)
					}
					benchSinkBig = z
					return
				}
				dst := make(Nat, 2*n)
				dst, _ = eng.Sqr(ctx, dst, x, opts)
				b.ResetTimer()
				for range b.N {
					dst, _ = eng.Sqr(ctx, dst, x, opts)
				}
				benchSinkNat = dst
			})
		}
	})
}
