// Package fibcpu implements the subprocess adapter, O(1) indicator calculator,
// and calibration manager for the FibCPU (fibcalc) module (ADR-C03, FR-CPU-*).
package fibcpu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// StreamRunner abstracts proc.RunStreamed for deterministic unit testing.
type StreamRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// Adapter drives FibCPU/fibcalc(.exe) strictly via shell-free subprocesses.
type Adapter struct {
	disc *discovery.Service
	fs   *fibcapi.FileStore
	run  StreamRunner
}

// NewAdapter constructs a FibCPU adapter backed by proc.RunStreamed.
func NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter {
	return NewAdapterWithRunner(disc, fs, proc.RunStreamed)
}

// NewAdapterWithRunner constructs a FibCPU adapter with an injectable StreamRunner.
func NewAdapterWithRunner(disc *discovery.Service, fs *fibcapi.FileStore, run StreamRunner) *Adapter {
	if run == nil {
		run = proc.RunStreamed
	}
	return &Adapter{
		disc: disc,
		fs:   fs,
		run:  run,
	}
}

// Execute runs a FibCPU target (fast, matrix, fft, all, gmp) in single or list
// mode, streaming FIBC v1 output in O(1) RAM and extracting compute_ms from
// stderr JSON slog ("calculation completed", duration_seconds * 1000).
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

	algo, err := targetToAlgo(target)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       "failed",
			ErrorCode:    config.ErrUsage,
			ErrorMessage: err.Error(),
			ExitCode:     -1,
		}
	}

	binPath, ok := a.resolveBinary(target)
	if !ok {
		return config.TargetExecutionResult{
			TargetID:         target,
			Status:           "failed",
			ErrorCode:        config.ErrBinaryMissing,
			ErrorMessage:     fmt.Sprintf("FibCPU binary missing for target %s", target),
			ExitCode:         -1,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}
	}

	args, env, profileFiles, err := a.buildArgs(jobID, req, algo)
	if err != nil {
		return config.TargetExecutionResult{
			TargetID:     target,
			Status:       "failed",
			ErrorCode:    config.ErrConfig,
			ErrorMessage: err.Error(),
			ExitCode:     -1,
		}
	}

	format := normalizeFormat(req.Format)
	precision := req.Precision
	if precision <= 0 {
		precision = fibcapi.DefaultSciPrecision
	}
	mode := req.Mode
	if mode == "" {
		mode = "single"
	}

	cmdPreview := proc.RedactSecrets(formatCommandPreview(binPath, args))
	startTime := nowFunc()

	publishEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": cmdPreview,
		"started_at":      startTime.UTC().Format(time.RFC3339),
	})
	// K03: FibCPU suppresses native progress bars in machine/bin/sci mode.
	publishEvent(sink, jobID, "target.progress", map[string]any{
		"job_id":             jobID,
		"target_id":          target,
		"elapsed_ms":         0,
		"bytes_streamed":     config.FormatUint64Decimal(0),
		"frames_validated":   0,
		"progress_supported": false,
	})

	// Optional streaming export file inside .cockpit-data/exports/ (O(1) RAM via io.TeeReader).
	var (
		exportFile   *os.File
		exportFileID string
		exportPath   string
	)
	if req.ExportBin && format == "bin" && a.fs != nil {
		safeID := sanitizeJobIDSegment(jobID)
		exportFileID = fmt.Sprintf("fibcpu_%s_%s.fibc", algo, safeID)
		if fibcapi.ValidateFileID(exportFileID) == nil {
			exportPath = filepath.Join(a.fs.ExportsDir(), exportFileID)
			f, openErr := os.OpenFile(exportPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if openErr == nil {
				exportFile = f
			} else {
				exportFileID = ""
				exportPath = ""
			}
		} else {
			exportFileID = ""
		}
	}

	var (
		inspectResp    config.FibcInspectResponse
		inspectErr     error
		sciOut         string
		decimalPreview string
		verifyMS       *float64

		computeMu   sync.Mutex
		computeMS   *float64
		computeSeen bool
	)

	stderrLineWriter := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		redacted := proc.RedactSecrets(line)
		if ms, ok := parseSlogComputeMS(line); ok {
			computeMu.Lock()
			if !computeSeen || ms > *computeMS {
				v := ms
				computeMS = &v
				computeSeen = true
			}
			computeMu.Unlock()
		}
		publishEvent(sink, jobID, "target.log", map[string]any{
			"job_id":    jobID,
			"target_id": target,
			"stream":    "stderr",
			"line":      redacted,
			"level":     "info",
		})
	})

	stdoutHandler := func(r io.Reader) error {
		switch format {
		case "bin":
			var src io.Reader = r
			if exportFile != nil {
				src = io.TeeReader(src, exportFile)
			}
			// Capture small single-frame prefix (<= 8216 B) for optional bounded decimal preview.
			const maxSmallFrame = fibc.HeaderSize + int(fibcapi.MaxDecimalBitlen/64)*8
			var smallCapture *proc.LimitedBuffer
			if mode == "single" {
				smallCapture = proc.NewLimitedBuffer(maxSmallFrame + 1)
				src = io.TeeReader(src, smallCapture)
			}

			verifyStart := nowFunc()
			resp, iErr := fibcapi.InspectStream(ctx, src, fibcapi.InspectOptions{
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
						"progress_supported": false,
					})
				},
			})
			vMS := float64(nowFunc().Sub(verifyStart).Microseconds()) / 1000.0
			verifyMS = &vMS
			inspectResp = resp
			inspectErr = iErr

			if iErr == nil && mode == "single" && smallCapture != nil && !smallCapture.Truncated() {
				if dec, dErr := fibcapi.DecodeDecimalBounded(bytes.NewReader(smallCapture.Bytes())); dErr == nil {
					decimalPreview = dec
				}
			}
			return iErr

		case "sci":
			buf := proc.NewLimitedBuffer(64 * 1024)
			_, _ = io.Copy(buf, r)
			sciOut = strings.TrimSpace(buf.String())
			return nil

		default:
			_, _ = io.Copy(io.Discard, r)
			return nil
		}
	}

	stderrHandler := func(r io.Reader) error {
		_, _ = io.Copy(stderrLineWriter, r)
		stderrLineWriter.Flush()
		return nil
	}

	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        args,
		Env:         env,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	execRes, runErr := a.run(ctx, spec, stdoutHandler, stderrHandler)

	if exportFile != nil {
		_ = exportFile.Close()
		if runErr != nil || execRes.ExitCode != 0 || inspectErr != nil {
			_ = os.Remove(exportPath)
			exportFileID = ""
		}
	}

	computeMu.Lock()
	finalComputeMS := computeMS
	computeMu.Unlock()

	wallMS := float64(execRes.Duration.Microseconds()) / 1000.0
	res := config.TargetExecutionResult{
		TargetID:       target,
		ExitCode:       execRes.ExitCode,
		CommandPreview: cmdPreview,
		BinaryStale:    a.isTargetStale(target),
		ComputeMS:      finalComputeMS,
		VerifyMS:       verifyMS,
		WallMS:         wallMS,
		CUDelta:        0,
		ExportFileID:   exportFileID,
		ProfileFiles:   profileFiles,
	}

	if execRes.Canceled {
		res.Status = "canceled"
		res.ErrorCode = config.ErrCanceled
		res.ErrorMessage = "FibCPU execution canceled"
		return res
	}
	if execRes.TimedOut {
		res.Status = "timed_out"
		res.ErrorCode = config.ErrTimeout
		res.ErrorMessage = "FibCPU execution timed out"
		return res
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibCPU, execRes.ExitCode, execRes.StderrTail, "")
		switch norm.Code {
		case config.ErrMismatch:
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
		res.SuggestedActions = norm.SuggestedActions
		res.StderrExcerpt = norm.StderrExcerpt
		return res
	}
	if inspectErr != nil {
		res.Status = "verify_failed"
		res.ErrorCode = fibcapi.ErrorCodeOf(inspectErr)
		if res.ErrorCode == "" {
			res.ErrorCode = config.ErrVerifyFailed
		}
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
	switch format {
	case "bin":
		res.SHA256 = inspectResp.StreamSHA256
		if mode == "list" || inspectResp.MultiFrame {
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
		if len(inspectResp.Frames) > 0 {
			f0 := inspectResp.Frames[0]
			res.Bitlen = f0.Bitlen
			res.NumLimbs = f0.NumLimbs
			res.Sci = f0.Sci
			if mode == "single" {
				res.DecimalPreview = decimalPreview
			}
			allResiduesOK := true
			for _, r := range f0.Residues {
				if !r.OK {
					allResiduesOK = false
					break
				}
			}
			verified := f0.BinetOK && allResiduesOK
			res.Proof = &config.ProofSummary{
				Verified:             verified,
				ChallengePrimesCount: len(f0.Residues),
				BinetOK:              f0.BinetOK,
			}
			if !verified {
				res.Status = "verify_failed"
				res.ErrorCode = config.ErrVerifyFailed
				res.ErrorMessage = "FIBC mathematical oracle check failed (Binet or challenge residues)"
			}
		}
	case "sci":
		res.Sci = sciOut
	}

	config.AttachIndicatorsO1(&res, req.N)
	return res
}

func (a *Adapter) buildArgs(jobID string, req config.RunRequest, algo string) (args []string, env []string, prof *config.ProfileFiles, err error) {
	mode := req.Mode
	if mode == "" {
		mode = "single"
	}
	format := normalizeFormat(req.Format)

	args = make([]string, 0, 24)
	if mode == "list" {
		args = append(args, "-list", req.ListSpec)
	} else {
		args = append(args, "-n", req.N)
	}
	// K07: always pass -algo explicitly.
	args = append(args, "-algo", algo, "-format", format)
	if format == "sci" && req.Precision > 0 {
		args = append(args, "-precision", strconv.Itoa(req.Precision))
	}

	logLevel := "debug"
	if req.FibCPU != nil && req.FibCPU.LogLevel != "" {
		logLevel = req.FibCPU.LogLevel
	}
	// K03: -machine --log-level debug emits structured JSON slog on stderr with duration_seconds.
	// Never pass -d or -c when streaming raw bin/sci to stdout.
	args = append(args, "-machine", "--log-level", logLevel)

	if req.TimeoutSec > 0 {
		args = append(args, "-timeout", fmt.Sprintf("%ds", req.TimeoutSec))
	}

	if opts := req.FibCPU; opts != nil {
		if opts.Threshold != nil {
			args = append(args, "-threshold", strconv.Itoa(*opts.Threshold))
		}
		if opts.FFTThreshold != nil {
			args = append(args, "-fft-threshold", strconv.Itoa(*opts.FFTThreshold))
		}
		if opts.StrassenThreshold != nil {
			if *opts.StrassenThreshold < 0 {
				return nil, nil, nil, fmt.Errorf("fibcpu: strassen_threshold must be >= 0 (K05)")
			}
			args = append(args, "-strassen-threshold", strconv.Itoa(*opts.StrassenThreshold))
		}
		if opts.GCControl != "" {
			args = append(args, "-gc-control", opts.GCControl)
		}
		if opts.MemoryLimit != "" {
			args = append(args, "-memory-limit", opts.MemoryLimit)
		}
		if opts.ProfileMaxAge != "" {
			args = append(args, "-profile-max-age", opts.ProfileMaxAge)
		}
		if opts.CalibrationProfile != "" && opts.CalibrationProfile != "default" {
			if a.fs == nil {
				return nil, nil, nil, fmt.Errorf("fibcpu: FileStore required for calibration_profile %q", opts.CalibrationProfile)
			}
			var profID string
			if opts.CalibrationProfile == "isolated" {
				profID = "cal_" + sanitizeJobIDSegment(jobID) + ".json"
			} else {
				profID = opts.CalibrationProfile
			}
			if err := fibcapi.ValidateFileID(profID); err != nil {
				return nil, nil, nil, err
			}
			args = append(args, "-calibration-profile", filepath.Join(a.fs.ProfilesDir(), profID))
		}
		if opts.CPUProfile || opts.MemProfile {
			if a.fs == nil {
				return nil, nil, nil, fmt.Errorf("fibcpu: FileStore required for cpuprofile/memprofile")
			}
			safeID := sanitizeJobIDSegment(jobID)
			prof = &config.ProfileFiles{}
			if opts.CPUProfile {
				cpuFile := "cpu_" + safeID + ".pprof"
				if err := fibcapi.ValidateFileID(cpuFile); err != nil {
					return nil, nil, nil, err
				}
				prof.CPU = cpuFile
				args = append(args, "-cpuprofile", filepath.Join(a.fs.ProfilesDir(), cpuFile))
			}
			if opts.MemProfile {
				memFile := "mem_" + safeID + ".pprof"
				if err := fibcapi.ValidateFileID(memFile); err != nil {
					return nil, nil, nil, err
				}
				prof.Mem = memFile
				args = append(args, "-memprofile", filepath.Join(a.fs.ProfilesDir(), memFile))
			}
		}
		if opts.GOMAXPROCS != nil && *opts.GOMAXPROCS > 0 {
			env = withEnvOverride(os.Environ(), "GOMAXPROCS", strconv.Itoa(*opts.GOMAXPROCS))
		}
	}

	return args, env, prof, nil
}

func (a *Adapter) resolveBinary(target runner.TargetID) (string, bool) {
	if a.disc == nil {
		return "", false
	}
	if p, ok := a.disc.ResolveTargetBinary(target); ok {
		return p, true
	}
	return a.disc.ResolveTargetBinary(runner.FibCPUFast)
}

func (a *Adapter) isTargetStale(target runner.TargetID) bool {
	if a.disc == nil {
		return false
	}
	snap := a.disc.Snapshot()
	for _, ts := range snap.Targets {
		if ts.Info.ID == target {
			return ts.State == discovery.StateStale
		}
	}
	return false
}

func targetToAlgo(target runner.TargetID) (string, error) {
	switch target {
	case runner.FibCPUFast:
		return "fast", nil
	case runner.FibCPUMatrix:
		return "matrix", nil
	case runner.FibCPUFFT:
		return "fft", nil
	case runner.FibCPUAll:
		return "all", nil
	case config.TargetFibCPUGMP:
		return "gmp", nil
	default:
		return "", fmt.Errorf("fibcpu: unsupported target %q", target)
	}
}

func normalizeFormat(f string) string {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "bin", "":
		return "bin"
	case "sci":
		return "sci"
	case "none":
		return "none"
	default:
		return "bin"
	}
}

// parseSlogComputeMS parses a FibCPU stderr JSON slog line with
// msg == "calculation completed" and converts duration_seconds to milliseconds.
func parseSlogComputeMS(line string) (float64, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "{") || !strings.Contains(trimmed, "calculation completed") {
		return 0, false
	}
	var rec struct {
		Msg             string   `json:"msg"`
		DurationSeconds *float64 `json:"duration_seconds"`
		Status          string   `json:"status"`
	}
	if err := json.Unmarshal([]byte(trimmed), &rec); err != nil {
		return 0, false
	}
	if rec.Msg != "calculation completed" || rec.DurationSeconds == nil {
		return 0, false
	}
	return *rec.DurationSeconds * 1000.0, true
}

func sanitizeJobIDSegment(jobID string) string {
	if jobID == "" {
		return "job"
	}
	var b strings.Builder
	for i := range len(jobID) {
		c := jobID[i]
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

func withEnvOverride(base []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if !strings.HasPrefix(kv, prefix) {
			out = append(out, kv)
		}
	}
	return append(out, prefix+val)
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
