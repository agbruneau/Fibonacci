package metrics

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

func fibSmall(n int) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	a, b := big.NewInt(0), big.NewInt(1)
	for i := 2; i <= n; i++ {
		a.Add(a, b)
		a, b = b, a
	}
	return b
}

func TestDigitalRoot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		x    *big.Int
		want int
	}{
		{"zero", big.NewInt(0), 0},
		{"one", big.NewInt(1), 1},
		{"nine", big.NewInt(9), 9},
		{"ten", big.NewInt(10), 1},
		{"55 (F10)", big.NewInt(55), 1},   // 5+5=10, 1+0=1
		{"89 (F11)", big.NewInt(89), 8},   // 8+9=17, 1+7=8
		{"144 (F12)", big.NewInt(144), 9}, // 1+4+4=9
		{"233 (F13)", big.NewInt(233), 8}, // 2+3+3=8
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := digitalRoot(tt.x)
			if got != tt.want {
				t.Errorf("digitalRoot(%s) = %d, want %d", tt.x, got, tt.want)
			}
		})
	}
}

func TestLastNDigits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		x    *big.Int
		n    int
		want string
	}{
		{"F10 last 5", big.NewInt(55), 5, "55"},
		{"F12 last 3", big.NewInt(144), 3, "144"},
		{"F20 last 4", fibSmall(20), 4, "6765"}, // F(20) = 6765
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lastNDigits(tt.x, tt.n)
			if got != tt.want {
				t.Errorf("lastNDigits(%s, %d) = %q, want %q", tt.x, tt.n, got, tt.want)
			}
		})
	}
}

// TestLastNDigitsZeroPaddingThreshold covers APP-18: the zero-padding guard
// compared BitLen against n*4 bits/digit, but a decimal digit needs only
// log2(10) ≈ 3.32 bits. For n=20 that mismatch (67 bits actual vs 80 bits
// required) meant 20-24 digit numbers whose last 20 digits start with zeros
// were not padded, silently truncating the reported LastDigits.
func TestLastNDigitsZeroPaddingThreshold(t *testing.T) {
	t.Parallel()
	// 10^20 has BitLen 67 (< old threshold of n*4=80) but 21 decimal digits,
	// so its last 20 digits must be twenty zeros, not a single "0".
	x := new(big.Int).Exp(big.NewInt(10), big.NewInt(20), nil)
	got := lastNDigits(x, 20)
	want := "00000000000000000000"[:20]
	if got != want {
		t.Errorf("lastNDigits(10^20, 20) = %q, want %q", got, want)
	}
}

func TestLastNDigitsLargeNumber(t *testing.T) {
	t.Parallel()
	// F(1000) is a large number; verify last 10 digits
	f1000 := fibSmall(1000)
	got := lastNDigits(f1000, 10)
	// F(1000) ends with ...8757193200 (last 10 digits)
	fullStr := f1000.String()
	want := fullStr[len(fullStr)-10:]
	if got != want {
		t.Errorf("lastNDigits(F(1000), 10) = %q, want %q", got, want)
	}
}

