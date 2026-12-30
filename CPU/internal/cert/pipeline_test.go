package cert

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

type spyWriter struct {
	buf bytes.Buffer
}

func (s *spyWriter) Write(p []byte) (int, error) {
	return s.buf.Write(p)
}

func TestBuildFailClosedZeroBytesOnWitnessFailure(t *testing.T) {
	t.Parallel()

	const n uint64 = 2000 // ~1389 bits = 22 limbs (> 16 boundary limbs)
	fibLimbs := bigIntToUint64Limbs(fibBigReference(n))
	lucasLimbs := bigIntToUint64Limbs(lucasBigReference(n))

	// Corrupt a middle limb (index 10) so bitlen, low_limbs (0..7), and top_limbs (14..21)
	// remain valid, forcing failure at the M1/M2/Cassini/Pell/challenge witnesses.
	badFib := append([]uint64(nil), fibLimbs...)
	badFib[10] ^= 1 << 5
	badLucas := append([]uint64(nil), lucasLimbs...)
	badLucas[10] ^= 1 << 5

	t.Run("FibWitnessFailureWritesZeroBytes", func(t *testing.T) {
		t.Parallel()
		var spy spyWriter
		_, err := Build(BuildConfig{
			N:                n,
			Sequence:         SequenceFib,
			FibLimbs:         badFib,
			Algo:             "Fast Doubling",
			Precision:        7,
			MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
			BinOut:           &spy,
		})
		if err == nil {
			t.Fatal("expected Build failure on corrupted middle limb")
		}
		if spy.buf.Len() != 0 {
			t.Fatalf("BinOut received %d bytes on witness failure, want 0", spy.buf.Len())
		}
	})

	t.Run("LucasWitnessFailureWritesZeroBytes", func(t *testing.T) {
		t.Parallel()
		var spy spyWriter
		_, err := Build(BuildConfig{
			N:                n,
			Sequence:         SequenceLucas,
			LucasLimbs:       badLucas,
			Algo:             "Fast Doubling",
			Precision:        7,
			MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
			BinOut:           &spy,
		})
		if err == nil {
			t.Fatal("expected Build failure on corrupted Lucas middle limb")
		}
		if spy.buf.Len() != 0 {
			t.Fatalf("BinOut received %d bytes on Lucas witness failure, want 0", spy.buf.Len())
		}
	})

	t.Run("PairWitnessFailureWritesZeroBytes", func(t *testing.T) {
		t.Parallel()
		var spy spyWriter
		_, err := Build(BuildConfig{
			N:                n,
			Sequence:         SequencePair,
			FibLimbs:         fibLimbs,
			LucasLimbs:       badLucas,
			Algo:             "Matrix Exponentiation",
			Precision:        7,
			MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
			BinOut:           &spy,
		})
		if err == nil {
			t.Fatal("expected Build failure on corrupted pair middle limb")
		}
		if spy.buf.Len() != 0 {
			t.Fatalf("BinOut received %d bytes on pair witness failure, want 0", spy.buf.Len())
		}
	})

	// Check Engine naming, 4 non-nil stats pointers, F(0), and v1.1/v1.2 Build success.
	for _, tc := range []struct {
		name       string
		algo       string
		wantEngine string
	}{
		{"fast", "Fast Doubling", "fibcalc-fast-doubling"},
		{"matrix", "Matrix Exponentiation", "fibcalc-matrix-exponentiation"},
		{"empty", "", "fibcalc"},
	} {
		t.Run("Engine_"+tc.name, func(t *testing.T) {
			t.Parallel()
			var bin bytes.Buffer
			c, err := Build(BuildConfig{
				N:                1000,
				Sequence:         SequenceFib,
				FibLimbs:         bigIntToUint64Limbs(fibBigReference(1000)),
				Algo:             tc.algo,
				Duration:         15 * time.Millisecond,
				Precision:        7,
				MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
				BinOut:           &bin,
			})
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if c.Engine != tc.wantEngine {
				t.Fatalf("Engine = %q, want %q", c.Engine, tc.wantEngine)
			}
			if c.CertVersion != VersionV11 || c.PeakDiskBytes == nil || c.RAMPeakBytes == nil || c.ElapsedMS == nil || c.LocalCUCost == nil {
				t.Fatalf("missing v1.1 metadata/stats pointers: %+v", c)
			}
			if *c.RAMPeakBytes == 0 || *c.ElapsedMS != 15 {
				t.Fatalf("unexpected stats RAM=%d Elapsed=%d", *c.RAMPeakBytes, *c.ElapsedMS)
			}
			if err := Verify(c, VerifyOptions{}); err != nil {
				t.Fatalf("Verify: %v", err)
			}
		})
	}

	// F(0) with nil FibLimbs.
	c0, err := Build(BuildConfig{N: 0, FibLimbs: nil, Precision: 7})
	if err != nil || c0.Sci != "0" || c0.Bitlen != 0 || c0.Limbs != 0 {
		t.Fatalf("Build(F0) = (%+v, %v)", c0, err)
	}
	if err := Verify(c0, VerifyOptions{}); err != nil {
		t.Fatalf("Verify(F0): %v", err)
	}

	// Error paths in Build.
	if _, err := Build(BuildConfig{N: MaxSupportedIndex + 1, Precision: 7}); err == nil {
		t.Error("expected index > max rejection")
	}
	if _, err := Build(BuildConfig{N: 10, FibLimbs: bigIntToUint64Limbs(fibBigReference(10)), Precision: 0}); err == nil {
		t.Error("expected precision 0 rejection")
	}
	if _, err := Build(BuildConfig{N: 10, FibLimbs: bigIntToUint64Limbs(fibBigReference(10)), Precision: 7, MerkleChunkBytes: 3 << 20}); err == nil {
		t.Error("expected invalid merkle chunk rejection")
	}
	if _, err := Build(BuildConfig{N: 10, FibLimbs: bigIntToUint64Limbs(fibBigReference(10)), Precision: 7, ChallengePrimes: 5}); err == nil {
		t.Error("expected invalid challenge primes count rejection")
	}
	if _, err := Build(BuildConfig{N: 10, Sequence: SequenceLucas, LucasLimbs: nil, Precision: 7}); err == nil {
		t.Error("expected empty lucas limbs rejection")
	}
	if _, err := Build(BuildConfig{N: 10, FibLimbs: []uint64{1}, Precision: 7}); err == nil {
		t.Error("expected wrong fib bitlen rejection")
	}
	if _, err := Build(BuildConfig{N: 10, Sequence: SequenceLucas, LucasLimbs: []uint64{1}, Precision: 7}); err == nil {
		t.Error("expected wrong lucas bitlen rejection")
	}
	if _, err := Build(BuildConfig{N: 10, FibLimbs: bigIntToUint64Limbs(fibBigReference(10)), Precision: 7, SignKeyPath: filepath.Join(t.TempDir(), "missing.key")}); err == nil {
		t.Error("expected missing key rejection")
	}
}

