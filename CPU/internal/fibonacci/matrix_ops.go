package fibonacci

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"runtime"
	"runtime/debug"
	"sync/atomic"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
	"golang.org/x/sync/errgroup"
)

// defaultStrassenThresholdBits is a package-level fallback threshold read by
// multiplyMatrices ONLY when it is handed a zero strassenThreshold. In
// production that never happens: normalizeOptions (options.go) rewrites a zero
// Options.StrassenThreshold to the non-zero DefaultStrassenThreshold (1024)
// before any matrix multiply, so the effective threshold always comes from the
// caller's Options, not this atomic. The knob (and Set/GetDefaultStrassenThreshold)
// therefore exists only as a test-only safety net for callers that bypass
// normalizeOptions and pass 0 directly. Access is atomic for that test use.
var defaultStrassenThresholdBits atomic.Int32

// init sets the test-only fallback Strassen threshold. Not a production tuning
// knob: see defaultStrassenThresholdBits — the production threshold comes from
// normalized Options, which this init value never overrides.
func init() {
	defaultStrassenThresholdBits.Store(DefaultStrassenThreshold)
}

// SetDefaultStrassenThreshold sets the test-only fallback Strassen threshold in
// bits (see defaultStrassenThresholdBits). It does not affect production runs,
// which always carry a non-zero Options.StrassenThreshold. This function is
// thread-safe. The caller is expected to pass a non-negative threshold that
// fits in int32 (practical values are < 10^6).
//
// Out-of-range values outside [math.MinInt32, math.MaxInt32] are ignored so
// narrowing int -> int32 never wraps on 64-bit targets; on 32-bit targets
// every int is already in int32 range, preserving the same no-wrap invariant
// across both 32-bit and 64-bit builds (ANOM-14).
func SetDefaultStrassenThreshold(bits int) {
	if bits < math.MinInt32 || bits > math.MaxInt32 {
		return
	}
	defaultStrassenThresholdBits.Store(int32(bits))
}

// GetDefaultStrassenThreshold returns the test-only fallback Strassen threshold
// in bits (see defaultStrassenThresholdBits). This function is thread-safe.
func GetDefaultStrassenThreshold() int {
	return int(defaultStrassenThresholdBits.Load())
}

// acquireMatrixBump resets and returns state.fftBump when its remaining
// capacity covers single-phase EstimateTransformBumpCapacity(wordLen), or
// acquires a larger pooled BumpAllocator (PERF-01, PERF-10, ANOM-08).
func acquireMatrixBump(state *matrixState, wordLen int) *bigfft.BumpAllocator {
	baCap := bigfft.EstimateTransformBumpCapacity(wordLen)
	ba := state.fftBump
	if ba != nil {
		ba.Reset()
	}
	if ba == nil || ba.Remaining() < baCap {
		bigfft.ReleaseBumpAllocator(ba) // nil-safe
		ba = bigfft.AcquireBumpAllocator(baCap)
		state.fftBump = ba
	}
	return ba
}

// localFFTEntry pairs a source operand with its forward FFT PolValues inside a
// single matrix operation so shared operands (e.g. S1==m1.a, S3==m1.d,
// S4==m1.b, |S5|==|m2.d| in Strassen, or symmetric b==c in 2x2) are transformed
// once locally without touching the global TransformCache (PERF-10, ANOM-08).
type localFFTEntry struct {
	src *big.Int
	pv  bigfft.PolValues
}

// localFFTCache deduplicates forward FFT transforms by absolute magnitude
// within one matrix multiplication call using a fixed-size buffer (at most 14
// distinct operands in 7-product Strassen or 8 in 2x2 multiplication).
type localFFTCache struct {
	ctx     context.Context
	entries [14]localFFTEntry
	count   int
	k       uint
	m       int
	nWords  int
	ba      *bigfft.BumpAllocator
}

func (c *localFFTCache) get(x *big.Int) (*bigfft.PolValues, error) {
	for i := 0; i < c.count; i++ {
		if c.entries[i].src == x || c.entries[i].src.CmpAbs(x) == 0 {
			return &c.entries[i].pv, nil
		}
	}
	if c.count >= len(c.entries) {
		return nil, fmt.Errorf("local FFT cache capacity (%d) exceeded", len(c.entries))
	}
	c.ba.Reset()
	p := bigfft.PolyFromIntPooled(x, c.k, c.m)
	defer p.Release()
	// Consult the global TransformCache on local misses so repeated runs of the
	// same N (TUI replay, calibration, benchmarks — ADR-0010 R1) still hit
	// cached forward transforms, while localFFTCache deduplicates intra-op
	// operands (S1==m1.a, S3==m1.d, S4==m1.b, |S5|==|m2.d|) without extra locks.
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	pv, err := p.TransformCachedWithBumpContext(ctx, c.nWords, c.ba)
	if err != nil {
		return nil, err
	}
	idx := c.count
	c.entries[idx] = localFFTEntry{src: x, pv: pv}
	c.count++
	return &c.entries[idx].pv, nil
}

