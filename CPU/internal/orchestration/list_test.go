package orchestration

import (
	"context"
	"errors"
	"math"
	"math/big"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

func TestFormatScientificRelay(t *testing.T) {
	t.Parallel()

	d, s := fibc.FormatScientific(big.NewInt(0), fibc.DefaultSciPrecision)
	if d != 1 || s != "0" {
		t.Fatalf("F(0): got (%d, %q)", d, s)
	}
	d, s = fibc.FormatScientific(big.NewInt(55), fibc.DefaultSciPrecision)
	if d != 2 || s != "5.500000e+01" {
		t.Fatalf("F(10): got (%d, %q)", d, s)
	}
	var buf [64]byte
	out, d := fibc.AppendScientificWords(buf[:0], big.NewInt(55).Bits(), 7)
	if d != 2 || string(out) != "5.500000e+01" {
		t.Fatalf("AppendScientificWords: got (%d, %q)", d, string(out))
	}
}

func TestExecuteList_RangeAndIndices(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Contiguous range 0..50
	rangeSpec := ListSpec{IsRange: true, Start: 0, End: 50}
	if rangeSpec.Count() != 51 || rangeSpec.MaxN() != 50 {
		t.Fatalf("rangeSpec metadata: count=%d maxN=%d", rangeSpec.Count(), rangeSpec.MaxN())
	}
	var seen uint64
	res, err := ExecuteList(ctx, ListExecutionConfig{
		Spec: rangeSpec,
		Emit: func(n uint64, _ []big.Word) error {
			if n != seen {
				t.Errorf("got n=%d, want %d", n, seen)
			}
			seen++
			return nil
		},
	})
	if err != nil {
		t.Fatalf("ExecuteList range: %v", err)
	}
	if res.Count != 51 || seen != 51 {
		t.Fatalf("count=%d seen=%d, want 51", res.Count, seen)
	}

	// Arbitrary indices
	idxSpec := ListSpec{IsRange: false, Indices: []uint64{10, 0, 11, 20}}
	if idxSpec.Count() != 4 || idxSpec.MaxN() != 20 {
		t.Fatalf("idxSpec metadata: count=%d maxN=%d", idxSpec.Count(), idxSpec.MaxN())
	}
	var gotNs []uint64
	res, err = ExecuteList(ctx, ListExecutionConfig{
		Spec: idxSpec,
		Emit: func(n uint64, _ []big.Word) error {
			gotNs = append(gotNs, n)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("ExecuteList indices: %v", err)
	}
	if res.Count != 4 || len(gotNs) != 4 || gotNs[0] != 10 || gotNs[3] != 20 {
		t.Fatalf("unexpected indices output: count=%d gotNs=%v", res.Count, gotNs)
	}

	// Inverted range metadata & error wrapping
	badSpec := ListSpec{IsRange: true, Start: 10, End: 5}
	if badSpec.Count() != 0 {
		t.Errorf("inverted range count = %d, want 0", badSpec.Count())
	}
	if _, err := ExecuteList(ctx, ListExecutionConfig{Spec: badSpec}); err == nil {
		t.Error("expected error for inverted range")
	}

	// Emit error propagation
	boom := errors.New("emit failed")
	if _, err := ExecuteList(ctx, ListExecutionConfig{
		Spec: ListSpec{IsRange: true, Start: 0, End: 5},
		Emit: func(uint64, []big.Word) error { return boom },
	}); !errors.Is(err, boom) {
		t.Errorf("emit error: got %v, want %v", err, boom)
	}
}

func TestListSpecCountOverflowAndBoundaries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec ListSpec
		want uint64
	}{
		{"full uint64 range saturates", ListSpec{IsRange: true, Start: 0, End: math.MaxUint64}, math.MaxUint64},
		{"one to max uint64", ListSpec{IsRange: true, Start: 1, End: math.MaxUint64}, math.MaxUint64},
		{"singleton max uint64", ListSpec{IsRange: true, Start: math.MaxUint64, End: math.MaxUint64}, 1},
		{"singleton zero", ListSpec{IsRange: true, Start: 0, End: 0}, 1},
		{"inverted range", ListSpec{IsRange: true, Start: math.MaxUint64, End: 0}, 0},
		{"empty explicit indices", ListSpec{IsRange: false}, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.spec.Count(); got != tc.want {
				t.Fatalf("Count() = %d, want %d", got, tc.want)
			}
		})
	}
}
