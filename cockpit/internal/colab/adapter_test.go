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
