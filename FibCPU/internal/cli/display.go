// Display, progress reporting, and persistence functions for the CLI.
//
// # Naming Conventions
//
// Functions in this file follow consistent naming patterns based on their behavior:
//
//   - Display* functions write formatted output to an [io.Writer].
//     They handle presentation logic and colorization.
//     Examples: [DisplayResult], [DisplayProgress].
//
//   - Pure formatting helpers (duration, numbers, ETA) live in the format
//     package and should be imported from there directly.
//
//   - Write* functions write data to files or structured output streams.
//     Examples: [WriteResultToFile], [WriteFormattedOutput].
//
//   - Print* functions write to stdout as convenience wrappers.
//     Examples: [PrintExecutionConfig], [PrintExecutionMode].

package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/metrics"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// === UI rendering ===

// DisplayProgress manages the asynchronous display of a spinner and progress bar.
func DisplayProgress(wg *sync.WaitGroup, progressChan <-chan progress.ProgressUpdate, numCalculators int, out io.Writer) {
	defer wg.Done()

	agg := orchestration.NewProgressAggregator(numCalculators)
	if agg == nil {
		orchestration.DrainChannel(progressChan)
		return
	}

	// One goroutine (this one) owns the line, so there is nothing to
	// synchronize — see progressLine for what this replaced (audit DEP-02).
	line := newProgressLine(out)
	defer line.Clear()

	label := "Progress"
	if agg.IsMultiCalculator() {
		label = "Avg progress"
	}

	ticker := time.NewTicker(ProgressRefreshRate)
	defer ticker.Stop()

	for {
		select {
		case update, ok := <-progressChan:
			if !ok {
				line.Clear()
				finalProgress := agg.CalculateAverage()
				bar := format.ProgressBar(finalProgress, ProgressBarWidth)
				etaStr := "< 1s"
				if finalProgress < 1.0 {
					etaStr = "N/A (interrupted)"
				}
				fmt.Fprintf(out, "%s: %6.2f%% [%s] ETA: %s\n", label, finalProgress*100, bar, etaStr)
				return
			}
			agg.Update(update)
		case <-ticker.C:
			avgProgress := agg.CalculateAverage()
			eta := agg.GetETA()
			bar := format.ProgressBar(avgProgress, ProgressBarWidth)
			etaStr := format.FormatETA(eta)
			line.Draw(fmt.Sprintf(" %s: %6.2f%% [%s] ETA: %s", label, avgProgress*100, bar, etaStr))
		}
	}
}

func displayResultHeader(out io.Writer, bitLen int) error {
	_, err := fmt.Fprintf(out, "Result binary size: %s%s%s bits.\n",
		ui.ColorCyan(), format.FormatNumberString(strconv.Itoa(bitLen)), ui.ColorReset())
	return err
}

func displayDetailedAnalysis(out io.Writer, numDigits int64, sci string, duration time.Duration) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Detailed result analysis ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}

	durationStr := format.FormatExecutionDuration(duration)
	if duration == 0 {
		durationStr = "< 1µs"
	}
	if _, err := fmt.Fprintf(out, "Calculation time        : %s%s%s\n", ui.ColorGreen(), durationStr, ui.ColorReset()); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "Number of digits        : %s%s%s\n",
		ui.ColorCyan(), format.FormatNumberString(strconv.FormatInt(numDigits, 10)), ui.ColorReset()); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "Scientific notation     : %s%s%s\n", ui.ColorCyan(), sci, ui.ColorReset()); err != nil {
		return err
	}
	return nil
}

func displayScientificValue(out io.Writer, sci string, bitLen int, n uint64) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Calculated value ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}
	if bitLen == 0 {
		_, err := fmt.Fprintf(out, "F(%s%d%s) = %s0%s\n",
			ui.ColorMagenta(), n, ui.ColorReset(), ui.ColorGreen(), ui.ColorReset())
		return err
	}
	_, err := fmt.Fprintf(out, "F(%s%d%s) ≈ %s%s%s (%s%s%s bits)\n",
		ui.ColorMagenta(), n, ui.ColorReset(),
		ui.ColorGreen(), sci, ui.ColorReset(),
		ui.ColorCyan(), format.FormatNumberString(strconv.Itoa(bitLen)), ui.ColorReset())
	return err
}

// DisplayResult formats and prints the final calculation result using O(1)
// binary metadata and canonical O(1) scientific notation (zero base-10 conversion).
func DisplayResult(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, out io.Writer) {
	_ = WriteDisplayResult(result, n, duration, verbose, details, showValue, orchestration.DefaultScientificPrecision, out)
}

// WriteDisplayResult renders the final calculation result with configurable
// scientific precision and returns the first write error encountered on out.
func WriteDisplayResult(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, precision int, out io.Writer) error {
	if result == nil {
		return nil
	}
	bitLen := result.BitLen()
	if err := displayResultHeader(out, bitLen); err != nil {
		return fmt.Errorf("failed to write result header: %w", err)
	}

	var numDigits int64
	var sci string
	if details || showValue || verbose {
		numDigits, sci = orchestration.FormatScientific(result, precision)
	}

	if details {
		if err := displayDetailedAnalysis(out, numDigits, sci, duration); err != nil {
			return fmt.Errorf("failed to write result analysis: %w", err)
		}
		if duration > 0 {
			if err := displayIndicators(out, metrics.Compute(result, n, duration)); err != nil {
				return fmt.Errorf("failed to write result indicators: %w", err)
			}
		}
	}

	if showValue || verbose {
		if err := displayScientificValue(out, sci, bitLen, n); err != nil {
			return fmt.Errorf("failed to write calculated value: %w", err)
		}
	}
	return nil
}

