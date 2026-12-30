package fib

import (
	"context"
	"errors"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func TestFastNTTIntegration(t *testing.T) {
	t.Parallel()

	refEng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = refEng.Close() })
	refRunner := NewRunner(refEng)

	nttEng := arith.NewEngine(arith.EngineConfig{
		Workers:           2,
		NTTThresholdLimbs: 2048,
	})
	t.Cleanup(func() { _ = nttEng.Close() })
	nttRunner := NewRunner(nttEng)

	const testFFTThresholdBits = 32_000
	indices := []uint64{400_000, 400_001}
	ctx := context.Background()

	refs := make(map[uint64]Result, len(indices))
	for _, n := range indices {
		res, err := refRunner.Calculate(ctx, n, Options{
			Sequence:     SequencePair,
			FFTThreshold: testFFTThresholdBits,
		}, nil)
		if err != nil {
			t.Fatalf("ref(%d): %v", n, err)
		}
		refs[n] = res
	}

	modes := []struct {
		name     string
		memLimit uint64
	}{
		{"Direct_Unlimited", 0},
		{"Direct_64GiB", 64 << 30},
		{"Compact_32GiB", 32 << 30},
	}

	for _, n := range indices {
		want := refs[n]
		for _, mc := range modes {
			for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
				got, err := nttRunner.Calculate(ctx, n, Options{
					Algo:             AlgorithmFast,
					Sequence:         seq,
					FFTThreshold:     testFFTThresholdBits,
					MemoryLimitBytes: mc.memLimit,
				}, nil)
				if err != nil {
					t.Fatalf("FastNTT(%d, %s, %s): %v", n, seq, mc.name, err)
				}
				if seq != SequenceLucas && got.Fib.Cmp(want.Fib) != 0 {
					t.Fatalf("FastNTT(%d, %s, %s) fib mismatch", n, seq, mc.name)
				}
				if seq != SequenceFib && got.Lucas.Cmp(want.Lucas) != 0 {
					t.Fatalf("FastNTT(%d, %s, %s) lucas mismatch", n, seq, mc.name)
				}
			}
		}
	}

	// Pre-canceled and mid-flight cancellation after entering NTT regime.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := nttRunner.Calculate(cctx, indices[0], Options{FFTThreshold: testFFTThresholdBits}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled FastNTT: got %v, want context.Canceled", err)
	}

	midCtx, midCancel := context.WithCancel(ctx)
	defer midCancel()
	var canceledInNTT bool
	_, err := nttRunner.Calculate(midCtx, 2_000_000, Options{FFTThreshold: testFFTThresholdBits}, func(p float64) {
		if p >= 0.05 && p < 0.99 && !canceledInNTT {
			canceledInNTT = true
			midCancel()
		}
	})
	if !canceledInNTT || !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-flight FastNTT cancel: triggered=%v err=%v", canceledInNTT, err)
	}
}

func TestMatrixNTTIntegration(t *testing.T) {
	t.Parallel()

	refEng := arith.NewEngine(arith.EngineConfig{Workers: 2})
	t.Cleanup(func() { _ = refEng.Close() })
	refRunner := NewRunner(refEng)

	nttEng := arith.NewEngine(arith.EngineConfig{
		Workers:           2,
		NTTThresholdLimbs: 2048,
	})
	t.Cleanup(func() { _ = nttEng.Close() })
	nttRunner := NewRunner(nttEng)

	const testFFTThresholdBits = 32_000
	indices := []uint64{400_000, 400_001}
	ctx := context.Background()

	refs := make(map[uint64]Result, len(indices))
	for _, n := range indices {
		res, err := refRunner.Calculate(ctx, n, Options{
			Sequence:     SequencePair,
			FFTThreshold: testFFTThresholdBits,
		}, nil)
		if err != nil {
			t.Fatalf("ref(%d): %v", n, err)
		}
		refs[n] = res
	}

	for _, n := range indices {
		want := refs[n]
		for _, mc := range []struct {
			name     string
			memLimit uint64
		}{
			{"Compact_32GiB", 32 << 30},
			{"Direct_64GiB", 64 << 30},
			{"Direct_Unlimited", 0},
		} {
			for _, seq := range []Sequence{SequenceFib, SequencePair} {
				got, err := nttRunner.Calculate(ctx, n, Options{
					Algo:             AlgorithmMatrix,
					Sequence:         seq,
					FFTThreshold:     testFFTThresholdBits,
					MemoryLimitBytes: mc.memLimit,
				}, nil)
				if err != nil {
					t.Fatalf("MatrixNTT(%d, %s, %s): %v", n, seq, mc.name, err)
				}
				if got.Fib.Cmp(want.Fib) != 0 {
					t.Fatalf("MatrixNTT(%d, %s, %s) fib mismatch", n, seq, mc.name)
				}
				if seq == SequencePair && got.Lucas.Cmp(want.Lucas) != 0 {
					t.Fatalf("MatrixNTT(%d, %s, %s) lucas mismatch", n, seq, mc.name)
				}
			}
		}
	}

	// Mid-flight cancellation in Matrix NTT.
	midCtx, midCancel := context.WithCancel(ctx)
	defer midCancel()
	var canceledInNTT bool
	_, err := nttRunner.Calculate(midCtx, 2_000_000, Options{
		Algo:             AlgorithmMatrix,
		FFTThreshold:     testFFTThresholdBits,
		MemoryLimitBytes: 32 << 30,
	}, func(p float64) {
		if p >= 0.05 && p < 0.99 && !canceledInNTT {
			canceledInNTT = true
			midCancel()
		}
	})
	if !canceledInNTT || !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-flight MatrixNTT cancel: triggered=%v err=%v", canceledInNTT, err)
	}
}

