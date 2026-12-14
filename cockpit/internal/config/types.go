package config

import (
	"encoding/json"
	"strconv"

	"github.com/agbruneau/Fibonacci/tests/runner"
)

// Extended TargetID constants beyond the 13 base local targets defined in tests/runner.
const (
	// TargetFibCPUGMP is optional and only exposed when fibcalc is compiled with -tags gmp (Linux/WSL).
	TargetFibCPUGMP runner.TargetID = "fibcpu:gmp"

	// Colab opt-in targets (strictly disabled by default; 0 CU guarantee).
	TargetColabFlint         runner.TargetID = "fibgpu:colab:cpu-flint"
	TargetColabCudaNTT       runner.TargetID = "fibgpu:colab:cuda-ntt"
	TargetColabCudaCuFFT     runner.TargetID = "fibgpu:colab:cuda-cufft"
	TargetColabFibCPUGPUCPU  runner.TargetID = "fibcpugpu:colab:cpu"
	TargetColabFibCPUGPUCUDA runner.TargetID = "fibcpugpu:colab:cuda"
	TargetHybridFibCPUGPU    runner.TargetID = "fibcpugpu:hybrid"
)

// IsColabTarget reports whether id is one of the registered Google Colab opt-in targets.
func IsColabTarget(id runner.TargetID) bool {
	switch id {
	case TargetColabFlint, TargetColabCudaNTT, TargetColabCudaCuFFT,
		TargetColabFibCPUGPUCPU, TargetColabFibCPUGPUCUDA, TargetHybridFibCPUGPU:
		return true
	default:
		return false
	}
}

// IsFibCPUGPUColabTarget reports whether id targets FibCPUGPU on Google Colab or 4-pillar hybrid mode.
func IsFibCPUGPUColabTarget(id runner.TargetID) bool {
	switch id {
	case TargetColabFibCPUGPUCPU, TargetColabFibCPUGPUCUDA, TargetHybridFibCPUGPU:
		return true
	default:
		return false
	}
}

// IsKnownTarget reports whether id is either one of the 13 base local targets from tests/runner
// or one of the extended cockpit targets (fibcpu:gmp and the Colab targets).
func IsKnownTarget(id runner.TargetID) bool {
	if _, ok := runner.DefaultTargetInfo(id); ok {
		return true
	}
	return id == TargetFibCPUGMP || IsColabTarget(id)
}

// AllExtendedTargets returns all known TargetIDs (13 base local + fibcpu:gmp + Colab targets).
func AllExtendedTargets() []runner.TargetID {
	base := runner.AllTargets()
	out := make([]runner.TargetID, 0, len(base)+7)
	out = append(out, base...)
	out = append(out,
		TargetFibCPUGMP,
		TargetColabFlint,
		TargetColabCudaNTT,
		TargetColabCudaCuFFT,
		TargetColabFibCPUGPUCPU,
		TargetColabFibCPUGPUCUDA,
		TargetHybridFibCPUGPU,
	)
	return out
}

// ErrorCode identifies a normalized cockpit domain error (DashboardPRD.md §7.4).
type ErrorCode string

const (
	ErrUsage                  ErrorCode = "ERR_USAGE"
	ErrConfig                 ErrorCode = "ERR_CONFIG"
	ErrWarningConfirmRequired ErrorCode = "ERR_WARNING_CONFIRM_REQUIRED"
	ErrPreflightRAM           ErrorCode = "ERR_PREFLIGHT_RAM"
	ErrPreflightVRAM          ErrorCode = "ERR_PREFLIGHT_VRAM"
	ErrSlowFP64               ErrorCode = "ERR_SLOW_FP64"
	ErrBinaryMissing          ErrorCode = "ERR_BINARY_MISSING"
	ErrVerifyFailed           ErrorCode = "ERR_VERIFY_FAILED"
	ErrMismatch               ErrorCode = "ERR_MISMATCH"
	ErrColabDisabled          ErrorCode = "ERR_COLAB_DISABLED"
	ErrColabBudget            ErrorCode = "ERR_COLAB_BUDGET"
	ErrColabAuth              ErrorCode = "ERR_COLAB_AUTH"
	ErrColabRateLimit         ErrorCode = "ERR_COLAB_RATE_LIMIT"
	ErrTimeout                ErrorCode = "ERR_TIMEOUT"
	ErrCanceled               ErrorCode = "ERR_CANCELED"
	ErrServerRestarted        ErrorCode = "ERR_SERVER_RESTARTED"
	ErrRuntimeIO              ErrorCode = "ERR_RUNTIME_IO"
	ErrSuiteFailed            ErrorCode = "ERR_SUITE_FAILED"
	ErrLockBusy               ErrorCode = "ERR_LOCK_BUSY"
	ErrUploadTooLarge         ErrorCode = "ERR_UPLOAD_TOO_LARGE"
	ErrForbidden              ErrorCode = "ERR_FORBIDDEN"
	ErrNotFound               ErrorCode = "ERR_NOT_FOUND"
)

