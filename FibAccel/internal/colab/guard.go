package colab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"time"
)

// DefaultStopTimeout bounds session teardown during error or signal cleanup (ADR-0001 D8).
const DefaultStopTimeout = 30 * time.Second

// SessionStopper terminates a named Colab runtime session.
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
}

// NewSessionGuard creates and optionally arms a SessionGuard for session before allocation.
// When armed is false (for reused --session names or --keep), Close is a no-op.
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
// Missing-session responses are tolerated cleanly when allocation aborted before VM creation.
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
		if errOut != nil {
			_, _ = fmt.Fprintf(errOut,
				"[fibaccel] warning: failed to stop Colab session %q (%v); run \"fibaccel colab stop-all --yes\" to release any remaining VM\n",
				session, err)
		}
		g.closeErr = err
	})
	return g.closeErr
}

// ProvisionOptions configures Colab session reuse or creation.
type ProvisionOptions struct {
	Session     string
	Accelerator string
	HighMem     bool
	Keep        bool
}

// ProvisionSession reuses an existing named session if active, or arms a SessionGuard
// BEFORE calling `colab --auth=adc new` so mid-provisioning interrupts trigger cleanup.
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
		gen, gErr := generateSessionName()
		if gErr != nil {
			return nil, false, gErr
		}
		name = gen
	}

	// Arm SessionGuard BEFORE colab new so cancellation during VM provisioning cleans up.
	g := NewSessionGuard(ctx, client, name, !opts.Keep, errOut)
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
	return g, false, nil
}

func generateSessionName() (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("%w: generate session name: %w", ErrInfra, err)
	}
	return "fibaccel-" + hex.EncodeToString(b[:]), nil
}
