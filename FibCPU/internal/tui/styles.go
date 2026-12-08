package tui

import (
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/ui"
)

// tuiStyles holds an immutable snapshot of all lipgloss styles used by the TUI
// dashboard. Swapping the snapshot atomically via activeStyles prevents data
// races between initTUIStyles and concurrent renderers under -race.
type tuiStyles struct {
	panel         lipgloss.Style
	header        lipgloss.Style
	title         lipgloss.Style
	version       lipgloss.Style
	elapsed       lipgloss.Style
	logTime       lipgloss.Style
	logAlgo       lipgloss.Style
	logProgress   lipgloss.Style
	logSuccess    lipgloss.Style
	logError      lipgloss.Style
	metricLabel   lipgloss.Style
	metricValue   lipgloss.Style
	chartBar      lipgloss.Style
	chartEmpty    lipgloss.Style
	footerKey     lipgloss.Style
	footerDesc    lipgloss.Style
	statusRunning lipgloss.Style
	statusPaused  lipgloss.Style
	statusDone    lipgloss.Style
	statusError   lipgloss.Style
	cpuSparkline  lipgloss.Style
	memSparkline  lipgloss.Style
}

var activeStyles atomic.Pointer[tuiStyles]

func currentStyles() *tuiStyles {
	return activeStyles.Load()
}

// init builds the TUI styles once at package load so that tests and callers
// that exercise rendering helpers without going through Run() observe a
// consistent, non-zero set of styles. Run() invokes initTUIStyles again after
// app.Run has resolved the final theme via ui.InitTheme — this second call is
// required because the active theme may have changed (NO_COLOR, --machine,
// --tui-theme) between package load and Run().
func init() {
	initTUIStyles("")
}

// initTUIStyles rebuilds all TUI styles from the current ui theme and the named
// palette ("" or "dark" for the default, "high-contrast" for the accessible
// one) and publishes the snapshot atomically. Idempotent and safe for concurrent
// readers.
func initTUIStyles(themeName string) {
	t := ui.TUIThemeFor(themeName)
	s := &tuiStyles{
		panel: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(t.Border).
			Background(t.Bg).
			Foreground(t.Text),
		header: lipgloss.NewStyle().
			Bold(true).
			Foreground(t.Accent).
			Background(t.Bg).
			Padding(0, 1),
		title: lipgloss.NewStyle().
			Bold(true).
			Foreground(t.Accent),
		version: lipgloss.NewStyle().
			Foreground(t.Dim),
		elapsed: lipgloss.NewStyle().
			Foreground(t.Accent),
		logTime: lipgloss.NewStyle().
			Foreground(t.Dim),
		logAlgo: lipgloss.NewStyle().
			Foreground(t.Info),
		logProgress: lipgloss.NewStyle().
			Foreground(t.Accent),
		logSuccess: lipgloss.NewStyle().
			Foreground(t.Success),
		logError: lipgloss.NewStyle().
			Foreground(t.Error),
		metricLabel: lipgloss.NewStyle().
			Foreground(t.Dim),
		metricValue: lipgloss.NewStyle().
			Foreground(t.Accent).
			Bold(true),
		chartBar: lipgloss.NewStyle().
			Foreground(t.Accent),
		chartEmpty: lipgloss.NewStyle().
			Foreground(t.Dim),
		footerKey: lipgloss.NewStyle().
			Foreground(t.Accent).
			Bold(true),
		footerDesc: lipgloss.NewStyle().
			Foreground(t.Dim),
		statusRunning: lipgloss.NewStyle().
			Foreground(t.Success).
			Bold(true),
		statusPaused: lipgloss.NewStyle().
			Foreground(t.Warning).
			Bold(true),
		statusDone: lipgloss.NewStyle().
			Foreground(t.Accent).
			Bold(true),
		statusError: lipgloss.NewStyle().
			Foreground(t.Error).
			Bold(true),
		cpuSparkline: lipgloss.NewStyle().
			Foreground(t.Accent),
		memSparkline: lipgloss.NewStyle().
			Foreground(t.Warning),
	}
	activeStyles.Store(s)
}
