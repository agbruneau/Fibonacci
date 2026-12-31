package budget

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestValidateSSHTimeouts(t *testing.T) {
	t.Parallel()

	for _, ok := range []time.Duration{time.Second, 50 * time.Minute, 6 * time.Hour, MaxSSHStepTimeout} {
		if err := ValidateSSHTimeout(ok); err != nil {
			t.Errorf("ValidateSSHTimeout(%v) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []time.Duration{0, -time.Second, MaxSSHStepTimeout + time.Second} {
		if err := ValidateSSHTimeout(bad); !errors.Is(err, ErrInvalidSSHTimeout) {
			t.Errorf("ValidateSSHTimeout(%v) err = %v, want ErrInvalidSSHTimeout", bad, err)
		}
	}

	for _, ok := range []time.Duration{time.Minute, MaxSSHStepTimeout, MaxSSHCampaignTimeout} {
		if err := ValidateSSHCampaignTimeout(ok); err != nil {
			t.Errorf("ValidateSSHCampaignTimeout(%v) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []time.Duration{0, -time.Minute, MaxSSHCampaignTimeout + time.Second} {
		if err := ValidateSSHCampaignTimeout(bad); !errors.Is(err, ErrInvalidSSHTimeout) {
			t.Errorf("ValidateSSHCampaignTimeout(%v) err = %v, want ErrInvalidSSHTimeout", bad, err)
		}
	}

	// Ensure Colab 50m ceiling remains unchanged alongside SSH 12h/24h constants.
	if MaxSyncTimeout != 50*time.Minute {
		t.Fatalf("MaxSyncTimeout = %v, want 50m", MaxSyncTimeout)
	}
	if DefaultMaxUSD != 5.00 || MaxAllowedMaxUSD != 100.0 {
		t.Fatalf("unexpected USD defaults: DefaultMaxUSD=%v MaxAllowedMaxUSD=%v", DefaultMaxUSD, MaxAllowedMaxUSD)
	}
}

func TestCheckBudgetUSDNominalAndCampaign(t *testing.T) {
	t.Parallel()

	// Single run: $2.00/h * (2h + 45s) = $4.025 <= $5.00.
	res, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 2.00,
		MaxUSD:        DefaultMaxUSD,
		Timeout:       2 * time.Hour,
	})
	if err != nil {
		t.Fatalf("single run CheckBudgetUSD failed: %v", err)
	}
	wantUSD := 2.00 * (2*time.Hour + DefaultProvisionOverhead).Hours()
	if !res.Allowed || res.EffectiveTimeout != 2*time.Hour || res.ProvisionOverhead != DefaultProvisionOverhead || math.Abs(res.EstimatedMaxUSD-wantUSD) > 1e-9 {
		t.Fatalf("unexpected single run CheckUSDResult: %+v", res)
	}

	// MinRateFloor boundary passes.
	resFloor, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: MinRateFloor,
		MaxUSD:        1.0,
		Timeout:       time.Hour,
	})
	if err != nil || !resFloor.Allowed {
		t.Fatalf("MinRateFloor CheckBudgetUSD failed: res=%+v err=%v", resFloor, err)
	}

	// Campaign: sum(10h, 10h, 10h) = 30h clamped by CampaignTimeout = 24h -> $3.50/h * (24h + 45s) <= $100.
	resClamp, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:     true,
		HourlyRateUSD:   3.50,
		MaxUSD:          MaxAllowedMaxUSD,
		StepTimeouts:    []time.Duration{10 * time.Hour, 10 * time.Hour, 10 * time.Hour},
		CampaignTimeout: MaxSSHCampaignTimeout,
	})
	if err != nil {
		t.Fatalf("clamped campaign CheckBudgetUSD failed: %v", err)
	}
	if !resClamp.Allowed || resClamp.EffectiveTimeout != MaxSSHCampaignTimeout {
		t.Fatalf("expected EffectiveTimeout=24h, got %+v", resClamp)
	}

	// Campaign: sum(2h, 3h) = 5h < CampaignTimeout 24h -> EffectiveTimeout = 5h.
	resSum, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:       true,
		HourlyRateUSD:     1.00,
		MaxUSD:            10.0,
		StepTimeouts:      []time.Duration{2 * time.Hour, 3 * time.Hour},
		CampaignTimeout:   24 * time.Hour,
		ProvisionOverhead: time.Minute,
	})
	if err != nil || !resSum.Allowed || resSum.EffectiveTimeout != 5*time.Hour || resSum.ProvisionOverhead != time.Minute {
		t.Fatalf("sum < campaign timeout unexpected: res=%+v err=%v", resSum, err)
	}

	// Campaign with StepTimeouts only (no explicit CampaignTimeout) within 24h.
	resStepsOnly, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 1.50,
		MaxUSD:        20.0,
		StepTimeouts:  []time.Duration{4 * time.Hour, 6 * time.Hour},
	})
	if err != nil || !resStepsOnly.Allowed || resStepsOnly.EffectiveTimeout != 10*time.Hour {
		t.Fatalf("steps-only campaign unexpected: res=%+v err=%v", resStepsOnly, err)
	}

	// Campaign with CampaignTimeout only (no StepTimeouts).
	resCampOnly, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:     true,
		HourlyRateUSD:   2.00,
		MaxUSD:          50.0,
		CampaignTimeout: 20 * time.Hour,
	})
	if err != nil || !resCampOnly.Allowed || resCampOnly.EffectiveTimeout != 20*time.Hour {
		t.Fatalf("campaign-only unexpected: res=%+v err=%v", resCampOnly, err)
	}

	// Campaign with both Timeout and CampaignTimeout (no StepTimeouts): takes min.
	resTimeoutAndCamp, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:     true,
		HourlyRateUSD:   2.00,
		MaxUSD:          50.0,
		Timeout:         8 * time.Hour,
		CampaignTimeout: 20 * time.Hour,
	})
	if err != nil || !resTimeoutAndCamp.Allowed || resTimeoutAndCamp.EffectiveTimeout != 8*time.Hour {
		t.Fatalf("timeout+campaign unexpected: res=%+v err=%v", resTimeoutAndCamp, err)
	}

	// TTL-only single request (Timeout == 0) and TTL > Timeout (--keep-session).
	resTTLOnly, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 1.00,
		MaxUSD:        10.0,
		TTL:           4 * time.Hour,
	})
	if err != nil || !resTTLOnly.Allowed || resTTLOnly.EffectiveTimeout != 4*time.Hour {
		t.Fatalf("TTL-only SSH check unexpected: res=%+v err=%v", resTTLOnly, err)
	}
	resTTLMax, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 1.00,
		MaxUSD:        10.0,
		Timeout:       1 * time.Hour,
		TTL:           6 * time.Hour,
	})
	if err != nil || !resTTLMax.Allowed || resTTLMax.EffectiveTimeout != 6*time.Hour {
		t.Fatalf("Timeout+TTL SSH check unexpected: res=%+v err=%v", resTTLMax, err)
	}

	// Exact rational decimal boundary: $0.30/h * (9h59m15s + 45s) = $3.00 exact.
	resExact, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:       true,
		HourlyRateUSD:     0.3,
		MaxUSD:            3.0,
		Timeout:           9*time.Hour + 59*time.Minute + 15*time.Second,
		ProvisionOverhead: 45 * time.Second,
	})
	if err != nil || !resExact.Allowed {
		t.Fatalf("exact USD rational boundary failed: res=%+v err=%v", resExact, err)
	}
}

