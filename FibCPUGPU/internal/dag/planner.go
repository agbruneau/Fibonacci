package dag

import (
	"fmt"
	"math"
	"math/bits"
	"sort"
)

const (
	// MaxSmallN is the maximum Fibonacci index handled by the SMALL base op,
	// avoiding any uint64 F(94) overflow while fitting L(93) in two uint64 limbs.
	MaxSmallN uint64 = 93

	// MaxAddDelta is the maximum forward linear offset supported by ADD_DELTA.
	MaxAddDelta uint64 = 64

	// MinMultBase is the minimum parent index allowed for TRIPLE/QUINTUPLE relays.
	MinMultBase uint64 = 32
)

// Op identifies a Milestone DAG node transition operation.
type Op string

const (
	// OpSmall computes F(n), L(n) directly in registers for n <= MaxSmallN.
	OpSmall Op = "SMALL"
	// OpDouble computes (F(2k), L(2k)) from parent k.
	OpDouble Op = "DOUBLE"
	// OpDoubleAdd1 computes (F(2k+1), L(2k+1)) from parent k via doubling + shift.
	OpDoubleAdd1 Op = "DOUBLE_ADD1"
	// OpAddDelta advances k -> k + delta (1 <= delta <= MaxAddDelta) linearly.
	OpAddDelta Op = "ADD_DELTA"
	// OpTriple computes (F(3k), L(3k)) from parent k using 5-smooth NTT sizes.
	OpTriple Op = "TRIPLE"
	// OpQuintuple computes (F(5k), L(5k)) from parent k with P_hi sharing.
	OpQuintuple Op = "QUINTUPLE"
)

// Node describes one scheduled step in a Milestone DAG execution plan.
type Node struct {
	ID             int      `json:"id"`
	N              uint64   `json:"n"`
	Op             Op       `json:"op"`
	Parent         int      `json:"parent"`
	Delta          uint64   `json:"delta"`
	RefCount       int      `json:"ref_count"`
	ExpectedBitlen uint64   `json:"expected_bitlen"`
	IsTarget       bool     `json:"is_target"`
	TargetSlots    []int    `json:"target_slots,omitempty"`
	OutOffsets     []uint64 `json:"out_offsets,omitempty"`
	Elements       uint64   `json:"-"`
	Butterflies    uint64   `json:"-"`
	LinearWork     uint64   `json:"-"`
}

// Plan represents a compiled Milestone DAG and its static cost/liveness metrics.
type Plan struct {
	Nodes               []Node       `json:"nodes"`
	Requested           []uint64     `json:"requested"`
	OutputItems         []ItemOffset `json:"output_items"`
	PreserveOrder       bool         `json:"preserve_order"`
	MaxLiveNodes        int          `json:"max_live_nodes"`
	TotalBytes          uint64       `json:"total_bytes"`
	TotalBits           uint64       `json:"total_bits"`
	TotalElements       uint64       `json:"total_elements"`
	TotalButterflies    uint64       `json:"total_butterflies"`
	BaselineElements    uint64       `json:"baseline_elements"`
	BaselineButterflies uint64       `json:"baseline_butterflies"`
	SavingsPct          float64      `json:"savings_pct"`
}

type edgeCost struct {
	parentN     uint64
	op          Op
	delta       uint64
	elements    uint64
	butterflies uint64
	linearWork  uint64
}

type plannedNode struct {
	n              uint64
	op             Op
	parentN        uint64
	hasParent      bool
	delta          uint64
	expectedBitlen uint64
	elements       uint64
	butterflies    uint64
	linearWork     uint64
	isTarget       bool
}

// BuildPlan builds a deduplicated Milestone DAG with Sethi-Ullman liveness
// scheduling for the requested Fibonacci indices. It defaults to order-preserving
// output offsets; use BuildPlanWithOptions to control preserveOrder.
func BuildPlan(requested []uint64) (Plan, error) {
	return BuildPlanWithOptions(requested, true)
}

