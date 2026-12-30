package fib

import (
	"context"
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func maxBitLenMatrix(m *matrix) int {
	return max(m.a.bitLen(), m.b.bitLen(), m.c.bitLen(), m.d.bitLen())
}

func maxBitLenTwoMatrices(m1, m2 *matrix) int {
	return max(maxBitLenMatrix(m1), maxBitLenMatrix(m2))
}

func shouldUseMatrixFFT(m1, m2 *matrix, fftThreshold int) bool {
	if fftThreshold <= 0 {
		return false
	}
	return maxBitLenMatrix(m1) > fftThreshold && maxBitLenMatrix(m2) > fftThreshold
}

func smartMultiplySigned(ctx context.Context, eng *arith.Engine, dst, x, y *signedNat, fftThreshold int, compactNTT bool) error {
	if x.isZero() || y.isZero() {
		dst.setZero()
		return nil
	}
	mulOpts := arith.MulOpts{
		FFTThresholdBits: fftThreshold,
		CompactNTT:       compactNTT,
	}
	res, err := eng.Mul(ctx, dst.abs, x.abs, y.abs, mulOpts)
	if err != nil {
		return err
	}
	dst.abs = res
	if len(dst.abs) == 0 {
		dst.neg = false
	} else {
		dst.neg = x.neg != y.neg
	}
	return nil
}

func smartSquareSigned(ctx context.Context, eng *arith.Engine, dst, x *signedNat, fftThreshold int) error {
	if x.isZero() {
		dst.setZero()
		return nil
	}
	mulOpts := arith.MulOpts{FFTThresholdBits: fftThreshold}
	res, err := eng.Sqr(ctx, dst.abs, x.abs, mulOpts)
	if err != nil {
		return err
	}
	dst.abs = res
	dst.neg = false
	return nil
}

func executeMatrixMulTasks(ctx context.Context, eng *arith.Engine, tasks []matrixMulTask, inParallel, compactNTT bool) error {
	if len(tasks) == 0 {
		return nil
	}
	if !inParallel || eng.Workers() <= 1 || len(tasks) == 1 {
		for i := range tasks {
			if err := ctx.Err(); err != nil {
				return err
			}
			t := &tasks[i]
			if err := smartMultiplySigned(ctx, eng, t.dst, t.a, t.b, t.fftThreshold, compactNTT); err != nil {
				return err
			}
		}
		return nil
	}
	eng.ParallelFor(len(tasks), 1, func(lo, hi int) {
		for i := lo; i < hi; i++ {
			if ctx.Err() != nil {
				tasks[i].err = ctx.Err()
				return
			}
			t := &tasks[i]
			t.err = smartMultiplySigned(ctx, eng, t.dst, t.a, t.b, t.fftThreshold, compactNTT)
		}
	})
	for i := range tasks {
		if tasks[i].err != nil {
			return tasks[i].err
		}
	}
	return nil
}

func executeMatrixSqrTasks(ctx context.Context, eng *arith.Engine, tasks []matrixSqrTask, inParallel bool) error {
	if len(tasks) == 0 {
		return nil
	}
	if !inParallel || eng.Workers() <= 1 || len(tasks) == 1 {
		for i := range tasks {
			if err := ctx.Err(); err != nil {
				return err
			}
			t := &tasks[i]
			if err := smartSquareSigned(ctx, eng, t.dst, t.x, t.fftThreshold); err != nil {
				return err
			}
		}
		return nil
	}
	eng.ParallelFor(len(tasks), 1, func(lo, hi int) {
		for i := lo; i < hi; i++ {
			if ctx.Err() != nil {
				tasks[i].err = ctx.Err()
				return
			}
			t := &tasks[i]
			t.err = smartSquareSigned(ctx, eng, t.dst, t.x, t.fftThreshold)
		}
	})
	for i := range tasks {
		if tasks[i].err != nil {
			return tasks[i].err
		}
	}
	return nil
}

func executeMixedMatrixTasks(ctx context.Context, eng *arith.Engine, sqrTasks []matrixSqrTask, mulTasks []matrixMulTask, inParallel, compactNTT bool) error {
	total := len(sqrTasks) + len(mulTasks)
	if total == 0 {
		return nil
	}
	if !inParallel || eng.Workers() <= 1 || total == 1 {
		if err := executeMatrixSqrTasks(ctx, eng, sqrTasks, false); err != nil {
			return err
		}
		return executeMatrixMulTasks(ctx, eng, mulTasks, false, compactNTT)
	}
	eng.ParallelFor(total, 1, func(lo, hi int) {
		for i := lo; i < hi; i++ {
			if ctx.Err() != nil {
				if i < len(sqrTasks) {
					sqrTasks[i].err = ctx.Err()
				} else {
					mulTasks[i-len(sqrTasks)].err = ctx.Err()
				}
				return
			}
			if i < len(sqrTasks) {
				t := &sqrTasks[i]
				t.err = smartSquareSigned(ctx, eng, t.dst, t.x, t.fftThreshold)
			} else {
				t := &mulTasks[i-len(sqrTasks)]
				t.err = smartMultiplySigned(ctx, eng, t.dst, t.a, t.b, t.fftThreshold, compactNTT)
			}
		}
	})
	for i := range sqrTasks {
		if sqrTasks[i].err != nil {
			return sqrTasks[i].err
		}
	}
	for i := range mulTasks {
		if mulTasks[i].err != nil {
			return mulTasks[i].err
		}
	}
	return nil
}

func acquireMatrixBump(eng *arith.Engine, state *matrixState, limbLen int) *arith.Bump {
	baCap := arith.EstimateTransformBumpCapacity(limbLen)
	if state.fftBump != nil {
		state.fftBump.Reset()
		if state.fftBump.Remaining() >= baCap {
			return state.fftBump
		}
		state.fftBump.Release()
	}
	state.fftBump = eng.AcquireBump(baCap)
	return state.fftBump
}

func releaseMatrixBumpForNTT(eng *arith.Engine, state *matrixState) {
	if state.fftBump != nil {
		state.fftBump.Discard()
		state.fftBump = nil
		eng.PurgeLargePools()
		runtime.GC()
		debug.FreeOSMemory()
	}
}

func matrixFFTBounds(products []matrixFFTProduct) (maxLW, maxRW int) {
	for i := range products {
		maxLW = max(maxLW, products[i].x.limbLen())
		maxRW = max(maxRW, products[i].y.limbLen())
	}
	return maxLW, maxRW
}

func executeMatrixNTTProducts(ctx context.Context, eng *arith.Engine, state *matrixState, products []matrixFFTProduct, fftThreshold int) error {
	releaseMatrixBumpForNTT(eng, state)
	for i := range products {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix NTT products: %w", err)
		}
		pr := &products[i]
		if pr.x.isZero() || pr.y.isZero() {
			pr.dst.setZero()
			continue
		}
		if fftThreshold > 0 && (pr.x.bitLen() <= fftThreshold || pr.y.bitLen() <= fftThreshold) {
			if err := smartMultiplySigned(ctx, eng, pr.dst, pr.x, pr.y, arith.ThresholdDisabled, false); err != nil {
				return err
			}
			continue
		}
		out, err := eng.MulNTTFinal(ctx, pr.dst.abs, pr.x.abs, pr.y.abs, nil, nil, state.compactNTT)
		if err != nil {
			return err
		}
		pr.dst.abs = out
		if len(pr.dst.abs) == 0 {
			pr.dst.neg = false
		} else {
			pr.dst.neg = pr.x.neg != pr.y.neg
		}
	}
	return nil
}

