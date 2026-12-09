package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibGPU/internal/protocol"
)

type benchDeps struct {
	resolveWorkerBin     func(target, engine string) (string, error)
	resolveCUDASourceDir func() (string, error)
	resolveFibCPU        func(explicit string) (string, error)
	runBench             func(ctx context.Context, cfg bench.Config, deps bench.Deps) (bench.Result, error)
	newClient            func(colabConfig string) *colab.Client
	preflight            func(ctx context.Context) error
	deployBinary         func(ctx context.Context, client *colab.Client, opts colab.DeployOptions) (colab.DeployResult, error)
	deployRemoteBuild    func(ctx context.Context, client *colab.Client, opts colab.RemoteBuildOptions) (colab.DeployResult, error)
	startLocalWorker     func(ctx context.Context, bin string, args []string) (bench.WorkerProcess, error)
	primeSource          io.Reader
	crossCheckFn         func(ctx context.Context, n uint64) (string, error)
}

func defaultBenchDeps() benchDeps {
	return benchDeps{
		resolveWorkerBin:     resolveLocalWorkerBin,
		resolveCUDASourceDir: resolveLocalCUDASourceDir,
		resolveFibCPU:        oracle.ResolveFibCPUBin,
		runBench:             bench.Run,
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
	if code, msg := validateBenchPreconditions(cfg); code != ExitOK {
		RenderError(streams.Err, msg)
		return code
	}

	workerBin, cudaSourceDir, fibcpuBin, err := resolveBenchBinaries(cfg, deps)
	if err != nil {
		RenderError(streams.Err, err.Error())
		return ExitInfra
	}

	acc := resolveBenchAccelerator(cfg)

	bCfg := bench.Config{
		Target:         cfg.Target,
		Engine:         cfg.EffectiveEngine,
		Accelerator:    acc,
		HighMem:        cfg.HighMem,
		Session:        cfg.Session,
		Keep:           cfg.Keep,
		Threads:        cfg.Threads,
		AllowSlowFP64:  cfg.AllowSlowFP64,
		RemoteBuild:    cfg.RemoteBuild,
		Timeout:        cfg.Timeout,
		Warmup:         cfg.Warmup,
		Runs:           cfg.Runs,
		OutPath:        cfg.Out,
		JSON:           cfg.JSON,
		Quiet:          cfg.Quiet,
		FibCPUBin:      fibcpuBin,
		NoFibCPU:       cfg.NoFibCPU,
		ColabConfig:    cfg.ColabConfig,
		LocalWorkerBin: workerBin,
		CUDASourceDir:  cudaSourceDir,
		ErrOut:         streams.Err,
		Ns:             cfg.Ns,
	}

	bDeps := buildBenchDeps(cfg, deps, fibcpuBin)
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

func validateBenchPreconditions(cfg BenchConfig) (code int, msg string) {
	if cfg.Target == TargetColab && cfg.EffectiveEngine == EngineCUDACuFFT && !cfg.AllowSlowFP64 && isSlowFP64Accelerator(cfg.Accelerator) {
		return ExitUsage, fmt.Sprintf("cuda-cufft on %s requires --allow-slow-fp64 (use cuda-ntt for native speed)", cfg.Accelerator)
	}
	if cfg.RemoteBuild && (cfg.Target != TargetColab || cfg.EffectiveEngine == EngineCPUFlint) {
		return ExitUsage, "--remote-build requires --target colab and a CUDA engine"
	}
	if cfg.EffectiveEngine != EngineCPUFlint && cfg.EffectiveEngine != EngineCUDACuFFT && cfg.EffectiveEngine != EngineCUDANTT {
		return ExitInfra, fmt.Sprintf("unsupported bench engine %s", cfg.EffectiveEngine)
	}
	return ExitOK, ""
}

func resolveBenchAccelerator(cfg BenchConfig) string {
	if cfg.Target == TargetLocal {
		return TargetLocal
	}
	if cfg.Accelerator == "" {
		return AccelCPU
	}
	return cfg.Accelerator
}

func resolveBenchBinaries(cfg BenchConfig, deps benchDeps) (workerBin, cudaSourceDir, fibcpuBin string, err error) {
	if cfg.Target == TargetColab && cfg.RemoteBuild {
		resolveSource := deps.resolveCUDASourceDir
		if resolveSource == nil {
			resolveSource = resolveLocalCUDASourceDir
		}
		cudaSourceDir, err = resolveSource()
		if err != nil {
			return "", "", "", err
		}
	} else {
		resolveWorker := deps.resolveWorkerBin
		if resolveWorker == nil {
			resolveWorker = resolveLocalWorkerBin
		}
		workerBin, err = resolveWorker(cfg.Target, cfg.EffectiveEngine)
		if err != nil {
			return "", "", "", err
		}
	}

	fibcpuBin = cfg.FibCPUBin
	if !cfg.NoFibCPU && deps.crossCheckFn == nil && hasBenchNWithinFibCPULimit(cfg.Ns) {
		resolveFG := deps.resolveFibCPU
		if resolveFG == nil {
			resolveFG = oracle.ResolveFibCPUBin
		}
		fibcpuBin, err = resolveFG(cfg.FibCPUBin)
		if err != nil {
			return "", "", "", err
		}
	}
	return workerBin, cudaSourceDir, fibcpuBin, nil
}

func hasBenchNWithinFibCPULimit(ns []uint64) bool {
	for _, n := range ns {
		if n <= oracle.MaxFibCPUParityN {
			return true
		}
	}
	return false
}

func allBenchNsWithinFibCPULimit(ns []uint64) bool {
	if len(ns) == 0 {
		return false
	}
	for _, n := range ns {
		if n > oracle.MaxFibCPUParityN {
			return false
		}
	}
	return true
}

func buildBenchDeps(cfg BenchConfig, deps benchDeps, fibcpuBin string) bench.Deps {
	crossCheckFn := deps.crossCheckFn
	if !cfg.NoFibCPU && crossCheckFn == nil && fibcpuBin != "" && allBenchNsWithinFibCPULimit(cfg.Ns) {
		adapter := oracle.FibCPUAdapter{}
		crossCheckFn = newMemoizedCrossCheck(func(ctx context.Context, n uint64) (string, error) {
			return adapter.ComputeFIBCSHA256(ctx, fibcpuBin, n)
		})
	}
	bDeps := bench.Deps{
		Preflight:         deps.preflight,
		DeployBinary:      deps.deployBinary,
		DeployRemoteBuild: deps.deployRemoteBuild,
		StartLocalWorker:  deps.startLocalWorker,
		PrimeSource:       deps.primeSource,
		CrossCheckFn:      crossCheckFn,
	}
	if bDeps.StartLocalWorker == nil {
		bDeps.StartLocalWorker = startLocalBenchWorker
	}
	if cfg.Target == TargetColab && deps.newClient != nil {
		bDeps.Client = deps.newClient(cfg.ColabConfig)
	}
	return bDeps
}

func newMemoizedCrossCheck(fn func(ctx context.Context, n uint64) (string, error)) func(ctx context.Context, n uint64) (string, error) {
	var mu sync.Mutex
	cache := make(map[uint64]string)
	return func(ctx context.Context, n uint64) (string, error) {
		mu.Lock()
		cached, ok := cache[n]
		mu.Unlock()
		if ok {
			return cached, nil
		}
		digits, err := fn(ctx, n)
		if err != nil {
			return "", err
		}
		mu.Lock()
		cache[n] = digits
		mu.Unlock()
		return digits, nil
	}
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
