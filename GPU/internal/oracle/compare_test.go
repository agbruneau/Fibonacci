package oracle_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func boundaryDigestForTest(domain string, n, bitlen, limbs uint64, low, top []uint64) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	var b [8]byte
	writeU64 := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		_, _ = h.Write(b[:])
	}
	writeU64(n)
	writeU64(bitlen)
	writeU64(limbs)
	writeU64(uint64(len(low)))
	for _, w := range low {
		writeU64(w)
	}
	writeU64(uint64(len(top)))
	for _, w := range top {
		writeU64(w)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestCompareCertsV11AndV12(t *testing.T) {
	t.Parallel()

	if _, err := oracle.CompareCerts(nil, nil); err == nil {
		t.Fatal("expected nil cert comparison error")
	}
	if got := oracle.EffectiveSequence(nil); got != oracle.SequenceFib {
		t.Errorf("EffectiveSequence(nil) = %q, want fib", got)
	}

	// 1. Matching pair v1.2 certificates.
	pA := makeValidV12Cert(t, 1000, oracle.SequencePair, true)
	pB := makeValidV12Cert(t, 1000, oracle.SequencePair, true)
	pB.ChallengePrimes = append([]uint64(nil), pA.ChallengePrimes...)
	pB.Residues = append([]uint64(nil), pA.Residues...)
	pB.LucasResidues = append([]uint64(nil), pA.LucasResidues...)
	rep, err := oracle.CompareCerts(pA, pB)
	if err != nil || !rep.Match || rep.Sequence != oracle.SequencePair || rep.SharedChallengePrimes != len(pA.ChallengePrimes) {
		t.Fatalf("CompareCerts(pair MATCH) = (%+v, %v)", rep, err)
	}

	// 2. Matching lucas-only v1.2 certificates.
	lA := makeValidV12Cert(t, 93, oracle.SequenceLucas, true)
	lB := makeValidV12Cert(t, 93, oracle.SequenceLucas, true)
	lB.ChallengePrimes = append([]uint64(nil), lA.ChallengePrimes...)
	lB.LucasResidues = append([]uint64(nil), lA.LucasResidues...)
	lRep, err := oracle.CompareCerts(lA, lB)
	if err != nil || !lRep.Match || lRep.Sequence != oracle.SequenceLucas || lRep.SharedChallengePrimes != len(lA.ChallengePrimes) {
		t.Fatalf("CompareCerts(lucas MATCH) = (%+v, %v)", lRep, err)
	}

	// 3. PROTO-04 negative witness: comparing fib vs lucas -> Match == false with sequence diff.
	fibCert := &oracle.TitanCertificate{
		CertVersion:     oracle.CertVersionV11,
		N:               93,
		ParentCassiniOK: true,
		StepModOK:       true,
		SciPrecision:    7,
	}
	seqDiffRep, err := oracle.CompareCerts(fibCert, lA)
	if err != nil || seqDiffRep.Match {
		t.Fatalf("PROTO-04: CompareCerts(fib vs lucas) = (%+v, %v), want Match=false", seqDiffRep, err)
	}

	// 4. Divergence across every Fibonacci and Lucas field reported accurately.
	bad := *pB
	fVal := false
	bad.N = 999
	bad.StepModOK = false
	bad.ParentCassiniOK = false
	bad.MerkleChunkBytes = 8 << 20
	bad.SciPrecision = 10
	bad.Bitlen++
	bad.Limbs++
	bad.FIBCSHA256 = strings.Repeat("f", 64)
	bad.BoundarySHA256 = strings.Repeat("e", 64)
	bad.LowLimbs = []uint64{1}
	bad.TopLimbs = []uint64{1}
	bad.MerkleRootSHA256 = strings.Repeat("1", 64)
	bad.LucasIdentityOK = &fVal
	bad.LucasBitlen++
	bad.LucasLimbs++
	bad.LUCCSHA256 = strings.Repeat("9", 64)
	bad.LucasBoundarySHA256 = strings.Repeat("8", 64)
	bad.LucasLowLimbs = []uint64{9}
	bad.LucasTopLimbs = []uint64{9}
	bad.LucasMerkleRootSHA256 = strings.Repeat("7", 64)
	bad.Residues = append([]uint64(nil), pB.Residues...)
	bad.Residues[0]++
	bad.LucasResidues = append([]uint64(nil), pB.LucasResidues...)
	bad.LucasResidues[0]++

	diffRep, err := oracle.CompareCerts(pA, &bad)
	if err != nil || diffRep.Match || len(diffRep.Diffs) < 15 {
		t.Fatalf("CompareCerts(divergent) = (%+v, %v), expected >=15 diffs", diffRep, err)
	}

	// Sci/LucasSci mismatch with equal precision & residue length mismatch.
	badSci := *pB
	badSci.Sci = "9.999999e+00"
	badSci.LucasSci = "8.888888e+00"
	badSci.Residues = nil
	badSci.LucasResidues = nil
	sciRep, err := oracle.CompareCerts(pA, &badSci)
	if err != nil || sciRep.Match || len(sciRep.Diffs) < 4 {
		t.Fatalf("CompareCerts(sci+len diff) = (%+v, %v)", sciRep, err)
	}
}

func TestCompareCerts_CanonicalDiffNamesAndSharedPrimes(t *testing.T) {
	t.Parallel()

	pA := makeValidV12Cert(t, 1000, oracle.SequencePair, true)
	pB := makeValidV12Cert(t, 1000, oracle.SequencePair, true)
	pB.ChallengePrimes = append([]uint64(nil), pA.ChallengePrimes...)
	pB.Residues = append([]uint64(nil), pA.Residues...)
	pB.LucasResidues = append([]uint64(nil), pA.LucasResidues...)

	hasDiff := func(rep *oracle.CompareReport, field string) bool {
		for _, d := range rep.Diffs {
			if d.Field == field {
				return true
			}
		}
		return false
	}

	// 1. Canonical m1_m2_step_mod_ok and challenge_residues_len diff names.
	badFib := *pB
	badFib.StepModOK = false
	badFib.Residues = badFib.Residues[:1]
	fibRep, err := oracle.CompareCerts(pA, &badFib)
	if err != nil || fibRep.Match {
		t.Fatalf("CompareCerts(badFib) = (%+v, %v), want Match=false", fibRep, err)
	}
	if !hasDiff(fibRep, "m1_m2_step_mod_ok") {
		t.Errorf("missing canonical diff m1_m2_step_mod_ok in %+v", fibRep.Diffs)
	}
	if !hasDiff(fibRep, "challenge_residues_len") {
		t.Errorf("missing canonical diff challenge_residues_len in %+v", fibRep.Diffs)
	}
	if fibRep.SharedChallengePrimes != 0 {
		t.Errorf("SharedChallengePrimes on length mismatch = %d, want 0", fibRep.SharedChallengePrimes)
	}

	// 2. Canonical lucas_challenge_residues_len diff name.
	lA := makeValidV12Cert(t, 93, oracle.SequenceLucas, true)
	lB := makeValidV12Cert(t, 93, oracle.SequenceLucas, true)
	lB.ChallengePrimes = append([]uint64(nil), lA.ChallengePrimes...)
	lB.LucasResidues = lA.LucasResidues[:1]
	lucasRep, err := oracle.CompareCerts(lA, lB)
	if err != nil || lucasRep.Match {
		t.Fatalf("CompareCerts(badLucas) = (%+v, %v), want Match=false", lucasRep, err)
	}
	if !hasDiff(lucasRep, "lucas_challenge_residues_len") {
		t.Errorf("missing canonical diff lucas_challenge_residues_len in %+v", lucasRep.Diffs)
	}
	if lucasRep.SharedChallengePrimes != 0 {
		t.Errorf("SharedChallengePrimes on lucas length mismatch = %d, want 0", lucasRep.SharedChallengePrimes)
	}

	// 3. Pair vs Lucas shares primes symmetrically regardless of left/right order.
	p1000 := makeValidV12Cert(t, 1000, oracle.SequencePair, true)
	l1000 := makeValidV12Cert(t, 1000, oracle.SequenceLucas, true)
	l1000.ChallengePrimes = append([]uint64(nil), p1000.ChallengePrimes...)
	l1000.LucasResidues = append([]uint64(nil), p1000.LucasResidues...)
	rPL, err := oracle.CompareCerts(p1000, l1000)
	if err != nil || rPL.Match {
		t.Fatalf("CompareCerts(pair vs lucas) = (%+v, %v)", rPL, err)
	}
	rLP, err := oracle.CompareCerts(l1000, p1000)
	if err != nil || rLP.Match {
		t.Fatalf("CompareCerts(lucas vs pair) = (%+v, %v)", rLP, err)
	}
	if rPL.SharedChallengePrimes != len(p1000.ChallengePrimes) || rLP.SharedChallengePrimes != len(p1000.ChallengePrimes) {
		t.Errorf("asymmetric SharedChallengePrimes: pair->lucas=%d, lucas->pair=%d, want %d",
			rPL.SharedChallengePrimes, rLP.SharedChallengePrimes, len(p1000.ChallengePrimes))
	}
}
