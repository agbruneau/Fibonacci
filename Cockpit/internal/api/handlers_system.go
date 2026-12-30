package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/scheduler"
	"github.com/agbruneau/Fib/Cockpit/internal/webui"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	upMS := uint64(0)
	if ms := time.Since(s.startedAt).Milliseconds(); ms > 0 {
		upMS = uint64(ms)
	}
	writeJSON(w, http.StatusOK, domain.HealthDTO{
		OK:         true,
		Version:    s.cfg.Version,
		UptimeMS:   upMS,
		EmbeddedUI: webui.Embedded(),
	})
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Discovery == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "discovery service not configured")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Discovery.Discover(r.Context()))
}

func (s *Server) handleBuild(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("target")
	if !domain.IsValidBuildTarget(target) {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, "build target not in allowlist")
		return
	}
	if s.cfg.Scheduler == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "scheduler not configured")
		return
	}
	job, err := s.cfg.Scheduler.SubmitBuild(target)
	if err != nil {
		switch {
		case errors.Is(err, scheduler.ErrQueueFull):
			writeAPIError(w, http.StatusTooManyRequests, domain.ErrCodeQueueFull, err.Error())
		case errors.Is(err, scheduler.ErrShuttingDown):
			writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, err.Error())
		default:
			writeAPIError(w, s.checkBuildTargetErr(err), domain.ErrCodeUsage, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	doc := s.cfg.Runner.Doctor(r.Context())
	if doc.Colab != nil {
		s.cfg.SSE.PublishColabStatus(*doc.Colab)
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req domain.PlanRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	plan, err := s.cfg.Runner.Plan(r.Context(), req)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	switch kind {
	case "", "all", domain.JobKindCompute, domain.JobKindBuild:
	default:
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, "invalid kind (allowed: all, compute, build)")
		return
	}
	limit := 50
	if rawLim := strings.TrimSpace(r.URL.Query().Get("limit")); rawLim != "" {
		parsed, err := strconv.Atoi(rawLim)
		if err != nil || parsed <= 0 || parsed > domain.MaxListQueryLimit {
			writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, "limit must be an integer in [1, 1000]")
			return
		}
		limit = parsed
	}
	if s.cfg.Scheduler == nil {
		writeJSON(w, http.StatusOK, domain.JobListDTO{Jobs: []domain.JobDTO{}})
		return
	}
	writeJSON(w, http.StatusOK, domain.JobListDTO{
		Jobs: s.cfg.Scheduler.List(kind, limit),
	})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateJobRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := domain.ValidateCreateJobRequest(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	if s.cfg.Scheduler == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "scheduler not configured")
		return
	}
	job, err := s.cfg.Scheduler.SubmitCompute(req)
	if err != nil {
		switch {
		case errors.Is(err, scheduler.ErrQueueFull):
			writeAPIError(w, http.StatusTooManyRequests, domain.ErrCodeQueueFull, err.Error())
		case errors.Is(err, scheduler.ErrShuttingDown):
			writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, err.Error())
		default:
			writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Scheduler == nil {
		writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, "job not found")
		return
	}
	id := r.PathValue("id")
	job, err := s.cfg.Scheduler.Get(id)
	if err != nil {
		if errors.Is(err, scheduler.ErrJobNotFound) {
			writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, err.Error())
			return
		}
		writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Scheduler == nil {
		writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, "job not found")
		return
	}
	id := r.PathValue("id")
	job, err := s.cfg.Scheduler.Cancel(id)
	if err != nil {
		switch {
		case errors.Is(err, scheduler.ErrJobNotFound):
			writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, err.Error())
		case errors.Is(err, scheduler.ErrJobNotCancelable):
			writeAPIError(w, http.StatusConflict, domain.ErrCodeUsage, err.Error())
		default:
			writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, job)
}
