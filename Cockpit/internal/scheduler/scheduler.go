// Package scheduler orchestrates FIFO job queueing, hardware/Colab concurrency
// locks (gpuLocalSem, heavyLocalSem, colabSem, engineBuildMu per-engine RWMutex),
// cooperative cancellation, and compute history persistence.
package scheduler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

const (
	// MaxQueued bounds the pending FIFO job queue size (EF-CKP-05).
	MaxQueued = 32
	// MaxTrackedJobs bounds in-memory job history retained for GET /api/v1/jobs.
	MaxTrackedJobs = 200
	// DefaultMaxWorkers bounds concurrent active job workers pulling from FIFO.
	DefaultMaxWorkers = 4
	// DefaultBuildTimeout caps local engine build jobs to prevent runaway compilers.
	DefaultBuildTimeout = 15 * time.Minute
)

// Sentinel errors returned by Scheduler.
var (
	ErrQueueFull        = errors.New("scheduler: job queue is full")
	ErrJobNotFound      = errors.New("scheduler: job not found")
	ErrJobNotCancelable = errors.New("scheduler: job is already finished")
	ErrShuttingDown     = errors.New("scheduler: shutting down")
)

// Executor runs compute targets and Colab kill switches (implemented by *adapters.Runner).
type Executor interface {
	ExecuteTarget(ctx context.Context, jobID string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, cb adapters.ExecutionCallbacks) domain.TargetResultDTO
	ColabStop(ctx context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO
}

// Builder executes allowlisted local engine builds (implemented by *discovery.Service).
type Builder interface {
	Build(ctx context.Context, target string, onLog func(stream, line string)) error
}

// HistoryRecorder persists finished compute jobs (implemented by *store.HistoryStore).
type HistoryRecorder interface {
	Record(job domain.JobDTO) error
}

// EventPublisher broadcasts live job, progress, and log events to SSE subscribers.
type EventPublisher interface {
	PublishJob(job domain.JobDTO)
	PublishProgress(p domain.TargetProgressDTO)
	PublishLog(l domain.TargetLogDTO)
}

var (
	_ Executor        = (*adapters.Runner)(nil)
	_ HistoryRecorder = (*store.HistoryStore)(nil)
)

// Config wires dependencies into Scheduler.
type Config struct {
	Executor     Executor
	Builder      Builder
	Artifacts    *artifacts.Manager
	Store        HistoryRecorder
	Events       EventPublisher
	MaxQueued    int
	MaxTracked   int
	MaxWorkers   int
	BuildTimeout time.Duration
}

type managedJob struct {
	dto                 domain.JobDTO
	computeReq          *domain.CreateJobRequestDTO
	buildTarget         string
	cancelFn            context.CancelFunc
	colabSession        string
	startedAt           time.Time
	persistedOnShutdown bool
}

// ctxRWMutex is a writer-preference reader/writer lock supporting context
// cancellation on both RLockCtx and LockCtx so waiting compute jobs cancel
// promptly behind long-running engine builds.
type ctxRWMutex struct {
	mu             sync.Mutex
	readers        int
	writerActive   bool
	writersWaiting int
	notify         chan struct{}
}

func newCtxRWMutex() *ctxRWMutex {
	return &ctxRWMutex{notify: make(chan struct{})}
}

func (rw *ctxRWMutex) broadcastLocked() {
	close(rw.notify)
	rw.notify = make(chan struct{})
}

func (rw *ctxRWMutex) RLockCtx(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		rw.mu.Lock()
		if !rw.writerActive && rw.writersWaiting == 0 {
			rw.readers++
			rw.mu.Unlock()
			return nil
		}
		ch := rw.notify
		rw.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (rw *ctxRWMutex) RUnlock() {
	rw.mu.Lock()
	rw.readers--
	if rw.readers == 0 {
		rw.broadcastLocked()
	}
	rw.mu.Unlock()
}

func (rw *ctxRWMutex) LockCtx(ctx context.Context) error {
	rw.mu.Lock()
	if err := ctx.Err(); err != nil {
		rw.mu.Unlock()
		return err
	}
	rw.writersWaiting++
	for rw.writerActive || rw.readers > 0 {
		ch := rw.notify
		rw.mu.Unlock()
		select {
		case <-ch:
			rw.mu.Lock()
		case <-ctx.Done():
			rw.mu.Lock()
			rw.writersWaiting--
			if rw.writersWaiting == 0 && !rw.writerActive {
				rw.broadcastLocked()
			}
			rw.mu.Unlock()
			return ctx.Err()
		}
	}
	rw.writersWaiting--
	rw.writerActive = true
	rw.mu.Unlock()
	return nil
}

func (rw *ctxRWMutex) Unlock() {
	rw.mu.Lock()
	rw.writerActive = false
	rw.broadcastLocked()
	rw.mu.Unlock()
}

// Scheduler coordinates queued and active compute/build jobs with strict
// resource locking to protect local GPU VRAM, host RAM, Windows binary locks,
// and single-GPU Colab quotas.
type Scheduler struct {
	cfg           Config
	mu            sync.Mutex
	jobs          map[string]*managedJob
	order         []string
	queue         chan string
	closed        bool
	colabTouched  bool
	wg            sync.WaitGroup
	gpuLocalSem   chan struct{}
	heavyLocalSem chan struct{}
	colabSem      chan struct{}
	engineBuildMu map[string]*ctxRWMutex
	nowFn         func() time.Time
}

// New constructs and starts a Scheduler with its background FIFO dispatcher.
func New(cfg Config) *Scheduler {
	if cfg.MaxQueued <= 0 {
		cfg.MaxQueued = MaxQueued
	}
	if cfg.MaxTracked <= 0 {
		cfg.MaxTracked = MaxTrackedJobs
	}
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = DefaultMaxWorkers
	}
	if cfg.BuildTimeout <= 0 {
		cfg.BuildTimeout = DefaultBuildTimeout
	}
	s := &Scheduler{
		cfg:           cfg,
		jobs:          make(map[string]*managedJob),
		order:         make([]string, 0, 64),
		queue:         make(chan string, cfg.MaxQueued),
		gpuLocalSem:   make(chan struct{}, 1),
		heavyLocalSem: make(chan struct{}, 1),
		colabSem:      make(chan struct{}, 1),
		engineBuildMu: map[string]*ctxRWMutex{
			domain.EngineCPU:   newCtxRWMutex(),
			domain.EngineGPU:   newCtxRWMutex(),
			domain.EngineColab: newCtxRWMutex(),
		},
		nowFn: time.Now,
	}
	for range cfg.MaxWorkers {
		s.wg.Add(1)
		go s.dispatchLoop()
	}
	return s
}

// SubmitCompute validates and enqueues a new compute job (job_kind: "compute").
func (s *Scheduler) SubmitCompute(req domain.CreateJobRequestDTO) (domain.JobDTO, error) {
	if err := domain.ValidateCreateJobRequest(&req); err != nil {
		return domain.JobDTO{}, err
	}
	var parsedN uint64
	if strings.TrimSpace(req.N) != "" {
		parsedN, _ = domain.ParseIndex(req.N)
	}

	now := s.nowFn().UTC()
	jobID := newJobID("job", now)
	targets := make([]domain.TargetResultDTO, len(req.Targets))
	for i := range req.Targets {
		targets[i] = domain.TargetResultDTO{
			TargetID:  req.Targets[i].TargetID,
			Engine:    domain.EngineForTargetID(req.Targets[i].TargetID),
			Sequence:  req.Sequence,
			Status:    domain.JobStatusQueued,
			ErrorCode: domain.ErrCodeOK,
			Logs:      []string{},
		}
	}

	dto := domain.JobDTO{
		JobID:       jobID,
		JobKind:     domain.JobKindCompute,
		Sequence:    req.Sequence,
		N:           parsedN,
		List:        req.List,
		Range:       req.Range,
		Status:      domain.JobStatusQueued,
		CreatedAt:   now.Format(time.RFC3339),
		ExportFIBC:  req.ExportFIBC,
		MerkleChunk: req.MerkleChunk,
		Targets:     targets,
	}
	reqCopy := req
	reqCopy.Targets = slices.Clone(req.Targets)
	return s.enqueue(&managedJob{dto: dto, computeReq: &reqCopy})
}

// SubmitBuild validates and enqueues an allowlisted local engine build (job_kind: "build").
func (s *Scheduler) SubmitBuild(target string) (domain.JobDTO, error) {
	if !domain.IsValidBuildTarget(target) {
		return domain.JobDTO{}, fmt.Errorf("unknown build target %q", target)
	}
	now := s.nowFn().UTC()
	jobID := newJobID("bld", now)
	dto := domain.JobDTO{
		JobID:       jobID,
		JobKind:     domain.JobKindBuild,
		Status:      domain.JobStatusQueued,
		CreatedAt:   now.Format(time.RFC3339),
		MerkleChunk: domain.DefaultMerkleChunk,
		Targets: []domain.TargetResultDTO{
			{
				TargetID:  "build:" + target,
				Engine:    domain.EngineForBuildTarget(target),
				Status:    domain.JobStatusQueued,
				ErrorCode: domain.ErrCodeOK,
				Logs:      []string{},
			},
		},
	}
	return s.enqueue(&managedJob{dto: dto, buildTarget: target})
}

func (s *Scheduler) enqueue(mj *managedJob) (domain.JobDTO, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return domain.JobDTO{}, ErrShuttingDown
	}
	prefix := "job"
	if mj.dto.JobKind == domain.JobKindBuild {
		prefix = "bld"
	}
	for {
		if _, exists := s.jobs[mj.dto.JobID]; !exists {
			break
		}
		mj.dto.JobID = newJobID(prefix, s.nowFn().UTC())
	}
	select {
	case s.queue <- mj.dto.JobID:
	default:
		s.mu.Unlock()
		return domain.JobDTO{}, ErrQueueFull
	}
	s.jobs[mj.dto.JobID] = mj
	s.order = append(s.order, mj.dto.JobID)
	s.pruneTrackedLocked()
	snap := cloneJobDTO(mj.dto)
	s.mu.Unlock()

	s.publishJob(snap)
	return snap, nil
}

