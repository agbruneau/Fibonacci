package oracle_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func TestTitanCertV1BackwardCompatibility(t *testing.T) {
	primes, err := oracle.DrawChallengePrimes(16)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}
	cert := makeValidCert(t, 94, primes, false)
	if sealErr := oracle.SealCert(cert); sealErr != nil {
		t.Fatalf("SealCert v1: %v", sealErr)
	}
	digest1 := cert.CertSHA256
	digest2, err := oracle.ComputeCertSHA256(cert)
	if err != nil || digest2 != digest1 {
		t.Fatalf("v1 digest not deterministic: %q vs %q (%v)", digest1, digest2, err)
	}
	if vErr := oracle.VerifyCertCore(cert); vErr != nil {
		t.Fatalf("VerifyCertCore v1: %v", vErr)
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{}); vErr != nil {
		t.Fatalf("VerifyCertV11 on v1 cert: %v", vErr)
	}

	raw, err := json.Marshal(cert)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	for _, forbidden := range []string{
		"peak_disk_bytes", "ram_peak_bytes", "elapsed_ms", "local_cu_cost",
		"merkle_chunk_bytes", "merkle_root_sha256", "ed25519_pubkey", "ed25519_sig",
	} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("v1 JSON unexpectedly contains %q: %s", forbidden, string(raw))
		}
	}
}

func TestValidateCertV11RejectsPartialPairsAndV1Leak(t *testing.T) {
	primes, err := oracle.DrawChallengePrimes(16)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}

	cases := []struct {
		name   string
		v11    bool
		mutate func(*oracle.TitanCertificate)
	}{
		{"merkle_chunk_without_root", true, func(c *oracle.TitanCertificate) { c.MerkleRootSHA256 = "" }},
		{"merkle_root_without_chunk", true, func(c *oracle.TitanCertificate) { c.MerkleChunkBytes = 0 }},
		{"ed25519_pub_without_sig", true, func(c *oracle.TitanCertificate) { c.Ed25519Sig = "" }},
		{"ed25519_sig_without_pub", true, func(c *oracle.TitanCertificate) { c.Ed25519Pubkey = "" }},
		{"v1_leak_merkle_and_stats", false, func(c *oracle.TitanCertificate) {
			z := uint64(0)
			c.PeakDiskBytes = &z
			c.MerkleChunkBytes = 16 << 20
		}},
		{"v11_nil_stat_pointer", true, func(c *oracle.TitanCertificate) { c.ElapsedMS = nil }},
	}

	for _, tc := range cases {
		cert := makeValidCert(t, 1000, primes, tc.v11)
		tc.mutate(cert)
		if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{}); vErr == nil {
			t.Fatalf("%s: VerifyCertV11 succeeded, want error", tc.name)
		}
	}
}

