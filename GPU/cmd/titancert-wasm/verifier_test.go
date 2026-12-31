package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"math/bits"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func buildTestFibAndLucas(n uint64) (fn, ln *big.Int) {
	a := big.NewInt(0)
	b := big.NewInt(1)
	if n > 0 {
		for bit := bits.Len64(n) - 1; bit >= 0; bit-- {
			twoB := new(big.Int).Lsh(b, 1)
			twoBMinusA := new(big.Int).Sub(twoB, a)
			c := new(big.Int).Mul(a, twoBMinusA)
			d := new(big.Int).Add(new(big.Int).Mul(a, a), new(big.Int).Mul(b, b))
			if ((n >> uint(bit)) & 1) != 0 {
				a = d
				b = new(big.Int).Add(c, d)
			} else {
				a = c
				b = d
			}
		}
	}
	if n == 0 {
		return big.NewInt(0), big.NewInt(2)
	}
	twoB := new(big.Int).Lsh(b, 1)
	return a, new(big.Int).Sub(twoB, a)
}

func bigIntToLimbs(v *big.Int) (limbs []uint64, bitlen uint64) {
	if v.Sign() == 0 {
		return nil, 0
	}
	bitlen = uint64(v.BitLen())
	words := v.Bits()
	limbs = make([]uint64, len(words))
	for i, w := range words {
		limbs[i] = uint64(w)
	}
	return limbs, bitlen
}

func buildSignedTestCert(t *testing.T, n uint64, seq, engine, version string, priv ed25519.PrivateKey) string {
	t.Helper()

	fn, ln := buildTestFibAndLucas(n)
	primes, err := oracle.DrawChallengePrimes(16)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}

	var (
		fibSum *fibc.FrameSummary
		lucSum *fibc.LucasFrameSummary
		fibMB  *fibc.MerkleBuilder
		lucMB  *fibc.MerkleBuilder
	)
	if seq != oracle.SequenceLucas {
		limbs, bl := bigIntToLimbs(fn)
		var buf bytes.Buffer
		if _, wErr := fibc.WriteFrame(&buf, n, bl, limbs); wErr != nil {
			t.Fatalf("WriteFrame: %v", wErr)
		}
		fibSum, err = fibc.InspectSingleFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("InspectSingleFrame: %v", err)
		}
		fibMB, _ = fibc.NewMerkleBuilder(fibc.DefaultMerkleChunkBytes)
		_, _ = fibMB.Write(buf.Bytes())
	}
	if seq == oracle.SequenceLucas || seq == oracle.SequencePair {
		limbs, bl := bigIntToLimbs(ln)
		var buf bytes.Buffer
		if _, wErr := fibc.WriteLucasFrame(&buf, n, bl, limbs); wErr != nil {
			t.Fatalf("WriteLucasFrame: %v", wErr)
		}
		lucSum, err = fibc.InspectSingleLucasFrame(bytes.NewReader(buf.Bytes()), primes)
		if err != nil {
			t.Fatalf("InspectSingleLucasFrame: %v", err)
		}
		lucMB, _ = fibc.NewMerkleBuilder(fibc.DefaultMerkleChunkBytes)
		_, _ = lucMB.Write(buf.Bytes())
	}

	cert := &oracle.TitanCertificate{
		CertVersion:     version,
		ProtocolVersion: oracle.ProtocolVersion,
		Engine:          engine,
		Regime:          "R1",
		N:               n,
		SciPrecision:    7,
		ParentCassiniOK: true,
		StepModOK:       true,
		ChallengePrimes: primes,
	}
	if version != oracle.CertVersionV1 {
		var zero, ram, ms uint64 = 0, 1024, 5
		cert.PeakDiskBytes = &zero
		cert.RAMPeakBytes = &ram
		cert.ElapsedMS = &ms
		cert.LocalCUCost = &zero
		cert.MerkleChunkBytes = fibc.DefaultMerkleChunkBytes
	}
	if fibSum != nil {
		sci, sErr := fibc.FormatScientific61(fibSum.Bitlen, fibSum.TopLimbs, fibSum.Limbs <= fibc.BoundaryLimbWindow, 7)
		if sErr != nil {
			t.Fatalf("FormatScientific61: %v", sErr)
		}
		cert.Bitlen = fibSum.Bitlen
		cert.Limbs = fibSum.Limbs
		cert.FIBCSHA256 = fibSum.FIBCSHA256
		cert.BoundarySHA256 = fibSum.BoundarySHA256
		cert.LowLimbs = fibSum.LowLimbs
		cert.TopLimbs = fibSum.TopLimbs
		cert.Sci = sci
		cert.Residues = fibSum.Residues
		if version != oracle.CertVersionV1 {
			root, _, _ := fibMB.Sum()
			cert.MerkleRootSHA256 = hex.EncodeToString(root[:])
		}
	}
	if lucSum != nil {
		idOK := true
		lSci, sErr := fibc.FormatScientific61(lucSum.Bitlen, lucSum.TopLimbs, lucSum.Limbs <= fibc.BoundaryLimbWindow, 7)
		if sErr != nil {
			t.Fatalf("FormatScientific61 lucas: %v", sErr)
		}
		cert.Sequence = seq
		cert.LucasBitlen = lucSum.Bitlen
		cert.LucasLimbs = lucSum.Limbs
		cert.LUCCSHA256 = lucSum.LUCCSHA256
		cert.LucasBoundarySHA256 = lucSum.LucasBoundarySHA256
		cert.LucasLowLimbs = lucSum.LowLimbs
		cert.LucasTopLimbs = lucSum.TopLimbs
		cert.LucasSci = lSci
		cert.LucasResidues = lucSum.Residues
		cert.LucasIdentityOK = &idOK
		root, _, _ := lucMB.Sum()
		cert.LucasMerkleRootSHA256 = hex.EncodeToString(root[:])
	}

	if priv != nil {
		if sErr := oracle.SignCertificateEd25519(cert, priv); sErr != nil {
			t.Fatalf("SignCertificateEd25519: %v", sErr)
		}
	} else {
		digest, cErr := oracle.ComputeCertSHA256(cert)
		if cErr != nil {
			t.Fatalf("ComputeCertSHA256: %v", cErr)
		}
		cert.CertSHA256 = digest
	}
	raw, err := json.Marshal(cert)
	if err != nil {
		t.Fatalf("json.Marshal cert: %v", err)
	}
	return string(raw)
}

