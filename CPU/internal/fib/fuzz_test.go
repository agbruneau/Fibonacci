package fib

import (
	"context"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func addConsistencySeeds(f *testing.F) {
	for _, n := range []uint64{
		0, 1, 2, 3, 10, 46, 47, 50, 92, 93, 94, 95, 100,
		186, 187, 500, 1000, 1001, 5000, 50_000, 100_000, 150_000,
	} {
		f.Add(n)
	}
}

func FuzzFastDoublingConsistency(f *testing.F) {
	addConsistencySeeds(f)

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	runner := NewRunner(eng)
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, n uint64) {
		if n > 200_000 {
			return
		}
		rFast, err := runner.Calculate(ctx, n, Options{
			Algo:              AlgorithmFast,
			Sequence:          SequencePair,
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      DefaultFFTThreshold,
		}, nil)
		if err != nil {
			t.Fatalf("FastDoubling(%d) failed: %v", n, err)
		}
		rMat, err := runner.Calculate(ctx, n, Options{
			Algo:              AlgorithmMatrix,
			Sequence:          SequencePair,
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      DefaultFFTThreshold,
		}, nil)
		if err != nil {
			t.Fatalf("Matrix(%d) failed: %v", n, err)
		}
		if rFast.Fib.Cmp(rMat.Fib) != 0 || rFast.Lucas.Cmp(rMat.Lucas) != 0 {
			t.Fatalf("FastDoubling vs Matrix mismatch for n=%d", n)
		}
	})
}

func FuzzMatrixConsistency(f *testing.F) {
	addConsistencySeeds(f)

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	runner := NewRunner(eng)
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, n uint64) {
		if n > 200_000 {
			return
		}
		rMat, err := runner.Calculate(ctx, n, Options{
			Algo:              AlgorithmMatrix,
			Sequence:          SequencePair,
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      256,
			StrassenThreshold: 64,
		}, nil)
		if err != nil {
			t.Fatalf("Matrix(%d) failed: %v", n, err)
		}
		rFast, err := runner.Calculate(ctx, n, Options{
			Algo:              AlgorithmFast,
			Sequence:          SequencePair,
			ParallelThreshold: DefaultParallelThreshold,
			FFTThreshold:      DefaultFFTThreshold,
		}, nil)
		if err != nil {
			t.Fatalf("FastDoubling(%d) failed: %v", n, err)
		}
		if rMat.Fib.Cmp(rFast.Fib) != 0 || rMat.Lucas.Cmp(rFast.Lucas) != 0 {
			t.Fatalf("Matrix(FFT=256,Strassen=64) vs FastDoubling mismatch for n=%d", n)
		}
	})
}

