package bigfft

import (
	"fmt"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

// TestFermatSqrVsMul verifies that fermat.Sqr(x) produces the same result
// as fermat.Mul(x, x) for various sizes, crossing the smallMulThreshold boundary.
func TestFermatSqrVsMul(t *testing.T) {
	t.Parallel()

	// Test sizes spanning below and above smallMulThreshold (30)
	sizes := []int{1, 2, 3, 5, 10, 15, 20, 25, 29, 30, 31, 35, 40, 50}

	for _, n := range sizes {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			// Per-subtest source: *rand.Rand is not safe for concurrent
			// use, and the subtests run in parallel (-race flags a parent
			// rng shared between them).
			rng := rand.New(rand.NewSource(42 + int64(n)))
			// Create random fermat number of size n+1 words
			x := make(fermat, n+1)
			for j := 0; j < n; j++ {
				x[j] = big.Word(rng.Uint64())
			}
			x[n] = big.Word(rng.Intn(2)) // last word 0 or 1

			// Compute via Mul(x, x)
			bufMul := make(fermat, 8*n)
			resMul := bufMul.Mul(x, x)

			// Compute via Sqr(x)
			bufSqr := make(fermat, 8*n)
			resSqr := bufSqr.Sqr(x)

			// Compare
			if len(resMul) != len(resSqr) {
				t.Fatalf("n=%d: length mismatch: Mul=%d, Sqr=%d", n, len(resMul), len(resSqr))
			}
			for i := range resMul {
				if resMul[i] != resSqr[i] {
					t.Fatalf("n=%d: word %d mismatch: Mul=%x, Sqr=%x", n, i, resMul[i], resSqr[i])
				}
			}
		})
	}
}

// TestFermatSqrZero verifies that squaring a zero fermat number produces zero.
func TestFermatSqrZero(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 5, 10, 30, 50} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			x := make(fermat, n+1) // all zeros
			buf := make(fermat, 8*n)
			res := buf.Sqr(x)
			for i, w := range res {
				if w != 0 {
					t.Fatalf("n=%d: Sqr(0) non-zero at word %d: %x", n, i, w)
				}
			}
		})
	}
}

// TestFermatSqrOne verifies squaring when x = 1 (only first word is 1).
func TestFermatSqrOne(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 5, 10, 30, 50} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			x := make(fermat, n+1)
			x[0] = 1

			bufMul := make(fermat, 8*n)
			resMul := bufMul.Mul(x, x)

			bufSqr := make(fermat, 8*n)
			resSqr := bufSqr.Sqr(x)

			for i := range resMul {
				if resMul[i] != resSqr[i] {
					t.Fatalf("n=%d: word %d mismatch: Mul=%x, Sqr=%x", n, i, resMul[i], resSqr[i])
				}
			}
		})
	}
}

// TestFermatSqrMaxWord verifies squaring when all words are max value.
func TestFermatSqrMaxWord(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 5, 10, 29, 30, 31} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			x := make(fermat, n+1)
			for j := 0; j < n; j++ {
				x[j] = ^big.Word(0)
			}
			x[n] = 1

			bufMul := make(fermat, 8*n)
			resMul := bufMul.Mul(x, x)

			bufSqr := make(fermat, 8*n)
			resSqr := bufSqr.Sqr(x)

			for i := range resMul {
				if resMul[i] != resSqr[i] {
					t.Fatalf("n=%d: word %d mismatch: Mul=%x, Sqr=%x", n, i, resMul[i], resSqr[i])
				}
			}
		})
	}
}

// TestBasicSqrVsBasicMul verifies basicSqr directly against basicMul for small sizes.
func TestBasicSqrVsBasicMul(t *testing.T) {
	t.Parallel()

	for n := 1; n < smallMulThreshold; n++ {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			t.Parallel()
			// Per-subtest source: *rand.Rand is not safe for concurrent
			// use across the parallel subtests (-race).
			rng := rand.New(rand.NewSource(123 + int64(n)))
			x := make(fermat, n)
			for j := 0; j < n; j++ {
				x[j] = big.Word(rng.Uint64())
			}

			zMul := make(fermat, 2*n)
			basicMul(zMul, x, x)

			zSqr := make(fermat, 2*n)
			basicSqr(zSqr, x)

			for i := range zMul {
				if zMul[i] != zSqr[i] {
					t.Fatalf("n=%d: word %d mismatch: basicMul=%x, basicSqr=%x", n, i, zMul[i], zSqr[i])
				}
			}
		})
	}
}

