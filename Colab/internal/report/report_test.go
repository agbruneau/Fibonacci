package report

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Enforce M5 recursively: EVERY uint64 (or *uint64) field in every canonical
// FibColab report struct and its nested types must carry json:",string", and
// no canonical report struct may embed raw numeric []uint64 slices.
func TestAllReportUint64FieldsAreStringEncoded(t *testing.T) {
	t.Parallel()

	reportTypes := []reflect.Type{
		reflect.TypeFor[VersionReport](),
		reflect.TypeFor[ErrorReport](),
		reflect.TypeFor[SessionSummary](),
		reflect.TypeFor[AuthCheckReport](),
		reflect.TypeFor[PlanReport](),
		reflect.TypeFor[ProbeReport](),
		reflect.TypeFor[EngineRunSummary](),
		reflect.TypeFor[FieldDiff](),
		reflect.TypeFor[CrossVerifyComparison](),
		reflect.TypeFor[RunReport](),
		reflect.TypeFor[SessionReport](),
		reflect.TypeFor[CampaignStepSummary](),
		reflect.TypeFor[CampaignReport](),
	}

	visited := make(map[reflect.Type]bool)
	var walk func(path string, typ reflect.Type)
	walk = func(path string, typ reflect.Type) {
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || visited[typ] {
			return
		}
		visited[typ] = true

		for i := range typ.NumField() {
			field := typ.Field(i)
			if !field.IsExported() {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			ft := field.Type
			fieldPath := path + "." + field.Name
			switch ft.Kind() {
			case reflect.Uint64:
				if !strings.Contains(tag, ",string") {
					t.Errorf("%s (uint64) json tag %q is missing unconditional ,string", fieldPath, tag)
				}
			case reflect.Pointer:
				elem := ft.Elem()
				if elem.Kind() == reflect.Uint64 {
					if !strings.Contains(tag, ",string") {
						t.Errorf("%s (*uint64) json tag %q is missing unconditional ,string", fieldPath, tag)
					}
				} else {
					walk(fieldPath, elem)
				}
			case reflect.Slice, reflect.Array:
				elem := ft.Elem()
				for elem.Kind() == reflect.Pointer {
					elem = elem.Elem()
				}
				if elem.Kind() == reflect.Uint64 {
					t.Errorf("%s (%s) exposes numeric uint64 slice in canonical report JSON", fieldPath, ft)
				} else {
					walk(fieldPath+"[]", elem)
				}
			case reflect.Map:
				elem := ft.Elem()
				for elem.Kind() == reflect.Pointer {
					elem = elem.Elem()
				}
				if elem.Kind() == reflect.Uint64 {
					t.Errorf("%s (%s) exposes numeric uint64 map value in canonical report JSON", fieldPath, ft)
				} else {
					walk(fieldPath+"{}", elem)
				}
			case reflect.Struct:
				walk(fieldPath, ft)
			}
		}
	}

	for _, typ := range reportTypes {
		walk(typ.Name(), typ)
	}
}

func TestLargeUint64RoundTripAndProofRank(t *testing.T) {
	t.Parallel()

	const bigN uint64 = 2_500_000_000_000_000_000
	in := RunReport{
		SchemaVersion:    SchemaVersion,
		Command:          "cross-verify",
		Mode:             "cross-verify",
		N:                bigN,
		Bitlen:           1_735_604_784_076_543_254,
		Limbs:            27_118_824_751_195_989,
		ResultBytes:      216_950_598_009_567_936,
		ProofStatus:      ProofRemoteDualEngine,
		MerkleChunkBytes: 16 << 20,
		RateVersion:      "2026-12-23",
		ElapsedMS:        12345,
		OK:               true,
	}
	raw, err := MarshalCanonicalJSON(in)
	if err != nil {
		t.Fatalf("MarshalCanonicalJSON failed: %v", err)
	}
	for _, wantFrag := range []string{
		`"schema_version": "fibcolab-v1"`,
		`"rate_version": "2026-12-23"`,
		`"n": "2500000000000000000"`,
	} {
		if !strings.Contains(string(raw), wantFrag) {
			t.Fatalf("expected %s in JSON, got:\n%s", wantFrag, string(raw))
		}
	}

	var out RunReport
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if out.N != bigN || out.Bitlen != in.Bitlen || out.Limbs != in.Limbs || out.ResultBytes != in.ResultBytes || out.SchemaVersion != SchemaVersion || out.RateVersion != "2026-12-23" {
		t.Errorf("round-trip mismatch: got %+v", out)
	}

	if ProofRank(ProofLocalFIBCVerified) <= ProofRank(ProofRemoteDualEngine) ||
		ProofRank(ProofRemoteDualEngine) <= ProofRank(ProofRemoteCertConsistent) ||
		ProofRank(ProofRemoteCertConsistent) <= ProofRank(ProofNone) {
		t.Error("unexpected ProofRank ordering")
	}
}

func TestSchemaVersionRateVersionAndNonFiniteFloats(t *testing.T) {
	t.Parallel()

	verRaw, err := MarshalCanonicalJSON(VersionReport{
		SchemaVersion: SchemaVersion,
		Version:       "1.0.0",
		Commit:        "abc1234",
		GoVersion:     "go1.26.1",
		RateVersion:   "2026-12-23",
		OK:            true,
	})
	if err != nil || !strings.Contains(string(verRaw), `"schema_version": "fibcolab-v1"`) || !strings.Contains(string(verRaw), `"version": "1.0.0"`) {
		t.Fatalf("VersionReport marshal unexpected: err=%v raw=%s", err, string(verRaw))
	}

	errRaw, err := MarshalCanonicalJSON(ErrorReport{
		SchemaVersion: SchemaVersion,
		OK:            false,
		ErrorCode:     "ERR_USAGE",
		ExitCode:      2,
		Error:         "bad flag",
	})
	if err != nil || !strings.Contains(string(errRaw), `"schema_version": "fibcolab-v1"`) {
		t.Fatalf("ErrorReport marshal unexpected: err=%v raw=%s", err, string(errRaw))
	}

	sessRaw, err := MarshalCanonicalJSON(SessionReport{
		SchemaVersion:  SchemaVersion,
		Action:         "up",
		Session:        "fc-1",
		GPUTier:        "L4",
		RateVersion:    "2026-12-23",
		BurnRateCUHour: 3.09,
		EstimatedMaxCU: 0.8111,
		TTLSec:         900,
		ExpiresAt:      "2026-12-31T19:00:00Z",
		OK:             true,
	})
	if err != nil {
		t.Fatalf("SessionReport marshal failed: %v", err)
	}
	for _, wantFrag := range []string{
		`"schema_version": "fibcolab-v1"`,
		`"rate_version": "2026-12-23"`,
		`"burn_rate_cu_hour": 3.09`,
		`"estimated_max_cu": 0.8111`,
		`"ttl_sec": "900"`,
		`"expires_at": "2026-12-31T19:00:00Z"`,
	} {
		if !strings.Contains(string(sessRaw), wantFrag) {
			t.Errorf("SessionReport JSON missing %s:\n%s", wantFrag, string(sessRaw))
		}
	}

	// Non-finite floats (NaN, +Inf, -Inf) must fail closed with ErrNonFiniteFloat.
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := MarshalCanonicalJSON(PlanReport{EstimatedMaxCU: bad}); !errors.Is(err, ErrNonFiniteFloat) {
			t.Errorf("MarshalCanonicalJSON(%v) err = %v, want ErrNonFiniteFloat", bad, err)
		}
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

	// P1-5: empty BoundarySHA256 or empty MerkleRootSHA256 (when MerkleChunkBytes > 0) MUST fail closed.
	emptyBoundaryCPU := *base
	emptyBoundaryCPU.BoundarySHA256 = ""
	emptyBoundaryGPU := gpu
	emptyBoundaryGPU.BoundarySHA256 = ""
	ebCmp := CompareEngineSummaries(&emptyBoundaryCPU, &emptyBoundaryGPU, false)
	if ebCmp.Match || ebCmp.BoundarySHA256Match {
		t.Errorf("empty BoundarySHA256 on both engines must not match: %+v", ebCmp)
	}

	emptyMerkleCPU := *base
	emptyMerkleCPU.MerkleRootSHA256 = ""
	emptyMerkleGPU := gpu
	emptyMerkleGPU.MerkleRootSHA256 = ""
	emCmp := CompareEngineSummaries(&emptyMerkleCPU, &emptyMerkleGPU, false)
	if emCmp.Match || emCmp.MerkleRootMatch {
		t.Errorf("empty MerkleRootSHA256 with MerkleChunkBytes>0 must not match: %+v", emCmp)
	}

	// When Merkle is disabled (MerkleChunkBytes == 0), empty MerkleRootSHA256 matches cleanly.
	noMerkleCPU := emptyMerkleCPU
	noMerkleCPU.MerkleChunkBytes = 0
	noMerkleGPU := emptyMerkleGPU
	noMerkleGPU.MerkleChunkBytes = 0
	if nmCmp := CompareEngineSummaries(&noMerkleCPU, &noMerkleGPU, false); !nmCmp.Match || !nmCmp.MerkleRootMatch {
		t.Errorf("Merkle disabled (chunk=0) should match empty root: %+v", nmCmp)
	}

	// P1-5: SciPrecision-only mismatch reports dedicated sci_precision diff (not identical sci strings).
	precGPU := gpu
	precGPU.SciPrecision = 7
	precCmp := CompareEngineSummaries(base, &precGPU, false)
	if precCmp.Match || precCmp.SciMatch || len(precCmp.Diffs) != 1 || precCmp.Diffs[0].Field != "sci_precision" {
		t.Errorf("SciPrecision-only mismatch unexpected: %+v", precCmp)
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
	if _, err := ParseNativeTitanCertificate([]byte("   \n\t  ")); err == nil {
		t.Error("expected whitespace-only cert error")
	}
	if _, err := ParseNativeTitanCertificate([]byte("{bad")); err == nil {
		t.Error("expected malformed cert error")
	}
	oversized := make([]byte, MaxCertBytes+1)
	for i := range oversized {
		oversized[i] = ' '
	}
	if _, err := ParseNativeTitanCertificate(oversized); !errors.Is(err, ErrCertTooLarge) {
		t.Errorf("oversized cert err = %v, want ErrCertTooLarge", err)
	}
}

func TestWriteJSONAtomic(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dst := filepath.Join(dir, "nested", "report.json")
	if err := WriteJSONAtomic(dst, PlanReport{SchemaVersion: SchemaVersion, N: 1000, Feasible: true}); err != nil {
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
	if wErr := WriteJSONAtomic(dst, PlanReport{N: 2000, Feasible: false}); wErr != nil {
		t.Fatalf("WriteJSONAtomic overwrite failed: %v", wErr)
	}
	if wErr := WriteBytesAtomic("", []byte("x"), 0o600); wErr == nil {
		t.Error("expected empty path error")
	}
	if wErr := WriteBytesAtomic(dir, []byte("x"), 0o600); wErr == nil {
		t.Error("expected rename-over-directory error")
	}
	if wErr := WriteJSONAtomic(dst, make(chan int)); wErr == nil {
		t.Error("expected marshal error for unserializable value")
	}
	// Parent path component blocked by an existing regular file must fail in MkdirAll.
	if wErr := WriteBytesAtomic(filepath.Join(dst, "child.json"), []byte("x"), 0o600); wErr == nil {
		t.Error("expected MkdirAll error when parent is an existing file")
	}
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatalf("readdir %s: %v", filepath.Dir(dst), err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("unexpected residual temp file %q after WriteJSONAtomic", e.Name())
		}
	}
}

type stubAtomicTempFile struct {
	chmodErr error
	writeErr error
	syncErr  error
	closeErr error
	closed   bool
}

func (s *stubAtomicTempFile) Chmod(os.FileMode) error { return s.chmodErr }
func (s *stubAtomicTempFile) Write(b []byte) (int, error) {
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	return len(b), nil
}
func (s *stubAtomicTempFile) Sync() error { return s.syncErr }
func (s *stubAtomicTempFile) Close() error {
	s.closed = true
	return s.closeErr
}

func TestWriteAndCloseTempErrorPaths(t *testing.T) {
	t.Parallel()

	errBoom := errors.New("boom")

	// P1-6 negative witness: Chmod error MUST fail closed and close the temp file.
	stChmod := &stubAtomicTempFile{chmodErr: errBoom}
	if err := writeAndCloseTemp(stChmod, []byte("ok"), 0o600); !errors.Is(err, errBoom) || !stChmod.closed {
		t.Errorf("chmod error path: err=%v closed=%t", err, stChmod.closed)
	}

	stWrite := &stubAtomicTempFile{writeErr: errBoom}
	if err := writeAndCloseTemp(stWrite, []byte("ok"), 0o600); !errors.Is(err, errBoom) || !stWrite.closed {
		t.Errorf("write error path: err=%v closed=%t", err, stWrite.closed)
	}

	stSync := &stubAtomicTempFile{syncErr: errBoom}
	if err := writeAndCloseTemp(stSync, []byte("ok"), 0o600); !errors.Is(err, errBoom) || !stSync.closed {
		t.Errorf("sync error path: err=%v closed=%t", err, stSync.closed)
	}

	stClose := &stubAtomicTempFile{closeErr: errBoom}
	if err := writeAndCloseTemp(stClose, []byte("ok"), 0o600); !errors.Is(err, errBoom) || !stClose.closed {
		t.Errorf("close error path: err=%v closed=%t", err, stClose.closed)
	}

	stOK := &stubAtomicTempFile{}
	if err := writeAndCloseTemp(stOK, []byte("ok"), 0); err != nil || !stOK.closed {
		t.Errorf("perm=0 success path: err=%v closed=%t", err, stOK.closed)
	}
}

func TestSSHAndCampaignReportRoundTripAndColabBackwardsCompat(t *testing.T) {
	t.Parallel()

	// 1. Legacy Colab JSON without SSH/USD/schema_version fields must unmarshal cleanly and omit omitempty keys on marshal.
	legacyPlanJSON := `{"n":"10000000000","bitlen":"6942419136","limbs":"108475299","result_bytes":"867802416","mode":"cross-verify","gpu_profile":"L4","gpu_tier":"L4","regime":"R2","strategy":"cuda","leaf_limbs":"108475299","leaf_ntt_len":"0","peak_ram_bytes":"2000000000","cpu_peak_ram_bytes":"13000000000","peak_disk_bytes":"0","estimated_run_sec":"12","derived_timeout_sec":"180","burn_rate_cu_hour":3.09,"burn_rate_measured":true,"estimated_max_cu":0.1931,"feasible":true}`
	var legacyPlan PlanReport
	if err := json.Unmarshal([]byte(legacyPlanJSON), &legacyPlan); err != nil {
		t.Fatalf("legacy PlanReport unmarshal failed: %v", err)
	}
	if legacyPlan.N != 10_000_000_000 || legacyPlan.Provider != "" || legacyPlan.HourlyRateUSD != 0 {
		t.Fatalf("unexpected legacy PlanReport decode: %+v", legacyPlan)
	}
	reEncoded, err := MarshalCanonicalJSON(legacyPlan)
	if err != nil {
		t.Fatalf("re-encode legacy PlanReport failed: %v", err)
	}
	for _, omittedKey := range []string{"schema_version", "rate_version", "provider", "hourly_rate_usd", "estimated_max_usd", "io_backend_mode", "remote_arch", "teardown_notice"} {
		if strings.Contains(string(reEncoded), `"`+omittedKey+`"`) {
			t.Errorf("legacy PlanReport unexpectedly emitted omitempty key %q:\n%s", omittedKey, string(reEncoded))
		}
	}

	// 2. SSH-extended ProbeReport, RunReport, SessionReport and CampaignReport round-trip with string uint64.
	const n4390B uint64 = 4_390_000_000_000
	probeIn := ProbeReport{
		SchemaVersion:   SchemaVersion,
		Session:         "ssh-nvme-1",
		Provider:        "ssh",
		GPUTier:         "none",
		Transport:       "ssh",
		RemoteArch:      "aarch64",
		WorkDir:         "/var/tmp/fibcolab",
		WorkFSType:      "ext4",
		WorkFreeBytes:   2_199_023_255_552,
		IOBackendMode:   "pread_pool_direct",
		HourlyRateUSD:   1.75,
		EstimatedMaxUSD: 0.45,
		TeardownNotice:  DefaultSSHTeardownNotice,
		ElapsedMS:       912,
		OK:              true,
	}
	probeRaw, err := MarshalCanonicalJSON(probeIn)
	if err != nil {
		t.Fatalf("MarshalCanonicalJSON(ProbeReport) failed: %v", err)
	}
	if !strings.Contains(string(probeRaw), `"work_free_bytes": "2199023255552"`) {
		t.Fatalf("expected string-encoded work_free_bytes, got:\n%s", string(probeRaw))
	}
	var probeOut ProbeReport
	if uErr := json.Unmarshal(probeRaw, &probeOut); uErr != nil {
		t.Fatalf("Unmarshal(ProbeReport) failed: %v", uErr)
	}
	if probeOut.WorkFreeBytes != probeIn.WorkFreeBytes || probeOut.IOBackendMode != "pread_pool_direct" || probeOut.RemoteArch != "aarch64" || probeOut.SchemaVersion != SchemaVersion {
		t.Errorf("ProbeReport round-trip mismatch: got %+v", probeOut)
	}

	campIn := CampaignReport{
		ReportSchemaVersion: SchemaVersion,
		SchemaVersion:       "fibtitan-campaign-v1",
		Provider:            "ssh",
		Profile:             "B",
		DryRun:              false,
		Session:             "ssh-nvme-1",
		Endpoint:            "gpu.example.internal:22",
		Transport:           "ssh",
		HourlyRateUSD:       2.50,
		EstimatedMaxUSD:     12.53125,
		IOBackendMode:       "io_uring_direct",
		RemoteArch:          "x86_64",
		ProjectedTBWGiB:     1850.5,
		MeasuredTBWGiB:      1790.2,
		OverallStatus:       "PASS",
		Steps: []CampaignStepSummary{
			{
				N:               n4390B,
				Regime:          "R3",
				Compact:         "off",
				Bitlen:          3_047_722_000_838,
				ToomChain:       []int{3, 3},
				IOBackendMode:   "io_uring_direct",
				Status:          "PASS",
				ElapsedMS:       3_600_000,
				PeakRAMBytes:    48_000_000_000,
				PeakDiskBytes:   828_000_000_000,
				TotalReadBytes:  900_000_000_000,
				TotalWriteBytes: 910_000_000_000,
				SustainedIOGBs:  5.2,
				ResidualBytes:   0,
				CertSHA256:      strings.Repeat("a", 64),
				CertPath:        "out/fib_4390B.cert.json",
				Verified:        true,
				BinE2EVerified:  true,
				Ed25519Verified: true,
				Feasible:        true,
			},
		},
		CampaignPayload: json.RawMessage(`{"schema_version":"fibtitan-campaign-v1","overall_status":"PASS"}`),
		CertPaths:       []string{"out/fib_4390B.cert.json"},
		ElapsedMS:       3_605_432,
		RemotePurged:    true,
		SessionStopped:  true,
		TeardownNotice:  DefaultSSHTeardownNotice,
		OK:              true,
	}

	dir := t.TempDir()
	campPath := filepath.Join(dir, "campaign_report.json")
	if wErr := WriteJSONAtomic(campPath, campIn); wErr != nil {
		t.Fatalf("WriteJSONAtomic(CampaignReport) failed: %v", wErr)
	}
	campBytes, err := os.ReadFile(campPath)
	if err != nil {
		t.Fatalf("read CampaignReport: %v", err)
	}
	for _, wantFrag := range []string{
		`"report_schema_version": "fibcolab-v1"`,
		`"schema_version": "fibtitan-campaign-v1"`,
		`"n": "4390000000000"`,
		`"elapsed_ms": "3605432"`,
		`"peak_disk_bytes": "828000000000"`,
		`"residual_bytes": "0"`,
		`"bin_e2e_verified": true`,
		`"provider": "ssh"`,
		`"teardown_notice":`,
	} {
		if !strings.Contains(string(campBytes), wantFrag) {
			t.Errorf("CampaignReport JSON missing %s:\n%s", wantFrag, string(campBytes))
		}
	}
	var campOut CampaignReport
	if uErr := json.Unmarshal(campBytes, &campOut); uErr != nil {
		t.Fatalf("Unmarshal(CampaignReport) failed: %v", uErr)
	}
	if !campOut.OK || campOut.ReportSchemaVersion != SchemaVersion || campOut.ElapsedMS != campIn.ElapsedMS || len(campOut.Steps) != 1 || campOut.Steps[0].N != n4390B || !campOut.Steps[0].BinE2EVerified || len(campOut.Steps[0].ToomChain) != 2 || !campOut.RemotePurged {
		t.Errorf("CampaignReport round-trip mismatch: got %+v", campOut)
	}

	sessIn := SessionReport{
		SchemaVersion:   SchemaVersion,
		Action:          "stop",
		Provider:        "ssh",
		Session:         "ssh-nvme-1",
		HourlyRateUSD:   2.50,
		EstimatedMaxUSD: 1.25,
		IOBackendMode:   "io_uring_direct",
		RemoteArch:      "x86_64",
		TeardownNotice:  DefaultSSHTeardownNotice,
		OK:              true,
	}
	sessRaw, err := MarshalCanonicalJSON(sessIn)
	if err != nil {
		t.Fatalf("MarshalCanonicalJSON(SessionReport) failed: %v", err)
	}
	var sessOut SessionReport
	if err := json.Unmarshal(sessRaw, &sessOut); err != nil {
		t.Fatalf("Unmarshal(SessionReport) failed: %v", err)
	}
	if sessOut.Provider != "ssh" || sessOut.TeardownNotice != DefaultSSHTeardownNotice || sessOut.SchemaVersion != SchemaVersion {
		t.Errorf("SessionReport round-trip mismatch: got %+v", sessOut)
	}
}

func TestCompareEngineSummariesLucasAndPair(t *testing.T) {
	t.Parallel()

	idTrue := true
	idFalse := false

	// 1. Lucas-only match (Fibonacci fields omitted as required by TitanCert v1.2).
	cpuLucas := &EngineRunSummary{
		Engine:                "fibcalc",
		Sequence:              "lucas",
		SciPrecision:          34,
		LucasBitlen:           694_242,
		LucasLimbs:            10_848,
		LucasSci:              "4.367671525438397843699807144963512e+208987",
		LUCCSHA256:            strings.Repeat("1", 64),
		LucasBoundarySHA256:   strings.Repeat("2", 64),
		MerkleChunkBytes:      16 << 20,
		LucasMerkleRootSHA256: strings.Repeat("3", 64),
		LucasIdentityOK:       &idTrue,
	}
	gpuLucas := *cpuLucas
	gpuLucas.Engine = "cuda"

	matchLuc := CompareEngineSummaries(cpuLucas, &gpuLucas, true)
	if !matchLuc.Match || !matchLuc.LUCCSHA256Match || !matchLuc.LucasSciMatch || !matchLuc.LucasBoundarySHA256Match || !matchLuc.LucasMerkleRootMatch || !matchLuc.LucasIdentityMatch {
		t.Fatalf("expected full lucas match, got %+v", matchLuc)
	}

	// P1-4: Lucas-only comparison JSON omits the 4 Fibonacci match booleans.
	lucJSON, err := MarshalCanonicalJSON(matchLuc)
	if err != nil {
		t.Fatalf("marshal lucas comparison failed: %v", err)
	}
	for _, fibKey := range []string{"sci_match", "fibc_sha256_match", "boundary_sha256_match", "merkle_root_match"} {
		if strings.Contains(string(lucJSON), `"`+fibKey+`"`) {
			t.Errorf("lucas-only comparison unexpectedly emitted %q:\n%s", fibKey, string(lucJSON))
		}
	}

	// P1-5: empty LucasMerkleRootSHA256 with MerkleChunkBytes>0 fails closed; chunk=0 allows empty.
	emptyLucMerkleCPU := *cpuLucas
	emptyLucMerkleCPU.LucasMerkleRootSHA256 = ""
	emptyLucMerkleGPU := gpuLucas
	emptyLucMerkleGPU.LucasMerkleRootSHA256 = ""
	if cmp := CompareEngineSummaries(&emptyLucMerkleCPU, &emptyLucMerkleGPU, false); cmp.Match || cmp.LucasMerkleRootMatch {
		t.Errorf("empty LucasMerkleRootSHA256 with chunk>0 must fail closed: %+v", cmp)
	}
	emptyLucMerkleCPU.MerkleChunkBytes = 0
	emptyLucMerkleGPU.MerkleChunkBytes = 0
	if cmp := CompareEngineSummaries(&emptyLucMerkleCPU, &emptyLucMerkleGPU, false); !cmp.Match || !cmp.LucasMerkleRootMatch {
		t.Errorf("empty LucasMerkleRootSHA256 with chunk=0 should match: %+v", cmp)
	}

	// 2. Pair match (both Fibonacci and Lucas fields verified).
	cpuPair := *cpuLucas
	cpuPair.Sequence = "pair"
	cpuPair.Bitlen = 694_241
	cpuPair.Limbs = 10_848
	cpuPair.Sci = "1.953282128707757731632014947596256e+208987"
	cpuPair.FIBCSHA256 = strings.Repeat("a", 64)
	cpuPair.BoundarySHA256 = strings.Repeat("b", 64)
	cpuPair.MerkleRootSHA256 = strings.Repeat("c", 64)
	gpuPair := cpuPair
	gpuPair.Engine = "cuda"

	matchPair := CompareEngineSummaries(&cpuPair, &gpuPair, true)
	if !matchPair.Match || !matchPair.FIBCSHA256Match || !matchPair.LUCCSHA256Match || !matchPair.LucasIdentityMatch {
		t.Fatalf("expected full pair match, got %+v", matchPair)
	}

	// 3. PROTO-04: fib vs lucas sequence mismatch rejected immediately.
	fibOnly := &EngineRunSummary{Engine: "fibcalc", Sequence: "fib", FIBCSHA256: strings.Repeat("a", 64)}
	seqMis := CompareEngineSummaries(fibOnly, &gpuLucas, false)
	if seqMis.Match || len(seqMis.Diffs) != 1 || seqMis.Diffs[0].Field != "sequence" {
		t.Fatalf("expected sequence mismatch, got %+v", seqMis)
	}

	// 4. PROTO-04: every Lucas divergence (including lucas_identity_ok=false) is flagged.
	badLucas := gpuLucas
	badLucas.LucasBitlen++
	badLucas.LucasLimbs++
	badLucas.LucasSci = "1e+0"
	badLucas.LUCCSHA256 = strings.Repeat("9", 64)
	badLucas.LucasBoundarySHA256 = strings.Repeat("8", 64)
	badLucas.LucasMerkleRootSHA256 = strings.Repeat("7", 64)
	badLucas.LucasIdentityOK = &idFalse
	misLuc := CompareEngineSummaries(cpuLucas, &badLucas, false)
	if misLuc.Match || len(misLuc.Diffs) != 7 {
		t.Fatalf("expected 7 lucas diffs, got %+v", misLuc)
	}

	// 5. ParseNativeTitanCertificate + canonical JSON round-trip for v1.2 Lucas/Pair.
	certJSON := []byte(`{"cert_version":"titancert-v1.2","sequence":"lucas","n":10,"lucas_bitlen":7,"lucas_limbs":1,"lucc_sha256":"` + strings.Repeat("1", 64) + `","lucas_sci":"1.230000e+2","sci_precision":7,"lucas_identity_ok":true}`)
	cert, err := ParseNativeTitanCertificate(certJSON)
	if err != nil || cert.Sequence != "lucas" || cert.LucasBitlen != 7 || cert.LucasIdentityOK == nil || !*cert.LucasIdentityOK {
		t.Fatalf("ParseNativeTitanCertificate(v1.2) = (%+v, %v)", cert, err)
	}

	rawRun, err := MarshalCanonicalJSON(RunReport{
		Command: "cross-verify", Mode: "cross-verify", Sequence: "lucas",
		N: 10, LucasBitlen: 7, LucasLimbs: 1, LUCCSHA256: strings.Repeat("1", 64), LucasIdentityOK: &idTrue, OK: true,
	})
	if err != nil || !strings.Contains(string(rawRun), `"lucas_bitlen": "7"`) || !strings.Contains(string(rawRun), `"sequence": "lucas"`) {
		t.Fatalf("RunReport v1.2 JSON unexpected: err=%v json=%s", err, string(rawRun))
	}
}

func FuzzParseNativeTitanCertificate(f *testing.F) {
	f.Add([]byte(`{"cert_version":"titancert-v1.1","n":1000000,"bitlen":694241,"limbs":10848,"fibc_sha256":"aaaa","sci":"1.953282e+208987","sci_precision":7}`))
	f.Add([]byte(`{"cert_version":"titancert-v1.2","sequence":"lucas","n":10,"lucas_bitlen":7,"lucas_limbs":1,"lucas_identity_ok":true}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`   `))
	f.Add([]byte(`{"bad`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		cert, err := ParseNativeTitanCertificate(raw)
		if len(raw) > MaxCertBytes {
			if !errors.Is(err, ErrCertTooLarge) || cert != nil {
				t.Fatalf("oversized input (%d bytes) did not fail with ErrCertTooLarge: cert=%+v err=%v", len(raw), cert, err)
			}
			return
		}
		if err != nil {
			if cert != nil {
				t.Fatalf("error %v returned non-nil cert %+v", err, cert)
			}
			return
		}
		if cert == nil {
			t.Fatal("nil error returned nil cert")
		}
		reEncoded, mErr := MarshalCanonicalJSON(cert)
		if mErr != nil {
			t.Fatalf("MarshalCanonicalJSON(parsed cert) failed: %v", mErr)
		}
		cert2, pErr := ParseNativeTitanCertificate(reEncoded)
		if pErr != nil {
			if len(reEncoded) <= MaxCertBytes {
				t.Fatalf("round-trip ParseNativeTitanCertificate failed: %v", pErr)
			}
			return
		}
		if cert2.N != cert.N || cert2.CertVersion != cert.CertVersion || cert2.CertSHA256 != cert.CertSHA256 {
			t.Fatalf("round-trip mismatch: %+v != %+v", cert2, cert)
		}
	})
}