func TestEd25519SignVerifyAndKeyPerms(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey other: %v", err)
	}

	dir := t.TempDir()
	// Test all 4 supported private key encodings (32B raw seed, 64B raw key, 64-hex seed, 128-hex key).
	privFormats := []struct {
		name string
		data []byte
	}{
		{"seed_raw.key", priv.Seed()},
		{"full_raw.key", priv},
		{"seed_hex.key", []byte(hex.EncodeToString(priv.Seed()) + "\n")},
		{"full_hex.key", []byte(hex.EncodeToString(priv) + "\n")},
	}
	for _, pf := range privFormats {
		p := filepath.Join(dir, pf.name)
		if wErr := os.WriteFile(p, pf.data, 0o600); wErr != nil {
			t.Fatalf("WriteFile %s: %v", pf.name, wErr)
		}
		loaded, lErr := oracle.LoadEd25519PrivateKeyFile(p)
		if lErr != nil {
			t.Fatalf("LoadEd25519PrivateKeyFile(%s) error: %v", pf.name, lErr)
		}
		if !loaded.Equal(priv) {
			t.Fatalf("LoadEd25519PrivateKeyFile(%s) key mismatch", pf.name)
		}
	}

	// 64-byte hex seed without trailing newline must be accepted identically to CPU.
	noNL := filepath.Join(dir, "seed_hex_no_nl.key")
	if wErr := os.WriteFile(noNL, []byte(hex.EncodeToString(priv.Seed())), 0o600); wErr != nil {
		t.Fatalf("WriteFile seed_hex_no_nl: %v", wErr)
	}
	loadedNoNL, lErr := oracle.LoadEd25519PrivateKeyFile(noNL)
	if lErr != nil {
		t.Fatalf("LoadEd25519PrivateKeyFile(seed_hex_no_nl): %v", lErr)
	}
	if !loadedNoNL.Equal(priv) {
		t.Fatalf("LoadEd25519PrivateKeyFile(seed_hex_no_nl) key mismatch")
	}

	// Test both public key encodings (32B raw, 64-hex).
	pubFormats := []struct {
		name string
		data []byte
	}{
		{"pub_raw.pub", pub},
		{"pub_hex.pub", []byte(hex.EncodeToString(pub) + "\n")},
	}
	for _, pf := range pubFormats {
		p := filepath.Join(dir, pf.name)
		if wErr := os.WriteFile(p, pf.data, 0o644); wErr != nil {
			t.Fatalf("WriteFile %s: %v", pf.name, wErr)
		}
		loaded, lErr := oracle.LoadEd25519PublicKeyFile(p)
		if lErr != nil {
			t.Fatalf("LoadEd25519PublicKeyFile(%s) error: %v", pf.name, lErr)
		}
		if !loaded.Equal(pub) {
			t.Fatalf("LoadEd25519PublicKeyFile(%s) key mismatch", pf.name)
		}
	}

	// On POSIX, reject private key with 0644 permissions.
	if runtime.GOOS != "windows" {
		loosePath := filepath.Join(dir, "loose.key")
		if wErr := os.WriteFile(loosePath, priv.Seed(), 0o644); wErr != nil {
			t.Fatalf("WriteFile loose: %v", wErr)
		}
		if _, lErr := oracle.LoadEd25519PrivateKeyFile(loosePath); !errors.Is(lErr, oracle.ErrInsecureKeyPermissions) {
			t.Fatalf("0644 private key: got %v, want ErrInsecureKeyPermissions", lErr)
		}
	}

	// Key file error cases (empty path, missing, directory, bad length, corrupted 64B pub half).
	if _, lErr := oracle.LoadEd25519PrivateKeyFile(""); lErr == nil {
		t.Fatalf("empty priv path succeeded")
	}
	if _, lErr := oracle.LoadEd25519PublicKeyFile(""); lErr == nil {
		t.Fatalf("empty pub path succeeded")
	}
	if _, lErr := oracle.LoadEd25519PrivateKeyFile(filepath.Join(dir, "missing.key")); lErr == nil {
		t.Fatalf("missing priv path succeeded")
	}
	if _, lErr := oracle.LoadEd25519PublicKeyFile(filepath.Join(dir, "missing.pub")); lErr == nil {
		t.Fatalf("missing pub path succeeded")
	}
	if _, lErr := oracle.LoadEd25519PrivateKeyFile(dir); lErr == nil {
		t.Fatalf("directory priv path succeeded")
	}
	if _, lErr := oracle.LoadEd25519PublicKeyFile(dir); lErr == nil {
		t.Fatalf("directory pub path succeeded")
	}
	badPrivPath := filepath.Join(dir, "bad_len.key")
	if wErr := os.WriteFile(badPrivPath, []byte("short"), 0o600); wErr != nil {
		t.Fatalf("WriteFile bad_len: %v", wErr)
	}
	if _, lErr := oracle.LoadEd25519PrivateKeyFile(badPrivPath); !errors.Is(lErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("bad priv len: got %v, want ErrInvalidEd25519Key", lErr)
	}
	corruptFull := append([]byte(nil), priv...)
	corruptFull[63] ^= 0x01
	corruptFullPath := filepath.Join(dir, "corrupt_full.key")
	if wErr := os.WriteFile(corruptFullPath, corruptFull, 0o600); wErr != nil {
		t.Fatalf("WriteFile corrupt_full: %v", wErr)
	}
	if _, lErr := oracle.LoadEd25519PrivateKeyFile(corruptFullPath); !errors.Is(lErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("corrupt 64B priv key: got %v, want ErrInvalidEd25519Key", lErr)
	}
	badPubPath := filepath.Join(dir, "bad_len.pub")
	if wErr := os.WriteFile(badPubPath, []byte("short"), 0o600); wErr != nil {
		t.Fatalf("WriteFile bad_len.pub: %v", wErr)
	}
	if _, lErr := oracle.LoadEd25519PublicKeyFile(badPubPath); !errors.Is(lErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("bad pub len: got %v, want ErrInvalidEd25519Key", lErr)
	}
	// Invalid hex of exact 64/128 length and oversized key files (>512 bytes).
	for _, badHex := range []struct {
		name string
		body string
		pub  bool
	}{
		{"bad_seed_hex.key", strings.Repeat("z", 64), false},
		{"bad_full_hex.key", strings.Repeat("z", 128), false},
		{"oversized.key", strings.Repeat("a", 600), false},
		{"bad_pub_hex.pub", strings.Repeat("z", 64), true},
	} {
		p := filepath.Join(dir, badHex.name)
		if wErr := os.WriteFile(p, []byte(badHex.body), 0o600); wErr != nil {
			t.Fatalf("WriteFile %s: %v", badHex.name, wErr)
		}
		var lErr error
		if badHex.pub {
			_, lErr = oracle.LoadEd25519PublicKeyFile(p)
		} else {
			_, lErr = oracle.LoadEd25519PrivateKeyFile(p)
		}
		if !errors.Is(lErr, oracle.ErrInvalidEd25519Key) {
			t.Fatalf("%s: got %v, want ErrInvalidEd25519Key", badHex.name, lErr)
		}
	}

	// Full SignCertificateEd25519 -> VerifyCertificateEd25519 -> VerifyCertV11 cycle.
	primes, err := oracle.DrawChallengePrimes(16)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}
	cert := makeValidCert(t, 1000, primes, true)
	cert.CertVersion = ""
	cert.ProtocolVersion = 0
	cert.Ed25519Pubkey = ""
	cert.Ed25519Sig = ""
	cert.CertSHA256 = ""
	if sErr := oracle.SignCertificateEd25519(cert, priv); sErr != nil {
		t.Fatalf("SignCertificateEd25519 error: %v", sErr)
	}
	if vErr := oracle.VerifyCertificateEd25519(cert, pub); vErr != nil {
		t.Fatalf("VerifyCertificateEd25519 error: %v", vErr)
	}
	if vErr := oracle.VerifyCertCore(cert); vErr != nil {
		t.Fatalf("VerifyCertCore on signed cert error: %v", vErr)
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); vErr != nil {
		t.Fatalf("VerifyCertV11 with expectedPub error: %v", vErr)
	}

	// Reject expectedPub != cert pubkey.
	if vErr := oracle.VerifyCertificateEd25519(cert, otherPub); !errors.Is(vErr, oracle.ErrEd25519SignatureInvalid) {
		t.Fatalf("wrong expectedPub: got %v, want ErrEd25519SignatureInvalid", vErr)
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{ExpectedEd25519Pubkey: otherPub}); !errors.Is(vErr, oracle.ErrEd25519SignatureInvalid) {
		t.Fatalf("VerifyCertV11 wrong expectedPub: got %v", vErr)
	}

	// Reject pubkey substitution (keeping sig unchanged).
	subPub := *cert
	subPub.Ed25519Pubkey = hex.EncodeToString(otherPub)
	if vErr := oracle.VerifyCertificateEd25519(&subPub, nil); !errors.Is(vErr, oracle.ErrEd25519SignatureInvalid) {
		t.Fatalf("substituted pubkey: got %v, want ErrEd25519SignatureInvalid", vErr)
	}

	// Reject 1-bit flip in signature.
	badSigBytes, _ := hex.DecodeString(cert.Ed25519Sig)
	badSigBytes[0] ^= 0x01
	badSig := *cert
	badSig.Ed25519Sig = hex.EncodeToString(badSigBytes)
	if vErr := oracle.VerifyCertificateEd25519(&badSig, pub); !errors.Is(vErr, oracle.ErrEd25519SignatureInvalid) {
		t.Fatalf("1-bit flipped sig: got %v, want ErrEd25519SignatureInvalid", vErr)
	}

	// Reject 1-bit flip in peak_disk_bytes after signing.
	badStat := *cert
	one := uint64(1)
	badStat.PeakDiskBytes = &one
	if vErr := oracle.VerifyCertificateEd25519(&badStat, pub); vErr == nil {
		t.Fatalf("tampered peak_disk_bytes accepted by VerifyCertificateEd25519")
	}

	// Reject RequireEd25519 on unsigned v1.1 cert.
	unsigned := makeValidCert(t, 1000, primes, true)
	unsigned.Ed25519Pubkey = ""
	unsigned.Ed25519Sig = ""
	if sErr := oracle.SealCert(unsigned); sErr != nil {
		t.Fatalf("SealCert unsigned: %v", sErr)
	}
	if vErr := oracle.VerifyCertV11(unsigned, oracle.VerifyCertOptions{RequireEd25519: true}); !errors.Is(vErr, oracle.ErrEd25519SignatureRequired) {
		t.Fatalf("RequireEd25519 unsigned: got %v, want ErrEd25519SignatureRequired", vErr)
	}

	// Reject nil cert, v1 cert, or invalid key length in Sign/Verify.
	if sErr := oracle.SignCertificateEd25519(nil, priv); sErr == nil {
		t.Fatalf("Sign(nil) succeeded")
	}
	if sErr := oracle.SignCertificateEd25519(cert, ed25519.PrivateKey{1, 2, 3}); !errors.Is(sErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("Sign(bad priv): got %v", sErr)
	}
	v1Cert := makeValidCert(t, 94, primes, false)
	if sErr := oracle.SignCertificateEd25519(v1Cert, priv); sErr == nil {
		t.Fatalf("Sign(v1) succeeded")
	}
	if vErr := oracle.VerifyCertificateEd25519(nil, pub); vErr == nil {
		t.Fatalf("Verify(nil) succeeded")
	}
	if vErr := oracle.VerifyCertificateEd25519(v1Cert, nil); vErr == nil {
		t.Fatalf("Verify(v1) succeeded")
	}
	if vErr := oracle.VerifyCertificateEd25519(cert, ed25519.PublicKey{1, 2}); !errors.Is(vErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("Verify(bad expectedPub): got %v", vErr)
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{ExpectedEd25519Pubkey: ed25519.PublicKey{1, 2}}); !errors.Is(vErr, oracle.ErrInvalidEd25519Key) {
		t.Fatalf("VerifyCertV11(bad expectedPub): got %v", vErr)
	}
	// Reject malformed hex in VerifyCertificateEd25519 and oversized (>4096 B) certificate JSON.
	badHexCert := *cert
	badHexCert.Ed25519Sig = "not-hex"
	if vErr := oracle.VerifyCertificateEd25519(&badHexCert, nil); !errors.Is(vErr, oracle.ErrEd25519SignatureInvalid) {
		t.Fatalf("malformed hex sig: got %v", vErr)
	}
	hugeCert := makeValidCert(t, 94, primes, false)
	hugeCert.Engine = strings.Repeat("x", oracle.MaxCertJSONBytes)
	if sErr := oracle.SealCert(hugeCert); sErr != nil {
		t.Fatalf("SealCert huge: %v", sErr)
	}
	if vErr := oracle.VerifyCertCore(hugeCert); vErr == nil {
		t.Fatalf("VerifyCertCore accepted >4096 B certificate")
	}
}

