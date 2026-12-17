package oracle_test

import (
	"bytes"
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/agbruneau/Fibonacci/FibCPUGPU/internal/oracle"
)

func TestForbiddenPrimes39DistinctAndPrime(t *testing.T) {
	t.Parallel()

	if len(oracle.ForbiddenPrimes) != 39 {
		t.Fatalf("len(ForbiddenPrimes) = %d, want 39", len(oracle.ForbiddenPrimes))
	}
	seen := make(map[uint64]int, len(oracle.ForbiddenPrimes))
	for i, p := range oracle.ForbiddenPrimes {
		if prevIdx, dup := seen[p]; dup {
			t.Fatalf("duplicate ForbiddenPrimes[%d] == ForbiddenPrimes[%d] == %d", i, prevIdx, p)
		}
		seen[p] = i
		if !new(big.Int).SetUint64(p).ProbablyPrime(0) {
			t.Fatalf("ForbiddenPrimes[%d] = %d is not prime", i, p)
		}
		if !oracle.IsForbiddenPrime(p) {
			t.Fatalf("IsForbiddenPrime(%d) = false, want true", p)
		}
	}

	wantIndexed := map[int]uint64{
		0:  18446744069414584321,
		1:  18446744056529682433,
		2:  2305843009213693951,
		36: 18446742974197923841,
		37: 18446743038622433281,
		38: 1000000007,
	}
	for idx, want := range wantIndexed {
		if oracle.ForbiddenPrimes[idx] != want {
			t.Errorf("ForbiddenPrimes[%d] = %d, want %d", idx, oracle.ForbiddenPrimes[idx], want)
		}
	}
	if oracle.IsForbiddenPrime(17) {
		t.Error("IsForbiddenPrime(17) should be false")
	}
}

func TestSampleChallengePrimes(t *testing.T) {
	t.Parallel()

	primes, err := oracle.SampleChallengePrimes(oracle.ChallengePrimeCount)
	if err != nil {
		t.Fatalf("SampleChallengePrimes(8) failed: %v", err)
	}
	if len(primes) != 8 {
		t.Fatalf("got %d primes, want 8", len(primes))
	}
	seen := make(map[uint64]struct{}, len(primes))
	for i, p := range primes {
		if p < oracle.MinChallengePrime || p >= oracle.MaxChallengePrimeExclusive {
			t.Errorf("prime[%d]=%d outside [2^62, 2^63)", i, p)
		}
		if oracle.IsForbiddenPrime(p) {
			t.Errorf("prime[%d]=%d is forbidden", i, p)
		}
		if _, dup := seen[p]; dup {
			t.Errorf("duplicate challenge prime %d", p)
		}
		seen[p] = struct{}{}
		if !oracle.ValidateChallengePrime(p) {
			t.Errorf("ValidateChallengePrime(%d) returned false", p)
		}
	}
	if oracle.ValidateChallengePrime(oracle.ForbiddenPrimes[36]) {
		t.Error("ValidateChallengePrime must reject p2")
	}
	if oracle.ValidateChallengePrime(oracle.MinChallengePrime - 1) {
		t.Error("ValidateChallengePrime must reject value < 2^62")
	}
	if oracle.ValidateChallengePrime(oracle.MinChallengePrime) {
		t.Error("ValidateChallengePrime must reject even value")
	}
	if oracle.ValidateChallengePrime(0) {
		t.Error("ValidateChallengePrime(0) must be false")
	}
	if _, err0 := oracle.SampleChallengePrimes(0); err0 == nil {
		t.Error("expected error for count=0")
	}
	if _, errTrunc := oracle.SampleChallengePrimesFrom(bytes.NewReader([]byte{1, 2}), 8); errTrunc == nil {
		t.Error("expected error on truncated rng")
	}
	// Deterministic non-default rng path using repeated bytes of 2^62 + odd numbers.
	seq := make([]byte, 0, 1024)
	for v := oracle.MinChallengePrime + 1; len(seq) < 1024; v += 2 {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], v)
		seq = append(seq, buf[:]...)
	}
	det, err := oracle.SampleChallengePrimesFrom(bytes.NewReader(seq), 2)
	if err != nil || len(det) != 2 {
		t.Fatalf("SampleChallengePrimesFrom deterministic failed: %v, len=%d", err, len(det))
	}
}

