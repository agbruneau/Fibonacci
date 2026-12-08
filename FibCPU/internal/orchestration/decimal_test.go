package orchestration

import (
	"fmt"
	"math/big"
	"testing"
)

func TestFormatDecimalAndMetadata_BridgeParity(t *testing.T) {
	t.Parallel()

	if got := FormatDecimal(nil); got != "<nil>" {
		t.Fatalf("FormatDecimal(nil) = %q, want %q", got, "<nil>")
	}
	if n, s, ok := DecimalMetadata(nil); ok || n != 0 || s != "" {
		t.Fatalf("DecimalMetadata(nil) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}
	if n, s, ok := DecimalMetadata(big.NewInt(-7)); ok || n != 0 || s != "" {
		t.Fatalf("DecimalMetadata(-7) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}

	large := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 500), big.NewInt(12345))
	for _, val := range []*big.Int{big.NewInt(0), big.NewInt(55), big.NewInt(12_345_678), large} {
		want := val.String()
		if got := FormatDecimal(val); got != want {
			t.Errorf("FormatDecimal(%s) = %q, want %q", want, got, want)
		}
		wantSci := fmt.Sprintf("%.6e", new(big.Float).SetPrec(256).SetInt(val))
		gotDigits, gotSci, ok := DecimalMetadata(val)
		if !ok {
			t.Fatalf("DecimalMetadata(%s) returned ok=false", want)
		}
		if gotDigits != len(want) || gotSci != wantSci {
			t.Errorf("DecimalMetadata(%s) = (%d, %q), want (%d, %q)", want, gotDigits, gotSci, len(want), wantSci)
		}
	}

	ambiguous := new(big.Int).Sub(new(big.Int).Exp(big.NewInt(10), big.NewInt(200), nil), big.NewInt(1))
	if _, _, ok := DecimalMetadata(ambiguous); ok {
		t.Fatal("DecimalMetadata(10^200-1) must return ok=false on ambiguous decade boundary")
	}
}
