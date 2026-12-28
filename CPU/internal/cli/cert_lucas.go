package cli

import (
	"crypto/ed25519"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/oracle"
)

func normalizeCertSequence(seq string) string {
	switch strings.ToLower(strings.TrimSpace(seq)) {
	case oracle.SequenceLucas:
		return oracle.SequenceLucas
	case oracle.SequencePair:
		return oracle.SequencePair
	default:
		return oracle.SequenceFib
	}
}

func resolveV12BuildInputs(cfg CertBuildConfig, seq string) (*big.Int, ed25519.PrivateKey, error) {
	if cfg.N > oracle.MaxSupportedIndex {
		return nil, nil, fmt.Errorf("index %d exceeds oracle maximum %d", cfg.N, oracle.MaxSupportedIndex)
	}
	lucasVal := cfg.LucasResult
	if seq == oracle.SequenceLucas && lucasVal == nil {
		lucasVal = cfg.Result
	}
	if lucasVal == nil || lucasVal.Sign() <= 0 {
		return nil, nil, errors.New("cannot certify nil or non-positive Lucas result")
	}
	if seq == oracle.SequencePair && (cfg.Result == nil || cfg.Result.Sign() < 0) {
		return nil, nil, errors.New("cannot certify nil or negative Fibonacci result in pair mode")
	}
	var privKey ed25519.PrivateKey
	if cfg.SignKeyPath != "" {
		var err error
		privKey, err = oracle.LoadEd25519PrivateKeyFile(cfg.SignKeyPath)
		if err != nil {
			return nil, nil, fmt.Errorf("load signing key: %w", err)
		}
	}
	return lucasVal, privKey, nil
}

func buildTitanCertificateV12(cfg CertBuildConfig, seq string) (*oracle.TitanCertificate, error) {
	lucasVal, privKey, err := resolveV12BuildInputs(cfg, seq)
	if err != nil {
		return nil, err
	}

	lucasWords := lucasVal.Bits()
	lucasBitlen := fibc.WordsBitLen(lucasWords)
	if want := oracle.ExactBitlenLucas(cfg.N); lucasBitlen != want {
		return nil, fmt.Errorf("computed lucas_bitlen %d != exact oracle bitlen %d for L(%d)", lucasBitlen, want, cfg.N)
	}
	lucasLimbs := fibc.LimbsCount(lucasBitlen)
	lucasLow, lucasTop := fibc.ExtractBoundaryLimbsFromWords(lucasWords)
	lucasBoundarySHA := fibc.LucasBoundarySHA256(cfg.N, lucasBitlen, lucasLimbs, lucasLow, lucasTop)
	lucasSci, err := resolveCertScientific(lucasVal, lucasBitlen, lucasLimbs, lucasTop, cfg.Precision)
	if err != nil {
		return nil, err
	}

	cert := newBaseV12Cert(cfg, seq, lucasBitlen, lucasLimbs, lucasBoundarySHA, lucasLow, lucasTop, lucasSci)

	if seq == oracle.SequencePair {
		err = populatePairCertFibAndStream(cert, cfg, lucasWords)
	} else {
		err = populateLucasOnlyStreamAndWitnesses(cert, cfg, lucasWords)
	}
	if err != nil {
		return nil, err
	}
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

func newBaseV12Cert(
	cfg CertBuildConfig,
	seq string,
	lucasBitlen, lucasLimbs uint64,
	lucasBoundarySHA string,
	lucasLow, lucasTop []uint64,
	lucasSci string,
) *oracle.TitanCertificate {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	var zeroDisk, zeroCU uint64
	ramPeak := ms.Sys
	elapsedMS := durationToUint64MS(cfg.Duration)
	okTrue := true

	engine := "fibcalc"
	if normAlgo := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(cfg.Algo)), " ", "-"); normAlgo != "" {
		engine = "fibcalc-" + normAlgo
	}

	return &oracle.TitanCertificate{
		CertVersion:         oracle.CertVersionV12,
		ProtocolVersion:     oracle.ProtocolVersion,
		Engine:              engine,
		Regime:              "CPU",
		N:                   cfg.N,
		SciPrecision:        cfg.Precision,
		ParentCassiniOK:     true,
		StepModOK:           true,
		PeakDiskBytes:       &zeroDisk,
		RAMPeakBytes:        &ramPeak,
		ElapsedMS:           &elapsedMS,
		LocalCUCost:         &zeroCU,
		MerkleChunkBytes:    cfg.MerkleChunkBytes,
		Sequence:            seq,
		LucasBitlen:         lucasBitlen,
		LucasLimbs:          lucasLimbs,
		LucasBoundarySHA256: lucasBoundarySHA,
		LucasLowLimbs:       lucasLow,
		LucasTopLimbs:       lucasTop,
		LucasSci:            lucasSci,
		LucasIdentityOK:     &okTrue,
	}
}

