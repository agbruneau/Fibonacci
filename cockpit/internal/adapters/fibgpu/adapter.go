// Package fibgpu implements the local (0 CU) subprocess adapter, streaming
// FIBC/zstd verifier, and local bench runner for the FibGPU module
// (ADR-C06, K01, K02, K14, K15, FR-GPU-01/04/05).
package fibgpu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

const expectedSchemaVersion = 2

// StreamRunner abstracts proc.RunStreamed for deterministic unit testing.
type StreamRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// LookPathFunc abstracts exec.LookPath for testing zstd.exe fallback (K01/Q05).
type LookPathFunc func(file string) (string, error)

// Adapter drives local FibGPU commands strictly at 0 CU (never touches remote accelerators).
type Adapter struct {
	disc     *discovery.Service
	fs       *fibcapi.FileStore
	run      StreamRunner
	lookPath LookPathFunc
	goos     string
}

// NewAdapter constructs a local FibGPU adapter backed by proc.RunStreamed.
func NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter {
	goos := runtime.GOOS
	if disc != nil && disc.UseWSLForFibGPU() {
		goos = "windows"
	}
	return NewAdapterWithDeps(disc, fs, goos, proc.RunStreamed, exec.LookPath)
}

// NewAdapterWithDeps constructs a local FibGPU adapter with injectable seams for testing.
func NewAdapterWithDeps(
	disc *discovery.Service,
	fs *fibcapi.FileStore,
	goos string,
	run StreamRunner,
	lookPath LookPathFunc,
) *Adapter {
	if goos == "" {
		goos = runtime.GOOS
	}
	if run == nil {
		run = proc.RunStreamed
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	return &Adapter{
		disc:     disc,
		fs:       fs,
		run:      run,
		lookPath: lookPath,
		goos:     goos,
	}
}

type fibgpuRunJSON struct {
	SchemaVersion        int      `json:"schema_version"`
	N                    uint64   `json:"n"`
	Engine               string   `json:"engine"`
	Target               string   `json:"target"`
	Accelerator          string   `json:"accelerator"`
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

type fibgpuListJSON struct {
	SchemaVersion int     `json:"schema_version"`
	Engine        string  `json:"engine"`
	Target        string  `json:"target"`
	Mode          string  `json:"mode"`
	Format        string  `json:"format"`
	Precision     int     `json:"precision,omitempty"`
	Count         uint64  `json:"count"`
	FirstN        uint64  `json:"first_n"`
	LastN         uint64  `json:"last_n"`
	LastBitlen    uint64  `json:"last_bitlen"`
	LastSci       string  `json:"last_sci,omitempty"`
	TotalBits     uint64  `json:"total_bits"`
	ExportBin     string  `json:"export_bin,omitempty"`
	ComputeMS     float64 `json:"compute_ms"`
	WallMS        float64 `json:"wall_ms"`
}

// Execute runs a local FibGPU target (cpu-flint, cuda-ntt, cuda-cufft) in
// single or list mode at 0 CU, routing through WSL2 on Windows (K01/ADR-C06).
func (a *Adapter) Execute(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	sink adapters.EventSink,
) config.TargetExecutionResult {
	if ctx == nil {
		ctx = context.Background()
	}

	engine, err := targetToLocalEngine(target)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       "failed",
			ErrorCode:    config.ErrUsage,
			ErrorMessage: err.Error(),
			ExitCode:     -1,
		}
	}

	mode := req.Mode
	if mode == "" {
		mode = "single"
	}
	// K02: fibgpu list omits --allow-slow-fp64 for cuda-cufft; disallow cleanly.
	if mode == "list" && engine == "cuda-cufft" {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           "failed",
			ErrorCode:        config.ErrUsage,
			ErrorMessage:     "fibgpu list does not support cuda-cufft (K02); use cuda-ntt or cpu-flint",
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionSwitchCudaNTT},
		}
	}

	if mode == "list" {
		return a.executeList(ctx, jobID, req, target, engine, sink)
	}
	return a.executeSingle(ctx, jobID, req, target, engine, sink)
}

