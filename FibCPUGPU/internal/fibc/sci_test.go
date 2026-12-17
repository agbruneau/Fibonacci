package fibc_test

import (
	"bytes"
	"errors"
	"math"
	"math/big"
	"math/bits"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
)

type binetNormFloat struct {
	m   *big.Float
	exp int64
}

func normalizeBinetFloat(f *big.Float, exp int64, prec uint) binetNormFloat {
	m := new(big.Float).SetPrec(prec)
	d := f.MantExp(m)
	return binetNormFloat{m: m, exp: exp + int64(d)}
}

func mulBinetFloat(a, b binetNormFloat, prec uint) binetNormFloat {
	prod := new(big.Float).SetPrec(prec).Mul(a.m, b.m)
	return normalizeBinetFloat(prod, a.exp+b.exp, prec)
}

// binetTopWindow computes the exact bitlen and top 8 limbs of F(n) for large n >= 200
// via 1024-bit Binet arithmetic (phi^n / sqrt(5)) with an int64 binary exponent.
func binetTopWindow(n uint64) (bitlen uint64, topLimbs []uint64) {
	const prec = 1024
	five := new(big.Float).SetPrec(prec).SetInt64(5)
	sqrt5 := new(big.Float).SetPrec(prec).Sqrt(five)
	phi := new(big.Float).SetPrec(prec).Add(new(big.Float).SetPrec(prec).SetInt64(1), sqrt5)
	phi.Quo(phi, new(big.Float).SetPrec(prec).SetInt64(2))

	base := normalizeBinetFloat(phi, 0, prec)
	res := normalizeBinetFloat(new(big.Float).SetPrec(prec).SetInt64(1), 0, prec)
	for e := n; e > 0; e >>= 1 {
		if e&1 == 1 {
			res = mulBinetFloat(res, base, prec)
		}
		if e > 1 {
			base = mulBinetFloat(base, base, prec)
		}
	}
	quot := new(big.Float).SetPrec(prec).Quo(res.m, sqrt5)
	fn := normalizeBinetFloat(quot, res.exp, prec)

	bitlen = uint64(fn.exp)
	totalLimbs := fibc.LimbsCount(bitlen)
	topBits := bitlen - 64*(totalLimbs-1)
	keep := min(totalLimbs, uint64(8))
	shiftBits := int((keep-1)*64 + topBits)
	scaled := new(big.Float).SetPrec(prec).SetMantExp(fn.m, shiftBits)
	topInt, _ := scaled.Int(nil)
	return bitlen, bigIntTopLimbs(topInt, 8)
}

func TestSciOracleParityFib0To500(t *testing.T) {
	t.Parallel()

	precisions := []int{1, 2, 7, 18, 19, 34}
	a, b := big.NewInt(0), big.NewInt(1)
	for n := range 501 {
		bl := uint64(a.BitLen())
		top := bigIntTopLimbs(a, 8)
		for _, p := range precisions {
			want := oracleSciFromBigInt(a, p)
			got, err := fibc.FormatScientificFromTopLimbs(bl, top, p)
			if err != nil {
				t.Fatalf("F(%d) P=%d unexpected err=%v", n, p, err)
			}
			if got != want {
				t.Fatalf("F(%d) P=%d got %q, want %q", n, p, got, want)
			}
		}
		a.Add(a, b)
		a, b = b, a
	}

	// Verify FormatSciFromSeeker exact parity across small, medium, and > 512-bit frames.
	seekerCases := []struct {
		n    int
		prec int
	}{
		{0, 7},
		{1, 1},
		{10, 1},
		{10, 2},
		{59, 1},
		{93, 7},
		{94, 7},
		{180, 1},
		{200, 18},
		{400, 34},
		{1200, 7},
		{1200, 34},
		{2500, 15},
	}
	for _, tc := range seekerCases {
		val := bigFibValue(tc.n)
		raw := mustEncodeFIBC(t, uint64(tc.n), val)
		hdr, got, err := fibc.FormatSciFromSeeker(bytes.NewReader(raw), tc.prec)
		if err != nil {
			t.Fatalf("FormatSciFromSeeker(F(%d), P=%d) err=%v", tc.n, tc.prec, err)
		}
		if hdr.N != uint64(tc.n) || hdr.Bitlen != uint64(val.BitLen()) {
			t.Fatalf("FormatSciFromSeeker(F(%d)) header=%+v", tc.n, hdr)
		}
		if want := oracleSciFromBigInt(val, tc.prec); got != want {
			t.Errorf("FormatSciFromSeeker(F(%d), P=%d) got %q, want %q", tc.n, tc.prec, got, want)
		}
	}
}

