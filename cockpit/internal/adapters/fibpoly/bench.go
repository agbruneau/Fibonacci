package fibpoly

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// Valid FibPolyglotte implementation identifiers and differential dimensions.
var (
	validPolyLangs = map[string]bool{
		"go":   true,
		"rust": true,
		"ts":   true,
		"py":   true,
	}
	validDiffDimensions = map[string]bool{
		"grammaire":     true,
		"valeurs":       true,
		"environnement": true,
		"descripteurs":  true,
	}
)

// DifferentielRequest configures `node contracts/differentiel.ts` (FR-POLY-02).
type DifferentielRequest struct {
	JobID      string   `json:"job_id,omitempty"`
	Targets    []string `json:"targets,omitempty"`    // >= 2 of go|rust|ts|py (empty = all present)
	Dimensions []string `json:"dimensions,omitempty"` // grammaire|valeurs|environnement|descripteurs (repeatable)
	Tokens     *int     `json:"tokens,omitempty"`     // --jetons K (>= 0; nil = CLI default 2)
	Revision   string   `json:"revision,omitempty"`   // --revision REF (validated via git rev-parse)
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// DifferentielResult captures the execution outcome and parsed symmetric groups of differentiel.ts.
type DifferentielResult struct {
	ExitCode       int                `json:"exit_code"`
	Status         string             `json:"status"`
	ErrorCode      config.ErrorCode   `json:"error_code,omitempty"`
	ErrorMessage   string             `json:"error_message,omitempty"`
	CommandPreview string             `json:"command_preview"`
	WallMS         float64            `json:"wall_ms"`
	StderrTail     string             `json:"stderr_tail,omitempty"`
	Report         DifferentielReport `json:"report"`
}

// EchelleRequest configures `node contracts/echelle.ts` (FR-POLY-03).
type EchelleRequest struct {
	JobID       string   `json:"job_id,omitempty"`
	Targets     []string `json:"targets,omitempty"` // subset of go|rust|ts|py
	Scales      []string `json:"scales,omitempty"`  // "1M".."10B" or "1000000".."10000000000"
	UseTSBridge bool     `json:"use_ts_bridge,omitempty"`
	TimeoutSec  int      `json:"timeout_sec,omitempty"`
}

// EchelleResult captures the execution outcome and parsed scale certification report.
type EchelleResult struct {
	ExitCode       int              `json:"exit_code"`
	Status         string           `json:"status"`
	ErrorCode      config.ErrorCode `json:"error_code,omitempty"`
	ErrorMessage   string           `json:"error_message,omitempty"`
	CommandPreview string           `json:"command_preview"`
	WallMS         float64          `json:"wall_ms"`
	StderrTail     string           `json:"stderr_tail,omitempty"`
	Report         EchelleReport    `json:"report"`
}

// BenchRequest configures `node contracts/bench.ts` in standard or A/B `--contre REF` mode (FR-POLY-04).
type BenchRequest struct {
	JobID       string   `json:"job_id,omitempty"`
	Targets     []string `json:"targets,omitempty"`   // subset of go|rust|ts|py
	Runs        int      `json:"runs,omitempty"`      // 0 => default (11 std, 100 A/B); odd in A/B rounded to even >= 2
	ContreRef   string   `json:"contre_ref,omitempty"` // git ref for --contre REF
	UseTSBridge bool     `json:"use_ts_bridge,omitempty"`
	TimeoutSec  int      `json:"timeout_sec,omitempty"`
}

// BenchResult captures the execution outcome and parsed benchmark / A/B report.
type BenchResult struct {
	ExitCode       int              `json:"exit_code"`
	Status         string           `json:"status"`
	ErrorCode      config.ErrorCode `json:"error_code,omitempty"`
	ErrorMessage   string           `json:"error_message,omitempty"`
	CommandPreview string           `json:"command_preview"`
	WallMS         float64          `json:"wall_ms"`
	StderrTail     string           `json:"stderr_tail,omitempty"`
	Report         BenchReport      `json:"report"`
}

// CleanResult captures the outcome of `CleanRevisions` (`node contracts/bench.ts --nettoyer`).
type CleanResult struct {
	ExitCode       int              `json:"exit_code"`
	RemovedEntries int              `json:"removed_entries"`
	Message        string           `json:"message"`
	CommandPreview string           `json:"command_preview"`
	WallMS         float64          `json:"wall_ms"`
	ErrorCode      config.ErrorCode `json:"error_code,omitempty"`
	ErrorMessage   string           `json:"error_message,omitempty"`
}

// NormalizePolyLangs validates and deduplicates target language identifiers ("go"|"rust"|"ts"|"py"),
// also accepting cockpit TargetID prefixes ("poly:go" -> "go").
func NormalizePolyLangs(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		id := strings.ToLower(strings.TrimSpace(item))
		id = strings.TrimPrefix(id, "poly:")
		if !validPolyLangs[id] {
			return nil, &CodedError{
				Code:    config.ErrUsage,
				Field:   "targets",
				Message: fmt.Sprintf("implémentation FibPolyglotte inconnue %q (attendu go, rust, ts ou py)", item),
			}
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// verifyGitCommit validates ref syntax (SEC-VAL-01) and confirms it resolves to a commit
// via `git rev-parse --verify --end-of-options <ref>^{commit}` without shell invocation.
func (a *Adapter) verifyGitCommit(ctx context.Context, ref string) (string, error) {
	if err := preflight.ValidateGitRefSyntax(ref); err != nil {
		return "", &CodedError{
			Code:    config.ErrUsage,
			Field:   "ref",
			Message: err.Error(),
			Cause:   err,
		}
	}
	spec := proc.CommandSpec{
		Bin:  a.effectiveGitBin(),
		Args: []string{"rev-parse", "--verify", "--end-of-options", ref + "^{commit}"},
		Dir:  a.effectiveRepoRoot(),
	}
	var stdoutBuf bytes.Buffer
	res, err := a.effectiveRunner()(
		ctx,
		spec,
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdoutBuf, io.LimitReader(r, 4096))
			return copyErr
		},
		nil,
	)
	if err != nil || res.ExitCode != 0 {
		msg := firstNonEmptyLine(res.StderrTail)
		if msg == "" {
			msg = fmt.Sprintf("révision git introuvable ou invalide : %q", ref)
		}
		return "", &CodedError{
			Code:    config.ErrUsage,
			Field:   "ref",
			Message: msg,
			Cause:   err,
		}
	}
	sha := strings.TrimSpace(stdoutBuf.String())
	if sha == "" {
		return "", &CodedError{
			Code:    config.ErrUsage,
			Field:   "ref",
			Message: fmt.Sprintf("révision git %q ne résout vers aucun commit", ref),
		}
	}
	return sha, nil
}

// RunDifferentiel executes `node contracts/differentiel.ts` directly in FibPolyglotte (Task 20b).
func RunDifferentiel(ctx context.Context, repoRoot string, req DifferentielRequest, sink EventSink) (DifferentielResult, error) {
	return newAdapterForRoot(repoRoot).RunDifferentiel(ctx, req, sink)
}

// RunDifferentiel executes `node contracts/differentiel.ts` with strict K09 Windows guard,
// repeatable `--dimension`, `--jetons K`, validated `--revision REF`, and symmetric group parsing.
func (a *Adapter) RunDifferentiel(ctx context.Context, req DifferentielRequest, sink EventSink) (DifferentielResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	langs, err := NormalizePolyLangs(req.Targets)
	if err != nil {
		return DifferentielResult{}, err
	}
	if len(langs) == 1 {
		return DifferentielResult{}, &CodedError{
			Code:    config.ErrUsage,
			Field:   "targets",
			Message: fmt.Sprintf("differentiel.ts requiert au moins deux implémentations (reçu : %s)", langs[0]),
		}
	}

	dims := make([]string, 0, len(req.Dimensions))
	seenDims := make(map[string]struct{}, len(req.Dimensions))
	for _, rawDim := range req.Dimensions {
		dim := strings.ToLower(strings.TrimSpace(rawDim))
		if !validDiffDimensions[dim] {
			return DifferentielResult{}, &CodedError{
				Code:    config.ErrUsage,
				Field:   "dimensions",
				Message: fmt.Sprintf("dimension differentiel inconnue %q (attendu grammaire, valeurs, environnement ou descripteurs)", rawDim),
			}
		}
		// K09: descripteurs closes fd 2 via /bin/sh (POSIX-only) and fails on Windows.
		if dim == "descripteurs" && a.effectiveGOOS() == "windows" {
			return DifferentielResult{}, &CodedError{
				Code:    config.ErrUsage,
				Field:   "dimensions",
				Message: "K09 : la dimension 'descripteurs' est POSIX uniquement et indisponible sous Windows",
			}
		}
		if _, dup := seenDims[dim]; !dup {
			seenDims[dim] = struct{}{}
			dims = append(dims, dim)
		}
	}

	if req.Tokens != nil && *req.Tokens < 0 {
		return DifferentielResult{}, &CodedError{
			Code:    config.ErrUsage,
			Field:   "tokens",
			Message: fmt.Sprintf("--jetons doit être un entier >= 0 (reçu : %d)", *req.Tokens),
		}
	}

	if req.Revision != "" {
		if _, err := a.verifyGitCommit(ctx, req.Revision); err != nil {
			return DifferentielResult{}, err
		}
	}

	args := make([]string, 0, 1+len(langs)+2*len(dims)+4)
	args = append(args, "contracts/differentiel.ts")
	args = append(args, langs...)
	for _, dim := range dims {
		args = append(args, "--dimension", dim)
	}
	if req.Tokens != nil {
		args = append(args, "--jetons", strconv.Itoa(*req.Tokens))
	}
	if req.Revision != "" {
		args = append(args, "--revision", req.Revision)
	}

	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: args,
		Dir:  a.polyDir(),
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	var stdoutBuf bytes.Buffer
	execRes, execErr := a.runHarnessCommand(runCtx, req.JobID, "fibpoly:differentiel", spec, sink, &stdoutBuf)

	out := DifferentielResult{
		ExitCode:       execRes.ExitCode,
		CommandPreview: proc.RedactSecrets(formatCommandPreview(spec)),
		WallMS:         float64(execRes.Duration.Microseconds()) / 1000.0,
		StderrTail:     execRes.StderrTail,
	}

	if stdoutBuf.Len() > 0 {
		if parsed, parseErr := ParseDifferentielOutput(&stdoutBuf); parseErr == nil {
			out.Report = parsed
		}
	}

	status, code, msg := classifyHarnessOutcome(execRes, execErr, "differentiel")
	out.Status = status
	out.ErrorCode = code
	out.ErrorMessage = msg

	if code != "" {
		return out, &CodedError{Code: code, Message: msg, Cause: execErr}
	}
	return out, nil
}

// RunEchelle executes `node contracts/echelle.ts` (with optional Phase 3 TS bridge fallback) in FibPolyglotte.
func RunEchelle(ctx context.Context, repoRoot string, req EchelleRequest, sink EventSink) (EchelleResult, error) {
	return newAdapterForRoot(repoRoot).RunEchelle(ctx, req, sink)
}

// RunEchelle converts scale labels (1M..10B) to decimal integers and runs `echelle.ts`
// (or the read-only TS bridge when enabled and Node >= 24.2, with automatic fallback to CLI).
func (a *Adapter) RunEchelle(ctx context.Context, req EchelleRequest, sink EventSink) (EchelleResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	langs, err := NormalizePolyLangs(req.Targets)
	if err != nil {
		return EchelleResult{}, err
	}
	decimalScales, err := ConvertScaleLabels(req.Scales)
	if err != nil {
		return EchelleResult{}, err
	}

	harnessArgs := make([]string, 0, len(langs)+len(decimalScales))
	harnessArgs = append(harnessArgs, langs...)
	harnessArgs = append(harnessArgs, decimalScales...)

	runCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	// Optional Phase 3 read-only TS bridge (Task 30): transparent fallback to V1 CLI if unavailable.
	if a.enableTSBridge || req.UseTSBridge {
		start := time.Now()
		rawJSON, bridgeErr := a.RunViaTSBridge(runCtx, "echelle", harnessArgs)
		if bridgeErr == nil {
			parsed, parseErr := ParseBridgeEchelleJSON(rawJSON)
			if parseErr == nil {
				out := EchelleResult{
					ExitCode:       0,
					Status:         config.JobStateSucceeded,
					CommandPreview: proc.RedactSecrets(fmt.Sprintf("%s tools/fibpoly_bridge.ts echelle %s", a.effectiveNodeBin(), strings.Join(harnessArgs, " "))),
					WallMS:         float64(time.Since(start).Microseconds()) / 1000.0,
					Report:         parsed,
				}
				if !parsed.GlobalPass {
					out.ExitCode = 1
					out.Status = config.JobStateFailed
					out.ErrorCode = config.ErrSuiteFailed
					out.ErrorMessage = "certification echelle en échec"
					return out, &CodedError{Code: config.ErrSuiteFailed, Message: out.ErrorMessage}
				}
				return out, nil
			}
		} else if !errors.Is(bridgeErr, ErrBridgeUnavailable) {
			var ce *CodedError
			if errors.As(bridgeErr, &ce) && ce.Code == config.ErrUsage {
				return EchelleResult{}, bridgeErr
			}
			// Otherwise fall through transparently to V1 CLI parser.
		}
	}

	args := make([]string, 0, 1+len(harnessArgs))
	args = append(args, "contracts/echelle.ts")
	args = append(args, harnessArgs...)

	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: args,
		Dir:  a.polyDir(),
	}

	var stdoutBuf bytes.Buffer
	execRes, execErr := a.runHarnessCommand(runCtx, req.JobID, "fibpoly:echelle", spec, sink, &stdoutBuf)

	out := EchelleResult{
		ExitCode:       execRes.ExitCode,
		CommandPreview: proc.RedactSecrets(formatCommandPreview(spec)),
		WallMS:         float64(execRes.Duration.Microseconds()) / 1000.0,
		StderrTail:     execRes.StderrTail,
	}

	if stdoutBuf.Len() > 0 {
		if parsed, parseErr := ParseEchelleOutput(&stdoutBuf); parseErr == nil {
			out.Report = parsed
		}
	}

	status, code, msg := classifyHarnessOutcome(execRes, execErr, "echelle")
	out.Status = status
	out.ErrorCode = code
	out.ErrorMessage = msg

	if code != "" {
		return out, &CodedError{Code: code, Message: msg, Cause: execErr}
	}
	return out, nil
}

