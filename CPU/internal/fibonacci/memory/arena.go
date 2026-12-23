package memory

import (
	"math/big"
	"math/bits"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/fibmath"
)

// MaxReasonableWords caps arena sizing well above any computable F(n). It
// exists only to keep the float->int conversion and the 5-slot multiplication
// in ArenaSizingForN from invoking impl-defined behavior or integer overflow
// on a physically impossible n — defense-in-depth.
//
// Word-size relative, not a literal 1<<60 (audit TYP-01). The constant was
// written as `1 << 60` in TWO places, here and in fibonacci/fastdoubling.go,
// and 1<<60 does not fit in a 32-bit int: `GOOS=linux GOARCH=386 go build ./...`
// failed to compile this file, which is how a documented "64-bit only" limit
// turned out to be a constant-overflow error rather than a deliberate guard.
// bits.UintSize-4 keeps comfortable headroom above arenaSlotCount (5 < 16)
// on both widths and leaves the 64-bit value unchanged at 1<<60 (~1.15e18
// words, ~9 EB).
//
// Exported so fastdoubling.go shares this definition instead of repeating it.
const MaxReasonableWords = 1 << (bits.UintSize - 4)

// arenaSlotCount is the number of big.Int slots carved from a CalculationArena
// (FK, FK1, T1, T2, T3).
const arenaSlotCount = 5

// ArenaSizingForN computes the per-Fibonacci word count, the per-slot interior
// capacity, and the total CalculationArena capacity (in machine big.Word units)
// for F(n) using bits.UintSize for 32-bit and 64-bit portability (ANOM-01,
// PERF-02).
//
// In Takahashi's doubling loop, interior steps (i >= 1) never exceed
// ~0.502*wordsNeeded (even including (*Poly).IntTo padding up to FFT level
// k=18), while the sole full-size final result (i == 0) is allocated directly
// on the heap for zero-copy handoff. Sizing each of the 5 slots to
// wordsNeeded/2 + wordsNeeded/32 + 512 (~2.66*wordsNeeded total instead of
// 10*wordsNeeded) eliminates ~6 GiB of dead arena memory at F(10B) while
// preventing interior (*Poly).IntTo heap reallocations across 1001..10B.
func ArenaSizingForN(n uint64) (wordsNeeded, slotWords, totalWords int) {
	estimatedBits := fibmath.BitsFor(n)
	wordBits := float64(bits.UintSize)
	// A float64 outside the int range yields an impl-defined value on
	// conversion; clamp before converting.
	if estimatedBits/wordBits >= float64(MaxReasonableWords) {
		maxSlot := MaxReasonableWords / arenaSlotCount
		return maxSlot, maxSlot, MaxReasonableWords
	}
	wordsNeeded = int(estimatedBits/wordBits) + 1
	slotWords = wordsNeeded/2 + wordsNeeded/32 + 512
	if slotWords > MaxReasonableWords/arenaSlotCount {
		return wordsNeeded, MaxReasonableWords / arenaSlotCount, MaxReasonableWords
	}
	return wordsNeeded, slotWords, slotWords * arenaSlotCount
}

// arenaTotalWords computes the total CalculationArena capacity (in big.Word)
// for F(n). Delegates to ArenaSizingForN so memory/arena.go and
// fibonacci/fastdoubling.go share one single sizing formula (ANOM-01, PERF-02).
func arenaTotalWords(n uint64) int {
	_, _, totalWords := ArenaSizingForN(n)
	return totalWords
}

// CalculationArena pre-allocates a contiguous block of big.Word memory
// for all big.Int temporaries in a Fibonacci calculation. This eliminates
// per-buffer GC tracking and enables O(1) bulk release via Reset().
//
// The arena uses a bump-pointer allocation strategy: each AllocBigInt
// call advances the offset pointer. When capacity is exhausted, it falls
// back to standard heap allocation.
type CalculationArena struct {
	buf    []big.Word
	offset int
}

// NewCalculationArena creates an arena sized for the 5 interior big.Int slots
// of an F(n) calculation via ArenaSizingForN (PERF-02).
func NewCalculationArena(n uint64) *CalculationArena {
	if n < 1000 {
		return &CalculationArena{}
	}
	totalWords := arenaTotalWords(n)
	return &CalculationArena{
		buf: make([]big.Word, totalWords),
	}
}

// AllocBigInt returns a new big.Int whose backing array is allocated from
// the arena. If the arena is exhausted, falls back to heap allocation.
//
// Test oracle (audit L-02): production pre-sizes through PreSizeFromArena and
// never calls this. It is kept, not deleted, because it and UsedWords are the
// only observable surface for the bump invariants PreSizeFromArena relies on —
// offset advance, three-index slicing, exhaustion fallback, Reset. Removing
// them would take arena_test.go's coverage of those invariants with them.
// Same reasoning as the bigfft oracle cluster, ADR-0009 R3.
func (a *CalculationArena) AllocBigInt(words int) *big.Int {
	if words <= 0 {
		return new(big.Int)
	}
	z := new(big.Int)
	if a.buf == nil || a.offset+words > len(a.buf) {
		// Fallback: allocate from heap
		buf := make([]big.Word, 0, words)
		z.SetBits(buf)
		return z
	}
	slice := a.buf[a.offset : a.offset+words : a.offset+words]
	a.offset += words
	z.SetBits(slice[:0]) // length 0, capacity words — z is 0
	return z
}

// PreSizeFromArena sets z's backing array to a slice from the arena.
// If the arena is exhausted, falls back to heap pre-sizing.
func (a *CalculationArena) PreSizeFromArena(z *big.Int, words int) {
	if z == nil || words <= 0 {
		return
	}
	if cap(z.Bits()) >= words {
		return // already large enough
	}
	if a.buf != nil && a.offset+words <= len(a.buf) {
		slice := a.buf[a.offset : a.offset+words : a.offset+words]
		a.offset += words
		z.SetBits(slice[:0])
	} else {
		preSizeBigInt(z, words)
	}
}

// preSizeBigInt ensures a big.Int has at least the specified word capacity.
// This avoids repeated reallocation during the doubling loop as values grow.
// Uses SetBits with a length-0 capacity-N slice to pre-allocate without
// changing the numeric value.
func preSizeBigInt(z *big.Int, words int) {
	if z == nil || words <= 0 {
		return
	}
	// Only pre-size if current capacity is smaller
	if cap(z.Bits()) >= words {
		return
	}
	// SetBits([]big.Word{}) with length 0 sets z to 0.
	// We use a slice with length=0, cap=words to give z the backing array.
	buf := make([]big.Word, 0, words)
	z.SetBits(buf)
}

// Reset resets the arena for reuse without freeing the backing block.
// All previously allocated big.Int values become invalid after Reset.
func (a *CalculationArena) Reset() {
	a.offset = 0
}

// UsedWords returns the number of words currently allocated from the arena.
//
// Test oracle; see AllocBigInt.
func (a *CalculationArena) UsedWords() int {
	return a.offset
}

// CapacityWords returns the total capacity of the arena in words.
func (a *CalculationArena) CapacityWords() int {
	return len(a.buf)
}
