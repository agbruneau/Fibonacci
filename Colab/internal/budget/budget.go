package budget

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	// RateVersion identifies the calibration date of the built-in CU/h rate table.
	RateVersion = "2026-12-23"

	// DefaultMaxCU is the default per-command Compute Unit ceiling.
	DefaultMaxCU = 10.0
	// MaxAllowedMaxCU is the hard upper bound accepted for --max-cu.
	MaxAllowedMaxCU = 50.0

	// MinProbeTimeout is the minimum derived timeout for remote hardware probes.
	MinProbeTimeout = 2 * time.Minute
	// MinRunTimeout is the minimum derived timeout for short remote calculations.
	MinRunTimeout = 3 * time.Minute
	// MaxSyncTimeout is the hard ceiling keeping a 10-minute safety buffer before
	// Google Colab's 60-minute proxy timeout (SEC-COL-05).
	MaxSyncTimeout = 50 * time.Minute
	// ProxyWindow is the observed Colab proxy expiration window.
	ProxyWindow = 60 * time.Minute
	// DefaultProvisionOverhead accounts for measured VM cold-boot duration (21-44s).
	DefaultProvisionOverhead = 45 * time.Second

	// TierBest selects the strongest available GPU fitting budget and plan constraints.
	TierBest = "best"

	// RateL4CUHour is the measured Compute Unit burn rate for an L4 runtime.
	RateL4CUHour = 3.09
	// RateA100CUHour is the measured Compute Unit burn rate for an A100 runtime.
	RateA100CUHour = 13.10

	// Conservative reference CU/h rates for unmeasured tiers (aligned with
	// Cockpit COLAB_PROFILES). Used only when AllowUnmeasured or TierBest is set.
	EstimatedT4CUHour   = 1.96
	EstimatedG4CUHour   = 18.0
	EstimatedH100CUHour = 25.0
	EstimatedCPUCUHour  = 0.10
)

var (
	// ErrConsentRequired is returned when --yes-spend-cu is omitted before VM allocation.
	ErrConsentRequired = errors.New("budget: explicit --yes-spend-cu consent is required before allocating a Colab VM")
	// ErrInvalidGPUTier is returned when --gpu is outside the strict allowlist.
	ErrInvalidGPUTier = errors.New("budget: unsupported GPU tier")
	// ErrInvalidMaxCU is returned when --max-cu is not finite or outside (0, 50].
	ErrInvalidMaxCU = errors.New("budget: --max-cu must be finite and in (0, 50]")
	// ErrInvalidBurnRate is returned when --burn-rate is negative, NaN, or infinite.
	ErrInvalidBurnRate = errors.New("budget: --burn-rate must be finite and non-negative")
	// ErrUnmeasuredBurnRate is returned when a tier has no measured rate and --burn-rate was omitted.
	ErrUnmeasuredBurnRate = errors.New("budget: unmeasured CU/h rate for tier; specify --burn-rate explicitly")
	// ErrInvalidTimeout is returned when --timeout or --ttl is outside (0, 50m].
	ErrInvalidTimeout = errors.New("budget: duration must be in (0, 50m]")
	// ErrBudgetExceeded is returned when worst-case EstimatedMaxCU exceeds MaxCU.
	ErrBudgetExceeded = errors.New("budget: worst-case estimated CU exceeds --max-cu ceiling")
)

var (
	descendingFallbackOrder = []string{"H100", "G4", "A100", "L4", "T4", "none"}
	bestGPUOrder            = []string{"H100", "G4", "A100", "L4", "T4"}
)

// CheckRequest holds all inputs required to evaluate SEC-COL-01 before calling colab new.
type CheckRequest struct {
	YesSpendCU        bool
	GPUTier           string
	MaxCU             float64
	BurnRateOverride  float64
	AllowUnmeasured   bool
	Timeout           time.Duration
	ProvisionOverhead time.Duration
}

// CheckResult reports the deterministic pre-flight Compute Unit calculation.
type CheckResult struct {
	GPUTier           string
	BurnRateCUHour    float64
	RateVersion       string
	RateMeasured      bool
	Timeout           time.Duration
	ProvisionOverhead time.Duration
	EstimatedMaxCU    float64
	MaxCU             float64
	Allowed           bool
}

