package fibc

import (
	"errors"
	"math/big"
	"math/bits"
	"strconv"
	"strings"
	"testing"
)

func TestSci61TableEnclosures(t *testing.T) {
	// 1. Direct exact big.Int check for j = 0..14 (10^(2^j) up to 10^16384):
	//    invPow10Lo[j] * 10^(2^j) < 1 < invPow10Hi[j] * 10^(2^j).
	pow10 := big.NewInt(10)
	for j := range 15 {
		lo := invPow10Lo[j]
		hi := invPow10Hi[j]
		checkExactBracket(t, j, lo, hi, pow10)
		pow10 = new(big.Int).Mul(pow10, pow10)
	}

	// 2. Full 2048-bit exact integer interval squaring verification for all j = 0..60:
	//    proves invPow10Lo[j] <= L_2048[j] < 10^(-2^j) < U_2048[j] <= invPow10Hi[j]
	//    and hi - lo <= 2 ULP on 768 bits.
	const refPrec = 2048
	scaleExp := int64(-(refPrec + 3))
	num := new(big.Int).Lsh(big.NewInt(1), uint(refPrec+3))
	ten := big.NewInt(10)
	one := big.NewInt(1)
	refLo, rem := new(big.Int).QuoRem(num, ten, new(big.Int))
	refHi := new(big.Int).Set(refLo)
	if rem.Sign() != 0 {
		refHi.Add(refHi, one)
	}

	for j := range Sci61Levels {
		lo := invPow10Lo[j]
		hi := invPow10Hi[j]

		// Normalized MSB check.
		if lo.mant[11]>>63 != 1 || hi.mant[11]>>63 != 1 {
			t.Fatalf("level %d: unnormalized mantissa", j)
		}

		// Compare lo <= refLo and refHi <= hi at exact integer scale.
		loBig := bf768ToExactMant(lo)
		hiBig := bf768ToExactMant(hi)
		if cmpScaled(loBig, lo.exp-768, refLo, scaleExp) > 0 {
			t.Fatalf("level %d: invPow10Lo exceeds lower reference bound", j)
		}
		if cmpScaled(hiBig, hi.exp-768, refHi, scaleExp) < 0 {
			t.Fatalf("level %d: invPow10Hi below upper reference bound", j)
		}

		// Check width <= 2 ULP on 768 bits.
		if lo.exp != hi.exp {
			t.Fatalf("level %d: unexpected exponent delta lo=%d hi=%d", j, lo.exp, hi.exp)
		}
		diff := new(big.Int).Sub(hiBig, loBig)
		if diff.Sign() <= 0 || diff.Cmp(big.NewInt(2)) > 0 {
			t.Fatalf("level %d: ULP width %s not in [1, 2]", j, diff.String())
		}

		// Also verify 768-bit squaring monotonicity against next level.
		if j+1 < Sci61Levels {
			sqLo := mulBF768Lo(lo, lo)
			sqHi := mulBF768Hi(hi, hi)
			if cmpBF768(sqLo, invPow10Lo[j+1]) > 0 {
				t.Fatalf("level %d: mulBF768Lo(lo, lo) > invPow10Lo[j+1]", j)
			}
			if cmpBF768(sqHi, invPow10Hi[j+1]) < 0 {
				t.Fatalf("level %d: mulBF768Hi(hi, hi) < invPow10Hi[j+1]", j)
			}

			loSq := new(big.Int).Mul(refLo, refLo)
			hiSq := new(big.Int).Mul(refHi, refHi)
			sqScale := scaleExp * 2
			shift := uint(loSq.BitLen() - refPrec)
			refLo = new(big.Int).Rsh(loSq, shift)
			refHi = new(big.Int).Rsh(hiSq, shift)
			if new(big.Int).Lsh(refHi, shift).Cmp(hiSq) != 0 {
				refHi.Add(refHi, one)
			}
			scaleExp = sqScale + int64(shift)
		}
	}
}

