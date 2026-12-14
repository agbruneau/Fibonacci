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

// StopAllResponse represents the normalized output of `fibgpu|fibcpugpu colab stop-all --yes --json`.
type StopAllResponse struct {
	Stopped   []string `json:"stopped"`
	Remaining []string `json:"remaining"`
	Aborted   bool     `json:"aborted,omitempty"`
}

// BenchRequest describes a Google Colab `fibgpu|fibcpugpu bench --target colab` invocation.
type BenchRequest struct {
	TargetID   runner.TargetID          `json:"target_id"`
	Scales     []string                 `json:"scales"`
	Warmup     int                      `json:"warmup"`
	Runs       int                      `json:"runs"`
	FibGPU     *config.FibGPUOptions    `json:"fibgpu,omitempty"`
	FibCPUGPU  *config.FibCPUGPUOptions `json:"fibcpugpu,omitempty"`
	TimeoutSec int                      `json:"timeout_sec,omitempty"`
	GitCommit  string                   `json:"git_commit,omitempty"`
	GitDirty   bool                     `json:"git_dirty,omitempty"`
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
	FibCPUGPUBin    string
	ColabConfigPath string // server-side only; NEVER populated from HTTP requests (SEC-FS-01)
	Runner          CommandRunner
	Sessions        *SessionMonitor
	Budget          *BudgetGuard
}

// Service invokes the native FibGPU or FibCPUGPU binary strictly for opt-in Google Colab operations,
// completely isolated from tests/runner (ADR-C04).
type Service struct {
	repoRoot          string
	fibgpuBin         string
	fibcpugpuBin      string
	fibgpuExplicit    bool
	fibcpugpuExplicit bool
	colabConfigPath   string
	runner            CommandRunner
	sessions          *SessionMonitor
	budget            *BudgetGuard
}

// NewService constructs a Colab Service resolving the native FibGPU and FibCPUGPU binaries under repoRoot.
func NewService(repoRoot, colabConfigPath string) *Service {
	return NewServiceWithOptions(ServiceOptions{
		RepoRoot:        repoRoot,
		ColabConfigPath: colabConfigPath,
	})
}

// NewServiceWithOptions constructs a Colab Service with explicit options (and optional stub runner for tests).
func NewServiceWithOptions(opts ServiceOptions) *Service {
	gpuBin := strings.TrimSpace(opts.FibGPUBin)
	cpuGpuBin := strings.TrimSpace(opts.FibCPUGPUBin)
	gpuExplicit := gpuBin != ""
	cpuGpuExplicit := cpuGpuBin != ""

	if opts.RepoRoot != "" {
		if !gpuExplicit {
			name := "fibgpu"
			if runtime.GOOS == "windows" {
				name = "fibgpu.exe"
			}
			gpuBin = filepath.Join(opts.RepoRoot, "FibGPU", "build", name)
		}
		if !cpuGpuExplicit {
			name := "fibcpugpu"
			if runtime.GOOS == "windows" {
				name = "fibcpugpu.exe"
			}
			cpuGpuBin = filepath.Join(opts.RepoRoot, "FibCPUGPU", "build", name)
		}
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
		repoRoot:          opts.RepoRoot,
		fibgpuBin:         gpuBin,
		fibcpugpuBin:      cpuGpuBin,
		fibgpuExplicit:    gpuExplicit,
		fibcpugpuExplicit: cpuGpuExplicit,
		colabConfigPath:   strings.TrimSpace(opts.ColabConfigPath),
		runner:            runFn,
		sessions:          sessions,
		budget:            budget,
	}
}

// BinaryPath returns the native fibgpu executable path used by this adapter.
func (s *Service) BinaryPath() string {
	return s.fibgpuBin
}

// FibCPUGPUBinaryPath returns the native fibcpugpu executable path used by this adapter.
func (s *Service) FibCPUGPUBinaryPath() string {
	return s.fibcpugpuBin
}

func (s *Service) adminBinary() (bin string, useFibCPUGPU bool) {
	if s.fibcpugpuExplicit && !s.fibgpuExplicit {
		return s.fibcpugpuBin, true
	}
	if s.fibgpuExplicit {
		return s.fibgpuBin, false
	}
	if s.fibcpugpuBin != "" && fileExists(s.fibcpugpuBin) && (s.fibgpuBin == "" || !fileExists(s.fibgpuBin)) {
		return s.fibcpugpuBin, true
	}
	if s.fibgpuBin != "" {
		return s.fibgpuBin, false
	}
	return s.fibcpugpuBin, s.fibcpugpuBin != ""
}

