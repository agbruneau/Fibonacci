package fibonacci

import (
	"math/big"

	"github.com/agbruneau/Fibonacci/FibCPU/internal/bigfft"
)

// FormatDecimal returns the base-10 decimal representation of x, matching
// (*big.Int).String() while accelerating multi-million-digit integers through
// bigfft.FormatDecimalFast. Exposing this bridge from package fibonacci lets
// higher layers reach the fast formatter along the existing dependency chain
// without adding an internal import edge (PERF-12, ANOM-06).
func FormatDecimal(x *big.Int) string {
	return bigfft.FormatDecimalFast(x)
}

// DecimalMetadata computes the exact base-10 digit count and 7-significant-digit
// half-to-even scientific notation ("d.dddddde+XX") of a non-negative integer x
// in O(1) time from its top 128 bits via bigfft.FormatScientific128. It returns
// ok == false when the 128-bit enclosure straddles a decade or half-even
// rounding boundary (or for nil/negative inputs), signaling callers to fall
// back to FormatDecimal (PERF-12, ANOM-06).
func DecimalMetadata(x *big.Int) (numDigits int, sci string, ok bool) {
	return bigfft.FormatScientific128(x)
}
