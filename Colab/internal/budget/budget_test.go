package budget

import (
	"errors"
	"math"
	"math/big"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestValidateGPUTier(t *testing.T) {
	t.Parallel()

	valid := []struct {
		in   string
		want string
	}{
		{"none", "none"},
		{"NONE", "none"},
		{" t4 ", "T4"},
		{"l4", "L4"},
		{"G4", "G4"},
		{"a100", "A100"},
		{"h100", "H100"},
	}
	for _, tc := range valid {
		got, err := ValidateGPUTier(tc.in)
		if err != nil {
			t.Errorf("ValidateGPUTier(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ValidateGPUTier(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	for _, bad := range []string{"", "TPU", "V100", "P100", "A100-80", "cuda"} {
		if _, err := ValidateGPUTier(bad); !errors.Is(err, ErrInvalidGPUTier) {
			t.Errorf("ValidateGPUTier(%q) error = %v, want ErrInvalidGPUTier", bad, err)
		}
	}
}

func TestMeasuredAndResolveBurnRate(t *testing.T) {
	t.Parallel()

	if r, ok := MeasuredRate("L4"); !ok || r != RateL4CUHour {
		t.Fatalf("MeasuredRate(L4) = (%v, %v), want (%v, true)", r, ok, RateL4CUHour)
	}
	if r, ok := MeasuredRate("A100"); !ok || r != RateA100CUHour {
		t.Fatalf("MeasuredRate(A100) = (%v, %v), want (%v, true)", r, ok, RateA100CUHour)
	}
	if r, ok := MeasuredRate("T4"); ok || r != 0 {
		t.Fatalf("MeasuredRate(T4) = (%v, %v), want (0, false)", r, ok)
	}
	if r, ok := MeasuredRate("bogus"); ok || r != 0 {
		t.Fatalf("MeasuredRate(bogus) = (%v, %v), want (0, false)", r, ok)
	}

	r, measured, err := ResolveBurnRate("l4", 0)
	if err != nil || !measured || r != RateL4CUHour {
		t.Fatalf("ResolveBurnRate(l4, 0) = (%v, %v, %v)", r, measured, err)
	}

	r, measured, err = ResolveBurnRate("T4", 1.96)
	if err != nil || measured || r != 1.96 {
		t.Fatalf("ResolveBurnRate(T4, 1.96) = (%v, %v, %v)", r, measured, err)
	}

	// Floor boundary: MinRateFloor (0.001) passes, anything strictly below fails closed.
	r, measured, err = ResolveBurnRate("T4", MinRateFloor)
	if err != nil || measured || r != MinRateFloor {
		t.Fatalf("ResolveBurnRate(T4, MinRateFloor) = (%v, %v, %v)", r, measured, err)
	}

	if _, _, err := ResolveBurnRate("T4", 0); !errors.Is(err, ErrUnmeasuredBurnRate) {
		t.Errorf("ResolveBurnRate(T4, 0) err = %v, want ErrUnmeasuredBurnRate", err)
	}
	if _, _, err := ResolveBurnRate("none", 0); !errors.Is(err, ErrUnmeasuredBurnRate) {
		t.Errorf("ResolveBurnRate(none, 0) err = %v, want ErrUnmeasuredBurnRate", err)
	}
	if _, _, err := ResolveBurnRate("invalid", 1.0); !errors.Is(err, ErrInvalidGPUTier) {
		t.Errorf("ResolveBurnRate(invalid, 1.0) err = %v, want ErrInvalidGPUTier", err)
	}
	for _, bad := range []float64{-1, 1e-300, 0.000999, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, _, err := ResolveBurnRate("L4", bad); !errors.Is(err, ErrInvalidBurnRate) {
			t.Errorf("ResolveBurnRate(L4, %v) err = %v, want ErrInvalidBurnRate", bad, err)
		}
	}
}

func TestFallbackTiers(t *testing.T) {
	t.Parallel()

	cases := []struct {
		start string
		want  []string
	}{
		{"H100", []string{"G4", "A100", "L4", "T4", "none"}},
		{"G4", []string{"A100", "L4", "T4", "none"}},
		{"A100", []string{"L4", "T4", "none"}},
		{"L4", []string{"T4", "none"}},
		{"T4", []string{"none"}},
		{"none", nil},
	}
	for _, tc := range cases {
		got, err := FallbackTiers(tc.start)
		if err != nil {
			t.Fatalf("FallbackTiers(%q) err = %v", tc.start, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("FallbackTiers(%q) = %v, want %v", tc.start, got, tc.want)
		}
	}
	if _, err := FallbackTiers("bad"); !errors.Is(err, ErrInvalidGPUTier) {
		t.Errorf("FallbackTiers(bad) err = %v, want ErrInvalidGPUTier", err)
	}
}

func TestDeriveAndValidateTimeoutAndOverhead(t *testing.T) {
	t.Parallel()

	if got := DeriveTimeout(5*time.Second, 30*time.Second, true); got != MinProbeTimeout {
		t.Errorf("probe short timeout = %v, want %v", got, MinProbeTimeout)
	}
	if got := DeriveTimeout(3*time.Minute, 1*time.Minute, true); got != 4*time.Minute {
		t.Errorf("probe longer timeout = %v, want 4m", got)
	}
	if got := DeriveTimeout(-1*time.Second, -1*time.Second, false); got != MinRunTimeout {
		t.Errorf("negative inputs run timeout = %v, want %v", got, MinRunTimeout)
	}
	if got := DeriveTimeout(2*time.Minute, 1*time.Minute, false); got != 5*time.Minute {
		t.Errorf("run timeout = %v, want 5m", got)
	}
	if got := DeriveTimeout(40*time.Minute, 5*time.Minute, false); got != MaxSyncTimeout {
		t.Errorf("clamped run timeout = %v, want %v", got, MaxSyncTimeout)
	}
	if got := DeriveTimeout(60*time.Minute, 0, true); got != MaxSyncTimeout {
		t.Errorf("clamped probe timeout = %v, want %v", got, MaxSyncTimeout)
	}
	// Overflow safety: huge durations must saturate to MaxSyncTimeout, never wrap negative to MinRunTimeout.
	for _, tc := range []struct {
		run, build time.Duration
		probe      bool
	}{
		{math.MaxInt64, 0, false},
		{math.MaxInt64/2 + 1, 0, false},
		{math.MaxInt64, math.MaxInt64, true},
		{0, math.MaxInt64, false},
	} {
		if got := DeriveTimeout(tc.run, tc.build, tc.probe); got != MaxSyncTimeout {
			t.Errorf("DeriveTimeout(%d, %d, %t) = %v, want %v", tc.run, tc.build, tc.probe, got, MaxSyncTimeout)
		}
	}
	if got := DeriveTimeout(math.MinInt64, math.MinInt64, false); got != MinRunTimeout {
		t.Errorf("DeriveTimeout(MinInt64, MinInt64, false) = %v, want %v", got, MinRunTimeout)
	}

	if err := ValidateTimeout(MinProbeTimeout); err != nil {
		t.Errorf("ValidateTimeout(2m) unexpected error: %v", err)
	}
	if err := ValidateTimeout(MaxSyncTimeout); err != nil {
		t.Errorf("ValidateTimeout(50m) unexpected error: %v", err)
	}
	for _, bad := range []time.Duration{0, -1 * time.Second, 51 * time.Minute, math.MaxInt64, math.MinInt64} {
		if err := ValidateTimeout(bad); !errors.Is(err, ErrInvalidTimeout) {
			t.Errorf("ValidateTimeout(%v) err = %v, want ErrInvalidTimeout", bad, err)
		}
	}

	if got, err := ValidateProvisionOverhead(0); err != nil || got != DefaultProvisionOverhead {
		t.Errorf("ValidateProvisionOverhead(0) = (%v, %v), want (%v, nil)", got, err, DefaultProvisionOverhead)
	}
	if got, err := ValidateProvisionOverhead(MaxProvisionOverhead); err != nil || got != MaxProvisionOverhead {
		t.Errorf("ValidateProvisionOverhead(Max) = (%v, %v), want (%v, nil)", got, err, MaxProvisionOverhead)
	}
	for _, bad := range []time.Duration{-time.Second, MaxProvisionOverhead + time.Nanosecond, math.MaxInt64, math.MinInt64} {
		if _, err := ValidateProvisionOverhead(bad); !errors.Is(err, ErrInvalidProvisionOverhead) {
			t.Errorf("ValidateProvisionOverhead(%v) err = %v, want ErrInvalidProvisionOverhead", bad, err)
		}
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()

	// Smoke C3 on L4: 3m timeout + 45s overhead = 3.75m -> ~0.1931 CU <= 0.35 CU.
	res, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    "L4",
		MaxCU:      0.35,
		Timeout:    3 * time.Minute,
	})
	if err != nil {
		t.Fatalf("L4 smoke Check failed: %v", err)
	}
	if !res.Allowed || res.GPUTier != "L4" || !res.RateMeasured || res.EstimatedMaxCU >= 0.35 || res.EffectiveDuration != 3*time.Minute {
		t.Errorf("unexpected L4 smoke result: %+v", res)
	}

	// Default --max-cu is 10.0: A100 30m fits (30.75m -> ~6.71 CU <= 10.0).
	if DefaultMaxCU != 10.0 {
		t.Fatalf("DefaultMaxCU = %v, want 10.0", DefaultMaxCU)
	}
	resA100, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    "A100",
		MaxCU:      DefaultMaxCU,
		Timeout:    30 * time.Minute,
	})
	if err != nil || !resA100.Allowed {
		t.Fatalf("A100 30m default Check failed: res=%+v err=%v", resA100, err)
	}

	// Explicit custom burn-rate and provision overhead.
	resCustom, err := Check(CheckRequest{
		YesSpendCU:        true,
		GPUTier:           "T4",
		MaxCU:             0.5,
		BurnRateOverride:  2.0,
		Timeout:           5 * time.Minute,
		ProvisionOverhead: 1 * time.Minute,
	})
	if err != nil || !resCustom.Allowed || resCustom.RateMeasured || math.Abs(resCustom.EstimatedMaxCU-0.2) > 1e-9 {
		t.Fatalf("custom T4 Check unexpected: res=%+v err=%v", resCustom, err)
	}

	// Failure cases.
	if _, cErr := Check(CheckRequest{YesSpendCU: false, GPUTier: "L4", MaxCU: DefaultMaxCU, Timeout: 3 * time.Minute}); !errors.Is(cErr, ErrConsentRequired) {
		t.Errorf("missing consent err = %v, want ErrConsentRequired", cErr)
	}
	for _, badMax := range []float64{0, -1, 50.1, math.NaN(), math.Inf(1)} {
		if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "L4", MaxCU: badMax, Timeout: 3 * time.Minute}); !errors.Is(cErr, ErrInvalidMaxCU) {
			t.Errorf("max-cu=%v err = %v, want ErrInvalidMaxCU", badMax, cErr)
		}
	}
	if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "L4", MaxCU: DefaultMaxCU, Timeout: 55 * time.Minute}); !errors.Is(cErr, ErrInvalidTimeout) {
		t.Errorf("timeout 55m err = %v, want ErrInvalidTimeout", cErr)
	}
	if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "TPU", MaxCU: DefaultMaxCU, Timeout: 3 * time.Minute}); !errors.Is(cErr, ErrInvalidGPUTier) {
		t.Errorf("tier TPU err = %v, want ErrInvalidGPUTier", cErr)
	}
	if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "T4", MaxCU: DefaultMaxCU, Timeout: 3 * time.Minute}); !errors.Is(cErr, ErrUnmeasuredBurnRate) {
		t.Errorf("tier T4 without burn-rate err = %v, want ErrUnmeasuredBurnRate", cErr)
	}
	exceedRes, err := Check(CheckRequest{YesSpendCU: true, GPUTier: "A100", MaxCU: DefaultMaxCU, Timeout: 50 * time.Minute})
	if !errors.Is(err, ErrBudgetExceeded) || exceedRes.Allowed {
		t.Errorf("A100 50m > 10.0 CU: res=%+v err=%v, want ErrBudgetExceeded", exceedRes, err)
	}
}

