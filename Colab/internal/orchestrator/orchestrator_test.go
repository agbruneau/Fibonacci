package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/bundle"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/remoteprobe"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

func TestExitNormalization(t *testing.T) {
	t.Parallel()

	fibcalcCases := []struct {
		remote int
		want   int
	}{
		{0, ExitOK},
		{1, ExitRuntimeIO},
		{2, ExitTimeout},
		{3, ExitVerifyFail},
		{4, ExitRuntimeIO},
		{130, ExitTimeout},
		{99, ExitRuntimeIO},
	}
	for _, tc := range fibcalcCases {
		if got := NormalizeFibcalcExit(tc.remote); got != tc.want {
			t.Errorf("NormalizeFibcalcExit(%d) = %d, want %d", tc.remote, got, tc.want)
		}
	}

	fibtitanCases := []struct {
		remote int
		want   int
	}{
		{0, ExitOK},
		{2, ExitRuntimeIO},
		{3, ExitVerifyFail},
		{4, ExitRuntimeIO},
		{5, ExitTimeout},
		{77, ExitRuntimeIO},
	}
	for _, tc := range fibtitanCases {
		if got := NormalizeFibtitanExit(tc.remote); got != tc.want {
			t.Errorf("NormalizeFibtitanExit(%d) = %d, want %d", tc.remote, got, tc.want)
		}
	}

	if NormalizeColabCLIExit(0) != ExitOK || NormalizeColabCLIExit(1) != ExitRuntimeIO {
		t.Error("unexpected NormalizeColabCLIExit mapping")
	}
	if ExitCodeOf(nil) != ExitOK {
		t.Error("ExitCodeOf(nil) != ExitOK")
	}
	if ExitCodeOf(context.DeadlineExceeded) != ExitTimeout {
		t.Error("ExitCodeOf(DeadlineExceeded) != ExitTimeout")
	}
	if ExitCodeOf(budget.ErrConsentRequired) != ExitUsage {
		t.Error("ExitCodeOf(ErrConsentRequired) != ExitUsage")
	}
	if ExitCodeOf(WithExitCode(ExitVerifyFail, errors.New("bad"))) != ExitVerifyFail {
		t.Error("ExitCodeOf(WithExitCode(3)) != 3")
	}
	if ExitCodeOf(errors.New("io fail")) != ExitRuntimeIO {
		t.Error("ExitCodeOf(generic) != ExitRuntimeIO")
	}
	if (&ExitError{}).Error() != "" || (*ExitError)(nil).Unwrap() != nil {
		t.Error("nil ExitError helpers unexpected")
	}
}

func TestAuthCheckPlanAndSessionFlows(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store, err := colabcli.NewLeaseStore(filepath.Join(dir, "leases.json"))
	if err != nil {
		t.Fatal(err)
	}
	if uErr := store.Upsert(colabcli.LeaseRecord{SessionName: "fc-old", Endpoint: "m-s-orphan", GPUTier: "L4"}); uErr != nil {
		t.Fatal(uErr)
	}

	fc := colabcli.NewFakeClient()
	fc.Active = []colabcli.SessionInfo{
		{Name: "?", Endpoint: "m-s-orphan", Hardware: "L4", Shape: "STANDARD", Variant: "GPU"},
		{Name: "?", Endpoint: "m-s-external", Hardware: "T4", Shape: "STANDARD", Variant: "GPU"},
	}
	orch := New(Config{Client: fc, LeaseStore: store, AuthMode: "adc"})

	// Healthy AuthCheck detects tracked orphan m-s-orphan (ignores m-s-external).
	authRep, err := orch.AuthCheck(t.Context())
	if err != nil || !authRep.OK || len(authRep.OrphanSessions) != 1 || authRep.OrphanSessions[0].Endpoint != "m-s-orphan" {
		t.Fatalf("AuthCheck = (%+v, %v)", authRep, err)
	}

	// Missing ADC scope fails with ExitRuntimeIO and remediation hint.
	fc.WhoAmIRes.Scopes = []string{"openid"}
	missingRep, err := orch.AuthCheck(t.Context())
	if ExitCodeOf(err) != ExitRuntimeIO || missingRep.OK || missingRep.RemediationHint == "" {
		t.Fatalf("AuthCheck missing scopes = (%+v, %v)", missingRep, err)
	}
	fc.WhoAmIRes.Scopes = requiredADCScopes

	// 0-CU Plan.
	planRep, err := orch.Plan(PlanRequest{N: 10_000_000_000, ProfileName: "L4", Mode: "cross-verify"})
	if err != nil || !planRep.Feasible || planRep.Regime != "R2" || !planRep.BurnRateMeasured {
		t.Fatalf("Plan(10B, L4) = (%+v, %v)", planRep, err)
	}
	if _, pErr := orch.Plan(PlanRequest{N: 2_000_000_000_000, ProfileName: "A100-80", Mode: "gpu"}); ExitCodeOf(pErr) != ExitRuntimeIO {
		t.Errorf("Plan(2T) exit = %d, want 4", ExitCodeOf(pErr))
	}

	// SessionUp, Status, URL, and Stop (--orphans, -s, --all).
	upRep, err := orch.SessionUp(t.Context(), SessionUpRequest{
		SessionName: "fc-dev",
		GPUTier:     "L4",
		YesSpendCU:  true,
		MaxCU:       1.0,
		TTL:         10 * time.Minute,
	})
	if err != nil || !upRep.OK || upRep.Session != "fc-dev" {
		t.Fatalf("SessionUp = (%+v, %v)", upRep, err)
	}
	stRep, err := orch.SessionStatus(t.Context(), "fc-dev")
	if err != nil || !stRep.OK || len(stRep.Sessions) != 1 {
		t.Fatalf("SessionStatus(fc-dev) = (%+v, %v)", stRep, err)
	}
	allSt, err := orch.SessionStatus(t.Context(), "")
	if err != nil || !allSt.OK || len(allSt.Sessions) != 3 {
		t.Fatalf("SessionStatus(all) = (%+v, %v)", allSt, err)
	}
	urlRep, err := orch.SessionURL(t.Context(), "fc-dev")
	if err != nil || !urlRep.OK || !strings.HasPrefix(urlRep.URL, "https://") {
		t.Fatalf("SessionURL = (%+v, %v)", urlRep, err)
	}

	// Stop --orphans stops tracked m-s-orphan + fc-dev (not m-s-external).
	stopOrph, err := orch.Stop(t.Context(), StopRequest{Orphans: true})
	if err != nil || !stopOrph.OK || len(stopOrph.StoppedSessions) != 2 {
		t.Fatalf("Stop --orphans = (%+v, %v)", stopOrph, err)
	}
	// Stop --all stops remaining m-s-external.
	stopAll, err := orch.Stop(t.Context(), StopRequest{All: true})
	if err != nil || !stopAll.OK || len(stopAll.StoppedSessions) != 1 {
		t.Fatalf("Stop --all = (%+v, %v)", stopAll, err)
	}
	if _, err := orch.Stop(t.Context(), StopRequest{}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Stop empty args exit = %d, want 2", ExitCodeOf(err))
	}
}

func TestProbeFallbackTierAndTeardownOnError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store, _ := colabcli.NewLeaseStore(filepath.Join(dir, "leases.json"))
	fc := colabcli.NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	// First allocation (A100) returns HTTP 400 quota -> falls back to L4.
	fc.NewErrQueue = []error{colabcli.ErrQuotaUnavailable, nil}

	var stderr bytes.Buffer
	orch := New(Config{Client: fc, LeaseStore: store, Stderr: &stderr})

	rep, err := orch.Probe(t.Context(), ProbeRequest{
		GPUTier:      "A100",
		FallbackTier: true,
		YesSpendCU:   true,
		MaxCU:        1.0,
		Timeout:      2 * time.Minute,
	})
	if err != nil || !rep.OK || rep.GPUTier != "L4" || !rep.SessionStopped || !rep.ToolchainReady {
		t.Fatalf("Probe fallback = (%+v, %v)", rep, err)
	}

	// Missing --yes-spend-cu rejected in ExitUsage without allocating.
	if _, pErr := orch.Probe(t.Context(), ProbeRequest{GPUTier: "L4", MaxCU: 1.0}); ExitCodeOf(pErr) != ExitUsage {
		t.Errorf("Probe without consent exit = %d, want 2", ExitCodeOf(pErr))
	}

	// Unsafe FUSE /tmp fails probe and still guarantees teardown.
	fc.ExecHandler = func(_ context.Context, _ string, spec colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		if spec.Op == "probe" {
			raw, _ := json.Marshal(map[string]any{"tmp_fs_type": "fuse", "dev_shm_bytes": 1024})
			return &colabcli.AgentResponse{RC: 0, DataJSON: raw}, nil
		}
		return &colabcli.AgentResponse{RC: 0}, nil
	}
	badRep, err := orch.Probe(t.Context(), ProbeRequest{
		GPUTier:    "L4",
		YesSpendCU: true,
		MaxCU:      1.0,
		Timeout:    2 * time.Minute,
	})
	if ExitCodeOf(err) != ExitRuntimeIO || !badRep.SessionStopped {
		t.Fatalf("Probe unsafe FS = (%+v, %v); expected ExitRuntimeIO + SessionStopped=true", badRep, err)
	}
}