// RunBench executes `node contracts/bench.ts` in standard or A/B `--contre REF` mode.
func RunBench(ctx context.Context, repoRoot string, req BenchRequest, sink EventSink) (BenchResult, error) {
	return newAdapterForRoot(repoRoot).RunBench(ctx, req, sink)
}

// RunBench validates targets/runs/git ref, enforces even rounding >= 2 and wall-only semantics
// for `--contre REF` (Q18), and supports optional Phase 3 TS bridge with CLI fallback.
func (a *Adapter) RunBench(ctx context.Context, req BenchRequest, sink EventSink) (BenchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	langs, err := NormalizePolyLangs(req.Targets)
	if err != nil {
		return BenchResult{}, err
	}
	if req.Runs < 0 {
		return BenchResult{}, &CodedError{
			Code:    config.ErrUsage,
			Field:   "runs",
			Message: fmt.Sprintf("--runs doit être >= 1 (reçu : %d)", req.Runs),
		}
	}

	isAB := strings.TrimSpace(req.ContreRef) != ""
	var (
		requestedRuns int
		effectiveRuns int
		roundedEven   bool
		roundingNote  string
	)
	if isAB {
		if _, err := a.verifyGitCommit(ctx, req.ContreRef); err != nil {
			return BenchResult{}, err
		}
		if req.Runs == 0 {
			effectiveRuns = 100
		} else {
			requestedRuns = req.Runs
			effectiveRuns = req.Runs
			if effectiveRuns%2 == 1 {
				effectiveRuns++
				roundedEven = true
				roundingNote = fmt.Sprintf("--runs %d est impair sous --contre, arrondi à %d paires (pair >= 2)", requestedRuns, effectiveRuns)
			}
		}
	} else {
		if req.Runs == 0 {
			effectiveRuns = 11
		} else {
			requestedRuns = req.Runs
			effectiveRuns = req.Runs
		}
	}

	harnessArgs := make([]string, 0, len(langs)+4)
	harnessArgs = append(harnessArgs, langs...)
	if req.Runs > 0 {
		harnessArgs = append(harnessArgs, "--runs", strconv.Itoa(effectiveRuns))
	}
	if isAB {
		harnessArgs = append(harnessArgs, "--contre", req.ContreRef)
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	// Optional Phase 3 read-only TS bridge (Task 30): transparent fallback to V1 CLI if unavailable.
	if a.enableTSBridge || req.UseTSBridge {
		start := time.Now()
		rawJSON, bridgeErr := a.RunViaTSBridge(runCtx, "bench", harnessArgs)
		if bridgeErr == nil {
			parsed, parseErr := ParseBridgeBenchJSON(rawJSON)
			if parseErr == nil {
				if roundedEven {
					parsed.RequestedRuns = requestedRuns
					parsed.EffectiveRuns = effectiveRuns
					parsed.RoundedEven = true
					parsed.RoundingNote = roundingNote
				}
				if isAB {
					parsed.Mode = "ab"
					parsed.WallOnly = true
					enforceBenchABWallOnly(&parsed)
				}
				return BenchResult{
					ExitCode:       0,
					Status:         config.JobStateSucceeded,
					CommandPreview: proc.RedactSecrets(fmt.Sprintf("%s tools/fibpoly_bridge.ts bench %s", a.effectiveNodeBin(), strings.Join(harnessArgs, " "))),
					WallMS:         float64(time.Since(start).Microseconds()) / 1000.0,
					Report:         parsed,
				}, nil
			}
		} else if !errors.Is(bridgeErr, ErrBridgeUnavailable) {
			var ce *CodedError
			if errors.As(bridgeErr, &ce) && ce.Code == config.ErrUsage {
				return BenchResult{}, bridgeErr
			}
			// Fall through transparently to V1 CLI parser.
		}
	}

	args := make([]string, 0, 1+len(harnessArgs))
	args = append(args, "contracts/bench.ts")
	args = append(args, harnessArgs...)

	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: args,
		Dir:  a.polyDir(),
	}

	var stdoutBuf bytes.Buffer
	execRes, execErr := a.runHarnessCommand(runCtx, req.JobID, "fibpoly:bench", spec, sink, &stdoutBuf)

	out := BenchResult{
		ExitCode:       execRes.ExitCode,
		CommandPreview: proc.RedactSecrets(formatCommandPreview(spec)),
		WallMS:         float64(execRes.Duration.Microseconds()) / 1000.0,
		StderrTail:     execRes.StderrTail,
	}

	if stdoutBuf.Len() > 0 {
		var (
			parsed   BenchReport
			parseErr error
		)
		if isAB {
			parsed, parseErr = ParseBenchABOutput(&stdoutBuf)
		} else {
			parsed, parseErr = ParseBenchStandardOutput(&stdoutBuf)
		}
		if parseErr == nil {
			if parsed.EffectiveRuns == 0 {
				parsed.EffectiveRuns = effectiveRuns
			}
			if requestedRuns > 0 {
				parsed.RequestedRuns = requestedRuns
			}
			if roundedEven {
				parsed.RoundedEven = true
				parsed.RoundingNote = roundingNote
			} else if strings.Contains(execRes.StderrTail, "arrondi à") {
				parsed.RoundedEven = true
				parsed.RoundingNote = firstNonEmptyLine(execRes.StderrTail)
			}
			if isAB {
				parsed.Mode = "ab"
				parsed.WallOnly = true
				enforceBenchABWallOnly(&parsed)
			}
			out.Report = parsed
		}
	} else if isAB {
		out.Report = BenchReport{
			Mode:          "ab",
			WallOnly:      true,
			RequestedRuns: requestedRuns,
			EffectiveRuns: effectiveRuns,
			RoundedEven:   roundedEven,
			RoundingNote:  roundingNote,
			Ref:           req.ContreRef,
			Source:        "cli",
		}
	}

	status, code, msg := classifyHarnessOutcome(execRes, execErr, "bench")
	out.Status = status
	out.ErrorCode = code
	out.ErrorMessage = msg

	if code != "" {
		return out, &CodedError{Code: code, Message: msg, Cause: execErr}
	}
	return out, nil
}