func TestCheckTTLOverheadOverflowAndRationalPrecision(t *testing.T) {
	t.Parallel()

	// P0-2: TTL > Timeout (e.g. --keep-session --ttl 50m --timeout 3m) must be billed on max(Timeout, TTL).
	ttlExceed, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    "A100",
		MaxCU:      1.0,
		Timeout:    3 * time.Minute,
		TTL:        50 * time.Minute,
	})
	if !errors.Is(err, ErrBudgetExceeded) || ttlExceed.Allowed || ttlExceed.EffectiveDuration != 50*time.Minute || ttlExceed.Timeout != 3*time.Minute {
		t.Fatalf("TTL budget exceed check unexpected: res=%+v err=%v", ttlExceed, err)
	}

	// TTL fitting MaxCU preserves Timeout while computing EffectiveDuration = max(Timeout, TTL).
	ttlOK, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    "L4",
		MaxCU:      1.0,
		Timeout:    3 * time.Minute,
		TTL:        10 * time.Minute,
	})
	if err != nil || !ttlOK.Allowed || ttlOK.Timeout != 3*time.Minute || ttlOK.EffectiveDuration != 10*time.Minute {
		t.Fatalf("TTL fitting check unexpected: res=%+v err=%v", ttlOK, err)
	}

	// TTL-only request (Timeout == 0, e.g. session up) uses TTL for both Timeout and EffectiveDuration.
	ttlOnly, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    "L4",
		MaxCU:      1.0,
		TTL:        15 * time.Minute,
	})
	if err != nil || !ttlOnly.Allowed || ttlOnly.Timeout != 15*time.Minute || ttlOnly.EffectiveDuration != 15*time.Minute {
		t.Fatalf("TTL-only check unexpected: res=%+v err=%v", ttlOnly, err)
	}

	// Invalid TTL rejected fail-closed.
	for _, badTTL := range []time.Duration{-time.Second, 51 * time.Minute} {
		if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "L4", MaxCU: 1.0, Timeout: 3 * time.Minute, TTL: badTTL}); !errors.Is(cErr, ErrInvalidTimeout) {
			t.Errorf("TTL=%v err = %v, want ErrInvalidTimeout", badTTL, cErr)
		}
	}

	// P0-5: ProvisionOverhead wraparound / negative / out-of-range rejected fail-closed.
	for _, badOH := range []time.Duration{-time.Second, MaxProvisionOverhead + time.Second, math.MaxInt64} {
		if _, cErr := Check(CheckRequest{YesSpendCU: true, GPUTier: "L4", MaxCU: 10.0, Timeout: 3 * time.Minute, ProvisionOverhead: badOH}); !errors.Is(cErr, ErrInvalidProvisionOverhead) {
			t.Errorf("ProvisionOverhead=%v err = %v, want ErrInvalidProvisionOverhead", badOH, cErr)
		}
	}

	// Exact decimal rational boundary: 0.3 CU/h * (19m15s + 45s) = 0.3 * (1/3 h) = 0.1 CU exact.
	exactRes, err := Check(CheckRequest{
		YesSpendCU:        true,
		GPUTier:           "T4",
		BurnRateOverride:  0.3,
		MaxCU:             0.1,
		Timeout:           19*time.Minute + 15*time.Second,
		ProvisionOverhead: 45 * time.Second,
	})
	if err != nil || !exactRes.Allowed {
		t.Fatalf("exact rational boundary 0.1 <= 0.1 failed: res=%+v err=%v", exactRes, err)
	}
	overRes, err := Check(CheckRequest{
		YesSpendCU:        true,
		GPUTier:           "T4",
		BurnRateOverride:  0.3,
		MaxCU:             0.1,
		Timeout:           19*time.Minute + 15*time.Second + time.Nanosecond,
		ProvisionOverhead: 45 * time.Second,
	})
	if !errors.Is(err, ErrBudgetExceeded) || overRes.Allowed {
		t.Fatalf("1ns over exact rational boundary must fail closed: res=%+v err=%v", overRes, err)
	}

	// Huge finite burn-rate overflowing float64 product fails closed.
	hugeRes, err := Check(CheckRequest{
		YesSpendCU:       true,
		GPUTier:          "T4",
		BurnRateOverride: 1e308,
		MaxCU:            MaxAllowedMaxCU,
		Timeout:          50 * time.Minute,
	})
	if !errors.Is(err, ErrBudgetExceeded) || hugeRes.Allowed {
		t.Fatalf("1e308 burn rate must fail closed: res=%+v err=%v", hugeRes, err)
	}

	// Direct internal defensive checks on computeRationalCost.
	if _, _, err := computeRationalCost(1.0, math.MaxInt64, time.Second, 10.0); !errors.Is(err, ErrInvalidTimeout) {
		t.Errorf("computeRationalCost overflow err = %v, want ErrInvalidTimeout", err)
	}
	if _, _, err := computeRationalCost(math.NaN(), time.Minute, time.Second, 10.0); !errors.Is(err, ErrInvalidBurnRate) {
		t.Errorf("computeRationalCost NaN rate err = %v, want ErrInvalidBurnRate", err)
	}
	if _, _, err := computeRationalCost(1.0, time.Minute, time.Second, math.Inf(1)); !errors.Is(err, ErrInvalidMaxCU) {
		t.Errorf("computeRationalCost Inf max err = %v, want ErrInvalidMaxCU", err)
	}
}

