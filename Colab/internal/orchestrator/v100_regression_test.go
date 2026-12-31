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

type releaseIsolationClient struct {
	*colabcli.FakeClient
	purgeDeadline  time.Duration
	exportDeadline time.Duration
	stopDeadline   time.Duration
	stopCtxErr     error
	stopCalled     bool
}

func (c *releaseIsolationClient) RunExec(ctx context.Context, _ string, spec colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
	if spec.Op == "purge" {
		if dl, ok := ctx.Deadline(); ok {
			c.purgeDeadline = time.Until(dl)
		}
		return nil, context.DeadlineExceeded
	}
	return &colabcli.AgentResponse{RC: 0}, nil
}

func (c *releaseIsolationClient) ExportLog(ctx context.Context, _, _ string) error {
	if dl, ok := ctx.Deadline(); ok {
		c.exportDeadline = time.Until(dl)
	}
	return context.DeadlineExceeded
}

func (c *releaseIsolationClient) StopSession(ctx context.Context, _ string) error {
	c.stopCalled = true
	c.stopCtxErr = ctx.Err()
	if dl, ok := ctx.Deadline(); ok {
		c.stopDeadline = time.Until(dl)
	}
	return nil
}

type statusErrClient struct {
	*colabcli.FakeClient
	statusErr error
}

func (c *statusErrClient) Status(_ context.Context, _ string) (*colabcli.SessionInfo, error) {
	return nil, c.statusErr
}

