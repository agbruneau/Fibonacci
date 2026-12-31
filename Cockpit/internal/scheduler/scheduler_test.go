package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
)

type fakeExecutor struct {
	fn          func(ctx context.Context, jobID string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, cb adapters.ExecutionCallbacks) domain.TargetResultDTO
	orphanStops atomic.Int32
}

func (f *fakeExecutor) ExecuteTarget(ctx context.Context, jobID string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, cb adapters.ExecutionCallbacks) domain.TargetResultDTO {
	if f.fn != nil {
		return f.fn(ctx, jobID, req, spec, cb)
	}
	return domain.TargetResultDTO{
		TargetID:  spec.TargetID,
		Engine:    domain.EngineForTargetID(spec.TargetID),
		Status:    domain.JobStatusCompleted,
		ErrorCode: domain.ErrCodeOK,
		Logs:      []string{"ok"},
	}
}

func (f *fakeExecutor) ColabStop(_ context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO {
	if req.Scope == "orphans" {
		f.orphanStops.Add(1)
	}
	return domain.ColabStopResponseDTO{OK: true, Scope: req.Scope, Stopped: []string{}, RemainingSessions: []domain.ColabSessionDTO{}}
}

type fakeBuilder struct {
	fn func(ctx context.Context, target string, onLog func(stream, line string)) error
}

func (b *fakeBuilder) Build(ctx context.Context, target string, onLog func(stream, line string)) error {
	if onLog != nil {
		onLog("stdout", "building "+target)
	}
	if b.fn != nil {
		return b.fn(ctx, target, onLog)
	}
	return nil
}

type fakeHistory struct {
	mu   sync.Mutex
	jobs []domain.JobDTO
}

func (h *fakeHistory) Record(job domain.JobDTO) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.jobs = append(h.jobs, job)
	return nil
}

func (h *fakeHistory) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.jobs)
}

type fakeEvents struct {
	jobs     atomic.Int32
	progress atomic.Int32
	logs     atomic.Int32
}

func (e *fakeEvents) PublishJob(domain.JobDTO)                 { e.jobs.Add(1) }
func (e *fakeEvents) PublishProgress(domain.TargetProgressDTO) { e.progress.Add(1) }
func (e *fakeEvents) PublishLog(domain.TargetLogDTO)           { e.logs.Add(1) }

