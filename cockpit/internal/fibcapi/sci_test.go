package fibcapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/fibc"
)

// fibBigFastDoubling computes F(n) exactly as *big.Int in O(log n) multiplications.
func fibBigFastDoubling(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	c := new(big.Int)
	d := new(big.Int)
	t := new(big.Int)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		// c = a * (2*b - a)
		t.Lsh(b, 1)
		t.Sub(t, a)
		c.Mul(a, t)
		// d = a^2 + b^2
		a.Mul(a, a)
		b.Mul(b, b)
		d.Add(a, b)
		if (n>>uint(i))&1 != 0 {
			a.Set(d)
			b.Add(c, d)
		} else {
			a.Set(c)
			b.Set(d)
		}
	}
	return a
}

// extractTopLimbsWindow extracts up to maxWin top 64-bit limbs (LSW->MSW) from v.
func extractTopLimbsWindow(v *big.Int, maxWin int) (uint64, []uint64) {
	bitlen := uint64(v.BitLen())
	if bitlen == 0 {
		return 0, nil
	}
	words := v.Bits()
	var limbs []uint64
	if bits.UintSize == 64 {
		limbs = make([]uint64, len(words))
		for i, w := range words {
			limbs[i] = uint64(w)
		}
	} else {
		nLimbs := (len(words) + 1) / 2
		limbs = make([]uint64, nLimbs)
		for i := range nLimbs {
			lo := uint64(words[2*i])
			var hi uint64
			if 2*i+1 < len(words) {
				hi = uint64(words[2*i+1])
			}
			limbs[i] = lo | (hi << 32)
		}
	}
	if len(limbs) > maxWin {
		limbs = limbs[len(limbs)-maxWin:]
	}
	return bitlen, limbs
}

// formatSciReference computes canonical scientific notation using exact base-10
// string conversion and half-to-even rounding as an independent oracle for tests.
func formatSciReference(v *big.Int, precision int) string {
	if v.Sign() == 0 {
		return "0"
	}
	s := v.String()
	exp := len(s) - 1
	mant := make([]byte, precision)
	if len(s) <= precision {
		copy(mant, s)
		for i := len(s); i < precision; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant, s[:precision])
		rest := s[precision:]
		roundUp := false
		if rest[0] > '5' {
			roundUp = true
		} else if rest[0] == '5' {
			nonZeroTail := false
			for i := 1; i < len(rest); i++ {
				if rest[i] != '0' {
					nonZeroTail = true
					break
				}
			}
			if nonZeroTail || ((mant[precision-1]-'0')&1) == 1 {
				roundUp = true
			}
		}
		if roundUp {
			carry := true
			for i := precision - 1; i >= 0 && carry; i-- {
				if mant[i] < '9' {
					mant[i]++
					carry = false
				} else {
					mant[i] = '0'
				}
			}
			if carry {
				mant[0] = '1'
				exp++
			}
		}
	}

	var b strings.Builder
	b.WriteByte(mant[0])
	if precision > 1 {
		b.WriteByte('.')
		b.Write(mant[1:])
	}
	if exp < 10 {
		fmt.Fprintf(&b, "e+0%d", exp)
	} else {
		fmt.Fprintf(&b, "e+%d", exp)
	}
	return b.String()
}

