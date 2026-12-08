package fibonacci

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"testing"
)

func TestFastDoublingMod_CanceledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := FastDoublingMod(ctx, 1_000_000, big.NewInt(1_000_000_007))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func TestFastDoublingMod_KnownValues(t *testing.T) {
	t.Parallel()

	cases := []struct {
		n    uint64
		mod  int64
		want int64
	}{
		{0, 1000, 0},
		{1, 1000, 1},
		{10, 1000, 55},
		{100, 10000, 5075},      // F(100) mod 10000 = 5075
		{1000, 1000000, 228875}, // F(1000) last 6 digits
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("N=%d_mod_%d", tc.n, tc.mod), func(t *testing.T) {
			t.Parallel()
			m := big.NewInt(tc.mod)
			result, err := FastDoublingMod(context.Background(), tc.n, m)
			if err != nil {
				t.Fatalf("FastDoublingMod error: %v", err)
			}
			if result.Int64() != tc.want {
				t.Errorf("FastDoublingMod(%d, %d) = %d, want %d",
					tc.n, tc.mod, result.Int64(), tc.want)
			}
		})
	}
}

func TestFastDoublingMod_ConsistentWithFull(t *testing.T) {
	t.Parallel()

	// Compute F(500) fully, then verify last 100 digits match modular result
	calc := MustNewCalculator(&FastDoublingCalculator{})
	ctx := context.Background()
	full, err := calc.Calculate(ctx, nil, 0, 500, Options{})
	if err != nil {
		t.Fatalf("full Calculate error: %v", err)
	}

	mod := new(big.Int).Exp(big.NewInt(10), big.NewInt(100), nil) // 10^100
	expected := new(big.Int).Mod(full, mod)

	result, err := FastDoublingMod(context.Background(), 500, mod)
	if err != nil {
		t.Fatalf("FastDoublingMod error: %v", err)
	}

	if result.Cmp(expected) != 0 {
		t.Errorf("modular result doesn't match full: got %s, want %s",
			result.String(), expected.String())
	}
}

func TestFastDoublingMod_InvalidModulus(t *testing.T) {
	t.Parallel()

	_, err := FastDoublingMod(context.Background(), 10, nil)
	if err == nil {
		t.Error("expected error for nil modulus")
	}

	_, err = FastDoublingMod(context.Background(), 10, big.NewInt(0))
	if err == nil {
		t.Error("expected error for zero modulus")
	}

	_, err = FastDoublingMod(context.Background(), 10, big.NewInt(-5))
	if err == nil {
		t.Error("expected error for negative modulus")
	}
}

// TestFastDoublingMod_Uint64Path_AllK1To19 verifies the 0-alloc uint64 fast
// path for every 10^K (1 <= K <= 19) plus edge moduli (1, 2, 10^9+7, 2^63-1,
// 2^63, math.MaxUint64) across even and odd n (PERF-08, PERF-11, ANOM-14).
func TestFastDoublingMod_Uint64Path_AllK1To19(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	indices := []uint64{0, 1, 2, 3, 4, 5, 10, 46, 47, 92, 93, 94, 95, 500, 501, 1000, 1001}
	fullVals := make(map[uint64]*big.Int, len(indices))
	for _, n := range indices {
		fullVals[n] = independentFastDoubling(n)
	}

	moduli := make([]*big.Int, 0, 26)
	moduli = append(moduli,
		big.NewInt(1),
		big.NewInt(2),
		big.NewInt(3),
		big.NewInt(1_000_000_007),
		new(big.Int).SetUint64((uint64(1)<<63)-1),
		new(big.Int).SetUint64(uint64(1)<<63),
		new(big.Int).SetUint64(math.MaxUint64),
	)
	p10 := big.NewInt(1)
	ten := big.NewInt(10)
	for k := 1; k <= 19; k++ {
		p10 = new(big.Int).Mul(p10, ten)
		moduli = append(moduli, p10)
	}

	for _, m := range moduli {
		for _, n := range indices {
			got, err := FastDoublingMod(ctx, n, m)
			if err != nil {
				t.Fatalf("FastDoublingMod(n=%d, m=%s) error: %v", n, m, err)
			}
			want := new(big.Int).Mod(fullVals[n], m)
			if got.Cmp(want) != 0 {
				t.Errorf("FastDoublingMod(n=%d, m=%s) = %s, want %s", n, m, got, want)
			}
		}
	}
}

// TestFastDoublingMod_Uint64ZeroAllocs locks in zero heap allocations inside
// fastDoublingModUint64 for K <= 19 (including 10^19 and math.MaxUint64)
// (PERF-08, PERF-11, ANOM-14).
func TestFastDoublingMod_Uint64ZeroAllocs(t *testing.T) {
	if raceDetectorEnabled() {
		t.Skip("allocation count is inflated by -race instrumentation")
	}
	ctx := context.Background()
	for _, mod := range []uint64{1_000_000_000_000_000_000, 10_000_000_000_000_000_000, math.MaxUint64} {
		var sink uint64
		allocs := testing.AllocsPerRun(100, func() {
			v, err := fastDoublingModUint64(ctx, 1_000_000_000, mod)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			sink = v
		})
		if sink == 0 {
			t.Fatalf("unexpected zero result for F(10^9) mod %d", mod)
		}
		if allocs != 0 {
			t.Errorf("fastDoublingModUint64(mod=%d) allocated %.1f allocs/run, want 0", mod, allocs)
		}
	}
}

