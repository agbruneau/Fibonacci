package arith

import "sync/atomic"

const nttMinParallelElem = 1 << 14

func nttTileStride(rows int) int {
	return rows + nttTilePad
}

func nttBitReverse(a []uint64, rev []int) {
	_ = a[len(rev)-1]
	for i, j := range rev {
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
}

func (e *Engine) nttDIFPow2(a []uint64, tw *nttPow2Twiddles, primeIdx int) {
	if len(tw.topHalfTw) > 0 {
		nttDIFRadix2StageRef(a, len(tw.topHalfTw), tw.topHalfTw, primeIdx)
	}
	for i := range tw.r4Stages {
		st := &tw.r4Stages[i]
		e.nttDIFRadix4(primeIdx, a, st.step, st.tw1, st.tw2, st.tw3, tw.w4)
	}
	e.nttDIFSmall4(primeIdx, a, tw.w4)
}

func (e *Engine) nttDITPow2(a []uint64, tw *nttPow2Twiddles, primeIdx int) {
	e.nttDITSmall4(primeIdx, a, tw.w4)
	for i := len(tw.r4Stages) - 1; i >= 0; i-- {
		st := &tw.r4Stages[i]
		e.nttDITRadix4(primeIdx, a, st.step, st.tw1, st.tw2, st.tw3, tw.w4)
	}
	if len(tw.topHalfTw) > 0 {
		nttDITRadix2StageRef(a, len(tw.topHalfTw), tw.topHalfTw, primeIdx)
	}
}

func (e *Engine) nttRowForward(row []uint64, plan *nttPlan) {
	switch plan.r0 {
	case 3:
		nttRadix3DIFHeadRef(row, plan.m, plan.w3, plan.r3FwdTw[0], plan.r3FwdTw[1], plan.primeIdx)
	case 5:
		nttRadix5DIFHeadRef(row, plan.m, plan.r5Consts, plan.r5FwdTw, plan.primeIdx)
	}
	m := plan.m
	for p := range plan.r0 {
		e.nttDIFPow2(row[p*m:(p+1)*m], &plan.rowFwdTw, plan.primeIdx)
	}
}

func (e *Engine) nttRowInverse(row []uint64, plan *nttPlan) {
	m := plan.m
	for p := range plan.r0 {
		e.nttDITPow2(row[p*m:(p+1)*m], &plan.rowInvTw, plan.primeIdx)
	}
	switch plan.r0 {
	case 3:
		nttRadix3DITTailRef(row, m, plan.w3Inv, plan.r3InvTw[0], plan.r3InvTw[1], plan.primeIdx)
	case 5:
		nttRadix5DITTailRef(row, m, plan.r5Consts, plan.r5InvTw, plan.primeIdx)
	}
}

func nttJobWorker(ps *parallelSteal) {
	job := ps.job
	e := job.eng
	defer ps.wg.Done()
	defer e.ReleaseWorker()
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	var tilePtr *[]uint64
	var tile []uint64
	if job.tileLen > 0 {
		tilePtr, tile = e.pools.acquireWordSliceUnsafePtr(job.tileLen)
		defer e.pools.releaseWordSlicePtr(tilePtr)
	}
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		job.runRange(tile, lo, hi)
	}
}

func (j *nttJobDesc) runRange(tile []uint64, lo, hi int) {
	e := j.eng
	switch j.kind {
	case nttJobColFwd:
		e.nttColForwardStripRange(j.buf1, j.src, j.plan, tile, lo, hi)
	case nttJobColFwdPair:
		e.nttColForwardStripRange(j.buf1, j.src, j.plan, tile, lo, hi)
		e.nttColForwardStripRange(j.buf2, j.src2, j.plan, tile, lo, hi)
	case nttJobRowSqr:
		e.nttRowSqrFusedRange(j.buf1, j.plan, lo, hi)
	case nttJobRowFwd:
		e.nttRowForwardRange(j.buf1, j.plan, lo, hi)
	case nttJobRowFwdMulInv:
		e.nttRowFwdMulInvRange(j.buf1, j.buf2, j.plan, lo, hi)
	case nttJobRowFwdBothMulInv:
		e.nttRowFwdBothMulInvRange(j.buf1, j.buf2, j.plan, lo, hi)
	case nttJobColInv:
		e.nttColInverseStripRange(j.buf1, j.outLen, j.plan, tile, lo, hi)
	case nttJobStoreR1:
		copy(j.buf1[lo:hi], j.src[lo:hi])
	case nttJobGarnerStage1:
		e.garnerStage1(j.buf2[lo:hi], j.buf1[lo:hi], j.src[lo:hi])
	case nttJobGarnerCarry1:
		nttGarnerCarryPass1Range(e, j.buf1, j.buf2, j.src, j.carryLo, j.carryHi, j.outLen, lo, hi)
	}
}