func checkExactBracket(t *testing.T, j int, lo, hi bf768, pow10 *big.Int) {
	t.Helper()
	// lo = loMant * 2^(lo.exp - 768) < 1/pow10 <=> loMant * pow10 < 2^(768 - lo.exp)
	shiftLo := uint(768 - lo.exp)
	lhsLo := new(big.Int).Mul(bf768ToExactMant(lo), pow10)
	rhsLo := new(big.Int).Lsh(big.NewInt(1), shiftLo)
	if lhsLo.Cmp(rhsLo) >= 0 {
		t.Fatalf("level %d: invPow10Lo >= 10^(-2^%d)", j, j)
	}
	shiftHi := uint(768 - hi.exp)
	lhsHi := new(big.Int).Mul(bf768ToExactMant(hi), pow10)
	rhsHi := new(big.Int).Lsh(big.NewInt(1), shiftHi)
	if lhsHi.Cmp(rhsHi) <= 0 {
		t.Fatalf("level %d: invPow10Hi <= 10^(-2^%d)", j, j)
	}
}

func bf768ToExactMant(x bf768) *big.Int {
	be := make([]byte, 12*8)
	for i := range 12 {
		w := x.mant[11-i]
		for b := range 8 {
			be[i*8+b] = byte(w >> uint(56-8*b))
		}
	}
	return new(big.Int).SetBytes(be)
}

func cmpScaled(a *big.Int, expA int64, b *big.Int, expB int64) int {
	if expA == expB {
		return a.Cmp(b)
	}
	if expA > expB {
		return new(big.Int).Lsh(a, uint(expA-expB)).Cmp(b)
	}
	return a.Cmp(new(big.Int).Lsh(b, uint(expB-expA)))
}