func prepareMatrixFFTProducts(ctx context.Context, eng *arith.Engine, cache *arith.LocalFFTCache, products []matrixFFTProduct, fftThreshold int) error {
	for i := range products {
		pr := &products[i]
		if pr.x.isZero() || pr.y.isZero() {
			pr.dst.setZero()
			pr.use = false
			continue
		}
		if fftThreshold > 0 && (pr.x.bitLen() <= fftThreshold || pr.y.bitLen() <= fftThreshold) {
			if err := smartMultiplySigned(ctx, eng, pr.dst, pr.x, pr.y, arith.ThresholdDisabled, false); err != nil {
				return err
			}
			pr.use = false
			continue
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT forward transforms: %w", err)
		}
		px, err := cache.Get(ctx, pr.x.abs)
		if err != nil {
			return err
		}
		py, err := cache.Get(ctx, pr.y.abs)
		if err != nil {
			return err
		}
		pr.px = px
		pr.py = py
		pr.neg = pr.x.neg != pr.y.neg
		pr.use = true
	}
	return nil
}

func mulInverseSigned(ctx context.Context, plan arith.FermatPlan, pr *matrixFFTProduct, ba *arith.Bump) error {
	out, err := plan.MulInverse(ctx, pr.dst.abs, pr.px, pr.py, ba)
	if err != nil {
		return err
	}
	pr.dst.abs = out
	if len(pr.dst.abs) == 0 {
		pr.dst.neg = false
	} else {
		pr.dst.neg = pr.neg
	}
	return nil
}

