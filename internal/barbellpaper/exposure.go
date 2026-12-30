package barbellpaper

import (
	"context"
	"os"

	"gelt/internal/money"
)

// CycleAudit pairs the current confirmed cycle's price/fee rows with its
// exposure, excluding earlier cycles from both sides of the comparison.
type CycleAudit struct {
	Exposure
	Paper []byte `json:"-"`
}

// AuditConfirmedCycle never repairs, publishes or releases a pending cycle.
func AuditConfirmedCycle(ctx context.Context, root *os.Root) (CycleAudit, error) {
	var audit CycleAudit
	if _, err := reconcilePublication(ctx, root, nil, &audit); err != nil {
		return CycleAudit{}, err
	}
	return audit, nil
}

// Exposure measures gross order completion before fees. Dollar amounts retain
// sub-cent residuals. Only the displayed basis points are rounded.
type Exposure struct {
	IntendedNotionalUSD   string `json:"intended_notional_usd"`
	FilledNotionalUSD     string `json:"filled_notional_usd"`
	UnfinishedNotionalUSD string `json:"unfinished_notional_usd"`
	ExposureCompletionBPS string `json:"exposure_completion_bps"`
	ExposureShortfallBPS  string `json:"exposure_shortfall_bps"`
}

// loadCycle binds each order to its plan. terminalLookups and checkBalances
// validate the cumulative observation and inventory before we count it once.
func cycleExposure(c cycle) (Exposure, error) {
	book, err := holdings(c.Before.Positions)
	if err != nil || len(c.Orders) == 0 {
		return Exposure{}, errHold
	}
	var intended, filled money.Decimal
	for _, t := range c.Orders {
		o, a := t.Order, t.Last
		qty, _ := decimal(a.Qty)
		price, _ := decimal(a.Price)
		var target, actual money.Decimal
		if o.Notional != nil {
			target, _ = decimal(o.Notional.String())
			actual = qty.Mul(price)
		} else {
			// Value both quantities at one frozen reference. Price improvement
			// cannot leave a fully executed quantity looking unfinished.
			mark := book[o.Symbol].price
			if o.LimitPrice != nil {
				mark, _ = decimal(o.LimitPrice.String())
			}
			units, _ := decimal(o.Qty.String())
			target, actual = units.Mul(mark), qty.Mul(mark)
		}
		if target.Sign() <= 0 || actual.Cmp(target) > 0 {
			return Exposure{}, errHold
		}
		intended = intended.Add(target)
		filled = filled.Add(actual)
	}
	unfinished := intended.Sub(filled)
	bps := func(value money.Decimal) string {
		return value.Mul(money.Int(10000)).Quo(intended).Fixed(2)
	}
	return Exposure{
		IntendedNotionalUSD: dollars(intended), FilledNotionalUSD: dollars(filled),
		UnfinishedNotionalUSD: dollars(unfinished),
		ExposureCompletionBPS: bps(filled), ExposureShortfallBPS: bps(unfinished),
	}, nil
}
