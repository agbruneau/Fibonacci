package oracle_test

import (
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibAccel/internal/oracle"
)

func TestBinetAgainstExactGoldenAndPRDTable(t *testing.T) {
	t.Parallel()

	// Exact integer verification for n = 0..190 (covers boundaries 87/88 and 186/187).
	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := uint64(0); n <= 190; n++ {
		wantBitlen := uint64(a.BitLen())
		gotBitlen, bErr := oracle.ExpectedBitLen(n)
		if bErr != nil || gotBitlen != wantBitlen {
			t.Fatalf("ExpectedBitLen(%d) = (%d, %v), want %d", n, gotBitlen, bErr, wantBitlen)
		}

		dec := a.String()
		wantTop := dec
		if len(wantTop) > 18 {
			wantTop = wantTop[:18]
		}
		gotTop, tErr := oracle.Top18Digits(n)
		if tErr != nil || gotTop != wantTop {
			t.Fatalf("Top18Digits(%d) = (%q, %v), want %q", n, gotTop, tErr, wantTop)
		}

		a.Add(a, b)
		a, b = b, a
	}

	// Verify all 26 FibGo golden cases against ExpectedBitLen and Top18Digits.
	for _, tc := range loadFibGoGolden(t) {
		val, ok := new(big.Int).SetString(tc.Result, 10)
		if !ok {
			t.Fatalf("invalid decimal for n=%d", tc.N)
		}
		gotBL, bErr := oracle.ExpectedBitLen(tc.N)
		if bErr != nil || gotBL != uint64(val.BitLen()) {
			t.Errorf("golden ExpectedBitLen(%d) = (%d, %v), want %d", tc.N, gotBL, bErr, val.BitLen())
		}

		wantTop := tc.Result
		if len(wantTop) > 18 {
			wantTop = wantTop[:18]
		}
		gotTop, tErr := oracle.Top18Digits(tc.N)
		if tErr != nil || gotTop != wantTop {
			t.Errorf("golden Top18Digits(%d) = (%q, %v), want %q", tc.N, gotTop, tErr, wantTop)
		}

		// Also verify Top18DigitsFromWindow using top <= 8 limbs from the golden value.
		words := val.Bits()
		limbs := make([]uint64, len(words))
		for i, wd := range words {
			limbs[i] = uint64(wd)
		}
		if len(limbs) > 8 {
			limbs = limbs[len(limbs)-8:]
		}
		gotWin, wErr := oracle.Top18DigitsFromWindow(uint64(val.BitLen()), limbs)
		if wErr != nil || gotWin != wantTop {
			t.Errorf("golden Top18DigitsFromWindow(%d) = (%q, %v), want %q", tc.N, gotWin, wErr, wantTop)
		}
	}

	// Normative PRD 3.1 table for n = 10^6..10^12.
	prdTable := []struct {
		n      uint64
		bitlen uint64
		top18  string
	}{
		{1_000_000, 694_241, "195328212870775773"},
		{10_000_000, 6_942_418, "112983437822539976"},
		{100_000_000, 69_424_191, "473710347345633696"},
		{1_000_000_000, 694_241_913, "795231787455468346"},
		{10_000_000_000, 6_942_419_136, "141352122961470245"},
		{100_000_000_000, 69_424_191_362, "445029063904865895"},
		{1_000_000_000_000, 694_241_913_630, "425842268899588358"},
	}
	for _, tc := range prdTable {
		gotBL, bErr := oracle.ExpectedBitLen(tc.n)
		if bErr != nil || gotBL != tc.bitlen {
			t.Errorf("PRD table ExpectedBitLen(%d) = (%d, %v), want %d", tc.n, gotBL, bErr, tc.bitlen)
		}
		gotTop, tErr := oracle.Top18Digits(tc.n)
		if tErr != nil || gotTop != tc.top18 {
			t.Errorf("PRD table Top18Digits(%d) = (%q, %v), want %q", tc.n, gotTop, tErr, tc.top18)
		}
	}
}
