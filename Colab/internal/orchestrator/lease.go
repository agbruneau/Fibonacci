package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

const (
	teardownTimeout         = 30 * time.Second
	reconcileTimeout        = 15 * time.Second
	fastAssignTimeout       = 45 * time.Second
	retryAssignTimeout      = 105 * time.Second
	maxColabAllocSweepLimit = 5 * time.Minute
)

// TierCandidate describes one ordered (GPU tier, high-mem shape) allocation attempt.
type TierCandidate struct {
	GPUTier string
	HighMem bool
}

// SessionLease guarantees remote scratch + /dev/shm purge, optional notebook
// export, and unconditional session teardown with a fresh 30s background context
// even after run timeout or SIGINT/SIGTERM (SEC-COL-02, SEC-P5-03).
type SessionLease struct {
	Client              colabcli.Client
	LeaseStore          *colabcli.LeaseStore
	Provider            string
	SSHHost             string
	RemoteWorkDir       string
	AuthMode            string
	SessionName         string
	Endpoint            string
	GPUTier             string
	ConfigPath          string
	KeepSession         bool
	ReusedExisting      bool
	PreserveCheckpoints bool
	ExportNotebookPath  string
	RemoteTmpDir        string
	RemoteShmDir        string
	Stderr              io.Writer
	OnTeardown          func()

	Purged  bool
	Stopped bool
}

// AcquireLeaseOptions configures session creation or attachment.
type AcquireLeaseOptions struct {
	Provider                  string
	RemoteWorkDir             string
	SessionName               string
	GPUTier                   string
	HighMem                   bool
	FallbackTier              bool
	Candidates                []TierCandidate
	AllowA100StandardFallback bool
	KeepSession               bool
	ReuseExisting             bool
	TTL                       time.Duration
	ExportPath                string
	RunID                     string
}

// GenerateSessionName produces a deterministic-prefix session ID matching ^[a-z0-9][a-z0-9-]{1,30}$.
func GenerateSessionName() string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	ts := time.Now().UTC().Unix() % 1_000_000_000
	return fmt.Sprintf("fc-%d-%s", ts, hex.EncodeToString(b[:]))
}

// GenerateRunID produces a unique run identifier for /tmp/fibcolab-<id> and /dev/shm/fibcolab-<id>.
func GenerateRunID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%d-%s", time.Now().UTC().Unix(), hex.EncodeToString(b[:]))
}

func (o *Orchestrator) acquireLease(ctx context.Context, opts AcquireLeaseOptions) (*SessionLease, error) {
	sessName := opts.SessionName
	if sessName == "" {
		sessName = GenerateSessionName()
	}
	runID := opts.RunID
	if runID == "" {
		runID = GenerateRunID()
	}
	runDirName := "fibcolab-" + runID

	sshMode := o.isSSH(opts.Provider)
	provider := ProviderColab
	remoteTmpDir := "/tmp/" + runDirName
	remoteWorkDir := ""
	if sshMode {
		provider = ProviderSSH
		remoteWorkDir = o.remoteWorkDir(opts.RemoteWorkDir)
		remoteTmpDir = remoteWorkDir + "/" + runDirName
	}

	lease := &SessionLease{
		Client:             o.Client,
		LeaseStore:         o.LeaseStore,
		Provider:           provider,
		SSHHost:            o.SSHHost,
		RemoteWorkDir:      remoteWorkDir,
		AuthMode:           o.AuthMode,
		SessionName:        sessName,
		GPUTier:            opts.GPUTier,
		ConfigPath:         o.ConfigPath,
		KeepSession:        opts.KeepSession,
		ReusedExisting:     opts.ReuseExisting,
		ExportNotebookPath: opts.ExportPath,
		RemoteTmpDir:       remoteTmpDir,
		RemoteShmDir:       "/dev/shm/" + runDirName,
		Stderr:             o.Stderr,
	}

	var (
		beforeEndpoints map[string]bool
		beforeOK        bool
	)
	if !sshMode {
		beforeEndpoints, beforeOK = o.inspectActiveColabSessions(ctx, sessName)
	}

	if opts.ReuseExisting {
		if info, err := o.Client.Status(ctx, sessName); err == nil && info != nil {
			lease.Endpoint = info.Endpoint
			if info.Hardware != "" && !strings.EqualFold(info.Hardware, "CPU") {
				lease.GPUTier = info.Hardware
			}
			return lease, nil
		}
	}

	created, resolvedTier, err := o.allocateWithFallback(ctx, sessName, opts, sshMode, beforeEndpoints, beforeOK)
	if err != nil {
		return nil, err
	}
	lease.GPUTier = resolvedTier
	lease.Endpoint = created.Endpoint
	o.recordLease(lease, opts.TTL)
	return lease, nil
}

