package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type activeJob struct {
	record   config.JobRecord
	locks    LockSet
	cancel   context.CancelFunc
	hasCUDA  bool
	hasFlint bool
}

// Scheduler orchestrates job queueing, canonical 5-lock concurrency, the 11-state job machine,
// SSE event emission, persistence, cancellation, and graceful shutdown.
type Scheduler struct {
	store store.Store
	sink  EventSink
	locks *LockManager

	mu           sync.RWMutex
	shuttingDown bool
	jobs         map[string]*activeJob
	recentOrder  []string

	activeAny   atomic.Int32
	activeCUDA  atomic.Int32
	activeFlint atomic.Int32

	wg sync.WaitGroup
}

// New constructs a Scheduler backed by st and emitting SSE events to sink.
func New(st store.Store, sink EventSink, cpuPool int) *Scheduler {
	if sink == nil {
		sink = NoopEventSink{}
	}
	if cpuPool < 1 {
		cpuPool = config.DefaultCPUPool
	}
	return &Scheduler{
		store: st,
		sink:  sink,
		locks: NewLockManager(cpuPool),
		jobs:  make(map[string]*activeJob),
	}
}

// SetCPUPool updates the cpuPool concurrency cap.
func (s *Scheduler) SetCPUPool(n int) {
	s.locks.SetCPUCapacity(n)
}

// Locks returns the current lock occupancy snapshot.
func (s *Scheduler) Locks() LockSnapshot {
	return s.locks.Snapshot()
}

// LockStatus is an alias for Locks().
func (s *Scheduler) LockStatus() LockSnapshot {
	return s.locks.Snapshot()
}

// IsHeavyRAMHeld reports whether heavyRamMu is currently held (satisfies telemetry.ActivityState).
func (s *Scheduler) IsHeavyRAMHeld() bool {
	return s.locks.Snapshot().HeavyRAMHeld
}

// HasActiveCUDAJob reports whether a local CUDA job is currently active.
func (s *Scheduler) HasActiveCUDAJob() bool {
	return s.activeCUDA.Load() > 0
}

// HasActiveFlintJob reports whether a local cpu-flint job is currently active.
func (s *Scheduler) HasActiveFlintJob() bool {
	return s.activeFlint.Load() > 0
}

// HasActiveAnyJob reports whether any job is currently running.
func (s *Scheduler) HasActiveAnyJob() bool {
	return s.activeAny.Load() > 0
}

// GetJob returns a job record from active memory or falls back to the persistent store.
func (s *Scheduler) GetJob(jobID string) (config.JobRecord, bool) {
	s.mu.RLock()
	aj, ok := s.jobs[jobID]
	var rec config.JobRecord
	if ok {
		rec = cloneJobRecord(aj.record)
	}
	s.mu.RUnlock()
	if ok {
		return rec, true
	}
	if s.store != nil {
		persisted, found, err := s.store.GetJob(jobID)
		if err == nil && found {
			return persisted, true
		}
	}
	return config.JobRecord{}, false
}

// ActiveJobs returns all currently tracked active and recent in-memory jobs (newest first).
func (s *Scheduler) ActiveJobs() []config.JobRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]config.JobRecord, 0, len(s.recentOrder))
	for i := len(s.recentOrder) - 1; i >= 0; i-- {
		if aj, ok := s.jobs[s.recentOrder[i]]; ok {
			out = append(out, cloneJobRecord(aj.record))
		}
	}
	return out
}

// Submit queues a generic job acquiring locks in canonical order before invoking runFn.
func (s *Scheduler) Submit(
	job config.JobRecord,
	locks LockSet,
	runFn func(context.Context, *JobHandle) error,
) (string, error) {
	return s.submitInternal(job, locks, false, false, false, runFn)
}

// SubmitGenericJob is an explicit alias for Submit used by calibrate/differentiel/echelle/suites/identities/verify.
func (s *Scheduler) SubmitGenericJob(
	job config.JobRecord,
	locks LockSet,
	runFn func(context.Context, *JobHandle) error,
) (string, error) {
	return s.submitInternal(job, locks, false, false, false, runFn)
}

