package fib

import (
	"math/bits"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

// MaxReasonableLimbs caps Arena sizing well above any computable F(n) while
// remaining portable across 32-bit and 64-bit targets.
const MaxReasonableLimbs = 1 << (bits.UintSize - 4)

const arenaSlotCount = 5

// ArenaSizingForN computes the per-Fibonacci 64-bit limb count, the interior
// slot capacity, and the total Arena capacity for F(n).
func ArenaSizingForN(n uint64) (limbsNeeded, slotLimbs, totalLimbs int) {
	estimatedBits := BitsFor(n)
	const limbBits = 64.0
	if estimatedBits/limbBits >= float64(MaxReasonableLimbs) {
		maxSlot := MaxReasonableLimbs / arenaSlotCount
		return maxSlot, maxSlot, MaxReasonableLimbs
	}
	limbsNeeded = int(estimatedBits/limbBits) + 1
	slotLimbs = limbsNeeded/2 + limbsNeeded/32 + 512
	if slotLimbs > MaxReasonableLimbs/arenaSlotCount {
		return limbsNeeded, MaxReasonableLimbs / arenaSlotCount, MaxReasonableLimbs
	}
	return limbsNeeded, slotLimbs, slotLimbs * arenaSlotCount
}

// Arena pre-allocates a contiguous backing slice of 64-bit limbs for all
// interior slots of a Fast Doubling calculation, using 3-index slicing so
// adjacent slots never alias.
type Arena struct {
	buf    []uint64
	offset int
}

// NewArena constructs an Arena sized for the 5 interior slots of F(n).
// Indices n <= 1000 use an empty arena without pre-allocation.
func NewArena(n uint64) *Arena {
	if n <= 1000 {
		return &Arena{}
	}
	_, _, totalLimbs := ArenaSizingForN(n)
	return &Arena{
		buf: make([]uint64, totalLimbs),
	}
}

// Alloc carves a length-0, capacity-limbs slice from the Arena using 3-index
// slicing, falling back to an independent heap slice when exhausted.
func (a *Arena) Alloc(limbs int) arith.Nat {
	if limbs <= 0 {
		return nil
	}
	if a == nil || a.buf == nil || a.offset+limbs > len(a.buf) {
		return make(arith.Nat, 0, limbs)
	}
	end := a.offset + limbs
	slice := a.buf[a.offset:end:end][:0]
	a.offset = end
	return slice
}

// Reset rewinds the Arena offset to zero without freeing its backing slice.
func (a *Arena) Reset() {
	if a == nil {
		return
	}
	a.offset = 0
}

// UsedLimbs returns the number of limbs currently carved from the Arena.
func (a *Arena) UsedLimbs() int {
	if a == nil {
		return 0
	}
	return a.offset
}

// CapacityLimbs returns the total backing capacity of the Arena in limbs.
func (a *Arena) CapacityLimbs() int {
	if a == nil {
		return 0
	}
	return len(a.buf)
}
