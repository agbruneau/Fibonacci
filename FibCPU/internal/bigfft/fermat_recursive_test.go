package bigfft

import (
	"fmt"
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

// fermatModOracle computes (x * y) mod (2^(n*_W) + 1) using math/big as an
// independent reference oracle for recursive Fermat multiplication tests.
func fermatModOracle(x, y fermat, n int) *big.Int {
	mod := new(big.Int).Lsh(big.NewInt(1), uint(n*_W))
	mod.Add(mod, big.NewInt(1))

	xi := new(big.Int).SetBits(append([]big.Word(nil), x...))
	yi := new(big.Int).SetBits(append([]big.Word(nil), y...))
	prod := new(big.Int).Mul(xi, yi)
	return prod.Mod(prod, mod)
}

// assertFermatMatchesOracle checks that got is a valid normalized (n+1)-word
// Fermat residue congruent to want mod (2^(n*_W)+1).
func assertFermatMatchesOracle(t *testing.T, label string, got fermat, want *big.Int, n int) {
	t.Helper()
	if len(got) != n+1 {
		t.Fatalf("%s: len(got) = %d, want %d", label, len(got), n+1)
	}
	if got[n] > 1 {
		t.Fatalf("%s: unnormalized top word got[%d] = %#x", label, n, got[n])
	}
	if got[n] == 1 {
		for i := 0; i < n; i++ {
			if got[i] != 0 {
				t.Fatalf("%s: got[n]==1 with non-zero lower word got[%d]=%#x", label, i, got[i])
			}
		}
	}
	gotInt := new(big.Int).SetBits(append([]big.Word(nil), got...))
	if gotInt.Cmp(want) != 0 {
		t.Fatalf("%s: residue mismatch (n=%d): got bitlen=%d, want bitlen=%d", label, n, gotInt.BitLen(), want.BitLen())
	}
}

// makeFermatCornerCases returns adversarial and random (n+1)-word operands for
// testing modular arithmetic in Z/(2^(n*_W)+1)Z: zero, one, -1 (2^(n*_W)),
// all-ones (< 2^(n*_W)), unnormalized max (x[n]=1 with all-ones), sparse
// high-word patterns (triggering maximal negative wraparound), and random.
func makeFermatCornerCases(n int, seed int64) []struct {
	name string
	val  fermat
} {
	rng := rand.New(rand.NewSource(seed))
	makeAllOnes := func(top big.Word) fermat {
		f := make(fermat, n+1)
		for i := 0; i < n; i++ {
			f[i] = ^big.Word(0)
		}
		f[n] = top
		return f
	}
	makeRand := func(top big.Word) fermat {
		f := make(fermat, n+1)
		for i := 0; i < n; i++ {
			f[i] = big.Word(rng.Uint64())
		}
		f[n] = top
		return f
	}
	highSparse := make(fermat, n+1)
	highSparse[n-1] = ^big.Word(0)
	if n >= 2 {
		highSparse[n-2] = ^big.Word(0) >> 1
	}
	one := make(fermat, n+1)
	one[0] = 1
	negOne := make(fermat, n+1)
	negOne[n] = 1
	unnormSmall := make(fermat, n+1)
	unnormSmall[0] = 5
	unnormSmall[n] = 1

	return []struct {
		name string
		val  fermat
	}{
		{"zero", make(fermat, n+1)},
		{"one", one},
		{"neg_one", negOne},
		{"all_ones", makeAllOnes(0)},
		{"unnorm_all_ones", makeAllOnes(1)},
		{"unnorm_small", unnormSmall},
		{"high_sparse", highSparse},
		{"rand_a", makeRand(0)},
		{"rand_b", makeRand(0)},
		{"rand_unnorm", makeRand(1)},
	}
}

// verifyFermatOpsAtSize exercises Mul, mulTo (disjoint + aliased), Sqr, sqrTo
// (disjoint + aliased), MulSafe, and SqrSafe against math/big on all corner
// cases at residue size n.
func verifyFermatOpsAtSize(t *testing.T, n int, seed int64) {
	t.Helper()
	cases := makeFermatCornerCases(n, seed)
	scratch := make(fermat, max(8*n+1, 2*n+2))
	dst := make(fermat, n+1)

	for i, tc := range cases {
		// Sqr and sqrTo (disjoint dst and in-place dst == x).
		wantSqr := fermatModOracle(tc.val, tc.val, n)
		gotSqr := scratch.Sqr(tc.val)
		assertFermatMatchesOracle(t, fmt.Sprintf("Sqr(%s)", tc.name), gotSqr, wantSqr, n)

		gotSqrTo := scratch.sqrTo(dst, tc.val)
		assertFermatMatchesOracle(t, fmt.Sprintf("sqrTo(%s)", tc.name), gotSqrTo, wantSqr, n)

		aliasX := append(fermat(nil), tc.val...)
		gotSqrAlias := scratch.sqrTo(aliasX, aliasX)
		assertFermatMatchesOracle(t, fmt.Sprintf("sqrTo-alias(%s)", tc.name), gotSqrAlias, wantSqr, n)

		gotSqrSafe, err := scratch.SqrSafe(tc.val)
		if err != nil {
			t.Fatalf("SqrSafe(%s) unexpected error: %v", tc.name, err)
		}
		assertFermatMatchesOracle(t, fmt.Sprintf("SqrSafe(%s)", tc.name), gotSqrSafe, wantSqr, n)

		// Mul against a rotating partner plus self and high-sparse/neg_one.
		partners := []int{i, (i + 1) % len(cases), (i + 3) % len(cases), 2, 6}
		for _, j := range partners {
			other := cases[j]
			wantMul := fermatModOracle(tc.val, other.val, n)

			gotMul := scratch.Mul(tc.val, other.val)
			assertFermatMatchesOracle(t, fmt.Sprintf("Mul(%s,%s)", tc.name, other.name), gotMul, wantMul, n)

			gotMulTo := scratch.mulTo(dst, tc.val, other.val)
			assertFermatMatchesOracle(t, fmt.Sprintf("mulTo(%s,%s)", tc.name, other.name), gotMulTo, wantMul, n)

			aliasDst := append(fermat(nil), tc.val...)
			gotMulAlias := scratch.mulTo(aliasDst, aliasDst, other.val)
			assertFermatMatchesOracle(t, fmt.Sprintf("mulTo-alias(%s,%s)", tc.name, other.name), gotMulAlias, wantMul, n)

			gotMulSafe, err := scratch.MulSafe(tc.val, other.val)
			if err != nil {
				t.Fatalf("MulSafe(%s,%s) unexpected error: %v", tc.name, other.name, err)
			}
			assertFermatMatchesOracle(t, fmt.Sprintf("MulSafe(%s,%s)", tc.name, other.name), gotMulSafe, wantMul, n)
		}
	}
}

// TestSelectNegacyclicFFTParams pins root-of-unity divisibility, coefficient
// range, strict size shrinkage, and outer k=16 saturation coverage
// (REQ-PERF-09, PERF-13).
func TestSelectNegacyclicFFTParams(t *testing.T) {
	t.Parallel()

	// Rejected: too small, odd, 2*odd, or too-small power-of-two factor vs targetK.
	for _, n := range []int{-1, 0, 1, 2, 3, 5, 6, 7, 17, 18, 30, 1801, 2000} {
		if _, _, _, _, ok := selectNegacyclicFFTParams(n); ok {
			t.Errorf("selectNegacyclicFFTParams(%d) = ok, want false", n)
		}
	}

	// Accepted: small divisible sizes + realistic k=16 valueSize saturation residues.
	k16Ms := []int{1000, 1600, 3000, 10000, 16000}
	baseAccepted := []int{4, 8, 12, 16, 20, 32, 48, 64, 128, 256, 1280, 2048, 3328, 4096, 33280}
	accepted := make([]int, 0, len(baseAccepted)+len(k16Ms))
	accepted = append(accepted, baseAccepted...)
	for _, m := range k16Ms {
		accepted = append(accepted, valueSize(16, m, 2))
	}
	for _, n := range accepted {
		k, m, subN, bumpCap, ok := selectNegacyclicFFTParams(n)
		if !ok {
			t.Fatalf("selectNegacyclicFFTParams(%d) = false, want true", n)
		}
		K := 1 << k
		if k < 2 {
			t.Errorf("n=%d: k=%d < 2", n, k)
		}
		if n%K != 0 || m != n/K || m <= 0 {
			t.Errorf("n=%d: K=%d does not divide n evenly (m=%d)", n, K, m)
		}
		if (subN*_W)%K != 0 {
			t.Errorf("n=%d: subN*_W=%d not divisible by K=%d", n, subN*_W, K)
		}
		if subN*_W < 2*m*_W+int(k)+1 {
			t.Errorf("n=%d: subN*_W=%d too small for signed coefficients (need >= %d)", n, subN*_W, 2*m*_W+int(k)+1)
		}
		if subN >= n {
			t.Errorf("n=%d: subN=%d does not strictly shrink n", n, subN)
		}
		if bumpCap <= 0 {
			t.Errorf("n=%d: invalid bumpCap=%d", n, bumpCap)
		}
	}

	// Beyond fftSizeThreshold's 600 MiB bit ceiling, negacyclicTargetK must grow
	// past k=16 so asymptotic scaling stays O(n log n log log n).
	if _W == 64 {
		// 1<<24 words * 64 bits = 2^30 bits > 600<<20 bits.
		if got := negacyclicTargetK(1 << 24); got < 16 {
			t.Errorf("negacyclicTargetK(1<<24) = %d, want >= 16", got)
		}
		if got := negacyclicTargetK(1 << 28); got <= 16 {
			t.Errorf("negacyclicTargetK(1<<28) = %d, want > 16", got)
		}
	}
}

// TestFermatRecursiveDefaultProductionThreshold validates both the direct
// negacyclic path (n=2048, n=3328) and the cyclic+reduce fallback (n=1801,
// n=2000) under the unmodified production threshold (>= 1800 words)
// (REQ-PERF-09, PERF-13).
func TestFermatRecursiveDefaultProductionThreshold(t *testing.T) {
	t.Parallel()

	if thresh := getFermatRecursiveFFTThreshold(); thresh < defaultFermatRecursiveFFTThreshold {
		t.Fatalf("default recursive threshold = %d, want >= %d", thresh, defaultFermatRecursiveFFTThreshold)
	}

	cases := []struct {
		name           string
		n              int
		wantNegacyclic bool
	}{
		{"negacyclic_1792_f10b_step1", 1792, true},
		{"negacyclic_2048", 2048, true},
		{"negacyclic_3328_k16_residue", 3328, true},
		{"cyclic_1801_odd", 1801, false},
		{"cyclic_2000_low_v2", 2000, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, _, _, gotNeg := selectNegacyclicFFTParams(tc.n)
			if gotNeg != tc.wantNegacyclic {
				t.Fatalf("selectNegacyclicFFTParams(%d) = %v, want %v", tc.n, gotNeg, tc.wantNegacyclic)
			}
			verifyFermatOpsAtSize(t, tc.n, 20261204+int64(tc.n))
		})
	}
}

