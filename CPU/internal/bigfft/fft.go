// Derived from github.com/remyoudompheng/bigfft (BSD 3-Clause; see LICENSE in
// this directory), file fft.go at upstream commit 24d4a6f8daec.
// Copyright (c) 2012 The Go Authors. All rights reserved.
//
// Taken from upstream: the nat type and _W, Mul, mulFFT, fftSize with the
// fftSizeThreshold table and its sizing comment, valueSize, and the 1800-word
// FFT threshold with its calibration comment.
//
// Modifications Copyright 2026 André-Guy Bruneau, licensed under Apache-2.0
// (see /LICENSE and /NOTICE): the threshold became an atomic.Int64 with
// SetFFTThreshold/FFTThresholdWords (ADR-0003); Mul returns an error and
// recovers panics (ADR-0002); added MulTo, Sqr, SqrTo, sqrFFT, fftSizeSqr,
// PolyFromInt, PolyFromIntPooled, GetFFTParams, ValueSize and the
// panic-to-error mapping. fftmul and fourier moved to fft_core.go, the poly
// methods to fft_poly.go and the transform recursion to fft_recursion.go.
//
// The implementation is based on the Schönhage-Strassen method
// using integer FFT modulo 2^n+1.

package bigfft

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"runtime/debug"
	"sync/atomic"
)

const _W = bits.UintSize

// nat is an alias for a slice of big.Word, used as the internal
// representation of large integers in FFT-based arithmetic.
type nat []big.Word

func (n nat) String() string {
	v := new(big.Int)
	v.SetBits(n)
	return "0x" + v.Text(16)
}

// defaultFFTThresholdWords is the default size (in words) above which FFT is
// used over standard math/big multiplication.
//
// TestCalibrate seems to indicate a threshold of 60kbits on 32-bit
// arches and 110kbits on 64-bit arches. The value 1800 words corresponds to
// approximately 115kbits on 64-bit systems (1800 * 64 = 115200 bits).
const defaultFFTThresholdWords = 1800

// fftThreshold is the size (in words) above which FFT is used over
// standard math/big multiplication. It is held in an atomic.Int64 so
// concurrent readers on the hot path observe a coherent value without
// taking a lock; writers go through SetFFTThreshold.
var fftThreshold atomic.Int64

func init() {
	fftThreshold.Store(int64(defaultFFTThresholdWords))
}

// getFFTThreshold returns the current FFT activation threshold (in words).
// Hot-path readers must use this accessor, not direct loads.
func getFFTThreshold() int { return int(fftThreshold.Load()) }

// SetFFTThreshold updates the FFT activation threshold (in words) atomically.
// Test-only in practice: no production caller exists (internal/calibration's
// only touchpoint with this package is bigfft.Mul, which reads the threshold
// via getFFTThreshold but never calls this setter).
func SetFFTThreshold(v int) { fftThreshold.Store(int64(v)) }

// FFTThresholdWords returns the operand size, in words, above which Mul and
// friends switch to the FFT path. Below it every entry point falls through to
// math/big, so a caller timing "FFT versus standard" at a smaller size is
// timing the same code twice.
//
// internal/calibration needs this to keep its micro-benchmark honest: it used
// to include sizes under the threshold in its crossover search, where the two
// configurations are identical and any difference is measurement noise (audit
// M-01).
func FFTThresholdWords() int { return getFFTThreshold() }

// Mul computes the product x*y and returns z.
// It can be used instead of the Mul method of
// *big.Int from math/big package.
//
// Panic policy (ADR-0002): pre-condition panics (operand-size mismatches)
// are converted to error so callers retain the API contract. Post-condition
// panics (internal algorithmic invariants such as "unexpected carry" or
// "len(z) > 2n+1") are RE-PROPAGATED so genuine bugs in the modular
// reduction surface as panics in tests/CI rather than masquerading as
// opaque errors. See isFermatPostConditionPanic for the sentinel list.
func Mul(x, y *big.Int) (res *big.Int, err error) {
	if x == nil || y == nil {
		return nil, errors.New("bigfft.Mul: nil operand")
	}
	return MulToContext(context.Background(), new(big.Int), x, y, false)
}

