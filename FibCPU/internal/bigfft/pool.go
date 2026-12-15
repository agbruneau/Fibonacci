// This file provides memory pooling for FFT operations to reduce GC pressure.

package bigfft

import (
	"math/big"
	"math/bits"
	"sync"
	"sync/atomic"
)

// ─────────────────────────────────────────────────────────────────────────────
// Word Slice Pools (standard buckets <= 16M words + 64-bit large-word recycler)
// ─────────────────────────────────────────────────────────────────────────────

// wordSlicePools pools *[]big.Word slices by power-of-4 size class:
// 64, 256, 1K, 4K, 16K, 64K, 256K, 1M, 4M, 16M words.
// Storing pointer types (*[]big.Word) avoids interface-boxing allocations on
// sync.Pool.Put (PERF-16).
var wordSlicePools = [...]sync.Pool{
	{New: func() any { s := make([]big.Word, 64); return &s }},
	{New: func() any { s := make([]big.Word, 256); return &s }},
	{New: func() any { s := make([]big.Word, 1024); return &s }},
	{New: func() any { s := make([]big.Word, 4096); return &s }},
	{New: func() any { s := make([]big.Word, 16384); return &s }},
	{New: func() any { s := make([]big.Word, 65536); return &s }},
	{New: func() any { s := make([]big.Word, 262144); return &s }},
	{New: func() any { s := make([]big.Word, 1048576); return &s }},  // 1M words = 8MB on 64-bit
	{New: func() any { s := make([]big.Word, 4194304); return &s }},  // 4M words = 32MB on 64-bit
	{New: func() any { s := make([]big.Word, 16777216); return &s }}, // 16M words = 128MB on 64-bit
}

// wordSliceSizes defines the standard size classes for word slice pools.
var wordSliceSizes = [...]int{64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216}

// 64-bit large-word recycler (> 16M words up to 512M words = 4 GiB) using
// quarter-octave buckets (<= 25% slack, average ~10%) with lazy allocation
// (New: nil) and automatic GC reclamation so idle multi-GiB slices are never
// retained permanently and PreWarmPools never speculatively pre-allocates them.
// Disabled on 32-bit targets (bits.UintSize == 32) (PERF-16).
const (
	largeWordMinExclusive = 16 << 20  // 16M words (max standard bucket)
	largeWordMaxWords     = 512 << 20 // 512M words = 4 GiB on 64-bit
	largeWordPoolEnabled  = bits.UintSize == 64
)

var largeWordSizes = [...]int{
	20 << 20, 24 << 20, 28 << 20, 32 << 20,
	40 << 20, 48 << 20, 56 << 20, 64 << 20,
	80 << 20, 96 << 20, 112 << 20, 128 << 20,
	160 << 20, 192 << 20, 224 << 20, 256 << 20,
	320 << 20, 384 << 20, 448 << 20, 512 << 20,
}

// largeWordPools holds lazily populated *[]big.Word slices (New is nil so Get
// never allocates when empty and GC reclaims idle buffers automatically).
var largeWordPools [len(largeWordSizes)]sync.Pool

type largeWordHintEntry struct {
	id    uint64
	words int
}

var (
	largeWordHintMu     sync.Mutex
	largeWordHintNextID uint64
	largeWordHints      []largeWordHintEntry
	largeWordHintCap    atomic.Int64
)

// getLargeWordPoolIndex maps a word count in (16M, 512M] to its quarter-octave
// bucket in largeWordPools in O(1), or returns -1 on 32-bit targets or sizes
// outside the large-word range (PERF-16).
func getLargeWordPoolIndex(size int) int {
	if !largeWordPoolEnabled || size <= largeWordMinExclusive || size > largeWordMaxWords {
		return -1
	}
	u := uint(size - 1)   // #nosec G115 -- size > largeWordMinExclusive > 0
	o := bits.Len(u) - 25 // 0 for (16M, 32M], ..., 4 for (256M, 512M]
	q := int((u >> uint(22+o)) & 3)
	return o*4 + q
}

