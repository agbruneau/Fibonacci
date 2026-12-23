package tui

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"runtime"
	rtmetrics "runtime/metrics"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/apperrors"
	"github.com/agbruneau/Fibonacci/FibCPU/internal/config"
)

// TestRun_ReportsProgramError pins ERR-04: a p.Run failure must be reported
// on errOut with a generic exit code, never swallowed into a mute exit 1.
//
// Not parallel: swaps the package-level runProgram seam.
func TestRun_ReportsProgramError(t *testing.T) {
	orig := runProgram
	t.Cleanup(func() { runProgram = orig })
	runProgram = func(p *tea.Program) (tea.Model, error) {
		return nil, errors.New("tty unavailable")
	}

	var errBuf bytes.Buffer
	code := Run(context.Background(), nil, config.AppConfig{Timeout: time.Second}, "test", &errBuf, nil)

	if code != apperrors.ExitErrorGeneric {
		t.Fatalf("expected exit %d, got %d", apperrors.ExitErrorGeneric, code)
	}
	if !strings.Contains(errBuf.String(), "tty unavailable") {
		t.Fatalf("p.Run error must reach errOut, got: %q", errBuf.String())
	}
}

// TestRun_InterruptedExitsCanceled pins audit M-07: when stdin is not a TTY,
// ^C reaches bubbletea's signal handler rather than the Quit key binding and
// p.Run returns tea.ErrInterrupted. That is a cancellation, not a TUI failure,
// so it must map to the documented SIGINT code (APP-04) and print nothing on
// errOut.
//
// Not parallel: swaps the package-level runProgram seam.
func TestRun_InterruptedExitsCanceled(t *testing.T) {
	orig := runProgram
	t.Cleanup(func() { runProgram = orig })
	runProgram = func(p *tea.Program) (tea.Model, error) {
		return nil, tea.ErrInterrupted
	}

	var errBuf bytes.Buffer
	code := Run(context.Background(), nil, config.AppConfig{Timeout: time.Second}, "test", &errBuf, nil)

	if code != apperrors.ExitErrorCanceled {
		t.Fatalf("expected exit %d for an interrupted program, got %d", apperrors.ExitErrorCanceled, code)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("interruption is not an error to report, got: %q", errBuf.String())
	}
}

func TestRun_CancelsLatestGenerationOnError(t *testing.T) {
	orig := runProgram
	t.Cleanup(func() { runProgram = orig })

	restarted := NewModel(context.Background(), nil, config.AppConfig{Timeout: time.Minute}, "test", nil)
	restartedCtx := restarted.ctx
	runProgram = func(_ *tea.Program) (tea.Model, error) {
		return restarted, tea.ErrInterrupted
	}

	var errBuf bytes.Buffer
	code := Run(context.Background(), nil, config.AppConfig{Timeout: time.Minute}, "test", &errBuf, nil)
	if code != apperrors.ExitErrorCanceled {
		t.Fatalf("exit code = %d, want %d", code, apperrors.ExitErrorCanceled)
	}
	select {
	case <-restartedCtx.Done():
	default:
		t.Error("Run must cancel finalModel context even when runProgram returns an error")
	}
}

// TestSampleMemStatsCmd_PopulatesRuntimeMetrics verifies that sampleMemStatsCmd
// preserves the MemStatsMsg contract consumed by MetricsModel using non-STW
// runtime/metrics (ANOM-12, PERF-06).
func TestSampleMemStatsCmd_PopulatesRuntimeMetrics(t *testing.T) {
	t.Parallel()

	runtime.GC()

	cmd := sampleMemStatsCmd(0)
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd from sampleMemStatsCmd")
	}
	raw := cmd()
	msg, ok := raw.(MemStatsMsg)
	if !ok {
		t.Fatalf("expected MemStatsMsg, got %T", raw)
	}
	if msg.Alloc == 0 {
		t.Errorf("expected Alloc > 0, got 0")
	}
	if msg.HeapSys == 0 || msg.HeapSys < msg.Alloc {
		t.Errorf("expected HeapSys (%d) > 0 and >= Alloc (%d)", msg.HeapSys, msg.Alloc)
	}
	if msg.NumGC == 0 {
		t.Errorf("expected NumGC >= 1 after runtime.GC(), got 0")
	}
	if msg.NumGoroutine < 1 {
		t.Errorf("expected NumGoroutine >= 1, got %d", msg.NumGoroutine)
	}

	panel := NewMetricsModel()
	panel.SetSize(60, 12)
	panel.UpdateMemStats(msg)
	view := panel.View()
	for _, want := range []string{"Heap:", "GC:", "ms)", "Goroutines:"} {
		if !strings.Contains(view, want) {
			t.Errorf("MetricsModel.View() missing %q after UpdateMemStats: %q", want, view)
		}
	}
}

