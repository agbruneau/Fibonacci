package bigfft

import (
	"context"
	"errors"
	"math/big"
	"math/bits"
	"testing"
	"time"
)

func makePatternWords(seed uint64, wordCount int) []big.Word {
	w := make([]big.Word, wordCount)
	s := seed ^ 0x9e3779b97f4a7c15
	for i := range w {
		s ^= s << 13
		s ^= s >> 7
		s ^= s << 17
		w[i] = big.Word(s)
	}
	if wordCount > 0 {
		w[wordCount-1] |= 1
	}
	return w
}

func makeAllOnesWords(wordCount int) []big.Word {
	w := make([]big.Word, wordCount)
	for i := range w {
		w[i] = ^big.Word(0)
	}
	return w
}

func wordsToBigInt(w []big.Word) *big.Int {
	z := new(big.Int)
	cp := make([]big.Word, len(w))
	copy(cp, w)
	z.SetBits(cp)
	return z
}

func u64WordsToBigWords(count64 int) int {
	if bits.UintSize == 32 {
		return 2 * count64
	}
	return count64
}

func TestSqrAndMulNTTParityAllRadices(t *testing.T) {
	t.Parallel()

	// Target 64-bit limb lengths covering all r0 in {1, 3, 5} and multi-chunk
	// parallel Garner (> 65536 limbs at N=81920).
	cases := []struct {
		name    string
		xU64Len int
		yU64Len int
		wantN   int
		wantR0  int
	}{
		{"r0_1_N1024", 400, 400, 1024, 1},
		{"r0_3_N3072", 1200, 1200, 3072, 3},
		{"r0_5_N5120", 2300, 2300, 5120, 5},
		{"r0_1_N16384", 7000, 7000, 16384, 1},
		{"r0_3_N49152", 22000, 22000, 49152, 3},
		{"r0_5_N81920_parallelGarner", 36000, 36000, 81920, 5},
		{"asymmetric_r0_3", 2000, 500, 3072, 3},
		{"asymmetric_tiny_compact_fallback", 30, 30, 1024, 1},
		{"asymmetric_one_half", 1200, 100, 2048, 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			nCheck, r0Check, _ := next5Smooth(tc.xU64Len + tc.yU64Len)
			if nCheck != tc.wantN || r0Check != tc.wantR0 {
				t.Fatalf("next5Smooth(%d) = (%d, %d), want (%d, %d)",
					tc.xU64Len+tc.yU64Len, nCheck, r0Check, tc.wantN, tc.wantR0)
			}

			xw := makePatternWords(101+uint64(tc.xU64Len), u64WordsToBigWords(tc.xU64Len))
			yw := makePatternWords(202+uint64(tc.yU64Len), u64WordsToBigWords(tc.yU64Len))
			xBig := wordsToBigInt(xw)
			yBig := wordsToBigInt(yw)

			// 1. SqrNTTTo parity against math/big.
			wantSqr := new(big.Int).Mul(xBig, xBig)
			gotSqrWords, err := SqrNTTTo(nil, xw)
			if err != nil {
				t.Fatalf("SqrNTTTo failed: %v", err)
			}
			if wordsToBigInt(gotSqrWords).Cmp(wantSqr) != 0 {
				t.Fatalf("SqrNTTTo mismatch for %s", tc.name)
			}

			// 2. MulNTTFinalTo Direct mode + early free callbacks.
			wantMul := new(big.Int).Mul(xBig, yBig)
			freedX, freedY := false, false
			gotDirect, err := MulNTTFinalTo(nil, xw, yw, func() { freedX = true }, func() { freedY = true }, false)
			if err != nil {
				t.Fatalf("MulNTTFinalTo(direct) failed: %v", err)
			}
			if !freedX || !freedY {
				t.Fatalf("MulNTTFinalTo(direct) did not invoke free callbacks: freedX=%v freedY=%v", freedX, freedY)
			}
			if wordsToBigInt(gotDirect).Cmp(wantMul) != 0 {
				t.Fatalf("MulNTTFinalTo(direct) mismatch for %s", tc.name)
			}

			// 3. MulNTTFinalTo Compact (Karatsuba 1-level) mode + dst reuse.
			freedX, freedY = false, false
			dstBuf := make([]big.Word, len(xw)+len(yw))
			gotCompact, err := MulNTTFinalTo(dstBuf, xw, yw, func() { freedX = true }, func() { freedY = true }, true)
			if err != nil {
				t.Fatalf("MulNTTFinalTo(compact) failed: %v", err)
			}
			if !freedX || !freedY {
				t.Fatalf("MulNTTFinalTo(compact) did not invoke free callbacks: freedX=%v freedY=%v", freedX, freedY)
			}
			if wordsToBigInt(gotCompact).Cmp(wantMul) != 0 {
				t.Fatalf("MulNTTFinalTo(compact) mismatch for %s", tc.name)
			}
		})
	}
}