func TestCompute(t *testing.T) {
	t.Parallel()
	result := fibSmall(100) // F(100) is 354224848179261915075
	duration := 500 * time.Millisecond
	n := uint64(100)

	ind := Compute(result, n, duration)

	// Performance indicators should be positive
	if ind.BitsPerSecond <= 0 {
		t.Errorf("BitsPerSecond = %f, want > 0", ind.BitsPerSecond)
	}
	if ind.DigitsPerSecond <= 0 {
		t.Errorf("DigitsPerSecond = %f, want > 0", ind.DigitsPerSecond)
	}
	if ind.DoublingSteps == 0 {
		t.Error("DoublingSteps = 0, want > 0")
	}
	if ind.StepsPerSecond <= 0 {
		t.Errorf("StepsPerSecond = %f, want > 0", ind.StepsPerSecond)
	}

	// DoublingSteps ≈ log₂(100) = 7
	if ind.DoublingSteps != 7 {
		t.Errorf("DoublingSteps = %d, want 7", ind.DoublingSteps)
	}

	// Golden ratio deviation should be small for n=100
	if ind.GoldenRatioDeviation > 5.0 {
		t.Errorf("GoldenRatioDeviation = %f%%, want < 5%%", ind.GoldenRatioDeviation)
	}

	// F(100) digital root: 354224848179261915075 → sum = 3+5+4+2+2+4+8+4+8+1+7+9+2+6+1+9+1+5+0+7+5 = 93 → 9+3 = 12 → 1+2 = 3
	if ind.DigitalRoot != 3 {
		t.Errorf("DigitalRoot = %d, want 3", ind.DigitalRoot)
	}

	// F(100) is even because 100 % 3 != 0 → false? 100/3 = 33.33, so 100%3 = 1 → not even
	// F(100) = 354224848179261915075, last digit 5 → odd
	if ind.IsEven != false {
		t.Errorf("IsEven = %v, want false (100 %% 3 = %d)", ind.IsEven, 100%3)
	}

	// F(99) should be even (99 % 3 == 0)
	f99 := fibSmall(99)
	ind99 := Compute(f99, 99, duration)
	if ind99.IsEven != true {
		t.Errorf("IsEven for n=99 = %v, want true", ind99.IsEven)
	}
}

func TestComputeNilResult(t *testing.T) {
	t.Parallel()
	ind := Compute(nil, 100, time.Second)
	if ind.BitsPerSecond != 0 {
		t.Errorf("expected zero indicators for nil result")
	}
}

func TestComputeZeroDuration(t *testing.T) {
	t.Parallel()
	ind := Compute(big.NewInt(55), 10, 0)
	if ind.BitsPerSecond != 0 || ind.DigitsPerSecond != 0 || ind.StepsPerSecond != 0 {
		t.Errorf("expected zero throughput for zero duration, got bps=%f dps=%f sps=%f",
			ind.BitsPerSecond, ind.DigitsPerSecond, ind.StepsPerSecond)
	}
	if ind.DigitalRoot != 1 {
		t.Errorf("DigitalRoot = %d, want 1 for F(10)=55", ind.DigitalRoot)
	}
	if ind.LastDigits != "55" {
		t.Errorf("LastDigits = %q, want \"55\"", ind.LastDigits)
	}
	if ind.DoublingSteps != 4 {
		t.Errorf("DoublingSteps = %d, want 4", ind.DoublingSteps)
	}
}

func TestGoldenRatioDeviationConverges(t *testing.T) {
	t.Parallel()
	ns := []uint64{50, 100, 500, 1000}
	devs := make([]float64, len(ns))
	for i, n := range ns {
		ind := Compute(fibSmall(int(n)), n, time.Second)
		devs[i] = ind.GoldenRatioDeviation
	}
	if !(devs[len(devs)-1] < devs[0]) {
		t.Errorf("expected GoldenRatioDeviation to shrink from n=%d (%f%%) to n=%d (%f%%)",
			ns[0], devs[0], ns[len(ns)-1], devs[len(devs)-1])
	}
	if devs[len(devs)-1] >= 0.5 {
		t.Errorf("expected GoldenRatioDeviation(1000) < 0.5%%, got %f%%", devs[len(devs)-1])
	}
}

func TestFormatBitsPerSecond(t *testing.T) {
	t.Parallel()
	tests := []struct {
		bps  float64
		want string
	}{
		{math.NaN(), "0 bit/s"},
		{math.Inf(1), "0 bit/s"},
		{-10, "0 bit/s"},
		{500, "500 bit/s"},
		{1500, "1.50 Kbit/s"},
		{2_500_000, "2.50 Mbit/s"},
		{3_500_000_000, "3.50 Gbit/s"},
	}
	for _, tt := range tests {
		got := FormatBitsPerSecond(tt.bps)
		if got != tt.want {
			t.Errorf("FormatBitsPerSecond(%f) = %q, want %q", tt.bps, got, tt.want)
		}
	}
}

