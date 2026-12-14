package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// RangeJSON captures the canonical schema_version=1 output for range and stride --json.
type RangeJSON struct {
	SchemaVersion int                     `json:"schema_version"`
	Command       string                  `json:"command"`
	Engine        string                  `json:"engine"`
	MemoryMode    string                  `json:"memory_mode"`
	Start         uint64                  `json:"start"`
	End           uint64                  `json:"end"`
	Step          uint64                  `json:"step"`
	Format        string                  `json:"format"`
	Count         uint64                  `json:"count"`
	LastBitlen    uint64                  `json:"last_bitlen"`
	LastSci       string                  `json:"last_sci"`
	TotalBits     uint64                  `json:"total_bits"`
	Digest        *protocol.DigestSummary `json:"digest,omitempty"`
	OutputPath    string                  `json:"output_path"`
	SeedMS        float64                 `json:"seed_ms"`
	StepMS        float64                 `json:"step_ms"`
	ComputeMS     float64                 `json:"compute_ms"`
	WallMS        float64                 `json:"wall_ms"`
	Colab         *ColabJSON              `json:"colab,omitempty"`
}

func runRange(ctx context.Context, cfg RangeConfig, isStride bool, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	step := uint64(1)
	if isStride {
		step = cfg.Step
		if step == 0 {
			RenderError(stderr, "invalid --step 0: DELTA must be >= 1")
			return ExitUsage
		}
	}

	host := sysinfo.ProbeForPaths(ctx, cfg.Output, cfg.SpillDir)
	memMode, ramErr := sysinfo.SelectRAMPolicy(host.MemAvailableBytes, cfg.Spill, estimateRangePeakRAM(cfg.End, step))
	if ramErr != nil {
		RenderError(stderr, ramErr.Error())
		return ExitInfra
	}

	spec, useCUDA, specCode := selectRangeWorkerSpec(ctx, cfg, isStride, host, memMode, stderr)
	if specCode != ExitOK {
		return specCode
	}

	isStreamFormat := cfg.Format == FormatBin || cfg.Format == FormatSci
	modeB := isStreamFormat && (cfg.Output == "" || cfg.Zstd)

	var ipcTmp, dataTmp string
	defer func() {
		protocol.CleanupTempFiles(ipcTmp, dataTmp)
	}()

	workerArgs := buildRangeWorkerArgsForEngine(cfg, isStride, step, useCUDA)
	protoCfg := buildRangeProtoConfig(cfg, isStride, step)
	if useCUDA {
		protoCfg.ExpectedEngine = "cuda-range-hbm"
		if !isStride {
			protoCfg.Step = 0
		}
	}

	var res protocol.Result
	var code int
	var runErr error
	if modeB {
		res, code, runErr = executeRangeModeB(ctx, spec, cfg, workerArgs, &protoCfg, &ipcTmp, &dataTmp, stdout)
	} else {
		res, code, runErr = executeRangeModeA(ctx, spec, cfg, isStreamFormat, workerArgs, protoCfg, &dataTmp)
	}
	if code != ExitOK {
		RenderError(stderr, runErr.Error())
		return code
	}

	if isStreamFormat && cfg.Output != "" {
		if aErr := protocol.AtomicFileCommit(dataTmp, cfg.Output); aErr != nil {
			RenderError(stderr, aErr.Error())
			return ExitInfra
		}
	}
	return emitRangeSummary(cfg, isStride, step, memMode, res, wallStart, stdout, stderr)
}

