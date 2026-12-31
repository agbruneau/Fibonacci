package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

var workerProgressRe = regexp.MustCompile(`^\[worker\]\s+phase=(\S+)\s+step=(\d+)/(\d+)\s+elapsed=(\d+)ms`)

// ParseWorkerProgressLine parses stderr lines emitted by fibtitan native workers:
// "[worker] phase=<p> step=<s>/<t> elapsed=<ms>ms".
func ParseWorkerProgressLine(line string) (phase string, step, total, elapsedMS uint64, ok bool) {
	m := workerProgressRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", 0, 0, 0, false
	}
	s, err1 := strconv.ParseUint(m[2], 10, 64)
	t, err2 := strconv.ParseUint(m[3], 10, 64)
	e, err3 := strconv.ParseUint(m[4], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", 0, 0, 0, false
	}
	return m[1], s, t, e, true
}

type rawFibTitanDoctor struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	CPUCores          int    `json:"cpu_cores"`
	RAMTotalBytes     uint64 `json:"ram_total_bytes"`
	RAMAvailBytes     uint64 `json:"ram_avail_bytes"`
	SpillDir          string `json:"spill_dir"`
	SpillFS           string `json:"spill_fs"`
	DiskFreeBytes     uint64 `json:"disk_free_bytes"`
	DiskUsableBytes   uint64 `json:"disk_usable_bytes"`
	WSL2              bool   `json:"wsl2"`
	WSLMntCFreeBytes  uint64 `json:"wsl_mnt_c_free_bytes"`
	DiskProfile       string `json:"disk_profile"`
	HasGPU            bool   `json:"has_gpu"`
	GPUName           string `json:"gpu_name"`
	GPUVRAMTotalBytes uint64 `json:"gpu_vram_total_bytes"`
	GPUVRAMFreeBytes  uint64 `json:"gpu_vram_free_bytes"`
	CPUWorkerPath     string `json:"cpu_worker_path"`
	CUDAWorkerPath    string `json:"cuda_worker_path"`
	OK                bool   `json:"ok"`
}

type rawFibTitanPlan struct {
	N             uint64 `json:"n"`
	Regime        string `json:"regime"`
	Engine        string `json:"engine"`
	LeafLimbs     uint64 `json:"leaf_limbs"`
	ToomChain     []int  `json:"toom_chain"`
	PeakRAMBytes  uint64 `json:"peak_ram_bytes"`
	PeakDiskBytes uint64 `json:"peak_disk_bytes"`
	OK            bool   `json:"ok"`
	Reason        string `json:"reason"`
}

type rawFibTitanCalc struct {
	N                   uint64                        `json:"n"`
	Regime              string                        `json:"regime"`
	Engine              string                        `json:"engine"`
	Sequence            string                        `json:"sequence,omitempty"`
	Bitlen              uint64                        `json:"bitlen"`
	Limbs               uint64                        `json:"limbs"`
	FIBCSHA256          string                        `json:"fibc_sha256"`
	BoundarySHA256      string                        `json:"boundary_sha256"`
	Sci                 string                        `json:"sci"`
	SciPrecision        int                           `json:"sci_precision"`
	LucasBitlen         *uint64                       `json:"lucas_bitlen,omitempty"`
	LucasLimbs          *uint64                       `json:"lucas_limbs,omitempty"`
	LUCCSHA256          string                        `json:"lucc_sha256,omitempty"`
	LucasBoundarySHA256 string                        `json:"lucas_boundary_sha256,omitempty"`
	LucasSci            string                        `json:"lucas_sci,omitempty"`
	LucasIdentityOK     *bool                         `json:"lucas_identity_ok,omitempty"`
	PeakDiskBytes       uint64                        `json:"peak_disk_bytes"`
	RAMPeakBytes        uint64                        `json:"ram_peak_bytes"`
	ElapsedMS           uint64                        `json:"elapsed_ms"`
	LocalCUCost         uint64                        `json:"local_cu_cost"`
	DiskReleased        bool                          `json:"disk_released"`
	Certificate         domain.NativeTitanCertificate `json:"certificate"`
}