func waitJobTerminal(t *testing.T, s *scheduler.Scheduler, jobID string) domain.JobDTO {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := s.Get(jobID)
		if err != nil {
			t.Fatalf("Get(%s): %v", jobID, err)
		}
		if j.Status == domain.JobStatusCompleted || j.Status == domain.JobStatusFailed || j.Status == domain.JobStatusCanceled {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for job %s", jobID)
	return domain.JobDTO{}
}

func TestSchedulerComputeBuildHistoryAndEvents(t *testing.T) {
	t.Parallel()

	art, err := artifacts.Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = art.Close() })

	hist := &fakeHistory{}
	ev := &fakeEvents{}
	exec := &fakeExecutor{
		fn: func(_ context.Context, jobID string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, cb adapters.ExecutionCallbacks) domain.TargetResultDTO {
			if cb.OnLog != nil {
				cb.OnLog("stdout", "running "+spec.TargetID)
			}
			if cb.OnProgress != nil {
				cb.OnProgress(domain.TargetProgressDTO{JobID: jobID, TargetID: spec.TargetID, Phase: "ntt", Step: 1, Total: 2})
			}
			if cb.OnColabSession != nil && domain.IsColabTarget(spec.TargetID) {
				cb.OnColabSession("fc-ckp-test-01")
			}
			return domain.TargetResultDTO{
				TargetID:  spec.TargetID,
				Engine:    domain.EngineForTargetID(spec.TargetID),
				Status:    domain.JobStatusCompleted,
				ErrorCode: domain.ErrCodeOK,
			}
		},
	}

	s := scheduler.New(scheduler.Config{
		Executor:   exec,
		Builder:    &fakeBuilder{},
		Artifacts:  art,
		Store:      hist,
		Events:     ev,
		MaxTracked: 2,
	})

	// Submit compute job with CPU + Colab.
	job, err := s.SubmitCompute(domain.CreateJobRequestDTO{
		N: "100",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetCPUFibCalc},
			{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true},
		},
	})
	if err != nil {
		t.Fatalf("SubmitCompute: %v", err)
	}
	done := waitJobTerminal(t, s, job.JobID)
	if done.Status != domain.JobStatusCompleted || len(done.Targets) != 2 {
		t.Fatalf("unexpected compute job result: %+v", done)
	}
	if hist.Count() != 1 {
		t.Errorf("expected 1 recorded compute job, got %d", hist.Count())
	}
	if ev.jobs.Load() == 0 || ev.progress.Load() == 0 || ev.logs.Load() == 0 {
		t.Errorf("expected SSE events published: jobs=%d progress=%d logs=%d", ev.jobs.Load(), ev.progress.Load(), ev.logs.Load())
	}

	// Submit 2 build jobs (must NOT record in compute history, and triggers MaxTracked=2 pruning!).
	bld, err := s.SubmitBuild(domain.BuildCPUWin)
	if err != nil {
		t.Fatalf("SubmitBuild: %v", err)
	}
	doneBld := waitJobTerminal(t, s, bld.JobID)
	if doneBld.Status != domain.JobStatusCompleted || doneBld.JobKind != domain.JobKindBuild {
		t.Fatalf("unexpected build job result: %+v", doneBld)
	}
	bld2, err := s.SubmitBuild(domain.BuildGPUWin)
	if err != nil {
		t.Fatalf("SubmitBuild 2: %v", err)
	}
	_ = waitJobTerminal(t, s, bld2.JobID)
	if hist.Count() != 1 {
		t.Errorf("build jobs must not be recorded in compute history, got %d", hist.Count())
	}
	// Oldest completed job should have been pruned once count > MaxTracked (2).
	if len(s.List("all", 0)) != 2 {
		t.Errorf("expected 2 tracked jobs after pruning, got %d", len(s.List("all", 0)))
	}
	if len(s.List(domain.JobKindBuild, 1)) != 1 {
		t.Errorf("List kind=build limit=1 failed")
	}

	// Validation & error paths.
	if _, e := s.SubmitCompute(domain.CreateJobRequestDTO{}); e == nil {
		t.Error("expected invalid compute request error")
	}
	if _, e := s.SubmitBuild("invalid-target"); e == nil {
		t.Error("expected invalid build target error")
	}
	if _, e := s.Get("missing"); !errors.Is(e, scheduler.ErrJobNotFound) {
		t.Errorf("expected ErrJobNotFound, got %v", e)
	}
	if _, e := s.Cancel("missing"); !errors.Is(e, scheduler.ErrJobNotFound) {
		t.Errorf("expected ErrJobNotFound on cancel, got %v", e)
	}
	if _, e := s.Cancel(bld2.JobID); !errors.Is(e, scheduler.ErrJobNotCancelable) {
		t.Errorf("expected ErrJobNotCancelable on completed job, got %v", e)
	}

	// Shutdown triggers Colab orphan cleanup because a Colab job ran.
	if shErr := s.Shutdown(t.Context()); shErr != nil {
		t.Fatalf("Shutdown: %v", shErr)
	}
	if exec.orphanStops.Load() != 1 {
		t.Errorf("expected Colab orphan stop on shutdown, got %d", exec.orphanStops.Load())
	}
	// Second shutdown is idempotent; submissions after shutdown fail.
	if shErr := s.Shutdown(t.Context()); shErr != nil {
		t.Errorf("second Shutdown: %v", shErr)
	}
	if _, e := s.SubmitBuild(domain.BuildCPUWin); !errors.Is(e, scheduler.ErrShuttingDown) {
		t.Errorf("expected ErrShuttingDown, got %v", e)
	}
}

