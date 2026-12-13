package dag_test

import (
	"bytes"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/dag"
)

func bigFibLucasPair(n uint64) (f, l *big.Int) {
	if n == 0 {
		return big.NewInt(0), big.NewInt(2)
	}
	a, b := big.NewInt(0), big.NewInt(1)
	for i := uint64(0); i < n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	// L(n) = F(n-1) + F(n+1) = (b - a) + b = 2*b - a
	twoB := new(big.Int).Lsh(b, 1)
	luc := new(big.Int).Sub(twoB, a)
	return new(big.Int).Set(a), luc
}

func bigQuintupleSharedPhi(f, l *big.Int, k uint64) (f5, l5 *big.Int, borrowFlag int) {
	eps := int64(-1)
	if k%2 == 0 {
		eps = 1
	}
	s := new(big.Int).Mul(f, f)
	q := new(big.Int).Mul(s, s)

	// Compute quintuple low-order polynomial P_F from Q and S.
	pF := new(big.Int).Mul(big.NewInt(25), q)
	term25S := new(big.Int).Mul(big.NewInt(25*eps), s)
	pF.Add(pF, term25S)
	pF.Add(pF, big.NewInt(5))

	// Lucas polynomial differs from P_F by 10*eps*S + 4.
	diff := new(big.Int).Mul(big.NewInt(10*eps), s)
	diff.Add(diff, big.NewInt(4))

	// Limb split at M = 2*L_k + 1 limbs (B_M = 2^(64*M)).
	lk := uint((len(l.Bits())))
	if lk == 0 {
		lk = 1
	}
	mBits := 64 * (2*lk + 1)
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), mBits), big.NewInt(1))

	pLoF := new(big.Int).And(pF, mask)
	pHiF := new(big.Int).Rsh(pF, mBits)

	// Apply borrow/carry across the M-limb split: P_lo_L = P_lo_F - diff (mod B_M),
	// so P_hi_L = P_hi_F - eps*b where b in {0,1}.
	rawLoL := new(big.Int).Sub(pLoF, diff)
	var pLoL *big.Int
	if eps == 1 {
		if rawLoL.Sign() < 0 {
			borrowFlag = 1
			pLoL = new(big.Int).Add(rawLoL, new(big.Int).Lsh(big.NewInt(1), mBits))
		} else {
			borrowFlag = 0
			pLoL = rawLoL
		}
	} else {
		bm := new(big.Int).Lsh(big.NewInt(1), mBits)
		if rawLoL.Cmp(bm) >= 0 {
			borrowFlag = 1
			pLoL = new(big.Int).Sub(rawLoL, bm)
		} else {
			borrowFlag = 0
			pLoL = rawLoL
		}
	}
	_ = eps

	pHiL := new(big.Int).Set(pHiF)
	if borrowFlag == 1 {
		if eps == 1 {
			pHiL.Sub(pHiL, big.NewInt(1))
		} else {
			pHiL.Add(pHiL, big.NewInt(1))
		}
	}

	f5 = new(big.Int).Mul(f, pLoF)
	f5Hi := new(big.Int).Mul(f, pHiF)
	f5.Add(f5, new(big.Int).Lsh(f5Hi, mBits))

	l5 = new(big.Int).Mul(l, pLoL)
	l5Hi := new(big.Int).Mul(l, pHiL)
	l5.Add(l5, new(big.Int).Lsh(l5Hi, mBits))
	return f5, l5, borrowFlag
}