func populateLucasOnlyStreamAndWitnesses(cert *oracle.TitanCertificate, cfg CertBuildConfig, lucasWords []big.Word) error {
	luccSHA, lucasMerkle, err := streamLUCCForCert(cfg.BinOutPath, cfg.N, lucasWords, cfg.MerkleChunkBytes)
	if err != nil {
		return err
	}
	primes, lucasResidues, err := computeAndVerifyLucasWitnesses(cfg.N, lucasWords, nil, cfg.ChallengePrimes)
	if err != nil {
		return err
	}
	cert.LUCCSHA256 = luccSHA
	cert.LucasMerkleRootSHA256 = lucasMerkle
	cert.ChallengePrimes = primes
	cert.LucasResidues = lucasResidues
	return nil
}

func populatePairCertFibAndStream(cert *oracle.TitanCertificate, cfg CertBuildConfig, lucasWords []big.Word) error {
	fibWords := cfg.Result.Bits()
	fibBitlen := fibc.WordsBitLen(fibWords)
	if want := oracle.ExactBitlen(cfg.N); fibBitlen != want {
		return fmt.Errorf("computed bitlen %d != exact oracle bitlen %d for F(%d)", fibBitlen, want, cfg.N)
	}
	fibLimbs := fibc.LimbsCount(fibBitlen)
	fibLow, fibTop := fibc.ExtractBoundaryLimbsFromWords(fibWords)
	fibBoundarySHA := fibc.BoundarySHA256(cfg.N, fibBitlen, fibLimbs, fibLow, fibTop)
	fibSci, err := resolveCertScientific(cfg.Result, fibBitlen, fibLimbs, fibTop, cfg.Precision)
	if err != nil {
		return err
	}

	fibcSHA, fibMerkle, luccSHA, lucasMerkle, err := streamPairForCert(cfg.BinOutPath, cfg.N, fibWords, lucasWords, cfg.MerkleChunkBytes)
	if err != nil {
		return err
	}

	primes, fibResidues, err := computeAndVerifyWitnesses(cfg.N, fibWords, cfg.ChallengePrimes)
	if err != nil {
		return err
	}
	lucasResidues, err := verifyLucasWitnessesForPrimes(cfg.N, lucasWords, primes, fibResidues)
	if err != nil {
		return err
	}

	cert.Bitlen = fibBitlen
	cert.Limbs = fibLimbs
	cert.FIBCSHA256 = fibcSHA
	cert.BoundarySHA256 = fibBoundarySHA
	cert.LowLimbs = fibLow
	cert.TopLimbs = fibTop
	cert.Sci = fibSci
	cert.MerkleRootSHA256 = fibMerkle
	cert.LUCCSHA256 = luccSHA
	cert.LucasMerkleRootSHA256 = lucasMerkle
	cert.ChallengePrimes = primes
	cert.Residues = fibResidues
	cert.LucasResidues = lucasResidues
	return nil
}

func streamLUCCForCert(binOutPath string, n uint64, words []big.Word, merkleChunkBytes uint64) (luccSHA, merkleRoot string, err error) {
	if binOutPath == "" {
		return fibc.StreamLucasFrameAndHash(nil, n, words, merkleChunkBytes)
	}
	err = writeOutputFile(binOutPath, func(w io.Writer) error {
		var sErr error
		luccSHA, merkleRoot, sErr = fibc.StreamLucasFrameAndHash(w, n, words, merkleChunkBytes)
		return sErr
	})
	return luccSHA, merkleRoot, err
}

func streamPairForCert(binOutPath string, n uint64, fibWords, lucasWords []big.Word, merkleChunkBytes uint64) (fibcSHA, fibMerkle, luccSHA, lucasMerkle string, err error) {
	if binOutPath == "" {
		return fibc.StreamPairFramesAndHash(nil, n, fibWords, lucasWords, merkleChunkBytes)
	}
	err = writeOutputFile(binOutPath, func(w io.Writer) error {
		var sErr error
		fibcSHA, fibMerkle, luccSHA, lucasMerkle, sErr = fibc.StreamPairFramesAndHash(w, n, fibWords, lucasWords, merkleChunkBytes)
		return sErr
	})
	return fibcSHA, fibMerkle, luccSHA, lucasMerkle, err
}

