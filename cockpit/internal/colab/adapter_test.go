package colab_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type fakeEvent struct {
	jobID     string
	eventType string
	payload   any
}

type fakeSink struct {
	mu     sync.Mutex
	events []fakeEvent
}

func (f *fakeSink) Publish(jobID, eventType string, payload any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeEvent{jobID: jobID, eventType: eventType, payload: payload})
}

func (f *fakeSink) snapshot() []fakeEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeEvent, len(f.events))
	copy(out, f.events)
	return out
}

func stubRunner(stdout, stderr string, exitCode int, err error, capture *proc.CommandSpec) colab.CommandRunner {
	return func(ctx context.Context, spec proc.CommandSpec, stdoutHandler, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
		if capture != nil {
			*capture = spec
		}
		if stdoutHandler != nil {
			if hErr := stdoutHandler(strings.NewReader(stdout)); hErr != nil {
				return proc.ExecResult{ExitCode: exitCode, StderrTail: stderr}, hErr
			}
		}
		if stderrHandler != nil {
			if hErr := stderrHandler(strings.NewReader(stderr)); hErr != nil {
				return proc.ExecResult{ExitCode: exitCode, StderrTail: stderr}, hErr
			}
		}
		return proc.ExecResult{
			ExitCode:   exitCode,
			StderrTail: proc.RedactSecrets(stderr),
			Duration:   25 * time.Millisecond,
		}, err
	}
}

func TestColabBudgetSoftBlock30CUAndOverride(t *testing.T) {
	t.Parallel()

	guard := colab.NewBudgetGuard()
	disabledCfg := config.DefaultConfig().ColabConfig

	// Disabled opt-in must always reject with ERR_COLAB_DISABLED.
	decDisabled := guard.Check(0, 50, disabledCfg, false)
	if decDisabled.Allowed || decDisabled.ErrorCode != config.ErrColabDisabled {
		t.Fatalf("disabled decision = %+v, want Allowed=false ERR_COLAB_DISABLED", decDisabled)
	}

	enabledCfg := config.ColabConfig{
		ColabEnabled: true,
		WarnCU:       25.0,
		SoftBlockCU:  30.0,
	}

	// Below 25 CU and healthy balance -> allowed, 0 warnings.
	decOK := guard.Check(10.0, 40.0, enabledCfg, false)
	if !decOK.Allowed || len(decOK.Warnings) != 0 || decOK.LowBalanceWarning {
		t.Fatalf("healthy decision = %+v, want Allowed=true 0 warnings", decOK)
	}

	// 26 CU -> allowed with yellow warning.
	decWarn := guard.Check(26.0, 20.0, enabledCfg, false)
	if !decWarn.Allowed || decWarn.RequiresOverride || len(decWarn.Warnings) == 0 {
		t.Fatalf("warn decision = %+v, want Allowed=true with warning", decWarn)
	}

	// 30.5 CU without override -> soft-blocked with ERR_COLAB_BUDGET.
	decBlock := guard.Check(30.5, 20.0, enabledCfg, false)
	if decBlock.Allowed || !decBlock.RequiresOverride || decBlock.ErrorCode != config.ErrColabBudget {
		t.Fatalf("soft-block decision = %+v, want Allowed=false RequiresOverride=true ERR_COLAB_BUDGET", decBlock)
	}

	// 30.5 CU with budget_override_confirmed=true -> allowed with warning.
	decOverride := guard.Check(30.5, 20.0, enabledCfg, true)
	if !decOverride.Allowed || decOverride.ErrorCode != "" {
		t.Fatalf("override decision = %+v, want Allowed=true", decOverride)
	}

	// cu_balance < 5 CU -> low balance warning set.
	decLowBal := guard.Check(5.0, 3.2, enabledCfg, false)
	if !decLowBal.Allowed || !decLowBal.LowBalanceWarning {
		t.Fatalf("low-balance decision = %+v, want Allowed=true LowBalanceWarning=true", decLowBal)
	}
}

