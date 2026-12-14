package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
)

// ColabSubcommandConfig holds parsed options for `fibcpugpu colab <subcommand>`.
type ColabSubcommandConfig struct {
	Subcommand  string
	ColabConfig string
	Yes         bool
	CheckMCP    bool
	JSON        bool
	Quiet       bool
}

// ColabDoctorJSON holds the schema_version=1 JSON output of `fibcpugpu colab doctor --json`.
type ColabDoctorJSON struct {
	SchemaVersion int           `json:"schema_version"`
	Command       string        `json:"command"`
	OK            bool          `json:"ok"`
	Checks        []colab.Check `json:"checks"`
}

// ColabStatusJSON holds the schema_version=1 JSON output of `fibcpugpu colab status --json`.
type ColabStatusJSON struct {
	SchemaVersion int                 `json:"schema_version"`
	Command       string              `json:"command"`
	Sessions      []colab.SessionInfo `json:"sessions"`
	ActiveCount   int                 `json:"active_count"`
}

// ColabUsageJSON holds the schema_version=1 JSON output of `fibcpugpu colab usage --json`.
type ColabUsageJSON struct {
	SchemaVersion     int     `json:"schema_version"`
	Command           string  `json:"command"`
	CUBalance         float64 `json:"cu_balance"`
	CURatePerHour     float64 `json:"cu_rate_per_hour"`
	ActiveAssignments int     `json:"active_assignments"`
}

// ColabStopAllJSON holds the schema_version=1 JSON output of `fibcpugpu colab stop-all --json`.
type ColabStopAllJSON struct {
	SchemaVersion int      `json:"schema_version"`
	Command       string   `json:"command"`
	Stopped       []string `json:"stopped"`
	Remaining     []string `json:"remaining"`
	Aborted       bool     `json:"aborted"`
}

type colabCmdDeps struct {
	runner     colab.CommandRunner
	repoRoot   string
	doctorDeps colab.DoctorDeps
	isTTY      func() bool
}

func defaultColabCmdDeps() colabCmdDeps {
	return colabCmdDeps{
		repoRoot: detectRepoRoot(),
		isTTY: func() bool {
			return IsTerminal(os.Stdin)
		},
	}
}

func runColabSubcommand(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	return runColabSubcommandWithDeps(ctx, cfg, defaultColabCmdDeps(), stdin, stdout, stderr)
}

func runColabSubcommandWithDeps(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	if cfg.CheckMCP {
		RenderError(stderr, "invalid --check-mcp: MCP server checks are forbidden in FibCPUGPU")
		return ExitUsage
	}
	switch cfg.Subcommand {
	case "doctor":
		return runColabDoctor(ctx, cfg, deps, stdout, stderr)
	case "status":
		return runColabStatus(ctx, cfg, deps, stdout, stderr)
	case "usage":
		return runColabUsage(ctx, cfg, deps, stdout, stderr)
	case "stop-all":
		return runColabStopAll(ctx, cfg, deps, stdin, stdout, stderr)
	default:
		RenderError(stderr, fmt.Sprintf("invalid colab subcommand %q", cfg.Subcommand))
		return ExitUsage
	}
}