// MulUncached computes the product x*y using the FFT path above
// FFTThresholdWords while bypassing the global TransformCache. Used by
// calibration micro-benchmarks so repeated timings of the same operand size
// measure uncached FFT cost against math/big.Mul rather than cache hits.
//
// Panic policy: see Mul.
func MulUncached(x, y *big.Int) (res *big.Int, err error) {
	return MulUncachedContext(context.Background(), x, y)
}

// MulUncachedContext computes x*y bypassing the global TransformCache while
// honoring ctx cancellation in both Fermat and NTT regimes. Preserves the
// defaultFFTThresholdWords guard when operands are below FFTThresholdWords().
//
// Panic policy: see Mul.
func MulUncachedContext(ctx context.Context, x, y *big.Int) (res *big.Int, err error) {
	if x == nil || y == nil {
		return nil, errors.New("bigfft.MulUncachedContext: nil operand")
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}
	defer func() {
		if r := recover(); r != nil {
			err = fermatPanicToError(r, "MulUncachedContext")
		}
	}()
	xwords := len(x.Bits())
	ywords := len(y.Bits())
	if t := getFFTThreshold(); xwords > t && ywords > t {
		var xb, yb nat = x.Bits(), y.Bits()
		zb, fftErr := fftmulUncachedContext(ctx, xb, yb)
		if fftErr != nil {
			return nil, fftErr
		}
		z := new(big.Int)
		z.SetBits(zb)
		if x.Sign()*y.Sign() < 0 {
			z.Neg(z)
		}
		return z, nil
	}
	return new(big.Int).Mul(x, y), nil
}

// MulTo computes the product x*y and stores the result in z.
// It can be used instead of the Mul method of *big.Int from math/big package.
//
// Panic policy: see Mul.
func MulTo(z, x, y *big.Int) (res *big.Int, err error) {
	return MulToContext(context.Background(), z, x, y, false)
}

// MulToContext computes x*y and stores the result in z while honoring ctx
// cancellation and compact NTT mode, preserving the FFTThresholdWords() guard.
//
// Panic policy: see Mul.
func MulToContext(ctx context.Context, z, x, y *big.Int, compact bool) (*big.Int, error) {
	return mulToContext(ctx, z, x, y, compact, true, "MulToContext")
}

// MulFFTToContext computes x*y via Fermat FFT or 3-prime NTT and stores the
// result in z without applying the 1800-word FFTThresholdWords() guard.
//
// Panic policy: see Mul.
func MulFFTToContext(ctx context.Context, z, x, y *big.Int, compact bool) (*big.Int, error) {
	return mulToContext(ctx, z, x, y, compact, false, "MulFFTToContext")
}

func mulToContext(ctx context.Context, z, x, y *big.Int, compact, enforceThreshold bool, name string) (res *big.Int, err error) {
	if z == nil || x == nil || y == nil {
		return nil, fmt.Errorf("bigfft.%s: nil operand", name)
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}
	defer func() {
		if r := recover(); r != nil {
			err = fermatPanicToError(r, name)
		}
	}()
	if enforceThreshold {
		xwords := len(x.Bits())
		ywords := len(y.Bits())
		if t := getFFTThreshold(); xwords <= t || ywords <= t {
			return z.Mul(x, y), nil
		}
	} else if x.Sign() == 0 || y.Sign() == 0 {
		z.SetInt64(0)
		return z, nil
	}
	var xb, yb nat = x.Bits(), y.Bits()
	zb, fftErr := fftmulToContext(ctx, z.Bits(), xb, yb, compact)
	if fftErr != nil {
		return nil, fftErr
	}
	z.SetBits(zb)
	if x.Sign()*y.Sign() < 0 {
		z.Neg(z)
	}
	return z, nil
}

// Sqr computes x*x and returns the result as a new *big.Int.
// Squaring is optimized because x is transformed once: two transforms
// (1 forward + 1 inverse) instead of the three Mul needs (2 forward +
// 1 inverse). The saving is one transform out of three, not a measured
// fraction of wall time.
//
// Panic policy: see Mul.
func Sqr(x *big.Int) (res *big.Int, err error) {
	if x == nil {
		return nil, errors.New("bigfft.Sqr: nil operand")
	}
	return SqrToContext(context.Background(), new(big.Int), x)
}