func TestColabStopAllReturns409WithRemainingOnExit4(t *testing.T) {
	t.Parallel()

	// Case 1: exit 0 with remaining=[] -> OK and always passes --yes.
	var specOK proc.CommandSpec
	svcOK := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner:    stubRunner(`{"schema_version":2,"action":"stop-all","stopped":["demo-a100"],"remaining":[]}`, "", 0, nil, &specOK),
	})
	svcOK.Sessions().TrackKeep("demo-a100", "A100")

	resOK, err := svcOK.StopAll(context.Background())
	if err != nil {
		t.Fatalf("StopAll exit 0 err = %v", err)
	}
	if len(resOK.Stopped) != 1 || resOK.Stopped[0] != "demo-a100" || len(resOK.Remaining) != 0 {
		t.Fatalf("StopAll OK res = %+v", resOK)
	}
	// Verify --yes and --json are always passed (K13).
	argsJoined := strings.Join(specOK.Args, " ")
	if !strings.Contains(argsJoined, "stop-all") || !strings.Contains(argsJoined, "--yes") || !strings.Contains(argsJoined, "--json") {
		t.Fatalf("StopAll args = %v, must include stop-all --yes --json", specOK.Args)
	}
	if specOK.IsWSL {
		t.Fatalf("Colab must always invoke native fibgpu binary, never WSL")
	}
	if specOK.GracePeriod != proc.DefaultColabGracePeriod {
		t.Fatalf("StopAll GracePeriod = %v, want %v", specOK.GracePeriod, proc.DefaultColabGracePeriod)
	}

	// Case 2: exit 4 with {"stopped":["s1"],"remaining":["s2"]} -> HTTP 409 + exact JSON payload.
	var specRem proc.CommandSpec
	svcRem := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"action":"stop-all","stopped":["s1"],"remaining":["s2"]}`,
			"fibgpu: 1 Colab session(s) remain active after stop-all\n",
			4,
			errors.New("exit status 4"),
			&specRem,
		),
	})
	resRem, err := svcRem.StopAll(context.Background())
	if !errors.Is(err, colab.ErrStopAllRemaining) {
		t.Fatalf("StopAll remaining err = %v, want ErrStopAllRemaining", err)
	}
	var ce *colab.ColabError
	if !errors.As(err, &ce) || ce.HTTPStatus != 409 {
		t.Fatalf("expected ColabError with HTTPStatus=409, got %+v", ce)
	}
	if len(resRem.Stopped) != 1 || resRem.Stopped[0] != "s1" || len(resRem.Remaining) != 1 || resRem.Remaining[0] != "s2" {
		t.Fatalf("StopAll remaining payload = %+v, want stopped=[s1] remaining=[s2]", resRem)
	}
}

func TestColabDetectsEXT024StderrOnExit0(t *testing.T) {
	t.Parallel()

	// EXT-02.4 trap (K13): colab status exits 0 with "No valid default credentials found" on stderr.
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"action":"status","sessions":[]}`,
			"ERROR: No valid default credentials found. Run gcloud auth application-default login.\n",
			0,
			nil,
			nil,
		),
	})

	_, err := svc.Status(context.Background())
	if !errors.Is(err, colab.ErrColabAuth) {
		t.Fatalf("Status EXT-02.4 err = %v, want ErrColabAuth", err)
	}
	var ce *colab.ColabError
	if !errors.As(err, &ce) || ce.Code != config.ErrColabAuth {
		t.Fatalf("expected ColabError ERR_COLAB_AUTH, got %+v", ce)
	}

	// Same check on Usage.
	svcUsage := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"action":"usage","cu_balance":0,"cu_rate_per_hour":0}`,
			"No valid default credentials found\n",
			0,
			nil,
			nil,
		),
	})
	if _, err := svcUsage.Usage(context.Background()); !errors.Is(err, colab.ErrColabAuth) {
		t.Fatalf("Usage EXT-02.4 err = %v, want ErrColabAuth", err)
	}
}

func TestColabDoctorStatusUsageAndSessionProxy50MinWarning(t *testing.T) {
	t.Parallel()

	// Doctor parses structured checks even on exit 4 and maps id -> name.
	var docSpec proc.CommandSpec
	svcDoc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin:       "FibGPU/build/fibgpu.exe",
		ColabConfigPath: `C:\secure\colab.toml`,
		Runner: stubRunner(
			`{"schema_version":2,"action":"doctor","checks":[{"id":"adc","ok":true,"detail":"ok"},{"id":"mcp","ok":false,"detail":"offline"}]}`,
			"fibgpu: colab doctor failed checks: mcp\n",
			4,
			errors.New("exit status 4"),
			&docSpec,
		),
	})
	docRes, err := svcDoc.Doctor(context.Background(), true)
	if err != nil {
		t.Fatalf("Doctor should return structured checks without transport error, got: %v", err)
	}
	if docRes.OK || len(docRes.Checks) != 2 || docRes.Checks[0].Name != "adc" || docRes.Checks[1].OK {
		t.Fatalf("Doctor result = %+v", docRes)
	}
	if !strings.Contains(strings.Join(docSpec.Args, " "), "--check-mcp") {
		t.Fatalf("Doctor args missing --check-mcp: %v", docSpec.Args)
	}
	if !strings.Contains(strings.Join(docSpec.Args, " "), "--colab-config") {
		t.Fatalf("Doctor args should pass server-side --colab-config when configured: %v", docSpec.Args)
	}

	// SessionMonitor: proxy 50 min (3000 s) warning, orphan [?] tracking, and 60 s poll cadence.
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	mon := colab.NewSessionMonitorWithClock(clock)
	mon.TrackKeep("demo-a100", "A100")

	if mon.ShouldPoll(now.Add(-30 * time.Second)) {
		t.Fatalf("ShouldPoll must enforce >= 60 s minimum cadence")
	}
	if !mon.ShouldPoll(now.Add(-60 * time.Second)) {
		t.Fatalf("ShouldPoll should allow polling after 60 s")
	}

	// Advance clock by 50 minutes (3000 s).
	now = now.Add(3000 * time.Second)
	sessions := mon.SyncFromStatus([]colab.ColabSession{
		{Name: "demo-a100", Accelerator: "A100", Orphan: false},
		{Name: "orphan-vm", Accelerator: "T4", Orphan: true},
	})
	if len(sessions) != 2 {
		t.Fatalf("SyncFromStatus len = %d, want 2", len(sessions))
	}
	if sessions[0].AgeSec != 3000 || !sessions[0].ProxyWarning {
		t.Fatalf("demo-a100 session = %+v, want AgeSec=3000 ProxyWarning=true", sessions[0])
	}
	if !sessions[1].Orphan || sessions[1].ProxyWarning {
		t.Fatalf("orphan-vm session = %+v, want Orphan=true ProxyWarning=false", sessions[1])
	}
	warns := mon.CheckProxyWarnings()
	if len(warns) != 1 || warns[0].Name != "demo-a100" {
		t.Fatalf("CheckProxyWarnings = %+v, want [demo-a100]", warns)
	}
}

func TestColabRunAndBenchGrace30sAndSecurity(t *testing.T) {
	t.Parallel()

	var runSpec proc.CommandSpec
	sink := &fakeSink{}
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"n":10000000000,"engine":"cuda-cufft","target":"colab","accelerator":"A100","bitlen":6942419136,"num_limbs":108475299,"sha256":"725499faec5b0000000000000000000000000000000000000000000000000000","sci":"1.413521e+2089876402","max_roe":0.0472,"verified":true,"challenge_primes_count":8,"cassini_ok":true,"doubling_ok":true,"compute_ms":780.55,"verify_ms":112.4,"wall_ms":3400.0,"cu_delta":0.35}`,
			"[fibgpu] provisioning A100\n",
			0,
			nil,
			&runSpec,
		),
	})

	req := config.RunRequest{
		Mode:      "single",
		N:         "10000000000",
		Targets:   []runner.TargetID{config.TargetColabCudaCuFFT},
		Format:    "bin",
		Precision: 7,
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				Session:          "demo-a100",
				Keep:             true,
				ConfirmedCUOptIn: true,
			},
		},
	}

	res, err := svc.Run(context.Background(), "job-1", req, config.TargetColabCudaCuFFT, "", sink)
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	if res.Status != config.JobStateSucceeded || res.ComputeMS == nil || *res.ComputeMS != 780.55 {
		t.Fatalf("Run result = %+v", res)
	}
	if res.MaxROE == nil || *res.MaxROE != 0.0472 || res.CUDelta != 0.35 {
		t.Fatalf("Run MaxROE/CUDelta = (%v, %v)", res.MaxROE, res.CUDelta)
	}
	if res.Bitlen != "6942419136" || res.NumLimbs != "108475299" {
		t.Fatalf("Run uint64 strings = (%q, %q)", res.Bitlen, res.NumLimbs)
	}
	if runSpec.GracePeriod != proc.DefaultColabGracePeriod {
		t.Fatalf("Run GracePeriod = %v, want 30s", runSpec.GracePeriod)
	}
	if strings.Contains(strings.Join(runSpec.Args, " "), "--colab-config") {
		t.Fatalf("Run must never pass --colab-config when server config path is empty: %v", runSpec.Args)
	}

	// Verify Bench conversion to BenchmarkCampaignResult.
	var benchSpec proc.CommandSpec
	svcBench := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"engine":"cuda-ntt","target":"colab","accelerator":"L4","warmup":1,"runs":3,"cu_before":40.0,"cu_after":39.5,"cu_delta":0.5,"results":[{"n":1000000000,"verified":true,"compute_ms":{"min":200,"median":210,"p95":220,"max":225},"wall_ms":{"min":300,"median":310,"p95":320,"max":330}}]}`,
			"",
			0,
			nil,
			&benchSpec,
		),
	})
	benchOut, err := svcBench.Bench(context.Background(), "bench-1", colab.BenchRequest{
		TargetID:  config.TargetColabCudaNTT,
		Scales:    []string{"1000000000"},
		Warmup:    1,
		Runs:      3,
		GitCommit: "deadbeef",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "L4",
				ConfirmedCUOptIn: true,
			},
		},
	}, sink)
	if err != nil {
		t.Fatalf("Bench err = %v", err)
	}
	if benchOut.CUDelta != 0.5 || len(benchOut.Campaign.Scales) != 1 || benchOut.Campaign.Scales[0].N != "1000000000" {
		t.Fatalf("Bench output = %+v", benchOut)
	}
	if benchSpec.GracePeriod != proc.DefaultColabGracePeriod {
		t.Fatalf("Bench GracePeriod = %v, want 30s", benchSpec.GracePeriod)
	}

	// Verify OOM max_supported_n (cuda-ntt) and HTTP 503 rate limit normalization.
	svcOOM := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner:    stubRunner("", "VRAM guard failed: max_supported_n=55000000000\n", 4, errors.New("exit 4"), nil),
	})
	oomRes, _ := svcOOM.Run(context.Background(), "job-oom", req, config.TargetColabCudaNTT, "", nil)
	if oomRes.ErrorCode != config.ErrPreflightVRAM || oomRes.MaxSupportedN != "55000000000" {
		t.Fatalf("OOM result = (code=%q, max_supported_n=%q), want (ERR_PREFLIGHT_VRAM, 55000000000)", oomRes.ErrorCode, oomRes.MaxSupportedN)
	}

	svcRate := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner:    stubRunner("", "HTTP 503: too many active GPU sessions\n", 4, errors.New("exit 4"), nil),
	})
	rateRes, _ := svcRate.Run(context.Background(), "job-rate", req, config.TargetColabCudaNTT, "", nil)
	if rateRes.ErrorCode != config.ErrColabRateLimit {
		t.Fatalf("rate limit error code = %q, want ERR_COLAB_RATE_LIMIT", rateRes.ErrorCode)
	}
}

func TestColabClassifiesRealFibGPUAuthErrorsAs401ErrColabAuth(t *testing.T) {
	t.Parallel()

	realAuthCases := []struct {
		name     string
		exitCode int
		stderr   string
	}{
		{
			name:     "fibgpu_missing_valid_adc_credentials_exit4",
			exitCode: 4,
			stderr:   "[fibgpu] querying Colab sessions and status\nfibgpu: colab status: missing valid ADC credentials\n",
		},
		{
			name:     "fibgpu_auth_failure_invalid_grant_exit4",
			exitCode: 4,
			stderr:   "[fibgpu] querying Colab Compute Units usage\nfibgpu: colab usage auth failure: failed to refresh credentials (invalid_grant)\n",
		},
		{
			name:     "fibgpu_http_401_runtime_proxy_exit4",
			exitCode: 4,
			stderr:   "[fibgpu] querying Colab sessions and status\nfibgpu: colab status failed (HTTP 401): runtime-proxy token is invalid\n",
		},
		{
			name:     "fibgpu_http_403_exit4",
			exitCode: 4,
			stderr:   "[fibgpu] querying Colab sessions and status\nfibgpu: colab status failed (HTTP 403): access denied\n",
		},
		{
			name:     "fibgpu_doctor_preflight_adc_scopes_exit4",
			exitCode: 4,
			stderr:   "[fibgpu] running 0-CU Colab preflight checks\nfibgpu: colab doctor preflight failed: adc_scopes\n",
		},
		{
			name:     "raw_cli_invalid_token_exit0",
			exitCode: 0,
			stderr:   "ERROR: invalid_token: token expired\n",
		},
	}

	runReq := config.RunRequest{
		Mode:    "single",
		N:       "1000",
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
		Format:  "bin",
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				ConfirmedCUOptIn: true,
			},
		},
	}

	for _, tc := range realAuthCases {
		t.Run(tc.name, func(t *testing.T) {
			var cmdErr error
			if tc.exitCode != 0 {
				cmdErr = errors.New("exit status 4")
			}

			// Status must return 401 ERR_COLAB_AUTH (never 500 ERR_RUNTIME_IO).
			svcStatus := colab.NewServiceWithOptions(colab.ServiceOptions{
				FibGPUBin: "FibGPU/build/fibgpu.exe",
				Runner:    stubRunner("", tc.stderr, tc.exitCode, cmdErr, nil),
			})
			_, err := svcStatus.Status(context.Background())
			if !errors.Is(err, colab.ErrColabAuth) {
				t.Fatalf("Status(%s) err = %v, want ErrColabAuth", tc.name, err)
			}
			var ce *colab.ColabError
			if !errors.As(err, &ce) || ce.Code != config.ErrColabAuth || ce.HTTPStatus != 401 {
				t.Fatalf("Status(%s) ColabError = %+v, want Code=ERR_COLAB_AUTH HTTPStatus=401", tc.name, ce)
			}

			// Usage must also map to 401 ERR_COLAB_AUTH.
			svcUsage := colab.NewServiceWithOptions(colab.ServiceOptions{
				FibGPUBin: "FibGPU/build/fibgpu.exe",
				Runner:    stubRunner("", tc.stderr, tc.exitCode, cmdErr, nil),
			})
			_, errUsage := svcUsage.Usage(context.Background())
			if !errors.Is(errUsage, colab.ErrColabAuth) {
				t.Fatalf("Usage(%s) err = %v, want ErrColabAuth", tc.name, errUsage)
			}

			// Run must classify as ERR_COLAB_AUTH.
			svcRun := colab.NewServiceWithOptions(colab.ServiceOptions{
				FibGPUBin: "FibGPU/build/fibgpu.exe",
				Runner:    stubRunner("", tc.stderr, tc.exitCode, cmdErr, nil),
			})
			runRes, _ := svcRun.Run(context.Background(), "job-auth", runReq, config.TargetColabCudaNTT, "", nil)
			if runRes.ErrorCode != config.ErrColabAuth {
				t.Fatalf("Run(%s) ErrorCode = %q, want ERR_COLAB_AUTH (msg=%q)", tc.name, runRes.ErrorCode, runRes.ErrorMessage)
			}

			// Bench must also return 401 ERR_COLAB_AUTH.
			svcBench := colab.NewServiceWithOptions(colab.ServiceOptions{
				FibGPUBin: "FibGPU/build/fibgpu.exe",
				Runner:    stubRunner("", tc.stderr, tc.exitCode, cmdErr, nil),
			})
			_, errBench := svcBench.Bench(context.Background(), "bench-auth", colab.BenchRequest{
				TargetID: config.TargetColabCudaNTT,
				Scales:   []string{"1000"},
				Warmup:   0,
				Runs:     1,
				FibGPU:   runReq.FibGPU,
			}, nil)
			if !errors.Is(errBench, colab.ErrColabAuth) {
				t.Fatalf("Bench(%s) err = %v, want ErrColabAuth", tc.name, errBench)
			}
		})
	}

	// Benign progress stderr at exit 0 must NOT trigger auth error.
	svcBenign := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"action":"status","sessions":[]}`,
			"[fibgpu] querying Colab sessions and status\n",
			0,
			nil,
			nil,
		),
	})
	stRes, err := svcBenign.Status(context.Background())
	if err != nil || len(stRes.Sessions) != 0 {
		t.Fatalf("benign Status = (%+v, %v), want empty sessions and nil err", stRes, err)
	}
}

