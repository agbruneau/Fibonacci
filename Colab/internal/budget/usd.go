package budget

import (
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	// DefaultMaxUSD is the default per-command USD ceiling for --provider ssh (SEC-P5-01).
	DefaultMaxUSD = 5.00
	// MaxAllowedMaxUSD is the hard upper bound accepted for --max-usd.
	MaxAllowedMaxUSD = 100.0

	// MaxSSHStepTimeout is the hard per-run or per-step ceiling on --provider ssh (12h).
	MaxSSHStepTimeout = 12 * time.Hour
	// MaxSSHCampaignTimeout is the hard multi-step campaign ceiling on --provider ssh (24h).
	MaxSSHCampaignTimeout = 24 * time.Hour
)

var (
	// ErrUSDConsentRequired is returned when --yes-spend-usd is omitted before an SSH connection.
	ErrUSDConsentRequired = errors.New("budget: explicit --yes-spend-usd consent is required before connecting to an SSH VM")
	// ErrInvalidHourlyRateUSD is returned when --hourly-rate-usd is missing, non-finite, or below MinRateFloor.
	ErrInvalidHourlyRateUSD = errors.New("budget: --hourly-rate-usd must be finite and >= 0.001")
	// ErrInvalidMaxUSD is returned when --max-usd is not finite or outside (0, 100].
	ErrInvalidMaxUSD = errors.New("budget: --max-usd must be finite and in (0, 100]")
	// ErrInvalidSSHTimeout is returned when an SSH step/TTL timeout exceeds (0, 12h] or campaign timeout exceeds (0, 24h].
	ErrInvalidSSHTimeout = errors.New("budget: SSH timeout must be in (0, 12h] per step and (0, 24h] per campaign")
	// ErrUSDBudgetExceeded is returned when worst-case EstimatedMaxUSD exceeds MaxUSD.
	ErrUSDBudgetExceeded = errors.New("budget: worst-case estimated USD exceeds --max-usd ceiling")
)

// CheckUSDRequest holds all inputs required to evaluate SEC-P5-01 before opening an SSH session.
// For single runs (probe/run/cross-verify), set Timeout in (0, 12h] (and optional TTL in (0, 12h]
// for --keep-session; effective duration is max(Timeout, TTL)).
// For multi-step campaigns, set StepTimeouts (each in (0, 12h]) and/or CampaignTimeout (in (0, 24h]);
// effective timeout is computed as max(min(sum(StepTimeouts), CampaignTimeout), TTL).
type CheckUSDRequest struct {
	YesSpendUSD       bool
	HourlyRateUSD     float64
	MaxUSD            float64
	Timeout           time.Duration
	TTL               time.Duration
	StepTimeouts      []time.Duration
	CampaignTimeout   time.Duration
	ProvisionOverhead time.Duration
}

// CheckUSDResult reports the deterministic pre-flight USD FinOps calculation.
type CheckUSDResult struct {
	HourlyRateUSD     float64
	EffectiveTimeout  time.Duration
	ProvisionOverhead time.Duration
	EstimatedMaxUSD   float64
	MaxUSD            float64
	Allowed           bool
}

// ValidateSSHTimeout enforces the per-run / per-step SSH ceiling (0, 12h].
func ValidateSSHTimeout(d time.Duration) error {
	if d <= 0 || d > MaxSSHStepTimeout {
		return fmt.Errorf("%w: step timeout got %s (allowed: (0, %s])", ErrInvalidSSHTimeout, d, MaxSSHStepTimeout)
	}
	return nil
}

// ValidateSSHCampaignTimeout enforces the multi-step SSH campaign ceiling (0, 24h].
func ValidateSSHCampaignTimeout(d time.Duration) error {
	if d <= 0 || d > MaxSSHCampaignTimeout {
		return fmt.Errorf("%w: campaign timeout got %s (allowed: (0, %s])", ErrInvalidSSHTimeout, d, MaxSSHCampaignTimeout)
	}
	return nil
}

