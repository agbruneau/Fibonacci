package cli

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// PrintExecutionConfig displays the current execution configuration to the user.
// It shows the target Fibonacci number, timeout, environment details, and
// optimization thresholds.
//
// Parameters:
//   - cfg: The application configuration.
//   - out: The writer for standard output.
func PrintExecutionConfig(cfg config.AppConfig, out io.Writer) {
	fmt.Fprintf(out, "--- Execution Configuration ---\n")
	fmt.Fprintf(out, "Calculating %sF(%d)%s with a timeout of %s%s%s.\n",
		ui.ColorMagenta(), cfg.N, ui.ColorReset(), ui.ColorYellow(), cfg.Timeout, ui.ColorReset())
	fmt.Fprintf(out, "Environment: %s%d%s logical processors, Go %s%s%s.\n",
		ui.ColorCyan(), max(runtime.GOMAXPROCS(0), 1), ui.ColorReset(), ui.ColorCyan(), runtime.Version(), ui.ColorReset())
	fmt.Fprintf(out, "Optimization thresholds: Parallelism=%s%s%s, FFT=%s%s%s.\n",
		ui.ColorCyan(), formatThreshold(cfg.Threshold), ui.ColorReset(),
		ui.ColorCyan(), formatThreshold(cfg.FFTThreshold), ui.ColorReset())
}

// formatThreshold renders a threshold for display. config.ThresholdDisabled
// (-1) is a valid value since audit H-02 — it is what calibration persists on
// hosts where sequential (or non-FFT) wins — so print what it means rather
// than a bare "-1 bits".
func formatThreshold(bits int) string {
	if bits == config.ThresholdDisabled {
		return "disabled"
	}
	return fmt.Sprintf("%d bits", bits)
}

// PrintExecutionMode displays the execution mode (single algorithm vs comparison).
// names is the list of human-readable algorithm names that will run.
func PrintExecutionMode(names []string, out io.Writer) {
	if len(names) == 0 {
		return
	}
	var modeDesc string
	if len(names) > 1 {
		modeDesc = "Parallel comparison of all algorithms"
	} else {
		modeDesc = fmt.Sprintf("Single calculation with the %s%s%s algorithm",
			ui.ColorGreen(), names[0], ui.ColorReset())
	}
	fmt.Fprintf(out, "Execution mode: %s.\n", modeDesc)
	fmt.Fprintf(out, "\n--- Starting Execution ---\n")
}

// FormatDuration formats an execution duration with sub-millisecond precision
// (microseconds below 1ms, milliseconds below 1s, standard Go duration above)
// so callers in internal/app avoid importing internal/format directly.
func FormatDuration(d time.Duration) string {
	return format.FormatExecutionDuration(d)
}