func TestComputeLive(t *testing.T) {
	t.Parallel()
	n := uint64(1_000_000)
	progress := 0.5
	elapsed := 2 * time.Second

	ind := ComputeLive(n, progress, elapsed)

	if ind.BitsPerSecond <= 0 {
		t.Errorf("BitsPerSecond = %f, want > 0", ind.BitsPerSecond)
	}
	if ind.DigitsPerSecond <= 0 {
		t.Errorf("DigitsPerSecond = %f, want > 0", ind.DigitsPerSecond)
	}
	if ind.DoublingSteps == 0 {
		t.Error("DoublingSteps = 0, want > 0")
	}
	if ind.StepsPerSecond <= 0 {
		t.Errorf("StepsPerSecond = %f, want > 0", ind.StepsPerSecond)
	}
	// Parity: 1_000_000 % 3 != 0, so F(n) is odd
	if ind.IsEven {
		t.Error("expected IsEven = false for n=1000000")
	}
	// Mathematical fields should be zero/empty for live
	if ind.GoldenRatioDeviation != 0 {
		t.Errorf("expected GoldenRatioDeviation = 0 for live, got %f", ind.GoldenRatioDeviation)
	}
	if ind.DigitalRoot != 0 {
		t.Errorf("expected DigitalRoot = 0 for live, got %d", ind.DigitalRoot)
	}
	if ind.LastDigits != "" {
		t.Errorf("expected LastDigits = \"\" for live, got %q", ind.LastDigits)
	}
}

func TestComputeLiveZeroProgress(t *testing.T) {
	t.Parallel()
	ind := ComputeLive(1000, 0, time.Second)
	if ind.BitsPerSecond != 0 {
		t.Errorf("expected BitsPerSecond = 0 for zero progress, got %f", ind.BitsPerSecond)
	}
}

func TestComputeLiveEdgeCases(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		progress float64
	}{
		{"NaN", math.NaN()},
		{"PosInf", math.Inf(1)},
		{"NegInf", math.Inf(-1)},
		{"Negative", -0.5},
	} {
		ind := ComputeLive(1_000_000, tc.progress, time.Second)
		if ind.BitsPerSecond != 0 || ind.DigitsPerSecond != 0 || ind.StepsPerSecond != 0 {
			t.Errorf("ComputeLive(%s) returned non-zero throughput: %+v", tc.name, ind)
		}
	}

	clamped := ComputeLive(1_000_000, 2.5, time.Second)
	full := ComputeLive(1_000_000, 1.0, time.Second)
	if clamped.BitsPerSecond != full.BitsPerSecond || clamped.StepsPerSecond != full.StepsPerSecond {
		t.Errorf("ComputeLive(2.5) = %+v, want clamped to 1.0 = %+v", clamped, full)
	}
}

func TestFormatDigitsPerSecond(t *testing.T) {
	t.Parallel()
	tests := []struct {
		dps  float64
		want string
	}{
		{math.NaN(), "0 digits/s"},
		{math.Inf(1), "0 digits/s"},
		{-1, "0 digits/s"},
		{500, "500 digits/s"},
		{1500, "1.50 K digits/s"},
		{2_500_000, "2.50 M digits/s"},
		{3_500_000_000, "3.50 G digits/s"},
	}
	for _, tt := range tests {
		got := FormatDigitsPerSecond(tt.dps)
		if got != tt.want {
			t.Errorf("FormatDigitsPerSecond(%f) = %q, want %q", tt.dps, got, tt.want)
		}
	}
}

func TestFormatUint128UnpaddedZero(t *testing.T) {
	t.Parallel()
	var buf [maxFastLastDigits]byte
	start := formatUint128Unpadded(&buf, 0, 0)
	if got := string(buf[start:]); got != "0" {
		t.Errorf("formatUint128Unpadded(0, 0) = %q, want \"0\"", got)
	}
}

