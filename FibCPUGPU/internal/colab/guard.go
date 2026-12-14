package colab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// DefaultStopTimeout bounds session teardown during error or signal cleanup.
const DefaultStopTimeout = 30 * time.Second

// MaxColabCPUWorkers caps concurrent Colab CPU worker VMs per cluster.
const MaxColabCPUWorkers = 3

// SessionStopper terminates a named Colab runtime session or orphan endpoint.
type SessionStopper interface {
	StopSession(ctx context.Context, nameOrEndpoint string) error
}

// SessionGuard guarantees idempotent best-effort cleanup of a newly created Colab session
// even after parent context cancellation or signal interruption.
type SessionGuard struct {
	parentCtx   context.Context
	stopper     SessionStopper
	session     string
	errOut      io.Writer
	stopTimeout time.Duration

	mu       sync.Mutex
	armed    bool
	once     sync.Once
	closeErr error
	errMu    *sync.Mutex
}

// NewSessionGuard creates and optionally arms a SessionGuard before VM provisioning.
func NewSessionGuard(parentCtx context.Context, stopper SessionStopper, session string, armed bool, errOut io.Writer) *SessionGuard {
	return &SessionGuard{
		parentCtx:   parentCtx,
		stopper:     stopper,
		session:     session,
		errOut:      errOut,
		stopTimeout: DefaultStopTimeout,
		armed:       armed,
	}
}

// SessionName returns the guarded session identifier.
func (g *SessionGuard) SessionName() string {
	if g == nil {
		return ""
	}
	return g.session
}

// IsArmed reports whether Close will attempt to stop the session.
func (g *SessionGuard) IsArmed() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.armed
}

// Disarm prevents Close from stopping the session (for --keep or reused sessions).
func (g *SessionGuard) Disarm() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.armed = false
	g.mu.Unlock()
}

// Close idempotently stops an armed session under a detached 30s timeout via context.WithoutCancel.
func (g *SessionGuard) Close() error {
	if g == nil {
		return nil
	}
	g.once.Do(func() {
		g.mu.Lock()
		armed := g.armed
		session := g.session
		stopper := g.stopper
		timeout := g.stopTimeout
		errOut := g.errOut
		parent := g.parentCtx
		errMu := g.errMu
		g.mu.Unlock()

		if !armed || session == "" || stopper == nil {
			return
		}
		if timeout <= 0 {
			timeout = DefaultStopTimeout
		}
		if parent == nil {
			parent = context.Background()
		}
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), timeout)
		defer cancel()

		err := stopper.StopSession(stopCtx, session)
		if err == nil || IsSessionNotFound(err) {
			return
		}
		writeSynchronizedWarning(errMu, errOut,
			"[fibcpugpu] warning: failed to stop Colab session %q (%v); run \"fibcpugpu colab stop-all --yes\" to release any remaining VM\n",
			session, err)
		g.closeErr = err
	})
	return g.closeErr
}

// ClusterGuard manages parallel lifecycle teardown across up to 1 Colab GPU VM and 0..3 CPU VMs.
type ClusterGuard struct {
	mu     sync.Mutex
	errMu  sync.Mutex
	guards []*SessionGuard
	once   sync.Once
	err    error
}

// NewClusterGuard constructs an empty ClusterGuard ready for pre-new registration.
func NewClusterGuard() *ClusterGuard {
	return &ClusterGuard{}
}

// Add registers a SessionGuard to be closed in parallel when ClusterGuard.Close runs.
func (cg *ClusterGuard) Add(g *SessionGuard) {
	if cg == nil || g == nil {
		return
	}
	g.mu.Lock()
	if g.errMu == nil {
		g.errMu = &cg.errMu
	}
	g.mu.Unlock()

	cg.mu.Lock()
	cg.guards = append(cg.guards, g)
	cg.mu.Unlock()
}

// DisarmAll disarms every registered guard (used only when --keep on a single VM succeeds).
func (cg *ClusterGuard) DisarmAll() {
	if cg == nil {
		return
	}
	cg.mu.Lock()
	guards := append([]*SessionGuard(nil), cg.guards...)
	cg.mu.Unlock()
	for _, g := range guards {
		g.Disarm()
	}
}

// Guards returns a snapshot of registered guards.
func (cg *ClusterGuard) Guards() []*SessionGuard {
	if cg == nil {
		return nil
	}
	cg.mu.Lock()
	defer cg.mu.Unlock()
	out := make([]*SessionGuard, len(cg.guards))
	copy(out, cg.guards)
	return out
}

