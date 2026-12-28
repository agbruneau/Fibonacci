package cli

import (
	"bytes"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/oracle"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
)

// CertBuildConfig configures construction and optional persistence of a
// FibTitan-compatible TitanCert v1.1 (fib) or v1.2 (lucas/pair).
type CertBuildConfig struct {
	N                uint64
	Sequence         string
	Result           *big.Int
	LucasResult      *big.Int
	Algo             string
	Duration         time.Duration
	Precision        int
	ChallengePrimes  int
	MerkleChunkBytes uint64
	SignKeyPath      string
	CertOutPath      string
	BinOutPath       string
}

// VerifyTargetConfig configures verification of a .fibc frame stream or
// standalone .cert.json TitanCertificate.
type VerifyTargetConfig struct {
	Path               string
	Precision          int
	ChallengePrimes    int
	MerkleChunkBytes   uint64
	ExpectedMerkleRoot string
	VerifyPubkeyPath   string
	RequireEd25519     bool
}

// VerifyResult holds the structured result of VerifyTarget.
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
	LucasBitlen           uint64
	LucasLimbs            uint64
	LUCCSHA256            string
	LucasBoundarySHA256   string
	LucasSci              string
	LucasMerkleRootSHA256 string
	LucasIdentityOK       bool
	CertVersion           string
	ChallengePrimesCount  int
	MerkleChunkBytes      uint64
	MerkleRootSHA256      string
	MerkleVerified        bool
	Ed25519Verified       bool
	VerifyDuration        time.Duration
	Notice                string
	Cert                  *oracle.TitanCertificate
	Summary               *fibc.FrameSummary
	LucasSummary          *fibc.LucasFrameSummary
}

// BuildTitanCertificate constructs, algebraically verifies, seals, optionally
// signs, and optionally persists a FibTitan-compatible TitanCert v1.1 (fib) or
// TitanCert v1.2 (lucas/pair) without duplicating the full limb slice.
func BuildTitanCertificate(cfg CertBuildConfig) (*oracle.TitanCertificate, error) {
	if seq := normalizeCertSequence(cfg.Sequence); seq != oracle.SequenceFib {
		return buildTitanCertificateV12(cfg, seq)
	}
	if cfg.Result == nil || cfg.Result.Sign() < 0 {
		return nil, errors.New("cannot certify nil or negative calculation result")
	}
	if cfg.N > oracle.MaxSupportedIndex {
		return nil, fmt.Errorf("index %d exceeds oracle maximum %d", cfg.N, oracle.MaxSupportedIndex)
	}

	var privKey ed25519.PrivateKey
	if cfg.SignKeyPath != "" {
		var err error
		privKey, err = oracle.LoadEd25519PrivateKeyFile(cfg.SignKeyPath)
		if err != nil {
			return nil, fmt.Errorf("load signing key: %w", err)
		}
	}

	words := cfg.Result.Bits()
	bitlen := fibc.WordsBitLen(words)
	wantBitlen := oracle.ExactBitlen(cfg.N)
	if bitlen != wantBitlen {
		return nil, fmt.Errorf("computed bitlen %d != exact oracle bitlen %d for F(%d)", bitlen, wantBitlen, cfg.N)
	}
	limbs := fibc.LimbsCount(bitlen)

	lowLimbs, topLimbs := fibc.ExtractBoundaryLimbsFromWords(words)
	boundarySHA := fibc.BoundarySHA256(cfg.N, bitlen, limbs, lowLimbs, topLimbs)

	sci, err := resolveCertScientific(cfg.Result, bitlen, limbs, topLimbs, cfg.Precision)
	if err != nil {
		return nil, err
	}

	fibcSHA, merkleRoot, err := streamFIBCForCert(cfg.BinOutPath, cfg.N, words, cfg.MerkleChunkBytes)
	if err != nil {
		return nil, err
	}

	primes, residues, err := computeAndVerifyWitnesses(cfg.N, words, cfg.ChallengePrimes)
	if err != nil {
		return nil, err
	}

	cert := assembleTitanCert(cfg, bitlen, limbs, fibcSHA, boundarySHA, lowLimbs, topLimbs, sci, merkleRoot, primes, residues)
	if err := sealAndSignCert(cert, privKey); err != nil {
		return nil, err
	}
	if cfg.CertOutPath != "" {
		if err := WriteCertToFile(cfg.CertOutPath, cert); err != nil {
			return nil, err
		}
	}
	return cert, nil
}

