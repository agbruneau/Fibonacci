package cert

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

const (
	// StatusVerifiedEndToEnd indicates a streamed .fibc/.lucc artifact passed
	// full end-to-end cryptographic and mathematical verification with fresh primes.
	StatusVerifiedEndToEnd = "VERIFIED_END_TO_END"
	// StatusCertConsistentNotE2E indicates a standalone .cert.json passed
	// internal algebraic and cryptographic consistency checks (not an E2E binary proof).
	StatusCertConsistentNotE2E = "CERT_CONSISTENT_NOT_E2E_PROOF"
)

// VerifyOptions configures optional authenticity checks during TitanCertificate verification.
type VerifyOptions struct {
	ExpectedEd25519Pubkey ed25519.PublicKey
	RequireEd25519        bool
}

// VerifyFileConfig configures verification of a .fibc/.lucc frame stream or
// standalone .cert.json TitanCertificate.
type VerifyFileConfig struct {
	Path               string
	Precision          int
	ChallengePrimes    int
	MerkleChunkBytes   uint64
	ExpectedMerkleRoot string
	VerifyPubkeyPath   string
	RequireEd25519     bool
}

// VerifyResult holds the structured result of VerifyFile.
type VerifyResult struct {
	Status                string
	TargetKind            string
	Sequence              string
	Items                 int
	N                     uint64
	Bitlen                uint64
	Limbs                 uint64
	FIBCSHA256            string
	BoundarySHA256        string
	Sci                   string
	Residues              []uint64
	LucasBitlen           uint64
	LucasLimbs            uint64
	LUCCSHA256            string
	LucasBoundarySHA256   string
	LucasSci              string
	LucasResidues         []uint64
	LucasMerkleRootSHA256 string
	LucasIdentityOK       bool
	CertVersion           string
	ChallengePrimes       []uint64
	ChallengePrimesCount  int
	MerkleChunkBytes      uint64
	MerkleRootSHA256      string
	MerkleVerified        bool
	Ed25519Verified       bool
	VerifyDuration        time.Duration
	Notice                string
	Cert                  *TitanCertificate
	Summary               *fibc.FrameSummary
	LucasSummary          *fibc.LucasFrameSummary
}

// Verify performs full fail-closed cryptographic, algebraic, scientific-notation,
// and optional Ed25519 verification of a TitanCertificate in a single digest pass.
func Verify(c *TitanCertificate, opts VerifyOptions) error {
	if opts.ExpectedEd25519Pubkey != nil && len(opts.ExpectedEd25519Pubkey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: expected public key length %d != %d", ErrInvalidEd25519Key, len(opts.ExpectedEd25519Pubkey), ed25519.PublicKeySize)
	}
	if c == nil {
		return errors.New("cert: nil certificate")
	}
	if err := validateCertificateFields(c); err != nil {
		return err
	}

	expectedSHA, err := ComputeSHA256(c)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(c.CertSHA256), []byte(expectedSHA)) != 1 {
		return errors.New("cert: cert_sha256 mismatch")
	}
	if _, err := EncodeJSON(c); err != nil {
		return err
	}

	hasSig := c.Ed25519Pubkey != "" || c.Ed25519Sig != ""
	if (opts.RequireEd25519 || len(opts.ExpectedEd25519Pubkey) > 0) && !hasSig {
		return ErrEd25519SignatureRequired
	}
	if hasSig {
		return verifyEd25519WithDigest(c, opts.ExpectedEd25519Pubkey, expectedSHA)
	}
	return nil
}

func validateCertificateFields(c *TitanCertificate) error {
	if err := validateVersionFields(c); err != nil {
		return err
	}
	if err := validateMetadata(c); err != nil {
		return err
	}
	if err := validateBoundaries(c); err != nil {
		return err
	}
	if err := validateChallenges(c); err != nil {
		return err
	}
	return verifySciFields(c)
}

