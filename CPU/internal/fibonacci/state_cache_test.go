package fibonacci

import (
	"context"
	"math/big"
	"sync"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// TestCalculatorStateCache_ReusesArena guards the reason the per-calculator
// slot exists: the arena must survive a release/acquire cycle on the same
// calculator instance (the statePool path is flushed by the GC forced after
// every large calculation, which caused a full arena reallocation per call).
func TestCalculatorStateCache_ReusesArena(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}
	const n = 2_000_000

	// Build the first state manually instead of via the shared statePool:
	// under t.Parallel a pooled state can arrive carrying an over-cap arena
	// from another test, which would legitimately bypass the cache slot and
	// flake this test (workflow review finding).
	s1 := &CalculationState{FK: new(big.Int), FK1: new(big.Int), T1: new(big.Int), T2: new(big.Int), T3: new(big.Int)}
	prepareStateForN(s1, n)
	arena1 := s1.arena
	if arena1 == nil {
		t.Fatal("expected an arena for large n")
	}
	res := fd.releaseStateWithResult(s1, big.NewInt(42))
	if res == nil || res.Int64() != 42 {
		t.Fatalf("releaseStateWithResult = %v, want 42", res)
	}

	s2 := fd.acquireStateForN(n)
	defer fd.releaseState(s2)
	if s2.arena != arena1 {
		t.Error("cached arena not reused on second acquire from the same calculator")
	}
	if s2.FK.Sign() != 0 || s2.FK1.Cmp(big.NewInt(1)) != 0 {
		t.Errorf("reused state not re-initialized: FK=%v FK1=%v, want 0 and 1", s2.FK, s2.FK1)
	}
}

// TestCalculatorStateCache_OverCapGoesToPool ensures arenas above
// maxCachedArenaWords are never pinned in the GC-immune slot (they keep the
// historical pool-only behavior, reclaimable under memory pressure).
func TestCalculatorStateCache_OverCapGoesToPool(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}
	// Sized so the ~2.66*wordsNeeded interior arena exceeds maxCachedArenaWords
	// (4M words) while staying far below maxArenaPoolWords: 150M * 0.694 / 64 * 2.66
	// ~= 4.32M words (PERF-02).
	const n = 150_000_000

	s := fd.acquireStateForN(n)
	if s.arena == nil {
		t.Fatal("expected an arena")
	}
	if s.arenaCapWords <= maxCachedArenaWords {
		t.Fatalf("test premise broken: arenaCapWords=%d, want > %d", s.arenaCapWords, maxCachedArenaWords)
	}
	fd.releaseState(s)
	if fd.cachedState.Load() != nil {
		t.Error("over-cap arena must not be retained in the calculator slot")
	}
}

// acquireReslicedOversizedBump acquires a BumpAllocator whose active Remaining()
// equals requested (<= maxCachedArenaWords) while its backing Cap() exceeds
// maxCachedArenaWords, reproducing Tier-3 bumpAllocatorPools reslicing (ANOM-04).
func acquireReslicedOversizedBump(t *testing.T, requested, backing int) *bigfft.BumpAllocator {
	t.Helper()
	for range 8 {
		large := bigfft.AcquireBumpAllocator(backing)
		bigfft.ReleaseBumpAllocator(large)
		ba := bigfft.AcquireBumpAllocator(requested)
		if ba.Remaining() == requested && ba.Cap() >= backing {
			return ba
		}
		bigfft.ReleaseBumpAllocator(ba)
	}
	t.Fatalf("failed to obtain resliced Tier-3 BumpAllocator (requested=%d, backing=%d)", requested, backing)
	return nil
}

// TestCalculatorStateCache_OversizedBumpNotCached verifies that a state whose
// arena fits within maxCachedArenaWords but whose bump scratch exceeds
// maxCachedArenaWords is not pinned in the GC-immune slot (ANOM-04).
func TestCalculatorStateCache_OversizedBumpNotCached(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}

	s := &CalculationState{FK: new(big.Int), FK1: new(big.Int), T1: new(big.Int), T2: new(big.Int), T3: new(big.Int)}
	prepareStateForN(s, 2_000_000)
	s.bump = bigfft.AcquireBumpAllocator(maxCachedArenaWords + 1)
	fd.releaseState(s)

	if fd.cachedState.Load() != nil {
		t.Error("state with oversized bump scratch must not be retained in the calculator slot")
	}
}

