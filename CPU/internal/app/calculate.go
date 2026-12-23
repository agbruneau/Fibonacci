package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/cli"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// runCalculate dispatches between list/range streaming and single-value
// calculation, validates the memory budget, applies the timeout, runs the
// calculators and presents or exports the results.
func (a *Application) runCalculate(ctx context.Context, out io.Writer) int {
	if a.Config.IsListMode() {
		return a.runList(ctx, out)
	}

	// Memory budget validation
	if code := a.validateMemoryBudget(out); code != apperrors.ExitSuccess {
		return code
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, a.Config.Timeout)
	defer cancelTimeout()

	formatMode := a.Config.EffectiveFormat()

	// Execute calculations
	results := a.executeCalculations(ctx, out)

	// Build output config and present results
	outputCfg := cli.OutputConfig{
		OutputFile:     a.Config.OutputFile,
		Format:         formatMode,
		FormatExplicit: a.Config.FormatExplicit,
		Precision:      a.Config.EffectivePrecision(),
		Quiet:          a.Config.Quiet,
		Verbose:        a.Config.Verbose,
		ShowValue:      a.Config.ShowValue,
	}
	return a.analyzeResultsWithOutput(results, outputCfg, out)
}

// runList executes a contiguous Fibonacci range or arbitrary index list with
// streaming binary ("FIBC" v1), O(1) scientific, or pure-compute ("none") output.
func (a *Application) runList(ctx context.Context, out io.Writer) int {
	if code := a.validateMemoryBudget(out); code != apperrors.ExitSuccess {
		return code
	}

	spec, err := a.Config.ParsedListSpec()
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "Configuration error: %v\n", err)
		return apperrors.ExitErrorConfig
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, a.Config.Timeout)
	defer cancelTimeout()

	var calc fibonacci.Calculator
	if a.Config.Algo != "" && a.Config.Algo != "all" {
		if c, getErr := a.Factory.Get(a.Config.Algo); getErr == nil {
			calc = c
		}
	}

	opts := a.buildFibonacciOptions()
	orchSpec := orchestration.ListSpec{
		IsRange: spec.IsRange,
		Start:   spec.Start,
		End:     spec.End,
		Indices: spec.Indices,
	}
	formatMode := a.Config.EffectiveFormat()
	precision := a.Config.EffectivePrecision()

	if a.Config.OutputFile != "" {
		return a.runListToFile(ctx, out, spec, orchSpec, calc, opts, formatMode, precision)
	}

	emit, flush := cli.StreamListOutput(out, formatMode, precision)
	res, err := orchestration.ExecuteList(ctx, orchestration.ListExecutionConfig{
		Spec:       orchSpec,
		Calculator: calc,
		Opts:       opts,
		Emit:       emit,
	})
	if err != nil {
		return cli.WriteCalculationStatus(a.ErrWriter, err, res.Duration)
	}
	if err := flush(); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing list output: %v\n", err)
		return apperrors.ExitErrorGeneric
	}
	if formatMode == config.FormatNone && !a.Config.Quiet {
		cli.DisplayListSummary(out, spec, res.Count, res.Duration, formatMode)
	}
	return apperrors.ExitSuccess
}

func (a *Application) runListToFile(
	ctx context.Context,
	out io.Writer,
	spec config.ListSpec,
	orchSpec orchestration.ListSpec,
	calc fibonacci.Calculator,
	opts fibonacci.Options,
	formatMode string,
	precision int,
) int {
	var listRes orchestration.ListExecutionResult
	var calcErr error
	fileErr := cli.WriteListToFile(a.Config.OutputFile, formatMode, precision, func(emit func(uint64, []big.Word) error) error {
		var err error
		listRes, err = orchestration.ExecuteList(ctx, orchestration.ListExecutionConfig{
			Spec:       orchSpec,
			Calculator: calc,
			Opts:       opts,
			Emit:       emit,
		})
		if err != nil {
			calcErr = err
			return err
		}
		return nil
	})
	if calcErr != nil {
		return cli.WriteCalculationStatus(a.ErrWriter, calcErr, listRes.Duration)
	}
	if fileErr != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving list result: %v\n", fileErr)
		return apperrors.ExitErrorGeneric
	}
	if !a.Config.Quiet {
		effective := formatMode
		if effective == config.FormatNone {
			effective = config.FormatBin
		}
		cli.DisplayListSummary(out, spec, listRes.Count, listRes.Duration, effective)
		fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
			ui.ColorGreen(), ui.ColorCyan(), a.Config.OutputFile, ui.ColorReset())
	}
	return apperrors.ExitSuccess
}

