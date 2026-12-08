package bigfft

import (
	"math/big"
	"strings"
	"testing"
)

// assertFermatEqual fails when the two fermat values differ in shape or words.
func assertFermatEqual(t *testing.T, got, want fermat) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("length mismatch: got %d, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("word %d: got %#x, want %#x", i, got[i], want[i])
		}
	}
}

// TestFermatSafeWrappersSuccess verifies that each *Safe wrapper delegates to
// its panicking counterpart on well-formed operands (the error tests cover
// rejection; these cover the pass-through results).
func TestFermatSafeWrappersSuccess(t *testing.T) {
	t.Parallel()
	// n = 4: 5-word operands with a zero top word (valid residues).
	x := fermat{1, 2, 3, 4, 0}
	y := fermat{5, 6, 7, 8, 0}

	t.Run("AddSafe matches Add", func(t *testing.T) {
		t.Parallel()
		got, err := make(fermat, 5).AddSafe(x, y)
		if err != nil {
			t.Fatalf("AddSafe: %v", err)
		}
		assertFermatEqual(t, got, make(fermat, 5).Add(x, y))
	})
	t.Run("SubSafe matches Sub", func(t *testing.T) {
		t.Parallel()
		got, err := make(fermat, 5).SubSafe(x, y)
		if err != nil {
			t.Fatalf("SubSafe: %v", err)
		}
		assertFermatEqual(t, got, make(fermat, 5).Sub(x, y))
	})
	t.Run("ShiftSafe matches Shift", func(t *testing.T) {
		t.Parallel()
		got := make(fermat, 5)
		if err := got.ShiftSafe(x, 7); err != nil {
			t.Fatalf("ShiftSafe: %v", err)
		}
		want := make(fermat, 5)
		want.Shift(x, 7)
		assertFermatEqual(t, got, want)
	})
	t.Run("SqrSafe matches Sqr", func(t *testing.T) {
		t.Parallel()
		got, err := make(fermat, 8*4).SqrSafe(x)
		if err != nil {
			t.Fatalf("SqrSafe: %v", err)
		}
		assertFermatEqual(t, got, make(fermat, 8*4).Sqr(x))
	})
	t.Run("MulSafe matches Mul", func(t *testing.T) {
		t.Parallel()
		got, err := make(fermat, 8*4).MulSafe(x, y)
		if err != nil {
			t.Fatalf("MulSafe: %v", err)
		}
		assertFermatEqual(t, got, make(fermat, 8*4).Mul(x, y))
	})
}

// TestFermatSafeWrappersSecondOperandMismatch covers the validation arms not
// reached by the existing rejection tests (AddSafe on y, SubSafe on x).
func TestFermatSafeWrappersSecondOperandMismatch(t *testing.T) {
	t.Parallel()
	z := make(fermat, 5)
	x := make(fermat, 5)
	bad := make(fermat, 7)

	if _, err := z.AddSafe(x, bad); err == nil || !strings.Contains(err.Error(), "len(y)") {
		t.Errorf("AddSafe must reject mismatched y, got %v", err)
	}
	if _, err := z.SubSafe(bad, x); err == nil || !strings.Contains(err.Error(), "len(x)") {
		t.Errorf("SubSafe must reject mismatched x, got %v", err)
	}
}

// TestBumpAllocatorEdgeCases covers the defensive paths of the bump
// allocator: nil release, over-capacity fallback, and estimation extremes.
func TestBumpAllocatorEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("ReleaseBumpAllocator nil is a no-op", func(t *testing.T) {
		t.Parallel()
		ReleaseBumpAllocator(nil)
	})

	t.Run("EstimateBumpCapacity extremes", func(t *testing.T) {
		t.Parallel()
		if got := EstimateBumpCapacity(0); got != 0 {
			t.Fatalf("EstimateBumpCapacity(0) = %d, want 0", got)
		}
		// Above the largest fftSizeThreshold entry the FFT level falls back
		// to the last table slot; the estimate must remain positive.
		huge := int(fftSizeThreshold[len(fftSizeThreshold)-1]/int64(_W)) + 1
		if got := EstimateBumpCapacity(huge); got <= 0 {
			t.Fatalf("EstimateBumpCapacity(%d) = %d, want > 0", huge, got)
		}
	})
}

