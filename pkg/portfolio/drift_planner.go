package portfolio

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

	"gelt/internal/money"
)

// DriftAsset describes the entire holding at a single USD mark. BenefitRate
// estimates the gross benefit per dollar moved, over the caller's horizon.
type DriftAsset struct {
	Symbol                                     string
	Quantity, Price, TargetWeight, BenefitRate money.Decimal
}

// DriftPolicy uses fractions, not percentages. Fees and slippage are one-way
// rates charged in cash. MinNotional is in USD.
type DriftPolicy struct {
	Band, MinCashReserve, MinNotional, FeeRate, SlippageRate money.Decimal
	ProtectBTC                                               bool
}

type DriftReason string

const (
	DriftOutsideBand  DriftReason = "outside_band"
	DriftWithinBand   DriftReason = "within_band"
	DriftBelowMinimum DriftReason = "below_minimum"
	DriftFeeDrag      DriftReason = "fee_drag"
	DriftBTCFloor     DriftReason = "btc_floor"
	DriftCashReserve  DriftReason = "cash_reserve"
)

// DriftDecision contains exact amounts for a planned trade. Skipped decisions
// carry zero amounts. A floor reason on a trade indicates partial sizing.
type DriftDecision struct {
	Symbol, Side                      string
	Reason                            DriftReason
	ActualWeight, TargetWeight        money.Decimal
	Quantity, Notional, Fee, Slippage money.Decimal
}

type DriftPlan struct {
	Equity, Reserve, CashAfter, Fees, Slippage money.Decimal
	Trades, Skipped                            []DriftDecision
}