// BuildPlanWithOptions builds a Milestone DAG and binds Binet offsets according
// to preserveOrder (request order when true, DAG emission order when false).
func BuildPlanWithOptions(requested []uint64, preserveOrder bool) (Plan, error) {
	if len(requested) == 0 {
		return Plan{PreserveOrder: preserveOrder}, nil
	}

	uniqueTargets, err := collectSortedUniqueTargets(requested)
	if err != nil {
		return Plan{}, err
	}

	candidates := buildCandidateSet(uniqueTargets)
	limbCache := newLimbsEstimator(candidates)

	baselineElems, baselineBfly := computeIndependentBaseline(uniqueTargets, limbCache)
	selected, err := selectSteinerChoices(uniqueTargets, candidates, limbCache)
	if err != nil {
		return Plan{}, err
	}

	scheduled, maxLive, err := scheduleDAGLiveness(selected)
	if err != nil {
		return Plan{}, err
	}

	nodes, totalElems, totalBfly := finalizeScheduledNodes(scheduled)
	orderedReq := orderRequestedItems(requested, nodes, preserveOrder)
	offsetPlan, err := ComputeBinetOffsets(orderedReq)
	if err != nil {
		return Plan{}, err
	}
	attachOutputOffsets(nodes, offsetPlan.Items)

	savings := computeSavingsPct(baselineBfly, totalBfly)
	return Plan{
		Nodes:               nodes,
		Requested:           append([]uint64(nil), requested...),
		OutputItems:         offsetPlan.Items,
		PreserveOrder:       preserveOrder,
		MaxLiveNodes:        maxLive,
		TotalBytes:          offsetPlan.TotalBytes,
		TotalBits:           offsetPlan.TotalBits,
		TotalElements:       totalElems,
		TotalButterflies:    totalBfly,
		BaselineElements:    baselineElems,
		BaselineButterflies: baselineBfly,
		SavingsPct:          savings,
	}, nil
}

func collectSortedUniqueTargets(requested []uint64) ([]uint64, error) {
	seen := make(map[uint64]struct{}, len(requested))
	unique := make([]uint64, 0, len(requested))
	for _, n := range requested {
		if n > maxSafeBinetN {
			return nil, fmt.Errorf("index n=%d exceeds planner safe range", n)
		}
		if _, ok := seen[n]; !ok {
			seen[n] = struct{}{}
			unique = append(unique, n)
		}
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	return unique, nil
}

func buildCandidateSet(uniqueTargets []uint64) []uint64 {
	cset := make(map[uint64]struct{}, len(uniqueTargets)*32)
	addBinaryChain := func(v uint64) {
		for v > MaxSmallN {
			if _, exists := cset[v]; exists {
				break
			}
			cset[v] = struct{}{}
			v >>= 1
		}
		cset[v] = struct{}{}
	}

	for _, t := range uniqueTargets {
		addBinaryChain(t)
	}
	addRelayCandidates(uniqueTargets, cset, addBinaryChain)

	candidates := make([]uint64, 0, len(cset))
	for v := range cset {
		candidates = append(candidates, v)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i] < candidates[j] })
	return candidates
}

func addRelayCandidates(uniqueTargets []uint64, cset map[uint64]struct{}, addChain func(uint64)) {
	for i, s := range uniqueTargets {
		if s < MinMultBase {
			continue
		}
		for j := i + 1; j < len(uniqueTargets); j++ {
			t := uniqueTargets[j]
			rem := t % s
			if rem > MaxAddDelta {
				continue
			}
			baseTarget := t - rem
			q := baseTarget / s
			if q < 2 || !isFiveSmooth(q) {
				continue
			}
			if rem > 0 {
				addChain(baseTarget)
			}
			addSmoothDivisors(s, q, cset)
		}
	}
}

func addSmoothDivisors(base, q uint64, cset map[uint64]struct{}) {
	const maxRelayDivisors = 128
	factors := fiveSmoothDivisors(q, maxRelayDivisors)
	for _, f := range factors {
		if base <= math.MaxUint64/f {
			cset[base*f] = struct{}{}
		}
	}
}

func fiveSmoothDivisors(q uint64, capLimit int) []uint64 {
	p2, p3, p5 := factorCount(q, 2), factorCount(q, 3), factorCount(q, 5)
	out := make([]uint64, 0, (p2+1)*(p3+1)*(p5+1))
	v2 := uint64(1)
	for a := 0; a <= p2; a++ {
		v3 := v2
		for b := 0; b <= p3; b++ {
			v5 := v3
			for c := 0; c <= p5; c++ {
				out = append(out, v5)
				if len(out) >= capLimit {
					return out
				}
				v5 *= 5
			}
			v3 *= 3
		}
		v2 *= 2
	}
	return out
}

func factorCount(v, p uint64) int {
	cnt := 0
	for v%p == 0 {
		v /= p
		cnt++
	}
	return cnt
}

func isFiveSmooth(v uint64) bool {
	if v == 0 {
		return false
	}
	for _, p := range []uint64{2, 3, 5} {
		for v%p == 0 {
			v /= p
		}
	}
	return v == 1
}