func TestVerifyUnifiedSinglePass(t *testing.T) {
	t.Parallel()

	pubHex := "79b5562e8fe654f94078b112e8a98ba7901f853ae695bed7e0e3910bad049664"
	pubBytes, _ := hex.DecodeString(pubHex)
	pub := ed25519.PublicKey(pubBytes)

	c11, _ := DecodeJSON([]byte(legacyCPUV11F1000JSON))
	if err := Verify(c11, VerifyOptions{ExpectedEd25519Pubkey: pub, RequireEd25519: true}); err != nil {
		t.Fatalf("Verify(v1.1): %v", err)
	}

	// Forged Sci rejected via FormatScientific61.
	badSci := *c11
	badSci.Sci = "9.999999e+208"
	badSci.Ed25519Pubkey = ""
	badSci.Ed25519Sig = ""
	_ = Seal(&badSci)
	if err := Verify(&badSci, VerifyOptions{}); err == nil {
		t.Error("expected forged sci rejection")
	}

	// Forged LucasSci rejected via FormatScientific61.
	c12L, _ := DecodeJSON([]byte(legacyCPUV12LucasJSON))
	badLucasSci := *c12L
	badLucasSci.LucasSci = "9.99999999999999e+208"
	badLucasSci.Ed25519Pubkey = ""
	badLucasSci.Ed25519Sig = ""
	_ = Seal(&badLucasSci)
	if err := Verify(&badLucasSci, VerifyOptions{}); err == nil {
		t.Error("expected forged lucas_sci rejection")
	}

	// Unsigned rejected when RequireEd25519 is true.
	unsigned := *c11
	unsigned.Ed25519Pubkey = ""
	unsigned.Ed25519Sig = ""
	_ = Seal(&unsigned)
	if err := Verify(&unsigned, VerifyOptions{RequireEd25519: true}); !errors.Is(err, ErrEd25519SignatureRequired) {
		t.Errorf("expected ErrEd25519SignatureRequired, got %v", err)
	}
	if err := Verify(&unsigned, VerifyOptions{ExpectedEd25519Pubkey: pub}); !errors.Is(err, ErrEd25519SignatureRequired) {
		t.Errorf("expected ErrEd25519SignatureRequired when ExpectedEd25519Pubkey set, got %v", err)
	}
	if err := Verify(nil, VerifyOptions{}); err == nil {
		t.Error("expected nil cert rejection")
	}
	if err := Verify(c11, VerifyOptions{ExpectedEd25519Pubkey: ed25519.PublicKey("short")}); !errors.Is(err, ErrInvalidEd25519Key) {
		t.Errorf("expected ErrInvalidEd25519Key, got %v", err)
	}
}

type byteCountingReader struct {
	r     io.Reader
	bytes int64
}

func (b *byteCountingReader) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.bytes += int64(n)
	return n, err
}

