package oracle_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func computeBigLucasAndFib(n uint64) (fn, ln *big.Int) {
	if n == 0 {
		return big.NewInt(0), big.NewInt(2)
	}
	a, b := big.NewInt(0), big.NewInt(1)
	for i := big.NewInt(int64(n)).BitLen() - 1; i >= 0; i-- {
		twoB := new(big.Int).Lsh(b, 1)
		twoBMinusA := new(big.Int).Sub(twoB, a)
		c := new(big.Int).Mul(a, twoBMinusA)
		d := new(big.Int).Add(new(big.Int).Mul(a, a), new(big.Int).Mul(b, b))
		if (n>>uint(i))&1 != 0 {
			a = d
			b = new(big.Int).Add(c, d)
		} else {
			a = c
			b = d
		}
	}
	// L(n) = 2*F(n+1) - F(n).
	l := new(big.Int).Sub(new(big.Int).Lsh(b, 1), a)
	return a, l
}

func bigIntLimbsLE(v *big.Int) []uint64 {
	if v.Sign() == 0 {
		return nil
	}
	be := v.Bytes()
	numLimbs := (len(be) + 7) / 8
	padded := make([]byte, numLimbs*8)
	copy(padded[len(padded)-len(be):], be)
	out := make([]uint64, numLimbs)
	for i := range numLimbs {
		off := (numLimbs - 1 - i) * 8
		var w uint64
		for j := range 8 {
			w = (w << 8) | uint64(padded[off+j])
		}
		out[i] = w
	}
	return out
}

func makeValidV12Cert(t *testing.T, n uint64, seq string, withMerkle bool) *oracle.TitanCertificate {
	t.Helper()
	fn, ln := computeBigLucasAndFib(n)
	fLimbs := bigIntLimbsLE(fn)
	lLimbs := bigIntLimbsLE(ln)

	fBitlen := uint64(fn.BitLen())
	lBitlen := uint64(ln.BitLen())
	fWin := min(len(fLimbs), 8)
	lWin := min(len(lLimbs), 8)

	primes, err := oracle.DrawChallengePrimes(oracle.MinChallengePrimes)
	if err != nil {
		t.Fatal(err)
	}
	fRes := make([]uint64, len(primes))
	lRes := make([]uint64, len(primes))
	for i, p := range primes {
		fnMod, _ := oracle.FastDoublingModUint64(n, p)
		fRes[i] = fnMod
		lRes[i] = oracle.FastDoublingLucasModUint64(n, p)
	}

	peakDisk := uint64(0)
	ramPeak := uint64(4096)
	elapsed := uint64(1)
	localCU := uint64(0)
	idOK := true

	cert := &oracle.TitanCertificate{
		CertVersion:         oracle.CertVersionV12,
		ProtocolVersion:     oracle.ProtocolVersion,
		Sequence:            seq,
		Engine:              "inproc",
		Regime:              "R1",
		N:                   n,
		SciPrecision:        7,
		ParentCassiniOK:     true,
		StepModOK:           true,
		ChallengePrimes:     primes,
		LucasBitlen:         lBitlen,
		LucasLimbs:          uint64(len(lLimbs)),
		LUCCSHA256:          strings.Repeat("b", 64),
		LucasBoundarySHA256: computeTestLucasBoundary(n, lBitlen, uint64(len(lLimbs)), lLimbs[:lWin], lLimbs[len(lLimbs)-lWin:]),
		LucasLowLimbs:       append([]uint64(nil), lLimbs[:lWin]...),
		LucasTopLimbs:       append([]uint64(nil), lLimbs[len(lLimbs)-lWin:]...),
		LucasSci:            "1.000000e+00",
		LucasResidues:       lRes,
		LucasIdentityOK:     &idOK,
		PeakDiskBytes:       &peakDisk,
		RAMPeakBytes:        &ramPeak,
		ElapsedMS:           &elapsed,
		LocalCUCost:         &localCU,
	}
	if seq == oracle.SequencePair {
		cert.Bitlen = fBitlen
		cert.Limbs = uint64(len(fLimbs))
		cert.FIBCSHA256 = strings.Repeat("a", 64)
		var fLow, fTop []uint64
		if fWin > 0 {
			fLow = append([]uint64(nil), fLimbs[:fWin]...)
			fTop = append([]uint64(nil), fLimbs[len(fLimbs)-fWin:]...)
		}
		cert.LowLimbs = fLow
		cert.TopLimbs = fTop
		cert.BoundarySHA256 = computeTestFibBoundary(n, fBitlen, uint64(len(fLimbs)), fLow, fTop)
		cert.Sci = "1.000000e+00"
		cert.Residues = fRes
	}
	if withMerkle {
		cert.MerkleChunkBytes = 16 << 20
		cert.LucasMerkleRootSHA256 = strings.Repeat("d", 64)
		if seq == oracle.SequencePair {
			cert.MerkleRootSHA256 = strings.Repeat("c", 64)
		}
	}
	if err := oracle.SealCert(cert); err != nil {
		t.Fatalf("SealCert(%s, n=%d): %v", seq, n, err)
	}
	return cert
}

