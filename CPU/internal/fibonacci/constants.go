package fibonacci

import "github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/fibmath"

// ─────────────────────────────────────────────────────────────────────────────
// Performance Tuning Constants
// ─────────────────────────────────────────────────────────────────────────────
//
// These constants are the LAST-RESORT defaults of the threshold resolution
// chain (see internal/config/thresholds.go): normalizeOptions substitutes them
// only for a threshold still left at 0. They are starting points, not tuned
// values — no benchmark in this repo pins any of them, and the calibration
// subsystem (internal/calibration) exists precisely to replace them with
// values measured on the host.
//
// Each comment below separates the ARGUMENT that places the value (a cost
// model, not a measurement) from what a measurement says. The numbers, their
// sources and the one-host measurement are in docs/CALIBRATION.md, § "Where
// the Defaults Come From". Git history does not explain any of the three
// values: they arrived with the initial import (5bfc50e).
//
// The CLI rarely sees these values. Without a cached profile,
// config.ApplyAdaptiveThresholds (called from internal/app/app.go) first
// fills every zero threshold with a hardware estimate. Only the one-CPU
// parallel estimate, which is 0, falls through to here. The values mainly
// reach library callers that leave Options at 0.

const (
	// DefaultParallelThreshold is the operand size, in bits, above which the
	// three multiplications of a doubling step (F(k)·F(k+1), F(k)², F(k+1)²)
	// run on three goroutines via executeParallel3. The matrix path uses the
	// same gate for its 7 or 8 products.
	//
	// Argument (a cost model, not a measurement of the threshold): parallelism
	// saves at most two of the three operations. It pays once two of them cost
	// more than the fixed dispatch cost (three goroutines, semaphore,
	// wake-ups, WaitGroup). At 4096 bits (64 words), the three operations are
	// one product with a single Karatsuba level (math/big
	// karatsubaThreshold = 40 words) and two schoolbook squares
	// (karatsubaSqrThreshold = 80 words). On the host in CALIBRATION.md each
	// took about 1 µs and the dispatch about 1.6 µs. That puts 4096 in the
	// right decade; it does not pin it.
	//
	// Measurement: on a 24-thread host parallel dispatch was 1.7x slower at
	// 4096 bits, broke even at 16,384 bits, and won 2.1x at 65,536 bits.
	// Set to the measured crossover (PERF-05).
	DefaultParallelThreshold = 16384

	// DefaultFFTThreshold is the operand size, in bits, above which
	// smartMultiply (both operands) and smartSquare hand the work to
	// internal/bigfft (recursive Schönhage-Strassen FFT over Fermat rings:
	// O(n log n log log n) via recursive negacyclic pointwise products above
	// 1,152 words; see docs/algorithms/FFT.md) instead of math/big (schoolbook
	// below 40 words, Karatsuba O(n^1.585) above). bigfft has its
	// own threshold, 1800 words = 115,200 bits (defaultFFTThresholdWords),
	// under which it falls back to math/big; at 220,000 bits that one is not
	// binding.
	//
	// Argument (not a measurement): counted as in the GMP manual, an FFT of
	// 2^k pieces for a full product does 2^k pointwise products, each about
	// 1/2^(k-2) of the operand size. That is an O(N^(k/(k-2))) method, first
	// below Karatsuba's exponent log2(3) ≈ 1.585 at k = 6 (1.5). The argument
	// places the crossover no lower than k = 6. It says nothing that singles
	// out 500,000 bits.
	//
	// Measured (docs/audits/bench-fft-threshold-2026-12.txt): bigfft's own
	// 1,800-word floor (115,200 bits on 64-bit) rests on an upstream
	// TestCalibrate run (k = 8). The legacy 500,000-bit default (4.3x that
	// floor) was a conservative safety margin that kept FastDoubling/1M
	// (347,121 bits at the final step) stuck in math/big Karatsuba. An idle
	// interleaved ABBA sweep across {180K, 220K, 260K, 500K} bits established
	// 220,000 bits as strictly optimal: FastDoubling/1M drops -40.81%
	// (p=0.000) multi-core and -25.92% (p=0.000) single-core with zero
	// latency regressions across 100K..10M, FastDoubling/700K drops -30.79%
	// (which 260,000 misses), and MatrixExp improves -14.93% at 1M and
	// -18.42% at 10M while avoiding 180,000's premature FFT entry at
	// 182K..217K bits (PERF-14, ANOM-07). (*MicroBenchmark).findFFTCrossover
	// and CompleteStrategy in internal/calibration measure host-specific
	// overrides.
	DefaultFFTThreshold = 220_000

	// DefaultStrassenThreshold is the matrix-entry size, in bits, above which
	// multiplyMatrices switches from the classic 2x2 product (8 products, 4
	// additions) to Strassen-Winograd (7 products, 15 additions/subtractions:
	// 8 on entries, 7 on products). Only the res×p step reaches it; squaring
	// goes through squareSymmetricMatrix.
	//
	// Argument (not a measurement): Winograd wins once one entry-sized product
	// M(s) costs more than the extra linear work, about 8·A(s) + 3·A(2s)
	// (A = one big.Int addition). With only one level on a 2x2 matrix, the
	// log2(7) exponent does not apply. The gain is capped at one product in
	// eight (12.5%). With math/big timings from one host, the argument puts
	// the crossover between 512 and 1024 bits, not at 3072.
	//
	// Measurement on the same host agrees with the argument: classic was 1.12x
	// faster at 512 bits and Winograd won 9-13% from 1024 bits onward (PERF-05).
	DefaultStrassenThreshold = 1024

	// ParallelFFTThreshold is the bit size threshold above which parallel
	// execution of independent FFT transforms and pointwise/inverse passes
	// becomes beneficial.
	//
	// Below this threshold, single-transform internal FFT parallelism already
	// amortizes work well enough that dispatching two transforms concurrently
	// adds scheduling overhead. Above 1M bits on multi-core hosts, overlapping
	// the two Takahashi forward transforms and two inverse transforms improves
	// core utilization significantly (PERF-04, PERF-05).
	ParallelFFTThreshold = 1_000_000

	// ParallelFFTMaxBits caps outer FFT parallelism once single-operand size
	// exceeds 4M bits. With bigfft's dynamic maxParallelFFTDepth (up to 32
	// branches + work-stealing, gated by minDeepParallelWords=4096), operands
	// in (1M, 4M] bits (F(10M) steps at 1.74M..3.47M bits) fit in L3 and gain
	// 5-14% from overlapping two transforms, whereas above 4M bits (F(100M)
	// through F(10B)) a single transform saturates all 24 cores internally and
	// outer parallelism degrades both latency and RSS by duplicating bump and
	// PolValues buffers (PERF-01, PERF-04, PERF-05).
	ParallelFFTMaxBits = 4_000_000
)

