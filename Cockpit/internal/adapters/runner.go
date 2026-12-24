package adapters

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/agbruneau/Fib/Cockpit/internal/artifacts"
	"github.com/agbruneau/Fib/Cockpit/internal/domain"
)

// ExecutionCallbacks carries real-time log, progress, and Colab session hooks
// from black-box engine execution back to the scheduler and SSE hub.
type ExecutionCallbacks struct {
	OnLog          func(stream, line string)
	OnProgress     func(p domain.TargetProgressDTO)
	OnColabSession func(sessionName string)
}

// BinaryOverrides allows tests to point engine invocations at local fake or
// temporary binaries without modifying CPU/, GPU/, or Colab/.
type BinaryOverrides struct {
	FibCalcWin  string
	FibCalcWSL  string
	FibCalcGMP  string
	FibTitanWin string
	FibTitanWSL string
	FibColabWin string
	FibColabWSL string
	WSLBin      string
}

// Runner executes black-box CLI operations across CPU/, GPU/, and Colab/.
type Runner struct {
	repoRoot  string
	artifacts *artifacts.Manager
	goos      string
	execFn    ProcessExecutor
	overrides BinaryOverrides
	nowFn     func() time.Time
}

// New creates a Runner backed by the Fib monorepo root and confined artifact manager.
func New(repoRoot string, art *artifacts.Manager) *Runner {
	absRoot, err := filepath.Abs(repoRoot)
	if err == nil {
		repoRoot = absRoot
	}
	return &Runner{
		repoRoot:  repoRoot,
		artifacts: art,
		goos:      runtime.GOOS,
		execFn:    RunProcess,
		nowFn:     time.Now,
	}
}

// WithTestConfig overrides runtime OS, subprocess executor, or binary paths for testing.
func (r *Runner) WithTestConfig(goos string, execFn ProcessExecutor, overrides BinaryOverrides) *Runner {
	if goos != "" {
		r.goos = goos
	}
	if execFn != nil {
		r.execFn = execFn
	}
	r.overrides = overrides
	return r
}

// GenerateColabSessionName creates a deterministic-format pre-generated session
// name matching SEC-COL-03 (^[a-z0-9][a-z0-9-]{1,30}$) so teardown always knows
// which session to stop.
func GenerateColabSessionName() string {
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 36)
	var b [2]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("fc-ckp-%s-%s", ts, hex.EncodeToString(b[:]))
}

// ExecuteTarget dispatches a single target spec inside a compute job.
func (r *Runner) ExecuteTarget(
	ctx context.Context,
	jobID string,
	req domain.CreateJobRequestDTO,
	spec domain.TargetSpecDTO,
	cb ExecutionCallbacks,
) domain.TargetResultDTO {
	switch domain.EngineForTargetID(spec.TargetID) {
	case domain.EngineCPU:
		return r.executeCPU(ctx, jobID, req, spec, cb)
	case domain.EngineGPU:
		return r.executeGPU(ctx, jobID, req, spec, cb)
	case domain.EngineColab:
		return r.executeColab(ctx, jobID, req, spec, cb)
	default:
		return domain.TargetResultDTO{
			TargetID:     spec.TargetID,
			Status:       domain.JobStatusFailed,
			ErrorCode:    domain.ErrCodeUsage,
			ErrorMessage: fmt.Sprintf("unsupported target %q", spec.TargetID),
			Logs:         []string{},
		}
	}
}

