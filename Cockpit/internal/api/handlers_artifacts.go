package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
	"github.com/agbruneau/Fib/Cockpit/internal/store"
)

func (s *Server) handleColabStatus(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	st := s.cfg.Runner.ColabStatus(r.Context())
	s.cfg.SSE.PublishColabStatus(st)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleColabSessionUp(w http.ResponseWriter, r *http.Request) {
	disableWriteTimeout(w)
	var req domain.ColabSessionUpRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := domain.ValidateColabSessionUpRequest(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	resp := s.cfg.Runner.ColabSessionUp(r.Context(), req)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleColabSessionURL(w http.ResponseWriter, r *http.Request) {
	var req domain.ColabSessionURLRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := domain.ValidateSessionName(req.Session); err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runner.ColabSessionURL(r.Context(), req.Session))
}

func (s *Server) handleColabStop(w http.ResponseWriter, r *http.Request) {
	disableWriteTimeout(w)
	var req domain.ColabStopRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.Scope != "single" && req.Scope != "orphans" && req.Scope != "all" {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, "scope must be single, orphans, or all")
		return
	}
	if req.Scope == "single" {
		if err := domain.ValidateStopTarget(req.Session); err != nil {
			writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
			return
		}
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	resp := s.cfg.Runner.ColabStop(r.Context(), req)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	disableWriteTimeout(w)
	var req domain.VerifyRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := domain.ValidateVerifyRequest(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runner.VerifyArtifact(r.Context(), req))
}

func (s *Server) handleCompareCerts(w http.ResponseWriter, r *http.Request) {
	disableWriteTimeout(w)
	var req domain.CompareCertsRequestDTO
	if err := decodeStrictJSON(w, r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	for _, pair := range [][2]string{{req.LeftScope, req.LeftID}, {req.RightScope, req.RightID}} {
		if err := domain.ValidateArtifactScope(pair[0]); err != nil {
			writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
			return
		}
		if err := domain.ValidateArtifactID(pair[1]); err != nil {
			writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
			return
		}
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.Runner.CompareCerts(r.Context(), req))
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Artifacts == nil {
		writeJSON(w, http.StatusOK, domain.ArtifactListDTO{
			Certs:     []domain.ArtifactItemDTO{},
			Exports:   []domain.ArtifactItemDTO{},
			Contracts: []domain.ArtifactItemDTO{},
		})
		return
	}
	listed, err := s.cfg.Artifacts.List()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listed)
}

func (s *Server) handleListCheckpoints(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Runner == nil {
		writeJSON(w, http.StatusOK, domain.CheckpointListDTO{
			Checkpoints: []domain.CheckpointItemDTO{},
		})
		return
	}
	listed, err := s.cfg.Runner.ListCheckpoints(r.Context())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
		return
	}
	if listed.Checkpoints == nil {
		listed.Checkpoints = []domain.CheckpointItemDTO{}
	}
	writeJSON(w, http.StatusOK, listed)
}

func (s *Server) handleDeleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := domain.ValidateArtifactID(id); err != nil {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
		return
	}
	if s.cfg.Runner == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "engine runner not configured")
		return
	}
	if err := s.cfg.Runner.DeleteCheckpoint(r.Context(), id); err != nil {
		writeArtifactError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleIssueTicket(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Artifacts == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "artifact store not configured")
		return
	}
	scope := r.PathValue("scope")
	id := r.PathValue("id")
	tk, err := s.cfg.Artifacts.IssueTicket(scope, id)
	if err != nil {
		writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tk)
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAPIError(w, http.StatusMethodNotAllowed, domain.ErrCodeUsage, "method not allowed; use GET to download artifact")
		return
	}
	disableWriteTimeout(w)
	if s.cfg.Artifacts == nil {
		writeAPIError(w, http.StatusServiceUnavailable, domain.ErrCodeRuntimeIO, "artifact store not configured")
		return
	}
	scope := r.PathValue("scope")
	id := r.PathValue("id")
	ticket := r.URL.Query().Get("ticket")
	if err := s.cfg.Artifacts.ConsumeTicket(scope, id, ticket); err != nil {
		writeAPIError(w, http.StatusUnauthorized, domain.ErrCodeForbidden, "invalid or expired download ticket")
		return
	}

	f, info, err := s.cfg.Artifacts.OpenArtifact(scope, id)
	if err != nil {
		writeArtifactError(w, err)
		return
	}
	defer func() { _ = f.Close() }()

	contentType := "application/octet-stream"
	if strings.HasSuffix(strings.ToLower(id), ".json") {
		contentType = "application/json; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	q, format, errMsg := parseHistoryQueryParams(r)
	if errMsg != "" {
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, errMsg)
		return
	}
	if s.cfg.Store == nil {
		writeJSON(w, http.StatusOK, domain.HistoryDTO{Jobs: []domain.JobDTO{}, Total: 0})
		return
	}

	res := s.cfg.Store.Query(q)
	if format == "csv" {
		csvBytes, err := store.FormatCSV(res.Jobs)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="fibcockpit-history.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(csvBytes)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func parseHistoryQueryParams(r *http.Request) (q domain.HistoryQuery, format, errMsg string) {
	format = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format != "" && format != "json" && format != "csv" {
		return q, "", "invalid format (allowed: json, csv)"
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if !isValidOptionalJobStatus(status) {
		return q, "", "invalid status filter"
	}
	q = domain.HistoryQuery{
		Engine: strings.TrimSpace(r.URL.Query().Get("engine")),
		Status: status,
	}
	if msg := parseHistoryBoundsAndLimit(r, &q); msg != "" {
		return q, "", msg
	}
	return q, format, ""
}

func isValidOptionalJobStatus(status string) bool {
	switch status {
	case "", domain.JobStatusQueued, domain.JobStatusRunning, domain.JobStatusCompleted, domain.JobStatusFailed, domain.JobStatusCanceled:
		return true
	default:
		return false
	}
}

func parseHistoryBoundsAndLimit(r *http.Request, q *domain.HistoryQuery) string {
	if rawMin := strings.TrimSpace(r.URL.Query().Get("min_n")); rawMin != "" {
		v, err := domain.ParseIndex(rawMin)
		if err != nil {
			return "invalid min_n: " + err.Error()
		}
		q.MinN = &v
	}
	if rawMax := strings.TrimSpace(r.URL.Query().Get("max_n")); rawMax != "" {
		v, err := domain.ParseIndex(rawMax)
		if err != nil {
			return "invalid max_n: " + err.Error()
		}
		q.MaxN = &v
	}
	if q.MinN != nil && q.MaxN != nil && *q.MinN > *q.MaxN {
		return "min_n cannot exceed max_n"
	}
	if rawLim := strings.TrimSpace(r.URL.Query().Get("limit")); rawLim != "" {
		lim, err := strconv.Atoi(rawLim)
		if err != nil || lim <= 0 || lim > domain.MaxListQueryLimit {
			return "limit must be an integer in [1, 1000]"
		}
		q.Limit = lim
	}
	return ""
}

func writeArtifactError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifacts.ErrInvalidScope), errors.Is(err, artifacts.ErrInvalidID):
		writeAPIError(w, http.StatusBadRequest, domain.ErrCodeUsage, err.Error())
	case errors.Is(err, artifacts.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, domain.ErrCodeNotFound, err.Error())
	case errors.Is(err, artifacts.ErrInvalidTicket):
		writeAPIError(w, http.StatusUnauthorized, domain.ErrCodeForbidden, err.Error())
	case errors.Is(err, artifacts.ErrTicketLimit):
		writeAPIError(w, http.StatusTooManyRequests, domain.ErrCodeQueueFull, err.Error())
	default:
		writeAPIError(w, http.StatusInternalServerError, domain.ErrCodeRuntimeIO, err.Error())
	}
}
