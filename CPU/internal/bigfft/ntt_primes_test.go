package bigfft

import (
	"math/big"
	"testing"
)

func bigU64(v uint64) *big.Int {
	return new(big.Int).SetUint64(v)
}

func TestNTTPrimesAndPrimitiveRoots(t *testing.T) {
	t.Parallel()

	for idx, spec := range nttPrimes {
		pBig := bigU64(spec.p)
		if !pBig.ProbablyPrime(40) {
			t.Fatalf("prime %d (%#x) failed primality check", idx, spec.p)
		}
		pm1 := spec.p - 1
		if pm1&(uint64(1)<<spec.v2-1) != 0 {
			t.Fatalf("prime %d: p-1 not divisible by 2^%d", idx, spec.v2)
		}
		if pm1%3 != 0 || pm1%5 != 0 {
			t.Fatalf("prime %d: p-1 not divisible by 3 and 5", idx)
		}

		// Verify primitive roots of order 2^32, 3, and 5.
		w2 := nttPowMod(spec.g, pm1>>32, idx)
		if nttPowMod(w2, 1<<32, idx) != 1 {
			t.Fatalf("prime %d: w_(2^32)^(2^32) != 1", idx)
		}
		if nttPowMod(w2, 1<<31, idx) != spec.p-1 {
			t.Fatalf("prime %d: w_(2^32)^(2^31) != -1", idx)
		}

		w3 := nttPowMod(spec.g, pm1/3, idx)
		if w3 == 1 || nttPowMod(w3, 3, idx) != 1 {
			t.Fatalf("prime %d: invalid primitive 3rd root %#x", idx, w3)
		}

		w5 := nttPowMod(spec.g, pm1/5, idx)
		if w5 == 1 || nttPowMod(w5, 5, idx) != 1 {
			t.Fatalf("prime %d: invalid primitive 5th root %#x", idx, w5)
		}

		// Verify invMod round-trip.
		invG := nttInvMod(spec.g, idx)
		if got := nttMulModStd(spec.g, invG, idx); got != 1 {
			t.Fatalf("prime %d: g * inv(g) = %#x, want 1", idx, got)
		}
	}
}

