package dag_test

import (
	"errors"
	"testing"

	"github.com/agbruneau/Fibonacci/FibTitan/internal/dag"
)

func TestBuildPlanErrors(t *testing.T) {
	t.Parallel()

	if _, err := dag.BuildPlan(nil); !errors.Is(err, dag.ErrEmptyTargets) {
		t.Fatalf("BuildPlan(nil) err = %v, want %v", err, dag.ErrEmptyTargets)
	}
	if _, err := dag.BuildPlan([]uint64{}); !errors.Is(err, dag.ErrEmptyTargets) {
		t.Fatalf("BuildPlan(empty) err = %v, want %v", err, dag.ErrEmptyTargets)
	}
	if _, err := dag.BuildPlan([]uint64{dag.MaxSupportedIndex + 1}); !errors.Is(err, dag.ErrTargetOutOfRange) {
		t.Fatalf("BuildPlan(MaxSupportedIndex+1) err = %v, want %v", err, dag.ErrTargetOutOfRange)
	}

	tooMany := make([]uint64, dag.MaxTargets+1)
	for i := range tooMany {
		tooMany[i] = uint64(i % 94)
	}
	if _, err := dag.BuildPlan(tooMany); !errors.Is(err, dag.ErrTooManyTargets) {
		t.Fatalf("BuildPlan(MaxTargets+1) err = %v, want %v", err, dag.ErrTooManyTargets)
	}
}

func TestBuildPlanDeduplicationAndOrder(t *testing.T) {
	t.Parallel()

	targets := []uint64{100, 10, 100, 93, 94}
	plan, err := dag.BuildPlan(targets)
	if err != nil {
		t.Fatalf("BuildPlan(%v) failed: %v", targets, err)
	}
	if len(plan.Targets) != len(targets) {
		t.Fatalf("len(Targets) = %d, want %d", len(plan.Targets), len(targets))
	}
	if len(plan.TargetNodeIDs) != len(targets) {
		t.Fatalf("len(TargetNodeIDs) = %d, want %d", len(plan.TargetNodeIDs), len(targets))
	}
	if plan.TargetNodeIDs[0] != plan.TargetNodeIDs[2] {
		t.Errorf("duplicate target 100 did not deduplicate: IDs %d vs %d",
			plan.TargetNodeIDs[0], plan.TargetNodeIDs[2])
	}
	for i, wantN := range targets {
		id := plan.TargetNodeIDs[i]
		if id < 0 || id >= len(plan.Nodes) {
			t.Fatalf("TargetNodeIDs[%d] = %d out of bounds (len=%d)", i, id, len(plan.Nodes))
		}
		if plan.Nodes[id].N != wantN {
			t.Errorf("Nodes[TargetNodeIDs[%d]].N = %d, want %d", i, plan.Nodes[id].N, wantN)
		}
	}
	for i, node := range plan.Nodes {
		if node.ID != i {
			t.Errorf("Nodes[%d].ID = %d, want %d", i, node.ID, i)
		}
		if node.ParentA >= node.ID {
			t.Errorf("topological violation on node %d (N=%d): ParentA=%d", node.ID, node.N, node.ParentA)
		}
		if node.ParentB >= node.ID {
			t.Errorf("topological violation on node %d (N=%d): ParentB=%d", node.ID, node.N, node.ParentB)
		}
	}
}

