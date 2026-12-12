// Package fibpoly implements the FibPolyglotte local execution adapter (poly:{go,rust,ts,py}),
// CLI line-by-line parsers for differentiel.ts / echelle.ts / bench.ts, safe --nettoyer cleanup,
// and the optional read-only TypeScript bridge (Task 9d, Task 20b, Task 30).
package fibpoly

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/discovery"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/tests/fibc"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// EventSink matches scheduler.EventSink structurally without creating an import coupling.
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// StreamRunner matches proc.RunStreamed so tests can inject deterministic fake subprocesses.
type StreamRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// NormalizedError represents a normalized cockpit domain error derived from a process exit code.
type NormalizedError struct {
	Code             config.ErrorCode       `json:"code"`
	Message          string                 `json:"message"`
	MaxSupportedN    string                 `json:"max_supported_n,omitempty"`
	SuggestedActions []config.ErrorActionID `json:"suggested_actions,omitempty"`
	StderrExcerpt    string                 `json:"stderr_excerpt,omitempty"`
}

// CodedError is a structured Go error carrying a normalized cockpit config.ErrorCode.
type CodedError struct {
	Code             config.ErrorCode
	Message          string
	Field            string
	SuggestedActions []config.ErrorActionID
	Cause            error
}

func (e *CodedError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Code)
}

func (e *CodedError) Unwrap() error { return e.Cause }

// ErrorCode returns the normalized cockpit error code.
func (e *CodedError) ErrorCode() config.ErrorCode {
	if e == nil {
		return ""
	}
	return e.Code
}

// NormalizePolyExit normalizes FibPolyglotte exit codes autonomously (PRD §3.5, RF-BE-07, Q18):
//   - 0   -> OK (Code == "")
//   - 1   -> ERR_SUITE_FAILED for harnesses (differentiel, echelle, bench); ERR_RUNTIME_IO for CLI fib
//   - 2   -> ERR_USAGE
//   - 3   -> ERR_SUITE_FAILED for differentiel.ts (witness red / empty selection / build-extract failure);
//     ERR_MISMATCH for CLI fib (--algo all discordance)
//   - 130 -> ERR_CANCELED
func NormalizePolyExit(exitCode int, stderr string, subcmd string) NormalizedError {
	if exitCode == 0 {
		return NormalizedError{}
	}
	sub := strings.ToLower(strings.TrimSpace(subcmd))
	isHarness := sub == "differentiel" || sub == "echelle" || sub == "bench"
	redacted := proc.RedactSecrets(stderr)
	msg := firstNonEmptyLine(redacted)
	excerpt := adapters.BuildStderrExcerpt(redacted)

	switch exitCode {
	case 130:
		if msg == "" {
			msg = "exécution annulée par signal (code 130)"
		}
		return NormalizedError{
			Code:          config.ErrCanceled,
			Message:       msg,
			StderrExcerpt: excerpt,
		}
	case 2:
		if msg == "" {
			msg = "erreur d'usage FibPolyglotte (code 2)"
		}
		return NormalizedError{
			Code:          config.ErrUsage,
			Message:       msg,
			StderrExcerpt: excerpt,
		}
	case 3:
		if sub == "differentiel" {
			if msg == "" {
				msg = "échec interne de differentiel.ts (témoin, sélection vide ou build/extraction)"
			}
			return NormalizedError{
				Code:          config.ErrSuiteFailed,
				Message:       msg,
				StderrExcerpt: excerpt,
			}
		}
		if sub == "" || sub == "fib" {
			if msg == "" {
				msg = "discordance entre les algorithmes (--algo all)"
			}
			return NormalizedError{
				Code:          config.ErrMismatch,
				Message:       msg,
				StderrExcerpt: excerpt,
			}
		}
		if msg == "" {
			msg = fmt.Sprintf("échec du banc FibPolyglotte %s (code 3)", sub)
		}
		return NormalizedError{
			Code:          config.ErrSuiteFailed,
			Message:       msg,
			StderrExcerpt: excerpt,
		}
	case 1:
		if isHarness {
			if msg == "" {
				msg = fmt.Sprintf("échec du banc FibPolyglotte %s (code 1)", sub)
			}
			return NormalizedError{
				Code:          config.ErrSuiteFailed,
				Message:       msg,
				StderrExcerpt: excerpt,
			}
		}
		if msg == "" {
			msg = "erreur d'exécution ou d'écriture FibPolyglotte (code 1)"
		}
		return NormalizedError{
			Code:          config.ErrRuntimeIO,
			Message:       msg,
			StderrExcerpt: excerpt,
		}
	default:
		code := config.ErrRuntimeIO
		if isHarness {
			code = config.ErrSuiteFailed
		}
		if msg == "" {
			msg = fmt.Sprintf("code de sortie inattendu FibPolyglotte (%d)", exitCode)
		}
		return NormalizedError{
			Code:          code,
			Message:       msg,
			StderrExcerpt: excerpt,
		}
	}
}

