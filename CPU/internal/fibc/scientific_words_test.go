package fibc

import (
	"math/big"
	"strconv"
	"strings"
	"testing"
)

// oracleScientific computes the canonical scientific string independently in
// tests using big.Int.Text(10) strictly as a ground-truth oracle.
func oracleScientific(x *big.Int, precision int) (numDigits int64, sci string) {
	if x.Sign() == 0 {
		return 1, "0"
	}
	digits := x.Text(10)
	numDigits = int64(len(digits))
	exp := numDigits - 1

	mant := make([]byte, precision)
	if len(digits) <= precision {
		copy(mant, digits)
		for i := len(digits); i < precision; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant, digits[:precision])
		rest := digits[precision:]
		roundUp := false
		if rest[0] > '5' {
			roundUp = true
		} else if rest[0] == '5' {
			if strings.TrimLeft(rest[1:], "0") != "" {
				roundUp = true
			} else {
				roundUp = (mant[precision-1]-'0')%2 == 1
			}
		}
		if roundUp {
			carry := true
			for i := precision - 1; i >= 0; i-- {
				if mant[i] < '9' {
					mant[i]++
					carry = false
					break
				}
				mant[i] = '0'
			}
			if carry {
				mant[0] = '1'
				exp++
			}
		}
	}

	var sb strings.Builder
	sb.WriteByte(mant[0])
	if precision > 1 {
		sb.WriteByte('.')
		sb.Write(mant[1:])
	}
	sb.WriteString("e+")
	if exp < 10 {
		sb.WriteByte('0')
	}
	sb.WriteString(strconv.FormatInt(exp, 10))
	return numDigits, sb.String()
}

func fastFibTest(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)

	bit := uint64(1)
	for bit <= n>>1 {
		bit <<= 1
	}
	for ; bit > 0; bit >>= 1 {
		t1.Lsh(b, 1)
		t1.Sub(t1, a)
		t2.Mul(a, t1)
		t1.Mul(a, a)
		t3.Mul(b, b)
		t3.Add(t3, t1)

		if n&bit != 0 {
			a.Set(t3)
			b.Add(t2, t3)
		} else {
			a.Set(t2)
			b.Set(t3)
		}
	}
	return a
}

func TestFormatScientific_EdgeAndInvalid(t *testing.T) {
	t.Parallel()

	if d, s := FormatScientific(nil, 7); d != 0 || s != "" {
		t.Fatalf("nil: got (%d, %q), want (0, \"\")", d, s)
	}
	if d, s := FormatScientific(big.NewInt(-42), 7); d != 0 || s != "" {
		t.Fatalf("negative: got (%d, %q), want (0, \"\")", d, s)
	}
	for _, p := range []int{-1, 0, 1, 7, 17, 34, 99} {
		if d, s := FormatScientific(big.NewInt(0), p); d != 1 || s != "0" {
			t.Fatalf("zero (p=%d): got (%d, %q), want (1, \"0\")", p, d, s)
		}
	}
	// Default clamping: p<=0 -> 7, p>34 -> 34
	if _, s := FormatScientific(big.NewInt(55), 0); s != "5.500000e+01" {
		t.Fatalf("p=0 clamp: got %q", s)
	}
	if _, s := FormatScientific(big.NewInt(55), 50); len(s) != 34+1+4 { // d.33digits + e+01
		t.Fatalf("p=50 clamp: got %q (len=%d)", s, len(s))
	}
	// FormatScientificWords with unnormalized trailing zeros
	if d, s := FormatScientificWords([]big.Word{55, 0, 0}, 7); d != 2 || s != "5.500000e+01" {
		t.Fatalf("unnormalized words: got (%d, %q)", d, s)
	}
}

