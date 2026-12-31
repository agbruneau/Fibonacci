package scheduler_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/adapters"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
)

type barrierEntry struct {
	ch     chan struct{}
	failIt atomic.Bool
}

type fuzzRecorder struct {
	mu      sync.Mutex
	counts  map[string]int
	badKind bool
	badStat bool
}

func newFuzzRecorder() *fuzzRecorder {
	return &fuzzRecorder{counts: make(map[string]int)}
}

func (r *fuzzRecorder) Record(job domain.JobDTO) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if job.JobKind != domain.JobKindCompute {
		r.badKind = true
	}
	if !isTerminalStatus(job.Status) {
		r.badStat = true
	}
	r.counts[job.JobID]++
	return nil
}

func (r *fuzzRecorder) check() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.badKind {
		return errors.New("build job persisted to HistoryRecorder")
	}
	if r.badStat {
		return errors.New("non-terminal job persisted to HistoryRecorder")
	}
	for id, c := range r.counts {
		if c > 1 {
			return fmt.Errorf("compute job %s persisted %d times (want <= 1)", id, c)
		}
	}
	return nil
}

type fuzzHarness struct {
	mu              sync.Mutex
	barriers        []*barrierEntry
	barrierAdded    chan struct{}
	violation       string
	activeGPUCUDA   atomic.Int32
	activeHeavy     atomic.Int32
	activeColab     atomic.Int32
	colabExecuted   atomic.Bool
	activeCompute   map[string]*atomic.Int32
	activeBuild     map[string]*atomic.Int32
	inflightExec    atomic.Int32
	inflightBuild   atomic.Int32
	orphanStopCount atomic.Int32
}

func newFuzzHarness() *fuzzHarness {
	return &fuzzHarness{
		barrierAdded: make(chan struct{}, 64),
		activeCompute: map[string]*atomic.Int32{
			domain.EngineCPU:   {},
			domain.EngineGPU:   {},
			domain.EngineColab: {},
		},
		activeBuild: map[string]*atomic.Int32{
			domain.EngineCPU:   {},
			domain.EngineGPU:   {},
			domain.EngineColab: {},
		},
	}
}

func (h *fuzzHarness) recordViolation(msg string) {
	h.mu.Lock()
	if h.violation == "" {
		h.violation = msg
	}
	h.mu.Unlock()
}

func (h *fuzzHarness) getViolation() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.violation
}

func (h *fuzzHarness) addBarrier() *barrierEntry {
	b := &barrierEntry{ch: make(chan struct{})}
	h.mu.Lock()
	h.barriers = append(h.barriers, b)
	h.mu.Unlock()
	select {
	case h.barrierAdded <- struct{}{}:
	default:
	}
	return b
}

func (h *fuzzHarness) waitBarriers(want int, maxWait time.Duration) {
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	for {
		h.mu.Lock()
		n := len(h.barriers)
		h.mu.Unlock()
		if n >= want {
			return
		}
		select {
		case <-h.barrierAdded:
		case <-deadline.C:
			return
		}
	}
}

func (h *fuzzHarness) releaseOne(idx int, fail bool) bool {
	h.mu.Lock()
	if len(h.barriers) == 0 {
		h.mu.Unlock()
		return false
	}
	pos := idx % len(h.barriers)
	b := h.barriers[pos]
	h.barriers = append(h.barriers[:pos], h.barriers[pos+1:]...)
	h.mu.Unlock()
	if fail {
		b.failIt.Store(true)
	}
	close(b.ch)
	return true
}

func (h *fuzzHarness) releaseAll() {
	h.mu.Lock()
	pending := h.barriers
	h.barriers = nil
	h.mu.Unlock()
	for _, b := range pending {
		close(b.ch)
	}
}

