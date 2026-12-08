package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/cli"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci/memory"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// runCalculate is a thin orchestrator: it dispatches to the partial-digits
// path, validates the memory budget, applies the timeout, runs the calculators
// and presents the results. Signals are handled by the one root Run installs.
func (a *Application) runCalculate(ctx context.Context, out io.Writer) int {
	// Partial computation mode: last K digits only
	if a.Config.LastDigits > 0 {
		return a.runLastDigits(ctx, out)
	}

	// Memory budget validation
	if code := a.validateMemoryBudget(out); code != apperrors.ExitSuccess {
		return code
	}

	ctx, cancelTimeout := context.WithTimeout(ctx, a.Config.Timeout)
	defer cancelTimeout()

	// Execute calculations
	results := a.executeCalculations(ctx, out)

	// Build output config and present results
	outputCfg := cli.OutputConfig{
		OutputFile: a.Config.OutputFile,
		Quiet:      a.Config.Quiet,
		Verbose:    a.Config.Verbose,
		ShowValue:  a.Config.ShowValue,
	}
	return a.analyzeResultsWithOutput(results, outputCfg, out)
}

// executeCalculations runs the configured calculators and returns their
// results. It also handles the (verbose) banner printing and progress
// reporter selection based on quiet mode.
func (a *Application) executeCalculations(ctx context.Context, out io.Writer) []orchestration.CalculationResult {
	calculatorsToRun := orchestration.GetCalculatorsToRun(a.Config.Algo, a.Factory)

	if !a.Config.Quiet {
		cli.PrintExecutionConfig(a.Config, out)
		names := make([]string, len(calculatorsToRun))
		for i, c := range calculatorsToRun {
			names[i] = c.Name()
		}
		cli.PrintExecutionMode(names, out)
	}

	var progressReporter orchestration.ProgressReporter
	progressOut := out
	if a.Config.Quiet || a.Config.MachineOutput {
		progressOut = io.Discard
		progressReporter = orchestration.NullProgressReporter{}
	} else {
		progressReporter = orchestration.ProgressReporterFunc(cli.DisplayProgress)
	}

	opts := fibonacci.Options{
		ParallelThreshold: a.Config.Threshold,
		FFTThreshold:      a.Config.FFTThreshold,
		StrassenThreshold: a.Config.StrassenThreshold,
		GCMode:            a.Config.GCControl,
		MemoryLimitBytes:  a.Config.MemoryLimitBytes,
		Logger:            a.logger,
	}
	return orchestration.ExecuteCalculations(ctx, orchestration.ExecutionConfig{
		Calculators:      calculatorsToRun,
		N:                a.Config.N,
		Opts:             opts,
		ProgressReporter: progressReporter,
		Out:              progressOut,
	})
}

// validateMemoryBudget checks if the estimated memory usage fits within the
// configured limit. It delegates the pure validation logic to
// config.ValidateMemoryBudget and only handles presentation and exit-code
// mapping here.
//
// On success it also records the parsed limit on a.Config so the calculators
// receive it (audit MEM-01). This is the single place --memory-limit is turned
// into a number, and it runs before both the CLI and the TUI build their
// Options, so it is the natural place to publish the result.
func (a *Application) validateMemoryBudget(out io.Writer) int {
	report, err := config.ValidateMemoryBudget(a.Config)
	if err == nil {
		a.Config.MemoryLimitBytes = report.LimitBytes
		if a.Config.MemoryLimit != "" && !a.Config.Quiet {
			fmt.Fprintf(out, "Memory estimate: %s (limit: %s)\n",
				memory.FormatMemoryEstimate(report.Estimate), report.LimitRaw)
		}
		return apperrors.ExitSuccess
	}

	// Error paths report on ErrWriter: stdout stays reserved for results so
	// scripts capturing it never receive error text as data (ERR-02).
	var tooLarge config.IndexTooLargeError
	if errors.As(err, &tooLarge) {
		fmt.Fprintf(a.ErrWriter, "Configuration error: %v.\n", tooLarge)
		if a.Config.LastDigits == 0 {
			fmt.Fprintf(a.ErrWriter, "Use --last-digits K to compute the last K digits of F(n) in O(K) memory.\n")
		}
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
		if a.Config.LastDigits == 0 {
			fmt.Fprintf(a.ErrWriter, "Consider using --last-digits K for O(K) memory usage.\n")
		}
		return apperrors.ExitErrorConfig
	}

	// Unknown error type: surface it generically.
	fmt.Fprintf(a.ErrWriter, "Memory budget validation failed: %v\n", err)
	return apperrors.ExitErrorConfig
}

