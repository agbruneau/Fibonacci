package cli

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
)

// TestScientificNotation_MatchesBigFloat pins scientificNotation to the
// rendering fmt's %.6e gives for the exact integer, on the cases where the two
// could diverge: exact ties (half-to-even both ways), carries through a run of
// nines into a new decade, values with fewer than or exactly seven digits, and
// a real F(n).
func TestScientificNotation_MatchesBigFloat(t *testing.T) {
	t.Parallel()
	fib := big.NewInt(0)
	b := big.NewInt(1)
	for i := 0; i < 5000; i++ {
		fib.Add(fib, b)
		fib, b = b, fib
	}
	cases := []string{
		"0", "1", "5", "55", "123456",
		"1234567", "9999999", "10000000", "12345678", "12345675", "12345665",
		"12345675000000000001", "12345665000000000000", "12345665000000000001",
		"99999995", "99999995000000000000", "99999994999", "10000005", "12345670",
		"3141592653589793238462643383279502884197", fib.String(),
	}

	for _, digits := range cases {
		x, ok := new(big.Int).SetString(digits, 10)
		if !ok {
			t.Fatalf("bad test digits %q", digits)
		}
		want := fmt.Sprintf("%.6e", new(big.Float).SetPrec(256).SetInt(x))
		if got := scientificNotation(digits); got != want {
			t.Errorf("scientificNotation(%s) = %s, want %s", digits, got, want)
		}
	}

	if got := scientificNotation(""); got != "0.000000e+00" {
		t.Errorf("scientificNotation(\"\") = %q, want %q", got, "0.000000e+00")
	}
}

var scientificNotationSink string

// TestScientificNotation_ZeroIntermediateAllocs verifies that formatting a
// 1,000,000-digit string with a worst-case '5' tie tail performs zero
// allocations in formatScientificBytes and allocates only the tiny returned
// string (no full []byte copy or strings.TrimRight allocation) in
// scientificNotation (PERF-12, ANOM-06).
func TestScientificNotation_ZeroIntermediateAllocs(t *testing.T) {
	// Worst-case tail for the old implementation: rest[0] == '5' followed by
	// nearly 1M zeros and a trailing '1' forced both []byte(digits) and
	// string(rest[1:]) copies (~2 MiB per call).
	hugeDigits := "12345665" + strings.Repeat("0", 999_991) + "1"
	const want = "1.234567e+999999"

	if got := scientificNotation(hugeDigits); got != want {
		t.Fatalf("scientificNotation(1M digits) = %q, want %q", got, want)
	}

	allocsBytes := testing.AllocsPerRun(100, func() {
		var buf [32]byte
		out := formatScientificBytes(&buf, hugeDigits)
		if len(out) != len(want) {
			t.Fatalf("unexpected length %d", len(out))
		}
	})
	if allocsBytes != 0 {
		t.Errorf("formatScientificBytes allocated %.1f times/op, want 0", allocsBytes)
	}

	benchRes := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			scientificNotationSink = scientificNotation(hugeDigits)
		}
	})
	if benchRes.AllocedBytesPerOp() > 64 {
		t.Errorf("scientificNotation(1M digits) allocated %d B/op, want <= 64 B/op (no input copy)",
			benchRes.AllocedBytesPerOp())
	}
	if benchRes.AllocsPerOp() > 1 {
		t.Errorf("scientificNotation(1M digits) made %d allocs/op, want <= 1", benchRes.AllocsPerOp())
	}
}