func TestVerifyTopLimbsBinetRejects1ULP(t *testing.T) {
	// Verify F(0), F(1), F(10), F(93), F(94), F(1M) exact acceptance + +/-1 ULP rejection.
	for _, n := range []uint64{0, 1, 10, 93, 94, 1_000_000} {
		fn, _ := fibBigPair(n)
		bitlen := uint64(fn.BitLen())
		limbs := bigIntToLimbs(fn)
		top := limbs
		if len(top) > 8 {
			top = limbs[len(limbs)-8:]
		}
		if err := oracle.VerifyTopLimbsBinet(n, bitlen, top); err != nil {
			t.Fatalf("F(%d) exact failed: %v", n, err)
		}
		for idx := range top {
			plus1 := append([]uint64(nil), top...)
			plus1[idx]++
			if err := oracle.VerifyTopLimbsBinet(n, bitlen, plus1); err == nil {
				t.Fatalf("F(%d) +1 ULP on topLimbs[%d] was accepted", n, idx)
			}
			minus1 := append([]uint64(nil), top...)
			minus1[idx]--
			if err := oracle.VerifyTopLimbsBinet(n, bitlen, minus1); err == nil {
				t.Fatalf("F(%d) -1 ULP on topLimbs[%d] was accepted", n, idx)
			}
		}
	}

	// Verify F(1T) (1_000_000_000_000) via independent 1024-bit big.Float Binet derivation.
	const n1T uint64 = 1_000_000_000_000
	bitlen1T := oracle.ExactBitlen(n1T)
	top1T := deriveBinetTopLimbsTest(n1T, bitlen1T)
	if err := oracle.VerifyTopLimbsBinet(n1T, bitlen1T, top1T); err != nil {
		t.Fatalf("F(1T) valid Binet top_limbs rejected: %v", err)
	}
	for idx := range top1T {
		plus1 := append([]uint64(nil), top1T...)
		plus1[idx]++
		if err := oracle.VerifyTopLimbsBinet(n1T, bitlen1T, plus1); err == nil {
			t.Fatalf("F(1T) +1 ULP on topLimbs[%d] was accepted", idx)
		}
		minus1 := append([]uint64(nil), top1T...)
		minus1[idx]--
		if err := oracle.VerifyTopLimbsBinet(n1T, bitlen1T, minus1); err == nil {
			t.Fatalf("F(1T) -1 ULP on topLimbs[%d] was accepted", idx)
		}
	}
}

