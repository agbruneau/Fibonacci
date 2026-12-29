package fibonacci

import (
	"context"
	"math"
	"math/big"
	"math/bits"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// maxArenaPoolWords caps the size of a CalculationArena retained in the pool
// via a CalculationState. Above this threshold the arena is dropped to GC
// rather than being kept indefinitely, so a single huge call (e.g. F(50M+))
// does not pin ~400 MB of backing memory in the pool forever.
const maxArenaPoolWords = 50_000_000

// maxCachedArenaWords caps the size of a CalculationArena retained in the
// per-calculator cache slot (stateCache.cachedState, embedded by
// FastDoublingCalculator and FFTBasedCalculator). The slot is GC-immune,
// unlike statePool: whenever GC runs between calls (e.g. under GCModeAggressive
// or normal runtime collections), sync.Pool entries are demoted and cleared, so
// repeated calls paid a full arena reallocation each time (~46 % of all
// allocations at F(10M) — CHANGELOG.md, entry `fa13bfd` of 2026-06-10). Because
// the slot pins its arena until the next call (or the calculator is dropped),
// the cap is deliberately much tighter than maxArenaPoolWords: 4M words = 32 MB
// on a 64-bit word. With the ~2.66*wordsNeeded interior arena sizing
// (memory.ArenaSizingForN), that covers n up to ≈ 138M while keeping the bump
// scratch retention bounded by the same cap (PERF-02, ANOM-04). Larger arenas
// keep the historical pool-only behavior.
const maxCachedArenaWords = 4_000_000

// FastDoublingCalculator provides a high-performance implementation of the "Fast
// Doubling" algorithm for calculating Fibonacci numbers.
// This method is highly efficient, making it one of the fastest known algorithms
// for this purpose.
//
// Formula Derivation:
// The algorithm's identities can be derived from the matrix exponentiation form:
//
//	[ F(n+1) F(n)   ] = [ 1 1 ]^n
//	[ F(n)   F(n-1) ]   [ 1 0 ]
//
// By squaring the matrix for F(k), we get the matrix for F(2k):
//
//	[ F(k+1) F(k) ]^2 = [ F(k+1)²+F(k)²     F(k+1)F(k)+F(k)F(k-1) ]
//	[ F(k)   F(k-1) ]  [ F(k)F(k+1)+F(k-1)F(k) F(k)²+F(k-1)²     ]
//
// This simplifies to the matrix for F(2k):
//
//	[ F(2k+1) F(2k)   ]
//	[ F(2k)   F(2k-1) ]
//
// From this, we extract the two core identities:
//
//	F(2k)   = F(k) * (F(k+1) + F(k-1)) = F(k) * (F(k+1) + (F(k+1) - F(k)))
//	        = F(k) * [2*F(k+1) - F(k)]
//	F(2k+1) = F(k+1)² + F(k)²
//
// Algorithmic Complexity:
// The loop runs bits.Len64(n) doubling steps — O(log n) arithmetic operations
// via Takahashi's 2-squaring recurrence (2 squarings per interior bit and 1
// product on the final bit). The bit cost is not O(log n * M(n)):
// F(n) has about 0.694*n bits and the operands double at every step, so for any
// M with M(x)/x non-decreasing the steps form a geometric series and the total
// is Θ(M(n)), at most 3*M(0.694*n). With the routines this package uses:
//   - math/big: schoolbook, then Karatsuba above 40 words — M(n) = Θ(n^log2(3)),
//     n^1.585.
//   - internal/bigfft: Schönhage–Strassen FFT over Fermat rings with
//     recursive negacyclic FFT for pointwise products above 704 words
//     (whose inner transform length scales dynamically past 2^16), yielding
//     O(n log n log log n) asymptotic multiplication (PERF-16).
//
// Derivations and the two-squarings-per-bit alternative (GMP, Takahashi 2000):
// docs/algorithms/FAST_DOUBLING.md § Complexity Analysis and
// docs/algorithms/FFT.md § Complexity Analysis; sources in docs/REFERENCES.md.
//
// Optimization Details:
// To achieve maximum performance, this implementation incorporates several
// advanced optimizations:
//   - State Pooling: By using a sync.Pool, the calculator reuses
//     CalculationState objects, which reduces memory allocation and garbage
//     collector overhead during the main loop. It does not remove allocation:
//     ~80 allocs/op remain at F(1M) (BenchmarkFibonacci/FastDoubling/1M).
//   - Multi-core Parallelism: For very large numbers (exceeding a configurable
//     `threshold`), the algorithm parallelizes the multiplications in each
//     doubling step. The threshold defaults to 16,384 bits (PERF-05); see
//     constants.go.
//   - Adaptive Multiplication: To handle extremely large numbers efficiently,
//     the calculator dynamically switches to an FFT-based multiplication method
//     when the numbers exceed a specified `fftThreshold`, defaulting to
//     220,000 bits (ANOM-14). Calibration locates host-specific overrides.
type FastDoublingCalculator struct {
	stateCache
}

// stateCache holds a single-slot, GC-immune cache of the last released
// CalculationState (and its bound arena and FFT bump scratch). Embedded by
// both FastDoublingCalculator and FFTBasedCalculator so both doubling
// calculators share the same acquire/release/isolation lifecycle without
// duplicating code (PERF-07, ANOM-11).
//
// Why a per-calculator slot exists alongside statePool: whenever GC runs
// between calls (e.g. under GCModeAggressive or background runtime
// collections), sync.Pool entries are demoted and cleared, forcing repeated
// full arena reallocations. Swap(nil) hands exclusive ownership to one caller;
// concurrent calls on the same instance fall back to the shared statePool.
// See maxCachedArenaWords for the retention bound.
type stateCache struct {
	cachedState atomic.Pointer[CalculationState]
}

// Name returns the descriptive name of the algorithm.
// This name is displayed in the application's user interface, providing a clear
// and concise identification of the calculation method, including its key
// performance characteristics.
//
// Returns:
//   - string: The name of the algorithm.
func (fd *FastDoublingCalculator) Name() string {
	return "Fast Doubling"
}

// CalculateCore computes F(n) using the Fast Doubling algorithm.
//
// This function orchestrates the entire calculation process, which includes:
//   - Acquiring a calculationState from the object pool to avoid allocations.
//   - Using the DoublingFramework with adaptive strategy for the core loop.
//   - Applying parallelization optimizations when beneficial.
//   - Reporting progress to the caller.
//   - Returning the final result, F(n).
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number.
//   - error: An error if one occurred (e.g., context cancellation).
func (fd *FastDoublingCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error) {
	// acquireStateForN reuses (or grows) the state's bound arena and pre-sizes
	// all big.Int slots from it — preferring the calculator's GC-immune cache
	// slot over the shared pool. The arena is owned by the state, so the
	// invariant "no big.Int alias outlives its backing arena" is enforced
	// at Release time — see releaseStateWithResult.
	s := fd.acquireStateForN(n)

	// Normalize options to ensure consistent default threshold handling
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0

	framework := NewDoublingFramework(&AdaptiveStrategy{})

	// Execute the doubling loop with parallelization support.
	// On error we must release without preserving a result; on success we
	// hand off to releaseStateWithResult, which transfers a detached heap
	// final result zero-copy or deep-copies an arena-aliased result out
	// before returning the state (and arena) to the cache/pool (PERF-02).
	raw, err := framework.ExecuteDoublingLoop(ctx, reporter, n, normalizedOpts, s, useParallel)
	if err != nil {
		fd.releaseState(s)
		return nil, err
	}
	return fd.releaseStateWithResult(s, raw), nil
}

func (fd *FastDoublingCalculator) calculateSequenceCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error) {
	s := fd.acquireStateForN(n)
	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0
	framework := NewDoublingFramework(&AdaptiveStrategy{})

	seqRes, err := framework.ExecuteDoublingLoopSequence(ctx, reporter, n, normalizedOpts, s, useParallel)
	if err != nil {
		fd.releaseState(s)
		return SequenceResult{}, err
	}
	return fd.releaseStateWithSequenceResult(s, seqRes), nil
}

