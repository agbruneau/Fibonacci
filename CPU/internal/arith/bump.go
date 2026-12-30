package arith

import "math"

// Bump provides O(1) contiguous temporary slice allocations for a single
// transform or calculation phase, backed by Engine-scoped pools. A Bump is not
// safe for concurrent use by multiple goroutines.
type Bump struct {
	pools        *scratchPools
	buffer       []uint64
	largeBufPtr  *[]uint64
	offset       int
	fermatSlices []*[]fermat
	fallbacks    int
}

type bumpMark struct {
	offset       int
	fermatSlices int
}

// AcquireBump acquires a Bump allocator with at least capLimbs of backing
// capacity from e's pools (or a direct heap buffer when e is nil/closed).
// Callers must invoke Release or Discard when finished.
func (e *Engine) AcquireBump(capLimbs int) *Bump {
	if capLimbs < 0 {
		capLimbs = 0
	}
	if capLimbs > maxAllocLimbs {
		capLimbs = maxAllocLimbs
	}
	if e == nil || e.closed.Load() {
		return &Bump{buffer: make([]uint64, capLimbs)}
	}
	return e.pools.acquireBump(capLimbs)
}

func (p *scratchPools) acquireBump(capLimbs int) *Bump {
	tier := bucketIndex(bumpTierCaps[:], capLimbs)
	if tier < 0 {
		sp, buf := p.acquireWordSliceUnsafePtr(capLimbs)
		return &Bump{
			pools:       p,
			buffer:      buf,
			largeBufPtr: sp,
		}
	}

	var b *Bump
	if raw := p.bumpPools[tier].Get(); raw != nil {
		if existing, ok := raw.(*Bump); ok && existing != nil {
			b = existing
		}
	}
	if b == nil {
		b = &Bump{pools: p}
	}
	b.pools = p
	if cap(b.buffer) < capLimbs {
		b.buffer = make([]uint64, capLimbs)
	} else {
		b.buffer = b.buffer[:capLimbs]
	}
	b.releaseAllFermatSlices()
	b.offset = 0
	b.fallbacks = 0
	return b
}

// Release returns the Bump and its backing buffer to its Engine's pools, or
// drops oversized buffers (> 16M limbs) cleanly to GC / largeWordPools.
// Safe to call with nil or multiple times.
func (b *Bump) Release() {
	if b == nil {
		return
	}
	b.releaseAllFermatSlices()
	b.offset = 0
	b.fallbacks = 0

	if b.largeBufPtr != nil {
		if b.pools != nil {
			b.pools.releaseWordSlicePtr(b.largeBufPtr)
		}
		b.largeBufPtr = nil
		b.buffer = nil
		return
	}
	if b.pools == nil {
		b.buffer = nil
		return
	}
	tier := bucketIndex(bumpTierCaps[:], cap(b.buffer))
	if tier < 0 {
		b.buffer = nil
		return
	}
	b.pools.bumpPools[tier].Put(b)
}

// Discard releases tracked fermat-slice headers and drops the backing buffer
// directly to GC without returning it to Engine pools.
// Safe to call with nil.
func (b *Bump) Discard() {
	if b == nil {
		return
	}
	b.releaseAllFermatSlices()
	b.offset = 0
	b.fallbacks = 0
	b.largeBufPtr = nil
	b.buffer = nil
}

// Reset rewinds the Bump to offset 0 and returns tracked fermat-slice headers
// to the pool without releasing the backing buffer.
func (b *Bump) Reset() {
	if b == nil {
		return
	}
	b.releaseAllFermatSlices()
	b.offset = 0
	b.fallbacks = 0
}

// Cap returns the underlying backing capacity of the Bump in limbs.
func (b *Bump) Cap() int {
	if b == nil {
		return 0
	}
	return cap(b.buffer)
}

// Remaining returns the number of limbs still available in the Bump session.
func (b *Bump) Remaining() int {
	if b == nil {
		return 0
	}
	return len(b.buffer) - b.offset
}

func (b *Bump) save() bumpMark {
	return bumpMark{
		offset:       b.offset,
		fermatSlices: len(b.fermatSlices),
	}
}

