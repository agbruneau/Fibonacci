package suites

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
	"github.com/agbruneau/Fibonacci/tests/runner"
)

// ErrInvalidSuiteRequest is returned when a SuiteRequest fails whitelist or syntax validation.
var ErrInvalidSuiteRequest = errors.New("invalid suite request")

const maxPerTestOutputBytes = 4096

var allowedSuitePackages = []string{"conformance", "highvalue", "fibc", "runner"}

// EventSink receives real-time job SSE events (structurally matches scheduler.EventSink and api.SSEHub).
type EventSink interface {
	Publish(jobID, eventType string, payload any)
}

// CommandRunner matches proc.RunStreamed for deterministic unit testing.
type CommandRunner func(
	ctx context.Context,
	spec proc.CommandSpec,
	stdoutHandler func(io.Reader) error,
	stderrHandler func(io.Reader) error,
) (proc.ExecResult, error)

// SuiteRequest represents POST /api/v1/suites/run input (DashboardPRD.md FR-CONF-01, Q16).
type SuiteRequest struct {
	Tier       string   `json:"tier"`
	Short      bool     `json:"short,omitempty"`
	Packages   []string `json:"packages,omitempty"`
	RunFilter  string   `json:"run_filter,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// SuiteTestEvent matches the SSE `suite.test` payload schema (DashboardPRD.md §7.3).
type SuiteTestEvent struct {
	JobID      string  `json:"job_id"`
	Package    string  `json:"package"`
	Test       string  `json:"test"`
	Action     string  `json:"action"` // "run" | "pass" | "fail" | "skip"
	ElapsedSec float64 `json:"elapsed_sec"`
	Output     string  `json:"output,omitempty"`
}

// Adapter executes strictly local 0-CU `go test -v -json -count=1` suites under tests/.
type Adapter struct {
	repoRoot   string
	reportsDir string
	goBin      string
	runner     CommandRunner
}

// NewAdapter constructs a suites Adapter invoking `go` in `<repoRoot>/tests`.
func NewAdapter(repoRoot, reportsDir string) *Adapter {
	return NewAdapterWithRunner(repoRoot, reportsDir, "go", nil)
}

// NewAdapterWithRunner constructs a suites Adapter with a custom go binary and CommandRunner.
func NewAdapterWithRunner(repoRoot, reportsDir, goBin string, runFn CommandRunner) *Adapter {
	if strings.TrimSpace(goBin) == "" {
		goBin = "go"
	}
	if runFn == nil {
		runFn = proc.RunStreamed
	}
	return &Adapter{
		repoRoot:   repoRoot,
		reportsDir: reportsDir,
		goBin:      goBin,
		runner:     runFn,
	}
}

// RequiresHeavyLocks reports whether executing tier must acquire heavyRamMu + gpuLocalMu (Q16).
func RequiresHeavyLocks(tier runner.Tier) bool {
	return tier == runner.TierHigh || tier == runner.TierExtreme || tier == runner.TierUltra
}

// ValidateRequest strictly validates tier (no silent fallback, RF-BE-07), package whitelist, and -run regex.
func (a *Adapter) ValidateRequest(req SuiteRequest) (runner.Tier, []string, error) {
	tier, err := preflight.ValidateTier(req.Tier)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrInvalidSuiteRequest, err)
	}

	if req.RunFilter != "" {
		if err := preflight.ValidateRunFilter(req.RunFilter); err != nil {
			return "", nil, fmt.Errorf("%w: %v", ErrInvalidSuiteRequest, err)
		}
	}

	selected := req.Packages
	if len(selected) == 0 {
		selected = allowedSuitePackages
	}

	seen := make(map[string]struct{}, len(selected))
	pkgArgs := make([]string, 0, len(selected))
	for _, raw := range selected {
		pkg := strings.TrimSpace(raw)
		if !isAllowedSuitePackage(pkg) {
			return "", nil, fmt.Errorf("%w: paquet de suite non autorisé %q", ErrInvalidSuiteRequest, raw)
		}
		if _, dup := seen[pkg]; dup {
			continue
		}
		seen[pkg] = struct{}{}
		pkgArgs = append(pkgArgs, "./"+pkg)
	}

	return tier, pkgArgs, nil
}

// BuildCommandSpec constructs the shell-free `go test -v -json -count=1` CommandSpec and report path.
func (a *Adapter) BuildCommandSpec(jobID string, req SuiteRequest) (proc.CommandSpec, string, error) {
	if !store.IsValidFileID(jobID) {
		return proc.CommandSpec{}, "", fmt.Errorf("%w: identifiant de job invalide %q", ErrInvalidSuiteRequest, jobID)
	}

	tier, pkgArgs, err := a.ValidateRequest(req)
	if err != nil {
		return proc.CommandSpec{}, "", err
	}

	args := make([]string, 0, 6+len(pkgArgs))
	args = append(args, "test", "-v", "-json", "-count=1")
	if req.Short {
		args = append(args, "-short")
	}
	if req.RunFilter != "" {
		args = append(args, "-run="+req.RunFilter)
	}
	args = append(args, pkgArgs...)

	reportPath := ""
	if strings.TrimSpace(a.reportsDir) != "" {
		reportPath = filepath.Join(a.reportsDir, jobID+".json")
	}

	env := buildSuiteEnv(os.Environ(), a.repoRoot, string(tier), reportPath)

	spec := proc.CommandSpec{
		Bin:         a.goBin,
		Args:        args,
		Dir:         filepath.Join(a.repoRoot, "tests"),
		Env:         env,
		IsWSL:       false,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	return spec, reportPath, nil
}

// RunSuite executes the validated tests/ suite, streaming `suite.test` SSE events line-by-line
// and returning the completed JobRecord (strictly local, TotalCUDelta == 0).
func (a *Adapter) RunSuite(ctx context.Context, jobID string, req SuiteRequest, sink EventSink) (config.JobRecord, error) {
	spec, _, err := a.BuildCommandSpec(jobID, req)
	if err != nil {
		return config.JobRecord{}, err
	}

	if a.reportsDir != "" {
		if mkErr := os.MkdirAll(a.reportsDir, 0o700); mkErr != nil {
			return config.JobRecord{}, fmt.Errorf("suites: create reports dir: %w", mkErr)
		}
	}

	if req.TimeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutSec)*time.Second)
		defer cancel()
	}

	startedAt := time.Now().UTC()
	preview := proc.RedactSecrets(strings.Join(append([]string{spec.Bin}, spec.Args...), " "))

	var (
		passedTests  int
		failedTests  int
		skippedTests int
	)

	testOutputs := make(map[string]*strings.Builder)
	stderrWriter := proc.NewLineCapWriter(proc.DefaultMaxLines, proc.DefaultMaxLogBytes, func(line string) {
		if sink != nil {
			sink.Publish(jobID, "target.log", map[string]any{
				"job_id":    jobID,
				"target_id": "tests:suite",
				"stream":    "stderr",
				"line":      proc.RedactSecrets(line),
				"level":     "warn",
			})
		}
	})

	execRes, runErr := a.runner(
		ctx,
		spec,
		func(r io.Reader) error {
			return decodeGoTestStream(r, jobID, sink, testOutputs, &passedTests, &failedTests, &skippedTests)
		},
		func(r io.Reader) error {
			_, cpErr := io.Copy(stderrWriter, r)
			stderrWriter.Flush()
			return cpErr
		},
	)

	finishedAt := time.Now().UTC()
	wallMS := float64(execRes.Duration.Milliseconds())
	if wallMS <= 0 {
		wallMS = float64(finishedAt.Sub(startedAt).Milliseconds())
	}

	state := config.JobStateSucceeded
	var errCode config.ErrorCode
	errMsg := ""

	switch {
	case execRes.Canceled || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)):
		state = config.JobStateCanceled
		errCode = config.ErrCanceled
		errMsg = "suite de tests annulée"
	case execRes.TimedOut || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)):
		state = config.JobStateTimedOut
		errCode = config.ErrTimeout
		errMsg = "délai dépassé pour la suite de tests"
	case runErr != nil || execRes.ExitCode != 0 || failedTests > 0:
		state = config.JobStateFailed
		errCode = config.ErrSuiteFailed
		errMsg = fmt.Sprintf("suite en échec (pass=%d, fail=%d, skip=%d)", passedTests, failedTests, skippedTests)
		if execRes.StderrTail != "" {
			errMsg = errMsg + ": " + firstLine(execRes.StderrTail)
		}
	}

	return config.JobRecord{
		ID:         jobID,
		Kind:       config.JobKindSuite,
		State:      state,
		CreatedAt:  startedAt.Format(time.RFC3339Nano),
		StartedAt:  startedAt.Format(time.RFC3339Nano),
		FinishedAt: finishedAt.Format(time.RFC3339Nano),
		Request:    req,
		Results: []config.TargetExecutionResult{
			{
				TargetID:       runner.TargetID("tests:" + req.Tier),
				Status:         state,
				ErrorCode:      errCode,
				ErrorMessage:   errMsg,
				ExitCode:       execRes.ExitCode,
				CommandPreview: preview,
				WallMS:         wallMS,
				CUDelta:        0,
			},
		},
		TotalCUDelta: 0,
	}, nil
}

// RunSuite is a package-level convenience wrapper around NewAdapter(repoRoot, reportsDir).RunSuite.
func RunSuite(ctx context.Context, repoRoot, reportsDir, jobID string, req SuiteRequest, sink EventSink) (config.JobRecord, error) {
	return NewAdapter(repoRoot, reportsDir).RunSuite(ctx, jobID, req, sink)
}

type goTestJSONEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

func decodeGoTestStream(
	r io.Reader,
	jobID string,
	sink EventSink,
	outputs map[string]*strings.Builder,
	passed, failed, skipped *int,
) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		rawLine, readErr := br.ReadBytes('\n')
		if len(rawLine) > 0 {
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				var ev goTestJSONEvent
				if err := json.Unmarshal(trimmed, &ev); err != nil {
					if sink != nil {
						sink.Publish(jobID, "target.log", map[string]any{
							"job_id":    jobID,
							"target_id": "tests:suite",
							"stream":    "stdout",
							"line":      proc.RedactSecrets(string(trimmed)),
							"level":     "info",
						})
					}
				} else {
					handleGoTestEvent(ev, jobID, sink, outputs, passed, failed, skipped)
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func handleGoTestEvent(
	ev goTestJSONEvent,
	jobID string,
	sink EventSink,
	outputs map[string]*strings.Builder,
	passed, failed, skipped *int,
) {
	if ev.Test == "" {
		return
	}

	key := ev.Package + "::" + ev.Test
	switch ev.Action {
	case "run":
		outputs[key] = &strings.Builder{}
		if sink != nil {
			sink.Publish(jobID, "suite.test", SuiteTestEvent{
				JobID:   jobID,
				Package: ev.Package,
				Test:    ev.Test,
				Action:  "run",
			})
		}
	case "output":
		b, ok := outputs[key]
		if !ok {
			b = &strings.Builder{}
			outputs[key] = b
		}
		if b.Len() < maxPerTestOutputBytes {
			rem := maxPerTestOutputBytes - b.Len()
			chunk := proc.RedactSecrets(ev.Output)
			if len(chunk) > rem {
				chunk = chunk[:rem]
			}
			b.WriteString(chunk)
		}
	case "pass", "fail", "skip":
		switch ev.Action {
		case "pass":
			*passed++
		case "fail":
			*failed++
		case "skip":
			*skipped++
		}
		outText := ""
		if b, ok := outputs[key]; ok {
			if ev.Action == "fail" || ev.Action == "skip" {
				outText = strings.TrimSpace(b.String())
			}
			delete(outputs, key)
		}
		if sink != nil {
			sink.Publish(jobID, "suite.test", SuiteTestEvent{
				JobID:      jobID,
				Package:    ev.Package,
				Test:       ev.Test,
				Action:     ev.Action,
				ElapsedSec: ev.Elapsed,
				Output:     outText,
			})
		}
	}
}

func isAllowedSuitePackage(pkg string) bool {
	for _, allowed := range allowedSuitePackages {
		if pkg == allowed {
			return true
		}
	}
	return false
}

func buildSuiteEnv(base []string, repoRoot, tier, reportPath string) []string {
	out := make([]string, 0, len(base)+4)
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(k) {
		case "FIB_TEST_TIER", "FIB_AUTO_BUILD", "FIB_REPORT_PATH", "FIB_MONOREPO_ROOT":
			continue
		}
		out = append(out, kv)
	}
	out = append(out,
		"FIB_TEST_TIER="+tier,
		"FIB_AUTO_BUILD=0",
	)
	if repoRoot != "" {
		out = append(out, "FIB_MONOREPO_ROOT="+repoRoot)
	}
	if reportPath != "" {
		out = append(out, "FIB_REPORT_PATH="+reportPath)
	}
	return out
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