func (sc *stateCache) releaseStateWithSequenceResult(s *CalculationState, src SequenceResult) SequenceResult {
	if s == nil {
		return src
	}
	out := SequenceResult{
		Fib:   extractDetachedOrCopy(s, src.Fib),
		Lucas: extractDetachedOrCopy(s, src.Lucas),
	}
	finalizeStateReleaseTo(s, sc.cacheOrPool)
	return out
}

// shouldParallelizeMultiplicationCached determines whether the multiplication
// operations should be parallelized based on the operand sizes and
// configuration options.
//
// This function encapsulates the complex decision logic for parallelization:
//   - It checks if the operands are large enough to benefit from parallelism.
//   - It considers FFT threshold to avoid contention when FFT is in use,
//     as FFT implementations often saturate CPU cores.
//   - For FFT-sized operands, outer parallelism is only enabled inside
//     (ParallelFFTThreshold, ParallelFFTMaxBits] (1M..4M bits) to overlap
//     transforms without duplicating multi-GiB buffers above 4M bits.
//
// It accepts pre-computed BitLen() values (rather than a *CalculationState)
// so the caller can read FK/FK1 bit lengths once per doubling step instead of
// once per predicate. The saving is a handful of big.Int header reads per
// iteration; the repo carries no benchmark isolating it, so no figure is
// claimed.
//
// Parameters:
//   - opts: Configuration options including thresholds.
//   - fkBitLen: Pre-computed bit length of FK.
//   - fk1BitLen: Pre-computed bit length of FK1.
//
// Returns:
//   - bool: true if multiplication should be parallelized, false otherwise.
func shouldParallelizeMultiplicationCached(opts Options, fkBitLen, fk1BitLen int) bool {
	// Determine the maximum bit length of the main operands
	maxBitLen := fk1BitLen
	if fkBitLen > maxBitLen {
		maxBitLen = fkBitLen
	}

	// Disable parallel multiplication if FFT is likely to be used,
	// as FFT implementations (like bigfft) often saturate CPU cores,
	// and running them in parallel causes contention.
	//
	// We use maxBitLen here because the squaring operations (f_k * f_k and
	// f_k1 * f_k1) trigger FFT when a single operand exceeds the threshold
	// (since both sides of the multiplication are the same value).
	// Therefore, if ANY operand exceeds the FFT threshold, at least one
	// multiplication will use FFT and cause CPU saturation.
	//
	// We only re-enable outer parallelism in the measured window
	// (ParallelFFTThreshold, ParallelFFTMaxBits] (1M..4M bits), where L3-fit
	// operands benefit from overlapping two transforms before single-transform
	// depth-5 FFT saturates all cores above 4M bits (see constants.go).
	// Note: opts should already be normalized, but we check for safety
	if opts.FFTThreshold > 0 && maxBitLen > opts.FFTThreshold {
		return maxBitLen > ParallelFFTThreshold && maxBitLen <= ParallelFFTMaxBits
	}

	// Use normalized threshold (should already be normalized, but ensure
	// consistency). Named parallelThreshold, not threshold: the latter shadows
	// the imported package of the same name (gocritic importShadow).
	parallelThreshold := opts.ParallelThreshold
	if parallelThreshold == 0 {
		parallelThreshold = DefaultParallelThreshold
	}
	return maxBitLen > parallelThreshold
}

