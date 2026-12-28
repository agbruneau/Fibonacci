package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"math/bits"
	"runtime"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/bigfft"
)

// TestExecuteMatrixLoop_ParallelGateMatchesGOMAXPROCS guards FIB-08: the task
// semaphore (getTaskSemaphore) sizes itself from runtime.GOMAXPROCS(0), so the
// matrix parallel gate must too. A gate on runtime.NumCPU() would, on a
// multi-core machine running with GOMAXPROCS=1, still allow parallel
// squaring/multiplication (NumCPU() > 1) even though the runtime is
// restricted to a single OS thread, and any goroutines spawned only
// serialize behind the size-1 semaphore. Both must agree on GOMAXPROCS(0).
func TestExecuteMatrixLoop_ParallelGateMatchesGOMAXPROCS(t *testing.T) {
	prev := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(prev)

	framework := NewMatrixFramework()
	var sawParallel bool
	framework.SquareFunc = func(ctx context.Context, dest, mat *matrix, state *matrixState, inParallel bool, fftThreshold int) error {
		if inParallel {
			sawParallel = true
		}
		return squareSymmetricMatrix(ctx, dest, mat, state, inParallel, fftThreshold)
	}

	state := acquireMatrixState()
	defer releaseMatrixState(state)

	opts := Options{ParallelThreshold: 1} // lowest possible threshold: any nonzero matrix bit length qualifies

	_, err := framework.ExecuteMatrixLoop(context.Background(), noopReporter, 100, opts, state)
	if err != nil {
		t.Fatalf("ExecuteMatrixLoop() error = %v", err)
	}

	if sawParallel {
		t.Errorf("SquareFunc invoked with inParallel=true while GOMAXPROCS=1; gate must use runtime.GOMAXPROCS(0), not runtime.NumCPU()")
	}
}

// TestGetTaskSemaphore_SizedByGOMAXPROCS locks in that the shared task
// semaphore capacity tracks runtime.GOMAXPROCS(0) — the same source the
// matrix parallel gate now reads — so the two never disagree again (FIB-08).
func TestGetTaskSemaphore_SizedByGOMAXPROCS(t *testing.T) {
	sem := getTaskSemaphore()
	if got, want := cap(sem), runtime.GOMAXPROCS(0); got != want {
		t.Errorf("cap(getTaskSemaphore()) = %d, want runtime.GOMAXPROCS(0) = %d", got, want)
	}
}

