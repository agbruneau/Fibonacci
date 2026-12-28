//go:build gmp

package fibonacci

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
)

func TestGMPCalculator_CalculateCore(t *testing.T) {
	t.Parallel()

	calc := &GMPCalculator{}
	ctx := context.Background()
	noopReporter := func(float64) {}
	opts := Options{}

	tests := []struct {
		n    uint64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{2, "1"},
		{3, "2"},
		{4, "3"},
		{5, "5"},
		{10, "55"},
		{20, "6765"},
		{50, "12586269025"},
		{100, "354224848179261915075"},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("n=%d", tt.n), func(t *testing.T) {
			t.Parallel()
			got, err := calc.CalculateCore(ctx, noopReporter, tt.n, opts)
			if err != nil {
				t.Errorf("CalculateCore(%d) error = %v", tt.n, err)
				return
			}
			if got.String() != tt.want {
				t.Errorf("CalculateCore(%d) = %v, want %v", tt.n, got, tt.want)
			}
		})
	}
}

func TestGMPCalculator_CalculateCore_Cancel(t *testing.T) {
	t.Parallel()

	calc := &GMPCalculator{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	noopReporter := func(float64) {}
	opts := Options{}

	for _, n := range []uint64{0, 1, 1000} {
		_, err := calc.CalculateCore(ctx, noopReporter, n, opts)
		if err == nil {
			t.Errorf("CalculateCore(canceled context, n=%d) expected error, got nil", n)
		}
	}
}

func TestGMPCalculator_Name(t *testing.T) {
	t.Parallel()

	calc := &GMPCalculator{}
	if calc.Name() != "GMP (Fast Doubling)" {
		t.Errorf("Name() = %v, want %v", calc.Name(), "GMP (Fast Doubling)")
	}
}

// TestGMPCalculator_CrossValidateFastDoubling cross-validates the GMP backend
// against the native Fast Doubling calculator across the small, large, and
// FFT-regime size classes. n=1_000_000 (final operand ≈347k bits) exceeds
// DefaultFFTThreshold (220_000 bits), so the native path exercises FFT
// multiplication.
func TestGMPCalculator_CrossValidateFastDoubling(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping GMP cross-validation in -short mode")
	}
	t.Parallel()

	ctx := context.Background()
	noop := func(float64) {}
	opts := Options{
		ParallelThreshold: DefaultParallelThreshold,
		FFTThreshold:      DefaultFFTThreshold,
	}

	gmp := &GMPCalculator{}
	fd := &FastDoublingCalculator{}

	for _, n := range []uint64{1000, 100_000, 1_000_000} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()

			gotGMP, err := gmp.CalculateCore(ctx, noop, n, opts)
			if err != nil {
				t.Fatalf("GMP F(%d) failed: %v", n, err)
			}

			gotFD, err := fd.CalculateCore(ctx, noop, n, opts)
			if err != nil {
				t.Fatalf("FastDoubling F(%d) failed: %v", n, err)
			}

			if gotGMP.Cmp(gotFD) != 0 {
				t.Errorf("GMP and FastDoubling disagree at F(%d)", n)
			}
		})
	}
}

// TestDefaultFactory_ListsGMP guards EVAL-23: under the gmp tag, the factory
// the binary builds must offer "gmp", or `-algo gmp` is refused.
func TestDefaultFactory_ListsGMP(t *testing.T) {
	t.Parallel()

	if !slices.Contains(NewDefaultFactory().List(), "gmp") {
		t.Fatalf("NewDefaultFactory().List() = %v, want it to contain \"gmp\"", NewDefaultFactory().List())
	}
}

// TestColdAllocGMPHelper is the subprocess entrypoint used by
// TestColdAlloc_GMPCalculator1M to measure truly cold first-call allocations.
func TestColdAllocGMPHelper(t *testing.T) {
	if os.Getenv("FIBCPU_COLD_ALLOC_GMP_HELPER") != "gmp1m" {
		return
	}

	calc := MustNewCalculator(&GMPCalculator{})
	opts := Options{ParallelThreshold: DefaultParallelThreshold}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	res, err := calc.Calculate(context.Background(), nil, 0, 1_000_000, opts)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatalf("GMP Calculate(1M) error: %v", err)
	}
	if res == nil || res.Sign() <= 0 {
		t.Fatalf("invalid result: %v", res)
	}
	fmt.Printf("COLD_ALLOC_BYTES=%d\n", after.TotalAlloc-before.TotalAlloc)
}

// TestColdAlloc_GMPCalculator1M verifies that a cold GMPCalculator call at
// N=1M pays zero bigfft pool pre-warming overhead and stays under 300 KiB
// (down from ~8.15 MiB before PERF-07) (PERF-07, ANOM-05).
func TestColdAlloc_GMPCalculator1M(t *testing.T) {
	t.Parallel()
	got := measureColdAllocInSubprocess(t, "TestColdAllocGMPHelper", "FIBCPU_COLD_ALLOC_GMP_HELPER", "gmp1m")
	const limit = uint64(300 << 10)
	if got >= limit {
		t.Errorf("cold GMPCalculator/1M allocated %d bytes (%.1f KiB), want < %d bytes (%.1f KiB); bigfft pool warming should not run on GMP",
			got, float64(got)/1024, limit, float64(limit)/1024)
	}
}