// List returns recent jobs newest-first, optionally filtered by kind ("compute"|"build"|"all").
func (s *Scheduler) List(kind string, limit int) []domain.JobDTO {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.JobDTO, 0, min(limit, len(s.order)))
	for i := len(s.order) - 1; i >= 0 && len(out) < limit; i-- {
		mj, ok := s.jobs[s.order[i]]
		if !ok {
			continue
		}
		if kind != "" && kind != "all" && mj.dto.JobKind != kind {
			continue
		}
		out = append(out, cloneJobDTO(mj.dto))
	}
	return out
}

// Get returns a snapshot of a single tracked job by ID.
func (s *Scheduler) Get(jobID string) (domain.JobDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mj, ok := s.jobs[jobID]
	if !ok {
		return domain.JobDTO{}, ErrJobNotFound
	}
	return cloneJobDTO(mj.dto), nil
}

// Cancel cancels a queued or running job.
func (s *Scheduler) Cancel(jobID string) (domain.JobDTO, error) {
	s.mu.Lock()
	mj, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		return domain.JobDTO{}, ErrJobNotFound
	}
	switch mj.dto.Status {
	case domain.JobStatusQueued:
		now := s.nowFn().UTC()
		mj.dto.Status = domain.JobStatusCanceled
		mj.dto.FinishedAt = now.Format(time.RFC3339)
		mj.dto.Error = "canceled while queued"
		for i := range mj.dto.Targets {
			mj.dto.Targets[i].Status = domain.JobStatusCanceled
			mj.dto.Targets[i].ErrorCode = domain.ErrCodeCanceled
		}
		snap := cloneJobDTO(mj.dto)
		s.mu.Unlock()
		s.recordAndPublish(snap)
		return snap, nil
	case domain.JobStatusRunning:
		cancel := mj.cancelFn
		snap := cloneJobDTO(mj.dto)
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return snap, nil
	default:
		s.mu.Unlock()
		return domain.JobDTO{}, ErrJobNotCancelable
	}
}