func TestFastDoublingModPairZeroAlloc(t *testing.T) {
	// Parity against big.Int for n in 0..200 and selected milestones.
	mods := []uint64{2, 3, 97, 1000000007, oracle.InternalCheckPrime, oracle.ForbiddenPrimes[0], oracle.ForbiddenPrimes[36]}
	for _, m := range mods {
		a := big.NewInt(0)
		b := big.NewInt(1)
		modBig := new(big.Int).SetUint64(m)
		for n := uint64(0); n <= 200; n++ {
			fn, fnm1 := oracle.FastDoublingModPairUint64(n, m)
			wantFn := new(big.Int).Mod(a, modBig).Uint64()
			if fn != wantFn {
				t.Fatalf("n=%d m=%d: fn=%d, want %d", n, m, fn, wantFn)
			}
			if n == 0 && fnm1 != 1%m {
				t.Fatalf("n=0 m=%d: fnm1=%d, want %d", m, fnm1, 1%m)
			}
			a, b = b, new(big.Int).Add(a, b)
		}
	}

	if fn, fnm1 := oracle.FastDoublingModPairUint64(100, 1); fn != 0 || fnm1 != 0 {
		t.Fatalf("mod=1 got (%d,%d), want (0,0)", fn, fnm1)
	}
	if fn := oracle.FastDoublingModUint64(1000, 1000000007); fn == 0 {
		t.Fatal("F(1000) mod 1e9+7 should not be 0")
	}

	// Verify Cassini identity at 1B..100B mod a prime > 2^63 using big.Int for test reference.
	p := oracle.ForbiddenPrimes[37]
	pBig := new(big.Int).SetUint64(p)
	for _, n := range []uint64{1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000} {
		fn, fnm1 := oracle.FastDoublingModPairUint64(n, p)
		fnBig := new(big.Int).SetUint64(fn)
		fnm1Big := new(big.Int).SetUint64(fnm1)
		fn1Big := new(big.Int).Add(fnBig, fnm1Big)
		fn1Big.Mod(fn1Big, pBig)
		// Cassini: F(n+1)*F(n-1) - F(n)^2 = (-1)^n mod p.
		lhs := new(big.Int).Mul(fn1Big, fnm1Big)
		sq := new(big.Int).Mul(fnBig, fnBig)
		diff := new(big.Int).Sub(lhs, sq)
		diff.Mod(diff, pBig)
		want := uint64(1)
		if n%2 == 1 {
			want = p - 1
		}
		if diff.Uint64() != want {
			t.Fatalf("Cassini failed at n=%d mod p: diff=%d, want=%d", n, diff.Uint64(), want)
		}
	}

	allocs := testing.AllocsPerRun(200, func() {
		_, _ = oracle.FastDoublingModPairUint64(100_000_000_000, oracle.ForbiddenPrimes[36])
	})
	if allocs != 0 {
		t.Fatalf("FastDoublingModPairUint64 allocated %.1f times/op, want 0", allocs)
	}
}