type rawFibTitanList struct {
	Targets       []uint64          `json:"targets"`
	Engine        string            `json:"engine"`
	Regime        string            `json:"regime"`
	Items         []rawFibTitanCalc `json:"items"`
	PeakDiskBytes uint64            `json:"peak_disk_bytes"`
	RAMPeakBytes  uint64            `json:"ram_peak_bytes"`
	ElapsedMS     uint64            `json:"elapsed_ms"`
	LocalCUCost   uint64            `json:"local_cu_cost"`
	DiskReleased  bool              `json:"disk_released"`
}

func (r *Runner) doctorGPUWindows(ctx context.Context) domain.DoctorSnapshotDTO {
	bin := r.fibTitanNativeBin()
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	proc := r.execFn(probeCtx, ProcessSpec{
		Bin:           bin,
		Args:          []string{"doctor", "--json"},
		Mode:          ProcessModeLocal,
		CaptureStdout: true,
	})
	return parseDoctorSnapshot(proc, "windows")
}

func (r *Runner) doctorGPUWSL(ctx context.Context) domain.DoctorSnapshotDTO {
	bin, workerDir, err := r.fibTitanWSLBin()
	if err != nil {
		return domain.DoctorSnapshotDTO{OS: "linux", RawError: err.Error()}
	}
	args := []string{"doctor", "--spill-dir", "/var/tmp", "--worker-dir", workerDir, "--json"}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	mode := ProcessModeLocal
	if r.goos == "windows" {
		mode = ProcessModeWSLSupervised
	}
	proc := r.execFn(probeCtx, ProcessSpec{
		Bin:           bin,
		Args:          args,
		Mode:          mode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})
	return parseDoctorSnapshot(proc, "linux")
}

func parseDoctorSnapshot(proc ProcessResult, fallbackOS string) domain.DoctorSnapshotDTO {
	var raw rawFibTitanDoctor
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		snap := domain.DoctorSnapshotDTO{
			OK:               raw.OK,
			OS:               firstNonEmpty(raw.OS, fallbackOS),
			CPUCores:         raw.CPUCores,
			RAMTotalBytes:    raw.RAMTotalBytes,
			RAMFreeBytes:     raw.RAMAvailBytes,
			GPUName:          raw.GPUName,
			GPUVRAMBytes:     raw.GPUVRAMTotalBytes,
			GPUVRAMFreeBytes: raw.GPUVRAMFreeBytes,
			SpillDir:         raw.SpillDir,
			SpillFS:          raw.SpillFS,
			DiskFreeBytes:    raw.DiskFreeBytes,
			DiskProfile:      raw.DiskProfile,
			WorkersReady:     raw.CPUWorkerPath != "" || raw.CUDAWorkerPath != "",
		}
		if raw.WSL2 {
			snap.WSL2HostFreeBytes = uint64Ptr(raw.WSLMntCFreeBytes)
		}
		if proc.ExitCode != 0 {
			snap.OK = false
			snap.RawError = firstNonEmpty(proc.Stderr, errString(proc.Err))
		}
		return snap
	}
	return domain.DoctorSnapshotDTO{
		OK:       false,
		OS:       fallbackOS,
		RawError: firstNonEmpty(proc.Stderr, errString(proc.Err), fmt.Sprintf("fibtitan doctor exited %d", proc.ExitCode)),
	}
}

