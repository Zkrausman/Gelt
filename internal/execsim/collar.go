package execsim

import (
	"errors"
	"strings"
	"time"

	"gelt/internal/money"
)

// CollarPolicy rates are in basis points. Offset is measured from the
// trader's own touch toward the opposite touch, in units of the midpoint.
type CollarPolicy struct {
	MaxSpreadBPS     money.Decimal
	CollarOffsetBPS  money.Decimal
	MakerFeeBPS      money.Decimal
	TakerFeeBPS      money.Decimal
	EmergencyFlatten bool
}

// CollarTier compares equal quantities at one observed quote. Only fee
// rates are stressed. CashDelta is signed from the book's perspective.
type CollarTier struct {
	Stress                           int
	FeeUSD, MarketFeeUSD             money.Decimal
	CashDeltaUSD, MarketCashDeltaUSD money.Decimal
	NetSavedBPS                      money.Decimal
}

// CollarReport holds unrounded results. The CLI converts these to display strings.
type CollarReport struct {
	Strategy, Symbol, Side            string
	Time                              time.Time
	Action, Reason                    string
	SpreadBPS, MarketPrice, FillPrice money.Decimal
	FillQty, UnfilledQty              money.Decimal
	Tiers                             [3]CollarTier
}

var (
	errCollar      = errors.New("invalid collar decision or policy")
	errCollarRange = errors.New("collar report outside decimal bounds")
)

// EvaluateCollar models a single supplied snapshot, without looking ahead
// into d.Quotes. Passive fills are conditional estimates, not queue evidence.
// Emergency flatten assumes immediate liquidity for the full requested size.
func EvaluateCollar(q Quote, d Decision, p CollarPolicy) (CollarReport, error) {
	var empty CollarReport
	q, err := q.Snapshot()
	if err != nil || q.Symbol != d.Symbol || q.Time.Year() < 1 || q.Time.Year() > 9999 {
		return empty, ErrInvalidQuote
	}
	if strings.TrimSpace(d.Strategy) == "" || d.Side != "buy" && d.Side != "sell" || !positive(d.Qty) ||
		!p.TakerFeeBPS.Valid() || p.TakerFeeBPS.Sign() < 0 {
		return empty, errCollar
	}

	touch, cross, size, opposite, sign := q.Bid, q.Ask, q.BidSize, q.AskSize, unit
	if d.Side == "sell" {
		touch, cross, size, opposite, sign = q.Ask, q.Bid, q.AskSize, q.BidSize, money.Int(-1)
	}
	r := CollarReport{Strategy: d.Strategy, Symbol: q.Symbol, Side: d.Side, Time: q.Time,
		Action: "TAKER", Reason: "EMERGENCY_IMMEDIATE"}
	price, qty, rate := cross, d.Qty, p.TakerFeeBPS
	if !p.EmergencyFlatten {
		for _, v := range []money.Decimal{p.MaxSpreadBPS, p.CollarOffsetBPS, p.MakerFeeBPS, d.Participation} {
			if !v.Valid() || v.Sign() < 0 {
				return empty, errCollar
			}
		}
		if d.Participation.Cmp(unit) > 0 || d.Offset != 0 || !d.Impact.IsZero() {
			return empty, errCollar
		}
		switch {
		case q.Spread.Cmp(p.MaxSpreadBPS) > 0:
			r.Action, r.Reason = "VETO_WIDE_SPREAD", "SPREAD_ABOVE_MAX"
			price, qty = money.Decimal{}, money.Decimal{}
		case p.CollarOffsetBPS.Cmp(q.Spread) >= 0:
			r.Reason = "MARKETABLE_LIMIT"
		default:
			r.Action, r.Reason = "MAKER", "PASSIVE_LIMIT"
			price = touch.Add(sign.Mul(q.Mid).Mul(p.CollarOffsetBPS).Quo(scale))
			rate = p.MakerFeeBPS
			// Compare only units supported by both sides of the quote.
			if size.Cmp(opposite) < 0 {
				opposite = size
			}
		}
		// Zero participation in the Go request denotes an omitted cap.
		if !d.Participation.IsZero() {
			opposite = opposite.Mul(d.Participation)
		}
		if qty.Cmp(opposite) > 0 {
			qty = opposite
		}
	}
	r.SpreadBPS, r.MarketPrice, r.FillPrice = q.Spread, cross, price
	r.FillQty, r.UnfilledQty = qty, d.Qty.Sub(qty)
	if !price.Valid() || !qty.Valid() || !r.UnfilledQty.Valid() {
		return empty, errCollarRange
	}
	gross, market, benchmark := price.Mul(qty), cross.Mul(qty), q.Mid.Mul(qty)
	if !gross.Valid() || !market.Valid() || !benchmark.Valid() {
		return empty, errCollarRange
	}
	for i := range r.Tiers {
		tier := &r.Tiers[i]
		tier.Stress = i + 1
		multiplier := money.Int(int64(tier.Stress)).Quo(scale)
		fee := gross.Mul(rate).Mul(multiplier)
		marketFee := market.Mul(p.TakerFeeBPS).Mul(multiplier)
		cash := gross.Mul(sign).Add(fee).Mul(money.Int(-1))
		marketCash := market.Mul(sign).Add(marketFee).Mul(money.Int(-1))
		var saved money.Decimal
		if !qty.IsZero() {
			saved = cash.Sub(marketCash).Mul(scale).Quo(benchmark)
		}
		if !fee.Valid() || !marketFee.Valid() || !cash.Valid() || !marketCash.Valid() || !saved.Valid() {
			return empty, errCollarRange
		}
		tier.FeeUSD, tier.MarketFeeUSD = fee, marketFee
		tier.CashDeltaUSD, tier.MarketCashDeltaUSD = cash, marketCash
		tier.NetSavedBPS = saved
	}
	return r, nil
}
