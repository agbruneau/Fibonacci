package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"sync"
	"testing"
	"unsafe"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// noopReporter is a non-nil ProgressCallback used by tests that drive
// CalculateCore directly. The shared library uses a no-op reporter when no
// observer is registered (see FibCalculator.CalculateWithObservers); tests
// that bypass the wrapper must do the same to avoid a nil-call panic from
// progress.ReportStepProgress.
func noopReporter(float64) {}

// TestArenaPoolingNoAliasing verifies that a result returned by CalculateCore
// does not share backing memory with the arena retained in the pooled state.
// This is the safety invariant that lets us pool arenas across calls.
func TestArenaPoolingNoAliasing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fd := &FastDoublingCalculator{}

	r1, err := fd.CalculateCore(ctx, noopReporter, 100_000, Options{})
	if err != nil {
		t.Fatalf("first calc: %v", err)
	}
	snapshot1 := new(big.Int).Set(r1) // independent copy for later comparison

	r2, err := fd.CalculateCore(ctx, noopReporter, 100_000, Options{})
	if err != nil {
		t.Fatalf("second calc: %v", err)
	}
	_ = r2

	// r1 must equal F(100_000) computed earlier — i.e., r2's calculation must not
	// have stomped on r1's backing memory via the pooled arena.
	if r1.Cmp(snapshot1) != 0 {
		t.Fatalf("r1 was mutated by r2 — arena aliasing leak")
	}
}