func runMatrixFFTInverseProducts(ctx context.Context, eng *arith.Engine, plan arith.FermatPlan, ba *arith.Bump, products []matrixFFTProduct, inParallel bool, sumLimbs int) error {
	if !inParallel || eng.Workers() <= 1 {
		for i := range products {
			pr := &products[i]
			if !pr.use {
				continue
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("canceled during matrix FFT inverse transforms: %w", err)
			}
			ba.Reset()
			if err := mulInverseSigned(ctx, plan, pr, ba); err != nil {
				return err
			}
		}
		return nil
	}

	bumpCap := arith.EstimateTransformBumpCapacity(sumLimbs)
	eng.ParallelFor(len(products), 1, func(lo, hi int) {
		wBa := eng.AcquireBump(bumpCap)
		defer wBa.Release()
		for i := lo; i < hi; i++ {
			pr := &products[i]
			if !pr.use {
				continue
			}
			if ctx.Err() != nil {
				pr.err = ctx.Err()
				return
			}
			wBa.Reset()
			pr.err = mulInverseSigned(ctx, plan, pr, wBa)
		}
	})
	for i := range products {
		if products[i].err != nil {
			return products[i].err
		}
	}
	return nil
}

func executeMatrixFFTProducts(ctx context.Context, eng *arith.Engine, state *matrixState, products []matrixFFTProduct, inParallel bool, fftThreshold int) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT transforms: %w", err)
	}
	maxLW, maxRW := matrixFFTBounds(products)
	sumLimbs := maxLW + maxRW
	targetLimbs := sumLimbs + fftSafetyMarginLimbs
	if nttThresh := eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
		return executeMatrixNTTProducts(ctx, eng, state, products, fftThreshold)
	}

	if !state.fftWarmed {
		eng.WarmForProductLimbs(targetLimbs)
		state.fftWarmed = true
	}

	plan, err := eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return err
	}
	ba := acquireMatrixBump(eng, state, sumLimbs)
	cache := arith.NewLocalFFTCache(plan, ba)
	defer cache.Release()

	if err := prepareMatrixFFTProducts(ctx, eng, &cache, products, fftThreshold); err != nil {
		return err
	}
	return runMatrixFFTInverseProducts(ctx, eng, plan, ba, products, inParallel, sumLimbs)
}

func isFibSymMatrix(m *matrix, scratch *signedNat) bool {
	if m.b.cmp(&m.c) != 0 {
		return false
	}
	scratch.sub(&m.a, &m.d)
	return scratch.cmp(&m.b) == 0
}

