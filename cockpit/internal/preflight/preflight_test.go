package preflight_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func intPtr(v int) *int { return &v }

func readyEnv(vramFreeMiB int, wslMemBytes string, includeFibCPU bool) discovery.EnvSnapshot {
	targets := make([]discovery.TargetStatus, 0, 11)
	for _, id := range runner.AllTargets() {
		ti, _ := runner.DefaultTargetInfo(id)
		state := discovery.StateReady
		if !includeFibCPU && ti.Approach == runner.ApproachFibCPU {
			state = discovery.StateMissing
		} else {
			ti.Available = true
		}
		targets = append(targets, discovery.TargetStatus{
			Info:  ti,
			State: state,
		})
	}
	return discovery.EnvSnapshot{
		HostOS:           "windows",
		HostArch:         "amd64",
		WSLReady:         true,
		WSLMemAvailBytes: wslMemBytes,
		GPU: &discovery.GPUStaticInfo{
			Name:         "NVIDIA GeForce RTX 5080 Laptop GPU",
			Driver:       "572.16",
			VRAMTotalMiB: 16303,
			VRAMFreeMiB:  vramFreeMiB,
			FP64Ratio:    64,
		},
		Targets: targets,
	}
}

func TestGrammarUint64AndListSpecCap100001(t *testing.T) {
	for _, bad := range []string{"", "-1", "1e6", " 100", "100 ", "0x10", "18446744073709551616"} {
		if _, err := preflight.ParseUint64Strict(bad); err == nil {
			t.Errorf("ParseUint64Strict(%q) expected error, got nil", bad)
		}
	}
	v, err := preflight.ParseUint64Strict("222790000000")
	if err != nil || v != 222_790_000_000 {
		t.Fatalf("ParseUint64Strict(222790000000) = (%d, %v)", v, err)
	}

	// List spec: 0..100000 has exactly 100,001 terms -> OK.
	cnt, maxN, err := preflight.ValidateListSpec("0..100000")
	if err != nil || cnt != 100_001 || maxN != 100_000 {
		t.Fatalf("ValidateListSpec(0..100000) = (%d, %d, %v), want (100001, 100000, nil)", cnt, maxN, err)
	}
	// 0..100001 has 100,002 terms -> rejected.
	if _, _, err := preflight.ValidateListSpec("0..100001"); err == nil {
		t.Fatalf("ValidateListSpec(0..100001) expected error above 100,001 terms")
	}
	// Single N list spec "100000" -> 100,001 terms -> OK; "100001" -> rejected.
	if cnt, _, err := preflight.ValidateListSpec("100000"); err != nil || cnt != 100_001 {
		t.Fatalf("ValidateListSpec(100000) = (%d, %v), want (100001, nil)", cnt, err)
	}
	if _, _, err := preflight.ValidateListSpec("100001"); err == nil {
		t.Fatalf("ValidateListSpec(100001) expected error")
	}
	// Comma list OK; reversed range rejected.
	if cnt, maxN, err := preflight.ValidateListSpec("0,1,93,94,1000"); err != nil || cnt != 5 || maxN != 1000 {
		t.Fatalf("ValidateListSpec(comma) = (%d, %d, %v)", cnt, maxN, err)
	}
	if _, _, err := preflight.ValidateListSpec("10..5"); err == nil {
		t.Fatalf("ValidateListSpec(10..5) expected error for inverted range")
	}

	// Static evaluation rejects list spec > 100,001 with 422 ERR_USAGE.
	res := preflight.EvaluateStatic(config.RunRequest{
		Mode:     "list",
		ListSpec: "0..100001",
		Targets:  []runner.TargetID{runner.FibCPUFast},
		Format:   "bin",
	}, config.DefaultConfig())
	if res.OK || res.HTTPStatus != http.StatusUnprocessableEntity || res.Error == nil || res.Error.Error.Code != config.ErrUsage {
		t.Fatalf("expected 422 ERR_USAGE for oversized list_spec, got %+v", res)
	}
}

