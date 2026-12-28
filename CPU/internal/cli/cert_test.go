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

func lucasBigForTest(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(2)
	}
	if n == 1 {
		return big.NewInt(1)
	}
	a, b := big.NewInt(2), big.NewInt(1)
	for i := uint64(2); i <= n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return b
}

func TestBuildVerifyAndCompareTitanCertV12LucasAndPair(t *testing.T) {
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
	fibVal := fibBigForTest(n)
	lucasVal := lucasBigForTest(n)

	// 1. Sequence Lucas (v1.2) + .lucc + Merkle + Ed25519
	luccPath := filepath.Join(dir, "l1000.lucc")
	lucasCertPath := filepath.Join(dir, "l1000.cert.json")
	lucasCert, err := BuildTitanCertificate(CertBuildConfig{
		N:                n,
		Sequence:         oracle.SequenceLucas,
		LucasResult:      lucasVal,
		Algo:             "fast",
		Duration:         10 * time.Millisecond,
		Precision:        15,
		ChallengePrimes:  16,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
		SignKeyPath:      privPath,
		CertOutPath:      lucasCertPath,
		BinOutPath:       luccPath,
	})
	if err != nil {
		t.Fatalf("BuildTitanCertificate(lucas): %v", err)
	}
	if lucasCert.CertVersion != oracle.CertVersionV12 || lucasCert.Sequence != oracle.SequenceLucas {
		t.Fatalf("unexpected lucas cert metadata: ver=%q seq=%q", lucasCert.CertVersion, lucasCert.Sequence)
	}

	vrLUCC, err := VerifyTarget(VerifyTargetConfig{
		Path:               luccPath,
		Precision:          15,
		ChallengePrimes:    16,
		MerkleChunkBytes:   fibc.DefaultMerkleChunkBytes,
		ExpectedMerkleRoot: lucasCert.LucasMerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyTarget(.lucc): %v", err)
	}
	if vrLUCC.Status != oracle.StatusVerifiedEndToEnd || vrLUCC.TargetKind != "lucc" || !vrLUCC.LucasIdentityOK || !vrLUCC.MerkleVerified {
		t.Fatalf("unexpected LUCC VerifyResult: %+v", vrLUCC)
	}

	vrLucasCert, err := VerifyTarget(VerifyTargetConfig{
		Path:               lucasCertPath,
		Precision:          15,
		ExpectedMerkleRoot: lucasCert.LucasMerkleRootSHA256,
		VerifyPubkeyPath:   pubPath,
		RequireEd25519:     true,
	})
	if err != nil {
		t.Fatalf("VerifyTarget(lucas cert): %v", err)
	}
	if vrLucasCert.Status != oracle.StatusCertConsistentNotE2E || !vrLucasCert.Ed25519Verified || !vrLucasCert.LucasIdentityOK {
		t.Fatalf("unexpected lucas cert VerifyResult: %+v", vrLucasCert)
	}

	loadedLucas, err := LoadAndVerifyCertFile(lucasCertPath, pubPath, true)
	if err != nil {
		t.Fatalf("LoadAndVerifyCertFile(lucas): %v", err)
	}
	for _, vr := range []*VerifyResult{vrLUCC, vrLucasCert} {
		rep, cErr := CompareVerifyResultToCert(vr, loadedLucas)
		if cErr != nil || !rep.Match {
			t.Fatalf("CompareVerifyResultToCert(%s) failed: rep=%+v err=%v", vr.TargetKind, rep, cErr)
		}
		var buf bytes.Buffer
		if wErr := WriteVerifyReport(&buf, vr); wErr != nil {
			t.Fatalf("WriteVerifyReport(%s): %v", vr.TargetKind, wErr)
		}
		if wErr := WriteCompareReport(&buf, rep); wErr != nil {
			t.Fatalf("WriteCompareReport(%s): %v", vr.TargetKind, wErr)
		}
		if !strings.Contains(buf.String(), "CERT_COMPARE: MATCH") || !strings.Contains(buf.String(), "lucc_sha256") {
			t.Errorf("unexpected lucas report:\n%s", buf.String())
		}
	}

	// 2. Sequence Pair (v1.2) + bi-frame FIBC+LUCC + Merkle + Ed25519
	pairBinPath := filepath.Join(dir, "p1000.pair")
	pairCertPath := filepath.Join(dir, "p1000.cert.json")
	pairCert, err := BuildTitanCertificate(CertBuildConfig{
		N:                n,
		Sequence:         oracle.SequencePair,
		Result:           fibVal,
		LucasResult:      lucasVal,
		Algo:             "matrix",
		Duration:         12 * time.Millisecond,
		Precision:        7,
		ChallengePrimes:  16,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
		SignKeyPath:      privPath,
		CertOutPath:      pairCertPath,
		BinOutPath:       pairBinPath,
	})
	if err != nil {
		t.Fatalf("BuildTitanCertificate(pair): %v", err)
	}

	vrPairBin, err := VerifyTarget(VerifyTargetConfig{
		Path:               pairBinPath,
		Precision:          7,
		ChallengePrimes:    16,
		MerkleChunkBytes:   fibc.DefaultMerkleChunkBytes,
		ExpectedMerkleRoot: pairCert.MerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyTarget(pair bin): %v", err)
	}
	if vrPairBin.TargetKind != "pair" || vrPairBin.Sequence != oracle.SequencePair || !vrPairBin.LucasIdentityOK {
		t.Fatalf("unexpected pair bin VerifyResult: %+v", vrPairBin)
	}

	loadedPair, err := LoadAndVerifyCertFile(pairCertPath, pubPath, true)
	if err != nil {
		t.Fatalf("LoadAndVerifyCertFile(pair): %v", err)
	}
	pairRep, err := CompareVerifyResultToCert(vrPairBin, loadedPair)
	if err != nil || !pairRep.Match {
		t.Fatalf("CompareVerifyResultToCert(pair): rep=%+v err=%v", pairRep, err)
	}
	var pairBuf bytes.Buffer
	if wErr := WriteVerifyReport(&pairBuf, vrPairBin); wErr != nil {
		t.Fatalf("WriteVerifyReport(pair): %v", wErr)
	}
	if wErr := WriteCompareReport(&pairBuf, pairRep); wErr != nil {
		t.Fatalf("WriteCompareReport(pair): %v", wErr)
	}
	if !strings.Contains(pairBuf.String(), "sequence=pair") || !strings.Contains(pairBuf.String(), "CERT_COMPARE: MATCH") {
		t.Errorf("unexpected pair report:\n%s", pairBuf.String())
	}

	// 3. Negative witnesses: cross-sequence compare (fib vs lucas), tampered .lucc, bad mixed order (LUCC before FIBC)
	fibCert, err := BuildTitanCertificate(CertBuildConfig{
		N:         n,
		Result:    fibVal,
		Algo:      "fast",
		Precision: 15,
	})
	if err != nil {
		t.Fatalf("BuildTitanCertificate(fib): %v", err)
	}
	crossRep, err := CompareVerifyResultToCert(vrLucasCert, fibCert)
	if err != nil || crossRep.Match {
		t.Fatalf("expected fib vs lucas mismatch, got rep=%+v err=%v", crossRep, err)
	}

	tamperedLUCC := filepath.Join(dir, "tampered.lucc")
	rawLUCC, _ := os.ReadFile(luccPath)
	rawLUCC[len(rawLUCC)-1] ^= 0x01
	_ = os.WriteFile(tamperedLUCC, rawLUCC, 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: tamperedLUCC, ChallengePrimes: 16}); vErr == nil {
		t.Error("expected tampered .lucc verification failure")
	}

	// Invalid mixed stream: LUCC followed by FIBC must be rejected.
	reversedPair := filepath.Join(dir, "reversed.bin")
	var revBuf bytes.Buffer
	_ = fibc.WriteLucasBigInt(&revBuf, n, lucasVal)
	_ = fibc.WriteBigInt(&revBuf, n, fibVal)
	_ = os.WriteFile(reversedPair, revBuf.Bytes(), 0o600)
	if _, vErr := VerifyTarget(VerifyTargetConfig{Path: reversedPair, ChallengePrimes: 16}); vErr == nil {
		t.Error("expected reversed LUCC+FIBC stream rejection")
	}

	// Corrupt Lucas value passed to BuildTitanCertificate fails closed.
	badLucas := new(big.Int).Add(lucasVal, big.NewInt(1))
	if _, bErr := BuildTitanCertificate(CertBuildConfig{N: n, Sequence: oracle.SequenceLucas, LucasResult: badLucas, Precision: 7}); bErr == nil {
		t.Error("expected BuildTitanCertificate(lucas) failure on corrupted L(n)")
	}
}
