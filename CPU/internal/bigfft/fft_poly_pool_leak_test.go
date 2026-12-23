//go:build !race

// These tests assert exact pooled-allocation counts via testing.AllocsPerRun to
// prove the error paths release their buffers (FFT-08). The race detector adds
// its own allocations, so the counts are only meaningful in a non-race build;
// the buffer-release fix itself is exercised by the whole suite regardless.
package bigfft

import (
	"math/big"
	"testing"
)

// badFermatSliceAllocator is a tempAllocator test double whose
// allocFermatSlice returns a slice with element 0 short by one word,
// deterministically tripping the "FFT recursion validation failed" error
// inside fourier/fourierRecursive without touching any package globals.
type badFermatSliceAllocator struct{}

func (badFermatSliceAllocator) allocFermatTemp(n int) (buf fermat, cleanup func()) {
	f := acquireFermat(n + 1)
	return f, func() { releaseFermat(f) }
}

// Like poolAllocator.allocFermatSlice, the buffers stay in locals so the
// cleanup closure captures them by value: the allocation counts asserted
// below are measured on that shape.
func (badFermatSliceAllocator) allocFermatSlice(count, n int) (fermats []fermat, bits []big.Word, cleanup func()) {
	wordCount := count * (n + 1)
	words := acquireWordSlice(wordCount)
	bufs := acquireFermatSlice(count)
	for i := 0; i < count; i++ {
		bufs[i] = fermat(words[i*(n+1) : (i+1)*(n+1)])
	}
	// Corrupt element 0 so len(input[0]) != n+1, tripping the recursion's
	// validation check.
	bufs[0] = bufs[0][:n]
	return bufs, words, func() {
		releaseWordSlice(words)
		releaseFermatSlice(bufs)
	}
}

// These tests reproduce audit finding FFT-08 (pool buffers not released on
// transform/invTransform error-return paths) using the same steady-state
// testing.AllocsPerRun technique as TestTransformCacheEvictionRecyclesBacking:
// a leaked pool buffer is never returned to sync.Pool, so every erroring
// call forces a fresh make() from the pool's New() func instead of reusing
// a previously released one, making per-call allocations keep climbing
// instead of settling at a steady-state bound. This avoids asserting
// sync.Pool object identity/reappearance, which this package deliberately
// treats as flaky (see TestReleaseWordSliceResizedReturnsToBucket).
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.

// TestTransformReleasesBuffersOnError covers Poly.transform's error path
// (fft_poly.go, forward transform).
func TestTransformReleasesBuffersOnError(t *testing.T) {
	k := uint(3)
	m := 1
	n := valueSize(k, m, 2)
	K := 1 << k

	p := Poly{K: k, M: m}
	p.A = make([]nat, K)
	for i := range p.A {
		p.A[i] = nat{big.Word(i + 1)}
	}

	// Warm up once outside the measured window so any one-time setup cost
	// (e.g. populating the pool's sync.Pool internals) doesn't skew the
	// first measured iteration.
	if _, err := p.transform(n, badFermatSliceAllocator{}, nil); err == nil {
		t.Fatal("expected validation error from corrupted allocator")
	}

	avg := testing.AllocsPerRun(20, func() {
		if _, err := p.transform(n, badFermatSliceAllocator{}, nil); err == nil {
			t.Fatal("expected validation error from corrupted allocator")
		}
	})

	// A leak means valbits/values are never returned to their pools, so
	// acquireWordSliceUnsafe/acquireFermatSlice fall through to their New()
	// funcs on every single call, adding 2 allocs/run (one per buffer) over
	// the steady-state released path. Measured on this test's exact inputs:
	// 9 allocs/run with both buffers released (fix), 11 when leaked. The
	// threshold sits strictly between the two, deterministic across GOMAXPROCS(1)
	// runs (testing.AllocsPerRun's own setting).
	const maxAllocsPerRun = 9
	if avg > maxAllocsPerRun {
		t.Fatalf("transform leaked its valbits/values buffers on the error path (FFT-08): "+
			"avg allocs/run = %.1f (want <= %d)", avg, maxAllocsPerRun)
	}
}