func TestFormatScientific_SmallAndUint128Boundaries(t *testing.T) {
	t.Parallel()

	p10 := func(e int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(e), nil)
	}
	u128Max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))

	values := []*big.Int{
		big.NewInt(1),
		big.NewInt(5),
		big.NewInt(9),
		big.NewInt(10),
		big.NewInt(15),
		big.NewInt(25),
		big.NewInt(35),
		big.NewInt(55),
		big.NewInt(95),
		big.NewInt(99),
		big.NewInt(99999995),
		big.NewInt(12345665),
		big.NewInt(12345675),
		new(big.Int).SetUint64(12200160415121876738), // F(93)
		new(big.Int).SetUint64(^uint64(0)),
		new(big.Int).Lsh(big.NewInt(1), 64),
		p10(19),
		new(big.Int).Sub(p10(19), big.NewInt(1)),
		p10(38),
		new(big.Int).Sub(p10(38), big.NewInt(1)),
		new(big.Int).Add(p10(38), big.NewInt(1)),
		u128Max,
	}

	for _, v := range values {
		for _, p := range []int{1, 2, 7, 17, 18, 19, 34} {
			gotDigits, gotSci := FormatScientific(v, p)
			wantDigits, wantSci := oracleScientific(v, p)
			if gotDigits != wantDigits || gotSci != wantSci {
				t.Errorf("x=%s p=%d: got (%d, %q), want (%d, %q)",
					v.Text(10), p, gotDigits, gotSci, wantDigits, wantSci)
			}
		}
	}
}

func TestFormatScientific_LargeAndExtensibleWindowAndExactTies(t *testing.T) {
	t.Parallel()

	p10 := func(e int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(e), nil)
	}
	mulP10 := func(m, e int64) *big.Int {
		return new(big.Int).Mul(big.NewInt(m), p10(e))
	}

	values := []*big.Int{
		// Just above 128 bits
		new(big.Int).Lsh(big.NewInt(1), 128),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 129), big.NewInt(1)),
		// All-1s top 128 bits
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 500), big.NewInt(1)),
		// Exact powers of 10 and +/- 1 neighbors (force decade straddle & exact binary)
		p10(40),
		new(big.Int).Sub(p10(40), big.NewInt(1)),
		new(big.Int).Add(p10(40), big.NewInt(1)),
		p10(200),
		new(big.Int).Sub(p10(200), big.NewInt(1)),
		new(big.Int).Add(p10(200), big.NewInt(1)),
		// Exact half-to-even ties at P=7 and +/- 1 neighbors
		mulP10(12345665, 100), // even -> 1.234566e+107
		mulP10(12345675, 100), // odd  -> 1.234568e+107
		new(big.Int).Add(mulP10(12345665, 100), big.NewInt(1)),
		new(big.Int).Sub(mulP10(12345675, 100), big.NewInt(1)),
		// Exact tie with carry 9.9999995 -> 1.000000e+(e+1)
		mulP10(99999995, 100),
		new(big.Int).Sub(mulP10(99999995, 100), big.NewInt(1)),
		new(big.Int).Add(mulP10(99999995, 100), big.NewInt(1)),
		// Exact tie at P=1
		mulP10(95, 150),
		mulP10(25, 150),
		mulP10(35, 150),
		// Exact tie at P=34
		new(big.Int).Add(new(big.Int).Mul(p10(34), p10(80)), new(big.Int).Mul(big.NewInt(5), p10(79))),
	}

	for _, v := range values {
		for _, p := range []int{1, 7, 17, 19, 34} {
			gotDigits, gotSci := FormatScientific(v, p)
			wantDigits, wantSci := oracleScientific(v, p)
			if gotDigits != wantDigits || gotSci != wantSci {
				t.Errorf("bitLen=%d p=%d: got (%d, %q), want (%d, %q)",
					v.BitLen(), p, gotDigits, gotSci, wantDigits, wantSci)
			}
		}
	}
}