// TestFermatRecursiveNegacyclicAndCyclicLoweredThreshold lowers the recursive
// threshold to force both single-level and multi-level recursion (depth >= 2)
// through both the direct negacyclic path and the arbitrary-n cyclic+reduce
// fallback, cross-validating every result against math/big (REQ-PERF-09, PERF-13).
//
// Not parallel: mutates package-level fermatRecursiveFFTThresholdOverride and
// restores it in t.Cleanup.
func TestFermatRecursiveNegacyclicAndCyclicLoweredThreshold(t *testing.T) {
	setFermatRecursiveFFTThresholdOverride(8)
	t.Cleanup(func() { setFermatRecursiveFFTThresholdOverride(0) })

	// Direct negacyclic path: single-level (12, 16, 32, 64) and depth >= 2
	// multi-level recursion (48 -> subN=13 > 8; 1280 -> subN=12/24 -> negacyclic again!).
	negacyclicSizes := []int{12, 16, 20, 32, 48, 64, 128, 256, 1280}
	for _, n := range negacyclicSizes {
		t.Run(fmt.Sprintf("negacyclic_n=%d", n), func(t *testing.T) {
			_, _, subN, _, ok := selectNegacyclicFFTParams(n)
			if !ok {
				t.Fatalf("expected negacyclic path for n=%d", n)
			}
			if n == 1280 && subN <= getFermatRecursiveFFTThreshold() {
				t.Fatalf("n=1280 expected depth>=2 recursion (subN=%d <= threshold=%d)", subN, getFermatRecursiveFFTThreshold())
			}
			verifyFermatOpsAtSize(t, n, 1000+int64(n))
		})
	}

	// Arbitrary-n cyclic+reduce fallback: odd n, 2*odd, and non-shrinking edge n=5.
	cyclicSizes := []int{9, 10, 17, 18, 31, 33, 65, 127}
	for _, n := range cyclicSizes {
		t.Run(fmt.Sprintf("cyclic_n=%d", n), func(t *testing.T) {
			if _, _, _, _, ok := selectNegacyclicFFTParams(n); ok {
				t.Fatalf("expected cyclic fallback (not negacyclic) for n=%d", n)
			}
			verifyFermatOpsAtSize(t, n, 2000+int64(n))
		})
	}

	// Ultra-low threshold (1): verifies termination guard when n is too small
	// to shrink (n=2..5) plus multi-level recursion down to the base case.
	setFermatRecursiveFFTThresholdOverride(1)
	for _, n := range []int{2, 3, 4, 5, 6, 7, 8} {
		t.Run(fmt.Sprintf("termination_n=%d", n), func(t *testing.T) {
			verifyFermatOpsAtSize(t, n, 3000+int64(n))
		})
	}
	t.Run("termination_multilevel_n=64", func(t *testing.T) {
		const n = 64
		rng := rand.New(rand.NewSource(3064))
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		for i := 0; i < n; i++ {
			x[i] = big.Word(rng.Uint64())
			y[i] = big.Word(rng.Uint64())
		}
		buf := make(fermat, 8*n)
		assertFermatMatchesOracle(t, "Mul(64,threshold=1)", buf.Mul(x, y), fermatModOracle(x, y, n), n)
		assertFermatMatchesOracle(t, "Sqr(64,threshold=1)", buf.Sqr(x), fermatModOracle(x, x, n), n)
	})
}