func (e *Engine) runNTTJobSteal(total, workers int, block int64, job nttJobDesc, cancel *atomic.Bool) any {
	ps := e.pools.acquireParallelSteal(cancel)
	defer ps.waitAndRelease(e.pools)

	ps.job = job
	fn := ps.workerLoop
	firstHi, remBlocks := ps.init(total, block)
	helpers := min(workers-1, remBlocks)
	for range helpers {
		if !e.TryAcquireWorker() {
			break
		}
		ps.wg.Add(1)
		go fn()
	}

	var tilePtr *[]uint64
	var tile []uint64
	if job.tileLen > 0 {
		tilePtr, tile = e.pools.acquireWordSliceUnsafePtr(job.tileLen)
		defer e.pools.releaseWordSlicePtr(tilePtr)
	}
	if !isCanceled(cancel) {
		job.runRange(tile, 0, firstHi)
	}
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			break
		}
		job.runRange(tile, lo, hi)
	}
	r, _ := ps.workerResult()
	return r
}

func (e *Engine) runNTTJob(total, wordsPerItem, blocksPerWorker int, job nttJobDesc, cancel *atomic.Bool) {
	if total <= 0 || isCanceled(cancel) {
		return
	}
	job.eng = e
	workers := e.Workers()
	if total*wordsPerItem < nttMinParallelElem || workers <= 1 || total == 1 {
		var tile []uint64
		if job.tileLen > 0 {
			tilePtr, t := e.pools.acquireWordSliceUnsafePtr(job.tileLen)
			defer e.pools.releaseWordSlicePtr(tilePtr)
			tile = t
		}
		job.runRange(tile, 0, total)
		return
	}
	workers = min(workers, total)
	block := computeStealBlock(total, workers, wordsPerItem, blocksPerWorker)
	if r := e.runNTTJobSteal(total, workers, block, job, cancel); r != nil {
		panic(r)
	}
}