func TestVerifyCertJSONVersionsEd25519AndPROTO04(t *testing.T) {
	t.Parallel()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	pubHex := hex.EncodeToString(pub)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	otherPubHex := hex.EncodeToString(otherPub)

	// 1. v1 (unsigned), v1.1 (signed), v1.2 lucas (signed), v1.2 pair (signed).
	v1JSON := buildSignedTestCert(t, 94, oracle.SequenceFib, "inproc", oracle.CertVersionV1, nil)
	resV1 := VerifyCertJSON(v1JSON, "", false)
	if !resV1.OK || resV1.Status != oracle.StatusCertConsistentNotE2E || resV1.CertVersion != oracle.CertVersionV1 || resV1.N != "94" || resV1.Ed25519Present {
		t.Fatalf("VerifyCertJSON(v1) unexpected: %+v", resV1)
	}

	v11JSON := buildSignedTestCert(t, 1000, oracle.SequenceFib, "cuda", oracle.CertVersionV11, priv)
	resV11 := VerifyCertJSON(v11JSON, pubHex, true)
	if !resV11.OK || resV11.Status != oracle.StatusCertConsistentNotE2E || !resV11.Ed25519Verified || resV11.Sequence != oracle.SequenceFib {
		t.Fatalf("VerifyCertJSON(v1.1 signed) unexpected: %+v", resV11)
	}

	v12LucJSON := buildSignedTestCert(t, 1000, oracle.SequenceLucas, "cuda", oracle.CertVersionV12, priv)
	resLuc := VerifyCertJSON(v12LucJSON, pubHex, true)
	if !resLuc.OK || resLuc.Sequence != oracle.SequenceLucas || resLuc.LUCCSHA256 == "" || resLuc.FIBCSHA256 != "" || resLuc.LucasIdentityOK == nil || !*resLuc.LucasIdentityOK {
		t.Fatalf("VerifyCertJSON(v1.2 lucas) unexpected: %+v", resLuc)
	}

	v12PairJSON := buildSignedTestCert(t, 1000, oracle.SequencePair, "cuda", oracle.CertVersionV12, priv)
	resPair := VerifyCertJSON(v12PairJSON, pubHex, true)
	if !resPair.OK || resPair.Sequence != oracle.SequencePair || resPair.FIBCSHA256 == "" || resPair.LUCCSHA256 == "" || !resPair.Ed25519Verified {
		t.Fatalf("VerifyCertJSON(v1.2 pair) unexpected: %+v", resPair)
	}

	// 2. PROTO-04 negative witnesses (SEC-P6-03).
	if res := VerifyCertJSON("", "", false); res.OK {
		t.Error("expected empty cert JSON rejection")
	}
	if res := VerifyCertJSON(strings.Repeat(" ", oracle.MaxCertPairJSONBytes+1), "", false); res.OK {
		t.Error("expected > 6144B cert rejection")
	}
	// Oversized v1.1 (> 4096B, <= 6144B) must also be rejected!
	paddedV11 := v11JSON + strings.Repeat(" ", oracle.MaxCertJSONBytes+16-len(v11JSON))
	if res := VerifyCertJSON(paddedV11, "", false); res.OK {
		t.Error("expected > 4096B v1.1 cert rejection")
	}
	// Unknown JSON field (DisallowUnknownFields).
	unknownFieldJSON := strings.TrimSuffix(v11JSON, "}") + `,"rogue_field":1}`
	if res := VerifyCertJSON(unknownFieldJSON, "", false); res.OK {
		t.Error("expected unknown JSON field rejection")
	}
	// Wrong Ed25519 pubkey, invalid pubkey hex, required Ed25519 on unsigned cert.
	if res := VerifyCertJSON(v11JSON, otherPubHex, true); res.OK {
		t.Error("expected wrong Ed25519 pubkey rejection")
	}
	if res := VerifyCertJSON(v11JSON, "not-hex", false); res.OK {
		t.Error("expected malformed pubkeyHex rejection")
	}
	if res := VerifyCertJSON(v1JSON, "", true); res.OK {
		t.Error("expected unsigned v1 rejection when requireEd25519=true")
	}
	// Tampered sci mismatch against top_limbs.
	tamperedSci := strings.Replace(v11JSON, `"sci":"`, `"sci":"9`, 1)
	if res := VerifyCertJSON(tamperedSci, "", false); res.OK {
		t.Error("expected tampered sci rejection")
	}
}

