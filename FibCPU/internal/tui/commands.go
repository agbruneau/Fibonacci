package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"runtime"
	rtmetrics "runtime/metrics"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/metrics"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/orchestration"
)

// runProgram is a seam so tests can inject p.Run failures (ERR-04) without
// needing a real TTY.
var runProgram = func(p *tea.Program) (tea.Model, error) { return p.Run() }

// Run is the public entry point for the TUI mode.
// It creates the bubbletea program, runs it, and returns the exit code.
// Program-level failures (e.g. TTY unavailable) are reported on errOut.
//
// Interruption is not a failure (audit M-07): when stdin is not a TTY, ^C
// reaches bubbletea's own signal handler rather than the Quit key binding, and
// p.Run returns tea.ErrInterrupted. Treating that as a generic error printed
// "TUI error: program was interrupted" and exited 1, so the documented
// SIGINT-is-130 contract (APP-04) only held for a ^C typed in a terminal.
func Run(ctx context.Context, calculators []orchestration.Calculator, cfg config.AppConfig, version string, errOut io.Writer, logger *slog.Logger) int {
	// Rebuild styles from the current ui theme (set by app.Run via InitTheme)
	// and the palette the caller selected with --tui-theme.
	initTUIStyles(cfg.TUITheme)

	model := NewModel(ctx, calculators, cfg, version, logger)
	defer model.cancel()

	p := tea.NewProgram(model, tea.WithAltScreen())
	// Inject the program reference before running so bridge goroutines can Send.
	model.ref.SetProgram(p)

	finalModel, err := runProgram(p)
	// Always cancel the latest generation's context (not just generation 0
	// handled by defer model.cancel()) even on p.Run error/interruption after
	// one or more restarts, preventing timer and watchContextCmd leaks.
	if m, ok := finalModel.(Model); ok && m.cancel != nil {
		m.cancel()
	}
	if err != nil {
		if errors.Is(err, tea.ErrInterrupted) {
			return apperrors.ExitErrorCanceled
		}
		fmt.Fprintf(errOut, "TUI error: %v\n", err)
		return apperrors.ExitErrorGeneric
	}

	if m, ok := finalModel.(Model); ok {
		return m.exitCode
	}
	return apperrors.ExitSuccess
}

// startCalculationCmd returns a tea.Cmd that launches the orchestration.
func startCalculationCmd(ctx context.Context, ref *programRef, calculators []orchestration.Calculator, cfg config.AppConfig, gen uint64, logger *slog.Logger) tea.Cmd {
	return func() tea.Msg {
		progressReporter := &TUIProgressReporter{ref: ref, gen: gen}
		presenter := &TUIResultPresenter{ref: ref, gen: gen}

		opts := orchestration.Options{
			ParallelThreshold: cfg.Threshold,
			FFTThreshold:      cfg.FFTThreshold,
			StrassenThreshold: cfg.StrassenThreshold,
			GCMode:            cfg.GCControl,
			// Resolved by app.validateMemoryBudget, which runTUI calls before
			// handing cfg over (audit MEM-01).
			MemoryLimitBytes: cfg.MemoryLimitBytes,
			Logger:           logger,
		}
		results := orchestration.ExecuteCalculations(ctx, orchestration.ExecutionConfig{
			Calculators:      calculators,
			N:                cfg.N,
			Opts:             opts,
			ProgressReporter: progressReporter,
			Out:              io.Discard,
		})
		presOpts := orchestration.PresentationOptions{
			N:         cfg.N,
			Verbose:   cfg.Verbose,
			Details:   cfg.Details,
			ShowValue: cfg.ShowValue,
		}
		exitCode := orchestration.AnalyzeComparisonResults(results, presOpts, presenter, presenter, io.Discard, io.Discard)

		return CalculationCompleteMsg{ExitCode: exitCode, Generation: gen}
	}
}

// tickCmd returns a command that sends a generation-tagged TickMsg after 500ms.
func tickCmd(gen uint64) tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
		return TickMsg{Time: t, Generation: gen}
	})
}

const (
	rtMetricHeapObjects  = "/memory/classes/heap/objects:bytes"
	rtMetricHeapUnused   = "/memory/classes/heap/unused:bytes"
	rtMetricHeapFree     = "/memory/classes/heap/free:bytes"
	rtMetricHeapReleased = "/memory/classes/heap/released:bytes"
	rtMetricGCCycles     = "/gc/cycles/total:gc-cycles"
	rtMetricGCPauseCPU   = "/cpu/classes/gc/pause:cpu-seconds"
)