func (a *Adapter) executeSingle(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	engine string,
	sink adapters.EventSink,
) config.TargetExecutionResult {
	precision := req.Precision
	if precision <= 0 {
		precision = fibcapi.DefaultSciPrecision
	}

	subArgs := []string{
		"run",
		"--target", "local",
		"--engine", engine,
		"--precision", strconv.Itoa(precision),
		"--json",
	}

	explicitNoFibCPU := false
	if opts := req.FibGPU; opts != nil {
		if opts.Threads != nil && *opts.Threads > 0 && engine == "cpu-flint" {
			subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
		}
		if opts.AllowSlowFP64 && engine == "cuda-cufft" {
			subArgs = append(subArgs, "--allow-slow-fp64")
		}
		explicitNoFibCPU = opts.NoFibCPU
	}
	if a.shouldPassNoFibCPU(explicitNoFibCPU) {
		subArgs = append(subArgs, "--no-fibcpu")
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID, hostExportPath string
	if req.ExportBin && a.fs != nil {
		ext := ".fibc"
		if req.ExportZstd {
			ext = ".fibc.zst"
		}
		safeID := sanitizeID(jobID)
		exportFileID = fmt.Sprintf("fibgpu_%s_%s%s", engine, safeID, ext)
		if fibcapi.ValidateFileID(exportFileID) == nil {
			hostExportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			cliExportPath := hostExportPath
			if a.useWSL() {
				cliExportPath = runner.ToWSLPath(hostExportPath)
			}
			subArgs = append(subArgs, "--export-bin", cliExportPath)
			if req.ExportZstd {
				subArgs = append(subArgs, "--zstd")
			}
		} else {
			exportFileID = ""
		}
	}

	subArgs = append(subArgs, req.N)
	spec, err := a.buildLocalCommandSpec(target, subArgs)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           "failed",
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     err.Error(),
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	stderrHandler := makePhaseStderrHandler(jobID, target, sink)

	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		stderrHandler,
	)

	res := a.baseExecResult(target, cmdPreview, execRes)
	if res.Status != "" {
		return res
	}
	if runErr != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = runErr.Error()
		return res
	}

	var parsed fibgpuRunJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = fmt.Sprintf("fibgpu: decode JSON v2 run output: %v", err)
		return res
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		res.Status = "failed"
		res.ErrorCode = config.ErrVerifyFailed
		res.ErrorMessage = fmt.Sprintf("fibgpu: unexpected schema_version %d (want %d)", parsed.SchemaVersion, expectedSchemaVersion)
		return res
	}

	computeMS := parsed.ComputeMS
	verifyMS := parsed.VerifyMS
	cassini := parsed.CassiniOK
	doubling := parsed.DoublingOK

	res.Status = "succeeded"
	res.ComputeMS = &computeMS
	res.VerifyMS = &verifyMS
	if parsed.WallMS > 0 {
		res.WallMS = parsed.WallMS
	}
	res.Bitlen = config.FormatUint64Decimal(parsed.Bitlen)
	res.NumLimbs = config.FormatUint64Decimal(parsed.NumLimbs)
	res.SHA256 = parsed.SHA256
	res.Sci = parsed.Sci
	res.MaxROE = parsed.MaxROE
	res.CUDelta = 0 // local 0 CU invariant
	res.ExportFileID = exportFileID
	res.Proof = &config.ProofSummary{
		Verified:             parsed.Verified,
		ChallengePrimesCount: parsed.ChallengePrimesCount,
		BinetOK:              parsed.Verified,
		CassiniOK:            &cassini,
		DoublingOK:           &doubling,
		FibCPUCrossCheck:     parsed.FibCPUCrossCheck,
	}

	if !parsed.Verified {
		res.Status = "verify_failed"
		res.ErrorCode = config.ErrVerifyFailed
		res.ErrorMessage = "fibgpu reported verified=false"
		return res
	}

	// Optional bounded decimal preview when exported and bitlen <= 65536 (P3, FR-PLAY-06).
	if hostExportPath != "" && parsed.Bitlen <= fibcapi.MaxDecimalBitlen {
		if ef, openErr := os.Open(hostExportPath); openErr == nil {
			if dec, decErr := fibcapi.DecodeDecimalBounded(ef); decErr == nil {
				res.DecimalPreview = dec
			}
			_ = ef.Close()
		}
	}

	config.AttachIndicatorsO1(&res, req.N)
	return res
}