// LoadAndVerifyFile loads a .cert.json file with bounded I/O via os.OpenRoot
// and runs full TitanCert v1/v1.1/v1.2 verification.
func LoadAndVerifyFile(path, verifyPubkeyPath string, requireEd25519 bool) (*TitanCertificate, error) {
	if path == "" {
		return nil, errors.New("cert: empty certificate path")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("cert: resolve certificate path: %w", err)
	}
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("cert: open certificate directory: %w", err)
	}
	defer func() { _ = rootDir.Close() }()

	f, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("cert: open certificate file: %w", err)
	}
	defer func() { _ = f.Close() }()

	return verifyCertReader(f, verifyPubkeyPath, requireEd25519, "")
}

// VerifyFile verifies either a canonical .fibc/.lucc/pair frame stream (returning
// VERIFIED_END_TO_END) or a standalone .cert.json TitanCertificate (returning
// CERT_CONSISTENT_NOT_E2E_PROOF), auto-detected by the first 4 magic bytes.
func VerifyFile(cfg VerifyFileConfig) (*VerifyResult, error) {
	start := time.Now()
	if cfg.Path == "" {
		return nil, errors.New("cert: empty verify path")
	}
	absPath, err := filepath.Abs(cfg.Path)
	if err != nil {
		return nil, fmt.Errorf("cert: resolve verify path: %w", err)
	}
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("cert: open verify directory: %w", err)
	}
	defer func() { _ = rootDir.Close() }()

	f, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("cert: open verify target: %w", err)
	}
	defer func() { _ = f.Close() }()

	var magic [4]byte
	nRead, readErr := io.ReadFull(f, magic[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("cert: read target header: %w", readErr)
	}
	stream := io.MultiReader(bytes.NewReader(magic[:nRead]), f)

	if nRead == 4 && (string(magic[:]) == fibc.Magic || string(magic[:]) == fibc.LucasMagic) {
		return verifyBinaryStream(stream, cfg, start)
	}
	return verifyCertStream(stream, cfg, start)
}

func verifyCertStream(r io.Reader, cfg VerifyFileConfig, start time.Time) (*VerifyResult, error) {
	c, err := verifyCertReader(r, cfg.VerifyPubkeyPath, cfg.RequireEd25519, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	seq := EffectiveSequence(c)
	ed25519Verified := c.Ed25519Pubkey != "" && c.Ed25519Sig != ""
	merkleVerified := false
	if cfg.ExpectedMerkleRoot != "" {
		if seq == SequenceLucas {
			merkleVerified = c.LucasMerkleRootSHA256 == cfg.ExpectedMerkleRoot
		} else {
			merkleVerified = c.MerkleRootSHA256 == cfg.ExpectedMerkleRoot
		}
	}
	lucasOK := c.LucasIdentityOK != nil && *c.LucasIdentityOK
	return &VerifyResult{
		Status:                StatusCertConsistentNotE2E,
		TargetKind:            "cert",
		Sequence:              seq,
		Items:                 1,
		N:                     c.N,
		Bitlen:                c.Bitlen,
		Limbs:                 c.Limbs,
		FIBCSHA256:            c.FIBCSHA256,
		BoundarySHA256:        c.BoundarySHA256,
		Sci:                   c.Sci,
		Residues:              c.Residues,
		LucasBitlen:           c.LucasBitlen,
		LucasLimbs:            c.LucasLimbs,
		LUCCSHA256:            c.LUCCSHA256,
		LucasBoundarySHA256:   c.LucasBoundarySHA256,
		LucasSci:              c.LucasSci,
		LucasResidues:         c.LucasResidues,
		LucasMerkleRootSHA256: c.LucasMerkleRootSHA256,
		LucasIdentityOK:       lucasOK,
		CertVersion:           c.CertVersion,
		ChallengePrimes:       c.ChallengePrimes,
		ChallengePrimesCount:  len(c.ChallengePrimes),
		MerkleChunkBytes:      c.MerkleChunkBytes,
		MerkleRootSHA256:      c.MerkleRootSHA256,
		MerkleVerified:        merkleVerified,
		Ed25519Verified:       ed25519Verified,
		VerifyDuration:        time.Since(start),
		Notice:                "TitanCert internal consistency verified; only a .fibc/.lucc frame verified with fresh challenge primes constitutes an end-to-end proof.",
		Cert:                  c,
	}, nil
}

func verifyCertReader(r io.Reader, verifyPubkeyPath string, requireEd25519 bool, expectedMerkleRoot string) (*TitanCertificate, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cert: read certificate: %w", err)
	}
	if len(raw) > MaxFileBytes {
		return nil, fmt.Errorf("cert: certificate exceeds %d bytes", MaxFileBytes)
	}

	c, err := DecodeJSON(raw)
	if err != nil {
		return nil, err
	}

	var expectedPub ed25519.PublicKey
	if verifyPubkeyPath != "" {
		expectedPub, err = LoadEd25519PublicKeyFile(verifyPubkeyPath)
		if err != nil {
			return nil, fmt.Errorf("cert: load verify pubkey: %w", err)
		}
	}
	if err := Verify(c, VerifyOptions{
		ExpectedEd25519Pubkey: expectedPub,
		RequireEd25519:        requireEd25519,
	}); err != nil {
		return nil, err
	}
	if expectedMerkleRoot != "" {
		targetRoot := c.MerkleRootSHA256
		if EffectiveSequence(c) == SequenceLucas {
			targetRoot = c.LucasMerkleRootSHA256
		}
		if subtle.ConstantTimeCompare([]byte(targetRoot), []byte(expectedMerkleRoot)) != 1 {
			return nil, fmt.Errorf("cert: certificate merkle_root_sha256 %q != expected %q", targetRoot, expectedMerkleRoot)
		}
	}
	return c, nil
}

