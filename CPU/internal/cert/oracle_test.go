package cert

import (
	"bytes"
	"math/big"
	"slices"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

func fibBigReference(n uint64) *big.Int {
	a, b := big.NewInt(0), big.NewInt(1)
	for range n {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func lucasBigReference(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(2)
	}
	if n == 1 {
		return big.NewInt(1)
	}
	a, b := big.NewInt(2), big.NewInt(1)
	tmp := new(big.Int)
	for i := uint64(2); i <= n; i++ {
		tmp.Add(a, b)
		a.Set(b)
		b.Set(tmp)
	}
	return b
}

func bigIntToUint64Limbs(val *big.Int) []uint64 {
	if val.Sign() == 0 {
		return nil
	}
	be := val.Bytes()
	totalLimbs := (len(be) + 7) / 8
	all := make([]uint64, totalLimbs)
	for i := range totalLimbs {
		end := len(be) - i*8
		start := max(end-8, 0)
		var v uint64
		for _, b := range be[start:end] {
			v = (v << 8) | uint64(b)
		}
		all[i] = v
	}
	return all
}

func TestExactBitlenAndLucasConvergents(t *testing.T) {
	t.Parallel()

	for n := uint64(0); n <= 1500; n++ {
		fibRef := fibBigReference(n)
		if got := ExactBitlen(n); got != uint64(fibRef.BitLen()) {
			t.Fatalf("ExactBitlen(%d) = %d, want %d", n, got, fibRef.BitLen())
		}
		lucasRef := lucasBigReference(n)
		if got := ExactBitlenLucas(n); got != uint64(lucasRef.BitLen()) {
			t.Fatalf("ExactBitlenLucas(%d) = %d, want %d", n, got, lucasRef.BitLen())
		}
	}

	consts := getBinetConstants()
	milestones := []uint64{
		92, 93, 94, 1_000_000_000, 100_000_000_000,
		1_792_876_983_842_770_837, MaxSupportedIndex,
	}
	for _, n := range milestones {
		nFloat := new(big.Float).SetPrec(binetPrec).SetUint64(n)
		prod := new(big.Float).SetPrec(binetPrec).Mul(nFloat, consts.log2Phi)
		floorVal, _ := prod.Uint64()
		wantLucas := floorVal + 1
		if got := ExactBitlenLucas(n); got != wantLucas {
			t.Errorf("ExactBitlenLucas(%d) = %d, want %d", n, got, wantLucas)
		}
		fibLog := new(big.Float).SetPrec(binetPrec).Sub(prod, consts.halfLog2Five)
		fibFloor, _ := fibLog.Uint64()
		wantFib := fibFloor + 1
		if got := ExactBitlen(n); got != wantFib {
			t.Errorf("ExactBitlen(%d) = %d, want %d", n, got, wantFib)
		}
	}
}

func TestFastDoublingModAndIdentities(t *testing.T) {
	t.Parallel()

	for _, n := range []uint64{0, 1, 2, 3, 10, 92, 93, 94, 200, 1000} {
		fibRef := fibBigReference(n)
		lucasRef := lucasBigReference(n)
		for _, p := range []uint64{2, 3, 5, 1_000_000, 1_000_000_007, StepWitnessPrimeM1, StepWitnessPrimeM2} {
			pBig := new(big.Int).SetUint64(p)
			wantF := new(big.Int).Mod(fibRef, pBig).Uint64()
			gotF, gotF1 := FastDoublingModUint64(n, p)
			if gotF != wantF {
				t.Fatalf("FastDoublingModUint64(%d, %d) = %d, want %d", n, p, gotF, wantF)
			}
			wantL := new(big.Int).Mod(lucasRef, pBig).Uint64()
			gotL := FastDoublingLucasModUint64(n, p)
			if gotL != wantL {
				t.Fatalf("FastDoublingLucasModUint64(%d, %d) = %d, want %d", n, p, gotL, wantL)
			}
			if p == StepWitnessPrimeM1 && !CheckCassiniModM1(n, gotF, gotF1) {
				t.Fatalf("CheckCassiniModM1(%d) failed", n)
			}
			if !CheckPellIdentityMod(n, gotF, gotL, p) {
				t.Fatalf("CheckPellIdentityMod(%d, %d) failed", n, p)
			}
		}

		for _, w := range []int{0, 1, 4, 8, 12} {
			gotF := FastDoublingMod2Pow64W(n, w)
			gotL := FastDoublingLucasMod2Pow64W(n, w)
			if len(gotF) != w || len(gotL) != w {
				t.Fatalf("words=%d len mismatch", w)
			}
			if w == 0 {
				continue
			}
			mask := new(big.Int).Lsh(big.NewInt(1), uint(w*64))
			if got := limbsToBigInt(gotF); got.Cmp(new(big.Int).Mod(fibRef, mask)) != 0 {
				t.Errorf("FastDoublingMod2Pow64W(%d, %d) mismatch", n, w)
			}
			if got := limbsToBigInt(gotL); got.Cmp(new(big.Int).Mod(lucasRef, mask)) != 0 {
				t.Errorf("FastDoublingLucasMod2Pow64W(%d, %d) mismatch", n, w)
			}
		}
	}

	if a, b := FastDoublingModUint64(10, 1); a != 0 || b != 0 {
		t.Errorf("mod 1 expected (0,0), got (%d,%d)", a, b)
	}
	if got := FastDoublingLucasModUint64(10, 1); got != 0 {
		t.Errorf("lucas mod 1 expected 0, got %d", got)
	}
	if CheckCassiniModM1(10, 12345, 67890) {
		t.Error("expected CheckCassiniModM1 to reject bogus values")
	}
	if CheckPellIdentityMod(0, 0, 2, 1) {
		t.Error("expected CheckPellIdentityMod(p=1) == false")
	}
}

func TestIsPrime64AndChallengePrimes(t *testing.T) {
	t.Parallel()

	primeTests := []struct {
		n    uint64
		want bool
	}{
		{0, false},
		{1, false},
		{2, true},
		{3, true},
		{4, false},
		{53, true},
		{55, false},
		{59, true},
		{3481, false},
		{561, false},             // Carmichael
		{341550071728321, false}, // Sinclair-7 base witness test
		{3825123056546413051, false},
		{StepWitnessPrimeM1, true},
		{StepWitnessPrimeM2, true},
		{18446744073709551557, true}, // 2^64 - 59 (full 64-bit prime)
		{^uint64(0), false},          // 2^64 - 1
		{^uint64(0) - 2, false},      // 2^64 - 3
	}
	for _, tc := range primeTests {
		if got := IsPrime64(tc.n); got != tc.want {
			t.Errorf("IsPrime64(%d) = %v, want %v", tc.n, got, tc.want)
		}
	}

	// Verify a large odd composite above 2^63 with no small prime factors <= 53:
	// 4294967311 * 4294967357 = 18446744340007339927 (within uint64? 4294967311*4294967357 > 2^64, use smaller factors)
	// 4294967291 * 4294967279 = 18446743931970625989 (> 2^63, < 2^64)
	largeComposite := uint64(4294967291) * uint64(4294967279)
	if IsPrime64(largeComposite) {
		t.Errorf("IsPrime64(%d) = true, want false for semiprime > 2^63", largeComposite)
	}

	for _, fp := range ForbiddenPrimes {
		if !IsForbiddenPrime(fp) {
			t.Errorf("IsForbiddenPrime(%d) = false", fp)
		}
		if ValidateChallengePrime(fp) {
			t.Errorf("ValidateChallengePrime(%d) should reject forbidden prime", fp)
		}
	}

	if ValidateChallengePrime(7) || ValidateChallengePrime(MaxChallengePrimeExclusive) {
		t.Error("ValidateChallengePrime should reject out-of-range values")
	}

	for _, count := range []int{MinChallengePrimes, MaxChallengePrimes} {
		primes, err := DrawChallengePrimes(count)
		if err != nil {
			t.Fatalf("DrawChallengePrimes(%d): %v", count, err)
		}
		if len(primes) != count {
			t.Fatalf("got %d primes, want %d", len(primes), count)
		}
		for i, p := range primes {
			if !ValidateChallengePrime(p) || slices.Contains(primes[:i], p) {
				t.Fatalf("invalid or duplicate drawn prime[%d]=%d", i, p)
			}
		}
	}

	if _, err := DrawChallengePrimesFrom(nil, 16); err == nil {
		t.Error("expected error on nil rng")
	}
	if _, err := DrawChallengePrimes(15); err == nil {
		t.Error("expected error on count < 16")
	}
	if _, err := DrawChallengePrimes(33); err == nil {
		t.Error("expected error on count > 32")
	}
	if _, err := DrawChallengePrimesFrom(bytes.NewReader(nil), 16); err == nil {
		t.Error("expected error on EOF rng")
	}
}

func TestBinetVerificationFibAndLucas(t *testing.T) {
	t.Parallel()

	for _, n := range []uint64{0, 1, 2, 10, 92, 93, 94, 100, 1000, 2000} {
		fibVal := fibBigReference(n)
		fLimbs := bigIntToUint64Limbs(fibVal)
		_, fTop := fibc.ExtractBoundaryLimbs(fLimbs)
		if err := VerifyTopLimbsBinet(n, ExactBitlen(n), fTop); err != nil {
			t.Fatalf("VerifyTopLimbsBinet(%d): %v", n, err)
		}

		lucasVal := lucasBigReference(n)
		lLimbs := bigIntToUint64Limbs(lucasVal)
		_, lTop := fibc.ExtractBoundaryLimbs(lLimbs)
		if err := VerifyLucasTopLimbsBinet(n, ExactBitlenLucas(n), lTop); err != nil {
			t.Fatalf("VerifyLucasTopLimbsBinet(%d): %v", n, err)
		}
	}

	// Negative cases for Fib
	if err := VerifyTopLimbsBinet(MaxSupportedIndex+1, 1, []uint64{1}); err == nil {
		t.Error("expected max index rejection")
	}
	if err := VerifyTopLimbsBinet(10, 99, []uint64{55}); err == nil {
		t.Error("expected bitlen mismatch rejection")
	}
	if err := VerifyTopLimbsBinet(0, 0, []uint64{1}); err == nil {
		t.Error("expected non-empty F(0) rejection")
	}
	if err := VerifyTopLimbsBinet(10, ExactBitlen(10), []uint64{54}); err == nil {
		t.Error("expected exact F(10) mismatch rejection")
	}
	if err := VerifyTopLimbsBinet(100, ExactBitlen(100), nil); err == nil {
		t.Error("expected empty top limbs rejection")
	}
	all1000 := bigIntToUint64Limbs(fibBigReference(1000))
	top1000 := append([]uint64(nil), all1000[len(all1000)-fibc.BoundaryLimbWindow:]...)
	top1000[0] ^= 0x1000
	if err := VerifyTopLimbsBinet(1000, ExactBitlen(1000), top1000); err == nil {
		t.Error("expected tampered top limbs Binet rejection")
	}

	// Negative cases for Lucas
	if err := VerifyLucasTopLimbsBinet(MaxSupportedIndex+1, 10, []uint64{1}); err == nil {
		t.Error("expected lucas max index rejection")
	}
	if err := VerifyLucasTopLimbsBinet(93, 64, []uint64{1}); err == nil {
		t.Error("expected lucas bitlen mismatch rejection")
	}
	if err := VerifyLucasTopLimbsBinet(93, ExactBitlenLucas(93), nil); err == nil {
		t.Error("expected lucas empty top limbs rejection")
	}
	if err := VerifyLucasTopLimbsBinet(93, ExactBitlenLucas(93), []uint64{1, 3}); err == nil {
		t.Error("expected lucas top limb bitlen mismatch rejection")
	}
	if err := VerifyLucasTopLimbsBinet(10, ExactBitlenLucas(10), []uint64{122}); err == nil {
		t.Error("expected exact L(10) mismatch rejection")
	}
	l1000 := bigIntToUint64Limbs(lucasBigReference(1000))
	lTop1000 := append([]uint64(nil), l1000[len(l1000)-fibc.BoundaryLimbWindow:]...)
	lTop1000[0] ^= 0x1000
	if err := VerifyLucasTopLimbsBinet(1000, ExactBitlenLucas(1000), lTop1000); err == nil {
		t.Error("expected tampered lucas top limbs Binet rejection")
	}
}
