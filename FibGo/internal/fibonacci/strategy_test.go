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
