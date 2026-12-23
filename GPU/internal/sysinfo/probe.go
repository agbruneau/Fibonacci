package sysinfo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// R0MaxIndex is the upper bound for R0 uint64-register evaluation.
	R0MaxIndex uint64 = 93
	// R1AutoMaxIndex is the upper bound for automatic in-process R1 evaluation.
	R1AutoMaxIndex uint64 = 50_000_000
	// MaxSupportedIndex is the maximum Fibonacci index supported by FibTitan (2.5e18).
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
	// MinConfigurableLeafLimbs is the minimum allowed leaf size override.
	MinConfigurableLeafLimbs uint64 = 32
	// Max15SmoothNTTLen is the algebraic 15-smooth NTT ceiling (15 * 2^32).
	Max15SmoothNTTLen uint64 = 15 << 32
	// DefaultGPULeafLimbs is the calibrated 1.50 GiB leaf size for 16 GiB WDDM GPUs (D-02).
	DefaultGPULeafLimbs uint64 = 3 << 26
	// DiskSafetyMarginBytes is the mandatory 35 GiB physical disk safety margin (ENF-03).
	DiskSafetyMarginBytes uint64 = 35 << 30
	// RAMOSMarginBytes is the mandatory 6 GiB OS RAM reserve under WSL2/Linux (ENF-04).
	RAMOSMarginBytes uint64 = 6 << 30
	// ProfileBMinFreeBytes is the minimum free disk threshold for DiskProfileB (515 GiB).
	ProfileBMinFreeBytes uint64 = 515 << 30
	// DiskProfileA identifies the standard C: station disk profile (~412 GiB usable).
	DiskProfileA = "A"
	// DiskProfileB identifies an extended NVMe disk profile (>= 515 GiB free).
	DiskProfileB = "B"
)

const (
	defaultLeafSecSq  = 0.59
	defaultLeafSecMul = 1.05
	defaultNVMeAggGBs = 3.0
	giBBytes          = uint64(1) << 30
	miBBytes          = uint64(1) << 20
	kiBBytes          = uint64(1) << 10
)

const (
	log2PhiHi          uint64 = 0xb1b9d68a8e53425d
	log2PhiLo          uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a
)

var (
	// ErrSpillFilesystemRejected indicates a forbidden spill filesystem or mount (FAT32, Google Drive).
	ErrSpillFilesystemRejected = errors.New("sysinfo: spill filesystem or path rejected")
	// ErrInsufficientDiskBudget indicates insufficient or unknown physical free disk space.
	ErrInsufficientDiskBudget = errors.New("sysinfo: insufficient physical disk budget")
	// ErrInsufficientRAMBudget indicates insufficient available host RAM.
	ErrInsufficientRAMBudget = errors.New("sysinfo: insufficient host RAM budget")
	// ErrInvalidNTTLen indicates a requested NTT length exceeding Max15SmoothNTTLen.
	ErrInvalidNTTLen = errors.New("sysinfo: requested NTT length exceeds 15-smooth ceiling")
	// ErrInvalidLeafLimbs indicates an out-of-range leaf limb configuration.
	ErrInvalidLeafLimbs = errors.New("sysinfo: invalid leaf limbs")
	// ErrInprocRAMExceeded indicates an in-process calculation exceeding available RAM (E-06).
	ErrInprocRAMExceeded = errors.New("sysinfo: inproc RAM requirement exceeds available memory")
)

// HostInfo describes the probed local host resources and discovered native workers.
type HostInfo struct {
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	GoVersion         string `json:"go_version"`
	CPUCores          int    `json:"cpu_cores"`
	RAMTotalBytes     uint64 `json:"ram_total_bytes"`
	RAMAvailBytes     uint64 `json:"ram_avail_bytes"`
	SpillDir          string `json:"spill_dir"`
	SpillFS           string `json:"spill_fs"`
	SpillFSSafe       bool   `json:"spill_fs_safe"`
	DiskFreeBytes     uint64 `json:"disk_free_bytes"`
	DiskUsableBytes   uint64 `json:"disk_usable_bytes"`
	WSL2              bool   `json:"wsl2"`
	WSLMntCFreeBytes  uint64 `json:"wsl_mnt_c_free_bytes"`
	DiskProfile       string `json:"disk_profile"`
	HasGPU            bool   `json:"has_gpu"`
	GPUName           string `json:"gpu_name,omitempty"`
	GPUVRAMTotalBytes uint64 `json:"gpu_vram_total_bytes"`
	GPUVRAMFreeBytes  uint64 `json:"gpu_vram_free_bytes"`
	CPUWorkerPath     string `json:"cpu_worker_path,omitempty"`
	CUDAWorkerPath    string `json:"cuda_worker_path,omitempty"`
}

// ToomPlanRequest specifies operand size, leaf calibration, and resource budgets for OOC planning.
type ToomPlanRequest struct {
	OperandLimbs     uint64
	LeafLimbs        uint64
	RAMAvailBytes    uint64
	PhysFreeBytes    uint64
	CompactMode      string
	CheckpointPolicy string
	IsSquare         bool
	GPUGarner        bool
	LeafSecSq        float64
	LeafSecMul       float64
	NVMeAggGBs       float64
}

// ToomPlan holds the selected OOC decomposition, RAM mode, and projected resource usage.
type ToomPlan struct {
	CompactRoot       int
	Chain             []int
	RAMMode           string
	PeakRAMBytes      uint64
	PeakDiskBytes     uint64
	CheckpointBytes   uint64
	EstimatedLeaves   uint64
	EstimatedRWFactor float64
	EstimatedCostSec  float64
}

