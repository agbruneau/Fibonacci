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

func TestLockManagerCancelRollbackNoDoubleBuildReaderDecrement(t *testing.T) {
	lm := scheduler.NewLockManager(1)

	var changeCount atomic.Int32
	lm.SetOnChange(func(snap scheduler.LockSnapshot) {
		changeCount.Add(1)
		// Calling Snapshot inside callback must never deadlock.
		_ = lm.Snapshot()
	})

	// Job 1 holds CPUSlots (+ GPULocal) -> buildReaders == 1.
	if err := lm.Acquire(context.Background(), scheduler.LockSet{GPULocal: true, CPUSlots: true}); err != nil {
		t.Fatalf("job1 Acquire failed: %v", err)
	}

	// Job 2 acquires buildReaders (2) + HeavyRAM, then blocks on GPULocal/CPUSlots and is canceled.
	ctx2, cancel2 := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- lm.Acquire(ctx2, scheduler.LockSet{HeavyRAM: true, GPULocal: true, CPUSlots: true})
	}()

	// Wait until job 2 holds HeavyRAM.
	deadline := time.Now().Add(2 * time.Second)
	for !lm.Snapshot().HeavyRAMHeld {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for job2 to acquire HeavyRAM")
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel2()
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("job2 Acquire err = %v, want context.Canceled", err)
	}

	// HeavyRAM must be rolled back, but buildReaders must still be 1 (Job 1 is still active!),
	// so TryAcquireBuild MUST return ErrLockBusy!
	if snap := lm.Snapshot(); snap.HeavyRAMHeld {
		t.Fatalf("HeavyRAM still held after job2 rollback: %+v", snap)
	}
	if err := lm.TryAcquireBuild(); !errors.Is(err, scheduler.ErrLockBusy) {
		t.Fatalf("TryAcquireBuild succeeded while job1 still holds local locks (double buildReaders decrement bug): err=%v", err)
	}

	// Now release Job 1 -> buildReaders == 0 -> TryAcquireBuild must succeed.
	lm.Release(scheduler.LockSet{GPULocal: true, CPUSlots: true})
	if err := lm.TryAcquireBuild(); err != nil {
		t.Fatalf("TryAcquireBuild after job1 release failed: %v", err)
	}
	lm.Release(scheduler.LockSet{Build: true})

	if changeCount.Load() == 0 {
		t.Fatalf("expected SetOnChange callback to be invoked on lock transitions")
	}
}

