package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/agbruneau/Fib/Colab/internal/budget"
	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
	"github.com/agbruneau/Fib/Colab/internal/report"
)

var (
	// Version is the semantic version overridden at link time via -ldflags.
	Version = "1.0.0"
	// Commit is the short git commit hash overridden at link time via -ldflags.
	Commit = "unknown"
)

type runner struct {
	newOrchFn func(ctx context.Context, cmd *Command, stderr io.Writer) (*orchestrator.Orchestrator, error)
}

func defaultRunner() *runner {
	return &runner{
		newOrchFn: func(ctx context.Context, cmd *Command, stderr io.Writer) (*orchestrator.Orchestrator, error) {
			if cmd.Subcommand == "plan" || (cmd.Subcommand == "campaign" && cmd.DryRun) {
				return orchestrator.New(orchestrator.Config{
					Provider:       cmd.Provider,
					RemoteWorkDir:  cmd.RemoteWorkDir,
					AuthMode:       cmd.AuthMode,
					Stderr:         stderr,
					Quiet:          cmd.Quiet,
					ProgressStderr: cmd.ProgressStderr,
				}), nil
			}
			ephemeral := cmd.SessionName == "" && (cmd.Subcommand == "run" || cmd.Subcommand == "cross-verify" || cmd.Subcommand == "probe" || cmd.Subcommand == "campaign")
			return orchestrator.NewDefault(ctx, orchestrator.DefaultConfig{
				Provider:       cmd.Provider,
				SSHHost:        cmd.SSHHost,
				SSHPort:        cmd.SSHPort,
				SSHUser:        cmd.SSHUser,
				SSHKeyPath:     cmd.SSHKey,
				SSHKnownHosts:  cmd.SSHKnownHosts,
				RemoteWorkDir:  cmd.RemoteWorkDir,
				AuthMode:       cmd.AuthMode,
				LeaseFile:      cmd.LeaseFile,
				EphemeralState: ephemeral,
				Stderr:         stderr,
				Quiet:          cmd.Quiet,
				ProgressStderr: cmd.ProgressStderr,
			})
		},
	}
}

func resolveBuildCommit(commit string, bi *debug.BuildInfo, ok bool) string {
	if c := strings.TrimSpace(commit); c != "" && c != "unknown" {
		return c
	}
	if !ok || bi == nil {
		return "unknown"
	}
	var rev string
	var modified bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = strings.TrimSpace(s.Value)
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		return "unknown"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if modified {
		rev += "-dirty"
	}
	return rev
}

// Run parses args, executes the requested fibcolab subcommand, and returns an ARC-07 exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return defaultRunner().run(ctx, args, stdout, stderr)
}

func (r *runner) run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	cmd, err := ParseArgs(args)
	if err != nil {
		jsonHint, quietHint := scanOutputHints(args)
		if !quietHint {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		}
		_, _ = fmt.Fprintf(stderr, "[error] code=%s exit=%d\n", orchestrator.ErrCodeUsage, ExitUsage)
		if jsonHint {
			_ = emitJSON(stdout, report.ErrorReport{
				SchemaVersion: report.SchemaVersion,
				OK:            false,
				ErrorCode:     orchestrator.ErrCodeUsage,
				ExitCode:      ExitUsage,
				Error:         err.Error(),
			})
		}
		return ExitUsage
	}

	switch cmd.Subcommand {
	case "version":
		bi, ok := debug.ReadBuildInfo()
		resolvedCommit := resolveBuildCommit(Commit, bi, ok)
		if wErr := emitVersion(stdout, Version, resolvedCommit, runtime.Version(), budget.RateVersion, cmd.JSON); wErr != nil {
			return reportStdoutWriteError(stderr, cmd.Quiet, wErr)
		}
		return ExitOK
	case "help":
		if wErr := printSubcommandHelp(stdout, cmd.HelpTarget); wErr != nil {
			return reportStdoutWriteError(stderr, cmd.Quiet, wErr)
		}
		return ExitOK
	}

	orch, err := r.newOrchFn(ctx, cmd, stderr)
	if err != nil {
		return emitFailure(stdout, stderr, cmd.JSON, cmd.Quiet, false, err)
	}

	emittedJSON, emitErr, execErr := r.dispatch(ctx, orch, cmd, stdout)
	if execErr == nil {
		if emitErr != nil {
			return reportStdoutWriteError(stderr, cmd.Quiet, emitErr)
		}
		return ExitOK
	}
	return emitFailure(stdout, stderr, cmd.JSON, cmd.Quiet, emittedJSON, execErr)
}

