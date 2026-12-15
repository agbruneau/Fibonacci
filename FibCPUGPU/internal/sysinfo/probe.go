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
	"sync"
	"time"
)

// Canonical IEC/SI storage and policy thresholds (PRD 3.3, 4.4, 5.2, 5.3).
const (
	KiB uint64 = 1024
	MiB uint64 = 1024 * KiB
	GiB uint64 = 1024 * MiB
	GB  uint64 = 1_000_000_000

	MinRAMRamModeBytes    uint64 = 33 * GiB
	MinRAMSpillModeBytes  uint64 = 23 * GiB
	SpillMinFreeBytes     uint64 = 16 * GiB
	MaxLocalBinBytes      uint64 = 10 * GB
	FAT32MaxFileBytes     uint64 = 4 * GiB
	MinSafetyReserveBytes uint64 = 4 * GiB

	cudaOverheadBytes uint64 = 60 * GiB / 100

	MemoryModeRAM          = "ram"
	MemoryModeSpillODirect = "spill-odirect"
	MemoryModeInsufficient = "insufficient"

	subprocProbeTimeout = 2 * time.Second
)

// VRAMTier identifies the selected CUDA execution memory tier.
type VRAMTier string

// All 7 parametric VRAM tiers (GM-EXACT-05 in J2-J4, GM-COLAB-09 in J5).
const (
	VRAMTierC0Direct VRAMTier = "C(0-direct)"
	VRAMTierC0Kara   VRAMTier = "C(0-kara)"
	VRAMTierCi2Buf   VRAMTier = "C(i)-2buf"
	VRAMTierCiPlus   VRAMTier = "C(i)+"
	VRAMTierCiiB     VRAMTier = "C(ii-b)"
	VRAMTierCi       VRAMTier = "C(i)"
	VRAMTierCiii     VRAMTier = "C(iii)"
)

// Sentinel errors returned by preflight probes and resource guards (map to exit 4).
var (
	ErrHostRAMInsufficient = errors.New("insufficient host RAM")
	ErrVRAMInsufficient    = errors.New("insufficient GPU VRAM")
	ErrDiskBudgetExceeded  = errors.New("disk budget exceeded")
	ErrFAT32Rejected       = errors.New("FAT32 or G: drive rejected")
	ErrSpillDirInvalid     = errors.New("invalid spill directory")
	ErrWorkerUnavailable   = errors.New("worker binary unavailable")
)

// HostInfo captures the probed host hardware and storage capabilities for doctor and preflight checks.
type HostInfo struct {
	OS                   string `json:"os"`
	CPUCores             int    `json:"cpu_cores"`
	MemTotalBytes        uint64 `json:"mem_total_bytes"`
	MemAvailableBytes    uint64 `json:"mem_available_bytes"`
	GPUName              string `json:"gpu_name"`
	VRAMFreeBytes        uint64 `json:"vram_free_bytes"`
	NVMeFreeBytes        uint64 `json:"nvme_free_bytes"`
	MemoryMode100B       string `json:"memory_mode_100b"`
	WSLConfigRecommended bool   `json:"wslconfig_recommended"`

	SpillDir          string `json:"-"`
	SpillFSType       string `json:"-"`
	SpillFree         uint64 `json:"-"`
	SpillIsFAT32      bool   `json:"-"`
	WSL2Available     bool   `json:"-"`
	WSL2MemAvailBytes uint64 `json:"-"`
	CPUModel          string `json:"-"`
	VRAMTotalBytes    uint64 `json:"-"`
}

type memStats struct {
	totalBytes     uint64
	availableBytes uint64
	isWSL2         bool
}

// AllVRAMTiers returns all 7 normative VRAM tier identifiers in descending footprint order.
func AllVRAMTiers() []VRAMTier {
	return []VRAMTier{
		VRAMTierC0Direct,
		VRAMTierC0Kara,
		VRAMTierCi2Buf,
		VRAMTierCiPlus,
		VRAMTierCiiB,
		VRAMTierCi,
		VRAMTierCiii,
	}
}

// Probe gathers live host memory, GPU, spill directory, and NVMe free space metrics.
func Probe(ctx context.Context) HostInfo {
	if ctx == nil {
		ctx = context.Background()
	}
	wd, err := os.Getwd()
	if err != nil || wd == "" {
		wd = "."
	}
	return ProbeForPaths(ctx, wd, defaultSpillDir())
}

