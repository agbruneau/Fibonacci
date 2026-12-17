package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// ColabShardJSON captures a single worker shard slice in --target colab|hybrid JSON output.
type ColabShardJSON struct {
	Pillar    string  `json:"pillar"`
	Start     uint64  `json:"start"`
	End       uint64  `json:"end"`
	Count     uint64  `json:"count"`
	ComputeMS float64 `json:"compute_ms"`
}

// ColabJSON holds the opt-in schema_version=1 "colab" sub-object (omitted under --target local).
type ColabJSON struct {
	Target          string           `json:"target"`
	Accelerator     string           `json:"accelerator,omitempty"`
	Workers         int              `json:"workers,omitempty"`
	Session         string           `json:"session,omitempty"`
	PillarsActive   []string         `json:"pillars_active,omitempty"`
	ColabGPU        string           `json:"colab_gpu,omitempty"`
	ColabCPUWorkers *int             `json:"colab_cpu_workers,omitempty"`
	HighMem         bool             `json:"high_mem"`
	RemoteBuild     bool             `json:"remote_build"`
	VRAMTierRemote  string           `json:"vram_tier_remote,omitempty"`
	CUBefore        float64          `json:"cu_before"`
	CUAfter         float64          `json:"cu_after"`
	CUDelta         float64          `json:"cu_delta"`
	SessionsLeaked  int              `json:"sessions_leaked"`
	Shards          []ColabShardJSON `json:"shards,omitempty"`
}

// BenchJSON wraps bench.Report with the optional "colab" block for Colab runs.
type BenchJSON struct {
	bench.Report
	Colab *ColabJSON `json:"colab,omitempty"`
}

type colabExecDeps struct {
	runner         colab.CommandRunner
	repoRoot       string
	cpuLinuxBin    string
	cudaLinuxBin   string
	workerResolver workerResolverDeps
	localHostProbe func(context.Context, string, string) sysinfo.HostInfo
	localRunner    func(context.Context, bool, cpuWorkerSpec, []string, protocol.Config, bool) (protocol.Result, int, error)
	randomPrimes   io.Reader
}

func defaultColabExecDeps() colabExecDeps {
	root := detectRepoRoot()
	return colabExecDeps{
		repoRoot:       root,
		cpuLinuxBin:    findColabLinuxWorker(root, "fibcpugpu-cpu"),
		cudaLinuxBin:   findColabLinuxWorker(root, "fibcpugpu-cuda"),
		workerResolver: defaultWorkerDeps(context.Background()),
		localHostProbe: sysinfo.ProbeForPaths,
	}
}

func (d colabExecDeps) withDefaults() colabExecDeps {
	if d.repoRoot == "" {
		d.repoRoot = detectRepoRoot()
	}
	if d.cpuLinuxBin == "" {
		d.cpuLinuxBin = findColabLinuxWorker(d.repoRoot, "fibcpugpu-cpu")
	}
	if d.cudaLinuxBin == "" {
		d.cudaLinuxBin = findColabLinuxWorker(d.repoRoot, "fibcpugpu-cuda")
	}
	if d.workerResolver.findBin == nil {
		d.workerResolver = defaultWorkerDeps(context.Background())
	}
	if d.localHostProbe == nil {
		d.localHostProbe = sysinfo.ProbeForPaths
	}
	return d
}

func dispatchColabOrHybridAction(ctx context.Context, cmd Command, stdin io.Reader, stdout, stderr io.Writer) int {
	return dispatchColabOrHybridWithDeps(ctx, cmd, defaultColabExecDeps(), stdin, stdout, stderr)
}

func dispatchColabOrHybridWithDeps(ctx context.Context, cmd Command, deps colabExecDeps, stdin io.Reader, stdout, stderr io.Writer) int {
	deps = deps.withDefaults()
	target := commandTarget(cmd)
	if target == TargetHybrid {
		return dispatchHybridAction(ctx, cmd, deps, stdin, stdout, stderr)
	}
	switch cmd.Action {
	case ActionCalc:
		return runColabCalc(ctx, cmd.Calc, deps, stdout, stderr)
	case ActionList:
		return runColabList(ctx, cmd.List, deps, stdin, stdout, stderr)
	case ActionRange:
		return runColabRangeOrStride(ctx, cmd.Range, false, deps, stdout, stderr)
	case ActionStride:
		return runColabRangeOrStride(ctx, cmd.Stride, true, deps, stdout, stderr)
	case ActionStream:
		return runColabStream(ctx, cmd.Stream, deps, stdout, stderr)
	case ActionBench:
		return runColabBench(ctx, cmd.Bench, deps, stdout, stderr)
	default:
		RenderError(stderr, "invalid colab target action")
		return ExitUsage
	}
}

type colabExecEnv struct {
	client         *colab.Client
	profile        colab.BudgetProfile
	guard          *colab.ClusterGuard
	breaker        *colab.WallClockBreaker
	monCtx         context.Context
	stopBreaker    func()
	beforeUsage    colab.UsageInfo
	primarySession string
	sessionNames   []string
	workerBinPath  string
	useCUDA        bool
	highMem        bool
	remoteBuilt    bool
	vramTierRemote string
	keep           bool
	resolvedAccel  string
	workers        int
	finalized      bool
}

func prepareColabPureEnv(
	ctx context.Context,
	cmd Command,
	common CommonConfig,
	maxN, streamCount uint64,
	deps colabExecDeps,
	stderr io.Writer,
) (env *colabExecEnv, code int) {
	client := colab.NewClient(deps.runner, common.Colab.ColabConfig)
	usage, uErr := client.Usage(ctx)
	if uErr != nil {
		RenderError(stderr, uErr.Error())
		return nil, mapColabErrToExit(uErr)
	}
	profile, pErr := resolvePureColabProfile(cmd, common, maxN, streamCount, usage.RatePerHour)
	if pErr != nil {
		RenderError(stderr, pErr.Error())
		return nil, mapColabErrToExit(pErr)
	}
	effHighMem, warn, hmErr := colab.ResolveHighMemPolicy(profile.ResolvedAccelerator, colabActionName(cmd.Action), maxN, common.Colab.HighMem)
	if hmErr != nil {
		RenderError(stderr, hmErr.Error())
		return nil, ExitInfra
	}
	if warn != "" {
		RenderWarning(stderr, warn)
	}
	if bErr := colab.CheckPreflightBudget(usage, profile); bErr != nil {
		RenderError(stderr, bErr.Error())
		return nil, ExitInfra
	}
	useCUDA, binCode := selectColabPureWorkerMode(cmd, common, profile.ResolvedAccelerator, deps, stderr)
	if binCode != ExitOK {
		return nil, binCode
	}
	return provisionPureColabWorker(ctx, cmd, common, client, usage, profile, effHighMem, useCUDA, maxN, deps, stderr)
}