func emitFailure(stdout, stderr io.Writer, asJSON, quiet, alreadyEmittedJSON bool, err error) int {
	exitCode := orchestrator.ExitCodeOf(err)
	errCode := orchestrator.ClassifyErrorCode(err)
	if !quiet {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	}
	_, _ = fmt.Fprintf(stderr, "[error] code=%s exit=%d\n", errCode, exitCode)
	if asJSON && !alreadyEmittedJSON {
		_ = emitJSON(stdout, report.ErrorReport{
			SchemaVersion: report.SchemaVersion,
			OK:            false,
			ErrorCode:     errCode,
			ExitCode:      exitCode,
			Error:         err.Error(),
		})
	}
	return exitCode
}

func reportStdoutWriteError(stderr io.Writer, quiet bool, err error) int {
	if !quiet {
		_, _ = fmt.Fprintf(stderr, "error: write output: %v\n", err)
	}
	_, _ = fmt.Fprintf(stderr, "[error] code=%s exit=%d\n", orchestrator.ErrCodeRuntimeIO, ExitRuntimeIO)
	return ExitRuntimeIO
}

func scanOutputHints(args []string) (jsonMode, quietMode bool) {
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			continue
		}
		name, eqVal, hasEq := strings.Cut(tok, "=")
		switch canonicalFlagName(name) {
		case "--json":
			jsonMode = applyHintBool(jsonMode, eqVal, hasEq)
		case "--quiet":
			quietMode = applyHintBool(quietMode, eqVal, hasEq)
		default:
			if !hasEq && isValueFlag(name) {
				i++
			}
		}
	}
	return jsonMode, quietMode
}

func applyHintBool(cur bool, eqVal string, hasEq bool) bool {
	if !hasEq {
		return true
	}
	if b, err := parseStrictBool(eqVal); err == nil {
		return b
	}
	return cur
}

