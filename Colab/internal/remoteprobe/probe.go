package remoteprobe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"path"
	"strconv"
	"strings"
)

const (
	// R0MaxIndex is the upper bound for R0 uint64-register evaluation.
	R0MaxIndex uint64 = 93
	// R1AutoMaxIndex is the upper bound for automatic in-process R1 evaluation.
	R1AutoMaxIndex uint64 = 50_000_000
	// MaxSupportedIndex is the maximum Fibonacci index supported across Fib (2.5e18).
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
	// ColabStandardMaxIndex is the fail-closed upper bound on standard Colab runtimes (2T).
	ColabStandardMaxIndex uint64 = 2_000_000_000_000
	// CPUUnmeasuredThreshold is the upper bound above which CPU mode requires --allow-unmeasured.
	CPUUnmeasuredThreshold uint64 = 100_000_000_000

	// MinConfigurableLeafLimbs is the minimum allowed leaf size override.
	MinConfigurableLeafLimbs uint64 = 32
	// Max15SmoothNTTLen is the algebraic 15-smooth NTT ceiling (15 * 2^32).
	Max15SmoothNTTLen uint64 = 15 << 32
	// DefaultGPULeafLimbs is the calibrated 1.50 GiB leaf size for <= 20 GiB GPUs (D-02).
	DefaultGPULeafLimbs uint64 = 3 << 26
	// DiskSafetyMarginBytes is the mandatory 35 GiB physical disk safety margin (ENF-03).
	DiskSafetyMarginBytes uint64 = 35 << 30
	// RAMOSMarginBytes is the mandatory 6 GiB OS RAM reserve under Linux (ENF-04).
	RAMOSMarginBytes uint64 = 6 << 30

	// DefaultMaxCertBytes bounds remote probe / certificate JSON payloads.
	DefaultMaxCertBytes = 64 * 1024

	// SequenceFib selects Fibonacci sequence F(n) (default).
	SequenceFib = "fib"
	// SequenceLucas selects Lucas sequence L(n).
	SequenceLucas = "lucas"
	// SequencePair selects both F(n) and L(n).
	SequencePair = "pair"

	kiBBytes uint64 = 1 << 10
	miBBytes uint64 = 1 << 20
	giBBytes uint64 = 1 << 30

	log2PhiHi          uint64 = 0xb1b9d68a8e53425d
	log2PhiLo          uint64 = 0xe48fc7426f0c4428
	fracHalfLog2FiveHi uint64 = 0x2934f0979a3715fc
	fracHalfLog2FiveLo uint64 = 0x9257edfe9b5fb69a

	cpuStateMultiplier        uint64 = 6
	cpuFFTBufferMultiplier    uint64 = 10
	cpuCacheMultiplier        uint64 = 48
	cpuCacheMaxBytes          uint64 = 512 << 20
	cpuOverheadLinearMult     uint64 = 2
	cpuOverheadPoolWarmMult   uint64 = 114
	cpuOverheadPoolWarmMax    uint64 = 768 << 20
	cpuNTTBudgetKneeBytes     uint64 = 1536 << 20
	cpuBaselineBytes          uint64 = 10 << 20
	cpuNTTStateMultiplier     uint64 = 1
	cpuNTTFFTMultiplier       uint64 = 3
	maxColabSyncRunSeconds    uint64 = 45 * 60
	defaultBuildOverheadSec   uint64 = 45
	defaultCUDABuildOverheadS uint64 = 55
)

var (
	// ErrInvalidIndex indicates an index exceeding MaxSupportedIndex.
	ErrInvalidIndex = errors.New("remoteprobe: target index exceeds maximum supported value")
	// ErrInvalidNTTLen indicates a requested NTT length exceeding Max15SmoothNTTLen.
	ErrInvalidNTTLen = errors.New("remoteprobe: requested NTT length exceeds 15-smooth ceiling")
	// ErrUnknownProfile indicates an unrecognized offline GPU profile name.
	ErrUnknownProfile = errors.New("remoteprobe: unknown GPU profile")
	// ErrInvalidMode indicates an unsupported execution mode.
	ErrInvalidMode = errors.New("remoteprobe: unsupported execution mode")
	// ErrInvalidSequence indicates an unsupported sequence mode.
	ErrInvalidSequence = errors.New("remoteprobe: unsupported sequence (allowed: fib, lucas, pair)")
	// ErrExceedsColabLimit indicates N >= 2T on standard Colab runtimes.
	ErrExceedsColabLimit = errors.New("remoteprobe: N >= 2T exceeds standard Colab ephemeral /tmp and proxy limits")
	// ErrInsufficientDisk indicates /tmp lacks PeakDisk + 35 GiB safety margin.
	ErrInsufficientDisk = errors.New("remoteprobe: insufficient /tmp disk space for 35 GiB safety margin")
	// ErrInsufficientRAM indicates VM RAM is below engine peak memory requirements.
	ErrInsufficientRAM = errors.New("remoteprobe: insufficient VM RAM for requested index and mode")
	// ErrUnmeasuredRange indicates an unmeasured CPU scale requiring --allow-unmeasured.
	ErrUnmeasuredRange = errors.New("remoteprobe: index exceeds measured CPU range (100B); pass --allow-unmeasured to proceed")
	// ErrUnsafeSpillFS indicates a forbidden filesystem or mount (FAT32, FUSE, Google Drive).
	ErrUnsafeSpillFS = errors.New("remoteprobe: forbidden spill filesystem or Google Drive mount")
	// ErrMissingToolchain indicates a required native build tool or CPU ISA flag is missing on the VM.
	ErrMissingToolchain = errors.New("remoteprobe: missing required VM toolchain or x86-64-v3 CPU feature")
	// ErrCUDAAarch64Unsupported indicates a CUDA native build was requested on an ARM64/aarch64 VM
	// (GPU/engines/cuda/Makefile hardcodes -march=x86-64-v3).
	ErrCUDAAarch64Unsupported = errors.New("remoteprobe: CUDA native build is unsupported on aarch64; use CPU engine or --fallback-cpu")
	// ErrPlanRejected indicates the remote fibtitan plan --json report returned ok=false.
	ErrPlanRejected = errors.New("remoteprobe: live fibtitan plan rejected execution")
	// ErrMissingDevShm indicates /dev/shm is unavailable for ephemeral Ed25519 key storage.
	ErrMissingDevShm = errors.New("remoteprobe: /dev/shm tmpfs is unavailable on VM")
)

