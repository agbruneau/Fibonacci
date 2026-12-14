package bench

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ABBARounds defines the mandatory 3-tour [A,B,B,A] x 3 sequence per pair.
const ABBARounds = 3

// CalibrateProbes injects worker execution callbacks from internal/cli without importing sysinfo.
type CalibrateProbes struct {
	MeasureCPU  func(ctx context.Context, n uint64, toom3Limbs, nttLimbs int) (float64, error)
	MeasureCUDA func(ctx context.Context, n uint64) (float64, error)
	Warmup      int
	Now         func() time.Time
}

// RunABBA executes rounds iterations of the symmetric [A, B, B, A] schedule.
func RunABBA(
	ctx context.Context,
	rounds int,
	runA func(context.Context) (float64, error),
	runB func(context.Context) (float64, error),
) (sequence []string, samplesA, samplesB []float64, err error) {
	if rounds < 1 {
		return nil, nil, nil, fmt.Errorf("ABBA rounds must be >= 1 (got %d)", rounds)
	}
	if runA == nil || runB == nil {
		return nil, nil, nil, errors.New("RunABBA requires non-nil A and B callbacks")
	}

	sequence = make([]string, 0, rounds*4)
	samplesA = make([]float64, 0, rounds*2)
	samplesB = make([]float64, 0, rounds*2)

	pattern := [4]string{"A", "B", "B", "A"}
	for r := 0; r < rounds; r++ {
		for _, turn := range pattern {
			if err := ctx.Err(); err != nil {
				return nil, nil, nil, err
			}
			sequence = append(sequence, turn)
			if turn == "A" {
				ms, mErr := runA(ctx)
				if mErr != nil {
					return nil, nil, nil, mErr
				}
				samplesA = append(samplesA, ms)
			} else {
				ms, mErr := runB(ctx)
				if mErr != nil {
					return nil, nil, nil, mErr
				}
				samplesB = append(samplesB, ms)
			}
		}
	}
	return sequence, samplesA, samplesB, nil
}

// Calibrate runs 3-round ABBA sweeps to tune toom3_limbs, ntt_limbs_24t, and auto_cuda_min_n within hard bounds.
func Calibrate(ctx context.Context, host HostSignature, hasCUDA bool, probes CalibrateProbes) (Profile, error) {
	if probes.MeasureCPU == nil {
		return Profile{}, errors.New("Calibrate requires MeasureCPU probe")
	}
	nowFn := probes.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	now := nowFn().UTC()
	prof := DefaultProfile(host, now)

	bestToom3, toomResults, err := calibrateToom3(ctx, probes)
	if err != nil {
		return Profile{}, err
	}
	bestNTT, nttResults, err := calibrateNTT(ctx, bestToom3, probes)
	if err != nil {
		return Profile{}, err
	}

	var allResults []ABBAResult
	allResults = append(allResults, toomResults...)
	allResults = append(allResults, nttResults...)

	bestCUDA := DefaultAutoCUDAMinN
	if hasCUDA && probes.MeasureCUDA != nil {
		var cudaResults []ABBAResult
		bestCUDA, cudaResults, err = calibrateAutoCUDA(ctx, bestToom3, bestNTT, probes)
		if err != nil {
			return Profile{}, err
		}
		allResults = append(allResults, cudaResults...)
	}

	cCUDA, cToom3, cNTT := ClampThresholds(bestCUDA, bestToom3, bestNTT)
	prof.Thresholds = Thresholds{
		AutoCUDAMinN: cCUDA,
		Toom3Limbs:   cToom3,
		NTTLimbs24T:  cNTT,
	}
	prof.ABBATours = ABBARounds
	prof.ConfidenceScore = aggregateConfidence(allResults)
	return prof, nil
}

// CalibrateABBA executes Calibrate and atomically writes the resulting profile to profilePath (or ~/.fibcpugpu_calibration.json).
func CalibrateABBA(ctx context.Context, host HostSignature, profilePath string, hasCUDA bool, probes CalibrateProbes) (Profile, error) {
	prof, err := Calibrate(ctx, host, hasCUDA, probes)
	if err != nil {
		return Profile{}, err
	}
	target := profilePath
	if target == "" {
		target, err = DefaultProfilePath()
		if err != nil {
			return Profile{}, err
		}
	}
	if sErr := SaveProfileAtomic(target, prof); sErr != nil {
		return Profile{}, sErr
	}
	return prof, nil
}