func (c *localFFTCache) release() {
	for i := 0; i < c.count; i++ {
		c.entries[i].pv.Release()
	}
}

// matrixFFTProduct describes one signed product dst = x * y inside a local FFT
// matrix multiplication batch.
type matrixFFTProduct struct {
	dst  *big.Int
	x, y *big.Int
	px   *bigfft.PolValues
	py   *bigfft.PolValues
	neg  bool
	use  bool
}

// fftMulSignedPolValues multiplies two forward-transformed magnitudes and runs
// the inverse transform — reusing ba across both phases when non-nil on the
// sequential path, or the pool allocator when concurrent — writes into dst,
// and restores the sign (PERF-10, ANOM-08).
func fftMulSignedPolValues(dst *big.Int, m int, px, py *bigfft.PolValues, neg bool, ba *bigfft.BumpAllocator) error {
	return fftMulSignedPolValuesContext(context.Background(), dst, m, px, py, neg, ba)
}

func fftMulSignedPolValuesContext(ctx context.Context, dst *big.Int, m int, px, py *bigfft.PolValues, neg bool, ba *bigfft.BumpAllocator) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var (
		v   bigfft.PolValues
		err error
	)
	if ba != nil {
		ba.Reset()
		v, err = px.MulWithBump(py, ba)
	} else {
		v, err = px.Mul(py)
	}
	if err != nil {
		return err
	}
	defer v.Release()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}

	var p bigfft.Poly
	if ba != nil {
		ba.Reset()
		p, err = v.InvTransformWithBumpContext(ctx, ba)
	} else {
		p, err = v.InvTransformContext(ctx)
	}
	if err != nil {
		return err
	}
	defer p.Release()
	p.M = m
	prev := dst.Bits()
	p.IntToBigInt(dst)
	if dst.Sign() == 0 && cap(prev) > 0 {
		dst.SetBits(prev[:0])
	}
	if neg && dst.Sign() != 0 {
		dst.Neg(dst)
	}
	return nil
}

// matrixFFTBounds computes maximum left/right word and bit lengths across a
// batch of matrix products so one shared FFT shape (k, m, nWords) covers every
// product without wraparound (PERF-10, ANOM-08).
func matrixFFTBounds(products []matrixFFTProduct) (maxLW, maxRW, maxLB, maxRB int) {
	for i := range products {
		maxLW = max(maxLW, len(products[i].x.Bits()))
		maxRW = max(maxRW, len(products[i].y.Bits()))
		maxLB = max(maxLB, products[i].x.BitLen())
		maxRB = max(maxRB, products[i].y.BitLen())
	}
	return maxLW, maxRW, maxLB, maxRB
}

// prepareMatrixFFTProducts resolves zero/small products directly via math/big
// and forward-transforms all FFT-eligible unique operands into cache (PERF-10).
// Options.FFTThreshold is the single authority (EX-C8.1).
func prepareMatrixFFTProducts(ctx context.Context, cache *localFFTCache, products []matrixFFTProduct, fftThreshold int) error {
	for i := range products {
		pr := &products[i]
		sx := pr.x.Sign()
		sy := pr.y.Sign()
		if sx == 0 || sy == 0 {
			pr.dst.SetInt64(0)
			continue
		}
		if fftThreshold > 0 && (pr.x.BitLen() <= fftThreshold || pr.y.BitLen() <= fftThreshold) {
			pr.dst.Mul(pr.x, pr.y)
			continue
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT forward transforms: %w", err)
		}
		px, err := cache.get(pr.x)
		if err != nil {
			return err
		}
		py, err := cache.get(pr.y)
		if err != nil {
			return err
		}
		pr.px = px
		pr.py = py
		pr.neg = (sx < 0) != (sy < 0)
		pr.use = true
	}
	return nil
}

// runMatrixFFTInverseProducts executes the pointwise multiplications and
// inverse transforms for all FFT-flagged entries in products, sequentially on
// ba or concurrently bounded by the package task semaphore (PERF-10).
func runMatrixFFTInverseProducts(ctx context.Context, m int, ba *bigfft.BumpAllocator, products []matrixFFTProduct, inParallel bool) error {
	if !inParallel {
		for i := range products {
			pr := &products[i]
			if !pr.use {
				continue
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("canceled during matrix FFT inverse transforms: %w", err)
			}
			if err := fftMulSignedPolValuesContext(ctx, pr.dst, m, pr.px, pr.py, pr.neg, ba); err != nil {
				return err
			}
		}
		return nil
	}

	sem := getTaskSemaphore()
	g, gctx := errgroup.WithContext(ctx)
	for i := range products {
		pr := &products[i]
		if !pr.use {
			continue
		}
		g.Go(func() error {
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := gctx.Err(); err != nil {
				return err
			}
			return fftMulSignedPolValuesContext(gctx, pr.dst, m, pr.px, pr.py, pr.neg, nil)
		})
	}
	return g.Wait()
}

func releaseMatrixBumpForNTT(state *matrixState) {
	if state.fftBump != nil {
		bigfft.DiscardBumpAllocator(state.fftBump)
		state.fftBump = nil
		bigfft.PurgeLargeWordPools()
		runtime.GC()
		debug.FreeOSMemory()
	}
}