// runLastDigits computes only the last K decimal digits of F(N) using modular
// arithmetic, requiring O(K) memory regardless of N. It owns the timeout and
// the presentation; signals come from the root Run installs, and the math
// itself lives in orchestration.ComputeLastDigits.
func (a *Application) runLastDigits(ctx context.Context, out io.Writer) int {
	ctx, cancelTimeout := context.WithTimeout(ctx, a.Config.Timeout)
	defer cancelTimeout()

	k := a.Config.LastDigits
	n := a.Config.N

	// Defense in depth: config.Validate already rejects this at parse time
	// (audit M-02). The guard stays for callers that build an Application
	// programmatically and never run Validate, which is exactly how the
	// SEC-03 regression test reaches this path.
	if k > config.MaxLastDigits {
		fmt.Fprintf(a.ErrWriter, "Error: --last-digits %d exceeds the maximum of %d digits.\n", k, config.MaxLastDigits)
		return apperrors.ExitErrorConfig
	}

	if !a.Config.Quiet {
		fmt.Fprintf(out, "Computing last %d digits of F(%d)...\n", k, n)
	}

	start := time.Now()
	res, err := orchestration.ComputeLastDigits(ctx, n, k)
	if err != nil {
		// Centralized error handling: maps timeout/cancel/generic to the
		// correct exit code and writes a uniform "Status: …" message to
		// the user-facing stream (matches the comparison-mode behavior).
		return cli.WriteCalculationStatus(a.ErrWriter, err, time.Since(start))
	}

	if a.Config.Quiet {
		fmt.Fprintln(out, res.Digits)
	} else {
		fmt.Fprintf(out, "Last %d digits of F(%d): %s\n", k, n, res.Digits)
		fmt.Fprintf(out, "Computed in %s\n", cli.FormatDuration(res.Duration))
	}

	// --output is honored here too (audit 2026-11-07): this path used to return
	// without writing it, so `--last-digits 5 -o f.txt` exited 0 and no f.txt
	// existed. Same error contract as saveResultIfNeeded.
	outputCfg := cli.OutputConfig{OutputFile: a.Config.OutputFile, Quiet: a.Config.Quiet}
	if err := cli.WriteLastDigitsToFile(res.Digits, n, res.Duration, outputCfg); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving result: %v\n", err)
		return apperrors.ExitErrorGeneric
	}
	if outputCfg.OutputFile != "" && !outputCfg.Quiet {
		fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
			ui.ColorGreen(), ui.ColorCyan(), outputCfg.OutputFile, ui.ColorReset())
	}

	return apperrors.ExitSuccess
}

// capturingCLIResultPresenter wraps cli.CLIResultPresenter to retain the
// base-10 decimal string produced during presentation (-c/-v or a
// DecimalMetadata fallback) so --output export reuses it without running a
// second full conversion, while keeping orchestration.ResultPresenter and
// cli.CLIResultPresenter signatures untouched (PERF-12, ANOM-06).
type capturingCLIResultPresenter struct {
	cli.CLIResultPresenter
	formatted string
	writeErr  error
}

func (p *capturingCLIResultPresenter) PresentResult(result orchestration.CalculationResult, n uint64, verbose, details, showValue bool, out io.Writer) {
	p.formatted, p.writeErr = cli.WriteDisplayResult(result.Result, n, result.Duration, verbose, details, showValue, out)
}

