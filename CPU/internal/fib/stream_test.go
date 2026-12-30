package fib

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/arith"
)

func TestStreamRange_SequencesAndSeeds(t *testing.T) {
	t.Parallel()

	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 2}))
	defer func() { _ = r.Engine().Close() }()

	ranges := []struct {
		start, end uint64
	}{
		{0, 0},
		{1, 1},
		{0, 20},
		{90, 96},
		{150, 200},
	}

	for _, rg := range ranges {
		for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
			var gotN []uint64
			err := r.StreamRange(context.Background(), rg.start, rg.end, Options{Sequence: seq}, func(n uint64, f, l arith.Nat) error {
				gotN = append(gotN, n)
				wantF, wantL := iterOracleBig(n)
				if seq != SequenceLucas {
					if l != nil && seq == SequenceFib {
						t.Fatalf("fib stream(%d) non-nil lucas", n)
					}
					if natToBigInt(f).Cmp(wantF) != 0 {
						t.Fatalf("stream(%s, %d) fib mismatch", seq, n)
					}
				}
				if seq != SequenceFib {
					if f != nil && seq == SequenceLucas {
						t.Fatalf("lucas stream(%d) non-nil fib", n)
					}
					if natToBigInt(l).Cmp(wantL) != 0 {
						t.Fatalf("stream(%s, %d) lucas mismatch", seq, n)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatalf("StreamRange(%d..%d, %s): %v", rg.start, rg.end, seq, err)
			}
			wantCount := int(rg.end - rg.start + 1)
			if len(gotN) != wantCount {
				t.Fatalf("StreamRange(%d..%d, %s) emitted %d terms, want %d", rg.start, rg.end, seq, len(gotN), wantCount)
			}
		}
	}
}

func TestStreamRange_ZeroAllocPerTerm(t *testing.T) {
	// Not parallel: testing.AllocsPerRun requires single-threaded measurement.
	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 1}))
	defer func() { _ = r.Engine().Close() }()

	for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
		allocsShort := testing.AllocsPerRun(5, func() {
			if err := r.StreamRange(context.Background(), 200, 400, Options{Sequence: seq}, func(uint64, arith.Nat, arith.Nat) error {
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
		allocsLong := testing.AllocsPerRun(5, func() {
			if err := r.StreamRange(context.Background(), 200, 2400, Options{Sequence: seq}, func(uint64, arith.Nat, arith.Nat) error {
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
		if delta := allocsLong - allocsShort; delta > 0.5 {
			t.Fatalf("StreamRange(%s) allocated %.2f times over +2000 terms (short=%.2f long=%.2f), want 0 alloc/term", seq, delta, allocsShort, allocsLong)
		}
	}
}

func TestStreamRange_ErrorsBudgetAndCancel(t *testing.T) {
	t.Parallel()

	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 2}))
	defer func() { _ = r.Engine().Close() }()

	// start > end
	if err := r.StreamRange(context.Background(), 10, 5, Options{}, nil); err == nil {
		t.Fatal("expected error for start > end")
	}

	// Invalid option rejected
	if err := r.StreamRange(context.Background(), 0, 5, Options{StrassenThreshold: -1}, nil); err == nil {
		t.Fatal("expected InvalidOptionError")
	}

	// emit == nil allowed (pure computation)
	if err := r.StreamRange(context.Background(), 0, 50, Options{Sequence: SequencePair}, nil); err != nil {
		t.Fatalf("StreamRange with nil emit: %v", err)
	}

	// emit error returned unwrapped
	sentinel := errors.New("stop stream")
	err := r.StreamRange(context.Background(), 0, 10, Options{}, func(n uint64, _, _ arith.Nat) error {
		if n == 3 {
			return sentinel
		}
		return nil
	})
	if err != sentinel {
		t.Fatalf("emit error wrapped or lost: got %v, want exact sentinel", err)
	}

	// end == math.MaxUint64 returns MemoryError{Unaddressable: true} without makeslice panic
	err = r.StreamRange(context.Background(), 0, math.MaxUint64, Options{}, nil)
	var memErr MemoryError
	if !errors.As(err, &memErr) || !memErr.Unaddressable {
		t.Fatalf("expected unaddressable MemoryError for MaxUint64, got %T: %v", err, err)
	}

	// Memory limit exceeded
	err = r.StreamRange(context.Background(), 0, 1_000_000, Options{MemoryLimitBytes: 1}, nil)
	if !errors.As(err, &memErr) || memErr.Unaddressable {
		t.Fatalf("expected budget MemoryError, got %T: %v", err, err)
	}

	// Cancellation at 1024-term boundary
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := 0
	err = r.StreamRange(ctx, 0, 5000, Options{}, func(n uint64, _, _ arith.Nat) error {
		seen++
		if n == 1500 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if seen > 2049 {
		t.Fatalf("cancellation did not stop near 1024 boundary: seen=%d", seen)
	}
}

func TestCalculateFibConsecutivePair(t *testing.T) {
	t.Parallel()

	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 2}))
	defer func() { _ = r.Engine().Close() }()

	for _, n := range []uint64{0, 1, 2, 92, 93, 94, 187, 1000, 1001, 2000} {
		fn, fn1, err := r.calculateFibConsecutivePair(context.Background(), n, normalizeOptions(Options{FFTThreshold: 256}))
		if err != nil {
			t.Fatalf("calculateFibConsecutivePair(%d): %v", n, err)
		}
		wantF, _ := iterOracleBig(n)
		wantF1, _ := iterOracleBig(n + 1)
		if natToBigInt(fn).Cmp(wantF) != 0 || natToBigInt(fn1).Cmp(wantF1) != 0 {
			t.Fatalf("consecutive pair(%d) mismatch", n)
		}
	}
}

func TestStreamIndices_UnifiedCursor(t *testing.T) {
	t.Parallel()

	r := NewRunner(arith.NewEngine(arith.EngineConfig{Workers: 2}))
	defer func() { _ = r.Engine().Close() }()

	// Duplicates followed by a nearby index must preserve consecutive state and advance additively.
	if !isNextIndexNearby([]uint64{1000, 1000, 1005}, 0, 1000) {
		t.Fatal("isNextIndexNearby must look past consecutive duplicates")
	}
	if isNextIndexNearby([]uint64{1000, 1000, 2000}, 0, 1000) {
		t.Fatal("isNextIndexNearby must return false when next distinct index exceeds delta")
	}
	if isNextIndexNearby([]uint64{math.MaxUint64, math.MaxUint64}, 0, math.MaxUint64) {
		t.Fatal("isNextIndexNearby must return false at MaxUint64")
	}
	var cursor indexCursor
	dupNearby := []uint64{1000, 1000, 1005}
	for i, target := range dupNearby {
		fVal, lVal, resolveErr := cursor.resolve(context.Background(), r, target, isNextIndexNearby(dupNearby, i, target), normalizeOptions(Options{Sequence: SequencePair}))
		if resolveErr != nil {
			t.Fatalf("cursor.resolve(%d): %v", target, resolveErr)
		}
		if !cursor.hasNext {
			t.Fatalf("expected cursor.hasNext=true at step %d (target=%d)", i, target)
		}
		wantF, wantL := iterOracleBig(target)
		if natToBigInt(fVal).Cmp(wantF) != 0 || natToBigInt(lVal).Cmp(wantL) != 0 {
			t.Fatalf("cursor.resolve(%d) value mismatch", target)
		}
	}

	// Empty list -> nil
	if err := r.StreamIndices(context.Background(), nil, Options{}, nil); err != nil {
		t.Fatalf("empty StreamIndices: %v", err)
	}

	// Duplicates, nearby advances (delta <= 64), large jump, backward jump, across all sequences and algos.
	indices := []uint64{0, 0, 5, 10, 10, 74, 200, 201, 265, 1200, 1210, 50, 93, 94}
	for _, algo := range []Algorithm{AlgorithmFast, AlgorithmMatrix} {
		for _, seq := range []Sequence{SequenceFib, SequenceLucas, SequencePair} {
			var emitted []uint64
			opts := Options{Algo: algo, Sequence: seq, FFTThreshold: 256}
			err := r.StreamIndices(context.Background(), indices, opts, func(n uint64, f, l arith.Nat) error {
				emitted = append(emitted, n)
				wantF, wantL := iterOracleBig(n)
				if seq != SequenceLucas && natToBigInt(f).Cmp(wantF) != 0 {
					t.Fatalf("StreamIndices(%s,%s,%d) fib mismatch", algo, seq, n)
				}
				if seq != SequenceFib && natToBigInt(l).Cmp(wantL) != 0 {
					t.Fatalf("StreamIndices(%s,%s,%d) lucas mismatch", algo, seq, n)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("StreamIndices(%s,%s): %v", algo, seq, err)
			}
			if len(emitted) != len(indices) {
				t.Fatalf("emitted %d != %d", len(emitted), len(indices))
			}
		}
	}

	// Budget error and emit error propagation.
	if err := r.StreamIndices(context.Background(), []uint64{1_000_000}, Options{MemoryLimitBytes: 1}, nil); err == nil {
		t.Fatal("expected budget error")
	}
	sentinel := errors.New("emit aborted")
	err := r.StreamIndices(context.Background(), []uint64{5, 6}, Options{}, func(uint64, arith.Nat, arith.Nat) error {
		return sentinel
	})
	if err != sentinel {
		t.Fatalf("expected unwrapped sentinel, got %v", err)
	}
}
