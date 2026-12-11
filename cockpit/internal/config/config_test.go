package config_test

import (
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/web"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestDefaultConfigZeroCUAndQuotas(t *testing.T) {
	cfg := config.DefaultConfig()
	if cfg.ColabEnabled {
		t.Fatalf("expected ColabEnabled=false by default (0 CU), got true")
	}
	if cfg.WarnCU != 25 {
		t.Fatalf("expected WarnCU=25, got %v", cfg.WarnCU)
	}
	if cfg.SoftBlockCU != 30 {
		t.Fatalf("expected SoftBlockCU=30, got %v", cfg.SoftBlockCU)
	}
	if cfg.DiskQuotaBytes != 5<<30 {
		t.Fatalf("expected DiskQuotaBytes=%d (5 GiB), got %d", int64(5)<<30, cfg.DiskQuotaBytes)
	}
	if cfg.CPUPool != 2 {
		t.Fatalf("expected CPUPool=2, got %d", cfg.CPUPool)
	}
	if cfg.Theme != config.ThemeDark {
		t.Fatalf("expected Theme=%q, got %q", config.ThemeDark, cfg.Theme)
	}
	if cfg.DefaultTimeoutSec != config.DefaultTimeoutSec {
		t.Fatalf("expected DefaultTimeoutSec=%d, got %d", config.DefaultTimeoutSec, cfg.DefaultTimeoutSec)
	}
	if err := config.Validate(cfg); err != nil {
		t.Fatalf("DefaultConfig must be valid, got error: %v", err)
	}

	opts := config.DefaultServerOptions()
	if opts.Port != 8765 {
		t.Fatalf("expected default port=8765, got %d", opts.Port)
	}
	if opts.MaxUploadBytes != 1<<30 {
		t.Fatalf("expected MaxUploadBytes=%d (1 GiB), got %d", int64(1)<<30, opts.MaxUploadBytes)
	}
	if opts.Dev {
		t.Fatalf("expected Dev=false by default")
	}
	if opts.DevOrigin != config.DefaultDevOrigin {
		t.Fatalf("expected DevOrigin=%q, got %q", config.DefaultDevOrigin, opts.DevOrigin)
	}
	if err := config.ValidateServerOptions(opts); err != nil {
		t.Fatalf("DefaultServerOptions must be valid, got error: %v", err)
	}
}

func TestSaveAndLoadAtomicRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "nested", "config.json")

	// Missing file returns DefaultConfig without error.
	missingCfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load on missing file failed: %v", err)
	}
	if missingCfg != config.DefaultConfig() {
		t.Fatalf("Load on missing file mismatch: got %+v, want %+v", missingCfg, config.DefaultConfig())
	}

	want := config.Config{
		Theme:             config.ThemeHighContrast,
		CPUPool:           4,
		DefaultTimeoutSec: 600,
		DiskQuotaBytes:    10 << 30,
		ColabConfig: config.ColabConfig{
			ColabEnabled:  true,
			WarnCU:        20.5,
			SoftBlockCU:   28.0,
			BudgetResetAt: "2026-12-09T00:00:00Z",
		},
	}

	if err := config.Save(cfgPath, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load after Save failed: %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}

	// Overwrite atomically and confirm no temporary files remain.
	want.Theme = config.ThemeDark
	want.ColabEnabled = false
	if err := config.Save(cfgPath, want); err != nil {
		t.Fatalf("second Save failed: %v", err)
	}
	got2, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("second Load failed: %v", err)
	}
	if got2 != want {
		t.Fatalf("second round-trip mismatch:\ngot:  %+v\nwant: %+v", got2, want)
	}

	entries, err := os.ReadDir(filepath.Dir(cfgPath))
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("expected only config.json after atomic save, got %d entries", len(entries))
	}

	// Saving an invalid config must fail and not corrupt existing config.json.
	bad := want
	bad.CPUPool = 0
	if err := config.Save(cfgPath, bad); err == nil {
		t.Fatalf("expected Save to reject invalid config")
	}
	afterBad, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load after rejected Save failed: %v", err)
	}
	if afterBad != want {
		t.Fatalf("existing config.json was modified after rejected Save")
	}
}