// TestInvTransformReleasesBuffersOnError covers PolValues.invTransform's
// error path (fft_poly.go).
func TestInvTransformReleasesBuffersOnError(t *testing.T) {
	k := uint(3)
	n := valueSize(k, 1, 2)
	K := 1 << k
	wordCount := (n + 1) * K

	makeCorruptValues := func() PolValues {
		values := acquireFermatSlice(K)
		bits := acquireWordSlice(wordCount)
		for i := 0; i < K; i++ {
			values[i] = fermat(bits[i*(n+1) : (i+1)*(n+1)])
		}
		// Corrupt element 0 so the recursion's len(src[0]) check fails.
		values[0] = values[0][:n]
		return PolValues{K: k, N: n, Values: values}
	}

	v := makeCorruptValues()
	if _, err := v.invTransform(defaultPoolAllocator, nil); err == nil {
		t.Fatal("expected validation error from corrupted Values[0]")
	}

	avg := testing.AllocsPerRun(20, func() {
		v := makeCorruptValues()
		if _, err := v.invTransform(defaultPoolAllocator, nil); err == nil {
			t.Fatal("expected validation error from corrupted Values[0]")
		}
	})

	// Measured on this test's exact inputs: 10 allocs/run with pbits
	// released (fix), 11 when leaked (pbits falls through to New() every
	// call instead of being reused).
	const maxAllocsPerRun = 10
	if avg > maxAllocsPerRun {
		t.Fatalf("invTransform leaked its pbits buffer on the error path (FFT-08): "+
			"avg allocs/run = %.1f (want <= %d)", avg, maxAllocsPerRun)
	}
}

// TestPoolAllocatorSliceAllocsSteadyState pins the steady-state allocation
// count of the PRODUCTION allocator, poolAllocator.allocFermatSlice — the two
// tests above measure a test double and invTransform respectively, so neither
// constrains it.
//
// What it guards: allocFermatSlice keeps its buffers in locals and returns
// them, so the cleanup closure captures the two slice headers by value and
// only the closure itself escapes. Assigning to the named results instead
// makes each captured header escape on its own, adding 2 allocs per call.
// The ceiling below sits between the two, with one alloc of headroom so
// unrelated pool-internal jitter does not turn this into a flaky gate.
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestPoolAllocatorSliceAllocsSteadyState(t *testing.T) {
	const (
		count = 8
		n     = 4
	)
	p := &poolAllocator{}

	// Warm the pools so the measured window sees steady state, not the
	// one-time New() calls.
	_, _, cleanup := p.allocFermatSlice(count, n)
	cleanup()

	avg := testing.AllocsPerRun(20, func() {
		_, _, cleanup := p.allocFermatSlice(count, n)
		cleanup()
	})

	// Measured on these exact inputs: 3 allocs/run as written, 5 when the
	// buffers are assigned to the named results. The ceiling carries one
	// allocation of slack for escape-analysis differences across toolchains
	// and architectures, so it pins the +2 regression above and would miss
	// a +1 one.
	const maxAllocsPerRun = 4
	if avg > maxAllocsPerRun {
		t.Fatalf("poolAllocator.allocFermatSlice allocates more than its steady state: "+
			"avg allocs/run = %.1f (want <= %d); the buffers must stay in locals "+
			"so the cleanup closure captures them by value", avg, maxAllocsPerRun)
	}
}

// TestExecuteReconstructionSequentialZeroAllocs guards against closure-escape
// regressions in executeReconstruction: on the sequential path (below
// reconstructionMinParallelWords), calling reconstructRange must perform 0 heap
// allocations per run (PERF-02, ANOM-04).
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestExecuteReconstructionSequentialZeroAllocs(t *testing.T) {
	const (
		count = 16
		n     = 31
	)
	if count*(n+1) >= reconstructionMinParallelWords {
		t.Fatalf("setup must stay on the sequential path: %d >= %d", count*(n+1), reconstructionMinParallelWords)
	}

	dst1 := newFermatVec(count, n)
	dst2 := newFermatVec(count, n)
	fillFermatVec(dst1, 11)
	fillFermatVec(dst2, 13)
	tmp := make(fermat, n+1)
	tmp2 := make(fermat, n+1)

	avg := testing.AllocsPerRun(50, func() {
		if err := executeReconstruction(dst1, dst2, 17, tmp, tmp2); err != nil {
			t.Fatalf("executeReconstruction failed: %v", err)
		}
	})
	if avg != 0 {
		t.Fatalf("executeReconstruction sequential path allocated %.1f objects/run, want 0 (ANOM-04)", avg)
	}
}

