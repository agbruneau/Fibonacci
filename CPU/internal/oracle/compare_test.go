package oracle

import (
	"strings"
	"testing"
)

func TestCompareCertsMatchAndMismatches(t *testing.T) {
	t.Parallel()

	left := makeValidTestCert(t, 1000, true)
	right := makeValidTestCert(t, 1000, true)
	// Force at least one shared challenge prime between left and right
	right.ChallengePrimes[0] = left.ChallengePrimes[0]
	right.Residues[0] = left.Residues[0]
	right.Engine = "cuda"
	right.Regime = "R2"
	if err := SealCert(right); err != nil {
		t.Fatalf("SealCert(right): %v", err)
	}

	rep, err := CompareCerts(left, right)
	if err != nil {
		t.Fatalf("CompareCerts: %v", err)
	}
	if !rep.Match || len(rep.Diffs) != 0 {
		t.Fatalf("expected match, got diffs=%+v", rep.Diffs)
	}
	if rep.SharedChallengePrimes < 1 {
		t.Errorf("expected >= 1 shared challenge prime, got %d", rep.SharedChallengePrimes)
	}
	wantM1, _ := FastDoublingModUint64(1000, StepWitnessPrimeM1)
	wantM2, _ := FastDoublingModUint64(1000, StepWitnessPrimeM2)
	if rep.M1 != wantM1 || rep.M2 != wantM2 {
		t.Errorf("M1/M2 mismatch: (%d,%d) != (%d,%d)", rep.M1, rep.M2, wantM1, wantM2)
	}

	// Nil rejection
	if _, nErr := CompareCerts(nil, right); nErr == nil {
		t.Error("expected nil left error")
	}
	if _, nErr := CompareCerts(left, nil); nErr == nil {
		t.Error("expected nil right error")
	}

	// Discrepancy checks across every critical field
	tampered := *right
	tampered.N = 999
	tampered.Bitlen--
	tampered.Limbs--
	tampered.FIBCSHA256 = strings.Repeat("b", 64)
	tampered.BoundarySHA256 = strings.Repeat("c", 64)
	tampered.LowLimbs = append([]uint64(nil), right.LowLimbs...)
	tampered.LowLimbs[0] ^= 1
	tampered.TopLimbs = append([]uint64(nil), right.TopLimbs...)
	tampered.TopLimbs[0] ^= 1
	tampered.StepModOK = false
	tampered.ParentCassiniOK = false
	tampered.MerkleChunkBytes = 8 << 20
	tampered.MerkleRootSHA256 = strings.Repeat("d", 64)
	tampered.Sci = "9.999999e+208"
	tampered.Residues = append([]uint64(nil), right.Residues...)
	tampered.Residues[0] ^= 1

	badRep, err := CompareCerts(left, &tampered)
	if err != nil {
		t.Fatalf("CompareCerts(tampered): %v", err)
	}
	if badRep.Match {
		t.Fatal("expected Match=false for tampered cert")
	}
	if len(badRep.Diffs) < 12 {
		t.Errorf("expected >= 12 diffs, got %d: %+v", len(badRep.Diffs), badRep.Diffs)
	}

	// Precision mismatch and challenge length mismatch
	precMismatch := *right
	precMismatch.SciPrecision = 34
	precMismatch.Residues = precMismatch.Residues[:1]
	pRep, err := CompareCerts(left, &precMismatch)
	if err != nil {
		t.Fatalf("CompareCerts(precMismatch): %v", err)
	}
	if pRep.Match || len(pRep.Diffs) != 2 {
		t.Errorf("expected 2 diffs (sci_precision + challenge_residues_len), got %+v", pRep.Diffs)
	}
}

