package cli

import (
	"fmt"
	"io"
	"math"
	"sync"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/orchestration"
	"github.com/agbruneau/Fib/CPU/internal/progress"
)

const (
	// MinStderrProgressIndex is the minimum Fibonacci index for which
	// structured [worker] progress lines are emitted to stderr.
	MinStderrProgressIndex uint64 = 1_000_000

	// StderrProgressInterval is the minimum elapsed interval between
	// consecutive intermediate [worker] progress lines (<= 5 Hz).
	StderrProgressInterval = 200 * time.Millisecond
)

// WriteStderrWorkerProgress writes one canonical worker progress line
// ("[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms\n") to w.
func WriteStderrWorkerProgress(w io.Writer, phase string, step, total uint64, elapsed time.Duration) {
	if w == nil {
		return
	}
	ms := elapsed.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	_, _ = fmt.Fprintf(w, "[worker] phase=%s step=%d/%d elapsed=%dms\n", phase, step, total, ms)
}

// StderrProgressReporter implements orchestration.ProgressReporter by emitting
// strictly increasing, throttled [worker] progress lines for the doubling phase
// to the supplied writer (typically stderr) without touching stdout.
type StderrProgressReporter struct {
	totalSteps uint64
	interval   time.Duration
	nowFn      func() time.Time
}

// NewStderrProgressReporter builds a reporter emitting monotonically increasing
// doubling steps 1..bits.Len64(n) throttled to at least StderrProgressInterval.
func NewStderrProgressReporter(n uint64) *StderrProgressReporter {
	return newStderrProgressReporterWithClock(n, StderrProgressInterval, time.Now)
}

func newStderrProgressReporterWithClock(n uint64, interval time.Duration, nowFn func() time.Time) *StderrProgressReporter {
	var total uint64
	for v := n; v > 0; v >>= 1 {
		total++
	}
	if total == 0 {
		total = 1
	}
	if interval < 0 {
		interval = 0
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &StderrProgressReporter{
		totalSteps: total,
		interval:   interval,
		nowFn:      nowFn,
	}
}

// DisplayProgress drains progressChan and emits strictly increasing
// "[worker] phase=doubling step=<s>/<t> elapsed=<ms>ms" lines to out.
// Intermediate updates are throttled to r.interval, while the final step == t
// is always guaranteed upon completion.
func (r *StderrProgressReporter) DisplayProgress(
	wg *sync.WaitGroup,
	progressChan <-chan progress.ProgressUpdate,
	numCalculators int,
	out io.Writer,
) {
	defer wg.Done()

	agg := orchestration.NewProgressAggregator(numCalculators)
	if agg == nil {
		orchestration.DrainChannel(progressChan)
		return
	}

	start := r.nowFn()
	var (
		lastEmit    time.Time
		lastStep    uint64
		emittedAny  bool
		maxObserved float64
	)

	emit := func(step uint64, now time.Time) {
		WriteStderrWorkerProgress(out, "doubling", step, r.totalSteps, now.Sub(start))
		lastEmit = now
		lastStep = step
		emittedAny = true
	}

	for update := range progressChan {
		agg.Update(update)
		avg := agg.CalculateAverage()
		if avg > maxObserved {
			maxObserved = avg
		}
		step := progressFractionToStep(avg, r.totalSteps)
		if step <= lastStep {
			continue
		}
		now := r.nowFn()
		if !emittedAny || step == r.totalSteps || now.Sub(lastEmit) >= r.interval {
			emit(step, now)
		}
	}

	if maxObserved >= 1.0 && lastStep < r.totalSteps {
		emit(r.totalSteps, r.nowFn())
	}
}

func progressFractionToStep(fraction float64, totalSteps uint64) uint64 {
	if totalSteps <= 1 {
		if fraction > 0 {
			return 1
		}
		return 0
	}
	if fraction <= 0 {
		return 0
	}
	if fraction >= 1.0 {
		return totalSteps
	}
	step := uint64(math.Round(fraction * float64(totalSteps)))
	if step < 1 {
		step = 1
	}
	if step >= totalSteps {
		step = totalSteps - 1
	}
	return step
}