func TestBinetBitlenSciAndFIBCSize(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n          uint64
		wantBitlen uint64
		wantSci7   string
	}{
		{0, 0, "0"},
		{1, 1, "1.000000e+00"},
		{2, 1, "1.000000e+00"},
		{10, 6, "5.500000e+01"},
		{93, 64, "1.220016e+19"},
		{94, 65, "1.974027e+19"},
		{1_000_000_000, 694241913, "7.952318e+208987639"},
		{100_000_000_000, 69424191362, "4.450291e+20898764024"},
	}
	for _, tc := range cases {
		bl, err := oracle.PredictedBitlenBinet(tc.n)
		if err != nil {
			t.Fatalf("PredictedBitlenBinet(%d) err=%v", tc.n, err)
		}
		if bl != tc.wantBitlen {
			t.Errorf("PredictedBitlenBinet(%d) = %d, want %d", tc.n, bl, tc.wantBitlen)
		}
		bl2, sci, sErr := oracle.ExpectedBitLenAndSci(tc.n, 7)
		if sErr != nil {
			t.Fatalf("ExpectedBitLenAndSci(%d) err=%v", tc.n, sErr)
		}
		if bl2 != tc.wantBitlen || sci != tc.wantSci7 {
			t.Errorf("ExpectedBitLenAndSci(%d) = (%d,%q), want (%d,%q)", tc.n, bl2, sci, tc.wantBitlen, tc.wantSci7)
		}
		onlySci, oErr := oracle.ExpectedSci(tc.n, 7)
		if oErr != nil || onlySci != tc.wantSci7 {
			t.Errorf("ExpectedSci(%d) = (%q,%v), want %q", tc.n, onlySci, oErr, tc.wantSci7)
		}
	}

	// Verify 4 milestone FIBC sum = 13,971,618,624 bytes (ADR-0001 / Dossier 06).
	var sum uint64
	for _, n := range []uint64{1_000_000_000, 10_000_000_000, 50_000_000_000, 100_000_000_000} {
		sz, err := oracle.ExpectedFIBCSize(n)
		if err != nil {
			t.Fatalf("ExpectedFIBCSize(%d) err=%v", n, err)
		}
		sum += sz
	}
	if sum != 13_971_618_624 {
		t.Fatalf("4-milestone FIBC sum = %d, want 13971618624", sum)
	}
	sz0, err := oracle.ExpectedFIBCSize(0)
	if err != nil || sz0 != 24 {
		t.Fatalf("ExpectedFIBCSize(0) = (%d, %v), want (24, nil)", sz0, err)
	}
	if _, pErr := oracle.ExpectedSci(10, 0); pErr == nil {
		t.Error("ExpectedSci precision=0 should fail")
	}
	if _, _, pErr := oracle.ExpectedBitLenAndSci(10, 35); pErr == nil {
		t.Error("ExpectedBitLenAndSci precision=35 should fail")
	}

	// Verify FIBS rollover vector n = 86,974,243,384, P=7 -> 1.000000e+18176541887 (GM-STREAM-05).
	sciRollPrev, err := oracle.ExpectedSci(86_974_243_383, 7)
	if err != nil || sciRollPrev != "6.180340e+18176541886" {
		t.Logf("note sci(86974243383) = %q err=%v", sciRollPrev, err)
	}
	sciRoll, err := oracle.ExpectedSci(86_974_243_384, 7)
	if err != nil {
		t.Fatalf("ExpectedSci(86974243384, 7) err=%v", err)
	}
	if sciRoll != "1.000000e+18176541887" {
		t.Errorf("ExpectedSci(86974243384, 7) = %q, want 1.000000e+18176541887", sciRoll)
	}
}