// ─────────────────────────────────────────────────────────────────────────────
// Progress Reporting Constants
// ─────────────────────────────────────────────────────────────────────────────

const (
	// FibonacciGrowthFactor is log2(phi), where phi ≈ 1.618 (golden ratio).
	// Used to estimate bit length of F(n).
	//
	// Defined in internal/fibonacci/fibmath, a leaf that both this package and
	// internal/fibonacci/memory import: memory cannot import this package,
	// which imports it, so the shared literal has to live below both (audit
	// TYP-04). Kept as an alias here so existing references and the exported
	// name are unchanged.
	FibonacciGrowthFactor = fibmath.GrowthFactor
)

const (
	// FFTCacheMaxBytesFactor is the byte budget configureFFTCache gives the global
	// transform cache, as a multiple of the byte size of F(n) (audit M-08).
	//
	// Sized to hold one calculation's transforms: the matrix path — the only
	// production path that reaches the cache — retained 20 entries of about twice
	// the operand each at F(10M), i.e. roughly 40x. 48x leaves headroom without
	// letting the cache grow to the ~256x its entry cap alone would permit.
	//
	// Do not tighten it without re-running the ADR-0009 R4 protocol: 4x was
	// measured at MatrixExp/10M +22% sec/op and +137% allocs/op and rejected.
	FFTCacheMaxBytesFactor = 48

	// FFTCacheMaxBytesCap bounds the global transform cache byte budget for
	// huge indices (n >= ~125M) so configureFFTCache never allows multi-gigabyte
	// cache retention or overflows 48*fibBytes (PERF-03, ANOM-03). Mirrors
	// cacheMaxBytes in internal/fibonacci/memory/budget.go.
	FFTCacheMaxBytesCap = 512 << 20
)
