package api

import (
	"errors"
	"net/http"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
)

func (s *Server) handleGetStorage(w http.ResponseWriter, r *http.Request) {
	cfg := s.ConfigSnapshot()
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, store.StorageUsage{
			TotalBytes: "0",
			QuotaBytes: config.FormatUint64Decimal(uint64(max(cfg.DiskQuotaBytes, 0))),
			Categories: map[string]string{},
			Buckets:    []store.StorageBucket{},
		})
		return
	}
	usage, err := s.deps.Store.StorageUsage(cfg.DiskQuotaBytes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, usage)
}

func (s *Server) handlePostStoragePurge(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "stockage non configuré")
		return
	}
	var req store.PurgeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête purge JSON invalide : "+err.Error())
		return
	}
	deleted, freed, err := s.deps.Store.Purge(req)
	if err != nil {
		if errors.Is(err, store.ErrInvalidPurgeScope) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scope":         req.Scope,
		"deleted_files": deleted,
		"freed_bytes":   config.FormatUint64Decimal(uint64(max(freed, 0))),
	})
}