// Close terminates all armed sessions in parallel under context.WithoutCancel(30s).
func (cg *ClusterGuard) Close() error {
	if cg == nil {
		return nil
	}
	cg.once.Do(func() {
		cg.mu.Lock()
		guards := append([]*SessionGuard(nil), cg.guards...)
		cg.mu.Unlock()

		if len(guards) == 0 {
			return
		}
		errs := make([]error, len(guards))
		var wg sync.WaitGroup
		wg.Add(len(guards))
		for i, g := range guards {
			go func(idx int, sg *SessionGuard) {
				defer wg.Done()
				errs[idx] = sg.Close()
			}(i, g)
		}
		wg.Wait()
		cg.err = errors.Join(errs...)
	})
	return cg.err
}

// ClusterProvisionOptions configures multi-pillar Colab VM provisioning (max 1 GPU + 0..3 CPU).
type ClusterProvisionOptions struct {
	GPUAccelerator string
	GPUHighMem     bool
	CPUWorkers     int
	CPUHighMem     bool
	Keep           bool
	HybridMode     bool
}

// ProvisionedWorker describes one live Colab VM allocated by ProvisionCluster.
type ProvisionedWorker struct {
	Session     string
	Accelerator string
	HighMem     bool
	IsGPU       bool
}

// ClusterProvisionResult captures allocated Colab sessions and the armed ClusterGuard.
type ClusterProvisionResult struct {
	Guard            *ClusterGuard
	GPUWorker        *ProvisionedWorker
	CPUWorkers       []ProvisionedWorker
	ActiveCPUWorkers int
	Warnings         []string
}

// ProvisionCluster validates concurrency limits (<= 1 GPU, 0..3 CPU, --keep only for 1 VM),
// arms guards BEFORE `colab new`, and enforces the HTTP 503 graceful fallback policy in hybrid mode.
func ProvisionCluster(ctx context.Context, client *Client, opts ClusterProvisionOptions, errOut io.Writer) (*ClusterProvisionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		return nil, fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	if opts.CPUWorkers < 0 || opts.CPUWorkers > MaxColabCPUWorkers {
		return nil, fmt.Errorf("%w: colab CPU workers must be in [0, %d], got %d", ErrInvalidCommand, MaxColabCPUWorkers, opts.CPUWorkers)
	}

	gpuUpper, hasGPU, err := validateClusterGPUOption(opts.GPUAccelerator)
	if err != nil {
		return nil, err
	}
	totalRequested := opts.CPUWorkers
	if hasGPU {
		totalRequested++
	}
	if totalRequested == 0 {
		return nil, fmt.Errorf("%w: at least one Colab GPU or CPU worker is required", ErrInvalidCommand)
	}
	if opts.Keep && totalRequested > 1 {
		return nil, fmt.Errorf("%w: --keep is only permitted for a single Colab VM (requested %d)", ErrInvalidCommand, totalRequested)
	}

	cg := NewClusterGuard()
	res := &ClusterProvisionResult{Guard: cg}

	if hasGPU {
		gpuWorker, wErr := provisionGPUWorker(ctx, client, cg, strings.ToLower(gpuUpper), opts.GPUHighMem, opts.Keep, errOut)
		if wErr != nil {
			_ = cg.Close()
			return nil, wErr
		}
		res.GPUWorker = gpuWorker
	}

	if err := provisionCPUWorkers(ctx, client, cg, res, opts, hasGPU, errOut); err != nil {
		_ = cg.Close()
		return nil, err
	}
	return res, nil
}

func validateClusterGPUOption(accel string) (gpuUpper string, hasGPU bool, err error) {
	trimmed := strings.ToLower(strings.TrimSpace(accel))
	if trimmed == "" || trimmed == AccelNone || trimmed == AccelCPU {
		return "", false, nil
	}
	upper, err := GPUFlagValue(trimmed)
	if err != nil {
		return "", false, err
	}
	return upper, upper != "", nil
}