func computeTestBoundary(domain string, n, bitlen, limbs uint64, low, top []uint64) string {
	// Recompute via fibc-identical domain framing using oracle.VerifyCertCore cross-check.
	return boundaryDigestForTest(domain, n, bitlen, limbs, low, top)
}

func computeTestFibBoundary(n, bitlen, limbs uint64, low, top []uint64) string {
	return computeTestBoundary("FIBTITAN-BOUNDARY-V1", n, bitlen, limbs, low, top)
}

func computeTestLucasBoundary(n, bitlen, limbs uint64, low, top []uint64) string {
	return computeTestBoundary(oracle.LucasBoundaryDomain, n, bitlen, limbs, low, top)
}

func TestExactBitlenLucasAndFastDoublingAndPell(t *testing.T) {
	t.Parallel()

	// Exact iterative verification for n = 0..2000 (including L(0)=2, L(1)=1, L(92)<2^64, L(93)>=2^64).
	a, b := big.NewInt(2), big.NewInt(1)
	for n := uint64(0); n <= 2000; n++ {
		gotBits := oracle.ExactBitlenLucas(n)
		wantBits := uint64(a.BitLen())
		if gotBits != wantBits {
			t.Fatalf("ExactBitlenLucas(%d) = %d, want %d", n, gotBits, wantBits)
		}
		next := new(big.Int).Add(a, b)
		a, b = b, next
	}

	// Known large milestones & worst-case Diophantine convergent of log2(phi) up to MaxSupportedIndex = 2.5e18,
	// verified against ExactBitlen(n) + floor(halfLog2Five) bounds and exact 832-bit values.
	largeCases := []struct {
		n    uint64
		want uint64
	}{
		{0, 2},
		{1, 1},
		{2, 2},
		{10, 7},
		{92, 64},
		{93, 65},
		{1_000_000, 694_242},
		{1_000_000_000_000, 694_241_913_631},
		{1_792_876_983_842_770_837, 1_244_690_348_167_294_563},
		{oracle.MaxSupportedIndex, 1_735_604_784_076_543_255},
	}
	for _, tc := range largeCases {
		got := oracle.ExactBitlenLucas(tc.n)
		if got != tc.want {
			t.Errorf("ExactBitlenLucas(%d) = %d, want %d", tc.n, got, tc.want)
		}
		// Since L(n) / F(n) -> sqrt(5) ~ 2.236 (log2(sqrt(5)) = 1.160964...), bitlen(L(n)) - bitlen(F(n)) in {1, 2} for n >= 2.
		if tc.n >= 2 {
			diff := got - oracle.ExactBitlen(tc.n)
			if diff != 1 && diff != 2 {
				t.Errorf("n=%d: ExactBitlenLucas(%d) - ExactBitlen(%d) = %d, want 1 or 2", tc.n, got, oracle.ExactBitlen(tc.n), diff)
			}
		}
	}

	// Verify L(92) exact uint64 and L(93) exact 2 limbs + Pell identity mod M1, M2, and 63-bit primes.
	l92 := oracle.FastDoublingLucasMod2Pow64W(92, 1)
	if len(l92) != 1 || l92[0] != 16_860_207_025_497_407_047 {
		t.Fatalf("L(92) = %v", l92)
	}
	l93 := oracle.FastDoublingLucasMod2Pow64W(93, 2)
	if len(l93) != 2 || l93[0] != 8_833_643_950_905_017_980 || l93[1] != 1 {
		t.Fatalf("L(93) = %v", l93)
	}
	if empty := oracle.FastDoublingLucasMod2Pow64W(10, 0); len(empty) != 0 {
		t.Errorf("words=0 returned %v", empty)
	}
	if z := oracle.FastDoublingLucasModUint64(10, 1); z != 0 {
		t.Errorf("mod=1 returned %d", z)
	}
	if z0 := oracle.FastDoublingLucasModUint64(0, 7); z0 != 2 {
		t.Errorf("L(0) mod 7 = %d, want 2", z0)
	}
	if bigW := oracle.FastDoublingLucasMod2Pow64W(200, 10); len(bigW) != 10 {
		t.Errorf("words=10 len = %d", len(bigW))
	}

	// Pell identity on even/odd indices across primes, plus negative witness.
	for _, n := range []uint64{0, 1, 2, 10, 92, 93, 1_000_000, 1_000_000_000_000} {
		for _, p := range []uint64{oracle.StepWitnessPrimeM1, oracle.StepWitnessPrimeM2, 1000000007} {
			fn, _ := oracle.FastDoublingModUint64(n, p)
			ln := oracle.FastDoublingLucasModUint64(n, p)
			if !oracle.CheckPellIdentityMod(n, fn, ln, p) {
				t.Errorf("Pell identity failed for n=%d mod %d", n, p)
			}
			if oracle.CheckPellIdentityMod(n, fn, (ln+1)%p, p) {
				t.Errorf("Pell identity accepted perturbed L(%d)+1 mod %d", n, p)
			}
		}
	}
	if oracle.CheckPellIdentityMod(2, 1, 3, 1) {
		t.Error("CheckPellIdentityMod accepted mod=1")
	}
}

