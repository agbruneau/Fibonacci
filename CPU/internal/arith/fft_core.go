// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: fourier entry point and fftmul orchestration.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): Engine-scoped Bump scratch, error/cancel
// propagation, destination reuse, and symmetric fftsqrTo.

package arith

import (
	"context"
	"sync/atomic"
)

func (e *Engine) fourierWithBumpCancel(dst, src []fermat, backward bool, n, k int, ba *Bump, cancel *atomic.Bool) error {
	mark := ba.save()
	defer ba.restore(mark)
	tmp := ba.allocFermatUnsafe(n)
	tmp2 := ba.allocFermatUnsafe(n)
	return e.fourierRecursiveUnified(dst, src, backward, n, k, k, 0, tmp, tmp2, cancel)
}

func (e *Engine) fftmulTo(ctx context.Context, dst, x, y Nat, compact bool) (Nat, error) {
	wordLen := len(x) + len(y)
	if e.nttShouldActivate(wordLen) {
		return e.MulNTTFinal(ctx, dst, x, y, nil, nil, compact)
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	k, m := fftSize(x, y)
	ba := e.AcquireBump(EstimateTransformBumpCapacity(wordLen))
	defer ba.Release()

	xp := e.polyFromNatPooled(x, k, m)
	defer xp.release()
	yp := e.polyFromNatPooled(y, k, m)
	defer yp.release()

	rp, err := xp.mulWithBumpCancel(e, &yp, ba, cancel)
	if err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer rp.release()
	return rp.intTo(e, dst), nil
}

func (e *Engine) fftsqrTo(ctx context.Context, dst, x Nat) (Nat, error) {
	wordLen := 2 * len(x)
	if e.nttShouldActivate(wordLen) {
		return e.SqrNTT(ctx, dst, x, nil)
	}
	cancel, stop, err := bindCancelToken(ctx)
	if err != nil {
		return nil, err
	}
	defer stop()

	k, m := fftSizeSqr(x)
	ba := e.AcquireBump(EstimateTransformBumpCapacity(wordLen))
	defer ba.Release()

	xp := e.polyFromNatPooled(x, k, m)
	defer xp.release()

	rp, err := xp.sqrWithBumpCancel(e, ba, cancel)
	if err != nil {
		if isCanceled(cancel) && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer rp.release()
	return rp.intTo(e, dst), nil
}