// Doctor aggregates local Windows, WSL2 (--spill-dir /var/tmp), and Colab 0-CU diagnostics.
func (r *Runner) Doctor(ctx context.Context) domain.DoctorDTO {
	dto := domain.DoctorDTO{
		CheckedAt: r.nowFn().UTC().Format(time.RFC3339),
		Warnings:  []string{},
	}

	if r.goos == "windows" {
		winSnap := r.doctorGPUWindows(ctx)
		dto.LocalWindows = &winSnap
		if !winSnap.OK && winSnap.RawError != "" {
			dto.Warnings = append(dto.Warnings, "Windows doctor: "+winSnap.RawError)
		}
		if r.hasWSL() {
			wslSnap := r.doctorGPUWSL(ctx)
			dto.LocalWSL = &wslSnap
			if !wslSnap.OK && wslSnap.RawError != "" {
				dto.Warnings = append(dto.Warnings, "WSL2 doctor: "+wslSnap.RawError)
			}
		} else {
			dto.Warnings = append(dto.Warnings, "WSL2 unavailable: GPU cpu/cuda and CPU gmp targets require WSL2")
		}
	} else {
		wslSnap := r.doctorGPUWSL(ctx)
		dto.LocalWSL = &wslSnap
		if !wslSnap.OK && wslSnap.RawError != "" {
			dto.Warnings = append(dto.Warnings, "Linux doctor: "+wslSnap.RawError)
		}
	}

	colabStatus := r.ColabStatus(ctx)
	dto.Colab = &colabStatus
	if len(colabStatus.Orphans) > 0 {
		dto.Warnings = append(dto.Warnings, fmt.Sprintf("%d orphaned Colab session(s) detected", len(colabStatus.Orphans)))
	}
	return dto
}

// Plan executes 0-CU pre-flight planning across CPU, GPU, and Colab targets.
func (r *Runner) Plan(ctx context.Context, req domain.PlanRequestDTO) (domain.PlanResponseDTO, error) {
	n, err := domain.ParseIndex(req.N)
	if err != nil {
		return domain.PlanResponseDTO{}, fmt.Errorf("invalid index n: %w", err)
	}
	bitlen := domain.EstimateBitlenExact(n)
	limbs := domain.LimbsCount(bitlen)
	fibcBytes := domain.EstimateFIBCBytes(n)
	digits := domain.EstimateDecimalDigits(bitlen)

	resp := domain.PlanResponseDTO{
		N:                   n,
		Bitlen:              bitlen,
		Limbs:               limbs,
		FIBCBytes:           fibcBytes,
		DecimalDigitsApprox: digits,
		Warnings:            []string{},
	}

	wantCPU, wantGPU, wantColab, gpuEngine := classifyPlanTargets(req.Targets)
	if wantCPU {
		cpuPlan := r.planCPU(n, req.CPUAlgo)
		resp.CPU = &cpuPlan
	}
	if wantGPU {
		gpuPlan := r.planGPU(ctx, n, gpuEngine, req.Compact)
		resp.GPU = &gpuPlan
	}
	if wantColab {
		profile := req.GPUProfile
		if profile == "" {
			profile = "L4"
		}
		mode := req.ColabMode
		if mode == "" {
			mode = "gpu"
		}
		colabPlan := r.planColab(ctx, n, profile, mode)
		resp.Colab = &colabPlan
	}
	return resp, nil
}

func classifyPlanTargets(targets []string) (wantCPU, wantGPU, wantColab bool, gpuEngine string) {
	if len(targets) == 0 {
		return true, true, true, "auto"
	}
	gpuEngine = "auto"
	for _, t := range targets {
		switch t {
		case domain.TargetCPUFibCalc, domain.EngineCPU:
			wantCPU = true
		case domain.TargetGPUInproc:
			wantGPU = true
			gpuEngine = "inproc"
		case domain.TargetGPUCPU:
			wantGPU = true
			gpuEngine = "cpu"
		case domain.TargetGPUCUDA:
			wantGPU = true
			gpuEngine = "cuda"
		case domain.EngineGPU:
			wantGPU = true
		case domain.TargetColabProbe, domain.TargetColabGPU, domain.TargetColabCPU, domain.TargetColabCrossVerify, domain.EngineColab:
			wantColab = true
		}
	}
	return wantCPU, wantGPU, wantColab, gpuEngine
}

func (r *Runner) hasWSL() bool {
	if r.goos == "linux" {
		return true
	}
	if r.overrides.WSLBin != "" {
		return true
	}
	_, err := exec.LookPath("wsl.exe")
	return err == nil
}

