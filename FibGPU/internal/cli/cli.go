package cli

import (
	"context"
	"fmt"
	"io"
)

// Build metadata injected via Makefile -ldflags; defaults apply to untagged local builds.
var (
	Version = "dev"
	Commit  = "unknown"
)

// IO holds the process standard streams and interactive terminal state.
type IO struct {
	In    io.Reader
	Out   io.Writer
	Err   io.Writer
	IsTTY bool
}

// Run parses args, executes the requested subcommand, and returns a normative exit code.
func Run(ctx context.Context, args []string, streams IO) (code int) {
	if ctx == nil {
		ctx = context.Background()
	}
	if streams.Out == nil {
		streams.Out = io.Discard
	}
	if streams.Err == nil {
		streams.Err = io.Discard
	}

	defer func() {
		if r := recover(); r != nil {
			RenderError(streams.Err, fmt.Sprintf("internal error: %v", r))
			code = ExitInfra
		}
	}()

	cmd, err := Parse(args)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return ExitUsage
	}

	if !cmd.Quiet {
		for _, w := range cmd.Warnings {
			RenderWarning(streams.Err, w)
		}
	}

	return dispatchAction(ctx, cmd, streams)
}

func dispatchAction(ctx context.Context, cmd Command, streams IO) int {
	switch cmd.Action {
	case ActionHelp:
		if wErr := writeASCII(streams.Out, cmd.HelpText); wErr != nil {
			RenderError(streams.Err, wErr.Error())
			return ExitInfra
		}
		return ExitOK
	case ActionVersion:
		verLine := fmt.Sprintf("fibgpu %s (%s)\n", sanitizeSingleLineASCII(Version), sanitizeSingleLineASCII(Commit))
		if wErr := writeASCII(streams.Out, verLine); wErr != nil {
			RenderError(streams.Err, wErr.Error())
			return ExitInfra
		}
		return ExitOK
	case ActionRun:
		return runSubcommand(ctx, cmd.Run, streams)
	case ActionList:
		return listSubcommand(ctx, cmd.List, streams)
	case ActionVerify:
		return verifySubcommand(ctx, cmd.Verify, streams)
	case ActionBench:
		return benchSubcommand(ctx, cmd.Bench, streams)
	case ActionColab:
		return colabSubcommand(ctx, cmd.Colab, streams)
	default:
		RenderError(streams.Err, "unknown action")
		return ExitUsage
	}
}
