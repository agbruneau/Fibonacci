// This file provides a bump allocator for fast temporary allocations during FFT operations.

package bigfft

import (
	"math"
	"math/big"
	"math/bits"
	"sync"
)

// ─────────────────────────────────────────────────────────────────────────────
// Bump Allocator
// ─────────────────────────────────────────────────────────────────────────────

// BumpAllocator provides fast O(1) allocation from a pre-allocated buffer.
// It's designed for temporary allocations during FFT operations where many
// small allocations are needed and can all be released together at the end.
//
// Benefits over sync.Pool for temporary allocations:
//   - O(1) allocation (just pointer bump) vs mutex + map lookup
//   - Zero fragmentation (contiguous memory)
//   - Excellent cache locality
//   - Single release operation for all allocations
//
// Thread Safety: BumpAllocator is NOT thread-safe. Each goroutine should
// have its own instance. Use AcquireBumpAllocator/ReleaseBumpAllocator
// which manage per-goroutine instances via size-tiered sync.Pools.
type BumpAllocator struct {
	buffer       []big.Word
	largeBufPtr  *[]big.Word // non-nil when oversized buffer came from largeWordPools
	offset       int
	fermatSlices []*[]fermat // pooled *[]fermat headers released in Reset/restore/ReleaseBumpAllocator
	fallbacks    int         // heap fallbacks triggered when buffer capacity was exceeded
}

// bumpMark captures a checkpoint of a BumpAllocator so nested FFT phases can
// reclaim their own transient allocations on return without clobbering
// allocations made earlier by the caller (PERF-16).
type bumpMark struct {
	offset       int
	fermatSlices int
}

// bumpPoolTierCaps separates small recursive Fermat bump allocators (<= 64K
// words) from medium/large outer FFT bump allocators (<= 16M words = 128 MiB)
// and caps pooled retention at bumpMaxPooledWords so multi-GiB buffers (F(1B),
// F(10B)) are never pinned in the pool after ReleaseBumpAllocator (ANOM-15).
const bumpMaxPooledWords = 16777216

var bumpPoolTierCaps = [...]int{
	4096,               // Tier 0: small transforms
	65536,              // Tier 1: recursive negacyclic Fermat allocators (~35K words)
	1048576,            // Tier 2: F(1M)..F(10M)
	bumpMaxPooledWords, // Tier 3: F(100M) (128 MiB on 64-bit)
}

var bumpAllocatorPools [len(bumpPoolTierCaps)]sync.Pool

func init() {
	for i := range bumpAllocatorPools {
		bumpAllocatorPools[i].New = func() any {
			return &BumpAllocator{}
		}
	}
}

func getBumpPoolTier(capacity int) int {
	if capacity <= 0 {
		return 0
	}
	for i, limit := range bumpPoolTierCaps {
		if capacity <= limit {
			return i
		}
	}
	return -1
}

// bumpFermatSlicePools pools *[]fermat slice headers by exact power-of-two FFT
// length from 1<<3 (8) through 1<<18 (262144). Storing pointer types (*[]fermat)
// avoids interface-boxing allocations and satisfies staticcheck SA6002 without
// linter exclusions, while cutting GC scanObject traffic from per-transform
// make([]fermat, K) allocations (PERF-02, PERF-16, ANOM-10).
const (
	bumpFermatSliceMinShift = 3
	bumpFermatSliceMaxShift = 18
	bumpFermatSliceBuckets  = bumpFermatSliceMaxShift - bumpFermatSliceMinShift + 1
)

var bumpFermatSlicePools [bumpFermatSliceBuckets]sync.Pool

func init() {
	for i := range bumpFermatSlicePools {
		size := 1 << (i + bumpFermatSliceMinShift)
		bumpFermatSlicePools[i].New = func() any {
			s := make([]fermat, size)
			return &s
		}
	}
}

// getBumpFermatSlicePoolIndex maps a requested slice length to its power-of-two
// bucket in bumpFermatSlicePools, or -1 if it exceeds 1<<bumpFermatSliceMaxShift.
func getBumpFermatSlicePoolIndex(size int) int {
	if size <= 1<<bumpFermatSliceMinShift {
		return 0
	}
	if size > 1<<bumpFermatSliceMaxShift {
		return -1
	}
	return bits.Len(uint(size-1)) - bumpFermatSliceMinShift // #nosec G115 -- size > 8 by guard above
}

func acquireBumpFermatSlice(count int) (fp *[]fermat, slice []fermat) {
	idx := getBumpFermatSlicePoolIndex(count)
	if idx < 0 {
		return nil, make([]fermat, count)
	}
	fp = bumpFermatSlicePools[idx].Get().(*[]fermat)
	s := (*fp)[:count]
	*fp = s
	return fp, s
}

