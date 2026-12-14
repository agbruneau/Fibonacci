package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// ListItemJSON holds one canonical output entry inside ListJSON.
type ListItemJSON struct {
	N        uint64 `json:"n"`
	Bitlen   uint64 `json:"bitlen"`
	NumLimbs uint64 `json:"num_limbs"`
	SHA256   string `json:"sha256"`
	Sci      string `json:"sci"`
	Verified bool   `json:"verified"`
}

// ListJSON holds the canonical schema_version=1 JSON summary for fibcpugpu list --json.
type ListJSON struct {
	SchemaVersion int            `json:"schema_version"`
	Command       string         `json:"command"`
	Engine        string         `json:"engine"`
	MemoryMode    string         `json:"memory_mode"`
	Format        string         `json:"format"`
	Count         int            `json:"count"`
	DAGNodes      int            `json:"dag_nodes"`
	MaxLiveNodes  int            `json:"max_live_nodes"`
	DAGSavingsPct float64        `json:"dag_savings_pct"`
	Items         []ListItemJSON `json:"items"`
	TotalBytes    uint64         `json:"total_bytes"`
	OutputPath    string         `json:"output_path"`
	ComputeMS     float64        `json:"compute_ms"`
	VerifyMS      float64        `json:"verify_ms"`
	WallMS        float64        `json:"wall_ms"`
	Colab         *ColabJSON     `json:"colab,omitempty"`
}

func runList(ctx context.Context, cfg ListConfig, stdin io.Reader, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	requested, ok := resolveListInputs(cfg, stdin, stderr)
	if !ok {
		return ExitUsage
	}

	// FM-21 static guard MUST reject > 256 MiB non-monotonic stdout binary pipes BEFORE any temp files.
	if code := checkStaticPipeReorderGuard(cfg, requested, stderr); code != ExitOK {
		return code
	}

	plan, pErr := dag.BuildPlanWithOptions(requested, cfg.PreserveOrder)
	if pErr != nil {
		RenderError(stderr, pErr.Error())
		return ExitUsage
	}
	uniqueTargets, maxN := extractDAGTargets(plan)

	deps := defaultWorkerDeps(ctx)
	listPlan, ok := resolveListExecution(ctx, cfg, deps, maxN, stderr)
	if !ok {
		return ExitInfra
	}

	rawTmp, zstTmp, dCode, dErr := prepareListTempOutputs(cfg, plan.TotalBytes, stderr)
	if dErr != nil {
		return dCode
	}
	planDir := ""
	if cfg.Output != "" {
		planDir = filepath.Dir(cfg.Output)
	}
	planPath, planSHA, wpErr := protocol.WriteDAGPlanFile(planDir, plan)
	if wpErr != nil {
		protocol.CleanupTempFiles(rawTmp, zstTmp)
		RenderError(stderr, wpErr.Error())
		return ExitInfra
	}
	defer func() {
		protocol.CleanupTempFiles(planPath, rawTmp, zstTmp)
	}()

	workerArgs, wErr := buildListWorkerArgs(ctx, cfg, listPlan.spec, planPath, rawTmp)
	if wErr != nil {
		RenderError(stderr, wErr.Error())
		return ExitInfra
	}
	workerArgs = appendCPUThresholdArgs(workerArgs, listPlan.engine, listPlan.profile, listPlan.hasProfile)

	expectedEng := "cpu-c2"
	if listPlan.engine == EngineCUDA {
		expectedEng = "cuda-3p64"
	}
	protoCfg := protocol.Config{
		Mode:               protocol.ModeDagList,
		Targets:            uniqueTargets,
		DAGPlan:            &plan,
		HasPlanFile:        true,
		ExpectedPlanSHA256: planSHA,
		Precision:          cfg.Precision,
		ExpectedEngine:     expectedEng,
		PlanPath:           planPath,
	}
	res, code, runErr := runWorkerModeA(ctx, listPlan.spec, workerArgs, protoCfg, true)
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}

	orderedItems, mErr := mapVerifiedItemsInOutputOrder(plan, res.Items)
	if mErr != nil {
		RenderError(stderr, mErr.Error())
		return ExitVerify
	}
	if cCode := commitListOutputs(ctx, cfg, orderedItems, rawTmp, zstTmp, stdout, stderr); cCode != ExitOK {
		return cCode
	}
	return emitListSummary(cfg, plan, listPlan.memMode, res, orderedItems, wallStart, stdout, stderr)
}

