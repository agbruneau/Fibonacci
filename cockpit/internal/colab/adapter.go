package colab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// Sentinel errors for Google Colab adapter operations.
var (
	ErrColabDisabled    = errors.New("google colab is disabled")
	ErrColabAuth        = errors.New("google colab authentication error")
	ErrColabRateLimit   = errors.New("google colab rate limit or active GPU conflict")
	ErrColabBudget      = errors.New("google colab CU budget exceeded")
	ErrStopAllRemaining = errors.New("colab sessions remain active after stop-all")
	ErrBinaryMissing    = errors.New("fibgpu binary missing")
)

var (
	reMaxSupportedN = regexp.MustCompile(`max_supported_n=([0-9]+)`)
	reRequestedVRAM = regexp.MustCompile(`requested_bytes=([0-9]+)`)
)

// EventSink receives real-time job SSE events (structurally matches scheduler.EventSink and api.SSEHub).
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// CommandRunner matches proc.RunStreamed for deterministic unit testing without real Colab calls (0 CU).
type CommandRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// ColabError is a structured error carrying normalized cockpit ErrorCode, HTTP status, and optional StopAll payload.
type ColabError struct {
	Code          config.ErrorCode
	HTTPStatus    int
	Message       string
	StderrTail    string
	MaxSupportedN string
	StopAll       *StopAllResponse
	Err           error
}

func (e *ColabError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.Code)
}

func (e *ColabError) Unwrap() error {
	return e.Err
}

// DoctorCheck represents one diagnostic check from `fibgpu colab doctor --json`.
type DoctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// DoctorResponse represents the normalized output of `fibgpu colab doctor [--check-mcp] --json`.
type DoctorResponse struct {
	OK     bool          `json:"ok"`
	Checks []DoctorCheck `json:"checks"`
}

// StatusResponse represents the normalized output of `fibgpu colab status --json`.
type StatusResponse struct {
	Sessions []ColabSession `json:"sessions"`
}

// UsageResponse represents the normalized output of `fibgpu colab usage --json`.
type UsageResponse struct {
	CUBalance         float64 `json:"cu_balance"`
	CURatePerHour     float64 `json:"cu_rate_per_hour,omitempty"`
	ActiveAssignments int     `json:"active_assignments,omitempty"`
}

// StopAllResponse represents the normalized output of `fibgpu colab stop-all --yes --json`.
type StopAllResponse struct {
	Stopped   []string `json:"stopped"`
	Remaining []string `json:"remaining"`
}

// BenchRequest describes a Google Colab `fibgpu bench --target colab` invocation.
type BenchRequest struct {
	TargetID   runner.TargetID       `json:"target_id"`
	Scales     []string              `json:"scales"`
	Warmup     int                   `json:"warmup"`
	Runs       int                   `json:"runs"`
	FibGPU     *config.FibGPUOptions `json:"fibgpu,omitempty"`
	TimeoutSec int                   `json:"timeout_sec,omitempty"`
	GitCommit  string                `json:"git_commit,omitempty"`
	GitDirty   bool                  `json:"git_dirty,omitempty"`
}

// BenchOutput holds the converted BenchmarkCampaignResult plus Colab CU billing deltas.
type BenchOutput struct {
	Campaign       config.BenchmarkCampaignResult `json:"campaign"`
	CUBefore       *float64                       `json:"cu_before,omitempty"`
	CUAfter        *float64                       `json:"cu_after,omitempty"`
	CUDelta        float64                        `json:"cu_delta"`
	CommandPreview string                         `json:"command_preview"`
}

// ServiceOptions configures an isolated Google Colab adapter Service (ADR-C04).
type ServiceOptions struct {
	RepoRoot        string
	FibGPUBin       string
	ColabConfigPath string // server-side only; NEVER populated from HTTP requests (SEC-FS-01)
	Runner          CommandRunner
	Sessions        *SessionMonitor
	Budget          *BudgetGuard
}

// Service invokes the native FibGPU binary strictly for opt-in Google Colab operations,
// completely isolated from tests/runner (ADR-C04).
type Service struct {
	repoRoot        string
	fibgpuBin       string
	colabConfigPath string
	runner          CommandRunner
	sessions        *SessionMonitor
	budget          *BudgetGuard
}

// NewService constructs a Colab Service resolving the native FibGPU binary under repoRoot.
func NewService(repoRoot, colabConfigPath string) *Service {
	return NewServiceWithOptions(ServiceOptions{
		RepoRoot:        repoRoot,
		ColabConfigPath: colabConfigPath,
	})
}

