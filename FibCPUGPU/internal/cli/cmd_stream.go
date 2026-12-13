package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
)

const (
	maxCPUStreamN           uint64 = 5_260_000_000_000
	cudaStreamAutoThreshold uint64 = 10_000_000
)

// StreamJSON captures the canonical schema_version=1 output for fibcpugpu stream --json.
type StreamJSON struct {
	SchemaVersion      int                     `json:"schema_version"`
	Command            string                  `json:"command"`
	Engine             string                  `json:"engine"`
	Start              uint64                  `json:"start"`
	End                uint64                  `json:"end"`
	Format             string                  `json:"format"`
	Modulus            *string                 `json:"modulus"`
	Precision          *int                    `json:"precision"`
	Count              uint64                  `json:"count"`
	Digest             *protocol.DigestSummary `json:"digest,omitempty"`
	FallbackBF512Count uint64                  `json:"fallback_bf512_count"`
	SHA256File         string                  `json:"sha256_file,omitempty"`
	OutputPath         string                  `json:"output_path"`
	ComputeMS          float64                 `json:"compute_ms"`
	WallMS             float64                 `json:"wall_ms"`
}

func isStreamSciMode(cfg StreamConfig) bool {
	return cfg.Format == FormatSci || cfg.Format == FormatSciBin ||
		(cfg.Format == FormatDigest && cfg.PrecisionSet)
}

func runStream(ctx context.Context, cfg StreamConfig, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	spec, isSciStream, code, errMsg := prepareStreamExecution(ctx, cfg)
	if errMsg != "" {
		RenderError(stderr, errMsg)
		return code
	}

	isDataFormat := cfg.Format != FormatDigest
	res, runCode, runErr := invokeStreamWorker(ctx, spec, cfg, isDataFormat, stdout)
	if runCode != ExitOK {
		RenderError(stderr, runErr.Error())
		return runCode
	}
	return emitStreamSummary(cfg, isSciStream, res, wallStart, stdout, stderr)
}

func prepareStreamExecution(ctx context.Context, cfg StreamConfig) (spec cpuWorkerSpec, isSci bool, code int, errMsg string) {
	return prepareStreamWithDeps(ctx, cfg, defaultWorkerDeps(ctx))
}

func isAutoCUDACount(start, end uint64) bool {
	return end >= start && (end-start) >= (cudaStreamAutoThreshold-1)
}

func selectStreamWorkerSpec(ctx context.Context, deps workerResolverDeps, cfg StreamConfig) (cpuWorkerSpec, error) {
	if cfg.Engine == EngineCUDA {
		return selectCUDAWorkerSpec(ctx, deps)
	}
	if cfg.Engine == EngineAuto && isAutoCUDACount(cfg.Start, cfg.End) {
		if deps.workers.CUDAOK || deps.findBin("fibcpugpu-cuda") != "" {
			if gpuName, vramFree := deps.probeGPU(ctx); gpuName != "" && vramFree > 0 {
				if spec, err := selectCUDAWorkerSpec(ctx, deps); err == nil {
					return spec, nil
				}
			}
		}
	}
	needWSL := deps.goos == "windows" && cfg.Spill == SpillOn
	return selectCPUWorkerSpec(ctx, deps, needWSL)
}

func prepareStreamWithDeps(ctx context.Context, cfg StreamConfig, deps workerResolverDeps) (spec cpuWorkerSpec, isSci bool, code int, errMsg string) {
	isSci = isStreamSciMode(cfg)
	if isSci && cfg.End > maxCPUStreamN {
		return cpuWorkerSpec{}, true, ExitInfra, fmt.Sprintf("sci-stream end=%d exceeds 5.26T preflight bound (%d)", cfg.End, maxCPUStreamN)
	}

	spec, specErr := selectStreamWorkerSpec(ctx, deps, cfg)
	if specErr != nil {
		return cpuWorkerSpec{}, isSci, ExitInfra, specErr.Error()
	}
	return spec, isSci, ExitOK, ""
}

