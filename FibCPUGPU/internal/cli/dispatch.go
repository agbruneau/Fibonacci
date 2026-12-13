// Package cli implements manual CLI parsing, output rendering, and subcommand dispatch for fibcpugpu.
package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Build metadata injected via Makefile/check.ps1 -ldflags; defaults apply to untagged local builds.
var (
	Version = "dev"
	Commit  = "unknown"
)

// Normative CLI exit codes (PRD 5.3).
const (
	ExitOK       = 0
	ExitUsage    = 2
	ExitVerify   = 3
	ExitInfra    = 4
	ExitCanceled = 5
)

// Run parses args, executes the requested subcommand, and returns a normative exit code.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	if ctx == nil {
		ctx = context.Background()
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	defer func() {
		if r := recover(); r != nil {
			RenderError(stderr, fmt.Sprintf("internal error: %v", r))
			code = ExitInfra
		}
	}()

	cmd, err := Parse(args)
	if err != nil {
		msg := err.Error()
		if !strings.HasPrefix(strings.ToLower(msg), "invalid") {
			msg = "invalid: " + msg
		}
		RenderError(stderr, msg)
		return ExitUsage
	}

	return dispatchAction(ctx, cmd, stdin, stdout, stderr)
}

func dispatchAction(ctx context.Context, cmd Command, _ io.Reader, stdout, stderr io.Writer) int {
	switch cmd.Action {
	case ActionHelp:
		if wErr := writeASCII(stdout, cmd.HelpText); wErr != nil {
			RenderError(stderr, wErr.Error())
			return ExitInfra
		}
		return ExitOK
	case ActionVersion:
		verLine := fmt.Sprintf("fibcpugpu %s (%s)\n", sanitizeSingleLineASCII(Version), sanitizeSingleLineASCII(Commit))
		if wErr := writeASCII(stdout, verLine); wErr != nil {
			RenderError(stderr, wErr.Error())
			return ExitInfra
		}
		return ExitOK
	case ActionVerify:
		return runVerify(ctx, cmd.Verify, stdout, stderr)
	case ActionCalc, ActionList, ActionRange, ActionStride, ActionStream, ActionBench, ActionDoctor:
		if ctx.Err() != nil {
			RenderError(stderr, "canceled")
			return ExitCanceled
		}
		RenderError(stderr, fmt.Sprintf("subcommand not yet enabled in J0 T01 (action=%d)", cmd.Action))
		return ExitInfra
	default:
		RenderError(stderr, "invalid: unknown action")
		return ExitUsage
	}
}