func TestParallelScansMatchSequentialOracle(t *testing.T) {
	t.Parallel()

	// Build a deterministic large integer exceeding 2*parallelScanThresholdChunks
	// (~70K 64-bit chunks ≈ 560 KiB) with an odd word count on 32-bit targets too.
	const numChunks = 2*parallelScanThresholdChunks + 17
	raw := make([]byte, numChunks*8+3)
	rng := rand.New(rand.NewPCG(0x50415241, 0x00000001))
	for i := range raw {
		raw[i] = byte(rng.Uint32())
	}
	raw[0] |= 0x80 // guarantee non-zero top byte
	bigVal := new(big.Int).SetBytes(raw)
	words := bigVal.Bits()

	wantDR := oracleDigitalRoot(bigVal)
	wantLast20 := oracleLastNDigits(bigVal, 20)
	m5 := pow5Table[20]
	wantR5 := new(big.Int).Mod(bigVal, new(big.Int).SetUint64(m5)).Uint64()

	// Exercise public Compute (fused parallel path) as well as standalone helpers.
	ind := Compute(bigVal, 10_000_000, 2*time.Second)
	if ind.DigitalRoot != wantDR {
		t.Errorf("Compute parallel DigitalRoot = %d, want %d", ind.DigitalRoot, wantDR)
	}
	if ind.LastDigits != wantLast20 {
		t.Errorf("Compute parallel LastDigits = %q, want %q", ind.LastDigits, wantLast20)
	}
	if got := digitalRoot(bigVal); got != wantDR {
		t.Errorf("digitalRoot parallel = %d, want %d", got, wantDR)
	}
	if got := modPow5(words, m5); got != wantR5 {
		t.Errorf("modPow5 parallel = %d, want %d", got, wantR5)
	}

	// Verify parallel block helpers directly across varied multiple-of-3 chunk sizes
	// (including block sizes smaller and larger than fusedTileChunks).
	n64 := chunkCount64(len(words))
	for _, chunkN64 := range []int{300, 4095, 4098, 12288, 32769} {
		numBlocks := (n64 + chunkN64 - 1) / chunkN64
		if numBlocks < 2 {
			continue
		}
		if gotDR, gotLast := computeFusedParallel(words, 20, chunkN64, numBlocks); gotDR != wantDR || gotLast != wantLast20 {
			t.Fatalf("computeFusedParallel(chunk=%d, blocks=%d) = (%d, %q), want (%d, %q)",
				chunkN64, numBlocks, gotDR, gotLast, wantDR, wantLast20)
		}
		gotMod9 := digitalRootParallelMod9(words, chunkN64, numBlocks)
		gotDR := int(gotMod9)
		if gotDR == 0 {
			gotDR = 9
		}
		if gotDR != wantDR {
			t.Fatalf("digitalRootParallelMod9(chunk=%d) = %d, want %d", chunkN64, gotDR, wantDR)
		}
		if gotR5 := modPow5Parallel(words, m5, chunkN64, numBlocks); gotR5 != wantR5 {
			t.Fatalf("modPow5Parallel(chunk=%d) = %d, want %d", chunkN64, gotR5, wantR5)
		}
	}
}

// fibFast computes F(n) using standard math/big fast doubling so test cases
// such as F(1_000_000) stay self-contained without importing internal/fibonacci.
func fibFast(n uint64) *big.Int {
	if n == 0 {
		return big.NewInt(0)
	}
	fk := big.NewInt(0)
	fk1 := big.NewInt(1)
	t1 := new(big.Int)
	t2 := new(big.Int)
	c := new(big.Int)
	d := new(big.Int)

	for i := bits.Len64(n) - 1; i >= 0; i-- {
		// c = F(2k) = F(k) * (2*F(k+1) - F(k))
		t1.Lsh(fk1, 1)
		t1.Sub(t1, fk)
		c.Mul(fk, t1)

		// d = F(2k+1) = F(k+1)^2 + F(k)^2
		t1.Mul(fk1, fk1)
		t2.Mul(fk, fk)
		d.Add(t1, t2)

		if (n>>uint(i))&1 == 1 {
			fk.Set(d)
			fk1.Add(c, d)
		} else {
			fk.Set(c)
			fk1.Set(d)
		}
	}
	return fk
}

