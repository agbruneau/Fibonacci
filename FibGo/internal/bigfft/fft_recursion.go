// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the radix-2 recursion that upstream's fourier runs as a
// closure (idxShift and ω2shift, the size 0 and 1 base cases, the split of
// dst into halves, and the ShiftHalf/Sub/Add butterfly that rebuilds P from
// Q1 and Q2).
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): the closure became fourierRecursiveUnified with
// error returns; parallel recursion bounded by a NumCPU semaphore, with
// worker panic capture and re-propagation (ADR-0002); tunable parallelism
// thresholds (FFTParallelismConfig); parallel butterfly reconstruction
// (executeReconstruction).

package bigfft

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

// concurrencySemaphore is a buffered channel used to limit the number of
// concurrent goroutines in the FFT recursion.
var concurrencySemaphore chan struct{}
var concurrencyOnce sync.Once

// getSemaphore returns the global concurrency semaphore for FFT recursion,
// initializing it to runtime.NumCPU() on the first call. This is independent
// from the Fibonacci-level task semaphore (fibonacci/common.go), which is
// sized runtime.GOMAXPROCS(0), not NumCPU.
// See getTaskSemaphore documentation for interaction details.
func getSemaphore() chan struct{} {
	concurrencyOnce.Do(func() {
		concurrencySemaphore = make(chan struct{}, runtime.NumCPU())
	})
	return concurrencySemaphore
}

// parallelFFTRecursionThreshold is the minimum size (in bits of k, where K=2^k)
// for which FFT recursion should be parallelized. Below this threshold, the
// overhead of goroutine creation exceeds the benefits of parallelism.
//
// Held in an atomic.Uint64 to ensure thread-safe runtime updates via
// SetFFTParallelismConfig while hot-path readers stay lock-free.
var parallelFFTRecursionThreshold atomic.Uint64

// maxParallelFFTDepth limits the maximum depth of parallel recursion to avoid
// excessive goroutine creation. Once this depth is reached, recursion continues
// sequentially. See parallelFFTRecursionThreshold for the concurrency contract.
var maxParallelFFTDepth atomic.Uint64

func init() {
	parallelFFTRecursionThreshold.Store(4)
	maxParallelFFTDepth.Store(3)
}

// GetParallelFFTRecursionThreshold returns the current parallel-recursion
// activation threshold. Hot-path readers within bigfft must call this accessor.
func GetParallelFFTRecursionThreshold() uint { return uint(parallelFFTRecursionThreshold.Load()) }

// GetMaxParallelFFTDepth returns the current maximum parallel recursion depth.
func GetMaxParallelFFTDepth() uint { return uint(maxParallelFFTDepth.Load()) }

// FFTParallelismConfig holds the configurable FFT parallelism thresholds.
type FFTParallelismConfig struct {
	// RecursionThreshold is the minimum FFT size (as log2) for parallel recursion.
	RecursionThreshold uint
	// MaxDepth is the maximum depth of parallel recursion.
	MaxDepth uint
}

// SetFFTParallelismConfig updates the FFT parallelism thresholds atomically.
// Concurrent readers observe either the pre- or post-update value, never a
// torn write. Test-only in practice (same status as SetFFTThreshold): no
// production caller exists — the hot path reads the private atomics via
// GetParallelFFTRecursionThreshold/GetMaxParallelFFTDepth, and calibration
// never calls this (audit Fable5 DEAD-09).
func SetFFTParallelismConfig(config FFTParallelismConfig) {
	if config.RecursionThreshold > 0 {
		parallelFFTRecursionThreshold.Store(uint64(config.RecursionThreshold))
	}
	if config.MaxDepth > 0 {
		maxParallelFFTDepth.Store(uint64(config.MaxDepth))
	}
}

// GetFFTParallelismConfig returns the current FFT parallelism configuration.
// Test-only in practice, like its Set twin (audit Fable5 DEAD-09).
func GetFFTParallelismConfig() FFTParallelismConfig {
	return FFTParallelismConfig{
		RecursionThreshold: GetParallelFFTRecursionThreshold(),
		MaxDepth:           GetMaxParallelFFTDepth(),
	}
}

