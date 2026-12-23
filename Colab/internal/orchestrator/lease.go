package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
)

const teardownTimeout = 30 * time.Second

// SessionLease guarantees remote /tmp + /dev/shm purge, optional notebook
// export, and unconditional `colab stop` with a fresh 30s background context
// even after run timeout or SIGINT/SIGTERM (SEC-COL-02).
type SessionLease struct {
	Client             colabcli.Client
	LeaseStore         *colabcli.LeaseStore
	AuthMode           string
	SessionName        string
	Endpoint           string
	GPUTier            string
	ConfigPath         string
	KeepSession        bool
	ReusedExisting     bool
	ExportNotebookPath string
	RemoteTmpDir       string
	RemoteShmDir       string
	Stderr             io.Writer

	Purged  bool
	Stopped bool
}

// AcquireLeaseOptions configures session creation or attachment.
type AcquireLeaseOptions struct {
	SessionName   string
	GPUTier       string
	HighMem       bool
	FallbackTier  bool
	KeepSession   bool
	ReuseExisting bool
	TTL           time.Duration
	ExportPath    string
	RunID         string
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

	lease := &SessionLease{
		Client:             o.Client,
		LeaseStore:         o.LeaseStore,
		AuthMode:           o.AuthMode,
		SessionName:        sessName,
		GPUTier:            opts.GPUTier,
		ConfigPath:         o.ConfigPath,
		KeepSession:        opts.KeepSession,
		ReusedExisting:     opts.ReuseExisting,
		ExportNotebookPath: opts.ExportPath,
		RemoteTmpDir:       "/tmp/fibcolab-" + runID,
		RemoteShmDir:       "/dev/shm/fibcolab-" + runID,
		Stderr:             o.Stderr,
	}

	o.warnOrphanSessions(ctx, sessName)

	if opts.ReuseExisting {
		if info, err := o.Client.Status(ctx, sessName); err == nil && info != nil {
			lease.Endpoint = info.Endpoint
			return lease, nil
		}
	}

	created, resolvedTier, err := o.allocateWithFallback(ctx, sessName, opts)
	if err != nil {
		return nil, err
	}
	lease.GPUTier = resolvedTier
	lease.Endpoint = created.Endpoint
	o.recordLease(lease, opts.TTL)
	return lease, nil
}

func (o *Orchestrator) allocateWithFallback(ctx context.Context, sessName string, opts AcquireLeaseOptions) (*colabcli.SessionInfo, string, error) {
	tiersToTry := []string{opts.GPUTier}
	if opts.FallbackTier {
		if cheaper, err := budget.FallbackTiers(opts.GPUTier); err == nil {
			tiersToTry = append(tiersToTry, cheaper...)
		}
	}

	var lastErr error
	for i, tier := range tiersToTry {
		info, err := o.Client.NewSession(ctx, colabcli.NewSessionOptions{
			SessionName: sessName,
			GPUTier:     tier,
			HighMem:     opts.HighMem,
		})
		if err == nil {
			return info, tier, nil
		}
		lastErr = err
		if !opts.FallbackTier || !errors.Is(err, colabcli.ErrQuotaUnavailable) || i+1 >= len(tiersToTry) {
			return nil, "", WithExitCode(ExitRuntimeIO, fmt.Errorf("allocate Colab session %q (gpu=%s): %w", sessName, tier, err))
		}
		o.logf("warn: tier %s unavailable (%v); falling back to cheaper tier %s\n", tier, err, tiersToTry[i+1])
	}
	return nil, "", WithExitCode(ExitRuntimeIO, fmt.Errorf("allocate Colab session %q: %w", sessName, lastErr))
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
		SessionName: lease.SessionName,
		Endpoint:    lease.Endpoint,
		GPUTier:     lease.GPUTier,
		ConfigPath:  lease.ConfigPath,
		CreatedAt:   time.Now().UTC(),
		ExpiresAt:   exp,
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
		return
	}
	l.stopOnRelease(cleanupCtx)
}

func (l *SessionLease) purgeOnRelease(ctx context.Context) {
	if l.Purged || (l.RemoteTmpDir == "" && l.RemoteShmDir == "") {
		return
	}
	resp, err := l.Client.RunExec(ctx, l.SessionName, colabcli.AgentSpec{
		Op:        "purge",
		ShredDirs: []string{l.RemoteShmDir},
		Dirs:      []string{l.RemoteTmpDir},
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
			_, _ = fmt.Fprintf(l.Stderr,
				"CRITICAL: failed to stop Colab session after retries (%v). Run manually: colab --auth=%s stop -s %s\n",
				err, l.AuthMode, targetHint)
		}
		return
	}
	l.Stopped = true
	if l.LeaseStore != nil {
		_ = l.LeaseStore.Remove(l.SessionName)
		if l.Endpoint != "" {
			_ = l.LeaseStore.Remove(l.Endpoint)
		}
	}
}