// AlgoTiming holds one parsed `--time` duration line (`<algo> <X.XXX> ms`).
type AlgoTiming struct {
	Algo string  `json:"algo"`
	MS   float64 `json:"ms"`
}

// TimeSummary holds all parsed `--time` entries from FibPolyglotte stderr.
type TimeSummary struct {
	Entries []AlgoTiming `json:"entries"`
	TotalMS float64      `json:"total_ms"`
}

var rePolyTimeLine = regexp.MustCompile(`^(fast|iterative|matrix) ([0-9]+\.[0-9]{3}) ms$`)

// ParseTimeStderr extracts all strict `--time` lines (`^(fast|iterative|matrix) ([0-9]+\.[0-9]{3}) ms$`)
// from FibPolyglotte stderr and computes their total duration in milliseconds.
func ParseTimeStderr(stderr string) (TimeSummary, error) {
	var summary TimeSummary
	for _, rawLine := range strings.Split(stderr, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		m := rePolyTimeLine.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		ms, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			return TimeSummary{}, fmt.Errorf("fibpoly: durée --time invalide %q: %w", line, err)
		}
		summary.Entries = append(summary.Entries, AlgoTiming{
			Algo: m[1],
			MS:   ms,
		})
		summary.TotalMS += ms
	}
	if len(summary.Entries) == 0 {
		return TimeSummary{}, errors.New("fibpoly: aucune ligne de durée --time trouvée sur stderr")
	}
	return summary, nil
}

// Adapter executes FibPolyglotte CLI targets and expert contract harnesses.
type Adapter struct {
	disc           *discovery.Service
	fs             *fibcapi.FileStore
	repoRoot       string
	runStreamed    StreamRunner
	goos           string
	nodeBin        string
	pythonBin      string
	gitBin         string
	enableTSBridge bool
	nodeVersionFn  func(ctx context.Context) (string, error)
}

// NewAdapter creates a local FibPolyglotte adapter backed by discovery and FileStore.
func NewAdapter(disc *discovery.Service, fs *fibcapi.FileStore) *Adapter {
	root := ""
	if disc != nil {
		root = disc.RepoRoot()
	}
	return &Adapter{
		disc:           disc,
		fs:             fs,
		repoRoot:       root,
		runStreamed:    proc.RunStreamed,
		goos:           runtime.GOOS,
		nodeBin:        "node",
		pythonBin:      "python",
		gitBin:         "git",
		enableTSBridge: false,
	}
}

func newAdapterForRoot(repoRoot string) *Adapter {
	return &Adapter{
		repoRoot:       repoRoot,
		runStreamed:    proc.RunStreamed,
		goos:           runtime.GOOS,
		nodeBin:        "node",
		pythonBin:      "python",
		gitBin:         "git",
		enableTSBridge: false,
	}
}

func (a *Adapter) effectiveRepoRoot() string {
	if a.repoRoot != "" {
		return a.repoRoot
	}
	if a.disc != nil {
		return a.disc.RepoRoot()
	}
	return ""
}

func (a *Adapter) polyDir() string {
	return filepath.Join(a.effectiveRepoRoot(), "FibPolyglotte")
}

func (a *Adapter) effectiveRunner() StreamRunner {
	if a.runStreamed != nil {
		return a.runStreamed
	}
	return proc.RunStreamed
}