// fourierRecursiveUnified is the unified recursive FFT function that works with
// any tempAllocator implementation. This eliminates code duplication between
// pool-based and bump-allocator-based variants.
//
// Parameters:
//   - dst: destination slice for FFT results
//   - src: source slice of fermat numbers
//   - backward: true for inverse transform
//   - n: coefficient length
//   - k: log2 of FFT size
//   - size: current recursion size
//   - depth: current recursion depth
//   - tmp, tmp2: temporary buffers for this goroutine
//
// The recursion takes no allocator (audit L-06). A tempAllocator parameter
// would only ever be handed to its own recursive calls: the parallel branch
// deliberately draws from defaultPoolAllocator, because BumpAllocator is not
// thread-safe, and the sequential branch reuses the caller's tmp/tmp2. Such a
// parameter would make fourierWithBump appear to thread its bump allocator
// through the whole transform while the allocator allocates nothing below the
// two initial buffers.
//
//nolint:gocognit // FFT recursion dispatch: sequential branch + parallel branch (non-blocking token) with worker panic capture/re-propagation (ADR-0002); splitting it would obscure the hot path. Behavior pinned by TestFourierRecursive*/golden.
func fourierRecursiveUnified(dst, src []fermat, backward bool, n int, k, size, depth uint, tmp, tmp2 fermat) error {
	idxShift := k - size
	ω2shift := (4 * n * _W) >> size
	if backward {
		ω2shift = -ω2shift
	}

	// Validation
	if len(src[0]) != n+1 || len(dst[0]) != n+1 {
		return fmt.Errorf("FFT recursion validation failed: len(src[0])=%d, len(dst[0])=%d, expected n+1=%d", len(src[0]), len(dst[0]), n+1)
	}

	// Base cases
	switch size {
	case 0:
		copy(dst[0], src[0])
		return nil
	case 1:
		dst[0].Add(src[0], src[1<<idxShift])
		dst[1].Sub(src[0], src[1<<idxShift])
		return nil
	}

	// Split destination vectors in halves
	dst1 := dst[:1<<(size-1)]
	dst2 := dst[1<<(size-1):]

	// Try to acquire token for parallelism
	// We only try to parallelize if the size is large enough to justify overhead
	// and we haven't exceeded the maximum parallelism depth
	if size >= GetParallelFFTRecursionThreshold() && depth < GetMaxParallelFFTDepth() {
		select {
		case getSemaphore() <- struct{}{}:
			// Got token, run second half in parallel
			var wg sync.WaitGroup
			wg.Add(1)
			var errAsync error
			panicCh := make(chan any, 1)
			go func() {
				defer wg.Done()
				defer func() { <-getSemaphore() }()
				defer func() {
					if r := recover(); r != nil {
						select {
						case panicCh <- r:
						default:
						}
					}
				}()

				// Allocate new temps for this branch using the allocator
				// For parallel goroutines, we always use pool to avoid race conditions
				// on non-thread-safe bump allocators
				t1, cleanup1 := defaultPoolAllocator.allocFermatTemp(n)
				t2, cleanup2 := defaultPoolAllocator.allocFermatTemp(n)
				defer cleanup1()
				defer cleanup2()

				errAsync = fourierRecursiveUnified(dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, t1, t2)
			}()

			// Run first half in current thread with current temps. The call is
			// wrapped so a panic here still lets wg.Wait() run below instead of
			// unwinding straight past it — otherwise the async worker could still
			// be reading/writing pooled buffers (tmp/tmp2, dst2) when this
			// goroutine's defers recycle them (FFT-02).
			var rSync any
			var errSync error
			func() {
				defer func() { rSync = recover() }()
				errSync = fourierRecursiveUnified(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2)
			}()

			wg.Wait()
			if rSync != nil {
				panic(rSync)
			}
			select {
			case r := <-panicCh:
				panic(r)
			default:
			}
			if errAsync != nil {
				return errAsync
			}
			if errSync != nil {
				return errSync
			}
			return executeReconstruction(dst1, dst2, ω2shift, tmp, tmp2)
		default:
			// Fallthrough to sequential
		}
	}

	// Recursive calls (Sequential)
	if err := fourierRecursiveUnified(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2); err != nil {
		return err
	}
	if err := fourierRecursiveUnified(dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, tmp, tmp2); err != nil {
		return err
	}
	return executeReconstruction(dst1, dst2, ω2shift, tmp, tmp2)
}

// reconstructionMinParallelWords gates the parallel butterfly path: below
// this span (len(dst1) * coefficient words) goroutine dispatch costs more
// than the linear Shift/Sub/Add work it spreads. The butterflies of the
// top one or two recursion levels of a large transform sit above it; every
// level of a small transform stays sequential. Tuned by paired end-to-end
// benchmarks on a 24-thread host (2026-06).
const reconstructionMinParallelWords = 1 << 16