func (r *Runner) planGPU(ctx context.Context, n uint64, engine, compact, seq string) domain.GPUPlanDTO {
	if engine == "" {
		engine = "auto"
	}
	bin, args, mode, errPlan := r.prepareGPUPlanCommand(n, engine, compact, seq)
	if errPlan != nil {
		return *errPlan
	}

	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	proc := r.execFn(probeCtx, ProcessSpec{
		Bin:           bin,
		Args:          args,
		Mode:          mode,
		CaptureStdout: true,
		WSLBinary:     r.wslBin(),
	})

	// D6 / CRIT-05: Always produce structured GPUPlanDTO (HTTP 200) even when
	// fibtitan plan exits non-zero with empty stdout.
	var raw rawFibTitanPlan
	if len(proc.Stdout) > 0 && json.Unmarshal(proc.Stdout, &raw) == nil {
		chain := raw.ToomChain
		if chain == nil {
			chain = []int{}
		}
		feasible := raw.OK && proc.ExitCode == 0
		reason := strings.TrimSpace(raw.Reason)
		warnings := []string{}
		if !feasible {
			if reason == "" {
				structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
				code := NormalizeFailureCode(domain.EngineGPU, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeRuntimeIO)
				reason = firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibtitan plan failed (%s)", code))
			}
			warnings = append(warnings, reason)
		}
		return domain.GPUPlanDTO{
			OK:            feasible,
			Engine:        firstNonEmpty(raw.Engine, engine),
			Regime:        raw.Regime,
			LeafLimbs:     raw.LeafLimbs,
			PeakRAMBytes:  raw.PeakRAMBytes,
			PeakDiskBytes: raw.PeakDiskBytes,
			ToomChain:     chain,
			Feasible:      feasible,
			Reason:        reason,
			Warnings:      warnings,
		}
	}

	structured := ExtractStructuredErrorCode(proc.Stdout, proc.Stderr)
	code := NormalizeFailureCode(domain.EngineGPU, proc.ExitCode, ctx.Err(), structured, proc.Stderr, errString(proc.Err), domain.ErrCodeRuntimeIO)
	reason := firstNonEmpty(strings.TrimSpace(proc.Stderr), errString(proc.Err), fmt.Sprintf("fibtitan plan failed (%s)", code))
	return domain.GPUPlanDTO{
		OK:        false,
		Engine:    engine,
		Regime:    inferRegime(n),
		ToomChain: []int{},
		Feasible:  false,
		Reason:    reason,
		Warnings:  []string{code},
	}
}

func (r *Runner) prepareGPUPlanCommand(n uint64, engine, compact, seq string) (bin string, args []string, mode ProcessMode, errPlan *domain.GPUPlanDTO) {
	useWSL := shouldRouteGPUToWSL(engine, n, 0, "") && r.goos == "windows"
	args = []string{"plan", strconv.FormatUint(n, 10), "--engine", engine, "--json"}
	if compact != "" {
		args = append(args, "--compact", compact)
	}
	if seq != "" && seq != domain.SequenceFib {
		args = append(args, "--sequence", seq)
	}
	mode = ProcessModeLocal
	if useWSL {
		if !r.hasWSL() {
			return "", nil, mode, &domain.GPUPlanDTO{
				OK:        false,
				Engine:    engine,
				Feasible:  false,
				ToomChain: []int{},
				Reason:    "WSL2 unavailable for GPU native worker planning",
				Warnings:  []string{},
			}
		}
		wslBinPath, workerDir, err := r.fibTitanWSLBin()
		if err != nil {
			return "", nil, mode, &domain.GPUPlanDTO{OK: false, Engine: engine, ToomChain: []int{}, Reason: err.Error(), Warnings: []string{}}
		}
		return wslBinPath, append(args, "--spill-dir", "/var/tmp", "--worker-dir", workerDir), ProcessModeWSLSupervised, nil
	}
	bin = r.fibTitanNativeBin()
	if r.goos == "linux" {
		if _, workerDir, err := r.fibTitanWSLBin(); err == nil {
			args = append(args, "--spill-dir", "/var/tmp", "--worker-dir", workerDir)
		}
	}
	return bin, args, mode, nil
}

func inferRegime(n uint64) string {
	switch {
	case n <= domain.R0MaxIndex:
		return "R0"
	case n <= domain.R1AutoMaxIndex:
		return "R1"
	default:
		return "R2/R3"
	}
}

func shouldRouteGPUToWSL(engine string, maxN, leafLimbs uint64, resume string) bool {
	if engine == "cpu" || engine == "cuda" {
		return true
	}
	if engine == "inproc" {
		return false
	}
	return maxN > domain.R1AutoMaxIndex || leafLimbs > 0 || resume != ""
}

type preparedGPURun struct {
	bin            string
	paths          FibTitanRunPaths
	certID         string
	fibcID         string
	cleanupFn      func()
	ensureWSLDirs  []string
	cleanupWSLDirs []string
}

// FibTitanRunPaths carries resolved local or WSL paths for BuildFibTitanArgs.
type FibTitanRunPaths struct {
	WorkerDir     string
	SpillDir      string
	CheckpointDir string
	ResumeDir     string
	CertOutPath   string
	OutputPath    string
}