func (h *fuzzHarness) ExecuteTarget(ctx context.Context, _ string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO, _ adapters.ExecutionCallbacks) domain.TargetResultDTO {
	h.inflightExec.Add(1)
	defer h.inflightExec.Add(-1)

	engine := domain.EngineForTargetID(spec.TargetID)
	parsedN, _ := domain.ParseIndex(req.N)
	isHeavyLocal := parsedN > domain.R1AutoMaxIndex && (spec.TargetID == domain.TargetCPUFibCalc || spec.TargetID == domain.TargetGPUCPU || spec.TargetID == domain.TargetGPUCUDA)

	if compCnt := h.activeCompute[engine]; compCnt != nil {
		compCnt.Add(1)
		defer compCnt.Add(-1)
	}
	if bldCnt := h.activeBuild[engine]; bldCnt != nil && bldCnt.Load() > 0 {
		h.recordViolation(fmt.Sprintf("concurrent build and compute on engine %s", engine))
	}

	if spec.TargetID == domain.TargetGPUCUDA {
		if cur := h.activeGPUCUDA.Add(1); cur > 1 {
			h.recordViolation(fmt.Sprintf("activeGPUCUDA=%d > 1 (n=%d)", cur, parsedN))
		}
		defer h.activeGPUCUDA.Add(-1)
	}
	if isHeavyLocal {
		if cur := h.activeHeavy.Add(1); cur > 1 {
			h.recordViolation(fmt.Sprintf("activeHeavyLocal=%d > 1 (target=%s n=%d)", cur, spec.TargetID, parsedN))
		}
		defer h.activeHeavy.Add(-1)
	}
	if domain.IsColabTarget(spec.TargetID) {
		h.colabExecuted.Store(true)
		if cur := h.activeColab.Add(1); cur > 1 {
			h.recordViolation(fmt.Sprintf("activeColab=%d > 1", cur))
		}
		defer h.activeColab.Add(-1)
	}

	b := h.addBarrier()
	select {
	case <-b.ch:
		if b.failIt.Load() {
			return domain.TargetResultDTO{
				TargetID:     spec.TargetID,
				Engine:       engine,
				Status:       domain.JobStatusFailed,
				ErrorCode:    domain.ErrCodeRuntimeIO,
				ErrorMessage: "injected failure",
				Logs:         []string{},
			}
		}
		return domain.TargetResultDTO{
			TargetID:  spec.TargetID,
			Engine:    engine,
			Status:    domain.JobStatusCompleted,
			ErrorCode: domain.ErrCodeOK,
			Logs:      []string{},
		}
	case <-ctx.Done():
		return domain.TargetResultDTO{
			TargetID:  spec.TargetID,
			Engine:    engine,
			Status:    domain.JobStatusCanceled,
			ErrorCode: domain.ErrCodeCanceled,
			Logs:      []string{},
		}
	}
}

func (h *fuzzHarness) ColabStop(_ context.Context, req domain.ColabStopRequestDTO) domain.ColabStopResponseDTO {
	if req.Scope == "orphans" {
		h.orphanStopCount.Add(1)
	}
	return domain.ColabStopResponseDTO{OK: true, Scope: req.Scope, Stopped: []string{}, RemainingSessions: []domain.ColabSessionDTO{}}
}

