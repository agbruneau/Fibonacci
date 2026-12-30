package arith

import (
	"fmt"
	"math"
	"testing"
)

func TestBumpThreeIndexDisjoint(t *testing.T) {
	t.Parallel()

	eng := NewEngine(EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()

	// Nil safety.
	var nilBump *Bump
	nilBump.Reset()
	nilBump.Release()
	nilBump.Discard()
	if nilBump.Cap() != 0 || nilBump.Remaining() != 0 {
		t.Fatal("nil Bump Cap/Remaining must be 0")
	}

	ba := eng.AcquireBump(1000)
	if ba.Cap() < 1000 || ba.Remaining() != 1000 {
		t.Fatalf("AcquireBump(1000): Cap=%d Remaining=%d", ba.Cap(), ba.Remaining())
	}

	// Non-positive alloc returns nil.
	if ba.alloc(0) != nil || ba.alloc(-5) != nil || ba.allocUnsafe(0) != nil || ba.allocUnsafe(-1) != nil {
		t.Fatal("non-positive alloc must return nil")
	}

	// Nested save/restore and 3-index disjointness.
	a := ba.alloc(100)
	for i := range a {
		if a[i] != 0 {
			t.Fatalf("alloc not zeroed at %d", i)
		}
	}
	mark1 := ba.save()
	b := ba.allocUnsafe(50)
	if len(a) != 100 || len(b) != 50 {
		t.Fatalf("unexpected lengths %d, %d", len(a), len(b))
	}
	if aliases(Nat(a), Nat(b)) {
		t.Fatal("adjacent Bump allocations must not alias (missing 3-index cap)")
	}
	b[0] = 0xCAFEBABE
	a = append(a, 0xDEADBEEF)
	if b[0] != 0xCAFEBABE || len(a) != 101 {
		t.Fatal("append on 3-index Bump slice corrupted neighbor")
	}

	// Nested fermat slice tracking + restore.
	mark2 := ba.save()
	fermats, words := ba.allocFermatSlice(8, 15)
	if len(fermats) != 8 || len(words) != 8*16 {
		t.Fatalf("allocFermatSlice unexpected lengths %d, %d", len(fermats), len(words))
	}
	if aliases(Nat(fermats[0]), Nat(fermats[1])) {
		t.Fatal("fermat slices from Bump must not alias")
	}
	ba.restore(mark2)
	if len(ba.fermatSlices) != mark2.fermatSlices || ba.Remaining() != 1000-150 {
		t.Fatalf("restore(mark2) mismatch: slices=%d remaining=%d", len(ba.fermatSlices), ba.Remaining())
	}

	ba.restore(mark1)
	if ba.Remaining() != 1000-100 {
		t.Fatalf("restore(mark1) remaining=%d, want 900", ba.Remaining())
	}

	// Heap fallback does not alter offset.
	remBefore := ba.Remaining()
	fb := ba.alloc(2000)
	if len(fb) != 2000 || ba.Remaining() != remBefore || ba.fallbacks != 1 {
		t.Fatalf("fallback unexpected: len=%d rem=%d (want %d) fallbacks=%d", len(fb), ba.Remaining(), remBefore, ba.fallbacks)
	}

	ba.Reset()
	if ba.Remaining() != 1000 || ba.fallbacks != 0 {
		t.Fatalf("Reset unexpected: rem=%d fallbacks=%d", ba.Remaining(), ba.fallbacks)
	}
	ba.Release()
	ba.Release() // idempotent

	// Discard must not return buffer to pool.
	ba2 := eng.AcquireBump(500)
	_, _ = ba2.allocFermatSliceUnsafe(16, 7)
	ba2.Discard()
	if ba2.buffer != nil || ba2.largeBufPtr != nil || len(ba2.fermatSlices) != 0 {
		t.Fatal("Discard left non-nil references")
	}

	// EstimateTransformBumpCapacity monotonicity and boundedness <= maxAllocLimbs.
	prevCap := 0
	for _, w := range []int{0, 1, 100, 10_000, 100_000, 1_000_000} {
		c := EstimateTransformBumpCapacity(w)
		if w == 0 && c != 0 {
			t.Fatalf("EstimateTransformBumpCapacity(0) = %d, want 0", c)
		}
		if w > 0 && (c < w || c < prevCap || c > maxAllocLimbs) {
			t.Fatalf("EstimateTransformBumpCapacity(%d) = %d (prev=%d, max=%d)", w, c, prevCap, maxAllocLimbs)
		}
		prevCap = c
	}
	for _, extreme := range []int{math.MaxInt / 2, math.MaxInt} {
		c := EstimateTransformBumpCapacity(extreme)
		if c <= 0 || c > maxAllocLimbs {
			t.Fatalf("EstimateTransformBumpCapacity(%d) = %d out of [1, %d]", extreme, c, maxAllocLimbs)
		}
	}

	// Oversized (> 16M) AcquireBump returns cleanly on Release/Discard.
	if largeWordPoolEnabled {
		bigBa := eng.AcquireBump(17 << 20)
		if bigBa.Cap() < 17<<20 || bigBa.largeBufPtr == nil {
			t.Fatalf("oversized AcquireBump unexpected: cap=%d largePtr=%v", bigBa.Cap(), bigBa.largeBufPtr)
		}
		bigBa.Release()
		if bigBa.buffer != nil || bigBa.largeBufPtr != nil {
			t.Fatal("oversized Release must clear references")
		}
	}
	_ = fmt.Sprint(prevCap)
}
