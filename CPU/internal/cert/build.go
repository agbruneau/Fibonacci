package cert

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"runtime/metrics"
	"strings"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

// BuildConfig configures fail-closed construction and optional frame streaming
// of a FibTitan-compatible TitanCert v1.1 (fib) or v1.2 (lucas/pair).
type BuildConfig struct {
	N                uint64
	Sequence         string
	FibLimbs         []uint64
	LucasLimbs       []uint64
	Algo             string
	Duration         time.Duration
	Precision        int
	ChallengePrimes  int
	MerkleChunkBytes uint64
	SignKeyPath      string
	BinOut           io.Writer
}

type preparedFibData struct {
	limbs       []uint64
	bitlen      uint64
	limbCount   uint64
	lowLimbs    []uint64
	topLimbs    []uint64
	boundarySHA string
	sci         string
}

type preparedLucasData struct {
	limbs       []uint64
	bitlen      uint64
	limbCount   uint64
	lowLimbs    []uint64
	topLimbs    []uint64
	boundarySHA string
	sci         string
}

// Build constructs, algebraically verifies, seals, and optionally signs a
// TitanCert v1.1 (fib) or v1.2 (lucas/pair) certificate. All mathematical
// witnesses (bitlen, M1/M2, Cassini, Pell, challenge primes) are verified
// fail-closed before a single byte is written to cfg.BinOut. Build performs
// zero direct disk writes.
func Build(cfg BuildConfig) (*TitanCertificate, error) {
	if cfg.N > MaxSupportedIndex {
		return nil, fmt.Errorf("cert: index %d exceeds oracle maximum %d", cfg.N, MaxSupportedIndex)
	}
	if cfg.Precision < fibc.MinSciPrecision || cfg.Precision > fibc.MaxSciPrecision {
		return nil, fmt.Errorf("cert: invalid sci_precision %d", cfg.Precision)
	}
	if cfg.MerkleChunkBytes != 0 {
		if err := fibc.ValidateMerkleChunkBytes(cfg.MerkleChunkBytes); err != nil {
			return nil, err
		}
	}

	var privKey ed25519.PrivateKey
	if cfg.SignKeyPath != "" {
		var err error
		privKey, err = LoadEd25519PrivateKeyFile(cfg.SignKeyPath)
		if err != nil {
			return nil, fmt.Errorf("cert: load signing key: %w", err)
		}
	}

	seq := normalizeBuildSequence(cfg.Sequence)
	var (
		fibData   *preparedFibData
		lucasData *preparedLucasData
		err       error
	)
	if seq != SequenceLucas {
		fibData, err = prepareFibBuildData(cfg.N, cfg.FibLimbs, cfg.Precision)
		if err != nil {
			return nil, err
		}
	}
	if seq != SequenceFib {
		rawLucas := cfg.LucasLimbs
		if seq == SequenceLucas && len(trimLimbs(rawLucas)) == 0 {
			rawLucas = cfg.FibLimbs
		}
		lucasData, err = prepareLucasBuildData(cfg.N, rawLucas, cfg.Precision)
		if err != nil {
			return nil, err
		}
	}

	primes, fibResidues, lucasResidues, err := verifyBuildWitnesses(cfg.N, seq, fibData, lucasData, cfg.ChallengePrimes)
	if err != nil {
		return nil, err
	}

	return finalizeBuiltCert(cfg, seq, fibData, lucasData, primes, fibResidues, lucasResidues, privKey)
}