func resolvePureColabProfile(cmd Command, common CommonConfig, maxN, streamCount uint64, cuRate float64) (colab.BudgetProfile, error) {
	accel := common.Colab.Accelerator
	if !common.Colab.AcceleratorSet || accel == "" {
		accel = colab.AccelAuto
	}
	workers := common.Colab.Workers
	if !common.Colab.WorkersSet {
		workers = 1
	}
	effAccel := accel
	if effAccel == colab.AccelAuto {
		effAccel = colab.ResolveAutoAccelerator(colabActionName(cmd.Action), common.Engine, maxN, streamCount)
	}
	isGPU := colab.IsGPUAccelerator(effAccel)
	return colab.ResolveBudgetProfile(colab.BudgetOptions{
		HybridMode:    false,
		CommandKind:   colabActionName(cmd.Action),
		Engine:        common.Engine,
		MaxN:          maxN,
		StreamCount:   streamCount,
		Accelerator:   accel,
		Workers:       workers,
		HighMem:       common.Colab.HighMem,
		MaxCU:         common.Colab.MaxCU,
		MaxCUSet:      common.Colab.MaxCUSet,
		TComputeEstS:  estimateColabComputeSec(cmd.Action, maxN, streamCount, isGPU),
		CURatePerHour: cuRate,
	})
}

func selectColabPureWorkerMode(cmd Command, common CommonConfig, accel string, deps colabExecDeps, stderr io.Writer) (useCUDA bool, code int) {
	useCUDA = colab.IsGPUAccelerator(accel)
	if cmd.Action == ActionRange {
		if common.Engine == EngineCUDA && accel == colab.AccelT4 {
			RenderError(stderr, fmt.Sprintf("CUDA VRAM insufficient for range_hbm.cu on t4 (requested_bytes=%d, free_bytes=%d, >= 20 GiB required)", 20*sysinfo.GiB, 15*sysinfo.GiB))
			return false, ExitInfra
		}
		if cmd.Range.Format == FormatSci || (accel == colab.AccelT4 && common.Engine == EngineAuto) {
			useCUDA = false
		}
	}
	if cmd.Action == ActionStride {
		useCUDA = false
	}
	if useCUDA {
		if deps.cudaLinuxBin == "" && deps.repoRoot == "" {
			RenderError(stderr, "missing Linux fibcpugpu-cuda binary and repository root for remote-build")
			return false, ExitInfra
		}
		return true, ExitOK
	}
	if deps.cpuLinuxBin == "" {
		RenderError(stderr, "missing Linux fibcpugpu-cpu binary under build/fibcpugpu-cpu for Colab execution")
		return false, ExitInfra
	}
	return false, ExitOK
}

func provisionPureColabWorker(
	ctx context.Context,
	cmd Command,
	common CommonConfig,
	client *colab.Client,
	usage colab.UsageInfo,
	profile colab.BudgetProfile,
	effHighMem, useCUDA bool,
	maxN uint64,
	deps colabExecDeps,
	stderr io.Writer,
) (env *colabExecEnv, code int) {
	provOpts := colab.ClusterProvisionOptions{Keep: common.Colab.Keep}
	if colab.IsGPUAccelerator(profile.ResolvedAccelerator) {
		provOpts.GPUAccelerator = profile.ResolvedAccelerator
		provOpts.GPUHighMem = effHighMem
	} else {
		provOpts.CPUWorkers = profile.CPUWorkers
		provOpts.CPUHighMem = effHighMem
	}
	provRes, provErr := colab.ProvisionCluster(ctx, client, provOpts, stderr)
	if provErr != nil {
		RenderError(stderr, provErr.Error())
		return nil, mapColabErrToExit(provErr)
	}
	breaker := colab.NewWallClockBreaker(profile.MaxCU, usage.RatePerHour, profile.EffectiveRatePerHr, provRes.Guard, stderr)
	monCtx, stopBreaker := breaker.Start(ctx)

	env = &colabExecEnv{
		client:        client,
		profile:       profile,
		guard:         provRes.Guard,
		breaker:       breaker,
		monCtx:        monCtx,
		stopBreaker:   stopBreaker,
		beforeUsage:   usage,
		useCUDA:       useCUDA,
		highMem:       effHighMem,
		remoteBuilt:   common.Colab.RemoteBuild,
		keep:          common.Colab.Keep,
		resolvedAccel: profile.ResolvedAccelerator,
		workers:       max(1, profile.CPUWorkers),
	}
	if provRes.GPUWorker != nil {
		env.primarySession = provRes.GPUWorker.Session
		env.sessionNames = []string{provRes.GPUWorker.Session}
		env.workers = 1
	} else if len(provRes.CPUWorkers) > 0 {
		env.primarySession = provRes.CPUWorkers[0].Session
		env.sessionNames = make([]string, 0, len(provRes.CPUWorkers))
		for _, w := range provRes.CPUWorkers {
			env.sessionNames = append(env.sessionNames, w.Session)
		}
	}
	if err := deployPureColabWorker(env, cmd, common, maxN, deps); err != nil {
		stopBreaker()
		_ = provRes.Guard.Close()
		RenderError(stderr, err.Error())
		return nil, mapColabExecFailure(env.breaker, err)
	}
	return env, ExitOK
}