func resolveCertScientific(result *big.Int, bitlen, limbs uint64, topLimbs []uint64, precision int) (string, error) {
	sci, err := fibc.FormatScientific61(bitlen, topLimbs, limbs <= fibc.BoundaryLimbWindow, precision)
	if err == nil {
		return sci, nil
	}
	_, fallback := orchestration.FormatScientific(result, precision)
	if fallback == "" {
		return "", fmt.Errorf("format scientific notation: %w", err)
	}
	return fallback, nil
}

func streamFIBCForCert(binOutPath string, n uint64, words []big.Word, merkleChunkBytes uint64) (fibcSHA, merkleRoot string, err error) {
	if binOutPath == "" {
		return fibc.StreamFrameAndHash(nil, n, words, merkleChunkBytes)
	}
	err = writeOutputFile(binOutPath, func(w io.Writer) error {
		var sErr error
		fibcSHA, merkleRoot, sErr = fibc.StreamFrameAndHash(w, n, words, merkleChunkBytes)
		return sErr
	})
	return fibcSHA, merkleRoot, err
}

func computeAndVerifyWitnesses(n uint64, words []big.Word, challengeCount int) (primes, residues []uint64, err error) {
	if challengeCount <= 0 {
		challengeCount = oracle.DefaultChallengePrimes
	}
	primes, err = oracle.DrawChallengePrimes(challengeCount)
	if err != nil {
		return nil, nil, fmt.Errorf("draw challenge primes: %w", err)
	}

	allModuli := make([]uint64, 0, len(primes)+2)
	allModuli = append(allModuli, oracle.StepWitnessPrimeM1, oracle.StepWitnessPrimeM2)
	allModuli = append(allModuli, primes...)

	allResidues, err := fibc.ReduceWordsModPrimes(words, allModuli)
	if err != nil {
		return nil, nil, fmt.Errorf("reduce result mod witnesses: %w", err)
	}

	wantM1, wantNextM1 := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM1)
	if allResidues[0] != wantM1 {
		return nil, nil, fmt.Errorf("witness M1 mismatch for F(%d): got %d, want %d", n, allResidues[0], wantM1)
	}
	if !oracle.CheckCassiniModM1(n, allResidues[0], wantNextM1) {
		return nil, nil, fmt.Errorf("cassini witness mod M1 failed for F(%d)", n)
	}
	wantM2, _ := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM2)
	if allResidues[1] != wantM2 {
		return nil, nil, fmt.Errorf("witness M2 mismatch for F(%d): got %d, want %d", n, allResidues[1], wantM2)
	}

	residues = allResidues[2:]
	for i, p := range primes {
		want, _ := oracle.FastDoublingModUint64(n, p)
		if residues[i] != want {
			return nil, nil, fmt.Errorf("challenge prime[%d] residue mismatch for F(%d): got %d, want %d", i, n, residues[i], want)
		}
	}
	return primes, residues, nil
}

func assembleTitanCert(
	cfg CertBuildConfig,
	bitlen, limbs uint64,
	fibcSHA, boundarySHA string,
	lowLimbs, topLimbs []uint64,
	sci, merkleRoot string,
	primes, residues []uint64,
) *oracle.TitanCertificate {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	var zeroDisk, zeroCU uint64
	ramPeak := ms.Sys
	elapsedMS := durationToUint64MS(cfg.Duration)

	engine := "fibcalc"
	if normAlgo := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(cfg.Algo)), " ", "-"); normAlgo != "" {
		engine = "fibcalc-" + normAlgo
	}

	cert := &oracle.TitanCertificate{
		CertVersion:      oracle.CertVersionV11,
		ProtocolVersion:  oracle.ProtocolVersion,
		Engine:           engine,
		Regime:           "CPU",
		N:                cfg.N,
		Bitlen:           bitlen,
		Limbs:            limbs,
		FIBCSHA256:       fibcSHA,
		BoundarySHA256:   boundarySHA,
		LowLimbs:         lowLimbs,
		TopLimbs:         topLimbs,
		Sci:              sci,
		SciPrecision:     cfg.Precision,
		ParentCassiniOK:  true,
		StepModOK:        true,
		ChallengePrimes:  primes,
		Residues:         residues,
		PeakDiskBytes:    &zeroDisk,
		RAMPeakBytes:     &ramPeak,
		ElapsedMS:        &elapsedMS,
		LocalCUCost:      &zeroCU,
		MerkleChunkBytes: cfg.MerkleChunkBytes,
		MerkleRootSHA256: merkleRoot,
	}
	return cert
}