func TestStreamRangeNTTIntegration(t *testing.T) {
	t.Parallel()

	nttEng := arith.NewEngine(arith.EngineConfig{
		Workers:           2,
		NTTThresholdLimbs: 2048,
	})
	defer func() { _ = nttEng.Close() }()
	nttRunner := NewRunner(nttEng)

	const testFFTThresholdBits = 32_000
	ctx := context.Background()

	want400, err := nttRunner.Calculate(ctx, 400_000, Options{Sequence: SequencePair, FFTThreshold: testFFTThresholdBits}, nil)
	if err != nil {
		t.Fatalf("calc 400_000: %v", err)
	}
	want401, err := nttRunner.Calculate(ctx, 400_001, Options{Sequence: SequencePair, FFTThreshold: testFFTThresholdBits}, nil)
	if err != nil {
		t.Fatalf("calc 400_001: %v", err)
	}

	for _, memLimit := range []uint64{0, 32 << 30} {
		var gotCount int
		err := nttRunner.StreamRange(ctx, 400_000, 400_001, Options{
			Sequence:         SequencePair,
			FFTThreshold:     testFFTThresholdBits,
			MemoryLimitBytes: memLimit,
		}, func(n uint64, f, l arith.Nat) error {
			gotCount++
			switch n {
			case 400_000:
				if f.Cmp(want400.Fib) != 0 || l.Cmp(want400.Lucas) != 0 {
					t.Fatalf("StreamRangeNTT(400_000, limit=%d) mismatch", memLimit)
				}
			case 400_001:
				if f.Cmp(want401.Fib) != 0 || l.Cmp(want401.Lucas) != 0 {
					t.Fatalf("StreamRangeNTT(400_001, limit=%d) mismatch", memLimit)
				}
			}
			return nil
		})
		if err != nil || gotCount != 2 {
			t.Fatalf("StreamRangeNTT(limit=%d): count=%d err=%v", memLimit, gotCount, err)
		}
	}
}

func TestCompactModeReachableAt100B(t *testing.T) {
	t.Parallel()

	const (
		limit40GiB uint64 = 40 << 30
		limit44GiB uint64 = 44 << 30
		limit48GiB uint64 = 48 << 30
	)
	if CompactNTTMemoryThreshold != limit48GiB {
		t.Fatalf("CompactNTTMemoryThreshold = %d, want %d", CompactNTTMemoryThreshold, limit48GiB)
	}
	if !shouldUseCompactNTT(limit44GiB) {
		t.Fatal("44 GiB must enable Compact NTT")
	}
	if shouldUseCompactNTT(limit48GiB) || shouldUseCompactNTT(0) {
		t.Fatal("48 GiB and 0 must use Direct NTT")
	}
	est100B := EstimateMemory(100_000_000_000)
	if est100B.TotalBytes > limit40GiB || est100B.TotalBytes >= CompactNTTMemoryThreshold {
		t.Fatalf("EstimateMemory(100B) = %d out of compact-reachable envelope", est100B.TotalBytes)
	}
}

func TestNTTBudgetKneeAlignedWithArith(t *testing.T) {
	t.Parallel()

	want := uint64(arith.DefaultNTTThresholdLimbs) * 8
	if NTTBudgetKneeBytes != want {
		t.Fatalf("NTTBudgetKneeBytes = %d, want %d", NTTBudgetKneeBytes, want)
	}
}