func FuzzFibonacciIdentities(f *testing.F) {
	f.Add(uint64(5), uint64(3))
	f.Add(uint64(10), uint64(5))
	f.Add(uint64(20), uint64(10))
	f.Add(uint64(100), uint64(50))
	f.Add(uint64(500), uint64(250))
	f.Add(uint64(1024), uint64(512))
	f.Add(uint64(9999), uint64(5000))

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	runner := NewRunner(eng)
	ctx := context.Background()
	opts := Options{ParallelThreshold: DefaultParallelThreshold}

	f.Fuzz(func(t *testing.T, n, m uint64) {
		if n > 10_000 || m > n || m == 0 {
			return
		}
		fn, err := runner.Calculate(ctx, n, opts, nil)
		if err != nil {
			t.Fatalf("F(%d): %v", n, err)
		}
		fm, err := runner.Calculate(ctx, m, opts, nil)
		if err != nil {
			t.Fatalf("F(%d): %v", m, err)
		}
		fnm, err := runner.Calculate(ctx, n-m, opts, nil)
		if err != nil {
			t.Fatalf("F(%d): %v", n-m, err)
		}

		if n >= 2 && m == n {
			f2n, err := runner.Calculate(ctx, 2*n, opts, nil)
			if err != nil {
				t.Fatalf("F(%d): %v", 2*n, err)
			}
			fn1, err := runner.Calculate(ctx, n+1, opts, nil)
			if err != nil {
				t.Fatalf("F(%d+1): %v", n, err)
			}
			twoFn1 := arith.Lsh(nil, fn1.Fib, 1)
			diff := arith.Sub(nil, twoFn1, fn.Fib)
			want, err := eng.Mul(ctx, nil, fn.Fib, diff, arith.MulOpts{})
			if err != nil {
				t.Fatalf("Mul doubling: %v", err)
			}
			if f2n.Fib.Cmp(want) != 0 {
				t.Fatalf("doubling identity violated at n=%d", n)
			}
		}

		if n > m {
			fn1, err := runner.Calculate(ctx, n+1, opts, nil)
			if err != nil {
				t.Fatalf("F(%d+1): %v", n, err)
			}
			fm1, err := runner.Calculate(ctx, m+1, opts, nil)
			if err != nil {
				t.Fatalf("F(%d+1): %v", m, err)
			}
			left, err := eng.Mul(ctx, nil, fm.Fib, fn1.Fib, arith.MulOpts{})
			if err != nil {
				t.Fatalf("Mul left: %v", err)
			}
			right, err := eng.Mul(ctx, nil, fm1.Fib, fn.Fib, arith.MulOpts{})
			if err != nil {
				t.Fatalf("Mul right: %v", err)
			}
			diff, _ := arith.SubAbs(nil, left, right)
			if diff.Cmp(fnm.Fib) != 0 {
				t.Fatalf("d'Ocagne identity violated at n=%d m=%d", n, m)
			}
		}

		if n >= 1 {
			fnPrev, err := runner.Calculate(ctx, n-1, opts, nil)
			if err != nil {
				t.Fatalf("F(%d-1): %v", n, err)
			}
			fnNext, err := runner.Calculate(ctx, n+1, opts, nil)
			if err != nil {
				t.Fatalf("F(%d+1): %v", n, err)
			}
			prod, err := eng.Mul(ctx, nil, fnPrev.Fib, fnNext.Fib, arith.MulOpts{})
			if err != nil {
				t.Fatalf("Mul Cassini: %v", err)
			}
			sq, err := eng.Sqr(ctx, nil, fn.Fib, arith.MulOpts{})
			if err != nil {
				t.Fatalf("Sqr Cassini: %v", err)
			}
			if n&1 == 0 {
				if prod.Cmp(arith.AddUint64(nil, sq, 1)) != 0 {
					t.Fatalf("Cassini even violated at n=%d", n)
				}
			} else {
				if arith.AddUint64(nil, prod, 1).Cmp(sq) != 0 {
					t.Fatalf("Cassini odd violated at n=%d", n)
				}
			}
		}
	})
}

func FuzzProgressMonotonicity(f *testing.F) {
	for _, n := range []uint64{10, 46, 47, 92, 93, 94, 95, 100, 186, 187, 1000, 5000, 10_000} {
		f.Add(n)
	}

	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	defer func() { _ = eng.Close() }()
	runner := NewRunner(eng)
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, n uint64) {
		if n < 10 || n > 20_000 {
			return
		}
		var lastProgress float64
		_, err := runner.Calculate(ctx, n, Options{ParallelThreshold: DefaultParallelThreshold}, func(p float64) {
			if p < lastProgress {
				t.Fatalf("non-monotonic progress for n=%d: %f -> %f", n, lastProgress, p)
			}
			if p < 0 || p > 1 {
				t.Fatalf("invalid progress for n=%d: %f", n, p)
			}
			lastProgress = p
		})
		if err != nil {
			t.Fatalf("Calculate(%d): %v", n, err)
		}
		if lastProgress != 1.0 {
			t.Fatalf("final progress for n=%d = %f, want 1.0", n, lastProgress)
		}
	})
}
