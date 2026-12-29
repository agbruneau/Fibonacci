package fibonacci

import (
	"context"
	"math/big"
	"testing"

	"pgregory.net/rapid"
)

// defaultTestOpts returns Options used across all property tests.
func defaultTestOpts() Options {
	return Options{ParallelThreshold: 4096, FFTThreshold: 20000}
}

// calcF is a shorthand that computes F(n) with the given calculator.
func calcF(calc CoreCalculator, n uint64) (*big.Int, error) {
	return calc.CalculateCore(context.Background(), func(float64) {}, n, defaultTestOpts())
}

// allCalculators returns the three core calculator implementations.
func allCalculators() []CoreCalculator {
	return []CoreCalculator{
		&FastDoublingCalculator{},
		&MatrixExponentiationCalculator{},
		&FFTBasedCalculator{},
	}
}

// TestCassinisIdentity_PropertyBased verifies Cassini's Identity for the
// Fibonacci sequence using property-based testing.
// Cassini's Identity states that for any integer n > 0:
//
//	F(n-1) * F(n+1) - F(n)² = (-1)ⁿ
//
// It is det(Q^n) = det(Q)^n for Q = [[1,1],[1,0]] (Knuth, TAOCP vol. 1,
// §1.2.8 — docs/REFERENCES.md [8]).
func TestCassinisIdentity_PropertyBased(t *testing.T) {
	t.Parallel()

	for _, calculator := range allCalculators() {
		t.Run(calculator.Name(), func(t *testing.T) {
			t.Parallel()
			rapid.Check(t, func(rt *rapid.T) {
				n := rapid.Uint64Range(1, 25000).Draw(rt, "n")

				fnMinus1, err := calcF(calculator, n-1)
				if err != nil {
					rt.Fatalf("Error calculating F(%d-1): %v", n, err)
				}
				fn, err := calcF(calculator, n)
				if err != nil {
					rt.Fatalf("Error calculating F(%d): %v", n, err)
				}
				fnPlus1, err := calcF(calculator, n+1)
				if err != nil {
					rt.Fatalf("Error calculating F(%d+1): %v", n, err)
				}

				// Left side: F(n-1) * F(n+1) - F(n)²
				leftSide := new(big.Int)
				fnSquared := new(big.Int).Mul(fn, fn)
				leftSide.Mul(fnMinus1, fnPlus1).Sub(leftSide, fnSquared)

				// Right side: (-1)ⁿ
				rightSide := big.NewInt(1)
				if n%2 != 0 {
					rightSide.Neg(rightSide)
				}

				if leftSide.Cmp(rightSide) != 0 {
					rt.Fatalf("Cassini identity failed for n=%d: got %v, want %v", n, leftSide, rightSide)
				}
			})
		})
	}
}

// TestRecurrenceRelation_PropertyBased verifies the fundamental recurrence:
//
//	F(n) = F(n-1) + F(n-2)  for n >= 2
//
// This is the defining property of the Fibonacci sequence.
func TestRecurrenceRelation_PropertyBased(t *testing.T) {
	t.Parallel()

	for _, calculator := range allCalculators() {
		t.Run(calculator.Name(), func(t *testing.T) {
			t.Parallel()
			rapid.Check(t, func(rt *rapid.T) {
				n := rapid.Uint64Range(2, 25000).Draw(rt, "n")

				fn, err := calcF(calculator, n)
				if err != nil {
					rt.Fatalf("Error calculating F(%d): %v", n, err)
				}
				fn1, err := calcF(calculator, n-1)
				if err != nil {
					rt.Fatalf("Error calculating F(%d-1): %v", n, err)
				}
				fn2, err := calcF(calculator, n-2)
				if err != nil {
					rt.Fatalf("Error calculating F(%d-2): %v", n, err)
				}

				sum := new(big.Int).Add(fn1, fn2)
				if fn.Cmp(sum) != 0 {
					rt.Fatalf("Recurrence failed for n=%d", n)
				}
			})
		})
	}
}

// TestDoublingIdentity_PropertyBased verifies the doubling identity:
//
//	F(2n) = F(n) * (2*F(n+1) - F(n))
//
// This is the identity at the heart of the Fast Doubling algorithm.
func TestDoublingIdentity_PropertyBased(t *testing.T) {
	t.Parallel()

	for _, calculator := range allCalculators() {
		t.Run(calculator.Name(), func(t *testing.T) {
			t.Parallel()
			rapid.Check(t, func(rt *rapid.T) {
				n := rapid.Uint64Range(1, 12500).Draw(rt, "n")

				fn, err := calcF(calculator, n)
				if err != nil {
					rt.Fatalf("Error calculating F(%d): %v", n, err)
				}
				fn1, err := calcF(calculator, n+1)
				if err != nil {
					rt.Fatalf("Error calculating F(%d+1): %v", n, err)
				}
				f2n, err := calcF(calculator, 2*n)
				if err != nil {
					rt.Fatalf("Error calculating F(2*%d): %v", n, err)
				}

				// F(2n) = F(n) * (2*F(n+1) - F(n))
				twoFn1 := new(big.Int).Lsh(fn1, 1)       // 2*F(n+1)
				twoFn1.Sub(twoFn1, fn)                   // 2*F(n+1) - F(n)
				expected := new(big.Int).Mul(fn, twoFn1) // F(n) * (...)

				if f2n.Cmp(expected) != 0 {
					rt.Fatalf("Doubling identity failed for n=%d", n)
				}
			})
		})
	}
}

// TestGCDIdentity_PropertyBased verifies the GCD identity:
//
//	GCD(F(m), F(n)) = F(GCD(m, n))
//
// This is a deep number-theoretic property of the Fibonacci sequence.
func TestGCDIdentity_PropertyBased(t *testing.T) {
	t.Parallel()

	// Use a single fast calculator since we're testing a mathematical property,
	// not cross-validating implementations.
	calculator := &FastDoublingCalculator{}

	rapid.Check(t, func(rt *rapid.T) {
		m := rapid.Uint64Range(1, 5000).Draw(rt, "m")
		n := rapid.Uint64Range(1, 5000).Draw(rt, "n")

		fm, err := calcF(calculator, m)
		if err != nil {
			rt.Fatalf("Error calculating F(%d): %v", m, err)
		}
		fn, err := calcF(calculator, n)
		if err != nil {
			rt.Fatalf("Error calculating F(%d): %v", n, err)
		}

		// GCD of the two indices
		gcdMN := gcdUint64(m, n)
		fGCD, err := calcF(calculator, gcdMN)
		if err != nil {
			rt.Fatalf("Error calculating F(gcd(%d,%d)=%d): %v", m, n, gcdMN, err)
		}

		// GCD of F(m) and F(n)
		gcdResult := new(big.Int).GCD(nil, nil, fm, fn)

		if gcdResult.Cmp(fGCD) != 0 {
			rt.Fatalf("GCD identity failed for m=%d n=%d", m, n)
		}
	})
}

// gcdUint64 computes the greatest common divisor of a and b.
func gcdUint64(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