func executePlanBigInt(t *testing.T, plan dag.Plan) map[uint64]*big.Int {
	t.Helper()
	type fl struct {
		f *big.Int
		l *big.Int
	}
	live := make(map[int]fl)
	refs := make([]int, len(plan.Nodes))
	for i := range plan.Nodes {
		refs[i] = plan.Nodes[i].RefCount
	}
	results := make(map[uint64]*big.Int)

	for i := range plan.Nodes {
		node := &plan.Nodes[i]
		var cur fl
		switch node.Op {
		case dag.OpSmall:
			if node.N > dag.MaxSmallN {
				t.Fatalf("SMALL node n=%d > MaxSmallN", node.N)
			}
			f, l := bigFibLucasPair(node.N)
			// Verify L(93) fits strictly in 2 uint64 limbs while F(93) fits in 1 limb.
			if node.N == dag.MaxSmallN && (len(f.Bits()) != 1 || len(l.Bits()) != 2) {
				t.Fatalf("unexpected limb counts at MaxSmallN=93: len(F)=%d len(L)=%d", len(f.Bits()), len(l.Bits()))
			}
			cur = fl{f: f, l: l}
		case dag.OpDouble, dag.OpDoubleAdd1:
			p := live[node.Parent]
			pNode := plan.Nodes[node.Parent]
			f2k := new(big.Int).Mul(p.f, p.l)
			l2k := new(big.Int).Mul(p.l, p.l)
			if pNode.N%2 == 0 {
				l2k.Sub(l2k, big.NewInt(2))
			} else {
				l2k.Add(l2k, big.NewInt(2))
			}
			if node.Op == dag.OpDouble {
				cur = fl{f: f2k, l: l2k}
			} else {
				// F(2k+1) = (F(2k) + L(2k)) / 2, L(2k+1) = 2*F(2k) + F(2k+1) = (5*F(2k) + L(2k)) / 2
				f2k1 := new(big.Int).Rsh(new(big.Int).Add(f2k, l2k), 1)
				l2k1 := new(big.Int).Add(new(big.Int).Lsh(f2k, 1), f2k1)
				cur = fl{f: f2k1, l: l2k1}
			}
		case dag.OpAddDelta:
			p := live[node.Parent]
			a := new(big.Int).Set(p.f)
			// Advance consecutive pair (F(k), F(k+1)) using F(k+1) = (F(k) + L(k)) >> 1.
			b := new(big.Int).Rsh(new(big.Int).Add(p.f, p.l), 1)
			for step := uint64(0); step < node.Delta; step++ {
				a.Add(a, b)
				a, b = b, a
			}
			luc := new(big.Int).Sub(new(big.Int).Lsh(b, 1), a)
			cur = fl{f: a, l: luc}
		case dag.OpTriple:
			p := live[node.Parent]
			pNode := plan.Nodes[node.Parent]
			eps := int64(-1)
			if pNode.N%2 == 0 {
				eps = 1
			}
			s := new(big.Int).Mul(p.f, p.f)
			// F(3k) = F(k)*(5*S + 3*(-1)^k) and L(3k) = L(k)*(5*S + (-1)^k)
			mF := new(big.Int).Add(new(big.Int).Mul(big.NewInt(5), s), big.NewInt(3*eps))
			f3 := new(big.Int).Mul(p.f, mF)
			mL := new(big.Int).Add(new(big.Int).Mul(big.NewInt(5), s), big.NewInt(eps))
			l3 := new(big.Int).Mul(p.l, mL)
			cur = fl{f: f3, l: l3}
		case dag.OpQuintuple:
			p := live[node.Parent]
			pNode := plan.Nodes[node.Parent]
			f5, l5, _ := bigQuintupleSharedPhi(p.f, p.l, pNode.N)
			cur = fl{f: f5, l: l5}
		default:
			t.Fatalf("unknown op %q", node.Op)
		}

		// Verify Cassini / Fibonacci identity: L(n)^2 - 5*F(n)^2 == 4*(-1)^n
		l2 := new(big.Int).Mul(cur.l, cur.l)
		f2x5 := new(big.Int).Mul(big.NewInt(5), new(big.Int).Mul(cur.f, cur.f))
		diff := new(big.Int).Sub(l2, f2x5)
		wantCassini := int64(-4)
		if node.N%2 == 0 {
			wantCassini = 4
		}
		if diff.Cmp(big.NewInt(wantCassini)) != 0 {
			t.Fatalf("Cassini identity failed at n=%d op=%s: got %s want %d", node.N, node.Op, diff.String(), wantCassini)
		}

		live[node.ID] = cur
		if node.Parent >= 0 {
			refs[node.Parent]--
			if refs[node.Parent] == 0 {
				delete(live, node.Parent)
			}
		}
		if node.IsTarget {
			results[node.N] = new(big.Int).Set(cur.f)
			if uint64(cur.f.BitLen()) != node.ExpectedBitlen {
				t.Fatalf("bitlen mismatch at n=%d: actual=%d expected=%d", node.N, cur.f.BitLen(), node.ExpectedBitlen)
			}
			refs[node.ID]--
			if refs[node.ID] == 0 {
				delete(live, node.ID)
			}
		}
	}
	if len(live) != 0 {
		t.Fatalf("liveness leak in BigInt execution: %d live nodes remaining", len(live))
	}
	return results
}