// CleanRevisions removes extracted FibPolyglotte git revisions exclusively by invoking
// `node contracts/bench.ts --nettoyer` (alone, zero extra flags, zero direct filesystem deletion)
// to protect the Windows `node_modules` junction inside `.build/revisions/<sha>` (K10, SEC-FS-02).
func CleanRevisions(ctx context.Context, repoRoot string) (CleanResult, error) {
	return newAdapterForRoot(repoRoot).CleanRevisions(ctx)
}

// CleanRevisions executes exclusively `node contracts/bench.ts --nettoyer` with cwd = FibPolyglotte.
func (a *Adapter) CleanRevisions(ctx context.Context) (CleanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	// K10 / SEC-FS-02: strictly `node contracts/bench.ts --nettoyer` with NO other flags.
	spec := proc.CommandSpec{
		Bin:  a.effectiveNodeBin(),
		Args: []string{"contracts/bench.ts", "--nettoyer"},
		Dir:  a.polyDir(),
	}

	var stdoutBuf bytes.Buffer
	execRes, execErr := a.effectiveRunner()(
		ctx,
		spec,
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdoutBuf, io.LimitReader(r, 64*1024))
			return copyErr
		},
		nil,
	)

	removed, msg := ParseCleanOutput(stdoutBuf.String())
	res := CleanResult{
		ExitCode:       execRes.ExitCode,
		RemovedEntries: removed,
		Message:        msg,
		CommandPreview: proc.RedactSecrets(formatCommandPreview(spec)),
		WallMS:         float64(execRes.Duration.Microseconds()) / 1000.0,
	}

	_, code, errMsg := classifyHarnessOutcome(execRes, execErr, "bench")
	res.ErrorCode = code
	res.ErrorMessage = errMsg
	if code != "" {
		return res, &CodedError{Code: code, Message: errMsg, Cause: execErr}
	}
	return res, nil
}

