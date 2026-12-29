package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/agbruneau/Fib/CPU/internal/apperrors"
	"github.com/agbruneau/Fib/CPU/internal/cli"
	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/ui"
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
		Sequence:       a.Config.EffectiveSequence(),
		Format:         formatMode,
		FormatExplicit: a.Config.FormatExplicit,
		Precision:      a.Config.EffectivePrecision(),
		Quiet:          a.Config.Quiet,
		Verbose:        a.Config.Verbose,
		ShowValue:      a.Config.ShowValue,
	}
	return a.analyzeResultsWithOutput(results, outputCfg, out)
}

// runList executes a contiguous Fibonacci/Lucas range or arbitrary index list
// with streaming binary (FIBC/LUCC v1), O(1) scientific, or pure-compute output.
func (a *Application) runList(ctx context.Context, out io.Writer) int {
	if code := a.validateMemoryBudget(out); code != apperrors.ExitSuccess {
		return code
	}

	spec, err := a.Config.ParsedListSpec()
	if err != nil {
		fmt.Fprintf(a.ErrWriter, "Configuration error: %v\n", err)
		a.emitMachineError(apperrors.ErrCodeUsage, apperrors.ExitErrorConfig, err)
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
	seq := a.Config.EffectiveSequence()

	if seq == config.SequencePair {
		return a.runListPair(ctx, out, spec, orchSpec, calc, opts, formatMode, precision)
	}

	if a.Config.OutputFile != "" {
		return a.runListToFile(ctx, out, spec, orchSpec, calc, opts, formatMode, seq, precision)
	}

	emit, flush := cli.StreamListOutputForSequence(out, formatMode, seq, precision)
	res, err := orchestration.ExecuteList(ctx, orchestration.ListExecutionConfig{
		Spec:       orchSpec,
		Calculator: calc,
		Opts:       opts,
		Emit:       emit,
	})
	if err != nil {
		code := cli.WriteCalculationStatus(a.ErrWriter, err, res.Duration)
		a.emitMachineError(apperrors.ErrorCodeFor(err), code, err)
		return code
	}
	if err := flush(); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing list output: %v\n", err)
		a.emitMachineError(apperrors.ErrorCodeFor(err), apperrors.ExitErrorGeneric, err)
		return apperrors.ExitErrorGeneric
	}
	if formatMode == config.FormatNone && !a.Config.Quiet {
		cli.DisplayListSummary(out, spec, res.Count, res.Duration, formatMode)
	}
	return apperrors.ExitSuccess
}