// ReserveLargeWordCap installs a scoped 64-bit minimum capacity hint (in words)
// for large-word pool acquisitions (> 16M words) so successive doubling steps
// (e.g. F(1B)..F(10B)) reuse the same 3-4 demand-paged buffers instead of
// allocating and OS-zeroing throwaway multi-GiB slices per step (PERF-16).
//
// Callers MUST invoke the returned release function (typically via defer) when
// the calculation completes so subsequent smaller calculations are unaffected.
// Returns a no-op release function on 32-bit targets or when words <= 16M.
func ReserveLargeWordCap(words int) func() {
	if !largeWordPoolEnabled || words <= largeWordMinExclusive {
		return noopCleanup
	}
	if words > largeWordMaxWords {
		words = largeWordMaxWords
	}
	idx := getLargeWordPoolIndex(words)
	if idx < 0 {
		return noopCleanup
	}
	bucketCap := largeWordSizes[idx]

	largeWordHintMu.Lock()
	largeWordHintNextID++
	id := largeWordHintNextID
	largeWordHints = append(largeWordHints, largeWordHintEntry{id: id, words: bucketCap})
	recomputeLargeWordHintLocked()
	largeWordHintMu.Unlock()

	var released atomic.Bool
	return func() {
		if !released.CompareAndSwap(false, true) {
			return
		}
		largeWordHintMu.Lock()
		for i, e := range largeWordHints {
			if e.id == id {
				last := len(largeWordHints) - 1
				largeWordHints[i] = largeWordHints[last]
				largeWordHints = largeWordHints[:last]
				break
			}
		}
		recomputeLargeWordHintLocked()
		largeWordHintMu.Unlock()
	}
}

func recomputeLargeWordHintLocked() {
	maxCap := 0
	for _, e := range largeWordHints {
		if e.words > maxCap {
			maxCap = e.words
		}
	}
	largeWordHintCap.Store(int64(maxCap))
}

// PurgeLargeWordPools drains all cached multi-megabyte buffers from the 64-bit
// large-word recycler so GC can reclaim them when transitioning from Fermat FFT
// to the 3-prime 64-bit NTT engine. Safe for concurrent callers.
func PurgeLargeWordPools() {
	for i := range largeWordPools {
		for largeWordPools[i].Get() != nil {
		}
	}
}

// getWordSlicePoolIndex returns the standard pool index for a given size.
// Returns -1 if the size exceeds the largest standard bucket (16M words).
//
// Uses O(1) bitwise computation instead of linear search.
// wordSliceSizes are powers of 4 starting from 4^3 = 64:
// index i corresponds to size 4^(i+3), so bits.Len(size) maps directly to the index.
func getWordSlicePoolIndex(size int) int {
	if size <= 0 {
		return 0
	}
	if size > wordSliceSizes[len(wordSliceSizes)-1] {
		return -1
	}
	// bits.Len(uint(size-1)) gives the number of bits needed to represent size-1.
	// For size <= 64 (4^3), this is <= 6, yielding idx <= 0 after the formula.
	// For size <= 256 (4^4), bits.Len is <= 8, yielding idx = 1. Etc.
	idx := (bits.Len(uint(size-1)) - 5) / 2 // #nosec G115 -- size > 0 by the guard above, so size-1 >= 0 and the uint cast cannot wrap
	if idx < 0 {
		idx = 0
	}
	return idx
}

func acquireWordSlicePtrInternal(size int, zero bool) (sp *[]big.Word, s []big.Word) {
	if idx := getWordSlicePoolIndex(size); idx >= 0 {
		sp = wordSlicePools[idx].Get().(*[]big.Word)
		s = (*sp)[:size]
		if zero {
			// Clear only the visible prefix (audit M-05).
			clear(s)
		}
		*sp = s
		return sp, s
	}

	reqSize := size
	if largeWordPoolEnabled && size > largeWordMinExclusive && size <= largeWordMaxWords {
		if hint := int(largeWordHintCap.Load()); hint > reqSize {
			reqSize = hint
		}
	}
	if lIdx := getLargeWordPoolIndex(reqSize); lIdx >= 0 {
		if raw := largeWordPools[lIdx].Get(); raw != nil {
			sp = raw.(*[]big.Word)
			s = (*sp)[:size]
			if zero {
				clear(s)
			}
			*sp = s
			return sp, s
		}
		// Fresh make is already zeroed by the OS via demand paging; only the
		// prefix touched by the caller faults physical pages.
		s = make([]big.Word, largeWordSizes[lIdx])[:size]
		sp = &s
		return sp, s
	}

	return nil, make([]big.Word, size)
}

// acquireWordSlicePtr acquires a zeroed word slice along with its pointer box
// for zero-allocation return via releaseWordSlicePtr (PERF-16).
func acquireWordSlicePtr(size int) (sp *[]big.Word, s []big.Word) {
	return acquireWordSlicePtrInternal(size, true)
}

