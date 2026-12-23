package bigfft

import (
	"math/big"
	"testing"
)

// TestReleaseWordSliceResizedReturnsToBucket verifies that a slice whose
// length was reduced after acquisition (but whose capacity still matches a
// bucket size exactly) is correctly returned to its pool, and not silently
// dropped.
//
// Regression test for R1.4: releaseWordSlice must route on cap(slice), not
// on len(slice), and must restore the full bucket capacity before Put so
// the next acquisition gets a usable buffer.
func TestReleaseWordSliceResizedReturnsToBucket(t *testing.T) {
	// No t.Parallel(): we inspect the global miss-counter state.

	// Acquire a slice from the smallest bucket (size 64).
	s := acquireWordSliceUnsafe(64)
	if cap(s) != 64 {
		t.Fatalf("precondition: want cap=64 from bucket 0, got cap=%d", cap(s))
	}
	if len(s) != 64 {
		t.Fatalf("precondition: want len=64 from acquireWordSliceUnsafe(64), got len=%d", len(s))
	}

	// Simulate a caller that reshapes the slice down (e.g. via a temporary
	// view): cap stays 64, only len shrinks.
	s = s[:30]
	if cap(s) != 64 {
		t.Fatalf("precondition: cap must stay 64 after s[:30], got cap=%d", cap(s))
	}

	// The reliable contract: a slice whose cap matches a bucket exactly must
	// be routed back to that bucket (Put), NOT counted as a miss — even when
	// len has been reduced. A zero miss-counter delta proves the slice was
	// pooled rather than dropped.
	//
	// We deliberately do NOT assert sync.Pool *identity* (that the same
	// backing array reappears on a later Get): the stdlib makes no such
	// guarantee, and the per-P victim cache can drop any entry on GC, so a
	// reappearance check is inherently flaky — notably under the -race build's
	// different GC timing. The exact-bucket routing is further covered by
	// TestReleaseWordSliceAllExactBuckets.
	missBefore := WordSlicePoolMissCount()
	releaseWordSlice(s)
	missAfter := WordSlicePoolMissCount()
	if missAfter != missBefore {
		t.Fatalf("releaseWordSlice(cap=64, len=30) was treated as a miss: "+
			"counter delta=%d (want 0)", missAfter-missBefore)
	}
}

// TestReleaseWordSliceMissCountOnNonBucketCap verifies that a slice whose
// capacity does not match any bucket exactly is NOT pushed back into a
// pool (which would corrupt the bucket size invariant) and that the miss
// is recorded for observability.
func TestReleaseWordSliceMissCountOnNonBucketCap(t *testing.T) {
	// No t.Parallel(): the miss counter is global. Other parallel tests
	// may concurrently increment it, so we assert with >= rather than ==.

	// cap=42 falls between buckets (size 64 is the smallest) and is not a
	// bucket size itself — must be a miss.
	s := make([]big.Word, 42)

	missBefore := WordSlicePoolMissCount()
	releaseWordSlice(s)
	missAfter := WordSlicePoolMissCount()

	if missAfter < missBefore+1 {
		t.Fatalf("releaseWordSlice(cap=42) did not increment miss counter: "+
			"before=%d after=%d (want delta >= 1)", missBefore, missAfter)
	}
}

// TestReleaseWordSliceMissCountOnThreeIndexSlice verifies the realistic
// failure mode: a pooled slice that was three-index-sliced (s[a:b:c])
// has its cap shrunk away from the bucket size and must be dropped to GC,
// not silently re-pooled into the wrong bucket.
func TestReleaseWordSliceMissCountOnThreeIndexSlice(t *testing.T) {
	// No t.Parallel(): inspecting the global miss counter.

	// Acquire from bucket 1 (size 256) and shrink cap via three-index slice.
	s := acquireWordSliceUnsafe(256)
	if cap(s) != 256 {
		t.Fatalf("precondition: want cap=256 from bucket 1, got cap=%d", cap(s))
	}
	// s[:100:100] has cap=100, which matches no bucket exactly.
	shrunk := s[:100:100]
	if cap(shrunk) != 100 {
		t.Fatalf("precondition: three-index slice should give cap=100, got %d", cap(shrunk))
	}

	missBefore := WordSlicePoolMissCount()
	releaseWordSlice(shrunk)
	missAfter := WordSlicePoolMissCount()

	if missAfter < missBefore+1 {
		t.Fatalf("releaseWordSlice on three-index-shrunk slice (cap=100) "+
			"did not increment miss counter: before=%d after=%d", missBefore, missAfter)
	}

	// We still hold the original full-cap reference s. Releasing it must
	// succeed cleanly (cap=256 matches bucket 1).
	missBefore2 := WordSlicePoolMissCount()
	releaseWordSlice(s)
	missAfter2 := WordSlicePoolMissCount()
	if missAfter2 != missBefore2 {
		t.Fatalf("releaseWordSlice on full-cap slice (cap=256, bucket 1) "+
			"was wrongly counted as a miss: delta=%d", missAfter2-missBefore2)
	}
}