func sealAndSignCert(cert *oracle.TitanCertificate, privKey ed25519.PrivateKey) error {
	if privKey != nil {
		if err := oracle.SignCertificateEd25519(cert, privKey); err != nil {
			return fmt.Errorf("sign certificate: %w", err)
		}
		return nil
	}
	if err := oracle.SealCert(cert); err != nil {
		return fmt.Errorf("seal certificate: %w", err)
	}
	return nil
}

func durationToUint64MS(d time.Duration) uint64 {
	ms := d.Milliseconds()
	if ms <= 0 {
		return 0
	}
	return uint64(ms)
}

// WriteCertToFile validates the serialized size limit and atomically writes
// cert as formatted JSON to path.
func WriteCertToFile(path string, cert *oracle.TitanCertificate) error {
	if _, err := oracle.MarshalCertJSON(cert); err != nil {
		return err
	}
	pretty, err := json.MarshalIndent(cert, "", "  ")
	if err != nil {
		return err
	}
	pretty = append(pretty, '\n')
	return writeOutputFile(path, func(w io.Writer) error {
		_, wErr := w.Write(pretty)
		return wErr
	})
}

// LoadAndVerifyCertFile loads a .cert.json file with bounded I/O and runs
// full TitanCert v1/v1.1 cryptographic, algebraic, and sci61 verification.
func LoadAndVerifyCertFile(path, verifyPubkeyPath string, requireEd25519 bool) (*oracle.TitanCertificate, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve certificate path: %w", err)
	}
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("open certificate directory: %w", err)
	}
	defer func() { _ = rootDir.Close() }()

	f, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("open certificate file: %w", err)
	}
	defer func() { _ = f.Close() }()

	return verifyCertReader(f, verifyPubkeyPath, requireEd25519, "")
}

// VerifyTarget verifies either a canonical .fibc frame stream (returning
// VERIFIED_END_TO_END) or a standalone .cert.json TitanCertificate (returning
// CERT_CONSISTENT_NOT_E2E_PROOF).
func VerifyTarget(cfg VerifyTargetConfig) (*VerifyResult, error) {
	start := time.Now()
	absPath, err := filepath.Abs(cfg.Path)
	if err != nil {
		return nil, fmt.Errorf("resolve verify path: %w", err)
	}
	rootDir, err := os.OpenRoot(filepath.Dir(absPath))
	if err != nil {
		return nil, fmt.Errorf("open verify directory: %w", err)
	}
	defer func() { _ = rootDir.Close() }()

	f, err := rootDir.Open(filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("open verify target: %w", err)
	}
	defer func() { _ = f.Close() }()

	var magic [4]byte
	nRead, readErr := io.ReadFull(f, magic[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("read target header: %w", readErr)
	}
	stream := io.MultiReader(bytes.NewReader(magic[:nRead]), f)

	if nRead == 4 && (string(magic[:]) == fibc.Magic || string(magic[:]) == fibc.LucasMagic) {
		return verifyBinaryFrameStream(stream, cfg, start)
	}
	return verifyCertStream(stream, cfg, start)
}

func finalizeVerifiedMerkle(mb *fibc.MerkleBuilder, expectedRoot string) (rootHex string, verified bool, err error) {
	if mb == nil {
		return "", false, nil
	}
	rootArr, _, sumErr := mb.Sum()
	if sumErr != nil {
		return "", false, sumErr
	}
	rootHex = hex.EncodeToString(rootArr[:])
	if expectedRoot != "" {
		if subtle.ConstantTimeCompare([]byte(rootHex), []byte(expectedRoot)) != 1 {
			return "", false, fmt.Errorf("merkle_root_sha256 mismatch: got %s, want %s", rootHex, expectedRoot)
		}
		verified = true
	}
	return rootHex, verified, nil
}

func verifySingleFrameMath(s *fibc.FrameSummary, moduli []uint64) error {
	if s.N > oracle.MaxSupportedIndex {
		return fmt.Errorf("index %d exceeds oracle maximum %d", s.N, oracle.MaxSupportedIndex)
	}
	wantBitlen := oracle.ExactBitlen(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("bitlen %d != exact oracle bitlen %d", s.Bitlen, wantBitlen)
	}
	if len(s.LowLimbs) > 0 {
		wantLow := oracle.FastDoublingMod2Pow64W(s.N, len(s.LowLimbs))
		if !slices.Equal(s.LowLimbs, wantLow) {
			return fmt.Errorf("low_limbs mismatch for F(%d)", s.N)
		}
	}
	if err := oracle.VerifyTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return err
	}
	for i, p := range moduli {
		want, _ := oracle.FastDoublingModUint64(s.N, p)
		if s.Residues[i] != want {
			return fmt.Errorf("modular residue mismatch at modulus index %d for F(%d)", i, s.N)
		}
	}
	return nil
}

