package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

type apiTargetInfo struct {
	ID                    runner.TargetID `json:"id"`
	Approach              string          `json:"approach"`
	Available             bool            `json:"available"`
	SkipReason            string          `json:"skip_reason,omitempty"`
	MaxSingleN            string          `json:"max_single_n"` // uint64 ASCII
	SupportsList          bool            `json:"supports_list"`
	SupportsSci           bool            `json:"supports_sci"`
	SupportsRawFIBCStdout bool            `json:"supports_raw_fibc_stdout"`
}

type apiTargetStatus struct {
	Info       apiTargetInfo         `json:"info"`
	State      discovery.TargetState `json:"state"`
	BinaryPath string                `json:"binary_path,omitempty"`
	SkipReason string                `json:"skip_reason,omitempty"`
	BuiltAt    *time.Time            `json:"built_at,omitempty"`
}

type apiEnvSnapshot struct {
	Probing            bool                        `json:"probing"`
	HostOS             string                      `json:"host_os"`
	HostArch           string                      `json:"host_arch"`
	WSLReady           bool                        `json:"wsl_ready"`
	WSLMemAvailBytes   string                      `json:"wsl_mem_avail_bytes"`
	GPU                *discovery.GPUStaticInfo    `json:"gpu"`
	Toolchains         []discovery.ToolchainStatus `json:"toolchains"`
	Targets            []apiTargetStatus           `json:"targets"`
	OracleFIBCOK       bool                        `json:"oracle_fibc_ok"`
	ZstdAvailable      bool                        `json:"zstd_available"`
	FibCPUGMPAvailable bool                        `json:"fibcpu_gmp_available"`
	ColabEnabled       bool                        `json:"colab_enabled"`
	Locks              *scheduler.LockSnapshot     `json:"locks,omitempty"`
	ProbedAt           string                      `json:"probed_at,omitempty"`
}

func (s *Server) formatEnvSnapshot(snap discovery.EnvSnapshot) apiEnvSnapshot {
	targets := make([]apiTargetStatus, 0, len(snap.Targets))
	for _, ts := range snap.Targets {
		targets = append(targets, apiTargetStatus{
			Info: apiTargetInfo{
				ID:                    ts.Info.ID,
				Approach:              ts.Info.Approach,
				Available:             ts.Info.Available,
				SkipReason:            ts.Info.SkipReason,
				MaxSingleN:            config.FormatUint64Decimal(ts.Info.MaxSingleN),
				SupportsList:          ts.Info.SupportsList,
				SupportsSci:           ts.Info.SupportsSci,
				SupportsRawFIBCStdout: ts.Info.SupportsRawFIBCStdout,
			},
			State:      ts.State,
			BinaryPath: ts.BinaryPath,
			SkipReason: ts.SkipReason,
			BuiltAt:    ts.BuiltAt,
		})
	}
	toolchains := snap.Toolchains
	if toolchains == nil {
		toolchains = []discovery.ToolchainStatus{}
	}
	var locks *scheduler.LockSnapshot
	if s.deps.Scheduler != nil {
		ls := s.deps.Scheduler.LockStatus()
		locks = &ls
	}
	probedAt := ""
	if !snap.ProbedAt.IsZero() {
		probedAt = snap.ProbedAt.UTC().Format(time.RFC3339)
	}
	wslMem := snap.WSLMemAvailBytes
	if wslMem == "" {
		wslMem = "0"
	}
	cfg := s.ConfigSnapshot()
	return apiEnvSnapshot{
		Probing:            snap.Probing,
		HostOS:             snap.HostOS,
		HostArch:           snap.HostArch,
		WSLReady:           snap.WSLReady,
		WSLMemAvailBytes:   wslMem,
		GPU:                snap.GPU,
		Toolchains:         toolchains,
		Targets:            targets,
		OracleFIBCOK:       snap.OracleFIBCOK,
		ZstdAvailable:      snap.ZstdAvailable,
		FibCPUGMPAvailable: snap.FibCPUGMPAvailable,
		ColabEnabled:       cfg.ColabEnabled,
		Locks:              locks,
		ProbedAt:           probedAt,
	}
}

func (s *Server) handleGetEnv(w http.ResponseWriter, r *http.Request) {
	if s.deps.Discovery == nil {
		writeJSON(w, http.StatusOK, s.formatEnvSnapshot(discovery.EnvSnapshot{}))
		return
	}
	writeJSON(w, http.StatusOK, s.formatEnvSnapshot(s.deps.Discovery.Snapshot()))
}

