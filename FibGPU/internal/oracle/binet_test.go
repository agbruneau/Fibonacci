package oracle_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

func TestBinetAgainstExactAndPRDTable(t *testing.T) {
	t.Parallel()

	// Exact binary verification for n = 0..220 across multiple precisions (1, 7, 17).
	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := uint64(0); n <= 220; n++ {
		wantBitlen := uint64(a.BitLen())
		gotBitlen, bErr := oracle.ExpectedBitLen(n)
		if bErr != nil || gotBitlen != wantBitlen {
			t.Fatalf("ExpectedBitLen(%d) = (%d, %v), want %d", n, gotBitlen, bErr, wantBitlen)
		}

		for _, prec := range []int{1, 7, 17} {
			wantSci, wErr := fibc.FormatSciFromBigInt(a, prec)
			if wErr != nil {
				t.Fatalf("fibc.FormatSciFromBigInt(n=%d, p=%d): %v", n, prec, wErr)
			}
			gotSci, sErr := oracle.ExpectedSci(n, prec)
			if sErr != nil || gotSci != wantSci {
				t.Fatalf("ExpectedSci(%d, p=%d) = (%q, %v), want %q", n, prec, gotSci, sErr, wantSci)
			}
		}

		a.Add(a, b)
		a, b = b, a
	}

	// Normative scale table for n = 10^6..10^12 (bitlen + O(1) sci at P=7 and P=17).
	scaleTable := []struct {
		n      uint64
		bitlen uint64
		sci7   string
		sci17  string
	}{
		{1_000_000, 694_241, "1.953282e+208987", "1.9532821287077577e+208987"},
		{10_000_000, 6_942_418, "1.129834e+2089876", "1.1298343782253998e+2089876"},
		{100_000_000, 69_424_191, "4.737103e+20898763", "4.7371034734563370e+20898763"},
		{1_000_000_000, 694_241_913, "7.952318e+208987639", "7.9523178745546835e+208987639"},
		{10_000_000_000, 6_942_419_136, "1.413521e+2089876402", "1.4135212296147025e+2089876402"},
		{100_000_000_000, 69_424_191_362, "4.450291e+20898764024", "4.4502906390486590e+20898764024"},
		{1_000_000_000_000, 694_241_913_630, "4.258423e+208987640249", "4.2584226889958836e+208987640249"},
	}
	for _, tc := range scaleTable {
		gotBL, bErr := oracle.ExpectedBitLen(tc.n)
		if bErr != nil || gotBL != tc.bitlen {
			t.Errorf("ExpectedBitLen(%d) = (%d, %v), want %d", tc.n, gotBL, bErr, tc.bitlen)
		}
		gotSci7, sErr := oracle.ExpectedSci(tc.n, 7)
		if sErr != nil || gotSci7 != tc.sci7 {
			t.Errorf("ExpectedSci(%d, 7) = (%q, %v), want %q", tc.n, gotSci7, sErr, tc.sci7)
		}
		gotBothBL, gotBothSci17, bothErr := oracle.ExpectedBitLenAndSci(tc.n, 17)
		if bothErr != nil || gotBothBL != tc.bitlen || gotBothSci17 != tc.sci17 {
			t.Errorf("ExpectedBitLenAndSci(%d, 17) = (%d, %q, %v), want (%d, %q)", tc.n, gotBothBL, gotBothSci17, bothErr, tc.bitlen, tc.sci17)
		}
	}
}

func TestExpectedBitLenAndSciBoundariesAndValidation(t *testing.T) {
	t.Parallel()

	bl0, sci0, err := oracle.ExpectedBitLenAndSci(0, 7)
	if err != nil || bl0 != 0 || sci0 != "0" {
		t.Fatalf("ExpectedBitLenAndSci(0, 7) = (%d, %q, %v), want (0, \"0\", nil)", bl0, sci0, err)
	}
	bl10, sci10, err := oracle.ExpectedBitLenAndSci(10, 7)
	if err != nil || bl10 != 6 || sci10 != "5.500000e+01" {
		t.Fatalf("ExpectedBitLenAndSci(10, 7) = (%d, %q, %v), want (6, \"5.500000e+01\", nil)", bl10, sci10, err)
	}
	bl100, sci100, err := oracle.ExpectedBitLenAndSci(100, 7)
	if err != nil || bl100 != 69 || sci100 != "3.542248e+20" {
		t.Fatalf("ExpectedBitLenAndSci(100, 7) = (%d, %q, %v)", bl100, sci100, err)
	}

	if _, err := oracle.ExpectedSci(10, 0); !errors.Is(err, oracle.ErrInvalidPrecision) {
		t.Errorf("ExpectedSci(10, 0) got %v, want ErrInvalidPrecision", err)
	}
	if _, err := oracle.ExpectedSci(10, 35); !errors.Is(err, oracle.ErrInvalidPrecision) {
		t.Errorf("ExpectedSci(10, 35) got %v, want ErrInvalidPrecision", err)
	}
	if _, _, err := oracle.ExpectedBitLenAndSci(10, 0); !errors.Is(err, oracle.ErrInvalidPrecision) {
		t.Errorf("ExpectedBitLenAndSci(10, 0) got %v, want ErrInvalidPrecision", err)
	}

	// Exercise Binet rollover branch (n > 185 with leading digits >= 9.5 at P=1: F(193) = 9.6634...e+39 -> 1e+40).
	gotRoll, rErr := oracle.ExpectedSci(193, 1)
	if rErr != nil || gotRoll != "1e+40" {
		t.Errorf("ExpectedSci(193, 1) = (%q, %v), want 1e+40", gotRoll, rErr)
	}
	gotRoll2, r2Err := oracle.ExpectedSci(193, 7)
	if r2Err != nil || gotRoll2 != "9.663391e+39" {
		t.Errorf("ExpectedSci(193, 7) = (%q, %v), want 9.663391e+39", gotRoll2, r2Err)
	}
	// Small Fibonacci P=1 rollover (F(16) = 987 -> 1e+03) and exact tie (F(10) = 55 -> 6e+01).
	if s, err := oracle.ExpectedSci(16, 1); err != nil || s != "1e+03" {
		t.Errorf("ExpectedSci(16, 1) = (%q, %v), want 1e+03", s, err)
	}
	if s, err := oracle.ExpectedSci(10, 1); err != nil || s != "6e+01" {
		t.Errorf("ExpectedSci(10, 1) = (%q, %v), want 6e+01", s, err)
	}
}