func (o *Orchestrator) inspectActiveColabSessions(ctx context.Context, excludeSession string) (map[string]bool, bool) {
	if o.Client == nil {
		return nil, false
	}
	active, err := o.Client.Sessions(ctx)
	if err != nil {
		return nil, false
	}
	endpoints := make(map[string]bool, len(active))
	for _, s := range active {
		if s.Endpoint != "" {
			endpoints[s.Endpoint] = true
		}
	}
	if o.LeaseStore != nil && len(active) > 0 {
		if orphans, oErr := o.LeaseStore.FindOrphans(active, excludeSession, ""); oErr == nil && len(orphans) > 0 {
			o.logf("warn: detected %d orphan FibColab session(s); run 'fibcolab stop --orphans' to release them\n", len(orphans))
		}
	}
	return endpoints, true
}

func (o *Orchestrator) allocateWithFallback(
	ctx context.Context,
	sessName string,
	opts AcquireLeaseOptions,
	sshMode bool,
	beforeEndpoints map[string]bool,
	beforeOK bool,
) (*colabcli.SessionInfo, string, error) {
	if sshMode {
		return o.allocateSSHSession(ctx, sessName, opts)
	}

	attempts := buildAllocationAttempts(opts)
	sweepCtx, sweepCancel := context.WithTimeout(ctx, maxColabAllocSweepLimit)
	defer sweepCancel()

	var lastErr error
	for i, cand := range attempts {
		if sweepCtx.Err() != nil {
			return nil, "", WithExitCode(ExitTimeout, fmt.Errorf("allocate Colab session %q (gpu=%s): %w", sessName, cand.GPUTier, sweepCtx.Err()))
		}
		hasNext := i+1 < len(attempts)
		info, err := o.attemptColabAssign(sweepCtx, sessName, cand, hasNext)
		if err == nil {
			return info, cand.GPUTier, nil
		}

		if recovered := o.reconcileFailedAssign(ctx, sessName, cand.GPUTier, beforeEndpoints, beforeOK); recovered != nil {
			return recovered, cand.GPUTier, nil
		}
		if ctx.Err() != nil {
			return nil, "", WithExitCode(ExitTimeout, fmt.Errorf("allocate Colab session %q (gpu=%s): %w", sessName, cand.GPUTier, ctx.Err()))
		}
		lastErr = err
		if !shouldFallbackAttempt(sweepCtx, err, hasNext) {
			return nil, "", WithExitCode(ExitRuntimeIO, fmt.Errorf("allocate Colab session %q (gpu=%s): %w", sessName, cand.GPUTier, err))
		}
		o.logf("warn: tier %s (high_mem=%t) unavailable (%v); falling back to %s (high_mem=%t)\n",
			cand.GPUTier, cand.HighMem, err, attempts[i+1].GPUTier, attempts[i+1].HighMem)
	}
	return nil, "", WithExitCode(ExitRuntimeIO, fmt.Errorf("allocate Colab session %q: %w", sessName, lastErr))
}