func TestSSHFallbackToExecAndSelfTestFallbackCPU(t *testing.T) {
	t.Parallel()

	fc := colabcli.NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	fc.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return nil, colabcli.ErrRateLimited
	}
	execCalls := 0
	fc.ExecHandler = func(_ context.Context, _ string, spec colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		execCalls++
		if spec.Op == "exec" {
			joined := strings.Join(spec.Argv, " ")
			if strings.Contains(joined, "test -x") {
				return &colabcli.AgentResponse{RC: 1}, nil
			}
			if strings.Contains(joined, "engines/cuda") {
				return &colabcli.AgentResponse{RC: 2, Stderr: "nvcc warning treated as error"}, nil
			}
			return &colabcli.AgentResponse{RC: 0, Stdout: "ok"}, nil
		}
		return &colabcli.AgentResponse{RC: 0}, nil
	}

	orch := New(Config{Client: fc})
	res, tr, err := orch.execRemote(t.Context(), "fc-1", []string{"echo", "hi"}, "ssh")
	if err != nil || tr != "exec" || res.Stdout != "ok" || execCalls == 0 {
		t.Fatalf("SSH->exec fallback failed: res=%+v tr=%s err=%v", res, tr, err)
	}

	// Verify CUDA build failure triggers ExitRuntimeIO without --fallback-cpu,
	// and falls back cleanly to fibtitan-cpu with --fallback-cpu.
	tarPath := filepath.Join(t.TempDir(), "engines.tar.gz")
	_ = os.WriteFile(tarPath, []byte("stub"), 0o600)
	dp := &deployedPaths{CacheRoot: "/content/fibcolab/cache/abc", WorkerDir: "/content/fibcolab/cache/abc/build", Transport: "exec"}
	if _, bErr := orch.buildRemoteNativeWorker(t.Context(), "fc-1", tarPath, dp, nil, true, false); ExitCodeOf(bErr) != ExitRuntimeIO {
		t.Errorf("CUDA build failure without --fallback-cpu exit = %d, want 4", ExitCodeOf(bErr))
	}
	eng, err := orch.buildRemoteNativeWorker(t.Context(), "fc-1", tarPath, dp, nil, true, true)
	if err != nil || eng != "cpu" {
		t.Errorf("CUDA build failure with --fallback-cpu = (%q, %v), want (cpu, nil)", eng, err)
	}
}

func TestRunPreFlightGuardrails(t *testing.T) {
	t.Parallel()

	orch := New(Config{Client: colabcli.NewFakeClient()})
	// Pull limit exceeded rejected in ExitUsage at 0 CU.
	if _, err := orch.Run(t.Context(), RunRequest{
		N:            1_000_000_000, // ~82.76 MiB > 64 MiB default
		Mode:         "gpu",
		GPUTier:      "L4",
		YesSpendCU:   true,
		MaxCU:        1.0,
		PullFIBCPath: filepath.Join(t.TempDir(), "out.fibc"),
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("PullFIBC > 64M exit = %d, want 2", ExitCodeOf(err))
	}

	// Missing --yes-spend-cu rejected in ExitUsage at 0 CU.
	if _, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
		N:       1_000_000,
		GPUTier: "L4",
		MaxCU:   1.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("CrossVerify without consent exit = %d, want 2", ExitCodeOf(err))
	}

	// Critical stop failure logs exact manual remediation command.
	fc := colabcli.NewFakeClient()
	fc.StopErrQueue = []error{errors.New("down"), errors.New("down")}
	var errBuf bytes.Buffer
	lease := &SessionLease{
		Client:      fc,
		AuthMode:    "adc",
		SessionName: "fc-stuck",
		Endpoint:    "m-s-stuck",
		Stderr:      &errBuf,
		Purged:      true,
	}
	lease.Release()
	if !strings.Contains(errBuf.String(), "colab --auth=adc stop -s m-s-stuck") {
		t.Errorf("expected manual stop remediation hint, got: %s", errBuf.String())
	}

	// Verify report.ProofRemoteCertConsistent type link sanity.
	if report.ProofRank(report.ProofRemoteCertConsistent) != 1 {
		t.Error("unexpected ProofRank")
	}

	// Exercise remoteCommandError, shredRemoteDir, clamped helpers, and NewDefault.
	if ExitCodeOf(remoteCommandError("fibcalc", 2, strings.Repeat("e", 500))) != ExitTimeout {
		t.Error("expected fibcalc exit 2 -> ExitTimeout")
	}
	if ExitCodeOf(remoteCommandError("fibtitan", 3, "verify fail")) != ExitVerifyFail {
		t.Error("expected fibtitan exit 3 -> ExitVerifyFail")
	}
	if ExitCodeOf(remoteCommandError("colab", 1, "net err")) != ExitRuntimeIO {
		t.Error("expected colab exit 1 -> ExitRuntimeIO")
	}
	orch.shredRemoteDir(t.Context(), "fc-1", "/dev/shm/fibcolab-test", "")
	orch.shredRemoteDir(t.Context(), "fc-1", "", "")
	if clampedSecondsToDuration(999_999) != budget.MaxSyncTimeout {
		t.Error("clampedSecondsToDuration did not clamp")
	}
	if durationToUint64Seconds(-time.Second) != 0 {
		t.Error("durationToUint64Seconds negative != 0")
	}
	if clampUint64ToInt64(^uint64(0)) <= 0 {
		t.Error("clampUint64ToInt64 overflow failed")
	}
}

func TestPostBuildCUDASelfTestAndNewDefault(t *testing.T) {
	t.Setenv("FIBCOLAB_COLAB_BIN", "/usr/bin/colab")
	defOrch, err := NewDefault(t.Context(), DefaultConfig{
		AuthMode:       "adc",
		LeaseFile:      filepath.Join(t.TempDir(), "leases.json"),
		EphemeralState: true,
	})
	if err != nil || defOrch == nil || defOrch.Client == nil {
		t.Fatalf("NewDefault failed: %v", err)
	}

	// Test post-build CUDA 1M self-test: match, mismatch, and exec failure.
	fc := colabcli.NewFakeClient()
	cudaSci := "1.953282128707757731632014947596256e+208987"
	inprocSci := cudaSci
	fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		switch {
		case strings.Contains(joined, "test -x"):
			return &colabcli.ExecResult{ExitCode: 0}, nil
		case strings.Contains(joined, "--engine cuda"):
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"` + cudaSci + `"}`}, nil
		case strings.Contains(joined, "--engine inproc"):
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"` + inprocSci + `"}`}, nil
		default:
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
	}
	orch := New(Config{Client: fc})
	dp := &deployedPaths{
		CacheRoot:    "/content/fibcolab/cache/abc",
		FibtitanPath: "/content/fibcolab/cache/abc/bin/fibtitan",
		WorkerDir:    "/content/fibcolab/cache/abc/build",
		Transport:    "ssh",
	}
	if sErr := orch.buildAndTestRemoteCUDA(t.Context(), "fc-1", dp, nil); sErr != nil {
		t.Fatalf("buildAndTestRemoteCUDA match failed: %v", sErr)
	}

	cudaSci = "9.999999e+208987"
	if sErr := orch.runPostBuildCUDASelfTest(t.Context(), "fc-1", dp, nil); ExitCodeOf(sErr) != ExitVerifyFail {
		t.Errorf("self-test mismatch exit = %d, want 3", ExitCodeOf(sErr))
	}

	fc.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 4, Stderr: "cuda init fail"}, nil
	}
	if sErr := orch.runPostBuildCUDASelfTest(t.Context(), "fc-1", dp, nil); ExitCodeOf(sErr) != ExitVerifyFail {
		t.Errorf("self-test rc=4 exit = %d, want 3", ExitCodeOf(sErr))
	}
}