func TestFormatScientific61GoldenAndEdgeCases(t *testing.T) {
	cases := []struct {
		name      string
		val       *big.Int
		precision int
		want      string
	}{
		{"F(0)", big.NewInt(0), 7, "0"},
		{"F(1)", big.NewInt(1), 7, "1.000000e+00"},
		{"F(1)_P1", big.NewInt(1), 1, "1e+00"},
		{"10_P1", big.NewInt(10), 1, "1e+01"},
		{"10_P7", big.NewInt(10), 7, "1.000000e+01"},
		{"100_P7", big.NewInt(100), 7, "1.000000e+02"},
		{"F(10)", big.NewInt(55), 7, "5.500000e+01"},
		{"55_P1_tie_odd", big.NewInt(55), 1, "6e+01"},
		{"50_P1", big.NewInt(50), 1, "5e+01"},
		{"45_P1_tie_even", big.NewInt(45), 1, "4e+01"},
		{"95_P1_carry", big.NewInt(95), 1, "1e+02"},
		{"125_P2_even", big.NewInt(125), 2, "1.2e+02"},
		{"135_P2_odd", big.NewInt(135), 2, "1.4e+02"},
		{"carry_99999995_P7", big.NewInt(99999995), 7, "1.000000e+08"},
		{"even_99999985_P7", big.NewInt(99999985), 7, "9.999998e+07"},
		{"F(93)_P7", new(big.Int).SetUint64(12200160415121876738), 7, "1.220016e+19"},
		{"F(93)_P34", new(big.Int).SetUint64(12200160415121876738), 34, "1.220016041512187673800000000000000e+19"},
		{"F(94)_P7", mustParseBig(t, "19740274219868223167"), 7, "1.974027e+19"},
		{"F(1M)_P7", fibBigTest(1_000_000), 7, "1.953282e+208987"},
	}

	for _, tc := range cases {
		bitlen := uint64(tc.val.BitLen())
		limbs := bigToLimbsTest(tc.val)
		got, err := FormatScientificFromLimbs(bitlen, limbs, tc.precision)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", tc.name, err)
		}
		if got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}

	// Exact vs truncated tie behavior on 125 * 10^64 (bitlen 220, 4 limbs with limb[0] == 0).
	pow10_64 := new(big.Int).Exp(big.NewInt(10), big.NewInt(64), nil)
	tieVal := new(big.Int).Mul(big.NewInt(125), pow10_64)
	tieLimbs := bigToLimbsTest(tieVal)
	tieBitlen := uint64(tieVal.BitLen())
	top3 := tieLimbs[1:] // skipped 1 low zero limb
	gotExact, err := FormatScientific61(tieBitlen, top3, true, 2)
	if err != nil || gotExact != "1.2e+66" {
		t.Fatalf("exact tie: got (%q, %v), want (1.2e+66, nil)", gotExact, err)
	}
	gotTrunc, err := FormatScientific61(tieBitlen, top3, false, 2)
	if err != nil || gotTrunc != "1.3e+66" {
		t.Fatalf("truncated tie: got (%q, %v), want (1.3e+66, nil)", gotTrunc, err)
	}

	// Large scale up to MaxBitlen = 2^61 (10^6.94e17) without panic or overflow.
	maxTop := []uint64{
		0x1111111111111111, 0x2222222222222222, 0x3333333333333333, 0x4444444444444444,
		0x5555555555555555, 0x6666666666666666, 0x7777777777777777, 1 << 63,
	}
	gotMax, err := FormatScientific61(MaxBitlen, maxTop, false, 7)
	if err != nil {
		t.Fatalf("MaxBitlen format error: %v", err)
	}
	if !strings.HasPrefix(gotMax, "1.") && !strings.HasPrefix(gotMax, "9.") && !strings.Contains(gotMax, "e+69412791106541964") {
		t.Fatalf("MaxBitlen unexpected result: %q", gotMax)
	}

	// Also test MaxBitlen with all-1s top limbs (triggers carry-out near 2^(2^61)).
	allOnes := []uint64{
		^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0),
		^uint64(0), ^uint64(0), ^uint64(0), ^uint64(0),
	}
	if _, allOnesErr := FormatScientific61(MaxBitlen, allOnes, false, 34); allOnesErr != nil {
		t.Fatalf("MaxBitlen all-ones P=34 error: %v", allOnesErr)
	}

	// Fuzz regression: bitlen=70, topLimbs=[54], exactIn=false straddles 10^21 ([9.96e20, 1.0145e21]).
	// At P=2 every integer in the interval rounds to 1.0e+21; at P=3 the interval spans 9.96e+20..1.01e+21.
	gotStraddleP2, straddleErr := FormatScientific61(70, []uint64{54}, false, 2)
	if straddleErr != nil || gotStraddleP2 != "1.0e+21" {
		t.Fatalf("decade straddle P=2: got (%q, %v), want (1.0e+21, nil)", gotStraddleP2, straddleErr)
	}
	if _, straddleP3Err := FormatScientific61(70, []uint64{54}, false, 3); !errors.Is(straddleP3Err, ErrInvalidTopLimbs) {
		t.Fatalf("decade straddle P=3: want ErrInvalidTopLimbs, got %v", straddleP3Err)
	}

	// Straddling rounding midpoint regressions (cross-checked with C++ test_sci61_guards_and_decade_boundary):
	// 1. bitlen=70, topLimbs=[46], exactIn=false: [46*2^64, 47*2^64-1] = [8.4855e20, 8.6699e20] straddles 8.5e20 at P=1.
	if _, err := FormatScientific61(70, []uint64{46}, false, 1); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("straddle 8.5e20 P=1: want ErrInvalidTopLimbs, got %v", err)
	}
	// 2. M = 125 * 10^40 (140 bits, not divisible by 2^64): top 2 limbs straddle 1.25e42 at P=2.
	pow10_40 := new(big.Int).Exp(big.NewInt(10), big.NewInt(40), nil)
	mid40 := new(big.Int).Mul(big.NewInt(125), pow10_40)
	mid40Limbs := bigToLimbsTest(mid40)
	if len(mid40Limbs) != 3 || mid40Limbs[0] == 0 {
		t.Fatalf("unexpected 125*10^40 limb layout: %v", mid40Limbs)
	}
	if _, err := FormatScientific61(uint64(mid40.BitLen()), mid40Limbs[1:], false, 2); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("straddle 1.25e42 P=2: want ErrInvalidTopLimbs, got %v", err)
	}
	// Exact 125*10^40 (all 3 limbs, exactIn=true) resolves exact midpoint tie-to-even -> 1.2e+42.
	if got, err := FormatScientific61(uint64(mid40.BitLen()), mid40Limbs, true, 2); err != nil || got != "1.2e+42" {
		t.Fatalf("exact 125*10^40 P=2: got (%q, %v), want (1.2e+42, nil)", got, err)
	}
	// Exact 125*10^40 + 1 -> 1.3e+42; 125*10^40 - 1 -> 1.2e+42.
	mid40Plus1 := new(big.Int).Add(mid40, big.NewInt(1))
	if got, err := FormatScientificFromLimbs(uint64(mid40Plus1.BitLen()), bigToLimbsTest(mid40Plus1), 2); err != nil || got != "1.3e+42" {
		t.Fatalf("exact 125*10^40+1 P=2: got (%q, %v), want (1.3e+42, nil)", got, err)
	}
	mid40Minus1 := new(big.Int).Sub(mid40, big.NewInt(1))
	if got, err := FormatScientificFromLimbs(uint64(mid40Minus1.BitLen()), bigToLimbsTest(mid40Minus1), 2); err != nil || got != "1.2e+42" {
		t.Fatalf("exact 125*10^40-1 P=2: got (%q, %v), want (1.2e+42, nil)", got, err)
	}
	// 3. Large scale shift10 > 512: bitlen=2000 (32 limbs, 31 skipped), top=[48518] straddles 8.5e601 at P=1.
	if _, err := FormatScientific61(2000, []uint64{48518}, false, 1); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("large-scale straddle 8.5e601 P=1: want ErrInvalidTopLimbs, got %v", err)
	}
	// 4. Upper bound strictly below midpoint: top3 with limb[0] decremented by 1 => X_hi_max = 125*10^64 - 1 < M.
	top3Below := []uint64{top3[0] - 1, top3[1], top3[2]}
	if got, err := FormatScientific61(tieBitlen, top3Below, false, 2); err != nil || got != "1.2e+66" {
		t.Fatalf("truncated strictly below midpoint: got (%q, %v), want (1.2e+66, nil)", got, err)
	}
	// 5. Odd exact midpoint 135 * 10^64: exactIn=true -> 1.4e+66 (tie-to-even), exactIn=false -> 1.4e+66.
	oddTieVal := new(big.Int).Mul(big.NewInt(135), pow10_64)
	oddTieLimbs := bigToLimbsTest(oddTieVal)
	if got, err := FormatScientific61(uint64(oddTieVal.BitLen()), oddTieLimbs[1:], true, 2); err != nil || got != "1.4e+66" {
		t.Fatalf("odd exact tie: got (%q, %v), want (1.4e+66, nil)", got, err)
	}
	if got, err := FormatScientific61(uint64(oddTieVal.BitLen()), oddTieLimbs[1:], false, 2); err != nil || got != "1.4e+66" {
		t.Fatalf("odd truncated tie: got (%q, %v), want (1.4e+66, nil)", got, err)
	}

	// Rejections.
	if _, err := FormatScientific61(1, []uint64{1}, true, 0); !errors.Is(err, ErrInvalidPrecision) {
		t.Fatalf("precision 0: want ErrInvalidPrecision, got %v", err)
	}
	if _, err := FormatScientific61(1, []uint64{1}, true, 35); !errors.Is(err, ErrInvalidPrecision) {
		t.Fatalf("precision 35: want ErrInvalidPrecision, got %v", err)
	}
	if _, err := FormatScientific61(MaxBitlen+1, maxTop, false, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("bitlen > MaxBitlen: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientific61(0, []uint64{1}, true, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("bitlen 0 non-empty topLimbs: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientific61(6, nil, true, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("bitlen > 0 empty topLimbs: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientific61(6, []uint64{55, 1}, true, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("topLimbs > totalLimbs: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientific61(6, []uint64{1 << 6}, true, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("MSB mismatch: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientific61(1000, []uint64{1 << 39}, false, 34); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("1 limb for P=34 at bitlen 1000: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientificFromLimbs(6, []uint64{55, 1}, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("FormatScientificFromLimbs wrong len: want ErrInvalidTopLimbs, got %v", err)
	}
	if _, err := FormatScientificFromLimbs(MaxBitlen+1, []uint64{1}, 7); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("FormatScientificFromLimbs bitlen > MaxBitlen: want ErrInvalidTopLimbs, got %v", err)
	}
}

func TestSci61ExactMidpointResolution(t *testing.T) {
	// Direct unit verification of exact midpoint comparator and interval resolver branches.
	rLo := u128{lo: 12}
	rHi := u128{lo: 13}

	// 124 < 125 < 126 at shift10 = 1, m = 12 (midpoint 12.5 * 10 = 125).
	if cmp := compareExactMidpoint([]uint64{124}, 0, rLo, 1, false); cmp >= 0 {
		t.Fatalf("124 vs 125: got %d, want < 0", cmp)
	}
	if cmp := compareExactMidpoint([]uint64{125}, 0, rLo, 1, false); cmp != 0 {
		t.Fatalf("125 vs 125: got %d, want 0", cmp)
	}
	if cmp := compareExactMidpoint([]uint64{126}, 0, rLo, 1, false); cmp <= 0 {
		t.Fatalf("126 vs 125: got %d, want > 0", cmp)
	}

	// ExactIn=true resolves strictly below, strictly above, and exact even/odd midpoints.
	if got, err := resolveExactMidpointInterval(rLo, rHi, []uint64{124}, 0, 1, true, 2); err != nil || got != rLo {
		t.Fatalf("exact < midpoint: got (%v, %v), want (%v, nil)", got, err, rLo)
	}
	if got, err := resolveExactMidpointInterval(rLo, rHi, []uint64{126}, 0, 1, true, 2); err != nil || got != rHi {
		t.Fatalf("exact > midpoint: got (%v, %v), want (%v, nil)", got, err, rHi)
	}
	if got, err := resolveExactMidpointInterval(rLo, rHi, []uint64{125}, 0, 1, true, 2); err != nil || got != rLo {
		t.Fatalf("exact == even midpoint: got (%v, %v), want (%v, nil)", got, err, rLo)
	}
	if got, err := resolveExactMidpointInterval(u128{lo: 13}, u128{lo: 14}, []uint64{135}, 0, 1, true, 2); err != nil || got != (u128{lo: 14}) {
		t.Fatalf("exact == odd midpoint: got (%v, %v), want (14, nil)", got, err)
	}

	// ExactIn=false with skipped==0 and cmpLo < 0 must fail-closed.
	if _, err := resolveExactMidpointInterval(rLo, rHi, []uint64{124}, 0, 1, false, 2); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("exactIn=false skipped=0 cmpLo<0: want ErrInvalidTopLimbs, got %v", err)
	}
	// Stack bound guard.
	if _, err := resolveExactMidpointInterval(rLo, rHi, []uint64{1}, exactMidpointStackWords, 1, true, 2); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("stack bound exceeded: want ErrInvalidTopLimbs, got %v", err)
	}

	// cmpBF768ToHalfInt on large-scale shift10 > maxExactMidpointShift10 when scaledLo == m + 0.5 exactly.
	half12 := bf768FromU128(u128{lo: 25})
	half12.exp--
	if c := cmpBF768ToHalfInt(half12, rLo); c != 0 {
		t.Fatalf("cmpBF768ToHalfInt(12.5, 12) = %d, want 0", c)
	}
	above12 := addBitBF768(half12, 0)
	if got, err := resolveRoundedMantissa(half12, above12, []uint64{1}, 100, maxExactMidpointShift10+10, false, 2); err != nil || got != rHi {
		t.Fatalf("large-scale scaledLo==m+0.5 !exactIn: got (%v, %v), want (%v, nil)", got, err, rHi)
	}
	if _, err := resolveRoundedMantissa(half12, above12, []uint64{1}, 100, maxExactMidpointShift10+10, true, 2); !errors.Is(err, ErrInvalidTopLimbs) {
		t.Fatalf("large-scale exactIn ambiguous: want ErrInvalidTopLimbs, got %v", err)
	}
}

func TestFormatScientific61ParityWithBigInt(t *testing.T) {
	precisions := []int{1, 2, 7, 15, 34}
	var state uint64 = 0x243f6a8885a308d3
	nextU64 := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}

	// Test 200 deterministic pseudo-random integers spanning 1..4096 bits.
	for i := range 200 {
		bitlen := uint64(1 + (i*21+int(nextU64()%19))%4096)
		nLimbs := LimbsCount(bitlen)
		limbs := make([]uint64, nLimbs)
		for j := range limbs {
			limbs[j] = nextU64()
		}
		topBits := bitlen - 64*(nLimbs-1)
		if topBits < 64 {
			limbs[nLimbs-1] &= (uint64(1) << topBits) - 1
		}
		limbs[nLimbs-1] |= uint64(1) << (topBits - 1)

		bigVal := limbsToBigTest(limbs)
		for _, p := range precisions {
			got, err := FormatScientificFromLimbs(bitlen, limbs, p)
			if err != nil {
				t.Fatalf("case %d bitlen=%d P=%d error: %v", i, bitlen, p, err)
			}
			want := formatBigIntSciRef(bigVal, p)
			if got != want {
				t.Fatalf("case %d bitlen=%d P=%d: got %q, want %q", i, bitlen, p, got, want)
			}
		}
	}

	// Also test exact decade boundaries 10^k - 1, 10^k, 10^k + 1 for k in [0..200].
	one := big.NewInt(1)
	ten := big.NewInt(10)
	cur := big.NewInt(1)
	for k := range 201 {
		cands := []*big.Int{cur}
		if k > 0 {
			cands = append(cands, new(big.Int).Sub(cur, one), new(big.Int).Add(cur, one))
		}
		for _, v := range cands {
			limbs := bigToLimbsTest(v)
			bl := uint64(v.BitLen())
			for _, p := range []int{1, 7, 34} {
				got, err := FormatScientificFromLimbs(bl, limbs, p)
				if err != nil {
					t.Fatalf("10^%d boundary P=%d err: %v", k, p, err)
				}
				want := formatBigIntSciRef(v, p)
				if got != want {
					t.Fatalf("10^%d boundary P=%d: got %q, want %q", k, p, got, want)
				}
			}
		}
		cur = new(big.Int).Mul(cur, ten)
	}
}

func formatBigIntSciRef(v *big.Int, precision int) string {
	if v.Sign() == 0 {
		return "0"
	}
	s := v.String()
	exp := len(s) - 1

	var digits []byte
	if len(s) <= precision {
		digits = make([]byte, precision)
		copy(digits, s)
		for i := len(s); i < precision; i++ {
			digits[i] = '0'
		}
	} else {
		digits = []byte(s[:precision])
		nextDigit := s[precision]
		roundUp := false
		if nextDigit > '5' {
			roundUp = true
		} else if nextDigit == '5' {
			hasNonZero := false
			for i := precision + 1; i < len(s); i++ {
				if s[i] != '0' {
					hasNonZero = true
					break
				}
			}
			if hasNonZero || ((digits[precision-1]-'0')&1) == 1 {
				roundUp = true
			}
		}
		if roundUp {
			carry := true
			for i := precision - 1; i >= 0 && carry; i-- {
				if digits[i] == '9' {
					digits[i] = '0'
				} else {
					digits[i]++
					carry = false
				}
			}
			if carry {
				exp++
				digits[0] = '1'
				for i := 1; i < precision; i++ {
					digits[i] = '0'
				}
			}
		}
	}

	var b strings.Builder
	b.WriteByte(digits[0])
	if precision > 1 {
		b.WriteByte('.')
		b.Write(digits[1:])
	}
	b.WriteString("e+")
	if exp < 10 {
		b.WriteByte('0')
	}
	b.WriteString(strconv.Itoa(exp))
	return b.String()
}

func mustParseBig(t *testing.T, s string) *big.Int {
	t.Helper()
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		t.Fatalf("failed to parse big.Int %q", s)
	}
	return v
}

