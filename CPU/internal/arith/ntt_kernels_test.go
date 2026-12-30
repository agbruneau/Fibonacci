package arith

import (
	"math/big"
	"math/bits"
	"math/rand"
	"slices"
	"testing"
)

func isFiveSmooth(n int) bool {
	if n <= 0 {
		return false
	}
	for _, f := range []int{2, 3, 5} {
		for n%f == 0 {
			n /= f
		}
	}
	return n == 1
}

func TestNTTPrimesAndNext5Smooth(t *testing.T) {
	t.Parallel()

	// Verify prime constants and primitive roots orders.
	primes := [3]uint64{nttP1, nttP2, nttP3}
	eps := [3]uint64{nttEps1, nttEps2, nttEps3}
	roots := [3]uint64{nttG1, nttG2, nttG3}
	for i := range 3 {
		if ^primes[i]+1 != eps[i] {
			t.Fatalf("prime[%d] eps mismatch: %#x vs %#x", i, ^primes[i]+1, eps[i])
		}
		// (p-1) must be divisible by 2^24 at minimum for large NTTs.
		if bits.TrailingZeros64(primes[i]-1) < 24 {
			t.Fatalf("prime[%d] insufficient 2-adicity: %d", i, bits.TrailingZeros64(primes[i]-1))
		}
		if nttPowMod(roots[i], primes[i]-1, i) != 1 {
			t.Fatalf("root[%d] Fermat check failed", i)
		}
	}

	// Verify Montgomery identity for P3: mont(a, b) * R == a * b mod P3.
	a, b := uint64(0x123456789abcdef0), uint64(0xfedcba9876543210)%nttP3
	aMont := nttMulMontP3(a%nttP3, nttP3R2)
	bMont := nttMulMontP3(b, nttP3R2)
	abMont := nttMulMontP3(aMont, bMont)
	ab := nttMulMontP3(abMont, 1)
	wantAB := nttMulModStd(a%nttP3, b, nttPrime3)
	if ab != wantAB {
		t.Fatalf("Montgomery P3 roundtrip = %#x, want %#x", ab, wantAB)
	}

	// Verify CRT constants.
	if nttMulModStd(nttP1%nttP2, nttP1InvP2, nttPrime2) != 1 {
		t.Fatal("nttP1InvP2 check failed")
	}
	p12ModP3 := nttMulModStd(nttP1%nttP3, nttP2%nttP3, nttPrime3)
	p12Inv := nttMulMontP3(nttP12InvP3Mont, 1)
	if nttMulModStd(p12ModP3, p12Inv, nttPrime3) != 1 {
		t.Fatal("nttP12InvP3Mont check failed")
	}

	// Verify nttNext5Smooth monotonicity and 5-smoothness.
	prev := 0
	for _, minLen := range []int{1, 2, 3, 4, 7, 17, 65, 1000, 16385, 100_000} {
		got, _, _ := nttNext5Smooth(minLen)
		if got < minLen || got < prev || !isFiveSmooth(got) {
			t.Fatalf("nttNext5Smooth(%d) = %d (prev=%d)", minLen, got, prev)
		}
		prev = got
	}
}