func (a *Adapter) effectiveGOOS() string {
	if a.goos != "" {
		return a.goos
	}
	return runtime.GOOS
}

func (a *Adapter) effectiveNodeBin() string {
	if a.nodeBin != "" {
		return a.nodeBin
	}
	return "node"
}

func (a *Adapter) effectivePythonBin() string {
	if a.pythonBin != "" {
		return a.pythonBin
	}
	return "python"
}

func (a *Adapter) effectiveGitBin() string {
	if a.gitBin != "" {
		return a.gitBin
	}
	return "git"
}

// BuildFibArgs constructs and validates the exact CLI arguments for a FibPolyglotte binary/script.
// It returns the argv slice, the normalized FibPolyglotte format ("bin"|"exp"|"none"),
// and whether compute_ms includes I/O encoding (K11: true in --list mode for bin/exp, false for none/single).
func BuildFibArgs(req config.RunRequest) (args []string, polyFormat string, computeMSIncludesIO bool, err error) {
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "single"
	}
	if mode != "single" && mode != "list" {
		return nil, "", false, &CodedError{
			Code:    config.ErrUsage,
			Field:   "mode",
			Message: fmt.Sprintf("mode invalide %q (attendu single ou list)", req.Mode),
		}
	}

	rawFormat := strings.ToLower(strings.TrimSpace(req.Format))
	switch rawFormat {
	case "", "bin":
		polyFormat = "bin"
	case "sci", "exp":
		polyFormat = "exp"
	case "none":
		polyFormat = "none"
	default:
		return nil, "", false, &CodedError{
			Code:    config.ErrUsage,
			Field:   "format",
			Message: fmt.Sprintf("format invalide %q (attendu bin, sci/exp ou none)", req.Format),
		}
	}

	algo := ""
	if req.FibPoly != nil {
		algo = strings.TrimSpace(req.FibPoly.Algo)
	}
	if algo != "" {
		if mode == "list" {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "fibpoly.algo",
				Message: "--list et --algo s'excluent dans FibPolyglotte",
			}
		}
		switch algo {
		case "fast", "matrix", "iterative", "all":
		default:
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "fibpoly.algo",
				Message: fmt.Sprintf("algorithme FibPolyglotte inconnu %q (attendu fast, matrix, iterative ou all)", algo),
			}
		}
	}

	if req.Precision != 0 {
		if err := fibcapi.ValidateSciPrecision(req.Precision); err != nil {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "precision",
				Message: err.Error(),
				Cause:   err,
			}
		}
	}

	var positional string
	if mode == "single" {
		n, parseErr := preflight.ParseUint64Strict(req.N)
		if parseErr != nil {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "n",
				Message: parseErr.Error(),
				Cause:   parseErr,
			}
		}
		if n > preflight.MaxPolyTermN {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "n",
				Message: fmt.Sprintf("indice %d dépasse la borne FibPolyglotte MAX_TERM (%d)", n, preflight.MaxPolyTermN),
			}
		}
		positional = req.N
	} else {
		_, maxN, listErr := preflight.ValidateListSpec(req.ListSpec)
		if listErr != nil {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "list_spec",
				Message: listErr.Error(),
				Cause:   listErr,
			}
		}
		if maxN > preflight.MaxPolyTermN {
			return nil, "", false, &CodedError{
				Code:    config.ErrUsage,
				Field:   "list_spec",
				Message: fmt.Sprintf("indice maximal %d dépasse la borne FibPolyglotte MAX_TERM (%d)", maxN, preflight.MaxPolyTermN),
			}
		}
		positional = req.ListSpec
	}

	args = make([]string, 0, 10)
	if mode == "list" {
		args = append(args, "--list")
	} else if algo != "" {
		args = append(args, "--algo", algo)
	}
	args = append(args, "--format", polyFormat)
	if req.Precision > 0 {
		args = append(args, "--precision", strconv.Itoa(req.Precision))
	}
	args = append(args, "--time", positional)

	// K11: in --list mode with bin or exp output, FibPolyglotte's --time timer covers
	// both Fibonacci iteration and FIBC/exp encoding + 64 KiB buffered stdout I/O.
	computeMSIncludesIO = mode == "list" && (polyFormat == "bin" || polyFormat == "exp")
	return args, polyFormat, computeMSIncludesIO, nil
}

