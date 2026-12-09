package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
}

type recordedEvent struct {
	jobID     string
	eventType string
	payload   any
}

func (s *recordingSink) Publish(jobID, eventType string, payload any) {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{jobID: jobID, eventType: eventType, payload: payload})
	s.mu.Unlock()
}

func (s *recordingSink) stateSequence(jobID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, ev := range s.events {
		if ev.jobID == jobID && ev.eventType == "job.state" {
			if m, ok := ev.payload.(map[string]any); ok {
				if st, ok := m["state"].(string); ok {
					out = append(out, st)
				}
			}
		}
	}
	return out
}

func openTestStore(t *testing.T) *store.JSONLStore {
	t.Helper()
	st, err := store.OpenJSONL(t.TempDir())
	if err != nil {
		t.Fatalf("OpenJSONL failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func waitJobTerminal(t *testing.T, sched *scheduler.Scheduler, jobID string, timeout time.Duration) config.JobRecord {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if rec, ok := sched.GetJob(jobID); ok && config.IsTerminalJobState(rec.State) {
			return rec
		}
		time.Sleep(10 * time.Millisecond)
	}
	rec, _ := sched.GetJob(jobID)
	t.Fatalf("timed out waiting for job %s to reach terminal state (last state=%q)", jobID, rec.State)
	return rec
}

func TestLockHierarchyNoDeadlockAndHeavyRamSerialization(t *testing.T) {
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	var heavyActive atomic.Int32
	var heavyOverlap atomic.Bool
	heavy1Started := make(chan struct{})
	releaseHeavy1 := make(chan struct{})

	// Job 1 holds heavyRamMu + cpuPool.
	id1, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			if heavyActive.Add(1) > 1 {
				heavyOverlap.Store(true)
			}
			close(heavy1Started)
			<-releaseHeavy1
			heavyActive.Add(-1)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit heavy1 failed: %v", err)
	}
	<-heavy1Started

	// Job 2 also requests heavyRamMu -> must serialize after Job 1.
	heavy2Started := make(chan struct{})
	id2, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			if heavyActive.Add(1) > 1 {
				heavyOverlap.Store(true)
			}
			close(heavy2Started)
			time.Sleep(20 * time.Millisecond)
			heavyActive.Add(-1)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit heavy2 failed: %v", err)
	}

	// Job 3 requests gpuColabMu -> decoupled from local heavyRamMu, MUST run in parallel!
	colabStarted := make(chan struct{})
	idColab, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{GPUColab: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(colabStarted)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit colab failed: %v", err)
	}

	select {
	case <-colabStarted:
	case <-time.After(1 * time.Second):
		t.Fatalf("gpuColabMu job was blocked by local heavyRamMu (must be decoupled, Q10)")
	}

	select {
	case <-heavy2Started:
		t.Fatalf("heavy2 started while heavy1 still held heavyRamMu")
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseHeavy1)
	waitJobTerminal(t, sched, id1, 2*time.Second)
	waitJobTerminal(t, sched, id2, 2*time.Second)
	waitJobTerminal(t, sched, idColab, 2*time.Second)

	if heavyOverlap.Load() {
		t.Fatalf("heavyRamMu jobs overlapped")
	}
}

func TestBuildMuTryLockReturnsConflict(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 2)

	buildStarted := make(chan struct{})
	releaseBuild := make(chan struct{})

	id1, err := sched.SubmitBuild(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBuild},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(buildStarted)
			<-releaseBuild
			return nil
		},
	)
	if err != nil {
		t.Fatalf("first SubmitBuild failed: %v", err)
	}
	<-buildStarted

	_, err2 := sched.SubmitBuild(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBuild},
		func(ctx context.Context, h *scheduler.JobHandle) error { return nil },
	)
	if !errors.Is(err2, scheduler.ErrLockBusy) {
		t.Fatalf("second concurrent SubmitBuild error = %v, want ErrLockBusy (RF-BE-03)", err2)
	}

	close(releaseBuild)
	waitJobTerminal(t, sched, id1, 2*time.Second)
}