func (o *Orchestrator) allocateSSHSession(ctx context.Context, sessName string, opts AcquireLeaseOptions) (*colabcli.SessionInfo, string, error) {
	tier := opts.GPUTier
	if tier == "" {
		tier = "none"
	}
	info, err := o.Client.NewSession(ctx, colabcli.NewSessionOptions{
		SessionName: sessName,
		GPUTier:     tier,
		HighMem:     opts.HighMem,
	})
	if err != nil {
		return nil, "", WithExitCode(ExitCodeOf(err), fmt.Errorf("connect SSH session %q: %w", sessName, err))
	}
	return info, tier, nil
}

func (o *Orchestrator) attemptColabAssign(sweepCtx context.Context, sessName string, cand TierCandidate, hasNext bool) (*colabcli.SessionInfo, error) {
	retries := 1
	perAttempt := retryAssignTimeout
	if hasNext {
		retries = 0
		perAttempt = fastAssignTimeout
	}
	attemptCtx, cancel := context.WithTimeout(sweepCtx, perAttempt)
	defer cancel()
	return o.Client.NewSession(attemptCtx, colabcli.NewSessionOptions{
		SessionName:   sessName,
		GPUTier:       cand.GPUTier,
		HighMem:       cand.HighMem,
		AssignRetries: &retries,
	})
}

func (o *Orchestrator) reconcileFailedAssign(
	parentCtx context.Context,
	sessName, tier string,
	beforeEndpoints map[string]bool,
	beforeOK bool,
) *colabcli.SessionInfo {
	reconcileCtx, cancel := context.WithTimeout(context.Background(), reconcileTimeout)
	defer cancel()

	if info, err := o.Client.Status(reconcileCtx, sessName); err == nil && info != nil {
		if parentCtx.Err() != nil {
			_ = o.Client.StopSession(reconcileCtx, sessName)
			return nil
		}
		o.logf("info: recovered Colab session %q (%s) after uncertain assign response\n", sessName, tier)
		return info
	}
	if !beforeOK {
		return nil
	}
	afterList, err := o.Client.Sessions(reconcileCtx)
	if err != nil {
		return nil
	}
	for _, s := range afterList {
		if s.Endpoint == "" || beforeEndpoints[s.Endpoint] {
			continue
		}
		o.logf("warn: releasing untracked Colab runtime %s (hw=%s) spawned after failed %s assign\n",
			s.Endpoint, s.Hardware, tier)
		_ = o.Client.StopSession(reconcileCtx, s.Endpoint)
	}
	return nil
}

func shouldFallbackAttempt(sweepCtx context.Context, err error, hasNext bool) bool {
	if !hasNext || sweepCtx.Err() != nil {
		return false
	}
	return errors.Is(err, colabcli.ErrQuotaUnavailable) || errors.Is(err, context.DeadlineExceeded)
}

func buildAllocationAttempts(opts AcquireLeaseOptions) []TierCandidate {
	var raw []TierCandidate
	if len(opts.Candidates) > 0 {
		raw = make([]TierCandidate, len(opts.Candidates))
		copy(raw, opts.Candidates)
	} else {
		var tiers []string
		if strings.EqualFold(strings.TrimSpace(opts.GPUTier), budget.TierBest) {
			tiers = budget.BestGPUTiers()
		} else {
			tiers = []string{opts.GPUTier}
			if opts.FallbackTier {
				if cheaper, err := budget.FallbackTiers(opts.GPUTier); err == nil {
					tiers = append(tiers, cheaper...)
				}
			}
		}
		raw = make([]TierCandidate, 0, len(tiers))
		for _, t := range tiers {
			raw = append(raw, TierCandidate{GPUTier: t, HighMem: opts.HighMem})
		}
	}

	multi := len(raw) > 1 || opts.FallbackTier
	out := make([]TierCandidate, 0, len(raw)+1)
	for _, c := range raw {
		hm := c.HighMem && colabcli.SupportsHighMem(c.GPUTier)
		cand := TierCandidate{GPUTier: c.GPUTier, HighMem: hm}
		if len(out) == 0 || out[len(out)-1] != cand {
			out = append(out, cand)
		}
		if multi && opts.AllowA100StandardFallback && strings.EqualFold(c.GPUTier, "A100") && hm {
			stdA100 := TierCandidate{GPUTier: "A100", HighMem: false}
			out = append(out, stdA100)
		}
	}
	return out
}