// computeApproxFibTopWindow computes exact bitlen and top 8 limbs for huge F(n)
// (such as F(10B)) using high-precision big.Float Binet formula phi^n / sqrt(5).
func computeApproxFibTopWindow(n uint64) (uint64, []uint64) {
	const prec = 1024
	five := new(big.Float).SetPrec(prec).SetUint64(5)
	sqrt5 := new(big.Float).SetPrec(prec).Sqrt(five)
	one := new(big.Float).SetPrec(prec).SetUint64(1)
	two := new(big.Float).SetPrec(prec).SetUint64(2)
	phi := new(big.Float).SetPrec(prec).Add(one, sqrt5)
	phi.Quo(phi, two)

	// Binary exponentiation of phi^n with decoupled int64 binary exponent.
	type decFloat struct {
		m *big.Float
		e int64
	}
	norm := func(f *big.Float, e int64) decFloat {
		m := new(big.Float).SetPrec(prec)
		de := f.MantExp(m)
		return decFloat{m: m, e: e + int64(de)}
	}
	mulDF := func(a, b decFloat) decFloat {
		p := new(big.Float).SetPrec(prec).Mul(a.m, b.m)
		return norm(p, a.e+b.e)
	}

	res := norm(new(big.Float).SetPrec(prec).SetUint64(1), 0)
	base := norm(phi, 0)
	for exp := n; exp > 0; exp >>= 1 {
		if exp&1 == 1 {
			res = mulDF(res, base)
		}
		if exp > 1 {
			base = mulDF(base, base)
		}
	}

	invSqrt5 := norm(new(big.Float).SetPrec(prec).Quo(one, sqrt5), 0)
	fn := mulDF(res, invSqrt5)

	// fn = fn.m * 2^fn.e where fn.m in [0.5, 1), so bitlen = fn.e.
	bitlen := uint64(fn.e)
	totalLimbs := (bitlen-1)/64 + 1
	skippedLimbs := totalLimbs - 8
	remShift := bitlen - skippedLimbs*64 // in [449, 512]

	scaled := new(big.Float).SetPrec(prec).SetMantExp(fn.m, int(remShift))
	topInt, _ := scaled.Int(nil)
	_, topLimbs := extractTopLimbsWindow(topInt, 8)
	return bitlen, topLimbs
}