// NewServiceWithOptions constructs a Colab Service with explicit options (and optional stub runner for tests).
func NewServiceWithOptions(opts ServiceOptions) *Service {
	bin := strings.TrimSpace(opts.FibGPUBin)
	if bin == "" && opts.RepoRoot != "" {
		name := "fibgpu"
		if runtime.GOOS == "windows" {
			name = "fibgpu.exe"
		}
		bin = filepath.Join(opts.RepoRoot, "FibGPU", "build", name)
	}
	runFn := opts.Runner
	if runFn == nil {
		runFn = proc.RunStreamed
	}
	sessions := opts.Sessions
	if sessions == nil {
		sessions = NewSessionMonitor()
	}
	budget := opts.Budget
	if budget == nil {
		budget = NewBudgetGuard()
	}
	return &Service{
		repoRoot:        opts.RepoRoot,
		fibgpuBin:       bin,
		colabConfigPath: strings.TrimSpace(opts.ColabConfigPath),
		runner:          runFn,
		sessions:        sessions,
		budget:          budget,
	}
}

// BinaryPath returns the native fibgpu executable path used by this adapter.
func (s *Service) BinaryPath() string {
	return s.fibgpuBin
}

// Sessions returns the SessionMonitor tracking --keep sessions and proxy expiry warnings.
func (s *Service) Sessions() *SessionMonitor {
	return s.sessions
}

// Budget returns the BudgetGuard enforcing 25/30 CU thresholds and low-balance alerts.
func (s *Service) Budget() *BudgetGuard {
	return s.budget
}

// DetectEXT024 reports whether stderr matches Google Colab ADC/OAuth authentication traps
// (K13, RF-BE-10), covering both raw google-colab-cli messages emitted on exit 0 and
// normalized ADC/token errors emitted by fibgpu.
func DetectEXT024(stderr string) bool {
	low := strings.ToLower(stderr)
	return strings.Contains(low, "no valid default credentials found") ||
		strings.Contains(low, "could not find default credentials") ||
		(strings.Contains(low, "application default credentials") && strings.Contains(low, "not found")) ||
		strings.Contains(low, "missing valid adc credentials") ||
		strings.Contains(low, "failed to refresh credentials") ||
		strings.Contains(low, "invalid_grant") ||
		strings.Contains(low, "invalid_token") ||
		strings.Contains(low, "runtime-proxy token is invalid")
}

// isAuthFailureStderr reports whether stderr from a failed fibgpu colab invocation
// indicates an authentication/authorization or ADC scope failure (ERR_COLAB_AUTH / HTTP 401).
func isAuthFailureStderr(stderr string) bool {
	if DetectEXT024(stderr) {
		return true
	}
	low := strings.ToLower(stderr)
	return strings.Contains(low, "auth failure") ||
		strings.Contains(low, "http 401") ||
		strings.Contains(low, "status 401") ||
		strings.Contains(low, "http 403") ||
		strings.Contains(low, "status 403") ||
		(strings.Contains(low, "colab doctor preflight failed:") && strings.Contains(low, "adc_scopes")) ||
		(strings.Contains(low, "auth") && strings.Contains(low, "credential"))
}

// Doctor executes `fibgpu colab doctor [--check-mcp] --json` and returns structured check results
// even when fibgpu exits with code 4 on failed checks.
func (s *Service) Doctor(ctx context.Context, checkMCP bool) (DoctorResponse, error) {
	if s.fibgpuBin == "" {
		return DoctorResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "doctor", "--json"}
	if checkMCP {
		args = append(args, "--check-mcp")
	}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSON(ctx, args)
	if DetectEXT024(res.StderrTail) && len(bytes.TrimSpace(stdout)) == 0 {
		return DoctorResponse{}, authColabError(res.StderrTail)
	}

	var raw struct {
		Checks []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		} `json:"checks"`
	}
	if len(bytes.TrimSpace(stdout)) > 0 && json.Unmarshal(stdout, &raw) == nil {
		checks := make([]DoctorCheck, 0, len(raw.Checks))
		allOK := true
		for _, c := range raw.Checks {
			name := c.Name
			if name == "" {
				name = c.ID
			}
			if !c.OK {
				allOK = false
			}
			checks = append(checks, DoctorCheck{
				Name:   name,
				OK:     c.OK,
				Detail: c.Detail,
			})
		}
		return DoctorResponse{OK: allOK, Checks: checks}, nil
	}

	if err != nil {
		return DoctorResponse{}, mapCommandError(ctx, res, err)
	}
	return DoctorResponse{}, &ColabError{
		Code:       config.ErrRuntimeIO,
		HTTPStatus: http.StatusInternalServerError,
		Message:    "réponse JSON fibgpu colab doctor invalide",
		StderrTail: res.StderrTail,
	}
}