// TestFermatNegacyclicBumpZeroFallbacks verifies that the BumpAllocator
// capacity computed by selectNegacyclicFFTParams covers the entire negacyclic
// Mul/Sqr pipeline with zero heap fallbacks (REQ-PERF-09, PERF-13).
func TestFermatNegacyclicBumpZeroFallbacks(t *testing.T) {
	t.Parallel()
	for _, n := range []int{16, 64, 256, 2048, 3328} {
		k, m, subN, bumpCap, ok := selectNegacyclicFFTParams(n)
		if !ok {
			t.Fatalf("selectNegacyclicFFTParams(%d) returned false", n)
		}
		rng := rand.New(rand.NewSource(7000 + int64(n)))
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		for i := 0; i < n; i++ {
			x[i] = big.Word(rng.Uint64())
			y[i] = big.Word(rng.Uint64())
		}
		x[n] = 1 // force normalization copy path too
		y[n] = 1

		ba := AcquireBumpAllocator(bumpCap)
		xNorm := normalizeFermatWithBump(x, ba)
		yNorm := normalizeFermatWithBump(y, ba)
		K := 1 << k
		xCoeffs := acquireNatSlice(K)
		yCoeffs := acquireNatSlice(K)
		for i := 0; i < K; i++ {
			xCoeffs[i] = nat(xNorm[i*m : (i+1)*m])
			yCoeffs[i] = nat(yNorm[i*m : (i+1)*m])
		}
		xp := Poly{K: k, M: m, A: xCoeffs}
		yp := Poly{K: k, M: m, A: yCoeffs}

		pv, err := xp.ntransformWithBump(subN, ba)
		if err != nil {
			t.Fatalf("n=%d: ntransform x failed: %v", n, err)
		}
		qv, err := yp.ntransformWithBump(subN, ba)
		if err != nil {
			pv.Release()
			t.Fatalf("n=%d: ntransform y failed: %v", n, err)
		}
		rv, err := pv.mul(&qv, ba)
		pv.Release()
		qv.Release()
		if err != nil {
			t.Fatalf("n=%d: pointwise mul failed: %v", n, err)
		}
		rp, err := rv.invNTransformWithBump(ba)
		rv.Release()
		if err != nil {
			t.Fatalf("n=%d: invNTransform failed: %v", n, err)
		}
		dst := make(fermat, n+1)
		res := recombineNegacyclicTo(dst, rp.A, m, n, subN, "Mul", ba)
		rp.Release()
		releaseNatSlice(xCoeffs)
		releaseNatSlice(yCoeffs)

		fallbacks := ba.fallbacks
		used := ba.Used()
		ReleaseBumpAllocator(ba)

		if fallbacks != 0 {
			t.Errorf("n=%d: BumpAllocator had %d heap fallbacks (used=%d, cap=%d)", n, fallbacks, used, bumpCap)
		}
		assertFermatMatchesOracle(t, fmt.Sprintf("n=%d", n), res, fermatModOracle(x, y, n), n)
	}
}