// TestExecuteMatrixLoop_Endpoints verifies all binary-exponentiation endpoint
// shapes in MatrixFramework.ExecuteMatrixLoop: n=0, exponent=0 (n=1), exact
// powers of two (n=2^k+1 where first set bit == final bit), trailing zero bits
// before the first set bit (e.g. n=13, 17, 65), and multi-bit exponents
// exercising the 2-multiply final entry in sequential and parallel modes, plus
// safe matrixState reuse across consecutive calls (PERF-08).
func TestExecuteMatrixLoop_Endpoints(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	framework := NewMatrixFramework()

	// Exercise power-of-two exponents (n-1 = 0,1,2,4,8,16,32,64), trailing-zero
	// exponents (n-1 = 12, 24, 96), and general odd/even exponents.
	indices := []uint64{0, 1, 2, 3, 4, 5, 8, 9, 13, 14, 17, 25, 33, 64, 65, 97, 100, 101}
	modes := []struct {
		name string
		opts Options
	}{
		{"sequential", Options{ParallelThreshold: -1, FFTThreshold: DefaultFFTThreshold}},
		{"parallel", Options{ParallelThreshold: 1, FFTThreshold: DefaultFFTThreshold}},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			state := acquireMatrixState()
			defer releaseMatrixState(state)

			for _, n := range indices {
				state.Reset()
				got, err := framework.ExecuteMatrixLoop(ctx, noopReporter, n, mode.opts, state)
				if err != nil {
					t.Fatalf("ExecuteMatrixLoop(%s, n=%d) error: %v", mode.name, n, err)
				}
				want := independentFib(n)
				if got.Cmp(want) != 0 {
					t.Errorf("ExecuteMatrixLoop(%s, n=%d) = %s, want %s", mode.name, n, got, want)
				}
				if state.res.a == nil {
					t.Fatalf("ExecuteMatrixLoop(%s, n=%d) left nil state.res.a", mode.name, n)
				}
			}
		})
	}

	// Verify canceled context is caught inside multiplyFinalMatrixEntry.
	t.Run("final_entry_cancel", func(t *testing.T) {
		t.Parallel()
		state := acquireMatrixState()
		defer releaseMatrixState(state)
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		for _, par := range []bool{false, true} {
			if err := multiplyFinalMatrixEntry(cctx, state, par, DefaultFFTThreshold); err == nil {
				t.Errorf("multiplyFinalMatrixEntry(canceled, parallel=%v) expected error, got nil", par)
			}
		}
	})

	// Larger even/odd cross-check exercising both parallel and sequential final
	// 2-multiply entry above DefaultParallelThreshold.
	for _, n := range []uint64{50_000, 50_001} {
		t.Run(fmt.Sprintf("large_N=%d", n), func(t *testing.T) {
			t.Parallel()
			want := independentFastDoubling(n)
			for _, mode := range modes {
				state := acquireMatrixState()
				got, err := framework.ExecuteMatrixLoop(ctx, noopReporter, n, mode.opts, state)
				releaseMatrixState(state)
				if err != nil {
					t.Fatalf("ExecuteMatrixLoop(%s, %d) error: %v", mode.name, n, err)
				}
				if got.Cmp(want) != 0 {
					t.Errorf("ExecuteMatrixLoop(%s, %d) mismatch", mode.name, n)
				}
			}
		})
	}
}

// TestShouldParallelizeMatrix_ParallelFFTGuard verifies that
// shouldParallelizeMatrix disables outer matrix parallelism between
// FFTThreshold and ParallelFFTThreshold when both operands enter bigfft, while
// preserving parallelism for asymmetric math/big products and above
// ParallelFFTThreshold (PERF-10, ANOM-08).
func TestShouldParallelizeMatrix_ParallelFFTGuard(t *testing.T) {
	t.Parallel()
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
	}

	cases := []struct {
		name             string
		opts             Options
		minBits, maxBits int
		want             bool
	}{
		{"below_parallel_threshold", opts, 1000, 2000, false},
		{"sub_fft_parallel", opts, 20_000, 50_000, true},
		{"asymmetric_mathbig_stays_parallel", opts, DefaultFFTThreshold - 50_000, DefaultFFTThreshold + 200_000, true},
		{"both_fft_below_threshold_sequential", opts, 500_000, ParallelFFTThreshold - 1, false},
		{"both_fft_at_threshold_sequential", opts, 500_000, ParallelFFTThreshold, false},
		{"both_fft_above_threshold_parallel", opts, 500_000, ParallelFFTThreshold + 1, true},
		{"both_fft_above_max_bits_sequential", opts, 500_000, ParallelFFTMaxBits + 1, false},
		{"fft_disabled_parallel", Options{ParallelThreshold: 4096, FFTThreshold: 0}, 1_000_000, 2_000_000, true},
		{"default_parallel_fallback", Options{ParallelThreshold: 0, FFTThreshold: DefaultFFTThreshold}, 5000, DefaultParallelThreshold + 1, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldParallelizeMatrix(tc.opts, tc.minBits, tc.maxBits); got != tc.want {
				t.Errorf("shouldParallelizeMatrix(%+v, %d, %d) = %v, want %v",
					tc.opts, tc.minBits, tc.maxBits, got, tc.want)
			}
		})
	}
}