func TestSchedulerConcurrencyLocksCancelWhileWaitingAndShutdown(t *testing.T) {
	t.Parallel()

	// Verify heavyLocalSem + gpuLocalSem + colabSem serialize concurrent jobs and
	// allow immediate cancellation of a job waiting on a held lock.
	var activeCUDA atomic.Int32
	var maxCUDA atomic.Int32
	started := make(chan string, 4)
	release := make(chan struct{})

	exec := &fakeExecutor{
		fn: func(ctx context.Context, jobID string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			if spec.TargetID == domain.TargetGPUCUDA {
				cur := activeCUDA.Add(1)
				for {
					prev := maxCUDA.Load()
					if cur <= prev || maxCUDA.CompareAndSwap(prev, cur) {
						break
					}
				}
				defer activeCUDA.Add(-1)
			}
			select {
			case started <- jobID:
			default:
			}
			select {
			case <-release:
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: domain.EngineForTargetID(spec.TargetID), Status: domain.JobStatusCompleted, ErrorCode: domain.ErrCodeOK}
			case <-ctx.Done():
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: domain.EngineForTargetID(spec.TargetID), Status: domain.JobStatusCanceled, ErrorCode: domain.ErrCodeCanceled}
			}
		},
	}

	s := scheduler.New(scheduler.Config{Executor: exec, Builder: &fakeBuilder{}})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })

	// 1. Submit two heavy CUDA jobs: one acquires the lock, the second waits on heavyLocalSem.
	j1, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "60M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}}})
	if err != nil {
		t.Fatal(err)
	}
	j2, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "60M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}}})
	if err != nil {
		t.Fatal(err)
	}

	activeID := <-started
	waitingID := j2.JobID
	if activeID == j2.JobID {
		waitingID = j1.JobID
	}
	time.Sleep(30 * time.Millisecond)
	if maxCUDA.Load() != 1 {
		t.Fatalf("expected heavy/gpu locks to cap concurrency at 1, saw %d", maxCUDA.Load())
	}

	// Cancel the waiting job while activeID still holds the lock (verifies context-aware lock cancel!).
	if _, cErr := s.Cancel(waitingID); cErr != nil {
		t.Fatalf("Cancel waiting job: %v", cErr)
	}
	if doneWait := waitJobTerminal(t, s, waitingID); doneWait.Status != domain.JobStatusCanceled {
		t.Errorf("expected waiting job canceled immediately, got %s", doneWait.Status)
	}

	// Also verify canceling a second GPU CUDA job waiting strictly on gpuLocalSem (N <= 50M) and Colab job waiting on colabSem.
	jSmallCUDA, _ := s.SubmitCompute(domain.CreateJobRequestDTO{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}}})
	time.Sleep(25 * time.Millisecond)
	_, _ = s.Cancel(jSmallCUDA.JobID)
	if doneSmall := waitJobTerminal(t, s, jSmallCUDA.JobID); doneSmall.Status != domain.JobStatusCanceled {
		t.Errorf("expected small CUDA job waiting on gpuLocalSem to cancel, got %s", doneSmall.Status)
	}

	// Colab concurrency cancellation test.
	jCol1, _ := s.SubmitCompute(domain.CreateJobRequestDTO{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}}})
	<-started
	jCol2, _ := s.SubmitCompute(domain.CreateJobRequestDTO{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}}})
	time.Sleep(25 * time.Millisecond)
	_, _ = s.Cancel(jCol2.JobID)
	if doneCol2 := waitJobTerminal(t, s, jCol2.JobID); doneCol2.Status != domain.JobStatusCanceled {
		t.Errorf("expected jCol2 waiting on colabSem to cancel, got %s", doneCol2.Status)
	}

	close(release)
	if doneAct := waitJobTerminal(t, s, activeID); doneAct.Status != domain.JobStatusCompleted {
		t.Errorf("expected active CUDA job completed, got %s", doneAct.Status)
	}
	if doneCol1 := waitJobTerminal(t, s, jCol1.JobID); doneCol1.Status != domain.JobStatusCompleted {
		t.Errorf("expected jCol1 completed, got %s", doneCol1.Status)
	}
}