// Status executes `fibgpu colab status --json`, catches EXT-02.4 on exit 0 (K13),
// and enriches sessions with AgeSec and ProxyWarning (>= 50 min).
func (s *Service) Status(ctx context.Context) (StatusResponse, error) {
	if s.fibgpuBin == "" {
		return StatusResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "status", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSON(ctx, args)
	if DetectEXT024(res.StderrTail) {
		return StatusResponse{}, authColabError(res.StderrTail)
	}
	if err != nil {
		return StatusResponse{}, mapCommandError(ctx, res, err)
	}

	var raw struct {
		Sessions []ColabSession `json:"sessions"`
	}
	if uErr := json.Unmarshal(stdout, &raw); uErr != nil {
		return StatusResponse{}, &ColabError{
			Code:       config.ErrRuntimeIO,
			HTTPStatus: http.StatusInternalServerError,
			Message:    fmt.Sprintf("décodage JSON colab status: %v", uErr),
			StderrTail: res.StderrTail,
			Err:        uErr,
		}
	}

	enriched := s.sessions.SyncFromStatus(raw.Sessions)
	if enriched == nil {
		enriched = []ColabSession{}
	}
	return StatusResponse{Sessions: enriched}, nil
}

// Usage executes `fibgpu colab usage --json` and catches EXT-02.4 on exit 0 (K13).
func (s *Service) Usage(ctx context.Context) (UsageResponse, error) {
	if s.fibgpuBin == "" {
		return UsageResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "usage", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSON(ctx, args)
	if DetectEXT024(res.StderrTail) {
		return UsageResponse{}, authColabError(res.StderrTail)
	}
	if err != nil {
		return UsageResponse{}, mapCommandError(ctx, res, err)
	}

	var out UsageResponse
	if uErr := json.Unmarshal(stdout, &out); uErr != nil {
		return UsageResponse{}, &ColabError{
			Code:       config.ErrRuntimeIO,
			HTTPStatus: http.StatusInternalServerError,
			Message:    fmt.Sprintf("décodage JSON colab usage: %v", uErr),
			StderrTail: res.StderrTail,
			Err:        uErr,
		}
	}
	return out, nil
}

// StopAll executes `fibgpu colab stop-all --yes --json` (always passing --yes, K13).
// When fibgpu exits 4 with remaining active sessions, returns the parsed StopAllResponse
// alongside a ColabError (HTTPStatus 409) wrapping ErrStopAllRemaining (RF-BE-10, AC-12).
func (s *Service) StopAll(ctx context.Context) (StopAllResponse, error) {
	if s.fibgpuBin == "" {
		return StopAllResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "stop-all", "--yes", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSON(ctx, args)
	if DetectEXT024(res.StderrTail) && len(bytes.TrimSpace(stdout)) == 0 {
		return StopAllResponse{}, authColabError(res.StderrTail)
	}

	var out StopAllResponse
	parsed := len(bytes.TrimSpace(stdout)) > 0 && json.Unmarshal(stdout, &out) == nil
	if parsed {
		if out.Stopped == nil {
			out.Stopped = []string{}
		}
		if out.Remaining == nil {
			out.Remaining = []string{}
		}
		for _, name := range out.Stopped {
			s.sessions.Untrack(name)
		}
	}

	if parsed && len(out.Remaining) > 0 {
		respCopy := out
		return out, &ColabError{
			Code:       config.ErrRuntimeIO,
			HTTPStatus: http.StatusConflict,
			Message:    fmt.Sprintf("%d session(s) Colab restante(s) après stop-all", len(out.Remaining)),
			StderrTail: res.StderrTail,
			StopAll:    &respCopy,
			Err:        ErrStopAllRemaining,
		}
	}

	if err != nil {
		return out, mapCommandError(ctx, res, err)
	}
	if !parsed {
		return StopAllResponse{}, &ColabError{
			Code:       config.ErrRuntimeIO,
			HTTPStatus: http.StatusInternalServerError,
			Message:    "réponse JSON fibgpu colab stop-all invalide",
			StderrTail: res.StderrTail,
		}
	}

	s.sessions.Clear()
	return out, nil
}

// Run executes `fibgpu run --target colab ... --json` with a 30 s grace period for SessionGuard.Close().
func (s *Service) Run(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	exportPath string,
	sink EventSink,
) (config.TargetExecutionResult, error) {
	if s.fibgpuBin == "" {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           config.JobStateFailed,
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     "binaire fibgpu introuvable",
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}, ErrBinaryMissing
	}

	engine, err := colabTargetToEngine(target)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       config.JobStateFailed,
			ErrorCode:    config.ErrUsage,
			ErrorMessage: err.Error(),
			ExitCode:     2,
		}, err
	}

	if req.FibGPU == nil || req.FibGPU.Colab == nil || !req.FibGPU.Colab.ConfirmedCUOptIn {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           config.JobStateFailed,
			ErrorCode:        config.ErrColabDisabled,
			ErrorMessage:     "opt-in Colab explicite (confirmed_cu_optin) requis",
			ExitCode:         2,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabOptIn},
		}, ErrColabDisabled
	}

	colabOpts := req.FibGPU.Colab
	if !isValidColabAccelerator(colabOpts.Accelerator) {
		msg := fmt.Sprintf("accélérateur Colab invalide %q", colabOpts.Accelerator)
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       config.JobStateFailed,
			ErrorCode:    config.ErrUsage,
			ErrorMessage: msg,
			ExitCode:     2,
		}, errors.New(msg)
	}
	if colabOpts.Session != "" {
		if vErr := preflight.ValidateSessionName(colabOpts.Session); vErr != nil {
			return config.TargetExecutionResult{
				TargetID:     target,
				Status:       config.JobStateFailed,
				ErrorCode:    config.ErrUsage,
				ErrorMessage: vErr.Error(),
				ExitCode:     2,
			}, vErr
		}
	}
	if _, nErr := preflight.ParseUint64Strict(req.N); nErr != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       config.JobStateFailed,
			ErrorCode:    config.ErrUsage,
			ErrorMessage: nErr.Error(),
			ExitCode:     2,
		}, nErr
	}

	args := []string{
		"run",
		"--target", "colab",
		"--engine", engine,
		"--accelerator", colabOpts.Accelerator,
		"--json",
	}
	if req.Precision > 0 {
		args = append(args, "--precision", strconv.Itoa(req.Precision))
	}
	if req.FibGPU.Threads != nil && engine == "cpu-flint" {
		args = append(args, "--threads", strconv.Itoa(*req.FibGPU.Threads))
	}
	if req.FibGPU.AllowSlowFP64 && engine == "cuda-cufft" {
		args = append(args, "--allow-slow-fp64")
	}
	if req.FibGPU.NoFibCPU {
		args = append(args, "--no-fibcpu")
	}
	if colabOpts.HighMem {
		args = append(args, "--high-mem")
	}
	if colabOpts.Session != "" {
		args = append(args, "--session", colabOpts.Session)
	}
	if colabOpts.Keep {
		args = append(args, "--keep")
	}
	if colabOpts.RemoteBuild && engine != "cpu-flint" {
		args = append(args, "--remote-build")
	}
	if exportPath != "" {
		args = append(args, "--export-bin", exportPath)
		if req.ExportZstd {
			args = append(args, "--zstd")
		}
	}
	if req.TimeoutSec > 0 {
		args = append(args, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}
	// Server-side --colab-config only (SEC-FS-01: never from HTTP request).
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}
	args = append(args, req.N)

	preview := formatCommandPreview(s.fibgpuBin, args)
	spec := proc.CommandSpec{
		Bin:         s.fibgpuBin,
		Args:        args,
		Dir:         s.workDir(),
		IsWSL:       false, // Native binary only for Colab (K01/Q05).
		GracePeriod: proc.DefaultColabGracePeriod,
	}

	var stdoutBuf bytes.Buffer
	lineWriter := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		if sink != nil {
			sink.Publish(jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": target,
				"stream":    "stderr",
				"line":      proc.RedactSecrets(line),
				"level":     "info",
			})
		}
	})

	execRes, runErr := s.runner(
		ctx,
		spec,
		func(r io.Reader) error {
			_, err := io.Copy(&stdoutBuf, io.LimitReader(r, 1<<20))
			return err
		},
		func(r io.Reader) error {
			_, err := io.Copy(lineWriter, r)
			lineWriter.Flush()
			return err
		},
	)

	if colabOpts.Keep && colabOpts.Session != "" && runErr == nil && execRes.ExitCode == 0 {
		s.sessions.TrackKeep(colabOpts.Session, colabOpts.Accelerator)
	}

	if DetectEXT024(execRes.StderrTail) {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           config.JobStateFailed,
			ErrorCode:        config.ErrColabAuth,
			ErrorMessage:     "identifiants ADC Google Colab absents ou expirés (EXT-02.4)",
			ExitCode:         execRes.ExitCode,
			CommandPreview:   preview,
			WallMS:           float64(execRes.Duration.Milliseconds()),
			SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabDoctor},
			StderrExcerpt:    buildColabStderrExcerpt(execRes.StderrTail),
		}, authColabError(execRes.StderrTail)
	}

	if runErr != nil || execRes.ExitCode != 0 {
		code, status, maxSuppN, msg, actions := classifyColabRunFailure(ctx, engine, execRes, runErr)
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           status,
			ErrorCode:        code,
			ErrorMessage:     msg,
			ExitCode:         execRes.ExitCode,
			CommandPreview:   preview,
			WallMS:           float64(execRes.Duration.Milliseconds()),
			MaxSupportedN:    maxSuppN,
			SuggestedActions: actions,
			StderrExcerpt:    buildColabStderrExcerpt(execRes.StderrTail),
		}, nil
	}

	var parsed struct {
		N                    uint64   `json:"n"`
		Bitlen               uint64   `json:"bitlen"`
		NumLimbs             uint64   `json:"num_limbs"`
		SHA256               string   `json:"sha256"`
		Sci                  string   `json:"sci"`
		MaxROE               *float64 `json:"max_roe"`
		Verified             bool     `json:"verified"`
		ChallengePrimesCount int      `json:"challenge_primes_count"`
		CassiniOK            bool     `json:"cassini_ok"`
		DoublingOK           bool     `json:"doubling_ok"`
		FibCPUCrossCheck     *bool    `json:"fibcpu_cross_check"`
		ComputeMS            float64  `json:"compute_ms"`
		VerifyMS             float64  `json:"verify_ms"`
		WallMS               float64  `json:"wall_ms"`
		CUDelta              float64  `json:"cu_delta"`
	}
	if err := json.Unmarshal(stdoutBuf.Bytes(), &parsed); err != nil {
		return config.TargetExecutionResult{
			TargetID:       target,
			Status:         config.JobStateFailed,
			ErrorCode:      config.ErrRuntimeIO,
			ErrorMessage:   fmt.Sprintf("décodage JSON fibgpu run colab: %v", err),
			ExitCode:       execRes.ExitCode,
			CommandPreview: preview,
			WallMS:         float64(execRes.Duration.Milliseconds()),
		}, err
	}

	computeMS := parsed.ComputeMS
	verifyMS := parsed.VerifyMS
	wallMS := parsed.WallMS
	if wallMS <= 0 {
		wallMS = float64(execRes.Duration.Milliseconds())
	}
	cassini := parsed.CassiniOK
	doubling := parsed.DoublingOK

	status := config.JobStateSucceeded
	var errCode config.ErrorCode
	if !parsed.Verified {
		status = config.JobStateVerifyFailed
		errCode = config.ErrVerifyFailed
	}

	var exportFileID string
	if exportPath != "" {
		if info, statErr := os.Stat(exportPath); statErr == nil && !info.IsDir() {
			exportFileID = filepath.Base(exportPath)
		}
	}

	return config.TargetExecutionResult{
		TargetID:       target,
		Status:         status,
		ErrorCode:      errCode,
		ExitCode:       execRes.ExitCode,
		CommandPreview: preview,
		ComputeMS:      &computeMS,
		VerifyMS:       &verifyMS,
		WallMS:         wallMS,
		Bitlen:         config.FormatUint64Decimal(parsed.Bitlen),
		NumLimbs:       config.FormatUint64Decimal(parsed.NumLimbs),
		SHA256:         parsed.SHA256,
		Sci:            parsed.Sci,
		MaxROE:         parsed.MaxROE,
		Proof: &config.ProofSummary{
			Verified:             parsed.Verified,
			ChallengePrimesCount: parsed.ChallengePrimesCount,
			BinetOK:              parsed.Verified,
			CassiniOK:            &cassini,
			DoublingOK:           &doubling,
			FibCPUCrossCheck:     parsed.FibCPUCrossCheck,
		},
		CUDelta:      parsed.CUDelta,
		ExportFileID: exportFileID,
	}, nil
}