func (s *Service) runBinaryForTarget(target runner.TargetID) (bin string, useFibCPUGPU bool, err error) {
	if config.IsFibCPUGPUColabTarget(target) {
		if s.fibcpugpuBin == "" {
			return "", true, ErrBinaryMissing
		}
		return s.fibcpugpuBin, true, nil
	}
	if s.fibgpuExplicit {
		return s.fibgpuBin, false, nil
	}
	if s.fibcpugpuExplicit {
		return s.fibcpugpuBin, true, nil
	}
	if s.fibgpuBin != "" && (s.fibcpugpuBin == "" || fileExists(s.fibgpuBin) || !fileExists(s.fibcpugpuBin)) {
		return s.fibgpuBin, false, nil
	}
	if s.fibcpugpuBin != "" {
		return s.fibcpugpuBin, true, nil
	}
	return "", false, ErrBinaryMissing
}

func fileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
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

// Doctor executes `fibgpu|fibcpugpu colab doctor [--check-mcp] --json` and returns structured check results
// even when the CLI exits with code 4 on failed checks.
func (s *Service) Doctor(ctx context.Context, checkMCP bool) (DoctorResponse, error) {
	bin, useFibCPUGPU := s.adminBinary()
	if bin == "" {
		return DoctorResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu/fibcpugpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}
	if useFibCPUGPU && checkMCP {
		return DoctorResponse{}, &ColabError{
			Code:       config.ErrUsage,
			HTTPStatus: http.StatusUnprocessableEntity,
			Message:    "--check-mcp est interdit sur FibCPUGPU",
		}
	}

	args := []string{"colab", "doctor", "--json"}
	if checkMCP && !useFibCPUGPU {
		args = append(args, "--check-mcp")
	}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSONWith(ctx, bin, useFibCPUGPU, args)
	if DetectEXT024(res.StderrTail) && len(bytes.TrimSpace(stdout)) == 0 {
		return DoctorResponse{}, authColabError(res.StderrTail)
	}

	var raw struct {
		OK     *bool `json:"ok"`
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
		if raw.OK != nil && !*raw.OK {
			allOK = false
		}
		return DoctorResponse{OK: allOK, Checks: checks}, nil
	}

	if err != nil {
		return DoctorResponse{}, mapCommandError(ctx, res, err)
	}
	return DoctorResponse{}, &ColabError{
		Code:       config.ErrRuntimeIO,
		HTTPStatus: http.StatusInternalServerError,
		Message:    "réponse JSON colab doctor invalide",
		StderrTail: res.StderrTail,
	}
}