// TestFastDoublingMod_BigIntAndBarrettEquivalence cross-checks the big.Int
// conditional-Add/Sub path and the Barrett reduction path (via lowered
// threshold AND above the 50,000-digit FFT Barrett threshold) against full
// Fibonacci values across even and odd n (PERF-11, ANOM-14).
func TestFastDoublingMod_BigIntAndBarrettEquivalence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	moduli := []*big.Int{
		new(big.Int).Exp(big.NewInt(10), big.NewInt(19), nil),
		new(big.Int).Exp(big.NewInt(10), big.NewInt(50), nil),
		new(big.Int).Exp(big.NewInt(10), big.NewInt(100), nil),
		new(big.Int).Lsh(big.NewInt(1), 63),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1)),
		new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1)),
	}
	indices := []uint64{1, 2, 3, 93, 94, 95, 500, 501, 5000, 5001}

	for _, n := range indices {
		full := independentFastDoubling(n)
		for _, m := range moduli {
			want := new(big.Int).Mod(full, m)

			gotBig, err := fastDoublingModBigInt(ctx, n, m)
			if err != nil {
				t.Fatalf("fastDoublingModBigInt(n=%d, bits=%d) error: %v", n, m.BitLen(), err)
			}
			if gotBig.Cmp(want) != 0 {
				t.Errorf("fastDoublingModBigInt(n=%d, bits=%d) mismatch", n, m.BitLen())
			}

			// Force Barrett path via lowered threshold (32 bits).
			gotBarrett, err := fastDoublingMod(ctx, n, m, 32)
			if err != nil {
				t.Fatalf("fastDoublingMod(barrett, n=%d, bits=%d) error: %v", n, m.BitLen(), err)
			}
			if gotBarrett.Cmp(want) != 0 {
				t.Errorf("fastDoublingMod(barrett, n=%d, bits=%d) mismatch", n, m.BitLen())
			}
		}
	}

	// Verify cancellation on all tiers (n=0, bigInt interior/final, Barrett).
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := fastDoublingMod(cctx, 0, big.NewInt(1000), defaultBarrettBitThreshold); !errors.Is(err, context.Canceled) {
		t.Errorf("FastDoublingMod(canceled, n=0) = %v, want context.Canceled", err)
	}
	if _, err := fastDoublingModBigInt(cctx, 1, moduli[0]); !errors.Is(err, context.Canceled) {
		t.Errorf("fastDoublingModBigInt(canceled, n=1) = %v, want context.Canceled", err)
	}
	if _, err := fastDoublingModBigInt(cctx, 1000, moduli[0]); !errors.Is(err, context.Canceled) {
		t.Errorf("fastDoublingModBigInt(canceled, n=1000) = %v, want context.Canceled", err)
	}
	if _, err := fastDoublingModBarrett(cctx, 1000, moduli[0]); !errors.Is(err, context.Canceled) {
		t.Errorf("fastDoublingModBarrett(canceled) = %v, want context.Canceled", err)
	}

	if testing.Short() {
		return
	}

	// Exercise the real > 50,000-digit Barrett + bigfft.MulTo/SqrTo tier at
	// K = 60,000 digits (~199,316 bits > defaultBarrettBitThreshold=166,096).
	// n = 1_000_000 ensures interior operands (n/4 = 250K -> ~173K bits) cross
	// bigfft.FFTThresholdWords so both sqrBarrett and mulBarrett hit FFT.
	t.Run("Barrett_FFT_60K_Digits", func(t *testing.T) {
		t.Parallel()
		m60k := new(big.Int).Exp(big.NewInt(10), big.NewInt(60_000), nil)
		for _, n := range []uint64{1_000_000, 1_000_001} {
			gotBarrett, err := FastDoublingMod(ctx, n, m60k)
			if err != nil {
				t.Fatalf("FastDoublingMod(n=%d, 10^60000) error: %v", n, err)
			}
			want, err := fastDoublingModBigInt(ctx, n, m60k)
			if err != nil {
				t.Fatalf("fastDoublingModBigInt(n=%d, 10^60000) error: %v", n, err)
			}
			if gotBarrett.Cmp(want) != 0 {
				t.Errorf("Barrett 60K-digit mismatch at n=%d", n)
			}
		}
	})
}

// BenchmarkFastDoublingMod measures the three FastDoublingMod tiers: pure
// uint64 (K=18), conditional big.Int (K=100), and Barrett+bigfft (K=60000)
// (PERF-11, ANOM-14).
func BenchmarkFastDoublingMod(b *testing.B) {
	ctx := context.Background()
	cases := []struct {
		name string
		n    uint64
		m    *big.Int
	}{
		{"K=18_uint64", 10_000_000, new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)},
		{"K=100_bigInt", 10_000_000, new(big.Int).Exp(big.NewInt(10), big.NewInt(100), nil)},
		{"K=60000_Barrett", 1_000_000, new(big.Int).Exp(big.NewInt(10), big.NewInt(60_000), nil)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				res, err := FastDoublingMod(ctx, tc.n, tc.m)
				if err != nil || res == nil {
					b.Fatalf("FastDoublingMod failed: %v", err)
				}
			}
		})
	}
}