// AllErrorCodes returns all 22 normalized error codes in PRD §7.4 order.
func AllErrorCodes() []ErrorCode {
	return []ErrorCode{
		ErrUsage,
		ErrConfig,
		ErrWarningConfirmRequired,
		ErrPreflightRAM,
		ErrPreflightVRAM,
		ErrSlowFP64,
		ErrBinaryMissing,
		ErrVerifyFailed,
		ErrMismatch,
		ErrColabDisabled,
		ErrColabBudget,
		ErrColabAuth,
		ErrColabRateLimit,
		ErrTimeout,
		ErrCanceled,
		ErrServerRestarted,
		ErrRuntimeIO,
		ErrSuiteFailed,
		ErrLockBusy,
		ErrUploadTooLarge,
		ErrForbidden,
		ErrNotFound,
	}
}

// ErrorActionID identifies a canonical UI recovery action shared between Go and TypeScript.
type ErrorActionID string

const (
	ErrorActionApplyMaxSupportedN      ErrorActionID = "apply_max_supported_n"
	ErrorActionSwitchCudaNTT           ErrorActionID = "switch_cuda_ntt"
	ErrorActionEnableAllowSlowFP64     ErrorActionID = "enable_allow_slow_fp64"
	ErrorActionBuildMissingTarget      ErrorActionID = "build_missing_target"
	ErrorActionEnableNoFibCPU          ErrorActionID = "enable_no_fibcpu"
	ErrorActionConfirmOverrideWarnings ErrorActionID = "confirm_override_warnings"
	ErrorActionOpenColabOptIn          ErrorActionID = "open_colab_optin"
	ErrorActionOpenColabDoctor         ErrorActionID = "open_colab_doctor"
	ErrorActionColabStopAll            ErrorActionID = "colab_stop_all"
	ErrorActionConfirmBudgetOverride   ErrorActionID = "confirm_budget_override"
	ErrorActionReduceN                 ErrorActionID = "reduce_n"
	ErrorActionIncreaseTimeout         ErrorActionID = "increase_timeout"
	ErrorActionAdjustThreads           ErrorActionID = "adjust_threads"
	ErrorActionAdjustMemoryLimit       ErrorActionID = "adjust_memory_limit"
	ErrorActionUseColabGPU             ErrorActionID = "use_colab_gpu"
	ErrorActionUseLargerColabGPU       ErrorActionID = "use_larger_colab_gpu"
)

// AllErrorActionIDs returns all 16 canonical ErrorActionID values.
func AllErrorActionIDs() []ErrorActionID {
	return []ErrorActionID{
		ErrorActionApplyMaxSupportedN,
		ErrorActionSwitchCudaNTT,
		ErrorActionEnableAllowSlowFP64,
		ErrorActionBuildMissingTarget,
		ErrorActionEnableNoFibCPU,
		ErrorActionConfirmOverrideWarnings,
		ErrorActionOpenColabOptIn,
		ErrorActionOpenColabDoctor,
		ErrorActionColabStopAll,
		ErrorActionConfirmBudgetOverride,
		ErrorActionReduceN,
		ErrorActionIncreaseTimeout,
		ErrorActionAdjustThreads,
		ErrorActionAdjustMemoryLimit,
		ErrorActionUseColabGPU,
		ErrorActionUseLargerColabGPU,
	}
}

