package fibonacci

import (
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// TestReleaseMatrixState_Oversize guards the anti-pinning branch of
// releaseMatrixState / matrixStateOversized (matrix_types.go), which the
// existing pool tests never reach because they only release freshly-Reset
// states (audit F-006). It mirrors TestReleaseState_OverLimit_AliasesCleared on
// the matrix side: a naive regression (inverting the oversize check or dropping
// a group helper) would otherwise pass the whole suite. matrixState carries no
// alias invariant (results are deep-copied via matrix.Set), so this is a pure
// coverage guard with no memory hazard.
func TestReleaseMatrixState_Oversize(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		element func(s *matrixState) *big.Int
	}{
		{"strassen_product_p1", func(s *matrixState) *big.Int { return s.p1 }},
		{"strassen_sum_s1", func(s *matrixState) *big.Int { return s.s1 }},
		{"scratch_t1", func(s *matrixState) *big.Int { return s.t1 }},
		{"matrix_element_res_a", func(s *matrixState) *big.Int { return s.res.a }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := acquireMatrixState()
			s.fftBump = bigfft.AcquireBumpAllocator(64)
			z := tc.element(s)
			z.SetBit(z, MaxPooledBitLen+1, 1)
			if !checkLimit(z) {
				t.Fatalf("precondition: inflated %s (BitLen=%d) not over MaxPooledBitLen=%d",
					tc.name, z.BitLen(), MaxPooledBitLen)
			}
			if !matrixStateOversized(s) {
				t.Fatalf("expected matrixStateOversized=true after inflating %s", tc.name)
			}
			// Exercise the early-return (no Put) branch; must release fftBump and not panic.
			releaseMatrixState(s)
			if s.fftBump != nil {
				t.Errorf("expected fftBump to be released (nil) on oversized matrixState")
			}
		})
	}

	t.Run("nominal_not_oversized", func(t *testing.T) {
		t.Parallel()
		s := acquireMatrixState()
		if matrixStateOversized(s) {
			t.Fatalf("freshly reset state should not be reported oversized")
		}
		releaseMatrixState(s)
	})

	t.Run("nil_safe", func(t *testing.T) {
		t.Parallel()
		releaseMatrixState(nil)
	})
}

// TestMatrixState_ResetClearsNegativeTemporaries verifies that
// (*matrixState).Reset clears stale negative values left in scratch
// temporaries by prior Strassen/general matrix operations while preserving
// their backing word slice capacities. Without this, reusing a pooled state
// leaves negative temporaries where math/big.(*Int).SetBit(z, bit, 1) is a
// two's-complement no-op (surfaced under -shuffle=on on
// TestReleaseMatrixState_Oversize).
func TestMatrixState_ResetClearsNegativeTemporaries(t *testing.T) {
	t.Parallel()

	s := matrixStatePool.New().(*matrixState)
	// Multi-word negative value so backing []big.Word capacity is non-zero.
	negVal := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 256))

	temporaries := []struct {
		name string
		z    *big.Int
	}{
		{"tempMatrix.a", s.tempMatrix.a},
		{"tempMatrix.b", s.tempMatrix.b},
		{"tempMatrix.c", s.tempMatrix.c},
		{"tempMatrix.d", s.tempMatrix.d},
		{"p1", s.p1}, {"p2", s.p2}, {"p3", s.p3}, {"p4", s.p4},
		{"p5", s.p5}, {"p6", s.p6}, {"p7", s.p7},
		{"s1", s.s1}, {"s2", s.s2}, {"s3", s.s3}, {"s4", s.s4},
		{"s5", s.s5}, {"s6", s.s6}, {"s7", s.s7}, {"s8", s.s8},
		{"t1", s.t1}, {"t2", s.t2}, {"t3", s.t3}, {"t4", s.t4}, {"t5", s.t5},
	}

	prevCaps := make([]int, len(temporaries))
	for i, field := range temporaries {
		field.z.Set(negVal)
		prevCaps[i] = cap(field.z.Bits())
		if prevCaps[i] == 0 {
			t.Fatalf("setup: %s backing cap = 0, want > 0", field.name)
		}
	}

	s.Reset()

	if s.res.a.Cmp(big.NewInt(1)) != 0 || s.res.b.Sign() != 0 ||
		s.res.c.Sign() != 0 || s.res.d.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("Reset did not restore res to identity: [%v %v; %v %v]",
			s.res.a, s.res.b, s.res.c, s.res.d)
	}
	if s.p.a.Cmp(big.NewInt(1)) != 0 || s.p.b.Cmp(big.NewInt(1)) != 0 ||
		s.p.c.Cmp(big.NewInt(1)) != 0 || s.p.d.Sign() != 0 {
		t.Fatalf("Reset did not restore p to base Q: [%v %v; %v %v]",
			s.p.a, s.p.b, s.p.c, s.p.d)
	}

	for i, field := range temporaries {
		if field.z.Sign() != 0 {
			t.Errorf("Reset left %s non-zero (Sign=%d, BitLen=%d)",
				field.name, field.z.Sign(), field.z.BitLen())
		}
		if gotCap := cap(field.z.Bits()); gotCap < prevCaps[i] {
			t.Errorf("Reset dropped %s backing capacity: got %d, want >= %d",
				field.name, gotCap, prevCaps[i])
		}
	}

	// Confirm SetBit past MaxPooledBitLen succeeds on a previously-negative slot.
	s.p1.SetBit(s.p1, MaxPooledBitLen+1, 1)
	if !checkLimit(s.p1) {
		t.Fatalf("SetBit after Reset failed to inflate p1: BitLen=%d, want > %d",
			s.p1.BitLen(), MaxPooledBitLen)
	}
}

// TestReleaseMatrixState_ReslicedOversizedBumpReleased verifies that
// releaseMatrixState evicts s.fftBump based on backing Cap() rather than
// resliced Remaining() so a Tier-3 16M-word backing slice resliced to <= 4M
// words is never retained on a pooled matrixState (ANOM-04).
//
// Deliberately non-parallel so Tier-3 sync.Pool reuse stays deterministic and
// reading s.fftBump after releaseMatrixState cannot race with parallel tests.
func TestReleaseMatrixState_ReslicedOversizedBumpReleased(t *testing.T) {
	s := matrixStatePool.New().(*matrixState)
	s.Reset()
	s.fftBump = acquireReslicedOversizedBump(t, 1_100_000, maxCachedArenaWords+1024)

	releaseMatrixState(s)

	if s.fftBump != nil {
		t.Error("expected resliced oversized-Cap fftBump to be released (nil) by releaseMatrixState")
	}
}
