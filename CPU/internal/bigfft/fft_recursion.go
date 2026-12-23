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
// error returns; parallel recursion bounded by a GOMAXPROCS semaphore with
// dynamic depth scaling, radix-4 base case, zero-allocation worker panic
// capture and re-propagation (ADR-0002); tunable parallelism thresholds
// (FFTParallelismConfig); dynamic work-stealing parallel butterfly
// reconstruction (executeReconstruction); and a zero-overhead sequential path
// (fourierSequential) for small inner Fermat transforms.

package bigfft

import (
	"context"
	"fmt"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
)

// bindCancelToken binds ctx to a per-call atomic.Bool using context.AfterFunc
// without spawning a watcher goroutine (avoiding ADR-0006's global clear-race).
// Returns (nil, noop, nil) with zero allocations for nil or non-cancelable ctx.
func bindCancelToken(ctx context.Context) (flag *atomic.Bool, stop func(), err error) {
	if ctx == nil || ctx.Done() == nil {
		return nil, func() {}, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, func() {}, ctxErr
	}
	var canceled atomic.Bool
	stopFn := context.AfterFunc(ctx, func() {
		canceled.Store(true)
	})
	return &canceled, func() { stopFn() }, nil
}

func isCanceled(cancel *atomic.Bool) bool {
	return cancel != nil && cancel.Load()
}

// concurrencySemaphore is a buffered channel limiting concurrent goroutines
// in FFT recursion and parallel loops. Initialized eagerly at init() sized to
// runtime.GOMAXPROCS(0) so container CPU quotas are respected and first-call
// sync.Once allocations never skew AllocsPerRun measurements (ANOM-15).
var (
	concurrencySemaphore chan struct{}
	semInUse             atomic.Int64
)

// getSemaphore returns the global concurrency semaphore for FFT recursion.
func getSemaphore() chan struct{} {
	return concurrencySemaphore
}

// maxFFTWorkers returns the effective worker cap respecting both the current
// GOMAXPROCS setting and the semaphore capacity (ANOM-15).
func maxFFTWorkers() int {
	p := runtime.GOMAXPROCS(0)
	if c := cap(concurrencySemaphore); c < p {
		p = c
	}
	if p < 1 {
		return 1
	}
	return p
}

// tryAcquireFFTToken attempts a non-blocking acquire on sem, short-circuiting
// via an atomic load when internal workers already hold every slot while still
// honoring external direct channel fills used by tests (PERF-16).
func tryAcquireFFTToken(sem chan struct{}) bool {
	if semInUse.Load() >= int64(cap(sem)) {
		return false
	}
	select {
	case sem <- struct{}{}:
		semInUse.Add(1)
		return true
	default:
		return false
	}
}

// releaseFFTToken returns a token acquired via tryAcquireFFTToken.
func releaseFFTToken(sem chan struct{}) {
	<-sem
	semInUse.Add(-1)
}

// parallelFFTRecursionThreshold is the minimum size (in bits of k, where K=2^k)
// for which FFT recursion should be parallelized. Below this threshold, the
// overhead of goroutine creation exceeds the benefits of parallelism.
//
// Held in an atomic.Uint64 to ensure thread-safe runtime updates via
// SetFFTParallelismConfig while hot-path readers stay lock-free.
var parallelFFTRecursionThreshold atomic.Uint64

// maxParallelFFTDepth limits the maximum depth of parallel recursion to avoid
// excessive goroutine creation. Initialized dynamically to
// max(3, ceil(log2(GOMAXPROCS))) so high-core hosts (e.g. 24 threads -> depth 5)
// saturate all cores during FFT descent (PERF-16).
var maxParallelFFTDepth atomic.Uint64

// minDeepParallelWords gates parallel spawns at recursion depth >= 3 so tiny
// transforms stay sequential while large transforms fan out across all cores
// (PERF-16). Depth < 3 retains the historical threshold so small-size
// concurrency/panic tests keep exercising the async branch.
const minDeepParallelWords = 4096

