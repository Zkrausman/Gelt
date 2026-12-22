package risk

import (
	"sync"

	"gelt/internal/money"
)

// EquityCurveMonitor tracks the account's High-Water Mark (HWM) and current balance
// to enforce a Global Drawdown Circuit Breaker.
type EquityCurveMonitor struct {
	mu        sync.RWMutex
	hwm       float64
	haltState bool
}

// NewEquityCurveMonitor initializes a new EquityCurveMonitor.
func NewEquityCurveMonitor(initialEquity float64) *EquityCurveMonitor {
	return &EquityCurveMonitor{
		hwm:       initialEquity,
		haltState: !finitePortfolioRisk(initialEquity),
	}
}

// CheckDrawdown evaluates the current equity against the High-Water Mark (HWM).
// If currentEquity falls below the HWM by more than maxDrawdownPercent, it triggers a HaltState.
func (e *EquityCurveMonitor) CheckDrawdown(currentEquity float64, maxDrawdownPercent float64) {
	e.mu.Lock()
	defer e.mu.Unlock()

	// An invalid observation, threshold, or stored high-water mark makes the
	// percentage comparison unreliable. Keep the guard closed until an explicit
	// reset supplies a finite equity value.
	if !finitePortfolioRisk(currentEquity) || !finitePortfolioRisk(maxDrawdownPercent) || !finitePortfolioRisk(e.hwm) {
		e.haltState = true
		return
	}

	limit := money.Ratio(maxDrawdownPercent).Quo(money.Int(100))
	newPeak, exceeded := checkDrawdown(e.hwm, currentEquity, limit)
	if newPeak {
		e.hwm = currentEquity
	}
	if exceeded {
		e.haltState = true
	}
}

// checkDrawdown takes finite equity observations and a signed loss fraction.
// Scale both equities to cents without rounding away fractional cents.
func checkDrawdown(peak, current float64, limit money.Decimal) (newPeak, exceeded bool) {
	peakCents := money.Ratio(peak).Mul(money.Int(100))
	currentCents := money.Ratio(current).Mul(money.Int(100))
	newPeak = currentCents.Cmp(peakCents) > 0
	if newPeak || peakCents.Sign() <= 0 {
		// Zero drawdown still exceeds a negative global limit.
		return newPeak, limit.Sign() < 0
	}
	return false, peakCents.Sub(currentCents).Cmp(peakCents.Mul(limit)) > 0
}

// IsHalted returns the current global HaltState.
// This method is provided for the TradingPlanEngine to query and reject new SignalBuy requests.
func (e *EquityCurveMonitor) IsHalted() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.haltState
}

// ResetHalt explicitly resets the halt state and sets a new HWM.
func (e *EquityCurveMonitor) ResetHalt(newInitialEquity float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.haltState = !finitePortfolioRisk(newInitialEquity)
	e.hwm = newInitialEquity
}

// GlobalBreaker is the singleton instance used by the trading engine to monitor global drawdown.
var GlobalBreaker = NewEquityCurveMonitor(0.0)
