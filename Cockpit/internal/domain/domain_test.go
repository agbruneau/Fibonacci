package domain_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

func TestBuildAndTargetHelpers(t *testing.T) {
	t.Parallel()

	targets := domain.ValidBuildTargets()
	if len(targets) != 8 {
		t.Fatalf("ValidBuildTargets len = %d, want 8", len(targets))
	}
	if domain.IsValidBuildTarget("cpu-gmp") {
		t.Error("IsValidBuildTarget(cpu-gmp) should be false")
	}
	for _, bt := range targets {
		if !domain.IsValidBuildTarget(bt) {
			t.Errorf("IsValidBuildTarget(%q) = false, want true", bt)
		}
		if domain.EngineForBuildTarget(bt) == "" {
			t.Errorf("EngineForBuildTarget(%q) = empty", bt)
		}
	}
	if domain.IsValidBuildTarget("bogus") {
		t.Error("IsValidBuildTarget(bogus) should be false")
	}
	if domain.EngineForBuildTarget("bogus") != "" {
		t.Error("EngineForBuildTarget(bogus) should be empty")
	}

	targetEngines := map[string]string{
		domain.TargetCPUFibCalc:       domain.EngineCPU,
		domain.TargetGPUInproc:        domain.EngineGPU,
		domain.TargetGPUCPU:           domain.EngineGPU,
		domain.TargetGPUCUDA:          domain.EngineGPU,
		domain.TargetColabProbe:       domain.EngineColab,
		domain.TargetColabGPU:         domain.EngineColab,
		domain.TargetColabCPU:         domain.EngineColab,
		domain.TargetColabCrossVerify: domain.EngineColab,
	}
	for id, wantEng := range targetEngines {
		if !domain.IsValidTargetID(id) {
			t.Errorf("IsValidTargetID(%q) = false", id)
		}
		if got := domain.EngineForTargetID(id); got != wantEng {
			t.Errorf("EngineForTargetID(%q) = %q, want %q", id, got, wantEng)
		}
		wantColab := wantEng == domain.EngineColab
		if domain.IsColabTarget(id) != wantColab {
			t.Errorf("IsColabTarget(%q) = %v, want %v", id, !wantColab, wantColab)
		}
	}
	if domain.IsValidTargetID("unknown") || domain.EngineForTargetID("unknown") != "" || domain.IsColabTarget("unknown") {
		t.Error("unknown target should not be recognized")
	}
}

