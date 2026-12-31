package fib

import (
	"context"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
	"pgregory.net/rapid"
)

func propertyTestOpts(algo Algorithm) Options {
	return Options{
		Algo:              algo,
		ParallelThreshold: 4096,
		// 2048 bits ensures F(n) for n in [6000..25000] (~4165..17356 bits) genuinely exercises Tier 2 Fermat FFT.
		FFTThreshold: 2048,
	}
}

func propertyMulOpts() arith.MulOpts {
	return arith.MulOpts{FFTThresholdBits: 2048}
}

func TestCassini_Rapid(t *testing.T) {
	t.Parallel()
	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()

	for _, algo := range []Algorithm{AlgorithmFast, AlgorithmMatrix} {
		t.Run(string(algo), func(t *testing.T) {
			t.Parallel()
			opts := propertyTestOpts(algo)
			rapid.Check(t, func(rt *rapid.T) {
				n := rapid.Uint64Range(1, 25_000).Draw(rt, "n")
				rPrev, err := runner.Calculate(ctx, n-1, opts, nil)
				if err != nil {
					rt.Fatalf("F(%d-1): %v", n, err)
				}
				rCur, err := runner.Calculate(ctx, n, opts, nil)
				if err != nil {
					rt.Fatalf("F(%d): %v", n, err)
				}
				rNext, err := runner.Calculate(ctx, n+1, opts, nil)
				if err != nil {
					rt.Fatalf("F(%d+1): %v", n, err)
				}

				prod, err := eng.Mul(ctx, nil, rPrev.Fib, rNext.Fib, propertyMulOpts())
				if err != nil {
					rt.Fatalf("Mul: %v", err)
				}
				fnSq, err := eng.Sqr(ctx, nil, rCur.Fib, propertyMulOpts())
				if err != nil {
					rt.Fatalf("Sqr: %v", err)
				}
				if n&1 == 0 {
					want := arith.AddUint64(nil, fnSq, 1)
					if prod.Cmp(want) != 0 {
						rt.Fatalf("Cassini even failed at n=%d", n)
					}
				} else {
					lhs := arith.AddUint64(nil, prod, 1)
					if lhs.Cmp(fnSq) != 0 {
						rt.Fatalf("Cassini odd failed at n=%d", n)
					}
				}
			})
		})
	}
}

func TestDOcagne_Rapid(t *testing.T) {
	t.Parallel()
	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()
	opts := propertyTestOpts(AlgorithmFast)

	rapid.Check(t, func(rt *rapid.T) {
		m := rapid.Uint64Range(1, 10_000).Draw(rt, "m")
		delta := rapid.Uint64Range(1, 10_000).Draw(rt, "delta")
		n := m + delta

		fm, err := runner.Calculate(ctx, m, opts, nil)
		if err != nil {
			rt.Fatalf("F(%d): %v", m, err)
		}
		fm1, err := runner.Calculate(ctx, m+1, opts, nil)
		if err != nil {
			rt.Fatalf("F(%d+1): %v", m, err)
		}
		fn, err := runner.Calculate(ctx, n, opts, nil)
		if err != nil {
			rt.Fatalf("F(%d): %v", n, err)
		}
		fn1, err := runner.Calculate(ctx, n+1, opts, nil)
		if err != nil {
			rt.Fatalf("F(%d+1): %v", n, err)
		}
		fDiff, err := runner.Calculate(ctx, delta, opts, nil)
		if err != nil {
			rt.Fatalf("F(%d): %v", delta, err)
		}

		left, err := eng.Mul(ctx, nil, fm.Fib, fn1.Fib, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Mul left: %v", err)
		}
		right, err := eng.Mul(ctx, nil, fm1.Fib, fn.Fib, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Mul right: %v", err)
		}
		got, _ := arith.SubAbs(nil, left, right)
		if got.Cmp(fDiff.Fib) != 0 {
			rt.Fatalf("d'Ocagne identity failed for m=%d n=%d", m, n)
		}
	})
}

func TestAddition_Rapid(t *testing.T) {
	t.Parallel()
	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()
	opts := propertyTestOpts(AlgorithmFast)

	rapid.Check(t, func(rt *rapid.T) {
		m := rapid.Uint64Range(1, 10_000).Draw(rt, "m")
		n := rapid.Uint64Range(1, 10_000).Draw(rt, "n")

		fmn, err := runner.Calculate(ctx, m+n, opts, nil)
		if err != nil {
			rt.Fatalf("F(m+n): %v", err)
		}
		fm, err := runner.Calculate(ctx, m, opts, nil)
		if err != nil {
			rt.Fatalf("F(m): %v", err)
		}
		fmPrev, err := runner.Calculate(ctx, m-1, opts, nil)
		if err != nil {
			rt.Fatalf("F(m-1): %v", err)
		}
		fn, err := runner.Calculate(ctx, n, opts, nil)
		if err != nil {
			rt.Fatalf("F(n): %v", err)
		}
		fnNext, err := runner.Calculate(ctx, n+1, opts, nil)
		if err != nil {
			rt.Fatalf("F(n+1): %v", err)
		}

		t1, err := eng.Mul(ctx, nil, fm.Fib, fnNext.Fib, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Mul1: %v", err)
		}
		t2, err := eng.Mul(ctx, nil, fmPrev.Fib, fn.Fib, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Mul2: %v", err)
		}
		sum := arith.Add(nil, t1, t2)
		if fmn.Fib.Cmp(sum) != 0 {
			rt.Fatalf("Addition identity failed for m=%d n=%d", m, n)
		}
	})
}