func resolveListInputs(cfg ListConfig, stdin io.Reader, stderr io.Writer) ([]uint64, bool) {
	if !cfg.UseStdin {
		if len(cfg.Values) == 0 {
			RenderError(stderr, "invalid list arguments: empty index list")
			return nil, false
		}
		return cfg.Values, true
	}
	vals, err := ReadStdinIndices(stdin)
	if err != nil {
		RenderError(stderr, err.Error())
		return nil, false
	}
	if len(vals) == 0 {
		RenderError(stderr, "invalid list --stdin input: no Fibonacci indices provided")
		return nil, false
	}
	return vals, true
}

func checkStaticPipeReorderGuard(cfg ListConfig, requested []uint64, stderr io.Writer) int {
	if cfg.Output != "" || cfg.Format != FormatBin || !cfg.PreserveOrder {
		return ExitOK
	}
	if dag.IsMonotoneNonDecreasing(requested) {
		return ExitOK
	}
	rbBytes, err := dag.ReorderBufferBytes(requested)
	if err != nil {
		RenderError(stderr, err.Error())
		return ExitUsage
	}
	if rbBytes > dag.MaxPipeReorderBytes {
		RenderError(stderr, fmt.Sprintf(
			"invalid list pipe options: non-monotonic --format bin without -o requires %d bytes reorder buffer (> %d byte limit); pass -o <file> or --preserve-order=false",
			rbBytes, dag.MaxPipeReorderBytes,
		))
		return ExitUsage
	}
	return ExitOK
}

func extractDAGTargets(plan dag.Plan) (targets []uint64, maxN uint64) {
	targets = make([]uint64, 0, len(plan.Nodes))
	for i := range plan.Nodes {
		node := &plan.Nodes[i]
		if node.N > maxN {
			maxN = node.N
		}
		if node.IsTarget {
			targets = append(targets, node.N)
		}
	}
	return targets, maxN
}

type listExecPlan struct {
	spec       cpuWorkerSpec
	engine     string
	memMode    string
	profile    bench.Profile
	hasProfile bool
}

func resolveListExecution(
	ctx context.Context,
	cfg ListConfig,
	deps workerResolverDeps,
	maxN uint64,
	stderr io.Writer,
) (listExecPlan, bool) {
	host := sysinfo.ProbeForPaths(ctx, cfg.Output, cfg.SpillDir)
	prof, hasProf := loadCalibratedProfile(host)
	if hasProf && deps.autoCUDAMinN == 0 {
		deps.autoCUDAMinN = prof.Thresholds.AutoCUDAMinN
	}
	engine := resolveEngine(ctx, ActionList, cfg.Engine, maxN, 0, 0, deps)
	peakBytes := estimateCalcPeakRAM(maxN)
	availRAM := host.MemAvailableBytes
	runsInWSL := runtime.GOOS == "windows" && (engine == EngineCUDA || cfg.Spill == SpillOn)
	if runsInWSL && host.WSL2MemAvailBytes > 0 {
		availRAM = host.WSL2MemAvailBytes
	}

	memMode, ramErr := sysinfo.SelectRAMPolicy(availRAM, cfg.Spill, peakBytes)
	if ramErr != nil {
		RenderError(stderr, ramErr.Error())
		return listExecPlan{}, false
	}

	var spec cpuWorkerSpec
	var specErr error
	if engine == EngineCUDA {
		vramFree := applyVRAMEnvOverride(host.VRAMFreeBytes)
		tier, vErr := sysinfo.SelectVRAMTier(vramFree, maxN)
		if vErr != nil {
			RenderError(stderr, vErr.Error())
			return listExecPlan{}, false
		}
		if tier == sysinfo.VRAMTierCiii {
			ciiiReq := sysinfo.ReqTierGuardBytes(sysinfo.VRAMTierCiii, maxN)
			if vramFree < ciiiReq {
				RenderError(stderr, fmt.Sprintf(
					"CUDA VRAM insufficient even for C(iii) Bailey fallback (requested_bytes=%d, free_bytes=%d, mem_available_bytes=%d)",
					ciiiReq, vramFree, availRAM,
				))
				return listExecPlan{}, false
			}
		}
		spec, specErr = selectCUDAWorkerSpec(ctx, deps)
	} else {
		needWSL := runtime.GOOS == "windows" && (cfg.Spill == SpillOn || memMode == sysinfo.MemoryModeSpillODirect)
		spec, specErr = selectCPUWorkerSpec(ctx, deps, needWSL)
	}
	if specErr != nil {
		RenderError(stderr, specErr.Error())
		return listExecPlan{}, false
	}
	return listExecPlan{
		spec:       spec,
		engine:     engine,
		memMode:    memMode,
		profile:    prof,
		hasProfile: hasProf,
	}, true
}