func multiplyMatrixFibSymmetric(ctx context.Context, eng *arith.Engine, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: &state.p1, x: &m1.a, y: &m2.a}
		state.fftProds[1] = matrixFFTProduct{dst: &state.p2, x: &m1.b, y: &m2.b}
		state.fftProds[2] = matrixFFTProduct{dst: &state.p3, x: &m1.d, y: &m2.d}
		if err := executeMatrixFFTProducts(ctx, eng, state, state.fftProds[:3], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		state.mulTasks[0] = matrixMulTask{dst: &state.p1, a: &m1.a, b: &m2.a, fftThreshold: fftThreshold}
		state.mulTasks[1] = matrixMulTask{dst: &state.p2, a: &m1.b, b: &m2.b, fftThreshold: fftThreshold}
		state.mulTasks[2] = matrixMulTask{dst: &state.p3, a: &m1.d, b: &m2.d, fftThreshold: fftThreshold}
		if err := executeMatrixMulTasks(ctx, eng, state.mulTasks[:3], inParallel, state.compactNTT); err != nil {
			return err
		}
	}

	dest.a.add(&state.p1, &state.p2)
	dest.d.add(&state.p2, &state.p3)
	dest.b.sub(&dest.a, &dest.d)
	dest.c.copyFrom(&dest.b)
	return nil
}

func multiplyMatrices(ctx context.Context, eng *arith.Engine, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold, strassenThreshold int) error {
	if isFibSymMatrix(m1, &state.s1) && isFibSymMatrix(m2, &state.s2) {
		return multiplyMatrixFibSymmetric(ctx, eng, dest, m1, m2, state, inParallel, fftThreshold)
	}
	if maxBitLenTwoMatrices(m1, m2) <= strassenThreshold {
		return multiplyMatrix2x2(ctx, eng, dest, m1, m2, state, inParallel, fftThreshold)
	}
	return multiplyMatrixStrassen(ctx, eng, dest, m1, m2, state, inParallel, fftThreshold)
}

func computeStrassenIntermediates(state *matrixState, m1, m2 *matrix) {
	state.s1.add(&m1.c, &m1.d)
	state.s2.sub(&state.s1, &m1.a)
	state.s3.sub(&m1.a, &m1.c)
	state.s4.sub(&m1.b, &state.s2)
	state.s5.sub(&m2.b, &m2.a)
	state.s6.sub(&m2.d, &state.s5)
	state.s7.sub(&m2.d, &m2.b)
	state.s8.sub(&state.s6, &m2.c)
}

func assembleStrassenResult(dest *matrix, state *matrixState) {
	state.t1.add(&state.p1, &state.p2)
	state.t2.add(&state.t1, &state.p4)

	dest.a.add(&state.p2, &state.p3)

	dest.b.add(&state.t1, &state.p5)
	dest.b.add(&dest.b, &state.p6)

	dest.c.sub(&state.t2, &state.p7)
	dest.d.add(&state.t2, &state.p5)
}

func multiplyMatrixStrassen(ctx context.Context, eng *arith.Engine, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	computeStrassenIntermediates(state, m1, m2)

	skipP1 := state.s2.isZero() || state.s6.isZero()
	if skipP1 {
		state.p1.setZero()
	}

	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		nProds := 0
		if !skipP1 {
			state.fftProds[nProds] = matrixFFTProduct{dst: &state.p1, x: &state.s2, y: &state.s6}
			nProds++
		}
		state.fftProds[nProds] = matrixFFTProduct{dst: &state.p2, x: &m1.a, y: &m2.a}
		state.fftProds[nProds+1] = matrixFFTProduct{dst: &state.p3, x: &m1.b, y: &m2.c}
		state.fftProds[nProds+2] = matrixFFTProduct{dst: &state.p4, x: &state.s3, y: &state.s7}
		state.fftProds[nProds+3] = matrixFFTProduct{dst: &state.p5, x: &state.s1, y: &state.s5}
		state.fftProds[nProds+4] = matrixFFTProduct{dst: &state.p6, x: &state.s4, y: &m2.d}
		state.fftProds[nProds+5] = matrixFFTProduct{dst: &state.p7, x: &m1.d, y: &state.s8}
		nProds += 6
		if err := executeMatrixFFTProducts(ctx, eng, state, state.fftProds[:nProds], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		nTasks := 0
		if !skipP1 {
			state.mulTasks[nTasks] = matrixMulTask{dst: &state.p1, a: &state.s2, b: &state.s6, fftThreshold: fftThreshold}
			nTasks++
		}
		state.mulTasks[nTasks] = matrixMulTask{dst: &state.p2, a: &m1.a, b: &m2.a, fftThreshold: fftThreshold}
		state.mulTasks[nTasks+1] = matrixMulTask{dst: &state.p3, a: &m1.b, b: &m2.c, fftThreshold: fftThreshold}
		state.mulTasks[nTasks+2] = matrixMulTask{dst: &state.p4, a: &state.s3, b: &state.s7, fftThreshold: fftThreshold}
		state.mulTasks[nTasks+3] = matrixMulTask{dst: &state.p5, a: &state.s1, b: &state.s5, fftThreshold: fftThreshold}
		state.mulTasks[nTasks+4] = matrixMulTask{dst: &state.p6, a: &state.s4, b: &m2.d, fftThreshold: fftThreshold}
		state.mulTasks[nTasks+5] = matrixMulTask{dst: &state.p7, a: &m1.d, b: &state.s8, fftThreshold: fftThreshold}
		nTasks += 6
		if err := executeMatrixMulTasks(ctx, eng, state.mulTasks[:nTasks], inParallel, state.compactNTT); err != nil {
			return err
		}
	}

	assembleStrassenResult(dest, state)
	return nil
}