func deployPureColabWorker(env *colabExecEnv, cmd Command, common CommonConfig, maxN uint64, deps colabExecDeps) error {
	if env.useCUDA {
		dRes, err := colab.DeployCUDAWorker(env.monCtx, env.client, colab.CUDADeployOptions{
			Session:          env.primarySession,
			LocalBinaryPath:  deps.cudaLinuxBin,
			RepoRoot:         deps.repoRoot,
			RemotePath:       colab.RemoteWorkerPath("fibcpugpu-cuda"),
			ForceRemoteBuild: common.Colab.RemoteBuild,
		})
		if err != nil {
			return err
		}
		env.workerBinPath = dRes.RemotePath
		if dRes.RemoteBuilt {
			env.remoteBuilt = true
		}
		if cmd.Action == ActionCalc || cmd.Action == ActionList {
			env.vramTierRemote = probeRemoteVRAMTier(env.monCtx, env.client, env.primarySession, env.resolvedAccel, maxN)
		}
		return nil
	}
	dRes, err := colab.EnsureBinaryDeployed(env.monCtx, env.client, colab.DeployOptions{
		Session:    env.primarySession,
		LocalPath:  deps.cpuLinuxBin,
		RemotePath: colab.RemoteWorkerPath("fibcpugpu-cpu"),
	})
	if err != nil {
		return err
	}
	env.workerBinPath = dRes.RemotePath
	return nil
}

func finalizeColabEnv(ctx context.Context, env *colabExecEnv, succeeded bool, stderr io.Writer) (cuAfter, cuDelta float64, leaked int, leakErr error) {
	if env == nil || env.finalized {
		return 0, 0, 0, nil
	}
	env.finalized = true
	if env.stopBreaker != nil {
		env.stopBreaker()
	}
	cuAfter = env.beforeUsage.Balance
	finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), colab.DefaultStopTimeout)
	defer cancel()

	if after, uErr := env.client.Usage(finCtx); uErr == nil {
		cuAfter = after.Balance
		cuDelta = colab.ComputeCUDelta(env.beforeUsage.Balance, cuAfter)
	}
	if env.keep && succeeded {
		env.guard.DisarmAll()
		return cuAfter, cuDelta, 0, nil
	}
	if env.guard != nil {
		if cErr := env.guard.Close(); cErr != nil {
			RenderWarning(stderr, fmt.Sprintf("colab cleanup warning: %v", cErr))
		}
	}
	leaked, leakErr = countLeakedSessions(finCtx, env.client, env.sessionNames)
	if leakErr != nil {
		RenderWarning(stderr, fmt.Sprintf("colab leak check failed: %v", leakErr))
	}
	return cuAfter, cuDelta, leaked, leakErr
}

func countLeakedSessions(ctx context.Context, client *colab.Client, owned []string) (int, error) {
	if len(owned) == 0 {
		return 0, nil
	}
	active, err := client.Sessions(ctx)
	if err != nil {
		return -1, fmt.Errorf("verify leaked colab sessions: %w", err)
	}
	ownedSet := make(map[string]struct{}, len(owned))
	for _, s := range owned {
		if s != "" {
			ownedSet[s] = struct{}{}
		}
	}
	leaked := 0
	for _, a := range active {
		if _, ok := ownedSet[a.Name]; ok {
			leaked++
		}
	}
	return leaked, nil
}

func buildPureColabSummary(env *colabExecEnv, cuAfter, cuDelta float64, leaked int, shards []ColabShardJSON) *ColabJSON {
	return &ColabJSON{
		Target:         TargetColab,
		Accelerator:    env.resolvedAccel,
		Workers:        env.workers,
		Session:        env.primarySession,
		HighMem:        env.highMem,
		RemoteBuild:    env.remoteBuilt,
		VRAMTierRemote: env.vramTierRemote,
		CUBefore:       env.beforeUsage.Balance,
		CUAfter:        cuAfter,
		CUDelta:        cuDelta,
		SessionsLeaked: leaked,
		Shards:         shards,
	}
}

func runColabCalc(ctx context.Context, cfg CalcConfig, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	env, preCode := prepareColabPureEnv(ctx, Command{Action: ActionCalc, Calc: cfg}, cfg.CommonConfig, cfg.N, 0, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _, _, _ = finalizeColabEnv(ctx, env, false, stderr)
		}
	}()

	var rawTmp, zstTmp string
	var remoteOut string
	if cfg.Format == FormatBin {
		var tCode int
		var tErr error
		rawTmp, zstTmp, tCode, tErr = prepareCalcTempOutputs(cfg, stderr)
		if tErr != nil {
			return tCode
		}
		defer protocol.CleanupTempFiles(rawTmp, zstTmp)
		remoteOut = colab.RemoteExportTempPath(randomColabTag("calc") + ".fibc")
		defer func() { _ = colab.RemoveRemoteTemp(ctx, env.client, env.primarySession, remoteOut) }()
	}

	args := buildColabCalcArgs(cfg, remoteOut)
	protoCfg := protocol.Config{
		Mode:           protocol.ModeCalc,
		Targets:        []uint64{cfg.N},
		Precision:      cfg.Precision,
		ExpectedEngine: expectedColabCalcEngine(env.useCUDA),
		PrimeSource:    deps.randomPrimes,
	}
	res, code, runErr := runRemoteWorkerIPC(env.monCtx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, true)
	if env.breaker.Tripped() {
		RenderError(stderr, env.breaker.Err().Error())
		return ExitCanceled
	}
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}
	if len(res.Items) != 1 {
		RenderError(stderr, fmt.Sprintf("verification failed: expected 1 verified item, got %d", len(res.Items)))
		return ExitVerify
	}
	item := res.Items[0]
	if cfg.Format == FormatBin {
		if sErr := colab.StreamRemoteFile(env.monCtx, env.client, colab.ExportOptions{
			Session:    env.primarySession,
			RemotePath: remoteOut,
			LocalPath:  rawTmp,
		}); sErr != nil {
			RenderError(stderr, sErr.Error())
			return mapColabExecFailure(env.breaker, sErr)
		}
		if cCode := commitColabCalcBin(ctx, cfg, rawTmp, zstTmp, stdout, stderr); cCode != ExitOK {
			return cCode
		}
	} else if cfg.Format == FormatSci && cfg.Output != "" {
		if cCode := commitCalcSci(cfg.Output, item.Sci, stdout, stderr); cCode != ExitOK {
			return cCode
		}
	}

	succeeded = true
	cuAfter, cuDelta, leaked, leakErr := finalizeColabEnv(ctx, env, true, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	colabMeta := buildPureColabSummary(env, cuAfter, cuDelta, leaked, nil)
	return emitColabCalcOutput(cfg, item, res, colabMeta, env.vramTierRemote, wallStart, stdout, stderr)
}