func TestFibCPURulesK05K06(t *testing.T) {
	cfg := config.DefaultConfig()

	// K05: StrassenThreshold == -1 -> 422 ERR_CONFIG.
	resK05 := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibCPUMatrix},
		Format:  "bin",
		FibCPU:  &config.FibCPUOptions{StrassenThreshold: intPtr(-1)},
	}, cfg)
	if resK05.OK || resK05.HTTPStatus != http.StatusUnprocessableEntity || resK05.Error == nil || resK05.Error.Error.Code != config.ErrConfig {
		t.Fatalf("K05 expected 422 ERR_CONFIG for strassen_threshold=-1, got %+v", resK05)
	}

	// K06: invalid memory_limit ("4GB", "1.5G", "512MB") -> 422 ERR_CONFIG.
	for _, bad := range []string{"4GB", "1.5G", "512MB", "-1G", "abc"} {
		if _, err := preflight.ValidateMemoryLimit(bad); err == nil {
			t.Errorf("ValidateMemoryLimit(%q) expected error", bad)
		}
		resK06 := preflight.EvaluateStatic(config.RunRequest{
			Mode:    "single",
			N:       "1000000",
			Targets: []runner.TargetID{runner.FibCPUFast},
			Format:  "bin",
			FibCPU:  &config.FibCPUOptions{MemoryLimit: bad},
		}, cfg)
		if resK06.OK || resK06.HTTPStatus != http.StatusUnprocessableEntity || resK06.Error == nil || resK06.Error.Error.Code != config.ErrConfig {
			t.Errorf("K06 expected 422 ERR_CONFIG for memory_limit=%q, got %+v", bad, resK06)
		}
	}

	// Valid memory limits ("8G", "1024m", "67108864") -> normalized and OK.
	for _, tc := range []struct{ in, want string }{
		{"8G", "8G"},
		{"1024m", "1024M"},
		{"67108864", "67108864"},
	} {
		got, err := preflight.ValidateMemoryLimit(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ValidateMemoryLimit(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	resOK := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibCPUFast},
		Format:  "bin",
		FibCPU:  &config.FibCPUOptions{Threshold: intPtr(-1), FFTThreshold: intPtr(-1), StrassenThreshold: intPtr(0), MemoryLimit: "8G"},
	}, cfg)
	if !resOK.OK {
		t.Fatalf("expected valid FibCPU request to pass, got %+v", resOK)
	}
}

func TestFibGPURulesD2AndK02(t *testing.T) {
	cfg := config.DefaultConfig()

	// K02: cuda-cufft forbidden in list mode.
	resK02 := preflight.EvaluateStatic(config.RunRequest{
		Mode:     "list",
		ListSpec: "0..10",
		Targets:  []runner.TargetID{runner.FibGPUCudaCuFFT},
		Format:   "bin",
	}, cfg)
	if resK02.OK || resK02.Error == nil || resK02.Error.Error.Code != config.ErrUsage {
		t.Fatalf("K02 expected ERR_USAGE for cuda-cufft in list mode, got %+v", resK02)
	}

	// --threads outside cpu-flint -> ERR_USAGE.
	resThreads := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibGPUCudaNTT},
		Format:  "bin",
		FibGPU:  &config.FibGPUOptions{Threads: intPtr(8)},
	}, cfg)
	if resThreads.OK || resThreads.Error == nil || resThreads.Error.Error.Code != config.ErrUsage {
		t.Fatalf("expected ERR_USAGE for threads on cuda-ntt, got %+v", resThreads)
	}

	// Colab rules (with opt-in enabled).
	colabCfg := config.DefaultConfig()
	colabCfg.ColabEnabled = true

	// --allow-slow-fp64 statically required on Colab T4/L4/G4 with cuda-cufft -> ERR_SLOW_FP64.
	for _, acc := range []string{"T4", "L4", "G4"} {
		resFP64 := preflight.EvaluateStatic(config.RunRequest{
			Mode:    "single",
			N:       "1000000",
			Targets: []runner.TargetID{config.TargetColabCudaCuFFT},
			Format:  "bin",
			FibGPU: &config.FibGPUOptions{
				Colab: &config.ColabRunOptions{
					Accelerator:      acc,
					ConfirmedCUOptIn: true,
				},
			},
		}, colabCfg)
		if resFP64.OK || resFP64.Error == nil || resFP64.Error.Error.Code != config.ErrSlowFP64 {
			t.Errorf("Colab %s cuda-cufft without allow_slow_fp64: expected ERR_SLOW_FP64, got %+v", acc, resFP64)
		}
	}

	// --remote-build forbidden with cpu-flint -> ERR_USAGE.
	resRemoteBuild := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{config.TargetColabFlint},
		Format:  "bin",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "cpu",
				RemoteBuild:      true,
				ConfirmedCUOptIn: true,
			},
		},
	}, colabCfg)
	if resRemoteBuild.OK || resRemoteBuild.Error == nil || resRemoteBuild.Error.Error.Code != config.ErrUsage {
		t.Fatalf("expected ERR_USAGE for remote_build with cpu-flint, got %+v", resRemoteBuild)
	}

	// --high-mem on L4 emits warning (K13).
	resL4 := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
		Format:  "bin",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "L4",
				HighMem:          true,
				ConfirmedCUOptIn: true,
			},
		},
	}, colabCfg)
	if !resL4.OK {
		t.Fatalf("expected Colab L4 cuda-ntt to succeed with warning, got %+v", resL4)
	}
	foundL4Warn := false
	for _, w := range resL4.Warnings {
		if w.Code == "COLAB_HIGH_MEM_IGNORED_L4" {
			foundL4Warn = true
		}
	}
	if !foundL4Warn {
		t.Fatalf("expected COLAB_HIGH_MEM_IGNORED_L4 warning, got %+v", resL4.Warnings)
	}
}