func finalizeBuiltCert(
	cfg BuildConfig,
	seq string,
	fibData *preparedFibData,
	lucasData *preparedLucasData,
	primes, fibResidues, lucasResidues []uint64,
	privKey ed25519.PrivateKey,
) (*TitanCertificate, error) {
	c := newBaseBuiltCert(cfg, seq, primes)

	switch seq {
	case SequenceFib:
		fibcSHA, fibMerkle, err := fibc.StreamFrameAndHash(cfg.BinOut, cfg.N, fibData.limbs, cfg.MerkleChunkBytes)
		if err != nil {
			return nil, err
		}
		applyFibBuiltFields(c, fibData, fibcSHA, fibMerkle, fibResidues)
	case SequenceLucas:
		luccSHA, lucasMerkle, err := fibc.StreamLucasFrameAndHash(cfg.BinOut, cfg.N, lucasData.limbs, cfg.MerkleChunkBytes)
		if err != nil {
			return nil, err
		}
		applyLucasBuiltFields(c, lucasData, luccSHA, lucasMerkle, lucasResidues)
	case SequencePair:
		fibcSHA, fibMerkle, luccSHA, lucasMerkle, err := fibc.StreamPairFramesAndHash(
			cfg.BinOut, cfg.N, fibData.limbs, lucasData.limbs, cfg.MerkleChunkBytes,
		)
		if err != nil {
			return nil, err
		}
		applyFibBuiltFields(c, fibData, fibcSHA, fibMerkle, fibResidues)
		applyLucasBuiltFields(c, lucasData, luccSHA, lucasMerkle, lucasResidues)
	}

	if err := sealOrSignBuiltCert(c, privKey); err != nil {
		return nil, err
	}
	return c, nil
}

func newBaseBuiltCert(cfg BuildConfig, seq string, primes []uint64) *TitanCertificate {
	var zeroDisk, zeroCU uint64
	ramPeak := currentRAMBytes()
	elapsedMS := durationToUint64MS(cfg.Duration)

	version := VersionV11
	if seq != SequenceFib {
		version = VersionV12
	}

	c := &TitanCertificate{
		CertVersion:      version,
		ProtocolVersion:  ProtocolVersion,
		Engine:           normalizeEngine(cfg.Algo),
		Regime:           "CPU",
		N:                cfg.N,
		SciPrecision:     cfg.Precision,
		ParentCassiniOK:  true,
		StepModOK:        true,
		ChallengePrimes:  primes,
		PeakDiskBytes:    &zeroDisk,
		RAMPeakBytes:     &ramPeak,
		ElapsedMS:        &elapsedMS,
		LocalCUCost:      &zeroCU,
		MerkleChunkBytes: cfg.MerkleChunkBytes,
	}
	if seq != SequenceFib {
		okTrue := true
		c.Sequence = seq
		c.LucasIdentityOK = &okTrue
	}
	return c
}

func applyFibBuiltFields(c *TitanCertificate, d *preparedFibData, fibcSHA, merkleRoot string, residues []uint64) {
	c.Bitlen = d.bitlen
	c.Limbs = d.limbCount
	c.FIBCSHA256 = fibcSHA
	c.BoundarySHA256 = d.boundarySHA
	c.LowLimbs = d.lowLimbs
	c.TopLimbs = d.topLimbs
	c.Sci = d.sci
	c.MerkleRootSHA256 = merkleRoot
	c.Residues = residues
}

func applyLucasBuiltFields(c *TitanCertificate, d *preparedLucasData, luccSHA, merkleRoot string, residues []uint64) {
	c.LucasBitlen = d.bitlen
	c.LucasLimbs = d.limbCount
	c.LUCCSHA256 = luccSHA
	c.LucasBoundarySHA256 = d.boundarySHA
	c.LucasLowLimbs = d.lowLimbs
	c.LucasTopLimbs = d.topLimbs
	c.LucasSci = d.sci
	c.LucasMerkleRootSHA256 = merkleRoot
	c.LucasResidues = residues
}

func prepareFibBuildData(n uint64, rawLimbs []uint64, precision int) (*preparedFibData, error) {
	limbs := trimLimbs(rawLimbs)
	bitlen := fibc.LimbsBitLen(limbs)
	wantBitlen := ExactBitlen(n)
	if bitlen != wantBitlen {
		return nil, fmt.Errorf("cert: computed bitlen %d != exact oracle bitlen %d for F(%d)", bitlen, wantBitlen, n)
	}
	limbCount := fibc.LimbsCount(bitlen)
	lowLimbs, topLimbs := fibc.ExtractBoundaryLimbs(limbs)
	boundarySHA := fibc.BoundarySHA256(n, bitlen, limbCount, lowLimbs, topLimbs)
	sci, err := resolveCertScientific(limbs, bitlen, limbCount, topLimbs, precision)
	if err != nil {
		return nil, err
	}
	return &preparedFibData{
		limbs:       limbs,
		bitlen:      bitlen,
		limbCount:   limbCount,
		lowLimbs:    lowLimbs,
		topLimbs:    topLimbs,
		boundarySHA: boundarySHA,
		sci:         sci,
	}, nil
}