func TestColabBenchDistributesCUDeltaAcrossScalesAndEnforcesD2(t *testing.T) {
	t.Parallel()

	// Multi-scale bench must not duplicate CUDelta across scales (sum == raw cu_delta).
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: stubRunner(
			`{"schema_version":2,"engine":"cuda-ntt","target":"colab","accelerator":"A100","warmup":1,"runs":3,"cu_before":100.0,"cu_after":98.5,"cu_delta":1.5,"results":[{"n":1000000,"verified":true,"compute_ms":{"min":10,"median":11,"p95":12,"max":13},"wall_ms":{"min":20,"median":21,"p95":22,"max":23}},{"n":10000000,"verified":true,"compute_ms":{"min":30,"median":31,"p95":32,"max":33},"wall_ms":{"min":40,"median":41,"p95":42,"max":43}}]}`,
			"",
			0,
			nil,
			nil,
		),
	})
	out, err := svc.Bench(context.Background(), "bench-multi", colab.BenchRequest{
		TargetID: config.TargetColabCudaNTT,
		Scales:   []string{"1000000", "10000000"},
		Warmup:   1,
		Runs:     3,
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				ConfirmedCUOptIn: true,
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("Bench multi-scale err = %v", err)
	}
	if out.CUDelta != 1.5 {
		t.Fatalf("Bench CUDelta = %v, want 1.5", out.CUDelta)
	}
	var sumEntryCU float64
	for _, sc := range out.Campaign.Scales {
		for _, e := range sc.Entries {
			sumEntryCU += e.CUDelta
		}
	}
	if sumEntryCU != 1.5 {
		t.Fatalf("sum of per-scale entry CUDelta = %v, want 1.5 (no double-counting)", sumEntryCU)
	}

	// D2 rules enforced in Service.Bench as well.
	_, errSlow := svc.Bench(context.Background(), "bench-slow", colab.BenchRequest{
		TargetID: config.TargetColabCudaCuFFT,
		Scales:   []string{"1000000"},
		Warmup:   1,
		Runs:     1,
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "T4",
				ConfirmedCUOptIn: true,
			},
		},
	}, nil)
	var ce *colab.ColabError
	if !errors.As(errSlow, &ce) || ce.Code != config.ErrSlowFP64 {
		t.Fatalf("T4 cuda-cufft without AllowSlowFP64 err = %v, want ERR_SLOW_FP64", errSlow)
	}

	_, errCPU := svc.Bench(context.Background(), "bench-cpu", colab.BenchRequest{
		TargetID: config.TargetColabCudaNTT,
		Scales:   []string{"1000000"},
		Warmup:   1,
		Runs:     1,
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "cpu",
				ConfirmedCUOptIn: true,
			},
		},
	}, nil)
	if !errors.As(errCPU, &ce) || ce.Code != config.ErrUsage {
		t.Fatalf("cpu + cuda-ntt err = %v, want ERR_USAGE", errCPU)
	}
}

