package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

// SessionUpRequest configures `fibcolab session up`.
type SessionUpRequest struct {
	SessionName      string
	GPUTier          string
	HighMem          bool
	FallbackTier     bool
	AllowUnmeasured  bool
	YesSpendCU       bool
	MaxCU            float64
	BurnRateOverride float64
	TTL              time.Duration
}

// SessionUp allocates a reusable Colab session bounded by --ttl (<= 50m) (EF-COL-07).
func (o *Orchestrator) SessionUp(ctx context.Context, req SessionUpRequest) (*report.SessionReport, error) {
	ttl := req.TTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	canonTier, tErr := budget.ValidateGPUTier(req.GPUTier)
	if tErr != nil {
		return nil, WithExitCode(ExitUsage, tErr)
	}

	var (
		resolvedTier string
		candidates   []TierCandidate
	)
	if canonTier == budget.TierBest {
		cands, cErr := budget.ResolveBestCandidateTiers(budget.CheckRequest{
			YesSpendCU:       req.YesSpendCU,
			GPUTier:          budget.TierBest,
			MaxCU:            req.MaxCU,
			BurnRateOverride: req.BurnRateOverride,
			AllowUnmeasured:  true,
			Timeout:          ttl,
		}, false)
		if cErr != nil {
			return nil, WithExitCode(ExitUsage, cErr)
		}
		resolvedTier = cands[0].GPUTier
		candidates = make([]TierCandidate, 0, len(cands))
		for _, c := range cands {
			candidates = append(candidates, TierCandidate{
				GPUTier: c.GPUTier,
				HighMem: req.HighMem && colabcli.SupportsHighMem(c.GPUTier),
			})
		}
	} else {
		bRes, err := budget.Check(budget.CheckRequest{
			YesSpendCU:       req.YesSpendCU,
			GPUTier:          canonTier,
			MaxCU:            req.MaxCU,
			BurnRateOverride: req.BurnRateOverride,
			AllowUnmeasured:  req.AllowUnmeasured,
			Timeout:          ttl,
		})
		if err != nil {
			return nil, WithExitCode(ExitUsage, err)
		}
		resolvedTier = bRes.GPUTier
	}

	lease, err := o.acquireLease(ctx, AcquireLeaseOptions{
		SessionName:               req.SessionName,
		GPUTier:                   resolvedTier,
		HighMem:                   req.HighMem,
		FallbackTier:              req.FallbackTier || len(candidates) > 1,
		Candidates:                candidates,
		AllowA100StandardFallback: true,
		KeepSession:               true,
		TTL:                       ttl,
	})
	if err != nil {
		return nil, err
	}
	u, _ := o.Client.SessionURL(ctx, lease.SessionName)
	return &report.SessionReport{
		Action:   "up",
		Session:  lease.SessionName,
		Endpoint: lease.Endpoint,
		GPUTier:  lease.GPUTier,
		URL:      u,
		OK:       true,
	}, nil
}

// SessionStatus queries active sessions or a named session at 0 CU.
func (o *Orchestrator) SessionStatus(ctx context.Context, session string) (*report.SessionReport, error) {
	rep := &report.SessionReport{Action: "status", Session: session}
	if strings.TrimSpace(session) != "" {
		info, err := o.Client.Status(ctx, session)
		if err != nil {
			rep.Reason = err.Error()
			return rep, WithExitCode(ExitRuntimeIO, err)
		}
		rep.Endpoint = info.Endpoint
		rep.Sessions = []report.SessionSummary{sessionToSummary(*info, false)}
		rep.OK = true
		return rep, nil
	}
	list, err := o.Client.Sessions(ctx)
	if err != nil {
		rep.Reason = err.Error()
		return rep, WithExitCode(ExitRuntimeIO, err)
	}
	for _, s := range list {
		rep.Sessions = append(rep.Sessions, sessionToSummary(s, false))
	}
	rep.OK = true
	return rep, nil
}

// SessionURL retrieves the attachable browser URL for an existing session at 0 CU.
func (o *Orchestrator) SessionURL(ctx context.Context, session string) (*report.SessionReport, error) {
	u, err := o.Client.SessionURL(ctx, session)
	if err != nil {
		return &report.SessionReport{Action: "url", Session: session, Reason: err.Error()}, WithExitCode(ExitRuntimeIO, err)
	}
	return &report.SessionReport{
		Action:  "url",
		Session: session,
		URL:     u,
		OK:      true,
	}, nil
}

// StopRequest configures `fibcolab stop [-s <id> | --orphans | --all]`.
type StopRequest struct {
	Session string
	Orphans bool
	All     bool
}

// Stop releases one session/endpoint, tracked FibColab orphans (including `[?] <endpoint>`),
// or all active server sessions at 0 CU (SEC-COL-02, C6).
func (o *Orchestrator) Stop(ctx context.Context, req StopRequest) (*report.SessionReport, error) {
	rep := &report.SessionReport{Action: "stop", Session: req.Session}
	targets, err := o.resolveStopTargets(ctx, req)
	if err != nil {
		rep.Reason = err.Error()
		return rep, err
	}

	var firstErr error
	for _, id := range targets {
		if sErr := o.Client.StopSession(ctx, id); sErr != nil {
			rep.FailedSessions = append(rep.FailedSessions, id)
			if firstErr == nil {
				firstErr = sErr
			}
			continue
		}
		rep.StoppedSessions = append(rep.StoppedSessions, id)
		if o.LeaseStore != nil {
			_ = o.LeaseStore.Remove(id)
		}
	}
	if firstErr != nil {
		rep.OK = false
		rep.Reason = firstErr.Error()
		return rep, WithExitCode(ExitRuntimeIO, fmt.Errorf("failed to stop session(s) %v: %w", rep.FailedSessions, firstErr))
	}
	rep.OK = true
	return rep, nil
}

func (o *Orchestrator) resolveStopTargets(ctx context.Context, req StopRequest) ([]string, error) {
	if strings.TrimSpace(req.Session) != "" {
		return []string{strings.TrimSpace(req.Session)}, nil
	}
	active, err := o.Client.Sessions(ctx)
	if err != nil {
		return nil, WithExitCode(ExitRuntimeIO, err)
	}
	var selected []colabcli.SessionInfo
	switch {
	case req.All:
		selected = active
	case req.Orphans:
		if o.LeaseStore != nil {
			selected, err = o.LeaseStore.FindOrphans(active, "", "")
			if err != nil {
				return nil, WithExitCode(ExitRuntimeIO, err)
			}
		} else {
			for _, s := range active {
				if strings.HasPrefix(s.Name, "fc-") {
					selected = append(selected, s)
				}
			}
		}
	default:
		return nil, WithExitCode(ExitUsage, fmt.Errorf("stop requires -s <session|endpoint>, --orphans, or --all"))
	}

	targets := make([]string, 0, len(selected))
	for _, s := range selected {
		if s.Endpoint != "" {
			targets = append(targets, s.Endpoint)
		} else if s.Name != "" && s.Name != "?" {
			targets = append(targets, s.Name)
		}
	}
	return targets, nil
}