// TestFermatSafeWrappersReturnError verifies that the *Safe wrappers (audit
// R3.8) return a descriptive error on size-mismatched inputs instead of
// panicking. The non-Safe variants are expected to keep panicking and are
// covered by the existing happy-path tests above.
func TestFermatSafeWrappersReturnError(t *testing.T) {
	t.Parallel()

	// Build operands with intentionally mismatched sizes. The exact contents
	// don't matter — the wrappers must reject the call before any arithmetic
	// happens.
	x := make(fermat, 10) // n+1 = 10  → n = 9
	y := make(fermat, 12) // n+1 = 12  → n = 11
	z := make(fermat, 10)

	t.Run("MulSafe rejects mismatched len(x), len(y)", func(t *testing.T) {
		t.Parallel()
		buf := make(fermat, 8*9)
		_, err := buf.MulSafe(x, y)
		if err == nil {
			t.Fatalf("MulSafe: expected error on len(x)=%d != len(y)=%d, got nil", len(x), len(y))
		}
		if !strings.Contains(err.Error(), "operand size mismatch") {
			t.Fatalf("MulSafe: error message missing context: %v", err)
		}
	})

	t.Run("ShiftSafe rejects mismatched len(z), len(x)", func(t *testing.T) {
		t.Parallel()
		err := y.ShiftSafe(x, 3) // len(y)=12 != len(x)=10
		if err == nil {
			t.Fatalf("ShiftSafe: expected error on len(z)=%d != len(x)=%d, got nil", len(y), len(x))
		}
		if !strings.Contains(err.Error(), "operand size mismatch") {
			t.Fatalf("ShiftSafe: error message missing context: %v", err)
		}
	})

	t.Run("AddSafe rejects mismatched len(z), len(x)", func(t *testing.T) {
		t.Parallel()
		_, err := z.AddSafe(y, z) // len(z)=10 != len(y)=12
		if err == nil {
			t.Fatalf("AddSafe: expected error on len(z)=%d != len(x)=%d, got nil", len(z), len(y))
		}
		if !strings.Contains(err.Error(), "operand size mismatch") {
			t.Fatalf("AddSafe: error message missing context: %v", err)
		}
	})

	t.Run("SubSafe rejects mismatched len(z), len(y)", func(t *testing.T) {
		t.Parallel()
		_, err := z.SubSafe(z, y) // len(z)=10 != len(y)=12
		if err == nil {
			t.Fatalf("SubSafe: expected error on len(z)=%d != len(y)=%d, got nil", len(z), len(y))
		}
		if !strings.Contains(err.Error(), "operand size mismatch") {
			t.Fatalf("SubSafe: error message missing context: %v", err)
		}
	})

	t.Run("SqrSafe rejects empty operand", func(t *testing.T) {
		t.Parallel()
		buf := make(fermat, 8)
		_, err := buf.SqrSafe(fermat{})
		if err == nil {
			t.Fatalf("SqrSafe: expected error on empty operand, got nil")
		}
	})

	// Happy path: matched sizes still work and produce the same result as the
	// underlying panic-based methods. This guards against the wrappers ever
	// silently diverging from Mul/Sqr/Add/Sub/Shift.
	t.Run("MulSafe matches Mul on valid input", func(t *testing.T) {
		t.Parallel()
		n := 5
		a := make(fermat, n+1)
		b := make(fermat, n+1)
		for i := 0; i < n; i++ {
			a[i] = big.Word(i*7 + 3)
			b[i] = big.Word(i*11 + 5)
		}
		bufRef := make(fermat, 8*n)
		bufSafe := make(fermat, 8*n)
		ref := bufRef.Mul(a, b)
		got, err := bufSafe.MulSafe(a, b)
		if err != nil {
			t.Fatalf("MulSafe on valid input returned error: %v", err)
		}
		if len(ref) != len(got) {
			t.Fatalf("MulSafe length mismatch with Mul: %d vs %d", len(got), len(ref))
		}
		for i := range ref {
			if ref[i] != got[i] {
				t.Fatalf("MulSafe diverges from Mul at word %d: got %x, want %x", i, got[i], ref[i])
			}
		}
	})
}