func TestSessionSyncBackdatesFirstSeenForPreexistingSessions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	mon := colab.NewSessionMonitorWithClock(func() time.Time { return now })

	synced := mon.SyncFromStatus([]colab.ColabSession{
		{Name: "preexisting-a100", Accelerator: "A100", AgeSec: 3100},
	})
	if len(synced) != 1 || !synced[0].ProxyWarning || synced[0].AgeSec != 3100 {
		t.Fatalf("SyncFromStatus = %+v, want AgeSec=3100 ProxyWarning=true", synced)
	}

	// Subsequent CheckProxyWarnings() MUST preserve backdated age (>= 3100s) instead of resetting to 0.
	warnings := mon.CheckProxyWarnings()
	if len(warnings) != 1 || warnings[0].Name != "preexisting-a100" || warnings[0].AgeSec < 3100 {
		t.Fatalf("CheckProxyWarnings() = %+v, want preexisting-a100 with AgeSec >= 3100", warnings)
	}
}

func TestColabRunSetsExportFileIDWhenExportBinEnabled(t *testing.T) {
	t.Parallel()

	exportDir := t.TempDir()
	exportPath := filepath.Join(exportDir, "colab_cuda_ntt_job1.fibc")

	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibGPUBin: "FibGPU/build/fibgpu.exe",
		Runner: func(
			ctx context.Context,
			spec proc.CommandSpec,
			stdoutHandler func(io.Reader) error,
			stderrHandler func(io.Reader) error,
		) (proc.ExecResult, error) {
			if err := os.WriteFile(exportPath, []byte("FIBC-STUB"), 0o600); err != nil {
				return proc.ExecResult{ExitCode: 1}, err
			}
			if stdoutHandler != nil {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":2,"n":94,"bitlen":65,"num_limbs":2,"sha256":"4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc","sci":"1.974027e+19","verified":true,"challenge_primes_count":8,"cassini_ok":true,"doubling_ok":true,"compute_ms":1.0,"verify_ms":0.2,"wall_ms":10.0,"cu_delta":0.01}`))
			}
			return proc.ExecResult{ExitCode: 0, Duration: 10 * time.Millisecond}, nil
		},
	})

	res, err := svc.Run(context.Background(), "job1", config.RunRequest{
		Mode:      "single",
		N:         "94",
		Format:    "bin",
		ExportBin: true,
		FibGPU: &config.FibGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "A100",
				ConfirmedCUOptIn: true,
			},
		},
	}, config.TargetColabCudaNTT, exportPath, nil)
	if err != nil {
		t.Fatalf("Run returned err: %v", err)
	}
	if res.ExportFileID != "colab_cuda_ntt_job1.fibc" {
		t.Fatalf("ExportFileID = %q, want %q", res.ExportFileID, "colab_cuda_ntt_job1.fibc")
	}
}