type limbsEstimator struct {
	cache   map[uint64]uint64
	bitlens map[uint64]uint64
}

func newLimbsEstimator(candidates []uint64) *limbsEstimator {
	return &limbsEstimator{
		cache:   make(map[uint64]uint64, len(candidates)+16),
		bitlens: make(map[uint64]uint64, len(candidates)+16),
	}
}

func (le *limbsEstimator) limbs(n uint64) uint64 {
	if l, ok := le.cache[n]; ok {
		return l
	}
	bl := le.approxBitlen(n)
	l := uint64(0)
	if bl > 0 {
		l = (bl-1)/64 + 1
	}
	le.cache[n] = l
	return l
}

func (le *limbsEstimator) exactBitlen(n uint64) (uint64, error) {
	if bl, ok := le.bitlens[n]; ok {
		return bl, nil
	}
	bl, err := PredictedBitlen(n)
	if err != nil {
		return 0, err
	}
	le.bitlens[n] = bl
	if bl > 0 {
		le.cache[n] = (bl-1)/64 + 1
	} else {
		le.cache[n] = 0
	}
	return bl, nil
}

func (le *limbsEstimator) approxBitlen(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	if n <= smallExactThreshold {
		if bl, err := le.exactBitlen(n); err == nil {
			return bl
		}
	}
	// log2(phi) * 2^64 rounded down = 12806502875946951646
	const log2PhiFrac64 uint64 = 12806502875946951646
	// log2(sqrt(5)) ~= 1.160964 -> subtract ~1.16 via floor approximation.
	hi, lo := bits.Mul64(n, log2PhiFrac64)
	// Subtract ceil(log2(sqrt(5)))*2^64 = 1*2^64 + 0.160964*2^64 (~2969262939337282619).
	const log2Sqrt5Low64 uint64 = 2969262939337282619
	var borrow uint64
	_, borrow = bits.Sub64(lo, log2Sqrt5Low64, 0)
	hi, _ = bits.Sub64(hi, 1, borrow)
	return hi + 1
}

// NextFiveSmooth returns the smallest NTT transform size m * 2^k >= req
// with row-head multiplier m in {1, 3, 5}, matching the 4-step CPU/CUDA engines.
func NextFiveSmooth(req uint64) uint64 {
	if req <= 1 {
		return 1
	}
	best := ^uint64(0)
	for _, mult := range []uint64{1, 3, 5} {
		cand := mult
		for cand < req {
			if cand > math.MaxUint64/2 {
				cand = math.MaxUint64
				break
			}
			cand *= 2
		}
		if cand >= req && cand < best {
			best = cand
		}
	}
	return best
}

func scaledButterflies(count, n uint64) uint64 {
	if n <= 1 || count == 0 {
		return 0
	}
	return uint64(math.Round(float64(count) * math.Log2(float64(n))))
}

func opCostFor(parentN, childN uint64, le *limbsEstimator) (edgeCost, bool) {
	if childN <= MaxSmallN {
		return edgeCost{}, false
	}
	if childN == 2*parentN && parentN > 0 {
		return doublingCost(parentN, OpDouble, 0, le), true
	}
	if childN == 2*parentN+1 && parentN > 0 {
		return doublingCost(parentN, OpDoubleAdd1, 1, le), true
	}
	if parentN >= MinMultBase && childN == 3*parentN {
		return tripleCost(parentN, le), true
	}
	if parentN >= MinMultBase && childN == 5*parentN {
		return quintupleCost(parentN, le), true
	}
	if childN > parentN && childN-parentN <= MaxAddDelta {
		delta := childN - parentN
		return edgeCost{
			parentN:    parentN,
			op:         OpAddDelta,
			delta:      delta,
			linearWork: delta * le.limbs(childN),
		}, true
	}
	return edgeCost{}, false
}

func doublingCost(parentN uint64, op Op, delta uint64, le *limbsEstimator) edgeCost {
	lp := le.limbs(parentN)
	n := NextFiveSmooth(2 * lp)
	elems := 4 * n
	bfly := scaledButterflies(elems, n)
	return edgeCost{parentN: parentN, op: op, delta: delta, elements: elems, butterflies: bfly}
}

func tripleCost(parentN uint64, le *limbsEstimator) edgeCost {
	lp := le.limbs(parentN)
	n1 := NextFiveSmooth(2 * lp)
	n2 := NextFiveSmooth(3 * lp)
	elems := 2*n1 + 5*n2
	bfly := scaledButterflies(2*n1, n1) + scaledButterflies(5*n2, n2)
	return edgeCost{parentN: parentN, op: OpTriple, elements: elems, butterflies: bfly}
}

