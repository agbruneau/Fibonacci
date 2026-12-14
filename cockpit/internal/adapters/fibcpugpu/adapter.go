// Package fibcpugpu implements the local (0 CU) black-box subprocess adapter
// and expert command runners (doctor, range, stride, stream, calibrate) for the
// FibCPUGPU module without importing FibCPUGPU/internal/... (T15, FM-26).
package fibcpugpu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

const (
	expectedSchemaVersion = 1
	maxCUDARangeExpand    = 4096
)

// StreamRunner abstracts proc.RunStreamed for deterministic unit testing.
type StreamRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// Adapter drives FibCPUGPU/build/fibcpugpu(.exe) strictly at 0 CU via shell-free subprocesses.
type Adapter struct {
	disc *discovery.Service
	fs   *fibcapi.FileStore
	run  StreamRunner
	goos string
}

// NewAdapter constructs a local FibCPUGPU adapter backed by proc.RunStreamed.
func NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter {
	return NewAdapterWithDeps(disc, fs, runtime.GOOS, proc.RunStreamed)
}

// NewAdapterWithDeps constructs a FibCPUGPU adapter with injectable seams for testing.
func NewAdapterWithDeps(
	disc *discovery.Service,
	fs *fibcapi.FileStore,
	goos string,
	run StreamRunner,
) *Adapter {
	if goos == "" {
		goos = runtime.GOOS
	}
	if run == nil {
		run = proc.RunStreamed
	}
	return &Adapter{
		disc: disc,
		fs:   fs,
		run:  run,
		goos: goos,
	}
}