func (b *Bump) restore(m bumpMark) {
	for i := len(b.fermatSlices) - 1; i >= m.fermatSlices; i-- {
		if b.pools != nil {
			b.pools.releaseBumpFermatSlice(b.fermatSlices[i])
		}
		b.fermatSlices[i] = nil
	}
	b.fermatSlices = b.fermatSlices[:m.fermatSlices]
	b.offset = m.offset
}

func (b *Bump) releaseAllFermatSlices() {
	for i := len(b.fermatSlices) - 1; i >= 0; i-- {
		if b.pools != nil {
			b.pools.releaseBumpFermatSlice(b.fermatSlices[i])
		}
		b.fermatSlices[i] = nil
	}
	b.fermatSlices = b.fermatSlices[:0]
}

func (b *Bump) alloc(n int) []uint64 {
	if n <= 0 {
		return nil
	}
	if n > len(b.buffer)-b.offset {
		b.fallbacks++
		return make([]uint64, n)
	}
	end := b.offset + n
	slice := b.buffer[b.offset:end:end]
	b.offset = end
	clear(slice)
	return slice
}

func (b *Bump) allocUnsafe(n int) []uint64 {
	if n <= 0 {
		return nil
	}
	if n > len(b.buffer)-b.offset {
		b.fallbacks++
		return make([]uint64, n)
	}
	end := b.offset + n
	slice := b.buffer[b.offset:end:end]
	b.offset = end
	return slice
}

func (b *Bump) allocFermat(n int) fermat {
	return fermat(b.alloc(n + 1))
}

func (b *Bump) allocFermatUnsafe(n int) fermat {
	return fermat(b.allocUnsafe(n + 1))
}

func (b *Bump) bindFermatHeaders(words []uint64, count, n int) []fermat {
	var fp *[]fermat
	var fermats []fermat
	if b.pools != nil {
		fp, fermats = b.pools.acquireBumpFermatSlice(count)
		if fp != nil {
			b.fermatSlices = append(b.fermatSlices, fp)
		}
	} else {
		fermats = make([]fermat, count)
	}
	stride := n + 1
	for i := range count {
		end := (i + 1) * stride
		fermats[i] = fermat(words[i*stride : end : end])
	}
	return fermats
}

func (b *Bump) allocFermatSlice(count, n int) (fermats []fermat, words []uint64) {
	words = b.alloc(count * (n + 1))
	return b.bindFermatHeaders(words, count, n), words
}

func (b *Bump) allocFermatSliceUnsafe(count, n int) (fermats []fermat, words []uint64) {
	words = b.allocUnsafe(count * (n + 1))
	return b.bindFermatHeaders(words, count, n), words
}

func singlePhaseBumpCapForParams(k, m int) int64 {
	nLimbs, err := valueSize(k, m)
	if err != nil {
		return int64(maxAllocLimbs)
	}
	bigK := int64(1) << k
	n1 := int64(nLimbs) + 1
	transformCap := (bigK + 2) * n1
	pointwiseInvCap := 8*int64(nLimbs) + 3*n1
	return max(transformCap, pointwiseInvCap)
}

// EstimateTransformBumpCapacity returns the Bump capacity (in limbs) required
// for a single forward transform or sequential pointwise+inverse pass for an
// operand product of targetLimbs limbs, bounded by maxAllocLimbs.
func EstimateTransformBumpCapacity(targetLimbs int) int {
	if targetLimbs <= 0 {
		return 0
	}
	maxTarget := min(int64(math.MaxInt), math.MaxInt64/int64(limbBits))
	var stepLimbs int64
	if int64(targetLimbs) > maxTarget-2 {
		stepLimbs = maxTarget
	} else {
		stepLimbs = int64(targetLimbs) + 2
	}

	kStep, mStep := fftParams64(stepLimbs)
	needed := singlePhaseBumpCapForParams(kStep, mStep)

	rawLimbs := min(int64(targetLimbs), maxTarget)
	if kMul, mMul := fftParams64(rawLimbs); kMul != kStep {
		needed = max(needed, singlePhaseBumpCapForParams(kMul, mMul))
	}

	total := needed + 64
	if total <= 0 {
		return 0
	}
	if total > int64(maxAllocLimbs) {
		return maxAllocLimbs
	}
	if total > math.MaxInt {
		return math.MaxInt
	}
	return int(total)
}