// displayIndicators prints post-calculation O(1) indicators of interest.
func displayIndicators(out io.Writer, ind *metrics.Indicators) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Indicators of interest ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "Throughput (bits)       : %s%s%s\n",
		ui.ColorGreen(), metrics.FormatBitsPerSecond(ind.BitsPerSecond), ui.ColorReset()); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Throughput (digits)     : %s%s%s\n",
		ui.ColorGreen(), metrics.FormatDigitsPerSecond(ind.DigitsPerSecond), ui.ColorReset()); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Doubling steps          : %s%d%s  (%s%.2f steps/s%s)\n",
		ui.ColorCyan(), ind.DoublingSteps, ui.ColorReset(),
		ui.ColorCyan(), ind.StepsPerSecond, ui.ColorReset()); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "Golden ratio deviation  : %s%.4f%%%s\n",
		ui.ColorMagenta(), ind.GoldenRatioDeviation, ui.ColorReset()); err != nil {
		return err
	}

	parity := "odd"
	if ind.IsEven {
		parity = "even"
	}
	_, err := fmt.Fprintf(out, "Parity                  : %s%s%s\n",
		ui.ColorMagenta(), parity, ui.ColorReset())
	return err
}

// === Persistence & machine output ===

// fileWriteBufferSize is the bufio.Writer buffer size (256 KiB) used when
// persisting Fibonacci outputs to disk or stdout streams.
const fileWriteBufferSize = 256 << 10

// OutputConfig holds configuration for result output.
type OutputConfig struct {
	OutputFile     string
	Format         string
	FormatExplicit bool
	Precision      int
	Quiet          bool
	Verbose        bool
	ShowValue      bool
}

// WriteFormattedOutput writes a single calculation result to out according to
// formatMode ("bin", "sci", or "none").
//   - "bin": raw canonical FIBC v1 frame (no trailing newline or text).
//   - "sci": canonical O(1) scientific string followed by '\n'.
//   - "none": no-op.
func WriteFormattedOutput(out io.Writer, result *big.Int, n uint64, formatMode string, precision int) error {
	if result == nil {
		return nil
	}
	switch formatMode {
	case config.FormatBin:
		if err := fibc.WriteBigInt(out, n, result); err != nil {
			return fmt.Errorf("failed to write FIBC v1 output: %w", err)
		}
		return nil
	case config.FormatSci:
		_, sci := orchestration.FormatScientific(result, precision)
		if _, err := io.WriteString(out, sci+"\n"); err != nil {
			return fmt.Errorf("failed to write scientific output: %w", err)
		}
		return nil
	default:
		return nil
	}
}

// WriteResultToFile writes a calculation result atomically to cfg.OutputFile.
//   - Format == "bin": raw canonical FIBC v1 binary frame.
//   - Format == "sci": canonical O(1) scientific notation line.
//   - Format == "none" (default): metadata report with Bits, Digits, and O(1) Scientific.
func WriteResultToFile(result *big.Int, n uint64, duration time.Duration, algo string, cfg OutputConfig) error {
	if cfg.OutputFile == "" {
		return nil
	}
	if result == nil {
		return errors.New("cannot write nil calculation result")
	}
	return writeOutputFile(cfg.OutputFile, func(w io.Writer) error {
		switch cfg.Format {
		case config.FormatBin:
			return fibc.WriteBigInt(w, n, result)
		case config.FormatSci:
			_, sci := orchestration.FormatScientific(result, cfg.Precision)
			_, err := io.WriteString(w, sci+"\n")
			return err
		default:
			return writeMetadataReport(w, result, n, duration, algo, cfg.Precision)
		}
	})
}

func writeMetadataReport(w io.Writer, result *big.Int, n uint64, duration time.Duration, algo string, precision int) error {
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)
	numDigits, sci := orchestration.FormatScientific(result, precision)

	fmt.Fprintf(bw, "# Fibonacci Calculation Result\n")
	fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(bw, "# Algorithm: %s\n", algo)
	fmt.Fprintf(bw, "# Duration: %s\n", duration)
	fmt.Fprintf(bw, "# N: %d\n", n)
	fmt.Fprintf(bw, "# Bits: %d\n", result.BitLen())
	fmt.Fprintf(bw, "# Digits: %d\n", numDigits)
	fmt.Fprintf(bw, "# Scientific: %s\n", sci)
	fmt.Fprintf(bw, "\n")
	if result.Sign() == 0 {
		fmt.Fprintf(bw, "F(%d) = 0\n", n)
	} else {
		fmt.Fprintf(bw, "F(%d) ≈ %s\n", n, sci)
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
}

// writeOutputFile atomically writes path (creating its parent directory if
// needed) via a same-directory temp file and rename so a failed write or full
// disk never leaves a truncated target file behind.
func writeOutputFile(path string, write func(io.Writer) error) (err error) {
	if path == "" {
		return nil
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			return fmt.Errorf("failed to create directory: %w", mkErr)
		}
	}

	tmp, err := os.CreateTemp(dir, ".fibcalc-out-*")
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("failed to set output file permissions: %w", err)
	}

	if err := write(tmp); err != nil {
		_ = tmp.Close()
		return err
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to close output file: %w", err)
	}

	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("failed to finalize output file: %w", err)
	}

	cleanup = false
	return nil
}