func nttGatherStripP1(tile, src []uint64, srcLen, c0, activeRows, stride, cols int) {
	for r := range activeRows {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcLen {
			srcRow := src[rowBase : rowBase+nttColStripWidth]
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = nttReduceWord(srcRow[lane], nttP1)
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcLen {
				tile[lane*stride+r] = nttReduceWord(src[idx], nttP1)
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripP2(tile, src []uint64, srcLen, c0, activeRows, stride, cols int) {
	for r := range activeRows {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcLen {
			srcRow := src[rowBase : rowBase+nttColStripWidth]
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = nttReduceWord(srcRow[lane], nttP2)
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcLen {
				tile[lane*stride+r] = nttReduceWord(src[idx], nttP2)
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripP3(tile, src []uint64, srcLen, c0, activeRows, stride, cols int) {
	for r := range activeRows {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcLen {
			srcRow := src[rowBase : rowBase+nttColStripWidth]
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = toMontP3(srcRow[lane])
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcLen {
				tile[lane*stride+r] = toMontP3(src[idx])
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripFromNat(tile, src []uint64, c0, rows, stride, cols, primeIdx int) {
	srcLen := len(src)
	activeRows := 0
	if c0 < srcLen {
		activeRows = min(rows, (srcLen-c0+cols-1)/cols)
	}
	switch primeIdx {
	case nttPrime1:
		nttGatherStripP1(tile, src, srcLen, c0, activeRows, stride, cols)
	case nttPrime2:
		nttGatherStripP2(tile, src, srcLen, c0, activeRows, stride, cols)
	default:
		nttGatherStripP3(tile, src, srcLen, c0, activeRows, stride, cols)
	}
	if activeRows < rows {
		for lane := range nttColStripWidth {
			clear(tile[lane*stride+activeRows : lane*stride+rows])
		}
	}
}

func nttScatterTwiddleStripP1(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulModP1(tile[lane*stride+r], tw[lane])
			tw[lane] = nttMulModP1(tw[lane], st[lane])
		}
	}
}

func nttScatterTwiddleStripP2(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulModP2(tile[lane*stride+r], tw[lane])
			tw[lane] = nttMulModP2(tw[lane], st[lane])
		}
	}
}

func nttScatterTwiddleStripP3(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = nttEps3 // 2^64 mod nttP3
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulMontP3(tile[lane*stride+r], tw[lane])
			tw[lane] = nttMulMontP3(tw[lane], st[lane])
		}
	}
}

func (e *Engine) nttColForwardStripRange(buf, src []uint64, plan *nttPlan, tile []uint64, lo, hi int) {
	rows := plan.rows
	stride := nttTileStride(rows)
	cols := plan.cols
	pIdx := plan.primeIdx
	for s := lo; s < hi; s++ {
		c0 := s * nttColStripWidth
		nttGatherStripFromNat(tile, src, c0, rows, stride, cols, pIdx)
		for lane := range nttColStripWidth {
			col := tile[lane*stride : lane*stride+rows]
			e.nttDIFPow2(col, &plan.colFwdTw, pIdx)
			nttBitReverse(col, plan.colBitRev)
		}
		switch pIdx {
		case nttPrime1:
			nttScatterTwiddleStripP1(buf, tile, c0, rows, stride, cols, plan.colStepFwd)
		case nttPrime2:
			nttScatterTwiddleStripP2(buf, tile, c0, rows, stride, cols, plan.colStepFwd)
		default:
			nttScatterTwiddleStripP3(buf, tile, c0, rows, stride, cols, plan.colStepFwd)
		}
	}
}

func (e *Engine) nttColForwardStripMined(buf, src []uint64, plan *nttPlan, cancel *atomic.Bool) {
	numStrips := plan.cols / nttColStripWidth
	tileLen := nttColStripWidth * nttTileStride(plan.rows)
	e.runNTTJob(numStrips, nttColStripWidth*plan.rows, 4, nttJobDesc{
		kind:    nttJobColFwd,
		plan:    plan,
		buf1:    buf,
		src:     src,
		tileLen: tileLen,
	}, cancel)
}

func (e *Engine) nttRowSqrFusedRange(buf []uint64, plan *nttPlan, lo, hi int) {
	cols := plan.cols
	pIdx := plan.primeIdx
	for r := lo; r < hi; r++ {
		row := buf[r*cols : (r+1)*cols]
		e.nttRowForward(row, plan)
		e.nttPointwiseSqr(pIdx, row)
		e.nttRowInverse(row, plan)
	}
}

func (e *Engine) nttColForwardPairMined(buf1, buf2, src1, src2 []uint64, plan *nttPlan, cancel *atomic.Bool) {
	numStrips := plan.cols / nttColStripWidth
	tileLen := nttColStripWidth * nttTileStride(plan.rows)
	e.runNTTJob(numStrips, 2*nttColStripWidth*plan.rows, 4, nttJobDesc{
		kind:    nttJobColFwdPair,
		plan:    plan,
		buf1:    buf1,
		buf2:    buf2,
		src:     src1,
		src2:    src2,
		tileLen: tileLen,
	}, cancel)
}

func (e *Engine) nttRowSqrFusedL2(buf []uint64, plan *nttPlan, cancel *atomic.Bool) {
	e.runNTTJob(plan.rows, plan.cols, 4, nttJobDesc{
		kind: nttJobRowSqr,
		plan: plan,
		buf1: buf,
	}, cancel)
}

func (e *Engine) nttRowForwardRange(buf []uint64, plan *nttPlan, lo, hi int) {
	cols := plan.cols
	for r := lo; r < hi; r++ {
		e.nttRowForward(buf[r*cols:(r+1)*cols], plan)
	}
}

func (e *Engine) nttRowForwardL2Cancel(buf []uint64, plan *nttPlan, cancel *atomic.Bool) {
	e.runNTTJob(plan.rows, plan.cols, 4, nttJobDesc{
		kind: nttJobRowFwd,
		plan: plan,
		buf1: buf,
	}, cancel)
}

func (e *Engine) nttRowFwdMulInvRange(buf1, buf2 []uint64, plan *nttPlan, lo, hi int) {
	cols := plan.cols
	pIdx := plan.primeIdx
	for r := lo; r < hi; r++ {
		off := r * cols
		row1 := buf1[off : off+cols]
		row2 := buf2[off : off+cols]
		e.nttRowForward(row2, plan)
		e.nttPointwiseMul(pIdx, row1, row2)
		e.nttRowInverse(row1, plan)
	}
}

func (e *Engine) nttRowFwdMulInvFusedL2(buf1, buf2 []uint64, plan *nttPlan, cancel *atomic.Bool) {
	e.runNTTJob(plan.rows, plan.cols, 4, nttJobDesc{
		kind: nttJobRowFwdMulInv,
		plan: plan,
		buf1: buf1,
		buf2: buf2,
	}, cancel)
}

func (e *Engine) nttRowFwdBothMulInvRange(buf1, buf2 []uint64, plan *nttPlan, lo, hi int) {
	cols := plan.cols
	pIdx := plan.primeIdx
	for r := lo; r < hi; r++ {
		off := r * cols
		row1 := buf1[off : off+cols]
		row2 := buf2[off : off+cols]
		e.nttRowForward(row1, plan)
		e.nttRowForward(row2, plan)
		e.nttPointwiseMul(pIdx, row1, row2)
		e.nttRowInverse(row1, plan)
	}
}

func (e *Engine) nttRowFwdBothMulInvFusedL2(buf1, buf2 []uint64, plan *nttPlan, cancel *atomic.Bool) {
	e.runNTTJob(plan.rows, 2*plan.cols, 4, nttJobDesc{
		kind: nttJobRowFwdBothMulInv,
		plan: plan,
		buf1: buf1,
		buf2: buf2,
	}, cancel)
}

func nttGatherInvTwiddleStripP1(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = nttMulModP1(srcRow[lane], tw[lane])
			tw[lane] = nttMulModP1(tw[lane], st[lane])
		}
	}
}

func nttGatherInvTwiddleStripP2(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = nttMulModP2(srcRow[lane], tw[lane])
			tw[lane] = nttMulModP2(tw[lane], st[lane])
		}
	}
}

func nttGatherInvTwiddleStripP3(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw, st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = nttEps3 // 2^64 mod nttP3
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = nttMulMontP3(srcRow[lane], tw[lane])
			tw[lane] = nttMulMontP3(tw[lane], st[lane])
		}
	}
}