// TestFermatRecursiveADR0002PanicPropagation verifies that ADR-0002 panic
// semantics are strictly preserved when the recursive Fermat FFT path is
// active: caller preconditions panic as documented, malformed top words still
// trip the "len(z) > 2n+1" sentinel, and post-condition panics remain
// classified for re-propagation by bigfft.Mul/Sqr (ADR-0002, REQ-PERF-09, PERF-13).
//
// Not parallel: mutates package-level fermatRecursiveFFTThresholdOverride.
func TestFermatRecursiveADR0002PanicPropagation(t *testing.T) {
	setFermatRecursiveFFTThresholdOverride(12)
	t.Cleanup(func() { setFermatRecursiveFFTThresholdOverride(0) })

	t.Run("mismatched operand length still panics", func(t *testing.T) {
		defer func() {
			r := recover()
			if r != "Mul: len(x) != len(y)" {
				t.Fatalf("got panic %v, want %q", r, "Mul: len(x) != len(y)")
			}
		}()
		buf := make(fermat, 8*16)
		_ = buf.Mul(make(fermat, 17), make(fermat, 19))
	})

	t.Run("malformed top word triggers ADR-0002 sentinel len(z) > 2n+1", func(t *testing.T) {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("expected post-condition panic for malformed top words, got nil")
			}
			if !isFermatPostConditionPanic(r) {
				t.Fatalf("expected ADR-0002 post-condition sentinel, got %v", r)
			}
		}()
		// n = 32 >= smallMulThreshold so math/big produces all 2*n+2 words and
		// reduceTo enforces the ADR-0002 "len(z) > 2n+1" post-condition sentinel.
		const n = 32
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		x[n] = ^big.Word(0)
		y[n] = ^big.Word(0)
		buf := make(fermat, 8*n)
		_ = buf.Mul(x, y)
	})

	t.Run("Sqr malformed top word triggers ADR-0002 sentinel len(z) > 2n+1", func(t *testing.T) {
		defer func() {
			r := recover()
			if r == nil {
				t.Fatal("expected post-condition panic for malformed top word in Sqr, got nil")
			}
			if !isFermatPostConditionPanic(r) {
				t.Fatalf("expected ADR-0002 post-condition sentinel, got %v", r)
			}
		}()
		const n = 32
		x := make(fermat, n+1)
		x[n] = ^big.Word(0)
		buf := make(fermat, 8*n)
		_ = buf.Sqr(x)
	})

	t.Run("ntransformWithBump and invNTransformWithBump reject invalid preconditions", func(t *testing.T) {
		ba := AcquireBumpAllocator(4096)
		defer ReleaseBumpAllocator(ba)

		overflowPoly := Poly{K: 2, M: 1, A: make([]nat, 5)} // 5 > 1<<2
		if _, err := overflowPoly.ntransformWithBump(4, ba); err == nil {
			t.Fatal("expected error when len(p.A) > 1<<k")
		}

		badDivPoly := Poly{K: 8, M: 1, A: []nat{{1}}} // 3*_W = 192 (64-bit) / 96 (32-bit), not divisible by 256
		if _, err := badDivPoly.ntransformWithBump(3, ba); err == nil {
			t.Fatal("expected error when n*_W is not divisible by 1<<k")
		}

		badDivVals := PolValues{K: 8, N: 3}
		if _, err := badDivVals.invNTransformWithBump(ba); err == nil {
			t.Fatal("expected error in invNTransformWithBump when n*_W is not divisible by 1<<k")
		}
	})
}