type merkleTapReader struct {
	r             io.Reader
	chunkBytes    uint64
	wholeMB       *fibc.MerkleBuilder
	lucasMB       *fibc.MerkleBuilder
	activeMB      *fibc.MerkleBuilder
	framesDone    int
	firstKind     string
	awaitingMagic bool
	magicBuf      [4]byte
	magicLen      int
}

func newMerkleTapReader(r io.Reader, chunkBytes uint64) (*merkleTapReader, error) {
	if chunkBytes == 0 {
		return &merkleTapReader{r: r}, nil
	}
	mb, err := fibc.NewMerkleBuilder(chunkBytes)
	if err != nil {
		return nil, err
	}
	return &merkleTapReader{
		r:          r,
		chunkBytes: chunkBytes,
		wholeMB:    mb,
		activeMB:   mb,
	}, nil
}

func (t *merkleTapReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n <= 0 || t.wholeMB == nil {
		return n, err
	}
	data := p[:n]
	if t.awaitingMagic {
		take := min(4-t.magicLen, len(data))
		copy(t.magicBuf[t.magicLen:], data[:take])
		t.magicLen += take
		data = data[take:]
		if t.magicLen == 4 {
			if errSwitch := t.switchBuilderForMagic(); errSwitch != nil {
				return n, errSwitch
			}
			_, _ = t.activeMB.Write(t.magicBuf[:])
			t.awaitingMagic = false
		}
	}
	if !t.awaitingMagic && len(data) > 0 {
		_, _ = t.activeMB.Write(data)
	}
	return n, err
}

func (t *merkleTapReader) switchBuilderForMagic() error {
	if t.firstKind == fibc.FrameKindFIBC && string(t.magicBuf[:]) == fibc.LucasMagic {
		if t.lucasMB == nil {
			mb, err := fibc.NewMerkleBuilder(t.chunkBytes)
			if err != nil {
				return err
			}
			t.lucasMB = mb
		}
		t.activeMB = t.lucasMB
		return nil
	}
	t.activeMB = t.wholeMB
	return nil
}

func (t *merkleTapReader) onFrameCompleted(kind string) {
	t.framesDone++
	if t.framesDone == 1 {
		t.firstKind = kind
	}
	if t.firstKind == fibc.FrameKindFIBC && t.wholeMB != nil {
		t.awaitingMagic = true
		t.magicLen = 0
	}
}

type binaryStreamAccumulator struct {
	fibCount, lucasCount int
	firstKind            string
	prevKind             string
	lastFib              *fibc.FrameSummary
	lastFibSci           string
	lastFibResidues      []uint64
	lastLucas            *fibc.LucasFrameSummary
	lastLucasSci         string
	lastLucasResidues    []uint64
}