func (a *Application) buildFibonacciOptions() fibonacci.Options {
	return fibonacci.Options{
		ParallelThreshold: a.Config.Threshold,
		FFTThreshold:      a.Config.FFTThreshold,
		StrassenThreshold: a.Config.StrassenThreshold,
		GCMode:            a.Config.GCControl,
		MemoryLimitBytes:  a.Config.MemoryLimitBytes,
		Logger:            a.logger,
	}
}

// executeCalculations runs the configured calculators and returns their
// results. It suppresses banners and progress output when quiet or streaming
// raw machine formats (bin/sci) directly to stdout.
func (a *Application) executeCalculations(ctx context.Context, out io.Writer) []orchestration.CalculationResult {
	calculatorsToRun := orchestration.GetCalculatorsToRun(a.Config.Algo, a.Factory)

	formatMode := a.Config.EffectiveFormat()
	rawStdout := a.Config.OutputFile == "" && (formatMode == config.FormatBin || formatMode == config.FormatSci)
	silentUI := a.Config.Quiet || rawStdout
	if !silentUI {
		cli.PrintExecutionConfig(a.Config, out)
		names := make([]string, len(calculatorsToRun))
		for i, c := range calculatorsToRun {
			names[i] = c.Name()
		}
		cli.PrintExecutionMode(names, out)
	}

	var progressReporter orchestration.ProgressReporter
	progressOut := out
	if silentUI || a.Config.MachineOutput {
		progressOut = io.Discard
		progressReporter = orchestration.NullProgressReporter{}
	} else {
		progressReporter = orchestration.ProgressReporterFunc(cli.DisplayProgress)
	}

	return orchestration.ExecuteCalculations(ctx, orchestration.ExecutionConfig{
		Calculators:      calculatorsToRun,
		N:                a.Config.N,
		Opts:             a.buildFibonacciOptions(),
		ProgressReporter: progressReporter,
		Out:              progressOut,
	})
}

// validateMemoryBudget checks if the estimated memory usage fits within the
// configured limit (or available host RAM) and verifies output disk space
// when --output is set, recording the parsed memory limit on a.Config.
func (a *Application) validateMemoryBudget(out io.Writer) int {
	report, err := config.ValidateMemoryBudget(a.Config)
	if err == nil {
		if diskErr := config.ValidateOutputDiskSpace(a.Config); diskErr != nil {
			fmt.Fprintf(a.ErrWriter, "Configuration error: %v.\n", diskErr)
			return apperrors.ExitErrorConfig
		}
		a.Config.MemoryLimitBytes = report.LimitBytes
		rawStdout := a.Config.OutputFile == "" && (a.Config.EffectiveFormat() == config.FormatBin || a.Config.EffectiveFormat() == config.FormatSci)
		if a.Config.MemoryLimit != "" && !a.Config.Quiet && !rawStdout {
			fmt.Fprintf(out, "Memory estimate: %s (limit: %s)\n",
				memory.FormatMemoryEstimate(report.Estimate), report.LimitRaw)
		}
		return apperrors.ExitSuccess
	}

	var tooLarge config.IndexTooLargeError
	if errors.As(err, &tooLarge) {
		fmt.Fprintf(a.ErrWriter, "Configuration error: %v.\n", tooLarge)
		return apperrors.ExitErrorConfig
	}

	var parseErr config.MemoryLimitParseError
	if errors.As(err, &parseErr) {
		fmt.Fprintf(a.ErrWriter, "Invalid --memory-limit: %v\n", parseErr.Cause)
		return apperrors.ExitErrorConfig
	}

	var memErr apperrors.MemoryError
	if errors.As(err, &memErr) {
		fmt.Fprintf(a.ErrWriter, "Estimated memory %s exceeds limit %s.\n",
			memory.FormatMemoryEstimate(report.Estimate),
			report.LimitRaw)
		return apperrors.ExitErrorConfig
	}

	fmt.Fprintf(a.ErrWriter, "Memory budget validation failed: %v\n", err)
	return apperrors.ExitErrorConfig
}