// TestAcquireWordSliceUnsafeBeyondPoolMax covers the direct-allocation route
// for sizes that exceed the largest pool bucket.
func TestAcquireWordSliceUnsafeBeyondPoolMax(t *testing.T) {
	t.Parallel()
	size := wordSliceSizes[len(wordSliceSizes)-1] + 1
	s := acquireWordSliceUnsafe(size)
	if len(s) != size {
		t.Fatalf("len = %d, want %d", len(s), size)
	}
}

// TestPreWarmPoolsLargeTiers exercises the 1M and 10M buffer-count tiers and
// asserts the size estimates still target real pool buckets: if
// EstimateMemoryNeeds ever outgrew the bucket tables, warming would silently
// become a no-op.
func TestPreWarmPoolsLargeTiers(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{1_000_000, 10_000_000} {
		est := EstimateMemoryNeeds(n)
		if getWordSlicePoolIndex(est.MaxWordSliceSize) < 0 {
			t.Fatalf("n=%d: MaxWordSliceSize %d exceeds poolable buckets", n, est.MaxWordSliceSize)
		}
		if getFermatPoolIndex(est.MaxFermatSize) < 0 {
			t.Fatalf("n=%d: MaxFermatSize %d exceeds poolable buckets", n, est.MaxFermatSize)
		}
		PreWarmPools(n)
	}
}

// TestPolValuesClone verifies the deep-copy contract: same shape and words,
// independent backing, and no inherited pool ownership.
func TestPolValuesClone(t *testing.T) {
	t.Parallel()
	const (
		K = 4
		n = 3
	)
	backing := make([]big.Word, K*(n+1))
	values := make([]fermat, K)
	for i := range values {
		values[i] = fermat(backing[i*(n+1) : (i+1)*(n+1)])
		for j := range values[i] {
			values[i][j] = big.Word(i*10 + j)
		}
	}
	orig := PolValues{K: 2, N: n, Values: values, pooledBacking: backing, pooledValues: true}

	clone := orig.Clone()
	if clone.K != orig.K || clone.N != orig.N {
		t.Fatal("Clone must copy K and N")
	}
	if clone.pooledBacking != nil || clone.pooledValues {
		t.Fatal("Clone must not inherit pool ownership markers")
	}
	for i := range orig.Values {
		assertFermatEqual(t, clone.Values[i], orig.Values[i])
	}
	clone.Values[0][0] = 12345
	if orig.Values[0][0] == 12345 {
		t.Fatal("mutating the clone must not affect the original (shared backing)")
	}
}

// TestInvTransformsRejectMalformedValues: a PolValues whose coefficients are
// not N+1 words must surface a validation error through every
// inverse-transform entry point, not a panic and not a corrupt result.
func TestInvTransformsRejectMalformedValues(t *testing.T) {
	t.Parallel()
	malformed := func() PolValues {
		return PolValues{K: 2, N: 8, Values: []fermat{
			make(fermat, 3), make(fermat, 3), make(fermat, 3), make(fermat, 3),
		}}
	}
	assertValidationErr := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected validation error, got nil")
		}
		if !strings.Contains(err.Error(), "validation failed") {
			t.Fatalf("unexpected error cause: %v", err)
		}
	}

	t.Run("InvTransform", func(t *testing.T) {
		t.Parallel()
		v := malformed()
		_, err := v.InvTransform()
		assertValidationErr(t, err)
	})
	t.Run("InvTransformWithBump", func(t *testing.T) {
		t.Parallel()
		v := malformed()
		ba := AcquireBumpAllocator(1024)
		defer ReleaseBumpAllocator(ba)
		_, err := v.InvTransformWithBump(ba)
		assertValidationErr(t, err)
	})
	t.Run("InvNTransform", func(t *testing.T) {
		t.Parallel()
		v := malformed()
		_, err := v.InvNTransform()
		assertValidationErr(t, err)
	})
}

// TestMulNegativeOperandsFFTPath checks sign handling on the FFT route of the
// package-level entry points (operands above the default threshold).
func TestMulNegativeOperandsFFTPath(t *testing.T) {
	t.Parallel()
	x := new(big.Int).Neg(makeBigInt(81, 2000))
	y := makeBigInt(82, 2000)
	expected := new(big.Int).Mul(x, y)

	got, err := Mul(x, y)
	if err != nil {
		t.Fatalf("Mul: %v", err)
	}
	if got.Cmp(expected) != 0 {
		t.Fatal("Mul negative result differs from math/big reference")
	}
	if got.Sign() >= 0 {
		t.Fatal("product of negative and positive operands must be negative")
	}

	z := new(big.Int)
	got2, err := MulTo(z, x, y)
	if err != nil {
		t.Fatalf("MulTo: %v", err)
	}
	if got2.Cmp(expected) != 0 {
		t.Fatal("MulTo negative result differs from math/big reference")
	}
}

