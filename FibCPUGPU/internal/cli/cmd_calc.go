package cli

import (
	"context"
	"fmt"
	"io"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/bench"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/fibc"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/protocol"
	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/sysinfo"
)

// CalcJSON captures the canonical schema_version=1 output for fibcpugpu calc --json.
type CalcJSON struct {
	SchemaVersion        int        `json:"schema_version"`
	Command              string     `json:"command"`
	N                    uint64     `json:"n"`
	Engine               string     `json:"engine"`
	MemoryMode           string     `json:"memory_mode"`
	VRAMTier             string     `json:"vram_tier,omitempty"`
	Bitlen               uint64     `json:"bitlen"`
	NumLimbs             uint64     `json:"num_limbs"`
	SHA256               string     `json:"sha256"`
	Sci                  string     `json:"sci"`
	Verified             bool       `json:"verified"`
	ChallengePrimesCount int        `json:"challenge_primes_count"`
	CassiniOK            bool       `json:"cassini_ok"`
	StepCheckOK          bool       `json:"step_check_ok"`
	TailZeroOK           bool       `json:"tail_zero_ok"`
	OutputPath           string     `json:"output_path"`
	ComputeMS            float64    `json:"compute_ms"`
	VerifyMS             float64    `json:"verify_ms"`
	WallMS               float64    `json:"wall_ms"`
	Colab                *ColabJSON `json:"colab,omitempty"`
}

type calcExecPlan struct {
	spec       cpuWorkerSpec
	engine     string
	memMode    string
	vramTier   string
	profile    bench.Profile
	hasProfile bool
}

func runCalc(ctx context.Context, cfg CalcConfig, stdout, stderr io.Writer) int {
	wallStart := time.Now()
	plan, ok := prepareCalcExecution(ctx, cfg, stderr)
	if !ok {
		return ExitInfra
	}

	rawTmp, zstTmp, diskCode, diskErr := prepareCalcTempOutputs(cfg, stderr)
	if diskErr != nil {
		return diskCode
	}
	defer protocol.CleanupTempFiles(rawTmp, zstTmp)

	args, argErr := buildCalcWorkerArgs(ctx, plan.spec, cfg, plan.memMode, rawTmp)
	if argErr != nil {
		RenderError(stderr, argErr.Error())
		return ExitInfra
	}
	args = appendCPUThresholdArgs(args, plan.engine, plan.profile, plan.hasProfile)

	protoCfg := protocol.Config{
		Mode:      protocol.ModeCalc,
		Targets:   []uint64{cfg.N},
		Precision: cfg.Precision,
	}
	res, code, runErr := runWorkerModeA(ctx, plan.spec, args, protoCfg, true)
	if code != ExitOK || len(res.Items) != 1 {
		RenderError(stderr, runErr.Error())
		return code
	}

	if dCode := commitCalcOutputs(ctx, cfg, res.Items[0].Sci, rawTmp, zstTmp, stdout, stderr); dCode != ExitOK {
		return dCode
	}
	return emitCalcSummary(cfg, plan.memMode, plan.vramTier, res, wallStart, stdout, stderr)
}

func prepareCalcExecution(ctx context.Context, cfg CalcConfig, stderr io.Writer) (calcExecPlan, bool) {
	host := sysinfo.ProbeForPaths(ctx, cfg.Output, cfg.SpillDir)
	prof, hasProf := loadCalibratedProfile(host)
	deps := defaultWorkerDeps(ctx)
	if hasProf {
		deps.autoCUDAMinN = prof.Thresholds.AutoCUDAMinN
	}
	engine := resolveEngine(ctx, ActionCalc, cfg.Engine, cfg.N, 0, 0, deps)
	peakBytes := estimateCalcPeakRAM(cfg.N)

	// On Windows, CUDA workers and --spill-on CPU jobs run inside WSL2 (check WSL2 MemAvailable when probed).
	availRAM := host.MemAvailableBytes
	runsInWSL := runtime.GOOS == "windows" && (engine == EngineCUDA || cfg.Spill == SpillOn)
	if runsInWSL && host.WSL2MemAvailBytes > 0 {
		availRAM = host.WSL2MemAvailBytes
	}
	availRAM = applyRAMEnvOverride(availRAM)

	memMode, ramErr := sysinfo.SelectRAMPolicy(availRAM, cfg.Spill, peakBytes)
	if ramErr != nil {
		RenderError(stderr, ramErr.Error())
		return calcExecPlan{}, false
	}

	var spec cpuWorkerSpec
	var specErr error
	var vramTier string
	if engine == EngineCUDA {
		vramFree := applyVRAMEnvOverride(host.VRAMFreeBytes)
		tier, vErr := sysinfo.SelectVRAMTier(vramFree, cfg.N)
		if vErr != nil {
			RenderError(stderr, vErr.Error())
			return calcExecPlan{}, false
		}
		if tier == sysinfo.VRAMTierCiii {
			ciiiReq := sysinfo.ReqTierGuardBytes(sysinfo.VRAMTierCiii, cfg.N)
			if vramFree < ciiiReq {
				RenderError(stderr, fmt.Sprintf("CUDA VRAM insufficient even for C(iii) Bailey fallback (max_supported_n=0, requested_bytes=%d, free_bytes=%d, mem_available_bytes=%d, required_bytes=%d)", ciiiReq, vramFree, availRAM, ciiiReq))
				return calcExecPlan{}, false
			}
		}
		vramTier = string(tier)
		spec, specErr = selectCUDAWorkerSpec(ctx, deps)
	} else {
		needWSL := runtime.GOOS == "windows" && (cfg.Spill == SpillOn || memMode == sysinfo.MemoryModeSpillODirect)
		spec, specErr = selectCPUWorkerSpec(ctx, deps, needWSL)
	}
	if specErr != nil {
		RenderError(stderr, specErr.Error())
		return calcExecPlan{}, false
	}
	return calcExecPlan{
		spec:       spec,
		engine:     engine,
		memMode:    memMode,
		vramTier:   vramTier,
		profile:    prof,
		hasProfile: hasProf,
	}, true
}

