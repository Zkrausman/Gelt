// Package risk provides position sizing, stop-loss checks, and portfolio allocation guardrails for Gelt.
package risk

import (
	"fmt"
	"math"
	"sync"
	"time"

	"gelt/internal/alerts"
	"gelt/internal/guard"
	"gelt/internal/money"
	"gelt/pkg/config"
)

var (
	nyLocation *time.Location
	nyLocOnce  sync.Once
)

func getNYLocation() *time.Location {
	nyLocOnce.Do(func() {
		loc, err := time.LoadLocation("America/New_York")
		if err != nil {
			nyLocation = time.Local
		} else {
			nyLocation = loc
		}
	})
	return nyLocation
}

// EquityRiskProfile defines parameterized governance constraints for stock/ETF trades.
type EquityRiskProfile struct {
	MaxTradeUsd     float64 `json:"max_trade_usd"`      // e.g. $10.00
	MaxDailyLossUsd float64 `json:"max_daily_loss_usd"` // e.g. $5.00
	MaxPositionPct  float64 `json:"max_position_pct"`   // e.g. 20.0%
}

// DefaultEquityRiskProfile returns default micro-cap equity constraints ($10 max trade, $5 daily loss).
func DefaultEquityRiskProfile() EquityRiskProfile {
	return EquityRiskProfile{
		MaxTradeUsd:     10.00,
		MaxDailyLossUsd: 5.00,
		MaxPositionPct:  20.0,
	}
}

// ValidateEquityTrade evaluates a proposed equity order against EquityRiskProfile constraints.
func (e EquityRiskProfile) ValidateEquityTrade(symbol string, amountUsd float64, portfolioTotalUsd float64) error {
	if !positiveRiskInput(amountUsd) {
		errMsg := fmt.Sprintf("trade amount must be positive, got $%.2f", amountUsd)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return fmt.Errorf("%s", errMsg)
	}
	if !positiveRiskInput(e.MaxTradeUsd) || !nonnegativeRiskInput(e.MaxPositionPct) || !nonnegativeRiskInput(portfolioTotalUsd) {
		return fmt.Errorf("invalid equity risk profile or portfolio value")
	}

	amountCents := money.Ratio(amountUsd).Mul(money.Int(100))
	if amountCents.Cmp(money.Ratio(e.MaxTradeUsd).Mul(money.Int(100))) > 0 {
		errMsg := fmt.Sprintf("trade amount $%.2f exceeds maximum equity trade limit of $%.2f", amountUsd, e.MaxTradeUsd)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return fmt.Errorf("%s", errMsg)
	}

	return validatePositionSize(symbol, amountCents, portfolioTotalUsd, e.MaxPositionPct)
}

type OptionsRiskProfile = guard.OptionsRiskProfile

func DefaultOptionsRiskProfile() OptionsRiskProfile { return guard.DefaultOptionsRiskProfile() }

// RiskLimits defines portfolio-wide risk governance constraints.
type RiskLimits struct {
	MaxPositionPct  float64 // Maximum portfolio allocation percentage for a single ticker (e.g. 5.0%)
	MaxTradeUsd     float64 // Maximum dollar amount allowed for a single trade
	StopLossPct     float64 // Default stop-loss percentage (e.g. 3.0%)
	DailyLossCapUsd float64 // Maximum aggregate daily loss cap
	OptionsEnabled  bool    // Whether options trading is permitted under this risk profile
}

// legacyPositionPct keeps the decimal cap conservative when ValidateTrade
// reads the legacy float back through money.Ratio. The caller checks bounds.
func legacyPositionPct(cap money.Decimal) float64 {
	v := cap.Float64()
	if money.Ratio(v).Cmp(cap) > 0 {
		return math.Nextafter(v, 0)
	}
	return v
}

func legacyStopPct(stop money.Decimal, fallback float64) float64 {
	if stop.Valid() && stop.Sign() > 0 {
		// A positive decimal can underflow at the legacy boundary.
		if v := stop.Float64(); positiveRiskInput(v) {
			return v
		}
	}
	return fallback
}

// DefaultRiskLimits returns sane default risk guardrails for a full-size account.
func DefaultRiskLimits(cfg *config.AppConfig) RiskLimits {
	limits := RiskLimits{
		MaxPositionPct:  5.0,
		MaxTradeUsd:     500.0,
		StopLossPct:     3.0,
		DailyLossCapUsd: 100.0,
		OptionsEnabled:  true,
	}
	if cfg != nil {
		position := cfg.Risk.MaxPositionPct
		if !position.Valid() {
			// Preserve ValidateTrade rejection for nonfinite programmatic inputs.
			limits.MaxPositionPct = -1
		} else if position.Sign() > 0 {
			limits.MaxPositionPct = legacyPositionPct(position)
		}
		limits.StopLossPct = legacyStopPct(cfg.Risk.DefaultStopLossPct, limits.StopLossPct)
	}
	return limits
}