func TestNTTModularArithmeticBoundaryValues(t *testing.T) {
	t.Parallel()

	p1Big := bigU64(nttP1)
	p2Big := bigU64(nttP2)
	p3Big := bigU64(nttP3)

	// Verify Montgomery constants for p2 and p3.
	rBig := new(big.Int).Lsh(big.NewInt(1), 64)
	r2Big := new(big.Int).Lsh(big.NewInt(1), 128)
	if got := new(big.Int).Mod(rBig, p2Big).Uint64(); got != r1P2 {
		t.Fatalf("r1P2 = %#x, want %#x", r1P2, got)
	}
	if got := new(big.Int).Mod(r2Big, p2Big).Uint64(); got != r2P2 {
		t.Fatalf("r2P2 = %#x, want %#x", r2P2, got)
	}
	if got := new(big.Int).Mod(rBig, p3Big).Uint64(); got != r1P3 {
		t.Fatalf("r1P3 = %#x, want %#x", r1P3, got)
	}
	if got := new(big.Int).Mod(r2Big, p3Big).Uint64(); got != r2P3 {
		t.Fatalf("r2P3 = %#x, want %#x", r2P3, got)
	}
	p2Val, p2NInvVal := nttP2, nttP2NInv
	if p2Val*p2NInvVal != ^uint64(0) {
		t.Fatalf("p2 * p2NInv = %#x, want -1 mod 2^64", p2Val*p2NInvVal)
	}
	p3Val, p3NInvVal := nttP3, nttP3NInv
	if p3Val*p3NInvVal != ^uint64(0) {
		t.Fatalf("p3 * p3NInv = %#x, want -1 mod 2^64", p3Val*p3NInvVal)
	}

	fixedVals := [...]uint64{
		0, 1, 2, 3, 7, 19,
		(1 << 32) - 1, 1 << 32, (1 << 32) + 1,
		(1 << 40) - 1, 1 << 40, (1 << 40) + 1,
		(1 << 63) - 1, 1 << 63,
		nttP2 - 2, nttP2 - 1, nttP2,
		nttP3 - 2, nttP3 - 1, nttP3,
		nttP1 - 2, nttP1 - 1, nttP1,
		^uint64(0) - 1, ^uint64(0),
	}
	rawVals := make([]uint64, 0, len(fixedVals)+32)
	rawVals = append(rawVals, fixedVals[:]...)

	// Add pseudo-random mix.
	state := uint64(0x9e3779b97f4a7c15)
	for range 32 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		rawVals = append(rawVals, state)
	}

	for _, rawA := range rawVals {
		a1 := nttReduceWord(rawA, nttP1)
		a2 := nttReduceWord(rawA, nttP2)
		a3 := nttReduceWord(rawA, nttP3)
		if a1 != new(big.Int).Mod(bigU64(rawA), p1Big).Uint64() {
			t.Fatalf("reduce p1(%#x) mismatch", rawA)
		}
		if a2 != new(big.Int).Mod(bigU64(rawA), p2Big).Uint64() {
			t.Fatalf("reduce p2(%#x) mismatch", rawA)
		}
		if a3 != new(big.Int).Mod(bigU64(rawA), p3Big).Uint64() {
			t.Fatalf("reduce p3(%#x) mismatch", rawA)
		}
		if fromMontP3(toMontP3(rawA)) != a3 {
			t.Fatalf("MontP3 round-trip failed for %#x", rawA)
		}

		for _, rawB := range rawVals {
			b1 := nttReduceWord(rawB, nttP1)
			b2 := nttReduceWord(rawB, nttP2)
			b3 := nttReduceWord(rawB, nttP3)

			// Add/Sub mod p1, p2, p3.
			checkAddSub := func(a, b, p uint64, pBig *big.Int) {
				wantAdd := new(big.Int).Mod(new(big.Int).Add(bigU64(a), bigU64(b)), pBig).Uint64()
				if got := nttAddMod(a, b, p); got != wantAdd {
					t.Fatalf("nttAddMod(%#x,%#x,%#x) = %#x, want %#x", a, b, p, got, wantAdd)
				}
				wantSub := new(big.Int).Mod(new(big.Int).Add(new(big.Int).Sub(bigU64(a), bigU64(b)), pBig), pBig).Uint64()
				if got := nttSubMod(a, b, p); got != wantSub {
					t.Fatalf("nttSubMod(%#x,%#x,%#x) = %#x, want %#x", a, b, p, got, wantSub)
				}
			}
			checkAddSub(a1, b1, nttP1, p1Big)
			checkAddSub(a2, b2, nttP2, p2Big)
			checkAddSub(a3, b3, nttP3, p3Big)

			// Mul mod p1 (Goldilocks).
			wantP1 := new(big.Int).Mod(new(big.Int).Mul(bigU64(a1), bigU64(b1)), p1Big).Uint64()
			if got := mulModP1Goldilocks(a1, b1); got != wantP1 {
				t.Fatalf("mulModP1Goldilocks(%#x,%#x) = %#x, want %#x", a1, b1, got, wantP1)
			}

			// Mul mod p2 (Solinas and Montgomery).
			wantP2 := new(big.Int).Mod(new(big.Int).Mul(bigU64(a2), bigU64(b2)), p2Big).Uint64()
			if got := mulModP2Solinas(a2, b2); got != wantP2 {
				t.Fatalf("mulModP2Solinas(%#x,%#x) = %#x, want %#x", a2, b2, got, wantP2)
			}
			m2a := mulMontP2(a2, r2P2)
			m2b := mulMontP2(b2, r2P2)
			if got := mulMontP2(mulMontP2(m2a, m2b), 1); got != wantP2 {
				t.Fatalf("mulMontP2(%#x,%#x) = %#x, want %#x", a2, b2, got, wantP2)
			}

			// Mul mod p3 (Montgomery).
			wantP3 := new(big.Int).Mod(new(big.Int).Mul(bigU64(a3), bigU64(b3)), p3Big).Uint64()
			if got := fromMontP3(mulMontP3(toMontP3(a3), toMontP3(b3))); got != wantP3 {
				t.Fatalf("mulMontP3(%#x,%#x) = %#x, want %#x", a3, b3, got, wantP3)
			}
		}
	}
}