func TestCompareCertsJSONMatchAndMismatch(t *testing.T) {
	t.Parallel()

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	pairCPU := buildSignedTestCert(t, 1000, oracle.SequencePair, "fibcalc", oracle.CertVersionV12, priv)
	pairGPU := buildSignedTestCert(t, 1000, oracle.SequencePair, "cuda", oracle.CertVersionV12, priv)
	resMatch := CompareCertsJSON(pairCPU, pairGPU)
	if !resMatch.OK || !resMatch.Match || resMatch.Status != "CERT_COMPARE_MATCH" || resMatch.Sequence != oracle.SequencePair || resMatch.EngineLeft != "fibcalc" || resMatch.EngineRight != "cuda" {
		t.Fatalf("CompareCertsJSON(pair match) unexpected: %+v", resMatch)
	}

	// Cross-sequence mismatch (fib vs lucas).
	fibCert := buildSignedTestCert(t, 1000, oracle.SequenceFib, "fibcalc", oracle.CertVersionV11, priv)
	lucCert := buildSignedTestCert(t, 1000, oracle.SequenceLucas, "cuda", oracle.CertVersionV12, priv)
	resMis := CompareCertsJSON(fibCert, lucCert)
	if resMis.OK || resMis.Match || resMis.Status != "CERT_COMPARE_MISMATCH" || len(resMis.Diffs) == 0 {
		t.Fatalf("CompareCertsJSON(fib vs lucas) unexpected: %+v", resMis)
	}

	// Invalid / empty / oversized inputs rejected.
	if res := CompareCertsJSON("", lucCert); res.OK || res.Status != statusVerificationFailed {
		t.Errorf("CompareCertsJSON(empty left) unexpected: %+v", res)
	}
	if res := CompareCertsJSON(fibCert, "{bad}"); res.OK || res.Status != statusVerificationFailed {
		t.Errorf("CompareCertsJSON(bad right) unexpected: %+v", res)
	}
	if res := CompareCertsJSON(strings.Repeat(" ", oracle.MaxCertPairJSONBytes+1), lucCert); res.OK {
		t.Errorf("CompareCertsJSON(oversized left) unexpected: %+v", res)
	}
}