func TestBuildMuExcludesConcurrentRuns(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 2)

	buildStarted := make(chan struct{})
	releaseBuild := make(chan struct{})
	var buildFinished atomic.Bool

	buildID, err := sched.SubmitBuild(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindBuild},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(buildStarted)
			<-releaseBuild
			buildFinished.Store(true)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("SubmitBuild failed: %v", err)
	}
	<-buildStarted

	runStartedWhileBuildHeld := atomic.Bool{}
	runID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			if !buildFinished.Load() {
				runStartedWhileBuildHeld.Store(true)
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit run failed: %v", err)
	}

	time.Sleep(60 * time.Millisecond)
	close(releaseBuild)

	waitJobTerminal(t, sched, buildID, 2*time.Second)
	waitJobTerminal(t, sched, runID, 2*time.Second)

	if runStartedWhileBuildHeld.Load() {
		t.Fatalf("run entered running state while buildMu was held (RF-BE-03)")
	}
}

func TestIntraDuelSerialVsParallel(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 2)

	// 1. Exploratory CPU duel N=1000 -> parallel bounded by cpuPool=2.
	var maxConcurrentSmall atomic.Int32
	var curSmall atomic.Int32
	smallReq := config.RunRequest{
		Mode:    "single",
		N:       "1000",
		Targets: []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.PolyRust},
		Format:  "bin",
	}
	idSmall, err := sched.SubmitRun(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun, Request: smallReq},
		smallReq,
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			c := curSmall.Add(1)
			for {
				prev := maxConcurrentSmall.Load()
				if c <= prev || maxConcurrentSmall.CompareAndSwap(prev, c) {
					break
				}
			}
			time.Sleep(40 * time.Millisecond)
			curSmall.Add(-1)
			ms := 1.0
			return config.TargetExecutionResult{
				TargetID:  target,
				Status:    "succeeded",
				ComputeMS: &ms,
				WallMS:    2.0,
				SHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			}
		},
	)
	if err != nil {
		t.Fatalf("SubmitRun small duel failed: %v", err)
	}
	recSmall := waitJobTerminal(t, sched, idSmall, 3*time.Second)
	if recSmall.State != config.JobStateSucceeded {
		t.Fatalf("small duel state = %q, want succeeded", recSmall.State)
	}
	if maxConcurrentSmall.Load() > 2 || maxConcurrentSmall.Load() < 2 {
		t.Fatalf("small duel max concurrency = %d, want 2 (bounded by cpuPool=2)", maxConcurrentSmall.Load())
	}

	// 2. Heavy duel N=100M -> strictly serial (max concurrency == 1).
	var maxConcurrentHeavy atomic.Int32
	var curHeavy atomic.Int32
	heavyReq := config.RunRequest{
		Mode:    "single",
		N:       "100000000",
		Targets: []runner.TargetID{runner.FibCPUFast, runner.PolyGo, runner.PolyRust},
		Format:  "bin",
	}
	idHeavy, err := sched.SubmitRun(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun, Request: heavyReq},
		heavyReq,
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			c := curHeavy.Add(1)
			for {
				prev := maxConcurrentHeavy.Load()
				if c <= prev || maxConcurrentHeavy.CompareAndSwap(prev, c) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			curHeavy.Add(-1)
			ms := 10.0
			return config.TargetExecutionResult{
				TargetID:  target,
				Status:    "succeeded",
				ComputeMS: &ms,
				WallMS:    15.0,
				SHA256:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			}
		},
	)
	if err != nil {
		t.Fatalf("SubmitRun heavy duel failed: %v", err)
	}
	recHeavy := waitJobTerminal(t, sched, idHeavy, 3*time.Second)
	if recHeavy.State != config.JobStateSucceeded {
		t.Fatalf("heavy duel state = %q, want succeeded", recHeavy.State)
	}
	if maxConcurrentHeavy.Load() != 1 {
		t.Fatalf("heavy duel (N>=100M) max concurrency = %d, want 1 (strictly serial)", maxConcurrentHeavy.Load())
	}
}