func prepareListTempOutputs(cfg ListConfig, reqBytes uint64, stderr io.Writer) (rawTmp, zstTmp string, code int, err error) {
	if cfg.Format != FormatBin {
		return "", "", ExitOK, nil
	}
	if cfg.Output == "" {
		tmpR, rErr := createReservedTempPath(filepath.Join(os.TempDir(), "fibcpugpu_list.fibc"))
		if rErr != nil {
			RenderError(stderr, rErr.Error())
			return "", "", ExitInfra, rErr
		}
		if dErr := sysinfo.CheckDiskBudget(tmpR, reqBytes, false, false); dErr != nil {
			protocol.CleanupTempFiles(tmpR)
			RenderError(stderr, dErr.Error())
			return "", "", ExitInfra, dErr
		}
		return tmpR, "", ExitOK, nil
	}

	rawAnchor := cfg.Output
	if cfg.Zstd {
		rawAnchor = strings.TrimSuffix(cfg.Output, ".zst")
		if rawAnchor == cfg.Output || rawAnchor == "" {
			rawAnchor = cfg.Output + ".raw"
		}
	}
	tmpR, rErr := createReservedTempPath(rawAnchor)
	if rErr != nil {
		RenderError(stderr, rErr.Error())
		return "", "", ExitInfra, rErr
	}
	if !cfg.Zstd {
		if dErr := sysinfo.CheckDiskBudget(tmpR, reqBytes, false, false); dErr != nil {
			protocol.CleanupTempFiles(tmpR)
			RenderError(stderr, dErr.Error())
			return "", "", ExitInfra, dErr
		}
		return tmpR, "", ExitOK, nil
	}
	tmpZ, zErr := createReservedTempPath(cfg.Output)
	if zErr != nil {
		protocol.CleanupTempFiles(tmpR)
		RenderError(stderr, zErr.Error())
		return "", "", ExitInfra, zErr
	}
	if dErr := sysinfo.CheckDiskBudgetPair(tmpR, cfg.Output, reqBytes, false, false); dErr != nil {
		protocol.CleanupTempFiles(tmpR, tmpZ)
		RenderError(stderr, dErr.Error())
		return "", "", ExitInfra, dErr
	}
	return tmpR, tmpZ, ExitOK, nil
}

func buildListWorkerArgs(ctx context.Context, cfg ListConfig, spec cpuWorkerSpec, planPath, rawTmp string) ([]string, error) {
	workerPlanPath, err := translateWorkerPathArg(ctx, spec, planPath)
	if err != nil {
		return nil, err
	}
	workerSpillDir := cfg.SpillDir
	if spec.useWSL {
		if workerSpillDir == "" {
			workerSpillDir = "/tmp"
		} else if workerSpillDir, err = translateWorkerPathArg(ctx, spec, workerSpillDir); err != nil {
			return nil, err
		}
	}
	workerFormat := "json"
	if cfg.Format == FormatBin {
		workerFormat = FormatBin
	}
	args := []string{
		"--mode", "dag-list",
		"--plan", workerPlanPath,
		"--threads", strconv.Itoa(cfg.Threads),
		"--precision", strconv.Itoa(cfg.Precision),
		"--format", workerFormat,
	}
	if workerSpillDir != "" {
		args = append(args, "--spill-dir", workerSpillDir)
	}
	if cfg.Format == FormatBin && rawTmp != "" {
		workerOutPath, wErr := translateWorkerPathArg(ctx, spec, rawTmp)
		if wErr != nil {
			return nil, wErr
		}
		args = append(args, "--out", workerOutPath)
	}
	return args, nil
}