func TestWarningsK08K11K14AndStalePolicyQ21(t *testing.T) {
	cfg := config.DefaultConfig()

	// K08: poly:py at N=1B without override_warnings -> 422 ERR_WARNING_CONFIRM_REQUIRED.
	resK08 := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "1000000000",
		Targets: []runner.TargetID{runner.PolyPy},
		Format:  "bin",
	}, cfg)
	if resK08.OK || resK08.HTTPStatus != http.StatusUnprocessableEntity || resK08.Error == nil || resK08.Error.Error.Code != config.ErrWarningConfirmRequired {
		t.Fatalf("K08 expected 422 ERR_WARNING_CONFIRM_REQUIRED, got %+v", resK08)
	}

	// K11: iterative/all at N=300000 without override_warnings -> 422 ERR_WARNING_CONFIRM_REQUIRED.
	resK11 := preflight.EvaluateStatic(config.RunRequest{
		Mode:    "single",
		N:       "300000",
		Targets: []runner.TargetID{runner.PolyGo},
		Format:  "bin",
		FibPoly: &config.FibPolyOptions{Algo: "iterative"},
	}, cfg)
	if resK11.OK || resK11.Error == nil || resK11.Error.Error.Code != config.ErrWarningConfirmRequired {
		t.Fatalf("K11 expected 422 ERR_WARNING_CONFIRM_REQUIRED, got %+v", resK11)
	}

	// Q21: stale target -> OK + warning TARGET_STALE ; missing target -> ERR_BINARY_MISSING.
	env := readyEnv(15400, "44238162944", true)
	for i := range env.Targets {
		if env.Targets[i].Info.ID == runner.PolyRust {
			env.Targets[i].State = discovery.StateStale
		}
		if env.Targets[i].Info.ID == runner.PolyTS {
			env.Targets[i].State = discovery.StateMissing
		}
	}
	resStale := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.PolyRust},
		Format:  "bin",
	}, env, cfg, 0)
	if !resStale.OK {
		t.Fatalf("Q21 expected stale target to remain executable, got %+v", resStale)
	}
	foundStale := false
	for _, w := range resStale.Warnings {
		if w.Code == "TARGET_STALE" && w.TargetID == runner.PolyRust {
			foundStale = true
		}
	}
	if !foundStale {
		t.Fatalf("Q21 expected TARGET_STALE warning for poly:rust, got %+v", resStale.Warnings)
	}

	resMissing := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.PolyTS},
		Format:  "bin",
	}, env, cfg, 0)
	if resMissing.OK || resMissing.Error == nil || resMissing.Error.Error.Code != config.ErrBinaryMissing {
		t.Fatalf("Q21 expected ERR_BINARY_MISSING for missing poly:ts, got %+v", resMissing)
	}

	// K14: FibGPU at N<=10^8 without FibCPU and without no_fibcpu -> ERR_BINARY_MISSING suggesting build or --no-fibcpu.
	envNoCPU := readyEnv(15400, "44238162944", false)
	resK14 := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibGPUCudaNTT},
		Format:  "bin",
	}, envNoCPU, cfg, 0)
	if resK14.OK || resK14.Error == nil || resK14.Error.Error.Code != config.ErrBinaryMissing {
		t.Fatalf("K14 expected ERR_BINARY_MISSING when FibCPU absent at N<=10^8 without no_fibcpu, got %+v", resK14)
	}
	// Passing no_fibcpu=true resolves K14 cleanly.
	resK14OK := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibGPUCudaNTT},
		Format:  "bin",
		FibGPU:  &config.FibGPUOptions{NoFibCPU: true},
	}, envNoCPU, cfg, 0)
	if !resK14OK.OK {
		t.Fatalf("K14 expected OK when no_fibcpu=true, got %+v", resK14OK)
	}
}

