package tui

import (
	"context"
	"errors"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/metrics"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
)

// handleProgress applies a progress update to the chart, metrics and logs.
// No-op when paused, so the UI freezes cleanly while the underlying
// calculation keeps running.
func (m *Model) handleProgress(msg ProgressMsg) {
	if msg.Generation != m.generation {
		return
	}
	if m.paused {
		return
	}
	m.logs.AddProgressEntry(msg)
	m.chart.AddDataPoint(msg.AverageProgress, msg.ETA)
	m.metrics.UpdateProgress(msg.AverageProgress)
	// Refresh live indicators from progress data
	hadIndicators := m.metrics.indicators != nil
	elapsed := time.Since(m.header.startTime)
	m.metrics.UpdateIndicators(metrics.ComputeLive(m.config.N, msg.AverageProgress, elapsed))
	if !hadIndicators {
		m.syncLogsViewportHeight()
	}
}

// handleFinalResult writes the final result (including O(1) scientific notation)
// to the logs and updates post-calculation O(1) indicators immediately without
// scanning result limbs.
func (m *Model) handleFinalResult(msg FinalResultMsg) {
	if msg.Generation != m.generation {
		return
	}
	m.logs.AddFinalResult(msg)
	m.logs.flushContent()
	if msg.Result.Result != nil {
		m.metrics.UpdateIndicators(metrics.Compute(msg.Result.Result, msg.N, msg.Result.Duration))
		m.syncLogsViewportHeight()
	}
}

// handleError records an error in the logs, cancels the active run context to
// release the timeout timer and watchContextCmd goroutine, and flips
// header/footer to the "done with error" terminal state.
func (m *Model) handleError(msg ErrorMsg) {
	if msg.Generation != m.generation {
		return
	}
	m.logs.AddError(msg)
	m.logs.flushContent()
	m.footer.SetError(true)
	m.done = true
	if m.cancel != nil {
		m.cancel()
	}
	m.header.SetDone()
	elapsed := msg.Duration
	if elapsed <= 0 {
		elapsed = m.header.endTime.Sub(m.header.startTime)
	}
	m.chart.SetFailed(elapsed)
	m.footer.SetDone(true)
}

// handleTick fires the periodic sampling commands when running. Obsolete ticks
// from a previous generation (after Reset) are dropped so only one tick chain
// stays active. When paused we still re-arm the tick so resuming picks up
// immediately, but skip the expensive sampling work.
func (m *Model) handleTick(msg TickMsg) tea.Cmd {
	if m.done || msg.Generation != m.generation {
		return nil
	}
	m.logs.flushContent()
	if m.paused {
		return tickCmd(m.generation)
	}
	return tea.Batch(
		sampleMemStatsCmd(m.generation),
		sampleSysStatsCmd(m.generation),
		tickCmd(m.generation),
	)
}

type resultMismatchError struct{}

func (resultMismatchError) Error() string { return orchestration.MismatchMessage }

// handleCalculationComplete transitions the model to the terminal "done"
// state for the matching generation. Stale messages from a previous
// generation (after Reset) are dropped. Cancels the run context immediately
// after setting m.done so the timeout timer and watchContextCmd goroutine do
// not leak while the dashboard remains open.
func (m *Model) handleCalculationComplete(msg CalculationCompleteMsg) {
	if msg.Generation != m.generation {
		return
	}
	m.done = true
	m.exitCode = msg.ExitCode
	if m.cancel != nil {
		m.cancel()
	}
	m.header.SetDone()
	elapsed := m.header.endTime.Sub(m.header.startTime)
	if msg.ExitCode != apperrors.ExitSuccess {
		if msg.ExitCode == apperrors.ExitErrorMismatch {
			m.logs.AddError(ErrorMsg{
				Err:        resultMismatchError{},
				Generation: msg.Generation,
			})
		}
		m.footer.SetError(true)
		if !m.chart.failed {
			m.chart.SetFailed(elapsed)
		}
	} else {
		m.chart.SetDone(elapsed)
	}
	m.footer.SetDone(true)
	m.logs.flushContent()
}

// handleContextCancelled marks the model done, maps the cancellation cause to
// the matching process exit code, and asks bubbletea to quit. Stale messages
// from a previous generation are ignored, and so is any cancellation that
// arrives once the run has already finished.
//
// The already-finished guard is audit H-01. watchContextCmd stays armed after
// the calculation completes, on a context whose --timeout keeps running, so
// without it two things went wrong: a dashboard left open past the timeout
// closed itself with exit 2, and pressing q after completion raced the
// cancellation this handler observes against the tea.Quit that handleKey
// returns -- when the former won, a successful run exited 130. Neither is a
// cancellation of anything: the work is done and its exit code is already
// recorded, so the message carries no state transition.
func (m *Model) handleContextCancelled(msg ContextCancelledMsg) tea.Cmd {
	if msg.Generation != m.generation {
		return nil
	}
	if m.done {
		return nil
	}
	m.done = true
	switch {
	case errors.Is(msg.Err, context.DeadlineExceeded):
		m.exitCode = apperrors.ExitErrorTimeout
	case errors.Is(msg.Err, context.Canceled):
		m.exitCode = apperrors.ExitErrorCanceled
	}
	m.header.SetDone()
	m.footer.SetDone(true)
	return tea.Quit
}

// handleKey dispatches a key event. Returns the (possibly mutated) model and
// any follow-up command. Keeping the receiver as Model (value) preserves the
// bubbletea Update contract while letting individual cases use pointer
// helpers via &m where they need to mutate state in place.
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keymap.Quit):
		if m.cancel != nil {
			m.cancel()
		}
		return m, tea.Quit

	case key.Matches(msg, m.keymap.Pause):
		m.paused = !m.paused
		m.footer.SetPaused(m.paused)
		return m, nil

	case key.Matches(msg, m.keymap.Reset):
		return m.handleReset()

	case key.Matches(msg, m.keymap.Up), key.Matches(msg, m.keymap.Down),
		key.Matches(msg, m.keymap.PageUp), key.Matches(msg, m.keymap.PageDown):
		m.syncLogsViewportHeight()
		m.logs.Update(msg)
		return m, nil
	}

	return m, nil
}

// handleReset cancels the current calculation, recreates a fresh context
// generation, resets all UI components and returns the bootstrap commands
// for the new run.
func (m Model) handleReset() (tea.Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
	}

	// Create a new context for the restarted calculation, with its own fresh
	// timeout budget (APP-05) rather than inheriting the original session's
	// absolute deadline via m.parentCtx.
	m.generation++
	ctx, cancel := context.WithTimeout(m.parentCtx, m.config.Timeout)
	m.ctx = ctx
	m.cancel = cancel

	// Reset all UI components.
	m.header.Reset()
	m.logs.Reset()
	m.chart.Reset()
	m.metrics = NewMetricsModel()
	m.metrics.SetSize(m.metricsWidth(), m.metricsHeight())
	m.syncLogsViewportHeight()
	m.footer.SetDone(false)
	m.footer.SetError(false)
	m.footer.SetPaused(false)
	m.done = false
	m.paused = false
	m.exitCode = apperrors.ExitSuccess

	// Restart calculation and watchers.
	return m, tea.Batch(
		tickCmd(m.generation),
		startCalculationCmd(m.ctx, m.ref, m.calculators, m.config, m.generation, m.logger),
		watchContextCmd(m.ctx, m.generation),
	)
}