func provisionGPUWorker(
	ctx context.Context,
	client *Client,
	cg *ClusterGuard,
	gpuAccel string,
	highMem bool,
	keep bool,
	errOut io.Writer,
) (*ProvisionedWorker, error) {
	name, err := generateSessionName("gpu")
	if err != nil {
		return nil, err
	}
	sg := NewSessionGuard(ctx, client, name, true, errOut)
	cg.Add(sg)
	if nErr := client.NewSession(ctx, NewSessionOptions{
		Session:     name,
		Accelerator: gpuAccel,
		HighMem:     highMem,
	}); nErr != nil {
		return nil, nErr
	}
	if keep {
		sg.Disarm()
	}
	return &ProvisionedWorker{
		Session:     name,
		Accelerator: gpuAccel,
		HighMem:     highMem,
		IsGPU:       true,
	}, nil
}

func provisionCPUWorkers(
	ctx context.Context,
	client *Client,
	cg *ClusterGuard,
	res *ClusterProvisionResult,
	opts ClusterProvisionOptions,
	hasGPU bool,
	errOut io.Writer,
) error {
	for i := 0; i < opts.CPUWorkers; i++ {
		name, err := generateSessionName(fmt.Sprintf("cpu%d", i+1))
		if err != nil {
			return err
		}
		sg := NewSessionGuard(ctx, client, name, true, errOut)
		cg.Add(sg)

		nErr := client.NewSession(ctx, NewSessionOptions{
			Session:     name,
			Accelerator: AccelCPU,
			HighMem:     opts.CPUHighMem,
		})
		if nErr == nil {
			if opts.Keep && !hasGPU && opts.CPUWorkers == 1 {
				sg.Disarm()
			}
			res.CPUWorkers = append(res.CPUWorkers, ProvisionedWorker{
				Session:     name,
				Accelerator: AccelCPU,
				HighMem:     opts.CPUHighMem,
				IsGPU:       false,
			})
			res.ActiveCPUWorkers++
			continue
		}

		// Contractual HTTP 503 policy (GM-COLAB-11):
		// In hybrid mode, if at least one Colab pillar is already active (GPU or an earlier CPU worker),
		// an additional CPU worker failing with HTTP 503 degrades gracefully to k_ok workers.
		if opts.HybridMode && IsHTTP503(nErr) && (hasGPU || res.ActiveCPUWorkers > 0) {
			_ = sg.Close()
			warn := fmt.Sprintf("Colab CPU worker %d/%d unavailable (HTTP 503); continuing with %d active CPU worker(s)", i+1, opts.CPUWorkers, res.ActiveCPUWorkers)
			res.Warnings = append(res.Warnings, warn)
			writeSynchronizedWarning(&cg.errMu, errOut, "[fibcpugpu] warning: %s\n", warn)
			continue
		}
		return nErr
	}
	return nil
}

// ProvisionOptions configures single Colab session reuse or creation.
type ProvisionOptions struct {
	Session     string
	Accelerator string
	HighMem     bool
	Keep        bool
}

// ProvisionSession reuses an existing named session if active, or arms a SessionGuard
// BEFORE calling `colab --auth=adc new` so mid-provisioning interrupts clean up.
func ProvisionSession(ctx context.Context, client *Client, opts ProvisionOptions, errOut io.Writer) (guard *SessionGuard, reused bool, err error) {
	if client == nil {
		return nil, false, fmt.Errorf("%w: colab client is nil", ErrInvalidCommand)
	}
	name := opts.Session
	if name != "" {
		active, sErr := client.Sessions(ctx)
		if sErr != nil {
			return nil, false, sErr
		}
		for i := range active {
			if active[i].Name == name {
				return NewSessionGuard(ctx, client, name, false, errOut), true, nil
			}
		}
	} else {
		gen, gErr := generateSessionName("vm")
		if gErr != nil {
			return nil, false, gErr
		}
		name = gen
	}

	g := NewSessionGuard(ctx, client, name, true, errOut)
	newErr := client.NewSession(ctx, NewSessionOptions{
		Session:     name,
		Accelerator: opts.Accelerator,
		HighMem:     opts.HighMem,
	})
	if newErr != nil {
		if closeErr := g.Close(); closeErr != nil {
			return nil, false, fmt.Errorf("%w (cleanup failed: %w)", newErr, closeErr)
		}
		return nil, false, newErr
	}
	if opts.Keep {
		g.Disarm()
	}
	return g, false, nil
}

func generateSessionName(tag string) (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("%w: generate session name: %w", ErrInfra, err)
	}
	return "fibcpugpu-" + tag + "-" + hex.EncodeToString(b[:]), nil
}

func writeSynchronizedWarning(mu *sync.Mutex, w io.Writer, format string, args ...any) {
	if w == nil {
		return
	}
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	_, _ = fmt.Fprintf(w, format, args...)
}