// CalculationState aggregates temporary variables for the "Fast Doubling"
// algorithm, allowing efficient management via an object pool.
// Uses 5 big.Int: FK (F(k)), FK1 (F(k+1)), and T1-T3 for intermediate
// multiplication results.
//
// P1-04: the state owns its CalculationArena. By tying the two pools together
// we make the invariant "no pooled big.Int header may alias an arena buffer
// reused by a different state" trivially enforceable: the arena is acquired
// and released atomically with the state, and Release detaches every aliased
// slot before resetting the arena.
type CalculationState struct {
	FK, FK1, T1, T2, T3 *big.Int
	arena               *memory.CalculationArena
	arenaCapWords       int // cached len(arena.buf) to avoid a method call on hot paths

	// bump is the FFT forward-transform scratch allocator, acquired once per
	// calculation at final-operand size (F-012) and only Reset between
	// doubling steps. Like the arena it is part of the state's pooled
	// identity: it travels with the state through the pool and the
	// per-calculator cache slot, follows the arena's anti-bloat drop, and is
	// released when the state is dropped (overLimit). It must never be
	// shared with the goroutines of executeParallel2 (mono-goroutine
	// forward phase only — see executeTakahashiStepFFT).
	bump *bigfft.BumpAllocator
	// fftBumpCapWords is the bump capacity needed by the calculation's FINAL
	// doubling step (set by prepareStateForN), so the first FFT step acquires
	// the allocator once at full size instead of growing it on every step.
	fftBumpCapWords int
	// targetN records the calculation's target Fibonacci index n so
	// executeTakahashiStepFFT can lazily warm bigfft's
	// sync.Pools once for the final step's peak operand size (n/2 + 2) upon
	// first FFT entry (PERF-07, PERF-11, ANOM-05).
	targetN uint64
	// detachedResult and detachedLucas point to heap-allocated final-step
	// *big.Int values whose backing slices do not alias s.arena, enabling
	// zero-copy handoff in releaseStateWithResult / releaseStateWithSequenceResult
	// without violating P1-04 arena isolation (PERF-02).
	detachedResult *big.Int
	detachedLucas  *big.Int
	// fftWarmed records whether bigfft's sync.Pools have already been warmed
	// for targetN during this calculation (PERF-11).
	fftWarmed bool
	// nttEntered tracks whether this calculation has already purged Fermat
	// bump/large-word pools upon entering the 3-prime 64-bit NTT regime.
	nttEntered bool
}