func TestVerifyFileUntrustedInputsAndSinglePassMerkle(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	privPath := filepath.Join(dir, "ed.priv")
	pubPath := filepath.Join(dir, "ed.pub")
	_ = os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	_ = os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o644)

	const n uint64 = 1000
	fibLimbs := bigIntToUint64Limbs(fibBigReference(n))
	lucasLimbs := bigIntToUint64Limbs(lucasBigReference(n))

	// 1. Auto-detection by 4 magic bytes even under ".dat" extension (fibc, lucc, pair, cert.json).
	var fibBuf, lucasBuf, pairBuf bytes.Buffer
	fibCert, err := Build(BuildConfig{
		N: n, Sequence: SequenceFib, FibLimbs: fibLimbs, Algo: "Fast Doubling",
		Precision: 7, MerkleChunkBytes: fibc.MinMerkleChunkBytes, SignKeyPath: privPath, BinOut: &fibBuf,
	})
	if err != nil {
		t.Fatalf("Build(fib): %v", err)
	}
	lucasCert, err := Build(BuildConfig{
		N: n, Sequence: SequenceLucas, LucasLimbs: lucasLimbs, Algo: "Fast Doubling",
		Precision: 15, MerkleChunkBytes: fibc.MinMerkleChunkBytes, SignKeyPath: privPath, BinOut: &lucasBuf,
	})
	if err != nil {
		t.Fatalf("Build(lucas): %v", err)
	}
	pairCert, err := Build(BuildConfig{
		N: n, Sequence: SequencePair, FibLimbs: fibLimbs, LucasLimbs: lucasLimbs, Algo: "Matrix Exponentiation",
		Precision: 34, MerkleChunkBytes: fibc.MinMerkleChunkBytes, SignKeyPath: privPath, BinOut: &pairBuf,
	})
	if err != nil {
		t.Fatalf("Build(pair): %v", err)
	}

	fibDat := filepath.Join(dir, "f1000.dat")
	lucasDat := filepath.Join(dir, "l1000.dat")
	pairDat := filepath.Join(dir, "p1000.dat")
	certDat := filepath.Join(dir, "c1000.dat")
	_ = os.WriteFile(fibDat, fibBuf.Bytes(), 0o600)
	_ = os.WriteFile(lucasDat, lucasBuf.Bytes(), 0o600)
	_ = os.WriteFile(pairDat, pairBuf.Bytes(), 0o600)
	pairRaw, _ := EncodeJSON(pairCert)
	_ = os.WriteFile(certDat, pairRaw, 0o600)

	vrFib, err := VerifyFile(VerifyFileConfig{
		Path: fibDat, Precision: 7, ChallengePrimes: 16,
		MerkleChunkBytes: fibc.MinMerkleChunkBytes, ExpectedMerkleRoot: fibCert.MerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyFile(fib.dat): %v", err)
	}
	if vrFib.Status != StatusVerifiedEndToEnd || vrFib.TargetKind != "fibc" || !vrFib.MerkleVerified ||
		len(vrFib.Residues) != 16 || vrFib.LucasResidues != nil {
		t.Fatalf("unexpected fib VerifyResult: %+v", vrFib)
	}

	vrLucas, err := VerifyFile(VerifyFileConfig{
		Path: lucasDat, Precision: 15, ChallengePrimes: 16,
		MerkleChunkBytes: fibc.MinMerkleChunkBytes, ExpectedMerkleRoot: lucasCert.LucasMerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyFile(lucas.dat): %v", err)
	}
	if vrLucas.Status != StatusVerifiedEndToEnd || vrLucas.TargetKind != "lucc" || !vrLucas.MerkleVerified ||
		vrLucas.Residues != nil || len(vrLucas.LucasResidues) != 16 {
		t.Fatalf("unexpected lucas VerifyResult: %+v", vrLucas)
	}

	vrPair, err := VerifyFile(VerifyFileConfig{
		Path: pairDat, Precision: 34, ChallengePrimes: 16,
		MerkleChunkBytes: fibc.MinMerkleChunkBytes, ExpectedMerkleRoot: pairCert.MerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyFile(pair.dat): %v", err)
	}
	if vrPair.Status != StatusVerifiedEndToEnd || vrPair.TargetKind != "pair" || vrPair.Items != 2 ||
		!vrPair.MerkleVerified || len(vrPair.Residues) != 16 || len(vrPair.LucasResidues) != 16 ||
		vrPair.LucasMerkleRootSHA256 != pairCert.LucasMerkleRootSHA256 {
		t.Fatalf("unexpected pair VerifyResult: %+v", vrPair)
	}

	vrCert, err := VerifyFile(VerifyFileConfig{
		Path: certDat, ExpectedMerkleRoot: pairCert.MerkleRootSHA256,
		VerifyPubkeyPath: pubPath, RequireEd25519: true,
	})
	if err != nil {
		t.Fatalf("VerifyFile(cert.dat): %v", err)
	}
	if vrCert.Status != StatusCertConsistentNotE2E || !vrCert.Ed25519Verified || !vrCert.MerkleVerified {
		t.Fatalf("unexpected cert VerifyResult: %+v", vrCert)
	}

	// 2. Single-pass Merkle verification on mono-frame, mono-pair, multi-frame, and multi-pair streams.
	fib90 := bigIntToUint64Limbs(fibBigReference(90))
	lucas90 := bigIntToUint64Limbs(lucasBigReference(90))
	var multiFibBuf, multiPairBuf bytes.Buffer
	_ = fibc.WriteLimbs(&multiFibBuf, 90, fib90)
	_ = fibc.WriteLimbs(&multiFibBuf, n, fibLimbs)

	_ = fibc.WriteLimbs(&multiPairBuf, 90, fib90)
	_ = fibc.WriteLucasLimbs(&multiPairBuf, 90, lucas90)
	_ = fibc.WriteLimbs(&multiPairBuf, n, fibLimbs)
	_ = fibc.WriteLucasLimbs(&multiPairBuf, n, lucasLimbs)

	for _, sc := range []struct {
		name      string
		data      []byte
		wantItems int
		wantKind  string
		wantLucas bool
	}{
		{"mono_fibc", fibBuf.Bytes(), 1, "fibc", false},
		{"mono_lucc", lucasBuf.Bytes(), 1, "lucc", false},
		{"mono_pair", pairBuf.Bytes(), 2, "pair", true},
		{"multi_fibc", multiFibBuf.Bytes(), 2, "fibc", false},
		{"multi_pair", multiPairBuf.Bytes(), 4, "pair", true},
	} {
		t.Run("SinglePassMerkle_"+sc.name, func(t *testing.T) {
			t.Parallel()
			bcr := &byteCountingReader{r: bytes.NewReader(sc.data)}
			// Use 1-byte-at-a-time or normal chunks via tap to verify boundary magic buffering.
			vr, vErr := verifyBinaryStream(bcr, VerifyFileConfig{
				Precision:        7,
				ChallengePrimes:  16,
				MerkleChunkBytes: fibc.MinMerkleChunkBytes,
			}, time.Now())
			if vErr != nil {
				t.Fatalf("verifyBinaryStream: %v", vErr)
			}
			if bcr.bytes != int64(len(sc.data)) {
				t.Fatalf("read %d bytes, want exact single pass %d", bcr.bytes, len(sc.data))
			}
			if vr.Items != sc.wantItems || vr.TargetKind != sc.wantKind {
				t.Fatalf("got items=%d kind=%q, want %d %q", vr.Items, vr.TargetKind, sc.wantItems, sc.wantKind)
			}
			if sc.wantLucas && vr.LucasMerkleRootSHA256 == "" {
				t.Fatal("expected non-empty LucasMerkleRootSHA256")
			}
		})
	}

	// Verify multi-frame and multi-pair via VerifyFile as well.
	multiFibPath := filepath.Join(dir, "multi.fibc")
	multiPairPath := filepath.Join(dir, "multi.pair")
	_ = os.WriteFile(multiFibPath, multiFibBuf.Bytes(), 0o600)
	_ = os.WriteFile(multiPairPath, multiPairBuf.Bytes(), 0o600)
	if vr, vErr := VerifyFile(VerifyFileConfig{Path: multiFibPath, MerkleChunkBytes: fibc.MinMerkleChunkBytes}); vErr != nil || vr.Items != 2 {
		t.Fatalf("VerifyFile(multi.fibc): (%+v, %v)", vr, vErr)
	}
	if vr, vErr := VerifyFile(VerifyFileConfig{Path: multiPairPath, MerkleChunkBytes: fibc.MinMerkleChunkBytes}); vErr != nil || vr.Items != 4 {
		t.Fatalf("VerifyFile(multi.pair): (%+v, %v)", vr, vErr)
	}

	// 3. Untrusted / malformed inputs rejected fail-closed.
	emptyPath := filepath.Join(dir, "empty.bin")
	_ = os.WriteFile(emptyPath, nil, 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: emptyPath}); vErr == nil {
		t.Error("expected empty file rejection")
	}

	truncPath := filepath.Join(dir, "trunc.fibc")
	_ = os.WriteFile(truncPath, fibBuf.Bytes()[:len(fibBuf.Bytes())-3], 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: truncPath}); vErr == nil {
		t.Error("expected truncated stream rejection")
	}

	reversedPairPath := filepath.Join(dir, "rev.pair")
	var revBuf bytes.Buffer
	_ = fibc.WriteLucasLimbs(&revBuf, n, lucasLimbs)
	_ = fibc.WriteLimbs(&revBuf, n, fibLimbs)
	_ = os.WriteFile(reversedPairPath, revBuf.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: reversedPairPath}); vErr == nil {
		t.Error("expected LUCC before FIBC rejection")
	}

	oddMixedPath := filepath.Join(dir, "odd.pair")
	var oddBuf bytes.Buffer
	_ = fibc.WriteLimbs(&oddBuf, 90, fib90)
	_ = fibc.WriteLucasLimbs(&oddBuf, 90, lucas90)
	_ = fibc.WriteLimbs(&oddBuf, n, fibLimbs)
	_ = os.WriteFile(oddMixedPath, oddBuf.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: oddMixedPath}); vErr == nil {
		t.Error("expected odd mixed FIBC/LUCC/FIBC stream rejection")
	}

	nonAltMixedPath := filepath.Join(dir, "nonalt.pair")
	var nonAltBuf bytes.Buffer
	_ = fibc.WriteLimbs(&nonAltBuf, 90, fib90)
	_ = fibc.WriteLimbs(&nonAltBuf, n, fibLimbs)
	_ = fibc.WriteLucasLimbs(&nonAltBuf, n, lucasLimbs)
	_ = os.WriteFile(nonAltMixedPath, nonAltBuf.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: nonAltMixedPath}); vErr == nil {
		t.Error("expected non-alternating FIBC/FIBC/LUCC stream rejection")
	}

	mismatchNPairPath := filepath.Join(dir, "mismatch_n.pair")
	var misNBuf bytes.Buffer
	_ = fibc.WriteLimbs(&misNBuf, 90, fib90)
	_ = fibc.WriteLucasLimbs(&misNBuf, n, lucasLimbs)
	_ = os.WriteFile(mismatchNPairPath, misNBuf.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: mismatchNPairPath}); vErr == nil {
		t.Error("expected N mismatch in mixed pair rejection")
	}

	if _, vErr := VerifyFile(VerifyFileConfig{Path: ""}); vErr == nil {
		t.Error("expected empty path rejection")
	}
	if _, vErr := VerifyFile(VerifyFileConfig{Path: filepath.Join(dir, "missing.fibc")}); vErr == nil {
		t.Error("expected missing file rejection")
	}
	if _, vErr := LoadAndVerifyFile("", "", false); vErr == nil {
		t.Error("expected LoadAndVerifyFile empty path rejection")
	}
}