func executeMatrixNTTProducts(ctx context.Context, state *matrixState, products []matrixFFTProduct, fftThreshold int) error {
	releaseMatrixBumpForNTT(state)
	compact := compactNTTFromContext(ctx)
	for i := range products {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix NTT products: %w", err)
		}
		pr := &products[i]
		sx := pr.x.Sign()
		sy := pr.y.Sign()
		if sx == 0 || sy == 0 {
			pr.dst.SetInt64(0)
			continue
		}
		if fftThreshold > 0 && (pr.x.BitLen() <= fftThreshold || pr.y.BitLen() <= fftThreshold) {
			pr.dst.Mul(pr.x, pr.y)
			continue
		}
		prev := pr.dst.Bits()
		outWords, err := bigfft.MulNTTFinalToContext(ctx, prev, pr.x.Bits(), pr.y.Bits(), nil, nil, compact)
		if err != nil {
			return err
		}
		if len(outWords) == 0 && cap(prev) > 0 {
			pr.dst.SetBits(prev[:0])
		} else {
			pr.dst.SetBits(outWords)
		}
		if (sx < 0) != (sy < 0) && pr.dst.Sign() != 0 {
			pr.dst.Neg(pr.dst)
		}
	}
	return nil
}

// executeMatrixFFTProducts transforms all unique operands in products once via
// localFFTCache and computes each product into its destination big.Int, or
// routes to 3-prime 64-bit NTT once targetWords >= bigfft.NTTThresholdWords().
// Operands that are zero or at/below fftThreshold fall back to math/big.Mul
// (EX-C8.1, EX-C9.2).
func executeMatrixFFTProducts(ctx context.Context, state *matrixState, products []matrixFFTProduct, inParallel bool, fftThreshold int) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT transforms: %w", err)
	}

	maxLeftWords, maxRightWords, maxLeftBits, maxRightBits := matrixFFTBounds(products)
	targetWords := maxLeftWords + maxRightWords + FFTSafetyMarginWords
	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		return executeMatrixNTTProducts(ctx, state, products, fftThreshold)
	}

	// Lazily warm bigfft pools because local FFT sharing bypasses smartMultiply
	// (PERF-07, PERF-10).
	warmFFTPoolsForOperandBits(avgOperandBits(maxLeftBits, maxRightBits), 0)

	k, m := bigfft.GetFFTParams(targetWords)
	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireMatrixBump(state, maxLeftWords+maxRightWords)

	cache := localFFTCache{ctx: ctx, k: k, m: m, nWords: nWords, ba: ba}
	defer cache.release()

	if err := prepareMatrixFFTProducts(ctx, &cache, products, fftThreshold); err != nil {
		return err
	}
	return runMatrixFFTInverseProducts(ctx, m, ba, products, inParallel)
}

// shouldUseMatrixFFT reports whether both matrices exceed fftThreshold,
// making local intra-op FFT sharing profitable (EX-C8.1).
func shouldUseMatrixFFT(m1, m2 *matrix, fftThreshold int) bool {
	if fftThreshold <= 0 {
		return false
	}
	return maxBitLenMatrix(m1) > fftThreshold && maxBitLenMatrix(m2) > fftThreshold
}

// isFibSymMatrix reports whether m satisfies the Fibonacci symmetric invariant
// b == c and a - d == b (which holds for every Q^k and linear combination
// x*Q + y*I, without assuming any determinant) (PERF-06).
func isFibSymMatrix(m *matrix, scratch *big.Int) bool {
	if m.b.Cmp(m.c) != 0 {
		return false
	}
	scratch.Sub(m.a, m.d)
	return scratch.Cmp(m.b) == 0
}

// multiplyMatrixFibSymmetric multiplies two Fibonacci symmetric matrices
// (b == c and a - d == b) using only 3 products instead of 6–8:
//
//	C11 = a1*a2 + b1*b2
//	C22 = b1*b2 + d1*d2
//	C12 = C21 = C11 - C22 = a1*a2 - d1*d2
//
// Proof: a1*b2 + b1*d2 = (b1+d1)*b2 + b1*d2 = b1*b2 + d1*b2 + b1*d2 =
// (b1+d1)*(b2+d2) - d1*d2 = a1*a2 - d1*d2 (PERF-06).
func multiplyMatrixFibSymmetric(ctx context.Context, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: state.p1, x: m1.a, y: m2.a}
		state.fftProds[1] = matrixFFTProduct{dst: state.p2, x: m1.b, y: m2.b}
		state.fftProds[2] = matrixFFTProduct{dst: state.p3, x: m1.d, y: m2.d}
		if err := executeMatrixFFTProducts(ctx, state, state.fftProds[:3], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		state.mulTasks[0] = multiplicationTask{&state.p1, m1.a, m2.a, fftThreshold}
		state.mulTasks[1] = multiplicationTask{&state.p2, m1.b, m2.b, fftThreshold}
		state.mulTasks[2] = multiplicationTask{&state.p3, m1.d, m2.d, fftThreshold}
		if err := executeTasks[multiplicationTask, *multiplicationTask](ctx, state.mulTasks[:3], inParallel); err != nil {
			return err
		}
	}

	dest.a.Add(state.p1, state.p2)
	dest.d.Add(state.p2, state.p3)
	dest.b.Sub(dest.a, dest.d)
	dest.c.Set(dest.b)
	return nil
}