// PlanOptions configures pre-flight execution planning across regimes R0..R3.
type PlanOptions struct {
	TargetN           uint64
	Engine            string
	Format            string
	LeafLimbsOverride uint64
	CompactMode       string
	SpillDir          string
	WorkerDir         string
	PunchHole         bool
	CheckpointPolicy  string
}

// ExecutionPlan is the deterministic pre-flight plan emitted by plan and consumed by calc/list.
type ExecutionPlan struct {
	N               uint64 `json:"n"`
	Regime          string `json:"regime"`
	Engine          string `json:"engine"`
	Strategy        string `json:"strategy"`
	Bitlen          uint64 `json:"bitlen"`
	Limbs           uint64 `json:"limbs"`
	ResultBytes     uint64 `json:"result_bytes"`
	LeafLimbs       uint64 `json:"leaf_limbs"`
	LeafNTTLen      uint64 `json:"leaf_ntt_len"`
	ToomChain       []int  `json:"toom_chain,omitempty"`
	CompactRoot     int    `json:"compact_root"`
	RAMMode         string `json:"ram_mode,omitempty"`
	PeakRAMBytes    uint64 `json:"peak_ram_bytes"`
	PeakDiskBytes   uint64 `json:"peak_disk_bytes"`
	RAMAvailBytes   uint64 `json:"ram_avail_bytes"`
	DiskFreeBytes   uint64 `json:"disk_free_bytes"`
	DiskUsableBytes uint64 `json:"disk_usable_bytes"`
	DiskProfile     string `json:"disk_profile,omitempty"`
	ProbeInvoked    bool   `json:"probe_invoked"`
	LocalCUCost     uint64 `json:"local_cu_cost"`
	OK              bool   `json:"ok"`
	Reason          string `json:"reason,omitempty"`
}

type volumeProbeResult struct {
	fsType       string
	diskFree     uint64
	isWSL2       bool
	wslMntCFree  uint64
	resolvedPath string
}

// ShouldUseInproc is the single source of truth shared by calc, list, and plan (E-11).
func ShouldUseInproc(engine string, maxN, leafLimbs uint64) bool {
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "" {
		eng = "auto"
	}
	return eng == "inproc" || (eng == "auto" && maxN <= R1AutoMaxIndex && leafLimbs == 0)
}

// ProbeRAMOnly queries total and available host RAM without invoking nvidia-smi or statfs.
func ProbeRAMOnly() (totalBytes, availBytes uint64, err error) {
	return probeRAMOS()
}

// Probe inspects host memory, spill volume (fail-closed /mnt/c on WSL2), GPU, and native workers.
func Probe(ctx context.Context, spillDir, workerDir string) (*HostInfo, error) {
	if strings.TrimSpace(spillDir) == "" {
		spillDir = os.TempDir()
	}
	ramTotal, ramAvail, rErr := probeRAMOS()
	if rErr != nil {
		return nil, fmt.Errorf("%w: %w", ErrInsufficientRAMBudget, rErr)
	}

	vol, vErr := probeVolumeOS(spillDir)
	if vErr != nil {
		return nil, vErr
	}

	unsafe, _ := IsUnsafeSpillPath(spillDir, vol.fsType)
	usable := computeUsableDisk(vol.diskFree)
	info := &HostInfo{
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		GoVersion:        runtime.Version(),
		CPUCores:         runtime.NumCPU(),
		RAMTotalBytes:    ramTotal,
		RAMAvailBytes:    ramAvail,
		SpillDir:         vol.resolvedPath,
		SpillFS:          vol.fsType,
		SpillFSSafe:      !unsafe,
		DiskFreeBytes:    vol.diskFree,
		DiskUsableBytes:  usable,
		WSL2:             vol.isWSL2,
		WSLMntCFreeBytes: vol.wslMntCFree,
		DiskProfile:      classifyDiskProfile(vol.diskFree),
		CPUWorkerPath:    findWorkerBinary("fibtitan-cpu", workerDir),
		CUDAWorkerPath:   findWorkerBinary("fibtitan-cuda", workerDir),
	}

	gpuName, vramTotal, vramFree, hasGPU := probeGPU(ctx)
	info.HasGPU = hasGPU
	info.GPUName = gpuName
	info.GPUVRAMTotalBytes = vramTotal
	info.GPUVRAMFreeBytes = vramFree

	return info, nil
}

// IsUnsafeSpillPath rejects FAT32/vfat/msdos and Google Drive volumes (EF-11).
func IsUnsafeSpillPath(path, fsType string) (unsafe bool, reason string) {
	fsLow := strings.ToLower(strings.TrimSpace(fsType))
	switch fsLow {
	case "fat32", "vfat", "msdos", "fuse.drivefs":
		return true, fmt.Sprintf("filesystem %q is forbidden for OOC spill", fsType)
	}
	if strings.Contains(fsLow, "drivefs") {
		return true, fmt.Sprintf("filesystem %q is forbidden for OOC spill", fsType)
	}

	trimmed := strings.TrimSpace(path)
	if len(trimmed) >= 2 && (trimmed[0] == 'G' || trimmed[0] == 'g') && trimmed[1] == ':' {
		return true, "Google Drive volume G: is forbidden for OOC spill"
	}
	slashPath := strings.ToLower(strings.ReplaceAll(trimmed, "\\", "/"))
	if slashPath == "/mnt/g" || strings.HasPrefix(slashPath, "/mnt/g/") {
		return true, "WSL2 Google Drive mount /mnt/g is forbidden for OOC spill"
	}
	return false, ""
}