func releaseBumpFermatSlice(fp *[]fermat) {
	if fp == nil {
		return
	}
	s := *fp
	c := cap(s)
	s = s[:c]
	// Clear the full backing capacity before returning to the pool so idle
	// headers never pin backing arrays even when a shortened sub-slice is
	// released (PERF-02, ANOM-15).
	clear(s)
	idx := getBumpFermatSlicePoolIndex(c)
	if idx >= 0 && (1<<(idx+bumpFermatSliceMinShift)) == c {
		*fp = s
		bumpFermatSlicePools[idx].Put(fp)
	}
}

// releaseAllFermatSlices returns all tracked *[]fermat slice headers acquired
// during this bump session to bumpFermatSlicePools.
func (ba *BumpAllocator) releaseAllFermatSlices() {
	for i := len(ba.fermatSlices) - 1; i >= 0; i-- {
		releaseBumpFermatSlice(ba.fermatSlices[i])
		ba.fermatSlices[i] = nil
	}
	ba.fermatSlices = ba.fermatSlices[:0]
}

// save records the current bump offset and tracked fermat-slice stack depth so
// a matching restore reclaims only the allocations made inside this scope
// without disturbing earlier caller allocations (PERF-16).
func (ba *BumpAllocator) save() bumpMark {
	return bumpMark{
		offset:       ba.offset,
		fermatSlices: len(ba.fermatSlices),
	}
}

// restore rewinds ba back to mark and returns any *[]fermat headers acquired
// after mark to bumpFermatSlicePools (PERF-16).
func (ba *BumpAllocator) restore(m bumpMark) {
	for i := len(ba.fermatSlices) - 1; i >= m.fermatSlices; i-- {
		releaseBumpFermatSlice(ba.fermatSlices[i])
		ba.fermatSlices[i] = nil
	}
	ba.fermatSlices = ba.fermatSlices[:m.fermatSlices]
	ba.offset = m.offset
}

// AcquireBumpAllocator gets a bump allocator with at least the specified capacity.
// The allocator should be released with ReleaseBumpAllocator when done.
//
// Parameters:
//   - capacity: Minimum number of big.Word elements needed for all allocations.
//
// Returns:
//   - *BumpAllocator: A ready-to-use bump allocator.
func AcquireBumpAllocator(capacity int) *BumpAllocator {
	if capacity < 0 {
		capacity = 0
	}
	tier := getBumpPoolTier(capacity)
	if tier < 0 {
		// Oversized (> bumpMaxPooledWords): borrow from the 64-bit GC-reclaimable
		// large-word recycler (no-op direct make on 32-bit or > 512M words) and
		// never store the BumpAllocator in bumpAllocatorPools (PERF-16, ANOM-15).
		sp, buf := acquireWordSliceUnsafePtr(capacity)
		return &BumpAllocator{
			buffer:      buf,
			largeBufPtr: sp,
		}
	}

	ba := bumpAllocatorPools[tier].Get().(*BumpAllocator)

	// Grow buffer if needed, otherwise reuse existing.
	if cap(ba.buffer) < capacity {
		ba.buffer = make([]big.Word, capacity)
	} else {
		ba.buffer = ba.buffer[:capacity]
	}

	// Reset session state for new allocation session.
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0

	return ba
}

// ReleaseBumpAllocator returns a bump allocator to its size-tiered pool for
// reuse, or drops its backing buffer to GC when cap(ba.buffer) exceeds
// bumpMaxPooledWords (anti-bloat cap) (ANOM-15).
// Safe to call with nil.
func ReleaseBumpAllocator(ba *BumpAllocator) {
	if ba == nil {
		return
	}
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0

	if ba.largeBufPtr != nil {
		// Return oversized backing slice to the GC-reclaimable large-word pool
		// and drop references without pinning the BumpAllocator in
		// bumpAllocatorPools (PERF-16, ANOM-15).
		releaseWordSlicePtr(ba.largeBufPtr)
		ba.largeBufPtr = nil
		ba.buffer = nil
		return
	}

	tier := getBumpPoolTier(cap(ba.buffer))
	if tier < 0 {
		// Drop oversized backing buffer to GC rather than pinning multi-GiB
		// memory inside a sync.Pool across calculations (ANOM-15).
		ba.buffer = nil
		return
	}
	bumpAllocatorPools[tier].Put(ba)
}

// DiscardBumpAllocator releases tracked fermat-slice headers and drops ba's
// backing buffer directly to GC without returning largeBufPtr to largeWordPools
// or ba to bumpAllocatorPools. Used when transitioning out of Fermat FFT into
// the 3-prime 64-bit NTT regime so multi-GiB scratch is reclaimed immediately.
// Safe to call with nil.
func DiscardBumpAllocator(ba *BumpAllocator) {
	if ba == nil {
		return
	}
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0
	ba.largeBufPtr = nil
	ba.buffer = nil
}