// BuildFibTitanArgs constructs strict §6.2 CLI arguments for GPU/ fibtitan.
// Never combines -o with --format sci; never passes -q on cpu/cuda; always passes
// explicit --merkle-chunk (default 16M) and --timeout.
func BuildFibTitanArgs(
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	subcommand string,
	positional string,
	engine string,
	paths FibTitanRunPaths,
) []string {
	timeoutSec := req.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = domain.DefaultCalcTimeoutSec
	}
	merkleChunk := req.MerkleChunk
	if merkleChunk == "" {
		merkleChunk = domain.DefaultMerkleChunk
	}

	args := make([]string, 0, 34)
	args = append(args, subcommand, positional,
		"--engine", engine,
		"--json",
		"--timeout", fmt.Sprintf("%ds", timeoutSec),
		"--merkle-chunk", merkleChunk,
	)
	if seq := normalizedSequence(req.Sequence); seq != domain.SequenceFib {
		args = append(args, "--sequence", seq)
	}

	// D-08 vs opt-in .fibc export: never combine -o with --format sci (exit 2).
	if req.ExportFIBC && paths.OutputPath != "" {
		args = append(args, "-o", paths.OutputPath)
	} else {
		args = append(args, "--format", "sci")
	}

	if paths.CertOutPath != "" && subcommand == "calc" {
		args = append(args, "--cert-out", paths.CertOutPath)
	}
	args = appendFibTitanPathArgs(args, paths)
	return appendFibTitanTuningArgs(args, req, spec)
}

func appendFibTitanPathArgs(args []string, paths FibTitanRunPaths) []string {
	if paths.WorkerDir != "" {
		args = append(args, "--worker-dir", paths.WorkerDir)
	}
	if paths.SpillDir != "" {
		args = append(args, "--spill-dir", paths.SpillDir)
	}
	if paths.CheckpointDir != "" {
		args = append(args, "--checkpoint-dir", paths.CheckpointDir)
	}
	if paths.ResumeDir != "" {
		args = append(args, "--resume", paths.ResumeDir)
	}
	return args
}

func appendFibTitanTuningArgs(args []string, req domain.CreateJobRequestDTO, spec domain.TargetSpecDTO) []string {
	if spec.Compact != "" {
		args = append(args, "--compact", spec.Compact)
	}
	if spec.LeafLimbs != "" && spec.LeafLimbs != "0" {
		args = append(args, "--leaf-limbs", spec.LeafLimbs)
	}
	if spec.PunchHole != nil {
		if *spec.PunchHole {
			args = append(args, "--punch-hole")
		} else {
			args = append(args, "--no-punch-hole")
		}
	}
	if req.Precision > 0 {
		args = append(args, "-p", strconv.Itoa(req.Precision))
	}
	if req.ChallengePrimes > 0 {
		args = append(args, "--challenge-primes", strconv.Itoa(req.ChallengePrimes))
	}
	if spec.CheckpointPolicy != "" {
		args = append(args, "--checkpoint-policy", spec.CheckpointPolicy)
	}
	if spec.KeepCheckpoints {
		args = append(args, "--keep-checkpoints")
	}
	if spec.Threads > 0 {
		args = append(args, "--threads", strconv.Itoa(spec.Threads))
	}
	return args
}