func TestFormatSciFromWindowParityAllPrecisions(t *testing.T) {
	t.Parallel()

	// 1. Full P in [1, 34] parity against exact decimal oracle on canonical Fibonacci values.
	fibIndices := []uint64{0, 1, 2, 10, 16, 20, 93, 94, 185, 1000, 10000}
	for _, n := range fibIndices {
		val := fibBigFastDoubling(n)
		bitlen, topLimbs := extractTopLimbsWindow(val, 8)
		for p := MinSciPrecision; p <= MaxSciPrecision; p++ {
			got, err := FormatSciFromWindow(bitlen, topLimbs, p)
			if err != nil {
				t.Fatalf("F(%d) P=%d unexpected error: %v", n, p, err)
			}
			want := formatSciReference(val, p)
			if got != want {
				t.Fatalf("F(%d) P=%d got %q, want %q", n, p, got, want)
			}
		}
	}

	// 2. Canonical FibGPU/contracts vectors (fib_0, fib_1, fib_2, fib_10, fib_93, fib_94).
	contractsDir := filepath.Join("..", "..", "..", "FibGPU", "contracts")
	vecBytes, err := os.ReadFile(filepath.Join(contractsDir, "vectors.json"))
	if err != nil {
		t.Fatalf("read FibGPU/contracts/vectors.json: %v", err)
	}
	var vectors []struct {
		File   string `json:"file"`
		N      uint64 `json:"n"`
		Bitlen uint64 `json:"bitlen"`
		Sci    string `json:"sci"`
	}
	if err := json.Unmarshal(vecBytes, &vectors); err != nil {
		t.Fatalf("unmarshal vectors.json: %v", err)
	}
	for _, vec := range vectors {
		f, err := os.Open(filepath.Join(contractsDir, vec.File))
		if err != nil {
			t.Fatalf("open %s: %v", vec.File, err)
		}
		sum, vErr := fibc.ValidateFrame(f, nil)
		_ = f.Close()
		if vErr != nil {
			t.Fatalf("ValidateFrame(%s): %v", vec.File, vErr)
		}
		got, sErr := FormatSciFromWindow(sum.Bitlen, sum.TopLimbs, DefaultSciPrecision)
		if sErr != nil {
			t.Fatalf("FormatSciFromWindow(%s): %v", vec.File, sErr)
		}
		if got != vec.Sci {
			t.Errorf("%s (N=%d) P=7 got %q, want %q", vec.File, vec.N, got, vec.Sci)
		}
	}

	// 3. F(1M) exact fast doubling -> verified "1.953282e+208987" at P=7 and full P=1..34 validity.
	f1M := fibBigFastDoubling(1_000_000)
	bitlen1M, topLimbs1M := extractTopLimbsWindow(f1M, 8)
	if bitlen1M != 694_241 {
		t.Fatalf("F(1M) bitlen=%d, want 694241", bitlen1M)
	}
	sci1M7, err := FormatSciFromWindow(bitlen1M, topLimbs1M, 7)
	if err != nil || sci1M7 != "1.953282e+208987" {
		t.Fatalf("F(1M) P=7 got (%q, %v), want 1.953282e+208987", sci1M7, err)
	}
	sci1M34, err := FormatSciFromWindow(bitlen1M, topLimbs1M, 34)
	if err != nil {
		t.Fatalf("F(1M) P=34 error: %v", err)
	}
	for p := MinSciPrecision; p <= MaxSciPrecision; p++ {
		s, err := FormatSciFromWindow(bitlen1M, topLimbs1M, p)
		if err != nil {
			t.Fatalf("F(1M) P=%d error: %v", p, err)
		}
		if !strings.HasSuffix(s, "e+208987") {
			t.Errorf("F(1M) P=%d unexpected exponent in %q", p, s)
		}
	}
	if !strings.HasPrefix(sci1M34, "1.953282") {
		t.Errorf("F(1M) P=34 %q does not match P=7 prefix", sci1M34)
	}

	// 4. F(10B) from 8-limb top window -> "1.413521e+2089876402" for P=7 and valid for P=1..34.
	bitlen10B, topLimbs10B := computeApproxFibTopWindow(10_000_000_000)
	if bitlen10B != 6_942_419_136 {
		t.Fatalf("F(10B) bitlen=%d, want 6942419136", bitlen10B)
	}
	sci10B7, err := FormatSciFromWindow(bitlen10B, topLimbs10B, 7)
	if err != nil || sci10B7 != "1.413521e+2089876402" {
		t.Fatalf("F(10B) P=7 got (%q, %v), want 1.413521e+2089876402", sci10B7, err)
	}
	for p := MinSciPrecision; p <= MaxSciPrecision; p++ {
		s, err := FormatSciFromWindow(bitlen10B, topLimbs10B, p)
		if err != nil {
			t.Fatalf("F(10B) P=%d error: %v", p, err)
		}
		if !strings.HasSuffix(s, "e+2089876402") {
			t.Errorf("F(10B) P=%d unexpected exponent in %q", p, s)
		}
	}

	// 5. Half-to-even rounding and 9.999... -> 1.000...e+(exp+1) carry rollover edge cases.
	pow10 := func(exp int) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
	}
	mulPow10 := func(coeff int64, exp int) *big.Int {
		return new(big.Int).Mul(big.NewInt(coeff), pow10(exp))
	}

	edgeCases := []struct {
		name string
		val  *big.Int
		prec int
		want string
	}{
		{"zero_p1", big.NewInt(0), 1, "0"},
		{"zero_p7", big.NewInt(0), 7, "0"},
		{"zero_p34", big.NewInt(0), 34, "0"},
		{"one_p1", big.NewInt(1), 1, "1e+00"},
		{"one_p7", big.NewInt(1), 7, "1.000000e+00"},
		{"tie_even_down_45", big.NewInt(45), 1, "4e+01"},
		{"tie_even_up_55", big.NewInt(55), 1, "6e+01"},
		{"tie_even_down_6765", big.NewInt(6765), 3, "6.76e+03"},
		{"rollover_95_p1", big.NewInt(95), 1, "1e+02"},
		{"rollover_987_p1", big.NewInt(987), 1, "1e+03"},
		{"no_rollover_987_p2", big.NewInt(987), 2, "9.9e+02"},
		{"no_rollover_99999994_p7", big.NewInt(99999994), 7, "9.999999e+07"},
		{"rollover_99999995_p7", big.NewInt(99999995), 7, "1.000000e+08"},
		{"tie_u128_even", mulPow10(125, 25), 2, "1.2e+27"},
		{"tie_u128_odd", mulPow10(135, 25), 2, "1.4e+27"},
		{"tie_512bit_even", mulPow10(125, 60), 2, "1.2e+62"},
		{"tie_512bit_odd", mulPow10(135, 60), 2, "1.4e+62"},
		{"tie_small_window_15e40", mulPow10(15, 40), 1, "2e+41"},
		{"tie_small_window_25e40", mulPow10(25, 40), 1, "2e+41"},
		{"rollover_95e40", mulPow10(95, 40), 1, "1e+42"},
		{"rollover_10_40_m1", new(big.Int).Sub(pow10(40), big.NewInt(1)), 7, "1.000000e+40"},
		{"exact_10_40", pow10(40), 7, "1.000000e+40"},
		{"rollover_10_200_m1", new(big.Int).Sub(pow10(200), big.NewInt(1)), 7, "1.000000e+200"},
		{"rollover_10_200_m1_p34", new(big.Int).Sub(pow10(200), big.NewInt(1)), 34, "1." + strings.Repeat("0", 33) + "e+200"},
		{"all_ones_2_600_m1", new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 600), big.NewInt(1)), 7, "4.149516e+180"},
	}

	for _, tc := range edgeCases {
		bl, win := extractTopLimbsWindow(tc.val, 8)
		got, err := FormatSciFromWindow(bl, win, tc.prec)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// 6. Precision and input validation rejections.
	if _, err := FormatSciFromWindow(1, []uint64{1}, 0); !errors.Is(err, ErrInvalidPrecision) || ErrorCodeOf(err) != config.ErrUsage {
		t.Errorf("P=0 got (%v, code=%s), want ErrInvalidPrecision / ERR_USAGE", err, ErrorCodeOf(err))
	}
	if _, err := FormatSciFromWindow(1, []uint64{1}, 35); !errors.Is(err, ErrInvalidPrecision) || ErrorCodeOf(err) != config.ErrUsage {
		t.Errorf("P=35 got (%v, code=%s), want ErrInvalidPrecision / ERR_USAGE", err, ErrorCodeOf(err))
	}
	if _, err := FormatSciFromWindow(0, []uint64{1}, 7); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bitlen=0 with non-empty limbs got %v, want ErrInvalidFormat", err)
	}
	if _, err := FormatSciFromWindow(64, nil, 7); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("bitlen=64 with nil limbs got %v, want ErrInvalidFormat", err)
	}
	if _, err := FormatSciFromWindow(64, []uint64{1, 2}, 7); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("window > totalLimbs got %v, want ErrInvalidFormat", err)
	}
	if _, err := FormatSciFromWindow(65, []uint64{1, 0}, 7); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("leading zero top limb got %v, want ErrInvalidFormat", err)
	}
	if _, err := FormatSciFromWindow(66, []uint64{1, 1}, 7); !errors.Is(err, ErrInvalidFormat) {
		t.Errorf("top limb bitlen mismatch got %v, want ErrInvalidFormat", err)
	}
}

func TestSciHasZeroFloatingPointTypes(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sci.go", nil, 0)
	if err != nil {
		t.Fatalf("parse sci.go: %v", err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if ident.Name == "float64" || ident.Name == "float32" {
			t.Errorf("sci.go must not use floating-point type %q at %s", ident.Name, fset.Position(ident.Pos()))
		}
		return true
	})
}