func (r *Runner) wslBin() string {
	if r.overrides.WSLBin != "" {
		return r.overrides.WSLBin
	}
	return "wsl.exe"
}

func (r *Runner) fibCalcNativeBin() string {
	if r.goos == "windows" {
		if r.overrides.FibCalcWin != "" {
			return r.overrides.FibCalcWin
		}
		primary := filepath.Join(r.repoRoot, "CPU", "build", "fibcalc.exe")
		if fileExists(primary) {
			return primary
		}
		fallback := filepath.Join(r.repoRoot, "CPU", "fibcalc.exe")
		if fileExists(fallback) {
			return fallback
		}
		return primary
	}
	if r.overrides.FibCalcWSL != "" {
		return r.overrides.FibCalcWSL
	}
	return filepath.Join(r.repoRoot, "CPU", "build", "fibcalc")
}

func (r *Runner) fibCalcGMPBin() (string, error) {
	if r.overrides.FibCalcGMP != "" {
		return r.toLinuxPathIfWindows(r.overrides.FibCalcGMP)
	}
	p := filepath.Join(r.repoRoot, "CPU", "build", "fibcalc-gmp")
	return r.toLinuxPathIfWindows(p)
}

func (r *Runner) fibTitanNativeBin() string {
	if r.goos == "windows" {
		if r.overrides.FibTitanWin != "" {
			return r.overrides.FibTitanWin
		}
		return filepath.Join(r.repoRoot, "GPU", "build", "fibtitan.exe")
	}
	if r.overrides.FibTitanWSL != "" {
		return r.overrides.FibTitanWSL
	}
	return filepath.Join(r.repoRoot, "GPU", "build", "fibtitan")
}

func (r *Runner) fibTitanWSLBin() (binPath, workerDir string, err error) {
	if r.overrides.FibTitanWSL != "" {
		bp, convErr := r.toLinuxPathIfWindows(r.overrides.FibTitanWSL)
		if convErr != nil {
			return "", "", convErr
		}
		wd, wdErr := r.toLinuxPathIfWindows(filepath.Dir(r.overrides.FibTitanWSL))
		return bp, wd, wdErr
	}
	gpuBuild := filepath.Join(r.repoRoot, "GPU", "build")
	wd, err := r.toLinuxPathIfWindows(gpuBuild)
	if err != nil {
		return "", "", err
	}
	return wd + "/fibtitan", wd, nil
}

func (r *Runner) fibColabBin() (bin string, useWSL bool, err error) {
	if r.goos == "windows" {
		if r.overrides.FibColabWin != "" {
			return r.overrides.FibColabWin, false, nil
		}
		winPath := filepath.Join(r.repoRoot, "Colab", "build", "fibcolab.exe")
		if fileExists(winPath) {
			return winPath, false, nil
		}
		if r.overrides.FibColabWSL != "" {
			p, cErr := r.toLinuxPathIfWindows(r.overrides.FibColabWSL)
			return p, true, cErr
		}
		wslLocal := filepath.Join(r.repoRoot, "Colab", "build", "fibcolab")
		if fileExists(wslLocal) && r.hasWSL() {
			p, cErr := r.toLinuxPathIfWindows(wslLocal)
			return p, true, cErr
		}
		return winPath, false, nil
	}
	if r.overrides.FibColabWSL != "" {
		return r.overrides.FibColabWSL, false, nil
	}
	return filepath.Join(r.repoRoot, "Colab", "build", "fibcolab"), false, nil
}

func (r *Runner) toLinuxPathIfWindows(p string) (string, error) {
	if r.goos != "windows" {
		return p, nil
	}
	if strings.HasPrefix(p, "/") {
		return p, nil
	}
	return domain.WindowsToWSLPath(p)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func uint64Ptr(v uint64) *uint64 {
	return &v
}

func boolPtr(v bool) *bool {
	return &v
}

func elapsedMS(start time.Time) uint64 {
	ms := time.Since(start).Milliseconds()
	if ms < 0 {
		return 0
	}
	return uint64(ms)
}