// Bench executes `fibgpu bench --target colab ... --json` and converts JSON v2 into BenchmarkCampaignResult.
func (s *Service) Bench(ctx context.Context, jobID string, req BenchRequest, sink EventSink) (BenchOutput, error) {
	if s.fibgpuBin == "" {
		return BenchOutput{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	engine, err := colabTargetToEngine(req.TargetID)
	if err != nil {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: err.Error(), Err: err}
	}
	if req.FibGPU == nil || req.FibGPU.Colab == nil || !req.FibGPU.Colab.ConfirmedCUOptIn {
		return BenchOutput{}, &ColabError{Code: config.ErrColabDisabled, HTTPStatus: http.StatusForbidden, Message: "opt-in Colab explicite requis", Err: ErrColabDisabled}
	}
	colabOpts := req.FibGPU.Colab
	if !isValidColabAccelerator(colabOpts.Accelerator) {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("accélérateur Colab invalide %q", colabOpts.Accelerator)}
	}
	if colabOpts.Session != "" {
		if vErr := preflight.ValidateSessionName(colabOpts.Session); vErr != nil {
			return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: vErr.Error(), Err: vErr}
		}
	}
	if req.FibGPU.Threads != nil {
		if engine != "cpu-flint" {
			return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--threads est réservé au moteur cpu-flint"}
		}
		if *req.FibGPU.Threads < 1 {
			return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "fibgpu.threads doit être >= 1"}
		}
	}
	if req.FibGPU.AllowSlowFP64 && engine != "cuda-cufft" {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--allow-slow-fp64 est réservé au moteur cuda-cufft"}
	}
	if colabOpts.Accelerator == "cpu" && (engine == "cuda-ntt" || engine == "cuda-cufft") {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "les moteurs CUDA (cuda-ntt/cuda-cufft) sont incompatibles avec --accelerator cpu"}
	}
	if colabOpts.RemoteBuild && engine == "cpu-flint" {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--remote-build est interdit avec le moteur cpu-flint (CUDA uniquement)"}
	}
	if engine == "cuda-cufft" && (colabOpts.Accelerator == "T4" || colabOpts.Accelerator == "L4" || colabOpts.Accelerator == "G4") && !req.FibGPU.AllowSlowFP64 {
		return BenchOutput{}, &ColabError{Code: config.ErrSlowFP64, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("cuda-cufft sur Colab %s exige --allow-slow-fp64 (ratio FP64 > 8)", colabOpts.Accelerator)}
	}
	if len(req.Scales) == 0 {
		return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "au moins une échelle N est requise"}
	}
	for _, sc := range req.Scales {
		if _, nErr := preflight.ParseUint64Strict(sc); nErr != nil {
			return BenchOutput{}, &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: nErr.Error(), Err: nErr}
		}
	}

	warmup := req.Warmup
	if warmup < 0 {
		warmup = 1
	}
	runs := req.Runs
	if runs <= 0 {
		runs = 5
	}

	args := []string{
		"bench",
		"--target", "colab",
		"--engine", engine,
		"--accelerator", colabOpts.Accelerator,
		"--warmup", strconv.Itoa(warmup),
		"--runs", strconv.Itoa(runs),
		"--json",
	}
	if req.FibGPU.Threads != nil && engine == "cpu-flint" {
		args = append(args, "--threads", strconv.Itoa(*req.FibGPU.Threads))
	}
	if req.FibGPU.AllowSlowFP64 && engine == "cuda-cufft" {
		args = append(args, "--allow-slow-fp64")
	}
	if req.FibGPU.NoFibCPU {
		args = append(args, "--no-fibcpu")
	}
	if colabOpts.HighMem {
		args = append(args, "--high-mem")
	}
	if colabOpts.Session != "" {
		args = append(args, "--session", colabOpts.Session)
	}
	if colabOpts.Keep {
		args = append(args, "--keep")
	}
	if colabOpts.RemoteBuild && engine != "cpu-flint" {
		args = append(args, "--remote-build")
	}
	if req.TimeoutSec > 0 {
		args = append(args, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}
	args = append(args, req.Scales...)

	preview := formatCommandPreview(s.fibgpuBin, args)
	spec := proc.CommandSpec{
		Bin:         s.fibgpuBin,
		Args:        args,
		Dir:         s.workDir(),
		IsWSL:       false,
		GracePeriod: proc.DefaultColabGracePeriod,
	}

	var stdoutBuf bytes.Buffer
	lineWriter := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		if sink != nil {
			sink.Publish(jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": req.TargetID,
				"stream":    "stderr",
				"line":      proc.RedactSecrets(line),
				"level":     "info",
			})
		}
	})

	execRes, runErr := s.runner(
		ctx,
		spec,
		func(r io.Reader) error {
			_, err := io.Copy(&stdoutBuf, io.LimitReader(r, 4<<20))
			return err
		},
		func(r io.Reader) error {
			_, err := io.Copy(lineWriter, r)
			lineWriter.Flush()
			return err
		},
	)

	if DetectEXT024(execRes.StderrTail) {
		return BenchOutput{CommandPreview: preview}, authColabError(execRes.StderrTail)
	}
	if runErr != nil || execRes.ExitCode != 0 {
		return BenchOutput{CommandPreview: preview}, mapCommandError(ctx, execRes, runErr)
	}

	if colabOpts.Keep && colabOpts.Session != "" {
		s.sessions.TrackKeep(colabOpts.Session, colabOpts.Accelerator)
	}

	var raw struct {
		Warmup   int      `json:"warmup"`
		Runs     int      `json:"runs"`
		CUBefore *float64 `json:"cu_before"`
		CUAfter  *float64 `json:"cu_after"`
		CUDelta  float64  `json:"cu_delta"`
		Results  []struct {
			N         uint64               `json:"n"`
			Verified  bool                 `json:"verified"`
			ComputeMS config.DurationStats `json:"compute_ms"`
			WallMS    config.DurationStats `json:"wall_ms"`
		} `json:"results"`
	}
	if uErr := json.Unmarshal(stdoutBuf.Bytes(), &raw); uErr != nil {
		return BenchOutput{CommandPreview: preview}, &ColabError{
			Code:       config.ErrRuntimeIO,
			HTTPStatus: http.StatusInternalServerError,
			Message:    fmt.Sprintf("décodage JSON fibgpu bench colab: %v", uErr),
			StderrTail: execRes.StderrTail,
			Err:        uErr,
		}
	}

	totalCU := raw.CUDelta
	if totalCU <= 0 && raw.CUBefore != nil && raw.CUAfter != nil && *raw.CUBefore > *raw.CUAfter {
		totalCU = *raw.CUBefore - *raw.CUAfter
	}
	perScaleCU := 0.0
	if len(raw.Results) > 0 && totalCU > 0 {
		perScaleCU = totalCU / float64(len(raw.Results))
	}

	scales := make([]config.BenchmarkScaleResult, 0, len(raw.Results))
	for _, entry := range raw.Results {
		comp := entry.ComputeMS
		scales = append(scales, config.BenchmarkScaleResult{
			N: config.FormatUint64Decimal(entry.N),
			Entries: []config.BenchmarkEntryResult{
				{
					TargetID:  req.TargetID,
					ComputeMS: &comp,
					WallMS:    entry.WallMS,
					CUDelta:   perScaleCU,
				},
			},
		})
	}

	return BenchOutput{
		Campaign: config.BenchmarkCampaignResult{
			JobID:     jobID,
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
			GitCommit: req.GitCommit,
			GitDirty:  req.GitDirty,
			Warmup:    raw.Warmup,
			Runs:      raw.Runs,
			Scales:    scales,
		},
		CUBefore:       raw.CUBefore,
		CUAfter:        raw.CUAfter,
		CUDelta:        totalCU,
		CommandPreview: preview,
	}, nil
}