func (r *runner) dispatch(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (emittedJSON bool, emitErr, execErr error) {
	switch cmd.Subcommand {
	case "auth-check":
		rep, err := orch.AuthCheck(ctx)
		if rep != nil {
			if err != nil {
				rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
			}
			wErr := emitAuthCheck(stdout, rep, cmd.JSON)
			return cmd.JSON && wErr == nil, wErr, err
		}
		return false, nil, err
	case "plan":
		return dispatchPlan(orch, cmd, stdout)
	case "probe":
		return dispatchProbe(ctx, orch, cmd, stdout)
	case "run":
		return dispatchRun(ctx, orch, cmd, stdout)
	case "cross-verify":
		return dispatchCrossVerify(ctx, orch, cmd, stdout)
	case "campaign":
		return dispatchCampaign(ctx, orch, cmd, stdout)
	case "session":
		return dispatchSession(ctx, orch, cmd, stdout)
	case "stop":
		rep, err := orch.Stop(ctx, orchestrator.StopRequest{
			Session: cmd.SessionName,
			Orphans: cmd.Orphans,
			All:     cmd.All,
		})
		if rep != nil {
			if err != nil {
				rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
			}
			wErr := emitSession(stdout, rep, cmd.JSON)
			return cmd.JSON && wErr == nil, wErr, err
		}
		return false, nil, err
	default:
		return false, nil, orchestrator.WithExitCode(ExitUsage, fmt.Errorf("unsupported subcommand %q", cmd.Subcommand))
	}
}

func dispatchPlan(orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	rep, err := orch.Plan(orchestrator.PlanRequest{
		N:                cmd.TargetN,
		Sequence:         cmd.Sequence,
		Provider:         cmd.Provider,
		ProfileName:      cmd.GPUProfile,
		Mode:             cmd.Mode,
		RemoteFIBCVerify: cmd.RemoteFIBCVerify,
		AllowUnmeasured:  cmd.AllowUnmeasured,
		HighMem:          cmd.HighMem,
		BurnRateOverride: cmd.BurnRate,
		HourlyRateUSD:    cmd.HourlyRateUSD,
		TimeoutOverride:  cmd.Timeout,
	})
	if rep != nil {
		if err != nil {
			rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
		}
		wErr := emitPlan(stdout, rep, cmd.JSON)
		return cmd.JSON && wErr == nil, wErr, err
	}
	return false, nil, err
}

func dispatchProbe(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	rep, err := orch.Probe(ctx, orchestrator.ProbeRequest{
		Provider:         cmd.Provider,
		RemoteWorkDir:    cmd.RemoteWorkDir,
		GPUTier:          cmd.GPUTier,
		HighMem:          cmd.HighMem,
		FallbackTier:     cmd.FallbackTier,
		AllowUnmeasured:  cmd.AllowUnmeasured,
		SessionName:      cmd.SessionName,
		KeepSession:      cmd.KeepSession,
		YesSpendCU:       cmd.YesSpendCU,
		MaxCU:            cmd.MaxCU,
		BurnRateOverride: cmd.BurnRate,
		YesSpendUSD:      cmd.YesSpendUSD,
		HourlyRateUSD:    cmd.HourlyRateUSD,
		MaxUSD:           cmd.MaxUSD,
		Timeout:          cmd.Timeout,
		TTL:              cmd.TTL,
		ExportNotebook:   cmd.ExportNotebook,
	})
	if rep != nil {
		if err != nil {
			rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
		}
		wErr := emitProbe(stdout, rep, cmd.JSON)
		return cmd.JSON && wErr == nil, wErr, err
	}
	return false, nil, err
}

func dispatchRun(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	rep, err := orch.Run(ctx, orchestrator.RunRequest{
		N:                  cmd.TargetN,
		Sequence:           cmd.Sequence,
		Mode:               cmd.Mode,
		Provider:           cmd.Provider,
		RemoteWorkDir:      cmd.RemoteWorkDir,
		GPUTier:            cmd.GPUTier,
		HighMem:            cmd.HighMem,
		FallbackTier:       cmd.FallbackTier,
		FallbackCPU:        cmd.FallbackCPU,
		AllowUnmeasured:    cmd.AllowUnmeasured,
		YesSpendCU:         cmd.YesSpendCU,
		MaxCU:              cmd.MaxCU,
		BurnRateOverride:   cmd.BurnRate,
		YesSpendUSD:        cmd.YesSpendUSD,
		HourlyRateUSD:      cmd.HourlyRateUSD,
		MaxUSD:             cmd.MaxUSD,
		Timeout:            cmd.Timeout,
		TTL:                cmd.TTL,
		SessionName:        cmd.SessionName,
		KeepSession:        cmd.KeepSession,
		Precision:          cmd.Precision,
		ChallengePrimes:    cmd.ChallengePrimes,
		MerkleChunk:        cmd.MerkleChunk,
		CPUAlgo:            cmd.CPUAlgo,
		Checkpoint:         cmd.Checkpoint,
		CheckpointPolicy:   cmd.CheckpointPolicy,
		Resume:             cmd.Resume,
		ResumeRunID:        cmd.ResumeRunID,
		PullFIBCPath:       cmd.PullFIBC,
		MaxPullBytes:       cmd.MaxPullBytes,
		CertOutPath:        cmd.CertOut,
		ReportOutPath:      cmd.ReportOut,
		ExportNotebookPath: cmd.ExportNotebook,
	})
	if rep != nil {
		if err != nil {
			rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
		}
		wErr := emitRun(stdout, rep, cmd.JSON)
		return cmd.JSON && wErr == nil, wErr, err
	}
	return false, nil, err
}

func dispatchCrossVerify(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	rep, err := orch.CrossVerify(ctx, orchestrator.CrossVerifyRequest{
		N:                  cmd.TargetN,
		Sequence:           cmd.Sequence,
		Provider:           cmd.Provider,
		RemoteWorkDir:      cmd.RemoteWorkDir,
		GPUTier:            cmd.GPUTier,
		HighMem:            cmd.HighMem,
		FallbackTier:       cmd.FallbackTier,
		FallbackCPU:        cmd.FallbackCPU,
		AllowUnmeasured:    cmd.AllowUnmeasured,
		YesSpendCU:         cmd.YesSpendCU,
		MaxCU:              cmd.MaxCU,
		BurnRateOverride:   cmd.BurnRate,
		YesSpendUSD:        cmd.YesSpendUSD,
		HourlyRateUSD:      cmd.HourlyRateUSD,
		MaxUSD:             cmd.MaxUSD,
		Timeout:            cmd.Timeout,
		TTL:                cmd.TTL,
		SessionName:        cmd.SessionName,
		KeepSession:        cmd.KeepSession,
		Precision:          cmd.Precision,
		ChallengePrimes:    cmd.ChallengePrimes,
		MerkleChunk:        cmd.MerkleChunk,
		CPUAlgo:            cmd.CPUAlgo,
		Checkpoint:         cmd.Checkpoint,
		CheckpointPolicy:   cmd.CheckpointPolicy,
		Resume:             cmd.Resume,
		ResumeRunID:        cmd.ResumeRunID,
		RemoteFIBCVerify:   cmd.RemoteFIBCVerify,
		PullFIBCPath:       cmd.PullFIBC,
		MaxPullBytes:       cmd.MaxPullBytes,
		CertOutPath:        cmd.CertOut,
		ReportOutPath:      cmd.ReportOut,
		ExportNotebookPath: cmd.ExportNotebook,
	})
	if rep != nil {
		if err != nil {
			rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
		}
		wErr := emitRun(stdout, rep, cmd.JSON)
		return cmd.JSON && wErr == nil, wErr, err
	}
	return false, nil, err
}

func dispatchCampaign(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	rep, err := orch.Campaign(ctx, orchestrator.CampaignRequest{
		Provider:         cmd.Provider,
		Sequence:         cmd.Sequence,
		Profile:          cmd.Profile,
		Steps:            cmd.Steps,
		DryRun:           cmd.DryRun,
		MaxTBWGiB:        cmd.MaxTBWGiB,
		MinNVMeGBs:       cmd.MinNVMeGBs,
		MerkleChunk:      cmd.MerkleChunk,
		OutDir:           cmd.OutDir,
		ReportOutPath:    cmd.ReportOut,
		RemoteWorkDir:    cmd.RemoteWorkDir,
		CheckpointPolicy: cmd.CheckpointPolicy,
		Resume:           cmd.Resume,
		FallbackCPU:      cmd.FallbackCPU,
		YesSpendUSD:      cmd.YesSpendUSD,
		HourlyRateUSD:    cmd.HourlyRateUSD,
		MaxUSD:           cmd.MaxUSD,
		StepTimeout:      cmd.Timeout,
		CampaignTimeout:  cmd.CampaignTimeout,
		TTL:              cmd.TTL,
		SessionName:      cmd.SessionName,
		KeepSession:      cmd.KeepSession,
		LeafLimbs:        cmd.LeafLimbs,
	})
	if rep != nil {
		if err != nil {
			rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
		}
		wErr := emitCampaign(stdout, rep, cmd.JSON)
		return cmd.JSON && wErr == nil, wErr, err
	}
	return false, nil, err
}

func dispatchSession(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) (bool, error, error) {
	switch cmd.SessionAction {
	case "up":
		rep, err := orch.SessionUp(ctx, orchestrator.SessionUpRequest{
			Provider:         cmd.Provider,
			SessionName:      cmd.SessionName,
			GPUTier:          cmd.GPUTier,
			HighMem:          cmd.HighMem,
			FallbackTier:     cmd.FallbackTier,
			AllowUnmeasured:  cmd.AllowUnmeasured,
			YesSpendCU:       cmd.YesSpendCU,
			MaxCU:            cmd.MaxCU,
			BurnRateOverride: cmd.BurnRate,
			TTL:              cmd.TTL,
		})
		return finishSessionDispatch(stdout, rep, cmd.JSON, err)
	case "status":
		rep, err := orch.SessionStatus(ctx, cmd.SessionName)
		return finishSessionDispatch(stdout, rep, cmd.JSON, err)
	case "url":
		rep, err := orch.SessionURL(ctx, cmd.SessionName)
		return finishSessionDispatch(stdout, rep, cmd.JSON, err)
	case "stop":
		rep, err := orch.Stop(ctx, orchestrator.StopRequest{Session: cmd.SessionName})
		return finishSessionDispatch(stdout, rep, cmd.JSON, err)
	default:
		return false, nil, orchestrator.WithExitCode(ExitUsage, fmt.Errorf("unsupported session action %q", cmd.SessionAction))
	}
}

func finishSessionDispatch(stdout io.Writer, rep *report.SessionReport, asJSON bool, err error) (bool, error, error) {
	if rep == nil {
		return false, nil, err
	}
	if err != nil {
		rep.ErrorCode = orchestrator.ClassifyErrorCode(err)
	}
	wErr := emitSession(stdout, rep, asJSON)
	return asJSON && wErr == nil, wErr, err
}