// TestShrVU verifies pure-Go shrVU both out-of-place and in-place against
// big.Int.Rsh across all valid bit shifts [0, _W-1] (PERF-04, ANOM-09).
func TestShrVU(t *testing.T) {
	t.Parallel()
	if got := shrVU(nil, nil, 3); got != 0 {
		t.Fatalf("shrVU(nil, nil, 3) = %#x, want 0", got)
	}

	rng := rand.New(rand.NewSource(20261204))
	for _, length := range []int{1, 2, 5, 17, 64} {
		x := make([]Word, length)
		for i := range x {
			x[i] = Word(rng.Uint64())
		}
		xBig := new(big.Int).SetBits(append([]Word(nil), x...))

		for _, s := range []uint{0, 1, 7, 15, uint(_W / 2), uint(_W - 1)} {
			wantBig := new(big.Int).Rsh(xBig, s)
			wantRem := Word(0)
			if s > 0 {
				wantRem = x[0] << (uint(_W) - s)
			}

			// Out-of-place
			zOut := make([]Word, length)
			cOut := shrVU(zOut, x, s)
			if cOut != wantRem {
				t.Fatalf("len=%d s=%d out-of-place carry=%#x, want %#x", length, s, cOut, wantRem)
			}
			if got := new(big.Int).SetBits(zOut); got.Cmp(wantBig) != 0 {
				t.Fatalf("len=%d s=%d out-of-place value mismatch", length, s)
			}

			// In-place (z aliases x)
			zIn := append([]Word(nil), x...)
			cIn := shrVU(zIn, zIn, s)
			if cIn != wantRem {
				t.Fatalf("len=%d s=%d in-place carry=%#x, want %#x", length, s, cIn, wantRem)
			}
			if got := new(big.Int).SetBits(zIn); got.Cmp(wantBig) != 0 {
				t.Fatalf("len=%d s=%d in-place value mismatch", length, s)
			}
		}
	}
}

// TestFermatDivByPow2MatchesShift verifies that in-place divByPow2(k) agrees
// bit-for-bit with Shift(x, -int(k)) across zero, one, -1 (top word 1),
// all-ones, and pseudo-random residues for k = 0..16 (PERF-04, ANOM-10).
func TestFermatDivByPow2MatchesShift(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(9911))

	for _, n := range []int{1, 2, 4, 16, 35} {
		inputs := []fermat{
			make(fermat, n+1), // 0
			func() fermat { f := make(fermat, n+1); f[0] = 1; return f }(),
			func() fermat { f := make(fermat, n+1); f[n] = 1; return f }(), // 2^(n*_W) ≡ -1
			func() fermat {
				f := make(fermat, n+1)
				for i := 0; i < n; i++ {
					f[i] = ^big.Word(0)
				}
				return f
			}(), // 2^(n*_W)-1 ≡ -2
			func() fermat {
				f := make(fermat, n+1)
				for i := 0; i < n; i++ {
					f[i] = big.Word(rng.Uint64())
				}
				return f
			}(),
		}

		for idx, in := range inputs {
			for k := uint(0); k <= 16; k++ {
				want := make(fermat, n+1)
				want.Shift(in, -int(k))

				got := append(fermat(nil), in...)
				got.divByPow2(k)

				for j := range want {
					if got[j] != want[j] {
						t.Fatalf("n=%d case=%d k=%d word %d: got %#x, want %#x", n, idx, k, j, got[j], want[j])
					}
				}
			}
		}
	}
}

