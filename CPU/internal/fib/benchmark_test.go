package fib

import (
	"context"
	"fmt"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func BenchmarkFibonacci(b *testing.B) {
	benchmarks := []struct {
		name string
		n    uint64
	}{
		{"100K", 100_000},
		{"1M", 1_000_000},
		{"10M", 10_000_000},
		{"100M", 100_000_000},
	}

	algos := []struct {
		name string
		algo Algorithm
	}{
		{"MatrixExp", AlgorithmMatrix},
		{"FastDoubling", AlgorithmFast},
	}

	ctx := context.Background()

	for _, bm := range benchmarks {
		for _, entry := range algos {
			opts := Options{
				Algo:              entry.algo,
				ParallelThreshold: DefaultParallelThreshold,
				FFTThreshold:      DefaultFFTThreshold,
				StrassenThreshold: DefaultStrassenThreshold,
			}
			b.Run(fmt.Sprintf("%s/%s", entry.name, bm.name), func(b *testing.B) {
				// Isolate one arith.Engine + sync.Pool per sub-benchmark so prior
				// sub-benchmarks cannot pollute allocations/op or B/op across runs.
				eng := arith.NewEngine(arith.EngineConfig{})
				defer func() {
					b.StopTimer()
					_ = eng.Close()
				}()
				runner := NewRunner(eng)
				if warm, err := runner.Calculate(ctx, bm.n, opts, nil); err != nil || len(warm.Fib) == 0 {
					b.Fatalf("warmup failed: err=%v len=%d", err, len(warm.Fib))
				}
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					res, err := runner.Calculate(ctx, bm.n, opts, nil)
					if err != nil {
						b.Fatal(err)
					}
					if len(res.Fib) == 0 {
						b.Fatal("empty Fib result")
					}
				}
			})
		}
	}
}