func TestNTTEdgeCasesAndSaturatedCarries(t *testing.T) {
	t.Parallel()

	// Zero / empty operands.
	if res, err := SqrNTTTo(nil, nil); err != nil || len(res) != 0 {
		t.Fatalf("SqrNTTTo(nil) = (%v, %v), want (nil, nil)", res, err)
	}
	if res, err := SqrNTTTo(nil, []big.Word{0, 0, 0}); err != nil || len(res) != 0 {
		t.Fatalf("SqrNTTTo(zeros) = (%v, %v), want (nil, nil)", res, err)
	}
	freedX, freedY := false, false
	if res, err := MulNTTFinalTo(nil, nil, []big.Word{1}, func() { freedX = true }, func() { freedY = true }, false); err != nil || len(res) != 0 || !freedX || !freedY {
		t.Fatalf("MulNTTFinalTo(zero) unexpected: res=%v err=%v freed=(%v,%v)", res, err, freedX, freedY)
	}

	// All-ones saturated words spanning > 65536 64-bit limbs (stressing Garner
	// multi-chunk carry propagation where every word overflows into the next).
	nWords := u64WordsToBigWords(35000)
	ones := makeAllOnesWords(nWords)
	onesBig := wordsToBigInt(ones)
	wantSq := new(big.Int).Mul(onesBig, onesBig)

	// Test SqrNTTTo with dst reuse.
	dst := make([]big.Word, 2*nWords)
	gotSq, err := SqrNTTTo(dst, ones)
	if err != nil {
		t.Fatalf("SqrNTTTo(all-ones) error: %v", err)
	}
	if wordsToBigInt(gotSq).Cmp(wantSq) != 0 {
		t.Fatalf("SqrNTTTo(all-ones) mismatch")
	}

	// Test Direct and Compact on all-ones * all-ones.
	for _, compact := range []bool{false, true} {
		gotMul, mulErr := MulNTTFinalTo(nil, ones, ones, nil, nil, compact)
		if mulErr != nil {
			t.Fatalf("MulNTTFinalTo(all-ones, compact=%v) error: %v", compact, mulErr)
		}
		if wordsToBigInt(gotMul).Cmp(wantSq) != 0 {
			t.Fatalf("MulNTTFinalTo(all-ones, compact=%v) mismatch", compact)
		}
	}
}