// TestFermatShiftFastPaths checks k == 0, multiples of 2*n*_W, word-aligned
// shifts (kb == 0), and negation shifts against big.Int arithmetic modulo
// 2^(n*_W)+1 (PERF-04, ANOM-09).
func TestFermatShiftFastPaths(t *testing.T) {
	t.Parallel()
	const n = 5
	mod := new(big.Int).Lsh(big.NewInt(1), uint(n*_W))
	mod.Add(mod, big.NewInt(1))

	x := fermat{0x12345678, ^big.Word(0), 0, 0xCAFEBABE, 7, 0}
	xBig := new(big.Int).SetBits(x)

	shifts := []int{0, 2 * n * _W, -2 * n * _W, _W, 2 * _W, n * _W, n*_W + _W, -_W, 13, -13}
	for _, k := range shifts {
		got := make(fermat, n+1)
		got.Shift(x, k)
		gotBig := new(big.Int).SetBits(got)
		gotBig.Mod(gotBig, mod)

		eff := k % (2 * n * _W)
		if eff < 0 {
			eff += 2 * n * _W
		}
		wantBig := new(big.Int).Lsh(xBig, uint(eff))
		wantBig.Mod(wantBig, mod)

		if gotBig.Cmp(wantBig) != 0 {
			t.Errorf("Shift(k=%d): got %s, want %s", k, gotBig, wantBig)
		}
	}
}

// TestBasicSqrCarryPropagation stresses single-pass diagonal carry propagation
// in basicSqr on all-ones and alternating ^Word(0)/0 inputs (PERF-04, ANOM-09).
func TestBasicSqrCarryPropagation(t *testing.T) {
	t.Parallel()
	patterns := []fermat{
		{^big.Word(0), ^big.Word(0), ^big.Word(0), ^big.Word(0)},
		{^big.Word(0), 0, ^big.Word(0), 0, ^big.Word(0)},
		{0, ^big.Word(0), 0, ^big.Word(0), 0, ^big.Word(0)},
		{^big.Word(0)},
		{1, 0, 0, ^big.Word(0), ^big.Word(0), 0, ^big.Word(0)},
	}
	for idx, x := range patterns {
		zMul := make(fermat, 2*len(x))
		zSqr := make(fermat, 2*len(x))
		basicMul(zMul, x, x)
		basicSqr(zSqr, x)
		for i := range zMul {
			if zSqr[i] != zMul[i] {
				t.Fatalf("pattern %d word %d: basicSqr=%#x, basicMul=%#x", idx, i, zSqr[i], zMul[i])
			}
		}
	}
}

// TestFermatMulToSqrToDirect verifies that mulTo and sqrTo writing directly
// into a disjoint dst match Mul/Sqr across small, threshold, large, short, and
// 2^(n*_W) boundary operands (PERF-04, ANOM-10).
func TestFermatMulToSqrToDirect(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(777))
	for _, n := range []int{2, 15, 29, 30, 31, 45} {
		// Standard random operands
		x := make(fermat, n+1)
		y := make(fermat, n+1)
		for i := 0; i < n; i++ {
			x[i] = big.Word(rng.Uint64())
			y[i] = big.Word(rng.Uint64())
		}

		scratch1 := make(fermat, 8*n+1)
		scratch2 := make(fermat, 8*n+1)
		dst := make(fermat, n+1)

		wantMul := scratch1.Mul(x, y)
		gotMul := scratch2.mulTo(dst, x, y)
		assertFermatEqual(t, gotMul, wantMul)
		assertFermatEqual(t, dst, wantMul)

		wantSqr := scratch1.Sqr(x)
		gotSqr := scratch2.sqrTo(dst, x)
		assertFermatEqual(t, gotSqr, wantSqr)
		assertFermatEqual(t, dst, wantSqr)

		// Boundary x = y = 2^(n*_W) where raw product has top word src[2*n] == 1
		neg1 := make(fermat, n+1)
		neg1[n] = 1
		wantNeg1 := scratch1.Mul(neg1, neg1)
		gotNeg1 := scratch2.mulTo(dst, neg1, neg1)
		assertFermatEqual(t, gotNeg1, wantNeg1)
		if gotNeg1[0] != 1 || gotNeg1[n] != 0 {
			t.Fatalf("n=%d: (-1)*(-1) mod (2^n+1) = %v, want 1", n, gotNeg1)
		}
	}
}