var (
	fib1MOnce sync.Once
	fib1MVal  *big.Int
)

func fib1M() *big.Int {
	fib1MOnce.Do(func() {
		fib1MVal = fibFast(1_000_000)
	})
	return fib1MVal
}

func oracleDigitalRoot(x *big.Int) int {
	if x == nil || x.Sign() <= 0 {
		return 0
	}
	tmp := new(big.Int).Sub(x, big.NewInt(1))
	tmp.Mod(tmp, big.NewInt(9))
	return int(tmp.Int64()) + 1
}

func oracleLastNDigits(x *big.Int, n int) string {
	if x == nil || x.Sign() <= 0 {
		return "0"
	}
	mod := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
	last := new(big.Int).Mod(x, mod)
	s := last.String()
	if len(s) < n && x.Cmp(mod) >= 0 {
		s = fmt.Sprintf("%0*s", n, s)
	}
	return s
}

func pow10Big(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

func TestDigitalRootOracleAndEdgeCases(t *testing.T) {
	t.Parallel()

	p10_19 := pow10Big(19)
	p10_20 := pow10Big(20)
	one := big.NewInt(1)

	cases := []struct {
		name string
		x    *big.Int
	}{
		{"nil", nil},
		{"neg1", big.NewInt(-1)},
		{"neg9", big.NewInt(-9)},
		{"negLarge", new(big.Int).Neg(p10_20)},
		{"zero", big.NewInt(0)},
		{"one", big.NewInt(1)},
		{"eight", big.NewInt(8)},
		{"nine", big.NewInt(9)},
		{"ten", big.NewInt(10)},
		{"eighteen", big.NewInt(18)},
		{"F93", fibFast(93)},
		{"F94", fibFast(94)},
		{"F1000", fibFast(1000)},
		{"F1M", fib1M()},
		{"10^19-1", new(big.Int).Sub(p10_19, one)},
		{"10^19", p10_19},
		{"10^19+1", new(big.Int).Add(p10_19, one)},
		{"10^20-1", new(big.Int).Sub(p10_20, one)},
		{"10^20", p10_20},
		{"10^20+1", new(big.Int).Add(p10_20, one)},
		{"sparse_2^5000+2^2500+7", func() *big.Int {
			v := new(big.Int).Lsh(one, 5000)
			v.Add(v, new(big.Int).Lsh(one, 2500))
			return v.Add(v, big.NewInt(7))
		}()},
		{"huge_multiple_of_9", func() *big.Int {
			v := new(big.Int).Lsh(one, 10000)
			v.Add(v, new(big.Int).Lsh(one, 3333))
			v.Add(v, one)
			return v.Mul(v, big.NewInt(9))
		}()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := digitalRoot(tc.x)
			want := oracleDigitalRoot(tc.x)
			if got != want {
				t.Errorf("digitalRoot(%s) = %d, want %d", tc.name, got, want)
			}
		})
	}

	// Powers of 2 across 32-bit, 64-bit, 96-bit, 128-bit, 192-bit, and 256-bit
	// limb boundaries, plus 2^k - 1 and 2^k + 1.
	for k := uint(0); k <= 260; k++ {
		p2 := new(big.Int).Lsh(one, k)
		for delta := int64(-1); delta <= 1; delta++ {
			v := new(big.Int).Add(p2, big.NewInt(delta))
			if got, want := digitalRoot(v), oracleDigitalRoot(v); got != want {
				t.Fatalf("digitalRoot(2^%d%+d) = %d, want %d", k, delta, got, want)
			}
		}
	}

	// All-ones multi-word values force carries in all three uint64 accumulator lanes.
	for limbs := uint(1); limbs <= 30; limbs++ {
		v := new(big.Int).Lsh(one, limbs*64)
		v.Sub(v, one)
		if got, want := digitalRoot(v), oracleDigitalRoot(v); got != want {
			t.Fatalf("digitalRoot(2^(%d*64)-1) = %d, want %d", limbs, got, want)
		}
	}

	// Deterministic random property sweep across varied bit lengths.
	rng := rand.New(rand.NewPCG(0x50455246, 0x00000003))
	for i := range 500 {
		numWords := 1 + (i % 64)
		raw := make([]byte, numWords*8)
		for j := range raw {
			raw[j] = byte(rng.Uint32())
		}
		v := new(big.Int).SetBytes(raw)
		if got, want := digitalRoot(v), oracleDigitalRoot(v); got != want {
			t.Fatalf("iter %d: digitalRoot mismatch: got %d, want %d", i, got, want)
		}
	}
}

