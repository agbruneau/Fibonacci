package oracle_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"math/bits"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/oracle"
)

func TestExactBitlen128AdversarialNStar(t *testing.T) {
	// Verify ExactBitlen against exact math/big Fibonacci for all n in [0, 10000].
	a := big.NewInt(0)
	b := big.NewInt(1)
	tmp := new(big.Int)
	for n := uint64(0); n <= 10000; n++ {
		want := uint64(a.BitLen())
		got := oracle.ExactBitlen(n)
		if got != want {
			t.Fatalf("ExactBitlen(%d) = %d, want %d", n, got, want)
		}
		tmp.Add(a, b)
		a.Set(b)
		b.Set(tmp)
	}

	// Verify PRD §2.4 milestones, global adversarial N*, and MaxSupportedIndex.
	cases := []struct {
		n    uint64
		want uint64
	}{
		{1_000_000, 694241},
		{50_000_000, 34712095},
		{1_000_000_000, 694241913},
		{10_000_000_000, 6942419136},
		{37_119_342_810, 25769803584},
		{1_000_000_000_000, 694241913630},
		{2_000_000_000_000, 1388483827261},
		{10_000_000_000_000, 6942419136306},
		{2_408_300_925_696_033_696, 1_671_943_443_253_601_520},
		{oracle.MaxSupportedIndex, 1_735_604_784_076_543_254},
	}
	for _, tc := range cases {
		if got := oracle.ExactBitlen(tc.n); got != tc.want {
			t.Fatalf("ExactBitlen(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
}

func TestIsPrime64Sinclair7AndCarmichael(t *testing.T) {
	primes := []uint64{
		2, 3, 5, 7, 11, 13, 53, 59, 61, 3491,
		// Prime factors of Sinclair-7 bases to verify base%n == 0 skip (28178 = 2*73*193, 450775 = 5^2*13*19*73).
		73, 193,
		oracle.StepWitnessPrimeM1,
		oracle.StepWitnessPrimeM2,
		0xffffffffffffffc5, // 2^64 - 59
	}
	for _, p := range primes {
		if !oracle.IsPrime64(p) {
			t.Fatalf("IsPrime64(%d) = false, want true", p)
		}
	}

	composites := []uint64{
		0, 1, 4, 6, 9, 15, 25, 49, 51, 55, 57, 3481, 14089, 18031, // 59*59, 73*193, 13*19*73
		// Carmichael numbers.
		561, 1105, 1729, 2465, 2821, 6601, 41041,
		// Known strong pseudoprimes.
		2047, 1373653, 25326001, 3215031751,
		2152302898747, 3474749660383,
		341550071728321, 3825123056546413051,
		(1 << 62) + 1,
		^uint64(0),
	}
	for _, c := range composites {
		if oracle.IsPrime64(c) {
			t.Fatalf("IsPrime64(%d) = true, want false", c)
		}
	}
	for n := uint64(0); n <= 20000; n++ {
		want := new(big.Int).SetUint64(n).ProbablyPrime(20)
		if got := oracle.IsPrime64(n); got != want {
			t.Fatalf("IsPrime64(%d) = %v, want %v", n, got, want)
		}
	}

	if len(oracle.ForbiddenPrimes) != 42 {
		t.Fatalf("len(ForbiddenPrimes) = %d, want 42", len(oracle.ForbiddenPrimes))
	}
	seen := make(map[uint64]struct{}, len(oracle.ForbiddenPrimes))
	for _, fp := range oracle.ForbiddenPrimes {
		if _, dup := seen[fp]; dup {
			t.Fatalf("duplicate forbidden prime %d", fp)
		}
		seen[fp] = struct{}{}
		if !oracle.IsPrime64(fp) {
			t.Fatalf("forbidden prime %d reported non-prime", fp)
		}
		if !oracle.IsForbiddenPrime(fp) {
			t.Fatalf("IsForbiddenPrime(%d) = false, want true", fp)
		}
		if oracle.ValidateChallengePrime(fp) {
			t.Fatalf("ValidateChallengePrime(%d) = true for forbidden prime", fp)
		}
	}
	if !oracle.IsForbiddenPrime(oracle.StepWitnessPrimeM1) || !oracle.IsForbiddenPrime(oracle.StepWitnessPrimeM2) {
		t.Fatalf("step witness primes must be forbidden")
	}
	if oracle.ValidateChallengePrime((1 << 62) - 57) {
		t.Fatalf("prime below 2^62 must be rejected")
	}
	if oracle.ValidateChallengePrime(0xffffffff00000001) {
		t.Fatalf("prime >= 2^63 must be rejected")
	}
}

type errRandReader struct {
	err error
}

func (r errRandReader) Read(_ []byte) (int, error) {
	return 0, r.err
}

func TestDrawChallengePrimesStrict16To32(t *testing.T) {
	for _, badCount := range []int{-1, 0, 1, 8, 15, 33, 64} {
		if _, err := oracle.DrawChallengePrimes(badCount); err == nil {
			t.Fatalf("DrawChallengePrimes(%d) succeeded, want error", badCount)
		}
	}

	for _, count := range []int{oracle.MinChallengePrimes, oracle.MaxChallengePrimes} {
		primes, err := oracle.DrawChallengePrimes(count)
		if err != nil {
			t.Fatalf("DrawChallengePrimes(%d) error: %v", count, err)
		}
		if len(primes) != count {
			t.Fatalf("len(primes) = %d, want %d", len(primes), count)
		}
		seen := make(map[uint64]struct{}, count)
		for _, p := range primes {
			if _, dup := seen[p]; dup {
				t.Fatalf("duplicate drawn prime %d", p)
			}
			seen[p] = struct{}{}
			if p < oracle.MinChallengePrime || p >= oracle.MaxChallengePrimeExclusive {
				t.Fatalf("prime %d out of [2^62, 2^63)", p)
			}
			if !oracle.ValidateChallengePrime(p) {
				t.Fatalf("drawn prime %d failed ValidateChallengePrime", p)
			}
			if !new(big.Int).SetUint64(p).ProbablyPrime(20) {
				t.Fatalf("drawn prime %d failed math/big ProbablyPrime", p)
			}
		}
	}

	if _, err := oracle.DrawChallengePrimesFrom(nil, 16); err == nil {
		t.Fatalf("DrawChallengePrimesFrom(nil, 16) succeeded, want error")
	}
	wantErr := errors.New("rng failure")
	if _, err := oracle.DrawChallengePrimesFrom(errRandReader{err: wantErr}, 16); !errors.Is(err, wantErr) {
		t.Fatalf("DrawChallengePrimesFrom error = %v, want %v", err, wantErr)
	}
}

func TestFastDoublingModAndLowLimbs(t *testing.T) {
	if fn, fn1 := oracle.FastDoublingModUint64(10, 0); fn != 0 || fn1 != 0 {
		t.Fatalf("mod 0: got (%d,%d), want (0,0)", fn, fn1)
	}
	if fn, fn1 := oracle.FastDoublingModUint64(10, 1); fn != 0 || fn1 != 0 {
		t.Fatalf("mod 1: got (%d,%d), want (0,0)", fn, fn1)
	}

	moduli := []uint64{
		2,
		1_000_000_007,
		oracle.StepWitnessPrimeM2,
		oracle.StepWitnessPrimeM1,
		0xffffffff00000001, // > 2^63
		0xffffffffffffffc5, // 2^64 - 59
	}
	indices := []uint64{0, 1, 2, 3, 10, 93, 94, 95, 1000}
	for _, n := range indices {
		fibN, fibN1 := fibBigPair(n)
		for _, mod := range moduli {
			gotN, gotN1 := oracle.FastDoublingModUint64(n, mod)
			mBig := new(big.Int).SetUint64(mod)
			wantN := new(big.Int).Mod(fibN, mBig).Uint64()
			wantN1 := new(big.Int).Mod(fibN1, mBig).Uint64()
			if gotN != wantN || gotN1 != wantN1 {
				t.Fatalf("FastDoublingModUint64(%d, %d) = (%d,%d), want (%d,%d)", n, mod, gotN, gotN1, wantN, wantN1)
			}
		}
	}

	// Verify Cassini identity F(k+1)*(F(k+1)-F(k)) - F(k)^2 == (-1)^k (mod M1) across large indices.
	m1 := new(big.Int).SetUint64(oracle.StepWitnessPrimeM1)
	for _, k := range []uint64{1, 2, 93, 94, 1_000_000, 1_000_001, 1_000_000_000_000} {
		fk, fk1 := oracle.FastDoublingModUint64(k, oracle.StepWitnessPrimeM1)
		bfk := new(big.Int).SetUint64(fk)
		bfk1 := new(big.Int).SetUint64(fk1)
		diff := new(big.Int).Sub(bfk1, bfk)
		lhs := new(big.Int).Mul(bfk1, diff)
		lhs.Sub(lhs, new(big.Int).Mul(bfk, bfk))
		lhs.Mod(lhs, m1)
		want := uint64(1)
		if k&1 == 1 {
			want = oracle.StepWitnessPrimeM1 - 1
		}
		if lhs.Uint64() != want {
			t.Fatalf("Cassini failed at k=%d: got %d, want %d", k, lhs.Uint64(), want)
		}
	}

	// Verify FastDoublingMod2Pow64W.
	if got := oracle.FastDoublingMod2Pow64W(94, 0); len(got) != 0 {
		t.Fatalf("words=0: got %v, want empty", got)
	}
	if got := oracle.FastDoublingMod2Pow64W(94, 2); !slices.Equal(got, []uint64{1293530146158671551, 1}) {
		t.Fatalf("FastDoublingMod2Pow64W(94, 2) = %v, want [1293530146158671551 1]", got)
	}
	fib1000, _ := fibBigPair(1000)
	limbs1000 := bigIntToLimbs(fib1000)
	if got := oracle.FastDoublingMod2Pow64W(1000, 8); !slices.Equal(got, limbs1000[:8]) {
		t.Fatalf("FastDoublingMod2Pow64W(1000, 8) mismatch")
	}
}

func TestVerifyTopLimbsBinet(t *testing.T) {
	// Verify exact acceptance across R0, R1 boundary, odd/even, L<=8, L=9, L>16, and F(1M).
	for _, n := range []uint64{0, 1, 2, 3, 10, 93, 94, 95, 739, 740, 1000, 10000, 1_000_000} {
		fn, _ := fibBigPair(n)
		bitlen := uint64(fn.BitLen())
		limbs := bigIntToLimbs(fn)
		top := limbs
		if len(top) > 8 {
			top = limbs[len(limbs)-8:]
		}
		if err := oracle.VerifyTopLimbsBinet(n, bitlen, top); err != nil {
			t.Fatalf("VerifyTopLimbsBinet(F(%d)) failed: %v", n, err)
		}
		// Perturb lowest and highest top limb by +/-1 and verify rejection.
		if len(top) > 0 {
			badLow := append([]uint64(nil), top...)
			badLow[0] ^= 1
			if err := oracle.VerifyTopLimbsBinet(n, bitlen, badLow); err == nil {
				t.Fatalf("VerifyTopLimbsBinet(F(%d)) accepted perturbed topLimbs[0]", n)
			}
			if len(top) > 1 {
				badHi := append([]uint64(nil), top...)
				badHi[len(badHi)-1] ^= 1
				if err := oracle.VerifyTopLimbsBinet(n, bitlen, badHi); err == nil {
					t.Fatalf("VerifyTopLimbsBinet(F(%d)) accepted perturbed topLimbs[last]", n)
				}
			}
		}
	}

	// Error cases.
	if err := oracle.VerifyTopLimbsBinet(oracle.MaxSupportedIndex+1, 1, []uint64{1}); err == nil {
		t.Fatalf("expected error for N > MaxSupportedIndex")
	}
	if err := oracle.VerifyTopLimbsBinet(0, 0, []uint64{1}); err == nil {
		t.Fatalf("expected error for F(0) with non-empty topLimbs")
	}
	if err := oracle.VerifyTopLimbsBinet(0, 1, nil); err == nil {
		t.Fatalf("expected error for F(0) with bitlen=1")
	}
	if err := oracle.VerifyTopLimbsBinet(10, 7, []uint64{55}); err == nil {
		t.Fatalf("expected error for wrong bitlen on F(10)")
	}
	if err := oracle.VerifyTopLimbsBinet(10, 6, []uint64{55, 1}); err == nil {
		t.Fatalf("expected error for too many topLimbs on F(10)")
	}
	if err := oracle.VerifyTopLimbsBinet(94, 65, nil); err == nil {
		t.Fatalf("expected error for empty topLimbs on F(94)")
	}
	if err := oracle.VerifyTopLimbsBinet(94, 66, []uint64{1293530146158671551, 1}); err == nil {
		t.Fatalf("expected error for wrong bitlen on F(94)")
	}
	if err := oracle.VerifyTopLimbsBinet(94, 65, []uint64{1293530146158671551, 3}); err == nil {
		t.Fatalf("expected error for top limb bit length mismatch on F(94)")
	}
	if err := oracle.VerifyTopLimbsBinet(1000, oracle.ExactBitlen(1000), make([]uint64, 9)); err == nil {
		t.Fatalf("expected error for >8 topLimbs")
	}
}

func TestVerifyCertCoreFailClosedAndV11Hooks(t *testing.T) {
	primes, err := oracle.DrawChallengePrimes(16)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}

	// Build and verify valid v1 certificates across L=0, L=2, L=11 (overlap 8<L<16), and L=109 (L>=16).
	for _, n := range []uint64{0, 94, 1000, 10000} {
		cert := makeValidCert(t, n, primes, false)
		cert.CertVersion = ""
		cert.ProtocolVersion = 0
		if sealErr := oracle.SealCert(cert); sealErr != nil {
			t.Fatalf("SealCert v1 F(%d): %v", n, sealErr)
		}
		if cert.CertVersion != oracle.CertVersionV1 || cert.ProtocolVersion != oracle.ProtocolVersion {
			t.Fatalf("SealCert defaults not applied: ver=%q proto=%d", cert.CertVersion, cert.ProtocolVersion)
		}
		if verifyErr := oracle.VerifyCertCore(cert); verifyErr != nil {
			t.Fatalf("VerifyCertCore v1 F(%d): %v", n, verifyErr)
		}
		rawV1, marshalErr := json.Marshal(cert)
		if marshalErr != nil {
			t.Fatalf("json.Marshal v1: %v", marshalErr)
		}
		if strings.Contains(string(rawV1), "peak_disk_bytes") || strings.Contains(string(rawV1), "merkle_root_sha256") {
			t.Fatalf("v1 JSON leaked v1.1 fields: %s", string(rawV1))
		}
	}

	// Build and verify valid v1.1 certificate with explicit 0 stats, Merkle, and Ed25519 pair.
	certV11 := makeValidCert(t, 1000, primes, true)
	certV11.CertVersion = ""
	certV11.Ed25519Pubkey = ""
	certV11.Ed25519Sig = ""
	if sealErr := oracle.SealCert(certV11); sealErr != nil {
		t.Fatalf("SealCert v1.1: %v", sealErr)
	}
	if certV11.CertVersion != oracle.CertVersionV11 {
		t.Fatalf("expected auto CertVersionV11, got %q", certV11.CertVersion)
	}
	if verifyErr := oracle.VerifyCertCore(certV11); verifyErr != nil {
		t.Fatalf("VerifyCertCore v1.1: %v", verifyErr)
	}
	rawV11, err := json.Marshal(certV11)
	if err != nil {
		t.Fatalf("json.Marshal v1.1: %v", err)
	}
	if !strings.Contains(string(rawV11), `"peak_disk_bytes":0`) || !strings.Contains(string(rawV11), `"local_cu_cost":0`) {
		t.Fatalf("v1.1 JSON must explicitly serialize 0 stats: %s", string(rawV11))
	}
	if len(rawV11) > oracle.MaxCertJSONBytes {
		t.Fatalf("v1.1 JSON size %d > %d", len(rawV11), oracle.MaxCertJSONBytes)
	}

	// Fail-closed negative cases on VerifyCertCore.
	if err := oracle.VerifyCertCore(nil); err == nil {
		t.Fatalf("VerifyCertCore(nil) succeeded")
	}
	if err := oracle.SealCert(nil); err == nil {
		t.Fatalf("SealCert(nil) succeeded")
	}
	if _, err := oracle.ComputeCertSHA256(nil); err == nil {
		t.Fatalf("ComputeCertSHA256(nil) succeeded")
	}

	badMutations := []struct {
		name   string
		v11    bool
		mutate func(*oracle.TitanCertificate)
	}{
		{"n_over_max", false, func(c *oracle.TitanCertificate) { c.N = oracle.MaxSupportedIndex + 1 }},
		{"bad_proto", false, func(c *oracle.TitanCertificate) { c.ProtocolVersion = 3 }},
		{"bad_version", false, func(c *oracle.TitanCertificate) { c.CertVersion = "titancert-v2" }},
		{"empty_engine", false, func(c *oracle.TitanCertificate) { c.Engine = "" }},
		{"empty_regime", false, func(c *oracle.TitanCertificate) { c.Regime = "" }},
		{"empty_sci", false, func(c *oracle.TitanCertificate) { c.Sci = "" }},
		{"bad_precision", false, func(c *oracle.TitanCertificate) { c.SciPrecision = 0 }},
		{"bad_fibc_hex", false, func(c *oracle.TitanCertificate) { c.FIBCSHA256 = "not-hex" }},
		{"bad_boundary_hex", false, func(c *oracle.TitanCertificate) { c.BoundarySHA256 = strings.Repeat("Z", 64) }},
		{"wrong_boundary_digest", false, func(c *oracle.TitanCertificate) { c.BoundarySHA256 = strings.Repeat("0", 64) }},
		{"wrong_bitlen", false, func(c *oracle.TitanCertificate) { c.Bitlen++ }},
		{"wrong_limbs", false, func(c *oracle.TitanCertificate) { c.Limbs++ }},
		{"bad_low_limbs_len", false, func(c *oracle.TitanCertificate) { c.LowLimbs = c.LowLimbs[:1] }},
		{"bad_low_limbs_value", false, func(c *oracle.TitanCertificate) { c.LowLimbs[0] ^= 1 }},
		{"bad_overlap_8_16", false, func(c *oracle.TitanCertificate) { c.TopLimbs[0] ^= 1 }},
		{"bad_top_limbs_binet", false, func(c *oracle.TitanCertificate) { c.TopLimbs[len(c.TopLimbs)-1] ^= 1 }},
		{"cassini_false", false, func(c *oracle.TitanCertificate) { c.ParentCassiniOK = false }},
		{"step_mod_false", false, func(c *oracle.TitanCertificate) { c.StepModOK = false }},
		{"only_8_primes", false, func(c *oracle.TitanCertificate) {
			c.ChallengePrimes = c.ChallengePrimes[:8]
			c.Residues = c.Residues[:8]
		}},
		{"residues_len_mismatch", false, func(c *oracle.TitanCertificate) { c.Residues = c.Residues[:15] }},
		{"duplicate_prime", false, func(c *oracle.TitanCertificate) {
			c.ChallengePrimes[1] = c.ChallengePrimes[0]
			c.Residues[1] = c.Residues[0]
		}},
		{"forbidden_prime", false, func(c *oracle.TitanCertificate) {
			c.ChallengePrimes[0] = oracle.StepWitnessPrimeM1
			fn, _ := oracle.FastDoublingModUint64(c.N, oracle.StepWitnessPrimeM1)
			c.Residues[0] = fn
		}},
		{"wrong_residue", false, func(c *oracle.TitanCertificate) { c.Residues[0] ^= 1 }},
		{"altered_cert_sha256", false, func(c *oracle.TitanCertificate) { c.CertSHA256 = strings.Repeat("a", 64) }},
		{"v1_leak_stats", false, func(c *oracle.TitanCertificate) { z := uint64(0); c.PeakDiskBytes = &z }},
		{"v1_leak_merkle", false, func(c *oracle.TitanCertificate) { c.MerkleChunkBytes = 16 << 20 }},
		{"v1_leak_ed25519", false, func(c *oracle.TitanCertificate) { c.Ed25519Pubkey = strings.Repeat("b", 64) }},
		{"v11_missing_stat", true, func(c *oracle.TitanCertificate) { c.LocalCUCost = nil }},
		{"v11_partial_merkle_chunk_only", true, func(c *oracle.TitanCertificate) { c.MerkleRootSHA256 = "" }},
		{"v11_partial_merkle_root_only", true, func(c *oracle.TitanCertificate) { c.MerkleChunkBytes = 0 }},
		{"v11_bad_merkle_chunk_nonpow2", true, func(c *oracle.TitanCertificate) { c.MerkleChunkBytes = 3 << 20 }},
		{"v11_bad_merkle_root_hex", true, func(c *oracle.TitanCertificate) { c.MerkleRootSHA256 = "abcd" }},
		{"v11_partial_ed25519_pub_only", true, func(c *oracle.TitanCertificate) { c.Ed25519Sig = "" }},
		{"v11_partial_ed25519_sig_only", true, func(c *oracle.TitanCertificate) { c.Ed25519Pubkey = "" }},
		{"v11_bad_ed25519_pub_hex", true, func(c *oracle.TitanCertificate) { c.Ed25519Pubkey = "1234" }},
		{"v11_bad_ed25519_sig_hex", true, func(c *oracle.TitanCertificate) { c.Ed25519Sig = "1234" }},
	}

	for _, tc := range badMutations {
		cert := makeValidCert(t, 1000, primes, tc.v11)
		if !tc.v11 {
			if sealErr := oracle.SealCert(cert); sealErr != nil {
				t.Fatalf("%s: initial SealCert failed: %v", tc.name, sealErr)
			}
		}
		tc.mutate(cert)
		if verifyErr := oracle.VerifyCertCore(cert); verifyErr == nil {
			t.Fatalf("%s: VerifyCertCore succeeded, want error", tc.name)
		}
	}

	// Verify L <= 8 LowLimbs != TopLimbs mismatch is caught explicitly.
	certF94 := makeValidCert(t, 94, primes, false)
	if err := oracle.SealCert(certF94); err != nil {
		t.Fatalf("SealCert F(94): %v", err)
	}
	certF94.TopLimbs[0] ^= 1
	certF94.BoundarySHA256 = computeBoundarySHA256(certF94.N, certF94.Bitlen, certF94.Limbs, certF94.LowLimbs, certF94.TopLimbs)
	if err := oracle.SealCert(certF94); err != nil {
		t.Fatalf("re-SealCert F(94): %v", err)
	}
	if err := oracle.VerifyCertCore(certF94); err == nil {
		t.Fatalf("expected error when L<=8 LowLimbs != TopLimbs")
	}
}

func makeValidCert(t *testing.T, n uint64, primes []uint64, v11 bool) *oracle.TitanCertificate {
	t.Helper()
	fn, _ := fibBigPair(n)
	bitlen := uint64(fn.BitLen())
	allLimbs := bigIntToLimbs(fn)
	var low, top []uint64
	if len(allLimbs) > 8 {
		low = append([]uint64(nil), allLimbs[:8]...)
		top = append([]uint64(nil), allLimbs[len(allLimbs)-8:]...)
	} else {
		low = append([]uint64{}, allLimbs...)
		top = append([]uint64{}, allLimbs...)
	}
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		r, _ := oracle.FastDoublingModUint64(n, p)
		residues[i] = r
	}
	cert := &oracle.TitanCertificate{
		CertVersion:     oracle.CertVersionV1,
		ProtocolVersion: oracle.ProtocolVersion,
		Engine:          "inproc",
		Regime:          "R1",
		N:               n,
		Bitlen:          bitlen,
		Limbs:           uint64(len(allLimbs)),
		FIBCSHA256:      strings.Repeat("1", 64),
		BoundarySHA256:  computeBoundarySHA256(n, bitlen, uint64(len(allLimbs)), low, top),
		LowLimbs:        low,
		TopLimbs:        top,
		Sci:             "1.000000e+00",
		SciPrecision:    7,
		ParentCassiniOK: true,
		StepModOK:       true,
		ChallengePrimes: append([]uint64(nil), primes...),
		Residues:        residues,
	}
	if n == 0 {
		cert.Regime = "R0"
		cert.Sci = "0"
	}
	if v11 {
		z0 := uint64(0)
		ram := uint64(65536)
		ms := uint64(1)
		cu := uint64(0)
		cert.CertVersion = oracle.CertVersionV11
		cert.PeakDiskBytes = &z0
		cert.RAMPeakBytes = &ram
		cert.ElapsedMS = &ms
		cert.LocalCUCost = &cu
		cert.MerkleChunkBytes = 16 << 20
		cert.MerkleRootSHA256 = strings.Repeat("2", 64)
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("GenerateKey: %v", err)
		}
		if err := oracle.SignCertificateEd25519(cert, priv); err != nil {
			t.Fatalf("SignCertificateEd25519: %v", err)
		}
	}
	return cert
}

func computeBoundarySHA256(n, bitlen, limbs uint64, low, top []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte("FIBTITAN-BOUNDARY-V1"))
	var b [8]byte
	put := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		_, _ = h.Write(b[:])
	}
	put(n)
	put(bitlen)
	put(limbs)
	put(uint64(len(low)))
	for _, w := range low {
		put(w)
	}
	put(uint64(len(top)))
	for _, w := range top {
		put(w)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func fibBigPair(n uint64) (fn, fn1 *big.Int) {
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
	return a, b
}

func bigIntToLimbs(x *big.Int) []uint64 {
	if x.Sign() == 0 {
		return []uint64{}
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