// Shutdown rejects new submissions, cancels all queued and active jobs,
// synchronously flushes CANCELED states for active/queued compute jobs to
// history/jobs.jsonl (< 500 ms for Windows CTRL_CLOSE_EVENT), waits for worker
// termination within ctx, and triggers the Colab orphan stop safety net.
func (s *Scheduler) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cancels, flushSnaps := s.collectShutdownWorkLocked()
	close(s.queue)
	hadColab := s.colabTouched || s.hasActiveColabTargetLocked()
	s.mu.Unlock()

	for _, c := range cancels {
		c()
	}
	if s.cfg.Store != nil {
		for i := range flushSnaps {
			_ = s.cfg.Store.Record(flushSnaps[i])
		}
	}

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	var waitErr error
	select {
	case <-done:
	case <-ctx.Done():
		waitErr = ctx.Err()
	}

	s.mu.Lock()
	hadColab = hadColab || s.colabTouched
	s.mu.Unlock()

	if hadColab && s.cfg.Executor != nil {
		stopCtx, cancel := shutdownColabStopContext(ctx)
		_ = s.cfg.Executor.ColabStop(stopCtx, domain.ColabStopRequestDTO{Scope: "orphans"})
		cancel()
	}
	return waitErr
}

func (s *Scheduler) hasActiveColabTargetLocked() bool {
	for _, mj := range s.jobs {
		if mj.dto.Status != domain.JobStatusRunning {
			continue
		}
		for i := range mj.dto.Targets {
			if domain.IsColabTarget(mj.dto.Targets[i].TargetID) {
				return true
			}
		}
	}
	return false
}