// Next15SmoothLen returns the smallest M = r0 * 2^k (r0 in {1,3,5,15}, 0 <= k <= 32)
// with M >= max(minLen, MinConfigurableLeafLimbs) and M <= Max15SmoothNTTLen.
func Next15SmoothLen(minLen uint64) (uint64, error) {
	if minLen > Max15SmoothNTTLen {
		return 0, fmt.Errorf("%w: %d > %d", ErrInvalidNTTLen, minLen, Max15SmoothNTTLen)
	}
	if minLen < MinConfigurableLeafLimbs {
		minLen = MinConfigurableLeafLimbs
	}
	best := Max15SmoothNTTLen
	radices := [4]uint64{1, 3, 5, 15}
	for _, r0 := range radices {
		for k := range uint(33) {
			cand := r0 << k
			if cand >= minLen {
				if cand < best {
					best = cand
				}
				break
			}
		}
	}
	return best, nil
}

// CalibrateGPULeafLimbs returns the calibrated 15-smooth GPU leaf limb count for a GPU's VRAM (D-02).
func CalibrateGPULeafLimbs(vramTotalBytes uint64) uint64 {
	switch {
	case vramTotalBytes <= 20*giBBytes:
		return DefaultGPULeafLimbs // 1.50 GiB (3 * 2^26, local 16 GiB WDDM)
	case vramTotalBytes <= 28*giBBytes:
		return 5 << 26 // 2.50 GiB (L4 24 GiB)
	case vramTotalBytes <= 48*giBBytes:
		return 1 << 29 // 4.00 GiB (A100 40 GiB)
	case vramTotalBytes <= 88*giBBytes:
		return 1 << 30 // 8.00 GiB (A100/H100 80 GiB)
	default:
		return 5 << 28 // 10.00 GiB (G4 96 GiB)
	}
}

// SolveOptimalToomChain selects the minimum total-cost (T_GPU + T_NVMe) non-increasing
// Toom/SB2x2/SB3x3 chain satisfying both RAM and physical disk budgets.
func SolveOptimalToomChain(req ToomPlanRequest) (ToomPlan, error) {
	if req.LeafLimbs < MinConfigurableLeafLimbs || req.LeafLimbs > Max15SmoothNTTLen/2 {
		return ToomPlan{}, fmt.Errorf("%w: %d", ErrInvalidLeafLimbs, req.LeafLimbs)
	}
	if req.RAMAvailBytes == 0 {
		return ToomPlan{}, fmt.Errorf("%w: available RAM is 0", ErrInsufficientRAMBudget)
	}
	normReq, roots, err := normalizeToomRequest(req)
	if err != nil {
		return ToomPlan{}, err
	}

	baseRAM := computeBaseRAM(normReq.LeafLimbs, normReq.GPUGarner)
	ramBudget := computeRAMBudget(normReq.RAMAvailBytes)
	if baseRAM > ramBudget {
		return ToomPlan{}, fmt.Errorf("%w: leaf worker VmHWM %d exceeds RAM budget %d",
			ErrInsufficientRAMBudget, baseRAM, ramBudget)
	}
	if normReq.OperandLimbs == 0 || normReq.OperandLimbs <= normReq.LeafLimbs {
		return ToomPlan{
			CompactRoot:      0,
			RAMMode:          "100%_RAM",
			PeakRAMBytes:     baseRAM,
			EstimatedLeaves:  1,
			EstimatedCostSec: selectLeafSec(normReq),
		}, nil
	}

	best, found, anyRAMFeasible := searchOptimalToomPlan(normReq, roots)
	if !found {
		if !anyRAMFeasible {
			return ToomPlan{}, fmt.Errorf("%w: no Toom chain fits within RAM budget %d bytes",
				ErrInsufficientRAMBudget, ramBudget)
		}
		return ToomPlan{}, fmt.Errorf("%w: no Toom chain fits within usable disk %d bytes",
			ErrInsufficientDiskBudget, computeUsableDisk(normReq.PhysFreeBytes))
	}
	return best, nil
}

func searchOptimalToomPlan(normReq ToomPlanRequest, roots []int) (best ToomPlan, found, anyRAMFeasible bool) {
	for _, root := range roots {
		rootFound := false
		for depth := 1; depth <= 4; depth++ {
			for _, chain := range generateDescendingChainsOfDepth(depth) {
				cand, ramOK, diskOK := evaluateCandidateWithReason(normReq, root, chain)
				if ramOK {
					anyRAMFeasible = true
				}
				if !ramOK || !diskOK {
					continue
				}
				rootFound = true
				if !found || isBetterPlan(cand, best) {
					best = cand
					found = true
				}
			}
			if rootFound {
				break
			}
		}
	}
	return best, found, anyRAMFeasible
}

// PlanExecution produces a deterministic pre-flight execution plan across R0..R3.
func PlanExecution(opts PlanOptions, host *HostInfo) (*ExecutionPlan, error) {
	if opts.TargetN > MaxSupportedIndex {
		return nil, fmt.Errorf("sysinfo: target index %d exceeds maximum %d", opts.TargetN, MaxSupportedIndex)
	}
	if opts.LeafLimbsOverride > 0 && (opts.LeafLimbsOverride < MinConfigurableLeafLimbs || opts.LeafLimbsOverride > Max15SmoothNTTLen/2) {
		return nil, fmt.Errorf("%w: %d", ErrInvalidLeafLimbs, opts.LeafLimbsOverride)
	}

	bitlen := estimateBitlenExact(opts.TargetN)
	limbs := limbsCount(bitlen)
	resBytes := uint64(24) + satMul64(limbs, 8)
	plan := &ExecutionPlan{
		N:           opts.TargetN,
		Bitlen:      bitlen,
		Limbs:       limbs,
		ResultBytes: resBytes,
		LocalCUCost: 0,
	}

	if ShouldUseInproc(opts.Engine, opts.TargetN, opts.LeafLimbsOverride) {
		return planInproc(opts, host, plan)
	}
	return planNativeWorker(opts, host, plan)
}