// Profile describes a modeled Google Colab hardware tier for 0-CU offline planning.
type Profile struct {
	Name          string
	GPUTier       string
	HasGPU        bool
	VRAMTotal     uint64
	RAMAvailBytes uint64
	TmpFreeBytes  uint64
	ComputeCap    string
}

var builtinProfiles = map[string]Profile{
	"T4": {
		Name:          "T4",
		GPUTier:       "T4",
		HasGPU:        true,
		VRAMTotal:     16 * giBBytes,
		RAMAvailBytes: 12*giBBytes + 716*miBBytes,
		TmpFreeBytes:  166 * giBBytes,
		ComputeCap:    "7.5",
	},
	"L4": {
		Name:          "L4",
		GPUTier:       "L4",
		HasGPU:        true,
		VRAMTotal:     24 * giBBytes,
		RAMAvailBytes: 52 * giBBytes,
		TmpFreeBytes:  201 * giBBytes,
		ComputeCap:    "8.9",
	},
	"A100-40": {
		Name:          "A100-40",
		GPUTier:       "A100",
		HasGPU:        true,
		VRAMTotal:     40 * giBBytes,
		RAMAvailBytes: 83*giBBytes + 512*miBBytes,
		TmpFreeBytes:  166 * giBBytes,
		ComputeCap:    "8.0",
	},
	"A100-80": {
		Name:          "A100-80",
		GPUTier:       "A100",
		HasGPU:        true,
		VRAMTotal:     80 * giBBytes,
		RAMAvailBytes: 167 * giBBytes,
		TmpFreeBytes:  226 * giBBytes,
		ComputeCap:    "8.0",
	},
	"H100-80": {
		Name:          "H100-80",
		GPUTier:       "H100",
		HasGPU:        true,
		VRAMTotal:     80 * giBBytes,
		RAMAvailBytes: 167 * giBBytes,
		TmpFreeBytes:  226 * giBBytes,
		ComputeCap:    "9.0",
	},
	"G4-96": {
		Name:          "G4-96",
		GPUTier:       "G4",
		HasGPU:        true,
		VRAMTotal:     96 * giBBytes,
		RAMAvailBytes: 167 * giBBytes,
		TmpFreeBytes:  226 * giBBytes,
		ComputeCap:    "12.0",
	},
	"CPU": {
		Name:          "CPU",
		GPUTier:       "none",
		HasGPU:        false,
		VRAMTotal:     0,
		RAMAvailBytes: 12*giBBytes + 716*miBBytes,
		TmpFreeBytes:  107 * giBBytes,
		ComputeCap:    "",
	},
}

// LookupProfile resolves a canonical Colab offline planning profile.
// Shorthand tier names (A100, H100, G4, none) map to their standard profiles.
func LookupProfile(name string) (Profile, error) {
	key := strings.ToUpper(strings.TrimSpace(name))
	switch key {
	case "A100":
		key = "A100-80"
	case "H100":
		key = "H100-80"
	case "G4":
		key = "G4-96"
	case "NONE":
		key = "CPU"
	}
	if p, ok := builtinProfiles[key]; ok {
		return p, nil
	}
	return Profile{}, fmt.Errorf("%w %q (allowed: T4, L4, A100-40, A100-80, H100-80, G4-96, CPU)", ErrUnknownProfile, name)
}

// ExactBitlen computes the exact bit length of F(n) for all n in [0, MaxSupportedIndex]
// using 128-bit fixed-point arithmetic (zero float64).
func ExactBitlen(n uint64) uint64 {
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

// LimbsCount returns the number of 64-bit limbs required for bitlen bits.
func LimbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
}

// NormalizeSequence normalizes a sequence selector ("", "fib", "lucas", "pair")
// and rejects unknown values with ErrInvalidSequence.
func NormalizeSequence(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", SequenceFib:
		return SequenceFib, nil
	case SequenceLucas:
		return SequenceLucas, nil
	case SequencePair:
		return SequencePair, nil
	default:
		return "", fmt.Errorf("%w: got %q", ErrInvalidSequence, raw)
	}
}