func (s *Scheduler) collectShutdownWorkLocked() (cancels []context.CancelFunc, flushSnaps []domain.JobDTO) {
	now := s.nowFn().UTC()
	nowStr := now.Format(time.RFC3339)
	for _, mj := range s.jobs {
		switch mj.dto.Status {
		case domain.JobStatusQueued:
			markJobCanceledLocked(mj, now, nowStr, "canceled during server shutdown")
			if mj.dto.JobKind == domain.JobKindCompute {
				mj.persistedOnShutdown = true
				flushSnaps = append(flushSnaps, cloneJobDTO(mj.dto))
			}
		case domain.JobStatusRunning:
			if mj.cancelFn != nil {
				cancels = append(cancels, mj.cancelFn)
			}
			if mj.dto.JobKind == domain.JobKindCompute {
				mj.persistedOnShutdown = true
				flushSnaps = append(flushSnaps, buildShutdownCanceledSnap(mj, now, nowStr))
			}
		}
	}
	return cancels, flushSnaps
}

func buildShutdownCanceledSnap(mj *managedJob, now time.Time, nowStr string) domain.JobDTO {
	canceledSnap := cloneJobDTO(mj.dto)
	canceledSnap.Status = domain.JobStatusCanceled
	canceledSnap.FinishedAt = nowStr
	canceledSnap.ElapsedMS = durationMS(mj.startedAt, now)
	canceledSnap.Error = "canceled during server shutdown"
	for i := range canceledSnap.Targets {
		if canceledSnap.Targets[i].Status == domain.JobStatusQueued || canceledSnap.Targets[i].Status == domain.JobStatusRunning {
			canceledSnap.Targets[i].Status = domain.JobStatusCanceled
			canceledSnap.Targets[i].ErrorCode = domain.ErrCodeCanceled
		}
	}
	return canceledSnap
}

