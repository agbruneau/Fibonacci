package config

// Threshold resolution chain as implemented, highest priority first:
//
//  1. CLI flags (--threshold, --fft-threshold, --strassen-threshold). Setting
//     one marks it explicit (markExplicitThresholds, env.go) and nothing
//     downstream overwrites it.
//  2. Environment variables (FIBCALC_THRESHOLD, FIBCALC_FFT_THRESHOLD,
//     FIBCALC_STRASSEN_THRESHOLD), applied by applyEnvOverrides to any flag
//     not set explicitly on the command line. These also mark the threshold
//     explicit: they are the user speaking, just through a different channel.
//  3. Cached calibration profile (~/.fibcalc_calibration.json), when it loads
//     and validates. app.New applies it after ParseConfig, and
//     calibration.LoadCachedCalibration now fills ONLY the thresholds left
//     implicit.
//
//     Until the 2026-09 audit (M-03) it overwrote all three unconditionally,
//     so a cached profile beat an explicit flag and the user got no hint that
//     their value had been dropped. The old behavior was documented here as a
//     "KNOWN SURPRISE" and pinned by a test through three audits without being
//     decided; it is decided now, in favor of the flag. A profile is the
//     tool's guess at what the user did not specify.
//  4. Adaptive hardware estimation (ApplyAdaptiveThresholds, this file). It
//     runs unconditionally after cached-profile loading and fills only the
//     values still left at 0 (auto), so partial cached profiles still receive
//     hardware-estimated defaults for unspecified thresholds.
//  5. Static defaults in fibonacci/constants.go, applied by
//     fibonacci.normalizeOptions to anything still 0 at the calculator
//     boundary (e.g. the single-CPU case, where the estimator returns 0).
//
// A fresh --calibrate / --auto-calibrate sweep is outside this chain: there
// the user asked for a measurement, the result is printed, and it is the
// measured value that is persisted and applied.

// ApplyAdaptiveThresholds adjusts the configuration thresholds based on
// hardware characteristics (CPU cores, architecture) when default values
// are detected. This provides automatic performance optimization without
// requiring explicit calibration.
//
// The function only modifies thresholds that are set to their zero default,
// preserving any user-specified overrides via command-line flags.
func ApplyAdaptiveThresholds(cfg AppConfig) AppConfig {
	h := DetectHardwareHeuristic()
	if cfg.Threshold == 0 {
		cfg.Threshold = estimateParallelThresholdForHeuristic(h)
	}
	if cfg.FFTThreshold == 0 {
		cfg.FFTThreshold = estimateFFTThresholdForHeuristic(h)
	}
	if cfg.StrassenThreshold == 0 {
		cfg.StrassenThreshold = estimateStrassenThresholdForHeuristic(h)
	}
	return cfg
}

// EstimateOptimalParallelThreshold provides a heuristic estimate of the optimal
// parallel threshold without running benchmarks.
// This can be used as a fallback or starting point.
func EstimateOptimalParallelThreshold() int {
	return estimateParallelThresholdForHeuristic(DetectHardwareHeuristic())
}

// estimateParallelThresholdForHeuristic applies the same rules as
// EstimateOptimalParallelThreshold for a simulated host (tests, diagnostics).
//
// Higher SIMD throughput (AVX2/AVX-512) accelerates sequential arithmetic
// without reducing goroutine wakeup/dispatch latency, so SIMD no longer lowers
// the parallel threshold below the core-count tier; lowering it inverted the
// physical crossover and pushed many-core hosts into 512-bit dispatch where
// sequential execution is 15x faster (ANOM-07, PERF-05).
func estimateParallelThresholdForHeuristic(h HardwareHeuristic) int {
	return parallelThresholdFromCPUCount(h.NumCPU)
}

// parallelThresholdFromCPUCount maps core count to a conservative bit-size
// threshold for launching parallel doubling and matrix tasks.
//
// Calibration measurements in docs/CALIBRATION.md show goroutine dispatch
// overhead dominates below 16,384 bits (sequential wins 15x at 512 bits, 3.9x
// at 2,048 bits, 1.7x at 4,096 bits, 1.3x at 8,192 bits, tied at 16,384 bits,
// parallel wins 2.1x at 65,536 bits) and wakeup contention grows with wider
// core topologies. Above 16 cores the heuristic steps up to 32,768 bits
// (matching the power-of-2 candidate grid) instead of dropping toward 512 bits
// (ANOM-07, PERF-05).
func parallelThresholdFromCPUCount(numCPU int) int {
	switch {
	case numCPU <= 1:
		return 0 // Sequential execution on single-core hosts
	case numCPU <= 16:
		return 16384 // Measured break-even floor for parallel dispatch
	default:
		return 32768 // Wider multi-CCX/socket wakeup latency needs larger operands
	}
}

// EstimateOptimalFFTThreshold provides a heuristic estimate of the optimal
// FFT threshold without running benchmarks.
func EstimateOptimalFFTThreshold() int {
	return estimateFFTThresholdForHeuristic(DetectHardwareHeuristic())
}

// estimateFFTThresholdForHeuristic applies the same rules as EstimateOptimalFFTThreshold
// for a simulated host (tests, diagnostics).
//
// An idle interleaved ABBA sweep (docs/audits/bench-fft-threshold-2026-12.txt)
// established 220,000 bits as the optimal 64-bit FFT crossover across
// FastDoubling (-40.81% at 1M, -30.79% at 700K) and MatrixExp (-14.93% at 1M,
// -18.42% at 10M) with zero latency regressions, matching
// fibonacci.DefaultFFTThreshold. On 32-bit targets, bigfft's 1,800-word floor
// halves from 115,200 to 57,600 bits, so the heuristic scales proportionally
// to 110,000 bits (PERF-14, ANOM-07).
func estimateFFTThresholdForHeuristic(h HardwareHeuristic) int {
	// SIMD class does not shift the measured 220,000-bit crossover further (PERF-14, ANOM-07),
	// but 32-bit architectures halve bigfft's 1,800-word floor and scale to 110,000 bits.
	if is32BitArch(h.GOARCH) {
		return 110000
	}
	return 220000
}

// is32BitArch reports whether goarch names a 32-bit Go target. When empty, it
// falls back to the compiled host pointer/uint size.
func is32BitArch(goarch string) bool {
	switch goarch {
	case "386", "arm", "mips", "mipsle", "wasm":
		return true
	case "":
		return 32<<(^uint(0)>>63) != 64
	default:
		return false
	}
}

// EstimateOptimalStrassenThreshold provides a heuristic estimate of the optimal
// Strassen threshold without running benchmarks.
func EstimateOptimalStrassenThreshold() int {
	return estimateStrassenThresholdForHeuristic(DetectHardwareHeuristic())
}

// estimateStrassenThresholdForHeuristic applies the same rules as
// EstimateOptimalStrassenThreshold for a simulated host (tests, diagnostics).
//
// Calibration measurements in docs/CALIBRATION.md show classic 2x2 matrix
// multiplication beats Strassen-Winograd at 256 bits (1.65x faster) and 512
// bits (1.12x faster) because the 11 extra additions outweigh saving one
// multiplication, while Winograd wins 1.10x starting at 1,024 bits. Using
// 1,024 bits on 4+ cores (and a conservative 2,048 bits below 4 cores) aligns
// the heuristic with the measured crossover (ANOM-07, PERF-05).
func estimateStrassenThresholdForHeuristic(h HardwareHeuristic) int {
	if h.NumCPU >= 4 {
		return 1024
	}
	return 2048
}