func TestCompareAndCompareResult(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const n uint64 = 1000
	fibLimbs := bigIntToUint64Limbs(fibBigReference(n))
	lucasLimbs := bigIntToUint64Limbs(lucasBigReference(n))

	var pairBuf bytes.Buffer
	pairCert, err := Build(BuildConfig{
		N: n, Sequence: SequencePair, FibLimbs: fibLimbs, LucasLimbs: lucasLimbs,
		Algo: "Fast Doubling", Duration: 5 * time.Millisecond, Precision: 7,
		MerkleChunkBytes: fibc.MinMerkleChunkBytes, BinOut: &pairBuf,
	})
	if err != nil {
		t.Fatalf("Build(pair): %v", err)
	}
	pairPath := filepath.Join(dir, "p1000.pair")
	_ = os.WriteFile(pairPath, pairBuf.Bytes(), 0o600)

	// External cert with different Engine, Regime, ElapsedMS, RAMPeakBytes, CertSHA256, Ed25519, and Precision=34.
	extPair, _ := DecodeJSON([]byte(legacyCPUV12PairJSON))
	// Align MerkleChunkBytes to 1 MiB to match pairBuf's 1 MiB chunking? No, build pairBuf with DefaultMerkleChunkBytes for exact match.
	var pair16MBuf bytes.Buffer
	pair16MCert, err := Build(BuildConfig{
		N: n, Sequence: SequencePair, FibLimbs: fibLimbs, LucasLimbs: lucasLimbs,
		Algo: "Fast Doubling", Duration: 99 * time.Millisecond, Precision: 7,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes, BinOut: &pair16MBuf,
	})
	if err != nil {
		t.Fatalf("Build(pair 16M): %v", err)
	}
	pair16MPath := filepath.Join(dir, "p1000_16m.pair")
	_ = os.WriteFile(pair16MPath, pair16MBuf.Bytes(), 0o600)

	// Compare two certs differing only in Engine/Regime/ElapsedMS/RAMPeakBytes/CertSHA256/Ed25519.
	extSamePrec := *extPair
	extSamePrec.SciPrecision = 7
	extSamePrec.Sci = pair16MCert.Sci
	extSamePrec.LucasSci = pair16MCert.LucasSci
	repCert, err := Compare(pair16MCert, &extSamePrec)
	if err != nil || !repCert.Match {
		t.Fatalf("expected MATCH despite engine/stats/sig diffs, got rep=%+v err=%v", repCert, err)
	}

	// VerifyFile at precision 7, then CompareResult against extPair at precision 34:
	// CompareResult must reformat Sci/LucasSci to extPair.SciPrecision (34) and copy ChallengePrimes/Residues/LucasResidues!
	vrPair, err := VerifyFile(VerifyFileConfig{
		Path: pair16MPath, Precision: 7, ChallengePrimes: 16,
		MerkleChunkBytes: fibc.DefaultMerkleChunkBytes, ExpectedMerkleRoot: pair16MCert.MerkleRootSHA256,
	})
	if err != nil {
		t.Fatalf("VerifyFile(pair 16M): %v", err)
	}
	// Inject one shared challenge prime into extPair copy to verify residues are populated on synth.
	extShared := *extPair
	extShared.ChallengePrimes = append([]uint64(nil), extPair.ChallengePrimes...)
	extShared.Residues = append([]uint64(nil), extPair.Residues...)
	extShared.LucasResidues = append([]uint64(nil), extPair.LucasResidues...)
	extShared.ChallengePrimes[0] = vrPair.ChallengePrimes[0]
	extShared.Residues[0] = vrPair.Residues[0]
	extShared.LucasResidues[0] = vrPair.LucasResidues[0]

	repStream, err := CompareResult(vrPair, &extShared)
	if err != nil || !repStream.Match {
		t.Fatalf("CompareResult(pair stream) failed: rep=%+v err=%v", repStream, err)
	}
	if repStream.SharedChallengePrimes < 1 {
		t.Errorf("expected SharedChallengePrimes >= 1, got %d", repStream.SharedChallengePrimes)
	}
	if repStream.LeftCert.SciPrecision != extPair.SciPrecision || repStream.LeftCert.Sci != extPair.Sci || repStream.LeftCert.LucasSci != extPair.LucasSci {
		t.Errorf("CompareResult did not reformat Sci/LucasSci to ext.SciPrecision=%d", extPair.SciPrecision)
	}

	// Cross-sequence MISMATCH (fib vs lucas, lucas vs pair, fib vs pair).
	fibCert, _ := DecodeJSON([]byte(legacyCPUV11F1000JSON))
	lucasCert, _ := DecodeJSON([]byte(legacyCPUV12LucasJSON))
	if cross, cErr := Compare(fibCert, lucasCert); cErr != nil || cross.Match {
		t.Fatalf("expected MISMATCH for fib vs lucas, got rep=%+v err=%v", cross, cErr)
	}
	if cross, cErr := Compare(lucasCert, pairCert); cErr != nil || cross.Match {
		t.Fatalf("expected MISMATCH for lucas vs pair, got rep=%+v err=%v", cross, cErr)
	}

	// Multi-term streams rejected by CompareResult (Items != 1 in fib/lucas, Items != 2 in pair).
	var multiFibBuf, multiPairBuf bytes.Buffer
	_ = fibc.WriteLimbs(&multiFibBuf, 90, bigIntToUint64Limbs(fibBigReference(90)))
	_ = fibc.WriteLimbs(&multiFibBuf, n, fibLimbs)
	multiFibPath := filepath.Join(dir, "multi.fibc")
	_ = os.WriteFile(multiFibPath, multiFibBuf.Bytes(), 0o600)
	vrMultiFib, err := VerifyFile(VerifyFileConfig{Path: multiFibPath})
	if err != nil {
		t.Fatalf("VerifyFile(multi.fibc): %v", err)
	}
	if _, cErr := CompareResult(vrMultiFib, fibCert); cErr == nil {
		t.Error("expected multi-term fib stream rejection in CompareResult")
	}

	_ = fibc.WriteLimbs(&multiPairBuf, 90, bigIntToUint64Limbs(fibBigReference(90)))
	_ = fibc.WriteLucasLimbs(&multiPairBuf, 90, bigIntToUint64Limbs(lucasBigReference(90)))
	_ = fibc.WriteLimbs(&multiPairBuf, n, fibLimbs)
	_ = fibc.WriteLucasLimbs(&multiPairBuf, n, lucasLimbs)
	multiPairPath := filepath.Join(dir, "multi.pair")
	_ = os.WriteFile(multiPairPath, multiPairBuf.Bytes(), 0o600)
	vrMultiPair, err := VerifyFile(VerifyFileConfig{Path: multiPairPath})
	if err != nil {
		t.Fatalf("VerifyFile(multi.pair): %v", err)
	}
	if _, cErr := CompareResult(vrMultiPair, pairCert); cErr == nil {
		t.Error("expected multi-term pair stream rejection in CompareResult")
	}

	if _, cErr := Compare(nil, fibCert); cErr == nil {
		t.Error("expected nil Compare error")
	}
	if _, cErr := CompareResult(nil, fibCert); cErr == nil {
		t.Error("expected nil CompareResult error")
	}
	if _, cErr := CompareResult(&VerifyResult{}, fibCert); cErr == nil {
		t.Error("expected empty VerifyResult error")
	}
}