func defaultMaxParallelFFTDepth(procs int) uint {
	if procs <= 1 {
		return 3
	}
	d := uint(bits.Len(uint(procs - 1)))
	if d < 3 {
		return 3
	}
	return d
}

func init() {
	slots := runtime.GOMAXPROCS(0)
	if slots < 1 {
		slots = 1
	}
	concurrencySemaphore = make(chan struct{}, slots)
	parallelFFTRecursionThreshold.Store(4)
	maxParallelFFTDepth.Store(uint64(defaultMaxParallelFFTDepth(slots)))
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
// torn write. Test-only in practice (same status as SetFFTThreshold).
func SetFFTParallelismConfig(config FFTParallelismConfig) {
	if config.RecursionThreshold > 0 {
		parallelFFTRecursionThreshold.Store(uint64(config.RecursionThreshold))
	}
	if config.MaxDepth > 0 {
		maxParallelFFTDepth.Store(uint64(config.MaxDepth))
	}
}

// GetFFTParallelismConfig returns the current FFT parallelism configuration.
func GetFFTParallelismConfig() FFTParallelismConfig {
	return FFTParallelismConfig{
		RecursionThreshold: GetParallelFFTRecursionThreshold(),
		MaxDepth:           GetMaxParallelFFTDepth(),
	}
}

// parallelSteal coordinates dynamic work-stealing across index range [0, total)
// in chunks of block elements. Chunk [0, min(block, total)) is reserved for the
// calling goroutine while up to workers-1 helpers steal remaining blocks
// dynamically, balancing hybrid P-core/E-core topologies while preserving
// ADR-0002 panic propagation and FFT-02 unconditional wg.Wait() (PERF-16).
type parallelSteal struct {
	next     atomic.Int64
	total    int64
	block    int64
	wg       sync.WaitGroup
	panicked atomic.Bool
	cancel   *atomic.Bool
	panicMu  sync.Mutex
	panicVal any
}

var parallelStealPool = sync.Pool{
	New: func() any {
		return &parallelSteal{}
	},
}

func acquireParallelSteal(cancel *atomic.Bool) *parallelSteal {
	ps := parallelStealPool.Get().(*parallelSteal)
	ps.next.Store(0)
	ps.total = 0
	ps.block = 0
	ps.panicked.Store(false)
	ps.cancel = cancel
	ps.panicVal = nil
	return ps
}

func releaseParallelSteal(ps *parallelSteal) {
	ps.cancel = nil
	ps.panicVal = nil
	parallelStealPool.Put(ps)
}

func computeStealBlock(total, workers, wordsPerItem, blocksPerWorker int) int64 {
	minBlock := 1
	if wordsPerItem > 0 && wordsPerItem < 4096 {
		minBlock = 4096 / wordsPerItem
	}
	denom := workers * blocksPerWorker
	if denom < 1 {
		denom = 1
	}
	target := total / denom
	if target < minBlock {
		target = minBlock
	}
	if target > total {
		target = total
	}
	if target < 1 {
		target = 1
	}
	return int64(target)
}

func (ps *parallelSteal) init(total int, block int64) (firstHi, maxHelpers int) {
	ps.total = int64(total)
	ps.block = block
	if block >= ps.total {
		ps.next.Store(ps.total)
		return total, 0
	}
	ps.next.Store(block)
	rem := ps.total - block
	remBlocks := int((rem + block - 1) / block)
	return int(block), remBlocks
}

func (ps *parallelSteal) claim() (lo, hi int, ok bool) {
	if ps.panicked.Load() || isCanceled(ps.cancel) {
		return 0, 0, false
	}
	end := ps.next.Add(ps.block)
	start := end - ps.block
	if start >= ps.total {
		return 0, 0, false
	}
	if end > ps.total {
		end = ps.total
	}
	return int(start), int(end), true
}

func (ps *parallelSteal) recordPanic(r any) {
	ps.panicked.Store(true)
	ps.panicMu.Lock()
	if ps.panicVal == nil {
		ps.panicVal = r
	}
	ps.panicMu.Unlock()
}

func (ps *parallelSteal) finishAndRepanic(rSync any) {
	if rSync != nil {
		ps.recordPanic(rSync)
	}
	ps.wg.Wait()
	if rSync != nil {
		panic(rSync)
	}
	if ps.panicked.Load() {
		ps.panicMu.Lock()
		r := ps.panicVal
		ps.panicMu.Unlock()
		if r != nil {
			panic(r)
		}
	}
}

// fourierBase2 executes the unrolled radix-4 (size == 2) FFT leaf directly,
// eliminating two recursive calls, two validation checks, and redundant
// scratch copies per 4-point leaf (PERF-16).
// Precondition: dst and src do not alias; halfShift = omega2shift / 2.
func fourierBase2(dst, src []fermat, idxShift uint, halfShift int, tmp, tmp2 fermat) {
	step := 1 << idxShift
	x0 := src[0]
	x1 := src[step]
	x2 := src[2*step]
	x3 := src[3*step]

	fermatAddSub(dst[0], dst[1], x0, x2)
	fermatAddSub(tmp, tmp2, x1, x3)

	fermatAddSub(dst[0], dst[2], dst[0], tmp)

	tmp.Shift(tmp2, halfShift)
	fermatAddSub(dst[1], dst[3], dst[1], tmp)
}

// fourierBase2Validate validates the two sub-call entry elements that the
// unrolled size==2 leaf would have validated on size==1 recursive entries.
func fourierBase2Validate(dst, src []fermat, idxShift uint, n int) error {
	step := 1 << idxShift
	if len(src[step]) != n+1 || len(dst[2]) != n+1 {
		return fmt.Errorf("FFT recursion validation failed: len(src[step])=%d, len(dst[2])=%d, expected n+1=%d", len(src[step]), len(dst[2]), n+1)
	}
	return nil
}

// fourierSequential executes the FFT recursion strictly sequentially without
// semaphore probes or goroutine spawning. Used for small inner negacyclic
// Fermat transforms where K*(n+1) sits well below parallel thresholds (PERF-16).
func fourierSequential(dst, src []fermat, backward bool, n int, k, size uint, tmp, tmp2 fermat) error {
	idxShift := k - size
	ω2shift := (4 * n * _W) >> size
	if backward {
		ω2shift = -ω2shift
	}

	if len(src[0]) != n+1 || len(dst[0]) != n+1 {
		return fmt.Errorf("FFT recursion validation failed: len(src[0])=%d, len(dst[0])=%d, expected n+1=%d", len(src[0]), len(dst[0]), n+1)
	}

	switch size {
	case 0:
		copy(dst[0], src[0])
		return nil
	case 1:
		fermatAddSub(dst[0], dst[1], src[0], src[1<<idxShift])
		return nil
	case 2:
		if err := fourierBase2Validate(dst, src, idxShift, n); err != nil {
			return err
		}
		fourierBase2(dst, src, idxShift, ω2shift/2, tmp, tmp2)
		return nil
	}

	dst1 := dst[:1<<(size-1)]
	dst2 := dst[1<<(size-1):]
	if err := fourierSequential(dst1, src, backward, n, k, size-1, tmp, tmp2); err != nil {
		return err
	}
	if err := fourierSequential(dst2, src[1<<idxShift:], backward, n, k, size-1, tmp, tmp2); err != nil {
		return err
	}
	reconstructRange(dst1, dst2, 0, len(dst1), ω2shift, tmp, tmp2)
	return nil
}

// fourierAsyncState bundles the synchronization and return slots for the async
// branch of fourierRecursiveParallelCancel into a single pooled object so
// parallel FFT descent incurs zero per-node heap allocations.
type fourierAsyncState struct {
	wg       sync.WaitGroup
	errAsync error
	rAsync   any
}

var fourierAsyncPool = sync.Pool{
	New: func() any {
		return &fourierAsyncState{}
	},
}

func fourierAsyncWorker(st *fourierAsyncState, dst2, src2 []fermat, backward bool, n int, k, size, depth uint, sem chan struct{}, cancel *atomic.Bool) {
	defer st.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			st.rAsync = r
		}
	}()

	fp1, t1 := acquireFermatUnsafePtr(n + 1)
	fp2, t2 := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(fp1)
	defer releaseFermatPtr(fp2)

	st.errAsync = fourierRecursiveUnifiedCancel(dst2, src2, backward, n, k, size, depth, t1, t2, cancel)
}