func quintupleCost(parentN uint64, le *limbsEstimator) edgeCost {
	lp := le.limbs(parentN)
	n1 := NextFiveSmooth(2 * lp)
	n2 := NextFiveSmooth(4 * lp)
	n3 := NextFiveSmooth(3*lp + 1)
	elems := 2*n1 + 2*n2 + 9*n3
	bfly := scaledButterflies(2*n1, n1) + scaledButterflies(2*n2, n2) + scaledButterflies(9*n3, n3)
	return edgeCost{parentN: parentN, op: OpQuintuple, elements: elems, butterflies: bfly}
}

func computeIndependentBaseline(uniqueTargets []uint64, le *limbsEstimator) (elems, bfly uint64) {
	for _, t := range uniqueTargets {
		v := t
		for v > MaxSmallN {
			parent := v >> 1
			c := doublingCost(parent, OpDouble, v&1, le)
			elems += c.elements
			bfly += c.butterflies
			v = parent
		}
	}
	return elems, bfly
}

func selectSteinerChoices(uniqueTargets, candidates []uint64, le *limbsEstimator) ([]plannedNode, error) {
	candIdx := make(map[uint64]int, len(candidates))
	for i, c := range candidates {
		candIdx[c] = i
	}
	computed := make([]bool, len(candidates))
	chosenEdge := make([]edgeCost, len(candidates))
	hasChosen := make([]bool, len(candidates))
	targetSet := make(map[uint64]bool, len(uniqueTargets))

	for i, n := range candidates {
		if n <= MaxSmallN {
			computed[i] = true
			hasChosen[i] = true
			chosenEdge[i] = edgeCost{op: OpSmall}
		}
	}

	distBfly := make([]uint64, len(candidates))
	distLinear := make([]uint64, len(candidates))
	bestEdge := make([]edgeCost, len(candidates))

	for _, t := range uniqueTargets {
		targetSet[t] = true
		tIdx := candIdx[t]
		if !computed[tIdx] {
			runShortestPathDP(candidates, candIdx, computed, le, distBfly, distLinear, bestEdge, tIdx)
			markAncestorChainComputed(tIdx, candIdx, computed, chosenEdge, hasChosen, bestEdge)
		}
	}

	return materializeActiveNodes(candidates, candIdx, computed, chosenEdge, targetSet, le)
}

func runShortestPathDP(
	candidates []uint64,
	candIdx map[uint64]int,
	computed []bool,
	le *limbsEstimator,
	distBfly []uint64,
	distLinear []uint64,
	bestEdge []edgeCost,
	maxIdx int,
) {
	for i := 0; i <= maxIdx; i++ {
		if computed[i] {
			distBfly[i] = 0
			distLinear[i] = 0
			continue
		}
		distBfly[i] = math.MaxUint64
		distLinear[i] = math.MaxUint64
		n := candidates[i]
		relaxIncomingEdges(n, i, candidates, candIdx, le, distBfly, distLinear, bestEdge)
	}
}

func relaxIncomingEdges(
	n uint64,
	idx int,
	candidates []uint64,
	candIdx map[uint64]int,
	le *limbsEstimator,
	distBfly []uint64,
	distLinear []uint64,
	bestEdge []edgeCost,
) {
	tryParent := func(p uint64) {
		pIdx, ok := candIdx[p]
		if !ok || pIdx >= idx || distBfly[pIdx] == math.MaxUint64 {
			return
		}
		ec, valid := opCostFor(p, n, le)
		if !valid {
			return
		}
		candCost := distBfly[pIdx] + ec.butterflies + ec.linearWork
		if candCost < distBfly[idx] || (candCost == distBfly[idx] && ec.linearWork < distLinear[idx]) {
			distBfly[idx] = candCost
			distLinear[idx] = ec.linearWork
			bestEdge[idx] = ec
		}
	}

	tryParent(n >> 1)
	if n%3 == 0 {
		tryParent(n / 3)
	}
	if n%5 == 0 {
		tryParent(n / 5)
	}
	for prevIdx := idx - 1; prevIdx >= 0 && candidates[prevIdx]+MaxAddDelta >= n; prevIdx-- {
		tryParent(candidates[prevIdx])
	}
}