// TestFermatRecursiveConcurrentAndExhaustedSemaphore verifies that recursive
// Fermat multiplication/squaring is race-free under concurrent load and NEVER
// deadlocks when getSemaphore() is completely exhausted (e.g. when an outer
// parallel FFT already holds every token) (REQ-PERF-09, PERF-13).
//
// Not parallel: mutates package-level fermatRecursiveFFTThresholdOverride and
// temporarily holds all tokens of getSemaphore().
func TestFermatRecursiveConcurrentAndExhaustedSemaphore(t *testing.T) {
	setFermatRecursiveFFTThresholdOverride(16)
	t.Cleanup(func() { setFermatRecursiveFFTThresholdOverride(0) })

	// Part 1: Outer bigfft.Mul / bigfft.Sqr invoking recursive fermat.Mul / Sqr
	// from parallel runPointwise workers simultaneously across multiple goroutines.
	t.Run("concurrent outer bigfft and direct fermat recursion", func(t *testing.T) {
		const workers = 6
		var wg sync.WaitGroup
		errCh := make(chan error, workers*2)

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				// Outer bigfft.Mul and bigfft.Sqr above default FFT threshold (1800 words):
				// residue size is ~20..36 words > override 16, triggering recursive fermat FFT
				// inside parallel pointwise workers!
				x := makeBigInt(900+id*2, 1900+id*17)
				y := makeBigInt(901+id*2, 1900+id*13)
				wantMul := new(big.Int).Mul(x, y)
				gotMul, err := Mul(x, y)
				if err != nil {
					errCh <- fmt.Errorf("worker %d Mul error: %w", id, err)
					return
				}
				if gotMul.Cmp(wantMul) != 0 {
					errCh <- fmt.Errorf("worker %d Mul mismatch", id)
					return
				}

				wantSqr := new(big.Int).Mul(x, x)
				gotSqr, err := Sqr(x)
				if err != nil {
					errCh <- fmt.Errorf("worker %d Sqr error: %w", id, err)
					return
				}
				if gotSqr.Cmp(wantSqr) != 0 {
					errCh <- fmt.Errorf("worker %d Sqr mismatch", id)
					return
				}

				// Direct fermat recursion on both negacyclic (64) and cyclic (33) sizes.
				for _, n := range []int{64, 33} {
					rng := rand.New(rand.NewSource(int64(5000 + id*100 + n)))
					fx := make(fermat, n+1)
					fy := make(fermat, n+1)
					for i := 0; i < n; i++ {
						fx[i] = big.Word(rng.Uint64())
						fy[i] = big.Word(rng.Uint64())
					}
					buf := make(fermat, 8*n)
					res := buf.Mul(fx, fy)
					gotInt := new(big.Int).SetBits(append([]big.Word(nil), res...))
					if gotInt.Cmp(fermatModOracle(fx, fy, n)) != 0 {
						errCh <- fmt.Errorf("worker %d direct fermat.Mul(n=%d) mismatch", id, n)
						return
					}
				}
			}(w)
		}

		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
	})

	// Part 2: Saturate every token of getSemaphore(), then run recursive
	// negacyclic and cyclic Fermat multiplications large enough to reach the
	// parallel twist/untwist/reconstruction/pointwise gates. Non-blocking
	// acquisition must degrade cleanly to sequential execution with zero deadlock.
	t.Run("exhausted semaphore never deadlocks", func(t *testing.T) {
		sem := getSemaphore()
		filled := 0
		for filling := true; filling; {
			select {
			case sem <- struct{}{}:
				filled++
			default:
				filling = false
			}
		}
		defer func() {
			for i := 0; i < filled; i++ {
				<-sem
			}
		}()

		for _, n := range []int{64, 2048, 33, 1801} {
			rng := rand.New(rand.NewSource(8000 + int64(n)))
			x := make(fermat, n+1)
			y := make(fermat, n+1)
			for i := 0; i < n; i++ {
				x[i] = big.Word(rng.Uint64())
				y[i] = big.Word(rng.Uint64())
			}
			buf := make(fermat, 8*n)
			assertFermatMatchesOracle(t, fmt.Sprintf("exhausted Mul(n=%d)", n), buf.Mul(x, y), fermatModOracle(x, y, n), n)
			assertFermatMatchesOracle(t, fmt.Sprintf("exhausted Sqr(n=%d)", n), buf.Sqr(x), fermatModOracle(x, x, n), n)
		}

		// Also run outer bigfft.Mul under both lowered recursive threshold AND
		// exhausted semaphore.
		bx := makeBigInt(701, 1900)
		by := makeBigInt(702, 1900)
		got, err := Mul(bx, by)
		if err != nil {
			t.Fatalf("outer Mul under exhausted semaphore failed: %v", err)
		}
		if got.Cmp(new(big.Int).Mul(bx, by)) != 0 {
			t.Fatal("outer Mul under exhausted semaphore mismatch")
		}
	})
}