func markJobCanceledLocked(mj *managedJob, now time.Time, nowStr, reason string) {
	mj.dto.Status = domain.JobStatusCanceled
	mj.dto.FinishedAt = nowStr
	mj.dto.ElapsedMS = durationMS(mj.startedAt, now)
	mj.dto.Error = reason
	for i := range mj.dto.Targets {
		if mj.dto.Targets[i].Status == domain.JobStatusQueued || mj.dto.Targets[i].Status == domain.JobStatusRunning {
			mj.dto.Targets[i].Status = domain.JobStatusCanceled
			mj.dto.Targets[i].ErrorCode = domain.ErrCodeCanceled
		}
	}
}

func shutdownColabStopContext(parent context.Context) (context.Context, context.CancelFunc) {
	if deadline, ok := parent.Deadline(); ok {
		rem := time.Until(deadline)
		if rem > 0 {
			return context.WithTimeout(context.Background(), min(rem, adapters.ColabGracePeriod))
		}
		return context.WithTimeout(context.Background(), 500*time.Millisecond)
	}
	return context.WithTimeout(context.Background(), adapters.ColabGracePeriod)
}

func (s *Scheduler) dispatchLoop() {
	defer s.wg.Done()
	for jobID := range s.queue {
		s.mu.Lock()
		mj, ok := s.jobs[jobID]
		if !ok || mj.dto.Status != domain.JobStatusQueued {
			s.mu.Unlock()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		now := s.nowFn().UTC()
		mj.dto.Status = domain.JobStatusRunning
		mj.dto.StartedAt = now.Format(time.RFC3339)
		mj.startedAt = now
		mj.cancelFn = cancel
		snap := cloneJobDTO(mj.dto)
		s.mu.Unlock()

		s.publishJob(snap)
		s.runJob(ctx, jobID)
		cancel()
	}
}

func (s *Scheduler) runJob(ctx context.Context, jobID string) {
	s.mu.Lock()
	mj, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		return
	}
	isBuild := mj.dto.JobKind == domain.JobKindBuild
	buildTarget := mj.buildTarget
	var computeReq domain.CreateJobRequestDTO
	if mj.computeReq != nil {
		computeReq = *mj.computeReq
	}
	s.mu.Unlock()

	if isBuild {
		s.runBuildJob(ctx, jobID, buildTarget)
		return
	}
	s.runComputeJob(ctx, jobID, computeReq)
}

func (s *Scheduler) runBuildJob(ctx context.Context, jobID, target string) {
	engine := domain.EngineForBuildTarget(target)
	rw := s.engineBuildMu[engine]
	if err := rw.LockCtx(ctx); err != nil {
		s.cancelBuildOnLockErr(jobID)
		return
	}
	defer rw.Unlock()

	buildCtx, cancelBuild := context.WithTimeout(ctx, s.cfg.BuildTimeout)
	defer cancelBuild()

	var err error
	if s.cfg.Builder == nil {
		err = errors.New("builder not configured")
	} else {
		err = s.cfg.Builder.Build(buildCtx, target, func(stream, line string) {
			s.appendTargetLog(jobID, 0, "build:"+target, stream, line)
		})
	}

	s.mu.Lock()
	mj := s.jobs[jobID]
	now := s.nowFn().UTC()
	mj.dto.FinishedAt = now.Format(time.RFC3339)
	mj.dto.ElapsedMS = durationMS(mj.startedAt, now)
	mj.dto.Targets[0].ElapsedMS = mj.dto.ElapsedMS
	if err != nil {
		switch {
		case ctx.Err() != nil:
			mj.dto.Status = domain.JobStatusCanceled
			mj.dto.Targets[0].Status = domain.JobStatusCanceled
			mj.dto.Targets[0].ErrorCode = domain.ErrCodeCanceled
		case errors.Is(buildCtx.Err(), context.DeadlineExceeded):
			mj.dto.Status = domain.JobStatusFailed
			mj.dto.Targets[0].Status = domain.JobStatusFailed
			mj.dto.Targets[0].ErrorCode = domain.ErrCodeTimeout
		default:
			mj.dto.Status = domain.JobStatusFailed
			mj.dto.Targets[0].Status = domain.JobStatusFailed
			mj.dto.Targets[0].ErrorCode = domain.ErrCodeRuntimeIO
		}
		mj.dto.Error = err.Error()
		mj.dto.Targets[0].ErrorMessage = err.Error()
	} else {
		mj.dto.Status = domain.JobStatusCompleted
		mj.dto.Targets[0].Status = domain.JobStatusCompleted
		mj.dto.Targets[0].ErrorCode = domain.ErrCodeOK
	}
	mj.cancelFn = nil
	snap := cloneJobDTO(mj.dto)
	s.mu.Unlock()

	// Build jobs are NOT persisted to history/jobs.jsonl (EF-CKP-10).
	s.publishJob(snap)
}