func TestFibCPUGPUColabAdapterDisabledByDefault(t *testing.T) {
	t.Parallel()

	called := 0
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibCPUGPUBin: "FibCPUGPU/build/fibcpugpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			called++
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	checked := 0
	for _, target := range config.AllExtendedTargets() {
		if !config.IsFibCPUGPUColabTarget(target) {
			continue
		}
		checked++
		res, err := svc.Run(context.Background(), "job-sec", config.RunRequest{
			Mode:   "single",
			N:      "1000",
			Format: "none",
		}, target, "", nil)
		if !errors.Is(err, colab.ErrColabDisabled) || res.ErrorCode != config.ErrColabDisabled {
			t.Fatalf("Run(%s) without opt-in = (%+v, %v), want ERR_COLAB_DISABLED", target, res, err)
		}
		_, bErr := svc.Bench(context.Background(), "bench-sec", colab.BenchRequest{
			TargetID: target,
			Scales:   []string{"1000"},
			Warmup:   0,
			Runs:     1,
		}, nil)
		var ce *colab.ColabError
		if !errors.As(bErr, &ce) || (ce.Code != config.ErrColabDisabled && ce.Code != config.ErrUsage) {
			t.Fatalf("Bench(%s) without opt-in = %v, want ERR_COLAB_DISABLED/ERR_USAGE", target, bErr)
		}
	}
	if checked != 3 {
		t.Fatalf("checked %d FibCPUGPU Colab targets, want 3", checked)
	}
	if called != 0 {
		t.Fatalf("runner invoked %d times without opt-in, want 0", called)
	}
}