func TestTitanCertV11WorstCaseSizeUnder4KiB(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	primes, err := oracle.DrawChallengePrimes(oracle.MaxChallengePrimes)
	if err != nil {
		t.Fatalf("DrawChallengePrimes(32): %v", err)
	}

	const nWorst uint64 = 4_390_000_000_000
	bitlen := oracle.ExactBitlen(nWorst)
	totalLimbs := ((bitlen - 1) / 64) + 1
	lowLimbs := oracle.FastDoublingMod2Pow64W(nWorst, 8)
	topLimbs := deriveBinetTopLimbsTest(nWorst, bitlen)
	residues := make([]uint64, len(primes))
	for i, p := range primes {
		r, _ := oracle.FastDoublingModUint64(nWorst, p)
		residues[i] = r
	}

	peakDisk := uint64(827_900_000_000)
	ramPeak := uint64(31_890_000_000)
	elapsed := uint64(12_156_000)
	cu := uint64(0)

	cert := &oracle.TitanCertificate{
		CertVersion:      oracle.CertVersionV11,
		ProtocolVersion:  oracle.ProtocolVersion,
		Engine:           "cuda",
		Regime:           "R3",
		N:                nWorst,
		Bitlen:           bitlen,
		Limbs:            totalLimbs,
		FIBCSHA256:       strings.Repeat("a", 64),
		BoundarySHA256:   computeBoundarySHA256(nWorst, bitlen, totalLimbs, lowLimbs, topLimbs),
		LowLimbs:         lowLimbs,
		TopLimbs:         topLimbs,
		Sci:              "1.234567890123456789012345678901234e+917455740697",
		SciPrecision:     34,
		ParentCassiniOK:  true,
		StepModOK:        true,
		ChallengePrimes:  primes,
		Residues:         residues,
		PeakDiskBytes:    &peakDisk,
		RAMPeakBytes:     &ramPeak,
		ElapsedMS:        &elapsed,
		LocalCUCost:      &cu,
		MerkleChunkBytes: 16 << 20,
		MerkleRootSHA256: strings.Repeat("b", 64),
	}

	if sErr := oracle.SignCertificateEd25519(cert, priv); sErr != nil {
		t.Fatalf("SignCertificateEd25519 worst-case: %v", sErr)
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); vErr != nil {
		t.Fatalf("VerifyCertV11 worst-case: %v", vErr)
	}

	indented, err := json.MarshalIndent(cert, "", "  ")
	if err != nil {
		t.Fatalf("json.MarshalIndent: %v", err)
	}
	if len(indented) > oracle.MaxCertJSONBytes {
		t.Fatalf("worst-case indented TitanCert v1.1 size = %d bytes > %d", len(indented), oracle.MaxCertJSONBytes)
	}
}