// CheckBudgetUSD evaluates all SEC-P5-01 USD/h spending invariants fail-closed
// before any SSH connection is opened.
func CheckBudgetUSD(req CheckUSDRequest) (CheckUSDResult, error) {
	if !req.YesSpendUSD {
		return CheckUSDResult{}, ErrUSDConsentRequired
	}
	if math.IsNaN(req.HourlyRateUSD) || math.IsInf(req.HourlyRateUSD, 0) || req.HourlyRateUSD < MinRateFloor {
		return CheckUSDResult{}, fmt.Errorf("%w: got %v", ErrInvalidHourlyRateUSD, req.HourlyRateUSD)
	}
	if math.IsNaN(req.MaxUSD) || math.IsInf(req.MaxUSD, 0) || req.MaxUSD <= 0 || req.MaxUSD > MaxAllowedMaxUSD {
		return CheckUSDResult{}, fmt.Errorf("%w: got %v", ErrInvalidMaxUSD, req.MaxUSD)
	}

	effectiveTimeout, err := resolveEffectiveSSHTimeout(req)
	if err != nil {
		return CheckUSDResult{}, err
	}
	overhead, err := ValidateProvisionOverhead(req.ProvisionOverhead)
	if err != nil {
		return CheckUSDResult{}, err
	}

	estMaxUSD, allowed, cErr := computeRationalCost(req.HourlyRateUSD, effectiveTimeout, overhead, req.MaxUSD)
	if cErr != nil {
		return CheckUSDResult{}, cErr
	}
	res := CheckUSDResult{
		HourlyRateUSD:     req.HourlyRateUSD,
		EffectiveTimeout:  effectiveTimeout,
		ProvisionOverhead: overhead,
		EstimatedMaxUSD:   estMaxUSD,
		MaxUSD:            req.MaxUSD,
		Allowed:           allowed,
	}
	if !res.Allowed {
		return res, fmt.Errorf("%w: $%.4f > $%.4f (rate=$%.4f/h effective_timeout=%s overhead=%s)",
			ErrUSDBudgetExceeded, estMaxUSD, req.MaxUSD, req.HourlyRateUSD, effectiveTimeout, overhead)
	}
	return res, nil
}

func resolveEffectiveSSHTimeout(req CheckUSDRequest) (time.Duration, error) {
	if req.TTL != 0 {
		if err := ValidateSSHTimeout(req.TTL); err != nil {
			return 0, err
		}
	}
	if len(req.StepTimeouts) == 0 && req.CampaignTimeout == 0 {
		if req.Timeout == 0 && req.TTL > 0 {
			return req.TTL, nil
		}
		if err := ValidateSSHTimeout(req.Timeout); err != nil {
			return 0, err
		}
		return max(req.Timeout, req.TTL), nil
	}
	if req.Timeout != 0 {
		if err := ValidateSSHTimeout(req.Timeout); err != nil {
			return 0, err
		}
	}
	if req.CampaignTimeout != 0 {
		if err := ValidateSSHCampaignTimeout(req.CampaignTimeout); err != nil {
			return 0, err
		}
	}

	base, err := resolveSSHCampaignBaseTimeout(req)
	if err != nil {
		return 0, err
	}
	return max(base, req.TTL), nil
}

func resolveSSHCampaignBaseTimeout(req CheckUSDRequest) (time.Duration, error) {
	if len(req.StepTimeouts) == 0 {
		if req.Timeout != 0 {
			return min(req.Timeout, req.CampaignTimeout), nil
		}
		return req.CampaignTimeout, nil
	}

	var stepSum time.Duration
	for _, st := range req.StepTimeouts {
		if err := ValidateSSHTimeout(st); err != nil {
			return 0, err
		}
		if stepSum > math.MaxInt64-st {
			stepSum = math.MaxInt64
		} else {
			stepSum += st
		}
	}

	if req.CampaignTimeout > 0 {
		return min(stepSum, req.CampaignTimeout), nil
	}
	if err := ValidateSSHCampaignTimeout(stepSum); err != nil {
		return 0, err
	}
	return stepSum, nil
}
