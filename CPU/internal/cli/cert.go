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
// FibTitan-compatible TitanCert v1.1 for a computed Fibonacci result F(N).
type CertBuildConfig struct {
	N                uint64
	Result           *big.Int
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
	Status               string
	TargetKind           string
	Items                int
	N                    uint64
	Bitlen               uint64
	Limbs                uint64
	FIBCSHA256           string
	BoundarySHA256       string
	Sci                  string
	CertVersion          string
	ChallengePrimesCount int
	MerkleChunkBytes     uint64
	MerkleRootSHA256     string
	MerkleVerified       bool
	Ed25519Verified      bool
	VerifyDuration       time.Duration
	Notice               string
	Cert                 *oracle.TitanCertificate
	Summary              *fibc.FrameSummary
}

// BuildTitanCertificate constructs, algebraically verifies, seals, optionally
// signs, and optionally persists a FibTitan-compatible TitanCert v1.1 from
// cfg.Result without duplicating the full limb slice.
func BuildTitanCertificate(cfg CertBuildConfig) (*oracle.TitanCertificate, error) {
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

	if nRead == 4 && string(magic[:]) == fibc.Magic {
		return verifyFIBCStream(stream, cfg, start)
	}
	return verifyCertStream(stream, cfg, start)
}

func verifyFIBCStream(r io.Reader, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
	primeCount := cfg.ChallengePrimes
	if primeCount <= 0 {
		primeCount = oracle.DefaultChallengePrimes
	}
	primes, err := oracle.DrawChallengePrimes(primeCount)
	if err != nil {
		return nil, fmt.Errorf("draw challenge primes: %w", err)
	}

	allModuli := make([]uint64, 0, len(primes)+2)
	allModuli = append(allModuli, oracle.StepWitnessPrimeM1, oracle.StepWitnessPrimeM2)
	allModuli = append(allModuli, primes...)

	var (
		mb      *fibc.MerkleBuilder
		inspect = r
	)
	if cfg.MerkleChunkBytes > 0 {
		mb, err = fibc.NewMerkleBuilder(cfg.MerkleChunkBytes)
		if err != nil {
			return nil, err
		}
		inspect = io.TeeReader(r, mb)
	}

	prec := cfg.Precision
	if prec < fibc.MinSciPrecision {
		prec = fibc.DefaultSciPrecision
	}
	var (
		lastFrame *fibc.FrameSummary
		lastSci   string
	)
	count, err := fibc.InspectFrameStream(inspect, allModuli, func(s *fibc.FrameSummary) error {
		if vErr := verifySingleFrameMath(s, allModuli); vErr != nil {
			return vErr
		}
		sci, sErr := fibc.FormatScientific61(s.Bitlen, s.TopLimbs, s.Limbs <= fibc.BoundaryLimbWindow, prec)
		if sErr != nil {
			return fmt.Errorf("format sci61: %w", sErr)
		}
		lastFrame = s
		lastSci = sci
		return nil
	})
	if err != nil {
		return nil, err
	}

	merkleRootHex, merkleVerified, err := finalizeVerifiedMerkle(mb, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}

	return &VerifyResult{
		Status:               oracle.StatusVerifiedEndToEnd,
		TargetKind:           "fibc",
		Items:                count,
		N:                    lastFrame.N,
		Bitlen:               lastFrame.Bitlen,
		Limbs:                lastFrame.Limbs,
		FIBCSHA256:           lastFrame.FIBCSHA256,
		BoundarySHA256:       lastFrame.BoundarySHA256,
		Sci:                  lastSci,
		ChallengePrimesCount: len(primes),
		MerkleChunkBytes:     cfg.MerkleChunkBytes,
		MerkleRootSHA256:     merkleRootHex,
		MerkleVerified:       merkleVerified,
		VerifyDuration:       time.Since(start),
		Summary:              lastFrame,
	}, nil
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
	ed25519Verified := cert.Ed25519Pubkey != "" && cert.Ed25519Sig != ""
	merkleVerified := cfg.ExpectedMerkleRoot != "" && cert.MerkleRootSHA256 == cfg.ExpectedMerkleRoot
	return &VerifyResult{
		Status:               oracle.StatusCertConsistentNotE2E,
		TargetKind:           "cert",
		Items:                1,
		N:                    cert.N,
		Bitlen:               cert.Bitlen,
		Limbs:                cert.Limbs,
		FIBCSHA256:           cert.FIBCSHA256,
		BoundarySHA256:       cert.BoundarySHA256,
		Sci:                  cert.Sci,
		CertVersion:          cert.CertVersion,
		ChallengePrimesCount: len(cert.ChallengePrimes),
		MerkleChunkBytes:     cert.MerkleChunkBytes,
		MerkleRootSHA256:     cert.MerkleRootSHA256,
		MerkleVerified:       merkleVerified,
		Ed25519Verified:      ed25519Verified,
		VerifyDuration:       time.Since(start),
		Notice:               "TitanCert internal consistency verified; only a .fibc frame verified with fresh challenge primes constitutes an end-to-end proof.",
		Cert:                 cert,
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

	derivedSci, err := fibc.FormatScientific61(cert.Bitlen, cert.TopLimbs, cert.Limbs <= fibc.BoundaryLimbWindow, cert.SciPrecision)
	if err != nil || derivedSci != cert.Sci {
		return nil, fmt.Errorf("certificate sci %q disagrees with sci61 %q", cert.Sci, derivedSci)
	}

	if expectedMerkleRoot != "" {
		if subtle.ConstantTimeCompare([]byte(cert.MerkleRootSHA256), []byte(expectedMerkleRoot)) != 1 {
			return nil, fmt.Errorf("certificate merkle_root_sha256 %q != expected %q", cert.MerkleRootSHA256, expectedMerkleRoot)
		}
	}
	return cert, nil
}

// CompareVerifyResultToCert compares a verified VerifyResult (either .cert.json
// or .fibc stream) against an external TitanCertificate.
func CompareVerifyResultToCert(vr *VerifyResult, ext *oracle.TitanCertificate) (*oracle.CompareReport, error) {
	if vr == nil || ext == nil {
		return nil, errors.New("cannot compare nil verification result or certificate")
	}
	if vr.Cert != nil {
		return oracle.CompareCerts(vr.Cert, ext)
	}
	if vr.Summary == nil {
		return nil, errors.New("missing FIBC frame summary for comparison")
	}
	synth := &oracle.TitanCertificate{
		N:                vr.Summary.N,
		Bitlen:           vr.Summary.Bitlen,
		Limbs:            vr.Summary.Limbs,
		FIBCSHA256:       vr.Summary.FIBCSHA256,
		BoundarySHA256:   vr.Summary.BoundarySHA256,
		LowLimbs:         vr.Summary.LowLimbs,
		TopLimbs:         vr.Summary.TopLimbs,
		Sci:              vr.Sci,
		SciPrecision:     ext.SciPrecision,
		ParentCassiniOK:  true,
		StepModOK:        true,
		MerkleChunkBytes: vr.MerkleChunkBytes,
		MerkleRootSHA256: vr.MerkleRootSHA256,
		Engine:           "fibc-stream",
		Regime:           "FIBC",
	}
	if derived, err := fibc.FormatScientific61(vr.Summary.Bitlen, vr.Summary.TopLimbs, vr.Summary.Limbs <= fibc.BoundaryLimbWindow, ext.SciPrecision); err == nil {
		synth.Sci = derived
	}
	return oracle.CompareCerts(synth, ext)
}

// WriteVerifyReport prints the verification report to out.
func WriteVerifyReport(out io.Writer, res *VerifyResult) error {
	if res == nil {
		return nil
	}
	if _, err := fmt.Fprintf(out, "%s: kind=%s items=%d N=%d bitlen=%d limbs=%d fibc_sha256=%s\n",
		res.Status, res.TargetKind, res.Items, res.N, res.Bitlen, res.Limbs, res.FIBCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "boundary_sha256=%s sci=%s primes=%d verify_ms=%d\n",
		res.BoundarySHA256, res.Sci, res.ChallengePrimesCount, durationToUint64MS(res.VerifyDuration)); err != nil {
		return err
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

	lines := make([]string, 0, 10+len(rep.Diffs))
	lines = append(lines,
		fmt.Sprintf("CERT_COMPARE: %s (%s vs %s)\n", status, leftEngine, rightEngine),
		fmt.Sprintf("  n                  : %d\n", rep.N),
		fmt.Sprintf("  bitlen / limbs     : %d / %d\n", rep.Bitlen, rep.Limbs),
		fmt.Sprintf("  witness M1 / M2    : %d / %d\n", rep.M1, rep.M2),
	)
	if rep.LeftCert != nil {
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