func TestVerifyLucasTopLimbsBinet(t *testing.T) {
	t.Parallel()

	for _, n := range []uint64{0, 1, 2, 10, 92, 93, 200, 737, 738, 1000, 10_000} {
		_, ln := computeBigLucasAndFib(n)
		limbs := bigIntLimbsLE(ln)
		win := min(len(limbs), 8)
		top := limbs[len(limbs)-win:]
		if err := oracle.VerifyLucasTopLimbsBinet(n, uint64(ln.BitLen()), top); err != nil {
			t.Fatalf("VerifyLucasTopLimbsBinet(L(%d)): %v", n, err)
		}
		badTop := append([]uint64(nil), top...)
		badTop[0] ^= 0x100
		if n >= 93 {
			if err := oracle.VerifyLucasTopLimbsBinet(n, uint64(ln.BitLen()), badTop); err == nil {
				t.Errorf("VerifyLucasTopLimbsBinet(L(%d)) accepted perturbed top", n)
			}
		}
	}

	// Negative boundary cases.
	if err := oracle.VerifyLucasTopLimbsBinet(oracle.MaxSupportedIndex+1, 2, []uint64{2}); err == nil {
		t.Error("expected max index error")
	}
	if err := oracle.VerifyLucasTopLimbsBinet(10, 8, []uint64{123}); err == nil {
		t.Error("expected bitlen mismatch error")
	}
	if err := oracle.VerifyLucasTopLimbsBinet(10, 7, []uint64{124}); err == nil {
		t.Error("expected exact L(10) mismatch")
	}
	if err := oracle.VerifyLucasTopLimbsBinet(93, 65, nil); err == nil {
		t.Error("expected empty top limbs error for L(93)")
	}
	if err := oracle.VerifyLucasTopLimbsBinet(93, 65, []uint64{1, 3}); err == nil {
		t.Error("expected top bit length mismatch for L(93)")
	}
}