func TestOrchestratorErrorPathsAndHelpers(t *testing.T) {
	t.Parallel()

	// profileForTier & liveRAMForFibcalc
	for tier, want := range map[string]string{
		"none": "CPU",
		"A100": "A100-80",
		"H100": "H100-80",
		"G4":   "G4-96",
		"L4":   "L4",
	} {
		if got := profileForTier(tier); got != want {
			t.Errorf("profileForTier(%q) = %q, want %q", tier, got, want)
		}
	}
	if liveRAMForFibcalc(nil) != 0 {
		t.Error("liveRAMForFibcalc(nil) != 0")
	}

	// AuthCheck error branches: Version fail, WhoAmI fail, Sessions fail.
	fc := colabcli.NewFakeClient()
	fc.VersionErr = colabcli.ErrTransport
	orch := New(Config{Client: fc, AuthMode: "adc"})
	if _, aErr := orch.AuthCheck(t.Context()); ExitCodeOf(aErr) != ExitRuntimeIO {
		t.Errorf("AuthCheck VersionErr exit = %d, want 4", ExitCodeOf(aErr))
	}
	fc.VersionErr = nil
	fc.WhoAmIErr = colabcli.ErrAuthRequired
	if rep, aErr := orch.AuthCheck(t.Context()); ExitCodeOf(aErr) != ExitRuntimeIO || rep.RemediationHint == "" {
		t.Errorf("AuthCheck WhoAmIErr = (%+v, %v)", rep, aErr)
	}
	fc.WhoAmIErr = nil
	fc.SessionsErr = colabcli.ErrTransport
	if _, aErr := orch.AuthCheck(t.Context()); ExitCodeOf(aErr) != ExitRuntimeIO {
		t.Errorf("AuthCheck SessionsErr exit = %d, want 4", ExitCodeOf(aErr))
	}

	// Session error branches: SessionUp bad budget, Status fail, Sessions fail, URL fail, Stop partial fail, Stop orphans without LeaseStore.
	fc2 := colabcli.NewFakeClient()
	fc2.Active = []colabcli.SessionInfo{{Name: "fc-orph", Endpoint: "m-s-o1"}}
	fc2.URLErr = colabcli.ErrSessionNotFound
	orch2 := New(Config{Client: fc2})
	if _, uErr := orch2.SessionUp(t.Context(), SessionUpRequest{GPUTier: "L4"}); ExitCodeOf(uErr) != ExitUsage {
		t.Errorf("SessionUp without consent exit = %d, want 2", ExitCodeOf(uErr))
	}
	if _, sErr := orch2.SessionStatus(t.Context(), "missing"); ExitCodeOf(sErr) != ExitRuntimeIO {
		t.Errorf("SessionStatus missing exit = %d, want 4", ExitCodeOf(sErr))
	}
	if _, uErr := orch2.SessionURL(t.Context(), "missing"); ExitCodeOf(uErr) != ExitRuntimeIO {
		t.Errorf("SessionURL fail exit = %d, want 4", ExitCodeOf(uErr))
	}
	// Stop --orphans without LeaseStore uses fc- prefix fallback.
	if stRep, sErr := orch2.Stop(t.Context(), StopRequest{Orphans: true}); sErr != nil || len(stRep.StoppedSessions) != 1 {
		t.Errorf("Stop --orphans no store = (%+v, %v)", stRep, sErr)
	}
	fc2.StopErrQueue = []error{colabcli.ErrTransport}
	if stRep, sErr := orch2.Stop(t.Context(), StopRequest{Session: "m-s-fail"}); ExitCodeOf(sErr) != ExitRuntimeIO || len(stRep.FailedSessions) != 1 {
		t.Errorf("Stop failure = (%+v, %v)", stRep, sErr)
	}
	fc2.SessionsErr = colabcli.ErrTransport
	if _, sErr := orch2.SessionStatus(t.Context(), ""); ExitCodeOf(sErr) != ExitRuntimeIO {
		t.Errorf("SessionStatus list err exit = %d, want 4", ExitCodeOf(sErr))
	}
	if _, sErr := orch2.Stop(t.Context(), StopRequest{All: true}); ExitCodeOf(sErr) != ExitRuntimeIO {
		t.Errorf("Stop --all SessionsErr exit = %d, want 4", ExitCodeOf(sErr))
	}

	// acquireLease ReuseExisting attaches to existing session without NewSession.
	fc3 := colabcli.NewFakeClient()
	fc3.Active = []colabcli.SessionInfo{{Name: "fc-reuse", Endpoint: "m-s-reuse", Hardware: "L4"}}
	orch3 := New(Config{Client: fc3})
	reused, rErr := orch3.acquireLease(t.Context(), AcquireLeaseOptions{SessionName: "fc-reuse", GPUTier: "L4", ReuseExisting: true, KeepSession: true})
	if rErr != nil || reused.Endpoint != "m-s-reuse" {
		t.Fatalf("acquireLease ReuseExisting = (%+v, %v)", reused, rErr)
	}
	reused.Release()

	// Local verification error branches & readBoundedFile limit & defaultLocalExec errors.
	badRunner := func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return `{"verified":false,"status":"BAD"}`, "bad", 0, nil
	}
	orchBad := New(Config{Client: fc3, LocalRunner: badRunner})
	if _, vErr := orchBad.verifyLocalCert(t.Context(), "fibtitan", "cert.json", "local.pub"); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyLocalCert verified=false exit = %d, want 3", ExitCodeOf(vErr))
	}
	if _, vErr := orchBad.verifyLocalFIBC(t.Context(), "fibtitan", "a.fibc", 16, "16M", "deadbeef"); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyLocalFIBC BAD exit = %d, want 3", ExitCodeOf(vErr))
	}
	if _, cErr := orchBad.compareLocalCerts(t.Context(), "fibcalc", "c.json", "g.json", "local.pub"); ExitCodeOf(cErr) != ExitVerifyFail {
		t.Errorf("compareLocalCerts no MATCH exit = %d, want 3", ExitCodeOf(cErr))
	}
	if _, _, _, lErr := loadCrossVerifyCertPair(filepath.Join(t.TempDir(), "missing"), "g.json"); ExitCodeOf(lErr) != ExitVerifyFail {
		t.Errorf("loadCrossVerifyCertPair missing exit = %d, want 3", ExitCodeOf(lErr))
	}

	bigFile := filepath.Join(t.TempDir(), "big.txt")
	if wErr := os.WriteFile(bigFile, bytes.Repeat([]byte("a"), 128), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if _, rbErr := readBoundedFile(bigFile, 16); rbErr == nil {
		t.Error("expected readBoundedFile overflow error")
	}
	if _, _, rc, dErr := defaultLocalExec(t.Context(), "go", []string{"nonexistent-cmd-xyz"}); dErr != nil || rc == 0 {
		t.Errorf("defaultLocalExec bad arg rc=%d err=%v", rc, dErr)
	}
	if _, _, rc, dErr := defaultLocalExec(t.Context(), filepath.Join(t.TempDir(), "missing-bin"), nil); dErr == nil || rc != -1 {
		t.Errorf("defaultLocalExec missing bin rc=%d err=%v", rc, dErr)
	}

	// writeRemoteSecret error & rc != 0.
	fc4 := colabcli.NewFakeClient()
	fc4.ExecHandler = func(_ context.Context, _ string, _ colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		return &colabcli.AgentResponse{RC: 2, Error: "bad path"}, nil
	}
	orch4 := New(Config{Client: fc4})
	if wErr := orch4.writeRemoteSecret(t.Context(), "fc-1", "/tmp/bad", []byte("x")); ExitCodeOf(wErr) != ExitRuntimeIO {
		t.Errorf("writeRemoteSecret rc=2 exit = %d, want 4", ExitCodeOf(wErr))
	}
	if _, pErr := orch4.probeExtraVM(t.Context(), "fc-1", ""); ExitCodeOf(pErr) != ExitRuntimeIO {
		t.Errorf("probeExtraVM rc=2 exit = %d, want 4", ExitCodeOf(pErr))
	}

	// verifyRemoteFIBCAndUnlink parse/status error branches.
	fc5 := colabcli.NewFakeClient()
	fc5.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"verified":false,"status":"MISMATCH"}`}, nil
	}
	orch5 := New(Config{Client: fc5})
	dp5 := &deployedPaths{FibtitanPath: "/content/fibtitan", Transport: "ssh"}
	if _, vErr := orch5.verifyRemoteFIBCAndUnlink(t.Context(), "fc-1", dp5, "/tmp/x.fibc", 16, "16M", true); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyRemoteFIBCAndUnlink mismatch exit = %d, want 3", ExitCodeOf(vErr))
	}
	fc5.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 3, Stderr: "corrupt fibc"}, nil
	}
	if _, vErr := orch5.verifyRemoteFIBCAndUnlink(t.Context(), "fc-1", dp5, "/tmp/x.fibc", 16, "16M", false); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyRemoteFIBCAndUnlink rc=3 exit = %d, want 3", ExitCodeOf(vErr))
	}

	// Cover Run and CrossVerify remote command failure -> shred + teardown + normalized exit code.
	fcFailRun := colabcli.NewFakeClient()
	fcFailRun.LocalRootDir = t.TempDir()
	fcFailRun.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) > 0 && (argv[0] == "mkdir" || argv[0] == "chmod") {
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
		if len(argv) > 0 && argv[0] == "test" {
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
		return &colabcli.ExecResult{ExitCode: 2, Stderr: "timeout reached"}, nil
	}
	stubLinux := func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
		dir := opts.StagingDir
		_ = os.MkdirAll(dir, 0o700)
		stub := filepath.Join(dir, "stub")
		_ = os.WriteFile(stub, []byte("x"), 0o600)
		return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, BundleSHA256: "abcdef0123456789"}, nil
	}
	stubHost := func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
		return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
	}
	orchFail := New(Config{
		Client:       fcFailRun,
		BuildLinuxFn: stubLinux,
		BuildHostFn:  stubHost,
	})
	failRunRep, fErr := orchFail.Run(t.Context(), RunRequest{
		N: 1000, Mode: "cpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 0.5, Timeout: 3 * time.Minute,
	})
	if ExitCodeOf(fErr) != ExitTimeout || !failRunRep.SessionStopped {
		t.Errorf("Run cpu rc=2 -> want ExitTimeout + SessionStopped, got exit=%d stopped=%t", ExitCodeOf(fErr), failRunRep.SessionStopped)
	}
	failXRep, xErr := orchFail.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "L4", YesSpendCU: true, MaxCU: 0.5, Timeout: 3 * time.Minute,
	})
	if ExitCodeOf(xErr) != ExitTimeout || !failXRep.SessionStopped {
		t.Errorf("CrossVerify cpu rc=2 -> want ExitTimeout + SessionStopped, got exit=%d stopped=%t", ExitCodeOf(xErr), failXRep.SessionStopped)
	}

	// Cover BuildLinuxFn error before VM allocation (0 sessions allocated).
	orchBuildFail := New(Config{
		Client: colabcli.NewFakeClient(),
		BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
			return nil, errors.New("compile error")
		},
	})
	if _, bErr := orchBuildFail.Run(t.Context(), RunRequest{N: 1000, Mode: "gpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 0.5}); ExitCodeOf(bErr) != ExitRuntimeIO {
		t.Errorf("Run build fail exit = %d, want 4", ExitCodeOf(bErr))
	}
	if _, bErr := orchBuildFail.CrossVerify(t.Context(), CrossVerifyRequest{N: 1000, GPUTier: "L4", YesSpendCU: true, MaxCU: 0.5}); ExitCodeOf(bErr) != ExitRuntimeIO {
		t.Errorf("CrossVerify build fail exit = %d, want 4", ExitCodeOf(bErr))
	}
}

func TestSSHProviderPlanProbeRunAndExitSentinels(t *testing.T) {
	t.Parallel()

	// All USD FinOps, SSH config, and arch sentinels map to ExitUsage (2).
	for _, sentinel := range []error{
		budget.ErrUSDConsentRequired,
		budget.ErrInvalidHourlyRateUSD,
		budget.ErrInvalidMaxUSD,
		budget.ErrInvalidSSHTimeout,
		budget.ErrUSDBudgetExceeded,
		colabcli.ErrInvalidSSHConfig,
		bundle.ErrUnsupportedArch,
	} {
		if got := ExitCodeOf(sentinel); got != ExitUsage {
			t.Errorf("ExitCodeOf(%v) = %d, want %d", sentinel, got, ExitUsage)
		}
	}

	// NewDefault validation for invalid provider and SSH config.
	if _, err := NewDefault(t.Context(), DefaultConfig{Provider: "tpu"}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("NewDefault(provider=tpu) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := NewDefault(t.Context(), DefaultConfig{
		Provider:  ProviderSSH,
		SSHHost:   "-oProxyCommand=id",
		SSHUser:   "ubuntu",
		LeaseFile: filepath.Join(t.TempDir(), "leases.json"),
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("NewDefault(ssh bad host) exit = %d, want 2", ExitCodeOf(err))
	}

	// NewDefault valid SSH wiring with dummy local key & ssh stub.
	tmpSSH := t.TempDir()
	keyPath := filepath.Join(tmpSSH, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("dummy-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	sshBin := filepath.Join(tmpSSH, "ssh-stub")
	if err := os.WriteFile(sshBin, []byte("stub"), 0o700); err != nil {
		t.Fatal(err)
	}
	sshOrch, err := NewDefault(t.Context(), DefaultConfig{
		Provider:      ProviderSSH,
		SSHBin:        sshBin,
		SSHHost:       "10.0.0.42",
		SSHPort:       2222,
		SSHUser:       "ubuntu",
		SSHKeyPath:    keyPath,
		RemoteWorkDir: "/var/tmp/fibcolab",
		LeaseFile:     filepath.Join(tmpSSH, "leases.json"),
	})
	if err != nil || sshOrch == nil || sshOrch.Provider != ProviderSSH || sshOrch.SSHHost != "10.0.0.42" {
		t.Fatalf("NewDefault(ssh) = (%+v, %v)", sshOrch, err)
	}

	// Offline SSH Plan allows N=4390B (> 2T Colab cap) and computes EstimatedMaxUSD.
	planRep, err := sshOrch.Plan(PlanRequest{
		N:             4_390_000_000_000,
		Provider:      ProviderSSH,
		ProfileName:   "A100-80",
		Mode:          "gpu",
		HourlyRateUSD: 2.50,
		WorkFreeBytes: 2_000_000_000_000,
		RAMAvailBytes: 256_000_000_000,
	})
	if err != nil || !planRep.Feasible || planRep.Provider != ProviderSSH || planRep.EstimatedMaxUSD <= 0 {
		t.Fatalf("SSH Plan(4390B) = (%+v, %v)", planRep, err)
	}

	// SSH Probe on aarch64 with buffered_fadvise warning + TeardownNotice.
	fc := colabcli.NewFakeClient()
	fc.Provider = ProviderSSH
	fc.RemoteArch = "aarch64"
	fc.WorkFSType = "ext4"
	fc.WorkFreeBytes = 200 << 30
	fc.LocalRootDir = t.TempDir()
	fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, "doctor") {
			return &colabcli.ExecResult{
				ExitCode: 0,
				Stdout:   `{"ram_total_bytes":68719476736,"ram_avail_bytes":64000000000,"io_backend_mode":"buffered_fadvise","punch_hole_ok":true,"io_uring_ok":false}`,
			}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	var errBuf bytes.Buffer
	store, _ := colabcli.NewLeaseStore(filepath.Join(t.TempDir(), "leases.json"))
	orch := New(Config{
		Client:        fc,
		LeaseStore:    store,
		Provider:      ProviderSSH,
		RemoteWorkDir: "/var/tmp/fibcolab",
		SSHHost:       "10.0.0.42",
		Stderr:        &errBuf,
		BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
			if opts.TargetArch != "arm64" {
				return nil, errors.New("expected arm64 cross-build target for aarch64 remote")
			}
			dir := opts.StagingDir
			_ = os.MkdirAll(dir, 0o700)
			stub := filepath.Join(dir, "stub")
			_ = os.WriteFile(stub, []byte("x"), 0o600)
			return &bundle.LinuxArtifacts{FibtitanPath: stub, FibcalcPath: stub, TargetArch: opts.TargetArch, BundleSHA256: "arm64deadbeef0123"}, nil
		},
		BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
			return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
		},
	})

	// Missing --yes-spend-usd rejected in ExitUsage at 0 SSH calls.
	if _, pErr := orch.Probe(t.Context(), ProbeRequest{Provider: ProviderSSH, HourlyRateUSD: 1.5, MaxUSD: 2.0}); ExitCodeOf(pErr) != ExitUsage {
		t.Errorf("SSH Probe without consent exit = %d, want 2", ExitCodeOf(pErr))
	}

	probeRep, err := orch.Probe(t.Context(), ProbeRequest{
		Provider:      ProviderSSH,
		YesSpendUSD:   true,
		HourlyRateUSD: 1.50,
		MaxUSD:        5.0,
		Timeout:       5 * time.Minute,
	})
	if err != nil || !probeRep.OK || probeRep.RemoteArch != "aarch64" || probeRep.WorkDir != "/var/tmp/fibcolab" || probeRep.WorkFSType != "ext4" || !probeRep.ToolchainReady || probeRep.TeardownNotice == "" {
		t.Fatalf("SSH Probe aarch64 = (%+v, %v)", probeRep, err)
	}

	// Unsafe WorkFSType (vfat) rejected fail-closed with TeardownNotice preserved.
	fc.WorkFSType = "vfat"
	badProbe, err := orch.Probe(t.Context(), ProbeRequest{
		Provider:      ProviderSSH,
		YesSpendUSD:   true,
		HourlyRateUSD: 1.50,
		MaxUSD:        5.0,
		Timeout:       5 * time.Minute,
	})
	if ExitCodeOf(err) != ExitRuntimeIO || badProbe == nil || badProbe.TeardownNotice == "" {
		t.Fatalf("SSH Probe vfat = (%+v, %v), want ExitRuntimeIO + TeardownNotice", badProbe, err)
	}
	fc.WorkFSType = "ext4"

	// SSH Run failure with checkpointing preserves <work_dir>/<run_id>/ckpt while shredding /dev/shm and purging spill.
	vmRoot := t.TempDir()
	fc.LocalRootDir = vmRoot
	var capturedRunDir string
	fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) > 0 && argv[0] == "mkdir" {
			for _, a := range argv[1:] {
				if !strings.HasPrefix(a, "-") {
					_ = os.MkdirAll(fc.MapRemotePath(a), 0o700)
					if strings.HasSuffix(a, "/ckpt") {
						capturedRunDir = strings.TrimSuffix(a, "/ckpt")
						_ = os.WriteFile(filepath.Join(fc.MapRemotePath(a), "checkpoint.json"), []byte(`{"n":"1000"}`), 0o600)
					}
					if strings.HasSuffix(a, "/spill") {
						_ = os.WriteFile(filepath.Join(fc.MapRemotePath(a), "scratch.bin"), []byte("tmp"), 0o600)
					}
				}
			}
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
		if len(argv) > 0 && (argv[0] == "chmod" || argv[0] == "test") {
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, "doctor") {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"ram_total_bytes":68719476736,"ram_avail_bytes":64000000000,"io_backend_mode":"buffered_fadvise","punch_hole_ok":true}`}, nil
		}
		return &colabcli.ExecResult{ExitCode: 5, Stderr: "step timeout"}, nil
	}
	errBuf.Reset()
	failRun, fErr := orch.Run(t.Context(), RunRequest{
		N:                1000,
		Mode:             "gpu",
		Provider:         ProviderSSH,
		YesSpendUSD:      true,
		HourlyRateUSD:    1.0,
		MaxUSD:           5.0,
		Timeout:          2 * time.Hour,
		Checkpoint:       true,
		CheckpointPolicy: "auto",
	})
	if ExitCodeOf(fErr) != ExitTimeout || failRun == nil || failRun.TeardownNotice == "" || failRun.IOBackendMode != "buffered_fadvise" {
		t.Fatalf("SSH Run timeout = (%+v, %v), want ExitTimeout + TeardownNotice + buffered_fadvise", failRun, fErr)
	}
	if !strings.Contains(errBuf.String(), "buffered_fadvise") {
		t.Errorf("expected buffered_fadvise warning on stderr during SSH Run, got: %s", errBuf.String())
	}
	if capturedRunDir == "" {
		t.Fatal("expected remote run directory creation")
	}
	if _, statErr := os.Stat(filepath.Join(fc.MapRemotePath(capturedRunDir), "ckpt", "checkpoint.json")); statErr != nil {
		t.Errorf("expected ckpt preserved after SSH failure: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(fc.MapRemotePath(capturedRunDir), "spill")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("expected spill purged after SSH failure, statErr=%v", statErr)
	}
	assertZeroResidualDir(t, filepath.Join(vmRoot, "dev", "shm"))

	// SSH CrossVerify pre-flight USD budget exceeded rejected at 0 calls.
	if _, xErr := orch.CrossVerify(t.Context(), CrossVerifyRequest{
		N:             1000,
		Provider:      ProviderSSH,
		YesSpendUSD:   true,
		HourlyRateUSD: 50.0,
		MaxUSD:        1.0,
		Timeout:       2 * time.Hour,
	}); ExitCodeOf(xErr) != ExitUsage {
		t.Errorf("SSH CrossVerify over budget exit = %d, want 2", ExitCodeOf(xErr))
	}

	// probeRemoteArchAndGoArch uname -m fallback and unsupported arch rejection + clampedSecondsToSSHDuration.
	fcUname := colabcli.NewFakeClient()
	fcUname.Provider = ProviderSSH
	fcUname.ExecHandler = func(_ context.Context, _ string, _ colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		return &colabcli.AgentResponse{RC: 0, DataJSON: []byte(`{"arch":""}`)}, nil
	}
	fcUname.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 0, Stdout: "aarch64\n"}, nil
	}
	orchUname := New(Config{Client: fcUname, Provider: ProviderSSH})
	if arch, goArch, aErr := orchUname.probeRemoteArchAndGoArch(t.Context(), "fc-1", "/var/tmp/fibcolab"); aErr != nil || arch != "aarch64" || goArch != "arm64" {
		t.Errorf("probeRemoteArchAndGoArch uname fallback = (%q, %q, %v)", arch, goArch, aErr)
	}
	fcUname.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 0, Stdout: "riscv64\n"}, nil
	}
	if _, _, aErr := orchUname.probeRemoteArchAndGoArch(t.Context(), "fc-1", "/var/tmp/fibcolab"); ExitCodeOf(aErr) != ExitUsage {
		t.Errorf("probeRemoteArchAndGoArch riscv64 exit = %d, want 2", ExitCodeOf(aErr))
	}
	if clampedSecondsToSSHDuration(999_999) != budget.MaxSSHStepTimeout {
		t.Error("clampedSecondsToSSHDuration did not clamp to 12h")
	}
	if clampedSecondsToSSHDuration(0) != 0 {
		t.Error("clampedSecondsToSSHDuration(0) != 0")
	}
}

