// This file holds what is left of calibration's own output helpers after the
// presentation port (audit ARC-01): one line of narration, phrased here and
// rendered by the adapter. printCalibrationResults moved to internal/cli as the
// CalibrationReporter.Summary implementation, taking the tabwriter, the colors
// and the internal/format dependency with it.

package calibration

import (
	"fmt"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
)

// formatThresholdBits renders a threshold value for calibration notices,
// printing "disabled" instead of "-1 bits" for config.ThresholdDisabled.
func formatThresholdBits(bits int) string {
	if bits == config.ThresholdDisabled {
		return "disabled"
	}
	return fmt.Sprintf("%d bits", bits)
}

// printCalibrationOutput reports the thresholds a calibration settled on.
//
// Parameters:
//   - cfg: The updated configuration with calibration results.
//   - rep: The reporter that renders it.
func printCalibrationOutput(cfg config.AppConfig, rep Reporter) {
	rep.Notice("Auto-calibration: parallelism=%s, FFT=%s, Strassen=%s",
		formatThresholdBits(cfg.Threshold),
		formatThresholdBits(cfg.FFTThreshold),
		formatThresholdBits(cfg.StrassenThreshold))
}