func TestCompareCertsV12LucasPairAndSequenceMismatch(t *testing.T) {
	t.Parallel()

	fibCert := makeValidTestCert(t, 1000, true)
	lucasLeft := makeValidV12TestCert(t, 1000, SequenceLucas, true)
	lucasRight := makeValidV12TestCert(t, 1000, SequenceLucas, true)
	lucasRight.ChallengePrimes[0] = lucasLeft.ChallengePrimes[0]
	lucasRight.LucasResidues[0] = lucasLeft.LucasResidues[0]
	lucasRight.Engine = "cuda"
	if err := SealCert(lucasRight); err != nil {
		t.Fatalf("SealCert(lucasRight): %v", err)
	}

	rep, err := CompareCerts(lucasLeft, lucasRight)
	if err != nil {
		t.Fatalf("CompareCerts(lucas): %v", err)
	}
	if !rep.Match || len(rep.Diffs) != 0 || rep.Sequence != SequenceLucas || rep.SharedChallengePrimes < 1 {
		t.Fatalf("expected lucas MATCH, got %+v", rep)
	}

	// Cross-sequence comparisons MUST fail closed (fib vs lucas, lucas vs pair, fib vs pair).
	pairCert := makeValidV12TestCert(t, 1000, SequencePair, true)
	for _, pair := range [][2]*TitanCertificate{
		{fibCert, lucasLeft},
		{lucasLeft, pairCert},
		{fibCert, pairCert},
	} {
		crossRep, cErr := CompareCerts(pair[0], pair[1])
		if cErr != nil {
			t.Fatalf("CompareCerts cross: %v", cErr)
		}
		if crossRep.Match {
			t.Errorf("expected Match=false for %s vs %s", EffectiveSequence(pair[0]), EffectiveSequence(pair[1]))
		}
	}

	// Tamper every Lucas field in pair mode.
	pairRight := makeValidV12TestCert(t, 1000, SequencePair, true)
	pairRight.ChallengePrimes[0] = pairCert.ChallengePrimes[0]
	pairRight.Residues[0] = pairCert.Residues[0]
	pairRight.LucasResidues[0] = pairCert.LucasResidues[0]
	if sErr := SealCert(pairRight); sErr != nil {
		t.Fatalf("SealCert(pairRight): %v", sErr)
	}
	pairMatch, err := CompareCerts(pairCert, pairRight)
	if err != nil || !pairMatch.Match {
		t.Fatalf("expected pair MATCH, got rep=%+v err=%v", pairMatch, err)
	}

	tampered := *pairRight
	okFalse := false
	tampered.LucasIdentityOK = &okFalse
	tampered.LucasBitlen--
	tampered.LucasLimbs--
	tampered.LUCCSHA256 = strings.Repeat("1", 64)
	tampered.LucasBoundarySHA256 = strings.Repeat("2", 64)
	tampered.LucasLowLimbs = append([]uint64(nil), pairRight.LucasLowLimbs...)
	tampered.LucasLowLimbs[0] ^= 1
	tampered.LucasTopLimbs = append([]uint64(nil), pairRight.LucasTopLimbs...)
	tampered.LucasTopLimbs[0] ^= 1
	tampered.LucasMerkleRootSHA256 = strings.Repeat("3", 64)
	tampered.LucasSci = "9.999999e+208"
	tampered.LucasResidues = append([]uint64(nil), pairRight.LucasResidues...)
	tampered.LucasResidues[0] ^= 1
	badRep, err := CompareCerts(pairCert, &tampered)
	if err != nil || badRep.Match || len(badRep.Diffs) < 10 {
		t.Fatalf("expected >= 10 lucas diffs, got rep=%+v err=%v", badRep, err)
	}

	lenMismatch := *lucasRight
	lenMismatch.LucasResidues = lenMismatch.LucasResidues[:1]
	lenRep, err := CompareCerts(lucasLeft, &lenMismatch)
	if err != nil || lenRep.Match {
		t.Fatalf("expected lucas_challenge_residues_len mismatch, got rep=%+v err=%v", lenRep, err)
	}
}

func TestCompareCerts_CanonicalDiffNamesAndSharedPrimes(t *testing.T) {
	t.Parallel()

	pA := makeValidV12TestCert(t, 1000, SequencePair, true)
	pB := makeValidV12TestCert(t, 1000, SequencePair, true)
	pB.ChallengePrimes = append([]uint64(nil), pA.ChallengePrimes...)
	pB.Residues = append([]uint64(nil), pA.Residues...)
	pB.LucasResidues = append([]uint64(nil), pA.LucasResidues...)

	hasDiff := func(rep *CompareReport, field string) bool {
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
	fibRep, err := CompareCerts(pA, &badFib)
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
	lA := makeValidV12TestCert(t, 93, SequenceLucas, true)
	lB := makeValidV12TestCert(t, 93, SequenceLucas, true)
	lB.ChallengePrimes = append([]uint64(nil), lA.ChallengePrimes...)
	lB.LucasResidues = lA.LucasResidues[:1]
	lucasRep, err := CompareCerts(lA, lB)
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
	p1000 := makeValidV12TestCert(t, 1000, SequencePair, true)
	l1000 := makeValidV12TestCert(t, 1000, SequenceLucas, true)
	l1000.ChallengePrimes = append([]uint64(nil), p1000.ChallengePrimes...)
	l1000.LucasResidues = append([]uint64(nil), p1000.LucasResidues...)
	rPL, err := CompareCerts(p1000, l1000)
	if err != nil || rPL.Match {
		t.Fatalf("CompareCerts(pair vs lucas) = (%+v, %v)", rPL, err)
	}
	rLP, err := CompareCerts(l1000, p1000)
	if err != nil || rLP.Match {
		t.Fatalf("CompareCerts(lucas vs pair) = (%+v, %v)", rLP, err)
	}
	if rPL.SharedChallengePrimes != len(p1000.ChallengePrimes) || rLP.SharedChallengePrimes != len(p1000.ChallengePrimes) {
		t.Errorf("asymmetric SharedChallengePrimes: pair->lucas=%d, lucas->pair=%d, want %d",
			rPL.SharedChallengePrimes, rLP.SharedChallengePrimes, len(p1000.ChallengePrimes))
	}
}