// Reset prepares the state for a new calculation.
// It initializes FK to 0 and FK1 to 1, which are the base values for the
// Fast Doubling algorithm.
//
// Note: Reset deliberately does NOT touch arena/arenaCapWords. The arena is
// part of the state's pooled identity (lifecycle managed by AcquireStateForN
// and ReleaseStateWithResult/ReleaseState), not per-call scratch.
func (s *CalculationState) Reset() {
	s.FK.SetInt64(0)
	s.FK1.SetInt64(1)
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false
	// T1..T3 are temporaries used as scratch space, so we don't need to clear them.
}

var statePool = sync.Pool{
	New: func() any {
		return &CalculationState{
			FK:  new(big.Int),
			FK1: new(big.Int),
			T1:  new(big.Int),
			T2:  new(big.Int),
			T3:  new(big.Int),
		}
	},
}

// noopRelease is a zero-allocation release hook returned when
// reserveLargeWordCapForN does not install a large-word pool hint.
var noopRelease = func() {}

// reserveLargeWordCapForN installs a scoped 64-bit bigfft large-word capacity
// hint sized for F(n)'s final FFT transform so multi-GiB doubling steps
// (F(1B)..F(10B)) reuse the same 3-4 demand-paged buffers across steps instead
// of allocating throwaway slices per step (PERF-01, PERF-02).
//
// Returns noopRelease on 32-bit targets, small n, or when the final transform
// fits in standard pools (<= 16M words, i.e. n <= ~600M).
func reserveLargeWordCapForN(n uint64) func() {
	if bits.UintSize < 64 || n <= 1000 {
		return noopRelease
	}
	wordsNeeded, _, _ := acquireSizingForN(n)
	if wordsNeeded <= 0 || wordsNeeded > math.MaxInt-2*FFTSafetyMarginWords {
		return noopRelease
	}
	targetWords := wordsNeeded + 2*FFTSafetyMarginWords
	if nttThresh := bigfft.NTTThresholdWords(); nttThresh > 0 && targetWords > nttThresh {
		targetWords = nttThresh
	}
	k, m := bigfft.GetFFTParams(targetWords)
	nWords := bigfft.ValueSize(k, m, 2)
	if k >= bits.UintSize-1 || nWords < 0 {
		return noopRelease
	}
	K := 1 << k
	if nWords+1 > math.MaxInt/K {
		return noopRelease
	}
	wordCount := K * (nWords + 1)
	if bumpCap := bigfft.EstimateTransformBumpCapacity(targetWords); bumpCap > wordCount {
		wordCount = bumpCap
	}
	return bigfft.ReserveLargeWordCap(wordCount)
}

// acquireSizingForN delegates to memory.ArenaSizingForN so memory/arena.go and
// fibonacci/fastdoubling.go share one single word-size-portable sizing formula
// (ANOM-01, PERF-02).
func acquireSizingForN(n uint64) (wordsNeeded, slotWords, totalWords int) {
	return memory.ArenaSizingForN(n)
}