func computeAndVerifyLucasWitnesses(n uint64, lucasWords []big.Word, fibResidues []uint64, challengeCount int) (primes, lucasResidues []uint64, err error) {
	if challengeCount <= 0 {
		challengeCount = oracle.DefaultChallengePrimes
	}
	primes, err = oracle.DrawChallengePrimes(challengeCount)
	if err != nil {
		return nil, nil, fmt.Errorf("draw challenge primes: %w", err)
	}
	lucasResidues, err = verifyLucasWitnessesForPrimes(n, lucasWords, primes, fibResidues)
	if err != nil {
		return nil, nil, err
	}
	return primes, lucasResidues, nil
}

func verifyLucasWitnessesForPrimes(n uint64, lucasWords []big.Word, primes, fibResidues []uint64) ([]uint64, error) {
	allModuli := make([]uint64, 0, len(primes)+2)
	allModuli = append(allModuli, oracle.StepWitnessPrimeM1, oracle.StepWitnessPrimeM2)
	allModuli = append(allModuli, primes...)

	allResidues, err := fibc.ReduceWordsModPrimes(lucasWords, allModuli)
	if err != nil {
		return nil, fmt.Errorf("reduce Lucas result mod witnesses: %w", err)
	}

	wantFibM1, wantFibNextM1 := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM1)
	if !oracle.CheckCassiniModM1(n, wantFibM1, wantFibNextM1) {
		return nil, fmt.Errorf("cassini witness mod M1 failed for N=%d", n)
	}
	wantLucasM1 := oracle.FastDoublingLucasModUint64(n, oracle.StepWitnessPrimeM1)
	if allResidues[0] != wantLucasM1 || !oracle.CheckPellIdentityMod(n, wantFibM1, allResidues[0], oracle.StepWitnessPrimeM1) {
		return nil, fmt.Errorf("lucas witness M1 / Pell mismatch for L(%d)", n)
	}

	wantFibM2, _ := oracle.FastDoublingModUint64(n, oracle.StepWitnessPrimeM2)
	wantLucasM2 := oracle.FastDoublingLucasModUint64(n, oracle.StepWitnessPrimeM2)
	if allResidues[1] != wantLucasM2 || !oracle.CheckPellIdentityMod(n, wantFibM2, allResidues[1], oracle.StepWitnessPrimeM2) {
		return nil, fmt.Errorf("lucas witness M2 / Pell mismatch for L(%d)", n)
	}

	residues := allResidues[2:]
	for i, p := range primes {
		wantLucas := oracle.FastDoublingLucasModUint64(n, p)
		if residues[i] != wantLucas {
			return nil, fmt.Errorf("lucas challenge prime[%d] residue mismatch for L(%d): got %d, want %d", i, n, residues[i], wantLucas)
		}
		fnModP := uint64(0)
		if fibResidues != nil {
			fnModP = fibResidues[i]
		} else {
			fnModP, _ = oracle.FastDoublingModUint64(n, p)
		}
		if !oracle.CheckPellIdentityMod(n, fnModP, residues[i], p) {
			return nil, fmt.Errorf("pell identity failed at challenge prime[%d] for N=%d", i, n)
		}
	}
	return residues, nil
}

type binaryStreamAccumulator struct {
	fibCount, lucasCount int
	firstKind            string
	lastFib              *fibc.FrameSummary
	lastFibSci           string
	lastFibMerkle        string
	lastLucas            *fibc.LucasFrameSummary
	lastLucasSci         string
	lastLucasMerkle      string
}