func (s *Service) execJSON(ctx context.Context, args []string) ([]byte, proc.ExecResult, error) {
	spec := proc.CommandSpec{
		Bin:         s.fibgpuBin,
		Args:        args,
		Dir:         s.workDir(),
		IsWSL:       false,
		GracePeriod: proc.DefaultColabGracePeriod,
	}

	var stdoutBuf bytes.Buffer
	res, err := s.runner(
		ctx,
		spec,
		func(r io.Reader) error {
			_, cpErr := io.Copy(&stdoutBuf, io.LimitReader(r, 1<<20))
			return cpErr
		},
		nil,
	)
	return stdoutBuf.Bytes(), res, err
}

func (s *Service) workDir() string {
	if s.repoRoot == "" {
		return ""
	}
	return filepath.Join(s.repoRoot, "FibGPU")
}

func authColabError(stderr string) *ColabError {
	msg := "authentification Google Colab invalide ou expirée (ADC / EXT-02.4)"
	if detail := firstErrorLine(stderr, ""); detail != "" {
		msg = msg + " : " + detail
	}
	return &ColabError{
		Code:       config.ErrColabAuth,
		HTTPStatus: http.StatusUnauthorized,
		Message:    msg,
		StderrTail: stderr,
		Err:        ErrColabAuth,
	}
}