func (r *Runner) executeGPU(
	ctx context.Context,
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	cb ExecutionCallbacks,
) domain.TargetResultDTO {
	start := time.Now()
	engine := resolveRequestedGPUEngine(spec)
	seq := normalizedSequence(req.Sequence)
	res := domain.TargetResultDTO{
		TargetID:     spec.TargetID,
		Engine:       engine,
		Sequence:     seq,
		Status:       domain.JobStatusFailed,
		ErrorCode:    domain.ErrCodeRuntimeIO,
		DiskReleased: true,
		Logs:         []string{},
	}

	subcmd, positional, maxN, pErr := resolveGPUJobInput(req)
	if pErr != nil {
		res.ErrorCode = domain.ErrCodeUsage
		res.ErrorMessage = pErr.Error()
		res.ElapsedMS = elapsedMS(start)
		return res
	}

	leafLimbs := parseOptionalLeafLimbs(spec.LeafLimbs)
	resumeID := firstNonEmpty(spec.ResumeCheckpointID, spec.Resume)
	useWSL := shouldRouteGPUToWSL(engine, maxN, leafLimbs, resumeID) && r.goos == "windows"
	if useWSL && !r.hasWSL() {
		res.ErrorCode = domain.ErrCodeBinaryMissing
		res.ErrorMessage = "WSL2 unavailable for GPU native worker target"
		res.ElapsedMS = elapsedMS(start)
		return res
	}

	prep, prepErr := r.prepareGPURun(jobID, subcmd, req, spec, engine, resumeID, useWSL)
	if prep.cleanupFn != nil {
		defer prep.cleanupFn()
	}
	if prepErr != nil {
		res.ErrorCode = domain.ErrCodeUsage
		res.ErrorMessage = prepErr.Error()
		res.ElapsedMS = elapsedMS(start)
		return res
	}

	procRes := r.runGPUProcess(ctx, jobID, req, spec, subcmd, positional, engine, useWSL, prep, cb)
	res.Logs = procRes.Logs
	res.ElapsedMS = elapsedMS(start)
	if procRes.Err != nil || procRes.ExitCode != 0 {
		structured := ExtractStructuredErrorCode(procRes.Stdout, procRes.Stderr)
		res.ErrorCode = NormalizeFailureCode(domain.EngineGPU, procRes.ExitCode, ctx.Err(), structured, procRes.Stderr, errString(procRes.Err), domain.ErrCodeRuntimeIO)
		res.ErrorMessage = firstNonEmpty(strings.TrimSpace(procRes.Stderr), errString(procRes.Err), fmt.Sprintf("fibtitan exited %d", procRes.ExitCode))
		if res.ErrorCode == domain.ErrCodeCanceled {
			res.Status = domain.JobStatusCanceled
		}
		return res
	}
	if prep.fibcID != "" {
		res.FIBCArtifactID = prep.fibcID
	}
	if subcmd == "list" {
		return r.finalizeGPUListResult(res, gpuListCertPrefix(jobID, engine, req.Targets), procRes.Stdout)
	}
	return finalizeGPUCalcResult(res, prep.certID, procRes.Stdout)
}

func (r *Runner) runGPUProcess(
	ctx context.Context,
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	subcmd, positional, engine string,
	useWSL bool,
	prep preparedGPURun,
	cb ExecutionCallbacks,
) ProcessResult {
	mode := ProcessModeLocal
	if useWSL {
		mode = ProcessModeWSLSupervised
	}
	return r.execFn(ctx, ProcessSpec{
		Bin:            prep.bin,
		Args:           BuildFibTitanArgs(req, spec, subcmd, positional, engine, prep.paths),
		Mode:           mode,
		EnsureWSLDirs:  prep.ensureWSLDirs,
		CleanupWSLDirs: prep.cleanupWSLDirs,
		CaptureStdout:  true,
		WSLBinary:      r.wslBin(),
		OnStdoutLine:   makeStreamLogger(cb.OnLog, "stdout"),
		OnStderrLine:   buildWorkerProgressStderrHandler(jobID, spec.TargetID, cb),
	})
}

func parseOptionalLeafLimbs(raw string) uint64 {
	if raw == "" || raw == "0" {
		return 0
	}
	v, _ := domain.ParseIndex(raw)
	return v
}

func gpuListCertPrefix(jobID, engine string, targets []domain.TargetSpecDTO) string {
	gpuCount := 0
	for i := range targets {
		if domain.EngineForTargetID(targets[i].TargetID) == domain.EngineGPU {
			gpuCount++
		}
	}
	if gpuCount > 1 {
		return jobID + "_" + engine
	}
	return jobID
}

func buildWorkerProgressStderrHandler(jobID, targetID string, cb ExecutionCallbacks) func(string) {
	return func(line string) {
		if cb.OnLog != nil {
			cb.OnLog("stderr", line)
		}
		if cb.OnProgress == nil {
			return
		}
		phase, step, total, ms, ok := ParseWorkerProgressLine(line)
		if !ok {
			return
		}
		pct := 0.0
		if total > 0 {
			pct = float64(step) * 100.0 / float64(total)
		}
		cb.OnProgress(domain.TargetProgressDTO{
			JobID:     jobID,
			TargetID:  targetID,
			Phase:     phase,
			Step:      step,
			Total:     total,
			Percent:   pct,
			ElapsedMS: ms,
		})
	}
}

