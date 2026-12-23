// Package bigfft: 4-step (Bailey) 5-smooth strip-mined L2-fused NTT engine.
// Geometry N = R * C with R = 2^(k/2), M = 2^(k - k/2), C = r0 * M (r0 in {1,3,5}).
// Parallelized via the existing parallelSteal and getSemaphore() machinery.

package bigfft

import (
	"math/big"
	"math/bits"
	"sync/atomic"
)

const (
	nttColStripWidth   = 16
	nttTilePad         = 8 // +64 B (1 cache line) per lane to eliminate L1D 4K-aliasing on power-of-2 rows
	nttMinParallelElem = 1 << 14
)

func nttTileStride(rows int) int {
	return rows + nttTilePad
}

type nttRadix4StageTw struct {
	step int
	tw1  []uint64
	tw2  []uint64
	tw3  []uint64
}

type nttPow2Twiddles struct {
	log2L     uint
	w4        uint64
	topHalfTw []uint64
	r4Stages  []nttRadix4StageTw
}

type nttPlan struct {
	n        int
	r0       int
	k        uint
	primeIdx int
	rows     int
	cols     int
	m        int
	colLog2  uint
	mLog2    uint

	colBitRev []int
	colFwdTw  nttPow2Twiddles
	colInvTw  nttPow2Twiddles
	rowFwdTw  nttPow2Twiddles
	rowInvTw  nttPow2Twiddles

	w3       uint64
	w3Inv    uint64
	r3FwdTw  [2][]uint64
	r3InvTw  [2][]uint64
	r5Consts nttRadix5Consts
	r5FwdTw  [4][]uint64
	r5InvTw  [4][]uint64

	colStepFwd []uint64
	colStepInv []uint64
	invNScale  uint64
}

func buildBitRevTable(log2Len uint) []int {
	length := 1 << log2Len
	rev := make([]int, length)
	shift := uint(bits.UintSize) - log2Len
	for i := range length {
		rev[i] = int(bits.Reverse(uint(i)) >> shift)
	}
	return rev
}

func fillPowerTable(length int, rootStd uint64, primeIdx int) []uint64 {
	tbl := make([]uint64, length)
	cur := uint64(1)
	for i := range length {
		tbl[i] = nttToDomain(cur, primeIdx)
		cur = nttMulModStd(cur, rootStd, primeIdx)
	}
	return tbl
}

func buildPow2Twiddles(log2L uint, omegaLStd uint64, primeIdx int) nttPow2Twiddles {
	w4Std := nttPowMod(omegaLStd, uint64(1)<<(log2L-2), primeIdx)
	res := nttPow2Twiddles{
		log2L: log2L,
		w4:    nttToDomain(w4Std, primeIdx),
	}

	remLog2 := log2L
	curRoot := omegaLStd
	if remLog2&1 != 0 {
		half := 1 << (remLog2 - 1)
		res.topHalfTw = fillPowerTable(half, curRoot, primeIdx)
		curRoot = nttMulModStd(curRoot, curRoot, primeIdx)
		remLog2--
	}

	numR4 := int((remLog2 - 2) / 2)
	if numR4 > 0 {
		res.r4Stages = make([]nttRadix4StageTw, 0, numR4)
	}
	for remLog2 > 2 {
		step := 1 << (remLog2 - 2)
		r2 := nttMulModStd(curRoot, curRoot, primeIdx)
		r3 := nttMulModStd(r2, curRoot, primeIdx)
		res.r4Stages = append(res.r4Stages, nttRadix4StageTw{
			step: step,
			tw1:  fillPowerTable(step, curRoot, primeIdx),
			tw2:  fillPowerTable(step, r2, primeIdx),
			tw3:  fillPowerTable(step, r3, primeIdx),
		})
		curRoot = nttMulModStd(r2, r2, primeIdx)
		remLog2 -= 2
	}
	return res
}