func (a *binaryStreamAccumulator) accept(f *fibc.MixedFrame, allModuli []uint64, prec int) error {
	if a.firstKind == "" {
		a.firstKind = f.Kind
	}
	if f.Kind == fibc.FrameKindFIBC {
		return a.acceptFib(f.FIBC, allModuli, prec)
	}
	return a.acceptLucas(f.LUCC, allModuli, prec)
}

func (a *binaryStreamAccumulator) acceptFib(s *fibc.FrameSummary, allModuli []uint64, prec int) error {
	if a.firstKind == fibc.FrameKindLUCC {
		return errors.New("cert: invalid mixed stream: LUCC frame before FIBC frame")
	}
	if a.lucasCount > 0 && a.prevKind != fibc.FrameKindLUCC {
		return errors.New("cert: invalid mixed FIBC/LUCC stream layout")
	}
	if err := verifySingleFrameMath(s, allModuli); err != nil {
		return err
	}
	sci, err := fibc.FormatScientific61(s.Bitlen, s.TopLimbs, s.Limbs <= fibc.BoundaryLimbWindow, prec)
	if err != nil {
		return fmt.Errorf("cert: format sci61: %w", err)
	}
	a.fibCount++
	a.prevKind = fibc.FrameKindFIBC
	a.lastFib = s
	a.lastFibSci = sci
	a.lastFibResidues = slices.Clone(s.Residues[2:])
	return nil
}

func (a *binaryStreamAccumulator) acceptLucas(s *fibc.LucasFrameSummary, allModuli []uint64, prec int) error {
	if a.firstKind == fibc.FrameKindFIBC {
		if a.prevKind != fibc.FrameKindFIBC || a.fibCount != a.lucasCount+1 {
			return errors.New("cert: invalid mixed FIBC/LUCC stream layout")
		}
		if s.N != a.lastFib.N {
			return fmt.Errorf("cert: mixed pair N mismatch (%d != %d)", a.lastFib.N, s.N)
		}
	}
	if err := verifySingleLucasFrameMath(s, allModuli); err != nil {
		return err
	}
	if a.firstKind == fibc.FrameKindFIBC {
		for i, mod := range allModuli {
			if !CheckPellIdentityMod(s.N, a.lastFib.Residues[i], s.Residues[i], mod) {
				return fmt.Errorf("cert: pair Pell identity mismatch at modulus index %d for N=%d", i, s.N)
			}
		}
	}
	sci, err := fibc.FormatScientific61(s.Bitlen, s.TopLimbs, s.Limbs <= fibc.BoundaryLimbWindow, prec)
	if err != nil {
		return fmt.Errorf("cert: format lucas sci61: %w", err)
	}
	a.lucasCount++
	a.prevKind = fibc.FrameKindLUCC
	a.lastLucas = s
	a.lastLucasSci = sci
	a.lastLucasResidues = slices.Clone(s.Residues[2:])
	return nil
}

func verifyBinaryStream(r io.Reader, cfg VerifyFileConfig, start time.Time) (*VerifyResult, error) {
	prec := cfg.Precision
	if prec == 0 {
		prec = fibc.DefaultSciPrecision
	}
	if prec < fibc.MinSciPrecision || prec > fibc.MaxSciPrecision {
		return nil, fmt.Errorf("%w: precision %d not in [%d,%d]", fibc.ErrInvalidPrecision, prec, fibc.MinSciPrecision, fibc.MaxSciPrecision)
	}

	primeCount := cfg.ChallengePrimes
	if primeCount == 0 {
		primeCount = DefaultChallengePrimes
	}
	primes, err := DrawChallengePrimes(primeCount)
	if err != nil {
		return nil, fmt.Errorf("cert: draw challenge primes: %w", err)
	}

	allModuli := make([]uint64, 0, len(primes)+2)
	allModuli = append(allModuli, StepWitnessPrimeM1, StepWitnessPrimeM2)
	allModuli = append(allModuli, primes...)

	tap, err := newMerkleTapReader(r, cfg.MerkleChunkBytes)
	if err != nil {
		return nil, err
	}

	var acc binaryStreamAccumulator
	count, err := fibc.InspectMixedFrameStreamWithMerkle(tap, allModuli, 0, func(f *fibc.MixedFrame) error {
		if aErr := acc.accept(f, allModuli, prec); aErr != nil {
			return aErr
		}
		tap.onFrameCompleted(f.Kind)
		return nil
	})
	if err != nil {
		return nil, err
	}

	if acc.lucasCount == 0 {
		return finalizeFIBCVerifyResult(&acc, count, primes, tap.wholeMB, cfg, start)
	}
	if acc.fibCount == 0 {
		return finalizeLUCCVerifyResult(&acc, count, primes, tap.wholeMB, cfg, start)
	}
	return finalizePairVerifyResult(&acc, count, primes, tap, cfg, start)
}