func (h *fuzzHarness) Build(ctx context.Context, target string, _ func(stream, line string)) error {
	h.inflightBuild.Add(1)
	defer h.inflightBuild.Add(-1)

	engine := domain.EngineForBuildTarget(target)
	if bldCnt := h.activeBuild[engine]; bldCnt != nil {
		if cur := bldCnt.Add(1); cur > 1 {
			h.recordViolation(fmt.Sprintf("concurrent builds on engine %s: %d", engine, cur))
		}
		defer bldCnt.Add(-1)
	}
	if compCnt := h.activeCompute[engine]; compCnt != nil && compCnt.Load() > 0 {
		h.recordViolation(fmt.Sprintf("build ran concurrently with compute on engine %s", engine))
	}

	b := h.addBarrier()
	select {
	case <-b.ch:
		if b.failIt.Load() {
			return errors.New("injected build failure")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func isTerminalStatus(st string) bool {
	return st == domain.JobStatusCompleted || st == domain.JobStatusFailed || st == domain.JobStatusCanceled
}

func validStatusTransition(prev, next string) bool {
	if prev == "" {
		return next == domain.JobStatusQueued || next == domain.JobStatusRunning || isTerminalStatus(next)
	}
	if prev == next {
		return true
	}
	switch prev {
	case domain.JobStatusQueued:
		return next == domain.JobStatusRunning || isTerminalStatus(next)
	case domain.JobStatusRunning:
		return isTerminalStatus(next)
	default:
		return false
	}
}

func FuzzSchedulerStateMachine(f *testing.F) {
	// Seed 0: concurrent light gpu-cuda targets + barrier sync + advance + shutdown (catches M-PROP-6 immediately).
	f.Add([]byte{0, 0, 0, 0, 6, 1, 2, 0, 2, 0, 4, 0, 5, 0, 0, 0, 1, 0})
	// Seed 1: mixed heavy/light compute, build, cancel, list/get, shutdown.
	f.Add([]byte{0, 1, 0, 2, 1, 1, 6, 0, 3, 0, 2, 1, 4, 0, 5, 0})
	// Seed 2: colab + build + cancel + shutdown.
	f.Add([]byte{0, 3, 1, 3, 6, 0, 2, 0, 2, 0, 5, 0, 0, 0})

	computeProfiles := []domain.CreateJobRequestDTO{
		// Light gpu-cuda (n <= R1AutoMaxIndex): relies on gpuLocalSem for mutual exclusion (M-PROP-6).
		{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}}},
		// Heavy gpu-cuda (n > R1AutoMaxIndex).
		{N: "60M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}}},
		// Heavy cpu + light gpu-cpu.
		{N: "60M", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetCPUFibCalc}}},
		// Colab target.
		{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetColabGPU, GPUTier: "L4", ConfirmSpendCU: true}}},
		// Multi-target job (light gpu-cuda + cpu).
		{N: "1000", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCUDA}, {TargetID: domain.TargetCPUFibCalc}}},
		// Light gpu-cpu.
		{N: "100", Targets: []domain.TargetSpecDTO{{TargetID: domain.TargetGPUCPU}}},
	}
	buildProfiles := []string{
		domain.BuildCPUWin,
		domain.BuildGPUWin,
		domain.BuildGPUCUDA,
		domain.BuildColabWin,
	}

	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 96 {
			ops = ops[:96]
		}

		h := newFuzzHarness()
		rec := newFuzzRecorder()
		s := scheduler.New(scheduler.Config{
			Executor:   h,
			Builder:    h,
			Store:      rec,
			MaxQueued:  16,
			MaxTracked: 64,
			MaxWorkers: 3,
		})

		var (
			jobIDs      []string
			lastJobStat = make(map[string]string)
			lastTgtStat = make(map[string][]string)
			shutDown    bool
		)

		cleanupDone := false
		defer func() {
			if !cleanupDone {
				h.releaseAll()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = s.Shutdown(ctx)
				cancel()
			}
		}()

		observeJob := func(j domain.JobDTO) {
			prev := lastJobStat[j.JobID]
			if !validStatusTransition(prev, j.Status) {
				t.Fatalf("invalid job status transition %s: %q -> %q", j.JobID, prev, j.Status)
			}
			lastJobStat[j.JobID] = j.Status

			tgts, ok := lastTgtStat[j.JobID]
			if !ok {
				tgts = make([]string, len(j.Targets))
				lastTgtStat[j.JobID] = tgts
			}
			for i := range j.Targets {
				if i < len(tgts) {
					if !validStatusTransition(tgts[i], j.Targets[i].Status) {
						t.Fatalf("invalid target[%d] transition for %s: %q -> %q", i, j.JobID, tgts[i], j.Targets[i].Status)
					}
					tgts[i] = j.Targets[i].Status
				}
			}
		}

		checkAll := func() {
			if v := h.getViolation(); v != "" {
				t.Fatalf("mutual exclusion violation: %s", v)
			}
			if err := rec.check(); err != nil {
				t.Fatalf("Store invariant failed: %v", err)
			}
			for _, id := range jobIDs {
				j, err := s.Get(id)
				if err == nil {
					observeJob(j)
				}
			}
			listed := s.List("all", 64)
			for i := range listed {
				observeJob(listed[i])
			}
		}

		for i := 0; i+1 < len(ops); i += 2 {
			op := ops[i] % 7
			arg := ops[i+1]

			switch op {
			case 0: // SubmitCompute
				req := computeProfiles[int(arg)%len(computeProfiles)]
				j, err := s.SubmitCompute(req)
				if shutDown {
					if !errors.Is(err, scheduler.ErrShuttingDown) {
						t.Fatalf("SubmitCompute after Shutdown returned err=%v, want ErrShuttingDown", err)
					}
				} else if err == nil {
					if _, dup := lastJobStat[j.JobID]; dup {
						// scheduler.newJobID uses a 32-bit random suffix per second; bail cleanly on birthday collision.
						return
					}
					jobIDs = append(jobIDs, j.JobID)
					observeJob(j)
				}
			case 1: // SubmitBuild
				target := buildProfiles[int(arg)%len(buildProfiles)]
				j, err := s.SubmitBuild(target)
				if shutDown {
					if !errors.Is(err, scheduler.ErrShuttingDown) {
						t.Fatalf("SubmitBuild after Shutdown returned err=%v, want ErrShuttingDown", err)
					}
				} else if err == nil {
					if _, dup := lastJobStat[j.JobID]; dup {
						// scheduler.newJobID uses a 32-bit random suffix per second; bail cleanly on birthday collision.
						return
					}
					jobIDs = append(jobIDs, j.JobID)
					observeJob(j)
				}
			case 2: // AdvanceTarget
				h.releaseOne(int(arg>>1), (arg&1) == 1)
			case 3: // Cancel
				if len(jobIDs) > 0 {
					id := jobIDs[int(arg)%len(jobIDs)]
					j, err := s.Cancel(id)
					if err == nil {
						observeJob(j)
					}
				}
			case 4: // List/Get
				checkAll()
			case 5: // Shutdown (both contended/unreleased and graceful paths)
				if !shutDown {
					shutDown = true
					if (arg & 1) == 0 {
						// Contended shutdown: do NOT pre-release barriers; Shutdown cancels ctx on running targets.
						ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
						_ = s.Shutdown(ctx)
						cancel()
						h.releaseAll()
					} else {
						h.releaseAll()
						ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
						err := s.Shutdown(ctx)
						cancel()
						if err != nil {
							t.Fatalf("Shutdown failed: %v", err)
						}
					}
				}
			case 6: // Synchronize worker entry or yield without blocking sleeps
				if arg%16 == 1 {
					h.waitBarriers(2, 5*time.Millisecond)
				} else {
					runtime.Gosched()
				}
			}

			checkAll()
		}

		// Finalize cleanly and verify zero leaked workers/targets.
		h.releaseAll()
		if !shutDown {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := s.Shutdown(ctx)
			cancel()
			if err != nil {
				t.Fatalf("final Shutdown failed: %v", err)
			}
		}
		cleanupDone = true
		checkAll()

		if h.inflightExec.Load() != 0 || h.inflightBuild.Load() != 0 {
			t.Fatalf("goroutine leak: inflightExec=%d inflightBuild=%d", h.inflightExec.Load(), h.inflightBuild.Load())
		}
		if h.colabExecuted.Load() && h.orphanStopCount.Load() < 1 {
			t.Fatalf("Colab target executed before Shutdown but ColabStop(orphans) was not called (orphanStopCount=0)")
		}
		// Rejections after shutdown must always return ErrShuttingDown.
		if _, err := s.SubmitCompute(computeProfiles[0]); !errors.Is(err, scheduler.ErrShuttingDown) {
			t.Fatalf("post-shutdown SubmitCompute err=%v, want ErrShuttingDown", err)
		}
		if _, err := s.SubmitBuild(buildProfiles[0]); !errors.Is(err, scheduler.ErrShuttingDown) {
			t.Fatalf("post-shutdown SubmitBuild err=%v, want ErrShuttingDown", err)
		}
	})
}