func TestColabDoubleBarrierAndBudget(t *testing.T) {
	reqColab := config.RunRequest{
		Mode:    "single",
		N:       "10000000000",
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
		Format:  "bin",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				ConfirmedCUOptIn: true,
			},
		},
	}

	// Barrier 1: colab_enabled=false -> 403 ERR_COLAB_DISABLED.
	cfgOff := config.DefaultConfig()
	resOff := preflight.EvaluateStatic(reqColab, cfgOff)
	if resOff.OK || resOff.HTTPStatus != http.StatusForbidden || resOff.Error == nil || resOff.Error.Error.Code != config.ErrColabDisabled {
		t.Fatalf("expected 403 ERR_COLAB_DISABLED when colab_enabled=false, got %+v", resOff)
	}

	// Barrier 2: colab_enabled=true but confirmed_cu_optin=false -> 403 ERR_COLAB_DISABLED.
	cfgOn := config.DefaultConfig()
	cfgOn.ColabEnabled = true
	reqNoConfirm := reqColab
	reqNoConfirm.FibGPU = &config.FibGPUOptions{
		Colab: &config.ColabRunOptions{Accelerator: "A100", ConfirmedCUOptIn: false},
	}
	resNoConfirm := preflight.EvaluateStatic(reqNoConfirm, cfgOn)
	if resNoConfirm.OK || resNoConfirm.HTTPStatus != http.StatusForbidden || resNoConfirm.Error == nil || resNoConfirm.Error.Error.Code != config.ErrColabDisabled {
		t.Fatalf("expected 403 ERR_COLAB_DISABLED when confirmed_cu_optin=false, got %+v", resNoConfirm)
	}

	// Budget warning at 26 CU (>= 25, < 30).
	env := readyEnv(15400, "44238162944", true)
	resWarn := preflight.EvaluateDynamic(reqColab, env, cfgOn, 26.0)
	if !resWarn.OK {
		t.Fatalf("expected OK with warning at 26 CU, got %+v", resWarn)
	}
	foundBudgetWarn := false
	for _, w := range resWarn.Warnings {
		if w.Code == "COLAB_BUDGET_WARNING" {
			foundBudgetWarn = true
		}
	}
	if !foundBudgetWarn {
		t.Fatalf("expected COLAB_BUDGET_WARNING at 26 CU, got %+v", resWarn.Warnings)
	}

	// Budget soft block at 30.5 CU without budget_override_confirmed -> 422 ERR_COLAB_BUDGET.
	resBlock := preflight.EvaluateDynamic(reqColab, env, cfgOn, 30.5)
	if resBlock.OK || resBlock.HTTPStatus != http.StatusUnprocessableEntity || resBlock.Error == nil || resBlock.Error.Error.Code != config.ErrColabBudget {
		t.Fatalf("expected 422 ERR_COLAB_BUDGET at 30.5 CU without override, got %+v", resBlock)
	}

	// With budget_override_confirmed=true -> allowed.
	reqOverride := reqColab
	reqOverride.FibGPU = &config.FibGPUOptions{
		Colab: &config.ColabRunOptions{
			Accelerator:             "A100",
			ConfirmedCUOptIn:        true,
			BudgetOverrideConfirmed: true,
		},
	}
	resOverride := preflight.EvaluateDynamic(reqOverride, env, cfgOn, 30.5)
	if !resOverride.OK {
		t.Fatalf("expected OK with budget_override_confirmed=true, got %+v", resOverride)
	}
}

func TestValidateTierRejectsUnknownValue(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want runner.Tier
	}{
		{"standard", runner.TierStandard},
		{"high", runner.TierHigh},
		{"extreme", runner.TierExtreme},
		{"ultra", runner.TierUltra},
	} {
		got, err := preflight.ValidateTier(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("ValidateTier(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "fast", "STANDARD", "smoke", "cosmic"} {
		if _, err := preflight.ValidateTier(bad); err == nil {
			t.Errorf("ValidateTier(%q) expected error (must not fall back to TierStandard)", bad)
		}
	}
}

func TestValidateGitRefAndRunFilterSecurity(t *testing.T) {
	for _, good := range []string{"HEAD", "HEAD~1", "main", "feature/cockpit_v1", "v1.2.3", "abc1234^"} {
		if err := preflight.ValidateGitRefSyntax(good); err != nil {
			t.Errorf("ValidateGitRefSyntax(%q) unexpected error: %v", good, err)
		}
	}
	for _, bad := range []string{"", "-evil", "/leading", "a..b", "HEAD@{0}", "foo.lock", "bad ref", strings.Repeat("a", 129)} {
		if err := preflight.ValidateGitRefSyntax(bad); err == nil {
			t.Errorf("ValidateGitRefSyntax(%q) expected error", bad)
		}
	}

	if err := preflight.ValidateSessionName("demo-a100_01.ok"); err != nil {
		t.Errorf("ValidateSessionName valid failed: %v", err)
	}
	for _, bad := range []string{"", "-bad", "bad space", "a/b", strings.Repeat("a", 65)} {
		if err := preflight.ValidateSessionName(bad); err == nil {
			t.Errorf("ValidateSessionName(%q) expected error", bad)
		}
	}

	if err := preflight.ValidateRunFilter("^TestParity|TestSci$"); err != nil {
		t.Errorf("ValidateRunFilter valid failed: %v", err)
	}
	if err := preflight.ValidateRunFilter("[invalid"); err == nil {
		t.Errorf("ValidateRunFilter expected error for invalid regex")
	}
	if err := preflight.ValidateRunFilter(strings.Repeat("a", 129)); err == nil {
		t.Errorf("ValidateRunFilter expected error for len > 128")
	}
}

func TestEstimatorRAMAndVRAMFormulas(t *testing.T) {
	const tenB uint64 = 10_000_000_000

	// FIBC at 10B: ~827.6 MiB (~867,802,416 bytes).
	fibcBytes := preflight.EstimateFIBCBytes(tenB)
	if fibcBytes < 860_000_000 || fibcBytes > 875_000_000 {
		t.Fatalf("EstimateFIBCBytes(10B) = %d, want ~867,802,416", fibcBytes)
	}

	// cpu-flint RAM: 10.5*S default vs 9.1875*S at 7 threads.
	flintDefault := preflight.EstimateFlintRAMBytes(tenB, 0)
	flint7 := preflight.EstimateFlintRAMBytes(tenB, 7)
	if flint7 >= flintDefault {
		t.Fatalf("expected 7-thread flint RAM (%d) < default (%d)", flint7, flintDefault)
	}
	ratioDefault := float64(flintDefault) / float64(fibcBytes)
	ratio7 := float64(flint7) / float64(fibcBytes)
	if ratioDefault < 10.4 || ratioDefault > 10.6 {
		t.Fatalf("flint default ratio = %.4f, want ~10.5", ratioDefault)
	}
	if ratio7 < 9.1 || ratio7 > 9.3 {
		t.Fatalf("flint 7-thread ratio = %.4f, want ~9.1875", ratio7)
	}

	// cuda-cufft at 10B (~19.56 GiB) exceeds 15.78 GiB free VRAM -> ERR_PREFLIGHT_VRAM.
	cufftVRAM := preflight.EstimateCudaCuFFTVRAMBytes(tenB)
	const free1578GiB uint64 = 15780 * (1 << 20)
	if cufftVRAM <= free1578GiB {
		t.Fatalf("EstimateCudaCuFFTVRAMBytes(10B) = %d, want > 15.78 GiB (~19.56 GiB)", cufftVRAM)
	}
	env16G := readyEnv(15780, "44238162944", true)
	resVRAM := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "10000000000",
		Targets: []runner.TargetID{runner.FibGPUCudaCuFFT},
		Format:  "bin",
		FibGPU:  &config.FibGPUOptions{AllowSlowFP64: true},
	}, env16G, config.DefaultConfig(), 0)
	if resVRAM.OK || resVRAM.Error == nil || resVRAM.Error.Error.Code != config.ErrPreflightVRAM {
		t.Fatalf("expected ERR_PREFLIGHT_VRAM for cuda-cufft at 10B on 15.78 GiB free, got %+v", resVRAM)
	}
}

