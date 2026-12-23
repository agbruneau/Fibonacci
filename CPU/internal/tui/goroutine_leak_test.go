package tui

import (
	"context"
	"runtime"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

// TestTUINoGoroutineLeakOnQuit verifies that canceling/quitting the TUI model
// after starting a calculation joins all spawned goroutines without leaking.
// Does not call t.Parallel() because runtime.NumGoroutine is process-wide.
func TestTUINoGoroutineLeakOnQuit(t *testing.T) {
	calc, err := fibonacci.NewCalculator(&fibonacci.FastDoublingCalculator{})
	if err != nil {
		t.Fatalf("NewCalculator: %v", err)
	}
	calcs := []fibonacci.Calculator{calc}
	cfg := config.AppConfig{
		N:       500_000,
		Algo:    "fast",
		Timeout: 10 * time.Second,
	}

	// Warm up once before capturing baseline.
	warm := NewModel(context.Background(), calcs, cfg, "test", nil)
	warm.cancel()
	runtime.GC()
	baseline := runtime.NumGoroutine()

	m := NewModel(context.Background(), calcs, cfg, "test", nil)
	cmd := m.Init()
	if cmd != nil {
		// Execute the batch commands once to start the background calculation bridge.
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = cmd()
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}

	// Simulate user quit ('q') which must cancel the generation context.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if fm, ok := updated.(Model); ok && fm.cancel != nil {
		fm.cancel()
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runtime.Gosched()
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("TUI goroutine leak detected: baseline=%d, after=%d", baseline, runtime.NumGoroutine())
}
