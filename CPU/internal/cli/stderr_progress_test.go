package cli

import (
	"bytes"
	"math/bits"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/progress"
)

var workerLineRe = regexp.MustCompile(`^\[worker\] phase=([a-z_]+) step=([0-9]+)/([0-9]+) elapsed=([0-9]+)ms$`)

func TestStderrProgressReporterIncreasingThrottledAndTerminal(t *testing.T) {
	t.Parallel()

	const targetN uint64 = 1_000_000
	wantTotal := uint64(bits.Len64(targetN)) // 20

	now := time.Unix(1_700_000_000, 0)
	var mu sync.Mutex
	fakeNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	rep := newStderrProgressReporterWithClock(targetN, 200*time.Millisecond, fakeNow)
	ch := make(chan progress.ProgressUpdate, 16)
	var buf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(1)
	go rep.DisplayProgress(&wg, ch, 1, &buf)

	// Send first update (should emit immediately), then rapid updates within 200ms (throttled),
	// then after 250ms (emitted), then completion 1.0 (always emitted immediately).
	ch <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 0.10}
	time.Sleep(5 * time.Millisecond)
	advance(50 * time.Millisecond)
	ch <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 0.25}
	time.Sleep(5 * time.Millisecond)
	advance(210 * time.Millisecond)
	ch <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 0.55}
	time.Sleep(5 * time.Millisecond)
	advance(30 * time.Millisecond)
	ch <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 1.0}
	close(ch)
	wg.Wait()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 progress lines, got %d:\n%s", len(lines), buf.String())
	}

	var prevStep uint64
	for i, line := range lines {
		m := workerLineRe.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("line %d does not match worker protocol: %q", i, line)
		}
		if m[1] != "doubling" {
			t.Errorf("line %d phase = %q, want doubling", i, m[1])
		}
		step, _ := strconv.ParseUint(m[2], 10, 64)
		total, _ := strconv.ParseUint(m[3], 10, 64)
		if total != wantTotal {
			t.Errorf("line %d total = %d, want %d", i, total, wantTotal)
		}
		if step <= prevStep || step > wantTotal {
			t.Errorf("line %d step = %d not strictly increasing after %d (max %d)", i, step, prevStep, wantTotal)
		}
		prevStep = step
	}
	if prevStep != wantTotal {
		t.Errorf("final step = %d, want %d", prevStep, wantTotal)
	}
}

func TestStderrProgressReporterEdgeCases(t *testing.T) {
	t.Parallel()

	// Zero calculators drains cleanly without emitting.
	rep := NewStderrProgressReporter(MinStderrProgressIndex)
	ch := make(chan progress.ProgressUpdate, 2)
	ch <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 1.0}
	close(ch)
	var buf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(1)
	rep.DisplayProgress(&wg, ch, 0, &buf)
	wg.Wait()
	if buf.Len() != 0 {
		t.Errorf("expected empty output for 0 calculators, got %q", buf.String())
	}

	// Interrupted run (never reaches 1.0) must not emit final step == total.
	rep2 := newStderrProgressReporterWithClock(MinStderrProgressIndex, -1, nil)
	ch2 := make(chan progress.ProgressUpdate, 2)
	ch2 <- progress.ProgressUpdate{CalculatorIndex: 0, Value: 0.40}
	close(ch2)
	buf.Reset()
	wg.Add(1)
	rep2.DisplayProgress(&wg, ch2, 1, &buf)
	wg.Wait()
	if strings.Contains(buf.String(), "step=20/20") {
		t.Errorf("interrupted run must not fabricate terminal step: %q", buf.String())
	}

	// WriteStderrWorkerProgress handles nil writer and negative elapsed safely.
	WriteStderrWorkerProgress(nil, "cert", 1, 1, time.Second)
	buf.Reset()
	WriteStderrWorkerProgress(&buf, "cert", 1, 1, -5*time.Millisecond)
	if got := buf.String(); got != "[worker] phase=cert step=1/1 elapsed=0ms\n" {
		t.Errorf("WriteStderrWorkerProgress = %q", got)
	}

	// progressFractionToStep boundaries.
	if got := progressFractionToStep(0, 20); got != 0 {
		t.Errorf("progressFractionToStep(0, 20) = %d, want 0", got)
	}
	if got := progressFractionToStep(0.0001, 20); got != 1 {
		t.Errorf("progressFractionToStep(0.0001, 20) = %d, want 1", got)
	}
	if got := progressFractionToStep(0.9999, 20); got != 19 {
		t.Errorf("progressFractionToStep(0.9999, 20) = %d, want 19", got)
	}
	if got := progressFractionToStep(1.0, 20); got != 20 {
		t.Errorf("progressFractionToStep(1.0, 20) = %d, want 20", got)
	}
	if got := progressFractionToStep(0.5, 1); got != 1 {
		t.Errorf("progressFractionToStep(0.5, 1) = %d, want 1", got)
	}
	if got := progressFractionToStep(0, 1); got != 0 {
		t.Errorf("progressFractionToStep(0, 1) = %d, want 0", got)
	}
	if r0 := newStderrProgressReporterWithClock(0, 0, time.Now); r0.totalSteps != 1 {
		t.Errorf("totalSteps(0) = %d, want 1", r0.totalSteps)
	}
}
