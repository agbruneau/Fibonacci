package sysinfo

import (
	"fmt"
	"math"
	"math/bits"
	"strings"
)

// ErrInvalidSequence indicates an unsupported sequence mode (must be fib, lucas, or pair).
var ErrInvalidSequence = fmt.Errorf("sysinfo: invalid sequence")

// PlanOptions configures pre-flight execution planning across regimes R0..R3.
type PlanOptions struct {
	TargetN           uint64
	Sequence          string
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
	N                 uint64  `json:"n"`
	Sequence          string  `json:"sequence,omitempty"`
	Regime            string  `json:"regime"`
	Engine            string  `json:"engine"`
	Strategy          string  `json:"strategy"`
	Bitlen            uint64  `json:"bitlen"`
	Limbs             uint64  `json:"limbs"`
	ResultBytes       uint64  `json:"result_bytes"`
	LeafLimbs         uint64  `json:"leaf_limbs"`
	LeafNTTLen        uint64  `json:"leaf_ntt_len"`
	ToomChain         []int   `json:"toom_chain,omitempty"`
	CompactRoot       int     `json:"compact_root"`
	RAMMode           string  `json:"ram_mode,omitempty"`
	PeakRAMBytes      uint64  `json:"peak_ram_bytes"`
	PeakDiskBytes     uint64  `json:"peak_disk_bytes"`
	EstimatedCostSec  float64 `json:"estimated_cost_sec,omitempty"`
	EstimatedRWFactor float64 `json:"estimated_rw_factor,omitempty"`
	EstimatedTBWGiB   float64 `json:"estimated_tbw_gib,omitempty"`
	RAMAvailBytes     uint64  `json:"ram_avail_bytes"`
	DiskFreeBytes     uint64  `json:"disk_free_bytes"`
	DiskUsableBytes   uint64  `json:"disk_usable_bytes"`
	DiskProfile       string  `json:"disk_profile,omitempty"`
	ProbeInvoked      bool    `json:"probe_invoked"`
	LocalCUCost       uint64  `json:"local_cu_cost"`
	OK                bool    `json:"ok"`
	ErrorCode         string  `json:"error_code,omitempty"`
	Reason            string  `json:"reason,omitempty"`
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

// PlanExecution produces a deterministic pre-flight execution plan across R0..R3.
func PlanExecution(opts PlanOptions, host *HostInfo) (*ExecutionPlan, error) {
	if opts.TargetN > MaxSupportedIndex {
		return nil, fmt.Errorf("sysinfo: target index %d exceeds maximum %d", opts.TargetN, MaxSupportedIndex)
	}
	if opts.LeafLimbsOverride > 0 && (opts.LeafLimbsOverride < MinConfigurableLeafLimbs || opts.LeafLimbsOverride > Max15SmoothNTTLen/2) {
		return nil, fmt.Errorf("%w: %d", ErrInvalidLeafLimbs, opts.LeafLimbsOverride)
	}
	seq, err := normalizePlanSequence(opts.Sequence)
	if err != nil {
		return nil, err
	}

	plan := initExecutionPlan(opts.TargetN, seq)
	if ShouldUseInproc(opts.Engine, opts.TargetN, opts.LeafLimbsOverride) {
		return planInproc(opts, host, plan)
	}
	return planNativeWorker(opts, host, plan)
}

func normalizePlanSequence(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "fib":
		return "fib", nil
	case "lucas", "pair":
		return s, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidSequence, raw)
	}
}

func initExecutionPlan(targetN uint64, seq string) *ExecutionPlan {
	fibBitlen := estimateBitlenExact(targetN)
	fibLimbs := limbsCount(fibBitlen)
	fibBytes := uint64(24) + satMul64(fibLimbs, 8)

	lucasBitlen := estimateLucasBitlenExact(targetN)
	lucasLimbs := limbsCount(lucasBitlen)
	lucasBytes := uint64(24) + satMul64(lucasLimbs, 8)

	plan := &ExecutionPlan{
		N:           targetN,
		LocalCUCost: 0,
	}
	switch seq {
	case "lucas":
		plan.Sequence = "lucas"
		plan.Bitlen = lucasBitlen
		plan.Limbs = lucasLimbs
		plan.ResultBytes = lucasBytes
	case "pair":
		plan.Sequence = "pair"
		plan.Bitlen = fibBitlen
		plan.Limbs = fibLimbs
		plan.ResultBytes = satAdd64(fibBytes, lucasBytes)
	default:
		plan.Bitlen = fibBitlen
		plan.Limbs = fibLimbs
		plan.ResultBytes = fibBytes
	}
	return plan
}

func planInproc(opts PlanOptions, host *HostInfo, plan *ExecutionPlan) (*ExecutionPlan, error) {
	plan.Engine = "inproc"
	plan.ProbeInvoked = false
	r0Limit := R0MaxIndex
	if plan.Sequence != "" {
		r0Limit = R0MaxIndex - 1 // L(92) < 2^64, L(93) requires 65 bits
	}
	if opts.TargetN <= r0Limit {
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
	if plan.Sequence == "pair" {
		plan.PeakRAMBytes = satAdd64(plan.PeakRAMBytes, satMul64(plan.Limbs, 8))
	}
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
	if plan.Sequence == "pair" && toomPlan.RAMMode != "100%_RAM" {
		// Pair R3 holds the Fibonacci result slab alongside the Lucas pass (RSK-PGM-11).
		fibFrameBytes := satAdd64(24, satMul64(plan.Limbs, 8))
		plan.PeakDiskBytes = satAdd64(plan.PeakDiskBytes, fibFrameBytes)
		if satAdd64(plan.PeakDiskBytes, DiskSafetyMarginBytes) > host.DiskFreeBytes {
			plan.Reason = fmt.Sprintf("pair R3 peak disk %d + 35 GiB margin exceeds %d bytes free", plan.PeakDiskBytes, host.DiskFreeBytes)
			return plan, fmt.Errorf("%w: %s", ErrInsufficientDiskBudget, plan.Reason)
		}
	}
	plan.EstimatedCostSec = toomPlan.EstimatedCostSec
	plan.EstimatedRWFactor = toomPlan.EstimatedRWFactor
	plan.EstimatedTBWGiB = estimateStepTBWGiB(plan.PeakDiskBytes, toomPlan.EstimatedRWFactor, opts.Format == "bin", plan.ResultBytes)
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

func estimateLucasBitlenExact(n uint64) uint64 {
	switch n {
	case 0:
		return 2
	case 1:
		return 1
	}
	p2, p1 := bits.Mul64(n, log2PhiHi)
	q1, _ := bits.Mul64(n, log2PhiLo)
	_, c1 := bits.Add64(p1, q1, 0)
	return p2 + c1 + 1
}

func limbsCount(bitlen uint64) uint64 {
	if bitlen == 0 {
		return 0
	}
	return (bitlen-1)/64 + 1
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

// estimateStepTBWGiB projects write volume in GiB from PeakDiskBytes and EstimatedRWFactor
// (plus FIBC result size when opt-in bin output is enabled).
func estimateStepTBWGiB(peakDiskBytes uint64, rwFactor float64, includeBin bool, resultBytes uint64) float64 {
	var writeBytes float64
	if peakDiskBytes > 0 {
		writeMult := 1.0 + math.Min(1.0, max(0.0, rwFactor)/60.0)
		writeBytes += float64(peakDiskBytes) * writeMult
	}
	if includeBin && resultBytes > 0 {
		writeBytes += float64(resultBytes)
	}
	if writeBytes <= 0 {
		return 0
	}
	return writeBytes / float64(giBBytes)
}