func mapCommandError(ctx context.Context, res proc.ExecResult, err error) *ColabError {
	if isAuthFailureStderr(res.StderrTail) {
		return authColabError(res.StderrTail)
	}
	low := strings.ToLower(res.StderrTail)
	if isRateLimitStderr(low) {
		return &ColabError{
			Code:       config.ErrColabRateLimit,
			HTTPStatus: http.StatusTooManyRequests,
			Message:    "limite de quota/concurrence Colab atteinte (HTTP 412/429/503)",
			StderrTail: res.StderrTail,
			Err:        ErrColabRateLimit,
		}
	}
	if res.Canceled || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || res.ExitCode == 130 {
		return &ColabError{
			Code:       config.ErrCanceled,
			HTTPStatus: http.StatusRequestTimeout,
			Message:    "commande Colab annulée",
			StderrTail: res.StderrTail,
			Err:        err,
		}
	}
	if res.TimedOut || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || res.ExitCode == 5 {
		return &ColabError{
			Code:       config.ErrTimeout,
			HTTPStatus: http.StatusGatewayTimeout,
			Message:    "délai dépassé pour la commande Colab",
			StderrTail: res.StderrTail,
			Err:        err,
		}
	}
	if res.ExitCode == 2 {
		return &ColabError{
			Code:       config.ErrUsage,
			HTTPStatus: http.StatusUnprocessableEntity,
			Message:    firstErrorLine(res.StderrTail, "erreur d'usage fibgpu colab"),
			StderrTail: res.StderrTail,
			Err:        err,
		}
	}
	return &ColabError{
		Code:       config.ErrRuntimeIO,
		HTTPStatus: http.StatusInternalServerError,
		Message:    firstErrorLine(res.StderrTail, "échec d'exécution fibgpu colab"),
		StderrTail: res.StderrTail,
		Err:        err,
	}
}