var driftSymbol = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}(/USD)?$`)

// Canonicalize BTC aliases before duplicate detection and the inventory guard.
// Other crypto pairs must use BASE/USD. Reject ambiguous BTC quotes.
func canonicalDriftSymbol(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch s {
	case "BTC", "BTCUSD", "BTC/USD", "BTC-USD", "BTC_USD",
		"XBT", "XBTUSD", "XBT/USD", "XBT-USD", "XBT_USD":
		return "BTC/USD"
	}
	if strings.HasSuffix(s, "USD") && !strings.HasSuffix(s, "/USD") {
		return ""
	}
	if !driftSymbol.MatchString(s) || strings.HasPrefix(s, "BTC") || strings.HasPrefix(s, "XBT") {
		return ""
	}
	return s
}

func nonnegativeDrift(values ...money.Decimal) bool {
	for _, v := range values {
		if !v.Valid() || v.Sign() < 0 {
			return false
		}
	}
	return true
}

// PlanDrift produces a deterministic dry run without modifying holdings.
// Equity is cash plus all marked holdings. The reserve is pinned to that
// starting equity. Sales fund purchases only after simulated costs.
func PlanDrift(cash money.Decimal, assets []DriftAsset, p DriftPolicy) (DriftPlan, error) {
	one := money.Int(1)
	if !nonnegativeDrift(cash, p.Band, p.MinCashReserve, p.MinNotional, p.FeeRate, p.SlippageRate) ||
		p.Band.Cmp(one) > 0 || p.MinCashReserve.Cmp(one) > 0 || p.FeeRate.Add(p.SlippageRate).Cmp(one) >= 0 {
		return DriftPlan{}, errors.New("invalid cash or drift policy")
	}
	assets = slices.Clone(assets)
	seen := make(map[string]bool, len(assets))
	equity, targets := cash, money.Int(0)
	for i := range assets {
		a := &assets[i]
		a.Symbol = canonicalDriftSymbol(a.Symbol)
		if a.Symbol == "" || seen[a.Symbol] || !nonnegativeDrift(a.Quantity, a.Price, a.TargetWeight, a.BenefitRate) || a.Price.IsZero() {
			return DriftPlan{}, errors.New("invalid or duplicate drift asset")
		}
		seen[a.Symbol] = true
		equity = equity.Add(a.Quantity.Mul(a.Price))
		targets = targets.Add(a.TargetWeight)
		if !equity.Valid() || !targets.Valid() || targets.Cmp(one.Sub(p.MinCashReserve)) > 0 {
			return DriftPlan{}, errors.New("invalid equity or targets exceed cash reserve limit")
		}
	}
	if equity.IsZero() {
		return DriftPlan{}, errors.New("positive equity required")
	}
	slices.SortFunc(assets, func(a, b DriftAsset) int { return cmp.Compare(a.Symbol, b.Symbol) })
	plan := DriftPlan{Equity: equity, Reserve: equity.Mul(p.MinCashReserve), CashAfter: cash}
	costRate := p.FeeRate.Add(p.SlippageRate)
	for _, side := range []string{"sell", "buy"} {
		for _, a := range assets {
			value := a.Quantity.Mul(a.Price)
			delta := equity.Mul(a.TargetWeight).Sub(value)
			if (delta.Sign() < 0) != (side == "sell") {
				continue
			}
			d := DriftDecision{Symbol: a.Symbol, Side: side, ActualWeight: value.Quo(equity), TargetWeight: a.TargetWeight, Reason: DriftOutsideBand}
			if !d.ActualWeight.Valid() || !delta.Valid() {
				return DriftPlan{}, errors.New("drift calculation out of range")
			}
			size := delta.Abs()
			if size.Cmp(equity.Mul(p.Band)) <= 0 {
				d.Reason = DriftWithinBand
				if delta.IsZero() {
					d.Side = ""
				}
				plan.Skipped = append(plan.Skipped, d)
				continue
			}
			if side == "sell" && p.ProtectBTC && a.Symbol == "BTC/USD" {
				available := a.Quantity.Sub(money.MustParse("0.000207247")).Mul(a.Price)
				if available.Cmp(size) < 0 {
					size, d.Reason = available, DriftBTCFloor
				}
			}
			if side == "buy" {
				available := plan.CashAfter.Sub(plan.Reserve).Quo(one.Add(costRate))
				if available.Cmp(size) < 0 {
					size, d.Reason = available, DriftCashReserve
				}
			}
			minimum := p.MinNotional
			if strings.HasSuffix(a.Symbol, "/USD") && minimum.Cmp(money.Int(10)) < 0 {
				minimum = money.Int(10)
			}
			switch {
			case size.Sign() <= 0:
				// A binding floor leaves nothing to trade.
			case size.Cmp(minimum) < 0:
				d.Reason = DriftBelowMinimum
			case a.BenefitRate.Cmp(costRate.Mul(money.Int(2))) < 0:
				d.Reason = DriftFeeDrag
			default:
				d.Quantity, d.Notional = size.Quo(a.Price), size
				d.Fee, d.Slippage = size.Mul(p.FeeRate), size.Mul(p.SlippageRate)
				plan.Fees = plan.Fees.Add(d.Fee)
				plan.Slippage = plan.Slippage.Add(d.Slippage)
				if side == "sell" {
					plan.CashAfter = plan.CashAfter.Add(size)
				} else {
					plan.CashAfter = plan.CashAfter.Sub(size)
				}
				plan.CashAfter = plan.CashAfter.Sub(d.Fee).Sub(d.Slippage)
				if !nonnegativeDrift(d.Quantity, size, d.Fee, d.Slippage, plan.CashAfter, plan.Fees, plan.Slippage) {
					return DriftPlan{}, errors.New("drift amounts out of range")
				}
				plan.Trades = append(plan.Trades, d)
				continue
			}
			plan.Skipped = append(plan.Skipped, d)
		}
	}
	if !plan.Reserve.Valid() || plan.CashAfter.Cmp(plan.Reserve) < 0 {
		return DriftPlan{}, errors.New("cannot fund mandatory cash reserve")
	}
	return plan, nil
}

// JSON is a display boundary. Retain the original plan for exact arithmetic.
func driftJSON(fields map[string]any) ([]byte, error) {
	for key, v := range fields {
		if d, ok := v.(money.Decimal); ok {
			wire, err := money.NewWireDecimal(d, 18)
			if err != nil {
				return nil, err
			}
			fields[key] = wire
		}
	}
	return json.Marshal(fields)
}

func (a DriftAsset) MarshalJSON() ([]byte, error) {
	return driftJSON(map[string]any{
		"symbol":        a.Symbol,
		"quantity":      a.Quantity,
		"price":         a.Price,
		"target_weight": a.TargetWeight,
		"benefit_rate":  a.BenefitRate,
	})
}

func (p DriftPolicy) MarshalJSON() ([]byte, error) {
	return driftJSON(map[string]any{
		"band":             p.Band,
		"min_cash_reserve": p.MinCashReserve,
		"min_notional":     p.MinNotional,
		"fee_rate":         p.FeeRate,
		"slippage_rate":    p.SlippageRate,
		"protect_btc":      p.ProtectBTC,
	})
}

func (d DriftDecision) MarshalJSON() ([]byte, error) {
	return driftJSON(map[string]any{
		"symbol":        d.Symbol,
		"side":          d.Side,
		"reason":        d.Reason,
		"actual_weight": d.ActualWeight,
		"target_weight": d.TargetWeight,
		"quantity":      d.Quantity,
		"notional":      d.Notional,
		"fee":           d.Fee,
		"slippage":      d.Slippage,
	})
}

func (p DriftPlan) MarshalJSON() ([]byte, error) {
	return driftJSON(map[string]any{
		"equity":     p.Equity,
		"reserve":    p.Reserve,
		"cash_after": p.CashAfter,
		"fees":       p.Fees,
		"slippage":   p.Slippage,
		"trades":     p.Trades,
		"skipped":    p.Skipped,
	})
}