// ProbeForPaths gathers live host diagnostics using explicit target and spill directories.
func ProbeForPaths(ctx context.Context, targetPath, spillDir string) HostInfo {
	if ctx == nil {
		ctx = context.Background()
	}
	if targetPath == "" {
		targetPath = "."
	}
	if spillDir == "" {
		spillDir = defaultSpillDir()
	}

	mem := probeHostMemory()
	cpuModel := probeCPUModel()
	targetVol, _ := volumeProbeFunc(targetPath)
	spillVol, _ := volumeProbeFunc(spillDir)
	gpuName, vramFree, vramTotal, wslAvail, wslAvailMem := probeGPUAndWSL(ctx, mem.isWSL2)

	mode, polErr := SelectRAMPolicy(mem.availableBytes, "auto", 0)
	if polErr != nil {
		mode = MemoryModeInsufficient
	}

	wslRecommended := false
	if mem.isWSL2 {
		wslRecommended = mem.availableBytes < MinRAMRamModeBytes
	} else if runtime.GOOS == "windows" && wslAvail && wslAvailMem > 0 && wslAvailMem < MinRAMRamModeBytes {
		wslRecommended = true
	}

	return HostInfo{
		OS:                   runtime.GOOS,
		CPUCores:             runtime.NumCPU(),
		MemTotalBytes:        mem.totalBytes,
		MemAvailableBytes:    mem.availableBytes,
		GPUName:              gpuName,
		VRAMFreeBytes:        vramFree,
		NVMeFreeBytes:        targetVol.FreeBytes,
		MemoryMode100B:       mode,
		WSLConfigRecommended: wslRecommended,
		SpillDir:             spillDir,
		SpillFSType:          spillVol.FSType,
		SpillFree:            spillVol.FreeBytes,
		SpillIsFAT32:         spillVol.IsFAT32,
		WSL2Available:        wslAvail,
		WSL2MemAvailBytes:    wslAvailMem,
		CPUModel:             cpuModel,
		VRAMTotalBytes:       vramTotal,
	}
}

func probeGPUAndWSL(ctx context.Context, isWSL2 bool) (gpuName string, vramFree, vramTotal uint64, wslAvail bool, wslAvailMem uint64) {
	if runtime.GOOS != "windows" {
		gpuName, vramFree, vramTotal = probeGPUDetails(ctx)
		wslAvail, wslAvailMem = probeWSLRuntime(ctx, isWSL2)
		return gpuName, vramFree, vramTotal, wslAvail, wslAvailMem
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		wslAvail, wslAvailMem = probeWSLRuntime(ctx, isWSL2)
	}()
	gpuName, vramFree, vramTotal = probeGPUDetails(ctx)
	wg.Wait()
	return gpuName, vramFree, vramTotal, wslAvail, wslAvailMem
}

// SelectRAMPolicy selects "ram" or "spill-odirect" according to the 33 GiB / 23 GiB policy
// (exact at <= 100B, scaling linearly beyond ref100BPeak = limbsForFib(100B) * 30).
func SelectRAMPolicy(memAvail uint64, spillFlag string, peakNeeded uint64) (string, error) {
	if spillFlag == "" {
		spillFlag = "auto"
	}
	if spillFlag != "auto" && spillFlag != "off" && spillFlag != "on" {
		return "", fmt.Errorf("invalid spill mode %q: expected auto|off|on", spillFlag)
	}

	maxN := EstimateMaxSupportedNFromRAM(memAvail, spillFlag == "on")
	ref100BPeak := satMul64(limbsForFib(100_000_000_000), 30)
	if peakNeeded == 0 || (peakNeeded >= MinRAMSpillModeBytes && peakNeeded <= ref100BPeak) {
		return selectRAMPolicyScaled(memAvail, spillFlag, MinRAMRamModeBytes, MinRAMSpillModeBytes, maxN)
	}
	if peakNeeded > ref100BPeak {
		reqRAM := mulDivCeil64(MinRAMRamModeBytes, peakNeeded, ref100BPeak)
		reqSpill := mulDivCeil64(MinRAMSpillModeBytes, peakNeeded, ref100BPeak)
		return selectRAMPolicyScaled(memAvail, spillFlag, reqRAM, reqSpill, maxN)
	}

	req := mulAddSafety15Pct(peakNeeded)
	if memAvail < req {
		return "", fmt.Errorf(
			"%w (mem_available_bytes=%d, required_bytes=%d, max_supported_n=%d, requested_bytes=%d, free_bytes=%d, hint=%q)",
			ErrHostRAMInsufficient, memAvail, req, maxN, req, memAvail,
			`set memory=52GB in %USERPROFILE%\.wslconfig`,
		)
	}
	if spillFlag == "on" {
		return MemoryModeSpillODirect, nil
	}
	return MemoryModeRAM, nil
}