func initRadix3Plan(plan *nttPlan, omegaCStd, omegaCInvStd uint64) {
	m := plan.m
	mU64 := uint64(1) << plan.mLog2
	pIdx := plan.primeIdx
	w3Std := nttPowMod(omegaCStd, mU64, pIdx)
	w3InvStd := nttPowMod(omegaCInvStd, mU64, pIdx)
	plan.w3 = nttToDomain(w3Std, pIdx)
	plan.w3Inv = nttToDomain(w3InvStd, pIdx)

	wC2 := nttMulModStd(omegaCStd, omegaCStd, pIdx)
	wCI2 := nttMulModStd(omegaCInvStd, omegaCInvStd, pIdx)
	plan.r3FwdTw[0] = fillPowerTable(m, omegaCStd, pIdx)
	plan.r3FwdTw[1] = fillPowerTable(m, wC2, pIdx)
	plan.r3InvTw[0] = fillPowerTable(m, omegaCInvStd, pIdx)
	plan.r3InvTw[1] = fillPowerTable(m, wCI2, pIdx)
}

func initRadix5Plan(plan *nttPlan, omegaCStd, omegaCInvStd uint64) {
	m := plan.m
	mU64 := uint64(1) << plan.mLog2
	pIdx := plan.primeIdx
	w5Std := nttPowMod(omegaCStd, mU64, pIdx)
	plan.r5Consts = makeRadix5Consts(w5Std, pIdx)

	curFwd := omegaCStd
	curInv := omegaCInvStd
	for p := range 4 {
		plan.r5FwdTw[p] = fillPowerTable(m, curFwd, pIdx)
		plan.r5InvTw[p] = fillPowerTable(m, curInv, pIdx)
		curFwd = nttMulModStd(curFwd, omegaCStd, pIdx)
		curInv = nttMulModStd(curInv, omegaCInvStd, pIdx)
	}
}

func newNTTPlan(n, r0 int, k uint, primeIdx int) *nttPlan {
	colLog2 := k / 2
	mLog2 := k - colLog2
	rows := 1 << colLog2
	m := 1 << mLog2
	cols := r0 * m

	rowsU64 := uint64(1) << colLog2
	mU64 := uint64(1) << mLog2
	var r0U64 uint64
	if r0 > 0 {
		r0U64 = uint64(r0)
	}
	colsU64 := r0U64 * mU64
	nU64 := rowsU64 * colsU64

	spec := nttPrimes[primeIdx]
	omegaNStd := nttPowMod(spec.g, (spec.p-1)/nU64, primeIdx)
	omegaNInvStd := nttInvMod(omegaNStd, primeIdx)

	omegaRStd := nttPowMod(omegaNStd, colsU64, primeIdx)
	omegaRInvStd := nttPowMod(omegaNInvStd, colsU64, primeIdx)
	omegaCStd := nttPowMod(omegaNStd, rowsU64, primeIdx)
	omegaCInvStd := nttPowMod(omegaNInvStd, rowsU64, primeIdx)
	omegaMStd := nttPowMod(omegaCStd, r0U64, primeIdx)
	omegaMInvStd := nttPowMod(omegaCInvStd, r0U64, primeIdx)

	plan := &nttPlan{
		n:          n,
		r0:         r0,
		k:          k,
		primeIdx:   primeIdx,
		rows:       rows,
		cols:       cols,
		m:          m,
		colLog2:    colLog2,
		mLog2:      mLog2,
		colBitRev:  buildBitRevTable(colLog2),
		colFwdTw:   buildPow2Twiddles(colLog2, omegaRStd, primeIdx),
		colInvTw:   buildPow2Twiddles(colLog2, omegaRInvStd, primeIdx),
		rowFwdTw:   buildPow2Twiddles(mLog2, omegaMStd, primeIdx),
		rowInvTw:   buildPow2Twiddles(mLog2, omegaMInvStd, primeIdx),
		colStepFwd: fillPowerTable(cols, omegaNStd, primeIdx),
		colStepInv: fillPowerTable(cols, omegaNInvStd, primeIdx),
		// For p3 (Montgomery), multiplying a Montgomery value by standard-domain
		// invN performs both scaling by N^(-1) and fromMontP3 in one mulMontP3.
		invNScale: nttInvMod(nU64, primeIdx),
	}
	switch r0 {
	case 3:
		initRadix3Plan(plan, omegaCStd, omegaCInvStd)
	case 5:
		initRadix5Plan(plan, omegaCStd, omegaCInvStd)
	}
	return plan
}