func selectRangeWorkerSpec(
	ctx context.Context,
	cfg RangeConfig,
	isStride bool,
	host sysinfo.HostInfo,
	memMode string,
	stderr io.Writer,
) (spec cpuWorkerSpec, useCUDA bool, code int) {
	needWSL := runtime.GOOS == "windows" && (memMode == sysinfo.MemoryModeSpillODirect || (!isStride && cfg.Engine == EngineCUDA))
	useCUDA = !isStride && cfg.Engine == EngineCUDA
	var specErr error
	if useCUDA {
		vramFree := applyVRAMEnvOverride(host.VRAMFreeBytes)
		const minRangeHBMVRAM = 20 * sysinfo.GiB
		if vramFree < minRangeHBMVRAM {
			RenderError(stderr, fmt.Sprintf(
				"CUDA VRAM insufficient for range_hbm.cu (requested_bytes=%d, free_bytes=%d, >= 20 GiB required)",
				minRangeHBMVRAM, vramFree,
			))
			return cpuWorkerSpec{}, false, ExitInfra
		}
		spec, specErr = selectCUDAWorkerSpec(ctx, defaultWorkerDeps(ctx))
	} else {
		spec, specErr = resolveCPUWorkerSpec(ctx, needWSL)
	}
	if specErr != nil {
		RenderError(stderr, specErr.Error())
		return cpuWorkerSpec{}, false, ExitInfra
	}
	return spec, useCUDA, ExitOK
}

func buildRangeProtoConfig(cfg RangeConfig, isStride bool, step uint64) protocol.Config {
	mode := protocol.ModeRange
	if isStride {
		mode = protocol.ModeStride
	}
	return protocol.Config{
		Mode:      mode,
		Start:     cfg.Start,
		End:       cfg.End,
		Step:      step,
		Precision: cfg.Precision,
	}
}

func executeRangeModeB(
	ctx context.Context,
	spec cpuWorkerSpec,
	cfg RangeConfig,
	workerArgs []string,
	protoCfg *protocol.Config,
	ipcTmp *string,
	dataTmp *string,
	stdout io.Writer,
) (protocol.Result, int, error) {
	ipcPath, ipcErr := createReservedTempPath(filepath.Join(os.TempDir(), "fibcpugpu_range_ipc.jsonl"))
	if ipcErr != nil {
		return protocol.Result{}, ExitInfra, ipcErr
	}
	*ipcTmp = ipcPath
	wslIPC, tErr := translateWorkerPathArg(ctx, spec, ipcPath)
	if tErr != nil {
		return protocol.Result{}, ExitInfra, tErr
	}
	workerArgs = append(workerArgs, "--ipc-out", wslIPC)
	protoCfg.IPCOutPath = ipcPath

	if cfg.Output == "" {
		return runWorkerModeB(ctx, spec, workerArgs, *protoCfg, stdout, cfg.Zstd)
	}
	outPathTmp, dErr := createReservedTempPath(cfg.Output)
	if dErr != nil {
		return protocol.Result{}, ExitInfra, dErr
	}
	*dataTmp = outPathTmp
	f, oErr := os.OpenFile(outPathTmp, os.O_WRONLY|os.O_TRUNC, 0o600)
	if oErr != nil {
		return protocol.Result{}, ExitInfra, oErr
	}
	res, code, err := runWorkerModeB(ctx, spec, workerArgs, *protoCfg, f, cfg.Zstd)
	cErr := f.Close()
	if code == ExitOK && cErr != nil {
		return protocol.Result{}, ExitInfra, cErr
	}
	return res, code, err
}

func executeRangeModeA(
	ctx context.Context,
	spec cpuWorkerSpec,
	cfg RangeConfig,
	isStreamFormat bool,
	workerArgs []string,
	protoCfg protocol.Config,
	dataTmp *string,
) (protocol.Result, int, error) {
	if isStreamFormat {
		outPathTmp, dErr := createReservedTempPath(cfg.Output)
		if dErr != nil {
			return protocol.Result{}, ExitInfra, dErr
		}
		*dataTmp = outPathTmp
		wslData, tErr := translateWorkerPathArg(ctx, spec, outPathTmp)
		if tErr != nil {
			return protocol.Result{}, ExitInfra, tErr
		}
		workerArgs = append(workerArgs, "--out", wslData)
	}
	return runWorkerModeA(ctx, spec, workerArgs, protoCfg, false)
}