func (a *Adapter) executeList(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	engine string,
	sink adapters.EventSink,
) config.TargetExecutionResult {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "bin"
	}
	precision := req.Precision
	if precision <= 0 {
		precision = fibcapi.DefaultSciPrecision
	}

	subArgs := []string{
		"list",
		"--target", "local",
		"--engine", engine,
		"--format", format,
	}
	if format == "sci" {
		subArgs = append(subArgs, "--precision", strconv.Itoa(precision))
	}
	explicitNoFibCPU := false
	if opts := req.FibGPU; opts != nil {
		if opts.Threads != nil && *opts.Threads > 0 && engine == "cpu-flint" {
			subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
		}
		explicitNoFibCPU = opts.NoFibCPU
	}
	if a.shouldPassNoFibCPU(explicitNoFibCPU) {
		subArgs = append(subArgs, "--no-fibcpu")
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID, hostExportPath string
	useJSON := format == "none"
	if format == "bin" && req.ExportBin && a.fs != nil {
		safeID := sanitizeID(jobID)
		exportFileID = fmt.Sprintf("fibgpu_list_%s_%s.fibc", engine, safeID)
		if fibcapi.ValidateFileID(exportFileID) == nil {
			hostExportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			cliPath := hostExportPath
			if a.useWSL() {
				cliPath = runner.ToWSLPath(hostExportPath)
			}
			subArgs = append(subArgs, "--export-bin", cliPath)
			useJSON = true
		} else {
			exportFileID = ""
		}
	}
	if useJSON {
		subArgs = append(subArgs, "--json")
	}
	subArgs = append(subArgs, req.ListSpec)

	spec, err := a.buildLocalCommandSpec(target, subArgs)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           "failed",
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     err.Error(),
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	startTime := time.Now()
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      startTime.UTC().Format(time.RFC3339),
	})

	var (
		inspectResp config.FibcInspectResponse
		inspectErr  error
		stdoutBuf   = proc.NewLimitedBuffer(256 * 1024)
		stderrH     = makePhaseStderrHandler(jobID, target, sink)
	)

	stdoutH := func(r io.Reader) error {
		if format == "bin" && !useJSON {
			resp, iErr := fibcapi.InspectStream(ctx, r, fibcapi.InspectOptions{
				Precision: precision,
				Page:      1,
				PageSize:  fibcapi.MaxPageSize,
				OnProgress: func(p fibcapi.ProgressInfo) {
					publishEvent(sink, jobID, "target.progress", map[string]any{
						"job_id":             jobID,
						"target_id":          target,
						"elapsed_ms":         time.Since(startTime).Milliseconds(),
						"bytes_streamed":     config.FormatUint64Decimal(p.BytesStreamed),
						"frames_validated":   p.FramesValidated,
						"progress_supported": true,
					})
				},
			})
			inspectResp = resp
			inspectErr = iErr
			return iErr
		}
		_, _ = io.Copy(stdoutBuf, r)
		return nil
	}

	execRes, runErr := a.run(ctx, spec, stdoutH, stderrH)
	res := a.baseExecResult(target, cmdPreview, execRes)
	if res.Status != "" {
		return res
	}
	if inspectErr != nil {
		res.Status = "verify_failed"
		res.ErrorCode = fibcapi.ErrorCodeOf(inspectErr)
		res.ErrorMessage = inspectErr.Error()
		return res
	}
	if runErr != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = runErr.Error()
		return res
	}

	res.Status = "succeeded"
	res.CUDelta = 0
	res.ExportFileID = exportFileID

	if useJSON {
		var parsed fibgpuListJSON
		if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
			res.Status = "failed"
			res.ErrorCode = config.ErrRuntimeIO
			res.ErrorMessage = fmt.Sprintf("fibgpu: decode JSON v2 list output: %v", err)
			return res
		}
		computeMS := parsed.ComputeMS
		res.ComputeMS = &computeMS
		if parsed.WallMS > 0 {
			res.WallMS = parsed.WallMS
		}
		res.FramesCount = int(parsed.Count)
		res.Sci = parsed.LastSci
		res.Bitlen = config.FormatUint64Decimal(parsed.LastBitlen)
	} else if format == "bin" {
		res.SHA256 = inspectResp.StreamSHA256
		res.FramesCount = inspectResp.TotalFrames
		if len(inspectResp.Frames) > 0 {
			first := inspectResp.Frames[0]
			last := inspectResp.Frames[len(inspectResp.Frames)-1]
			if inspectResp.LastFrame != nil {
				last = *inspectResp.LastFrame
			}
			res.FirstFramePreview = &config.FramePreview{N: first.N, Bitlen: first.Bitlen, SHA256: first.SHA256}
			res.LastFramePreview = &config.FramePreview{N: last.N, Bitlen: last.Bitlen, SHA256: last.SHA256}
		}
	} else if format == "sci" {
		res.Sci = strings.TrimSpace(stdoutBuf.String())
	}

	return res
}