func planInproc(opts PlanOptions, host *HostInfo, plan *ExecutionPlan) (*ExecutionPlan, error) {
	plan.Engine = "inproc"
	plan.ProbeInvoked = false
	if opts.TargetN <= R0MaxIndex {
		plan.Regime = "R0"
		plan.Strategy = "uint64-registers"
		plan.PeakRAMBytes = 4096
		plan.PeakDiskBytes = 0
		plan.OK = true
		return plan, nil
	}

	plan.Regime = "R1"
	plan.Strategy = "inproc-big-int"
	plan.PeakRAMBytes = max(64*kiBBytes, satMul64(plan.ResultBytes, 6))
	plan.PeakDiskBytes = 0

	if opts.TargetN > R1AutoMaxIndex {
		var ramAvail uint64
		if host != nil && host.RAMAvailBytes > 0 {
			ramAvail = host.RAMAvailBytes
		} else {
			_, probedAvail, rErr := ProbeRAMOnly()
			if rErr != nil {
				plan.Reason = rErr.Error()
				return plan, fmt.Errorf("%w: %w", ErrInprocRAMExceeded, rErr)
			}
			ramAvail = probedAvail
		}
		plan.RAMAvailBytes = ramAvail
		if ramAvail == 0 || plan.PeakRAMBytes > ramAvail {
			plan.Reason = fmt.Sprintf("inproc requires %d bytes RAM, only %d bytes available", plan.PeakRAMBytes, ramAvail)
			return plan, fmt.Errorf("%w: %s", ErrInprocRAMExceeded, plan.Reason)
		}
	}
	plan.OK = true
	return plan, nil
}

func planNativeWorker(opts PlanOptions, host *HostInfo, plan *ExecutionPlan) (*ExecutionPlan, error) {
	if host == nil {
		plan.Reason = "host info required for native worker planning"
		return plan, fmt.Errorf("%w: %s", ErrInsufficientRAMBudget, plan.Reason)
	}
	plan.ProbeInvoked = true
	plan.RAMAvailBytes = host.RAMAvailBytes
	plan.DiskFreeBytes = host.DiskFreeBytes
	usableDisk := host.DiskUsableBytes
	if usableDisk == 0 && host.DiskFreeBytes > DiskSafetyMarginBytes {
		usableDisk = host.DiskFreeBytes - DiskSafetyMarginBytes
	}
	plan.DiskUsableBytes = usableDisk
	plan.DiskProfile = host.DiskProfile
	if plan.DiskProfile == "" {
		plan.DiskProfile = classifyDiskProfile(host.DiskFreeBytes)
	}

	resolvedEngine := resolveNativeEngine(opts.Engine, host)
	plan.Engine = resolvedEngine

	leafLimbs := resolveLeafLimbs(opts.LeafLimbsOverride, resolvedEngine, host)
	nttLen, nErr := Next15SmoothLen(satMul64(leafLimbs, 2))
	if nErr != nil {
		plan.Reason = nErr.Error()
		return plan, nErr
	}
	plan.LeafLimbs = leafLimbs
	plan.LeafNTTLen = nttLen

	parentLimbs := plan.Limbs/2 + 2
	if plan.Limbs == 0 {
		parentLimbs = 1
	}
	if parentLimbs <= leafLimbs {
		return planR2Direct(resolvedEngine, parentLimbs, host, plan)
	}
	return planR3OOC(opts, resolvedEngine, parentLimbs, leafLimbs, host, plan)
}

func planR2Direct(engine string, parentLimbs uint64, host *HostInfo, plan *ExecutionPlan) (*ExecutionPlan, error) {
	plan.Regime = "R2"
	plan.Strategy = "direct-15smooth"
	plan.RAMMode = "100%_RAM"
	mult := uint64(10)
	if engine == "cuda" {
		mult = 4
	}
	plan.PeakRAMBytes = max(64*kiBBytes, satMul64(satMul64(parentLimbs, 8), mult))
	plan.PeakDiskBytes = 0
	if host.RAMAvailBytes == 0 || plan.PeakRAMBytes > host.RAMAvailBytes {
		plan.Reason = fmt.Sprintf("R2 requires %d bytes RAM, available %d bytes", plan.PeakRAMBytes, host.RAMAvailBytes)
		return plan, fmt.Errorf("%w: %s", ErrInsufficientRAMBudget, plan.Reason)
	}
	plan.OK = true
	return plan, nil
}

func planR3OOC(opts PlanOptions, engine string, parentLimbs, leafLimbs uint64, host *HostInfo, plan *ExecutionPlan) (*ExecutionPlan, error) {
	spillPath := opts.SpillDir
	if strings.TrimSpace(spillPath) == "" {
		spillPath = host.SpillDir
	}
	if unsafe, reason := IsUnsafeSpillPath(spillPath, host.SpillFS); unsafe {
		plan.Reason = reason
		return plan, fmt.Errorf("%w: %s", ErrSpillFilesystemRejected, reason)
	}
	if host.DiskFreeBytes == 0 {
		plan.Reason = "physical free disk space unknown or zero"
		return plan, fmt.Errorf("%w: %s", ErrInsufficientDiskBudget, plan.Reason)
	}

	toomPlan, err := SolveOptimalToomChain(ToomPlanRequest{
		OperandLimbs:     parentLimbs,
		LeafLimbs:        leafLimbs,
		RAMAvailBytes:    host.RAMAvailBytes,
		PhysFreeBytes:    host.DiskFreeBytes,
		CompactMode:      opts.CompactMode,
		CheckpointPolicy: opts.CheckpointPolicy,
		IsSquare:         false,
		GPUGarner:        engine == "cuda",
	})
	if err != nil {
		plan.Regime = "R3"
		plan.Reason = err.Error()
		return plan, err
	}

	plan.Regime = "R3"
	plan.ToomChain = toomPlan.Chain
	plan.CompactRoot = toomPlan.CompactRoot
	plan.RAMMode = toomPlan.RAMMode
	plan.PeakRAMBytes = toomPlan.PeakRAMBytes
	plan.PeakDiskBytes = satAdd64(toomPlan.PeakDiskBytes, toomPlan.CheckpointBytes)
	switch {
	case toomPlan.RAMMode == "100%_RAM":
		plan.Strategy = "ooc-toom-ram"
	case toomPlan.CompactRoot == 2:
		plan.Strategy = "ooc-sb2-compact"
	case toomPlan.CompactRoot == 3:
		plan.Strategy = "ooc-sb3-compact"
	default:
		plan.Strategy = "ooc-toom-incremental"
	}
	plan.OK = true
	return plan, nil
}