func buildColabStderrExcerpt(stderr string) string {
	cleaned := proc.RedactSecrets(strings.TrimSpace(stderr))
	const maxBytes = 1024
	if len(cleaned) <= maxBytes {
		return cleaned
	}
	trimmed := cleaned[len(cleaned)-maxBytes:]
	for len(trimmed) > 0 && !utf8.ValidString(trimmed) {
		trimmed = trimmed[1:]
	}
	return trimmed
}

func classifyColabRunFailure(ctx context.Context, engine string, res proc.ExecResult, err error) (code config.ErrorCode, status string, maxSupportedN string, msg string, actions []config.ErrorActionID) {
	if res.Canceled || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || res.ExitCode == 130 {
		return config.ErrCanceled, config.JobStateCanceled, "", "exécution Colab annulée", nil
	}
	if res.TimedOut || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || res.ExitCode == 5 {
		return config.ErrTimeout, config.JobStateTimedOut, "", "délai dépassé sur Colab", []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN}
	}
	if res.ExitCode == 3 {
		return config.ErrVerifyFailed, config.JobStateVerifyFailed, "", firstErrorLine(res.StderrTail, "échec de vérification Colab"), nil
	}

	low := strings.ToLower(res.StderrTail)
	if isAuthFailureStderr(res.StderrTail) {
		return config.ErrColabAuth, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "erreur d'authentification Google Colab"), []config.ErrorActionID{config.ErrorActionOpenColabDoctor}
	}
	if isRateLimitStderr(low) {
		return config.ErrColabRateLimit, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "limite de sessions GPU Colab atteinte (412/429/503)"), []config.ErrorActionID{config.ErrorActionColabStopAll}
	}
	if strings.Contains(low, "allow-slow-fp64") {
		return config.ErrSlowFP64, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "FP64 lent : --allow-slow-fp64 requis"), []config.ErrorActionID{config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT}
	}
	// K15 differentiated OOM handling: only cuda-ntt emits max_supported_n=.
	if engine == "cuda-ntt" {
		if m := reMaxSupportedN.FindStringSubmatch(res.StderrTail); len(m) == 2 {
			return config.ErrPreflightVRAM, config.JobStateFailed, m[1], firstErrorLine(res.StderrTail, "VRAM GPU insuffisante (cuda-ntt)"), []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN, config.ErrorActionUseLargerColabGPU}
		}
	}
	if reRequestedVRAM.MatchString(res.StderrTail) || strings.Contains(low, "vram") || strings.Contains(low, "out of memory") {
		return config.ErrPreflightVRAM, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "VRAM GPU insuffisante"), []config.ErrorActionID{config.ErrorActionSwitchCudaNTT, config.ErrorActionUseLargerColabGPU}
	}
	if strings.Contains(low, "memavail") || strings.Contains(low, "ram") {
		return config.ErrPreflightRAM, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "RAM VM insuffisante"), []config.ErrorActionID{config.ErrorActionReduceN, config.ErrorActionAdjustThreads}
	}
	if res.ExitCode == 2 {
		return config.ErrUsage, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "erreur d'usage fibgpu"), nil
	}
	fallback := "échec d'exécution fibgpu colab"
	if err != nil {
		fallback = err.Error()
	}
	return config.ErrRuntimeIO, config.JobStateFailed, "", firstErrorLine(res.StderrTail, fallback), nil
}

