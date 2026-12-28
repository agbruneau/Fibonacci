// Display, progress reporting, and persistence functions for the CLI.
//
// # Naming Conventions
//
// Functions in this file follow consistent naming patterns based on their behavior:
//
//   - Display* functions write formatted output to an [io.Writer].
//     They handle presentation logic and colorization.
//     Examples: [WriteDisplayResult], [DisplayProgress].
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

	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/format"
	"github.com/agbruneau/Fib/CPU/internal/metrics"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/progress"
	"github.com/agbruneau/Fib/CPU/internal/ui"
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

func displayScientificValueWithLabel(out io.Writer, label, sci string, bitLen int, n uint64) error {
	if _, err := fmt.Fprintf(out, "\n%s--- Calculated value ---%s\n", ui.ColorBold(), ui.ColorReset()); err != nil {
		return err
	}
	if bitLen == 0 {
		_, err := fmt.Fprintf(out, "%s(%s%d%s) = %s0%s\n",
			label, ui.ColorMagenta(), n, ui.ColorReset(), ui.ColorGreen(), ui.ColorReset())
		return err
	}
	_, err := fmt.Fprintf(out, "%s(%s%d%s) ≈ %s%s%s (%s%s%s bits)\n",
		label, ui.ColorMagenta(), n, ui.ColorReset(),
		ui.ColorGreen(), sci, ui.ColorReset(),
		ui.ColorCyan(), format.FormatNumberString(strconv.Itoa(bitLen)), ui.ColorReset())
	return err
}

// WriteDisplayResult renders the final calculation result with configurable
// scientific precision and returns the first write error encountered on out.
func WriteDisplayResult(result *big.Int, n uint64, duration time.Duration, verbose, details, showValue bool, precision int, out io.Writer) error {
	return WriteDisplaySequenceResult(result, nil, config.SequenceFib, n, duration, verbose, details, showValue, precision, out)
}

// WriteDisplaySequenceResult renders a fib, lucas, or pair calculation result.
func WriteDisplaySequenceResult(fibResult, lucasResult *big.Int, sequence string, n uint64, duration time.Duration, verbose, details, showValue bool, precision int, out io.Writer) error {
	primary, label := selectPrimaryDisplayValue(fibResult, lucasResult, sequence)
	if primary == nil {
		return nil
	}
	bitLen := primary.BitLen()
	if err := displayResultHeader(out, bitLen); err != nil {
		return fmt.Errorf("failed to write result header: %w", err)
	}

	var numDigits int64
	var sci string
	if details || showValue || verbose {
		numDigits, sci = orchestration.FormatScientific(primary, precision)
	}
	if details {
		if err := displayDetailedWithIndicators(out, primary, n, numDigits, sci, duration); err != nil {
			return err
		}
	}
	if showValue || verbose {
		if err := displayScientificValueWithLabel(out, label, sci, bitLen, n); err != nil {
			return fmt.Errorf("failed to write calculated value: %w", err)
		}
		if sequence == config.SequencePair && lucasResult != nil {
			return displayPairLucasLine(out, lucasResult, n, precision)
		}
	}
	return nil
}

func selectPrimaryDisplayValue(fibResult, lucasResult *big.Int, sequence string) (primary *big.Int, label string) {
	if sequence == config.SequenceLucas {
		if lucasResult != nil {
			return lucasResult, "L"
		}
		return fibResult, "L"
	}
	return fibResult, "F"
}

func displayDetailedWithIndicators(out io.Writer, primary *big.Int, n uint64, numDigits int64, sci string, duration time.Duration) error {
	if err := displayDetailedAnalysis(out, numDigits, sci, duration); err != nil {
		return fmt.Errorf("failed to write result analysis: %w", err)
	}
	if duration > 0 {
		if err := displayIndicators(out, metrics.Compute(primary, n, duration)); err != nil {
			return fmt.Errorf("failed to write result indicators: %w", err)
		}
	}
	return nil
}