func TestLastNDigitsOracleAndEdgeCases(t *testing.T) {
	t.Parallel()

	one := big.NewInt(1)
	p10_19 := pow10Big(19)
	p10_20 := pow10Big(20)
	p10_21 := pow10Big(21)

	t.Run("nil_nonpositive_and_nonpositive_n", func(t *testing.T) {
		if got := lastNDigits(nil, 20); got != "0" {
			t.Errorf("lastNDigits(nil, 20) = %q, want \"0\"", got)
		}
		if got := lastNDigits(big.NewInt(0), 20); got != "0" {
			t.Errorf("lastNDigits(0, 20) = %q, want \"0\"", got)
		}
		if got := lastNDigits(big.NewInt(-12345), 20); got != "0" {
			t.Errorf("lastNDigits(-12345, 20) = %q, want \"0\"", got)
		}
		if got := lastNDigits(big.NewInt(12345), 0); got != "0" {
			t.Errorf("lastNDigits(12345, 0) = %q, want \"0\"", got)
		}
		if got := lastNDigits(big.NewInt(12345), -3); got != "0" {
			t.Errorf("lastNDigits(12345, -3) = %q, want \"0\"", got)
		}
	})

	t.Run("fallback_n_gt_20", func(t *testing.T) {
		vals := []*big.Int{
			big.NewInt(42),
			p10_20,
			new(big.Int).Sub(p10_21, one),
			p10_21,
			new(big.Int).Add(p10_21, big.NewInt(7)),
			fibFast(500),
		}
		for _, v := range vals {
			for _, d := range []int{21, 25, 30} {
				if got, want := lastNDigits(v, d), oracleLastNDigits(v, d); got != want {
					t.Errorf("lastNDigits(x, %d) = %q, want %q", d, got, want)
				}
			}
		}
	})

	t.Run("all_fast_widths_boundaries", func(t *testing.T) {
		for d := 1; d <= maxFastLastDigits; d++ {
			pd := pow10Big(d)
			candidates := []*big.Int{
				big.NewInt(1),
				big.NewInt(9),
				big.NewInt(10),
				new(big.Int).Sub(pd, one),
				pd,
				new(big.Int).Add(pd, one),
				new(big.Int).Add(pd, big.NewInt(7)),
				new(big.Int).Mul(pd, big.NewInt(2)),
				new(big.Int).Sub(new(big.Int).Mul(pd, big.NewInt(2)), one),
			}
			for _, v := range candidates {
				if got, want := lastNDigits(v, d), oracleLastNDigits(v, d); got != want {
					t.Fatalf("d=%d x=%s: got %q, want %q", d, v, got, want)
				}
			}
		}
	})

	t.Run("targeted_values_and_fibonacci", func(t *testing.T) {
		sparse := new(big.Int).Lsh(one, 10000)
		pow5Big := new(big.Int).SetUint64(pow5Table[20])
		pow2Big := new(big.Int).Lsh(one, 20)

		vals := []*big.Int{
			big.NewInt(0),
			big.NewInt(1),
			big.NewInt(9),
			big.NewInt(10),
			fibFast(93),
			fibFast(94),
			fibFast(100),
			fibFast(1000),
			fib1M(),
			new(big.Int).Sub(p10_19, one),
			p10_19,
			new(big.Int).Add(p10_19, one),
			new(big.Int).Mul(p10_19, big.NewInt(2)),
			new(big.Int).Sub(p10_20, one),
			p10_20,
			new(big.Int).Add(p10_20, one),
			new(big.Int).Add(p10_20, big.NewInt(12345)),
			new(big.Int).Sub(new(big.Int).Lsh(one, 32), one),
			new(big.Int).Lsh(one, 32),
			new(big.Int).Add(new(big.Int).Lsh(one, 32), one),
			new(big.Int).Sub(new(big.Int).Lsh(one, 64), one),
			new(big.Int).Lsh(one, 64),
			new(big.Int).Add(new(big.Int).Lsh(one, 64), one),
			new(big.Int).Lsh(one, 96),
			new(big.Int).Sub(new(big.Int).Lsh(one, 128), one),
			new(big.Int).Lsh(one, 128),
			new(big.Int).Add(new(big.Int).Lsh(one, 128), one),
			new(big.Int).Lsh(one, 192),
			new(big.Int).Sub(new(big.Int).Lsh(one, 256), one),
			sparse,
			new(big.Int).Add(sparse, one),
			new(big.Int).Sub(sparse, one),
			pow10Big(500),
			new(big.Int).Add(pow10Big(500), big.NewInt(42)),
			new(big.Int).Sub(pow10Big(500), one),
			// Multiples of 5^20 and 2^20 stress r5 == 0, r2 == 0, and r2 < r5 underflow.
			new(big.Int).Mul(pow5Big, big.NewInt(1_048_577)),
			new(big.Int).Mul(pow2Big, new(big.Int).Add(pow5Big, big.NewInt(1234567))),
		}

		for idx, v := range vals {
			for _, d := range []int{1, 2, 5, 10, 18, 19, 20} {
				if got, want := lastNDigits(v, d), oracleLastNDigits(v, d); got != want {
					t.Fatalf("val[%d] d=%d: got %q, want %q", idx, d, got, want)
				}
			}
		}
	})

	t.Run("random_property_sweep", func(t *testing.T) {
		rng := rand.New(rand.NewPCG(0x4d455452, 0x00000003))
		widths := []int{1, 2, 5, 9, 10, 15, 18, 19, 20, 21}
		for i := range 300 {
			numBytes := 1 + (i % 512)
			raw := make([]byte, numBytes)
			for j := range raw {
				raw[j] = byte(rng.Uint32())
			}
			v := new(big.Int).SetBytes(raw)
			d := widths[i%len(widths)]
			if got, want := lastNDigits(v, d), oracleLastNDigits(v, d); got != want {
				t.Fatalf("iter %d (bytes=%d, d=%d): got %q, want %q", i, numBytes, d, got, want)
			}
		}
	})
}