func nttBitReverse(a []uint64, rev []int) {
	_ = a[len(rev)-1]
	for i, j := range rev {
		if i < j {
			a[i], a[j] = a[j], a[i]
		}
	}
}

func nttDIFPow2(a []uint64, tw *nttPow2Twiddles, primeIdx int) {
	if len(tw.topHalfTw) > 0 {
		nttDIFRadix2Stage(a, len(tw.topHalfTw), tw.topHalfTw, primeIdx)
	}
	for i := range tw.r4Stages {
		st := &tw.r4Stages[i]
		nttDIFRadix4Stage(a, st.step, st.tw1, st.tw2, st.tw3, tw.w4, primeIdx)
	}
	nttDIFSmallStages(a, tw.w4, primeIdx)
}

func nttDITPow2(a []uint64, tw *nttPow2Twiddles, primeIdx int) {
	nttDITSmallStages(a, tw.w4, primeIdx)
	for i := len(tw.r4Stages) - 1; i >= 0; i-- {
		st := &tw.r4Stages[i]
		nttDITRadix4Stage(a, st.step, st.tw1, st.tw2, st.tw3, tw.w4, primeIdx)
	}
	if len(tw.topHalfTw) > 0 {
		nttDITRadix2Stage(a, len(tw.topHalfTw), tw.topHalfTw, primeIdx)
	}
}

func nttRowForward(row []uint64, plan *nttPlan) {
	switch plan.r0 {
	case 3:
		nttRadix3DIFHead(row, plan.m, plan.w3, plan.r3FwdTw[0], plan.r3FwdTw[1], plan.primeIdx)
	case 5:
		nttRadix5DIFHead(row, plan.m, plan.r5Consts, plan.r5FwdTw, plan.primeIdx)
	}
	m := plan.m
	for p := range plan.r0 {
		nttDIFPow2(row[p*m:(p+1)*m], &plan.rowFwdTw, plan.primeIdx)
	}
}

func nttRowInverse(row []uint64, plan *nttPlan) {
	m := plan.m
	for p := range plan.r0 {
		nttDITPow2(row[p*m:(p+1)*m], &plan.rowInvTw, plan.primeIdx)
	}
	switch plan.r0 {
	case 3:
		nttRadix3DITTail(row, m, plan.w3Inv, plan.r3InvTw[0], plan.r3InvTw[1], plan.primeIdx)
	case 5:
		nttRadix5DITTail(row, m, plan.r5Consts, plan.r5InvTw, plan.primeIdx)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Parallel work-stealing harness shared by column, row, and Garner passes
// ─────────────────────────────────────────────────────────────────────────────

func nttStealWorker(sem chan struct{}, ps *parallelSteal, run func(lo, hi int)) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		run(lo, hi)
	}
}

func nttParallelRun(total, wordsPerItem, blocksPerWorker int, runWorker func(lo, hi int)) {
	nttParallelRunCancel(total, wordsPerItem, blocksPerWorker, nil, runWorker)
}

