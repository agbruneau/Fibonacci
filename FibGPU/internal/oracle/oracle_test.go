package oracle_test

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

func TestFastDoublingModZeroAllocsAndIdentities(t *testing.T) {
	const testPrime uint64 = 5764607523034235009

	// Not parallel because testing.AllocsPerRun cannot run concurrently with other allocations.
	allocs := testing.AllocsPerRun(200, func() {
		fn, fnm1 := oracle.FastDoublingModPairUint64(100_000_000, testPrime)
		if fn == 0 && fnm1 == 0 {
			t.Fatal("unexpected zero pair")
		}
	})
	if allocs != 0 {
		t.Fatalf("FastDoublingModPairUint64 allocations = %v, want 0", allocs)
	}

	// Verify n=0 nega-Fibonacci boundary F(0)=0, F(-1)=1.
	fn0, fnm10 := oracle.FastDoublingModPairUint64(0, 1_000_000_007)
	if fn0 != 0 || fnm10 != 1 {
		t.Fatalf("n=0 pair = (%d, %d), want (0, 1)", fn0, fnm10)
	}
	if a1, b1 := oracle.FastDoublingModPairUint64(10, 1); a1 != 0 || b1 != 0 {
		t.Fatalf("mod=1 pair = (%d, %d), want (0, 0)", a1, b1)
	}

	// Verify against exact binary big.Int Fibonacci values for n = 0..200.
	pBig := new(big.Int).SetUint64(testPrime)
	a := big.NewInt(0)
	b := big.NewInt(1)
	for n := uint64(0); n <= 200; n++ {
		wantMod := new(big.Int).Mod(a, pBig).Uint64()
		gotMod := oracle.FastDoublingModUint64(n, testPrime)
		if gotMod != wantMod {
			t.Fatalf("n=%d mod %d = %d, want %d", n, testPrime, gotMod, wantMod)
		}
		a.Add(a, b)
		a, b = b, a
	}

	// Cassini identity: F(n+1)*F(n-1) - F(n)^2 = (-1)^n (mod p) for n = 0..1000.
	for n := uint64(0); n <= 1000; n++ {
		fn, fnm1 := oracle.FastDoublingModPairUint64(n, testPrime)
		fnp1 := (fn + fnm1) % testPrime
		lhs := new(big.Int).Mul(new(big.Int).SetUint64(fnp1), new(big.Int).SetUint64(fnm1))
		sq := new(big.Int).Mul(new(big.Int).SetUint64(fn), new(big.Int).SetUint64(fn))
		lhs.Sub(lhs, sq)
		lhs.Mod(lhs, pBig)
		want := uint64(1)
		if n%2 == 1 {
			want = testPrime - 1
		}
		if lhs.Uint64() != want {
			t.Fatalf("Cassini failed at n=%d: got=%d want=%d", n, lhs.Uint64(), want)
		}
	}

	// Binary Pisano period identity: pi(2^k) = 3 * 2^(k-1) for k = 2..20.
	for k := uint(2); k <= 20; k++ {
		mod2 := uint64(1) << k
		period := uint64(3) << (k - 1)
		fP, fPm1 := oracle.FastDoublingModPairUint64(period, mod2)
		fPp1 := (fP + fPm1) % mod2
		if fP != 0 || fPp1 != 1 {
			t.Fatalf("Pisano period failed at 2^%d (period=%d): (F(P), F(P+1))=(%d,%d)", k, period, fP, fPp1)
		}
	}

	// Divisibility identity: F(m) | F(k*m) => F(k*m) mod F(m) == 0.
	for m := uint64(3); m <= 40; m++ {
		fm := oracle.FastDoublingModUint64(m, 1<<62)
		for k := uint64(1); k <= 12; k++ {
			if got := oracle.FastDoublingModUint64(k*m, fm); got != 0 {
				t.Fatalf("divisibility F(%d) | F(%d) failed: rem=%d", m, k*m, got)
			}
		}
	}
}

func TestForbiddenPrimesAndChallengeSampling(t *testing.T) {
	t.Parallel()

	if len(oracle.ForbiddenPrimes) != 36 {
		t.Fatalf("len(ForbiddenPrimes) = %d, want 36", len(oracle.ForbiddenPrimes))
	}
	seen := make(map[uint64]struct{}, 36)
	for i, p := range oracle.ForbiddenPrimes {
		if _, dup := seen[p]; dup {
			t.Fatalf("duplicate ForbiddenPrimes[%d] = %d", i, p)
		}
		seen[p] = struct{}{}
		if !new(big.Int).SetUint64(p).ProbablyPrime(0) {
			t.Fatalf("ForbiddenPrimes[%d] = %d is not prime", i, p)
		}
		if !oracle.IsForbiddenPrime(p) {
			t.Fatalf("IsForbiddenPrime(%d) = false", p)
		}
	}
	for i := 3; i < 36; i++ {
		p := oracle.ForbiddenPrimes[i]
		if p >= (uint64(1)<<50) || (p-1)%(uint64(1)<<41) != 0 {
			t.Fatalf("FLINT prime [%d]=%d violates k*2^41+1 < 2^50", i, p)
		}
	}

	prdExample := []uint64{
		5764607523034235009, 6123456789012345773, 6891234567890123467, 7234567890123456823,
		7789012345678901279, 8123456789012345743, 8567890123456789067, 9123456789012345697,
	}
	for _, p := range prdExample {
		if !oracle.ValidateChallengePrime(p) {
			t.Errorf("PRD example prime %d failed ValidateChallengePrime", p)
		}
	}

	primes, err := oracle.DrawChallengePrimes(nil)
	if err != nil {
		t.Fatalf("DrawChallengePrimes: %v", err)
	}
	drawnSet := make(map[uint64]struct{}, 8)
	for _, p := range primes {
		if !oracle.ValidateChallengePrime(p) {
			t.Errorf("drawn prime %d failed ValidateChallengePrime", p)
		}
		if _, dup := drawnSet[p]; dup {
			t.Errorf("duplicate drawn prime %d", p)
		}
		drawnSet[p] = struct{}{}
	}

	if randPrimes, rErr := oracle.DrawChallengePrimes(rand.Reader); rErr != nil {
		t.Fatalf("DrawChallengePrimes(rand.Reader): %v", rErr)
	} else {
		for _, p := range randPrimes {
			if !oracle.ValidateChallengePrime(p) {
				t.Errorf("rand.Reader prime %d failed ValidateChallengePrime", p)
			}
		}
	}

	var customBuf bytes.Buffer
	for _, p := range prdExample {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], p)
		customBuf.Write(b[:])
	}
	detPrimes, dErr := oracle.DrawChallengePrimes(&customBuf)
	if dErr != nil {
		t.Fatalf("DrawChallengePrimes(deterministic): %v", dErr)
	}
	for i, want := range prdExample {
		if detPrimes[i] != want {
			t.Errorf("detPrimes[%d] = %d, want %d", i, detPrimes[i], want)
		}
	}

	if _, rErr := oracle.DrawChallengePrimes(bytes.NewReader(nil)); rErr == nil {
		t.Error("expected DrawChallengePrimes failure on empty reader")
	}

	for _, badP := range []uint64{
		0,
		2,
		oracle.MinChallengePrime - 1,
		oracle.MaxChallengePrimeExclusive,
		oracle.MinChallengePrime + 2,
		oracle.MinChallengePrime + 1,
		oracle.MinChallengePrime + 5,
		oracle.ForbiddenPrimes[2],
	} {
		if oracle.ValidateChallengePrime(badP) {
			t.Errorf("ValidateChallengePrime(%d) = true, want false", badP)
		}
	}
}
