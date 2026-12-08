package fibonacci

import (
	"context"
	"fmt"
	"math/big"
	"testing"
)

// TestAdaptiveStrategy tests the adaptive multiplication strategy.
func TestAdaptiveStrategy(t *testing.T) {
	t.Parallel()
	s := &AdaptiveStrategy{}

	t.Run("Name", func(t *testing.T) {
		t.Parallel()
		name := s.Name()
		if name == "" {
			t.Error("expected non-empty name")
		}
	})

	t.Run("Multiply small numbers", func(t *testing.T) {
		t.Parallel()
		x := big.NewInt(123)
		y := big.NewInt(456)
		opts := Options{FFTThreshold: 1000000}

		result, err := s.Multiply(nil, x, y, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		expected := big.NewInt(0).Mul(x, y)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})

	t.Run("Square small numbers", func(t *testing.T) {
		t.Parallel()
		x := big.NewInt(123)
		opts := Options{FFTThreshold: 1000000}

		result, err := s.Square(nil, x, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		expected := big.NewInt(0).Mul(x, x)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})

	t.Run("Multiply with reusable z", func(t *testing.T) {
		t.Parallel()
		z := new(big.Int)
		x := big.NewInt(100)
		y := big.NewInt(200)
		opts := Options{}

		result, err := s.Multiply(z, x, y, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		if result != z {
			t.Log("Result may differ from z based on implementation")
		}

		expected := big.NewInt(20000)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})
}

// TestFFTOnlyStrategy tests the FFT-only strategy.
func TestFFTOnlyStrategy(t *testing.T) {
	t.Parallel()
	s := &FFTOnlyStrategy{}

	t.Run("Name", func(t *testing.T) {
		t.Parallel()
		name := s.Name()
		if name == "" {
			t.Error("expected non-empty name")
		}
		if name != "FFT-Only" {
			t.Errorf("expected 'FFT-Only', got '%s'", name)
		}
	})

	t.Run("Multiply small numbers", func(t *testing.T) {
		t.Parallel()
		x := big.NewInt(12345)
		y := big.NewInt(67890)
		opts := Options{}

		result, err := s.Multiply(nil, x, y, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		expected := big.NewInt(0).Mul(x, y)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})

	t.Run("Multiply with z reuse", func(t *testing.T) {
		t.Parallel()
		z := big.NewInt(0)
		x := big.NewInt(100)
		y := big.NewInt(200)
		opts := Options{}

		result, err := s.Multiply(z, x, y, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		// z should be reused as the destination when non-nil.
		if z != result {
			t.Log("z was returned (as expected)")
		}

		expected := big.NewInt(20000)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})

	t.Run("Square small number", func(t *testing.T) {
		t.Parallel()
		x := big.NewInt(12345)
		opts := Options{}

		result, err := s.Square(nil, x, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		expected := big.NewInt(0).Mul(x, x)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})

	t.Run("Square with z reuse", func(t *testing.T) {
		t.Parallel()
		z := big.NewInt(0)
		x := big.NewInt(100)
		opts := Options{}

		result, err := s.Square(z, x, opts)
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}

		expected := big.NewInt(10000)
		if result.Cmp(expected) != 0 {
			t.Errorf("expected %s, got %s", expected.String(), result.String())
		}
	})
}

// TestMultiplierInterface verifies that all strategies implement Multiplier.
func TestMultiplierInterface(t *testing.T) {
	t.Parallel()
	var _ Multiplier = &AdaptiveStrategy{}
	var _ Multiplier = &FFTOnlyStrategy{}
}

// TestDoublingStepExecutorInterface verifies that all strategies implement DoublingStepExecutor.
func TestDoublingStepExecutorInterface(t *testing.T) {
	t.Parallel()
	var _ DoublingStepExecutor = &AdaptiveStrategy{}
	var _ DoublingStepExecutor = &FFTOnlyStrategy{}
}

// TestExecuteFinalStep_EvenAndOdd verifies ExecuteFinalStep on both
// AdaptiveStrategy (math/big and bigfft tiers) and FFTOnlyStrategy across even
// (1 multiply) and odd (2 squarings) parities and sequential/parallel modes
// (PERF-08).
func TestExecuteFinalStep_EvenAndOdd(t *testing.T) {
	t.Parallel()

	// Build a large pair (FK, FK1) = (F(5000), F(5001)) (~3471 bits) so both
	// math/big and bigfft paths exercise multi-word arithmetic cleanly.
	fkRef := independentFastDoubling(5000)
	fk1Ref := independentFastDoubling(5001)
	// Expected F(10000) via the even doubling identity and F(10001) via the odd identity.
	wantEven := new(big.Int).Lsh(fk1Ref, 1)
	wantEven.Sub(wantEven, fkRef)
	wantEven.Mul(wantEven, fkRef)
	wantOdd := new(big.Int).Add(
		new(big.Int).Mul(fk1Ref, fk1Ref),
		new(big.Int).Mul(fkRef, fkRef),
	)

	configs := []struct {
		name     string
		strategy DoublingStepExecutor
		opts     Options
	}{
		{
			name:     "Adaptive_MathBig",
			strategy: &AdaptiveStrategy{},
			opts:     Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: 1 << 20},
		},
		{
			name:     "Adaptive_FFT",
			strategy: &AdaptiveStrategy{},
			opts:     Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: 1000},
		},
		{
			name:     "FFTOnly",
			strategy: &FFTOnlyStrategy{},
			opts:     Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold},
		},
	}

	for _, cfg := range configs {
		for _, nOdd := range []bool{false, true} {
			for _, inParallel := range []bool{false, true} {
				label := fmt.Sprintf("%s/odd=%v/parallel=%v", cfg.name, nOdd, inParallel)
				t.Run(label, func(t *testing.T) {
					t.Parallel()
					s := &CalculationState{
						FK: new(big.Int), FK1: new(big.Int),
						T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
					}
					prepareStateForN(s, 10_002)
					defer finalizeStateReleaseTo(s, func(*CalculationState) {})
					s.FK.Set(fkRef)
					s.FK1.Set(fk1Ref)

					if err := cfg.strategy.ExecuteFinalStep(context.Background(), s, nOdd, cfg.opts, inParallel); err != nil {
						t.Fatalf("ExecuteFinalStep(%s) error: %v", label, err)
					}

					want := wantEven
					if nOdd {
						want = wantOdd
					}
					if s.FK.Cmp(want) != 0 {
						t.Errorf("ExecuteFinalStep(%s) mismatch", label)
					}
				})
			}
		}
	}

	// Verify canceled context fails cleanly on both even and odd FFT final steps.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, nOdd := range []bool{false, true} {
		s := &CalculationState{
			FK: new(big.Int).Set(fkRef), FK1: new(big.Int).Set(fk1Ref),
			T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
		}
		if err := (&FFTOnlyStrategy{}).ExecuteFinalStep(canceledCtx, s, nOdd, Options{}, false); err == nil {
			t.Errorf("ExecuteFinalStep(canceled, odd=%v) expected error, got nil", nOdd)
		}
	}
}

// TestTakahashiSteps_EvenOddAndSign verifies Takahashi's 2-squaring interior
// step and 1-multiply final step for both even k (signMinus=false) and odd k
// (signMinus=true), across AdaptiveStrategy (math/big & FFT) and
// FFTOnlyStrategy (PERF-09).
func TestTakahashiSteps_EvenOddAndSign(t *testing.T) {
	t.Parallel()

	pairs := []struct {
		k         uint64
		signMinus bool
	}{
		{5000, false}, // even k -> (-1)^k = +1
		{5001, true},  // odd k  -> (-1)^k = -1
	}

	strategies := []struct {
		name string
		ts   takahashiStepExecutor
		opts Options
	}{
		{"Adaptive_MathBig", &AdaptiveStrategy{}, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: 1 << 20}},
		{"Adaptive_FFT", &AdaptiveStrategy{}, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: 1000}},
		{"FFTOnly", &FFTOnlyStrategy{}, Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold}},
	}

	for _, pair := range pairs {
		aRef := independentFastDoubling(pair.k)
		cRef := independentFastDoubling(pair.k - 1)
		wantEven := independentFastDoubling(2 * pair.k)
		wantOdd := independentFastDoubling(2*pair.k + 1)
		wantA2 := new(big.Int).Mul(aRef, aRef)
		wantC2 := new(big.Int).Mul(cRef, cRef)

		for _, st := range strategies {
			for _, inParallel := range []bool{false, true} {
				label := fmt.Sprintf("%s/k=%d/par=%v", st.name, pair.k, inParallel)
				t.Run("step/"+label, func(t *testing.T) {
					t.Parallel()
					s := &CalculationState{
						FK: new(big.Int), FK1: new(big.Int),
						T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
					}
					prepareStateForN(s, 2*pair.k+2)
					defer finalizeStateReleaseTo(s, func(*CalculationState) {})
					s.FK.Set(aRef)
					s.FK1.Set(cRef)

					if err := st.ts.executeTakahashiStep(context.Background(), s, st.opts, inParallel); err != nil {
						t.Fatalf("executeTakahashiStep(%s) error: %v", label, err)
					}
					if s.T1.Cmp(wantA2) != 0 || s.T2.Cmp(wantC2) != 0 {
						t.Errorf("executeTakahashiStep(%s) produced wrong squares", label)
					}
				})
			}

			for _, nOdd := range []bool{false, true} {
				for _, inParallel := range []bool{false, true} {
					label := fmt.Sprintf("%s/k=%d/odd=%v/par=%v", st.name, pair.k, nOdd, inParallel)
					t.Run("final/"+label, func(t *testing.T) {
						t.Parallel()
						s := &CalculationState{
							FK: new(big.Int), FK1: new(big.Int),
							T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
						}
						prepareStateForN(s, 2*pair.k+2)
						defer finalizeStateReleaseTo(s, func(*CalculationState) {})
						s.FK.Set(aRef)
						s.FK1.Set(cRef)

						if err := st.ts.executeTakahashiFinalStep(context.Background(), s, nOdd, pair.signMinus, st.opts, inParallel); err != nil {
							t.Fatalf("executeTakahashiFinalStep(%s) error: %v", label, err)
						}
						want := wantEven
						if nOdd {
							want = wantOdd
						}
						if s.FK.Cmp(want) != 0 {
							t.Errorf("executeTakahashiFinalStep(%s) mismatch", label)
						}
					})
				}
			}
		}
	}

	// Verify canceled context is respected by both Takahashi step and final FFT paths.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	aRef := independentFastDoubling(5000)
	cRef := independentFastDoubling(4999)
	for _, par := range []bool{false, true} {
		s := &CalculationState{
			FK: new(big.Int).Set(aRef), FK1: new(big.Int).Set(cRef),
			T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
		}
		if err := (&AdaptiveStrategy{}).executeTakahashiStep(canceledCtx, s, Options{FFTThreshold: 1 << 20}, par); err == nil {
			t.Errorf("Adaptive executeTakahashiStep(canceled, par=%v) expected error", par)
		}
		if err := (&FFTOnlyStrategy{}).executeTakahashiStep(canceledCtx, s, Options{}, par); err == nil {
			t.Errorf("FFTOnly executeTakahashiStep(canceled, par=%v) expected error", par)
		}
	}
	for _, nOdd := range []bool{false, true} {
		s := &CalculationState{
			FK: new(big.Int).Set(aRef), FK1: new(big.Int).Set(cRef),
			T1: new(big.Int), T2: new(big.Int), T3: new(big.Int),
		}
		if err := (&FFTOnlyStrategy{}).executeTakahashiFinalStep(canceledCtx, s, nOdd, false, Options{}, false); err == nil {
			t.Errorf("FFTOnly executeTakahashiFinalStep(canceled, odd=%v) expected error", nOdd)
		}
	}
}