func finalizeFIBCVerifyResult(acc *binaryStreamAccumulator, count int, primes []uint64, wholeMB *fibc.MerkleBuilder, cfg VerifyFileConfig, start time.Time) (*VerifyResult, error) {
	rootHex, merkleVerified, err := sumAndCheckMerkle(wholeMB, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:               StatusVerifiedEndToEnd,
		TargetKind:           "fibc",
		Sequence:             SequenceFib,
		Items:                count,
		N:                    acc.lastFib.N,
		Bitlen:               acc.lastFib.Bitlen,
		Limbs:                acc.lastFib.Limbs,
		FIBCSHA256:           acc.lastFib.FIBCSHA256,
		BoundarySHA256:       acc.lastFib.BoundarySHA256,
		Sci:                  acc.lastFibSci,
		Residues:             acc.lastFibResidues,
		ChallengePrimes:      primes,
		ChallengePrimesCount: len(primes),
		MerkleChunkBytes:     cfg.MerkleChunkBytes,
		MerkleRootSHA256:     rootHex,
		MerkleVerified:       merkleVerified,
		VerifyDuration:       time.Since(start),
		Summary:              acc.lastFib,
	}, nil
}

func finalizeLUCCVerifyResult(acc *binaryStreamAccumulator, count int, primes []uint64, wholeMB *fibc.MerkleBuilder, cfg VerifyFileConfig, start time.Time) (*VerifyResult, error) {
	rootHex, merkleVerified, err := sumAndCheckMerkle(wholeMB, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:                StatusVerifiedEndToEnd,
		TargetKind:            "lucc",
		Sequence:              SequenceLucas,
		Items:                 count,
		N:                     acc.lastLucas.N,
		LucasBitlen:           acc.lastLucas.Bitlen,
		LucasLimbs:            acc.lastLucas.Limbs,
		LUCCSHA256:            acc.lastLucas.LUCCSHA256,
		LucasBoundarySHA256:   acc.lastLucas.LucasBoundarySHA256,
		LucasSci:              acc.lastLucasSci,
		LucasResidues:         acc.lastLucasResidues,
		LucasMerkleRootSHA256: rootHex,
		LucasIdentityOK:       true,
		ChallengePrimes:       primes,
		ChallengePrimesCount:  len(primes),
		MerkleChunkBytes:      cfg.MerkleChunkBytes,
		MerkleVerified:        merkleVerified,
		VerifyDuration:        time.Since(start),
		LucasSummary:          acc.lastLucas,
	}, nil
}

func finalizePairVerifyResult(acc *binaryStreamAccumulator, count int, primes []uint64, tap *merkleTapReader, cfg VerifyFileConfig, start time.Time) (*VerifyResult, error) {
	if acc.fibCount != acc.lucasCount || acc.prevKind != fibc.FrameKindLUCC || count != 2*acc.fibCount {
		return nil, fmt.Errorf("cert: invalid mixed FIBC/LUCC stream layout (fib=%d lucas=%d)", acc.fibCount, acc.lucasCount)
	}
	fibRoot, merkleVerified, err := sumAndCheckMerkle(tap.wholeMB, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	lucasRoot, _, err := sumAndCheckMerkle(tap.lucasMB, "")
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:                StatusVerifiedEndToEnd,
		TargetKind:            "pair",
		Sequence:              SequencePair,
		Items:                 count,
		N:                     acc.lastFib.N,
		Bitlen:                acc.lastFib.Bitlen,
		Limbs:                 acc.lastFib.Limbs,
		FIBCSHA256:            acc.lastFib.FIBCSHA256,
		BoundarySHA256:        acc.lastFib.BoundarySHA256,
		Sci:                   acc.lastFibSci,
		Residues:              acc.lastFibResidues,
		LucasBitlen:           acc.lastLucas.Bitlen,
		LucasLimbs:            acc.lastLucas.Limbs,
		LUCCSHA256:            acc.lastLucas.LUCCSHA256,
		LucasBoundarySHA256:   acc.lastLucas.LucasBoundarySHA256,
		LucasSci:              acc.lastLucasSci,
		LucasResidues:         acc.lastLucasResidues,
		LucasMerkleRootSHA256: lucasRoot,
		LucasIdentityOK:       true,
		ChallengePrimes:       primes,
		ChallengePrimesCount:  len(primes),
		MerkleChunkBytes:      cfg.MerkleChunkBytes,
		MerkleRootSHA256:      fibRoot,
		MerkleVerified:        merkleVerified,
		VerifyDuration:        time.Since(start),
		Summary:               acc.lastFib,
		LucasSummary:          acc.lastLucas,
	}, nil
}