func TestSciHalfToEvenTiebreaks(t *testing.T) {
	t.Parallel()

	pow10 := func(k int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(k), nil)
	}
	cases := []struct {
		name string
		val  *big.Int
		prec int
		want string
	}{
		{"u128_even_25", big.NewInt(25), 1, "2e+01"},
		{"u128_odd_35", big.NewInt(35), 1, "4e+01"},
		{"u128_rollover_10p30_m1", new(big.Int).Sub(pow10(30), big.NewInt(1)), 7, "1.000000e+30"},
		{"u128_2p120", new(big.Int).Lsh(big.NewInt(1), 120), 1, "1e+36"},
		{"exact_even_2p5e41", new(big.Int).Mul(big.NewInt(25), pow10(40)), 1, "2e+41"},
		{"exact_odd_3p5e41", new(big.Int).Mul(big.NewInt(35), pow10(40)), 1, "4e+41"},
		{"exact_2p5e21_P2", new(big.Int).Mul(big.NewInt(25), pow10(20)), 2, "2.5e+21"},
		{"exact_2p5e21_P1", new(big.Int).Mul(big.NewInt(25), pow10(20)), 1, "2e+21"},
		{"exact_3p5e21_P1", new(big.Int).Mul(big.NewInt(35), pow10(20)), 1, "4e+21"},
		{"exact_rollover_10p40_m5e32", new(big.Int).Sub(pow10(40), new(big.Int).Mul(big.NewInt(5), pow10(32))), 7, "1.000000e+40"},
		{"exact_even_tie140", new(big.Int).Add(pow10(140), new(big.Int).Mul(big.NewInt(5), pow10(133))), 7, "1.000000e+140"},
		{"exact_odd_tie140", new(big.Int).Add(pow10(140), new(big.Int).Mul(big.NewInt(15), pow10(133))), 7, "1.000002e+140"},
		{"exact_rollover_tie150", new(big.Int).Sub(pow10(150), new(big.Int).Mul(big.NewInt(5), pow10(142))), 7, "1.000000e+150"},
		{"allOnes_300b", new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 300), big.NewInt(1)), 7, ""},
		{"pow2_256", new(big.Int).Lsh(big.NewInt(1), 256), 7, ""},
		{"pow2_128_plus10", new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(10)), 1, "3e+38"},
		{"rollover_10p180_m1", new(big.Int).Sub(pow10(180), big.NewInt(1)), 7, "1.000000e+180"},
	}

	for _, tc := range cases {
		oracle := oracleSciFromBigInt(tc.val, tc.prec)
		if tc.want != "" && oracle != tc.want {
			t.Fatalf("%s oracle sanity failed: oracle=%q want=%q", tc.name, oracle, tc.want)
		}
		got, err := fibc.FormatScientificFromTopLimbs(uint64(tc.val.BitLen()), bigIntTopLimbs(tc.val, 8), tc.prec)
		if err != nil {
			t.Fatalf("%s err=%v", tc.name, err)
		}
		if got != oracle {
			t.Errorf("%s got %q, want %q", tc.name, got, oracle)
		}
	}

	// All-MaxUint64 8-limb window at bitlen=576 (9 limbs, lowest limb = 0) exercises addWindowUpperBound full carry.
	allMax := make([]uint64, 8)
	for i := range allMax {
		allMax[i] = math.MaxUint64
	}
	allMaxBig := new(big.Int).Lsh(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 512), big.NewInt(1)), 64)
	wantAllMax := oracleSciFromBigInt(allMaxBig, 7)
	gotAllMax, err := fibc.FormatScientificFromTopLimbs(576, allMax, 7)
	if err != nil || gotAllMax != wantAllMax {
		t.Errorf("all-MaxUint64 576b got (%q, %v), want %q", gotAllMax, err, wantAllMax)
	}
}

func TestSciExactPowersOfTen(t *testing.T) {
	t.Parallel()

	exponents := []int64{0, 1, 6, 18, 19, 38, 39, 40, 154, 200}
	precisions := []int{1, 7, 18, 34}
	for _, exp := range exponents {
		p10 := new(big.Int).Exp(big.NewInt(10), big.NewInt(exp), nil)
		for _, delta := range []int64{-1, 0, 1} {
			if exp == 0 && delta < 0 {
				continue
			}
			v := new(big.Int).Add(p10, big.NewInt(delta))
			top := bigIntTopLimbs(v, 8)
			bl := uint64(v.BitLen())
			for _, prec := range precisions {
				want := oracleSciFromBigInt(v, prec)
				got, err := fibc.FormatScientificFromTopLimbs(bl, top, prec)
				if err != nil {
					t.Fatalf("10^%d%+d P=%d err=%v", exp, delta, prec, err)
				}
				if got != want {
					t.Errorf("10^%d%+d P=%d got %q, want %q", exp, delta, prec, got, want)
				}
			}
		}
	}
}