// TestSquareSymmetricMatrix_ArbitraryAndFibonacci verifies that
// squareSymmetricMatrix applies the 3-squaring a²-d² optimization when
// a - d == b (Fibonacci Q^k) and preserves the 4-product general path when
// a - d != b (arbitrary symmetric matrices), without mutating mat (PERF-10, ANOM-08).
func TestSquareSymmetricMatrix_ArbitraryAndFibonacci(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Small arbitrary symmetric matrices (a - d != b), positive and negative.
	arbitrary := []*matrix{
		{a: big.NewInt(5), b: big.NewInt(3), c: big.NewInt(3), d: big.NewInt(4)},
		{a: big.NewInt(-7), b: big.NewInt(11), c: big.NewInt(11), d: big.NewInt(13)},
		{a: big.NewInt(100), b: big.NewInt(-25), c: big.NewInt(-25), d: big.NewInt(40)},
	}
	for i, m := range arbitrary {
		want := naiveMatrixMul(m, m)
		origA, origB, origD := new(big.Int).Set(m.a), new(big.Int).Set(m.b), new(big.Int).Set(m.d)
		for _, par := range []bool{false, true} {
			st := acquireMatrixState()
			dest := newMatrix()
			if err := squareSymmetricMatrix(ctx, dest, m, st, par, DefaultFFTThreshold); err != nil {
				releaseMatrixState(st)
				t.Fatalf("arbitrary[%d] par=%v error: %v", i, par, err)
			}
			releaseMatrixState(st)
			assertMatrixEqual(t, fmt.Sprintf("arbitrary[%d]/par=%v", i, par), dest, want)
		}
		if m.a.Cmp(origA) != 0 || m.b.Cmp(origB) != 0 || m.d.Cmp(origD) != 0 {
			t.Errorf("arbitrary[%d] input matrix was mutated", i)
		}
	}

	// 2. Large FFT-regime Fibonacci symmetric matrix Q^200_000 (a - d == b):
	// exercises squareThreeMatrixElementsFFT in both sequential and parallel modes.
	f200k := independentFastDoubling(200_000)
	f200k1 := independentFastDoubling(200_001)
	f200km1 := new(big.Int).Sub(f200k1, f200k)
	q200k := &matrix{a: f200k1, b: f200k, c: f200k, d: f200km1}

	refState := acquireMatrixState()
	want := newMatrix()
	if err := squareSymmetricMatrix(ctx, want, q200k, refState, false, 1<<30); err != nil {
		releaseMatrixState(refState)
		t.Fatalf("reference squareSymmetricMatrix error: %v", err)
	}
	releaseMatrixState(refState)

	for _, par := range []bool{false, true} {
		st := acquireMatrixState()
		got := newMatrix()
		if err := squareSymmetricMatrix(ctx, got, q200k, st, par, 64); err != nil {
			releaseMatrixState(st)
			t.Fatalf("squareSymmetricMatrix FFT (par=%v) error: %v", par, err)
		}
		releaseMatrixState(st)
		assertMatrixEqual(t, fmt.Sprintf("Q^200k/FFT/par=%v", par), got, want)
	}

	// 3. Cancellation check on squareThreeMatrixElementsFFT.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	st := acquireMatrixState()
	defer releaseMatrixState(st)
	if err := squareThreeMatrixElementsFFT(cctx, q200k, st, false); err == nil {
		t.Error("squareThreeMatrixElementsFFT(canceled) expected error, got nil")
	}
}

