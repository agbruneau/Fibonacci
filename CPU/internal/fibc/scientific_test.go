package fibc

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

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

func TestFormatScientific61Strict(t *testing.T) {
	t.Parallel()

	got0, err := FormatScientific61(0, nil, true, 7)
	if err != nil || got0 != "0" {
		t.Fatalf("F(0) sci61 = (%q, %v), want (0, nil)", got0, err)
	}

	tests := []struct {
		name      string
		val       *big.Int
		precision int
		want      string
	}{
		{"F1_P7", big.NewInt(1), 7, "1.000000e+00"},
		{"F1_P1", big.NewInt(1), 1, "1e+00"},
		{"F10_P7", big.NewInt(55), 7, "5.500000e+01"},
		{"F93_P7", new(big.Int).SetUint64(12200160415121876738), 7, "1.220016e+19"},
		{"F93_P34", new(big.Int).SetUint64(12200160415121876738), 34, "1.220016041512187673800000000000000e+19"},
		{"MidpointEvenDown", big.NewInt(2500), 1, "2e+03"},
		{"MidpointOddUp", big.NewInt(3500), 1, "4e+03"},
		{"DecadeCarry", big.NewInt(99999999), 7, "1.000000e+08"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			limbs := bigIntToLimbs(tc.val)
			bl := LimbsBitLen(limbs)
			_, top := ExtractBoundaryLimbs(limbs)
			got, sErr := FormatScientific61(bl, top, true, tc.precision)
			if sErr != nil {
				t.Fatalf("FormatScientific61: %v", sErr)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	// Straddling midpoint with truncated top limbs (!exactIn) MUST fail closed.
	mid := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	mid.Mul(mid, big.NewInt(25))
	midLimbs := bigIntToLimbs(mid)
	bl := LimbsBitLen(midLimbs)
	_, top := ExtractBoundaryLimbs(midLimbs)
	if _, sErr := FormatScientific61(bl, top[len(top)-1:], false, 1); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("expected ErrInvalidTopLimbs on straddling truncated interval, got %v", sErr)
	}

	// >8 topLimbs trimming in normalizeSci61Inputs (both exact and inexact).
	big10Limbs := new(big.Int).Lsh(big.NewInt(1), 64*9+10)
	all10 := bigIntToLimbs(big10Limbs)
	bl10 := LimbsBitLen(all10)
	if got, sErr := FormatScientific61(bl10, all10, true, 15); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10 limbs exact): (%q, %v)", got, sErr)
	}
	all10[0] = 1
	if got, sErr := FormatScientific61(bl10, all10, true, 15); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10 limbs non-zero dropped): (%q, %v)", got, sErr)
	}

	// Decade straddle: 10^25 - 1 truncated to top 1 limb (!exactIn).
	pow25 := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	pow25Minus1 := new(big.Int).Sub(pow25, big.NewInt(1))
	limbs25 := bigIntToLimbs(pow25Minus1)
	bl25 := LimbsBitLen(limbs25)
	_, top25 := ExtractBoundaryLimbs(limbs25)
	if got, sErr := FormatScientific61(bl25, top25[len(top25)-1:], false, 1); sErr != nil || got != "1e+25" {
		t.Errorf("decade straddle P=1 = (%q, %v), want (1e+25, nil)", got, sErr)
	}
	if _, sErr := FormatScientific61(bl25, top25[len(top25)-1:], false, 34); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("decade straddle P=34 expected ErrInvalidTopLimbs, got %v", sErr)
	}

	// Large shift10 > 512 (> 2000 bits) with 8 limbs.
	huge := new(big.Int).Exp(big.NewInt(10), big.NewInt(600), nil)
	huge.Add(huge, big.NewInt(12345))
	hugeLimbs := bigIntToLimbs(huge)
	blHuge := LimbsBitLen(hugeLimbs)
	_, topHuge := ExtractBoundaryLimbs(hugeLimbs)
	if got, sErr := FormatScientific61(blHuge, topHuge, false, 34); sErr != nil || got == "" {
		t.Errorf("FormatScientific61(10^600): (%q, %v)", got, sErr)
	}
	hugeMid := new(big.Int).Exp(big.NewInt(10), big.NewInt(600), nil)
	hugeMid.Mul(hugeMid, big.NewInt(25))
	hugeMidLimbs := bigIntToLimbs(hugeMid)
	blHugeMid := LimbsBitLen(hugeMidLimbs)
	_, topHugeMid := ExtractBoundaryLimbs(hugeMidLimbs)
	if _, sErr := FormatScientific61(blHugeMid, topHugeMid[len(topHugeMid)-1:], false, 1); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("huge shift10 straddle expected ErrInvalidTopLimbs, got %v", sErr)
	}

	belowMid := new(big.Int).Exp(big.NewInt(10), big.NewInt(25), nil)
	belowMid.Mul(belowMid, big.NewInt(24))
	belowLimbs := bigIntToLimbs(belowMid)
	blBelow := LimbsBitLen(belowLimbs)
	_, topBelow := ExtractBoundaryLimbs(belowLimbs)
	if got, sErr := FormatScientific61(blBelow, topBelow, false, 1); sErr != nil || got != "2e+26" {
		t.Errorf("below midpoint P=1 = (%q, %v), want (2e+26, nil)", got, sErr)
	}

	pow30 := new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
	for _, mul := range []int64{25, 35, 24, 26} {
		v := new(big.Int).Mul(pow30, big.NewInt(mul))
		vl := bigIntToLimbs(v)
		bl := LimbsBitLen(vl)
		_, top := ExtractBoundaryLimbs(vl)
		if s, sErr := FormatScientific61(bl, top, true, 1); sErr != nil || s == "" {
			t.Errorf("FormatScientific61(%d*10^30): (%q, %v)", mul, s, sErr)
		}
	}
	aboveMid := new(big.Int).Mul(pow30, big.NewInt(25))
	aboveMid.Add(aboveMid, big.NewInt(1))
	aboveLimbs := bigIntToLimbs(aboveMid)
	blAbove := LimbsBitLen(aboveLimbs)
	_, topAbove := ExtractBoundaryLimbs(aboveLimbs)
	if s, sErr := FormatScientific61(blAbove, topAbove, false, 1); sErr != nil || s != "3e+31" {
		t.Errorf("aboveMid P=1 = (%q, %v), want 3e+31", s, sErr)
	}

	p34Val := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	p34Val.Sub(p34Val, big.NewInt(1))
	p34Limbs := bigIntToLimbs(p34Val)
	bl34 := LimbsBitLen(p34Limbs)
	_, top34 := ExtractBoundaryLimbs(p34Limbs)
	if s, sErr := FormatScientific61(bl34, top34, true, 34); sErr != nil || s != "1.000000000000000000000000000000000e+40" {
		t.Errorf("10^40-1 P=34 = (%q, %v)", s, sErr)
	}

	// Helpers edge coverage
	u128High := bf768FromU128(u128{hi: 1 << 63, lo: 7})
	if u128High.exp != 128 || u128High.mant[11] != 1<<63 || u128High.mant[10] != 7 {
		t.Errorf("bf768FromU128(lz=0): %+v", u128High)
	}
	u128Mid := bf768FromU128(u128{hi: 5, lo: 9})
	if cmpBF768(u128High, u128Mid) <= 0 || cmpBF768(u128Mid, u128High) >= 0 {
		t.Error("cmpBF768 exp ordering mismatch")
	}
	sameExpHi := u128High
	sameExpHi.mant[0] = 1
	if cmpBF768(sameExpHi, u128High) <= 0 || cmpBF768(u128High, sameExpHi) >= 0 {
		t.Error("cmpBF768 mant ordering mismatch")
	}
	carryOut := addBitBF768(bf768{mant: [12]uint64{^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0)}, exp: 10}, 0)
	if carryOut.exp != 11 || carryOut.mant[11] != 1<<63 {
		t.Errorf("addBitBF768 carry-out: %+v", carryOut)
	}
	if r0 := roundBF768ToU128(bf768{mant: [12]uint64{11: 1<<63 | 1}, exp: 0}); r0.lo != 1 {
		t.Errorf("roundBF768ToU128(exp=0 >0.5): %+v", r0)
	}
	if rNeg := roundBF768ToU128(bf768{exp: -1}); rNeg.lo != 0 {
		t.Errorf("roundBF768ToU128(exp=-1): %+v", rNeg)
	}
	if cmpLimbSlices([]uint64{1}, []uint64{1, 2}) >= 0 || cmpLimbSlices([]uint64{1, 2}, []uint64{1}) <= 0 {
		t.Error("cmpLimbSlices length ordering mismatch")
	}

	// Strict error rejections
	if _, sErr := FormatScientific61(1, []uint64{1}, true, 0); !errors.Is(sErr, ErrInvalidPrecision) {
		t.Errorf("precision 0: %v", sErr)
	}
	if _, sErr := FormatScientific61(1, []uint64{1}, true, 35); !errors.Is(sErr, ErrInvalidPrecision) {
		t.Errorf("precision 35: %v", sErr)
	}
	if _, sErr := FormatScientific61(MaxBitlen+1, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("bitlen overflow: %v", sErr)
	}
	if _, sErr := FormatScientific61(0, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("bitlen 0 with limbs: %v", sErr)
	}
	if _, sErr := FormatScientific61(64, []uint64{1}, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("top limb bitlen mismatch: %v", sErr)
	}
	if _, sErr := FormatScientific61(64, nil, true, 7); !errors.Is(sErr, ErrInvalidTopLimbs) {
		t.Errorf("empty top limbs: %v", sErr)
	}
}