func selectRAMPolicyScaled(memAvail uint64, spillFlag string, reqRAM, reqSpill, maxN uint64) (string, error) {
	const hint = `set memory=52GB in %USERPROFILE%\.wslconfig`
	switch spillFlag {
	case "off":
		if memAvail < reqRAM {
			return "", fmt.Errorf(
				"%w for --spill off (mem_available_bytes=%d, required_bytes=%d, max_supported_n=%d, requested_bytes=%d, free_bytes=%d, hint=%q)",
				ErrHostRAMInsufficient, memAvail, reqRAM, maxN, reqRAM, memAvail, hint,
			)
		}
		return MemoryModeRAM, nil
	case "on":
		if memAvail < reqSpill {
			return "", fmt.Errorf(
				"%w for --spill on (mem_available_bytes=%d, required_bytes=%d, max_supported_n=%d, requested_bytes=%d, free_bytes=%d, hint=%q)",
				ErrHostRAMInsufficient, memAvail, reqSpill, maxN, reqSpill, memAvail, hint,
			)
		}
		return MemoryModeSpillODirect, nil
	default:
		if memAvail >= reqRAM {
			return MemoryModeRAM, nil
		}
		if memAvail >= reqSpill {
			return MemoryModeSpillODirect, nil
		}
		return "", fmt.Errorf(
			"%w (mem_available_bytes=%d, required_bytes=%d, max_supported_n=%d, requested_bytes=%d, free_bytes=%d, hint=%q)",
			ErrHostRAMInsufficient, memAvail, reqSpill, maxN, reqSpill, memAvail, hint,
		)
	}
}

func mulDivCeil64(a, b, d uint64) uint64 {
	if d == 0 {
		return math.MaxUint64
	}
	hi, lo := bits.Mul64(a, b)
	if hi >= d {
		return math.MaxUint64
	}
	q, r := bits.Div64(hi, lo, d)
	if r != 0 && q < math.MaxUint64 {
		q++
	}
	return q
}

// EstimateMaxSupportedNFromRAM estimates the largest N executable within memAvail bytes.
func EstimateMaxSupportedNFromRAM(memAvail uint64, spillOn bool) uint64 {
	// At 100B, ram peak is 28.80 GiB (guard 33 GiB) and spill peak is 20.72 GiB (guard 23 GiB).
	bytesPer100BN := float64(MinRAMRamModeBytes)
	if spillOn {
		bytesPer100BN = float64(MinRAMSpillModeBytes)
	}
	if memAvail == 0 {
		return 0
	}
	ratio := float64(memAvail) / bytesPer100BN
	est := uint64(ratio * 100_000_000_000.0)
	if est < 93 {
		return 93
	}
	return est
}

func mulAddSafety15Pct(v uint64) uint64 {
	hi, prod := bits.Mul64(v, 115)
	if hi != 0 {
		return math.MaxUint64
	}
	q := prod / 100
	if prod%100 != 0 && q < math.MaxUint64 {
		q++
	}
	return q
}

// VBudgetBytes returns V_budget = min(0.92 * free, free - 1 GiB) with underflow saturation at 0.
func VBudgetBytes(vramFree uint64) uint64 {
	if vramFree <= GiB {
		return 0
	}
	minus1G := vramFree - GiB
	pct92 := (vramFree/100)*92 + ((vramFree%100)*92)/100
	if pct92 < minus1G {
		return pct92
	}
	return minus1G
}

