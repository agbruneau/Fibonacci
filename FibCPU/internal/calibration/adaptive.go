// This file implements adaptive threshold generation based on hardware characteristics.

package calibration

import (
	"runtime"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
)

// ─────────────────────────────────────────────────────────────────────────────
// Adaptive Parallel Threshold Generation
// ─────────────────────────────────────────────────────────────────────────────

// effectiveNumCPU returns the effective logical processor budget for the
// current process, tracking runtime.GOMAXPROCS(0) consistently with
// config.DetectHardwareHeuristic and internal/fibonacci's parallel gate.
func effectiveNumCPU() int {
	return max(runtime.GOMAXPROCS(0), 1)
}

// GenerateParallelThresholds generates a list of parallel thresholds to test
// based on the number of available CPU cores.
//
// The rationale:
//   - Single-core: only test the sequential baseline (config.ThresholdDisabled)
//   - Multi-core: cover the measured parallel break-even region up to 65,536 bits,
//     with wider core counts sweeping down to finer thresholds as well
func GenerateParallelThresholds() []int {
	return parallelThresholdsFor(effectiveNumCPU())
}

// parallelThresholdsFor is the pure core of GenerateParallelThresholds, split
// out so every core-count branch is reachable from a test (audit PRO-01).
//
// Reading the core count inside the function meant exactly one of the five
// branches ran on any given machine, and the other four were dead as far as the
// suite was concerned. That is how a stale expectation survived: the test
// asserted a sequential baseline of 0 after FIB-02 had changed it to
// ThresholdDisabled, and the assertion lived in the <=4-core branch, which the
// maintainer's 24-core host never took. The first CI run, on a 4-core runner,
// failed on it within three minutes.
func parallelThresholdsFor(numCPU int) []int {
	// Base thresholds always tested. ThresholdDisabled (-1, not 0) is the
	// genuine sequential baseline: normalizeOptions only replaces ==0 with the
	// package default, so 0 silently duplicated the default candidate and the
	// true no-parallelism run was never measured (FIB-02). Since audit H-02 the
	// value is also accepted by config.Validate, so a profile in which it wins
	// survives the next start instead of being discarded.
	//
	// Every multi-core tier extends through 65,536 bits because calibration
	// measurements in docs/CALIBRATION.md place the parallel break-even
	// between 16,384 and 65,536 bits: goroutine dispatch overhead dominates
	// smaller operands and increases on wider topologies (PERF-14, ANOM-07,
	// ANOM-13).
	thresholds := []int{config.ThresholdDisabled} // Sequential (no parallelism)

	switch {
	case numCPU <= 1:
		// Single core: only sequential makes sense
		return thresholds

	case numCPU <= 4:
		// Few cores: cover the break-even region up to 65,536 bits
		thresholds = append(thresholds, 2048, 4096, 8192, 16384, 32768, 65536)

	case numCPU <= 8:
		// Medium core count: broader range up to 65,536 bits
		thresholds = append(thresholds, 1024, 2048, 4096, 8192, 16384, 32768, 65536)

	case numCPU <= 16:
		// Many cores: broad range from 512 bits up to 65,536 bits
		thresholds = append(thresholds, 512, 1024, 2048, 4096, 8192, 16384, 32768, 65536)

	default:
		// High core count (16+): full range from 256 bits up to 65,536 bits
		thresholds = append(thresholds, 256, 512, 1024, 2048, 4096, 8192, 16384, 32768, 65536)
	}

	return thresholds
}

// GenerateQuickParallelThresholds generates a smaller set of thresholds for
// quick auto-calibration at startup.
func GenerateQuickParallelThresholds() []int {
	return quickParallelThresholdsFor(effectiveNumCPU())
}

// quickParallelThresholdsFor is the pure core of
// GenerateQuickParallelThresholds; see parallelThresholdsFor for why the core
// count is a parameter rather than a runtime read.
func quickParallelThresholdsFor(numCPU int) []int {
	if numCPU <= 1 {
		return []int{config.ThresholdDisabled}
	}

	// Reduced set for quick calibration, covering the measured 16K..64K
	// break-even band on wider topologies (PERF-14, ANOM-07).
	switch {
	case numCPU <= 4:
		return []int{config.ThresholdDisabled, 2048, 4096}
	case numCPU <= 8:
		return []int{config.ThresholdDisabled, 2048, 4096, 8192}
	case numCPU <= 16:
		return []int{config.ThresholdDisabled, 2048, 4096, 8192, 16384}
	default:
		return []int{config.ThresholdDisabled, 4096, 8192, 16384, 32768, 65536}
	}
}

// GenerateFFTThresholds generates a list of FFT thresholds to test, bracketing
// the measured 220,000-bit crossover (docs/audits/bench-fft-threshold-2026-12.txt)
// from 150K bits up through 1M bits alongside the no-FFT baseline
// (PERF-14, ANOM-07).
func GenerateFFTThresholds() []int {
	return []int{
		config.ThresholdDisabled, // Always include the no-FFT baseline
		150000, 180000, 220000, 260000, 300000,
		350000, 400000, 500000, 600000, 750000, 1000000,
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Adaptive Strassen Threshold Generation
// ─────────────────────────────────────────────────────────────────────────────

// GenerateQuickStrassenThresholds generates a candidate set for Strassen
// threshold calibration spanning the measured classic-vs-Winograd crossover.
//
// Calibration measurements in docs/CALIBRATION.md show classic 2x2 matrix
// multiplication beats Strassen-Winograd below 1,024 bits (1.65x faster at
// 256 bits, 1.12x at 512 bits), while Winograd wins ~10% from 1,024 bits
// through the 3,072-bit default. The prior {192, 256, 384, 512} grid sat
// entirely below the crossover (PERF-14, ANOM-13).
func GenerateQuickStrassenThresholds() []int {
	return []int{768, 1024, 1536, 2048, 3072, 4096}
}

// Threshold estimation without benchmarking lives in internal/config
// (config.EstimateOptimal*); callers use it directly rather than through
// pass-through delegates here (audit 2026-06).
