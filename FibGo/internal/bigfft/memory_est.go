package bigfft

import "math"

// MemoryEstimate contains estimated maximum sizes for various data structures
// needed during the calculation of F(n).
type MemoryEstimate struct {
	MaxWordSliceSize   int
	MaxFermatSize      int
	MaxNatSliceSize    int
	MaxFermatSliceSize int
}

// log2Phi is log2(phi) to float64 precision. Canonical definition:
// fibmath.GrowthFactor; the truncation 0.69424 both used to carry under-sized
// from n = 10^8 (audit 2026-11-07). This package deliberately imports nothing
// from this repository (ARCH.md), so it keeps a literal rather than the import
// (audit TYP-04); TestLog2PhiIsExact keeps it equal to math.Log2(math.Phi).
const log2Phi = 0.6942419136306174

// EstimateMemoryNeeds estimates the memory requirements for calculating F(n).
// It derives the FFT size classes directly from GetFFTParams and valueSize so
// pool pre-warming targets the actual buckets used at runtime rather than
// oversized heuristic tiers (PERF-02, ANOM-05).
func EstimateMemoryNeeds(n uint64) MemoryEstimate {
	// F(n) has approximately n * log2(phi) bits.
	bitLen := uint64(float64(n) * log2Phi)
	wordLenU := (bitLen + uint64(_W) - 1) / uint64(_W)

	// Bound targetWords = 2*wordLen + 2 so it fits in int (including 32-bit
	// GOARCH=386) and int64(targetWords)*int64(_W) inside GetFFTParams cannot
	// overflow int64 (PERF-02).
	maxTarget := uint64(math.MaxInt)
	if limit := uint64(math.MaxInt64) / uint64(_W); limit < maxTarget {
		maxTarget = limit
	}
	var targetWords int
	if wordLenU > (maxTarget-2)/2 {
		targetWords = int(maxTarget) // #nosec G115 -- maxTarget <= math.MaxInt by construction
	} else {
		targetWords = int(2*wordLenU + 2) // #nosec G115 -- 2*wordLenU+2 <= maxTarget <= math.MaxInt
	}

	k, m := GetFFTParams(targetWords)
	nWords := valueSize(k, m, 2)

	maxFermat := nWords + 1
	sliceCount := 1 << k
	// Guard (nWords + 1) << k against 32-bit int overflow by saturating at
	// math.MaxInt; getWordSlicePoolIndex treats sizes above the largest bucket
	// as non-poolable (-1) (PERF-02).
	var maxWordSlice int
	if maxFermat > math.MaxInt>>k {
		maxWordSlice = math.MaxInt
	} else {
		maxWordSlice = maxFermat << k
	}

	return MemoryEstimate{
		MaxWordSliceSize:   maxWordSlice,
		MaxFermatSize:      maxFermat,
		MaxNatSliceSize:    sliceCount,
		MaxFermatSliceSize: sliceCount,
	}
}
