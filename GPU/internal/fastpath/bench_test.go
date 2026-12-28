package fastpath

import (
	"context"
	"math/big"
	"testing"
	"time"

	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func benchmarkBigIntPair(k uint64) (fk, fk1 *big.Int) {
	a, b, err := computePairTakahashiV3(context.Background(), k, time.Time{}, nil)
	if err != nil {
		panic(err)
	}
	return a, b
}

func BenchmarkComputeSingle_R0_F93(b *testing.B) {
	ctx := context.Background()
	opts := Options{SciPrecision: 7, ChallengePrimes: 16}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := ComputeSingle(ctx, 93, opts); err != nil {
			b.Fatalf("ComputeSingle(93): %v", err)
		}
	}
}

func BenchmarkComputeSingle_R1_F100K(b *testing.B) {
	ctx := context.Background()
	opts := Options{SciPrecision: 7, ChallengePrimes: 16}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := ComputeSingle(ctx, 100_000, opts); err != nil {
			b.Fatalf("ComputeSingle(100K): %v", err)
		}
	}
}

func BenchmarkBigIntToLimbs_10KLimbs(b *testing.B) {
	fk, _ := benchmarkBigIntPair(1_000_000)
	b.ReportAllocs()
	b.ResetTimer()
	var sink []uint64
	for range b.N {
		sink = bigIntToLimbs(fk)
	}
	if len(sink) == 0 {
		b.Fatal("empty limbs")
	}
}

func BenchmarkReduceLimbsMod64_10KLimbs(b *testing.B) {
	fk, _ := benchmarkBigIntPair(1_000_000)
	limbs := bigIntToLimbs(fk)
	mod := oracle.StepWitnessPrimeM1
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for range b.N {
		sink ^= reduceLimbsMod64(limbs, mod)
	}
	if sink == ^uint64(0) {
		b.Log(sink)
	}
}

func BenchmarkVerifyPairCassiniModM1_10KLimbs(b *testing.B) {
	const k = 1_000_000
	fk, fk1 := benchmarkBigIntPair(k)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !verifyPairCassiniModM1(k, fk, fk1) {
			b.Fatal("Cassini identity failed")
		}
	}
}