func resolveRequestedGPUEngine(spec domain.TargetSpecDTO) string {
	if spec.GPUEngine != "" {
		return spec.GPUEngine
	}
	switch spec.TargetID {
	case domain.TargetGPUInproc:
		return "inproc"
	case domain.TargetGPUCPU:
		return "cpu"
	case domain.TargetGPUCUDA:
		return "cuda"
	default:
		return "auto"
	}
}

func resolveGPUJobInput(req domain.CreateJobRequestDTO) (subcmd, positional string, maxN uint64, err error) {
	if strings.TrimSpace(req.List) != "" {
		nums, lErr := domain.ParseList(req.List)
		if lErr != nil {
			return "", "", 0, lErr
		}
		return "list", formatUint64CSV(nums), maxUint64Slice(nums), nil
	}
	if strings.TrimSpace(req.Range) != "" {
		start, end, rErr := domain.ParseRange(req.Range)
		if rErr != nil {
			return "", "", 0, rErr
		}
		nums, expErr := domain.ExpandRange(start, end, domain.MaxGPUListExpansion)
		if expErr != nil {
			return "", "", 0, expErr
		}
		return "list", formatUint64CSV(nums), end, nil
	}
	n, nErr := domain.ParseIndex(req.N)
	if nErr != nil {
		return "", "", 0, nErr
	}
	return "calc", strconv.FormatUint(n, 10), n, nil
}

func (r *Runner) prepareGPURun(
	jobID, subcmd string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	engine string,
	resumeID string,
	useWSL bool,
) (preparedGPURun, error) {
	var prep preparedGPURun
	var err error
	if useWSL {
		prep.bin, prep.paths, prep.ensureWSLDirs, prep.cleanupWSLDirs, err = r.prepareWSLGPURun(jobID, spec, resumeID)
		prep.cleanupFn = func() {}
	} else {
		prep.bin, prep.paths, prep.cleanupFn, err = r.prepareLocalGPURun(jobID, spec, resumeID)
	}
	if err != nil {
		return prep, err
	}
	prep.certID, prep.fibcID, err = r.prepareGPUOutputPaths(jobID, subcmd, engine, normalizedSequence(req.Sequence), req.ExportFIBC, useWSL, &prep.paths)
	return prep, err
}

func (r *Runner) prepareWSLGPURun(jobID string, spec domain.TargetSpecDTO, resumeID string) (bin string, paths FibTitanRunPaths, ensureDirs, cleanupDirs []string, err error) {
	bin, paths.WorkerDir, err = r.fibTitanWSLBin()
	if err != nil {
		return "", paths, nil, nil, err
	}
	// D1 / CRIT-01: strictly native ext4 /var/tmp/fibcockpit/... (never /mnt/c).
	wslSpill, sErr := artifacts.WSLSpillDir(jobID)
	if sErr != nil {
		return "", paths, nil, nil, sErr
	}
	paths.SpillDir = wslSpill
	ensureDirs = append(ensureDirs, wslSpill)
	cleanupDirs = append(cleanupDirs, wslSpill)
	if spec.CheckpointPolicy != "" && spec.CheckpointPolicy != "off" {
		wslCP, cErr := artifacts.WSLCheckpointDir(jobID)
		if cErr != nil {
			return "", paths, nil, nil, cErr
		}
		paths.CheckpointDir = wslCP
		ensureDirs = append(ensureDirs, wslCP)
		if !spec.KeepCheckpoints {
			cleanupDirs = append(cleanupDirs, wslCP)
		}
	}
	if resumeID != "" {
		wslRes, rErr := artifacts.WSLCheckpointDir(resumeID)
		if rErr != nil {
			return "", paths, nil, nil, rErr
		}
		paths.ResumeDir = wslRes
	}
	return bin, paths, ensureDirs, cleanupDirs, nil
}