func invokeStreamWorker(ctx context.Context, spec cpuWorkerSpec, cfg StreamConfig, isDataFormat bool, stdout io.Writer) (protocol.Result, int, error) {
	modeB := isDataFormat && (cfg.Output == "" || cfg.Zstd)
	var ipcTmp, dataTmp string
	defer func() {
		protocol.CleanupTempFiles(ipcTmp, dataTmp)
	}()

	workerArgs := buildStreamWorkerArgs(cfg)
	protoCfg := protocol.Config{
		Mode:      protocol.ModeStream,
		Start:     cfg.Start,
		End:       cfg.End,
		Format:    cfg.Format,
		Precision: cfg.Precision,
	}
	rCfg := RangeConfig{
		CommonConfig: cfg.CommonConfig,
		Start:        cfg.Start,
		End:          cfg.End,
		Format:       cfg.Format,
		Precision:    cfg.Precision,
		Output:       cfg.Output,
		Zstd:         cfg.Zstd,
	}

	var res protocol.Result
	var code int
	var runErr error
	if modeB {
		res, code, runErr = executeRangeModeB(ctx, spec, rCfg, workerArgs, &protoCfg, &ipcTmp, &dataTmp, stdout)
	} else {
		res, code, runErr = executeRangeModeA(ctx, spec, rCfg, isDataFormat, workerArgs, protoCfg, &dataTmp)
	}
	if code != ExitOK {
		return protocol.Result{}, code, runErr
	}
	if isDataFormat && cfg.Output != "" {
		if aErr := protocol.AtomicFileCommit(dataTmp, cfg.Output); aErr != nil {
			return protocol.Result{}, ExitInfra, aErr
		}
	}
	return res, ExitOK, nil
}

func buildStreamWorkerArgs(cfg StreamConfig) []string {
	args := []string{
		"stream",
		"--start", strconv.FormatUint(cfg.Start, 10),
		"--end", strconv.FormatUint(cfg.End, 10),
		"--threads", strconv.Itoa(cfg.Threads),
		"--format", cfg.Format,
	}
	if cfg.Format == FormatSci || cfg.Format == FormatSciBin || (cfg.Format == FormatDigest && cfg.PrecisionSet) {
		args = append(args, "--precision", strconv.Itoa(cfg.Precision))
	}
	if cfg.Format == FormatMod || (cfg.Format == FormatDigest && cfg.ModulusSet) {
		args = append(args, "--modulus", cfg.Modulus.Label)
	}
	return args
}

func emitStreamSummary(cfg StreamConfig, isSciStream bool, res protocol.Result, wallStart time.Time, stdout, stderr io.Writer) int {
	var countVal, bf512Count uint64
	if res.Done.Count != nil {
		countVal = *res.Done.Count
	}
	if res.Done.FallbackBF512Count != nil {
		bf512Count = *res.Done.FallbackBF512Count
	}

	var modPtr *string
	var precPtr *int
	if isSciStream {
		p := cfg.Precision
		precPtr = &p
	} else {
		m := cfg.Modulus.Label
		modPtr = &m
	}

	var digestPtr *protocol.DigestSummary
	if cfg.Format == FormatDigest {
		digestPtr = res.Done.Digest
	}

	outObj := StreamJSON{
		SchemaVersion:      SchemaVersion,
		Command:            "stream",
		Engine:             res.Engine,
		Start:              cfg.Start,
		End:                cfg.End,
		Format:             cfg.Format,
		Modulus:            modPtr,
		Precision:          precPtr,
		Count:              countVal,
		Digest:             digestPtr,
		FallbackBF512Count: bf512Count,
		SHA256File:         res.Done.SHA256File,
		OutputPath:         cfg.Output,
		ComputeMS:          res.Done.TotalComputeMS,
		WallMS:             float64(time.Since(wallStart).Microseconds()) / 1000.0,
	}

	if cfg.JSON {
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}

	isRawToStdout := (cfg.Format == FormatSci || cfg.Format == FormatSciBin || cfg.Format == FormatMod) && cfg.Output == ""
	if isRawToStdout {
		return ExitOK
	}
	if !cfg.Quiet {
		line := fmt.Sprintf("stream %d..%d (%s): count=%d output=%s\n", cfg.Start, cfg.End, cfg.Format, countVal, cfg.Output)
		if outObj.Digest != nil {
			line = fmt.Sprintf("stream %d..%d: count=%d digest=%s/%s/%s\n", cfg.Start, cfg.End, countVal, outObj.Digest.Xor64, outObj.Digest.Sum64, outObj.Digest.IndexedMixXor64)
		}
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}
