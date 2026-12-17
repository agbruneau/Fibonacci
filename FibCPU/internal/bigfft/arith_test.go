package bigfft

import (
	"math/big"
	"math/rand"
	"testing"
)

// ─────────────────────────────────────────────────────────────────────────────
// Test Utilities
// ─────────────────────────────────────────────────────────────────────────────

// generateRandomWords creates a slice of random words for testing.
func generateRandomWords(n int, seed int64) []Word {
	r := rand.New(rand.NewSource(seed))
	words := make([]Word, n)
	for i := range words {
		words[i] = Word(r.Uint64())
	}
	return words
}

// copyWords creates a copy of a word slice.
func copyWords(src []Word) []Word {
	dst := make([]Word, len(src))
	copy(dst, src)
	return dst
}

// ─────────────────────────────────────────────────────────────────────────────
// Correctness Tests for AddVV
// ─────────────────────────────────────────────────────────────────────────────

func TestAddVV_Correctness(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name string
		size int
	}{
		{"Empty", 0},
		{"Single", 1},
		{"Small", 4},
		{"Medium", 16},
		{"Large", 64},
		{"XLarge", 256},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.size == 0 {
				// Test empty case
				c := AddVV(nil, nil, nil)
				if c != 0 {
					t.Errorf("Empty AddVV returned carry %d, expected 0", c)
				}
				return
			}

			x := generateRandomWords(tc.size, 42)
			y := generateRandomWords(tc.size, 43)

			// Direct internal kernel vs public API
			zRef := make([]Word, tc.size)
			cRef := addVV(zRef, x, y)

			// Test via public API
			zTest := make([]Word, tc.size)
			cTest := AddVV(zTest, x, y)

			// Compare results
			if cRef != cTest {
				t.Errorf("Carry mismatch: ref=%d, test=%d", cRef, cTest)
			}
			for i := range zRef {
				if zRef[i] != zTest[i] {
					t.Errorf("Result mismatch at index %d: ref=%x, test=%x", i, zRef[i], zTest[i])
				}
			}
		})
	}
}

func TestAddVV_CarryPropagation(t *testing.T) {
	t.Parallel()
	// Test carry propagation with all 1s
	size := 8
	x := make([]Word, size)
	y := make([]Word, size)

	// x = all 1s (max value per word)
	// y = 1 in first position
	// Should produce carry chain
	for i := range x {
		x[i] = ^Word(0)
	}
	y[0] = 1

	zRef := make([]Word, size)
	cRef := addVV(zRef, x, y)

	zTest := make([]Word, size)
	cTest := AddVV(zTest, x, y)

	if cRef != cTest {
		t.Errorf("Carry chain mismatch: ref=%d, test=%d", cRef, cTest)
	}
	for i := range zRef {
		if zRef[i] != zTest[i] {
			t.Errorf("Result mismatch at index %d: ref=%x, test=%x", i, zRef[i], zTest[i])
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Correctness Tests for SubVV
// ─────────────────────────────────────────────────────────────────────────────

func TestSubVV_Correctness(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name string
		size int
	}{
		{"Empty", 0},
		{"Single", 1},
		{"Small", 4},
		{"Medium", 16},
		{"Large", 64},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.size == 0 {
				c := SubVV(nil, nil, nil)
				if c != 0 {
					t.Errorf("Empty SubVV returned borrow %d, expected 0", c)
				}
				return
			}

			x := generateRandomWords(tc.size, 42)
			y := generateRandomWords(tc.size, 43)

			zRef := make([]Word, tc.size)
			cRef := subVV(zRef, x, y)

			zTest := make([]Word, tc.size)
			cTest := SubVV(zTest, x, y)

			if cRef != cTest {
				t.Errorf("Borrow mismatch: ref=%d, test=%d", cRef, cTest)
			}
			for i := range zRef {
				if zRef[i] != zTest[i] {
					t.Errorf("Result mismatch at index %d: ref=%x, test=%x", i, zRef[i], zTest[i])
				}
			}
		})
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Correctness Tests for AddMulVVW
// ─────────────────────────────────────────────────────────────────────────────

func TestAddMulVVW_Correctness(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name string
		size int
	}{
		{"Empty", 0},
		{"Single", 1},
		{"Small", 4},
		{"Medium", 16},
		{"Large", 64},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.size == 0 {
				c := AddMulVVW(nil, nil, 0)
				if c != 0 {
					t.Errorf("Empty AddMulVVW returned carry %d, expected 0", c)
				}
				return
			}

			x := generateRandomWords(tc.size, 42)
			y := Word(rand.New(rand.NewSource(44)).Uint64())

			// Initialize z with random values (accumulator)
			zRef := generateRandomWords(tc.size, 45)
			zTest := copyWords(zRef)

			cRef := addMulVVW(zRef, x, y)
			cTest := AddMulVVW(zTest, x, y)

			if cRef != cTest {
				t.Errorf("Carry mismatch: ref=%d, test=%d", cRef, cTest)
			}
			for i := range zRef {
				if zRef[i] != zTest[i] {
					t.Errorf("Result mismatch at index %d: ref=%x, test=%x", i, zRef[i], zTest[i])
				}
			}
		})
	}
}