// TestFermatAddSubSecondOperandMismatchPanics verifies that Add and Sub guard
// len(z) != len(y) in addition to len(z) != len(x) so linkname assembly cannot
// read out of bounds (ANOM-15).
func TestFermatAddSubSecondOperandMismatchPanics(t *testing.T) {
	t.Parallel()
	z := make(fermat, 5)
	x := make(fermat, 5)
	shortY := make(fermat, 3)

	t.Run("Add panics on len(z) != len(y)", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r != "Add: len(z) != len(y)" {
				t.Fatalf("got panic %v, want %q", r, "Add: len(z) != len(y)")
			}
		}()
		z.Add(x, shortY)
	})

	t.Run("Sub panics on len(z) != len(y)", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r != "fermat.Sub: len(z) != len(y)" {
				t.Fatalf("got panic %v, want %q", r, "fermat.Sub: len(z) != len(y)")
			}
		}()
		z.Sub(x, shortY)
	})
}

// TestShrVUAndShlVUMultipleOfWordSize verifies that shift counts equal to
// multiples of _W behave identically to s == 0 without corrupting z (ANOM-15).
func TestShrVUAndShlVUMultipleOfWordSize(t *testing.T) {
	t.Parallel()
	x := []Word{0x1111, 0x2222, 0x3333, 0x4444, 0x5555, 0x6666}
	for _, s := range []uint{uint(_W), 2 * uint(_W)} {
		zR := make([]Word, len(x))
		if c := shrVU(zR, x, s); c != 0 {
			t.Fatalf("shrVU(s=%d) carry = %#x, want 0", s, c)
		}
		for i := range x {
			if zR[i] != x[i] {
				t.Fatalf("shrVU(s=%d) word %d = %#x, want %#x", s, i, zR[i], x[i])
			}
		}
		zL := make([]Word, len(x))
		if c := shlVU(zL, x, s); c != 0 {
			t.Fatalf("shlVU(s=%d) carry = %#x, want 0", s, c)
		}
		for i := range x {
			if zL[i] != x[i] {
				t.Fatalf("shlVU(s=%d) word %d = %#x, want %#x", s, i, zL[i], x[i])
			}
		}
	}
}

// TestTwistChunkIntoFermatAllBranches cross-validates twistChunkIntoFermat
// against fermat.Shift across empty, zero-shift, non-wrapping, wrapping,
// bit-shift, oversized-chunk, and negative-shift cases (PERF-16).
func TestTwistChunkIntoFermatAllBranches(t *testing.T) {
	t.Parallel()
	const n = 8
	chunks := []nat{
		nil,
		{1, 2, 3},
		{^big.Word(0), ^big.Word(0), ^big.Word(0), ^big.Word(0)},
		{0, 0, 1, 0},
		make(nat, n+1), // triggers len(chunk) > n fallback
	}
	chunks[4][0] = 7
	chunks[4][n] = 1

	shifts := []int{0, 1, 13, _W, 2 * _W, 4*_W + 7, 6*_W + 11, 7*_W + 3, n * _W, -17}
	for ci, ch := range chunks {
		for _, sh := range shifts {
			src := make(fermat, n+1)
			copy(src, ch)
			want := make(fermat, n+1)
			want.Shift(src, sh)

			got := make(fermat, n+1)
			for j := range got {
				got[j] = 0xDEADBEEF
			}
			twistChunkIntoFermat(got, ch, n, sh, nil)
			assertFermatEqual(t, got, want)

			// Verify non-empty chunk mismatch still panics.
			if ci == 1 && sh == 1 {
				panicked := false
				func() {
					defer func() { panicked = recover() != nil }()
					twistChunkIntoFermat(make(fermat, 2), ch, n, sh, nil)
				}()
				if !panicked {
					t.Fatal("expected panic on wrong dst length")
				}
			}
		}
	}
}

// BenchmarkFermatSqrVsMul benchmarks fermat.Sqr vs fermat.Mul at sizes
// below and above smallMulThreshold.
func BenchmarkFermatSqrVsMul(b *testing.B) {
	rng := rand.New(rand.NewSource(42))

	for _, n := range []int{10, 29, 30, 50} {
		x := make(fermat, n+1)
		for j := 0; j < n; j++ {
			x[j] = big.Word(rng.Uint64())
		}

		b.Run(fmt.Sprintf("n=%d/Mul", n), func(b *testing.B) {
			buf := make(fermat, 8*n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Mul(x, x)
			}
		})

		b.Run(fmt.Sprintf("n=%d/Sqr", n), func(b *testing.B) {
			buf := make(fermat, 8*n)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				buf.Sqr(x)
			}
		})
	}
}
