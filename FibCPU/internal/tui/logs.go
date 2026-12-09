package tui

import (
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
)

const maxLogEntries = 10000

// LogsModel manages the scrollable log panel.
//
// Storage layout (audit task R4.8): entries are pushed into a fixed-capacity
// Ring[string] (`buffer`). The `entries` field is a chronological snapshot
// (oldest first) refreshed in updateContent and exposed for the white-box
// tests that read len(entries) / entries[i] / strings.Join(entries, "\n").
// The ring caps the underlying allocation at maxLogEntries strings, where an
// append-then-trim slice would let `append` grow the backing array unboundedly
// between trims.
type LogsModel struct {
	viewport   viewport.Model
	buffer     *Ring[string]
	entries    []string
	autoScroll bool
	dirty      bool // entries changed since the last viewport flush
	width      int
	height     int
	algoNames  []string // algorithm names for mapping index -> name
	precision  int      // significant digits for O(1) scientific display
}

// NewLogsModel creates a new logs panel.
func NewLogsModel(algoNames []string) LogsModel {
	vp := viewport.New(40, 10)
	return LogsModel{
		viewport:   vp,
		buffer:     NewRing[string](maxLogEntries),
		autoScroll: true,
		algoNames:  algoNames,
	}
}

// Reset clears all log entries.
func (l *LogsModel) Reset() {
	l.buffer.Reset()
	l.entries = nil
	l.autoScroll = true
	l.dirty = true
	l.flushContent()
}

// SetSize updates the viewport dimensions.
func (l *LogsModel) SetSize(w, h int) {
	l.width = w
	l.height = h
	l.viewport.Width = max(w-2, 0)
	l.viewport.Height = max(h-2, 0)
	l.dirty = true
}

// SyncHeight aligns the persisted panel and viewport height with the actual
// rendered height (matching the right column in side-by-side mode) without
// forcing a content rebuild when the inner viewport height is unchanged.
func (l *LogsModel) SyncHeight(h int) {
	l.height = h
	innerH := max(h-2, 0)
	if l.viewport.Height == innerH {
		return
	}
	l.viewport.Height = innerH
	l.flushContent()
	if l.autoScroll {
		l.viewport.GotoBottom()
	}
}

func formatTUIThreshold(bits int) string {
	if bits == config.ThresholdDisabled {
		return "disabled"
	}
	return fmt.Sprintf("%d bits", bits)
}

// pushEntry appends entry to the ring buffer and maintains the chronological
// entries slice in amortized O(1) while below capacity (and 0 heap allocations
// via SliceInto once saturated).
func (l *LogsModel) pushEntry(entry string) {
	l.buffer.Push(entry)
	if len(l.entries) < l.buffer.Cap() {
		l.entries = append(l.entries, entry)
	} else {
		l.entries = l.buffer.SliceInto(l.entries[:0])
	}
	l.dirty = true
}

// AddExecutionConfig adds the execution configuration summary as initial log entries.
//
// This intentionally duplicates the "Execution Configuration" block rendered
// by cli.PrintExecutionConfig (internal/cli/calculate.go): the CLI writes
// plain lines to an io.Writer while the TUI pushes styled entries to a
// scrollback buffer, so a shared helper would need to abstract over both
// output models. Won't-fix (audit APP-17) unless one side changes again.
func (l *LogsModel) AddExecutionConfig(cfg config.AppConfig) {
	l.precision = cfg.EffectivePrecision()
	st := currentStyles()
	l.pushEntry(st.logAlgo.Render("--- Execution Configuration ---"))
	l.pushEntry(fmt.Sprintf("  Calculating %s with a timeout of %s.",
		st.logAlgo.Render(fmt.Sprintf("F(%d)", cfg.N)),
		st.metricValue.Render(cfg.Timeout.String())))
	l.pushEntry(fmt.Sprintf("  Environment: %s logical processors, Go %s.",
		st.metricValue.Render(fmt.Sprintf("%d", max(runtime.GOMAXPROCS(0), 1))),
		st.metricValue.Render(runtime.Version())))
	l.pushEntry(fmt.Sprintf("  Optimization thresholds: Parallelism=%s, FFT=%s.",
		st.metricValue.Render(formatTUIThreshold(cfg.Threshold)),
		st.metricValue.Render(formatTUIThreshold(cfg.FFTThreshold))))

	var modeDesc string
	if len(l.algoNames) > 1 {
		modeDesc = "Parallel comparison of all algorithms"
	} else if len(l.algoNames) == 1 {
		modeDesc = fmt.Sprintf("Single calculation with the %s algorithm", st.logSuccess.Render(l.algoNames[0]))
	}
	l.pushEntry(fmt.Sprintf("  Execution mode: %s.", modeDesc))
	l.pushEntry("")
}

// AddProgressEntry adds a progress log line.
func (l *LogsModel) AddProgressEntry(msg ProgressMsg) {
	st := currentStyles()
	ts := st.logTime.Render(time.Now().Format("15:04:05"))
	name := l.algoName(msg.CalculatorIndex)
	algoStr := st.logAlgo.Render(fmt.Sprintf("%-16s", name))

	var progressStr string
	if msg.Value >= 1.0 {
		progressStr = st.logSuccess.Render("100% OK")
	} else {
		progressStr = st.logProgress.Render(fmt.Sprintf("%5.1f%%", msg.Value*100))
	}

	entry := fmt.Sprintf("[%s] %s %s", ts, algoStr, progressStr)
	l.pushEntry(entry)
}