// TestLocalFFTCache_DeduplicatesStrassenOperands verifies that localFFTCache
// shares forward FFT transforms across the 4 Fibonacci Strassen equalities
// (S1==m1.a, S3==m1.d, S4==m1.b, |S5|==|m2.d|), requiring at most 8 forward
// transforms for the 6 non-zero Strassen products instead of 12 (PERF-10, ANOM-08).
func TestLocalFFTCache_DeduplicatesStrassenOperands(t *testing.T) {
	t.Parallel()
	f1 := independentFastDoubling(200_000)
	f1p := independentFastDoubling(200_001)
	m1 := &matrix{a: f1p, b: f1, c: f1, d: new(big.Int).Sub(f1p, f1)}

	f2 := independentFastDoubling(220_000)
	f2p := independentFastDoubling(220_001)
	m2 := &matrix{a: f2p, b: f2, c: f2, d: new(big.Int).Sub(f2p, f2)}

	st := acquireMatrixState()
	defer releaseMatrixState(st)
	computeStrassenIntermediates(st, m1, m2)

	maxWords := maxWordLenMatrix(m1) + maxWordLenMatrix(m2) + 4
	k, m := bigfft.GetFFTParams(maxWords)
	nWords := bigfft.ValueSize(k, m, 2)
	ba := acquireMatrixBump(st, maxWords)

	cache := localFFTCache{k: k, m: m, nWords: nWords, ba: ba}
	defer cache.release()

	operands := []*big.Int{
		m1.a, m2.a, // P2
		m1.b, m2.c, // P3
		st.s3, st.s7, // P4 (s3 == m1.d)
		st.s1, st.s5, // P5 (s1 == m1.a, |s5| == |m2.d|)
		st.s4, m2.d, // P6 (s4 == m1.b)
		m1.d, st.s8, // P7
	}
	for _, op := range operands {
		if _, err := cache.get(op); err != nil {
			t.Fatalf("localFFTCache.get error: %v", err)
		}
	}
	// 12 operand slots collapse to at most 8 unique forward transforms.
	if cache.count > 8 {
		t.Errorf("localFFTCache.count = %d, want <= 8 (shared Strassen operands should be deduplicated)", cache.count)
	}
}

// TestMatrixExp_LocalFFTSharing_Equivalence10M verifies MatrixExponentiation
// with PERF-10's local FFT sharing, P1==0 skip, a-d==b squaring, and
// ParallelFFTThreshold guard against FastDoubling at F(1.5M) (with low
// FFTThreshold forcing Strassen FFT) and F(10M) (default thresholds).
func TestMatrixExp_LocalFFTSharing_Equivalence10M(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10M matrix equivalence test in -short mode")
	}
	t.Parallel()
	ctx := context.Background()

	cases := []struct {
		name string
		n    uint64
		opts Options
	}{
		{"1.5M_forced_StrassenFFT", 1_500_000, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: 1000, StrassenThreshold: 1024}},
		{"10M_default", 10_000_000, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold, StrassenThreshold: DefaultStrassenThreshold}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fd := &FastDoublingCalculator{}
			want, err := fd.CalculateCore(ctx, noopReporter, tc.n, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold})
			if err != nil {
				t.Fatalf("FastDoubling(%d) error: %v", tc.n, err)
			}
			mx := &MatrixExponentiationCalculator{}
			got, err := mx.CalculateCore(ctx, noopReporter, tc.n, tc.opts)
			if err != nil {
				t.Fatalf("MatrixExp(%d) error: %v", tc.n, err)
			}
			if got.Cmp(want) != 0 {
				t.Errorf("MatrixExp(%d) disagrees with FastDoubling(%d)", tc.n, tc.n)
			}
		})
	}
}