func buildRangeWorkerArgs(cfg RangeConfig, isStride bool, step uint64) []string {
	return buildRangeWorkerArgsForEngine(cfg, isStride, step, false)
}

func buildRangeWorkerArgsForEngine(cfg RangeConfig, isStride bool, step uint64, isCUDA bool) []string {
	sub := "range"
	if isStride {
		sub = "stride"
	}
	args := []string{
		sub,
		"--start", strconv.FormatUint(cfg.Start, 10),
		"--end", strconv.FormatUint(cfg.End, 10),
		"--threads", strconv.Itoa(cfg.Threads),
		"--precision", strconv.Itoa(cfg.Precision),
		"--format", cfg.Format,
	}
	if !isCUDA {
		args = append(args,
			"--tile-s", strconv.Itoa(cfg.TileS),
			"--tile-k", strconv.Itoa(cfg.TileK),
		)
	}
	if isStride {
		args = append(args, "--step", strconv.FormatUint(step, 10))
	}
	return args
}

func emitRangeSummary(cfg RangeConfig, isStride bool, step uint64, memMode string, res protocol.Result, wallStart time.Time, stdout, stderr io.Writer) int {
	cmdName := "range"
	if isStride {
		cmdName = "stride"
	}
	outObj := buildRangeJSON(cfg, cmdName, step, memMode, res, wallStart)
	if cfg.JSON {
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}

	if (cfg.Format == FormatBin || cfg.Format == FormatSci) && cfg.Output == "" {
		return ExitOK
	}
	if !cfg.Quiet {
		line := fmt.Sprintf("%s %d..%d: count=%d last_bitlen=%d last_sci=%s\n", cmdName, cfg.Start, cfg.End, outObj.Count, outObj.LastBitlen, outObj.LastSci)
		if outObj.Digest != nil {
			line = fmt.Sprintf("%s %d..%d: count=%d digest=%s/%s/%s\n", cmdName, cfg.Start, cfg.End, outObj.Count, outObj.Digest.Xor64, outObj.Digest.Sum64, outObj.Digest.IndexedMixXor64)
		}
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func buildRangeJSON(cfg RangeConfig, cmdName string, step uint64, memMode string, res protocol.Result, wallStart time.Time) RangeJSON {
	var countVal, lastBL, totalBits uint64
	if res.Done.Count != nil {
		countVal = *res.Done.Count
	}
	if res.Done.LastBitlen != nil {
		lastBL = *res.Done.LastBitlen
	}
	if res.Done.TotalBits != nil {
		totalBits = *res.Done.TotalBits
	}
	var seedMS, stepMS float64
	if res.Done.SeedMS != nil {
		seedMS = *res.Done.SeedMS
	}
	if res.Done.StepMS != nil {
		stepMS = *res.Done.StepMS
	}
	var digestPtr *protocol.DigestSummary
	if cfg.Format == FormatDigest {
		digestPtr = res.Done.Digest
	}
	return RangeJSON{
		SchemaVersion: SchemaVersion,
		Command:       cmdName,
		Engine:        res.Engine,
		MemoryMode:    memMode,
		Start:         cfg.Start,
		End:           cfg.End,
		Step:          step,
		Format:        cfg.Format,
		Count:         countVal,
		LastBitlen:    lastBL,
		LastSci:       res.Done.LastSci,
		TotalBits:     totalBits,
		Digest:        digestPtr,
		OutputPath:    cfg.Output,
		SeedMS:        seedMS,
		StepMS:        stepMS,
		ComputeMS:     res.Done.TotalComputeMS,
		WallMS:        float64(time.Since(wallStart).Microseconds()) / 1000.0,
	}
}

func estimateRangePeakRAM(endN, step uint64) uint64 {
	if endN == 0 {
		return 4096
	}
	_ = step
	limbs := estimatedLimbs(endN)
	// Per-shard rolling buffers scale comfortably <= ~24 * sizeof(F(end))
	return limbs * 8 * 24
}
