package cli

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/colab"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

const streamAnchorInterval = uint64(65536)

type hybridWorkerSpec struct {
	spec   cpuWorkerSpec
	isCUDA bool
}

type hybridConfigSummary struct {
	gpu        string
	cpuWorkers int
	cpuHighMem bool
	gpuHighMem bool
	before     colab.UsageInfo
	profile    colab.BudgetProfile
	host       sysinfo.HostInfo
}

type workChunk struct {
	index    int
	start    uint64
	end      uint64
	step     uint64
	expected uint64
}

type chunkResult struct {
	chunk    workChunk
	shard    ColabShardJSON
	res      protocol.Result
	localSci string
}

type hybridChunkQueue struct {
	mu     sync.Mutex
	chunks []workChunk
	next   int
}

func newHybridChunkQueue(chunks []workChunk) *hybridChunkQueue {
	return &hybridChunkQueue{chunks: chunks}
}

func (q *hybridChunkQueue) pop() (workChunk, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.next >= len(q.chunks) {
		return workChunk{}, false
	}
	ch := q.chunks[q.next]
	q.next++
	return ch, true
}

func dispatchHybridAction(ctx context.Context, cmd Command, deps colabExecDeps, stdin io.Reader, stdout, stderr io.Writer) int {
	switch cmd.Action {
	case ActionCalc:
		return runHybridCalc(ctx, cmd.Calc, deps, stdout, stderr)
	case ActionList:
		return runHybridList(ctx, cmd.List, deps, stdin, stdout, stderr)
	case ActionRange:
		return runHybridRangeOrStride(ctx, cmd.Range, false, deps, stdout, stderr)
	case ActionStride:
		return runHybridRangeOrStride(ctx, cmd.Stride, true, deps, stdout, stderr)
	case ActionStream:
		return runHybridStream(ctx, cmd.Stream, deps, stdout, stderr)
	default:
		RenderError(stderr, "invalid --target hybrid subcommand")
		return ExitUsage
	}
}

func prepareHybridSummary(
	ctx context.Context,
	cmd Command,
	common CommonConfig,
	maxN, streamCount uint64,
	outPath string,
	deps colabExecDeps,
	stderr io.Writer,
) (*colab.Client, hybridConfigSummary, int) {
	gpu, cpuWorkers := resolveHybridDefaults(common.Colab)
	client := colab.NewClient(deps.runner, common.Colab.ColabConfig)
	usage, uErr := client.Usage(ctx)
	if uErr != nil {
		RenderError(stderr, uErr.Error())
		return nil, hybridConfigSummary{}, mapColabErrToExit(uErr)
	}
	effGPU := gpu
	if effGPU == colab.AccelAuto {
		effGPU = colab.ResolveAutoAccelerator(colabActionName(cmd.Action), common.Engine, maxN, streamCount)
	}
	isGPU := colab.IsGPUAccelerator(effGPU)
	profile, pErr := colab.ResolveBudgetProfile(colab.BudgetOptions{
		HybridMode:    true,
		CommandKind:   colabActionName(cmd.Action),
		Engine:        common.Engine,
		MaxN:          maxN,
		StreamCount:   streamCount,
		GPU:           gpu,
		CPUWorkers:    cpuWorkers,
		HighMem:       common.Colab.HighMem,
		MaxCU:         common.Colab.MaxCU,
		MaxCUSet:      common.Colab.MaxCUSet,
		TComputeEstS:  estimateColabComputeSec(cmd.Action, maxN, streamCount, isGPU),
		CURatePerHour: usage.RatePerHour,
	})
	if pErr != nil {
		RenderError(stderr, pErr.Error())
		return nil, hybridConfigSummary{}, mapColabErrToExit(pErr)
	}
	cpuHM, gpuHM, hmCode := resolveHybridHighMemPolicies(cmd.Action, maxN, gpu, cpuWorkers, common.Colab.HighMem, stderr)
	if hmCode != ExitOK {
		return nil, hybridConfigSummary{}, hmCode
	}
	if bErr := colab.CheckPreflightBudget(usage, profile); bErr != nil {
		RenderError(stderr, bErr.Error())
		return nil, hybridConfigSummary{}, ExitInfra
	}
	if binCode := verifyHybridLocalWorkerPrereqs(cmd, gpu, cpuWorkers, deps, stderr); binCode != ExitOK {
		return nil, hybridConfigSummary{}, binCode
	}
	host := deps.localHostProbe(ctx, outPath, common.SpillDir)
	return client, hybridConfigSummary{
		gpu:        gpu,
		cpuWorkers: cpuWorkers,
		cpuHighMem: cpuHM,
		gpuHighMem: gpuHM,
		before:     usage,
		profile:    profile,
		host:       host,
	}, ExitOK
}

func resolveHybridHighMemPolicies(action Action, maxN uint64, gpu string, cpuWorkers int, userHighMem bool, stderr io.Writer) (cpuHM, gpuHM bool, exitCode int) {
	kind := colabActionName(action)
	if cpuWorkers > 0 {
		hm, warn, err := colab.ResolveHighMemPolicy(colab.AccelCPU, kind, maxN, userHighMem)
		if err != nil {
			RenderError(stderr, err.Error())
			return false, false, ExitInfra
		}
		if warn != "" {
			RenderWarning(stderr, warn)
		}
		cpuHM = hm
	}
	if colab.IsGPUAccelerator(gpu) {
		hm, warn, err := colab.ResolveHighMemPolicy(gpu, kind, maxN, userHighMem)
		if err != nil {
			RenderError(stderr, err.Error())
			return false, false, ExitInfra
		}
		if warn != "" && cpuWorkers == 0 {
			RenderWarning(stderr, warn)
		}
		gpuHM = hm
	}
	return cpuHM, gpuHM, ExitOK
}

func verifyHybridLocalWorkerPrereqs(cmd Command, gpu string, cpuWorkers int, deps colabExecDeps, stderr io.Writer) int {
	if cpuWorkers > 0 || cmd.Action == ActionStride {
		if deps.cpuLinuxBin == "" {
			RenderError(stderr, "missing Linux fibcpugpu-cpu binary under build/fibcpugpu-cpu for hybrid Colab CPU workers")
			return ExitInfra
		}
	}
	if colab.IsGPUAccelerator(gpu) && cmd.Action != ActionStride {
		if deps.cudaLinuxBin == "" && deps.repoRoot == "" {
			RenderError(stderr, "missing Linux fibcpugpu-cuda binary and repository root for hybrid Colab GPU worker")
			return ExitInfra
		}
	}
	return ExitOK
}

func buildHybridColabSummary(
	before, after colab.UsageInfo,
	gpu string,
	activeCPUWorkers int,
	highMem, remoteBuilt bool,
	vramTierRemote string,
	pillars []string,
	shards []ColabShardJSON,
	leaked int,
) *ColabJSON {
	wCount := activeCPUWorkers
	return &ColabJSON{
		Target:          TargetHybrid,
		PillarsActive:   sortHybridPillars(pillars),
		ColabGPU:        gpu,
		ColabCPUWorkers: &wCount,
		HighMem:         highMem,
		RemoteBuild:     remoteBuilt,
		VRAMTierRemote:  vramTierRemote,
		CUBefore:        before.Balance,
		CUAfter:         after.Balance,
		CUDelta:         colab.ComputeCUDelta(before.Balance, after.Balance),
		SessionsLeaked:  leaked,
		Shards:          shards,
	}
}

func sortHybridPillars(pillars []string) []string {
	order := map[string]int{
		"local_cpu": 0,
		"local_gpu": 1,
		"colab_cpu": 2,
		"colab_gpu": 3,
	}
	seen := make(map[string]bool, len(pillars))
	out := make([]string, 0, len(pillars))
	for _, p := range pillars {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		oi, okI := order[out[i]]
		oj, okJ := order[out[j]]
		if okI && okJ {
			return oi < oj
		}
		return out[i] < out[j]
	})
	return out
}

type hybridCalcOutcome struct {
	res  protocol.Result
	code int
	err  error
}

type hybridCalcColabMeta struct {
	remoteBuilt bool
	vramTier    string
	pillar      string
}