func TestSchedulerFailuresBuildCancelAndNilDeps(t *testing.T) {
	t.Parallel()

	failExec := &fakeExecutor{
		fn: func(_ context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			if spec.TargetID == domain.TargetGPUInproc {
				return domain.TargetResultDTO{
					TargetID:  spec.TargetID,
					Engine:    "inproc",
					Status:    domain.JobStatusCanceled,
					ErrorCode: domain.ErrCodeCanceled,
				}
			}
			return domain.TargetResultDTO{
				TargetID:  spec.TargetID,
				Engine:    "cpu",
				Status:    domain.JobStatusFailed,
				ErrorCode: domain.ErrCodePreflightRAM,
			}
		},
	}
	buildBlock := make(chan struct{})
	b := &fakeBuilder{
		fn: func(ctx context.Context, target string, _ func(string, string)) error {
			if target == domain.BuildGPUWin {
				<-buildBlock
				return ctx.Err()
			}
			return errors.New("compile error")
		},
	}

	s := scheduler.New(scheduler.Config{Executor: failExec, Builder: b, MaxQueued: 4})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })

	// Failed compute job (with empty ErrorMessage falling back to ErrorCode).
	fj, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJobTerminal(t, s, fj.JobID); done.Status != domain.JobStatusFailed || done.Error == "" {
		t.Fatalf("expected failed compute job, got %+v", done)
	}

	// Target returning canceled status propagates job canceled status.
	cj, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUInproc}}})
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJobTerminal(t, s, cj.JobID); done.Status != domain.JobStatusCanceled {
		t.Fatalf("expected canceled compute job, got %+v", done)
	}

	// Failed build job.
	fb, err := s.SubmitBuild(domain.BuildCPUWin)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJobTerminal(t, s, fb.JobID); done.Status != domain.JobStatusFailed {
		t.Fatalf("expected failed build job, got %+v", done)
	}

	// Canceled build job.
	cb, err := s.SubmitBuild(domain.BuildGPUWin)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	_, _ = s.Cancel(cb.JobID)
	close(buildBlock)
	if done := waitJobTerminal(t, s, cb.JobID); done.Status != domain.JobStatusCanceled {
		t.Fatalf("expected canceled build job, got %+v", done)
	}

	// Nil Executor and Builder cleanly fail jobs instead of panicking.
	sNil := scheduler.New(scheduler.Config{})
	t.Cleanup(func() { _ = sNil.Shutdown(context.Background()) })
	nj, err := sNil.SubmitCompute(domain.CreateJobRequestDTO{N: "5", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJobTerminal(t, sNil, nj.JobID); done.Status != domain.JobStatusFailed {
		t.Fatalf("expected failed job with nil executor, got %+v", done)
	}
	nb, err := sNil.SubmitBuild(domain.BuildCPUWin)
	if err != nil {
		t.Fatal(err)
	}
	if done := waitJobTerminal(t, sNil, nb.JobID); done.Status != domain.JobStatusFailed {
		t.Fatalf("expected failed build with nil builder, got %+v", done)
	}
}

func TestSchedulerQueueFullQueuedCancelAndShutdownQueued(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	exec := &fakeExecutor{
		fn: func(ctx context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: "cpu", Status: domain.JobStatusCompleted, ErrorCode: domain.ErrCodeOK}
			case <-ctx.Done():
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: "cpu", Status: domain.JobStatusCanceled, ErrorCode: domain.ErrCodeCanceled}
			}
		},
	}

	hist := &fakeHistory{}
	s := scheduler.New(scheduler.Config{
		Executor:   exec,
		Store:      hist,
		MaxWorkers: 1,
		MaxQueued:  2,
		MaxTracked: 2,
	})

	// Job 1 occupies the single worker.
	j1, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	<-started

	// Job 2 and Job 3 fill the 2-slot FIFO queue and remain queued.
	j2, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "11", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	j3, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "12", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}

	// Job 4 overflows MaxQueued=2 -> ErrQueueFull!
	if _, qErr := s.SubmitCompute(domain.CreateJobRequestDTO{N: "13", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}}); !errors.Is(qErr, scheduler.ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", qErr)
	}

	// Cancel j2 while still strictly queued!
	canceled2, cErr := s.Cancel(j2.JobID)
	if cErr != nil || canceled2.Status != domain.JobStatusCanceled || canceled2.Targets[0].ErrorCode != domain.ErrCodeCanceled {
		t.Fatalf("Cancel queued job failed: %+v err=%v", canceled2, cErr)
	}

	// Shutdown cancels queued j3 AND running j1 cleanly!
	close(release)
	if shErr := s.Shutdown(t.Context()); shErr != nil {
		t.Fatalf("Shutdown failed: %v", shErr)
	}
	got3, _ := s.Get(j3.JobID)
	if got3.Status != domain.JobStatusCanceled {
		t.Errorf("expected queued j3 canceled on shutdown, got %s", got3.Status)
	}
	_ = j1
}