// TestAccountRiskLimits returns risk guardrails scaled for a small $50 paper/test account.
// Strategy logic is identical to DefaultRiskLimits — only dollar sizing is proportionally reduced.
// MaxPositionPct is raised to 20% to allow meaningful position entries on a small balance.
// Options are disabled during the test period — equities only.
func TestAccountRiskLimits(cfg *config.AppConfig) RiskLimits {
	limits := RiskLimits{
		MaxPositionPct:  20.0,  // 20% of $50 = $10 max position
		MaxTradeUsd:     10.0,  // $10 max per trade
		StopLossPct:     3.0,   // Unchanged: 3% stop-loss
		DailyLossCapUsd: 5.0,   // $5 daily loss cap (10% of account)
		OptionsEnabled:  false, // Equities only during test period
	}
	if cfg != nil {
		position := cfg.Risk.MaxPositionPct
		if position.Valid() && position.Sign() > 0 && position.Cmp(money.Int(20)) <= 0 {
			limits.MaxPositionPct = legacyPositionPct(position)
		}
		limits.StopLossPct = legacyStopPct(cfg.Risk.DefaultStopLossPct, limits.StopLossPct)
	}
	return limits
}

// ValidateTrade evaluates a proposed trade against configured risk governance rules.
func (r RiskLimits) ValidateTrade(symbol string, amountUsd float64, portfolioTotalUsd float64) error {
	if !positiveRiskInput(amountUsd) {
		errMsg := fmt.Sprintf("trade amount must be positive, got $%.2f", amountUsd)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return fmt.Errorf("%s", errMsg)
	}
	if !positiveRiskInput(r.MaxTradeUsd) || !nonnegativeRiskInput(r.MaxPositionPct) || !nonnegativeRiskInput(portfolioTotalUsd) {
		return fmt.Errorf("invalid risk limits or portfolio value")
	}

	amountCents := money.Ratio(amountUsd).Mul(money.Int(100))
	if amountCents.Cmp(money.Ratio(r.MaxTradeUsd).Mul(money.Int(100))) > 0 {
		errMsg := fmt.Sprintf("trade amount $%.2f exceeds maximum trade limit of $%.2f", amountUsd, r.MaxTradeUsd)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return fmt.Errorf("%s", errMsg)
	}

	return validatePositionSize(symbol, amountCents, portfolioTotalUsd, r.MaxPositionPct)
}

// validatePositionSize takes validated finite inputs. Keep fractional
// cents exact, even for values too small to survive a float division.
func validatePositionSize(symbol string, amountCents money.Decimal, portfolioUSD, maxPct float64) error {
	portfolioCents := money.Ratio(portfolioUSD).Mul(money.Int(100))
	if portfolioCents.IsZero() {
		return nil
	}
	positionPct := amountCents.Mul(money.Int(100)).Quo(portfolioCents)
	if money.Ratio(maxPct).Cmp(positionPct) < 0 {
		errMsg := fmt.Sprintf("proposed position size %s%% for %s exceeds max limit of %.2f%%", positionPct.Fixed(2), symbol, maxPct)
		alerts.Dispatch(alerts.SeverityCritical, "RISK_VIOLATION", errMsg)
		return fmt.Errorf("%s", errMsg)
	}
	return nil
}

func nonnegativeRiskInput(value float64) bool {
	return finiteRiskValue(value) && money.Ratio(value).Sign() >= 0
}

func finiteRiskValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

// IsPreCloseWindow returns true if the current time falls within the 3:50 PM - 3:59 PM ET pre-close exit window.
func IsPreCloseWindow(t time.Time) bool {
	et := t.In(getNYLocation())
	return et.Hour() == 15 && et.Minute() >= 50
}

// AssetRiskProfile holds asset-specific intraday stop-loss and profit target guardrails.
type AssetRiskProfile struct {
	StopLossPct     float64
	TargetProfitPct float64
	AssetClass      string
}

// GetAdaptiveRiskGuardrails returns empirical intraday stop-loss and profit target levels based on asset class ATR and 15-min candle variance.
// - SPY (S&P 500): 0.35% trailing stop, 0.70% profit target (~$1.75 / ~$3.50 price movement)
// - QQQ / IWM (Nasdaq / Small-Cap ETF): 0.50% trailing stop, 1.00% profit target (~$2.25 / ~$4.50 price movement)
// - Mega-Cap Equities (AAPL, MSFT, GOOGL, AMZN): 1.00% trailing stop, 2.00% profit target
// - High-Beta Equities (NVDA, TSLA, AMD): 1.50% trailing stop, 3.00% profit target
func GetAdaptiveRiskGuardrails(symbol string, cfg *config.AppConfig) AssetRiskProfile {
	var profile AssetRiskProfile
	switch symbol {
	case "SPY", "VOO":
		profile = AssetRiskProfile{0.35, 0.70, "S&P 500 ETF (Micro-Intraday)"}
	case "QQQ", "IWM", "DIA":
		profile = AssetRiskProfile{0.50, 1.00, "Index ETF (Intraday)"}
	case "AAPL", "MSFT", "GOOGL", "AMZN":
		profile = AssetRiskProfile{1.00, 2.00, "Mega-Cap Tech"}
	default:
		profile = AssetRiskProfile{1.50, 3.00, "High-Beta Equity"}
	}
	if cfg != nil {
		stops := cfg.Risk.PerSymbolStopLoss
		for _, stop := range []float64{stops[symbol], stops[profile.AssetClass]} {
			if positiveRiskInput(stop) {
				profile.StopLossPct = stop
				return profile
			}
		}
		profile.StopLossPct = legacyStopPct(cfg.Risk.DefaultStopLossPct, profile.StopLossPct)
	}
	return profile
}

func positiveRiskInput(value float64) bool {
	return finiteRiskValue(value) && money.Ratio(value).Sign() > 0
}