func (r *Runner) prepareLocalGPURun(jobID string, spec domain.TargetSpecDTO, resumeID string) (bin string, paths FibTitanRunPaths, cleanupFn func(), err error) {
	var cleanups []func()
	cleanupFn = func() {
		for _, fn := range cleanups {
			fn()
		}
	}
	bin = r.fibTitanNativeBin()
	if r.goos == "linux" {
		if _, wd, wdErr := r.fibTitanWSLBin(); wdErr == nil {
			paths.WorkerDir = wd
		}
	}
	if r.artifacts == nil {
		return bin, paths, cleanupFn, nil
	}
	spillDir, sErr := r.artifacts.CreateSpillDir(jobID)
	if sErr != nil {
		return "", paths, cleanupFn, sErr
	}
	paths.SpillDir = spillDir
	cleanups = append(cleanups, func() { _ = r.artifacts.PurgeSpillDir(jobID) })
	if spec.CheckpointPolicy != "" && spec.CheckpointPolicy != "off" {
		cpDir, cErr := r.artifacts.CreateCheckpointDir(jobID)
		if cErr != nil {
			return "", paths, cleanupFn, cErr
		}
		paths.CheckpointDir = cpDir
		if !spec.KeepCheckpoints {
			cleanups = append(cleanups, func() { _ = r.artifacts.PurgeCheckpointDir(jobID) })
		}
	}
	if resumeID != "" {
		resDir, rErr := r.artifacts.CheckpointPath(resumeID)
		if rErr != nil {
			return "", paths, cleanupFn, rErr
		}
		paths.ResumeDir = resDir
	}
	return bin, paths, cleanupFn, nil
}

func (r *Runner) prepareGPUOutputPaths(jobID, subcmd, engine, seq string, exportFIBC, useWSL bool, paths *FibTitanRunPaths) (certID, fibcID string, err error) {
	if r.artifacts == nil {
		return "", "", nil
	}
	if subcmd == "calc" {
		certID = fmt.Sprintf("%s_gpu_%s.cert.json", jobID, engine)
		p, pErr := r.artifacts.CertPath(certID)
		if pErr != nil {
			return "", "", pErr
		}
		if useWSL {
			p, pErr = r.toLinuxPathIfWindows(p)
			if pErr != nil {
				return "", "", pErr
			}
		}
		paths.CertOutPath = p
	}
	if exportFIBC {
		ext := ".fibc"
		if seq == domain.SequenceLucas {
			ext = ".lucc"
		}
		fibcID = fmt.Sprintf("%s_gpu_%s%s", jobID, engine, ext)
		p, pErr := r.artifacts.ExportPath(fibcID)
		if pErr != nil {
			return "", "", pErr
		}
		if useWSL {
			p, pErr = r.toLinuxPathIfWindows(p)
			if pErr != nil {
				return "", "", pErr
			}
		}
		paths.OutputPath = p
	}
	return certID, fibcID, nil
}

func finalizeGPUCalcResult(res domain.TargetResultDTO, certID string, stdout []byte) domain.TargetResultDTO {
	var raw rawFibTitanCalc
	if err := json.Unmarshal(stdout, &raw); err != nil {
		res.ErrorCode = domain.ErrCodeRuntimeIO
		res.ErrorMessage = fmt.Sprintf("parse fibtitan calc JSON: %v", err)
		return res
	}
	res.Status = domain.JobStatusCompleted
	res.ErrorCode = domain.ErrCodeOK
	res.Engine = firstNonEmpty(raw.Engine, res.Engine)
	res.Regime = raw.Regime
	applyGPULucasFields(&res, &raw)
	if res.Sequence != domain.SequenceLucas {
		res.Bitlen = uint64Ptr(raw.Bitlen)
		res.Limbs = uint64Ptr(raw.Limbs)
	}
	res.Sci = raw.Sci
	res.SciPrecision = raw.SciPrecision
	res.FIBCSHA256 = raw.FIBCSHA256
	res.BoundarySHA256 = raw.BoundarySHA256
	res.MerkleRootSHA256 = raw.Certificate.MerkleRootSHA256
	res.PeakRAMBytes = uint64Ptr(raw.RAMPeakBytes)
	res.PeakDiskBytes = uint64Ptr(raw.PeakDiskBytes)
	if raw.ElapsedMS > 0 {
		res.ElapsedMS = raw.ElapsedMS
	}
	res.LocalCUCost = raw.LocalCUCost
	res.DiskReleased = raw.DiskReleased
	res.ProofStatus = domain.ProofCertConsistent
	if certID != "" {
		res.CertArtifactID = certID
	}
	if present, valid := domain.VerifyNativeCertEd25519(&raw.Certificate); present {
		res.Ed25519Verified = boolPtr(valid)
	}
	return res
}

