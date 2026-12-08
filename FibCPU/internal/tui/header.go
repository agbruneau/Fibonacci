package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/format"
)

// HeaderModel renders the top bar: title, version, elapsed time.
type HeaderModel struct {
	startTime time.Time
	endTime   time.Time
	version   string
	width     int
}

// NewHeaderModel creates a new header.
func NewHeaderModel(version string) HeaderModel {
	return HeaderModel{
		startTime: time.Now(),
		version:   version,
	}
}

// SetDone freezes the elapsed timer at the current time. It is idempotent
// until Reset is called, so a later terminal notification cannot overwrite the
// timestamp recorded by the first completion or error.
func (h *HeaderModel) SetDone() {
	if !h.endTime.IsZero() {
		return
	}
	h.endTime = time.Now()
}

// Reset restarts the elapsed timer.
func (h *HeaderModel) Reset() {
	h.startTime = time.Now()
	h.endTime = time.Time{}
}

// SetWidth updates the available width.
func (h *HeaderModel) SetWidth(w int) {
	h.width = w
}

// View renders the header.
func (h HeaderModel) View() string {
	st := currentStyles()
	titleText := "FibCPU Monitor"
	if h.version != "" && h.version != "dev" {
		titleText += " " + h.version
	}
	title := st.title.Render(titleText)

	pipe := st.version.Render(" | ")

	var duration time.Duration
	if !h.endTime.IsZero() {
		duration = h.endTime.Sub(h.startTime)
	} else {
		duration = time.Since(h.startTime)
	}
	elapsed := st.elapsed.Render(fmt.Sprintf("Elapsed: %s", format.FormatExecutionDuration(duration)))

	leftPart := title + pipe + elapsed
	leftLen := lipgloss.Width(leftPart)

	innerWidth := max(h.width-2, 0)

	row := leftPart + strings.Repeat(" ", max(innerWidth-leftLen, 0))

	return st.header.Width(max(h.width, 0)).Render(row)
}