func TestCrossVerifyBidirectionalWithLegacyCPU(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	privPath := filepath.Join(dir, "ed.priv")
	pubPath := filepath.Join(dir, "ed.pub")
	_ = os.WriteFile(privPath, []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	_ = os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o644)

	const n uint64 = 1000
	fibLimbs := bigIntToUint64Limbs(fibBigReference(n))
	lucasLimbs := bigIntToUint64Limbs(lucasBigReference(n))

	// 1. Legacy CPU -> CPU_new: load, verify Ed25519 + Merkle 16M, and compare MATCH against fresh CPU_new builds.
	for _, tc := range []struct {
		name      string
		legacyRaw string
		seq       string
		prec      int
		algo      string
	}{
		{"v1.1_fib", legacyCPUV11F1000JSON, SequenceFib, 7, "Fast Doubling"},
		{"v1.2_lucas", legacyCPUV12LucasJSON, SequenceLucas, 15, "Fast Doubling"},
		{"v1.2_pair", legacyCPUV12PairJSON, SequencePair, 34, "Matrix Exponentiation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			legacyPath := filepath.Join(dir, tc.name+".legacy.cert.json")
			_ = os.WriteFile(legacyPath, []byte(tc.legacyRaw), 0o600)

			loadedLegacy, err := LoadAndVerifyFile(legacyPath, pubPath, true)
			if err != nil {
				t.Fatalf("LoadAndVerifyFile(legacy %s): %v", tc.name, err)
			}

			var binBuf bytes.Buffer
			builtNew, err := Build(BuildConfig{
				N:                n,
				Sequence:         tc.seq,
				FibLimbs:         fibLimbs,
				LucasLimbs:       lucasLimbs,
				Algo:             tc.algo,
				Duration:         10 * time.Millisecond,
				Precision:        tc.prec,
				ChallengePrimes:  DefaultChallengePrimes,
				MerkleChunkBytes: fibc.DefaultMerkleChunkBytes,
				SignKeyPath:      privPath,
				BinOut:           &binBuf,
			})
			if err != nil {
				t.Fatalf("Build(new %s): %v", tc.name, err)
			}

			// Verify CPU_new cert via CPU_new VerifyFile + Compare MATCH with legacy CPU cert.
			newCertPath := filepath.Join(dir, tc.name+".new.cert.json")
			newRaw, err := EncodeJSON(builtNew)
			if err != nil {
				t.Fatalf("EncodeJSON(new): %v", err)
			}
			_ = os.WriteFile(newCertPath, newRaw, 0o600)

			vrNew, err := VerifyFile(VerifyFileConfig{
				Path:             newCertPath,
				VerifyPubkeyPath: pubPath,
				RequireEd25519:   true,
			})
			if err != nil {
				t.Fatalf("VerifyFile(new %s): %v", tc.name, err)
			}
			rep, err := CompareResult(vrNew, loadedLegacy)
			if err != nil || !rep.Match {
				t.Fatalf("bidirectional CompareResult(%s) failed: rep=%+v err=%v", tc.name, rep, err)
			}
		})
	}
}