// SqrTo computes x*x and stores the result in z.
//
// Panic policy: see Mul.
func SqrTo(z, x *big.Int) (res *big.Int, err error) {
	return SqrToContext(context.Background(), z, x)
}

// SqrToContext computes x*x and stores the result in z while honoring ctx
// cancellation, preserving the FFTThresholdWords() guard.
//
// Panic policy: see Mul.
func SqrToContext(ctx context.Context, z, x *big.Int) (*big.Int, error) {
	return sqrToContext(ctx, z, x, true, "SqrToContext")
}

// SqrFFTToContext computes x*x via Fermat FFT or 3-prime NTT and stores the
// result in z without applying the 1800-word FFTThresholdWords() guard.
//
// Panic policy: see Mul.
func SqrFFTToContext(ctx context.Context, z, x *big.Int) (*big.Int, error) {
	return sqrToContext(ctx, z, x, false, "SqrFFTToContext")
}

func sqrToContext(ctx context.Context, z, x *big.Int, enforceThreshold bool, name string) (res *big.Int, err error) {
	if z == nil || x == nil {
		return nil, fmt.Errorf("bigfft.%s: nil operand", name)
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
	}
	defer func() {
		if r := recover(); r != nil {
			err = fermatPanicToError(r, name)
		}
	}()
	if enforceThreshold {
		if len(x.Bits()) <= getFFTThreshold() {
			return z.Mul(x, x), nil
		}
	} else if x.Sign() == 0 {
		z.SetInt64(0)
		return z, nil
	}
	var xb nat = x.Bits()
	zb, fftErr := fftsqrToContext(ctx, z.Bits(), xb)
	if fftErr != nil {
		return nil, fftErr
	}
	z.SetBits(zb)
	// x*x is always non-negative, no sign handling needed
	return z, nil
}

// PolyFromInt converts a *big.Int to a Poly representation.
// The parameters k and m must be appropriate for the intended operations.
func PolyFromInt(x *big.Int, k uint, m int) Poly {
	return polyFromNat(x.Bits(), k, m)
}

// PolyFromIntPooled converts a *big.Int to a Poly whose coefficient slice A is
// drawn from the []nat pool. Callers MUST invoke Release() on the returned Poly
// once it is no longer needed (PERF-16).
func PolyFromIntPooled(x *big.Int, k uint, m int) Poly {
	return polyFromNatPooled(x.Bits(), k, m)
}

// getFFTParams64 computes FFT parameters (k, m) for a target product size of
// words words using int64 arithmetic so 32-bit platforms cannot overflow on
// large sums (ANOM-15). Non-positive word counts return the minimum valid
// FFT level (3, 1).
func getFFTParams64(words int64) (k uint, m int) {
	if words <= 0 {
		return 3, 1
	}
	k = uint(len(fftSizeThreshold))
	if words <= math.MaxInt64/int64(_W) {
		bits64 := words * int64(_W)
		for i := range fftSizeThreshold {
			if fftSizeThreshold[i] > bits64 {
				k = uint(i)
				break
			}
		}
	}
	m64 := words>>k + 1
	if m64 > int64(math.MaxInt) {
		m = math.MaxInt
	} else {
		m = int(m64)
	}
	return k, m
}

// GetFFTParams returns the FFT parameters k and m suitable for a result
// of a given number of words.
func GetFFTParams(words int) (k uint, m int) {
	return getFFTParams64(int64(words))
}

// fftSizeSqr returns the FFT parameters for squaring x.
// For squaring, the result size is 2*len(x) words.
func fftSizeSqr(x nat) (k uint, m int) {
	return getFFTParams64(2 * int64(len(x)))
}

// A FFT size of K=1<<k is adequate when K is about 2*sqrt(N) where
// N = x.Bitlen() + y.Bitlen().

