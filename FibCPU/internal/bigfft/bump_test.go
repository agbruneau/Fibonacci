package bigfft

import (
	"fmt"
	"math"
	"math/big"
	"testing"
)

// ─────────────────────────────────────────────────────────────────────────────
// Unit Tests
// ─────────────────────────────────────────────────────────────────────────────

func TestBumpAllocatorAlloc(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(1000)
	defer ReleaseBumpAllocator(ba)

	// Test basic allocation
	slice1 := ba.Alloc(100)
	if len(slice1) != 100 {
		t.Errorf("Expected slice of length 100, got %d", len(slice1))
	}

	// Verify zeroed
	for i, v := range slice1 {
		if v != 0 {
			t.Errorf("Expected zero at index %d, got %d", i, v)
		}
	}

	// Test second allocation
	slice2 := ba.Alloc(200)
	if len(slice2) != 200 {
		t.Errorf("Expected slice of length 200, got %d", len(slice2))
	}

	// Verify they don't overlap
	slice1[0] = 42
	if slice2[0] == 42 {
		t.Error("Allocations should not overlap")
	}

	// Test used/remaining
	if ba.Used() != 300 {
		t.Errorf("Expected used = 300, got %d", ba.Used())
	}
	if ba.Remaining() != 700 {
		t.Errorf("Expected remaining = 700, got %d", ba.Remaining())
	}
}

func TestBumpAllocatorFallback(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(100)
	defer ReleaseBumpAllocator(ba)

	// Allocate more than capacity - should fall back to make()
	slice := ba.Alloc(200)
	if len(slice) != 200 {
		t.Errorf("Fallback allocation failed, expected 200, got %d", len(slice))
	}
	if ba.fallbacks != 1 {
		t.Errorf("expected fallbacks = 1, got %d", ba.fallbacks)
	}
}

func TestBumpAllocatorAllocUnsafe(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(256)
	defer ReleaseBumpAllocator(ba)

	// Seed the backing buffer with a sentinel pattern, then Reset and call
	// AllocUnsafe to confirm it skips clearing the reused words (PERF-02).
	first := ba.Alloc(64)
	for i := range first {
		first[i] = 0xCAFEBABE
	}
	ba.Reset()

	reused := ba.AllocUnsafe(64)
	if len(reused) != 64 {
		t.Fatalf("AllocUnsafe(64) len = %d, want 64", len(reused))
	}
	if reused[0] != 0xCAFEBABE || reused[63] != 0xCAFEBABE {
		t.Errorf("AllocUnsafe unexpectedly cleared reused buffer: got [0]=%#x [63]=%#x", reused[0], reused[63])
	}
	if ba.fallbacks != 0 {
		t.Errorf("expected 0 fallbacks within capacity, got %d", ba.fallbacks)
	}

	// Exceeding remaining capacity must fall back to a heap allocation.
	fallback := ba.AllocUnsafe(512)
	if len(fallback) != 512 {
		t.Fatalf("AllocUnsafe fallback len = %d, want 512", len(fallback))
	}
	if ba.fallbacks != 1 {
		t.Errorf("expected fallbacks = 1 after over-capacity AllocUnsafe, got %d", ba.fallbacks)
	}
}

func TestBumpAllocatorReset(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(500)
	defer ReleaseBumpAllocator(ba)

	ba.Alloc(100)
	ba.Alloc(100)

	if ba.Used() != 200 {
		t.Errorf("Expected used = 200, got %d", ba.Used())
	}

	ba.Reset()

	if ba.Used() != 0 {
		t.Errorf("Expected used = 0 after reset, got %d", ba.Used())
	}
	if ba.Remaining() != 500 {
		t.Errorf("Expected remaining = 500 after reset, got %d", ba.Remaining())
	}
}

func TestBumpAllocatorAllocFermat(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(1000)
	defer ReleaseBumpAllocator(ba)

	f := ba.allocFermat(99) // Should allocate 100 words
	if len(f) != 100 {
		t.Errorf("Expected fermat of length 100, got %d", len(f))
	}

	// Verify zeroed
	for i, v := range f {
		if v != 0 {
			t.Errorf("Expected zero at index %d, got %d", i, v)
		}
	}
}