// TestTransformCacheConfigAccessor pins the Config() snapshot contract on a
// local cache instance.
func TestTransformCacheConfigAccessor(t *testing.T) {
	t.Parallel()
	cfg := TransformCacheConfig{MaxEntries: 7, MinBitLen: 4242, Enabled: true}
	tc := NewTransformCache(cfg)
	if got := tc.Config(); got != cfg {
		t.Fatalf("Config() = %+v, want %+v", got, cfg)
	}
}

// TestReleaseNilReceivers pins the documented nil-safety of the release APIs.
func TestReleaseNilReceivers(t *testing.T) {
	t.Parallel()
	var p *Poly
	p.Release()
	var v *PolValues
	v.Release()
}

// TestPolyFromNatEmptyInput: an empty operand must still produce one zeroed
// coefficient so downstream transforms see a well-formed polynomial.
func TestPolyFromNatEmptyInput(t *testing.T) {
	t.Parallel()
	p := polyFromNat(nil, 2, 3)
	if len(p.A) != 1 {
		t.Fatalf("empty input must yield exactly one coefficient, got %d", len(p.A))
	}
	if len(p.A[0]) != 3 {
		t.Fatalf("coefficient must have m words, got %d", len(p.A[0]))
	}
	for i, w := range p.A[0] {
		if w != 0 {
			t.Fatalf("coefficient word %d = %#x, want 0", i, w)
		}
	}
	if got := p.Int(); got != nil {
		t.Fatalf("zero polynomial must evaluate to zero (nil nat), got %v", got)
	}
}

// TestIntToCarrySaturatedWord rebuilds an integer whose coefficient sums
// overflow into an all-ones word: P(b) with A = [{0,b-1,b-1},{1}], M=1 equals
// exactly b^3. The saturated middle word forces the long-carry branch of
// IntTo; a carry-propagation bug would break the equality.
func TestIntToCarrySaturatedWord(t *testing.T) {
	t.Parallel()
	maxw := ^big.Word(0)
	p := Poly{K: 1, M: 1, A: []nat{{0, maxw, maxw}, {1}}}

	got := new(big.Int)
	got.SetBits(p.Int())

	expected := new(big.Int).Lsh(big.NewInt(1), uint(3*_W))
	if got.Cmp(expected) != 0 {
		t.Fatalf("IntTo carry propagation broken: got %s, want b^3", got.String())
	}
}

// TestNTransformPanicsWhenPolyOverflowsK pins the documented precondition:
// a polynomial with 1<<K or more coefficients is a caller bug.
func TestNTransformPanicsWhenPolyOverflowsK(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("NTransform must panic when len(p.A) >= 1<<k")
		}
	}()
	p := Poly{K: 1, M: 1, A: []nat{{1}, {2}}} // len(A) == 1<<K
	_, _ = p.NTransform(4)
}

// TestPoolNewClosuresMatchBucketSizes executes every pool's New constructor
// directly and checks it against the size table: a mismatch would corrupt
// the by-capacity routing invariant of releaseWordSlice and friends.
func TestPoolNewClosuresMatchBucketSizes(t *testing.T) {
	t.Parallel()
	for i := range wordSlicePools {
		if got := len(*wordSlicePools[i].New().(*[]big.Word)); got != wordSliceSizes[i] {
			t.Errorf("wordSlicePools[%d].New len = %d, want %d", i, got, wordSliceSizes[i])
		}
	}
	for i := range fermatPools {
		if got := len(*fermatPools[i].New().(*fermat)); got != fermatSizes[i] {
			t.Errorf("fermatPools[%d].New len = %d, want %d", i, got, fermatSizes[i])
		}
	}
	for i := range natSlicePools {
		if got := len(*natSlicePools[i].New().(*[]nat)); got != natSliceSizes[i] {
			t.Errorf("natSlicePools[%d].New len = %d, want %d", i, got, natSliceSizes[i])
		}
	}
	for i := range fermatSlicePools {
		if got := len(*fermatSlicePools[i].New().(*[]fermat)); got != fermatSliceSizes[i] {
			t.Errorf("fermatSlicePools[%d].New len = %d, want %d", i, got, fermatSliceSizes[i])
		}
	}
}