func TestFrameVerifierGoldenVectorsAndChunkBoundaries(t *testing.T) {
	t.Parallel()

	contractsDir := filepath.Join("..", "..", "contracts")
	cases := []struct {
		file       string
		kind       string
		wantSeq    string
		wantN      string
		wantBitlen string
	}{
		{"fib_0.fibc", "fibc", oracle.SequenceFib, "0", "0"},
		{"fib_1.fibc", "fibc", oracle.SequenceFib, "1", "1"},
		{"fib_2.fibc", "fibc", oracle.SequenceFib, "2", "1"},
		{"fib_10.fibc", "fibc", oracle.SequenceFib, "10", "6"},
		{"fib_93.fibc", "fibc", oracle.SequenceFib, "93", "64"},
		{"fib_94.fibc", "fibc", oracle.SequenceFib, "94", "65"},
		{"lucas_0.lucc", "lucc", oracle.SequenceLucas, "0", "2"},
		{"lucas_1.lucc", "lucc", oracle.SequenceLucas, "1", "1"},
		{"lucas_2.lucc", "lucc", oracle.SequenceLucas, "2", "2"},
		{"lucas_10.lucc", "lucc", oracle.SequenceLucas, "10", "7"},
		{"lucas_92.lucc", "lucc", oracle.SequenceLucas, "92", "64"},
		{"lucas_93.lucc", "lucc", oracle.SequenceLucas, "93", "65"},
	}

	for _, tc := range cases {
		raw, err := os.ReadFile(filepath.Join(contractsDir, tc.file))
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		mb, _ := fibc.NewMerkleBuilder(fibc.DefaultMerkleChunkBytes)
		_, _ = mb.Write(raw)
		wantRoot, _, _ := mb.Sum()
		wantRootHex := hex.EncodeToString(wantRoot[:])

		// Stream 3 bytes at a time to stress-test unaligned header and limb splitting.
		fv, err := NewFrameVerifier(tc.kind, fibc.DefaultMerkleChunkBytes, wantRootHex)
		if err != nil {
			t.Fatalf("NewFrameVerifier(%s): %v", tc.file, err)
		}
		for off := 0; off < len(raw); off += 3 {
			end := min(off+3, len(raw))
			if pErr := fv.PushChunk(raw[off:end]); pErr != nil {
				t.Fatalf("PushChunk(%s): %v", tc.file, pErr)
			}
		}
		res := fv.Finish(16)
		if !res.OK || res.Status != oracle.StatusVerifiedEndToEnd || res.Sequence != tc.wantSeq || res.N != tc.wantN || !res.MerkleVerified || res.MerkleProof == nil {
			t.Fatalf("Finish(%s) unexpected: %+v", tc.file, res)
		}
		if tc.kind == "fibc" && res.Bitlen != tc.wantBitlen {
			t.Errorf("%s bitlen=%s want %s", tc.file, res.Bitlen, tc.wantBitlen)
		}
		if tc.kind == "lucc" && (res.LucasBitlen != tc.wantBitlen || res.LucasIdentityOK == nil || !*res.LucasIdentityOK) {
			t.Errorf("%s lucas unexpected: %+v", tc.file, res)
		}
	}
}