func (a *Adapter) baseExecResult(target runner.TargetID, cmdPreview string, execRes proc.ExecResult) config.TargetExecutionResult {
	wallMS := float64(execRes.Duration.Microseconds()) / 1000.0
	res := config.TargetExecutionResult{
		TargetID:       target,
		ExitCode:       execRes.ExitCode,
		CommandPreview: cmdPreview,
		BinaryStale:    a.isTargetStale(target),
		WallMS:         wallMS,
		CUDelta:        0,
	}
	if execRes.Canceled {
		res.Status = "canceled"
		res.ErrorCode = config.ErrCanceled
		res.ErrorMessage = "FibGPU execution canceled"
		return res
	}
	if execRes.TimedOut {
		res.Status = "timed_out"
		res.ErrorCode = config.ErrTimeout
		res.ErrorMessage = "FibGPU execution timed out"
		return res
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibGPU, execRes.ExitCode, execRes.StderrTail, "run")
		switch norm.Code {
		case config.ErrVerifyFailed:
			res.Status = "verify_failed"
		case config.ErrTimeout:
			res.Status = "timed_out"
		case config.ErrCanceled:
			res.Status = "canceled"
		default:
			res.Status = "failed"
		}
		res.ErrorCode = norm.Code
		res.ErrorMessage = norm.Message
		res.MaxSupportedN = norm.MaxSupportedN
		res.SuggestedActions = norm.SuggestedActions
		res.StderrExcerpt = norm.StderrExcerpt
		return res
	}
	return res
}

func (a *Adapter) useWSL() bool {
	if a.goos == "windows" {
		return true
	}
	return a.disc != nil && a.disc.UseWSLForFibGPU()
}

func (a *Adapter) buildLocalCommandSpec(target runner.TargetID, subArgs []string) (proc.CommandSpec, error) {
	binPath := a.resolveLocalLinuxBinary(target)
	if binPath == "" {
		return proc.CommandSpec{}, fmt.Errorf("fibgpu: local ELF binary missing for %s", target)
	}
	if a.useWSL() {
		wslBin := binPath
		if !strings.HasPrefix(wslBin, "/") {
			wslBin = runner.ToWSLPath(binPath)
		}
		args := make([]string, 0, len(subArgs)+2)
		args = append(args, "-e", wslBin)
		args = append(args, subArgs...)
		return proc.CommandSpec{
			Bin:         "wsl",
			Args:        args,
			IsWSL:       true,
			GracePeriod: proc.DefaultLocalGracePeriod,
		}, nil
	}
	return proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		IsWSL:       false,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}, nil
}

func (a *Adapter) shouldPassNoFibCPU(explicit bool) bool {
	if explicit {
		return true
	}
	if !a.useWSL() || a.disc == nil || a.disc.RepoRoot() == "" {
		return false
	}
	linuxFibCalc := filepath.Join(a.disc.RepoRoot(), "FibCPU", "fibcalc")
	info, err := os.Stat(linuxFibCalc)
	return err != nil || info.IsDir()
}

