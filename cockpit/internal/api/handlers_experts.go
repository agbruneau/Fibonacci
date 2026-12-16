package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibcpugpu"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/fibpoly"
	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/suites"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

func (s *Server) handleGetFibCPUCalibration(w http.ResponseWriter, r *http.Request) {
	if s.deps.FibCPUCalibrator == nil {
		writeError(w, http.StatusNotFound, config.ErrNotFound, "lecteur de calibration FibCPU non configuré")
		return
	}
	profile, err := s.deps.FibCPUCalibrator.ReadCalibration(r.Context())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusNotFound, config.ErrNotFound, "profil ~/.fibcalc_calibration.json introuvable")
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handlePostFibCPUCalibrate(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibCPUCalibrator == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "calibrateur FibCPU non configuré")
		return
	}
	var req CalibrateRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête calibrate JSON invalide : "+err.Error())
		return
	}
	switch req.Mode {
	case "", "calibrate", "auto", "auto_calibrate":
	default:
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("mode calibrate invalide %q (attendu calibrate ou auto)", req.Mode))
		return
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{
			ID:            jobID,
			Kind:          config.JobKindCalibrate,
			EnvProvenance: s.buildEnvProvenance("", false),
			Request:       req,
		},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		scheduler.GenericJobOptions{IsBenchmark: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			res, calErr := s.deps.FibCPUCalibrator.RunCalibration(ctx, h.ID, req, h.Sink)
			h.SetResults([]config.TargetExecutionResult{res}, nil, 0)
			h.Sink.Publish(h.ID, "target.completed", res)
			return calErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handleGetFibCPUProfile(w http.ResponseWriter, r *http.Request) {
	if s.deps.Files == nil {
		writeError(w, http.StatusNotFound, config.ErrNotFound, "FileStore non configuré")
		return
	}
	fileID := r.PathValue("fileId")
	f, err := s.deps.Files.OpenProfile(fileID)
	if err != nil {
		writeFileStoreError(w, err)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileID))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, fileID, info.ModTime(), f)
}

func (s *Server) handlePostFibPolyBench(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibPolyRunner == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibPolyglotte non configuré")
		return
	}
	var req FibPolyBenchRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibpoly/bench JSON invalide : "+err.Error())
		return
	}
	if req.Runs < 0 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "runs doit être >= 0")
		return
	}
	if req.Contre != "" {
		if err := preflight.ValidateGitRefSyntax(req.Contre); err != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
			return
		}
		if repoRoot := s.resolveRepoRoot(); repoRoot != "" {
			if _, err := discovery.VerifyGitCommit(r.Context(), repoRoot, req.Contre); err != nil {
				writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
				return
			}
		}
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindBench, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		scheduler.GenericJobOptions{IsBenchmark: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunBench(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindFibPolyBench, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibPolyDifferentiel(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibPolyRunner == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibPolyglotte non configuré")
		return
	}
	var req FibPolyDifferentielRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibpoly/differentiel JSON invalide : "+err.Error())
		return
	}
	langs, err := fibpoly.NormalizePolyLangs(req.Langs)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	if len(langs) < 2 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "au moins 2 langages requis pour differentiel.ts")
		return
	}
	for _, dim := range req.Dimensions {
		if strings.EqualFold(strings.TrimSpace(dim), "descripteurs") && runtime.GOOS == "windows" {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
				"K09: la dimension 'descripteurs' est indisponible sous Windows")
			return
		}
	}
	if req.Revision != "" {
		if err := preflight.ValidateGitRefSyntax(req.Revision); err != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
			return
		}
		if repoRoot := s.resolveRepoRoot(); repoRoot != "" {
			if _, err := discovery.VerifyGitCommit(r.Context(), repoRoot, req.Revision); err != nil {
				writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
				return
			}
		}
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindDifferentiel, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunDifferentiel(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindDifferentiel, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibPolyEchelle(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibPolyRunner == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibPolyglotte non configuré")
		return
	}
	var req FibPolyEchelleRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibpoly/echelle JSON invalide : "+err.Error())
		return
	}
	if len(req.Langs) == 0 || len(req.Scales) == 0 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "langs et scales sont requis")
		return
	}
	if _, err := fibpoly.NormalizePolyLangs(req.Langs); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	if _, err := fibpoly.ConvertScaleLabels(req.Scales); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindEchelle, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		scheduler.GenericJobOptions{IsBenchmark: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunEchelle(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindEchelle, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibPolyCleanRevisions(w http.ResponseWriter, r *http.Request) {
	if s.deps.FibPolyRunner == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibPolyglotte non configuré")
		return
	}
	out, err := s.deps.FibPolyRunner.CleanRevisions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"output": out,
	})
}