// TestCalculatorStateCache_ReslicedOversizedBumpNotCached guards against a
// Tier-3 BumpAllocator whose active Remaining() was resliced below
// maxCachedArenaWords while its backing Cap() still exceeds maxCachedArenaWords
// being pinned permanently in the GC-immune calculator slot (ANOM-04).
//
// Deliberately non-parallel so Tier-3 sync.Pool reuse stays deterministic.
func TestCalculatorStateCache_ReslicedOversizedBumpNotCached(t *testing.T) {
	fd := &FastDoublingCalculator{}

	s := &CalculationState{FK: new(big.Int), FK1: new(big.Int), T1: new(big.Int), T2: new(big.Int), T3: new(big.Int)}
	prepareStateForN(s, 2_000_000)
	s.bump = acquireReslicedOversizedBump(t, 1_100_000, maxCachedArenaWords+1024)
	fd.releaseState(s)

	if fd.cachedState.Load() != nil {
		t.Error("state with resliced oversized-Cap bump scratch must not be retained in the calculator slot")
	}
}

// TestCalculatorStateCache_OverLimitNotCached extends the
// TestReleaseState_OverLimit_AliasesCleared contract to the calculator sink:
// an overLimit state is dropped by finalizeStateReleaseTo before any sink
// runs, so it must never appear in the cache slot.
func TestCalculatorStateCache_OverLimitNotCached(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}

	s := fd.acquireStateForN(2_000_000)
	s.FK.SetBit(s.FK, MaxPooledBitLen+1, 1)
	fd.releaseState(s)
	if fd.cachedState.Load() != nil {
		t.Error("overLimit state must be dropped, not cached")
	}
}

// TestCalculatorStateCache_SequentialResultsIndependent verifies end to end
// that a result returned by one call is not corrupted by a later call that
// reuses the cached arena (the deep copy out of the arena must hold).
func TestCalculatorStateCache_SequentialResultsIndependent(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}
	ctx := context.Background()
	noop := func(float64) {}
	opts := Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold}

	r1, err := fd.CalculateCore(ctx, noop, 100_000, opts)
	if err != nil {
		t.Fatalf("CalculateCore(100k) error: %v", err)
	}
	snapshot := new(big.Int).Set(r1)

	// The second call uses a SMALLER n so the SAME arena is reused (a larger
	// n would allocate a fresh arena and the test would not refute a missing
	// deep-copy — workflow review finding). The reuse overwrites the arena
	// backing; r1 must survive untouched.
	_, err = fd.CalculateCore(ctx, noop, 80_000, opts)
	if err != nil {
		t.Fatalf("CalculateCore(80k) error: %v", err)
	}
	if r1.Cmp(snapshot) != 0 {
		t.Error("result of first call mutated by a later call reusing the cached arena")
	}

	r3, err := fd.CalculateCore(ctx, noop, 100_000, opts)
	if err != nil {
		t.Fatalf("CalculateCore(100k) second run error: %v", err)
	}
	if r3.Cmp(snapshot) != 0 {
		t.Error("same-n results differ across cached calls")
	}
}

