package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

type benchExecError struct {
	code int
	err  error
}

func (e *benchExecError) Error() string {
	return e.err.Error()
}

func (e *benchExecError) Unwrap() error {
	return e.err
}

func hostSignatureFromSysinfo(host sysinfo.HostInfo) bench.HostSignature {
	cpuModel := strings.TrimSpace(host.CPUModel)
	if cpuModel == "" {
		cpuModel = "unknown-cpu"
	}
	return bench.HostSignature{
		OS:        host.OS,
		Arch:      runtime.GOARCH,
		CPUModel:  cpuModel,
		CPUCores:  host.CPUCores,
		GPUName:   host.GPUName,
		VRAMBytes: host.VRAMTotalBytes,
	}
}

func loadCalibratedProfile(host sysinfo.HostInfo) (bench.Profile, bool) {
	profPath, err := bench.DefaultProfilePath()
	if err != nil || profPath == "" {
		return bench.Profile{}, false
	}
	prof, ok, lErr := bench.LoadProfile(profPath, hostSignatureFromSysinfo(host), time.Now().UTC())
	if lErr != nil || !ok {
		return bench.Profile{}, false
	}
	return prof, true
}

func appendCPUThresholdArgs(args []string, engine string, prof bench.Profile, hasProf bool) []string {
	if engine != EngineCPU || !hasProf {
		return args
	}
	if prof.Thresholds.Toom3Limbs > 0 {
		args = append(args, "--toom3-limbs", strconv.Itoa(prof.Thresholds.Toom3Limbs))
	}
	if prof.Thresholds.NTTLimbs24T > 0 {
		args = append(args, "--ntt-limbs", strconv.Itoa(prof.Thresholds.NTTLimbs24T))
	}
	return args
}

func runBench(ctx context.Context, cfg BenchConfig, stdout, stderr io.Writer) int {
	host := sysinfo.ProbeForPaths(ctx, cfg.Out, cfg.SpillDir)
	deps := defaultWorkerDeps(ctx)
	prof, hasProf := loadCalibratedProfile(host)
	if hasProf {
		deps.autoCUDAMinN = prof.Thresholds.AutoCUDAMinN
	}

	cudaReady := cudaRuntimeReady(ctx, deps)
	if cfg.Engine == EngineCUDA && !cudaReady {
		RenderError(stderr, "CUDA runtime unavailable for --engine cuda")
		return ExitInfra
	}

	profilePath, pCode := resolveBenchProfilePath(cfg, stderr)
	if pCode != ExitOK {
		return pCode
	}

	runCfg := bench.RunConfig{
		Ns:          cfg.Ns,
		Warmup:      cfg.Warmup,
		Runs:        cfg.Runs,
		Engine:      cfg.Engine,
		Calibrate:   cfg.Calibrate,
		ProfilePath: profilePath,
		HasCUDA:     cfg.Engine != EngineCPU && cudaReady,
		Host:        hostSignatureFromSysinfo(host),
	}

	report, err := bench.Run(ctx, runCfg, buildBenchRunnerDeps(cfg, deps, prof, hasProf))
	if err != nil {
		RenderError(stderr, err.Error())
		return codeFromBenchErr(ctx, err)
	}
	return emitBenchReport(cfg, &report, stdout, stderr)
}

func resolveBenchProfilePath(cfg BenchConfig, stderr io.Writer) (profilePath string, exitCode int) {
	if !cfg.Calibrate {
		return "", ExitOK
	}
	if cfg.Profile != "" {
		return cfg.Profile, ExitOK
	}
	p, err := bench.DefaultProfilePath()
	if err != nil {
		RenderError(stderr, err.Error())
		return "", ExitInfra
	}
	return p, ExitOK
}

func buildBenchRunnerDeps(cfg BenchConfig, deps workerResolverDeps, prof bench.Profile, hasProf bool) bench.RunnerDeps {
	return bench.RunnerDeps{
		RunCalc: func(c context.Context, n uint64) (bench.CalcSample, error) {
			return executeBenchCalc(c, cfg, deps, prof, hasProf, n, "", 0, 0)
		},
		RunDAGList: func(c context.Context, targets []uint64) (bench.DAGSample, error) {
			return executeBenchDAGList(c, cfg, deps, prof, hasProf, targets)
		},
		Probes: bench.CalibrateProbes{
			MeasureCPU: func(c context.Context, n uint64, toom3Limbs, nttLimbs int) (float64, error) {
				s, sErr := executeBenchCalc(c, cfg, deps, prof, false, n, EngineCPU, toom3Limbs, nttLimbs)
				if sErr != nil {
					return 0, sErr
				}
				return s.WallMS, nil
			},
			MeasureCUDA: func(c context.Context, n uint64) (float64, error) {
				s, sErr := executeBenchCalc(c, cfg, deps, prof, false, n, EngineCUDA, 0, 0)
				if sErr != nil {
					return 0, sErr
				}
				return s.WallMS, nil
			},
			Warmup: cfg.Warmup,
		},
	}
}