func TestProgressStderrSevenPhasesRelayAndQuietMode(t *testing.T) {
	t.Parallel()

	sampleCert := `{"cert_version":"titancert-v1.1","n":1000,"bitlen":695,"limbs":11,"engine":"cpu","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":34,"cert_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","ed25519_pubkey":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd","ed25519_sig":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`

	makeProgressOrch := func(t *testing.T, provider string, quiet, progressStderr bool, errOut *bytes.Buffer) *Orchestrator {
		t.Helper()
		fc := colabcli.NewFakeClient()
		fc.Provider = provider
		fc.LocalRootDir = t.TempDir()
		fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
			joined := strings.Join(argv, " ")
			switch {
			case strings.Contains(joined, "doctor"):
				return &colabcli.ExecResult{
					ExitCode: 0,
					Stdout:   `{"ram_total_bytes":68719476736,"ram_avail_bytes":64000000000,"io_backend_mode":"io_uring_direct","punch_hole_ok":true,"io_uring_ok":true}`,
				}, nil
			case strings.Contains(joined, "fibcalc"):
				hasProgress := slices.Contains(argv, "-progress-stderr")
				for i := 0; i+1 < len(argv); i++ {
					if argv[i] == "-cert-out" {
						dst := fc.MapRemotePath(argv[i+1])
						_ = os.MkdirAll(filepath.Dir(dst), 0o700)
						_ = os.WriteFile(dst, []byte(sampleCert), 0o600)
					}
				}
				stderrText := "non-worker noise\n"
				if hasProgress {
					stderrText += "[worker] phase=doubling step=1/2 elapsed=12ms\n"
				}
				return &colabcli.ExecResult{
					ExitCode: 0,
					Stdout:   `{"sci":"4.346656e+208"}`,
					Stderr:   stderrText,
				}, nil
			case strings.Contains(joined, "fibtitan") && strings.Contains(joined, "campaign"):
				for i := 0; i+1 < len(argv); i++ {
					if argv[i] != "--out-dir" {
						continue
					}
					outDir := fc.MapRemotePath(argv[i+1])
					_ = os.MkdirAll(outDir, 0o700)
					_ = os.WriteFile(filepath.Join(outDir, "fib_1000.cert.json"), []byte(sampleCert), 0o600)
					campJSON := `{"schema_version":"fibtitan-campaign-v1","profile":"B","dry_run":false,"overall_status":"PASS","steps":[{"n":"1000","regime":"R1","status":"PASS","cert_path":"` + argv[i+1] + `/fib_1000.cert.json","verified":true}]}`
					_ = os.WriteFile(filepath.Join(outDir, "campaign_report.json"), []byte(campJSON), 0o600)
					return &colabcli.ExecResult{
						ExitCode: 0,
						Stdout:   campJSON,
						Stderr:   "[worker] phase=inproc_doubling step=1/1 elapsed=5ms\n",
					}, nil
				}
			case strings.Contains(joined, "fibtitan") && strings.Contains(joined, "calc"):
				for i := 0; i+1 < len(argv); i++ {
					if argv[i] == "--cert-out" {
						dst := fc.MapRemotePath(argv[i+1])
						_ = os.MkdirAll(filepath.Dir(dst), 0o700)
						_ = os.WriteFile(dst, []byte(sampleCert), 0o600)
					}
				}
				return &colabcli.ExecResult{
					ExitCode: 0,
					Stdout:   `{"sci":"4.346656e+208"}`,
					Stderr:   "[worker] phase=inproc_doubling step=2/2 elapsed=25ms\nother line\n",
				}, nil
			}
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}

		store, _ := colabcli.NewLeaseStore(filepath.Join(t.TempDir(), "leases.json"))
		return New(Config{
			Client:         fc,
			LeaseStore:     store,
			Provider:       provider,
			RemoteWorkDir:  "/var/tmp/fibcolab",
			SSHHost:        "10.0.0.42",
			Stderr:         errOut,
			Quiet:          quiet,
			ProgressStderr: progressStderr,
			LocalRunner: func(_ context.Context, _ string, argv []string) (string, string, int, error) {
				joined := strings.Join(argv, " ")
				if strings.Contains(joined, "-compare-cert") {
					return "CERT_COMPARE: MATCH\n", "", 0, nil
				}
				return `{"status":"CERT_CONSISTENT_NOT_E2E_PROOF","verified":true,"ed25519_verified":true,"fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, "", 0, nil
			},
			BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
				_ = os.MkdirAll(opts.StagingDir, 0o700)
				stub := filepath.Join(opts.StagingDir, "stub")
				_ = os.WriteFile(stub, []byte("x"), 0o600)
				return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, TargetArch: "amd64", BundleSHA256: "0123456789abcdef"}, nil
			},
			BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
				return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
			},
		})
	}

	// 1. Default (!Quiet) Colab CrossVerify emits all 7 canonical phases + relays remote [worker] lines.
	var colabErr bytes.Buffer
	orchColab := makeProgressOrch(t, ProviderColab, false, false, &colabErr)
	rep, err := orchColab.CrossVerify(t.Context(), CrossVerifyRequest{
		N:          1000,
		GPUTier:    "L4",
		YesSpendCU: true,
		MaxCU:      5.0,
		Timeout:    5 * time.Minute,
	})
	if err != nil || !rep.OK {
		t.Fatalf("Colab CrossVerify failed: rep=%+v err=%v", rep, err)
	}
	gotColab := colabErr.String()
	for _, want := range []string{
		"[worker] phase=bundle step=1/7 elapsed=",
		"[worker] phase=provision step=2/7 elapsed=",
		"[worker] phase=remote_build step=3/7 elapsed=",
		"[worker] phase=doubling step=1/2 elapsed=12ms",
		"[worker] phase=remote_cpu step=4/7 elapsed=",
		"[worker] phase=inproc_doubling step=2/2 elapsed=25ms",
		"[worker] phase=remote_gpu step=5/7 elapsed=",
		"[worker] phase=verify step=6/7 elapsed=",
		"[worker] phase=teardown step=7/7 elapsed=",
	} {
		if !strings.Contains(gotColab, want) {
			t.Errorf("Colab CrossVerify stderr missing %q\ngot:\n%s", want, gotColab)
		}
	}
	if strings.Contains(gotColab, "non-worker noise") || strings.Contains(gotColab, "other line") {
		t.Errorf("unexpected non-worker stderr relayed: %s", gotColab)
	}

	// 2. Quiet without --progress-stderr suppresses all [worker] progress lines.
	var quietErr bytes.Buffer
	orchQuiet := makeProgressOrch(t, ProviderColab, true, false, &quietErr)
	if _, qErr := orchQuiet.CrossVerify(t.Context(), CrossVerifyRequest{
		N:          1000,
		GPUTier:    "L4",
		YesSpendCU: true,
		MaxCU:      5.0,
		Timeout:    5 * time.Minute,
	}); qErr != nil {
		t.Fatalf("Quiet CrossVerify failed: %v", qErr)
	}
	if strings.Contains(quietErr.String(), "[worker]") {
		t.Errorf("expected 0 [worker] lines in -q mode without --progress-stderr, got:\n%s", quietErr.String())
	}

	// 3. SSH CrossVerify with -q --progress-stderr emits all 7 phases + remote relay while suppressing info logs.
	var sshErr bytes.Buffer
	orchSSH := makeProgressOrch(t, ProviderSSH, true, true, &sshErr)
	if _, sErr := orchSSH.CrossVerify(t.Context(), CrossVerifyRequest{
		N:             1000,
		Provider:      ProviderSSH,
		YesSpendUSD:   true,
		HourlyRateUSD: 1.0,
		MaxUSD:        5.0,
		Timeout:       5 * time.Minute,
	}); sErr != nil {
		t.Fatalf("SSH CrossVerify -q --progress-stderr failed: %v", sErr)
	}
	gotSSH := sshErr.String()
	for _, want := range []string{
		"[worker] phase=provision step=1/7 elapsed=",
		"[worker] phase=bundle step=2/7 elapsed=",
		"[worker] phase=remote_build step=3/7 elapsed=",
		"[worker] phase=remote_cpu step=4/7 elapsed=",
		"[worker] phase=remote_gpu step=5/7 elapsed=",
		"[worker] phase=verify step=6/7 elapsed=",
		"[worker] phase=teardown step=7/7 elapsed=",
		"[worker] phase=doubling step=1/2 elapsed=12ms",
		"[worker] phase=inproc_doubling step=2/2 elapsed=25ms",
	} {
		if !strings.Contains(gotSSH, want) {
			t.Errorf("SSH CrossVerify stderr missing %q\ngot:\n%s", want, gotSSH)
		}
	}
	if strings.Contains(gotSSH, "info: remote I/O backend mode") {
		t.Errorf("expected info logs suppressed under -q --progress-stderr, got:\n%s", gotSSH)
	}

	// 4. Run (mode=cpu & mode=gpu) and Campaign emit their 6 phases + relay remote [worker] lines.
	var runCPUErr bytes.Buffer
	orchRunCPU := makeProgressOrch(t, ProviderColab, false, false, &runCPUErr)
	if _, rErr := orchRunCPU.Run(t.Context(), RunRequest{
		N:          1000,
		Mode:       "cpu",
		GPUTier:    "L4",
		YesSpendCU: true,
		MaxCU:      5.0,
		Timeout:    5 * time.Minute,
	}); rErr != nil {
		t.Fatalf("Run(cpu) failed: %v", rErr)
	}
	for _, want := range []string{"phase=bundle step=1/6", "phase=provision step=2/6", "phase=remote_build step=3/6", "phase=remote_cpu step=4/6", "phase=verify step=5/6", "phase=teardown step=6/6"} {
		if !strings.Contains(runCPUErr.String(), want) {
			t.Errorf("Run(cpu) stderr missing %q:\n%s", want, runCPUErr.String())
		}
	}

	var campErr bytes.Buffer
	orchCamp := makeProgressOrch(t, ProviderSSH, false, true, &campErr)
	if _, cErr := orchCamp.Campaign(t.Context(), CampaignRequest{
		Provider:      ProviderSSH,
		Profile:       "B",
		Steps:         "1000",
		YesSpendUSD:   true,
		HourlyRateUSD: 1.0,
		MaxUSD:        5.0,
		StepTimeout:   10 * time.Minute,
	}); cErr != nil {
		t.Fatalf("Campaign failed: %v", cErr)
	}
	for _, want := range []string{"phase=provision step=1/6", "phase=bundle step=2/6", "phase=remote_build step=3/6", "phase=remote_gpu step=4/6", "phase=verify step=5/6", "phase=teardown step=6/6", "[worker] phase=inproc_doubling step=1/1 elapsed=5ms"} {
		if !strings.Contains(campErr.String(), want) {
			t.Errorf("Campaign stderr missing %q:\n%s", want, campErr.String())
		}
	}

	// 5. Fallback RunExec path in execRemote also relays [worker] stderr lines.
	var fbErr bytes.Buffer
	fcFB := colabcli.NewFakeClient()
	fcFB.SSHHandler = func(context.Context, string, []string) (*colabcli.ExecResult, error) {
		return nil, colabcli.ErrSSHUnavailable
	}
	fcFB.ExecHandler = func(context.Context, string, colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		return &colabcli.AgentResponse{RC: 0, Stderr: "[worker] phase=doubling step=5/10 elapsed=50ms\n"}, nil
	}
	orchFB := New(Config{Client: fcFB, Stderr: &fbErr, ProgressStderr: true, Quiet: true})
	if _, tr, fbExecErr := orchFB.execRemote(t.Context(), "fc-1", []string{"true"}, "ssh"); fbExecErr != nil || tr != "exec" {
		t.Fatalf("execRemote fallback = (%q, %v)", tr, fbExecErr)
	}
	if !strings.Contains(fbErr.String(), "[worker] phase=doubling step=5/10 elapsed=50ms") {
		t.Errorf("execRemote fallback did not relay [worker] line: %q", fbErr.String())
	}
}

func TestBestGPUAllocationSweepA100ShapeAndOrphanReconciliation(t *testing.T) {
	t.Parallel()

	// 1. Probe with --gpu best, HighMem=true, MaxCU=2.0:
	// H100 (hm=false) -> 503 + spawns untracked orphan -> stopped immediately!
	// G4   (hm=false) -> 503
	// A100 (hm=true)  -> 503
	// A100 (hm=false) -> SUCCESS! (lands A100 standard before dropping to L4)
	fc := colabcli.NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	// Pre-existing unrelated user session must NEVER be touched by orphan cleanup.
	fc.Active = []colabcli.SessionInfo{{Name: "?", Endpoint: "gpu-t4-preexisting", Hardware: "T4"}}
	fc.NewHook = func(opts colabcli.NewSessionOptions) error {
		switch {
		case opts.GPUTier == "H100":
			// Simulate upstream #398: backend finished provisioning an untracked GPU after 30s 503.
			fc.Active = append(fc.Active, colabcli.SessionInfo{
				Name:     "?",
				Endpoint: "gpu-h100-orphan-503",
				Hardware: "H100",
			})
			return colabcli.ErrQuotaUnavailable
		case opts.GPUTier == "G4":
			return context.DeadlineExceeded
		case opts.GPUTier == "A100" && opts.HighMem:
			return colabcli.ErrQuotaUnavailable
		default:
			return nil
		}
	}

	var stderr bytes.Buffer
	orch := New(Config{Client: fc, Stderr: &stderr})
	rep, err := orch.Probe(t.Context(), ProbeRequest{
		GPUTier:    "best",
		HighMem:    true,
		YesSpendCU: true,
		MaxCU:      2.0,
		Timeout:    2 * time.Minute,
	})
	if err != nil || !rep.OK || rep.GPUTier != "A100" || !rep.SessionStopped {
		t.Fatalf("Probe(--gpu best) = (%+v, %v)\nstderr:\n%s", rep, err, stderr.String())
	}

	// Verify exact attempt sequence, high-mem suppression on H100/G4, and fast-fail retries=0 on intermediate tiers.
	if len(fc.NewHistory) != 4 {
		t.Fatalf("expected 4 NewSession attempts, got %d: %+v", len(fc.NewHistory), fc.NewHistory)
	}
	wantSeq := []struct {
		tier    string
		hm      bool
		retries int
	}{
		{"H100", false, 0},
		{"G4", false, 0},
		{"A100", true, 0},
		{"A100", false, 0},
	}
	for i, w := range wantSeq {
		got := fc.NewHistory[i]
		gotR := -1
		if got.AssignRetries != nil {
			gotR = *got.AssignRetries
		}
		if got.GPUTier != w.tier || got.HighMem != w.hm || gotR != w.retries {
			t.Errorf("attempt[%d] = (tier=%s hm=%t retries=%d), want (tier=%s hm=%t retries=%d)",
				i, got.GPUTier, got.HighMem, gotR, w.tier, w.hm, w.retries)
		}
	}
	// Verify the spawned H100 orphan was stopped, while gpu-t4-preexisting survived untouched.
	stoppedOrphan := false
	for _, id := range fc.StoppedIDs {
		if id == "gpu-h100-orphan-503" {
			stoppedOrphan = true
		}
		if id == "gpu-t4-preexisting" {
			t.Error("pre-existing unrelated session was erroneously stopped")
		}
	}
	if !stoppedOrphan {
		t.Errorf("expected gpu-h100-orphan-503 to be stopped during reconciliation, stopped=%v", fc.StoppedIDs)
	}
	// EstimatedMaxCU must reflect resolved A100 (13.10 * 2.75/60 = 0.6004), not H100 (1.1458).
	if rep.EstimatedMaxCU > 0.7 || rep.EstimatedMaxCU < 0.5 {
		t.Errorf("rep.EstimatedMaxCU = %.4f, want ~0.6004 for A100", rep.EstimatedMaxCU)
	}

	// 2. Post-503 recovery via Status(sessName): if colab reconciled the session locally, adopt it!
	fcAdopt := colabcli.NewFakeClient()
	fcAdopt.LocalRootDir = t.TempDir()
	fcAdopt.NewHook = func(opts colabcli.NewSessionOptions) error {
		fcAdopt.Active = append(fcAdopt.Active, colabcli.SessionInfo{
			Name:     opts.SessionName,
			Endpoint: "gpu-g4-recovered",
			Hardware: "G4",
			Status:   "IDLE",
		})
		return colabcli.ErrQuotaUnavailable
	}
	orchAdopt := New(Config{Client: fcAdopt})
	repAdopt, err := orchAdopt.Probe(t.Context(), ProbeRequest{
		GPUTier:         "G4",
		AllowUnmeasured: true,
		YesSpendCU:      true,
		MaxCU:           1.0,
		Timeout:         2 * time.Minute,
	})
	if err != nil || !repAdopt.OK || repAdopt.Endpoint != "gpu-g4-recovered" || repAdopt.GPUTier != "G4" {
		t.Fatalf("Probe adopt recovered session = (%+v, %v)", repAdopt, err)
	}

	// 3. SessionUp with --gpu best + budget filtering (MaxCU=1.0, TTL=2m -> skips H100, starts at G4).
	fcUp := colabcli.NewFakeClient()
	fcUp.NewErrQueue = []error{colabcli.ErrQuotaUnavailable, nil}
	orchUp := New(Config{Client: fcUp})
	upRep, err := orchUp.SessionUp(t.Context(), SessionUpRequest{
		SessionName: "fc-best-up",
		GPUTier:     "best",
		YesSpendCU:  true,
		MaxCU:       1.0,
		TTL:         2 * time.Minute,
	})
	if err != nil || !upRep.OK || upRep.GPUTier != "A100" {
		t.Fatalf("SessionUp(--gpu best) = (%+v, %v)", upRep, err)
	}
	if len(fcUp.NewHistory) != 2 || fcUp.NewHistory[0].GPUTier != "G4" || fcUp.NewHistory[1].GPUTier != "A100" {
		t.Errorf("SessionUp best history unexpected: %+v", fcUp.NewHistory)
	}

	// 4. prepareColabBestPreFlight for F(10B) cross-verify auto-enables HighMem on T4 candidate (12.7 GiB -> 51 GiB).
	_, best10B, err := prepareColabBestPreFlight(RunRequest{
		N:          10_000_000_000,
		Mode:       "cross-verify",
		GPUTier:    "best",
		YesSpendCU: true,
		MaxCU:      25.0,
	}, false)
	if err != nil {
		t.Fatalf("prepareColabBestPreFlight(10B cross-verify) err = %v", err)
	}
	foundT4HM := false
	for _, c := range best10B.Candidates {
		if c.GPUTier == "T4" && c.HighMem {
			foundT4HM = true
		}
		if (c.GPUTier == "H100" || c.GPUTier == "G4" || c.GPUTier == "L4") && c.HighMem {
			t.Errorf("single-shape tier %s must not set HighMem=true", c.GPUTier)
		}
	}
	if !foundT4HM {
		t.Errorf("expected T4 candidate for F(10B) cross-verify to auto-enable HighMem, got %+v", best10B.Candidates)
	}

	// 5. Run & CrossVerify with --gpu best fail closed when budget is too small or N >= 2T.
	if _, _, _, bErr := prepareRunPreFlight(RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "best", YesSpendCU: true, MaxCU: 0.01,
	}, false); ExitCodeOf(bErr) != ExitUsage {
		t.Errorf("prepareRunPreFlight(best, 0.01 CU) exit = %d, want 2", ExitCodeOf(bErr))
	}
	if _, _, _, pErr := prepareCrossVerifyPreFlight(CrossVerifyRequest{
		N: 2_000_000_000_000, GPUTier: "best", YesSpendCU: true, MaxCU: 50.0,
	}, false); ExitCodeOf(pErr) != ExitRuntimeIO {
		t.Errorf("prepareCrossVerifyPreFlight(best, 2T) exit = %d, want 4", ExitCodeOf(pErr))
	}

	// 6. Run & CrossVerify with --gpu best succeed end-to-end (with FakeClient).
	sampleCert := `{"cert_version":"titancert-v1.1","n":1000,"bitlen":695,"limbs":11,"engine":"cpu","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":34,"cert_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","ed25519_pubkey":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd","ed25519_sig":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`
	fcBest := colabcli.NewFakeClient()
	fcBest.LocalRootDir = t.TempDir()
	fcBest.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, " plan ") {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"n":1000,"regime":"R1","ok":true}`}, nil
		}
		if strings.Contains(joined, " doctor ") {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"ram_avail_bytes":55834574848,"ok":true}`}, nil
		}
		for i := 0; i+1 < len(argv); i++ {
			if argv[i] == "-cert-out" || argv[i] == "--cert-out" {
				dst := fcBest.MapRemotePath(argv[i+1])
				_ = os.MkdirAll(filepath.Dir(dst), 0o700)
				_ = os.WriteFile(dst, []byte(sampleCert), 0o600)
			}
		}
		return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"4.346656e+208"}`}, nil
	}
	orchBestRun := New(Config{
		Client: fcBest,
		LocalRunner: func(_ context.Context, _ string, argv []string) (string, string, int, error) {
			if strings.Contains(strings.Join(argv, " "), "-compare-cert") {
				return "CERT_COMPARE: MATCH\n", "", 0, nil
			}
			return `{"status":"CERT_CONSISTENT_NOT_E2E_PROOF","verified":true,"ed25519_verified":true,"fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, "", 0, nil
		},
		BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
			_ = os.MkdirAll(opts.StagingDir, 0o700)
			stub := filepath.Join(opts.StagingDir, "stub")
			_ = os.WriteFile(stub, []byte("x"), 0o600)
			return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, TargetArch: "amd64", BundleSHA256: "0123456789abcdef"}, nil
		},
		BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
			return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
		},
	})
	runBestRep, err := orchBestRun.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "best", YesSpendCU: true, MaxCU: 5.0,
	})
	if err != nil || !runBestRep.OK || runBestRep.GPUTier != "H100" {
		t.Fatalf("Run(--gpu best) = (%+v, %v)", runBestRep, err)
	}
	xverBestRep, err := orchBestRun.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "best", YesSpendCU: true, MaxCU: 5.0,
	})
	if err != nil || !xverBestRep.OK || xverBestRep.GPUTier != "H100" {
		t.Fatalf("CrossVerify(--gpu best) = (%+v, %v)", xverBestRep, err)
	}

	// 7. Canceled parent context aborts allocation cleanly and stops any raced session.
	fcCancel := colabcli.NewFakeClient()
	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	orchCancel := New(Config{Client: fcCancel})
	if _, cErr := orchCancel.Probe(cctx, ProbeRequest{
		GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, Timeout: 2 * time.Minute,
	}); ExitCodeOf(cErr) != ExitTimeout {
		t.Errorf("Probe canceled ctx exit = %d, want ExitTimeout", ExitCodeOf(cErr))
	}
	fcCancel.Active = []colabcli.SessionInfo{{Name: "fc-raced", Endpoint: "gpu-raced", Hardware: "L4"}}
	if got := orchCancel.reconcileFailedAssign(cctx, "fc-raced", "L4", map[string]bool{}, true); got != nil {
		t.Errorf("expected nil adoption on canceled ctx, got %+v", got)
	}
	if len(fcCancel.StoppedIDs) == 0 || fcCancel.StoppedIDs[0] != "fc-raced" {
		t.Errorf("expected raced session to be stopped on canceled ctx, stopped=%v", fcCancel.StoppedIDs)
	}

	// 8. buildAllocationAttempts directly with TierBest builds H100..T4 with single-shape HighMem stripped.
	bestAtt := buildAllocationAttempts(AcquireLeaseOptions{
		GPUTier:                   budget.TierBest,
		HighMem:                   true,
		AllowA100StandardFallback: true,
	})
	if len(bestAtt) != 6 || bestAtt[0].GPUTier != "H100" || bestAtt[0].HighMem || bestAtt[2].GPUTier != "A100" || !bestAtt[2].HighMem || bestAtt[3].GPUTier != "A100" || bestAtt[3].HighMem {
		t.Errorf("buildAllocationAttempts(best, high-mem) unexpected: %+v", bestAtt)
	}
}

