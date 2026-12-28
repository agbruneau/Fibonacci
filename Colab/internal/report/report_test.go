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
		reflect.TypeFor[CampaignStepSummary](),
		reflect.TypeFor[CampaignReport](),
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

func TestSSHAndCampaignReportRoundTripAndColabBackwardsCompat(t *testing.T) {
	t.Parallel()

	// 1. Legacy Colab JSON without SSH/USD fields must unmarshal cleanly and omit SSH keys on marshal.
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
	for _, omittedKey := range []string{"provider", "hourly_rate_usd", "estimated_max_usd", "io_backend_mode", "remote_arch", "teardown_notice"} {
		if strings.Contains(string(reEncoded), `"`+omittedKey+`"`) {
			t.Errorf("legacy PlanReport unexpectedly emitted omitempty key %q:\n%s", omittedKey, string(reEncoded))
		}
	}

	// 2. SSH-extended ProbeReport, RunReport, SessionReport and CampaignReport round-trip with string uint64.
	const n4390B uint64 = 4_390_000_000_000
	probeIn := ProbeReport{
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
	if probeOut.WorkFreeBytes != probeIn.WorkFreeBytes || probeOut.IOBackendMode != "pread_pool_direct" || probeOut.RemoteArch != "aarch64" {
		t.Errorf("ProbeReport round-trip mismatch: got %+v", probeOut)
	}

	campIn := CampaignReport{
		SchemaVersion:   "fibtitan-campaign-v1",
		Provider:        "ssh",
		Profile:         "B",
		DryRun:          false,
		Session:         "ssh-nvme-1",
		Endpoint:        "gpu.example.internal:22",
		Transport:       "ssh",
		HourlyRateUSD:   2.50,
		EstimatedMaxUSD: 12.53125,
		IOBackendMode:   "io_uring_direct",
		RemoteArch:      "x86_64",
		ProjectedTBWGiB: 1850.5,
		MeasuredTBWGiB:  1790.2,
		OverallStatus:   "PASS",
		Steps: []CampaignStepSummary{
			{
				N:               n4390B,
				Regime:          "R3",
				Compact:         "off",
				Bitlen:          3_047_722_000_838,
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
		`"n": "4390000000000"`,
		`"elapsed_ms": "3605432"`,
		`"peak_disk_bytes": "828000000000"`,
		`"residual_bytes": "0"`,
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
	if !campOut.OK || campOut.ElapsedMS != campIn.ElapsedMS || len(campOut.Steps) != 1 || campOut.Steps[0].N != n4390B || !campOut.RemotePurged {
		t.Errorf("CampaignReport round-trip mismatch: got %+v", campOut)
	}

	sessIn := SessionReport{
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
	if sessOut.Provider != "ssh" || sessOut.TeardownNotice != DefaultSSHTeardownNotice {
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