func sumAndCheckMerkle(mb *fibc.MerkleBuilder, expectedRoot string) (rootHex string, verified bool, err error) {
	if mb != nil {
		rootArr, _, sumErr := mb.Sum()
		if sumErr != nil {
			return "", false, sumErr
		}
		rootHex = hex.EncodeToString(rootArr[:])
	}
	if expectedRoot != "" {
		if subtle.ConstantTimeCompare([]byte(rootHex), []byte(expectedRoot)) != 1 {
			return "", false, fmt.Errorf("cert: merkle_root_sha256 mismatch: got %s, want %s", rootHex, expectedRoot)
		}
		verified = true
	}
	return rootHex, verified, nil
}

func verifySingleFrameMath(s *fibc.FrameSummary, moduli []uint64) error {
	if s.N > MaxSupportedIndex {
		return fmt.Errorf("cert: index %d exceeds oracle maximum %d", s.N, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlen(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("cert: bitlen %d != exact oracle bitlen %d", s.Bitlen, wantBitlen)
	}
	if len(s.LowLimbs) > 0 {
		wantLow := FastDoublingMod2Pow64W(s.N, len(s.LowLimbs))
		if !slices.Equal(s.LowLimbs, wantLow) {
			return fmt.Errorf("cert: low_limbs mismatch for F(%d)", s.N)
		}
	}
	if err := VerifyTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return err
	}
	for i, p := range moduli {
		want, _ := FastDoublingModUint64(s.N, p)
		if s.Residues[i] != want {
			return fmt.Errorf("cert: modular residue mismatch at modulus index %d for F(%d)", i, s.N)
		}
	}
	return nil
}

func verifySingleLucasFrameMath(s *fibc.LucasFrameSummary, moduli []uint64) error {
	if s.N > MaxSupportedIndex {
		return fmt.Errorf("cert: index %d exceeds oracle maximum %d", s.N, MaxSupportedIndex)
	}
	wantBitlen := ExactBitlenLucas(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("cert: lucas_bitlen %d != exact oracle bitlen %d", s.Bitlen, wantBitlen)
	}
	wantLow := FastDoublingLucasMod2Pow64W(s.N, len(s.LowLimbs))
	if !slices.Equal(s.LowLimbs, wantLow) {
		return fmt.Errorf("cert: lucas_low_limbs mismatch for L(%d)", s.N)
	}
	if err := VerifyLucasTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return err
	}
	for i, p := range moduli {
		wantFn, _ := FastDoublingModUint64(s.N, p)
		wantLn := FastDoublingLucasModUint64(s.N, p)
		if s.Residues[i] != wantLn {
			return fmt.Errorf("cert: lucas modular residue mismatch at modulus index %d for L(%d)", i, s.N)
		}
		if !CheckPellIdentityMod(s.N, wantFn, s.Residues[i], p) {
			return fmt.Errorf("cert: lucas pell identity mismatch at modulus index %d for L(%d)", i, s.N)
		}
	}
	return nil
}