func TestVerifyAndCompareComprehensiveRejections(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	const n uint64 = 1000 // 11 limbs -> exercises 9..15 limb overlap region
	fibLimbs := bigIntToUint64Limbs(fibBigReference(n))
	lucasLimbs := bigIntToUint64Limbs(lucasBigReference(n))

	cFib, err := Build(BuildConfig{
		N: n, Sequence: SequenceFib, FibLimbs: fibLimbs, Algo: "Fast Doubling",
		Precision: 7, MerkleChunkBytes: fibc.MinMerkleChunkBytes,
	})
	if err != nil {
		t.Fatalf("Build(fib): %v", err)
	}
	cPair, err := Build(BuildConfig{
		N: n, Sequence: SequencePair, FibLimbs: fibLimbs, LucasLimbs: lucasLimbs, Algo: "Fast Doubling",
		Precision: 7, MerkleChunkBytes: fibc.MinMerkleChunkBytes,
	})
	if err != nil {
		t.Fatalf("Build(pair): %v", err)
	}

	tamperVerifyCases := []struct {
		name   string
		mutate func(c *TitanCertificate)
	}{
		{"wrong_proto", func(c *TitanCertificate) { c.ProtocolVersion = 99 }},
		{"empty_engine", func(c *TitanCertificate) { c.Engine = "" }},
		{"max_n", func(c *TitanCertificate) { c.N = MaxSupportedIndex + 1 }},
		{"bad_prec", func(c *TitanCertificate) { c.SciPrecision = 0 }},
		{"bad_cert_sha_hex", func(c *TitanCertificate) { c.CertSHA256 = "bad" }},
		{"step_mod_false", func(c *TitanCertificate) { c.StepModOK = false }},
		{"empty_sci", func(c *TitanCertificate) { c.Sci = "" }},
		{"bad_fibc_hex", func(c *TitanCertificate) { c.FIBCSHA256 = "ZZZZ" }},
		{"wrong_bitlen", func(c *TitanCertificate) { c.Bitlen++ }},
		{"wrong_limbs", func(c *TitanCertificate) { c.Limbs++ }},
		{"bad_low_len", func(c *TitanCertificate) { c.LowLimbs = nil }},
		{"overlap_mismatch", func(c *TitanCertificate) {
			c.TopLimbs = append([]uint64(nil), c.TopLimbs...)
			c.TopLimbs[0] ^= 1
		}},
		{"bad_boundary_sha", func(c *TitanCertificate) { c.BoundarySHA256 = strings.Repeat("0", 64) }},
		{"bad_low_value", func(c *TitanCertificate) {
			c.LowLimbs = append([]uint64(nil), c.LowLimbs...)
			c.TopLimbs = append([]uint64(nil), c.TopLimbs...)
			c.LowLimbs[0] ^= 1
			c.BoundarySHA256 = fibc.BoundarySHA256(c.N, c.Bitlen, c.Limbs, c.LowLimbs, c.TopLimbs)
		}},
		{"too_few_primes", func(c *TitanCertificate) { c.ChallengePrimes = c.ChallengePrimes[:5] }},
		{"residues_len_mismatch", func(c *TitanCertificate) { c.Residues = c.Residues[:5] }},
		{"invalid_challenge_prime", func(c *TitanCertificate) {
			c.ChallengePrimes = append([]uint64(nil), c.ChallengePrimes...)
			c.ChallengePrimes[0] = 4
		}},
		{"duplicate_challenge_prime", func(c *TitanCertificate) {
			c.ChallengePrimes = append([]uint64(nil), c.ChallengePrimes...)
			c.ChallengePrimes[1] = c.ChallengePrimes[0]
		}},
		{"tampered_residue", func(c *TitanCertificate) {
			c.Residues = append([]uint64(nil), c.Residues...)
			c.Residues[0] ^= 1
		}},
		{"cert_sha_mismatch", func(c *TitanCertificate) { c.CertSHA256 = strings.Repeat("0", 64) }},
	}
	for _, tc := range tamperVerifyCases {
		t.Run("VerifyFib_"+tc.name, func(t *testing.T) {
			t.Parallel()
			cp := *cFib
			tc.mutate(&cp)
			if vErr := Verify(&cp, VerifyOptions{}); vErr == nil {
				t.Errorf("expected Verify failure for %s", tc.name)
			}
		})
	}

	tamperLucasCases := []struct {
		name   string
		mutate func(c *TitanCertificate)
	}{
		{"empty_lucas_sci", func(c *TitanCertificate) { c.LucasSci = "" }},
		{"bad_lucc_hex", func(c *TitanCertificate) { c.LUCCSHA256 = "bad" }},
		{"wrong_lucas_bitlen", func(c *TitanCertificate) { c.LucasBitlen++ }},
		{"wrong_lucas_limbs", func(c *TitanCertificate) { c.LucasLimbs++ }},
		{"lucas_overlap_mismatch", func(c *TitanCertificate) {
			c.LucasTopLimbs = append([]uint64(nil), c.LucasTopLimbs...)
			c.LucasTopLimbs[0] ^= 1
		}},
		{"bad_lucas_boundary", func(c *TitanCertificate) { c.LucasBoundarySHA256 = strings.Repeat("0", 64) }},
		{"bad_lucas_low", func(c *TitanCertificate) {
			c.LucasLowLimbs = append([]uint64(nil), c.LucasLowLimbs...)
			c.LucasLowLimbs[0] ^= 1
			c.LucasBoundarySHA256 = fibc.LucasBoundarySHA256(c.N, c.LucasBitlen, c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs)
		}},
		{"lucas_residues_len", func(c *TitanCertificate) { c.LucasResidues = c.LucasResidues[:5] }},
		{"tampered_lucas_residue", func(c *TitanCertificate) {
			c.LucasResidues = append([]uint64(nil), c.LucasResidues...)
			c.LucasResidues[0] ^= 1
		}},
	}
	for _, tc := range tamperLucasCases {
		t.Run("VerifyPair_"+tc.name, func(t *testing.T) {
			t.Parallel()
			cp := *cPair
			tc.mutate(&cp)
			if vErr := Verify(&cp, VerifyOptions{}); vErr == nil {
				t.Errorf("expected Verify failure for %s", tc.name)
			}
		})
	}

	// Verify small L <= 8 boundary mismatch rejection.
	cSmall, _ := Build(BuildConfig{N: 93, Sequence: SequenceFib, FibLimbs: bigIntToUint64Limbs(fibBigReference(93)), Precision: 7})
	cSmall.TopLimbs = append([]uint64(nil), cSmall.TopLimbs...)
	cSmall.TopLimbs[0] ^= 1
	if vErr := Verify(cSmall, VerifyOptions{}); vErr == nil {
		t.Error("expected low/top mismatch rejection for L<=8")
	}

	// Compare all field diffs across fib, lucas, merkle, sci, challenges.
	pLeft, _ := Build(BuildConfig{
		N: n, Sequence: SequencePair, FibLimbs: fibLimbs, LucasLimbs: lucasLimbs,
		Precision: 7, MerkleChunkBytes: fibc.MinMerkleChunkBytes,
	})
	pRight := *pLeft
	okFalse := false
	pRight.N = n - 1
	pRight.Bitlen--
	pRight.Limbs--
	pRight.FIBCSHA256 = strings.Repeat("1", 64)
	pRight.BoundarySHA256 = strings.Repeat("2", 64)
	pRight.LowLimbs = append([]uint64(nil), pLeft.LowLimbs...)
	pRight.LowLimbs[0] ^= 1
	pRight.TopLimbs = append([]uint64(nil), pLeft.TopLimbs...)
	pRight.TopLimbs[0] ^= 1
	pRight.LucasIdentityOK = &okFalse
	pRight.LucasBitlen--
	pRight.LucasLimbs--
	pRight.LUCCSHA256 = strings.Repeat("3", 64)
	pRight.LucasBoundarySHA256 = strings.Repeat("4", 64)
	pRight.LucasLowLimbs = append([]uint64(nil), pLeft.LucasLowLimbs...)
	pRight.LucasLowLimbs[0] ^= 1
	pRight.LucasTopLimbs = append([]uint64(nil), pLeft.LucasTopLimbs...)
	pRight.LucasTopLimbs[0] ^= 1
	pRight.StepModOK = false
	pRight.ParentCassiniOK = false
	pRight.MerkleChunkBytes = fibc.DefaultMerkleChunkBytes
	pRight.MerkleRootSHA256 = strings.Repeat("5", 64)
	pRight.LucasMerkleRootSHA256 = strings.Repeat("6", 64)
	pRight.Sci = "9.999999e+208"
	pRight.LucasSci = "9.999999e+208"
	pRight.ChallengePrimes = append([]uint64(nil), pLeft.ChallengePrimes...)
	pRight.Residues = append([]uint64(nil), pLeft.Residues...)
	pRight.LucasResidues = append([]uint64(nil), pLeft.LucasResidues...)
	pRight.Residues[0] ^= 1
	pRight.LucasResidues[0] ^= 1

	rep, err := Compare(pLeft, &pRight)
	if err != nil || rep.Match || len(rep.Diffs) < 20 {
		t.Fatalf("expected >= 20 diffs, got rep=%+v err=%v", rep, err)
	}

	// SciPrecision mismatch + residue length mismatch in Compare.
	pLenDiff := *pLeft
	pLenDiff.SciPrecision = 34
	pLenDiff.Residues = pLenDiff.Residues[:1]
	pLenDiff.LucasResidues = pLenDiff.LucasResidues[:1]
	lenRep, err := Compare(pLeft, &pLenDiff)
	if err != nil || lenRep.Match || len(lenRep.Diffs) != 3 {
		t.Fatalf("expected 3 diffs (sci_precision + 2 len mismatches), got %+v", lenRep)
	}

	// VerifyFile error paths: oversized cert, missing pubkey, expected merkle mismatch, corrupted binary frames.
	oversizedCert := filepath.Join(dir, "huge.cert.json")
	_ = os.WriteFile(oversizedCert, make([]byte, MaxFileBytes+10), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: oversizedCert}); vErr == nil {
		t.Error("expected oversized cert rejection")
	}

	certPath := filepath.Join(dir, "p.cert.json")
	rawP, _ := EncodeJSON(pLeft)
	_ = os.WriteFile(certPath, rawP, 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: certPath, VerifyPubkeyPath: filepath.Join(dir, "missing.pub")}); vErr == nil {
		t.Error("expected missing pubkey rejection")
	}
	if _, vErr := VerifyFile(VerifyFileConfig{Path: certPath, ExpectedMerkleRoot: strings.Repeat("0", 64)}); vErr == nil {
		t.Error("expected cert merkle root mismatch rejection")
	}

	var pairBuf bytes.Buffer
	_ = fibc.WriteLimbs(&pairBuf, n, fibLimbs)
	_ = fibc.WriteLucasLimbs(&pairBuf, n, lucasLimbs)
	pairFile := filepath.Join(dir, "p.pair")
	_ = os.WriteFile(pairFile, pairBuf.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: pairFile, ChallengePrimes: 5}); vErr == nil {
		t.Error("expected invalid challenge primes count rejection")
	}
	for _, badPrec := range []int{-1, fibc.MaxSciPrecision + 1} {
		if _, vErr := VerifyFile(VerifyFileConfig{Path: pairFile, Precision: badPrec}); !errors.Is(vErr, fibc.ErrInvalidPrecision) {
			t.Errorf("VerifyFile(Precision=%d) err=%v, want fibc.ErrInvalidPrecision", badPrec, vErr)
		}
	}
	vrValidPair, err := VerifyFile(VerifyFileConfig{Path: pairFile})
	if err != nil {
		t.Fatalf("VerifyFile(pairFile): %v", err)
	}
	badExtPrec := *pLeft
	badExtPrec.SciPrecision = 0
	if _, cErr := CompareResult(vrValidPair, &badExtPrec); cErr == nil {
		t.Error("expected CompareResult to propagate FormatScientific61 error on invalid ext.SciPrecision")
	}
	badExtLucasOnly := *pLeft
	badExtLucasOnly.SciPrecision = 0
	vrLucasOnly := *vrValidPair
	vrLucasOnly.Summary = nil
	vrLucasOnly.Sequence = SequenceLucas
	vrLucasOnly.Items = 1
	if _, cErr := CompareResult(&vrLucasOnly, &badExtLucasOnly); cErr == nil {
		t.Error("expected CompareResult to propagate FormatScientific61 error for lucas_sci")
	}
	if _, vErr := VerifyFile(VerifyFileConfig{Path: pairFile, MerkleChunkBytes: 3 << 20}); vErr == nil {
		t.Error("expected invalid merkle chunk rejection")
	}
	if _, vErr := VerifyFile(VerifyFileConfig{
		Path: pairFile, MerkleChunkBytes: fibc.MinMerkleChunkBytes, ExpectedMerkleRoot: strings.Repeat("0", 64),
	}); vErr == nil {
		t.Error("expected pair merkle root mismatch rejection")
	}

	// Single-byte reader through merkleTapReader on pair stream exercises split 4-byte magic buffer.
	vrOneByte, err := verifyBinaryStream(iotest.OneByteReader(bytes.NewReader(pairBuf.Bytes())), VerifyFileConfig{
		Precision: 7, ChallengePrimes: 16, MerkleChunkBytes: fibc.MinMerkleChunkBytes,
	}, time.Now())
	if err != nil || vrOneByte.Items != 2 || vrOneByte.MerkleRootSHA256 == "" || vrOneByte.LucasMerkleRootSHA256 == "" {
		t.Fatalf("verifyBinaryStream(OneByteReader) = (%+v, %v)", vrOneByte, err)
	}

	// Corrupt FIBC bitlen, low_limbs, and LUCC bitlen/low_limbs in binary stream.
	badFibBitlen := filepath.Join(dir, "badfibbit.fibc")
	var bfb bytes.Buffer
	_ = fibc.WriteLimbs(&bfb, 10, []uint64{1})
	_ = os.WriteFile(badFibBitlen, bfb.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: badFibBitlen}); vErr == nil {
		t.Error("expected FIBC wrong bitlen rejection")
	}

	badFibLow := filepath.Join(dir, "badfiblow.fibc")
	var bfl bytes.Buffer
	_ = fibc.WriteLimbs(&bfl, 10, []uint64{54})
	_ = os.WriteFile(badFibLow, bfl.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: badFibLow}); vErr == nil {
		t.Error("expected FIBC wrong low_limbs rejection")
	}

	badLucasBitlen := filepath.Join(dir, "badlucbit.lucc")
	var blb bytes.Buffer
	_ = fibc.WriteLucasLimbs(&blb, 10, []uint64{1})
	_ = os.WriteFile(badLucasBitlen, blb.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: badLucasBitlen}); vErr == nil {
		t.Error("expected LUCC wrong bitlen rejection")
	}

	badLucasLow := filepath.Join(dir, "badluclow.lucc")
	var bll bytes.Buffer
	_ = fibc.WriteLucasLimbs(&bll, 10, []uint64{122})
	_ = os.WriteFile(badLucasLow, bll.Bytes(), 0o600)
	if _, vErr := VerifyFile(VerifyFileConfig{Path: badLucasLow}); vErr == nil {
		t.Error("expected LUCC wrong low_limbs rejection")
	}
}