func (a *binaryStreamAccumulator) accept(f *fibc.MixedFrame, allModuli []uint64, prec int) error {
	if a.firstKind == "" {
		a.firstKind = f.Kind
	}
	if f.Kind == fibc.FrameKindFIBC {
		if vErr := verifySingleFrameMath(f.FIBC, allModuli); vErr != nil {
			return vErr
		}
		sci, sErr := fibc.FormatScientific61(f.FIBC.Bitlen, f.FIBC.TopLimbs, f.FIBC.Limbs <= fibc.BoundaryLimbWindow, prec)
		if sErr != nil {
			return fmt.Errorf("format sci61: %w", sErr)
		}
		a.fibCount++
		a.lastFib = f.FIBC
		a.lastFibSci = sci
		a.lastFibMerkle = f.MerkleRootSHA256
		return nil
	}
	if vErr := verifySingleLucasFrameMath(f.LUCC, allModuli); vErr != nil {
		return vErr
	}
	sci, sErr := fibc.FormatScientific61(f.LUCC.Bitlen, f.LUCC.TopLimbs, f.LUCC.Limbs <= fibc.BoundaryLimbWindow, prec)
	if sErr != nil {
		return fmt.Errorf("format lucas sci61: %w", sErr)
	}
	a.lucasCount++
	a.lastLucas = f.LUCC
	a.lastLucasSci = sci
	a.lastLucasMerkle = f.MerkleRootSHA256
	return nil
}

func verifyBinaryFrameStream(r io.Reader, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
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
		wholeMB *fibc.MerkleBuilder
		inspect = r
	)
	if cfg.MerkleChunkBytes > 0 {
		wholeMB, err = fibc.NewMerkleBuilder(cfg.MerkleChunkBytes)
		if err != nil {
			return nil, err
		}
		inspect = io.TeeReader(r, wholeMB)
	}

	prec := cfg.Precision
	if prec < fibc.MinSciPrecision {
		prec = fibc.DefaultSciPrecision
	}

	var acc binaryStreamAccumulator
	count, err := fibc.InspectMixedFrameStreamWithMerkle(inspect, allModuli, cfg.MerkleChunkBytes, func(f *fibc.MixedFrame) error {
		return acc.accept(f, allModuli, prec)
	})
	if err != nil {
		return nil, err
	}

	if acc.lucasCount == 0 {
		return finalizeFIBCVerifyResult(&acc, count, len(primes), wholeMB, cfg, start)
	}
	if acc.fibCount == 0 {
		return finalizeLUCCVerifyResult(&acc, count, len(primes), wholeMB, cfg, start)
	}
	return finalizePairVerifyResult(&acc, count, allModuli, len(primes), cfg, start)
}

func finalizeFIBCVerifyResult(acc *binaryStreamAccumulator, count, primeCount int, wholeMB *fibc.MerkleBuilder, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
	merkleRootHex, merkleVerified, err := finalizeVerifiedMerkle(wholeMB, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:               oracle.StatusVerifiedEndToEnd,
		TargetKind:           "fibc",
		Sequence:             oracle.SequenceFib,
		Items:                count,
		N:                    acc.lastFib.N,
		Bitlen:               acc.lastFib.Bitlen,
		Limbs:                acc.lastFib.Limbs,
		FIBCSHA256:           acc.lastFib.FIBCSHA256,
		BoundarySHA256:       acc.lastFib.BoundarySHA256,
		Sci:                  acc.lastFibSci,
		ChallengePrimesCount: primeCount,
		MerkleChunkBytes:     cfg.MerkleChunkBytes,
		MerkleRootSHA256:     merkleRootHex,
		MerkleVerified:       merkleVerified,
		VerifyDuration:       time.Since(start),
		Summary:              acc.lastFib,
	}, nil
}

func finalizeLUCCVerifyResult(acc *binaryStreamAccumulator, count, primeCount int, wholeMB *fibc.MerkleBuilder, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
	lucasRoot := acc.lastLucasMerkle
	if count > 1 && wholeMB != nil {
		var err error
		lucasRoot, _, err = finalizeVerifiedMerkle(wholeMB, "")
		if err != nil {
			return nil, err
		}
	}
	merkleVerified, err := verifyExpectedRootHex(lucasRoot, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:                oracle.StatusVerifiedEndToEnd,
		TargetKind:            "lucc",
		Sequence:              oracle.SequenceLucas,
		Items:                 count,
		N:                     acc.lastLucas.N,
		LucasBitlen:           acc.lastLucas.Bitlen,
		LucasLimbs:            acc.lastLucas.Limbs,
		LUCCSHA256:            acc.lastLucas.LUCCSHA256,
		LucasBoundarySHA256:   acc.lastLucas.LucasBoundarySHA256,
		LucasSci:              acc.lastLucasSci,
		LucasMerkleRootSHA256: lucasRoot,
		LucasIdentityOK:       true,
		ChallengePrimesCount:  primeCount,
		MerkleChunkBytes:      cfg.MerkleChunkBytes,
		MerkleVerified:        merkleVerified,
		VerifyDuration:        time.Since(start),
		LucasSummary:          acc.lastLucas,
	}, nil
}

