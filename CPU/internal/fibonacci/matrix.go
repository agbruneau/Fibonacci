package fibonacci

import (
	"context"
	"math/big"

	"github.com/agbruneau/Fib/CPU/internal/progress"
)

// MatrixExponentiationCalculator offers a classic and efficient approach to calculating
// Fibonacci numbers.
//
// Mathematical Basis:
// This method is based on a fundamental property of the Fibonacci sequence,
// which can be expressed in matrix form:
//
//	[ F(n+1) F(n)   ] = [ 1 1 ]^n
//	[ F(n)   F(n-1) ]   [ 1 0 ]
//
// To compute F(n), the algorithm calculates the n-th power of the Q-matrix,
// [[1, 1], [1, 0]], using binary exponentiation (exponentiation by squaring).
// This reduces the number of matrix multiplications from O(n) to O(log n).
//
// Algorithmic Complexity:
// The loop does O(log n) matrix operations, but the bit cost is Θ(M(n)), not
// O(log n * M(n)), M(n) being the cost of one n-bit multiplication: the entries
// double at every iteration, so the per-iteration costs form a geometric
// series (docs/algorithms/MATRIX.md § Total Complexity).
//   - A classic 2x2 matrix multiplication requires 8 integer multiplications.
//   - Strassen's algorithm reduces this to 7 multiplications, improving the
//     constant factor but with higher overhead from additions and subtractions.
//   - Squaring a symmetric matrix can be done with only 4 multiplications.
//
// Optimization Details:
// This implementation is enhanced with several key optimizations:
//   - State Pooling: A sync.Pool recycles `matrixState` objects, reducing
//     memory allocations and GC pressure (~600 allocs/op remain at F(1M)).
//   - Parallel Processing: Matrix multiplications are parallelized above a
//     `threshold` (default 16384 bits), leveraging multi-core processors.
//   - Symmetric Squaring: A specialized function, `squareSymmetricMatrix`, is
//     used for squaring symmetric matrices (2 squarings for Fibonacci Q^(2^i)
//     powers, 3 squarings for general a-d==b matrices, 4 products otherwise).
//   - Fibonacci Symmetric Multiply & Strassen's Algorithm: For Fibonacci
//     symmetric matrices (b==c and a-d==b), multiplication collapses to 3
//     products; arbitrary matrices above `strassen-threshold` (default 1024
//     bits) use Strassen-Winograd (7 products instead of 8).
type MatrixExponentiationCalculator struct{}

// Name returns the descriptive name of the algorithm.
// This name is displayed in the application's user interface, providing a clear
// and concise identification of the calculation method, including its key
// performance characteristics.
//
// Returns:
//   - string: The name of the algorithm.
func (c *MatrixExponentiationCalculator) Name() string {
	return "Matrix Exponentiation"
}

// CalculateCore computes F(n) using the matrix exponentiation method.
//
// This function implements the binary exponentiation algorithm to efficiently
// calculate the n-th power of the Fibonacci matrix. It also handles state
// management through pooling and reports progress to the caller.
//
// Parameters:
//   - ctx: The context for managing cancellation and deadlines.
//   - reporter: The function used for reporting progress.
//   - n: The index of the Fibonacci number to calculate.
//   - opts: Configuration options for the calculation.
//
// Returns:
//   - *big.Int: The calculated Fibonacci number.
//   - error: An error if one occurred (e.g., context cancellation).
func (c *MatrixExponentiationCalculator) CalculateCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (*big.Int, error) {
	state := acquireMatrixState()
	defer releaseMatrixState(state)

	// Use framework for the matrix exponentiation loop
	framework := NewMatrixFramework()
	return framework.ExecuteMatrixLoop(ctx, reporter, n, opts, state)
}

func (c *MatrixExponentiationCalculator) calculateSequenceCore(ctx context.Context, reporter progress.ProgressCallback, n uint64, opts Options) (SequenceResult, error) {
	state := acquireMatrixState()
	defer releaseMatrixState(state)

	framework := NewMatrixFramework()
	return framework.ExecuteMatrixLoopSequence(ctx, reporter, n, opts, state)
}