func TestPolValuesInPlaceWithBumpAndPurgePools(t *testing.T) {
	t.Parallel()

	x := makeBigInt(91, 2000)
	y := makeBigInt(92, 2000)
	var xb, yb nat = x.Bits(), y.Bits()
	k, m := fftSize(xb, yb)
	nWords := valueSize(k, m, 2)

	ba := AcquireBumpAllocator(EstimateBumpCapacity(len(xb) + len(yb)))
	defer ReleaseBumpAllocator(ba)

	// SqrInPlaceWithBump parity against SqrWithBump.
	pX := polyFromNatPooled(xb, k, m)
	defer pX.Release()
	vRef, err := pX.TransformWithBump(nWords, ba)
	if err != nil {
		t.Fatalf("TransformWithBump(x): %v", err)
	}
	defer vRef.Release()
	vInPlace, err := pX.TransformWithBump(nWords, ba)
	if err != nil {
		t.Fatalf("TransformWithBump(x) #2: %v", err)
	}
	defer vInPlace.Release()

	sqrRef, err := vRef.SqrWithBump(ba)
	if err != nil {
		t.Fatalf("SqrWithBump: %v", err)
	}
	defer sqrRef.Release()
	vInPlace.SqrInPlaceWithBump(ba)
	assertSamePolValues(t, &vInPlace, &sqrRef)

	// MulInPlaceWithBump parity against MulWithBump.
	pY := polyFromNatPooled(yb, k, m)
	defer pY.Release()
	qVal, err := pY.TransformWithBump(nWords, ba)
	if err != nil {
		t.Fatalf("TransformWithBump(y): %v", err)
	}
	defer qVal.Release()

	mulRef, err := vRef.MulWithBump(&qVal, ba)
	if err != nil {
		t.Fatalf("MulWithBump: %v", err)
	}
	defer mulRef.Release()
	vRef.MulInPlaceWithBump(&qVal, ba)
	assertSamePolValues(t, &vRef, &mulRef)

	// PurgeLargeWordPools must execute cleanly without panics or races.
	PurgeLargeWordPools()
}

// TestNTTThresholdRouting exercises fftmulTo and fftsqrTo routing through
// Mul/MulTo/Sqr/SqrTo with SetNTTThresholdWords lowered temporarily.
// Does not call t.Parallel() because it mutates global threshold state.
func TestNTTThresholdRouting(t *testing.T) {
	origNTT := NTTThresholdWords()
	origFFT := getFFTThreshold()
	t.Cleanup(func() {
		SetNTTThresholdWords(origNTT)
		SetFFTThreshold(origFFT)
	})

	SetFFTThreshold(64)
	SetNTTThresholdWords(256)
	if got := NTTThresholdWords(); got != 256 {
		t.Fatalf("NTTThresholdWords() = %d, want 256", got)
	}

	x := makeBigInt(41, 200)
	y := makeBigInt(42, 200)
	wantMul := new(big.Int).Mul(x, y)
	wantSqr := new(big.Int).Mul(x, x)

	gotMul, err := Mul(x, y)
	if err != nil || gotMul.Cmp(wantMul) != 0 {
		t.Fatalf("Mul via NTT failed: err=%v cmp=%d", err, gotMul.Cmp(wantMul))
	}
	gotMulTo := new(big.Int)
	if _, err = MulTo(gotMulTo, x, y); err != nil || gotMulTo.Cmp(wantMul) != 0 {
		t.Fatalf("MulTo via NTT failed: err=%v", err)
	}
	gotSqr, err := Sqr(x)
	if err != nil || gotSqr.Cmp(wantSqr) != 0 {
		t.Fatalf("Sqr via NTT failed: err=%v", err)
	}
	gotSqrTo := new(big.Int)
	if _, err = SqrTo(gotSqrTo, x); err != nil || gotSqrTo.Cmp(wantSqr) != 0 {
		t.Fatalf("SqrTo via NTT failed: err=%v", err)
	}
}