func TestAddMulVVW_SpecialCases(t *testing.T) {
	t.Parallel()
	size := 8

	t.Run("MultiplyByZero", func(t *testing.T) {
		t.Parallel()
		x := generateRandomWords(size, 42)
		z := generateRandomWords(size, 43)
		zOriginal := copyWords(z)

		c := AddMulVVW(z, x, 0)

		// Multiplying by zero should leave z unchanged and return 0 carry
		if c != 0 {
			t.Errorf("Multiply by zero carry: got %d, expected 0", c)
		}
		for i := range z {
			if z[i] != zOriginal[i] {
				t.Errorf("z changed at index %d: got %x, expected %x", i, z[i], zOriginal[i])
			}
		}
	})

	t.Run("MultiplyByOne", func(t *testing.T) {
		t.Parallel()
		x := generateRandomWords(size, 42)
		z := make([]Word, size) // Start with zeros

		c := AddMulVVW(z, x, 1)

		// Multiplying by one should give z = x (plus original z, which is 0)
		// The carry depends on whether any addition overflows
		_ = c // Carry might be non-zero for large x values
		for i := range z {
			if z[i] != x[i] {
				t.Errorf("Multiply by one mismatch at index %d: got %x, expected %x", i, z[i], x[i])
			}
		}
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Benchmarks
// ─────────────────────────────────────────────────────────────────────────────

func BenchmarkAddVV(b *testing.B) {
	b.ReportAllocs()
	sizes := []int{8, 64, 256, 1024, 4096}

	for _, size := range sizes {
		x := generateRandomWords(size, 42)
		y := generateRandomWords(size, 43)
		z := make([]Word, size)

		b.Run(itoa(size), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				AddVV(z, x, y)
			}
		})
	}
}

func BenchmarkSubVV(b *testing.B) {
	b.ReportAllocs()
	sizes := []int{8, 64, 256, 1024, 4096}

	for _, size := range sizes {
		x := generateRandomWords(size, 42)
		y := generateRandomWords(size, 43)
		z := make([]Word, size)

		b.Run(itoa(size), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				SubVV(z, x, y)
			}
		})
	}
}

func BenchmarkAddMulVVW(b *testing.B) {
	b.ReportAllocs()
	sizes := []int{8, 64, 256, 1024, 4096}

	for _, size := range sizes {
		x := generateRandomWords(size, 42)
		yBits := uint64(0x123456789ABCDEF0)
		y := Word(yBits) // run-time conversion: truncates on 32-bit instead of failing to compile
		z := make([]Word, size)

		b.Run(itoa(size), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				// Reset z for fair comparison
				for j := range z {
					z[j] = 0
				}
				AddMulVVW(z, x, y)
			}
		})
	}
}

// itoa converts int to string (simple helper to avoid strconv import)
func itoa(n int) string {
	return big.NewInt(int64(n)).String()
}

// ─────────────────────────────────────────────────────────────────────────────
// Integration Tests with big.Int
// ─────────────────────────────────────────────────────────────────────────────

func TestIntegrationWithBigInt(t *testing.T) {
	t.Parallel()
	// Test that our implementations produce results compatible with big.Int

	t.Run("Addition", func(t *testing.T) {
		x := big.NewInt(0).SetBits(generateRandomWords(16, 42))
		y := big.NewInt(0).SetBits(generateRandomWords(16, 43))

		expected := new(big.Int).Add(x, y)

		// Manual addition using our function
		xWords := x.Bits()
		yWords := y.Bits()
		maxLen := len(xWords)
		if len(yWords) > maxLen {
			maxLen = len(yWords)
		}

		// Pad to same length
		xPadded := make([]Word, maxLen)
		yPadded := make([]Word, maxLen)
		copy(xPadded, xWords)
		copy(yPadded, yWords)

		zWords := make([]Word, maxLen+1)
		c := AddVV(zWords[:maxLen], xPadded, yPadded)
		zWords[maxLen] = c

		result := big.NewInt(0).SetBits(zWords)

		if expected.Cmp(result) != 0 {
			t.Errorf("Addition mismatch:\nexpected: %s\ngot: %s", expected.String(), result.String())
		}
	})
}