// ExactBitlenLucas computes the exact bit length of L(n) for all n in [0, MaxSupportedIndex]
// using Q128 fixed-point arithmetic (zero float64): ExactBitlenLucas(0) = 2 and
// ExactBitlenLucas(n >= 1) = floor(n * log2(phi)) + 1.
func ExactBitlenLucas(n uint64) uint64 {
	if n == 0 {
		return 2
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, _ := bits.Mul64(n, log2PhiLo)
	_, c1 := bits.Add64(p1, q1, 0)
	return p2 + c1 + 1
}

// EstimateFIBCBytes computes the exact FIBC v1 frame byte size (24 + 8*limbs).
func EstimateFIBCBytes(n uint64) uint64 {
	limbs := LimbsCount(ExactBitlen(n))
	return satAdd64(24, satMul64(limbs, 8))
}

// EstimateLUCCBytes computes the exact LUCC v1 frame byte size (24 + 8*lucas_limbs).
func EstimateLUCCBytes(n uint64) uint64 {
	limbs := LimbsCount(ExactBitlenLucas(n))
	return satAdd64(24, satMul64(limbs, 8))
}

// EstimateSequenceBytes computes the exact binary stream byte size for the requested
// sequence ("fib" -> FIBC v1, "lucas" -> LUCC v1, "pair" -> FIBC v1 + LUCC v1).
func EstimateSequenceBytes(n uint64, sequence string) uint64 {
	switch strings.ToLower(strings.TrimSpace(sequence)) {
	case SequenceLucas:
		return EstimateLUCCBytes(n)
	case SequencePair:
		return satAdd64(EstimateFIBCBytes(n), EstimateLUCCBytes(n))
	default:
		return EstimateFIBCBytes(n)
	}
}

// CalibrateGPULeafLimbs mirrors GPU/internal/sysinfo.CalibrateGPULeafLimbs (D-02).
func CalibrateGPULeafLimbs(vramTotalBytes uint64) uint64 {
	switch {
	case vramTotalBytes <= 20*giBBytes:
		return DefaultGPULeafLimbs // 1.50 GiB (3 * 2^26, T4 / 16 GiB)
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

// EstimateCPUMemoryBytes mirrors CPU/internal/fib.EstimateMemory
// (2-regime sequential NTT model anchored at 1536 MiB; above the knee it
// bounds Compact mode <= 40 GiB at F(100B)) so Colab pre-flight checks detect
// T4 RAM shortfalls (e.g. F(10B) ~15.8 GiB vs 12.7 GiB).
func EstimateCPUMemoryBytes(n uint64) uint64 {
	bitlen := ExactBitlen(n)
	wordsPerFib := bitlen/64 + 1
	bytesPerFib := satMul64(wordsPerFib, 8)

	var stateBytes, fftBytes, overheadLin uint64
	if bytesPerFib < cpuNTTBudgetKneeBytes {
		stateBytes = satMul64(bytesPerFib, cpuStateMultiplier)
		fftBytes = satMul64(bytesPerFib, cpuFFTBufferMultiplier)
		overheadLin = satMul64(bytesPerFib, cpuOverheadLinearMult)
	} else {
		stateBytes = max(satMul64(cpuNTTBudgetKneeBytes, cpuStateMultiplier), satMul64(bytesPerFib, cpuNTTStateMultiplier))
		fftBytes = max(satMul64(cpuNTTBudgetKneeBytes, cpuFFTBufferMultiplier), satMul64(bytesPerFib, cpuNTTFFTMultiplier))
		overheadLin = satMul64(cpuNTTBudgetKneeBytes, cpuOverheadLinearMult)
	}
	cacheBytes := min(satMul64(bytesPerFib, cpuCacheMultiplier), cpuCacheMaxBytes)
	poolWarmBytes := min(satMul64(bytesPerFib, cpuOverheadPoolWarmMult), cpuOverheadPoolWarmMax)
	overheadBytes := satAdd64(overheadLin, poolWarmBytes)
	if n > R0MaxIndex {
		overheadBytes = satAdd64(overheadBytes, cpuBaselineBytes)
	}
	return satAdd64(satAdd64(satAdd64(stateBytes, fftBytes), cacheBytes), overheadBytes)
}

// OfflinePlanRequest configures 0-CU pre-flight feasibility planning.
// Provider defaults to "colab"; setting Provider to "ssh" lifts the standard
// Colab 2T /tmp cap while preserving RAM and disk safety margins.
type OfflinePlanRequest struct {
	N                uint64
	Sequence         string
	ProfileName      string
	Mode             string
	Provider         string
	WorkFreeBytes    uint64
	RAMAvailBytes    uint64
	RemoteFIBCVerify bool
	AllowUnmeasured  bool
	CustomRuntime    bool
	HighMem          bool
}

// OfflinePlan holds the deterministic pre-flight dimensioning and feasibility verdict.
type OfflinePlan struct {
	N               uint64
	Sequence        string
	Bitlen          uint64
	Limbs           uint64
	LucasBitlen     uint64
	LucasLimbs      uint64
	ResultBytes     uint64
	Mode            string
	Profile         Profile
	Regime          string
	Strategy        string
	RAMMode         string
	LeafLimbs       uint64
	LeafNTTLen      uint64
	PeakRAMBytes    uint64
	CPUPeakRAMBytes uint64
	PeakDiskBytes   uint64
	EstimatedRunSec uint64
	EstimatedBuildS uint64
	Warnings        []string
	Feasible        bool
	Reason          string
}

// PlanOffline evaluates exact Fibonacci/Lucas sizing, R0..R3 regime, RAM/disk budgets,
// and Colab runtime feasibility at 0 CU.
func PlanOffline(req OfflinePlanRequest) (*OfflinePlan, error) {
	if req.N > MaxSupportedIndex {
		return nil, fmt.Errorf("%w: %d > %d", ErrInvalidIndex, req.N, MaxSupportedIndex)
	}
	seq, seqErr := NormalizeSequence(req.Sequence)
	if seqErr != nil {
		return nil, seqErr
	}
	mode := normalizeMode(req.Mode)
	if mode == "" {
		return nil, fmt.Errorf("%w %q (allowed: gpu, cpu, cross-verify)", ErrInvalidMode, req.Mode)
	}
	profile, err := LookupProfile(req.ProfileName)
	if err != nil {
		return nil, err
	}
	if req.HighMem && (profile.Name == "CPU" || profile.Name == "T4") {
		profile.RAMAvailBytes = 51 * giBBytes
	}
	if req.RAMAvailBytes > 0 {
		profile.RAMAvailBytes = req.RAMAvailBytes
	}
	if req.WorkFreeBytes > 0 {
		profile.TmpFreeBytes = req.WorkFreeBytes
	} else if isSSHProvider(req.Provider) {
		// External SSH VMs use a dedicated NVMe volume (--remote-work-dir, Profile B >= 1 TiB)
		// rather than Colab's ephemeral 166-226 GiB /tmp.
		profile.TmpFreeBytes = max(profile.TmpFreeBytes, 1024*giBBytes)
	}

	bitlen := ExactBitlen(req.N)
	limbs := LimbsCount(bitlen)
	resBytes := EstimateSequenceBytes(req.N, seq)
	cpuPeakRAM := EstimateCPUMemoryBytes(req.N)

	plan := &OfflinePlan{
		N:               req.N,
		Bitlen:          bitlen,
		Limbs:           limbs,
		ResultBytes:     resBytes,
		Mode:            mode,
		Profile:         profile,
		CPUPeakRAMBytes: cpuPeakRAM,
	}
	if seq != SequenceFib {
		plan.Sequence = seq
		plan.LucasBitlen = ExactBitlenLucas(req.N)
		plan.LucasLimbs = LimbsCount(plan.LucasBitlen)
	}

	populateGPUDimensioning(plan)
	plan.Warnings = buildPlanWarnings(plan)
	if vErr := evaluateOfflineFeasibility(plan, req); vErr != nil {
		plan.Feasible = false
		plan.Reason = vErr.Error()
		return plan, vErr
	}
	plan.Feasible = true
	return plan, nil
}

func normalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "gpu":
		return "gpu"
	case "cpu":
		return "cpu"
	case "cross-verify":
		return "cross-verify"
	default:
		return ""
	}
}

func populateGPUDimensioning(plan *OfflinePlan) {
	r0Limit := R0MaxIndex
	if plan.Sequence != "" && plan.Sequence != SequenceFib {
		r0Limit = R0MaxIndex - 1 // L(92) < 2^64; L(93) requires 65 bits.
	}
	if plan.N <= r0Limit {
		plan.Regime = "R0"
		plan.Strategy = "uint64-registers"
		plan.RAMMode = "100%_RAM"
		plan.PeakRAMBytes = 4096
		plan.PeakDiskBytes = 0
		plan.EstimatedRunSec = 1
		plan.EstimatedBuildS = 0
		return
	}
	if plan.N <= R1AutoMaxIndex {
		plan.Regime = "R1"
		plan.Strategy = "inproc-big-int"
		plan.RAMMode = "100%_RAM"
		plan.PeakRAMBytes = max(64*kiBBytes, satMul64(plan.ResultBytes, 6))
		plan.PeakDiskBytes = 0
		plan.EstimatedRunSec = 2
		plan.EstimatedBuildS = 0
		return
	}

	leafLimbs := resolveProfileLeafLimbs(plan.Profile)
	nttLen, _ := Next15SmoothLen(satMul64(leafLimbs, 2))
	plan.LeafLimbs = leafLimbs
	plan.LeafNTTLen = nttLen
	plan.EstimatedBuildS = defaultBuildOverheadSec
	if plan.Profile.HasGPU {
		plan.EstimatedBuildS = defaultCUDABuildOverheadS
	}

	activeLimbs := plan.Limbs
	if plan.Sequence == SequenceLucas {
		activeLimbs = plan.LucasLimbs
	}
	parentLimbs := activeLimbs/2 + 2
	if parentLimbs <= leafLimbs {
		plan.Regime = "R2"
		plan.Strategy = "direct-15smooth"
		plan.RAMMode = "100%_RAM"
		mult := uint64(10)
		if plan.Profile.HasGPU {
			mult = 4
		}
		plan.PeakRAMBytes = max(64*kiBBytes, satMul64(satMul64(parentLimbs, 8), mult))
		if plan.Sequence == SequencePair {
			plan.PeakRAMBytes = satAdd64(plan.PeakRAMBytes, satMul64(plan.Limbs, 8))
		}
		plan.PeakDiskBytes = 0
		plan.EstimatedRunSec = estimateRunSeconds(plan.N, plan.Mode, plan.Profile.HasGPU, false)
		return
	}

	populateR3Dimensioning(plan, parentLimbs, leafLimbs)
}

func populateR3Dimensioning(plan *OfflinePlan, parentLimbs, leafLimbs uint64) {
	plan.Regime = "R3"
	productBytes := satMul64(parentLimbs, 16)
	baseMult := uint64(10)
	if plan.Profile.HasGPU {
		baseMult = 4
	}
	baseRAM := satMul64(satMul64(leafLimbs, 8), baseMult)
	ramBudget := computeRAMBudget(plan.Profile.RAMAvailBytes)

	ram100 := satAdd64(baseRAM, satMul64(productBytes, 2))
	if ram100 <= ramBudget {
		plan.Strategy = "ooc-toom-ram"
		plan.RAMMode = "100%_RAM"
		plan.PeakRAMBytes = ram100
		plan.PeakDiskBytes = 0
		plan.EstimatedRunSec = estimateRunSeconds(plan.N, plan.Mode, plan.Profile.HasGPU, false)
		return
	}

	usableDisk := computeUsableDisk(plan.Profile.TmpFreeBytes)
	var pairDiskExtra uint64
	if plan.Sequence == SequencePair {
		// Pair R3 holds the Fibonacci FIBC slab alongside the Lucas pass (GPU/internal/sysinfo/plan.go).
		pairDiskExtra = EstimateFIBCBytes(plan.N)
	}
	diskNominal := satAdd64(satMul64(productBytes, 2), pairDiskExtra)
	ramNominal := satAdd64(baseRAM, productBytes/2)
	diskSB2 := satAdd64(scaleSB2RatioCeil(productBytes), pairDiskExtra)

	if diskNominal <= usableDisk && ramNominal <= ramBudget {
		plan.Strategy = "ooc-toom-incremental"
		plan.RAMMode = "FULL_RAM(L>=1)"
		plan.PeakRAMBytes = ramNominal
		plan.PeakDiskBytes = diskNominal
	} else {
		plan.Strategy = "ooc-sb2-compact"
		plan.RAMMode = "SB2+FULL_RAM(L>=2)"
		plan.PeakRAMBytes = satAdd64(baseRAM, productBytes/4)
		plan.PeakDiskBytes = diskSB2
	}
	plan.EstimatedRunSec = estimateRunSeconds(plan.N, plan.Mode, plan.Profile.HasGPU, true)
}

func resolveProfileLeafLimbs(p Profile) uint64 {
	if p.HasGPU {
		return CalibrateGPULeafLimbs(p.VRAMTotal)
	}
	est := (p.RAMAvailBytes / 128) * 45 / 100
	if est < 4096 {
		return 4096
	}
	if est > Max15SmoothNTTLen/2 {
		return Max15SmoothNTTLen / 2
	}
	return est
}

func estimateRunSeconds(n uint64, mode string, hasGPU, oocSpill bool) uint64 {
	billions := max(uint64(1), n/1_000_000_000)
	var gpuSec uint64
	if hasGPU {
		gpuSec = max(uint64(10), billions/3)
	} else {
		gpuSec = max(uint64(20), billions*2)
	}
	if oocSpill {
		gpuSec = satMul64(gpuSec, 2)
	}
	var total uint64
	switch mode {
	case "cpu":
		total = max(uint64(20), satMul64(billions, 12))
	case "cross-verify":
		cpuSec := max(uint64(20), satMul64(billions, 12))
		total = satAdd64(gpuSec, cpuSec)
	default:
		total = gpuSec
	}
	return min(total, maxColabSyncRunSeconds)
}

func buildPlanWarnings(plan *OfflinePlan) []string {
	var warnings []string
	if plan.Mode == "gpu" && plan.N <= CPUUnmeasuredThreshold {
		warnings = append(warnings, "N <= 100B: Colab cold boot and native build overhead (25-60s) dominates compute compared to a local GPU")
	}
	if plan.Profile.HasGPU && NeedsComputeCapSelfTest(plan.Profile.ComputeCap) {
		warnings = append(warnings, "GPU compute capability < 8.0 (e.g. T4 sm_75): mandatory post-build 1M parity self-test applies")
	}
	return warnings
}

func evaluateOfflineFeasibility(plan *OfflinePlan, req OfflinePlanRequest) error {
	if req.N >= ColabStandardMaxIndex && !req.CustomRuntime && !isSSHProvider(req.Provider) {
		return fmt.Errorf("%w: N=%d", ErrExceedsColabLimit, req.N)
	}
	if err := checkOfflineRAM(plan, req); err != nil {
		return err
	}
	return checkOfflineDisk(plan, req)
}

func isSSHProvider(provider string) bool {
	return strings.EqualFold(strings.TrimSpace(provider), "ssh")
}

func checkOfflineRAM(plan *OfflinePlan, req OfflinePlanRequest) error {
	usesCPU := plan.Mode == "cpu" || plan.Mode == "cross-verify"
	if usesCPU && req.N > CPUUnmeasuredThreshold && !req.AllowUnmeasured {
		return fmt.Errorf("%w: N=%d", ErrUnmeasuredRange, req.N)
	}
	ramBudget := computeRAMBudget(plan.Profile.RAMAvailBytes)
	if usesCPU && plan.CPUPeakRAMBytes > ramBudget {
		return fmt.Errorf("%w: CPU engine requires %d bytes RAM, profile %s usable RAM budget is %d bytes (avail %d minus 6 GiB OS reserve)",
			ErrInsufficientRAM, plan.CPUPeakRAMBytes, plan.Profile.Name, ramBudget, plan.Profile.RAMAvailBytes)
	}
	usesGPU := plan.Mode == "gpu" || plan.Mode == "cross-verify"
	if usesGPU && plan.PeakRAMBytes > ramBudget {
		return fmt.Errorf("%w: GPU plan requires %d bytes RAM, profile %s usable RAM budget is %d bytes (avail %d minus 6 GiB OS reserve)",
			ErrInsufficientRAM, plan.PeakRAMBytes, plan.Profile.Name, ramBudget, plan.Profile.RAMAvailBytes)
	}
	return nil
}

func checkOfflineDisk(plan *OfflinePlan, req OfflinePlanRequest) error {
	requiredDisk := plan.PeakDiskBytes
	if plan.Mode == "cross-verify" && req.RemoteFIBCVerify {
		requiredDisk = satAdd64(requiredDisk, plan.ResultBytes)
	}
	if requiredDisk == 0 {
		return nil
	}
	needTotal := satAdd64(requiredDisk, DiskSafetyMarginBytes)
	if needTotal > plan.Profile.TmpFreeBytes {
		return fmt.Errorf("%w: need %d bytes (including 35 GiB margin), profile %s /tmp has %d bytes",
			ErrInsufficientDisk, needTotal, plan.Profile.Name, plan.Profile.TmpFreeBytes)
	}
	return nil
}

// DoctorReport matches the JSON schema emitted by `fibtitan doctor --json`.
type DoctorReport struct {
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	GoVersion         string `json:"go_version"`
	CPUCores          int    `json:"cpu_cores"`
	RAMTotalBytes     uint64 `json:"ram_total_bytes"`
	RAMAvailBytes     uint64 `json:"ram_avail_bytes"`
	SpillDir          string `json:"spill_dir"`
	SpillFS           string `json:"spill_fs"`
	SpillFSSafe       bool   `json:"spill_fs_safe"`
	IOBackendMode     string `json:"io_backend_mode,omitempty"`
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
	LocalCUCost       uint64 `json:"local_cu_cost"`
	OK                bool   `json:"ok"`
	ErrorCode         string `json:"error_code,omitempty"`
}

// EnginePlanReport matches the JSON schema emitted by `fibtitan plan --json`.
type EnginePlanReport struct {
	N               uint64  `json:"n"`
	Sequence        string  `json:"sequence,omitempty"`
	Regime          string  `json:"regime"`
	Engine          string  `json:"engine"`
	Strategy        string  `json:"strategy"`
	Bitlen          uint64  `json:"bitlen"`
	Limbs           uint64  `json:"limbs"`
	ResultBytes     uint64  `json:"result_bytes"`
	LeafLimbs       uint64  `json:"leaf_limbs"`
	LeafNTTLen      uint64  `json:"leaf_ntt_len"`
	ToomChain       []int   `json:"toom_chain,omitempty"`
	CompactRoot     int     `json:"compact_root"`
	RAMMode         string  `json:"ram_mode,omitempty"`
	PeakRAMBytes    uint64  `json:"peak_ram_bytes"`
	PeakDiskBytes   uint64  `json:"peak_disk_bytes"`
	EstimatedTBWGiB float64 `json:"estimated_tbw_gib,omitempty"`
	RAMAvailBytes   uint64  `json:"ram_avail_bytes"`
	DiskFreeBytes   uint64  `json:"disk_free_bytes"`
	DiskUsableBytes uint64  `json:"disk_usable_bytes"`
	DiskProfile     string  `json:"disk_profile,omitempty"`
	ProbeInvoked    bool    `json:"probe_invoked"`
	LocalCUCost     uint64  `json:"local_cu_cost"`
	OK              bool    `json:"ok"`
	ErrorCode       string  `json:"error_code,omitempty"`
	Reason          string  `json:"reason,omitempty"`
}

// ExtraVMProbe captures the supplemental VM facts not covered by fibtitan doctor
// (EF-COL-03, M8): toolchain binaries, x86-64-v3 CPU flags, /dev/shm, stat -f /tmp,
// io_uring, io_backend_mode, FALLOC_FL_PUNCH_HOLE support, and GPU compute capability.
type ExtraVMProbe struct {
	Arch            string `json:"arch,omitempty"`
	NVCCVersion     string `json:"nvcc_version"`
	NVCCPath        string `json:"nvcc_path,omitempty"`
	GXXVersion      string `json:"gxx_version"`
	MakePresent     bool   `json:"make_present"`
	ObjdumpPresent  bool   `json:"objdump_present"`
	LDDPresent      bool   `json:"ldd_present"`
	ReadelfPresent  bool   `json:"readelf_present,omitempty"`
	NprocCount      int    `json:"nproc_count"`
	BashPresent     bool   `json:"bash_present"`
	AVX2            bool   `json:"avx2"`
	BMI2            bool   `json:"bmi2"`
	DevShmBytes     uint64 `json:"dev_shm_bytes"`
	TmpFSType       string `json:"tmp_fs_type"`
	TmpFreeBytes    uint64 `json:"tmp_free_bytes"`
	WorkDir         string `json:"work_dir,omitempty"`
	WorkFSType      string `json:"work_fs_type,omitempty"`
	WorkFreeBytes   uint64 `json:"work_free_bytes,omitempty"`
	IOUringOK       bool   `json:"io_uring_ok"`
	IOBackendMode   string `json:"io_backend_mode,omitempty"`
	PunchHoleOK     bool   `json:"punch_hole_ok"`
	GPUName         string `json:"gpu_name,omitempty"`
	GPUComputeCap   string `json:"gpu_compute_cap,omitempty"`
	GPUVRAMTotalMiB uint64 `json:"gpu_vram_total_mib,omitempty"`
	GPUVRAMFreeMiB  uint64 `json:"gpu_vram_free_mib,omitempty"`
	RAMTotalBytes   uint64 `json:"ram_total_bytes,omitempty"`
	RAMAvailBytes   uint64 `json:"ram_avail_bytes,omitempty"`
}

// VMInfo combines live fibtitan doctor/plan outputs with the supplemental VM probe.
type VMInfo struct {
	Doctor *DoctorReport
	Plan   *EnginePlanReport
	Extra  *ExtraVMProbe
}

// ParseDoctorJSON parses a bounded JSON report emitted by `fibtitan doctor --json`.
func ParseDoctorJSON(data []byte) (*DoctorReport, error) {
	if len(data) == 0 || len(data) > DefaultMaxCertBytes {
		return nil, fmt.Errorf("remoteprobe: doctor JSON length %d out of bounds", len(data))
	}
	var doc DoctorReport
	if err := json.Unmarshal(bytes.TrimSpace(data), &doc); err != nil {
		return nil, fmt.Errorf("remoteprobe: parse doctor JSON: %w", err)
	}
	return &doc, nil
}

// ParsePlanJSON parses a bounded JSON report emitted by `fibtitan plan --json`.
func ParsePlanJSON(data []byte) (*EnginePlanReport, error) {
	if len(data) == 0 || len(data) > DefaultMaxCertBytes {
		return nil, fmt.Errorf("remoteprobe: plan JSON length %d out of bounds", len(data))
	}
	var plan EnginePlanReport
	if err := json.Unmarshal(bytes.TrimSpace(data), &plan); err != nil {
		return nil, fmt.Errorf("remoteprobe: parse plan JSON: %w", err)
	}
	return &plan, nil
}

// ParseExtraProbeJSON parses the JSON payload produced by embedded remote_agent.py probe.
func ParseExtraProbeJSON(data []byte) (*ExtraVMProbe, error) {
	if len(data) == 0 || len(data) > DefaultMaxCertBytes {
		return nil, fmt.Errorf("remoteprobe: extra probe JSON length %d out of bounds", len(data))
	}
	var extra ExtraVMProbe
	if err := json.Unmarshal(bytes.TrimSpace(data), &extra); err != nil {
		return nil, fmt.Errorf("remoteprobe: parse extra probe JSON: %w", err)
	}
	return &extra, nil
}

// IsUnsafeSpillFS enforces SEC-COL-04 across both stat -f -c %T (/tmp) and
// /proc/mounts spill_fs (rejecting vfat, msdos, fat32, fuse, fuseblk, drivefs,
// and Google Drive mount paths on exact path-segment boundaries).
func IsUnsafeSpillFS(tmpFSType, spillFS, spillPath string) (unsafe bool, reason string) {
	for _, rawFS := range []string{tmpFSType, spillFS} {
		fs := strings.ToLower(strings.TrimSpace(rawFS))
		if fs == "" {
			continue
		}
		switch fs {
		case "vfat", "msdos", "fat32", "fuse", "fuseblk", "fuse.drivefs":
			return true, fmt.Sprintf("filesystem %q is forbidden for Colab spill", rawFS)
		}
		if strings.Contains(fs, "drivefs") || strings.HasPrefix(fs, "fuse.") {
			return true, fmt.Sprintf("filesystem %q is forbidden for Colab spill", rawFS)
		}
	}
	trimmedPath := strings.TrimSpace(spillPath)
	if trimmedPath != "" {
		normPath := path.Clean(strings.ToLower(strings.ReplaceAll(trimmedPath, "\\", "/")))
		if hasPathSegmentPrefix(normPath, "/content/drive") || hasPathSegmentPrefix(normPath, "/mnt/g") {
			return true, fmt.Sprintf("Google Drive mount path %q is forbidden", spillPath)
		}
	}
	return false, ""
}

func hasPathSegmentPrefix(normPath, prefix string) bool {
	return normPath == prefix || strings.HasPrefix(normPath, prefix+"/")
}

// NeedsComputeCapSelfTest reports whether a GPU compute capability string is
// below 8.0 (e.g. T4 sm_75, outside GPU/engines/cuda/Makefile static sm_80..sm_120).
func NeedsComputeCapSelfTest(computeCap string) bool {
	trimmed := strings.TrimSpace(computeCap)
	if trimmed == "" {
		return false
	}
	majorStr, _, _ := strings.Cut(trimmed, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return true
	}
	return major < 8
}

// FormatCPUMemoryLimit formats available VM RAM into the strict integer+suffix
// format accepted by fibcalc -memory-limit (<int>[K|M|G|T], never kB or GiB).
func FormatCPUMemoryLimit(ramAvailBytes uint64) string {
	if ramAvailBytes == 0 {
		return ""
	}
	if ramAvailBytes >= miBBytes {
		return fmt.Sprintf("%dM", ramAvailBytes/miBBytes)
	}
	if ramAvailBytes >= kiBBytes {
		return fmt.Sprintf("%dK", ramAvailBytes/kiBBytes)
	}
	return strconv.FormatUint(ramAvailBytes, 10)
}

// ValidateToolchain validates the remote native build toolchain according to
// GPU/engines/{cpu,cuda}/Makefile contracts:
//   - g++, make, nproc > 0, bash, and readelf are mandatory on every architecture.
//   - CUDA native builds on aarch64/arm64 fail closed with ErrCUDAAarch64Unsupported.
//   - x86_64 builds require avx2, bmi2 (-march=x86-64-v3), and objdump (zmm gate).
//   - CUDA builds on x86_64 also require nvcc.
func ValidateToolchain(extra *ExtraVMProbe, needCUDA bool) error {
	if extra == nil {
		return fmt.Errorf("%w: missing live VM probe data", ErrMissingToolchain)
	}
	if needCUDA && IsARM64Arch(extra.Arch) {
		return fmt.Errorf("%w: remote arch %q", ErrCUDAAarch64Unsupported, extra.Arch)
	}
	if err := validateCommonBuildTools(extra); err != nil {
		return err
	}
	if err := validateArchBuildToolchain(extra); err != nil {
		return err
	}
	if needCUDA && strings.TrimSpace(extra.NVCCVersion) == "" {
		return fmt.Errorf("%w: nvcc not found for CUDA build", ErrMissingToolchain)
	}
	return nil
}

// IsToolchainReady reports whether the remote VM satisfies all native build
// toolchain requirements for the requested engine target.
func IsToolchainReady(extra *ExtraVMProbe, needCUDA bool) bool {
	return ValidateToolchain(extra, needCUDA) == nil
}

// ValidateVMForMode checks live VM probe facts before compiling or launching heavy work
// for the default Fibonacci sequence.
func ValidateVMForMode(vm *VMInfo, n uint64, mode string, needNativeBuild, needCUDA, remoteFIBCVerify bool) error {
	return ValidateVMForModeSeq(vm, n, SequenceFib, mode, needNativeBuild, needCUDA, remoteFIBCVerify)
}

// ValidateVMForModeSeq checks live VM probe facts (filesystem safety, /dev/shm,
// native toolchain, fibtitan plan OK status, RAM budgets, and sequence-aware disk
// safety margins) before compiling or launching heavy work.
func ValidateVMForModeSeq(vm *VMInfo, n uint64, sequence, mode string, needNativeBuild, needCUDA, remoteFIBCVerify bool) error {
	seq, err := NormalizeSequence(sequence)
	if err != nil {
		return err
	}
	if vm == nil || vm.Extra == nil {
		return fmt.Errorf("%w: missing live VM probe data", ErrMissingToolchain)
	}
	if err := validateLiveFilesystem(vm); err != nil {
		return err
	}
	if needNativeBuild {
		if err := ValidateToolchain(vm.Extra, needCUDA); err != nil {
			return err
		}
	}
	return validateLiveResourcesSeq(vm, n, seq, mode, remoteFIBCVerify)
}

// IsARM64Arch reports whether an architecture identifier represents ARM64/aarch64.
func IsARM64Arch(arch string) bool {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "aarch64", "arm64":
		return true
	default:
		return false
	}
}