// TestReleaseWordSliceAllExactBuckets verifies that every documented bucket
// size is accepted as an exact match by releaseWordSlice (no miss
// increment) — this guards against any future drift between
// wordSliceSizes and getWordSlicePoolIndex.
func TestReleaseWordSliceAllExactBuckets(t *testing.T) {
	// No t.Parallel(): global miss counter.

	for _, size := range wordSliceSizes {
		// Skip the largest classes to keep the test memory-light: exercising
		// the first few buckets is enough to validate the routing logic;
		// the boundary table is already covered by TestPoolIndexBoundaryValues.
		if size > 16384 {
			continue
		}
		s := acquireWordSliceUnsafe(size)
		if cap(s) != size {
			t.Fatalf("precondition: acquireWordSliceUnsafe(%d) gave cap=%d", size, cap(s))
		}
		// Reduce length to force the "restore full capacity" path.
		s = s[:1]

		missBefore := WordSlicePoolMissCount()
		releaseWordSlice(s)
		missAfter := WordSlicePoolMissCount()
		if missAfter != missBefore {
			t.Errorf("releaseWordSlice(cap=%d) wrongly counted as miss: delta=%d",
				size, missAfter-missBefore)
		}
	}
}

// TestLargeWordPoolIndexAndReserveCap validates the 64-bit quarter-octave
// large-word recycler, 32-bit guard, and ReserveLargeWordCap scoping (PERF-16).
func TestLargeWordPoolIndexAndReserveCap(t *testing.T) {
	// Not parallel: exercises ReserveLargeWordCap global hint and miss counter.
	linearIdx := func(size int) int {
		if !largeWordPoolEnabled || size <= largeWordMinExclusive || size > largeWordMaxWords {
			return -1
		}
		for i, s := range largeWordSizes {
			if size <= s {
				return i
			}
		}
		return -1
	}

	probeSizes := make([]int, 0, 6+3*len(largeWordSizes))
	probeSizes = append(probeSizes, -1, 0, 64, largeWordMinExclusive, largeWordMinExclusive+1, largeWordMaxWords+1)
	for _, s := range largeWordSizes {
		probeSizes = append(probeSizes, s-1, s, s+1)
	}
	for _, sz := range probeSizes {
		if got, want := getLargeWordPoolIndex(sz), linearIdx(sz); got != want {
			t.Errorf("getLargeWordPoolIndex(%d) = %d, want %d", sz, got, want)
		}
	}

	// Below-threshold and zero requests must return safe no-op releases.
	ReserveLargeWordCap(0)()
	ReserveLargeWordCap(largeWordMinExclusive)()
	if got := largeWordHintCap.Load(); got != 0 {
		t.Fatalf("expected hint=0 for <= 16M words, got %d", got)
	}

	if !largeWordPoolEnabled {
		// On 32-bit targets ReserveLargeWordCap must stay a no-op.
		ReserveLargeWordCap(24 << 20)()
		return
	}

	// Nested reservations track the maximum active bucket and clean up idempotently.
	rel1 := ReserveLargeWordCap(22 << 20) // bucket 24M
	if got := largeWordHintCap.Load(); got != 24<<20 {
		t.Fatalf("hint after 22M reserve = %d, want %d", got, 24<<20)
	}
	rel2 := ReserveLargeWordCap(largeWordMaxWords + 100) // clamps to 512M
	if got := largeWordHintCap.Load(); got != largeWordMaxWords {
		t.Fatalf("hint after clamped reserve = %d, want %d", got, largeWordMaxWords)
	}
	rel2()
	rel2() // idempotent second release
	if got := largeWordHintCap.Load(); got != 24<<20 {
		t.Fatalf("hint after releasing inner = %d, want %d", got, 24<<20)
	}
	rel1()
	if got := largeWordHintCap.Load(); got != 0 {
		t.Fatalf("hint after releasing all = %d, want 0", got)
	}

	// Exercise actual large-word pool acquire + release (20M words bucket,
	// demand-paged) with zero misses and hit reuse.
	missBefore := WordSlicePoolMissCount()
	sp, s := acquireWordSliceUnsafePtr(17 << 20)
	if sp == nil || len(s) != 17<<20 || cap(s) != 20<<20 {
		t.Fatalf("largeWord acquire got (sp=%v, len=%d, cap=%d), want (non-nil, %d, %d)",
			sp != nil, len(s), cap(s), 17<<20, 20<<20)
	}
	s[0] = 42
	releaseWordSlicePtr(sp)
	if got := WordSlicePoolMissCount(); got != missBefore {
		t.Fatalf("largeWord release caused miss: delta=%d", got-missBefore)
	}
	// Acquire zeroed from the same bucket (covers hit+zeroing path).
	sp2, s2 := acquireWordSlicePtr(17 << 20)
	if s2[0] != 0 {
		t.Fatalf("acquireWordSlicePtr did not clear reused largeWord buffer: s2[0]=%#x", s2[0])
	}
	releaseWordSlicePtr(sp2)

	// Non-bucket capacity on releaseWordSlicePtr must count as a miss.
	nonBucket := make([]big.Word, 42)
	missBefore2 := WordSlicePoolMissCount()
	releaseWordSlicePtr(&nonBucket)
	if WordSlicePoolMissCount() < missBefore2+1 {
		t.Fatal("releaseWordSlicePtr on non-bucket cap did not increment miss count")
	}
	releaseWordSlicePtr(nil)
	var nilSlice []big.Word
	releaseWordSlicePtr(&nilSlice)
}

