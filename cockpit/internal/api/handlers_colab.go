package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/colab"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

type apiColabConfigView struct {
	Enabled       bool    `json:"enabled"`
	ColabEnabled  bool    `json:"colab_enabled"`
	WarnCU        float64 `json:"warn_cu"`
	SoftBlockCU   float64 `json:"soft_block_cu"`
	CumulatedCU   float64 `json:"cumulated_cu"`
	BudgetResetAt string  `json:"budget_reset_at,omitempty"`
}

func (s *Server) formatColabConfigView(cfg config.Config) apiColabConfigView {
	return apiColabConfigView{
		Enabled:       cfg.ColabEnabled,
		ColabEnabled:  cfg.ColabEnabled,
		WarnCU:        cfg.WarnCU,
		SoftBlockCU:   cfg.SoftBlockCU,
		CumulatedCU:   s.currentCumulatedCU(cfg),
		BudgetResetAt: cfg.BudgetResetAt,
	}
}

func (s *Server) handleGetColabConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.formatColabConfigView(s.ConfigSnapshot()))
}

func (s *Server) handlePutColabConfig(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		Enabled          *bool    `json:"enabled"`
		ColabEnabled     *bool    `json:"colab_enabled"`
		WarnCU           *float64 `json:"warn_cu"`
		SoftBlockCU      *float64 `json:"soft_block_cu"`
		ResetCumulatedCU bool     `json:"reset_cumulated_cu"`
	}
	if err := decodeJSONBody(r, &patch); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrConfig, "corps JSON colab/config invalide : "+err.Error())
		return
	}

	s.cfgMu.Lock()
	next := s.cfg
	if patch.Enabled != nil {
		next.ColabEnabled = *patch.Enabled
	}
	if patch.ColabEnabled != nil {
		next.ColabEnabled = *patch.ColabEnabled
	}
	if patch.WarnCU != nil {
		next.WarnCU = *patch.WarnCU
	}
	if patch.SoftBlockCU != nil {
		next.SoftBlockCU = *patch.SoftBlockCU
	}
	if patch.ResetCumulatedCU {
		next.BudgetResetAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := config.Validate(next); err != nil {
		s.cfgMu.Unlock()
		writeError(w, http.StatusUnprocessableEntity, config.ErrConfig, err.Error())
		return
	}
	if s.deps.ConfigPath != "" {
		if err := config.Save(s.deps.ConfigPath, next); err != nil {
			s.cfgMu.Unlock()
			writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "échec sauvegarde config.json : "+err.Error())
			return
		}
	}
	s.cfg = next
	s.cfgMu.Unlock()

	if s.deps.Discovery != nil {
		s.deps.Discovery.SetColabEnabled(next.ColabEnabled)
	}
	if s.colabStream != nil {
		s.colabStream.NotifyEnabledChanged(next.ColabEnabled)
	}
	writeJSON(w, http.StatusOK, s.formatColabConfigView(next))
}

func (s *Server) requireColabEnabled(w http.ResponseWriter) bool {
	if !s.ConfigSnapshot().ColabEnabled {
		writeError(w, http.StatusForbidden, config.ErrColabDisabled,
			"Google Colab est désactivé (garantie 0 CU) : activez l'opt-in dans la configuration")
		return false
	}
	if s.deps.Colab == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "service Colab non configuré")
		return false
	}
	return true
}

func writeColabError(w http.ResponseWriter, err error) {
	var ce *colab.ColabError
	if errors.As(err, &ce) {
		status := ce.HTTPStatus
		if status == 0 {
			status = http.StatusInternalServerError
		}
		code := ce.Code
		if code == "" {
			code = config.ErrRuntimeIO
		}
		env := config.ErrorEnvelope{
			Error: config.ErrorDetail{
				Code:          code,
				Message:       ce.Error(),
				MaxSupportedN: ce.MaxSupportedN,
			},
		}
		writeErrorEnvelope(w, status, env)
		return
	}
	writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
}

func (s *Server) handleGetColabDoctor(w http.ResponseWriter, r *http.Request) {
	if !s.requireColabEnabled(w) {
		return
	}
	checkMCP := false
	if raw := strings.TrimSpace(r.URL.Query().Get("check_mcp")); raw != "" {
		if b, err := strconv.ParseBool(raw); err == nil {
			checkMCP = b
		}
	}
	resp, err := s.deps.Colab.Doctor(r.Context(), checkMCP)
	if err != nil {
		writeColabError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetColabStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireColabEnabled(w) {
		return
	}
	resp, err := s.deps.Colab.Status(r.Context())
	if err != nil {
		writeColabError(w, err)
		return
	}
	if s.colabStream != nil {
		s.colabStream.RecordStatus(resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetColabUsage(w http.ResponseWriter, r *http.Request) {
	if !s.requireColabEnabled(w) {
		return
	}
	resp, err := s.deps.Colab.Usage(r.Context())
	if err != nil {
		writeColabError(w, err)
		return
	}
	if s.colabStream != nil {
		s.colabStream.RecordUsage(resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

// handlePostColabStopAll is ALWAYS permitted even when colab_enabled == false (SEC-CU-01, AC-12).
// Returns 200 {stopped, remaining:[]} or 409 ErrorEnvelope (ERR_LOCK_BUSY, details:{stopped, remaining:[...]}) on partial exit 4.
func (s *Server) handlePostColabStopAll(w http.ResponseWriter, r *http.Request) {
	if s.deps.Colab == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "service Colab non configuré")
		return
	}
	resp, err := s.deps.Colab.StopAll(r.Context())
	if err != nil {
		var ce *colab.ColabError
		if errors.As(err, &ce) && ce.HTTPStatus == http.StatusConflict && ce.StopAll != nil {
			if s.colabStream != nil {
				s.colabStream.RecordStopAll(*ce.StopAll)
			}
			writeStopAllConflict(w, *ce.StopAll)
			return
		}
		if errors.Is(err, colab.ErrStopAllRemaining) {
			if s.colabStream != nil {
				s.colabStream.RecordStopAll(resp)
			}
			writeStopAllConflict(w, resp)
			return
		}
		writeColabError(w, err)
		return
	}
	if resp.Stopped == nil {
		resp.Stopped = []string{}
	}
	if resp.Remaining == nil {
		resp.Remaining = []string{}
	}
	if s.colabStream != nil {
		s.colabStream.RecordStopAll(resp)
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeStopAllConflict(w http.ResponseWriter, resp colab.StopAllResponse) {
	if resp.Stopped == nil {
		resp.Stopped = []string{}
	}
	if resp.Remaining == nil {
		resp.Remaining = []string{}
	}
	msg := fmt.Sprintf("Arrêt Colab partiel : %d session(s) restante(s) non arrêtée(s).", len(resp.Remaining))
	writeErrorEnvelope(w, http.StatusConflict, config.ErrorEnvelope{
		Error: config.ErrorDetail{
			Code:    config.ErrLockBusy,
			Message: msg,
			Details: resp,
			SuggestedActions: []config.ErrorActionID{
				config.ErrorActionColabStopAll,
				config.ErrorActionOpenColabDoctor,
			},
		},
	})
}
