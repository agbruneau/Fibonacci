package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Enforce M5: EVERY uint64 field in every canonical FibColab report struct must carry json:",string".
func TestAllReportUint64FieldsAreStringEncoded(t *testing.T) {
	t.Parallel()

	reportTypes := []reflect.Type{
		reflect.TypeFor[AuthCheckReport](),
		reflect.TypeFor[PlanReport](),
		reflect.TypeFor[ProbeReport](),
		reflect.TypeFor[EngineRunSummary](),
		reflect.TypeFor[RunReport](),
		reflect.TypeFor[SessionReport](),
	}

	for _, typ := range reportTypes {
		for i := range typ.NumField() {
			field := typ.Field(i)
			if field.Type.Kind() != reflect.Uint64 {
				continue
			}
			tag := field.Tag.Get("json")
			if !strings.Contains(tag, ",string") {
				t.Errorf("%s.%s (uint64) json tag %q is missing unconditional ,string", typ.Name(), field.Name, tag)
			}
		}
	}
}

func TestLargeUint64RoundTripAndProofRank(t *testing.T) {
	t.Parallel()

	const bigN uint64 = 2_500_000_000_000_000_000
	in := RunReport{
		Command:          "cross-verify",
		Mode:             "cross-verify",
		N:                bigN,
		Bitlen:           1_735_604_784_076_543_254,
		Limbs:            27_118_824_751_195_989,
		ResultBytes:      216_950_598_009_567_936,
		ProofStatus:      ProofRemoteDualEngine,
		MerkleChunkBytes: 16 << 20,
		ElapsedMS:        12345,
		OK:               true,
	}
	raw, err := MarshalCanonicalJSON(in)
	if err != nil {
		t.Fatalf("MarshalCanonicalJSON failed: %v", err)
	}
	if !strings.Contains(string(raw), `"n": "2500000000000000000"`) {
		t.Fatalf("expected string-encoded n in JSON, got:\n%s", string(raw))
	}

	var out RunReport
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if out.N != bigN || out.Bitlen != in.Bitlen || out.Limbs != in.Limbs || out.ResultBytes != in.ResultBytes {
		t.Errorf("round-trip mismatch: got %+v", out)
	}

	if ProofRank(ProofLocalFIBCVerified) <= ProofRank(ProofRemoteDualEngine) ||
		ProofRank(ProofRemoteDualEngine) <= ProofRank(ProofRemoteCertConsistent) ||
		ProofRank(ProofRemoteCertConsistent) <= ProofRank(ProofNone) {
		t.Error("unexpected ProofRank ordering")
	}
}

func TestCompareEngineSummariesAndCertParse(t *testing.T) {
	t.Parallel()

	base := &EngineRunSummary{
		Engine:           "fibcalc",
		Bitlen:           694_241,
		Limbs:            10_848,
		Sci:              "1.953282128707757731632014947596256e+208987",
		SciPrecision:     34,
		FIBCSHA256:       strings.Repeat("a", 64),
		BoundarySHA256:   strings.Repeat("b", 64),
		MerkleChunkBytes: 16 << 20,
		MerkleRootSHA256: strings.Repeat("c", 64),
	}
	gpu := *base
	gpu.Engine = "cuda"

	match := CompareEngineSummaries(base, &gpu, true)
	if !match.Match || !match.SciMatch || !match.FIBCSHA256Match || !match.BoundarySHA256Match || !match.MerkleRootMatch || !match.RemoteFIBCVerified {
		t.Fatalf("expected full match, got %+v", match)
	}

	if nilCmp := CompareEngineSummaries(nil, &gpu, false); nilCmp.Match || len(nilCmp.Diffs) != 1 {
		t.Errorf("expected nil summary mismatch, got %+v", nilCmp)
	}

	diffGPU := gpu
	diffGPU.Bitlen++
	diffGPU.Limbs++
	diffGPU.Sci = "0e+0"
	diffGPU.FIBCSHA256 = strings.Repeat("d", 64)
	diffGPU.BoundarySHA256 = strings.Repeat("e", 64)
	diffGPU.MerkleChunkBytes = 0
	diffGPU.MerkleRootSHA256 = strings.Repeat("f", 64)
	mis := CompareEngineSummaries(base, &diffGPU, false)
	if mis.Match || len(mis.Diffs) != 7 {
		t.Errorf("expected 7 diffs, got %+v", mis)
	}

	certJSON := []byte(`{"cert_version":"titancert-v1.1","n":1000000,"bitlen":694241,"limbs":10848,"fibc_sha256":"` + strings.Repeat("a", 64) + `","sci":"1.953282e+208987","sci_precision":7}`)
	cert, err := ParseNativeTitanCertificate(certJSON)
	if err != nil || cert.N != 1_000_000 || cert.Bitlen != 694_241 {
		t.Fatalf("ParseNativeTitanCertificate = (%+v, %v)", cert, err)
	}
	if _, err := ParseNativeTitanCertificate(nil); err == nil {
		t.Error("expected empty cert error")
	}
	if _, err := ParseNativeTitanCertificate([]byte("{bad")); err == nil {
		t.Error("expected malformed cert error")
	}
}

func TestWriteJSONAtomic(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dst := filepath.Join(dir, "nested", "report.json")
	if err := WriteJSONAtomic(dst, PlanReport{N: 1000, Feasible: true}); err != nil {
		t.Fatalf("WriteJSONAtomic failed: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read written file: %v", err)
	}
	if !strings.Contains(string(raw), `"n": "1000"`) {
		t.Errorf("unexpected file content: %s", string(raw))
	}

	// Overwrite existing file cleanly.
	if err := WriteJSONAtomic(dst, PlanReport{N: 2000, Feasible: false}); err != nil {
		t.Fatalf("WriteJSONAtomic overwrite failed: %v", err)
	}
	if err := WriteBytesAtomic("", []byte("x"), 0o600); err == nil {
		t.Error("expected empty path error")
	}
	if err := WriteBytesAtomic(dir, []byte("x"), 0o600); err == nil {
		t.Error("expected rename-over-directory error")
	}
	if err := WriteJSONAtomic(dst, make(chan int)); err == nil {
		t.Error("expected marshal error for unserializable value")
	}
}