func TestGarner192ReconstructionAndCarry(t *testing.T) {
	t.Parallel()

	p1Big := bigU64(nttP1)
	p2Big := bigU64(nttP2)
	p3Big := bigU64(nttP3)
	p12Big := new(big.Int).Mul(p1Big, p2Big)
	mBig := new(big.Int).Mul(p12Big, p3Big)

	// Verify Garner constants.
	if got := new(big.Int).ModInverse(p1Big, p2Big).Uint64(); got != p1InvP2 {
		t.Fatalf("p1InvP2 = %#x, want %#x", p1InvP2, got)
	}
	if got := new(big.Int).Mod(p1Big, p3Big).Uint64(); got != p1ModP3 {
		t.Fatalf("p1ModP3 = %#x, want %#x", p1ModP3, got)
	}
	if got := new(big.Int).ModInverse(p12Big, p3Big).Uint64(); got != p12InvP3 {
		t.Fatalf("p12InvP3 = %#x, want %#x", p12InvP3, got)
	}

	// Build test values: 0, 1, p1, p1*p2, M-1, and saturated convolution sums N*(2^64-1)^2.
	maxU64 := new(big.Int).SetUint64(^uint64(0))
	maxU64Sq := new(big.Int).Mul(maxU64, maxU64)
	satConv := new(big.Int).Mul(big.NewInt(1<<30), maxU64Sq)
	values := []*big.Int{
		big.NewInt(0),
		big.NewInt(1),
		new(big.Int).Sub(p1Big, big.NewInt(1)),
		new(big.Int).Set(p1Big),
		new(big.Int).Sub(p12Big, big.NewInt(1)),
		new(big.Int).Set(p12Big),
		new(big.Int).Sub(mBig, big.NewInt(1)),
		satConv,
		new(big.Int).Set(satConv),
		new(big.Int).Sub(mBig, big.NewInt(1)),
	}

	// Single-element exact Garner check against M-1 and boundaries.
	for idx, v := range values {
		r1 := []uint64{new(big.Int).Mod(v, p1Big).Uint64()}
		r2 := []uint64{new(big.Int).Mod(v, p2Big).Uint64()}
		r3 := []uint64{new(big.Int).Mod(v, p3Big).Uint64()}
		x2 := make([]uint64, 1)
		garnerStage1X2(x2, r1, r2)
		cLo, cHi := garnerCarryPass1Chunk(r1, x2, r3)

		// Reconstruct cHi*2^128 + cLo*2^64 + r1[0].
		got := new(big.Int).Lsh(bigU64(cHi), 128)
		got.Add(got, new(big.Int).Lsh(bigU64(cLo), 64))
		got.Add(got, bigU64(r1[0]))
		if got.Cmp(v) != 0 {
			t.Fatalf("case %d: Garner got %s, want %s", idx, got.Text(16), v.Text(16))
		}
	}

	// Multi-element carry chain check: sum_{i} values[i] * 2^(64*i).
	n := len(values)
	r1 := make([]uint64, n)
	r2 := make([]uint64, n)
	r3 := make([]uint64, n)
	want := new(big.Int)
	for i, v := range values {
		r1[i] = new(big.Int).Mod(v, p1Big).Uint64()
		r2[i] = new(big.Int).Mod(v, p2Big).Uint64()
		r3[i] = new(big.Int).Mod(v, p3Big).Uint64()
		term := new(big.Int).Lsh(v, uint(64*i))
		want.Add(want, term)
	}
	x2 := make([]uint64, n)
	garnerStage1X2(x2, r1, r2)
	cLo, cHi := garnerCarryPass1Chunk(r1, x2, r3)

	got := new(big.Int)
	for i, w := range r1 {
		got.Add(got, new(big.Int).Lsh(bigU64(w), uint(64*i)))
	}
	got.Add(got, new(big.Int).Lsh(bigU64(cLo), uint(64*n)))
	got.Add(got, new(big.Int).Lsh(bigU64(cHi), uint(64*(n+1))))
	if got.Cmp(want) != 0 {
		t.Fatalf("multi-word Garner mismatch:\n got=%s\nwant=%s", got.Text(16), want.Text(16))
	}
}