func TestFrameVerifierPairAndMultiChunkMerkleProof(t *testing.T) {
	t.Parallel()

	// 1. Pair bi-frame stream (FIBC + LUCC for N=1000) auto-detected and explicit pair mode.
	fn, ln := buildTestFibAndLucas(1000)
	fibLimbs, fibBL := bigIntToLimbs(fn)
	lucLimbs, lucBL := bigIntToLimbs(ln)
	var pairBuf bytes.Buffer
	wantFibSHA, err := fibc.WriteFrame(&pairBuf, 1000, fibBL, fibLimbs)
	if err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	wantLucSHA, err := fibc.WriteLucasFrame(&pairBuf, 1000, lucBL, lucLimbs)
	if err != nil {
		t.Fatalf("WriteLucasFrame: %v", err)
	}
	fvPair, err := NewFrameVerifier("pair", fibc.DefaultMerkleChunkBytes, "")
	if err != nil {
		t.Fatalf("NewFrameVerifier(pair): %v", err)
	}
	if pErr := fvPair.PushChunk(pairBuf.Bytes()); pErr != nil {
		t.Fatalf("PushChunk(pair): %v", pErr)
	}
	resPair := fvPair.Finish(32)
	if !resPair.OK || resPair.TargetKind != "pair" || resPair.Sequence != oracle.SequencePair || resPair.FIBCSHA256 != wantFibSHA || resPair.LUCCSHA256 != wantLucSHA || resPair.ChallengePrimesCount != 32 {
		t.Fatalf("Finish(pair) unexpected: %+v", resPair)
	}

	// 2. Real multi-chunk frame (> 1 MiB using F(13_000_000) ~ 1.13 MiB) with MinMerkleChunkBytes=1MiB.
	bigF, _ := buildTestFibAndLucas(13_000_000)
	bigLimbs, bigBL := bigIntToLimbs(bigF)
	var bigBuf bytes.Buffer
	if _, wErr := fibc.WriteFrame(&bigBuf, 13_000_000, bigBL, bigLimbs); wErr != nil {
		t.Fatalf("WriteFrame(13M): %v", wErr)
	}
	rawBig := bigBuf.Bytes()
	if uint64(len(rawBig)) <= fibc.MinMerkleChunkBytes {
		t.Fatalf("expected > 1 MiB frame, got %d bytes", len(rawBig))
	}

	fvBig, err := NewFrameVerifier("auto", fibc.MinMerkleChunkBytes, "")
	if err != nil {
		t.Fatalf("NewFrameVerifier(13M): %v", err)
	}
	for off := 0; off < len(rawBig); off += 262144 {
		end := min(off+262144, len(rawBig))
		if pErr := fvBig.PushChunk(rawBig[off:end]); pErr != nil {
			t.Fatalf("PushChunk(13M): %v", pErr)
		}
	}
	resBig := fvBig.Finish(16)
	if !resBig.OK || resBig.MerkleProof == nil || resBig.MerkleProof.TotalChunks != "2" || len(resBig.MerkleProof.Siblings) != 1 {
		t.Fatalf("Finish(13M multi-chunk) unexpected: %+v", resBig)
	}

	// Verify chunk 0 inclusion using standalone VerifyMerkleInclusionJSON.
	proofBytes, _ := json.Marshal(resBig.MerkleProof)
	inc := VerifyMerkleInclusionJSON(rawBig[:fibc.MinMerkleChunkBytes], string(proofBytes), resBig.MerkleRootSHA256)
	if !inc.OK || !inc.Verified {
		t.Fatalf("VerifyMerkleInclusionJSON failed: %+v", inc)
	}
	badChunk := append([]byte(nil), rawBig[:fibc.MinMerkleChunkBytes]...)
	badChunk[0] ^= 0x01
	if badInc := VerifyMerkleInclusionJSON(badChunk, string(proofBytes), resBig.MerkleRootSHA256); badInc.OK {
		t.Error("expected corrupted chunk inclusion to fail")
	}
}