func resolveNativeEngine(requested string, host *HostInfo) string {
	eng := strings.ToLower(strings.TrimSpace(requested))
	switch eng {
	case "cuda":
		return "cuda"
	case "cpu":
		return "cpu"
	default:
		if host.HasGPU && (host.CUDAWorkerPath != "" || host.CPUWorkerPath == "") {
			return "cuda"
		}
		return "cpu"
	}
}

func resolveLeafLimbs(override uint64, engine string, host *HostInfo) uint64 {
	if override > 0 {
		return override
	}
	if engine == "cuda" {
		return CalibrateGPULeafLimbs(host.GPUVRAMTotalBytes)
	}
	return calibrateCPULeafLimbs(host.RAMAvailBytes)
}

func calibrateCPULeafLimbs(ramAvailBytes uint64) uint64 {
	// 45% of RAMAvail divided by 128 bytes/limb, clamped to [4096, Max15SmoothNTTLen/2].
	est := (ramAvailBytes / 128) * 45 / 100
	if est < 4096 {
		return 4096
	}
	if est > Max15SmoothNTTLen/2 {
		return Max15SmoothNTTLen / 2
	}
	return est
}

func normalizeToomRequest(req ToomPlanRequest) (ToomPlanRequest, []int, error) {
	if req.LeafSecSq <= 0 {
		if req.GPUGarner {
			req.LeafSecSq = defaultLeafSecSq
		} else {
			req.LeafSecSq = 0.988
		}
	}
	if req.LeafSecMul <= 0 {
		if req.GPUGarner {
			req.LeafSecMul = defaultLeafSecMul
		} else {
			req.LeafSecMul = 1.515
		}
	}
	if req.NVMeAggGBs <= 0 {
		req.NVMeAggGBs = defaultNVMeAggGBs
	}

	cm := strings.ToLower(strings.TrimSpace(req.CompactMode))
	if cm == "" {
		cm = "auto"
	}
	req.CompactMode = cm
	var roots []int
	switch cm {
	case "auto":
		roots = []int{0, 2, 3}
	case "off":
		roots = []int{0}
	case "sb2":
		roots = []int{2}
	case "sb3":
		roots = []int{3}
	default:
		return ToomPlanRequest{}, nil, fmt.Errorf("sysinfo: invalid compact mode %q", req.CompactMode)
	}

	cp := strings.ToLower(strings.TrimSpace(req.CheckpointPolicy))
	switch cp {
	case "", "off", "auto", "half", "quarter", "all":
		req.CheckpointPolicy = cp
	default:
		return ToomPlanRequest{}, nil, fmt.Errorf("sysinfo: invalid checkpoint policy %q", req.CheckpointPolicy)
	}
	return req, roots, nil
}

func computeBaseRAM(leafLimbs uint64, gpuGarner bool) uint64 {
	leafBytes := satMul64(leafLimbs, 8)
	if gpuGarner {
		return satMul64(leafBytes, 4)
	}
	return satMul64(leafBytes, 10)
}

func computeRAMBudget(ramAvail uint64) uint64 {
	if ramAvail > RAMOSMarginBytes {
		return ramAvail - RAMOSMarginBytes
	}
	return ramAvail
}

func selectLeafSec(req ToomPlanRequest) float64 {
	if req.IsSquare {
		return req.LeafSecSq
	}
	return req.LeafSecMul
}

func generateDescendingChainsOfDepth(targetDepth int) [][]int {
	arities := [5]int{6, 5, 4, 3, 2}
	var out [][]int
	var rec func(cur []int, startIdx int)
	rec = func(cur []int, startIdx int) {
		if len(cur) == targetDepth {
			cp := make([]int, len(cur))
			copy(cp, cur)
			out = append(out, cp)
			return
		}
		for i := startIdx; i < len(arities); i++ {
			rec(append(cur, arities[i]), i)
		}
	}
	rec(nil, 0)
	return out
}

func evaluateCandidate(req ToomPlanRequest, compactRoot int, chain []int) (ToomPlan, bool) {
	plan, ramOK, diskOK := evaluateCandidateWithReason(req, compactRoot, chain)
	return plan, ramOK && diskOK
}

