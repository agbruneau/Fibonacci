package preflight

import "math"

const log2Phi = 0.6942419136306173

// EstimateFIBCBytes returns the estimated byte size of a single FIBC v1 frame for F(n).
// Matches S ≈ 0.08678 * N (e.g. ~867,802,416 bytes / 827.6 MiB at N = 10B).
func EstimateFIBCBytes(n uint64) uint64 {
	if n == 0 {
		return 24
	}
	if n <= 2 {
		return 32
	}
	bitlen := uint64(math.Ceil(float64(n) * log2Phi))
	numLimbs := (bitlen + 63) / 64
	return 24 + 8*numLimbs
}

// EstimateFlintRAMBytes estimates peak host/WSL RAM for fibgpu:cpu-flint (PRD §3.2):
// 10.5 * S by default, or 9.1875 * S (10.5 * 7/8) when threads == 7.
func EstimateFlintRAMBytes(n uint64, threads int) uint64 {
	s := float64(EstimateFIBCBytes(n))
	factor := 10.5
	if threads == 7 {
		factor = 10.5 * 7.0 / 8.0 // 9.1875
	}
	return uint64(math.Ceil(s * factor))
}

// EstimateFibCPURAMBytes estimates conservative peak RAM for FibCPU (PRD §3.2, FR-PLAY-03).
func EstimateFibCPURAMBytes(n uint64) uint64 {
	s := float64(EstimateFIBCBytes(n))
	// Verified: ~1.54 GiB at 1B (S=82.8 MiB) and ~11.2 GiB at 10B (S=827.6 MiB) ≈ 14 * S.
	return uint64(math.Ceil(s * 14.0))
}

// EstimatePolyRAMBytes estimates peak RAM for FibPolyglotte (Go/Rust/TS) NTT engines.
func EstimatePolyRAMBytes(n uint64) uint64 {
	s := float64(EstimateFIBCBytes(n))
	return uint64(math.Ceil(s * 12.0))
}

// EstimateCudaNTTVRAMBytes estimates GPU VRAM required by fibgpu:cuda-ntt (PRD §3.2):
// calibrated against verified benchmarks (10B -> ~5.62 GiB, 70B -> ~26.37 GiB, 222.7B -> ~80.76 GiB).
func EstimateCudaNTTVRAMBytes(n uint64) uint64 {
	if n == 0 {
		return 64 << 20
	}
	bitlen := uint64(math.Ceil(float64(n) * log2Phi))
	limbs64 := (bitlen + 63) / 64
	needed := limbs64 * 2
	nttLen := nextSmoothNTTLen(needed)
	est := uint64(math.Ceil(float64(nttLen) * 22.5))
	if est < 64<<20 {
		return 64 << 20
	}
	return est
}

// EstimateCudaCuFFTVRAMBytes estimates GPU VRAM required by fibgpu:cuda-cufft (PRD §3.2):
// calibrated against verified 10B -> ~19.56 GiB (> 15.78 GiB on RTX 5080 16 GiB).
func EstimateCudaCuFFTVRAMBytes(n uint64) uint64 {
	if n == 0 {
		return 64 << 20
	}
	s := float64(EstimateFIBCBytes(n))
	est := uint64(math.Ceil(s * 24.2))
	if est < 64<<20 {
		return 64 << 20
	}
	return est
}

func nextSmoothNTTLen(minLen uint64) uint64 {
	if minLen <= 1024 {
		return 1024
	}
	p2 := uint64(1)
	for p2 < minLen && p2 < (uint64(1)<<62) {
		p2 <<= 1
	}
	// Check 3 * (p2 / 4) for 3*2^k mixed-radix sizes (e.g. 55B, 190B, 222.7B).
	if threeQuarter := (p2 >> 2) * 3; threeQuarter >= minLen {
		return threeQuarter
	}
	return p2
}
