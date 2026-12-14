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
	Calibrate   bool
	ProfilePath string
	HasCUDA     bool
	Host        HostSignature
}

// CalcSample records one verified worker execution timing and digest metadata.
type CalcSample struct {
	Engine    string
	ComputeMS float64
	WallMS    float64
	Bitlen    uint64
	NumLimbs  uint64
	SHA256    string
}

// DAGSample records one multi-target dag-list execution timing and plan count.
type DAGSample struct {
	Engine   string
	WallMS   float64
	Verified int
}

// TargetResult summarizes repeated runs for a single Fibonacci index N.
type TargetResult struct {
	N                   uint64      `json:"n"`
	Engine              string      `json:"engine"`
	Mode                string      `json:"mode"`
	Warmup              int         `json:"warmup"`
	Runs                int         `json:"runs"`
	SamplesMS           []float64   `json:"samples_ms"`
	Stats               SampleStats `json:"stats"`
	Bitlen              uint64      `json:"bitlen"`
	NumLimbs            uint64      `json:"num_limbs"`
	SHA256              string      `json:"sha256"`
	ThroughputTermsPerS float64     `json:"throughput_terms_per_s"`
}

// DAGComparison reports Milestone DAG planning efficiency and optional ABBA wall comparison.
type DAGComparison struct {
	Targets      []uint64    `json:"targets"`
	DAGNodes     int         `json:"dag_nodes"`
	MaxLiveNodes int         `json:"max_live_nodes"`
	SavingsPct   float64     `json:"savings_pct"`
	ABBA         *ABBAResult `json:"abba,omitempty"`
}

// Report holds canonical schema_version=1 snake_case JSON benchmark results.
type Report struct {
	SchemaVersion int            `json:"schema_version"`
	Command       string         `json:"command"`
	Engine        string         `json:"engine"`
	Host          HostSignature  `json:"host"`
	Warmup        int            `json:"warmup"`
	Runs          int            `json:"runs"`
	Targets       []TargetResult `json:"targets"`
	DAGComparison *DAGComparison `json:"dag_comparison,omitempty"`
	Profile       *Profile       `json:"profile,omitempty"`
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
		Engine:        cfg.Engine,
		Host:          cfg.Host,
		Warmup:        cfg.Warmup,
		Runs:          cfg.Runs,
		Targets:       make([]TargetResult, 0, len(cfg.Ns)),
	}

	if len(cfg.Ns) > 0 {
		if err := runTargetMeasurements(ctx, cfg, deps, &report); err != nil {
			return Report{}, err
		}
	}

	if cfg.Calibrate {
		prof, err := runCalibrationPhase(ctx, cfg, deps)
		if err != nil {
			return Report{}, err
		}
		report.Profile = &prof
	}

	return report, nil
}

func runTargetMeasurements(ctx context.Context, cfg RunConfig, deps RunnerDeps, report *Report) error {
	if deps.RunCalc == nil {
		return errors.New("bench RunCalc dependency is nil")
	}
	for _, n := range cfg.Ns {
		tr, err := benchSingleTarget(ctx, n, cfg.Warmup, cfg.Runs, deps.RunCalc)
		if err != nil {
			return err
		}
		report.Targets = append(report.Targets, tr)
	}
	if len(cfg.Ns) >= 2 {
		dagCmp, err := compareTargetsWithDAG(ctx, cfg.Ns, cfg.Warmup, deps.RunCalc, deps.RunDAGList)
		if err != nil {
			return err
		}
		report.DAGComparison = dagCmp
	}
	return nil
}

func runCalibrationPhase(ctx context.Context, cfg RunConfig, deps RunnerDeps) (Profile, error) {
	probes := deps.Probes
	if probes.Now == nil {
		probes.Now = deps.Now
	}
	probes.Warmup = cfg.Warmup
	prof, err := Calibrate(ctx, cfg.Host, cfg.HasCUDA, probes)
	if err != nil {
		return Profile{}, err
	}
	if cfg.ProfilePath != "" {
		if sErr := SaveProfileAtomic(cfg.ProfilePath, prof); sErr != nil {
			return Profile{}, sErr
		}
	}
	return prof, nil
}

func benchSingleTarget(
	ctx context.Context,
	n uint64,
	warmup int,
	runs int,
	runCalc func(context.Context, uint64) (CalcSample, error),
) (TargetResult, error) {
	for w := 0; w < warmup; w++ {
		if _, err := runCalc(ctx, n); err != nil {
			return TargetResult{}, fmt.Errorf("warmup N=%d: %w", n, err)
		}
	}
	samples := make([]float64, 0, runs)
	var first CalcSample
	for r := 0; r < runs; r++ {
		sample, err := runCalc(ctx, n)
		if err != nil {
			return TargetResult{}, fmt.Errorf("run %d N=%d: %w", r+1, n, err)
		}
		if r == 0 {
			first = sample
		} else if sample.SHA256 != first.SHA256 {
			return TargetResult{}, fmt.Errorf("non-deterministic SHA256 for N=%d: %s vs %s", n, sample.SHA256, first.SHA256)
		}
		ms := sample.WallMS
		if ms <= 0 {
			ms = sample.ComputeMS
		}
		samples = append(samples, ms)
	}
	stats := ComputeStats(samples)
	var tps float64
	if stats.MedianMS > 0 {
		tps = 1000.0 / stats.MedianMS
	}
	return TargetResult{
		N:                   n,
		Engine:              first.Engine,
		Mode:                string(protocol.ModeCalc),
		Warmup:              warmup,
		Runs:                runs,
		SamplesMS:           samples,
		Stats:               stats,
		Bitlen:              first.Bitlen,
		NumLimbs:            first.NumLimbs,
		SHA256:              first.SHA256,
		ThroughputTermsPerS: tps,
	}, nil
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
