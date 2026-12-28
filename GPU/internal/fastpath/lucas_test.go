package fastpath

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func TestComputeSingleLucasAndPairAllParities(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	cases := []struct {
		n      uint64
		bitlen uint64
		limbs  uint64
		sci    string
		regime string
	}{
		{0, 2, 1, "2.000000e+00", "R0"},
		{1, 1, 1, "1.000000e+00", "R0"},
		{2, 2, 1, "3.000000e+00", "R0"},
		{10, 7, 1, "1.230000e+02", "R0"},
		{92, 64, 1, "1.686021e+19", "R0"},
		{93, 65, 2, "2.728039e+19", "R1"},
		{1000, 695, 11, "9.719418e+208", "R1"},
		{1001, 695, 11, "1.572635e+209", "R1"},
		{1002, 696, 11, "2.544577e+209", "R1"},
		{1003, 697, 11, "4.117211e+209", "R1"},
	}

	for _, tc := range cases {
		for _, seq := range []string{"lucas", "pair"} {
			var buf bytes.Buffer
			progressCalls := 0
			res, err := ComputeSingle(ctx, tc.n, Options{
				Sequence:     seq,
				EmitV11Stats: true,
				WriteFIBC:    &buf,
				OnProgress: func(string, uint64, uint64, uint64) {
					progressCalls++
				},
			})
			if err != nil {
				t.Fatalf("ComputeSingle(%d, %s) failed: %v", tc.n, seq, err)
			}
			if res.Sequence != seq || res.Regime != tc.regime || res.LucasBitlen != tc.bitlen ||
				res.LucasLimbs != tc.limbs || res.LucasSci != tc.sci {
				t.Errorf("N=%d seq=%s mismatch: got %+v", tc.n, seq, res)
			}
			if progressCalls == 0 {
				t.Errorf("N=%d seq=%s expected OnProgress callback", tc.n, seq)
			}

			// Verify TitanCert v1.2 strict JSON serialization and round-trip.
			raw, err := json.Marshal(res.Certificate)
			if err != nil {
				t.Fatalf("marshal v1.2 cert: %v", err)
			}
			if _, err := oracle.VerifyCertJSON(raw, oracle.VerifyCertOptions{}); err != nil {
				t.Fatalf("VerifyCertJSON(%d, %s) failed: %v", tc.n, seq, err)
			}

			// Verify written binary frame(s).
			if seq == "lucas" {
				sum, err := fibc.InspectSingleLucasFrame(bytes.NewReader(buf.Bytes()), nil)
				if err != nil || sum.LUCCSHA256 != res.LUCCSHA256 {
					t.Fatalf("InspectSingleLucasFrame(%d): sum=%+v err=%v", tc.n, sum, err)
				}
			} else {
				var frames int
				cnt, err := fibc.InspectMixedFrameStream(bytes.NewReader(buf.Bytes()), nil, func(mf *fibc.MixedFrame) error {
					frames++
					if frames == 1 && (mf.IsLucas || mf.Fib.FIBCSHA256 != res.FIBCSHA256) {
						t.Errorf("pair N=%d frame 1 mismatch", tc.n)
					}
					if frames == 2 && (!mf.IsLucas || mf.Lucas.LUCCSHA256 != res.LUCCSHA256) {
						t.Errorf("pair N=%d frame 2 mismatch", tc.n)
					}
					return nil
				})
				if err != nil || cnt != 2 {
					t.Fatalf("InspectMixedFrameStream(%d): cnt=%d err=%v", tc.n, cnt, err)
				}
			}
		}
	}

	// Invalid sequence and RAM budget rejection.
	if _, err := ComputeSingle(ctx, 10, Options{Sequence: "bad"}); !errors.Is(err, ErrInvalidSequence) {
		t.Errorf("expected ErrInvalidSequence, got %v", err)
	}
	if _, err := ComputeSingle(ctx, 1000, Options{Sequence: "pair", MaxRAMBytes: 1024}); !errors.Is(err, ErrRAMBudgetExceeded) {
		t.Errorf("expected ErrRAMBudgetExceeded, got %v", err)
	}
}

func TestComputeDAGLucasAndPair(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plan := DAGPlan{
		Nodes: []DAGNode{
			{ID: 0, N: 10, Op: DAGOpSmall, ParentA: -1, ParentB: -1},
			{ID: 1, N: 93, Op: DAGOpSmall, ParentA: -1, ParentB: -1},
			{ID: 2, N: 186, Op: DAGOpDouble, ParentA: 1, ParentB: -1},
			{ID: 3, N: 187, Op: DAGOpAddDelta, ParentA: 2, ParentB: -1, Delta: 1},
		},
		TargetNodeIDs: []int{0, 1, 2, 3},
	}

	for _, seq := range []string{"lucas", "pair"} {
		var buf bytes.Buffer
		results, err := ComputeDAG(ctx, plan, Options{Sequence: seq, EmitV11Stats: true, WriteFIBC: &buf})
		if err != nil {
			t.Fatalf("ComputeDAG(%s) failed: %v", seq, err)
		}
		if len(results) != 4 {
			t.Fatalf("expected 4 results, got %d", len(results))
		}
		for _, r := range results {
			single, sErr := ComputeSingle(ctx, r.N, Options{Sequence: seq, EmitV11Stats: true})
			if sErr != nil {
				t.Fatalf("ComputeSingle(%d, %s): %v", r.N, seq, sErr)
			}
			if r.LUCCSHA256 != single.LUCCSHA256 || r.FIBCSHA256 != single.FIBCSHA256 {
				t.Errorf("DAG vs Single mismatch N=%d seq=%s", r.N, seq)
			}
		}
	}
}
