package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
)

type colabDeps struct {
	newClient func(colabConfig string) *colab.Client
	runDoctor func(ctx context.Context, colabConfig string, checkMCP bool) colab.DoctorReport
}

func defaultColabDeps() colabDeps {
	return colabDeps{
		newClient: func(colabConfig string) *colab.Client {
			return colab.NewClient(colab.NewDefaultRunner(), colabConfig)
		},
		runDoctor: func(ctx context.Context, colabConfig string, checkMCP bool) colab.DoctorReport {
			return colab.RunDoctor(ctx, colab.DoctorOptions{
				ColabConfig: colabConfig,
				CheckMCP:    checkMCP,
			})
		},
	}
}

func colabSubcommand(ctx context.Context, cfg ColabConfig, streams IO) int {
	return colabWithDeps(ctx, cfg, streams, defaultColabDeps())
}

func colabWithDeps(ctx context.Context, cfg ColabConfig, streams IO, deps colabDeps) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}

	switch cfg.Action {
	case ColabActionStopAll:
		return runColabStopAll(ctx, cfg, streams, deps)
	case ColabActionStatus:
		return runColabStatus(ctx, cfg, streams, deps)
	case ColabActionUsage:
		return runColabUsage(ctx, cfg, streams, deps)
	case ColabActionDoctor:
		return runColabDoctor(ctx, cfg, streams, deps)
	default:
		RenderError(streams.Err, fmt.Sprintf("unknown colab action %q", cfg.Action))
		return ExitUsage
	}
}

func runColabStatus(ctx context.Context, cfg ColabConfig, streams IO, deps colabDeps) int {
	if !cfg.Quiet {
		RenderProgress(streams.Err, "querying Colab sessions and status")
	}
	client := deps.newClient(cfg.ColabConfig)
	sessions, err := client.Status(ctx)
	if err != nil {
		code, msg := mapColabError(ctx, err)
		RenderError(streams.Err, msg)
		return code
	}

	outSessions := make([]ColabSession, len(sessions))
	for i := range sessions {
		outSessions[i] = ColabSession{
			Name:        sessions[i].StopTarget(),
			Accelerator: sessions[i].Accelerator,
			Orphan:      sessions[i].Orphan,
		}
	}
	if wErr := RenderColabStatus(streams.Out, ColabStatusResult{Sessions: outSessions}, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func runColabUsage(ctx context.Context, cfg ColabConfig, streams IO, deps colabDeps) int {
	if !cfg.Quiet {
		RenderProgress(streams.Err, "querying Colab Compute Units usage")
	}
	client := deps.newClient(cfg.ColabConfig)
	usage, err := client.Usage(ctx)
	if err != nil {
		code, msg := mapColabError(ctx, err)
		RenderError(streams.Err, msg)
		return code
	}
	res := ColabUsageResult{
		CUBalance:         usage.Balance,
		CURatePerHour:     usage.RatePerHour,
		ActiveAssignments: usage.ActiveAssignments,
	}
	if wErr := RenderColabUsage(streams.Out, res, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func runColabStopAll(ctx context.Context, cfg ColabConfig, streams IO, deps colabDeps) int {
	if !cfg.Yes && !streams.IsTTY {
		RenderError(streams.Err, "colab stop-all requires --yes in non-interactive mode")
		return ExitUsage
	}

	if !cfg.Yes && streams.IsTTY {
		if !confirmStopAllTTY(streams.In, streams.Err) {
			if wErr := RenderColabStopAll(streams.Out, ColabStopAllResult{}, cfg.JSON); wErr != nil {
				RenderError(streams.Err, wErr.Error())
				return ExitInfra
			}
			return ExitOK
		}
	}

	if !cfg.Quiet {
		RenderProgress(streams.Err, "stopping all Colab sessions")
	}
	client := deps.newClient(cfg.ColabConfig)
	res, err := client.StopAll(ctx)
	outRes := ColabStopAllResult{
		Stopped:   res.Stopped,
		Remaining: res.Remaining,
	}

	if len(res.Remaining) > 0 {
		// PRD 5.3 / D2: stop-all with remaining sessions emits structured report on code 4.
		if wErr := RenderColabStopAll(streams.Out, outRes, cfg.JSON); wErr != nil {
			RenderError(streams.Err, wErr.Error())
			return ExitInfra
		}
		_, msg := mapColabError(ctx, err)
		if msg == "" {
			msg = fmt.Sprintf("%d Colab session(s) remain active after stop-all", len(res.Remaining))
		}
		RenderError(streams.Err, msg)
		return ExitInfra
	}

	if err != nil {
		code, msg := mapColabError(ctx, err)
		RenderError(streams.Err, msg)
		return code
	}

	if wErr := RenderColabStopAll(streams.Out, outRes, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

const maxStopAllTTYInputBytes = 1024

func confirmStopAllTTY(in io.Reader, errOut io.Writer) bool {
	if errOut != nil {
		_, _ = io.WriteString(errOut, "Stop all active Colab sessions? [y/N]: ")
	}
	if in == nil {
		return false
	}
	reader := bufio.NewReader(io.LimitReader(in, maxStopAllTTYInputBytes))
	line, readErr := reader.ReadString('\n')
	if readErr != nil && line == "" {
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes"
}

func runColabDoctor(ctx context.Context, cfg ColabConfig, streams IO, deps colabDeps) int {
	if !cfg.Quiet {
		RenderProgress(streams.Err, "running Colab environment doctor checks")
	}
	report := deps.runDoctor(ctx, cfg.ColabConfig, cfg.CheckMCP)
	if ctx != nil && ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}

	checks := make([]DoctorCheck, len(report.Checks))
	var failed []string
	for i := range report.Checks {
		checks[i] = DoctorCheck{
			ID:     report.Checks[i].ID,
			OK:     report.Checks[i].OK,
			Detail: report.Checks[i].Detail,
		}
		if !report.Checks[i].OK {
			failed = append(failed, report.Checks[i].ID)
		}
	}

	// PRD 5.3 / D2: colab doctor emits structured checks even when failing with code 4.
	if wErr := RenderColabDoctor(streams.Out, ColabDoctorResult{Checks: checks}, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	if len(failed) > 0 {
		RenderError(streams.Err, fmt.Sprintf("colab doctor failed checks: %s", strings.Join(failed, ", ")))
		return ExitInfra
	}
	return ExitOK
}

func mapColabError(ctx context.Context, err error) (code int, msg string) {
	if err == nil {
		return ExitOK, ""
	}
	if (ctx != nil && ctx.Err() != nil) ||
		errors.Is(err, colab.ErrTimeout) ||
		errors.Is(err, colab.ErrCanceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return ExitTimeoutOrCanceled, err.Error()
	}
	if errors.Is(err, colab.ErrInvalidCommand) {
		return ExitUsage, err.Error()
	}
	return ExitInfra, err.Error()
}