// AcquireStateForN gets a state from the pool, resets it, and pre-sizes its
// big.Int slots from the state's bound CalculationArena. For n > 1000 the
// arena is reused if it is large enough; otherwise a fresh arena is allocated.
// For n <= 1000 no pre-sizing is performed and any existing arena is reset.
//
// The returned state must be released via ReleaseStateWithResult on success
// (which hands off a detached final result zero-copy, or deep-copies an
// arena-aliased result) or ReleaseState on the error path.
func AcquireStateForN(n uint64) *CalculationState {
	s := statePool.Get().(*CalculationState)
	s.Reset()
	prepareStateForN(s, n)
	return s
}

// prepareStateForN pre-sizes the (already Reset) state's big.Int slots from
// its bound arena for F(n), reusing the arena when large enough and
// allocating a fresh one otherwise. Shared by AcquireStateForN (pool path)
// and stateCache.acquireStateForN (per-calculator cache path).
func prepareStateForN(s *CalculationState, n uint64) {
	s.targetN = n
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false
	if n > 1000 {
		wordsNeeded, slotWords, totalWords := acquireSizingForN(n)

		if s.arena == nil || s.arenaCapWords < totalWords {
			s.arena = memory.NewCalculationArena(n)
			s.arenaCapWords = s.arena.CapacityWords()
		} else {
			s.arena.Reset()
		}

		// Distribute the interior-sized arena evenly across all 5 slots
		// (wordsNeeded/2 + wordsNeeded/32 + 512 words per slot, ~2.66*wordsNeeded
		// total). Interior Takahashi steps stay <= ~0.52*wordsNeeded including
		// (*Poly).IntTo padding, while the final full-size F(n) step writes
		// directly into a detached heap *big.Int for zero-copy handoff (PERF-02).
		s.arena.PreSizeFromArena(s.FK, slotWords)
		s.arena.PreSizeFromArena(s.FK1, slotWords)
		// SetInt64 must come AFTER PreSizeFromArena: PreSizeFromArena calls
		// big.Int.SetBits with a length-0 slice (zeroing the value), so we
		// re-establish FK=0, FK1=1 after the arena hand-off.
		s.FK.SetInt64(0)
		s.FK1.SetInt64(1)
		s.arena.PreSizeFromArena(s.T1, slotWords)
		s.arena.PreSizeFromArena(s.T2, slotWords)
		s.arena.PreSizeFromArena(s.T3, slotWords)
		// Target capacity for the FFT bump scratch at the FINAL Fermat step,
		// capped at NTTThresholdWords so giant calculations (50B/100B) do not
		// pre-allocate multi-GiB Fermat scratch past the NTT crossover.
		bumpTarget := wordsNeeded + FFTSafetyMarginWords
		if nttThresh := bigfft.NTTThresholdWords(); nttThresh > 0 && bumpTarget > nttThresh {
			bumpTarget = nttThresh
		}
		s.fftBumpCapWords = bigfft.EstimateTransformBumpCapacity(bumpTarget)
	} else {
		if s.arena != nil {
			// Even on the small-N path we reset the arena so any previous
			// large-N tenancy is cleared before potential reuse.
			s.arena.Reset()
		}
		s.fftBumpCapWords = 0
	}
}

// acquireStateForN prefers the calculator's cached state (whose arena then
// survives across calls) and falls back to the shared pool path.
func (sc *stateCache) acquireStateForN(n uint64) *CalculationState {
	if s := sc.cachedState.Swap(nil); s != nil {
		s.Reset()
		prepareStateForN(s, n)
		return s
	}
	return AcquireStateForN(n)
}

// releaseState is the error-path release for states acquired through
// (*stateCache).acquireStateForN: same teardown contract as ReleaseState,
// but the state is offered to the calculator's cache slot before the shared
// pool.
func (sc *stateCache) releaseState(s *CalculationState) {
	if s == nil {
		return
	}
	finalizeStateReleaseTo(s, sc.cacheOrPool)
}

