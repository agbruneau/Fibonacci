package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/agbruneau/Fibonacci/FibAccel/internal/bench"
	"github.com/agbruneau/Fibonacci/FibAccel/internal/colab"
	"github.com/agbruneau/Fibonacci/FibAccel/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibAccel/internal/protocol"
)

type benchDeps struct {
	resolveWorkerBin func(engine string) (string, error)
	resolveFibGo     func(explicit string) (string, error)
	runBench         func(ctx context.Context, cfg bench.Config, deps bench.Deps) (bench.Result, error)
	newClient        func(colabConfig string) *colab.Client
	preflight        func(ctx context.Context) error
	deployBinary     func(ctx context.Context, client *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error)
	startLocalWorker func(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error)
	primeSource      io.Reader
	crossCheckFn     func(ctx context.Context, n uint64) (string, error)
}

func defaultBenchDeps() benchDeps {
	return benchDeps{
		resolveWorkerBin: resolveLocalWorkerBin,
		resolveFibGo:     oracle.ResolveFibGoBin,
		runBench:         bench.Run,
		newClient: func(colabConfig string) *colab.Client {
			return colab.NewClient(colab.NewDefaultRunner(), colabConfig)
		},
		startLocalWorker: startLocalBenchWorker,
	}
}

func benchSubcommand(ctx context.Context, cfg BenchConfig, streams IO) int {
	return benchWithDeps(ctx, cfg, streams, defaultBenchDeps())
}

func benchWithDeps(ctx context.Context, cfg BenchConfig, streams IO, deps benchDeps) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		RenderError(streams.Err, ctx.Err().Error())
		return ExitTimeoutOrCanceled
	}
	if cfg.EffectiveEngine == EngineAutoGPU {
		RenderError(streams.Err, fmt.Sprintf("GPU engines are not yet available in J0 (target=%s, accelerator=%s)", cfg.Target, cfg.Accelerator))
		return ExitInfra
	}
	if cfg.EffectiveEngine != EngineCPUFlint {
		RenderError(streams.Err, fmt.Sprintf("bench engine %s requires GPU worker (not yet available in J0)", cfg.EffectiveEngine))
		return ExitInfra
	}

	workerBin, fibgoBin, err := resolveBenchBinaries(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return ExitInfra
	}

	acc := cfg.Accelerator
	if cfg.Target == TargetLocal || acc == "" {
		acc = TargetLocal
		if cfg.Target == TargetColab {
			acc = AccelCPU
		}
	}

	bCfg := bench.Config{
		Target:         cfg.Target,
		Engine:         cfg.EffectiveEngine,
		Accelerator:    acc,
		HighMem:        cfg.HighMem,
		Session:        cfg.Session,
		Keep:           cfg.Keep,
		Threads:        cfg.Threads,
		Timeout:        cfg.Timeout,
		Warmup:         cfg.Warmup,
		Runs:           cfg.Runs,
		OutPath:        cfg.Out,
		JSON:           cfg.JSON,
		Quiet:          cfg.Quiet,
		FibGoBin:       fibgoBin,
		NoFibGo:        cfg.NoFibGo,
		ColabConfig:    cfg.ColabConfig,
		LocalWorkerBin: workerBin,
		ErrOut:         streams.Err,
		Ns:             cfg.Ns,
	}

	bDeps := buildBenchDeps(cfg, deps)
	runner := deps.runBench
	if runner == nil {
		runner = bench.Run
	}
	res, err := runner(ctx, bCfg, bDeps)
	if err != nil {
		code := mapBenchError(ctx, err)
		RenderError(streams.Err, err.Error())
		return code
	}

	cliRes := toCLIBenchResult(res)
	if wErr := RenderBench(streams.Out, cliRes, cfg.JSON); wErr != nil {
		RenderError(streams.Err, wErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func resolveBenchBinaries(cfg BenchConfig, deps benchDeps) (workerBin, fibgoBin string, err error) {
	resolveWorker := deps.resolveWorkerBin
	if resolveWorker == nil {
		resolveWorker = resolveLocalWorkerBin
	}
	workerBin, err = resolveWorker(cfg.EffectiveEngine)
	if err != nil {
		return "", "", err
	}

	fibgoBin = cfg.FibGoBin
	if !cfg.NoFibGo && deps.crossCheckFn == nil {
		resolveFG := deps.resolveFibGo
		if resolveFG == nil {
			resolveFG = oracle.ResolveFibGoBin
		}
		fibgoBin, err = resolveFG(cfg.FibGoBin)
		if err != nil {
			return "", "", err
		}
	}
	return workerBin, fibgoBin, nil
}

func buildBenchDeps(cfg BenchConfig, deps benchDeps) bench.Deps {
	bDeps := bench.Deps{
		Preflight:        deps.preflight,
		DeployBinary:     deps.deployBinary,
		StartLocalWorker: deps.startLocalWorker,
		PrimeSource:      deps.primeSource,
		CrossCheckFn:     deps.crossCheckFn,
	}
	if bDeps.StartLocalWorker == nil {
		bDeps.StartLocalWorker = startLocalBenchWorker
	}
	if cfg.Target == TargetColab && deps.newClient != nil {
		bDeps.Client = deps.newClient(cfg.ColabConfig)
	}
	return bDeps
}

func startLocalBenchWorker(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error) {
	return startOSWorker(ctx, bin, args)
}

func mapBenchError(ctx context.Context, err error) int {
	if (ctx != nil && ctx.Err() != nil) ||
		errors.Is(err, bench.ErrTimeoutOrCanceled) ||
		errors.Is(err, colab.ErrTimeout) ||
		errors.Is(err, colab.ErrCanceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) {
		return ExitTimeoutOrCanceled
	}
	if errors.Is(err, bench.ErrUsage) || errors.Is(err, colab.ErrInvalidCommand) {
		return ExitUsage
	}
	if errors.Is(err, bench.ErrVerify) ||
		errors.Is(err, protocol.ErrVerifyMismatch) ||
		errors.Is(err, protocol.ErrProtocolViolation) {
		return ExitVerifyFailed
	}
	return ExitInfra
}

func toCLIBenchResult(res bench.Result) BenchResult {
	entries := make([]BenchEntry, len(res.Results))
	for i, e := range res.Results {
		entries[i] = BenchEntry{
			N:        e.N,
			Verified: e.Verified,
			ComputeMS: BenchStats{
				Min:    e.ComputeMS.Min,
				Median: e.ComputeMS.Median,
				P95:    e.ComputeMS.P95,
				Max:    e.ComputeMS.Max,
			},
			WallMS: BenchStats{
				Min:    e.WallMS.Min,
				Median: e.WallMS.Median,
				P95:    e.WallMS.P95,
				Max:    e.WallMS.Max,
			},
		}
	}
	return BenchResult{
		SchemaVersion: res.SchemaVersion,
		Engine:        res.Engine,
		Target:        res.Target,
		Accelerator:   res.Accelerator,
		Warmup:        res.Warmup,
		Runs:          res.Runs,
		CUBefore:      res.CUBefore,
		CUAfter:       res.CUAfter,
		CUDelta:       res.CUDelta,
		Results:       entries,
	}
}