// TestTwistUntwistParallelAndPanicSafety exercises the parallel branches of
// twistWithBump and untwistWithBump (when K*(n+1) >= reconstructionMinParallelWords),
// including exhausted-semaphore fallback and panic re-propagation releasing all
// semaphore tokens (ADR-0002, FFT-02, REQ-PERF-09, PERF-13).
//
// Not parallel: reads/fills the package-level FFT semaphore.
func TestTwistUntwistParallelAndPanicSafety(t *testing.T) {
	const (
		k = uint(7) // K = 128
		n = 512     // K*(n+1) = 65664 >= reconstructionMinParallelWords (65536), and 128 | 512*_W
	)
	K := 1 << k
	thetaShift := (n * _W) >> k

	coeffs := make([]nat, K)
	rng := rand.New(rand.NewSource(9991))
	for i := range coeffs {
		coeffs[i] = make(nat, 8)
		for j := range coeffs[i] {
			coeffs[i][j] = big.Word(rng.Uint64())
		}
	}

	t.Run("parallel round-trip matches NTransform/InvNTransform oracle", func(t *testing.T) {
		ba := AcquireBumpAllocator((2*K + 16) * (n + 1))
		defer ReleaseBumpAllocator(ba)

		// Compare ntransformWithBump + invNTransformWithBump round-trip against input.
		p := Poly{K: k, M: 8, A: coeffs}
		vals, err := p.ntransformWithBump(n, ba)
		if err != nil {
			t.Fatalf("ntransformWithBump failed: %v", err)
		}
		defer vals.Release()

		got, err := vals.invNTransformWithBump(ba)
		if err != nil {
			t.Fatalf("invNTransformWithBump failed: %v", err)
		}
		defer got.Release()

		for i := 0; i < K; i++ {
			gotInt := new(big.Int).SetBits(append([]big.Word(nil), got.A[i]...))
			wantInt := new(big.Int).SetBits(append([]big.Word(nil), coeffs[i]...))
			if gotInt.Cmp(wantInt) != 0 {
				t.Fatalf("round-trip mismatch at coeff %d", i)
			}
		}
	})

	t.Run("twistWithBump panic waits for workers and releases semaphore", func(t *testing.T) {
		ba := AcquireBumpAllocator(2 * (n + 1))
		defer ReleaseBumpAllocator(ba)

		twisted := newFermatVec(K, n)
		twisted[K-1] = make(fermat, 2) // wrong length -> Shift panics in worker
		tokenReleasedBeforePanic(t, getSemaphore(), func() {
			twistWithBump(twisted, coeffs, thetaShift, n, ba)
		})
	})

	t.Run("untwistWithBump panic waits for workers and releases semaphore", func(t *testing.T) {
		ba := AcquireBumpAllocator(2 * (n + 1))
		defer ReleaseBumpAllocator(ba)

		q := newFermatVec(K, n)
		q[K-1] = make(fermat, 2) // wrong length -> Shift panics in worker
		a := make([]nat, K)
		tokenReleasedBeforePanic(t, getSemaphore(), func() {
			untwistWithBump(a, q, k, thetaShift, n, ba)
		})
	})

	t.Run("twistWithBump zeroes trailing coefficients when len(coeffs) < K", func(t *testing.T) {
		ba := AcquireBumpAllocator(4 * (n + 1))
		defer ReleaseBumpAllocator(ba)

		short := coeffs[:K/2]
		twisted := newFermatVec(K, n)
		// Dirty trailing slots to verify twistRange clears i >= len(coeffs).
		for i := K / 2; i < K; i++ {
			twisted[i][0] = ^big.Word(0)
		}
		twistWithBump(twisted, short, thetaShift, n, ba)
		for i := K / 2; i < K; i++ {
			for j, w := range twisted[i] {
				if w != 0 {
					t.Fatalf("twisted[%d][%d] = %#x, want 0", i, j, w)
				}
			}
		}
	})
}

