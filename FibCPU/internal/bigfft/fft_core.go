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
// transform cache), fftsqr, fftsqrTo, and uncached internal variants for
// decimal conversion.

package bigfft

import (
	"errors"
	"math/big"
)

// fourier performs an unnormalized Fourier transform
// of src, a length 1<<k vector of numbers modulo b^n+1
// where b = 1<<_W.
func fourier(dst, src []fermat, backward bool, n int, k uint) error {
	fp1, tmp := acquireFermatPtr(n + 1)
	fp2, tmp2 := acquireFermatPtr(n + 1)
	defer releaseFermatPtr(fp1)
	defer releaseFermatPtr(fp2)

	return fourierRecursive(dst, src, backward, n, k, k, tmp, tmp2)
}

// fourierWithBump performs the Fourier transform with its two top-level
// scratch buffers taken from a bump allocator, giving better cache locality
// than the pooled-buffer path in fourier() (which acquires tmp/tmp2 via
// acquireFermatPtr/releaseFermatPtr).
func fourierWithBump(dst, src []fermat, backward bool, n int, k uint, ba *BumpAllocator) error {
	// The bump allocator supplies the two top-level scratch buffers. It does
	// NOT reach further down: the recursion's parallel branch must use the
	// pool (BumpAllocator is not thread-safe) and its sequential branch reuses
	// these same two buffers, which is why the recursion no longer takes an
	// allocator at all (audit L-06).
	tmp := ba.allocFermat(n)
	tmp2 := ba.allocFermat(n)

	return fourierRecursiveUnified(dst, src, backward, n, k, k, 0, tmp, tmp2)
}

func fftmul(x, y nat) (nat, error) {
	return fftmulTo(nil, x, y)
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
// It is NOT on the Fast Doubling FFT path: executeDoublingStepFFT
// (internal/fibonacci/fft.go) transforms its operands with TransformWithBump
// and never consults the cache. Production reaches here through
// bigfft.Mul/MulTo, i.e. the matrix-exponentiation calculator (which reaches
// smartMultiply, defined in fibonacci/fft.go, from matrix_ops.go) and
// calibration/microbench.go.
func fftmulTo(dst, x, y nat) (nat, error) {
	k, m := fftSize(x, y)

	// Estimate and acquire bump allocator for temporary allocations
	wordLen := len(x) + len(y)
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()
	yp := polyFromNatPooled(y, k, m)
	defer yp.Release()

	// Use cached multiplication when cache is enabled
	rp, err := xp.MulCachedWithBump(&yp, ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}

// fftmulToUncached performs FFT multiplication of x and y bypassing the global
// TransformCache. Used by ephemeral internal workloads such as decimal
// divide-and-conquer formatting so one-shot operands never hash or evict real
// cache entries (PERF-16).
func fftmulToUncached(dst, x, y nat) (nat, error) {
	k, m := fftSize(x, y)

	wordLen := len(x) + len(y)
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()
	yp := polyFromNatPooled(y, k, m)
	defer yp.Release()

	rp, err := xp.MulWithBump(&yp, ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}

func fftsqr(x nat) (nat, error) {
	return fftsqrTo(nil, x)
}

// fftsqrTo performs FFT squaring of x, reusing dst as the destination buffer
// if it has sufficient capacity. This is optimized compared to fftmulTo
// because we only need to transform x once.
//
// Uses a bump allocator for temporary allocations to minimize GC pressure
// and improve cache locality during the FFT computation.
func fftsqrTo(dst, x nat) (nat, error) {
	k, m := fftSizeSqr(x)

	// Estimate and acquire bump allocator for temporary allocations
	wordLen := 2 * len(x)
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()

	// Use cached squaring when cache is enabled
	rp, err := xp.SqrCachedWithBump(ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}

// fftsqrToUncached performs FFT squaring of x bypassing the global
// TransformCache (PERF-16).
func fftsqrToUncached(dst, x nat) (nat, error) {
	k, m := fftSizeSqr(x)

	wordLen := 2 * len(x)
	ba := AcquireBumpAllocator(EstimateBumpCapacity(wordLen))
	defer ReleaseBumpAllocator(ba)

	xp := polyFromNatPooled(x, k, m)
	defer xp.Release()

	rp, err := xp.sqrWithBump(ba)
	if err != nil {
		return nil, err
	}
	defer rp.Release()
	return rp.IntTo(dst), nil
}

// mulToUncached computes x*y into z using FFT above getFFTThreshold() while
// bypassing TransformCache (PERF-16). Preserves ADR-0002 panic semantics.
func mulToUncached(z, x, y *big.Int) (res *big.Int, err error) {
	if z == nil || x == nil || y == nil {
		return nil, errors.New("bigfft.mulToUncached: nil operand")
	}
	defer func() {
		if r := recover(); r != nil {
			err = fermatPanicToError(r, "MulTo")
		}
	}()
	xwords := len(x.Bits())
	ywords := len(y.Bits())
	if t := getFFTThreshold(); xwords > t && ywords > t {
		var xb, yb nat = x.Bits(), y.Bits()
		zb, err := fftmulToUncached(z.Bits(), xb, yb)
		if err != nil {
			return nil, err
		}
		z.SetBits(zb)
		if x.Sign()*y.Sign() < 0 {
			z.Neg(z)
		}
		return z, nil
	}
	return z.Mul(x, y), nil
}

// sqrToUncached computes x*x into z using FFT above getFFTThreshold() while
// bypassing TransformCache (PERF-16). Preserves ADR-0002 panic semantics.
func sqrToUncached(z, x *big.Int) (res *big.Int, err error) {
	if z == nil || x == nil {
		return nil, errors.New("bigfft.sqrToUncached: nil operand")
	}
	defer func() {
		if r := recover(); r != nil {
			err = fermatPanicToError(r, "SqrTo")
		}
	}()
	xwords := len(x.Bits())
	if xwords > getFFTThreshold() {
		var xb nat = x.Bits()
		zb, err := fftsqrToUncached(z.Bits(), xb)
		if err != nil {
			return nil, err
		}
		z.SetBits(zb)
		return z, nil
	}
	return z.Mul(x, x), nil
}