func (a *Adapter) runHarnessCommand(
	ctx context.Context,
	jobID string,
	targetLabel string,
	spec proc.CommandSpec,
	sink EventSink,
	stdoutBuf *bytes.Buffer,
) (proc.ExecResult, error) {
	cmdPreview := proc.RedactSecrets(formatCommandPreview(spec))
	emitEvent(sink, jobID, "target.started", map[string]any{
		"job_id":          jobID,
		"target_id":       targetLabel,
		"command_preview": cmdPreview,
		"started_at":      time.Now().UTC().Format(time.RFC3339Nano),
	})

	stdoutHandler := func(r io.Reader) error {
		lw := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
			redacted := proc.RedactSecrets(line)
			stdoutBuf.WriteString(redacted)
			stdoutBuf.WriteByte('\n')
			emitEvent(sink, jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": targetLabel,
				"stream":    "stdout",
				"line":      redacted,
				"level":     "info",
			})
		})
		_, copyErr := io.Copy(lw, r)
		lw.Flush()
		return copyErr
	}

	stderrHandler := func(r io.Reader) error {
		lw := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
			redacted := proc.RedactSecrets(line)
			emitEvent(sink, jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": targetLabel,
				"stream":    "stderr",
				"line":      redacted,
				"level":     "warn",
			})
		})
		_, copyErr := io.Copy(lw, r)
		lw.Flush()
		return copyErr
	}

	return a.effectiveRunner()(ctx, spec, stdoutHandler, stderrHandler)
}

