package scheduler

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// BenchmarkRequest configures a serial multi-scale benchmark campaign (FR-BENCH-01, FR-BENCH-02).
type BenchmarkRequest struct {
	Scales     []string               `json:"scales"`
	Targets    []runner.TargetID      `json:"targets"`
	Warmup     int                    `json:"warmup"`
	Runs       int                    `json:"runs"`
	Format     string                 `json:"format,omitempty"`
	Precision  int                    `json:"precision,omitempty"`
	TimeoutSec int                    `json:"timeout_sec,omitempty"`
	GitCommit  string                 `json:"git_commit,omitempty"`
	GitDirty   bool                   `json:"git_dirty,omitempty"`
	FibCPU     *config.FibCPUOptions  `json:"fibcpu,omitempty"`
	FibPoly    *config.FibPolyOptions `json:"fibpoly,omitempty"`
	FibGPU     *config.FibGPUOptions  `json:"fibgpu,omitempty"`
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

// RunBenchmarkCampaign executes a strictly serial multi-scale benchmark campaign,
// emitting SSE "bench.iteration" events and aggregating min/median/p95/max stats.
func RunBenchmarkCampaign(
	ctx context.Context,
	jobID string,
	req BenchmarkRequest,
	exec TargetExecutor,
	sink EventSink,
) (config.BenchmarkCampaignResult, error) {
	if sink == nil {
		sink = NoopEventSink{}
	}
	if len(req.Scales) == 0 {
		return config.BenchmarkCampaignResult{}, fmt.Errorf("benchmark: at least one scale is required")
	}
	if len(req.Targets) == 0 {
		return config.BenchmarkCampaignResult{}, fmt.Errorf("benchmark: at least one target is required")
	}
	if req.Warmup < 0 {
		return config.BenchmarkCampaignResult{}, fmt.Errorf("benchmark: warmup must be >= 0, got %d", req.Warmup)
	}
	if req.Runs < 1 {
		return config.BenchmarkCampaignResult{}, fmt.Errorf("benchmark: runs must be >= 1, got %d", req.Runs)
	}

	format := req.Format
	if format == "" {
		format = "bin"
	}

	campaign := config.BenchmarkCampaignResult{
		JobID:     jobID,
		GitCommit: req.GitCommit,
		GitDirty:  req.GitDirty,
		Warmup:    req.Warmup,
		Runs:      req.Runs,
		Scales:    make([]config.BenchmarkScaleResult, 0, len(req.Scales)),
	}

	for _, scaleN := range req.Scales {
		scaleRes := config.BenchmarkScaleResult{
			N:       scaleN,
			Entries: make([]config.BenchmarkEntryResult, 0, len(req.Targets)),
		}

		for _, target := range req.Targets {
			runReq := config.RunRequest{
				Mode:       "single",
				N:          scaleN,
				Targets:    []runner.TargetID{target},
				Format:     format,
				Precision:  req.Precision,
				TimeoutSec: req.TimeoutSec,
				FibCPU:     req.FibCPU,
				FibPoly:    req.FibPoly,
				FibGPU:     req.FibGPU,
			}

			// Warmup iterations (excluded from stats).
			for w := 1; w <= req.Warmup; w++ {
				if err := ctx.Err(); err != nil {
					return campaign, err
				}
				res := exec(ctx, jobID, runReq, target, sink)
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
					return campaign, fmt.Errorf("benchmark warmup failed on %s N=%s: %s (%s)", target, scaleN, res.Status, res.ErrorMessage)
				}
			}

			// Measured iterations.
			computeSamples := make([]float64, 0, req.Runs)
			wallSamples := make([]float64, 0, req.Runs)
			var binaryStale bool
			var includesIO bool
			var totalCU float64

			for r := 1; r <= req.Runs; r++ {
				if err := ctx.Err(); err != nil {
					return campaign, err
				}
				res := exec(ctx, jobID, runReq, target, sink)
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
					return campaign, fmt.Errorf("benchmark run %d/%d failed on %s N=%s: %s (%s)", r, req.Runs, target, scaleN, res.Status, res.ErrorMessage)
				}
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
				totalCU += res.CUDelta
			}

			entry := config.BenchmarkEntryResult{
				TargetID:            target,
				BinaryStale:         binaryStale,
				ComputeMSIncludesIO: includesIO,
				WallMS:              ComputeDurationStats(wallSamples),
				CUDelta:             totalCU,
			}
			if len(computeSamples) > 0 {
				stats := ComputeDurationStats(computeSamples)
				entry.ComputeMS = &stats
			}
			scaleRes.Entries = append(scaleRes.Entries, entry)
		}

		campaign.Scales = append(campaign.Scales, scaleRes)
	}

	return campaign, nil
}

// SubmitBenchmark queues a serial benchmark campaign under heavyRamMu + gpuLocalMu
// (and gpuColabMu if any Colab target is included), persisting the campaign in store.SaveCampaign.
func (s *Scheduler) SubmitBenchmark(
	job config.JobRecord,
	req BenchmarkRequest,
	exec TargetExecutor,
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
		if t == runner.FibGPUCudaNTT || t == runner.FibGPUCudaCuFFT {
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

	return s.submitInternal(job, locks, false, hasCUDA, hasFlint, func(ctx context.Context, h *JobHandle) error {
		campaign, err := RunBenchmarkCampaign(ctx, h.ID, req, exec, h.Sink)
		if err != nil {
			return err
		}
		var totalCU float64
		for _, sc := range campaign.Scales {
			for _, e := range sc.Entries {
				totalCU += e.CUDelta
			}
		}
		h.SetResults(nil, nil, totalCU)
		if s.store != nil {
			if saveErr := s.store.SaveCampaign(campaign); saveErr != nil {
				return saveErr
			}
		}
		return nil
	})
}
