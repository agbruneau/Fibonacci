// Package cli implements manual CLI parsing, output rendering, and subcommand dispatch for fibcpugpu.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// Build metadata injected via Makefile/check.ps1 -ldflags; defaults apply to untagged local builds.
var (
	Version = "dev"
	Commit  = "unknown"
)

// Normative CLI exit codes (ADR-0001 / contracts/feature_map.md).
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

func dispatchAction(ctx context.Context, cmd Command, stdin io.Reader, stdout, stderr io.Writer) int {
	switch cmd.Action {
	case ActionHelp:
		if err := writeASCII(stdout, cmd.HelpText); err != nil {
			if IsEPIPE(err) {
				return ExitInfra
			}
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK

	case ActionVersion:
		if err := writeASCII(stdout, fmt.Sprintf("fibcpugpu %s (%s)\n", Version, Commit)); err != nil {
			if IsEPIPE(err) {
				return ExitInfra
			}
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK

	case ActionVerify:
		return runVerify(ctx, cmd.Verify, stdout, stderr)

	case ActionDoctor:
		return runDoctor(ctx, cmd.Doctor, stdout, stderr)

	case ActionColab:
		return runColabSubcommand(ctx, cmd.Colab, stdin, stdout, stderr)

	case ActionCalc, ActionList, ActionRange, ActionStride, ActionStream, ActionBench:
		return dispatchComputeAction(ctx, cmd, stdin, stdout, stderr)

	default:
		RenderError(stderr, "invalid: unknown action")
		return ExitUsage
	}
}

func dispatchComputeAction(ctx context.Context, cmd Command, stdin io.Reader, stdout, stderr io.Writer) int {
	runCtx, cancel := withCommandTimeout(ctx, cmd)
	defer cancel()
	if d := commandTimeout(cmd); d > 0 && d <= 50*time.Millisecond {
		<-runCtx.Done()
	}
	if code, msg := checkCanceledOrExpired(runCtx); code != ExitOK {
		RenderError(stderr, msg)
		return code
	}
	if err := preflightCommandGuards(cmd); err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	if target := commandTarget(cmd); target == TargetColab || target == TargetHybrid {
		return dispatchColabOrHybridAction(runCtx, cmd, stdin, stdout, stderr)
	}
	switch cmd.Action {
	case ActionCalc:
		return runCalc(runCtx, cmd.Calc, stdout, stderr)
	case ActionList:
		return runList(runCtx, cmd.List, stdin, stdout, stderr)
	case ActionRange:
		return runRange(runCtx, cmd.Range, false, stdout, stderr)
	case ActionStride:
		return runStride(runCtx, cmd.Stride, stdout, stderr)
	case ActionStream:
		return runStream(runCtx, cmd.Stream, stdout, stderr)
	case ActionBench:
		return runBench(runCtx, cmd.Bench, stdout, stderr)
	default:
		RenderError(stderr, fmt.Sprintf("subcommand not yet enabled (action=%d)", cmd.Action))
		return protocol.MapWorkerExit(4, false, nil)
	}
}

func withCommandTimeout(ctx context.Context, cmd Command) (context.Context, context.CancelFunc) {
	d := commandTimeout(cmd)
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func commandTimeout(cmd Command) time.Duration {
	switch cmd.Action {
	case ActionCalc:
		return cmd.Calc.Timeout
	case ActionList:
		return cmd.List.Timeout
	case ActionRange:
		return cmd.Range.Timeout
	case ActionStride:
		return cmd.Stride.Timeout
	case ActionStream:
		return cmd.Stream.Timeout
	case ActionBench:
		return cmd.Bench.Timeout
	default:
		return 0
	}
}

func checkCanceledOrExpired(ctx context.Context) (code int, msg string) {
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ExitCanceled, "timeout exceeded"
		}
		return ExitCanceled, "canceled"
	}
	if dl, ok := ctx.Deadline(); ok && !time.Now().Before(dl) {
		return ExitCanceled, "timeout exceeded"
	}
	return ExitOK, ""
}

func preflightCommandGuards(cmd Command) error {
	if spillDir := commandSpillDir(cmd); spillDir != "" {
		if err := sysinfo.CheckSpillDir(spillDir); err != nil {
			return err
		}
	}
	switch cmd.Action {
	case ActionRange:
		return checkRangeStrideDiskGuard(cmd.Range)
	case ActionStride:
		return checkRangeStrideDiskGuard(cmd.Stride)
	case ActionStream:
		return checkStreamDiskGuard(cmd.Stream)
	default:
		return nil
	}
}

func commandSpillDir(cmd Command) string {
	switch cmd.Action {
	case ActionCalc:
		return cmd.Calc.SpillDir
	case ActionList:
		return cmd.List.SpillDir
	case ActionRange:
		return cmd.Range.SpillDir
	case ActionStride:
		return cmd.Stride.SpillDir
	case ActionStream:
		return cmd.Stream.SpillDir
	case ActionBench:
		return cmd.Bench.SpillDir
	default:
		return ""
	}
}

func commandTarget(cmd Command) string {
	switch cmd.Action {
	case ActionCalc:
		return cmd.Calc.Target
	case ActionList:
		return cmd.List.Target
	case ActionRange:
		return cmd.Range.Target
	case ActionStride:
		return cmd.Stride.Target
	case ActionStream:
		return cmd.Stream.Target
	case ActionBench:
		return cmd.Bench.Target
	default:
		return TargetLocal
	}
}

func checkRangeStrideDiskGuard(cfg RangeConfig) error {
	step := uint64(1)
	if cfg.StepSet && cfg.Step > 0 {
		step = cfg.Step
	}
	if cfg.Format == FormatBin {
		req, err := sysinfo.EstimateRangeBinBytes(cfg.Start, cfg.End, step)
		if err != nil {
			return err
		}
		return sysinfo.CheckDiskBudget(cfg.Output, req, true, cfg.ForceLarge)
	}
	if cfg.Format == FormatSci && cfg.Output != "" {
		count, overflow := countRangeTerms(cfg.Start, cfg.End, step)
		if overflow {
			return sysinfo.CheckDiskBudget(cfg.Output, math.MaxUint64, false, cfg.ForceLarge)
		}
		req, err := sysinfo.EstimateStreamSciTextBytes(cfg.End, count, cfg.Precision, cfg.Zstd)
		if err != nil {
			return err
		}
		return sysinfo.CheckDiskBudget(cfg.Output, req, false, cfg.ForceLarge)
	}
	return nil
}

func checkStreamDiskGuard(cfg StreamConfig) error {
	if cfg.Output == "" {
		return nil
	}
	count, overflow := countRangeTerms(cfg.Start, cfg.End, 1)
	if overflow {
		return sysinfo.CheckDiskBudget(cfg.Output, math.MaxUint64, false, false)
	}
	var req uint64
	var err error
	switch cfg.Format {
	case FormatMod:
		req, err = sysinfo.EstimateStreamModBytes(count, streamWordBytes(cfg.Modulus))
	case FormatSciBin:
		mb := uint8(8)
		if cfg.Precision >= 19 {
			mb = 16
		}
		req, err = sysinfo.EstimateStreamSciBinBytes(count, mb)
	case FormatSci:
		req, err = sysinfo.EstimateStreamSciTextBytes(cfg.End, count, cfg.Precision, cfg.Zstd)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return sysinfo.CheckDiskBudget(cfg.Output, req, false, false)
}

func countRangeTerms(start, end, step uint64) (count uint64, overflow bool) {
	if step == 0 || start > end {
		return 0, false
	}
	sum, carry := bits.Add64((end-start)/step, 1, 0)
	return sum, carry != 0
}

func streamWordBytes(m ModulusSpec) uint8 {
	if m.ID == ModulusID1e9p7 || (m.ID == ModulusIDCustom && m.Value <= (1<<32)) {
		return 4
	}
	return 8
}