func TestLeaseReleaseSubContextIsolationAndEphemeralCleanup(t *testing.T) {
	t.Parallel()

	// 1. Even if purge and ExportLog time out, stopOnRelease receives a live isolated >= 15s context.
	rc := &releaseIsolationClient{FakeClient: colabcli.NewFakeClient()}
	tmp := t.TempDir()
	ephemCfg := filepath.Join(tmp, "fibcolab-1234-abcd.json")
	sharedCfg := filepath.Join(tmp, "fibcolab-state.json")
	_ = os.WriteFile(ephemCfg, []byte(`{}`), 0o600)
	_ = os.WriteFile(sharedCfg, []byte(`{}`), 0o600)

	var errBuf bytes.Buffer
	lease := &SessionLease{
		Client:             rc,
		Provider:           ProviderColab,
		SessionName:        "fc-iso",
		Endpoint:           "m-s-iso",
		ConfigPath:         ephemCfg,
		EphemeralConfig:    true,
		ExportNotebookPath: filepath.Join(tmp, "nb.ipynb"),
		RemoteTmpDir:       "/tmp/fibcolab-iso",
		RemoteShmDir:       "/dev/shm/fibcolab-iso",
		Stderr:             &errBuf,
	}
	lease.Release()

	if !rc.stopCalled || rc.stopCtxErr != nil || !lease.Stopped {
		t.Fatalf("stopOnRelease failed under purge/export timeout: called=%t ctxErr=%v stopped=%t", rc.stopCalled, rc.stopCtxErr, lease.Stopped)
	}
	if rc.purgeDeadline <= 0 || rc.purgeDeadline > purgeReleaseTimeout+time.Second {
		t.Errorf("purge sub-context deadline = %s, want <= %s", rc.purgeDeadline, purgeReleaseTimeout)
	}
	if rc.exportDeadline <= 0 || rc.exportDeadline > exportLogReleaseTimeout+time.Second {
		t.Errorf("export sub-context deadline = %s, want <= %s", rc.exportDeadline, exportLogReleaseTimeout)
	}
	if rc.stopDeadline < minStopReleaseTimeout-time.Second {
		t.Errorf("stop sub-context deadline = %s, want >= %s", rc.stopDeadline, minStopReleaseTimeout)
	}
	if _, statErr := os.Stat(ephemCfg); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("ephemeral config file %s was not removed after Stopped (err=%v)", ephemCfg, statErr)
	}

	// Shared fibcolab-state.json must NEVER be deleted on release.
	fcShared := colabcli.NewFakeClient()
	sharedLease := &SessionLease{
		Client:      fcShared,
		Provider:    ProviderColab,
		SessionName: "fc-shared",
		ConfigPath:  sharedCfg,
		Purged:      true,
	}
	sharedLease.Release()
	if _, statErr := os.Stat(sharedCfg); statErr != nil {
		t.Errorf("shared config file %s should not be removed: %v", sharedCfg, statErr)
	}

	// 2. ReuseExisting: non-ErrSessionNotFound aborts without NewSession; CPU updates GPUTier="none" & ReusedExisting skips StopSession.
	fcReuse := colabcli.NewFakeClient()
	orchStatusErr := New(Config{Client: &statusErrClient{FakeClient: fcReuse, statusErr: colabcli.ErrAuthRequired}})
	if _, err := orchStatusErr.acquireLease(t.Context(), AcquireLeaseOptions{
		SessionName:   "fc-existing",
		GPUTier:       "L4",
		ReuseExisting: true,
	}); !errors.Is(err, colabcli.ErrAuthRequired) || len(fcReuse.NewHistory) != 0 {
		t.Fatalf("ReuseExisting auth err = %v, newHistory=%d; want ErrAuthRequired and 0 NewSession", err, len(fcReuse.NewHistory))
	}

	orchReuse := New(Config{Client: fcReuse})
	fcReuse.Active = []colabcli.SessionInfo{{Name: "fc-cpu-existing", Endpoint: "m-s-cpu", Hardware: "CPU"}}
	reusedLease, err := orchReuse.acquireLease(t.Context(), AcquireLeaseOptions{
		SessionName:   "fc-cpu-existing",
		GPUTier:       "L4",
		ReuseExisting: true,
		KeepSession:   false,
	})
	if err != nil || !reusedLease.ReusedExisting || reusedLease.GPUTier != "none" {
		t.Fatalf("ReuseExisting(CPU) = (%+v, %v), want ReusedExisting=true GPUTier=none", reusedLease, err)
	}
	reusedLease.Release()
	if len(fcReuse.StoppedIDs) != 0 || reusedLease.Stopped {
		t.Errorf("ReusedExisting session must NOT be stopped on Release, stoppedIDs=%v", fcReuse.StoppedIDs)
	}

	// ReuseExisting when Status returns ErrSessionNotFound allocates fresh session with ReusedExisting=false.
	freshLease, err := orchReuse.acquireLease(t.Context(), AcquireLeaseOptions{
		SessionName:   "fc-missing-new",
		GPUTier:       "L4",
		ReuseExisting: true,
		KeepSession:   false,
	})
	if err != nil || freshLease.ReusedExisting {
		t.Fatalf("ReuseExisting(not found -> fresh) = (%+v, %v), want ReusedExisting=false", freshLease, err)
	}
	freshLease.Release()
	if !freshLease.Stopped {
		t.Error("freshly allocated session after ErrSessionNotFound must stop on Release")
	}

	// 3. reconcileFailedAssign must NOT stop another process's tracked lease in LeaseStore, and allocateWithFallback uses recovered.Hardware.
	store, err := colabcli.NewLeaseStore(filepath.Join(tmp, "leases.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Upsert(colabcli.LeaseRecord{SessionName: "fc-other-proc", Endpoint: "gpu-other-proc", GPUTier: "A100"})
	fcRec := colabcli.NewFakeClient()
	fcRec.Active = []colabcli.SessionInfo{
		{Name: "fc-other-proc", Endpoint: "gpu-other-proc", Hardware: "A100"},
		{Name: "?", Endpoint: "gpu-rogue-untracked", Hardware: "H100"},
	}
	orchRec := New(Config{Client: fcRec, LeaseStore: store})
	_ = orchRec.reconcileFailedAssign(t.Context(), "fc-mine", "H100", map[string]bool{}, true)
	if slices.Contains(fcRec.StoppedIDs, "gpu-other-proc") {
		t.Errorf("reconcileFailedAssign stopped tracked lease from another process: %v", fcRec.StoppedIDs)
	}
	if !slices.Contains(fcRec.StoppedIDs, "gpu-rogue-untracked") {
		t.Errorf("reconcileFailedAssign failed to stop untracked rogue session: %v", fcRec.StoppedIDs)
	}

	fcAdopt := colabcli.NewFakeClient()
	fcAdopt.NewHook = func(opts colabcli.NewSessionOptions) error {
		fcAdopt.Active = append(fcAdopt.Active, colabcli.SessionInfo{
			Name:     opts.SessionName,
			Endpoint: "gpu-l4-adopted",
			Hardware: "L4",
		})
		return colabcli.ErrQuotaUnavailable
	}
	orchAdopt := New(Config{Client: fcAdopt})
	_, gotTier, err := orchAdopt.allocateWithFallback(t.Context(), "fc-adopt", AcquireLeaseOptions{GPUTier: "A100"}, false, map[string]bool{}, true)
	if err != nil || gotTier != "L4" {
		t.Fatalf("recovered.Hardware adoption = (%q, %v), want L4", gotTier, err)
	}

	// 4. SSH lease persists RunID/RemoteTmpDir/RemoteShmDir, skips redundant Upsert, and does not delete sibling SSH runs on stop.
	sshStore, _ := colabcli.NewLeaseStore(filepath.Join(tmp, "ssh-leases.json"))
	_ = sshStore.Upsert(colabcli.LeaseRecord{
		SessionName:   "fibcolab-sibling",
		Endpoint:      "ssh://ubuntu@10.0.0.1:22",
		Provider:      ProviderSSH,
		SSHHost:       "10.0.0.1",
		RemoteWorkDir: "/var/tmp/fibcolab",
		RunID:         "fibcolab-sibling",
		RemoteTmpDir:  "/var/tmp/fibcolab/fibcolab-sibling",
		RemoteShmDir:  "/dev/shm/fibcolab-sibling",
	})
	fcSSH := colabcli.NewFakeClient()
	fcSSH.Provider = ProviderSSH
	orchSSH := New(Config{Client: fcSSH, LeaseStore: sshStore, Provider: ProviderSSH, RemoteWorkDir: "/var/tmp/fibcolab", SSHHost: "10.0.0.1"})
	sshLease, err := orchSSH.acquireLease(t.Context(), AcquireLeaseOptions{
		Provider: ProviderSSH,
		RunID:    "fibcolab-run-a",
	})
	if err != nil || sshLease.RunID != "fibcolab-run-a" || sshLease.SessionName != "fibcolab-run-a" {
		t.Fatalf("SSH acquireLease = (%+v, %v)", sshLease, err)
	}
	if !orchSSH.hasMatchingSSHLease(sshLease, false) {
		t.Error("expected hasMatchingSSHLease=true after recordLease")
	}
	// Calling recordLease again skips duplicate upsert cleanly.
	orchSSH.recordLease(sshLease, 0)
	sshLease.Purged = true
	sshLease.Release()
	recs, _ := sshStore.Load()
	if len(recs) != 1 || recs[0].SessionName != "fibcolab-sibling" {
		t.Errorf("SSH release should preserve sibling lease on same endpoint, got %+v", recs)
	}

	// 5. buildAllocationAttempts deduplicates non-adjacent duplicates + helper edge cases.
	dedup := buildAllocationAttempts(AcquireLeaseOptions{
		Candidates: []TierCandidate{
			{GPUTier: "L4", HighMem: false},
			{GPUTier: "T4", HighMem: false},
			{GPUTier: "L4", HighMem: true}, // stripped to HighMem=false -> duplicate of [0]
		},
	})
	if len(dedup) != 2 {
		t.Errorf("buildAllocationAttempts did not deduplicate non-adjacent candidate: %+v", dedup)
	}
	if normalizeRunDirName("abc") != "fibcolab-abc" || normalizeRunDirName("fibcolab-xyz") != "fibcolab-xyz" {
		t.Error("normalizeRunDirName unexpected")
	}
	if normalizeHardwareTier("") != "" || normalizeHardwareTier("none") != "none" || normalizeHardwareTier("CUSTOM") != "CUSTOM" {
		t.Error("normalizeHardwareTier unexpected")
	}
}

func TestKeepSessionTTLBudgetSessionSSHAndFallbackTier(t *testing.T) {
	t.Parallel()

	fc := colabcli.NewFakeClient()
	orch := New(Config{Client: fc})

	// 1. P0-2: --keep-session + --ttl exceeding --max-cu rejected in ExitUsage at 0 calls across Run/CrossVerify/Probe.
	if _, err := orch.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "A100", YesSpendCU: true, MaxCU: 1.0,
		Timeout: 3 * time.Minute, KeepSession: true, TTL: 50 * time.Minute,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Run(--keep-session --ttl 50m over MaxCU) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "A100", YesSpendCU: true, MaxCU: 1.0,
		Timeout: 3 * time.Minute, KeepSession: true, TTL: 50 * time.Minute,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("CrossVerify(--keep-session --ttl 50m over MaxCU) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Probe(t.Context(), ProbeRequest{
		GPUTier: "A100", YesSpendCU: true, MaxCU: 1.0,
		Timeout: 2 * time.Minute, KeepSession: true, TTL: 50 * time.Minute,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Probe(--keep-session --ttl 50m over MaxCU) exit = %d, want 2", ExitCodeOf(err))
	}
	// SSH --keep-session + --ttl exceeding --max-usd rejected at 0 calls across Run/Campaign/Probe.
	if _, err := orch.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 2.0, MaxUSD: 5.0,
		Timeout: 5 * time.Minute, KeepSession: true, TTL: 10 * time.Hour,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("SSH Run(--keep-session --ttl 10h over MaxUSD) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Campaign(t.Context(), CampaignRequest{
		Provider: ProviderSSH, Profile: "B", Steps: "100k", YesSpendUSD: true, HourlyRateUSD: 2.0, MaxUSD: 5.0,
		StepTimeout: 30 * time.Minute, KeepSession: true, TTL: 10 * time.Hour,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("SSH Campaign(--keep-session --ttl 10h over MaxUSD) exit = %d, want 2", ExitCodeOf(err))
	}
	// Invalid TTL values rejected fail-closed.
	for _, tc := range []struct {
		keep, ssh bool
		ttl       time.Duration
	}{
		{false, false, -time.Second},
		{false, false, 51 * time.Minute},
		{false, true, 13 * time.Hour},
		{true, false, 51 * time.Minute},
		{true, true, 13 * time.Hour},
	} {
		if _, err := resolveEffectiveKeepSessionTTL(tc.keep, 3*time.Minute, tc.ttl, tc.ssh); err == nil {
			t.Errorf("resolveEffectiveKeepSessionTTL(%+v) expected error", tc)
		}
	}
	if got, err := resolveEffectiveKeepSessionTTL(true, 3*time.Minute, 0, false); err != nil || got != defaultKeepSessionTTL {
		t.Errorf("KeepSession default TTL = (%s, %v), want %s", got, err, defaultKeepSessionTTL)
	}
	if got, err := resolveEffectiveKeepSessionTTL(false, 3*time.Minute, 10*time.Minute, true); err != nil || got != 10*time.Minute {
		t.Errorf("non-KeepSession valid SSH TTL = (%s, %v), want 10m", got, err)
	}

	// 2. P0-1 (#6): SessionUp rejected on --provider ssh (both via req.Provider and orch.Provider).
	if _, err := orch.SessionUp(t.Context(), SessionUpRequest{
		Provider: ProviderSSH, GPUTier: "L4", YesSpendCU: true, MaxCU: 5.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("SessionUp(req.Provider=ssh) exit = %d, want 2", ExitCodeOf(err))
	}
	orchSSH := New(Config{Client: fc, Provider: ProviderSSH})
	if _, err := orchSSH.SessionUp(t.Context(), SessionUpRequest{
		GPUTier: "L4", YesSpendCU: true, MaxCU: 5.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("SessionUp(orch.Provider=ssh) exit = %d, want 2", ExitCodeOf(err))
	}
	if len(fc.Calls) != 0 {
		t.Fatalf("expected 0 remote calls after pre-flight rejections, got %v", fc.Calls)
	}

	// 3. P1-1 (#6): --burn-rate forbidden with --fallback-tier and --gpu best.
	if _, err := orch.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "A100", FallbackTier: true, YesSpendCU: true, MaxCU: 5.0, BurnRateOverride: 2.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Run(--fallback-tier --burn-rate) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "best", YesSpendCU: true, MaxCU: 5.0, BurnRateOverride: 2.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Run(--gpu best --burn-rate) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Probe(t.Context(), ProbeRequest{
		GPUTier: "A100", FallbackTier: true, YesSpendCU: true, MaxCU: 5.0, BurnRateOverride: 2.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Probe(--fallback-tier --burn-rate) exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.SessionUp(t.Context(), SessionUpRequest{
		GPUTier: "A100", FallbackTier: true, YesSpendCU: true, MaxCU: 5.0, BurnRateOverride: 2.0,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("SessionUp(--fallback-tier --burn-rate) exit = %d, want 2", ExitCodeOf(err))
	}

	// 4. SessionUp with FallbackTier A100 -> L4 populates SchemaVersion, RateVersion, BurnRateCUHour (L4), EstimatedMaxCU (L4), TTLSec, ExpiresAt.
	fcUp := colabcli.NewFakeClient()
	fcUp.NewErrQueue = []error{colabcli.ErrQuotaUnavailable, nil}
	orchUp := New(Config{Client: fcUp})
	upRep, err := orchUp.SessionUp(t.Context(), SessionUpRequest{
		SessionName:  "fc-fb-up",
		GPUTier:      "A100",
		FallbackTier: true,
		YesSpendCU:   true,
		MaxCU:        5.0,
		TTL:          10 * time.Minute,
	})
	if err != nil || !upRep.OK || upRep.GPUTier != "L4" || upRep.SchemaVersion != report.SchemaVersion || upRep.RateVersion != budget.RateVersion {
		t.Fatalf("SessionUp fallback = (%+v, %v)", upRep, err)
	}
	if upRep.BurnRateCUHour != budget.RateL4CUHour || upRep.TTLSec != 600 || upRep.ExpiresAt == "" || upRep.EstimatedMaxCU > 1.0 {
		t.Errorf("SessionUp fallback metrics unexpected: %+v", upRep)
	}

	// 5. Run with FallbackTier filters fallback candidates via PlanOffline + budget.Check and updates EstimatedMaxCU + RateVersion.
	_, _, bOutFB, err := prepareRunPreFlight(RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "A100", FallbackTier: true, YesSpendCU: true, MaxCU: 5.0, Timeout: 3 * time.Minute,
	}, false)
	if err != nil || len(bOutFB.Candidates) < 2 || bOutFB.Candidates[0].GPUTier != "A100" || bOutFB.Candidates[1].GPUTier != "L4" {
		t.Fatalf("prepareRunPreFlight(A100 FallbackTier) = (%+v, %v)", bOutFB, err)
	}
	if bOutFB.estimatedCUFor("L4") >= bOutFB.estimatedCUFor("A100") {
		t.Errorf("expected L4 EstimatedMaxCU (%.4f) < A100 (%.4f)", bOutFB.estimatedCUFor("L4"), bOutFB.estimatedCUFor("A100"))
	}

	// 6. P1-2 (#6): Plan uses ResolveBurnRateWithPolicy and warns on unmeasured/estimated/unrated tiers.
	planUnm, err := orch.Plan(PlanRequest{N: 1000, ProfileName: "T4", Mode: "gpu", AllowUnmeasured: false})
	if err != nil || planUnm.SchemaVersion != report.SchemaVersion || planUnm.RateVersion != budget.RateVersion || planUnm.EstimatedMaxCU != 0 || !containsSubstr(planUnm.Warnings, "unmeasured") {
		t.Fatalf("Plan(T4, allowUnmeasured=false) = (%+v, %v)", planUnm, err)
	}
	planEst, err := orch.Plan(PlanRequest{N: 1000, ProfileName: "T4", Mode: "gpu", AllowUnmeasured: true})
	if err != nil || planEst.BurnRateMeasured || planEst.BurnRateCUHour != budget.EstimatedT4CUHour || planEst.EstimatedMaxCU <= 0 || !containsSubstr(planEst.Warnings, "conservative estimate") {
		t.Fatalf("Plan(T4, allowUnmeasured=true) = (%+v, %v)", planEst, err)
	}
	planOvr, err := orch.Plan(PlanRequest{N: 1000, ProfileName: "T4", Mode: "gpu", BurnRateOverride: 4.5})
	if err != nil || planOvr.BurnRateCUHour != 4.5 || !containsSubstr(planOvr.Warnings, "explicit --burn-rate") {
		t.Fatalf("Plan(T4, override=4.5) = (%+v, %v)", planOvr, err)
	}
	planSSHNoRate, err := orch.Plan(PlanRequest{N: 1000, Provider: ProviderSSH, ProfileName: "A100-80", Mode: "gpu"})
	if err != nil || planSSHNoRate.TeardownNotice == "" || !containsSubstr(planSSHNoRate.Warnings, "--hourly-rate-usd") {
		t.Fatalf("Plan(SSH no rate) = (%+v, %v)", planSSHNoRate, err)
	}
}

func TestResumeRunIDAndBareResumeAutoDiscovery(t *testing.T) {
	t.Parallel()

	fc := colabcli.NewFakeClient()
	orch := New(Config{Client: fc})

	// 1. P0-2 pre-flight rejections (ExitUsage = 2 at 0 calls).
	for _, req := range []RunRequest{
		{N: 1000, Mode: "cpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, Checkpoint: true},
		{N: 1000, Mode: "cpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, Resume: true},
		{N: 1000, Mode: "cpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, ResumeRunID: "fibcolab-123"},
		{N: 1000, Mode: "cpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, CheckpointPolicy: "auto"},
		{N: 1000, Mode: "gpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, ResumeRunID: "../escape"},
		{N: 1000, Mode: "gpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, ResumeRunID: "not-prefixed"},
	} {
		if _, err := orch.Run(t.Context(), req); ExitCodeOf(err) != ExitUsage {
			t.Errorf("Run(%+v) exit = %d, want 2", req, ExitCodeOf(err))
		}
	}
	if _, err := orch.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, ResumeRunID: "../bad",
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("CrossVerify bad ResumeRunID exit = %d, want 2", ExitCodeOf(err))
	}
	if _, err := orch.Campaign(t.Context(), CampaignRequest{
		Provider: ProviderSSH, Profile: "B", Steps: "100k", Resume: true, DryRun: true,
	}); ExitCodeOf(err) != ExitUsage {
		t.Errorf("Campaign --resume exit = %d, want 2", ExitCodeOf(err))
	}

	// 2. parseCheckpointTargetN unit coverage.
	for _, tc := range []struct {
		raw  string
		want uint64
		ok   bool
	}{
		{`{"target_n":1000}`, 1000, true},
		{`[colab] banner` + "\n" + `{"target_n":"4390000000000"}`, 4_390_000_000_000, true},
		{`{"n":999}`, 999, true},
		{`{"other":1}`, 0, false},
		{`{bad`, 0, false},
		{"   ", 0, false},
		{`{"target_n":"abc"}`, 0, false},
	} {
		got, ok := parseCheckpointTargetN(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseCheckpointTargetN(%q) = (%d, %t), want (%d, %t)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}

	// 3. Explicit --resume-run-id and bare --resume (Cockpit) auto-discovery end-to-end.
	sampleCert := `{"cert_version":"titancert-v1.1","n":1000,"bitlen":695,"limbs":11,"engine":"cuda","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":7,"cert_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","ed25519_pubkey":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd","ed25519_sig":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`

	makeResumeOrch := func(t *testing.T, manifests map[string]string, lsEntries []string) (*Orchestrator, *[]string, *bool) {
		t.Helper()
		fcRes := colabcli.NewFakeClient()
		fcRes.Provider = ProviderSSH
		fcRes.LocalRootDir = t.TempDir()
		var lastCalcArgs []string
		var mkdirCreatedCkpt bool

		fcRes.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
			if len(argv) == 0 {
				return &colabcli.ExecResult{ExitCode: 2}, nil
			}
			switch argv[0] {
			case "ls":
				return &colabcli.ExecResult{ExitCode: 0, Stdout: strings.Join(lsEntries, "\n") + "\n"}, nil
			case "cat":
				if body, ok := manifests[argv[1]]; ok {
					return &colabcli.ExecResult{ExitCode: 0, Stdout: body}, nil
				}
				return &colabcli.ExecResult{ExitCode: 1, Stderr: "no such file"}, nil
			case "mkdir":
				for _, a := range argv[1:] {
					if strings.HasSuffix(a, "/ckpt") {
						mkdirCreatedCkpt = true
					}
				}
				return &colabcli.ExecResult{ExitCode: 0}, nil
			case "test", "chmod", "rm":
				return &colabcli.ExecResult{ExitCode: 0}, nil
			}
			joined := strings.Join(argv, " ")
			if strings.Contains(joined, " doctor ") {
				return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"ram_avail_bytes":64000000000,"ok":true}`}, nil
			}
			if strings.Contains(joined, " plan ") {
				return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"n":1000,"regime":"R1","ok":true}`}, nil
			}
			if strings.Contains(joined, " calc ") {
				lastCalcArgs = slices.Clone(argv)
				for i := 0; i+1 < len(argv); i++ {
					if argv[i] == "--cert-out" {
						dst := fcRes.MapRemotePath(argv[i+1])
						_ = os.MkdirAll(filepath.Dir(dst), 0o700)
						_ = os.WriteFile(dst, []byte(sampleCert), 0o600)
					}
				}
				return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"4.346656e+208"}`}, nil
			}
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}

		o := New(Config{
			Client:        fcRes,
			Provider:      ProviderSSH,
			RemoteWorkDir: "/var/tmp/fibcolab",
			LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
				return `{"verified":true,"status":"CERT_CONSISTENT_NOT_E2E_PROOF","ed25519_verified":true}`, "", 0, nil
			},
			BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
				_ = os.MkdirAll(opts.StagingDir, 0o700)
				stub := filepath.Join(opts.StagingDir, "fibtitan")
				_ = os.WriteFile(stub, []byte("x"), 0o600)
				return &bundle.LinuxArtifacts{FibtitanPath: stub, FibtitanSHA256: "aaaa1111bbbb2222", BundleSHA256: "cccc3333dddd4444"}, nil
			},
			BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
				return &bundle.HostArtifacts{FibtitanPath: "fibtitan"}, nil
			},
		})
		return o, &lastCalcArgs, &mkdirCreatedCkpt
	}

	// Explicit ResumeRunID matching target_n=1000 succeeds without creating empty ckpt/.
	oExplicit, calcArgs, mkCkpt := makeResumeOrch(t, map[string]string{
		"/var/tmp/fibcolab/fibcolab-prev-1/ckpt/checkpoint.json": `{"target_n":1000}`,
	}, nil)
	repExp, err := oExplicit.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, ResumeRunID: "fibcolab-prev-1",
	})
	if err != nil || !repExp.OK || *mkCkpt {
		t.Fatalf("explicit ResumeRunID = (%+v, %v, mkCkpt=%t)", repExp, err, *mkCkpt)
	}
	if got := findArgVal(*calcArgs, "--resume"); got != "/var/tmp/fibcolab/fibcolab-prev-1/ckpt" {
		t.Errorf("--resume arg = %q, want /var/tmp/fibcolab/fibcolab-prev-1/ckpt", got)
	}

	// Explicit ResumeRunID with wrong target_n fails closed before calc.
	oWrongN, calcArgsWrong, _ := makeResumeOrch(t, map[string]string{
		"/var/tmp/fibcolab/fibcolab-prev-1/ckpt/checkpoint.json": `{"target_n":999}`,
	}, nil)
	if _, rErr := oWrongN.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, ResumeRunID: "fibcolab-prev-1",
	}); ExitCodeOf(rErr) != ExitRuntimeIO || len(*calcArgsWrong) != 0 {
		t.Errorf("wrong target_n ResumeRunID err=%v calcArgs=%v, want ExitRuntimeIO and 0 calc calls", rErr, *calcArgsWrong)
	}

	// Bare --resume (Cockpit mode) skips mismatched fibcolab-wrong and selects fibcolab-match.
	oAuto, calcArgsAuto, mkCkptAuto := makeResumeOrch(t, map[string]string{
		"/var/tmp/fibcolab/fibcolab-wrong/ckpt/checkpoint.json": `{"target_n":500}`,
		"/var/tmp/fibcolab/fibcolab-match/ckpt/checkpoint.json": `{"target_n":1000}`,
	}, []string{"unrelated", "fibcolab-wrong", "fibcolab-match"})
	repAuto, err := oAuto.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, Resume: true,
	})
	if err != nil || !repAuto.OK || *mkCkptAuto {
		t.Fatalf("bare --resume auto-discovery = (%+v, %v, mkCkpt=%t)", repAuto, err, *mkCkptAuto)
	}
	if got := findArgVal(*calcArgsAuto, "--resume"); got != "/var/tmp/fibcolab/fibcolab-match/ckpt" {
		t.Errorf("auto-discovered --resume = %q, want /var/tmp/fibcolab/fibcolab-match/ckpt", got)
	}

	// Bare --resume with no matching checkpoint fails closed without running fibtitan calc.
	oNone, calcArgsNone, mkCkptNone := makeResumeOrch(t, map[string]string{}, []string{"fibcolab-empty"})
	if _, nErr := oNone.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, Resume: true,
	}); ExitCodeOf(nErr) != ExitRuntimeIO || len(*calcArgsNone) != 0 || *mkCkptNone {
		t.Errorf("bare --resume with no match err=%v calcArgs=%v mkCkpt=%t", nErr, *calcArgsNone, *mkCkptNone)
	}
}

func TestCryptoIdentityVerificationAndAtomicPublish(t *testing.T) {
	t.Parallel()

	// 1. Direct unit checks for verifyCertIdentity & verifyLocalCert Ed25519 guard.
	if err := verifyCertIdentity(nil, 100, "fib"); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("verifyCertIdentity(nil) exit = %d, want 3", ExitCodeOf(err))
	}
	if err := verifyCertIdentity(&report.NativeTitanCertificate{N: 99}, 100, "fib"); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("verifyCertIdentity(wrong N) exit = %d, want 3", ExitCodeOf(err))
	}
	if err := verifyCertIdentity(&report.NativeTitanCertificate{N: 100, Sequence: "lucas"}, 100, "fib"); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("verifyCertIdentity(wrong seq) exit = %d, want 3", ExitCodeOf(err))
	}
	if err := verifyCertIdentity(&report.NativeTitanCertificate{N: 100, Sequence: "bogus"}, 100, "fib"); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("verifyCertIdentity(invalid cert seq) exit = %d, want 3", ExitCodeOf(err))
	}
	orchNoEd := New(Config{
		Client: colabcli.NewFakeClient(),
		LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
			return `{"verified":true,"status":"CERT_CONSISTENT","ed25519_verified":false}`, "", 0, nil
		},
	})
	if _, err := orchNoEd.verifyLocalCert(t.Context(), "fibtitan", "cert.json", "local.pub"); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("verifyLocalCert(ed25519_verified=false with pubkey) exit = %d, want 3", ExitCodeOf(err))
	}

	// 2. Run: mismatched cert.N or tampered pulled .fibc MUST NOT write --cert-out or --pull-fibc.
	makeTamperedOrch := func(t *testing.T, certJSON string, fibcVerifyOK bool) *Orchestrator {
		t.Helper()
		fc := colabcli.NewFakeClient()
		fc.LocalRootDir = t.TempDir()
		fc.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
			joined := strings.Join(argv, " ")
			if strings.Contains(joined, " doctor ") {
				return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"ram_avail_bytes":55834574848,"ok":true}`}, nil
			}
			if strings.Contains(joined, " plan ") {
				return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"n":1000,"regime":"R1","ok":true}`}, nil
			}
			for i := 0; i+1 < len(argv); i++ {
				if argv[i] == "--cert-out" || argv[i] == "-cert-out" {
					dst := fc.MapRemotePath(argv[i+1])
					_ = os.MkdirAll(filepath.Dir(dst), 0o700)
					_ = os.WriteFile(dst, []byte(certJSON), 0o600)
				}
				if argv[i] == "-o" {
					dst := fc.MapRemotePath(argv[i+1])
					_ = os.MkdirAll(filepath.Dir(dst), 0o700)
					_ = os.WriteFile(dst, []byte("TAMPERED-FIBC-BYTES"), 0o600)
				}
			}
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"4.346656e+208"}`}, nil
		}
		return New(Config{
			Client: fc,
			LocalRunner: func(_ context.Context, _ string, argv []string) (string, string, int, error) {
				joined := strings.Join(argv, " ")
				if strings.Contains(joined, "-compare-cert") {
					return "CERT_COMPARE: MATCH\n", "", 0, nil
				}
				if strings.Contains(joined, "--challenge-primes") {
					if !fibcVerifyOK {
						return `{"verified":false,"status":"CORRUPT"}`, "bad hash", 3, nil
					}
					return `{"verified":true,"status":"VERIFIED_END_TO_END","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, "", 0, nil
				}
				return `{"verified":true,"status":"CERT_CONSISTENT","ed25519_verified":true}`, "", 0, nil
			},
			BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
				_ = os.MkdirAll(opts.StagingDir, 0o700)
				stub := filepath.Join(opts.StagingDir, "bin")
				_ = os.WriteFile(stub, []byte("x"), 0o600)
				return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, FibcalcSHA256: "1111", FibtitanSHA256: "2222", BundleSHA256: "3333"}, nil
			},
			BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
				return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
			},
		})
	}

	wrongNCert := `{"cert_version":"titancert-v1.1","n":999,"engine":"cuda","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":7}`
	outDir := t.TempDir()
	certOut := filepath.Join(outDir, "must-not-exist.cert.json")
	pullOut := filepath.Join(outDir, "must-not-exist.fibc")
	orchWrongN := makeTamperedOrch(t, wrongNCert, true)
	if _, err := orchWrongN.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0,
		CertOutPath: certOut, PullFIBCPath: pullOut,
	}); ExitCodeOf(err) != ExitVerifyFail {
		t.Fatalf("Run with cert.N=999 != 1000 exit = %d, want 3", ExitCodeOf(err))
	}
	if _, statErr := os.Stat(certOut); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("unverified cert leaked to --cert-out: %v", statErr)
	}
	if _, statErr := os.Stat(pullOut); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("unverified .fibc leaked to --pull-fibc: %v", statErr)
	}

	// Valid cert but tampered .fibc -> PullFIBCPath MUST NOT exist on disk (atomic publish-after-verify).
	validCert := `{"cert_version":"titancert-v1.1","n":1000,"engine":"cuda","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":7}`
	pullTampered := filepath.Join(outDir, "tampered.fibc")
	orchBadFIBC := makeTamperedOrch(t, validCert, false)
	if _, err := orchBadFIBC.Run(t.Context(), RunRequest{
		N: 1000, Mode: "gpu", GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, PullFIBCPath: pullTampered,
	}); ExitCodeOf(err) != ExitVerifyFail {
		t.Fatalf("Run with tampered .fibc exit = %d, want 3", ExitCodeOf(err))
	}
	if _, statErr := os.Stat(pullTampered); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("tampered .fibc leaked to final destination %s before verify: %v", pullTampered, statErr)
	}

	// CrossVerify rejects wrong cert.N and never writes --pull-fibc on tampered binary.
	if _, err := orchWrongN.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, CertOutPath: certOut, PullFIBCPath: pullOut,
	}); ExitCodeOf(err) != ExitVerifyFail {
		t.Fatalf("CrossVerify wrong cert.N exit = %d, want 3", ExitCodeOf(err))
	}
	if _, err := orchBadFIBC.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, PullFIBCPath: pullTampered,
	}); ExitCodeOf(err) != ExitVerifyFail {
		t.Fatalf("CrossVerify tampered .fibc exit = %d, want 3", ExitCodeOf(err))
	}
	if _, statErr := os.Stat(pullTampered); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("CrossVerify tampered .fibc leaked to %s: %v", pullTampered, statErr)
	}

	// Campaign step cert: mismatched N rejected with 0 files in publishOutDir; empty publishOutDir leaves CertPath empty (no temp leak).
	fcCamp := colabcli.NewFakeClient()
	fcCamp.LocalRootDir = t.TempDir()
	remoteOut := "/var/tmp/fibcolab/out"
	_ = os.MkdirAll(fcCamp.MapRemotePath(remoteOut), 0o700)
	_ = os.WriteFile(fcCamp.MapRemotePath(remoteOut+"/step.cert.json"), []byte(`{"cert_version":"1.1","n":999}`), 0o600)
	orchCamp := New(Config{
		Client: fcCamp,
		LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
			return `{"verified":true,"status":"CERT_CONSISTENT","ed25519_verified":true}`, "", 0, nil
		},
	})
	pubDir := t.TempDir()
	stepBad := &report.CampaignStepSummary{N: 1000, CertPath: remoteOut + "/step.cert.json"}
	if err := orchCamp.pullAndVerifyStepCert(t.Context(), "fc-1", remoteOut, stepBad, t.TempDir(), pubDir, "fibtitan", "pub", &report.CampaignReport{}); ExitCodeOf(err) != ExitVerifyFail {
		t.Fatalf("pullAndVerifyStepCert(wrong N) exit = %d, want 3", ExitCodeOf(err))
	}
	if entries, _ := os.ReadDir(pubDir); len(entries) != 0 {
		t.Errorf("unverified campaign cert leaked into OutDir: %v", entries)
	}

	_ = os.WriteFile(fcCamp.MapRemotePath(remoteOut+"/ok.cert.json"), []byte(`{"cert_version":"1.1","n":1000}`), 0o600)
	stepNoOut := &report.CampaignStepSummary{N: 1000, CertPath: remoteOut + "/ok.cert.json"}
	campRep := &report.CampaignReport{}
	if err := orchCamp.pullAndVerifyStepCert(t.Context(), "fc-1", remoteOut, stepNoOut, t.TempDir(), "", "fibtitan", "pub", campRep); err != nil {
		t.Fatalf("pullAndVerifyStepCert(no OutDir) err = %v", err)
	}
	if stepNoOut.CertPath != "" || len(campRep.CertPaths) != 0 {
		t.Errorf("omitted OutDir leaked temp path: step.CertPath=%q rep.CertPaths=%v", stepNoOut.CertPath, campRep.CertPaths)
	}
}

func TestV100ContractAlignmentErrorsAndCancellation(t *testing.T) {
	t.Parallel()

	// 1. AuthCheck rejects google-colab-cli < 0.8.1 fail-closed with ErrColabVersionUnsupported.
	fcOld := colabcli.NewFakeClient()
	fcOld.VersionStr = "0.7.9"
	orchOld := New(Config{Client: fcOld})
	authRep, err := orchOld.AuthCheck(t.Context())
	if ExitCodeOf(err) != ExitRuntimeIO || !errors.Is(err, colabcli.ErrColabVersionUnsupported) || ClassifyErrorCode(err) != ErrCodeBinaryMissing || authRep.OK || authRep.RemediationHint == "" {
		t.Fatalf("AuthCheck(0.7.9) = (%+v, %v)", authRep, err)
	}

	// 2. Probe populates IOBackendMode (via ExtraVMProbe fallback) and SpillFS on Colab AND warns on buffered_fadvise.
	fcProbe := colabcli.NewFakeClient()
	fcProbe.ExecHandler = func(_ context.Context, _ string, spec colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		if spec.Op == "probe" {
			raw, _ := json.Marshal(map[string]any{
				"gxx_version":     "13.3",
				"make_present":    true,
				"objdump_present": true,
				"readelf_present": true,
				"nproc_count":     8,
				"bash_present":    true,
				"avx2":            true,
				"bmi2":            true,
				"dev_shm_bytes":   uint64(8) << 30,
				"tmp_fs_type":     "overlayfs",
				"tmp_free_bytes":  uint64(150) << 30,
				"io_backend_mode": "buffered_fadvise",
			})
			return &colabcli.AgentResponse{RC: 0, DataJSON: raw}, nil
		}
		return &colabcli.AgentResponse{RC: 0}, nil
	}
	var probeErrBuf bytes.Buffer
	orchProbe := New(Config{Client: fcProbe, Stderr: &probeErrBuf})
	pRep, err := orchProbe.Probe(t.Context(), ProbeRequest{
		GPUTier: "L4", YesSpendCU: true, MaxCU: 1.0, Timeout: 2 * time.Minute,
	})
	if err != nil || !pRep.OK || pRep.IOBackendMode != "buffered_fadvise" || pRep.SpillFS != "overlayfs" || pRep.SchemaVersion != report.SchemaVersion || pRep.RateVersion != budget.RateVersion {
		t.Fatalf("Probe(buffered_fadvise) = (%+v, %v)", pRep, err)
	}
	if !strings.Contains(probeErrBuf.String(), "buffered_fadvise") {
		t.Errorf("expected buffered_fadvise warning on Probe stderr, got: %q", probeErrBuf.String())
	}

	// 3. probeVMInfo parses fibtitan plan --json even on ExitCode != 0 and passes --sequence / --checkpoint-policy.
	fcPlanFail := colabcli.NewFakeClient()
	fcPlanFail.LocalRootDir = t.TempDir()
	var planArgs []string
	fcPlanFail.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, " plan ") {
			planArgs = slices.Clone(argv)
			return &colabcli.ExecResult{
				ExitCode: 4,
				Stdout:   `{"n":1000000000,"sequence":"pair","regime":"R3","ok":false,"error_code":"ERR_PREFLIGHT_RAM","reason":"insufficient RAM"}`,
			}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchPlanFail := New(Config{Client: fcPlanFail})
	tr := "ssh"
	vm, err := orchPlanFail.probeVMInfo(t.Context(), "fc-1", "/content/fibtitan", "/tmp/spill", "", 1_000_000_000, "pair", "auto", &tr)
	if err != nil || vm.Plan == nil || vm.Plan.OK || vm.Plan.ErrorCode != "ERR_PREFLIGHT_RAM" {
		t.Fatalf("probeVMInfo(plan exit 4) = (%+v, %v)", vm, err)
	}
	if !slices.Contains(planArgs, "--sequence") || !slices.Contains(planArgs, "--checkpoint-policy") {
		t.Errorf("plan args missing --sequence or --checkpoint-policy: %v", planArgs)
	}
	if vErr := remoteprobe.ValidateVMForModeSeq(vm, 1_000_000_000, "pair", "gpu", false, false, false); !errors.Is(vErr, remoteprobe.ErrInsufficientRAM) {
		t.Errorf("ValidateVMForModeSeq(plan.OK=false RAM) err = %v, want ErrInsufficientRAM", vErr)
	}

	// 4. execRemote on ProviderSSH must NOT retry RunExec or log Colab fallback.
	fcSSHErr := colabcli.NewFakeClient()
	fcSSHErr.Provider = ProviderSSH
	fcSSHErr.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return nil, colabcli.ErrSSHUnavailable
	}
	execCalled := false
	fcSSHErr.ExecHandler = func(_ context.Context, _ string, _ colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		execCalled = true
		return &colabcli.AgentResponse{RC: 0}, nil
	}
	var sshErrBuf bytes.Buffer
	orchSSHErr := New(Config{Client: fcSSHErr, Provider: ProviderSSH, Stderr: &sshErrBuf})
	if _, _, eErr := orchSSHErr.execRemote(t.Context(), "fc-1", []string{"echo"}, "ssh"); !errors.Is(eErr, colabcli.ErrSSHUnavailable) || execCalled || strings.Contains(sshErrBuf.String(), "colab exec") {
		t.Errorf("SSH execRemote unexpected fallback: err=%v execCalled=%t stderr=%q", eErr, execCalled, sshErrBuf.String())
	}

	// 5. buildAndTestRemoteCUDA removes faulty fibtitan-cuda on fibc_sha256 self-test mismatch.
	fcSelf := colabcli.NewFakeClient()
	var removedCUDA bool
	var sawSpillDir bool
	fcSelf.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		switch {
		case strings.HasPrefix(joined, "test -x"):
			return &colabcli.ExecResult{ExitCode: 0}, nil
		case strings.HasPrefix(joined, "rm -f") && strings.Contains(joined, "fibtitan-cuda"):
			removedCUDA = true
			return &colabcli.ExecResult{ExitCode: 0}, nil
		case strings.Contains(joined, "--engine cuda"):
			sawSpillDir = slices.Contains(argv, "--spill-dir")
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"1.95e+208987","fibc_sha256":"aaaa"}`}, nil
		case strings.Contains(joined, "--engine inproc"):
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"1.95e+208987","fibc_sha256":"bbbb"}`}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchSelf := New(Config{Client: fcSelf})
	dpSelf := &deployedPaths{
		CacheRoot:    "/content/fibcolab/cache/engines/e1",
		FibtitanPath: "/content/fibcolab/cache/bin/b1/fibtitan",
		WorkerDir:    "/content/fibcolab/cache/engines/e1/build",
		SpillDir:     "/tmp/fibcolab-1/spill",
		Transport:    "ssh",
	}
	if sErr := orchSelf.buildAndTestRemoteCUDA(t.Context(), "fc-1", dpSelf, &remoteprobe.VMInfo{Extra: &remoteprobe.ExtraVMProbe{GPUComputeCap: "7.5"}}); ExitCodeOf(sErr) != ExitVerifyFail {
		t.Errorf("self-test fibc_sha256 mismatch exit = %d, want 3", ExitCodeOf(sErr))
	}
	if !removedCUDA || !sawSpillDir {
		t.Errorf("expected rm -f fibtitan-cuda (%t) and --spill-dir (%t) during self-test", removedCUDA, sawSpillDir)
	}

	// 6. Campaign dry-run TBW projection + --max-tbw-gib fail-closed + 24h clamping warning + buildRemoteCampaignArgs.
	var campWarnBuf bytes.Buffer
	orchCamp := New(Config{Client: colabcli.NewFakeClient(), Provider: ProviderSSH, Stderr: &campWarnBuf})
	dryTBW, tbwErr := orchCamp.Campaign(t.Context(), CampaignRequest{
		Provider:    ProviderSSH,
		Profile:     "B",
		DryRun:      true,
		MaxTBWGiB:   1,
		StepTimeout: 10 * time.Hour, // 3 * 10h = 30h -> clamped to 24h with warning
	})
	if ExitCodeOf(tbwErr) != ExitRuntimeIO || dryTBW == nil || dryTBW.OverallStatus != "ABORT_TBW" || dryTBW.ProjectedTBWGiB <= 1.0 || dryTBW.ReportSchemaVersion != report.SchemaVersion {
		t.Fatalf("Campaign dry-run MaxTBWGiB = (%+v, %v)", dryTBW, tbwErr)
	}
	if !strings.Contains(campWarnBuf.String(), "24h") {
		t.Errorf("expected 24h auto-clamp warning on stderr, got %q", campWarnBuf.String())
	}
	campArgs := buildRemoteCampaignArgs(t.Context(), &deployedPaths{FibtitanPath: "/bin/fibtitan", WorkerDir: "/w", EngineBuilt: "cpu"}, CampaignRequest{
		Profile: "B", MerkleChunk: "32M", StepTimeout: time.Hour,
	}, "/spill", "/ckpt", "/out", "/seed")
	if findArgVal(campArgs, "--merkle-chunk") != "32M" || findArgVal(campArgs, "--engine") != "cpu" {
		t.Errorf("buildRemoteCampaignArgs missing --merkle-chunk or --engine: %v", campArgs)
	}

	// 7. New exitnorm sentinels + canceled context preserves ExitTimeout (5) & ErrCodeCanceled.
	if ExitCodeOf(remoteprobe.ErrInvalidNTTLen) != ExitUsage || ExitCodeOf(budget.ErrInvalidProvisionOverhead) != ExitUsage {
		t.Error("expected ErrInvalidNTTLen and ErrInvalidProvisionOverhead -> ExitUsage")
	}
	if ClassifyErrorCode(remoteprobe.ErrExceedsColabLimit) != ErrCodePreflightDisk ||
		ClassifyErrorCode(remoteprobe.ErrCUDAAarch64Unsupported) != ErrCodeToolchainMissing ||
		ClassifyErrorCode(colabcli.ErrColabVersionUnsupported) != ErrCodeBinaryMissing {
		t.Error("unexpected ClassifyErrorCode for v1.0.0 sentinels")
	}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	fcCan := colabcli.NewFakeClient()
	fcCan.SSHHandler = func(ctx context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return nil, ctx.Err()
	}
	orchCan := New(Config{
		Client: fcCan,
		LocalRunner: func(ctx context.Context, _ string, _ []string) (string, string, int, error) {
			return "", "", -1, ctx.Err()
		},
	})
	if _, cErr := orchCan.deployRemoteBinaries(canceledCtx, "fc-1", &bundle.LinuxArtifacts{BundleSHA256: "abc"}, false, ""); ExitCodeOf(cErr) != ExitTimeout || ClassifyErrorCode(cErr) != ErrCodeCanceled {
		t.Errorf("deployRemoteBinaries canceled = (exit=%d code=%s), want (5, ERR_CANCELED)", ExitCodeOf(cErr), ClassifyErrorCode(cErr))
	}
	if _, cErr := orchCan.verifyLocalCert(canceledCtx, "fibtitan", "c.json", "pub"); ExitCodeOf(cErr) != ExitTimeout || ClassifyErrorCode(cErr) != ErrCodeCanceled {
		t.Errorf("verifyLocalCert canceled = (exit=%d code=%s), want (5, ERR_CANCELED)", ExitCodeOf(cErr), ClassifyErrorCode(cErr))
	}
	if _, cErr := orchCan.verifyLocalFIBC(canceledCtx, "fibtitan", "a.fibc", 16, "16M", ""); ExitCodeOf(cErr) != ExitTimeout || ClassifyErrorCode(cErr) != ErrCodeCanceled {
		t.Errorf("verifyLocalFIBC canceled = (exit=%d code=%s), want (5, ERR_CANCELED)", ExitCodeOf(cErr), ClassifyErrorCode(cErr))
	}
	if _, cErr := orchCan.compareLocalCerts(canceledCtx, "fibcalc", "c.json", "g.json", "pub"); ExitCodeOf(cErr) != ExitTimeout || ClassifyErrorCode(cErr) != ErrCodeCanceled {
		t.Errorf("compareLocalCerts canceled = (exit=%d code=%s), want (5, ERR_CANCELED)", ExitCodeOf(cErr), ClassifyErrorCode(cErr))
	}
	if cErr := orchCan.runPostBuildCUDASelfTest(canceledCtx, "fc-1", dpSelf, nil); ExitCodeOf(cErr) != ExitTimeout || ClassifyErrorCode(cErr) != ErrCodeCanceled {
		t.Errorf("runPostBuildCUDASelfTest canceled = (exit=%d code=%s), want (5, ERR_CANCELED)", ExitCodeOf(cErr), ClassifyErrorCode(cErr))
	}
	if _, cErr := orchCan.probeRemoteDoctor(canceledCtx, "fc-1", "/bin/fibtitan", "/tmp", &tr); ExitCodeOf(cErr) != ExitTimeout {
		t.Errorf("probeRemoteDoctor canceled exit = %d, want 5", ExitCodeOf(cErr))
	}
	if _, cErr := orchCan.probeRemotePlan(canceledCtx, "fc-1", "/bin/fibtitan", "/tmp", 100, "fib", "", &tr); ExitCodeOf(cErr) != ExitTimeout {
		t.Errorf("probeRemotePlan canceled exit = %d, want 5", ExitCodeOf(cErr))
	}
	// Stop on SSH sets Provider & TeardownNotice and targets SessionName.
	fcSSHStop := colabcli.NewFakeClient()
	fcSSHStop.Provider = ProviderSSH
	fcSSHStop.Active = []colabcli.SessionInfo{{Name: "fibcolab-stop-1", Endpoint: "ssh://u@h:22"}}
	orchSSHStop := New(Config{Client: fcSSHStop, Provider: ProviderSSH})
	stopRep, err := orchSSHStop.Stop(t.Context(), StopRequest{All: true})
	if err != nil || !stopRep.OK || stopRep.Provider != ProviderSSH || stopRep.TeardownNotice == "" || !slices.Contains(stopRep.StoppedSessions, "fibcolab-stop-1") {
		t.Fatalf("SSH Stop --all = (%+v, %v)", stopRep, err)
	}
}

func TestAdditionalOrchestratorBranchesAndEdgeCases(t *testing.T) {
	t.Parallel()

	// 1. exitnorm helpers.
	if WithExitCode(ExitUsage, nil) != nil {
		t.Error("WithExitCode(nil) should be nil")
	}
	if ClassifyErrorCode(nil) != ErrCodeOK {
		t.Error("ClassifyErrorCode(nil) != OK")
	}
	if ClassifyErrorCode(WithExitCode(ExitTimeout, errors.New("t"))) != ErrCodeTimeout {
		t.Error("ClassifyErrorCode(ExitTimeout) != ERR_TIMEOUT")
	}
	if ClassifyErrorCode(WithExitCode(ExitUsage, errors.New("u"))) != ErrCodeUsage {
		t.Error("ClassifyErrorCode(ExitUsage) != ERR_USAGE")
	}
	if ClassifyErrorCode(errors.New("plain")) != ErrCodeRuntimeIO {
		t.Error("ClassifyErrorCode(plain) != ERR_RUNTIME_IO")
	}
	if exitCodeForOp(WithExitCode(ExitVerifyFail, errors.New("v")), ExitRuntimeIO) != ExitVerifyFail {
		t.Error("exitCodeForOp did not preserve ExitError code")
	}

	// 2. Small helper edge cases in orchestrator.go and lease.go.
	if shortDigestKey("", "") != "default" || shortDigestKey("0123456789abcdef999", "") != "0123456789abcdef" {
		t.Error("shortDigestKey unexpected")
	}
	if stderrOrEmpty(nil) != "" || stdoutOrEmpty(nil) != "" {
		t.Error("nil ExecResult helpers must return empty string")
	}
	if remainingTimeout(t.Context(), 0) != time.Minute {
		t.Error("remainingTimeout(0) != 1m")
	}
	expiredCtx, expCancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer expCancel()
	if remainingTimeout(expiredCtx, 5*time.Minute) != time.Second {
		t.Error("remainingTimeout(expired) != 1s")
	}
	if spec := buildAgentSpecWithDeadline(expiredCtx, colabcli.AgentSpec{Op: "exec"}); spec.TimeoutSec != 1 || spec.Nonce == "" {
		t.Errorf("buildAgentSpecWithDeadline(expired) = %+v", spec)
	}
	farCtx, farCancel := context.WithDeadline(t.Context(), time.Now().Add(48*time.Hour))
	defer farCancel()
	if spec := buildAgentSpecWithDeadline(farCtx, colabcli.AgentSpec{Op: "exec"}); spec.TimeoutSec != 86400 {
		t.Errorf("buildAgentSpecWithDeadline(>24h) TimeoutSec = %d, want 86400", spec.TimeoutSec)
	}
	if err := publishStagedFileAtomic(filepath.Join(t.TempDir(), "missing"), filepath.Join(t.TempDir(), "out"), 1024); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("publishStagedFileAtomic(missing) exit = %d, want 4", ExitCodeOf(err))
	}
	if liveRAMForFibcalc(&remoteprobe.VMInfo{Extra: &remoteprobe.ExtraVMProbe{RAMAvailBytes: 4096}}) != 4096 {
		t.Error("liveRAMForFibcalc Extra fallback failed")
	}
	(*SessionLease)(nil).Release()
	removeEphemeralConfigFile(filepath.Join(t.TempDir(), "nonexistent.json"))

	// SSH stopOnRelease failure logs warning + TeardownNotice; shredRemoteDir works on canceled ctx.
	fcStopFail := colabcli.NewFakeClient()
	fcStopFail.Provider = ProviderSSH
	fcStopFail.StopErrQueue = []error{errors.New("ssh down")}
	var stopWarn bytes.Buffer
	sshFailLease := &SessionLease{
		Client:      fcStopFail,
		Provider:    ProviderSSH,
		SessionName: "fibcolab-stop-fail",
		Stderr:      &stopWarn,
		Purged:      true,
	}
	sshFailLease.Release()
	if !strings.Contains(stopWarn.String(), report.DefaultSSHTeardownNotice) {
		t.Errorf("SSH stopOnRelease failure missing TeardownNotice: %q", stopWarn.String())
	}
	orchShred := New(Config{Client: colabcli.NewFakeClient()})
	orchShred.shredRemoteDir(expiredCtx, "fc-1", "/dev/shm/fibcolab-x", "")

	// 3. uploadIfMissing, ensureRemoteEnginesExtracted, buildRemoteNativeWorker cached & error paths, mkdirRemote rc=1.
	fcUp := colabcli.NewFakeClient()
	fcUp.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) > 0 && argv[0] == "test" {
			return &colabcli.ExecResult{ExitCode: 1}, nil
		}
		if len(argv) > 0 && argv[0] == "chmod" {
			return &colabcli.ExecResult{ExitCode: 1, Stderr: "chmod denied"}, nil
		}
		if len(argv) > 0 && argv[0] == "tar" {
			return &colabcli.ExecResult{ExitCode: 1, Stderr: "corrupt tar"}, nil
		}
		if len(argv) > 0 && argv[0] == "mkdir" {
			return &colabcli.ExecResult{ExitCode: 1, Stderr: "mkdir denied"}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchUp := New(Config{Client: fcUp})
	tmpFile := filepath.Join(t.TempDir(), "bin")
	_ = os.WriteFile(tmpFile, []byte("x"), 0o600)
	tr := "ssh"
	if err := orchUp.uploadIfMissing(t.Context(), "fc-1", tmpFile, "/tmp/bin", true, &tr); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("uploadIfMissing chmod fail exit = %d, want 4", ExitCodeOf(err))
	}
	fcUp.UploadErr = errors.New("upload broken")
	if err := orchUp.uploadIfMissing(t.Context(), "fc-1", tmpFile, "/tmp/bin", false, &tr); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("uploadIfMissing upload fail exit = %d, want 4", ExitCodeOf(err))
	}
	fcUp.UploadErr = nil
	dpErr := &deployedPaths{CacheRoot: "/tmp/c", WorkerDir: "/tmp/c/build", Transport: "ssh"}
	if err := orchUp.ensureRemoteEnginesExtracted(t.Context(), "fc-1", tmpFile, dpErr); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("ensureRemoteEnginesExtracted tar fail exit = %d, want 4", ExitCodeOf(err))
	}
	if err := orchUp.mkdirRemote(t.Context(), "fc-1", []string{"/tmp/x"}, "test dir", dpErr); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("mkdirRemote rc=1 exit = %d, want 4", ExitCodeOf(err))
	}
	if _, err := orchUp.deployRemoteBinaries(t.Context(), "fc-1", &bundle.LinuxArtifacts{BundleSHA256: "abc"}, false, ""); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("deployRemoteBinaries mkdir rc=1 exit = %d, want 4", ExitCodeOf(err))
	}

	// Cached CUDA worker skips tar -xzf completely.
	var sawTar bool
	fcCached := colabcli.NewFakeClient()
	fcCached.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		joined := strings.Join(argv, " ")
		switch {
		case len(argv) > 0 && argv[0] == "tar":
			sawTar = true
			return &colabcli.ExecResult{ExitCode: 0}, nil
		case strings.HasPrefix(joined, "test -x"):
			return &colabcli.ExecResult{ExitCode: 0}, nil
		case strings.Contains(joined, " calc "):
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"1.95e+208987","fibc_sha256":"abcd"}`}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchCached := New(Config{Client: fcCached})
	dpCached := &deployedPaths{CacheRoot: "/c", FibtitanPath: "/bin/fibtitan", WorkerDir: "/c/build", Transport: "ssh"}
	if eng, err := orchCached.buildRemoteNativeWorker(t.Context(), "fc-1", tmpFile, dpCached, nil, true, false); err != nil || eng != "cuda" || sawTar {
		t.Errorf("cached CUDA worker = (%q, %v, sawTar=%t), want (cuda, nil, false)", eng, err, sawTar)
	}

	// CPU worker build failure returns ExitRuntimeIO.
	fcCPUFail := colabcli.NewFakeClient()
	fcCPUFail.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) > 0 && argv[0] == "test" {
			return &colabcli.ExecResult{ExitCode: 1}, nil
		}
		if len(argv) > 0 && argv[0] == "make" {
			return &colabcli.ExecResult{ExitCode: 2, Stderr: "g++ error"}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchCPUFail := New(Config{Client: fcCPUFail})
	if _, err := orchCPUFail.buildRemoteCPUWorker(t.Context(), "fc-1", &deployedPaths{CacheRoot: "/c", WorkerDir: "/c/build", Transport: "ssh"}); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("buildRemoteCPUWorker rc=2 exit = %d, want 4", ExitCodeOf(err))
	}

	// 4. CrossVerify error branches: DownloadErr, loadCrossVerifyCertPair invalid JSON, cmp.Match=false, bare --resume.
	badJSONPath := filepath.Join(t.TempDir(), "bad.json")
	validJSONPath := filepath.Join(t.TempDir(), "ok.json")
	_ = os.WriteFile(badJSONPath, []byte("{bad"), 0o600)
	_ = os.WriteFile(validJSONPath, []byte(`{"cert_version":"1.1","n":10}`), 0o600)
	if _, _, _, lErr := loadCrossVerifyCertPair(validJSONPath, filepath.Join(t.TempDir(), "missing")); ExitCodeOf(lErr) != ExitVerifyFail {
		t.Errorf("loadCrossVerifyCertPair missing GPU exit = %d, want 3", ExitCodeOf(lErr))
	}
	if _, _, _, lErr := loadCrossVerifyCertPair(badJSONPath, validJSONPath); ExitCodeOf(lErr) != ExitVerifyFail {
		t.Errorf("loadCrossVerifyCertPair bad CPU JSON exit = %d, want 3", ExitCodeOf(lErr))
	}
	if _, _, _, lErr := loadCrossVerifyCertPair(validJSONPath, badJSONPath); ExitCodeOf(lErr) != ExitVerifyFail {
		t.Errorf("loadCrossVerifyCertPair bad GPU JSON exit = %d, want 3", ExitCodeOf(lErr))
	}
	// CrossVerify comparison mismatch (different sci/fibc_sha256).
	cpuCertDiff := filepath.Join(t.TempDir(), "cpu.cert.json")
	gpuCertDiff := filepath.Join(t.TempDir(), "gpu.cert.json")
	_ = os.WriteFile(cpuCertDiff, []byte(`{"cert_version":"1.1","n":10,"sci":"5.5e+1","sci_precision":7,"fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`), 0o600)
	_ = os.WriteFile(gpuCertDiff, []byte(`{"cert_version":"1.1","n":10,"sci":"9.9e+1","sci_precision":7,"fibc_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`), 0o600)
	orchCmpDiff := New(Config{
		Client: colabcli.NewFakeClient(),
		LocalRunner: func(_ context.Context, _ string, argv []string) (string, string, int, error) {
			if slices.Contains(argv, "-compare-cert") {
				return "CERT_COMPARE: MATCH\n", "", 0, nil
			}
			return `{"verified":true,"status":"CERT_CONSISTENT","ed25519_verified":true}`, "", 0, nil
		},
	})
	if err := orchCmpDiff.finalizeCrossVerifyLocal(t.Context(), &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, cpuCertDiff, gpuCertDiff, "", "pub", CrossVerifyRequest{N: 10, Sequence: "fib"}, &report.RunReport{}); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("finalizeCrossVerifyLocal diff exit = %d, want 3", ExitCodeOf(err))
	}

	// Download failure in Run and CrossVerify.
	fcDLErr := colabcli.NewFakeClient()
	fcDLErr.DownloadErr = errors.New("network cut")
	orchDLErr := New(Config{Client: fcDLErr})
	if err := orchDLErr.downloadAndPurgeRun(t.Context(), &SessionLease{SessionName: "fc-1"}, "/dev/shm/c", filepath.Join(t.TempDir(), "c"), "", "", RunRequest{}); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("downloadAndPurgeRun err exit = %d, want 4", ExitCodeOf(err))
	}
	if err := orchDLErr.downloadAndPurgeCrossVerify(t.Context(), &SessionLease{SessionName: "fc-1"}, "/dev/shm/cpu", "/dev/shm/gpu", filepath.Join(t.TempDir(), "cpu"), filepath.Join(t.TempDir(), "gpu")); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("downloadAndPurgeCrossVerify err exit = %d, want 4", ExitCodeOf(err))
	}

	// 5. Campaign dry-run infeasible step + invalid step cert basename "." + bad persist path.
	orchCamp := New(Config{Client: colabcli.NewFakeClient(), Provider: ProviderSSH})
	if _, err := orchCamp.Campaign(t.Context(), CampaignRequest{
		Provider: ProviderSSH, Profile: "B", Steps: "10T", DryRun: true,
	}); ExitCodeOf(err) != ExitRuntimeIO {
		t.Errorf("Campaign dry-run 10T infeasible exit = %d, want 4", ExitCodeOf(err))
	}
	if _, err := validateRemoteStepCertBaseName("."); ExitCodeOf(err) != ExitVerifyFail {
		t.Errorf("validateRemoteStepCertBaseName(.) exit = %d, want 3", ExitCodeOf(err))
	}
	if err := persistCampaignReport(CampaignRequest{ReportOutPath: t.TempDir()}, &report.CampaignReport{}); err == nil {
		t.Error("expected error writing campaign report to existing directory")
	}

	// 6. CrossVerify SSH bare --resume end-to-end (exercises prepareRemoteCrossVerifyEnv resume + checkpoint paths).
	fcXRes := colabcli.NewFakeClient()
	fcXRes.Provider = ProviderSSH
	fcXRes.LocalRootDir = t.TempDir()
	sampleXCert := `{"cert_version":"titancert-v1.1","n":1000,"bitlen":695,"limbs":11,"engine":"cpu","regime":"R1","fibc_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","boundary_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","sci":"4.346656e+208","sci_precision":34,"cert_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","ed25519_pubkey":"dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd","ed25519_sig":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`
	fcXRes.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) == 0 {
			return &colabcli.ExecResult{ExitCode: 2}, nil
		}
		switch argv[0] {
		case "ls":
			return &colabcli.ExecResult{ExitCode: 0, Stdout: "fibcolab-xver-prev\n"}, nil
		case "cat":
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"target_n":1000}`}, nil
		case "mkdir", "chmod", "test", "rm":
			return &colabcli.ExecResult{ExitCode: 0}, nil
		}
		joined := strings.Join(argv, " ")
		if strings.Contains(joined, " doctor ") {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"ram_avail_bytes":64000000000,"ok":true}`}, nil
		}
		if strings.Contains(joined, " plan ") {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"n":1000,"regime":"R1","ok":true}`}, nil
		}
		for i := 0; i+1 < len(argv); i++ {
			if argv[i] == "-cert-out" || argv[i] == "--cert-out" {
				dst := fcXRes.MapRemotePath(argv[i+1])
				_ = os.MkdirAll(filepath.Dir(dst), 0o700)
				_ = os.WriteFile(dst, []byte(sampleXCert), 0o600)
			}
		}
		return &colabcli.ExecResult{ExitCode: 0, Stdout: `{"sci":"4.346656e+208"}`}, nil
	}
	orchXRes := New(Config{
		Client:        fcXRes,
		Provider:      ProviderSSH,
		RemoteWorkDir: "/var/tmp/fibcolab",
		LocalRunner: func(_ context.Context, _ string, argv []string) (string, string, int, error) {
			if slices.Contains(argv, "-compare-cert") {
				return "CERT_COMPARE: MATCH\n", "", 0, nil
			}
			return `{"verified":true,"status":"CERT_CONSISTENT","ed25519_verified":true}`, "", 0, nil
		},
		BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
			_ = os.MkdirAll(opts.StagingDir, 0o700)
			stub := filepath.Join(opts.StagingDir, "stub")
			_ = os.WriteFile(stub, []byte("x"), 0o600)
			return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, BundleSHA256: "deadbeef01234567"}, nil
		},
		BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
			return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
		},
	})
	xRep, xErr := orchXRes.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, Resume: true,
	})
	if xErr != nil || !xRep.OK || xRep.ProofStatus != report.ProofRemoteDualEngine {
		t.Fatalf("SSH CrossVerify bare --resume = (%+v, %v)", xRep, xErr)
	}
	// CrossVerify with Checkpoint=true (non-resume) creates ckpt dir cleanly.
	if xCkptRep, xCkptErr := orchXRes.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0,
		Timeout: 10 * time.Minute, Checkpoint: true,
	}); xCkptErr != nil || !xCkptRep.OK {
		t.Fatalf("SSH CrossVerify Checkpoint=true = (%+v, %v)", xCkptRep, xCkptErr)
	}
}

func TestOrchestratorErrorPathsForV100(t *testing.T) {
	t.Parallel()

	// 1. checkRemoteCheckpointMatchesN & resolveRemoteResumeCkptDir error paths.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	fcErr := colabcli.NewFakeClient()
	fcErr.SSHHandler = func(ctx context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("ssh transport error")
	}
	orchErr := New(Config{Client: fcErr, Provider: ProviderSSH})
	dp := &deployedPaths{Transport: "ssh"}
	if _, cErr := orchErr.checkRemoteCheckpointMatchesN(canceledCtx, "fc-1", "/tmp/c", 100, dp); ExitCodeOf(cErr) != ExitTimeout {
		t.Errorf("checkRemoteCheckpointMatchesN canceled exit = %d, want 5", ExitCodeOf(cErr))
	}
	if ok, cErr := orchErr.checkRemoteCheckpointMatchesN(t.Context(), "fc-1", "/tmp/c", 100, dp); cErr != nil || ok {
		t.Errorf("checkRemoteCheckpointMatchesN transport err = (%t, %v), want (false, nil)", ok, cErr)
	}
	if _, rErr := orchErr.resolveRemoteResumeCkptDir(canceledCtx, &SessionLease{SessionName: "fc-1"}, dp, 100, "", true, "/var/tmp/fc"); ExitCodeOf(rErr) != ExitTimeout {
		t.Errorf("resolveRemoteResumeCkptDir canceled ls exit = %d, want 5", ExitCodeOf(rErr))
	}
	fcLsFail := colabcli.NewFakeClient()
	fcLsFail.SSHHandler = func(_ context.Context, _ string, _ []string) (*colabcli.ExecResult, error) {
		return &colabcli.ExecResult{ExitCode: 2, Stderr: "ls failed"}, nil
	}
	if _, rErr := New(Config{Client: fcLsFail}).resolveRemoteResumeCkptDir(t.Context(), &SessionLease{SessionName: "fc-1"}, dp, 100, "", false, ""); ExitCodeOf(rErr) != ExitRuntimeIO {
		t.Errorf("resolveRemoteResumeCkptDir ls rc=2 exit = %d, want 4", ExitCodeOf(rErr))
	}

	// 2. probeExtraVM & writeRemoteSecret transport/parse errors.
	fcExecBad := colabcli.NewFakeClient()
	fcExecBad.ExecHandler = func(ctx context.Context, _ string, _ colabcli.AgentSpec) (*colabcli.AgentResponse, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return &colabcli.AgentResponse{RC: 0, DataJSON: []byte("{bad")}, nil
	}
	orchExecBad := New(Config{Client: fcExecBad})
	if _, pErr := orchExecBad.probeExtraVM(t.Context(), "fc-1", ""); ExitCodeOf(pErr) != ExitRuntimeIO {
		t.Errorf("probeExtraVM bad JSON exit = %d, want 4", ExitCodeOf(pErr))
	}
	if _, pErr := orchExecBad.probeExtraVM(canceledCtx, "fc-1", ""); ExitCodeOf(pErr) != ExitTimeout {
		t.Errorf("probeExtraVM canceled exit = %d, want 5", ExitCodeOf(pErr))
	}
	if wErr := orchExecBad.writeRemoteSecret(canceledCtx, "fc-1", "/dev/shm/x/seed", []byte("s")); ExitCodeOf(wErr) != ExitTimeout {
		t.Errorf("writeRemoteSecret canceled exit = %d, want 5", ExitCodeOf(wErr))
	}

	// 3. validateProbeBudget, shouldFallbackAttempt, remoteWorkDir, verifyRemoteCrossVerifyDigests.
	if _, vErr := validateProbeBudget(ProbeRequest{GPUTier: "bogus", YesSpendCU: true, MaxCU: 1.0}, 2*time.Minute, false); vErr == nil {
		t.Error("expected validateProbeBudget error on bogus tier")
	}
	if _, vErr := validateProbeBudget(ProbeRequest{GPUTier: "best", YesSpendCU: true, MaxCU: 0.001}, 2*time.Minute, false); vErr == nil {
		t.Error("expected validateProbeBudget error on best with tiny MaxCU")
	}
	if shouldFallbackAttempt(canceledCtx, colabcli.ErrQuotaUnavailable, true) {
		t.Error("shouldFallbackAttempt must return false when sweepCtx is canceled")
	}
	orchNoWork := New(Config{Client: colabcli.NewFakeClient()})
	if orchNoWork.remoteWorkDir("/custom/dir/") != "/custom/dir" || orchNoWork.remoteWorkDir("") != colabcli.DefaultRemoteWorkDir {
		t.Error("remoteWorkDir fallback mismatch")
	}
	if dErr := verifyRemoteCrossVerifyDigests(remoteprobe.SequenceFib, &fibtitanVerifyJSON{FIBCSHA256: "aaa"}, &fibtitanVerifyJSON{FIBCSHA256: "bbb"}); ExitCodeOf(dErr) != ExitVerifyFail {
		t.Errorf("verifyRemoteCrossVerifyDigests fib mismatch exit = %d, want 3", ExitCodeOf(dErr))
	}

	// 4. verifyLocalCert malformed JSON, finalizeRunOutput write error, verifyStagedStepCert malformed JSON & publish collision.
	orchBadJSON := New(Config{
		Client: colabcli.NewFakeClient(),
		LocalRunner: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
			return "{not-json", "", 0, nil
		},
	})
	if _, vErr := orchBadJSON.verifyLocalCert(t.Context(), "fibtitan", "c.json", ""); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyLocalCert bad JSON exit = %d, want 3", ExitCodeOf(vErr))
	}
	if _, vErr := orchBadJSON.verifyLocalFIBC(t.Context(), "fibtitan", "a.fibc", 16, "16M", ""); ExitCodeOf(vErr) != ExitVerifyFail {
		t.Errorf("verifyLocalFIBC bad JSON exit = %d, want 3", ExitCodeOf(vErr))
	}
	if _, fErr := finalizeRunOutput(&report.RunReport{}, &SessionLease{}, time.Now(), t.TempDir(), nil); ExitCodeOf(fErr) != ExitRuntimeIO {
		t.Errorf("finalizeRunOutput dir path exit = %d, want 4", ExitCodeOf(fErr))
	}
	badStepFile := filepath.Join(t.TempDir(), "bad.cert.json")
	_ = os.WriteFile(badStepFile, []byte("{bad"), 0o600)
	if _, sErr := orchBadJSON.verifyStagedStepCert(t.Context(), badStepFile, "bad.cert.json", 10, "fib", 4096, "fibtitan", ""); ExitCodeOf(sErr) != ExitVerifyFail {
		t.Errorf("verifyStagedStepCert bad JSON exit = %d, want 3", ExitCodeOf(sErr))
	}
	if _, sErr := orchBadJSON.verifyStagedStepCert(t.Context(), filepath.Join(t.TempDir(), "missing"), "missing", 10, "fib", 4096, "fibtitan", ""); ExitCodeOf(sErr) != ExitVerifyFail {
		t.Errorf("verifyStagedStepCert missing exit = %d, want 3", ExitCodeOf(sErr))
	}
	// publishVerifiedStepCert collision when destination is an existing directory.
	collDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(collDir, "step.cert.json"), 0o700)
	if pErr := publishVerifiedStepCert(&report.CampaignStepSummary{}, &report.CampaignReport{}, collDir, "step.cert.json", []byte(`{}`)); ExitCodeOf(pErr) != ExitRuntimeIO {
		t.Errorf("publishVerifiedStepCert dir collision exit = %d, want 4", ExitCodeOf(pErr))
	}

	// 5. CrossVerify prepareRemoteCrossVerifyEnv: missing resume checkpoint & plan.OK=false fail closed.
	fcXFail := colabcli.NewFakeClient()
	fcXFail.Provider = ProviderSSH
	fcXFail.LocalRootDir = t.TempDir()
	fcXFail.SSHHandler = func(_ context.Context, _ string, argv []string) (*colabcli.ExecResult, error) {
		if len(argv) > 0 && argv[0] == "ls" {
			return &colabcli.ExecResult{ExitCode: 0, Stdout: ""}, nil
		}
		if strings.Contains(strings.Join(argv, " "), " plan ") {
			return &colabcli.ExecResult{ExitCode: 4, Stdout: `{"n":1000,"ok":false,"error_code":"ERR_PREFLIGHT_DISK","reason":"low disk"}`}, nil
		}
		return &colabcli.ExecResult{ExitCode: 0}, nil
	}
	orchXFail := New(Config{
		Client:        fcXFail,
		Provider:      ProviderSSH,
		RemoteWorkDir: "/var/tmp/fibcolab",
		BuildLinuxFn: func(_ context.Context, _ bundle.RepoPaths, opts bundle.BuildLinuxOptions) (*bundle.LinuxArtifacts, error) {
			_ = os.MkdirAll(opts.StagingDir, 0o700)
			stub := filepath.Join(opts.StagingDir, "stub")
			_ = os.WriteFile(stub, []byte("x"), 0o600)
			return &bundle.LinuxArtifacts{FibcalcPath: stub, FibtitanPath: stub, BundleSHA256: "abc123"}, nil
		},
		BuildHostFn: func(_ context.Context, _ bundle.RepoPaths, _ bundle.BuildHostOptions) (*bundle.HostArtifacts, error) {
			return &bundle.HostArtifacts{FibcalcPath: "fibcalc", FibtitanPath: "fibtitan"}, nil
		},
	})
	if _, xErr := orchXFail.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0, Timeout: 5 * time.Minute, Resume: true,
	}); ExitCodeOf(xErr) != ExitRuntimeIO {
		t.Errorf("CrossVerify missing resume checkpoint exit = %d, want 4", ExitCodeOf(xErr))
	}
	if _, xErr := orchXFail.CrossVerify(t.Context(), CrossVerifyRequest{
		N: 1000, Provider: ProviderSSH, YesSpendUSD: true, HourlyRateUSD: 1.0, MaxUSD: 5.0, Timeout: 5 * time.Minute,
	}); ExitCodeOf(xErr) != ExitRuntimeIO || !errors.Is(xErr, remoteprobe.ErrInsufficientDisk) {
		t.Errorf("CrossVerify live plan.OK=false disk err = %v, want ErrInsufficientDisk", xErr)
	}
}

func containsSubstr(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
