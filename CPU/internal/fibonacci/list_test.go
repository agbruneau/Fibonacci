package fibonacci

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

func TestFormatScientificBridge(t *testing.T) {
	t.Parallel()

	d, s := fibc.FormatScientific(big.NewInt(0), fibc.DefaultSciPrecision)
	if d != 1 || s != "0" {
		t.Fatalf("F(0): got (%d, %q), want (1, \"0\")", d, s)
	}
	d, s = fibc.FormatScientific(big.NewInt(55), fibc.DefaultSciPrecision)
	if d != 2 || s != "5.500000e+01" {
		t.Fatalf("55: got (%d, %q), want (2, \"5.500000e+01\")", d, s)
	}
	var buf [64]byte
	out, d := fibc.AppendScientificWords(buf[:0], big.NewInt(55).Bits(), 1)
	if d != 2 || string(out) != "6e+01" {
		t.Fatalf("AppendScientificWords(55, 1): got (%d, %q)", d, string(out))
	}
}

func TestCalculatePair(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()

	for _, n := range []uint64{0, 1, 2, 10, 50, 92, 93, 94, 100, 500, 1000, 10000} {
		fn, fn1, err := CalculatePair(ctx, n, Options{})
		if err != nil {
			t.Fatalf("CalculatePair(%d): %v", n, err)
		}
		wantN, err := calc.Calculate(ctx, nil, 0, n, Options{})
		if err != nil {
			t.Fatalf("Calculate(%d): %v", n, err)
		}
		wantN1, err := calc.Calculate(ctx, nil, 0, n+1, Options{})
		if err != nil {
			t.Fatalf("Calculate(%d): %v", n+1, err)
		}
		if fn.Cmp(wantN) != 0 || fn1.Cmp(wantN1) != 0 {
			t.Errorf("CalculatePair(%d) mismatch", n)
		}
	}

	// Canceled context
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := CalculatePair(cctx, 1000, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled CalculatePair: got %v, want context.Canceled", err)
	}

	// Memory limit exceeded
	if _, _, err := CalculatePair(ctx, 1_000_000, Options{MemoryLimitBytes: 1}); err == nil {
		t.Error("expected MemoryError for tiny MemoryLimitBytes")
	}
}

func TestComputeRange(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()

	// Full range 0..200
	var prev2, prev1 *big.Int
	count := 0
	err := ComputeRange(ctx, 0, 200, Options{}, func(n uint64, words []big.Word) error {
		cur := new(big.Int).SetBits(append([]big.Word(nil), words...))
		switch n {
		case 0:
			if cur.Sign() != 0 {
				t.Errorf("F(0) != 0")
			}
		case 1:
			if cur.Cmp(big.NewInt(1)) != 0 {
				t.Errorf("F(1) != 1")
			}
		default:
			want := new(big.Int).Add(prev2, prev1)
			if cur.Cmp(want) != 0 {
				t.Errorf("recurrence failed at F(%d)", n)
			}
		}
		prev2, prev1 = prev1, cur
		count++
		return nil
	})
	if err != nil {
		t.Fatalf("ComputeRange(0..200): %v", err)
	}
	if count != 201 {
		t.Fatalf("count = %d, want 201", count)
	}

	// Offset range 150..200 (exercises Fast Doubling seed)
	var got150, got200 *big.Int
	err = ComputeRange(ctx, 150, 200, Options{}, func(n uint64, words []big.Word) error {
		if n == 150 {
			got150 = new(big.Int).SetBits(append([]big.Word(nil), words...))
		}
		if n == 200 {
			got200 = new(big.Int).SetBits(append([]big.Word(nil), words...))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ComputeRange(150..200): %v", err)
	}
	want150, _ := calc.Calculate(ctx, nil, 0, 150, Options{})
	want200, _ := calc.Calculate(ctx, nil, 0, 200, Options{})
	if got150.Cmp(want150) != 0 || got200.Cmp(want200) != 0 {
		t.Errorf("offset range mismatch")
	}

	// Nil emit (pure compute)
	if err := ComputeRange(ctx, 0, 500, Options{}, nil); err != nil {
		t.Fatalf("ComputeRange nil emit: %v", err)
	}

	// Invalid range
	if err := ComputeRange(ctx, 10, 5, Options{}, nil); err == nil {
		t.Error("expected error for start > end")
	}

	// Emit error propagation
	boom := errors.New("stop")
	if err := ComputeRange(ctx, 0, 10, Options{}, func(uint64, []big.Word) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("emit error: got %v, want %v", err, boom)
	}

	// Memory limit exceeded
	if err := ComputeRange(ctx, 0, 10000, Options{MemoryLimitBytes: 1}, nil); err == nil {
		t.Error("expected MemoryError for tiny MemoryLimitBytes")
	}
}

func TestComputeRange_ZeroAllocPerTerm(t *testing.T) {
	// Not t.Parallel(): testing.AllocsPerRun.
	ctx := context.Background()
	// Verify the whole 0..2000 range makes O(1) allocations (only the 2 rolling buffers),
	// not O(N) allocations per term.
	allocs := testing.AllocsPerRun(5, func() {
		if err := ComputeRange(ctx, 0, 2000, Options{}, func(uint64, []big.Word) error {
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	if allocs > 10 {
		t.Errorf("ComputeRange(0..2000) allocs = %v, want <= 10 (O(1) rolling buffers)", allocs)
	}
}

func TestComputeIndices(t *testing.T) {
	t.Parallel()

	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()

	// Mix of duplicates, consecutive/nearby ascending (triggers opportunistic add),
	// descending, and large jumps.
	indices := []uint64{0, 1, 1, 2, 10, 11, 15, 100, 101, 105, 93, 94, 1000, 1002, 50, 2000}
	got := make([]*big.Int, 0, len(indices))
	err := ComputeIndices(ctx, indices, nil, Options{}, func(_ uint64, words []big.Word) error {
		got = append(got, new(big.Int).SetBits(append([]big.Word(nil), words...)))
		return nil
	})
	if err != nil {
		t.Fatalf("ComputeIndices: %v", err)
	}
	if len(got) != len(indices) {
		t.Fatalf("len(got) = %d, want %d", len(got), len(indices))
	}
	for i, n := range indices {
		want, err := calc.Calculate(ctx, nil, 0, n, Options{})
		if err != nil {
			t.Fatalf("Calculate(%d): %v", n, err)
		}
		if got[i].Cmp(want) != 0 {
			t.Errorf("index %d (n=%d) mismatch", i, n)
		}
	}

	// Empty list is no-op
	if err := ComputeIndices(ctx, nil, calc, Options{}, nil); err != nil {
		t.Fatalf("empty ComputeIndices: %v", err)
	}

	// Canceled context
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := ComputeIndices(cctx, []uint64{10}, calc, Options{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ComputeIndices: got %v", err)
	}

	// Memory limit exceeded
	if err := ComputeIndices(ctx, []uint64{1_000_000}, calc, Options{MemoryLimitBytes: 1}, nil); err == nil {
		t.Error("expected MemoryError")
	}
}