func TestParseIndexAndEstimators(t *testing.T) {
	t.Parallel()

	valid := []struct {
		raw  string
		want uint64
	}{
		{"0", 0},
		{"1", 1},
		{"93", 93},
		{"100_000", 100_000},
		{"1k", 1_000},
		{"2K", 2_000},
		{"10m", 10_000_000},
		{"50M", 50_000_000},
		{"1b", 1_000_000_000},
		{"2G", 2_000_000_000},
		{"1t", 1_000_000_000_000},
		{"2_500_000_000_000_000_000", domain.MaxSupportedIndex},
	}
	for _, tc := range valid {
		got, err := domain.ParseIndex(tc.raw)
		if err != nil {
			t.Errorf("ParseIndex(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseIndex(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	invalid := []string{
		"", "   ", "-1", "+1", "01", "00", "1_", "1__0", "1x", "10_000_000_000_000_000_000",
		"99999999999999999999999", "2500000000000000001", "3000000T", "M",
	}
	for _, raw := range invalid {
		if _, err := domain.ParseIndex(raw); err == nil {
			t.Errorf("ParseIndex(%q) expected error, got nil", raw)
		}
	}

	// Exact bitlen & limbs checks against known Fib values.
	bitCases := []struct {
		n      uint64
		bitlen uint64
		limbs  uint64
		fibc   uint64
		digits uint64
	}{
		{0, 0, 0, 24, 1},
		{1, 1, 1, 32, 1},
		{2, 1, 1, 32, 1},
		{3, 2, 1, 32, 1},
		{10, 6, 1, 32, 2},
		{93, 64, 1, 32, 20},
		{94, 65, 2, 40, 20},
		{100_000, 69424, 1085, 8704, 20899},
	}
	for _, tc := range bitCases {
		bl := domain.EstimateBitlenExact(tc.n)
		if bl != tc.bitlen {
			t.Errorf("EstimateBitlenExact(%d) = %d, want %d", tc.n, bl, tc.bitlen)
		}
		if l := domain.LimbsCount(bl); l != tc.limbs {
			t.Errorf("LimbsCount(%d) = %d, want %d", bl, l, tc.limbs)
		}
		if fb := domain.EstimateFIBCBytes(tc.n); fb != tc.fibc {
			t.Errorf("EstimateFIBCBytes(%d) = %d, want %d", tc.n, fb, tc.fibc)
		}
		if dig := domain.EstimateDecimalDigits(bl); dig != tc.digits {
			t.Errorf("EstimateDecimalDigits(%d) = %d, want %d", bl, dig, tc.digits)
		}
	}
	if ram := domain.EstimateCPURAMBytes(100_000); ram < 10<<20 {
		t.Errorf("EstimateCPURAMBytes(100000) = %d, expected >= 10MiB", ram)
	}
	// Saturating arithmetic safety at max supported index.
	if fb := domain.EstimateFIBCBytes(domain.MaxSupportedIndex); fb == 0 {
		t.Error("EstimateFIBCBytes(MaxSupportedIndex) should be positive")
	}
	if ram := domain.EstimateCPURAMBytes(domain.MaxSupportedIndex); ram == 0 {
		t.Error("EstimateCPURAMBytes(MaxSupportedIndex) should not wrap to 0")
	}
}

func TestParseListAndRange(t *testing.T) {
	t.Parallel()

	list, lErr := domain.ParseList("0, 10, 93, 1K")
	if lErr != nil || len(list) != 4 || list[3] != 1000 {
		t.Fatalf("ParseList failed: list=%v err=%v", list, lErr)
	}
	if _, e1 := domain.ParseList(""); e1 == nil {
		t.Error("expected error for empty list")
	}
	if _, e2 := domain.ParseList("1,bad"); e2 == nil {
		t.Error("expected error for invalid element in list")
	}
	if _, e3 := domain.ParseList("10, 10"); e3 == nil {
		t.Error("expected error for duplicate index in list")
	}
	if _, e4 := domain.ParseList("10,,20"); e4 == nil {
		t.Error("expected error for empty segment in list")
	}

	start, end, err := domain.ParseRange("10..15")
	if err != nil || start != 10 || end != 15 {
		t.Fatalf("ParseRange failed: %d..%d err=%v", start, end, err)
	}
	for _, bad := range []string{"10", "1..2..3", "bad..5", "5..bad", "10..5"} {
		if _, _, rErr := domain.ParseRange(bad); rErr == nil {
			t.Errorf("ParseRange(%q) expected error", bad)
		}
	}

	exp, err := domain.ExpandRange(10, 12, 64)
	if err != nil || len(exp) != 3 || exp[0] != 10 || exp[2] != 12 {
		t.Fatalf("ExpandRange failed: %v err=%v", exp, err)
	}
	if _, err := domain.ExpandRange(10, 5, 64); err == nil {
		t.Error("expected error when end < start")
	}
	if _, err := domain.ExpandRange(0, 1, 0); err == nil {
		t.Error("expected error when maxTerms <= 0")
	}
	if _, err := domain.ExpandRange(0, 64, 64); err == nil {
		t.Error("expected error when range has 65 terms > 64")
	}
}

func TestWSLPathTranslation(t *testing.T) {
	t.Parallel()

	winCases := []struct {
		in   string
		want string
	}{
		{`C:\Github\Fib\GPU`, "/mnt/c/Github/Fib/GPU"},
		{`D:/Work//Sub/`, "/mnt/d/Work/Sub"},
		{`c:\`, "/mnt/c"},
		{`C:`, "/mnt/c"},
	}
	for _, tc := range winCases {
		got, err := domain.WindowsToWSLPath(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("WindowsToWSLPath(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "relative\\path", `\\server\share\a`, "//server/share", "1:\\a", "C:rel", "C:\\bad\x00path"} {
		if _, err := domain.WindowsToWSLPath(bad); err == nil {
			t.Errorf("WindowsToWSLPath(%q) expected error", bad)
		}
	}

	wslCases := []struct {
		in   string
		want string
	}{
		{"/mnt/c/Github/Fib", `C:\Github\Fib`},
		{"/mnt/D//a/b/", `D:\a\b`},
		{"/mnt/c", `C:\`},
		{"/mnt/c/", `C:\`},
	}
	for _, tc := range wslCases {
		got, err := domain.WSLToWindowsPath(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("WSLToWindowsPath(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "/var/tmp/x", "/mnt/", "/mnt/1/a", "/mnt/cd/a", "/mnt/c/a\x00b"} {
		if _, err := domain.WSLToWindowsPath(bad); err == nil {
			t.Errorf("WSLToWindowsPath(%q) expected error", bad)
		}
	}
}

func TestUint64SliceAndNativeCertJSON(t *testing.T) {
	t.Parallel()

	bigVal := uint64(2_500_000_000_000_000_000)
	s := domain.Uint64Slice{0, 42, bigVal}
	raw, mErr := json.Marshal(s)
	if mErr != nil {
		t.Fatalf("marshal Uint64Slice: %v", mErr)
	}
	want := `["0","42","2500000000000000000"]`
	if string(raw) != want {
		t.Fatalf("Uint64Slice JSON = %s, want %s", raw, want)
	}
	var decoded domain.Uint64Slice
	if uErr := json.Unmarshal(raw, &decoded); uErr != nil {
		t.Fatalf("unmarshal Uint64Slice: %v", uErr)
	}
	if len(decoded) != 3 || decoded[2] != bigVal {
		t.Fatalf("decoded = %v", decoded)
	}

	emptyRaw, eErr := json.Marshal(domain.Uint64Slice(nil))
	if eErr != nil || string(emptyRaw) != "[]" {
		t.Fatalf("nil Uint64Slice JSON = %s, err=%v", emptyRaw, eErr)
	}
	var nullSlice domain.Uint64Slice
	if uErr := json.Unmarshal([]byte("null"), &nullSlice); uErr != nil || nullSlice != nil {
		t.Fatalf("null Uint64Slice: %v, %v", nullSlice, uErr)
	}
	if uErr := json.Unmarshal([]byte(`[123]`), &decoded); uErr == nil {
		t.Error("expected numeric array to be rejected by Uint64Slice")
	}
	if uErr := json.Unmarshal([]byte(`["not-a-num"]`), &decoded); uErr == nil {
		t.Error("expected invalid uint64 string to be rejected by Uint64Slice")
	}

	// NativeTitanCertificate -> TitanCertDTO string encoding check.
	certRaw := `{
		"cert_version":"1.1","protocol_version":4,"engine":"inproc","regime":"R1",
		"n":94,"bitlen":65,"limbs":2,"fibc_sha256":"abc","boundary_sha256":"def",
		"low_limbs":[1,2],"top_limbs":[3],"sci":"1.974027e+19","sci_precision":7,
		"parent_cassini_ok":true,"step_mod_ok":true,
		"challenge_primes":[9007199254740993],"residues":[7],
		"peak_disk_bytes":0,"ram_peak_bytes":65536,"elapsed_ms":12,"local_cu_cost":0,
		"merkle_chunk_bytes":16777216,"merkle_root_sha256":"deadbeef","cert_sha256":"cafe"
	}`
	native, err := domain.ParseNativeTitanCertificate([]byte(certRaw))
	if err != nil {
		t.Fatalf("ParseNativeTitanCertificate: %v", err)
	}
	dto := native.ToDTO()
	dtoJSON, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal TitanCertDTO: %v", err)
	}
	if !strings.Contains(string(dtoJSON), `"challenge_primes":["9007199254740993"]`) {
		t.Errorf("expected string-encoded challenge_primes in %s", dtoJSON)
	}
	if !strings.Contains(string(dtoJSON), `"n":"94"`) || !strings.Contains(string(dtoJSON), `"ram_peak_bytes":"65536"`) {
		t.Errorf("expected string-encoded uint64 fields in %s", dtoJSON)
	}
	if (*domain.NativeTitanCertificate)(nil).ToDTO() != nil {
		t.Error("nil NativeTitanCertificate.ToDTO() should return nil")
	}
	if _, err := domain.ParseNativeTitanCertificate(nil); err == nil {
		t.Error("expected error on empty cert payload")
	}
	if _, err := domain.ParseNativeTitanCertificate([]byte("{bad")); err == nil {
		t.Error("expected error on malformed cert JSON")
	}
}

func TestValidators(t *testing.T) {
	t.Parallel()

	// Loopback addresses.
	for _, okAddr := range []string{"127.0.0.1:8787", "localhost:0", "[::1]:8080"} {
		if _, _, err := domain.ValidateLoopbackAddr(okAddr); err != nil {
			t.Errorf("ValidateLoopbackAddr(%q) unexpected error: %v", okAddr, err)
		}
	}
	for _, badAddr := range []string{"0.0.0.0:8787", "192.168.1.5:8787", "example.com:80", "127.0.0.1", "127.0.0.1:70000", "127.0.0.1:-1"} {
		if _, _, err := domain.ValidateLoopbackAddr(badAddr); err == nil {
			t.Errorf("ValidateLoopbackAddr(%q) expected error", badAddr)
		}
	}

	// Artifact ID and scope.
	if err := domain.ValidateArtifactID("job_123.cert.json"); err != nil {
		t.Errorf("valid artifact id rejected: %v", err)
	}
	for _, badID := range []string{"", "../secret", "a/b", `a\b`, "a:b", ".hidden", "a..b"} {
		if err := domain.ValidateArtifactID(badID); err == nil {
			t.Errorf("ValidateArtifactID(%q) expected error", badID)
		}
	}
	for _, s := range []string{domain.ScopeCerts, domain.ScopeExports, domain.ScopeContracts} {
		if err := domain.ValidateArtifactScope(s); err != nil {
			t.Errorf("ValidateArtifactScope(%q) error: %v", s, err)
		}
	}
	if err := domain.ValidateArtifactScope("spill"); err == nil {
		t.Error("expected spill scope to be rejected")
	}

	// Memory limit.
	for _, okMem := range []string{"", "512M", "8G", "1024K", "1T", "4096"} {
		if err := domain.ValidateMemoryLimit(okMem); err != nil {
			t.Errorf("ValidateMemoryLimit(%q) unexpected error: %v", okMem, err)
		}
	}
	for _, badMem := range []string{"8GiB", "512MB", "1.5G", "0G", "-4G", "abc"} {
		if err := domain.ValidateMemoryLimit(badMem); err == nil {
			t.Errorf("ValidateMemoryLimit(%q) expected error", badMem)
		}
	}

	// Merkle chunk.
	for _, tc := range [][2]string{{"", "16M"}, {"0", "0"}, {"1M", "1M"}, {"16MiB", "16M"}, {"67108864", "64M"}} {
		got, err := domain.ValidateMerkleChunk(tc[0])
		if err != nil || got != tc[1] {
			t.Errorf("ValidateMerkleChunk(%q) = (%q, %v), want %q", tc[0], got, err, tc[1])
		}
	}
	for _, bad := range []string{"3M", "128M", "512K", "badM", "badMiB", "bad"} {
		if _, err := domain.ValidateMerkleChunk(bad); err == nil {
			t.Errorf("ValidateMerkleChunk(%q) expected error", bad)
		}
	}

	// GPU tiers, profiles, sessions, hex64.
	for _, tier := range []string{"best", "none", "T4", "L4", "G4", "A100", "H100"} {
		if got, err := domain.ValidateGPUTier(strings.ToLower(tier)); err != nil || got != tier {
			t.Errorf("ValidateGPUTier(%q) = (%q, %v)", tier, got, err)
		}
	}
	if got, err := domain.ValidateGPUTier("auto"); err != nil || got != "best" {
		t.Errorf("ValidateGPUTier(auto) = (%q, %v), want (best, nil)", got, err)
	}
	if _, err := domain.ValidateGPUTier("TPU"); err == nil {
		t.Error("expected TPU tier rejection")
	}
	if domain.TierRequiresBurnRate("L4") || domain.TierRequiresBurnRate("A100") || domain.TierRequiresBurnRate("best") {
		t.Error("L4, A100, and best should not require burn_rate")
	}
	if !domain.TierRequiresBurnRate("T4") || !domain.TierRequiresBurnRate("G4") || !domain.TierRequiresBurnRate("H100") || !domain.TierRequiresBurnRate("none") || !domain.TierRequiresBurnRate("bad") {
		t.Error("unmeasured tiers must require burn_rate")
	}
	for _, prof := range []string{"T4", "L4", "A100-40", "A100-80", "H100-80", "G4-96", "CPU"} {
		if got, err := domain.ValidateGPUProfile(strings.ToLower(prof)); err != nil || got != prof {
			t.Errorf("ValidateGPUProfile(%q) = (%q, %v)", prof, got, err)
		}
	}
	if _, err := domain.ValidateGPUProfile("V100"); err == nil {
		t.Error("expected V100 profile rejection")
	}
	if err := domain.ValidateSessionName("fc-ckp-1234-ab12"); err != nil {
		t.Errorf("valid session name rejected: %v", err)
	}
	if err := domain.ValidateSessionName("BAD_SESSION"); err == nil {
		t.Error("invalid session name accepted")
	}
	if err := domain.ValidateStopTarget("m-s-abc123.us-central1"); err != nil {
		t.Errorf("valid stop target rejected: %v", err)
	}
	if err := domain.ValidateStopTarget("../bad"); err == nil {
		t.Error("invalid stop target accepted")
	}
	if !domain.IsValidHex64(strings.Repeat("a", 64)) || domain.IsValidHex64("xyz") {
		t.Error("IsValidHex64 check failed")
	}
}

func TestValidateCreateJobAndColabSessionUp(t *testing.T) {
	t.Parallel()

	// Valid CPU + GPU multi-target job.
	req := &domain.CreateJobRequestDTO{
		N: "100000",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "fast", MemoryLimit: "4G", GCControl: "auto"},
			{TargetID: domain.TargetGPUInproc, GPUEngine: "inproc", Compact: "auto", CheckpointPolicy: "off", LeafLimbs: "64", Threads: 4, Resume: "job_prev"},
		},
	}
	if err := domain.ValidateCreateJobRequest(req); err != nil {
		t.Fatalf("valid multi-target job rejected: %v", err)
	}
	if req.MerkleChunk != domain.DefaultMerkleChunk {
		t.Errorf("MerkleChunk = %q, want %q", req.MerkleChunk, domain.DefaultMerkleChunk)
	}

	// Colab probe without N defaults to N="0", MaxCU=1.0.
	probeReq := &domain.CreateJobRequestDTO{
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetColabProbe, GPUTier: "L4", ConfirmSpendCU: true},
		},
	}
	if err := domain.ValidateCreateJobRequest(probeReq); err != nil {
		t.Fatalf("valid colab probe rejected: %v", err)
	}
	if probeReq.N != "0" || probeReq.Targets[0].MaxCU == nil || *probeReq.Targets[0].MaxCU != 1.0 {
		t.Errorf("probe defaults wrong: N=%q MaxCU=%v", probeReq.N, probeReq.Targets[0].MaxCU)
	}

	// Colab paid target validation guards.
	rate := 2.5
	negRate := -1.0
	bigCU := 51.0
	nanVal := math.NaN()

	badJobs := []*domain.CreateJobRequestDTO{
		nil,
		{N: "10"},
		{Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", List: "1,2", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "bad", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{List: "bad", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{Range: "10..5", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{Range: "0..100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc}}},
		{N: "10", MerkleChunk: "3M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", Precision: 99, Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", ChallengePrimes: 8, Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", TimeoutSec: -1, Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: "bogus"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "invalid"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "fft"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "gmp"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, MemoryLimit: "8GiB"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, GCControl: "nope"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc, Threshold: -2}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, GPUEngine: "tpu"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, Compact: "sb9"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, CheckpointPolicy: "never"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, LeafLimbs: "bad"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, Threads: 9999}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, Resume: "../bad"}}},
		// Colab rules:
		{List: "1,2", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: false}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "", ConfirmSpendCU: true}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true, MaxCU: &bigCU}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "T4", ConfirmSpendCU: true}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "T4", ConfirmSpendCU: true, BurnRate: &negRate}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true, MaxCU: &nanVal}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true, Session: "BAD_SESS"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabCPU, GPUTier: "L4", ConfirmSpendCU: true, CPUAlgo: "fft"}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabCPU, GPUTier: "L4", ConfirmSpendCU: true, CPUAlgo: "gmp"}}},
		// Duplicate targets, duplicate resolved GPU engine, and > MaxJobTargets.
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}, {TargetID: domain.TargetCPUFibCalc}}},
		{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc, GPUEngine: "inproc"}, {TargetID: domain.TargetGPUCPU, GPUEngine: "inproc"}}},
		{N: "10", Targets: make([]domain.TargetSpecDTO, domain.MaxJobTargets+1)},
	}
	for i, bad := range badJobs {
		if err := domain.ValidateCreateJobRequest(bad); err == nil {
			t.Errorf("badJobs[%d] expected validation error, got nil", i)
		}
	}

	// ValidateCPUAlgo accepts fast, matrix, all (default fast) and rejects fft/gmp.
	for _, tc := range [][2]string{{"", "fast"}, {"fast", "fast"}, {" MATRIX ", "matrix"}, {"all", "all"}} {
		got, err := domain.ValidateCPUAlgo(tc[0])
		if err != nil || got != tc[1] {
			t.Errorf("ValidateCPUAlgo(%q) = (%q, %v), want (%q, nil)", tc[0], got, err, tc[1])
		}
	}
	for _, badAlgo := range []string{"fft", "gmp", "invalid"} {
		if _, err := domain.ValidateCPUAlgo(badAlgo); err == nil {
			t.Errorf("ValidateCPUAlgo(%q) expected error, got nil", badAlgo)
		}
	}

	// Colab valid with T4 + explicit burn_rate + session + cpu_algo, and with best GPU on demand.
	okColab := &domain.CreateJobRequestDTO{
		N: "1M",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetColabCrossVerify, GPUTier: "T4", ConfirmSpendCU: true, BurnRate: &rate, Session: "fc-ckp-test-01", CPUAlgo: "fast"},
			{TargetID: domain.TargetColabGPU, GPUTier: "best", ConfirmSpendCU: true},
		},
	}
	if err := domain.ValidateCreateJobRequest(okColab); err != nil {
		t.Fatalf("valid colab job rejected: %v", err)
	}

	// ValidateVerifyRequest tests (#36 #11).
	chk0 := uint64(0)
	okVerify := &domain.VerifyRequestDTO{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "", ChallengePrimes: 16, MerkleChunk: "16M", VerifyMerkleChunk: &chk0}
	if err := domain.ValidateVerifyRequest(okVerify); err != nil || okVerify.Verifier != "fibtitan" {
		t.Fatalf("valid VerifyRequestDTO rejected: err=%v verifier=%q", err, okVerify.Verifier)
	}
	badVerifies := []*domain.VerifyRequestDTO{
		nil,
		{Scope: "bad", ID: "a.cert.json"},
		{Scope: domain.ScopeCerts, ID: "../a.cert.json"},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "bogus"},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", ChallengePrimes: -5},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", ChallengePrimes: 15},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", ChallengePrimes: 999},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", MerkleRoot: "not-hex"},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", MerkleChunk: "3M"},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "fibcalc", VerifyMerkleChunk: &chk0},
		{Scope: domain.ScopeCerts, ID: "a.cert.json", Verifier: "fibtitan", MerkleChunk: "0", VerifyMerkleChunk: &chk0},
	}
	for i, bv := range badVerifies {
		if err := domain.ValidateVerifyRequest(bv); err == nil {
			t.Errorf("badVerifies[%d] expected validation error", i)
		}
	}

	// ValidateColabSessionUpRequest tests.
	okUp := &domain.ColabSessionUpRequestDTO{GPUTier: "L4", TTLSec: 600, ConfirmSpendCU: true, Session: "fc-ckp-sess-01"}
	if err := domain.ValidateColabSessionUpRequest(okUp); err != nil || okUp.MaxCU != domain.DefaultColabMaxCU {
		t.Fatalf("valid session up rejected: err=%v max_cu=%v", err, okUp.MaxCU)
	}
	badUps := []*domain.ColabSessionUpRequestDTO{
		nil,
		{GPUTier: "L4", TTLSec: 600, ConfirmSpendCU: false},
		{GPUTier: "TPU", TTLSec: 600, ConfirmSpendCU: true},
		{GPUTier: "L4", TTLSec: 0, ConfirmSpendCU: true},
		{GPUTier: "L4", TTLSec: 3001, ConfirmSpendCU: true},
		{GPUTier: "L4", TTLSec: 600, MaxCU: 51, ConfirmSpendCU: true},
		{GPUTier: "T4", TTLSec: 600, MaxCU: 5, ConfirmSpendCU: true},
		{GPUTier: "L4", TTLSec: 600, MaxCU: 5, Session: "INVALID", ConfirmSpendCU: true},
	}
	for i, bad := range badUps {
		if err := domain.ValidateColabSessionUpRequest(bad); err == nil {
			t.Errorf("badUps[%d] expected validation error", i)
		}
	}
}

func TestJ5CheckpointsMerkleProofAndSSHValidation(t *testing.T) {
	t.Parallel()

	// 1. JSON string encoding round-trip for CheckpointListDTO and VerifyResponseDTO.MerkleProof.
	ckptList := domain.CheckpointListDTO{
		Checkpoints: []domain.CheckpointItemDTO{
			{
				ID:            "job_20261228_ckpt",
				N:             4_390_000_000_000,
				M:             2_195_000_000_000,
				Bitlen:        domain.EstimateBitlenExact(4_390_000_000_000),
				SizeBytes:     9_007_199_254_740_993,
				CreatedAt:     "2026-12-28T12:00:00Z",
				Location:      domain.CheckpointLocationWSL2,
				SignedEd25519: true,
			},
		},
	}
	ckptJSON, err := json.Marshal(ckptList)
	if err != nil {
		t.Fatalf("marshal CheckpointListDTO: %v", err)
	}
	for _, want := range []string{`"n":"4390000000000"`, `"m":"2195000000000"`, `"size_bytes":"9007199254740993"`} {
		if !strings.Contains(string(ckptJSON), want) {
			t.Errorf("CheckpointListDTO JSON missing %s: %s", want, ckptJSON)
		}
	}
	var ckptDecoded domain.CheckpointListDTO
	if uErr := json.Unmarshal(ckptJSON, &ckptDecoded); uErr != nil || len(ckptDecoded.Checkpoints) != 1 || ckptDecoded.Checkpoints[0].SizeBytes != 9_007_199_254_740_993 {
		t.Fatalf("CheckpointListDTO round-trip failed: %v %+v", uErr, ckptDecoded)
	}

	verResp := domain.VerifyResponseDTO{
		OK:       true,
		Verifier: "fibtitan",
		Status:   domain.ProofVerifiedEndToEnd,
		MerkleProof: &domain.MerkleProofDTO{
			ChunkIndex:  0,
			TotalChunks: 4,
			ChunkBytes:  16 << 20,
			LeafSHA256:  strings.Repeat("a", 64),
			RootSHA256:  strings.Repeat("b", 64),
			Siblings: []domain.MerkleSiblingDTO{
				{Hash: strings.Repeat("c", 64), Side: "right"},
				{Hash: strings.Repeat("d", 64), Side: "left"},
			},
			Verified: true,
		},
	}
	verJSON, err := json.Marshal(verResp)
	if err != nil {
		t.Fatalf("marshal VerifyResponseDTO: %v", err)
	}
	for _, want := range []string{`"chunk_index":"0"`, `"total_chunks":"4"`, `"chunk_bytes":"16777216"`, `"side":"right"`} {
		if !strings.Contains(string(verJSON), want) {
			t.Errorf("VerifyResponseDTO JSON missing %s: %s", want, verJSON)
		}
	}

	// 2. GPU resume_checkpoint_id validation (valid vs traversal).
	if vErr := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
		N:       "1M",
		Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCPU, ResumeCheckpointID: "job_2026_ok"}},
	}); vErr != nil {
		t.Errorf("valid resume_checkpoint_id rejected: %v", vErr)
	}
	if vErr := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
		N:       "1M",
		Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCPU, ResumeCheckpointID: "../escape"}},
	}); vErr == nil {
		t.Error("expected traversal resume_checkpoint_id to be rejected")
	}

	// 3. Colab confirm_spend backward compatibility.
	if vErr := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
		N:       "1M",
		Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpend: true}},
	}); vErr != nil {
		t.Errorf("colab confirm_spend=true rejected: %v", vErr)
	}

	// 4. SSH provider valid job + PROTO-04 negative witnesses.
	rateOK := 2.25
	maxUSDOK := 50.0
	zeroF := 0.0
	overUSD := 100.01
	sshOK := &domain.CreateJobRequestDTO{
		N:          "4390B",
		TimeoutSec: domain.MaxSSHTimeoutSec,
		Targets: []domain.TargetSpecDTO{
			{
				TargetID:         domain.TargetColabGPU,
				Provider:         domain.ProviderSSH,
				SSHHost:          "10.0.0.42",
				SSHPort:          2222,
				SSHUser:          "ubuntu",
				SSHKey:           "/home/ubuntu/.ssh/id_ed25519",
				SSHKnownHosts:    "/home/ubuntu/.ssh/known_hosts",
				RemoteWorkDir:    "/mnt/nvme/fibcolab/",
				HourlyRateUSD:    &rateOK,
				MaxUSD:           &maxUSDOK,
				ConfirmSpend:     true,
				GPUTier:          "A100",
				CheckpointPolicy: "auto",
			},
		},
	}
	if vErr := domain.ValidateCreateJobRequest(sshOK); vErr != nil {
		t.Fatalf("valid SSH job rejected: %v", vErr)
	}
	if sshOK.Targets[0].RemoteWorkDir != "/mnt/nvme/fibcolab" {
		t.Errorf("expected trimmed remote_work_dir, got %q", sshOK.Targets[0].RemoteWorkDir)
	}

	// SSH default port & default remote_work_dir & hostname (non-IP).
	sshDefaults := &domain.CreateJobRequestDTO{
		N: "100M",
		Targets: []domain.TargetSpecDTO{
			{
				TargetID:      domain.TargetColabProbe,
				Provider:      "SSH",
				SSHHost:       "gpu-node-01.internal",
				SSHUser:       "runner_1",
				SSHKey:        "/etc/keys/id_ed25519",
				HourlyRateUSD: &rateOK,
				ConfirmSpend:  true,
			},
		},
	}
	if vErr := domain.ValidateCreateJobRequest(sshDefaults); vErr != nil {
		t.Fatalf("valid SSH defaults rejected: %v", vErr)
	}
	if sshDefaults.Targets[0].SSHPort != domain.DefaultSSHPort || sshDefaults.Targets[0].RemoteWorkDir != domain.DefaultRemoteWorkDir {
		t.Errorf("unexpected SSH defaults: port=%d workDir=%q", sshDefaults.Targets[0].SSHPort, sshDefaults.Targets[0].RemoteWorkDir)
	}

	badSSHJobs := []*domain.CreateJobRequestDTO{
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "tpu", ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: false}}},
		{N: "1M", TimeoutSec: domain.MaxSSHTimeoutSec + 1, Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &zeroF, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, MaxUSD: &overUSD, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "-oProxyCommand=id", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1%eth0", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "bad host!", SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "Root", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHPort: 70000, SSHUser: "ubuntu", SSHKey: "/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "relative/id", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", SSHKnownHosts: "-bad", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "/tmp", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "/mnt/g/fib", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "/var/tmp/../etc", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "/", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "/var/tmp/bad;rm", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", RemoteWorkDir: "relative", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", GPUTier: "TPU", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
		{N: "1M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, Provider: "ssh", SSHHost: "10.0.0.1", SSHUser: "ubuntu", SSHKey: "/id", CheckpointPolicy: "bogus", HourlyRateUSD: &rateOK, ConfirmSpend: true}}},
	}
	for i, bad := range badSSHJobs {
		if vErr := domain.ValidateCreateJobRequest(bad); vErr == nil {
			t.Errorf("badSSHJobs[%d] expected validation error, got nil", i)
		}
	}
	if err := domain.ValidateSSHHost("host\x07name"); err == nil {
		t.Error("expected control char in ssh_host rejected")
	}
	if err := domain.ValidateSSHLocalPath("ssh_key", "/tmp/bad\nkey"); err == nil {
		t.Error("expected control char in ssh_key rejected")
	}
}

func TestJ6SequenceValidationAndTitanCertV12RoundTrip(t *testing.T) {
	t.Parallel()

	// 1. ValidateSequence cases + PROTO-04 negative witness.
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"", domain.SequenceFib},
		{"fib", domain.SequenceFib},
		{" LUCAS ", domain.SequenceLucas},
		{"Pair", domain.SequencePair},
	} {
		got, err := domain.ValidateSequence(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ValidateSequence(%q) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
	}
	if _, err := domain.ValidateSequence("tribonacci"); err == nil {
		t.Error("expected invalid sequence tribonacci to be rejected")
	}

	// CreateJobRequestDTO rejects invalid sequence and normalizes valid sequence.
	validReq := &domain.CreateJobRequestDTO{
		N:        "93",
		Sequence: "LUCAS",
		Targets:  []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}},
	}
	if err := domain.ValidateCreateJobRequest(validReq); err != nil {
		t.Fatalf("valid lucas job rejected: %v", err)
	}
	if validReq.Sequence != domain.SequenceLucas {
		t.Errorf("normalized sequence = %q, want lucas", validReq.Sequence)
	}
	if err := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
		N:        "93",
		Sequence: "invalid_seq",
		Targets:  []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}},
	}); err == nil {
		t.Error("expected CreateJobRequestDTO with invalid sequence to fail")
	}

	// 2. NativeTitanCertificate v1.2 (pair & lucas) -> TitanCertDTO decimal string encoding.
	rawV12 := `{
		"cert_version": "titancert-v1.2",
		"protocol_version": 4,
		"engine": "cuda",
		"regime": "R2",
		"sequence": "pair",
		"n": 93,
		"bitlen": 64,
		"limbs": 1,
		"fibc_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"boundary_sha256": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"low_limbs": [12200160415121876738],
		"top_limbs": [12200160415121876738],
		"sci": "1.220016e+19",
		"sci_precision": 7,
		"parent_cassini_ok": true,
		"step_mod_ok": true,
		"challenge_primes": [9223372036854775783],
		"residues": [42],
		"merkle_chunk_bytes": 16777216,
		"merkle_root_sha256": "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		"lucas_bitlen": 65,
		"lucas_limbs": 2,
		"lucc_sha256": "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
		"lucas_boundary_sha256": "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		"lucas_low_limbs": [8833643950905017980, 1],
		"lucas_top_limbs": [8833643950905017980, 1],
		"lucas_sci": "2.728039e+19",
		"lucas_residues": [99],
		"lucas_merkle_root_sha256": "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		"lucas_identity_ok": true,
		"cert_sha256": "1111111111111111111111111111111111111111111111111111111111111111"
	}`
	parsed, err := domain.ParseNativeTitanCertificate([]byte(rawV12))
	if err != nil {
		t.Fatalf("ParseNativeTitanCertificate v1.2: %v", err)
	}
	dto := parsed.ToDTO()
	encoded, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal TitanCertDTO v1.2: %v", err)
	}
	s := string(encoded)
	for _, want := range []string{
		`"cert_version":"titancert-v1.2"`,
		`"sequence":"pair"`,
		`"lucas_bitlen":"65"`,
		`"lucas_limbs":"2"`,
		`"lucas_low_limbs":["8833643950905017980","1"]`,
		`"lucas_top_limbs":["8833643950905017980","1"]`,
		`"lucas_residues":["99"]`,
		`"lucas_sci":"2.728039e+19"`,
		`"lucas_identity_ok":true`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("TitanCertDTO v1.2 JSON missing %s: %s", want, s)
		}
	}
}

func TestValidateStateFileIDAndConfinedPaths(t *testing.T) {
	t.Parallel()

	for _, okID := range []string{"leases.json", "team_1-leases.json"} {
		if err := domain.ValidateStateFileID("lease_file", okID); err != nil {
			t.Errorf("ValidateStateFileID(%q) unexpected error: %v", okID, err)
		}
	}
	for _, badID := range []string{"../evil", "/tmp/leases.json", `C:\a\b`, "-flag", ".hidden", "a..b", ""} {
		if err := domain.ValidateStateFileID("lease_file", badID); err == nil {
			t.Errorf("ValidateStateFileID(%q) expected error, got nil", badID)
		}
	}

	// ValidateCreateJobRequest and ValidateColabSessionUpRequest reject unsafe LeaseFile.
	for _, bad := range []string{"../evil", "/tmp/leases.json", `C:\a\b`, "-flag"} {
		if err := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
			N:       "10",
			Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true, LeaseFile: bad}},
		}); err == nil {
			t.Errorf("expected LeaseFile=%q to be rejected on colab target", bad)
		}
		if err := domain.ValidateColabSessionUpRequest(&domain.ColabSessionUpRequestDTO{
			GPUTier: "L4", TTLSec: 60, ConfirmSpendCU: true, LeaseFile: bad,
		}); err == nil {
			t.Errorf("expected LeaseFile=%q to be rejected on ColabSessionUp", bad)
		}
	}

	// Valid LeaseFile accepted across entrypoints.
	if err := domain.ValidateCreateJobRequest(&domain.CreateJobRequestDTO{
		N: "10",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetCPUFibCalc, CPUAlgo: "matrix"},
			{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true, LeaseFile: "leases.json"},
		},
	}); err != nil {
		t.Errorf("valid LeaseFile rejected: %v", err)
	}
	if err := domain.ValidateColabSessionUpRequest(&domain.ColabSessionUpRequestDTO{
		GPUTier: "L4", TTLSec: 60, ConfirmSpendCU: true, LeaseFile: "leases.json",
	}); err != nil {
		t.Errorf("valid ColabSessionUp LeaseFile rejected: %v", err)
	}
}

func TestEstimateCPURAMBytes(t *testing.T) {
	t.Parallel()

	const giB = uint64(1) << 30

	// Below R0MaxIndex (93) no 10 MiB baseline floor is charged.
	if got93 := domain.EstimateCPURAMBytes(93); got93 >= 10<<20 {
		t.Errorf("EstimateCPURAMBytes(93) = %d, want < 10 MiB", got93)
	}

	// F(10B) ~15.81 GiB (bit-identical to ADR-0017 D4 / ADR-0016 D2).
	const want10B uint64 = 16_973_106_240
	if got10B := domain.EstimateCPURAMBytes(10_000_000_000); got10B != want10B {
		t.Errorf("EstimateCPURAMBytes(10B) = %d, want %d", got10B, want10B)
	}

	// F(18.55B) >= 28 GiB across the 1536 MiB NTT knee.
	if got1855 := domain.EstimateCPURAMBytes(18_550_000_000); got1855 < 28*giB {
		t.Errorf("EstimateCPURAMBytes(18.55B) = %d (< 28 GiB)", got1855)
	}

	// Monotonicity across 15B..200B.
	var prev uint64
	for _, n := range []uint64{15_000_000_000, 18_550_000_000, 18_560_000_000, 20_000_000_000, 50_000_000_000, 100_000_000_000, 200_000_000_000} {
		got := domain.EstimateCPURAMBytes(n)
		if got < prev {
			t.Errorf("EstimateCPURAMBytes(%d) = %d < prev %d", n, got, prev)
		}
		prev = got
	}

	// F(50B) in [20, 32] GiB and F(100B) in [36, 40] GiB.
	if got50B := domain.EstimateCPURAMBytes(50_000_000_000); got50B < 20*giB || got50B > 32*giB {
		t.Errorf("EstimateCPURAMBytes(50B) = %d, want in [20, 32] GiB", got50B)
	}
	if got100B := domain.EstimateCPURAMBytes(100_000_000_000); got100B < 36*giB || got100B > 40*giB {
		t.Errorf("EstimateCPURAMBytes(100B) = %d, want in [36, 40] GiB", got100B)
	}
	got200BGiB := float64(domain.EstimateCPURAMBytes(200_000_000_000)) / float64(giB)
	if got200BGiB < 68.0 || got200BGiB > 70.0 {
		t.Errorf("EstimateCPURAMBytes(200B) = %.3f GiB, want ~68.91 GiB", got200BGiB)
	}
}
