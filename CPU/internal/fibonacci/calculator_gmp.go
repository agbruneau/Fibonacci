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
	"runtime"

	"github.com/agbruneau/Fib/CPU/internal/progress"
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

// skipFFTCacheConfig tells FibCalculator that GMPCalculator never uses bigfft's
// global TransformCache (ANOM-11).
func (c *GMPCalculator) skipFFTCacheConfig() bool {
	return true
}

// gmpTakahashiState holds the five mpz_t working buffers rotated across
// Takahashi's 2-squaring doubling steps and tracks live handles so Clear() is
// called at most once per buffer (PERF-10, PERF-11, ANOM-14).
type gmpTakahashiState struct {
	a, c, t1, t2, t3 *gmp.Int
	bufs             [5]*gmp.Int
}

func newGMPTakahashiState() *gmpTakahashiState {
	st := &gmpTakahashiState{}
	for i := range st.bufs {
		st.bufs[i] = gmp.NewInt(0)
	}
	st.a, st.c, st.t1, st.t2, st.t3 = st.bufs[0], st.bufs[1], st.bufs[2], st.bufs[3], st.bufs[4]
	return st
}

func (st *gmpTakahashiState) clearAll() {
	for i, b := range st.bufs {
		if b != nil {
			b.Clear()
			st.bufs[i] = nil
		}
	}
}

func (st *gmpTakahashiState) clearBuf(target *gmp.Int) {
	for i, b := range st.bufs {
		if b == target {
			b.Clear()
			st.bufs[i] = nil
		}
	}
}

// takahashiStep executes one interior Takahashi 2-squaring step on
// (a, c) = (F(k), F(k-1)), parallelizing a² and c² on disjoint mpz_t buffers
// when inParallel is true and rotating *gmp.Int pointers instead of calling
// Set() to avoid O(n) limb copies on every bit (PERF-10, PERF-11, ANOM-14).
func (st *gmpTakahashiState) takahashiStep(ctx context.Context, bitSet, signMinus, inParallel bool) error {
	// t1 = a^2 (sa), t2 = c^2 (sc)
	if inParallel {
		err := executeParallel2(ctx,
			func() error {
				st.t1.Mul(st.a, st.a)
				return nil
			},
			func() error {
				st.t2.Mul(st.c, st.c)
				return nil
			},
		)
		if err != nil {
			return err
		}
	} else {
		st.t1.Mul(st.a, st.a)
		st.t2.Mul(st.c, st.c)
	}

	// t3 = F(2k-1) = sa + sc
	st.t3.Add(st.t1, st.t2)
	// t1 = F(2k+1) = 4*sa - sc + 2*(-1)^k
	st.t1.Lsh(st.t1, 2)
	st.t1.Sub(st.t1, st.t2)
	if signMinus {
		st.t1.SubUint32(st.t1, 2)
	} else {
		st.t1.AddUint32(st.t1, 2)
	}
	// t2 = F(2k) = F(2k+1) - F(2k-1)
	st.t2.Sub(st.t1, st.t3)

	if bitSet {
		// Next index 2k+1 (odd): (a, c) = (F(2k+1), F(2k)) = (t1, t2).
		st.a, st.c, st.t1, st.t2 = st.t1, st.t2, st.a, st.c
	} else {
		// Next index 2k (even): (a, c) = (F(2k), F(2k-1)) = (t2, t3).
		st.a, st.c, st.t2, st.t3 = st.t2, st.t3, st.a, st.c
	}
	return nil
}

// takahashiFinalStep computes F(n) on the final bit (i == 0) in a single GMP
// multiplication for both even and odd n (PERF-11, ANOM-14):
//   - even (n = 2k):   F(2k)   = a * (a + 2*c)
//   - odd  (n = 2k+1): F(2k+1) = (2*a - c) * (2*a + c) + 2*(-1)^k
func (st *gmpTakahashiState) takahashiFinalStep(nOdd, signMinus bool) *gmp.Int {
	if !nOdd {
		st.t1.Lsh(st.c, 1)
		st.t1.Add(st.t1, st.a)
		st.t3.Mul(st.a, st.t1)
		return st.t3
	}
	st.t1.Lsh(st.a, 1)
	st.t2.Sub(st.t1, st.c) // 2*a - c
	st.t1.Add(st.t1, st.c) // 2*a + c
	st.t3.Mul(st.t2, st.t1)
	if signMinus {
		st.t3.SubUint32(st.t3, 2)
	} else {
		st.t3.AddUint32(st.t3, 2)
	}
	return st.t3
}

// toStdBigIntAndClear converts res into a *big.Int while clearing every dead
// gmp.Int before extracting res.Bytes() and clearing res before SetBytes
// allocates the Go big.Int, minimizing peak C+Go RSS (PERF-10).
func (st *gmpTakahashiState) toStdBigIntAndClear(res *gmp.Int) *big.Int {
	for i, b := range st.bufs {
		if b != nil && b != res {
			b.Clear()
			st.bufs[i] = nil
		}
	}
	if res.Sign() == 0 {
		st.clearBuf(res)
		return new(big.Int)
	}
	raw := res.Bytes()
	st.clearBuf(res)
	return new(big.Int).SetBytes(raw)
}