func TestBestTierAndAllowUnmeasured(t *testing.T) {
	t.Parallel()

	for _, alias := range []string{"best", "BEST", "auto", " AUTO "} {
		if got, err := ValidateGPUTier(alias); err != nil || got != TierBest {
			t.Errorf("ValidateGPUTier(%q) = (%q, %v), want (%q, nil)", alias, got, err, TierBest)
		}
	}

	if got, err := FallbackTiers(TierBest); err != nil || !slices.Equal(got, []string{"H100", "G4", "A100", "L4", "T4"}) {
		t.Errorf("FallbackTiers(best) = (%v, %v)", got, err)
	}

	// EstimatedRate covers all concrete tiers and rejects best/invalid.
	for tier, want := range map[string]float64{
		"L4":   RateL4CUHour,
		"A100": RateA100CUHour,
		"T4":   EstimatedT4CUHour,
		"G4":   EstimatedG4CUHour,
		"H100": EstimatedH100CUHour,
		"none": EstimatedCPUCUHour,
	} {
		if got, ok := EstimatedRate(tier); !ok || got != want {
			t.Errorf("EstimatedRate(%q) = (%v, %v), want (%v, true)", tier, got, ok, want)
		}
	}
	if _, ok := EstimatedRate(TierBest); ok {
		t.Error("EstimatedRate(best) should return false")
	}
	if _, ok := EstimatedRate("bogus"); ok {
		t.Error("EstimatedRate(bogus) should return false")
	}

	// AllowUnmeasured uses conservative reference rate while still returning measured=false.
	resH100, err := Check(CheckRequest{
		YesSpendCU:      true,
		GPUTier:         "H100",
		MaxCU:           2.0,
		AllowUnmeasured: true,
		Timeout:         2 * time.Minute,
	})
	if err != nil || !resH100.Allowed || resH100.RateMeasured || resH100.BurnRateCUHour != EstimatedH100CUHour {
		t.Fatalf("Check(H100, AllowUnmeasured) = (%+v, %v)", resH100, err)
	}

	// TierBest with MaxCU=1.0 on 2m probe skips H100 (1.146 CU > 1.0) and starts at G4 (0.825 CU).
	cands, err := ResolveBestCandidateTiers(CheckRequest{
		YesSpendCU: true,
		GPUTier:    TierBest,
		MaxCU:      1.0,
		Timeout:    2 * time.Minute,
	}, false)
	if err != nil {
		t.Fatalf("ResolveBestCandidateTiers(1.0 CU, 2m) err = %v", err)
	}
	gotTiers := make([]string, len(cands))
	for i, c := range cands {
		gotTiers[i] = c.GPUTier
	}
	if !slices.Equal(gotTiers, []string{"G4", "A100", "L4", "T4"}) {
		t.Errorf("ResolveBestCandidateTiers(1.0 CU) = %v, want [G4 A100 L4 T4]", gotTiers)
	}

	// TierBest with MaxCU=2.0 on 2m probe includes H100 first, and Check returns H100.
	topBest, err := Check(CheckRequest{
		YesSpendCU: true,
		GPUTier:    TierBest,
		MaxCU:      2.0,
		Timeout:    2 * time.Minute,
	})
	if err != nil || topBest.GPUTier != "H100" || !topBest.Allowed {
		t.Fatalf("Check(best, 2.0 CU, 2m) = (%+v, %v)", topBest, err)
	}

	// includeCPU appends "none" at the end.
	withCPU, err := ResolveBestCandidateTiers(CheckRequest{
		YesSpendCU: true,
		GPUTier:    TierBest,
		MaxCU:      0.05,
		Timeout:    2 * time.Minute,
	}, true)
	if err != nil || len(withCPU) != 1 || withCPU[0].GPUTier != "none" {
		t.Fatalf("ResolveBestCandidateTiers(0.05 CU, includeCPU) = (%+v, %v), want [none]", withCPU, err)
	}

	// P1-1: BurnRateOverride > 0 MUST be rejected fail-closed with --gpu best.
	if _, err := Check(CheckRequest{YesSpendCU: true, GPUTier: TierBest, MaxCU: 5.0, BurnRateOverride: 2.0, Timeout: 2 * time.Minute}); !errors.Is(err, ErrInvalidBurnRate) {
		t.Errorf("Check(best, BurnRateOverride=2.0) err = %v, want ErrInvalidBurnRate", err)
	}
	if _, err := ResolveBestCandidateTiers(CheckRequest{YesSpendCU: true, GPUTier: TierBest, MaxCU: 5.0, BurnRateOverride: 3.09, Timeout: 2 * time.Minute}, false); !errors.Is(err, ErrInvalidBurnRate) {
		t.Errorf("ResolveBestCandidateTiers(BurnRateOverride=3.09) err = %v, want ErrInvalidBurnRate", err)
	}

	// Fail closed if no tier fits MaxCU or inputs are invalid.
	if _, err := Check(CheckRequest{YesSpendCU: true, GPUTier: TierBest, MaxCU: 0.01, Timeout: 2 * time.Minute}); !errors.Is(err, ErrBudgetExceeded) {
		t.Errorf("Check(best, 0.01 CU) err = %v, want ErrBudgetExceeded", err)
	}
	if _, err := ResolveBestCandidateTiers(CheckRequest{YesSpendCU: false, GPUTier: TierBest, MaxCU: 1.0, Timeout: 2 * time.Minute}, false); !errors.Is(err, ErrConsentRequired) {
		t.Errorf("ResolveBestCandidateTiers missing consent err = %v, want ErrConsentRequired", err)
	}
	if _, err := ResolveBestCandidateTiers(CheckRequest{YesSpendCU: true, GPUTier: TierBest, MaxCU: 1.0, BurnRateOverride: -1, Timeout: 2 * time.Minute}, false); !errors.Is(err, ErrInvalidBurnRate) {
		t.Errorf("ResolveBestCandidateTiers negative burn rate err = %v, want ErrInvalidBurnRate", err)
	}
}

