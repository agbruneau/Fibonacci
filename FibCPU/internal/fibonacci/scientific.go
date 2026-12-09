package fibonacci

import (
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

const (
	// DefaultScientificPrecision is the default significant-digit count (7).
	DefaultScientificPrecision = bigfft.DefaultScientificPrecision
	// MinScientificPrecision is the minimum valid precision (1).
	MinScientificPrecision = bigfft.MinScientificPrecision
	// MaxScientificPrecision is the maximum valid precision (34).
	MaxScientificPrecision = bigfft.MaxScientificPrecision
)

// FormatScientific returns the exact base-10 digit count and canonical O(1)
// exponential representation of a non-negative integer x with `precision`
// significant digits (1..34). Exposing this bridge preserves the Clean
// Architecture dependency chain without adding an import edge.
func FormatScientific(x *big.Int, precision int) (numDigits int64, sci string) {
	return bigfft.FormatScientific(x, precision)
}

// AppendScientificWords appends canonical O(1) exponential notation for the
// non-negative integer represented by little-endian big.Word limbs to dst.
func AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64) {
	return bigfft.AppendScientificWords(dst, words, precision)
}
