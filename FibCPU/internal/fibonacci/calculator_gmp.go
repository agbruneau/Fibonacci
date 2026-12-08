//go:build gmp

// This file provides a GMP-based Fibonacci calculator, conditionally compiled
// with the "gmp" build tag. The build tag architecture ensures that:
//   - Projects can build without GMP (the default, using math/big)
//   - GMP support is opt-in, requiring: go build -tags=gmp
//   - The codebase remains portable across systems without libgmp installed
//
// System Requirements for GMP:
//   - Linux: sudo apt-get install libgmp-dev (Debian/Ubuntu)
//   - macOS: brew install gmp
//   - Windows: Requires MinGW or WSL with libgmp
//
// Architectural Decision:
// The direct use of github.com/ncw/gmp in this file is intentional. While an
// abstract BigInt interface could provide more flexibility, the performance
// overhead of interface indirection would negate GMP's speed benefits.
// The build tag approach provides clean separation without runtime cost.

package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
	"github.com/ncw/gmp"
)

// RegisterGMPCalculator registers the GMP calculator in the given factory.
//
// Register validates its input since audit API-02 and can now fail — on a
// duplicate name, in practice. Calling this twice on the same factory is a
// programmer error, and it runs inside NewDefaultFactory where there is no
// caller to return to, so it panics rather than registering nothing in silence.
func RegisterGMPCalculator(f *DefaultFactory) {
	if err := f.Register("gmp", func() CoreCalculator { return &GMPCalculator{} }); err != nil {
		panic(fmt.Sprintf("fibonacci: registering gmp calculator: %v", err))
	}
}

// Until 2026-09-23 this init registered into a private factory nothing ever
// read, so `-algo gmp` was unreachable even with the tag (EVAL-23).
func init() {
	taggedRegistrations = append(taggedRegistrations, RegisterGMPCalculator)
}

// GMPCalculator implements the Fibonacci calculation using the GMP library.
// It requires the 'gmp' build tag and the libgmp library installed on the system.
//
// Implementation details (PERF-11, ANOM-14):
//   - Consumes leading MSB bits in pure uint64 registers via advanceUint64Prefix
//     before allocating any gmp.Int instances.
//   - Uses Takahashi's 2-squaring recurrence on (a, c) = (F(k), F(k-1)) with
//     pointer rotation instead of .Set() limb copies (2 squarings per interior
//     bit, 1 multiplication on the final bit for both even and odd n), matching
//     mpz_fib_ui's asymptotic operation count while preserving per-bit context
//     cancellation and progress reporting.
//   - Calls Clear() deterministically on return to release C mpz_t limbs
//     immediately rather than waiting for Go GC finalizers.
//   - Result conversion uses g.Bytes() + big.Int.SetBytes because
//     github.com/ncw/gmp v1.0.5 does not export mpz_export/limb accessors and
//     embedding raw `import "C"` inside this package triggers gocritic
//     dupImport/offset defects on cgo's synthesized unsafe imports under the
//     repository's pinned golangci-lint configuration.
type GMPCalculator struct{}

// Name returns the name of the algorithm.
func (c *GMPCalculator) Name() string {
	return "GMP (Fast Doubling)"
}

// gmpTakahashiStep executes one interior Takahashi 2-squaring step on
// (a, c) = (F(k), F(k-1)), rotating *gmp.Int pointers instead of calling Set()
// to avoid O(n) limb copies on every bit (PERF-11, ANOM-14).
func gmpTakahashiStep(a, c, t1, t2, t3 *gmp.Int, bitSet, signMinus bool) (nextA, nextC, nextT1, nextT2, nextT3 *gmp.Int) {
	// t1 = a^2 (sa), t2 = c^2 (sc)
	t1.Mul(a, a)
	t2.Mul(c, c)

	// t3 = F(2k-1) = sa + sc
	t3.Add(t1, t2)
	// t1 = F(2k+1) = 4*sa - sc + 2*(-1)^k
	t1.Lsh(t1, 2)
	t1.Sub(t1, t2)
	if signMinus {
		t1.SubUint32(t1, 2)
	} else {
		t1.AddUint32(t1, 2)
	}
	// t2 = F(2k) = F(2k+1) - F(2k-1)
	t2.Sub(t1, t3)

	if bitSet {
		// Next index 2k+1 (odd): (a, c) = (F(2k+1), F(2k)) = (t1, t2).
		return t1, t2, a, c, t3
	}
	// Next index 2k (even): (a, c) = (F(2k), F(2k-1)) = (t2, t3).
	return t2, t3, t1, a, c
}

// gmpTakahashiFinalStep computes F(n) on the final bit (i == 0) in a single
// GMP multiplication for both even and odd n (PERF-11, ANOM-14):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func gmpTakahashiFinalStep(a, c, t1, t2, t3 *gmp.Int, nOdd, signMinus bool) *gmp.Int {
	if !nOdd {
		t1.Lsh(c, 1)
		t1.Add(t1, a)
		t3.Mul(a, t1)
		return t3
	}
	t1.Lsh(a, 1)
	t2.Sub(t1, c) // 2*a - c
	t1.Add(t1, c) // 2*a + c
	t3.Mul(t2, t1)
	if signMinus {
		t3.SubUint32(t3, 2)
	} else {
		t3.AddUint32(t3, 2)
	}
	return t3
}

// gmpToStdBigInt converts a non-negative gmp.Int to a standard library big.Int.
func gmpToStdBigInt(g *gmp.Int) *big.Int {
	if g.Sign() == 0 {
		return new(big.Int)
	}
	return new(big.Int).SetBytes(g.Bytes())
}

// CalculateCore executes the calculation using GMP's optimized arithmetic.
func (c *GMPCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error) {
	if n == 0 {
		return new(big.Int), nil
	}
	if n == 1 {
		return big.NewInt(1), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	numBits := bits.Len64(n)
	lastReported := -1.0

	// Consume the leading MSB bits in pure uint64 registers before allocating
	// gmp.Int instances, skipping the first 6-7 CGO iterations (PERF-08, PERF-11).
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
		return new(big.Int).SetUint64(fkU64), nil
	}

	aBuf := gmp.NewInt(0)
	cBuf := gmp.NewInt(0)
	t1Buf := gmp.NewInt(0)
	t2Buf := gmp.NewInt(0)
	t3Buf := gmp.NewInt(0)
	defer func() {
		aBuf.Clear()
		cBuf.Clear()
		t1Buf.Clear()
		t2Buf.Clear()
		t3Buf.Clear()
	}()

	a, cv, t1, t2, t3 := aBuf, cBuf, t1Buf, t2Buf, t3Buf
	a.SetUint64(fkU64)
	cv.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 0; i-- {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		if i == 0 {
			res := gmpTakahashiFinalStep(a, cv, t1, t2, t3, n&1 == 1, signMinus)
			progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
			return gmpToStdBigInt(res), nil
		}

		bitSet := (n>>i)&1 == 1
		a, cv, t1, t2, t3 = gmpTakahashiStep(a, cv, t1, t2, t3, bitSet, signMinus)
		signMinus = bitSet
		progress.ReportStepProgress(reporter, &lastReported, i, numBits)
	}

	return gmpToStdBigInt(a), nil
}
