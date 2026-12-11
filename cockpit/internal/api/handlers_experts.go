package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters/suites"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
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
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{
			ID:      jobID,
			Kind:    config.JobKindCalibrate,
			Request: req,
		},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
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

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileID))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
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
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindBench, Request: req},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunBench(ctx, h.ID, req, h.Sink)
			if out != nil {
				h.Sink.Publish(h.ID, "target.completed", out)
			}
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
	if len(req.Langs) < 2 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "au moins 2 langages requis pour differentiel.ts")
		return
	}
	for _, dim := range req.Dimensions {
		if dim == "descripteurs" && runtime.GOOS == "windows" {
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
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindDifferentiel, Request: req},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunDifferentiel(ctx, h.ID, req, h.Sink)
			if out != nil {
				h.Sink.Publish(h.ID, "target.completed", out)
			}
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

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{ID: jobID, Kind: config.JobKindEchelle, Request: req},
		scheduler.LockSet{HeavyRAM: true, CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.FibPolyRunner.RunEchelle(ctx, h.ID, req, h.Sink)
			if out != nil {
				h.Sink.Publish(h.ID, "target.completed", out)
			}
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
		config.JobRecord{ID: jobID, Kind: config.JobKindSuite, Request: req},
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
		config.JobRecord{ID: jobID, Kind: config.JobKindIdentities, Request: req},
		locks,
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, runErr := s.deps.IdentitiesRunner.RunCheck(ctx, h.ID, req, h.Sink)
			if out != nil {
				h.Sink.Publish(h.ID, "target.completed", out)
			}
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