// ResolveIOBackendMode returns the normalized io_backend_mode reported by
// `fibtitan doctor --json` ("io_uring_direct", "pread_pool_direct",
// "buffered_fadvise"), falling back to ExtraVMProbe.IOBackendMode when Doctor
// is absent or omits the field.
func ResolveIOBackendMode(vm *VMInfo) string {
	if vm == nil {
		return ""
	}
	if vm.Doctor != nil {
		if mode := strings.ToLower(strings.TrimSpace(vm.Doctor.IOBackendMode)); mode != "" {
			return mode
		}
	}
	if vm.Extra != nil {
		return strings.ToLower(strings.TrimSpace(vm.Extra.IOBackendMode))
	}
	return ""
}

// IOBackendWarning returns an explicit operator warning when only buffered I/O
// (buffered_fadvise) is available on the remote spill filesystem, and returns ""
// when O_DIRECT is active (io_uring_direct or pread_pool_direct) or unreported.
func IOBackendWarning(vm *VMInfo) string {
	if ResolveIOBackendMode(vm) == "buffered_fadvise" {
		return "O_DIRECT unavailable on remote spill filesystem (io_backend_mode=buffered_fadvise); falling back to buffered I/O with POSIX_FADV_DONTNEED may increase page-cache pressure on giant OOC runs"
	}
	return ""
}

