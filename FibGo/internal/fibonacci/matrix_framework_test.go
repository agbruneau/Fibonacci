package fibonacci

import (
	"context"
	"fmt"
	"runtime"
	"testing"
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
