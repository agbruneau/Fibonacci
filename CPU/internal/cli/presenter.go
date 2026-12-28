package cli

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agbruneau/Fib/CPU/internal/format"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/ui"
)

// CLIResultPresenter implements orchestration.ResultPresenter for CLI output.
// It provides formatted, colorized output for calculation results in the
// command-line interface.
type CLIResultPresenter struct {
	// MachineOutput disables ANSI in error messages (use with [github.com/agbruneau/Fib/CPU/internal/ui.InitTheme]).
	MachineOutput bool
	// Sequence selects "fib" (default), "lucas", or "pair" labeling.
	Sequence string
	// Precision sets significant digits for O(1) scientific output (0 uses default 7).
	Precision int
	// WriteErr, when non-nil, captures the first write error from PresentResult.
	WriteErr *error
}

// Verify interface compliance.
var (
	_ orchestration.ResultPresenter = CLIResultPresenter{}
	_ orchestration.ErrorHandler    = CLIResultPresenter{}
)

// PresentComparisonTable displays the comparison summary table with
// algorithm names, durations, and status in a formatted tabular layout.
// Uses manual padding to correctly handle ANSI color codes.
func (CLIResultPresenter) PresentComparisonTable(results []orchestration.CalculationResult, out io.Writer) {
	fmt.Fprintf(out, "\n--- Comparison Summary ---\n")

	// Find the maximum algorithm name width for proper alignment
	maxNameLen := 9     // "Algorithm" header length
	maxDurationLen := 8 // "Duration" header length
	durations := make([]string, len(results))
	for i, res := range results {
		if nameLen := utf8.RuneCountInString(res.Name); nameLen > maxNameLen {
			maxNameLen = nameLen
		}
		durations[i] = format.FormatExecutionDuration(res.Duration)
		if res.Duration == 0 {
			durations[i] = "< 1µs"
		}
		if durLen := utf8.RuneCountInString(durations[i]); durLen > maxDurationLen {
			maxDurationLen = durLen
		}
	}
	pad := func(n int) string { return strings.Repeat(" ", max(n, 0)) }

	// Print header with proper padding
	fmt.Fprintf(out, "%sAlgorithm%s%s   %sDuration%s%s   %sStatus%s\n",
		ui.ColorUnderline(), ui.ColorReset(), pad(maxNameLen-9),
		ui.ColorUnderline(), ui.ColorReset(), pad(maxDurationLen-8),
		ui.ColorUnderline(), ui.ColorReset())

	// Print each result row
	for i, res := range results {
		var status string
		if res.Err != nil {
			status = fmt.Sprintf("%s❌ Failure (%v)%s", ui.ColorRed(), res.Err, ui.ColorReset())
		} else {
			status = fmt.Sprintf("%s✅ Success%s", ui.ColorGreen(), ui.ColorReset())
		}
		fmt.Fprintf(out, "%s%s%s%s   %s%s%s%s   %s\n",
			ui.ColorBlue(), res.Name, ui.ColorReset(), pad(maxNameLen-utf8.RuneCountInString(res.Name)),
			ui.ColorYellow(), durations[i], ui.ColorReset(), pad(maxDurationLen-utf8.RuneCountInString(durations[i])),
			status)
	}
}

// PresentResult displays the final calculation result using the CLI's
// WriteDisplaySequenceResult function with the configured scientific precision.
func (p CLIResultPresenter) PresentResult(result orchestration.CalculationResult, n uint64, verbose, details, showValue bool, out io.Writer) {
	err := WriteDisplaySequenceResult(result.Result, result.LucasResult, p.Sequence, n, result.Duration, verbose, details, showValue, p.Precision, out)
	if p.WriteErr != nil {
		*p.WriteErr = err
	}
}

// HandleError handles calculation errors and returns an appropriate exit code.
//
// MachineOutput is not consulted here: app.Run passes --machine to
// ui.InitTheme, which installs the no-color theme, so ui.Color* already
// returns empty strings in that mode. The former "pick the no-color provider
// under --machine" branch selected an empty result that was already empty
// (audit API-04).
func (CLIResultPresenter) HandleError(err error, duration time.Duration, out io.Writer) int {
	return WriteCalculationStatus(out, err, duration)
}