// ValidateGPUTier validates a requested GPU tier against the strict allowlist
// {best, none, T4, L4, G4, A100, H100} (accepting "auto" as an alias for "best")
// and returns its canonical casing.
func ValidateGPUTier(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "BEST", "AUTO":
		return TierBest, nil
	case "NONE":
		return "none", nil
	case "T4":
		return "T4", nil
	case "L4":
		return "L4", nil
	case "G4":
		return "G4", nil
	case "A100":
		return "A100", nil
	case "H100":
		return "H100", nil
	default:
		return "", fmt.Errorf("%w %q (allowed: best, none, T4, L4, G4, A100, H100)", ErrInvalidGPUTier, raw)
	}
}

// BestGPUTiers returns the descending GPU performance order used by --gpu best.
func BestGPUTiers() []string {
	out := make([]string, len(bestGPUOrder))
	copy(out, bestGPUOrder)
	return out
}

// MeasuredRate returns the versioned empirical CU/h rate for a canonical tier.
// Only empirically measured tiers (L4, A100) return measured=true.
func MeasuredRate(tier string) (rate float64, measured bool) {
	canon, err := ValidateGPUTier(tier)
	if err != nil {
		return 0, false
	}
	switch canon {
	case "L4":
		return RateL4CUHour, true
	case "A100":
		return RateA100CUHour, true
	default:
		return 0, false
	}
}

// EstimatedRate returns the measured CU/h rate when available, or the
// conservative reference estimate for unmeasured concrete tiers.
func EstimatedRate(tier string) (rate float64, ok bool) {
	canon, err := ValidateGPUTier(tier)
	if err != nil {
		return 0, false
	}
	switch canon {
	case "L4":
		return RateL4CUHour, true
	case "A100":
		return RateA100CUHour, true
	case "T4":
		return EstimatedT4CUHour, true
	case "G4":
		return EstimatedG4CUHour, true
	case "H100":
		return EstimatedH100CUHour, true
	case "none":
		return EstimatedCPUCUHour, true
	default:
		return 0, false
	}
}

// ResolveBurnRate returns the CU/h burn rate for tier, honoring an explicit
// positive override or failing closed for unmeasured tiers.
func ResolveBurnRate(tier string, override float64) (rate float64, measured bool, err error) {
	return ResolveBurnRateWithPolicy(tier, override, false)
}

// ResolveBurnRateWithPolicy returns the CU/h burn rate for tier. When
// allowUnmeasured is true and override is zero, unmeasured tiers fall back to
// conservative reference rates while still returning measured=false.
func ResolveBurnRateWithPolicy(tier string, override float64, allowUnmeasured bool) (rate float64, measured bool, err error) {
	canon, err := ValidateGPUTier(tier)
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(override) || math.IsInf(override, 0) || override < 0 {
		return 0, false, fmt.Errorf("%w: got %v", ErrInvalidBurnRate, override)
	}
	if override > 0 {
		return override, false, nil
	}
	if r, ok := MeasuredRate(canon); ok {
		return r, true, nil
	}
	if allowUnmeasured {
		if r, ok := EstimatedRate(canon); ok {
			return r, false, nil
		}
	}
	return 0, false, fmt.Errorf("%w (%s)", ErrUnmeasuredBurnRate, canon)
}

// FallbackTiers returns strictly cheaper runtime tiers after startTier so
// quota fallback never upgrades to a more expensive accelerator.
// For TierBest, it returns the full descending GPU preference list.
func FallbackTiers(startTier string) ([]string, error) {
	canon, err := ValidateGPUTier(startTier)
	if err != nil {
		return nil, err
	}
	if canon == TierBest {
		return BestGPUTiers(), nil
	}
	for i, t := range descendingFallbackOrder {
		if t == canon {
			if i+1 >= len(descendingFallbackOrder) {
				return nil, nil
			}
			out := make([]string, len(descendingFallbackOrder)-(i+1))
			copy(out, descendingFallbackOrder[i+1:])
			return out, nil
		}
	}
	return nil, nil
}

// DeriveTimeout computes the default per-run timeout from estimated execution
// and build overhead, clamped to [2m (probe) or 3m (run), 50m].
func DeriveTimeout(estimatedRun, buildOverhead time.Duration, isProbe bool) time.Duration {
	floor := MinRunTimeout
	if isProbe {
		floor = MinProbeTimeout
	}
	if estimatedRun < 0 {
		estimatedRun = 0
	}
	if buildOverhead < 0 {
		buildOverhead = 0
	}
	var candidate time.Duration
	if isProbe {
		candidate = max(estimatedRun+buildOverhead, floor)
	} else {
		candidate = 2*estimatedRun + buildOverhead
	}
	if candidate < floor {
		return floor
	}
	if candidate > MaxSyncTimeout {
		return MaxSyncTimeout
	}
	return candidate
}