func TestNTTKernelsParity20(t *testing.T) {
	t.Parallel()
	native := NewEngine(EngineConfig{Workers: 2, ForcePureGo: false})
	defer native.Close()
	pure := NewEngine(EngineConfig{Workers: 2, ForcePureGo: true})
	defer pure.Close()

	primes := [3]uint64{nttP1, nttP2, nttP3}
	roots := [3]uint64{nttG1, nttG2, nttG3}
	rng := rand.New(rand.NewSource(1337))

	for pIdx := range 3 {
		p := primes[pIdx]
		g := roots[pIdx]
		toDomain := func(v uint64) uint64 {
			if pIdx == 2 {
				return nttMulMontP3(v%p, nttP3R2)
			}
			return v % p
		}

		// 1-6: Pointwise Sqr & Mul across lengths 0, 1, 2, 3, 7, 17, 64.
		for _, n := range []int{0, 1, 2, 3, 7, 17, 64} {
			a0 := make([]uint64, n)
			b0 := make([]uint64, n)
			for i := range n {
				a0[i] = toDomain(rng.Uint64())
				b0[i] = toDomain(rng.Uint64())
			}
			if n >= 2 {
				a0[0] = toDomain(p - 1)
				a0[1] = 0
			}
			aNat := slices.Clone(a0)
			aPure := slices.Clone(a0)
			native.nttPointwiseSqr(pIdx, aNat)
			pure.nttPointwiseSqr(pIdx, aPure)
			if !slices.Equal(aNat, aPure) {
				t.Fatalf("pIdx=%d n=%d pointwiseSqr parity mismatch", pIdx, n)
			}

			mNat := slices.Clone(a0)
			mPure := slices.Clone(a0)
			native.nttPointwiseMul(pIdx, mNat, b0)
			pure.nttPointwiseMul(pIdx, mPure, b0)
			if !slices.Equal(mNat, mPure) {
				t.Fatalf("pIdx=%d n=%d pointwiseMul parity mismatch", pIdx, n)
			}
		}

		// 7-12: DIF & DIT Small4 roundtrip and parity.
		w4 := nttPowMod(g, (p-1)/4, pIdx)
		w4Inv := nttInvMod(w4, pIdx)
		if pIdx == 2 {
			w4 = nttMulMontP3(w4, nttP3R2)
			w4Inv = nttMulMontP3(w4Inv, nttP3R2)
		}
		orig4 := make([]uint64, 16)
		for i := range orig4 {
			orig4[i] = rng.Uint64() % p
		}
		nat4 := slices.Clone(orig4)
		pur4 := slices.Clone(orig4)
		native.nttDIFSmall4(pIdx, nat4, w4)
		pure.nttDIFSmall4(pIdx, pur4, w4)
		if !slices.Equal(nat4, pur4) {
			t.Fatalf("pIdx=%d difSmall4 parity mismatch", pIdx)
		}
		native.nttDITSmall4(pIdx, nat4, w4Inv)
		pure.nttDITSmall4(pIdx, pur4, w4Inv)
		if !slices.Equal(nat4, pur4) {
			t.Fatalf("pIdx=%d ditSmall4 parity mismatch", pIdx)
		}
		inv4 := nttInvMod(4, pIdx)
		for i := range orig4 {
			if nttMulModStd(nat4[i], inv4, pIdx) != orig4[i] {
				t.Fatalf("pIdx=%d small4 roundtrip mismatch at %d", pIdx, i)
			}
		}

		// 13-18: DIF & DIT Radix4 Stage parity and roundtrip (step = 4, N = 32).
		step := 4
		n := 32
		w := nttPowMod(g, (p-1)/uint64(4*step), pIdx)
		wInv := nttInvMod(w, pIdx)
		tw1, tw2, tw3 := make([]uint64, step), make([]uint64, step), make([]uint64, step)
		itw1, itw2, itw3 := make([]uint64, step), make([]uint64, step), make([]uint64, step)
		cur, icur := uint64(1), uint64(1)
		for j := range step {
			v1, v2, v3 := cur, nttMulModStd(cur, cur, pIdx), nttMulModStd(cur, nttMulModStd(cur, cur, pIdx), pIdx)
			iv1, iv2, iv3 := icur, nttMulModStd(icur, icur, pIdx), nttMulModStd(icur, nttMulModStd(icur, icur, pIdx), pIdx)
			if pIdx == 2 {
				v1, v2, v3 = nttMulMontP3(v1, nttP3R2), nttMulMontP3(v2, nttP3R2), nttMulMontP3(v3, nttP3R2)
				iv1, iv2, iv3 = nttMulMontP3(iv1, nttP3R2), nttMulMontP3(iv2, nttP3R2), nttMulMontP3(iv3, nttP3R2)
			}
			tw1[j], tw2[j], tw3[j] = v1, v2, v3
			itw1[j], itw2[j], itw3[j] = iv1, iv2, iv3
			cur = nttMulModStd(cur, w, pIdx)
			icur = nttMulModStd(icur, wInv, pIdx)
		}
		origR := make([]uint64, n)
		for i := range origR {
			origR[i] = rng.Uint64() % p
		}
		natR := slices.Clone(origR)
		purR := slices.Clone(origR)
		native.nttDIFRadix4(pIdx, natR, step, tw1, tw2, tw3, w4)
		pure.nttDIFRadix4(pIdx, purR, step, tw1, tw2, tw3, w4)
		if !slices.Equal(natR, purR) {
			t.Fatalf("pIdx=%d difRadix4 parity mismatch", pIdx)
		}
		native.nttDITRadix4(pIdx, natR, step, itw1, itw2, itw3, w4Inv)
		pure.nttDITRadix4(pIdx, purR, step, itw1, itw2, itw3, w4Inv)
		if !slices.Equal(natR, purR) {
			t.Fatalf("pIdx=%d ditRadix4 parity mismatch", pIdx)
		}
		for i := range origR {
			if nttMulModStd(natR[i], inv4, pIdx) != origR[i] {
				t.Fatalf("pIdx=%d radix4 roundtrip mismatch at %d", pIdx, i)
			}
		}
	}

	// 19-20: Garner Stage 1 & Carry Pass 1 parity + CRT correctness against math/big.
	const garLen = 17
	r1 := make([]uint64, garLen)
	r2 := make([]uint64, garLen)
	r3 := make([]uint64, garLen)
	for i := range garLen {
		r1[i] = rng.Uint64() % nttP1
		r2[i] = rng.Uint64() % nttP2
		r3[i] = rng.Uint64() % nttP3
	}
	x2Nat := make([]uint64, garLen)
	x2Pur := make([]uint64, garLen)
	native.garnerStage1(x2Nat, r1, r2)
	pure.garnerStage1(x2Pur, r1, r2)
	if !slices.Equal(x2Nat, x2Pur) {
		t.Fatal("garnerStage1 parity mismatch")
	}

	c1Nat := slices.Clone(r1)
	c1Pur := slices.Clone(r1)
	clo1, chi1 := native.garnerCarry1(c1Nat, x2Nat, r3, 0x1234, 0x5678)
	clo2, chi2 := pure.garnerCarry1(c1Pur, x2Pur, r3, 0x1234, 0x5678)
	if clo1 != clo2 || chi1 != chi2 || !slices.Equal(c1Nat, c1Pur) {
		t.Fatal("garnerCarry1 parity mismatch")
	}

	// Zero-carry Garner check against exact math/big CRT congruences mod P1, P2, and P3.
	z1 := slices.Clone(r1)
	clo, chi := native.garnerCarry1(z1, x2Nat, r3, 0, 0)
	fullOut := append(append([]uint64(nil), z1...), clo, chi)
	rebuilt := natToBig(Nat(fullOut))
	radix := new(big.Int).Lsh(big.NewInt(1), 64)
	crtChecks := []struct {
		name string
		p    uint64
		res  []uint64
	}{
		{"P1", nttP1, r1},
		{"P2", nttP2, r2},
		{"P3", nttP3, r3},
	}
	for _, tc := range crtChecks {
		bigP := new(big.Int).SetUint64(tc.p)
		want := new(big.Int)
		for i := len(tc.res) - 1; i >= 0; i-- {
			want.Mul(want, radix)
			want.Add(want, new(big.Int).SetUint64(tc.res[i]))
			want.Mod(want, bigP)
		}
		got := new(big.Int).Mod(rebuilt, bigP)
		if got.Cmp(want) != 0 {
			t.Fatalf("garner CRT congruence mod %s mismatch: got=%s want=%s", tc.name, got, want)
		}
	}
}