func TestValidateConfigRejectsInvalidBounds(t *testing.T) {
	base := config.DefaultConfig()

	tests := []struct {
		name   string
		mutate func(*config.Config)
		wantOK bool
	}{
		{
			name:   "default valid",
			mutate: func(c *config.Config) {},
			wantOK: true,
		},
		{
			name: "high-contrast valid boundaries",
			mutate: func(c *config.Config) {
				c.Theme = config.ThemeHighContrast
				c.CPUPool = 16
				c.WarnCU = 0
				c.SoftBlockCU = 0
				c.DiskQuotaBytes = 64 << 20
			},
			wantOK: true,
		},
		{
			name:   "invalid theme",
			mutate: func(c *config.Config) { c.Theme = "light" },
			wantOK: false,
		},
		{
			name:   "empty theme",
			mutate: func(c *config.Config) { c.Theme = "" },
			wantOK: false,
		},
		{
			name:   "cpu_pool below min",
			mutate: func(c *config.Config) { c.CPUPool = 0 },
			wantOK: false,
		},
		{
			name:   "cpu_pool above max",
			mutate: func(c *config.Config) { c.CPUPool = 17 },
			wantOK: false,
		},
		{
			name:   "warn_cu negative",
			mutate: func(c *config.Config) { c.WarnCU = -0.1 },
			wantOK: false,
		},
		{
			name:   "warn_cu NaN",
			mutate: func(c *config.Config) { c.WarnCU = math.NaN() },
			wantOK: false,
		},
		{
			name:   "soft_block_cu below warn_cu",
			mutate: func(c *config.Config) { c.WarnCU = 25; c.SoftBlockCU = 24.9 },
			wantOK: false,
		},
		{
			name:   "soft_block_cu Inf",
			mutate: func(c *config.Config) { c.SoftBlockCU = math.Inf(1) },
			wantOK: false,
		},
		{
			name:   "disk_quota_bytes below 64 MiB",
			mutate: func(c *config.Config) { c.DiskQuotaBytes = (64 << 20) - 1 },
			wantOK: false,
		},
		{
			name:   "default_timeout_sec zero",
			mutate: func(c *config.Config) { c.DefaultTimeoutSec = 0 },
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.mutate(&cfg)
			err := config.Validate(cfg)
			if tc.wantOK && err != nil {
				t.Fatalf("expected valid config, got error: %v", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("expected validation error, got nil for %+v", cfg)
			}
		})
	}
}

