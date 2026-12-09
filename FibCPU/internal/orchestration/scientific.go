package orchestration

import (
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

const (
	// DefaultScientificPrecision is the default significant-digit count (7).
	DefaultScientificPrecision = fibonacci.DefaultScientificPrecision
	// MinScientificPrecision is the minimum valid precision (1).
	MinScientificPrecision = fibonacci.MinScientificPrecision
	// MaxScientificPrecision is the maximum valid precision (34).
	MaxScientificPrecision = fibonacci.MaxScientificPrecision
)

// FormatScientific returns the exact base-10 digit count and canonical O(1)
// exponential string of a non-negative integer x with `precision` significant
// digits (1..34). Re-exporting here preserves the Clean Architecture hierarchy
// cli -> orchestration -> fibonacci -> bigfft.
func FormatScientific(x *big.Int, precision int) (numDigits int64, sci string) {
	return fibonacci.FormatScientific(x, precision)
}

// AppendScientificWords appends canonical O(1) exponential notation for the
// non-negative integer represented by little-endian big.Word limbs to dst.
func AppendScientificWords(dst []byte, words []big.Word, precision int) (out []byte, numDigits int64) {
	return fibonacci.AppendScientificWords(dst, words, precision)
}
