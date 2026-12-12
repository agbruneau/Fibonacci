package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
)

func parseHistoryFilter(r *http.Request) (store.HistoryFilter, error) {
	q := r.URL.Query()
	filter := store.HistoryFilter{
		Kind:   strings.TrimSpace(q.Get("kind")),
		Target: strings.TrimSpace(q.Get("target")),
		Status: strings.TrimSpace(q.Get("status")),
		MinN:   strings.TrimSpace(q.Get("min_n")),
		MaxN:   strings.TrimSpace(q.Get("max_n")),
		From:   strings.TrimSpace(q.Get("from")),
		To:     strings.TrimSpace(q.Get("to")),
		Cursor: strings.TrimSpace(q.Get("cursor")),
	}
	if rawColab := strings.TrimSpace(q.Get("colab_only")); rawColab != "" {
		b, err := strconv.ParseBool(rawColab)
		if err != nil {
			return store.HistoryFilter{}, fmt.Errorf("colab_only invalide %q", rawColab)
		}
		filter.ColabOnly = b
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		lim, err := strconv.Atoi(rawLimit)
		if err != nil || lim < 1 {
			return store.HistoryFilter{}, fmt.Errorf("limit invalide %q", rawLimit)
		}
		if lim > store.MaxHistoryLimit {
			lim = store.MaxHistoryLimit
		}
		filter.Limit = lim
	}
	return filter, nil
}

func (s *Server) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	filter, err := parseHistoryFilter(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, store.HistoryPage{Items: []config.JobRecord{}, Total: 0})
		return
	}
	page, err := s.deps.Store.QueryHistory(filter)
	if err != nil {
		if errors.Is(err, store.ErrInvalidFilter) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	if page.Items == nil {
		page.Items = []config.JobRecord{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleExportHistory(w http.ResponseWriter, r *http.Request) {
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
	default:
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("format d'export invalide %q (attendu json, csv ou md)", format))
		return
	}

	filter, err := parseHistoryFilter(r)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	if filter.Limit == 0 {
		filter.Limit = store.MaxHistoryLimit
	}

	var jobs []config.JobRecord
	if s.deps.Store != nil {
		page, qErr := s.deps.Store.QueryHistory(filter)
		if qErr != nil {
			if errors.Is(qErr, store.ErrInvalidFilter) {
				writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, qErr.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, qErr.Error())
			return
		}
		jobs = page.Items
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "history."+format))
	w.WriteHeader(http.StatusOK)
	_ = store.ExportHistoryWithCampaigns(w, jobs, s.loadCampaignMap(), format)
}