func deriveBinetTopLimbsTest(n, bitlen uint64) []uint64 {
	const prec = 1024
	newF := func(v uint64) *big.Float { return new(big.Float).SetPrec(prec).SetUint64(v) }
	lnBig := func(x *big.Float) *big.Float {
		y := new(big.Float).SetPrec(prec).Set(x)
		const sqrts = 20
		for range sqrts {
			y.Sqrt(y)
		}
		one := newF(1)
		num := new(big.Float).SetPrec(prec).Sub(y, one)
		den := new(big.Float).SetPrec(prec).Add(y, one)
		z := new(big.Float).SetPrec(prec).Quo(num, den)
		z2 := new(big.Float).SetPrec(prec).Mul(z, z)
		sum := new(big.Float).SetPrec(prec).Set(z)
		term := new(big.Float).SetPrec(prec).Set(z)
		for k := uint64(3); ; k += 2 {
			term.Mul(term, z2)
			add := new(big.Float).SetPrec(prec).Quo(term, newF(k))
			if add.MantExp(nil) < -prec-16 {
				break
			}
			sum.Add(sum, add)
		}
		return sum.SetMantExp(sum, sqrts+1)
	}
	ln2 := lnBig(newF(2))
	sqrt5 := new(big.Float).SetPrec(prec).Sqrt(newF(5))
	phi := new(big.Float).SetPrec(prec).Quo(new(big.Float).SetPrec(prec).Add(newF(1), sqrt5), newF(2))
	log2Phi := new(big.Float).SetPrec(prec).Quo(lnBig(phi), ln2)
	halfLog2Five := new(big.Float).SetPrec(prec).Quo(lnBig(newF(5)), ln2)
	halfLog2Five.SetMantExp(halfLog2Five, -1)

	log2Val := new(big.Float).SetPrec(prec).Sub(
		new(big.Float).SetPrec(prec).Mul(newF(n), log2Phi),
		halfLog2Five,
	)
	frac := new(big.Float).SetPrec(prec).Sub(log2Val, newF(bitlen-1))

	// exp2(frac) via exp(frac * ln2 / 1024)^(1024)
	x := new(big.Float).SetPrec(prec).Mul(frac, ln2)
	y := new(big.Float).SetPrec(prec).SetMantExp(x, -10)
	sum := newF(1)
	term := newF(1)
	for k := uint64(1); k <= 90; k++ {
		term.Mul(term, y)
		term.Quo(term, newF(k))
		sum.Add(sum, term)
		if term.MantExp(nil) < -prec-16 {
			break
		}
	}
	for range 10 {
		sum.Mul(sum, sum)
	}

	totalLimbs := ((bitlen - 1) / 64) + 1
	skipped := totalLimbs - 8
	shiftExp := int((bitlen - 1) - 64*skipped)
	sum.SetMantExp(sum, shiftExp)
	topInt, _ := sum.Int(nil)
	return bigIntToLimbs(topInt)
}

func TestLoadPrivateKey_64ByteHexSeedWithoutNewline(t *testing.T) {
	t.Parallel()

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "seed_64_no_newline.key")
	hexSeed := []byte(hex.EncodeToString(priv.Seed()))
	if len(hexSeed) != ed25519.PrivateKeySize {
		t.Fatalf("unexpected hex seed length %d", len(hexSeed))
	}
	if wErr := os.WriteFile(path, hexSeed, 0o600); wErr != nil {
		t.Fatalf("WriteFile: %v", wErr)
	}
	loaded, lErr := oracle.LoadEd25519PrivateKeyFile(path)
	if lErr != nil {
		t.Fatalf("LoadEd25519PrivateKeyFile(64-byte hex seed without newline): %v", lErr)
	}
	if !loaded.Equal(priv) {
		t.Fatal("loaded private key does not match generated private key")
	}
}