func TestBigfftMulSqrToContext_CancelAndCompact(t *testing.T) {
	origNTT := NTTThresholdWords()
	origFFT := getFFTThreshold()
	cache := GetTransformCache()
	origCacheCfg := cache.Config()
	t.Cleanup(func() {
		SetNTTThresholdWords(origNTT)
		SetFFTThreshold(origFFT)
		SetTransformCacheConfig(origCacheCfg)
		cache.Clear()
	})

	// 1. Historical Mul/MulTo/Sqr/SqrTo/MulUncached keep their 1800-word guard,
	// while MulFFTToContext and SqrFFTToContext bypass it.
	t.Run("Default1800GuardPreserved", func(t *testing.T) {
		if got := FFTThresholdWords(); got != 1800 {
			t.Fatalf("FFTThresholdWords() = %d, want 1800", got)
		}
		SetFFTThreshold(defaultFFTThresholdWords)
		SetNTTThresholdWords(origNTT)
		SetTransformCacheConfig(TransformCacheConfig{MaxEntries: 64, MinBitLen: 0, Enabled: true})
		cache.Clear()

		x := makeBigInt(17, 200)
		y := makeBigInt(19, 200)
		wantMul := new(big.Int).Mul(x, y)
		wantSqr := new(big.Int).Mul(x, x)

		if got, err := Mul(x, y); err != nil || got.Cmp(wantMul) != 0 {
			t.Fatalf("Mul(200w): err=%v cmp=%d", err, got.Cmp(wantMul))
		}
		if got, err := MulTo(new(big.Int), x, y); err != nil || got.Cmp(wantMul) != 0 {
			t.Fatalf("MulTo(200w): err=%v cmp=%d", err, got.Cmp(wantMul))
		}
		if got, err := MulUncached(x, y); err != nil || got.Cmp(wantMul) != 0 {
			t.Fatalf("MulUncached(200w): err=%v cmp=%d", err, got.Cmp(wantMul))
		}
		if got, err := Sqr(x); err != nil || got.Cmp(wantSqr) != 0 {
			t.Fatalf("Sqr(200w): err=%v cmp=%d", err, got.Cmp(wantSqr))
		}
		if got, err := SqrTo(new(big.Int), x); err != nil || got.Cmp(wantSqr) != 0 {
			t.Fatalf("SqrTo(200w): err=%v cmp=%d", err, got.Cmp(wantSqr))
		}
		if stats := cache.Stats(); stats.Hits != 0 || stats.Misses != 0 || stats.Size != 0 {
			t.Fatalf("historical entry points bypassed 1800-word guard: %+v", stats)
		}

		ctx := context.Background()
		if got, err := MulFFTToContext(ctx, new(big.Int), x, y, false); err != nil || got.Cmp(wantMul) != 0 {
			t.Fatalf("MulFFTToContext(200w): err=%v", err)
		}
		if got, err := SqrFFTToContext(ctx, new(big.Int), x); err != nil || got.Cmp(wantSqr) != 0 {
			t.Fatalf("SqrFFTToContext(200w): err=%v", err)
		}
		if stats := cache.Stats(); stats.Size == 0 {
			t.Fatalf("MulFFTToContext/SqrFFTToContext did not enter FFT below 1800 words: %+v", stats)
		}
	})

	// 2. Pre-flight cancellation and compact vs direct parity at SetNTTThresholdWords(256).
	t.Run("PreFlightAndCompactParity", func(t *testing.T) {
		SetFFTThreshold(64)
		SetNTTThresholdWords(256)
		SetTransformCacheConfig(TransformCacheConfig{MaxEntries: 64, MinBitLen: 0, Enabled: false})
		cache.Clear()

		xFermat := makeBigInt(23, 100) // wordLen = 200 < 256 -> Fermat
		yFermat := makeBigInt(29, 100)
		xNTT := makeBigInt(31, 200) // wordLen = 400 >= 256 -> NTT
		yNTT := makeBigInt(37, 200)

		for _, regime := range []struct {
			name string
			x, y *big.Int
		}{
			{"Fermat", xFermat, yFermat},
			{"NTT", xNTT, yNTT},
		} {
			wantMul := new(big.Int).Mul(regime.x, regime.y)
			wantSqr := new(big.Int).Mul(regime.x, regime.x)

			for _, compact := range []bool{false, true} {
				gotMulTo, err := MulToContext(context.Background(), new(big.Int), regime.x, regime.y, compact)
				if err != nil || gotMulTo.Cmp(wantMul) != 0 {
					t.Fatalf("%s MulToContext(compact=%v) failed: err=%v", regime.name, compact, err)
				}
				gotMulFFT, err := MulFFTToContext(context.Background(), new(big.Int), regime.x, regime.y, compact)
				if err != nil || gotMulFFT.Cmp(wantMul) != 0 {
					t.Fatalf("%s MulFFTToContext(compact=%v) failed: err=%v", regime.name, compact, err)
				}
			}
			if got, err := MulUncachedContext(context.Background(), regime.x, regime.y); err != nil || got.Cmp(wantMul) != 0 {
				t.Fatalf("%s MulUncachedContext failed: err=%v", regime.name, err)
			}
			if got, err := SqrToContext(context.Background(), new(big.Int), regime.x); err != nil || got.Cmp(wantSqr) != 0 {
				t.Fatalf("%s SqrToContext failed: err=%v", regime.name, err)
			}
			if got, err := SqrFFTToContext(context.Background(), new(big.Int), regime.x); err != nil || got.Cmp(wantSqr) != 0 {
				t.Fatalf("%s SqrFFTToContext failed: err=%v", regime.name, err)
			}

			cctx, cancel := context.WithCancel(context.Background())
			cancel()

			for _, compact := range []bool{false, true} {
				if _, err := MulToContext(cctx, new(big.Int), regime.x, regime.y, compact); !errors.Is(err, context.Canceled) {
					t.Fatalf("%s pre-canceled MulToContext(compact=%v) got %v, want context.Canceled", regime.name, compact, err)
				}
				if _, err := MulFFTToContext(cctx, new(big.Int), regime.x, regime.y, compact); !errors.Is(err, context.Canceled) {
					t.Fatalf("%s pre-canceled MulFFTToContext(compact=%v) got %v, want context.Canceled", regime.name, compact, err)
				}
			}
			if _, err := MulUncachedContext(cctx, regime.x, regime.y); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s pre-canceled MulUncachedContext got %v, want context.Canceled", regime.name, err)
			}
			if _, err := SqrToContext(cctx, new(big.Int), regime.x); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s pre-canceled SqrToContext got %v, want context.Canceled", regime.name, err)
			}
			if _, err := SqrFFTToContext(cctx, new(big.Int), regime.x); !errors.Is(err, context.Canceled) {
				t.Fatalf("%s pre-canceled SqrFFTToContext got %v, want context.Canceled", regime.name, err)
			}
		}
	})

	// 3. In-flight cancellation across all 5 *Context functions in both Fermat and NTT regimes.
	assertInFlightCancel := func(t *testing.T, name string, fn func(ctx context.Context, words int) error) {
		t.Helper()
		for words := 32_768; words <= 1_048_576; words *= 2 {
			ctx, cancel := context.WithCancel(context.Background())
			timer := time.AfterFunc(time.Millisecond, cancel)
			err := fn(ctx, words)
			timer.Stop()
			cancel()
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				t.Fatalf("%s(words=%d) unexpected error: %v", name, words, err)
			}
		}
		t.Fatalf("%s completed before in-flight cancellation could fire even at 1M words", name)
	}

	for _, regime := range []struct {
		name      string
		nttThresh int
	}{
		{"FermatInFlight", 1 << 30},
		{"NTTInFlight", 256},
	} {
		t.Run(regime.name, func(t *testing.T) {
			SetFFTThreshold(64)
			SetNTTThresholdWords(regime.nttThresh)
			SetTransformCacheConfig(TransformCacheConfig{MaxEntries: 16, MinBitLen: 0, Enabled: false})
			cache.Clear()

			assertInFlightCancel(t, "MulToContext_Direct", func(ctx context.Context, words int) error {
				x := makeBigInt(51, words)
				y := makeBigInt(52, words)
				_, err := MulToContext(ctx, new(big.Int), x, y, false)
				return err
			})
			assertInFlightCancel(t, "MulToContext_Compact", func(ctx context.Context, words int) error {
				x := makeBigInt(53, words)
				y := makeBigInt(54, words)
				_, err := MulToContext(ctx, new(big.Int), x, y, true)
				return err
			})
			assertInFlightCancel(t, "MulFFTToContext_Direct", func(ctx context.Context, words int) error {
				x := makeBigInt(55, words)
				y := makeBigInt(56, words)
				_, err := MulFFTToContext(ctx, new(big.Int), x, y, false)
				return err
			})
			assertInFlightCancel(t, "MulFFTToContext_Compact", func(ctx context.Context, words int) error {
				x := makeBigInt(57, words)
				y := makeBigInt(58, words)
				_, err := MulFFTToContext(ctx, new(big.Int), x, y, true)
				return err
			})
			assertInFlightCancel(t, "MulUncachedContext", func(ctx context.Context, words int) error {
				x := makeBigInt(59, words)
				y := makeBigInt(60, words)
				_, err := MulUncachedContext(ctx, x, y)
				return err
			})
			assertInFlightCancel(t, "SqrToContext", func(ctx context.Context, words int) error {
				x := makeBigInt(61, words)
				_, err := SqrToContext(ctx, new(big.Int), x)
				return err
			})
			assertInFlightCancel(t, "SqrFFTToContext", func(ctx context.Context, words int) error {
				x := makeBigInt(62, words)
				_, err := SqrFFTToContext(ctx, new(big.Int), x)
				return err
			})
		})
	}
}

