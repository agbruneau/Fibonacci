// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the radix-2 recursion (idxShift and omega2shift, base
// cases, split of dst into halves, and ShiftHalf/Sub/Add butterfly).
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): Engine-owned worker budget and pools without
// global state, radix-4 base leaf, work-stealing butterfly, worker-only
// panic capture, and sequential fast path.

package arith

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

const (
	parallelFFTRecursionThreshold  = 4
	minDeepParallelWords           = 4096
	reconstructionMinParallelWords = 1 << 16
)

func isCanceled(cancel *atomic.Bool) bool {
	return cancel != nil && cancel.Load()
}

type nttJobKind uint8

const (
	nttJobColFwd nttJobKind = iota
	nttJobColFwdPair
	nttJobRowSqr
	nttJobRowFwd
	nttJobRowFwdMulInv
	nttJobRowFwdBothMulInv
	nttJobColInv
	nttJobStoreR1
	nttJobGarnerStage1
	nttJobGarnerCarry1
)

type nttJobDesc struct {
	kind    nttJobKind
	eng     *Engine
	plan    *nttPlan
	buf1    []uint64
	buf2    []uint64
	src     []uint64
	src2    []uint64
	carryLo []uint64
	carryHi []uint64
	outLen  int
	tileLen int
}

type parallelSteal struct {
	next       atomic.Int64
	total      int64
	block      int64
	wg         sync.WaitGroup
	panicked   atomic.Bool
	cancel     *atomic.Bool
	panicMu    sync.Mutex
	panicVal   any
	firstErr   error
	job        nttJobDesc
	workerLoop func()
}

func (p *scratchPools) acquireParallelSteal(cancel *atomic.Bool) *parallelSteal {
	var ps *parallelSteal
	if p != nil {
		if raw := p.parallelStealPool.Get(); raw != nil {
			if cached, ok := raw.(*parallelSteal); ok && cached != nil {
				ps = cached
			}
		}
	}
	if ps == nil {
		ps = &parallelSteal{}
		ps.workerLoop = func() { nttJobWorker(ps) }
	}
	ps.next.Store(0)
	ps.total = 0
	ps.block = 0
	ps.panicked.Store(false)
	ps.cancel = cancel
	ps.panicVal = nil
	ps.firstErr = nil
	ps.job = nttJobDesc{}
	return ps
}

func (p *scratchPools) releaseParallelSteal(ps *parallelSteal) {
	if p == nil || ps == nil {
		return
	}
	ps.cancel = nil
	ps.panicVal = nil
	ps.firstErr = nil
	ps.job = nttJobDesc{}
	p.parallelStealPool.Put(ps)
}