func buildCalcWorkerArgs(ctx context.Context, spec cpuWorkerSpec, cfg CalcConfig, memMode, rawTmp string) ([]string, error) {
	workerRawArg, err := translateWorkerPathArg(ctx, spec, rawTmp)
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

	workerSpillArg := SpillOff
	if memMode == sysinfo.MemoryModeSpillODirect {
		workerSpillArg = SpillOn
	}

	workerFormat := FormatNone
	if cfg.Format == FormatBin {
		workerFormat = FormatBin
	}
	args := []string{
		"calc",
		"--n", strconv.FormatUint(cfg.N, 10),
		"--threads", strconv.Itoa(cfg.Threads),
		"--precision", strconv.Itoa(cfg.Precision),
		"--format", workerFormat,
		"--spill", workerSpillArg,
	}
	if workerSpillDir != "" {
		args = append(args, "--spill-dir", workerSpillDir)
	}
	if workerRawArg != "" {
		args = append(args, "--out", workerRawArg)
	}
	return args, nil
}

func applyVRAMEnvOverride(freeBytes uint64) uint64 {
	return applyMiBEnvCap("FIBCPUGPU_MAX_VRAM_MIB", freeBytes)
}

func applyRAMEnvOverride(availBytes uint64) uint64 {
	return applyMiBEnvCap("FIBCPUGPU_MAX_RAM_MIB", availBytes)
}

func applyMiBEnvCap(envKey string, curBytes uint64) uint64 {
	raw := os.Getenv(envKey)
	if raw == "" {
		return curBytes
	}
	mib, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || mib == 0 {
		return curBytes
	}
	capped := mib * sysinfo.MiB
	if capped < curBytes {
		return capped
	}
	return curBytes
}

func reserveCheckedTemp(createTarget, budgetTarget string, reqBytes uint64, checkBudget bool, stderr io.Writer) (string, error) {
	if checkBudget {
		if dErr := sysinfo.CheckDiskBudget(budgetTarget, reqBytes, false, false); dErr != nil {
			RenderError(stderr, dErr.Error())
			return "", dErr
		}
	}
	tmp, cErr := createReservedTempPath(createTarget)
	if cErr != nil {
		RenderError(stderr, cErr.Error())
		return "", cErr
	}
	return tmp, nil
}

func prepareCalcTempOutputs(cfg CalcConfig, stderr io.Writer) (rawTmp, zstTmp string, exitCode int, err error) {
	if cfg.Format != FormatBin {
		return "", "", ExitOK, nil
	}
	reqBytes := estimateSingleFIBCBytes(cfg.N)
	if cfg.Output == "" {
		rawPlaceholder := filepath.Join(os.TempDir(), "fibcpugpu_calc_stdout.fibc")
		tmp, rErr := reserveCheckedTemp(rawPlaceholder, rawPlaceholder, reqBytes, true, stderr)
		if rErr != nil {
			return "", "", ExitInfra, rErr
		}
		return tmp, "", ExitOK, nil
	}

	if cfg.Zstd {
		tmpZ, zErr := reserveCheckedTemp(cfg.Output, "", 0, false, stderr)
		if zErr != nil {
			return "", "", ExitInfra, zErr
		}
		tmpR, rErr := reserveCheckedTemp(cfg.Output+".raw", "", 0, false, stderr)
		if rErr != nil {
			protocol.CleanupTempFiles(tmpZ)
			return "", "", ExitInfra, rErr
		}
		if dErr := sysinfo.CheckDiskBudgetPair(tmpR, cfg.Output, reqBytes, false, false); dErr != nil {
			protocol.CleanupTempFiles(tmpR, tmpZ)
			RenderError(stderr, dErr.Error())
			return "", "", ExitInfra, dErr
		}
		return tmpR, tmpZ, ExitOK, nil
	}

	tmpR, rErr := reserveCheckedTemp(cfg.Output, cfg.Output, reqBytes, true, stderr)
	if rErr != nil {
		return "", "", ExitInfra, rErr
	}
	return tmpR, "", ExitOK, nil
}