func FuzzBudgetFailClosedInvariants(f *testing.F) {
	f.Add(true, uint8(0), 10.0, 0.0, false, int64(3*time.Minute), int64(0), int64(0))
	f.Add(false, uint8(1), 50.0, 3.09, true, int64(50*time.Minute), int64(50*time.Minute), int64(45*time.Second))
	f.Add(true, uint8(6), 1.0, 2.0, true, int64(2*time.Minute), int64(50*time.Minute), int64(math.MaxInt64))
	f.Add(true, uint8(2), 0.1, 0.3, false, int64(19*time.Minute+15*time.Second), int64(0), int64(45*time.Second))
	f.Add(true, uint8(3), 100.0, 1e-9, false, int64(12*time.Hour), int64(24*time.Hour), int64(-time.Second))

	tiers := []string{"L4", "A100", "T4", "G4", "H100", "none", "best", "TPU"}

	f.Fuzz(func(t *testing.T, yes bool, tierIdx uint8, maxBudget, rate float64, allowUnmeasured bool, timeoutNs, ttlNs, overheadNs int64) {
		tier := tiers[int(tierIdx)%len(tiers)]
		timeout := time.Duration(timeoutNs)
		ttl := time.Duration(ttlNs)
		overhead := time.Duration(overheadNs)

		// 1. DeriveTimeout must always return a value within [floor, MaxSyncTimeout] without panicking.
		for _, isProbe := range []bool{false, true} {
			d := DeriveTimeout(timeout, overhead, isProbe)
			floor := MinRunTimeout
			if isProbe {
				floor = MinProbeTimeout
			}
			if d < floor || d > MaxSyncTimeout {
				t.Fatalf("DeriveTimeout(%v, %v, %t) = %v outside [%v, %v]", timeout, overhead, isProbe, d, floor, MaxSyncTimeout)
			}
		}

		// 2. Colab CU Check fail-closed invariants.
		cuRes, cuErr := Check(CheckRequest{
			YesSpendCU:        yes,
			GPUTier:           tier,
			MaxCU:             maxBudget,
			BurnRateOverride:  rate,
			AllowUnmeasured:   allowUnmeasured,
			Timeout:           timeout,
			TTL:               ttl,
			ProvisionOverhead: overhead,
		})
		if cuErr == nil {
			if !yes || !cuRes.Allowed {
				t.Fatalf("Check succeeded without consent or Allowed=true: res=%+v", cuRes)
			}
			if math.IsNaN(cuRes.EstimatedMaxCU) || math.IsInf(cuRes.EstimatedMaxCU, 0) || cuRes.EstimatedMaxCU < 0 {
				t.Fatalf("Check returned non-finite/negative cost: %+v", cuRes)
			}
			if cuRes.MaxCU <= 0 || cuRes.MaxCU > MaxAllowedMaxCU {
				t.Fatalf("Check accepted invalid MaxCU: %+v", cuRes)
			}
			if cuRes.EffectiveDuration <= 0 || cuRes.EffectiveDuration > MaxSyncTimeout {
				t.Fatalf("Check accepted out-of-range EffectiveDuration: %+v", cuRes)
			}
			if cuRes.ProvisionOverhead <= 0 || cuRes.ProvisionOverhead > MaxProvisionOverhead {
				t.Fatalf("Check accepted out-of-range ProvisionOverhead: %+v", cuRes)
			}
			if tier == "best" && rate != 0 {
				t.Fatalf("Check accepted BurnRateOverride with best tier: rate=%v res=%+v", rate, cuRes)
			}
			rRat, _ := new(big.Rat).SetString(strconv.FormatFloat(cuRes.BurnRateCUHour, 'g', -1, 64))
			mRat, _ := new(big.Rat).SetString(strconv.FormatFloat(cuRes.MaxCU, 'g', -1, 64))
			dRat := new(big.Rat).SetFrac64(int64(cuRes.EffectiveDuration+cuRes.ProvisionOverhead), int64(time.Hour))
			if new(big.Rat).Mul(rRat, dRat).Cmp(mRat) > 0 {
				t.Fatalf("Check violated exact rational ceiling: %+v", cuRes)
			}
		} else if cuRes.Allowed {
			t.Fatalf("Check returned error %v with Allowed=true: %+v", cuErr, cuRes)
		}

		// 3. SSH USD CheckBudgetUSD fail-closed invariants.
		usdRes, usdErr := CheckBudgetUSD(CheckUSDRequest{
			YesSpendUSD:       yes,
			HourlyRateUSD:     rate,
			MaxUSD:            maxBudget,
			Timeout:           timeout,
			TTL:               ttl,
			ProvisionOverhead: overhead,
		})
		if usdErr == nil {
			if !yes || !usdRes.Allowed {
				t.Fatalf("CheckBudgetUSD succeeded without consent or Allowed=true: res=%+v", usdRes)
			}
			if math.IsNaN(usdRes.EstimatedMaxUSD) || math.IsInf(usdRes.EstimatedMaxUSD, 0) || usdRes.EstimatedMaxUSD < 0 {
				t.Fatalf("CheckBudgetUSD returned non-finite/negative cost: %+v", usdRes)
			}
			if usdRes.HourlyRateUSD < MinRateFloor || usdRes.MaxUSD <= 0 || usdRes.MaxUSD > MaxAllowedMaxUSD {
				t.Fatalf("CheckBudgetUSD accepted out-of-range rate/max: %+v", usdRes)
			}
			if usdRes.EffectiveTimeout <= 0 || usdRes.EffectiveTimeout > MaxSSHCampaignTimeout {
				t.Fatalf("CheckBudgetUSD accepted out-of-range EffectiveTimeout: %+v", usdRes)
			}
			if usdRes.ProvisionOverhead <= 0 || usdRes.ProvisionOverhead > MaxProvisionOverhead {
				t.Fatalf("CheckBudgetUSD accepted out-of-range ProvisionOverhead: %+v", usdRes)
			}
		} else if usdRes.Allowed {
			t.Fatalf("CheckBudgetUSD returned error %v with Allowed=true: %+v", usdErr, usdRes)
		}
	})
}