func multiplyMatrix2x2(ctx context.Context, eng *arith.Engine, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: &state.p1, x: &m1.a, y: &m2.a}
		state.fftProds[1] = matrixFFTProduct{dst: &state.p2, x: &m1.b, y: &m2.c}
		state.fftProds[2] = matrixFFTProduct{dst: &state.p3, x: &m1.a, y: &m2.b}
		state.fftProds[3] = matrixFFTProduct{dst: &state.p4, x: &m1.b, y: &m2.d}
		state.fftProds[4] = matrixFFTProduct{dst: &state.p5, x: &m1.c, y: &m2.a}
		state.fftProds[5] = matrixFFTProduct{dst: &state.p6, x: &m1.d, y: &m2.c}
		state.fftProds[6] = matrixFFTProduct{dst: &state.s1, x: &m1.c, y: &m2.b}
		state.fftProds[7] = matrixFFTProduct{dst: &state.s2, x: &m1.d, y: &m2.d}
		if err := executeMatrixFFTProducts(ctx, eng, state, state.fftProds[:8], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		state.mulTasks[0] = matrixMulTask{dst: &state.p1, a: &m1.a, b: &m2.a, fftThreshold: fftThreshold}
		state.mulTasks[1] = matrixMulTask{dst: &state.p2, a: &m1.b, b: &m2.c, fftThreshold: fftThreshold}
		state.mulTasks[2] = matrixMulTask{dst: &state.p3, a: &m1.a, b: &m2.b, fftThreshold: fftThreshold}
		state.mulTasks[3] = matrixMulTask{dst: &state.p4, a: &m1.b, b: &m2.d, fftThreshold: fftThreshold}
		state.mulTasks[4] = matrixMulTask{dst: &state.p5, a: &m1.c, b: &m2.a, fftThreshold: fftThreshold}
		state.mulTasks[5] = matrixMulTask{dst: &state.p6, a: &m1.d, b: &m2.c, fftThreshold: fftThreshold}
		state.mulTasks[6] = matrixMulTask{dst: &state.s1, a: &m1.c, b: &m2.b, fftThreshold: fftThreshold}
		state.mulTasks[7] = matrixMulTask{dst: &state.s2, a: &m1.d, b: &m2.d, fftThreshold: fftThreshold}
		if err := executeMatrixMulTasks(ctx, eng, state.mulTasks[:8], inParallel, state.compactNTT); err != nil {
			return err
		}
	}

	dest.a.add(&state.p1, &state.p2)
	dest.b.add(&state.p3, &state.p4)
	dest.c.add(&state.p5, &state.p6)
	dest.d.add(&state.s1, &state.s2)
	return nil
}

func nttSquareSignedNat(ctx context.Context, eng *arith.Engine, dst, src *signedNat) error {
	if src.isZero() {
		dst.setZero()
		return nil
	}
	res, err := eng.SqrNTT(ctx, dst.abs, src.abs, nil)
	if err != nil {
		return err
	}
	dst.abs = res
	dst.neg = false
	return nil
}