func validateLiveFilesystem(vm *VMInfo) error {
	spillFS := ""
	spillDir := "/tmp"
	if vm.Doctor != nil {
		spillFS = vm.Doctor.SpillFS
		if vm.Doctor.SpillDir != "" {
			spillDir = vm.Doctor.SpillDir
		}
	}
	if bad, reason := IsUnsafeSpillFS(vm.Extra.TmpFSType, spillFS, spillDir); bad {
		return fmt.Errorf("%w: %s", ErrUnsafeSpillFS, reason)
	}
	if vm.Extra.WorkFSType != "" || vm.Extra.WorkDir != "" {
		if bad, reason := IsUnsafeSpillFS(vm.Extra.WorkFSType, spillFS, vm.Extra.WorkDir); bad {
			return fmt.Errorf("%w: %s", ErrUnsafeSpillFS, reason)
		}
	}
	if vm.Extra.DevShmBytes == 0 {
		return ErrMissingDevShm
	}
	return nil
}

func validateLiveResourcesSeq(vm *VMInfo, n uint64, sequence, mode string, remoteFIBCVerify bool) error {
	if vm.Plan != nil && !vm.Plan.OK {
		return classifyLivePlanFailure(vm.Plan)
	}

	ramAvail := resolveLiveRAMAvail(vm)
	if err := checkLiveRAM(vm, n, mode, ramAvail); err != nil {
		return err
	}

	var peakDisk uint64
	if vm.Plan != nil {
		peakDisk = vm.Plan.PeakDiskBytes
	}
	if mode == "cross-verify" && remoteFIBCVerify {
		peakDisk = satAdd64(peakDisk, EstimateSequenceBytes(n, sequence))
	}
	if peakDisk > 0 {
		tmpFree := resolveLiveTmpFree(vm)
		needDisk := satAdd64(peakDisk, DiskSafetyMarginBytes)
		if tmpFree == 0 || needDisk > tmpFree {
			return fmt.Errorf("%w: need %d bytes on /tmp (including 35 GiB margin), free=%d bytes",
				ErrInsufficientDisk, needDisk, tmpFree)
		}
	}
	return nil
}

