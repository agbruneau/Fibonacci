package dag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// PlanWireSchemaVersion is the canonical JSON wire schema version for --plan.
const PlanWireSchemaVersion = 1

// PlanWire is the immutable JSON payload passed to workers via --mode dag-list --plan.
type PlanWire struct {
	SchemaVersion       int            `json:"schema_version"`
	PreserveOrder       bool           `json:"preserve_order"`
	RequestedCount      int            `json:"requested_count"`
	TotalBytes          uint64         `json:"total_bytes"`
	TotalBits           uint64         `json:"total_bits"`
	MaxLiveNodes        int            `json:"max_live_nodes"`
	SavingsPct          float64        `json:"savings_pct"`
	BaselineElements    uint64         `json:"baseline_elements"`
	TotalElements       uint64         `json:"total_elements"`
	BaselineButterflies uint64         `json:"baseline_butterflies"`
	TotalButterflies    uint64         `json:"total_butterflies"`
	Nodes               []PlanWireNode `json:"nodes"`
	OutputItems         []ItemOffset   `json:"output_items"`
}

// PlanWireNode represents one topologically scheduled operation in PlanWire.
type PlanWireNode struct {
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
}

// ToWire converts a compiled Plan into its canonical PlanWire representation.
func (p Plan) ToWire() PlanWire {
	wireNodes := make([]PlanWireNode, len(p.Nodes))
	for i := range p.Nodes {
		n := &p.Nodes[i]
		wireNodes[i] = PlanWireNode{
			ID:             n.ID,
			N:              n.N,
			Op:             n.Op,
			Parent:         n.Parent,
			Delta:          n.Delta,
			RefCount:       n.RefCount,
			ExpectedBitlen: n.ExpectedBitlen,
			IsTarget:       n.IsTarget,
			TargetSlots:    append([]int(nil), n.TargetSlots...),
			OutOffsets:     append([]uint64(nil), n.OutOffsets...),
		}
	}
	items := make([]ItemOffset, len(p.OutputItems))
	copy(items, p.OutputItems)
	return PlanWire{
		SchemaVersion:       PlanWireSchemaVersion,
		PreserveOrder:       p.PreserveOrder,
		RequestedCount:      len(p.Requested),
		TotalBytes:          p.TotalBytes,
		TotalBits:           p.TotalBits,
		MaxLiveNodes:        p.MaxLiveNodes,
		SavingsPct:          p.SavingsPct,
		BaselineElements:    p.BaselineElements,
		TotalElements:       p.TotalElements,
		BaselineButterflies: p.BaselineButterflies,
		TotalButterflies:    p.TotalButterflies,
		Nodes:               wireNodes,
		OutputItems:         items,
	}
}

// MarshalWire serializes the plan to deterministic compact JSON and returns its
// lowercase 64-hex-character SHA-256 digest.
func (p Plan) MarshalWire() (rawJSON []byte, shaHex string, err error) {
	wire := p.ToWire()
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, "", fmt.Errorf("marshal dag plan wire: %w", err)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// ParseWire decodes a PlanWire JSON payload, computes its SHA-256 hex digest,
// and validates structural invariants (version, topological parents, refcounts).
func ParseWire(raw []byte) (PlanWire, string, error) {
	var wire PlanWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return PlanWire{}, "", fmt.Errorf("parse dag plan wire: %w", err)
	}
	if wire.SchemaVersion != PlanWireSchemaVersion {
		return PlanWire{}, "", fmt.Errorf("unsupported dag plan schema_version %d", wire.SchemaVersion)
	}
	if err := validateWireGraph(wire); err != nil {
		return PlanWire{}, "", err
	}
	sum := sha256.Sum256(raw)
	return wire, hex.EncodeToString(sum[:]), nil
}

func validateWireGraph(wire PlanWire) error {
	for i, n := range wire.Nodes {
		if n.ID != i {
			return fmt.Errorf("dag plan node %d has mismatched id %d", i, n.ID)
		}
		if err := validateWireNodeOp(n); err != nil {
			return err
		}
		if n.RefCount <= 0 {
			return fmt.Errorf("dag plan node %d has non-positive ref_count %d", i, n.RefCount)
		}
		if n.IsTarget && len(n.TargetSlots) == 0 {
			return fmt.Errorf("dag plan target node %d has empty target_slots", i)
		}
	}
	return nil
}

func validateWireNodeOp(n PlanWireNode) error {
	switch n.Op {
	case OpSmall:
		if n.Parent != -1 || n.N > MaxSmallN {
			return fmt.Errorf("invalid SMALL node id=%d n=%d parent=%d", n.ID, n.N, n.Parent)
		}
	case OpDouble, OpDoubleAdd1, OpAddDelta, OpTriple, OpQuintuple:
		if n.Parent < 0 || n.Parent >= n.ID {
			return fmt.Errorf("invalid parent %d for node id=%d op=%s", n.Parent, n.ID, n.Op)
		}
		if n.Op == OpAddDelta && (n.Delta == 0 || n.Delta > MaxAddDelta) {
			return fmt.Errorf("invalid ADD_DELTA delta=%d on node id=%d", n.Delta, n.ID)
		}
	default:
		return fmt.Errorf("unknown dag op %q on node id=%d", n.Op, n.ID)
	}
	return nil
}