func applyGPULucasFields(res *domain.TargetResultDTO, raw *rawFibTitanCalc) {
	if seq := firstNonEmpty(raw.Sequence, raw.Certificate.Sequence); seq != "" {
		res.Sequence = seq
	}
	if raw.LucasBitlen != nil {
		res.LucasBitlen = uint64Ptr(*raw.LucasBitlen)
	} else if raw.Certificate.LucasBitlen != nil {
		res.LucasBitlen = uint64Ptr(*raw.Certificate.LucasBitlen)
	}
	if raw.LucasLimbs != nil {
		res.LucasLimbs = uint64Ptr(*raw.LucasLimbs)
	} else if raw.Certificate.LucasLimbs != nil {
		res.LucasLimbs = uint64Ptr(*raw.Certificate.LucasLimbs)
	}
	res.LucasSci = firstNonEmpty(raw.LucasSci, raw.Certificate.LucasSci)
	res.LUCCSHA256 = firstNonEmpty(raw.LUCCSHA256, raw.Certificate.LUCCSHA256)
	res.LucasBoundarySHA256 = firstNonEmpty(raw.LucasBoundarySHA256, raw.Certificate.LucasBoundarySHA256)
	res.LucasMerkleRootSHA256 = raw.Certificate.LucasMerkleRootSHA256
	if raw.LucasIdentityOK != nil {
		res.LucasIdentityOK = boolPtr(*raw.LucasIdentityOK)
	} else if raw.Certificate.LucasIdentityOK != nil {
		res.LucasIdentityOK = boolPtr(*raw.Certificate.LucasIdentityOK)
	}
}

func (r *Runner) finalizeGPUListResult(res domain.TargetResultDTO, jobID string, stdout []byte) domain.TargetResultDTO {
	var raw rawFibTitanList
	if err := json.Unmarshal(stdout, &raw); err != nil {
		res.ErrorCode = domain.ErrCodeRuntimeIO
		res.ErrorMessage = fmt.Sprintf("parse fibtitan list JSON: %v", err)
		return res
	}
	res.Status = domain.JobStatusCompleted
	res.ErrorCode = domain.ErrCodeOK
	res.Engine = firstNonEmpty(raw.Engine, res.Engine)
	res.Regime = raw.Regime
	res.PeakRAMBytes = uint64Ptr(raw.RAMPeakBytes)
	res.PeakDiskBytes = uint64Ptr(raw.PeakDiskBytes)
	if raw.ElapsedMS > 0 {
		res.ElapsedMS = raw.ElapsedMS
	}
	res.LocalCUCost = raw.LocalCUCost
	res.DiskReleased = raw.DiskReleased
	res.ProofStatus = domain.ProofCertConsistent

	// D11: Split ListJSONReport.Items[i].Certificate into individual unit cert files.
	certIDs := make([]string, 0, len(raw.Items))
	for i := range raw.Items {
		item := &raw.Items[i]
		if i == len(raw.Items)-1 {
			applyGPULucasFields(&res, item)
			if res.Sequence != domain.SequenceLucas {
				res.Bitlen = uint64Ptr(item.Bitlen)
				res.Limbs = uint64Ptr(item.Limbs)
			}
			res.Sci = item.Sci
			res.SciPrecision = item.SciPrecision
			res.FIBCSHA256 = item.FIBCSHA256
			res.BoundarySHA256 = item.BoundarySHA256
			res.MerkleRootSHA256 = item.Certificate.MerkleRootSHA256
		}
		if r.artifacts == nil || item.Certificate.CertVersion == "" {
			continue
		}
		unitID, idErr := artifacts.SplitCertFilename(jobID, item.N)
		if idErr != nil {
			continue
		}
		certBytes, mErr := json.MarshalIndent(item.Certificate, "", "  ")
		if mErr != nil {
			continue
		}
		certBytes = append(certBytes, '\n')
		if wErr := r.artifacts.WriteCert(unitID, certBytes); wErr == nil {
			certIDs = append(certIDs, unitID)
		}
	}
	if len(certIDs) > 0 {
		res.CertArtifactID = certIDs[0]
		res.CertArtifactIDs = certIDs
	}
	return res
}

func formatUint64CSV(vals []uint64) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = strconv.FormatUint(v, 10)
	}
	return strings.Join(parts, ",")
}

func maxUint64Slice(vals []uint64) uint64 {
	var best uint64
	for _, v := range vals {
		if v > best {
			best = v
		}
	}
	return best
}
