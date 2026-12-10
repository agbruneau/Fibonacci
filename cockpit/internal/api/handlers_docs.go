package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/docsapi"
)

type architectureDocsResponse struct {
	Available bool            `json:"available"`
	BaseURL   string          `json:"base_url"`
	PortalURL string          `json:"portal_url"`
	Manifest  json.RawMessage `json:"manifest"`
}

func (s *Server) handleGetArchitectureDocs(w http.ResponseWriter, _ *http.Request) {
	defaultPortalURL := docsBaseURL + docsapi.DefaultPortalEntry
	if s.deps.Docs == nil || !s.deps.Docs.Available() {
		writeJSON(w, http.StatusOK, architectureDocsResponse{
			Available: false,
			BaseURL:   docsBaseURL,
			PortalURL: defaultPortalURL,
			Manifest:  json.RawMessage("null"),
		})
		return
	}

	m, err := s.deps.Docs.Manifest()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, docsapi.ErrUnavailable) {
			writeJSON(w, http.StatusOK, architectureDocsResponse{
				Available: false,
				BaseURL:   docsBaseURL,
				PortalURL: defaultPortalURL,
				Manifest:  json.RawMessage("null"),
			})
			return
		}
		writeDocsError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, architectureDocsResponse{
		Available: true,
		BaseURL:   docsBaseURL,
		PortalURL: docsBaseURL + m.PortalEntry,
		Manifest:  m.Raw,
	})
}

func (s *Server) handleArchitectureDocsRedirect(w http.ResponseWriter, r *http.Request) {
	target := docsBaseURL + docsapi.DefaultPortalEntry
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) handleArchitectureDocsFile(w http.ResponseWriter, r *http.Request) {
	relPath := r.PathValue("path")
	if relPath == "" {
		relPath = docsapi.DefaultPortalEntry
	}
	if s.deps.Docs == nil {
		if _, err := docsapi.ValidateRelPath(relPath); err != nil {
			writeDocsError(w, err)
			return
		}
		writeError(w, http.StatusNotFound, config.ErrNotFound, "portail de documentation d'architecture indisponible")
		return
	}

	f, ct, err := s.deps.Docs.OpenFile(relPath)
	if err != nil {
		writeDocsError(w, err)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}

	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, path.Base(relPath), info.ModTime(), f)
}

func writeDocsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, docsapi.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, config.ErrUsage, "chemin de documentation invalide")
	case errors.Is(err, docsapi.ErrDisallowedExtension):
		writeError(w, http.StatusForbidden, config.ErrForbidden, "extension de fichier non autorisée")
	case errors.Is(err, docsapi.ErrSymlinkRejected):
		writeError(w, http.StatusForbidden, config.ErrForbidden, "lien symbolique refusé")
	case errors.Is(err, os.ErrNotExist), errors.Is(err, docsapi.ErrUnavailable):
		writeError(w, http.StatusNotFound, config.ErrNotFound, "ressource de documentation introuvable")
	default:
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
	}
}
