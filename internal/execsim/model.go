// Package execsim models a single top-of-book slice per strategy decision.
package execsim

import (
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"

	"gelt/internal/money"
)

var (
	ErrInvalidQuote = errors.New("INVALID_QUOTE")
	ErrGap          = errors.New("quote_gap")
	unit            = money.Int(1)
	scale           = money.Int(10000)
	fraction        = regexp.MustCompile(`^-?(0|[1-9][0-9]*)/[1-9][0-9]*$`)
)

// Parse accepts shadowfleet RatString values including terminating fractions.
func Parse(s string) (money.Decimal, error) {
	if len(s) > 4096 || !fraction.MatchString(s) {
		return money.Parse(s)
	}
	r, ok := new(big.Rat).SetString(s)
	if ok {
		if places, finite := r.FloatPrec(); finite {
			return money.Parse(r.FloatString(places))
		}
		var d money.Decimal
		if json.Unmarshal([]byte(`"`+r.RatString()+`"`), &d) == nil {
			return d, nil
		}
	}
	return money.Decimal{}, errors.New("invalid rational")
}

type Quote struct {
	Schema    string        `json:"schema"`
	Time      time.Time     `json:"ts_utc"`
	Symbol    string        `json:"symbol"`
	Bid       money.Decimal `json:"bid"`
	Ask       money.Decimal `json:"ask"`
	BidSize   money.Decimal `json:"bid_size"`
	AskSize   money.Decimal `json:"ask_size"`
	Mid       money.Decimal `json:"mid"`
	Spread    money.Decimal `json:"spread_bps"`
	Imbalance money.Decimal `json:"imbalance"`
	Source    string        `json:"source"`
}

func (q Quote) Snapshot() (Quote, error) {
	if q.Time.IsZero() || strings.TrimSpace(q.Symbol) == "" || strings.TrimSpace(q.Source) == "" ||
		(q.Schema != "" && q.Schema != "gelt.execsim.quote.v1") ||
		!positive(q.Bid, q.Ask, q.BidSize, q.AskSize) || q.Ask.Cmp(q.Bid) < 0 {
		return Quote{}, ErrInvalidQuote
	}
	q.Schema = "gelt.execsim.quote.v1"
	q.Time = q.Time.UTC()
	q.Mid = q.Ask.Add(q.Bid).Quo(money.Int(2))
	q.Spread = q.Ask.Sub(q.Bid).Mul(scale).Quo(q.Mid)
	q.Imbalance = q.BidSize.Sub(q.AskSize).Quo(q.BidSize.Add(q.AskSize))
	if !q.Mid.Valid() || !q.Spread.Valid() || !q.Imbalance.Valid() {
		return Quote{}, ErrInvalidQuote
	}
	return q, nil
}

func positive(ds ...money.Decimal) bool {
	for _, d := range ds {
		if !d.Valid() || d.Sign() <= 0 {
			return false
		}
	}
	return true
}

type Receipt struct {
	Price money.Decimal  `json:"price"`
	Qty   money.Decimal  `json:"qty"`
	Fee   *money.Decimal `json:"fee_usd"`
}
type Decision struct {
	Strategy      string        `json:"strategy_id"`
	Symbol        string        `json:"symbol"`
	Side          string        `json:"side"`
	Qty           money.Decimal `json:"qty"`
	Ideal         money.Decimal `json:"ideal_bps"`
	Offset        int           `json:"latency_quotes"`
	Participation money.Decimal `json:"max_participation_pct"`
	Impact        money.Decimal `json:"k_bps"`
	Taker         money.Decimal `json:"taker_bps"`
	Paper         *Receipt      `json:"paper"`
	Quotes        []Quote       `json:"quotes"`
}