func TestPreflightBenchmarkRejectsMixedColabIncompatibleOptionsFailFast(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	env := readyEnv(15400, "44238162944", true)

	mixedTargets := []runner.TargetID{config.TargetColabFlint, config.TargetColabCudaNTT}

	cases := []struct {
		name    string
		targets []runner.TargetID
		fibgpu  *config.FibGPUOptions
	}{
		{
			name:    "mixed_flint_and_ntt_with_remote_build",
			targets: mixedTargets,
			fibgpu: &config.FibGPUOptions{
				Colab: &config.ColabRunOptions{
					Accelerator:      "A100",
					RemoteBuild:      true,
					ConfirmedCUOptIn: true,
				},
			},
		},
		{
			name:    "mixed_flint_and_ntt_with_threads",
			targets: mixedTargets,
			fibgpu: &config.FibGPUOptions{
				Threads: intPtr(4),
				Colab: &config.ColabRunOptions{
					Accelerator:      "A100",
					ConfirmedCUOptIn: true,
				},
			},
		},
		{
			name:    "mixed_flint_and_ntt_with_allow_slow_fp64",
			targets: mixedTargets,
			fibgpu: &config.FibGPUOptions{
				AllowSlowFP64: true,
				Colab: &config.ColabRunOptions{
					Accelerator:      "A100",
					ConfirmedCUOptIn: true,
				},
			},
		},
		{
			name:    "mixed_cufft_and_ntt_with_allow_slow_fp64",
			targets: []runner.TargetID{config.TargetColabCudaCuFFT, config.TargetColabCudaNTT},
			fibgpu: &config.FibGPUOptions{
				AllowSlowFP64: true,
				Colab: &config.ColabRunOptions{
					Accelerator:      "A100",
					ConfirmedCUOptIn: true,
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
				Targets: tc.targets,
				Scales:  []string{"1000000", "10000000"},
				FibGPU:  tc.fibgpu,
			}, env, cfg, 0)
			if res.OK || res.HTTPStatus != http.StatusUnprocessableEntity || res.Error == nil || res.Error.Error.Code != config.ErrUsage {
				t.Fatalf("%s: expected 422 ERR_USAGE fail-fast, got %+v", tc.name, res)
			}
		})
	}

	// Verify OverrideWarnings works on EvaluateBenchmark (K08 poly:py above 10M).
	resNoOverride := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Targets: []runner.TargetID{runner.PolyPy},
		Scales:  []string{"1000000", "100000000"},
	}, env, config.DefaultConfig(), 0)
	if resNoOverride.OK || resNoOverride.HTTPStatus != http.StatusUnprocessableEntity || resNoOverride.Error == nil || resNoOverride.Error.Error.Code != config.ErrWarningConfirmRequired {
		t.Fatalf("expected 422 ERR_WARNING_CONFIRM_REQUIRED for poly:py at 100M without override, got %+v", resNoOverride)
	}

	resOverride := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Targets:          []runner.TargetID{runner.PolyPy},
		Scales:           []string{"1000000", "100000000"},
		OverrideWarnings: true,
	}, env, config.DefaultConfig(), 0)
	if !resOverride.OK {
		t.Fatalf("expected OK for poly:py at 100M with OverrideWarnings=true, got %+v", resOverride)
	}
}