func TestFibCPUGPUColabDualDecodeV1AndV2(t *testing.T) {
	t.Parallel()

	var capturedArgs []string
	var capturedWorkDir string
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibCPUGPUBin: "FibCPUGPU/build/fibcpugpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			capturedArgs = append([]string(nil), spec.Args...)
			capturedWorkDir = spec.Dir
			if stdoutHandler != nil {
				if len(spec.Args) > 0 && spec.Args[0] == "bench" {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"command":"bench","warmup":1,"runs":2,"results":[{"n":1000000,"verified":true,"compute_ms":{"min":1.1,"median":1.2,"p95":1.3,"max":1.4},"wall_ms":{"min":10,"median":11,"p95":12,"max":13}}],"colab":{"cu_before":3790.10,"cu_after":3790.07,"cu_delta":0.03}}`))
				} else {
					_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"n":1000000,"engine":"hybrid","memory_mode":"c0-direct","bitlen":694242,"num_limbs":10848,"sha256":"deadbeef","sci":"1.953e+208987","verified":true,"step_check_ok":true,"tail_zero_ok":true,"compute_ms":42.5,"verify_ms":1.2,"wall_ms":1800.0,"colab":{"target":"hybrid","colab_gpu":"t4","vram_tier_remote":"C(0-direct)","cu_before":3790.33,"cu_after":3790.29,"cu_delta":0.04,"sessions_leaked":0}}`))
				}
			}
			return proc.ExecResult{ExitCode: 0, Duration: 2 * time.Second}, nil
		},
	})

	cpuW := 2
	maxCU := 0.25
	res, err := svc.Run(context.Background(), "job-hybrid", config.RunRequest{
		Mode:      "single",
		N:         "1000000",
		Format:    "sci",
		Precision: 12,
		FibCPUGPU: &config.FibCPUGPUOptions{
			Colab: &config.ColabRunOptions{
				Target:           "hybrid",
				ColabGPU:         "T4",
				ColabCPUWorkers:  &cpuW,
				RemoteBuild:      true,
				MaxCU:            &maxCU,
				ConfirmedCUOptIn: true,
			},
		},
	}, config.TargetHybridFibCPUGPU, "", nil)
	if err != nil {
		t.Fatalf("Hybrid Run error: %v", err)
	}
	joined := strings.Join(capturedArgs, " ")
	for _, want := range []string{"calc", "--target hybrid", "--colab-gpu t4", "--colab-cpu-workers 2", "--remote-build", "--max-cu 0.25", "--format none", "--precision 12", "--json 1000000"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("hybrid args %q missing %q", joined, want)
		}
	}
	if res.VRAMTier != "C(0-direct)" || res.CUDelta != 0.04 {
		t.Fatalf("Run decoded = (VRAMTier=%q, CUDelta=%v), want (C(0-direct), 0.04)", res.VRAMTier, res.CUDelta)
	}
	if res.Proof == nil || res.Proof.DoublingOK == nil || !*res.Proof.DoublingOK {
		t.Fatalf("Proof.DoublingOK = %+v, want true via step_check_ok && tail_zero_ok", res.Proof)
	}
	if capturedWorkDir != "" {
		t.Fatalf("expected empty Dir without RepoRoot, got %q", capturedWorkDir)
	}

	bOut, bErr := svc.Bench(context.Background(), "bench-cuda", colab.BenchRequest{
		TargetID: config.TargetColabFibCPUGPUCUDA,
		Scales:   []string{"1000000"},
		Warmup:   1,
		Runs:     2,
		FibCPUGPU: &config.FibCPUGPUOptions{
			Colab: &config.ColabRunOptions{
				Accelerator:      "L4",
				RemoteBuild:      true,
				ConfirmedCUOptIn: true,
			},
		},
	}, nil)
	if bErr != nil {
		t.Fatalf("Bench error: %v", bErr)
	}
	if bOut.CUDelta != 0.03 || bOut.CUBefore == nil || *bOut.CUBefore != 3790.10 {
		t.Fatalf("BenchOutput nested colab CU decode = %+v", bOut)
	}
}