func TestSci512BitClampAndPartialWindows(t *testing.T) {
	t.Parallel()

	pow10 := func(k int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(k), nil)
	}

	// SZ8 3rd-tier 512b clamp: 8-limb window with bitlen == 600 (600 % 64 = 24 != 0) near half-ULP at P=34.
	// base = 3*10^180 + 5*10^146 has bitlen=600 (10 limbs); perturbation 2^200 is smaller than the
	// 128b (2^472) and 256b (2^344) window uncertainties, requiring the clamped 512b tier (2^128).
	base600 := new(big.Int).Add(
		new(big.Int).Mul(big.NewInt(3), pow10(180)),
		new(big.Int).Mul(big.NewInt(5), pow10(146)),
	)
	delta200 := new(big.Int).Lsh(big.NewInt(1), 200)
	for _, tc := range []struct {
		name string
		val  *big.Int
	}{
		{"bitlen600_above_half_ULP", new(big.Int).Add(base600, delta200)},
		{"bitlen600_below_half_ULP", new(big.Int).Sub(base600, delta200)},
	} {
		bl := uint64(tc.val.BitLen())
		if bl != 600 || bl%64 == 0 {
			t.Fatalf("%s expected bitlen=600 (mod 64 != 0), got %d", tc.name, bl)
		}
		top := bigIntTopLimbs(tc.val, 8)
		want := oracleSciFromBigInt(tc.val, 34)
		got, err := fibc.FormatScientificFromTopLimbs(bl, top, 34)
		if err != nil {
			t.Fatalf("%s failed (SZ8 clamp regression?): err=%v", tc.name, err)
		}
		if got != want {
			t.Errorf("%s got %q, want %q", tc.name, got, want)
		}
	}

	// bitlen == 640 (% 64 == 0) 256b and 512b tier fallthrough verified against exact oracle.
	fourE192 := new(big.Int).Mul(big.NewInt(4), pow10(192))
	half158 := new(big.Int).Mul(big.NewInt(5), pow10(158))
	tie256 := new(big.Int).Add(new(big.Int).Add(fourE192, half158), new(big.Int).Lsh(big.NewInt(1), 450))
	tie512 := new(big.Int).Add(new(big.Int).Add(fourE192, half158), new(big.Int).Lsh(big.NewInt(1), 300))
	for _, cand := range []*big.Int{tie256, tie512} {
		want := oracleSciFromBigInt(cand, 34)
		got, err := fibc.FormatScientificFromTopLimbs(uint64(cand.BitLen()), bigIntTopLimbs(cand, 8), 34)
		if err != nil || got != want {
			t.Errorf("bitlen=%d P=34 got (%q, %v), want %q", cand.BitLen(), got, err, want)
		}
	}

	// Partial windows (len=2, 3, 4) on F(1200) at P=7 succeed with exact oracle match.
	f1200 := bigFibValue(1200)
	want1200 := oracleSciFromBigInt(f1200, 7)
	for _, winLen := range []int{2, 3, 4} {
		got, err := fibc.FormatScientificFromTopLimbs(uint64(f1200.BitLen()), bigIntTopLimbs(f1200, winLen), 7)
		if err != nil || got != want1200 {
			t.Errorf("partial window len=%d on F(1200) got (%q, %v), want %q", winLen, got, err, want1200)
		}
	}

	// True ambiguity: len=1 limb window at P=34 cannot determine 34 digits -> ErrInvalidFormat.
	if _, err := fibc.FormatScientificFromTopLimbs(uint64(f1200.BitLen()), bigIntTopLimbs(f1200, 1), 34); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("1-limb window at P=34 got err=%v, want ErrInvalidFormat", err)
	}

	// Genuine 8-limb ambiguity through FormatSciFromSeeker: exact half-ULP 4*10^192 + 5*10^158 (640 bits,
	// bottom 128 bits are zero so the 512-bit top window straddles the exact half-ULP boundary).
	exactAmbig := new(big.Int).Add(fourE192, half158)
	ambigFrame := mustEncodeFIBC(t, 9999, exactAmbig)
	if _, _, err := fibc.FormatSciFromSeeker(bytes.NewReader(ambigFrame), 34); !errors.Is(err, fibc.ErrInvalidFormat) {
		t.Errorf("FormatSciFromSeeker exact 640b half-ULP got err=%v, want ErrInvalidFormat", err)
	}
}