func prepareLucasBuildData(n uint64, rawLimbs []uint64, precision int) (*preparedLucasData, error) {
	limbs := trimLimbs(rawLimbs)
	if len(limbs) == 0 {
		return nil, fmt.Errorf("cert: cannot certify empty Lucas result for L(%d)", n)
	}
	bitlen := fibc.LimbsBitLen(limbs)
	wantBitlen := ExactBitlenLucas(n)
	if bitlen != wantBitlen {
		return nil, fmt.Errorf("cert: computed lucas_bitlen %d != exact oracle bitlen %d for L(%d)", bitlen, wantBitlen, n)
	}
	limbCount := fibc.LimbsCount(bitlen)
	lowLimbs, topLimbs := fibc.ExtractBoundaryLimbs(limbs)
	boundarySHA := fibc.LucasBoundarySHA256(n, bitlen, limbCount, lowLimbs, topLimbs)
	sci, err := resolveCertScientific(limbs, bitlen, limbCount, topLimbs, precision)
	if err != nil {
		return nil, err
	}
	return &preparedLucasData{
		limbs:       limbs,
		bitlen:      bitlen,
		limbCount:   limbCount,
		lowLimbs:    lowLimbs,
		topLimbs:    topLimbs,
		boundarySHA: boundarySHA,
		sci:         sci,
	}, nil
}