// SubmitBuild attempts a non-blocking TryLock on buildMu (returning ErrLockBusy if busy)
// and executes the build job while holding exclusive buildMu (RF-BE-03).
func (s *Scheduler) SubmitBuild(
	job config.JobRecord,
	runFn func(context.Context, *JobHandle) error,
) (string, error) {
	s.mu.RLock()
	shuttingDown := s.shuttingDown
	s.mu.RUnlock()
	if shuttingDown {
		return "", ErrShuttingDown
	}
	if err := s.locks.TryAcquireBuild(); err != nil {
		return "", err
	}
	id, err := s.submitInternal(job, LockSet{Build: true}, true, false, false, runFn)
	if err != nil {
		s.locks.Release(LockSet{Build: true})
		return "", err
	}
	return id, nil
}

// SubmitRun submits a single or multi-target duel run job with automatic serial/parallel
// intra-duel execution, parity evaluation, and terminal state aggregation (§4.6A, §4.6B).
func (s *Scheduler) SubmitRun(
	job config.JobRecord,
	req config.RunRequest,
	locks LockSet,
	exec TargetExecutor,
) (string, error) {
	var hasCUDA, hasFlint bool
	for _, t := range req.Targets {
		if t == runner.FibGPUCudaNTT || t == runner.FibGPUCudaCuFFT {
			hasCUDA = true
		}
		if t == runner.FibGPUFlint {
			hasFlint = true
		}
	}

	return s.submitInternal(job, locks, false, hasCUDA, hasFlint, func(ctx context.Context, h *JobHandle) error {
		results := make([]config.TargetExecutionResult, len(req.Targets))
		serial := ShouldRunTargetsSerially(req)

		if serial {
			for i, target := range req.Targets {
				if ctx.Err() != nil {
					results[i] = canceledTargetResult(target, ctx.Err())
					continue
				}
				res := exec(ctx, h.ID, req, target, h.Sink)
				results[i] = res
				h.Sink.Publish(h.ID, "target.completed", res)
			}
		} else {
			capSlots := s.locks.CPUCapacity()
			if capSlots < 1 {
				capSlots = 1
			}
			sem := make(chan struct{}, capSlots)
			var wg sync.WaitGroup
			for i, target := range req.Targets {
				wg.Add(1)
				go func(idx int, tgt runner.TargetID) {
					defer wg.Done()
					select {
					case sem <- struct{}{}:
						defer func() { <-sem }()
					case <-ctx.Done():
						results[idx] = canceledTargetResult(tgt, ctx.Err())
						return
					}
					res := exec(ctx, h.ID, req, tgt, h.Sink)
					results[idx] = res
					h.Sink.Publish(h.ID, "target.completed", res)
				}(i, target)
			}
			wg.Wait()
		}

		h.SetState(config.JobStateVerifying)

		parityMode := "sha256"
		if req.Format == "sci" {
			parityMode = "sci"
		}
		parity := EvaluateParity(results, parityMode)
		if parity != nil && parity.Evaluated {
			h.Sink.Publish(h.ID, "parity.evaluated", map[string]any{
				"job_id":           h.ID,
				"mode":             parity.Mode,
				"unanimous":        parity.Unanimous,
				"value":            parity.Value,
				"divergent_groups": parity.DivergentGroups,
			})
		}

		var totalCU float64
		for _, r := range results {
			totalCU += r.CUDelta
		}
		h.SetResults(results, parity, totalCU)
		return nil
	})
}

func canceledTargetResult(target runner.TargetID, err error) config.TargetExecutionResult {
	status := "canceled"
	code := config.ErrCanceled
	if errors.Is(err, context.DeadlineExceeded) {
		status = "timed_out"
		code = config.ErrTimeout
	}
	return config.TargetExecutionResult{
		TargetID:  target,
		Status:    status,
		ErrorCode: code,
		ExitCode:  130,
	}
}

