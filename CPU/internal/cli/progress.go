package cli

import (
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// MinStderrProgressIndex is the minimum Fibonacci index for which
	// structured [worker] progress lines are emitted to stderr.
	MinStderrProgressIndex uint64 = 1_000_000

	// StderrProgressInterval is the minimum elapsed interval between
	// consecutive intermediate [worker] progress lines.
	StderrProgressInterval = 200 * time.Millisecond

	progressRefreshRate = 200 * time.Millisecond
	progressBarWidth    = 40
	maxETADuration      = 24 * time.Hour
)

var spinnerFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type progressUpdate struct {
	calcIndex int
	value     float64
}

type progressAggregator struct {
	progresses   []float64
	startTime    time.Time
	lastUpdate   time.Time
	lastProgress float64
	progressRate float64
}

func newProgressAggregator(numCalculators int) *progressAggregator {
	if numCalculators <= 0 {
		return nil
	}
	now := time.Now()
	return &progressAggregator{
		progresses: make([]float64, numCalculators),
		startTime:  now,
		lastUpdate: now,
	}
}

func (a *progressAggregator) update(u progressUpdate) {
	i := u.calcIndex
	if i < 0 || i >= len(a.progresses) || math.IsNaN(u.value) || math.IsInf(u.value, 0) {
		return
	}
	val := min(max(u.value, 0), 1)
	a.progresses[i] = val
	a.recomputeETA(a.calculateAverage())
}

func (a *progressAggregator) recomputeETA(frac float64) {
	now := time.Now()
	elapsed := now.Sub(a.startTime)
	if elapsed < 100*time.Millisecond || frac <= 0.001 {
		a.lastUpdate = now
		a.lastProgress = frac
		return
	}
	timeSinceUpdate := now.Sub(a.lastUpdate).Seconds()
	if timeSinceUpdate > 0.05 {
		if delta := frac - a.lastProgress; delta > 0 {
			instantRate := delta / timeSinceUpdate
			if a.progressRate > 0 {
				a.progressRate = 0.7*a.progressRate + 0.3*instantRate
			} else {
				a.progressRate = frac / elapsed.Seconds()
			}
		}
		a.lastUpdate = now
		a.lastProgress = frac
	}
}

func (a *progressAggregator) calculateAverage() float64 {
	var total float64
	for _, p := range a.progresses {
		total += p
	}
	return total / float64(len(a.progresses))
}

func (a *progressAggregator) getETA() time.Duration {
	return capETA(a.progressRate, a.calculateAverage())
}

func (a *progressAggregator) isMultiCalculator() bool {
	return len(a.progresses) > 1
}

func capETA(rate, frac float64) time.Duration {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 ||
		math.IsNaN(frac) || math.IsInf(frac, 0) || frac >= 1.0 {
		return 0
	}
	if frac < 0 {
		frac = 0
	}
	etaSec := (1.0 - frac) / rate
	if math.IsNaN(etaSec) || math.IsInf(etaSec, 0) || etaSec >= maxETADuration.Seconds() {
		return maxETADuration
	}
	return time.Duration(etaSec * float64(time.Second))
}

func drainProgressChannel(ch <-chan progressUpdate) {
	for range ch {
	}
}

type progressLine struct {
	out   io.Writer
	frame int
	width int
}

func newProgressLine(out io.Writer) *progressLine {
	return &progressLine{out: out}
}

func (p *progressLine) draw(text string) {
	frame := spinnerFrames[p.frame%len(spinnerFrames)]
	p.frame++

	line := frame + text
	lineLen := utf8.RuneCountInString(line)
	if pad := p.width - lineLen; pad > 0 {
		line += strings.Repeat(" ", pad)
		lineLen = p.width
	}
	p.width = lineLen
	_, _ = fmt.Fprintf(p.out, "\r%s", line)
}

func (p *progressLine) clear() {
	if p.width == 0 {
		return
	}
	_, _ = fmt.Fprintf(p.out, "\r%s\r", strings.Repeat(" ", p.width))
	p.width = 0
}