func TestBumpAllocatorAllocFermatSlice(t *testing.T) {
	t.Parallel()
	ba := AcquireBumpAllocator(10000)
	defer ReleaseBumpAllocator(ba)

	K := 8
	n := 15 // fermat size = 16

	fermats, words, _ := ba.allocFermatSlice(K, n)

	if len(fermats) != K {
		t.Errorf("Expected %d fermats, got %d", K, len(fermats))
	}

	if len(words) != K*(n+1) {
		t.Errorf("Expected words length %d, got %d", K*(n+1), len(words))
	}

	// Verify each fermat has correct length
	for i, f := range fermats {
		if len(f) != n+1 {
			t.Errorf("Fermat %d has length %d, expected %d", i, len(f), n+1)
		}
	}

	// Verify no overlap
	fermats[0][0] = 123
	if fermats[1][0] == 123 {
		t.Error("Fermat slices should not overlap")
	}
}

func TestBumpFermatSlicePoolIndexingAndRelease(t *testing.T) {
	t.Parallel()

	cases := []struct {
		size int
		want int
	}{
		{0, 0},
		{1, 0},
		{8, 0},
		{9, 1},
		{16, 1},
		{17, 2},
		{32, 2},
		{2048, 8},
		{32768, 12},
		{32769, 13},
		{65536, 13}, // k = 16
		{65537, -1},
	}
	for _, tc := range cases {
		if got := getBumpFermatSlicePoolIndex(tc.size); got != tc.want {
			t.Errorf("getBumpFermatSlicePoolIndex(%d) = %d, want %d", tc.size, got, tc.want)
		}
	}

	// Nil release must be safe.
	releaseBumpFermatSlice(nil)

	// Unpooled size (> 1<<16) falls back cleanly to make without tracking.
	fp, s := acquireBumpFermatSlice(65537)
	if fp != nil || len(s) != 65537 {
		t.Fatalf("acquireBumpFermatSlice(65537) = (%v, len %d), want (nil, 65537)", fp, len(s))
	}

	// Pooled size including k = 16 (65536) tracks and releases cleanly on Reset.
	ba := AcquireBumpAllocator(65536 * 2)
	defer ReleaseBumpAllocator(ba)
	fermats, _, cleanup := ba.allocFermatSliceUnsafe(65536, 1)
	defer cleanup()
	if len(fermats) != 65536 || len(ba.fermatSlices) != 1 {
		t.Fatalf("k=16 pooled header check failed: len(fermats)=%d tracked=%d", len(fermats), len(ba.fermatSlices))
	}
	ba.Reset()
	if len(ba.fermatSlices) != 0 {
		t.Fatalf("Reset must drain tracked fermatSlices, still have %d", len(ba.fermatSlices))
	}

	// Verify releaseBumpFermatSlice clears element pointers (tested on a
	// non-bucket capacity so it is not Put back into the shared pool, keeping
	// the assertion race-free under t.Parallel() + -race).
	nonBucket := make([]fermat, 7)
	for i := range nonBucket {
		nonBucket[i] = fermat{1}
	}
	releaseBumpFermatSlice(&nonBucket)
	for i, f := range nonBucket {
		if f != nil {
			t.Fatalf("releaseBumpFermatSlice did not clear slot %d", i)
		}
	}
}