// reconstructRange applies the radix-2 butterfly step over indices [lo, hi)
// using the caller's scratch buffers tmp and tmp2. Extracted to package scope
// so executeReconstruction does not allocate a heap-escaping closure on every
// recursive level, eliminating the dominant object-allocation source on the
// sequential FFT path (PERF-02, ANOM-04).
func reconstructRange(dst1, dst2 []fermat, lo, hi, omega2shift int, tmp, tmp2 fermat) {
	if lo == 0 && hi > 0 {
		// At i == 0 the twiddle factor is theta^0 = 1, so copying dst2[0]
		// directly skips ShiftHalf, Shift, and norm on every recursion node
		// (PERF-04, ANOM-09).
		copy(tmp, dst2[0])
		dst2[0].Sub(dst1[0], tmp)
		dst1[0].Add(dst1[0], tmp)
		lo = 1
	}
	for i := lo; i < hi; i++ {
		tmp.ShiftHalf(dst2[i], i*omega2shift, tmp2)
		dst2[i].Sub(dst1[i], tmp)
		dst1[i].Add(dst1[i], tmp)
	}
}

// reconstructWorker executes one butterfly chunk on a worker goroutine with
// pooled scratch buffers and forwards panics to panicCh for re-propagation on
// the calling goroutine (ADR-0002). Defined at package scope rather than as a
// closure inside executeReconstruction so executeReconstruction stays free of
// heap-escaping function literals (PERF-02, ANOM-04).
func reconstructWorker(dst1, dst2 []fermat, lo, hi, omega2shift, n int, sem chan struct{}, wg *sync.WaitGroup, panicCh chan any) {
	defer wg.Done()
	defer func() { <-sem }()
	defer func() {
		if r := recover(); r != nil {
			select {
			case panicCh <- r:
			default:
			}
		}
	}()
	t1, cleanup1 := defaultPoolAllocator.allocFermatTemp(n)
	t2, cleanup2 := defaultPoolAllocator.allocFermatTemp(n)
	defer cleanup1()
	defer cleanup2()
	reconstructRange(dst1, dst2, lo, hi, omega2shift, t1, t2)
}

// executeReconstruction applies the butterfly reconstruction step, combining
// the two halves of the FFT transform using the twiddle factor shift.
//
// Each index i touches only dst1[i]/dst2[i], so for large spans the loop is
// chunked across goroutines bounded by the global FFT semaphore with a
// non-blocking acquire (same contract as fourierRecursiveUnified and
// runPointwise — no token means the chunk runs on the calling goroutine,
// so no deadlock against other token holders is possible). Parallel
// workers draw their tmp/tmp2 scratch from the pool allocator; the caller's
// tmp/tmp2 stay reserved for the chunks that run on the calling goroutine.
// Worker panics are re-panicked on the calling goroutine (ADR-0002).
func executeReconstruction(dst1, dst2 []fermat, ω2shift int, tmp, tmp2 fermat) error {
	if len(dst1)*len(tmp) < reconstructionMinParallelWords || runtime.NumCPU() == 1 {
		reconstructRange(dst1, dst2, 0, len(dst1), ω2shift, tmp, tmp2)
		return nil
	}

	workers := runtime.NumCPU()
	if workers > len(dst1) {
		workers = len(dst1)
	}
	chunk := (len(dst1) + workers - 1) / workers
	n := len(tmp) - 1

	sem := getSemaphore()
	var wg sync.WaitGroup
	panicCh := make(chan any, 1)

	// Chunk 0 is reserved for the calling goroutine (run below with the
	// caller's temps); the rest spawn when a semaphore token is free.
	for lo := chunk; lo < len(dst1); lo += chunk {
		hi := lo + chunk
		if hi > len(dst1) {
			hi = len(dst1)
		}
		select {
		case sem <- struct{}{}:
			wg.Add(1)
			go reconstructWorker(dst1, dst2, lo, hi, ω2shift, n, sem, &wg, panicCh)
		default:
			reconstructRange(dst1, dst2, lo, hi, ω2shift, tmp, tmp2)
		}
	}

	hi := chunk
	if hi > len(dst1) {
		hi = len(dst1)
	}
	// Chunk 0 runs wrapped so a panic here still lets wg.Wait() run below
	// instead of unwinding straight past it — otherwise a spawned worker could
	// still be reading/writing dst1/dst2 when the caller returns (FFT-02).
	var rSync any
	func() {
		defer func() { rSync = recover() }()
		reconstructRange(dst1, dst2, 0, hi, ω2shift, tmp, tmp2)
	}()

	wg.Wait()
	if rSync != nil {
		panic(rSync)
	}
	select {
	case r := <-panicCh:
		panic(r)
	default:
	}
	return nil
}

// fourierRecursive enters the recursion at depth 0; the descent itself is
// handled by fourierRecursiveUnified.
func fourierRecursive(dst, src []fermat, backward bool, n int, k, size uint, tmp, tmp2 fermat) error {
	return fourierRecursiveUnified(dst, src, backward, n, k, size, 0, tmp, tmp2)
}