func (a *Application) runListPair(
	ctx context.Context,
	out io.Writer,
	spec config.ListSpec,
	orchSpec orchestration.ListSpec,
	calc fibonacci.Calculator,
	opts fibonacci.Options,
	formatMode string,
	precision int,
) int {
	if a.Config.OutputFile != "" {
		var listRes orchestration.ListExecutionResult
		var calcErr error
		fileErr := cli.WriteListPairToFile(a.Config.OutputFile, formatMode, precision, func(emit func(uint64, []big.Word, []big.Word) error) error {
			var err error
			listRes, err = orchestration.ExecuteListPair(ctx, orchestration.ListPairExecutionConfig{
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
			code := cli.WriteCalculationStatus(a.ErrWriter, calcErr, listRes.Duration)
			a.emitMachineError(apperrors.ErrorCodeFor(calcErr), code, calcErr)
			return code
		}
		if fileErr != nil {
			fmt.Fprintf(a.ErrWriter, "Error saving list result: %v\n", fileErr)
			a.emitMachineError(apperrors.ErrorCodeFor(fileErr), apperrors.ExitErrorGeneric, fileErr)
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

	emit, flush := cli.StreamListPairOutput(out, formatMode, precision)
	res, err := orchestration.ExecuteListPair(ctx, orchestration.ListPairExecutionConfig{
		Spec:       orchSpec,
		Calculator: calc,
		Opts:       opts,
		Emit:       emit,
	})
	if err != nil {
		code := cli.WriteCalculationStatus(a.ErrWriter, err, res.Duration)
		a.emitMachineError(apperrors.ErrorCodeFor(err), code, err)
		return code
	}
	if err := flush(); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing list output: %v\n", err)
		a.emitMachineError(apperrors.ErrorCodeFor(err), apperrors.ExitErrorGeneric, err)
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
	sequence string,
	precision int,
) int {
	var listRes orchestration.ListExecutionResult
	var calcErr error
	fileErr := cli.WriteListToFileForSequence(a.Config.OutputFile, formatMode, sequence, precision, func(emit func(uint64, []big.Word) error) error {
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
		code := cli.WriteCalculationStatus(a.ErrWriter, calcErr, listRes.Duration)
		a.emitMachineError(apperrors.ErrorCodeFor(calcErr), code, calcErr)
		return code
	}
	if fileErr != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving list result: %v\n", fileErr)
		a.emitMachineError(apperrors.ErrorCodeFor(fileErr), apperrors.ExitErrorGeneric, fileErr)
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
		Sequence:          a.Config.EffectiveSequence(),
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
	switch {
	case a.Config.ProgressStderr && a.Config.N >= cli.MinStderrProgressIndex:
		progressOut = a.ErrWriter
		progressReporter = cli.NewStderrProgressReporter(a.Config.N)
	case silentUI || a.Config.MachineOutput:
		progressOut = io.Discard
		progressReporter = orchestration.NullProgressReporter{}
	default:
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
			a.emitMachineError(apperrors.ErrorCodeFor(diskErr), apperrors.ExitErrorConfig, diskErr)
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
		a.emitMachineError(apperrors.ErrorCodeFor(tooLarge), apperrors.ExitErrorConfig, tooLarge)
		return apperrors.ExitErrorConfig
	}

	var parseErr config.MemoryLimitParseError
	if errors.As(err, &parseErr) {
		fmt.Fprintf(a.ErrWriter, "Invalid --memory-limit: %v\n", parseErr.Cause)
		a.emitMachineError(apperrors.ErrorCodeFor(parseErr), apperrors.ExitErrorConfig, parseErr)
		return apperrors.ExitErrorConfig
	}

	var memErr apperrors.MemoryError
	if errors.As(err, &memErr) {
		fmt.Fprintf(a.ErrWriter, "Estimated memory %s exceeds limit %s.\n",
			memory.FormatMemoryEstimate(report.Estimate),
			report.LimitRaw)
		a.emitMachineError(apperrors.ErrorCodeFor(memErr), apperrors.ExitErrorConfig, memErr)
		return apperrors.ExitErrorConfig
	}

	fmt.Fprintf(a.ErrWriter, "Memory budget validation failed: %v\n", err)
	a.emitMachineError(apperrors.ErrorCodeFor(err), apperrors.ExitErrorConfig, err)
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
		return a.finalizeCryptoAndSave(best, outputCfg, rawStdout, out)
	}
	return exitCode
}

type mismatchError struct{}

func (mismatchError) Error() string { return orchestration.MismatchMessage }

func (a *Application) present(
	results []orchestration.CalculationResult,
	best *orchestration.CalculationResult,
	outputCfg cli.OutputConfig,
	rawStdout bool,
	out io.Writer,
) int {
	if (outputCfg.Quiet || rawStdout) && best != nil {
		return a.presentQuietOrRaw(results, best, outputCfg, out)
	}

	presOpts := orchestration.PresentationOptions{
		N:         a.Config.N,
		Sequence:  outputCfg.Sequence,
		Verbose:   a.Config.Verbose,
		Details:   a.Config.Details,
		ShowValue: a.Config.ShowValue,
	}
	var writeErr error
	presenter := cli.CLIResultPresenter{
		MachineOutput: a.Config.MachineOutput,
		Sequence:      outputCfg.Sequence,
		Precision:     outputCfg.Precision,
		WriteErr:      &writeErr,
	}
	tableOut := out
	if outputCfg.Quiet || rawStdout {
		tableOut = io.Discard
	}
	code := orchestration.AnalyzeComparisonResults(results, presOpts, presenter, presenter, tableOut, a.ErrWriter)
	if code == apperrors.ExitSuccess && writeErr != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", writeErr)
		a.emitMachineError(apperrors.ErrorCodeFor(writeErr), apperrors.ExitErrorGeneric, writeErr)
		return apperrors.ExitErrorGeneric
	}
	a.emitComparisonFailure(code, results)
	return code
}

func (a *Application) presentQuietOrRaw(
	results []orchestration.CalculationResult,
	best *orchestration.CalculationResult,
	outputCfg cli.OutputConfig,
	out io.Writer,
) int {
	if orchestration.HasResultMismatch(results) {
		fmt.Fprintf(a.ErrWriter, "%s\n", orchestration.MismatchMessage)
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, apperrors.ExitErrorMismatch, mismatchError{})
		return apperrors.ExitErrorMismatch
	}
	if outputCfg.OutputFile != "" && outputCfg.Format == config.FormatBin {
		return apperrors.ExitSuccess
	}
	stdoutFmt := outputCfg.Format
	if stdoutFmt == "" {
		stdoutFmt = config.FormatNone
	}
	if stdoutFmt == config.FormatNone && outputCfg.Quiet && !outputCfg.FormatExplicit {
		stdoutFmt = config.FormatSci
	}
	if err := cli.WriteFormattedSequenceOutput(out, best.Result, best.LucasResult, a.Config.N, outputCfg.Sequence, stdoutFmt, outputCfg.Precision); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", err)
		a.emitMachineError(apperrors.ErrorCodeFor(err), apperrors.ExitErrorGeneric, err)
		return apperrors.ExitErrorGeneric
	}
	return apperrors.ExitSuccess
}

func (a *Application) emitComparisonFailure(code int, results []orchestration.CalculationResult) {
	if code == apperrors.ExitSuccess {
		return
	}
	if code == apperrors.ExitErrorMismatch {
		a.emitMachineError(apperrors.ErrCodeVerifyFailed, code, mismatchError{})
		return
	}
	rootErr := firstRootCalculationError(results)
	a.emitMachineError(apperrors.ErrorCodeFor(rootErr), code, rootErr)
}

func firstRootCalculationError(results []orchestration.CalculationResult) error {
	var firstErr error
	for i := range results {
		if results[i].Err == nil {
			continue
		}
		if firstErr == nil || (errors.Is(firstErr, context.Canceled) && !errors.Is(results[i].Err, context.Canceled)) {
			firstErr = results[i].Err
		}
	}
	if firstErr == nil {
		return errors.New("calculation failed")
	}
	return firstErr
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
	if err := cli.WriteSequenceResultToFile(res.Result, res.LucasResult, a.Config.N, res.Duration, res.Name, cfg); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving result: %v\n", err)
		a.emitMachineError(apperrors.ErrorCodeFor(err), apperrors.ExitErrorGeneric, err)
		return err
	}
	return nil
}
