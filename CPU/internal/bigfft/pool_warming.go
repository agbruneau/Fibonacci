// Pool pre-warming for adaptive buffer pre-allocation based on calculation size.
//
// Pool warming pre-populates sync.Pool instances with appropriately-sized buffers
// before a Fibonacci calculation begins, so that the first few pool acquisitions
// return pre-allocated buffers instead of triggering fresh heap allocations.
//
// When it is beneficial:
//
//   - Large FFT calculations (n >= 100,000) where multiple large buffers are
//     needed early in the computation. Pre-warming avoids allocation spikes
//     during the latency-sensitive initial iterations and reduces GC pressure
//     from many simultaneous large allocations.
//
// When it is NOT beneficial:
//
//   - Small calculations (n < ~10,000) where buffers are tiny and allocation
//     cost is negligible. The overhead of estimating sizes and pre-filling pools
//     can exceed the savings.
//   - Short-lived processes that exit before the pools would be reused, since
//     the pre-allocated buffers are never reclaimed through recycling.
//
// See BenchmarkPoolWithWarming and BenchmarkPoolWithoutWarming in
// pool_warming_bench_test.go for empirical validation on your hardware.

package bigfft

import (
	"math/big"
	"sync"
	"sync/atomic"
)

// ─────────────────────────────────────────────────────────────────────────────
// Pool Pre-warming
// ─────────────────────────────────────────────────────────────────────────────

// poolWarmBufferCount returns the adaptive number of buffers to pre-allocate
// per pool size class for a given Fibonacci index n.
func poolWarmBufferCount(n uint64) int {
	switch {
	case n >= 10_000_000:
		return 6
	case n >= 1_000_000:
		return 5
	case n >= 100_000:
		return 4
	default:
		return 2
	}
}

// warmPoolDelta returns how many buffers to pre-allocate in bucket newIdx given
// that prevIdx was previously warmed with prevBufs buffers (prevIdx < 0 means
// no prior warming).
func warmPoolDelta(prevIdx, newIdx, prevBufs, newBufs int) int {
	if newIdx < 0 {
		return 0
	}
	if newIdx != prevIdx {
		return newBufs
	}
	if newBufs > prevBufs {
		return newBufs - prevBufs
	}
	return 0
}

// preWarmPoolsDelta populates the pool buckets needed for F(n). When hasPrev is
// true, buckets already warmed for prevN are skipped unless the required bucket
// changed or the adaptive buffer count increased (PERF-02, ANOM-05).
func preWarmPoolsDelta(prevN, n uint64, hasPrev bool) {
	est := EstimateMemoryNeeds(n)
	newBufs := poolWarmBufferCount(n)

	prevWordIdx, prevFermatIdx, prevNatIdx, prevFermatSliceIdx := -1, -1, -1, -1
	prevBufs := 0
	if hasPrev {
		prevEst := EstimateMemoryNeeds(prevN)
		prevBufs = poolWarmBufferCount(prevN)
		prevWordIdx = getWordSlicePoolIndex(prevEst.MaxWordSliceSize)
		prevFermatIdx = getFermatPoolIndex(prevEst.MaxFermatSize)
		prevNatIdx = getNatSlicePoolIndex(prevEst.MaxNatSliceSize)
		prevFermatSliceIdx = getFermatSlicePoolIndex(prevEst.MaxFermatSliceSize)
	}

	// Pre-warm standard word slice pools only (<= 16M words). Large-word
	// buffers (> 16M words) are recycled on demand by largeWordPools and are
	// deliberately never pre-warmed here to avoid speculative multi-GiB
	// pre-allocation (PERF-16).
	wordIdx := getWordSlicePoolIndex(est.MaxWordSliceSize)
	if count := warmPoolDelta(prevWordIdx, wordIdx, prevBufs, newBufs); count > 0 {
		for i := 0; i < count; i++ {
			buf := make([]big.Word, wordSliceSizes[wordIdx])
			wordSlicePools[wordIdx].Put(&buf)
		}
	}

	// Pre-warm fermat pools
	fermatIdx := getFermatPoolIndex(est.MaxFermatSize)
	if count := warmPoolDelta(prevFermatIdx, fermatIdx, prevBufs, newBufs); count > 0 {
		for i := 0; i < count; i++ {
			buf := make(fermat, fermatSizes[fermatIdx])
			fermatPools[fermatIdx].Put(&buf)
		}
	}

	// Pre-warm nat slice pools
	natIdx := getNatSlicePoolIndex(est.MaxNatSliceSize)
	if count := warmPoolDelta(prevNatIdx, natIdx, prevBufs, newBufs); count > 0 {
		for i := 0; i < count; i++ {
			buf := make([]nat, natSliceSizes[natIdx])
			natSlicePools[natIdx].Put(&buf)
		}
	}

	// Pre-warm fermat slice pools
	fermatSliceIdx := getFermatSlicePoolIndex(est.MaxFermatSliceSize)
	if count := warmPoolDelta(prevFermatSliceIdx, fermatSliceIdx, prevBufs, newBufs); count > 0 {
		for i := 0; i < count; i++ {
			buf := make([]fermat, fermatSliceSizes[fermatSliceIdx])
			fermatSlicePools[fermatSliceIdx].Put(&buf)
		}
	}
}

// PreWarmPools pre-allocates buffers in the pools based on estimated memory
// needs for calculating F(n). This reduces allocation overhead during the
// calculation by ensuring pools have ready-to-use buffers.
//
// The function estimates the required buffer sizes and pre-allocates an
// adaptive number of buffers in each relevant pool size class based on n:
//   - N < 100,000: 2 buffers (minimal overhead)
//   - 100,000 ≤ N < 1,000,000: 4 buffers
//   - 1,000,000 ≤ N < 10,000,000: 5 buffers
//   - N ≥ 10,000,000: 6 buffers (maximum for large calculations)
//
// This adaptive approach provides better performance for large calculations
// by reducing allocations during the computation.
//
// Parameters:
//   - n: The Fibonacci index to calculate (used for estimation).
func PreWarmPools(n uint64) {
	preWarmPoolsDelta(0, n, false)
}

// poolWarmMu serializes pool pre-warming so concurrent callers (such as
// --algo all launching multiple calculators at once) wait until warming
// finishes rather than returning early and observing a cold heap when sizing
// GOMEMLIMIT (PERF-02, ANOM-01).
//
// warmedMaxN records the highest Fibonacci index whose pool classes have been
// warmed. It is updated only under poolWarmMu after warming completes, so the
// lock-free fast path never observes a half-warmed state and larger subsequent
// calculations extend the warmed pools monotonically (PERF-02, ANOM-05).
var (
	poolWarmMu sync.Mutex
	warmedMaxN atomic.Uint64
)

// EnsurePoolsWarmed ensures that pools are pre-warmed for calculations up to
// maxN. Concurrent callers block until in-progress warming completes, and a
// later call with a larger maxN monotonically warms any newly required pool
// size classes or additional buffer counts (PERF-02, ANOM-01, ANOM-05).
//
// Parameters:
//   - maxN: The maximum Fibonacci index expected (used for estimation).
func EnsurePoolsWarmed(maxN uint64) {
	if maxN == 0 || warmedMaxN.Load() >= maxN {
		return
	}

	poolWarmMu.Lock()
	defer poolWarmMu.Unlock()

	prev := warmedMaxN.Load()
	if prev >= maxN {
		return
	}
	preWarmPoolsDelta(prev, maxN, prev > 0)
	warmedMaxN.Store(maxN)
}
