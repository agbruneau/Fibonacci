package oracle

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"slices"
	"strings"
	"testing"
)

func fibBigReference(n uint64) *big.Int {
	a := big.NewInt(0)
	b := big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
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

func makeValidTestCert(t *testing.T, n uint64, v11 bool) *TitanCertificate {
	t.Helper()
	val := fibBigReference(n)
	bitlen := ExactBitlen(n)
	limbs := limbsCount(bitlen)

	allLimbs := bigIntToUint64Limbs(val)

	win := min(len(allLimbs), boundaryLimbWindow)
	low := make([]uint64, win)
	top := make([]uint64, win)
	copy(low, allLimbs[:win])
	copy(top, allLimbs[len(allLimbs)-win:])

	// Canonical FIBC frame SHA-256
	h := sha256.New()
	var hdr [24]byte
	copy(hdr[0:4], "FIBC")
	binary.LittleEndian.PutUint32(hdr[4:8], 1)
	binary.LittleEndian.PutUint64(hdr[8:16], n)
	binary.LittleEndian.PutUint64(hdr[16:24], bitlen)
	_, _ = h.Write(hdr[:])
	var raw [8]byte
	for _, w := range allLimbs {
		binary.LittleEndian.PutUint64(raw[:], w)
		_, _ = h.Write(raw[:])
	}
	fibcSHA := hex.EncodeToString(h.Sum(nil))
	boundSHA := boundarySHA256(n, bitlen, limbs, low, top)

	primes, err := DrawChallengePrimes(DefaultChallengePrimes)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		residues[i], _ = FastDoublingModUint64(n, p)
	}

	sci := "0"
	switch {
	case n == 10:
		sci = "5.500000e+01"
	case n == 100:
		sci = "3.542248e+20"
	case n == 1000:
		sci = "4.346656e+208"
	case n > 0:
		sci = "1.000000e+00"
	}

	cert := &TitanCertificate{
		ProtocolVersion: ProtocolVersion,
		Engine:          "fibcalc-fast",
		Regime:          "CPU",
		N:               n,
		Bitlen:          bitlen,
		Limbs:           limbs,
		FIBCSHA256:      fibcSHA,
		BoundarySHA256:  boundSHA,
		LowLimbs:        low,
		TopLimbs:        top,
		Sci:             sci,
		SciPrecision:    7,
		ParentCassiniOK: true,
		StepModOK:       true,
		ChallengePrimes: primes,
		Residues:        residues,
	}
	if v11 {
		var disk, ram, elapsed, cu uint64 = 0, 1024, 1, 0
		cert.CertVersion = CertVersionV11
		cert.PeakDiskBytes = &disk
		cert.RAMPeakBytes = &ram
		cert.ElapsedMS = &elapsed
		cert.LocalCUCost = &cu
		cert.MerkleChunkBytes = 16 << 20
		cert.MerkleRootSHA256 = strings.Repeat("a", 64)
	} else {
		cert.CertVersion = CertVersionV1
	}
	if err := SealCert(cert); err != nil {
		t.Fatalf("SealCert: %v", err)
	}
	return cert
}