// TestFermatNegacyclicUnitMinusOneCoeff constructs P(X) = X^(K'-1) so that
// P(X)^2 mod (X^K'+1) = -X^(K'-2), deterministically producing a sub-Fermat
// residue equal to 2^(subN*_W) (c[subN] == 1) and exercising extractSignedCoeff's
// c[subN] != 0 branch (REQ-PERF-09, PERF-13).
//
// Not parallel: mutates package-level fermatRecursiveFFTThresholdOverride.
func TestFermatNegacyclicUnitMinusOneCoeff(t *testing.T) {
	setFermatRecursiveFFTThresholdOverride(8)
	t.Cleanup(func() { setFermatRecursiveFFTThresholdOverride(0) })

	for _, n := range []int{16, 32, 64, 256} {
		k, m, _, _, ok := selectNegacyclicFFTParams(n)
		if !ok {
			t.Fatalf("selectNegacyclicFFTParams(%d) = false", n)
		}
		K := 1 << k
		x := make(fermat, n+1)
		x[(K-1)*m] = 1 // P(X) = X^(K'-1) => P(X)^2 ≡ -X^(K'-2)

		buf := make(fermat, 8*n)
		want := fermatModOracle(x, x, n)
		assertFermatMatchesOracle(t, fmt.Sprintf("Sqr(X^(K-1),n=%d)", n), buf.Sqr(x), want, n)
		assertFermatMatchesOracle(t, fmt.Sprintf("Mul(X^(K-1),n=%d)", n), buf.Mul(x, x), want, n)
	}
}