func verifyBuildWitnesses(
	n uint64,
	seq string,
	fibData *preparedFibData,
	lucasData *preparedLucasData,
	challengeCount int,
) (primes, fibResidues, lucasResidues []uint64, err error) {
	if challengeCount == 0 {
		challengeCount = DefaultChallengePrimes
	}
	primes, err = DrawChallengePrimes(challengeCount)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("cert: draw challenge primes: %w", err)
	}

	allModuli := make([]uint64, 0, len(primes)+2)
	allModuli = append(allModuli, StepWitnessPrimeM1, StepWitnessPrimeM2)
	allModuli = append(allModuli, primes...)

	if fibData != nil {
		fibResidues, err = verifyFibWitnesses(n, fibData.limbs, allModuli, primes)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if lucasData != nil {
		lucasResidues, err = verifyLucasWitnesses(n, lucasData.limbs, allModuli, primes, fibResidues)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if seq == SequenceFib {
		return primes, fibResidues, nil, nil
	}
	return primes, fibResidues, lucasResidues, nil
}

func verifyFibWitnesses(n uint64, limbs, allModuli, primes []uint64) ([]uint64, error) {
	allResidues, err := fibc.ReduceModPrimes(limbs, allModuli)
	if err != nil {
		return nil, fmt.Errorf("cert: reduce result mod witnesses: %w", err)
	}
	wantM1, wantNextM1 := FastDoublingModUint64(n, StepWitnessPrimeM1)
	if allResidues[0] != wantM1 {
		return nil, fmt.Errorf("cert: witness M1 mismatch for F(%d): got %d, want %d", n, allResidues[0], wantM1)
	}
	if !CheckCassiniModM1(n, allResidues[0], wantNextM1) {
		return nil, fmt.Errorf("cert: cassini witness mod M1 failed for F(%d)", n)
	}
	wantM2, _ := FastDoublingModUint64(n, StepWitnessPrimeM2)
	if allResidues[1] != wantM2 {
		return nil, fmt.Errorf("cert: witness M2 mismatch for F(%d): got %d, want %d", n, allResidues[1], wantM2)
	}

	residues := allResidues[2:]
	for i, p := range primes {
		want, _ := FastDoublingModUint64(n, p)
		if residues[i] != want {
			return nil, fmt.Errorf("cert: challenge prime[%d] residue mismatch for F(%d): got %d, want %d", i, n, residues[i], want)
		}
	}
	return residues, nil
}

func verifyLucasWitnesses(n uint64, limbs, allModuli, primes, fibResidues []uint64) ([]uint64, error) {
	allResidues, err := fibc.ReduceModPrimes(limbs, allModuli)
	if err != nil {
		return nil, fmt.Errorf("cert: reduce Lucas result mod witnesses: %w", err)
	}
	wantFibM1, wantFibNextM1 := FastDoublingModUint64(n, StepWitnessPrimeM1)
	if !CheckCassiniModM1(n, wantFibM1, wantFibNextM1) {
		return nil, fmt.Errorf("cert: cassini witness mod M1 failed for N=%d", n)
	}
	wantLucasM1 := FastDoublingLucasModUint64(n, StepWitnessPrimeM1)
	if allResidues[0] != wantLucasM1 || !CheckPellIdentityMod(n, wantFibM1, allResidues[0], StepWitnessPrimeM1) {
		return nil, fmt.Errorf("cert: lucas witness M1 / Pell mismatch for L(%d)", n)
	}

	wantFibM2, _ := FastDoublingModUint64(n, StepWitnessPrimeM2)
	wantLucasM2 := FastDoublingLucasModUint64(n, StepWitnessPrimeM2)
	if allResidues[1] != wantLucasM2 || !CheckPellIdentityMod(n, wantFibM2, allResidues[1], StepWitnessPrimeM2) {
		return nil, fmt.Errorf("cert: lucas witness M2 / Pell mismatch for L(%d)", n)
	}

	residues := allResidues[2:]
	for i, p := range primes {
		wantLucas := FastDoublingLucasModUint64(n, p)
		if residues[i] != wantLucas {
			return nil, fmt.Errorf("cert: lucas challenge prime[%d] residue mismatch for L(%d): got %d, want %d", i, n, residues[i], wantLucas)
		}
		fnModP := uint64(0)
		if fibResidues != nil {
			fnModP = fibResidues[i]
		} else {
			fnModP, _ = FastDoublingModUint64(n, p)
		}
		if !CheckPellIdentityMod(n, fnModP, residues[i], p) {
			return nil, fmt.Errorf("cert: pell identity failed at challenge prime[%d] for N=%d", i, n)
		}
	}
	return residues, nil
}

func resolveCertScientific(limbs []uint64, bitlen, limbCount uint64, topLimbs []uint64, precision int) (string, error) {
	sci, err := fibc.FormatScientific61(bitlen, topLimbs, limbCount <= fibc.BoundaryLimbWindow, precision)
	if err == nil {
		return sci, nil
	}
	if errors.Is(err, fibc.ErrInvalidPrecision) {
		return "", err
	}
	_, fallback := fibc.FormatScientific(limbs, precision)
	if fallback == "" {
		return "", fmt.Errorf("cert: format scientific notation: %w", err)
	}
	return fallback, nil
}

func sealOrSignBuiltCert(c *TitanCertificate, privKey ed25519.PrivateKey) error {
	if privKey != nil {
		if err := SignEd25519(c, privKey); err != nil {
			return fmt.Errorf("cert: sign certificate: %w", err)
		}
		return nil
	}
	if err := Seal(c); err != nil {
		return fmt.Errorf("cert: seal certificate: %w", err)
	}
	return nil
}

func normalizeBuildSequence(seq string) string {
	switch strings.ToLower(strings.TrimSpace(seq)) {
	case SequenceLucas:
		return SequenceLucas
	case SequencePair:
		return SequencePair
	default:
		return SequenceFib
	}
}

func normalizeEngine(algo string) string {
	normAlgo := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(algo)), " ", "-")
	if normAlgo == "" {
		return "fibcalc"
	}
	return "fibcalc-" + normAlgo
}

func currentRAMBytes() uint64 {
	samples := [1]metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	metrics.Read(samples[:])
	if samples[0].Value.Kind() == metrics.KindUint64 {
		return samples[0].Value.Uint64()
	}
	return 0
}

func durationToUint64MS(d time.Duration) uint64 {
	ms := d.Milliseconds()
	if ms <= 0 {
		return 0
	}
	return uint64(ms)
}

func trimLimbs(limbs []uint64) []uint64 {
	n := len(limbs)
	for n > 0 && limbs[n-1] == 0 {
		n--
	}
	return limbs[:n]
}