type fibcpugpuCalcJSON struct {
	SchemaVersion        int     `json:"schema_version"`
	Command              string  `json:"command"`
	N                    uint64  `json:"n"`
	Engine               string  `json:"engine"`
	MemoryMode           string  `json:"memory_mode"`
	VRAMTier             string  `json:"vram_tier"`
	Bitlen               uint64  `json:"bitlen"`
	NumLimbs             uint64  `json:"num_limbs"`
	SHA256               string  `json:"sha256"`
	Sci                  string  `json:"sci"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	CassiniOK            bool    `json:"cassini_ok"`
	StepCheckOK          bool    `json:"step_check_ok"`
	TailZeroOK           bool    `json:"tail_zero_ok"`
	OutputPath           string  `json:"output_path"`
	ComputeMS            float64 `json:"compute_ms"`
	VerifyMS             float64 `json:"verify_ms"`
	WallMS               float64 `json:"wall_ms"`
}

type fibcpugpuListItemJSON struct {
	N        uint64 `json:"n"`
	Bitlen   uint64 `json:"bitlen"`
	NumLimbs uint64 `json:"num_limbs"`
	SHA256   string `json:"sha256"`
	Sci      string `json:"sci"`
	Verified bool   `json:"verified"`
}

type fibcpugpuListJSON struct {
	SchemaVersion int                     `json:"schema_version"`
	Command       string                  `json:"command"`
	Engine        string                  `json:"engine"`
	MemoryMode    string                  `json:"memory_mode"`
	Format        string                  `json:"format"`
	Count         int                     `json:"count"`
	DAGNodes      int                     `json:"dag_nodes"`
	MaxLiveNodes  int                     `json:"max_live_nodes"`
	DAGSavingsPct float64                 `json:"dag_savings_pct"`
	Items         []fibcpugpuListItemJSON `json:"items"`
	TotalBytes    uint64                  `json:"total_bytes"`
	OutputPath    string                  `json:"output_path"`
	ComputeMS     float64                 `json:"compute_ms"`
	VerifyMS      float64                 `json:"verify_ms"`
	WallMS        float64                 `json:"wall_ms"`
}

type fibcpugpuRangeJSON struct {
	SchemaVersion int               `json:"schema_version"`
	Command       string            `json:"command"`
	Engine        string            `json:"engine"`
	MemoryMode    string            `json:"memory_mode"`
	Start         uint64            `json:"start"`
	End           uint64            `json:"end"`
	Step          uint64            `json:"step"`
	Format        string            `json:"format"`
	Count         uint64            `json:"count"`
	LastBitlen    uint64            `json:"last_bitlen"`
	LastSci       string            `json:"last_sci"`
	TotalBits     uint64            `json:"total_bits"`
	Digest        *rawDigestSummary `json:"digest,omitempty"`
	OutputPath    string            `json:"output_path"`
	SeedMS        float64           `json:"seed_ms"`
	StepMS        float64           `json:"step_ms"`
	ComputeMS     float64           `json:"compute_ms"`
	WallMS        float64           `json:"wall_ms"`
}

// Execute runs fibcpugpu:cpu or fibcpugpu:cuda in single or list mode strictly at 0 CU.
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

	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "single"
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
	binPath, err := a.resolveBinary(target)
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

	precision := req.Precision
	if precision <= 0 {
		precision = fibcapi.DefaultSciPrecision
	}

	subArgs := []string{
		"calc",
		"--engine", engine,
		"--precision", strconv.Itoa(precision),
	}
	if opts := req.FibCPUGPU; opts != nil {
		if opts.Threads != nil && *opts.Threads > 0 {
			subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
		}
		if opts.Spill != "" {
			subArgs = append(subArgs, "--spill", opts.Spill)
		}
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
		exportFileID = fmt.Sprintf("fibcpugpu_%s_%s%s", engine, sanitizeID(jobID), ext)
		if fibcapi.ValidateFileID(exportFileID) == nil {
			hostExportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			subArgs = append(subArgs, "--format", "bin", "-o", hostExportPath)
			if req.ExportZstd {
				subArgs = append(subArgs, "--zstd")
			}
		} else {
			exportFileID = ""
			subArgs = append(subArgs, "--format", "none")
		}
	} else {
		subArgs = append(subArgs, "--format", "none")
	}

	subArgs = append(subArgs, "--json", req.N)

	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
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

	var parsed fibcpugpuCalcJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = fmt.Sprintf("fibcpugpu: decode JSON v1 calc output: %v", err)
		return res
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		res.Status = "failed"
		res.ErrorCode = config.ErrVerifyFailed
		res.ErrorMessage = fmt.Sprintf("fibcpugpu: unexpected schema_version %d (want %d)", parsed.SchemaVersion, expectedSchemaVersion)
		return res
	}

	computeMS := parsed.ComputeMS
	verifyMS := parsed.VerifyMS
	cassini := parsed.CassiniOK
	stepOK := parsed.StepCheckOK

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
	res.MemoryMode = parsed.MemoryMode
	res.VRAMTier = parsed.VRAMTier
	res.CUDelta = 0
	res.ExportFileID = exportFileID
	res.Proof = &config.ProofSummary{
		Verified:             parsed.Verified && parsed.TailZeroOK,
		ChallengePrimesCount: parsed.ChallengePrimesCount,
		BinetOK:              parsed.Verified,
		CassiniOK:            &cassini,
		DoublingOK:           &stepOK,
	}

	if !parsed.Verified || !parsed.TailZeroOK {
		res.Status = "verify_failed"
		res.ErrorCode = config.ErrVerifyFailed
		res.ErrorMessage = "fibcpugpu reported verification failure"
		return res
	}

	if hostExportPath != "" && !req.ExportZstd && parsed.Bitlen <= fibcapi.MaxDecimalBitlen {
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
	binPath, err := a.resolveBinary(target)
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

	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "bin"
	}
	precision := req.Precision
	if precision <= 0 {
		precision = fibcapi.DefaultSciPrecision
	}

	listSpec := strings.TrimSpace(req.ListSpec)
	isRangeSpec := strings.Contains(listSpec, "..")
	if isRangeSpec && target == runner.FibCPUGPUCPU && !req.ExportZstd {
		return a.executeListRangeCPU(ctx, jobID, req, target, binPath, format, precision, listSpec, sink)
	}

	cliIndices := listSpec
	if isRangeSpec {
		expanded, expErr := expandRangeToCSV(listSpec, maxCUDARangeExpand)
		if expErr != nil {
			return config.TargetExecutionResult{
				TargetID:     target,
				Status:       "failed",
				ErrorCode:    config.ErrUsage,
				ErrorMessage: expErr.Error(),
				ExitCode:     -1,
			}
		}
		cliIndices = expanded
	}

	subArgs := []string{
		"list",
		"--engine", engine,
		"--precision", strconv.Itoa(precision),
	}
	if opts := req.FibCPUGPU; opts != nil {
		if opts.Threads != nil && *opts.Threads > 0 {
			subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
		}
		if opts.Spill != "" {
			subArgs = append(subArgs, "--spill", opts.Spill)
		}
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID, hostExportPath, tempCleanupPath string
	defer func() {
		if tempCleanupPath != "" {
			_ = os.Remove(tempCleanupPath)
		}
	}()

	if req.ExportBin && a.fs != nil {
		ext := ".fibc"
		if req.ExportZstd {
			ext = ".fibc.zst"
		}
		exportFileID = fmt.Sprintf("fibcpugpu_list_%s_%s%s", engine, sanitizeID(jobID), ext)
		if fibcapi.ValidateFileID(exportFileID) == nil {
			hostExportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			subArgs = append(subArgs, "--format", "bin", "-o", hostExportPath)
			if req.ExportZstd {
				subArgs = append(subArgs, "--zstd")
			}
		} else {
			exportFileID = ""
			subArgs = append(subArgs, "--format", "none")
		}
	} else if format == "bin" && a.fs != nil {
		if tmpFile, tmpPath, tmpErr := a.fs.CreateTemp(".fibc"); tmpErr == nil {
			_ = tmpFile.Close()
			tempCleanupPath = tmpPath
			hostExportPath = tmpPath
			subArgs = append(subArgs, "--format", "bin", "-o", tmpPath)
		} else {
			subArgs = append(subArgs, "--format", "none")
		}
	} else {
		subArgs = append(subArgs, "--format", "none")
	}

	subArgs = append(subArgs, "--json", cliIndices)
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(512 * 1024)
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

	var parsed fibcpugpuListJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = fmt.Sprintf("fibcpugpu: decode JSON v1 list output: %v", err)
		return res
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		res.Status = "failed"
		res.ErrorCode = config.ErrVerifyFailed
		res.ErrorMessage = fmt.Sprintf("fibcpugpu: unexpected schema_version %d (want %d)", parsed.SchemaVersion, expectedSchemaVersion)
		return res
	}

	computeMS := parsed.ComputeMS
	verifyMS := parsed.VerifyMS
	res.Status = "succeeded"
	res.ComputeMS = &computeMS
	res.VerifyMS = &verifyMS
	if parsed.WallMS > 0 {
		res.WallMS = parsed.WallMS
	}
	res.MemoryMode = parsed.MemoryMode
	res.CUDelta = 0
	res.ExportFileID = exportFileID
	res.FramesCount = parsed.Count
	res.TotalBytes = config.FormatUint64Decimal(parsed.TotalBytes)

	if len(parsed.Items) > 0 {
		first := parsed.Items[0]
		last := parsed.Items[len(parsed.Items)-1]
		res.Bitlen = config.FormatUint64Decimal(last.Bitlen)
		res.NumLimbs = config.FormatUint64Decimal(last.NumLimbs)
		res.Sci = last.Sci
		res.SHA256 = last.SHA256
		res.FirstFramePreview = &config.FramePreview{
			N:      config.FormatUint64Decimal(first.N),
			Bitlen: config.FormatUint64Decimal(first.Bitlen),
			SHA256: first.SHA256,
		}
		res.LastFramePreview = &config.FramePreview{
			N:      config.FormatUint64Decimal(last.N),
			Bitlen: config.FormatUint64Decimal(last.Bitlen),
			SHA256: last.SHA256,
		}
	}

	// Stream-validate exported .fibc when uncompressed to obtain canonical multi-frame StreamSHA256.
	if hostExportPath != "" && !req.ExportZstd && a.fs != nil {
		if ef, openErr := os.Open(hostExportPath); openErr == nil {
			inspectResp, iErr := fibcapi.InspectStream(ctx, ef, fibcapi.InspectOptions{
				Precision: precision,
				Page:      1,
				PageSize:  fibcapi.MaxPageSize,
			})
			_ = ef.Close()
			if iErr != nil {
				res.Status = "verify_failed"
				res.ErrorCode = fibcapi.ErrorCodeOf(iErr)
				res.ErrorMessage = iErr.Error()
				return res
			}
			res.SHA256 = inspectResp.StreamSHA256
			res.FramesCount = inspectResp.TotalFrames
		}
	}

	return res
}

func (a *Adapter) executeListRangeCPU(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	binPath, format string,
	precision int,
	listSpec string,
	sink adapters.EventSink,
) config.TargetExecutionResult {
	subArgs := []string{
		"range",
		"--engine", "cpu",
		"--precision", strconv.Itoa(precision),
	}
	if opts := req.FibCPUGPU; opts != nil && opts.Threads != nil && *opts.Threads > 0 {
		subArgs = append(subArgs, "--threads", strconv.Itoa(*opts.Threads))
	}
	if req.TimeoutSec > 0 {
		subArgs = append(subArgs, "--timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	var exportFileID, hostExportPath, tempCleanupPath string
	defer func() {
		if tempCleanupPath != "" {
			_ = os.Remove(tempCleanupPath)
		}
	}()

	if req.ExportBin && a.fs != nil {
		exportFileID = fmt.Sprintf("fibcpugpu_range_cpu_%s.fibc", sanitizeID(jobID))
		if fibcapi.ValidateFileID(exportFileID) == nil {
			hostExportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			subArgs = append(subArgs, "--format", "bin", "-o", hostExportPath)
		} else {
			exportFileID = ""
			subArgs = append(subArgs, "--format", "none")
		}
	} else if format == "bin" && a.fs != nil {
		if tmpFile, tmpPath, tmpErr := a.fs.CreateTemp(".fibc"); tmpErr == nil {
			_ = tmpFile.Close()
			tempCleanupPath = tmpPath
			hostExportPath = tmpPath
			subArgs = append(subArgs, "--format", "bin", "-o", tmpPath)
		} else {
			subArgs = append(subArgs, "--format", "none")
		}
	} else {
		subArgs = append(subArgs, "--format", "none")
	}

	subArgs = append(subArgs, "--json", listSpec)
	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        subArgs,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec.Bin, spec.Args))
	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339),
	})

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		makePhaseStderrHandler(jobID, target, sink),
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

	var parsed fibcpugpuRangeJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		res.Status = "failed"
		res.ErrorCode = config.ErrRuntimeIO
		res.ErrorMessage = fmt.Sprintf("fibcpugpu: decode JSON v1 range output: %v", err)
		return res
	}

	computeMS := parsed.ComputeMS
	res.Status = "succeeded"
	res.ComputeMS = &computeMS
	if parsed.WallMS > 0 {
		res.WallMS = parsed.WallMS
	}
	res.MemoryMode = parsed.MemoryMode
	res.FramesCount = int(parsed.Count)
	res.Bitlen = config.FormatUint64Decimal(parsed.LastBitlen)
	res.Sci = parsed.LastSci
	res.CUDelta = 0
	res.ExportFileID = exportFileID

	if hostExportPath != "" {
		if ef, openErr := os.Open(hostExportPath); openErr == nil {
			inspectResp, iErr := fibcapi.InspectStream(ctx, ef, fibcapi.InspectOptions{
				Precision: precision,
				Page:      1,
				PageSize:  fibcapi.MaxPageSize,
			})
			_ = ef.Close()
			if iErr != nil {
				res.Status = "verify_failed"
				res.ErrorCode = fibcapi.ErrorCodeOf(iErr)
				res.ErrorMessage = iErr.Error()
				return res
			}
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
		}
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
		res.ErrorMessage = "FibCPUGPU execution canceled"
		return res
	}
	if execRes.TimedOut {
		res.Status = "timed_out"
		res.ErrorCode = config.ErrTimeout
		res.ErrorMessage = "FibCPUGPU execution timed out"
		return res
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPUGPU, execRes.ExitCode, execRes.StderrTail, "calc")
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

func (a *Adapter) resolveBinary(target runner.TargetID) (string, error) {
	if a.disc != nil {
		if target != "" {
			if p, ok := a.disc.ResolveTargetBinary(target); ok {
				return p, nil
			}
		}
		for _, fallback := range []runner.TargetID{runner.FibCPUGPUCPU, runner.FibCPUGPUCUDA} {
			if p, ok := a.disc.ResolveTargetBinary(fallback); ok {
				return p, nil
			}
		}
		if root := a.disc.RepoRoot(); root != "" {
			name := "fibcpugpu"
			if a.goos == "windows" {
				name = "fibcpugpu.exe"
			}
			candidate := filepath.Join(root, "FibCPUGPU", "build", name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("fibcpugpu: binary missing for %s", target)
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
	case runner.FibCPUGPUCPU:
		return "cpu", nil
	case runner.FibCPUGPUCUDA:
		return "cuda", nil
	default:
		return "", fmt.Errorf("fibcpugpu: unsupported local target %q", target)
	}
}

func expandRangeToCSV(spec string, maxCount uint64) (string, error) {
	parts := strings.Split(spec, "..")
	if len(parts) != 2 {
		return "", fmt.Errorf("fibcpugpu: invalid range specification %q", spec)
	}
	start, err := preflight.ParseUint64Strict(strings.TrimSpace(parts[0]))
	if err != nil {
		return "", fmt.Errorf("fibcpugpu: invalid range start %q: %w", parts[0], err)
	}
	end, err := preflight.ParseUint64Strict(strings.TrimSpace(parts[1]))
	if err != nil {
		return "", fmt.Errorf("fibcpugpu: invalid range end %q: %w", parts[1], err)
	}
	if end < start {
		return "", fmt.Errorf("fibcpugpu: inverted range %q", spec)
	}
	count := end - start + 1
	if count > maxCount {
		return "", fmt.Errorf("fibcpugpu: range %q (%d terms) exceeds fibcpugpu:cuda CLI CSV limit %d (use fibcpugpu:cpu or comma list)", spec, count, maxCount)
	}
	var b strings.Builder
	for k := start; k <= end; k++ {
		if k > start {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(k, 10))
	}
	return b.String(), nil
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
		if phase, detail, ok := parseFibCPUGPUPhase(redacted); ok {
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

func parseFibCPUGPUPhase(line string) (phase, detail string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[fibcpugpu]") {
		return "", "", false
	}
	detail = strings.TrimSpace(strings.TrimPrefix(trimmed, "[fibcpugpu]"))
	if detail == "" {
		return "", "", false
	}
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "preflight") || strings.Contains(lower, "guard") || strings.Contains(lower, "check"):
		phase = "preflight"
	case strings.Contains(lower, "challenge") || strings.Contains(lower, "proof") || strings.Contains(lower, "verify"):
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
