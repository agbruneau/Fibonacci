package cert

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/CPU/internal/fibc"
)

// Diff records a single field discrepancy between two TitanCertificate instances.
type Diff struct {
	Field string `json:"field"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

// CompareReport summarizes the cross-certificate equivalence check between two
// TitanCertificates across v1, v1.1, and v1.2.
type CompareReport struct {
	Match                 bool              `json:"match"`
	Sequence              string            `json:"sequence,omitempty"`
	N                     uint64            `json:"n"`
	Bitlen                uint64            `json:"bitlen"`
	Limbs                 uint64            `json:"limbs"`
	LucasBitlen           uint64            `json:"lucas_bitlen,omitempty"`
	LucasLimbs            uint64            `json:"lucas_limbs,omitempty"`
	M1                    uint64            `json:"m1"`
	M2                    uint64            `json:"m2"`
	SharedChallengePrimes int               `json:"shared_challenge_primes"`
	Diffs                 []Diff            `json:"diffs,omitempty"`
	LeftCert              *TitanCertificate `json:"-"`
	RightCert             *TitanCertificate `json:"-"`
}

// Compare compares two TitanCertificates across sequence, n, Fibonacci fields,
// Lucas v1.2 fields, step witnesses (M1/M2 & Cassini), Merkle roots, sci, and
// shared challenge primes. Comparing certificates of different sequences fails closed.
func Compare(a, b *TitanCertificate) (*CompareReport, error) {
	if a == nil || b == nil {
		return nil, errors.New("cert: cannot compare nil certificate")
	}

	seqA := EffectiveSequence(a)
	seqB := EffectiveSequence(b)

	var m1, m2 uint64
	if seqA == SequenceLucas {
		m1 = FastDoublingLucasModUint64(a.N, StepWitnessPrimeM1)
		m2 = FastDoublingLucasModUint64(a.N, StepWitnessPrimeM2)
	} else {
		m1, _ = FastDoublingModUint64(a.N, StepWitnessPrimeM1)
		m2, _ = FastDoublingModUint64(a.N, StepWitnessPrimeM2)
	}

	rep := &CompareReport{
		Sequence:    seqA,
		N:           a.N,
		Bitlen:      a.Bitlen,
		Limbs:       a.Limbs,
		LucasBitlen: a.LucasBitlen,
		LucasLimbs:  a.LucasLimbs,
		M1:          m1,
		M2:          m2,
		LeftCert:    a,
		RightCert:   b,
	}

	if seqA != seqB {
		rep.addDiff("sequence", seqA, seqB)
	}
	if a.N != b.N {
		rep.addDiff("n", strconv.FormatUint(a.N, 10), strconv.FormatUint(b.N, 10))
	}

	bothFib := seqA != SequenceLucas && seqB != SequenceLucas
	bothLucas := seqA != SequenceFib && seqB != SequenceFib

	if bothFib {
		compareFibCoreFields(rep, a, b)
	}
	if bothLucas {
		compareLucasCoreFields(rep, a, b)
	}
	compareWitnessAndMerkleFields(rep, a, b, bothFib, bothLucas)
	compareSciAndChallenges(rep, a, b, bothFib, bothLucas)

	rep.Match = len(rep.Diffs) == 0
	return rep, nil
}

// CompareResult compares a verified VerifyResult (.cert.json, .fibc, .lucc, or
// single-term pair bi-frame stream) against an external TitanCertificate.
// Multi-term streams are rejected.
func CompareResult(vr *VerifyResult, ext *TitanCertificate) (*CompareReport, error) {
	if vr == nil || ext == nil {
		return nil, errors.New("cert: cannot compare nil verification result or certificate")
	}
	if vr.Cert != nil {
		return Compare(vr.Cert, ext)
	}
	if vr.Summary == nil && vr.LucasSummary == nil {
		return nil, errors.New("cert: missing binary frame summary for comparison")
	}
	if vr.Sequence == SequencePair {
		if vr.Items != 2 {
			return nil, fmt.Errorf("cert: cannot compare multi-term pair stream (items=%d)", vr.Items)
		}
	} else if vr.Items != 1 {
		return nil, fmt.Errorf("cert: cannot compare multi-term stream (items=%d)", vr.Items)
	}

	okTrue := true
	synth := &TitanCertificate{
		N:                vr.N,
		SciPrecision:     ext.SciPrecision,
		ParentCassiniOK:  true,
		StepModOK:        true,
		ChallengePrimes:  vr.ChallengePrimes,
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
		synth.Residues = vr.Residues
		synth.MerkleRootSHA256 = vr.MerkleRootSHA256
		derived, err := fibc.FormatScientific61(vr.Summary.Bitlen, vr.Summary.TopLimbs, vr.Summary.Limbs <= fibc.BoundaryLimbWindow, ext.SciPrecision)
		if err != nil {
			return nil, fmt.Errorf("cert: reformat sci for comparison: %w", err)
		}
		synth.Sci = derived
	}
	if vr.LucasSummary != nil {
		synth.CertVersion = VersionV12
		synth.Sequence = vr.Sequence
		synth.LucasBitlen = vr.LucasSummary.Bitlen
		synth.LucasLimbs = vr.LucasSummary.Limbs
		synth.LUCCSHA256 = vr.LucasSummary.LUCCSHA256
		synth.LucasBoundarySHA256 = vr.LucasSummary.LucasBoundarySHA256
		synth.LucasLowLimbs = vr.LucasSummary.LowLimbs
		synth.LucasTopLimbs = vr.LucasSummary.TopLimbs
		synth.LucasSci = vr.LucasSci
		synth.LucasResidues = vr.LucasResidues
		synth.LucasMerkleRootSHA256 = vr.LucasMerkleRootSHA256
		synth.LucasIdentityOK = &okTrue
		derived, err := fibc.FormatScientific61(vr.LucasSummary.Bitlen, vr.LucasSummary.TopLimbs, vr.LucasSummary.Limbs <= fibc.BoundaryLimbWindow, ext.SciPrecision)
		if err != nil {
			return nil, fmt.Errorf("cert: reformat lucas_sci for comparison: %w", err)
		}
		synth.LucasSci = derived
	}
	return Compare(synth, ext)
}

func (r *CompareReport) addDiff(field, left, right string) {
	r.Diffs = append(r.Diffs, Diff{Field: field, Left: left, Right: right})
}

func compareFibCoreFields(rep *CompareReport, a, b *TitanCertificate) {
	if a.Bitlen != b.Bitlen {
		rep.addDiff("bitlen", strconv.FormatUint(a.Bitlen, 10), strconv.FormatUint(b.Bitlen, 10))
	}
	if a.Limbs != b.Limbs {
		rep.addDiff("limbs", strconv.FormatUint(a.Limbs, 10), strconv.FormatUint(b.Limbs, 10))
	}
	if subtle.ConstantTimeCompare([]byte(a.FIBCSHA256), []byte(b.FIBCSHA256)) != 1 {
		rep.addDiff("fibc_sha256", a.FIBCSHA256, b.FIBCSHA256)
	}
	if subtle.ConstantTimeCompare([]byte(a.BoundarySHA256), []byte(b.BoundarySHA256)) != 1 {
		rep.addDiff("boundary_sha256", a.BoundarySHA256, b.BoundarySHA256)
	}
	if !slices.Equal(a.LowLimbs, b.LowLimbs) {
		rep.addDiff("low_limbs", fmt.Sprintf("%v", a.LowLimbs), fmt.Sprintf("%v", b.LowLimbs))
	}
	if !slices.Equal(a.TopLimbs, b.TopLimbs) {
		rep.addDiff("top_limbs", fmt.Sprintf("%v", a.TopLimbs), fmt.Sprintf("%v", b.TopLimbs))
	}
}

func compareLucasCoreFields(rep *CompareReport, a, b *TitanCertificate) {
	aOK := a.LucasIdentityOK != nil && *a.LucasIdentityOK
	bOK := b.LucasIdentityOK != nil && *b.LucasIdentityOK
	if !aOK || !bOK {
		rep.addDiff("lucas_identity_ok", strconv.FormatBool(aOK), strconv.FormatBool(bOK))
	}
	if a.LucasBitlen != b.LucasBitlen {
		rep.addDiff("lucas_bitlen", strconv.FormatUint(a.LucasBitlen, 10), strconv.FormatUint(b.LucasBitlen, 10))
	}
	if a.LucasLimbs != b.LucasLimbs {
		rep.addDiff("lucas_limbs", strconv.FormatUint(a.LucasLimbs, 10), strconv.FormatUint(b.LucasLimbs, 10))
	}
	if subtle.ConstantTimeCompare([]byte(a.LUCCSHA256), []byte(b.LUCCSHA256)) != 1 {
		rep.addDiff("lucc_sha256", a.LUCCSHA256, b.LUCCSHA256)
	}
	if subtle.ConstantTimeCompare([]byte(a.LucasBoundarySHA256), []byte(b.LucasBoundarySHA256)) != 1 {
		rep.addDiff("lucas_boundary_sha256", a.LucasBoundarySHA256, b.LucasBoundarySHA256)
	}
	if !slices.Equal(a.LucasLowLimbs, b.LucasLowLimbs) {
		rep.addDiff("lucas_low_limbs", fmt.Sprintf("%v", a.LucasLowLimbs), fmt.Sprintf("%v", b.LucasLowLimbs))
	}
	if !slices.Equal(a.LucasTopLimbs, b.LucasTopLimbs) {
		rep.addDiff("lucas_top_limbs", fmt.Sprintf("%v", a.LucasTopLimbs), fmt.Sprintf("%v", b.LucasTopLimbs))
	}
}

func compareWitnessAndMerkleFields(rep *CompareReport, a, b *TitanCertificate, bothFib, bothLucas bool) {
	if !a.StepModOK || !b.StepModOK {
		rep.addDiff("m1_m2_step_mod_ok", strconv.FormatBool(a.StepModOK), strconv.FormatBool(b.StepModOK))
	}
	if !a.ParentCassiniOK || !b.ParentCassiniOK {
		rep.addDiff("parent_cassini_ok", strconv.FormatBool(a.ParentCassiniOK), strconv.FormatBool(b.ParentCassiniOK))
	}
	if a.MerkleChunkBytes != b.MerkleChunkBytes {
		rep.addDiff("merkle_chunk_bytes",
			strconv.FormatUint(a.MerkleChunkBytes, 10),
			strconv.FormatUint(b.MerkleChunkBytes, 10))
	}
	if bothFib && subtle.ConstantTimeCompare([]byte(a.MerkleRootSHA256), []byte(b.MerkleRootSHA256)) != 1 {
		rep.addDiff("merkle_root_sha256", a.MerkleRootSHA256, b.MerkleRootSHA256)
	}
	if bothLucas && subtle.ConstantTimeCompare([]byte(a.LucasMerkleRootSHA256), []byte(b.LucasMerkleRootSHA256)) != 1 {
		rep.addDiff("lucas_merkle_root_sha256", a.LucasMerkleRootSHA256, b.LucasMerkleRootSHA256)
	}
}

func compareSciAndChallenges(rep *CompareReport, a, b *TitanCertificate, bothFib, bothLucas bool) {
	compareSciFields(rep, a, b, bothFib, bothLucas)
	compareChallengeResidues(rep, a, b, bothFib, bothLucas)
}

func compareSciFields(rep *CompareReport, a, b *TitanCertificate, bothFib, bothLucas bool) {
	if a.SciPrecision != b.SciPrecision {
		rep.addDiff("sci_precision", strconv.Itoa(a.SciPrecision), strconv.Itoa(b.SciPrecision))
		return
	}
	if bothFib && a.Sci != b.Sci {
		rep.addDiff("sci", a.Sci, b.Sci)
	}
	if bothLucas && a.LucasSci != b.LucasSci {
		rep.addDiff("lucas_sci", a.LucasSci, b.LucasSci)
	}
}

func checkChallengeResidueLengths(rep *CompareReport, a, b *TitanCertificate, bothFib, bothLucas bool) bool {
	fibLenMismatch := bothFib && (len(a.ChallengePrimes) != len(a.Residues) || len(b.ChallengePrimes) != len(b.Residues))
	if fibLenMismatch {
		rep.addDiff("challenge_residues_len",
			fmt.Sprintf("%d/%d", len(a.ChallengePrimes), len(a.Residues)),
			fmt.Sprintf("%d/%d", len(b.ChallengePrimes), len(b.Residues)))
	}
	lucasLenMismatch := bothLucas && (len(a.ChallengePrimes) != len(a.LucasResidues) || len(b.ChallengePrimes) != len(b.LucasResidues))
	if lucasLenMismatch {
		rep.addDiff("lucas_challenge_residues_len",
			fmt.Sprintf("%d/%d", len(a.ChallengePrimes), len(a.LucasResidues)),
			fmt.Sprintf("%d/%d", len(b.ChallengePrimes), len(b.LucasResidues)))
	}
	return fibLenMismatch || lucasLenMismatch
}

func compareChallengeResidues(rep *CompareReport, a, b *TitanCertificate, bothFib, bothLucas bool) {
	if checkChallengeResidueLengths(rep, a, b, bothFib, bothLucas) {
		return
	}

	leftIdx := make(map[uint64]int, len(a.ChallengePrimes))
	for i, p := range a.ChallengePrimes {
		leftIdx[p] = i
	}
	for j, p := range b.ChallengePrimes {
		i, ok := leftIdx[p]
		if !ok {
			continue
		}
		rep.SharedChallengePrimes++
		if bothFib && a.Residues[i] != b.Residues[j] {
			rep.addDiff(fmt.Sprintf("challenge_prime[%d]", p),
				strconv.FormatUint(a.Residues[i], 10),
				strconv.FormatUint(b.Residues[j], 10))
		}
		if bothLucas && a.LucasResidues[i] != b.LucasResidues[j] {
			rep.addDiff(fmt.Sprintf("lucas_challenge_prime[%d]", p),
				strconv.FormatUint(a.LucasResidues[i], 10),
				strconv.FormatUint(b.LucasResidues[j], 10))
		}
	}
}