func emitColabCalcOutput(
	cfg CalcConfig,
	item protocol.VerifiedItem,
	res protocol.Result,
	colabMeta *ColabJSON,
	vramTier string,
	wallStart time.Time,
	stdout, stderr io.Writer,
) int {
	wallMS := float64(time.Since(wallStart).Microseconds()) / 1000.0
	if cfg.JSON {
		outObj := CalcJSON{
			SchemaVersion:        1,
			Command:              "calc",
			N:                    item.N,
			Engine:               res.Engine,
			MemoryMode:           sysinfo.MemoryModeRAM,
			VRAMTier:             vramTier,
			Bitlen:               item.Bitlen,
			NumLimbs:             item.NumLimbs,
			SHA256:               item.SHA256,
			Sci:                  item.Sci,
			Verified:             true,
			ChallengePrimesCount: oracle.ChallengePrimeCount,
			CassiniOK:            true,
			StepCheckOK:          true,
			TailZeroOK:           true,
			OutputPath:           cfg.Output,
			ComputeMS:            item.ComputeMS,
			VerifyMS:             item.VerifyMS,
			WallMS:               wallMS,
			Colab:                colabMeta,
		}
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if cfg.Format == FormatSci && cfg.Output == "" {
		if err := writeASCII(stdout, item.Sci+"\n"); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		line := fmt.Sprintf("F(%d) engine=%s bitlen=%d sci=%s sha256=%s cu_delta=%.4f\n",
			item.N, res.Engine, item.Bitlen, item.Sci, item.SHA256, colabMeta.CUDelta)
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func runColabList(ctx context.Context, cfg ListConfig, deps colabExecDeps, stdin io.Reader, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	requested, ok := resolveListInputs(cfg, stdin, stderr)
	if !ok {
		return ExitUsage
	}
	cfg.Values = requested
	if vErr := validateColabListPostStdin(cfg); vErr != nil {
		RenderError(stderr, vErr.Error())
		return ExitUsage
	}
	if pCode := checkStaticPipeReorderGuard(cfg, requested, stderr); pCode != ExitOK {
		return pCode
	}
	plan, pErr := dag.BuildPlanWithOptions(requested, true)
	if pErr != nil {
		RenderError(stderr, pErr.Error())
		return ExitUsage
	}
	uniqueTargets, maxN := extractDAGTargets(plan)
	env, preCode := prepareColabPureEnv(ctx, Command{Action: ActionList, List: cfg}, cfg.CommonConfig, maxN, 0, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _, _, _ = finalizeColabEnv(ctx, env, false, stderr)
		}
	}()

	planPath, planSHA, remotePlan, planCode := prepareAndUploadColabPlan(env, plan, stderr)
	if planCode != ExitOK {
		return planCode
	}
	defer protocol.CleanupTempFiles(planPath)
	defer func() { _ = colab.RemoveRemoteTemp(ctx, env.client, env.primarySession, remotePlan) }()

	code := executeColabListRun(ctx, cfg, plan, uniqueTargets, planSHA, remotePlan, env, deps, wallStart, stdout, stderr)
	succeeded = code == ExitOK
	return code
}

func prepareAndUploadColabPlan(env *colabExecEnv, plan dag.Plan, stderr io.Writer) (planPath, planSHA, remotePlan string, code int) {
	planPath, planSHA, wpErr := protocol.WriteDAGPlanFile("", plan)
	if wpErr != nil {
		RenderError(stderr, wpErr.Error())
		return "", "", "", ExitInfra
	}
	planBytes, rErr := os.ReadFile(planPath)
	if rErr != nil {
		protocol.CleanupTempFiles(planPath)
		RenderError(stderr, rErr.Error())
		return "", "", "", ExitInfra
	}
	remotePlan = colab.RemoteExportTempPath(randomColabTag("plan") + ".json")
	if uErr := uploadRemoteBytes(env.monCtx, env.client, env.primarySession, remotePlan, planBytes); uErr != nil {
		protocol.CleanupTempFiles(planPath)
		RenderError(stderr, uErr.Error())
		return "", "", "", mapColabExecFailure(env.breaker, uErr)
	}
	return planPath, planSHA, remotePlan, ExitOK
}

func executeColabListRun(
	ctx context.Context,
	cfg ListConfig,
	plan dag.Plan,
	uniqueTargets []uint64,
	planSHA, remotePlan string,
	env *colabExecEnv,
	deps colabExecDeps,
	wallStart time.Time,
	stdout, stderr io.Writer,
) int {
	var rawTmp, zstTmp, remoteOut string
	if cfg.Format == FormatBin {
		var tCode int
		var dErr error
		rawTmp, zstTmp, tCode, dErr = prepareListTempOutputs(cfg, plan.TotalBytes, stderr)
		if dErr != nil {
			return tCode
		}
		defer protocol.CleanupTempFiles(rawTmp, zstTmp)
		remoteOut = colab.RemoteExportTempPath(randomColabTag("list") + ".fibc")
		defer func() { _ = colab.RemoveRemoteTemp(ctx, env.client, env.primarySession, remoteOut) }()
	}

	args := buildColabListArgs(cfg, remotePlan, remoteOut)
	protoCfg := protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            uniqueTargets,
		DAGPlan:            &plan,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          cfg.Precision,
		ExpectedEngine:     expectedColabCalcEngine(env.useCUDA),
		PrimeSource:        deps.randomPrimes,
	}
	res, code, runErr := runRemoteWorkerIPC(env.monCtx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, true)
	if env.breaker.Tripped() {
		RenderError(stderr, env.breaker.Err().Error())
		return ExitCanceled
	}
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}
	orderedItems, mErr := mapVerifiedItemsInOutputOrder(plan, res.Items)
	if mErr != nil {
		RenderError(stderr, mErr.Error())
		return ExitVerify
	}
	if cfg.Format == FormatBin {
		if sErr := colab.StreamRemoteFile(env.monCtx, env.client, colab.ExportOptions{
			Session:    env.primarySession,
			RemotePath: remoteOut,
			LocalPath:  rawTmp,
		}); sErr != nil {
			RenderError(stderr, sErr.Error())
			return mapColabExecFailure(env.breaker, sErr)
		}
	}
	if cCode := commitListOutputs(ctx, cfg, orderedItems, rawTmp, zstTmp, stdout, stderr); cCode != ExitOK {
		return cCode
	}
	cuAfter, cuDelta, leaked, leakErr := finalizeColabEnv(ctx, env, true, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	colabMeta := buildPureColabSummary(env, cuAfter, cuDelta, leaked, nil)
	return emitColabListOutput(cfg, plan, res, orderedItems, colabMeta, wallStart, stdout, stderr)
}

func emitColabListOutput(
	cfg ListConfig,
	plan dag.Plan,
	res protocol.Result,
	ordered []ListItemJSON,
	colabMeta *ColabJSON,
	wallStart time.Time,
	stdout, stderr io.Writer,
) int {
	wallMS := float64(time.Since(wallStart).Microseconds()) / 1000.0
	if cfg.JSON {
		var totalBytes uint64
		for _, it := range ordered {
			if cfg.Format == FormatBin {
				if sz, err := oracle.ExpectedFIBCSize(it.N); err == nil {
					totalBytes += sz
				}
			}
		}
		outObj := ListJSON{
			SchemaVersion: 1,
			Command:       "list",
			Engine:        res.Engine,
			MemoryMode:    sysinfo.MemoryModeRAM,
			Format:        cfg.Format,
			Count:         len(ordered),
			DAGNodes:      len(plan.Nodes),
			MaxLiveNodes:  plan.MaxLiveNodes,
			DAGSavingsPct: plan.SavingsPct,
			Items:         ordered,
			TotalBytes:    totalBytes,
			OutputPath:    cfg.Output,
			ComputeMS:     res.Done.TotalComputeMS,
			VerifyMS:      res.Done.TotalVerifyMS,
			WallMS:        wallMS,
			Colab:         colabMeta,
		}
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	return emitListSummary(cfg, plan, sysinfo.MemoryModeRAM, res, ordered, wallStart, stdout, stderr)
}

func runColabRangeOrStride(ctx context.Context, cfg RangeConfig, isStride bool, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	step := uint64(1)
	action := ActionRange
	if isStride {
		step = cfg.Step
		action = ActionStride
	}
	streamCount := countStaticTerms(cfg.Start, cfg.End, step)
	env, preCode := prepareColabPureEnv(ctx, Command{Action: action, Range: cfg, Stride: cfg}, cfg.CommonConfig, cfg.End, streamCount, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _, _, _ = finalizeColabEnv(ctx, env, false, stderr)
		}
	}()

	var dataTmp, remoteOut string
	if cfg.Format == FormatSci {
		var dErr error
		dataTmp, remoteOut, dErr = prepareColabRangeSciTemps(cfg.Output)
		if dErr != nil {
			RenderError(stderr, dErr.Error())
			return ExitInfra
		}
		defer protocol.CleanupTempFiles(dataTmp)
		defer func() { _ = colab.RemoveRemoteTemp(ctx, env.client, env.primarySession, remoteOut) }()
	}

	args := buildRangeWorkerArgsForEngine(cfg, isStride, step, env.useCUDA)
	if remoteOut != "" {
		args = append(args, "--out", remoteOut)
	}
	protoCfg := buildRangeProtoConfig(cfg, isStride, step)
	if env.useCUDA {
		protoCfg.ExpectedEngine = "cuda-range-hbm"
	}
	res, code, runErr := runRemoteWorkerIPC(env.monCtx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, false)
	if env.breaker.Tripped() {
		RenderError(stderr, env.breaker.Err().Error())
		return ExitCanceled
	}
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}
	if cfg.Format == FormatSci {
		if sCode := fetchAndCommitColabSci(env, cfg, remoteOut, dataTmp, stdout, stderr); sCode != ExitOK {
			return sCode
		}
	}

	succeeded = true
	return emitColabRangeOutcome(ctx, env, cfg, isStride, step, res, wallStart, stdout, stderr)
}