func fermatSqrElement(ctx context.Context, plan arith.FermatPlan, dst, src *signedNat, ba *arith.Bump) error {
	if src.isZero() {
		dst.setZero()
		return nil
	}
	ba.Reset()
	pv, err := plan.Forward(ctx, src.abs, ba)
	if err != nil {
		return err
	}
	defer pv.Release()
	ba.Reset()
	res, err := plan.SqrInverseInPlace(ctx, dst.abs, pv, ba)
	if err != nil {
		return err
	}
	dst.abs = res
	dst.neg = false
	return nil
}

func squareTwoMatrixElementsFFT(ctx context.Context, eng *arith.Engine, mat *matrix, state *matrixState, inParallel bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT squaring: %w", err)
	}
	maxLimbs := max(mat.b.limbLen(), mat.d.limbLen())
	targetLimbs := 2*maxLimbs + fftSafetyMarginLimbs
	if nttThresh := eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
		releaseMatrixBumpForNTT(eng, state)
		if err := nttSquareSignedNat(ctx, eng, &state.t2, &mat.b); err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
		}
		return nttSquareSignedNat(ctx, eng, &state.t3, &mat.d)
	}

	if !state.fftWarmed {
		eng.WarmForProductLimbs(targetLimbs)
		state.fftWarmed = true
	}
	plan, err := eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return err
	}
	ba := acquireMatrixBump(eng, state, 2*maxLimbs)

	if !inParallel || eng.Workers() <= 1 {
		if err := fermatSqrElement(ctx, plan, &state.t2, &mat.b, ba); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
		}
		return fermatSqrElement(ctx, plan, &state.t3, &mat.d, ba)
	}

	bumpCap := arith.EstimateTransformBumpCapacity(2 * maxLimbs)
	return eng.Parallel2(
		func() error {
			wBa := eng.AcquireBump(bumpCap)
			defer wBa.Release()
			return fermatSqrElement(ctx, plan, &state.t3, &mat.d, wBa)
		},
		func() error {
			return fermatSqrElement(ctx, plan, &state.t2, &mat.b, ba)
		},
	)
}

func squareThreeMatrixElementsNTT(ctx context.Context, eng *arith.Engine, mat *matrix, state *matrixState) error {
	releaseMatrixBumpForNTT(eng, state)
	if err := nttSquareSignedNat(ctx, eng, &state.t1, &mat.a); err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
	}
	if err := nttSquareSignedNat(ctx, eng, &state.t2, &mat.b); err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
	}
	return nttSquareSignedNat(ctx, eng, &state.t3, &mat.d)
}

func squareThreeMatrixElementsFFT(ctx context.Context, eng *arith.Engine, mat *matrix, state *matrixState, inParallel bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT squaring: %w", err)
	}
	maxLimbs := max(mat.a.limbLen(), mat.b.limbLen(), mat.d.limbLen())
	targetLimbs := 2*maxLimbs + fftSafetyMarginLimbs
	if nttThresh := eng.NTTThresholdLimbs(); nttThresh > 0 && targetLimbs >= nttThresh {
		return squareThreeMatrixElementsNTT(ctx, eng, mat, state)
	}

	if !state.fftWarmed {
		eng.WarmForProductLimbs(targetLimbs)
		state.fftWarmed = true
	}
	plan, err := eng.NewFermatPlan(targetLimbs)
	if err != nil {
		return err
	}
	ba := acquireMatrixBump(eng, state, 2*maxLimbs)

	if !inParallel || eng.Workers() <= 1 {
		if err := fermatSqrElement(ctx, plan, &state.t1, &mat.a, ba); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
		}
		if err := fermatSqrElement(ctx, plan, &state.t2, &mat.b, ba); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
		}
		return fermatSqrElement(ctx, plan, &state.t3, &mat.d, ba)
	}

	bumpCap := arith.EstimateTransformBumpCapacity(2 * maxLimbs)
	return eng.Parallel3(
		func() error {
			wBa := eng.AcquireBump(bumpCap)
			defer wBa.Release()
			return fermatSqrElement(ctx, plan, &state.t1, &mat.a, wBa)
		},
		func() error {
			wBa := eng.AcquireBump(bumpCap)
			defer wBa.Release()
			return fermatSqrElement(ctx, plan, &state.t2, &mat.b, wBa)
		},
		func() error {
			return fermatSqrElement(ctx, plan, &state.t3, &mat.d, ba)
		},
	)
}

