package bench

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
)

// RunConfig captures benchmark parameters passed from internal/cli.
type RunConfig struct {
	Ns          []uint64
	Warmup      int
	Runs        int
	Engine      string
	MemoryMode  string
	Calibrate   bool
	ProfilePath string
	HasCUDA     bool
	Host        HostSignature
}

// CalcSample records one verified worker execution timing and digest metadata.
type CalcSample struct {
	Engine     string
	MemoryMode string
	ComputeMS  float64
	WallMS     float64
	Bitlen     uint64
	NumLimbs   uint64
	SHA256     string
}

// DAGSample records one multi-target dag-list execution timing and plan count.
type DAGSample struct {
	Engine   string
	WallMS   float64
	Verified int
}

// TargetResult summarizes repeated verified runs for a single Fibonacci index N (PRD 5.2).
type TargetResult struct {
	N         uint64      `json:"n"`
	Verified  bool        `json:"verified"`
	ComputeMS MetricStats `json:"compute_ms"`
	WallMS    MetricStats `json:"wall_ms"`
}

// DAGComparison reports Milestone DAG planning efficiency and optional ABBA wall comparison.
type DAGComparison struct {
	Targets      []uint64    `json:"targets"`
	DAGNodes     int         `json:"dag_nodes"`
	MaxLiveNodes int         `json:"max_live_nodes"`
	SavingsPct   float64     `json:"savings_pct"`
	ABBA         *ABBAResult `json:"abba,omitempty"`
}

// Report holds canonical schema_version=1 snake_case JSON benchmark/calibration results (PRD 5.2).
type Report struct {
	SchemaVersion   int            `json:"schema_version"`
	Command         string         `json:"command"`
	Engine          string         `json:"engine,omitempty"`
	MemoryMode      string         `json:"memory_mode,omitempty"`
	Warmup          *int           `json:"warmup,omitempty"`
	Runs            *int           `json:"runs,omitempty"`
	Results         []TargetResult `json:"results,omitempty"`
	DAGComparison   *DAGComparison `json:"dag_comparison,omitempty"`
	Calibrate       bool           `json:"calibrate,omitempty"`
	ProfilePath     string         `json:"profile_path,omitempty"`
	CalibratedAt    string         `json:"calibrated_at,omitempty"`
	TTLDays         *int           `json:"ttl_days,omitempty"`
	HostSignature   *HostSignature `json:"host_signature,omitempty"`
	Thresholds      *Thresholds    `json:"thresholds,omitempty"`
	ABBATours       *int           `json:"abba_tours,omitempty"`
	ConfidenceScore *float64       `json:"confidence_score,omitempty"`
}

// RunnerDeps injects OS-free execution callbacks for calc, dag-list, and calibration probes.
type RunnerDeps struct {
	RunCalc    func(ctx context.Context, n uint64) (CalcSample, error)
	RunDAGList func(ctx context.Context, targets []uint64) (DAGSample, error)
	Probes     CalibrateProbes
	Now        func() time.Time
}

// Run executes target measurements, optional Milestone DAG ABBA comparison, and optional --calibrate.
func Run(ctx context.Context, cfg RunConfig, deps RunnerDeps) (Report, error) {
	if cfg.Runs < 1 {
		return Report{}, fmt.Errorf("invalid --runs: must be >= 1 (got %d)", cfg.Runs)
	}
	if cfg.Warmup < 0 {
		return Report{}, fmt.Errorf("invalid --warmup: must be >= 0 (got %d)", cfg.Warmup)
	}
	if !cfg.Calibrate && len(cfg.Ns) == 0 {
		return Report{}, errors.New("bench requires at least one N target or --calibrate")
	}

	report := Report{
		SchemaVersion: ProfileSchemaVersion,
		Command:       "bench",
	}

	if len(cfg.Ns) > 0 {
		if err := runTargetMeasurements(ctx, cfg, deps, &report); err != nil {
			return Report{}, err
		}
	}

	if cfg.Calibrate {
		if err := applyCalibrationPhase(ctx, cfg, deps, &report); err != nil {
			return Report{}, err
		}
	}

	return report, nil
}

func runTargetMeasurements(ctx context.Context, cfg RunConfig, deps RunnerDeps, report *Report) error {
	if deps.RunCalc == nil {
		return errors.New("bench RunCalc dependency is nil")
	}
	w := cfg.Warmup
	r := cfg.Runs
	report.Warmup = &w
	report.Runs = &r
	report.Results = make([]TargetResult, 0, len(cfg.Ns))

	effEngine := cfg.Engine
	effMemMode := cfg.MemoryMode
	for _, n := range cfg.Ns {
		tr, sampleEngine, sampleMemMode, err := benchSingleTarget(ctx, n, cfg.Warmup, cfg.Runs, deps.RunCalc)
		if err != nil {
			return err
		}
		if sampleEngine != "" {
			effEngine = sampleEngine
		}
		if sampleMemMode != "" {
			effMemMode = sampleMemMode
		}
		report.Results = append(report.Results, tr)
	}
	report.Engine = effEngine
	if effMemMode == "" {
		effMemMode = "ram"
	}
	report.MemoryMode = effMemMode

	if len(cfg.Ns) >= 2 {
		dagCmp, err := compareTargetsWithDAG(ctx, cfg.Ns, cfg.Warmup, deps.RunCalc, deps.RunDAGList)
		if err != nil {
			return err
		}
		report.DAGComparison = dagCmp
	}
	return nil
}

