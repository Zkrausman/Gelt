package guard

import (
	"fmt"

	"gelt/internal/alerts"
	"gelt/internal/money"
	"gelt/pkg/options"
)

// OptionsRiskProfile defines parameterized governance constraints for options contract orders.
type OptionsRiskProfile struct {
	MaxContractsPerTrade int     `json:"max_contracts_per_trade"` // e.g. 1 contract
	MaxDailyLossPct      float64 `json:"max_daily_loss_pct"`      // e.g. 20.0% percentage-based drawdown on premium
	MinDTE               int     `json:"min_dte"`                 // e.g. 14 DTE
	MaxImpliedVolPct     float64 `json:"max_implied_vol_pct"`     // e.g. 80.0% IV cap
}

// DefaultOptionsRiskProfile returns default options constraints (1 contract, 20% loss cap, 14 DTE).
func DefaultOptionsRiskProfile() OptionsRiskProfile {
	return OptionsRiskProfile{
		MaxContractsPerTrade: 1,
		MaxDailyLossPct:      20.0,
		MinDTE:               14,
		MaxImpliedVolPct:     80.0,
	}
}

// ValidateOptionsTrade evaluates an options order against OptionsRiskProfile.
// It computes dynamic nominal exposure (Premium * 100 * Quantity) and enforces percentage drawdown caps.
func (o OptionsRiskProfile) ValidateOptionsTrade(contract options.OptionContract, quantity int, projectedLossUsd float64) (float64, error) {
	if o.MaxContractsPerTrade <= 0 || o.MinDTE < 0 || !nonnegativeRiskInput(o.MaxDailyLossPct) || !nonnegativeRiskInput(o.MaxImpliedVolPct) {
		return 0.0, fmt.Errorf("invalid options risk profile")
	}
	if quantity <= 0 {
		errMsg := fmt.Sprintf("contract quantity must be positive, got %d", quantity)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}
	if !positiveRiskInput(contract.Premium) || !nonnegativeRiskInput(contract.ImpliedVolPct) || contract.DaysToExpiry < 0 || !nonnegativeRiskInput(projectedLossUsd) {
		return 0.0, fmt.Errorf("invalid option contract or projected loss value")
	}

	if quantity > o.MaxContractsPerTrade {
		errMsg := fmt.Sprintf("requested quantity %d contracts exceeds max allowed of %d contract", quantity, o.MaxContractsPerTrade)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}

	nominalExposure := money.Ratio(contract.Premium).Mul(money.Int(100)).Mul(money.Int(int64(quantity)))
	if !nominalExposure.Valid() || nominalExposure.Sign() <= 0 {
		errMsg := fmt.Sprintf("invalid option contract premium $%.2f", contract.Premium)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}

	if contract.DaysToExpiry < o.MinDTE {
		errMsg := fmt.Sprintf("contract DTE of %d days is below minimum required threshold of %d days", contract.DaysToExpiry, o.MinDTE)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}

	iv := money.Ratio(contract.ImpliedVolPct).Quo(money.Int(100))
	maxIV := money.Ratio(o.MaxImpliedVolPct).Quo(money.Int(100))
	if iv.Cmp(maxIV) > 0 {
		errMsg := fmt.Sprintf("implied volatility %.1f%% exceeds maximum allowed IV of %.1f%%", contract.ImpliedVolPct, o.MaxImpliedVolPct)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}

	// Percentage-based daily loss cap on total contract premium cost
	lossFraction := money.Ratio(o.MaxDailyLossPct).Quo(money.Int(100))
	maxAllowedLoss := nominalExposure.Mul(lossFraction)
	if !maxAllowedLoss.Valid() || money.Ratio(projectedLossUsd).Cmp(maxAllowedLoss) > 0 {
		errMsg := fmt.Sprintf("projected options loss $%.2f exceeds maximum allowed percentage loss cap of $%s (%.1f%% of premium)", projectedLossUsd, maxAllowedLoss.Fixed(2), o.MaxDailyLossPct)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return 0.0, fmt.Errorf("%s", errMsg)
	}

	return nominalExposure.Float64(), nil
}

func positiveRiskInput(v float64) bool { return finitePortfolioRisk(v) && money.Ratio(v).Sign() > 0 }
func nonnegativeRiskInput(v float64) bool {
	return finitePortfolioRisk(v) && money.Ratio(v).Sign() >= 0
}