func TestFrameVerifierPROTO04Rejections(t *testing.T) {
	t.Parallel()

	// Invalid constructor arguments.
	if _, err := NewFrameVerifier("bogus", 0, ""); err == nil {
		t.Error("expected invalid kind rejection")
	}
	if _, err := NewFrameVerifier("auto", 12345, ""); err == nil {
		t.Error("expected invalid merkle chunk size rejection")
	}
	if _, err := NewFrameVerifier("auto", 0, "short"); err == nil {
		t.Error("expected invalid merkle root hex rejection")
	}

	// Magic confusion: fibc expected, lucc given; lucc expected, fibc given.
	fib94, _ := os.ReadFile(filepath.Join("..", "..", "contracts", "fib_94.fibc"))
	luc93, _ := os.ReadFile(filepath.Join("..", "..", "contracts", "lucas_93.lucc"))

	fv1, _ := NewFrameVerifier("fibc", 0, "")
	if err := fv1.PushChunk(luc93); err == nil {
		t.Error("expected FIBC verifier to reject LUCC frame")
	}
	if res := fv1.Finish(16); res.OK {
		t.Error("expected Finish after failed PushChunk to fail")
	}

	fv2, _ := NewFrameVerifier("lucc", 0, "")
	if err := fv2.PushChunk(fib94); err == nil {
		t.Error("expected LUCC verifier to reject FIBC frame")
	}

	// MaxBitlen > 2^61 rejection and LUCC bitlen=0 rejection.
	badMaxHdr := make([]byte, fibc.HeaderSize)
	copy(badMaxHdr[0:4], fibc.Magic)
	binary.LittleEndian.PutUint32(badMaxHdr[4:8], fibc.Version)
	binary.LittleEndian.PutUint64(badMaxHdr[8:16], 10)
	binary.LittleEndian.PutUint64(badMaxHdr[16:24], fibc.MaxBitlen+1)
	fvMax, _ := NewFrameVerifier("auto", 0, "")
	if err := fvMax.PushChunk(badMaxHdr); err == nil {
		t.Error("expected MaxBitlen+1 header rejection")
	}

	badLucZero := make([]byte, fibc.HeaderSize)
	copy(badLucZero[0:4], fibc.LucasMagic)
	binary.LittleEndian.PutUint32(badLucZero[4:8], fibc.LucasVersion)
	binary.LittleEndian.PutUint64(badLucZero[8:16], 0)
	binary.LittleEndian.PutUint64(badLucZero[16:24], 0)
	fvLuc0, _ := NewFrameVerifier("auto", 0, "")
	if err := fvLuc0.PushChunk(badLucZero); err == nil {
		t.Error("expected LUCC bitlen=0 rejection")
	}

	// Corrupted payload bit in fib_94 and lucas_93 caught on Finish.
	corruptFib := append([]byte(nil), fib94...)
	corruptFib[24] ^= 0x01
	fvCF, _ := NewFrameVerifier("fibc", 0, "")
	_ = fvCF.PushChunk(corruptFib)
	if res := fvCF.Finish(16); res.OK {
		t.Error("expected corrupted fib_94 limb to fail")
	}

	corruptLuc := append([]byte(nil), luc93...)
	corruptLuc[24] ^= 0x01
	fvCL, _ := NewFrameVerifier("lucc", 0, "")
	_ = fvCL.PushChunk(corruptLuc)
	if res := fvCL.Finish(16); res.OK {
		t.Error("expected corrupted lucas_93 limb to fail")
	}

	// Wrong expected Merkle root rejected.
	fvRoot, _ := NewFrameVerifier("fibc", fibc.DefaultMerkleChunkBytes, strings.Repeat("0", 64))
	_ = fvRoot.PushChunk(fib94)
	if res := fvRoot.Finish(16); res.OK {
		t.Error("expected wrong merkle root rejection")
	}

	// Empty stream, truncated stream, invalid challenge primes, pair missing lucas, push after finish.
	fvEmpty, _ := NewFrameVerifier("auto", 0, "")
	if res := fvEmpty.Finish(16); res.OK {
		t.Error("expected empty stream rejection")
	}
	if err := fvEmpty.PushChunk(fib94); err == nil {
		t.Error("expected PushChunk after Finish rejection")
	}

	fvTrunc, _ := NewFrameVerifier("auto", 0, "")
	_ = fvTrunc.PushChunk(fib94[:len(fib94)-2])
	if res := fvTrunc.Finish(16); res.OK {
		t.Error("expected truncated stream rejection")
	}

	fvPrimes, _ := NewFrameVerifier("fibc", 0, "")
	_ = fvPrimes.PushChunk(fib94)
	if res := fvPrimes.Finish(15); res.OK {
		t.Error("expected challengePrimes=15 rejection")
	}

	fvPairMissing, _ := NewFrameVerifier("pair", 0, "")
	_ = fvPairMissing.PushChunk(fib94)
	if res := fvPairMissing.Finish(16); res.OK {
		t.Error("expected pair missing LUCC rejection")
	}

	// marshalResultJSON fallback coverage & VerifyMerkleInclusionJSON negative cases.
	if s := marshalResultJSON(make(chan int)); !strings.Contains(s, statusVerificationFailed) {
		t.Errorf("unexpected marshal fallback: %s", s)
	}
	for _, bad := range []struct {
		proof string
		root  string
	}{
		{`{}`, "short"},
		{`{bad}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"bad","chunk_len":"1","total_chunks":"1","chunk_bytes":"1048576","leaf_sha256":"` + strings.Repeat("a", 64) + `"}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"0","chunk_len":"bad","total_chunks":"1","chunk_bytes":"1048576","leaf_sha256":"` + strings.Repeat("a", 64) + `"}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"0","chunk_len":"1","total_chunks":"bad","chunk_bytes":"1048576","leaf_sha256":"` + strings.Repeat("a", 64) + `"}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"0","chunk_len":"1","total_chunks":"1","chunk_bytes":"bad","leaf_sha256":"` + strings.Repeat("a", 64) + `"}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"0","chunk_len":"1","total_chunks":"1","chunk_bytes":"1048576","leaf_sha256":"bad"}`, strings.Repeat("a", 64)},
		{`{"chunk_index":"0","chunk_len":"1","total_chunks":"1","chunk_bytes":"1048576","leaf_sha256":"` + strings.Repeat("a", 64) + `","siblings":[{"hash":"bad","side":"right"}]}`, strings.Repeat("a", 64)},
	} {
		if r := VerifyMerkleInclusionJSON([]byte("x"), bad.proof, bad.root); r.OK {
			t.Errorf("expected VerifyMerkleInclusionJSON failure for %+v", bad)
		}
	}
}

