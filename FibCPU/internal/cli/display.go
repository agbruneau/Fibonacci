// Display, progress reporting, and persistence functions for the CLI.
//
// # Naming Conventions
//
// Functions in this file follow consistent naming patterns based on their behavior:
//
//   - Display* functions write formatted output to an [io.Writer].
//     They handle presentation logic and colorization.
//     Examples: [DisplayResult], [DisplayQuietResult], [DisplayProgress].
//
//   - Pure formatting helpers (duration, numbers, ETA) live in the format
//     package and should be imported from there directly.
//
//   - Write* functions write data to files on the filesystem.
//     They handle file creation, directory setup, and error handling.
//     Examples: [WriteResultToFile].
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

	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/metrics"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/progress"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// === UI rendering ===

// DisplayProgress manages the asynchronous display of a spinner and progress bar.
// It is designed to run in a dedicated goroutine and orchestrates the UI updates
// for the duration of the calculations.
//
// The function's responsibilities include:
//   - Receiving progress updates from a channel.
//   - Aggregating these updates to calculate the average progress.
//   - Calculating and displaying the estimated time remaining (ETA).
//   - Periodically refreshing the spinner and progress bar.
//   - Gracefully shutting down when the progress channel is closed.
//
// Parameters:
//   - wg: A WaitGroup to signal when the display routine is complete.
//   - progressChan: The channel receiving progress updates.
//   - numCalculators: The number of calculators contributing to the progress.
//   - out: The io.Writer to which the progress bar is rendered.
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
				// Free the line before writing the final result on it.
				line.Clear()

				// Display actual final progress (not hardcoded 100%).
				// Progress may be less than 100% if calculation was canceled or timed out.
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

// displayResultHeader prints the binary size of the result.
//
// Parameters:
//   - out: The io.Writer for the output.
//   - bitLen: The number of bits in the result.
func displayResultHeader(out io.Writer, bitLen int) error {
	_, err := fmt.Fprintf(out, "Result binary size: %s%s%s bits.\n",
		ui.ColorCyan(), format.FormatNumberString(fmt.Sprintf("%d", bitLen)), ui.ColorReset())
	return err
}

// displayDetailedAnalysis prints detailed execution metrics including
// calculation time, number of digits, and scientific notation for large numbers.
//
// Taking pre-resolved (numDigits, sci) decouples --details from full base-10
// string conversion: callers without -c/-v resolve both figures in O(1) via
// orchestration.DecimalMetadata, avoiding multi-second formatting passes just
// to print two metadata lines (PERF-12, ANOM-06).
//
// Parameters:
//   - out: The io.Writer for the output.
//   - numDigits: Exact decimal digit count of the result.
//   - sci: 7-significant-digit scientific notation (printed when numDigits > 6).
//   - duration: The time taken for the calculation.
func displayDetailedAnalysis(out io.Writer, numDigits int, sci string, duration time.Duration) error {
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

	if _, err := fmt.Fprintf(out, "Number of digits      : %s%s%s\n",
		ui.ColorCyan(), format.FormatNumberString(strconv.Itoa(numDigits)), ui.ColorReset()); err != nil {
		return err
	}

	if numDigits > 6 {
		if _, err := fmt.Fprintf(out, "Scientific notation    : %s%s%s\n", ui.ColorCyan(), sci, ui.ColorReset()); err != nil {
			return err
		}
	}
	return nil
}

// scientificNotation renders a non-empty decimal digit string (no sign, no
// leading zeros) as d.dddddde+XX, i.e. exactly what fmt's %.6e prints for the
// same integer: seven significant digits, rounded half-to-even on an exact tie.
//
// All mantissa rounding and formatting stays in stack-allocated [7]byte and
// [32]byte buffers without copying digits to []byte or invoking strings.Repeat
// / strings.TrimRight, eliminating multi-megabyte heap copies on million-digit
// strings (PERF-12, ANOM-06).
func scientificNotation(digits string) string {
	var buf [32]byte
	return string(formatScientificBytes(&buf, digits))
}

