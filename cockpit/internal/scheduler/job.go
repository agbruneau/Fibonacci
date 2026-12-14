package scheduler

import (
	"context"
	"sort"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// EventSink receives real-time SSE job events published by the scheduler and adapters.
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// NoopEventSink discards all events when no SSE hub is attached.
type NoopEventSink struct{}

// Publish is a no-op.
func (NoopEventSink) Publish(string, string, any) {}

// TargetExecutor executes a single target within a run or benchmark job.
type TargetExecutor func(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	sink EventSink,
) config.TargetExecutionResult

// JobHandle exposes state transition and result hooks to a running job function.
type JobHandle struct {
	ID             string
	Sink           EventSink
	SetState       func(state string)
	SetResults     func(results []config.TargetExecutionResult, parity *config.ParityResult, totalCU float64)
	SetExtraResult func(extraKind string, payload any)
}

// EvaluateParity evaluates cross-target parity across all succeeded targets in results.
// Mode is "sha256" (default) or "sci". Parity is evaluated as soon as >= 2 targets succeeded.
func EvaluateParity(results []config.TargetExecutionResult, mode string) *config.ParityResult {
	if mode == "" {
		mode = "sha256"
	}

	groups := make(map[string][]runner.TargetID)
	qualified := 0
	for _, r := range results {
		if r.Status != "succeeded" {
			continue
		}
		var val string
		if mode == "sci" {
			val = r.Sci
		} else {
			val = r.SHA256
		}
		if val == "" {
			continue
		}
		qualified++
		groups[val] = append(groups[val], r.TargetID)
	}

	if qualified < 2 {
		return &config.ParityResult{
			Evaluated: false,
			Mode:      mode,
			Unanimous: false,
		}
	}

	if len(groups) == 1 {
		for val := range groups {
			return &config.ParityResult{
				Evaluated: true,
				Mode:      mode,
				Unanimous: true,
				Value:     val,
			}
		}
	}

	divergent := make([]config.DivergentGroup, 0, len(groups))
	for val, targets := range groups {
		sortedTargets := append([]runner.TargetID(nil), targets...)
		sort.Slice(sortedTargets, func(i, j int) bool { return sortedTargets[i] < sortedTargets[j] })
		divergent = append(divergent, config.DivergentGroup{
			Value:   val,
			Targets: sortedTargets,
		})
	}
	sort.Slice(divergent, func(i, j int) bool {
		if len(divergent[i].Targets) != len(divergent[j].Targets) {
			return len(divergent[i].Targets) > len(divergent[j].Targets)
		}
		return divergent[i].Value < divergent[j].Value
	})

	return &config.ParityResult{
		Evaluated:       true,
		Mode:            mode,
		Unanimous:       false,
		DivergentGroups: divergent,
	}
}

// AggregateTerminalState computes the terminal job state using the PRD §4.6B strict priority:
// canceled > verify_failed > timed_out > failed > succeeded.
func AggregateTerminalState(
	results []config.TargetExecutionResult,
	parity *config.ParityResult,
	jobCanceled bool,
	jobTimedOut bool,
) string {
	hasCanceled := jobCanceled
	hasVerifyFailed := parity != nil && parity.Evaluated && !parity.Unanimous
	hasTimedOut := jobTimedOut
	hasFailed := false

	for _, r := range results {
		switch r.Status {
		case "canceled":
			hasCanceled = true
		case "verify_failed":
			hasVerifyFailed = true
		case "timed_out":
			hasTimedOut = true
		case "failed":
			hasFailed = true
		}
	}

	switch {
	case hasCanceled:
		return config.JobStateCanceled
	case hasVerifyFailed:
		return config.JobStateVerifyFailed
	case hasTimedOut:
		return config.JobStateTimedOut
	case hasFailed:
		return config.JobStateFailed
	default:
		return config.JobStateSucceeded
	}
}

// ShouldRunTargetsSerially reports whether targets inside a multi-target duel must execute
// sequentially (N >= 100M, or any CUDA/Colab target, or <= 1 target, PRD §4.6A).
func ShouldRunTargetsSerially(req config.RunRequest) bool {
	if len(req.Targets) <= 1 {
		return true
	}
	var maxN uint64
	if req.Mode == "list" {
		_, maxN, _ = preflight.ValidateListSpec(req.ListSpec)
	} else {
		maxN, _ = preflight.ParseUint64Strict(req.N)
	}
	if maxN >= 100_000_000 {
		return true
	}
	for _, t := range req.Targets {
		if config.IsColabTarget(t) || t == runner.FibGPUCudaNTT || t == runner.FibGPUCudaCuFFT || t == runner.FibCPUGPUCUDA {
			return true
		}
	}
	return false
}