// Alloc allocates n words from the bump allocator.
// Returns a zeroed slice of exactly n words (or nil if n <= 0).
//
// If the allocation would exceed the buffer capacity, falls back to
// a regular make() allocation. This ensures correctness even if the
// capacity estimate was too small.
func (ba *BumpAllocator) Alloc(n int) []big.Word {
	if n <= 0 {
		return nil
	}
	if n > len(ba.buffer)-ba.offset {
		// Fallback: capacity exceeded, allocate directly
		ba.fallbacks++
		return make([]big.Word, n)
	}

	// Three-index slice cap prevents math/big.alias() false positives when
	// two disjoint bump allocations (e.g. operand and scratch) share ba.buffer
	// (PERF-16).
	end := ba.offset + n
	slice := ba.buffer[ba.offset:end:end]
	ba.offset = end

	// Zero the slice for safety (Go 1.21+ built-in)
	clear(slice)

	return slice
}

// AllocUnsafe allocates n words from the bump allocator without clearing the
// returned slice (or nil if n <= 0). Callers must overwrite [0:written] and
// clear any unwritten tail [written:] before reading the slice. Skipping the
// upfront clear avoids redundant memclr passes in (*Poly).Transform where
// copied coefficient words immediately fill the prefix (PERF-02, ANOM-10).
//
// If the allocation would exceed the remaining buffer capacity, it falls back
// to a heap make([]big.Word, n) allocation.
func (ba *BumpAllocator) AllocUnsafe(n int) []big.Word {
	if n <= 0 {
		return nil
	}
	if n > len(ba.buffer)-ba.offset {
		// Fallback: capacity exceeded, allocate directly on the heap
		ba.fallbacks++
		return make([]big.Word, n)
	}

	// Three-index slice cap prevents math/big.alias() false positives between
	// disjoint bump allocations sharing ba.buffer (PERF-16).
	end := ba.offset + n
	slice := ba.buffer[ba.offset:end:end]
	ba.offset = end

	return slice
}

// allocFermat allocates a fermat number buffer of the given size.
// Fermat numbers need n+1 words (the extra word for overflow handling).
func (ba *BumpAllocator) allocFermat(n int) fermat {
	return fermat(ba.Alloc(n + 1))
}

// allocFermatUnsafe allocates an unzeroed fermat number buffer of size n+1.
func (ba *BumpAllocator) allocFermatUnsafe(n int) fermat {
	return fermat(ba.AllocUnsafe(n + 1))
}

// allocFermatTemp implements tempAllocator. It allocates a fermat buffer of
// size n+1 from the bump allocator. The cleanup function is a no-op since the
// bump allocator releases all memory at once via restore/Reset/Release.
func (ba *BumpAllocator) allocFermatTemp(n int) (buf fermat, cleanup func()) {
	return ba.allocFermat(n), noopCleanup
}

// bindFermatHeaders acquires a pooled []fermat header of length count, tracks
// it on ba for bulk release on restore/Reset/ReleaseBumpAllocator (avoiding any
// per-call closure allocation), and binds each entry to its (n+1)-word subslice
// of words (PERF-02, ANOM-10).
func (ba *BumpAllocator) bindFermatHeaders(words []big.Word, count, n int) []fermat {
	fp, fermats := acquireBumpFermatSlice(count)
	if fp != nil {
		ba.fermatSlices = append(ba.fermatSlices, fp)
	}
	stride := n + 1
	for i := 0; i < count; i++ {
		end := (i + 1) * stride
		fermats[i] = fermat(words[i*stride : end : end])
	}
	return fermats
}

// allocFermatSlice allocates count fermat numbers, each of size n+1.
// Satisfies the tempAllocator interface.
func (ba *BumpAllocator) allocFermatSlice(count, n int) (fermats []fermat, words []big.Word, cleanup func()) {
	wordCount := count * (n + 1)
	words = ba.Alloc(wordCount)
	fermats = ba.bindFermatHeaders(words, count, n)
	return fermats, words, noopCleanup
}

// allocFermatSliceUnsafe is the unzeroed counterpart of allocFermatSlice backed
// by AllocUnsafe. Callers must overwrite [0:written] and clear any unwritten
// tail before reading the returned slices (PERF-02, ANOM-10).
func (ba *BumpAllocator) allocFermatSliceUnsafe(count, n int) (fermats []fermat, words []big.Word, cleanup func()) {
	wordCount := count * (n + 1)
	words = ba.AllocUnsafe(wordCount)
	fermats = ba.bindFermatHeaders(words, count, n)
	return fermats, words, noopCleanup
}

// noopCleanup is a shared no-op cleanup closure used by BumpAllocator's
// tempAllocator methods and no-op reservation releases.
var noopCleanup = func() {}