// TestTransformWithBump_DirtyBumpBuffer proves that using AllocUnsafe with
// tail-only zeroing inside (*Poly).transform never leaks stale words from a
// prior BumpAllocator session (PERF-02, ANOM-10).
func TestTransformWithBump_DirtyBumpBuffer(t *testing.T) {
	t.Parallel()
	const (
		k = uint(5)
		m = 4
	)
	K := 1 << k
	n := valueSize(k, m, 2)

	cases := []struct {
		name   string
		coeffs []nat
	}{
		{
			name:   "empty polynomial",
			coeffs: nil,
		},
		{
			name: "partial coefficients and sparse lengths",
			coeffs: []nat{
				{1, 2, 3, 4},
				{},
				{0x12345678, 0x9ABCDEF0},
				{7},
				{11, 13, 17, 19},
			},
		},
		{
			name: "half-full polynomial",
			coeffs: func() []nat {
				a := make([]nat, K/2)
				for i := range a {
					a[i] = nat{big.Word(i + 1), big.Word(i*3 + 7)}
				}
				return a
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := Poly{K: k, M: m, A: tc.coeffs}

			want, err := p.Transform(n)
			if err != nil {
				t.Fatalf("reference Transform failed: %v", err)
			}
			defer want.Release()

			capWords := (K + 4) * (n + 1)
			ba := AcquireBumpAllocator(capWords)
			defer ReleaseBumpAllocator(ba)

			// Poison the entire bump buffer with all-ones, then Reset so
			// AllocUnsafe hands back dirty memory.
			poison := ba.Alloc(capWords)
			for i := range poison {
				poison[i] = ^big.Word(0)
			}
			ba.Reset()

			got, err := p.TransformWithBump(n, ba)
			if err != nil {
				t.Fatalf("TransformWithBump failed: %v", err)
			}
			defer got.Release()

			if ba.fallbacks != 0 {
				t.Fatalf("unexpected heap fallbacks: %d", ba.fallbacks)
			}
			assertSamePolValues(t, &got, &want)
		})
	}
}

func TestEstimateBumpCapacity(t *testing.T) {
	t.Parallel()
	tests := []struct {
		wordLen int
		minCap  int // Minimum expected capacity
	}{
		{-1, 0},
		{0, 0},
		{100, 100},
		{10000, 10000},
		{100000, 100000},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("Words=%d", tc.wordLen), func(t *testing.T) {
			t.Parallel()
			gotCap := EstimateBumpCapacity(tc.wordLen)
			if tc.wordLen <= 0 {
				if gotCap != 0 {
					t.Errorf("EstimateBumpCapacity(%d) = %d, want 0", tc.wordLen, gotCap)
				}
				return
			}
			if gotCap < tc.minCap {
				t.Errorf("EstimateBumpCapacity(%d) = %d, expected at least %d", tc.wordLen, gotCap, tc.minCap)
			}
		})
	}
}

// TestEstimateBumpCapacityCoversAllConsumersAndK16 verifies analytically that
// EstimateBumpCapacity(wordLen) never undershoots either fftmulTo or
// executeDoublingStepFFT across all fftSizeThreshold boundaries, Fibonacci
// indices up to N = 10^8, and k = 16 operands (bits > 600 << 20), and never
// overflows int on 32-bit or 64-bit targets (PERF-02, ANOM-02).
func TestEstimateBumpCapacityCoversAllConsumersAndK16(t *testing.T) {
	t.Parallel()

	// Collect test word lengths:
	// 1. Every fftSizeThreshold boundary (i = 3..15) +/- 4 words.
	// 2. Fibonacci doubling-step and matrix-mul word lengths up to N = 10^8,
	//    including 21.5M and 48M where the old estimator fell short.
	// 3. Above 600 << 20 bits where k reaches 16.
	wordLens := make([]int, 0, 160)
	for i := 3; i < len(fftSizeThreshold); i++ {
		boundaryWords := int(fftSizeThreshold[i] / int64(_W))
		for delta := -4; delta <= 4; delta++ {
			if w := boundaryWords + delta; w > 0 {
				wordLens = append(wordLens, w)
			}
		}
	}
	for _, fibN := range []uint64{100_000, 1_000_000, 10_000_000, 21_500_000, 48_000_000, 100_000_000} {
		bitLen := uint64(float64(fibN) * log2Phi)
		w := int((bitLen + uint64(_W) - 1) / uint64(_W))
		wordLens = append(wordLens, w, 2*w)
	}
	k16Words := int((600<<20)/int64(_W)) + 10
	wordLens = append(wordLens, k16Words, k16Words*2)

	for _, w := range wordLens {
		got := EstimateBumpCapacity(w)
		if got <= 0 {
			t.Fatalf("EstimateBumpCapacity(%d) = %d, want > 0", w, got)
		}

		// Consumer 1: executeDoublingStepFFT uses GetFFTParams(wordLen + 2)
		// and performs 2 forward transforms, each allocating (K + 2) * (n + 1).
		kStep, mStep := GetFFTParams(w + 2)
		nStep := valueSize(kStep, mStep, 2)
		stepActual := 2 * ((int64(1) << kStep) + 2) * (int64(nStep) + 1)

		// Consumer 2: fftmulTo uses fftSize (GetFFTParams(wordLen)) and
		// performs 2 forward transforms + 1 pointwise scratch (8*n + 1) +
		// 1 inverse transform (3*(n + 1)).
		kMul, mMul := GetFFTParams(w)
		nMul := valueSize(kMul, mMul, 2)
		mulActual := (2*(int64(1)<<kMul)+7)*(int64(nMul)+1) + 8*int64(nMul) + 1

		if int64(got) < stepActual {
			t.Errorf("wordLen=%d (kStep=%d): EstimateBumpCapacity=%d < executeDoublingStepFFT need=%d",
				w, kStep, got, stepActual)
		}
		if int64(got) < mulActual {
			t.Errorf("wordLen=%d (kMul=%d): EstimateBumpCapacity=%d < fftmulTo need=%d",
				w, kMul, got, mulActual)
		}
	}

	// Explicitly verify k = 16 handling above 600 << 20 bits.
	k16, m16 := GetFFTParams(k16Words + 2)
	if k16 != 16 {
		t.Fatalf("expected k = 16 for wordLen=%d (bits > 600<<20), got k=%d", k16Words, k16)
	}
	n16 := valueSize(k16, m16, 2)
	wantK16 := (2*(int64(1)<<16)+7)*(int64(n16)+1) + 8*int64(n16) + 64
	if got := EstimateBumpCapacity(k16Words); int64(got) != wantK16 {
		t.Errorf("EstimateBumpCapacity(%d) for k=16 = %d, want %d", k16Words, got, wantK16)
	}

	// Verify overflow saturation on extreme values (guards GOARCH=386/arm).
	for _, extreme := range []int{1 << 28, 1 << 29, math.MaxInt / 2, math.MaxInt - 1, math.MaxInt} {
		if got := EstimateBumpCapacity(extreme); got <= 0 {
			t.Errorf("EstimateBumpCapacity(%d) = %d, want > 0 (overflow wrap)", extreme, got)
		}
	}
}