// resolveCommand builds the direct, shell-free CommandSpec for one of poly:{go,rust,ts,py}.
func (a *Adapter) resolveCommand(target runner.TargetID, cliArgs []string) (proc.CommandSpec, bool, error) {
	polyDir := a.polyDir()
	exe := ""
	if a.effectiveGOOS() == "windows" {
		exe = ".exe"
	}

	var (
		stale      bool
		resolved   string
		hasRes     bool
		missingMsg string
	)
	if a.disc != nil {
		resolved, hasRes = a.disc.ResolveTargetBinary(target)
		snap := a.disc.Snapshot()
		for _, ts := range snap.Targets {
			if ts.Info.ID == target {
				switch ts.State {
				case discovery.StateStale:
					stale = true
				case discovery.StateMissing, discovery.StateUnavailable:
					missingMsg = ts.SkipReason
					if missingMsg == "" {
						missingMsg = fmt.Sprintf("cible %s indisponible (%s)", target, ts.State)
					}
				}
				break
			}
		}
	}

	if missingMsg != "" && !hasRes {
		return proc.CommandSpec{}, false, &CodedError{
			Code:             config.ErrBinaryMissing,
			Message:          missingMsg,
			SuggestedActions: []config.ErrorActionID{config.ErrorActionBuildMissingTarget},
		}
	}

	switch target {
	case runner.PolyGo:
		bin := resolved
		if bin == "" {
			bin = filepath.Join(polyDir, ".build", "fib"+exe)
		}
		return proc.CommandSpec{
			Bin:  bin,
			Args: cliArgs,
			Dir:  polyDir,
		}, stale, nil

	case runner.PolyRust:
		bin := resolved
		if bin == "" {
			bin = filepath.Join(polyDir, "rust", "target", "release", "fib"+exe)
		}
		return proc.CommandSpec{
			Bin:  bin,
			Args: cliArgs,
			Dir:  polyDir,
		}, stale, nil

	case runner.PolyTS:
		script := ".build/ts/cli.js"
		if resolved != "" && polyDir != "" {
			if rel, relErr := filepath.Rel(polyDir, resolved); relErr == nil && !strings.HasPrefix(rel, "..") {
				script = filepath.ToSlash(rel)
			} else {
				script = resolved
			}
		}
		args := make([]string, 0, 1+len(cliArgs))
		args = append(args, script)
		args = append(args, cliArgs...)
		return proc.CommandSpec{
			Bin:  a.effectiveNodeBin(),
			Args: args,
			Dir:  polyDir,
		}, stale, nil

	case runner.PolyPy:
		// PRD / lancement.ts: always invoke `python -I -S python/fib.py` with cwd = FibPolyglotte.
		script := "python/fib.py"
		if resolved != "" && polyDir != "" {
			if rel, relErr := filepath.Rel(polyDir, resolved); relErr == nil && !strings.HasPrefix(rel, "..") {
				script = filepath.ToSlash(rel)
			} else {
				script = resolved
			}
		}
		args := make([]string, 0, 3+len(cliArgs))
		args = append(args, "-I", "-S", script)
		args = append(args, cliArgs...)
		return proc.CommandSpec{
			Bin:  a.effectivePythonBin(),
			Args: args,
			Dir:  polyDir,
		}, stale, nil

	default:
		return proc.CommandSpec{}, false, &CodedError{
			Code:    config.ErrUsage,
			Field:   "target",
			Message: fmt.Sprintf("cible FibPolyglotte inconnue %q (attendu poly:go, poly:rust, poly:ts ou poly:py)", target),
		}
	}
}