func TestPreflightLocalFlintWithColabStillEnforcesLocalRAMAndHeavyRAMLock(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.ColabEnabled = true
	// Small WSL MemAvailable (1 GiB) so local cpu-flint at N=2.5B (~2.28 GiB RAM) must fail ERR_PREFLIGHT_RAM
	// AND static preflight must still report EstMaxRAMBytes >= 2 GiB and heavyRamMu lock.
	envSmallWSL := readyEnv(15400, "1073741824", true)
	req := config.RunRequest{
		Mode:    "single",
		N:       "2500000000",
		Targets: []runner.TargetID{runner.FibGPUFlint, config.TargetColabCudaNTT},
		Format:  "bin",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				ConfirmedCUOptIn: true,
			},
		},
	}

	staticRes := preflight.EvaluateStatic(req, cfg)
	if !staticRes.OK {
		t.Fatalf("expected static preflight OK, got %+v", staticRes)
	}
	if staticRes.EstMaxRAMBytes == "" || staticRes.EstMaxRAMBytes == "0" {
		t.Fatalf("expected non-zero EstMaxRAMBytes for mixed local cpu-flint + Colab, got %q", staticRes.EstMaxRAMBytes)
	}
	hasHeavyLock := false
	for _, l := range staticRes.RequiredLocks {
		if l == "heavyRamMu" {
			hasHeavyLock = true
		}
	}
	if !hasHeavyLock {
		t.Fatalf("expected heavyRamMu in RequiredLocks for local cpu-flint (~2.28 GiB) mixed with Colab, got %v", staticRes.RequiredLocks)
	}

	dynRes := preflight.EvaluateDynamic(req, envSmallWSL, cfg, 0)
	if dynRes.OK || dynRes.Error == nil || dynRes.Error.Error.Code != config.ErrPreflightRAM {
		t.Fatalf("expected ERR_PREFLIGHT_RAM for local cpu-flint mixed with Colab on 1 GiB WSL RAM, got %+v", dynRes)
	}
}

func TestPreflightSlowFP64CheckedWhenVRAMFreeZero(t *testing.T) {
	envZeroVRAM := readyEnv(0, "44238162944", true)
	res := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "1000000",
		Targets: []runner.TargetID{runner.FibGPUCudaCuFFT},
		Format:  "bin",
	}, envZeroVRAM, config.DefaultConfig(), 0)
	if res.OK || res.HTTPStatus != http.StatusUnprocessableEntity || res.Error == nil || res.Error.Error.Code != config.ErrSlowFP64 {
		t.Fatalf("expected 422 ERR_SLOW_FP64 when VRAMFreeMiB==0 and FP64Ratio>8, got %+v", res)
	}
}

func TestEstimatorSaturatesLargeNWithoutUint64Overflow(t *testing.T) {
	const tenE19 uint64 = 10_000_000_000_000_000_000
	fibcBytes := preflight.EstimateFIBCBytes(tenE19)
	if fibcBytes == 0 {
		t.Fatalf("EstimateFIBCBytes(10^19) overflowed to 0")
	}
	cufft := preflight.EstimateCudaCuFFTVRAMBytes(tenE19)
	if cufft != ^uint64(0) {
		t.Fatalf("EstimateCudaCuFFTVRAMBytes(10^19) = %d, want math.MaxUint64 (%d)", cufft, ^uint64(0))
	}
	if flint := preflight.EstimateFlintRAMBytes(tenE19, 0); flint < fibcBytes {
		t.Fatalf("EstimateFlintRAMBytes(10^19) = %d < fibcBytes (%d)", flint, fibcBytes)
	}
	if fibcpu := preflight.EstimateFibCPURAMBytes(tenE19); fibcpu < fibcBytes {
		t.Fatalf("EstimateFibCPURAMBytes(10^19) = %d < fibcBytes (%d)", fibcpu, fibcBytes)
	}
	if poly := preflight.EstimatePolyRAMBytes(tenE19); poly < fibcBytes {
		t.Fatalf("EstimatePolyRAMBytes(10^19) = %d < fibcBytes (%d)", poly, fibcBytes)
	}
	if ntt := preflight.EstimateCudaNTTVRAMBytes(tenE19); ntt < fibcBytes {
		t.Fatalf("EstimateCudaNTTVRAMBytes(10^19) = %d < fibcBytes (%d)", ntt, fibcBytes)
	}
	if maxVal := preflight.EstimateFibCPURAMBytes(^uint64(0)); maxVal != ^uint64(0) {
		t.Fatalf("EstimateFibCPURAMBytes(MaxUint64) = %d, want MaxUint64", maxVal)
	}
}