func TestModPow5AndCRTTableInvariants(t *testing.T) {
	t.Parallel()

	for d := 1; d <= maxFastLastDigits; d++ {
		mask := (uint64(1) << uint(d)) - 1
		if prod := (pow5Table[d] * invPow5Mod2Table[d]) & mask; prod != 1 {
			t.Fatalf("d=%d: (5^d * inv) mod 2^d = %d, want 1", d, prod)
		}
	}

	// Adversarial limb patterns stressing normalized division boundaries (q1 wrap,
	// rNorm > q0 correction, rNorm >= dNorm correction, odd/even 32-bit limbs).
	patterns := []*big.Int{
		new(big.Int).SetUint64(math.MaxUint64),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 96), big.NewInt(1)),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1)),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 160), big.NewInt(1)),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)),
		new(big.Int).Lsh(big.NewInt(1), 127),
		new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(math.MaxInt64)),
		fib1M(),
	}
	for d := 1; d <= maxFastLastDigits; d++ {
		m5 := pow5Table[d]
		m5Big := new(big.Int).SetUint64(m5)
		// Construct (m5 - 1)*2^64 + (2^64 - 1), the maximum single-step dividend.
		maxStep := new(big.Int).Lsh(new(big.Int).SetUint64(m5-1), 64)
		maxStep.Or(maxStep, new(big.Int).SetUint64(math.MaxUint64))

		all := append([]*big.Int{maxStep}, patterns...)
		for idx, x := range all {
			got := modPow5(x.Bits(), m5)
			want := new(big.Int).Mod(x, m5Big).Uint64()
			if got != want {
				t.Fatalf("d=%d case=%d: modPow5 = %d, want %d", d, idx, got, want)
			}
		}
	}
}