func isRateLimitStderr(low string) bool {
	return strings.Contains(low, "http 412") ||
		strings.Contains(low, "http 429") ||
		strings.Contains(low, "http 503") ||
		strings.Contains(low, "status 429") ||
		strings.Contains(low, "status 503") ||
		strings.Contains(low, "too many active") ||
		strings.Contains(low, "rate limit")
}

func colabTargetToEngine(target runner.TargetID) (string, error) {
	switch target {
	case config.TargetColabFlint:
		return "cpu-flint", nil
	case config.TargetColabCudaNTT:
		return "cuda-ntt", nil
	case config.TargetColabCudaCuFFT:
		return "cuda-cufft", nil
	default:
		return "", fmt.Errorf("cible Colab inconnue %q", target)
	}
}

func isValidColabAccelerator(acc string) bool {
	switch acc {
	case "cpu", "T4", "L4", "A100", "G4", "H100":
		return true
	default:
		return false
	}
}

// firstErrorLine selects the first meaningful diagnostic line from fibgpu stderr,
// skipping `[fibgpu] ...` progress lines when a fatal `fibgpu: ...` or error line follows.
func firstErrorLine(text, fallback string) string {
	var firstProgress string
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "[fibgpu] ") {
			if firstProgress == "" {
				firstProgress = trimmed
			}
			continue
		}
		return trimmed
	}
	if firstProgress != "" {
		return firstProgress
	}
	return fallback
}

func formatCommandPreview(bin string, args []string) string {
	parts := make([]string, 0, 1+len(args))
	parts = append(parts, bin)
	parts = append(parts, args...)
	return proc.RedactSecrets(strings.Join(parts, " "))
}