func TestPreflightTierUltraAndFibCPUGPU(t *testing.T) {
	// 1. ValidateTier & ExpandBenchmarkPreset accept "ultra".
	tier, err := preflight.ValidateTier("ultra")
	if err != nil || tier != runner.TierUltra {
		t.Fatalf("ValidateTier(ultra) = (%q, %v), want (%q, nil)", tier, err, runner.TierUltra)
	}
	scales, err := preflight.ExpandBenchmarkPreset("ultra")
	if err != nil || len(scales) != 2 || scales[0] != "50000000000" || scales[1] != "100000000000" {
		t.Fatalf("ExpandBenchmarkPreset(ultra) = (%v, %v)", scales, err)
	}

	cfg := config.DefaultConfig()
	env := readyEnv(15000, "32212254720", true) // 30 GiB WSL mem -> >= 23 GiB spill-odirect OK

	// 2. rules_d2.go export_zstd rules:
	// single allowed with FibCPUGPU
	singleZstd := preflight.EvaluateStatic(config.RunRequest{
		Mode:       "single",
		N:          "1000000000",
		Targets:    []runner.TargetID{runner.FibCPUGPUCUDA},
		Format:     "bin",
		ExportBin:  true,
		ExportZstd: true,
	}, cfg)
	if !singleZstd.OK {
		t.Fatalf("single export_zstd with FibCPUGPU expected OK, got %+v", singleZstd)
	}
	// list allowed iff hasAnyFibCPUGPU && !hasAnyFibGPU
	listZstdOK := preflight.EvaluateStatic(config.RunRequest{
		Mode:       "list",
		ListSpec:   "0,1,93,94",
		Targets:    []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA},
		Format:     "bin",
		ExportBin:  true,
		ExportZstd: true,
	}, cfg)
	if !listZstdOK.OK {
		t.Fatalf("list export_zstd with FibCPUGPU-only expected OK, got %+v", listZstdOK)
	}
	// list with FibCPUGPU + FibGPU mixed must reject export_zstd
	listZstdMixed := preflight.EvaluateStatic(config.RunRequest{
		Mode:       "list",
		ListSpec:   "0,1,93,94",
		Targets:    []runner.TargetID{runner.FibCPUGPUCUDA, runner.FibGPUCudaNTT},
		Format:     "bin",
		ExportBin:  true,
		ExportZstd: true,
	}, cfg)
	if listZstdMixed.OK || listZstdMixed.Error == nil || listZstdMixed.Error.Error.Code != config.ErrUsage {
		t.Fatalf("list export_zstd mixed FibGPU+FibCPUGPU expected 422 ERR_USAGE, got %+v", listZstdMixed)
	}
	// single on FibCPU alone must still reject export_zstd
	singleCpuZstd := preflight.EvaluateStatic(config.RunRequest{
		Mode:       "single",
		N:          "94",
		Targets:    []runner.TargetID{runner.FibCPUFast},
		Format:     "bin",
		ExportBin:  true,
		ExportZstd: true,
	}, cfg)
	if singleCpuZstd.OK {
		t.Fatalf("single export_zstd on FibCPU expected rejection")
	}

	// 3. Dynamic preflight passes 100B on fibcpugpu:cuda with 30 GiB WSL RAM and 15 GiB VRAM,
	// and rejects < 23 GiB WSL RAM at >= 50B.
	dyn100B := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "100000000000",
		Targets: []runner.TargetID{runner.FibCPUGPUCUDA},
		Format:  "bin",
	}, env, cfg, 0)
	if !dyn100B.OK {
		t.Fatalf("expected 100B fibcpugpu:cuda preflight OK on 30 GiB WSL + 15 GiB VRAM, got %+v", dyn100B)
	}
	lowWSL := readyEnv(15000, "21474836480", true) // 20 GiB < 23 GiB
	dynLow := preflight.EvaluateDynamic(config.RunRequest{
		Mode:    "single",
		N:       "100000000000",
		Targets: []runner.TargetID{runner.FibCPUGPUCUDA},
		Format:  "bin",
	}, lowWSL, cfg, 0)
	if dynLow.OK || dynLow.Error == nil || dynLow.Error.Error.Code != config.ErrPreflightRAM {
		t.Fatalf("expected 422 ERR_PREFLIGHT_RAM below 23 GiB WSL RAM at 100B, got %+v", dynLow)
	}

	// 4. Invalid FibCPUGPUOptions rejected.
	badSpill := preflight.EvaluateStatic(config.RunRequest{
		Mode:      "single",
		N:         "1000",
		Targets:   []runner.TargetID{runner.FibCPUGPUCPU},
		Format:    "none",
		FibCPUGPU: &config.FibCPUGPUOptions{Spill: "disk"},
	}, cfg)
	if badSpill.OK || badSpill.Error == nil || badSpill.Error.Error.Code != config.ErrUsage {
		t.Fatalf("expected ERR_USAGE for invalid fibcpugpu.spill, got %+v", badSpill)
	}
}