// TestRuntimeMetricNamesSupported verifies that every runtime/metrics key read
// by readRuntimeMemStats is supported by the Go runtime with the expected
// ValueKind, guarding against silent KindBad zeroes (ANOM-12, PERF-06).
func TestRuntimeMetricNamesSupported(t *testing.T) {
	t.Parallel()

	all := rtmetrics.All()
	kinds := make(map[string]rtmetrics.ValueKind, len(all))
	for _, d := range all {
		kinds[d.Name] = d.Kind
	}

	want := []struct {
		name string
		kind rtmetrics.ValueKind
	}{
		{rtMetricHeapObjects, rtmetrics.KindUint64},
		{rtMetricHeapUnused, rtmetrics.KindUint64},
		{rtMetricHeapFree, rtmetrics.KindUint64},
		{rtMetricHeapReleased, rtmetrics.KindUint64},
		{rtMetricGCCycles, rtmetrics.KindUint64},
		{rtMetricGCPauseCPU, rtmetrics.KindFloat64},
	}
	for _, tc := range want {
		got, ok := kinds[tc.name]
		if !ok {
			t.Errorf("runtime/metrics does not expose %q", tc.name)
			continue
		}
		if got != tc.kind {
			t.Errorf("runtime/metrics %q has kind %v, want %v", tc.name, got, tc.kind)
		}
	}
}

// TestRuntimeMetricHelpers verifies non-STW sample extraction and CPU-seconds
// to wall-nanoseconds conversion edge cases (ANOM-12, PERF-06).
func TestRuntimeMetricHelpers(t *testing.T) {
	t.Parallel()

	if got := rtSampleUint64(rtmetrics.Sample{}); got != 0 {
		t.Errorf("rtSampleUint64(zero) = %d, want 0", got)
	}
	if got := rtSampleFloat64(rtmetrics.Sample{}); got != 0 {
		t.Errorf("rtSampleFloat64(zero) = %v, want 0", got)
	}

	// Verify kind mismatches safely return 0 instead of panicking inside
	// Value.Uint64() / Value.Float64().
	live := [2]rtmetrics.Sample{
		{Name: rtMetricGCPauseCPU},
		{Name: rtMetricHeapObjects},
	}
	rtmetrics.Read(live[:])
	if got := rtSampleUint64(live[0]); got != 0 {
		t.Errorf("rtSampleUint64(float64 sample) = %d, want 0", got)
	}
	if got := rtSampleFloat64(live[1]); got != 0 {
		t.Errorf("rtSampleFloat64(uint64 sample) = %v, want 0", got)
	}

	cases := []struct {
		name     string
		cpuSec   float64
		maxProcs int
		want     uint64
	}{
		{"zero", 0, 4, 0},
		{"negative", -0.5, 4, 0},
		{"nan", math.NaN(), 4, 0},
		{"pos_inf", math.Inf(1), 4, 0},
		{"neg_inf", math.Inf(-1), 4, 0},
		{"normal_4_procs", 0.004, 4, 1_000_000},
		{"zero_procs_clamped", 0.002, 0, 2_000_000},
		{"neg_procs_clamped", 0.002, -2, 2_000_000},
		{"overflow_clamped", 1e30, 1, math.MaxUint64},
		{"max_float_overflow", math.MaxFloat64, 1, math.MaxUint64},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := gcPauseCPUSecToWallNs(tc.cpuSec, tc.maxProcs); got != tc.want {
				t.Errorf("gcPauseCPUSecToWallNs(%v, %d) = %d, want %d", tc.cpuSec, tc.maxProcs, got, tc.want)
			}
		})
	}
}

// TestCommands_NoReadMemStatsInSource is a static regression guard ensuring
// production files in internal/tui never reintroduce stop-the-world
// runtime.ReadMemStats calls and that commands.go samples via runtime/metrics
// (ANOM-12, PERF-06).
func TestCommands_NoReadMemStatsInSource(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/tui directory: %v", err)
	}

	fset := token.NewFileSet()
	commandsUsesRuntimeMetrics := false

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}

		if name == "commands.go" {
			for _, imp := range file.Imports {
				if path, unquoteErr := strconv.Unquote(imp.Path.Value); unquoteErr == nil && path == "runtime/metrics" {
					commandsUsesRuntimeMetrics = true
				}
			}
		}

		ast.Inspect(file, func(n ast.Node) bool {
			if ident, ok := n.(*ast.Ident); ok && ident.Name == "ReadMemStats" {
				t.Errorf("%s references ReadMemStats at %s; use non-STW runtime/metrics instead",
					name, fset.Position(ident.Pos()))
			}
			return true
		})
	}

	if !commandsUsesRuntimeMetrics {
		t.Error("commands.go must import runtime/metrics for non-STW heap/GC sampling")
	}
}