func (s *Scheduler) cancelBuildOnLockErr(jobID string) {
	s.mu.Lock()
	mj, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		return
	}
	now := s.nowFn().UTC()
	mj.dto.FinishedAt = now.Format(time.RFC3339)
	mj.dto.ElapsedMS = durationMS(mj.startedAt, now)
	mj.dto.Status = domain.JobStatusCanceled
	mj.dto.Error = "canceled while waiting for engine build lock"
	mj.dto.Targets[0].Status = domain.JobStatusCanceled
	mj.dto.Targets[0].ErrorCode = domain.ErrCodeCanceled
	mj.dto.Targets[0].ErrorMessage = mj.dto.Error
	mj.cancelFn = nil
	snap := cloneJobDTO(mj.dto)
	s.mu.Unlock()
	s.publishJob(snap)
}

func (s *Scheduler) runComputeJob(ctx context.Context, jobID string, req domain.CreateJobRequestDTO) {
	maxN := maxRequestIndex(req)

	var targetWG sync.WaitGroup
	for idx := range req.Targets {
		sp := req.Targets[idx]
		targetWG.Add(1)
		go func(i int, spec domain.TargetSpecDTO) {
			defer targetWG.Done()
			s.runSingleTarget(ctx, jobID, i, req, spec, maxN)
		}(idx, sp)
	}
	targetWG.Wait()

	if s.cfg.Artifacts != nil {
		// Defensive D-08 check: ensure native spill dir is purged on job exit.
		_ = s.cfg.Artifacts.PurgeSpillDir(jobID)
	}

	s.mu.Lock()
	mj := s.jobs[jobID]
	now := s.nowFn().UTC()
	mj.dto.FinishedAt = now.Format(time.RFC3339)
	mj.dto.ElapsedMS = durationMS(mj.startedAt, now)
	mj.dto.Status, mj.dto.Error = aggregateTargetStatuses(mj.dto.Targets, ctx.Err())
	mj.cancelFn = nil
	alreadyPersisted := mj.persistedOnShutdown
	snap := cloneJobDTO(mj.dto)
	s.mu.Unlock()

	if alreadyPersisted {
		s.publishJob(snap)
		return
	}
	s.recordAndPublish(snap)
}