// fourierRecursiveParallelCancel executes the two recursive halves concurrently
// using one already-acquired semaphore token, unconditionally joining the
// worker before re-propagating any panic (ADR-0002, FFT-02).
func fourierRecursiveParallelCancel(dst1, dst2, src []fermat, backward bool, n int, k, size, depth, idxShift uint, ω2shift int, tmp, tmp2 fermat, sem chan struct{}, cancel *atomic.Bool) error {
	st := fourierAsyncPool.Get().(*fourierAsyncState)
	st.errAsync = nil
	st.rAsync = nil
	st.wg.Add(1)
	go fourierAsyncWorker(st, dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, sem, cancel)

	var rSync any
	var errSync error
	func() {
		defer func() { rSync = recover() }()
		errSync = fourierRecursiveUnifiedCancel(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2, cancel)
	}()

	st.wg.Wait()
	errAsync := st.errAsync
	rAsync := st.rAsync
	st.errAsync = nil
	st.rAsync = nil
	fourierAsyncPool.Put(st)

	if rSync != nil {
		panic(rSync)
	}
	if rAsync != nil {
		panic(rAsync)
	}
	if errAsync != nil {
		return errAsync
	}
	if errSync != nil {
		return errSync
	}
	return executeReconstructionCancel(dst1, dst2, ω2shift, tmp, tmp2, cancel)
}