func TestSciRolloverAndBoundaries(t *testing.T) {
	t.Parallel()

	pow10 := func(k int64) *big.Int {
		return new(big.Int).Exp(big.NewInt(10), big.NewInt(k), nil)
	}

	// Rollover inside resolveNormalSciInterval: 10^200 - 10^192 at P=7 (xHi < 10^200, cand == 10^7 -> 1.000000e+200).
	normRoll := new(big.Int).Sub(pow10(200), pow10(192))
	wantNormRoll := oracleSciFromBigInt(normRoll, 7)
	gotNormRoll, err := fibc.FormatScientificFromTopLimbs(uint64(normRoll.BitLen()), bigIntTopLimbs(normRoll, 8), 7)
	if err != nil || gotNormRoll != wantNormRoll || gotNormRoll != "1.000000e+200" {
		t.Errorf("resolveNormalSciInterval rollover got (%q, %v), want 1.000000e+200", gotNormRoll, err)
	}

	// Ambiguity inside resolveRolloverSciInterval: 1-limb window on 10^200 - 1 at P=10
	// has xLo < 10^200 - 0.5*10^190 and xHi > 10^200, so rollover cannot be proven.
	ambigRoll := new(big.Int).Sub(pow10(200), big.NewInt(1))
	if _, rErr := fibc.FormatScientificFromTopLimbs(uint64(ambigRoll.BitLen()), bigIntTopLimbs(ambigRoll, 1), 10); !errors.Is(rErr, fibc.ErrInvalidFormat) {
		t.Errorf("resolveRolloverSciInterval ambiguity got %v, want ErrInvalidFormat", rErr)
	}

	// Exponent ceiling e+1 >= 1<<40 (direct entry and after e++ increment).
	if _, cErr := fibc.FormatScientificFromTopLimbs(uint64(1)<<42, []uint64{1 << 63}, 7); !errors.Is(cErr, fibc.ErrInvalidFormat) {
		t.Errorf("exponent ceiling direct entry got %v, want ErrInvalidFormat", cErr)
	}
	// Construct bitlen where initial e = floor((bitlen-1)*log10(2)) = (1<<40)-2 and value >= 10^((1<<40)-1)
	// so trySciWindow triggers e++ -> e+1 == 1<<40.
	const log10TwoFrac64 uint64 = 0x4d104d427de7fbcc
	const targetBitlen uint64 = 3652498566962
	initE, _ := bits.Mul64(targetBitlen-1, log10TwoFrac64)
	if initE != (uint64(1)<<40)-2 {
		t.Fatalf("unexpected initE=%d, want %d", initE, (uint64(1)<<40)-2)
	}
	topBits := targetBitlen - 64*(fibc.LimbsCount(targetBitlen)-1)
	ceilTop := []uint64{math.MaxUint64, math.MaxUint64, math.MaxUint64, (uint64(1) << topBits) - 1}
	if _, cErr := fibc.FormatScientificFromTopLimbs(targetBitlen, ceilTop, 7); !errors.Is(cErr, fibc.ErrInvalidFormat) {
		t.Errorf("exponent ceiling post-e++ got %v, want ErrInvalidFormat", cErr)
	}

	// formatSciU128 e == P-1 cases.
	for _, tc := range []struct {
		val  uint64
		prec int
		want string
	}{
		{1, 1, "1e+00"},
		{55, 2, "5.5e+01"},
		{1_234_567, 7, "1.234567e+06"},
		{1_000_000_000_000_000_000, 19, "1.000000000000000000e+18"},
	} {
		v := new(big.Int).SetUint64(tc.val)
		got, uErr := fibc.FormatScientificFromTopLimbs(uint64(v.BitLen()), []uint64{tc.val}, tc.prec)
		if uErr != nil || got != tc.want {
			t.Errorf("formatSciU128(%d, P=%d) got (%q, %v), want %q", tc.val, tc.prec, got, uErr, tc.want)
		}
	}

	// bitlen == 0 with empty vs non-empty topLimbs, and invalid arguments.
	if s0, e0 := fibc.FormatScientificFromTopLimbs(0, nil, 7); e0 != nil || s0 != "0" {
		t.Errorf("bitlen=0 nil topLimbs got (%q, %v), want (\"0\", nil)", s0, e0)
	}
	if _, e0 := fibc.FormatScientificFromTopLimbs(0, []uint64{0}, 7); !errors.Is(e0, fibc.ErrInvalidFormat) {
		t.Errorf("bitlen=0 non-empty topLimbs([0]) got %v, want ErrInvalidFormat", e0)
	}
	if _, e0 := fibc.FormatScientificFromTopLimbs(0, []uint64{123}, 7); !errors.Is(e0, fibc.ErrInvalidFormat) {
		t.Errorf("bitlen=0 non-empty topLimbs([123]) got %v, want ErrInvalidFormat", e0)
	}
	if _, e := fibc.FormatScientificFromTopLimbs(1, nil, 7); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("empty window got %v", e)
	}
	if _, e := fibc.FormatScientificFromTopLimbs(64, []uint64{1, 2}, 7); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("oversized window got %v", e)
	}
	if _, e := fibc.FormatScientificFromTopLimbs(1, []uint64{2}, 7); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("bad top limb bitlen got %v", e)
	}
	for _, badP := range []int{-1, 0, 35} {
		if _, e := fibc.FormatScientificFromTopLimbs(1, []uint64{1}, badP); !errors.Is(e, fibc.ErrInvalidPrecision) {
			t.Errorf("precision=%d got %v, want ErrInvalidPrecision", badP, e)
		}
		if _, _, e := fibc.FormatSciFromSeeker(bytes.NewReader(nil), badP); !errors.Is(e, fibc.ErrInvalidPrecision) {
			t.Errorf("FormatSciFromSeeker precision=%d got %v, want ErrInvalidPrecision", badP, e)
		}
	}
	if _, _, e := fibc.FormatSciFromSeeker(nil, 7); !errors.Is(e, fibc.ErrInvalidFormat) {
		t.Errorf("FormatSciFromSeeker nil seeker got %v, want ErrInvalidFormat", e)
	}

	// Self-verify binetTopWindow on F(500), then test decimal rollover n=86,974,243,384 and F(1B).
	f500 := bigFibValue(500)
	b500BL, b500Top := binetTopWindow(500)
	if b500BL != uint64(f500.BitLen()) {
		t.Fatalf("binetTopWindow(500) bitlen=%d, want %d", b500BL, f500.BitLen())
	}
	want500Top := bigIntTopLimbs(f500, 8)
	for i := range want500Top {
		if b500Top[i] != want500Top[i] {
			t.Fatalf("binetTopWindow(500) limb[%d]=%#x, want %#x", i, b500Top[i], want500Top[i])
		}
	}

	// Decimal rollover n = 86,974,243,384.
	rollBL, rollTop := binetTopWindow(86_974_243_384)
	for _, tc := range []struct {
		prec int
		want string
	}{
		{1, "1e+18176541887"},
		{7, "1.000000e+18176541887"},
		{34, "9.999999758339114977475375138857117e+18176541886"},
	} {
		got, pErr := fibc.FormatScientificFromTopLimbs(rollBL, rollTop, tc.prec)
		if pErr != nil || got != tc.want {
			t.Errorf("decimal rollover n=86974243384 P=%d got (%q, %v), want %q", tc.prec, got, pErr, tc.want)
		}
	}

	// Exact F(1,000,000,000) and F(100,000,000,000) top limbs via 1024-bit Binet.
	f1BBL, f1BTop := binetTopWindow(1_000_000_000)
	if f1BBL != 694_241_913 {
		t.Fatalf("F(1B) bitlen=%d, want 694241913", f1BBL)
	}
	if s1B7, err1B := fibc.FormatScientificFromTopLimbs(f1BBL, f1BTop, 7); err1B != nil || s1B7 != "7.952318e+208987639" {
		t.Errorf("F(1B) P=7 got (%q, %v), want 7.952318e+208987639", s1B7, err1B)
	}
	if s1B34, err1B := fibc.FormatScientificFromTopLimbs(f1BBL, f1BTop, 34); err1B != nil || s1B34 != "7.952317874554683467829385196197148e+208987639" {
		t.Errorf("F(1B) P=34 got (%q, %v)", s1B34, err1B)
	}
	f100BBL, f100BTop := binetTopWindow(100_000_000_000)
	if f100BBL != 69_424_191_362 {
		t.Fatalf("F(100B) bitlen=%d, want 69424191362", f100BBL)
	}
	if s100B7, err100B := fibc.FormatScientificFromTopLimbs(f100BBL, f100BTop, 7); err100B != nil || s100B7 != "4.450291e+20898764024" {
		t.Errorf("F(100B) P=7 got (%q, %v), want 4.450291e+20898764024", s100B7, err100B)
	}
}