func emitBenchReport(cfg BenchConfig, report *bench.Report, stdout, stderr io.Writer) int {
	if cfg.Out != "" {
		if sErr := bench.SaveJSONAtomic(cfg.Out, report); sErr != nil {
			RenderError(stderr, sErr.Error())
			return ExitInfra
		}
	}
	if cfg.JSON {
		if jErr := WriteJSON(stdout, report); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		if tErr := renderBenchText(stdout, report); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func executeBenchCalc(
	ctx context.Context,
	cfg BenchConfig,
	deps workerResolverDeps,
	prof bench.Profile,
	hasProf bool,
	n uint64,
	forceEngine string,
	overrideToom3 int,
	overrideNTT int,
) (bench.CalcSample, error) {
	engine := forceEngine
	if engine == "" {
		engine = resolveEngine(ctx, ActionCalc, cfg.Engine, n, 0, 0, deps)
	}
	spec, memMode, err := resolveBenchWorker(ctx, cfg, deps, engine, n)
	if err != nil {
		return bench.CalcSample{}, err
	}

	calcCfg := CalcConfig{
		CommonConfig: cfg.CommonConfig,
		N:            n,
		Format:       FormatNone,
		Precision:    7,
	}
	args, aErr := buildCalcWorkerArgs(ctx, spec, calcCfg, memMode, "")
	if aErr != nil {
		return bench.CalcSample{}, &benchExecError{code: ExitInfra, err: aErr}
	}
	if engine == EngineCPU {
		effProf := prof
		effHasProf := hasProf
		if overrideToom3 > 0 || overrideNTT > 0 {
			effProf = bench.Profile{
				Thresholds: bench.Thresholds{
					Toom3Limbs:  overrideToom3,
					NTTLimbs24T: overrideNTT,
				},
			}
			effHasProf = true
		}
		args = appendCPUThresholdArgs(args, engine, effProf, effHasProf)
	}

	protoCfg := protocol.Config{
		Mode:           protocol.ModeCalc,
		Targets:        []uint64{n},
		Precision:      7,
		ExpectedEngine: expectedWorkerEngine(engine),
	}
	start := time.Now()
	res, code, runErr := runWorkerModeA(ctx, spec, args, protoCfg, true)
	wallMS := float64(time.Since(start).Microseconds()) / 1000.0
	if code != ExitOK || len(res.Items) != 1 {
		if runErr == nil {
			runErr = fmt.Errorf("worker returned exit=%d items=%d", code, len(res.Items))
		}
		return bench.CalcSample{}, &benchExecError{code: code, err: runErr}
	}
	item := res.Items[0]
	return bench.CalcSample{
		Engine:     res.Engine,
		MemoryMode: memMode,
		ComputeMS:  item.ComputeMS,
		WallMS:     wallMS,
		Bitlen:     item.Bitlen,
		NumLimbs:   item.NumLimbs,
		SHA256:     item.SHA256,
	}, nil
}

func executeBenchDAGList(
	ctx context.Context,
	cfg BenchConfig,
	deps workerResolverDeps,
	prof bench.Profile,
	hasProf bool,
	targets []uint64,
) (bench.DAGSample, error) {
	plan, pErr := dag.BuildPlanWithOptions(targets, true)
	if pErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitUsage, err: pErr}
	}
	uniqueTargets, maxN := extractDAGTargets(plan)
	engine := resolveEngine(ctx, ActionList, cfg.Engine, maxN, 0, 0, deps)
	spec, memMode, err := resolveBenchWorker(ctx, cfg, deps, engine, maxN)
	if err != nil {
		return bench.DAGSample{}, err
	}
	_ = memMode

	planPath, planSHA, wpErr := protocol.WriteDAGPlanFile("", plan)
	if wpErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitInfra, err: wpErr}
	}
	defer protocol.CleanupTempFiles(planPath)

	listCfg := ListConfig{
		CommonConfig:  cfg.CommonConfig,
		Format:        FormatNone,
		Precision:     7,
		PreserveOrder: true,
	}
	workerArgs, wErr := buildListWorkerArgs(ctx, listCfg, spec, planPath, "")
	if wErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitInfra, err: wErr}
	}
	workerArgs = appendCPUThresholdArgs(workerArgs, engine, prof, hasProf)

	protoCfg := protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            uniqueTargets,
		DAGPlan:            &plan,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          7,
		ExpectedEngine:     expectedWorkerEngine(engine),
		PlanPath:           planPath,
	}
	start := time.Now()
	res, code, runErr := runWorkerModeA(ctx, spec, workerArgs, protoCfg, true)
	wallMS := float64(time.Since(start).Microseconds()) / 1000.0
	if code != ExitOK {
		if runErr == nil {
			runErr = fmt.Errorf("dag-list worker returned exit=%d", code)
		}
		return bench.DAGSample{}, &benchExecError{code: code, err: runErr}
	}
	ordered, mErr := mapVerifiedItemsInOutputOrder(plan, res.Items)
	if mErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitVerify, err: mErr}
	}
	return bench.DAGSample{
		Engine:   res.Engine,
		WallMS:   wallMS,
		Verified: len(ordered),
	}, nil
}