// multiplyMatrices dynamically selects the fastest exact multiplication
// algorithm for m1*m2:
//   - When both operands satisfy the Fibonacci symmetric invariant (b == c and
//     a - d == b), it uses the 3-product identity (PERF-06).
//   - Otherwise it switches between classic 2x2 (8 products) and
//     Strassen-Winograd (7 products) based on strassenThreshold.
func multiplyMatrices(ctx context.Context, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold, strassenThreshold int) error {
	if isFibSymMatrix(m1, state.s1) && isFibSymMatrix(m2, state.s2) {
		return multiplyMatrixFibSymmetric(ctx, dest, m1, m2, state, inParallel, fftThreshold)
	}
	strassenThresholdBits := strassenThreshold
	if strassenThresholdBits == 0 {
		strassenThresholdBits = GetDefaultStrassenThreshold()
	}
	if maxBitLenTwoMatrices(m1, m2) <= strassenThresholdBits {
		return multiplyMatrix2x2(ctx, dest, m1, m2, state, inParallel, fftThreshold)
	}
	return multiplyMatrixStrassen(ctx, dest, m1, m2, state, inParallel, fftThreshold)
}

// multiplyMatrixStrassen implements the Strassen-Winograd algorithm for 2x2 matrices.
// This variant reduces the number of additions/subtractions from 18 to 15 compared to
// the standard Strassen algorithm, while maintaining 7 multiplications (6 on
// Fibonacci Q-powers where S2 = A21 + A22 - A11 == 0 implies P1 == 0) (PERF-10, ANOM-08).
//
// Parameters:
//   - dest: The destination matrix.
//   - m1: The first matrix operand.
//   - m2: The second matrix operand.
//   - state: The matrix state providing temporary storage.
//   - inParallel: Whether to execute the operation in parallel.
//   - fftThreshold: The threshold for using FFT-based multiplication.
//
// Returns:
//   - error: An error if the calculation failed.
func multiplyMatrixStrassen(ctx context.Context, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	// 1. Pre-computations (S1-S8)
	computeStrassenIntermediates(state, m1, m2)

	// On all Fibonacci Q^r matrices, S2 = F(r) + F(r-1) - F(r+1) == 0, so
	// P1 = S2 * S6 == 0 identically (cutting 7 products down to 6 while
	// preserving full 7-product correctness for arbitrary matrices) (PERF-10, ANOM-08).
	skipP1 := state.s2.Sign() == 0 || state.s6.Sign() == 0
	if skipP1 {
		state.p1.SetInt64(0)
	}

	// 2. Execute multiplications: use local intra-op FFT transform sharing
	// above fftThreshold (bypassing global TransformCache thrashing and sharing
	// S1==m1.a, S3==m1.d, S4==m1.b, |S5|==|m2.d|), or pre-allocated matrixState
	// task buffers below fftThreshold (0 heap task escapes, preserving
	// executeTasks seam per ADR-0008 R2) (PERF-10, ANOM-08).
	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		nProds := 0
		if !skipP1 {
			state.fftProds[nProds] = matrixFFTProduct{dst: state.p1, x: state.s2, y: state.s6}
			nProds++
		}
		state.fftProds[nProds] = matrixFFTProduct{dst: state.p2, x: m1.a, y: m2.a}
		state.fftProds[nProds+1] = matrixFFTProduct{dst: state.p3, x: m1.b, y: m2.c}
		state.fftProds[nProds+2] = matrixFFTProduct{dst: state.p4, x: state.s3, y: state.s7}
		state.fftProds[nProds+3] = matrixFFTProduct{dst: state.p5, x: state.s1, y: state.s5}
		state.fftProds[nProds+4] = matrixFFTProduct{dst: state.p6, x: state.s4, y: m2.d}
		state.fftProds[nProds+5] = matrixFFTProduct{dst: state.p7, x: m1.d, y: state.s8}
		nProds += 6
		if err := executeMatrixFFTProducts(ctx, state, state.fftProds[:nProds], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		nTasks := 0
		if !skipP1 {
			state.mulTasks[nTasks] = multiplicationTask{&state.p1, state.s2, state.s6, fftThreshold}
			nTasks++
		}
		state.mulTasks[nTasks] = multiplicationTask{&state.p2, m1.a, m2.a, fftThreshold}
		state.mulTasks[nTasks+1] = multiplicationTask{&state.p3, m1.b, m2.c, fftThreshold}
		state.mulTasks[nTasks+2] = multiplicationTask{&state.p4, state.s3, state.s7, fftThreshold}
		state.mulTasks[nTasks+3] = multiplicationTask{&state.p5, state.s1, state.s5, fftThreshold}
		state.mulTasks[nTasks+4] = multiplicationTask{&state.p6, state.s4, m2.d, fftThreshold}
		state.mulTasks[nTasks+5] = multiplicationTask{&state.p7, m1.d, state.s8, fftThreshold}
		nTasks += 6
		if err := executeTasks[multiplicationTask, *multiplicationTask](ctx, state.mulTasks[:nTasks], inParallel); err != nil {
			return err
		}
	}

	// 3. Post-computations and Assembly
	assembleStrassenResult(dest, state)

	return nil
}