func (s *Scheduler) submitInternal(
	job config.JobRecord,
	locks LockSet,
	buildPreAcquired bool,
	hasCUDA bool,
	hasFlint bool,
	runFn func(context.Context, *JobHandle) error,
) (string, error) {
	if job.ID == "" {
		job.ID = store.NewUUIDv7()
	}
	if job.CreatedAt == "" {
		job.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if job.Results == nil {
		job.Results = []config.TargetExecutionResult{}
	}
	job.State = config.JobStateQueued

	ctx, cancel := context.WithCancel(context.Background())

	s.mu.Lock()
	if s.shuttingDown {
		s.mu.Unlock()
		cancel()
		return "", ErrShuttingDown
	}
	aj := &activeJob{
		record:   cloneJobRecord(job),
		locks:    locks,
		cancel:   cancel,
		hasCUDA:  hasCUDA,
		hasFlint: hasFlint,
	}
	s.jobs[job.ID] = aj
	s.recentOrder = append(s.recentOrder, job.ID)
	s.trimRecentLocked(256)
	s.wg.Add(1)
	s.mu.Unlock()

	s.persistJob(job)
	s.emitState(job.ID, config.JobStateQueued, nil)

	go s.runJob(ctx, aj, locks, buildPreAcquired, runFn)
	return job.ID, nil
}

func (s *Scheduler) runJob(
	ctx context.Context,
	aj *activeJob,
	locks LockSet,
	buildPreAcquired bool,
	runFn func(context.Context, *JobHandle) error,
) {
	defer s.wg.Done()
	defer aj.cancel()

	jobID := aj.record.ID

	// Transition: queued -> preflight.
	if ctx.Err() != nil {
		if buildPreAcquired {
			s.locks.Release(locks)
		}
		s.finishJob(aj, config.JobStateCanceled)
		return
	}
	s.setJobState(aj, config.JobStatePreflight, nil)

	// Transition: preflight -> waiting_lock.
	if ctx.Err() != nil {
		if buildPreAcquired {
			s.locks.Release(locks)
		}
		s.finishJob(aj, config.JobStateCanceled)
		return
	}
	s.setJobState(aj, config.JobStateWaitingLock, nil)

	if !buildPreAcquired {
		if err := s.locks.Acquire(ctx, locks); err != nil {
			state := config.JobStateCanceled
			if errors.Is(err, context.DeadlineExceeded) {
				state = config.JobStateTimedOut
			}
			s.finishJob(aj, state)
			return
		}
	}
	defer s.locks.Release(locks)

	// Track active execution telemetry flags.
	s.activeAny.Add(1)
	defer s.activeAny.Add(-1)
	if aj.hasCUDA {
		s.activeCUDA.Add(1)
		defer s.activeCUDA.Add(-1)
	}
	if aj.hasFlint {
		s.activeFlint.Add(1)
		defer s.activeFlint.Add(-1)
	}

	s.mu.Lock()
	aj.record.StartedAt = time.Now().UTC().Format(time.RFC3339)
	s.mu.Unlock()

	heldNames := locks.HeldNames()
	s.setJobState(aj, config.JobStateRunning, heldNames)

	handle := &JobHandle{
		ID:   jobID,
		Sink: s.sink,
		SetState: func(state string) {
			s.setJobState(aj, state, heldNames)
		},
		SetResults: func(results []config.TargetExecutionResult, parity *config.ParityResult, totalCU float64) {
			s.mu.Lock()
			aj.record.Results = append([]config.TargetExecutionResult(nil), results...)
			if parity != nil {
				pCopy := *parity
				aj.record.Parity = &pCopy
			}
			aj.record.TotalCUDelta = totalCU
			s.mu.Unlock()
		},
	}

	runErr := runFn(ctx, handle)

	s.mu.RLock()
	results := append([]config.TargetExecutionResult(nil), aj.record.Results...)
	var parity *config.ParityResult
	if aj.record.Parity != nil {
		pCopy := *aj.record.Parity
		parity = &pCopy
	}
	s.mu.RUnlock()

	jobCanceled := errors.Is(ctx.Err(), context.Canceled) || errors.Is(runErr, context.Canceled)
	jobTimedOut := errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(runErr, context.DeadlineExceeded)

	var terminal string
	if len(results) > 0 || parity != nil {
		terminal = AggregateTerminalState(results, parity, jobCanceled, jobTimedOut)
		if runErr != nil && terminal == config.JobStateSucceeded {
			terminal = config.JobStateFailed
		}
	} else {
		switch {
		case jobCanceled:
			terminal = config.JobStateCanceled
		case jobTimedOut:
			terminal = config.JobStateTimedOut
		case runErr != nil:
			terminal = config.JobStateFailed
		default:
			terminal = config.JobStateSucceeded
		}
	}

	s.finishJob(aj, terminal)
}

// Cancel requests cancellation of an active job (from queued, preflight, waiting_lock, running, or verifying).
func (s *Scheduler) Cancel(jobID string) error {
	s.mu.Lock()
	aj, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		return ErrJobNotFound
	}
	if config.IsTerminalJobState(aj.record.State) {
		s.mu.Unlock()
		return ErrJobAlreadyTerminal
	}
	if aj.record.State == config.JobStateRunning || aj.record.State == config.JobStateVerifying {
		aj.record.State = config.JobStateCanceling
		s.mu.Unlock()
		s.emitState(jobID, config.JobStateCanceling, aj.locks.HeldNames())
	} else {
		s.mu.Unlock()
	}
	aj.cancel()
	return nil
}

