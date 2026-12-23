package dag

import (
	"errors"
	"fmt"
	"slices"
)

const (
	// SmallThreshold is the maximum Fibonacci index evaluated directly in uint64 registers.
	SmallThreshold uint64 = 93
	// MaxAddDelta is the maximum additive step distance using O(L) additions without NTT.
	MaxAddDelta uint64 = 64
	// MaxTargets is the upper bound on target count accepted by BuildPlan.
	MaxTargets = 100_000
	// MaxSupportedIndex is the maximum Fibonacci index supported by FibTitan (2.5e18).
	MaxSupportedIndex uint64 = 2_500_000_000_000_000_000
)

// OpKind identifies the arithmetic operator that computes a DAG node from its parents.
type OpKind string

const (
	// OpSmall computes F(n) directly for n <= SmallThreshold.
	OpSmall OpKind = "SMALL"
	// OpDouble computes F(2k) from F(k) using Takahashi-GMP 2-squares doubling.
	OpDouble OpKind = "DOUBLE"
	// OpDoubleAdd1 computes F(2k+1) from F(k) using Takahashi-GMP 2-squares doubling.
	OpDoubleAdd1 OpKind = "DOUBLE_ADD1"
	// OpAddDelta advances from an already-planned predecessor by Delta <= MaxAddDelta additions.
	OpAddDelta OpKind = "ADD_DELTA"
	// OpTriple computes F(3k) from an already-planned ancestor F(k).
	OpTriple OpKind = "TRIPLE"
)

// Node is a single topologically ordered step in a Milestone DAG execution plan.
type Node struct {
	ID          int
	N           uint64
	Op          OpKind
	ParentA     int
	ParentB     int
	Delta       uint64
	RefCount    int
	FreeParents []int
}

// Plan holds the deduplicated, topologically sorted Milestone DAG and liveness metadata.
type Plan struct {
	Targets       []uint64
	TargetNodeIDs []int
	Nodes         []Node
	PeakLiveNodes int
}

var (
	// ErrEmptyTargets is returned when BuildPlan receives an empty target list.
	ErrEmptyTargets = errors.New("dag: empty target list")
	// ErrTargetOutOfRange is returned when a target exceeds MaxSupportedIndex.
	ErrTargetOutOfRange = errors.New("dag: target index exceeds maximum supported index")
	// ErrTooManyTargets is returned when len(targets) exceeds MaxTargets.
	ErrTooManyTargets = errors.New("dag: too many targets")
)

type plannerState struct {
	nodes []Node
	byN   map[uint64]int
}

// BuildPlan constructs a deduplicated, topologically ordered Milestone DAG for targets.
// Operator priority is: SMALL (n <= 93), ADD_DELTA (1 <= delta <= 64 from an already-planned
// predecessor), TRIPLE (n%3 == 0 with n/3 already planned), then DOUBLE / DOUBLE_ADD1.
func BuildPlan(targets []uint64) (*Plan, error) {
	if len(targets) == 0 {
		return nil, ErrEmptyTargets
	}
	if len(targets) > MaxTargets {
		return nil, fmt.Errorf("%w: %d > %d", ErrTooManyTargets, len(targets), MaxTargets)
	}
	for _, n := range targets {
		if n > MaxSupportedIndex {
			return nil, fmt.Errorf("%w: %d > %d", ErrTargetOutOfRange, n, MaxSupportedIndex)
		}
	}

	sortedUnique := make([]uint64, len(targets))
	copy(sortedUnique, targets)
	slices.Sort(sortedUnique)
	sortedUnique = slices.Compact(sortedUnique)

	st := &plannerState{
		nodes: make([]Node, 0, len(sortedUnique)*2),
		byN:   make(map[uint64]int, len(sortedUnique)*2),
	}
	for _, n := range sortedUnique {
		st.ensure(n)
	}

	targetCopy := make([]uint64, len(targets))
	copy(targetCopy, targets)

	targetNodeIDs := make([]int, len(targets))
	isTarget := make([]bool, len(st.nodes))
	for i, n := range targets {
		id := st.byN[n]
		targetNodeIDs[i] = id
		isTarget[id] = true
		st.nodes[id].RefCount++
	}

	peak := computeLiveness(st.nodes, isTarget)
	return &Plan{
		Targets:       targetCopy,
		TargetNodeIDs: targetNodeIDs,
		Nodes:         st.nodes,
		PeakLiveNodes: peak,
	}, nil
}

func (st *plannerState) ensure(n uint64) int {
	if id, ok := st.byN[n]; ok {
		return id
	}
	if n <= SmallThreshold {
		return st.appendNode(Node{
			N:       n,
			Op:      OpSmall,
			ParentA: -1,
			ParentB: -1,
		})
	}
	for d := uint64(1); d <= MaxAddDelta; d++ {
		if predID, ok := st.byN[n-d]; ok {
			return st.appendNode(Node{
				N:       n,
				Op:      OpAddDelta,
				ParentA: predID,
				ParentB: -1,
				Delta:   d,
			})
		}
	}
	if n%3 == 0 {
		if thirdID, ok := st.byN[n/3]; ok {
			return st.appendNode(Node{
				N:       n,
				Op:      OpTriple,
				ParentA: thirdID,
				ParentB: -1,
			})
		}
	}
	parentID := st.ensure(n / 2)
	op := OpDouble
	if n&1 == 1 {
		op = OpDoubleAdd1
	}
	return st.appendNode(Node{
		N:       n,
		Op:      op,
		ParentA: parentID,
		ParentB: -1,
	})
}

func (st *plannerState) appendNode(node Node) int {
	node.ID = len(st.nodes)
	st.nodes = append(st.nodes, node)
	st.byN[node.N] = node.ID
	return node.ID
}

func computeLiveness(nodes []Node, isTarget []bool) int {
	lastUse := make([]int, len(nodes))
	for i := range lastUse {
		lastUse[i] = -1
	}
	for i := range nodes {
		pa := nodes[i].ParentA
		if pa >= 0 {
			nodes[pa].RefCount++
			lastUse[pa] = i
		}
		pb := nodes[i].ParentB
		if pb >= 0 {
			nodes[pb].RefCount++
			if pb != pa {
				lastUse[pb] = i
			}
		}
	}
	for id, consumer := range lastUse {
		if !isTarget[id] && consumer >= 0 {
			nodes[consumer].FreeParents = append(nodes[consumer].FreeParents, id)
		}
	}
	live := 0
	peak := 0
	for i := range nodes {
		live++
		if live > peak {
			peak = live
		}
		live -= len(nodes[i].FreeParents)
	}
	return peak
}
