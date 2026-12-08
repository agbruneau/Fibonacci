// This file implements calibration's presentation port for the terminal.

package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/calibration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// CalibrationReporter renders calibration narration for a terminal reader. It
// is the CLI-side implementation of calibration.Reporter (audit ARC-01).
//
// The colors and the summary table live here so that internal/calibration, an
// application-layer package, does no presentation and imports neither
// internal/ui nor internal/format. The package owns the wording; this adapter
// owns the decision of how it looks.
//
// Emphasis is per line, by message kind, rather than per value: a
// recommendation is a green line, with no threshold picked out in a second
// color. The table keeps its per-column coloring, which is where the
// highlighting actually helps.
type CalibrationReporter struct {
	out io.Writer
}

// Compile-time check that the adapter satisfies the port.
var _ calibration.Reporter = (*CalibrationReporter)(nil)

// NewCalibrationReporter returns a reporter writing to out.
func NewCalibrationReporter(out io.Writer) *CalibrationReporter {
	return &CalibrationReporter{out: out}
}

// Notice renders ordinary progress in the theme's success color.
func (r *CalibrationReporter) Notice(msg string, args ...any) {
	fmt.Fprintf(r.out, "%s%s%s\n", ui.ColorGreen(), fmt.Sprintf(msg, args...), ui.ColorReset())
}

// Warning renders a recoverable problem in the theme's warning color.
func (r *CalibrationReporter) Warning(msg string, args ...any) {
	fmt.Fprintf(r.out, "%sWarning: %s%s\n", ui.ColorYellow(), fmt.Sprintf(msg, args...), ui.ColorReset())
}

// Error renders a run-ending condition in the theme's error color.
func (r *CalibrationReporter) Error(msg string, args ...any) {
	fmt.Fprintf(r.out, "%sError: %s%s\n", ui.ColorRed(), fmt.Sprintf(msg, args...), ui.ColorReset())
}

// Summary renders the completed sweep as an aligned table, one row per
// threshold, with the winning row marked.
//
// Moved here verbatim from calibration/io.go:printCalibrationResults, which is
// what made that package depend on text/tabwriter, internal/format and
// internal/ui to produce a table it had no business formatting.
func (r *CalibrationReporter) Summary(results []calibration.PassResult, best int) {
	fmt.Fprintf(r.out, "\n--- Calibration Summary ---\n")

	labels := make([]string, len(results))
	colWidth := 12 // minimum width covering "Threshold" (9) and historical 12-char column
	for i, res := range results {
		label := fmt.Sprintf("%d bits", res.Threshold)
		if res.Threshold < 0 {
			label = "Sequential"
		}
		labels[i] = label
		if n := utf8.RuneCountInString(label); n > colWidth {
			colWidth = n
		}
	}
	pad := func(n int) string { return strings.Repeat(" ", max(n, 0)) }

	fmt.Fprintf(r.out, "  %sThreshold%s%s │ %sExecution Time%s\n",
		ui.ColorUnderline(), ui.ColorReset(), pad(colWidth-len("Threshold")),
		ui.ColorUnderline(), ui.ColorReset())
	fmt.Fprintf(r.out, "  %s┼%s\n", strings.Repeat("─", colWidth+1), strings.Repeat("─", 25))

	for i, res := range results {
		durationStr := fmt.Sprintf("%sN/A%s", ui.ColorRed(), ui.ColorReset())
		if res.Err == nil {
			durationStr = format.FormatExecutionDuration(res.Duration)
			if res.Duration == 0 {
				durationStr = "< 1µs"
			}
		}

		highlight := ""
		if res.Threshold == best && res.Err == nil {
			highlight = fmt.Sprintf(" %s(Optimal)%s", ui.ColorGreen(), ui.ColorReset())
		}

		fmt.Fprintf(r.out, "  %s%s%s%s │ %s%s%s%s\n",
			ui.ColorCyan(), labels[i], ui.ColorReset(), pad(colWidth-utf8.RuneCountInString(labels[i])),
			ui.ColorYellow(), durationStr, ui.ColorReset(), highlight)
	}
}