// Execute runs a FibPolyglotte target (poly:{go,rust,ts,py}) in O(1) RAM with streaming FIBC
// validation, --time parsing, compute_ms_includes_io annotation, optional confined export,
// and bounded decimal preview for single-frame bitlen <= 65536.
func (a *Adapter) Execute(
	ctx context.Context,
	jobID string,
	req config.RunRequest,
	target runner.TargetID,
	sink EventSink,
) config.TargetExecutionResult {
	if ctx == nil {
		ctx = context.Background()
	}

	res := config.TargetExecutionResult{
		TargetID: target,
		Status:   config.JobStateFailed,
		CUDelta:  0,
	}

	cliArgs, polyFormat, computeMSIncludesIO, err := BuildFibArgs(req)
	if err != nil {
		applyCodedError(&res, err)
		return res
	}
	res.ComputeMSIncludesIO = computeMSIncludesIO

	spec, stale, err := a.resolveCommand(target, cliArgs)
	if err != nil {
		applyCodedError(&res, err)
		return res
	}
	res.BinaryStale = stale
	res.CommandPreview = proc.RedactSecrets(formatCommandPreview(spec))

	runCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	startedAt := time.Now().UTC()
	emitEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       target,
		"command_preview": res.CommandPreview,
		"started_at":      startedAt.Format(time.RFC3339Nano),
	})

	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "single"
	}
	precision := req.Precision
	if precision == 0 {
		precision = fibcapi.DefaultSciPrecision
	}

	// Optional confined export writer for bin mode.
	var (
		exportCloser *confinedExportWriter
		exportErr    error
	)
	if polyFormat == "bin" && (req.ExportBin || req.ExportZstd) && a.fs != nil {
		exportCloser, exportErr = openConfinedExport(a.fs, jobID, target, req.ExportZstd)
		if exportErr != nil {
			res.ErrorCode = fibcapi.ErrorCodeOf(exportErr)
			res.ErrorMessage = exportErr.Error()
			return res
		}
	}

	// Bounded single-frame capture for DecimalPreview (bitlen <= 65536 => <= 24 + 8192 = 8216 bytes).
	const maxBoundedDecimalFrameBytes = fibc.HeaderSize + int(fibcapi.MaxDecimalBitlen/64)*8
	var decimalCap *cappedBuffer
	if polyFormat == "bin" && mode == "single" {
		decimalCap = newCappedBuffer(maxBoundedDecimalFrameBytes)
	}

	var (
		inspectResp  config.FibcInspectResponse
		inspectErr   error
		bytesRead    atomic.Uint64
		expSciSingle string
		expSHA256    string
		expLines     int
		stderrMu     sync.Mutex
		stderrLines  strings.Builder
	)

	stdoutHandler := func(r io.Reader) error {
		cr := &countingReader{r: r, count: &bytesRead}
		var src io.Reader = cr

		switch polyFormat {
		case "bin":
			if exportCloser != nil {
				src = io.TeeReader(src, exportCloser)
			}
			if decimalCap != nil {
				src = io.TeeReader(src, decimalCap)
			}
			inspectOpts := fibcapi.InspectOptions{
				Precision: precision,
				Page:      1,
				PageSize:  fibcapi.DefaultPageSize,
				OnProgress: func(info fibcapi.ProgressInfo) {
					emitEvent(sink, jobID, "target.progress", map[string]any{
						"job_id":             jobID,
						"target_id":          target,
						"elapsed_ms":         float64(time.Since(startedAt).Microseconds()) / 1000.0,
						"bytes_streamed":     config.FormatUint64Decimal(info.BytesStreamed),
						"frames_validated":   info.FramesValidated,
						"progress_supported": true,
					})
				},
			}
			if req.TimeoutSec > 0 {
				inspectOpts.Timeout = time.Duration(req.TimeoutSec) * time.Second
			}
			inspectResp, inspectErr = fibcapi.InspectStream(runCtx, src, inspectOpts)
			return nil

		case "exp":
			hasher := sha256.New()
			br := bufio.NewScanner(io.TeeReader(src, hasher))
			// Scientific notation lines are short (<= 64 bytes), cap scanner buffer cleanly.
			br.Buffer(make([]byte, 4096), 64*1024)
			for br.Scan() {
				line := strings.TrimSpace(br.Text())
				if line == "" {
					continue
				}
				expLines++
				if expLines == 1 {
					expSciSingle = line
				}
			}
			if scanErr := br.Err(); scanErr != nil {
				return scanErr
			}
			var sum [32]byte
			hasher.Sum(sum[:0])
			expSHA256 = hex.EncodeToString(sum[:])
			return nil

		case "none":
			_, copyErr := io.Copy(io.Discard, src)
			return copyErr
		}
		return nil
	}

	stderrHandler := func(r io.Reader) error {
		lw := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
			redacted := proc.RedactSecrets(line)
			stderrMu.Lock()
			stderrLines.WriteString(redacted)
			stderrLines.WriteByte('\n')
			stderrMu.Unlock()
			emitEvent(sink, jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": target,
				"stream":    "stderr",
				"line":      redacted,
				"level":     "info",
			})
		})
		_, copyErr := io.Copy(lw, r)
		lw.Flush()
		return copyErr
	}

	execRes, execErr := a.effectiveRunner()(runCtx, spec, stdoutHandler, stderrHandler)
	res.WallMS = float64(execRes.Duration.Microseconds()) / 1000.0
	res.ExitCode = execRes.ExitCode

	// Finalize or abort export file cleanly.
	commitExport := func(ok bool) {
		if exportCloser == nil {
			return
		}
		if !ok {
			_ = exportCloser.Abort()
			return
		}
		fileID, commitErr := exportCloser.Commit()
		if commitErr != nil {
			res.Status = config.JobStateFailed
			res.ErrorCode = config.ErrRuntimeIO
			res.ErrorMessage = commitErr.Error()
			return
		}
		res.ExportFileID = fileID
	}

	// 1. Cancellation / Timeout take top priority.
	if execRes.Canceled || errors.Is(execErr, context.Canceled) {
		commitExport(false)
		res.Status = config.JobStateCanceled
		res.ErrorCode = config.ErrCanceled
		res.ErrorMessage = "exécution annulée"
		return res
	}
	if execRes.TimedOut || errors.Is(execErr, context.DeadlineExceeded) {
		commitExport(false)
		res.Status = config.JobStateTimedOut
		res.ErrorCode = config.ErrTimeout
		res.ErrorMessage = "délai d'exécution dépassé"
		res.SuggestedActions = []config.ErrorActionID{config.ErrorActionIncreaseTimeout, config.ErrorActionReduceN}
		return res
	}

	// 2. Non-zero exit code or subprocess start failure.
	if execRes.ExitCode != 0 || execErr != nil {
		commitExport(false)
		if execRes.ExitCode == -1 && execErr != nil {
			res.Status = config.JobStateFailed
			if errors.Is(execErr, os.ErrNotExist) {
				res.ErrorCode = config.ErrBinaryMissing
				res.SuggestedActions = []config.ErrorActionID{config.ErrorActionBuildMissingTarget}
			} else {
				res.ErrorCode = config.ErrRuntimeIO
			}
			res.ErrorMessage = proc.RedactSecrets(execErr.Error())
			res.StderrExcerpt = adapters.BuildStderrExcerpt(execRes.StderrTail)
			return res
		}
		norm := NormalizePolyExit(execRes.ExitCode, execRes.StderrTail, "fib")
		res.ErrorCode = norm.Code
		res.ErrorMessage = norm.Message
		res.SuggestedActions = norm.SuggestedActions
		res.StderrExcerpt = norm.StderrExcerpt
		switch norm.Code {
		case config.ErrCanceled:
			res.Status = config.JobStateCanceled
		case config.ErrMismatch, config.ErrVerifyFailed:
			res.Status = config.JobStateVerifyFailed
		default:
			res.Status = config.JobStateFailed
		}
		return res
	}

	// 3. Parse --time output from stderr.
	stderrMu.Lock()
	fullStderr := stderrLines.String()
	stderrMu.Unlock()
	if fullStderr == "" {
		fullStderr = execRes.StderrTail
	}
	if ts, parseErr := ParseTimeStderr(fullStderr); parseErr == nil {
		ms := ts.TotalMS
		res.ComputeMS = &ms
	}

	// 4. Populate format-specific verified output.
	switch polyFormat {
	case "bin":
		if inspectErr != nil {
			commitExport(false)
			code := fibcapi.ErrorCodeOf(inspectErr)
			res.ErrorCode = code
			res.ErrorMessage = inspectErr.Error()
			switch code {
			case config.ErrCanceled:
				res.Status = config.JobStateCanceled
			case config.ErrTimeout:
				res.Status = config.JobStateTimedOut
			default:
				res.Status = config.JobStateVerifyFailed
			}
			return res
		}

		res.FramesCount = inspectResp.TotalFrames
		res.TotalBytes = config.FormatUint64Decimal(bytesRead.Load())
		res.SHA256 = inspectResp.StreamSHA256

		allOK := true
		allBinetOK := true
		primesCount := 0
		for _, f := range inspectResp.Frames {
			if !f.BinetOK {
				allBinetOK = false
				allOK = false
			}
			if len(f.Residues) > primesCount {
				primesCount = len(f.Residues)
			}
			for _, r := range f.Residues {
				if !r.OK {
					allOK = false
				}
			}
		}

		res.Proof = &config.ProofSummary{
			Verified:             allOK,
			ChallengePrimesCount: primesCount,
			BinetOK:              allBinetOK,
		}

		if len(inspectResp.Frames) > 0 {
			first := inspectResp.Frames[0]
			if mode == "single" && inspectResp.TotalFrames == 1 {
				res.Bitlen = first.Bitlen
				res.NumLimbs = first.NumLimbs
				res.SHA256 = first.SHA256
				res.Sci = first.Sci
				res.TotalBytes = first.ByteCount

				if decimalCap != nil && !decimalCap.overflowed {
					if bl, parseErr := strconv.ParseUint(first.Bitlen, 10, 64); parseErr == nil && bl <= fibcapi.MaxDecimalBitlen {
						if dec, decErr := fibcapi.DecodeDecimalBounded(bytes.NewReader(decimalCap.Bytes())); decErr == nil {
							res.DecimalPreview = dec
						}
					}
				}
			} else {
				res.FirstFramePreview = &config.FramePreview{
					N:      first.N,
					Bitlen: first.Bitlen,
					SHA256: first.SHA256,
				}
				last := inspectResp.Frames[len(inspectResp.Frames)-1]
				if inspectResp.LastFrame != nil {
					last = *inspectResp.LastFrame
				}
				res.LastFramePreview = &config.FramePreview{
					N:      last.N,
					Bitlen: last.Bitlen,
					SHA256: last.SHA256,
				}
			}
		}

		if !allOK {
			commitExport(false)
			res.Status = config.JobStateVerifyFailed
			res.ErrorCode = config.ErrVerifyFailed
			res.ErrorMessage = "échec de vérification FIBC (bornes de Binet ou résidus modulaires)"
			return res
		}

		res.Status = config.JobStateSucceeded
		commitExport(true)

	case "exp":
		res.TotalBytes = config.FormatUint64Decimal(bytesRead.Load())
		res.SHA256 = expSHA256
		res.FramesCount = expLines
		if mode == "single" {
			res.Sci = expSciSingle
		}
		res.Status = config.JobStateSucceeded

	case "none":
		res.TotalBytes = config.FormatUint64Decimal(bytesRead.Load())
		res.Status = config.JobStateSucceeded
	}

	config.AttachIndicatorsO1(&res, req.N)
	return res
}

