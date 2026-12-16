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

func TestBenchmarkCampaignCountsWarmupCUDelta(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	req := scheduler.BenchmarkRequest{
		Scales:  []string{"1000000"},
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
		Warmup:  2,
		Runs:    3,
	}

	execFn := func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, s scheduler.EventSink) config.TargetExecutionResult {
		c := 10.0
		return config.TargetExecutionResult{
			TargetID:  target,
			Status:    "succeeded",
			ComputeMS: &c,
			WallMS:    15.0,
			CUDelta:   0.25, // 2 warmup + 3 runs = 5 * 0.25 = 1.25 CU total
		}
	}

	jobID, err := sched.SubmitBenchmark(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBench, Request: req},
		req,
		execFn,
	)
	if err != nil {
		t.Fatalf("SubmitBenchmark failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, jobID, 5*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("state = %q, want succeeded", rec.State)
	}
	if math.Abs(rec.TotalCUDelta-1.25) > 1e-9 {
		t.Fatalf("TotalCUDelta = %v, want 1.25 (including warmup CU)", rec.TotalCUDelta)
	}
	cum, err := st.CumulatedCUDelta(time.Time{})
	if err != nil || math.Abs(cum-1.25) > 1e-9 {
		t.Fatalf("store CumulatedCUDelta = (%v, %v), want 1.25", cum, err)
	}
}

func TestBenchmarkWithColabCallsSingleNativeBench(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	req := scheduler.BenchmarkRequest{
		Scales:  []string{"1000000", "10000000"},
		Targets: []runner.TargetID{config.TargetColabCudaNTT},
		Warmup:  1,
		Runs:    3,
	}

	var runCalls atomic.Int32
	var benchCalls atomic.Int32

	execFn := func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, s scheduler.EventSink) config.TargetExecutionResult {
		runCalls.Add(1)
		return config.TargetExecutionResult{TargetID: target, Status: "succeeded"}
	}

	colabBenchFn := func(ctx context.Context, jobID string, breq scheduler.BenchmarkRequest, target runner.TargetID, s scheduler.EventSink) (config.BenchmarkCampaignResult, float64, error) {
		benchCalls.Add(1)
		c1 := config.DurationStats{Min: 10, Median: 11, P95: 12, Max: 13}
		c2 := config.DurationStats{Min: 30, Median: 31, P95: 32, Max: 33}
		return config.BenchmarkCampaignResult{
			JobID:  jobID,
			Warmup: breq.Warmup,
			Runs:   breq.Runs,
			Scales: []config.BenchmarkScaleResult{
				{
					N: "1000000",
					Entries: []config.BenchmarkEntryResult{
						{TargetID: target, ComputeMS: &c1, WallMS: c1, CUDelta: 0.4},
					},
				},
				{
					N: "10000000",
					Entries: []config.BenchmarkEntryResult{
						{TargetID: target, ComputeMS: &c2, WallMS: c2, CUDelta: 0.4},
					},
				},
			},
		}, 0.8, nil
	}

	jobID, err := sched.SubmitBenchmarkWithColab(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBench, Request: req},
		req,
		execFn,
		colabBenchFn,
	)
	if err != nil {
		t.Fatalf("SubmitBenchmarkWithColab failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, jobID, 5*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("state = %q, want succeeded", rec.State)
	}
	if benchCalls.Load() != 1 {
		t.Fatalf("colabBench calls = %d, want exactly 1 (single VM)", benchCalls.Load())
	}
	if runCalls.Load() != 0 {
		t.Fatalf("per-iteration TargetExecutor calls = %d, want 0 for Colab target", runCalls.Load())
	}
	if math.Abs(rec.TotalCUDelta-0.8) > 1e-9 {
		t.Fatalf("TotalCUDelta = %v, want 0.8", rec.TotalCUDelta)
	}
}