// TestReleaseSlicePoolsClearElementPointers verifies that releaseNatSlice*,
// releaseFermatSlice*, and releaseFermatPtr clear element references and handle
// nil / oversized slices safely (ANOM-15, PERF-16).
func TestReleaseSlicePoolsClearElementPointers(t *testing.T) {
	t.Parallel()

	// Non-bucket capacities are cleared across full capacity (including
	// elements past len when a shortened sub-slice is passed) and not returned
	// to shared pools, so inspecting slots after release is race-free under
	// t.Parallel().
	ns := make([]nat, 5)
	ns[0] = nat{1, 2}
	ns[4] = nat{3}
	releaseNatSlice(ns[:1])
	for i, e := range ns {
		if e != nil {
			t.Fatalf("releaseNatSlice left slot %d non-nil beyond len", i)
		}
	}

	ns2 := make([]nat, 5)
	ns2[2] = nat{9}
	ns2Short := ns2[:1]
	releaseNatSlicePtr(&ns2Short)
	if ns2[2] != nil {
		t.Fatal("releaseNatSlicePtr left slot 2 non-nil beyond len")
	}
	releaseNatSlicePtr(nil)
	var nilNat []nat
	releaseNatSlicePtr(&nilNat)

	fs := make([]fermat, 5)
	fs[1] = fermat{4, 5}
	fs[4] = fermat{6}
	releaseFermatSlice(fs[:1])
	for i, e := range fs {
		if e != nil {
			t.Fatalf("releaseFermatSlice left slot %d non-nil beyond len", i)
		}
	}

	fs2 := make([]fermat, 5)
	fs2[3] = fermat{7}
	fs2Short := fs2[:1]
	releaseFermatSlicePtr(&fs2Short)
	if fs2[3] != nil {
		t.Fatal("releaseFermatSlicePtr left slot 3 non-nil beyond len")
	}
	releaseFermatSlicePtr(nil)
	var nilFerm []fermat
	releaseFermatSlicePtr(&nilFerm)

	// Nil and oversized pointer acquisitions.
	releaseFermatPtr(nil)
	var nilF fermat
	releaseFermatPtr(&nilF)
	if fp, s := acquireNatSlicePtr(natSliceSizes[len(natSliceSizes)-1] + 1); fp != nil || len(s) != natSliceSizes[len(natSliceSizes)-1]+1 {
		t.Fatalf("oversized acquireNatSlicePtr failed: fp=%v len=%d", fp, len(s))
	}
	if fp, s := acquireFermatSlicePtr(fermatSliceSizes[len(fermatSliceSizes)-1] + 1); fp != nil || len(s) != fermatSliceSizes[len(fermatSliceSizes)-1]+1 {
		t.Fatalf("oversized acquireFermatSlicePtr failed: fp=%v len=%d", fp, len(s))
	}
	if fp, f := acquireFermatPtr(fermatSizes[len(fermatSizes)-1] + 1); fp != nil || len(f) != fermatSizes[len(fermatSizes)-1]+1 {
		t.Fatalf("oversized acquireFermatPtr failed: fp=%v len=%d", fp, len(f))
	}
}