func mapVerifiedItemsInOutputOrder(plan dag.Plan, verified []protocol.VerifiedItem) ([]ListItemJSON, error) {
	byN := make(map[uint64]protocol.VerifiedItem, len(verified))
	for _, it := range verified {
		byN[it.N] = it
	}
	out := make([]ListItemJSON, len(plan.OutputItems))
	for i, spec := range plan.OutputItems {
		v, ok := byN[spec.N]
		if !ok {
			return nil, fmt.Errorf("missing verified result for target n=%d", spec.N)
		}
		out[i] = ListItemJSON{
			N:        v.N,
			Bitlen:   v.Bitlen,
			NumLimbs: v.NumLimbs,
			SHA256:   v.SHA256,
			Sci:      v.Sci,
			Verified: true,
		}
	}
	return out, nil
}

func commitListOutputs(
	ctx context.Context,
	cfg ListConfig,
	items []ListItemJSON,
	rawTmp string,
	zstTmp string,
	stdout io.Writer,
	stderr io.Writer,
) int {
	switch cfg.Format {
	case FormatBin:
		return commitCalcBin(ctx, cfg.Output, cfg.Zstd, rawTmp, zstTmp, stdout, stderr)
	case FormatSci:
		var sb strings.Builder
		for _, it := range items {
			sb.WriteString(it.Sci)
			sb.WriteByte('\n')
		}
		return commitListSci(cfg.Output, sb.String(), stdout, stderr)
	default:
		return ExitOK
	}
}

func commitListSci(outPath, content string, stdout, stderr io.Writer) int {
	if outPath == "" {
		if _, err := io.WriteString(stdout, content); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	tmpSci, f, cErr := protocol.CreateTempPath(outPath)
	if cErr != nil {
		RenderError(stderr, cErr.Error())
		return ExitInfra
	}
	defer func() {
		protocol.CleanupTempFiles(tmpSci)
	}()
	_, wErr := f.WriteString(content)
	closeErr := f.Close()
	if wErr != nil {
		RenderError(stderr, wErr.Error())
		return ExitInfra
	}
	if closeErr != nil {
		RenderError(stderr, closeErr.Error())
		return ExitInfra
	}
	if aErr := protocol.AtomicFileCommit(tmpSci, outPath); aErr != nil {
		RenderError(stderr, aErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func emitListSummary(
	cfg ListConfig,
	plan dag.Plan,
	memMode string,
	res protocol.Result,
	items []ListItemJSON,
	wallStart time.Time,
	stdout io.Writer,
	stderr io.Writer,
) int {
	wallMS := float64(time.Since(wallStart).Microseconds()) / 1000.0
	if cfg.JSON {
		outObj := ListJSON{
			SchemaVersion: SchemaVersion,
			Command:       "list",
			Engine:        res.Engine,
			MemoryMode:    memMode,
			Format:        cfg.Format,
			Count:         len(items),
			DAGNodes:      len(plan.Nodes),
			MaxLiveNodes:  plan.MaxLiveNodes,
			DAGSavingsPct: mathRound2(plan.SavingsPct),
			Items:         items,
			TotalBytes:    plan.TotalBytes,
			OutputPath:    cfg.Output,
			ComputeMS:     res.Done.TotalComputeMS,
			VerifyMS:      res.Done.TotalVerifyMS,
			WallMS:        wallMS,
		}
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}

	if cfg.Format == FormatBin || cfg.Format == FormatSci {
		return ExitOK
	}
	if !cfg.Quiet {
		for _, it := range items {
			line := fmt.Sprintf("F(%d): bitlen=%d sci=%s sha256=%s\n", it.N, it.Bitlen, it.Sci, it.SHA256)
			if err := writeASCII(stdout, line); err != nil {
				RenderError(stderr, err.Error())
				return ExitInfra
			}
		}
	}
	return ExitOK
}

func mathRound2(v float64) float64 {
	return float64(int64(v*100.0+0.5)) / 100.0
}
