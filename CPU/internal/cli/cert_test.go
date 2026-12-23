package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/oracle"
)

func fibBigForTest(n uint64) *big.Int {
	a, b := big.NewInt(0), big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return a
}

func TestBuildVerifyAndCompareTitanCertificate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	privPath := filepath.Join(dir, "ed25519.priv")
	pubPath := filepath.Join(dir, "ed25519.pub")
	if wErr := os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600); wErr != nil {
		t.Fatalf("write priv: %v", wErr)
	}
	if wErr := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o644); wErr != nil {
		t.Fatalf("write pub: %v", wErr)
	}

	const n uint64 = 1000
	val := fibBigForTest(n)
	binPath := filepath.Join(dir, "f1000.fibc")
	certPath := filepath.Join(dir, "f1000.cert.json")

	cert, err := BuildTitanCertificate(CertBuildConfig{
		N:                n,
		Result:           val,
		Algo:             "fast",
		Duration:         15 * time.Millisecond,
		Precision:        34,
		ChallengePrimes:  16,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
		SignKeyPath:      privPath,
		CertOutPath:      certPath,
		BinOutPath:       binPath,
	})
	if err != nil {
		t.Fatalf("BuildTitanCertificate: %v", err)
	}

	// Verify emitted .fibc stream -> VERIFIED_END_TO_END
	vrFIBC, err := VerifyTarget(VerifyTargetConfig{
		Path:               binPath,
		Precision:          34,
		ChallengePrimes:    16,
		MerkleChunkBytes:   fibc.DefaultMerkleChunkBytes,
		ExpectedMerkleRoot: cert.MerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyTarget(.fibc): %v", err)
	}
	if vrFIBC.Status != oracle.StatusVerifiedEndToEnd || !vrFIBC.MerkleVerified || vrFIBC.FIBCSHA256 != cert.FIBCSHA256 {
		t.Fatalf("unexpected FIBC VerifyResult: %+v", vrFIBC)
	}

	// Verify emitted .cert.json -> CERT_CONSISTENT_NOT_E2E_PROOF + Ed25519
	vrCert, err := VerifyTarget(VerifyTargetConfig{
		Path:               certPath,
		Precision:          34,
		ExpectedMerkleRoot: cert.MerkleRootSHA256,
		VerifyPubkeyPath:   pubPath,
		RequireEd25519:     true,
	})
	if err != nil {
		t.Fatalf("VerifyTarget(.cert.json): %v", err)
	}
	if vrCert.Status != oracle.StatusCertConsistentNotE2E || !vrCert.Ed25519Verified || !vrCert.MerkleVerified {
		t.Fatalf("unexpected Cert VerifyResult: %+v", vrCert)
	}

	// LoadAndVerifyCertFile + CompareVerifyResultToCert (both cert-vs-cert and fibc-vs-cert)
	loaded, err := LoadAndVerifyCertFile(certPath, pubPath, true)
	if err != nil {
		t.Fatalf("LoadAndVerifyCertFile: %v", err)
	}
	for _, vr := range []*VerifyResult{vrCert, vrFIBC} {
		rep, cErr := CompareVerifyResultToCert(vr, loaded)
		if cErr != nil {
			t.Fatalf("CompareVerifyResultToCert(%s): %v", vr.TargetKind, cErr)
		}
		if !rep.Match {
			t.Fatalf("expected match for %s, got diffs=%+v", vr.TargetKind, rep.Diffs)
		}
		var outBuf bytes.Buffer
		if wErr := WriteVerifyReport(&outBuf, vr); wErr != nil {
			t.Fatalf("WriteVerifyReport: %v", wErr)
		}
		if wErr := WriteCompareReport(&outBuf, rep); wErr != nil {
			t.Fatalf("WriteCompareReport: %v", wErr)
		}
		if !strings.Contains(outBuf.String(), "CERT_COMPARE: MATCH") {
			t.Errorf("missing MATCH in report:\n%s", outBuf.String())
		}
	}

	// Negative cases: tampered FIBC, wrong merkle root, wrong bitlen, wrong F(n) value
	tamperedBin := filepath.Join(dir, "tampered.fibc")
	rawBin, _ := os.ReadFile(binPath)
	rawBin[len(rawBin)-1] ^= 0x01
	_ = os.WriteFile(tamperedBin, rawBin, 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: tamperedBin, ChallengePrimes: 16}); vErr == nil {
		t.Error("expected tampered .fibc verification failure")
	}

	if _, vErr := VerifyTarget(VerifyTargetConfig{
		Path:               binPath,
		ChallengePrimes:    16,
		MerkleChunkBytes:   fibc.DefaultMerkleChunkBytes,
		ExpectedMerkleRoot: strings.Repeat("0", 64),
	}); vErr == nil {
		t.Error("expected merkle root mismatch failure on .fibc")
	}

	if _, vErr := VerifyTarget(VerifyTargetConfig{
		Path:               certPath,
		ExpectedMerkleRoot: strings.Repeat("0", 64),
	}); vErr == nil {
		t.Error("expected merkle root mismatch failure on .cert.json")
	}

	// Corrupt result passed to BuildTitanCertificate fails closed (M1/M2/bitlen)
	wrongVal := new(big.Int).Add(val, big.NewInt(1))
	if _, bErr := BuildTitanCertificate(CertBuildConfig{N: n, Result: wrongVal, Precision: 7}); bErr == nil {
		t.Error("expected BuildTitanCertificate failure on wrong F(n) value")
	}
	if _, bErr := BuildTitanCertificate(CertBuildConfig{N: n, Result: nil, Precision: 7}); bErr == nil {
		t.Error("expected BuildTitanCertificate failure on nil value")
	}
	if _, bErr := BuildTitanCertificate(CertBuildConfig{N: oracle.MaxSupportedIndex + 1, Result: val, Precision: 7}); bErr == nil {
		t.Error("expected BuildTitanCertificate failure on index > max")
	}
	if _, bErr := BuildTitanCertificate(CertBuildConfig{N: n, Result: val, Precision: 7, SignKeyPath: filepath.Join(dir, "missing.key")}); bErr == nil {
		t.Error("expected BuildTitanCertificate failure on missing sign key")
	}

	// Report nil & mismatch formatting
	if wErr := WriteVerifyReport(&bytes.Buffer{}, nil); wErr != nil {
		t.Errorf("WriteVerifyReport(nil): %v", wErr)
	}
	if wErr := WriteCompareReport(&bytes.Buffer{}, nil); wErr != nil {
		t.Errorf("WriteCompareReport(nil): %v", wErr)
	}
	if _, cErr := CompareVerifyResultToCert(nil, loaded); cErr == nil {
		t.Error("expected nil CompareVerifyResultToCert error")
	}
	if _, cErr := CompareVerifyResultToCert(&VerifyResult{}, loaded); cErr == nil {
		t.Error("expected empty VerifyResult CompareVerifyResultToCert error")
	}
	diffCert := *loaded
	diffCert.FIBCSHA256 = strings.Repeat("0", 64)
	diffRep, err := CompareVerifyResultToCert(vrCert, &diffCert)
	if err != nil || diffRep.Match {
		t.Fatalf("expected mismatch report, got (%+v, %v)", diffRep, err)
	}
	var diffOut bytes.Buffer
	if wErr := WriteCompareReport(&diffOut, diffRep); wErr != nil || !strings.Contains(diffOut.String(), "MISMATCH") || !strings.Contains(diffOut.String(), "DIFF") {
		t.Errorf("unexpected mismatch report: %q err=%v", diffOut.String(), wErr)
	}

	// Additional coverage: F(0) unsigned cert without bin output, bad cert JSON, oversized cert, bad sci, wrong pubkey
	cert0, err := BuildTitanCertificate(CertBuildConfig{
		N:           0,
		Result:      big.NewInt(0),
		Algo:        "",
		Precision:   7,
		CertOutPath: filepath.Join(dir, "f0.cert.json"),
	})
	if err != nil || cert0.Sci != "0" || cert0.Engine != "fibcalc" {
		t.Fatalf("BuildTitanCertificate(0): (%+v, %v)", cert0, err)
	}
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: filepath.Join(dir, "f0.cert.json")}); vErr != nil {
		t.Fatalf("VerifyTarget(f0): %v", vErr)
	}
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: filepath.Join(dir, "nonexistent.fibc")}); vErr == nil {
		t.Error("expected missing file verify error")
	}
	if _, vErr := LoadAndVerifyCertFile(filepath.Join(dir, "nonexistent.json"), "", false); vErr == nil {
		t.Error("expected missing cert file error")
	}
	oversizedCert := filepath.Join(dir, "oversized.json")
	_ = os.WriteFile(oversizedCert, make([]byte, oracle.MaxCertFileBytes+10), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: oversizedCert}); vErr == nil {
		t.Error("expected oversized cert rejection")
	}
	badJSON := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(badJSON, []byte(`{"not_a_cert":true}`), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: badJSON}); vErr == nil {
		t.Error("expected unknown field cert rejection")
	}
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: certPath, VerifyPubkeyPath: filepath.Join(dir, "missing.pub")}); vErr == nil {
		t.Error("expected missing pubkey error")
	}
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: binPath, ChallengePrimes: 5}); vErr == nil {
		t.Error("expected invalid challenge primes count error")
	}
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: binPath, MerkleChunkBytes: 3 << 20}); vErr == nil {
		t.Error("expected invalid merkle chunk error")
	}
	// Corrupt bitlen inside FIBC header (valid FIBC magic/header but wrong bitlen for F(10))
	badBitlen := filepath.Join(dir, "badbitlen.fibc")
	var bb bytes.Buffer
	_ = fibc.WriteBigInt(&bb, 10, big.NewInt(1)) // F(10) is 55 (6 bits), not 1 (1 bit)
	_ = os.WriteFile(badBitlen, bb.Bytes(), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: badBitlen}); vErr == nil {
		t.Error("expected wrong bitlen FIBC verification failure")
	}
	// Wrong low limbs (same bitlen as F(10)=55 (6 bits), different value 54)
	badLow := filepath.Join(dir, "badlow.fibc")
	var blBuf bytes.Buffer
	_ = fibc.WriteBigInt(&blBuf, 10, big.NewInt(54))
	_ = os.WriteFile(badLow, blBuf.Bytes(), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: badLow}); vErr == nil {
		t.Error("expected wrong low_limbs FIBC verification failure")
	}
	// F(1000) with corrupted middle limb (same bitlen, same low & top 8 limbs, fails modular residue)
	badMid := filepath.Join(dir, "badmid.fibc")
	val2000 := fibBigForTest(2000) // ~1389 bits = 22 limbs (> 16 boundary limbs)
	midCorrupt := new(big.Int).Set(val2000)
	midCorrupt.SetBit(midCorrupt, 64*10+5, 1-midCorrupt.Bit(64*10+5))
	var bmBuf bytes.Buffer
	_ = fibc.WriteBigInt(&bmBuf, 2000, midCorrupt)
	_ = os.WriteFile(badMid, bmBuf.Bytes(), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: badMid}); vErr == nil {
		t.Error("expected middle-limb corruption to fail modular challenge verification")
	}

	// WriteVerifyReport & WriteCompareReport write error paths + fallback engine label
	for failAfter := range 5 {
		if wErr := WriteVerifyReport(&failingCertWriter{failAfter: failAfter}, vrCert); wErr == nil {
			t.Errorf("expected WriteVerifyReport error after %d writes", failAfter)
		}
	}
	if wErr := WriteCompareReport(&failingCertWriter{failAfter: 0}, diffRep); wErr == nil {
		t.Error("expected WriteCompareReport write error")
	}
	if certEngineOrDefault(nil, "fallback") != "fallback" {
		t.Error("expected fallback engine name")
	}
	// Verify cert with sci mismatch fails
	badSciCert := *loaded
	badSciCert.Sci = "9.999999999999999999999999999999999e+208"
	badSciCert.Ed25519Pubkey = ""
	badSciCert.Ed25519Sig = ""
	_ = oracle.SealCert(&badSciCert)
	badSciPath := filepath.Join(dir, "badsci.cert.json")
	_ = WriteCertToFile(badSciPath, &badSciCert)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: badSciPath}); vErr == nil {
		t.Error("expected sci61 mismatch rejection on cert")
	}
}

type failingCertWriter struct{ failAfter int }

func (w *failingCertWriter) Write(p []byte) (int, error) {
	if w.failAfter <= 0 {
		return 0, os.ErrClosed
	}
	w.failAfter--
	return len(p), nil
}