func displayProgress(wg *sync.WaitGroup, progressChan <-chan progressUpdate, numCalculators int, out io.Writer) {
	defer wg.Done()

	agg := newProgressAggregator(numCalculators)
	if agg == nil {
		drainProgressChannel(progressChan)
		return
	}

	line := newProgressLine(out)
	defer line.clear()

	label := "Progress"
	if agg.isMultiCalculator() {
		label = "Avg progress"
	}

	ticker := time.NewTicker(progressRefreshRate)
	defer ticker.Stop()

	for {
		select {
		case u, ok := <-progressChan:
			if !ok {
				line.clear()
				finalProgress := agg.calculateAverage()
				bar := progressBar(finalProgress, progressBarWidth)
				etaStr := "< 1s"
				if finalProgress < 1.0 {
					etaStr = "N/A (interrupted)"
				}
				_, _ = fmt.Fprintf(out, "%s: %6.2f%% [%s] ETA: %s\n", label, finalProgress*100, bar, etaStr)
				return
			}
			agg.update(u)
		case <-ticker.C:
			avg := agg.calculateAverage()
			eta := agg.getETA()
			bar := progressBar(avg, progressBarWidth)
			line.draw(fmt.Sprintf(" %s: %6.2f%% [%s] ETA: %s", label, avg*100, bar, formatETA(eta)))
		}
	}
}

func formatETA(eta time.Duration) string {
	if eta <= 0 {
		return "calculating..."
	}
	if eta < time.Second {
		return "< 1s"
	}
	if eta < time.Minute {
		return fmt.Sprintf("%ds", int(eta.Seconds()))
	}
	if eta < time.Hour {
		minutes := int(eta.Minutes())
		seconds := int(eta.Seconds()) % 60
		if seconds > 0 {
			return fmt.Sprintf("%dm%ds", minutes, seconds)
		}
		return fmt.Sprintf("%dm", minutes)
	}
	hours := int(eta.Hours())
	minutes := int(eta.Minutes()) % 60
	if minutes > 0 {
		return fmt.Sprintf("%dh%dm", hours, minutes)
	}
	return fmt.Sprintf("%dh", hours)
}

func progressBar(frac float64, length int) string {
	if length <= 0 {
		return ""
	}
	if math.IsNaN(frac) || frac < 0.0 {
		frac = 0.0
	} else if frac > 1.0 {
		frac = 1.0
	}
	count := int(frac * float64(length))
	var builder strings.Builder
	builder.Grow(length * 3)
	for i := range length {
		if i < count {
			builder.WriteRune('█')
		} else {
			builder.WriteRune('░')
		}
	}
	return builder.String()
}

func writeStderrWorkerProgress(w io.Writer, phase string, step, total uint64, elapsed time.Duration) {
	if w == nil {
		return
	}
	ms := elapsed.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	_, _ = fmt.Fprintf(w, "[worker] phase=%s step=%d/%d elapsed=%dms\n", phase, step, total, ms)
}

// StderrProgressReporter emits strictly increasing, throttled [worker] progress
// lines for the doubling phase to stderr without touching stdout.
type StderrProgressReporter struct {
	totalSteps uint64
	interval   time.Duration
	nowFn      func() time.Time
}

// NewStderrProgressReporter creates a reporter emitting steps 1..bits.Len64(n)
// throttled to StderrProgressInterval.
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
func (r *StderrProgressReporter) DisplayProgress(
	wg *sync.WaitGroup,
	progressChan <-chan progressUpdate,
	numCalculators int,
	out io.Writer,
) {
	defer wg.Done()

	agg := newProgressAggregator(numCalculators)
	if agg == nil {
		drainProgressChannel(progressChan)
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
		writeStderrWorkerProgress(out, "doubling", step, r.totalSteps, now.Sub(start))
		lastEmit = now
		lastStep = step
		emittedAny = true
	}

	for u := range progressChan {
		agg.update(u)
		avg := agg.calculateAverage()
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