func TestExactBitlenAndFastDoublingOracles(t *testing.T) {
	t.Parallel()

	for n := uint64(0); n <= 200; n++ {
		ref := fibBigReference(n)
		if got := ExactBitlen(n); got != uint64(ref.BitLen()) {
			t.Fatalf("ExactBitlen(%d) = %d, want %d", n, got, ref.BitLen())
		}
		fnM1, fn1M1 := FastDoublingModUint64(n, StepWitnessPrimeM1)
		wantM1 := new(big.Int).Mod(ref, new(big.Int).SetUint64(StepWitnessPrimeM1)).Uint64()
		if fnM1 != wantM1 {
			t.Fatalf("FastDoublingModUint64(%d, M1) = %d, want %d", n, fnM1, wantM1)
		}
		if !CheckCassiniModM1(n, fnM1, fn1M1) {
			t.Fatalf("CheckCassiniModM1(%d) failed", n)
		}
		// Even modulus path
		fnEven, _ := FastDoublingModUint64(n, 1_000_000)
		wantEven := new(big.Int).Mod(ref, big.NewInt(1_000_000)).Uint64()
		if fnEven != wantEven {
			t.Fatalf("FastDoublingModUint64(%d, 1e6) = %d, want %d", n, fnEven, wantEven)
		}
	}

	if a, b := FastDoublingModUint64(10, 1); a != 0 || b != 0 {
		t.Errorf("mod 1 expected (0,0), got (%d,%d)", a, b)
	}
	if CheckCassiniModM1(10, 12345, 67890) {
		t.Error("expected CheckCassiniModM1 to reject bogus values")
	}

	// FastDoublingMod2Pow64W for <= 8 words (stack) and > 8 words (heap)
	ref1000 := fibBigReference(1000)
	for _, w := range []int{0, 1, 4, 8, 12} {
		got := FastDoublingMod2Pow64W(1000, w)
		if len(got) != w {
			t.Fatalf("words=%d len=%d", w, len(got))
		}
		if w == 0 {
			continue
		}
		mask := new(big.Int).Lsh(big.NewInt(1), uint(w*64))
		want := new(big.Int).Mod(ref1000, mask)
		gotBig := limbsToBigInt(got)
		if gotBig.Cmp(want) != 0 {
			t.Errorf("FastDoublingMod2Pow64W(1000, %d) mismatch", w)
		}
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
		{3481, false}, // 59*59
		{341550071728321, false},
		{StepWitnessPrimeM1, true},
		{StepWitnessPrimeM2, true},
		{18446744073709551557, true},
	}
	for _, tc := range primeTests {
		if got := IsPrime64(tc.n); got != tc.want {
			t.Errorf("IsPrime64(%d) = %v, want %v", tc.n, got, tc.want)
		}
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

	primes, err := DrawChallengePrimes(MaxChallengePrimes)
	if err != nil {
		t.Fatalf("DrawChallengePrimes(32): %v", err)
	}
	if len(primes) != MaxChallengePrimes {
		t.Fatalf("got %d primes, want 32", len(primes))
	}
	for i, p := range primes {
		if !ValidateChallengePrime(p) || slices.Contains(primes[:i], p) {
			t.Fatalf("invalid or duplicate drawn prime[%d]=%d", i, p)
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

func TestVerifyTopLimbsBinet(t *testing.T) {
	t.Parallel()

	// F(0), F(93), F(100) (skipped == 0), F(1000) (skipped > 0)
	for _, n := range []uint64{0, 1, 93, 94, 100, 1000} {
		val := fibBigReference(n)
		bl := ExactBitlen(n)
		all := bigIntToUint64Limbs(val)
		win := min(len(all), boundaryLimbWindow)
		top := all[len(all)-win:]
		if err := VerifyTopLimbsBinet(n, bl, top); err != nil {
			t.Fatalf("VerifyTopLimbsBinet(%d): %v", n, err)
		}
	}

	// Negative cases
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
	val1000 := fibBigReference(1000)
	all1000 := bigIntToUint64Limbs(val1000)
	top1000 := append([]uint64(nil), all1000[len(all1000)-boundaryLimbWindow:]...)
	top1000[0] ^= 0x1000
	if err := VerifyTopLimbsBinet(1000, ExactBitlen(1000), top1000); err == nil {
		t.Error("expected tampered top limbs Binet rejection")
	}
}

func TestTitanCertSealVerifyAndJSON(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		n    uint64
		v11  bool
	}{
		{"v1_F0", 0, false},
		{"v1_F10", 10, false},
		{"v11_F100", 100, true},
		{"v11_F1000", 1000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cert := makeValidTestCert(t, tc.n, tc.v11)
			if err := VerifyCertCore(cert); err != nil {
				t.Fatalf("VerifyCertCore: %v", err)
			}
			raw, err := MarshalCertJSON(cert)
			if err != nil {
				t.Fatalf("MarshalCertJSON: %v", err)
			}
			decoded, err := UnmarshalCertJSON(raw)
			if err != nil {
				t.Fatalf("UnmarshalCertJSON: %v", err)
			}
			if err := VerifyCertCore(decoded); err != nil {
				t.Fatalf("VerifyCertCore(decoded): %v", err)
			}
		})
	}

	// Verify overlap boundary check (9 <= L <= 15, e.g. F(900) has ~625 bits = 10 limbs)
	cert900 := makeValidTestCert(t, 900, true)
	if err := VerifyCertCore(cert900); err != nil {
		t.Fatalf("VerifyCertCore(F900): %v", err)
	}
	cert900.TopLimbs[0] ^= 1
	if err := VerifyCertCore(cert900); err == nil {
		t.Error("expected overlap mismatch rejection on F(900)")
	}

	// JSON strictness: unknown fields & trailing tokens rejected
	if _, err := UnmarshalCertJSON([]byte(`{"unknown_field":1}`)); err == nil {
		t.Error("expected unknown field rejection")
	}
	rawValid, _ := MarshalCertJSON(makeValidTestCert(t, 10, false))
	if _, err := UnmarshalCertJSON(append(rawValid, []byte(` {}`)...)); err == nil {
		t.Error("expected trailing JSON rejection")
	}
	if _, err := UnmarshalCertJSON(make([]byte, MaxCertFileBytes+1)); err == nil {
		t.Error("expected oversized payload rejection")
	}

	// Tamper & validation error checks across metadata, boundaries, challenges, and versions
	tamperCases := []struct {
		name   string
		mutate func(c *TitanCertificate)
	}{
		{"negative_protocol", func(c *TitanCertificate) { c.ProtocolVersion = -1 }},
		{"wrong_protocol", func(c *TitanCertificate) { c.ProtocolVersion = 99 }},
		{"empty_engine", func(c *TitanCertificate) { c.Engine = "" }},
		{"max_index", func(c *TitanCertificate) { c.N = MaxSupportedIndex + 1 }},
		{"bad_sci_prec", func(c *TitanCertificate) { c.SciPrecision = 0 }},
		{"bad_hex_fibc", func(c *TitanCertificate) { c.FIBCSHA256 = "ZZZZ" }},
		{"bad_hex_upper", func(c *TitanCertificate) { c.FIBCSHA256 = strings.Repeat("A", 64) }},
		{"witness_false", func(c *TitanCertificate) { c.StepModOK = false }},
		{"wrong_bitlen", func(c *TitanCertificate) { c.Bitlen++ }},
		{"wrong_limbs", func(c *TitanCertificate) { c.Limbs++ }},
		{"bad_low_len", func(c *TitanCertificate) { c.LowLimbs = nil }},
		{"low_top_mismatch_small", func(c *TitanCertificate) { c.TopLimbs[0] ^= 1 }},
		{"bad_boundary_sha", func(c *TitanCertificate) { c.BoundarySHA256 = strings.Repeat("0", 64) }},
		{"bad_low_value", func(c *TitanCertificate) {
			c.LowLimbs[0] ^= 1
			c.TopLimbs[0] ^= 1
			c.BoundarySHA256 = boundarySHA256(c.N, c.Bitlen, c.Limbs, c.LowLimbs, c.TopLimbs)
		}},
		{"too_few_primes", func(c *TitanCertificate) { c.ChallengePrimes = c.ChallengePrimes[:5] }},
		{"mismatched_residues_len", func(c *TitanCertificate) { c.Residues = c.Residues[:5] }},
		{"invalid_challenge_prime", func(c *TitanCertificate) { c.ChallengePrimes[0] = 4 }},
		{"duplicate_challenge_prime", func(c *TitanCertificate) { c.ChallengePrimes[1] = c.ChallengePrimes[0] }},
		{"tampered_residue", func(c *TitanCertificate) { c.Residues[0] ^= 1 }},
		{"partial_merkle", func(c *TitanCertificate) { c.MerkleRootSHA256 = "" }},
		{"invalid_merkle_chunk", func(c *TitanCertificate) { c.MerkleChunkBytes = 3 << 20 }},
		{"partial_ed25519", func(c *TitanCertificate) { c.Ed25519Pubkey = strings.Repeat("a", 64) }},
		{"invalid_ed25519_hex", func(c *TitanCertificate) {
			c.Ed25519Pubkey = "bad"
			c.Ed25519Sig = "bad"
		}},
		{"missing_v11_stats", func(c *TitanCertificate) { c.PeakDiskBytes = nil }},
		{"unsupported_version", func(c *TitanCertificate) { c.CertVersion = "titancert-v99" }},
		{"v1_with_v11_field", func(c *TitanCertificate) { c.CertVersion = CertVersionV1 }},
		{"cert_sha_tamper", func(c *TitanCertificate) { c.CertSHA256 = strings.Repeat("0", 64) }},
		{"oversized_json", func(c *TitanCertificate) {
			c.Engine = strings.Repeat("e", MaxCertJSONBytes)
			_ = SealCert(c)
		}},
	}
	for _, tc := range tamperCases {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			t.Parallel()
			c := makeValidTestCert(t, 100, true)
			tc.mutate(c)
			if err := VerifyCertCore(c); err == nil {
				t.Errorf("expected VerifyCertCore failure for %s", tc.name)
			}
		})
	}

	// Auto-detect CertVersion and ProtocolVersion in SealCert
	autoV1 := makeValidTestCert(t, 10, false)
	autoV1.CertVersion = ""
	autoV1.ProtocolVersion = 0
	if err := SealCert(autoV1); err != nil || autoV1.CertVersion != CertVersionV1 {
		t.Errorf("auto SealCert v1: (%q, %v)", autoV1.CertVersion, err)
	}
	autoV11 := makeValidTestCert(t, 100, true)
	autoV11.CertVersion = ""
	autoV11.ProtocolVersion = 0
	if err := SealCert(autoV11); err != nil || autoV11.CertVersion != CertVersionV11 {
		t.Errorf("auto SealCert v1.1: (%q, %v)", autoV11.CertVersion, err)
	}

	if err := VerifyCertCore(nil); err == nil {
		t.Error("expected nil cert rejection")
	}
	if err := SealCert(nil); err == nil {
		t.Error("expected nil SealCert rejection")
	}
	if _, err := ComputeCertSHA256(nil); err == nil {
		t.Error("expected nil ComputeCertSHA256 rejection")
	}
	if _, err := MarshalCertJSON(nil); err == nil {
		t.Error("expected nil MarshalCertJSON rejection")
	}
}