// TestStateBump_PinnedAcrossCachedCalls guards F-012: once a calculation has
// taken the FFT path, the bump scratch allocator must travel with the cached
// state and be reused (same pointer) by the next call on the same calculator.
//
// Deliberately NOT parallel, and it starts from a clean statePool (audit
// TST-01). This test was the repository's one known flaky test, documented as
// such in the README and left in place. The mechanism:
//
//	acquireStateForN falls through to the shared statePool. If any earlier test
//	had returned a state whose arena exceeds maxCachedArenaWords (4M words),
//	prepareStateForN happily REUSES that oversized arena — it only allocates
//	when the pooled one is too small. After the calculation, cacheOrPool then
//	refuses to pin it (arenaCapWords > maxCachedArenaWords) and hands it back to
//	the pool, so fd.cachedState is nil and the test fails on "state not cached
//	after first call" — an assertion about a bump allocator, failing because of
//	an arena left behind by an unrelated test.
//
// Both halves matter. resetStatePoolForTest removes the leftover; dropping
// t.Parallel keeps a concurrently running test from putting a new one back
// mid-test (Go resumes parallel tests only after the sequential pass ends, so a
// non-parallel test never overlaps them).
func TestStateBump_PinnedAcrossCachedCalls(t *testing.T) {
	ctx := context.Background()
	noop := func(float64) {}
	// F(1.5M) has ~1.04M bits, above the default FFT threshold, so both
	// FastDoubling (final steps) and FFTBased (all steps) run
	// executeDoublingStepFFT and acquire the bump scratch (PERF-07, ANOM-11).
	opts := Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold}

	cases := []struct {
		name    string
		newCalc func() (CoreCalculator, func() *CalculationState)
	}{
		{
			name: "FastDoubling",
			newCalc: func() (CoreCalculator, func() *CalculationState) {
				fd := &FastDoublingCalculator{}
				return fd, fd.cachedState.Load
			},
		},
		{
			name: "FFTBased",
			newCalc: func() (CoreCalculator, func() *CalculationState) {
				fc := &FFTBasedCalculator{}
				return fc, fc.cachedState.Load
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetStatePoolForTest(t)
			calc, loadCached := tc.newCalc()

			r1, err := calc.CalculateCore(ctx, noop, 1_500_000, opts)
			if err != nil {
				t.Fatalf("CalculateCore #1 error: %v", err)
			}
			s := loadCached()
			if s == nil {
				t.Fatal("state not cached after first call")
			}
			if s.arena == nil {
				t.Fatal("arena not pinned with the cached state after first call")
			}
			if s.bump == nil {
				t.Fatal("bump scratch not pinned with the cached state after an FFT calculation")
			}
			arena1 := s.arena
			b1 := s.bump

			r2, err := calc.CalculateCore(ctx, noop, 1_500_000, opts)
			if err != nil {
				t.Fatalf("CalculateCore #2 error: %v", err)
			}
			s2 := loadCached()
			if s2 == nil || s2.arena != arena1 {
				t.Error("arena was reallocated instead of reused across cached calls")
			}
			if s2 == nil || s2.bump != b1 {
				t.Error("bump scratch was reacquired instead of reused across cached calls")
			}
			if r1.Cmp(r2) != 0 {
				t.Error("results differ across cached calls")
			}
		})
	}
}

// TestStateBump_ReleasedOnOverLimit: an overLimit state is dropped, and its
// bump scratch must go back to the bigfft pool instead of dying with it.
func TestStateBump_ReleasedOnOverLimit(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}

	s := fd.acquireStateForN(2_000_000)
	s.bump = bigfft.AcquireBumpAllocator(64)
	s.FK.SetBit(s.FK, MaxPooledBitLen+1, 1)
	fd.releaseState(s)
	if s.bump != nil {
		t.Error("bump scratch must be released (nil) when the state is dropped overLimit")
	}
	if fd.cachedState.Load() != nil {
		t.Error("overLimit state must not be cached")
	}
}

// TestStateBump_FollowsArenaDrop: the anti-bloat drop of a huge arena must
// also release the companion bump scratch (retention policy coherence).
func TestStateBump_FollowsArenaDrop(t *testing.T) {
	t.Parallel()
	s := &CalculationState{FK: new(big.Int), FK1: new(big.Int), T1: new(big.Int), T2: new(big.Int), T3: new(big.Int)}
	prepareStateForN(s, 2_000_000)
	if s.arena == nil {
		t.Fatal("expected an arena")
	}
	s.arenaCapWords = maxArenaPoolWords + 1 // force the anti-bloat drop branch
	s.bump = bigfft.AcquireBumpAllocator(64)
	// No-op sink: the drop logic under test lives in finalizeStateReleaseTo.
	// ReleaseState would publish s into the shared statePool, and the reads
	// below would race with a concurrent AcquireStateForN from parallel tests.
	finalizeStateReleaseTo(s, func(*CalculationState) {})
	if s.arena != nil {
		t.Error("oversized arena must be dropped")
	}
	if s.bump != nil {
		t.Error("bump scratch must follow the arena's anti-bloat drop")
	}
}