func displayPairLucasLine(out io.Writer, lucasResult *big.Int, n uint64, precision int) error {
	_, lSci := orchestration.FormatScientific(lucasResult, precision)
	if _, err := fmt.Fprintf(out, "L(%s%d%s) ≈ %s%s%s (%s%s%s bits)\n",
		ui.ColorMagenta(), n, ui.ColorReset(),
		ui.ColorGreen(), lSci, ui.ColorReset(),
		ui.ColorCyan(), format.FormatNumberString(strconv.Itoa(lucasResult.BitLen())), ui.ColorReset()); err != nil {
		return fmt.Errorf("failed to write Lucas value: %w", err)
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
	Sequence       string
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
	return WriteFormattedSequenceOutput(out, result, nil, n, config.SequenceFib, formatMode, precision)
}

// WriteFormattedSequenceOutput writes a fib, lucas, or pair calculation result
// according to formatMode ("bin", "sci", or "none"):
//   - fib   + bin: FIBC v1 frame
//   - lucas + bin: LUCC v1 frame
//   - pair  + bin: sequential FIBC v1 frame followed immediately by LUCC v1 frame
//   - sci: one canonical O(1) scientific line (two lines for pair: F(N) then L(N)).
func WriteFormattedSequenceOutput(out io.Writer, fibVal, lucasVal *big.Int, n uint64, sequence, formatMode string, precision int) error {
	switch sequence {
	case config.SequenceLucas:
		val := lucasVal
		if val == nil {
			val = fibVal
		}
		return writeFormattedSingle(out, val, n, true, formatMode, precision)
	case config.SequencePair:
		return writeFormattedPair(out, fibVal, lucasVal, n, formatMode, precision)
	default:
		return writeFormattedSingle(out, fibVal, n, false, formatMode, precision)
	}
}

func writeFormattedSingle(out io.Writer, val *big.Int, n uint64, isLucas bool, formatMode string, precision int) error {
	if val == nil {
		return nil
	}
	switch formatMode {
	case config.FormatBin:
		if isLucas {
			if err := fibc.WriteLucasBigInt(out, n, val); err != nil {
				return fmt.Errorf("failed to write LUCC v1 output: %w", err)
			}
			return nil
		}
		if err := fibc.WriteBigInt(out, n, val); err != nil {
			return fmt.Errorf("failed to write FIBC v1 output: %w", err)
		}
		return nil
	case config.FormatSci:
		_, sci := orchestration.FormatScientific(val, precision)
		if _, err := io.WriteString(out, sci+"\n"); err != nil {
			return fmt.Errorf("failed to write scientific output: %w", err)
		}
		return nil
	default:
		return nil
	}
}

func writeFormattedPair(out io.Writer, fibVal, lucasVal *big.Int, n uint64, formatMode string, precision int) error {
	if fibVal == nil || lucasVal == nil {
		return nil
	}
	switch formatMode {
	case config.FormatBin:
		if err := fibc.WriteBigInt(out, n, fibVal); err != nil {
			return fmt.Errorf("failed to write FIBC v1 output: %w", err)
		}
		if err := fibc.WriteLucasBigInt(out, n, lucasVal); err != nil {
			return fmt.Errorf("failed to write LUCC v1 output: %w", err)
		}
		return nil
	case config.FormatSci:
		_, fSci := orchestration.FormatScientific(fibVal, precision)
		_, lSci := orchestration.FormatScientific(lucasVal, precision)
		if _, err := io.WriteString(out, fSci+"\n"+lSci+"\n"); err != nil {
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
	return WriteSequenceResultToFile(result, nil, n, duration, algo, cfg)
}

// WriteSequenceResultToFile atomically writes a fib, lucas, or pair result to cfg.OutputFile.
func WriteSequenceResultToFile(fibVal, lucasVal *big.Int, n uint64, duration time.Duration, algo string, cfg OutputConfig) error {
	if cfg.OutputFile == "" {
		return nil
	}
	seq := cfg.Sequence
	if seq == "" {
		seq = config.SequenceFib
	}
	if seq == config.SequenceLucas {
		if lucasVal == nil {
			lucasVal = fibVal
		}
		if lucasVal == nil {
			return errors.New("cannot write nil calculation result")
		}
	} else if fibVal == nil || (seq == config.SequencePair && lucasVal == nil) {
		return errors.New("cannot write nil calculation result")
	}
	return writeOutputFile(cfg.OutputFile, func(w io.Writer) error {
		switch cfg.Format {
		case config.FormatBin, config.FormatSci:
			return WriteFormattedSequenceOutput(w, fibVal, lucasVal, n, seq, cfg.Format, cfg.Precision)
		default:
			return writeSequenceMetadataReport(w, fibVal, lucasVal, seq, n, duration, algo, cfg.Precision)
		}
	})
}

func writeSequenceMetadataReport(w io.Writer, fibVal, lucasVal *big.Int, seq string, n uint64, duration time.Duration, algo string, precision int) error {
	if seq == config.SequenceFib {
		return writeMetadataReport(w, fibVal, n, duration, algo, precision)
	}
	bw := bufio.NewWriterSize(w, fileWriteBufferSize)
	fmt.Fprintf(bw, "# Lucas/Fibonacci Calculation Result\n")
	fmt.Fprintf(bw, "# Generated: %s\n", time.Now().Format(time.RFC3339))
	fmt.Fprintf(bw, "# Algorithm: %s\n", algo)
	fmt.Fprintf(bw, "# Sequence: %s\n", seq)
	fmt.Fprintf(bw, "# Duration: %s\n", duration)
	fmt.Fprintf(bw, "# N: %d\n", n)
	if seq == config.SequencePair && fibVal != nil {
		fDigits, fSci := orchestration.FormatScientific(fibVal, precision)
		fmt.Fprintf(bw, "# Fib Bits: %d\n", fibVal.BitLen())
		fmt.Fprintf(bw, "# Fib Digits: %d\n", fDigits)
		fmt.Fprintf(bw, "# Fib Scientific: %s\n", fSci)
	}
	lDigits, lSci := orchestration.FormatScientific(lucasVal, precision)
	fmt.Fprintf(bw, "# Lucas Bits: %d\n", lucasVal.BitLen())
	fmt.Fprintf(bw, "# Lucas Digits: %d\n", lDigits)
	fmt.Fprintf(bw, "# Lucas Scientific: %s\n", lSci)
	fmt.Fprintf(bw, "\n")
	if seq == config.SequencePair && fibVal != nil {
		_, fSci := orchestration.FormatScientific(fibVal, precision)
		if fibVal.Sign() == 0 {
			fmt.Fprintf(bw, "F(%d) = 0\n", n)
		} else {
			fmt.Fprintf(bw, "F(%d) ≈ %s\n", n, fSci)
		}
	}
	fmt.Fprintf(bw, "L(%d) ≈ %s\n", n, lSci)
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("failed to write result: %w", err)
	}
	return nil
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