func (s *Scheduler) runSingleTarget(
	ctx context.Context,
	jobID string,
	idx int,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	parsedN uint64,
) {
	unlock, lockErr := s.acquireTargetLocks(ctx, spec.TargetID, parsedN)
	if lockErr != nil {
		s.mu.Lock()
		if mj, ok := s.jobs[jobID]; ok && idx < len(mj.dto.Targets) {
			mj.dto.Targets[idx].Status = domain.JobStatusCanceled
			mj.dto.Targets[idx].ErrorCode = domain.ErrCodeCanceled
			mj.dto.Targets[idx].ErrorMessage = "canceled while waiting for resource lock"
			snap := cloneJobDTO(mj.dto)
			s.mu.Unlock()
			s.publishJob(snap)
			return
		}
		s.mu.Unlock()
		return
	}
	defer unlock()

	if domain.IsColabTarget(spec.TargetID) {
		s.mu.Lock()
		s.colabTouched = true
		s.mu.Unlock()
	}

	s.updateTargetRunning(jobID, idx)

	var res domain.TargetResultDTO
	if s.cfg.Executor == nil {
		res = domain.TargetResultDTO{
			TargetID:     spec.TargetID,
			Engine:       domain.EngineForTargetID(spec.TargetID),
			Status:       domain.JobStatusFailed,
			ErrorCode:    domain.ErrCodeRuntimeIO,
			ErrorMessage: "executor not configured",
			Logs:         []string{},
		}
	} else {
		res = s.cfg.Executor.ExecuteTarget(ctx, jobID, req, spec, adapters.ExecutionCallbacks{
			OnLog: func(stream, line string) {
				s.appendTargetLog(jobID, idx, spec.TargetID, stream, line)
			},
			OnProgress: func(p domain.TargetProgressDTO) {
				if s.cfg.Events != nil {
					s.cfg.Events.PublishProgress(p)
				}
			},
			OnColabSession: func(sess string) {
				s.mu.Lock()
				if mj, ok := s.jobs[jobID]; ok {
					mj.colabSession = sess
				}
				s.mu.Unlock()
			},
		})
	}

	s.mu.Lock()
	if mj, ok := s.jobs[jobID]; ok && idx < len(mj.dto.Targets) {
		if len(res.Logs) == 0 && len(mj.dto.Targets[idx].Logs) > 0 {
			res.Logs = mj.dto.Targets[idx].Logs
		}
		mj.dto.Targets[idx] = res
		snap := cloneJobDTO(mj.dto)
		s.mu.Unlock()
		s.publishJob(snap)
		return
	}
	s.mu.Unlock()
}