func TestStateMachineTransitionsAndAggregationPriority(t *testing.T) {
	// 1. Aggregation priority: canceled > verify_failed > timed_out > failed > succeeded.
	if got := scheduler.AggregateTerminalState(
		[]config.TargetExecutionResult{{Status: "verify_failed"}, {Status: "canceled"}},
		nil, false, false,
	); got != config.JobStateCanceled {
		t.Fatalf("expected canceled > verify_failed, got %q", got)
	}
	if got := scheduler.AggregateTerminalState(
		[]config.TargetExecutionResult{{Status: "timed_out"}, {Status: "verify_failed"}},
		nil, false, false,
	); got != config.JobStateVerifyFailed {
		t.Fatalf("expected verify_failed > timed_out, got %q", got)
	}
	if got := scheduler.AggregateTerminalState(
		[]config.TargetExecutionResult{{Status: "failed"}, {Status: "timed_out"}},
		nil, false, false,
	); got != config.JobStateTimedOut {
		t.Fatalf("expected timed_out > failed, got %q", got)
	}
	if got := scheduler.AggregateTerminalState(
		[]config.TargetExecutionResult{{Status: "succeeded"}, {Status: "failed"}},
		nil, false, false,
	); got != config.JobStateFailed {
		t.Fatalf("expected failed > succeeded, got %q", got)
	}

	// 2. Parity mismatch across >= 2 succeeded targets forces verify_failed.
	st := openTestStore(t)
	sink := &recordingSink{}
	sched := scheduler.New(st, sink, 2)

	req := config.RunRequest{
		Mode:    "single",
		N:       "1000",
		Targets: []runner.TargetID{runner.FibCPUFast, runner.PolyGo},
		Format:  "bin",
	}
	id, err := sched.SubmitRun(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun, Request: req},
		req,
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, jobID string, req config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			sha := "1111111111111111111111111111111111111111111111111111111111111111"
			if target == runner.PolyGo {
				sha = "2222222222222222222222222222222222222222222222222222222222222222"
			}
			return config.TargetExecutionResult{TargetID: target, Status: "succeeded", SHA256: sha, WallMS: 1}
		},
	)
	if err != nil {
		t.Fatalf("SubmitRun mismatch failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, id, 2*time.Second)
	if rec.State != config.JobStateVerifyFailed {
		t.Fatalf("mismatch duel state = %q, want verify_failed", rec.State)
	}
	if rec.Parity == nil || !rec.Parity.Evaluated || rec.Parity.Unanimous || len(rec.Parity.DivergentGroups) != 2 {
		t.Fatalf("unexpected parity result: %+v", rec.Parity)
	}

	states := sink.stateSequence(id)
	for _, want := range []string{config.JobStateQueued, config.JobStatePreflight, config.JobStateWaitingLock, config.JobStateRunning, config.JobStateVerifying, config.JobStateVerifyFailed} {
		found := false
		for _, s := range states {
			if s == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected state transition %q in sequence %v", want, states)
		}
	}

	// 3. Cancel from waiting_lock transitions cleanly to canceled.
	blockerStarted := make(chan struct{})
	releaseBlocker := make(chan struct{})
	blockID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{HeavyRAM: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(blockerStarted)
			<-releaseBlocker
			return nil
		},
	)
	if err != nil {
		t.Fatalf("blocker submit failed: %v", err)
	}
	<-blockerStarted

	waitID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{HeavyRAM: true},
		func(ctx context.Context, h *scheduler.JobHandle) error { return nil },
	)
	if err != nil {
		t.Fatalf("waiter submit failed: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if err := sched.Cancel(waitID); err != nil {
		t.Fatalf("Cancel(waiting_lock) failed: %v", err)
	}
	waitRec := waitJobTerminal(t, sched, waitID, 2*time.Second)
	if waitRec.State != config.JobStateCanceled {
		t.Fatalf("canceled waiting_lock job state = %q, want canceled", waitRec.State)
	}
	close(releaseBlocker)
	waitJobTerminal(t, sched, blockID, 2*time.Second)
}

func TestGracefulShutdownRejectsNewJobsAndCancelsActive(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 2)

	started := make(chan struct{})
	jobID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	<-started

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sched.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	// New submissions after Shutdown must be rejected with ErrShuttingDown (503).
	_, errAfter := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error { return nil },
	)
	if !errors.Is(errAfter, scheduler.ErrShuttingDown) {
		t.Fatalf("expected ErrShuttingDown after Shutdown, got %v", errAfter)
	}

	// Active job must be persisted as canceled in store.
	persisted, ok, err := st.GetJob(jobID)
	if err != nil || !ok {
		t.Fatalf("expected canceled job persisted in store, ok=%v err=%v", ok, err)
	}
	if persisted.State != config.JobStateCanceled {
		t.Fatalf("persisted state after shutdown = %q, want canceled", persisted.State)
	}
}