func TestSchedulerShutdownSyncFlushesActiveAndQueuedComputeJobs(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 1)
	exec := &fakeExecutor{
		fn: func(ctx context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			time.Sleep(40 * time.Millisecond)
			return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: "cpu", Status: domain.JobStatusCanceled, ErrorCode: domain.ErrCodeCanceled}
		},
	}

	hist := &fakeHistory{}
	s := scheduler.New(scheduler.Config{
		Executor:   exec,
		Store:      hist,
		MaxWorkers: 1,
		MaxQueued:  4,
	})

	jRun, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	jQueue, err := s.SubmitCompute(domain.CreateJobRequestDTO{N: "200", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}

	shStart := time.Now()
	shCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if shErr := s.Shutdown(shCtx); shErr != nil {
		t.Fatalf("Shutdown failed: %v", shErr)
	}
	if elapsed := time.Since(shStart); elapsed > 500*time.Millisecond {
		t.Errorf("Shutdown took %v, want < 500 ms", elapsed)
	}

	hist.mu.Lock()
	recorded := append([]domain.JobDTO(nil), hist.jobs...)
	hist.mu.Unlock()
	if len(recorded) != 2 {
		t.Fatalf("expected exactly 2 synchronously flushed CANCELED jobs (no duplicates), got %d: %+v", len(recorded), recorded)
	}
	seen := map[string]string{}
	for _, j := range recorded {
		seen[j.JobID] = j.Status
	}
	if seen[jRun.JobID] != domain.JobStatusCanceled || seen[jQueue.JobID] != domain.JobStatusCanceled {
		t.Errorf("expected both running and queued jobs flushed as canceled, got %v", seen)
	}
}

