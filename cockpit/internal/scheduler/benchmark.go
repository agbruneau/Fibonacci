package scheduler

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// BenchmarkRequest configures a serial multi-scale benchmark campaign (FR-BENCH-01, FR-BENCH-02).
type BenchmarkRequest struct {
	Preset           string                   `json:"preset,omitempty"`
	Scales           []string                 `json:"scales"`
	Targets          []runner.TargetID        `json:"targets"`
	Warmup           int                      `json:"warmup"`
	Runs             int                      `json:"runs"`
	Format           string                   `json:"format,omitempty"`
	Precision        int                      `json:"precision,omitempty"`
	TimeoutSec       int                      `json:"timeout_sec,omitempty"`
	OverrideWarnings bool                     `json:"override_warnings,omitempty"`
	GitCommit        string                   `json:"git_commit,omitempty"`
	GitDirty         bool                     `json:"git_dirty,omitempty"`
	EnvProvenance    *config.EnvProvenance    `json:"env_provenance,omitempty"`
	FibCPU           *config.FibCPUOptions    `json:"fibcpu,omitempty"`
	FibPoly          *config.FibPolyOptions   `json:"fibpoly,omitempty"`
	FibGPU           *config.FibGPUOptions    `json:"fibgpu,omitempty"`
	FibCPUGPU        *config.FibCPUGPUOptions `json:"fibcpugpu,omitempty"`
}

// BenchIterationEvent is the payload emitted on SSE event "bench.iteration" (PRD §7.3).
type BenchIterationEvent struct {
	JobID     string          `json:"job_id"`
	TargetID  runner.TargetID `json:"target_id"`
	N         string          `json:"n"`
	Phase     string          `json:"phase"` // "warmup" | "run"
	Iteration int             `json:"iteration"`
	Total     int             `json:"total"`
	ComputeMS *float64        `json:"compute_ms"`
	WallMS    float64         `json:"wall_ms"`
}

// ComputeDurationStats returns min, median, p95, and max over a non-empty sample slice.
func ComputeDurationStats(samples []float64) config.DurationStats {
	if len(samples) == 0 {
		return config.DurationStats{}
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)

	n := len(sorted)
	var median float64
	if n%2 == 1 {
		median = sorted[n/2]
	} else {
		median = (sorted[n/2-1] + sorted[n/2]) / 2.0
	}

	p95Idx := int(math.Ceil(0.95*float64(n))) - 1
	if p95Idx < 0 {
		p95Idx = 0
	}
	if p95Idx >= n {
		p95Idx = n - 1
	}

	return config.DurationStats{
		Min:    sorted[0],
		Median: median,
		P95:    sorted[p95Idx],
		Max:    sorted[n-1],
	}
}

// ColabBenchExecutor runs a single native `fibgpu bench --target colab` invocation for one
// Colab target across all requested scales, warmup iterations, and measured runs on one VM.
type ColabBenchExecutor func(
	ctx context.Context,
	jobID string,
	req BenchmarkRequest,
	target runner.TargetID,
	sink EventSink,
) (campaign config.BenchmarkCampaignResult, cuDelta float64, err error)

// RunBenchmarkCampaign executes a strictly serial multi-scale benchmark campaign,
// emitting SSE "bench.iteration" events and aggregating min/median/p95/max stats.
func RunBenchmarkCampaign(
	ctx context.Context,
	jobID string,
	req BenchmarkRequest,
	exec TargetExecutor,
	sink EventSink,
) (config.BenchmarkCampaignResult, error) {
	campaign, _, err := RunBenchmarkCampaignWithColab(ctx, jobID, req, exec, nil, sink)
	return campaign, err
}

