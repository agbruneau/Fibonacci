package oracle

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

const (
	// StatusVerifiedEndToEnd indicates a streamed .fibc artifact passed full
	// end-to-end cryptographic and mathematical verification with fresh primes.
	StatusVerifiedEndToEnd = "VERIFIED_END_TO_END"
	// StatusCertConsistentNotE2E indicates a standalone .cert.json passed
	// internal algebraic and cryptographic consistency checks (not an E2E .fibc proof).
	StatusCertConsistentNotE2E = "CERT_CONSISTENT_NOT_E2E_PROOF"
)

// CertDiff records a single field discrepancy between two TitanCertificate instances.
type CertDiff struct {
	Field string `json:"field"`
	Left  string `json:"left"`
	Right string `json:"right"`
}

// CompareReport summarizes the cross-certificate equivalence check between two
// TitanCertificates (e.g., FibCalc CPU vs FibTitan GPU).
type CompareReport struct {
	Match                 bool              `json:"match"`
	N                     uint64            `json:"n"`
	Bitlen                uint64            `json:"bitlen"`
	Limbs                 uint64            `json:"limbs"`
	M1                    uint64            `json:"m1"`
	M2                    uint64            `json:"m2"`
	SharedChallengePrimes int               `json:"shared_challenge_primes"`
	Diffs                 []CertDiff        `json:"diffs,omitempty"`
	LeftCert              *TitanCertificate `json:"-"`
	RightCert             *TitanCertificate `json:"-"`
}

// CompareCerts compares two TitanCertificates across n, bitlen, limbs,
// fibc_sha256, boundary_sha256, low/top limbs, step witnesses (M1/M2 & Cassini),
// merkle_chunk_bytes, merkle_root_sha256, sci, and any shared challenge primes.
func CompareCerts(a, b *TitanCertificate) (*CompareReport, error) {
	if a == nil || b == nil {
		return nil, errors.New("oracle: cannot compare nil certificate")
	}

	m1, _ := FastDoublingModUint64(a.N, StepWitnessPrimeM1)
	m2, _ := FastDoublingModUint64(a.N, StepWitnessPrimeM2)
	rep := &CompareReport{
		N:         a.N,
		Bitlen:    a.Bitlen,
		Limbs:     a.Limbs,
		M1:        m1,
		M2:        m2,
		LeftCert:  a,
		RightCert: b,
	}

	compareCoreFields(rep, a, b)
	compareWitnessAndMerkleFields(rep, a, b)
	compareSciAndChallenges(rep, a, b)

	rep.Match = len(rep.Diffs) == 0
	return rep, nil
}

func (r *CompareReport) addDiff(field, left, right string) {
	r.Diffs = append(r.Diffs, CertDiff{Field: field, Left: left, Right: right})
}

func compareCoreFields(rep *CompareReport, a, b *TitanCertificate) {
	if a.N != b.N {
		rep.addDiff("n", strconv.FormatUint(a.N, 10), strconv.FormatUint(b.N, 10))
	}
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

func compareWitnessAndMerkleFields(rep *CompareReport, a, b *TitanCertificate) {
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
	if subtle.ConstantTimeCompare([]byte(a.MerkleRootSHA256), []byte(b.MerkleRootSHA256)) != 1 {
		rep.addDiff("merkle_root_sha256", a.MerkleRootSHA256, b.MerkleRootSHA256)
	}
}

func compareSciAndChallenges(rep *CompareReport, a, b *TitanCertificate) {
	if a.SciPrecision == b.SciPrecision {
		if a.Sci != b.Sci {
			rep.addDiff("sci", a.Sci, b.Sci)
		}
	} else {
		rep.addDiff("sci_precision", strconv.Itoa(a.SciPrecision), strconv.Itoa(b.SciPrecision))
	}

	if len(a.ChallengePrimes) != len(a.Residues) || len(b.ChallengePrimes) != len(b.Residues) {
		rep.addDiff("challenge_residues_len",
			fmt.Sprintf("%d/%d", len(a.ChallengePrimes), len(a.Residues)),
			fmt.Sprintf("%d/%d", len(b.ChallengePrimes), len(b.Residues)))
		return
	}

	leftByPrime := make(map[uint64]uint64, len(a.ChallengePrimes))
	for i, p := range a.ChallengePrimes {
		leftByPrime[p] = a.Residues[i]
	}
	for i, p := range b.ChallengePrimes {
		if leftRes, ok := leftByPrime[p]; ok {
			rep.SharedChallengePrimes++
			if leftRes != b.Residues[i] {
				rep.addDiff(fmt.Sprintf("challenge_prime[%d]", p),
					strconv.FormatUint(leftRes, 10),
					strconv.FormatUint(b.Residues[i], 10))
			}
		}
	}
}