func TestShutdownColabTouchedRaceInvokesOrphanStop(t *testing.T) {
	t.Parallel()

	// Hold engineBuildMu[colab].Lock() via a build job so the concurrent Colab
	// compute job transitions to Running but blocks inside acquireTargetLocks
	// strictly before setting colabTouched = true.
	buildStarted := make(chan struct{})
	releaseBuild := make(chan struct{})
	b := &fakeBuilder{
		fn: func(_ context.Context, _ string, _ func(string, string)) error {
			close(buildStarted)
			<-releaseBuild
			return nil
		},
	}

	execStarted := make(chan struct{})
	exec := &fakeExecutor{
		fn: func(_ context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			select {
			case execStarted <- struct{}{}:
			default:
			}
			return domain.TargetResultDTO{
				TargetID:  spec.TargetID,
				Engine:    domain.EngineForTargetID(spec.TargetID),
				Status:    domain.JobStatusCompleted,
				ErrorCode: domain.ErrCodeOK,
			}
		},
	}

	s := scheduler.New(scheduler.Config{
		Executor: exec,
		Builder:  b,
	})
	defer close(releaseBuild)

	if _, err := s.SubmitBuild(domain.BuildColabWin); err != nil {
		t.Fatalf("SubmitBuild: %v", err)
	}
	<-buildStarted

	colabJob, err := s.SubmitCompute(domain.CreateJobRequestDTO{
		N: "100",
		Targets: []domain.TargetSpecDTO{
			{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true},
		},
	})
	if err != nil {
		t.Fatalf("SubmitCompute: %v", err)
	}

	// Wait until the Colab job is Running (inside runJob/runSingleTarget waiting on build lock).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		j, gErr := s.Get(colabJob.JobID)
		if gErr == nil && j.Status == domain.JobStatusRunning {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(25 * time.Millisecond)

	// Trigger Shutdown with a short context that expires before wg.Wait() finishes.
	shortCtx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	shErr := s.Shutdown(shortCtx)
	if !errors.Is(shErr, context.DeadlineExceeded) {
		t.Fatalf("expected Shutdown to expire with DeadlineExceeded while build held lock, got %v", shErr)
	}

	// Now release the build so the Colab target advances past acquireTargetLocks
	// (setting colabTouched = true) and verify ColabStop(orphans) was invoked.
	if exec.orphanStops.Load() < 1 {
		t.Fatalf("expected Shutdown to invoke ColabStop(orphans) despite colabTouched race, got %d", exec.orphanStops.Load())
	}
}

func TestSchedulerHeavyListRangeLockBuildTimeoutAndPrunePastActive(t *testing.T) {
	t.Parallel()

	// 1. #36 #10: heavyLocalSem serializes heavy -list and -range jobs (> 50M).
	var activeHeavy atomic.Int32
	var maxHeavy atomic.Int32
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	exec := &fakeExecutor{
		fn: func(ctx context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			cur := activeHeavy.Add(1)
			for {
				prev := maxHeavy.Load()
				if cur <= prev || maxHeavy.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer activeHeavy.Add(-1)
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: "cpu", Status: domain.JobStatusCompleted, ErrorCode: domain.ErrCodeOK}
			case <-ctx.Done():
				return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: "cpu", Status: domain.JobStatusCanceled, ErrorCode: domain.ErrCodeCanceled}
			}
		},
	}

	// 2. #36 #15: BuildTimeout terminates runaway build with ERR_TIMEOUT.
	slowBuilder := &fakeBuilder{
		fn: func(ctx context.Context, _ string, _ func(string, string)) error {
			<-ctx.Done()
			return ctx.Err()
		},
	}

	s := scheduler.New(scheduler.Config{
		Executor:     exec,
		Builder:      slowBuilder,
		MaxTracked:   3,
		BuildTimeout: 60 * time.Millisecond,
	})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })

	jList, err := s.SubmitCompute(domain.CreateJobRequestDTO{List: "10, 60M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	jRange, err := s.SubmitCompute(domain.CreateJobRequestDTO{Range: "60M..60000001", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	time.Sleep(35 * time.Millisecond)
	if maxHeavy.Load() != 1 {
		t.Fatalf("heavyLocalSem bypassed in list/range mode: maxHeavy=%d", maxHeavy.Load())
	}

	// #36 #15: build on an idle engine (GPU) hits BuildTimeout -> Failed with ERR_TIMEOUT.
	bld, err := s.SubmitBuild(domain.BuildGPUWin)
	if err != nil {
		t.Fatal(err)
	}
	doneBld := waitJobTerminal(t, s, bld.JobID)
	if doneBld.Status != domain.JobStatusFailed || doneBld.Targets[0].ErrorCode != domain.ErrCodeTimeout {
		t.Fatalf("expected build timeout Failed/ERR_TIMEOUT, got %+v", doneBld)
	}

	// #36 #16: pruneTrackedLocked evicts completed jobs even when order[0] (jList) is still running.
	bld2, err := s.SubmitBuild(domain.BuildGPUWSL)
	if err != nil {
		t.Fatal(err)
	}
	_ = waitJobTerminal(t, s, bld2.JobID)
	bld3, err := s.SubmitBuild(domain.BuildColabWin)
	if err != nil {
		t.Fatal(err)
	}
	_ = waitJobTerminal(t, s, bld3.JobID)
	if tracked := len(s.List("all", 20)); tracked > 3 {
		t.Errorf("pruneTrackedLocked stuck behind active order[0]: tracked=%d > MaxTracked=3", tracked)
	}

	close(release)
	if d := waitJobTerminal(t, s, jList.JobID); d.Status != domain.JobStatusCompleted {
		t.Errorf("jList = %+v", d)
	}
	if d := waitJobTerminal(t, s, jRange.JobID); d.Status != domain.JobStatusCompleted {
		t.Errorf("jRange = %+v", d)
	}
}

func TestSchedulerEngineBuildLockCancelable(t *testing.T) {
	t.Parallel()

	// 1. A compute job waiting on engineBuildMu.RLockCtx behind an active build
	// must cancel promptly when Cancel() is called without waiting for the build.
	buildStarted := make(chan struct{}, 1)
	releaseBuild := make(chan struct{})
	computeRan := atomic.Bool{}

	bld := &fakeBuilder{
		fn: func(ctx context.Context, _ string, _ func(string, string)) error {
			select {
			case buildStarted <- struct{}{}:
			default:
			}
			select {
			case <-releaseBuild:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	exec := &fakeExecutor{
		fn: func(_ context.Context, _ string, _ domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			computeRan.Store(true)
			return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: domain.EngineCPU, Status: domain.JobStatusCompleted, ErrorCode: domain.ErrCodeOK}
		},
	}

	s := scheduler.New(scheduler.Config{Executor: exec, Builder: bld, MaxWorkers: 3})
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })

	bldJob, err := s.SubmitBuild(domain.BuildCPUWin)
	if err != nil {
		t.Fatal(err)
	}
	<-buildStarted

	compJob, err := s.SubmitCompute(domain.CreateJobRequestDTO{
		N:       "10",
		Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Let compute worker enter RLockCtx wait behind the active build.
	time.Sleep(30 * time.Millisecond)

	startCancel := time.Now()
	if _, cErr := s.Cancel(compJob.JobID); cErr != nil {
		t.Fatalf("Cancel compute behind build: %v", cErr)
	}
	doneComp := waitJobTerminal(t, s, compJob.JobID)
	if elapsed := time.Since(startCancel); elapsed > 500*time.Millisecond {
		t.Errorf("compute cancel behind active build took %v (expected prompt unblock)", elapsed)
	}
	if doneComp.Status != domain.JobStatusCanceled || doneComp.Targets[0].ErrorCode != domain.ErrCodeCanceled {
		t.Fatalf("expected canceled compute job, got %+v", doneComp)
	}
	if computeRan.Load() {
		t.Fatal("compute target must not execute after RLockCtx cancellation")
	}

	close(releaseBuild)
	if doneBld := waitJobTerminal(t, s, bldJob.JobID); doneBld.Status != domain.JobStatusCompleted {
		t.Fatalf("expected build to complete cleanly, got %+v", doneBld)
	}

	// 2. A build waiting on engineBuildMu.LockCtx behind an active compute job
	// must cancel promptly on Cancel() and unblock subsequent compute readers.
	compStarted := make(chan struct{}, 1)
	releaseComp := make(chan struct{})
	exec2 := &fakeExecutor{
		fn: func(ctx context.Context, _ string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
			if req.N == "10" {
				select {
				case compStarted <- struct{}{}:
				default:
				}
				select {
				case <-releaseComp:
				case <-ctx.Done():
					return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: domain.EngineCPU, Status: domain.JobStatusCanceled, ErrorCode: domain.ErrCodeCanceled}
				}
			}
			return domain.TargetResultDTO{TargetID: spec.TargetID, Engine: domain.EngineCPU, Status: domain.JobStatusCompleted, ErrorCode: domain.ErrCodeOK}
		},
	}
	buildRan := atomic.Bool{}
	bld2 := &fakeBuilder{
		fn: func(_ context.Context, _ string, _ func(string, string)) error {
			buildRan.Store(true)
			return nil
		},
	}

	s2 := scheduler.New(scheduler.Config{Executor: exec2, Builder: bld2, MaxWorkers: 4})
	t.Cleanup(func() { _ = s2.Shutdown(context.Background()) })

	c1, err := s2.SubmitCompute(domain.CreateJobRequestDTO{N: "10", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	<-compStarted

	wBld, err := s2.SubmitBuild(domain.BuildCPUWin)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)

	// Submit a second reader that is blocked by writer-preference while wBld waits.
	c2, err := s2.SubmitCompute(domain.CreateJobRequestDTO{N: "11", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)

	// Cancel the waiting build -> must finish immediately AND wake c2 even while c1 is still running!
	if _, cErr := s2.Cancel(wBld.JobID); cErr != nil {
		t.Fatalf("Cancel waiting build: %v", cErr)
	}
	doneWBld := waitJobTerminal(t, s2, wBld.JobID)
	if doneWBld.Status != domain.JobStatusCanceled || doneWBld.Targets[0].ErrorCode != domain.ErrCodeCanceled {
		t.Fatalf("expected canceled waiting build, got %+v", doneWBld)
	}
	if buildRan.Load() {
		t.Fatal("waiting build must not execute after LockCtx cancellation")
	}
	if doneC2 := waitJobTerminal(t, s2, c2.JobID); doneC2.Status != domain.JobStatusCompleted {
		t.Fatalf("expected c2 to wake and complete after waiting build canceled, got %+v", doneC2)
	}
	close(releaseComp)
	if doneC1 := waitJobTerminal(t, s2, c1.JobID); doneC1.Status != domain.JobStatusCompleted {
		t.Fatalf("expected c1 to complete, got %+v", doneC1)
	}
}