// fftSizeThreshold[i] is the maximal size (in bits) where we should use
// fft size i. Entry 15 is raised from 600<<20 to 900<<20 so F(1B)-class
// products (~662 MiB bits) stay at k=15 (n=768, 192 MiB PolValues) instead of
// jumping prematurely to k=16 (256 MiB PolValues, +30% butterfly traffic)
// while keeping all smaller sizes (<= F(100M)) unchanged (PERF-16).
var fftSizeThreshold = [...]int64{0, 0, 0,
	4 << 10, 8 << 10, 16 << 10, // 5
	32 << 10, 64 << 10, 1 << 18, 1 << 20, 3 << 20, // 10
	8 << 20, 30 << 20, 100 << 20, 300 << 20, 900 << 20,
}

// returns the FFT length k, m the number of words per chunk
// such that m << k is larger than the number of words
// in x*y.
func fftSize(x, y nat) (k uint, m int) {
	// The 1<<k chunks of m words must have N bits so that
	// 2^N-1 is larger than x*y. That is, m<<k > words.
	return getFFTParams64(int64(len(x)) + int64(len(y)))
}

// ValueSize returns the length (in words) to use for polynomial
// coefficients. The chosen length must be a multiple of 1 << (k-extra).
//
// k must be a valid FFT level, i.e. k <= len(fftSizeThreshold); valueSize
// panics otherwise.
func ValueSize(k uint, m int, extra uint) int {
	return valueSize(k, m, extra)
}

func valueSize(k uint, m int, extra uint) int {
	// fftSize/fftSizeSqr/GetFFTParams cap k at len(fftSizeThreshold); the
	// exported ValueSize takes k straight from its caller, so the bound is
	// enforced here — the single point every caller routes through — rather
	// than assumed. It also makes int(k) below provably non-overflowing.
	if k > uint(len(fftSizeThreshold)) {
		panic("bigfft.valueSize: k is not a valid FFT level")
	}
	if m < 0 {
		panic("bigfft.valueSize: negative m")
	}
	// The coefficients of P*Q are less than b^(2m)*K
	// so we need W * valueSize >= 2*m*W+k.
	// Use int64 arithmetic so 32-bit platforms cannot overflow 2*m*_W, and
	// guard k < extra against unsigned underflow (ANOM-15).
	n := 2*int64(m)*int64(_W) + int64(k)
	var shift uint
	if k > extra {
		shift = k - extra
	}
	K := int64(1) << shift
	if K < int64(_W) {
		K = int64(_W)
	}
	n = ((n / K) + 1) * K // round to a multiple of K
	words := n / int64(_W)
	if words > int64(math.MaxInt) {
		panic("bigfft.valueSize: result exceeds platform int")
	}
	return int(words)
}

// fermatPostConditionPanics enumerates the panic messages emitted from
// internal Fermat-arithmetic post-conditions. They are NOT caller errors;
// they signal a bug in the modular reduction routine. The four entry
// points (Mul/MulTo/Sqr/SqrTo) re-propagate these panics so they cannot
// be silently transformed into an opaque error value. Pre-condition
// panics (operand-size mismatches) remain converted to errors, preserving
// the existing public contract.
var fermatPostConditionPanics = map[string]struct{}{
	"len(z) > 2n+1": {},
	"fermat.Mul: unexpected carry after normalization": {},
	"fermat.Sqr: unexpected carry after normalization": {},
}

// isFermatPostConditionPanic reports whether r is a recover()'d value that
// originated from one of the internal Fermat post-condition panics.
func isFermatPostConditionPanic(r any) bool {
	msg, ok := r.(string)
	if !ok {
		return false
	}
	_, found := fermatPostConditionPanics[msg]
	return found
}

// fermatPanicToError is the single implementation of the panic policy
// (ADR-0002) shared by every public entry point — Mul/MulTo/Sqr/SqrTo.
// Post-condition sentinels from fermat.go are
// re-propagated so genuine bugs in the modular reduction surface as panics;
// every other panic is converted to an error carrying the stack. r must be
// the non-nil value obtained from recover().
func fermatPanicToError(r any, funcName string) error {
	if isFermatPostConditionPanic(r) {
		panic(r) // post-condition violation: do not mask
	}
	return fmt.Errorf("panic in bigfft.%s: %v\nStack: %s", funcName, r, debug.Stack())
}