// ErrorDetail holds the structured error payload inside ErrorEnvelope (PRD §7.2).
type ErrorDetail struct {
	Code             ErrorCode       `json:"code"`
	Message          string          `json:"message"`
	Field            string          `json:"field,omitempty"`
	Details          any             `json:"details,omitempty"`
	MaxSupportedN    string          `json:"max_supported_n,omitempty"` // uint64 decimal ASCII (cuda-ntt OOM only)
	SuggestedActions []ErrorActionID `json:"suggested_actions,omitempty"`
}

// ErrorEnvelope is the canonical REST error wrapper (PRD §7.2).
type ErrorEnvelope struct {
	Error ErrorDetail `json:"error"`
}

// NewErrorEnvelope constructs a minimal ErrorEnvelope for a given ErrorCode and message.
func NewErrorEnvelope(code ErrorCode, message string) ErrorEnvelope {
	return ErrorEnvelope{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}
}

// Job kind constants matching JobRecord.Kind (PRD §7.2).
const (
	JobKindRun          = "run"
	JobKindBuild        = "build"
	JobKindBench        = "bench"
	JobKindSuite        = "suite"
	JobKindIdentities   = "identities"
	JobKindCalibrate    = "calibrate"
	JobKindDifferentiel = "differentiel"
	JobKindEchelle      = "echelle"
	JobKindVerify       = "verify"
	JobKindRange        = "range"
	JobKindStride       = "stride"
	JobKindStream       = "stream"
)

// ExtraKind constants discriminate structured payloads stored on JobRecord.ExtraResult
// and emitted via SSE event "expert.completed".
const (
	ExtraKindFibPolyBench       = "fibpoly_bench"
	ExtraKindDifferentiel       = "differentiel"
	ExtraKindEchelle            = "echelle"
	ExtraKindIdentities         = "identities"
	ExtraKindFibcVerify         = "fibc_verify"
	ExtraKindBenchmarkCampaign  = "benchmark_campaign"
	ExtraKindFibCPUGPURange     = "fibcpugpu_range"
	ExtraKindFibCPUGPUStride    = "fibcpugpu_stride"
	ExtraKindFibCPUGPUStream    = "fibcpugpu_stream"
	ExtraKindFibCPUGPUCalibrate = "fibcpugpu_calibrate"
)

// Job state constants matching the 11-state job machine (PRD §4.6B, §7.2).
const (
	JobStateQueued       = "queued"
	JobStatePreflight    = "preflight"
	JobStateWaitingLock  = "waiting_lock"
	JobStateRunning      = "running"
	JobStateVerifying    = "verifying"
	JobStateCanceling    = "canceling"
	JobStateSucceeded    = "succeeded"
	JobStateFailed       = "failed"
	JobStateVerifyFailed = "verify_failed"
	JobStateTimedOut     = "timed_out"
	JobStateCanceled     = "canceled"
)

// IsTerminalJobState reports whether state is one of the 5 terminal job states.
func IsTerminalJobState(state string) bool {
	switch state {
	case JobStateSucceeded, JobStateFailed, JobStateVerifyFailed, JobStateTimedOut, JobStateCanceled:
		return true
	default:
		return false
	}
}

// FibCPUOptions carries optional FibCPU-specific flags for RunRequest (PRD §7.2).
type FibCPUOptions struct {
	Threshold          *int   `json:"threshold,omitempty"`          // 0=auto, -1=off, >0 bits
	FFTThreshold       *int   `json:"fft_threshold,omitempty"`      // 0=auto, -1=off, >0 bits
	StrassenThreshold  *int   `json:"strassen_threshold,omitempty"` // 0=auto, >0 bits (-1 rejected)
	GCControl          string `json:"gc_control,omitempty"`         // "auto" | "aggressive" | "disabled"
	GOMAXPROCS         *int   `json:"gomaxprocs,omitempty"`
	MemoryLimit        string `json:"memory_limit,omitempty"`        // ^[0-9]+[KMGT]?$
	ProfileMaxAge      string `json:"profile_max_age,omitempty"`     // Go duration >= 0, e.g. "168h"
	CalibrationProfile string `json:"calibration_profile,omitempty"` // "default" | "isolated" | profile_id
	CPUProfile         bool   `json:"cpuprofile,omitempty"`
	MemProfile         bool   `json:"memprofile,omitempty"`
	LogLevel           string `json:"log_level,omitempty"` // "off"|"error"|"warn"|"warning"|"info"|"debug"
}