func TestBenchmarkPersistsProvenanceParityAndExtraResult(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	prov := &config.EnvProvenance{
		HostOS:    "windows",
		HostArch:  "amd64",
		CPUModel:  "Test CPU",
		CPUCores:  16,
		RAMGiB:    32.0,
		GitCommit: "feedface",
	}
	req := scheduler.BenchmarkRequest{
		Scales:        []string{"100000", "1000000"},
		Targets:       []runner.TargetID{runner.FibCPUFast, runner.PolyRust},
		Warmup:        0,
		Runs:          2,
		GitCommit:     "feedface",
		EnvProvenance: prov,
	}

	execFn := func(_ context.Context, _ string, _ config.RunRequest, target runner.TargetID, _ scheduler.EventSink) config.TargetExecutionResult {
		cms := 1.25
		return config.TargetExecutionResult{
			TargetID:  target,
			Status:    config.JobStateSucceeded,
			ComputeMS: &cms,
			WallMS:    2.5,
			SHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}
	}

	jobID, err := sched.SubmitBenchmark(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBench, Request: req, GitCommit: req.GitCommit, EnvProvenance: prov},
		req,
		execFn,
	)
	if err != nil {
		t.Fatalf("SubmitBenchmark: %v", err)
	}
	rec := waitJobTerminal(t, sched, jobID, 5*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("state = %q, want succeeded", rec.State)
	}
	if rec.EnvProvenance == nil || rec.EnvProvenance.CPUModel != "Test CPU" {
		t.Fatalf("job missing EnvProvenance: %+v", rec.EnvProvenance)
	}
	if rec.ExtraKind != config.ExtraKindBenchmarkCampaign || len(rec.ExtraResult) == 0 {
		t.Fatalf("job missing benchmark_campaign ExtraResult: kind=%q len=%d", rec.ExtraKind, len(rec.ExtraResult))
	}
	if rec.Parity == nil || !rec.Parity.Evaluated || !rec.Parity.Unanimous {
		t.Fatalf("expected unanimous campaign parity on JobRecord, got %+v", rec.Parity)
	}

	campaigns, err := st.ListCampaigns(10)
	if err != nil || len(campaigns) != 1 {
		t.Fatalf("ListCampaigns = (%d, %v), want 1", len(campaigns), err)
	}
	if campaigns[0].EnvProvenance == nil || campaigns[0].EnvProvenance.CPUModel != "Test CPU" {
		t.Fatalf("campaign missing EnvProvenance: %+v", campaigns[0].EnvProvenance)
	}
	if campaigns[0].Scales[0].Parity == nil || !campaigns[0].Scales[0].Parity.Unanimous {
		t.Fatalf("scale 0 missing unanimous parity: %+v", campaigns[0].Scales[0].Parity)
	}
}

func TestBenchmarkCampaignForwardsFibCPUGPUOptions(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	threads := 6
	req := scheduler.BenchmarkRequest{
		Scales:    []string{"1000000"},
		Targets:   []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA},
		Warmup:    1,
		Runs:      2,
		FibCPUGPU: &config.FibCPUGPUOptions{Threads: &threads, Spill: "on"},
	}

	var calls atomic.Int32
	execFn := func(_ context.Context, _ string, r config.RunRequest, target runner.TargetID, _ scheduler.EventSink) config.TargetExecutionResult {
		calls.Add(1)
		if r.FibCPUGPU == nil {
			t.Errorf("target %s: RunRequest.FibCPUGPU is nil, want non-nil", target)
		} else {
			if r.FibCPUGPU.Threads == nil || *r.FibCPUGPU.Threads != threads {
				t.Errorf("target %s: RunRequest.FibCPUGPU.Threads = %v, want %d", target, r.FibCPUGPU.Threads, threads)
			}
			if r.FibCPUGPU.Spill != "on" {
				t.Errorf("target %s: RunRequest.FibCPUGPU.Spill = %q, want %q", target, r.FibCPUGPU.Spill, "on")
			}
		}
		cms := 4.2
		return config.TargetExecutionResult{
			TargetID:  target,
			Status:    config.JobStateSucceeded,
			ComputeMS: &cms,
			WallMS:    6.5,
		}
	}

	jobID, err := sched.SubmitBenchmark(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBench, Request: req},
		req,
		execFn,
	)
	if err != nil {
		t.Fatalf("SubmitBenchmark failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, jobID, 5*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("state = %q, want succeeded", rec.State)
	}
	// 1 scale * 2 targets * (1 warmup + 2 runs) = 6 executions.
	if got := calls.Load(); got != 6 {
		t.Fatalf("TargetExecutor calls = %d, want 6", got)
	}
}