// CalculateCore executes the calculation using GMP's optimized arithmetic.
func (c *GMPCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n == 0 {
		if reporter != nil {
			reporter(1.0)
		}
		return new(big.Int), nil
	}
	if n == 1 {
		if reporter != nil {
			reporter(1.0)
		}
		return big.NewInt(1), nil
	}

	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0
	parallelThreshold := float64(normalizedOpts.ParallelThreshold)

	numBits := bits.Len64(n)
	lastReported := -1.0

	// Consume the leading MSB bits in pure uint64 registers before allocating
	// gmp.Int instances, skipping the first 6-7 CGO iterations (PERF-08, PERF-11).
	fkU64, fk1U64, startBit, done := advanceUint64Prefix(n, numBits)
	if done {
		progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
		return new(big.Int).SetUint64(fkU64), nil
	}

	st := newGMPTakahashiState()
	defer st.clearAll()

	st.a.SetUint64(fkU64)
	st.c.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		bitSet := (n>>i)&1 == 1
		inParallel := useParallel && float64(n>>(i+1))*FibonacciGrowthFactor > parallelThreshold
		if err := st.takahashiStep(ctx, bitSet, signMinus, inParallel); err != nil {
			return nil, err
		}
		signMinus = bitSet
		progress.ReportStepProgress(reporter, &lastReported, i, numBits)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res := st.takahashiFinalStep(n&1 == 1, signMinus)
	progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
	return st.toStdBigIntAndClear(res), nil
}

// takahashiLucasFinalStep computes L(n) on the final bit (i == 0) in a single
// GMP squaring (even n = 2k) or multiplication (odd n = 2k+1) from
// (a, c) = (F(k), F(k-1)) without mutating st.a or st.c:
//   - even (n = 2k):   L(2k)   = (a + 2*c)^2 - 2*(-1)^k
//   - odd  (n = 2k+1): L(2k+1) = (a + 2*c)*(3*a + c) - (-1)^k
func (st *gmpTakahashiState) takahashiLucasFinalStep(nOdd, signMinus bool) *gmp.Int {
	// Form L(k) = a + 2c in t1.
	st.t1.Lsh(st.c, 1)
	st.t1.Add(st.t1, st.a)
	if !nOdd {
		st.t3.Mul(st.t1, st.t1)
		if signMinus {
			st.t3.AddUint32(st.t3, 2)
		} else {
			st.t3.SubUint32(st.t3, 2)
		}
		return st.t3
	}
	// Form L(k+1) = 3a + c in t2.
	st.t2.Lsh(st.a, 1)
	st.t2.Add(st.t2, st.a)
	st.t2.Add(st.t2, st.c)
	st.t3.Mul(st.t1, st.t2)
	if signMinus {
		st.t3.AddUint32(st.t3, 1)
	} else {
		st.t3.SubUint32(st.t3, 1)
	}
	return st.t3
}

func smallGMPSequenceResult(seq string, n uint64) SequenceResult {
	if seq == SequenceLucas {
		return SequenceResult{Lucas: calculateSmallLucas(n)}
	}
	return SequenceResult{Fib: calculateSmall(n), Lucas: calculateSmallLucas(n)}
}

func (st *gmpTakahashiState) finalizeSequence(seq string, nOdd, signMinus bool) SequenceResult {
	var fibOut *big.Int
	if seq == SequencePair {
		fRes := st.takahashiFinalStep(nOdd, signMinus)
		if fRes.Sign() == 0 {
			fibOut = new(big.Int)
		} else {
			fibOut = new(big.Int).SetBytes(fRes.Bytes())
		}
	}
	lRes := st.takahashiLucasFinalStep(nOdd, signMinus)
	return SequenceResult{Fib: fibOut, Lucas: st.toStdBigIntAndClear(lRes)}
}

func (c *GMPCalculator) calculateSequenceCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error) {
	if err := ctx.Err(); err != nil {
		return SequenceResult{}, err
	}
	seq := NormalizeSequence(opts.Sequence)
	if seq == SequenceFib {
		fVal, err := c.CalculateCore(ctx, reporter, n, opts)
		return SequenceResult{Fib: fVal}, err
	}
	if n <= MaxLucasUint64 {
		if reporter != nil {
			reporter(1.0)
		}
		return smallGMPSequenceResult(seq, n), nil
	}

	normalizedOpts := normalizeOptions(opts)
	useParallel := runtime.GOMAXPROCS(0) > 1 && normalizedOpts.ParallelThreshold > 0
	parallelThreshold := float64(normalizedOpts.ParallelThreshold)

	numBits := bits.Len64(n)
	lastReported := -1.0

	fkU64, fk1U64, startBit, done := advanceUint64PrefixForSequence(n, numBits, true)
	if done {
		progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
		return smallGMPSequenceResult(seq, n), nil
	}

	st := newGMPTakahashiState()
	defer st.clearAll()

	st.a.SetUint64(fkU64)
	st.c.SetUint64(fk1U64 - fkU64)
	signMinus := ((n >> (startBit + 1)) & 1) == 1

	for i := startBit; i >= 1; i-- {
		if err := ctx.Err(); err != nil {
			return SequenceResult{}, err
		}

		bitSet := (n>>i)&1 == 1
		inParallel := useParallel && float64(n>>(i+1))*FibonacciGrowthFactor > parallelThreshold
		if err := st.takahashiStep(ctx, bitSet, signMinus, inParallel); err != nil {
			return SequenceResult{}, err
		}
		signMinus = bitSet
		progress.ReportStepProgress(reporter, &lastReported, i, numBits)
	}

	if err := ctx.Err(); err != nil {
		return SequenceResult{}, err
	}

	res := st.finalizeSequence(seq, n&1 == 1, signMinus)
	progress.ReportStepProgress(reporter, &lastReported, 0, numBits)
	return res, nil
}