// FibPolyOptions carries optional FibPolyglotte-specific flags for RunRequest (PRD §7.2).
type FibPolyOptions struct {
	Algo string `json:"algo,omitempty"` // "fast" | "matrix" | "iterative" | "all"
}

// ColabRunOptions carries explicit opt-in Google Colab parameters for RunRequest (PRD §7.2).
type ColabRunOptions struct {
	Target                  string   `json:"target,omitempty"`            // "colab" | "hybrid"
	Accelerator             string   `json:"accelerator,omitempty"`       // "cpu"|"T4"|"L4"|"A100"|"G4"|"H100"|"auto"
	Workers                 *int     `json:"workers,omitempty"`           // 1..3 for pure Colab CPU
	ColabGPU                string   `json:"colab_gpu,omitempty"`         // 4-pillar hybrid GPU ("none"|"auto"|"T4"|...)
	ColabCPUWorkers         *int     `json:"colab_cpu_workers,omitempty"` // 4-pillar hybrid CPU VMs (0..3)
	HighMem                 bool     `json:"high_mem,omitempty"`
	Session                 string   `json:"session,omitempty"` // ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$
	Keep                    bool     `json:"keep,omitempty"`
	RemoteBuild             bool     `json:"remote_build,omitempty"`     // CUDA only
	AllowWANExport          bool     `json:"allow_wan_export,omitempty"` // explicit WAN transfer opt-in
	MaxCU                   *float64 `json:"max_cu,omitempty"`
	HardMaxCU               bool     `json:"hard_max_cu,omitempty"`
	ConfirmedCUOptIn        bool     `json:"confirmed_cu_optin"`
	BudgetOverrideConfirmed bool     `json:"budget_override_confirmed,omitempty"`
}

// FibGPUOptions carries optional FibGPU-specific flags for RunRequest and local benchmarks (PRD §7.2).
type FibGPUOptions struct {
	Threads       *int             `json:"threads,omitempty"`         // cpu-flint only
	AllowSlowFP64 bool             `json:"allow_slow_fp64,omitempty"` // cuda-cufft only
	NoFibCPU      bool             `json:"no_fibcpu,omitempty"`
	Colab         *ColabRunOptions `json:"colab,omitempty"`
}

// FibCPUGPUOptions carries optional FibCPUGPU-specific flags for RunRequest (0 CU local or Colab opt-in).
type FibCPUGPUOptions struct {
	Threads *int             `json:"threads,omitempty"`
	Spill   string           `json:"spill,omitempty"` // "auto" | "off" | "on"
	Colab   *ColabRunOptions `json:"colab,omitempty"`
}

// RunRequest represents POST /api/v1/runs and POST /api/v1/preflight input (PRD §7.2).
type RunRequest struct {
	Mode             string            `json:"mode"`        // "single" | "list"
	N                string            `json:"n,omitempty"` // uint64 decimal ASCII
	ListSpec         string            `json:"list_spec,omitempty"`
	Targets          []runner.TargetID `json:"targets"`
	Format           string            `json:"format"` // "bin" | "sci" | "none"
	Precision        int               `json:"precision,omitempty"`
	TimeoutSec       int               `json:"timeout_sec,omitempty"`
	ExportBin        bool              `json:"export_bin,omitempty"`
	ExportZstd       bool              `json:"export_zstd,omitempty"`
	OverrideWarnings bool              `json:"override_warnings,omitempty"`
	FibCPU           *FibCPUOptions    `json:"fibcpu,omitempty"`
	FibPoly          *FibPolyOptions   `json:"fibpoly,omitempty"`
	FibGPU           *FibGPUOptions    `json:"fibgpu,omitempty"`
	FibCPUGPU        *FibCPUGPUOptions `json:"fibcpugpu,omitempty"`
}

// FramePreview summarizes the first or last frame in a multi-frame FIBC stream (PRD §7.2).
type FramePreview struct {
	N      string `json:"n"`      // uint64 decimal ASCII
	Bitlen string `json:"bitlen"` // uint64 decimal ASCII
	SHA256 string `json:"sha256"` // 64 hex
}