func markAncestorChainComputed(
	tIdx int,
	candIdx map[uint64]int,
	computed []bool,
	chosenEdge []edgeCost,
	hasChosen []bool,
	bestEdge []edgeCost,
) {
	cur := tIdx
	for cur >= 0 && !computed[cur] {
		computed[cur] = true
		chosenEdge[cur] = bestEdge[cur]
		hasChosen[cur] = true
		ec := bestEdge[cur]
		if ec.op == OpSmall || ec.parentN == 0 && ec.op != OpAddDelta {
			break
		}
		pIdx, ok := candIdx[ec.parentN]
		if !ok {
			break
		}
		cur = pIdx
	}
}

func materializeActiveNodes(
	candidates []uint64,
	candIdx map[uint64]int,
	computed []bool,
	chosenEdge []edgeCost,
	targetSet map[uint64]bool,
	le *limbsEstimator,
) ([]plannedNode, error) {
	needed := make(map[uint64]bool, len(candidates))
	var stack []uint64
	for t := range targetSet {
		stack = append(stack, t)
	}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if needed[v] {
			continue
		}
		needed[v] = true
		idx, ok := candIdx[v]
		if !ok || !computed[idx] {
			return nil, fmt.Errorf("internal planner error: missing path for n=%d", v)
		}
		ec := chosenEdge[idx]
		if v > MaxSmallN && ec.op != OpSmall {
			stack = append(stack, ec.parentN)
		}
	}

	active := make([]plannedNode, 0, len(needed))
	for _, n := range candidates {
		if !needed[n] {
			continue
		}
		bl, err := le.exactBitlen(n)
		if err != nil {
			return nil, err
		}
		ec := chosenEdge[candIdx[n]]
		node := plannedNode{
			n:              n,
			op:             ec.op,
			parentN:        ec.parentN,
			hasParent:      n > MaxSmallN && ec.op != OpSmall,
			delta:          ec.delta,
			expectedBitlen: bl,
			elements:       ec.elements,
			butterflies:    ec.butterflies,
			linearWork:     ec.linearWork,
			isTarget:       targetSet[n],
		}
		active = append(active, node)
	}
	return active, nil
}

func finalizeScheduledNodes(scheduled []plannedNode) (nodes []Node, totalElems, totalBfly uint64) {
	idByN := make(map[uint64]int, len(scheduled))
	outDeg := make([]int, len(scheduled))
	for i, pn := range scheduled {
		idByN[pn.n] = i
	}
	for _, pn := range scheduled {
		if pn.hasParent {
			outDeg[idByN[pn.parentN]]++
		}
	}

	nodes = make([]Node, len(scheduled))
	for i, pn := range scheduled {
		parentID := -1
		if pn.hasParent {
			parentID = idByN[pn.parentN]
		}
		ref := outDeg[i]
		if pn.isTarget {
			ref++
		}
		nodes[i] = Node{
			ID:             i,
			N:              pn.n,
			Op:             pn.op,
			Parent:         parentID,
			Delta:          pn.delta,
			RefCount:       ref,
			ExpectedBitlen: pn.expectedBitlen,
			IsTarget:       pn.isTarget,
			Elements:       pn.elements,
			Butterflies:    pn.butterflies,
			LinearWork:     pn.linearWork,
		}
		totalElems += pn.elements
		totalBfly += pn.butterflies
	}
	return nodes, totalElems, totalBfly
}

func orderRequestedItems(requested []uint64, nodes []Node, preserveOrder bool) []uint64 {
	if preserveOrder {
		return append([]uint64(nil), requested...)
	}
	counts := make(map[uint64]int, len(requested))
	for _, n := range requested {
		counts[n]++
	}
	ordered := make([]uint64, 0, len(requested))
	for i := range nodes {
		node := &nodes[i]
		if !node.IsTarget {
			continue
		}
		cnt := counts[node.N]
		for j := 0; j < cnt; j++ {
			ordered = append(ordered, node.N)
		}
	}
	return ordered
}

func attachOutputOffsets(nodes []Node, items []ItemOffset) {
	nodeByN := make(map[uint64]*Node, len(nodes))
	for i := range nodes {
		if nodes[i].IsTarget {
			nodeByN[nodes[i].N] = &nodes[i]
		}
	}
	for i, item := range items {
		node := nodeByN[item.N]
		node.TargetSlots = append(node.TargetSlots, i)
		node.OutOffsets = append(node.OutOffsets, item.Offset)
	}
}

func computeSavingsPct(baseline, actual uint64) float64 {
	if baseline == 0 {
		return 0
	}
	if actual >= baseline {
		return 0
	}
	return (1.0 - float64(actual)/float64(baseline)) * 100.0
}