func TestFibCPUGPUColabAndHybridPreflightRules(t *testing.T) {
	cfg := config.DefaultConfig()
	env := readyEnv(15000, "32212254720", true)

	// 1. SEC-CU-01 double barrier enforced by default (0 CU).
	for _, tgt := range []runner.TargetID{
		config.TargetColabFibCPUGPUCPU,
		config.TargetColabFibCPUGPUCUDA,
		config.TargetHybridFibCPUGPU,
	} {
		denied := preflight.EvaluateStatic(config.RunRequest{
			Mode: "single", N: "1000000", Targets: []runner.TargetID{tgt}, Format: "none",
		}, cfg)
		if denied.OK || denied.HTTPStatus != http.StatusForbidden || denied.Error == nil || denied.Error.Error.Code != config.ErrColabDisabled {
			t.Fatalf("target %s expected 403 ERR_COLAB_DISABLED, got %+v", tgt, denied)
		}
	}

	cfg.ColabEnabled = true
	// 2. TPU rejected statically.
	badTPU := preflight.EvaluateStatic(config.RunRequest{
		Mode: "single", N: "1000", Targets: []runner.TargetID{config.TargetColabFibCPUGPUCUDA}, Format: "none",
		FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{Accelerator: "TPU", ConfirmedCUOptIn: true}},
	}, cfg)
	if badTPU.OK || badTPU.HTTPStatus != http.StatusUnprocessableEntity {
		t.Fatalf("TPU expected 422 ERR_USAGE, got %+v", badTPU)
	}

	// 3. --high-mem disabled/ignored warning on L4, G4, H100.
	for _, acc := range []string{"L4", "G4", "H100"} {
		res := preflight.EvaluateStatic(config.RunRequest{
			Mode: "single", N: "1000", Targets: []runner.TargetID{config.TargetColabFibCPUGPUCUDA}, Format: "none",
			FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{Accelerator: acc, HighMem: true, ConfirmedCUOptIn: true}},
		}, cfg)
		if !res.OK || len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0].Code, "COLAB_HIGH_MEM_IGNORED") {
			t.Fatalf("acc=%s high_mem expected COLAB_HIGH_MEM_IGNORED warning, got %+v", acc, res)
		}
	}

	// 4. Hybrid preflight passes with valid GPU + CPU workers, and rejects benchmark campaign.
	cpuW := 2
	hyOK := preflight.EvaluateDynamic(config.RunRequest{
		Mode: "single", N: "100000000", Targets: []runner.TargetID{config.TargetHybridFibCPUGPU}, Format: "none",
		FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{
			ColabGPU: "T4", ColabCPUWorkers: &cpuW, RemoteBuild: true, ConfirmedCUOptIn: true,
		}},
	}, env, cfg, 0)
	if !hyOK.OK || len(hyOK.RequiredLocks) == 0 || hyOK.RequiredLocks[0] != "gpuColabMu" {
		t.Fatalf("hybrid preflight expected OK with gpuColabMu, got %+v", hyOK)
	}
	hyBench := preflight.EvaluateBenchmark(preflight.BenchmarkPreflightInput{
		Targets: []runner.TargetID{config.TargetHybridFibCPUGPU},
		Scales:  []string{"1000"},
		FibCPUGPU: &config.FibCPUGPUOptions{Colab: &config.ColabRunOptions{
			ColabGPU: "T4", ConfirmedCUOptIn: true,
		}},
	}, env, cfg, 0)
	if hyBench.OK || hyBench.HTTPStatus != http.StatusUnprocessableEntity {
		t.Fatalf("hybrid benchmark expected 422 rejection, got %+v", hyBench)
	}
}

func TestEstimateFibCPURAMBytesADR0017HybridCurve(t *testing.T) {
	const gib = float64(1 << 30)

	ram10B := preflight.EstimateFibCPURAMBytes(10_000_000_000)
	ram50B := preflight.EstimateFibCPURAMBytes(50_000_000_000)
	ram100B := preflight.EstimateFibCPURAMBytes(100_000_000_000)

	gib10B := float64(ram10B) / gib
	gib50B := float64(ram50B) / gib
	gib100B := float64(ram100B) / gib

	// 10B knee: ~11.31 GiB (14 * S backward compatible).
	if gib10B < 11.20 || gib10B > 11.45 {
		t.Fatalf("EstimateFibCPURAMBytes(10B) = %.3f GiB (%d B), want ~11.31 GiB", gib10B, ram10B)
	}
	// 50B: marginal slope 3.9 above 10B knee (~23.9 GiB, expected 22..27 GiB).
	if gib50B < 22.0 || gib50B > 27.0 {
		t.Fatalf("EstimateFibCPURAMBytes(50B) = %.3f GiB (%d B), want in [22, 27] GiB", gib50B, ram50B)
	}
	// 100B: ADR-0017 Direct peak (~39.7 GiB, expected 36..42 GiB).
	if gib100B < 36.0 || gib100B > 42.0 {
		t.Fatalf("EstimateFibCPURAMBytes(100B) = %.3f GiB (%d B), want in [36, 42] GiB", gib100B, ram100B)
	}
	if !(ram10B < ram50B && ram50B < ram100B) {
		t.Fatalf("EstimateFibCPURAMBytes not strictly monotonic: 10B=%d 50B=%d 100B=%d", ram10B, ram50B, ram100B)
	}
}