// TestAddVWSubVWParity verifies addVW and subVW across empty, carry-free
// early-exit, full carry/borrow propagation, out-of-place, and in-place
// aliasing cases (PERF-16).
func TestAddVWSubVWParity(t *testing.T) {
	t.Parallel()

	if c := addVW(nil, nil, 7); c != 7 {
		t.Fatalf("addVW(nil, nil, 7) = %d, want 7", c)
	}
	if b := subVW(nil, nil, 7); b != 7 {
		t.Fatalf("subVW(nil, nil, 7) = %d, want 7", b)
	}

	x := []Word{10, 20, 30, 40}
	zOut := make([]Word, len(x))
	if c := addVW(zOut, x, 5); c != 0 || zOut[0] != 15 || zOut[3] != 40 {
		t.Fatalf("addVW out-of-place early-exit got c=%d z=%v", c, zOut)
	}
	if b := subVW(zOut, zOut, 5); b != 0 || zOut[0] != 10 || zOut[3] != 40 {
		t.Fatalf("subVW in-place early-exit got b=%d z=%v", b, zOut)
	}

	// Full carry chain & borrow chain.
	allMax := []Word{^Word(0), ^Word(0), ^Word(0)}
	zCarry := make([]Word, len(allMax))
	if c := addVW(zCarry, allMax, 1); c != 1 || zCarry[0] != 0 || zCarry[2] != 0 {
		t.Fatalf("addVW full carry chain got c=%d z=%v", c, zCarry)
	}
	allZero := []Word{0, 0, 0}
	zBorrow := make([]Word, len(allZero))
	if b := subVW(zBorrow, allZero, 1); b != 1 || zBorrow[0] != ^Word(0) || zBorrow[2] != ^Word(0) {
		t.Fatalf("subVW full borrow chain got b=%d z=%v", b, zBorrow)
	}
}

// TestArithKernels_BigIntOracle cross-checks every pure-Go arithmetic kernel
// (AddVV, SubVV, addVW, subVW, shlVU, AddMulVVW) against math/big across sizes
// covering 4x unrolled loops and remainder tails (0, 1, 2, 3, 4, 5, 7, 13, 65).
func TestArithKernels_BigIntOracle(t *testing.T) {
	t.Parallel()

	sizes := []int{0, 1, 2, 3, 4, 5, 7, 8, 9, 13, 16, 17, 65}
	for _, n := range sizes {
		x := generateRandomWords(n, int64(100+n))
		y := generateRandomWords(n, int64(200+n))
		xBig := new(big.Int).SetBits(copyWords(x))
		yBig := new(big.Int).SetBits(copyWords(y))

		// AddVV
		zAdd := make([]Word, n+1)
		zAdd[n] = AddVV(zAdd[:n], x, y)
		gotAdd := new(big.Int).SetBits(zAdd)
		wantAdd := new(big.Int).Add(xBig, yBig)
		if gotAdd.Cmp(wantAdd) != 0 {
			t.Fatalf("n=%d AddVV mismatch", n)
		}

		// SubVV (ensure hi >= lo so oracle matches without two's complement)
		hi, lo, hiBig, loBig := x, y, xBig, yBig
		if xBig.Cmp(yBig) < 0 {
			hi, lo, hiBig, loBig = y, x, yBig, xBig
		}
		zSub := make([]Word, n)
		borrow := SubVV(zSub, hi, lo)
		if borrow != 0 {
			t.Fatalf("n=%d SubVV unexpected borrow %d", n, borrow)
		}
		gotSub := new(big.Int).SetBits(zSub)
		wantSub := new(big.Int).Sub(hiBig, loBig)
		if gotSub.Cmp(wantSub) != 0 {
			t.Fatalf("n=%d SubVV mismatch", n)
		}

		// shlVU for several shift counts including 0, 1, 17, _W-1
		for _, s := range []uint{0, 1, 17, _W - 1} {
			zShl := make([]Word, n+1)
			zShl[n] = shlVU(zShl[:n], x, s)
			gotShl := new(big.Int).SetBits(zShl)
			wantShl := new(big.Int).Lsh(xBig, s)
			if gotShl.Cmp(wantShl) != 0 {
				t.Fatalf("n=%d s=%d shlVU mismatch", n, s)
			}
		}

		// AddMulVVW: z + x*w
		wBits := uint64(0x9E3779B97F4A7C15)
		w := Word(wBits) // runtime conversion: truncates cleanly on 32-bit
		acc := generateRandomWords(n, int64(300+n))
		accBig := new(big.Int).SetBits(copyWords(acc))
		zMul := make([]Word, n+1)
		copy(zMul[:n], acc)
		zMul[n] = AddMulVVW(zMul[:n], x, w)
		gotMul := new(big.Int).SetBits(zMul)
		wantMul := new(big.Int).Mul(xBig, new(big.Int).SetUint64(uint64(w)))
		wantMul.Add(wantMul, accBig)
		if gotMul.Cmp(wantMul) != 0 {
			t.Fatalf("n=%d AddMulVVW mismatch", n)
		}
	}
}