func TestFrameVerifierMontgomeryParity(t *testing.T) {
	t.Parallel()

	// Verify Montgomery reduction against exact mulMod64 on extreme 64-bit limb boundaries.
	primes, err := oracle.DrawChallengePrimes(oracle.MaxChallengePrimes)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}
	boundaryLimbs := []uint64{0, 1, 2, (1 << 62) - 1, 1 << 62, (1 << 63) - 1, 1 << 63, ^uint64(0) - 1, ^uint64(0)}
	for _, p := range primes {
		p2 := p << 1
		nInv := montNegInv64(p)
		_, r1 := bits.Div64(1, 0, p)
		r2 := mulMod64(r1, r1, p)

		var accMont, accRef uint64
		basePowMont := r1
		basePowRef := uint64(1)
		for _, w := range boundaryLimbs {
			wr := w
			if wr >= p2 {
				wr -= p2
			}
			if wr >= p {
				wr -= p
			}
			termMont := montMul63(wr, basePowMont, p, nInv)
			accMont += termMont
			if accMont >= p {
				accMont -= p
			}
			basePowMont = montMul63(basePowMont, r2, p, nInv)

			termRef := mulMod64(w%p, basePowRef, p)
			sumRef, c := bits.Add64(accRef, termRef, 0)
			if c != 0 || sumRef >= p {
				sumRef -= p
			}
			accRef = sumRef
			basePowRef = mulMod64(basePowRef, r1, p)
		}
		if accMont != accRef {
			t.Fatalf("Montgomery residue mismatch for p=%d: got %d, want %d", p, accMont, accRef)
		}
	}

	// Verify end-to-end parity against fibc.InspectSingleFrame on multi-limb F(50000) with unaligned splits.
	fn, _ := buildTestFibAndLucas(50_000)
	limbs, bl := bigIntToLimbs(fn)
	var raw bytes.Buffer
	if _, wErr := fibc.WriteFrame(&raw, 50_000, bl, limbs); wErr != nil {
		t.Fatalf("WriteFrame(50000): %v", wErr)
	}
	frameBytes := raw.Bytes()

	fv, err := NewFrameVerifier("fibc", fibc.DefaultMerkleChunkBytes, "")
	if err != nil {
		t.Fatalf("NewFrameVerifier: %v", err)
	}
	refSum, err := fibc.InspectSingleFrame(bytes.NewReader(frameBytes), fv.primes)
	if err != nil {
		t.Fatalf("InspectSingleFrame: %v", err)
	}

	// Feed odd-sized chunks to exercise both aligned and unaligned body paths.
	for off := 0; off < len(frameBytes); off += 37 {
		end := min(off+37, len(frameBytes))
		if pErr := fv.PushChunk(frameBytes[off:end]); pErr != nil {
			t.Fatalf("PushChunk(%d..%d): %v", off, end, pErr)
		}
	}
	res := fv.Finish(oracle.MaxChallengePrimes)
	if !res.OK || res.Status != oracle.StatusVerifiedEndToEnd {
		t.Fatalf("FrameVerifier.Finish failed: %+v", res)
	}
	if res.FIBCSHA256 != refSum.FIBCSHA256 || res.BoundarySHA256 != refSum.BoundarySHA256 {
		t.Fatalf("SHA parity mismatch: got (%s,%s) want (%s,%s)", res.FIBCSHA256, res.BoundarySHA256, refSum.FIBCSHA256, refSum.BoundarySHA256)
	}
	if res.MerkleProofOmittedReason != "" {
		t.Fatalf("unexpected MerkleProofOmittedReason on 1-chunk stream: %q", res.MerkleProofOmittedReason)
	}
}