// BenchmarkFermatRecursiveVsKaratsuba measures recursive negacyclic FFT against
// math/big Karatsuba in fermat.Mul and fermat.Sqr for large Fermat residues
// (n >= 2048 words, representative of outer k=16 saturation) (REQ-PERF-09, PERF-13).
func BenchmarkFermatRecursiveVsKaratsuba(b *testing.B) {
	for _, n := range []int{768, 1024, 1280, 1536, 1792, 2048, 3328, 8192, 16384} {
		rng := rand.New(rand.NewSource(42 + int64(n)))
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		for i := 0; i < n; i++ {
			x[i] = big.Word(rng.Uint64())
			y[i] = big.Word(rng.Uint64())
		}

		b.Run(fmt.Sprintf("n=%d/RecursiveFFT/Mul", n), func(b *testing.B) {
			setFermatRecursiveFFTThresholdOverride(512)
			defer setFermatRecursiveFFTThresholdOverride(0)
			buf := make(fermat, 2*n+2)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Mul(x, y)
			}
		})

		b.Run(fmt.Sprintf("n=%d/Karatsuba/Mul", n), func(b *testing.B) {
			setFermatRecursiveFFTThresholdOverride(1 << 20)
			defer setFermatRecursiveFFTThresholdOverride(0)
			buf := make(fermat, 2*n+2)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Mul(x, y)
			}
		})

		b.Run(fmt.Sprintf("n=%d/RecursiveFFT/Sqr", n), func(b *testing.B) {
			setFermatRecursiveFFTThresholdOverride(512)
			defer setFermatRecursiveFFTThresholdOverride(0)
			buf := make(fermat, 2*n+2)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Sqr(x)
			}
		})

		b.Run(fmt.Sprintf("n=%d/Karatsuba/Sqr", n), func(b *testing.B) {
			setFermatRecursiveFFTThresholdOverride(1 << 20)
			defer setFermatRecursiveFFTThresholdOverride(0)
			buf := make(fermat, 2*n+2)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Sqr(x)
			}
		})
	}
}
