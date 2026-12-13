package dag

import (
	"fmt"
	"sort"
)

// scheduleDAGLiveness orders forest nodes using bottom-up Sethi-Ullman child
// sorting (smallest subtree peak first, largest subtree last) and simulates exact
// reference-counted liveness to verify zero leaks and record MaxLiveNodes.
func scheduleDAGLiveness(active []plannedNode) ([]plannedNode, int, error) {
	if len(active) == 0 {
		return nil, 0, nil
	}

	idxByN := make(map[uint64]int, len(active))
	for i, pn := range active {
		idxByN[pn.n] = i
	}

	children := make([][]int, len(active))
	var roots []int
	for i, pn := range active {
		if pn.hasParent {
			pIdx, ok := idxByN[pn.parentN]
			if !ok {
				return nil, 0, fmt.Errorf("missing parent %d for node %d", pn.parentN, pn.n)
			}
			children[pIdx] = append(children[pIdx], i)
		} else {
			roots = append(roots, i)
		}
	}

	peaks := make([]int, len(active))
	treeNodes := make([]int, len(active))
	computeSubtreePeaks(roots, children, active, peaks, treeNodes)

	sort.Slice(roots, func(i, j int) bool {
		return lessSethiUllman(roots[i], roots[j], peaks, treeNodes, active)
	})

	ordered := make([]plannedNode, 0, len(active))
	for _, root := range roots {
		emitSethiUllmanDFS(root, children, active, peaks, treeNodes, &ordered)
	}

	maxLive, err := simulateLiveness(ordered)
	if err != nil {
		return nil, 0, err
	}
	return ordered, maxLive, nil
}

func computeSubtreePeaks(roots []int, children [][]int, active []plannedNode, peaks, treeNodes []int) {
	var dfs func(u int)
	dfs = func(u int) {
		ch := children[u]
		if len(ch) == 0 {
			peaks[u] = 1
			treeNodes[u] = 1
			return
		}
		totalNodes := 1
		for _, c := range ch {
			dfs(c)
			totalNodes += treeNodes[c]
		}
		treeNodes[u] = totalNodes

		sort.Slice(ch, func(i, j int) bool {
			return lessSethiUllman(ch[i], ch[j], peaks, treeNodes, active)
		})

		// Non-last children execute with u pinned in memory (+1 live slot);
		// the last child runs right as u is released upon completing that child.
		best := 2
		for i, c := range ch {
			need := peaks[c]
			if i < len(ch)-1 {
				need++
			}
			if need > best {
				best = need
			}
		}
		peaks[u] = best
	}

	for _, r := range roots {
		dfs(r)
	}
}

func lessSethiUllman(a, b int, peaks, treeNodes []int, active []plannedNode) bool {
	if peaks[a] != peaks[b] {
		return peaks[a] < peaks[b]
	}
	if treeNodes[a] != treeNodes[b] {
		return treeNodes[a] < treeNodes[b]
	}
	return active[a].n < active[b].n
}

func emitSethiUllmanDFS(
	u int,
	children [][]int,
	active []plannedNode,
	peaks []int,
	treeNodes []int,
	ordered *[]plannedNode,
) {
	*ordered = append(*ordered, active[u])
	ch := children[u]
	sort.Slice(ch, func(i, j int) bool {
		return lessSethiUllman(ch[i], ch[j], peaks, treeNodes, active)
	})
	for _, c := range ch {
		emitSethiUllmanDFS(c, children, active, peaks, treeNodes, ordered)
	}
}

func simulateLiveness(ordered []plannedNode) (int, error) {
	idByN := make(map[uint64]int, len(ordered))
	refCnt := make([]int, len(ordered))
	for i, pn := range ordered {
		idByN[pn.n] = i
	}
	for i, pn := range ordered {
		if pn.hasParent {
			pID := idByN[pn.parentN]
			if pID >= i {
				return 0, fmt.Errorf("non-topological schedule: parent %d at %d >= child %d at %d", pn.parentN, pID, pn.n, i)
			}
			refCnt[pID]++
		}
		if pn.isTarget {
			refCnt[i]++
		}
	}

	live := make(map[int]bool, 4)
	maxLive := 0
	for i, pn := range ordered {
		if pn.hasParent && !live[idByN[pn.parentN]] {
			return 0, fmt.Errorf("parent %d not live before node %d", pn.parentN, pn.n)
		}
		live[i] = true
		if len(live) > maxLive {
			maxLive = len(live)
		}
		if pn.hasParent {
			pID := idByN[pn.parentN]
			refCnt[pID]--
			if refCnt[pID] == 0 {
				delete(live, pID)
			}
		}
		if pn.isTarget {
			refCnt[i]--
			if refCnt[i] == 0 {
				delete(live, i)
			}
		}
	}

	if len(live) != 0 {
		return 0, fmt.Errorf("liveness leak: %d nodes still live after schedule completion", len(live))
	}
	return maxLive, nil
}