func (a *Adapter) resolveLocalLinuxBinary(target runner.TargetID) string {
	if a.disc != nil {
		if target != "" {
			if p, ok := a.disc.ResolveTargetBinary(target); ok {
				return p
			}
		}
		for _, fallback := range []runner.TargetID{runner.FibGPUFlint, runner.FibGPUCudaNTT, runner.FibGPUCudaCuFFT} {
			if p, ok := a.disc.ResolveTargetBinary(fallback); ok {
				return p
			}
		}
		if root := a.disc.RepoRoot(); root != "" {
			candidate := filepath.Join(root, "FibGPU", "build", "fibgpu")
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				if a.useWSL() {
					return runner.ToWSLPath(candidate)
				}
				return candidate
			}
		}
	}
	return ""
}

func (a *Adapter) resolveNativeBinary() (string, error) {
	if a.disc == nil || a.disc.RepoRoot() == "" {
		return "", fmt.Errorf("fibgpu: repository root unavailable")
	}
	name := "fibgpu"
	if a.goos == "windows" {
		name = "fibgpu.exe"
	}
	p := filepath.Join(a.disc.RepoRoot(), "FibGPU", "build", name)
	if info, err := os.Stat(p); err != nil || info.IsDir() {
		return "", fmt.Errorf("fibgpu: native binary %q not found", p)
	}
	return p, nil
}

func (a *Adapter) isTargetStale(target runner.TargetID) bool {
	if a.disc == nil {
		return false
	}
	for _, ts := range a.disc.Snapshot().Targets {
		if ts.Info.ID == target {
			return ts.State == discovery.StateStale
		}
	}
	return false
}

func targetToLocalEngine(target runner.TargetID) (string, error) {
	switch target {
	case runner.FibGPUFlint:
		return "cpu-flint", nil
	case runner.FibGPUCudaNTT:
		return "cuda-ntt", nil
	case runner.FibGPUCudaCuFFT:
		return "cuda-cufft", nil
	default:
		return "", fmt.Errorf("fibgpu: unsupported local target %q", target)
	}
}

func makePhaseStderrHandler(jobID string, target runner.TargetID, sink adapters.EventSink) func(io.Reader) error {
	lw := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		redacted := proc.RedactSecrets(line)
		publishEvent(sink, jobID, "target.log", map[string]any{
			"job_id":    jobID,
			"target_id": target,
			"stream":    "stderr",
			"line":      redacted,
			"level":     "info",
		})
		if phase, detail, ok := parseFibGPUPhase(redacted); ok {
			publishEvent(sink, jobID, "target.phase", map[string]any{
				"job_id":    jobID,
				"target_id": target,
				"phase":     phase,
				"detail":    detail,
			})
		}
	})
	return func(r io.Reader) error {
		_, _ = io.Copy(lw, r)
		lw.Flush()
		return nil
	}
}

// parseFibGPUPhase classifies `[fibgpu] <detail>` stderr progress lines into
// canonical SSE phase names (preflight, compute, challenge, export, cleanup).
func parseFibGPUPhase(line string) (phase, detail string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[fibgpu]") {
		return "", "", false
	}
	detail = strings.TrimSpace(strings.TrimPrefix(trimmed, "[fibgpu]"))
	if detail == "" {
		return "", "", false
	}
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "preflight") || strings.Contains(lower, "check"):
		phase = "preflight"
	case strings.Contains(lower, "challenge") || strings.Contains(lower, "verif") || strings.Contains(lower, "parity"):
		phase = "challenge"
	case strings.Contains(lower, "export") || strings.Contains(lower, "zstd"):
		phase = "export"
	case strings.Contains(lower, "clean"):
		phase = "cleanup"
	default:
		phase = "compute"
	}
	return phase, detail, true
}

func sanitizeID(id string) string {
	if id == "" {
		return "job"
	}
	var b strings.Builder
	for i := range len(id) {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
		if b.Len() >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "job"
	}
	return b.String()
}

func formatCommandPreview(bin string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, bin)
	parts = append(parts, args...)
	return strings.Join(parts, " ")
}

func publishEvent(sink adapters.EventSink, jobID, eventType string, payload any) {
	if sink != nil {
		sink.Publish(jobID, eventType, payload)
	}
}