func TestPell_Rapid(t *testing.T) {
	t.Parallel()
	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.Uint64Range(0, 25_000).Draw(rt, "n")
		opts := propertyTestOpts(AlgorithmFast)
		opts.Sequence = SequencePair
		res, err := runner.Calculate(ctx, n, opts, nil)
		if err != nil {
			rt.Fatalf("pair(%d): %v", n, err)
		}
		l2, err := eng.Sqr(ctx, nil, res.Lucas, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Sqr(L): %v", err)
		}
		f2, err := eng.Sqr(ctx, nil, res.Fib, propertyMulOpts())
		if err != nil {
			rt.Fatalf("Sqr(F): %v", err)
		}
		fiveF2, err := eng.Mul(ctx, nil, f2, arith.Nat{5}, propertyMulOpts())
		if err != nil {
			rt.Fatalf("5*F^2: %v", err)
		}
		if n&1 == 0 {
			want := arith.AddUint64(nil, fiveF2, 4)
			if l2.Cmp(want) != 0 {
				rt.Fatalf("Pell even failed at n=%d", n)
			}
		} else {
			lhs := arith.AddUint64(nil, l2, 4)
			if lhs.Cmp(fiveF2) != 0 {
				rt.Fatalf("Pell odd failed at n=%d", n)
			}
		}
	})
}

func TestFastMatrixParity_Rapid(t *testing.T) {
	t.Parallel()
	eng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = eng.Close() })
	runner := NewRunner(eng)
	ctx := context.Background()

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.Uint64Range(2, 25_000).Draw(rt, "n")
		optF := propertyTestOpts(AlgorithmFast)
		optF.Sequence = SequencePair
		optM := propertyTestOpts(AlgorithmMatrix)
		optM.Sequence = SequencePair

		rf, err := runner.Calculate(ctx, n, optF, nil)
		if err != nil {
			rt.Fatalf("fast(%d): %v", n, err)
		}
		rm, err := runner.Calculate(ctx, n, optM, nil)
		if err != nil {
			rt.Fatalf("matrix(%d): %v", n, err)
		}
		if rf.Fib.Cmp(rm.Fib) != 0 || rf.Lucas.Cmp(rm.Lucas) != 0 {
			rt.Fatalf("fast/matrix mismatch at n=%d", n)
		}

		// Verify recurrence F(n) = F(n-1) + F(n-2)
		r1, err := runner.Calculate(ctx, n-1, propertyTestOpts(AlgorithmFast), nil)
		if err != nil {
			rt.Fatalf("fast(%d-1): %v", n, err)
		}
		r2, err := runner.Calculate(ctx, n-2, propertyTestOpts(AlgorithmFast), nil)
		if err != nil {
			rt.Fatalf("fast(%d-2): %v", n, err)
		}
		if rf.Fib.Cmp(arith.Add(nil, r1.Fib, r2.Fib)) != 0 {
			rt.Fatalf("recurrence failed at n=%d", n)
		}
	})
}

// TestNTTParity_Rapid exercises Tier 3 NTT (3x64-bit Garner CRT) alongside
// Tier 2 Fermat FFT against a pure Karatsuba baseline (FFTThreshold=Disabled).
func TestNTTParity_Rapid(t *testing.T) {
	t.Parallel()
	nttEng := arith.NewEngine(arith.EngineConfig{
		Workers:           2,
		FFTThresholdBits:  1024,
		NTTThresholdLimbs: 64,
	})
	t.Cleanup(func() { _ = nttEng.Close() })
	refEng := arith.NewEngine(arith.EngineConfig{
		Workers:          2,
		FFTThresholdBits: arith.ThresholdDisabled,
	})
	t.Cleanup(func() { _ = refEng.Close() })

	nttRunner := NewRunner(nttEng)
	refRunner := NewRunner(refEng)
	ctx := context.Background()

	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.Uint64Range(6_000, 25_000).Draw(rt, "n")
		nttOpts := Options{
			Algo:              AlgorithmFast,
			Sequence:          SequencePair,
			ParallelThreshold: 2048,
			FFTThreshold:      1024,
		}
		refOpts := Options{
			Algo:              AlgorithmFast,
			Sequence:          SequencePair,
			ParallelThreshold: 2048,
			FFTThreshold:      ThresholdDisabled,
		}
		got, err := nttRunner.Calculate(ctx, n, nttOpts, nil)
		if err != nil {
			rt.Fatalf("NTT pair(%d): %v", n, err)
		}
		want, err := refRunner.Calculate(ctx, n, refOpts, nil)
		if err != nil {
			rt.Fatalf("Karatsuba pair(%d): %v", n, err)
		}
		if got.Fib.Cmp(want.Fib) != 0 || got.Lucas.Cmp(want.Lucas) != 0 {
			rt.Fatalf("Tier 3 NTT vs Karatsuba mismatch at n=%d", n)
		}
	})
}
