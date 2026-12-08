package bigfft

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
)

// fastFib computes F(n) inside bigfft tests without importing internal/fibonacci
// (preserving the package's zero-internal-dependency invariant in arch_test.go).
func fastFib(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a := big.NewInt(0)
	b := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	t3 := new(big.Int)

	// Find highest set bit.
	bit := uint64(1)
	for bit <= n>>1 {
		bit <<= 1
	}
	for ; bit > 0; bit >>= 1 {
		// F(2k) = F(k) * (2*F(k+1) - F(k))
		// F(2k+1) = F(k+1)^2 + F(k)^2
		t1.Lsh(b, 1)
		t1.Sub(t1, a)
		if _, err := MulTo(t2, a, t1); err != nil {
			t2.Mul(a, t1)
		}
		if _, err := SqrTo(t1, a); err != nil {
			t1.Mul(a, a)
		}
		if _, err := SqrTo(t3, b); err != nil {
			t3.Mul(b, b)
		}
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

// referenceScientific mirrors cli.scientificNotation as the test oracle for
// FormatScientific128: 7 significant digits rounded half-to-even as d.dddddde+XX.
func referenceScientific(digits string) string {
	const sig = 7
	exp := len(digits) - 1
	mant := []byte(digits)
	if len(mant) < sig {
		mant = append(mant, strings.Repeat("0", sig-len(mant))...)
	}
	rest := mant[sig:]
	mant = mant[:sig]
	if len(rest) > 0 && (rest[0] > '5' ||
		(rest[0] == '5' && (strings.TrimRight(string(rest[1:]), "0") != "" || (mant[sig-1]-'0')%2 == 1))) {
		i := sig - 1
		for ; i >= 0 && mant[i] == '9'; i-- {
			mant[i] = '0'
		}
		if i < 0 {
			mant[0] = '1'
			exp++
		} else {
			mant[i]++
		}
	}
	return fmt.Sprintf("%c.%se+%02d", mant[0], mant[1:], exp)
}

func pow10Big(exp int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
}

// TestFormatDecimalFastEdgeCases checks nil, zero, signs, powers of 10,
// all-nines, sparse internal zeros, and direct formatDecimalDC execution
// against (*big.Int).String() (PERF-04, ANOM-06).
func TestFormatDecimalFastEdgeCases(t *testing.T) {
	t.Parallel()

	if got := FormatDecimalFast(nil); got != "<nil>" {
		t.Fatalf("FormatDecimalFast(nil) = %q, want %q", got, "<nil>")
	}
	if got := formatDecimalDC(nil); got != "<nil>" {
		t.Fatalf("formatDecimalDC(nil) = %q, want %q", got, "<nil>")
	}

	cases := []struct {
		name string
		val  *big.Int
	}{
		{"zero", big.NewInt(0)},
		{"one", big.NewInt(1)},
		{"neg_one", big.NewInt(-1)},
		{"small_neg", big.NewInt(-123456789)},
		{"pow10_19_minus_1", new(big.Int).Sub(pow10Big(19), bigOne)},
		{"pow10_19", pow10Big(19)},
		{"pow10_19_plus_1", new(big.Int).Add(pow10Big(19), bigOne)},
		{"neg_pow10_19_plus_1", new(big.Int).Neg(new(big.Int).Add(pow10Big(19), bigOne))},
		{"pow10_38", pow10Big(38)},
		{"pow10_76", pow10Big(76)},
		{"pow10_76_minus_1", new(big.Int).Sub(pow10Big(76), bigOne)},
		{"pow10_500_plus_7", new(big.Int).Add(pow10Big(500), big.NewInt(7))},
		{"pow10_5000_minus_1", new(big.Int).Sub(pow10Big(5000), bigOne)},
		{"pow10_12000_sparse", new(big.Int).Add(pow10Big(12000), big.NewInt(42))},
		{"neg_pow10_12000", new(big.Int).Neg(pow10Big(12000))},
		{"pow2_65536", new(big.Int).Lsh(bigOne, 65536)},
		{"fib_10000", fastFib(10_000)},
		{"fib_100000", fastFib(100_000)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := tc.val.String()
			if got := FormatDecimalFast(tc.val); got != want {
				t.Fatalf("FormatDecimalFast mismatch: len got=%d want=%d", len(got), len(want))
			}
			// Always exercise the divide-and-conquer implementation directly,
			// even below decimalFastThresholdWords.
			if got := formatDecimalDC(tc.val); got != want {
				t.Fatalf("formatDecimalDC mismatch: len got=%d want=%d (prefix got=%q want=%q)",
					len(got), len(want), got[:min(40, len(got))], want[:min(40, len(want))])
			}
		})
	}
}

// TestFormatDecimalFastMatchesBigIntLarge verifies exact character-for-character
// equivalence between FormatDecimalFast and (*big.Int).String() on F(10^6)
// (above decimalFastThresholdWords, engaging FFT squaring, Newton-Barrett
// reciprocal division, and parallel workers) and its negation (PERF-04, ANOM-06).
func TestFormatDecimalFastMatchesBigIntLarge(t *testing.T) {
	t.Parallel()

	f1M := fastFib(1_000_000)
	want := f1M.String()
	got := FormatDecimalFast(f1M)
	if got != want {
		t.Fatalf("FormatDecimalFast(F(1M)) diverged from String(): len got=%d want=%d", len(got), len(want))
	}

	negF1M := new(big.Int).Neg(f1M)
	if gotNeg := FormatDecimalFast(negF1M); gotNeg != "-"+want {
		t.Fatalf("FormatDecimalFast(-F(1M)) diverged from String()")
	}
}

// TestFormatDecimalFastAboveThresholdExercisesFFTBarrett drives an integer
// above decimalFastThresholdWords (50,000 words) so FormatDecimalFast engages
// FFT squaring, Newton-Barrett reciprocal division, and parallel workers
// end-to-end under -race, and verifies exact character-for-character equality
// with (*big.Int).String() (PERF-04, ANOM-06).
func TestFormatDecimalFastAboveThresholdExercisesFFTBarrett(t *testing.T) {
	t.Parallel()
	// F(5,000,000) has ~3.47M bits (~54,238 64-bit words / ~108,476 32-bit
	// words), exceeding decimalFastThresholdWords (50,000) on both 32-bit and
	// 64-bit targets.
	f5M := fastFib(5_000_000)
	if len(f5M.Bits()) <= decimalFastThresholdWords {
		t.Fatalf("precondition: F(5M) must exceed decimalFastThresholdWords (%d), got %d words",
			decimalFastThresholdWords, len(f5M.Bits()))
	}
	want := f5M.String()
	got := FormatDecimalFast(f5M)
	if got != want {
		t.Fatalf("FormatDecimalFast(F(5M)) diverged from String(): len got=%d want=%d", len(got), len(want))
	}
}

// TestComputeReciprocalAndQuoRemFast pins Newton reciprocal accuracy
// (|d*inv - 2^(2m)| <= 5*d) and exact Barrett quotient/remainder equivalence
// across small, Newton-doubled, and FFT-sized divisors (PERF-04, ANOM-06).
func TestComputeReciprocalAndQuoRemFast(t *testing.T) {
	t.Parallel()

	divisors := []*big.Int{
		bigPow19,
		pow10Big(100),
		pow10Big(300),
		new(big.Int).Sub(new(big.Int).Lsh(bigOne, 1200), bigOne), // all-ones near power of 2
		new(big.Int).Add(new(big.Int).Lsh(bigOne, 1200), bigOne), // just above power of 2
		pow10Big(40_000), // > 1800 64-bit words -> triggers FFT path inside computeReciprocal
	}

	five := big.NewInt(5)
	for i, d := range divisors {
		m := d.BitLen()
		inv := computeReciprocal(d)

		// Verify |2^(2m) - d*inv| <= 5*d (Newton contraction bound).
		target := new(big.Int).Lsh(bigOne, uint(2*m))
		prod := new(big.Int).Mul(d, inv)
		diff := new(big.Int).Sub(target, prod)
		diff.Abs(diff)
		bound := new(big.Int).Mul(five, d)
		if diff.Cmp(bound) > 0 {
			t.Fatalf("divisor[%d] (m=%d): |2^(2m) - d*inv| exceeded 5*d", i, m)
		}

		// Test quoRemFast on u < d^2 (normal balanced split) and u > 2^(2m) (fallback).
		u1 := new(big.Int).Mul(d, new(big.Int).Sub(d, big.NewInt(17)))
		u1.Add(u1, new(big.Int).Rsh(d, 1))
		qGot, rGot := quoRemFast(u1, d, inv)
		qWant, rWant := new(big.Int).QuoRem(u1, d, new(big.Int))
		if qGot.Cmp(qWant) != 0 || rGot.Cmp(rWant) != 0 {
			t.Fatalf("divisor[%d]: quoRemFast mismatch on balanced u", i)
		}

		// Also verify overshoot adjustment (inv + 3 -> r < 0 loop in quoRemFast).
		invHigh := new(big.Int).Add(inv, big.NewInt(3))
		qGotH, rGotH := quoRemFast(u1, d, invHigh)
		if qGotH.Cmp(qWant) != 0 || rGotH.Cmp(rWant) != 0 {
			t.Fatalf("divisor[%d]: quoRemFast mismatch with high inv", i)
		}

		// Fallback path when u.BitLen() > 2*m.
		uBig := new(big.Int).Lsh(d, uint(m+5))
		qGot2, rGot2 := quoRemFast(uBig, d, inv)
		qWant2, rWant2 := new(big.Int).QuoRem(uBig, d, new(big.Int))
		if qGot2.Cmp(qWant2) != 0 || rGot2.Cmp(rWant2) != 0 {
			t.Fatalf("divisor[%d]: quoRemFast fallback mismatch on oversized u", i)
		}
	}
}

// TestFormatScientific128SmallAndExact checks <=128-bit values, nil/negative
// rejection, zero, and exact half-to-even rounding ties (PERF-04, ANOM-06).
func TestFormatScientific128SmallAndExact(t *testing.T) {
	t.Parallel()

	if n, s, ok := FormatScientific128(nil); ok || n != 0 || s != "" {
		t.Fatalf("FormatScientific128(nil) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}
	if n, s, ok := FormatScientific128(big.NewInt(-42)); ok || n != 0 || s != "" {
		t.Fatalf("FormatScientific128(-42) = (%d, %q, %v), want (0, \"\", false)", n, s, ok)
	}

	exactValues := []*big.Int{
		big.NewInt(0),
		big.NewInt(1),
		big.NewInt(9),
		big.NewInt(10),
		big.NewInt(999_999),
		big.NewInt(1_000_000),
		big.NewInt(1_234_567),
		big.NewInt(12_345_665), // tie, even last digit 6 -> stays 1.234566e+07
		big.NewInt(12_345_675), // tie, odd last digit 7 -> rounds up to 1.234568e+07
		big.NewInt(12_345_665_001),
		big.NewInt(99_999_994), // stays 9.999999e+07
		big.NewInt(99_999_995), // rounds up to 1.000000e+08 (numDigits still 8)
		new(big.Int).Sub(pow10Big(20), bigOne),
		pow10Big(20),
		new(big.Int).Add(pow10Big(20), bigOne),
		new(big.Int).Sub(new(big.Int).Lsh(bigOne, 128), bigOne),
	}

	for _, x := range exactValues {
		digits := x.String()
		wantSci := referenceScientific(digits)
		gotDigits, gotSci, ok := FormatScientific128(x)
		if !ok {
			t.Fatalf("FormatScientific128(%s) returned ok=false for <=128-bit value", digits)
		}
		if gotDigits != len(digits) || gotSci != wantSci {
			t.Errorf("FormatScientific128(%s) = (%d, %q), want (%d, %q)",
				digits, gotDigits, gotSci, len(digits), wantSci)
		}
	}
}

// TestFormatScientific128BoundariesAndFib verifies the soundness theorem of
// FormatScientific128:
//  1. Whenever ok == true, (numDigits, sci) matches exact base-10 conversion.
//  2. Ambiguous huge boundaries (10^k ± 1, 99999995*10^k, 10000005*10^k where
//     truncation straddles a decade or half-even tie) safely return ok == false.
//  3. Real Fibonacci numbers up to F(10^6) succeed with ok == true and exact
//     values (PERF-04, ANOM-06).
func TestFormatScientific128BoundariesAndFib(t *testing.T) {
	t.Parallel()

	checkSoundness := func(t *testing.T, name string, x *big.Int, mustSucceed, mustReject bool) {
		t.Helper()
		gotDigits, gotSci, ok := FormatScientific128(x)
		if mustSucceed && !ok {
			t.Fatalf("%s: expected ok=true, got ok=false", name)
		}
		if mustReject && ok {
			t.Fatalf("%s: expected ok=false on ambiguous boundary, got (%d, %q, true)", name, gotDigits, gotSci)
		}
		if ok {
			s := x.String()
			wantSci := referenceScientific(s)
			if gotDigits != len(s) || gotSci != wantSci {
				t.Fatalf("%s: SOUNDNESS VIOLATION: got (%d, %q), want (%d, %q)",
					name, gotDigits, gotSci, len(s), wantSci)
			}
		}
	}

	// Decade boundaries 10^k - 1, 10^k, 10^k + 1.
	for _, k := range []int{39, 50, 100, 200, 500} {
		p := pow10Big(k)
		// For k >= 200, shift = bitLen - 128 > k so 10^k is not a multiple of
		// 2^shift: the 128-bit enclosure strictly straddles 10^k => must reject.
		mustReject := k >= 200
		checkSoundness(t, fmt.Sprintf("10^%d-1", k), new(big.Int).Sub(p, bigOne), false, mustReject)
		checkSoundness(t, fmt.Sprintf("10^%d", k), p, false, mustReject)
		checkSoundness(t, fmt.Sprintf("10^%d+1", k), new(big.Int).Add(p, bigOne), false, mustReject)
	}

	// Half-way rounding ties: 9999995*10^k, 99999995*10^k, 10000005*10^k,
	// 12345665*10^k, 12345675*10^k (exact ties and +/- 1 perturbations).
	for _, k := range []int{40, 100, 300} {
		p := pow10Big(k)
		// 9999995 * 10^k has 7-digit mantissa 9.999995 (exact integer M, far from .5).
		v9999995 := new(big.Int).Mul(big.NewInt(9_999_995), p)
		checkSoundness(t, fmt.Sprintf("9999995*10^%d", k), v9999995, true, false)

		// 8-digit half-even ties: M = *.5 exactly -> must reject for k >= 100.
		for _, prefix := range []int64{99_999_995, 10_000_005, 12_345_665, 12_345_675} {
			tie := new(big.Int).Mul(big.NewInt(prefix), p)
			mustReject := k >= 100
			checkSoundness(t, fmt.Sprintf("%d*10^%d", prefix, k), tie, false, mustReject)
			checkSoundness(t, fmt.Sprintf("%d*10^%d-1", prefix, k), new(big.Int).Sub(tie, bigOne), false, mustReject)
			checkSoundness(t, fmt.Sprintf("%d*10^%d+1", prefix, k), new(big.Int).Add(tie, bigOne), false, mustReject)
		}

		// Clear round-up of 99999996 * 10^k -> 1.000000e+(k+8) while numDigits == k+8.
		vRoundUp := new(big.Int).Mul(big.NewInt(99_999_996), p)
		checkSoundness(t, fmt.Sprintf("99999996*10^%d", k), vRoundUp, true, false)
	}

	// All-ones top 128 bits (exercises overflow carry in buildTop128Interval).
	for _, bitsLen := range []int{129, 130, 192, 256, 1000, 10_000} {
		allOnes := new(big.Int).Sub(new(big.Int).Lsh(bigOne, uint(bitsLen)), bigOne)
		checkSoundness(t, fmt.Sprintf("2^%d-1", bitsLen), allOnes, true, false)
	}

	// Real Fibonacci numbers across multiple orders of magnitude.
	for _, fibN := range []uint64{200, 500, 1_000, 10_000, 100_000, 1_000_000} {
		f := fastFib(fibN)
		checkSoundness(t, fmt.Sprintf("F(%d)", fibN), f, true, false)
	}
}

// TestFormatScientific128DecoupledExponent exercises formatScientific128Top
// well beyond math/big.MaxExp (~2.15e9 bits), including the exact F(10^10)
// bit length (6,942,419,136 bits) and decade boundaries (ANOM-15).
func TestFormatScientific128DecoupledExponent(t *testing.T) {
	t.Parallel()

	// Exact top 128 bits of F(10^10): floor(F(10^10) / 2^(6942419136-128)).
	// F(10^10) = 1.41352122961470245... * 10^2089876402, bitLen = 6,942,419,136.
	const f10BBitLen int64 = 6_942_419_136
	var pLo, pHi, mantSF, val sciFloat
	pLo.mant.SetPrec(sciIntervalPrec).SetMode(big.ToNegativeInf)
	pHi.mant.SetPrec(sciIntervalPrec).SetMode(big.ToPositiveInf)
	pow10IntervalInto(&pLo, &pHi, 2_089_876_402)
	mantSF.mant.SetPrec(sciIntervalPrec).SetMode(big.ToNearestEven)
	mantSF.mant.SetString("1.41352122961470245")
	mantSF.exp = int64(mantSF.mant.MantExp(&mantSF.mant))
	val.mant.SetPrec(sciIntervalPrec).SetMode(big.ToNearestEven)
	mulSciFloat(&val, &mantSF, &pLo)
	// Scale to 128-bit integer: val.mant * 2^(val.exp - (bitLen - 128)).
	shift := val.exp - (f10BBitLen - 128)
	if shift != 128 {
		t.Fatalf("unexpected F(10^10) binary exponent shift: got %d, want 128", shift)
	}
	var scaled big.Float
	scaled.SetPrec(sciIntervalPrec)
	scaled.SetMantExp(&val.mant, int(shift))
	topInt, _ := scaled.Int(nil)
	hi := new(big.Int).Rsh(topInt, 64).Uint64()
	lo := topInt.Uint64()

	numDigits, sci, ok := formatScientific128Top(hi, lo, f10BBitLen)
	if !ok {
		t.Fatalf("formatScientific128Top(F(10^10)) returned ok=false")
	}
	if numDigits != 2_089_876_403 || sci != "1.413521e+2089876402" {
		t.Fatalf("F(10^10) = (%d, %q), want (2089876403, %q)", numDigits, sci, "1.413521e+2089876402")
	}

	// Verify exact 2^E well above big.MaxExp (e.g. 2^(3e9), 2^(10e9), 2^(big.MaxExp+1)).
	for _, bitLen := range []int64{int64(big.MaxExp) + 1, 3_000_000_000, 10_000_000_000} {
		// 2^(bitLen-1) has hi = 1<<63, lo = 0.
		d, s, gotOK := formatScientific128Top(1<<63, 0, bitLen)
		if !gotOK {
			t.Fatalf("formatScientific128Top(2^%d) returned ok=false", bitLen-1)
		}
		if d <= 0 || !strings.Contains(s, "e+") {
			t.Fatalf("formatScientific128Top(2^%d) = (%d, %q), invalid output", bitLen-1, d, s)
		}
		// All-ones top 128 bits exercises hi+1 carry in buildTop128Interval.
		d2, s2, gotOK2 := formatScientific128Top(^uint64(0), ^uint64(0), bitLen)
		if !gotOK2 || d2 <= 0 || !strings.Contains(s2, "e+") {
			t.Fatalf("formatScientific128Top(allOnes, bitLen=%d) = (%d, %q, %v)", bitLen, d2, s2, gotOK2)
		}
	}

	// Invalid inputs must return ok=false cleanly.
	if _, _, badOK := formatScientific128Top(0, 0, 200); badOK {
		t.Fatal("expected ok=false when MSB of hi is 0")
	}
	if _, _, badOK := formatScientific128Top(1<<63, 0, 128); badOK {
		t.Fatal("expected ok=false when bitLen <= 128")
	}
	if _, _, badOK := formatScientific128Top(1<<63, 0, int64(1)<<62); badOK {
		t.Fatal("expected ok=false when bitLen exceeds 61-bit table range")
	}
}

// TestFormatDecimalFastBypassesTransformCache verifies that decimal conversion
// routes through uncached FFT multiplication/squaring and never pollutes the
// global TransformCache (PERF-16).
func TestFormatDecimalFastBypassesTransformCache(t *testing.T) {
	// Not parallel: inspects global TransformCache counters.
	cache := GetTransformCache()
	origCfg := cache.Config()
	t.Cleanup(func() {
		SetTransformCacheConfig(origCfg)
		cache.Clear()
	})
	SetTransformCacheConfig(TransformCacheConfig{
		MaxEntries: 64,
		MinBitLen:  1000,
		Enabled:    true,
	})
	f := fastFib(5_000_000)
	cache.Clear()
	_ = FormatDecimalFast(f)

	stats := cache.Stats()
	if stats.Hits != 0 || stats.Misses != 0 || stats.Size != 0 {
		t.Fatalf("FormatDecimalFast touched TransformCache: stats=%+v, want all zero", stats)
	}
}

func BenchmarkFormatScientific128(b *testing.B) {
	for _, fibN := range []uint64{1_000_000, 10_000_000} {
		f := fastFib(fibN)
		b.Run(fmt.Sprintf("F(%d)", fibN), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _, ok := FormatScientific128(f)
				if !ok {
					b.Fatal("expected ok=true")
				}
			}
		})
	}
}

func BenchmarkFormatDecimalFast(b *testing.B) {
	for _, fibN := range []uint64{1_000_000, 10_000_000} {
		f := fastFib(fibN)
		b.Run(fmt.Sprintf("Fast/F(%d)", fibN), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = FormatDecimalFast(f)
			}
		})
		b.Run(fmt.Sprintf("Stdlib/F(%d)", fibN), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = f.String()
			}
		})
	}
}