func commitCalcOutputs(ctx context.Context, cfg CalcConfig, sciStr, rawTmp, zstTmp string, stdout, stderr io.Writer) int {
	switch cfg.Format {
	case FormatSci:
		return commitCalcSci(cfg.Output, sciStr, stdout, stderr)
	case FormatBin:
		return commitCalcBin(ctx, cfg.Output, cfg.Zstd, rawTmp, zstTmp, stdout, stderr)
	default:
		return ExitOK
	}
}

func commitCalcSci(outPath, sciStr string, stdout, stderr io.Writer) int {
	line := sciStr + "\n"
	if outPath == "" {
		if _, wErr := io.WriteString(stdout, line); wErr != nil {
			RenderError(stderr, wErr.Error())
			return ExitInfra
		}
		return ExitOK
	}
	tmpSci, f, cErr := protocol.CreateTempPath(outPath)
	if cErr != nil {
		RenderError(stderr, cErr.Error())
		return ExitInfra
	}
	if _, wErr := f.WriteString(line); wErr != nil {
		_ = f.Close()
		protocol.CleanupTempFiles(tmpSci)
		RenderError(stderr, wErr.Error())
		return ExitInfra
	}
	_ = f.Close()
	if aErr := protocol.AtomicFileCommit(tmpSci, outPath); aErr != nil {
		protocol.CleanupTempFiles(tmpSci)
		RenderError(stderr, aErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func commitCalcBin(ctx context.Context, outPath string, useZstd bool, rawTmp, zstTmp string, stdout, stderr io.Writer) int {
	if outPath == "" {
		f, oErr := os.Open(rawTmp)
		if oErr != nil {
			RenderError(stderr, oErr.Error())
			return ExitInfra
		}
		defer func() { _ = f.Close() }()
		if sErr := streamWorkerStdout(ctx, f, stdout, useZstd); sErr != nil {
			RenderError(stderr, sErr.Error())
			return ExitInfra
		}
		return ExitOK
	}

	if !useZstd {
		if aErr := protocol.AtomicFileCommit(rawTmp, outPath); aErr != nil {
			RenderError(stderr, aErr.Error())
			return ExitInfra
		}
		return ExitOK
	}

	src, oErr := os.Open(rawTmp)
	if oErr != nil {
		RenderError(stderr, oErr.Error())
		return ExitInfra
	}
	defer func() { _ = src.Close() }()

	dst, dErr := os.OpenFile(zstTmp, os.O_WRONLY|os.O_TRUNC, 0o600)
	if dErr != nil {
		RenderError(stderr, dErr.Error())
		return ExitInfra
	}
	if sErr := streamWorkerStdout(ctx, src, dst, true); sErr != nil {
		_ = dst.Close()
		RenderError(stderr, sErr.Error())
		return ExitInfra
	}
	if cErr := dst.Close(); cErr != nil {
		RenderError(stderr, cErr.Error())
		return ExitInfra
	}
	if aErr := protocol.AtomicFileCommit(zstTmp, outPath); aErr != nil {
		RenderError(stderr, aErr.Error())
		return ExitInfra
	}
	return ExitOK
}

func emitCalcSummary(cfg CalcConfig, memMode, vramTier string, res protocol.Result, wallStart time.Time, stdout, stderr io.Writer) int {
	item := res.Items[0]
	wallMS := float64(time.Since(wallStart).Microseconds()) / 1000.0
	if cfg.JSON {
		outObj := CalcJSON{
			SchemaVersion:        SchemaVersion,
			Command:              "calc",
			N:                    item.N,
			Engine:               res.Engine,
			MemoryMode:           memMode,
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
		}
		if err := WriteJSON(stdout, outObj); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
		return ExitOK
	}
	if cfg.Format == FormatNone && !cfg.Quiet {
		line := fmt.Sprintf("F(%d): bitlen=%d sci=%s sha256=%s\n", item.N, item.Bitlen, item.Sci, item.SHA256)
		if err := writeASCII(stdout, line); err != nil {
			RenderError(stderr, err.Error())
			return ExitInfra
		}
	}
	return ExitOK
}

func estimateSingleFIBCBytes(n uint64) uint64 {
	if n == 0 {
		return fibc.HeaderSize
	}
	limbs := estimatedLimbs(n)
	hi, bytes := bits.Mul64(limbs, 8)
	if hi != 0 || bytes > math.MaxUint64-fibc.HeaderSize {
		return math.MaxUint64
	}
	return fibc.HeaderSize + bytes
}

func estimateCalcPeakRAM(n uint64) uint64 {
	if n == 0 {
		return 4096
	}
	// ~28.80 GiB at N=100B, scaling linearly with limb size (~36 bytes per limb equivalent peak).
	limbs := estimatedLimbs(n)
	hi, peak := bits.Mul64(limbs, 30)
	if hi != 0 {
		return math.MaxUint64
	}
	return peak
}

func estimatedLimbs(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	if n <= 2 {
		return 1
	}
	const scale = 10_000_000_000_000_000
	hi, lo := bits.Mul64(n, 6942419136306173)
	bitlen, _ := bits.Div64(hi, lo, scale)
	if bitlen == 0 {
		bitlen = 1
	}
	return (bitlen-1)/64 + 1
}
