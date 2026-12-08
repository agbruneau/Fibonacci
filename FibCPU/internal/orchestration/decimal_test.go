package orchestration

import (
	"context"
	"fmt"
	"math/big"
	"math/rand/v2"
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

func TestTruncatedDecimalPreview(t *testing.T) {
	t.Parallel()

	// Invalid / small inputs fall back cleanly.
	for _, tc := range []struct {
		name  string
		x     *big.Int
		edges int
	}{
		{"nil", nil, 25},
		{"zero", big.NewInt(0), 25},
		{"negative", big.NewInt(-12345), 25},
		{"small", big.NewInt(12345), 25},
		{"edges_zero", new(big.Int).Lsh(big.NewInt(1), 500), 0},
		{"edges_too_large", new(big.Int).Lsh(big.NewInt(1), 500), 26},
	} {
		if p, s, ok := TruncatedDecimalPreview(tc.x, tc.edges); ok || p != "" || s != "" {
			t.Errorf("%s: got (%q, %q, %v), want (\"\", \"\", false)", tc.name, p, s, ok)
		}
	}

	// Exact power of 10 straddles decade boundary -> must fall back (ok=false).
	exactPow10 := new(big.Int).Exp(big.NewInt(10), big.NewInt(300), nil)
	if _, _, ok := TruncatedDecimalPreview(exactPow10, 25); ok {
		t.Error("expected ok=false for exact power of 10 straddling boundary")
	}

	// Verify exact match with FormatDecimal across varied bit lengths and edge widths.
	rng := rand.New(rand.NewPCG(0x72657631, 0x00000025))
	for _, bitBytes := range []int{64, 128, 512, 4096} {
		raw := make([]byte, bitBytes)
		for i := range raw {
			raw[i] = byte(rng.Uint32())
		}
		raw[0] |= 0x80
		val := new(big.Int).SetBytes(raw)
		full := FormatDecimal(val)
		for _, edges := range []int{1, 10, 19, 20, 25} {
			gotP, gotS, ok := TruncatedDecimalPreview(val, edges)
			if !ok {
				t.Fatalf("bytes=%d edges=%d: unexpected ok=false", bitBytes, edges)
			}
			wantP := full[:edges]
			wantS := full[len(full)-edges:]
			if gotP != wantP || gotS != wantS {
				t.Fatalf("bytes=%d edges=%d:\n got  %s...%s\n want %s...%s",
					bitBytes, edges, gotP, gotS, wantP, wantS)
			}
		}
	}

	// Exercise parallel modPow5Preview path (> 2*previewParallelChunk 64-bit chunks).
	const bigChunks = 2*previewParallelChunk + 13
	raw := make([]byte, bigChunks*8+3)
	for i := range raw {
		raw[i] = byte(rng.Uint32())
	}
	raw[0] |= 0x80
	huge := new(big.Int).SetBytes(raw)
	gotP, gotS, ok := TruncatedDecimalPreview(huge, 25)
	if !ok {
		t.Fatal("huge value: expected ok=true")
	}
	mod10_25 := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	wantTail := fmt.Sprintf("%025s", new(big.Int).Mod(huge, mod10_25).String())
	if gotS != wantTail {
		t.Errorf("huge suffix = %q, want %q", gotS, wantTail)
	}
	if len(gotP) != 25 || gotP[0] == '0' {
		t.Errorf("huge prefix invalid: %q", gotP)
	}
}

func TestComputeLastDigits_LargeKAndCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pow10WithContext(ctx, pow10DirectLimit); err == nil {
		t.Error("expected error from canceled pow10WithContext")
	}

	// Exercise pow10WithContext >= pow10DirectLimit and FormatDecimal path.
	res, err := ComputeLastDigits(context.Background(), 100, pow10DirectLimit)
	if err != nil {
		t.Fatalf("ComputeLastDigits(100, %d) error: %v", pow10DirectLimit, err)
	}
	if len(res.Digits) != pow10DirectLimit {
		t.Errorf("len(Digits) = %d, want %d", len(res.Digits), pow10DirectLimit)
	}
	if wantTail := "354224848179261915075"; res.Digits[len(res.Digits)-len(wantTail):] != wantTail {
		t.Errorf("tail mismatch: got %q, want %q", res.Digits[len(res.Digits)-len(wantTail):], wantTail)
	}
}

func TestOrchestrator_NilGuardsAndErrorDuration(t *testing.T) {
	t.Parallel()

	// ExecuteCalculations with nil ProgressReporter and nil Out must not panic.
	res := ExecuteCalculations(context.Background(), ExecutionConfig{
		Calculators: nil,
		N:           10,
	})
	if len(res) != 0 {
		t.Errorf("expected 0 results, got %d", len(res))
	}

	// HasResultMismatch with nil Result must not panic.
	if !HasResultMismatch([]CalculationResult{
		{Name: "a", Result: nil},
		{Name: "b", Result: big.NewInt(5)},
	}) {
		t.Error("expected mismatch between nil and non-nil Result")
	}
	if HasResultMismatch([]CalculationResult{
		{Name: "a", Result: nil},
		{Name: "b", Result: nil},
	}) {
		t.Error("expected two nil Results not to report mismatch")
	}
}