// fourierRecursiveUnifiedCancel executes the recursive FFT with an optional
// per-call cancellation token checked at coarse recursion nodes (size >= 4) and
// work-stealing reconstruction boundaries (zero overhead on butterfly loops).
func fourierRecursiveUnifiedCancel(dst, src []fermat, backward bool, n int, k, size, depth uint, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	if size >= 4 && isCanceled(cancel) {
		return context.Canceled
	}
	idxShift := k - size
	ω2shift := (4 * n * _W) >> size
	if backward {
		ω2shift = -ω2shift
	}

	if len(src[0]) != n+1 || len(dst[0]) != n+1 {
		return fmt.Errorf("FFT recursion validation failed: len(src[0])=%d, len(dst[0])=%d, expected n+1=%d", len(src[0]), len(dst[0]), n+1)
	}

	switch size {
	case 0:
		copy(dst[0], src[0])
		return nil
	case 1:
		fermatAddSub(dst[0], dst[1], src[0], src[1<<idxShift])
		return nil
	case 2:
		if err := fourierBase2Validate(dst, src, idxShift, n); err != nil {
			return err
		}
		fourierBase2(dst, src, idxShift, ω2shift/2, tmp, tmp2)
		return nil
	}

	dst1 := dst[:1<<(size-1)]
	dst2 := dst[1<<(size-1):]

	// Depth >= 3 requires a minimum subtree word span so small transforms stay
	// sequential while large transforms fan out across all cores (PERF-16).
	allowParallel := size >= GetParallelFFTRecursionThreshold() && depth < GetMaxParallelFFTDepth()
	if allowParallel && depth >= 3 && (1<<size)*(n+1) < minDeepParallelWords {
		allowParallel = false
	}
	if allowParallel {
		if sem := getSemaphore(); tryAcquireFFTToken(sem) {
			return fourierRecursiveParallelCancel(dst1, dst2, src, backward, n, k, size, depth, idxShift, ω2shift, tmp, tmp2, sem, cancel)
		}
	}

	if err := fourierRecursiveUnifiedCancel(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2, cancel); err != nil {
		return err
	}
	if err := fourierRecursiveUnifiedCancel(dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, tmp, tmp2, cancel); err != nil {
		return err
	}
	return executeReconstructionCancel(dst1, dst2, ω2shift, tmp, tmp2, cancel)
}