func (s *Server) handleRefreshEnv(w http.ResponseWriter, r *http.Request) {
	if s.deps.Discovery == nil {
		writeJSON(w, http.StatusOK, s.formatEnvSnapshot(discovery.EnvSnapshot{}))
		return
	}
	snap := s.deps.Discovery.Refresh(r.Context())
	writeJSON(w, http.StatusOK, s.formatEnvSnapshot(snap))
}

func (s *Server) handleGetRecords(w http.ResponseWriter, r *http.Request) {
	records := []store.RecordEntry{}
	if s.deps.Store != nil {
		if recs, err := s.deps.Store.Records(); err == nil && recs != nil {
			records = recs
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

type apiConfigView struct {
	Theme             string  `json:"theme"`
	DefaultTimeoutSec int     `json:"default_timeout_sec"`
	CPUPool           int     `json:"cpu_pool"`
	DiskQuotaBytes    string  `json:"disk_quota_bytes"` // uint64 ASCII
	ColabEnabled      bool    `json:"colab_enabled"`
	WarnCU            float64 `json:"warn_cu"`
	SoftBlockCU       float64 `json:"soft_block_cu"`
	CumulatedCU       float64 `json:"cumulated_cu"`
}

func (s *Server) currentCumulatedCU(cfg config.Config) float64 {
	if s.deps.Store == nil {
		return 0
	}
	var since time.Time
	if cfg.BudgetResetAt != "" {
		if parsed, err := time.Parse(time.RFC3339, cfg.BudgetResetAt); err == nil {
			since = parsed
		}
	}
	sum, err := s.deps.Store.CumulatedCUDelta(since)
	if err != nil {
		return 0
	}
	return sum
}

func (s *Server) formatConfigView(cfg config.Config) apiConfigView {
	return apiConfigView{
		Theme:             cfg.Theme,
		DefaultTimeoutSec: cfg.DefaultTimeoutSec,
		CPUPool:           cfg.CPUPool,
		DiskQuotaBytes:    config.FormatUint64Decimal(uint64(max(cfg.DiskQuotaBytes, 0))),
		ColabEnabled:      cfg.ColabEnabled,
		WarnCU:            cfg.WarnCU,
		SoftBlockCU:       cfg.SoftBlockCU,
		CumulatedCU:       s.currentCumulatedCU(cfg),
	}
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.formatConfigView(s.ConfigSnapshot()))
}

func (s *Server) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		Theme             *string         `json:"theme"`
		DefaultTimeoutSec *int            `json:"default_timeout_sec"`
		CPUPool           *int            `json:"cpu_pool"`
		DiskQuotaBytes    json.RawMessage `json:"disk_quota_bytes"`
		ColabEnabled      *bool           `json:"colab_enabled"`
		WarnCU            *float64        `json:"warn_cu"`
		SoftBlockCU       *float64        `json:"soft_block_cu"`
	}
	if err := decodeJSONBody(r, &patch); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrConfig, "corps JSON de configuration invalide : "+err.Error())
		return
	}

	s.cfgMu.Lock()
	next := s.cfg
	if patch.Theme != nil {
		next.Theme = *patch.Theme
	}
	if patch.DefaultTimeoutSec != nil {
		next.DefaultTimeoutSec = *patch.DefaultTimeoutSec
	}
	if patch.CPUPool != nil {
		next.CPUPool = *patch.CPUPool
	}
	if len(patch.DiskQuotaBytes) > 0 && string(patch.DiskQuotaBytes) != "null" {
		quota, err := parseInt64Flexible(patch.DiskQuotaBytes)
		if err != nil {
			s.cfgMu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, config.ErrConfig, "disk_quota_bytes invalide : "+err.Error())
			return
		}
		next.DiskQuotaBytes = quota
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

	if err := config.Validate(next); err != nil {
		s.cfgMu.Unlock()
		writeError(w, http.StatusUnprocessableEntity, config.ErrConfig, err.Error())
		return
	}
	if s.deps.ConfigPath != "" {
		if err := config.Save(s.deps.ConfigPath, next); err != nil {
			s.cfgMu.Unlock()
			writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "échec de sauvegarde config.json : "+err.Error())
			return
		}
	}
	s.cfg = next
	s.cfgMu.Unlock()

	if s.deps.Scheduler != nil {
		s.deps.Scheduler.SetCPUPool(next.CPUPool)
	}
	if s.deps.Discovery != nil {
		s.deps.Discovery.SetColabEnabled(next.ColabEnabled)
	}
	if s.colabStream != nil {
		s.colabStream.NotifyEnabledChanged(next.ColabEnabled)
	}
	writeJSON(w, http.StatusOK, s.formatConfigView(next))
}

func parseInt64Flexible(raw json.RawMessage) (int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "\"") {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, err
		}
		return strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	}
	return strconv.ParseInt(trimmed, 10, 64)
}

