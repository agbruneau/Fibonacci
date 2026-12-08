package orchestration

import (
	"github.com/agbruneau/Fibonacci/FibCPU/internal/fibonacci"
)

// GetCalculatorsToRun determines which calculators should be executed based on
// the algorithm name. Returns calculators in alphabetically sorted order for
// consistent, reproducible behavior.
//
// Parameters:
//   - algo: The algorithm name ("fast", "matrix", "fft", "all").
//   - source: The registry to resolve names against.
//
// Returns:
//   - []fibonacci.Calculator: A slice of calculators to execute.
func GetCalculatorsToRun(algo string, source CalculatorSource) []fibonacci.Calculator {
	if algo == "all" {
		keys := source.List() // List() returns sorted keys
		calculators := make([]fibonacci.Calculator, 0, len(keys))
		for _, k := range keys {
			if calc, err := source.Get(k); err == nil {
				calculators = append(calculators, calc)
			}
		}
		return calculators
	}
	if calc, err := source.Get(algo); err == nil {
		return []fibonacci.Calculator{calc}
	}
	return nil
}
