package bigfft

import (
	"context"
	"errors"
	"math/big"
	"sync/atomic"
	"testing"
	"time"
)

func makeLargeWords(n int, seed uint64) []big.Word {
	w := make([]big.Word, n)
	s := seed ^ 0x9e3779b97f4a7c15
	for i := range w {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		w[i] = big.Word(s)
	}
	w[n-1] |= 1
	return w
}

func TestNTTCancelMidFlight(t *testing.T) {
	t.Parallel()

	x := makeLargeWords(4096, 1)
	y := makeLargeWords(4096, 2)

	t.Run("MulNTTFinalToContext direct canceled inside Prime 3 via freeX", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var freeXCalled atomic.Bool
		res, err := MulNTTFinalToContext(ctx, nil, x, y, func() {
			freeXCalled.Store(true)
			cancel()
		}, nil, false)
		if !freeXCalled.Load() {
			t.Fatal("expected Prime 3 to execute and invoke freeX before cancellation")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		if res != nil {
			t.Fatalf("expected nil result on cancellation, got len=%d", len(res))
		}
	})

	t.Run("MulNTTFinalToContext compact canceled mid-Karatsuba via freeX", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		var freeXCalled atomic.Bool
		res, err := MulNTTFinalToContext(ctx, nil, x, y, func() {
			freeXCalled.Store(true)
			cancel()
		}, nil, true)
		if !freeXCalled.Load() {
			t.Fatal("expected compact Karatsuba stage to invoke freeX before cancellation")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
		if res != nil {
			t.Fatalf("expected nil result on cancellation, got len=%d", len(res))
		}
	})

	t.Run("SqrNTTToContext pre-canceled and deadline exceeded", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if res, err := SqrNTTToContext(ctx, nil, x); !errors.Is(err, context.Canceled) || res != nil {
			t.Fatalf("pre-canceled SqrNTTToContext: got (len=%d, %v), want (nil, context.Canceled)", len(res), err)
		}

		// Large input with 1ms deadline triggers mid-flight cancellation inside SqrNTTToContext.
		huge := makeLargeWords(262_144, 7)
		dCtx, dCancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer dCancel()
		if res, err := SqrNTTToContext(dCtx, nil, huge); !errors.Is(err, context.DeadlineExceeded) || res != nil {
			t.Fatalf("mid-flight SqrNTTToContext timeout: got (len=%d, %v), want (nil, DeadlineExceeded)", len(res), err)
		}
	})
}

func TestFourierRecursionCancel(t *testing.T) {
	t.Parallel()

	x := new(big.Int).SetBits(makeLargeWords(8192, 42))
	k, m := GetFFTParams(2*len(x.Bits()) + 4)
	nWords := ValueSize(k, m, 2)
	ba := AcquireBumpAllocator(EstimateTransformBumpCapacity(2 * len(x.Bits())))
	defer ReleaseBumpAllocator(ba)

	t.Run("pre-canceled TransformWithBumpContext", func(t *testing.T) {
		t.Parallel()
		localBA := AcquireBumpAllocator(EstimateTransformBumpCapacity(2 * len(x.Bits())))
		defer ReleaseBumpAllocator(localBA)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		p := PolyFromIntPooled(x, k, m)
		defer p.Release()

		if _, err := p.TransformWithBumpContext(ctx, nWords, localBA); !errors.Is(err, context.Canceled) {
			t.Fatalf("got err=%v, want context.Canceled", err)
		}
	})

	t.Run("pre-canceled InvTransformWithBumpContext and InvTransformContext", func(t *testing.T) {
		t.Parallel()
		localBA := AcquireBumpAllocator(EstimateTransformBumpCapacity(2 * len(x.Bits())))
		defer ReleaseBumpAllocator(localBA)

		p := PolyFromIntPooled(x, k, m)
		defer p.Release()
		pv, err := p.TransformWithBump(nWords, localBA)
		if err != nil {
			t.Fatalf("TransformWithBump: %v", err)
		}
		defer pv.Release()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := pv.InvTransformWithBumpContext(ctx, localBA); !errors.Is(err, context.Canceled) {
			t.Fatalf("InvTransformWithBumpContext: got %v, want context.Canceled", err)
		}
		if _, err := pv.InvTransformContext(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("InvTransformContext: got %v, want context.Canceled", err)
		}
	})

	t.Run("mid-flight cancellation token inside fourierRecursiveUnifiedCancel", func(t *testing.T) {
		// Use a fresh canceled flag to prove recursion stops promptly at size >= 4.
		var flag atomic.Bool
		flag.Store(true)

		K := 1 << k
		src := make([]fermat, K)
		dst := make([]fermat, K)
		for i := range K {
			src[i] = make(fermat, nWords+1)
			dst[i] = make(fermat, nWords+1)
		}
		tmp := make(fermat, nWords+1)
		tmp2 := make(fermat, nWords+1)

		err := fourierRecursiveUnifiedCancel(dst, src, false, nWords, k, k, 0, tmp, tmp2, &flag)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("fourierRecursiveUnifiedCancel: got %v, want context.Canceled", err)
		}
	})

	t.Run("active Context round-trip and MulUncached", func(t *testing.T) {
		t.Parallel()
		localBA := AcquireBumpAllocator(EstimateTransformBumpCapacity(2 * len(x.Bits())))
		defer ReleaseBumpAllocator(localBA)

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		p := PolyFromIntPooled(x, k, m)
		defer p.Release()
		pv, err := p.TransformWithBumpContext(ctx, nWords, localBA)
		if err != nil {
			t.Fatalf("TransformWithBumpContext: %v", err)
		}
		defer pv.Release()

		// Exercise PolValues.SqrInPlace (pool-backed) and InvTransformContext + InvTransformWithBumpContext.
		pvClone := pv.Clone()
		defer pvClone.Release()
		pv.SqrInPlace()
		pvClone.SqrInPlaceWithBump(localBA)

		rp1, err := pv.InvTransformContext(ctx)
		if err != nil {
			t.Fatalf("InvTransformContext: %v", err)
		}
		defer rp1.Release()
		rp1.M = m

		rp2, err := pvClone.InvTransformWithBumpContext(ctx, localBA)
		if err != nil {
			t.Fatalf("InvTransformWithBumpContext: %v", err)
		}
		defer rp2.Release()
		rp2.M = m

		want := new(big.Int).Mul(x, x)
		if got1 := new(big.Int).SetBits(rp1.Int()); got1.Cmp(want) != 0 {
			t.Fatal("SqrInPlace + InvTransformContext mismatch")
		}
		if got2 := new(big.Int).SetBits(rp2.Int()); got2.Cmp(want) != 0 {
			t.Fatal("SqrInPlaceWithBump + InvTransformWithBumpContext mismatch")
		}

		// MulUncached: nil guard, small fallback, FFT path, negative signs.
		if _, nilErr := MulUncached(nil, x); nilErr == nil {
			t.Fatal("MulUncached(nil, x) expected error")
		}
		small := big.NewInt(12345)
		if got, smallErr := MulUncached(small, big.NewInt(-7)); smallErr != nil || got.Cmp(big.NewInt(-12345*7)) != 0 {
			t.Fatalf("MulUncached small failed: got=%v err=%v", got, smallErr)
		}
		negX := new(big.Int).Neg(x)
		gotNeg, negErr := MulUncached(negX, x)
		if negErr != nil {
			t.Fatalf("MulUncached FFT negative: %v", negErr)
		}
		if gotNeg.Cmp(new(big.Int).Neg(want)) != 0 {
			t.Fatal("MulUncached FFT negative mismatch")
		}
	})
}
