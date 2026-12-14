package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func (s *Server) handlePostDownloadTicket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Route string `json:"route"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "corps JSON invalide : "+err.Error())
		return
	}
	if !IsAllowedDownloadRoute(req.Route) {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("route de téléchargement non autorisée %q", req.Route))
		return
	}
	ticket, expiresInSec := s.tickets.Issue(req.Route)
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":         ticket,
		"expires_in_sec": expiresInSec,
	})
}

func (s *Server) handlePostPreflight(w http.ResponseWriter, r *http.Request) {
	var req config.RunRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête preflight JSON invalide : "+err.Error())
		return
	}
	cfg := s.ConfigSnapshot()
	var res preflight.PreflightResult
	if s.deps.Discovery != nil {
		res = preflight.EvaluateDynamic(req, s.deps.Discovery.Snapshot(), cfg, s.currentCumulatedCU(cfg))
	} else {
		res = preflight.EvaluateStatic(req, cfg)
	}
	if res.Warnings == nil {
		res.Warnings = []preflight.PreflightWarning{}
	}
	if res.RequiredLocks == nil {
		res.RequiredLocks = []string{}
	}
	status := http.StatusOK
	if !res.OK && res.HTTPStatus != 0 {
		status = res.HTTPStatus
	}
	writeJSON(w, status, res)
}

func (s *Server) handlePostRuns(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "ordonnanceur non configuré")
		return
	}
	var req config.RunRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête run JSON invalide : "+err.Error())
		return
	}

	cfg := s.ConfigSnapshot()
	staticRes := preflight.EvaluateStatic(req, cfg)
	if !staticRes.OK {
		status := staticRes.HTTPStatus
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		if staticRes.Error != nil {
			writeErrorEnvelope(w, status, *staticRes.Error)
			return
		}
		writeError(w, status, config.ErrUsage, "validation statique refusée")
		return
	}

	if s.deps.Discovery != nil {
		dynRes := preflight.EvaluateDynamic(req, s.deps.Discovery.Snapshot(), cfg, s.currentCumulatedCU(cfg))
		if !dynRes.OK {
			status := dynRes.HTTPStatus
			if status == 0 {
				status = http.StatusUnprocessableEntity
			}
			if dynRes.Error != nil {
				writeErrorEnvelope(w, status, *dynRes.Error)
				return
			}
			writeError(w, status, config.ErrUsage, "pré-vol dynamique refusé")
			return
		}
	}

	locks := lockSetFromNames(staticRes.RequiredLocks)
	execFn := s.deps.TargetExecutor
	if execFn == nil {
		execFn = func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			return config.TargetExecutionResult{
				TargetID:     target,
				Status:       "failed",
				ErrorCode:    config.ErrBinaryMissing,
				ErrorMessage: "aucun exécuteur de cible configuré",
				ExitCode:     1,
			}
		}
	}
	if s.colabStream != nil {
		baseExec := execFn
		execFn = func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			res := baseExec(ctx, jobID, r, target, sink)
			if config.IsColabTarget(target) {
				s.colabStream.RefreshAfterJob()
			}
			return res
		}
	}

	var gitCommit string
	var gitDirty bool
	if repoRoot := s.resolveRepoRoot(); repoRoot != "" {
		gitCommit, gitDirty = discovery.CurrentGitHead(r.Context(), repoRoot)
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitRun(
		config.JobRecord{
			ID:            jobID,
			Kind:          config.JobKindRun,
			GitCommit:     gitCommit,
			GitDirty:      gitDirty,
			EnvProvenance: s.buildEnvProvenance(gitCommit, gitDirty),
			Request:       req,
		},
		req,
		locks,
		execFn,
	)
	if err != nil {
		if errors.Is(err, scheduler.ErrShuttingDown) {
			writeError(w, http.StatusServiceUnavailable, config.ErrCanceled, "le serveur est en cours d'arrêt")
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	jobs := []config.JobRecord{}
	if s.deps.Scheduler != nil {
		jobs = s.deps.Scheduler.ActiveJobs()
	} else if s.deps.Store != nil {
		if recent, err := s.deps.Store.ListRecent(50); err == nil {
			jobs = recent
		}
	}
	if jobs == nil {
		jobs = []config.JobRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, ok := s.lookupJob(id)
	if !ok {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("job %q introuvable", id))
		return
	}

	// Include persisted bounded logs if available (FR-HIST-02).
	var logs []store.LogEntry
	if s.deps.Store != nil {
		if l, err := s.deps.Store.ReadJobLogs(id); err == nil && len(l) > 0 {
			logs = l
		}
	}
	if len(logs) == 0 {
		writeJSON(w, http.StatusOK, rec)
		return
	}
	type jobWithLogs struct {
		config.JobRecord
		Logs []store.LogEntry `json:"logs,omitempty"`
	}
	writeJSON(w, http.StatusOK, jobWithLogs{JobRecord: rec, Logs: logs})
}

func (s *Server) handleJobEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.sse.StreamJob(w, r, id, func() (config.JobRecord, bool) {
		return s.lookupJob(id)
	})
}

func (s *Server) handleGetJobReport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !store.IsValidFileID(id) {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("identifiant de job invalide %q", id))
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "json"
	}
	var contentType string
	switch format {
	case "json":
		contentType = "application/json; charset=utf-8"
	case "csv":
		contentType = "text/csv; charset=utf-8"
	case "md":
		contentType = "text/markdown; charset=utf-8"
	case "txt":
		contentType = "text/plain; charset=utf-8"
	default:
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("format de rapport invalide %q (attendu json, csv, md ou txt)", format))
		return
	}

	// 1. Prefer confined persisted report file in .cockpit-data/reports/{id}.{format} (O(1) streaming).
	if s.deps.Files != nil {
		fileID := id + "." + format
		if f, err := s.deps.Files.OpenReport(fileID); err == nil {
			defer func() { _ = f.Close() }()
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileID))
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, f)
			return
		}
	}

	// 2. Fallback: generate report on the fly from persisted/active JobRecord.
	rec, ok := s.lookupJob(id)
	if !ok {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("rapport du job %q introuvable", id))
		return
	}
	exportFmt := format
	if exportFmt == "txt" {
		exportFmt = "md"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", id+"."+format))
	w.WriteHeader(http.StatusOK)
	_ = store.ExportHistoryWithCampaigns(w, []config.JobRecord{rec}, s.loadCampaignMap(), exportFmt)
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.deps.Scheduler == nil {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("job %q introuvable", id))
		return
	}
	err := s.deps.Scheduler.Cancel(id)
	if err != nil {
		if errors.Is(err, scheduler.ErrJobNotFound) {
			writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("job %q introuvable", id))
			return
		}
		if errors.Is(err, scheduler.ErrJobAlreadyTerminal) {
			writeError(w, http.StatusConflict, config.ErrLockBusy, fmt.Sprintf("le job %q est déjà terminé", id))
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id": id,
		"state":  config.JobStateCanceling,
	})
}

func (s *Server) handleListBenchmarks(w http.ResponseWriter, r *http.Request) {
	limit := store.DefaultHistoryLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, fmt.Sprintf("limit invalide %q", rawLimit))
			return
		}
		if parsed > store.MaxHistoryLimit {
			parsed = store.MaxHistoryLimit
		}
		limit = parsed
	}
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"campaigns": []config.BenchmarkCampaignResult{},
			"total":     0,
		})
		return
	}
	campaigns, err := s.deps.Store.ListCampaigns(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	if campaigns == nil {
		campaigns = []config.BenchmarkCampaignResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"campaigns": campaigns,
		"total":     len(campaigns),
	})
}

func (s *Server) handleGetBenchmark(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" || s.deps.Store == nil {
		writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("campagne benchmark %q introuvable", jobID))
		return
	}
	campaigns, err := s.deps.Store.ListCampaigns(store.MaxHistoryLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	for _, c := range campaigns {
		if c.JobID == jobID {
			writeJSON(w, http.StatusOK, c)
			return
		}
	}
	writeError(w, http.StatusNotFound, config.ErrNotFound, fmt.Sprintf("campagne benchmark %q introuvable", jobID))
}

func (s *Server) handlePostBenchmarks(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "ordonnanceur non configuré")
		return
	}
	var req scheduler.BenchmarkRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête benchmark JSON invalide : "+err.Error())
		return
	}
	if len(req.Scales) == 0 && strings.TrimSpace(req.Preset) != "" {
		expanded, pErr := preflight.ExpandBenchmarkPreset(req.Preset)
		if pErr != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, pErr.Error())
			return
		}
		req.Scales = expanded
	}
	if len(req.Targets) == 0 || len(req.Scales) == 0 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "targets et scales sont requis")
		return
	}
	if req.Warmup < 0 || req.Runs < 1 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "warmup >= 0 et runs >= 1 requis")
		return
	}

	// Normalize scale labels (e.g. "100K", "1M", "10M") into canonical decimal uint64 strings.
	normalizedScales := make([]string, len(req.Scales))
	var maxScaleN uint64
	for i, rawScale := range req.Scales {
		n, canonical, sErr := preflight.ParseBenchmarkScale(rawScale)
		if sErr != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, sErr.Error())
			return
		}
		normalizedScales[i] = canonical
		if n > maxScaleN {
			maxScaleN = n
		}
	}
	req.Scales = normalizedScales

	hasColab := (req.FibGPU != nil && req.FibGPU.Colab != nil) || (req.FibCPUGPU != nil && req.FibCPUGPU.Colab != nil)
	for _, t := range req.Targets {
		if config.IsColabTarget(t) {
			hasColab = true
		}
	}

	cfg := s.ConfigSnapshot()
	cumCU := s.currentCumulatedCU(cfg)
	benchIn := preflight.BenchmarkPreflightInput{
		Targets:          req.Targets,
		Scales:           req.Scales,
		Format:           req.Format,
		Precision:        req.Precision,
		TimeoutSec:       req.TimeoutSec,
		OverrideWarnings: req.OverrideWarnings,
		FibGPU:           req.FibGPU,
		FibCPU:           req.FibCPU,
		FibPoly:          req.FibPoly,
		FibCPUGPU:        req.FibCPUGPU,
	}

	var benchCheck preflight.PreflightResult
	if s.deps.Discovery != nil {
		benchCheck = preflight.EvaluateBenchmark(benchIn, s.deps.Discovery.Snapshot(), cfg, cumCU)
	} else {
		benchCheck = preflight.EvaluateStatic(config.RunRequest{
			Mode:             "single",
			N:                config.FormatUint64Decimal(maxScaleN),
			Targets:          req.Targets,
			Format:           req.Format,
			Precision:        req.Precision,
			TimeoutSec:       req.TimeoutSec,
			OverrideWarnings: req.OverrideWarnings,
			FibCPU:           req.FibCPU,
			FibPoly:          req.FibPoly,
			FibGPU:           req.FibGPU,
			FibCPUGPU:        req.FibCPUGPU,
		}, cfg)
		if benchCheck.OK && hasColab {
			benchCheck = preflight.ValidateBenchmarkColab(req.Targets, req.FibGPU, req.FibCPUGPU, cfg, cumCU)
		}
	}
	if !benchCheck.OK {
		status := benchCheck.HTTPStatus
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		if benchCheck.Error != nil {
			writeErrorEnvelope(w, status, *benchCheck.Error)
			return
		}
		writeError(w, status, config.ErrUsage, "pré-vol benchmark refusé")
		return
	}
	if hasColab && s.deps.Colab == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "service Colab non configuré")
		return
	}

	if req.GitCommit == "" {
		if repoRoot := s.resolveRepoRoot(); repoRoot != "" {
			req.GitCommit, req.GitDirty = discovery.CurrentGitHead(r.Context(), repoRoot)
		}
	}

	execFn := s.deps.TargetExecutor
	if execFn == nil {
		execFn = func(ctx context.Context, jobID string, r config.RunRequest, target runner.TargetID, sink scheduler.EventSink) config.TargetExecutionResult {
			return config.TargetExecutionResult{
				TargetID:     target,
				Status:       "failed",
				ErrorCode:    config.ErrBinaryMissing,
				ErrorMessage: "aucun exécuteur de cible configuré",
				ExitCode:     1,
			}
		}
	}

	var colabBenchFn scheduler.ColabBenchExecutor
	if hasColab && s.deps.Colab != nil {
		colabBenchFn = func(
			runCtx context.Context,
			jobID string,
			benchReq scheduler.BenchmarkRequest,
			target runner.TargetID,
			sink scheduler.EventSink,
		) (config.BenchmarkCampaignResult, float64, error) {
			defer func() {
				if s.colabStream != nil {
					s.colabStream.RefreshAfterJob()
				}
			}()
			curCfg := s.ConfigSnapshot()
			hasOptIn := (benchReq.FibGPU != nil && benchReq.FibGPU.Colab != nil && benchReq.FibGPU.Colab.ConfirmedCUOptIn) ||
				(config.IsFibCPUGPUColabTarget(target) && benchReq.FibCPUGPU != nil && benchReq.FibCPUGPU.Colab != nil && benchReq.FibCPUGPU.Colab.ConfirmedCUOptIn)
			if !curCfg.ColabEnabled || !hasOptIn {
				return config.BenchmarkCampaignResult{}, 0, colab.ErrColabDisabled
			}
			out, bErr := s.deps.Colab.Bench(runCtx, jobID, colab.BenchRequest{
				TargetID:   target,
				Scales:     benchReq.Scales,
				Warmup:     benchReq.Warmup,
				Runs:       benchReq.Runs,
				FibGPU:     benchReq.FibGPU,
				FibCPUGPU:  benchReq.FibCPUGPU,
				TimeoutSec: benchReq.TimeoutSec,
				GitCommit:  benchReq.GitCommit,
				GitDirty:   benchReq.GitDirty,
			}, sink)
			return out.Campaign, out.CUDelta, bErr
		}
	}

	envProv := s.buildEnvProvenance(req.GitCommit, req.GitDirty)
	req.EnvProvenance = config.CloneEnvProvenance(envProv)

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitBenchmarkWithColab(
		config.JobRecord{
			ID:            jobID,
			Kind:          config.JobKindBench,
			GitCommit:     req.GitCommit,
			GitDirty:      req.GitDirty,
			EnvProvenance: envProv,
			Request:       req,
		},
		req,
		execFn,
		colabBenchFn,
	)
	if err != nil {
		if errors.Is(err, scheduler.ErrShuttingDown) {
			writeError(w, http.StatusServiceUnavailable, config.ErrCanceled, "le serveur est en cours d'arrêt")
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) lookupJob(id string) (config.JobRecord, bool) {
	if s.deps.Scheduler != nil {
		if rec, ok := s.deps.Scheduler.GetJob(id); ok {
			return rec, true
		}
	}
	if s.deps.Store != nil {
		if rec, ok, err := s.deps.Store.GetJob(id); err == nil && ok {
			return rec, true
		}
	}
	return config.JobRecord{}, false
}

func (s *Server) buildEnvProvenance(gitCommit string, gitDirty bool) *config.EnvProvenance {
	var snap discovery.EnvSnapshot
	if s.deps.Discovery != nil {
		snap = s.deps.Discovery.Snapshot()
	}
	return discovery.BuildEnvProvenance(snap, gitCommit, gitDirty)
}

func (s *Server) loadCampaignMap() map[string]config.BenchmarkCampaignResult {
	if s.deps.Store == nil {
		return nil
	}
	campaigns, err := s.deps.Store.ListCampaigns(store.MaxHistoryLimit)
	if err != nil || len(campaigns) == 0 {
		return nil
	}
	out := make(map[string]config.BenchmarkCampaignResult, len(campaigns))
	for _, c := range campaigns {
		if c.JobID != "" {
			out[c.JobID] = c
		}
	}
	return out
}

func (s *Server) resolveRepoRoot() string {
	if s.deps.Options.RepoRoot != "" {
		return s.deps.Options.RepoRoot
	}
	if s.deps.Discovery != nil {
		return s.deps.Discovery.RepoRoot()
	}
	return ""
}

func lockSetFromNames(names []string) scheduler.LockSet {
	var set scheduler.LockSet
	for _, n := range names {
		switch n {
		case "buildMu":
			set.Build = true
		case "gpuColabMu":
			set.GPUColab = true
		case "heavyRamMu":
			set.HeavyRAM = true
		case "gpuLocalMu":
			set.GPULocal = true
		case "cpuPool":
			set.CPUSlots = true
		}
	}
	return set
}