func prepareColabRangeSciTemps(outPath string) (dataTmp, remoteOut string, err error) {
	dataTmp, err = createReservedTempPath(outPath)
	if err != nil {
		return "", "", err
	}
	return dataTmp, colab.RemoteExportTempPath(randomColabTag("range") + ".sci"), nil
}

func fetchAndCommitColabSci(env *colabExecEnv, cfg RangeConfig, remoteOut, dataTmp string, stdout, stderr io.Writer) int {
	if sErr := colab.StreamRemoteFile(env.monCtx, env.client, colab.ExportOptions{
		Session: env.primarySession, RemotePath: remoteOut, LocalPath: dataTmp,
	}); sErr != nil {
		RenderError(stderr, sErr.Error())
		return mapColabExecFailure(env.breaker, sErr)
	}
	return commitColabRangeSci(cfg, dataTmp, stdout, stderr)
}

func emitColabRangeOutcome(
	ctx context.Context,
	env *colabExecEnv,
	cfg RangeConfig,
	isStride bool,
	step uint64,
	res protocol.Result,
	wallStart time.Time,
	stdout, stderr io.Writer,
) int {
	cuAfter, cuDelta, leaked, leakErr := finalizeColabEnv(ctx, env, true, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	pillar := "colab_cpu"
	if env.useCUDA {
		pillar = "colab_gpu"
	}
	var count uint64
	if res.Done.Count != nil {
		count = *res.Done.Count
	}
	shards := []ColabShardJSON{{Pillar: pillar, Start: cfg.Start, End: cfg.End, Count: count, ComputeMS: res.Done.TotalComputeMS}}
	cmdName := "range"
	if isStride {
		cmdName = "stride"
	}
	outObj := buildRangeJSON(cfg, cmdName, step, sysinfo.MemoryModeRAM, res, wallStart)
	outObj.Colab = buildPureColabSummary(env, cuAfter, cuDelta, leaked, shards)
	if cfg.JSON {
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if cfg.Format == FormatSci && cfg.Output == "" {
		return ExitOK
	}
	return emitRangeSummary(cfg, isStride, step, sysinfo.MemoryModeRAM, res, wallStart, stdout, stderr)
}

func runColabStream(ctx context.Context, cfg StreamConfig, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	count := countStaticTerms(cfg.Start, cfg.End, 1)
	env, preCode := prepareColabPureEnv(ctx, Command{Action: ActionStream, Stream: cfg}, cfg.CommonConfig, cfg.End, count, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _, _, _ = finalizeColabEnv(ctx, env, false, stderr)
		}
	}()

	args := buildStreamWorkerArgs(cfg)
	expectedEng := "cpu-stream"
	if env.useCUDA {
		expectedEng = "cuda-stream"
	}
	protoCfg := protocol.Config{
		Mode:           protocol.ModeStream,
		Start:          cfg.Start,
		End:            cfg.End,
		Format:         cfg.Format,
		Precision:      cfg.Precision,
		ExpectedEngine: expectedEng,
	}
	res, code, runErr := runRemoteWorkerIPC(env.monCtx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, false)
	if env.breaker.Tripped() {
		RenderError(stderr, env.breaker.Err().Error())
		return ExitCanceled
	}
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}

	succeeded = true
	cuAfter, cuDelta, leaked, leakErr := finalizeColabEnv(ctx, env, true, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	pillar := "colab_cpu"
	if env.useCUDA {
		pillar = "colab_gpu"
	}
	doneCount := count
	if res.Done.Count != nil {
		doneCount = *res.Done.Count
	}
	shards := []ColabShardJSON{{Pillar: pillar, Start: cfg.Start, End: cfg.End, Count: doneCount, ComputeMS: res.Done.TotalComputeMS}}
	colabMeta := buildPureColabSummary(env, cuAfter, cuDelta, leaked, shards)
	return emitColabStreamOutput(cfg, res, colabMeta, wallStart, stdout, stderr)
}

func emitColabStreamOutput(cfg StreamConfig, res protocol.Result, colabMeta *ColabJSON, wallStart time.Time, stdout, stderr io.Writer) int {
	wallMS := float64(time.Since(wallStart).Microseconds()) / 1000.0
	if !cfg.JSON {
		return emitStreamSummary(cfg, cfg.PrecisionSet, res, wallStart, stdout, stderr)
	}
	var count uint64
	if res.Done.Count != nil {
		count = *res.Done.Count
	}
	var fallback uint64
	if res.Done.FallbackBF512Count != nil {
		fallback = *res.Done.FallbackBF512Count
	}
	var modPtr *string
	var precPtr *int
	if cfg.PrecisionSet {
		p := cfg.Precision
		precPtr = &p
	} else {
		m := cfg.Modulus.Label
		modPtr = &m
	}
	outObj := StreamJSON{
		SchemaVersion:      1,
		Command:            "stream",
		Engine:             res.Engine,
		Start:              cfg.Start,
		End:                cfg.End,
		Format:             cfg.Format,
		Modulus:            modPtr,
		Precision:          precPtr,
		Count:              count,
		Digest:             res.Done.Digest,
		FallbackBF512Count: fallback,
		SHA256File:         res.Done.SHA256File,
		OutputPath:         cfg.Output,
		ComputeMS:          res.Done.TotalComputeMS,
		WallMS:             wallMS,
		Colab:              colabMeta,
	}
	if err := WriteJSON(stdout, outObj); err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	return ExitOK
}

func runColabBench(ctx context.Context, cfg BenchConfig, deps colabExecDeps, stdout, stderr io.Writer) int {
	var maxN uint64
	for _, n := range cfg.Ns {
		if n > maxN {
			maxN = n
		}
	}
	env, preCode := prepareColabPureEnv(ctx, Command{Action: ActionBench, Bench: cfg}, cfg.CommonConfig, maxN, 0, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _, _, _ = finalizeColabEnv(ctx, env, false, stderr)
		}
	}()

	runCfg := bench.RunConfig{
		Ns:         cfg.Ns,
		Warmup:     cfg.Warmup,
		Runs:       cfg.Runs,
		Engine:     expectedColabCalcEngine(env.useCUDA),
		MemoryMode: sysinfo.MemoryModeRAM,
		HasCUDA:    env.useCUDA,
		Host:       bench.HostSignature{OS: "linux", Arch: "amd64"},
	}
	rDeps := bench.RunnerDeps{
		RunCalc: func(c context.Context, n uint64) (bench.CalcSample, error) {
			return executeColabBenchCalc(c, cfg, env, deps, n)
		},
		RunDAGList: func(c context.Context, targets []uint64) (bench.DAGSample, error) {
			return executeColabBenchDAGList(c, cfg, env, deps, targets)
		},
	}
	report, err := bench.Run(env.monCtx, runCfg, rDeps)
	if env.breaker.Tripped() {
		RenderError(stderr, env.breaker.Err().Error())
		return ExitCanceled
	}
	if err != nil {
		RenderError(stderr, err.Error())
		return codeFromBenchErr(ctx, err)
	}

	succeeded = true
	cuAfter, cuDelta, leaked, leakErr := finalizeColabEnv(ctx, env, true, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	colabMeta := buildPureColabSummary(env, cuAfter, cuDelta, leaked, nil)
	wrapped := BenchJSON{Report: report, Colab: colabMeta}
	if cfg.Out != "" {
		if sErr := bench.SaveJSONAtomic(cfg.Out, wrapped); sErr != nil {
			RenderError(stderr, sErr.Error())
			return ExitInfra
		}
	}
	if cfg.JSON {
		if jErr := WriteJSON(stdout, wrapped); jErr != nil {
			RenderError(stderr, jErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		if tErr := renderBenchText(stdout, &report); tErr != nil {
			RenderError(stderr, tErr.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func executeColabBenchCalc(ctx context.Context, cfg BenchConfig, env *colabExecEnv, deps colabExecDeps, n uint64) (bench.CalcSample, error) {
	calcCfg := CalcConfig{CommonConfig: cfg.CommonConfig, N: n, Format: FormatNone, Precision: DefaultSciPrecision}
	args := buildColabCalcArgs(calcCfg, "")
	protoCfg := protocol.Config{
		Mode:           protocol.ModeCalc,
		Targets:        []uint64{n},
		Precision:      DefaultSciPrecision,
		ExpectedEngine: expectedColabCalcEngine(env.useCUDA),
		PrimeSource:    deps.randomPrimes,
	}
	start := time.Now()
	res, code, err := runRemoteWorkerIPC(ctx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, true)
	wallMS := float64(time.Since(start).Microseconds()) / 1000.0
	if code != ExitOK || len(res.Items) != 1 {
		if err == nil {
			err = fmt.Errorf("colab bench calc exit=%d items=%d", code, len(res.Items))
		}
		return bench.CalcSample{}, &benchExecError{code: code, err: err}
	}
	it := res.Items[0]
	return bench.CalcSample{
		Engine:     res.Engine,
		MemoryMode: sysinfo.MemoryModeRAM,
		ComputeMS:  it.ComputeMS,
		WallMS:     wallMS,
		Bitlen:     it.Bitlen,
		NumLimbs:   it.NumLimbs,
		SHA256:     it.SHA256,
	}, nil
}

func executeColabBenchDAGList(ctx context.Context, cfg BenchConfig, env *colabExecEnv, deps colabExecDeps, targets []uint64) (bench.DAGSample, error) {
	plan, pErr := dag.BuildPlanWithOptions(targets, true)
	if pErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitUsage, err: pErr}
	}
	uniqueTargets, _ := extractDAGTargets(plan)
	planPath, planSHA, wpErr := protocol.WriteDAGPlanFile("", plan)
	if wpErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitInfra, err: wpErr}
	}
	defer protocol.CleanupTempFiles(planPath)
	planBytes, rErr := os.ReadFile(planPath)
	if rErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitInfra, err: rErr}
	}
	remotePlan := colab.RemoteExportTempPath(randomColabTag("bplan") + ".json")
	if uErr := uploadRemoteBytes(ctx, env.client, env.primarySession, remotePlan, planBytes); uErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitInfra, err: uErr}
	}
	defer func() { _ = colab.RemoveRemoteTemp(ctx, env.client, env.primarySession, remotePlan) }()

	listCfg := ListConfig{CommonConfig: cfg.CommonConfig, Format: FormatNone, Precision: DefaultSciPrecision, PreserveOrder: true}
	args := buildColabListArgs(listCfg, remotePlan, "")
	protoCfg := protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            uniqueTargets,
		DAGPlan:            &plan,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          DefaultSciPrecision,
		ExpectedEngine:     expectedColabCalcEngine(env.useCUDA),
		PrimeSource:        deps.randomPrimes,
	}
	start := time.Now()
	res, code, err := runRemoteWorkerIPC(ctx, env.client, env.primarySession, env.workerBinPath, args, protoCfg, true)
	wallMS := float64(time.Since(start).Microseconds()) / 1000.0
	if code != ExitOK {
		if err == nil {
			err = fmt.Errorf("colab bench dag-list exit=%d", code)
		}
		return bench.DAGSample{}, &benchExecError{code: code, err: err}
	}
	ordered, mErr := mapVerifiedItemsInOutputOrder(plan, res.Items)
	if mErr != nil {
		return bench.DAGSample{}, &benchExecError{code: ExitVerify, err: mErr}
	}
	return bench.DAGSample{Engine: res.Engine, WallMS: wallMS, Verified: len(ordered)}, nil
}

