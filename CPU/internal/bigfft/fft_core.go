// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), split out of file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: fourier (entry point and doc comment; its recursion is
// in fft_recursion.go) and fftmul (fftSize, polyFromNat on both operands,
// product, conversion back to nat).
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): pooled scratch buffers instead of make, error
// returns, fourierWithBump, fftmulTo (destination reuse, bump allocator,
// transform cache), fftsqr, and fftsqrTo.

package bigfft

import (
	"context"
	"sync/atomic"
)

// fourier performs an unnormalized Fourier transform
// of src, a length 1<<k vector of numbers modulo b^n+1
// where b = 1<<_W.
func fourier(dst, src []fermat, backward bool, n int, k uint) error {
	return fourierCancel(dst, src, backward, n, k, nil)
}

func fourierCancel(dst, src []fermat, backward bool, n int, k uint, cancel *atomic.Bool) error {
	fp1, tmp := acquireFermatUnsafePtr(n + 1)
	fp2, tmp2 := acquireFermatUnsafePtr(n + 1)
	defer releaseFermatPtr(fp1)
	defer releaseFermatPtr(fp2)

	return fourierRecursiveUnifiedCancel(dst, src, backward, n, k, k, 0, tmp, tmp2, cancel)
}

// fourierWithBump performs the Fourier transform with its two top-level
// scratch buffers taken from a bump allocator, giving better cache locality
// than the pooled-buffer path in fourier() (which acquires tmp/tmp2 via
// acquireFermatPtr/releaseFermatPtr).
func fourierWithBump(dst, src []fermat, backward bool, n int, k uint, ba *BumpAllocator) error {
	return fourierWithBumpCancel(dst, src, backward, n, k, ba, nil)
}

func fourierWithBumpCancel(dst, src []fermat, backward bool, n int, k uint, ba *BumpAllocator, cancel *atomic.Bool) error {
	// The bump allocator supplies the two top-level scratch buffers. It does
	// NOT reach further down: the recursion's parallel branch must use the
	// pool (BumpAllocator is not thread-safe) and its sequential branch reuses
	// these same two buffers, which is why the recursion no longer takes an
	// allocator at all (audit L-06).
	// Both buffers are unconditionally overwritten before read.
	tmp := ba.allocFermatUnsafe(n)
	tmp2 := ba.allocFermatUnsafe(n)

	return fourierRecursiveUnifiedCancel(dst, src, backward, n, k, k, 0, tmp, tmp2, cancel)
}

// fftmulTo performs FFT multiplication of x and y, reusing dst as the
// destination buffer if it has sufficient capacity. This reduces allocations
// in iterative multiplication scenarios.
//
// Uses a bump allocator for temporary allocations to minimize GC pressure
// and improve cache locality during the FFT computation.
//
// Transform caching: this is one of the two places the global TransformCache is
// consulted (via MulCachedWithBump; the other is fftsqrTo). A hit requires the
// cache to be Enabled, the operand's polyBitLen to reach MinBitLen, and the
// exact coefficient values to have been transformed before under the same
// (K, n) shape — see TransformCachedWithBump in fft_cache.go.
//
// It is NOT on the Fast Doubling FFT path: executeTakahashiStepFFT
// (internal/fibonacci/fft.go) transforms its operands with TransformWithBump
// and never consults the cache. Production reaches here through
// bigfft.Mul/MulTo, i.e. the matrix-exponentiation calculator (which reaches
// smartMultiply, defined in fibonacci/fft.go, from matrix_ops.go) and
// calibration/microbench.go.
func fftmulTo(dst, x, y nat) (nat, error) {
	return fftmulToContext(context.Background(), dst, x, y, false)
}

func fftmulToContext(ctx context.Context, dst, x, y nat, compact bool) (nat, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	wordLen := len(x) + len(y)
	if nttShouldActivate(wordLen) {
		return MulNTTFinalToContext(ctx, dst, x, y, nil, nil, compact)
	}

	k, m := fftSize(x, y)

	// Estimate and acquire bump allocator for temporary allocations
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()
	yp := polyFromNatPooled(y, k, m)
	defer yp.Release()

	// Use cached multiplication when cache is enabled
	rp, err := xp.MulCachedWithBumpContext(ctx, &yp, ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}

func fftmulUncachedContext(ctx context.Context, x, y nat) (nat, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	wordLen := len(x) + len(y)
	if nttShouldActivate(wordLen) {
		return MulNTTFinalToContext(ctx, nil, x, y, nil, nil, false)
	}

	k, m := fftSize(x, y)

	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()
	yp := polyFromNatPooled(y, k, m)
	defer yp.Release()

	n := valueSize(k, m, 2)
	pv, err := xp.TransformWithBumpContext(ctx, n, ba)
	if err != nil {
		return nil, err
	}
	defer pv.Release()

	qv, err := yp.TransformWithBumpContext(ctx, n, ba)
	if err != nil {
		return nil, err
	}
	defer qv.Release()

	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}

	rv, err := pv.MulWithBump(&qv, ba)
	if err != nil {
		return nil, err
	}
	pv.Release()
	qv.Release()
	defer rv.Release()

	rp, err := rv.InvTransformWithBumpContext(ctx, ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	rp.M = m
	return rp.IntTo(nil), nil
}

// fftsqrTo performs FFT squaring of x, reusing dst as the destination buffer
// if it has sufficient capacity. This is optimized compared to fftmulTo
// because we only need to transform x once.
//
// Uses a bump allocator for temporary allocations to minimize GC pressure
// and improve cache locality during the FFT computation.
func fftsqrTo(dst, x nat) (nat, error) {
	return fftsqrToContext(context.Background(), dst, x)
}

func fftsqrToContext(ctx context.Context, dst, x nat) (nat, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	wordLen := 2 * len(x)
	if nttShouldActivate(wordLen) {
		return SqrNTTToContext(ctx, dst, x)
	}

	k, m := fftSizeSqr(x)

	// Estimate and acquire bump allocator for temporary allocations
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()

	// Use cached squaring when cache is enabled
	rp, err := xp.SqrCachedWithBumpContext(ctx, ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}