func TestFormatScientific_DecadeCarryAndExactMidpointFallback(t *testing.T) {
	t.Parallel()

	// Review Focus #1: 99_999_999 at P=7 must report numDigits = 8 (exp10 before
	// rounding carry + 1), NOT 9, even though sci carries to "1.000000e+08".
	d, sci := FormatScientific(big.NewInt(99_999_999), 7)
	if d != 8 || sci != "1.000000e+08" {
		t.Fatalf("FormatScientific(99_999_999, 7) = (%d, %q), want (8, \"1.000000e+08\")", d, sci)
	}

	// Clamping & edge contracts.
	if d, s := FormatScientific(nil, 7); d != 0 || s != "" {
		t.Fatalf("nil: got (%d, %q)", d, s)
	}
	if d, s := FormatScientific(big.NewInt(-1), 7); d != 0 || s != "" {
		t.Fatalf("negative: got (%d, %q)", d, s)
	}
	if d, s := FormatScientific(big.NewInt(0), 7); d != 1 || s != "0" {
		t.Fatalf("zero: got (%d, %q)", d, s)
	}
	if d, s := FormatScientific(big.NewInt(99_999_999), 0); d != 8 || s != "1.000000e+08" {
		t.Fatalf("precision<1 clamp: got (%d, %q)", d, s)
	}
	if d, s := FormatScientific(big.NewInt(99_999_999), 50); d != 8 || s != "9.999999900000000000000000000000000e+07" {
		t.Fatalf("precision>34 clamp: got (%d, %q)", d, s)
	}

	p10 := func(e int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(e), nil)
	}
	// Exact midpoints 10^k * (2m+1)/2 across small, >8 limbs, >32 limbs, and shift10 > 512.
	midpoints := []struct {
		m int64
		k int64
		p int
	}{
		{0, 1, 1},         // 5 * 10^0 = 5 (m=0 -> even -> 0? Actually 10^0*(1)/2 not int; k>=1)
		{1, 1, 1},         // 15 -> 2e+01
		{2, 1, 1},         // 25 -> 2e+01
		{9, 1, 1},         // 95 -> 1e+02 (carry, numDigits=2)
		{1234566, 200, 7}, // 10^200 * (2*1234566+1)/2 = 12345665 * 10^199 (even)
		{1234567, 200, 7}, // odd
		{9999999, 600, 7}, // shift10 > 512 with decade carry
		{1234566, 600, 7}, // shift10 > 512 even tie
		{1234567, 600, 7}, // shift10 > 512 odd tie
	}
	for _, tc := range midpoints {
		if tc.m == 0 {
			continue
		}
		// 10^k * (2m+1)/2 = (2m+1) * 5 * 10^(k-1)
		val := new(big.Int).Mul(big.NewInt((2*tc.m+1)*5), p10(tc.k-1))
		gotD, gotS := FormatScientific(val, tc.p)
		wantD, wantS := oracleScientific(val, tc.p)
		if gotD != wantD || gotS != wantS {
			t.Errorf("midpoint m=%d k=%d p=%d: got (%d, %q), want (%d, %q)",
				tc.m, tc.k, tc.p, gotD, gotS, wantD, wantS)
		}
	}

	// Decade straddle cases with !exactIn (> 8 limbs = > 512 bits) falling back to Stage 2.
	straddles := []*big.Int{
		new(big.Int).Sub(p10(200), big.NewInt(1)),
		p10(200),
		new(big.Int).Add(p10(200), big.NewInt(1)),
		new(big.Int).Sub(p10(600), big.NewInt(1)),
		p10(600),
		new(big.Int).Add(p10(600), big.NewInt(1)),
	}
	for _, v := range straddles {
		for _, p := range []int{1, 7, 17, 34} {
			gotD, gotS := FormatScientific(v, p)
			wantD, wantS := oracleScientific(v, p)
			if gotD != wantD || gotS != wantS {
				t.Errorf("straddle bitLen=%d p=%d: got (%d, %q), want (%d, %q)",
					v.BitLen(), p, gotD, gotS, wantD, wantS)
			}
		}
	}
}

func TestFormatScientific_FibonacciParity(t *testing.T) {
	t.Parallel()

	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := 0; n <= 1000; n++ {
		if n <= 120 || n == 200 || n == 500 || n == 1000 {
			for _, p := range []int{1, 7, 17, 34} {
				gotDigits, gotSci := FormatScientific(a, p)
				wantDigits, wantSci := oracleScientific(a, p)
				if gotDigits != wantDigits || gotSci != wantSci {
					t.Fatalf("F(%d) p=%d: got (%d, %q), want (%d, %q)",
						n, p, gotDigits, gotSci, wantDigits, wantSci)
				}
			}
		}
		a.Add(a, b)
		a, b = b, a
	}
}

func TestFormatScientific_MultiBillionBitSynthetic(t *testing.T) {
	t.Parallel()

	// F(10^10) scale: bitlen = 6_942_419_136. Verify decoupled uint64 exponent
	// resolves in O(1) without allocating a multi-GiB big.Int.
	const bitlen uint64 = 6_942_419_136
	totalLimbs := LimbsCount(bitlen)
	topLimbs := []uint64{0x0123456789ABCDEF, 0xC123456789ABCDEF}
	var buf [64]byte
	out, digits, ok := appendSciTopLimbs(buf[:0], bitlen, totalLimbs, topLimbs, false, 7)
	if !ok {
		t.Fatal("expected O(1) resolution for multi-billion-bit value")
	}
	if digits != 2_089_876_403 {
		t.Errorf("digits = %d, want 2089876403", digits)
	}
	if !strings.HasSuffix(string(out), "e+2089876402") {
		t.Errorf("sci = %q, want exponent e+2089876402", string(out))
	}
}

