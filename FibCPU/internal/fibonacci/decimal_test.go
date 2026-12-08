package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"testing"
)

func TestFormatDecimal_MatchesBigIntString(t *testing.T) {
	t.Parallel()

	if got := FormatDecimal(nil); got != "<nil>" {
		t.Fatalf("FormatDecimal(nil) = %q, want %q", got, "<nil>")
	}

	calc, err := NewCalculator(&FastDoublingCalculator{})
	if err != nil {
		t.Fatalf("NewCalculator failed: %v", err)
	}
	fib100K, err := calc.Calculate(context.Background(), nil, 0, 100_000, Options{})
	if err != nil {
		t.Fatalf("Calculate(100_000) failed: %v", err)
	}

	cases := []struct {
		name string
		val  *big.Int
	}{
		{"zero", big.NewInt(0)},
		{"one", big.NewInt(1)},
		{"negative", big.NewInt(-123456789)},
		{"pow10_50", new(big.Int).Exp(big.NewInt(10), big.NewInt(50), nil)},
		{"fib_100k", fib100K},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := tc.val.String()
			if got := FormatDecimal(tc.val); got != want {
				t.Errorf("FormatDecimal(%s) mismatch: len got=%d want=%d", tc.name, len(got), len(want))
			}
		})
	}
}

func TestDecimalMetadata_ExactAndAmbiguousBoundaries(t *testing.T) {
	t.Parallel()

	if n, s, ok := DecimalMetadata(nil); ok || n != 0 || s != "" {
		t.Fatalf("DecimalMetadata(nil) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}
	if n, s, ok := DecimalMetadata(big.NewInt(-1)); ok || n != 0 || s != "" {
		t.Fatalf("DecimalMetadata(-1) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}

	calc, err := NewCalculator(&FastDoublingCalculator{})
	if err != nil {
		t.Fatalf("NewCalculator failed: %v", err)
	}
	fib100K, err := calc.Calculate(context.Background(), nil, 0, 100_000, Options{})
	if err != nil {
		t.Fatalf("Calculate(100_000) failed: %v", err)
	}

	exactCases := []struct {
		name string
		val  *big.Int
	}{
		{"zero", big.NewInt(0)},
		{"small", big.NewInt(55)},
		{"six_digits", big.NewInt(999_999)},
		{"seven_digits", big.NewInt(1_000_000)},
		{"tie_even", big.NewInt(12_345_665)},
		{"tie_odd", big.NewInt(12_345_675)},
		{"decade_carry", big.NewInt(99_999_995)},
		{"fib_100k", fib100K},
	}

	for _, tc := range exactCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			digits := tc.val.String()
			wantSci := fmt.Sprintf("%.6e", new(big.Float).SetPrec(256).SetInt(tc.val))
			gotDigits, gotSci, ok := DecimalMetadata(tc.val)
			if !ok {
				t.Fatalf("DecimalMetadata(%s) unexpectedly returned ok=false", tc.name)
			}
			if gotDigits != len(digits) || gotSci != wantSci {
				t.Errorf("DecimalMetadata(%s) = (%d, %q), want (%d, %q)",
					tc.name, gotDigits, gotSci, len(digits), wantSci)
			}
		})
	}

	// 10^200 - 1 straddles a decade boundary under 128-bit truncation, so
	// DecimalMetadata must reject it rather than guessing.
	ambiguous := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(200), nil), big.NewInt(1))
	if n, s, ok := DecimalMetadata(ambiguous); ok || n != 0 || s != "" {
		t.Fatalf("DecimalMetadata(10^200-1) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}
}