func nttScaleOne(v, invN uint64, primeIdx int) uint64 {
	switch primeIdx {
	case nttPrime1:
		return nttMulModP1(v, invN)
	case nttPrime2:
		return nttMulModP2(v, invN)
	default:
		return nttMulMontP3(v, invN)
	}
}

func nttScaleRow16(dstRow, tile []uint64, r, stride int, invN uint64, primeIdx int) {
	_ = dstRow[nttColStripWidth-1]
	switch primeIdx {
	case nttPrime1:
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulModP1(tile[lane*stride+r], invN)
		}
	case nttPrime2:
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulModP2(tile[lane*stride+r], invN)
		}
	default:
		for lane := range nttColStripWidth {
			dstRow[lane] = nttMulMontP3(tile[lane*stride+r], invN)
		}
	}
}

func nttScaleScatterStrip(buf, tile []uint64, c0, rows, stride, cols, outLen, primeIdx int, invN uint64) {
	activeRows := 0
	if c0 < outLen {
		activeRows = min(rows, (outLen-c0+cols-1)/cols)
	}
	for r := range activeRows {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= outLen {
			nttScaleRow16(buf[rowBase:rowBase+nttColStripWidth], tile, r, stride, invN, primeIdx)
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx >= outLen {
				break
			}
			buf[idx] = nttScaleOne(tile[lane*stride+r], invN, primeIdx)
		}
	}
}

func (e *Engine) nttColInverseStripRange(buf []uint64, outLen int, plan *nttPlan, tile []uint64, lo, hi int) {
	rows := plan.rows
	stride := nttTileStride(rows)
	cols := plan.cols
	pIdx := plan.primeIdx
	for s := lo; s < hi; s++ {
		c0 := s * nttColStripWidth
		switch pIdx {
		case nttPrime1:
			nttGatherInvTwiddleStripP1(tile, buf, c0, rows, stride, cols, plan.colStepInv)
		case nttPrime2:
			nttGatherInvTwiddleStripP2(tile, buf, c0, rows, stride, cols, plan.colStepInv)
		default:
			nttGatherInvTwiddleStripP3(tile, buf, c0, rows, stride, cols, plan.colStepInv)
		}
		for lane := range nttColStripWidth {
			col := tile[lane*stride : lane*stride+rows]
			nttBitReverse(col, plan.colBitRev)
			e.nttDITPow2(col, &plan.colInvTw, pIdx)
		}
		nttScaleScatterStrip(buf, tile, c0, rows, stride, cols, outLen, pIdx, plan.invNScale)
	}
}

func (e *Engine) nttColInverseStripMined(buf []uint64, outLen int, plan *nttPlan, cancel *atomic.Bool) {
	numStrips := plan.cols / nttColStripWidth
	tileLen := nttColStripWidth * nttTileStride(plan.rows)
	e.runNTTJob(numStrips, nttColStripWidth*plan.rows, 4, nttJobDesc{
		kind:    nttJobColInv,
		plan:    plan,
		buf1:    buf,
		outLen:  outLen,
		tileLen: tileLen,
	}, cancel)
}