func validateMetadata(c *TitanCertificate) error {
	if c.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("cert: unsupported protocol_version %d", c.ProtocolVersion)
	}
	if c.Engine == "" || c.Regime == "" {
		return errors.New("cert: empty engine or regime")
	}
	if c.N > MaxSupportedIndex {
		return fmt.Errorf("cert: index %d exceeds max %d", c.N, MaxSupportedIndex)
	}
	if c.SciPrecision < fibc.MinSciPrecision || c.SciPrecision > fibc.MaxSciPrecision {
		return errors.New("cert: invalid sci or sci_precision")
	}
	if !isLowerHexOfLen(c.CertSHA256, 64) {
		return errors.New("cert: invalid hex digest in certificate")
	}
	if !c.ParentCassiniOK || !c.StepModOK {
		return errors.New("cert: witness flags parent_cassini_ok and step_mod_ok must be true")
	}
	if hasFibSection(c) {
		if err := validateFibMetadata(c); err != nil {
			return err
		}
	}
	if hasLucasSection(c) {
		return validateLucasMetadata(c)
	}
	return nil
}

func validateFibMetadata(c *TitanCertificate) error {
	if c.Sci == "" {
		return errors.New("cert: invalid sci or sci_precision")
	}
	if !isLowerHexOfLen(c.FIBCSHA256, 64) || !isLowerHexOfLen(c.BoundarySHA256, 64) {
		return errors.New("cert: invalid hex digest in certificate")
	}
	wantBitlen := ExactBitlen(c.N)
	if c.Bitlen != wantBitlen {
		return fmt.Errorf("cert: bitlen %d != exact %d", c.Bitlen, wantBitlen)
	}
	wantLimbs := fibc.LimbsCount(wantBitlen)
	if c.Limbs != wantLimbs {
		return fmt.Errorf("cert: limbs %d != expected %d", c.Limbs, wantLimbs)
	}
	return nil
}

func validateLucasMetadata(c *TitanCertificate) error {
	if c.LucasSci == "" {
		return errors.New("cert: empty lucas_sci in titancert-v1.2")
	}
	if !isLowerHexOfLen(c.LUCCSHA256, 64) || !isLowerHexOfLen(c.LucasBoundarySHA256, 64) {
		return errors.New("cert: invalid lucas hex digest in certificate")
	}
	wantBitlen := ExactBitlenLucas(c.N)
	if c.LucasBitlen != wantBitlen {
		return fmt.Errorf("cert: lucas_bitlen %d != exact %d", c.LucasBitlen, wantBitlen)
	}
	wantLimbs := fibc.LimbsCount(wantBitlen)
	if c.LucasLimbs != wantLimbs {
		return fmt.Errorf("cert: lucas_limbs %d != expected %d", c.LucasLimbs, wantLimbs)
	}
	return nil
}

func validateBoundaries(c *TitanCertificate) error {
	if hasFibSection(c) {
		if err := validateFibBoundaries(c); err != nil {
			return err
		}
	}
	if hasLucasSection(c) {
		return validateLucasBoundaries(c)
	}
	return nil
}

func validateFibBoundaries(c *TitanCertificate) error {
	if err := checkBoundaryWindow(c.Limbs, c.LowLimbs, c.TopLimbs); err != nil {
		return err
	}
	wantBoundary := fibc.BoundarySHA256(c.N, c.Bitlen, c.Limbs, c.LowLimbs, c.TopLimbs)
	if subtle.ConstantTimeCompare([]byte(c.BoundarySHA256), []byte(wantBoundary)) != 1 {
		return errors.New("cert: boundary_sha256 mismatch")
	}
	if len(c.LowLimbs) > 0 {
		wantLow := FastDoublingMod2Pow64W(c.N, len(c.LowLimbs))
		if !slices.Equal(c.LowLimbs, wantLow) {
			return errors.New("cert: low_limbs do not match F(n) mod 2^(64*w)")
		}
	}
	return VerifyTopLimbsBinet(c.N, c.Bitlen, c.TopLimbs)
}