// Status executes `fibgpu|fibcpugpu colab status --json`, catches EXT-02.4 on exit 0 (K13),
// and enriches sessions with AgeSec and ProxyWarning (>= 50 min).
func (s *Service) Status(ctx context.Context) (StatusResponse, error) {
	bin, useFibCPUGPU := s.adminBinary()
	if bin == "" {
		return StatusResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu/fibcpugpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "status", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSONWith(ctx, bin, useFibCPUGPU, args)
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

// Usage executes `fibgpu|fibcpugpu colab usage --json` and catches EXT-02.4 on exit 0 (K13).
func (s *Service) Usage(ctx context.Context) (UsageResponse, error) {
	bin, useFibCPUGPU := s.adminBinary()
	if bin == "" {
		return UsageResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu/fibcpugpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "usage", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSONWith(ctx, bin, useFibCPUGPU, args)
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

// StopAll executes `fibgpu|fibcpugpu colab stop-all --yes --json` (always passing --yes, K13).
// When the CLI exits 4 with remaining active sessions, returns the parsed StopAllResponse
// alongside a ColabError (HTTPStatus 409) wrapping ErrStopAllRemaining (RF-BE-10, AC-12).
func (s *Service) StopAll(ctx context.Context) (StopAllResponse, error) {
	bin, useFibCPUGPU := s.adminBinary()
	if bin == "" {
		return StopAllResponse{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire fibgpu/fibcpugpu introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	args := []string{"colab", "stop-all", "--yes", "--json"}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}

	stdout, res, err := s.execJSONWith(ctx, bin, useFibCPUGPU, args)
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

// Run executes `fibgpu run --target colab ... --json` or `fibcpugpu calc --target <colab|hybrid> ... --json`
// with a 30 s grace period for SessionGuard.Close().
func (s *Service) Run(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	exportPath string,
	sink EventSink,
) (config.TargetExecutionResult, error) {
	binPath, useFibCPUGPU, binErr := s.runBinaryForTarget(target)
	if binErr != nil || binPath == "" {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           config.JobStateFailed,
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     "binaire Colab (fibgpu/fibcpugpu) introuvable",
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}, ErrBinaryMissing
	}

	colabOpts, cpuThreads, allowSlowFP64, noFibCPU := extractColabRunInputs(req, useFibCPUGPU)
	if colabOpts == nil || !colabOpts.ConfirmedCUOptIn {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           config.JobStateFailed,
			ErrorCode:        config.ErrColabDisabled,
			ErrorMessage:     "opt-in Colab explicite (confirmed_cu_optin) requis",
			ExitCode:         2,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionOpenColabOptIn},
		}, ErrColabDisabled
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

	engine, args, buildErr := s.buildColabRunArgs(target, useFibCPUGPU, req, colabOpts, cpuThreads, allowSlowFP64, noFibCPU, exportPath)
	if buildErr != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       config.JobStateFailed,
			ErrorCode:    config.ErrUsage,
			ErrorMessage: buildErr.Error(),
			ExitCode:     2,
		}, buildErr
	}

	preview := formatCommandPreview(binPath, args)
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        args,
		Dir:         s.workDirFor(useFibCPUGPU),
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
		SchemaVersion        int      `json:"schema_version"`
		N                    uint64   `json:"n"`
		Engine               string   `json:"engine"`
		MemoryMode           string   `json:"memory_mode"`
		VRAMTier             string   `json:"vram_tier"`
		Bitlen               uint64   `json:"bitlen"`
		NumLimbs             uint64   `json:"num_limbs"`
		SHA256               string   `json:"sha256"`
		Sci                  string   `json:"sci"`
		MaxROE               *float64 `json:"max_roe"`
		Verified             bool     `json:"verified"`
		ChallengePrimesCount int      `json:"challenge_primes_count"`
		CassiniOK            bool     `json:"cassini_ok"`
		DoublingOK           *bool    `json:"doubling_ok"`
		StepCheckOK          *bool    `json:"step_check_ok"`
		TailZeroOK           *bool    `json:"tail_zero_ok"`
		FibCPUCrossCheck     *bool    `json:"fibcpu_cross_check"`
		ComputeMS            float64  `json:"compute_ms"`
		VerifyMS             float64  `json:"verify_ms"`
		WallMS               float64  `json:"wall_ms"`
		CUDelta              float64  `json:"cu_delta"`
		Colab                *struct {
			VRAMTierRemote string  `json:"vram_tier_remote"`
			CUDelta        float64 `json:"cu_delta"`
			SessionsLeaked int     `json:"sessions_leaked"`
		} `json:"colab"`
	}
	if err := json.Unmarshal(stdoutBuf.Bytes(), &parsed); err != nil {
		return config.TargetExecutionResult{
			TargetID:       target,
			Status:         config.JobStateFailed,
			ErrorCode:      config.ErrRuntimeIO,
			ErrorMessage:   fmt.Sprintf("décodage JSON run colab: %v", err),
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
	doubling := false
	switch {
	case parsed.DoublingOK != nil:
		doubling = *parsed.DoublingOK
	case parsed.StepCheckOK != nil && parsed.TailZeroOK != nil:
		doubling = *parsed.StepCheckOK && *parsed.TailZeroOK
	case parsed.StepCheckOK != nil:
		doubling = *parsed.StepCheckOK
	case parsed.TailZeroOK != nil:
		doubling = *parsed.TailZeroOK
	}

	cuDelta := parsed.CUDelta
	vramTier := parsed.VRAMTier
	if parsed.Colab != nil {
		if cuDelta == 0 && parsed.Colab.CUDelta != 0 {
			cuDelta = parsed.Colab.CUDelta
		}
		if vramTier == "" {
			vramTier = parsed.Colab.VRAMTierRemote
		}
	}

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
		MemoryMode:     parsed.MemoryMode,
		VRAMTier:       vramTier,
		Proof: &config.ProofSummary{
			Verified:             parsed.Verified,
			ChallengePrimesCount: parsed.ChallengePrimesCount,
			BinetOK:              parsed.Verified,
			CassiniOK:            &cassini,
			DoublingOK:           &doubling,
			FibCPUCrossCheck:     parsed.FibCPUCrossCheck,
		},
		CUDelta:      cuDelta,
		ExportFileID: exportFileID,
	}, nil
}

// Bench executes `fibgpu bench --target colab` or `fibcpugpu bench --target colab` and converts JSON into BenchmarkCampaignResult.
func (s *Service) Bench(ctx context.Context, jobID string, req BenchRequest, sink EventSink) (BenchOutput, error) {
	if req.TargetID == config.TargetHybridFibCPUGPU {
		return BenchOutput{}, &ColabError{
			Code:       config.ErrUsage,
			HTTPStatus: http.StatusUnprocessableEntity,
			Message:    "bench est interdit avec --target hybrid (utilisez fibcpugpu:colab:cpu ou fibcpugpu:colab:cuda)",
		}
	}

	binPath, useFibCPUGPU, binErr := s.runBinaryForTarget(req.TargetID)
	if binErr != nil || binPath == "" {
		return BenchOutput{}, &ColabError{
			Code:       config.ErrBinaryMissing,
			HTTPStatus: http.StatusFailedDependency,
			Message:    "binaire Colab (fibgpu/fibcpugpu) introuvable",
			Err:        ErrBinaryMissing,
		}
	}

	colabOpts, threads, allowSlowFP64, noFibCPU := extractColabBenchInputs(req, useFibCPUGPU)
	if colabOpts == nil || !colabOpts.ConfirmedCUOptIn {
		return BenchOutput{}, &ColabError{Code: config.ErrColabDisabled, HTTPStatus: http.StatusForbidden, Message: "opt-in Colab explicite requis", Err: ErrColabDisabled}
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

	args, accForKeep, argErr := s.buildColabBenchArgs(req, useFibCPUGPU, colabOpts, threads, allowSlowFP64, noFibCPU, warmup, runs)
	if argErr != nil {
		return BenchOutput{}, argErr
	}

	preview := formatCommandPreview(binPath, args)
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        args,
		Dir:         s.workDirFor(useFibCPUGPU),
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
		s.sessions.TrackKeep(colabOpts.Session, accForKeep)
	}

	var raw struct {
		Warmup   int      `json:"warmup"`
		Runs     int      `json:"runs"`
		CUBefore *float64 `json:"cu_before"`
		CUAfter  *float64 `json:"cu_after"`
		CUDelta  float64  `json:"cu_delta"`
		Colab    *struct {
			CUBefore *float64 `json:"cu_before"`
			CUAfter  *float64 `json:"cu_after"`
			CUDelta  float64  `json:"cu_delta"`
		} `json:"colab"`
		Results []struct {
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
			Message:    fmt.Sprintf("décodage JSON bench colab: %v", uErr),
			StderrTail: execRes.StderrTail,
			Err:        uErr,
		}
	}

	cuBefore := raw.CUBefore
	cuAfter := raw.CUAfter
	totalCU := raw.CUDelta
	if raw.Colab != nil {
		if cuBefore == nil && raw.Colab.CUBefore != nil {
			cuBefore = raw.Colab.CUBefore
		}
		if cuAfter == nil && raw.Colab.CUAfter != nil {
			cuAfter = raw.Colab.CUAfter
		}
		if totalCU == 0 && raw.Colab.CUDelta != 0 {
			totalCU = raw.Colab.CUDelta
		}
	}
	if totalCU <= 0 && cuBefore != nil && cuAfter != nil && *cuBefore > *cuAfter {
		totalCU = *cuBefore - *cuAfter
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
		CUBefore:       cuBefore,
		CUAfter:        cuAfter,
		CUDelta:        totalCU,
		CommandPreview: preview,
	}, nil
}

func (s *Service) execJSONWith(ctx context.Context, bin string, useFibCPUGPU bool, args []string) ([]byte, proc.ExecResult, error) {
	spec := proc.CommandSpec{
		Bin:         bin,
		Args:        args,
		Dir:         s.workDirFor(useFibCPUGPU),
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

func (s *Service) workDirFor(useFibCPUGPU bool) string {
	if s.repoRoot == "" {
		return ""
	}
	if useFibCPUGPU {
		return filepath.Join(s.repoRoot, "FibCPUGPU")
	}
	return filepath.Join(s.repoRoot, "FibGPU")
}

func extractColabRunInputs(req config.RunRequest, useFibCPUGPU bool) (colabOpts *config.ColabRunOptions, threads *int, allowSlowFP64 bool, noFibCPU bool) {
	if useFibCPUGPU {
		if req.FibCPUGPU != nil {
			threads = req.FibCPUGPU.Threads
			if req.FibCPUGPU.Colab != nil {
				return req.FibCPUGPU.Colab, threads, false, false
			}
		}
		if req.FibGPU != nil && req.FibGPU.Colab != nil {
			return req.FibGPU.Colab, threads, false, false
		}
		return nil, threads, false, false
	}
	if req.FibGPU == nil {
		return nil, nil, false, false
	}
	return req.FibGPU.Colab, req.FibGPU.Threads, req.FibGPU.AllowSlowFP64, req.FibGPU.NoFibCPU
}

func extractColabBenchInputs(req BenchRequest, useFibCPUGPU bool) (colabOpts *config.ColabRunOptions, threads *int, allowSlowFP64 bool, noFibCPU bool) {
	if useFibCPUGPU {
		if req.FibCPUGPU != nil {
			threads = req.FibCPUGPU.Threads
			if req.FibCPUGPU.Colab != nil {
				return req.FibCPUGPU.Colab, threads, false, false
			}
		}
		if req.FibGPU != nil && req.FibGPU.Colab != nil {
			return req.FibGPU.Colab, threads, false, false
		}
		return nil, threads, false, false
	}
	if req.FibGPU == nil {
		return nil, nil, false, false
	}
	return req.FibGPU.Colab, req.FibGPU.Threads, req.FibGPU.AllowSlowFP64, req.FibGPU.NoFibCPU
}

func (s *Service) buildColabRunArgs(
	target runner.TargetID,
	useFibCPUGPU bool,
	req config.RunRequest,
	colabOpts *config.ColabRunOptions,
	cpuThreads *int,
	allowSlowFP64 bool,
	noFibCPU bool,
	exportPath string,
) (engine string, args []string, err error) {
	if !useFibCPUGPU {
		engine, cErr := colabTargetToEngine(target)
		if cErr != nil {
			return "", nil, cErr
		}
		if !isValidColabAccelerator(colabOpts.Accelerator) {
			return "", nil, fmt.Errorf("accélérateur Colab invalide %q (attendu cpu|T4|L4|A100|G4|H100)", colabOpts.Accelerator)
		}
		if colabOpts.Session != "" {
			if vErr := preflight.ValidateSessionName(colabOpts.Session); vErr != nil {
				return "", nil, vErr
			}
		}
		if cpuThreads != nil {
			if engine != "cpu-flint" {
				return "", nil, errors.New("--threads est réservé au moteur cpu-flint")
			}
			if *cpuThreads < 1 {
				return "", nil, errors.New("fibgpu.threads doit être >= 1")
			}
		}
		if allowSlowFP64 && engine != "cuda-cufft" {
			return "", nil, errors.New("--allow-slow-fp64 est réservé au moteur cuda-cufft")
		}
		if colabOpts.Accelerator == "cpu" && (engine == "cuda-ntt" || engine == "cuda-cufft") {
			return "", nil, errors.New("les moteurs CUDA (cuda-ntt/cuda-cufft) sont incompatibles avec --accelerator cpu")
		}
		if colabOpts.RemoteBuild && engine == "cpu-flint" {
			return "", nil, errors.New("--remote-build est interdit avec le moteur cpu-flint (CUDA uniquement)")
		}
		if engine == "cuda-cufft" && (colabOpts.Accelerator == "T4" || colabOpts.Accelerator == "L4" || colabOpts.Accelerator == "G4") && !allowSlowFP64 {
			return "", nil, fmt.Errorf("cuda-cufft sur Colab %s exige --allow-slow-fp64 (ratio FP64 > 8)", colabOpts.Accelerator)
		}

		args = []string{
			"run",
			"--target", "colab",
			"--engine", engine,
			"--accelerator", colabOpts.Accelerator,
		}
		if cpuThreads != nil && engine == "cpu-flint" {
			args = append(args, "--threads", strconv.Itoa(*cpuThreads))
		}
		if allowSlowFP64 && engine == "cuda-cufft" {
			args = append(args, "--allow-slow-fp64")
		}
		if noFibCPU {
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
		if req.Format == "bin" && exportPath != "" {
			args = append(args, "--format", "bin", "-o", exportPath)
			if req.ExportZstd {
				args = append(args, "--zstd")
			}
		} else {
			format := req.Format
			if format == "" || format == "bin" {
				format = "sci"
			}
			args = append(args, "--format", format)
			if format == "sci" && req.Precision > 0 {
				args = append(args, "--precision", strconv.Itoa(req.Precision))
			}
		}
		args = append(args, "--json", req.N)
		return engine, args, nil
	}

	if cpuThreads != nil && *cpuThreads < 0 {
		return "", nil, errors.New("fibcpugpu.threads doit être >= 0")
	}

	switch target {
	case config.TargetHybridFibCPUGPU:
		gpu, gErr := normalizeFibCPUGPUAccelerator(colabOpts.ColabGPU, "none", true)
		if gErr != nil {
			return "", nil, gErr
		}
		if gpu == "cpu" {
			return "", nil, errors.New("--colab-gpu n'accepte pas cpu (utilisez --colab-cpu-workers)")
		}
		cpuWorkers := 0
		if colabOpts.ColabCPUWorkers != nil {
			cpuWorkers = *colabOpts.ColabCPUWorkers
			if cpuWorkers < 0 || cpuWorkers > 3 {
				return "", nil, fmt.Errorf("--colab-cpu-workers invalide %d (attendu 0..3)", cpuWorkers)
			}
		} else if gpu == "none" {
			cpuWorkers = 1
		}
		if cpuWorkers == 0 && gpu == "none" {
			return "", nil, errors.New("--target hybrid exige --colab-cpu-workers > 0 ou --colab-gpu != none")
		}
		if colabOpts.RemoteBuild && gpu == "none" {
			return "", nil, errors.New("--remote-build exige --colab-gpu != none en mode hybrid")
		}
		engine = "auto"
		args = []string{
			"calc",
			"--target", "hybrid",
			"--engine", engine,
			"--colab-gpu", gpu,
			"--colab-cpu-workers", strconv.Itoa(cpuWorkers),
		}
		if colabOpts.RemoteBuild && gpu != "none" {
			args = append(args, "--remote-build")
		}
	case config.TargetColabFibCPUGPUCPU:
		normAcc, aErr := normalizeFibCPUGPUAccelerator(colabOpts.Accelerator, "cpu", false)
		if aErr != nil {
			return "", nil, aErr
		}
		if normAcc != "cpu" && normAcc != "auto" {
			return "", nil, fmt.Errorf("cible %s incompatible avec accélérateur %q", target, normAcc)
		}
		if colabOpts.RemoteBuild {
			return "", nil, errors.New("--remote-build est interdit avec --engine cpu")
		}
		engine = "cpu"
		args = []string{
			"calc",
			"--target", "colab",
			"--engine", engine,
			"--accelerator", "cpu",
		}
		if colabOpts.Workers != nil {
			if *colabOpts.Workers < 1 || *colabOpts.Workers > 3 {
				return "", nil, fmt.Errorf("--workers invalide %d (attendu 1..3)", *colabOpts.Workers)
			}
			args = append(args, "--workers", strconv.Itoa(*colabOpts.Workers))
		}
	case config.TargetColabFibCPUGPUCUDA:
		normAcc, aErr := normalizeFibCPUGPUAccelerator(colabOpts.Accelerator, "auto", false)
		if aErr != nil {
			return "", nil, aErr
		}
		if normAcc == "cpu" {
			return "", nil, errors.New("cible fibcpugpu:colab:cuda incompatible avec --accelerator cpu")
		}
		engine = "cuda"
		args = []string{
			"calc",
			"--target", "colab",
			"--engine", engine,
			"--accelerator", normAcc,
		}
		if colabOpts.RemoteBuild {
			args = append(args, "--remote-build")
		}
	default:
		return "", nil, fmt.Errorf("cible Colab FibCPUGPU inconnue %q", target)
	}

	if cpuThreads != nil && *cpuThreads > 0 {
		args = append(args, "--threads", strconv.Itoa(*cpuThreads))
	}
	if colabOpts.HighMem {
		args = append(args, "--high-mem")
	}
	if colabOpts.Keep {
		args = append(args, "--keep")
	}
	if colabOpts.AllowWANExport {
		args = append(args, "--allow-wan-export")
	}
	if colabOpts.MaxCU != nil && *colabOpts.MaxCU > 0 {
		args = append(args, "--max-cu", strconv.FormatFloat(*colabOpts.MaxCU, 'f', -1, 64))
	}
	if req.TimeoutSec > 0 {
		args = append(args, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}
	if req.Format == "bin" && exportPath != "" {
		args = append(args, "--format", "bin", "-o", exportPath)
		if req.ExportZstd {
			args = append(args, "--zstd")
		}
		if req.Precision > 0 {
			args = append(args, "--precision", strconv.Itoa(req.Precision))
		}
	} else {
		args = append(args, "--format", "none")
		if req.Precision > 0 {
			args = append(args, "--precision", strconv.Itoa(req.Precision))
		}
	}
	args = append(args, "--json", req.N)
	return engine, args, nil
}

func (s *Service) buildColabBenchArgs(
	req BenchRequest,
	useFibCPUGPU bool,
	colabOpts *config.ColabRunOptions,
	threads *int,
	allowSlowFP64 bool,
	noFibCPU bool,
	warmup, runs int,
) (args []string, accForKeep string, err error) {
	if !useFibCPUGPU {
		engine, cErr := colabTargetToEngine(req.TargetID)
		if cErr != nil {
			return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: cErr.Error(), Err: cErr}
		}
		if !isValidColabAccelerator(colabOpts.Accelerator) {
			return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("accélérateur Colab invalide %q", colabOpts.Accelerator)}
		}
		if colabOpts.Session != "" {
			if vErr := preflight.ValidateSessionName(colabOpts.Session); vErr != nil {
				return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: vErr.Error(), Err: vErr}
			}
		}
		if threads != nil {
			if engine != "cpu-flint" {
				return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--threads est réservé au moteur cpu-flint"}
			}
			if *threads < 1 {
				return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "fibgpu.threads doit être >= 1"}
			}
		}
		if allowSlowFP64 && engine != "cuda-cufft" {
			return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--allow-slow-fp64 est réservé au moteur cuda-cufft"}
		}
		if colabOpts.Accelerator == "cpu" && (engine == "cuda-ntt" || engine == "cuda-cufft") {
			return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "les moteurs CUDA (cuda-ntt/cuda-cufft) sont incompatibles avec --accelerator cpu"}
		}
		if colabOpts.RemoteBuild && engine == "cpu-flint" {
			return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--remote-build est interdit avec le moteur cpu-flint (CUDA uniquement)"}
		}
		if engine == "cuda-cufft" && (colabOpts.Accelerator == "T4" || colabOpts.Accelerator == "L4" || colabOpts.Accelerator == "G4") && !allowSlowFP64 {
			return nil, "", &ColabError{Code: config.ErrSlowFP64, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("cuda-cufft sur Colab %s exige --allow-slow-fp64 (ratio FP64 > 8)", colabOpts.Accelerator)}
		}

		args = []string{
			"bench",
			"--target", "colab",
			"--engine", engine,
			"--accelerator", colabOpts.Accelerator,
			"--warmup", strconv.Itoa(warmup),
			"--runs", strconv.Itoa(runs),
			"--json",
		}
		if threads != nil && engine == "cpu-flint" {
			args = append(args, "--threads", strconv.Itoa(*threads))
		}
		if allowSlowFP64 && engine == "cuda-cufft" {
			args = append(args, "--allow-slow-fp64")
		}
		if noFibCPU {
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
		return args, colabOpts.Accelerator, nil
	}

	engine := "cpu"
	defaultAcc := "cpu"
	if req.TargetID == config.TargetColabFibCPUGPUCUDA {
		engine = "cuda"
		defaultAcc = "auto"
	} else if req.TargetID != config.TargetColabFibCPUGPUCPU {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("cible Colab FibCPUGPU invalide %q", req.TargetID)}
	}
	normAcc, aErr := normalizeFibCPUGPUAccelerator(colabOpts.Accelerator, defaultAcc, false)
	if aErr != nil {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: aErr.Error(), Err: aErr}
	}
	if engine == "cpu" && normAcc != "cpu" && normAcc != "auto" {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: fmt.Sprintf("cible %s incompatible avec accélérateur %q", req.TargetID, normAcc)}
	}
	if engine == "cuda" && normAcc == "cpu" {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "cible fibcpugpu:colab:cuda incompatible avec --accelerator cpu"}
	}
	if colabOpts.RemoteBuild && engine == "cpu" {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "--remote-build est interdit avec --engine cpu"}
	}
	if threads != nil && *threads < 0 {
		return nil, "", &ColabError{Code: config.ErrUsage, HTTPStatus: http.StatusUnprocessableEntity, Message: "fibcpugpu.threads doit être >= 0"}
	}

	args = []string{
		"bench",
		"--target", "colab",
		"--engine", engine,
		"--accelerator", normAcc,
		"--warmup", strconv.Itoa(warmup),
		"--runs", strconv.Itoa(runs),
		"--json",
	}
	if threads != nil && *threads > 0 {
		args = append(args, "--threads", strconv.Itoa(*threads))
	}
	if colabOpts.Workers != nil && *colabOpts.Workers > 0 && engine == "cpu" {
		args = append(args, "--workers", strconv.Itoa(*colabOpts.Workers))
	}
	if colabOpts.HighMem {
		args = append(args, "--high-mem")
	}
	if colabOpts.Keep {
		args = append(args, "--keep")
	}
	if colabOpts.RemoteBuild && engine == "cuda" {
		args = append(args, "--remote-build")
	}
	if colabOpts.MaxCU != nil && *colabOpts.MaxCU > 0 {
		args = append(args, "--max-cu", strconv.FormatFloat(*colabOpts.MaxCU, 'f', -1, 64))
	}
	if req.TimeoutSec > 0 {
		args = append(args, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}
	if s.colabConfigPath != "" {
		args = append(args, "--colab-config", s.colabConfigPath)
	}
	args = append(args, req.Scales...)
	return args, normAcc, nil
}

