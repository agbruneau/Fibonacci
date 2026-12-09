package main

import (
	"fmt"
	"math/big"
	"sync"
	"testing"
)

// knownFibHex contains hand-checked low-n Fibonacci values in base 16 (zero base 10).
var knownFibHex = map[uint64]string{
	0:   "0",
	1:   "1",
	2:   "1",
	3:   "2",
	4:   "3",
	5:   "5",
	10:  "37",
	20:  "1a6d",
	50:  "2ee333961",
	92:  "68a3dd8e61eccfbd",
	93:  "a94fad42221f2702",
	94:  "111f38ad0840bf6bf",
	100: "1333db76a7c594bfc3",
}

func TestFibBig(t *testing.T) {
	t.Parallel()
	ns := make([]uint64, 0, len(knownFibHex))
	for n := range knownFibHex {
		ns = append(ns, n)
	}
	for i := 1; i < len(ns); i++ {
		for j := i; j > 0 && ns[j-1] > ns[j]; j-- {
			ns[j-1], ns[j] = ns[j], ns[j-1]
		}
	}

	for _, n := range ns {
		expectedHex := knownFibHex[n]
		t.Run(fmt.Sprintf("F(%d)", n), func(t *testing.T) {
			result := fibBig(n)
			if got := result.Text(16); got != expectedHex {
				t.Errorf("fibBig(%d) = 0x%s, want 0x%s", n, got, expectedHex)
			}
		})
	}
}

func TestFibBig_Properties(t *testing.T) {
	t.Parallel()
	t.Run("F(n) + F(n+1) = F(n+2)", func(t *testing.T) {
		for n := uint64(0); n < 50; n++ {
			fn := fibBig(n)
			fn1 := fibBig(n + 1)
			fn2 := fibBig(n + 2)

			sum := new(big.Int).Add(fn, fn1)
			if sum.Cmp(fn2) != 0 {
				t.Errorf("F(%d) + F(%d) != F(%d)", n, n+1, n+2)
			}
		}
	})

	t.Run("F(n) is monotonically increasing for n >= 1", func(t *testing.T) {
		prev := fibBig(1)
		for n := uint64(2); n <= 100; n++ {
			curr := fibBig(n)
			if curr.Cmp(prev) < 0 {
				t.Errorf("F(%d) < F(%d), should be increasing", n, n-1)
			}
			prev = curr
		}
	})
}

func TestFibBig_LargeValues(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping large value tests in short mode")
	}

	// Verify F(1000) via recurrence and exact bitlen (694 bits).
	f998 := fibBig(998)
	f999 := fibBig(999)
	f1000 := fibBig(1000)
	if f1000.BitLen() != 694 {
		t.Fatalf("F(1000) BitLen = %d, want 694", f1000.BitLen())
	}
	if sum := new(big.Int).Add(f998, f999); sum.Cmp(f1000) != 0 {
		t.Errorf("F(998) + F(999) != F(1000)")
	}
}

func TestFibBig_FFTBound(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping FFT-bound test in short mode")
	}

	const n uint64 = 800_000
	const fftThresholdBits = 500_000

	var fn, fn1, fn2 *big.Int
	var wg sync.WaitGroup
	wg.Add(3)
	go func() { defer wg.Done(); fn = fibBig(n) }()
	go func() { defer wg.Done(); fn1 = fibBig(n - 1) }()
	go func() { defer wg.Done(); fn2 = fibBig(n - 2) }()
	wg.Wait()

	if fn.BitLen() < fftThresholdBits {
		t.Fatalf("F(%d) has %d bits, expected >= %d (FFT-bound precondition)",
			n, fn.BitLen(), fftThresholdBits)
	}

	sum := new(big.Int).Add(fn1, fn2)
	if sum.Cmp(fn) != 0 {
		t.Errorf("F(%d-1) + F(%d-2) != F(%d): identity violated (mismatch at %d bits)",
			n, n, n, fn.BitLen())
	}
}

func TestFibBig_FFTBound_IdentityMatchesSmall(t *testing.T) {
	t.Parallel()
	for _, n := range []uint64{100, 1_000, 10_000} {
		t.Run(fmt.Sprintf("F(%d)_identity", n), func(t *testing.T) {
			fn := fibBig(n)
			fn1 := fibBig(n - 1)
			fn2 := fibBig(n - 2)
			sum := new(big.Int).Add(fn1, fn2)
			if sum.Cmp(fn) != 0 {
				t.Errorf("identity violated at n=%d", n)
			}
		})
	}
}