// extractDetachedOrCopy returns src directly without copying when src is the
// state's heap-allocated final result (guaranteed not to alias s.arena);
// otherwise it returns an independent deep copy of src (PERF-02).
func extractDetachedOrCopy(s *CalculationState, src *big.Int) *big.Int {
	if src == nil {
		return nil
	}
	if src == s.detachedResult || src == s.detachedLucas {
		return src
	}
	return new(big.Int).Set(src)
}

// releaseStateWithResult is the success-path counterpart of
// ReleaseStateWithResult for states acquired through
// (*stateCache).acquireStateForN. Detached final results are handed off
// zero-copy; arena-aliased results are deep-copied out before teardown (PERF-02).
func (sc *stateCache) releaseStateWithResult(s *CalculationState, src *big.Int) *big.Int {
	if s == nil {
		return src
	}
	result := extractDetachedOrCopy(s, src)
	finalizeStateReleaseTo(s, sc.cacheOrPool)
	return result
}

// cacheOrPool is the sink used by the calculator-level releases: a finalized
// state whose arena and bump scratch are both within maxCachedArenaWords goes
// to the per-calculator slot (CompareAndSwap keeps at most one cached state per
// instance under concurrency); everything else goes back to the shared pool.
// States dropped by finalizeStateReleaseTo (overLimit) never reach this sink
// (ANOM-04).
func (sc *stateCache) cacheOrPool(s *CalculationState) {
	bumpOversized := s.bump != nil && s.bump.Cap() > maxCachedArenaWords
	if s.arena != nil && s.arenaCapWords <= maxCachedArenaWords && !bumpOversized && sc.cachedState.CompareAndSwap(nil, s) {
		return
	}
	statePool.Put(s)
}

// clearStateAliases re-points every big.Int slot in s to a fresh, empty
// big.Int. This is the critical step before returning the state to the pool:
// it severs every alias from a slot's Bits() into the arena's backing buffer,
// so a subsequent acquisition can safely Reset() and reuse the arena.
func clearStateAliases(s *CalculationState) {
	s.FK = new(big.Int)
	s.FK1 = new(big.Int)
	s.T1 = new(big.Int)
	s.T2 = new(big.Int)
	s.T3 = new(big.Int)
	s.detachedResult = nil
	s.detachedLucas = nil
	s.fftWarmed = false
	s.nttEntered = false
}

// releaseArenaBeforeGiantFinal drops CalculationArena, Fermat bump scratch, and
// large-word pools before launching the final NTT multiplication so multi-GiB
// interior buffers are reclaimed before the final transform allocates.
func (s *CalculationState) releaseArenaBeforeGiantFinal() {
	clearStateAliases(s)
	s.arena = nil
	s.arenaCapWords = 0
	bigfft.DiscardBumpAllocator(s.bump)
	s.bump = nil
	s.fftBumpCapWords = 0
	bigfft.PurgeLargeWordPools()
	// Two GC cycles (the second via debug.FreeOSMemory) clear both per-P
	// private slots and victim caches of Fermat sync.Pools and immediately
	// return the dropped CalculationArena pages to the OS.
	runtime.GC()
	debug.FreeOSMemory()
}

// ReleaseState puts a state back into the pool. This is the error-path
// release: it does not preserve any result. Aliases into the arena are
// detached before pool return, the arena is reset, and oversized arenas are
// dropped to GC.
//
// Parameters:
//   - s: The calculation state to return to the pool. Safe to call with nil.
func ReleaseState(s *CalculationState) {
	if s == nil {
		return
	}
	finalizeStateRelease(s)
}

// ReleaseStateWithResult is the success-path release. When src is the state's
// heap-allocated detached final result (s.detachedResult, guaranteed not to
// alias s.arena), it hands src off zero-copy; otherwise it deep-copies src
// out of the arena so the returned big.Int never aliases arena memory. It
// then detaches every state slot, resets the arena, applies anti-bloat, and
// returns the state to the pool (PERF-02).
//
// For any arena-aliased slot the deep copy remains mandatory (P1-04):
// without it, the next AcquireStateForN that reuses the arena would call
// arena.Reset() and silently overwrite the previous result's backing memory.
//
// Parameters:
//   - s: The calculation state to release. Safe to call with nil (src is
//     returned as-is in that case).
//   - src: The big.Int result (either s.detachedResult or an arena-aliased slot).
//
// Returns:
//   - *big.Int: An independent big.Int whose backing memory is not owned by
//     any pooled arena. Equal in value to src.
func ReleaseStateWithResult(s *CalculationState, src *big.Int) *big.Int {
	if s == nil {
		return src
	}

	// Hand off detached heap results zero-copy, or deep-copy arena-aliased
	// results before teardown resets the arena (PERF-02).
	result := extractDetachedOrCopy(s, src)

	finalizeStateRelease(s)
	return result
}