func nttParallelRunCancel(total, wordsPerItem, blocksPerWorker int, cancel *atomic.Bool, runWorker func(lo, hi int)) {
	if total <= 0 || isCanceled(cancel) {
		return
	}
	workers := maxFFTWorkers()
	if total*wordsPerItem < nttMinParallelElem || workers <= 1 || total == 1 {
		runWorker(0, total)
		return
	}
	if workers > total {
		workers = total
	}
	block := computeStealBlock(total, workers, wordsPerItem, blocksPerWorker)

	ps := acquireParallelSteal(cancel)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(total, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for range helpers {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go nttStealWorker(sem, ps, runWorker)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		if !isCanceled(cancel) {
			runWorker(0, firstHi)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			runWorker(lo, hi)
		}
	}()
	ps.finishAndRepanic(rSync)
}

func nttTileStealWorker(tileLen int, sem chan struct{}, ps *parallelSteal, run func(tile []uint64, lo, hi int)) {
	defer ps.wg.Done()
	defer releaseFFTToken(sem)
	defer func() {
		if r := recover(); r != nil {
			ps.recordPanic(r)
		}
	}()
	tile := make([]uint64, tileLen)
	for {
		lo, hi, ok := ps.claim()
		if !ok {
			return
		}
		run(tile, lo, hi)
	}
}

func nttParallelWithTileCancel(total, wordsPerItem, tileLen int, cancel *atomic.Bool, run func(tile []uint64, lo, hi int)) {
	if total <= 0 || isCanceled(cancel) {
		return
	}
	workers := maxFFTWorkers()
	if total*wordsPerItem < nttMinParallelElem || workers <= 1 || total == 1 {
		tile := make([]uint64, tileLen)
		run(tile, 0, total)
		return
	}
	if workers > total {
		workers = total
	}
	block := computeStealBlock(total, workers, wordsPerItem, 4)

	ps := acquireParallelSteal(cancel)
	defer releaseParallelSteal(ps)
	firstHi, remBlocks := ps.init(total, block)
	helpers := min(workers-1, remBlocks)

	sem := getSemaphore()
	for range helpers {
		if tryAcquireFFTToken(sem) {
			ps.wg.Add(1)
			go nttTileStealWorker(tileLen, sem, ps, run)
		} else {
			break
		}
	}

	var rSync any
	func() {
		defer func() { rSync = recover() }()
		tile := make([]uint64, tileLen)
		if !isCanceled(cancel) {
			run(tile, 0, firstHi)
		}
		for {
			lo, hi, ok := ps.claim()
			if !ok {
				return
			}
			run(tile, lo, hi)
		}
	}()
	ps.finishAndRepanic(rSync)
}

// ─────────────────────────────────────────────────────────────────────────────
// Strip-mined Column Forward (16-column L2 tiles, zero read past srcLen)
// ─────────────────────────────────────────────────────────────────────────────

func nttGatherStripP1(tile []uint64, src []big.Word, srcU64Len, c0, activeRows, stride, cols int) {
	for r := 0; r < activeRows; r++ {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcU64Len {
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = nttReduceWord(nttReadU64(src, rowBase+lane), nttP1)
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcU64Len {
				tile[lane*stride+r] = nttReduceWord(nttReadU64(src, idx), nttP1)
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripP2(tile []uint64, src []big.Word, srcU64Len, c0, activeRows, stride, cols int) {
	for r := 0; r < activeRows; r++ {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcU64Len {
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = nttReduceWord(nttReadU64(src, rowBase+lane), nttP2)
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcU64Len {
				tile[lane*stride+r] = nttReduceWord(nttReadU64(src, idx), nttP2)
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripP3(tile []uint64, src []big.Word, srcU64Len, c0, activeRows, stride, cols int) {
	for r := 0; r < activeRows; r++ {
		rowBase := r*cols + c0
		if rowBase+nttColStripWidth <= srcU64Len {
			for lane := range nttColStripWidth {
				tile[lane*stride+r] = toMontP3(nttReadU64(src, rowBase+lane))
			}
			continue
		}
		for lane := range nttColStripWidth {
			idx := rowBase + lane
			if idx < srcU64Len {
				tile[lane*stride+r] = toMontP3(nttReadU64(src, idx))
			} else {
				tile[lane*stride+r] = 0
			}
		}
	}
}

func nttGatherStripFromWords(tile []uint64, src []big.Word, srcU64Len, c0, rows, stride, cols, primeIdx int) {
	activeRows := 0
	if c0 < srcU64Len {
		activeRows = min(rows, (srcU64Len-c0+cols-1)/cols)
	}
	switch primeIdx {
	case nttPrime1:
		nttGatherStripP1(tile, src, srcU64Len, c0, activeRows, stride, cols)
	case nttPrime2:
		nttGatherStripP2(tile, src, srcU64Len, c0, activeRows, stride, cols)
	default:
		nttGatherStripP3(tile, src, srcU64Len, c0, activeRows, stride, cols)
	}
	if activeRows < rows {
		for lane := range nttColStripWidth {
			clear(tile[lane*stride+activeRows : lane*stride+rows])
		}
	}
}

func nttScatterTwiddleStripP1(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = mulModP1Goldilocks(tile[lane*stride+r], tw[lane])
			tw[lane] = mulModP1Goldilocks(tw[lane], st[lane])
		}
	}
}

func nttScatterTwiddleStripP2(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = mulModP2Solinas(tile[lane*stride+r], tw[lane])
			tw[lane] = mulModP2Solinas(tw[lane], st[lane])
		}
	}
}

func nttScatterTwiddleStripP3(buf, tile []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = r1P3
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		dstRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = dstRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			dstRow[lane] = mulMontP3(tile[lane*stride+r], tw[lane])
			tw[lane] = mulMontP3(tw[lane], st[lane])
		}
	}
}

func nttColForwardStripRange(buf []uint64, src []big.Word, srcU64Len int, plan *nttPlan, tile []uint64, lo, hi int) {
	rows := plan.rows
	stride := nttTileStride(rows)
	cols := plan.cols
	pIdx := plan.primeIdx
	for s := lo; s < hi; s++ {
		c0 := s * nttColStripWidth
		nttGatherStripFromWords(tile, src, srcU64Len, c0, rows, stride, cols, pIdx)
		for lane := range nttColStripWidth {
			col := tile[lane*stride : lane*stride+rows]
			nttDIFPow2(col, &plan.colFwdTw, pIdx)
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

func nttColForwardStripMined(buf []uint64, src []big.Word, plan *nttPlan, cancel *atomic.Bool) {
	srcU64Len := nttU64Len(src)
	numStrips := plan.cols / nttColStripWidth
	tileLen := nttColStripWidth * nttTileStride(plan.rows)
	nttParallelWithTileCancel(numStrips, nttColStripWidth*plan.rows, tileLen, cancel, func(tile []uint64, lo, hi int) {
		nttColForwardStripRange(buf, src, srcU64Len, plan, tile, lo, hi)
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// L2-Fused Row Passes (Squaring, Forward, Inverse, and Mul+Inverse Fusion)
// ─────────────────────────────────────────────────────────────────────────────

func nttRowSqrFusedL2(buf []uint64, plan *nttPlan, cancel *atomic.Bool) {
	cols := plan.cols
	pIdx := plan.primeIdx
	nttParallelRunCancel(plan.rows, cols, 4, cancel, func(lo, hi int) {
		for r := lo; r < hi; r++ {
			row := buf[r*cols : (r+1)*cols]
			nttRowForward(row, plan)
			nttPointwiseSqr(row, pIdx)
			nttRowInverse(row, plan)
		}
	})
}

func nttRowForwardL2(buf []uint64, plan *nttPlan) {
	nttRowForwardL2Cancel(buf, plan, nil)
}

func nttRowForwardL2Cancel(buf []uint64, plan *nttPlan, cancel *atomic.Bool) {
	cols := plan.cols
	nttParallelRunCancel(plan.rows, cols, 4, cancel, func(lo, hi int) {
		for r := lo; r < hi; r++ {
			nttRowForward(buf[r*cols:(r+1)*cols], plan)
		}
	})
}

func nttRowInverseL2(buf []uint64, plan *nttPlan) {
	cols := plan.cols
	nttParallelRun(plan.rows, cols, 4, func(lo, hi int) {
		for r := lo; r < hi; r++ {
			nttRowInverse(buf[r*cols:(r+1)*cols], plan)
		}
	})
}

// nttRowFwdMulInvFusedL2 fuses RowForward(buf2) + PointwiseMul(buf1, buf2) +
// RowInverse(buf1) in L2 cache, saving four full-buffer DDR5 passes per prime.
func nttRowFwdMulInvFusedL2(buf1, buf2 []uint64, plan *nttPlan, cancel *atomic.Bool) {
	cols := plan.cols
	pIdx := plan.primeIdx
	nttParallelRunCancel(plan.rows, cols, 4, cancel, func(lo, hi int) {
		for r := lo; r < hi; r++ {
			off := r * cols
			row1 := buf1[off : off+cols]
			row2 := buf2[off : off+cols]
			nttRowForward(row2, plan)
			nttPointwiseMul(row1, row2, pIdx)
			nttRowInverse(row1, plan)
		}
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Strip-mined Column Inverse (twiddle^-1 + bitReverse + DIT + N^-1 + fromDomain)
// ─────────────────────────────────────────────────────────────────────────────

func nttGatherInvTwiddleStripP1(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = mulModP1Goldilocks(srcRow[lane], tw[lane])
			tw[lane] = mulModP1Goldilocks(tw[lane], st[lane])
		}
	}
}

func nttGatherInvTwiddleStripP2(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = 1
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = mulModP2Solinas(srcRow[lane], tw[lane])
			tw[lane] = mulModP2Solinas(tw[lane], st[lane])
		}
	}
}

func nttGatherInvTwiddleStripP3(tile, buf []uint64, c0, rows, stride, cols int, steps []uint64) {
	var tw [nttColStripWidth]uint64
	var st [nttColStripWidth]uint64
	for lane := range nttColStripWidth {
		tw[lane] = r1P3
		st[lane] = steps[c0+lane]
	}
	for r := range rows {
		srcRow := buf[r*cols+c0 : r*cols+c0+nttColStripWidth]
		_ = srcRow[nttColStripWidth-1]
		for lane := range nttColStripWidth {
			tile[lane*stride+r] = mulMontP3(srcRow[lane], tw[lane])
			tw[lane] = mulMontP3(tw[lane], st[lane])
		}
	}
}

func nttScaleScatterStrip(buf, tile []uint64, c0, rows, stride, cols, outLen, primeIdx int, invN uint64) {
	activeRows := 0
	if c0 < outLen {
		activeRows = min(rows, (outLen-c0+cols-1)/cols)
	}
	for r := 0; r < activeRows; r++ {
		rowBase := r*cols + c0
		full := rowBase+nttColStripWidth <= outLen
		if full {
			dstRow := buf[rowBase : rowBase+nttColStripWidth]
			nttScaleRow16(dstRow, tile, r, stride, invN, primeIdx)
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

func nttScaleOne(v, invN uint64, primeIdx int) uint64 {
	switch primeIdx {
	case nttPrime1:
		return mulModP1Goldilocks(v, invN)
	case nttPrime2:
		return mulModP2Solinas(v, invN)
	default:
		return mulMontP3(v, invN)
	}
}

func nttScaleRow16(dstRow, tile []uint64, r, stride int, invN uint64, primeIdx int) {
	_ = dstRow[nttColStripWidth-1]
	switch primeIdx {
	case nttPrime1:
		for lane := range nttColStripWidth {
			dstRow[lane] = mulModP1Goldilocks(tile[lane*stride+r], invN)
		}
	case nttPrime2:
		for lane := range nttColStripWidth {
			dstRow[lane] = mulModP2Solinas(tile[lane*stride+r], invN)
		}
	default:
		for lane := range nttColStripWidth {
			dstRow[lane] = mulMontP3(tile[lane*stride+r], invN)
		}
	}
}

func nttColInverseStripRange(buf []uint64, outLen int, plan *nttPlan, tile []uint64, lo, hi int) {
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
			nttDITPow2(col, &plan.colInvTw, pIdx)
		}
		nttScaleScatterStrip(buf, tile, c0, rows, stride, cols, outLen, pIdx, plan.invNScale)
	}
}

func nttColInverseStripMined(buf []uint64, outLen int, plan *nttPlan, cancel *atomic.Bool) {
	numStrips := plan.cols / nttColStripWidth
	tileLen := nttColStripWidth * nttTileStride(plan.rows)
	nttParallelWithTileCancel(numStrips, nttColStripWidth*plan.rows, tileLen, cancel, func(tile []uint64, lo, hi int) {
		nttColInverseStripRange(buf, outLen, plan, tile, lo, hi)
	})
}