func finalizePairVerifyResult(acc *binaryStreamAccumulator, count int, allModuli []uint64, primeCount int, cfg VerifyTargetConfig, start time.Time) (*VerifyResult, error) {
	if count != 2 || acc.fibCount != 1 || acc.lucasCount != 1 || acc.firstKind != fibc.FrameKindFIBC || acc.lastFib.N != acc.lastLucas.N {
		return nil, fmt.Errorf("invalid mixed FIBC/LUCC stream layout (fib=%d lucas=%d)", acc.fibCount, acc.lucasCount)
	}
	for i, mod := range allModuli {
		if !oracle.CheckPellIdentityMod(acc.lastFib.N, acc.lastFib.Residues[i], acc.lastLucas.Residues[i], mod) {
			return nil, fmt.Errorf("pair Pell identity mismatch at modulus index %d for N=%d", i, acc.lastFib.N)
		}
	}
	merkleVerified, err := verifyExpectedRootHex(acc.lastFibMerkle, cfg.ExpectedMerkleRoot)
	if err != nil {
		return nil, err
	}
	return &VerifyResult{
		Status:                oracle.StatusVerifiedEndToEnd,
		TargetKind:            "pair",
		Sequence:              oracle.SequencePair,
		Items:                 count,
		N:                     acc.lastFib.N,
		Bitlen:                acc.lastFib.Bitlen,
		Limbs:                 acc.lastFib.Limbs,
		FIBCSHA256:            acc.lastFib.FIBCSHA256,
		BoundarySHA256:        acc.lastFib.BoundarySHA256,
		Sci:                   acc.lastFibSci,
		LucasBitlen:           acc.lastLucas.Bitlen,
		LucasLimbs:            acc.lastLucas.Limbs,
		LUCCSHA256:            acc.lastLucas.LUCCSHA256,
		LucasBoundarySHA256:   acc.lastLucas.LucasBoundarySHA256,
		LucasSci:              acc.lastLucasSci,
		LucasMerkleRootSHA256: acc.lastLucasMerkle,
		LucasIdentityOK:       true,
		ChallengePrimesCount:  primeCount,
		MerkleChunkBytes:      cfg.MerkleChunkBytes,
		MerkleRootSHA256:      acc.lastFibMerkle,
		MerkleVerified:        merkleVerified,
		VerifyDuration:        time.Since(start),
		Summary:               acc.lastFib,
		LucasSummary:          acc.lastLucas,
	}, nil
}

func verifyExpectedRootHex(actual, expected string) (bool, error) {
	if expected == "" {
		return false, nil
	}
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		return false, fmt.Errorf("merkle_root_sha256 mismatch: got %s, want %s", actual, expected)
	}
	return true, nil
}

func verifySingleLucasFrameMath(s *fibc.LucasFrameSummary, moduli []uint64) error {
	if s.N > oracle.MaxSupportedIndex {
		return fmt.Errorf("index %d exceeds oracle maximum %d", s.N, oracle.MaxSupportedIndex)
	}
	wantBitlen := oracle.ExactBitlenLucas(s.N)
	if s.Bitlen != wantBitlen {
		return fmt.Errorf("lucas_bitlen %d != exact oracle bitlen %d", s.Bitlen, wantBitlen)
	}
	wantLow := oracle.FastDoublingLucasMod2Pow64W(s.N, len(s.LowLimbs))
	if !slices.Equal(s.LowLimbs, wantLow) {
		return fmt.Errorf("lucas_low_limbs mismatch for L(%d)", s.N)
	}
	if err := oracle.VerifyLucasTopLimbsBinet(s.N, s.Bitlen, s.TopLimbs); err != nil {
		return err
	}
	for i, p := range moduli {
		wantFn, _ := oracle.FastDoublingModUint64(s.N, p)
		wantLn := oracle.FastDoublingLucasModUint64(s.N, p)
		if s.Residues[i] != wantLn {
			return fmt.Errorf("lucas modular residue mismatch at modulus index %d for L(%d)", i, s.N)
		}
		if !oracle.CheckPellIdentityMod(s.N, wantFn, s.Residues[i], p) {
			return fmt.Errorf("lucas pell identity mismatch at modulus index %d for L(%d)", i, s.N)
		}
	}
	return nil
}