func computeStealBlock(total, workers, wordsPerItem, blocksPerWorker int) int64 {
	minBlock := 1
	if wordsPerItem > 0 && wordsPerItem < 4096 {
		minBlock = 4096 / wordsPerItem
	}
	denom := max(1, workers*blocksPerWorker)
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

func (ps *parallelSteal) recordErr(err error) {
	if err == nil {
		return
	}
	ps.panicMu.Lock()
	if ps.firstErr == nil {
		ps.firstErr = err
	}
	ps.panicMu.Unlock()
}

func (ps *parallelSteal) recordPanic(r any) {
	ps.panicked.Store(true)
	ps.panicMu.Lock()
	if ps.panicVal == nil {
		ps.panicVal = r
	}
	ps.panicMu.Unlock()
}

type fourierAsyncState struct {
	wg       sync.WaitGroup
	errAsync error
	rAsync   any
}

func (st *fourierAsyncState) waitAndRelease(pools *scratchPools) {
	st.wg.Wait()
	pools.releaseFourierAsyncState(st)
}

func (ps *parallelSteal) waitAndRelease(pools *scratchPools) {
	ps.wg.Wait()
	pools.releaseParallelSteal(ps)
}

func (ps *parallelSteal) workerResult() (panicVal any, err error) {
	ps.wg.Wait()
	ps.panicMu.Lock()
	panicVal = ps.panicVal
	err = ps.firstErr
	ps.panicMu.Unlock()
	return panicVal, err
}

func (p *scratchPools) acquireFourierAsyncState() *fourierAsyncState {
	var st *fourierAsyncState
	if p != nil {
		if raw := p.fourierAsyncPool.Get(); raw != nil {
			if cached, ok := raw.(*fourierAsyncState); ok && cached != nil {
				st = cached
			}
		}
	}
	if st == nil {
		st = &fourierAsyncState{}
	}
	st.errAsync = nil
	st.rAsync = nil
	return st
}

func (p *scratchPools) releaseFourierAsyncState(st *fourierAsyncState) {
	if p == nil || st == nil {
		return
	}
	st.errAsync = nil
	st.rAsync = nil
	p.fourierAsyncPool.Put(st)
}

func fourierBase2(dst, src []fermat, idxShift, halfShift int, tmp, tmp2 fermat, ops *arithKernelTable) {
	step := 1 << idxShift
	fermatAddSub(dst[0], dst[1], src[0], src[2*step], ops)
	fermatAddSub(tmp, tmp2, src[step], src[3*step], ops)
	fermatAddSub(dst[0], dst[2], dst[0], tmp, ops)
	tmp.Shift(tmp2, halfShift)
	fermatAddSub(dst[1], dst[3], dst[1], tmp, ops)
}

func fourierBase(dst, src []fermat, n, idxShift, size, omega2shift int, tmp, tmp2 fermat, ops *arithKernelTable) error {
	if len(src[0]) != n+1 || len(dst[0]) != n+1 {
		return fmt.Errorf("%w: len(src[0])=%d len(dst[0])=%d want %d", ErrShapeMismatch, len(src[0]), len(dst[0]), n+1)
	}
	switch size {
	case 0:
		copy(dst[0], src[0])
		return nil
	case 1:
		fermatAddSub(dst[0], dst[1], src[0], src[1<<idxShift], ops)
		return nil
	case 2:
		step := 1 << idxShift
		if len(src[step]) != n+1 || len(dst[2]) != n+1 {
			return fmt.Errorf("%w: len(src[step])=%d len(dst[2])=%d want %d", ErrShapeMismatch, len(src[step]), len(dst[2]), n+1)
		}
		fourierBase2(dst, src, idxShift, omega2shift/2, tmp, tmp2, ops)
		return nil
	default:
		return ErrInvalidFFTParams
	}
}

func (e *Engine) fourierSequential(dst, src []fermat, backward bool, n, k, size int, tmp, tmp2 fermat) error {
	if size < 0 || size > k {
		return ErrInvalidFFTParams
	}
	idxShift := k - size
	omega2shift := (4 * n * limbBits) >> size
	if backward {
		omega2shift = -omega2shift
	}
	if size <= 2 {
		return fourierBase(dst, src, n, idxShift, size, omega2shift, tmp, tmp2, &e.arithOps)
	}

	half := 1 << (size - 1)
	dst1 := dst[:half]
	dst2 := dst[half:]
	if err := e.fourierSequential(dst1, src, backward, n, k, size-1, tmp, tmp2); err != nil {
		return err
	}
	if err := e.fourierSequential(dst2, src[1<<idxShift:], backward, n, k, size-1, tmp, tmp2); err != nil {
		return err
	}
	reconstructRange(dst1, dst2, 0, len(dst1), omega2shift, tmp, tmp2, &e.arithOps)
	return nil
}

func (e *Engine) fourierAsyncWorker(st *fourierAsyncState, dst2, src2 []fermat, backward bool, n, k, size, depth int, cancel *atomic.Bool) {
	defer st.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			st.rAsync = r
		}
	}()

	fp1, t1 := e.pools.acquireFermatUnsafePtr(n + 1)
	fp2, t2 := e.pools.acquireFermatUnsafePtr(n + 1)
	defer e.pools.releaseFermatPtr(fp1)
	defer e.pools.releaseFermatPtr(fp2)

	st.errAsync = e.fourierRecursiveUnified(dst2, src2, backward, n, k, size, depth, t1, t2, cancel)
}

func (e *Engine) fourierParallelPair(dst1, dst2, src []fermat, backward bool, n, k, size, depth, idxShift int, tmp, tmp2 fermat, cancel *atomic.Bool) (rAsync any, errSync, errAsync error) {
	st := e.pools.acquireFourierAsyncState()
	defer st.waitAndRelease(e.pools)
	st.wg.Add(1)
	go e.fourierAsyncWorker(st, dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, cancel)

	errSync = e.fourierRecursiveUnified(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2, cancel)
	st.wg.Wait()
	return st.rAsync, errSync, st.errAsync
}

func (e *Engine) fourierRecursiveParallel(dst1, dst2, src []fermat, backward bool, n, k, size, depth, idxShift, omega2shift int, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	rAsync, errSync, errAsync := e.fourierParallelPair(dst1, dst2, src, backward, n, k, size, depth, idxShift, tmp, tmp2, cancel)
	if rAsync != nil {
		panic(rAsync)
	}
	if errAsync != nil {
		return errAsync
	}
	if errSync != nil {
		return errSync
	}
	return e.executeReconstructionCancel(dst1, dst2, omega2shift, tmp, tmp2, cancel)
}