func TestSequenceValidationAndArtifactDigestHelpers(t *testing.T) {
	t.Parallel()

	if got := ExitCodeOf(remoteprobe.ErrInvalidSequence); got != ExitUsage {
		t.Errorf("ExitCodeOf(ErrInvalidSequence) = %d, want %d", got, ExitUsage)
	}

	orch := New(Config{Client: colabcli.NewFakeClient()})
	if _, err := orch.Plan(PlanRequest{N: 100, Sequence: "bogus", ProfileName: "L4"}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Plan invalid sequence exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Run(t.Context(), RunRequest{N: 100, Sequence: "bogus", GPUTier: "L4", YesSpendCU: true}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Run invalid sequence exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{N: 100, Sequence: "bogus", GPUTier: "L4", YesSpendCU: true}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("CrossVerify invalid sequence exit = %d, want 2", ExitCodeOf(err))
	}

	if remoteBinExt(remoteprobe.SequenceLucas) != ".lucc" || remoteBinExt(remoteprobe.SequenceFib) != ".fibc" || remoteBinExt(remoteprobe.SequencePair) != ".fibc" {
		t.Error("unexpected remoteBinExt mapping")
	}

	cert := &report.NativeTitanCertificate{
		FIBCSHA256:            strings.Repeat("a", 64),
		LUCCSHA256:            strings.Repeat("b", 64),
		MerkleRootSHA256:      strings.Repeat("c", 64),
		LucasMerkleRootSHA256: strings.Repeat("d", 64),
	}
	if expectedPulledMerkleRoot(remoteprobe.SequenceFib, cert) != cert.MerkleRootSHA256 ||
		expectedPulledMerkleRoot(remoteprobe.SequenceLucas, cert) != cert.LucasMerkleRootSHA256 ||
		expectedPulledMerkleRoot(remoteprobe.SequencePair, cert) != "" {
		t.Error("unexpected expectedPulledMerkleRoot mapping")
	}

	idTrue := true
	idFalse := false
	okVer := &fibtitanVerifyJSON{
		FIBCSHA256:      cert.FIBCSHA256,
		LUCCSHA256:      cert.LUCCSHA256,
		LucasIdentityOK: &idTrue,
	}
	if err := verifyPulledArtifactHashes(remoteprobe.SequenceFib, okVer, cert); err != nil {
		t.Errorf("verifyPulledArtifactHashes(fib) failed: %v", err)
	}
	if err := verifyPulledArtifactHashes(remoteprobe.SequenceLucas, okVer, cert); err != nil {
		t.Errorf("verifyPulledArtifactHashes(lucas) failed: %v", err)
	}
	if err := verifyPulledArtifactHashes(remoteprobe.SequencePair, okVer, cert); err != nil {
		t.Errorf("verifyPulledArtifactHashes(pair) failed: %v", err)
	}

	// PROTO-04: tampered lucc_sha256 or lucas_identity_ok=false rejected in ExitVerifyFail.
	badLUCC := *okVer
	badLUCC.LUCCSHA256 = strings.Repeat("f", 64)
	if err := verifyPulledArtifactHashes(remoteprobe.SequenceLucas, &badLUCC, cert); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("tampered lucc_sha256 exit = %d, want 3", ExitCodeOf(err))
	}
	badID := *okVer
	badID.LucasIdentityOK = &idFalse
	if err := verifyPulledArtifactHashes(remoteprobe.SequencePair, &badID, cert); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("lucas_identity_ok=false exit = %d, want 3", ExitCodeOf(err))
	}

	if err := verifyRemoteCrossVerifyDigests(remoteprobe.SequencePair, okVer, okVer); err != nil {
		t.Errorf("verifyRemoteCrossVerifyDigests(pair match) failed: %v", err)
	}
	if err := verifyRemoteCrossVerifyDigests(remoteprobe.SequenceLucas, okVer, &badLUCC); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("remote lucc mismatch exit = %d, want 3", ExitCodeOf(err))
	}
	if err := verifyRemoteCrossVerifyDigests(remoteprobe.SequenceLucas, okVer, &badID); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("remote lucas_identity_ok=false exit = %d, want 3", ExitCodeOf(err))
	}
}