// formatScientificBytes formats digits as d.dddddde+XX into the caller's stack
// buffer with zero heap allocations, preserving IEEE half-to-even rounding
// parity with fmt's %.6e (PERF-12, ANOM-06).
func formatScientificBytes(dst *[32]byte, digits string) []byte {
	const sig = 7
	if digits == "" {
		return append(dst[:0], "0.000000e+00"...)
	}

	exp := len(digits) - 1
	var mant [sig]byte
	if len(digits) < sig {
		copy(mant[:], digits)
		for i := len(digits); i < sig; i++ {
			mant[i] = '0'
		}
	} else {
		copy(mant[:], digits[:sig])
		if shouldRoundUpHalfEven(mant[sig-1], digits[sig:]) {
			carried := true
			for i := sig - 1; i >= 0; i-- {
				if mant[i] < '9' {
					mant[i]++
					carried = false
					break
				}
				mant[i] = '0'
			}
			if carried {
				mant[0] = '1' // 9999999 rounds to 1000000 one decade up
				exp++
			}
		}
	}

	dst[0] = mant[0]
	dst[1] = '.'
	copy(dst[2:8], mant[1:7])
	dst[8] = 'e'
	dst[9] = '+'
	pos := 10
	if exp < 10 {
		dst[pos] = '0'
		pos++
	}
	return strconv.AppendInt(dst[:pos], int64(exp), 10)
}

// shouldRoundUpHalfEven reports whether rounding after lastDigit rounds up
// under IEEE half-to-even given the remaining decimal tail rest, scanning the
// string in place without allocating a slice or trimmed copy (PERF-12, ANOM-06).
func shouldRoundUpHalfEven(lastDigit byte, rest string) bool {
	if rest == "" || rest[0] < '5' {
		return false
	}
	if rest[0] > '5' {
		return true
	}
	for i := 1; i < len(rest); i++ {
		if rest[i] != '0' {
			return true
		}
	}
	return (lastDigit-'0')%2 == 1
}

// resolveDetailMetadata returns the exact decimal digit count and scientific
// notation for displayDetailedAnalysis. When resultStr was already materialized
// for -c/-v, both figures are derived directly from it; otherwise it queries
// orchestration.DecimalMetadata in O(1) and falls back to
// orchestration.FormatDecimal only if the 128-bit interval straddles a decade
// or half-even tie (PERF-12, ANOM-06).
func resolveDetailMetadata(result *big.Int, resultStr string) (numDigits int, sci, formatted string) {
	if resultStr != "" {
		numDigits = len(resultStr)
		if numDigits > 6 {
			sci = scientificNotation(resultStr)
		}
		return numDigits, sci, resultStr
	}
	if nDigits, s, ok := orchestration.DecimalMetadata(result); ok {
		return nDigits, s, ""
	}
	formatted = orchestration.FormatDecimal(result)
	numDigits = len(formatted)
	if numDigits > 6 {
		sci = scientificNotation(formatted)
	}
	return numDigits, sci, formatted
}

// displayCalculatedValue prints the Fibonacci value, truncating if necessary.
//
// resultStr is the caller's single decimal rendering (audit L-11).
//
// Parameters:
//   - out: The io.Writer for the output.
//   - resultStr: result rendered in base 10, converted once by the caller.
//   - n: The index of the Fibonacci number calculated.
//   - verbose: If true, prints the full number regardless of size.
func displayCalculatedValue(out io.Writer, resultStr string, n uint64, verbose bool) error {
	numDigits := len(resultStr)

	if _, err := fmt.Fprintf(out, "\n%s--- Calculated value ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}

	if verbose {
		return writeVerboseCalculatedValue(out, resultStr, n)
	}

	if numDigits > TruncationLimit {
		return displayTruncatedValue(out, resultStr[:DisplayEdges], resultStr[numDigits-DisplayEdges:], n)
	}

	_, err := fmt.Fprintf(out, "F(%s%d%s) = %s%s%s\n",
		ui.ColorMagenta(), n, ui.ColorReset(),
		ui.ColorGreen(), format.FormatNumberString(resultStr), ui.ColorReset())
	return err
}

// writeVerboseCalculatedValue streams the comma-grouped full decimal value
// through a buffered writer, stopping on the first write or flush error.
func writeVerboseCalculatedValue(out io.Writer, resultStr string, n uint64) error {
	bw := bufio.NewWriterSize(out, fileWriteBufferSize)
	if _, err := fmt.Fprintf(bw, "F(%s%d%s) =\n%s",
		ui.ColorMagenta(), n, ui.ColorReset(), ui.ColorGreen()); err != nil {
		return err
	}
	if err := format.WriteNumberString(bw, resultStr); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(bw, "%s\n", ui.ColorReset()); err != nil {
		return err
	}
	return bw.Flush()
}

// displayTruncatedValue prints the truncated edge preview for values exceeding
// TruncationLimit digits.
func displayTruncatedValue(out io.Writer, prefix, suffix string, n uint64) error {
	if _, err := fmt.Fprintf(out, "F(%s%d%s) (truncated) = %s%s...%s%s\n",
		ui.ColorMagenta(), n, ui.ColorReset(),
		ui.ColorGreen(), prefix, suffix, ui.ColorReset()); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "(Tip: use the %s-v%s or %s--verbose%s option to display the full value)\n",
		ui.ColorYellow(), ui.ColorReset(), ui.ColorYellow(), ui.ColorReset())
	return err
}