// TestPublicEntryPointsNilAndEdgeGuards validates nil-operand errors,
// GetFFTParams/ValueSize edge guards, FFTThresholdWords, PolyFromIntPooled,
// IntTo jagged/parallel evaluation, InvNTransform pooling, and
// fourierSequential (PERF-16, ANOM-15).
func TestPublicEntryPointsNilAndEdgeGuards(t *testing.T) {
	t.Parallel()

	one := big.NewInt(1)
	z := new(big.Int)
	if _, err := Mul(nil, one); err == nil {
		t.Error("Mul(nil, 1) must return error")
	}
	if _, err := Mul(one, nil); err == nil {
		t.Error("Mul(1, nil) must return error")
	}
	if _, err := MulTo(nil, one, one); err == nil {
		t.Error("MulTo(nil, 1, 1) must return error")
	}
	if _, err := MulTo(z, nil, one); err == nil {
		t.Error("MulTo(z, nil, 1) must return error")
	}
	if _, err := Sqr(nil); err == nil {
		t.Error("Sqr(nil) must return error")
	}
	if _, err := SqrTo(nil, one); err == nil {
		t.Error("SqrTo(nil, 1) must return error")
	}
	if _, err := SqrTo(z, nil); err == nil {
		t.Error("SqrTo(z, nil) must return error")
	}
	if _, err := mulToUncached(nil, one, one); err == nil {
		t.Error("mulToUncached(nil, 1, 1) must return error")
	}
	if _, err := sqrToUncached(nil, one); err == nil {
		t.Error("sqrToUncached(nil, 1) must return error")
	}

	if got := FFTThresholdWords(); got <= 0 {
		t.Errorf("FFTThresholdWords() = %d, want > 0", got)
	}
	if k, m := GetFFTParams(0); k != 3 || m != 1 {
		t.Errorf("GetFFTParams(0) = (%d, %d), want (3, 1)", k, m)
	}
	if k, m := GetFFTParams(-5); k != 3 || m != 1 {
		t.Errorf("GetFFTParams(-5) = (%d, %d), want (3, 1)", k, m)
	}
	// ValueSize with k < extra must not underflow uint and divide by zero.
	if vs := ValueSize(1, 1, 2); vs <= 0 {
		t.Errorf("ValueSize(1, 1, 2) = %d, want > 0", vs)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("ValueSize with negative m must panic")
			}
		}()
		ValueSize(3, -1, 2)
	}()

	// PolyFromIntPooled matches PolyFromInt and releases cleanly.
	for _, x := range []*big.Int{big.NewInt(0), makeBigInt(17, 25), makeBigInt(19, 32)} {
		ref := PolyFromInt(x, 4, 8)
		pooled := PolyFromIntPooled(x, 4, 8)
		if !pooled.pooledA || pooled.pooledAPtr == nil {
			t.Fatal("PolyFromIntPooled must set pooledA and pooledAPtr")
		}
		if len(pooled.A) != len(ref.A) {
			t.Fatalf("PolyFromIntPooled len(A)=%d, want %d", len(pooled.A), len(ref.A))
		}
		if got := new(big.Int).SetBits(pooled.Int()); got.Cmp(x) != 0 {
			t.Fatalf("PolyFromIntPooled round-trip mismatch")
		}
		pooled.Release()
	}

	// Non-positive m panics on polyFromNat / polyFromNatPooled / IntTo.
	for _, fn := range []func(){
		func() { _ = polyFromNat(nat{1}, 3, 0) },
		func() { _ = polyFromNatPooled(nat{1}, 3, 0) },
		func() { p := Poly{K: 2, M: 0, A: []nat{{1}}}; _ = p.Int() },
	} {
		panicked := false
		func() {
			defer func() { panicked = recover() != nil }()
			fn()
		}()
		if !panicked {
			t.Error("expected panic on non-positive m")
		}
	}

	// Jagged polynomial IntTo (A[0] much longer than A[last]) must not panic.
	jagged := Poly{
		K: 2,
		M: 1,
		A: []nat{
			{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			{^big.Word(0), ^big.Word(0)},
			{0, 0, 0},
		},
	}
	gotJagged := new(big.Int).SetBits(jagged.Int())
	wantJagged := new(big.Int).SetBits(jagged.A[0])
	term1 := new(big.Int).Lsh(new(big.Int).SetBits(jagged.A[1]), uint(_W))
	wantJagged.Add(wantJagged, term1)
	if gotJagged.Cmp(wantJagged) != 0 {
		t.Fatalf("jagged IntTo mismatch: got %s, want %s", gotJagged, wantJagged)
	}
	if empty := (&Poly{K: 2, M: 1}).Int(); empty != nil {
		t.Fatalf("empty Poly.Int() = %v, want nil", empty)
	}

	// Parallel IntTo (length >= reconstructionMinParallelWords) must match sequential
	// reference both with nil dst and with dirty pre-allocated dst.
	const (
		parM      = 64
		parCoeffs = 1024 // Reaches reconstructionMinParallelWords (65536 words).
	)
	parA := make([]nat, parCoeffs)
	for i := range parA {
		c := make(nat, 2*parM+2)
		for j := 0; j < 2*parM; j++ {
			c[j] = big.Word(uint64(i+1)*0x9E3779B97F4A7C15 + uint64(j)*17)
		}
		// Force carry across stripe boundaries at every 64th coefficient.
		if i%64 == 63 {
			for j := 0; j < 2*parM; j++ {
				c[j] = ^big.Word(0)
			}
		}
		parA[i] = c
	}
	parPoly := Poly{K: 10, M: parM, A: parA}
	gotPar := parPoly.IntTo(nil)

	seqBuf := make(nat, parCoeffs*parM+2*parM+3)
	intToSequential(seqBuf, parA, parCoeffs, parM, false)
	wantPar := trim(seqBuf)
	if len(gotPar) != len(wantPar) {
		t.Fatalf("parallel IntTo len=%d, want %d", len(gotPar), len(wantPar))
	}
	for i := range wantPar {
		if gotPar[i] != wantPar[i] {
			t.Fatalf("parallel IntTo word %d = %#x, want %#x", i, gotPar[i], wantPar[i])
		}
	}
	dirtyDst := make(nat, len(wantPar)+128)
	for i := range dirtyDst {
		dirtyDst[i] = ^big.Word(0)
	}
	gotParReuse := parPoly.IntTo(dirtyDst)
	if len(gotParReuse) != len(wantPar) {
		t.Fatalf("parallel IntTo(dirtyDst) len=%d, want %d", len(gotParReuse), len(wantPar))
	}
	for i := range wantPar {
		if gotParReuse[i] != wantPar[i] {
			t.Fatalf("parallel IntTo(dirtyDst) word %d = %#x, want %#x", i, gotParReuse[i], wantPar[i])
		}
	}

	// fourierSequential matches fourierRecursive across k=0..4 and validates errors.
	for _, k := range []uint{0, 1, 2, 3, 4} {
		const n = 4
		K := 1 << k
		src := newFermatVec(K, n)
		fillFermatVec(src, uint64(k)+10)
		dstSeq := newFermatVec(K, n)
		dstRef := newFermatVec(K, n)
		if err := fourierSequential(dstSeq, src, false, n, k, k, make(fermat, n+1), make(fermat, n+1)); err != nil {
			t.Fatalf("fourierSequential(k=%d) error: %v", k, err)
		}
		if err := fourierRecursive(dstRef, src, false, n, k, k, make(fermat, n+1), make(fermat, n+1)); err != nil {
			t.Fatalf("fourierRecursive(k=%d) error: %v", k, err)
		}
		for i := range dstRef {
			assertFermatEqual(t, dstSeq[i], dstRef[i])
		}
	}
	badSrc := newFermatVec(4, 4)
	badSrc[1] = make(fermat, 2)
	if err := fourierSequential(newFermatVec(4, 4), badSrc, false, 4, 2, 2, make(fermat, 5), make(fermat, 5)); err == nil {
		t.Error("fourierSequential(k=2) must reject malformed src[1]")
	}
	if err := fourierRecursive(newFermatVec(4, 4), badSrc, false, 4, 2, 2, make(fermat, 5), make(fermat, 5)); err == nil {
		t.Error("fourierRecursive(k=2) must reject malformed src[1]")
	}

	// defaultMaxParallelFFTDepth scaling across core counts.
	for _, tc := range []struct {
		procs int
		want  uint
	}{
		{1, 3}, {4, 3}, {8, 3}, {16, 4}, {24, 5}, {32, 5}, {64, 6},
	} {
		if got := defaultMaxParallelFFTDepth(tc.procs); got != tc.want {
			t.Errorf("defaultMaxParallelFFTDepth(%d) = %d, want %d", tc.procs, got, tc.want)
		}
	}
}
