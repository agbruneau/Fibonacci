package colab

import (
	"fmt"
	"math"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
)

// Default CU budget thresholds aligned with DashboardPRD.md FR-GPU-03 / Q12.
const (
	DefaultWarnCU       = config.DefaultWarnCU
	DefaultSoftBlockCU  = config.DefaultSoftBlockCU
	DefaultLowBalanceCU = config.DefaultLowBalanceCU
)

// BudgetDecision captures the outcome of evaluating local cumulated CU delta and remote CU balance.
type BudgetDecision struct {
	Allowed            bool             `json:"allowed"`
	RequiresOverride   bool             `json:"requires_override"`
	ErrorCode          config.ErrorCode `json:"error_code,omitempty"`
	Warnings           []string         `json:"warnings,omitempty"`
	CumulatedCU        float64          `json:"cumulated_cu"`
	CUBalance          float64          `json:"cu_balance"`
	LowBalanceWarning  bool             `json:"low_balance_warning"`
	WarnThreshold      float64          `json:"warn_threshold"`
	SoftBlockThreshold float64          `json:"soft_block_threshold"`
}

// BudgetGuard enforces the Colab opt-in and CU budget policy (FR-GPU-03, Q12, RF-BE-10).
type BudgetGuard struct{}

// NewBudgetGuard constructs a BudgetGuard.
func NewBudgetGuard() *BudgetGuard {
	return &BudgetGuard{}
}

// Check evaluates cumulatedCU (from local store) and cuBalance (pass < 0 if balance was not queried)
// against cfg.WarnCU (default 25 CU), cfg.SoftBlockCU (default 30 CU), and DefaultLowBalanceCU (5 CU).
func (g *BudgetGuard) Check(cumulatedCU, cuBalance float64, cfg config.ColabConfig, override bool) BudgetDecision {
	warnCU := cfg.WarnCU
	if warnCU <= 0 && !math.IsNaN(warnCU) {
		warnCU = DefaultWarnCU
	}
	softBlockCU := cfg.SoftBlockCU
	if softBlockCU <= 0 && !math.IsNaN(softBlockCU) {
		softBlockCU = DefaultSoftBlockCU
	}

	dec := BudgetDecision{
		Allowed:            true,
		CumulatedCU:        cumulatedCU,
		CUBalance:          cuBalance,
		WarnThreshold:      warnCU,
		SoftBlockThreshold: softBlockCU,
	}

	if !cfg.ColabEnabled {
		dec.Allowed = false
		dec.ErrorCode = config.ErrColabDisabled
		dec.Warnings = append(dec.Warnings, "Google Colab est désactivé (mode 0 CU strict)")
		return dec
	}

	if cuBalance >= 0 && !math.IsNaN(cuBalance) && cuBalance < DefaultLowBalanceCU {
		dec.LowBalanceWarning = true
		dec.Warnings = append(dec.Warnings, fmt.Sprintf("solde Google Colab bas (%.2f CU < %.0f CU)", cuBalance, DefaultLowBalanceCU))
	}

	if !math.IsNaN(cumulatedCU) && cumulatedCU >= softBlockCU {
		if !override {
			dec.Allowed = false
			dec.RequiresOverride = true
			dec.ErrorCode = config.ErrColabBudget
			dec.Warnings = append(dec.Warnings, fmt.Sprintf("budget cumulé %.2f CU >= seuil de blocage souple %.2f CU (confirmation budget_override_confirmed requise)", cumulatedCU, softBlockCU))
			return dec
		}
		dec.Warnings = append(dec.Warnings, fmt.Sprintf("budget cumulé %.2f CU >= %.2f CU (dépassement confirmé par l'opérateur)", cumulatedCU, softBlockCU))
		return dec
	}

	if !math.IsNaN(cumulatedCU) && cumulatedCU >= warnCU {
		dec.Warnings = append(dec.Warnings, fmt.Sprintf("budget cumulé %.2f CU >= seuil d'alerte %.2f CU", cumulatedCU, warnCU))
	}

	return dec
}