// finalizeStateRelease is the single shared teardown path used by both
// ReleaseState (error path) and ReleaseStateWithResult (success path). It
// guarantees by construction that:
//
//  1. clearStateAliases is ALWAYS invoked before any return — including the
//     overLimit branch where the state itself is dropped from the pool. This
//     prevents an arena buffer that has been detached from the pooled state
//     from continuing to be aliased by stale big.Int headers held elsewhere
//     (e.g., a future statePool.Get caller that inherits the dropped state's
//     replacement, or an arena that is reused on a different state after the
//     dropped state is GC'd).
//  2. The arena reset and over-limit drop are applied uniformly.
//
// The ordering is critical: checkLimit must be evaluated BEFORE
// clearStateAliases (otherwise every BitLen would be 0 and overLimit would
// never trigger), and clearStateAliases must run BEFORE statePool.Put so a
// concurrent acquirer never observes a state whose slots still alias the
// arena. Any future edit must preserve this ordering — see the unit test
// TestReleaseState_OverLimit_AliasesCleared for the regression guard.
//
// Precondition: s != nil. Callers handle the nil case before invocation.
func finalizeStateRelease(s *CalculationState) {
	finalizeStateReleaseTo(s, statePoolPut)
}

// statePoolPut is the default sink of finalizeStateReleaseTo.
func statePoolPut(s *CalculationState) { statePool.Put(s) }

// finalizeStateReleaseTo is finalizeStateRelease with a caller-chosen sink
// for the state once teardown completes. The ordering contract documented
// above is unchanged and applies to every sink: checkLimit is evaluated
// BEFORE clearStateAliases, clearStateAliases runs unconditionally BEFORE
// the sink, and an overLimit state is dropped without ever reaching the
// sink. The sink receives a state whose slots are fresh (no arena aliases)
// and whose arena, if retained, is already Reset.
func finalizeStateReleaseTo(s *CalculationState, put func(*CalculationState)) {
	// Evaluate overLimit FIRST while the original big.Int headers still
	// reflect the calculation's true bit-length.
	overLimit := checkLimit(s.FK) || checkLimit(s.FK1) ||
		checkLimit(s.T1) || checkLimit(s.T2) ||
		checkLimit(s.T3)

	// Detach every alias from the arena. This must happen on EVERY release
	// path (nominal or overLimit) so that no big.Int header survives pointing
	// into arena memory after this function returns.
	clearStateAliases(s)
	s.targetN = 0

	if s.bump != nil {
		s.bump.Reset()
		if s.bump.Cap() > maxArenaPoolWords {
			bigfft.ReleaseBumpAllocator(s.bump)
			s.bump = nil
			s.fftBumpCapWords = 0
		}
	}

	if s.arena != nil {
		s.arena.Reset()
		if s.arenaCapWords > maxArenaPoolWords {
			s.arena = nil
			s.arenaCapWords = 0
			// The FFT bump scratch follows the arena's anti-bloat policy:
			// dropping a huge arena while pinning its companion allocator
			// would defeat the retention bound.
			bigfft.ReleaseBumpAllocator(s.bump) // nil-safe
			s.bump = nil
			s.fftBumpCapWords = 0
		}
	}

	if overLimit {
		// Drop the state entirely, but only AFTER clearStateAliases has
		// run, so the dropped state cannot leak aliased slots through any
		// remaining reference. The bump scratch goes back to its pool
		// instead of dying with the dropped state.
		bigfft.ReleaseBumpAllocator(s.bump) // nil-safe
		s.bump = nil
		s.fftBumpCapWords = 0
		return
	}
	put(s)
}