// RunBenchmarkCampaignWithColab executes a serial multi-scale benchmark campaign, routing Colab
// targets through a single colabBench invocation per target (1 VM for all scales/warmup/runs)
// while accumulating every CU delta (including warmup iterations) into totalCU.
func RunBenchmarkCampaignWithColab(
	ctx context.Context,
	jobID string,
	req BenchmarkRequest,
	exec TargetExecutor,
	colabBench ColabBenchExecutor,
	sink EventSink,
) (config.BenchmarkCampaignResult, float64, error) {
	if sink == nil {
		sink = NoopEventSink{}
	}
	if len(req.Scales) == 0 {
		return config.BenchmarkCampaignResult{}, 0, fmt.Errorf("benchmark: at least one scale is required")
	}
	if len(req.Targets) == 0 {
		return config.BenchmarkCampaignResult{}, 0, fmt.Errorf("benchmark: at least one target is required")
	}
	if req.Warmup < 0 {
		return config.BenchmarkCampaignResult{}, 0, fmt.Errorf("benchmark: warmup must be >= 0, got %d", req.Warmup)
	}
	if req.Runs < 1 {
		return config.BenchmarkCampaignResult{}, 0, fmt.Errorf("benchmark: runs must be >= 1, got %d", req.Runs)
	}

	format := req.Format
	if format == "" {
		format = "bin"
	}

	campaign := config.BenchmarkCampaignResult{
		JobID:         jobID,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		GitCommit:     req.GitCommit,
		GitDirty:      req.GitDirty,
		EnvProvenance: config.CloneEnvProvenance(req.EnvProvenance),
		Warmup:        req.Warmup,
		Runs:          req.Runs,
		Scales:        make([]config.BenchmarkScaleResult, len(req.Scales)),
	}
	scaleIdx := make(map[string]int, len(req.Scales))
	for i, scaleN := range req.Scales {
		campaign.Scales[i] = config.BenchmarkScaleResult{
			N:       scaleN,
			Entries: make([]config.BenchmarkEntryResult, 0, len(req.Targets)),
		}
		scaleIdx[scaleN] = i
	}

	var (
		localTargets []runner.TargetID
		colabTargets []runner.TargetID
		totalCU      float64
	)
	for _, target := range req.Targets {
		if config.IsColabTarget(target) && colabBench != nil {
			colabTargets = append(colabTargets, target)
		} else {
			localTargets = append(localTargets, target)
		}
	}

	// 1. Run per-iteration local targets (or fallback targets when colabBench is nil),
	// accumulating CUDelta across BOTH warmup and measured runs.
	parityMode := "sha256"
	if format == "sci" {
		parityMode = "sci"
	}
	for i, scaleN := range req.Scales {
		scaleReps := make([]config.TargetExecutionResult, 0, len(localTargets))
		for _, target := range localTargets {
			runReq := config.RunRequest{
				Mode:             "single",
				N:                scaleN,
				Targets:          []runner.TargetID{target},
				Format:           format,
				Precision:        req.Precision,
				TimeoutSec:       req.TimeoutSec,
				OverrideWarnings: req.OverrideWarnings,
				FibCPU:           req.FibCPU,
				FibPoly:          req.FibPoly,
				FibGPU:           req.FibGPU,
				FibCPUGPU:        req.FibCPUGPU,
			}

			var targetCU float64

			// Warmup iterations (excluded from timing stats, included in CU accounting).
			for w := 1; w <= req.Warmup; w++ {
				if err := ctx.Err(); err != nil {
					return campaign, totalCU, err
				}
				res := exec(ctx, jobID, runReq, target, sink)
				if res.CUDelta > 0 {
					targetCU += res.CUDelta
					totalCU += res.CUDelta
				}
				sink.Publish(jobID, "bench.iteration", BenchIterationEvent{
					JobID:     jobID,
					TargetID:  target,
					N:         scaleN,
					Phase:     "warmup",
					Iteration: w,
					Total:     req.Warmup,
					ComputeMS: res.ComputeMS,
					WallMS:    res.WallMS,
				})
				if res.Status != "succeeded" {
					return campaign, totalCU, fmt.Errorf("benchmark warmup failed on %s N=%s: %s (%s)", target, scaleN, res.Status, res.ErrorMessage)
				}
			}

			// Measured iterations.
			computeSamples := make([]float64, 0, req.Runs)
			wallSamples := make([]float64, 0, req.Runs)
			var binaryStale bool
			var includesIO bool
			var lastMeasured config.TargetExecutionResult

			for r := 1; r <= req.Runs; r++ {
				if err := ctx.Err(); err != nil {
					return campaign, totalCU, err
				}
				res := exec(ctx, jobID, runReq, target, sink)
				if res.CUDelta > 0 {
					targetCU += res.CUDelta
					totalCU += res.CUDelta
				}
				sink.Publish(jobID, "bench.iteration", BenchIterationEvent{
					JobID:     jobID,
					TargetID:  target,
					N:         scaleN,
					Phase:     "run",
					Iteration: r,
					Total:     req.Runs,
					ComputeMS: res.ComputeMS,
					WallMS:    res.WallMS,
				})
				if res.Status != "succeeded" {
					return campaign, totalCU, fmt.Errorf("benchmark run %d/%d failed on %s N=%s: %s (%s)", r, req.Runs, target, scaleN, res.Status, res.ErrorMessage)
				}
				lastMeasured = res
				if res.ComputeMS != nil {
					computeSamples = append(computeSamples, *res.ComputeMS)
				}
				wallSamples = append(wallSamples, res.WallMS)
				if res.BinaryStale {
					binaryStale = true
				}
				if res.ComputeMSIncludesIO {
					includesIO = true
				}
			}

			if lastMeasured.Status == "succeeded" {
				scaleReps = append(scaleReps, lastMeasured)
			}

			entry := config.BenchmarkEntryResult{
				TargetID:            target,
				BinaryStale:         binaryStale,
				ComputeMSIncludesIO: includesIO,
				WallMS:              ComputeDurationStats(wallSamples),
				CUDelta:             targetCU,
			}
			if len(computeSamples) > 0 {
				stats := ComputeDurationStats(computeSamples)
				entry.ComputeMS = &stats
			}
			campaign.Scales[i].Entries = append(campaign.Scales[i].Entries, entry)
		}
		if len(scaleReps) >= 2 {
			if p := EvaluateParity(scaleReps, parityMode); p != nil && p.Evaluated {
				campaign.Scales[i].Parity = p
			}
		}
	}

	// 2. Run each Colab target through a single native `fibgpu bench --target colab` invocation.
	for _, target := range colabTargets {
		if err := ctx.Err(); err != nil {
			return campaign, totalCU, err
		}
		colabCamp, colabCU, err := colabBench(ctx, jobID, req, target, sink)
		if colabCU > 0 {
			totalCU += colabCU
		}
		if err != nil {
			return campaign, totalCU, fmt.Errorf("benchmark colab failed on %s: %w", target, err)
		}
		for _, sc := range colabCamp.Scales {
			idx, ok := scaleIdx[sc.N]
			if !ok {
				idx = len(campaign.Scales)
				scaleIdx[sc.N] = idx
				campaign.Scales = append(campaign.Scales, config.BenchmarkScaleResult{
					N:       sc.N,
					Entries: make([]config.BenchmarkEntryResult, 0, len(sc.Entries)),
				})
			}
			for _, entry := range sc.Entries {
				campaign.Scales[idx].Entries = append(campaign.Scales[idx].Entries, entry)
				var computeMed *float64
				if entry.ComputeMS != nil {
					med := entry.ComputeMS.Median
					computeMed = &med
				}
				sink.Publish(jobID, "bench.iteration", BenchIterationEvent{
					JobID:     jobID,
					TargetID:  entry.TargetID,
					N:         sc.N,
					Phase:     "run",
					Iteration: req.Runs,
					Total:     req.Runs,
					ComputeMS: computeMed,
					WallMS:    entry.WallMS.Median,
				})
			}
		}
	}

	return campaign, totalCU, nil
}