func TestBuildPlanOperatorPriorities(t *testing.T) {
	t.Parallel()

	t.Run("SmallThreshold", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{0, 1, 10, 93})
		if err != nil {
			t.Fatalf("BuildPlan failed: %v", err)
		}
		for _, node := range plan.Nodes {
			if node.Op != dag.OpSmall {
				t.Errorf("N=%d Op=%s, want %s", node.N, node.Op, dag.OpSmall)
			}
			if node.ParentA != -1 || node.ParentB != -1 {
				t.Errorf("N=%d parents=(%d,%d), want (-1,-1)", node.N, node.ParentA, node.ParentB)
			}
		}
	})

	t.Run("AddDelta", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{100_000, 100_005})
		if err != nil {
			t.Fatalf("BuildPlan failed: %v", err)
		}
		id100k := plan.TargetNodeIDs[0]
		id100k5 := plan.TargetNodeIDs[1]
		node := plan.Nodes[id100k5]
		if node.Op != dag.OpAddDelta {
			t.Fatalf("100005 Op = %s, want %s", node.Op, dag.OpAddDelta)
		}
		if node.Delta != 5 {
			t.Errorf("100005 Delta = %d, want 5", node.Delta)
		}
		if node.ParentA != id100k || node.ParentB != -1 {
			t.Errorf("100005 parents = (%d, %d), want (%d, -1)", node.ParentA, node.ParentB, id100k)
		}
	})

	t.Run("Triple", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{100_000, 300_000})
		if err != nil {
			t.Fatalf("BuildPlan failed: %v", err)
		}
		id100k := plan.TargetNodeIDs[0]
		id300k := plan.TargetNodeIDs[1]
		node := plan.Nodes[id300k]
		if node.Op != dag.OpTriple {
			t.Fatalf("300000 Op = %s, want %s", node.Op, dag.OpTriple)
		}
		if node.ParentA != id100k || node.ParentB != -1 {
			t.Errorf("300000 parents = (%d, %d), want (%d, -1)", node.ParentA, node.ParentB, id100k)
		}
	})

	t.Run("DoublingChainToSmall", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{100_000, 100_001})
		if err != nil {
			t.Fatalf("BuildPlan failed: %v", err)
		}
		// Walk parents from 100_000 down to a SMALL node <= 93.
		cur := plan.Nodes[plan.TargetNodeIDs[0]]
		seenDouble := false
		seenDoubleAdd1 := false
		for cur.Op != dag.OpSmall {
			switch cur.Op {
			case dag.OpDouble:
				seenDouble = true
				parent := plan.Nodes[cur.ParentA]
				if parent.N*2 != cur.N {
					t.Fatalf("OpDouble mismatch: parent=%d child=%d", parent.N, cur.N)
				}
			case dag.OpDoubleAdd1:
				seenDoubleAdd1 = true
				parent := plan.Nodes[cur.ParentA]
				if parent.N*2+1 != cur.N {
					t.Fatalf("OpDoubleAdd1 mismatch: parent=%d child=%d", parent.N, cur.N)
				}
			default:
				t.Fatalf("unexpected op %s in single-chain ancestor walk for 100000", cur.Op)
			}
			cur = plan.Nodes[cur.ParentA]
		}
		if cur.N > dag.SmallThreshold {
			t.Errorf("chain root N=%d > SmallThreshold=%d", cur.N, dag.SmallThreshold)
		}
		if !seenDouble || !seenDoubleAdd1 {
			t.Errorf("expected both DOUBLE and DOUBLE_ADD1 in chain for 100000 (double=%v doubleAdd1=%v)",
				seenDouble, seenDoubleAdd1)
		}
	})

	t.Run("MaxSupportedIndexAllowed", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{dag.MaxSupportedIndex})
		if err != nil {
			t.Fatalf("BuildPlan(MaxSupportedIndex) failed: %v", err)
		}
		targetNode := plan.Nodes[plan.TargetNodeIDs[0]]
		if targetNode.N != dag.MaxSupportedIndex {
			t.Errorf("target N = %d, want %d", targetNode.N, dag.MaxSupportedIndex)
		}
	})

	t.Run("SharedAncestorReuse", func(t *testing.T) {
		t.Parallel()
		plan, err := dag.BuildPlan([]uint64{100_000, 200_000, 200_001})
		if err != nil {
			t.Fatalf("BuildPlan failed: %v", err)
		}
		id100k := plan.TargetNodeIDs[0]
		id200k := plan.TargetNodeIDs[1]
		if plan.Nodes[id200k].Op != dag.OpDouble || plan.Nodes[id200k].ParentA != id100k {
			t.Errorf("200000 node = %+v, want DOUBLE from %d", plan.Nodes[id200k], id100k)
		}
	})
}

func TestBuildPlanLivenessAndFreeParents(t *testing.T) {
	t.Parallel()

	targets := []uint64{10, 93, 94, 100_000, 100_005, 300_000}
	plan, err := dag.BuildPlan(targets)
	if err != nil {
		t.Fatalf("BuildPlan failed: %v", err)
	}

	isTarget := make(map[int]bool, len(plan.TargetNodeIDs))
	for _, id := range plan.TargetNodeIDs {
		isTarget[id] = true
	}

	live := make(map[int]bool, len(plan.Nodes))
	freed := make(map[int]bool, len(plan.Nodes))
	simPeak := 0

	for _, node := range plan.Nodes {
		if node.ParentA >= 0 {
			if !live[node.ParentA] {
				t.Fatalf("node %d (N=%d) reads ParentA=%d which is not live (freed=%v)",
					node.ID, node.N, node.ParentA, freed[node.ParentA])
			}
		}
		if node.ParentB >= 0 {
			if !live[node.ParentB] {
				t.Fatalf("node %d (N=%d) reads ParentB=%d which is not live (freed=%v)",
					node.ID, node.N, node.ParentB, freed[node.ParentB])
			}
		}

		live[node.ID] = true
		if len(live) > simPeak {
			simPeak = len(live)
		}

		for _, fp := range node.FreeParents {
			if isTarget[fp] {
				t.Errorf("target node %d was freed in FreeParents of node %d", fp, node.ID)
			}
			if !live[fp] {
				t.Errorf("node %d attempts to free non-live parent %d", node.ID, fp)
			}
			if freed[fp] {
				t.Errorf("node %d double-frees parent %d", node.ID, fp)
			}
			delete(live, fp)
			freed[fp] = true
		}
	}

	for _, node := range plan.Nodes {
		if isTarget[node.ID] {
			if !live[node.ID] {
				t.Errorf("target node %d (N=%d) should remain live at end of plan", node.ID, node.N)
			}
		} else {
			if live[node.ID] || !freed[node.ID] {
				t.Errorf("non-target intermediate node %d (N=%d) was not freed (live=%v freed=%v)",
					node.ID, node.N, live[node.ID], freed[node.ID])
			}
		}
	}

	if simPeak != plan.PeakLiveNodes {
		t.Errorf("simulated peak live nodes = %d, want plan.PeakLiveNodes = %d", simPeak, plan.PeakLiveNodes)
	}
}