// analyzeResultsWithOutput chains the three result-handling responsibilities:
// selecting the best result, presenting it (quiet vs verbose), and saving it
// to a file when requested. Any full base-10 string materialized during
// presentation is threaded into file export so combined flags such as
// `-d -c -o` or `-q -o` convert the result only once (PERF-12, ANOM-06).
func (a *Application) analyzeResultsWithOutput(results []orchestration.CalculationResult, outputCfg cli.OutputConfig, out io.Writer) int {
	bestPtr := findBestResult(results)
	// Copy the value out before present(): AnalyzeComparisonResults sorts
	// results in place, which would invalidate a pointer held into the slice.
	var best *orchestration.CalculationResult
	if bestPtr != nil {
		v := *bestPtr
		best = &v
	}
	exitCode, formatted := a.present(results, bestPtr, outputCfg, out)
	if best != nil && exitCode == apperrors.ExitSuccess {
		if err := a.saveFormattedResultIfNeeded(best, formatted, outputCfg); err != nil {
			return apperrors.ExitErrorGeneric
		}
		if outputCfg.OutputFile != "" && !outputCfg.Quiet {
			fmt.Fprintf(out, "\n%s✓ Result saved to: %s%s%s\n",
				ui.ColorGreen(), ui.ColorCyan(), outputCfg.OutputFile, ui.ColorReset())
		}
	}
	return exitCode
}

// present renders the results to the user and returns the resulting exit
// code along with any base-10 rendering already produced during presentation
// (empty when no full decimal conversion occurred) so --output export can
// reuse it without converting twice (PERF-12, ANOM-06). In quiet mode with at
// least one success, it prints the value alone; otherwise it delegates to the
// comparison analyzer.
func (a *Application) present(
	results []orchestration.CalculationResult,
	best *orchestration.CalculationResult,
	outputCfg cli.OutputConfig,
	out io.Writer,
) (exitCode int, formatted string) {
	if outputCfg.Quiet && best != nil {
		// Quiet mode must still honor comparison mode's purpose: never emit a
		// value when the algorithms disagree. Without this, `--algo all --quiet`
		// would print the fastest result and exit 0 on a real divergence.
		//
		// Quiet silences stdout, not diagnostics: reporting nothing at all left
		// the caller with an empty stdout and exit 3 to interpret on its own
		// (audit M-06). The message goes to ErrWriter, so a script capturing
		// stdout still gets exactly nothing.
		if orchestration.HasResultMismatch(results) {
			fmt.Fprintf(a.ErrWriter, "%s\n", orchestration.MismatchMessage)
			return apperrors.ExitErrorMismatch, ""
		}
		formatted, err := cli.WriteQuietResult(out, best.Result)
		if err != nil {
			fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", err)
			return apperrors.ExitErrorGeneric, formatted
		}
		return apperrors.ExitSuccess, formatted
	}
	presOpts := orchestration.PresentationOptions{
		N:         a.Config.N,
		Verbose:   a.Config.Verbose,
		Details:   a.Config.Details,
		ShowValue: a.Config.ShowValue,
	}
	presenter := &capturingCLIResultPresenter{
		CLIResultPresenter: cli.CLIResultPresenter{MachineOutput: a.Config.MachineOutput},
	}
	code := orchestration.AnalyzeComparisonResults(results, presOpts, presenter, presenter, out, a.ErrWriter)
	if code == apperrors.ExitSuccess && presenter.writeErr != nil {
		fmt.Fprintf(a.ErrWriter, "Error writing result: %v\n", presenter.writeErr)
		return apperrors.ExitErrorGeneric, presenter.formatted
	}
	return code, presenter.formatted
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
	return a.saveFormattedResultIfNeeded(res, "", cfg)
}

func (a *Application) saveFormattedResultIfNeeded(res *orchestration.CalculationResult, formatted string, cfg cli.OutputConfig) error {
	if cfg.OutputFile == "" {
		return nil
	}
	if err := cli.WriteFormattedResultToFile(res.Result, formatted, a.Config.N, res.Duration, res.Name, cfg); err != nil {
		fmt.Fprintf(a.ErrWriter, "Error saving result: %v\n", err)
		return err
	}
	return nil
}
