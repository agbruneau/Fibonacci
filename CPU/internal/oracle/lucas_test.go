package oracle

import (
	"crypto/ed25519"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"testing"
)

func iterFibLucasBig(n uint64) (fib, lucas *big.Int) {
	fa, fb := big.NewInt(0), big.NewInt(1)
	la, lb := big.NewInt(2), big.NewInt(1)
	if n == 0 {
		return fa, la
	}
	if n == 1 {
		return fb, lb
	}
	tmp := new(big.Int)
	for i := uint64(2); i <= n; i++ {
		tmp.Add(fa, fb)
		fa.Set(fb)
		fb.Set(tmp)
		tmp.Add(la, lb)
		la.Set(lb)
		lb.Set(tmp)
	}
	return fb, lb
}

func bigIntBoundaryLimbs(val *big.Int) (low, top []uint64) {
	if val.Sign() == 0 {
		return []uint64{}, []uint64{}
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
	win := min(totalLimbs, boundaryLimbWindow)
	return append([]uint64(nil), all[:win]...), append([]uint64(nil), all[totalLimbs-win:]...)
}

func makeValidV12TestCert(t *testing.T, n uint64, seq string, withMerkle bool) *TitanCertificate {
	t.Helper()
	fibVal, lucasVal := iterFibLucasBig(n)
	primes, err := DrawChallengePrimes(DefaultChallengePrimes)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}

	zero := uint64(0)
	okTrue := true
	lucasBitlen := ExactBitlenLucas(n)
	lucasLimbs := limbsCount(lucasBitlen)
	lLow, lTop := bigIntBoundaryLimbs(lucasVal)
	lRes := make([]uint64, len(primes))
	for i, p := range primes {
		lRes[i] = FastDoublingLucasModUint64(n, p)
	}

	cert := &TitanCertificate{
		CertVersion:         CertVersionV12,
		ProtocolVersion:     ProtocolVersion,
		Engine:              "cpu-fast",
		Regime:              "INPROC",
		N:                   n,
		SciPrecision:        7,
		ParentCassiniOK:     true,
		StepModOK:           true,
		ChallengePrimes:     primes,
		PeakDiskBytes:       &zero,
		RAMPeakBytes:        &zero,
		ElapsedMS:           &zero,
		LocalCUCost:         &zero,
		Sequence:            seq,
		LucasBitlen:         lucasBitlen,
		LucasLimbs:          lucasLimbs,
		LUCCSHA256:          strings.Repeat("a", 64),
		LucasBoundarySHA256: lucasBoundarySHA256(n, lucasBitlen, lucasLimbs, lLow, lTop),
		LucasLowLimbs:       lLow,
		LucasTopLimbs:       lTop,
		LucasSci:            "1.000000e+00",
		LucasResidues:       lRes,
		LucasIdentityOK:     &okTrue,
	}
	if withMerkle {
		cert.MerkleChunkBytes = 16 << 20
		cert.LucasMerkleRootSHA256 = strings.Repeat("e", 64)
	}

	if seq == SequencePair {
		fBitlen := ExactBitlen(n)
		fLimbs := limbsCount(fBitlen)
		fLow, fTop := bigIntBoundaryLimbs(fibVal)
		fRes := make([]uint64, len(primes))
		for i, p := range primes {
			fRes[i], _ = FastDoublingModUint64(n, p)
		}
		cert.Bitlen = fBitlen
		cert.Limbs = fLimbs
		cert.FIBCSHA256 = strings.Repeat("b", 64)
		cert.BoundarySHA256 = boundarySHA256(n, fBitlen, fLimbs, fLow, fTop)
		cert.LowLimbs = fLow
		cert.TopLimbs = fTop
		cert.Sci = "1.000000e+00"
		cert.Residues = fRes
		if withMerkle {
			cert.MerkleRootSHA256 = strings.Repeat("f", 64)
		}
	}

	if err := SealCert(cert); err != nil {
		t.Fatalf("SealCert(v1.2 %s n=%d): %v", seq, n, err)
	}
	return cert
}

