package bigfft

import "math/big"

// Word is an alias for big.Word, representing a single digit in arbitrary-precision arithmetic.
type Word = big.Word

// AddVV computes z = x + y element-wise and returns the carry.
// Delegates to addVV (arith_amd64.s on amd64, arith_purego.go elsewhere or under -tags purego).
// Test-only wrapper: production code calls addVV directly.
func AddVV(z, x, y []big.Word) big.Word {
	if len(z) == 0 {
		return 0
	}
	return addVV(z, x, y)
}

// SubVV computes z = x - y element-wise and returns the borrow.
// Delegates to subVV (arith_amd64.s on amd64, arith_purego.go elsewhere or under -tags purego).
// Test-only wrapper: production code calls subVV directly.
func SubVV(z, x, y []big.Word) big.Word {
	if len(z) == 0 {
		return 0
	}
	return subVV(z, x, y)
}

// AddMulVVW computes z += x * y where y is a single word.
// Delegates to addMulVVW (arith_amd64.s on amd64, arith_purego.go elsewhere or under -tags purego).
// Test-only wrapper: production code calls addMulVVW directly.
func AddMulVVW(z, x []big.Word, y big.Word) big.Word {
	if len(z) == 0 {
		return 0
	}
	return addMulVVW(z, x, y)
}