type hybridColabPairOutcome struct {
	out  hybridCalcOutcome
	meta hybridCalcColabMeta
}

func waitHybridPair(
	localCh <-chan hybridCalcOutcome,
	colabCh <-chan hybridColabPairOutcome,
	cancelPair context.CancelFunc,
) (lRes, cRes hybridCalcOutcome, meta hybridCalcColabMeta) {
	var gotLocal, gotColab bool
	for !gotLocal || !gotColab {
		select {
		case r := <-localCh:
			lRes = r
			gotLocal = true
			if r.code != ExitOK {
				cancelPair()
			}
		case r := <-colabCh:
			cRes = r.out
			meta = r.meta
			gotColab = true
			if r.out.code != ExitOK {
				cancelPair()
			}
		}
	}
	return lRes, cRes, meta
}

func selectPrimaryHybridPairFailure(lRes, cRes hybridCalcOutcome) (hybridCalcOutcome, bool) {
	if lRes.code == ExitOK && cRes.code == ExitOK {
		return hybridCalcOutcome{}, false
	}
	if lRes.code != ExitOK && (cRes.code == ExitOK || lRes.code != ExitCanceled || cRes.code == ExitCanceled) {
		return lRes, true
	}
	return cRes, true
}

func runHybridCalc(ctx context.Context, cfg CalcConfig, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	client, hsum, preCode := prepareHybridSummary(ctx, Command{Action: ActionCalc, Calc: cfg}, cfg.CommonConfig, cfg.N, 0, cfg.Output, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	localSpec, localEng, localMem, lErr := resolveLocalHybridCalcSpec(ctx, cfg, hsum.host, deps)
	if lErr != nil {
		RenderError(stderr, lErr.Error())
		return ExitInfra
	}
	var rawTmp, zstTmp string
	if cfg.Format == FormatBin {
		var tCode int
		var tErr error
		rawTmp, zstTmp, tCode, tErr = prepareCalcTempOutputs(cfg, stderr)
		if tErr != nil {
			return tCode
		}
		defer protocol.CleanupTempFiles(rawTmp, zstTmp)
	}
	provRes, provCode := provisionHybridCluster(ctx, client, hsum, cfg.Colab.Keep, stderr)
	if provCode != ExitOK {
		return provCode
	}

	breaker := colab.NewWallClockBreaker(hsum.profile.MaxCU, hsum.before.RatePerHour, hsum.profile.EffectiveRatePerHr, provRes.Guard, stderr)
	monCtx, stopBreaker := breaker.Start(ctx)
	succeeded := false
	defer func() {
		if !succeeded {
			stopBreaker()
			_ = provRes.Guard.Close()
		}
	}()

	lRes, cRes, cMeta := executeHybridCalcPair(monCtx, client, provRes, breaker, cfg, localSpec, localEng, localMem, rawTmp, deps)
	if code := verifyHybridCalcOutcome(ctx, cfg, lRes, cRes, breaker, rawTmp, zstTmp, stdout, stderr); code != ExitOK {
		return code
	}

	li := lRes.res.Items[0]
	succeeded = true
	stopBreaker()
	afterUsage, leaked, leakErr := finalizeHybridCluster(ctx, client, provRes.Guard, collectClusterSessionNames(provRes), cfg.Colab.Keep, hsum.before, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	pillars := collectCalcPillars(localSpec.isCUDA, cMeta.pillar, provRes)
	meta := buildHybridColabSummary(
		hsum.before, afterUsage, hsum.gpu, provRes.ActiveCPUWorkers,
		hsum.cpuHighMem || hsum.gpuHighMem, cfg.Colab.RemoteBuild || cMeta.remoteBuilt, cMeta.vramTier,
		pillars, nil, leaked,
	)
	return emitColabCalcOutput(cfg, li, lRes.res, meta, "", wallStart, stdout, stderr)
}

func verifyHybridCalcOutcome(
	ctx context.Context,
	cfg CalcConfig,
	lRes, cRes hybridCalcOutcome,
	breaker *colab.WallClockBreaker,
	rawTmp, zstTmp string,
	stdout, stderr io.Writer,
) int {
	if code := checkHybridCalcPairErrors(lRes, cRes, breaker, stderr); code != ExitOK {
		return code
	}
	li, ci := lRes.res.Items[0], cRes.res.Items[0]
	if li.Bitlen != ci.Bitlen || li.NumLimbs != ci.NumLimbs || li.SHA256 != ci.SHA256 {
		RenderError(stderr, fmt.Sprintf("verification failed: hybrid cross-certification SHA-256 mismatch (local=%s colab=%s)", li.SHA256, ci.SHA256))
		return ExitVerify
	}
	if cfg.Format == FormatBin || cfg.Format == FormatSci {
		return commitCalcOutputs(ctx, cfg, li.Sci, rawTmp, zstTmp, stdout, stderr)
	}
	return ExitOK
}

func provisionHybridCluster(
	ctx context.Context,
	client *colab.Client,
	hsum hybridConfigSummary,
	keep bool,
	stderr io.Writer,
) (provRes *colab.ClusterProvisionResult, code int) {
	provRes, provErr := colab.ProvisionCluster(ctx, client, colab.ClusterProvisionOptions{
		GPUAccelerator: hsum.gpu,
		GPUHighMem:     hsum.gpuHighMem,
		CPUWorkers:     hsum.cpuWorkers,
		CPUHighMem:     hsum.cpuHighMem,
		Keep:           keep,
		HybridMode:     true,
	}, stderr)
	if provErr != nil {
		RenderError(stderr, provErr.Error())
		return nil, mapColabErrToExit(provErr)
	}
	for _, w := range provRes.Warnings {
		RenderWarning(stderr, w)
	}
	return provRes, ExitOK
}

func executeHybridCalcPair(
	monCtx context.Context,
	client *colab.Client,
	provRes *colab.ClusterProvisionResult,
	breaker *colab.WallClockBreaker,
	cfg CalcConfig,
	localSpec hybridWorkerSpec,
	localEng, localMem, rawTmp string,
	deps colabExecDeps,
) (lRes, cRes hybridCalcOutcome, meta hybridCalcColabMeta) {
	pairCtx, cancelPair := context.WithCancel(monCtx)
	defer cancelPair()

	localCh := make(chan hybridCalcOutcome, 1)
	colabCh := make(chan hybridColabPairOutcome, 1)

	go func() {
		args, aErr := buildCalcWorkerArgs(pairCtx, localSpec.spec, cfg, localMem, rawTmp)
		if aErr != nil {
			localCh <- hybridCalcOutcome{code: ExitInfra, err: aErr}
			return
		}
		protoCfg := protocol.Config{
			Mode: protocol.ModeCalc, Targets: []uint64{cfg.N}, Precision: cfg.Precision,
			ExpectedEngine: expectedWorkerEngine(localEng), PrimeSource: deps.randomPrimes,
		}
		res, code, err := invokeLocalHybridWorker(pairCtx, deps, localSpec, args, protoCfg, true)
		localCh <- hybridCalcOutcome{res: res, code: code, err: err}
	}()

	go func() {
		pw, pErr := deployPrimaryHybridWorker(pairCtx, client, provRes, cfg.CommonConfig, cfg.N, false, deps)
		if pErr != nil {
			colabCh <- hybridColabPairOutcome{out: hybridCalcOutcome{code: mapColabExecFailure(breaker, pErr), err: pErr}}
			return
		}
		cMeta := hybridCalcColabMeta{remoteBuilt: pw.remoteBuilt, vramTier: pw.vramTier, pillar: "colab_cpu"}
		if pw.useCUDA {
			cMeta.pillar = "colab_gpu"
		}
		cCfg := cfg
		cCfg.Format = FormatNone
		cCfg.Output = ""
		protoCfg := protocol.Config{
			Mode: protocol.ModeCalc, Targets: []uint64{cfg.N}, Precision: cfg.Precision,
			ExpectedEngine: expectedColabCalcEngine(pw.useCUDA), PrimeSource: deps.randomPrimes,
		}
		res, code, err := runRemoteWorkerIPC(pairCtx, client, pw.session, pw.binPath, buildColabCalcArgs(cCfg, ""), protoCfg, true)
		colabCh <- hybridColabPairOutcome{out: hybridCalcOutcome{res: res, code: code, err: err}, meta: cMeta}
	}()

	return waitHybridPair(localCh, colabCh, cancelPair)
}

func checkHybridCalcPairErrors(lRes, cRes hybridCalcOutcome, breaker *colab.WallClockBreaker, stderr io.Writer) int {
	if breaker.Tripped() {
		RenderError(stderr, breaker.Err().Error())
		return ExitCanceled
	}
	if fail, hasFail := selectPrimaryHybridPairFailure(lRes, cRes); hasFail {
		RenderError(stderr, errMsgOrCode(fail.err, fail.code))
		return fail.code
	}
	if len(lRes.res.Items) != 1 || len(cRes.res.Items) != 1 {
		RenderError(stderr, "verification failed: hybrid calc missing verified item")
		return ExitVerify
	}
	return ExitOK
}

func collectCalcPillars(localCUDA bool, colabPillar string, provRes *colab.ClusterProvisionResult) []string {
	localPillar := "local_cpu"
	if localCUDA {
		localPillar = "local_gpu"
	}
	pillars := []string{localPillar, colabPillar}
	if provRes.GPUWorker != nil && colabPillar != "colab_gpu" {
		pillars = append(pillars, "colab_gpu")
	}
	if provRes.ActiveCPUWorkers > 0 && colabPillar != "colab_cpu" {
		pillars = append(pillars, "colab_cpu")
	}
	return pillars
}

func runHybridList(ctx context.Context, cfg ListConfig, deps colabExecDeps, stdin io.Reader, stdout, stderr io.Writer) int {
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
	client, hsum, preCode := prepareHybridSummary(ctx, Command{Action: ActionList, List: cfg}, cfg.CommonConfig, maxN, 0, cfg.Output, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	localSpec, localEng, lErr := resolveLocalHybridListSpec(ctx, cfg, maxN, hsum.host, deps)
	if lErr != nil {
		RenderError(stderr, lErr.Error())
		return ExitInfra
	}

	var rawTmp, zstTmp string
	if cfg.Format == FormatBin {
		var tCode int
		var dErr error
		rawTmp, zstTmp, tCode, dErr = prepareListTempOutputs(cfg, plan.TotalBytes, stderr)
		if dErr != nil {
			return tCode
		}
		defer protocol.CleanupTempFiles(rawTmp, zstTmp)
	}
	return executeHybridListCluster(ctx, cfg, plan, uniqueTargets, maxN, client, hsum, localSpec, localEng, rawTmp, zstTmp, wallStart, deps, stdout, stderr)
}

func executeHybridListCluster(
	ctx context.Context,
	cfg ListConfig,
	plan dag.Plan,
	uniqueTargets []uint64,
	maxN uint64,
	client *colab.Client,
	hsum hybridConfigSummary,
	localSpec hybridWorkerSpec,
	localEng, rawTmp, zstTmp string,
	wallStart time.Time,
	deps colabExecDeps,
	stdout, stderr io.Writer,
) int {
	planPath, planSHA, wpErr := protocol.WriteDAGPlanFile("", plan)
	if wpErr != nil {
		RenderError(stderr, wpErr.Error())
		return ExitInfra
	}
	defer protocol.CleanupTempFiles(planPath)
	planBytes, rErr := os.ReadFile(planPath)
	if rErr != nil {
		RenderError(stderr, rErr.Error())
		return ExitInfra
	}
	provRes, provCode := provisionHybridCluster(ctx, client, hsum, cfg.Colab.Keep, stderr)
	if provCode != ExitOK {
		return provCode
	}

	breaker := colab.NewWallClockBreaker(hsum.profile.MaxCU, hsum.before.RatePerHour, hsum.profile.EffectiveRatePerHr, provRes.Guard, stderr)
	monCtx, stopBreaker := breaker.Start(ctx)
	succeeded := false
	defer func() {
		if !succeeded {
			stopBreaker()
			_ = provRes.Guard.Close()
		}
	}()

	lRes, cRes, cMeta := runHybridListPair(monCtx, client, provRes, breaker, cfg, plan, uniqueTargets, maxN, planPath, planSHA, planBytes, localSpec, localEng, rawTmp, deps)
	if code := checkHybridListErrors(lRes, cRes, breaker, stderr); code != ExitOK {
		return code
	}
	orderedLocal, crossCode := verifyHybridListParity(plan, lRes.res.Items, cRes.res.Items, stderr)
	if crossCode != ExitOK {
		return crossCode
	}
	if cCode := commitListOutputs(ctx, cfg, orderedLocal, rawTmp, zstTmp, stdout, stderr); cCode != ExitOK {
		return cCode
	}
	succeeded = true
	stopBreaker()
	afterUsage, leaked, leakErr := finalizeHybridCluster(ctx, client, provRes.Guard, collectClusterSessionNames(provRes), cfg.Colab.Keep, hsum.before, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return ExitInfra
	}
	localPillar := "local_cpu"
	if localSpec.isCUDA {
		localPillar = "local_gpu"
	}
	meta := buildHybridColabSummary(
		hsum.before, afterUsage, hsum.gpu, provRes.ActiveCPUWorkers,
		hsum.cpuHighMem || hsum.gpuHighMem, cfg.Colab.RemoteBuild || cMeta.remoteBuilt, cMeta.vramTier,
		[]string{localPillar, cMeta.pillar}, nil, leaked,
	)
	return emitColabListOutput(cfg, plan, lRes.res, orderedLocal, meta, wallStart, stdout, stderr)
}

func runHybridListPair(
	monCtx context.Context,
	client *colab.Client,
	provRes *colab.ClusterProvisionResult,
	breaker *colab.WallClockBreaker,
	cfg ListConfig,
	plan dag.Plan,
	uniqueTargets []uint64,
	maxN uint64,
	planPath, planSHA string,
	planBytes []byte,
	localSpec hybridWorkerSpec,
	localEng, rawTmp string,
	deps colabExecDeps,
) (lRes, cRes hybridCalcOutcome, meta hybridCalcColabMeta) {
	pairCtx, cancelPair := context.WithCancel(monCtx)
	defer cancelPair()

	localCh := make(chan hybridCalcOutcome, 1)
	colabCh := make(chan hybridColabPairOutcome, 1)

	go func() {
		wArgs, aErr := buildListWorkerArgs(pairCtx, cfg, localSpec.spec, planPath, rawTmp)
		if aErr != nil {
			localCh <- hybridCalcOutcome{code: ExitInfra, err: aErr}
			return
		}
		protoCfg := protocol.Config{
			Mode: protocol.ModeDagList, Targets: uniqueTargets, DAGPlan: &plan,
			HasPlanFile: true, ExpectedPlanSHA256: planSHA, Precision: cfg.Precision,
			ExpectedEngine: expectedWorkerEngine(localEng), PrimeSource: deps.randomPrimes,
		}
		res, code, err := invokeLocalHybridWorker(pairCtx, deps, localSpec, wArgs, protoCfg, true)
		localCh <- hybridCalcOutcome{res: res, code: code, err: err}
	}()

	go func() {
		pw, pErr := deployPrimaryHybridWorker(pairCtx, client, provRes, cfg.CommonConfig, maxN, false, deps)
		if pErr != nil {
			colabCh <- hybridColabPairOutcome{out: hybridCalcOutcome{code: mapColabExecFailure(breaker, pErr), err: pErr}}
			return
		}
		cMeta := hybridCalcColabMeta{remoteBuilt: pw.remoteBuilt, vramTier: pw.vramTier, pillar: "colab_cpu"}
		if pw.useCUDA {
			cMeta.pillar = "colab_gpu"
		}
		remotePlan := colab.RemoteExportTempPath(randomColabTag("hplan") + ".json")
		if uErr := uploadRemoteBytes(pairCtx, client, pw.session, remotePlan, planBytes); uErr != nil {
			colabCh <- hybridColabPairOutcome{out: hybridCalcOutcome{code: mapColabExecFailure(breaker, uErr), err: uErr}, meta: cMeta}
			return
		}
		defer func() { _ = colab.RemoveRemoteTemp(monCtx, client, pw.session, remotePlan) }()
		cCfg := cfg
		cCfg.Format = FormatNone
		cCfg.Output = ""
		protoCfg := protocol.Config{
			Mode: protocol.ModeDagList, Targets: uniqueTargets, DAGPlan: &plan,
			HasPlanFile: true, ExpectedPlanSHA256: planSHA, Precision: cfg.Precision,
			ExpectedEngine: expectedColabCalcEngine(pw.useCUDA), PrimeSource: deps.randomPrimes,
		}
		res, code, err := runRemoteWorkerIPC(pairCtx, client, pw.session, pw.binPath, buildColabListArgs(cCfg, remotePlan, ""), protoCfg, true)
		colabCh <- hybridColabPairOutcome{out: hybridCalcOutcome{res: res, code: code, err: err}, meta: cMeta}
	}()

	return waitHybridPair(localCh, colabCh, cancelPair)
}

func checkHybridListErrors(lRes, cRes hybridCalcOutcome, breaker *colab.WallClockBreaker, stderr io.Writer) int {
	if breaker.Tripped() {
		RenderError(stderr, breaker.Err().Error())
		return ExitCanceled
	}
	if fail, hasFail := selectPrimaryHybridPairFailure(lRes, cRes); hasFail {
		RenderError(stderr, errMsgOrCode(fail.err, fail.code))
		return fail.code
	}
	return ExitOK
}

func verifyHybridListParity(plan dag.Plan, localItems, colabItems []protocol.VerifiedItem, stderr io.Writer) (ordered []ListItemJSON, code int) {
	orderedLocal, mErr := mapVerifiedItemsInOutputOrder(plan, localItems)
	if mErr != nil {
		RenderError(stderr, mErr.Error())
		return nil, ExitVerify
	}
	orderedColab, mCErr := mapVerifiedItemsInOutputOrder(plan, colabItems)
	if mCErr != nil {
		RenderError(stderr, mCErr.Error())
		return nil, ExitVerify
	}
	if len(orderedLocal) != len(orderedColab) {
		RenderError(stderr, "verification failed: hybrid list milestone count mismatch")
		return nil, ExitVerify
	}
	for i := range orderedLocal {
		if orderedLocal[i].SHA256 != orderedColab[i].SHA256 || orderedLocal[i].Bitlen != orderedColab[i].Bitlen {
			RenderError(stderr, fmt.Sprintf("verification failed: hybrid list SHA-256 mismatch at N=%d", orderedLocal[i].N))
			return nil, ExitVerify
		}
	}
	return orderedLocal, ExitOK
}

func runHybridRangeOrStride(ctx context.Context, cfg RangeConfig, isStride bool, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	step := uint64(1)
	action := ActionRange
	if isStride {
		step = cfg.Step
		action = ActionStride
	}
	streamCount := countStaticTerms(cfg.Start, cfg.End, step)
	client, hsum, preCode := prepareHybridSummary(ctx, Command{Action: action, Range: cfg, Stride: cfg}, cfg.CommonConfig, cfg.End, streamCount, cfg.Output, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}
	localCPUSpec, localCUDASpec, hasLocalGPU, specCode := resolveHybridRangeLocalSpecs(ctx, cfg, isStride, hsum, deps, stderr)
	if specCode != ExitOK {
		return specCode
	}

	workerCount := hybridWorkerCount(hasLocalGPU, hsum)
	chunks := buildHybridChunks(cfg.Start, cfg.End, step, action, DefaultSciPrecision, false, workerCount)
	execRes, execCode := executeHybridPullQueue(ctx, client, cfg.CommonConfig, hsum, chunks, hybridQueueJob{
		action: action, rangeCfg: cfg, isStride: isStride, step: step,
		localCPUSpec: localCPUSpec, localCUDASpec: localCUDASpec, hasLocalGPU: hasLocalGPU,
	}, deps, stderr)
	if execCode != ExitOK {
		return execCode
	}
	if cfg.Format == FormatSci {
		if cCode := commitHybridSciChunks(cfg, execRes.results, stdout, stderr); cCode != ExitOK {
			return cCode
		}
		if cfg.Output == "" && !cfg.JSON {
			return ExitOK
		}
	}
	return emitHybridRangeOutcome(cfg, isStride, step, execRes, wallStart, stdout, stderr)
}

func resolveHybridRangeLocalSpecs(
	ctx context.Context,
	cfg RangeConfig,
	isStride bool,
	hsum hybridConfigSummary,
	deps colabExecDeps,
	stderr io.Writer,
) (localCPUSpec, localCUDASpec hybridWorkerSpec, hasLocalGPU bool, code int) {
	if !isStride && cfg.Engine == EngineCUDA && hsum.gpu == colab.AccelT4 {
		vramFree := applyVRAMEnvOverride(hsum.host.VRAMFreeBytes)
		if vramFree < 20*sysinfo.GiB {
			RenderError(stderr, fmt.Sprintf("CUDA VRAM insufficient for range_hbm.cu on t4 (requested_bytes=%d, free_bytes=%d, >= 20 GiB required)", 20*sysinfo.GiB, vramFree))
			return hybridWorkerSpec{}, hybridWorkerSpec{}, false, ExitInfra
		}
	}
	var cpuErr error
	localCPUSpec, cpuErr = resolveLocalHybridCPUSpec(ctx, cfg.Spill == SpillOn, deps)
	if cpuErr != nil {
		RenderError(stderr, cpuErr.Error())
		return hybridWorkerSpec{}, hybridWorkerSpec{}, false, ExitInfra
	}
	if !isStride && cfg.Format != FormatSci && cfg.Engine != EngineCPU {
		if applyVRAMEnvOverride(hsum.host.VRAMFreeBytes) >= 20*sysinfo.GiB {
			if cs, cErr := selectLocalHybridCUDASpec(ctx, deps); cErr == nil {
				localCUDASpec = cs
				hasLocalGPU = true
			}
		}
	}
	return localCPUSpec, localCUDASpec, hasLocalGPU, ExitOK
}

func emitHybridRangeOutcome(cfg RangeConfig, isStride bool, step uint64, execRes hybridQueueOutcome, wallStart time.Time, stdout, stderr io.Writer) int {
	outObj := assembleHybridRangeJSON(cfg, isStride, step, execRes, wallStart)
	if cfg.JSON {
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		line := fmt.Sprintf("%s %d..%d engine=%s count=%d last_sci=%s cu_delta=%.4f\n",
			outObj.Command, cfg.Start, cfg.End, outObj.Engine, outObj.Count, outObj.LastSci, outObj.Colab.CUDelta)
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func runHybridStream(ctx context.Context, cfg StreamConfig, deps colabExecDeps, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	count := countStaticTerms(cfg.Start, cfg.End, 1)
	client, hsum, preCode := prepareHybridSummary(ctx, Command{Action: ActionStream, Stream: cfg}, cfg.CommonConfig, cfg.End, count, cfg.Output, deps, stderr)
	if preCode != ExitOK {
		return preCode
	}

	localCPUSpec, cpuErr := resolveLocalHybridCPUSpec(ctx, false, deps)
	if cpuErr != nil {
		RenderError(stderr, cpuErr.Error())
		return ExitInfra
	}
	var localCUDASpec hybridWorkerSpec
	hasLocalGPU := false
	if cfg.Engine != EngineCPU {
		if cs, cErr := selectLocalHybridCUDASpec(ctx, deps); cErr == nil {
			localCUDASpec = cs
			hasLocalGPU = true
		}
	}

	workerCount := hybridWorkerCount(hasLocalGPU, hsum)
	chunks := buildHybridChunks(cfg.Start, cfg.End, 1, ActionStream, cfg.Precision, cfg.PrecisionSet, workerCount)
	execRes, execCode := executeHybridPullQueue(ctx, client, cfg.CommonConfig, hsum, chunks, hybridQueueJob{
		action: ActionStream, streamCfg: cfg, step: 1,
		localCPUSpec: localCPUSpec, localCUDASpec: localCUDASpec, hasLocalGPU: hasLocalGPU,
	}, deps, stderr)
	if execCode != ExitOK {
		return execCode
	}
	outObj := assembleHybridStreamJSON(cfg, execRes, wallStart)
	if cfg.JSON {
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if !cfg.Quiet {
		digestStr := ""
		if outObj.Digest != nil {
			digestStr = fmt.Sprintf(" digest=%s/%s/%s", outObj.Digest.Xor64, outObj.Digest.Sum64, outObj.Digest.IndexedMixXor64)
		}
		line := fmt.Sprintf("stream %d..%d engine=%s count=%d%s cu_delta=%.4f\n",
			cfg.Start, cfg.End, outObj.Engine, outObj.Count, digestStr, outObj.Colab.CUDelta)
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func hybridWorkerCount(hasLocalGPU bool, hsum hybridConfigSummary) int {
	workerCount := 1 + hsum.cpuWorkers
	if hasLocalGPU {
		workerCount++
	}
	if colab.IsGPUAccelerator(hsum.gpu) {
		workerCount++
	}
	return workerCount
}

type hybridQueueJob struct {
	action        Action
	rangeCfg      RangeConfig
	streamCfg     StreamConfig
	isStride      bool
	step          uint64
	localCPUSpec  hybridWorkerSpec
	localCUDASpec hybridWorkerSpec
	hasLocalGPU   bool
}

type hybridQueueOutcome struct {
	results    []chunkResult
	collabMeta *ColabJSON
}

type hybridQueueState struct {
	ctx            context.Context
	cancel         context.CancelFunc
	client         *colab.Client
	common         CommonConfig
	hsum           hybridConfigSummary
	job            hybridQueueJob
	deps           colabExecDeps
	queue          *hybridChunkQueue
	guard          *colab.ClusterGuard
	breaker        *colab.WallClockBreaker
	stderr         io.Writer
	mu             sync.Mutex
	results        []chunkResult
	pillars        []string
	ownedSessions  []string
	activeCPUW     int
	remoteBuilt    bool
	vramTierRemote string
	firstErr       error
	firstCode      int
}

func (s *hybridQueueState) recordErr(code int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.firstErr == nil && err != nil {
		s.firstErr = err
		s.firstCode = code
		s.cancel()
	}
}

func (s *hybridQueueState) recordResult(cr chunkResult) {
	s.mu.Lock()
	s.results = append(s.results, cr)
	s.mu.Unlock()
}

func (s *hybridQueueState) addPillar(p string) {
	s.mu.Lock()
	s.pillars = append(s.pillars, p)
	s.mu.Unlock()
}

func executeHybridPullQueue(
	ctx context.Context,
	client *colab.Client,
	common CommonConfig,
	hsum hybridConfigSummary,
	chunks []workChunk,
	job hybridQueueJob,
	deps colabExecDeps,
	stderr io.Writer,
) (out hybridQueueOutcome, code int) {
	guard := colab.NewClusterGuard()
	breaker := colab.NewWallClockBreaker(hsum.profile.MaxCU, hsum.before.RatePerHour, hsum.profile.EffectiveRatePerHr, guard, stderr)
	monCtx, stopBreaker := breaker.Start(ctx)
	poolCtx, cancelPool := context.WithCancel(monCtx)
	defer func() {
		cancelPool()
		stopBreaker()
	}()

	st := &hybridQueueState{
		ctx: poolCtx, cancel: cancelPool, client: client, common: common, hsum: hsum,
		job: job, deps: deps, queue: newHybridChunkQueue(chunks), guard: guard,
		breaker: breaker, stderr: stderr, results: make([]chunkResult, 0, len(chunks)),
		pillars: make([]string, 0, 4),
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_ = guard.Close()
		}
	}()

	var wg sync.WaitGroup
	st.launchLocalPillars(&wg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		st.launchColabClusterPillars()
	}()
	wg.Wait()

	if code := st.checkFailure(len(chunks)); code != ExitOK {
		return hybridQueueOutcome{}, code
	}
	sort.Slice(st.results, func(i, j int) bool { return st.results[i].chunk.index < st.results[j].chunk.index })
	succeeded = true
	stopBreaker()
	afterUsage, leaked, leakErr := finalizeHybridCluster(ctx, client, guard, st.ownedSessions, common.Colab.Keep, hsum.before, stderr)
	if leakErr != nil {
		RenderError(stderr, leakErr.Error())
		return hybridQueueOutcome{}, ExitInfra
	}
	meta := buildHybridColabSummary(
		hsum.before, afterUsage, hsum.gpu, st.activeCPUW,
		hsum.cpuHighMem || hsum.gpuHighMem, common.Colab.RemoteBuild || st.remoteBuilt, st.vramTierRemote,
		st.pillars, buildSortedShards(st.results), leaked,
	)
	return hybridQueueOutcome{results: st.results, collabMeta: meta}, ExitOK
}

func (s *hybridQueueState) launchLocalPillars(wg *sync.WaitGroup) {
	s.addPillar("local_cpu")
	wg.Add(1)
	go func() {
		defer wg.Done()
		runLocalHybridQueueWorker(s.ctx, "local_cpu", s.job.localCPUSpec, s.queue, s.job, s.deps, s.recordResult, s.recordErr)
	}()
	if s.job.hasLocalGPU {
		s.addPillar("local_gpu")
		wg.Add(1)
		go func() {
			defer wg.Done()
			runLocalHybridQueueWorker(s.ctx, "local_gpu", s.job.localCUDASpec, s.queue, s.job, s.deps, s.recordResult, s.recordErr)
		}()
	}
}

func (s *hybridQueueState) launchColabClusterPillars() {
	provRes, provErr := colab.ProvisionCluster(s.ctx, s.client, colab.ClusterProvisionOptions{
		GPUAccelerator: s.hsum.gpu, GPUHighMem: s.hsum.gpuHighMem,
		CPUWorkers: s.hsum.cpuWorkers, CPUHighMem: s.hsum.cpuHighMem,
		Keep: s.common.Colab.Keep, HybridMode: true,
	}, s.stderr)
	if provErr != nil {
		s.recordErr(mapColabExecFailure(s.breaker, provErr), provErr)
		return
	}
	for _, g := range provRes.Guard.Guards() {
		s.guard.Add(g)
	}
	s.mu.Lock()
	s.ownedSessions = collectClusterSessionNames(provRes)
	s.activeCPUW = provRes.ActiveCPUWorkers
	s.mu.Unlock()
	for _, w := range provRes.Warnings {
		RenderWarning(s.stderr, w)
	}

	var colabWG sync.WaitGroup
	if provRes.GPUWorker != nil {
		colabWG.Add(1)
		go s.runColabGPUQueuePillar(&colabWG, *provRes.GPUWorker)
	}
	for _, cw := range provRes.CPUWorkers {
		colabWG.Add(1)
		go s.runColabCPUQueuePillar(&colabWG, cw)
	}
	colabWG.Wait()
}

func (s *hybridQueueState) runColabGPUQueuePillar(wg *sync.WaitGroup, w colab.ProvisionedWorker) {
	defer wg.Done()
	useCUDA := s.job.action != ActionStride && (s.job.action != ActionRange || (w.Accelerator != colab.AccelT4 && s.job.rangeCfg.Format != FormatSci))
	var binPath string
	var built bool
	var err error
	if useCUDA {
		var dr colab.DeployResult
		dr, err = colab.DeployCUDAWorker(s.ctx, s.client, colab.CUDADeployOptions{
			Session: w.Session, LocalBinaryPath: s.deps.cudaLinuxBin, RepoRoot: s.deps.repoRoot,
			RemotePath: colab.RemoteWorkerPath("fibcpugpu-cuda"), ForceRemoteBuild: s.common.Colab.RemoteBuild,
		})
		binPath = dr.RemotePath
		built = dr.RemoteBuilt
	} else {
		var dr colab.DeployResult
		dr, err = colab.EnsureBinaryDeployed(s.ctx, s.client, colab.DeployOptions{
			Session: w.Session, LocalPath: s.deps.cpuLinuxBin, RemotePath: colab.RemoteWorkerPath("fibcpugpu-cpu"),
		})
		binPath = dr.RemotePath
	}
	if err != nil {
		s.recordErr(mapColabExecFailure(s.breaker, err), err)
		return
	}
	if built {
		s.mu.Lock()
		s.remoteBuilt = true
		s.mu.Unlock()
	}
	s.addPillar("colab_gpu")
	runRemoteHybridQueueWorker(s.ctx, s.client, w.Session, "colab_gpu", binPath, useCUDA, s.queue, s.job, s.recordResult, s.recordErr)
}

func (s *hybridQueueState) runColabCPUQueuePillar(wg *sync.WaitGroup, w colab.ProvisionedWorker) {
	defer wg.Done()
	dr, err := colab.EnsureBinaryDeployed(s.ctx, s.client, colab.DeployOptions{
		Session: w.Session, LocalPath: s.deps.cpuLinuxBin, RemotePath: colab.RemoteWorkerPath("fibcpugpu-cpu"),
	})
	if err != nil {
		s.recordErr(mapColabExecFailure(s.breaker, err), err)
		return
	}
	s.addPillar("colab_cpu")
	runRemoteHybridQueueWorker(s.ctx, s.client, w.Session, "colab_cpu", dr.RemotePath, false, s.queue, s.job, s.recordResult, s.recordErr)
}

func (s *hybridQueueState) checkFailure(expectedChunks int) int {
	if s.breaker.Tripped() {
		RenderError(s.stderr, s.breaker.Err().Error())
		return ExitCanceled
	}
	if s.firstErr != nil || s.firstCode != ExitOK {
		RenderError(s.stderr, errMsgOrCode(s.firstErr, s.firstCode))
		if s.firstCode == ExitOK {
			return ExitInfra
		}
		return s.firstCode
	}
	if len(s.results) != expectedChunks {
		RenderError(s.stderr, fmt.Sprintf("hybrid execution incomplete: completed %d/%d chunks", len(s.results), expectedChunks))
		return ExitInfra
	}
	return ExitOK
}

func runLocalHybridQueueWorker(
	ctx context.Context,
	pillar string,
	spec hybridWorkerSpec,
	queue *hybridChunkQueue,
	job hybridQueueJob,
	deps colabExecDeps,
	recordResult func(chunkResult),
	recordErr func(int, error),
) {
	for {
		if ctx.Err() != nil {
			return
		}
		ch, ok := queue.pop()
		if !ok {
			return
		}
		cr, code, err := executeSingleLocalChunk(ctx, pillar, spec, ch, job, deps)
		if err != nil || code != ExitOK {
			recordErr(code, err)
			return
		}
		recordResult(cr)
	}
}

func executeSingleLocalChunk(
	ctx context.Context,
	pillar string,
	spec hybridWorkerSpec,
	ch workChunk,
	job hybridQueueJob,
	deps colabExecDeps,
) (chunkResult, int, error) {
	if job.action == ActionStream {
		c := job.streamCfg
		c.Start = ch.start
		c.End = ch.end
		c.Output = ""
		expectedEng := "cpu-stream"
		if spec.isCUDA {
			expectedEng = "cuda-stream"
		}
		protoCfg := protocol.Config{
			Mode: protocol.ModeStream, Start: ch.start, End: ch.end,
			Format: c.Format, Precision: c.Precision, ExpectedEngine: expectedEng,
		}
		res, code, err := invokeLocalHybridWorker(ctx, deps, spec, buildStreamWorkerArgs(c), protoCfg, false)
		if code != ExitOK {
			return chunkResult{}, code, err
		}
		return makeChunkResult(pillar, ch, res, ""), ExitOK, nil
	}

	c := job.rangeCfg
	c.Start = ch.start
	c.End = ch.end
	var tmpSci string
	if c.Format == FormatSci {
		tmp, err := createReservedTempPath("")
		if err != nil {
			return chunkResult{}, ExitInfra, err
		}
		tmpSci = tmp
	}
	args := buildRangeWorkerArgsForEngine(c, job.isStride, job.step, spec.isCUDA)
	if tmpSci != "" {
		wslOut, wErr := translateWorkerPathArg(ctx, spec.spec, tmpSci)
		if wErr != nil {
			protocol.CleanupTempFiles(tmpSci)
			return chunkResult{}, ExitInfra, wErr
		}
		args = append(args, "--out", wslOut)
	}
	protoCfg := buildRangeProtoConfig(c, job.isStride, job.step)
	protoCfg.Format = c.Format
	if spec.isCUDA {
		protoCfg.ExpectedEngine = "cuda-range-hbm"
		if !job.isStride {
			protoCfg.Step = 0
		}
	}
	res, code, err := invokeLocalHybridWorker(ctx, deps, spec, args, protoCfg, false)
	if code != ExitOK {
		protocol.CleanupTempFiles(tmpSci)
		return chunkResult{}, code, err
	}
	return makeChunkResult(pillar, ch, res, tmpSci), ExitOK, nil
}

func runRemoteHybridQueueWorker(
	ctx context.Context,
	client *colab.Client,
	session, pillar, binPath string,
	useCUDA bool,
	queue *hybridChunkQueue,
	job hybridQueueJob,
	recordResult func(chunkResult),
	recordErr func(int, error),
) {
	for {
		if ctx.Err() != nil {
			return
		}
		ch, ok := queue.pop()
		if !ok {
			return
		}
		cr, code, err := executeSingleRemoteChunk(ctx, client, session, pillar, binPath, useCUDA, ch, job)
		if err != nil || code != ExitOK {
			recordErr(code, err)
			return
		}
		recordResult(cr)
	}
}

func executeSingleRemoteChunk(
	ctx context.Context,
	client *colab.Client,
	session, pillar, binPath string,
	useCUDA bool,
	ch workChunk,
	job hybridQueueJob,
) (chunkResult, int, error) {
	if job.action == ActionStream {
		c := job.streamCfg
		c.Start = ch.start
		c.End = ch.end
		c.Output = ""
		expectedEng := "cpu-stream"
		if useCUDA {
			expectedEng = "cuda-stream"
		}
		protoCfg := protocol.Config{
			Mode: protocol.ModeStream, Start: ch.start, End: ch.end,
			Format: c.Format, Precision: c.Precision, ExpectedEngine: expectedEng,
		}
		res, code, err := runRemoteWorkerIPC(ctx, client, session, binPath, buildStreamWorkerArgs(c), protoCfg, false)
		if code != ExitOK {
			return chunkResult{}, code, err
		}
		return makeChunkResult(pillar, ch, res, ""), ExitOK, nil
	}

	c := job.rangeCfg
	c.Start = ch.start
	c.End = ch.end
	var tmpSci, remoteOut string
	if c.Format == FormatSci {
		var err error
		tmpSci, err = createReservedTempPath("")
		if err != nil {
			return chunkResult{}, ExitInfra, err
		}
		remoteOut = colab.RemoteExportTempPath(randomColabTag("chunk") + ".sci")
		defer func() { _ = colab.RemoveRemoteTemp(ctx, client, session, remoteOut) }()
	}
	args := buildRangeWorkerArgsForEngine(c, job.isStride, job.step, useCUDA)
	if remoteOut != "" {
		args = append(args, "--out", remoteOut)
	}
	protoCfg := buildRangeProtoConfig(c, job.isStride, job.step)
	protoCfg.Format = c.Format
	if useCUDA {
		protoCfg.ExpectedEngine = "cuda-range-hbm"
		if !job.isStride {
			protoCfg.Step = 0
		}
	}
	res, code, err := runRemoteWorkerIPC(ctx, client, session, binPath, args, protoCfg, false)
	if code != ExitOK {
		protocol.CleanupTempFiles(tmpSci)
		return chunkResult{}, code, err
	}
	if remoteOut != "" {
		if sErr := colab.StreamRemoteFile(ctx, client, colab.ExportOptions{
			Session: session, RemotePath: remoteOut, LocalPath: tmpSci,
		}); sErr != nil {
			protocol.CleanupTempFiles(tmpSci)
			return chunkResult{}, mapColabErrToExit(sErr), sErr
		}
	}
	return makeChunkResult(pillar, ch, res, tmpSci), ExitOK, nil
}

func makeChunkResult(pillar string, ch workChunk, res protocol.Result, localSci string) chunkResult {
	cnt := ch.expected
	if res.Done.Count != nil {
		cnt = *res.Done.Count
	}
	return chunkResult{
		chunk: ch,
		shard: ColabShardJSON{
			Pillar: pillar, Start: ch.start, End: ch.end, Count: cnt, ComputeMS: res.Done.TotalComputeMS,
		},
		res:      res,
		localSci: localSci,
	}
}

func buildHybridChunks(start, end, step uint64, action Action, prec int, precSet bool, workerCount int) []workChunk {
	total := countStaticTerms(start, end, step)
	if total == 0 {
		return nil
	}
	if action == ActionStream {
		return buildAlignedStreamChunks(start, end, total, prec, precSet, workerCount)
	}
	targetChunks := max(workerCount*4, 8)
	if total < uint64(targetChunks) && total <= math.MaxInt {
		targetChunks = int(total)
	}
	base := total / uint64(targetChunks)
	rem := total % uint64(targetChunks)
	chunks := make([]workChunk, 0, targetChunks)
	var termOffset uint64
	for i := range targetChunks {
		sz := base
		if uint64(i) < rem {
			sz++
		}
		chunks = append(chunks, workChunk{
			index: i, start: start + termOffset*step, end: start + (termOffset+sz-1)*step,
			step: step, expected: sz,
		})
		termOffset += sz
	}
	return chunks
}

func buildAlignedStreamChunks(start, end, total uint64, prec int, precSet bool, workerCount int) []workChunk {
	if precSet && prec == 34 {
		if total <= streamAnchorInterval {
			return []workChunk{{index: 0, start: start, end: end, step: 1, expected: total}}
		}
		targetChunks := max(workerCount*4, 8)
		desired := max(streamAnchorInterval, ((total/uint64(targetChunks))+streamAnchorInterval-1)/streamAnchorInterval*streamAnchorInterval)
		chunks := make([]workChunk, 0, targetChunks+1)
		cur := start
		for idx := 0; cur <= end; idx++ {
			nextMult := ((cur / desired) + 1) * desired
			if nextMult%streamAnchorInterval != 0 {
				nextMult = ((nextMult / streamAnchorInterval) + 1) * streamAnchorInterval
			}
			cEnd := end
			if nextMult > cur && nextMult-1 < end {
				cEnd = nextMult - 1
			}
			chunks = append(chunks, workChunk{index: idx, start: cur, end: cEnd, step: 1, expected: (cEnd - cur) + 1})
			if cEnd == end {
				break
			}
			cur = cEnd + 1
		}
		return chunks
	}
	return buildHybridChunks(start, end, 1, ActionRange, prec, false, workerCount)
}

func assembleHybridRangeJSON(cfg RangeConfig, isStride bool, step uint64, out hybridQueueOutcome, wallStart time.Time) RangeJSON {
	cmdName := "range"
	if isStride {
		cmdName = "stride"
	}
	var totalCount, totalBits uint64
	var seedMS, stepMS, computeMS float64
	digests := make([]oracle.StreamDigest, 0, len(out.results))
	effStep := step
	if effStep == 0 {
		effStep = 1
	}
	lastTerm := cfg.Start
	if cfg.End >= cfg.Start {
		lastTerm = cfg.Start + ((cfg.End-cfg.Start)/effStep)*effStep
	}
	var lastBitlen uint64
	var lastSci string
	for i := range out.results {
		cr := &out.results[i]
		totalCount += cr.shard.Count
		if cr.res.Done.TotalBits != nil {
			totalBits += *cr.res.Done.TotalBits
		}
		if i == 0 && cr.res.Done.SeedMS != nil {
			seedMS = *cr.res.Done.SeedMS
		}
		if cr.res.Done.StepMS != nil {
			stepMS += *cr.res.Done.StepMS
		}
		computeMS += cr.shard.ComputeMS
		if cr.res.Done.Digest != nil {
			if d, err := decodeProtocolDigest(cr.res.Done.Digest); err == nil {
				digests = append(digests, d)
			}
		}
		if cr.chunk.end == lastTerm {
			if cr.res.Done.LastBitlen != nil {
				lastBitlen = *cr.res.Done.LastBitlen
			}
			lastSci = cr.res.Done.LastSci
		}
	}
	var mergedPtr *protocol.DigestSummary
	if cfg.Format == FormatDigest && len(digests) > 0 {
		mergedPtr = encodeProtocolDigest(oracle.MergeDigest3Hash(digests))
	}
	return RangeJSON{
		SchemaVersion: 1, Command: cmdName, Engine: "hybrid-4pillar", MemoryMode: sysinfo.MemoryModeRAM,
		Start: cfg.Start, End: cfg.End, Step: step, Format: cfg.Format,
		Count: totalCount, LastBitlen: lastBitlen, LastSci: lastSci, TotalBits: totalBits,
		Digest: mergedPtr, OutputPath: cfg.Output, SeedMS: seedMS, StepMS: stepMS,
		ComputeMS: computeMS, WallMS: float64(time.Since(wallStart).Microseconds()) / 1000.0,
		Colab: out.collabMeta,
	}
}

func assembleHybridStreamJSON(cfg StreamConfig, out hybridQueueOutcome, wallStart time.Time) StreamJSON {
	var totalCount, totalFallback uint64
	var computeMS float64
	digests := make([]oracle.StreamDigest, 0, len(out.results))
	for i := range out.results {
		cr := &out.results[i]
		totalCount += cr.shard.Count
		if cr.res.Done.FallbackBF512Count != nil {
			totalFallback += *cr.res.Done.FallbackBF512Count
		}
		computeMS += cr.shard.ComputeMS
		if cr.res.Done.Digest != nil {
			if d, err := decodeProtocolDigest(cr.res.Done.Digest); err == nil {
				digests = append(digests, d)
			}
		}
	}
	var mergedPtr *protocol.DigestSummary
	if len(digests) > 0 {
		mergedPtr = encodeProtocolDigest(oracle.MergeDigest3Hash(digests))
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
	return StreamJSON{
		SchemaVersion: 1, Command: "stream", Engine: "hybrid-4pillar",
		Start: cfg.Start, End: cfg.End, Format: cfg.Format, Modulus: modPtr, Precision: precPtr,
		Count: totalCount, Digest: mergedPtr, FallbackBF512Count: totalFallback,
		OutputPath: cfg.Output, ComputeMS: computeMS,
		WallMS: float64(time.Since(wallStart).Microseconds()) / 1000.0, Colab: out.collabMeta,
	}
}

func commitHybridSciChunks(cfg RangeConfig, results []chunkResult, stdout, stderr io.Writer) int {
	defer func() {
		for i := range results {
			if results[i].localSci != "" {
				protocol.CleanupTempFiles(results[i].localSci)
			}
		}
	}()
	mergedTmp, mErr := createReservedTempPath(cfg.Output)
	if mErr != nil {
		RenderError(stderr, mErr.Error())
		return ExitInfra
	}
	defer protocol.CleanupTempFiles(mergedTmp)

	dst, oErr := os.OpenFile(mergedTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if oErr != nil {
		RenderError(stderr, oErr.Error())
		return ExitInfra
	}
	for i := range results {
		if err := appendFileToWriter(dst, results[i].localSci); err != nil {
			_ = dst.Close()
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	if cErr := dst.Close(); cErr != nil {
		RenderError(stderr, cErr.Error())
		return ExitInfra
	}
	return commitColabRangeSci(cfg, mergedTmp, stdout, stderr)
}

func appendFileToWriter(dst io.Writer, srcPath string) error {
	if srcPath == "" {
		return nil
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	_, err = io.Copy(dst, src)
	return err
}

func buildSortedShards(results []chunkResult) []ColabShardJSON {
	shards := make([]ColabShardJSON, len(results))
	for i := range results {
		shards[i] = results[i].shard
	}
	return shards
}

func decodeProtocolDigest(d *protocol.DigestSummary) (oracle.StreamDigest, error) {
	if d == nil {
		return oracle.StreamDigest{}, errors.New("nil digest")
	}
	x, err := strconv.ParseUint(strings.TrimSpace(d.Xor64), 16, 64)
	if err != nil {
		return oracle.StreamDigest{}, err
	}
	s, err := strconv.ParseUint(strings.TrimSpace(d.Sum64), 16, 64)
	if err != nil {
		return oracle.StreamDigest{}, err
	}
	m, err := strconv.ParseUint(strings.TrimSpace(d.IndexedMixXor64), 16, 64)
	if err != nil {
		return oracle.StreamDigest{}, err
	}
	return oracle.StreamDigest{Xor64: x, Sum64: s, IndexedMixXor64: m}, nil
}

func encodeProtocolDigest(d oracle.StreamDigest) *protocol.DigestSummary {
	toHex16 := func(v uint64) string {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], v)
		return hex.EncodeToString(b[:])
	}
	return &protocol.DigestSummary{
		Xor64:           toHex16(d.Xor64),
		Sum64:           toHex16(d.Sum64),
		IndexedMixXor64: toHex16(d.IndexedMixXor64),
	}
}

func resolveLocalHybridCalcSpec(ctx context.Context, cfg CalcConfig, host sysinfo.HostInfo, deps colabExecDeps) (spec hybridWorkerSpec, engine, memMode string, err error) {
	engine = resolveEngine(ctx, ActionCalc, cfg.Engine, cfg.N, 0, 0, deps.workerResolver)
	memMode, ramErr := sysinfo.SelectRAMPolicy(host.MemAvailableBytes, cfg.Spill, estimateCalcPeakRAM(cfg.N))
	if ramErr != nil {
		return hybridWorkerSpec{}, "", "", ramErr
	}
	if engine == EngineCUDA {
		if cs, sErr := selectLocalHybridCUDASpec(ctx, deps); sErr == nil {
			return cs, EngineCUDA, memMode, nil
		} else if cfg.Engine == EngineCUDA {
			return hybridWorkerSpec{}, "", "", sErr
		}
		engine = EngineCPU
	}
	spec, err = resolveLocalHybridCPUSpec(ctx, cfg.Spill == SpillOn || memMode == sysinfo.MemoryModeSpillODirect, deps)
	return spec, engine, memMode, err
}

func resolveLocalHybridListSpec(ctx context.Context, cfg ListConfig, maxN uint64, host sysinfo.HostInfo, deps colabExecDeps) (spec hybridWorkerSpec, engine string, err error) {
	engine = resolveEngine(ctx, ActionList, cfg.Engine, maxN, 0, 0, deps.workerResolver)
	memMode, ramErr := sysinfo.SelectRAMPolicy(host.MemAvailableBytes, cfg.Spill, estimateCalcPeakRAM(maxN))
	if ramErr != nil {
		return hybridWorkerSpec{}, "", ramErr
	}
	if engine == EngineCUDA {
		if cs, sErr := selectLocalHybridCUDASpec(ctx, deps); sErr == nil {
			return cs, EngineCUDA, nil
		} else if cfg.Engine == EngineCUDA {
			return hybridWorkerSpec{}, "", sErr
		}
		engine = EngineCPU
	}
	spec, err = resolveLocalHybridCPUSpec(ctx, cfg.Spill == SpillOn || memMode == sysinfo.MemoryModeSpillODirect, deps)
	return spec, engine, err
}

func resolveLocalHybridCPUSpec(ctx context.Context, needWSL bool, deps colabExecDeps) (hybridWorkerSpec, error) {
	if deps.localRunner != nil {
		return hybridWorkerSpec{spec: cpuWorkerSpec{binPath: "mock-local-cpu"}, isCUDA: false}, nil
	}
	sp, err := selectCPUWorkerSpec(ctx, deps.workerResolver, needWSL)
	return hybridWorkerSpec{spec: sp, isCUDA: false}, err
}

func selectLocalHybridCUDASpec(ctx context.Context, deps colabExecDeps) (hybridWorkerSpec, error) {
	if deps.localRunner != nil {
		return hybridWorkerSpec{spec: cpuWorkerSpec{binPath: "mock-local-cuda"}, isCUDA: true}, nil
	}
	sp, err := selectCUDAWorkerSpec(ctx, deps.workerResolver)
	return hybridWorkerSpec{spec: sp, isCUDA: true}, err
}

func invokeLocalHybridWorker(
	ctx context.Context,
	deps colabExecDeps,
	spec hybridWorkerSpec,
	args []string,
	protoCfg protocol.Config,
	needStdin bool,
) (protocol.Result, int, error) {
	if deps.localRunner != nil {
		return deps.localRunner(ctx, spec.isCUDA, spec.spec, args, protoCfg, needStdin)
	}
	return runWorkerModeA(ctx, spec.spec, args, protoCfg, needStdin)
}

type primaryHybridWorker struct {
	session     string
	useCUDA     bool
	binPath     string
	remoteBuilt bool
	vramTier    string
}

func deployPrimaryHybridWorker(
	ctx context.Context,
	client *colab.Client,
	provRes *colab.ClusterProvisionResult,
	common CommonConfig,
	maxN uint64,
	forceCPU bool,
	deps colabExecDeps,
) (primaryHybridWorker, error) {
	if provRes.GPUWorker != nil && !forceCPU {
		dr, dErr := colab.DeployCUDAWorker(ctx, client, colab.CUDADeployOptions{
			Session: provRes.GPUWorker.Session, LocalBinaryPath: deps.cudaLinuxBin, RepoRoot: deps.repoRoot,
			RemotePath: colab.RemoteWorkerPath("fibcpugpu-cuda"), ForceRemoteBuild: common.Colab.RemoteBuild,
		})
		if dErr != nil {
			return primaryHybridWorker{}, dErr
		}
		tier := probeRemoteVRAMTier(ctx, client, provRes.GPUWorker.Session, provRes.GPUWorker.Accelerator, maxN)
		return primaryHybridWorker{
			session: provRes.GPUWorker.Session, useCUDA: true, binPath: dr.RemotePath,
			remoteBuilt: dr.RemoteBuilt, vramTier: tier,
		}, nil
	}
	var sess string
	switch {
	case len(provRes.CPUWorkers) > 0:
		sess = provRes.CPUWorkers[0].Session
	case provRes.GPUWorker != nil:
		sess = provRes.GPUWorker.Session
	default:
		return primaryHybridWorker{}, fmt.Errorf("%w: no active Colab pillar available", colab.ErrInfra)
	}
	dr, dErr := colab.EnsureBinaryDeployed(ctx, client, colab.DeployOptions{
		Session: sess, LocalPath: deps.cpuLinuxBin, RemotePath: colab.RemoteWorkerPath("fibcpugpu-cpu"),
	})
	if dErr != nil {
		return primaryHybridWorker{}, dErr
	}
	return primaryHybridWorker{session: sess, binPath: dr.RemotePath}, nil
}

func collectClusterSessionNames(provRes *colab.ClusterProvisionResult) []string {
	if provRes == nil {
		return nil
	}
	out := make([]string, 0, 1+len(provRes.CPUWorkers))
	if provRes.GPUWorker != nil {
		out = append(out, provRes.GPUWorker.Session)
	}
	for _, w := range provRes.CPUWorkers {
		out = append(out, w.Session)
	}
	return out
}

func errMsgOrCode(err error, code int) string {
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("worker failed with exit code %d", code)
}

func finalizeHybridCluster(
	ctx context.Context,
	client *colab.Client,
	guard *colab.ClusterGuard,
	owned []string,
	keep bool,
	before colab.UsageInfo,
	stderr io.Writer,
) (after colab.UsageInfo, leaked int, leakErr error) {
	finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), colab.DefaultStopTimeout)
	defer cancel()

	after = before
	if u, uErr := client.Usage(finCtx); uErr == nil {
		after = u
	}
	if keep {
		guard.DisarmAll()
		return after, 0, nil
	}
	if cErr := guard.Close(); cErr != nil {
		RenderWarning(stderr, fmt.Sprintf("colab cleanup warning: %v", cErr))
	}
	leaked, leakErr = countLeakedSessions(finCtx, client, owned)
	if leakErr != nil {
		RenderWarning(stderr, fmt.Sprintf("colab leak check failed: %v", leakErr))
	}
	return after, leaked, leakErr
}
