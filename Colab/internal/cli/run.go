package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/agbruneau/Fib/Colab/internal/orchestrator"
)

var (
	// Version is the semantic version overridden at link time via -ldflags.
	Version = "0.1.0"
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
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitUsage
	}

	switch cmd.Subcommand {
	case "version":
		_, _ = fmt.Fprintf(stdout, "fibcolab %s (commit %s)\n", Version, Commit)
		return ExitOK
	case "help":
		printHelp(stdout)
		return ExitOK
	}

	orch, err := r.newOrchFn(ctx, cmd, stderr)
	if err != nil {
		if !cmd.Quiet {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		}
		return orchestrator.ExitCodeOf(err)
	}

	execErr := r.dispatch(ctx, orch, cmd, stdout)
	if execErr == nil {
		return ExitOK
	}
	if !cmd.Quiet {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", execErr)
	}
	return orchestrator.ExitCodeOf(execErr)
}

func (r *runner) dispatch(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
	switch cmd.Subcommand {
	case "auth-check":
		rep, err := orch.AuthCheck(ctx)
		if rep != nil {
			_ = emitAuthCheck(stdout, rep, cmd.JSON)
		}
		return err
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
			_ = emitSession(stdout, rep, cmd.JSON)
		}
		return err
	default:
		return orchestrator.WithExitCode(ExitUsage, fmt.Errorf("unsupported subcommand %q", cmd.Subcommand))
	}
}

func dispatchPlan(orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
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
		_ = emitPlan(stdout, rep, cmd.JSON)
	}
	return err
}

func dispatchProbe(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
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
		_ = emitProbe(stdout, rep, cmd.JSON)
	}
	return err
}

func dispatchRun(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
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
		PullFIBCPath:       cmd.PullFIBC,
		MaxPullBytes:       cmd.MaxPullBytes,
		CertOutPath:        cmd.CertOut,
		ReportOutPath:      cmd.ReportOut,
		ExportNotebookPath: cmd.ExportNotebook,
	})
	if rep != nil {
		_ = emitRun(stdout, rep, cmd.JSON)
	}
	return err
}

func dispatchCrossVerify(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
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
		RemoteFIBCVerify:   cmd.RemoteFIBCVerify,
		PullFIBCPath:       cmd.PullFIBC,
		MaxPullBytes:       cmd.MaxPullBytes,
		CertOutPath:        cmd.CertOut,
		ReportOutPath:      cmd.ReportOut,
		ExportNotebookPath: cmd.ExportNotebook,
	})
	if rep != nil {
		_ = emitRun(stdout, rep, cmd.JSON)
	}
	return err
}

func dispatchCampaign(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
	rep, err := orch.Campaign(ctx, orchestrator.CampaignRequest{
		Provider:         cmd.Provider,
		Sequence:         cmd.Sequence,
		Profile:          cmd.Profile,
		Steps:            cmd.Steps,
		DryRun:           cmd.DryRun,
		MaxTBWGiB:        cmd.MaxTBWGiB,
		MinNVMeGBs:       cmd.MinNVMeGBs,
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
		SessionName:      cmd.SessionName,
		KeepSession:      cmd.KeepSession,
		LeafLimbs:        cmd.LeafLimbs,
	})
	if rep != nil {
		_ = emitCampaign(stdout, rep, cmd.JSON)
	}
	return err
}

func dispatchSession(ctx context.Context, orch *orchestrator.Orchestrator, cmd *Command, stdout io.Writer) error {
	switch cmd.SessionAction {
	case "up":
		rep, err := orch.SessionUp(ctx, orchestrator.SessionUpRequest{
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
		if rep != nil {
			_ = emitSession(stdout, rep, cmd.JSON)
		}
		return err
	case "status":
		rep, err := orch.SessionStatus(ctx, cmd.SessionName)
		if rep != nil {
			_ = emitSession(stdout, rep, cmd.JSON)
		}
		return err
	case "url":
		rep, err := orch.SessionURL(ctx, cmd.SessionName)
		if rep != nil {
			_ = emitSession(stdout, rep, cmd.JSON)
		}
		return err
	case "stop":
		rep, err := orch.Stop(ctx, orchestrator.StopRequest{Session: cmd.SessionName})
		if rep != nil {
			_ = emitSession(stdout, rep, cmd.JSON)
		}
		return err
	default:
		return orchestrator.WithExitCode(ExitUsage, fmt.Errorf("unsupported session action %q", cmd.SessionAction))
	}
}