func TestSchedulerAppliesDefaultTimeoutSecCustomAndFloorRules(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 2)

	// 1. Verify timeout formula rules (Spec §8.1 #3).
	var cfgTimeout atomic.Int32
	cfgTimeout.Store(300) // default uncustomized
	sched.SetDefaultTimeoutProvider(func() int { return int(cfgTimeout.Load()) })

	if got := sched.ResolveTimeout(config.JobKindRun, 0, false, false); got != 300*time.Second {
		t.Fatalf("default run timeout = %v, want 300s", got)
	}
	if got := sched.ResolveTimeout(config.JobKindBuild, 0, false, false); got != 600*time.Second {
		t.Fatalf("default build floor = %v, want 600s", got)
	}
	if got := sched.ResolveTimeout(config.JobKindSuite, 0, false, false); got != 600*time.Second {
		t.Fatalf("default suite floor = %v, want 600s", got)
	}
	if got := sched.ResolveTimeout(config.JobKindBench, 0, true, false); got != 600*time.Second {
		t.Fatalf("default bench floor = %v, want 600s", got)
	}
	if got := sched.ResolveTimeout(config.JobKindRun, 0, false, true); got != 900*time.Second {
		t.Fatalf("default colab floor = %v, want 900s", got)
	}
	// Custom cfg.DefaultTimeoutSec != 300 is honored (no 600s floor override) and clamped to caps.
	cfgTimeout.Store(45)
	if got := sched.ResolveTimeout(config.JobKindBuild, 0, false, false); got != 45*time.Second {
		t.Fatalf("custom 45s build timeout = %v, want 45s", got)
	}
	cfgTimeout.Store(10000)
	if got := sched.ResolveTimeout(config.JobKindRun, 0, false, false); got != 3600*time.Second {
		t.Fatalf("local cap timeout = %v, want 3600s", got)
	}
	if got := sched.ResolveTimeout(config.JobKindRun, 0, false, true); got != 7200*time.Second {
		t.Fatalf("colab cap timeout = %v, want 7200s", got)
	}
	// Explicit request TimeoutSec overrides config.
	if got := sched.ResolveTimeout(config.JobKindBuild, 12, false, false); got != 12*time.Second {
		t.Fatalf("explicit req timeout = %v, want 12s", got)
	}

	// 2. Live expiration test under -race with custom 1s default timeout.
	cfgTimeout.Store(1)
	jobID, err := sched.SubmitGenericJobWithOptions(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{CPUSlots: true},
		scheduler.GenericJobOptions{},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			<-ctx.Done()
			return ctx.Err()
		},
	)
	if err != nil {
		t.Fatalf("SubmitGenericJobWithOptions failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, jobID, 4*time.Second)
	if rec.State != config.JobStateTimedOut {
		t.Fatalf("timed-out job state = %q, want timed_out", rec.State)
	}
}

func TestSchedulerTracksIsBenchmarkActiveAndTrimsCompletedWhileLongJobActive(t *testing.T) {
	st := openTestStore(t)
	sched := scheduler.New(st, nil, 4)

	// 1. Regular run holding HeavyRAM must NOT set IsBenchmarkActive().
	runStarted := make(chan struct{})
	releaseRun := make(chan struct{})
	runID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(runStarted)
			<-releaseRun
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit run failed: %v", err)
	}
	<-runStarted
	if !sched.IsHeavyRAMHeld() {
		t.Fatalf("expected IsHeavyRAMHeld() == true")
	}
	if sched.IsBenchmarkActive() {
		t.Fatalf("expected IsBenchmarkActive() == false during non-benchmark HeavyRAM run")
	}
	close(releaseRun)
	waitJobTerminal(t, sched, runID, 2*time.Second)

	// 2. bench / fibpoly_bench / calibrate / echelle MUST activate IsBenchmarkActive() and support SetExtraResult.
	for _, tc := range []struct {
		kind      string
		extraKind string
		opts      scheduler.GenericJobOptions
	}{
		{config.JobKindBench, config.ExtraKindFibPolyBench, scheduler.GenericJobOptions{IsBenchmark: true}},
		{config.JobKindCalibrate, "", scheduler.GenericJobOptions{}},
		{config.JobKindEchelle, config.ExtraKindEchelle, scheduler.GenericJobOptions{}},
	} {
		started := make(chan struct{})
		release := make(chan struct{})
		id, err := sched.SubmitGenericJobWithOptions(
			config.JobRecord{ID: store.NewUUIDv7(), Kind: tc.kind, ExtraKind: tc.extraKind},
			scheduler.LockSet{CPUSlots: true},
			tc.opts,
			func(ctx context.Context, h *scheduler.JobHandle) error {
				close(started)
				<-release
				if tc.extraKind != "" {
					h.SetExtraResult(tc.extraKind, map[string]any{"ok": true})
				}
				return nil
			},
		)
		if err != nil {
			t.Fatalf("Submit %s failed: %v", tc.kind, err)
		}
		<-started
		if !sched.IsBenchmarkActive() {
			t.Fatalf("expected IsBenchmarkActive() == true during %s", tc.kind)
		}
		close(release)
		rec := waitJobTerminal(t, sched, id, 2*time.Second)
		if tc.extraKind != "" && (rec.ExtraKind != tc.extraKind || len(rec.ExtraResult) == 0) {
			t.Fatalf("SetExtraResult did not persist on %s: %+v", tc.kind, rec)
		}
	}
	if sched.IsBenchmarkActive() {
		t.Fatalf("expected IsBenchmarkActive() == false after all benchmark jobs finished")
	}

	// 3. trimRecentLocked must evict terminal jobs even when index 0 is a long-running active job.
	longStarted := make(chan struct{})
	releaseLong := make(chan struct{})
	longID, err := sched.Submit(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
		scheduler.LockSet{GPUColab: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			close(longStarted)
			<-releaseLong
			return nil
		},
	)
	if err != nil {
		t.Fatalf("Submit long job failed: %v", err)
	}
	<-longStarted

	for i := range 270 {
		qid, err := sched.Submit(
			config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun},
			scheduler.LockSet{},
			func(ctx context.Context, h *scheduler.JobHandle) error { return nil },
		)
		if err != nil {
			t.Fatalf("Submit quick job #%d failed: %v", i, err)
		}
		waitJobTerminal(t, sched, qid, 2*time.Second)
	}

	active := sched.ActiveJobs()
	if len(active) > 256 {
		t.Fatalf("ActiveJobs len = %d, want <= 256 (trimRecentLocked blocked by index 0 active job)", len(active))
	}
	foundLong := false
	for _, j := range active {
		if j.ID == longID {
			foundLong = true
			break
		}
	}
	if !foundLong {
		t.Fatalf("long-running active job %s was evicted by trimRecentLocked", longID)
	}

	close(releaseLong)
	waitJobTerminal(t, sched, longID, 2*time.Second)
}

func TestSchedulerSerializesFibCPUGPUCUDA(t *testing.T) {
	req := config.RunRequest{
		Mode:    "single",
		N:       "1000",
		Targets: []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA},
		Format:  "bin",
	}
	if !scheduler.ShouldRunTargetsSerially(req) {
		t.Fatalf("ShouldRunTargetsSerially(%v) = false, want true when fibcpugpu:cuda present", req.Targets)
	}

	st := openTestStore(t)
	sched := scheduler.New(st, nil, 4)

	var curCUDA, maxCUDA atomic.Int32
	execFn := func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
		c := curCUDA.Add(1)
		for {
			prev := maxCUDA.Load()
			if c <= prev || maxCUDA.CompareAndSwap(prev, c) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		curCUDA.Add(-1)
		ms := 1.0
		return config.TargetExecutionResult{
			TargetID:  target,
			Status:    config.JobStateSucceeded,
			ComputeMS: &ms,
			WallMS:    2.0,
			SHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}
	}

	id, err := sched.SubmitRun(
		config.JobRecord{ID: store.NewUUIDv7(), Kind: config.JobKindRun, Request: req},
		req,
		scheduler.LockSet{GPULocal: true, CPUSlots: true},
		execFn,
	)
	if err != nil {
		t.Fatalf("SubmitRun failed: %v", err)
	}
	rec := waitJobTerminal(t, sched, id, 3*time.Second)
	if rec.State != config.JobStateSucceeded {
		t.Fatalf("job state = %q, want succeeded", rec.State)
	}
	if maxCUDA.Load() != 1 {
		t.Fatalf("max concurrent execution with fibcpugpu:cuda = %d, want 1 (strictly serial)", maxCUDA.Load())
	}
}