func TestColabClassifyErrorCodeAndJSONErrorReport(t *testing.T) {
	t.Parallel()

	// EX-B10.1: ExitTimeout == 5 preserved while ClassifyErrorCode distinguishes Canceled vs DeadlineExceeded.
	if got := ExitCodeOf(context.Canceled); got != ExitTimeout {
		t.Errorf("ExitCodeOf(Canceled) = %d, want %d", got, ExitTimeout)
	}
	if got := ExitCodeOf(context.DeadlineExceeded); got != ExitTimeout {
		t.Errorf("ExitCodeOf(DeadlineExceeded) = %d, want %d", got, ExitTimeout)
	}
	if got := ClassifyErrorCode(context.Canceled); got != ErrCodeCanceled {
		t.Errorf("ClassifyErrorCode(Canceled) = %q, want %q", got, ErrCodeCanceled)
	}
	if got := ClassifyErrorCode(context.DeadlineExceeded); got != ErrCodeTimeout {
		t.Errorf("ClassifyErrorCode(DeadlineExceeded) = %q, want %q", got, ErrCodeTimeout)
	}
	if got := ClassifyErrorCode(colabcli.ErrAuthRequired); got != ErrCodeAuthColab {
		t.Errorf("ClassifyErrorCode(ErrAuthRequired) = %q, want %q", got, ErrCodeAuthColab)
	}
	if got := ClassifyErrorCode(colabcli.ErrQuotaUnavailable); got != ErrCodeQuotaColab {
		t.Errorf("ClassifyErrorCode(ErrQuotaUnavailable) = %q, want %q", got, ErrCodeQuotaColab)
	}
	if got := ClassifyErrorCode(budget.ErrUnmeasuredBurnRate); got != ErrCodeUnmeasuredRange {
		t.Errorf("ClassifyErrorCode(ErrUnmeasuredBurnRate) = %q, want %q", got, ErrCodeUnmeasuredRange)
	}
	if got := ClassifyErrorCode(remoteprobe.ErrMissingToolchain); got != ErrCodeToolchainMissing {
		t.Errorf("ClassifyErrorCode(ErrMissingToolchain) = %q, want %q", got, ErrCodeToolchainMissing)
	}
	if got := ClassifyErrorCode(remoteprobe.ErrInsufficientDisk); got != ErrCodePreflightDisk {
		t.Errorf("ClassifyErrorCode(ErrInsufficientDisk) = %q, want %q", got, ErrCodePreflightDisk)
	}
	if got := ClassifyErrorCode(remoteprobe.ErrInsufficientRAM); got != ErrCodePreflightRAM {
		t.Errorf("ClassifyErrorCode(ErrInsufficientRAM) = %q, want %q", got, ErrCodePreflightRAM)
	}
	if got := ClassifyErrorCode(colabcli.ErrColabNotFound); got != ErrCodeBinaryMissing {
		t.Errorf("ClassifyErrorCode(ErrColabNotFound) = %q, want %q", got, ErrCodeBinaryMissing)
	}
	if got := ClassifyErrorCode(WithExitCode(ExitVerifyFail, errors.New("bad"))); got != ErrCodeVerifyFailed {
		t.Errorf("ClassifyErrorCode(ExitVerifyFail) = %q, want %q", got, ErrCodeVerifyFailed)
	}
}