// computeStrassenIntermediates performs the 8 additions/subtractions required
// for the pre-computation phase of Strassen's algorithm (Winograd variant).
//
// Parameters:
//   - state: The matrix state providing temporary storage (S1-S8).
//   - m1: The first matrix operand.
//   - m2: The second matrix operand.
func computeStrassenIntermediates(state *matrixState, m1, m2 *matrix) {
	// Map temporaries to state variables
	s1, s2, s3, s4 := state.s1, state.s2, state.s3, state.s4
	s5, s6, s7, s8 := state.s5, state.s6, state.s7, state.s8

	// Pre-computations
	s1.Add(m1.c, m1.d) // S1: A21 + A22
	s2.Sub(s1, m1.a)   // S2: S1 - A11
	s3.Sub(m1.a, m1.c) // S3: A11 - A21
	s4.Sub(m1.b, s2)   // S4: A12 - S2
	s5.Sub(m2.b, m2.a) // S5: B12 - B11
	s6.Sub(m2.d, s5)   // S6: B22 - S5
	s7.Sub(m2.d, m2.b) // S7: B22 - B12
	s8.Sub(s6, m2.c)   // S8: S6 - B21
}

// assembleStrassenResult performs the post-computations (T1, T2) and
// assembles the final result matrix.
//
// Parameters:
//   - dest: The destination matrix.
//   - state: The matrix state with computed products (P1-P7) and temporaries.
func assembleStrassenResult(dest *matrix, state *matrixState) {
	// Map temporaries
	p1, p2, p3, p4 := state.p1, state.p2, state.p3, state.p4
	p5, p6, p7 := state.p5, state.p6, state.p7
	t1, t2 := state.t1, state.t2

	// Post-computations
	t1.Add(p1, p2) // T1: P1 + P2
	t2.Add(t1, p4) // T2: T1 + P4

	// Calculate final matrix elements
	// C11: P2 + P3
	dest.a.Add(p2, p3)

	// C12: T1 + P5 + P6
	dest.b.Add(t1, p5)
	dest.b.Add(dest.b, p6)

	// C21: T2 - P7
	dest.c.Sub(t2, p7)

	// C22: T2 + P5
	dest.d.Add(t2, p5)
}

// fftSqrMatrixElement squares x into dst using state.fftBump and
// TransformCachedWithBump (preserving ADR-0010 R1 cache replay wins while
// reusing state.fftBump across forward, pointwise, and inverse phases)
// (PERF-06, PERF-10, ANOM-08).
func fftSqrMatrixElement(ctx context.Context, dst, x *big.Int, ba *bigfft.BumpAllocator) error {
	if x.Sign() == 0 {
		dst.SetInt64(0)
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	xWords := len(x.Bits())
	k, m := bigfft.GetFFTParams(2*xWords + FFTSafetyMarginWords)
	nWords := bigfft.ValueSize(k, m, 2)

	ba.Reset()
	px := bigfft.PolyFromIntPooled(x, k, m)
	defer px.Release()
	pv, err := px.TransformCachedWithBumpContext(ctx, nWords, ba)
	px.Release()
	if err != nil {
		return err
	}
	defer pv.Release()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}

	ba.Reset()
	v, err := pv.SqrWithBump(ba)
	if err != nil {
		return err
	}
	defer v.Release()
	// Release forward transform early before InvTransformWithBump allocates
	// the output Poly backing array (idempotent with defer above).
	pv.Release()

	ba.Reset()
	p, err := v.InvTransformWithBumpContext(ctx, ba)
	if err != nil {
		return err
	}
	defer p.Release()
	p.M = m
	p.IntToBigInt(dst)
	return nil
}

