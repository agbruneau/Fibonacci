// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: package-level FFT thresholds, fftSize/fftSizeSqr/
// fftSizeFromLimbs parameter selection, and valueSize Fermat modulus sizing.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): native Nat/[]uint64 operands, Engine-scoped
// MulFFT/SqrFFT entry points without math/big or global state, int level k,
// and explicit ErrEngineClosed/ErrInvalidFFTParams checks.

package arith

import (
	"context"
	"math"
)

var fftSizeThreshold = [...]int64{
	0, 0, 0,
	4 << 10, 8 << 10, 16 << 10,
	32 << 10, 64 << 10, 1 << 18, 1 << 20, 3 << 20,
	8 << 20, 30 << 20, 100 << 20, 300 << 20, 900 << 20,
}

func fftParams64(limbs int64) (k, m int) {
	if limbs <= 0 {
		return 3, 1
	}
	k = len(fftSizeThreshold)
	if limbs <= math.MaxInt64/int64(limbBits) {
		bits64 := limbs * int64(limbBits)
		for i := range fftSizeThreshold {
			if fftSizeThreshold[i] > bits64 {
				k = i
				break
			}
		}
	}
	m64 := (limbs >> k) + 1
	if m64 > math.MaxInt {
		return k, math.MaxInt
	}
	return k, int(m64)
}

func fftSize(x, y Nat) (k, m int) {
	return fftParams64(int64(len(x)) + int64(len(y)))
}

func fftSizeSqr(x Nat) (k, m int) {
	return fftParams64(2 * int64(len(x)))
}

func valueSize(k, m int) (int, error) {
	const extra = 2
	if k < 0 || k > len(fftSizeThreshold) || m < 0 {
		return 0, ErrInvalidFFTParams
	}
	if int64(m) > (math.MaxInt64-int64(k))/(2*int64(limbBits)) {
		return 0, ErrInvalidFFTParams
	}
	n := 2*int64(m)*int64(limbBits) + int64(k)
	shift := 0
	if k > extra {
		shift = k - extra
	}
	kAlign := int64(1) << shift
	if kAlign < int64(limbBits) {
		kAlign = int64(limbBits)
	}
	blocks := n/kAlign + 1
	if blocks > math.MaxInt64/kAlign {
		return 0, ErrInvalidFFTParams
	}
	words := (blocks * kAlign) / int64(limbBits)
	if words <= 0 || words > int64(maxAllocLimbs) || words > math.MaxInt {
		return 0, ErrInvalidFFTParams
	}
	return int(words), nil
}

// MulFFT computes dst = x * y via Tier 2 Fermat FFT (or Tier 3 NTT when
// configured combined limbs exceed Engine.NTTThresholdLimbs), bypassing the
// Tier 1 FFT bit-length threshold.
func (e *Engine) MulFFT(ctx context.Context, dst, x, y Nat) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	y = Trim(y)
	if len(x) == 0 || len(y) == 0 {
		return dst[:0], nil
	}
	if aliases(dst, x) || aliases(dst, y) {
		dst = nil
	}
	return e.fftmulTo(ctx, dst, x, y, false)
}

// SqrFFT computes dst = x * x via Tier 2 Fermat FFT (or Tier 3 NTT when
// configured combined limbs exceed Engine.NTTThresholdLimbs), bypassing the
// Tier 1 FFT bit-length threshold.
func (e *Engine) SqrFFT(ctx context.Context, dst, x Nat) (Nat, error) {
	if err := e.checkEntry(ctx); err != nil {
		return nil, err
	}
	x = Trim(x)
	if len(x) == 0 {
		return dst[:0], nil
	}
	if aliases(dst, x) {
		dst = nil
	}
	return e.fftsqrTo(ctx, dst, x)
}