func TestDTOUint64SerializedAsStrings(t *testing.T) {
	computeMS := 962.8
	verifyMS := 41.2
	maxROE := 0.0472
	cassiniOK := true

	// Prime > 2^53 - 1 from tests/fibc.DefaultPrimes (also verifies tests/fibc import resolution).
	prime0 := config.FormatUint64Decimal(fibc.DefaultPrimes[0])
	if fibc.DefaultPrimes[0] <= (uint64(1)<<53)-1 {
		t.Fatalf("expected fibc.DefaultPrimes[0] > 2^53-1, got %d", fibc.DefaultPrimes[0])
	}

	job := config.JobRecord{
		ID:        "019b0000-0000-7000-8000-000000000001",
		Kind:      config.JobKindRun,
		State:     config.JobStateSucceeded,
		CreatedAt: "2026-12-09T12:00:00Z",
		Request: config.RunRequest{
			Mode:      "single",
			N:         "222790000000",
			Targets:   []runner.TargetID{runner.FibGPUCudaNTT},
			Format:    "bin",
			Precision: 7,
		},
		Results: []config.TargetExecutionResult{
			{
				TargetID:       runner.FibGPUCudaNTT,
				Status:         "succeeded",
				ExitCode:       0,
				CommandPreview: "fibgpu run -n 222790000000 --engine cuda-ntt --json",
				ComputeMS:      &computeMS,
				VerifyMS:       &verifyMS,
				WallMS:         1429.9,
				Bitlen:         "154670000000000",
				NumLimbs:       "2416718750000",
				SHA256:         strings.Repeat("a", 64),
				Sci:            "1.413521e+2089876402",
				TotalBytes:     "867802416",
				FirstFramePreview: &config.FramePreview{
					N:      "222790000000",
					Bitlen: "154670000000000",
					SHA256: strings.Repeat("b", 64),
				},
				MaxROE: &maxROE,
				Proof: &config.ProofSummary{
					Verified:             true,
					ChallengePrimesCount: 8,
					BinetOK:              true,
					CassiniOK:            &cassiniOK,
				},
				CUDelta:       0,
				MaxSupportedN: "55000000000",
			},
		},
		Parity: &config.ParityResult{
			Evaluated: true,
			Mode:      "sha256",
			Unanimous: true,
			Value:     strings.Repeat("a", 64),
		},
		TotalCUDelta: 0,
	}

	inspect := config.FibcInspectResponse{
		CompressedZst: true,
		MultiFrame:    false,
		TotalFrames:   1,
		StreamSHA256:  strings.Repeat("c", 64),
		Page:          1,
		PageSize:      200,
		Frames: []config.FibcFrameDTO{
			{
				N:         "222790000000",
				Bitlen:    "6942419136",
				NumLimbs:  "108475299",
				ByteCount: "867802416",
				SHA256:    strings.Repeat("d", 64),
				Low64:     "0x1234",
				TopLimbs:  []string{"0xdeadbeefcafebabe", "0x1234"},
				Sci:       "1.413521e+2089876402",
				BinetOK:   true,
				BinetBounds: config.BinetBoundsDTO{
					MinBitlen: "6942419136",
					MaxBitlen: "6942419136",
				},
				Residues: []config.ResidueCheckDTO{
					{
						Prime:    "4611686018427387847",
						Actual:   "4611686018427387001",
						Expected: "4611686018427387001",
						OK:       true,
					},
					{
						Prime:    prime0,
						Actual:   "1234567890123456789",
						Expected: "1234567890123456789",
						OK:       true,
					},
				},
			},
		},
	}

	bench := config.BenchmarkCampaignResult{
		JobID:     job.ID,
		GitCommit: "abc1234",
		GitDirty:  false,
		Warmup:    1,
		Runs:      5,
		Scales: []config.BenchmarkScaleResult{
			{
				N: "222790000000",
				Entries: []config.BenchmarkEntryResult{
					{
						TargetID:     runner.FibGPUCudaNTT,
						ComputeMS:    &config.DurationStats{Min: 900, Median: 950, P95: 990, Max: 1000},
						WallMS:       config.DurationStats{Min: 1200, Median: 1300, P95: 1400, Max: 1450},
						PeakRAMBytes: "18446744073709551615",
						CUDelta:      0,
					},
				},
			},
		},
	}

	env := config.ErrorEnvelope{
		Error: config.ErrorDetail{
			Code:             config.ErrPreflightVRAM,
			Message:          "VRAM insuffisante",
			MaxSupportedN:    "55000000000",
			SuggestedActions: []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN},
		},
	}

	uint64StringKeys := map[string]bool{
		"n":               true,
		"bitlen":          true,
		"num_limbs":       true,
		"byte_count":      true,
		"total_bytes":     true,
		"peak_ram_bytes":  true,
		"max_supported_n": true,
		"min_bitlen":      true,
		"max_bitlen":      true,
		"prime":           true,
		"actual":          true,
		"expected":        true,
		"low64":           true,
	}

	assertAllUint64KeysAreStrings := func(name string, v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal %s failed: %v", name, err)
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal %s failed: %v", name, err)
		}
		seen := 0
		var walk func(node any, path string)
		walk = func(node any, path string) {
			switch typed := node.(type) {
			case map[string]any:
				for k, val := range typed {
					nextPath := path + "." + k
					if uint64StringKeys[k] {
						seen++
						s, ok := val.(string)
						if !ok {
							t.Errorf("%s%s expected string for uint64 field, got %T (%v)", name, nextPath, val, val)
						} else if k == "low64" {
							if !strings.HasPrefix(s, "0x") {
								t.Errorf("%s%s expected 0x hex prefix, got %q", name, nextPath, s)
							}
						} else if _, parseErr := strconv.ParseUint(s, 10, 64); parseErr != nil {
							t.Errorf("%s%s expected decimal uint64 string, got %q (%v)", name, nextPath, s, parseErr)
						}
					}
					if k == "top_limbs" {
						seen++
						arr, ok := val.([]any)
						if !ok {
							t.Errorf("%s%s expected []string, got %T", name, nextPath, val)
						} else {
							for i, elem := range arr {
								s, ok := elem.(string)
								if !ok || !strings.HasPrefix(s, "0x") {
									t.Errorf("%s%s[%d] expected 0x hex string, got %T (%v)", name, nextPath, i, elem, elem)
								}
							}
						}
					}
					walk(val, nextPath)
				}
			case []any:
				for i, elem := range typed {
					walk(elem, path+"["+strconv.Itoa(i)+"]")
				}
			}
		}
		walk(decoded, "")
		if seen == 0 {
			t.Fatalf("%s: expected to verify at least one uint64 field", name)
		}
	}

	assertAllUint64KeysAreStrings("JobRecord", job)
	assertAllUint64KeysAreStrings("FibcInspectResponse", inspect)
	assertAllUint64KeysAreStrings("BenchmarkCampaignResult", bench)
	assertAllUint64KeysAreStrings("ErrorEnvelope", env)

	// Confirm raw JSON preserves exact big uint64 strings without float64 precision loss.
	inspectRaw, err := json.Marshal(inspect)
	if err != nil {
		t.Fatalf("marshal inspect failed: %v", err)
	}
	for _, wantSubstr := range []string{
		`"n":"222790000000"`,
		`"prime":"4611686018427387847"`,
		`"low64":"0x1234"`,
	} {
		if !strings.Contains(string(inspectRaw), wantSubstr) {
			t.Errorf("expected inspect JSON to contain %s, got %s", wantSubstr, string(inspectRaw))
		}
	}
}