// acquireWordSliceUnsafePtr acquires an unzeroed word slice along with its
// pointer box for zero-allocation return via releaseWordSlicePtr (PERF-16).
func acquireWordSliceUnsafePtr(size int) (sp *[]big.Word, s []big.Word) {
	return acquireWordSlicePtrInternal(size, false)
}

// acquireWordSlice gets a zeroed word slice of at least the given size from
// the pool. The returned slice should be released using releaseWordSlice.
func acquireWordSlice(size int) []big.Word {
	_, s := acquireWordSlicePtrInternal(size, true)
	return s
}

// acquireWordSliceUnsafe returns a word slice from the pool without clearing it.
// Use this only when the caller will immediately overwrite all elements (e.g., via copy).
func acquireWordSliceUnsafe(size int) []big.Word {
	_, s := acquireWordSlicePtrInternal(size, false)
	return s
}

// wordSlicePoolMissCount counts release calls whose slice capacity does not
// map to any exact bucket size. A non-zero value usually means a caller
// reshaped a pooled slice (e.g. three-index slicing s[:n:n] or append-driven
// reallocation) before releasing it, so the underlying buffer cannot be
// returned to a pool and falls back to GC. Read with WordSlicePoolMissCount.
var wordSlicePoolMissCount atomic.Uint64

// WordSlicePoolMissCount returns the cumulative number of releaseWordSlice
// calls that could not return their slice to a pool because its capacity did
// not match any bucket size exactly. Intended for observability: a steadily
// growing value indicates pool churn that defeats the GC pressure savings.
func WordSlicePoolMissCount() uint64 {
	return wordSlicePoolMissCount.Load()
}

// releaseWordSlicePtr returns a pointer-boxed word slice acquired through
// acquireWordSlicePtr / acquireWordSliceUnsafePtr to its pool with zero boxing
// allocations (PERF-16).
func releaseWordSlicePtr(sp *[]big.Word) {
	if sp == nil {
		return
	}
	s := *sp
	if s == nil {
		return
	}
	c := cap(s)
	if idx := getWordSlicePoolIndex(c); idx >= 0 && wordSliceSizes[idx] == c {
		*sp = s[:c]
		wordSlicePools[idx].Put(sp)
		return
	}
	if lIdx := getLargeWordPoolIndex(c); lIdx >= 0 && largeWordSizes[lIdx] == c {
		*sp = s[:c]
		largeWordPools[lIdx].Put(sp)
		return
	}
	wordSlicePoolMissCount.Add(1)
}

// releaseWordSlice returns a word slice to the pool.
// Routing rule: the bucket is selected from the slice's real capacity, never
// its length. Non-matching capacities are dropped to GC and counted in
// wordSlicePoolMissCount.
func releaseWordSlice(slice []big.Word) {
	if slice == nil {
		return
	}
	c := cap(slice)
	if idx := getWordSlicePoolIndex(c); idx >= 0 && wordSliceSizes[idx] == c {
		s := slice[:c]
		wordSlicePools[idx].Put(&s)
		return
	}
	if lIdx := getLargeWordPoolIndex(c); lIdx >= 0 && largeWordSizes[lIdx] == c {
		s := slice[:c]
		largeWordPools[lIdx].Put(&s)
		return
	}
	wordSlicePoolMissCount.Add(1)
}

// ─────────────────────────────────────────────────────────────────────────────
// Fermat Pools
// ─────────────────────────────────────────────────────────────────────────────

// fermatPools pools *fermat slices by power-of-4 size class.
// Storing pointer types (*fermat) eliminates interface-boxing allocations on
// Put when paired with acquireFermatPtr / releaseFermatPtr (PERF-16).
var fermatPools = [...]sync.Pool{
	{New: func() any { f := make(fermat, 32); return &f }},
	{New: func() any { f := make(fermat, 128); return &f }},
	{New: func() any { f := make(fermat, 512); return &f }},
	{New: func() any { f := make(fermat, 2048); return &f }},
	{New: func() any { f := make(fermat, 8192); return &f }},
	{New: func() any { f := make(fermat, 32768); return &f }},
	{New: func() any { f := make(fermat, 131072); return &f }},  // 128K
	{New: func() any { f := make(fermat, 524288); return &f }},  // 512K
	{New: func() any { f := make(fermat, 2097152); return &f }}, // 2M
}

// fermatSizes defines the size classes for fermat pools.
var fermatSizes = [...]int{32, 128, 512, 2048, 8192, 32768, 131072, 524288, 2097152}

