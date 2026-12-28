package sysinfo

import (
	"context"
	"errors"
	"fmt"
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
	// IOBackendIoUringDirect identifies Stage 1 O_DIRECT + native Linux io_uring I/O.
	IOBackendIoUringDirect = "io_uring_direct"
	// IOBackendPreadPoolDirect identifies Stage 2 O_DIRECT + 2..4-thread pread/pwrite pool I/O.
	IOBackendPreadPoolDirect = "pread_pool_direct"
	// IOBackendBufferedFadvise identifies Stage 3 buffered pread/pwrite + POSIX_FADV_DONTNEED fallback.
	IOBackendBufferedFadvise = "buffered_fadvise"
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
	IOBackendMode     string `json:"io_backend_mode,omitempty"`
	HasGPU            bool   `json:"has_gpu"`
	GPUName           string `json:"gpu_name,omitempty"`
	GPUVRAMTotalBytes uint64 `json:"gpu_vram_total_bytes"`
	GPUVRAMFreeBytes  uint64 `json:"gpu_vram_free_bytes"`
	CPUWorkerPath     string `json:"cpu_worker_path,omitempty"`
	CUDAWorkerPath    string `json:"cuda_worker_path,omitempty"`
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
		IOBackendMode:    probeIOBackendOS(vol.resolvedPath),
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

func parseIoUringDisabledSysctl(data []byte) int {
	trimmed := strings.TrimSpace(string(data))
	v, err := strconv.Atoi(trimmed)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func resolveIOBackendMode(oDirectOK bool, sysctlDisabled int, isRoot, uringBlocked bool) string {
	if !oDirectOK {
		return IOBackendBufferedFadvise
	}
	if uringBlocked || sysctlDisabled >= 2 || (sysctlDisabled == 1 && !isRoot) {
		return IOBackendPreadPoolDirect
	}
	return IOBackendIoUringDirect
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
