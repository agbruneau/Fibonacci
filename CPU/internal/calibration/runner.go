package calibration

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/agbruneau/Fib/CPU/internal/clock"
	"github.com/agbruneau/Fib/CPU/internal/fibonacci"
)

// noTiming is the duration findBest reports when no candidate produced a
// timing; applyCalibrationResults keys on it to tell "measured" from "kept
// the default".
const noTiming = time.Duration(math.MaxInt64)

// calibrationRunner encapsulates the trial run logic for calibration.
type calibrationRunner struct {
	ctx      context.Context
	perTrial time.Duration
	trials   int
}

// newCalibrationRunner creates a new calibration runner.
func newCalibrationRunner(ctx context.Context, timeout time.Duration) *calibrationRunner {
	perTrial := timeout / 6
	if perTrial < 2*time.Second {
		perTrial = 2 * time.Second
	}
	return &calibrationRunner{ctx: ctx, perTrial: perTrial, trials: calibrationPassTrials}
}

// runTrial executes a single calibration trial with the given calculator and options.
//
// Parameters:
//   - calc: The calculator to use for the trial.
//   - opts: The options for the calculation.
//
// Returns:
//   - time.Duration: The duration of the calculation.
//   - error: An error if the calculation failed or timed out.
func (r *calibrationRunner) runTrial(calc fibonacci.Calculator, opts fibonacci.Options) (duration time.Duration, err error) {
	ctx, cancel := context.WithTimeout(r.ctx, r.perTrial)
	defer cancel()
	start := clock.Now()
	_, err = calc.Calculate(ctx, nil, 0, CalibrationN, opts)
	return clock.Since(start), err
}

// findBest times calc across up to r.trials forward/backward interleaved rounds
// (ABBA order, evaluated by medianDuration) and returns the fastest candidate,
// its median duration, and the number of completed rounds. Trials that error or
// time out are skipped; when r.ctx approaches its deadline after at least one
// completed round, the sweep stops cleanly rather than timing out mid-round.
// When no candidate produces a timing the result is (def, noTiming, 0).
func (r *calibrationRunner) findBest(calc fibonacci.Calculator, candidates []int, def int, opts func(threshold int) fibonacci.Options) (best int, bestDur time.Duration, roundsCompleted int) {
	if len(candidates) == 0 || r.ctx.Err() != nil {
		return def, noTiming, 0
	}
	trials := r.trials
	if trials <= 0 {
		trials = calibrationPassTrials
	}

	n := len(candidates)
	samples := make([][]time.Duration, n)
	for i := range samples {
		samples[i] = make([]time.Duration, 0, trials)
	}
	failed := make([]bool, n)

	var lastRoundDur time.Duration
	for round := 0; round < trials; round++ {
		if round >= 1 && !r.hasBudgetForNextRound(lastRoundDur) {
			break
		}
		roundStart := clock.Now()
		aborted := r.runCandidateRound(calc, candidates, opts, round, samples, failed)
		lastRoundDur = clock.Since(roundStart)
		if aborted {
			break
		}
		roundsCompleted++
	}

	best, bestDur = selectBestMedian(candidates, samples, def)
	if bestDur == noTiming {
		return def, noTiming, 0
	}
	return best, bestDur, roundsCompleted
}

func (r *calibrationRunner) hasBudgetForNextRound(lastRoundDur time.Duration) bool {
	if r.ctx.Err() != nil {
		return false
	}
	if dl, ok := r.ctx.Deadline(); ok {
		if rem := time.Until(dl); rem <= 0 || rem <= lastRoundDur {
			return false
		}
	}
	return true
}

func (r *calibrationRunner) runCandidateRound(calc fibonacci.Calculator, candidates []int, opts func(int) fibonacci.Options, round int, samples [][]time.Duration, failed []bool) (aborted bool) {
	n := len(candidates)
	for step := 0; step < n; step++ {
		idx := step
		if round%2 == 1 {
			idx = n - 1 - step
		}
		if failed[idx] {
			continue
		}
		if r.ctx.Err() != nil {
			return true
		}
		dur, err := r.runTrial(calc, opts(candidates[idx]))
		if err != nil {
			failed[idx] = true
			if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && r.ctx.Err() != nil {
				return true
			}
			continue
		}
		samples[idx] = append(samples[idx], dur)
	}
	return false
}

func selectBestMedian(candidates []int, samples [][]time.Duration, def int) (best int, bestDur time.Duration) {
	best, bestDur = def, noTiming
	for i, cand := range candidates {
		if len(samples[i]) == 0 {
			continue
		}
		if med := medianDuration(samples[i]); med < bestDur {
			bestDur, best = med, cand
		}
	}
	return best, bestDur
}
