// Package main is a standalone generator for the golden test data used by the
// Fibonacci test suite (internal/fib/testdata/fibonacci_golden.json).
//
// This command deliberately carries its own iterative math/big Fibonacci
// implementation (fibBig) instead of importing internal/fib so the golden
// corpus remains an independent ground-truth oracle.
package main