// reconstructionMinParallelWords gates the parallel butterfly path: below
// this span (len(dst1) * coefficient words) goroutine dispatch costs more
// than the linear Shift/Sub/Add work it spreads.
const reconstructionMinParallelWords = 1 << 16

// reconstructRange applies the radix-2 butterfly step over indices [lo, hi)
// using the caller's scratch buffers tmp and tmp2. Specializes even
// omega2shift to call Shift directly without ShiftHalf dispatch (PERF-16).
func reconstructRange(dst1, dst2 []fermat, lo, hi, omega2shift int, tmp, tmp2 fermat) {
	if lo == 0 && hi > 0 {
		// At i == 0 the twiddle factor is theta^0 = 1, so copying dst2[0]
		// directly skips ShiftHalf, Shift, and norm on every recursion node
		// (PERF-04, ANOM-09).
		copy(tmp, dst2[0])
		fermatAddSub(dst1[0], dst2[0], dst1[0], tmp)
		lo = 1
	}
	if omega2shift&1 == 0 {
		halfShift := omega2shift / 2
		for i := lo; i < hi; i++ {
			tmp.Shift(dst2[i], i*halfShift)
			fermatAddSub(dst1[i], dst2[i], dst1[i], tmp)
		}
		return
	}
	for i := lo; i < hi; i++ {
		tmp.ShiftHalf(dst2[i], i*omega2shift, tmp2)
		fermatAddSub(dst1[i], dst2[i], dst1[i], tmp)
	}
}

// reconstructStealWorker steals butterfly blocks from ps on a worker goroutine
// with zero-boxing pooled scratch buffers and forwards panics safely
// (ADR-0002, PERF-16).
func reconstructStealWorker(dst1, dst2 []fermat, omega2shift, n int, sem chan struct{}, ps *parallelSteal) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	fp1, t1 := acquireFermatUnsafePtr(n + 1)
	fp2, t2 := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(fp1)
	defer releaseFermatPtr(fp2)

	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		reconstructRange(dst1, dst2, lo, hi, omega2shift, t1, t2)
	}
}

// executeReconstruction applies the butterfly reconstruction step, combining
// the two halves of the FFT transform using the twiddle factor shift.
// Uses dynamic atomic work-stealing across maxFFTWorkers() so hybrid P/E-core
// hosts stay balanced without deadlocking when getSemaphore() is saturated
// (PERF-16, ANOM-15).
func executeReconstruction(dst1, dst2 []fermat, ω2shift int, tmp, tmp2 fermat) error {
	return executeReconstructionCancel(dst1, dst2, ω2shift, tmp, tmp2, nil)
}

func executeReconstructionCancel(dst1, dst2 []fermat, ω2shift int, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	if isCanceled(cancel) {
		return context.Canceled
	}
	total := len(dst1)
	workers := maxFFTWorkers()
	if total*len(tmp) < reconstructionMinParallelWords || workers <= 1 {
		reconstructRange(dst1, dst2, 0, total, ω2shift, tmp, tmp2)
		if isCanceled(cancel) {
			return context.Canceled
		}
		return nil
	}
	if workers > total {
		workers = total
	}
	n := len(tmp) - 1
	block := computeStealBlock(total, workers, len(tmp), 6)

	ps := acquireParallelSteal(cancel)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(total, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for w := 0; w < helpers; w++ {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go reconstructStealWorker(dst1, dst2, ω2shift, n, sem, ps)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		if !isCanceled(cancel) {
			reconstructRange(dst1, dst2, 0, firstHi, ω2shift, tmp, tmp2)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			reconstructRange(dst1, dst2, lo, hi, ω2shift, tmp, tmp2)
		}
	}()

	ps.finishAndRepanic(rSync)
	if isCanceled(cancel) {
		return context.Canceled
	}
	return nil
}

// fourierRecursive enters the recursion at depth 0; the descent itself is
// handled by fourierRecursiveUnified.
func fourierRecursive(dst, src []fermat, backward bool, n int, k, size uint, tmp, tmp2 fermat) error {
	return fourierRecursiveUnifiedCancel(dst, src, backward, n, k, size, 0, tmp, tmp2, nil)
}