func (s *Server) handlePostBuilds(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.Discovery == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "ordonnanceur ou service de découverte non configuré")
		return
	}
	var req struct {
		Targets []runner.TargetID `json:"targets"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "corps JSON invalide : "+err.Error())
		return
	}
	if len(req.Targets) == 0 {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "au moins une cible à compiler est requise")
		return
	}

	targetBuilds := make([]struct {
		target runner.TargetID
		specs  []proc.CommandSpec
	}, 0, len(req.Targets))
	for _, target := range req.Targets {
		if config.IsColabTarget(target) {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, fmt.Sprintf("impossible de compiler localement la cible distante %q", target))
			return
		}
		stepSpecs, err := s.deps.Discovery.BuildCommandSpecs(target)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
			return
		}
		targetBuilds = append(targetBuilds, struct {
			target runner.TargetID
			specs  []proc.CommandSpec
		}{target: target, specs: stepSpecs})
	}

	runBuildStep := s.deps.BuildRunner
	if runBuildStep == nil {
		runBuildStep = proc.RunStreamed
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitBuild(
		config.JobRecord{
			ID:            jobID,
			Kind:          config.JobKindBuild,
			EnvProvenance: s.buildEnvProvenance("", false),
			Request:       req,
		},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			results := make([]config.TargetExecutionResult, 0, len(targetBuilds))
			for _, item := range targetBuilds {
				stepPreviews := make([]string, 0, len(item.specs))
				for _, sp := range item.specs {
					stepPreviews = append(stepPreviews, proc.RedactSecrets(strings.Join(append([]string{sp.Bin}, sp.Args...), " ")))
				}
				preview := strings.Join(stepPreviews, " ; ")
				h.Sink.Publish(h.ID, "target.started", map[string]any{
					"job_id":          h.ID,
					"target_id":       item.target,
					"command_preview": preview,
					"started_at":      time.Now().UTC().Format(time.RFC3339),
				})
				emitLog := func(stream string) func(io.Reader) error {
					return func(r io.Reader) error {
						lw := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
							h.Sink.Publish(h.ID, "target.log", map[string]any{
								"job_id":    h.ID,
								"target_id": item.target,
								"stream":    stream,
								"line":      proc.RedactSecrets(line),
								"level":     "info",
							})
						})
						_, cpErr := io.Copy(lw, r)
						lw.Flush()
						return cpErr
					}
				}
				res := config.TargetExecutionResult{
					TargetID:       item.target,
					Status:         "succeeded",
					CommandPreview: preview,
					CUDelta:        0,
				}
				var totalWallMS float64
				for _, stepSpec := range item.specs {
					execRes, runErr := runBuildStep(ctx, stepSpec, emitLog("stdout"), emitLog("stderr"))
					totalWallMS += float64(execRes.Duration.Microseconds()) / 1000.0
					res.ExitCode = execRes.ExitCode
					if runErr != nil || execRes.ExitCode != 0 || execRes.Canceled || execRes.TimedOut {
						res.Status = "failed"
						res.ErrorCode = config.ErrRuntimeIO
						if runErr != nil {
							res.ErrorMessage = runErr.Error()
						} else {
							res.ErrorMessage = fmt.Sprintf("build step %q exited with code %d", stepSpec.Bin, execRes.ExitCode)
						}
						if execRes.Canceled {
							res.Status = "canceled"
							res.ErrorCode = config.ErrCanceled
						} else if execRes.TimedOut {
							res.Status = "timed_out"
							res.ErrorCode = config.ErrTimeout
						}
						break
					}
				}
				res.WallMS = totalWallMS
				results = append(results, res)
				h.Sink.Publish(h.ID, "target.completed", res)
			}
			h.SetResults(results, nil, 0)
			_ = s.deps.Discovery.Refresh(ctx)
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, scheduler.ErrLockBusy) {
			writeError(w, http.StatusConflict, config.ErrLockBusy, "une compilation est déjà en cours (buildMu occupé)")
			return
		}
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

func (s *Server) handleGetGitRefs(w http.ResponseWriter, r *http.Request) {
	repoRoot := s.deps.Options.RepoRoot
	if repoRoot == "" && s.deps.Discovery != nil {
		repoRoot = s.deps.Discovery.RepoRoot()
	}
	if repoRoot == "" {
		writeJSON(w, http.StatusOK, map[string]any{"refs": []discovery.GitRefEntry{}})
		return
	}
	refs, err := discovery.ListGitRefs(r.Context(), repoRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, "échec lecture git refs : "+err.Error())
		return
	}
	if refs == nil {
		refs = []discovery.GitRefEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"refs": refs})
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	lr := io.LimitReader(r.Body, 4<<20) // 4 MiB cap for JSON control requests
	dec := json.NewDecoder(lr)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}