// analyzeResultsWithOutput selects the best result, presents it (raw format,
// quiet, or human summary), and saves it to a file when --output is set.
func (a *Application) analyzeResultsWithOutput(results []orchestration.CalculationResult, outputCfg cli.OutputConfig, out io.Writer) int {
	bestPtr := findBestResult(results)
	var best *orchestration.CalculationResult
	if bestPtr != nil {
		v := *bestPtr
		best = &v
	}
	rawStdout := outputCfg.OutputFile == "" && (outputCfg.Format == config.FormatBin || outputCfg.Format == config.FormatSci)
	exitCode := a.present(results, bestPtr, outputCfg, rawStdout, out)
	if best != nil && exitCode == apperrors.ExitSuccess {
		if err := a.saveResultIfNeeded(best, outputCfg); err != nil {
			return apperrors.ExitErrorGeneric
		}
		if outputCfg.OutputFile != "" && !outputCfg.Quiet {
			fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
				ui.ColorGreen(), ui.ColorCyan(), outputCfg.OutputFile, ui.ColorReset())
		}
	}
	return exitCode
}

func (a *Application) present(
	results []orchestration.CalculationResult,
	best *orchestration.CalculationResult,
	outputCfg cli.OutputConfig,
	rawStdout bool,
	out io.Writer,
) int {
	if (outputCfg.Quiet || rawStdout) && best != nil {
		if orchestration.HasResultMismatch(results) {
			fmt.Fprintf(a.ErrWriter, "%s\n", orchestration.MismatchMessage)
			return apperrors.ExitErrorMismatch
		}
		stdoutFmt := outputCfg.Format
		if stdoutFmt == "" {
			stdoutFmt = config.FormatNone
		}
		if stdoutFmt == config.FormatNone && outputCfg.Quiet && !outputCfg.FormatExplicit {
			stdoutFmt = config.FormatSci
		}
		if err := cli.WriteFormattedOutput(out, best.Result, a.Config.N, stdoutFmt, outputCfg.Precision); err != nil {
			fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", err)
			return apperrors.ExitErrorGeneric
		}
		return apperrors.ExitSuccess
	}

	presOpts := orchestration.PresentationOptions{
		N:         a.Config.N,
		Verbose:   a.Config.Verbose,
		Details:   a.Config.Details,
		ShowValue: a.Config.ShowValue,
	}
	var writeErr error
	presenter := cli.CLIResultPresenter{
		MachineOutput: a.Config.MachineOutput,
		Precision:     outputCfg.Precision,
		WriteErr:      &writeErr,
	}
	code := orchestration.AnalyzeComparisonResults(results, presOpts, presenter, presenter, out, a.ErrWriter)
	if code == apperrors.ExitSuccess && writeErr != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", writeErr)
		return apperrors.ExitErrorGeneric
	}
	return code
}

// findBestResult picks the fastest successful result, or nil if there is none.
func findBestResult(results []orchestration.CalculationResult) *orchestration.CalculationResult {
	var bestResult *orchestration.CalculationResult
	for i := range results {
		if results[i].Err == nil {
			if bestResult == nil || results[i].Duration < bestResult.Duration {
				bestResult = &results[i]
			}
		}
	}
	return bestResult
}

func (a *Application) saveResultIfNeeded(res *orchestration.CalculationResult, cfg cli.OutputConfig) error {
	if cfg.OutputFile == "" {
		return nil
	}
	if err := cli.WriteResultToFile(res.Result, a.Config.N, res.Duration, res.Name, cfg); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving result: %v\n", err)
		return err
	}
	return nil
}