// getFermatPoolIndex returns the pool index for a given size.
// Returns -1 if the size is too large for pooling.
//
// Uses O(1) bitwise computation. fermatSizes are powers of 4 times 2,
// starting from 2*4^2 = 32: {32, 128, 512, 2048, 8192, 32768, 131072, 524288, 2097152}.
func getFermatPoolIndex(size int) int {
	if size <= 0 {
		return 0
	}
	if size > fermatSizes[len(fermatSizes)-1] {
		return -1
	}
	idx := (bits.Len(uint(size-1)) - 4) / 2 // #nosec G115 -- size > 0 by the guard above, so size-1 >= 0 and the uint cast cannot wrap
	if idx < 0 {
		idx = 0
	}
	return idx
}

func acquireFermatPtrInternal(size int, zero bool) (fp *fermat, f fermat) {
	idx := getFermatPoolIndex(size)
	if idx < 0 {
		return nil, make(fermat, size)
	}
	fp = fermatPools[idx].Get().(*fermat)
	f = (*fp)[:size]
	if zero {
		clear(f)
	}
	*fp = f
	return fp, f
}

// acquireFermatPtr gets a zeroed fermat slice and its pool pointer box for
// zero-allocation release via releaseFermatPtr (PERF-16).
func acquireFermatPtr(size int) (fp *fermat, f fermat) {
	return acquireFermatPtrInternal(size, true)
}

// acquireFermatUnsafePtr gets an unzeroed fermat slice and its pool pointer
// box for callers that immediately overwrite every word (PERF-16).
func acquireFermatUnsafePtr(size int) (fp *fermat, f fermat) {
	return acquireFermatPtrInternal(size, false)
}

// releaseFermatPtr returns a pointer-boxed fermat slice to its pool with zero
// boxing allocations (PERF-16).
func releaseFermatPtr(fp *fermat) {
	if fp == nil {
		return
	}
	f := *fp
	if f == nil {
		return
	}
	c := cap(f)
	idx := getFermatPoolIndex(c)
	if idx >= 0 && fermatSizes[idx] == c {
		*fp = f[:c]
		fermatPools[idx].Put(fp)
	}
}

// acquireFermat gets a zeroed fermat slice of at least the given size from the pool.
func acquireFermat(size int) fermat {
	_, f := acquireFermatPtrInternal(size, true)
	return f
}