func TestTitanCertV12SeparationEd25519AndPROTO04(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Lucas-only v1.2 certificate (including n=0, n=93, n=1000): ZERO Fibonacci keys in serialized JSON!
	for _, n := range []uint64{0, 1, 92, 93, 1000} {
		cert := makeValidV12Cert(t, n, oracle.SequenceLucas, n == 1000)
		if sErr := oracle.SignCertificateEd25519(cert, priv); sErr != nil {
			t.Fatalf("SignCertificateEd25519(lucas, %d): %v", n, sErr)
		}
		raw, mErr := json.Marshal(cert)
		if mErr != nil {
			t.Fatal(mErr)
		}
		if len(raw) > oracle.MaxCertJSONBytes {
			t.Errorf("lucas cert for n=%d size %d > %d", n, len(raw), oracle.MaxCertJSONBytes)
		}
		var keyMap map[string]json.RawMessage
		if uErr := json.Unmarshal(raw, &keyMap); uErr != nil {
			t.Fatal(uErr)
		}
		for _, forbiddenFib := range []string{"bitlen", "limbs", "fibc_sha256", "boundary_sha256", "low_limbs", "top_limbs", "sci", "residues", "merkle_root_sha256"} {
			if _, present := keyMap[forbiddenFib]; present {
				t.Errorf("PROTO-04: lucas-only v1.2 JSON leaked Fibonacci key %q: %s", forbiddenFib, string(raw))
			}
		}
		parsed, vErr := oracle.VerifyCertJSON(raw, oracle.VerifyCertOptions{
			ExpectedEd25519Pubkey: pub,
			RequireEd25519:        true,
		})
		if vErr != nil || parsed.Sequence != oracle.SequenceLucas {
			t.Fatalf("VerifyCertJSON(lucas, %d) failed: %v", n, vErr)
		}
	}

	// 2. Pair v1.2 certificate (including n=0 preserving "bitlen":0,"limbs":0, and n=1000 with Merkle + Ed25519).
	for _, n := range []uint64{0, 93, 1000} {
		cert := makeValidV12Cert(t, n, oracle.SequencePair, n == 1000)
		if sErr := oracle.SignCertificateEd25519(cert, priv); sErr != nil {
			t.Fatalf("SignCertificateEd25519(pair, %d): %v", n, sErr)
		}
		raw, mErr := json.Marshal(cert)
		if mErr != nil {
			t.Fatal(mErr)
		}
		if len(raw) > oracle.MaxCertPairJSONBytes {
			t.Errorf("pair cert for n=%d size %d > %d", n, len(raw), oracle.MaxCertPairJSONBytes)
		}
		if n == 0 && (!strings.Contains(string(raw), `"bitlen":0`) || !strings.Contains(string(raw), `"limbs":0`)) {
			t.Errorf("pair F(0) must preserve explicit zero bitlen/limbs: %s", string(raw))
		}
		parsed, vErr := oracle.VerifyCertJSON(raw, oracle.VerifyCertOptions{
			ExpectedEd25519Pubkey: pub,
			RequireEd25519:        true,
		})
		if vErr != nil || parsed.Sequence != oracle.SequencePair {
			t.Fatalf("VerifyCertJSON(pair, %d) failed: %v", n, vErr)
		}
	}

	// 3. PROTO-04 negative witnesses:
	// (a) Fibonacci key injected into lucas-only v1.2 JSON rejected by ParseCertJSON.
	lucasCert := makeValidV12Cert(t, 93, oracle.SequenceLucas, false)
	lucasRaw, _ := json.Marshal(lucasCert)
	var m map[string]any
	_ = json.Unmarshal(lucasRaw, &m)
	m["fibc_sha256"] = strings.Repeat("a", 64)
	injectedFib, _ := json.Marshal(m)
	if _, err := oracle.ParseCertJSON(injectedFib); err == nil {
		t.Error("PROTO-04: ParseCertJSON accepted fibc_sha256 on sequence=lucas")
	}

	// (b) v1.2 key injected into v1.1 JSON rejected by ParseCertJSON.
	pairCert := makeValidV12Cert(t, 93, oracle.SequencePair, false)
	pairCert.CertVersion = oracle.CertVersionV11
	if err := oracle.VerifyCertCore(pairCert); err == nil {
		t.Error("PROTO-04: VerifyCertCore accepted v1.2 fields on titancert-v1.1")
	}
	v11WithSeq := `{"cert_version":"titancert-v1.1","sequence":"lucas"}`
	if _, err := oracle.ParseCertJSON([]byte(v11WithSeq)); err == nil {
		t.Error("PROTO-04: ParseCertJSON accepted sequence key on titancert-v1.1")
	}

	// (c) lucas_identity_ok == false or nil rejected.
	badID := makeValidV12Cert(t, 93, oracle.SequenceLucas, false)
	fVal := false
	badID.LucasIdentityOK = &fVal
	if err := oracle.VerifyCertCore(badID); err == nil {
		t.Error("PROTO-04: accepted lucas_identity_ok == false")
	}
	badID.LucasIdentityOK = nil
	if err := oracle.VerifyCertCore(badID); err == nil {
		t.Error("PROTO-04: accepted lucas_identity_ok == nil")
	}

	// (d) Invalid sequence, missing Merkle root, partial Ed25519, bad lucas residue, bad size limits.
	badSeq := makeValidV12Cert(t, 93, oracle.SequenceLucas, false)
	badSeq.Sequence = "fib"
	if err := oracle.VerifyCertCore(badSeq); err == nil {
		t.Error("PROTO-04: accepted sequence=fib on titancert-v1.2")
	}
	badMerkle := makeValidV12Cert(t, 93, oracle.SequencePair, true)
	badMerkle.MerkleRootSHA256 = ""
	if err := oracle.VerifyCertCore(badMerkle); err == nil {
		t.Error("PROTO-04: accepted pair with merkle_chunk_bytes but missing merkle_root_sha256")
	}
	badMerkle2 := makeValidV12Cert(t, 93, oracle.SequenceLucas, false)
	badMerkle2.LucasMerkleRootSHA256 = strings.Repeat("d", 64)
	if err := oracle.VerifyCertCore(badMerkle2); err == nil {
		t.Error("PROTO-04: accepted lucas_merkle_root_sha256 without merkle_chunk_bytes")
	}
	badRes := makeValidV12Cert(t, 93, oracle.SequenceLucas, false)
	badRes.LucasResidues[0]++
	_ = oracle.SealCert(badRes)
	if err := oracle.VerifyCertCore(badRes); err == nil {
		t.Error("PROTO-04: accepted corrupted lucas_residues[0]")
	}
	if _, err := oracle.ParseCertJSON([]byte("")); err == nil {
		t.Error("expected empty JSON error")
	}
	if _, err := oracle.ParseCertJSON([]byte(strings.Repeat(" ", oracle.MaxCertPairJSONBytes+10))); err == nil {
		t.Error("expected oversized JSON error")
	}
	if _, err := oracle.ParseCertJSON([]byte(string(lucasRaw) + " {}")); err == nil {
		t.Error("expected trailing JSON error")
	}
	paddedLucas := append(append([]byte{}, lucasRaw...), bytesRepeatSpace(oracle.MaxCertJSONBytes+10-len(lucasRaw))...)
	if _, err := oracle.ParseCertJSON(paddedLucas); err == nil {
		t.Error("PROTO-04: accepted >4096B lucas-only certificate")
	}
}

func bytesRepeatSpace(n int) []byte {
	if n <= 0 {
		return nil
	}
	out := make([]byte, n)
	for i := range out {
		out[i] = ' '
	}
	return out
}