// SubmitBenchmark queues a serial benchmark campaign under heavyRamMu + gpuLocalMu
// (and gpuColabMu if any Colab target is included), persisting the campaign in store.SaveCampaign.
func (s *Scheduler) SubmitBenchmark(
	job config.JobRecord,
	req BenchmarkRequest,
	exec TargetExecutor,
) (string, error) {
	return s.SubmitBenchmarkWithColab(job, req, exec, nil)
}

// SubmitBenchmarkWithColab queues a serial benchmark campaign, routing Colab targets through
// colabBench (single `fibgpu bench --target colab` VM per target) when provided.
func (s *Scheduler) SubmitBenchmarkWithColab(
	job config.JobRecord,
	req BenchmarkRequest,
	exec TargetExecutor,
	colabBench ColabBenchExecutor,
) (string, error) {
	hasColab := false
	hasLocal := false
	hasCUDA := false
	hasFlint := false
	for _, t := range req.Targets {
		if config.IsColabTarget(t) {
			hasColab = true
		} else {
			hasLocal = true
		}
		if t == runner.FibGPUCudaNTT || t == runner.FibGPUCudaCuFFT || t == runner.FibCPUGPUCUDA {
			hasCUDA = true
		}
		if t == runner.FibGPUFlint {
			hasFlint = true
		}
	}

	locks := LockSet{
		GPUColab: hasColab,
		HeavyRAM: hasLocal,
		GPULocal: hasLocal,
		CPUSlots: hasLocal,
	}

	opts := GenericJobOptions{
		TimeoutSec:  req.TimeoutSec,
		IsBenchmark: true,
		IsColab:     hasColab,
	}

	if req.EnvProvenance == nil && job.EnvProvenance != nil {
		req.EnvProvenance = config.CloneEnvProvenance(job.EnvProvenance)
	} else if job.EnvProvenance == nil && req.EnvProvenance != nil {
		job.EnvProvenance = config.CloneEnvProvenance(req.EnvProvenance)
	}

	return s.submitInternal(job, locks, false, hasCUDA, hasFlint, opts, func(ctx context.Context, h *JobHandle) error {
		campaign, totalCU, err := RunBenchmarkCampaignWithColab(ctx, h.ID, req, exec, colabBench, h.Sink)
		if err != nil {
			if totalCU > 0 {
				h.SetResults(nil, nil, totalCU)
			}
			return err
		}
		campaignParity := aggregateCampaignParity(campaign)
		h.SetExtraResult(config.ExtraKindBenchmarkCampaign, campaign)
		h.SetResults(nil, campaignParity, totalCU)
		if s.store != nil {
			if saveErr := s.store.SaveCampaign(campaign); saveErr != nil {
				return saveErr
			}
		}
		return nil
	})
}

func aggregateCampaignParity(campaign config.BenchmarkCampaignResult) *config.ParityResult {
	var (
		evaluated bool
		unanimous = true
		mode      string
		lastVal   string
		divergent []config.DivergentGroup
	)
	for _, sc := range campaign.Scales {
		if sc.Parity == nil || !sc.Parity.Evaluated {
			continue
		}
		evaluated = true
		if mode == "" {
			mode = sc.Parity.Mode
		}
		if sc.Parity.Unanimous {
			if sc.Parity.Value != "" {
				lastVal = sc.Parity.Value
			}
		} else {
			unanimous = false
			if len(divergent) == 0 && len(sc.Parity.DivergentGroups) > 0 {
				divergent = append([]config.DivergentGroup(nil), sc.Parity.DivergentGroups...)
			}
		}
	}
	if !evaluated {
		return nil
	}
	return &config.ParityResult{
		Evaluated:       true,
		Mode:            mode,
		Unanimous:       unanimous,
		Value:           lastVal,
		DivergentGroups: divergent,
	}
}