// TestBumpAllocatorNoFallbackRealOps drives actual FFT multiplication and
// doubling-step forward transforms across multiple FFT levels (including
// F(10M)-class operands and threshold boundaries) and asserts 0 heap fallbacks
// in BumpAllocator (PERF-02, ANOM-02).
func TestBumpAllocatorNoFallbackRealOps(t *testing.T) {
	t.Parallel()

	operandWordLens := []int{
		64,     // k = 4
		2000,   // k = 8 (above default FFT threshold)
		8191,   // straddles 1<<20 bit threshold on 64-bit
		24576,  // straddles 3<<20 bit threshold on 64-bit
		55_000, // F(10M) final doubling step scale (k = 11)
	}

	for _, words := range operandWordLens {
		t.Run(fmt.Sprintf("words=%d", words), func(t *testing.T) {
			t.Parallel()
			x := make(nat, words)
			y := make(nat, words)
			for i := range x {
				x[i] = big.Word(uint64(i)*0x9E3779B97F4A7C15 + 1)
				y[i] = big.Word(uint64(i)*0xBF58476D1CE4E5B9 + 3)
			}

			// Path 1: fftmulTo-equivalent (MulWithBump + IntTo).
			k, m := fftSize(x, y)
			baMul := AcquireBumpAllocator(EstimateBumpCapacity(len(x) + len(y)))
			defer ReleaseBumpAllocator(baMul)
			xp := polyFromNat(x, k, m)
			yp := polyFromNat(y, k, m)
			rp, err := xp.MulWithBump(&yp, baMul)
			if err != nil {
				t.Fatalf("MulWithBump(words=%d) failed: %v", words, err)
			}
			rp.Release()
			if baMul.fallbacks != 0 {
				t.Errorf("MulWithBump(words=%d): fallbacks = %d, want 0 (used=%d cap=%d)",
					words, baMul.fallbacks, baMul.Used(), len(baMul.buffer))
			}

			// Path 2: executeDoublingStepFFT-equivalent (2 forward transforms).
			kStep, mStep := GetFFTParams(2*words + 2)
			nStep := ValueSize(kStep, mStep, 2)
			baStep := AcquireBumpAllocator(EstimateBumpCapacity(2 * words))
			defer ReleaseBumpAllocator(baStep)
			pFk := polyFromNat(x, kStep, mStep)
			pFk1 := polyFromNat(y, kStep, mStep)
			vFk, err := pFk.TransformWithBump(nStep, baStep)
			if err != nil {
				t.Fatalf("TransformWithBump FK(words=%d) failed: %v", words, err)
			}
			vFk.Release()
			vFk1, err := pFk1.TransformWithBump(nStep, baStep)
			if err != nil {
				t.Fatalf("TransformWithBump FK1(words=%d) failed: %v", words, err)
			}
			vFk1.Release()
			if baStep.fallbacks != 0 {
				t.Errorf("DoublingStepFFT(words=%d): fallbacks = %d, want 0 (used=%d cap=%d)",
					words, baStep.fallbacks, baStep.Used(), len(baStep.buffer))
			}
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Benchmarks
// ─────────────────────────────────────────────────────────────────────────────

// BenchmarkAllocVsMake compares bump allocation to regular make()
func BenchmarkAllocVsMake(b *testing.B) {
	sizes := []int{64, 256, 1024, 4096}

	for _, size := range sizes {
		b.Run("Make_"+formatSize(size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = make([]big.Word, size)
			}
		})

		b.Run("Bump_"+formatSize(size), func(b *testing.B) {
			b.ReportAllocs()
			ba := AcquireBumpAllocator(size * b.N)
			defer ReleaseBumpAllocator(ba)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = ba.Alloc(size)
			}
		})

		b.Run("Pool_"+formatSize(size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				s := acquireWordSlice(size)
				releaseWordSlice(s)
			}
		})
	}
}

// BenchmarkFFTMulWithBump compares FFT multiplication with and without bump allocator
func BenchmarkFFTMulWithBump(b *testing.B) {
	sizes := []int{10000, 100000, 1000000}

	for _, size := range sizes {
		// Create test numbers
		x := make(nat, size)
		y := make(nat, size)
		for i := range x {
			x[i] = big.Word(i + 1)
			y[i] = big.Word(i + 2)
		}

		b.Run("fftmulTo_"+formatSize(size)+"_words", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, err := fftmulTo(nil, x, y)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkFFTSqrWithBump compares FFT squaring with and without bump allocator
func BenchmarkFFTSqrWithBump(b *testing.B) {
	sizes := []int{10000, 100000, 1000000}

	for _, size := range sizes {
		x := make(nat, size)
		for i := range x {
			x[i] = big.Word(i + 1)
		}

		b.Run("fftsqrTo_"+formatSize(size)+"_words", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, err := fftsqrTo(nil, x)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func formatSize(size int) string {
	if size >= 1000000 {
		return fmt.Sprintf("%dM", size/1000000)
	}
	if size >= 1000 {
		return fmt.Sprintf("%dK", size/1000)
	}
	return fmt.Sprintf("%d", size)
}

// BenchmarkBumpAllocatorReuse tests the benefit of reusing bump allocators
func BenchmarkBumpAllocatorReuse(b *testing.B) {
	b.ReportAllocs()
	capacity := 100000

	b.Run("NewEachTime", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			ba := &BumpAllocator{buffer: make([]big.Word, capacity)}
			_ = ba.Alloc(1000)
			_ = ba.Alloc(2000)
			_ = ba.Alloc(3000)
		}
	})

	b.Run("PooledReuse", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			ba := AcquireBumpAllocator(capacity)
			_ = ba.Alloc(1000)
			_ = ba.Alloc(2000)
			_ = ba.Alloc(3000)
			ReleaseBumpAllocator(ba)
		}
	})
}

// BenchmarkExtendedPoolSizes tests the new larger pool sizes
func BenchmarkExtendedPoolSizes(b *testing.B) {
	b.ReportAllocs()
	sizes := []int{262144, 1048576, 4194304} // 256K, 1M, 4M words

	for _, size := range sizes {
		b.Run("Pool_"+formatSize(size)+"_words", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				s := acquireWordSlice(size)
				releaseWordSlice(s)
			}
		})
	}
}