// ProofSummary summarizes mathematical verification checks for a target run (PRD §7.2).
type ProofSummary struct {
	Verified             bool  `json:"verified"`
	ChallengePrimesCount int   `json:"challenge_primes_count"`
	BinetOK              bool  `json:"binet_ok"`
	CassiniOK            *bool `json:"cassini_ok,omitempty"`
	DoublingOK           *bool `json:"doubling_ok,omitempty"`
	FibCPUCrossCheck     *bool `json:"fibcpu_cross_check,omitempty"`
}

// ProfileFiles holds confined profile file IDs generated by FibCPU runs (PRD §7.2).
type ProfileFiles struct {
	CPU string `json:"cpu,omitempty"`
	Mem string `json:"mem,omitempty"`
}

// EnvProvenance captures the cached host hardware, toolchain, git, and binary freshness
// snapshot attached to jobs and benchmark campaigns for reproducible exports (0 CU).
type EnvProvenance struct {
	HostOS       string            `json:"host_os,omitempty"`
	HostArch     string            `json:"host_arch,omitempty"`
	CPUModel     string            `json:"cpu_model,omitempty"`
	CPUCores     int               `json:"cpu_cores,omitempty"`
	RAMGiB       float64           `json:"ram_gib,omitempty"`
	GPUName      string            `json:"gpu_name,omitempty"`
	GPUVRAMMiB   int               `json:"gpu_vram_mib,omitempty"`
	GitCommit    string            `json:"git_commit,omitempty"`
	GitDirty     bool              `json:"git_dirty,omitempty"`
	StaleTargets []string          `json:"stale_targets,omitempty"`
	Toolchains   map[string]string `json:"toolchains,omitempty"`
}

// CloneEnvProvenance returns a deep copy of p (or nil when p is nil).
func CloneEnvProvenance(p *EnvProvenance) *EnvProvenance {
	if p == nil {
		return nil
	}
	cp := *p
	if p.StaleTargets != nil {
		cp.StaleTargets = append([]string(nil), p.StaleTargets...)
	}
	if p.Toolchains != nil {
		cp.Toolchains = make(map[string]string, len(p.Toolchains))
		for k, v := range p.Toolchains {
			cp.Toolchains[k] = v
		}
	}
	return &cp
}

// IndicatorsO1 holds O(1) mathematical and throughput metrics derived from
// (n, bitlen, compute_ms) using exact Q64 arithmetic without base-10 conversion.
type IndicatorsO1 struct {
	EstimatedDigits      uint64  `json:"estimated_digits"`
	GoldenRatioDeviation float64 `json:"golden_ratio_deviation"`
	NMod3Even            bool    `json:"n_mod_3_even"`
	DoublingSteps        int     `json:"doubling_steps"`
	BitsPerSec           float64 `json:"bits_per_sec"`
	DigitsPerSec         float64 `json:"digits_per_sec"`
	StepsPerSec          float64 `json:"steps_per_sec"`
}

// CloneIndicatorsO1 returns a shallow copy of ind (or nil when ind is nil).
func CloneIndicatorsO1(ind *IndicatorsO1) *IndicatorsO1 {
	if ind == nil {
		return nil
	}
	cp := *ind
	return &cp
}