// TestMatrixFibOptimizationsAndGuards verifies the 3-product Fibonacci
// symmetric multiply, 2-squaring Q^(2^i) path, FFT final matrix entry,
// localFFTCache capacity guard (ANOM-10), and matrixStateOversized backing
// capacity check (ANOM-04) (PERF-06).
func TestMatrixFibOptimizationsAndGuards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("FibSymmetric3Prod_And_2Sqr_FFT", func(t *testing.T) {
		t.Parallel()
		f1 := independentFastDoubling(180_000)
		f1p := independentFastDoubling(180_001)
		q1 := &matrix{a: f1p, b: f1, c: f1, d: new(big.Int).Sub(f1p, f1)}

		f2 := independentFastDoubling(190_000)
		f2p := independentFastDoubling(190_001)
		q2 := &matrix{a: f2p, b: f2, c: f2, d: new(big.Int).Sub(f2p, f2)}

		wantProd := naiveMatrixMul(q1, q2)
		for _, par := range []bool{false, true} {
			for _, fftThr := range []int{1 << 30, 64} {
				st := acquireMatrixState()
				dest := newMatrix()
				if err := multiplyMatrices(ctx, dest, q1, q2, st, par, fftThr, 1024); err != nil {
					releaseMatrixState(st)
					t.Fatalf("multiplyMatrices(par=%v, fftThr=%d) error: %v", par, fftThr, err)
				}
				releaseMatrixState(st)
				assertMatrixEqual(t, fmt.Sprintf("fib3prod/par=%v/fft=%d", par, fftThr), dest, wantProd)
			}
		}

		// 2-squaring Q^(2^i) with knownFibDet = +1 (even exponent 180_000).
		wantSqr := naiveMatrixMul(q1, q1)
		for _, par := range []bool{false, true} {
			for _, fftThr := range []int{1 << 30, 64} {
				st := acquireMatrixState()
				st.knownFibDet = 1
				dest := newMatrix()
				if err := squareSymmetricMatrix(ctx, dest, q1, st, par, fftThr); err != nil {
					releaseMatrixState(st)
					t.Fatalf("squareFibPowerMatrix(par=%v, fftThr=%d) error: %v", par, fftThr, err)
				}
				releaseMatrixState(st)
				assertMatrixEqual(t, fmt.Sprintf("fib2sqr/par=%v/fft=%d", par, fftThr), dest, wantSqr)
			}
		}

		// FFT path of multiplyFinalMatrixEntry.
		for _, par := range []bool{false, true} {
			st := acquireMatrixState()
			st.res.Set(q1)
			st.p.Set(q2)
			if err := multiplyFinalMatrixEntry(ctx, st, par, 64); err != nil {
				releaseMatrixState(st)
				t.Fatalf("multiplyFinalMatrixEntry FFT(par=%v) error: %v", par, err)
			}
			got := new(big.Int).Set(st.res.a)
			releaseMatrixState(st)
			if got.Cmp(wantProd.a) != 0 {
				t.Errorf("multiplyFinalMatrixEntry FFT(par=%v) mismatch", par)
			}
		}

		// Non-Fibonacci arbitrary matrices exercise classic 2x2, Strassen, and
		// default strassenThreshold==0 dispatch inside multiplyMatrices.
		arb1 := &matrix{a: big.NewInt(11), b: big.NewInt(7), c: big.NewInt(5), d: big.NewInt(3)}
		arb2 := &matrix{a: big.NewInt(13), b: big.NewInt(17), c: big.NewInt(19), d: big.NewInt(23)}
		wantArb := naiveMatrixMul(arb1, arb2)
		for _, thr := range []int{0, 1, 1024} {
			st := acquireMatrixState()
			dest := newMatrix()
			if err := multiplyMatrices(ctx, dest, arb1, arb2, st, false, DefaultFFTThreshold, thr); err != nil {
				releaseMatrixState(st)
				t.Fatalf("multiplyMatrices(arbitrary, thr=%d) error: %v", thr, err)
			}
			releaseMatrixState(st)
			assertMatrixEqual(t, fmt.Sprintf("arbitrary/thr=%d", thr), dest, wantArb)
		}
	})

	t.Run("LocalFFTCacheCapacityGuard", func(t *testing.T) {
		t.Parallel()
		ba := bigfft.AcquireBumpAllocator(256)
		defer bigfft.ReleaseBumpAllocator(ba)
		cache := localFFTCache{k: 3, m: 1, nWords: bigfft.ValueSize(3, 1, 2), ba: ba}
		defer cache.release()
		for i := range len(cache.entries) {
			cache.entries[i] = localFFTEntry{src: big.NewInt(int64(i + 1))}
		}
		cache.count = len(cache.entries)
		if _, err := cache.get(big.NewInt(999)); err == nil {
			t.Error("expected error when localFFTCache is at full capacity")
		}
	})

	t.Run("MatrixStateOversizedChecksBackingCap", func(t *testing.T) {
		t.Parallel()
		st := acquireMatrixState()
		// Zeroed big.Int with huge retained backing slice must still be caught.
		st.t1.SetBits(make([]big.Word, 0, MaxPooledBitLen/bits.UintSize+16))
		if !matrixStateOversized(st) {
			t.Error("matrixStateOversized must detect oversized backing capacity even when BitLen == 0")
		}
		releaseMatrixState(st)
	})
}