// Remaining returns the number of words still available in the buffer.
func (ba *BumpAllocator) Remaining() int {
	return len(ba.buffer) - ba.offset
}

// Cap returns the underlying backing capacity (in words) of the allocator's
// buffer, unlike Remaining which reflects only the resliced session length.
// Safe to call with nil (returns 0).
func (ba *BumpAllocator) Cap() int {
	if ba == nil {
		return 0
	}
	return cap(ba.buffer)
}

// Used returns the number of words that have been allocated.
func (ba *BumpAllocator) Used() int {
	return ba.offset
}

// Reset resets the allocator to the beginning of the buffer and returns any
// tracked []fermat slice headers to their pool. All previous allocations become
// invalid. This is useful for reusing the same allocator for multiple phases.
func (ba *BumpAllocator) Reset() {
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0
}

// ─────────────────────────────────────────────────────────────────────────────
// Capacity Estimation
// ─────────────────────────────────────────────────────────────────────────────

// singlePhaseBumpCapForParams computes the exact peak word requirement for a
// single FFT phase (one forward transform: (K+2)*(nWords+1), or one sequential
// pointwise+inverse pass: max(2*nWords+3, 3*(nWords+1))) in int64 to prevent
// 32-bit overflow. Because (*Poly).transform, (*PolValues).invTransform, and
// pointwise passes reclaim their bump allocations via ba.save/ba.restore on
// return, peak capacity across any sequence of transforms, pointwise products,
// and inverse transforms equals this single-phase footprint — cutting bump RAM
// in half compared to the historical 2*K sizing (PERF-16).
func singlePhaseBumpCapForParams(k uint, m int) int64 {
	nWords := valueSize(k, m, 2)
	K := int64(1) << k
	n1 := int64(nWords) + 1
	transformCap := (K + 2) * n1
	// Also cover legacy 8*nWords + 3*(nWords+1) sequential pointwise+inverse
	// footprint (strictly smaller than (K+2)*(nWords+1) for all k >= 4, and
	// bounded for k = 3 where K = 8).
	pointwiseInvCap := 8*int64(nWords) + 3*n1
	return max(transformCap, pointwiseInvCap)
}

// EstimateTransformBumpCapacity returns the exact bump allocator capacity (in
// words) required for a single forward FFT transform or sequential
// pointwise+inverse pass for an operand product of wordLen words, covering both
// wordLen and wordLen+2 across FFT threshold boundaries (PERF-16).
//
// Intermediate products use int64 and saturate at math.MaxInt so 32-bit targets
// (GOARCH=386/arm) never wrap to a negative capacity.
func EstimateTransformBumpCapacity(wordLen int) int {
	if wordLen <= 0 {
		return 0
	}

	// Clamp targetWords = wordLen + 2 so it fits in int and
	// int64(targetWords)*int64(_W) inside GetFFTParams cannot overflow int64.
	maxTarget := int64(math.MaxInt)
	if limit := int64(math.MaxInt64) / int64(_W); limit < maxTarget {
		maxTarget = limit
	}
	var targetWords int
	if int64(wordLen) > maxTarget-2 {
		targetWords = int(maxTarget)
	} else {
		targetWords = wordLen + 2
	}

	kStep, mStep := GetFFTParams(targetWords)
	needed := singlePhaseBumpCapForParams(kStep, mStep)

	// fftmulTo sizes its FFT from wordLen without the +2 doubling margin. In
	// the 2-word window just below an fftSizeThreshold boundary, wordLen stays
	// at k-1 with a larger residue size whose peak footprint can exceed the
	// level-k estimate; cover both levels so neither consumer falls back to
	// heap allocation (PERF-02, PERF-16, ANOM-02).
	rawWords := wordLen
	if int64(rawWords) > maxTarget {
		rawWords = int(maxTarget)
	}
	if kMul, mMul := GetFFTParams(rawWords); kMul != kStep {
		needed = max(needed, singlePhaseBumpCapForParams(kMul, mMul))
	}

	total := needed + 64
	if total <= 0 || total > int64(math.MaxInt) {
		return math.MaxInt
	}
	return int(total)
}

// EstimateBumpCapacity estimates the bump allocator capacity needed for FFT
// operations on numbers of the given product word length.
//
// Because (*Poly).transform, (*PolValues).invTransform, and pointwise passes
// reclaim their transient bump allocations via scoped save/restore on return,
// sequential forward transforms and full FFT multiplications reuse the same
// single-phase buffer, matching EstimateTransformBumpCapacity (half the
// historical 2*K footprint) with zero heap fallbacks (PERF-02, PERF-16, ANOM-02).
func EstimateBumpCapacity(wordLen int) int {
	return EstimateTransformBumpCapacity(wordLen)
}