// DisplayResult formats and prints the final calculation result.
// It provides different levels of detail based on the verbose and details flags,
// including metadata like binary size, number of digits, and scientific
// notation. For very large numbers, it truncates the output unless verbose is
// true.
//
// Parameters:
//   - result: The calculation result.
//   - n: The index of the Fibonacci number calculated.
//   - duration: The time taken for the calculation.
//   - verbose: If true, prints the full number regardless of size.
//   - details: If true, prints detailed execution metrics.
//   - showValue: If true, displays the calculated value section (disabled by default).
//   - out: The io.Writer for the output.
func DisplayResult(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, out io.Writer) {
	_ = DisplayResultWithFormatted(result, n, duration, verbose, details, showValue, out)
}

// DisplayResultWithFormatted behaves like DisplayResult and additionally
// returns the full base-10 string of result whenever one was produced during
// presentation (for showValue == true or on an ambiguous DecimalMetadata
// fallback), or "" when no full conversion was needed (e.g. -d alone).
// Returning the already-formatted string lets callers exporting to --output
// reuse it instead of running a second full conversion (PERF-12, ANOM-06).
const truncatedPreviewMinBits = 400

func DisplayResultWithFormatted(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, out io.Writer) string {
	resultStr, _ := WriteDisplayResult(result, n, duration, verbose, details, showValue, out)
	return resultStr
}

// WriteDisplayResult behaves like DisplayResultWithFormatted and additionally
// returns the first write or flush error encountered on out so callers with an
// error channel (such as app.Application) can surface broken-pipe or full-disk
// failures instead of exiting 0 silently.
func WriteDisplayResult(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, out io.Writer) (string, error) {
	if result == nil {
		return "", nil
	}
	if err := displayResultHeader(out, result.BitLen()); err != nil {
		return "", fmt.Errorf("failed to write result header: %w", err)
	}

	// Materialize the full decimal string up front only when needed. For
	// truncated -c display on huge results (>400 bits, strictly >100 digits),
	// compute the 25-digit edges directly via TruncatedDecimalPreview without
	// full base-10 conversion; fall back to FormatDecimal on ambiguity.
	var resultStr string
	var previewPrefix, previewSuffix string
	hasPreview := false
	if showValue {
		if !verbose && result.BitLen() > truncatedPreviewMinBits {
			previewPrefix, previewSuffix, hasPreview = orchestration.TruncatedDecimalPreview(result, DisplayEdges)
		}
		if !hasPreview {
			resultStr = orchestration.FormatDecimal(result)
		}
	}

	if details {
		var err error
		resultStr, err = writeDisplayDetails(out, result, resultStr, n, duration)
		if err != nil {
			return resultStr, err
		}
	}

	if showValue {
		if err := writeDisplayValue(out, resultStr, previewPrefix, previewSuffix, hasPreview, n, verbose); err != nil {
			return resultStr, err
		}
	}

	return resultStr, nil
}

func writeDisplayDetails(out io.Writer, result *big.Int, resultStr string, n uint64, duration time.Duration) (string, error) {
	numDigits, sci, formatted := resolveDetailMetadata(result, resultStr)
	if err := displayDetailedAnalysis(out, numDigits, sci, duration); err != nil {
		return formatted, fmt.Errorf("failed to write result analysis: %w", err)
	}
	if duration > 0 {
		if err := displayIndicators(out, metrics.Compute(result, n, duration)); err != nil {
			return formatted, fmt.Errorf("failed to write result indicators: %w", err)
		}
	}
	return formatted, nil
}