func emitEvent(sink EventSink, jobID, eventType string, payload any) {
	if sink == nil {
		return
	}
	sink.Publish(jobID, eventType, payload)
}

func applyCodedError(res *config.TargetExecutionResult, err error) {
	res.Status = config.JobStateFailed
	var ce *CodedError
	if errors.As(err, &ce) {
		res.ErrorCode = ce.Code
		res.ErrorMessage = ce.Message
		res.SuggestedActions = ce.SuggestedActions
		return
	}
	res.ErrorCode = config.ErrRuntimeIO
	res.ErrorMessage = err.Error()
}

func formatCommandPreview(spec proc.CommandSpec) string {
	parts := make([]string, 0, 1+len(spec.Args))
	parts = append(parts, quoteArgIfNeeded(spec.Bin))
	for _, a := range spec.Args {
		parts = append(parts, quoteArgIfNeeded(a))
	}
	return strings.Join(parts, " ")
}

func quoteArgIfNeeded(s string) string {
	if s == "" {
		return `""`
	}
	if strings.ContainsAny(s, " \t\n\r\"") {
		return strconv.Quote(s)
	}
	return s
}

func firstNonEmptyLine(s string) string {
	for _, raw := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type countingReader struct {
	r     io.Reader
	count *atomic.Uint64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.count.Add(uint64(n))
	}
	return n, err
}

