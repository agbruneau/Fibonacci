package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/colabcli"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

// SessionUpRequest configures `fibcolab session up`.
type SessionUpRequest struct {
	Provider         string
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

type sessionUpBudgetOutcome struct {
	resolvedTier string
	candidates   []TierCandidate
	cuByTier     map[string]float64
	rateByTier   map[string]float64
	defaultCU    float64
	defaultRate  float64
}

func (s sessionUpBudgetOutcome) metricsFor(tier string) (rate, maxCU float64) {
	rate = s.defaultRate
	maxCU = s.defaultCU
	if r, ok := s.rateByTier[tier]; ok {
		rate = r
	}
	if c, ok := s.cuByTier[tier]; ok {
		maxCU = c
	}
	return rate, maxCU
}

// SessionUp allocates a reusable Colab session bounded by --ttl (<= 50m) (EF-COL-07).
// External SSH providers are rejected fail-closed in ExitUsage (2).
func (o *Orchestrator) SessionUp(ctx context.Context, req SessionUpRequest) (*report.SessionReport, error) {
	if o.isSSH(req.Provider) {
		return nil, WithExitCode(ExitUsage, errors.New("session up is not supported with --provider ssh (FibColab does not manage external SSH VM lifecycles)"))
	}
	ttl := req.TTL
	if ttl <= 0 {
		ttl = defaultKeepSessionTTL
	}
	bOut, err := resolveSessionUpBudget(req, ttl)
	if err != nil {
		return nil, WithExitCode(ExitUsage, err)
	}

	lease, err := o.acquireLease(ctx, AcquireLeaseOptions{
		SessionName:               req.SessionName,
		GPUTier:                   bOut.resolvedTier,
		HighMem:                   req.HighMem,
		FallbackTier:              len(bOut.candidates) > 1,
		Candidates:                bOut.candidates,
		AllowA100StandardFallback: true,
		KeepSession:               true,
		TTL:                       ttl,
	})
	if err != nil {
		return nil, err
	}
	u, _ := o.Client.SessionURL(ctx, lease.SessionName)
	rate, estCU := bOut.metricsFor(lease.GPUTier)
	return &report.SessionReport{
		SchemaVersion:  report.SchemaVersion,
		Action:         "up",
		Session:        lease.SessionName,
		Endpoint:       lease.Endpoint,
		GPUTier:        lease.GPUTier,
		URL:            u,
		RateVersion:    budget.RateVersion,
		BurnRateCUHour: rate,
		EstimatedMaxCU: estCU,
		TTLSec:         durationToUint64Seconds(ttl),
		ExpiresAt:      time.Now().UTC().Add(ttl).Format(time.RFC3339),
		OK:             true,
	}, nil
}

func resolveSessionUpBudget(req SessionUpRequest, ttl time.Duration) (sessionUpBudgetOutcome, error) {
	canonTier, tErr := budget.ValidateGPUTier(req.GPUTier)
	if tErr != nil {
		return sessionUpBudgetOutcome{}, tErr
	}
	if canonTier == budget.TierBest {
		cands, cErr := budget.ResolveBestCandidateTiers(budget.CheckRequest{
			YesSpendCU:       req.YesSpendCU,
			GPUTier:          budget.TierBest,
			MaxCU:            req.MaxCU,
			BurnRateOverride: req.BurnRateOverride,
			AllowUnmeasured:  true,
			Timeout:          ttl,
			TTL:              ttl,
		}, false)
		if cErr != nil {
			return sessionUpBudgetOutcome{}, cErr
		}
		out := sessionUpBudgetOutcome{
			resolvedTier: cands[0].GPUTier,
			candidates:   make([]TierCandidate, 0, len(cands)),
			cuByTier:     make(map[string]float64, len(cands)),
			rateByTier:   make(map[string]float64, len(cands)),
			defaultCU:    cands[0].EstimatedMaxCU,
			defaultRate:  cands[0].BurnRateCUHour,
		}
		for _, c := range cands {
			out.candidates = append(out.candidates, TierCandidate{
				GPUTier: c.GPUTier,
				HighMem: req.HighMem && colabcli.SupportsHighMem(c.GPUTier),
			})
			out.cuByTier[c.GPUTier] = c.EstimatedMaxCU
			out.rateByTier[c.GPUTier] = c.BurnRateCUHour
		}
		return out, nil
	}

	if req.FallbackTier && req.BurnRateOverride != 0 {
		return sessionUpBudgetOutcome{}, fmt.Errorf("%w: --burn-rate cannot be combined with --fallback-tier", budget.ErrInvalidBurnRate)
	}
	bRes, err := budget.Check(budget.CheckRequest{
		YesSpendCU:       req.YesSpendCU,
		GPUTier:          canonTier,
		MaxCU:            req.MaxCU,
		BurnRateOverride: req.BurnRateOverride,
		AllowUnmeasured:  req.AllowUnmeasured,
		Timeout:          ttl,
		TTL:              ttl,
	})
	if err != nil {
		return sessionUpBudgetOutcome{}, err
	}
	out := sessionUpBudgetOutcome{
		resolvedTier: bRes.GPUTier,
		candidates: []TierCandidate{{
			GPUTier: bRes.GPUTier,
			HighMem: req.HighMem && colabcli.SupportsHighMem(bRes.GPUTier),
		}},
		cuByTier:    map[string]float64{bRes.GPUTier: bRes.EstimatedMaxCU},
		rateByTier:  map[string]float64{bRes.GPUTier: bRes.BurnRateCUHour},
		defaultCU:   bRes.EstimatedMaxCU,
		defaultRate: bRes.BurnRateCUHour,
	}
	if req.FallbackTier {
		if cheaper, fErr := budget.FallbackTiers(bRes.GPUTier); fErr == nil {
			for _, ft := range cheaper {
				fRes, cErr := budget.Check(budget.CheckRequest{
					YesSpendCU:      req.YesSpendCU,
					GPUTier:         ft,
					MaxCU:           req.MaxCU,
					AllowUnmeasured: req.AllowUnmeasured,
					Timeout:         ttl,
					TTL:             ttl,
				})
				if cErr != nil {
					continue
				}
				out.candidates = append(out.candidates, TierCandidate{
					GPUTier: fRes.GPUTier,
					HighMem: req.HighMem && colabcli.SupportsHighMem(fRes.GPUTier),
				})
				out.cuByTier[fRes.GPUTier] = fRes.EstimatedMaxCU
				out.rateByTier[fRes.GPUTier] = fRes.BurnRateCUHour
			}
		}
	}
	return out, nil
}

// SessionStatus queries active sessions or a named session at 0 CU.
func (o *Orchestrator) SessionStatus(ctx context.Context, session string) (*report.SessionReport, error) {
	rep := &report.SessionReport{SchemaVersion: report.SchemaVersion, Action: "status", Session: session}
	if strings.TrimSpace(session) != "" {
		info, err := o.Client.Status(ctx, session)
		if err != nil {
			rep.Reason = err.Error()
			return rep, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
		}
		rep.Endpoint = info.Endpoint
		rep.Sessions = []report.SessionSummary{sessionToSummary(*info, false)}
		rep.OK = true
		return rep, nil
	}
	list, err := o.Client.Sessions(ctx)
	if err != nil {
		rep.Reason = err.Error()
		return rep, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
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
		return &report.SessionReport{SchemaVersion: report.SchemaVersion, Action: "url", Session: session, Reason: err.Error()}, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}
	return &report.SessionReport{
		SchemaVersion: report.SchemaVersion,
		Action:        "url",
		Session:       session,
		URL:           u,
		OK:            true,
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
	rep := &report.SessionReport{SchemaVersion: report.SchemaVersion, Action: "stop", Session: req.Session}
	if o.Provider == ProviderSSH {
		rep.Provider = ProviderSSH
		rep.TeardownNotice = report.DefaultSSHTeardownNotice
	}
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
		return rep, WithExitCode(exitCodeForOp(firstErr, ExitRuntimeIO), fmt.Errorf("failed to stop session(s) %v: %w", rep.FailedSessions, firstErr))
	}
	rep.OK = true
	return rep, nil
}

func (o *Orchestrator) resolveStopTargets(ctx context.Context, req StopRequest) ([]string, error) {
	if strings.TrimSpace(req.Session) != "" {
		return []string{strings.TrimSpace(req.Session)}, nil
	}
	selected, err := o.selectStopSessions(ctx, req)
	if err != nil {
		return nil, err
	}

	targets := make([]string, 0, len(selected))
	for _, s := range selected {
		switch {
		case o.Provider == ProviderSSH && s.Name != "" && s.Name != "?":
			targets = append(targets, s.Name)
		case s.Endpoint != "":
			targets = append(targets, s.Endpoint)
		case s.Name != "" && s.Name != "?":
			targets = append(targets, s.Name)
		}
	}
	return targets, nil
}

func (o *Orchestrator) selectStopSessions(ctx context.Context, req StopRequest) ([]colabcli.SessionInfo, error) {
	if !req.All && !req.Orphans {
		return nil, WithExitCode(ExitUsage, errors.New("stop requires -s <session|endpoint>, --orphans, or --all"))
	}
	active, err := o.Client.Sessions(ctx)
	if err != nil {
		return nil, WithExitCode(exitCodeForOp(err, ExitRuntimeIO), err)
	}
	if req.All {
		return active, nil
	}
	if o.LeaseStore != nil {
		selected, lErr := o.LeaseStore.FindOrphans(active, "", "")
		if lErr != nil {
			return nil, WithExitCode(ExitRuntimeIO, lErr)
		}
		return selected, nil
	}
	var selected []colabcli.SessionInfo
	for _, s := range active {
		if strings.HasPrefix(s.Name, "fc-") {
			selected = append(selected, s)
		}
	}
	return selected, nil
}