func writeDisplayValue(out io.Writer, resultStr, previewPrefix, previewSuffix string, hasPreview bool, n uint64, verbose bool) error {
	if hasPreview && resultStr == "" {
		if _, err := fmt.Fprintf(out, "\n%s--- Calculated value ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
			return fmt.Errorf("failed to write calculated value header: %w", err)
		}
		if err := displayTruncatedValue(out, previewPrefix, previewSuffix, n); err != nil {
			return fmt.Errorf("failed to write truncated value: %w", err)
		}
		return nil
	}
	if err := displayCalculatedValue(out, resultStr, n, verbose); err != nil {
		return fmt.Errorf("failed to write calculated value: %w", err)
	}
	return nil
}

// displayIndicators prints post-calculation indicators of interest.
// These are computed after the calculation completes, so they have zero
// impact on the measured execution time.
func displayIndicators(out io.Writer, ind *metrics.Indicators) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Indicators of interest ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}

	// Performance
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

	// Mathematical
	if _, err := fmt.Fprintf(out, "Golden ratio deviation  : %s%.4f%%%s\n",
		ui.ColorMagenta(), ind.GoldenRatioDeviation, ui.ColorReset()); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Digital root            : %s%d%s\n",
		ui.ColorMagenta(), ind.DigitalRoot, ui.ColorReset()); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Last 20 digits          : %s%s%s\n",
		ui.ColorMagenta(), ind.LastDigits, ui.ColorReset()); err != nil {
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

// === Persistence fichier ===

// fileWriteBufferSize is the bufio.Writer buffer size (256 KiB) used when
// persisting Fibonacci results to disk. Replacing Go's default 4 KiB buffer
// cuts write(2) syscalls by 64x for multi-million-digit exports (PERF-12, ANOM-06).
const fileWriteBufferSize = 256 << 10

// OutputConfig holds configuration for result output.
type OutputConfig struct {
	// OutputFile is the path to save the result (empty for no file output).
	OutputFile string
	// Quiet mode suppresses verbose output.
	Quiet bool
	// Verbose shows the full result value.
	Verbose bool
	// ShowValue enables the calculated value display when true (disabled by default).
	ShowValue bool
}

// WriteResultToFile writes a calculation result to a file.
//
// Parameters:
//   - result: The calculated Fibonacci number.
//   - n: The index of the Fibonacci number.
//   - duration: The calculation duration.
//   - algo: The algorithm name used.
//   - config: Output configuration.
//
// Returns:
//   - error: An error if the file cannot be written.
func WriteResultToFile(result *big.Int, n uint64, duration time.Duration, algo string, config OutputConfig) error {
	return WriteFormattedResultToFile(result, "", n, duration, algo, config)
}

// WriteFormattedResultToFile writes a calculation result to config.OutputFile,
// reusing resultStr when the caller already formatted result in base 10 (e.g.
// during -c, -v, or -q presentation) so combined flags like -d -c -o or -q -o
// format the integer only once. When resultStr is empty, it converts result via
// orchestration.FormatDecimal (PERF-12, ANOM-06).
func WriteFormattedResultToFile(result *big.Int, resultStr string, n uint64, duration time.Duration, algo string, config OutputConfig) error {
	return writeOutputFile(config.OutputFile, func(w io.Writer) error {
		return writeFormattedResult(w, result, resultStr, n, duration, algo)
	})
}

// WriteLastDigitsToFile writes a --last-digits result to config.OutputFile, in
// the layout of WriteResultToFile: a commented header, a blank line, then the
// value. It is a no-op when no output file is configured.
//
// Before it existed (audit 2026-11-07) the last-digits mode never wrote a file:
// `--last-digits 5 -o f.txt` exited 0 and f.txt was never created.
func WriteLastDigitsToFile(digits string, n uint64, duration time.Duration, config OutputConfig) error {
	return writeOutputFile(config.OutputFile, func(w io.Writer) error {
		return writeLastDigits(w, digits, n, duration)
	})
}

// writeOutputFile atomically writes path (creating its parent directory if
// needed) via a same-directory temp file and rename so a failed write or full
// disk never leaves a truncated target file behind.
func writeOutputFile(path string, write func(io.Writer) error) (err error) {
	if path == "" {
		return nil
	}

	// Ensure directory exists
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

// writeLastDigits writes the last len(digits) digits of F(n) to w using a
// 256 KiB bufio.Writer to minimize syscalls on large --last-digits outputs
// (PERF-12, ANOM-06).
func writeLastDigits(w io.Writer, digits string, n uint64, duration time.Duration) error {
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)

	fmt.Fprintf(bw, "# Fibonacci Calculation Result\n")
	fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(bw, "# Algorithm: Modular Fast Doubling (--last-digits)\n")
	fmt.Fprintf(bw, "# Duration: %s\n", duration)
	fmt.Fprintf(bw, "# N: %d\n", n)
	fmt.Fprintf(bw, "# Digits: %d (the last %d of F(%d))\n", len(digits), len(digits), n)
	fmt.Fprintf(bw, "\n")

	fmt.Fprintf(bw, "F(%d) mod 10^%d =\n", n, len(digits))
	if _, err := bw.WriteString(digits); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	if err := bw.WriteByte('\n'); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
}

// writeResult writes the formatted result to w by delegating to
// writeFormattedResult with an empty pre-formatted string.
func writeResult(w io.Writer, result *big.Int, n uint64, duration time.Duration, algo string) error {
	return writeFormattedResult(w, result, "", n, duration, algo)
}

// writeFormattedResult writes the result header and base-10 body to w using a
// 256 KiB bufio.Writer. When resultStr is empty, result is converted once via
// orchestration.FormatDecimal (backed by bigfft.FormatDecimalFast); writing
// resultStr with WriteString avoids a full-size temporary buffer copy inside
// fmt.Fprintf (PERF-12, ANOM-06).
func writeFormattedResult(w io.Writer, result *big.Int, resultStr string, n uint64, duration time.Duration, algo string) error {
	if result == nil {
		return errors.New("cannot write nil calculation result")
	}
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)

	// Reuse the caller's base-10 string when already computed during
	// presentation; otherwise convert once with the fast formatter (audit L-11, PERF-12, ANOM-06).
	if resultStr == "" {
		resultStr = orchestration.FormatDecimal(result)
	}

	// Write header
	fmt.Fprintf(bw, "# Fibonacci Calculation Result\n")
	fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(bw, "# Algorithm: %s\n", algo)
	fmt.Fprintf(bw, "# Duration: %s\n", duration)
	fmt.Fprintf(bw, "# N: %d\n", n)
	fmt.Fprintf(bw, "# Bits: %d\n", result.BitLen())
	fmt.Fprintf(bw, "# Digits: %d\n", len(resultStr))
	fmt.Fprintf(bw, "\n")

	// Write result directly so large strings bypass fmt's internal formatting buffer.
	fmt.Fprintf(bw, "F(%d) =\n", n)
	if _, err := bw.WriteString(resultStr); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	if err := bw.WriteByte('\n'); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
}