func TestFibCPUGPUColabDoctorIdNameAndStopAllAborted(t *testing.T) {
	t.Parallel()

	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibCPUGPUBin: "FibCPUGPU/build/fibcpugpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			if len(spec.Args) >= 2 && spec.Args[1] == "doctor" {
				_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"command":"doctor","ok":true,"checks":[{"id":"adc_scopes","ok":true,"detail":"ok"},{"name":"remote_build_sources","ok":true,"detail":"ok"}]}`))
				return proc.ExecResult{ExitCode: 0}, nil
			}
			_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"command":"stop-all","stopped":[],"remaining":[],"aborted":true}`))
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	if _, err := svc.Doctor(context.Background(), true); err == nil {
		t.Fatal("Doctor with checkMCP=true on FibCPUGPU must fail")
	}
	doc, err := svc.Doctor(context.Background(), false)
	if err != nil || !doc.OK || len(doc.Checks) != 2 || doc.Checks[0].Name != "adc_scopes" || doc.Checks[1].Name != "remote_build_sources" {
		t.Fatalf("Doctor dual decode = (%+v, %v)", doc, err)
	}
	sa, sErr := svc.StopAll(context.Background())
	if sErr != nil || !sa.Aborted {
		t.Fatalf("StopAll aborted decode = (%+v, %v)", sa, sErr)
	}
}