func TestFormatAndAppendScientific(t *testing.T) {
	t.Parallel()

	for _, p := range []int{-1, 0, 1, 7, 17, 34, 99} {
		if d, s := FormatScientific(nil, p); d != 1 || s != "0" {
			t.Fatalf("zero nil (p=%d): got (%d, %q), want (1, \"0\")", p, d, s)
		}
		if d, s := FormatScientific([]uint64{0, 0}, p); d != 1 || s != "0" {
			t.Fatalf("zero limbs (p=%d): got (%d, %q), want (1, \"0\")", p, d, s)
		}
	}

	if d, s := FormatScientific([]uint64{55, 0, 0}, 0); d != 2 || s != "5.500000e+01" {
		t.Fatalf("p=0 clamp & trim: got (%d, %q)", d, s)
	}
	if _, s := FormatScientific([]uint64{55}, 50); len(s) != 34+1+4 {
		t.Fatalf("p=50 clamp: got %q (len=%d)", s, len(s))
	}

	// Pre-carry numDigits check: 99_999_999 at P=7 -> numDigits=8, sci="1.000000e+08"
	d, sci := FormatScientific([]uint64{99_999_999}, 7)
	if d != 8 || sci != "1.000000e+08" {
		t.Fatalf("FormatScientific(99_999_999, 7) = (%d, %q), want (8, \"1.000000e+08\")", d, sci)
	}

	// Exponents e+00..e+09 then e+10
	p10 := func(e int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(e), nil)
	}
	for e := int64(0); e <= 11; e++ {
		val := p10(e)
		gotD, gotS := FormatScientific(bigIntToLimbs(val), 2)
		wantD, wantS := oracleScientific(val, 2)
		if gotD != wantD || gotS != wantS {
			t.Fatalf("10^%d: got (%d, %q), want (%d, %q)", e, gotD, gotS, wantD, wantS)
		}
	}

	// Small, uint128, large, and Stage 2 exact fallback cases
	mulP10 := func(m, e int64) *big.Int {
		return new(big.Int).Mul(big.NewInt(m), p10(e))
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
		new(big.Int).SetUint64(12200160415121876738),
		new(big.Int).SetUint64(^uint64(0)),
		new(big.Int).Lsh(big.NewInt(1), 64),
		p10(19),
		new(big.Int).Sub(p10(19), big.NewInt(1)),
		p10(38),
		new(big.Int).Sub(p10(38), big.NewInt(1)),
		new(big.Int).Add(p10(38), big.NewInt(1)),
		u128Max,
		new(big.Int).Lsh(big.NewInt(1), 128),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 129), big.NewInt(1)),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 500), big.NewInt(1)),
		p10(40),
		new(big.Int).Sub(p10(40), big.NewInt(1)),
		new(big.Int).Add(p10(40), big.NewInt(1)),
		p10(200),
		new(big.Int).Sub(p10(200), big.NewInt(1)),
		new(big.Int).Add(p10(200), big.NewInt(1)),
		p10(600),
		new(big.Int).Sub(p10(600), big.NewInt(1)),
		new(big.Int).Add(p10(600), big.NewInt(1)),
		mulP10(12345665, 100),
		mulP10(12345675, 100),
		mulP10(99999995, 100),
		mulP10(12345665, 600),
		mulP10(12345675, 600),
		mulP10(99999995, 600),
		mulP10(95, 150),
		mulP10(25, 150),
		mulP10(35, 150),
		new(big.Int).Add(new(big.Int).Mul(p10(34), p10(80)), new(big.Int).Mul(big.NewInt(5), p10(79))),
	}

	for _, v := range values {
		limbs := bigIntToLimbs(v)
		for _, p := range []int{1, 2, 7, 17, 19, 34} {
			gotDigits, gotSci := FormatScientific(limbs, p)
			wantDigits, wantSci := oracleScientific(v, p)
			if gotDigits != wantDigits || gotSci != wantSci {
				t.Errorf("bitLen=%d p=%d: got (%d, %q), want (%d, %q)",
					v.BitLen(), p, gotDigits, gotSci, wantDigits, wantSci)
			}
		}
	}

	// Verify bitlen > MaxBitlen routes cleanly to Stage 2 appendSciExactBinary.
	var dst [64]byte
	out, digits := appendSciExactBinary(dst[:0], bigIntToLimbs(p10(200)), uint64(p10(200).BitLen()), 7)
	if digits != 201 || string(out) != "1.000000e+200" {
		t.Fatalf("appendSciExactBinary(10^200) = (%d, %q)", digits, string(out))
	}
}