// FuzzNTTMulSqr exercises SqrNTTTo and MulNTTFinalTo (both Direct and Compact
// modes) directly against math/big.Int.Mul with adversarial operands.
func FuzzNTTMulSqr(f *testing.F) {
	f.Add([]byte{0x01}, []byte{0x02})
	f.Add(makeRepeated(0xff, 512), makeRepeated(0xff, 512))
	f.Add(makeRepeated(0xa5, 4096), makeRepeated(0x5a, 4096))
	f.Add(makeRepeated(0xff, 10000), makeRepeated(0x81, 9000))

	f.Fuzz(func(t *testing.T, a, b []byte) {
		const maxBytes = 32_000
		if len(a) == 0 || len(b) == 0 || len(a) > maxBytes || len(b) > maxBytes {
			return
		}
		x := new(big.Int).SetBytes(a)
		y := new(big.Int).SetBytes(b)

		gotSqr, err := SqrNTTTo(nil, x.Bits())
		if err != nil {
			t.Fatalf("SqrNTTTo error: %v", err)
		}
		if wordsToBigInt(gotSqr).Cmp(new(big.Int).Mul(x, x)) != 0 {
			t.Fatal("SqrNTTTo mismatch against math/big")
		}

		wantMul := new(big.Int).Mul(x, y)
		for _, compact := range []bool{false, true} {
			gotMul, mulErr := MulNTTFinalTo(nil, x.Bits(), y.Bits(), nil, nil, compact)
			if mulErr != nil {
				t.Fatalf("MulNTTFinalTo(compact=%v) error: %v", compact, mulErr)
			}
			if wordsToBigInt(gotMul).Cmp(wantMul) != 0 {
				t.Fatalf("MulNTTFinalTo(compact=%v) mismatch against math/big", compact)
			}
		}
	})
}

func BenchmarkNTT(b *testing.B) {
	applyBenchNTTMode(b)
	cases := []struct {
		name  string
		words int
	}{
		{"4K_words", 4096},
		{"32K_words", 32768},
		{"128K_words", 131072},
	}
	for _, tc := range cases {
		xw := makePatternWords(101+uint64(tc.words), u64WordsToBigWords(tc.words))
		yw := makePatternWords(202+uint64(tc.words), u64WordsToBigWords(tc.words))
		dst := make([]big.Word, 2*len(xw))

		b.Run("SqrNTTTo/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := SqrNTTTo(dst, xw); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("MulNTTFinalTo_Direct/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := MulNTTFinalTo(dst, xw, yw, nil, nil, false); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("MulNTTFinalTo_Compact/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := MulNTTFinalTo(dst, xw, yw, nil, nil, true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
