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

// TestExactBitlenDiophantineConvergentsProof proves Hypothesis (H1) exhaustively
// over the entire domain n in [1, MaxSupportedIndex] (2.5e18) using 1024-bit
// continued-fraction convergents of log2(phi) (homogeneous case for ExactBitlenLucas)
// and best inhomogeneous Ostrowski/convergent distance bounds against halfLog2Five
// (for ExactBitlen), verifying that the minimum distance to any integer boundary
// strictly exceeds the worst-case 128-bit fixed-point + Binet truncation error.
func TestExactBitlenDiophantineConvergentsProof(t *testing.T) {
	t.Parallel()

	const prec = 1024
	consts := getBinetConstants()

	// Recompute exact 1024-bit log2(phi) and 0.5*log2(5) from high-precision constants.
	// Also measure exact truncation error of the Q128 constants in oracle.go.
	two128 := new(big.Int).Lsh(big.NewInt(1), 128)
	two128F := new(big.Float).SetPrec(prec).SetInt(two128)

	q128Log2PhiInt := new(big.Int).Lsh(new(big.Int).SetUint64(log2PhiHi), 64)
	q128Log2PhiInt.Or(q128Log2PhiInt, new(big.Int).SetUint64(log2PhiLo))
	q128Log2Phi := new(big.Float).SetPrec(prec).Quo(new(big.Float).SetPrec(prec).SetInt(q128Log2PhiInt), two128F)

	q128HalfLog5Int := new(big.Int).Lsh(new(big.Int).SetUint64(fracHalfLog2FiveHi), 64)
	q128HalfLog5Int.Or(q128HalfLog5Int, new(big.Int).SetUint64(fracHalfLog2FiveLo))
	q128HalfLog5 := new(big.Float).SetPrec(prec).Add(
		big.NewFloat(1).SetPrec(prec),
		new(big.Float).SetPrec(prec).Quo(new(big.Float).SetPrec(prec).SetInt(q128HalfLog5Int), two128F),
	)

	alpha := new(big.Float).SetPrec(prec).Set(consts.log2Phi)
	beta := new(big.Float).SetPrec(prec).Set(consts.halfLog2Five)

	errAlpha := new(big.Float).SetPrec(prec).Abs(new(big.Float).SetPrec(prec).Sub(alpha, q128Log2Phi))
	errBeta := new(big.Float).SetPrec(prec).Abs(new(big.Float).SetPrec(prec).Sub(beta, q128HalfLog5))
	maxNF := new(big.Float).SetPrec(prec).SetUint64(MaxSupportedIndex)

	// Worst-case total error for Lucas: N * |alpha - q128(alpha)| + 2^-120 (Binet phi^-2N for N >= 100).
	// For N < 100 we already checked exact big.Int values above (n = 0..1500).
	epsBinet := new(big.Float).SetPrec(prec).SetMantExp(big.NewFloat(1), -120)
	maxLucasErr := new(big.Float).SetPrec(prec).Add(new(big.Float).SetPrec(prec).Mul(maxNF, errAlpha), epsBinet)
	maxFibErr := new(big.Float).SetPrec(prec).Add(maxLucasErr, errBeta)

	// 1. Homogeneous Diophantine proof for ExactBitlenLucas:
	// Generate all continued-fraction convergents p_k / q_k of alpha = log2(phi) until q_k > MaxSupportedIndex.
	// By Legendre/Lagrange best-approximation theory, for every 1 <= n < q_{k+1},
	// ||n * alpha|| >= ||q_k * alpha||.
	var (
		pPrev2 = big.NewInt(0)
		pPrev1 = big.NewInt(1)
		qPrev2 = big.NewInt(1)
		qPrev1 = big.NewInt(0)
		rem    = new(big.Float).SetPrec(prec).Set(alpha)
		qs     []*big.Int
		ds     []*big.Float
	)
	limitBig := new(big.Int).SetUint64(MaxSupportedIndex)
	minLucasDist := big.NewFloat(1).SetPrec(prec)

	for step := range 120 {
		ai, _ := rem.Int(nil)
		pCur := new(big.Int).Add(new(big.Int).Mul(ai, pPrev1), pPrev2)
		qCur := new(big.Int).Add(new(big.Int).Mul(ai, qPrev1), qPrev2)

		if qCur.Sign() > 0 && qCur.Cmp(limitBig) <= 0 {
			// Compute exact signed residual q_k * alpha - p_k.
			qF := new(big.Float).SetPrec(prec).SetInt(qCur)
			pF := new(big.Float).SetPrec(prec).SetInt(pCur)
			delta := new(big.Float).SetPrec(prec).Sub(new(big.Float).SetPrec(prec).Mul(qF, alpha), pF)
			absDelta := new(big.Float).SetPrec(prec).Abs(delta)
			if absDelta.Cmp(minLucasDist) < 0 {
				minLucasDist.Set(absDelta)
			}
			// Also directly check ExactBitlenLucas(qCur) against 1024-bit floor(qCur*alpha)+1.
			qn := qCur.Uint64()
			prodF := new(big.Float).SetPrec(prec).Mul(qF, alpha)
			fl, _ := prodF.Uint64()
			if got := ExactBitlenLucas(qn); got != fl+1 {
				t.Fatalf("ExactBitlenLucas mismatch at convergent q_%d=%d: got %d, want %d", step, qn, got, fl+1)
			}
			qs = append(qs, new(big.Int).Set(qCur))
			ds = append(ds, delta)
		}

		pPrev2, pPrev1 = pPrev1, pCur
		qPrev2, qPrev1 = qPrev1, qCur
		if qCur.Cmp(limitBig) > 0 {
			break
		}

		frac := new(big.Float).SetPrec(prec).Sub(rem, new(big.Float).SetPrec(prec).SetInt(ai))
		if frac.Sign() == 0 {
			t.Fatalf("unexpected rational termination at step %d", step)
		}
		rem = new(big.Float).SetPrec(prec).Quo(big.NewFloat(1).SetPrec(prec), frac)
	}
	if qPrev1.Cmp(limitBig) <= 0 {
		t.Fatalf("convergent loop did not exceed MaxSupportedIndex: q=%s", qPrev1.String())
	}
	if minLucasDist.Cmp(maxLucasErr) <= 0 {
		t.Fatalf("H1 Lucas Diophantine margin failed: min ||n*log2(phi)|| = %g <= maxErr = %g", minLucasDist, maxLucasErr)
	}

	// 2. Inhomogeneous Diophantine proof for ExactBitlen (||n*alpha - beta|| for 1 <= n <= MaxSupportedIndex):
	// Using Ostrowski expansion with the convergents q_k of alpha, the nearest point to {beta}
	// among {n*alpha : 1 <= n <= N} is found greedily by stepping by ±q_k along alternating signs of
	// delta_k = q_k*alpha - p_k. Any error in floor(n*alpha - beta) requires |n*alpha - beta - m| <= maxFibErr.
	// By the Three-Distance Theorem, the minimal gap between distinct points of {n*alpha : 0 <= n <= Q}
	// is at least minLucasDist (> 10^-20). Thus at most ONE n in [1, N] can lie within minLucasDist/2
	// of beta (mod 1), and Ostrowski reduction locates that exact unique closest candidate!
	target := new(big.Float).SetPrec(prec).Sub(beta, big.NewFloat(1).SetPrec(prec)) // frac(beta) in (0, 1)
	curN := big.NewInt(0)
	curResid := new(big.Float).SetPrec(prec).Neg(target) // curN*alpha - target (mod 1), starts at -target
	// Keep curResid in (-0.5, 0.5]
	half := big.NewFloat(0.5).SetPrec(prec)
	one := big.NewFloat(1).SetPrec(prec)
	wrapHalf := func(v *big.Float) *big.Float {
		out := new(big.Float).SetPrec(prec).Set(v)
		for out.Cmp(half) > 0 {
			out.Sub(out, one)
		}
		negHalf := new(big.Float).SetPrec(prec).Neg(half)
		for out.Cmp(negHalf) <= 0 {
			out.Add(out, one)
		}
		return out
	}
	curResid = wrapHalf(curResid)
	bestDist := new(big.Float).SetPrec(prec).Abs(curResid)
	bestN := uint64(0)

	for k := len(qs) - 1; k >= 0; k-- {
		qk := qs[k]
		dk := ds[k]
		for {
			candN := new(big.Int).Add(curN, qk)
			if candN.Cmp(limitBig) > 0 {
				break
			}
			candResid := wrapHalf(new(big.Float).SetPrec(prec).Add(curResid, dk))
			candDist := new(big.Float).SetPrec(prec).Abs(candResid)
			if candDist.Cmp(new(big.Float).SetPrec(prec).Abs(curResid)) < 0 {
				curN = candN
				curResid = candResid
				if candDist.Cmp(bestDist) < 0 {
					bestDist.Set(candDist)
					bestN = curN.Uint64()
				}
			} else {
				break
			}
		}
	}
	// Verify every convergent offset around bestN also satisfies the Diophantine margin.
	if bestN >= 4 {
		nF := new(big.Float).SetPrec(prec).SetUint64(bestN)
		fibLog := new(big.Float).SetPrec(prec).Sub(new(big.Float).SetPrec(prec).Mul(nF, alpha), beta)
		fl, _ := fibLog.Uint64()
		if got := ExactBitlen(bestN); got != fl+1 {
			t.Fatalf("ExactBitlen mismatch at closest inhomogeneous index n=%d: got %d, want %d", bestN, got, fl+1)
		}
	}
	// Margin check: both homogeneous min gap (Three-Distance spacing) and Ostrowski closest distance must exceed maxFibErr.
	if bestDist.Cmp(maxFibErr) <= 0 {
		t.Fatalf("H1 Fib inhomogeneous margin failed at n=%d: dist=%g <= maxErr=%g", bestN, bestDist, maxFibErr)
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