func acquireSemCtx(ctx context.Context, sem chan struct{}, unlocks *[]func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case sem <- struct{}{}:
		*unlocks = append(*unlocks, func() { <-sem })
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func isHeavyLocalTarget(targetID string, n uint64) bool {
	return n > domain.R1AutoMaxIndex &&
		(targetID == domain.TargetCPUFibCalc || targetID == domain.TargetGPUCPU || targetID == domain.TargetGPUCUDA)
}

// acquireTargetLocks enforces deterministic context-cancelable lock ordering:
// engineBuildMu.RLockCtx -> heavyLocalSem -> gpuLocalSem -> colabSem.
func (s *Scheduler) acquireTargetLocks(ctx context.Context, targetID string, n uint64) (func(), error) {
	var unlocks []func()
	releaseAll := func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	acquireSem := func(sem chan struct{}) error {
		return acquireSemCtx(ctx, sem, &unlocks)
	}

	if rw, ok := s.engineBuildMu[domain.EngineForTargetID(targetID)]; ok {
		if err := rw.RLockCtx(ctx); err != nil {
			return nil, err
		}
		unlocks = append(unlocks, rw.RUnlock)
	}
	if isHeavyLocalTarget(targetID, n) {
		if err := acquireSem(s.heavyLocalSem); err != nil {
			releaseAll()
			return nil, err
		}
	}
	if targetID == domain.TargetGPUCUDA {
		if err := acquireSem(s.gpuLocalSem); err != nil {
			releaseAll()
			return nil, err
		}
	}
	if domain.IsColabTarget(targetID) {
		if err := acquireSem(s.colabSem); err != nil {
			releaseAll()
			return nil, err
		}
	}
	// Close the Go select non-determinism window if ctx was canceled concurrently
	// with the final lock acquisition.
	if err := ctx.Err(); err != nil {
		releaseAll()
		return nil, err
	}
	return releaseAll, nil
}

func (s *Scheduler) updateTargetRunning(jobID string, idx int) {
	s.mu.Lock()
	mj, ok := s.jobs[jobID]
	if !ok || idx >= len(mj.dto.Targets) {
		s.mu.Unlock()
		return
	}
	mj.dto.Targets[idx].Status = domain.JobStatusRunning
	snap := cloneJobDTO(mj.dto)
	s.mu.Unlock()
	s.publishJob(snap)
}

func (s *Scheduler) appendTargetLog(jobID string, idx int, targetID, stream, line string) {
	s.mu.Lock()
	if mj, ok := s.jobs[jobID]; ok && idx < len(mj.dto.Targets) {
		if len(mj.dto.Targets[idx].Logs) < 512 {
			mj.dto.Targets[idx].Logs = append(mj.dto.Targets[idx].Logs, line)
		}
	}
	s.mu.Unlock()
	if s.cfg.Events != nil {
		s.cfg.Events.PublishLog(domain.TargetLogDTO{
			JobID:    jobID,
			TargetID: targetID,
			Stream:   stream,
			Line:     line,
		})
	}
}

func (s *Scheduler) recordAndPublish(snap domain.JobDTO) {
	if s.cfg.Store != nil && snap.JobKind == domain.JobKindCompute {
		_ = s.cfg.Store.Record(snap)
	}
	s.publishJob(snap)
}

func (s *Scheduler) publishJob(snap domain.JobDTO) {
	if s.cfg.Events != nil {
		s.cfg.Events.PublishJob(snap)
	}
}

func (s *Scheduler) pruneTrackedLocked() {
	for len(s.order) > s.cfg.MaxTracked {
		evicted := false
		for i, id := range s.order {
			mj, ok := s.jobs[id]
			if ok && (mj.dto.Status == domain.JobStatusQueued || mj.dto.Status == domain.JobStatusRunning) {
				continue
			}
			delete(s.jobs, id)
			s.order = slices.Delete(s.order, i, i+1)
			evicted = true
			break
		}
		if !evicted {
			break
		}
	}
}

func maxRequestIndex(req domain.CreateJobRequestDTO) uint64 {
	if raw := strings.TrimSpace(req.N); raw != "" {
		if n, err := domain.ParseIndex(raw); err == nil {
			return n
		}
	}
	if raw := strings.TrimSpace(req.List); raw != "" {
		if nums, err := domain.ParseList(raw); err == nil && len(nums) > 0 {
			return slices.Max(nums)
		}
	}
	if raw := strings.TrimSpace(req.Range); raw != "" {
		if _, end, err := domain.ParseRange(raw); err == nil {
			return end
		}
	}
	return 0
}

func aggregateTargetStatuses(targets []domain.TargetResultDTO, ctxErr error) (status, errMsg string) {
	if ctxErr != nil {
		return domain.JobStatusCanceled, "job canceled"
	}
	var failedMsgs []string
	allCanceled := len(targets) > 0
	for i := range targets {
		if targets[i].Status != domain.JobStatusCanceled {
			allCanceled = false
		}
		if targets[i].Status == domain.JobStatusFailed {
			msg := targets[i].ErrorMessage
			if msg == "" {
				msg = targets[i].ErrorCode
			}
			failedMsgs = append(failedMsgs, fmt.Sprintf("%s: %s", targets[i].TargetID, msg))
		}
	}
	if allCanceled {
		return domain.JobStatusCanceled, "canceled"
	}
	if len(failedMsgs) > 0 {
		return domain.JobStatusFailed, strings.Join(failedMsgs, "; ")
	}
	return domain.JobStatusCompleted, ""
}

func newJobID(prefix string, now time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s_%s", prefix, now.Format("20060102_150405"), hex.EncodeToString(b[:]))
}

func durationMS(start, end time.Time) uint64 {
	if start.IsZero() {
		return 0
	}
	ms := end.Sub(start).Milliseconds()
	if ms <= 0 {
		return 0
	}
	return uint64(ms)
}

func cloneJobDTO(in domain.JobDTO) domain.JobDTO {
	out := in
	out.Targets = make([]domain.TargetResultDTO, len(in.Targets))
	for i := range in.Targets {
		t := in.Targets[i]
		t.Logs = slices.Clone(t.Logs)
		if t.Logs == nil {
			t.Logs = []string{}
		}
		t.CertArtifactIDs = slices.Clone(t.CertArtifactIDs)
		out.Targets[i] = t
	}
	return out
}