func runColabDoctor(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdout, stderr io.Writer,
) int {
	repoRoot := deps.repoRoot
	if repoRoot == "" {
		repoRoot = detectRepoRoot()
	}
	report, err := colab.RunDoctor(ctx, colab.DoctorOptions{
		ColabConfig: cfg.ColabConfig,
		CheckMCP:    cfg.CheckMCP,
		RepoRoot:    repoRoot,
		Runner:      deps.runner,
		Deps:        deps.doctorDeps,
	})
	if err != nil {
		RenderError(stderr, err.Error())
		return mapColabErrToExit(err)
	}
	checks := report.Checks
	if checks == nil {
		checks = []colab.Check{}
	}
	ok := report.AllOK()
	if cfg.JSON {
		if jErr := WriteJSON(stdout, ColabDoctorJSON{
			SchemaVersion: 1,
			Command:       "colab_doctor",
			OK:            ok,
			Checks:        checks,
		}); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
	} else if !cfg.Quiet {
		if tErr := renderColabDoctorText(stdout, ok, checks); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	if !ok {
		return ExitInfra
	}
	return ExitOK
}

func runColabStatus(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdout, stderr io.Writer,
) int {
	client := colab.NewClient(deps.runner, cfg.ColabConfig)
	sessions, err := client.Status(ctx)
	if err != nil {
		RenderError(stderr, err.Error())
		return mapColabErrToExit(err)
	}
	if sessions == nil {
		sessions = []colab.SessionInfo{}
	}
	if cfg.JSON {
		if jErr := WriteJSON(stdout, ColabStatusJSON{
			SchemaVersion: 1,
			Command:       "colab_status",
			Sessions:      sessions,
			ActiveCount:   len(sessions),
		}); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		if tErr := renderColabStatusText(stdout, sessions); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func runColabUsage(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdout, stderr io.Writer,
) int {
	client := colab.NewClient(deps.runner, cfg.ColabConfig)
	usage, err := client.Usage(ctx)
	if err != nil {
		RenderError(stderr, err.Error())
		return mapColabErrToExit(err)
	}
	if cfg.JSON {
		if jErr := WriteJSON(stdout, ColabUsageJSON{
			SchemaVersion:     1,
			Command:           "colab_usage",
			CUBalance:         usage.Balance,
			CURatePerHour:     usage.RatePerHour,
			ActiveAssignments: usage.ActiveAssignments,
		}); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		if tErr := renderColabUsageText(stdout, usage); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func runColabStopAll(
	ctx context.Context,
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	confirmed, preCode := checkStopAllConfirmation(cfg, deps, stdin, stdout, stderr)
	if !confirmed {
		return preCode
	}

	client := colab.NewClient(deps.runner, cfg.ColabConfig)
	res, err := client.StopAll(ctx)
	stopped := nonNilStrings(res.Stopped)
	remaining := nonNilStrings(res.Remaining)

	if err != nil && len(remaining) == 0 && len(stopped) == 0 {
		RenderError(stderr, err.Error())
		return mapColabErrToExit(err)
	}
	if emitCode := emitStopAllOutcome(cfg, stopped, remaining, false, stdout, stderr); emitCode != ExitOK {
		return emitCode
	}
	if len(remaining) > 0 || err != nil {
		if err != nil {
			RenderError(stderr, err.Error())
			return mapColabErrToExit(err)
		}
		RenderError(stderr, fmt.Sprintf("colab stop-all failed: %d session(s) remaining", len(remaining)))
		return ExitInfra
	}
	return ExitOK
}

func checkStopAllConfirmation(
	cfg ColabSubcommandConfig,
	deps colabCmdDeps,
	stdin io.Reader,
	stdout, stderr io.Writer,
) (confirmed bool, exitCode int) {
	if cfg.Yes {
		return true, ExitOK
	}
	isTTY := deps.isTTY != nil && deps.isTTY()
	if !isTTY {
		RenderError(stderr, "invalid colab stop-all: requires --yes in non-interactive mode")
		return false, ExitUsage
	}
	if !confirmInteractiveStopAll(stdin, stderr) {
		code := emitStopAllOutcome(cfg, []string{}, []string{}, true, stdout, stderr)
		return false, code
	}
	return true, ExitOK
}

func confirmInteractiveStopAll(stdin io.Reader, promptOut io.Writer) bool {
	if promptOut != nil {
		_, _ = io.WriteString(promptOut, "Stop all active Google Colab sessions? [y/N]: ")
	}
	if stdin == nil {
		return false
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes"
}

func emitStopAllOutcome(
	cfg ColabSubcommandConfig,
	stopped, remaining []string,
	aborted bool,
	stdout, stderr io.Writer,
) int {
	if cfg.JSON {
		if jErr := WriteJSON(stdout, ColabStopAllJSON{
			SchemaVersion: 1,
			Command:       "colab_stop_all",
			Stopped:       stopped,
			Remaining:     remaining,
			Aborted:       aborted,
		}); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		if tErr := renderColabStopAllText(stdout, stopped, remaining, aborted); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func renderColabDoctorText(out io.Writer, ok bool, checks []colab.Check) error {
	status := "OK"
	if !ok {
		status = "FAILED"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "colab doctor: %s\n", status)
	for _, c := range checks {
		mark := "PASS"
		if !c.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "  [%s] %s: %s\n", mark, c.ID, c.Detail)
	}
	return writeASCII(out, b.String())
}

func renderColabStatusText(out io.Writer, sessions []colab.SessionInfo) error {
	var b strings.Builder
	fmt.Fprintf(&b, "active_count=%d\n", len(sessions))
	for _, s := range sessions {
		orphan := ""
		if s.Orphan {
			orphan = " [?]"
		}
		fmt.Fprintf(&b, "  %s endpoint=%s accelerator=%s status=%s%s\n",
			s.Name, s.Endpoint, s.Accelerator, s.Status, orphan)
	}
	return writeASCII(out, b.String())
}

func renderColabUsageText(out io.Writer, usage colab.UsageInfo) error {
	line := fmt.Sprintf("cu_balance=%.2f cu_rate_per_hour=%.2f active_assignments=%d\n",
		usage.Balance, usage.RatePerHour, usage.ActiveAssignments)
	return writeASCII(out, line)
}

func renderColabStopAllText(out io.Writer, stopped, remaining []string, aborted bool) error {
	if aborted {
		return writeASCII(out, "colab stop-all aborted\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "stopped=%d remaining=%d\n", len(stopped), len(remaining))
	for _, s := range stopped {
		fmt.Fprintf(&b, "  stopped: %s\n", s)
	}
	for _, s := range remaining {
		fmt.Fprintf(&b, "  remaining: %s\n", s)
	}
	return writeASCII(out, b.String())
}

func mapColabErrToExit(err error) int {
	if err == nil {
		return ExitOK
	}
	if errors.Is(err, colab.ErrInvalidCommand) || errors.Is(err, colab.ErrTPUForbidden) {
		return ExitUsage
	}
	if errors.Is(err, colab.ErrBudgetWallClock) ||
		errors.Is(err, colab.ErrTimeout) ||
		errors.Is(err, colab.ErrCanceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return ExitCanceled
	}
	return ExitInfra
}

func detectRepoRoot() string {
	starts := make([]string, 0, 2)
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		starts = append(starts, cwd)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, base := range starts {
		cur := filepath.Clean(base)
		for range 8 {
			if isFibRepoRoot(cur) {
				return cur
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return ""
}

func isFibRepoRoot(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "engines", "cuda", "Makefile")); err != nil {
		return false
	}
	return true
}