// TestArenaStateConcurrent stresses the pooled state+arena with many
// concurrent calculations. This is the regression test for the SKIPPED
// race condition; on Windows we run with -count=50 to compensate for
// the absence of -race.
func TestArenaStateConcurrent(t *testing.T) {
	t.Parallel()
	const goroutines = 16
	const itersPerG = 8

	fd := &FastDoublingCalculator{}
	ctx := context.Background()

	// Reference values computed once.
	refs := make(map[uint64]*big.Int)
	for _, n := range []uint64{1000, 10_000, 50_000} {
		r, err := fd.CalculateCore(ctx, noopReporter, n, Options{})
		if err != nil {
			t.Fatalf("ref calc N=%d: %v", n, err)
		}
		refs[n] = r
	}

	var wg sync.WaitGroup
	wg.Add(goroutines)
	errs := make(chan error, goroutines*itersPerG)
	for g := 0; g < goroutines; g++ {
		go func(seed int) {
			defer wg.Done()
			sizes := []uint64{1000, 10_000, 50_000}
			for i := 0; i < itersPerG; i++ {
				n := sizes[(seed+i)%3]
				r, err := fd.CalculateCore(ctx, noopReporter, n, Options{})
				if err != nil {
					errs <- err
					return
				}
				if r.Cmp(refs[n]) != 0 {
					errs <- &mismatchErr{N: n}
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}

type mismatchErr struct{ N uint64 }

func (m *mismatchErr) Error() string {
	return "concurrent result mismatch for N=" + new(big.Int).SetUint64(m.N).String()
}

// TestStateReuseAcrossSizes ensures that an arena sized for small N is
// either reused (if large enough) or grown for a larger N without crashing.
func TestStateReuseAcrossSizes(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}
	ctx := context.Background()

	seq := []uint64{1000, 100_000, 1000, 500_000, 10_000}
	for _, n := range seq {
		if _, err := fd.CalculateCore(ctx, noopReporter, n, Options{}); err != nil {
			t.Fatalf("calc N=%d: %v", n, err)
		}
	}
}

// TestReleaseStateWithResult_NilState verifies safety on nil state.
func TestReleaseStateWithResult_NilState(t *testing.T) {
	t.Parallel()
	src := big.NewInt(42)
	got := ReleaseStateWithResult(nil, src)
	if got != src {
		t.Fatalf("expected pass-through src on nil state, got %v", got)
	}
}

// TestAcquireStateForN_RoundTrip verifies the new pooling API works for a
// trivial size where the arena is not pre-sized.
func TestAcquireStateForN_RoundTrip(t *testing.T) {
	t.Parallel()
	s := AcquireStateForN(100) // n <= 1000: no arena pre-sizing
	if s == nil {
		t.Fatal("nil state from AcquireStateForN")
	}
	if s.FK == nil || s.FK1 == nil {
		t.Fatal("FK/FK1 not initialized")
	}
	src := new(big.Int).SetInt64(123)
	out := ReleaseStateWithResult(s, src)
	if out.Cmp(big.NewInt(123)) != 0 {
		t.Fatalf("expected 123, got %s", out.String())
	}
}

// TestReleaseState_OverLimit_AliasesCleared is the regression guard for the
// R1.1 latent use-after-free fix. It asserts that even when overLimit is true
// (which causes the state to be DROPPED from the pool rather than reused),
// every big.Int slot has been re-pointed to a fresh, empty header BEFORE the
// release returns. Without this guarantee, a slot left aliasing arena memory
// could observe a stale buffer if the arena were ever reused independently
// (e.g., via a refactor that detaches the arena from the state lifecycle).
//
// We construct the over-limit condition synthetically by inflating one slot
// past MaxPooledBitLen via SetBit (which only allocates the necessary words,
// avoiding the cost of computing a real F(n) > 50M bits).
func TestReleaseState_OverLimit_AliasesCleared(t *testing.T) {
	t.Parallel()

	// Helper: assert every slot is a fresh big.Int (BitLen == 0) and is a
	// distinct pointer from the captured aliased header.
	assertCleared := func(t *testing.T, s *CalculationState, captured map[string]*big.Int) {
		t.Helper()
		slots := map[string]*big.Int{
			"FK": s.FK, "FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3,
		}
		for name, slot := range slots {
			if slot == nil {
				t.Fatalf("slot %s is nil after release", name)
			}
			if slot.BitLen() != 0 {
				t.Fatalf("slot %s has BitLen=%d after release, want 0 (alias not cleared)", name, slot.BitLen())
			}
			if slot == captured[name] {
				t.Fatalf("slot %s pointer unchanged after release; clearStateAliases did not run on overLimit branch", name)
			}
		}
	}

	t.Run("ReleaseState_overLimit", func(t *testing.T) {
		t.Parallel()
		s := AcquireStateForN(0)
		// Force overLimit: inflate FK past MaxPooledBitLen.
		s.FK.SetBit(s.FK, MaxPooledBitLen+1, 1)
		if !checkLimit(s.FK) {
			t.Fatalf("precondition failed: FK BitLen=%d not over MaxPooledBitLen=%d", s.FK.BitLen(), MaxPooledBitLen)
		}

		captured := map[string]*big.Int{
			"FK": s.FK, "FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3,
		}

		ReleaseState(s)

		// After release we still hold the state pointer (we are testing the
		// invariant that the state itself was scrubbed before the pool drop).
		assertCleared(t, s, captured)
	})

	t.Run("ReleaseStateWithResult_overLimit", func(t *testing.T) {
		t.Parallel()
		s := AcquireStateForN(0)
		// Force overLimit on a different slot to cover the OR chain.
		s.T2.SetBit(s.T2, MaxPooledBitLen+1, 1)
		if !checkLimit(s.T2) {
			t.Fatalf("precondition failed: T2 BitLen=%d not over MaxPooledBitLen=%d", s.T2.BitLen(), MaxPooledBitLen)
		}

		captured := map[string]*big.Int{
			"FK": s.FK, "FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3,
		}

		src := big.NewInt(7)
		out := ReleaseStateWithResult(s, src)
		if out == nil || out.Cmp(big.NewInt(7)) != 0 {
			t.Fatalf("expected result=7, got %v", out)
		}

		assertCleared(t, s, captured)
	})

	t.Run("ReleaseState_nominal_alsoCleared", func(t *testing.T) {
		// Belt-and-suspenders: the nominal (non-overLimit) path must also
		// clear aliases. This is the historically-correct path; we check it
		// here so a regression on EITHER branch trips this test.
		t.Parallel()
		s := AcquireStateForN(0)
		s.FK.SetInt64(42) // small enough: not over-limit

		captured := map[string]*big.Int{
			"FK": s.FK, "FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3,
		}

		// No-op sink: on the nominal path ReleaseState publishes s into the
		// shared statePool, and assertCleared below would then read slots
		// concurrently mutated by AcquireStateForN in parallel tests.
		finalizeStateReleaseTo(s, func(*CalculationState) {})
		assertCleared(t, s, captured)
	})
}

// TestArenaSlotsBalanced2x_NoIntToOverflow verifies that prepareStateForN
// distributes the interior-sized CalculationArena (~2.66*wordsNeeded) evenly
// across all 5 slots, that interior FFT steps (i >= 1) never overflow a slot
// into heap reallocations inside (*Poly).IntTo, and that the final step (i == 0)
// hands off a detached heap *big.Int zero-copy without aliasing the arena
// (PERF-02, PERF-07, ANOM-03).
func TestArenaSlotsBalanced2x_NoIntToOverflow(t *testing.T) {
	t.Parallel()

	t.Run("SlotDistributionAndIntToMargin", func(t *testing.T) {
		t.Parallel()
		for _, n := range []uint64{100_000, 1_500_000, 10_000_000} {
			wordsNeeded, slotWords, totalWords := acquireSizingForN(n)

			s := &CalculationState{
				FK: new(big.Int), FK1: new(big.Int),
				T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
			}
			prepareStateForN(s, n)

			if got := s.arena.CapacityWords(); got != totalWords {
				t.Errorf("n=%d: arena.CapacityWords() = %d, want %d", n, got, totalWords)
			}
			if got := s.arena.UsedWords(); got != totalWords {
				t.Errorf("n=%d: arena.UsedWords() = %d, want %d (full arena utilization)", n, got, totalWords)
			}
			for name, slot := range map[string]*big.Int{"FK": s.FK, "FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3} {
				if gotCap := cap(slot.Bits()); gotCap != slotWords {
					t.Errorf("n=%d: slot %s cap = %d, want %d", n, name, gotCap, slotWords)
				}
			}

			// Verify bump sizing targets F(n) (wordsNeeded + 2) via
			// single-phase EstimateTransformBumpCapacity, not F(2n) (PERF-01).
			wantBump := bigfft.EstimateTransformBumpCapacity(wordsNeeded + FFTSafetyMarginWords)
			if s.fftBumpCapWords != wantBump {
				t.Errorf("n=%d: fftBumpCapWords = %d, want %d", n, s.fftBumpCapWords, wantBump)
			}

			finalizeStateReleaseTo(s, func(*CalculationState) {})
		}

		// Mathematical check across 100K..10B (no large allocation): interior
		// slotWords must strictly cover the i=1 (*Poly).IntTo length.
		if bits.UintSize == 64 {
			for _, n := range []uint64{100_000, 755_000, 1_500_000, 3_020_000, 10_000_000, 100_000_000, 1_000_000_000, 10_000_000_000} {
				wordsNeeded, slotWords, _ := acquireSizingForN(n)
				interiorOperandWords := wordsNeeded/4 + 1
				k, m := bigfft.GetFFTParams(2*interiorOperandWords + FFTSafetyMarginWords)
				nWords := bigfft.ValueSize(k, m, 2)
				intToLen := (1<<k)*m + 1 + (nWords + 1)
				if slotWords < intToLen {
					t.Errorf("n=%d: interior slotWords %d < i=1 (*Poly).IntTo length %d", n, slotWords, intToLen)
				}
			}
		}
	})

	t.Run("EndToEndZeroHeapReallocAndZeroCopyHandoff", func(t *testing.T) {
		if bits.UintSize != 64 {
			t.Skip("64-bit arena word-count invariant")
		}
		t.Parallel()

		sizes := []uint64{1_500_000, 1_500_001}
		if !testing.Short() {
			sizes = append(sizes, 10_000_000, 10_000_001)
		}

		strategies := []struct {
			name     string
			strategy DoublingStepExecutor
		}{
			{"FastDoubling", &AdaptiveStrategy{}},
			{"FFTBased", &FFTOnlyStrategy{}},
		}

		opts := normalizeOptions(Options{
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      DefaultFFTThreshold,
		})

		for _, n := range sizes {
			for _, st := range strategies {
				t.Run(fmt.Sprintf("%s/%d", st.name, n), func(t *testing.T) {
					t.Parallel()
					_, wantSlotCap, _ := acquireSizingForN(n)

					s := &CalculationState{
						FK: new(big.Int), FK1: new(big.Int),
						T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
					}
					prepareStateForN(s, n)

					initialPtrs := map[*big.Word]bool{
						unsafe.SliceData(s.FK.Bits()):  true,
						unsafe.SliceData(s.FK1.Bits()): true,
						unsafe.SliceData(s.T1.Bits()):  true,
						unsafe.SliceData(s.T2.Bits()):  true,
						unsafe.SliceData(s.T3.Bits()):  true,
					}
					if len(initialPtrs) != 5 {
						t.Fatalf("expected 5 distinct arena slot backings, got %d", len(initialPtrs))
					}

					fw := NewDoublingFramework(st.strategy)
					raw, err := fw.ExecuteDoublingLoop(context.Background(), noopReporter, n, opts, s, true)
					if err != nil {
						finalizeStateReleaseTo(s, func(*CalculationState) {})
						t.Fatalf("ExecuteDoublingLoop(%s, %d) error: %v", st.name, n, err)
					}
					if raw == nil || raw.Sign() <= 0 {
						finalizeStateReleaseTo(s, func(*CalculationState) {})
						t.Fatalf("invalid result: %v", raw)
					}

					// All 4 interior working slots stay strictly inside the arena.
					for name, slot := range map[string]*big.Int{"FK1": s.FK1, "T1": s.T1, "T2": s.T2, "T3": s.T3} {
						b := slot.Bits()
						if cap(b) != wantSlotCap {
							t.Errorf("slot %s cap = %d after loop, want %d (interior heap reallocation)", name, cap(b), wantSlotCap)
						}
						if !initialPtrs[unsafe.SliceData(b)] {
							t.Errorf("slot %s backing pointer left CalculationArena", name)
						}
					}

					// Final result s.FK is detached from the arena for zero-copy handoff.
					if s.detachedResult != raw || raw != s.FK {
						t.Errorf("expected raw == s.FK == s.detachedResult for zero-copy handoff")
					}
					if initialPtrs[unsafe.SliceData(raw.Bits())] {
						t.Errorf("detached final result must not alias CalculationArena")
					}

					handed := extractDetachedOrCopy(s, raw)
					finalizeStateReleaseTo(s, func(*CalculationState) {})
					if handed != raw {
						t.Errorf("expected zero-copy handoff (same *big.Int pointer), got a copy")
					}
				})
			}
		}
	})
}