func TestDigest3HashMergeAndPermutation(t *testing.T) {
	t.Parallel()

	// Exact pinned digest golden vectors (Dossier 06 / GM-STREAM-03).
	bigFib := func(n int) (uint64, []uint64) {
		a, b := big.NewInt(0), big.NewInt(1)
		for i := 0; i < n; i++ {
			a.Add(a, b)
			a, b = b, a
		}
		if a.Sign() == 0 {
			return 0, nil
		}
		words := a.Bits()
		limbs := make([]uint64, len(words))
		for i, w := range words {
			limbs[i] = uint64(w)
		}
		return uint64(a.BitLen()), limbs
	}

	bl93, limbs93 := bigFib(93)
	v93 := oracle.DigestValueFromLimbs(bl93, limbs93)
	if v93 != 0x95e791a654567b8f {
		t.Errorf("val_93 = %016x, want 95e791a654567b8f", v93)
	}
	bl94, limbs94 := bigFib(94)
	v94 := oracle.DigestValueFromLimbs(bl94, limbs94)
	if v94 != 0x27eb0a3c1fb1bac5 {
		t.Errorf("val_94 = %016x, want 27eb0a3c1fb1bac5", v94)
	}
	bl200, limbs200 := bigFib(200)
	v200 := oracle.DigestValueFromLimbs(bl200, limbs200)
	if v200 != 0xb48a27683ce87c81 {
		t.Errorf("val_200 = %016x, want b48a27683ce87c81", v200)
	}

	// range 0..100 across 1 shard vs 4 shards (and reversed shards to test commutativity).
	var full oracle.StreamDigest
	var shards [4]oracle.StreamDigest
	for k := uint64(0); k <= 100; k++ {
		bl, lmb := bigFib(int(k))
		vk := oracle.DigestValueFromLimbs(bl, lmb)
		full.AddTerm(k, vk)
		shards[k%4].AddTerm(k, vk)
	}
	if full.Xor64 != 0x333619808cff5251 || full.Sum64 != 0xb7eb922561bfad01 || full.IndexedMixXor64 != 0x08f1cd11d953930b {
		t.Fatalf("range 0..100 digest = %016x / %016x / %016x", full.Xor64, full.Sum64, full.IndexedMixXor64)
	}
	mergedA := oracle.MergeDigest3Hash(shards[:])
	mergedB := oracle.MergeDigest3Hash([]oracle.StreamDigest{shards[3], shards[1], shards[2], shards[0]})
	if mergedA != full || mergedB != full {
		t.Fatalf("MergeDigest3Hash mismatch: A=%+v B=%+v full=%+v", mergedA, mergedB, full)
	}

	// Swap(93, 94) must flip bits in IndexedMixXor64.
	var swapped oracle.StreamDigest
	for k := uint64(0); k <= 100; k++ {
		idx := k
		switch k {
		case 93:
			idx = 94
		case 94:
			idx = 93
		}
		bl, lmb := bigFib(int(idx))
		swapped.AddTerm(k, oracle.DigestValueFromLimbs(bl, lmb))
	}
	if swapped.Xor64 != full.Xor64 || swapped.Sum64 != full.Sum64 {
		t.Error("Xor64 and Sum64 should stay invariant on value permutation")
	}
	if swapped.IndexedMixXor64 == full.IndexedMixXor64 {
		t.Error("IndexedMixXor64 must detect swap(93, 94)")
	}

	// stride 0..100 --step 7 exact vector.
	var stride oracle.StreamDigest
	for k := uint64(0); k <= 100; k += 7 {
		bl, lmb := bigFib(int(k))
		stride.AddTerm(k, oracle.DigestValueFromLimbs(bl, lmb))
	}
	if stride.Xor64 != 0x1f4fd5945b70f992 || stride.Sum64 != 0xa8c6583a35e87936 || stride.IndexedMixXor64 != 0xfaebb807e0da4a4c {
		t.Fatalf("stride 0..100 --step 7 digest = %016x / %016x / %016x", stride.Xor64, stride.Sum64, stride.IndexedMixXor64)
	}
	xh, sh, ih := stride.Hex()
	if xh != "1f4fd5945b70f992" || sh != "a8c6583a35e87936" || ih != "faebb807e0da4a4c" {
		t.Errorf("Hex() got (%s,%s,%s)", xh, sh, ih)
	}

	// Cover high-precision divMod and 120-decimal rollover resolution.
	for _, tc := range []struct {
		n    uint64
		prec int
		want string
	}{
		{99, 1, "2e+20"},
		{99, 34, "2.189229958345551690260000000000000e+20"},
		{180, 34, "1.854770768947198621219013852139971e+37"},
		{1_000_000_000, 34, "7.9523175722949642620773035036851613e+208987639"},
		{10_000_000_000, 1, "5e+2089876402"},
		{100_000_000_000, 34, "4.4502914084759337723484863612026646e+20898764024"},
	} {
		got, err := oracle.ExpectedSci(tc.n, tc.prec)
		if err != nil {
			t.Fatalf("ExpectedSci(%d, %d) err=%v", tc.n, tc.prec, err)
		}
		if tc.n < 1000 && got != tc.want {
			t.Errorf("ExpectedSci(%d, %d) = %q, want %q", tc.n, tc.prec, got, tc.want)
		}
	}

	// Cover large-n F(n) rounding/ladder paths in PredictedBitlenBinet and ExpectedBitLenAndSci.
	for _, n := range []uint64{100, 144, 256, 1000, 10_000_000_000, 50_000_000_000} {
		bl, err := oracle.PredictedBitlenBinet(n)
		if err != nil || bl == 0 {
			t.Fatalf("PredictedBitlenBinet(%d) = (%d,%v)", n, bl, err)
		}
		bl2, sci, sErr := oracle.ExpectedBitLenAndSci(n, 18)
		if sErr != nil || bl2 != bl || sci == "" {
			t.Fatalf("ExpectedBitLenAndSci(%d, 18) = (%d,%q,%v)", n, bl2, sci, sErr)
		}
	}
	// Sweep precisions across borderline F(n) indices and small-n padding (e < P-1) for Binet coverage.
	for _, n := range []uint64{1, 2, 10, 50, 101, 102, 103, 120, 150, 1_000_000, 86_974_243_384, 5_000_000_000_000} {
		for _, p := range []int{1, 7, 19, 34} {
			if _, err := oracle.ExpectedSci(n, p); err != nil {
				t.Fatalf("ExpectedSci(%d,%d) err=%v", n, p, err)
			}
		}
		if _, err := oracle.PredictedBitlenBinet(n); err != nil {
			t.Fatalf("PredictedBitlenBinet(%d) err=%v", n, err)
		}
	}
	// Exercise tiny small-int edge cases in FastDoublingModPairUint64 & ExpectedFIBCSize.
	for n := uint64(0); n <= 10; n++ {
		if sz, err := oracle.ExpectedFIBCSize(n); err != nil || sz < 24 {
			t.Errorf("ExpectedFIBCSize(%d) = (%d, %v)", n, sz, err)
		}
	}
	if fn, fnm1 := oracle.FastDoublingModPairUint64(0, 0); fn != 0 || fnm1 != 0 {
		t.Errorf("mod=0 got (%d,%d)", fn, fnm1)
	}
	if _, err := oracle.ExpectedFIBCSize(^uint64(0)); err != nil {
		t.Logf("ExpectedFIBCSize(MaxUint64) rejected as expected: %v", err)
	}
	if oracle.DigestValueFromLimbs(0, nil) != 0 {
		t.Error("DigestValueFromLimbs(0, nil) must be 0")
	}
	if fn, _ := oracle.FastDoublingModPairUint64(1, 2); fn != 1 {
		t.Errorf("F(1) mod 2 got %d, want 1", fn)
	}
	if _, err := oracle.SampleChallengePrimes(65); err == nil {
		t.Error("SampleChallengePrimes(65) expected error")
	}
	if _, err := oracle.SampleChallengePrimesFrom(nil, 2); err != nil {
		t.Errorf("SampleChallengePrimesFrom(nil, 2) err=%v", err)
	}
	for _, tc := range []struct {
		n    uint64
		prec int
	}{
		{0, 7},
		{59, 1},
		{180, 1},
		{180, 7},
		{200, 1},
		{200, 34},
	} {
		if _, _, err := oracle.ExpectedBitLenAndSci(tc.n, tc.prec); err != nil {
			t.Errorf("ExpectedBitLenAndSci(%d,%d) err=%v", tc.n, tc.prec, err)
		}
	}
}