func TestErrorCodesAndTargetsAndWebStub(t *testing.T) {
	codes := config.AllErrorCodes()
	if len(codes) != 22 {
		t.Fatalf("expected exactly 22 ErrorCode constants (PRD §7.4), got %d", len(codes))
	}
	seen := make(map[config.ErrorCode]bool, len(codes))
	for _, code := range codes {
		if !strings.HasPrefix(string(code), "ERR_") {
			t.Errorf("error code %q must start with ERR_", code)
		}
		if seen[code] {
			t.Errorf("duplicate error code %q", code)
		}
		seen[code] = true
	}

	// Local targets from tests/runner must never be Colab targets.
	for _, id := range runner.AllTargets() {
		if config.IsColabTarget(id) {
			t.Errorf("local target %q must not be classified as Colab", id)
		}
		if !config.IsKnownTarget(id) {
			t.Errorf("local target %q must be recognized by IsKnownTarget", id)
		}
	}
	if config.IsColabTarget(config.TargetFibCPUGMP) {
		t.Errorf("TargetFibCPUGMP must not be classified as Colab")
	}
	for _, id := range []runner.TargetID{
		config.TargetColabFlint,
		config.TargetColabCudaNTT,
		config.TargetColabCudaCuFFT,
	} {
		if !config.IsColabTarget(id) {
			t.Errorf("Colab target %q must be classified as Colab", id)
		}
		if !config.IsKnownTarget(id) {
			t.Errorf("Colab target %q must be recognized by IsKnownTarget", id)
		}
	}
	if config.IsColabTarget(runner.TargetID("fibgpu:colab:unknown")) {
		t.Errorf("unknown colab target must be rejected by IsColabTarget")
	}

	// Verify cockpit/web DistFS serves index.html with token placeholder under both stub and embed_ui tags.
	indexBytes, err := fs.ReadFile(web.DistFS, "index.html")
	if err != nil {
		t.Fatalf("web.DistFS failed to read index.html: %v", err)
	}
	if !strings.Contains(string(indexBytes), `<meta name="cockpit-token" content="__COCKPIT_TOKEN__"`) {
		t.Fatalf("web.DistFS index.html missing cockpit-token meta tag: %s", string(indexBytes))
	}
}

