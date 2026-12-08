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
// which manage per-goroutine instances via sync.Pool.
type BumpAllocator struct {
	buffer       []big.Word
	offset       int
	fermatSlices []*[]fermat // pooled *[]fermat headers released in Reset/ReleaseBumpAllocator
	fallbacks    int         // heap fallbacks triggered when buffer capacity was exceeded
}

// bumpAllocatorPool pools BumpAllocator instances for reuse.
// The underlying buffer is retained between uses to avoid re-allocation.
var bumpAllocatorPool = sync.Pool{
	New: func() any {
		return &BumpAllocator{}
	},
}

// bumpFermatSlicePools pools *[]fermat slice headers by exact power-of-two FFT
// length from 1<<3 (8) through 1<<16 (65536). Storing pointer types (*[]fermat)
// avoids interface-boxing allocations and satisfies staticcheck SA6002 without
// linter exclusions, while cutting GC scanObject traffic from per-transform
// make([]fermat, K) allocations (PERF-02, ANOM-10).
const (
	bumpFermatSliceMinShift = 3
	bumpFermatSliceMaxShift = 16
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
	// Clear element pointers before returning to the pool so idle headers never
	// pin backing arrays (including any heap-fallback buffers) in GC (PERF-02).
	clear(s)
	c := cap(s)
	idx := getBumpFermatSlicePoolIndex(c)
	if idx >= 0 && (1<<(idx+bumpFermatSliceMinShift)) == c {
		*fp = s[:c]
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

// AcquireBumpAllocator gets a bump allocator with at least the specified capacity.
// The allocator should be released with ReleaseBumpAllocator when done.
//
// The returned allocator must be released using ReleaseBumpAllocator, preferably with defer:
//
//	allocator := AcquireBumpAllocator(capacity)
//	defer ReleaseBumpAllocator(allocator)
//
// This ensures the allocator is returned to the pool even if an error occurs or a panic is triggered.
//
// Parameters:
//   - capacity: Minimum number of big.Word elements needed for all allocations.
//
// Returns:
//   - *BumpAllocator: A ready-to-use bump allocator.
func AcquireBumpAllocator(capacity int) *BumpAllocator {
	ba := bumpAllocatorPool.Get().(*BumpAllocator)

	// Grow buffer if needed, otherwise reuse existing
	if cap(ba.buffer) < capacity {
		ba.buffer = make([]big.Word, capacity)
	} else {
		ba.buffer = ba.buffer[:capacity]
	}

	// Reset session state for new allocation session
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0

	return ba
}

// ReleaseBumpAllocator returns a bump allocator to the pool for reuse.
// After calling this, the allocator and any slices allocated from it
// should not be used.
//
// This should be called with defer immediately after AcquireBumpAllocator to ensure
// proper resource cleanup even in case of errors or panics:
//
//	allocator := AcquireBumpAllocator(capacity)
//	defer ReleaseBumpAllocator(allocator)
//
// Parameters:
//   - ba: The bump allocator to release. Safe to call with nil.
func ReleaseBumpAllocator(ba *BumpAllocator) {
	if ba == nil {
		return
	}
	// Release pooled []fermat headers and reset offset while keeping buffer for reuse
	ba.releaseAllFermatSlices()
	ba.offset = 0
	ba.fallbacks = 0
	bumpAllocatorPool.Put(ba)
}

// Alloc allocates n words from the bump allocator.
// Returns a zeroed slice of exactly n words.
//
// If the allocation would exceed the buffer capacity, falls back to
// a regular make() allocation. This ensures correctness even if the
// capacity estimate was too small.
//
// Parameters:
//   - n: Number of big.Word elements to allocate.
//
// Returns:
//   - []big.Word: A zeroed slice of n words.
func (ba *BumpAllocator) Alloc(n int) []big.Word {
	if n > len(ba.buffer)-ba.offset {
		// Fallback: capacity exceeded, allocate directly
		ba.fallbacks++
		return make([]big.Word, n)
	}

	slice := ba.buffer[ba.offset : ba.offset+n]
	ba.offset += n

	// Zero the slice for safety (Go 1.21+ built-in)
	clear(slice)

	return slice
}

// AllocUnsafe allocates n words from the bump allocator without clearing the
// returned slice. Callers must overwrite [0:written] and clear any unwritten
// tail [written:] before reading the slice. Skipping the upfront clear avoids
// redundant memclr passes in (*Poly).Transform where copied coefficient words
// immediately fill the prefix (PERF-02, ANOM-10).
//
// If the allocation would exceed the remaining buffer capacity, it falls back
// to a heap make([]big.Word, n) allocation.
//
// Parameters:
//   - n: Number of big.Word elements to allocate.
//
// Returns:
//   - []big.Word: An unzeroed slice of n words (or zeroed on heap fallback).
func (ba *BumpAllocator) AllocUnsafe(n int) []big.Word {
	if n > len(ba.buffer)-ba.offset {
		// Fallback: capacity exceeded, allocate directly on the heap
		ba.fallbacks++
		return make([]big.Word, n)
	}

	slice := ba.buffer[ba.offset : ba.offset+n]
	ba.offset += n

	return slice
}

// allocFermat allocates a fermat number buffer of the given size.
// Fermat numbers need n+1 words (the extra word for overflow handling).
//
// Parameters:
//   - n: The n parameter for fermat (resulting slice has n+1 elements).
//
// Returns:
//   - fermat: A zeroed fermat slice.
func (ba *BumpAllocator) allocFermat(n int) fermat {
	return fermat(ba.Alloc(n + 1))
}

// allocFermatTemp implements tempAllocator. It allocates a fermat buffer of
// size n+1 from the bump allocator. The cleanup function is a no-op since the
// bump allocator releases all memory at once when ReleaseBumpAllocator is called.
func (ba *BumpAllocator) allocFermatTemp(n int) (buf fermat, cleanup func()) {
	return ba.allocFermat(n), noopCleanup
}

// bindFermatHeaders acquires a pooled []fermat header of length count, tracks
// it on ba for bulk release on Reset/ReleaseBumpAllocator (avoiding any
// per-call closure allocation), and binds each entry to its (n+1)-word subslice
// of words (PERF-02, ANOM-10).
func (ba *BumpAllocator) bindFermatHeaders(words []big.Word, count, n int) []fermat {
	fp, fermats := acquireBumpFermatSlice(count)
	if fp != nil {
		ba.fermatSlices = append(ba.fermatSlices, fp)
	}
	stride := n + 1
	for i := 0; i < count; i++ {
		fermats[i] = fermat(words[i*stride : (i+1)*stride])
	}
	return fermats
}

// allocFermatSlice allocates count fermat numbers, each of size n+1.
// Returns the slice of fermat references, the backing word buffer, and a
// cleanup function. The cleanup function is a no-op since the bump allocator
// releases all memory and pooled slice headers at once on Reset or
// ReleaseBumpAllocator.
//
// This signature satisfies the tempAllocator interface, so *BumpAllocator can
// be passed wherever a tempAllocator is expected.
//
// This is optimized for FFT where we need K coefficient buffers that are
// accessed sequentially, benefiting from cache locality.
//
// Parameters:
//   - count: Number of fermat slices to allocate.
//   - n: The n parameter for each fermat (each slice has n+1 elements).
//
// Returns:
//   - []fermat: Slice of count fermat references.
//   - []big.Word: The backing buffer (for potential release tracking).
//   - func(): No-op cleanup (bulk release via Reset / ReleaseBumpAllocator).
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
// tempAllocator methods. The bump allocator releases all memory at once via
// ReleaseBumpAllocator, so per-allocation cleanup is unnecessary.
var noopCleanup = func() {}

// Remaining returns the number of words still available in the buffer.
func (ba *BumpAllocator) Remaining() int {
	return len(ba.buffer) - ba.offset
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

// bumpCapForParams computes the exact word requirements of a doubling step
// (2 forward transforms) and a full FFT multiplication (2 forward + pointwise
// scratch + inverse) for FFT parameters (k, m) in int64 to prevent 32-bit
// overflow (PERF-02, ANOM-02).
func bumpCapForParams(k uint, m int) (stepCap, mulCap int64) {
	nWords := valueSize(k, m, 2)
	K := int64(1) << k
	n1 := int64(nWords) + 1
	stepCap = 2 * (K + 2) * n1
	mulCap = (2*K+7)*n1 + 8*int64(nWords)
	return stepCap, mulCap
}

// EstimateBumpCapacity estimates the bump allocator capacity needed for
// FFT operations on numbers of the given word length.
//
// It derives k, m, and nWords directly from GetFFTParams(wordLen + 2) and
// valueSize(k, m, 2) so all FFT levels (including k = 16 above 600 MiB of bits)
// match the real allocation footprint of both consumers without falling back to
// heap make() (PERF-02, ANOM-02):
//   - Doubling step (2 forward transforms): 2 * (K + 2) * (nWords + 1)
//   - Full FFT multiplication (2 forward + 8*nWords pointwise scratch +
//     inverse 3*(nWords + 1)): (2*K + 7) * (nWords + 1) + 8*nWords
//
// Intermediate products use int64 and saturate at math.MaxInt so 32-bit targets
// (GOARCH=386/arm) never wrap to a negative capacity.
//
// Parameters:
//   - wordLen: Number of words in the numbers being multiplied.
//
// Returns:
//   - int: Estimated capacity in words.
func EstimateBumpCapacity(wordLen int) int {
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
	stepCap, mulCap := bumpCapForParams(kStep, mStep)
	needed := max(stepCap, mulCap)

	// fftmulTo sizes its FFT from wordLen without the +2 doubling margin. In
	// the 2-word window just below an fftSizeThreshold boundary, wordLen stays
	// at k-1 with a larger residue size whose 15*nWords scratch term can exceed
	// the level-k estimate (notably on 32-bit GOARCH=386); cover that level too
	// so neither consumer ever falls back to heap allocation (PERF-02, ANOM-02).
	rawWords := wordLen
	if int64(rawWords) > maxTarget {
		rawWords = int(maxTarget)
	}
	if kMul, mMul := GetFFTParams(rawWords); kMul != kStep {
		_, rawMulCap := bumpCapForParams(kMul, mMul)
		needed = max(needed, rawMulCap)
	}

	total := needed + 64
	if total <= 0 || total > int64(math.MaxInt) {
		return math.MaxInt
	}
	return int(total)
}