// releaseFermat returns a fermat slice to the pool.
func releaseFermat(f fermat) {
	if f == nil {
		return
	}
	c := cap(f)
	idx := getFermatPoolIndex(c)
	if idx >= 0 && fermatSizes[idx] == c {
		s := f[:c]
		fermatPools[idx].Put(&s)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Nat Slice Pools (for poly.a)
// ─────────────────────────────────────────────────────────────────────────────

const (
	slicePoolMinShift = 3  // 1<<3 = 8
	slicePoolMaxShift = 18 // 1<<18 = 262144 (covers k = 3..18)
)

// natSliceSizes defines exact power-of-two size classes from 8 through 262,144
// (covering FFT levels k = 3..18 with zero over-allocation and zero misses at
// k >= 16) (PERF-16).
var natSliceSizes = [...]int{
	8, 16, 32, 64, 128, 256, 512, 1024,
	2048, 4096, 8192, 16384, 32768, 65536, 131072, 262144,
}

// natSlicePools pools *[]nat slices by exact power-of-two size class (PERF-16).
var natSlicePools [len(natSliceSizes)]sync.Pool

// fermatSliceSizes defines exact power-of-two size classes from 8 through
// 262,144 (covering FFT levels k = 3..18) (PERF-16).
var fermatSliceSizes = [...]int{
	8, 16, 32, 64, 128, 256, 512, 1024,
	2048, 4096, 8192, 16384, 32768, 65536, 131072, 262144,
}

// fermatSlicePools pools *[]fermat slices by exact power-of-two size class (PERF-16).
var fermatSlicePools [len(fermatSliceSizes)]sync.Pool

func init() {
	for i, sz := range natSliceSizes {
		size := sz
		natSlicePools[i].New = func() any {
			s := make([]nat, size)
			return &s
		}
		fermatSlicePools[i].New = func() any {
			s := make([]fermat, size)
			return &s
		}
	}
}

// getNatSlicePoolIndex returns the pool index for a given size.
// Returns -1 if the size exceeds 1<<slicePoolMaxShift (262,144).
func getNatSlicePoolIndex(size int) int {
	if size <= 1<<slicePoolMinShift {
		return 0
	}
	if size > 1<<slicePoolMaxShift {
		return -1
	}
	return bits.Len(uint(size-1)) - slicePoolMinShift // #nosec G115 -- size > 8 by guard above
}

// acquireNatSlicePtr acquires a nil-cleared []nat slice along with its pointer
// box for zero-allocation release via releaseNatSlicePtr (PERF-16).
func acquireNatSlicePtr(size int) (sp *[]nat, s []nat) {
	idx := getNatSlicePoolIndex(size)
	if idx < 0 {
		return nil, make([]nat, size)
	}
	sp = natSlicePools[idx].Get().(*[]nat)
	s = (*sp)[:size]
	*sp = s
	return sp, s
}

// releaseNatSlicePtr clears element pointers (so idle pooled slices never pin
// backing word arrays in GC) and returns sp to natSlicePools with zero boxing
// allocations (ANOM-15, PERF-16).
func releaseNatSlicePtr(sp *[]nat) {
	if sp == nil {
		return
	}
	s := *sp
	if s == nil {
		return
	}
	c := cap(s)
	s = s[:c]
	clear(s)
	idx := getNatSlicePoolIndex(c)
	if idx >= 0 && natSliceSizes[idx] == c {
		*sp = s
		natSlicePools[idx].Put(sp)
	}
}

// acquireNatSlice gets a nil-cleared []nat slice of at least the given size from the pool.
func acquireNatSlice(size int) []nat {
	_, s := acquireNatSlicePtr(size)
	return s
}

// releaseNatSlice clears element pointers across full capacity so idle slices
// never pin backing arrays in GC and returns the slice to natSlicePools (ANOM-15).
func releaseNatSlice(slice []nat) {
	if slice == nil {
		return
	}
	c := cap(slice)
	s := slice[:c]
	clear(s)
	idx := getNatSlicePoolIndex(c)
	if idx >= 0 && natSliceSizes[idx] == c {
		natSlicePools[idx].Put(&s)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Fermat Slice Pools (for polValues.values)
// ─────────────────────────────────────────────────────────────────────────────

// getFermatSlicePoolIndex returns the pool index for a given size.
// Returns -1 if the size exceeds 1<<slicePoolMaxShift (262,144).
func getFermatSlicePoolIndex(size int) int {
	if size <= 1<<slicePoolMinShift {
		return 0
	}
	if size > 1<<slicePoolMaxShift {
		return -1
	}
	return bits.Len(uint(size-1)) - slicePoolMinShift // #nosec G115 -- size > 8 by guard above
}

// acquireFermatSlicePtr acquires a nil-cleared []fermat slice along with its
// pointer box for zero-allocation release via releaseFermatSlicePtr (PERF-16).
func acquireFermatSlicePtr(size int) (sp *[]fermat, s []fermat) {
	idx := getFermatSlicePoolIndex(size)
	if idx < 0 {
		return nil, make([]fermat, size)
	}
	sp = fermatSlicePools[idx].Get().(*[]fermat)
	s = (*sp)[:size]
	*sp = s
	return sp, s
}

// releaseFermatSlicePtr clears element pointers (so idle pooled slices never
// pin backing word arrays in GC) and returns sp to fermatSlicePools with zero
// boxing allocations (ANOM-15, PERF-16).
func releaseFermatSlicePtr(sp *[]fermat) {
	if sp == nil {
		return
	}
	s := *sp
	if s == nil {
		return
	}
	c := cap(s)
	s = s[:c]
	clear(s)
	idx := getFermatSlicePoolIndex(c)
	if idx >= 0 && fermatSliceSizes[idx] == c {
		*sp = s
		fermatSlicePools[idx].Put(sp)
	}
}

// acquireFermatSlice gets a nil-cleared []fermat slice of at least the given size from the pool.
func acquireFermatSlice(size int) []fermat {
	_, s := acquireFermatSlicePtr(size)
	return s
}

// releaseFermatSlice clears element pointers across full capacity so idle slices
// never pin backing arrays in GC and returns the slice to fermatSlicePools (ANOM-15).
func releaseFermatSlice(slice []fermat) {
	if slice == nil {
		return
	}
	c := cap(slice)
	s := slice[:c]
	clear(s)
	idx := getFermatSlicePoolIndex(c)
	if idx >= 0 && fermatSliceSizes[idx] == c {
		fermatSlicePools[idx].Put(&s)
	}
}
