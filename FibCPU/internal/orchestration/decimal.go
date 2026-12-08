package orchestration

import (
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

// FormatDecimal returns the base-10 decimal representation of x via
// fibonacci.FormatDecimal (backed by bigfft.FormatDecimalFast). Re-exporting
// here preserves the Clean Architecture hierarchy
// cli -> orchestration -> fibonacci -> bigfft without adding an import edge
// (PERF-12, ANOM-06).
func FormatDecimal(x *big.Int) string {
	return fibonacci.FormatDecimal(x)
}

// DecimalMetadata computes the exact base-10 digit count and 7-significant-digit
// half-to-even scientific notation ("d.dddddde+XX") of a non-negative integer x
// in O(1) time via fibonacci.DecimalMetadata. Callers must fall back to
// FormatDecimal when ok == false (PERF-12, ANOM-06).
func DecimalMetadata(x *big.Int) (numDigits int, sci string, ok bool) {
	return fibonacci.DecimalMetadata(x)
}