// AddResults adds comparison results to the log.
func (l *LogsModel) AddResults(results []orchestration.CalculationResult) {
	st := currentStyles()
	l.pushEntry("")
	l.pushEntry(st.logAlgo.Render("--- Comparison Summary ---"))

	// Find max rune-based name and duration widths for column alignment
	maxNameLen := 0
	maxDurLen := 0
	durations := make([]string, len(results))
	for i, res := range results {
		if n := utf8.RuneCountInString(res.Name); n > maxNameLen {
			maxNameLen = n
		}
		dur := format.FormatExecutionDuration(res.Duration)
		durations[i] = dur
		if n := utf8.RuneCountInString(dur); n > maxDurLen {
			maxDurLen = n
		}
	}

	for i, res := range results {
		var status string
		if res.Err != nil {
			status = st.logError.Render(fmt.Sprintf("FAIL (%v)", res.Err))
		} else {
			status = st.logSuccess.Render("OK")
		}
		namePad := strings.Repeat(" ", max(maxNameLen-utf8.RuneCountInString(res.Name), 0))
		durPad := strings.Repeat(" ", max(maxDurLen-utf8.RuneCountInString(durations[i]), 0))
		entry := fmt.Sprintf("  %s%s  %s%s  %s",
			st.logAlgo.Render(res.Name), namePad,
			durPad, st.metricValue.Render(durations[i]),
			status)
		l.pushEntry(entry)
	}
}

// AddFinalResult adds the final result to the log.
func (l *LogsModel) AddFinalResult(msg FinalResultMsg) {
	st := currentStyles()
	l.pushEntry("")
	l.pushEntry(st.logSuccess.Render("--- Final Result ---"))
	l.pushEntry(fmt.Sprintf("  Algorithm: %s", st.logAlgo.Render(msg.Result.Name)))
	l.pushEntry(fmt.Sprintf("  Duration:  %s", st.metricValue.Render(format.FormatExecutionDuration(msg.Result.Duration))))
	if msg.Result.Result != nil {
		bitLen := msg.Result.Result.BitLen()
		l.pushEntry(fmt.Sprintf("  Bits:       %s", st.metricValue.Render(format.FormatNumberString(fmt.Sprintf("%d", bitLen)))))
		prec := l.precision
		if prec == 0 {
			prec = orchestration.DefaultScientificPrecision
		}
		_, sci := orchestration.FormatScientific(msg.Result.Result, prec)
		l.pushEntry(fmt.Sprintf("  Scientific: %s", st.metricValue.Render(sci)))
	}
}

// AddError adds an error entry to the log.
func (l *LogsModel) AddError(msg ErrorMsg) {
	st := currentStyles()
	ts := st.logTime.Render(time.Now().Format("15:04:05"))
	entry := fmt.Sprintf("[%s] %s", ts, st.logError.Render(fmt.Sprintf("ERROR: %v", msg.Err)))
	l.pushEntry(entry)
}

// Update handles viewport keyboard events. It flushes any pending content
// first so the viewport's measured line count (and therefore AtBottom) is
// accurate before a scroll key is applied — the eager path got this for free
// because every push re-set the content synchronously.
func (l *LogsModel) Update(msg tea.Msg) {
	l.flushContent()

	var cmd tea.Cmd
	l.viewport, cmd = l.viewport.Update(msg)
	_ = cmd

	// If user scrolled up manually, disable auto-scroll
	if l.viewport.AtBottom() {
		l.autoScroll = true
	} else {
		l.autoScroll = false
	}
}

// View renders the logs panel.
func (l LogsModel) View() string {
	return l.renderToHeight(l.height)
}

// renderToHeight renders the logs panel to the specified total height.
//
// The receiver is a value copy (the bubbletea View contract). flushContent
// materializes the deferred join + SetContent on that copy, so the rendered
// frame always reflects the latest entries without the per-push O(N) cost.
// Mutating the copy is intentional: the persisted viewport scroll state is
// committed separately in Update (which also flushes), so View stays pure.
func (l LogsModel) renderToHeight(h int) string {
	innerH := max(h-2, 0)
	if l.viewport.Height != innerH {
		l.viewport.Height = innerH
		if l.autoScroll {
			l.viewport.GotoBottom()
		}
	}
	l.flushContent()
	return currentStyles().panel.
		Width(max(l.width-2, 0)).
		Height(innerH).
		Render(l.viewport.View())
}

// flushContent materializes the deferred viewport content. It is idempotent:
// when nothing has been pushed since the last flush (dirty == false) it is a
// no-op, so calling it on every render frame is cheap once Update commits the
// flush on the persisted model. autoScroll is honored here, preserving the
// observable scroll behavior (GotoBottom after each content change while pinned
// to bottom).
func (l *LogsModel) flushContent() {
	if !l.dirty {
		return
	}
	l.dirty = false
	content := strings.Join(l.entries, "\n")
	l.viewport.SetContent(content)
	if l.autoScroll {
		l.viewport.GotoBottom()
	}
}

func (l LogsModel) algoName(index int) string {
	if index < 0 {
		return "Unknown"
	}
	if index < len(l.algoNames) {
		return l.algoNames[index]
	}
	return fmt.Sprintf("Algo %d", index)
}