// TestBumpAllocatorFermatSliceZeroAllocs pins the steady-state 0-allocation
// guarantee of BumpAllocator.allocFermatSlice and allocFermatSliceUnsafe:
// *[]fermat slice headers come from bumpFermatSlicePools (pointer-typed, no
// SA6002 boxing) and cleanup returns noopCleanup without allocating a closure
// (PERF-02, ANOM-10).
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestBumpAllocatorFermatSliceZeroAllocs(t *testing.T) {
	const (
		K = 32
		n = 15
	)
	ba := AcquireBumpAllocator(K * (n + 1) * 2)
	defer ReleaseBumpAllocator(ba)

	// Warm both the pool bucket and ba.fermatSlices backing slice.
	_, _, c := ba.allocFermatSlice(K, n)
	c()
	ba.Reset()

	avgSafe := testing.AllocsPerRun(50, func() {
		_, _, cleanup := ba.allocFermatSlice(K, n)
		cleanup()
		ba.Reset()
	})
	if avgSafe != 0 {
		t.Fatalf("BumpAllocator.allocFermatSlice allocated %.1f objects/run, want 0", avgSafe)
	}

	avgUnsafe := testing.AllocsPerRun(50, func() {
		_, _, cleanup := ba.allocFermatSliceUnsafe(K, n)
		cleanup()
		ba.Reset()
	})
	if avgUnsafe != 0 {
		t.Fatalf("BumpAllocator.allocFermatSliceUnsafe allocated %.1f objects/run, want 0", avgUnsafe)
	}
}

// TestAcquirePointwiseWorkerScratchZeroAllocs pins the zero-closure,
// zero-allocation contract of acquirePointwiseWorkerScratch + release across
// both bump-backed and pool-backed scratch paths (PERF-16).
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestAcquirePointwiseWorkerScratchZeroAllocs(t *testing.T) {
	ba := AcquireBumpAllocator(4096)
	defer ReleaseBumpAllocator(ba)

	// Warm both bump and pool paths before measuring.
	w1 := acquirePointwiseWorkerScratch(64, ba, false)
	w1.release()
	w2 := acquirePointwiseWorkerScratch(64, nil, false)
	w2.release()

	avgBump := testing.AllocsPerRun(50, func() {
		ws := acquirePointwiseWorkerScratch(64, ba, false)
		defer ws.release()
	})
	if avgBump != 0 {
		t.Fatalf("acquirePointwiseWorkerScratch(bump) allocated %.1f objects/run, want 0", avgBump)
	}

	avgPool := testing.AllocsPerRun(50, func() {
		ws := acquirePointwiseWorkerScratch(64, nil, false)
		defer ws.release()
	})
	if avgPool != 0 {
		t.Fatalf("acquirePointwiseWorkerScratch(pool) allocated %.1f objects/run, want 0", avgPool)
	}
}

// TestComputeCacheAndPolyKeyZeroAllocs verifies that both domain-separated
// cache key builders allocate 0 heap objects per call (PERF-04, ANOM-08).
//
// Not marked t.Parallel(): testing.AllocsPerRun panics in parallel tests.
func TestComputeCacheAndPolyKeyZeroAllocs(t *testing.T) {
	data := make(nat, 4096)
	for i := range data {
		data[i] = big.Word(i + 1)
	}
	p := polyFromNat(data, 10, 22)

	var sink uint64
	avgFlat := testing.AllocsPerRun(50, func() {
		sink ^= computeCacheKey(data, 10, 48)
	})
	if avgFlat != 0 {
		t.Fatalf("computeCacheKey allocated %.1f objects/run, want 0", avgFlat)
	}

	avgPoly := testing.AllocsPerRun(50, func() {
		sink ^= computePolyKey(&p, 10, 48)
	})
	if avgPoly != 0 {
		t.Fatalf("computePolyKey allocated %.1f objects/run, want 0", avgPoly)
	}
	_ = sink
}
