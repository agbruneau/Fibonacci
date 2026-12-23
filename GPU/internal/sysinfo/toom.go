package sysinfo

import (
	"fmt"
	"math"
	"strings"
)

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