// ReqTierGuardBytes computes the parametric VRAM requirement guard (~3% margin + 0.60 GiB overhead).
func ReqTierGuardBytes(tier VRAMTier, maxN uint64) uint64 {
	limbsHalf := limbsForFib(maxN/2 + maxN%2)
	minFFT := satMul64(limbsHalf, 2)
	if minFFT < 1024 {
		minFFT = 1024
	}
	nfft := next5Smooth(minFFT)
	bDirect := satMul64(nfft, 8)
	bKara := bDirect / 2
	bOp := satMul64(limbsHalf, 8)
	bHalf := bOp / 2

	var raw uint64
	switch tier {
	case VRAMTierC0Direct:
		raw = satAdd64(satAdd64(satMul64(bDirect, 3), satMul64(bOp, 2)), cudaOverheadBytes)
	case VRAMTierC0Kara:
		raw = satAdd64(satAdd64(satMul64(bKara, 5), satMul64(bOp, 2)), cudaOverheadBytes)
	case VRAMTierCi2Buf:
		raw = satAdd64(satAdd64(satMul64(bDirect, 2), bOp), cudaOverheadBytes)
	case VRAMTierCiPlus:
		raw = satAdd64(satAdd64(bDirect, bOp), cudaOverheadBytes)
	case VRAMTierCiiB:
		raw = satAdd64(satAdd64(satMul64(bKara, 2), bHalf), cudaOverheadBytes)
	case VRAMTierCi:
		raw = satAdd64(bDirect, cudaOverheadBytes)
	default:
		return 220 * GiB / 100
	}
	return applyVRAMGuardMargin(raw)
}

func applyVRAMGuardMargin(raw uint64) uint64 {
	if raw == math.MaxUint64 {
		return math.MaxUint64
	}
	if raw < 3*GiB {
		guarded := satAdd64(raw, GiB/10)
		return roundNearestStep(guarded, GiB/10)
	}
	if raw < 12*GiB {
		guarded := mulPermille(raw, 1035)
		return ceilToStep(guarded, GiB/20)
	}
	guarded := mulPermille(raw, 1028)
	return ceilToStep(guarded, GiB/2)
}

func mulPermille(v, permille uint64) uint64 {
	hi, lo := bits.Mul64(v, permille)
	if hi != 0 {
		q, _ := bits.Div64(hi, lo, 1000)
		return q
	}
	return lo / 1000
}

func ceilToStep(v, step uint64) uint64 {
	if step == 0 || v == 0 {
		return v
	}
	rem := v % step
	if rem == 0 {
		return v
	}
	return satAdd64(v, step-rem)
}

func roundNearestStep(v, step uint64) uint64 {
	if step == 0 || v == 0 {
		return v
	}
	rem := v % step
	if rem*2 >= step {
		return satAdd64(v, step-rem)
	}
	return v - rem
}

// SelectVRAMTier selects the best VRAM tier matching CUDA select_vram_tier parity
// (C(0-direct) -> C(0-kara) -> C(i)-2buf -> C(i)+ -> C(i) -> C(iii) Bailey).
func SelectVRAMTier(vramFree, maxN uint64) (VRAMTier, error) {
	if vramFree == 0 {
		req := ReqTierGuardBytes(VRAMTierCiii, maxN)
		return "", fmt.Errorf(
			"%w: no CUDA VRAM available (max_supported_n=0, requested_bytes=%d, free_bytes=0)",
			ErrVRAMInsufficient, req,
		)
	}
	budget := VBudgetBytes(vramFree)
	ordered := [...]VRAMTier{
		VRAMTierC0Direct,
		VRAMTierC0Kara,
		VRAMTierCi2Buf,
		VRAMTierCiPlus,
		VRAMTierCi,
	}
	for _, candidate := range ordered {
		if budget >= ReqTierGuardBytes(candidate, maxN) {
			return candidate, nil
		}
	}
	return VRAMTierCiii, nil
}

func limbsForFib(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	if n <= 2 {
		return 1
	}
	// bitlen(F(n)) ~= n*log2(phi) - 0.5*log2(5) + 1; upper-bounded 128-bit arithmetic avoids float drift and uint64 overflow.
	const scale = 10_000_000_000_000_000
	hi, lo := bits.Mul64(n, 6942419136306173)
	bitlen, _ := bits.Div64(hi, lo, scale)
	if bitlen == 0 {
		bitlen = 1
	}
	return (bitlen-1)/64 + 1
}

func next5Smooth(target uint64) uint64 {
	if target <= 1024 {
		return 1024
	}
	best := uint64(math.MaxUint64)
	for _, mult := range []uint64{1, 3, 5} {
		cand := mult
		for cand < target {
			if cand > math.MaxUint64/2 {
				cand = math.MaxUint64
				break
			}
			cand *= 2
		}
		if cand >= target && cand < best {
			best = cand
		}
	}
	return best
}