// TargetExecutionResult captures the outcome of executing one target inside a job (PRD §7.2).
// All uint64 values are encoded as decimal ASCII strings to preserve precision beyond 2^53-1.
type TargetExecutionResult struct {
	TargetID            runner.TargetID `json:"target_id"`
	Status              string          `json:"status"` // "succeeded"|"failed"|"verify_failed"|"timed_out"|"canceled"|"skipped"
	ErrorCode           ErrorCode       `json:"error_code,omitempty"`
	ErrorMessage        string          `json:"error_message,omitempty"`
	ExitCode            int             `json:"exit_code"`
	CommandPreview      string          `json:"command_preview"`
	BinaryStale         bool            `json:"binary_stale,omitempty"`
	ComputeMS           *float64        `json:"compute_ms"`
	ComputeMSIncludesIO bool            `json:"compute_ms_includes_io,omitempty"`
	VerifyMS            *float64        `json:"verify_ms"`
	WallMS              float64         `json:"wall_ms"`
	Bitlen              string          `json:"bitlen,omitempty"`    // uint64 decimal ASCII
	NumLimbs            string          `json:"num_limbs,omitempty"` // uint64 decimal ASCII
	SHA256              string          `json:"sha256,omitempty"`    // 64 hex
	Sci                 string          `json:"sci,omitempty"`
	DecimalPreview      string          `json:"decimal_preview,omitempty"` // single mode bitlen<=65536 only; never persisted in runs.jsonl
	FramesCount         int             `json:"frames_count,omitempty"`
	TotalBytes          string          `json:"total_bytes,omitempty"` // uint64 decimal ASCII
	FirstFramePreview   *FramePreview   `json:"first_frame_preview,omitempty"`
	LastFramePreview    *FramePreview   `json:"last_frame_preview,omitempty"`
	MaxROE              *float64        `json:"max_roe,omitempty"`
	MemoryMode          string          `json:"memory_mode,omitempty"`
	VRAMTier            string          `json:"vram_tier,omitempty"`
	Proof               *ProofSummary   `json:"proof,omitempty"`
	IndicatorsO1        *IndicatorsO1   `json:"indicators_o1,omitempty"`
	CUDelta             float64         `json:"cu_delta"`
	MaxSupportedN       string          `json:"max_supported_n,omitempty"` // uint64 decimal ASCII (cuda-ntt OOM only)
	ExportFileID        string          `json:"export_file_id,omitempty"`
	ProfileFiles        *ProfileFiles   `json:"profile_files,omitempty"`
	SuggestedActions    []ErrorActionID `json:"suggested_actions,omitempty"`
	StderrExcerpt       string          `json:"stderr_excerpt,omitempty"` // <= 1024 bytes, redacted via proc.RedactSecrets
}

// DivergentGroup groups targets that agreed on the same divergent value during parity checking.
type DivergentGroup struct {
	Value   string            `json:"value"`
	Targets []runner.TargetID `json:"targets"`
}

// ParityResult summarizes cross-target parity evaluation (PRD §7.2).
type ParityResult struct {
	Evaluated       bool             `json:"evaluated"`
	Mode            string           `json:"mode"` // "sha256" | "sci"
	Unanimous       bool             `json:"unanimous"`
	Value           string           `json:"value,omitempty"`
	DivergentGroups []DivergentGroup `json:"divergent_groups,omitempty"`
}

// JobRecord is the persisted and API representation of a cockpit job (PRD §7.2).
type JobRecord struct {
	ID            string                  `json:"id"` // UUIDv7
	Kind          string                  `json:"kind"`
	State         string                  `json:"state"`
	CreatedAt     string                  `json:"created_at"` // RFC3339 UTC
	StartedAt     string                  `json:"started_at,omitempty"`
	FinishedAt    string                  `json:"finished_at,omitempty"`
	GitCommit     string                  `json:"git_commit,omitempty"`
	GitDirty      bool                    `json:"git_dirty,omitempty"`
	EnvProvenance *EnvProvenance          `json:"env_provenance,omitempty"`
	Request       any                     `json:"request"`
	Results       []TargetExecutionResult `json:"results"`
	Parity        *ParityResult           `json:"parity,omitempty"`
	TotalCUDelta  float64                 `json:"total_cu_delta"`
	ExtraKind     string                  `json:"extra_kind,omitempty"`
	ExtraResult   json.RawMessage         `json:"extra_result,omitempty"`
}

// BinetBoundsDTO holds uint64 bit-length bounds as decimal ASCII strings (PRD §7.2).
type BinetBoundsDTO struct {
	MinBitlen string `json:"min_bitlen"` // uint64 decimal ASCII
	MaxBitlen string `json:"max_bitlen"` // uint64 decimal ASCII
}

// ResidueCheckDTO holds one modular oracle residue verification result (PRD §7.2).
// Prime, Actual and Expected are uint64 values serialized as decimal ASCII strings.
type ResidueCheckDTO struct {
	Prime    string `json:"prime"`    // uint64 decimal ASCII
	Actual   string `json:"actual"`   // uint64 decimal ASCII
	Expected string `json:"expected"` // uint64 decimal ASCII
	OK       bool   `json:"ok"`
}