func classifyHarnessOutcome(execRes proc.ExecResult, execErr error, subcmd string) (status string, code config.ErrorCode, msg string) {
	if execRes.Canceled || errors.Is(execErr, context.Canceled) {
		return config.JobStateCanceled, config.ErrCanceled, "exécution annulée"
	}
	if execRes.TimedOut || errors.Is(execErr, context.DeadlineExceeded) {
		return config.JobStateTimedOut, config.ErrTimeout, "délai d'exécution dépassé"
	}
	if execRes.ExitCode == 0 && execErr == nil {
		return config.JobStateSucceeded, "", ""
	}
	if execRes.ExitCode == -1 && execErr != nil {
		if errors.Is(execErr, os.ErrNotExist) {
			return config.JobStateFailed, config.ErrBinaryMissing, proc.RedactSecrets(execErr.Error())
		}
		return config.JobStateFailed, config.ErrRuntimeIO, proc.RedactSecrets(execErr.Error())
	}
	norm := NormalizePolyExit(execRes.ExitCode, execRes.StderrTail, subcmd)
	switch norm.Code {
	case config.ErrCanceled:
		return config.JobStateCanceled, norm.Code, norm.Message
	default:
		return config.JobStateFailed, norm.Code, norm.Message
	}
}

func enforceBenchABWallOnly(r *BenchReport) {
	r.WallOnly = true
	for i := range r.ABTargets {
		for j := range r.ABTargets[i].Rows {
			r.ABTargets[i].Rows[j].ComputeMS = nil
		}
	}
}