func TestAppendScientificWords_ZeroAllocs(t *testing.T) {
	// Not t.Parallel(): testing.AllocsPerRun cannot run reliably in parallel.
	var buf [64]byte
	small := big.NewInt(1234567890123456789).Bits()
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = AppendScientificWords(buf[:0], small, 7)
	}); allocs != 0 {
		t.Errorf("uint128 fast path allocs = %v, want 0", allocs)
	}

	large := new(big.Int).Lsh(big.NewInt(123456789), 1000).Bits()
	for _, p := range []int{7, 34} {
		if allocs := testing.AllocsPerRun(100, func() {
			_, _ = AppendScientificWords(buf[:0], large, p)
		}); allocs != 0 {
			t.Errorf("large Stage 1 fast path (P=%d) allocs = %v, want 0", p, allocs)
		}
	}

	huge := new(big.Int).Lsh(big.NewInt(987654321), 100_000).Bits()
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = AppendScientificWords(buf[:0], huge, 7)
	}); allocs != 0 {
		t.Errorf("huge Stage 1 fast path allocs = %v, want 0", allocs)
	}
}

func TestFormatScientificWords_ParityWithFormatScientific61(t *testing.T) {
	t.Parallel()

	p10 := func(e int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(e), nil)
	}
	u512Max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 512), big.NewInt(1))

	cases := []*big.Int{
		big.NewInt(0),
		big.NewInt(1),
		big.NewInt(9),
		big.NewInt(10),
		big.NewInt(99_999_999),
		new(big.Int).SetUint64(^uint64(0)),
		new(big.Int).Lsh(big.NewInt(1), 64),
		new(big.Int).SetUint64(12200160415121876738), // F(93)
		p10(19),
		p10(38),
		u512Max, // exact 8 limbs
		fastFibTest(100),
		fastFibTest(10_000),
		fastFibTest(1_000_000),
	}

	for _, v := range cases {
		words := v.Bits()
		bitlen := WordsBitLen(words)
		limbs := LimbsCount(bitlen)
		_, topLimbs := ExtractBoundaryLimbsFromWords(words)
		exactIn := limbs <= BoundaryLimbWindow

		for _, p := range []int{1, 7, 17, 34} {
			_, gotSci := FormatScientificWords(words, p)
			wantSci, err := FormatScientific61(bitlen, topLimbs, exactIn, p)
			if err != nil {
				t.Fatalf("FormatScientific61(bitlen=%d, p=%d) unexpected err: %v", bitlen, p, err)
			}
			if gotSci != wantSci {
				t.Errorf("parity mismatch (bitlen=%d, p=%d): FormatScientificWords=%q != FormatScientific61=%q",
					bitlen, p, gotSci, wantSci)
			}
		}
	}
}

func BenchmarkFormatScientific(b *testing.B) {
	small := new(big.Int).SetUint64(12200160415121876738) // F(93)
	med := new(big.Int).Lsh(big.NewInt(123456789), 100_000)
	large := new(big.Int).Lsh(big.NewInt(987654321), 10_000_000)

	cases := []struct {
		name string
		val  *big.Int
		prec int
	}{
		{"Uint128_P7", small, 7},
		{"100Kbits_P7", med, 7},
		{"10Mbits_P7", large, 7},
		{"10Mbits_P34", large, 34},
	}

	for _, tc := range cases {
		words := tc.val.Bits()
		b.Run("AppendWords/"+tc.name, func(b *testing.B) {
			var buf [64]byte
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				out, _ := AppendScientificWords(buf[:0], words, tc.prec)
				if len(out) == 0 {
					b.Fatal("empty scientific output")
				}
			}
		})
		b.Run("FormatBigInt/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_, s := FormatScientific(tc.val, tc.prec)
				if s == "" {
					b.Fatal("empty scientific output")
				}
			}
		})
	}
}