// legacyOnlyStrategy wraps a DoublingStepExecutor without exposing the
// internal takahashiStepExecutor extension so tests can exercise the
// DoublingFramework 3-product fallback loop and exported ExecuteStep contract
// directly (PERF-09).
type legacyOnlyStrategy struct {
	inner DoublingStepExecutor
}

func (l *legacyOnlyStrategy) Name() string { return l.inner.Name() }
func (l *legacyOnlyStrategy) Multiply(z, x, y *big.Int, opts Options) (*big.Int, error) {
	return l.inner.Multiply(z, x, y, opts)
}
func (l *legacyOnlyStrategy) Square(z, x *big.Int, opts Options) (*big.Int, error) {
	return l.inner.Square(z, x, opts)
}
func (l *legacyOnlyStrategy) ExecuteStep(ctx context.Context, s *CalculationState, opts Options, inParallel bool) error {
	return l.inner.ExecuteStep(ctx, s, opts, inParallel)
}
func (l *legacyOnlyStrategy) ExecuteFinalStep(ctx context.Context, s *CalculationState, nOdd bool, opts Options, inParallel bool) error {
	return l.inner.ExecuteFinalStep(ctx, s, nOdd, opts, inParallel)
}

// TestDoublingFramework_FallbackStrategy verifies that custom
// DoublingStepExecutor implementations that do not implement the internal
// Takahashi extension still execute accurately through the 3-product doubling
// loop and exported ExecuteStep contract (PERF-09).
func TestDoublingFramework_FallbackStrategy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	opts := Options{ParallelThreshold: 128, FFTThreshold: 10000}

	for _, tc := range []struct {
		name  string
		inner DoublingStepExecutor
		sizes []uint64
	}{
		{"Adaptive", &AdaptiveStrategy{}, []uint64{0, 1, 50, 93, 94, 95, 500, 5000, 5001, 20_000, 20_001}},
		{"FFTOnly", &FFTOnlyStrategy{}, []uint64{100, 1000, 1001}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fw := NewDoublingFramework(&legacyOnlyStrategy{inner: tc.inner})
			for _, n := range tc.sizes {
				s := AcquireStateForN(n)
				raw, err := fw.ExecuteDoublingLoop(ctx, noopReporter, n, opts, s, true)
				if err != nil {
					ReleaseState(s)
					t.Fatalf("%s fallback ExecuteDoublingLoop(%d) error: %v", tc.name, n, err)
				}
				got := ReleaseStateWithResult(s, raw)
				want := independentFastDoubling(n)
				if got.Cmp(want) != 0 {
					t.Errorf("%s fallback ExecuteDoublingLoop(%d) mismatch", tc.name, n)
				}
			}

			// Verify cancellation on the fallback loop.
			cctx, cancel := context.WithCancel(ctx)
			cancel()
			s := AcquireStateForN(1000)
			defer ReleaseState(s)
			if _, err := fw.ExecuteDoublingLoop(cctx, noopReporter, 1000, opts, s, false); err == nil {
				t.Errorf("%s fallback ExecuteDoublingLoop(canceled) expected error", tc.name)
			}
		})
	}
}