// squareTwoMatrixElementsFFT computes state.t2 = b² and state.t3 = d² locally
// via bigfft (or 3-prime 64-bit NTT once targetWords >= bigfft.NTTThresholdWords()).
func squareTwoMatrixElementsFFT(ctx context.Context, mat *matrix, state *matrixState, inParallel bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT squaring: %w", err)
	}

	maxWords := max(len(mat.b.Bits()), len(mat.d.Bits()))
	targetWords := 2*maxWords + FFTSafetyMarginWords
	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		releaseMatrixBumpForNTT(state)
		if err := nttSquareInto(ctx, state.t2, mat.b); err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
		}
		return nttSquareInto(ctx, state.t3, mat.d)
	}

	warmFFTPoolsForOperandBits(max(mat.b.BitLen(), mat.d.BitLen()), 0)
	ba := acquireMatrixBump(state, 2*maxWords)

	if !inParallel {
		if err := fftSqrMatrixElement(ctx, state.t2, mat.b, ba); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
		}
		return fftSqrMatrixElement(ctx, state.t3, mat.d, ba)
	}

	k, m := bigfft.GetFFTParams(targetWords)
	nWords := bigfft.ValueSize(k, m, 2)

	ba.Reset()
	var bPoly, dPoly bigfft.PolValues
	parErr := executeParallel2(ctx,
		func() error {
			workerBA := bigfft.AcquireBumpAllocator(bigfft.EstimateTransformBumpCapacity(2 * maxWords))
			defer bigfft.ReleaseBumpAllocator(workerBA)
			pd := bigfft.PolyFromIntPooled(mat.d, k, m)
			defer pd.Release()
			var dErr error
			dPoly, dErr = pd.TransformCachedWithBumpContext(ctx, nWords, workerBA)
			return dErr
		},
		func() error {
			pb := bigfft.PolyFromIntPooled(mat.b, k, m)
			defer pb.Release()
			var bErr error
			bPoly, bErr = pb.TransformCachedWithBumpContext(ctx, nWords, ba)
			return bErr
		},
	)
	if parErr != nil {
		bPoly.Release()
		dPoly.Release()
		return parErr
	}
	defer bPoly.Release()
	defer dPoly.Release()

	return executeTwoFFTSquares(ctx, &bPoly, &dPoly, state.t2, state.t3, m, ba, true)
}

// squareThreeMatrixElementsFFT computes state.t1 = a², state.t2 = b², and
// state.t3 = d² locally via bigfft (or 3-prime 64-bit NTT once
// targetWords >= bigfft.NTTThresholdWords()).
func squareThreeMatrixElementsFFT(ctx context.Context, mat *matrix, state *matrixState, inParallel bool) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled before matrix FFT squaring: %w", err)
	}

	maxWords := max(len(mat.a.Bits()), len(mat.b.Bits()), len(mat.d.Bits()))
	targetWords := 2*maxWords + FFTSafetyMarginWords
	if thresh := bigfft.NTTThresholdWords(); thresh > 0 && targetWords >= thresh {
		releaseMatrixBumpForNTT(state)
		if err := nttSquareInto(ctx, state.t1, mat.a); err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
		}
		if err := nttSquareInto(ctx, state.t2, mat.b); err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("canceled during matrix NTT squaring: %w", ctxErr)
		}
		return nttSquareInto(ctx, state.t3, mat.d)
	}

	warmFFTPoolsForOperandBits(max(mat.a.BitLen(), mat.b.BitLen(), mat.d.BitLen()), 0)
	ba := acquireMatrixBump(state, 2*maxWords)

	if inParallel {
		return squareThreeMatrixElementsFFTParallel(ctx, mat, state, maxWords, ba)
	}

	if err := fftSqrMatrixElement(ctx, state.t1, mat.a, ba); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
	}
	if err := fftSqrMatrixElement(ctx, state.t2, mat.b, ba); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("canceled during matrix FFT squaring: %w", err)
	}
	return fftSqrMatrixElement(ctx, state.t3, mat.d, ba)
}

// squareThreeMatrixElementsFFTParallel runs forward transforms sequentially on
// ba and dispatches the 3 pointwise-Sqr + InvTransform passes concurrently via
// executeParallel3 (PERF-10, ANOM-08).
func squareThreeMatrixElementsFFTParallel(ctx context.Context, mat *matrix, state *matrixState, maxWords int, ba *bigfft.BumpAllocator) error {
	k, m := bigfft.GetFFTParams(2*maxWords + FFTSafetyMarginWords)
	nWords := bigfft.ValueSize(k, m, 2)

	ba.Reset()
	pa := bigfft.PolyFromIntPooled(mat.a, k, m)
	defer pa.Release()
	aPoly, err := pa.TransformCachedWithBumpContext(ctx, nWords, ba)
	pa.Release()
	if err != nil {
		return err
	}
	defer aPoly.Release()

	ba.Reset()
	pb := bigfft.PolyFromIntPooled(mat.b, k, m)
	defer pb.Release()
	bPoly, err := pb.TransformCachedWithBumpContext(ctx, nWords, ba)
	pb.Release()
	if err != nil {
		return err
	}
	defer bPoly.Release()

	ba.Reset()
	pd := bigfft.PolyFromIntPooled(mat.d, k, m)
	defer pd.Release()
	dPoly, err := pd.TransformCachedWithBumpContext(ctx, nWords, ba)
	pd.Release()
	if err != nil {
		return err
	}
	defer dPoly.Release()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}

	op1 := func() error {
		v, sqrErr := aPoly.Sqr()
		if sqrErr != nil {
			return sqrErr
		}
		aPoly.Release()
		return fftInvTransformPolValues(ctx, state.t1, m, v, nil)
	}
	op2 := func() error {
		v, sqrErr := bPoly.Sqr()
		if sqrErr != nil {
			return sqrErr
		}
		bPoly.Release()
		return fftInvTransformPolValues(ctx, state.t2, m, v, nil)
	}
	op3 := func() error {
		ba.Reset()
		v, sqrErr := dPoly.SqrWithBump(ba)
		if sqrErr != nil {
			return sqrErr
		}
		dPoly.Release()
		return fftInvTransformPolValues(ctx, state.t3, m, v, ba)
	}
	return executeParallel3(ctx, op1, op2, op3)
}