// PROTO-04 negative witnesses: every SEC-P5-01 guard fails closed before any network call.
func TestCheckBudgetUSDRejectsViolations(t *testing.T) {
	t.Parallel()

	// Missing --yes-spend-usd consent.
	if _, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   false,
		HourlyRateUSD: 1.50,
		MaxUSD:        DefaultMaxUSD,
		Timeout:       time.Hour,
	}); !errors.Is(err, ErrUSDConsentRequired) {
		t.Errorf("missing consent err = %v, want ErrUSDConsentRequired", err)
	}

	// Invalid hourly rate (0, below MinRateFloor, negative, NaN, +Inf, -Inf).
	for _, badRate := range []float64{0, 1e-300, 0.0009, -0.5, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := CheckBudgetUSD(CheckUSDRequest{
			YesSpendUSD:   true,
			HourlyRateUSD: badRate,
			MaxUSD:        DefaultMaxUSD,
			Timeout:       time.Hour,
		}); !errors.Is(err, ErrInvalidHourlyRateUSD) {
			t.Errorf("hourly_rate=%v err = %v, want ErrInvalidHourlyRateUSD", badRate, err)
		}
	}

	// Invalid max-usd (0, -1, 100.01, NaN, +Inf, -Inf).
	for _, badMax := range []float64{0, -1, 100.01, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := CheckBudgetUSD(CheckUSDRequest{
			YesSpendUSD:   true,
			HourlyRateUSD: 1.50,
			MaxUSD:        badMax,
			Timeout:       time.Hour,
		}); !errors.Is(err, ErrInvalidMaxUSD) {
			t.Errorf("max_usd=%v err = %v, want ErrInvalidMaxUSD", badMax, err)
		}
	}

	// Invalid ProvisionOverhead (negative, > 15m, int64 overflow witness).
	for _, badOH := range []time.Duration{-time.Second, MaxProvisionOverhead + time.Second, math.MaxInt64} {
		if _, err := CheckBudgetUSD(CheckUSDRequest{
			YesSpendUSD:       true,
			HourlyRateUSD:     1.50,
			MaxUSD:            DefaultMaxUSD,
			Timeout:           time.Hour,
			ProvisionOverhead: badOH,
		}); !errors.Is(err, ErrInvalidProvisionOverhead) {
			t.Errorf("overhead=%v err = %v, want ErrInvalidProvisionOverhead", badOH, err)
		}
	}

	// Step timeout > 12h, <= 0, campaign timeout > 24h, negative campaign timeout,
	// invalid TTL, invalid Timeout alongside StepTimeouts, or steps-only sum > 24h.
	timeoutCases := []CheckUSDRequest{
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: 0},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: MaxSSHStepTimeout + time.Second},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: time.Hour, TTL: MaxSSHStepTimeout + time.Second},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: time.Hour, TTL: -time.Minute},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, CampaignTimeout: MaxSSHCampaignTimeout + time.Second},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, CampaignTimeout: -time.Minute},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: MaxSSHStepTimeout + time.Second, CampaignTimeout: 24 * time.Hour},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: -time.Minute, StepTimeouts: []time.Duration{2 * time.Hour}},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, Timeout: MaxSSHStepTimeout + time.Second, StepTimeouts: []time.Duration{2 * time.Hour}},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, StepTimeouts: []time.Duration{MaxSSHStepTimeout + time.Second}, CampaignTimeout: 24 * time.Hour},
		{YesSpendUSD: true, HourlyRateUSD: 1, MaxUSD: 10, StepTimeouts: []time.Duration{12 * time.Hour, 12 * time.Hour, time.Hour}},
	}
	for i, tc := range timeoutCases {
		if _, err := CheckBudgetUSD(tc); !errors.Is(err, ErrInvalidSSHTimeout) {
			t.Errorf("timeout case #%d err = %v, want ErrInvalidSSHTimeout", i, err)
		}
	}

	// P0-2: TTL > Timeout triggers ErrUSDBudgetExceeded even when Timeout alone would fit.
	ttlOver, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 1.00,
		MaxUSD:        DefaultMaxUSD,
		Timeout:       5 * time.Minute,
		TTL:           12 * time.Hour,
	})
	if !errors.Is(err, ErrUSDBudgetExceeded) || ttlOver.Allowed || ttlOver.EffectiveTimeout != 12*time.Hour {
		t.Errorf("TTL budget exceed: res=%+v err=%v, want ErrUSDBudgetExceeded", ttlOver, err)
	}

	// Budget exceeded: $4.00/h * (2h + 45s) = $8.05 > $5.00.
	res, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 4.00,
		MaxUSD:        DefaultMaxUSD,
		Timeout:       2 * time.Hour,
	})
	if !errors.Is(err, ErrUSDBudgetExceeded) || res.Allowed || res.EstimatedMaxUSD <= DefaultMaxUSD {
		t.Errorf("exceeded budget: res=%+v err=%v, want ErrUSDBudgetExceeded", res, err)
	}

	// Exact rational boundary exceeded by 1ns.
	overExact, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:       true,
		HourlyRateUSD:     0.3,
		MaxUSD:            3.0,
		Timeout:           9*time.Hour + 59*time.Minute + 15*time.Second + time.Nanosecond,
		ProvisionOverhead: 45 * time.Second,
	})
	if !errors.Is(err, ErrUSDBudgetExceeded) || overExact.Allowed {
		t.Errorf("1ns over exact USD boundary must fail closed: res=%+v err=%v", overExact, err)
	}

	// Huge finite rate overflowing float64 fails closed.
	hugeRate, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:   true,
		HourlyRateUSD: 1e308,
		MaxUSD:        MaxAllowedMaxUSD,
		Timeout:       2 * time.Hour,
	})
	if !errors.Is(err, ErrUSDBudgetExceeded) || hugeRate.Allowed {
		t.Errorf("1e308 hourly rate must fail closed: res=%+v err=%v", hugeRate, err)
	}

	// Overflow-safe sum of many 12h steps capped by CampaignTimeout = 24h, then exceeding budget.
	hugeSteps := make([]time.Duration, 3)
	hugeSteps[0], hugeSteps[1], hugeSteps[2] = 12*time.Hour, 12*time.Hour, 12*time.Hour
	resHuge, err := CheckBudgetUSD(CheckUSDRequest{
		YesSpendUSD:     true,
		HourlyRateUSD:   5.00,
		MaxUSD:          100.0,
		StepTimeouts:    hugeSteps,
		CampaignTimeout: MaxSSHCampaignTimeout,
	})
	if !errors.Is(err, ErrUSDBudgetExceeded) || resHuge.Allowed || resHuge.EffectiveTimeout != MaxSSHCampaignTimeout {
		t.Errorf("clamped 24h budget exceed: res=%+v err=%v", resHuge, err)
	}
}