// cappedBuffer retains at most maxBytes without ever returning a write error.
type cappedBuffer struct {
	maxBytes   int
	buf        bytes.Buffer
	overflowed bool
}

func newCappedBuffer(maxBytes int) *cappedBuffer {
	return &cappedBuffer{maxBytes: maxBytes}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.overflowed {
		return len(p), nil
	}
	if c.buf.Len()+len(p) > c.maxBytes {
		c.overflowed = true
		c.buf.Reset()
		return len(p), nil
	}
	_, _ = c.buf.Write(p)
	return len(p), nil
}

func (c *cappedBuffer) Bytes() []byte {
	return c.buf.Bytes()
}

// confinedExportWriter streams raw FIBC bytes (or zstd-compressed bytes) into FileStore.ExportsDir()
// via os.Root, committing atomically on success and cleaning up on failure.
type confinedExportWriter struct {
	root    *os.Root
	tmpName string
	finalID string
	file    *os.File
	zw      *zstd.Encoder
	w       io.Writer
	closed  bool
}

func openConfinedExport(fs *fibcapi.FileStore, jobID string, target runner.TargetID, compressZstd bool) (*confinedExportWriter, error) {
	root, err := os.OpenRoot(fs.ExportsDir())
	if err != nil {
		return nil, fmt.Errorf("fibpoly: open exports os.Root: %w", err)
	}

	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	safeTarget := strings.ReplaceAll(string(target), ":", "-")
	prefix := safeTarget
	if jobID != "" {
		safeJob := sanitizeIDSegment(jobID)
		if safeJob != "" {
			prefix = safeJob + "-" + safeTarget
		}
	}
	ext := ".fibc"
	if compressZstd {
		ext = ".fibc.zst"
	}
	finalID := fmt.Sprintf("%s-%s%s", prefix, hex.EncodeToString(rnd[:]), ext)
	if len(finalID) > 128 {
		finalID = fmt.Sprintf("poly-%s%s", hex.EncodeToString(rnd[:]), ext)
	}
	tmpName := "." + finalID + ".tmp"

	f, err := root.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("fibpoly: create temp export %q: %w", tmpName, err)
	}

	cw := &confinedExportWriter{
		root:    root,
		tmpName: tmpName,
		finalID: finalID,
		file:    f,
		w:       f,
	}
	if compressZstd {
		zw, err := zstd.NewWriter(f, zstd.WithEncoderConcurrency(1))
		if err != nil {
			_ = f.Close()
			_ = root.Remove(tmpName)
			_ = root.Close()
			return nil, fmt.Errorf("fibpoly: init zstd encoder: %w", err)
		}
		cw.zw = zw
		cw.w = zw
	}
	return cw, nil
}

func (w *confinedExportWriter) Write(p []byte) (int, error) {
	return w.w.Write(p)
}

func (w *confinedExportWriter) Commit() (string, error) {
	if w.closed {
		return w.finalID, nil
	}
	w.closed = true
	var errs []error
	if w.zw != nil {
		if err := w.zw.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := w.file.Sync(); err != nil {
		errs = append(errs, err)
	}
	if err := w.file.Close(); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		_ = w.root.Remove(w.tmpName)
		_ = w.root.Close()
		return "", errors.Join(errs...)
	}
	if err := w.root.Rename(w.tmpName, w.finalID); err != nil {
		_ = w.root.Remove(w.tmpName)
		_ = w.root.Close()
		return "", fmt.Errorf("fibpoly: commit export %q: %w", w.finalID, err)
	}
	_ = w.root.Close()
	return w.finalID, nil
}

func (w *confinedExportWriter) Abort() error {
	if w.closed {
		return nil
	}
	w.closed = true
	if w.zw != nil {
		_ = w.zw.Close()
	}
	_ = w.file.Close()
	_ = w.root.Remove(w.tmpName)
	return w.root.Close()
}

func sanitizeIDSegment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < 48; i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return b.String()
}