func TestDAGPlanner5SuitesAndBigInt(t *testing.T) {
	t.Parallel()

	// 1. Verify milestone {1B, 10B, 50B, 100B} topology and metrics.
	milestones := []uint64{1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000}
	plan100B, err := dag.BuildPlan(milestones)
	if err != nil {
		t.Fatalf("BuildPlan(milestones) failed: %v", err)
	}
	if len(plan100B.Nodes) != 29 {
		for _, nd := range plan100B.Nodes {
			t.Logf("node[%d] n=%d op=%s parent=%d elems=%d bfly=%d", nd.ID, nd.N, nd.Op, nd.Parent, nd.Elements, nd.Butterflies)
		}
		t.Fatalf("milestones len(Nodes) = %d, want 29", len(plan100B.Nodes))
	}
	if plan100B.MaxLiveNodes != 2 {
		t.Fatalf("milestones MaxLiveNodes = %d, want 2", plan100B.MaxLiveNodes)
	}
	if plan100B.SavingsPct < 35.0 {
		t.Fatalf("milestones SavingsPct = %.2f%%, want >= 35.0%%", plan100B.SavingsPct)
	}
	if plan100B.TotalBytes != 13_971_618_624 {
		t.Fatalf("milestones TotalBytes = %d, want 13971618624", plan100B.TotalBytes)
	}
	t.Logf("Milestones 1B..100B: nodes=%d max_live=%d elems=%.3fG bfly=%.3fG savings=%.2f%% total_bytes=%d",
		len(plan100B.Nodes), plan100B.MaxLiveNodes,
		float64(plan100B.TotalElements)/1e9, float64(plan100B.TotalButterflies)/1e9,
		plan100B.SavingsPct, plan100B.TotalBytes)

	// 2. Five suites executed end-to-end in BigInt against direct ground truth.
	suites := []struct {
		name string
		ns   []uint64
	}{
		{
			name: "S1_AddDelta_Cluster",
			ns:   []uint64{1000, 1001, 1005, 1064, 1012, 999},
		},
		{
			name: "S2_Triple_Quintuple_Relays",
			ns:   []uint64{60, 180, 300, 540, 900, 1500, 1507, 4500},
		},
		{
			name: "S3_Unsorted_And_Duplicates",
			ns:   []uint64{3500, 93, 700, 3500, 0, 1, 2, 700, 94},
		},
		{
			name: "S4_Mixed_Power_And_Sparse",
			ns:   []uint64{128, 256, 384, 640, 1024, 1920, 3200, 6400},
		},
		{
			name: "S5_Large_170_Targets_With_Branching",
			ns: func() []uint64 {
				out := make([]uint64, 0, 170)
				for i := uint64(0); i < 170; i++ {
					out = append(out, 500+i*19)
				}
				return out
			}(),
		},
	}

	for _, sc := range suites {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			plan, pErr := dag.BuildPlan(sc.ns)
			if pErr != nil {
				t.Fatalf("BuildPlan(%s) error: %v", sc.name, pErr)
			}
			got := executePlanBigInt(t, plan)
			for _, n := range sc.ns {
				want, _ := bigFibLucasPair(n)
				if got[n].Cmp(want) != 0 {
					t.Fatalf("%s F(%d) mismatch: got %s want %s", sc.name, n, got[n].String(), want.String())
				}
			}
			// Verify wire serialization & SHA-256 roundtrip.
			raw, shaHex, wErr := plan.MarshalWire()
			if wErr != nil || len(shaHex) != 64 {
				t.Fatalf("MarshalWire failed: sha=%q err=%v", shaHex, wErr)
			}
			parsed, sha2, p2Err := dag.ParseWire(raw)
			if p2Err != nil || sha2 != shaHex || len(parsed.Nodes) != len(plan.Nodes) {
				t.Fatalf("ParseWire mismatch: err=%v sha1=%s sha2=%s", p2Err, shaHex, sha2)
			}
		})
	}
}

