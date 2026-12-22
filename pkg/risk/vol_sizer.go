package risk

import (
	"math"
	"math/big"

	"gelt/internal/money"
)

// CalculateVolAdjustedSize floors min(baseSize * baselineATR, maxLossCap) / currentATR.
// The public inputs retain their shortest round-trip decimal interpretation.
func CalculateVolAdjustedSize(baseSize int, currentATR float64, baselineATR float64, maxLossCap float64) int {
	if baseSize <= 0 || !positiveRiskInput(currentATR) || !positiveRiskInput(baselineATR) || !positiveRiskInput(maxLossCap) {
		return 0
	}

	// Both budgets and the per-unit loss are in cents, without rounding subcent ATRs.
	cents := money.Int(100)
	unitLoss := money.Ratio(currentATR).Mul(cents)
	budget := money.Ratio(baselineATR).Mul(cents).Mul(money.Int(int64(baseSize)))
	capCents := money.Ratio(maxLossCap).Mul(cents)
	if budget.Cmp(capCents) > 0 {
		budget = capCents
	}

	// Decimal.String preserves recurring quotients as fractions. Divide positive
	// integers to floor exactly and reject sizes outside the platform int range.
	ratio, ok := new(big.Rat).SetString(budget.Quo(unitLoss).String())
	if !ok {
		return 0
	}
	size := new(big.Int).Quo(ratio.Num(), ratio.Denom())
	if !size.IsInt64() || size.Int64() > math.MaxInt {
		return 0
	}
	return int(size.Int64())
}