func verifyCertStream(r io.Reader, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
	cert, err := verifyCertReader(r, cfg.VerifyPubkeyPath, cfg.RequireEd25519, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	seq := oracle.EffectiveSequence(cert)
	ed25519Verified := cert.Ed25519Pubkey != "" && cert.Ed25519Sig != ""
	merkleVerified := false
	if cfg.ExpectedMerkleRoot != "" {
		if seq == oracle.SequenceLucas {
			merkleVerified = cert.LucasMerkleRootSHA256 == cfg.ExpectedMerkleRoot
		} else {
			merkleVerified = cert.MerkleRootSHA256 == cfg.ExpectedMerkleRoot
		}
	}
	lucasOK := cert.LucasIdentityOK != nil && *cert.LucasIdentityOK
	return &VerifyResult{
		Status:                oracle.StatusCertConsistentNotE2E,
		TargetKind:            "cert",
		Sequence:              seq,
		Items:                 1,
		N:                     cert.N,
		Bitlen:                cert.Bitlen,
		Limbs:                 cert.Limbs,
		FIBCSHA256:            cert.FIBCSHA256,
		BoundarySHA256:        cert.BoundarySHA256,
		Sci:                   cert.Sci,
		LucasBitlen:           cert.LucasBitlen,
		LucasLimbs:            cert.LucasLimbs,
		LUCCSHA256:            cert.LUCCSHA256,
		LucasBoundarySHA256:   cert.LucasBoundarySHA256,
		LucasSci:              cert.LucasSci,
		LucasMerkleRootSHA256: cert.LucasMerkleRootSHA256,
		LucasIdentityOK:       lucasOK,
		CertVersion:           cert.CertVersion,
		ChallengePrimesCount:  len(cert.ChallengePrimes),
		MerkleChunkBytes:      cert.MerkleChunkBytes,
		MerkleRootSHA256:      cert.MerkleRootSHA256,
		MerkleVerified:        merkleVerified,
		Ed25519Verified:       ed25519Verified,
		VerifyDuration:        time.Since(start),
		Notice:                "TitanCert internal consistency verified; only a .fibc/.lucc frame verified with fresh challenge primes constitutes an end-to-end proof.",
		Cert:                  cert,
	}, nil
}

func verifyCertReader(r io.Reader, verifyPubkeyPath string, requireEd25519 bool, expectedMerkleRoot string) (*oracle.TitanCertificate, error) {
	raw, err := io.ReadAll(io.LimitReader(r, oracle.MaxCertFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read certificate: %w", err)
	}
	if len(raw) > oracle.MaxCertFileBytes {
		return nil, fmt.Errorf("certificate exceeds %d bytes", oracle.MaxCertFileBytes)
	}

	cert, err := oracle.UnmarshalCertJSON(raw)
	if err != nil {
		return nil, err
	}

	var expectedPub ed25519.PublicKey
	if verifyPubkeyPath != "" {
		expectedPub, err = oracle.LoadEd25519PublicKeyFile(verifyPubkeyPath)
		if err != nil {
			return nil, fmt.Errorf("load verify pubkey: %w", err)
		}
	}
	if vErr := oracle.VerifyCertV11(cert, oracle.VerifyCertOptions{
		ExpectedEd25519Pubkey: expectedPub,
		RequireEd25519:        requireEd25519,
	}); vErr != nil {
		return nil, vErr
	}
	if err := verifyCertSciAndMerkle(cert, expectedMerkleRoot); err != nil {
		return nil, err
	}
	return cert, nil
}

func verifyCertSciAndMerkle(cert *oracle.TitanCertificate, expectedMerkleRoot string) error {
	seq := oracle.EffectiveSequence(cert)
	if seq != oracle.SequenceLucas {
		derivedSci, sErr := fibc.FormatScientific61(cert.Bitlen, cert.TopLimbs, cert.Limbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if sErr != nil || derivedSci != cert.Sci {
			return fmt.Errorf("certificate sci %q disagrees with sci61 %q", cert.Sci, derivedSci)
		}
	}
	if cert.CertVersion == oracle.CertVersionV12 {
		derivedLucasSci, sErr := fibc.FormatScientific61(cert.LucasBitlen, cert.LucasTopLimbs, cert.LucasLimbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
		if sErr != nil || derivedLucasSci != cert.LucasSci {
			return fmt.Errorf("certificate lucas_sci %q disagrees with sci61 %q", cert.LucasSci, derivedLucasSci)
		}
	}
	if expectedMerkleRoot != "" {
		targetRoot := cert.MerkleRootSHA256
		if seq == oracle.SequenceLucas {
			targetRoot = cert.LucasMerkleRootSHA256
		}
		if subtle.ConstantTimeCompare([]byte(targetRoot), []byte(expectedMerkleRoot)) != 1 {
			return fmt.Errorf("certificate merkle_root_sha256 %q != expected %q", targetRoot, expectedMerkleRoot)
		}
	}
	return nil
}

// CompareVerifyResultToCert compares a verified VerifyResult (.cert.json,
// .fibc, .lucc, or pair bi-frame stream) against an external TitanCertificate.
func CompareVerifyResultToCert(vr *VerifyResult, ext *oracle.TitanCertificate) (*oracle.CompareReport, error) {
	if vr == nil || ext == nil {
		return nil, errors.New("cannot compare nil verification result or certificate")
	}
	if vr.Cert != nil {
		return oracle.CompareCerts(vr.Cert, ext)
	}
	return compareStreamVerifyResultToCert(vr, ext)
}

// WriteVerifyReport prints the verification report to out.
func WriteVerifyReport(out io.Writer, res *VerifyResult) error {
	if res == nil {
		return nil
	}
	if res.Sequence == oracle.SequenceLucas {
		return writeLucasVerifyReport(out, res)
	}
	if _, err := fmt.Fprintf(out, "%s: kind=%s items=%d N=%d bitlen=%d limbs=%d fibc_sha256=%s\n",
		res.Status, res.TargetKind, res.Items, res.N, res.Bitlen, res.Limbs, res.FIBCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "boundary_sha256=%s sci=%s primes=%d verify_ms=%d\n",
		res.BoundarySHA256, res.Sci, res.ChallengePrimesCount, durationToUint64MS(res.VerifyDuration)); err != nil {
		return err
	}
	if res.Sequence == oracle.SequencePair {
		if err := writePairLucasVerifyLines(out, res); err != nil {
			return err
		}
	}
	if res.MerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "merkle_chunk_bytes=%d merkle_root_sha256=%s merkle_verified=%t\n",
			res.MerkleChunkBytes, res.MerkleRootSHA256, res.MerkleVerified); err != nil {
			return err
		}
	}
	if res.Ed25519Verified {
		if _, err := fmt.Fprintf(out, "ed25519_verified=true\n"); err != nil {
			return err
		}
	}
	if res.Notice != "" {
		if _, err := fmt.Fprintf(out, "notice: %s\n", res.Notice); err != nil {
			return err
		}
	}
	return nil
}

// WriteCompareReport renders a deterministic field-by-field certificate
// comparison summary to out.
func WriteCompareReport(out io.Writer, rep *oracle.CompareReport) error {
	if rep == nil {
		return nil
	}
	lines := formatCompareReportLines(rep)
	for _, line := range lines {
		if _, err := io.WriteString(out, line); err != nil {
			return err
		}
	}
	return nil
}

func formatCompareReportLines(rep *oracle.CompareReport) []string {
	status := "MATCH"
	if !rep.Match {
		status = "MISMATCH"
	}
	leftEngine := certEngineOrDefault(rep.LeftCert, "left")
	rightEngine := certEngineOrDefault(rep.RightCert, "right")

	lines := make([]string, 0, 14+len(rep.Diffs))
	lines = append(lines,
		fmt.Sprintf("CERT_COMPARE: %s (%s vs %s)\n", status, leftEngine, rightEngine),
		fmt.Sprintf("  n                  : %d\n", rep.N),
	)
	if rep.Sequence != "" && rep.Sequence != oracle.SequenceFib {
		lines = append(lines, fmt.Sprintf("  sequence           : %s\n", rep.Sequence))
	}
	if rep.Sequence != oracle.SequenceLucas {
		lines = append(lines, fmt.Sprintf("  bitlen / limbs     : %d / %d\n", rep.Bitlen, rep.Limbs))
	}
	if rep.Sequence == oracle.SequenceLucas || rep.Sequence == oracle.SequencePair {
		lines = append(lines, fmt.Sprintf("  lucas bitlen/limbs : %d / %d\n", rep.LucasBitlen, rep.LucasLimbs))
	}
	lines = append(lines, fmt.Sprintf("  witness M1 / M2    : %d / %d\n", rep.M1, rep.M2))
	if rep.LeftCert != nil {
		if rep.Sequence != oracle.SequenceLucas {
			lines = append(lines,
				fmt.Sprintf("  fibc_sha256        : %s\n", rep.LeftCert.FIBCSHA256),
				fmt.Sprintf("  boundary_sha256    : %s\n", rep.LeftCert.BoundarySHA256),
			)
			if rep.LeftCert.MerkleRootSHA256 != "" {
				lines = append(lines,
					fmt.Sprintf("  merkle_chunk_bytes : %d\n", rep.LeftCert.MerkleChunkBytes),
					fmt.Sprintf("  merkle_root_sha256 : %s\n", rep.LeftCert.MerkleRootSHA256),
				)
			}
			lines = append(lines, fmt.Sprintf("  sci (P=%d)         : %s\n", rep.LeftCert.SciPrecision, rep.LeftCert.Sci))
		}
		if rep.Sequence == oracle.SequenceLucas || rep.Sequence == oracle.SequencePair {
			lines = append(lines,
				fmt.Sprintf("  lucc_sha256        : %s\n", rep.LeftCert.LUCCSHA256),
				fmt.Sprintf("  lucas_boundary_sha : %s\n", rep.LeftCert.LucasBoundarySHA256),
			)
			if rep.LeftCert.LucasMerkleRootSHA256 != "" {
				lines = append(lines, fmt.Sprintf("  lucas_merkle_root  : %s\n", rep.LeftCert.LucasMerkleRootSHA256))
			}
			lines = append(lines, fmt.Sprintf("  lucas_sci (P=%d)   : %s\n", rep.LeftCert.SciPrecision, rep.LeftCert.LucasSci))
		}
	}
	lines = append(lines, fmt.Sprintf("  shared_primes      : %d\n", rep.SharedChallengePrimes))
	for _, d := range rep.Diffs {
		lines = append(lines, fmt.Sprintf("  DIFF %-18s left=%s right=%s\n", d.Field, d.Left, d.Right))
	}
	return lines
}

func certEngineOrDefault(c *oracle.TitanCertificate, fallback string) string {
	if c != nil && c.Engine != "" {
		return c.Engine
	}
	return fallback
}