func (e *Engine) fourierRecursiveStep(dst1, dst2, src []fermat, backward bool, n, k, size, depth, idxShift, omega2shift int, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	allowParallel := size >= parallelFFTRecursionThreshold && depth < e.maxParallelFFTDepth
	if allowParallel && depth >= 3 && (1<<size)*(n+1) < minDeepParallelWords {
		allowParallel = false
	}
	if allowParallel && e.TryAcquireWorker() {
		return e.fourierRecursiveParallel(dst1, dst2, src, backward, n, k, size, depth, idxShift, omega2shift, tmp, tmp2, cancel)
	}
	if err := e.fourierRecursiveUnified(dst1, src, backward, n, k, size-1, depth+1, tmp, tmp2, cancel); err != nil {
		return err
	}
	if err := e.fourierRecursiveUnified(dst2, src[1<<idxShift:], backward, n, k, size-1, depth+1, tmp, tmp2, cancel); err != nil {
		return err
	}
	return e.executeReconstructionCancel(dst1, dst2, omega2shift, tmp, tmp2, cancel)
}

func (e *Engine) fourierRecursiveUnified(dst, src []fermat, backward bool, n, k, size, depth int, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	if size < 0 || size > k {
		return ErrInvalidFFTParams
	}
	if size >= 4 && isCanceled(cancel) {
		return context.Canceled
	}
	idxShift := k - size
	omega2shift := (4 * n * limbBits) >> size
	if backward {
		omega2shift = -omega2shift
	}
	if size <= 2 {
		return fourierBase(dst, src, n, idxShift, size, omega2shift, tmp, tmp2, &e.arithOps)
	}
	half := 1 << (size - 1)
	return e.fourierRecursiveStep(dst[:half], dst[half:], src, backward, n, k, size, depth, idxShift, omega2shift, tmp, tmp2, cancel)
}

func reconstructRange(dst1, dst2 []fermat, lo, hi, omega2shift int, tmp, tmp2 fermat, ops *arithKernelTable) {
	if lo == 0 && hi > 0 {
		copy(tmp, dst2[0])
		fermatAddSub(dst1[0], dst2[0], dst1[0], tmp, ops)
		lo = 1
	}
	if omega2shift&1 == 0 {
		halfShift := omega2shift / 2
		for i := lo; i < hi; i++ {
			tmp.Shift(dst2[i], i*halfShift)
			fermatAddSub(dst1[i], dst2[i], dst1[i], tmp, ops)
		}
		return
	}
	for i := lo; i < hi; i++ {
		tmp.ShiftHalf(dst2[i], i*omega2shift, tmp2)
		fermatAddSub(dst1[i], dst2[i], dst1[i], tmp, ops)
	}
}

func (e *Engine) reconstructStealWorker(dst1, dst2 []fermat, omega2shift, n int, ps *parallelSteal) {
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	fp1, t1 := e.pools.acquireFermatUnsafePtr(n + 1)
	fp2, t2 := e.pools.acquireFermatUnsafePtr(n + 1)
	defer e.pools.releaseFermatPtr(fp1)
	defer e.pools.releaseFermatPtr(fp2)

	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		reconstructRange(dst1, dst2, lo, hi, omega2shift, t1, t2, &e.arithOps)
	}
}

func (e *Engine) runReconstructParallel(dst1, dst2 []fermat, total, workers, omega2shift, n int, tmp, tmp2 fermat, cancel *atomic.Bool) any {
	block := computeStealBlock(total, workers, len(tmp), 6)
	ps := e.pools.acquireParallelSteal(cancel)
	defer ps.waitAndRelease(e.pools)

	firstHi, remBlocks := ps.init(total, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go e.reconstructStealWorker(dst1, dst2, omega2shift, n, ps)
	}

	if !isCanceled(cancel) {
		reconstructRange(dst1, dst2, 0, firstHi, omega2shift, tmp, tmp2, &e.arithOps)
	}
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		reconstructRange(dst1, dst2, lo, hi, omega2shift, tmp, tmp2, &e.arithOps)
	}

	r, _ := ps.workerResult()
	return r
}

func (e *Engine) executeReconstructionCancel(dst1, dst2 []fermat, omega2shift int, tmp, tmp2 fermat, cancel *atomic.Bool) error {
	if isCanceled(cancel) {
		return context.Canceled
	}
	total := len(dst1)
	workers := e.Workers()
	if total*len(tmp) < reconstructionMinParallelWords || workers <= 1 {
		reconstructRange(dst1, dst2, 0, total, omega2shift, tmp, tmp2, &e.arithOps)
		if isCanceled(cancel) {
			return context.Canceled
		}
		return nil
	}
	workers = min(workers, total)
	if r := e.runReconstructParallel(dst1, dst2, total, workers, omega2shift, len(tmp)-1, tmp, tmp2, cancel); r != nil {
		panic(r)
	}
	if isCanceled(cancel) {
		return context.Canceled
	}
	return nil
}