// squareFibPowerMatrix squares a Fibonacci Q^(2^i) matrix with known
// determinant s = state.knownFibDet in {-1, +1} using only 2 squarings
// (b² and d², omitting the largest element a²):
//
//	dest.a = 4*b² - d² + 2*s
//	dest.d = b² + d²
//	dest.b = dest.c = dest.a - dest.d
//
// Derivation: a = b + d and a*d - b² = s => b*d = b² - d² + s =>
// a² = b² + 2*b*d + d² = 3*b² - d² + 2*s (PERF-06).
func squareFibPowerMatrix(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	useFFT := fftThreshold > 0 &&
		mat.b.BitLen() > fftThreshold && mat.d.BitLen() > fftThreshold
	if useFFT {
		if err := squareTwoMatrixElementsFFT(ctx, mat, state, inParallel); err != nil {
			return err
		}
	} else {
		state.sqrTasks[0] = squaringTask{&state.t2, mat.b, fftThreshold}
		state.sqrTasks[1] = squaringTask{&state.t3, mat.d, fftThreshold}
		if err := executeTasks[squaringTask, *squaringTask](ctx, state.sqrTasks[:2], inParallel); err != nil {
			return err
		}
	}

	dest.a.Lsh(state.t2, 2)
	dest.a.Sub(dest.a, state.t3)
	if state.knownFibDet < 0 {
		subTwoInPlace(dest.a)
	} else {
		addTwoInPlace(dest.a)
	}
	dest.d.Add(state.t2, state.t3)
	dest.b.Sub(dest.a, dest.d)
	dest.c.Set(dest.b)
	return nil
}

// squareSymmetricMatrix computes the square of a symmetric matrix.
//
// This function reduces the number of integer multiplications required to
// square a symmetric matrix (where b == c):
//   - For Q^(2^i) powers whose determinant is provided in state.knownFibDet
//     ({-1, +1}) and a - d == b, it computes only 2 squarings (b², d²) (PERF-06).
//   - For any other matrix satisfying a - d == b, b*(a+d) = a² - d² reduces 4
//     multiplications to 3 squarings (PERF-10, ANOM-08).
//   - For arbitrary symmetric matrices (a - d != b), the general 4-product path
//     (3 squarings + 1 multiplication via executeMixedTasks) is preserved.
func squareSymmetricMatrix(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	// Check the Fibonacci symmetric invariant a - d == b in O(words) without
	// mutating mat.
	state.t5.Sub(mat.a, mat.d)
	isFibSym := state.t5.Cmp(mat.b) == 0

	if isFibSym && state.knownFibDet != 0 {
		return squareFibPowerMatrix(ctx, dest, mat, state, inParallel, fftThreshold)
	}

	if isFibSym {
		useFFT := fftThreshold > 0 &&
			mat.a.BitLen() > fftThreshold && mat.b.BitLen() > fftThreshold && mat.d.BitLen() > fftThreshold
		if useFFT {
			if err := squareThreeMatrixElementsFFT(ctx, mat, state, inParallel); err != nil {
				return err
			}
		} else {
			state.sqrTasks[0] = squaringTask{&state.t1, mat.a, fftThreshold}
			state.sqrTasks[1] = squaringTask{&state.t2, mat.b, fftThreshold}
			state.sqrTasks[2] = squaringTask{&state.t3, mat.d, fftThreshold}
			if err := executeTasks[squaringTask, *squaringTask](ctx, state.sqrTasks[:3], inParallel); err != nil {
				return err
			}
		}
		state.t4.Sub(state.t1, state.t3) // b*(a+d) = a² - d²
		dest.a.Add(state.t1, state.t2)
		dest.b.Set(state.t4)
		dest.c.Set(state.t4)
		dest.d.Add(state.t2, state.t3)
		return nil
	}

	// General symmetric matrix path (a - d != b): 3 squarings + b*(a+d).
	state.t5.Add(mat.a, mat.d)
	state.sqrTasks[0] = squaringTask{&state.t1, mat.a, fftThreshold}
	state.sqrTasks[1] = squaringTask{&state.t2, mat.b, fftThreshold}
	state.sqrTasks[2] = squaringTask{&state.t3, mat.d, fftThreshold}
	state.mulTasks[0] = multiplicationTask{&state.t4, mat.b, state.t5, fftThreshold}

	if err := executeMixedTasks(ctx, state.sqrTasks[:3], state.mulTasks[:1], inParallel); err != nil {
		return err
	}

	dest.a.Add(state.t1, state.t2)
	dest.b.Set(state.t4)
	dest.c.Set(state.t4)
	dest.d.Add(state.t2, state.t3)
	return nil
}