// BenchmarkGMPCalculator runs the GMP calculator through the same harness and
// sizes as BenchmarkFibonacci, so `FastDoubling/1M` and `GMPCalculator/1M`
// compare the same work (EVAL-07). GMPCalculator is the same doubling loop on
// mpz integers, not mpz_fib_ui.
func BenchmarkGMPCalculator(b *testing.B) {
	calc := MustNewCalculator(&GMPCalculator{})
	for _, bm := range []struct {
		name string
		n    uint64
	}{
		{"1M", 1_000_000},
		{"10M", 10_000_000},
	} {
		b.Run(bm.name, func(b *testing.B) {
			runBenchmark(b, calc, bm.n)
		})
	}
}

// TestGMPCalculator_EvenOddBoundaries verifies GMPCalculator's pointer-swapped
// Takahashi 2-squaring doubling loop and uint64 prefix against FastDoubling
// across even and odd boundaries (PERF-11, ANOM-14).
func TestGMPCalculator_EvenOddBoundaries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gmpCalc := &GMPCalculator{}
	fd := &FastDoublingCalculator{}
	opts := Options{ParallelThreshold: DefaultParallelThreshold, FFTThreshold: DefaultFFTThreshold}

	for _, n := range []uint64{0, 1, 2, 3, 46, 47, 92, 93, 94, 95, 186, 187, 1000, 1001, 100_000, 100_001} {
		want, err := fd.CalculateCore(ctx, noopReporter, n, opts)
		if err != nil {
			t.Fatalf("FastDoubling(%d) error: %v", n, err)
		}
		got, err := gmpCalc.CalculateCore(ctx, noopReporter, n, opts)
		if err != nil {
			t.Fatalf("GMPCalculator(%d) error: %v", n, err)
		}
		if got.Cmp(want) != 0 {
			t.Errorf("GMPCalculator(%d) disagrees with FastDoubling", n)
		}
	}

	// Exercise parallel GMP Takahashi squaring step under -race (PERF-10).
	parOpts := Options{ParallelThreshold: 128, FFTThreshold: DefaultFFTThreshold}
	for _, n := range []uint64{10_000, 100_001} {
		want, err := fd.CalculateCore(ctx, noopReporter, n, opts)
		if err != nil {
			t.Fatalf("FastDoubling(%d) error: %v", n, err)
		}
		got, err := gmpCalc.CalculateCore(ctx, noopReporter, n, parOpts)
		if err != nil {
			t.Fatalf("GMPCalculator parallel(%d) error: %v", n, err)
		}
		if got.Cmp(want) != 0 {
			t.Errorf("GMPCalculator parallel(%d) disagrees with FastDoubling", n)
		}
	}
}

func TestGMPCalculator_LucasAndPairParity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	gmpCalc := MustNewCalculator(&GMPCalculator{})
	fd := MustNewCalculator(&FastDoublingCalculator{})
	mat := MustNewCalculator(&MatrixExponentiationCalculator{})

	indices := []uint64{0, 1, 2, 3, 10, 46, 47, 92, 93, 94, 95, 1000, 1001, 10_000, 10_001}
	for _, n := range indices {
		for _, seq := range []string{SequenceLucas, SequencePair} {
			opts := Options{
				Sequence:          seq,
				ParallelThreshold: 128,
				FFTThreshold:      DefaultFFTThreshold,
			}
			gotGMP, err := CalculateSequence(ctx, gmpCalc, nil, 0, n, opts)
			if err != nil {
				t.Fatalf("GMP(%s, %d): %v", seq, n, err)
			}
			wantFD, err := CalculateSequence(ctx, fd, nil, 0, n, opts)
			if err != nil {
				t.Fatalf("FastDoubling(%s, %d): %v", seq, n, err)
			}
			wantMat, err := CalculateSequence(ctx, mat, nil, 0, n, opts)
			if err != nil {
				t.Fatalf("Matrix(%s, %d): %v", seq, n, err)
			}
			if gotGMP.Lucas == nil || gotGMP.Lucas.Cmp(wantFD.Lucas) != 0 || gotGMP.Lucas.Cmp(wantMat.Lucas) != 0 {
				t.Fatalf("GMP L(%d) disagrees with FastDoubling/Matrix", n)
			}
			if seq == SequencePair {
				if gotGMP.Fib == nil || gotGMP.Fib.Cmp(wantFD.Fib) != 0 || gotGMP.Fib.Cmp(wantMat.Fib) != 0 {
					t.Fatalf("GMP F(%d) disagrees with FastDoubling/Matrix", n)
				}
				assertPellExact(t, n, gotGMP.Fib, gotGMP.Lucas)
			}
		}
	}
}