func evaluateCandidateWithReason(req ToomPlanRequest, compactRoot int, chain []int) (ToomPlan, bool, bool) {
	if len(chain) == 0 || !coversOperand(req.OperandLimbs, req.LeafLimbs, compactRoot, chain) {
		return ToomPlan{}, false, false
	}

	productBytes := satMul64(req.OperandLimbs, 16)
	baseRAM := computeBaseRAM(req.LeafLimbs, req.GPUGarner)
	ramBudget := computeRAMBudget(req.RAMAvailBytes)
	usableDisk := computeUsableDisk(req.PhysFreeBytes)
	leaves := estimateLeaves(compactRoot, chain, req.IsSquare)
	tGPU := float64(leaves) * selectLeafSec(req)

	modes := candidateModes(compactRoot, chain, productBytes, baseRAM, req.IsSquare)
	var best ToomPlan
	found := false
	ramOK := false

	for _, m := range modes {
		if m.peakRAM > ramBudget {
			continue
		}
		ramOK = true
		ckptBytes, ckptOK := computeCheckpointOverhead(req.CheckpointPolicy, compactRoot, productBytes, m.peakDisk, usableDisk)
		if !ckptOK {
			continue
		}
		if satAdd64(m.peakDisk, ckptBytes) > usableDisk {
			continue
		}
		sGB := float64(productBytes) / 1e9
		tNVMe := (m.rwFactor * sGB) / req.NVMeAggGBs
		cand := ToomPlan{
			CompactRoot:       compactRoot,
			Chain:             chain,
			RAMMode:           m.name,
			PeakRAMBytes:      m.peakRAM,
			PeakDiskBytes:     m.peakDisk,
			CheckpointBytes:   ckptBytes,
			EstimatedLeaves:   leaves,
			EstimatedRWFactor: m.rwFactor,
			EstimatedCostSec:  tGPU + tNVMe,
		}
		if !found || isBetterPlan(cand, best) {
			best = cand
			found = true
		}
	}
	return best, ramOK, found
}

type modeOption struct {
	name     string
	peakRAM  uint64
	peakDisk uint64
	rwFactor float64
}

func candidateModes(compactRoot int, chain []int, productBytes, baseRAM uint64, isSquare bool) []modeOption {
	if compactRoot == 0 {
		return nominalModes(chain, productBytes, baseRAM, isSquare)
	}
	return compactModes(compactRoot, chain, productBytes, baseRAM, isSquare)
}

func nominalModes(chain []int, productBytes, baseRAM uint64, isSquare bool) []modeOption {
	out := make([]modeOption, 0, 4)
	k0 := chain[0]
	rw0 := toomLevelRWFull(k0, isSquare)
	kappa0Num := uint64(2)
	kappa0Den := uint64(1)
	if isSquare {
		kappa0Num = 3
		kappa0Den = 2
	}

	// 1. 100%_RAM: inputs + accumulator in RAM, zero disk spill.
	ram100 := satAdd64(baseRAM, satMul64(productBytes, 2))
	out = append(out, modeOption{
		name:     "100%_RAM",
		peakRAM:  ram100,
		peakDisk: 0,
		rwFactor: 0,
	})

	// 2. FULL_RAM(L>=1): level 0 on disk, levels >= 1 in RAM.
	ramL1 := satAdd64(baseRAM, sumRAMCache(productBytes, 1, chain, 1))
	diskL1 := scaleRatioCeil(productBytes, kappa0Num, kappa0Den)
	out = append(out, modeOption{
		name:     "FULL_RAM(L>=1)",
		peakRAM:  ramL1,
		peakDisk: diskL1,
		rwFactor: rw0,
	})

	if len(chain) < 2 {
		return out
	}

	k1 := chain[1]
	uk0 := smallPositiveUint64(k0)
	// 3. HALF_RAM(acc_L1+L>=2): acc_L1 + levels >= 2 in RAM.
	accL1 := ceilDiv(productBytes, uk0)
	ramHalf := satAdd64(satAdd64(baseRAM, accL1), sumRAMCache(productBytes, 1, chain, 2))
	diskHalf := satAdd64(diskL1, ceilDiv(productBytes, uk0))
	rwHalf := rw0 + (float64(2*k0-1)/float64(k0))*toomLevelRWHalf(k1)
	out = append(out, modeOption{
		name:     "HALF_RAM(acc_L1+L>=2)",
		peakRAM:  ramHalf,
		peakDisk: diskHalf,
		rwFactor: rwHalf,
	})

	// 4. FULL_RAM(L>=2): levels 0 and 1 on disk, levels >= 2 in RAM.
	ramL2 := satAdd64(baseRAM, sumRAMCache(productBytes, 1, chain, 2))
	diskL2 := satAdd64(diskL1, scaleRatioCeil(productBytes, 2, uk0))
	rwL2 := rw0 + (float64(2*k0-1)/float64(k0))*(toomLevelRWFull(k1, false)+7.6)
	out = append(out, modeOption{
		name:     "FULL_RAM(L>=2)",
		peakRAM:  ramL2,
		peakDisk: diskL2,
		rwFactor: rwL2,
	})

	return out
}

func compactModes(m int, chain []int, productBytes, baseRAM uint64, isSquare bool) []modeOption {
	out := make([]modeOption, 0, 2)
	um := smallPositiveUint64(m)
	k1 := chain[0]
	uk1 := smallPositiveUint64(k1)
	sbFactor := float64(m * m)
	if isSquare {
		sbFactor = float64(m*(m+1)) / 2.0
	}
	diagOverhead := 4.4
	if m == 3 {
		diagOverhead = 5.1
	}

	// SBm+FULL_RAM(L>=2): disk peak = (1.50 + 1/(2m)) * S = (3m + 1) / (2m) * S.
	ramFull := satAdd64(baseRAM, sumRAMCache(productBytes, um, chain, 1))
	diskFull := scaleRatioCeil(productBytes, 3*um+1, 2*um)
	rwFull := (sbFactor/float64(m))*toomLevelRWFull(k1, false) + diagOverhead
	nameFull := fmt.Sprintf("SB%d+FULL_RAM(L>=2)", m)
	out = append(out, modeOption{
		name:     nameFull,
		peakRAM:  ramFull,
		peakDisk: diskFull,
		rwFactor: rwFull,
	})

	if m == 2 && len(chain) >= 2 {
		k2 := chain[1]
		accL2 := ceilDiv(productBytes, satMul64(um, uk1))
		ramHalf := satAdd64(satAdd64(baseRAM, accL2), sumRAMCache(productBytes, um, chain, 2))
		diskHalf := satAdd64(diskFull, ceilDiv(productBytes, satMul64(um, uk1)))
		rwHalf := rwFull + (sbFactor/float64(m))*(float64(2*k1-1)/float64(k1))*toomLevelRWHalf(k2)
		out = append(out, modeOption{
			name:     "SB2+HALF_RAM(acc_L2)",
			peakRAM:  ramHalf,
			peakDisk: diskHalf,
			rwFactor: rwHalf,
		})
	}
	return out
}

