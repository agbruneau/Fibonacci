package oracle_test

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/oracle"
)

type goldenEntry struct {
	N      uint64 `json:"n"`
	Result string `json:"result"`
}

func loadFibCPUGolden(t *testing.T) []goldenEntry {
	t.Helper()
	path := filepath.Join("..", "..", "..", "FibCPU", "internal", "fibonacci", "testdata", "fibonacci_golden.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read FibCPU golden file %s: %v", path, err)
	}
	var entries []goldenEntry
	if uErr := json.Unmarshal(data, &entries); uErr != nil {
		t.Fatalf("unmarshal golden JSON: %v", uErr)
	}
	if len(entries) != 26 {
		t.Fatalf("expected 26 FibCPU golden cases, got %d", len(entries))
	}
	return entries
}

func TestFastDoublingModZeroAllocsAndIdentities(t *testing.T) {
	// Not parallel because testing.AllocsPerRun cannot run concurrently with other allocations.
	allocs := testing.AllocsPerRun(200, func() {
		fn, fnm1 := oracle.FastDoublingModPairUint64(100_000_000, oracle.Mod10e18)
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
	if oracle.FormatMod10e18(0) != "000000000000000000" {
		t.Fatalf("FormatMod10e18(0) = %s", oracle.FormatMod10e18(0))
	}
	if oracle.FormatMod10e18(10) != "000000000000000055" {
		t.Fatalf("FormatMod10e18(10) = %s", oracle.FormatMod10e18(10))
	}
	if oracle.FormatMod10e18(100_000_000_000) != "037656499560546875" {
		t.Fatalf("FormatMod10e18(10^11) = %s", oracle.FormatMod10e18(100_000_000_000))
	}

	// Verify against all 26 FibCPU golden entries (independent external truth).
	modBig := new(big.Int).SetUint64(oracle.Mod10e18)
	for _, tc := range loadFibCPUGolden(t) {
		val, ok := new(big.Int).SetString(tc.Result, 10)
		if !ok {
			t.Fatalf("invalid golden decimal for n=%d", tc.N)
		}
		wantMod := new(big.Int).Mod(val, modBig).Uint64()
		gotMod := oracle.FastDoublingModUint64(tc.N, oracle.Mod10e18)
		if gotMod != wantMod {
			t.Errorf("n=%d mod 10^18 = %d, want %d", tc.N, gotMod, wantMod)
		}
	}

	// Cassini identity: F(n+1)*F(n-1) - F(n)^2 = (-1)^n (mod p) for n = 0..1000.
	p := uint64(5764607523034235009)
	pBig := new(big.Int).SetUint64(p)
	for n := uint64(0); n <= 1000; n++ {
		fn, fnm1 := oracle.FastDoublingModPairUint64(n, p)
		fnp1 := (fn + fnm1) % p
		lhs := new(big.Int).Mul(new(big.Int).SetUint64(fnp1), new(big.Int).SetUint64(fnm1))
		sq := new(big.Int).Mul(new(big.Int).SetUint64(fn), new(big.Int).SetUint64(fn))
		lhs.Sub(lhs, sq)
		lhs.Mod(lhs, pBig)
		want := uint64(1)
		if n%2 == 1 {
			want = p - 1
		}
		if lhs.Uint64() != want {
			t.Fatalf("Cassini failed at n=%d: got=%d want=%d", n, lhs.Uint64(), want)
		}
	}

	// Pisano period identity: pi(10^K) = 15 * 10^(K-1) for K = 3..6.
	mod10 := uint64(100)
	period := uint64(150)
	for k := 3; k <= 6; k++ {
		mod10 *= 10
		period *= 10
		fP, fPm1 := oracle.FastDoublingModPairUint64(period, mod10)
		fPp1 := (fP + fPm1) % mod10
		if fP != 0 || fPp1 != 1 {
			t.Fatalf("Pisano period failed at K=%d (period=%d, mod=%d): (F(P), F(P+1))=(%d,%d)", k, period, mod10, fP, fPp1)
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
	// First two are p1 and p2; third is p_int = 2^61-1; remaining 33 are k*2^41+1 < 2^50.
	for i := 3; i < 36; i++ {
		p := oracle.ForbiddenPrimes[i]
		if p >= (uint64(1)<<50) || (p-1)%(uint64(1)<<41) != 0 {
			t.Fatalf("FLINT prime [%d]=%d violates k*2^41+1 < 2^50", i, p)
		}
	}

	// PRD 4.2 example primes must all be valid challenge primes.
	prdExample := []uint64{
		5764607523034235009, 6123456789012345773, 6891234567890123467, 7234567890123456823,
		7789012345678901279, 8123456789012345743, 8567890123456789067, 9123456789012345697,
	}
	for _, p := range prdExample {
		if !oracle.ValidateChallengePrime(p) {
			t.Errorf("PRD example prime %d failed ValidateChallengePrime", p)
		}
	}

	// Rejection sampling produces 8 distinct valid primes in [2^62, 2^63).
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

	// Explicit crypto/rand.Reader exercises the batched fast path (GO-PERF-07).
	if randPrimes, rErr := oracle.DrawChallengePrimes(rand.Reader); rErr != nil {
		t.Fatalf("DrawChallengePrimes(rand.Reader): %v", rErr)
	} else {
		for _, p := range randPrimes {
			if !oracle.ValidateChallengePrime(p) {
				t.Errorf("rand.Reader prime %d failed ValidateChallengePrime", p)
			}
		}
	}

	// Deterministic custom reader exercises the exact unbatched 8-byte read path.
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

	// Deterministic failing reader triggers clean error.
	if _, rErr := oracle.DrawChallengePrimes(bytes.NewReader(nil)); rErr == nil {
		t.Error("expected DrawChallengePrimes failure on empty reader")
	}

	for _, badP := range []uint64{
		0,
		2,
		oracle.MinChallengePrime - 1,
		oracle.MaxChallengePrimeExclusive,
		oracle.MinChallengePrime + 2, // even composite in range
		oracle.MinChallengePrime + 1, // 2^62+1 is composite (divisible by 5)
		oracle.MinChallengePrime + 5, // divisible by 3
		oracle.ForbiddenPrimes[2],
	} {
		if oracle.ValidateChallengePrime(badP) {
			t.Errorf("ValidateChallengePrime(%d) = true, want false", badP)
		}
	}
}