func satMul64(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

func satAdd64(a, b uint64) uint64 {
	sum, c := bits.Add64(a, b, 0)
	if c != 0 {
		return math.MaxUint64
	}
	return sum
}

func defaultSpillDir() string {
	dir := os.TempDir()
	if dir == "" {
		return "."
	}
	return filepath.Clean(dir)
}

// ProbeGPU probes local NVIDIA GPU name and free VRAM bytes via nvidia-smi (0 when absent).
func ProbeGPU(ctx context.Context) (gpuName string, vramFree uint64) {
	if ctx == nil {
		ctx = context.Background()
	}
	return probeGPU(ctx)
}

func probeGPU(ctx context.Context) (gpuName string, vramFree uint64) {
	gpuName, vramFree, _ = probeGPUDetails(ctx)
	return gpuName, vramFree
}

func probeGPUDetails(ctx context.Context) (gpuName string, vramFree, vramTotal uint64) {
	bin, err := findNvidiaSMI()
	if err != nil {
		return "", 0, 0
	}
	pCtx, cancel := context.WithTimeout(ctx, subprocProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(pCtx, "./nvidia-smi", "--query-gpu=name,memory.free,memory.total", "--format=csv,noheader,nounits")
	cmd.Path = bin
	out, oErr := cmd.Output()
	if oErr != nil {
		return "", 0, 0
	}
	return parseNvidiaSMIDetails(out)
}

func parseNvidiaSMIDetails(out []byte) (gpuName string, vramFree, vramTotal uint64) {
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		mibFreeStr := strings.TrimSpace(parts[1])
		mibFree, pErr := strconv.ParseUint(mibFreeStr, 10, 64)
		if pErr != nil {
			continue
		}
		var vramTotalBytes uint64
		if len(parts) >= 3 {
			mibTotalStr := strings.TrimSpace(parts[2])
			if mibTotal, tErr := strconv.ParseUint(mibTotalStr, 10, 64); tErr == nil {
				vramTotalBytes = satMul64(mibTotal, MiB)
			}
		}
		return name, satMul64(mibFree, MiB), vramTotalBytes
	}
	return "", 0, 0
}

func parseNvidiaSMIOutput(out []byte) (gpuName string, vramFree uint64) {
	gpuName, vramFree, _ = parseNvidiaSMIDetails(out)
	return gpuName, vramFree
}

func findNvidiaSMI() (string, error) {
	if p, err := exec.LookPath("nvidia-smi"); err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" {
		const wslNvidiaSMI = "/usr/lib/wsl/lib/nvidia-smi"
		if info, err := os.Stat(wslNvidiaSMI); err == nil && !info.IsDir() {
			return wslNvidiaSMI, nil
		}
	}
	return "", exec.ErrNotFound
}

func probeWSLRuntime(ctx context.Context, alreadyWSL bool) (available bool, availBytes uint64) {
	if alreadyWSL {
		return true, 0
	}
	if runtime.GOOS != "windows" {
		return false, 0
	}
	wslBin, err := exec.LookPath("wsl.exe")
	if err != nil {
		return false, 0
	}
	pCtx, cancel := context.WithTimeout(ctx, subprocProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(pCtx, "./wsl.exe", "-e", "cat", "/proc/meminfo")
	cmd.Path = wslBin
	out, oErr := cmd.Output()
	if oErr != nil {
		return false, 0
	}
	_, avail := parseProcMeminfo(out)
	return true, avail
}

func parseProcMeminfo(data []byte) (totalBytes, availBytes uint64) {
	var memFree, buffers, cached uint64
	for line := range strings.SplitSeq(string(data), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(v)
		if len(fields) == 0 {
			continue
		}
		kib, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		bytesVal := satMul64(kib, KiB)
		switch strings.TrimSpace(k) {
		case "MemTotal":
			totalBytes = bytesVal
		case "MemAvailable":
			availBytes = bytesVal
		case "MemFree":
			memFree = bytesVal
		case "Buffers":
			buffers = bytesVal
		case "Cached":
			cached = bytesVal
		}
	}
	if availBytes == 0 {
		availBytes = satAdd64(memFree, satAdd64(buffers, cached))
	}
	return totalBytes, availBytes
}