func sumRAMCache(productBytes, initialDiv uint64, chain []int, startIdx int) uint64 {
	div := initialDiv
	for i := 0; i < startIdx && i < len(chain); i++ {
		div = satMul64(div, smallPositiveUint64(chain[i]))
	}
	var sum uint64
	for i := startIdx; i < len(chain); i++ {
		sum = satAdd64(sum, scaleRatioCeil(productBytes, 2, div))
		div = satMul64(div, smallPositiveUint64(chain[i]))
	}
	return sum
}

func computeCheckpointOverhead(policy string, compactRoot int, productBytes, peakDisk, usableDisk uint64) (uint64, bool) {
	if policy == "" || policy == "off" {
		return 0, true
	}
	var halfExtra uint64
	switch compactRoot {
	case 0:
		halfExtra = 0
	case 2:
		halfExtra = ceilDiv(productBytes, 4)
	case 3:
		halfExtra = ceilDiv(productBytes, 3)
	}
	quarterExtra := ceilDiv(productBytes, 2)

	switch policy {
	case "half":
		return halfExtra, satAdd64(peakDisk, halfExtra) <= usableDisk
	case "quarter":
		return quarterExtra, satAdd64(peakDisk, quarterExtra) <= usableDisk
	case "all":
		both := satAdd64(halfExtra, quarterExtra)
		return both, satAdd64(peakDisk, both) <= usableDisk
	case "auto":
		if satAdd64(peakDisk, halfExtra) <= usableDisk {
			return halfExtra, true
		}
		if satAdd64(peakDisk, quarterExtra) <= usableDisk {
			return quarterExtra, true
		}
		return 0, false
	default:
		return 0, false
	}
}

func toomLevelRWFull(k int, isSquare bool) float64 {
	var base float64
	switch k {
	case 2:
		base = 7.0
	case 3:
		base = 12.6
	case 4:
		base = 18.3
	case 5:
		base = 24.0
	case 6:
		base = 29.9
	default:
		base = 29.9
	}
	if isSquare {
		return base * 0.85
	}
	return base
}

func toomLevelRWHalf(k int) float64 {
	switch k {
	case 2:
		return 2.5
	case 3:
		return 4.4
	case 4:
		return 6.3
	case 5:
		return 8.2
	case 6:
		return 10.1
	default:
		return 10.1
	}
}

func estimateLeaves(compactRoot int, chain []int, isSquare bool) uint64 {
	leaves := uint64(1)
	switch compactRoot {
	case 2:
		if isSquare {
			leaves = 3
		} else {
			leaves = 4
		}
	case 3:
		if isSquare {
			leaves = 6
		} else {
			leaves = 9
		}
	}
	for _, k := range chain {
		leaves = satMul64(leaves, toomLeafFactor(k))
	}
	return leaves
}

func coversOperand(operandLimbs, leafLimbs uint64, compactRoot int, chain []int) bool {
	div := smallPositiveUint64(compactRoot)
	for _, k := range chain {
		div = satMul64(div, smallPositiveUint64(k))
	}
	return ceilDiv(operandLimbs, div) <= leafLimbs
}

func smallPositiveUint64(v int) uint64 {
	switch v {
	case 2:
		return 2
	case 3:
		return 3
	case 4:
		return 4
	case 5:
		return 5
	case 6:
		return 6
	default:
		return 1
	}
}

func toomLeafFactor(k int) uint64 {
	switch k {
	case 2:
		return 3
	case 3:
		return 5
	case 4:
		return 7
	case 5:
		return 9
	case 6:
		return 11
	default:
		return 1
	}
}

func isBetterPlan(a, b ToomPlan) bool {
	const eps = 1e-6
	if math.Abs(a.EstimatedCostSec-b.EstimatedCostSec) > eps {
		return a.EstimatedCostSec < b.EstimatedCostSec
	}
	if a.PeakDiskBytes != b.PeakDiskBytes {
		return a.PeakDiskBytes < b.PeakDiskBytes
	}
	if a.EstimatedLeaves != b.EstimatedLeaves {
		return a.EstimatedLeaves < b.EstimatedLeaves
	}
	return a.PeakRAMBytes < b.PeakRAMBytes
}