func fibBigTest(n uint64) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	c := new(big.Int)
	d := new(big.Int)
	t1 := new(big.Int)
	t2 := new(big.Int)
	for i := bits.Len64(n) - 1; i >= 0; i-- {
		t1.Lsh(b, 1)
		t1.Sub(t1, a)
		c.Mul(a, t1)
		t1.Mul(a, a)
		t2.Mul(b, b)
		d.Add(t1, t2)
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

func bigToLimbsTest(x *big.Int) []uint64 {
	if x.Sign() == 0 {
		return nil
	}
	be := x.Bytes()
	nLimbs := (len(be) + 7) / 8
	limbs := make([]uint64, nLimbs)
	for i := range nLimbs {
		end := len(be) - i*8
		start := max(end-8, 0)
		var v uint64
		for _, b := range be[start:end] {
			v = (v << 8) | uint64(b)
		}
		limbs[i] = v
	}
	return limbs
}

func limbsToBigTest(limbs []uint64) *big.Int {
	if len(limbs) == 0 {
		return new(big.Int)
	}
	be := make([]byte, len(limbs)*8)
	for i, w := range limbs {
		off := (len(limbs) - 1 - i) * 8
		for b := range 8 {
			be[off+b] = byte(w >> uint(56-8*b))
		}
	}
	return new(big.Int).SetBytes(be)
}
