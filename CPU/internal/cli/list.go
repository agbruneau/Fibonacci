package cli

import (
	"bufio"
	"fmt"
	"io"
	"math/big"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/config"
	"github.com/agbruneau/Fib/CPU/internal/fibc"
	"github.com/agbruneau/Fib/CPU/internal/format"
	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/ui"
)

// StreamListOutput returns a zero-allocation streaming emit callback and a
// flush function targeting out according to formatMode:
//   - "none": nil emit (pure compute benchmark, zero per-term I/O overhead).
//   - "bin":  concatenated canonical FIBC v1 frames via fibc.StreamWriter.
//   - "sci":  canonical O(1) scientific notation, one line per term.
func StreamListOutput(out io.Writer, formatMode string, precision int) (emit func(n uint64, words []big.Word) error, flush func() error) {
	return StreamListOutputForSequence(out, formatMode, config.SequenceFib, precision)
}

// StreamListOutputForSequence returns a streaming emit callback for fib (FIBC v1)
// or lucas (LUCC v1) lists.
func StreamListOutputForSequence(out io.Writer, formatMode, sequence string, precision int) (emit func(n uint64, words []big.Word) error, flush func() error) {
	switch formatMode {
	case config.FormatBin:
		sw := fibc.NewStreamWriter(out)
		if sequence == config.SequenceLucas {
			return sw.WriteLucasWords, sw.Flush
		}
		return sw.WriteWords, sw.Flush
	case config.FormatSci:
		bw := bufio.NewWriterSize(out, fileWriteBufferSize)
		scratch := make([]byte, 0, 96)
		emitFn := func(_ uint64, words []big.Word) error {
			scratch, _ = orchestration.AppendScientificWords(scratch[:0], words, precision)
			scratch = append(scratch, '\n')
			_, err := bw.Write(scratch)
			return err
		}
		return emitFn, bw.Flush
	default:
		return nil, func() error { return nil }
	}
}

// StreamListPairOutput returns a streaming emit callback for pair lists
// (alternating FIBC v1 + LUCC v1 frames in bin mode, or two sci lines per term).
func StreamListPairOutput(out io.Writer, formatMode string, precision int) (emit func(n uint64, fibWords, lucasWords []big.Word) error, flush func() error) {
	switch formatMode {
	case config.FormatBin:
		sw := fibc.NewStreamWriter(out)
		emitFn := func(n uint64, fibWords, lucasWords []big.Word) error {
			if err := sw.WriteWords(n, fibWords); err != nil {
				return err
			}
			return sw.WriteLucasWords(n, lucasWords)
		}
		return emitFn, sw.Flush
	case config.FormatSci:
		bw := bufio.NewWriterSize(out, fileWriteBufferSize)
		scratch := make([]byte, 0, 192)
		emitFn := func(_ uint64, fibWords, lucasWords []big.Word) error {
			scratch, _ = orchestration.AppendScientificWords(scratch[:0], fibWords, precision)
			scratch = append(scratch, '\n')
			scratch, _ = orchestration.AppendScientificWords(scratch, lucasWords, precision)
			scratch = append(scratch, '\n')
			_, err := bw.Write(scratch)
			return err
		}
		return emitFn, bw.Flush
	default:
		return nil, func() error { return nil }
	}
}

// WriteListToFile atomically streams a Fibonacci list into path using the
// configured format ("bin" or "sci"; defaults to "bin" when formatMode == "none"
// so -o always produces a canonical binary FIBC stream if format is omitted).
func WriteListToFile(path, formatMode string, precision int, run func(emit func(uint64, []big.Word) error) error) error {
	return WriteListToFileForSequence(path, formatMode, config.SequenceFib, precision, run)
}

// WriteListToFileForSequence atomically streams a fib or lucas list to path.
func WriteListToFileForSequence(path, formatMode, sequence string, precision int, run func(emit func(uint64, []big.Word) error) error) error {
	effective := formatMode
	if effective == "" || effective == config.FormatNone {
		effective = config.FormatBin
	}
	return writeOutputFile(path, func(w io.Writer) error {
		emit, flush := StreamListOutputForSequence(w, effective, sequence, precision)
		if err := run(emit); err != nil {
			return err
		}
		return flush()
	})
}

// WriteListPairToFile atomically streams a pair list (FIBC+LUCC or sci) to path.
func WriteListPairToFile(path, formatMode string, precision int, run func(emit func(uint64, []big.Word, []big.Word) error) error) error {
	effective := formatMode
	if effective == "" || effective == config.FormatNone {
		effective = config.FormatBin
	}
	return writeOutputFile(path, func(w io.Writer) error {
		emit, flush := StreamListPairOutput(w, effective, precision)
		if err := run(emit); err != nil {
			return err
		}
		return flush()
	})
}

// DisplayListSummary prints a concise summary for a completed list computation.
func DisplayListSummary(out io.Writer, spec config.ListSpec, count uint64, duration time.Duration, formatMode string) {
	durStr := format.FormatExecutionDuration(duration)
	if duration == 0 {
		durStr = "< 1µs"
	}
	if spec.IsRange {
		fmt.Fprintf(out, "Computed %s%d%s Fibonacci terms (%s%d..%d%s, format=%s) in %s%s%s.\n",
			ui.ColorCyan(), count, ui.ColorReset(),
			ui.ColorMagenta(), spec.Start, spec.End, ui.ColorReset(),
			formatMode,
			ui.ColorGreen(), durStr, ui.ColorReset())
		return
	}
	fmt.Fprintf(out, "Computed %s%d%s Fibonacci terms (arbitrary list, format=%s) in %s%s%s.\n",
		ui.ColorCyan(), count, ui.ColorReset(),
		formatMode,
		ui.ColorGreen(), durStr, ui.ColorReset())
}