func aggregateConfidence(results []ABBAResult) float64 {
	if len(results) == 0 {
		return 0
	}
	var sum float64
	for i := range results {
		sum += results[i].ConfidenceScore
	}
	return round4(clamp01(sum / float64(len(results))))
}

func runWarmups(ctx context.Context, count int, fn func(context.Context) (float64, error)) error {
	for i := 0; i < count; i++ {
		if _, err := fn(ctx); err != nil {
			return err
		}
	}
	return nil
}

func calibrateToom3(ctx context.Context, probes CalibrateProbes) (int, []ABBAResult, error) {
	const testN uint64 = 200_000
	candidates := []int{256, 512, 768}
	best := DefaultToom3Limbs
	results := make([]ABBAResult, 0, len(candidates))

	for _, cand := range candidates {
		curBest := best
		runA := func(c context.Context) (float64, error) {
			return probes.MeasureCPU(c, testN, curBest, DefaultNTTLimbs24T)
		}
		runB := func(c context.Context) (float64, error) {
			return probes.MeasureCPU(c, testN, cand, DefaultNTTLimbs24T)
		}
		if wErr := runWarmups(ctx, probes.Warmup, runA); wErr != nil {
			return 0, nil, wErr
		}
		if wErr := runWarmups(ctx, probes.Warmup, runB); wErr != nil {
			return 0, nil, wErr
		}
		seq, aS, bS, rErr := RunABBA(ctx, ABBARounds, runA, runB)
		if rErr != nil {
			return 0, nil, rErr
		}
		labelA := fmt.Sprintf("toom3_%d", curBest)
		labelB := fmt.Sprintf("toom3_%d", cand)
		res := CompareABBA(labelA, labelB, seq, aS, bS)
		results = append(results, res)
		if res.Winner == labelB {
			best = cand
		}
	}
	return best, results, nil
}

func calibrateNTT(ctx context.Context, toom3 int, probes CalibrateProbes) (int, []ABBAResult, error) {
	const testN uint64 = 2_000_000
	candidates := []int{4096, 16384}
	best := DefaultNTTLimbs24T
	results := make([]ABBAResult, 0, len(candidates))

	for _, cand := range candidates {
		curBest := best
		runA := func(c context.Context) (float64, error) {
			return probes.MeasureCPU(c, testN, toom3, curBest)
		}
		runB := func(c context.Context) (float64, error) {
			return probes.MeasureCPU(c, testN, toom3, cand)
		}
		if wErr := runWarmups(ctx, probes.Warmup, runA); wErr != nil {
			return 0, nil, wErr
		}
		if wErr := runWarmups(ctx, probes.Warmup, runB); wErr != nil {
			return 0, nil, wErr
		}
		seq, aS, bS, rErr := RunABBA(ctx, ABBARounds, runA, runB)
		if rErr != nil {
			return 0, nil, rErr
		}
		labelA := fmt.Sprintf("ntt_%d", curBest)
		labelB := fmt.Sprintf("ntt_%d", cand)
		res := CompareABBA(labelA, labelB, seq, aS, bS)
		results = append(results, res)
		if res.Winner == labelB {
			best = cand
		}
	}
	return best, results, nil
}

func calibrateAutoCUDA(ctx context.Context, toom3, ntt int, probes CalibrateProbes) (uint64, []ABBAResult, error) {
	points := []uint64{10_000_000, 50_000_000, 100_000_000, 250_000_000}
	results := make([]ABBAResult, 0, len(points))

	for _, n := range points {
		runCPU := func(c context.Context) (float64, error) {
			return probes.MeasureCPU(c, n, toom3, ntt)
		}
		runCUDA := func(c context.Context) (float64, error) {
			return probes.MeasureCUDA(c, n)
		}
		if wErr := runWarmups(ctx, probes.Warmup, runCPU); wErr != nil {
			return 0, nil, wErr
		}
		if wErr := runWarmups(ctx, probes.Warmup, runCUDA); wErr != nil {
			return 0, nil, wErr
		}
		seq, cpuS, cudaS, rErr := RunABBA(ctx, ABBARounds, runCPU, runCUDA)
		if rErr != nil {
			return 0, nil, rErr
		}
		labelA := fmt.Sprintf("cpu_%d", n)
		labelB := fmt.Sprintf("cuda_%d", n)
		res := CompareABBA(labelA, labelB, seq, cpuS, cudaS)
		results = append(results, res)
		if res.Winner == labelB {
			return n, results, nil
		}
	}
	return MaxAutoCUDAMinN, results, nil
}