func runRemoteWorkerIPC(
	ctx context.Context,
	client *colab.Client,
	session, workerPath string,
	args []string,
	protoCfg protocol.Config,
	needStdin bool,
) (protocol.Result, int, error) {
	if err := colab.ValidateRemotePath(workerPath); err != nil {
		return protocol.Result{}, ExitInfra, err
	}
	cmdArgs := make([]string, 0, 1+len(args))
	cmdArgs = append(cmdArgs, workerPath)
	cmdArgs = append(cmdArgs, args...)

	stream, sErr := client.SSHStream(ctx, session, !needStdin, cmdArgs...)
	if sErr != nil {
		return protocol.Result{}, mapColabErrToExit(sErr), sErr
	}

	var errBuf boundedStderr
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		if stream.Stderr != nil {
			_, _ = io.Copy(&errBuf, stream.Stderr)
			_ = stream.Stderr.Close()
		}
	}()

	res, protoErr := protocol.RunSession(ctx, protoCfg, stream.Stdout, stream.Stdin)
	if stream.Stdout != nil {
		_, _ = io.Copy(io.Discard, stream.Stdout)
		_ = stream.Stdout.Close()
	}
	<-errDone
	waitCode, waitErr := stream.Wait()
	if waitCode == 0 && protoErr == nil && waitErr == nil {
		return res, ExitOK, nil
	}
	return finalizeColabStreamOutcome(ctx, res, waitCode, waitErr, protoErr, errBuf.String())
}

