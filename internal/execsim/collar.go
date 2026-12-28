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
	Stress             int               `json:"stress"`
	FeeUSD             money.WireDecimal `json:"fee_usd"`
	MarketFeeUSD       money.WireDecimal `json:"market_fee_usd"`
	CashDeltaUSD       money.WireDecimal `json:"cash_delta_usd"`
	MarketCashDeltaUSD money.WireDecimal `json:"market_cash_delta_usd"`
	NetSavedBPS        money.WireDecimal `json:"net_saved_bps"`
}

type CollarReport struct {
	Schema      string            `json:"schema"`
	Strategy    string            `json:"strategy_id"`
	Symbol      string            `json:"symbol"`
	Side        string            `json:"side"`
	Time        time.Time         `json:"ts_utc"`
	Action      string            `json:"action"`
	Reason      string            `json:"reason"`
	SpreadBPS   money.WireDecimal `json:"spread_bps"`
	MarketPrice money.WireDecimal `json:"market_price"`
	FillPrice   money.WireDecimal `json:"fill_price"`
	FillQty     money.WireDecimal `json:"fill_qty"`
	UnfilledQty money.WireDecimal `json:"unfilled_qty"`
	Tiers       [3]CollarTier     `json:"tiers"`
}

var (
	errCollar      = errors.New("invalid collar decision or policy")
	errCollarRange = errors.New("collar report outside decimal bounds")
)

// Keep rounding at the display boundary. Reject a positive price or
// quantity that would appear as zero, and require wire round trips.
func collarWire(dst *money.WireDecimal, d money.Decimal, places int) error {
	w, err := money.NewWireDecimal(d, places)
	if err != nil || len(w.String()) > 128 || places == 18 && !d.IsZero() && w.String() == (money.Decimal{}).Fixed(places) {
		return errCollarRange
	}
	*dst = w
	return nil
}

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
	r := CollarReport{Schema: "gelt.execsim.collar.v1", Strategy: d.Strategy, Symbol: q.Symbol, Side: d.Side, Time: q.Time,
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
	if collarWire(&r.SpreadBPS, q.Spread, 6) != nil || collarWire(&r.MarketPrice, cross, 18) != nil ||
		collarWire(&r.FillPrice, price, 18) != nil || collarWire(&r.FillQty, qty, 18) != nil ||
		collarWire(&r.UnfilledQty, d.Qty.Sub(qty), 18) != nil {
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
		if collarWire(&tier.FeeUSD, fee, 12) != nil || collarWire(&tier.MarketFeeUSD, marketFee, 12) != nil ||
			collarWire(&tier.CashDeltaUSD, cash, 12) != nil || collarWire(&tier.MarketCashDeltaUSD, marketCash, 12) != nil ||
			collarWire(&tier.NetSavedBPS, saved, 6) != nil {
			return empty, errCollarRange
		}
	}
	return r, nil
}