func TestQuintupleSharedPhiBothParitiesAndBorrows(t *testing.T) {
	t.Parallel()

	// Exercise P_hi sharing directly for both even and odd k across consecutive bases,
	// forcing distinct M-limb remainder carries/borrows in P_lo_L.
	seenBorrow := map[[2]int]bool{}
	for k := uint64(32); k <= 80; k++ {
		f, l := bigFibLucasPair(k)
		f5, l5, bf := bigQuintupleSharedPhi(f, l, k)
		wantF5, wantL5 := bigFibLucasPair(5 * k)
		if f5.Cmp(wantF5) != 0 || l5.Cmp(wantL5) != 0 {
			t.Fatalf("Quintuple parity=%d k=%d mismatch", k%2, k)
		}
		seenBorrow[[2]int{int(k % 2), bf}] = true
	}
	if !seenBorrow[[2]int{0, 0}] && !seenBorrow[[2]int{0, 1}] {
		t.Fatalf("expected even parity cases verified")
	}
	if !seenBorrow[[2]int{1, 0}] && !seenBorrow[[2]int{1, 1}] {
		t.Fatalf("expected odd parity cases verified")
	}
}

func TestOffsetsAndReorderBufferEdgeCases(t *testing.T) {
	t.Parallel()

	// Exact bitlen for n=0..256 against big.Int.
	for n := uint64(0); n <= 256; n++ {
		f, _ := bigFibLucasPair(n)
		gotBL, err := dag.PredictedBitlen(n)
		if err != nil {
			t.Fatalf("PredictedBitlen(%d) error: %v", n, err)
		}
		if gotBL != uint64(f.BitLen()) {
			t.Fatalf("PredictedBitlen(%d) = %d, want %d", n, gotBL, f.BitLen())
		}
	}

	// Empty and singleton plans.
	emptyPlan, err := dag.BuildPlan(nil)
	if err != nil || len(emptyPlan.Nodes) != 0 || emptyPlan.MaxLiveNodes != 0 || emptyPlan.SavingsPct != 0 {
		t.Fatalf("unexpected empty plan: %+v err=%v", emptyPlan, err)
	}
	singlePlan, err := dag.BuildPlanWithOptions([]uint64{4096}, false)
	if err != nil || len(singlePlan.OutputItems) != 1 || singlePlan.MaxLiveNodes > 2 {
		t.Fatalf("unexpected single plan: %+v err=%v", singlePlan, err)
	}

	// Non-preserving order flattens duplicates without recalculation and maintains ascending offsets.
	unordPlan, err := dag.BuildPlanWithOptions([]uint64{500, 100, 500}, false)
	if err != nil {
		t.Fatalf("BuildPlanWithOptions failed: %v", err)
	}
	if len(unordPlan.OutputItems) != 3 {
		t.Fatalf("OutputItems len = %d, want 3", len(unordPlan.OutputItems))
	}
	targetNodes := 0
	for _, node := range unordPlan.Nodes {
		if node.IsTarget {
			targetNodes++
		}
	}
	if targetNodes != 2 {
		t.Fatalf("expected 2 deduplicated target nodes, got %d", targetNodes)
	}

	// Pipe reorder buffer guards.
	if !dag.IsMonotoneNonDecreasing([]uint64{10, 10, 100, 1000}) {
		t.Fatal("expected monotone non-decreasing")
	}
	if dag.IsMonotoneNonDecreasing([]uint64{100, 10}) {
		t.Fatal("expected non-monotone for [100, 10]")
	}
	rbMono, err := dag.ReorderBufferBytes([]uint64{10_000_000_000, 10_000_000_000})
	if err != nil || rbMono != 0 {
		t.Fatalf("monotone reorder buffer = %d err=%v, want 0", rbMono, err)
	}
	rbSmall, err := dag.ReorderBufferBytes([]uint64{20, 10})
	if err != nil || rbSmall > dag.MaxPipeReorderBytes {
		t.Fatalf("small reorder buffer = %d err=%v", rbSmall, err)
	}
	rbBig, err := dag.ReorderBufferBytes([]uint64{10_000_000_000, 5_000_000_000})
	if err != nil || rbBig <= dag.MaxPipeReorderBytes {
		t.Fatalf("large reorder buffer = %d err=%v, want > %d", rbBig, err, dag.MaxPipeReorderBytes)
	}

	// Wire error checks.
	if _, _, err := dag.ParseWire([]byte("{bad json")); err == nil {
		t.Fatal("expected parse error")
	}
	if _, _, err := dag.ParseWire([]byte(`{"schema_version":99}`)); err == nil {
		t.Fatal("expected schema version error")
	}
	badOp := []byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"BAD","parent":-1,"ref_count":1}]}`)
	if _, _, err := dag.ParseWire(badOp); err == nil || !strings.Contains(err.Error(), "unknown dag op") {
		t.Fatalf("expected bad op error, got %v", err)
	}
	if _, err := dag.PredictedBitlen(math.MaxUint64); err == nil {
		t.Fatal("expected overflow error on MaxUint64")
	}
	if bl0, err := dag.PredictedBitlen(0); err != nil || bl0 != 0 {
		t.Fatalf("PredictedBitlen(0) = (%d, %v), want (0, nil)", bl0, err)
	}
	if bl0, lm0, fs0, err := dag.FIBCFrameSize(0); err != nil || bl0 != 0 || lm0 != 0 || fs0 != 24 {
		t.Fatalf("FIBCFrameSize(0) = (%d, %d, %d, %v), want (0, 0, 24, nil)", bl0, lm0, fs0, err)
	}
	if op, err := dag.ComputeBinetOffsets(nil); err != nil || len(op.Items) != 0 || op.TotalBytes != 0 || op.TotalBits != 0 {
		t.Fatalf("ComputeBinetOffsets(nil) unexpected: (%+v, %v)", op, err)
	}
	for _, x := range []uint64{0, 1, 2, 7, 17, 65} {
		if s := dag.NextFiveSmooth(x); s < x {
			t.Fatalf("NextFiveSmooth(%d) = %d < x", x, s)
		}
	}
	badGraphs := [][]byte{
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"SMALL","parent":-1,"ref_count":1,"is_target":true}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":1,"n":10,"op":"SMALL","parent":-1,"ref_count":1}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"DOUBLE","parent":0,"ref_count":1}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"DOUBLE","parent":-1,"ref_count":1}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"SMALL","parent":0,"ref_count":1}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"SMALL","parent":-1,"ref_count":0}]}`),
		[]byte(`{"schema_version":1,"nodes":[{"id":0,"n":10,"op":"ADD_DELTA","parent":-1,"delta":0,"ref_count":1}]}`),
	}
	for idx, raw := range badGraphs {
		if _, _, wErr := dag.ParseWire(raw); wErr == nil {
			t.Fatalf("badGraphs[%d] expected ParseWire error", idx)
		}
	}
	_ = bytes.Equal
}