type Report struct {
	Schema       string         `json:"schema"`
	Strategy     string         `json:"strategy_id"`
	Symbol       string         `json:"symbol"`
	Side         string         `json:"side"`
	DecisionTime time.Time      `json:"decision_ts_utc"`
	FillTime     time.Time      `json:"fill_ts_utc"`
	Fill         Receipt        `json:"fill"`
	Unfilled     money.Decimal  `json:"unfilled_qty"`
	Ideal        money.Decimal  `json:"ideal_bps"`
	Sim          money.Decimal  `json:"quote_sim_bps"`
	Actual       *money.Decimal `json:"paper_actual_bps"`
	Spread       money.Decimal  `json:"spread_cost_bps"`
	Delay        money.Decimal  `json:"delay_cost_bps"`
	Impact       money.Decimal  `json:"impact_cost_bps"`
	Fee          money.Decimal  `json:"fee_bps"`
	Drift        *money.Decimal `json:"slippage_drift_bps"`
	Retention    *money.Decimal `json:"alpha_retention_pct"`
	Flipped      bool           `json:"alpha_flipped_negative"`
}

func Simulate(d Decision) (Report, error) {
	if strings.TrimSpace(d.Strategy) == "" || (d.Side != "buy" && d.Side != "sell") || !positive(d.Qty, d.Participation) ||
		d.Participation.Cmp(unit) > 0 || !d.Ideal.Valid() || !d.Impact.Valid() || d.Impact.Sign() < 0 ||
		!d.Taker.Valid() || d.Taker.Sign() < 0 || d.Offset < 0 {
		return Report{}, errors.New("invalid decision")
	}
	if d.Offset >= len(d.Quotes) {
		return Report{}, ErrGap
	}
	var start, q Quote
	for i, raw := range d.Quotes[:d.Offset+1] {
		next, err := raw.Snapshot()
		if err != nil || next.Symbol != d.Symbol || (i > 0 && !next.Time.After(q.Time)) {
			return Report{}, ErrInvalidQuote
		}
		q = next
		if i == 0 {
			start = q
		}
	}
	px, size, sign := q.Ask, q.AskSize, unit
	if d.Side == "sell" {
		px, size, sign = q.Bid, q.BidSize, money.Int(-1)
	}
	qty := size.Mul(d.Participation)
	if qty.Cmp(d.Qty) > 0 {
		qty = d.Qty
	}
	impact := d.Impact.Mul(qty).Quo(size)
	price := px.Mul(unit.Add(sign.Mul(impact).Quo(scale)))
	if !positive(price, qty) {
		return Report{}, errors.New("invalid simulated fill")
	}
	fee := price.Mul(qty).Mul(d.Taker).Quo(scale)
	cost := func(a, b money.Decimal) money.Decimal { return a.Sub(b).Mul(sign).Mul(scale).Quo(start.Mid) }
	// Convert both receipts to the same benchmark as the price components.
	feeCost := func(usd, filled money.Decimal) money.Decimal { return usd.Mul(scale).Quo(start.Mid.Mul(filled)) }
	r := Report{Schema: "gelt.execsim.shortfall.v1", Strategy: d.Strategy, Symbol: d.Symbol, Side: d.Side,
		DecisionTime: start.Time, FillTime: q.Time, Fill: Receipt{price, qty, &fee}, Unfilled: d.Qty.Sub(qty),
		Ideal: d.Ideal, Spread: cost(px, q.Mid), Delay: cost(q.Mid, start.Mid), Impact: cost(price, px), Fee: feeCost(fee, qty)}
	r.Sim = r.Ideal.Sub(r.Spread).Sub(r.Delay).Sub(r.Impact).Sub(r.Fee)
	r.Flipped = r.Ideal.Sign() > 0 && r.Sim.Sign() < 0
	if !r.Ideal.IsZero() {
		pct := r.Sim.Mul(money.Int(100)).Quo(r.Ideal)
		r.Retention = &pct
	}
	if p := d.Paper; p != nil {
		if !positive(p.Price, p.Qty) || p.Qty.Cmp(d.Qty) > 0 || p.Fee == nil || !p.Fee.Valid() || p.Fee.Sign() < 0 {
			return Report{}, errors.New("invalid Paper receipt")
		}
		actual := d.Ideal.Sub(cost(p.Price, start.Mid)).Sub(feeCost(*p.Fee, p.Qty))
		drift := r.Sim.Sub(actual)
		r.Actual, r.Drift = &actual, &drift
	}
	if _, err := json.Marshal(r); err != nil {
		return Report{}, errors.New("report outside decimal bounds")
	}
	return r, nil
}
