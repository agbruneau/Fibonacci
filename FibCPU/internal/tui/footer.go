package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// FooterModel renders the bottom status bar.
type FooterModel struct {
	paused bool
	done   bool
	hasErr bool
	width  int
}

// NewFooterModel creates a new footer.
func NewFooterModel() FooterModel {
	return FooterModel{}
}

// SetWidth updates the available width.
func (f *FooterModel) SetWidth(w int) {
	f.width = w
}

// SetPaused sets the paused state.
func (f *FooterModel) SetPaused(p bool) {
	f.paused = p
}

// SetDone sets the done state.
func (f *FooterModel) SetDone(d bool) {
	f.done = d
}

// SetError sets the error state.
func (f *FooterModel) SetError(e bool) {
	f.hasErr = e
}

// View renders the footer.
func (f FooterModel) View() string {
	st := currentStyles()
	shortcuts := fmt.Sprintf(
		"%s: %s   %s: %s   %s: %s",
		st.footerKey.Render("q"), st.footerDesc.Render("Quit"),
		st.footerKey.Render("r"), st.footerDesc.Render("Restart"),
		st.footerKey.Render("space"), st.footerDesc.Render("Pause/Resume"),
	)

	var status string
	switch {
	case f.hasErr:
		status = st.statusError.Render("[!] Status: Error")
	case f.done:
		status = st.statusDone.Render("[OK] Status: Done")
	case f.paused:
		status = st.statusPaused.Render("[||] Status: Paused")
	default:
		status = st.statusRunning.Render("[>] Status: Running")
	}

	innerWidth := max(f.width-2, 0)

	shortcutsWidth := lipgloss.Width(shortcuts)
	statusWidth := lipgloss.Width(status)
	gap := max(innerWidth-shortcutsWidth-statusWidth, 2)

	row := shortcuts + strings.Repeat(" ", gap) + status

	return st.header.Width(max(f.width, 0)).Render(row)
}