// ValidateTimeout enforces the synchronous proxy safety ceiling (0, 50m].
func ValidateTimeout(d time.Duration) error {
	if d <= 0 || d > MaxSyncTimeout {
		return fmt.Errorf("%w: got %s", ErrInvalidTimeout, d)
	}
	return nil
}

// Check evaluates all SEC-COL-01 spending invariants before any VM allocation.
// When GPUTier is TierBest, it resolves the strongest GPU tier fitting MaxCU.
func Check(req CheckRequest) (CheckResult, error) {
	if err := validateCommonCheckInputs(req); err != nil {
		return CheckResult{}, err
	}
	tier, err := ValidateGPUTier(req.GPUTier)
	if err != nil {
		return CheckResult{}, err
	}
	if tier == TierBest {
		candidates, cErr := ResolveBestCandidateTiers(req, false)
		if cErr != nil {
			return CheckResult{}, cErr
		}
		return candidates[0], nil
	}
	return checkConcreteTier(req, tier)
}

// ResolveBestCandidateTiers evaluates GPU tiers in descending performance order
// (H100 -> G4 -> A100 -> L4 -> T4, plus optional CPU "none") and returns every
// tier that satisfies SEC-COL-01 within req.MaxCU.
func ResolveBestCandidateTiers(req CheckRequest, includeCPU bool) ([]CheckResult, error) {
	if err := validateCommonCheckInputs(req); err != nil {
		return nil, err
	}
	if math.IsNaN(req.BurnRateOverride) || math.IsInf(req.BurnRateOverride, 0) || req.BurnRateOverride < 0 {
		return nil, fmt.Errorf("%w: got %v", ErrInvalidBurnRate, req.BurnRateOverride)
	}
	order := BestGPUTiers()
	if includeCPU {
		order = append(order, "none")
	}

	candidates := make([]CheckResult, 0, len(order))
	var lastBudgetErr error
	for _, tier := range order {
		subReq := req
		subReq.GPUTier = tier
		subReq.AllowUnmeasured = true
		res, err := checkConcreteTier(subReq, tier)
		if err != nil {
			lastBudgetErr = err
			continue
		}
		candidates = append(candidates, res)
	}
	if len(candidates) == 0 {
		return nil, lastBudgetErr
	}
	return candidates, nil
}

func validateCommonCheckInputs(req CheckRequest) error {
	if !req.YesSpendCU {
		return ErrConsentRequired
	}
	if math.IsNaN(req.MaxCU) || math.IsInf(req.MaxCU, 0) || req.MaxCU <= 0 || req.MaxCU > MaxAllowedMaxCU {
		return fmt.Errorf("%w: got %v", ErrInvalidMaxCU, req.MaxCU)
	}
	return ValidateTimeout(req.Timeout)
}

func checkConcreteTier(req CheckRequest, tier string) (CheckResult, error) {
	rate, measured, err := ResolveBurnRateWithPolicy(tier, req.BurnRateOverride, req.AllowUnmeasured)
	if err != nil {
		return CheckResult{}, err
	}

	overhead := req.ProvisionOverhead
	if overhead <= 0 {
		overhead = DefaultProvisionOverhead
	}
	estMaxCU := rate * (req.Timeout + overhead).Hours()
	res := CheckResult{
		GPUTier:           tier,
		BurnRateCUHour:    rate,
		RateVersion:       RateVersion,
		RateMeasured:      measured,
		Timeout:           req.Timeout,
		ProvisionOverhead: overhead,
		EstimatedMaxCU:    estMaxCU,
		MaxCU:             req.MaxCU,
		Allowed:           estMaxCU <= req.MaxCU,
	}
	if !res.Allowed {
		return res, fmt.Errorf("%w: %.4f CU > %.4f CU (tier=%s rate=%.2f CU/h timeout=%s overhead=%s)",
			ErrBudgetExceeded, estMaxCU, req.MaxCU, tier, rate, req.Timeout, overhead)
	}
	return res, nil
}