// sampleMemStatsCmd reads runtime memory and GC statistics via non-STW
// runtime/metrics and returns a MemStatsMsg.
//
// Calling runtime.ReadMemStats on every 500ms tick triggered periodic
// Stop-The-World pauses while Fibonacci calculations were running; reading
// runtime/metrics instead reports the same heap, cycle-count, and GC-pause
// counters without pausing worker goroutines (ANOM-12, PERF-06).
func sampleMemStatsCmd(gen uint64) tea.Cmd {
	return func() tea.Msg {
		msg := readRuntimeMemStats()
		msg.Generation = gen
		return msg
	}
}

// readRuntimeMemStats populates MemStatsMsg from runtime/metrics without any
// Stop-The-World pause (ANOM-12, PERF-06).
//
// In Go's runtime, heap/objects + heap/unused equals HeapInuse and
// heap/free + heap/released equals HeapIdle, so summing all four classes
// matches runtime.MemStats.HeapSys (virtual address space obtained for the
// heap, excluding runtime stacks and metadata) without flushing mcaches under
// a stop-the-world pause.
func readRuntimeMemStats() MemStatsMsg {
	samples := [6]rtmetrics.Sample{
		{Name: rtMetricHeapObjects},
		{Name: rtMetricHeapUnused},
		{Name: rtMetricHeapFree},
		{Name: rtMetricHeapReleased},
		{Name: rtMetricGCCycles},
		{Name: rtMetricGCPauseCPU},
	}
	rtmetrics.Read(samples[:])

	heapObjects := rtSampleUint64(samples[0])
	heapUnused := rtSampleUint64(samples[1])
	heapFree := rtSampleUint64(samples[2])
	heapReleased := rtSampleUint64(samples[3])
	gcCycles := rtSampleUint64(samples[4])
	gcPauseCPUSec := rtSampleFloat64(samples[5])

	return MemStatsMsg{
		Alloc:        heapObjects,
		HeapSys:      heapObjects + heapUnused + heapFree + heapReleased,
		NumGC:        uint32(min(gcCycles, uint64(math.MaxUint32))),
		PauseTotalNs: gcPauseCPUSecToWallNs(gcPauseCPUSec, runtime.GOMAXPROCS(0)),
		NumGoroutine: runtime.NumGoroutine(),
	}
}

func rtSampleUint64(s rtmetrics.Sample) uint64 {
	if s.Value.Kind() == rtmetrics.KindUint64 {
		return s.Value.Uint64()
	}
	return 0
}

func rtSampleFloat64(s rtmetrics.Sample) float64 {
	if s.Value.Kind() == rtmetrics.KindFloat64 {
		return s.Value.Float64()
	}
	return 0
}

// gcPauseCPUSecToWallNs converts /cpu/classes/gc/pause:cpu-seconds (which
// multiplies each GC STW pause by GOMAXPROCS) back to wall-clock nanoseconds
// for the TUI GC summary (ANOM-12, PERF-06).
func gcPauseCPUSecToWallNs(cpuSec float64, maxProcs int) uint64 {
	if cpuSec <= 0 || math.IsNaN(cpuSec) || math.IsInf(cpuSec, 0) {
		return 0
	}
	if maxProcs < 1 {
		maxProcs = 1
	}
	ns := (cpuSec / float64(maxProcs)) * 1e9
	if ns >= float64(math.MaxUint64) {
		return math.MaxUint64
	}
	return uint64(ns)
}

// sampleSysStatsCmd reads system-wide CPU and memory stats and returns a
// SysStatsMsg. CPU uses interval=0 (delta since last call); zero values on
// error. Inlined from the former internal/metrics/system package — tui was
// its only caller (audit Fable5 DEAD-05).
func sampleSysStatsCmd(gen uint64) tea.Cmd {
	return func() tea.Msg {
		msg := SysStatsMsg{Generation: gen}
		if cpuPcts, err := cpu.Percent(0, false); err == nil && len(cpuPcts) > 0 {
			msg.CPUPercent = cpuPcts[0]
		}
		if vmem, err := mem.VirtualMemory(); err == nil && vmem != nil {
			msg.MemPercent = vmem.UsedPercent
		}
		return msg
	}
}

// computeIndicatorsCmd returns a tea.Cmd that computes post-calculation
// indicators asynchronously, ensuring no impact on the UI thread.
func computeIndicatorsCmd(msg FinalResultMsg) tea.Cmd {
	return func() tea.Msg {
		ind := metrics.Compute(msg.Result.Result, msg.N, msg.Result.Duration)
		return IndicatorsMsg{Indicators: ind, Generation: msg.Generation}
	}
}

// watchContextCmd waits for context cancellation and sends a message.
func watchContextCmd(ctx context.Context, gen uint64) tea.Cmd {
	return func() tea.Msg {
		<-ctx.Done()
		return ContextCancelledMsg{Err: ctx.Err(), Generation: gen}
	}
}