func estimateBitlenExact(n uint64) uint64 {
	switch n {
	case 0:
		return 0
	case 1, 2:
		return 1
	case 3:
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, q0 := bits.Mul64(n, log2PhiLo)
	w1, c1 := bits.Add64(p1, q1, 0)
	w2 := p2 + c1
	_, b0 := bits.Sub64(q0, fracHalfLog2FiveLo, 0)
	_, b1 := bits.Sub64(w1, fracHalfLog2FiveHi, b0)
	return w2 - b1
}

func limbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

func computeUsableDisk(diskFree uint64) uint64 {
	if diskFree > DiskSafetyMarginBytes {
		return diskFree - DiskSafetyMarginBytes
	}
	return 0
}

func classifyDiskProfile(diskFree uint64) string {
	if diskFree >= ProfileBMinFreeBytes {
		return DiskProfileB
	}
	return DiskProfileA
}

func isWSL2KernelVersion(procVersion []byte) bool {
	low := strings.ToLower(string(procVersion))
	return strings.Contains(low, "microsoft") || strings.Contains(low, "wsl")
}

func parseProcMeminfo(data []byte) (total, avail uint64, err error) {
	var memFree, buffers, cached uint64
	var hasAvail bool
	for line := range strings.SplitSeq(string(data), "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		val, pErr := strconv.ParseUint(fields[0], 10, 64)
		if pErr != nil {
			continue
		}
		bytesVal := satMul64(val, 1024)
		switch strings.TrimSpace(key) {
		case "MemTotal":
			total = bytesVal
		case "MemAvailable":
			avail = bytesVal
			hasAvail = true
		case "MemFree":
			memFree = bytesVal
		case "Buffers":
			buffers = bytesVal
		case "Cached":
			cached = bytesVal
		}
	}
	if total == 0 {
		return 0, 0, errors.New("MemTotal missing or zero in /proc/meminfo")
	}
	if !hasAvail {
		avail = satAdd64(satAdd64(memFree, buffers), cached)
	}
	if avail > total {
		avail = total
	}
	return total, avail, nil
}

func parseMountsForPath(abs string, data []byte) (mountPoint, fsType string) {
	bestLen := -1
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		mp := strings.ReplaceAll(fields[1], `\040`, " ")
		fs := fields[2]
		if !pathUnderMount(abs, mp) {
			continue
		}
		if len(mp) > bestLen {
			bestLen = len(mp)
			mountPoint = mp
			fsType = fs
		}
	}
	if mountPoint == "" {
		return "/", fsType
	}
	return mountPoint, fsType
}

func pathUnderMount(abs, mp string) bool {
	if mp == "/" {
		return true
	}
	return abs == mp || strings.HasPrefix(abs, mp+"/")
}

func resolveWSL2DiskFree(spillDir, fsType string, isWSL2 bool, statfsFn func(string) (uint64, error)) (diskFree, mntCFree uint64, err error) {
	spillFree, sErr := statfsFn(spillDir)
	if sErr != nil {
		return 0, 0, fmt.Errorf("%w: statfs(%s): %w", ErrInsufficientDiskBudget, spillDir, sErr)
	}
	if isWSL2 && strings.EqualFold(fsType, "ext4") {
		cFree, cErr := statfsFn("/mnt/c")
		if cErr != nil {
			return 0, 0, fmt.Errorf("%w: WSL2 /mnt/c physical disk probe failed: %w", ErrInsufficientDiskBudget, cErr)
		}
		if cFree == 0 {
			return 0, 0, fmt.Errorf("%w: WSL2 /mnt/c reported 0 free bytes", ErrInsufficientDiskBudget)
		}
		return min(spillFree, cFree), cFree, nil
	}
	if spillFree == 0 {
		return 0, 0, fmt.Errorf("%w: statfs(%s) reported 0 free bytes", ErrInsufficientDiskBudget, spillDir)
	}
	if isWSL2 {
		if cFree, cErr := statfsFn("/mnt/c"); cErr == nil {
			mntCFree = cFree
		}
	}
	return spillFree, mntCFree, nil
}

func resolveExistingAncestry(path string, statFn func(string) (os.FileInfo, error)) (string, error) {
	probePath := filepath.Clean(path)
	for {
		info, err := statFn(probePath)
		if err == nil && info != nil && info.IsDir() {
			return probePath, nil
		}
		parent := filepath.Dir(probePath)
		if parent == probePath {
			return "", fmt.Errorf("%w: no existing directory ancestor for %q", ErrInsufficientDiskBudget, path)
		}
		probePath = parent
	}
}

func probeGPU(ctx context.Context) (name string, totalBytes, freeBytes uint64, ok bool) {
	tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(
		tctx,
		"nvidia-smi",
		"--query-gpu=name,memory.total,memory.free",
		"--format=csv,noheader,nounits",
	).Output()
	if err != nil {
		return "", 0, 0, false
	}
	return parseNvidiaSMIOutput(out)
}

func parseNvidiaSMIOutput(out []byte) (name string, totalBytes, freeBytes uint64, ok bool) {
	for line := range strings.SplitSeq(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		parts := strings.Split(trimmed, ",")
		if len(parts) < 3 {
			continue
		}
		totalMiB, tErr := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
		freeMiB, fErr := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 64)
		if tErr != nil || fErr != nil {
			continue
		}
		return strings.TrimSpace(parts[0]), satMul64(totalMiB, miBBytes), satMul64(freeMiB, miBBytes), true
	}
	return "", 0, 0, false
}

func findWorkerBinary(baseName, workerDir string) string {
	candidates := []string{baseName}
	if runtime.GOOS == "windows" {
		candidates = append([]string{baseName + ".exe"}, candidates...)
	}

	var dirs []string
	if strings.TrimSpace(workerDir) != "" {
		dirs = append(dirs, workerDir)
	}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	dirs = append(dirs, "build", filepath.Join("..", "build"))

	for _, dir := range dirs {
		for _, name := range candidates {
			full := filepath.Join(dir, name)
			if isExecutableFile(full) {
				if abs, err := filepath.Abs(full); err == nil {
					return abs
				}
				return full
			}
		}
	}
	for _, name := range candidates {
		if found, err := exec.LookPath(name); err == nil && isExecutableFile(found) {
			return found
		}
	}
	return ""
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func satMul64(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

func satAdd64(a, b uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return math.MaxUint64
	}
	return sum
}

func ceilDiv(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	return (a-1)/b + 1
}

func scaleRatioCeil(val, num, den uint64) uint64 {
	if val == 0 || num == 0 || den == 0 {
		return 0
	}
	hi, lo := bits.Mul64(val, num)
	if hi >= den {
		return math.MaxUint64
	}
	q, r := bits.Div64(hi, lo, den)
	if r > 0 {
		return satAdd64(q, 1)
	}
	return q
}