func checkLiveRAM(vm *VMInfo, n uint64, mode string, ramAvail uint64) error {
	if ramAvail == 0 {
		return nil
	}
	if mode == "cpu" || mode == "cross-verify" {
		cpuNeed := EstimateCPUMemoryBytes(n)
		if cpuNeed > ramAvail {
			return fmt.Errorf("%w: fibcalc needs %d bytes, VM MemAvailable is %d bytes",
				ErrInsufficientRAM, cpuNeed, ramAvail)
		}
	}
	if (mode == "gpu" || mode == "cross-verify") && vm.Plan != nil && vm.Plan.PeakRAMBytes > 0 {
		gpuRAMLimit := ramAvail
		if vm.Plan.Regime == "R3" {
			gpuRAMLimit = computeRAMBudget(ramAvail)
		}
		if vm.Plan.PeakRAMBytes > gpuRAMLimit {
			return fmt.Errorf("%w: fibtitan plan requires %d bytes RAM, VM usable RAM limit is %d bytes (avail=%d)",
				ErrInsufficientRAM, vm.Plan.PeakRAMBytes, gpuRAMLimit, ramAvail)
		}
	}
	return nil
}

func classifyLivePlanFailure(plan *EnginePlanReport) error {
	detail := strings.TrimSpace(plan.Reason)
	if detail == "" {
		detail = "fibtitan plan reported ok=false"
	}
	code := strings.ToUpper(strings.TrimSpace(plan.ErrorCode))
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(code, "RAM") || strings.Contains(lower, "ram") || strings.Contains(lower, "memory"):
		return fmt.Errorf("%w: live fibtitan plan rejected: %s", ErrInsufficientRAM, detail)
	case strings.Contains(code, "DISK") || strings.Contains(lower, "disk") || strings.Contains(lower, "margin"):
		return fmt.Errorf("%w: live fibtitan plan rejected: %s", ErrInsufficientDisk, detail)
	case strings.Contains(code, "SPILL") || strings.Contains(code, "FS") || strings.Contains(lower, "filesystem") || strings.Contains(lower, "drive"):
		return fmt.Errorf("%w: live fibtitan plan rejected: %s", ErrUnsafeSpillFS, detail)
	default:
		return fmt.Errorf("%w: %s", ErrPlanRejected, detail)
	}
}