func squareFibPowerMatrix(ctx context.Context, eng *arith.Engine, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	useFFT := fftThreshold > 0 && mat.b.bitLen() > fftThreshold && mat.d.bitLen() > fftThreshold
	if useFFT {
		if err := squareTwoMatrixElementsFFT(ctx, eng, mat, state, inParallel); err != nil {
			return err
		}
	} else {
		state.sqrTasks[0] = matrixSqrTask{dst: &state.t2, x: &mat.b, fftThreshold: fftThreshold}
		state.sqrTasks[1] = matrixSqrTask{dst: &state.t3, x: &mat.d, fftThreshold: fftThreshold}
		if err := executeMatrixSqrTasks(ctx, eng, state.sqrTasks[:2], inParallel); err != nil {
			return err
		}
	}

	state.t1.lsh(&state.t2, 2)
	dest.a.sub(&state.t1, &state.t3)
	if state.knownFibDet < 0 {
		dest.a.abs = subUint64InPlace(dest.a.abs, 2)
	} else {
		dest.a.abs = addUint64InPlace(dest.a.abs, 2)
	}
	dest.a.normalizeZero()
	dest.d.add(&state.t2, &state.t3)
	dest.b.sub(&dest.a, &dest.d)
	dest.c.copyFrom(&dest.b)
	return nil
}

func squareSymmetricMatrix(ctx context.Context, eng *arith.Engine, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	state.t5.sub(&mat.a, &mat.d)
	isFibSym := state.t5.cmp(&mat.b) == 0

	if isFibSym && state.knownFibDet != 0 {
		return squareFibPowerMatrix(ctx, eng, dest, mat, state, inParallel, fftThreshold)
	}

	if isFibSym {
		useFFT := fftThreshold > 0 &&
			mat.a.bitLen() > fftThreshold && mat.b.bitLen() > fftThreshold && mat.d.bitLen() > fftThreshold
		if useFFT {
			if err := squareThreeMatrixElementsFFT(ctx, eng, mat, state, inParallel); err != nil {
				return err
			}
		} else {
			state.sqrTasks[0] = matrixSqrTask{dst: &state.t1, x: &mat.a, fftThreshold: fftThreshold}
			state.sqrTasks[1] = matrixSqrTask{dst: &state.t2, x: &mat.b, fftThreshold: fftThreshold}
			state.sqrTasks[2] = matrixSqrTask{dst: &state.t3, x: &mat.d, fftThreshold: fftThreshold}
			if err := executeMatrixSqrTasks(ctx, eng, state.sqrTasks[:3], inParallel); err != nil {
				return err
			}
		}
		state.t4.sub(&state.t1, &state.t3)
		dest.a.add(&state.t1, &state.t2)
		dest.b.copyFrom(&state.t4)
		dest.c.copyFrom(&state.t4)
		dest.d.add(&state.t2, &state.t3)
		return nil
	}

	state.t5.add(&mat.a, &mat.d)
	state.sqrTasks[0] = matrixSqrTask{dst: &state.t1, x: &mat.a, fftThreshold: fftThreshold}
	state.sqrTasks[1] = matrixSqrTask{dst: &state.t2, x: &mat.b, fftThreshold: fftThreshold}
	state.sqrTasks[2] = matrixSqrTask{dst: &state.t3, x: &mat.d, fftThreshold: fftThreshold}
	state.mulTasks[0] = matrixMulTask{dst: &state.t4, a: &mat.b, b: &state.t5, fftThreshold: fftThreshold}
	if err := executeMixedMatrixTasks(ctx, eng, state.sqrTasks[:3], state.mulTasks[:1], inParallel, state.compactNTT); err != nil {
		return err
	}

	dest.a.add(&state.t1, &state.t2)
	dest.b.copyFrom(&state.t4)
	dest.c.copyFrom(&state.t4)
	dest.d.add(&state.t2, &state.t3)
	return nil
}