func TestErrorActionIDConstantsExact16(t *testing.T) {
	if got := len(config.AllErrorCodes()); got != 22 {
		t.Fatalf("len(AllErrorCodes()) = %d, want 22", got)
	}

	wantActions := []config.ErrorActionID{
		config.ErrorActionApplyMaxSupportedN,
		config.ErrorActionSwitchCudaNTT,
		config.ErrorActionEnableAllowSlowFP64,
		config.ErrorActionBuildMissingTarget,
		config.ErrorActionEnableNoFibCPU,
		config.ErrorActionConfirmOverrideWarnings,
		config.ErrorActionOpenColabOptIn,
		config.ErrorActionOpenColabDoctor,
		config.ErrorActionColabStopAll,
		config.ErrorActionConfirmBudgetOverride,
		config.ErrorActionReduceN,
		config.ErrorActionIncreaseTimeout,
		config.ErrorActionAdjustThreads,
		config.ErrorActionAdjustMemoryLimit,
		config.ErrorActionUseColabGPU,
		config.ErrorActionUseLargerColabGPU,
	}
	if len(wantActions) != 16 {
		t.Fatalf("expected 16 canonical ErrorActionID constants, got %d", len(wantActions))
	}
	seen := make(map[config.ErrorActionID]bool, len(wantActions))
	for _, a := range wantActions {
		if a == "" {
			t.Fatalf("empty ErrorActionID constant")
		}
		if seen[a] {
			t.Fatalf("duplicate ErrorActionID %q", a)
		}
		seen[a] = true
	}
	all := config.AllErrorActionIDs()
	if len(all) != 16 {
		t.Fatalf("len(AllErrorActionIDs()) = %d, want 16", len(all))
	}
	for _, a := range all {
		if !seen[a] {
			t.Errorf("unexpected ErrorActionID in AllErrorActionIDs(): %q", a)
		}
	}

	// Verify ExtraKind constants and new DTO fields round-trip in JSON.
	extraKinds := []string{
		config.ExtraKindFibPolyBench,
		config.ExtraKindDifferentiel,
		config.ExtraKindEchelle,
		config.ExtraKindIdentities,
		config.ExtraKindFibcVerify,
	}
	for _, k := range extraKinds {
		if k == "" {
			t.Fatalf("empty ExtraKind constant")
		}
	}

	job := config.JobRecord{
		ID:          "019b0000-0000-7000-8000-000000000010",
		Kind:        config.JobKindDifferentiel,
		State:       config.JobStateFailed,
		CreatedAt:   "2026-12-11T12:00:00Z",
		ExtraKind:   config.ExtraKindDifferentiel,
		ExtraResult: json.RawMessage(`{"exit_code":3,"gaps":[]}`),
		Results: []config.TargetExecutionResult{
			{
				TargetID:         runner.FibGPUCudaNTT,
				Status:           "failed",
				SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget, config.ErrorActionUseColabGPU},
				StderrExcerpt:    "missing binary",
			},
		},
	}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatalf("marshal JobRecord with ExtraKind/ExtraResult: %v", err)
	}
	var decoded config.JobRecord
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal JobRecord: %v", err)
	}
	if decoded.ExtraKind != config.ExtraKindDifferentiel || string(decoded.ExtraResult) != `{"exit_code":3,"gaps":[]}` {
		t.Fatalf("ExtraKind/ExtraResult round-trip mismatch: %+v", decoded)
	}
	if len(decoded.Results) != 1 || len(decoded.Results[0].SuggestedActions) != 2 || decoded.Results[0].StderrExcerpt != "missing binary" {
		t.Fatalf("TargetExecutionResult round-trip mismatch: %+v", decoded.Results)
	}

	camp := config.BenchmarkCampaignResult{
		JobID:     job.ID,
		CreatedAt: "2026-12-11T12:00:00Z",
		Warmup:    1,
		Runs:      3,
	}
	campRaw, err := json.Marshal(camp)
	if err != nil {
		t.Fatalf("marshal BenchmarkCampaignResult: %v", err)
	}
	if !strings.Contains(string(campRaw), `"created_at":"2026-12-11T12:00:00Z"`) {
		t.Fatalf("BenchmarkCampaignResult missing created_at in JSON: %s", campRaw)
	}
}