// FibcFrameDTO represents a single validated FIBC v1 frame in FibcInspectResponse (PRD §7.2).
type FibcFrameDTO struct {
	N           string            `json:"n"`          // uint64 decimal ASCII
	Bitlen      string            `json:"bitlen"`     // uint64 decimal ASCII
	NumLimbs    string            `json:"num_limbs"`  // uint64 decimal ASCII
	ByteCount   string            `json:"byte_count"` // uint64 decimal ASCII
	SHA256      string            `json:"sha256"`     // 64 hex
	Low64       string            `json:"low64"`      // hex "0x..."
	TopLimbs    []string          `json:"top_limbs"`  // <= 8 limbs LSW->MSW in hex "0x..."
	Sci         string            `json:"sci"`
	BinetOK     bool              `json:"binet_ok"`
	BinetBounds BinetBoundsDTO    `json:"binet_bounds"`
	Residues    []ResidueCheckDTO `json:"residues"`
}

// FibcInspectResponse is the streaming FIBC/zstd inspection response (PRD §7.2).
type FibcInspectResponse struct {
	CompressedZst bool           `json:"compressed_zst"`
	MultiFrame    bool           `json:"multi_frame"`
	TotalFrames   int            `json:"total_frames"`
	StreamSHA256  string         `json:"stream_sha256"`
	Page          int            `json:"page"`
	PageSize      int            `json:"page_size"`
	Frames        []FibcFrameDTO `json:"frames"`
	LastFrame     *FibcFrameDTO  `json:"last_frame,omitempty"`
}

// DurationStats aggregates millisecond measurements across benchmark iterations (PRD §7.2).
type DurationStats struct {
	Min    float64 `json:"min"`
	Median float64 `json:"median"`
	P95    float64 `json:"p95"`
	Max    float64 `json:"max"`
}

// BenchmarkEntryResult holds aggregated metrics for one target at one scale (PRD §7.2).
type BenchmarkEntryResult struct {
	TargetID            runner.TargetID `json:"target_id"`
	BinaryStale         bool            `json:"binary_stale,omitempty"`
	ComputeMSIncludesIO bool            `json:"compute_ms_includes_io,omitempty"`
	ComputeMS           *DurationStats  `json:"compute_ms"`
	WallMS              DurationStats   `json:"wall_ms"`
	PeakRAMBytes        string          `json:"peak_ram_bytes,omitempty"` // uint64 decimal ASCII
	PeakVRAMMiB         *int            `json:"peak_vram_mib,omitempty"`
	CUDelta             float64         `json:"cu_delta"`
}

// BenchmarkScaleResult groups benchmark entries for a single Fibonacci index N (PRD §7.2).
type BenchmarkScaleResult struct {
	N       string                 `json:"n"` // uint64 decimal ASCII
	Entries []BenchmarkEntryResult `json:"entries"`
	Parity  *ParityResult          `json:"parity,omitempty"`
}

// BenchmarkCampaignResult is the persisted and REST summary of a multi-scale benchmark campaign (PRD §7.2).
type BenchmarkCampaignResult struct {
	JobID         string                 `json:"job_id"`
	CreatedAt     string                 `json:"created_at,omitempty"`
	GitCommit     string                 `json:"git_commit"`
	GitDirty      bool                   `json:"git_dirty"`
	EnvProvenance *EnvProvenance         `json:"env_provenance,omitempty"`
	Warmup        int                    `json:"warmup"`
	Runs          int                    `json:"runs"`
	Scales        []BenchmarkScaleResult `json:"scales"`
}

// FormatUint64Decimal encodes a uint64 as a base-10 ASCII string for JSON DTOs (Q24).
func FormatUint64Decimal(v uint64) string {
	return strconv.FormatUint(v, 10)
}

// FormatUint64Hex encodes a uint64 as a "0x..." lowercase hexadecimal string for low64/top_limbs (Q24).
func FormatUint64Hex(v uint64) string {
	return "0x" + strconv.FormatUint(v, 16)
}