func TestAppendScientific_ZeroAllocsStage1(t *testing.T) {
	var buf [64]byte
	small := []uint64{1234567890123456789}
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = AppendScientific(buf[:0], small, 7)
	}); allocs != 0 {
		t.Errorf("uint128 fast path allocs = %v, want 0", allocs)
	}

	large := bigIntToLimbs(new(big.Int).Lsh(big.NewInt(123456789), 1000))
	for _, p := range []int{7, 34} {
		if allocs := testing.AllocsPerRun(100, func() {
			_, _ = AppendScientific(buf[:0], large, p)
		}); allocs != 0 {
			t.Errorf("large Stage 1 fast path (P=%d) allocs = %v, want 0", p, allocs)
		}
	}

	huge := bigIntToLimbs(new(big.Int).Lsh(big.NewInt(987654321), 100_000))
	if allocs := testing.AllocsPerRun(100, func() {
		_, _ = AppendScientific(buf[:0], huge, 7)
	}); allocs != 0 {
		t.Errorf("huge Stage 1 fast path allocs = %v, want 0", allocs)
	}
}

func TestFormatScientific_FibonacciParity(t *testing.T) {
	t.Parallel()

	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := 0; n <= 1000; n++ {
		if n <= 120 || n == 200 || n == 500 || n == 1000 {
			limbs := bigIntToLimbs(a)
			for _, p := range []int{1, 7, 17, 34} {
				gotDigits, gotSci := FormatScientific(limbs, p)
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

func TestFormatScientific_ParityWithFormatScientific61(t *testing.T) {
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
		new(big.Int).SetUint64(12200160415121876738),
		p10(19),
		p10(38),
		u512Max,
		fastFibTest(100),
		fastFibTest(10_000),
		fastFibTest(1_000_000),
	}

	for _, v := range cases {
		limbs := bigIntToLimbs(v)
		bitlen := LimbsBitLen(limbs)
		nLimbs := LimbsCount(bitlen)
		_, topLimbs := ExtractBoundaryLimbs(limbs)
		exactIn := nLimbs <= BoundaryLimbWindow

		for _, p := range []int{1, 7, 17, 34} {
			_, gotSci := FormatScientific(limbs, p)
			wantSci, err := FormatScientific61(bitlen, topLimbs, exactIn, p)
			if err != nil {
				t.Fatalf("FormatScientific61(bitlen=%d, p=%d) unexpected err: %v", bitlen, p, err)
			}
			if gotSci != wantSci {
				t.Errorf("parity mismatch (bitlen=%d, p=%d): FormatScientific=%q != FormatScientific61=%q",
					bitlen, p, gotSci, wantSci)
			}
		}
	}
}

func TestFormatScientific_MultiBillionBitSynthetic(t *testing.T) {
	t.Parallel()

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

func BenchmarkFormatScientific(b *testing.B) {
	small := []uint64{12200160415121876738}
	med := bigIntToLimbs(new(big.Int).Lsh(big.NewInt(123456789), 100_000))
	large := bigIntToLimbs(new(big.Int).Lsh(big.NewInt(987654321), 10_000_000))

	cases := []struct {
		name  string
		limbs []uint64
		prec  int
	}{
		{"Uint128_P7", small, 7},
		{"100Kbits_P7", med, 7},
		{"10Mbits_P7", large, 7},
		{"10Mbits_P34", large, 34},
	}

	for _, tc := range cases {
		b.Run("AppendScientific/"+tc.name, func(b *testing.B) {
			var buf [64]byte
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				out, _ := AppendScientific(buf[:0], tc.limbs, tc.prec)
				if len(out) == 0 {
					b.Fatal("empty scientific output")
				}
			}
		})
		b.Run("FormatScientific/"+tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_, s := FormatScientific(tc.limbs, tc.prec)
				if s == "" {
					b.Fatal("empty scientific output")
				}
			}
		})
	}
}