// multiplyMatrix2x2 performs a classic 2x2 matrix multiplication (8 products).
// Above fftThreshold it shares forward FFT transforms locally across rows and
// columns via localFFTCache (6 forward transforms for symmetric matrices, 8 for
// general matrices instead of 16); below fftThreshold it uses pre-allocated
// state.mulTasks (0 heap task escapes) (PERF-10, ANOM-08).
//
// Parameters:
//   - dest: The destination matrix.
//   - m1: The first matrix operand.
//   - m2: The second matrix operand.
//   - state: The matrix state providing temporary storage.
//   - inParallel: Whether to execute the operation in parallel.
//   - fftThreshold: The threshold for using FFT-based multiplication.
//
// Returns:
//   - error: An error if the calculation failed.
func multiplyMatrix2x2(ctx context.Context, dest, m1, m2 *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
	// m1 = [[a,b],[c,d]], m2 = [[e,f],[g,h]]
	// a = a*e + b*g, b = a*f + b*h, c = c*e + d*g, d = c*f + d*h
	if shouldUseMatrixFFT(m1, m2, fftThreshold) {
		state.fftProds[0] = matrixFFTProduct{dst: state.p1, x: m1.a, y: m2.a}
		state.fftProds[1] = matrixFFTProduct{dst: state.p2, x: m1.b, y: m2.c}
		state.fftProds[2] = matrixFFTProduct{dst: state.p3, x: m1.a, y: m2.b}
		state.fftProds[3] = matrixFFTProduct{dst: state.p4, x: m1.b, y: m2.d}
		state.fftProds[4] = matrixFFTProduct{dst: state.p5, x: m1.c, y: m2.a}
		state.fftProds[5] = matrixFFTProduct{dst: state.p6, x: m1.d, y: m2.c}
		state.fftProds[6] = matrixFFTProduct{dst: state.s1, x: m1.c, y: m2.b}
		state.fftProds[7] = matrixFFTProduct{dst: state.s2, x: m1.d, y: m2.d}
		if err := executeMatrixFFTProducts(ctx, state, state.fftProds[:8], inParallel, fftThreshold); err != nil {
			return err
		}
	} else {
		state.mulTasks[0] = multiplicationTask{&state.p1, m1.a, m2.a, fftThreshold}
		state.mulTasks[1] = multiplicationTask{&state.p2, m1.b, m2.c, fftThreshold}
		state.mulTasks[2] = multiplicationTask{&state.p3, m1.a, m2.b, fftThreshold}
		state.mulTasks[3] = multiplicationTask{&state.p4, m1.b, m2.d, fftThreshold}
		state.mulTasks[4] = multiplicationTask{&state.p5, m1.c, m2.a, fftThreshold}
		state.mulTasks[5] = multiplicationTask{&state.p6, m1.d, m2.c, fftThreshold}
		state.mulTasks[6] = multiplicationTask{&state.s1, m1.c, m2.b, fftThreshold}
		state.mulTasks[7] = multiplicationTask{&state.s2, m1.d, m2.d, fftThreshold}
		if err := executeTasks[multiplicationTask, *multiplicationTask](ctx, state.mulTasks[:8], inParallel); err != nil {
			return err
		}
	}

	dest.a.Add(state.p1, state.p2)
	dest.b.Add(state.p3, state.p4)
	dest.c.Add(state.p5, state.p6)
	dest.d.Add(state.s1, state.s2)
	return nil
}

// maxWordLenMatrix returns the maximum big.Word slice length among the 4
// elements of m.
func maxWordLenMatrix(m *matrix) int {
	return max(len(m.a.Bits()), len(m.b.Bits()), len(m.c.Bits()), len(m.d.Bits()))
}

// maxBitLenMatrix returns the maximum bit length among the 4 elements
// of the matrix. This function caches BitLen() calls to avoid redundant
// traversals of the internal big.Int representation.
//
// Parameters:
//   - m: The matrix to check.
//
// Returns:
//   - int: The maximum bit length found.
func maxBitLenMatrix(m *matrix) int {
	// Cache all BitLen() calls first to avoid redundant traversals
	aLen := m.a.BitLen()
	bLen := m.b.BitLen()
	cLen := m.c.BitLen()
	dLen := m.d.BitLen()

	maxLen := aLen
	if bLen > maxLen {
		maxLen = bLen
	}
	if cLen > maxLen {
		maxLen = cLen
	}
	if dLen > maxLen {
		maxLen = dLen
	}
	return maxLen
}

// maxBitLenTwoMatrices returns the maximum bit length between all elements
// of two matrices. This function is optimized to cache BitLen() calls.
//
// Parameters:
//   - m1: The first matrix.
//   - m2: The second matrix.
//
// Returns:
//   - int: The overall maximum bit length.
func maxBitLenTwoMatrices(m1, m2 *matrix) int {
	maxLen := maxBitLenMatrix(m1)
	if v := maxBitLenMatrix(m2); v > maxLen {
		maxLen = v
	}
	return maxLen
}