func TestFibCPUGPUColabUpperToLowerAndRejectsTPU(t *testing.T) {
	t.Parallel()

	called := 0
	var lastArgs []string
	svc := colab.NewServiceWithOptions(colab.ServiceOptions{
		FibCPUGPUBin: "FibCPUGPU/build/fibcpugpu.exe",
		Runner: func(ctx context.Context, spec proc.CommandSpec, stdoutHandler func(io.Reader) error, stderrHandler func(io.Reader) error) (proc.ExecResult, error) {
			called++
			lastArgs = append([]string(nil), spec.Args...)
			_ = stdoutHandler(strings.NewReader(`{"schema_version":1,"n":94,"verified":true,"compute_ms":1,"wall_ms":1,"colab":{"cu_delta":0.01}}`))
			return proc.ExecResult{ExitCode: 0}, nil
		},
	})

	_, err := svc.Run(context.Background(), "job-l4", config.RunRequest{
		Mode: "single", N: "94", Format: "none",
		FibCPUGPU: &config.FibCPUGPUOptions{
			Colab: &config.ColabRunOptions{Accelerator: "L4", ConfirmedCUOptIn: true},
		},
	}, config.TargetColabFibCPUGPUCUDA, "", nil)
	if err != nil {
		t.Fatalf("L4->l4 failed: %v", err)
	}
	if !strings.Contains(strings.Join(lastArgs, " "), "--accelerator l4") {
		t.Fatalf("expected lowercase --accelerator l4, got %v", lastArgs)
	}

	callsBefore := called
	_, tpuErr := svc.Run(context.Background(), "job-tpu", config.RunRequest{
		Mode: "single", N: "94", Format: "none",
		FibCPUGPU: &config.FibCPUGPUOptions{
			Colab: &config.ColabRunOptions{Accelerator: "TPU", ConfirmedCUOptIn: true},
		},
	}, config.TargetColabFibCPUGPUCUDA, "", nil)
	if tpuErr == nil || called != callsBefore {
		t.Fatalf("TPU should be rejected pre-runner: err=%v called=%d/%d", tpuErr, called, callsBefore)
	}

	_, hyBenchErr := svc.Bench(context.Background(), "job-hb", colab.BenchRequest{
		TargetID: config.TargetHybridFibCPUGPU,
		Scales:   []string{"94"},
		FibCPUGPU: &config.FibCPUGPUOptions{
			Colab: &config.ColabRunOptions{ColabGPU: "T4", ConfirmedCUOptIn: true},
		},
	}, nil)
	if hyBenchErr == nil || called != callsBefore {
		t.Fatalf("hybrid bench must be rejected pre-runner: err=%v", hyBenchErr)
	}
}