func applyCalibrationPhase(ctx context.Context, cfg RunConfig, deps RunnerDeps, report *Report) error {
	probes := deps.Probes
	if probes.Now == nil {
		probes.Now = deps.Now
	}
	probes.Warmup = cfg.Warmup
	prof, err := Calibrate(ctx, cfg.Host, cfg.HasCUDA, probes)
	if err != nil {
		return err
	}
	if cfg.ProfilePath != "" {
		if sErr := SaveProfileAtomic(cfg.ProfilePath, prof); sErr != nil {
			return sErr
		}
	}

	ttl := prof.TTLDays
	tours := prof.ABBATours
	conf := prof.ConfidenceScore
	hs := prof.HostSignature
	th := prof.Thresholds

	report.Calibrate = true
	report.ProfilePath = cfg.ProfilePath
	report.CalibratedAt = prof.CalibratedAt
	report.TTLDays = &ttl
	report.HostSignature = &hs
	report.Thresholds = &th
	report.ABBATours = &tours
	report.ConfidenceScore = &conf
	return nil
}

func benchSingleTarget(
	ctx context.Context,
	n uint64,
	warmup int,
	runs int,
	runCalc func(context.Context, uint64) (CalcSample, error),
) (res TargetResult, engine, memoryMode string, err error) {
	for w := 0; w < warmup; w++ {
		if _, wErr := runCalc(ctx, n); wErr != nil {
			return TargetResult{}, "", "", fmt.Errorf("warmup N=%d: %w", n, wErr)
		}
	}
	computeSamples := make([]float64, 0, runs)
	wallSamples := make([]float64, 0, runs)
	var first CalcSample
	for r := 0; r < runs; r++ {
		sample, rErr := runCalc(ctx, n)
		if rErr != nil {
			return TargetResult{}, "", "", fmt.Errorf("run %d N=%d: %w", r+1, n, rErr)
		}
		if r == 0 {
			first = sample
		} else if sample.SHA256 != first.SHA256 {
			return TargetResult{}, "", "", fmt.Errorf("non-deterministic SHA256 for N=%d: %s vs %s", n, sample.SHA256, first.SHA256)
		}
		cMS := sample.ComputeMS
		if cMS <= 0 {
			cMS = sample.WallMS
		}
		wMS := sample.WallMS
		if wMS <= 0 {
			wMS = sample.ComputeMS
		}
		computeSamples = append(computeSamples, cMS)
		wallSamples = append(wallSamples, wMS)
	}

	return TargetResult{
		N:         n,
		Verified:  true,
		ComputeMS: ComputeStats(computeSamples).ToMetricStats(),
		WallMS:    ComputeStats(wallSamples).ToMetricStats(),
	}, first.Engine, first.MemoryMode, nil
}

func compareTargetsWithDAG(
	ctx context.Context,
	targets []uint64,
	warmup int,
	runCalc func(context.Context, uint64) (CalcSample, error),
	runDAG func(context.Context, []uint64) (DAGSample, error),
) (*DAGComparison, error) {
	plan, err := dag.BuildPlan(targets)
	if err != nil {
		return nil, fmt.Errorf("dag.BuildPlan for bench targets: %w", err)
	}
	cmp := &DAGComparison{
		Targets:      plan.Requested,
		DAGNodes:     len(plan.Nodes),
		MaxLiveNodes: plan.MaxLiveNodes,
		SavingsPct:   plan.SavingsPct,
	}
	if runDAG == nil || runCalc == nil {
		return cmp, nil
	}

	runInd := func(c context.Context) (float64, error) {
		var total float64
		for _, n := range targets {
			s, sErr := runCalc(c, n)
			if sErr != nil {
				return 0, sErr
			}
			total += s.WallMS
		}
		return total, nil
	}
	runDagFn := func(c context.Context) (float64, error) {
		ds, dErr := runDAG(c, targets)
		if dErr != nil {
			return 0, dErr
		}
		if ds.Verified != len(targets) {
			return 0, fmt.Errorf("dag-list verified %d items, want %d", ds.Verified, len(targets))
		}
		return ds.WallMS, nil
	}
	if wErr := runWarmups(ctx, warmup, runDagFn); wErr != nil {
		return nil, wErr
	}
	seq, aS, bS, rErr := RunABBA(ctx, ABBARounds, runInd, runDagFn)
	if rErr != nil {
		return nil, rErr
	}
	abba := CompareABBA("independent_calc", string(protocol.ModeDagList), seq, aS, bS)
	cmp.ABBA = &abba
	return cmp, nil
}