func resolveBenchWorker(ctx context.Context, cfg BenchConfig, deps workerResolverDeps, engine string, maxN uint64) (cpuWorkerSpec, string, error) {
	host := sysinfo.ProbeForPaths(ctx, cfg.Out, cfg.SpillDir)
	peakBytes := estimateCalcPeakRAM(maxN)
	availRAM := host.MemAvailableBytes
	runsInWSL := runtime.GOOS == "windows" && (engine == EngineCUDA || cfg.Spill == SpillOn)
	if runsInWSL && host.WSL2MemAvailBytes > 0 {
		availRAM = host.WSL2MemAvailBytes
	}
	memMode, ramErr := sysinfo.SelectRAMPolicy(availRAM, cfg.Spill, peakBytes)
	if ramErr != nil {
		return cpuWorkerSpec{}, "", &benchExecError{code: ExitInfra, err: ramErr}
	}

	if engine == EngineCUDA {
		vramFree := applyVRAMEnvOverride(host.VRAMFreeBytes)
		tier, vErr := sysinfo.SelectVRAMTier(vramFree, maxN)
		if vErr != nil {
			return cpuWorkerSpec{}, "", &benchExecError{code: ExitInfra, err: vErr}
		}
		if tier == sysinfo.VRAMTierCiii {
			ciiiReq := sysinfo.ReqTierGuardBytes(sysinfo.VRAMTierCiii, maxN)
			if vramFree < ciiiReq {
				return cpuWorkerSpec{}, "", &benchExecError{
					code: ExitInfra,
					err: fmt.Errorf(
						"CUDA VRAM insufficient even for C(iii) Bailey fallback (requested_bytes=%d, free_bytes=%d, mem_available_bytes=%d)",
						ciiiReq, vramFree, availRAM,
					),
				}
			}
		}
		spec, sErr := selectCUDAWorkerSpec(ctx, deps)
		if sErr != nil {
			return cpuWorkerSpec{}, "", &benchExecError{code: ExitInfra, err: sErr}
		}
		return spec, memMode, nil
	}

	needWSL := runtime.GOOS == "windows" && (cfg.Spill == SpillOn || memMode == sysinfo.MemoryModeSpillODirect)
	spec, sErr := selectCPUWorkerSpec(ctx, deps, needWSL)
	if sErr != nil {
		return cpuWorkerSpec{}, "", &benchExecError{code: ExitInfra, err: sErr}
	}
	return spec, memMode, nil
}

func expectedWorkerEngine(engine string) string {
	if engine == EngineCUDA {
		return "cuda-3p64"
	}
	return "cpu-c2"
}

func codeFromBenchErr(ctx context.Context, err error) int {
	if ctx != nil && ctx.Err() != nil {
		return ExitCanceled
	}
	var be *benchExecError
	if errors.As(err, &be) && be.code != 0 {
		return be.code
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ExitCanceled
	}
	return ExitInfra
}

func renderBenchText(stdout io.Writer, rep *bench.Report) error {
	for i := range rep.Results {
		tr := &rep.Results[i]
		line := fmt.Sprintf("bench F(%d) [%s/%s]: compute_med=%.2fms wall_med=%.2fms (min=%.2fms p95=%.2fms max=%.2fms)\n",
			tr.N, rep.Engine, rep.MemoryMode, tr.ComputeMS.Median, tr.WallMS.Median, tr.WallMS.Min, tr.WallMS.P95, tr.WallMS.Max)
		if err := writeASCII(stdout, line); err != nil {
			return err
		}
	}
	if rep.DAGComparison != nil {
		line := fmt.Sprintf("dag_comparison: nodes=%d max_live=%d savings=%.2f%%",
			rep.DAGComparison.DAGNodes, rep.DAGComparison.MaxLiveNodes, rep.DAGComparison.SavingsPct)
		if rep.DAGComparison.ABBA != nil {
			line += fmt.Sprintf(" abba_gain=%.2f%% winner=%s", rep.DAGComparison.ABBA.GainPct, rep.DAGComparison.ABBA.Winner)
		}
		if err := writeASCII(stdout, line+"\n"); err != nil {
			return err
		}
	}
	if rep.Thresholds != nil {
		conf := 0.0
		if rep.ConfidenceScore != nil {
			conf = *rep.ConfidenceScore
		}
		line := fmt.Sprintf("calibrated_profile: path=%s auto_cuda_min_n=%d toom3_limbs=%d ntt_limbs_24t=%d confidence=%.4f\n",
			rep.ProfilePath, rep.Thresholds.AutoCUDAMinN, rep.Thresholds.Toom3Limbs, rep.Thresholds.NTTLimbs24T, conf)
		if err := writeASCII(stdout, line); err != nil {
			return err
		}
	}
	return nil
}