// === Special modes ===

// DisplayQuietResult outputs a result in quiet mode: the bare decimal value on
// one line, suitable for scripting. It formats via orchestration.FormatDecimal
// so multi-million-digit quiet runs use the parallel FFT converter instead of
// sequential big.Int.String (PERF-12, ANOM-06).
func DisplayQuietResult(out io.Writer, result *big.Int) {
	_ = DisplayQuietResultWithFormatted(out, result)
}

// DisplayQuietResultWithFormatted writes result in quiet mode via
// orchestration.FormatDecimal and returns the formatted decimal string so
// callers combining --quiet with --output avoid converting twice (PERF-12, ANOM-06).
func DisplayQuietResultWithFormatted(out io.Writer, result *big.Int) string {
	resultStr, _ := WriteQuietResult(out, result)
	return resultStr
}

// WriteQuietResult writes result in quiet mode via orchestration.FormatDecimal
// and returns both the formatted decimal string (for reuse by --output) and
// any write error on out.
func WriteQuietResult(out io.Writer, result *big.Int) (string, error) {
	if result == nil {
		return "", nil
	}
	resultStr := orchestration.FormatDecimal(result)
	if _, err := io.WriteString(out, resultStr); err != nil {
		return resultStr, fmt.Errorf("failed to write quiet result: %w", err)
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		return resultStr, fmt.Errorf("failed to write quiet result newline: %w", err)
	}
	return resultStr, nil
}
