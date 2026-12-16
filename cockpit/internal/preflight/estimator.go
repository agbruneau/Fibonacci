package preflight

import "math"

const log2Phi = 0.6942419136306173

// ceilToUint64 converts a non-negative float64 to uint64 with ceiling rounding,
// saturating at math.MaxUint64 instead of overflowing on very large N (> 10^18).
func ceilToUint64(v float64) uint64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	c := math.Ceil(v)
	if math.IsInf(c, 1) || c >= float64(math.MaxUint64) {
		return math.MaxUint64
	}
	return uint64(c)
}

// EstimateFIBCBytes returns the estimated byte size of a single FIBC v1 frame for F(n).
// Matches S ≈ 0.08678 * N (e.g. ~867,802,416 bytes / 827.6 MiB at N = 10B).
func EstimateFIBCBytes(n uint64) uint64 {
	if n == 0 {
		return 24
	}
	if n <= 2 {
		return 32
	}
	bitlen := ceilToUint64(float64(n) * log2Phi)
	numLimbs := bitlen / 64
	if bitlen%64 != 0 {
		numLimbs++
	}
	if numLimbs > (math.MaxUint64-24)/8 {
		return math.MaxUint64
	}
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
	return ceilToUint64(s * factor)
}

// EstimateFibCPURAMBytes estimates conservative peak RAM for FibCPU (PRD §3.2, FR-PLAY-03, ADR-0017).
// Up to the 10B knee it keeps 14*S (~1.54 GiB at 1B, ~11.31 GiB at 10B); above 10B, the
// ADR-0017 hybrid Fermat+NTT engine scales with marginal slope 3.9*S (~23.9 GiB at 50B,
// ~39.7 GiB at 100B, aligned with the measured Direct peak of ~38.2-40.4 GiB).
func EstimateFibCPURAMBytes(n uint64) uint64 {
	if n == math.MaxUint64 {
		return math.MaxUint64
	}
	s := float64(EstimateFIBCBytes(n))
	knee := float64(EstimateFIBCBytes(10_000_000_000))
	if s <= knee {
		return ceilToUint64(s * 14.0)
	}
	return ceilToUint64(knee*14.0 + (s-knee)*3.9)
}

// EstimatePolyRAMBytes estimates peak RAM for FibPolyglotte (Go/Rust/TS) NTT engines.
func EstimatePolyRAMBytes(n uint64) uint64 {
	s := float64(EstimateFIBCBytes(n))
	return ceilToUint64(s * 12.0)
}

// EstimateCudaNTTVRAMBytes estimates GPU VRAM required by fibgpu:cuda-ntt (PRD §3.2):
// calibrated against verified benchmarks (10B -> ~5.62 GiB, 70B -> ~26.37 GiB, 222.7B -> ~80.76 GiB).
func EstimateCudaNTTVRAMBytes(n uint64) uint64 {
	if n == 0 {
		return 64 << 20
	}
	bitlen := ceilToUint64(float64(n) * log2Phi)
	limbs64 := bitlen / 64
	if bitlen%64 != 0 {
		limbs64++
	}
	if limbs64 > math.MaxUint64/2 {
		return math.MaxUint64
	}
	needed := limbs64 * 2
	nttLen := nextSmoothNTTLen(needed)
	est := ceilToUint64(float64(nttLen) * 22.5)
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
	est := ceilToUint64(s * 24.2)
	if est < 64<<20 {
		return 64 << 20
	}
	return est
}

func nextSmoothNTTLen(minLen uint64) uint64 {
	if minLen <= 1024 {
		return 1024
	}
	if minLen > (uint64(1) << 63) {
		return math.MaxUint64
	}
	p2 := uint64(1)
	for p2 < minLen && p2 < (uint64(1)<<63) {
		p2 <<= 1
	}
	// Check 3 * (p2 / 4) for 3*2^k mixed-radix sizes (e.g. 55B, 190B, 222.7B).
	if threeQuarter := (p2 >> 2) * 3; threeQuarter >= minLen {
		return threeQuarter
	}
	return p2
}

// EstimateFibCPUGPURAMBytes estimates host RAM for FibCPUGPU exact engines (C2/C3).
// Calibrated from measured J2 100B peaks (~28.80 GiB in ram mode, ~20.72 GiB with O_DIRECT spill).
func EstimateFibCPUGPURAMBytes(n uint64, spill string) uint64 {
	if n == 0 {
		return 64 << 20
	}
	s := float64(EstimateFIBCBytes(n))
	factor := 3.60
	if spill == "on" {
		factor = 2.60
	}
	est := ceilToUint64(s * factor)
	if est < 64<<20 {
		return 64 << 20
	}
	return est
}

// EstimateFibCPUGPUVRAMBytes estimates GPU VRAM for FibCPUGPU CUDA (C(ii-b) / C(i), with C(iii) Bailey fallback <= 2.2 GiB).
func EstimateFibCPUGPUVRAMBytes(n uint64) uint64 {
	if n == 0 {
		return 64 << 20
	}
	s := float64(EstimateFIBCBytes(n))
	base := ceilToUint64(s * 1.50)
	if base > math.MaxUint64-(640<<20) {
		return math.MaxUint64
	}
	return base + (640 << 20)
}