func validateCommonBuildTools(extra *ExtraVMProbe) error {
	if strings.TrimSpace(extra.GXXVersion) == "" || !extra.MakePresent || extra.NprocCount <= 0 || !extra.BashPresent || !extra.ReadelfPresent {
		return fmt.Errorf("%w: native build requires g++, make, nproc > 0, bash, and readelf", ErrMissingToolchain)
	}
	return nil
}

func validateArchBuildToolchain(extra *ExtraVMProbe) error {
	if IsARM64Arch(extra.Arch) {
		return nil
	}
	if !extra.AVX2 || !extra.BMI2 {
		return fmt.Errorf("%w: CPU lacks avx2/bmi2 required by -march=x86-64-v3 (avx2=%t bmi2=%t)",
			ErrMissingToolchain, extra.AVX2, extra.BMI2)
	}
	if !extra.ObjdumpPresent {
		return fmt.Errorf("%w: native x86_64 build requires objdump for AVX-512 zmm verification", ErrMissingToolchain)
	}
	return nil
}

func resolveLiveRAMAvail(vm *VMInfo) uint64 {
	if vm.Doctor != nil && vm.Doctor.RAMAvailBytes > 0 {
		return vm.Doctor.RAMAvailBytes
	}
	if vm.Extra != nil && vm.Extra.RAMAvailBytes > 0 {
		return vm.Extra.RAMAvailBytes
	}
	return 0
}

func resolveLiveTmpFree(vm *VMInfo) uint64 {
	if vm.Doctor != nil && vm.Doctor.DiskFreeBytes > 0 {
		return vm.Doctor.DiskFreeBytes
	}
	if vm.Extra != nil && vm.Extra.WorkFreeBytes > 0 {
		return vm.Extra.WorkFreeBytes
	}
	if vm.Extra != nil && vm.Extra.TmpFreeBytes > 0 {
		return vm.Extra.TmpFreeBytes
	}
	return 0
}

func computeRAMBudget(ramAvail uint64) uint64 {
	if ramAvail > RAMOSMarginBytes {
		return ramAvail - RAMOSMarginBytes
	}
	return ramAvail
}

func computeUsableDisk(diskFree uint64) uint64 {
	if diskFree > DiskSafetyMarginBytes {
		return diskFree - DiskSafetyMarginBytes
	}
	return 0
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

func scaleSB2RatioCeil(val uint64) uint64 {
	if val == 0 {
		return 0
	}
	hi, lo := bits.Mul64(val, 7)
	if hi >= 4 {
		return math.MaxUint64
	}
	q, r := bits.Div64(hi, lo, 4)
	if r > 0 {
		return satAdd64(q, 1)
	}
	return q
}