// Shutdown rejects new submissions (ErrShuttingDown -> 503), cancels all active jobs,
// and waits for them to persist terminal state before ctx expires (Q25).
func (s *Scheduler) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	s.shuttingDown = true
	var cancels []context.CancelFunc
	for _, aj := range s.jobs {
		if !config.IsTerminalJobState(aj.record.State) {
			cancels = append(cancels, aj.cancel)
		}
	}
	s.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Scheduler) setJobState(aj *activeJob, state string, locksHeld []string) {
	s.mu.Lock()
	aj.record.State = state
	jobID := aj.record.ID
	s.mu.Unlock()
	s.emitState(jobID, state, locksHeld)
}

func (s *Scheduler) finishJob(aj *activeJob, terminalState string) {
	now := time.Now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	aj.record.State = terminalState
	aj.record.FinishedAt = now
	rec := cloneJobRecord(aj.record)
	s.mu.Unlock()

	s.persistJob(rec)
	s.emitState(rec.ID, terminalState, nil)
	s.sink.Publish(rec.ID, "job.completed", map[string]any{
		"job_id":         rec.ID,
		"state":          rec.State,
		"finished_at":    rec.FinishedAt,
		"total_cu_delta": rec.TotalCUDelta,
	})
}

func (s *Scheduler) emitState(jobID, state string, locksHeld []string) {
	if locksHeld == nil {
		locksHeld = []string{}
	}
	s.sink.Publish(jobID, "job.state", map[string]any{
		"job_id":         jobID,
		"state":          state,
		"locks_held":     locksHeld,
		"queue_position": 0,
	})
}

func (s *Scheduler) persistJob(rec config.JobRecord) {
	if s.store != nil {
		_ = s.store.SaveJob(rec)
	}
}

func (s *Scheduler) trimRecentLocked(maxKeep int) {
	for len(s.recentOrder) > maxKeep {
		oldest := s.recentOrder[0]
		if aj, ok := s.jobs[oldest]; ok && !config.IsTerminalJobState(aj.record.State) {
			break
		}
		delete(s.jobs, oldest)
		s.recentOrder = s.recentOrder[1:]
	}
}

func cloneJobRecord(r config.JobRecord) config.JobRecord {
	cp := r
	if r.Results != nil {
		cp.Results = append([]config.TargetExecutionResult(nil), r.Results...)
	}
	if r.Parity != nil {
		p := *r.Parity
		if r.Parity.DivergentGroups != nil {
			p.DivergentGroups = append([]config.DivergentGroup(nil), r.Parity.DivergentGroups...)
		}
		cp.Parity = &p
	}
	return cp
}