// TestCalculatorStateCache_ConcurrentCalls exercises the Swap/CompareAndSwap
// ownership protocol under concurrency on a single instance. Full -race
// validation is delegated to WSL/Linux (no CGO on this host).
func TestCalculatorStateCache_ConcurrentCalls(t *testing.T) {
	t.Parallel()
	fd := &FastDoublingCalculator{}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				s := fd.acquireStateForN(200_000)
				_ = fd.releaseStateWithResult(s, big.NewInt(int64(j)))
			}
		}()
	}
	wg.Wait()
}

// TestFFTBasedStateCache_SequentialResultsIndependent verifies that
// FFTBasedCalculator preserves deep-copy isolation out of its cached arena
// across consecutive calls of shrinking n (PERF-07, ANOM-11).
func TestFFTBasedStateCache_SequentialResultsIndependent(t *testing.T) {
	t.Parallel()
	fc := &FFTBasedCalculator{}
	ctx := context.Background()
	noop := func(float64) {}
	opts := Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold}

	r1, err := fc.CalculateCore(ctx, noop, 100_000, opts)
	if err != nil {
		t.Fatalf("CalculateCore(100k) error: %v", err)
	}
	snapshot := new(big.Int).Set(r1)

	// Reuse the same arena on a smaller n; r1 must remain untouched.
	if _, err = fc.CalculateCore(ctx, noop, 80_000, opts); err != nil {
		t.Fatalf("CalculateCore(80k) error: %v", err)
	}
	if r1.Cmp(snapshot) != 0 {
		t.Error("FFTBasedCalculator result mutated by a subsequent call reusing the cached arena")
	}

	r3, err := fc.CalculateCore(ctx, noop, 100_000, opts)
	if err != nil {
		t.Fatalf("CalculateCore(100k) #2 error: %v", err)
	}
	if r3.Cmp(snapshot) != 0 {
		t.Error("FFTBasedCalculator same-n results differ across cached calls")
	}
}

// TestFFTBased_ParallelConsistency verifies that FFTBasedCalculator produces
// identical results with parallelism enabled and disabled, and matches
// FastDoublingCalculator under concurrent execution (PERF-07, ANOM-11).
func TestFFTBased_ParallelConsistency(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	noop := func(float64) {}

	const n = 100_000
	fd := &FastDoublingCalculator{}
	want, err := fd.CalculateCore(ctx, noop, n, Options{ParallelThreshold: DefaultParallelThreshold})
	if err != nil {
		t.Fatalf("FastDoubling CalculateCore(%d) error: %v", n, err)
	}

	fc := &FFTBasedCalculator{}
	seqRes, err := fc.CalculateCore(ctx, noop, n, Options{ParallelThreshold: -1})
	if err != nil {
		t.Fatalf("FFTBased sequential CalculateCore(%d) error: %v", n, err)
	}
	if seqRes.Cmp(want) != 0 {
		t.Fatal("FFTBased sequential result disagrees with FastDoubling")
	}

	parRes, err := fc.CalculateCore(ctx, noop, n, Options{ParallelThreshold: DefaultParallelThreshold})
	if err != nil {
		t.Fatalf("FFTBased parallel CalculateCore(%d) error: %v", n, err)
	}
	if parRes.Cmp(want) != 0 {
		t.Fatal("FFTBased parallel result disagrees with FastDoubling")
	}

	// Concurrent calls on a single FFTBasedCalculator exercise the stateCache
	// Swap/CompareAndSwap fallback to statePool alongside parallel FFT steps.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, calcErr := fc.CalculateCore(ctx, noop, n, Options{ParallelThreshold: DefaultParallelThreshold})
			if calcErr != nil {
				errs <- calcErr
				return
			}
			if got.Cmp(want) != 0 {
				errs <- &mismatchErr{N: n}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
}