func finalizeColabStreamOutcome(
	ctx context.Context,
	res protocol.Result,
	waitCode int,
	waitErr, protoErr error,
	stderrText string,
) (protocol.Result, int, error) {
	if isColabCanceledErr(ctx, waitErr) {
		return protocol.Result{}, ExitCanceled, firstNonNilErr(waitErr, protoErr, ctx.Err(), colab.ErrCanceled)
	}
	if isColabInfraWaitErr(waitErr) {
		return protocol.Result{}, ExitInfra, waitErr
	}
	if waitCode != 0 || protoErr != nil {
		code := protocol.MapWorkerExit(waitCode, ctx.Err() != nil, protoErr)
		if code == ExitOK {
			code = ExitInfra
		}
		base := firstNonNilErr(protoErr, waitErr, fmt.Errorf("remote worker exited with code %d", waitCode))
		if s := sanitizeSingleLineASCII(stderrText); s != "" {
			return protocol.Result{}, code, fmt.Errorf("%w: %s", base, s)
		}
		return protocol.Result{}, code, base
	}
	return res, ExitOK, nil
}

func isColabCanceledErr(ctx context.Context, err error) bool {
	return errors.Is(err, colab.ErrTimeout) || errors.Is(err, colab.ErrCanceled) || ctx.Err() != nil
}

func isColabInfraWaitErr(err error) bool {
	return errors.Is(err, colab.ErrAuth) || errors.Is(err, colab.ErrSSH) || errors.Is(err, colab.ErrRateLimit)
}

func firstNonNilErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func uploadRemoteBytes(ctx context.Context, client *colab.Client, session, remotePath string, data []byte) error {
	if err := colab.ValidateRemotePath(remotePath); err != nil {
		return err
	}
	dir := filepath.ToSlash(filepath.Dir(remotePath))
	if dir != "" && dir != "." {
		if _, err := client.SSHRun(ctx, session, "mkdir", "-p", dir); err != nil {
			return err
		}
	}
	stream, err := client.SSHStream(ctx, session, false, "dd", "of="+remotePath, "status=none")
	if err != nil {
		return err
	}
	var errBuf boundedStderr
	var drainWG sync.WaitGroup
	if stream.Stdout != nil {
		drainWG.Add(1)
		go func() {
			defer drainWG.Done()
			_, _ = io.Copy(io.Discard, stream.Stdout)
			_ = stream.Stdout.Close()
		}()
	}
	if stream.Stderr != nil {
		drainWG.Add(1)
		go func() {
			defer drainWG.Done()
			_, _ = io.Copy(&errBuf, stream.Stderr)
			_ = stream.Stderr.Close()
		}()
	}
	writeErr := writeAllAndClose(stream.Stdin, data)
	drainWG.Wait()
	waitCode, waitErr := stream.Wait()
	if writeErr != nil {
		return fmt.Errorf("%w: upload %s: %w", colab.ErrSSH, remotePath, writeErr)
	}
	if waitErr != nil || waitCode != 0 {
		return fmt.Errorf("%w: upload %s exit=%d %s", colab.ErrSSH, remotePath, waitCode, sanitizeSingleLineASCII(errBuf.String()))
	}
	return nil
}

func writeAllAndClose(w io.WriteCloser, data []byte) error {
	if w == nil {
		return errors.New("nil stdin stream")
	}
	_, wErr := io.Copy(w, bytes.NewReader(data))
	cErr := w.Close()
	if wErr != nil {
		return wErr
	}
	return cErr
}

func buildColabCalcArgs(cfg CalcConfig, remoteOut string) []string {
	args := []string{
		"calc",
		"--n", strconv.FormatUint(cfg.N, 10),
		"--threads", strconv.Itoa(cfg.Threads),
		"--precision", strconv.Itoa(cfg.Precision),
		"--format", cfg.Format,
		"--spill", SpillOff,
	}
	if remoteOut != "" {
		args = append(args, "--out", remoteOut)
	}
	return args
}

func buildColabListArgs(cfg ListConfig, remotePlan, remoteOut string) []string {
	args := []string{
		"--mode", "dag-list",
		"--plan", remotePlan,
		"--threads", strconv.Itoa(cfg.Threads),
		"--precision", strconv.Itoa(cfg.Precision),
		"--format", cfg.Format,
	}
	if remoteOut != "" {
		args = append(args, "--out", remoteOut)
	}
	return args
}

func commitColabCalcBin(ctx context.Context, cfg CalcConfig, rawTmp, zstTmp string, stdout, stderr io.Writer) int {
	if cfg.Output != "" {
		return commitCalcBin(ctx, cfg.Output, cfg.Zstd, rawTmp, zstTmp, stdout, stderr)
	}
	f, err := os.Open(rawTmp)
	if err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(stdout, f); err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	return ExitOK
}

func commitColabRangeSci(cfg RangeConfig, dataTmp string, stdout, stderr io.Writer) int {
	if cfg.Output != "" {
		if err := protocol.AtomicFileCommit(dataTmp, cfg.Output); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	f, err := os.Open(dataTmp)
	if err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	defer func() { _ = f.Close() }()
	if _, err := io.Copy(stdout, f); err != nil {
		RenderError(stderr, err.Error())
		return ExitInfra
	}
	return ExitOK
}

func probeRemoteVRAMTier(ctx context.Context, client *colab.Client, session, accel string, maxN uint64) string {
	vramBytes := nominalColabVRAMBytes(accel)
	res, err := client.SSHRun(ctx, session, "nvidia-smi", "--query-gpu=memory.free", "--format=csv,noheader,nounits")
	if err == nil {
		for _, line := range strings.Split(res.Stdout, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if mib, pErr := strconv.ParseUint(trimmed, 10, 64); pErr == nil && mib > 0 {
				vramBytes = mib * 1024 * 1024
				break
			}
		}
	}
	if vramBytes == 0 {
		return ""
	}
	tier, tErr := sysinfo.SelectVRAMTier(vramBytes, maxN)
	if tErr != nil {
		return ""
	}
	return string(tier)
}

func nominalColabVRAMBytes(accel string) uint64 {
	switch accel {
	case colab.AccelT4:
		return 15 * sysinfo.GiB
	case colab.AccelL4:
		return 22 * sysinfo.GiB
	case colab.AccelG4:
		return 24 * sysinfo.GiB
	case colab.AccelA100:
		return 40 * sysinfo.GiB
	case colab.AccelH100:
		return 80 * sysinfo.GiB
	default:
		return 0
	}
}

func expectedColabCalcEngine(useCUDA bool) string {
	if useCUDA {
		return "cuda-3p64"
	}
	return "cpu-c2"
}

func estimateColabComputeSec(action Action, maxN, streamCount uint64, isGPU bool) float64 {
	switch action {
	case ActionStream:
		return float64(max(streamCount, 1)) / 1_000_000_000.0 * 10.0
	case ActionRange, ActionStride:
		return float64(max(streamCount, 1)) / 1_000_000.0 * 0.5
	default:
		if isGPU {
			if maxN >= 100_000_000_000 {
				return 60.0
			}
			if maxN >= 10_000_000_000 {
				return 10.0
			}
			if maxN >= 1_000_000_000 {
				return 2.0
			}
			return 1.0
		}
		if maxN >= 100_000_000_000 {
			return 600.0
		}
		if maxN >= 1_000_000_000 {
			return 15.0
		}
		return 1.0
	}
}

func findColabLinuxWorker(repoRoot, name string) string {
	candidates := make([]string, 0, 3)
	if exe, err := os.Executable(); err == nil && exe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	if repoRoot != "" {
		candidates = append(candidates, filepath.Join(repoRoot, "build", name))
	}
	candidates = append(candidates, filepath.Join("build", name))
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func randomColabTag(prefix string) string {
	var buf [6]byte
	_, _ = rand.Read(buf[:])
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(buf[:]))
}

func mapColabExecFailure(breaker *colab.WallClockBreaker, err error) int {
	if breaker != nil && breaker.Tripped() {
		return ExitCanceled
	}
	return mapColabErrToExit(err)
}