func normalizeFibCPUGPUAccelerator(raw, fallback string, allowNone bool) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return fallback, nil
	}
	if trimmed == "tpu" {
		return "", errors.New("les TPU Google Colab ne sont pas supportés (cpu|t4|l4|a100|g4|h100 uniquement)")
	}
	switch trimmed {
	case "cpu", "auto", "t4", "l4", "a100", "g4", "h100":
		return trimmed, nil
	case "none":
		if allowNone {
			return trimmed, nil
		}
	}
	return "", fmt.Errorf("accélérateur Colab FibCPUGPU invalide %q", raw)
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
	if strings.Contains(low, "--max-cu") || strings.Contains(low, "cu_balance") || strings.Contains(low, "insufficient compute units") || strings.Contains(low, "budget") {
		return config.ErrColabBudget, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "budget Colab (CU) insuffisant"), []config.ErrorActionID{config.ErrorActionConfirmBudgetOverride, config.ErrorActionReduceN}
	}
	if strings.Contains(low, "allow-slow-fp64") {
		return config.ErrSlowFP64, config.JobStateFailed, "", firstErrorLine(res.StderrTail, "FP64 lent : --allow-slow-fp64 requis"), []config.ErrorActionID{config.ErrorActionEnableAllowSlowFP64, config.ErrorActionSwitchCudaNTT}
	}
	// K15 differentiated OOM handling: cuda-ntt and FibCPUGPU cuda emit max_supported_n=.
	if engine == "cuda-ntt" || engine == "cuda" {
		if m := reMaxSupportedN.FindStringSubmatch(res.StderrTail); len(m) == 2 {
			return config.ErrPreflightVRAM, config.JobStateFailed, m[1], firstErrorLine(res.StderrTail, "VRAM GPU insuffisante"), []config.ErrorActionID{config.ErrorActionApplyMaxSupportedN, config.ErrorActionUseLargerColabGPU}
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