func TestExactBitlenLucasAndLargeConvergents(t *testing.T) {
	t.Parallel()

	// Exact verification against iterative L(n) for all n in [0, 1500].
	a, b := big.NewInt(2), big.NewInt(1)
	if ExactBitlenLucas(0) != 2 {
		t.Fatalf("ExactBitlenLucas(0) = %d, want 2", ExactBitlenLucas(0))
	}
	if ExactBitlenLucas(1) != 1 {
		t.Fatalf("ExactBitlenLucas(1) = %d, want 1", ExactBitlenLucas(1))
	}
	tmp := new(big.Int)
	for n := uint64(2); n <= 1500; n++ {
		tmp.Add(a, b)
		a.Set(b)
		b.Set(tmp)
		got := ExactBitlenLucas(n)
		want := uint64(b.BitLen())
		if got != want {
			t.Fatalf("ExactBitlenLucas(%d) = %d, want %d", n, got, want)
		}
	}

	// Convergents of log2(phi) and milestone indices up to MaxSupportedIndex.
	initBinetConstants()
	milestones := []uint64{
		92, 93, 1_000_000, 10_000_000_000, 100_000_000_000,
		1_792_876_983_842_770_837, MaxSupportedIndex,
	}
	for _, n := range milestones {
		nFloat := new(big.Float).SetPrec(binetPrec).SetUint64(n)
		prod := new(big.Float).SetPrec(binetPrec).Mul(nFloat, log2PhiConst)
		floorVal, _ := prod.Uint64()
		want := floorVal + 1
		if got := ExactBitlenLucas(n); got != want {
			t.Errorf("ExactBitlenLucas(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestLucasModularAndPellOracle(t *testing.T) {
	t.Parallel()

	if got := FastDoublingLucasModUint64(10, 1); got != 0 {
		t.Fatalf("mod 1 = %d, want 0", got)
	}
	if got := FastDoublingLucasMod2Pow64W(10, 0); len(got) != 0 {
		t.Fatalf("words=0 expected empty, got %v", got)
	}
	if CheckPellIdentityMod(0, 0, 2, 1) {
		t.Fatal("expected CheckPellIdentityMod(p=1) == false")
	}

	primes := []uint64{2, 3, 5, 1_000_000_007, StepWitnessPrimeM1, StepWitnessPrimeM2}
	for _, n := range []uint64{0, 1, 2, 3, 10, 92, 93, 94, 500, 1000} {
		fibVal, lucasVal := iterFibLucasBig(n)
		for _, p := range primes {
			pBig := new(big.Int).SetUint64(p)
			wantL := new(big.Int).Mod(lucasVal, pBig).Uint64()
			gotL := FastDoublingLucasModUint64(n, p)
			if gotL != wantL {
				t.Fatalf("FastDoublingLucasModUint64(%d, %d) = %d, want %d", n, p, gotL, wantL)
			}
			fnModP, _ := FastDoublingModUint64(n, p)
			if !CheckPellIdentityMod(n, fnModP, gotL, p) {
				t.Fatalf("Pell identity failed for n=%d p=%d", n, p)
			}
			if p > 5 && CheckPellIdentityMod(n, fnModP, (gotL+1)%p, p) {
				t.Fatalf("Pell identity unexpectedly accepted corrupted L(%d) mod %d", n, p)
			}
		}

		// Multi-word mod 2^(64*w) including w > stackWordCap (10 words).
		for _, w := range []int{1, 2, 8, 10} {
			gotLimbs := FastDoublingLucasMod2Pow64W(n, w)
			mask := new(big.Int).Lsh(big.NewInt(1), uint(w*64))
			wantBig := new(big.Int).Mod(lucasVal, mask)
			gotBig := limbsToBigInt(gotLimbs)
			if gotBig.Cmp(wantBig) != 0 {
				t.Fatalf("FastDoublingLucasMod2Pow64W(%d, %d) mismatch: got %s want %s", n, w, gotBig, wantBig)
			}
		}
		_ = fibVal
	}
}

func TestVerifyLucasTopLimbsBinet(t *testing.T) {
	t.Parallel()

	for _, n := range []uint64{0, 1, 2, 10, 92, 93, 94, 500, 1000, 2000} {
		_, lucasVal := iterFibLucasBig(n)
		bitlen := ExactBitlenLucas(n)
		_, top := bigIntBoundaryLimbs(lucasVal)
		if err := VerifyLucasTopLimbsBinet(n, bitlen, top); err != nil {
			t.Fatalf("VerifyLucasTopLimbsBinet(%d): %v", n, err)
		}

		badTop := append([]uint64(nil), top...)
		badTop[0] ^= 1
		if err := VerifyLucasTopLimbsBinet(n, bitlen, badTop); err == nil {
			t.Errorf("expected VerifyLucasTopLimbsBinet(%d) to reject flipped bit", n)
		}
	}

	if err := VerifyLucasTopLimbsBinet(MaxSupportedIndex+1, 10, []uint64{1}); err == nil {
		t.Error("expected index > MaxSupportedIndex error")
	}
	if err := VerifyLucasTopLimbsBinet(93, 64, []uint64{1}); err == nil {
		t.Error("expected bitlen mismatch error")
	}
	if err := VerifyLucasTopLimbsBinet(93, 65, nil); err == nil {
		t.Error("expected empty topLimbs error for n=93")
	}
	if err := VerifyLucasTopLimbsBinet(93, 65, []uint64{1, 3}); err == nil {
		t.Error("expected top limb bit length mismatch error for n=93")
	}
}

func TestTitanCertV12RoundTripEd25519AndStrictSeparation(t *testing.T) {
	t.Parallel()

	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	for _, tc := range []struct {
		n   uint64
		seq string
	}{
		{0, SequenceLucas},
		{0, SequencePair},
		{92, SequenceLucas},
		{93, SequenceLucas},
		{93, SequencePair},
		{1000, SequenceLucas},
		{1000, SequencePair},
	} {
		cert := makeValidV12TestCert(t, tc.n, tc.seq, true)
		if err := SignCertificateEd25519(cert, priv); err != nil {
			t.Fatalf("SignCertificateEd25519(%s n=%d): %v", tc.seq, tc.n, err)
		}
		if err := VerifyCertV11(cert, VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); err != nil {
			t.Fatalf("VerifyCertV11(%s n=%d): %v", tc.seq, tc.n, err)
		}

		raw, err := MarshalCertJSON(cert)
		if err != nil {
			t.Fatalf("MarshalCertJSON(%s n=%d): %v", tc.seq, tc.n, err)
		}

		var rawMap map[string]json.RawMessage
		if uErr := json.Unmarshal(raw, &rawMap); uErr != nil {
			t.Fatalf("unmarshal map: %v", uErr)
		}
		if tc.seq == SequenceLucas {
			for _, k := range fibOnlyJSONKeys {
				if _, ok := rawMap[k]; ok {
					t.Errorf("v1.2 lucas JSON must not contain fibonacci key %q", k)
				}
			}
		} else {
			if _, ok := rawMap["bitlen"]; !ok {
				t.Errorf("v1.2 pair JSON for n=%d must contain bitlen", tc.n)
			}
			if _, ok := rawMap["limbs"]; !ok {
				t.Errorf("v1.2 pair JSON for n=%d must contain limbs", tc.n)
			}
		}

		decoded, err := UnmarshalCertJSON(raw)
		if err != nil {
			t.Fatalf("UnmarshalCertJSON(%s n=%d): %v", tc.seq, tc.n, err)
		}
		if err := VerifyCertV11(decoded, VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); err != nil {
			t.Fatalf("VerifyCertV11(decoded %s n=%d): %v", tc.seq, tc.n, err)
		}
	}

	// Verify SealCert & SignCertificateEd25519 auto-detect CertVersionV12 when unset.
	autoCert := makeValidV12TestCert(t, 10, SequenceLucas, false)
	autoCert.CertVersion = ""
	if err := SealCert(autoCert); err != nil || autoCert.CertVersion != CertVersionV12 {
		t.Fatalf("SealCert auto v1.2 failed: ver=%q err=%v", autoCert.CertVersion, err)
	}
	autoCert.CertVersion = ""
	if err := SignCertificateEd25519(autoCert, priv); err != nil || autoCert.CertVersion != CertVersionV12 {
		t.Fatalf("SignCertificateEd25519 auto v1.2 failed: ver=%q err=%v", autoCert.CertVersion, err)
	}
}

func TestTitanCertV12NegativeWitnesses(t *testing.T) {
	t.Parallel()

	t.Run("V12KeysForbiddenOnV1AndV11", func(t *testing.T) {
		t.Parallel()
		v11 := makeValidTestCert(t, 10, true)
		raw, err := MarshalCertJSON(v11)
		if err != nil {
			t.Fatalf("MarshalCertJSON: %v", err)
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		m["sequence"] = "lucas"
		badRaw, _ := json.Marshal(m)
		if _, err := UnmarshalCertJSON(badRaw); err == nil {
			t.Fatal("expected UnmarshalCertJSON to reject sequence key on titancert-v1.1")
		}

		v11Mem := makeValidTestCert(t, 10, true)
		v11Mem.Sequence = SequenceLucas
		if err := VerifyCertCore(v11Mem); err == nil {
			t.Fatal("expected VerifyCertCore to reject v1.2 field on titancert-v1.1")
		}

		v1Mem := makeValidTestCert(t, 10, false)
		v1Mem.LucasBitlen = 7
		if err := VerifyCertCore(v1Mem); err == nil {
			t.Fatal("expected VerifyCertCore to reject v1.2 field on titancert-v1")
		}
	})

	t.Run("FibonacciKeysForbiddenWhenSequenceLucas", func(t *testing.T) {
		t.Parallel()
		c := makeValidV12TestCert(t, 10, SequenceLucas, false)
		raw, err := MarshalCertJSON(c)
		if err != nil {
			t.Fatalf("MarshalCertJSON: %v", err)
		}
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		m["bitlen"] = 0
		badRaw, _ := json.Marshal(m)
		if _, err := UnmarshalCertJSON(badRaw); err == nil {
			t.Fatal("expected UnmarshalCertJSON to reject bitlen:0 on sequence=lucas")
		}

		cMem := makeValidV12TestCert(t, 10, SequenceLucas, false)
		cMem.FIBCSHA256 = strings.Repeat("1", 64)
		if err := VerifyCertCore(cMem); err == nil {
			t.Fatal("expected VerifyCertCore to reject FIBCSHA256 on sequence=lucas")
		}
	})

	t.Run("InvalidV12FieldsAndIdentityFalse", func(t *testing.T) {
		t.Parallel()
		c := makeValidV12TestCert(t, 10, SequenceLucas, false)
		okFalse := false
		c.LucasIdentityOK = &okFalse
		if err := VerifyCertCore(c); err == nil {
			t.Fatal("expected rejection when lucas_identity_ok=false")
		}
		c.LucasIdentityOK = nil
		if err := VerifyCertCore(c); err == nil {
			t.Fatal("expected rejection when lucas_identity_ok=nil")
		}

		badSeq := makeValidV12TestCert(t, 10, SequenceLucas, false)
		badSeq.Sequence = SequenceFib
		if err := VerifyCertCore(badSeq); err == nil {
			t.Fatal("expected rejection for sequence=fib on titancert-v1.2")
		}

		missingStats := makeValidV12TestCert(t, 10, SequenceLucas, false)
		missingStats.ElapsedMS = nil
		if err := VerifyCertCore(missingStats); err == nil {
			t.Fatal("expected rejection when execution stats nil on v1.2")
		}

		missingLucc := makeValidV12TestCert(t, 10, SequencePair, false)
		missingLucc.LUCCSHA256 = ""
		if err := VerifyCertCore(missingLucc); err == nil {
			t.Fatal("expected rejection when lucc_sha256 missing in pair mode")
		}

		partialMerkleLucas := makeValidV12TestCert(t, 10, SequenceLucas, true)
		partialMerkleLucas.LucasMerkleRootSHA256 = ""
		if err := VerifyCertCore(partialMerkleLucas); err == nil {
			t.Fatal("expected rejection for partial merkle on v1.2 lucas")
		}

		partialMerklePair := makeValidV12TestCert(t, 10, SequencePair, true)
		partialMerklePair.LucasMerkleRootSHA256 = ""
		if err := VerifyCertCore(partialMerklePair); err == nil {
			t.Fatal("expected rejection for partial merkle on v1.2 pair")
		}

		badLucasRes := makeValidV12TestCert(t, 10, SequenceLucas, false)
		badLucasRes.LucasResidues[0] ^= 1
		_ = SealCert(badLucasRes)
		if err := VerifyCertCore(badLucasRes); err == nil {
			t.Fatal("expected rejection for corrupted lucas_residues")
		}

		badLucasBoundary := makeValidV12TestCert(t, 10, SequenceLucas, false)
		badLucasBoundary.LucasBoundarySHA256 = boundarySHA256(10, badLucasBoundary.LucasBitlen, badLucasBoundary.LucasLimbs, badLucasBoundary.LucasLowLimbs, badLucasBoundary.LucasTopLimbs)
		_ = SealCert(badLucasBoundary)
		if err := VerifyCertCore(badLucasBoundary); err == nil {
			t.Fatal("expected rejection when FIBC boundary hash replayed as Lucas boundary hash")
		}
	})

	t.Run("JSONSizeBounds4096LucasAnd6144Pair", func(t *testing.T) {
		t.Parallel()
		cLucas := makeValidV12TestCert(t, 10, SequenceLucas, false)
		cLucas.Engine = strings.Repeat("x", MaxCertJSONBytes)
		if _, err := MarshalCertJSON(cLucas); err == nil {
			t.Fatal("expected MarshalCertJSON to reject v1.2 lucas > 4096 bytes")
		}

		cPair := makeValidV12TestCert(t, 1000, SequencePair, true)
		cPair.Engine = strings.Repeat("y", 2500)
		raw, err := MarshalCertJSON(cPair)
		if err != nil {
			t.Fatalf("expected pair cert ~5.2 KiB <= 6144 B to pass MarshalCertJSON, got: %v", err)
		}
		if len(raw) <= MaxCertJSONBytes || len(raw) > MaxCertPairJSONBytes {
			t.Fatalf("unexpected pair cert size %d (want in (4096, 6144])", len(raw))
		}

		cPair.Engine = strings.Repeat("z", MaxCertPairJSONBytes)
		if _, err := MarshalCertJSON(cPair); err == nil {
			t.Fatal("expected MarshalCertJSON to reject v1.2 pair > 6144 bytes")
		}
	})

	t.Run("LucasBoundaryOverlapAndLengthMismatch", func(t *testing.T) {
		t.Parallel()
		// n=1000 has L=11 limbs (8 < L < 16 overlap region).
		c := makeValidV12TestCert(t, 1000, SequenceLucas, false)
		c.LucasTopLimbs = append([]uint64(nil), c.LucasTopLimbs...)
		c.LucasTopLimbs[0] ^= 1
		if err := validateLucasBoundaries(c); err == nil {
			t.Fatal("expected overlap mismatch error for L=11")
		}

		cSmall := makeValidV12TestCert(t, 93, SequenceLucas, false)
		cSmall.LucasTopLimbs = append([]uint64(nil), cSmall.LucasTopLimbs...)
		cSmall.LucasTopLimbs[0] ^= 1
		if err := validateLucasBoundaries(cSmall); err == nil {
			t.Fatal("expected low/top mismatch error for L<=8")
		}

		cLowBad := makeValidV12TestCert(t, 1000, SequenceLucas, false)
		cLowBad.LucasLowLimbs = append([]uint64(nil), cLowBad.LucasLowLimbs...)
		cLowBad.LucasLowLimbs[0] ^= 1
		cLowBad.LucasBoundarySHA256 = lucasBoundarySHA256(cLowBad.N, cLowBad.LucasBitlen, cLowBad.LucasLimbs, cLowBad.LucasLowLimbs, cLowBad.LucasTopLimbs)
		if err := validateLucasBoundaries(cLowBad); err == nil {
			t.Fatal("expected lucas_low_limbs mismatch error")
		}
		if !slices.Equal(c.LucasLowLimbs, FastDoublingLucasMod2Pow64W(1000, len(c.LucasLowLimbs))) {
			t.Fatal("expected matching low limbs on uncorrupted field")
		}
	})
}