func (o *Orchestrator) recordLease(lease *SessionLease, ttl time.Duration) {
	if o.LeaseStore == nil {
		return
	}
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().UTC().Add(ttl)
	}
	_ = o.LeaseStore.Upsert(colabcli.LeaseRecord{
		SessionName:   lease.SessionName,
		Endpoint:      lease.Endpoint,
		GPUTier:       lease.GPUTier,
		Provider:      lease.Provider,
		SSHHost:       lease.SSHHost,
		RemoteWorkDir: lease.RemoteWorkDir,
		ConfigPath:    lease.ConfigPath,
		CreatedAt:     time.Now().UTC(),
		ExpiresAt:     exp,
	})
}

// Release purges remote scratch/secret directories, exports the notebook log if
// configured, and unconditionally stops the session unless KeepSession is set.
func (l *SessionLease) Release() {
	if l == nil || l.Client == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), teardownTimeout)
	defer cancel()

	l.purgeOnRelease(cleanupCtx)
	if l.ExportNotebookPath != "" {
		if err := l.Client.ExportLog(cleanupCtx, l.SessionName, l.ExportNotebookPath); err != nil && l.Stderr != nil {
			_, _ = fmt.Fprintf(l.Stderr, "warn: export notebook log failed: %v\n", err)
		}
	}
	if l.KeepSession || l.Stopped {
		if l.OnTeardown != nil {
			l.OnTeardown()
		}
		return
	}
	l.stopOnRelease(cleanupCtx)
	if l.OnTeardown != nil {
		l.OnTeardown()
	}
}

func (l *SessionLease) purgeOnRelease(ctx context.Context) {
	if l.Purged || (l.RemoteTmpDir == "" && l.RemoteShmDir == "") {
		return
	}
	dirs := []string{l.RemoteTmpDir}
	if l.PreserveCheckpoints && l.RemoteTmpDir != "" {
		// Preserve <work_dir>/<run_id>/ckpt for --resume while purging spill and shredding /dev/shm.
		dirs = []string{l.RemoteTmpDir + "/spill"}
	}
	resp, err := l.Client.RunExec(ctx, l.SessionName, colabcli.AgentSpec{
		Op:        "purge",
		WorkDir:   l.RemoteWorkDir,
		ShredDirs: []string{l.RemoteShmDir},
		Dirs:      dirs,
	})
	if err == nil && resp != nil && resp.RC == 0 && resp.Residual == 0 {
		l.Purged = true
	}
}

func (l *SessionLease) stopOnRelease(ctx context.Context) {
	stopTarget := l.SessionName
	err := l.Client.StopSession(ctx, stopTarget)
	if err != nil && l.Endpoint != "" && l.Endpoint != stopTarget {
		err = l.Client.StopSession(ctx, l.Endpoint)
	}
	if err != nil {
		targetHint := stopTarget
		if l.Endpoint != "" {
			targetHint = l.Endpoint
		}
		if l.Stderr != nil {
			if l.Provider == ProviderSSH {
				_, _ = fmt.Fprintf(l.Stderr, "warn: SSH session cleanup error (%v)\n%s\n", err, report.DefaultSSHTeardownNotice)
			} else {
				_, _ = fmt.Fprintf(l.Stderr,
					"CRITICAL: failed to stop Colab session after retries (%v). Run manually: colab --auth=%s stop -s %s\n",
					err, l.AuthMode, targetHint)
			}
		}
		return
	}
	l.Stopped = true
	if l.Provider == ProviderSSH && l.Stderr != nil {
		_, _ = fmt.Fprintf(l.Stderr, "info: %s\n", report.DefaultSSHTeardownNotice)
	}
	if l.LeaseStore != nil {
		_ = l.LeaseStore.Remove(l.SessionName)
		if l.Endpoint != "" {
			_ = l.LeaseStore.Remove(l.Endpoint)
		}
	}
}