func TestFrameVerifierMerkleLeafCapExplicitReason(t *testing.T) {
	t.Parallel()

	// Build a valid > 1 MiB stream of F(0) frames (24 bytes each) so 2 Merkle chunks
	// exceed a 1-leaf proof tracking cap, forcing explicit omission reporting while
	// preserving O(1) RAM Merkle root verification.
	var frame0 bytes.Buffer
	if _, wErr := fibc.WriteFrame(&frame0, 0, 0, nil); wErr != nil {
		t.Fatalf("WriteFrame(0): %v", wErr)
	}
	const count = (fibc.MinMerkleChunkBytes / fibc.HeaderSize) + 2
	stream := bytes.Repeat(frame0.Bytes(), int(count))

	mbRef, err := fibc.NewMerkleBuilder(fibc.MinMerkleChunkBytes)
	if err != nil {
		t.Fatalf("NewMerkleBuilder: %v", err)
	}
	_, _ = mbRef.Write(stream)
	wantRoot, totalChunks, err := mbRef.Sum()
	if err != nil || totalChunks < 2 {
		t.Fatalf("unexpected reference Merkle sum: chunks=%d err=%v", totalChunks, err)
	}
	wantRootHex := hex.EncodeToString(wantRoot[:])

	fv, err := NewFrameVerifier("fibc", fibc.MinMerkleChunkBytes, wantRootHex)
	if err != nil {
		t.Fatalf("NewFrameVerifier: %v", err)
	}
	fv.merkleBuilder.EnableProofTracking(1)
	if pErr := fv.PushChunk(stream); pErr != nil {
		t.Fatalf("PushChunk: %v", pErr)
	}
	res := fv.Finish(oracle.DefaultChallengePrimes)
	if !res.OK || !res.MerkleVerified || res.MerkleRootSHA256 != wantRootHex {
		t.Fatalf("expected O(1) Merkle root verification to succeed under leaf cap: %+v", res)
	}
	if res.MerkleProof != nil {
		t.Fatalf("expected MerkleProof == nil when leaf cap exceeded, got %+v", res.MerkleProof)
	}
	if !strings.Contains(res.MerkleProofOmittedReason, "RFC 6962 inclusion proof omitted") {
		t.Fatalf("expected explicit MerkleProofOmittedReason, got %q", res.MerkleProofOmittedReason)
	}
}
