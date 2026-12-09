package scheduler_test

import (
	"context"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func TestBenchmarkCampaignSerialAcquiresHeavyRamAndGPUMu(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	req := scheduler.BenchmarkRequest{
		Scales:    []string{"1000000", "10000000"},
		Targets:   []runner.TargetID{runner.FibCPUFast, runner.FibGPUCudaNTT},
		Warmup:    1,
		Runs:      5,
		GitCommit: "abc1234",
		GitDirty:  true,
	}

	var observedHeavyHeld atomic.Bool
	var observedGPUHeld atomic.Bool
	var overlap atomic.Bool
	var active atomic.Int32
	var iterCount atomic.Int32

	// Deterministic compute/wall durations per target for exact stats verification.
	cpuCompute := []float64{10, 20, 30, 40, 50}
	cpuWall := []float64{15, 25, 35, 45, 55}
	cpuIdx := 0

	execFn := func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, s scheduler.EventSink) config.TargetExecutionResult {
		if active.Add(1) > 1 {
			overlap.Store(true)
		}
		defer active.Add(-1)

		locks := sched.LockStatus()
		if locks.HeavyRAMHeld {
			observedHeavyHeld.Store(true)
		}
		if locks.GPULocalHeld {
			observedGPUHeld.Store(true)
		}
		iterCount.Add(1)

		var cMS, wMS float64
		if target == runner.FibCPUFast && r.N == "1000000" {
			// Skip warmup index (first call for this pair)
			if cpuIdx == 0 {
				cMS, wMS = 999, 999
			} else {
				cMS = cpuCompute[cpuIdx-1]
				wMS = cpuWall[cpuIdx-1]
			}
			cpuIdx++
		} else {
			cMS, wMS = 12.5, 18.0
		}
		return config.TargetExecutionResult{
			TargetID:    target,
			Status:      "succeeded",
			BinaryStale: target == runner.FibCPUFast,
			ComputeMS:   &cMS,
			WallMS:      wMS,
			CUDelta:     0,
		}
	}

	jobID, err := sched.SubmitBenchmark(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBench, Request: req, GitCommit: req.GitCommit, GitDirty: req.GitDirty},
		req,
		execFn,
	)
	if err != nil {
		t.Fatalf("SubmitBenchmark failed: %v", err)
	}

	rec := waitJobTerminal(t, sched, jobID, 5*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("benchmark job state = %q, want succeeded", rec.State)
	}
	if overlap.Load() {
		t.Fatalf("benchmark campaign ran iterations concurrently; must be strictly serial")
	}
	if !observedHeavyHeld.Load() || !observedGPUHeld.Load() {
		t.Fatalf("expected heavyRamMu (%v) and gpuLocalMu (%v) to be held during benchmark", observedHeavyHeld.Load(), observedGPUHeld.Load())
	}

	// 2 scales * 2 targets * (1 warmup + 5 runs) = 24 executions.
	if got := iterCount.Load(); got != 24 {
		t.Fatalf("iteration count = %d, want 24", got)
	}

	// Verify SSE bench.iteration events emitted.
	sink.mu.Lock()
	benchEvents := 0
	for _, ev := range sink.events {
		if ev.jobID == jobID && ev.eventType == "bench.iteration" {
			benchEvents++
		}
	}
	sink.mu.Unlock()
	if benchEvents != 24 {
		t.Fatalf("bench.iteration SSE count = %d, want 24", benchEvents)
	}

	// Verify campaign persisted in campaigns.jsonl with exact stats and metadata.
	campaigns, err := st.ListCampaigns(10)
	if err != nil || len(campaigns) != 1 {
		t.Fatalf("ListCampaigns = (%d, %v), want 1 campaign", len(campaigns), err)
	}
	c := campaigns[0]
	if c.JobID != jobID || c.GitCommit != "abc1234" || !c.GitDirty || c.Warmup != 1 || c.Runs != 5 {
		t.Fatalf("unexpected campaign metadata: %+v", c)
	}
	if len(c.Scales) != 2 || len(c.Scales[0].Entries) != 2 {
		t.Fatalf("unexpected campaign scales layout: %+v", c.Scales)
	}

	e0 := c.Scales[0].Entries[0]
	if !e0.BinaryStale {
		t.Fatalf("expected BinaryStale=true preserved on fibcpu:fast entry")
	}
	if e0.ComputeMS == nil {
		t.Fatalf("expected non-nil ComputeMS stats")
	}
	if math.Abs(e0.ComputeMS.Min-10) > 1e-6 || math.Abs(e0.ComputeMS.Median-30) > 1e-6 ||
		math.Abs(e0.ComputeMS.P95-50) > 1e-6 || math.Abs(e0.ComputeMS.Max-50) > 1e-6 {
		t.Fatalf("unexpected compute_ms stats: %+v, want min=10 median=30 p95=50 max=50", e0.ComputeMS)
	}
	if math.Abs(e0.WallMS.Min-15) > 1e-6 || math.Abs(e0.WallMS.Median-35) > 1e-6 ||
		math.Abs(e0.WallMS.P95-55) > 1e-6 || math.Abs(e0.WallMS.Max-55) > 1e-6 {
		t.Fatalf("unexpected wall_ms stats: %+v", e0.WallMS)
	}
}