func compareStreamVerifyResultToCert(vr *VerifyResult, ext *oracle.TitanCertificate) (*oracle.CompareReport, error) {
	if vr.Summary == nil && vr.LucasSummary == nil {
		return nil, errors.New("missing binary frame summary for comparison")
	}
	okTrue := true
	synth := &oracle.TitanCertificate{
		N:                vr.N,
		SciPrecision:     ext.SciPrecision,
		ParentCassiniOK:  true,
		StepModOK:        true,
		MerkleChunkBytes: vr.MerkleChunkBytes,
		Engine:           vr.TargetKind + "-stream",
		Regime:           strings.ToUpper(vr.TargetKind),
	}
	if vr.Summary != nil {
		synth.Bitlen = vr.Summary.Bitlen
		synth.Limbs = vr.Summary.Limbs
		synth.FIBCSHA256 = vr.Summary.FIBCSHA256
		synth.BoundarySHA256 = vr.Summary.BoundarySHA256
		synth.LowLimbs = vr.Summary.LowLimbs
		synth.TopLimbs = vr.Summary.TopLimbs
		synth.Sci = vr.Sci
		synth.MerkleRootSHA256 = vr.MerkleRootSHA256
		if derived, err := fibc.FormatScientific61(vr.Summary.Bitlen, vr.Summary.TopLimbs, vr.Summary.Limbs <= fibc.BoundaryLimbWindow, ext.SciPrecision); err == nil {
			synth.Sci = derived
		}
	}
	if vr.LucasSummary != nil {
		synth.CertVersion = oracle.CertVersionV12
		synth.Sequence = vr.Sequence
		synth.LucasBitlen = vr.LucasSummary.Bitlen
		synth.LucasLimbs = vr.LucasSummary.Limbs
		synth.LUCCSHA256 = vr.LucasSummary.LUCCSHA256
		synth.LucasBoundarySHA256 = vr.LucasSummary.LucasBoundarySHA256
		synth.LucasLowLimbs = vr.LucasSummary.LowLimbs
		synth.LucasTopLimbs = vr.LucasSummary.TopLimbs
		synth.LucasSci = vr.LucasSci
		synth.LucasMerkleRootSHA256 = vr.LucasMerkleRootSHA256
		synth.LucasIdentityOK = &okTrue
		if derived, err := fibc.FormatScientific61(vr.LucasSummary.Bitlen, vr.LucasSummary.TopLimbs, vr.LucasSummary.Limbs <= fibc.BoundaryLimbWindow, ext.SciPrecision); err == nil {
			synth.LucasSci = derived
		}
	}
	return oracle.CompareCerts(synth, ext)
}

func writeLucasVerifyReport(out io.Writer, res *VerifyResult) error {
	if _, err := fmt.Fprintf(out, "%s: kind=%s sequence=%s items=%d N=%d lucas_bitlen=%d lucas_limbs=%d lucc_sha256=%s\n",
		res.Status, res.TargetKind, res.Sequence, res.Items, res.N, res.LucasBitlen, res.LucasLimbs, res.LUCCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "lucas_boundary_sha256=%s lucas_sci=%s lucas_identity_ok=%t primes=%d verify_ms=%d\n",
		res.LucasBoundarySHA256, res.LucasSci, res.LucasIdentityOK, res.ChallengePrimesCount, durationToUint64MS(res.VerifyDuration)); err != nil {
		return err
	}
	if res.LucasMerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "merkle_chunk_bytes=%d lucas_merkle_root_sha256=%s merkle_verified=%t\n",
			res.MerkleChunkBytes, res.LucasMerkleRootSHA256, res.MerkleVerified); err != nil {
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

func writePairLucasVerifyLines(out io.Writer, res *VerifyResult) error {
	if _, err := fmt.Fprintf(out, "sequence=%s lucas_bitlen=%d lucas_limbs=%d lucc_sha256=%s\n",
		res.Sequence, res.LucasBitlen, res.LucasLimbs, res.LUCCSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "lucas_boundary_sha256=%s lucas_sci=%s lucas_identity_ok=%t\n",
		res.LucasBoundarySHA256, res.LucasSci, res.LucasIdentityOK); err != nil {
		return err
	}
	if res.LucasMerkleRootSHA256 != "" {
		if _, err := fmt.Fprintf(out, "lucas_merkle_root_sha256=%s\n", res.LucasMerkleRootSHA256); err != nil {
			return err
		}
	}
	return nil
}