func validateLucasBoundaries(c *TitanCertificate) error {
	if err := checkBoundaryWindow(c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs); err != nil {
		return err
	}
	wantBoundary := fibc.LucasBoundarySHA256(c.N, c.LucasBitlen, c.LucasLimbs, c.LucasLowLimbs, c.LucasTopLimbs)
	if subtle.ConstantTimeCompare([]byte(c.LucasBoundarySHA256), []byte(wantBoundary)) != 1 {
		return errors.New("cert: lucas_boundary_sha256 mismatch")
	}
	wantLow := FastDoublingLucasMod2Pow64W(c.N, len(c.LucasLowLimbs))
	if !slices.Equal(c.LucasLowLimbs, wantLow) {
		return errors.New("cert: lucas_low_limbs do not match L(n) mod 2^(64*w)")
	}
	return VerifyLucasTopLimbsBinet(c.N, c.LucasBitlen, c.LucasTopLimbs)
}

func checkBoundaryWindow(totalLimbs uint64, low, top []uint64) error {
	expectedWindow := min(totalLimbs, fibc.BoundaryLimbWindow)
	if uint64(len(low)) != expectedWindow || uint64(len(top)) != expectedWindow {
		return fmt.Errorf("cert: boundary limbs length mismatch for L=%d", totalLimbs)
	}
	if totalLimbs > 0 && totalLimbs <= fibc.BoundaryLimbWindow {
		if !slices.Equal(low, top) {
			return errors.New("cert: low_limbs and top_limbs must match when L <= 8")
		}
		return nil
	}
	if totalLimbs > fibc.BoundaryLimbWindow && totalLimbs < 2*fibc.BoundaryLimbWindow {
		overlap := int((2*fibc.BoundaryLimbWindow - totalLimbs) & 0xf)
		if !slices.Equal(low[fibc.BoundaryLimbWindow-overlap:], top[:overlap]) {
			return errors.New("cert: low_limbs and top_limbs overlap mismatch")
		}
	}
	return nil
}

func validateChallenges(c *TitanCertificate) error {
	count := len(c.ChallengePrimes)
	if count < MinChallengePrimes || count > MaxChallengePrimes {
		return fmt.Errorf("cert: challenge_primes count %d not in [%d,%d]", count, MinChallengePrimes, MaxChallengePrimes)
	}
	checkFib := hasFibSection(c)
	checkLucas := hasLucasSection(c)
	if checkFib && len(c.Residues) != count {
		return fmt.Errorf("cert: residues count %d != challenge_primes count %d", len(c.Residues), count)
	}
	if checkLucas && len(c.LucasResidues) != count {
		return fmt.Errorf("cert: lucas_residues count %d != challenge_primes count %d", len(c.LucasResidues), count)
	}
	for i, p := range c.ChallengePrimes {
		if !ValidateChallengePrime(p) {
			return fmt.Errorf("cert: invalid challenge prime at index %d", i)
		}
		if slices.Contains(c.ChallengePrimes[:i], p) {
			return fmt.Errorf("cert: duplicate challenge prime at index %d", i)
		}
		wantFn, wantFn1 := FastDoublingModUint64(c.N, p)
		if checkFib && c.Residues[i] != wantFn {
			return fmt.Errorf("cert: modular residue mismatch at index %d", i)
		}
		if checkLucas {
			wantLn := subMod64(addMod64(wantFn1, wantFn1, p), wantFn, p)
			if c.LucasResidues[i] != wantLn {
				return fmt.Errorf("cert: lucas modular residue mismatch at index %d", i)
			}
			if !CheckPellIdentityMod(c.N, wantFn, c.LucasResidues[i], p) {
				return fmt.Errorf("cert: pell identity failed at index %d", i)
			}
		}
	}
	return nil
}

func verifySciFields(c *TitanCertificate) error {
	if hasFibSection(c) {
		derivedSci, err := fibc.FormatScientific61(c.Bitlen, c.TopLimbs, c.Limbs <= fibc.BoundaryLimbWindow, c.SciPrecision)
		if err != nil || derivedSci != c.Sci {
			return fmt.Errorf("cert: sci %q disagrees with sci61 %q", c.Sci, derivedSci)
		}
	}
	if hasLucasSection(c) {
		derivedLucasSci, err := fibc.FormatScientific61(c.LucasBitlen, c.LucasTopLimbs, c.LucasLimbs <= fibc.BoundaryLimbWindow, c.SciPrecision)
		if err != nil || derivedLucasSci != c.LucasSci {
			return fmt.Errorf("cert: lucas_sci %q disagrees with sci61 %q", c.LucasSci, derivedLucasSci)
		}
	}
	return nil
}
