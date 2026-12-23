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