func TestNext5Smooth(t *testing.T) {
	t.Parallel()

	cases := []struct {
		minLen int
		wantN  int
		wantR0 int
		wantK  uint
	}{
		{0, 1024, 1, 10},
		{1, 1024, 1, 10},
		{1024, 1024, 1, 10},
		{1025, 2048, 1, 11},
		{2049, 3072, 3, 10},
		{3072, 3072, 3, 10},
		{3073, 4096, 1, 12},
		{4097, 5120, 5, 10},
		{5120, 5120, 5, 10},
		{5121, 6144, 3, 11},
		{12289, 16384, 1, 14},
		{40961, 49152, 3, 14},
		{65537, 81920, 5, 14},
		{542_376_496, 5 << 27, 5, 27},
		{1_084_752_991, 5 << 28, 5, 28},
	}

	for _, tc := range cases {
		n, r0, k := next5Smooth(tc.minLen)
		if n != tc.wantN || r0 != tc.wantR0 || k != tc.wantK {
			t.Errorf("next5Smooth(%d) = (%d, %d, %d), want (%d, %d, %d)",
				tc.minLen, n, r0, k, tc.wantN, tc.wantR0, tc.wantK)
		}
		if n != r0<<k || n < tc.minLen {
			t.Errorf("next5Smooth(%d) invariant failed: n=%d r0=%d k=%d", tc.minLen, n, r0, k)
		}
	}
}

func TestNTTRowRoundTripRadix135(t *testing.T) {
	t.Parallel()

	// Verify exact RowForward -> RowInverse == C * input for r0 in {1, 3, 5}
	// and all 3 primes (covering Radix-2, Radix-4, SmallStages, Radix-3, Radix-5).
	lengths := [][3]int{
		{1024, 1, 10},
		{2048, 1, 11},
		{3072, 3, 10},
		{6144, 3, 11},
		{5120, 5, 10},
		{10240, 5, 11},
	}
	for _, cfg := range lengths {
		n, r0, k := cfg[0], cfg[1], uint(cfg[2])
		for primeIdx := range 3 {
			plan := newNTTPlan(n, r0, k, primeIdx)
			p := nttPrimes[primeIdx].p
			orig := make([]uint64, plan.cols)
			row := make([]uint64, plan.cols)
			for j := range orig {
				v := nttReduceWord(uint64(j*1315423911+17+primeIdx), p)
				orig[j] = v
				row[j] = nttToDomain(v, primeIdx)
			}
			nttRowForward(row, plan)
			nttRowInverse(row, plan)

			invC := nttInvMod(uint64(plan.cols), primeIdx)
			for j, gotDom := range row {
				got := nttScaleOne(gotDom, invC, primeIdx)
				if got != orig[j] {
					t.Fatalf("row round-trip (n=%d r0=%d k=%d p=%d) idx %d: got %#x, want %#x",
						n, r0, k, primeIdx, j, got, orig[j])
				}
			}

			// Also verify full-matrix parallel nttRowForwardL2 -> nttRowInverseL2.
			if n == 5120 && primeIdx == nttPrime1 {
				mat := make([]uint64, plan.n)
				for r := range plan.rows {
					copy(mat[r*plan.cols:], orig)
				}
				nttRowForwardL2(mat, plan)
				nttRowInverseL2(mat, plan)
				for r := range plan.rows {
					for j := range plan.cols {
						got := nttScaleOne(mat[r*plan.cols+j], invC, primeIdx)
						if got != orig[j] {
							t.Fatalf("matrix row round-trip r=%d j=%d: got %#x, want %#x", r, j, got, orig[j])
						}
					}
				}
			}
		}
	}
}