func (s *Server) handlePostSuitesRun(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.Suites == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "adaptateur suites tests/ non configuré")
		return
	}
	var req suites.SuiteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête suites/run JSON invalide : "+err.Error())
		return
	}
	tier, _, err := s.deps.Suites.ValidateRequest(req)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	locks := scheduler.LockSet{CPUSlots: true}
	if suites.RequiresHeavyLocks(tier) {
		locks.HeavyRAM = true
		locks.GPULocal = true
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindSuite, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		func(ctx context.Context, h *scheduler.JobHandle) error {
			rec, runErr := s.deps.Suites.RunSuite(ctx, h.ID, req, h.Sink)
			h.SetResults(rec.Results, rec.Parity, 0)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostIdentitiesCheck(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.IdentitiesRunner == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "vérificateur d'identités non configuré")
		return
	}
	var req IdentitiesCheckRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête identities/check JSON invalide : "+err.Error())
		return
	}
	n, err := preflight.ParseUint64Strict(req.N)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	if len(req.Identities) == 0 || len(req.Targets) == 0 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "identities et targets sont requis")
		return
	}
	if req.Multiplier != 0 && (req.Multiplier < 2 || req.Multiplier > 100) {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("multiplier invalide %d (attendu 0 pour défaut 2, ou entier dans [2, 100])", req.Multiplier))
		return
	}
	for _, rawTarget := range req.Targets {
		tid := runner.TargetID(strings.TrimSpace(rawTarget))
		if !config.IsKnownTarget(tid) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, fmt.Sprintf("cible inconnue %q pour identities/check", rawTarget))
			return
		}
		if config.IsColabTarget(tid) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, fmt.Sprintf("les cibles Colab (%q) ne sont pas supportées par identities/check (0 CU local uniquement)", rawTarget))
			return
		}
	}
	if n > 100_000_000 && !req.AllowLargeTmpExport {
		writeError(w, http.StatusUnprocessableEntity, config.ErrWarningConfirmRequired,
			"Q17: les identités au-delà de N=100M requièrent allow_large_tmp_export=true")
		return
	}

	locks := scheduler.LockSet{CPUSlots: true}
	if n >= 100_000_000 {
		locks.HeavyRAM = true
		locks.GPULocal = true
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindIdentities, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.IdentitiesRunner.RunCheck(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindIdentities, wrapIdentitiesPayload(out), runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handleTelemetryStream(w http.ResponseWriter, r *http.Request) {
	s.sse.StreamTelemetryWithColab(w, r, s.deps.Telemetry, s.colabStream)
}

func publishExpertResult(h *scheduler.JobHandle, kind string, payload any, runErr error) {
	if payload == nil {
		return
	}
	status := config.JobStateSucceeded
	if runErr != nil {
		switch {
		case errors.Is(runErr, context.Canceled):
			status = config.JobStateCanceled
		case errors.Is(runErr, context.DeadlineExceeded):
			status = config.JobStateTimedOut
		default:
			status = config.JobStateFailed
		}
	}
	h.SetExtraResult(kind, payload)
	h.Sink.Publish(h.ID, "expert.completed", map[string]any{
		"job_id":  h.ID,
		"kind":    kind,
		"status":  status,
		"payload": payload,
	})
}

func wrapIdentitiesPayload(out any) any {
	if out == nil {
		return nil
	}
	if m, ok := out.(map[string]any); ok {
		if _, hasResults := m["results"]; hasResults {
			return m
		}
	}
	return map[string]any{"results": out}
}

func writeSubmitError(w http.ResponseWriter, err error) {
	if errors.Is(err, scheduler.ErrShuttingDown) {
		writeError(w, http.StatusServiceUnavailable, config.ErrCanceled, "le serveur est en cours d'arrêt")
		return
	}
	if errors.Is(err, scheduler.ErrLockBusy) {
		writeError(w, http.StatusConflict, config.ErrLockBusy, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
}

func (s *Server) handleGetFibCPUGPUDoctor(w http.ResponseWriter, r *http.Request) {
	if s.deps.FibCPUGPUExpert == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "adaptateur FibCPUGPU non configuré")
		return
	}
	rep, err := s.deps.FibCPUGPUExpert.Doctor(r.Context())
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, string(config.ErrBinaryMissing)) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrBinaryMissing, msg)
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, msg)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handlePostFibCPUGPURange(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibCPUGPUExpert == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibCPUGPU range non configuré")
		return
	}
	var req fibcpugpu.RangeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibcpugpu/range JSON invalide : "+err.Error())
		return
	}
	if err := fibcpugpu.ValidateRangeRequest(req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	locks := scheduler.LockSet{CPUSlots: true}
	if endN, pErr := preflight.ParseUint64Strict(strings.TrimSpace(req.End)); pErr == nil && endN >= 1_000_000_000 {
		locks.HeavyRAM = true
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindRange, ExtraKind: config.ExtraKindFibCPUGPURange, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		scheduler.GenericJobOptions{TimeoutSec: req.TimeoutSec},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibCPUGPUExpert.RunRange(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindFibCPUGPURange, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibCPUGPUStride(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibCPUGPUExpert == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibCPUGPU stride non configuré")
		return
	}
	var req fibcpugpu.StrideRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibcpugpu/stride JSON invalide : "+err.Error())
		return
	}
	if err := fibcpugpu.ValidateStrideRequest(req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	locks := scheduler.LockSet{CPUSlots: true}
	if endN, pErr := preflight.ParseUint64Strict(strings.TrimSpace(req.End)); pErr == nil && endN >= 1_000_000_000 {
		locks.HeavyRAM = true
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindStride, ExtraKind: config.ExtraKindFibCPUGPUStride, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		scheduler.GenericJobOptions{TimeoutSec: req.TimeoutSec},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibCPUGPUExpert.RunStride(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindFibCPUGPUStride, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibCPUGPUStream(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibCPUGPUExpert == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "exécuteur FibCPUGPU stream non configuré")
		return
	}
	var req fibcpugpu.StreamRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibcpugpu/stream JSON invalide : "+err.Error())
		return
	}
	if err := fibcpugpu.ValidateStreamRequest(req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	locks := scheduler.LockSet{CPUSlots: true}
	eng := strings.ToLower(strings.TrimSpace(req.Engine))
	if eng == "cuda" || eng == "auto" || eng == "" {
		if endN, pErr := preflight.ParseUint64Strict(strings.TrimSpace(req.End)); eng == "cuda" || (pErr == nil && endN >= 10_000_000) {
			locks.GPULocal = true
		}
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindStream, ExtraKind: config.ExtraKindFibCPUGPUStream, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		scheduler.GenericJobOptions{TimeoutSec: req.TimeoutSec},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibCPUGPUExpert.RunStream(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindFibCPUGPUStream, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handlePostFibCPUGPUCalibrate(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.FibCPUGPUExpert == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "calibrateur FibCPUGPU non configuré")
		return
	}
	var req fibcpugpu.CalibrateRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "requête fibcpugpu/calibrate JSON invalide : "+err.Error())
		return
	}
	if err := fibcpugpu.ValidateCalibrateRequest(req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}

	locks := scheduler.LockSet{HeavyRAM: true, CPUSlots: true}
	eng := strings.ToLower(strings.TrimSpace(req.Engine))
	if eng == "" || eng == "auto" || eng == "cuda" {
		locks.GPULocal = true
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJobWithOptions(
		config.JobRecord{ID: jobID, Kind: config.JobKindCalibrate, ExtraKind: config.ExtraKindFibCPUGPUCalibrate, EnvProvenance: s.buildEnvProvenance("", false), Request: req},
		locks,
		scheduler.GenericJobOptions{TimeoutSec: req.TimeoutSec, IsBenchmark: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibCPUGPUExpert.RunCalibrate(ctx, h.ID, req, h.Sink)
			publishExpertResult(h, config.ExtraKindFibCPUGPUCalibrate, out, runErr)
			return runErr
		},
	)
	if err != nil {
		writeSubmitError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}