var (
	allocSinkInt int
	allocSinkStr string
)

// TestMetricsAllocations guards PERF-03 zero-allocation invariants: digitalRoot
// and formatLastNDigits perform 0 heap allocations, and lastNDigits performs
// at most 1 heap allocation (the returned Go string, with 0 big.Int allocations).
// Intentionally non-parallel because testing.AllocsPerRun measures global allocs.
func TestMetricsAllocations(t *testing.T) {
	f93 := fibFast(93)
	p10_20 := pow10Big(20)
	f1M := fib1M()

	cases := []struct {
		name string
		x    *big.Int
	}{
		{"F93", f93},
		{"10^20", p10_20},
		{"F1M", f1M},
	}

	for _, tc := range cases {
		if allocs := testing.AllocsPerRun(100, func() {
			allocSinkInt = digitalRoot(tc.x)
		}); allocs != 0 {
			t.Errorf("digitalRoot(%s) allocated %.0f times, want 0", tc.name, allocs)
		}

		var buf [maxFastLastDigits]byte
		if allocs := testing.AllocsPerRun(100, func() {
			allocSinkInt = formatLastNDigits(&buf, tc.x, 20)
		}); allocs != 0 {
			t.Errorf("formatLastNDigits(%s, 20) allocated %.0f times, want 0", tc.name, allocs)
		}

		if allocs := testing.AllocsPerRun(100, func() {
			allocSinkStr = lastNDigits(tc.x, 20)
		}); allocs > 1 {
			t.Errorf("lastNDigits(%s, 20) allocated %.0f times, want <= 1", tc.name, allocs)
		}
	}
}

func BenchmarkDigitalRoot(b *testing.B) {
	inputs := []struct {
		name string
		x    *big.Int
	}{
		{"F93", fibFast(93)},
		{"F1000", fibFast(1000)},
		{"F100K", fibFast(100_000)},
		{"F1M", fib1M()},
	}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			var r int
			for b.Loop() {
				r = digitalRoot(in.x)
			}
			allocSinkInt = r
		})
	}
}

func BenchmarkFormatLastNDigits(b *testing.B) {
	inputs := []struct {
		name string
		x    *big.Int
	}{
		{"F93", fibFast(93)},
		{"F1000", fibFast(1000)},
		{"F100K", fibFast(100_000)},
		{"F1M", fib1M()},
	}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			var buf [maxFastLastDigits]byte
			var start int
			for b.Loop() {
				start = formatLastNDigits(&buf, in.x, 20)
			}
			allocSinkInt = start
		})
	}
}

func BenchmarkLastNDigits(b *testing.B) {
	inputs := []struct {
		name string
		x    *big.Int
	}{
		{"F93", fibFast(93)},
		{"F1000", fibFast(1000)},
		{"F100K", fibFast(100_000)},
		{"F1M", fib1M()},
	}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			var s string
			for b.Loop() {
				s = lastNDigits(in.x, 20)
			}
			allocSinkStr = s
		})
	}
}

func BenchmarkCompute(b *testing.B) {
	inputs := []struct {
		name string
		n    uint64
		x    *big.Int
	}{
		{"F93", 93, fibFast(93)},
		{"F100K", 100_000, fibFast(100_000)},
		{"F1M", 1_000_000, fib1M()},
	}
	for _, in := range inputs {
		b.Run(in.name, func(b *testing.B) {
			b.ReportAllocs()
			var ind *Indicators
			for b.Loop() {
				ind = Compute(in.x, in.n, time.Second)
			}
			allocSinkInt = ind.DigitalRoot
		})
	}
}
